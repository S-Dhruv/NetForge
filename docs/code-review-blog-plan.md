# Read NetForge end to end and write from the evidence

Created 28 November 2026. This is a reading and writing plan, not a claim that every path has been reviewed or that the listed tests passed today. The product is the durable job engine; OCR is its first consumer.

## Review method for each slice

1. **Predict:** Before reading an implementation, state what must happen for one job and what could fail. Draw a small state or event timeline in your own words.
2. **Trace:** Follow one call from entry point through interface, storage, worker, and result. Record why each boundary exists. Read the relevant migration with its repository method; read the test beside the behavior it exercises.
3. **Challenge:** Ask what happens if the process stops before or after the database write, the handler ignores cancellation, two claimers race, or the database is unavailable. A passing test proves only its stated scenario.
4. **Verify:** Run a focused test or inspect a saved run only when it answers the specific question. Record the exact command, date, environment, and observed result. Distinguish a real kill from a test that edits lease state.
5. **Write:** Capture a 150–300 word explanation, one diagram or timeline, the code/test evidence, a limitation, and one question still open. Promote it into a blog post only after the full path is understood.

For each note, keep three labels: **claim**, **evidence**, **limit**. This prevents the blog from turning an implementation intention into an observed guarantee. Explain unfamiliar terms at first use, and describe at-least-once execution accurately: a handler may run again after a crash.

## Reading order and coverage

### 1. Enter the program and find the boundaries

Read `README.md`, `main.go` (routing, repository setup, demo, OCR commands), `go.mod`, `.env.example`, and `docker-compose.yml`. Locate where a run is accepted, where work is executed, and where output is retrieved. Use `docs/architecture.md` only as a hypothesis; verify it against code. **Question:** Which components know about OCR, and which can execute an unrelated job?

### 2. Understand the domain before concurrency

Read `internal/job/job.go`, `state.go`, `attempt.go`, `run.go`, `errors.go`, `retry_policy.go`, and `repository.go`; then their nearby tests. Explain the difference between a job [the durable unit of work] and an attempt [one try to execute it]. Trace allowed transitions, retry budget, and what `Output` represents. **Blog seed:** topics 9 and 5.

### 3. Follow persistence and competition

Read migrations `00001`–`00008` in order, `internal/storage/postgres/postgres_repository.go`, `ocr_repository.go`, and `internal/job/memory_repository.go`. Pair each SQL operation with a concrete invariant [a rule that must remain true]: only eligible jobs are claimed; attempt ownership is checked; output and terminal outcome commit together. Compare memory and PostgreSQL behavior. **Blog seeds:** topics 3, 4, and 8.

### 4. Follow execution, waiting, and recovery

Read `internal/worker/claimer.go`, then `worker.go`, returning to repository claim, renewal, and recovery methods as needed. Trace free-slot signals, handler context, lease renewal, ownership loss, retry scheduling, and shutdown. Read `worker_test.go`, `result_test.go`, `crash_windows_integration_test.go`, `connection_loss_integration_test.go`, and `retry_schedule_integration_test.go` beside the relevant paths. **Blog seeds:** topics 7, 1, 2, 5, 6, and 10.

### 5. Check the workload boundary

Read `internal/ocr/engine.go`, `benchmark.go`, `docling.go`, `datalab.go`, `intake.go`, `reference_review.go`, `markdown.go`, `score.go`, and their tests. Trace submission, provider execution, terminal output, report generation, and resume. Read `scripts/ocr-crash-lab.sh` and one saved `output-crash-*.md` report to connect engine events to a real workload. **Question:** What would a second non-OCR consumer reuse unchanged? **Blog seed:** topic 11. Keep topic 12 as an optional lesson about the OCR consumer, not a requirement for engine completion.

### 6. Audit the outer edges and finish the coverage map

Review the rest of `main.go`, all remaining `*_test.go` files, migration down files, configuration, and `testdata/` provenance. Read `docs/progress.md` and `docs/next-session.md` to distinguish current evidence from historical claims. Mark each production file as **explained**, **question open**, or **not yet read**. Do not mark a package understood just because its tests pass.

## Small walkthrough for each suggested topic

Use this learning order: **09 → 03 → 07 → 05 → 01 → 02 → 04 → 06 → 08 → 10 → 11 → 12**. The topic numbers below match the original list, so you can find them easily. For every topic, write the claim/evidence/limit note before drafting prose. Follow a method into the files it calls; filenames here are starting points, not a substitute for tracing the call.

### 01. Lease expiry and stale worker results

