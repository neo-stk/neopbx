-- Printing received faxes (docs/fax.md, Printing). Times are RFC 3339 text in
-- UTC.

-- A printer of the network. Only who edits the fax settings writes here, so
-- the server never speaks to an address somebody else chose. department_id
-- NULL is for all departments (multi-company mode). password_sealed is sealed
-- with a key made from the server secret, pin the SHA-256 of the public key of
-- the certificate trusted at first. plain_login says that an
-- administrator entered the address as one without encryption, so the password
-- may go there unencrypted. problem is why it does not print now, ''
-- for nothing.
CREATE TABLE fax_printers (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL,
    department_id INTEGER REFERENCES departments (id) ON DELETE CASCADE,
    host TEXT NOT NULL,
    port INTEGER NOT NULL,
    path TEXT NOT NULL,
    tls INTEGER NOT NULL DEFAULT 0,
    plain_login INTEGER NOT NULL DEFAULT 0,
    pin TEXT NOT NULL DEFAULT '',
    username TEXT NOT NULL DEFAULT '',
    password_sealed TEXT NOT NULL DEFAULT '',
    model TEXT NOT NULL DEFAULT '',
    two_sided INTEGER NOT NULL DEFAULT 0,
    copies INTEGER NOT NULL DEFAULT 1,
    problem TEXT NOT NULL DEFAULT '',
    problem_since TEXT,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

-- The printer a box prints its received faxes on, NULL for none.
ALTER TABLE fax_boxes ADD COLUMN printer_id INTEGER REFERENCES fax_printers (id) ON DELETE SET NULL;

-- A fax to print. The row is there before anything goes to the printer.
-- state: 'waiting', 'sending' (the printer may have it), 'printing' (it has
-- it), 'printed', 'failed', 'unsure' (nobody knows whether it came out) or
-- 'cancelled'. job_name finds the job at the printer, job_id is its number
-- there, one_step says the job went out in one request. seen_at is when the
-- printer last knew the job, sent_at when its document last began to go out.
-- fax_id is NULL once the fax is deleted: then the job is taken back from the
-- printer and the row goes.
CREATE TABLE fax_prints (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    fax_id INTEGER REFERENCES faxes (id) ON DELETE SET NULL,
    printer_id INTEGER REFERENCES fax_printers (id) ON DELETE SET NULL,
    printer_name TEXT NOT NULL,
    automatic INTEGER NOT NULL DEFAULT 0,
    requested_by INTEGER REFERENCES accounts (id) ON DELETE SET NULL,
    state TEXT NOT NULL DEFAULT 'waiting',
    reason TEXT NOT NULL DEFAULT '',
    job_name TEXT NOT NULL,
    job_id INTEGER NOT NULL DEFAULT 0,
    one_step INTEGER NOT NULL DEFAULT 0,
    attempts INTEGER NOT NULL DEFAULT 0,
    next_at TEXT NOT NULL,
    seen_at TEXT,
    sent_at TEXT,
    created_at TEXT NOT NULL,
    finished_at TEXT
);

CREATE INDEX fax_prints_fax ON fax_prints (fax_id);
CREATE INDEX fax_prints_open ON fax_prints (printer_id, id) WHERE state IN ('waiting', 'sending', 'printing');

-- A received fax prints by itself once, whatever happens around it.
CREATE UNIQUE INDEX fax_prints_once ON fax_prints (fax_id) WHERE automatic = 1;
