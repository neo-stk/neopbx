-- Which alert wakes the phone app turned off in its notification settings
-- (1: on). The server sends no wake and keeps no pending item for a kind
-- that is off, so the relay, Apple and Google never see it.
ALTER TABLE mobile_push_devices ADD COLUMN alert_message INTEGER NOT NULL DEFAULT 1;
ALTER TABLE mobile_push_devices ADD COLUMN alert_voicemail INTEGER NOT NULL DEFAULT 1;
ALTER TABLE mobile_push_devices ADD COLUMN alert_fax INTEGER NOT NULL DEFAULT 1;
