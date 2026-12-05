# NetForge — Pick up here

**Last updated:** 2026-12-05. Read `agent-memory.md` first, then this handoff and the active milestone docs.

**Immediate user goal:** Push a credible job-application demo. The fresh-clone demo path, synthetic fixture, batch submission recovery fix, tracked binary cleanup, and live one-image run are complete. `docs/demo-run.md` gives the bounded evidence. The user plans to commit and push the uncommitted tree; inspect the final diff and avoid implying that one fixture establishes OCR provider superiority.

**Demo changes completed 2026-12-05:** README now contains the fresh-clone path and synthetic receipt. Batch resume reserves and reuses a run ID across the submission/manifest crash window. The tracked binary was removed from Git's index but remains in the local filesystem. A full serial suite including PostgreSQL integration passed against a disposable migrated database, which was dropped; the post-change race suite (without DB), build, vet, diff check, and sample intake passed. Sourcing `.env` made Docling and Datalab available, and a live synthetic batch completed all three jobs on attempt 1 with a PASS ledger. `docs/demo-run.md` captures the bounded evidence. Next small task: review the diff, commit, and push the working tree; no remote push was made here.

## Current direction

On 2026-11-28, the learner clarified that the durable job processing engine is the product. OCR benchmarking is one example of using it; benchmark quality and model selection are outside the engine's completion criteria. One more small integration, in OCR or another domain, is optional to showcase reuse. Then write engineering blogs and move on. Do not treat M5–M9, a generic plugin platform, broad security hardening, or a company OCR pilot as required NetForge work.

NetForge is a configurable benchmark runner built on its durable Go job engine. OCR is the first workload. The learner explicitly requested implementation of the full discussed first path: one folder input, two engine toolkits, PostgreSQL retention, terminal delivery, and a deterministic comparison.

## Current milestone: M4 plus mixed-format batch command

`ocr-benchmark <input-folder> <image-filename> <reference-file> <output-folder>` validates one PNG and a user supplied reference. `ocr-batch <input-folder> <combined-report.json|md>` scans the top-level folder for PNG/JPEG/PDF/DOC/DOCX/PPT/PPTX/TXT, excludes reference sidecars, and creates one durable run per supported file. It searches exact-stem/case-prefix references in `OCR_REFERENCES_DIR` (default `testdata/ocr-references`); missing references skip scoring while inference continues. Referenced runs include a third `ocr/reference-ground-truth` job that workers execute and persist. Batch always writes a JSON and readable Markdown report with metadata, reference-worker status/text, provider statuses, scores, errors, hashes, and full extracted text. Datalab embedded HTML is converted to Markdown; `datalab-convert.md` stores normalized provider content while `.raw` retains the JSON envelope. TXT is processed by Docling only because a live Datalab response rejected plain text with HTTP 400. The result-capable worker path retains raw output with a COMPLETED attempt in one transaction. FAILED jobs retain a reason. Intermediate attempts are not exported. `ocr-resume` retries eligible work or republishes terminal output after a folder-write failure; `ocr-report` retrieves the persisted report.

Migrations 00006–00008 are needed after 00005. Migration 00007 records worker identity; 00008 freezes the source reference hash and review sidecar. Migration 00008 has been applied to the configured local `netforge` database. Reference sidecars must be hash matched and confirm both transcription and full page coverage before scores are emitted. A05 page 1 has a Codex second-pass visual review record; owner approval remains separate. Other references need review sidecars before CER/WER scoring.

Earlier implementation is verified by unit tests, Datalab HTTP tests, and PostgreSQL integration; serial Go and race suites passed against a disposable database. The latest crash work makes cancellation retryable and records a stable worker ID, queue wait, heartbeat, lease expiry, each attempt outcome, and failure reason in OCR reports. The crash lab captures actual signal/outage events. SIGKILL recovery, SIGTERM recovery, and a PostgreSQL container outage each completed on a fresh attempt with the real providers. The connection-loss integration test closed the application DB pool during a live handler and at outcome persistence, waited for real lease expiry, and verified retry/recovery. See recent crash reports and `progress.md`. Primary-database migration remains unverified.

Latest verification (2026-11-28): Real A05 page-one run 1795875084675356655 completed in one attempt per job against the configured local DB and Datalab. Docling CER/WER 14.74%/18.37%; Datalab 13.78%/14.29%, page count 1; parent run state COMPLETED. The review hash matches the corrected reference. Focused reference-review, Postgres output/connection-closure/crash-window tests passed on a disposable database migrated through 00008; build and diff checks passed. Migration 00008 was applied to local `netforge`; no other production/shared database was involved.

## Next small task

For the user's new learning and writing goal, use `code-review-blog-plan.md`. Start with the job/attempt/state model and let the learner sketch a single `WAITING` job's possible outcomes while marking what these files do not prove; review their explanation, then follow the same job into PostgreSQL claims and workers. Collect claim/evidence/limit notes for blogs as each slice is understood. This supersedes feature-first closeout as the immediate next task.

First agree on an engine-focused closeout checklist: demonstrate durable acceptance, bounded execution, retry/recovery, terminal result retention, and inspection through the existing OCR consumer. Decide whether one additional bounded integration materially improves the evidence of reuse; an independent domain would prove more than a third OCR provider if it can use the same engine without a broad refactor. Fix only defects that block this demonstration. The corrected A05 live rerun matters only for an OCR accuracy claim, not engine completion. Finish with a reproducible demo, documented limitations, and blog drafts.

The 2026-11-27 manager-facing review and pitch are in `manager-ocr-pitch.md`. Its company pilot and wider product ideas are optional and outside NetForge closeout. The report-persistence defect is the candidate closeout slice; discuss it with the learner before any Go implementation.

Review `output-a05-reference-review/1795875084675356655/report.json` and `.md` as the corrected live A05 evidence. Other references require a sibling `.review.json` before scores are available. Persist-before-export, per-provider resume prerequisites, and parent run-state reconciliation are implemented. Remaining limits: PDF page-count bounds and local converter sandbox/resource limits are not implemented; company data remains prohibited by `docs/ocr-data-policy.md` until retention, deletion, encryption, backup, and access controls are implemented and approved. Datalab's signed-result host allowlist is `DATALAB_RESULT_HOSTS`; set exact provider result hostnames before using signed-URL response mode.

## Existing foundation

- M0–M1: Go job domain, memory/PostgreSQL repositories, migrations, and persistence.
- M2: bounded workers, claims, cancellation/deadlines, attempt tracking, graceful shutdown, CLI inspection.
- M3: persisted retry scheduling, leases/renewal, expiry recovery, stale-owner protection; acceptance met 2026-11-24.
- M4: `internal/ocr`, `internal/storage/postgres/ocr_repository.go`, migration 00006, result-capable worker path, and OCR CLI commands.

## Teaching and evidence contract

Learner owns implementation. Do not write Go implementation files unless explicitly asked; the explicit full-implementation request applied to this OCR path. Explain unfamiliar technical terms immediately in learner-facing replies. Keep future scope small. Report only verification actually run and preserve existing user changes. Update `agent-memory.md`, `progress.md`, and this handoff after meaningful progress.
