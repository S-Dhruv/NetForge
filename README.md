# NetForge

NetForge is a durable Go job processing engine. OCR benchmarking is its first example workload: integrations submit jobs to the engine, which handles persistence, bounded workers, retries, leases, recovery, and result retention. The OCR comparison method is an example application's concern, not the engine's purpose.

**Project finish line (2026-11-28):** Demonstrate that the engine reliably executes and preserves results for a real workload, make the workflow reproducible and inspectable, document its limits, and publish engineering blogs. A small second integration, within OCR or another domain, is optional if it demonstrates engine reuse without expanding the core. The broader roadmap below is not required to finish NetForge.

## Current scope

M0–M3 established the job engine: durable jobs, bounded workers, retry scheduling, leases, and expired-attempt recovery. M3 acceptance was met on 2026-11-24. PostgreSQL integration and full/race test results are recorded in [`docs/progress.md`](docs/progress.md). The crash lab also exercised actual process termination and PostgreSQL interruption; see the recorded outcomes and limits there.

M4 has a one-image benchmark and a mixed-format batch CLI. Each referenced file creates Docling + RapidOCR, Datalab, and reference-preparation jobs in PostgreSQL; workers execute and persist all three outputs before scoring. Datalab is asked for Markdown; the adapter converts embedded HTML fragments (including tables) to Markdown, saves the provider text as a Datalab-only `.md`, and retains the raw JSON response envelope as `.raw`.

## Roadmap

- **M4 — OCR Benchmark:** per-file Docling and Datalab inference plus a reference worker job, verified text, metrics, and persisted report.
- **M5 — Workflow reliability:** only orchestration behavior needed by the first benchmark.
- **M6 — Documents and datasets:** PDFs, batches, and additional evaluation types.
- **M7 — Heterogeneous execution:** local and external model execution where justified.
- **M8 — Analytics and reproducibility:** historical comparisons and recorded run context.
- **M9 — Optional routing and hardening:** consider routing only after trustworthy benchmark evidence.

The current focus is M4. Later milestones are not part of the immediate task.

## Demo from a fresh clone

The demo uses the synthetic receipt in `testdata/demo/`. It creates a durable run, executes Docling + RapidOCR and Datalab jobs, saves their terminal outputs in PostgreSQL, and writes a readable batch report. The reference text and its review record are for this generated image only; the result does not establish which OCR provider is generally better.

