-- Apply after 00006_add_job_outputs.sql. Keep applied migrations unchanged.
ALTER TABLE job_attempts
    ADD COLUMN IF NOT EXISTS worker_id TEXT NOT NULL DEFAULT '';
