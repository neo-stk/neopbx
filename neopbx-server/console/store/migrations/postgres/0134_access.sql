-- Changing somebody else's forwarding is a permission of its own (#2722):
-- status.edit only sets a status now. Whoever had status.edit keeps both, custom
-- roles and API tokens too. The built-in receptionist role sets statuses alone,
-- so its row, which only takes status.edit away, stays as it is.
INSERT INTO role_permissions (role, permission, granted)
SELECT role, 'forwarding.edit', granted FROM role_permissions WHERE permission = 'status.edit' AND role <> 'receptionist';

UPDATE api_tokens SET permissions = REPLACE(permissions, '"status.edit"', '"forwarding.edit","status.edit"')
WHERE permissions LIKE '%"status.edit"%';

-- From when on an account of an identity provider needs a new sign-in there
-- before anything else lets it in (docs/identity.md): at once when the provider
-- no longer takes its refresh token, 7 days later when the answer that replaced
-- the token was lost. The next sign-in at the provider clears it.
ALTER TABLE accounts ADD COLUMN provider_sign_in_due TIMESTAMPTZ;
