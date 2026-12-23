-- Lookup providers with OAuth 2 (#2849, #2851, docs/lookup.md): each has a
-- redirect address of its own, whose last part is redirect_key; a provider
-- from before gets its id. An admin who signed in at one signs in again,
-- once that address is registered there. issuer is how the provider names
-- itself in the answer of a sign-in, revoke_url where the server ends a
-- sign-in, both '' when not set.
ALTER TABLE lookup_provider_oauth ADD COLUMN redirect_key TEXT NOT NULL DEFAULT '';
ALTER TABLE lookup_provider_oauth ADD COLUMN issuer TEXT NOT NULL DEFAULT '';
ALTER TABLE lookup_provider_oauth ADD COLUMN revoke_url TEXT NOT NULL DEFAULT '';
UPDATE lookup_provider_oauth SET redirect_key = CAST(provider_id AS TEXT);
UPDATE lookup_provider_oauth SET tokens = '', signed_in_at = NULL, signed_in_by = '', error = '', error_at = NULL,
    revision = revision + 1 WHERE grant_kind = 'authorization_code';
DELETE FROM lookup_sign_ins;
CREATE UNIQUE INDEX lookup_provider_oauth_redirect ON lookup_provider_oauth (redirect_key);

-- How many searches one person may make at the provider in an hour (#2850).
ALTER TABLE lookup_providers ADD COLUMN search_limit INTEGER NOT NULL DEFAULT 200;
