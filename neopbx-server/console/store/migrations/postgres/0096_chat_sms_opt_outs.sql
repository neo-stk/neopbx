-- An SMS opt-out (STOP) belongs to our number and the person's number
-- (#2231), not to a department's contact: it holds in every department
-- the person's conversations on the number land in, and after the number
-- changes its destination, until the person sends START or a supervisor
-- lifts it. Both numbers are E.164; the row stays when the SMS number or
-- a conversation is deleted, so a number that takes SMS again still
-- honours it. A contact's earlier opt-out holds for every number it had
-- a conversation on; a contact with no SMS conversation left keeps it for
-- every SMS number of its department.
CREATE TABLE chat_sms_opt_outs (
    number TEXT NOT NULL,
    address TEXT NOT NULL,
    opted_out_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (number, address)
);

INSERT INTO chat_sms_opt_outs (number, address, opted_out_at)
SELECT x.number, x.address, MIN(x.opted_out_at) FROM (
    SELECT c.channel_address AS number, ct.address AS address, ct.opted_out_at AS opted_out_at
    FROM chat_contacts ct JOIN chat_conversations c ON c.contact_id = ct.id
    WHERE ct.channel = 'sms' AND c.channel = 'sms' AND ct.opted_out_at IS NOT NULL
    UNION ALL
    SELECT d.number, ct.address, ct.opted_out_at
    FROM chat_contacts ct JOIN chat_sms_numbers n ON n.department_id = ct.department_id JOIN dids d ON d.id = n.did_id
    WHERE ct.channel = 'sms' AND ct.opted_out_at IS NOT NULL
    AND NOT EXISTS (SELECT 1 FROM chat_conversations c WHERE c.contact_id = ct.id AND c.channel = 'sms')
) x
GROUP BY x.number, x.address;

ALTER TABLE chat_contacts DROP COLUMN opted_out_at;
