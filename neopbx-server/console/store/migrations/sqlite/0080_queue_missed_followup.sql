-- The follow-up of abandoned queue calls (#309): how many days a queue's
-- abandoned calls stay on its agents' follow-up list (0: no list), and
-- which of them someone of the team has handled.
ALTER TABLE queues ADD COLUMN followup_days INTEGER NOT NULL DEFAULT 7;

CREATE TABLE queue_missed_handled (
    call_id TEXT PRIMARY KEY NOT NULL REFERENCES calls (id) ON DELETE CASCADE,
    queue_id INTEGER NOT NULL REFERENCES queues (id) ON DELETE CASCADE,
    -- Who marked it or called back; NULL once that account is gone
    account_id INTEGER REFERENCES accounts (id) ON DELETE SET NULL,
    -- 'marked' or 'called_back'
    how TEXT NOT NULL,
    handled_at TEXT NOT NULL
);

CREATE INDEX queue_missed_handled_queue ON queue_missed_handled (queue_id);
