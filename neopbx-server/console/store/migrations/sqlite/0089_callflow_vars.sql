-- The variables of a call in a call flow, while it is in the flow, so a
-- call that holds what the caller entered or what a request returned goes
-- on across a server restart (#2016): sealed with the server secret, never
-- in Asterisk. Removed when the call leaves the flow or ends, and swept
-- after a start for calls that are gone.
CREATE TABLE callflow_vars (
    call_id TEXT PRIMARY KEY NOT NULL,
    sealed TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
