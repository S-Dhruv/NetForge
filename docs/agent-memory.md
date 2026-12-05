# NetForge — persistent agent memory

Last reviewed: 2026-12-05. Based on the current working tree, including existing
uncommitted changes. This is a compact resume guide; code determines implemented
behavior, and the specification defines intended behavior. Verify changed files
instead of rereading the whole documentation set each session.

## Purpose and working contract

**2026-12-05 pre-push/demo review:** The user wants to show NetForge in a job application, with a bounded demo rather than finish the broader roadmap. Current local checks: `GOCACHE=/tmp/netforge-review-go-cache go test -p 1 -count=1 -timeout 120s './...'`, the equivalent `go test -race`, `go build './...'`, `go vet './...'`, and `git diff --check` passed. PostgreSQL integration tests skipped because `DATABASE_URL` was unset; the live OCR test was not enabled. `docling` was unavailable in this shell. No database, provider, or push action was taken. The working tree has substantial uncommitted OCR code and docs; `netforge` is a tracked 15 MB ELF binary. The README's M3 claim that physical restart is only follow-up is stale after the recorded crash lab, and its quick start lacks a fresh-clone migration/setup sequence and a bundled runnable input. Next small task: make a short, self-contained demo path with exact prerequisites and one synthetic input/evidence artifact, then verify it on a disposable database before committing and pushing. Keep OCR accuracy claims scoped to reviewed references. No Go implementation changed in this review.

**2026-12-05 demo closeout (user explicitly requested changes):** Added `testdata/demo/demo_receipt.png` and an exact synthetic reference plus hash-matched review sidecar; visually checked the generated image. README now gives fresh-clone prerequisites, Docling + RapidOCR install, `.env`, Compose startup, migrations 00001–00008, demo commands, and current crash evidence wording. Batch submission reserves its run ID in the manifest before PostgreSQL acceptance, then reuses an existing accepted run on resume; a focused integration test restores a reserved-only manifest after acceptance and checks reuse. Removed the 15 MB `netforge` binary from Git's index (local file retained) and ignored future builds; removed obsolete Compose `version`. `go test -p 1 -count=1 -timeout 120s './...'` passed with all PostgreSQL integration tests against a disposable `netforge_demo_review_20261205_1` database migrated through 00008; that DB was dropped. The post-change race suite (without DATABASE_URL), build, vet, diff check, and `ocr-intake` on the sample passed. Sourcing the project's `.env` revealed the configured Docling binary and Datalab key; a live synthetic batch run `1796463049780629825` then completed all three jobs on attempt 1, with a PASS ledger (Docling 0% CER/WER, Datalab 1.93%/3.45%). `ocr-batch-report` rebuilt Markdown offline. `docs/demo-run.md` records this single-fixture evidence. Local output is ignored by Git; no push occurred. Next: user reviews, commits, and pushes the working tree. No general OCR model ranking follows from one fixture.

**Final scope decision (clarified 2026-11-28):** The product is the durable job processing engine. OCR benchmarking is one example consumer; benchmark methodology and choosing the best OCR model are outside the engine's completion criteria. The learner may add one small integration in OCR or another domain to demonstrate reuse, then write blogs and move on. M5–M9 and a generic plugin platform are not completion requirements. Favor bounded closeout work on engine behavior and demonstrability. No Go implementation was requested in this clarification turn.

**Learning/review direction (2026-11-28):** The learner wants to read and understand the whole codebase while collecting evidence and explanations for blog posts. `docs/code-review-blog-plan.md` gives an entry-to-domain-to-storage-to-worker-to-OCR reading path, a claim/evidence/limit note method, topic grouping, and one first task. Review in small slices; do not write posts or code on the learner's behalf without a request. The 12 proposed topics are angles, not a requirement to publish 12 posts.

NetForge is a durable job processing engine demonstrated first with OCR benchmarking.
The durable Go job engine remains domain-agnostic. OCR supports single-image runs and a mixed-format folder batch, persists outputs, and exports reports. Dhruv is learning systems engineering to explore career
fit; strong DSA, Python/Java experience, light C++, new to Go.

- Learner owns implementation. Do not write/overwrite `.go` files without an
  explicit request. Documentation maintenance is authorized.
