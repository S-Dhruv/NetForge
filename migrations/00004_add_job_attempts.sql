-- Apply after 00003_add_retry_at.sql. Keep already-applied migrations unchanged.
CREATE TABLE IF NOT EXISTS job_attempts (
    id BIGSERIAL PRIMARY KEY,
    job_id BIGINT NOT NULL REFERENCES jobs(id) ON DELETE CASCADE,
    attempt_number BIGINT NOT NULL CHECK (attempt_number > 0),
    started_at TIMESTAMPTZ NOT NULL,
    ended_at TIMESTAMPTZ,
    outcome VARCHAR(50) NOT NULL,
    duration BIGINT,
    error_category VARCHAR(50) NOT NULL DEFAULT 'NoError',
    failure_reason TEXT NOT NULL DEFAULT 'None',
    UNIQUE (job_id, attempt_number)
);

CREATE INDEX IF NOT EXISTS idx_job_attempts_job_id_attempt_number
    ON job_attempts(job_id, attempt_number);
