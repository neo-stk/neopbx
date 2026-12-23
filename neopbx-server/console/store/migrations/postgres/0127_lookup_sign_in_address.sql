-- Lookup providers with OAuth 2 (#2849, #2851, docs/lookup.md): each has a
-- redirect address of its own, whose last part is redirect_key. A provider
-- from before keeps the address they all shared (old_redirect) until an
-- admin says that the new one is registered there; its key is its id.
-- issuer is how the provider names itself in the answer of a sign-in,
-- revoke_url where the server ends a sign-in, both '' when not set.
ALTER TABLE lookup_provider_oauth ADD COLUMN redirect_key TEXT NOT NULL DEFAULT '';
ALTER TABLE lookup_provider_oauth ADD COLUMN old_redirect INTEGER NOT NULL DEFAULT 0;
ALTER TABLE lookup_provider_oauth ADD COLUMN issuer TEXT NOT NULL DEFAULT '';
ALTER TABLE lookup_provider_oauth ADD COLUMN revoke_url TEXT NOT NULL DEFAULT '';
UPDATE lookup_provider_oauth SET redirect_key = CAST(provider_id AS TEXT),
    old_redirect = CASE WHEN grant_kind = 'authorization_code' THEN 1 ELSE 0 END;
CREATE UNIQUE INDEX lookup_provider_oauth_redirect ON lookup_provider_oauth (redirect_key);

-- How many searches one person may make at the provider in an hour (#2850).
ALTER TABLE lookup_providers ADD COLUMN search_limit INTEGER NOT NULL DEFAULT 200;
