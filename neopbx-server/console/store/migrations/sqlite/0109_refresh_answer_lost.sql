-- Whether the provider's answer to the last use of this refresh token was
-- lost on the way. It may have replaced the token then, so when it no longer
-- takes this one, that says nothing of the person.
ALTER TABLE oidc_refresh_tokens ADD COLUMN answer_lost INTEGER NOT NULL DEFAULT 0;
