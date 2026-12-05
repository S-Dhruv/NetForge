NETFORGE

Project Charter, Engineering Specification & LLM Teaching Guide

Durable Go job processing demonstrated through OCR benchmarking  |  Living project document  |  Updated 28 November 2026

**Current completion boundary (clarified 2026-11-28):** The durable job engine is the product; OCR benchmarking is an example consumer, not an engine acceptance criterion for OCR quality or model choice. Demonstrate reliable execution and result retention through the existing consumer, optionally add one bounded integration to show reuse, document observed behavior and limits, write engineering blogs, and move on. Later milestone ideas are not required.

| Purpose of this documentThis is the source of truth for any AI assistant teaching, planning, reviewing, or helping implement NetForge. It defines the product, architecture direction, milestones, learning method, engineering standards, and how project context must be maintained. The assistant must teach the user to build the system—not silently build a large opaque codebase on their behalf. |
| --- |


## How an LLM should use this document

Read the whole document before proposing architecture or code. Treat it as the project's current contract, but verify assumptions against the actual repository.

At the start of a new session, inspect the repository and the project-state files described in Section 15. Identify the current milestone, completed evidence, blockers, and next smallest task.

Do not assume a milestone is complete because code exists. Completion requires tests, observable behavior, and the acceptance criteria in this document.

Teach interactively: explain the concept, ask the learner to reason or implement a small piece, provide graduated hints, review their attempt, and only then show a reference implementation when useful.

When a recommendation conflicts with this document, explain the trade-off and propose a deliberate decision record instead of silently changing direction.

## 1. Executive summary

NetForge is a durable Go job processing engine. OCR benchmarking is its first consumer. The engine handles accepted work, bounded execution, retry, lease-based recovery, and terminal result retention; the OCR layer handles provider integrations, comparison, and reporting. The project is learning-first and advances through small, verified slices.

**One-sentence mission:** Build a reusable, durable job engine and prove its behavior through real integrations, starting with OCR.

The current product milestone is intentionally small: one plain-text image, two OCR engines, verified reference text, independent inference jobs, raw output persistence, deterministic CER/WER and latency, and a retrievable comparison report. Each engine has a toolkit for engine-specific input and connection details behind a shared input/output boundary. The implemented paths are local Docling + RapidOCR and hosted Datalab Convert with configurable mode and Markdown text. Mocked end-to-end behavior is verified; a live two-provider A01 benchmark remains outstanding.

## 2. Product goals and non-goals

### Goals

- Build a minimal end-to-end OCR benchmark using the existing durable job engine.
- Compare independent OCR outputs against verified ground truth using transparent, repeatable metrics.
- Preserve enough input, model, preprocessing, and evaluation context to interpret and reproduce results as the project grows.
- Keep inference failures isolated so one model's failure does not erase another model's result.
- Keep the execution engine domain-agnostic and the OCR layer responsible for OCR behavior.
- Learn production-quality Go and distributed-systems concepts through small implementation slices.

### Non-goals for the current milestone

- Custom model training, Kubernetes, complex distributed infrastructure, or advanced GPU scheduling.
- LLM judging, consensus-generated ground truth, arbitrary universal scores, or claims of broad model superiority from one image.
- Large datasets, complex document/table evaluation, automatic classification or model routing.
- Sophisticated frontend, unnecessary microservices/frameworks, or a separate queued job for every internal operation.
- Selecting particular OCR engines before discussing integration requirements.

These are not permanent prohibitions. Revisit later only when evidence and user requirements justify the added scope.

## 3. Primary workflow

### M4 — One-image OCR benchmark

A user supplies one plain-text image and its exact, manually verified reference text. NetForge creates a benchmark run and independently executes two selected OCR engines through the existing job engine, using one engine-specific toolkit per engine behind the shared input/output boundary. Each raw output is retained. A deterministic evaluator computes character error rate (CER), word error rate (WER), and inference latency. NetForge persists a comparison report that can be retrieved later.

If one engine fails, the other result remains available. The report distinguishes an inference failure from an evaluation failure and states that a one-image result is not a general model ranking.

