-- The mails to a queue's supervisors (#307): which events of the queue
-- they are mailed about (a JSON list of kinds), and the waiting callers
-- who waited past the SLA or hung up, collected for the mail that lists
-- them every 15 minutes.
ALTER TABLE queues ADD COLUMN supervisor_mails TEXT NOT NULL DEFAULT '["callback_failed","agent_logged_out"]';

CREATE TABLE queue_mail_batch (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    queue_id INTEGER NOT NULL REFERENCES queues (id) ON DELETE CASCADE,
    -- 'sla_breached' or 'abandoned'
    kind TEXT NOT NULL,
    -- The caller's number and name; '' for a withheld number
    caller TEXT NOT NULL,
    caller_name TEXT NOT NULL,
    wait_seconds INTEGER NOT NULL,
    at TEXT NOT NULL
);

CREATE INDEX queue_mail_batch_queue ON queue_mail_batch (queue_id);
