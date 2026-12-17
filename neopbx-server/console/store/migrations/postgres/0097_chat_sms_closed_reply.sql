-- The auto reply of an SMS number (#517): a text the number sends to a
-- person who writes while its office hours are not open; '' sends none.
-- It goes with the schedule, as the closed destination does.
ALTER TABLE chat_sms_numbers ADD COLUMN closed_reply TEXT NOT NULL DEFAULT '';

-- When our number last sent its auto reply to a person's number, both
-- E.164. The next one goes out only once the office hours were open in
-- between, so a person gets one per closed stretch, also after a restart.
CREATE TABLE chat_sms_auto_replies (
    number TEXT NOT NULL,
    address TEXT NOT NULL,
    replied_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (number, address)
);