- Discuss each proposed implementation slice with the learner and reach a
  shared conclusion before writing code. The request to start planning does
  not settle the design or start implementation.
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
**M2 and M3 complete (M3 acceptance met 2026-11-24). M4 supports one-image and mixed-folder OCR runs with two provider jobs (Docling only for TXT) and, when a reference exists, a reference-preparation worker job. The later clean `output-4` full-folder run records 16 inputs, 31 successful provider jobs, 16 successful reference jobs, one intentional Datalab TXT skip, and no failures. `output-5` exposes a corrected A05 reference as an offline re-score; its saved JSON preserves the original run.**
M5–M9 have not started.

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

**Current M4 task:** Verify the mixed-format benchmark with curated references and both real providers. Each referenced item now creates two inference jobs plus an `ocr/reference-ground-truth` job; the worker validates/normalizes the reference, persists its completed output, and publication scores against that output. Datalab HTML fragments are converted to Markdown for scoring and a Datalab-only `.md` artifact is written beside its raw JSON envelope.
Product direction: NetForge is the execution engine; the OCR benchmark layer is
configurable around it, with a separate toolkit for each of two engines to handle
engine-specific input and connection details behind a simple shared input/output
boundary. User confirmed their existing local baseline is Docling + RapidOCR
and selected the hosted Datalab API as the other M4 comparison path. The
learner explicitly requested implementation of the discussed flow. `internal/ocr`
now contains intake, adapters, run execution, terminal delivery, and scoring.
Datalab Convert uses Markdown text, exact transcription, and a configurable mode
(Balanced default).
Keep scope deliberately small: the user says the project is becoming draining. The user selected
`/home/dhruv/Desktop/OCR_Manual_Test_Pack/inputs/A01_clean_native.png` and
provided a possible Markdown output to use when preparing the reference. It is a clear single-page printed report
with identifiers, amount, percentage, and URL cases. A PNG preserves visible
pixels only; the “Open the case register” hyperlink target cannot be recovered
from this image and is outside OCR text scoring. The earlier PoC report used
other documents and had no CER/WER; our local A01 Docling smoke produced Markdown.
The Datalab observations were from its Lite public interface, not an integrated
API run. The learner proposed a folder-based flow: validate the input's format
and size, submit work for both engines through NetForge, then save results to
an output folder or pass them to a judge. The learner chose a command that scans
the input folder once and asked Codex to implement intake. The `ocr-intake`
command takes a folder and explicit filename, checks the regular file, limits
input to 10 MiB and 16 megapixels, and decodes the PNG. It prints the accepted
path or exits with an error before job creation. The CLI build passed and A01
was accepted. Smoke checks rejected missing files and folders, invalid and
truncated PNGs, oversized files and dimensions, symbolic links, and nested
filenames. The learner also confirms the command accepted the PNG. The learner
decided results should be captured and returned only after a job reaches
COMPLETED or FAILED, once automatic retry has ended. NetForge continues managing
intermediate attempts. The learner agreed NetForge may retain successful OCR
data internally while recording terminal status, then deliver it to the output
folder. The learner selected PostgreSQL for internal OCR result retention so
the final result can survive a restart. This settles delivery order and storage
choice. The implementation adds a result-capable worker path while preserving
the existing error-only API. Accepted file bytes, reference text, hashes, and selected Datalab mode are persisted. Run-scoped claims execute two inference jobs and an optional reference-preparation job.
A successful output and completed attempt commit together; a failed job retains
its reason. Terminal outputs are exported to the run's output folder.
`ocr-resume` continues eligible work or republishes saved terminal results;
`ocr-report` retrieves the persisted JSON report. Full Go/race suites passed
against a disposable PostgreSQL database when run serially. Local Docling + RapidOCR converted A01. Live Datalab A01 calls succeeded previously; the new reference-worker and embedded-HTML conversion changes have only passed a build, not database or provider execution.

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
| `internal/storage/postgres/postgres_repository.go`, `ocr_repository.go` | `database/sql` repository; run-scoped claims/recovery, accepted mixed-format bytes/reference, atomic terminal outputs, persisted reports, and attempt worker identity. Migrations 00006–00007 provide output/OCR storage and worker IDs. |
| `internal/worker/worker.go` | Existing error-only API plus result-capable path. Lease ownership guards outcome persistence; successful output is sent to the repository only with COMPLETED. Pool workers record a process/worker ID on the claimed attempt. |
| `internal/worker/claimer.go` | `PoolFunction` recovers expired attempts before claiming and waits for the next retry or active lease expiry when idle. Covered by worker tests. |
| `internal/ocr/` | PNG single-file and mixed-format batch intake, Docling + RapidOCR and Datalab Convert, HTML-fragment to Markdown conversion, reference-job processing, visible-text CER/WER, and terminal output export. |
| `main.go` | Routes `ocr-intake`, `ocr-benchmark`, `ocr-batch`, `ocr-batch-report`, `ocr-batch-resume`, `ocr-resume`, and `ocr-report` before the existing menu. `ocr-batch-report` renders saved JSON without calling OCR, lists every run/job outcome, and identifies reference drift. |
| `migrations/00001_init.*.sql` through `00008_add_reference_hash.sql` | Incremental schema through job attempts, leases, OCR benchmark inputs, outputs/reports, worker IDs, frozen reference hashes, and review metadata. Apply migrations 00006–00008 after 00005 for the current OCR path. |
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
- Older M3 crash-window tests simulate lease expiry through database updates.
  Newer crash-lab scenarios separately terminate real `ocr-batch` processes,
  stop/restart the local PostgreSQL container, and verify recovery by a fresh
  process; see the 2026-11-27 progress entry.