- **Read:** `internal/job/attempt.go`; `internal/worker/worker.go` (`runWithLeaseResult`); PostgreSQL `RenewLease` and `UpdateAttemptOutcome` in `internal/storage/postgres/postgres_repository.go`.
- **Trace:** Start after a claim. Follow renewal, loss of ownership, handler cancellation, and the final database ownership check. Ask whether an uncooperative handler can continue and what prevents its late result from committing.
- **Check/write:** Read `TestRunWithLeaseCancelsHandlerAfterOwnershipLoss` and the connection-loss integration test. Blog sketch: a timeline with worker A losing its lease [time-limited ownership], worker B reclaiming, and A finishing late. State exactly which late write is rejected.

### 02. Crash recovery and abandoned attempts

- **Read:** PostgreSQL `RecoverExpiredAttempts`, the corresponding memory method, `internal/worker/claimer.go`, and migrations `00004`–`00005`.
- **Trace:** Follow an in-progress attempt past its expiry into an abandoned outcome, retry eligibility, or final failure. Ask how slow renewal or a database outage can resemble a process crash.
- **Check/write:** Compare `internal/job/claim_jobs_test.go`, `internal/storage/postgres/crash_windows_integration_test.go`, and one saved `output-crash-*.md`. Explain which evidence uses a real process kill and which simulates expiry.

### 03. Atomic job claiming in PostgreSQL

- **Read:** PostgreSQL `claimJobs`, migration `00001` and retry/attempt migrations `00003`–`00005`; compare `MemoryRepository.ClaimJobs`.
- **Trace:** Identify eligibility, ordering, row locking, state change, attempt creation, and transaction commit [all database changes succeed together]. Imagine two claimers requesting the same waiting job.
- **Check/write:** Use `internal/job/claim_jobs_test.go` and the PostgreSQL retry-schedule integration test. Explain what `SKIP LOCKED` [skip rows another transaction locked] protects and which concurrency behavior the tests actually exercise.

### 04. Atomic result persistence

- **Read:** `internal/job/attempt.go` (`AttemptResult`, `Output`), `internal/worker/worker.go`, PostgreSQL `UpdateAttemptOutcome` and `FindOutput`, migration `00006`, then `internal/ocr/benchmark.go` (`Publish`).
- **Trace:** Separate handler success, job/output transaction commit, terminal report save, and filesystem export. Put a failure immediately before each boundary; ask what remains retrievable after restart.
- **Check/write:** Read `internal/worker/result_test.go`, `internal/storage/postgres/ocr_integration_test.go`, and `internal/ocr/benchmark_integration_test.go`. Blog claim should distinguish atomic job-result storage from later report/export behavior.

### 05. Durable retries and exponential backoff

- **Read:** `internal/job/errors.go`, `retry_policy.go`, `attempt.go`; worker outcome handling; PostgreSQL `NextRetryAt` and claim eligibility; `internal/worker/claimer.go`.
- **Trace:** Follow a temporary failure to persisted `retry_at`, an idle pool wait, and a later claim. Check retry exhaustion and whether waiting occupies a worker.
- **Check/write:** Read `retry_policy_test.go`, `errors_test.go`, `claim_jobs_test.go`, and the scheduled-retry worker tests. Show one retry timeline and label the configured delay versus the jittered [randomized within bounds] actual wait.

### 06. Testing crash windows

- **Read:** `internal/storage/postgres/crash_windows_integration_test.go`, `connection_loss_integration_test.go`, `scripts/ocr-crash-lab.sh`, and the relevant claim/outcome methods.
- **Trace:** Name the boundary each scenario interrupts: after claim, during handler work, before outcome persistence, or after persistence but before delivery. Predict the database state before reading assertions.
- **Check/write:** Compare test injection, actual pool closure, and real SIGKILL/SIGTERM evidence in saved crash reports. State the conditions of each run and avoid describing a simulated lease expiry as a killed process.

### 07. Designing a bounded worker pool

- **Read:** `internal/worker/claimer.go`, `worker.go`, their interfaces, and `main.go` where the pool is started.
- **Trace:** Follow capacity from free slots to claim count to job channel to worker completion signal. Then follow cancellation while the pool is waiting and while a handler is running.
- **Check/write:** Read the pool, cancellation, and deadline cases in `internal/worker/worker_test.go`. Explain the capacity invariant [claims do not exceed available execution slots] and test which failure paths might strand a slot.

### 08. PostgreSQL as a job queue

- **Read:** Migrations `00001`–`00007`, PostgreSQL `claimJobs`, `NextRetryAt`, `RecoverExpiredAttempts`, and `docker-compose.yml`.
- **Trace:** Explain how rows represent waiting work, how competing consumers claim it, and how the database remembers retries and recovery across process restarts.
- **Check/write:** Use integration tests and crash reports as project evidence. Discuss the tradeoffs visible in this implementation—database load, polling/wake behavior, and the need for idempotent [safe-to-repeat] handlers—without claiming that PostgreSQL is always preferable to a broker.

