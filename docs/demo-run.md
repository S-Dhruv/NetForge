# Synthetic OCR demo evidence

On 2026-12-05, the documented `testdata/demo/demo_receipt.png` batch was run against the configured local PostgreSQL service, local Docling + RapidOCR, and the Datalab Convert API. The image and reference contain only generated example data.

- Command: `go run . ocr-batch testdata/demo output-demo/demo.json`
- Durable run ID: `1796463049780629825` (local database only)
- Reference worker: `COMPLETED`, one attempt, hash-matched synthetic-fixture review
- Docling + RapidOCR: `COMPLETED`, one attempt, CER 0.00%, WER 0.00%
- Datalab Convert: `COMPLETED`, one attempt, CER 1.93%, WER 3.45%
- Batch ledger: one `PASS`, zero `REVIEW`, `FAIL`, or `INCOMPLETE`
- `ocr-batch-report` rebuilt the Markdown from saved JSON without provider calls.

CER and WER compare OCR output with this one synthetic reference. They do not rank providers across other documents. The full local JSON/Markdown reports are written under `output-demo/`, which Git ignores; run the commands in the [README](../README.md) to generate fresh evidence. Earlier real crash and database interruption exercises are recorded separately in [progress.md](progress.md).
