# NetForge — Milestones & Acceptance Gates

Source of truth: `docs/SPECIFICATION.md` (Section 10). Milestones are capability gates, not deadlines. Advance only when the acceptance gate is backed by observable evidence.

**Closeout scope, clarified 2026-11-28:** Finish the durable job engine; use OCR benchmarking to demonstrate it. OCR benchmark quality and model selection are not engine acceptance gates. One small additional integration is optional evidence of reuse. Document observed reliability and limitations, then publish engineering blogs. M5–M9 below are historical optional ideas, not prerequisites for declaring this project finished.

### M0 — Repository and Learning Contract
- [x] Repository, Go module, learning contract, and baseline tests.
- **Acceptance Gate: Met.**

### M1 — Domain Model and Durable Jobs
- [x] Job/Run state, repository contract, memory and PostgreSQL storage, migrations, restart persistence.
- **Acceptance Gate: Met (2026-10-25).**

### M2 — Single-Process Worker Pool
- [x] Bounded workers, atomic claims, cancellation/deadlines, attempt tracking, graceful shutdown, inspection CLI.
- **Acceptance Gate: Met (2026-11-16, user-reported full tests and shutdown behavior).**

### M3 — Retry and Crash Recovery
- [x] Bounded backoff, leases/renewal, attempt history, expired-attempt recovery, stale-owner rejection, crash-window simulations.
- **Acceptance Gate: Met (2026-11-24).** Full Go and race suites and PostgreSQL integration passed against disposable `netforge_m3_test`. Simulated expiry windows passed; physical process kill/restart remains optional hardening.

### M4 — Minimal OCR Benchmark (current, implementation verified with fake engines)
**Goal:** One plain-text image, two OCR engines with separate toolkits behind a shared input/output boundary, manually verified reference text, independent inference jobs, persisted outputs, deterministic CER/WER and latency measurements, and a retrievable comparison report.
- [x] Select one representative image (`A01_clean_native.png`) and supply candidate visible text. Manual reference verification remains open.
- [x] Select the two comparison paths: local Docling and hosted Datalab API.
- [x] Pin the local path to the user's existing Docling + RapidOCR baseline.
- [x] Scan a folder once and validate a named PNG before job creation. A01 and rejection cases were checked through the CLI.
- [x] Agree on terminal output delivery and PostgreSQL retention.
- [x] Implement separate Docling + RapidOCR and Datalab Convert toolkits; Datalab mode is configurable and recorded. Local A01 conversion and mocked Datalab requests passed.
- [x] Connect both jobs to the existing worker, persist successful raw outputs atomically with terminal outcomes, and export only terminal results.
- [x] Persist accepted PNG bytes, input/reference hashes and text, selected Datalab mode, per-engine output/failure, and a retrievable report.
- [x] Calculate deterministic CER/WER and last-attempt latency; mocked partial-failure integration passed.
- [ ] Run the full benchmark on A01 with a manually verified reference and live Datalab API access. Confirm provider response shape and result quality.
- [ ] Verify restart recovery with an actual process interruption and output-folder delivery retry, if required for the M4 acceptance gate.
- **Acceptance Gate:** The one-image benchmark completes end to end, report retrieval works, and the two results remain independently inspectable even if one inference fails. No broad accuracy claim from this single image.

### M5 — Workflow Orchestration and Reliability (only as M4 requires)
- [ ] Decide fan-out/fan-in and partial-success semantics from the M4 flow.
- [ ] Add dependency handling, cancellation, timeouts, and retry rules only for demonstrated needs.
- **Acceptance Gate:** The benchmark's lifecycle and partial failures are represented correctly under tested failure cases.

### M6 — Documents and Datasets
- [ ] Add PDFs and dataset batches, plus appropriate extraction baselines and document categories.
- [ ] Extend evaluation to tables/structured outputs only when an agreed dataset supports it.
- **Acceptance Gate:** A small repeatable dataset run has traceable inputs and per-document results.

### M7 — Heterogeneous Model Execution
- [ ] Support local CPU/GPU and external APIs only after integration needs are understood.
- [ ] Add capability/resource-aware limits and backpressure when measured needs justify them.
- **Acceptance Gate:** Mixed execution respects configured resource and request limits and reports failures/cost where available.

### M8 — Analytics and Reproducibility
- [ ] Persist model/version/config, input identity, preprocessing, annotations, evaluation method, outputs, and environment details as available.
- [ ] Add historical comparisons and category-aware analysis.
- **Acceptance Gate:** A prior result can be inspected and compared with a later run using its recorded context.

### M9 — Optional Routing and Operational Hardening
- [ ] Consider intelligent routing only after sufficient trustworthy benchmark evidence exists.
- [ ] Add metrics, load/failure tests, and operational polish where justified.
- **Acceptance Gate:** Any routing claim is supported by measured evidence; operational limits are documented. This milestone is optional, not a prerequisite to M4.
