-- Apply after 00002_update_to_db.sql. Keep already-applied migrations unchanged.
ALTER TABLE jobs
    ADD COLUMN IF NOT EXISTS retry_at TIMESTAMPTZ;
