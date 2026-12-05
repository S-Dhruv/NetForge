# NetForge — LLM Tutor Session Brief

**Last updated:** 2026-11-26. `docs/agent-memory.md` and `docs/next-session.md` hold the current checkpoint; `docs/SPECIFICATION.md` is the product and teaching contract.

## Product direction

NetForge is a configurable benchmark runner built on a durable, domain-agnostic Go job engine. OCR is the first workload. Each engine has a separate toolkit behind a shared input/output boundary. The first worker-driven OCR benchmark path is implemented with PostgreSQL result retention and terminal output delivery.

**M3:** Accepted 2026-11-24. Full Go and race suites and PostgreSQL integration passed against disposable `netforge_m3_test`; crash-window tests simulated lease expiry/recovery but did not kill/restart an OS process.

**M4:** One PNG and a user verified reference produce two independent jobs, saved raw outputs, and a retrievable report with CER/WER and latency. The local Docling + RapidOCR A01 conversion passed; fake-engine and mocked Datalab tests passed. The Datalab key is absent, so a live two-provider benchmark has not run. The user's suggested Markdown is not yet a verified reference file.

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

Finish serial database verification after the final code edit, then verify the A01 reference and run the real two-provider benchmark once Datalab access is available. Apply migration 00006 before using the intended database.

## Current code map

- `internal/job/`: job/run state, repository contracts, retry and attempt behavior.
- `internal/worker/`: bounded execution, claimer, lease renewal and cancellation.
- `internal/storage/postgres/`: durable repository and PostgreSQL integration coverage.
- `internal/ocr/`: intake, toolkits, scoring, run execution, and export.
- `migrations/`: persisted job, retry, attempt, lease, and OCR result schema through 00006.

The implemented boundary and remaining live verification gap are described in `docs/architecture.md`.
