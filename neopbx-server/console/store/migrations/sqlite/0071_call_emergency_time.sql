-- How long an answered call talked with the emergency service, in
-- milliseconds: the daily minutes of the call limits leave it out.
ALTER TABLE calls ADD COLUMN emergency_ms INTEGER NOT NULL DEFAULT 0;
