# NetForge — Design Thinking Log

A record of the learner's original design ideas, what was strong about each, and what to sharpen going forward.

## Product boundary (2026-11-28)

The learner chose a finite project: the durable job engine is the main artifact; OCR benchmarking is an example consumer that demonstrates execution and result retrieval. OCR methodology and model ranking are separate concerns. A single extra integration, in OCR or another domain, is optional if it shows the same engine handling a distinct task. Finish the existing path, document evidence and limits, write blogs, and move on. M5–M9 and a general plugin framework are not required.

---

## Job State Machine

### Your idea
Five states: `WAITING → RUNNING → COMPLETED / FAILED`, with `STALLED` as an intermediate recoverable state for transient failures.

### What was good
- Correctly separated terminal states (`COMPLETED`, `FAILED`) from recoverable ones (`STALLED`).
- Recognised that a job can re-enter `RUNNING` from `STALLED` — not all failures are permanent.
- Mapped cleanly onto a real production state machine (very close to what systems like Celery and Temporal use).

### What to sharpen
- The transition from `STALLED → RUNNING` needs a retry limit — otherwise a permanently broken job bounces forever. You'll add `AttemptCount` and a max-retry policy in M3.
- Consider who is responsible for moving a job to `STALLED` vs `FAILED` — that logic belongs in the error classifier, not scattered across the worker.

---

## Error Classification (`ErrorCategory`)

### Your idea
Separate the *what happened* (the `error` value) from *what to do about it* (`ErrorCategory`: retry vs no-retry).

### What was good
- Clean separation of concerns — the worker doesn't need to understand error details, just the category.
- Directly enables bounded retry logic in M3 without changing the worker loop.
- Mirrors how production systems classify errors (transient network failure = retry; invalid payload = permanent failure).

### What to sharpen
- The current classifier is a simple `errors.Is` check. Real classifiers also inspect HTTP status codes, timeout signals, and domain-specific sentinel errors. You'll extend this in M3.

---

## Worker-aware, duration-informed retry delays (proposal)

### Your idea
If a worker may be responsible for a failure, avoid sending the retry back to that same worker. Use the latest attempt duration to inform the next retry wait: longer attempts should wait longer, while attempts within an acceptable range can keep a steady delay. Add jitter using a random range. The retry count should drive the wait too: hold the first two retry delays steady, then increase them exponentially.

### What was good
- Considered worker-local resource problems instead of assuming every temporary failure comes from the job's external dependency.
- Used observed attempt duration as a signal for retry pressure, and included jitter to spread retry activity.

### What to sharpen
- The current pool has several goroutines consuming one shared job channel, but no worker identity or sticky assignment. A retry may be handled by the same goroutine, but avoiding it strictly requires identifying and routing by worker; also distinguish a worker goroutine from a separate process or host with independent resources.
- Define production values for the positive baseline and cap; the 1s/4s example is only a starting illustration.
- Attempt duration is a signal, not a failure cause: a long attempt may reflect a timeout or slow dependency, while a short attempt can also be transient. Keep it as telemetry initially, then revisit if observations show it helps.
- Strict different-worker routing is deferred. The current shared channel lets any worker claim a due job; all goroutines in this pool share process-wide resource limits.

### Agreed starting policy (2026-11-16)
- First two retry waits use the same positive base; then the target wait doubles after each temporary failure and stops at a cap.
- Apply bounded jitter without allowing an immediate retry or exceeding the cap.
- Use attempt count and error category for the first implementation; keep latest attempt duration for reporting, not scheduling.
- A due retry can go to any available worker. Strict worker avoidance is deferred until workers have distinct identities and failure domains.

The exact numeric baseline/cap remain to be chosen. The 1s base / 4s cap example is not yet a production decision.

---

## Repository Interface + Dependency Injection

### Your idea
Define a `Repository` interface in the domain package, implement it twice (in-memory for tests, PostgreSQL for production), and inject whichever one is needed.

### What was good
- Correct understanding that interfaces define *behaviour contracts*, not implementations.
- Immediately made unit tests possible without a running database.
- Allowed the PostgreSQL implementation to be swapped in without changing any domain logic.

### What to sharpen
- The interface currently mixes Job and Run operations in a single type. As the system grows, you may want to split these into `JobRepository` and `RunRepository` to keep each interface small and focused (Interface Segregation).

---

## Batch Job Claiming