- PDF page limits, parser sandboxing, egress restrictions for Docling, database
  at-rest encryption, retention/deletion automation, and backup encryption are
  not implemented. Intake now checks file signatures and bounded OOXML content;
  this does not make hostile PDFs/Office documents safe to parse.
- Postgres `UpdateState` does not validate domain transitions or missing IDs,
  despite its comment; memory storage does validate transitions.
- Workers still never update run status; `FindRunByID` now returns stored status
  and defaults to `WAITING` for empty or unrecognized stored values.
- Memory storage returns shared pointers; its mutex does not protect arbitrary
  caller access after return. Passing existing race tests is not a general proof.
- The retry scheduling Postgres integration test is opt-in and guarded against
  existing WAITING/STALLED jobs. The connection-pool closure integration test
  exercises two actual `sql.DB.Close()` failure points and waits for real lease
  expiry before recovery.
- Prior live Datalab calls succeeded. The newly added HTML-fragment normalization and reference worker path still need focused integration and live verification.
- The sample Markdown supplied in chat was phrased as a possible output, not a confirmed ground-truth file. A01's reference must be visually checked before scoring; the image footer and Report ID are worth checking.
- Datalab mode is stored, but exact provider and Docling model versions are not yet captured. The first report is a one-image workflow check.
- Older PostgreSQL integration tests assume an otherwise idle database. Run database suites with `-p 1` to avoid cross-package test interference.
- 2026-11-26 read-only review found the OCR path is close to the agreed flow but has open lifecycle gaps: cancelling a local Docling job can classify `context.Canceled` as permanent and persist FAILED; `ocr-resume` requires both provider prerequisites even if only one provider has unfinished work; report evaluation is blocked by an output-folder write failure; benchmark run status is never advanced from WAITING. The two-engine toolkit boundary is intentionally small and still hardcoded in job creation. Review these before a live benchmark. These are findings, not implemented fixes.
- `llm-tutor-brief.md` and `next-session.md` now reflect the OCR pivot; older design
  notes still contain superseded research-product proposals. Current code uses
  fixed consumers plus free-slot signals and cooperative handler cancellation.
- `netforge_project_context/` is an old bootstrap context pack with obsolete
  planning checkpoints; use active root `docs/` for current work.

The attempt-history/lease/recovery slice has passing memory, worker/claimer, retry-policy, PostgreSQL integration, and crash-window simulation tests. On 2026-11-27, actual SIGKILL and SIGTERM of `ocr-batch`, whole-container PostgreSQL stop/start, and closed application DB pools were exercised with recovery attempts. Current reports include event logs and per-attempt worker/queue history; see the latest progress entry and `output-crash-*` artifacts.

## Verification and evidence

2026-11-26 M4 implementation: `go test -p 1 -count=1 -timeout 120s './...'`
and `go test -race -p 1 -count=1 -timeout 120s './...'` passed against disposable
`netforge_ocr_test_20261126` with migrations through 00006 after run-scoped
recovery was added. The disposable database was then removed. A first parallel database
suite failed because the OCR integration test and an older crash-window test
claimed jobs in the same database concurrently; serial execution passed. The
focused PostgreSQL OCR transaction test passed. `go test -count=1 './...'`
without DATABASE_URL, `go build './...'`, `go vet './...'`, and `git diff
--check` passed after the final adapter timeout edit; the new deadline test passed.
Local Docling + RapidOCR converted A01 in about 14 seconds and produced Markdown.
No live Datalab request or actual two-provider benchmark was run.

