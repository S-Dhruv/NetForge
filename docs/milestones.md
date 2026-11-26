# NetForge — Milestones & Acceptance Gates

Source of truth: `docs/SPECIFICATION.md` (Section 10). Milestones are capability gates, not deadlines. Advance only when the acceptance gate is backed by observable evidence.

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

### M4 — Minimal OCR Benchmark (current; design only)
**Goal:** One plain-text image, two OCR engines, manually verified reference text, independent inference jobs, persisted outputs, deterministic CER/WER and latency measurements, and a retrievable comparison report.
- [ ] Agree on one representative image and its exact reference text.
- [ ] Discuss integration requirements before selecting the two engines; no engine has been selected.
- [ ] Submit one benchmark request through the existing job engine and run both engines independently.
- [ ] Persist each raw output and enough evaluation context to reproduce the comparison.
- [ ] Calculate and persist character error rate (CER), word error rate (WER), and inference latency.
- [ ] Retrieve the comparison report; show one engine's failure without discarding the other result and distinguish inference failure from evaluation failure.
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
