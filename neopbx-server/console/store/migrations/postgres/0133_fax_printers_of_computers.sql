-- Printers a computer offers through its desktop app (docs/fax.md, Through a
-- computer). computer_id is the app's own id, '' for a printer the server
-- reaches itself; system_name is the printer's name on that computer,
-- account_id the person signed in there and seen_at the app's last report.
ALTER TABLE fax_printers ADD COLUMN computer_id TEXT NOT NULL DEFAULT '';
ALTER TABLE fax_printers ADD COLUMN computer_name TEXT NOT NULL DEFAULT '';
ALTER TABLE fax_printers ADD COLUMN system_name TEXT NOT NULL DEFAULT '';
ALTER TABLE fax_printers ADD COLUMN account_id BIGINT REFERENCES accounts (id) ON DELETE CASCADE;
ALTER TABLE fax_printers ADD COLUMN seen_at TIMESTAMPTZ;

CREATE UNIQUE INDEX fax_printers_computer ON fax_printers (computer_id, system_name) WHERE computer_id <> '';