Current M3 attempt-history/lease/recovery implementation: `DATABASE_URL=... go test -count=1 -timeout 60s './...'` and `DATABASE_URL=... go test -race -count=1 -timeout 60s './...'` passed against disposable `netforge_m3_test`. The PostgreSQL integration passed separately with verbose output. `FindRunByID` defaults status to `WAITING` and maps valid stored state; tests verified `WAITING`, `RUNNING`, and empty-value fallback. Crash-window integration tests passed for after-claim, during-handler, and before-outcome-persistence scenarios. These tests simulate lease expiry and recovery; they do not kill/restart a process. `git diff --check` passed.

2026-11-27 verification: Docker Compose PostgreSQL was running. Created disposable `netforge_test_20261127_codex01`, applied migrations 00001–00006, and ran `DATABASE_URL=... go test -p 1 -count=1 -timeout 120s './...'`: all packages passed, including PostgreSQL integration. The race-enabled equivalent also passed all packages. Removed the disposable database afterward; left the Compose service running. An earlier sandboxed attempt lacked localhost TCP access and failed to connect; rerunning with the required access succeeded. No implementation files changed in this verification turn.

Latest pre-crash-change full-suite verification (2026-11-27): With `NETFORGE_LIVE_OCR` explicitly unset, serial normal and race suites passed against a disposable database with migrations through 00006. After crash-history changes, the first full run against a fresh database with migrations 00001–00007 passed OCR and PostgreSQL integration (including actual pool closures) but reported `internal/job` failed without a visible reproducible assertion in truncated output. Immediate isolated `internal/job` rerun passed; a second fresh-database serial full run passed `internal/job`, `internal/ocr`, `internal/storage/postgres`, and `internal/worker`. Database was dropped by cleanup; Compose PostgreSQL remains running. `go build ./...`, `bash -n scripts/ocr-crash-lab.sh`, and `git diff --check` passed after implementation changes. Live provider tests were unset/skipped.

2026-11-27 real crash-lab evidence: Added `scripts/ocr-crash-lab.sh`, `ocr-batch-resume <manifest>`, and a durable per-batch resume manifest so a killed folder command can continue without resubmitting already accepted inputs. The script launches the actual `ocr-batch` process, waits for Docling RUNNING, and sends SIGKILL; it does not edit DB state to imitate failures. Five scenarios completed against live Docker PostgreSQL, real Docling and Datalab, and the reference worker. A standalone random selection chose `A03_scanned_form.png`: after process kill Docling completed on attempt 2; Datalab and reference completed on attempt 1 (`output-crash-random-crash-20261127T130415Z-24616.json/.md`). The other scenarios used fixed `A03_scanned_form.pdf`: ordinary crash/recovery, lease expiry, new worker after kill, and abrupt whole-batch restart all recovered with Docling on attempt 2 and other jobs on attempt 1. Retry exhaustion sent three real kills across Docling attempts; final state FAILED at attempt 3 with retry_limit=2, and the three-abandonment human-review threshold also reached (`output-crash-retry-exhaust-20261127T130115Z-761.json/.md`). No Go tests were run for the crash-lab changes. `bash -n scripts/ocr-crash-lab.sh`, `GOCACHE=/tmp/netforge-go-cache go build ./...`, `gofmt`, and `git diff --check` passed after the final bookkeeping edit. Resume bookkeeping clears a prior transient error before re-execution so success does not preserve stale failure text.

