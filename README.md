# NetForge

NetForge is a distributed OCR benchmarking and document intelligence project. Its existing Go job engine provides durable, bounded execution; the product direction is to use that foundation to compare OCR outputs against verified references.

## Current scope

M0–M3 established the job engine: durable jobs, bounded workers, retry scheduling, leases, and expired-attempt recovery. M3 acceptance was met on 2026-11-24. PostgreSQL integration and full/race test results are recorded in [`docs/progress.md`](docs/progress.md); simulated lease expiry was tested, while physical process kill/restart remains follow-up hardening.

M4 is in design. The first useful benchmark is deliberately small: one plain-text image, two OCR engines, exact reference text, saved raw outputs, deterministic CER/WER and latency, and a retrievable comparison report. No OCR adapter or evaluation pipeline exists yet, and no engines have been selected.

## Roadmap

- **M4 — Minimal OCR Benchmark:** one image, two independent inference jobs, verified text, metrics, persisted report.
- **M5 — Workflow reliability:** only orchestration behavior needed by the first benchmark.
- **M6 — Documents and datasets:** PDFs, batches, and additional evaluation types.
- **M7 — Heterogeneous execution:** local and external model execution where justified.
- **M8 — Analytics and reproducibility:** historical comparisons and recorded run context.
- **M9 — Optional routing and hardening:** consider routing only after trustworthy benchmark evidence.

The current focus is M4. Later milestones are not part of the immediate task.

## Quick start and verification

Requirements and commands:

```sh
go test -count=1 './...'
go build './...'
```

PostgreSQL integration tests require a disposable database and `DATABASE_URL`; see the test files and [`docs/progress.md`](docs/progress.md). Do not point integration tests at valuable data.

## Project documents

- [`docs/SPECIFICATION.md`](docs/SPECIFICATION.md): product contract, architecture, engineering and teaching rules.
- [`docs/milestones.md`](docs/milestones.md): current scope and acceptance gates.
- [`docs/architecture.md`](docs/architecture.md): target OCR boundary and existing engine.
- [`docs/progress.md`](docs/progress.md): chronological evidence and decisions.
- [`docs/next-session.md`](docs/next-session.md): current handoff and one small next step.
