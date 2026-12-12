-- A person sends at most the setting max_faxes_per_10_minutes from the
-- console or the API (#1486). The count is kept here instead of in the
-- server's memory, so a restart or a second server process does not start
-- it afresh, and only faxes the server took count: one row per account
-- with the start of its ten minutes and how many faxes they hold. Rows of
-- a past window are deleted by the fax job.
CREATE TABLE fax_send_counts (
    account_id BIGINT PRIMARY KEY REFERENCES accounts (id) ON DELETE CASCADE,
    window_start TIMESTAMPTZ NOT NULL,
    sends INTEGER NOT NULL
);
