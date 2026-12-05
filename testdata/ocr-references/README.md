# NetForge OCR references

These text references are benchmark inputs and are processed by a durable
`ocr/reference-ground-truth` job in the same NetForge run as Docling and Datalab.
The worker converts embedded HTML to Markdown, validates that visible expected
text remains, and persists its completion/output in PostgreSQL. OCR scoring uses
the completed reference-job output.

The source material is copied into `testdata/reference-sources/`:

- `manual-pack/EXPECTED_CONTENT.json` is the authoritative structured expected
  content for cases A01–A08; `TEST_MATRIX.csv`, `TECHNICAL_VALIDATION.json`, and
  `FILE_HASHES.json` describe the cases and original input evidence.
- `OCR.md` and `pyxis/OCR_latest_2026-11-21.md` contain prior provider outputs
  and observations. Those are provenance/comparison material, not ground truth.
- A01's visible-text reference comes from the manual pack's `inputs/A01-reference.md`.
  A02–A08 references are curated from the structured expected-content source.
  Hidden link targets and document metadata are intentionally not scored as OCR
  text; the expected-content JSON still records them for capability context.

Batch matching prefers a sidecar in the scanned input folder, then checks this
reference directory. It tries the exact input stem before the case prefix (the
part before `_`). Override the directory with `OCR_REFERENCES_DIR`.

A05 has more specific references for the two rendered page images, plus one
combined reference for the full mixed PDF. A08 reuses A01's original visual text
because the pack defines it as a degraded rendition of A01.
# Reference review sidecars

Every scored reference requires a sibling `<reference-file>.review.json` file.
The record must bind to the exact source bytes with `reference_sha256`, include
`reviewed_by` and RFC3339 `reviewed_at`, set `source_pages` and
`pages_reviewed` to the same positive count, and set both
`transcription_confirmed` and `page_coverage_confirmed` to `true`. A changed
reference hash invalidates the review. Without a valid sidecar, NetForge still
runs OCR/reference jobs but withholds CER/WER and reports `REVIEW`.

`A05_page1-reference.md.review.json` records the second visual pass for the
corrected page-one reference. The review markdown documents the text/page
coverage and its limitation; the record is a coding-agent second pass, not
independent data-owner approval.
