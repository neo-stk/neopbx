-- Voicemail copies to a backup target (#423), dialling out from the dial-in
-- menu (#426) and mails about new recordings (#414).

-- Where a message's copy is; archived_at is NULL while there is none.
ALTER TABLE voicemail_messages ADD COLUMN archived_at TEXT;
ALTER TABLE voicemail_messages ADD COLUMN archive_target_id INTEGER REFERENCES backup_targets (id) ON DELETE SET NULL;
ALTER TABLE voicemail_messages ADD COLUMN archive_name TEXT NOT NULL DEFAULT '';

-- Copies of deleted messages the housekeeping still has to remove from
-- their target. A target that is deleted keeps its files.
CREATE TABLE voicemail_archive_removals (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    target_id INTEGER NOT NULL REFERENCES backup_targets (id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    created_at TEXT NOT NULL
);

-- Whether the dial-in menu of the box calls any number, with the rights of
-- its extension.
ALTER TABLE voicemail_boxes ADD COLUMN dial_out INTEGER NOT NULL DEFAULT 0;

-- How often wrong PINs locked the box since its PIN was last entered
-- right: each lockout lasts twice as long as the one before.
ALTER TABLE voicemail_boxes ADD COLUMN pin_lockouts INTEGER NOT NULL DEFAULT 0;

-- Whether the extension's person gets a mail about each new recording of
-- their calls.
ALTER TABLE extensions ADD COLUMN recording_mail INTEGER NOT NULL DEFAULT 0;
