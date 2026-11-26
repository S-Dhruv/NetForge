DROP INDEX IF EXISTS idx_job_attempts_unfinished_lease;
ALTER TABLE jobs DROP COLUMN IF EXISTS consecutive_abandoned_attempts;
ALTER TABLE job_attempts DROP COLUMN IF EXISTS recovered_at;
ALTER TABLE job_attempts DROP COLUMN IF EXISTS last_heartbeat_at;
ALTER TABLE job_attempts DROP COLUMN IF EXISTS lease_expires_at;