2026-11-27 output-5 reference audit: Audited all 16 saved items and their selected references. All 16 reference jobs completed and 31 outputs had CER/WER; that proves the reference text was processed, not that its transcription/scope is visually correct. Visual inspection found `A05_page1-reference.md` was a partial 69-character reference although the image contains the full cover page (312 normalized reference characters after correction). Corrected the curated reference to include the case header, owner/action text, raster-only notice and footer. Added `ocr-batch-report <combined.json>` to regenerate Markdown without DB/provider calls, show macro-mean CER/WER and paired comparisons, expose lower-is-better/error-rate interpretation, and warn on reference/output scope anomalies. It detects a changed current reference and reports a clearly labeled offline re-score from saved OCR output; it does not claim the original reference worker executed the corrected version. Rebuilt `output-5.md` from unchanged `output-5.json`: original persisted means are Docling 36.99% CER / 51.88% WER (16 outputs), Datalab 38.26% / 44.74% (15 outputs); paired wins favor Docling on CER 6 vs 8 and Datalab on WER 3 vs 10, with ties. The flagged A05 page1 original score was invalid for judging quality: Docling 292.75%/388.89%, Datalab 289.86%/377.78%. Offline re-score with the corrected reference and unchanged provider text gives Docling 14.74%/18.37%, Datalab 13.78%/14.29%; revised macro means are 19.62%/28.72% and 19.86%/20.50%, respectively. No new provider calls or Go tests were made. `gofmt`, `GOCACHE=/tmp/netforge-go-cache go build ./...`, report regeneration, and `git diff --check` passed. The original `output-5.json` preserves what the live run actually scored; rerun A05 through `ocr-batch` to persist corrected reference-worker evidence.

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

2026-11-27 manager pitch and deep review: `docs/manager-ocr-pitch.md` records the evidence-backed manager message, decision criteria, and ordered improvement backlog. Read-only inspection confirmed fixed provider job creation, terminal report persistence after filesystem export, run status remaining WAITING, mixed-format extension-based intake beyond raster files, database retention without a policy, development Compose credentials/port exposure, and hosted URL redirect/result-host controls needing review. Current OWASP, NIST, Docling, and Datalab primary sources informed recommendations. No Go code, migrations, provider calls, or tests were run for this review. Next small implementation task, after learner design discussion: persist the terminal report before output-folder export and verify re-export after an intentional folder failure; separately rerun corrected A05 before making an accuracy claim.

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


2026-11-27 batch implementation: Added `ocr-batch <input-folder> <combined-report-name.json|md>`. It scans top-level PNG/JPEG/PDF/DOC/DOCX/PPT/PPTX/TXT candidates, applies a 10 MiB limit and raster validation, excludes common reference sidecars, runs each accepted input as an independent durable two-engine OCR run, and always writes both combined JSON and readable Markdown. The Markdown contains batch metadata, each engine's status/attempts/latency/scores/hashes/errors, and full extracted text. Reference matching uses exact-stem or pre-underscore case-prefix `-reference.txt|md` and `.reference.txt|md`; missing references mean inference proceeds without CER/WER. Unsupported entries are listed as skipped. Fixed empty references showing up as `.` in batch metadata. The legacy `input_png` PostgreSQL column is reused for arbitrary bytes while the original filename is retained for adapter extension; a future schema rename would improve clarity. Datalab docs describe PDF/image/document conversion but do not explicitly promise TXT or each Office subtype, so provider failures remain visible per engine. `go build ./...` and `git diff --check` passed with `GOCACHE=/tmp/netforge-go-cache`; no tests or live batch calls were run for the Markdown change. Also generated [output-1.md] from the user's existing `output-1.json` so the current 16-item run is readable. Next: execute a fresh batch to verify reference matching and provider behavior across the whole input pack, then address any format-specific gaps.


2026-11-27 reference-worker and Datalab Markdown update: Copied the manual pack's expected-content JSON, test matrix, technical validation, file hashes, A01 reference, prior A02 provider outputs, Obsidian `OCR.md`, and Pyxis OCR notes into `testdata/reference-sources/`. Added curated A01–A08 text references under `testdata/ocr-references/` (A05 has full-document and page references). Prior provider outputs are provenance, not ground truth. Batch matching tries exact input-stem references, then the pre-underscore case prefix, and supports `OCR_REFERENCES_DIR`. A nonempty reference is now a durable `ocr/reference-ground-truth` job, executed by the same worker pool and persisted before publication uses its output for CER/WER. Datalab HTML fragments (notably tables) convert to Markdown; raw response JSON remains `.raw` and normalized provider text is exported as `datalab-convert.md`. Reports carry reference job state and text plus raw/text format metadata. Build and diff check passed with a temporary Go cache. No tests or live provider calls were run after these changes. Next: run focused worker/Postgres OCR tests, then a small live A01/A02 batch and inspect reference job attempts, HTML table conversion, and scores before processing all inputs.