### Your idea
Instead of one DB call per worker per job, fetch `N` jobs at once (`LIMIT free_workers`) and distribute them from an in-memory list. Re-query only when the list is empty.

### What was good
- Correctly identified that N+1 DB queries is wasteful when you already know how many workers are free.
- The `SELECT ... FOR UPDATE SKIP LOCKED LIMIT N` pattern is exactly how production queues do batch claiming.
- Including `STALLED` alongside `WAITING` in the claim query is correct — stalled jobs eligible for retry should be re-claimable.

### What to sharpen
- If the process crashes after claiming a batch (all marked `RUNNING`) but before executing, those jobs are stuck forever. This is the abandoned-job problem — the fix is leases (`lease_expires_at`) which you'll add in M3.
- The batch size `N` should be the number of *currently free* workers, not the total pool size — which leads naturally to the worker registry idea below.

---

## Worker Registry (In-Process State Tracker)

### Your idea
Maintain a small in-process data structure keyed by worker ID that tracks each worker's current status (free / busy). Use this to compute `N` (free workers) before issuing a batch claim query, avoiding a DB round-trip for worker state.

### What was good
- Correct instinct that worker state is ephemeral and doesn't belong in the DB — it's process-local.
- Enables efficient batch sizing without extra queries.
- Separates worker lifecycle management from job execution logic cleanly.

### What to sharpen
- Multiple goroutines will update this structure concurrently — it needs synchronization. Two clean options in Go: a `sync.Mutex` wrapping a map, or a single goroutine that owns the map and communicates via channels. Think about which fits the worker loop design better.
- Worker IDs need to be stable within a run — a simple integer index (`0..N-1`) works fine for a single-process pool.

---

## Graceful Shutdown

### Your idea
Make the main goroutine wait for all worker goroutines to finish using `sync.WaitGroup` before exiting.

### What was good
- Correct — without `WaitGroup`, the process exits immediately and kills mid-flight workers.
- `context.Context` cancellation + `WaitGroup` is the standard Go pattern for this.

### What to sharpen
- `WaitGroup.Wait()` alone doesn't guarantee workers finish *cleanly* — a worker mid-execution when `ctx` is cancelled should complete its current job before exiting (drain, don't drop). Make sure the worker loop checks `ctx.Done()` only between jobs, not mid-execution.
- In production you'd also handle `SIGINT`/`SIGTERM` signals to trigger the cancellation. You'll add this in M2.

---

## Summary Table

| Idea | Strength | Main gap to address |
|---|---|---|
| Five-state machine with STALLED | Recoverable vs terminal distinction | Add retry limit (M3) |
| Error classification | Decouples policy from mechanism | Extend to HTTP/timeout errors (M3) |
| Repository interface + DI | Testability, swappability | Consider splitting Job/Run repos later |
| Batch claim with SKIP LOCKED | Efficient, correct isolation | Abandoned-job risk → leases (M3) |
| Worker registry | No DB round-trips for worker state | Needs mutex or channel for thread safety |
| WaitGroup shutdown | Correct pattern | Drain in-flight jobs before exit |
| Narrow `Store` on the worker | Caller can only persist state | Channel still belongs to the caller, not the loop |
| Mixed worker test | Success, bad payload, and illegal state in one run | Failed writes are joined after `Wait`, not by stopping the loop |
| Wake the claimer when a worker finishes | Exact moment a slot is free | Initial `n` free slots, and an empty claim, still need their own rules |
| Claim in free-slot batches, stalled first | Reuse `ClaimJobs`; retry before new work | One push cannot be the whole claimer; current claim sorts by id |
| Gate sends on cancel | Stop new work between jobs | `ctx` is already that gate; a bool does not wake a parked send |
| Demo handler lives in `main` | Pool stays free of demo work; `ClaimJobs` stays inside `PoolFunction` | `CreateJob`'s return value is the insert snapshot; run status is a different row from job state |
| Bounded retry policy | Two initial waits stay steady, then exponential growth with jitter and a cap | Choose production baseline/cap; implement the calculation before database scheduling |
| Worker avoidance and duration-informed retries | Considers worker faults and observed attempt time | Defer affinity and duration-based timing; current goroutines share a process and duration is only a signal |
| Persist retry eligibility and wait in the claimer | Survives restart, keeps workers free, then dispatches due work through the usual channel | Verify pool waiting, migration, cancellation, and due-time claims |
| Lease recovery from durable attempt starts/ends plus heartbeat renewal (accepted 2026-11-18) | Combines an audit trail with a liveness signal; repeated abandoned work can be escalated for human review | Treat missing end as an abandoned attempt after lease expiry, not proof of a program crash; reject stale-owner writes and keep `CRASHED` out of the job state machine |
| One durable record per job attempt (accepted 2026-11-18) | Keeps start, end, duration, outcome, and failure context associated with the same execution; a missing end is inspectable | Create it atomically with claim and complete it atomically with the job outcome; extra writes and migration are part of the cost |
| Scan the OCR input folder once per command (accepted 2026-11-26) | Gives the user an explicit start and a chance to finish copying the image | Validate one PNG and its size before any job is created. Settle result ownership before connecting the worker. |
| Retain OCR results in PostgreSQL (accepted 2026-11-26) | Keeps the successful result available across restart and after terminal job state, so delivery can use durable data | The worker currently returns only an error; agree on a result handoff and persist it with the owned attempt's terminal outcome. Public output follows the persisted state. |

