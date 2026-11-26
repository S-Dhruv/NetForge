# NetForge — persistent agent memory

Last reviewed: 2026-11-26. Based on the current working tree, including existing
uncommitted changes. This is a compact resume guide; code determines implemented
behavior, and the specification defines intended behavior. Verify changed files
instead of rereading the whole documentation set each session.

## Purpose and working contract

NetForge is pivoting to a distributed OCR benchmarking and document
intelligence platform. The existing durable Go job engine remains the
domain-agnostic foundation; no OCR adapters or benchmark pipeline exist yet. Dhruv is learning systems engineering to explore career
fit; strong DSA, Python/Java experience, light C++, new to Go.

- Learner owns implementation. Do not write/overwrite `.go` files without an
  explicit request. Documentation maintenance is authorized.
- Stage 0 default: explain goal, constraints, acceptance, concept, and one small
  task; no code snippets or prescribed fields/schema. Stage 1: review their
  attempt and give graduated hints; full solutions only on explicit request.
- Learning-first mentoring (2026-11-23): for implementation questions, establish
  the problem and Go concepts before proposing code; invite a learner design
  when useful, then challenge assumptions and failure modes. Prefer hints and
  pseudocode. Keep concurrency, scheduling, transactions, retries, and
  cancellation learner-owned unless full code is explicitly requested. Review
  correctness beyond build/test results.
- Acknowledge correct reasoning before corrections. Explain unfamiliar technical
  terms immediately in brackets. Own incorrect advice plainly.
- Progress requires observed evidence. Separate historical test results, current
  inspection, and commands actually run this session.
- Prefer standard library, small changes, CLI first, modular monolith, PostgreSQL.
  Defer microservices, Kafka, Kubernetes, extra databases, and speculative layers.
- Target at-least-once execution with idempotency; never promise exactly-once.
  Persist accepted work; eventually enforce leases, bounded retries, and recovery.
- OCR comparisons must use verified references and transparent, reproducible
  metrics. Do not claim general model superiority from one sample. Keep the
  active scope small; the user says the work is becoming draining.

## Current checkpoint

M0 and M1 recorded complete; M1 restart durability was observed on 2026-10-25.
**M2 and M3 complete (M3 acceptance met 2026-11-24). M4 has started at the
design stage.** M5–M9 have not started.

Implemented: job lifecycle, memory/Postgres storage, atomic claims, bounded
workers, pool cancellation, signal context in main, per-job timeout contexts,
retry tracking/exhaustion, and a menu-driven CLI path for job inspection or the
worker demo. The inspection path validates a positive job ID, uses `FindByID`,
prints operational details without the payload, and returns action errors to the
menu. Each selected action runs synchronously and the menu handles its returned
error before continuing. The project build passed after this CLI change. After
applying migration 00002 locally, a read-only lookup for job 1 returned the
expected `job 1 not found`. User then ran the demo and inspected a created job:
it showed `FAILED`, 6 of 6 attempts, and a latest duration of about 3 seconds;
repeated inspection returned the persisted result. User confirms both malformed
and missing job-ID cases return as intended. Worker tests cover outcome
branches, invalid inputs, persistence errors, and cancellation signaling. User
previously confirmed retry tests looked good and now reports the full test suite
returned OK; exact outputs were not shared. User confirms the Ctrl+C shutdown
left recoverable work. M2 is complete on this user-reported evidence. The M3
persisted retry-scheduling slice is implemented and user-reported complete.
The retry-delay helper is connected to worker
outcomes, memory/Postgres eligibility, and the pool claimer. A new migration adds
the persisted retry time. Production `go build` and `git diff --check` passed in
the earlier integration session. Focused tests cover memory eligibility,
outcome scheduling, claimer wait/resume, and cancellation. On 2026-11-18, user
provided verbose output showing the job and corrected worker suites both
passed. An earlier worker command failed because the package path was mistyped
as `./internal/wroker`; the subsequent `./internal/worker` run passed. The
opt-in PostgreSQL integration test requires `DATABASE_URL`, migration 00003,
and a test database with no waiting or stalled jobs. The test file reads
`DATABASE_URL`, matching `main.go`; neither loads `.env` automatically, so the
variable must be exported. A prior Postgres package run returned OK in 0.004s
and likely skipped; this was superseded by the later verbose test against the
isolated database.
The first live retry-database test reached cleanup but failed because the
database handle closed before `t.Cleanup` tried to delete the test rows. The
close is now registered as an earlier cleanup callback so row cleanup runs
first. User reports that the Postgres integration test passed against the
isolated database, the demo ended `FAILED` at 6/6 attempts with a latest
duration around 3s, and the full `go test -count=1 './...'` suite returned
`ok`. Exact full-suite output was not shared. M3 lease/recovery is now complete.

**Accepted M3 retry policy shape:** For temporary failures, wait `B`, `B`, `2B`,
`4B`, then keep doubling up to a maximum; apply bounded jitter. With
`RetryLimit=5`, these are the five waits before attempts 2–6; attempt 6 has no
following wait. Use attempt count/error category for the first version, keep
duration as telemetry, and let any available worker claim a due job. Numeric
baseline/cap are provisional (example: 1s / 4s).

