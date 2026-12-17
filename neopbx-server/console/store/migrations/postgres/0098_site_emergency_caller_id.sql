-- A site's own emergency caller ID (#1859), E.164 or ''. An emergency
-- call from a device at the site shows it after the device's and the
-- extension's and before the department's and the server's.
ALTER TABLE sites ADD COLUMN emergency_caller_id TEXT NOT NULL DEFAULT '';
