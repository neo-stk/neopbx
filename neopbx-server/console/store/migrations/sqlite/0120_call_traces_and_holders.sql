-- What the engine decided about a call (#537, engine/trace.go): words of
-- fixed lists and the row ids of rules, lines and destinations, never a
-- number, a name or a code. A step goes with its call.
CREATE TABLE call_trace (
    call_id TEXT NOT NULL REFERENCES calls (id) ON DELETE CASCADE,
    at TEXT NOT NULL,
    position INTEGER NOT NULL,
    kind TEXT NOT NULL,
    target_kind TEXT NOT NULL DEFAULT '',
    target_id TEXT NOT NULL DEFAULT '',
    result TEXT NOT NULL DEFAULT '',
    cause INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (call_id, at, position)
);

-- An outbound rule may be there for one help line alone, so a call to a
-- help line names none (decision P86).
UPDATE calls SET outbound_rule_id = '' WHERE help_line = 1;

-- Who had which extension when (#2098): a person's own calls and
-- recordings are those of an extension while it was theirs. since is empty
-- for a person who had it before the server kept that, until while they
-- have it. There is no reference to extensions: a person keeps their
-- earlier calls when the extension is deleted, and its id is never used
-- again.
CREATE TABLE extension_holders (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    extension_id INTEGER NOT NULL,
    account_id INTEGER NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
    since TEXT,
    until TEXT
);

CREATE INDEX extension_holders_account ON extension_holders (account_id);

CREATE INDEX extension_holders_extension ON extension_holders (extension_id);

INSERT INTO extension_holders (extension_id, account_id, since)
SELECT id, account_id, account_since FROM extensions WHERE account_id IS NOT NULL;
