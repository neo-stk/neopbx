-- A lookup provider that signs in with OAuth 2 (#594, docs/lookup.md):
-- how the server gets its tokens, and the tokens themselves, sealed with
-- the server's key and bound to the hosts they are for. revision changes
-- with every setting the tokens depend on and with every sign-in, so an
-- answer that was asked for before is not kept after. error is why the
-- provider refused to renew the sign-in, '' while it works.
CREATE TABLE lookup_provider_oauth (
    provider_id BIGINT PRIMARY KEY REFERENCES lookup_providers (id) ON DELETE CASCADE,
    grant_kind TEXT NOT NULL,
    client_id TEXT NOT NULL,
    authorize_url TEXT NOT NULL DEFAULT '',
    token_url TEXT NOT NULL,
    scopes TEXT NOT NULL DEFAULT '',
    client_auth TEXT NOT NULL DEFAULT 'basic',
    revision BIGINT NOT NULL DEFAULT 1,
    tokens TEXT NOT NULL DEFAULT '',
    signed_in_at TIMESTAMPTZ,
    signed_in_by TEXT NOT NULL DEFAULT '',
    error TEXT NOT NULL DEFAULT '',
    error_at TIMESTAMPTZ
);

-- Sign-ins at a provider that wait for the browser to come back: only the
-- hash of the state, the session it belongs to, and the PKCE verifier
-- sealed.
CREATE TABLE lookup_sign_ins (
    state_hash TEXT PRIMARY KEY,
    provider_id BIGINT NOT NULL REFERENCES lookup_providers (id) ON DELETE CASCADE,
    revision BIGINT NOT NULL,
    session_id BIGINT NOT NULL,
    verifier TEXT NOT NULL,
    redirect_uri TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL
);

CREATE INDEX lookup_sign_ins_expires ON lookup_sign_ins (expires_at);
