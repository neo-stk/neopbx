-- Whether the account's holder confirmed its address through the link
-- mailed to it, or set it up as the first owner (decision P151e). An
-- address someone else set or confirmed counts as confirmed only while the
-- account holds no system role: when it gets one, its confirmation is
-- taken back, and a password reset of an account with a system role goes
-- only to an address its holder confirmed. Addresses from before were not
-- confirmed this way.
ALTER TABLE accounts ADD COLUMN email_confirmed_by_holder INTEGER NOT NULL DEFAULT 0;

-- Accounts that hold a system role now count as confirmed only with their
-- holder's confirmation: they confirm their address once from their own
-- session.
UPDATE accounts SET email_confirmed = 0 WHERE system_role <> '' AND email_confirmed = 1;