Later milestones may add PDFs, datasets, structured extraction, and historical analytics. They are not part of the first workflow.

## 4. Product requirements

| ID | Requirement | Acceptance intent |
| --- | --- | --- |
| PR-01 | Benchmark request | Accept one image and verified reference text; return a durable run identifier. |
| PR-02 | Independent inference | Execute two selected OCR engines independently through the existing job engine. |
| PR-03 | Output persistence | Retain each engine's raw output and associate it with the benchmark run. |
| PR-04 | Deterministic evaluation | Calculate CER and WER from raw output and verified reference; record inference latency. |
| PR-05 | Comparison report | Persist and retrieve per-engine outputs, metrics, and outcome status. |
| PR-06 | Partial failure | Preserve a successful engine result if the other inference job fails. |
| PR-07 | Failure distinction | Represent inference failure separately from evaluation/report failure. |
| PR-08 | Reproducibility | Record input identity and, as integrations are selected, model/version/config, preprocessing, reference, and evaluation method. |
| PR-09 | Existing job lifecycle | Preserve durable acceptance, bounded claims, attempts, leases, retries, recovery, and inspectability. |
| PR-10 | Configuration safety | Keep credentials out of source control and logs; bound external calls if/when APIs are chosen. |
| PR-11 | Scope discipline | Add only the smallest behavior required by the active milestone; do not make every pipeline stage a queued job by default. |

The user selected local Docling + RapidOCR and the hosted Datalab API. The first implementation uses Datalab Convert with Markdown text and a recorded, configurable mode. Validate that choice with a live request before M4 acceptance; do not add a generic plugin loader or broader provider support without a demonstrated need.

## 5. Job model and lifecycle

A job is one bounded unit of work with a stable identity, explicit input, result, retry policy, timeout, and observable lifecycle. A run groups related jobs for one benchmark request. The current implementation uses `WAITING`, `RUNNING`, `STALLED`, `COMPLETED`, and `FAILED`; do not rename or expand states as part of M4 without a demonstrated need.

M4's two inference jobs are independently inspectable. Evaluation and reporting run after terminal job outcomes and are not separate queued jobs in this first version.

The existing model includes attempt count, retry eligibility, lease expiry, attempt history, heartbeat, outcome, and failure reason. New OCR result records should be designed only when the first workflow is concrete.

### Core invariants

Persist a job before acknowledging that it was accepted.

Only one valid lease holder may own a job at a time; lease acquisition must be atomic.

A worker must not overwrite a newer lease/attempt after its lease has expired.

Retry behavior is bounded and based on error classification, not unconditional repetition.

External side effects must be idempotent or guarded by idempotency keys where possible.

A process restart must not erase accepted work or its completed results.

A parent job can proceed when its dependency policy is satisfied, not merely because all workers have stopped.

Every terminal result should be explainable from persisted state and logs.

### Exactly-once execution: an important distinction

Do not promise exactly-once execution. In a crash/retry system, a task may execute more than once even if its result is committed once. Design for at-least-once attempts plus idempotent operations and deduplicated result commits. Explain this distinction clearly during teaching.

## 6. Architecture direction

Start as a modular monolith. Keep the existing Go job engine domain-agnostic. Add OCR-specific use cases and adapters only as the M4 design becomes concrete; do not create speculative packages or split into services.

| Boundary | Responsibility |
| --- | --- |
| Existing job engine | Durable jobs/runs, storage, bounded workers, claims, leases, retry scheduling, and recovery. |
| OCR benchmark use case | Accept a benchmark request, coordinate the two inference jobs, evaluate available results, and persist/retrieve the report. |
| OCR engine toolkits | Handle engine-specific input and connection details and return outputs through a shared boundary; in-process versus external execution is undecided. |
| Evaluation | Normalize outputs for comparison and calculate deterministic metrics against verified reference text. |
| Report persistence | Retain per-engine outcome and comparison context for later inspection. |

Go remains responsible for orchestration and persistence. Inference may eventually use a local executable, a service, or an external API. First discuss requirements such as local versus hosted execution, hardware, cost, credentials, and repeatability; then decide the smallest integration. Do not choose libraries or providers yet.

