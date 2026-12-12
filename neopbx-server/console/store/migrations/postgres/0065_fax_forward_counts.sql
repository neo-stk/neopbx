-- Forwarding a fax by mail is limited per person and hour (decision P109,
-- the setting forwards_per_hour). The count is kept here instead of in the
-- server's memory, so a restart or a second server process does not start
-- it afresh: one row per person with the start of their hour and how many
-- forwards it holds. Rows of a past hour are deleted by the fax job.
CREATE TABLE fax_forward_counts (
    account_id BIGINT PRIMARY KEY REFERENCES accounts (id) ON DELETE CASCADE,
    window_start TIMESTAMPTZ NOT NULL,
    forwards INTEGER NOT NULL
);
