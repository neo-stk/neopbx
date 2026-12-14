-- A directory account's DN belongs to one account. The index of 0004
-- does not hold for directory accounts, whose identity_provider_id is
-- NULL. Where two directory accounts already share a DN, the later one
-- gives it up: it signs in again only after an admin binds it to an entry.
UPDATE accounts SET external_id = '' WHERE identity_source = 'ldap' AND external_id <> '' AND EXISTS (
	SELECT 1 FROM accounts o WHERE o.identity_source = 'ldap' AND o.id < accounts.id AND lower(o.external_id) = lower(accounts.external_id));
CREATE UNIQUE INDEX accounts_directory_dn ON accounts (lower(external_id)) WHERE identity_source = 'ldap' AND external_id <> '';
