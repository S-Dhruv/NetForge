# NetForge — Pick up here

**Last updated:** 2026-11-26. M3 accepted; product direction reset to OCR benchmarking. Read `agent-memory.md` first, then this handoff and the active milestone docs.

## Current direction

NetForge is pivoting to a distributed OCR benchmarking and document intelligence platform. Its existing durable Go job engine stays as the domain-agnostic foundation. There are currently no OCR model adapters, preparation/evaluation pipeline, or benchmark report packages in the repository.

The user explicitly wants to keep the work from becoming draining or stretching beyond need. Keep each slice small, stop at the active acceptance gate, and do not pull later roadmap items into M4.

## Current milestone: M4, design only

The first benchmark is one plain-text image with manually verified reference text, two OCR engines run as independent jobs, persisted raw outputs, deterministic CER/WER and latency, and a retrievable comparison report. One model failure must not erase the other result; inference failure and evaluation failure must be distinguishable. One image is a workflow check, not a broad claim about model quality.

No implementation, package, dependency, or engine choice has been made for OCR. Before selecting engines, discuss integration requirements (for example local versus hosted execution, hardware, cost, credentials, and reproducibility). Do not choose models or browse for them until that discussion is requested.

## Sample selected

The user selected `/home/dhruv/Desktop/OCR_Manual_Test_Pack/inputs/A01_clean_native.png`
and supplied exact visible reference text in chat. The image is a clear,
single-page printed Field Operations Report with exact-match cases including
`WO-0047-A`, `$18,750.40`, `-0.075%`, and a visible URL. The image was visually
inspected. It is a PNG, so the hyperlink target behind “Open the case register”
is not available in the pixels and should not be treated as OCR reference text.

## Next small task

Discuss integration requirements (local or hosted execution, available hardware,
cost, credentials, and reproducibility) before choosing engines. No schema or
code is needed yet.

## Existing foundation

- M0–M1: Go job domain, memory/PostgreSQL repositories, migrations, and persistence.
- M2: bounded worker pool, atomic claims, cancellation/deadlines, attempt tracking, graceful shutdown, and CLI inspection.
- M3: persisted retry scheduling, attempt history, leases/renewal, expiry recovery, and stale-owner protection.
- M3 acceptance met 2026-11-24 based on full Go/race suites and PostgreSQL integration against disposable `netforge_m3_test`. Crash-window tests forced lease expiry/recovery; they did not kill/restart an OS process.
- Relevant source packages: `internal/job`, `internal/worker`, `internal/storage/postgres`.

## Teaching and evidence contract

Learner owns implementation. Do not write Go implementation files unless explicitly asked. Start by explaining the goal, constraints, concept, and one small task; no prescribed schema or milestone-sized code. Explain unfamiliar technical terms in brackets in learner-facing replies. Keep concurrency, scheduling, transactions, retries, and cancellation learner-owned unless full code is explicitly requested. Never report unrun tests as passed.

After meaningful progress, update `agent-memory.md`, `progress.md`, and this handoff. Update milestones only when acceptance evidence changes. Keep secrets out of project memory.