Use PostgreSQL and existing project dependencies unless an explicit requirement justifies a change. Keep interfaces at real substitution boundaries and do not add one for every concrete type.

## 7. OCR pipeline and evaluation model

Potential workflow stages are document preparation, model inference, output normalization, evaluation, aggregation, and report generation. These names describe responsibilities, not a requirement for six job types. M4 should use only the boundaries needed for one image and two independent engine executions.

### Evaluation rules

- Use manually verified reference text for the first benchmark.
- Begin with deterministic character error rate (CER) and word error rate (WER), plus measured inference latency.
- Keep raw model output separate from normalized output and computed metrics.
- Make metric definitions and normalization choices explicit before comparing results.
- Do not invent a universal score or treat a single image as evidence of general superiority.
- Keep LLM judging and consensus references deferred; if later considered, label their uncertainty and keep them separate from ground truth.
- As scope expands, record input identity/checksum, model/version/config, preprocessing, annotations, environment, and evaluation method when available.

## 8. Reliability, security, and operational best practices

### Reliability

Use context.Context for cancellation and deadlines across HTTP calls, database operations, and model calls.

Use timeouts for every network call; do not rely on a global timeout alone.

Classify errors into retryable and permanent categories. Examples: transient network failure/429/selected 5xx may retry; malformed input/unsupported content usually should not.

Use exponential backoff with jitter, maximum attempts, and maximum elapsed retry time.

Use database transactions for claiming jobs and committing related state changes.

Implement leases and safe lease renewal before supporting multiple worker processes.

Handle SIGINT/SIGTERM with graceful shutdown: stop accepting new work, cancel or finish in-flight work within a deadline, and leave recoverable state.

Test crash windows deliberately: after claim, after external work, before result commit, and after result commit but before acknowledgement.

### Security and privacy

Keep secrets in environment variables or a local secret manager; provide an example env file containing placeholders only.

Do not log API keys, authorization headers, full sensitive prompts, or private source content by default.

Treat user-provided documents and model outputs as untrusted data. Validate file type and size, avoid unsafe paths or shell interpolation, and keep credentials and sensitive content out of logs. Add API request limits and secret handling if external engines are selected. Define retention/deletion behavior if stored documents or outputs contain sensitive information.

### Observability

Use structured logs with run_id, job_id, job_type, attempt, duration, and error category.

Expose counts for queued/running/succeeded/failed jobs, retry count, queue wait, execution duration, inference failures, and model usage/cost if available.

Separate user-facing error messages from detailed internal diagnostics.

Record enough history to debug failures without storing unnecessary personal data.

A job should be inspectable after completion, not only while running.

## 9. Testing and quality strategy

### Testing layers

- Unit tests: job lifecycle, retry rules, deterministic text normalization, CER/WER, and configuration validation.
- Integration tests: PostgreSQL transactions, claims, leases, recovery, and persisted benchmark records.
- Adapter contract tests: selected OCR integrations conform to the agreed request/output behavior.
- End-to-end M4 case: one fixed image and verified reference, two independent inference jobs, persisted outputs/metrics/report, retrieval, and a one-engine failure case.
- Fault tests: inference failure and evaluation/report failure remain distinguishable; one model failure does not erase the other output.

Use deterministic fixtures. Run the race detector for concurrency changes. A passing test demonstrates its specific behavior, not broad OCR quality.

## 10. Milestones and acceptance gates

### M0 — Repository and learning contract

Acceptance: repository, Go application, learning contract, and baseline workflow documented.

### M1 — Domain model and durable jobs

Acceptance: job lifecycle and persistence survive restart; invalid transitions are rejected and tested.

### M2 — Single-process worker pool

Acceptance: bounded claims/execution, cancellation, attempt tracking, and graceful shutdown have evidence.

### M3 — Retry and crash recovery

Acceptance: bounded retry scheduling, leases, expiry recovery, stale-owner protection, and failure-window tests. Met 2026-11-24; physical OS process kill/restart remains follow-up hardening.

### M4 — Minimal OCR benchmark (current, integration verification)