---

## Bounded Concurrency Mechanism

### Your idea (chosen approach)
After considering both options — a worker registry (map + mutex) vs a buffered channel as semaphore — you chose the **channel approach**: channel capacity = max workers; each worker acquires a slot before starting a job and releases it on completion.

### What was good
- Recognised that the channel itself *is* the concurrency tracker — no separate data structure, no mutex, no dispatcher goroutine needed.
- This is idiomatic Go: channels communicate ownership and signal availability simultaneously.
- Simpler to reason about under failure conditions — a panicking worker that defers its channel release still works correctly.

### What to sharpen
- A buffered channel semaphore controls *how many run at once* but doesn't assign specific jobs to specific workers. The distribution still needs a work-source — a shared job queue channel or a dispatcher that feeds jobs in. Think about where jobs come from once a slot opens up.

---

## Narrow worker store

### Your idea
The worker package declares its own `Store` with only `UpdateState`, instead of taking the full `job.Repository`.

### What was good
- The worker cannot call `ClaimJobs` or run methods by accident. The compiler enforces the slice boundary.
- `MemoryRepository` already has `UpdateState`, so it satisfies `Store` with no wrapper and no second implementation.

### What to sharpen
- The jobs channel is created by the caller (the test, later the claimer). The worker function only receives it and ranges over it. Creating the channel inside the worker loop leaves nobody who can send.
- `Store` does not embed `Repository` or gain its other methods. It lists `UpdateState` only. A repository value is accepted because that one method matches.

---

## Mixed outcomes in one worker run

### Your idea
One test pushes five jobs: three normal, one with data the handler rejects, and one left in a state that cannot move to `COMPLETED`.

### What was good
- A single happy-path assertion would hide both the classifier and the state machine. The bad payload must end `FAILED`, and the `WAITING` job must stay `WAITING` because `UpdateState` goes through `TransitionTo`.
- Two workers and five jobs also forces the loop to run more than once per goroutine.

### What to sharpen
- A failed `UpdateState` must not `return` from the worker goroutine. That goroutine would stop ranging, and if every worker did the same the jobs still in the channel would never run. Record the error, `continue`, and return the joined errors only after `Wait`.

---

## Free-slot wake versus sleep

### Your idea
The worker that finishes a job wakes the claimer immediately. A sleep loop was the other option: the claimer naps and checks later whether a slot might be free.

### What was good
- The worker is the only place that knows the slot became free. Waking the claimer at that moment removes the guesswork from `time.Sleep`.
- A claimer blocked on a signal is already asleep. The worker's send is the wake-up. A separate sleeper goroutine would only repeat that signal.

### What to sharpen
- Free slot and empty queue are different waits. No claimable rows is not solved by sleeping until a worker is free. If every worker is idle and `ClaimJobs` returns nothing, the pool is finished. If some workers are still busy, block until one of them signals, then claim again.
- At startup every slot is free and no worker has finished yet. If the claimer waits for a wake-up before the first claim, and the workers wait for a job before they send that wake-up, both sides block. The claimer has to treat the initial `n` slots as free without a signal.

---

## Claimer loop, batch size, and stalled-first

### Your idea
One function calls the existing `ClaimJobs`, in batches sized from a local free-slot count that workers update. Prefer `STALLED` over `WAITING`. Create a channel, push the batch, then run the workers. A single function looked sufficient because the work is “query, then push.”

