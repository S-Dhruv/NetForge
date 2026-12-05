# NetForge — Architecture Direction

Source of truth: `docs/SPECIFICATION.md` (Sections 5–7). This records the implemented first OCR path and the remaining live verification gap.

## 1. Product and boundary

NetForge is a durable, domain-agnostic Go job engine. OCR benchmarking is its first consumer. The engine owns durable execution and terminal result retention; the OCR layer owns provider integration, comparison, and reporting. The first OCR paths are local Docling + RapidOCR and hosted Datalab Convert. One additional bounded integration may be used to demonstrate engine reuse, but the OCR benchmark method and model ranking are outside the engine boundary.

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

The CLI accepts one PNG and its reference, then stores image bytes and two jobs in one transaction. The run scoped claimer lets the existing worker manage attempts, retries, leases, and recovery for those jobs. A successful result is saved in the same transaction as its completed attempt. Terminal outputs are then written to the output folder; a failed write can be retried with `ocr-resume`. Evaluation errors are reported separately from inference failures.

## 2. Existing foundation

Implemented Go packages include `internal/job`, `internal/worker`, and `internal/storage/postgres`. They provide job/run state, memory and PostgreSQL repositories, claims, bounded workers, retry scheduling, leases, attempt history, and expired-attempt recovery. M3 acceptance was recorded on 2026-11-24; process kill/restart itself was not tested.

`internal/ocr` contains the Docling CLI and Datalab HTTP toolkits, intake, deterministic scoring, run execution, and terminal export. `internal/storage/postgres/ocr_repository.go` stores the input, outputs, and report. Docling runs as a local subprocess; Datalab runs as an HTTP client. Mocked provider integration and local Docling A01 conversion passed; a live Datalab benchmark remains unverified.

## 3. Core invariants

1. Persist accepted work before acknowledging it.
2. Preserve at-least-once execution semantics; make repeated inference/report writes safe where practical.
3. Only the current valid lease owner can commit a job outcome.
4. Keep the core job engine independent of benchmark and OCR domain concepts; put engine-specific behavior behind small toolkits.
5. Preserve each engine's raw output and record deterministic evaluation inputs/results.
6. Do not infer broad model superiority from one image; report the sample scope plainly.
7. A failed engine must not silently discard another completed engine's output.

## 4. Design constraints

Start with a modular monolith and PostgreSQL. Keep Go responsible for orchestration and persistence. OCR inference may eventually be a binary, local service, or external API; choose only after discussing requirements. Do not add microservices, Kubernetes, advanced GPU scheduling, large dataset support, LLM scoring, or a sophisticated frontend to M4.
