# NetForge — Progress Log

Append-only, dated record of completed tasks, tests actually run with verified outcomes, decisions, blockers, and the next concrete task.

### 2026-11-16 — M3 persisted retry scheduling
- **Work completed:** Connected the retry delay helper to retryable worker failures. The worker persists a retry eligibility time with the outcome; memory and PostgreSQL claims skip future retries; the claimer waits until the earliest scheduled retry and exits when no retry remains. Added migration `00003_add_retry_at.sql` and included the scheduled time in job inspection output.
- **Design:** Keep scheduled jobs in storage while waiting; do not hold a worker or rely on a process-local timer. On due time, the job is claimed and sent through the usual channel. Context cancellation interrupts the pool wait.
- **Verification run:** `gofmt` completed. A build using `GOCACHE=/tmp/netforge-go-build-cache go build -o /tmp/netforge-build-check .` passed; `git diff --check` passed. The default Go cache was read-only, so the first build attempt failed before compilation; the temporary-cache build succeeded. No tests were run after this integration.
- **Remaining:** Apply migration 00003 to the local database, run focused job/worker tests, and exercise a Postgres retry through the menu. Then proceed to leases and abandoned-job recovery.

### 2026-11-16 — M3 retry scheduling tests added
- **Work completed:** Added tests that a memory claim does not return before its saved retry time and does return once due; the repository reports the earliest scheduled retry; the worker only saves retry eligibility for retryable failures with attempts remaining; the pool waits for a due retry, runs it through the normal worker path, and stops promptly if canceled during the wait. Added an opt-in Postgres integration test for persisted retry times and due-time claims, guarded by a separate test-database URL and a check for existing pending jobs.
- **Verification:** `gofmt` and `git diff --check` passed. The new tests have not been run.
- **Next:** Run `go test -count=1 ./internal/job ./internal/worker`. Apply migration 00003 and export `DATABASE_URL` for an isolated Postgres test database with no waiting/stalled rows before running `go test -count=1 -v ./internal/storage/postgres`. Lease and crash-recovery tests await implementation.

### 2026-11-16 — Correct worker test attempt setup
- **User-run result:** `internal/job` passed. Two worker tests failed with `failed attempt number must be positive`: the slow-deadline and cancellation-signaling cases manually moved newly created jobs to `RUNNING`, leaving `AttemptCount` at zero.
- **Change:** Updated those tests to claim jobs through `MemoryRepository.ClaimJobs` before calling `RunWorkers`, matching the production invariant that a claimed `RUNNING` job has a positive attempt count.
- **Verification:** Formatted the modified test file and `git diff --check` passed. The corrected tests have not been rerun.
- **Postgres note:** User's `internal/storage/postgres` run returned `ok` in 0.004s. The opt-in test waits at least 100ms when executed, so it likely skipped. The test now reads `DATABASE_URL`, but `.env` is not loaded automatically; rerun with the variable exported and `-v` to see whether it skips.

---

### 2026-10-20
- **Task:** Initial project planning and environment inspection.
- **Decision:** Accepted ADR-001 (Select Go `1.27+` as core implementation language).
- **Environment:** Linux x86_64, Go 1.27.2 verified installed, Python 3.14.8 installed.
- **Outcome:** Clean setup confirmed.

---

### 2026-10-23
- **Milestone:** M0 (Complete) & M1 (In Progress).
- **Specification:** Received and integrated the authoritative project guide (`docs/SPECIFICATION.md` from `NetForge_Project_and_Learning_Guide.docx`).
- **Work Completed:**
  - Initialized Go module `netforge` in project root (`go.mod`).
  - Learner designed and implemented core lifecycle states and transition logic in `internal/job/state.go` (`Waiting`, `Running`, `Stalled`, `Completed`, `Failed`).
  - Learner implemented idiomatic table-driven unit test suite in `internal/job/state_test.go`.
  - Learner designed and implemented `Job` domain entity and `TransitionTo` method in `internal/job/job.go`.
  - Learner implemented error categories and `ClassifyError` in `internal/job/errors.go`.
  - Learner defined domain storage contract `Repository` interface with `context.Context` parameters in `internal/job/repository.go`.
  - Created standardized memory and continuity files per Section 15 of specification (`milestones.md`, `progress.md`, `teaching-notes.md`, `architecture.md`, `decisions/`, `.env.example`, root `README.md`).
- **Tests & Commands Run:**
  - `go build ./...` -> Exited 0 (clean compilation).
  - `go test -count=1 -v ./internal/job` -> All 3 subtests passed:
    - `TestCanTransition/waiting_to_running_is_valid` (PASS)
    - `TestCanTransition/waiting_to_completed_is_invalid` (PASS)
    - `TestCanTransition/waiting_to_stalled_is_invalid_failing_on_purpose` (PASS - verified negative transition).
### 2026-10-24
- **Milestone:** M1 (In Progress).
- **Work Completed:**
  - Designed and implemented `MemoryRepository` struct satisfying `job.Repository` in `internal/job/memory_repository.go`.
  - Implemented `NewMemoryRepository` constructor, initializing internal `jobs` map.
  - Implemented all 4 interface methods: `FindByID`, `FindByRunID`, `CreateJob`, and `UpdateState`.
  - Integrated `ctx.Err()` cancellation handling across all repository methods.
  - Resolved compiler issues (unused variables in range loops, return type consistency).
- **Tests & Commands Run:**
  - `go test -v ./internal/job` -> All 3 subtests in `state_test.go` pass (exit code 0).
  - Compilation of `memory_repository.go` verified.
### 2026-10-25
- **Milestone:** M1 (In Progress).
- **Work Completed:**
  - Implemented comprehensive test suite in `internal/job/memory_repository_test.go`:
    - `TestMemoryRepository_CreateJob`: creation and retrieval integrity.
    - `TestMemoryRepository_FindByRunID`: fan-out multi-job querying by run ID.
    - `TestMemoryRepository_UpdateState`: valid transitions, invalid transition error rejection, and non-existent ID error handling.
    - `TestMemoryRepository_ConcurrentRace`: 10 concurrent goroutines executing 200 total jobs with simultaneous read and write operations.
  - Designed and implemented `RunTask` entity and `InitializeRun` constructor with input validation in `internal/job/run.go`.
  - Configured local containerized PostgreSQL 16 in `docker-compose.yml` and environment settings in `.env`.
  - Downloaded official Go driver `github.com/jackc/pgx/v5`.
  - Created versioned SQL migration scripts `migrations/00001_init.up.sql` (defining `runs` and `jobs` tables with foreign keys and B-tree indexes) and `migrations/00001_init.down.sql`.
  - Architecture decision: isolate persistence in `internal/storage/postgres/` implementing `job.Repository` to maintain clean domain boundaries.
- **Tests & Commands Run:**
  - `go test -race -v ./internal/job` -> All 4 repository tests and 3 state transition tests passed with **zero data races** (exit code 0).
  - `go build ./...` -> Exited 0.
- **Next Task:**
  - Implement `internal/storage/postgres/repository.go` implementing `job.Repository` using `database/sql` and `pgx`.
  - Write integration tests against PostgreSQL verifying durable persistence across restarts.

---

### 2026-10-25 (continued)
- **Work Completed:**
  - Implemented full PostgreSQL repository in `internal/storage/postgres/postgres_repository.go`:
    - All 4 job methods: `CreateJob`, `FindByID`, `FindByRunID`, `UpdateState`.
    - All 3 run methods: `CreateRun`, `FindRunByID`, `UpdateRunStatus`.
    - Used `database/sql` with `pgx/v5/stdlib` driver via blank import.
    - Added `StateFromString` helper to `internal/job/state.go` for DB round-trips.
  - Rewrote `main.go` as `package main` with a `main()` function demonstrating the full CRUD lifecycle against PostgreSQL.
  - Applied SQL migrations to running Docker container.
- **Blockers & Fixes:**
  - `go mod tidy` (run in sandbox without network) wiped `go.sum` and dependencies. Fixed by running `go get github.com/jackc/pgx/v5@v5.11.0` and `go mod tidy` from a terminal with internet access.
  - `sql: unknown driver "pgx"` — fixed by adding `_ "github.com/jackc/pgx/v5/stdlib"` blank import in `main.go`.
- **Verified Commands:**
  - `go build ./...` → exit 0 (clean build, all packages compile).
- **Next Task:**
  - Apply migrations to running container: `docker exec -i netforge-postgres psql -U netforge -d netforge < migrations/00001_init.up.sql`
  - Run `main.go` against PostgreSQL to verify end-to-end persistence.
  - Write integration tests in `internal/storage/postgres/postgres_repository_test.go` mirroring the memory repository test suite.
  - Verify jobs survive a Docker container restart (milestone M1 acceptance gate).

---

### 2026-10-25 (M1 closed)
- **Verified:** `docker compose stop && docker compose start` → `SELECT id, status FROM runs` and `SELECT id, current_state FROM jobs` both returned `RUNNING`. Data survived restart.
- **M1 Acceptance Gate: MET.**
- **Next:** M2 — Single-Process Worker Loop.

---

### 2026-10-26 — M2 Design
- **Decisions made (M2 worker loop design):**
  - Batch claiming: fetch `N` jobs at once using `SELECT ... FOR UPDATE SKIP LOCKED LIMIT N` where N = free workers. Re-query only when in-memory list is empty.
  - Claim eligible states: `WAITING` and `STALLED` (stalled jobs are retry-eligible).
  - Bounded concurrency: buffered channel as semaphore (capacity = MaxJobs). Each worker acquires a slot before starting a job, releases on completion. No separate registry or mutex needed — the channel tracks concurrency naturally.
  - Graceful shutdown: `context.Context` cancellation signals workers to stop between jobs (not mid-execution). `sync.WaitGroup` ensures main waits for all goroutines to finish.
  - Signal handling: `SIGINT`/`SIGTERM` triggers context cancellation (to be added).
- **Next Task:** Implement `ClaimJobs(ctx, n int)` method on PostgreSQL repository, then the worker loop in `internal/worker/`.

---

