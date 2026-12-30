-- Whether the phone app's notification settings let the person's phone say
-- that somebody waits to be let into a meeting of theirs (1: on), as
-- alert_message, alert_voicemail and alert_fax.
ALTER TABLE mobile_push_devices ADD COLUMN alert_knock INTEGER NOT NULL DEFAULT 1;
ALTER TABLE mobile_push_installs ADD COLUMN alert_knock INTEGER NOT NULL DEFAULT 1;
