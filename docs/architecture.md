# NetForge — Architecture Direction

Source of truth: `docs/SPECIFICATION.md` (Sections 5–7). This describes the intended OCR benchmark workload; only the durable job engine is implemented today.

## 1. Product and boundary

NetForge is a distributed OCR benchmarking and document intelligence platform. The existing Go job engine remains the domain-agnostic execution foundation. OCR-specific work belongs in a separate application/domain layer: prepare document, invoke OCR engines, normalize outputs, evaluate against verified references, aggregate results, and persist a report.

```mermaid
flowchart LR
    User[CLI / benchmark request] --> App[Benchmark use case]
    App --> Store[(PostgreSQL: jobs and benchmark records)]
    App --> Jobs[Existing durable job engine]
    Jobs --> W1[Inference job: OCR engine A]
    Jobs --> W2[Inference job: OCR engine B]
    W1 --> Raw[Persist raw OCR outputs]
    W2 --> Raw
    Raw --> Eval[Deterministic evaluation against verified reference]
    Eval --> Report[Persisted comparison report]
    Report --> User
```

For M4, use one plain-text image and two independently executed engines. Keep the two model jobs independent so one inference failure does not erase the other's result. Evaluation and report generation must distinguish inference failure from evaluation failure. The exact engine choices and orchestration semantics remain open until integration requirements are discussed.

## 2. Existing foundation

Implemented Go packages include `internal/job`, `internal/worker`, and `internal/storage/postgres`. They provide job/run state, memory and PostgreSQL repositories, claims, bounded workers, retry scheduling, leases, attempt history, and expired-attempt recovery. M3 acceptance was recorded on 2026-11-24; process kill/restart itself was not tested.

No OCR model adapters, document preparation, evaluation, report storage, or OCR workflow packages exist yet. The diagram is a target boundary, not a claim about current code or a request to create every module now.

## 3. Core invariants

1. Persist accepted work before acknowledging it.
2. Preserve at-least-once execution semantics; make repeated inference/report writes safe where practical.
3. Only the current valid lease owner can commit a job outcome.
4. Keep the core job engine independent of OCR domain concepts.
5. Preserve each engine's raw output and record deterministic evaluation inputs/results.
6. Do not infer broad model superiority from one image; report the sample scope plainly.
7. A failed engine must not silently discard another completed engine's output.

## 4. Design constraints

Start with a modular monolith and PostgreSQL. Keep Go responsible for orchestration and persistence. OCR inference may eventually be a binary, local service, or external API; choose only after discussing requirements. Do not add microservices, Kubernetes, advanced GPU scheduling, large dataset support, LLM scoring, or a sophisticated frontend to M4.
