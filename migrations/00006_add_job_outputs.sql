-- Apply after 00005. Output and terminal outcome are committed together.
CREATE TABLE IF NOT EXISTS job_outputs (
    job_id BIGINT PRIMARY KEY REFERENCES jobs(id) ON DELETE CASCADE,
    attempt_id BIGINT NOT NULL REFERENCES job_attempts(id),
    format TEXT NOT NULL,
    raw BYTEA NOT NULL,
    text_output TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS ocr_benchmarks (
    run_id BIGINT PRIMARY KEY REFERENCES runs(id) ON DELETE CASCADE,
    input_name TEXT NOT NULL,
    input_png BYTEA NOT NULL,
    input_sha256 TEXT NOT NULL,
    reference_text TEXT NOT NULL,
    datalab_mode TEXT NOT NULL,
    report_json JSONB
);
