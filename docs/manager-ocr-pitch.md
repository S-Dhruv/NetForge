# OCR model selection: manager briefing and improvement plan

Prepared 27 November 2026 from the current NetForge tree and saved benchmark reports. This is a decision proposal, not a production readiness claim.

**Scope correction, 28 November 2026:** NetForge's intended finished product is the durable job processing engine. OCR benchmarking is one example consumer; choosing or ranking OCR models is outside the engine's completion criteria. The broader provider, analytics, company-document pilot, and routing ideas below are optional follow-on work. A company-specific OCR choice requires separate representative data.

## One minute pitch

> You asked me to find an OCR model suited to our documents. I built a repeatable comparison workflow rather than choosing from a vendor demo. NetForge sends each accepted file to a local Docling + RapidOCR path and, where supported, Datalab Convert; it saves the input, raw outputs, job history and a comparison against a supplied reference. A 16-item mixed-format trial completed 31 OCR jobs and 16 reference jobs, with Datalab intentionally skipped for one plain-text file. Real process and database interruption exercises recovered work through leases and retries. The comparison revealed an important quality-control issue: one incomplete reference inflated both providers' error rates. I corrected the reference and can reproduce the recalculation from saved outputs, but I will not declare a winner from this small, related test set. The finished NetForge project demonstrates a dependable way to run and inspect OCR comparisons. Selecting a model for company use would need a separate evaluation on representative company documents.

## What the evidence supports

- The clean full-folder run in `output-4.json` processed 16 inputs: 16 Docling completions, 15 Datalab completions, one explicit Datalab plain-text skip, 16 completed reference jobs, and no provider or evaluation failures. These are **workflow** results, not OCR accuracy acceptance.
- The saved `output-5.json` report scored 31 outputs. Its original mean CER/WER figures are affected by a partial A05 page-one reference. `output-5.md` shows an explicitly offline re-score after correcting that one reference: mean CER 19.62% (Docling, 16 outputs) and 19.86% (Datalab, 15); mean WER 28.72% and 20.50%. The original run's provider outputs and reference job were not rerun. Related PDF/image/page variants mean these are descriptive, correlated observations, not independent evidence of overall superiority.
- SIGKILL, SIGTERM, PostgreSQL outage, retry exhaustion and resume were exercised in saved crash-lab reports. They support recovery for those scenarios. They do not establish production availability, provider exactly-once billing, or behavior under sustained concurrent load.

## Decision criteria to agree with the manager

1. Name the target document classes, languages, image quality, expected volume, and required output (plain text, key fields, tables, reading order, page provenance).
2. Set pass thresholds by use case: critical-field exact match and table-cell accuracy first, then CER/WER, p50/p95 latency, failure rate, manual correction time and total cost per document. CER/WER are edit-distance proxies and can hide business-critical number errors or broken table structure.
3. Build a small, permissioned, representative holdout [documents not used to tune the workflow] with human-checked references and an explicit split by document class. Review references independently; version input, reference, scoring rule, provider configuration and result together.
4. Compare providers on the **same eligible items**, report skips/failures in the denominator, and show per-class results and uncertainty [how much the result may vary with a different sample]. A primary provider plus a defined fallback may beat one universal winner.
5. Obtain privacy and procurement approval before sending real company documents to a hosted provider. Record data retention, processing location, subcontractors, deletion, and contract terms from the vendor's current agreement; this repository does not establish them.

## Optional improvement backlog for a later product or company pilot

### Before a company-document pilot