Prerequisites: Go 1.27.2 or newer, Docker Compose, Python 3.10 or newer, a Datalab Convert API key, and the local [Docling CLI with its RapidOCR extra](https://github.com/docling-project/docling/blob/main/docs/getting_started/installation.md). From the repository root:

```sh
python3 -m venv .venv
. .venv/bin/activate
python -m pip install 'docling[rapidocr]'
cp .env.example .env
# Edit .env: use the same new password in POSTGRES_PASSWORD and DATABASE_URL;
# set DATALAB_API_KEY. Set DATALAB_RESULT_HOSTS if the API returns signed result URLs.
set -a; . ./.env; set +a
docker compose up -d
until docker compose exec -T postgres pg_isready -U netforge -d netforge >/dev/null 2>&1; do sleep 1; done
```

On a new Compose volume, apply all migrations in order. Do not use this setup command against a database with existing application data:

```sh
for migration in \
  migrations/00001_init.up.sql \
  migrations/00002_update_to_db.sql \
  migrations/00003_add_retry_at.sql \
  migrations/00004_add_job_attempts.sql \
  migrations/00005_add_attempt_leases_and_recovery.sql \
  migrations/00006_add_job_outputs.sql \
  migrations/00007_add_attempt_worker_id.sql \
  migrations/00008_add_reference_hash.sql; do
  docker compose exec -T postgres psql -v ON_ERROR_STOP=1 -U netforge -d netforge < "$migration"
done
```

Run the demo and inspect its output:

```sh
go run . ocr-intake testdata/demo demo_receipt.png
go run . ocr-batch testdata/demo output-demo/demo.json
go run . ocr-batch-report output-demo/demo.json
cat output-demo/demo.md
```

The batch report lists each run ID, job state, attempts, worker history, extracted text, and any scored CER/WER. `ocr-batch-report` rebuilds Markdown from saved JSON without calling either provider. If the process stops mid-batch, resume with `go run . ocr-batch-resume output-demo/demo.resume.json`. The original input and reference bytes are retained in PostgreSQL after acceptance; use only synthetic or approved data (see the [data policy](docs/ocr-data-policy.md)).

The first live run of this fixture and its limits are recorded in [synthetic demo evidence](docs/demo-run.md).

## Other commands and verification

Scan an input folder once and validate a named image:

```sh
go run . ocr-intake /path/to/inputs A01_clean_native.png
```

The command checks that the file decodes as PNG, with limits of 10 MiB and 16 megapixels. It prints the accepted path or exits with an error. This is the intake step before job creation.

Migration 00007 adds the worker identity to attempts; 00008 freezes the accepted reference SHA-256 and review record on each OCR run. Set `DATABASE_URL` and `DATALAB_API_KEY`, plus `DATALAB_RESULT_HOSTS` when the provider uses signed-result hosts, and optional `DOCLING_BINARY`, `DATALAB_MODE`, and `OCR_REFERENCES_DIR`. API keys are never sent to cross-origin signed-result hosts. The reference worker processes text, but it is not a review; a hash-matched `.review.json` sidecar must confirm transcription and every page before CER/WER is scored. See `testdata/ocr-references/README.md` for the required fields.

```sh
go run . ocr-benchmark /path/to/inputs A01_clean_native.png /path/to/verified-reference.md /path/to/outputs
go run . ocr-resume <run-id> /path/to/outputs
go run . ocr-report <run-id>
```

The first command prints the durable run ID before running the engines. `ocr-resume` completes eligible retries or republishes terminal results if an earlier output-folder write failed. Each run has its own output subfolder containing per-engine raw/text or failure files and `report.json`. The report is also retrievable from PostgreSQL. Runs use the saved PNG bytes and Datalab mode, so removing the original input file after acceptance does not break retries.

To process the whole top-level folder and produce combined JSON and readable Markdown reports:

```sh
set -a; source .env; set +a
go run . ocr-batch /path/to/inputs /path/to/combined-report.json
go run . ocr-batch-report /path/to/combined-report.json
```

Batch accepts `.png`, `.jpg`, `.jpeg`, `.pdf`, `.doc`, `.docx`, `.ppt`, `.pptx`, and `.txt` files up to 10 MiB. Raster files are fully decoded with a 16-megapixel cap; PDF and Office signatures are checked; OOXML ZIP paths and expanded-size/ratio limits are checked; TXT must be valid UTF-8 without NUL bytes. This is intake validation, not a guarantee against every hostile parser payload. Matching sidecars or bundled references get a worker job; missing references let inference run without CER/WER. Each input gets its own durable NetForge run. Terminal JSON is saved to PostgreSQL before output-directory creation/export, so `ocr-resume` can safely re-export after filesystem errors. PostgreSQL retains each run's output.

`ocr-batch-report` rebuilds Markdown from saved JSON without running OCR. It summarizes macro-average CER/WER, paired engine comparisons, reference coverage, and scope warnings. Its run ledger lists every input's run ID, reference-job status, both engine statuses/attempts/scores, and a PASS, REVIEW, FAIL, or INCOMPLETE outcome; detailed sections include failure reasons and outputs. When a current reference file differs from the text saved in the original run, it also calculates an explicitly labeled offline re-score from saved OCR output; this does not replace the original worker evidence. CER/WER are error rates (lower is better) and may exceed 100% when output is longer than the reference.

Review [the OCR data handling policy](docs/ocr-data-policy.md) before using non-synthetic material. The Compose database binds to `127.0.0.1`; its fallback password is for local development only. Set a unique `POSTGRES_PASSWORD` before sharing or deploying the service. NetForge currently has no retention/deletion scheduler or application-level encryption-at-rest.

For real process-crash recovery, run the crash lab against the configured local PostgreSQL and live OCR providers:

```sh
scripts/ocr-crash-lab.sh all /path/to/inputs
# Or run one scenario, optionally pinning a filename:
scripts/ocr-crash-lab.sh retry-exhaust /path/to/inputs A03_scanned_form.pdf
```

The lab builds NetForge, starts `ocr-batch`, waits until the Docling job owns a RUNNING attempt, and sends the actual process `SIGKILL` or `SIGTERM`. It never edits job or lease rows to imitate a crash. Scenarios cover random process death, retry exhaustion, lease expiry, a new worker resume, abrupt batch restart, and graceful stop. `postgres-outage` stops/restarts the whole PostgreSQL container; it requires the explicit `NETFORGE_ALLOW_POSTGRES_RESTART=1` opt-in and should only be run when a brief local database interruption is safe. Reports record crash events plus each job attempt's queue time, worker identity, heartbeat, lease expiry, result/failure, and recovery. The lab needs `.env` (or exported `DATABASE_URL` and provider settings), Docker with `netforge-postgres` running, and migrations through 00008. Reports are retained as `output-crash-*.json` and `.md`; an interrupted batch keeps a `.resume.json` manifest until recovery finishes.

Requirements and commands:

```sh
go test -count=1 './...'
go build './...'
```

PostgreSQL integration tests require a disposable database with migrations through 00008 and `DATABASE_URL`; run `go test -p 1 -count=1 './...'` to avoid cross-package interference among tests that expect no pending jobs. Do not point integration tests at valuable data.

## Project documents

- [`docs/SPECIFICATION.md`](docs/SPECIFICATION.md): product contract, architecture, engineering and teaching rules.
- [`docs/milestones.md`](docs/milestones.md): current scope and acceptance gates.
- [`docs/architecture.md`](docs/architecture.md): target OCR boundary and existing engine.
- [`docs/progress.md`](docs/progress.md): chronological evidence and decisions.
- [`docs/next-session.md`](docs/next-session.md): current handoff and one small next step.
- [`docs/code-review-blog-plan.md`](docs/code-review-blog-plan.md): reading order and evidence method for understanding the engine and writing about it.
