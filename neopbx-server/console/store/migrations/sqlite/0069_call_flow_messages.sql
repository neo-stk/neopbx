-- The texts, mails, team chat posts and webhook events call flows sent
-- or were refused, for the caps across calls (P99). Rows go after two
-- days.
CREATE TABLE call_flow_messages (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    flow_id INTEGER NOT NULL,
    department_id INTEGER NOT NULL,
    kind TEXT NOT NULL,
    recipient TEXT NOT NULL DEFAULT '',
    call_id TEXT NOT NULL DEFAULT '',
    refused TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL
);

CREATE INDEX call_flow_messages_flow ON call_flow_messages (flow_id, kind, created_at);
CREATE INDEX call_flow_messages_recipient ON call_flow_messages (department_id, kind, recipient, created_at);
CREATE INDEX call_flow_messages_created ON call_flow_messages (created_at);

ALTER TABLE chat_messages ADD COLUMN flow_department_id INTEGER;
ALTER TABLE chat_messages ADD COLUMN flow_id INTEGER;
