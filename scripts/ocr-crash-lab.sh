#!/usr/bin/env bash
set -Eeuo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
OVERRIDE_DATABASE_URL="${DATABASE_URL:-}"
if [[ -f "$ROOT_DIR/.env" ]]; then
  set -a
  # shellcheck disable=SC1091
  source "$ROOT_DIR/.env"
  set +a
fi
if [[ -n "$OVERRIDE_DATABASE_URL" ]]; then DATABASE_URL="$OVERRIDE_DATABASE_URL"; fi

SCENARIO="${1:-}"
INPUT_DIR="${2:-${OCR_INPUT_FOLDER:-}}"
REQUESTED_FILE="${3:-}"
if [[ -z "$SCENARIO" || -z "$INPUT_DIR" ]]; then
  echo "usage: scripts/ocr-crash-lab.sh <random-crash|retry-exhaust|lease-expiry|new-worker-resume|abrupt-restart|graceful-stop|postgres-outage|all> <input-folder> [filename]" >&2
  exit 2
fi
if [[ -z "${DATABASE_URL:-}" ]]; then
  echo "DATABASE_URL must be set in .env or the environment" >&2
  exit 2
fi
if [[ ! -d "$INPUT_DIR" ]]; then
  echo "input folder does not exist: $INPUT_DIR" >&2
  exit 2
fi
if [[ "$SCENARIO" == "postgres-outage" && "${NETFORGE_ALLOW_POSTGRES_RESTART:-}" != "1" ]]; then
  echo "postgres-outage stops the whole PostgreSQL container; set NETFORGE_ALLOW_POSTGRES_RESTART=1 only when interruption is safe" >&2
  exit 2
fi

POSTGRES_CONTAINER="${NETFORGE_POSTGRES_CONTAINER:-netforge-postgres}"
read -r DB_USER DB_NAME < <(python3 - "$DATABASE_URL" <<'PY'
import sys
from urllib.parse import unquote, urlparse
u = urlparse(sys.argv[1])
print(unquote(u.username or "netforge"), unquote(u.path.lstrip("/").split("?", 1)[0] or "netforge"))
PY
)

TMP_ROOT="$(mktemp -d "${TMPDIR:-/tmp}/netforge-crash-lab.XXXXXX")"
BINARY="$TMP_ROOT/netforge"
trap 'rm -rf "$TMP_ROOT"' EXIT

export GOCACHE="${GOCACHE:-/tmp/netforge-go-cache}"
(cd "$ROOT_DIR" && go build -o "$BINARY" .)

pg_query() {
  docker exec "$POSTGRES_CONTAINER" psql -U "$DB_USER" -d "$DB_NAME" -Atq -v ON_ERROR_STOP=1 -c "$1"
}

if ! pg_query "SELECT worker_id FROM job_attempts LIMIT 0" >/dev/null 2>&1; then
  echo "apply migrations through 00007_add_attempt_worker_id.sql before using this crash lab" >&2
  exit 2
fi

choose_file() {
  if [[ -n "$REQUESTED_FILE" ]]; then
    [[ -f "$INPUT_DIR/$REQUESTED_FILE" ]] || { echo "input file not found: $INPUT_DIR/$REQUESTED_FILE" >&2; return 1; }
    printf '%s\n' "$INPUT_DIR/$REQUESTED_FILE"
    return
  fi
  find "$INPUT_DIR" -maxdepth 1 -type f \( -iname '*.pdf' -o -iname '*.png' -o -iname '*.jpg' -o -iname '*.jpeg' \) -print | shuf -n 1
}

choose_random_file() {
  local pdf
  pdf="$(find "$INPUT_DIR" -maxdepth 1 -type f -iname '*.pdf' -print | shuf -n 1)"
  if [[ -n "$pdf" ]]; then printf '%s\n' "$pdf"; else choose_file; fi
}

job_snapshot() {
  local run_id="$1"
  pg_query "SELECT d.current_state || '|' || d.attempt_count || '|' || COALESCE(l.current_state, 'MISSING') || '|' || COALESCE(l.attempt_count::text, '0') FROM jobs d LEFT JOIN jobs l ON l.run_id=d.run_id AND l.job_type='ocr/datalab-convert' WHERE d.run_id=$run_id AND d.job_type='ocr/docling-rapidocr'"
}