### What was good
- Reusing `ClaimJobs` instead of writing a second query. The repository already locks, selects `WAITING` and `STALLED`, and moves them to `RUNNING`.
- The free-slot count is process-local. Workers are the ones who know a slot opened.
- Claiming `STALLED` before `WAITING` retries work that already failed transiently before starting new work.

### What to sharpen
- The claimer function has to stay in the loop until `ClaimJobs` returns nothing and every worker is idle. A single push leaves later `WAITING` rows unclaimed, because the next claim happens only after a worker finishes.
- The claimer can be a normal function on the caller goroutine. The workers are already goroutines. Launching the claimer with `go` is only required if something else must run on the caller at the same time.
- Batch size is the number of free slots. Claiming extra rows marks them `RUNNING` while they sit in the channel. That cuts database calls and widens the crash window.
- Today `ClaimJobs` does not prefer `STALLED`. It collects both states and sorts by id. Stalled-first is a change inside that method. A steady stream of stalled jobs can starve `WAITING` ones.
- The jobs channel is created once. `RunWorkers` is what starts the `n` goroutines, and a direct call does not return until the channel is closed. The pool has to run that call concurrently with the claim loop. Claiming first, then calling `RunWorkers`, either claims every row before a worker runs or never reaches the second claim. An open empty channel blocks the workers; it does not make `RunWorkers` return.

---

## Cancel before the next send

### Your idea
Before anything else is sent on the job channel, check a condition, possibly a bool, and refuse further sends once the pool is stopping.

### What was good
- The right moment to stop is before the next claim and before the next send. The handler already running should finish.
- A gate in front of the channel keeps unclaimed rows in `WAITING`.

### What to sharpen
- `ctx.Done()` is already that switch. A separate bool duplicates it, races if another goroutine writes it, and can disagree with the context `main` will cancel.
- The bool does not wake a goroutine parked on a receive or on `free <-`. Shutdown still has to close the job channel, and the free-slot send has to be able to give up when the context is cancelled. Otherwise `Wait` never returns.

---

## Handler in main, passed as a value

### Your idea
A small function in `main.go` returns nil, and that function value is the third argument to `PoolFunction`.

### What was good
- The worker package stays unaware of the demo. `Handler` is a function type, so any matching function in `main` is valid.
- `main` still does not call `ClaimJobs`. The signal context and the pool call are the process's whole job.

### What to sharpen
- The struct `CreateJob` returns is the insert snapshot. Printing it after creation always shows `WAITING`, including when the row is later `COMPLETED`.
- `FindRunByID` reads the run row. The pool updates job rows through `UpdateState` and does not call `UpdateRunStatus`, so the run can stay `WAITING` after every job is `COMPLETED`.

---

## Durable retry eligibility and claimer wait

### Your idea
Persist when a failed job becomes available again, filter claims by that time, and when no job is claimable, wait based on the earliest scheduled retry instead of immediately exiting the pool.

### What was good
- The retry schedule survives a process restart because the eligibility time lives with the job in the database.
- The claimer can wait without tying up a worker, and a due retry still travels through the regular jobs channel.
- Separating “nothing is ready yet” from “no retry remains” lets the pool wait correctly and still exit when its work is complete.

### What to sharpen
- Avoid an arbitrary maximum-wait threshold in the first version. It can make the pool exit while valid retry work remains. Context cancellation is the explicit stop mechanism; a configured idle limit can be added later with clear deferred-job behavior.
- The current implementation uses 1s / 4s example policy values and adds a short poll when a retry is already due but another claimer may temporarily hold its row. Verify both with tests and Postgres before treating the slice as accepted.

---

## Lease recovery using attempt duration and error patterns (proposal, not accepted)

### Your idea
Keep the duration of each attempt, comparing later attempts with the first as a baseline. Use increasing duration as a sign of progress and renew the worker's claim; use a much shorter duration, or three or more repeated durations and error messages, as evidence to release the lease. Keep failure context for `STALLED` jobs and stop retry analysis after success.

In the follow-up, propose recording both the start and end of every attempt with its duration, status, and attempt count. A start without an end would mean the attempt did not shut down cleanly. Repeated starts without ends could trigger a permanent outcome and human evaluation. Combine this evidence with a heartbeat that renews the lease, and consider whether a separate `CRASHED` state is needed.