Build: use one plain-text image, exact verified reference, two independently executed OCR engines, persisted raw outputs, deterministic CER/WER and latency, and a retrievable comparison report. Preserve one engine's result if the other fails; distinguish inference and evaluation failures.

The acceptance gate is an inspectable benchmark run on the selected image with independent results for both engines. The selected paths are local Docling + RapidOCR and the hosted Datalab API. The learner explicitly requested implementation of the discussed flow; code and mocked integration now exist. Verify the live A01 path with a manually checked reference before claiming this gate.

### M5 — Workflow orchestration and reliability (only as needed)

Build: decide fan-out/fan-in, partial success, cancellation, timeout, and retry semantics from the M4 flow.

Acceptance: tested lifecycle behavior matches the agreed partial-failure policy.

### M6 — Documents and datasets

Build: add PDFs, batches, and document-specific evaluation only when representative data is available.

Acceptance: small repeatable dataset run has traceable inputs and per-document results.

### M7 — Heterogeneous execution

Build: support local CPU/GPU and external APIs as justified; add resource limits/backpressure when measured needs require them.

Acceptance: mixed execution respects configured limits and reports available cost/failure data.

### M8 — Analytics and reproducibility

Build: store model/version/config, preprocessing, input/reference identity, evaluation method, environment, and historical comparison context.

Acceptance: prior results can be understood and compared using their recorded context.

### M9 — Optional intelligent routing and hardening

Build: consider routing only after trustworthy benchmark evidence; add operational metrics and load/failure checks where useful.

Acceptance: routing claims use measured evidence and operational limits are documented. This milestone is optional.

Milestones are capability gates, not deadlines. Do not advance because time passed; advance when evidence shows the active acceptance gate is met.

## 11. Recommended repository layout

The repository contains `internal/job`, `internal/worker`, `internal/storage/postgres`, and `internal/ocr`. The OCR package implements intake, selected adapters, deterministic evaluation, and report export; PostgreSQL stores benchmark inputs, terminal outputs, and reports. Keep the job engine independent from OCR types and package dependencies acyclic.

## 12. Go engineering standards

Use idiomatic Go and the standard library as the default. Add dependencies for clear value, not fashion.

Keep functions small enough to understand; name things by domain behavior rather than implementation trivia.

Return errors with useful context. Wrap errors with %w when callers need errors.Is/errors.As; avoid swallowing errors.

Do not panic for normal runtime failures. Reserve panic for unrecoverable programmer invariants, and explain the choice.

Pass context.Context explicitly as the first parameter for operations that can block or be canceled; do not store request contexts in long-lived structs.

Make ownership of goroutines explicit. Every goroutine needs a lifecycle, cancellation path, and testable completion behavior.

Do not share mutable state casually. Prefer ownership, channels for coordination where appropriate, and mutexes for genuinely shared state.

Avoid global mutable variables and init-time hidden work.

Validate configuration once at startup and fail with actionable errors.

Use dependency injection at construction boundaries, not a service locator or an interface for every type.

Keep SQL queries and transaction boundaries understandable. Test concurrency behavior against the real database.

Run gofmt; use go vet ./...; run go test ./...; use go test -race ./... when applicable.

Document exported APIs and non-obvious invariants. Comments should explain why, not restate the code.

## 13. How the AI tutor should teach

| Teaching contractThe learner wants to understand and own the implementation. Optimize for durable understanding and productive difficulty—not for producing the maximum amount of code in one answer. |
| --- |


### Default teaching loop

State the current milestone, the specific outcome, and why it matters to NetForge.

Explain the underlying concept with a small example, including the mental model and trade-offs.

Connect the concept to the code that will use it; identify prerequisites the learner may be missing.

Break the task into a small implementation step that can be completed and tested in one sitting.

Ask the learner to predict behavior, sketch an API, or attempt the key logic before revealing the whole solution when appropriate.

Give graduated hints: conceptual nudge first, pseudocode or a focused snippet second, full solution only if requested or after a genuine attempt.

Review the learner's implementation for correctness, edge cases, readability, concurrency hazards, and tests. Explain each meaningful correction.

