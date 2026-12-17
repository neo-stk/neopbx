-- How many minutes an SMS conversation on the number may wait with nobody
-- taking or answering it before its supervisors get a mail (#516); 0 sends
-- none.
ALTER TABLE chat_sms_numbers ADD COLUMN supervisor_notice_minutes INTEGER NOT NULL DEFAULT 0;

-- The message that started the waiting stretch the supervisors were told
-- about, so each stretch is told once, also across a restart; 0 for none.
ALTER TABLE chat_conversations ADD COLUMN supervisor_notice_id INTEGER NOT NULL DEFAULT 0;
