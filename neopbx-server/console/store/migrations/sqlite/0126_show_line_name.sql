-- A queue's or a number's name with the caller on the devices that ring
-- for it (#2663): off, before or after the caller's name.
ALTER TABLE queues ADD COLUMN show_name TEXT NOT NULL DEFAULT 'off';
ALTER TABLE dids ADD COLUMN show_name TEXT NOT NULL DEFAULT 'off';

-- Phones of a new server load the server's phonebook (#2664). One that is
-- updated hands nobody's contacts to phones until an admin turns it on:
-- settings saved before have no "phonebook", which reads as off, and a
-- server without saved ones gets them here. A server with an account is one
-- that was set up before this update.
INSERT INTO server_config (key, value, updated_at)
SELECT 'provisioning.settings', '{"phonebook":false}', strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
WHERE EXISTS (SELECT 1 FROM accounts) AND NOT EXISTS (SELECT 1 FROM server_config WHERE key = 'provisioning.settings');