Run or specify tests and compare actual behavior against acceptance criteria.

Finish with a concise recap, concepts learned, current state, unresolved questions, and the next smallest task.

### Teaching rules

Never dump a full milestone's implementation at once unless explicitly requested. Prefer vertical slices that compile and have tests.

Do not conceal uncertainty. Verify current library APIs and Go behavior when version-sensitive; inspect go.mod and existing code before recommending changes.

Explain alternatives and why one is chosen. Avoid cargo-cult patterns and unnecessary abstraction.

Teach fundamentals before introducing a library that hides them. For example, explain job claiming and retry semantics before adding a queue framework.

Use realistic failure cases, not only happy-path demos.

When code fails, help the learner diagnose it from evidence (error output, tests, logs) instead of rewriting everything.

Challenge incorrect assumptions respectfully and distinguish requirements from preferences.

Do not claim tests passed unless they were actually run and their results are available.

Ask at most one or two targeted questions when blocked; otherwise make a conservative, reversible assumption and record it.

Maintain continuity by updating the project-state files after meaningful changes.

### What a good teaching answer contains

Goal and acceptance criteria.

Relevant concept and mental model.

Small task or code change.

Tests to write/run and what each proves.

Common mistakes and debugging clues.

Completion check and progress update.

## 14. Definition of done

The behavior matches the stated requirement and acceptance criteria.

Relevant unit, integration, or end-to-end tests exist and pass.

Error paths and resource limits are considered; concurrency changes are race-tested where applicable.

Logs and errors make failures diagnosable without exposing secrets.

Documentation/configuration examples are updated when behavior or setup changes.

The change is small enough to review and explain.

Known limitations and deferred work are recorded.

The learner can explain the design, the key trade-off, and at least one failure mode without relying on the LLM.

## 15. Project memory and continuity files

Keep a small set of repository files as the durable memory shared across LLMs. The repository, not a chat transcript, is the source of truth.

| File | Contents |
| --- | --- |
| README.md | What NetForge is, setup instructions, current capabilities, quick start, and test commands. |
| docs/architecture.md | Current architecture, component boundaries, job lifecycle, persistence model, and important invariants. |
| docs/milestones.md | Milestone checklist, acceptance gates, current milestone, and explicitly deferred scope. |
| docs/progress.md | Append-only or clearly dated log of completed tasks, tests run and outcomes, blockers, and next task. |
| docs/teaching-notes.md | Concepts taught, misconceptions to revisit, explanations that worked, and learner-owned decisions. |
| docs/decisions/NNNN-short-title.md | Architecture Decision Records: context, decision, alternatives, consequences, and date. |
| docs/evaluation.md | OCR evaluation boundary, verified-reference rules, metrics, and observed regressions. |
| .env.example | Names and safe placeholders for required configuration; never real secrets. |


At the end of a work session, the tutor should update progress.md with: date, milestone, changes made, commands/tests actually run and outcomes, decisions, open issues, and the next concrete task. Do not record speculative completion.

## 16. Architecture decisions to defer or make deliberately

Selected M4 paths: local Docling + RapidOCR and hosted Datalab API. Confirm API mode, credentials/cost limits, versions, and repeatability before live calls or adding dependencies.

Job boundaries for normalization, evaluation, aggregation, and report generation: decide only after tracing the minimal M4 flow. Not every stage needs a queued job.

Reference normalization and metric details: agree on what text transformations are allowed before comparing CER/WER; do not silently normalize away meaningful errors.

Document storage and retention: decide based on privacy, reproducibility, and storage needs once input handling is designed.

Queue scaling, separate worker processes, GPU scheduling, APIs/UI, large datasets, and intelligent routing: defer until a measured product need exists.

## 17. Risks and mitigations

