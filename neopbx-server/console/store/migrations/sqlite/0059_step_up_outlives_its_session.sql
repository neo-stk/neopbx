-- A step-up keeps its stored sign-in when its session ends (#1350): the
-- callback then knows it was a step-up and sends the window back to its
-- page with step_up=signed_out, instead of to the sign-in page with no
-- answer for the page that waits. The table holds sign-ins of the last ten
-- minutes only, so it is made anew; sign-ins in progress at the upgrade
-- start again.
DROP TABLE oidc_sign_ins;

-- state_hash is the SHA-256 of the state; the browser holds the state in
-- a cookie. purpose is sign_in or step_up (then session_id is set; it
-- becomes NULL when the session ends before the callback).
CREATE TABLE oidc_sign_ins (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    state_hash TEXT NOT NULL,
    provider_id INTEGER NOT NULL REFERENCES oidc_providers (id) ON DELETE CASCADE,
    nonce TEXT NOT NULL,
    verifier TEXT NOT NULL DEFAULT '',
    purpose TEXT NOT NULL,
    session_id INTEGER REFERENCES sessions (id) ON DELETE SET NULL,
    return_to TEXT NOT NULL DEFAULT '/',
    redirect_uri TEXT NOT NULL,
    remember INTEGER NOT NULL DEFAULT 0,
    created_at TEXT NOT NULL,
    expires_at TEXT NOT NULL
);

CREATE UNIQUE INDEX oidc_sign_ins_state ON oidc_sign_ins (state_hash);

CREATE INDEX oidc_sign_ins_expires ON oidc_sign_ins (expires_at);
