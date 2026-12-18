-- A refresh token whose answer was lost comes again with the install's
-- proof and gets a fresh pair (#1832): the unused pair it got before is
-- kept as superseded, and the token counts how often it was answered
-- again.
ALTER TABLE app_refresh_tokens ADD COLUMN superseded INTEGER NOT NULL DEFAULT 0;
ALTER TABLE app_refresh_tokens ADD COLUMN reissues INTEGER NOT NULL DEFAULT 0;