job_attempt_context() {
  local run_id="$1"
  pg_query "SELECT d.id || '|' || d.attempt_count || '|' || COALESCE(a.worker_id, '') FROM jobs d LEFT JOIN job_attempts a ON a.job_id=d.id AND a.attempt_number=d.attempt_count WHERE d.run_id=$run_id AND d.job_type='ocr/docling-rapidocr'"
}

record_event() {
  local scenario="$1" event="$2" run_id="$3" signal="$4" detail="$5"
  local context job_id attempt worker_id timestamp
  context="$(job_attempt_context "$run_id")"
  IFS='|' read -r job_id attempt worker_id <<< "$context"
  timestamp="$(date -u +%Y-%m-%dT%H:%M:%SZ)"
  python3 - "$CRASH_EVENT_FILE" "$scenario" "$event" "$timestamp" "$run_id" "$job_id" "$attempt" "$worker_id" "$LAST_PID" "$signal" "$detail" <<'PY'
import json, sys
path, scenario, event, occurred, run_id, job_id, attempt, worker, pid, signal, detail = sys.argv[1:]
row={"scenario":scenario,"event":event,"occurred_at":occurred,"run_id":int(run_id),"job_id":int(job_id),"attempt":int(attempt),"worker_id":worker,"process_id":int(pid),"signal":signal,"detail":detail}
with open(path,"a",encoding="utf-8") as f: f.write(json.dumps(row)+"\n")
PY
}

wait_for_target_attempt() {
  local run_id="$1" target_attempt="$2" pid="$3" log_file="$4"
  local elapsed=0 snapshot d_state d_attempt l_state
  while (( elapsed < 600 )); do
    if ! kill -0 "$pid" 2>/dev/null; then
      echo "NetForge exited before crash point; inspect $log_file" >&2
      cat "$log_file" >&2
      return 1
    fi
    snapshot="$(job_snapshot "$run_id")"
    IFS='|' read -r d_state d_attempt l_state _ <<< "$snapshot"
    if [[ "$d_state" == "RUNNING" && "$d_attempt" -ge "$target_attempt" && ( "$l_state" == "COMPLETED" || "$l_state" == "FAILED" || "$l_state" == "MISSING" ) ]]; then
      printf 'Reached crash point: run=%s docling_state=%s attempt=%s datalab_state=%s\n' "$run_id" "$d_state" "$d_attempt" "$l_state"
      return 0
    fi
    if [[ "$d_state" == "COMPLETED" || "$d_state" == "FAILED" ]]; then
      echo "Docling became terminal before crash point (run=$run_id attempt=$d_attempt); use a slower PDF/image" >&2
      cat "$log_file" >&2
      return 1
    fi
    sleep 0.1
    (( elapsed += 1 ))
  done
  echo "timed out waiting for running Docling attempt $target_attempt (run=$run_id)" >&2
  cat "$log_file" >&2
  return 1
}

start_process() {
  local kind="$1" manifest="$2" log_file="$3"
  if [[ "$kind" == "new" ]]; then
    "$BINARY" ocr-batch "$CASE_INPUT_DIR" "$REPORT_BASE.json" >"$log_file" 2>&1 &
  else
    "$BINARY" ocr-batch-resume "$manifest" >"$log_file" 2>&1 &
  fi
  LAST_PID=$!
}

manifest_run_id() {
  python3 - "$1" <<'PY'
import json, sys
with open(sys.argv[1], encoding="utf-8") as f:
    m=json.load(f)
for item in m["report"]["items"]:
    if item.get("run_id"):
        print(item["run_id"])
        break
PY
}

kill_real_process() {
  local pid="$1" log_file="$2" run_id="$3" scenario="$4"
  record_event "$scenario" "SIGKILL" "$run_id" "SIGKILL" "NetForge batch process killed while Docling attempt was RUNNING"
  echo "Sending SIGKILL to NetForge process PID $pid (real process termination)"
  kill -KILL "$pid"
  set +e
  wait "$pid"
  local rc=$?
  set -e
  if [[ "$rc" -ne 137 && "$rc" -ne 9 ]]; then
    echo "process exit after SIGKILL was $rc, expected 137" >&2
    cat "$log_file" >&2
  fi
}

