-- Recordings that somebody deleted, or that expired, and that could not go
-- (#2789): when it was last tried, NULL while nothing failed, and why. The
-- server tries again until they are gone.
ALTER TABLE recordings ADD COLUMN delete_failed_at TIMESTAMPTZ;
ALTER TABLE recordings ADD COLUMN delete_error TEXT NOT NULL DEFAULT '';
CREATE INDEX recordings_delete_failed_at ON recordings (delete_failed_at) WHERE delete_failed_at IS NOT NULL;
