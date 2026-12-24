-- Printers a computer offers through its desktop app (docs/fax.md, Through a
-- computer). computer_id is the app's own id, '' for a printer the server
-- reaches itself; system_name is the printer's name on that computer,
-- account_id the person signed in there and seen_at the app's last report. The
-- printer outlives the account: its boxes still name it, and their faxes wait
-- until somebody picks another printer. Nobody takes it over: another account at
-- the same computer offers printers of its own.
ALTER TABLE fax_printers ADD COLUMN computer_id TEXT NOT NULL DEFAULT '';
ALTER TABLE fax_printers ADD COLUMN computer_name TEXT NOT NULL DEFAULT '';
ALTER TABLE fax_printers ADD COLUMN system_name TEXT NOT NULL DEFAULT '';
ALTER TABLE fax_printers ADD COLUMN account_id BIGINT REFERENCES accounts (id) ON DELETE SET NULL;
ALTER TABLE fax_printers ADD COLUMN seen_at TIMESTAMPTZ;

CREATE UNIQUE INDEX fax_printers_computer ON fax_printers (computer_id, system_name, account_id) WHERE computer_id <> '';

-- Printers of a computer that an administrator deleted: the computer's reports
-- bring them back only after the person there switched the printers off and on.
CREATE TABLE fax_printer_refusals (
    computer_id TEXT NOT NULL,
    system_name TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (computer_id, system_name)
);