2026-11-27 live batch outcome: Ran `ocr-batch` against the full manual pack from `.env` after the reference-worker and Markdown changes. `output-3.json` records 16/16 reference jobs COMPLETED, 31 provider jobs COMPLETED, 1 FAILED, no missing reports, no evaluation errors. The sole provider failure is Datalab returning HTTP 400 for A07 `.txt` and explicitly rejecting plain text; this is a format mismatch, not a network/key issue. Updated batch scheduling to run TXT through Docling plus the reference job and report Datalab as skipped. Rerunning after this policy should yield 31 provider jobs all completed. The first run is preserved as evidence; next output should be generated after rebuilding the change.


2026-11-27 clean full-folder rerun: Rebuilt after the TXT provider-routing correction and executed the full manual pack into `output-4.json` and `output-4.md` using the configured database and real Datalab API for supported formats. Report audit: 16 inputs, 16 references selected, 16 reference jobs COMPLETED, 16 Docling jobs COMPLETED, 15 Datalab jobs COMPLETED, one explicit Datalab skip for plain-text A07, 31 scored provider outputs, zero provider failures, zero evaluation errors, zero missing reports. Datalab Markdown appears rendered without raw table HTML in the combined report. This verifies the live end-to-end reference worker path and the batch routing outcome; the implementation build passed immediately before execution. Full Go test suites were not run in this turn. `output-3` is preserved as the earlier run with Datalab's TXT 400 response; `output-4` is the clean final report. Next: run focused tests including reference jobs and HTML conversion, then consider broader reference quality review before publishing results.

2026-11-27 crash simulation/report update: Added migration 00007 for per-attempt worker IDs. OCR report history now shows queue entry/pickup, queue wait, worker identity, heartbeat, lease expiry, attempt outcome, and recovery time. Crash-lab reports also log actual SIGKILL/SIGTERM and PostgreSQL container stop/start events tied to run/job/attempt/worker/process. Live runs passed for SIGTERM, SIGKILL, and PostgreSQL outage; Docling recovered on attempt 2 in each. See `output-crash-graceful-stop-20261127T135607Z-18471.md`, `output-crash-random-crash-20261127T135932Z-17573.md`, and `output-crash-postgres-outage-20261127T135835Z-12417.md`. The integration test closing the actual application DB pool during handler work and before output persistence passed both cases after real lease expiry; the failed persistence case did not commit its output. Initial full serial suite showed an unexplained `internal/job` failure in truncated output; isolated package rerun passed, and a second full serial suite passed all packages against a disposable DB migrated 00001–00007. Build, shell syntax, and diff checks passed. Automated live-provider test was unset; primary DB was not migrated.

2026-11-28 requested hardening slice: Added persist-before-export in `ocr.Publish`; terminal JSON is saved to PostgreSQL before any output directory/artifact writes, so rerunning is idempotent after disk errors. `Execute` now reconciles the parent run state from child jobs, and the resume path checks prerequisites only for unfinished providers. Added migrations 00008 (`reference_sha256`, `reference_review_json`) and hash-bound review sidecars that require reviewer/date, full page coverage, and transcription confirmation before CER/WER. Reports identify the frozen source reference hash, review state, and Datalab page count; suspicious outputs are excluded from macro aggregates. A05 page one was visually reviewed on 2026-11-28; `testdata/ocr-references/A05_page1-reference.md.review.json` records a Codex second pass, not independent owner approval. Hardened intake to validate raster decode/dimensions, PDF/legacy Office signatures, OOXML ZIP paths/expansion, and UTF-8 TXT. Datalab requests now require HTTPS, restrict signed-result hosts to the API host or `DATALAB_RESULT_HOSTS`, cap redirects, and strip API keys on cross-origin redirects. Compose binds PostgreSQL to loopback; added a development data-handling policy and `.env.example`. Applied migration 00008 to the configured local `netforge` DB and ran real A05 page-one jobs: run 1795875084675356655 COMPLETED, Docling CER/WER 14.74%/18.37%, Datalab 13.78%/14.29%, both one attempt; Datalab reported 1 page. Parent run status is COMPLETED. Focused reference-review test and focused Postgres result/connection-loss/crash-window tests passed, plus build and diff checks. Known remaining hardening: PDF page limits/parser sandbox, local converter OS resource/network isolation, actual retention/deletion/encryption/backup controls; see `docs/ocr-data-policy.md`. Live Datalab succeeded without `DATALAB_RESULT_HOSTS` because this response returned Markdown directly; configure exact signed-result hostnames if that response mode is used.