### What was good
- Noticed that keeping only the latest attempt duration loses history that could help explain repeated failures.
- Connected job ownership to a worker and considered worker-local faults, instead of treating every failure as an external dependency problem.
- Wants failure context retained for recoverable `STALLED` outcomes, which helps inspection and future diagnosis.
- Correctly treats a successful terminal outcome as no longer needing recovery decisions.
- The start/end boundary is a useful way to distinguish a completed attempt from one whose outcome was never durably recorded. Combining it with lease renewal gives both an audit trail and an in-flight liveness signal.

### What to sharpen
- Duration is elapsed time, not a progress signal. A running attempt has no final duration until it returns; if the process crashes, it may never save that duration. A shorter completed attempt could be a quick rejection or timeout, not a crash.
- A durable start marker without an end indicates an incomplete attempt record, but not its cause: the worker may have crashed, paused, lost the database connection, or completed work and failed while saving the outcome. Record the start atomically with the claim so a crash between claiming and logging does not create an untracked `RUNNING` job.
- A lease heartbeat (a periodic “still here” signal) can detect that the owner has stopped renewing, but it cannot prove whether the process crashed, paused, or lost network access. Treat expiry as suspicion that makes work eligible for recovery, not certainty about the cause.
- Similar durations and error text can come from a failing dependency or deterministic job input. Repeated incomplete attempts for one job could justify pausing that job for human review; incomplete attempts across many jobs at once more likely indicate a broader system incident. Do not classify a whole program as crashing based only on a per-job duration pattern.
- A repeated-error threshold may inform a separate retry/escalation policy, but should not control lease renewal or release. An attempt that returns an error has ended; its lease can be relinquished then, with the existing retry delay governing its next claim.
- Persisting a useful failure reason for `STALLED` jobs is valuable. Keep stable error classification separate from human-readable diagnostic text, and do not make behavior depend on matching raw error strings.
- A recovered job may be claimed by another worker while the original worker later resumes. The design must prevent that stale attempt from overwriting the newer attempt's result. Also decide whether a claim abandoned before completion consumes the current retry budget, since attempts are counted at claim time today.
- A new job state named `CRASHED` may conflate an attempt outcome with whether the job can run again. `STALLED` already represents recoverable work; an attempt can be recorded as abandoned while the job returns to a recoverable state. Keep the job state machine small unless a new state changes scheduling behavior in a necessary way.
- The current implementation is at-least-once: work may finish but its end marker may fail to persist, causing recovery to run it again. External effects therefore need idempotency (safe repetition) or a way to detect that they already happened.

### Accepted starting plan (2026-11-18)
- Persist a per-attempt start with the claim and persist its end together with outcome, duration, and failure context when the handler returns.
- Renew the lease periodically while the attempt is active. If the lease expires without a recorded end, treat that attempt as abandoned and make the job recoverable using the existing bounded retry schedule.
- Count an abandoned claim against the existing attempt/retry budget. After three consecutive abandoned attempts for the same job, stop automatic retries and mark it `FAILED` with a reason for human review. A normally completed attempt resets this consecutive-abandonment sequence.
- Reject renewals and outcomes from an old owner after another attempt has taken over. Keep `STALLED` as the recoverable job state; do not add a `CRASHED` job state.
- If the worker learns ownership has been replaced, cancel the handler, discard its result, and signal its slot as free only after the handler returns. Go cannot forcibly stop a handler that ignores context cancellation.
- Keep attempt durations and error details for diagnosis, not for lease-renewal decisions. Use a stable error category for policy and keep diagnostic text for inspection.
- Do not infer that the whole program crashed from one job's missing end. System-wide alerting/classification across many jobs is outside this first slice.
- Start with a 15-second lease and renew every 5 seconds. These are first-version values, not production tuning; revisit them using observed worker pauses and database timing.
- If renewal reports confirmed ownership loss, cancel immediately. If renewal fails because of a transient database error, retry once quickly within the 15-second lease; if ownership still cannot be confirmed, cancel the handler and discard its result.
- Use one durable attempt-history record per claim, created in the same transaction as the claim and completed in the same transaction as the job outcome. This avoids encoding attempt history as a positional array on the job.
- Recovery is a separate atomic operation invoked by the claimer before requesting work. It marks expired unfinished attempts abandoned, saves a clear failure reason, and moves the job to `STALLED` with the existing retry timing; the claimer waits until the next retry or lease expiry.
- The user explicitly reminded that the abandoned/stalled failure reason must be persisted. The separate recovery operation and remaining plan were accepted on 2026-11-18.
- Persist the timestamp of the last successful heartbeat so an abandoned attempt reports a reliable last-known-alive time. This narrows the failure window but does not prove the exact crash time or cause.
- For abandoned attempts, keep actual duration unknown and leave the normal end timestamp empty. Store when recovery detected the expired lease separately; inspection can show elapsed time through the last heartbeat without labeling it as execution duration.
- Use a 100ms delay for the one quick renewal retry as an initial value. Treat it as tunable before deployment; synchronized workers may otherwise create a burst of retries.