- **Reference quality gate.** Require a second review of transcription and page coverage, freeze the reference hash used by a run, and flag suspicious length or page-count differences before aggregate scoring. Rerun A05 with the corrected reference. The reference-worker status proves processing, not correctness.
- **Persist results before export.** `Publish` creates the output directory and writes artifacts before saving the terminal JSON report. A disk or permission error can therefore prevent DB report persistence even though jobs finished. Build the report from stored terminal jobs, commit it first, then export files; allow idempotent re-export [safe repetition without changing the result].
- **Fix lifecycle semantics.** Run rows remain `WAITING`; derive or persist terminal run state. Resume should inspect unfinished jobs and require only their providers. Keep cancellation and expired lease recovery tests focused on the exact outcome transitions.
- **Define sensitive-data policy.** The DB holds complete source bytes, OCR outputs and reference text; combined Markdown and JSON hold extracted content. Set access, encryption/backup, retention, deletion and export rules before using company material. The development Compose file exposes PostgreSQL on host port 5432 with a fixed password; restrict it to loopback and replace the credential before a shared deployment.
- **Harden document intake.** Mixed-format files are selected mainly by extension; only PNG/JPEG are decoded. Check actual file type, reject malformed/hostile Office/PDF containers, bound decompressed size/pages/runtime, and run local converters with limited privileges and network access. Keep filename/path handling and output locations under review.
- **Harden hosted URL handling.** The polling URL checks HTTPS and the configured host, while the signed result URL accepts any HTTPS host; the standard HTTP client may follow redirects. Restrict redirect targets, validate approved result hosts, bound response size and redirect count, and avoid sending the API key across origins. Treat these as network boundary controls, especially if the provider response is compromised.

### After the pilot criteria are fixed

- **Make provider selection data-driven at submission.** Keep the small `Engine` boundary, but record chosen provider IDs, supported formats, mode, timeouts and version in each run. Create jobs from that recorded plan rather than a fixed two-name list. Capability checks should explain a skip before dispatch. Avoid a dynamic code-loading plugin system; an in-process adapter registration and explicit configuration are enough for the next provider.
- **Handle external side effects.** A worker can be killed after sending a hosted request and before saving its result, causing a retry that submits again. If the provider supports idempotency keys or request lookup, persist and reuse a provider request ID; otherwise account for duplicate calls and cost. Add rate and spend caps, `Retry-After` handling for 429s, and a clear transient/permanent error map.
- **Strengthen reproducibility and operations.** Capture exact Docling/RapidOCR package and model versions, Datalab API/model version if exposed, source/ref hashes, normalization version, processing parameters, and timestamps. Add per-provider success, retries, queue wait, p95 latency, cost and storage metrics; run concurrent and large-document tests only after workload targets are known.

## Revised finish line

Keep the working OCR consumer and CLI. Finish with a reproducible setup, an execution and recovery demonstration, retrievable results, and documentation that states what was actually tested and what remains limited. A clean OCR accuracy comparison is not required to finish the engine. Add one more bounded integration only if it demonstrates meaningful engine reuse without expanding the core. Then freeze the project and write the engineering blog. The wider backlog above can inform a future project or a company pilot.

## Earlier pilot proposal (outside NetForge scope)

Keep the modular Go application and PostgreSQL. The smallest next engineering slice is to make terminal report persistence independent of filesystem export, with a test that makes export fail after OCR jobs finish and verifies the saved DB report can later be exported. In parallel, the manager can supply 20–30 representative, approved documents across the main document classes and identify the critical fields/table outcomes that matter. The sample count is a pilot planning target, not a statistical guarantee.

## Sources used for recommendations

- [NIST AI RMF: measuring with documented test sets and metrics](https://airc.nist.gov/airmf-resources/playbook/measure/)
- [NIST AI RMF: realistic, representative accuracy testing](https://airc.nist.gov/airmf-resources/airmf/3-sec-characteristics/)
- [OWASP file upload guidance](https://cheatsheetseries.owasp.org/cheatsheets/File_Upload_Cheat_Sheet.html)
- [OWASP SSRF prevention guidance](https://cheatsheetseries.owasp.org/cheatsheets/Server_Side_Request_Forgery_Prevention_Cheat_Sheet.html)
- [OWASP secrets management guidance](https://cheatsheetseries.owasp.org/cheatsheets/Secrets_Management_Cheat_Sheet.html)
- [Docling supported formats](https://docling.ai/formats/)
- [Datalab's current API polling example](https://www.datalab.to/blog/faster-api-responses)
