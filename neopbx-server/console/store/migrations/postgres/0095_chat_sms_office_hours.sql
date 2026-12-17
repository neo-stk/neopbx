-- The office hours an SMS number follows (#517): while the schedule is not
-- open a new conversation on the number waits for the closed destination
-- (closed_kind, closed_id) instead of the number's destination; '' for
-- none. No schedule is always open.
ALTER TABLE chat_sms_numbers ADD COLUMN schedule_id TEXT NOT NULL DEFAULT '';
ALTER TABLE chat_sms_numbers ADD COLUMN closed_kind TEXT NOT NULL DEFAULT '';
ALTER TABLE chat_sms_numbers ADD COLUMN closed_id TEXT NOT NULL DEFAULT '';
