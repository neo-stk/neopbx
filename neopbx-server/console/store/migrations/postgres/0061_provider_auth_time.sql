-- Whether the last sign-in through a provider carried auth_time (#1409):
-- sent, missing, or unknown before the first. A confirmation needs it, and
-- Microsoft Entra ID sends it only as an optional claim an administrator
-- adds, so the provider's settings say so before anyone is refused.
ALTER TABLE oidc_providers ADD COLUMN auth_time_claim TEXT NOT NULL DEFAULT 'unknown';
