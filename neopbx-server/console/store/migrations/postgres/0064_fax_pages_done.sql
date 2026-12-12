-- How many pages of a fax went over the line whole (docs/fax.md,
-- Progress). pages stays the fax's own page count: for a fax sent, the
-- pages of its document; for one received, the pages that arrived. A fax
-- that was cancelled or failed keeps here the pages that went out before.
ALTER TABLE faxes ADD COLUMN pages_done INTEGER NOT NULL DEFAULT 0;
UPDATE faxes SET pages_done = pages WHERE status IN ('sent', 'received');