### 2026-10-26 — Tutor orientation
- **Task:** Consolidated project + pedagogy for LLM tutors.
- **Work Completed:**
  - Added [`docs/llm-tutor-brief.md`](llm-tutor-brief.md) (session entry point: teaching contract, M2 design, repo map, anti-patterns).
  - Linked brief from [`docs/teaching-notes.md`](teaching-notes.md).
  - Synced [`README.md`](../README.md) milestone status (M1 complete, M2 in progress).
- **Tests & Commands Run:**
  - `go test -count=1 ./...` → `internal/job` ok; `postgres` package has no tests yet.
- **Next Task:** Implement `ClaimJobs` on Postgres, then `internal/worker/` (learner-owned) per M2 design above.

---

### 2026-10-30 — Session handoff
- **State:** Postgres + memory `ClaimJobs` done; `claim_jobs_test.go` kept; **`internal/worker/` not started** (learner-owned).
- **Doc:** Added [`next-session.md`](next-session.md) — slices 2→4, M2 design recap, tutor contract for new chats.
- **Next task (learner):** M2 **slice 2** — workers + job channel + `UpdateState`; no claimer; see `next-session.md`.

---

### 2026-11-12 — M2 slice 2 workers
- **Work:** `internal/worker` `Handler`, narrow `Store`, and `RunWorkers` (learner). Test `TestRunWorkers_FiveJobs` sends 5 jobs to 2 workers: 3 succeed, 1 handler rejects a bad payload, 1 stays `WAITING` so `RUNNING → COMPLETED` is illegal.
- **Tests:** `go test -count=1 -v ./internal/worker` → PASS. `go test -race -count=1 ./internal/worker` → PASS.
- **Gap closed:** `RunWorkers` now returns joined `UpdateState` errors and `continue`s to the next job. The five-job test still passes: four jobs reach `COMPLETED`/`FAILED`, the `WAITING` job reports `ErrInvalidTranistion`, and the pool does not stop.
- **Next task:** M2 slice 3 — central claimer. Workers stay consumers only.

---

### 2026-11-12 — M2 slice 3 pool
- **Work:** `PoolFunction` starts `RunWorkers` in one goroutine and calls `repo.ClaimJobs` on the caller. Workers signal a free slot after each job. `ClaimJobs` is not a goroutine.
- **Tests:** `go test -count=1 -timeout 20s -v ./internal/worker` → both tests PASS. `go test -race -count=1 -timeout 30s ./internal/worker` → PASS. `TestPoolFunction_ClaimsWaitingJobs` creates 5 `WAITING` jobs, 2 workers, and all end `COMPLETED`.
- **Next task:** Slice 4 — cancel the pool between jobs on `SIGINT`/`SIGTERM`.

---

### 2026-11-12 — M2 slice 4 cancel in the pool
- **Work:** `PoolFunction` checks `ctx` before every claim. The free-slot send in `RunWorkers` gives up on `ctx.Done()`. Terminal `UpdateState` uses `context.WithoutCancel` so the in-flight job can still be saved.
- **Tests:** `TestPoolFunction_CancelBeforeClaim` and `TestPoolFunction_CancelBetweenJobs` PASS (`go test -count=1 -timeout 20s ./internal/worker`).
- **Next task:** `main` cancels that same context on `SIGINT`/`SIGTERM`. Postgres demo stays optional.

---

### 2026-11-14 — Docs caught up; signal step clarified
- **Clarification:** `main` does not call `ClaimJobs`. It creates `WAITING` jobs, builds a context with `signal.NotifyContext` for `SIGINT` and `SIGTERM`, and passes that context to `PoolFunction`. `PoolFunction` is the only claimer. Cancelling the context stops new claims; it is not itself a claim.
- **Repo:** `internal/worker` (`RunWorkers`, `PoolFunction`) exists. `main.go` already has `signal.NotifyContext` and still only runs the Postgres CRUD demo.
- **Docs corrected:** `next-session.md`, `llm-tutor-brief.md`, `milestones.md` (two M2 boxes checked; gate still open), `README.md`. `teaching-notes.md` now requires jargon plus a bracketed explanation in every learner-facing reply.
- **Next task (learner):** wire `main` to `PoolFunction` with that signal context. Postgres demo stays optional.

---

### 2026-11-14 — M2 signal context in main
- **Work:** `main` creates `WAITING` jobs, passes `handler` (returns nil) into `worker.PoolFunction` with the `signal.NotifyContext` context, and does not call `ClaimJobs`.
- **Observed:** a `go run` at 23:21 created three `test-job-context` rows and Postgres showed them `COMPLETED` within the same second. `CreateJob`'s returned struct still prints `WAITING` because that value is the insert snapshot. `FindRunByID` after the pool still shows the run's own status; the pool does not call `UpdateRunStatus`.
- **Not observed this session:** Ctrl+C mid-run. Pool cancel tests from 2026-11-12 still cover cancellation inside `PoolFunction`.
- **Next task:** per-task deadlines. One job's time limit must end that job without cancelling the other workers. Process `SIGINT` stays the pool-wide stop.

---

### 2026-11-15 — M2 per-task deadline
- **Work:** `Handler` takes a `context`. `RunWorkers` and `PoolFunction` take a `time.Duration`. Each job gets `context.WithTimeout`. A handler that returns `ErrNetworkTimeout` is stored as `STALLED`.
- **Tests:** `TestRunWorkers_DeadlineStallsSlowJob` PASS (`go test -count=1 -timeout 20s -v ./internal/worker`). Slow job `STALLED`, fast job `COMPLETED`. The other four worker tests still PASS.
- **Observed:** `main` with work `5s` and deadline `3s` retried until Ctrl+C. `ClaimJobs` selects `STALLED`, and nothing caps the attempt count, so the pool never goes idle.
- **Next task:** attempt tracking and a max attempt count so a repeated `STALLED` job becomes `FAILED` and the pool can return. Execution duration is part of the same slice. Backoff and leases stay M3.

### 2026-11-15 — Persistent agent memory
- **Work:** Read active project documentation and inspected domain, repositories, worker/pool, main, migrations, and existing test cases. Added `docs/agent-memory.md` as a compact resume guide and root `AGENTS.md` to require reading and maintaining it after meaningful progress.
- **Findings:** Recorded stale bootstrap/tutor summaries and implementation gaps separately from intended architecture, including unlimited retries, missing leases/integration tests, Postgres state-validation/status-read gaps, and shared memory pointers.
- **Verification:** Documentation/code inspection only; no Go tests, build, application, or database commands run. Existing uncommitted work preserved; no implementation changes.
- **Next task:** Unchanged: learner-owned attempt count, latest duration, and maximum-attempt failure in M2, followed by CLI inspection and remaining shutdown evidence.