stop_gracefully() {
  local pid="$1" log_file="$2" run_id="$3" scenario="$4"
  record_event "$scenario" "SIGTERM" "$run_id" "SIGTERM" "Graceful shutdown requested while Docling attempt was RUNNING"
  echo "Sending SIGTERM to NetForge process PID $pid"
  kill -TERM "$pid"
  set +e
  wait "$pid"
  local rc=$?
  set -e
  echo "NetForge exited after SIGTERM with status $rc"
}

interrupt_postgres() {
  local pid="$1" run_id="$2" scenario="$3"
  [[ "${NETFORGE_ALLOW_POSTGRES_RESTART:-}" == "1" ]] || { echo "postgres-outage stops the whole PostgreSQL container; set NETFORGE_ALLOW_POSTGRES_RESTART=1 only when interruption is safe" >&2; return 2; }
  record_event "$scenario" "POSTGRES_STOP" "$run_id" "" "Docker container $POSTGRES_CONTAINER stopped during an active OCR attempt"
  echo "Stopping PostgreSQL container $POSTGRES_CONTAINER for 7 seconds (explicitly enabled)."
  docker stop --time 0 "$POSTGRES_CONTAINER" >/dev/null
  sleep 7
  docker start "$POSTGRES_CONTAINER" >/dev/null
  for _ in $(seq 1 60); do
    if docker exec "$POSTGRES_CONTAINER" pg_isready -U "$DB_USER" -d "$DB_NAME" >/dev/null 2>&1; then
      echo "PostgreSQL is ready again."
      break
    fi
    sleep 1
  done
  docker exec "$POSTGRES_CONTAINER" pg_isready -U "$DB_USER" -d "$DB_NAME" >/dev/null
  record_event "$scenario" "POSTGRES_START" "$run_id" "" "Docker container $POSTGRES_CONTAINER restarted and PostgreSQL is ready"
  if kill -0 "$pid" 2>/dev/null; then
    set +e
    wait "$pid"
    set -e
  fi
}

finish_with_new_worker() {
  local manifest="$1" log_file="$2"
  "$BINARY" ocr-batch-resume "$manifest" >"$log_file" 2>&1
  cat "$log_file"
}