**Current M4 task (design only):** Define a minimal OCR benchmark: one plain-text
image, manually verified reference, two independent inference jobs, persisted raw
outputs, deterministic CER/WER and latency, and a retrievable comparison report.
No OCR packages, adapters, dependencies, or engine choices exist yet. Discuss
integration requirements before selecting engines. Keep scope deliberately
small: the user says the project is becoming draining. The user selected
`/home/dhruv/Desktop/OCR_Manual_Test_Pack/inputs/A01_clean_native.png` and
provided exact visible reference text. It is a clear single-page printed report
with identifiers, amount, percentage, and URL cases. A PNG preserves visible
pixels only; the “Open the case register” hyperlink target cannot be recovered
from this image and is outside OCR text scoring. Next: discuss local/hosted
execution and other integration requirements before engine selection.

## Code map and actual behavior

| Path | Responsibility / important detail |
| --- | --- |
| `go.mod` | Module `netforge`, declared Go `1.27.2`, pgx/v5 `v5.11.0`; installed toolchain not rechecked for this documentation task. |
| `internal/job/job.go`, `attempt.go`, `state.go` | Job data includes retry limit, attempt count, current attempt ID, consecutive abandonment count, latest completed duration, and retry eligibility. Attempt records hold start, last heartbeat, lease expiry, normal end or recovery time, outcome, optional duration, category, and failure reason. |
| `internal/job/run.go` | `RunTask` groups jobs; `InitializeRun` validates query, defaults max jobs to 6. Dependency orchestration is future work. |
| `internal/job/errors.go` | nil succeeds; `ErrNetworkTimeout` and `JobCreationError` are temporary; all other errors are permanent. Raw context errors are not specially classified. |
| `internal/job/retry_policy.go` | M3 delay calculation. First two target waits are equal, later targets double to a cap; actual waits use nonzero half-to-full jitter. The worker now persists the calculated eligibility time for retryable failures. |
| `internal/job/repository.go` | Broad Job + Run storage interface, including attempt history, lease renewal, expiry recovery, and next claimer wake time. |
| `internal/job/memory_repository.go` | Mutex-protected jobs and attempt maps. Claims create lease-backed attempt starts; renewal updates last heartbeat and expiry; recovery marks expired attempts abandoned and moves jobs through retry or human-review failure. Covered by memory tests. |
| `internal/storage/postgres/postgres_repository.go` | `database/sql` repository; claims, attempt starts, outcomes, and expired-attempt recovery use transactions. Renewal and completion reject expired or replaced owners. Migrations 00004/00005 were applied in disposable `netforge_m3_test` for integration verification. |
| `internal/worker/worker.go` | `RunWorkers` renews active leases, retries one transient renewal error after 100ms, cancels and discards results when ownership cannot be confirmed, and frees the worker slot only after the handler exits. It saves duration and failure reason when ownership remains valid. Covered by worker tests and PostgreSQL crash-window integration. |
| `internal/worker/claimer.go` | `PoolFunction` recovers expired attempts before claiming and waits for the next retry or active lease expiry when idle. Covered by worker tests. |
| `main.go` | Job inspection prints attempt history, last confirmed alive time, lease expiry, recovery detection, and failure reason without printing payload. |
| `migrations/00001_init.*.sql` through `00005_add_attempt_leases_and_recovery.sql` | Incremental schema through retry scheduling, attempt history, lease timestamps, recovery time, and abandonment count. Apply 00004 and 00005 after 00003 before Postgres verification. |
| `docker-compose.yml` | PostgreSQL 16 Alpine, host port 5432, named persistent volume. `.env` is private; never copy its contents into memory or logs. |

Cancellation stops new claims/sends and closes the jobs channel, then waits for
workers. Handlers must cooperate with their context: timeout does not forcibly
interrupt arbitrary Go code. Final state writes use `context.WithoutCancel(ctx)`.
Worker success becomes `COMPLETED`, temporary failure `STALLED` with a persisted
retry time, permanent failure `FAILED`. The pool returns persistence errors;
handler errors become job states. If a scheduled retry is pending while the pool
is idle, the claimer waits for it without occupying a worker.

## Known gaps and documentation traps

- The user's adjusted demo uses 5s work / 3s timeout and ended `FAILED` on
  attempt 6 of 6. Each handler attempt times out; retry delays are scheduled
  between attempts.
- M3 crash-window tests simulate lease expiry through database updates; they do
  not terminate and restart an actual process. Broader restart behavior remains
  follow-up hardening.
- Postgres `UpdateState` does not validate domain transitions or missing IDs,
  despite its comment; memory storage does validate transitions.
- Workers still never update run status; `FindRunByID` now returns stored status
  and defaults to `WAITING` for empty or unrecognized stored values.
- Memory storage returns shared pointers; its mutex does not protect arbitrary
  caller access after return. Passing existing race tests is not a general proof.
- The retry scheduling Postgres integration test is opt-in and guarded against
  existing WAITING/STALLED jobs. Broader Postgres integration and restart checks
  remain manual.
