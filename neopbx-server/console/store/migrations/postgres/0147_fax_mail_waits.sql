-- The mails that wait for a converter (docs/fax.md, Reading the mailbox), so a
-- restart keeps since when each waits and its place in the hourly limit. A row
-- goes when its mail is taken, set aside or gone from the mailbox. mailbox is a
-- hash of the server, port, user and folder, since a UID means something only
-- in its mailbox and UIDVALIDITY; message_key is that of fax_mail_messages.
CREATE TABLE fax_mail_waits (
    mailbox TEXT NOT NULL,
    uid_validity BIGINT NOT NULL,
    mail_uid BIGINT NOT NULL,
    message_key TEXT NOT NULL,
    account_id BIGINT NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
    since TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (mailbox, uid_validity, mail_uid)
);
