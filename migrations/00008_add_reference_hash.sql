-- Freeze exact reference bytes and the hash-bound second-review record per run.
ALTER TABLE ocr_benchmarks
    ADD COLUMN IF NOT EXISTS reference_sha256 TEXT NOT NULL DEFAULT '';

ALTER TABLE ocr_benchmarks
    ADD COLUMN IF NOT EXISTS reference_review_json JSONB;
