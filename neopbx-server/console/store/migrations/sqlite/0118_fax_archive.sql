-- Fax copies on a backup target (#440).

-- Where a fax's copy is; archived_at is NULL while there is none.
ALTER TABLE faxes ADD COLUMN archived_at TEXT;
ALTER TABLE faxes ADD COLUMN archive_target_id INTEGER REFERENCES backup_targets (id) ON DELETE SET NULL;
ALTER TABLE faxes ADD COLUMN archive_name TEXT NOT NULL DEFAULT '';

-- Copies of deleted faxes the archive still has to remove from their
-- target. A target that is deleted keeps its files.
CREATE TABLE fax_archive_removals (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    target_id INTEGER NOT NULL REFERENCES backup_targets (id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    created_at TEXT NOT NULL
);