| Risk | Why it matters | Mitigation |
| --- | --- | --- |
| Scope creep | The roadmap can become draining before a useful benchmark exists. | Finish only the active milestone's small acceptance gate; defer later work. |
| Unverified reference text | Incorrect ground truth makes metric results misleading. | Manually verify the first reference and retain it with the run. |
| Unfair comparison | Preprocessing, versions, or normalization may differ silently. | Record available context and make comparison rules explicit. |
| Overclaiming | One image cannot establish general model superiority. | Label M4 as a workflow check and state its sample scope. |
| Partial model failure | One unavailable engine could hide a useful result from the other. | Preserve independent outputs and represent each engine outcome. |
| Fragile job execution | Crashes can lose work or duplicate side effects. | Reuse durable state, leases, retries, idempotency, and crash-window tests. |
| Premature distributed complexity | Infrastructure can consume effort without improving the benchmark. | Modular monolith first; add complexity only for a concrete need. |
| Sensitive document data | Inputs or outputs may contain private information. | Avoid logging content or credentials; decide retention when storage is designed. |

## 18. Current work sequence (not a deadline)

1. A01 is selected; its candidate reference still needs visual verification.
2. The selected paths are local Docling + RapidOCR and hosted Datalab Convert.
3. Review the implemented worker-to-toolkit flow and correct the lifecycle gaps recorded in `docs/progress.md`.
4. Apply migration 00006 to the intended database and run a live two-provider benchmark once API access is available.

Stop at M4 acceptance. PDFs, datasets, GPU scheduling, hosted-provider breadth, analytics, routing, and frontend work are later options, not hidden prerequisites. If the learner is new to a concept, split the task further. Progress is measured by understanding and verified behavior, not by speed.

## 19. CLI direction

The CLI exposes job inspection, a worker demo, `ocr-intake`, `ocr-benchmark`, `ocr-resume`, and `ocr-report`. These commands serve the agreed one-image workflow; avoid broad CLI features before evidence requires them.

## 20. First session prompt for a new LLM tutor

| Copyable tutor promptYou are my technical mentor and pair programmer for NetForge. Read this project guide and inspect the actual repository before proposing changes. NetForge is a distributed OCR benchmarking and document intelligence platform built on a durable, observable job engine. The current M4 scope is one plain-text image, verified reference, two independent OCR executions, deterministic metrics, and a retrievable report. Teach me to build it incrementally in Go, keeping the active work small because the project can become draining. Do not dump a whole system or skip the reasoning. First report: (1) what exists in the repository, (2) the current milestone and evidence for that assessment, (3) the most important gap, (4) one small next task with acceptance criteria, (5) the concept I need to understand, and (6) tests/commands that will prove completion. Use graduated hints and ask me to reason or attempt the key part before giving a complete implementation when appropriate. Prefer standard-library Go and simple architecture; justify dependencies and complexity. Treat persisted state, bounded concurrency, cancellation, retry semantics, idempotency, security, and testing as first-class concerns. Do not claim anything was run unless you ran it and saw the result. After meaningful work, update docs/agent-memory.md, docs/progress.md, docs/next-session.md, and relevant milestone/architecture notes. Keep this guide authoritative unless we explicitly revise it. |
| --- |


## Appendix A — Review checklist for every pull request/change

Does this change directly support a product requirement or milestone?

Is the behavior small, explicit, and explainable?

Are errors, timeouts, cancellation, and resource limits handled?

Can the operation be retried safely? If not, what protects side effects?

Are database state transitions transactional and concurrency-safe?

Are there tests for the happy path and the most relevant failure path?

Do logs identify the run/job without leaking secrets?

Is the new dependency necessary?

Did docs/progress/decisions need updating?

Can the learner explain why this design was chosen?

## Appendix B — Glossary

Job — A single bounded unit of work with persisted state.

Run — A user-requested benchmark operation grouping related jobs and results.

Worker — A component that claims and executes jobs.

Lease — Time-bounded ownership of a claimed job; expiration enables recovery.

Idempotency — Repeating an operation does not create an unintended additional effect.

Fan-out/fan-in — Run independent subtasks concurrently, then combine their results.

Backoff with jitter — Increasing retry delays with randomness to avoid synchronized retry spikes.

Provenance — Information about where evidence came from and how it was retrieved/processed.

ADR — Architecture Decision Record: a short record of a consequential design choice.

Acceptance gate — Observable evidence required before considering a milestone complete.