- `architecture.md` describes the OCR target boundary, not implemented OCR behavior.
- `llm-tutor-brief.md` and `next-session.md` now reflect the OCR pivot; older design
  notes still contain superseded research-product proposals. Current code uses
  fixed consumers plus free-slot signals and cooperative handler cancellation.
- `netforge_project_context/` is an old bootstrap context pack with obsolete
  planning checkpoints; use active root `docs/` for current work.

The attempt-history/lease/recovery slice has passing memory, worker/claimer, retry-policy, PostgreSQL integration, and crash-window simulation tests. Physical process termination/restart remains untested.

## Verification and evidence

Current M3 attempt-history/lease/recovery implementation: `DATABASE_URL=... go test -count=1 -timeout 60s './...'` and `DATABASE_URL=... go test -race -count=1 -timeout 60s './...'` passed against disposable `netforge_m3_test`. The PostgreSQL integration passed separately with verbose output. `FindRunByID` defaults status to `WAITING` and maps valid stored state; tests verified `WAITING`, `RUNNING`, and empty-value fallback. Crash-window integration tests passed for after-claim, during-handler, and before-outcome-persistence scenarios. These tests simulate lease expiry and recovery; they do not kill/restart a process. `git diff --check` passed.

Existing tests cover transitions; memory CRUD/concurrency/claiming; five mixed
worker outcomes; pool claims; cancellation before claim and between jobs; slow
job deadline with fast job completion. New retry scheduling tests cover memory
claim eligibility, worker outcome timestamps, pool wait/resume and cancellation.
The opt-in Postgres test covers persisted eligibility and due-time claims.

Latest user-provided retry verification (2026-11-18): verbose `internal/job`
and corrected `internal/worker` runs both ended in `PASS` / `ok`. The pasted
output includes an earlier failed command caused by the misspelled package path
`./internal/wroker`; the corrected command passed. The latest Postgres
integration run against the isolated test database passed according to the
user; exact output was not shared. The prior run failed only in cleanup with
`sql: database is closed`; database close now uses an earlier-registered
cleanup callback, so row cleanup runs first. User then ran the adjusted demo
and reports a job ended `FAILED` at 6/6 attempts with latest attempt duration
about 3s. This confirms attempt execution and exhaustion, but the total demo
runtime was not reported to independently observe wait duration. The user also
reports the full `go test -count=1 './...'` command returned `ok`; exact output
was not shared. This remains user-reported, not independently rerun, evidence.

Historical evidence: worker tests and race tests passed 2026-11-12; deadline test
and other four worker tests passed 2026-11-15 according to `progress.md`.
On 2026-11-16, repository claim behavior and tests were edited, then gofmt ran;
no tests, build, database, or application were run for those edits. `00002_update_to_db.sql`
adds metadata to an existing jobs table and stores elapsed duration as nanoseconds.
It was applied to the local Compose database on 2026-11-16; the three columns
were verified as BIGINT and NOT NULL. Other databases still need this migration.
The retry helper was formatted and the project built on 2026-11-16. On the same
date, `go test -count=1 -v ./internal/job` passed with the new target-sequence,
invalid-input, jitter-bound, and tiny-duration cases.

Use relevant checks after implementation (quote `./...` to avoid zsh autocorrect):

```sh
go test -count=1 -timeout 20s -v ./internal/worker
go test -race -count=1 -timeout 30s ./internal/worker
go test -count=1 -v ./internal/job
go test -race -count=1 './...'
go build './...'
go vet './...'
```

Run the main demo intentionally: it writes three runs/jobs and normally takes
about 3 seconds with the current 3s handler / 5s deadline. Database integration
requires a disposable database.

## Reading and update protocol

At resume: read this guide, inspect `git status --short` and relevant changed
code, then consult `next-session.md` if needed. Preserve pre-existing edits.
For current task conflicts, inspect code and the latest `progress.md` /
`next-session.md`; specification remains the product/teaching contract.

After meaningful progress, update this guide's review date, checkpoint, actual
behavior, known gaps, verification, and next acceptance criteria. Replace stale
facts rather than growing a transcript. Also:

- Append dated evidence and next task to `progress.md`.
- Refresh `next-session.md` when the handoff changes.
- Update `milestones.md` only when acceptance evidence changes.
- Record learner decisions/sharpening in `design-thinking-log.md` and its table;
  teaching insights/preferences in `teaching-notes.md`.
- Update architecture and ADRs only for real design decisions; sync README and
  tutor brief when their summaries change. Never invent progress or decisions.

Read deeper only as needed: `SPECIFICATION.md` for requirements (§4), lifecycle
(§5), architecture (§6), research (§7), reliability/security (§8), tests (§9),
gates (§10), teaching (§13), done/memory (§14–15); `architecture.md` for intended
design; `milestones.md` for gates; `progress.md` for history; `teaching-notes.md`
for pedagogy; `design-thinking-log.md` for learner reasoning; `decisions/` for
ADRs; `evaluation.md` for future research evaluation. `Working.md` and
`ProgressMeter.md` are personal journals, not implementation evidence.
