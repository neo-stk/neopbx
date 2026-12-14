# Upstream

Taken from NeoDesk at commit 48f6d3f3d (neodeskapp/neodesk):

- `neodesk-server/console/backup` (the full backup: archive, parts, restore, SQLite copy)
- `neodesk-server/console/scheduledbackup` (the schedule and its retention)
- `neodesk-server/backup_cmd.go` and `offsite_*.go` (the local commands, the off-site copy with restic)

What NeoPBX kept: one archive with the database, the settings file and the secrets of the data
folder; a restore that checks the whole archive before it writes anything; local `backup` and
`restore` commands; a schedule with a retention count; a safety backup before a restore.

What changed:

- The code is new. NeoDesk's archive format matches the old Node console byte for byte (its
  `ExtractTarGz` quirks, `jsvalue.go`, the driver conversions of better-sqlite3 and node-postgres,
  the settings snapshot format); none of that is carried over.
- The archive is a tar of `manifest.json` and one payload, with `files.json` checksums inside the
  payload. A passphrase encrypts the whole payload with age (scrypt) instead of leaving keys in the
  clear; without one the keys are left out.
- The database is a consistent copy: `VACUUM INTO` on SQLite and `pg_dump` on PostgreSQL.
  PostgreSQL restores load rows and sequence positions into a fresh schema in one transaction.
- A restore stages, prepares and swaps with renames under a plan file, at the server's start and
  under a lock on the data folder, so it never leaves a half-restored install; NeoDesk restores
  part by part into the running server and reports the parts that failed.
- Items are a registry (`Register`) that features add their folders to; NeoDesk lists its parts in
  code.
- Targets (folder, SFTP, S3-compatible) are one interface in `target`. Restic is not carried over:
  the targets already give off-site copies, and restic would add a second repository format with
  its own passwords and pruning.
- NeoDesk-only parts are gone: devices, held recordings, billing money, node control, the Rust
  server's database, organisations.