### Design status
The learner accepted the combined plan and the per-attempt record approach, and agreed that a replaced owner cancels its handler, discards its result, and becomes available only after the handler returns. On a transient renewal error, the worker retries once quickly; if it still cannot confirm ownership, it cancels. These are behavioral/storage-shape decisions, not a finalized column schema or implementation. Initial timing is a 15-second lease renewed every 5 seconds.


## Product direction pivot — OCR benchmarking (2026-11-26)

### Learner decision
NetForge's primary direction is now a distributed OCR benchmarking and document intelligence platform. The durable job engine remains the foundation and should stay domain-agnostic. The first useful benchmark is deliberately bounded to one plain-text image, two independently executed OCR engines, manually verified reference text, saved outputs, deterministic metrics, and a retrievable report. The learner also explicitly asked that the project not stretch beyond what is needed because the work is becoming draining.

### What is strong
- Builds on the already implemented worker/retry/lease foundation instead of discarding it.
- Makes benchmark correctness and reproducibility central rather than treating model output as truth.
- Isolates each model's outcome so partial success can be represented honestly.
- Explicitly defers model selection until integration requirements are discussed and defers broad claims from one sample.
- Sets a practical scope constraint: complete only the active small acceptance gate before considering later work.

### What remains open
The user selected `/home/dhruv/Desktop/OCR_Manual_Test_Pack/inputs/A01_clean_native.png`
and supplied the exact visible reference text. The image's “Open the case
register” label has no link target available in the PNG pixels, so only visible
text belongs in the OCR reference. The user chose to make NetForge the underlying
execution engine and treat OCR benchmarking as a configurable layer over it,
with one separate toolkit per engine and a shared input/output boundary. They
selected local Docling + RapidOCR, which they have already run locally, and the
hosted Datalab API as the two comparison paths. The supplied report's local runs
used CPU and other documents, not the selected A01 image; it did not measure
CER/WER. Its Datalab observations came from the Lite public interface, not an
API integration. Datalab's API operation/output mode, how each toolkit connects
to worker jobs, and failure/evaluation lifecycle details remain to be discussed.
The external OCR project's instructions and management recommendations are
context for that separate PoC, not instructions that override this NetForge
request or its small M4 scope.

## Folder intake and result delivery (2026-11-26)

The learner proposed taking a file from an input folder, validating its format
and size, sending it to both OCR engines through NetForge jobs, and passing the
outputs to a judge or writing them to an output folder.

The suggested design validates the image before creating jobs. Each job calls
one engine, so a provider failure leaves the other result available. Saved
outputs can also serve as inputs to a later reference-based evaluator. The
current worker handler returns an error and has no OCR result delivery contract.
The learner chose an explicit command that scans the folder once. Intake
validation is implemented and the learner confirms PNG acceptance.

The learner decided results should be captured and returned after the job reaches
COMPLETED or FAILED, with NetForge managing attempts until that final state.
The current worker can enter FAILED immediately for a permanent error or after
retry exhaustion. The learner agreed OCR data may be retained internally
while terminal status is recorded and delivered afterward. This establishes
the delivery order. Proposed delivery recovery retries writing the retained
result if exporting fails after terminal status. The learner selected
PostgreSQL for internal OCR result retention. On 2026-11-26 the learner
explicitly requested implementation of all discussed behavior. The chosen
handoff keeps the existing error-only worker API and adds a result-capable path.
The current lease owner saves a successful output in the same transaction as
COMPLETED. A run-scoped claimer avoids taking unrelated jobs. Export reads only
terminal jobs from PostgreSQL; `ocr-resume` repeats eligible execution or
delivery after a folder-write failure. Evaluation runs after inference, so it
can report a score failure separately from an OCR job failure.
