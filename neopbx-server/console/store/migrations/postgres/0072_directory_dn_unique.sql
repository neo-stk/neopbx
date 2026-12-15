-- A directory account's DN belongs to one account. directory_dn_key is the
-- one spelling of the DN that every spelling of the same entry shares
-- (ldap.DNKey); the server fills it and keeps it unique. The index of 0004
-- does not hold for directory accounts, whose identity_provider_id is NULL.
ALTER TABLE accounts ADD COLUMN directory_dn_key TEXT NOT NULL DEFAULT '';
CREATE UNIQUE INDEX accounts_directory_dn ON accounts (directory_dn_key) WHERE directory_dn_key <> '';
