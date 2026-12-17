-- When the extension's forwarding settings (mobile number, status names,
-- profiles) were last saved: their version for If-Match, so one save does
-- not overwrite another made meanwhile (#890). NULL until the first save.
ALTER TABLE extension_status ADD COLUMN forwarding_updated_at TIMESTAMPTZ;