run_scenario() {
  local mode="$1" file="$2" target_attempt=1 run_id manifest rc
  local max_crashes=1
  local stamp case_dir log_file
  stamp="$(date -u +%Y%m%dT%H%M%SZ)-$RANDOM"
  case_dir="$TMP_ROOT/$mode/input"
  mkdir -p "$case_dir"
  cp -- "$file" "$case_dir/$(basename "$file")"
  CASE_INPUT_DIR="$case_dir"
  REPORT_BASE="$ROOT_DIR/output-crash-$mode-$stamp"
  manifest="$REPORT_BASE.resume.json"
  log_file="$TMP_ROOT/$mode.log"
  CRASH_EVENT_FILE="$TMP_ROOT/$mode.events.jsonl"
  : > "$CRASH_EVENT_FILE"
  mkdir -p "$TMP_ROOT/$mode"

  echo
  echo "=== Crash scenario: $mode | input: $(basename "$file") ==="
  if [[ "$mode" == "retry-exhaust" ]]; then max_crashes=3; fi
  for (( target_attempt=1; target_attempt <= max_crashes; target_attempt++ )); do
    if (( target_attempt == 1 )); then start_process new "$manifest" "$log_file"; else start_process resume "$manifest" "$log_file"; fi
    LAST_PID="$LAST_PID"
    run_id=""
    for _ in $(seq 1 300); do
      if [[ -f "$manifest" ]]; then
        run_id="$(manifest_run_id "$manifest")"
        [[ -n "$run_id" ]] && break
      fi
      kill -0 "$LAST_PID" 2>/dev/null || { cat "$log_file" >&2; return 1; }
      sleep 0.1
    done
    [[ -f "$manifest" ]] || { echo "batch resume manifest was not created" >&2; cat "$log_file" >&2; return 1; }
    [[ -n "$run_id" ]] || { echo "manifest has no accepted run ID" >&2; cat "$log_file" >&2; return 1; }
    wait_for_target_attempt "$run_id" "$target_attempt" "$LAST_PID" "$log_file"
    case "$mode" in
      graceful-stop) stop_gracefully "$LAST_PID" "$log_file" "$run_id" "$mode" ;;
      postgres-outage) interrupt_postgres "$LAST_PID" "$run_id" "$mode" ;;
      *) kill_real_process "$LAST_PID" "$log_file" "$run_id" "$mode" ;;
    esac
    if [[ "$mode" == "lease-expiry" ]]; then
      echo "No worker is running. Waiting 17 seconds for the 15-second lease to expire."
      sleep 17
    fi
  done

  if [[ "$mode" == "retry-exhaust" ]]; then
    echo "Three real process deaths were induced on the same Docling job; starting a clean worker to recover the expired final lease."
  elif [[ "$mode" == "abrupt-restart" ]]; then
    echo "The whole ocr-batch process was SIGKILLed; starting a new process from its persisted manifest."
  else
    echo "Starting a new worker process from the persisted batch manifest."
  fi
  if [[ -f "$manifest" ]]; then
    finish_with_new_worker "$manifest" "$TMP_ROOT/$mode-resume.log"
  elif [[ -f "$REPORT_BASE.json" ]]; then
    echo "The original batch process completed recovery and removed its manifest; keeping its completed report."
  else
    echo "Batch process produced neither a resume manifest nor a final JSON report" >&2
    return 1
  fi
  if [[ -s "$CRASH_EVENT_FILE" ]]; then
    python3 - "$REPORT_BASE.json" "$CRASH_EVENT_FILE" <<'PY'
import json,sys
report_path,event_path=sys.argv[1:]
with open(report_path,encoding="utf-8") as f: report=json.load(f)
with open(event_path,encoding="utf-8") as f: report["crash_events"]=[json.loads(line) for line in f if line.strip()]
with open(report_path,"w",encoding="utf-8") as f: json.dump(report,f,indent=2,ensure_ascii=False); f.write("\n")
PY
    "$BINARY" ocr-batch-report "$REPORT_BASE.json"
  fi
  echo "Final job state for run $run_id:"
  pg_query "SELECT job_type || '|' || current_state || '|attempts=' || attempt_count || '|retry_limit=' || retry_limit || '|abandoned=' || consecutive_abandoned_attempts || '|' || failure_reason FROM jobs WHERE run_id=$run_id ORDER BY id"
  echo "Reports: $REPORT_BASE.json and $REPORT_BASE.md"
}

case "$SCENARIO" in
  random-crash)
    picked="$(choose_file)"; run_scenario random-crash "$picked" ;;
  retry-exhaust)
    picked="$(choose_file)"; run_scenario retry-exhaust "$picked" ;;
  lease-expiry)
    picked="$(choose_file)"; run_scenario lease-expiry "$picked" ;;
  new-worker-resume)
    picked="$(choose_file)"; run_scenario new-worker-resume "$picked" ;;
  abrupt-restart)
    picked="$(choose_file)"; run_scenario abrupt-restart "$picked" ;;
  graceful-stop)
    picked="$(choose_file)"; run_scenario graceful-stop "$picked" ;;
  postgres-outage)
    picked="$(choose_file)"; run_scenario postgres-outage "$picked" ;;
  all)
    if [[ -n "$REQUESTED_FILE" ]]; then picked="$INPUT_DIR/$REQUESTED_FILE"; else picked="$(choose_file)"; fi
    random_pick="$(choose_random_file)"
    run_scenario random-crash "$random_pick"
    run_scenario retry-exhaust "$picked"
    run_scenario lease-expiry "$picked"
    run_scenario new-worker-resume "$picked"
    run_scenario abrupt-restart "$picked"
    run_scenario graceful-stop "$picked"
    ;;
  *)
    echo "unknown scenario: $SCENARIO" >&2
    exit 2
    ;;
esac
