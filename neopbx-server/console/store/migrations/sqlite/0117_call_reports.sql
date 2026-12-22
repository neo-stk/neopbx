-- The inbound rule that picked where a call from outside went (#538);
-- empty when the number's own destination or the trunk's default did, and
-- for calls from before.
ALTER TABLE calls ADD COLUMN inbound_rule_id TEXT NOT NULL DEFAULT '';

-- The tags call flows gave calls, for the reports' tag filter (#1004).
CREATE INDEX call_segments_tag ON call_segments (detail) WHERE kind = 'tag';

-- The calls the call record output writes to a file or a socket (#536):
-- one row per ended call while the output is on, written with the call.
-- state is waiting, written or dropped (more waited than the queue
-- holds). A row stays as long as its call, so no call goes out twice.
CREATE TABLE cdr_queue (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    call_id TEXT NOT NULL UNIQUE REFERENCES calls (id) ON DELETE CASCADE,
    state TEXT NOT NULL DEFAULT 'waiting'
);

CREATE INDEX cdr_queue_open ON cdr_queue (state, id) WHERE state <> 'written';
