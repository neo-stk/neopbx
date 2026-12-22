-- An identity provider tells the server that a person signed out there
-- (OpenID Connect Back-Channel Logout), and the server asks it now and then
-- whether a person may still sign in (refresh tokens). docs/identity.md,
-- "When a person leaves the provider".

-- The provider's own session a sign-in came from: the SHA-256 of the ID
-- token's sid, "" when it had none. A logout token that names it ends these.
ALTER TABLE sessions ADD COLUMN provider_sid_hash TEXT NOT NULL DEFAULT '';

CREATE INDEX sessions_provider_sid ON sessions (identity_provider_id, provider_sid_hash) WHERE provider_sid_hash <> '';

ALTER TABLE app_sessions ADD COLUMN identity_provider_id BIGINT;

ALTER TABLE app_sessions ADD COLUMN provider_sid_hash TEXT NOT NULL DEFAULT '';

CREATE INDEX app_sessions_provider_sid ON app_sessions (identity_provider_id, provider_sid_hash) WHERE provider_sid_hash <> '';

-- The logout tokens the server took, until they would be refused by their
-- age: each works once, and a sign-in still on its way from a provider
-- session that ended meanwhile is refused. token_hash is the SHA-256 of the
-- provider's id and the token's jti.
CREATE TABLE oidc_logouts (
    token_hash TEXT PRIMARY KEY NOT NULL,
    provider_id BIGINT NOT NULL REFERENCES oidc_providers (id) ON DELETE CASCADE,
    provider_sid_hash TEXT NOT NULL DEFAULT '',
    expires_at TIMESTAMPTZ NOT NULL
);

CREATE INDEX oidc_logouts_sid ON oidc_logouts (provider_id, provider_sid_hash) WHERE provider_sid_hash <> '';

CREATE INDEX oidc_logouts_expires ON oidc_logouts (expires_at);

-- The refresh token of each account's last sign-in at its provider, sealed
-- with the server's secret, and when the provider last took it.
CREATE TABLE oidc_refresh_tokens (
    account_id BIGINT PRIMARY KEY REFERENCES accounts (id) ON DELETE CASCADE,
    provider_id BIGINT NOT NULL REFERENCES oidc_providers (id) ON DELETE CASCADE,
    sealed_token TEXT NOT NULL,
    checked_at TIMESTAMPTZ NOT NULL
);

CREATE INDEX oidc_refresh_tokens_checked ON oidc_refresh_tokens (provider_id, checked_at);

-- How often the server asks, in hours (0: never), and whether the last
-- sign-in brought a refresh token (sent, missing, unknown).
ALTER TABLE oidc_providers ADD COLUMN refresh_check_hours INTEGER NOT NULL DEFAULT 0;

ALTER TABLE oidc_providers ADD COLUMN refresh_token_sent TEXT NOT NULL DEFAULT 'unknown';
