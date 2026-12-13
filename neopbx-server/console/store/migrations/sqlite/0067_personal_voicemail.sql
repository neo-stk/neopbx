ALTER TABLE voicemail_boxes ADD COLUMN account_id INTEGER REFERENCES accounts (id) ON DELETE CASCADE;

UPDATE voicemail_boxes SET account_id = (SELECT e.account_id FROM extensions e WHERE e.id = voicemail_boxes.extension_id)
WHERE kind = 'extension';

CREATE UNIQUE INDEX voicemail_boxes_account ON voicemail_boxes (account_id) WHERE account_id IS NOT NULL;
