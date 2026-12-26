-- What a forwarded call shows on an outside line (#3188): an extension's
-- own choice (server, own or caller), and whether a line's provider takes
-- numbers that are not the line's. The server shows its own numbers until an
-- administrator changes it, so nothing changes here.
ALTER TABLE extensions ADD COLUMN forwarded_caller TEXT NOT NULL DEFAULT 'server';
ALTER TABLE trunks ADD COLUMN foreign_numbers INTEGER NOT NULL DEFAULT 0;

-- The two products whose provider always takes them.
UPDATE trunks SET foreign_numbers = 1 WHERE template_id IN ('htp-business-flex-pure', 'htp-business-flex-smart');