### 2026-11-16 — Persist per-job retry policy through claims
- **Work:** Per user request, continued the in-progress model changes through the repositories. `CreateJob` now accepts a per-job retry limit; memory claims increment attempt count while moving to `RUNNING`; PostgreSQL performs both changes in one `UPDATE ... RETURNING` statement and returns retry limit/count. Job reads scan these values. Updated call sites and tests; the claim test covers distinct limits and incrementing again after `STALLED`.
- **Scope:** Worker outcome handling (the user's next step 4) was left untouched. Latest attempt duration remains unfinished. No PostgreSQL integration test exists.
- **Verification:** `gofmt` ran on touched Go files. Tests and build were not run.
- **Next:** Review the repository changes and claim SQL, then implement worker validation/outcome policy.

### 2026-11-16 — Incremental retry metadata migration
- **Work:** Corrected the new `00002_update_to_db.sql` to add retry limit, attempt count, and latest-attempt-duration columns to the existing `jobs` table. Added a matching down migration. Left the older migration untouched.
- **Verification:** Inspected migration text only; did not apply it or run tests/build.
- **Note:** In `worker.go`, `job` names the imported package. `RetryLimit` is a field on a particular `Job`, so it must be selected through the job value (currently named `current` in that loop), not through the package name.

### 2026-11-16 — Record per-attempt execution duration
- **Work:** Added timing around each handler call. The worker now persists the resulting state and elapsed duration together through `UpdateAttemptOutcome`; memory and PostgreSQL repositories store it, and Postgres reads return the duration in nanoseconds. Corrected the migration column to BIGINT nanoseconds. The worker also rejects nil/non-RUNNING inputs before handler execution and reports the issue while releasing the pool slot. Added a focused duration test and updated the existing invalid-state expectation.
- **Scope:** No LLM diagnosis or raw failure-detail persistence added. Retry exhaustion behavior remains for the learner's next worker step.
- **Verification:** `gofmt` ran on touched Go files. Tests/build/migration were not run/applied.

### 2026-11-16 — Retry-limit semantics
- **Decision:** Per-job `RetryLimit` counts retries after the initial attempt. A value of 5 allows at most 6 total attempts. Success stays `COMPLETED`; permanent errors fail immediately; temporary errors stall while retries remain and fail after the final attempt.
- **Next:** Implement and test the retry-exhaustion decision in `RunWorkers`.

### 2026-11-16 — Add worker branch tests before retry implementation
- **Work:** Added tests for first/final-attempt success, permanent failure, temporary retry while attempts remain, temporary failure after retry exhaustion, zero retries, nil and non-running jobs, outcome-persistence failure, per-attempt duration, and cancellation while signaling a free slot. Added `t.Log` progress messages to the claim and worker tests for verbose runs. The retry-exhaustion case captures the agreed behavior and is expected to fail until `RunWorkers` implements it.
- **Verification:** Ran `gofmt` on `worker_test.go` and `git diff --check` for that file. Did not run tests or build, per the user's plan to run them.
- **Next:** User runs the worker tests; if failures match the unimplemented retry-exhaustion behavior, implement that outcome rule in `RunWorkers`.

### 2026-11-16 — Enforce retry exhaustion in worker
- **Evidence:** User ran the worker suite; all shown tests passed except `temporary_error_exhausts_retries`, which observed `STALLED` instead of `FAILED` on attempt 6 with retry limit 5.
- **Change:** `RunWorkers` now keeps success as `COMPLETED`, fails permanent errors immediately, fails temporary errors when `AttemptCount > RetryLimit`, and otherwise leaves them `STALLED` for another retry.
- **Verification:** Formatted `worker.go` and checked its diff. The worker tests have not been rerun after this change.
- **Next:** User reruns the worker tests and reports the result; then proceed if the retry matrix passes.

### 2026-11-16 — Retry slice user-confirmed; move to CLI inspection
- **User report:** “Looks good now” after the retry exhaustion change. The specific test command/output was not included, so this records user confirmation, not an independently verified pass.
- **Next:** M2 CLI job inspection, followed by evidence for graceful shutdown leaving work recoverable. Retry limit 5 means one initial attempt plus five retries.

### 2026-11-16 — Add menu-driven job inspection and demo selection
- **Work:** Replaced the automatic demo startup in `main.go` with menu choices for inspecting a job, running the worker demo, or exiting. Each selected action runs in a goroutine, and the menu waits for its result before accepting another choice. Inspection validates a positive job ID, calls `FindByID`, prints operational job/retry details without the payload, and reports errors back to the menu. Demo/database errors also return to the menu.
- **Verification:** `gofmt -w main.go`, `go build './...'`, and `git diff --check` completed successfully. No tests or interactive database run were performed.
- **Next:** Exercise valid, malformed, and missing job IDs against a disposable database, then capture live signal-shutdown evidence for the M2 gate.

### 2026-11-16 — Keep menu actions synchronous
- **Decision:** Removed the goroutine and result channel around menu actions. The menu waited for the action's result immediately, so the goroutine did not provide useful concurrency or responsiveness.
- **Work:** Menu actions now run directly; their errors are still printed and control returns to the menu. Updated continuity notes to match.
- **Verification:** `gofmt -w main.go`, `go build './...'` (using a cache under `/tmp`), and `git diff --check` passed. No tests or interactive database run performed.

### 2026-11-16 — Apply retry metadata migration to local database
- **Finding:** The running local Compose database had the `jobs` table but only the original columns. `retry_limit`, `attempt_count`, and `latest_attempt_duration` were absent, explaining the repository query error.
- **Change:** Applied `migrations/00002_update_to_db.sql` to the local `netforge` database with `ON_ERROR_STOP` enabled.
- **Verification:** A read-only schema query confirmed all three columns exist as non-null BIGINT values. The migration was not applied to any other database, and no application run or tests were performed.

### 2026-11-16 — Confirm job lookup after retry migration
- **Verification:** Ran the menu inspection path against the local database with job ID `1`. The repository query completed and returned `job 1 not found`, replacing the earlier missing-`retry_limit` SQL error. This was read-only; no test suite or demo worker run was performed.

### 2026-11-16 — User exercises demo and persisted job inspection
- **User-provided evidence:** Selected “Run demo tests,” then inspected a created job. It reported `FAILED`, 6 of 6 attempts, and latest attempt duration `3.002334615s`. Repeated inspection showed the same persisted terminal state and attempt details.
- **Interpretation:** The 3s per-job deadline beats the 5s demo handler; the temporary error is retried through the configured limit, then attempt 6 fails. This demonstrates the status and retry-progress output against the migrated local database.
- **Still open:** Malformed-ID output and live SIGINT/SIGTERM shutdown evidence. This user-provided output is not an independently rerun test.

### 2026-11-16 — User confirms CLI ID edge cases
- **User report:** Both malformed and missing job-ID cases return as intended without exiting the menu.
- **Current-code inspection:** `main.go` now configures a 5s job timeout and a handler that completes after 3s. The earlier 5s/3s retry run above is historical; with current timings, uninterrupted demo jobs should complete.
- **Next:** Send a live signal while demo handlers are active and inspect the printed job IDs afterward. Expect claimed in-flight jobs to be `STALLED` and unclaimed jobs to remain `WAITING`; investigate any `RUNNING` rows, which are the known recovery gap.

### 2026-11-16 — User interrupts the demo with Ctrl+C
- **User report:** The whole program exited instead of returning to the menu.
- **Code behavior:** This matches `signal.NotifyContext` in `main.go`: Ctrl+C cancels the process context, and `main` returns after the selected action completes/cancels. Menu recovery applies to ordinary operation results, not process-level SIGINT shutdown.
- **Still needed:** Inspect the interrupted job states to establish whether shutdown left the work claimable (`WAITING`/`STALLED`) or exposed a stuck `RUNNING` row.

### 2026-11-16 — User confirms recoverable shutdown and moves on
- **User report:** “Okay it works we can move on,” following the request to inspect jobs after Ctrl+C. Record this as user-confirmed recoverable shutdown; the exact row states/output were not provided.
- **Next:** Run `go test -race -count=1 './...'` on the current tree. M2 remains open until this required concurrency check passes.

### 2026-11-16 — M2 acceptance complete; begin M3
- **User report:** “All the tests returned ok,” after being asked to run the full race suite. Exact command/output was not shared. Together with the user's shutdown confirmation, this is recorded as user-confirmed M2 acceptance.
- **Status:** M2 closed in the milestone tracker based on user-reported evidence. No Go implementation changed in this step.
- **Next:** M3 begins with a learner-designed bounded retry delay schedule. Current Postgres claiming makes `STALLED` jobs eligible immediately; leases and abandoned-job recovery are later M3 slices.

### 2026-11-16 — Learner proposes worker-aware, duration-informed retries
- **Idea:** Avoid sending a retry to the worker that handled the failure; use latest attempt duration to increase waits for long attempts, hold a steady wait for acceptable durations, and add random jitter.
- **Strength:** Accounts for worker-local resource problems and uses observed attempt time to reason about retry pressure.
- **Open design points:** The pool has no worker identity or affinity; retries flow through a shared channel. Clarify what “same worker” means and retain a nonzero delay for fast transient failures. Decide how duration interacts with attempt count and error category before implementation.
- **Next:** Refine the behavior-level policy and sample waits; no code changes yet.

### 2026-11-16 — Retry schedule refinement
- **Learner refinement:** Keep the first two retry delays equal, then increase the delay exponentially as `AttemptCount` rises.
- **Still to define:** Whether “first two” counts retries or total attempts; positive base, growth factor, cap, jitter range, and whether attempt duration adjusts the count-based schedule. Worker identity/avoidance remains unresolved.
- **Next:** Give a few example waits and settle these policy points before implementing.

### 2026-11-16 — Accept starting M3 retry policy
- **User response:** The concrete policy shape makes more sense.
- **Policy:** Temporary failures wait `B`, `B`, `2B`, `4B`, then double up to a cap, with bounded nonzero jitter. The five waits precede attempts 2–6 for `RetryLimit=5`; permanent/final failures do not wait. Attempt count/error category drive the first version; duration is telemetry. Any available worker may claim a due job. Strict worker avoidance is deferred because current goroutines share one process and have no identity.
- **Status:** `B=1s`, cap `4s` are examples, not a final numeric decision. No implementation changed. Next learner slice is the isolated delay calculation and focused tests.

### 2026-11-16 — Add isolated M3 retry delay helper
- **Work:** Added `internal/job/retry_policy.go`. It computes equal first two target waits, doubles later targets up to the configured cap, then applies uniform jitter from half-target through full-target. It rejects nonpositive attempt/base values and a cap below the base. The caller must only use it for temporary failures with retries remaining.
- **Scope:** The helper is not called by `RunWorkers` or PostgreSQL claiming; retry timing is not persisted yet. No tests were added or run in this step.
- **Verification:** `gofmt`, `go build -o /tmp/netforge-build-check .`, and `git diff --check` passed.
- **Next:** Learner reviews the helper and adds focused tests for target sequence, invalid configuration, and jitter bounds before database integration.

### 2026-11-16 — Add focused retry policy tests
- **Work:** Added six named job cases covering retry limits 1 through 6 and expected target waits of 1s, 1s, 2s, 4s, 4s, and 4s. Added jitter bound checks for all six attempt numbers, invalid attempt/policy inputs, and the 1ns base/cap edge case. Each subtest logs its inputs and sampled output for verbose runs.
- **Verification:** `go test -count=1 -v ./internal/job` passed; the output showed all cases and the expected target/range values. This validates only the isolated helper; worker and Postgres scheduling are not yet integrated.
- **Next:** Integrate persisted retry eligibility with claim filtering, keeping permanent and exhausted failures terminal; leases/recovery remain a later slice.

### 2026-11-18 — User verifies memory and worker retry scheduling tests
- **User-provided evidence:** Pasted verbose output shows `go test -count=1 -v ./internal/job` passed, including retry-time memory eligibility, earliest retry lookup, target sequence, jitter bounds, invalid inputs, and the 1ns edge case. The corrected `go test -count=1 -v ./internal/worker` also passed, including scheduled retry wait/resume, cancellation during that wait, retry outcome branches, and worker cancellation.
- **Command correction:** An intervening run used the misspelled package path `./internal/wroker` and failed with `directory not found`; rerunning with `./internal/worker` passed. No test failure was shown for the corrected command.
- **Next:** Apply migration 00003 to an isolated test database, export `DATABASE_URL`, and run the verbose Postgres integration suite to confirm it executes rather than skips. Then exercise the Postgres demo's delayed retry.

### 2026-11-18 — Fix Postgres retry test cleanup ordering
- **User-provided evidence:** The opt-in integration test connected to the isolated database and reached cleanup, but its cleanup queries failed with `sql: database is closed`.
- **Diagnosis and change:** `defer db.Close()` ran when the test function returned, before `t.Cleanup` executed the row/run deletion. Registered database close with `t.Cleanup` immediately after opening it; the later-registered data cleanup now runs first because cleanup callbacks run last-in, first-out.
- **Verification:** User reran the Postgres test and reports it passed against the isolated test database; exact terminal output was not shared.
- **Next:** Exercise the Postgres demo's delayed retry.

### 2026-11-18 — User confirms isolated Postgres retry integration passes
- **User report:** The integration test passed after the cleanup-order fix against the isolated retry database. Exact terminal output was not shared, so this is user-reported verification.
- **Result:** There is now user-reported pass evidence for saving the retry timestamp, withholding the job before it is due, and reclaiming it after the due time. The test cleans up its own run and job.
- **Next:** Exercise the Postgres demo to observe delayed retries in the application flow, then close the retry-scheduling slice before starting lease/recovery work.

### 2026-11-18 — User confirms Postgres demo retry exhaustion
- **User report:** After adjusting demo timing so the handler outlasts the per-job timeout, the inspected job ended `FAILED` at 6 of 6 attempts, with a latest attempt duration of about 3 seconds.
- **Interpretation:** Confirms the demo executed repeated timeout attempts and exhausted its retry limit. The user did not report total runtime, so this observation alone does not directly measure the scheduled waiting intervals; the worker wait/resume test and isolated Postgres integration test cover those behaviors.
- **Next:** Run the full regression suite after the retry-scheduling work.

### 2026-11-18 — User reports full Go test suite passes
- **User report:** After being asked to run `DATABASE_URL='postgres://netforge:netforge_secret@localhost:5432/netforge_retry_test?sslmode=disable' go test -count=1 './...'`, the user reports everything returned `ok`. Exact terminal output was not shared.
- **Result:** Record the M3 retry-scheduling slice as complete on user-reported focused tests, isolated Postgres integration, demo exhaustion, and full-suite evidence. The overall M3 milestone remains open for leases, abandoned-job recovery, and crash-window tests.
- **Next:** Begin behavior-level design for leases and abandoned-job recovery; do not start implementation until the learner settles the behavior and acceptance criteria.

### 2026-11-18 — Lease recovery design proposal
- **Learner idea:** Retain each attempt's duration, compare attempts to infer progress or crashes, associate a lease with a worker, release it after at least three repeated durations/errors, and save failure reasons for `STALLED` jobs. Ignore recovery after success.
- **Strengths:** Attempt history and failure context can improve diagnosis; considering worker ownership and treating success as terminal are sound directions.
- **Review:** Duration is only final after an attempt returns, so it cannot detect a crash mid-attempt; duration changes and repeated error text do not prove worker health or worker fault. A renewal heartbeat can detect a missing owner signal, but expiry is suspicion (crash, pause, or partition), not proof. Persisted errors are useful, but stable classification should guide behavior rather than matching raw messages. A recovered job also needs protection from a late result by the former owner. Current attempts increment at claim time, so whether recovery consumes retry budget needs a decision.
- **Status:** Design proposal only; no lease or schema decision accepted, and no code changed.
- **Next:** Learner refines the behavior for renewal, expiry, late old-owner results, and retry-budget treatment before implementation.

### 2026-11-18 — Accept starting lease and recovery plan
- **User decision:** Accepted the combined approach of durable attempt start/end records plus heartbeat-based lease renewal.
- **Locked behavior:** Claim records attempt start; handler completion records end, outcome, duration, and failure context. Missing end after lease expiry means the attempt is abandoned and the job is recoverable through the existing retry policy. Every abandoned claim consumes the retry budget. Three consecutive abandoned attempts for one job stop automatic retries and mark it `FAILED` for human review; a normally ended attempt resets that sequence. Old owners cannot renew or overwrite a newer attempt. Keep `STALLED` as the recoverable job state; add no `CRASHED` state. Duration/error patterns remain diagnostic; system-wide crash inference is out of scope.
- **Still to choose:** Lease duration and heartbeat interval. Storage representation is not settled here.
- **Next:** Learner proposes initial timing values and the tradeoff before implementation begins.

### 2026-11-18 — Choose initial lease timing
- **User decision:** Accepted a 15-second lease renewed every 5 seconds as a first-version starting point.
- **Tradeoff:** This permits two renewal intervals without a successful signal before the 15-second expiry; actual recovery can take up to the lease duration. Revisit these values using observed pauses and database timing rather than treating them as production tuning.
- **Status:** Checklist item 1 complete as a design choice; no code changed. Next, discuss durable per-attempt start/end recording with atomic claim and outcome persistence.

### 2026-11-18 — Agree on durable per-attempt history
- **User decision:** Agreed to one durable attempt-history record per claim, with its start recorded atomically with claiming and its end/outcome recorded atomically with the job outcome.
- **Tradeoff:** Adds persistence and migration work but keeps start/end/duration/failure context together and makes missing-end attempts observable; avoids a positional duration array.
- **Status:** Checklist item 2 design agreed; implementation remains pending. No Go code changed. Next, discuss identity/ownership checks that reject stale workers.

### 2026-11-18 — Agree on stale-worker behavior
- **User decision:** If a newer attempt has replaced the old owner's claim, the old worker must not resume or save its result; it should make itself available for another job.
- **Refinement:** Cancel the old handler and discard its result. Signal the worker slot as free after the handler actually returns; cancellation is cooperative and Go cannot forcibly stop a handler that ignores its context.
- **Status:** Checklist item 3 behavior agreed; implementation pending. No Go code changed. Next, distinguish a transient heartbeat/database error from confirmed ownership loss and decide the retry/cancel rule.

### 2026-11-18 — Agree on heartbeat renewal failure behavior
- **User decision:** Keep the 15-second lease and 5-second renewal interval. Cancel immediately when ownership is confirmed lost. On a transient renewal error, retry once quickly; cancel and discard the handler result if ownership still cannot be confirmed.
- **Tradeoff:** A brief database issue can stop work after one failed retry, but the worker will not continue after it can no longer establish that it owns the lease.
- **Status:** Renewal failure behavior agreed; implementation pending. No Go code changed. Next, discuss the atomic recovery path after an attempt's lease expires without an end.



### 2026-11-18 — Attempt-history and failure-reason slice started
- **Design agreement:** User accepted a separate atomic recovery operation called by the claimer before claiming new work. Expired attempts without an end are marked abandoned with a failure reason; the job becomes `STALLED` and follows the existing retry schedule. Claimer waits for retry eligibility or lease expiry. Three consecutive abandonments lead to `FAILED` for human review.
- **Work in progress:** Added the attempt record model and migration 00004. Memory claims create attempt records; Postgres claims insert them in the same transaction as claiming. Outcome persistence now updates the job summary and ends the attempt together, guarded by current attempt identity. Worker stores the handler error text as the failure reason, including on `STALLED`. Existing tests/call sites were adapted to use claimed jobs and outcome records.
- **Verification:** No tests, build, database migration, or diff checks run. Deferred until learner reviews the code, as agreed.
- **Next:** Learner reviews this slice and requests changes/questions; after review satisfaction, run focused job/worker checks and an isolated Postgres test using migration 00004. Lease renewal and expired-attempt recovery implementation remain subsequent slices.

### 2026-11-18 — Last-known-alive timestamp and renewal retry detail
- **Decision:** Persist the last successful heartbeat timestamp with the attempt. It reports the last-known-alive time; lease expiry and recovery time provide a detection window, not an exact crash time or cause. Use 100ms for the single quick renewal retry as an initial tunable value, then revisit before deployment to avoid synchronized retry bursts.
- **Status:** Design decision agreed; implementation and verification pending. No tests/build run.

### 2026-11-18 — M3 lease and recovery implementation draft
- **Work completed for review:** Completed the previously started attempt-history slice and drafted lease renewal, persisted last-heartbeat timestamps, ownership-checked outcomes, and separate atomic expired-attempt recovery. Recovery records `ABANDONED` with a failure reason, leaves actual duration unknown, schedules through the existing retry policy, counts against retry limits, and fails after three consecutive abandonments for human review. Normal outcomes reset the abandonment streak. The claimer wakes for either scheduled retry or lease expiry. Job inspection displays attempt history and last-known-alive time.
- **Persistence:** Migration 00004 creates attempt history; migration 00005 adds lease expiry, last-heartbeat and recovery timestamps, and consecutive abandonment count. Neither migration has been applied.
- **Tests:** Updated existing call sites and added memory lease/recovery cases plus Postgres integration coverage. No tests or build were run; code is awaiting learner review. Do not report this draft as verified.
- **Next:** Review the complete implementation and request changes. After approval, apply 00004 and 00005 to the isolated Postgres database and run focused checks before broader verification.

### 2026-11-24 — Lease and recovery explanation reviewed
- **Review completed:** Compared the learner's explanation of attempts, leases, retry scheduling, the claimer, and worker behavior with the current implementation. Clarified that `LastHeartbeatAt` remains the last successful renewal after a crash; expiry detects loss of lease confidence, not crash cause. Recovery marks attempts abandoned and schedules a retry or fails the job for human review after three consecutive abandonments. That human-review outcome is separate from a permanent handler error category.
- **Retry clarification:** The delay policy receives a positive failed-attempt number: attempts 1 and 2 use the base delay, then the target doubles up to the maximum. `RetryLimit` counts additional retries. The claimer waits while a retry or lease expiry is pending and closes its job channel when no future work remains.
- **Learner status:** Learner said this part is understood and agreed to move on.
- **Next:** Review the implementation by tracing one normal retry and one expired-lease recovery; address questions, then decide on verification after the learner is satisfied with the review.
- **Verification:** No files changed in the implementation and no tests were run during this explanation review.

### 2026-11-24 — Static review found a compile-blocking identifier mismatch
- **Review:** Inspected attempt model, worker lease loop, claimer, memory recovery, Postgres claim/outcome/recovery transactions, migrations, and current handoff. The abandonment threshold constant is declared as `MaxConsecutivecAbandonments` in `internal/job/attempt.go`, while both recovery implementations reference `MaxConsecutiveAbandonments`.
- **Impact:** The name mismatch is an undefined identifier and prevents compilation. It is the first learner-owned correction before further review or verification.
- **Verification:** No Go implementation changes, tests, build, or migrations were run. `git diff --check` was run and emitted no whitespace errors.
- **Next:** Correct the identifier consistently, then trace one normal retry and one expired-lease recovery before deciding the review is complete and authorizing verification.

### 2026-11-24 — Expanded M3 recovery and retry test coverage
- **Requested coverage:** Retry-time clearing through `UpdateState`; complete job/attempt field checks after `UpdateAttemptOutcome`; lease timestamp inspection; expired unrenewed attempt recovery to terminal failure; `NextRetryAt`; claimer use; `runWithLease`/`STALLED`; retry target edge cases; and PostgreSQL repository operations in this feature path.
- **Changes:** Added step-by-step `t.Log` output and assertions to memory, worker/claimer, retry-policy, and PostgreSQL integration tests. The integration sequence covers `CreateRun`, `FindRunByID`, `UpdateRunStatus`, `CreateJob`, `FindByRunID`, `ClaimJobs`, `FindByID`, `UpdateState`, `UpdateAttemptOutcome`, `FindAttemptsByJobID`, `NextRetryAt`, `RenewLease`, and `RecoverExpiredAttempts`. It checks every normal outcome field and adds a zero-retry lease-expiry case. Widened an existing renewal test interval from 1ms to 100ms to avoid an extra ticker renewal racing its expected count.
- **Source state:** The earlier abandonment-constant mismatch is no longer present in the current source; test compilation succeeded without changing implementation files in this work.
- **Verification:** `GOCACHE=/tmp/netforge-go-cache go test -count=1 -timeout 60s './...'` passed. `GOCACHE=/tmp/netforge-go-cache go test -race -count=1 -timeout 30s ./internal/job ./internal/worker` passed. `git diff --check` passed. PostgreSQL integration skipped because `DATABASE_URL` was unset; no migrations were applied. Source inspection shows `FindRunByID` scans status but does not assign it; the new integration assertion is expected to reveal this when run.
- **Next:** Run the verbose PostgreSQL integration test against a disposable database after applying migrations 00003–00005, then address and verify any failures.

### 2026-11-24 — Disposable PostgreSQL integration run
- **Evidence:** User ran `go test -count=1 -v ./internal/storage/postgres` with `DATABASE_URL` pointing to disposable `netforge_m3_test` after applying migrations. The integration sequence completed through all 20 logged steps.
- **Passing behavior:** Job creation/lookup, claim, attempt outcome fields, retry persistence, retry/lease `NextRetryAt`, lease renewal, concurrent recovery contention (one recovery total), abandoned-attempt history, stale-owner rejection, zero-retry terminal failure, and `UpdateState` clearing `RetryAt` matched expectations.
- **Failure:** Both `FindRunByID` status assertions failed: initial status returned empty instead of `WAITING`, and readback after `UpdateRunStatus(RUNNING)` also returned empty. Source inspection confirms the scanned status string is not copied into the returned `RunTask`.
- **Next:** Learner updates `FindRunByID` to populate its returned status, reruns the integration test and full suite, then proceeds to crash-window fault-injection coverage.

### 2026-11-24 — Fix run-status readback and verify against PostgreSQL
- **Implementation:** `FindRunByID` now initializes returned status to `WAITING` and maps a valid stored state. Empty or unrecognized stored state keeps the default.
- **Test:** Extended the PostgreSQL integration case to set an empty stored status and confirm the fallback remains `WAITING`.
- **Verification:** With migrations applied to disposable `netforge_m3_test`, `go test -count=1 -v ./internal/storage/postgres` passed. Full `go test -count=1 -timeout 60s './...'` passed with `DATABASE_URL`; full `go test -race -count=1 -timeout 60s './...'` also passed with `DATABASE_URL`. `git diff --check` passed.
- **Next:** Add crash-window fault-injection cases for interruption after claim, during handler execution, and after completion before outcome persistence.

### 2026-11-24 — Add and verify crash-window integration cases
- **Tests:** Added `TestRepository_RecoversCrashWindows` to simulate interruption after claim before handler start, lease recovery while a handler is active, and recovery after the handler returns but before the outcome write. Each case logs its steps and checks the resulting job/attempt records; the running-handler case confirms cancellation, and the last case confirms stale result rejection.
- **Test fixture adjustment:** After verifying the running-handler recovery, the test marks that fixture terminal so its short scheduled retry cannot become due and interfere with the following case.
- **Verification:** `DATABASE_URL=... go test -count=1 -v ./internal/storage/postgres -run TestRepository_RecoversCrashWindows` passed. Full `go test -count=1 -timeout 60s './...'` and full `go test -race -count=1 -timeout 60s './...'` passed against disposable `netforge_m3_test`. `git diff --check` passed.
- **Limit:** Lease expiry is simulated by moving its persisted expiry time into the past and running recovery. These tests do not terminate/restart an OS process.
- **Next:** Review M3 acceptance and decide whether to move to M4; consider real process restart as later hardening.

### 2026-11-24 — M3 acceptance met; M4 design started
- **Decision:** Learner agreed to proceed after reviewing the crash-window test behavior. M3's acceptance gate is met on the full suite, full race suite, PostgreSQL integration, and three simulated crash windows.
- **Limit:** The crash-window tests force persisted lease expiry and recovery; they do not kill/restart an operating-system process. Keep that as follow-up hardening.
- **Current milestone:** M4, First Useful Research Workflow. No research/discovery packages exist yet.
- **Next:** Learner proposes one dependable source path and a sample research question it can answer. Review coverage, reliability, and failure behavior before implementation.


### 2026-11-26 — OCR product direction and scope reset
- **Decision:** User supplied an updated project direction pivoting NetForge from a research companion to distributed OCR benchmarking and document intelligence. The existing durable job engine remains the domain-agnostic foundation.
- **M4 scope:** One plain-text image, manually verified reference text, two independent OCR inference jobs, persisted raw outputs, deterministic CER/WER and latency, and a retrievable comparison report. Keep partial success visible and distinguish inference failure from evaluation failure. No broad quality claims from one image.
- **Scope constraint:** User said the work is becoming draining and asked not to stretch beyond need. Later milestones remain deferred; exact models are not selected until integration requirements are discussed.
- **Repository inspection:** Existing code includes `internal/job`, `internal/worker`, and `internal/storage/postgres`; no OCR/document pipeline or OCR model adapters exist.
- **Documentation updated:** Specification, architecture, milestones, README, evaluation direction, tutor brief, handoff, project memory, and design-thinking log now reflect the pivot. No Go implementation or dependency was added.
- **Verification:** Documentation-only changes. `git diff --check` and content review run; no Go tests run.
- **Next:** Learner describes one simple printed-text image and confirms whether exact reference text is available. Keep this to the first sample; no code or engine selection yet.

### 2026-11-26 — Select first OCR benchmark sample
- **Sample:** User selected `/home/dhruv/Desktop/OCR_Manual_Test_Pack/inputs/A01_clean_native.png` and supplied exact visible reference text in chat. Visual inspection confirms a clear, single-page printed Field Operations Report with useful exact-match cases for identifiers, amount, percentage, and visible URL.
- **Reference boundary:** The PNG contains visible pixels but no hyperlink metadata. “Open the case register” can be scored as visible text; its hidden clickable target is not part of the image OCR reference.
- **Status:** M4 remains design-only. No OCR engine, schema, dependency, or implementation chosen.
- **Next:** Discuss local versus hosted integration, hardware, cost, credentials, and reproducibility before model selection.
- **Verification:** Image visually inspected; no tests run. Git status shows `main` at `origin/main` with numerous uncommitted changes; no commit or push performed.

### 2026-11-26 — Set the OCR plugin direction
- **Decision:** User wants NetForge to remain the underlying job engine, with a configurable OCR benchmarking layer over it. Each of two OCR engines should have a separate toolkit that handles its engine-specific input and connection details; NetForge workers execute the jobs through a simple shared input/output boundary.
- **Scope:** Start with OCR and two engines. Keep M4 to the first image/reference, independent engine jobs, persisted outputs, comparison metrics, and report. No toolkit implementation or engine choice yet.
- **Next:** Agree how a toolkit connects to NetForge worker jobs and discuss local/hosted execution, hardware, cost, credentials, and reproducibility before selecting engines.
- **Verification:** Design/documentation update only; no Go code or tests run.

### 2026-11-26 — Select local and hosted OCR comparison paths
- **Decision:** User selected local Docling + RapidOCR (already used locally) and Datalab's hosted API for the two M4 toolkit paths. The Datalab API operation and output mode remain open.
- **Current environment observation:** Linux x86_64, 12 logical CPUs, 15 GiB RAM, Python 3.14.10. `nvidia-smi` could not communicate with an NVIDIA driver, so GPU availability is not confirmed. This is a snapshot, not a machine requirement or performance result.
- **Documentation check:** Official Docling installation docs describe OCR backend options and CPU installation. Datalab's official API reference lists `/convert` for document conversion and marks legacy `/marker` deprecated; no API call was made.
- **Next:** Agree on the Datalab API operation/output mode, then define how both toolkits return comparable visible text to NetForge jobs.
- **Verification:** Documentation update only; `git diff --check` passed. No code, package installation, benchmark run, or tests.

### 2026-11-26 — Confirm RapidOCR and inspect prior PoC evidence
- **User clarification:** The local path should be Docling + RapidOCR; the user has run it locally. The attached manager report recommends retaining this as the local reference.
- **Evidence boundary:** The report records nine CPU Docling conversions on other synthetic/local inputs with no failed conversions, but does not test the selected A01 image or establish CER/WER. Datalab's observed output was from the Lite public interface; this does not establish the chosen API path, integration, or same-input comparison.
- **Instruction boundary:** The external `ocr-model-check` repository's AGENTS/manager directions apply to that separate PoC. Its evidence and technical notes inform NetForge; its wider scope and workflow do not override this request or NetForge's active M4 gate.
- **Next:** Describe the thin path from NetForge worker job through each toolkit and back to comparable visible text; then pin Datalab's API operation/output mode.
- **Verification:** PDF text and all five rendered pages reviewed; relevant PoC docs inspected. NetForge docs updated; `git diff --check` passed. No Go implementation, API call, package installation, or tests.

### 2026-11-26 — Start M4 provider toolkit implementation
- **Plan:** Add a small engine interface; implement the local Docling + RapidOCR runner and hosted Datalab client; connect them as independent worker jobs; persist raw results; compare both against the selected reference and retrieve a report.
- **Implemented:** Added `internal/ocr` with a shared Markdown result contract, Docling subprocess adapter, and Datalab `/api/v1/convert` adapter. Datalab uses fixed `balanced` mode, Markdown output, exact transcription, `DATALAB_API_KEY`, context-aware submit/poll, and no API call until invoked. Polling is bounded and the API key is not sent to signed result URLs. Local Docling stderr/output is not copied into error messages.
- **Not yet implemented:** Worker/job integration, persistence, evaluation/normalization, CLI, report retrieval, and provider failure classification.
- **Verification:** `gofmt` completed. Initial `go build ./internal/ocr` failed because the default Go build cache is on a read-only filesystem. `GOCACHE=/tmp/netforge-go-cache go build ./internal/ocr` passed. `git diff --check` passed. No tests run and no live Datalab request made.
- **Next:** Connect each engine toolkit to a worker job and persist raw outputs without logging document content or credentials.

### 2026-11-26 — Return M4 to design discussion
- The learner clarified that we should discuss the plan and reach a shared conclusion before coding. The earlier standalone adapters remain in the working tree as an unapproved draft. Datalab settings are provisional.
- Next, discuss what one local A01 job should get back from its toolkit and which part of NetForge should save the output. Agree on the first slice together before implementation.
- Inspected Git status and draft code. Updated project docs only. No build, tests, or provider calls were run in this turn.

### 2026-11-26 — Discuss folder intake for M4
- The learner proposed reading from an input folder, validating format and size, running both engines through NetForge jobs, and delivering results to an output folder or a judge.
- Proposed one manual intake pass and one local A01 job as the first slice. In the two-engine flow, the jobs should use the same accepted image and save separate outputs for inspection and later scoring. Trigger and result ownership are still open.
- Inspected the worker handler and job dispatch. Updated design and handoff notes. No code, build, tests, or provider calls in this discussion.

### 2026-11-26 — Choose the OCR intake trigger
- The learner chose a command that scans the input folder once. The first coding task is intake validation for one PNG before creating any job.
- Result ownership remains open for the worker slice. Updated the design and handoff notes. No Go changes, build, tests, or provider calls.

### 2026-11-26 — Implement one-time OCR folder intake
- At the learner's request, added `ocr-intake <input-folder> <image-filename>`. It selects one named regular file in a single scan, validates PNG contents, and prints the accepted absolute path. Defaults are 10 MiB and 16 megapixels. An explicit filename keeps the A01 selection deterministic in the mixed input pack.
- Formatted the Go changes and built the CLI with `GOCACHE=/tmp/netforge-go-cache go build`. Smoke checks accepted the real A01 image and rejected missing input, text disguised as PNG, a truncated PNG, excessive bytes and pixels, a symbolic link, a nested path, and missing arguments. Confirmed the existing interactive menu opens and exits. No Go test suite or OCR provider ran.
- Next, discuss result ownership and when to mark a local OCR job complete before wiring it to the worker.

### 2026-11-26 — Learner confirms PNG intake
- The learner reports the command accepted the PNG.
- Proposed the local OCR handler invokes Docling + RapidOCR, saves its raw output, then returns success so the worker can record completion. Result saving and completion recording have a failure window to discuss before implementation.
- Inspected the worker completion path and draft local adapter. Documentation updated only.

### 2026-11-26 — Choose terminal result delivery
- The learner wants results captured and returned only when the individual job reaches COMPLETED or FAILED after automatic retry ends. NetForge owns the intermediate attempt lifecycle.
- Next clarify internal result retention before terminal status is persisted and delivery recovery afterward. The proposal to save each attempt to the public output folder is superseded.
- Inspected worker state selection and completion persistence. Updated documentation only, with no code or tests run.

### 2026-11-26 — Accept internal result retention
- The learner agreed NetForge may retain successful OCR data internally while it records terminal status, then publish the result to the output folder.
- This settles result delivery order. Next design internal storage and the smallest local-worker integration. Proposed export recovery uses the retained result when writing the output folder fails after completion.
- Documentation updated only. No Go implementation or tests run.

### 2026-11-26 — Choose PostgreSQL result retention
- The learner selected PostgreSQL to retain OCR results internally across restarts before delivering terminal outputs.
- Inspected the worker and PostgreSQL outcome path. The current handler returns only an error; the next small design step is a result handoff that persists successful OCR data with the owned attempt's terminal outcome.
- Documentation updated only. No Go implementation, migration, database operation, or tests run.

### 2026-11-26 — Implement the first OCR benchmark path
- The learner explicitly requested code for everything discussed. Added one-run CLI submission, resume, and report retrieval; two independent OCR jobs; persisted PNG bytes/reference/hash/mode; result-capable worker handling; atomic terminal output persistence; run-scoped claim/recovery; terminal folder export; and deterministic visible-text CER/WER with last-attempt latency.
- Added migration 00006 for benchmark inputs, terminal job outputs, and reports. Applied migrations through 00006 to disposable `netforge_ocr_test_20261126`; the main database was not migrated.
- Unit and mock HTTP tests cover scoring, Datalab request/poll/signed-result handling, temporary server errors, and worker result discard on failure. PostgreSQL tests cover atomic terminal output and run isolation. Fake-engine integration covers one success, one permanent failure, report retrieval, and republishing.
- Local Docling + RapidOCR converted A01 in about 14 seconds and produced Markdown. The Datalab key was absent, so no live API request or full two-provider A01 benchmark ran.
- The focused PostgreSQL OCR test passed. The first full database suite run in parallel failed when existing cross-package tests claimed each other's pending jobs; serial full and race suites passed after run-scoped recovery. The disposable database was removed. A later adapter timeout fix was covered by a focused deadline test and another no-database Go suite, build, vet, and diff check.
- Next: verify A01 reference text against the image, apply migration 00006 to the intended database, and run the real benchmark with Datalab access. Do not mark M4 complete until that result is inspected.

### 2026-11-26 — Review the OCR implementation against the agreed flow
- Read the working-tree changes across intake, toolkits, worker result handoff, PostgreSQL persistence, scoring, CLI, tests, and docs. The core accepted path is present: two run-scoped jobs, terminal output persistence, retries, and report retrieval.
- Found open behavior gaps: local cancellation can be classified permanent; resume can block one pending engine because the other prerequisite is absent; output-folder failure blocks score/report persistence; the benchmark run row stays WAITING. The toolkit interface exists, but job creation is hardcoded to two engine IDs. Marked these as review findings, not accepted design changes.
- Current no-database `go test -count=1 './...'`, `go vet './...'`, and `git diff --check` passed. PostgreSQL integration tests skipped without DATABASE_URL; no live provider request or code change in this review.
- Next: resolve lifecycle gaps before the live two-engine A01 benchmark; verify the reference and apply migration 00006 to the intended database.

### 2026-11-27 — Run the requested Go test suites
- Initial no-database run passed but skipped opt-in PostgreSQL tests. Then started/confirmed the Compose PostgreSQL service, created disposable `netforge_test_20261127_codex01`, applied migrations 00001–00006, and ran `go test -p 1 -count=1 -timeout 120s './...'` with `DATABASE_URL`; all packages passed.
- `go test -race -p 1 -count=1 -timeout 120s './...'` against the same isolated database also passed all packages. An initial sandboxed database attempt could not access localhost; rerun with required access passed.
- Dropped the disposable database after testing; Compose PostgreSQL remains running. No implementation files changed. Next: continue with the documented M4 lifecycle findings and live provider/reference acceptance.

### 2026-11-27 — Diagnose live OCR run failures
- The live run created and persisted both OCR jobs, but both ended FAILED: Docling exited because RapidOCR's `onnxruntime` backend was missing; Datalab returned HTTP 400 while the configured mode was `lite`. The test then failed in cleanup because `defer db.Close()` closed the handle before the later-registered `t.Cleanup` deleted the run.
- Installed `onnxruntime` into the configured Docling virtual environment and changed `DATALAB_MODE` to `balanced` for the PNG input. Docling error reporting now includes bounded command output; Datalab HTTP errors include a bounded response body. Live test cleanup now uses LIFO `t.Cleanup`, and the live test reports failure when either provider is not COMPLETED.
- `go test -count=1 ./internal/ocr` passed (database integration and live test skipped without their opt-in environment). The attempted rerun of the live test was rejected by automatic review because it submits A01 and credentials to Datalab and may incur charges. Need user approval before another live provider call; use the improved diagnostic error body then.
- Follow-up on Datalab invalid file type: `multipart.Writer.CreateFormFile` uses a generic file content type, unlike the successful curl's `image/png`. The adapter now sets the MIME type from the image extension; the mocked HTTP test asserts the uploaded PNG part is `image/png`. Verbose OCR package tests passed; no live API call was made.
- Verified `ocr-resume` for persisted terminal run `1795777987278133246`, publishing to `/tmp/netforge-resume-check`. It recreated the two failure JSONs and report without changing job states/attempts or invoking providers. This run was an older failed benchmark; the successful live test removed its database row in cleanup, so this does not verify replay of that successful run.

### 2026-11-27 — Run all non-live tests
- Created disposable `netforge_test_20261127_fullsuite`, applied migrations through 00006, sourced `.env` and explicitly unset `NETFORGE_LIVE_OCR`.
- `go test -v -p 1 -count=1 -timeout 120s './...'` passed all packages. `go test -race -p 1 -count=1 -timeout 120s './...'` also passed all packages, including PostgreSQL integration. The live provider test was skipped; no external OCR request was made.
- Dropped the disposable test database and left the Compose PostgreSQL service running.

### 2026-11-27 — Run the live A01 benchmark
- With the rotated Datalab key, `DATALAB_MODE=balanced`, migrated local PostgreSQL, and installed Docling `onnxruntime`, `go test -v -count=1 -timeout 20m ./internal/ocr -run '^TestLiveBenchmark$'` passed.
- Both real engines completed on A01 in one attempt: Docling + RapidOCR about 19.1s, Datalab about 2.5s. Reported CER/WER were Docling 0.1321/0.1667 and Datalab 0.0586/0.0778 against the visible-text reference. This is one synthetic image, not general model-ranking evidence.
- Raw outputs, text outputs, and `report.json` remain at `/home/dhruv/Desktop/OCR_Manual_Test_Pack/output-netforge/1795779564352518694/`. The live test removes its benchmark rows during cleanup, so database report retrieval/resume for this run is unavailable afterward. Both outputs and the JSON report were confirmed present. Datalab cost was not captured in the persisted report.


### 2026-11-27 — Add mixed-format OCR batch CLI
- **Request:** Process all inputs in a folder despite the current single-image `.env` filename setting, and write one combined report.
- **Implementation:** Added `ocr-batch <input-folder> <combined-report.json>`. It enumerates top-level supported candidates (PNG/JPEG/PDF/DOC/DOCX/PPT/PPTX/TXT), enforces a 10 MiB file limit and raster validation, excludes sidecar references, and records unsupported entries. Each file is stored as its own NetForge run and submitted to Docling + RapidOCR and Datalab. Output text and scoring/errors are aggregated into one JSON; transient per-run export folders are removed after aggregation while DB outputs remain.
- **Reference behavior:** Sidecar convention is `<stem>-reference.txt|md` or `<stem>.reference.txt|md`; no matching reference means both OCR jobs run without a score.
- **Verification:** `go test -count=1 ./internal/ocr ./internal/storage/postgres` and `go build ./...` completed before the final report-text field was added. No real batch run or provider calls performed.
- **Next:** Re-run focused verification, then execute with a disposable PostgreSQL database and live providers. Datalab docs do not explicitly guarantee TXT/each Office subtype; per-engine provider errors should be used to settle those format cases.
- **Follow-up:** The batch command now always emits both JSON and Markdown side by side, accepts either extension in its output argument, and includes per-engine details plus full OCR text in Markdown. Build passed with a temporary Go cache after this change; tests/live batch were not run.


### 2026-11-27 — Import OCR references and execute them as worker jobs
- **Reference search:** `OCR_Manual_Test_Pack/reference/EXPECTED_CONTENT.json` is the structured authoritative expected-content source for A01–A08; `TEST_MATRIX.csv`, `TECHNICAL_VALIDATION.json`, and `FILE_HASHES.json` accompany it. `OCR.md` and Pyxis `OCR_latest_2026-11-21.md` contain prior model outputs/observations, not truth. Copied these sources, A01's manual reference, and A02 Paddle/OXR sample outputs under `testdata/reference-sources/`. Curated reference text files A01–A08 into `testdata/ocr-references/`; A05 has page-specific and full-document variants; A08 reuses A01 content per pack metadata.
- **Worker flow:** A nonempty reference now creates a durable `ocr/reference-ground-truth` job in the same transaction/run as the two inference jobs. It is claimed and executed by the regular worker pool, validates/normalizes its expected text, and saves the completion output. `Publish` scores OCR text against the completed reference-job output and reports its ID/state/attempts. Batch searches exact names then the pre-underscore case ID; `OCR_REFERENCES_DIR` overrides the bundled path.
- **Datalab output:** Adapter already requested `output_format=markdown`; it now normalizes embedded HTML fragments (including HTML tables) to Markdown. Raw API JSON envelope remains `.raw`; extracted text is written to `datalab-convert.md` and report metadata distinguishes response and text formats. Scoring unwraps Markdown autolinks and escapes.
- **Verification:** `GOCACHE=/tmp/netforge-go-cache go build ./...` and `git diff --check` passed. No tests or live provider calls run after the latest changes.
- **Next:** Run focused DB/worker tests and a small live A01/A02 batch to verify reference-job execution and Datalab table output, then use the full manual pack.


### 2026-11-27 — Live full-folder batch with worker references
- **Run:** Loaded `.env` without logging its values and executed the full manual input folder. Saved `output-3.json` and `output-3.md`.
- **Observed:** 16 inputs; all 16 reference jobs COMPLETED; 31 provider jobs COMPLETED, 1 FAILED; no missing per-input reports, reference failures, or scoring errors. Datalab's lone failure was A07 TXT with HTTP 400 explicitly stating plain text is unsupported. This confirms real DB + provider flow for the other input formats and reference-worker scoring.
- **Adjustment:** Batch now runs TXT through Docling and the reference worker, with Datalab explicitly listed as skipped; this follows the API's returned supported-file message and avoids repeating a known-invalid upload.
- **Next:** Rebuild and rerun after the TXT routing adjustment; inspect updated summary and keep `output-3` as the before-policy-change run.


### 2026-11-27 — Final full-folder rerun after TXT routing
- **Artifacts:** `output-4.json` and `output-4.md` in the NetForge workspace.
- **Run evidence:** 16 inputs; 16 references selected; 16 reference jobs completed; 16 Docling jobs and 15 Datalab jobs completed; Datalab explicitly skipped A07 TXT; 31 provider outputs scored; zero provider failures, scoring errors, or missing reports. The API's raw response envelope remains preserved in PostgreSQL output while normalized Datalab Markdown is readable in the report.
- **Verification:** Build passed before live run; batch used the configured PostgreSQL and real Datalab calls. No Go tests run in this turn.
- **Next:** Run focused automated tests for reference job creation/execution and HTML-to-Markdown normalization, then review reference text quality before treating aggregate CER/WER as benchmark conclusions.

### 2026-11-27 — Exercise real process crashes and batch recovery
- **Implementation:** Added `scripts/ocr-crash-lab.sh` and `ocr-batch-resume <manifest>`. `ocr-batch` persists accepted run IDs and pending inputs in `<report-base>.resume.json`, updates the manifest after each submission and report, and removes it only after both combined reports are safely written. Recovery invokes the normal OCR path; terminal jobs are skipped and expired leases are handled by the real recovery logic. A rerun clears stale item-level error text.
- **Crash method:** The script builds and starts the actual `ocr-batch` binary, polls PostgreSQL until Docling is RUNNING, and sends the process SIGKILL. It does not edit database state to manufacture crashes. Each scenario resumes from a fresh process and produces JSON and Markdown reports.
- **Observed:** A standalone random selection chose `A03_scanned_form.png`; after SIGKILL, Docling completed at attempt 2 and Datalab/reference at attempt 1 (`output-crash-random-crash-20261127T130415Z-24616.json/.md`). Ordinary kill/restart, 17-second lease expiry, new-worker resume, and whole-batch abrupt restart used `A03_scanned_form.pdf`; all recovered with Docling at attempt 2 and other jobs at attempt 1. Retry exhaustion induced three real kills on Docling; final state was FAILED at attempt 3 with retry_limit=2 and the three-abandonment threshold reached (`output-crash-retry-exhaust-20261127T130115Z-761.json/.md`).
- **Verification:** The crash lab completed against live Docker PostgreSQL, Docling, Datalab, and reference worker. Go tests were not run for this change; final build, shell syntax and diff checks follow.
- **Command:** `scripts/ocr-crash-lab.sh all /path/to/inputs`, or an individual scenario such as `scripts/ocr-crash-lab.sh retry-exhaust /path/to/inputs A03_scanned_form.pdf`. Requires provider/database environment, running `netforge-postgres`, and migration 00006.
- **Next:** Add focused automated coverage for manifest persistence and resume after interrupted submissions, then review the known OCR lifecycle gaps before broadening scope.

### 2026-11-27 — Audit output-5 references and strengthen the report
- **Reference audit:** All 16 saved inputs selected a reference and all 16 reference worker jobs completed; 31 OCR outputs had CER/WER. The worker status proves the text was loaded and persisted, not that the transcription/scope was visually correct. Visual inspection of `A05_page1.png` found its 69-character reference covered only part of the page. Corrected `testdata/ocr-references/A05_page1-reference.md` to include the visible case header, case ID, department, owner, action, raster-only notice, and footer (312 normalized characters).
- **Metric impact:** Against the old partial reference, A05 page1 had Docling CER/WER 292.75%/388.89% and Datalab 289.86%/377.78%. Those rates are mathematically possible because extra output is penalized against a very short reference, but they are misleading for this scope mismatch. Re-scoring the saved provider text against the corrected reference (offline, no provider calls) gives Docling 14.74%/18.37% and Datalab 13.78%/14.29%.
- **Report changes:** Added `ocr-batch-report <combined.json>` to regenerate Markdown from saved JSON without DB/provider calls. Reports now define CER/WER, state lower-is-better and >100% interpretation, show macro averages and paired wins, display per-input comparison tables and reference lengths, flag scope anomalies, and optionally show offline re-scores when the current reference differs from the one stored in the run. The offline re-score is explicitly separated from the old worker evidence.
- **Updated artifact:** Rebuilt `output-5.md` from the unchanged `output-5.json`. Original persisted means: Docling 36.99% CER / 51.88% WER over 16 outputs; Datalab 38.26% / 44.74% over 15. The corrected-reference offline means are 19.62% / 28.72% and 19.86% / 20.50%. Paired comparisons on original scores: CER wins Docling 6, Datalab 8, tie 1; WER wins Docling 3, Datalab 10, tie 2. Related file/page variants mean this is descriptive, not a general model ranking.
- **Verification:** `GOCACHE=/tmp/netforge-go-cache go build ./...`, `go run . ocr-batch-report output-5.json`, and `git diff --check` passed. No Go tests or provider calls run. The original JSON remains the record of the historical run; rerun the corrected input through `ocr-batch` to persist its corrected reference worker output.
- **Next:** Run the corrected A05 page 1 through the real batch path to confirm the reference worker now persists the full visible page and the live scores match the offline re-score; then decide whether to rerun the entire corpus.

### 2026-11-27 — Add a per-run pass/fail ledger
- **Change:** The Markdown report now starts with one ledger row for every input/run. It shows run ID, reference-job state, Docling and Datalab state/attempts/CER/WER, and a verdict. Failed/incomplete details are called out separately; high-error or likely scope-mismatch results are `REVIEW` instead of being hidden inside averages. Full per-run details remain below.
- **Current output-5 ledger:** 15 PASS, 1 REVIEW (A05 page 1's original short reference), 0 FAIL, 0 INCOMPLETE. Datalab's expected A07 TXT skip is explicit in its row. Corrected-reference offline scores remain distinguished from scores/reference-job evidence saved during the original run.
- **Command distinction:** `ocr-batch <input-folder> <report>` performs a new real OCR batch (database jobs and provider calls). `ocr-batch-report <report.json>` only regenerates Markdown from saved output and may calculate a labeled offline re-score against a changed reference; it makes no OCR/provider calls.
- **Verification:** Build and Markdown regeneration passed; `git diff --check` passed. No tests or external OCR calls run.

### 2026-11-27 — Add crash lineage, outage coverage, and per-attempt report history
- **Worker/job lineage:** Added `worker_id` to persisted attempts in migration 00007. Each report now records queue entry/pickup times, queue wait, worker ID, heartbeat, lease expiry, attempt outcome, completion/recovery time, and failure category/reason. Batch report Markdown shows all attempt history rather than only the latest successful output. Crash-lab JSON and Markdown include observed SIGKILL/SIGTERM or PostgreSQL stop/start events with run, job, attempt, worker, process ID, and event detail.
- **New crash paths:** Added `graceful-stop` (SIGTERM) and guarded `postgres-outage` (stop/restart the whole Docker PostgreSQL container; requires `NETFORGE_ALLOW_POSTGRES_RESTART=1`). Added a PostgreSQL integration test that closes the actual application `sql.DB` pool during handler execution and immediately before terminal outcome persistence; both cases wait for actual lease expiry and recover on a subsequent attempt.
- **Real simulations:** Graceful stop report: `output-crash-graceful-stop-20261127T135607Z-18471.md`; PostgreSQL outage report: `output-crash-postgres-outage-20261127T135835Z-12417.md`; SIGKILL report: `output-crash-random-crash-20261127T135932Z-17573.md`. Each live run records the interrupted attempt and the later worker/process that completed attempt 2. PostgreSQL outage requires a brief whole-container interruption; it is intentionally excluded from `all`.
- **Verification:** `go build ./...`, `bash -n scripts/ocr-crash-lab.sh`, and `git diff --check` passed. Pool-closure PostgreSQL integration passed both subcases. First full serial run reported `internal/job` failed but output was truncated before its assertion; standalone rerun passed, and a second full serial suite passed all packages against a disposable DB migrated 00001–00007. The live provider Go test was unset/skipped; the crash lab itself used real providers. Disposable DBs were dropped; PostgreSQL container remains running, and primary DB was not migrated.
- **Next:** Apply migrations 00006 and 00007 to the primary database before using new report history there. Review the generated crash reports; then continue with the separate corrected A05 live-reference rerun if desired.

### 2026-11-27 — Manager pitch and deep review

Prepared `docs/manager-ocr-pitch.md` from the current tree, saved `output-4`/`output-5` evidence, and current NIST/OWASP/Docling/Datalab sources. The review separates demonstrated execution and recovery from OCR selection claims, prioritizes reference quality, report persistence before export, lifecycle completion, data governance, file and URL boundaries, and a small provider registry/configuration path. Inspected code and `git status --short`; preserved existing uncommitted work. No Go code, migrations, provider calls or tests were run. Next: discuss the report-persistence slice with the learner, then implement only on explicit request; rerun corrected A05 before quoting updated accuracy as live evidence.

### 2026-11-28 — Set the NetForge finish line

The learner clarified that NetForge should end as a durable job processing engine demonstrated by OCR integrations, followed by engineering blogs and a move to a new project. M5–M9, a generic plugin system, and a broad company OCR pilot are optional future work, not NetForge requirements. Updated the manager briefing and project handoff to reflect this distinction. Inspected the working tree and current milestones; no Go code, database, tests, or provider calls were run. Next: agree on a short closeout checklist and address only a defect that blocks the demonstrated workflow.

### 2026-11-28 — Clarify engine-first scope

The learner sharpened the goal: the job processing engine is the product; OCR benchmarking is an example consumer, and benchmark methodology/model ranking are not engine completion criteria. One extra integration within OCR or another domain is optional evidence of reuse. Updated the README, handoff, design log, milestone note, and manager briefing accordingly. Inspected relevant code and preserved concurrent uncommitted work. No Go implementation, database action, provider call, or tests were run. Next: agree on an engine-focused closeout checklist and decide whether a second distinct consumer adds enough evidence to justify its small scope.

### 2026-11-28 — Code review and blog learning plan

The learner asked to understand the entire codebase while turning interesting findings into blog explanations. Created `docs/code-review-blog-plan.md` with a repository-wide reading path, a per-slice claim/evidence/limit method, a compact read/trace/check walkthrough for each of the 12 proposed topics, grouped article angles, and one small starting task in the job state and attempt model. The suggested learning order is job/attempt separation, claiming, worker capacity, retries, leases, recovery, result persistence, crash testing, PostgreSQL queue tradeoffs, integration-test isolation, architecture, then OCR evaluation. Inspected current files, relevant code, and working tree; consulted official Go and PostgreSQL documentation for context. No Go code, database action, tests, or provider calls were run. Next: review the learner's own trace of one job before proceeding to storage and concurrency.

### 2026-11-28 — Implement OCR reference/report/lifecycle hardening
- **Reference review gate:** Added `.review.json` records bound to the raw reference SHA-256. The record requires a reviewer, timestamp, matching source/reviewed page counts, transcription confirmation, and full page-coverage confirmation. Without valid review metadata, OCR/reference worker jobs still run, but CER/WER are withheld and the batch row is REVIEW. The corrected `A05_page1-reference.md` was visually checked against the full page; its sidecar records a Codex second visual pass for page 1/1, while the accompanying note says this is not independent data-owner approval. A matching reference hash is frozen in PostgreSQL migration 00008 and displayed in run reports. Datalab page count is compared with reviewed source page count; suspicious output/reference size or >100% error rates are excluded from batch averages and pairwise wins.
- **Persist/lifecycle:** `Publish` now builds the final report from persisted jobs, saves terminal report JSON to PostgreSQL, then creates the output directory and writes artifacts. Re-export can repeat safely after filesystem failure. `Execute` sets and reconciles parent run state from child jobs; resume prerequisite checks only require providers with unfinished jobs.
- **Intake/network/data policy:** Intake validates full PNG/JPEG decode and dimensions, PDF and legacy Office signatures, OOXML ZIP paths/decompression bounds, and UTF-8 text. Datalab requires HTTPS, exact allowed result hostnames (`DATALAB_RESULT_HOSTS`), max three redirects, and strips the API key across origins. Docker PostgreSQL binds to loopback; added `.env.example` and `docs/ocr-data-policy.md`, which explicitly prohibits company/confidential inputs until access, encryption, retention, deletion and backup controls exist. PDF page limits and process sandbox/resource isolation remain unimplemented.
- **A05 rerun:** Applied migration 00008 to the configured local `netforge` DB and ran the real corrected page-one benchmark. Run `1795875084675356655` ended COMPLETED; reference hash `57ef28effab2bbfea7eadbf809241a3a08e3062af9da18d9b5c852e54a917559`; review state `SECOND_REVIEW_COMPLETE`; Docling completed attempt 1 at CER/WER 14.74%/18.37%; Datalab completed attempt 1 at 13.78%/14.29% and reported one page. Parent run row is COMPLETED. Output is in `output-a05-reference-review/1795875084675356655/`.
- **Verification:** Focused second-review hash/page-coverage test passed. Focused PostgreSQL tests `TestOCRResultCommittedWithTerminalOutcome`, `TestWorkerRecoversAfterRealConnectionPoolClosures`, and `TestRepository_RecoversCrashWindows` passed against disposable DB migrated through 00008. `go build ./...` and `git diff --check` passed. No full suite run after these changes. The A05 live provider run used real Datalab and local Docling. Datalab returned Markdown directly, so signed-result redirect handling was not exercised live; configure `DATALAB_RESULT_HOSTS` if signed result URLs are returned.
- **Historical report refresh:** Regenerated `output-3.md` through `output-6.md` from unchanged JSON. Because those old runs lack hash-matched second-review records, their saved CER/WER values are now held out of current aggregates and each ledger row is REVIEW. `output-5.md` includes a separate offline re-score of saved A05 page-one OCR text against the corrected, reviewed reference: Docling 14.74%/18.37%, Datalab 13.78%/14.29%. The JSON remains unchanged historical evidence.
### 2026-12-05 — Pre-push demo review

The user asked whether the current repository is ready to push for a job application and show as a demo. Inspected the working tree, README, OCR execution and storage paths, migrations, tests, and remote. Local unit and race suites passed with a writable temporary Go cache; build, vet, and diff check passed. `DATABASE_URL` was unset, so PostgreSQL integration tests skipped; the live OCR test was not enabled, and `docling` was unavailable in this shell. No database, provider, push, or Go implementation action was taken. Presentation gaps: README has stale crash-recovery wording, lacks a complete fresh-clone migration/setup and runnable sample input, and the tracked `netforge` ELF binary is 15 MB. Next: prepare one self-contained, synthetic demo path, verify it with disposable PostgreSQL and providers, then commit/push the reviewed set.

### 2026-12-05 — Prepare the job-application demo

At the user's request, added a generated synthetic receipt image and exact reference/review sidecar in `testdata/demo/`, replaced stale README recovery wording, and documented fresh-clone prerequisites, Docling + RapidOCR installation, Compose startup, migration order, demo commands, and limitations. Removed the tracked 15 MB `netforge` executable from Git's index while keeping the local file; ignored future builds. Removed Compose's obsolete `version` key. Batch submission now saves a reserved run ID in its manifest before database acceptance and reuses that ID after a crash; added an integration test for the accepted-run/old-manifest window. A full serial Go suite passed against disposable PostgreSQL migrated through 00008, including the new test and older crash/connection-loss tests. The disposable database was dropped. The post-change race suite passed without DATABASE_URL; build, vet, `git diff --check`, and `ocr-intake` on the fixture passed. After sourcing `.env`, configured Docling and Datalab were available. A live synthetic batch run (`1796463049780629825`) completed reference, Docling, and Datalab jobs on attempt 1, with a PASS ledger and no failures. Docling scored 0.00% CER/WER and Datalab 1.93%/3.45% against this one generated image; no general provider ranking is implied. `ocr-batch-report` rebuilt Markdown from saved JSON without provider calls. `docs/demo-run.md` captures the shareable result; local output stays ignored. No push occurred. Next: user reviews, commits, and pushes.
