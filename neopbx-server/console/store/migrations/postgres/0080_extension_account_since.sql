-- When the extension's person got it. A person's own calls and recordings
-- by extension are those started since then, so the next person of an
-- extension does not see the previous person's. Empty for extensions from
-- before: their own calls are all of the extension's, as they were.
ALTER TABLE extensions ADD COLUMN account_since TIMESTAMPTZ;
