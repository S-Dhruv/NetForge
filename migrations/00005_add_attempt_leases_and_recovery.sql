-- Apply after 00004_add_job_attempts.sql. Keep applied migrations unchanged.
ALTER TABLE job_attempts
    ADD COLUMN IF NOT EXISTS lease_expires_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP;

ALTER TABLE job_attempts
    ADD COLUMN IF NOT EXISTS last_heartbeat_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP;

ALTER TABLE job_attempts
    ADD COLUMN IF NOT EXISTS recovered_at TIMESTAMPTZ;

ALTER TABLE jobs
    ADD COLUMN IF NOT EXISTS consecutive_abandoned_attempts BIGINT NOT NULL DEFAULT 0;

CREATE INDEX IF NOT EXISTS idx_job_attempts_unfinished_lease
    ON job_attempts(lease_expires_at)
    WHERE outcome = 'IN_PROGRESS';
