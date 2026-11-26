# NetForge — LLM Tutor Session Brief

**Last updated:** 2026-11-26. `docs/agent-memory.md` and `docs/next-session.md` hold the current checkpoint; `docs/SPECIFICATION.md` is the product and teaching contract.

## Product direction

NetForge is pivoting to a distributed OCR benchmarking and document intelligence platform. The existing Go durable job engine is the foundation and stays domain-agnostic. The current repository has no OCR adapters or benchmark pipeline yet.

**M3:** Accepted 2026-11-24. Full Go and race suites and PostgreSQL integration passed against disposable `netforge_m3_test`; crash-window tests simulated lease expiry/recovery but did not kill/restart an OS process.

**M4:** Design only. One plain-text image, verified reference text, two independent OCR inference jobs, persisted raw outputs, deterministic CER/WER and latency, retrievable report, isolated partial failure. Exact engines/integration are undecided. First discuss requirements; do not research/select models or implement prematurely.

User requested that project work not stretch beyond need because it is becoming draining. Keep the active slice small and avoid advancing future milestone scope early.

## Teaching contract

- Learner owns implementation; no Go implementation changes unless explicitly requested.
- Stage 0: goal, constraints, concepts, one small task; no code or prescribed schema/field lists.
- Teach the concept and trade-offs, invite a learner design, then review and challenge assumptions.
- Explain unfamiliar technical terms immediately in brackets.
- Keep concurrency, scheduling, transactions, retries, and cancellation learner-owned unless full code is explicitly requested.
- Report only verification actually run and distinguish user-reported evidence.
- Update `agent-memory.md`, `progress.md`, and `next-session.md` after meaningful progress.

## Next small task

Ask the learner to describe one simple printed-text image for M4 and confirm whether exact reference text is available. Do not introduce model selection or implementation in that step.

## Current code map

- `internal/job/`: job/run state, repository contracts, retry and attempt behavior.
- `internal/worker/`: bounded execution, claimer, lease renewal and cancellation.
- `internal/storage/postgres/`: durable repository and PostgreSQL integration coverage.
- `migrations/`: persisted job, retry, attempt, and lease schema.

Potential OCR boundaries are described in `docs/architecture.md`; they are direction, not existing packages or a checklist to implement wholesale.
