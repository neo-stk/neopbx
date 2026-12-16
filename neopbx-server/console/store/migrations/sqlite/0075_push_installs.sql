-- A phone registered for the account's notices (messages, voicemail,
-- faxes) without a calling device, such as for a person whose voicemail
-- box stays while they have no extension (#1614). One per sign-in on the
-- phone: it ends with the session or app session, and with the account.
-- Calls never wake it: incoming call wakes stay with the calling device.
CREATE TABLE mobile_push_installs (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    account_id INTEGER NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
    session_id INTEGER UNIQUE REFERENCES sessions (id) ON DELETE CASCADE,
    app_session_id TEXT UNIQUE REFERENCES app_sessions (id) ON DELETE CASCADE,
    -- the pending route finds the install by its credential
    credential_hash TEXT NOT NULL UNIQUE,
    alert_message INTEGER NOT NULL DEFAULT 1,
    alert_voicemail INTEGER NOT NULL DEFAULT 1,
    alert_fax INTEGER NOT NULL DEFAULT 1,
    CHECK ((session_id IS NOT NULL) <> (app_session_id IS NOT NULL))
);

CREATE INDEX mobile_push_installs_account ON mobile_push_installs (account_id);

CREATE TABLE mobile_push_install_tokens (
    install_id INTEGER NOT NULL REFERENCES mobile_push_installs (id) ON DELETE CASCADE,
    platform TEXT NOT NULL,
    kind TEXT NOT NULL,
    app_version TEXT NOT NULL,
    app_id TEXT NOT NULL,
    sealed_token TEXT NOT NULL,
    token_hash TEXT NOT NULL,
    PRIMARY KEY (install_id, platform),
    UNIQUE (platform, token_hash)
);

CREATE TABLE mobile_push_install_pending (
    handle TEXT PRIMARY KEY,
    install_id INTEGER NOT NULL REFERENCES mobile_push_installs (id) ON DELETE CASCADE,
    kind TEXT NOT NULL,
    item_id TEXT NOT NULL,
    state TEXT NOT NULL,
    created_at TEXT NOT NULL
);

CREATE INDEX mobile_push_install_pending_install ON mobile_push_install_pending (install_id, created_at);
CREATE INDEX mobile_push_install_pending_age ON mobile_push_install_pending (created_at);