### 09. Separating jobs from execution attempts

- **Read:** `internal/job/job.go`, `attempt.go`, `state.go`, `repository.go`, migrations `00001`, `00004`, `00005`, and `00007`.
- **Trace:** Follow one job through two attempts. Decide which information belongs to the durable job and which describes a single try, including worker identity and timing.
- **Check/write:** Read `state_test.go` and the attempt-history tests in `claim_jobs_test.go`. Start the blog with the problem of preserving failure history while the job moves through states.

### 10. Integration test isolation

- **Read:** All `internal/storage/postgres/*_integration_test.go`, `internal/ocr/benchmark_integration_test.go`, and the test instructions in `README.md` and `docs/progress.md`.
- **Trace:** Identify tests that need `DATABASE_URL`, create persistent rows, expect an otherwise idle queue, or close a connection pool. Ask what two packages running in parallel could observe in a shared database.
- **Check/write:** Record a safe disposable-database command and its actual output when you run it. Explain a real interference incident only from `docs/progress.md` or reproduced evidence; do not infer one merely because the test is opt-in.

### 11. Domain-agnostic execution architecture

- **Read:** `internal/job/repository.go`, `internal/worker/worker.go`, `claimer.go`, `internal/ocr/engine.go`, `benchmark.go`, `internal/storage/postgres/ocr_repository.go`, and the OCR routes in `main.go`.
- **Trace:** Label each call as engine responsibility or OCR responsibility. Ask what a new non-OCR handler could reuse unchanged and what submission/storage wiring would still be workload-specific.
- **Check/write:** Point to the absence or presence of OCR imports in engine packages and to an actual OCR run using the shared worker path. Do not claim proven cross-domain reuse until a second domain is implemented and exercised.

### 12. OCR evaluation challenges

- **Read:** `internal/ocr/score.go`, `reference_review.go`, `markdown.go`, `intake.go`, provider adapters, `testdata/ocr-references/`, and the saved `output-5.md` report.
- **Trace:** Separate extraction from reference preparation, normalization, scoring, and report aggregation. Follow the A05 page-one reference correction and distinguish the earlier saved scores from the later live rerun.
- **Check/write:** Read `score_test.go`, `reference_review_test.go`, and `benchmark_integration_test.go`. Explain how a flawed reference can make a sound engine produce a misleading benchmark; keep this as an OCR-consumer lesson, not an engine reliability claim.

### Whole-folder coverage check

After these topics, account for `main.go`, every file in `internal/job/`, `internal/worker/`, `internal/storage/postgres/`, and `internal/ocr/`; all migration up/down files; `scripts/`; `go.mod` and `go.sum`; `docker-compose.yml` and `.env.example`; `testdata/` provenance; and the active `README.md`/`docs/` handoff. For each file, record one sentence about its role and one question you would ask during review. Existing output reports are evidence artifacts; reading every report is unnecessary when one representative success, one failure, and one recovery trace answer the questions.

## Turn the 12 suggested angles into four substantial posts

1. **Why a job needs attempts:** topics 9, 5, and 10. Explain the state model, retry budget, persisted retry time, and the testing trap.
2. **How PostgreSQL became the queue:** topics 3, 8, and 7. Explain atomic claims [one transaction selects and changes eligible work], `SKIP LOCKED`, capacity, and the limits of a database-backed queue.
3. **What happens when a worker disappears:** topics 1, 2, 4, and 6. Use a timeline from claim to lease loss to recovery; distinguish execution success from durable result commit.
4. **Proving the engine with OCR:** topics 11 and 12. Show what the engine owns and what the OCR consumer owns; use the reference-quality issue as an example of application-level correctness outside the engine.

The order is for understanding, not a commitment to publish four posts. A strong post should include a real failure scenario, the invariant that handles it, the exact evidence, and an honest limitation. Keep private inputs, credentials, and full sensitive OCR text out of public posts.

## First small review task

Start with `internal/job/job.go`, `state.go`, and `attempt.go` plus `state_test.go`. In your own words, describe the job's possible states and what an attempt records. Predict how one `WAITING` job could reach a completed result or a retry, and mark the steps these files do not yet prove. Identify one transition you would refuse. Bring that sketch back for review before moving into SQL or goroutines.

## Primary references for concepts, not project evidence

- [Go contexts, cancellation, and deadlines](https://go.dev/blog/context)
- [Go database transaction semantics](https://go.dev/doc/database/execute-transactions)
- [PostgreSQL `SELECT` locking and `SKIP LOCKED`](https://www.postgresql.org/docs/current/sql-select.html)
