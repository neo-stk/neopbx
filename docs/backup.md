# Backup and restore

A NeoPBX backup is one file that holds everything needed to bring a server back: the database, the
keys of the data folder, the settings file and Asterisk's `custom/` folder. Backups are made in the
console (Admin › Settings › Backup and updates), by a schedule, through the API and the command line, and on the
server itself. A restore puts the whole install back, on the same server or on a new one.

## What a backup holds

| Group | What | When |
|---|---|---|
| `database` | SQLite: a copy made with `VACUUM INTO`, consistent while the server writes. PostgreSQL: `pg_dump` of the server's schema, plain SQL without owners and grants. | Always |
| `asterisk_custom` | `NEOPBX_ASTERISK_CONFIG_DIR/custom/`, the files people add to Asterisk's configuration | Always, when Asterisk is on, and on a standby server |
| `prompts` | `NEOPBX_MEDIA_DIR/custom/`, the recordings admins uploaded for prompt sets, and `NEOPBX_MEDIA_DIR/menu-greetings/`, the uploaded greetings of IVR menus (#2948); the sound packs come back from the packs at the next start | Always |
| `music` | `NEOPBX_MEDIA_DIR/moh/`, the uploaded music on hold (#2916); the link to the default music pack is made at the next start | Always |
| `meeting_recordings` | `NEOPBX_MEETINGS_RECORDINGS_DIR` and `DATA_DIR/meeting-recordings-waiting` (#2916). A file something wrote to in the last minute is a recording that still runs and is left out | Unless left out |
| `keys` | The server secret (`DATA_DIR/secret`, or `NEOPBX_SECRET`), the ARI password, the certificates in `DATA_DIR/certs` | Only with a passphrase |
| `settings_file` | The env file `NEOPBX_ENV_FILE` names, else the one `NEOPBX_SETTINGS_FILE` names: in the Docker install `.env`, which the server's container mounts read-only for backups. It holds the server's passwords and keys, as the database does | Only with a passphrase |
| later groups | Folders that features register (`backup.Register`): recordings, voicemail. Groups marked optional can be left out. | As registered |

The server secret seals the second factors and the stored passwords in the database (SMTP,
directory, identity providers, backup targets). A backup without the keys therefore restores on the
same server, or on another server only together with the old server's secret.

### The file

A backup is a tar file that `tar -tf` lists:

```
manifest.json         version, time, contents, sizes, the payload's SHA-256; never encrypted
payload.tar.gz        the contents, or payload.tar.gz.age: encrypted with age (scrypt)
```

The payload ends with `files.json`, every file's size and SHA-256, which the restore checks. The
file is named after its id, `neopbx-YYYYMMDD-HHMMSS-<kind>-<6 hex>.tar`; the kinds are `manual`,
`scheduled` and `safety` (made by a restore of the install it replaces). Backups live in
`NEOPBX_BACKUP_DIR` (default `DATA_DIR/backups`).

A passphrase has at least 12 characters. Nobody can open an encrypted backup without it: keep it
apart from the backup.

## Restore

A restore runs in three steps:

1. **Check.** The manifest is read, the version compared, the signature and the payload's checksum
   checked, the payload decrypted and unpacked into `DATA_DIR/restore/staged`, every file's checksum
   and the SQLite database's integrity checked. Nothing of the install changes.
2. **Prepare.** Each part is copied next to its place on disk (`<path>.neopbx-restore`) and the plan
   is written to `DATA_DIR/restore/plan.json`. A folder with people's files at which a drive is mounted cannot be
   renamed: its part waits in `.neopbx-restore` inside it, and its files move into the folder once the restore is
   committed, over damaged ones of the same name. What the folder has besides stays.
3. **Swap.** With no server running, each part is swapped in with two renames (the old one becomes
   `<path>.neopbx-before-restore`), and PostgreSQL in one transaction: the current
   schema is renamed aside, the new one built, filled with the backup's data and marked with the
   attempt's own ID, even when you restore the same backup twice. The old schema
   (`neopbx_before_restore_<ID>`) is dropped in a transaction of its own after that one is committed,
   so a restore that fails leaves the old data in place, and a drop that fails leaves the restore
   done; the server's next start then drops it. The plan records each step.
   If the connection drops during commit or the server restarts during the swap, NeoPBX checks
   for that ID in PostgreSQL. It finishes the file swap if the transaction committed and rolls
   the files back otherwise. If it cannot check, it keeps the plan and both sets of files and
   stops startup. Restore the database connection and restart NeoPBX to finish recovery.
   The 15-second timeout applies to this recovery check, not to taking the lock or committing
   the transaction during a new restore. If an older plan has no unique attempt ID, keep the
   server stopped and recover the database and files together from a known good backup on a
   separate installation.

   A rollback goes by the files on disk, not by the plan alone: a part's `.neopbx-before-restore`
   copy exists until it is back in place, and its `.neopbx-restore` copy until the swap moved it
   in. So a restart in the middle of a rollback, or right after a part was moved in but before the
   plan said so, resumes at the next start and ends with the files from before. When a rollback
   step fails (a folder that cannot be changed, a full disk), the plan and both sets of files are
   kept and startup stops with the reason; fix it and start NeoPBX again, which tries again.

The server swaps a prepared restore in at its start, before it opens the database. Then it brings
the database to this release (a backup of an older release is migrated), ends every session, writes
`backup.restored` into the audit log, writes Asterisk's configuration again and asks Asterisk to
reload all of it, `custom/` included.

The rules:

- A backup of a newer NeoPBX (product version or database schema) is refused. Update first.
- The database kind must match: a SQLite backup restores into SQLite, a PostgreSQL backup into
  PostgreSQL.
- A server that has accounts gets a safety backup first. On PostgreSQL this requires `pg_dump`.
  The safety backup includes keys only if you supply a passphrase for the restore.
- Every session, app sign-in, open password link, app invitation and address change ends. The accounts,
  roles, passwords and second factors are the backup's.
- What ended on this server since the backup stays ended (`backup/ended.go`, `restore_ended.go`). A revoked API
  token stays revoked. A disabled account stays disabled, a deleted one comes back disabled, and a removed
  passkey stays removed; an administrator can enable the accounts again, and the directory's check enables those it had
  disabled once their entry is back. Whoever asked for the restore and the
  last owner who can sign in stay on. The server reads this from its own database right before the swap.
  After a second restore before the server has started again it still goes by the database from before the first one.
- The entry `backup.restored` in the audit log names these accounts and counts the API tokens
  and passkeys (`stays_ended`). `earlier_state` in it says whether the backup was an earlier state of
  that database: the newest audit entry of the backup is in its audit log. When it is false, as on a new or another
  server, with a backup older than the audit log or with the safety backup of a restore, only tokens and accounts
  disabled after the backup are carried over: look through the accounts. When the database could not be read, the
  server's log says so too.
- A disabled account's phones call emergency numbers only. When the desk of somebody who was deleted has a new
  person since the backup, link their account to the extension again after the restore.
- The ARI password is restored only into an install that has none: it binds the server to the
  Asterisk next to it.
- The settings file is never swapped in, since it holds this machine's addresses and paths. It is
  put into `DATA_DIR/restored-settings.env` to compare with.
- A backup without keys from another server needs that server's secret (the content of its
  `DATA_DIR/secret`). With `NEOPBX_SECRET` set to another secret the restore is refused.
- A restore that writes another server's secret keeps the secret it replaces in
  `DATA_DIR/kept-secrets/`, one file per secret named by its fingerprint (mode 0600, folder 0700).
  The safety backup and this server's other backups without keys need it, and a later restore of
  one of them takes it from there without asking. Nothing removes these files: delete one when no
  backup without keys from before that restore is left, here or on a target.

### Files without an entry

A restored database is older than the server's folders and its backup targets: voicemail, faxes,
recordings of calls and meetings, prompts, music and chat files made after the backup are there, and nothing in
the database names them. The server deletes none of it for that reason (`neopbx-server/backup/found`):

- **It notices.** A mark that counts up is kept in the database and in `DATA_DIR/database-mark.json`; it
  moves every ten minutes and when the server starts and stops. A restore of the server's own never
  depends on it. A start that finds the database's mark
  behind the folder's, or a known database with a new data folder, or that has just swapped a backup in,
  notes the time between the backup and now as lost. So a database that was put back by hand is noticed
  too, from the first version with the mark on. Stop the server before you put one back, and keep `DATA_DIR`:
  a copy less than ten minutes old, put back on a server that was killed, is not noticed.
- **It keeps.** A restore of an earlier state of this server's data that brings the folder of voicemail, faxes,
  recordings, prompts or chat files moves what the old folder has and the backup does not into the new one
  (`Item.KeepNewer`). That is a backup made here (`server_id` in the manifest, `DATA_DIR/server-id`), or one that is
  no newer than a restored one of the same server (`DATA_DIR/restore/carries.json`). A backup of the other server of a
  takeover is none, although both have the same secret: what it does not have may have been deleted there. For 30 days nothing deletes a file without an entry, and what is taken back does not
  go for its age.
- **It lists.** Once an hour the server looks through its folders and all enabled backup targets.
  **Settings**, **Backup and updates** shows **Files without an entry** (`GET /api/backups/found-files`), and Admin
  home names them for `backup.view`. Of the copies on a target only those from the lost time are listed;
  copies an archive kept on purpose from before are not. Of the copies of call recordings only those this server made are
  listed ([recording.md](recording.md#retention-archive-encryption-backups)).
- **An admin decides.** With `backup.restore`, signed in and after the step-up, never with an API token:
  take a file back or delete it for good, on the server and on its target. Deleting a recording
  of a call or a meeting needs `recording.delete` too.

| File | What says whose it is | Its new entry |
|---|---|---|
| A voicemail message on the server | The mailbox's id in its path | New, without its caller |
| Its copy on a target that this server made ([below](#which-copies-count)) | The mailbox's id in the name | The same; the file comes back to the server |
| Its copy from before the name had the id | The mailbox's number, which may be another person's by now | None: only to delete |
| A fax with a copy on a target that this server made ([below](#which-copies-count)) | Direction, time and the box's id in the name | Without the other side's number |
| A fax without a copy | Nothing | None: only to delete |
| A recording, on the server or as a copy that is the file the server archived ([recording.md](recording.md#retention-archive-encryption-backups)) | Nothing, or its call when the journal still has it | "Found without its call"; no transcript, as nobody can say whether it was an emergency call |
| A recording that waits for its drive (`recordings-waiting` in the data folder, [recording.md](recording.md)) | As for a recording | The same; it moves to the drive like the others. While the drive is away only these are looked for |
| A copy of a recording whose file is gone from the server, as after a move to the archive | The recording's id | The entry it has names the copy again |
| Voicemail, faxes and meeting recordings that wait for their drive (`voicemail-waiting`, `fax-waiting`, `meeting-recordings-waiting`) | As for the others of their kind | The same. While the drive is away only these are looked for |
| A meeting recording | The meeting's id in its name | Without who started it, and without its length |
| A fax Asterisk received and the server had not read yet | Nothing | None: only to delete |
| A copy of a recording, a message or a fax that is another file, or that the server cannot tell from one | Nothing, and the list says so (`reason` `unproven`) | None: only to delete |
| Greetings of mailboxes and menus, prompts, music, chat files | Nothing | None: only to delete |

#### Which copies count

Others may write to a backup target. A copy that no entry names counts only when this server made it and it is still
that file (`backup/copies/proof.go`, #2945):

- The name of a copy has the file's SHA-256 and a code made with the server's secret. For voicemail and faxes the code
  covers the server, the rest of the name (with the mailbox or box, the time and the SHA-256) and the size; for recordings the
  server, the recording, the size and the SHA-256.
- For copies from before their name had the code, a list in the server's folder on the target has the size and the SHA-256
  of each: `older-copies.txt` for voicemail and faxes, `copies-in-recordings.txt` for recordings. The server signs it with
  its secret and writes it when the archive runs, also when the archive is off by now. A copy whose name has no SHA-256 gets
  on the list only while its file is on the server. The copies keep their names, as older backups name them.
- As long as the database has the message or the fax, its copy is read by the entry's own size and SHA-256, with or without
  a code.

A server that is restored without its keys has another secret, so its older copies are only listed then.

A mailbox or fax box made after the backup gets nothing: its id may have been another person's. When the restored database is another server's (its id is in the mark), or comes
from the other server of a takeover, the files on this server's disk get no entry at all.

| | Deleted | Kept |
|---|---|---|
| For 30 days after the server noticed | nothing without an entry | all of it, on the server and on the targets |
| After that | voicemail, greetings, faxes and prompts on the server's disk that still have no entry, within the hour (prompts at the next start) | recordings of calls and meetings, music, greetings of menus, chat files and all copies on targets, until somebody deletes them |
| What an admin deletes | the file and its copy, once the audit log names them | a file that has an entry, also the copy of a recording whose own file is gone: take it back first |

A look at a target that does not answer changes nothing, and the page names it. Files that Asterisk
still has of a call go the way of [recording.md](recording.md).

### From a target

A new server restores straight from off-site storage: add the target, choose **Restore from
here…** in its menu and pick a backup. `GET /api/backup-targets/{id}/backups` reads the start of
each file with the target's stored credentials and lists the ones this server can open:

- `server_key`: made with this server's secret, or one it keeps in `DATA_DIR/kept-secrets/`.
- `passphrase`: encrypted, so the backup holds its keys. It may come from another server.

Files without keys from another server, and damaged ones, are only counted (`left_out`). Such a
backup restores after you upload it, with the old server's secret.

A target is not trusted (`backup/remote.go`):

- Only names of the backups' form are asked for, and the manifest must carry the same name.
- Before the file is fetched, its start is checked: manifest, version, database kind, signature,
  passphrase and free disk space. Nothing on the server has changed until then.
- The fetch ends at the size the manifest names, at `NEOPBX_BACKUP_UPLOAD_MAX_BYTES`, after two
  minutes without data, or when it stays below 128 KiB a second on the whole. The file goes under
  a temporary name into the backup folder and must be the one that was checked.
- From there the restore is the one above, with the safety backup first. A fetched file whose
  restore is refused is removed again.
- Five wrong passphrases of one person end the tries for 15 minutes, those of backups on the server
  counted with them. Each writes `backup.passphrase_wrong` into the audit log. The passphrase is
  never stored or logged.

**Signature.** Every backup carries a signature over its whole manifest, made with a key derived
from the server secret (`signature.go`): the checksums find damage, but whoever writes to the target
could write a matching manifest too. A backup with a wrong signature is refused everywhere; one of
another server is checked once its passphrase opened the secret in it.

A backup without a signature was made before backups were signed, or was changed on the target.
Without a passphrase, nothing says it is this server's: the page warns, names the newest signed
backup on the target (`newest_signed_at`), and the restore asks for the backup's name, or its id when
it has none (`confirm`). A backup in the server's folder may have been uploaded from anywhere: without
a passphrase and a signature this server can check (`signed` is false) its restore warns and asks for the name too.

The passphrase of an encrypted backup protects the payload, not the manifest beside it. So one that lacks the
signature its server made is refused as damaged. Only a backup from before the signatures (1.0.0, up to migration
118) restores without one, and the database in it says that it is that old. Every backup is also held against its
payload: the time it was made, the parts in it and the database's migrations must be the ones in the manifest, and
the database is always the payload's own (`database/neopbx.db` or `database/neopbx.sql`).

A backup without a passphrase that holds keys or a settings file is refused, as no server makes one. A standby
server, where nobody types a name, takes only backups its passphrase or a signature vouches for
([failover.md](failover.md#what-is-copied-and-how)).

The audit log names who, which target, which backup and `unsigned` in `backup.restore_started`, and
in `backup.restored` in the restored database.

## In the console

Admin › Settings › Backup and updates (permission `backup.view`; changes need `backup.run`, which only system roles
hold; making or downloading a backup with keys, a schedule with a passphrase and its targets, the
backup targets, uploading and restoring need `backup.restore`, which only the owner holds by
default, because a backup with keys holds the server secret, a target is where backups leave the
server, and a restore replaces every account, the owner's too). On a server that had a schedule
before this rule, the owner checks its targets and sets its passphrase again. With `backup.run`
alone a backup holds no keys and goes only to the targets someone with `backup.restore` set up:

- **Backups**: the list, what runs now, the last restore. Back up now opens a sheet with a name, the
  passphrase, the optional groups and the targets to copy to. A row's menu downloads, restores or
  deletes. Upload backup takes a file made elsewhere. Download, upload and restore ask for the
  password again (step-up).
- **Schedule**: on or off, hourly, daily or weekly at a time in the server's time zone, how many
  scheduled backups and for how many days they are kept, the passphrase (write-only), the targets.
  A save replaces the whole schedule, so the page sends the `revision` it loaded in `If-Match`. When
  somebody else saved since, the server answers 412 `changed_meanwhile`, and the page puts the change
  on what they saved and asks to save again.
- **Targets**: a folder on the server (a mounted network drive), a network share (SMB), an SFTP or FTP server or S3-compatible
  storage.

A restore from the console checks the backup, makes the safety backup, prepares the swap and
restarts the server (exit status 3, which Docker and systemd answer with a start). Everyone signs in
again.

The last restore on the Backups page, and `last_restore` in `GET /api/backups/status`, is the latest
one the server tried to swap in, also when it did not go through: `outcome` is `pending` while it
waits for the restart, `restored`, or `rolled_back` (the server runs on its data from before) or
`stopped` (the plan and both sets of files are kept and the server does not start). For one that did
not go through, `error_code` (`restore_interrupted`, `restore_failed`, `restore_commit_unknown`,
`restore_stopped`) and `error` say why and what to do next, never the backup's data or the database's
address. A restore the start rolled back also ends the operation that waited for the restart as
`failed` with that code, writes `backup.restore_failed` naming who asked for it, and is told like a
failed backup: the `backup_failed` event and the mail to the owners and system admins. For a
PostgreSQL restore, `skipped_postgres_lines` counts what it left out by kind and
`adjusted_postgres_sequences` names the sequences it moved, as the audit entry does.

## Schedule and retention

The schedule runs in the server: at the set time it makes a `scheduled` backup with the saved
passphrase, copies it to its targets, then removes the scheduled backups the rules no longer keep,
here and on each target: all but the newest `keep_count` (0: any number), and those older than
`keep_days` (0: any age). At least one of the two is set. A change with which the kept backups reach less
far back, such as from daily to hourly with the same number, takes a signed-in person
([reports.md](reports.md#retention)). Backups made by hand and safety backups
are never removed by the schedule. On a target that several servers share, each counts and removes only the
backups it made itself (#2915): the server reads the start of each scheduled backup there, whose manifest
names the server's secret and is signed with it. One it cannot read stays. Those from before backups were
signed, and those the other server of a takeover made with the same secret, go once enough of the server's own are
newer, or for their age. While another server with the
same id uses the target, none is removed ([below](#two-servers-with-the-same-id)). A run that falls into a time the server was down is skipped, not
made up.

A target that is a folder, a share or an SFTP or FTP server may be the empty mount point of a drive that is away. The
server remembers which backups it copied to each (`backup/held.go`) and writes the file
`.neopbx-files` next to them. When a folder that had the file lacks it, and not every one of those backups is
there, the copy counts as failed, nothing is written there, and Admin home names the target. The server
looks again every hour. Until a backup reaches the target again, it removes none of its own scheduled
backups: what expires has its only copy on the drive that is away, or none. When one more would fill the disk, by the
limits of `GET /api/settings/storage`, no scheduled backup is made until the target is back
(`backup_no_space`), and the ones that are there stay. A target that does not answer or refuses the copy, such
as an SFTP server that is off or a bucket that is gone, holds back nothing. When the folder is meant to start empty, create an empty file
`.neopbx-files` in it. A target that was pointed at another place takes the next backup there without a
question. An S3 target is not looked at: it has no drive that goes away.

`NEOPBX_BACKUP_SCHEDULE=off` makes no backup at the schedule's times; the schedule and its next run
still show, and backups by hand still work. The test stack sets it, so a run gives the same answers
at every hour.

A failed backup, a skipped run (another backup or restore ran) and a copy that did not reach a
target write `backup.failed` or `backup.upload_failed` into the audit log, an ERROR line into the
server's log, the event `backup_failed` on the event bus, and a mail to every active owner and
system admin with a mail address, when the server sends mail (Settings › Mail).

## Targets

| Kind | Settings | Notes |
|---|---|---|
| `folder` | `path` | An absolute path the server may write to ([on a native install](#a-folder-on-a-native-install)). Not the backup folder itself. |
| `sftp` | `host`, `port`, `user`, `password` or `private_key`, `folder`, `host_key` | The host key must be trusted: Test shows the key the server presents with its SHA256 fingerprint, and Trust saves it. `host_key` holds one key or several, one a line; any of the server's keys will do. |
| `smb` | `host`, `port`, `share`, `user`, `password`, `domain`, `folder` | A share on Windows, Samba or a NAS, with SMB 2 or 3. The password itself is not sent. A share opens only when the server signs its answers with a key from it, so a session for a guest is refused. From SMB 3 on everything is encrypted when the server can. Else the list of targets says that the backups go over the network readable (`open_line`): give them a passphrase then. `domain` is only for an account of a Windows domain. |
| `ftp` | `host`, `port`, `tls`, `user`, `password`, `folder`, `host_key` | `tls` is `explicit` (the default: TLS before the password, on port 21), `implicit` (port 990) or `none`. `none` sends the password and the files in the clear, so the console asks first, it needs `allowed_networks`, and it goes only to an address in one of them. The certificate has to come from a public authority for the host's name. Test shows any other one with its SHA-256 fingerprint, and Trust saves that in `host_key`. Files come over connections the server opens a port for (passive mode). |
| `s3` | `endpoint`, `region`, `bucket`, `prefix`, `path_style`, `access_key_id`, `secret_access_key` | AWS Signature Version 4 with the payload's SHA-256. One upload is one PUT, so a backup on S3 is at most 5 GB. |

Secrets are sealed with the server secret and never answered. A change that leaves a secret empty
keeps the stored one only while it would go to the same place: for SFTP, SMB and FTP the same host, port and
user, for SMB also the domain and for FTP the encryption, for S3 the same endpoint and access key; otherwise the secret has to be given again. All
but the folder connect only to public addresses, and to private ones inside the target's `allowed_networks`; cloud metadata
addresses are always refused (package `ssrfguard`). An S3 endpoint over plain `http` is taken only
with allowed networks. A copy goes to a temporary name first (all but S3) and appears under its
own name once it is complete. On SMB and FTP the server's size of it is compared first.

Give NeoPBX an account of its own on the file server, with rights on that folder only and a long random password. The sign-in to a
share (NTLMv2) gives the server at that address an answer it can try passwords against.

Whoever has a target trust another host key or certificate than before gives its password again, as for another host. The same goes for a
first one when the target already answered without, as with a certificate from a public authority.

The SMB client runs in a process of its own (`backup/target/smb_process.go`): the server connects, where the
target's networks are checked, and hands the connection over. Whatever a file server sends, only that target can
fail by it. The process gets nothing of the server's environment. It ends with the target, with the server, and
by itself when a file server says nothing for six minutes.

A full share or FTP server is named as such, when the server says it. The half copy is removed, and the copy that
was there before stays.

**Test** opens the target as a copy does and counts the backups there. Then it writes the small file `.neopbx-test` next to them and
deletes it again, with the folders it had to make for it. So it finds a missing right, a full disk, or a drive that is away and held
backups before. Where the server may not delete, Test says what it could not check: on S3 it asks to delete the file first and writes
nothing when that is refused. The others do not tell before, so one test file can stay there. Test says so, and
writes no second one.

A folder on the server's own disk may be the mount point of a drive that is not mounted. So the server compares the folder's disk with
the one of the system and the one of the data folder when a target is saved, tested and at each copy. A new target, or a new path of
one, on the same disk is refused with 409 `backup_target_own_disk`. The console asks then whether the backups belong there. The API and
the command line confirm with `own_disk` (`neopbx backups target-add --own-disk`).

A target that is stored already is not refused for another change. When its folder is found on the server's own disk later and nobody
confirmed that, the list of targets and Admin home name it (`backup_target_own_disk`) until somebody does. If it never took a backup, it
gets none until then, and its copy counts as failed. One that took backups before goes on.

Subvolumes of btrfs and file systems of one ZFS pool count as one disk, since they share their room. A container sees only what is
mounted into it. There an empty mount point of the machine is noticed when it is on the same disk as Docker's folder or as the data
folder. With Docker's folder on a disk of its own, or with Podman, and the data on another disk than the mount point, the server cannot
notice it. Mount the drive before you start the container then, and make a backup to see that it arrives on the drive.

Two targets at one place would share their files, so a second one is refused with 409
`backup_target_same_place`: the same folder; the same host, port, user, share and folder; or the same endpoint,
bucket and prefix, however each is spelled. One place under two names, such as a share that is mounted and
reached over SMB, does not show there. Two targets that were at one place before that stay as they are: the
list of targets names the others at the place of each (`same_place_as`), and Admin home names them while both
are on (`backup_targets_same_place`, #2874), to who has `backup.view`. So what a failed try of the voicemail or fax archive left on a target
is removed only once the message or fax that has a copy of the same name is deleted.

Other parts write to the same targets, each in a folder of its own that the backups' list and
retention leave alone: archived call recordings in `recordings/<server id>/`, and older ones
in `recordings/` ([recording.md](recording.md)), and the daily chat
archive in `chat-archive/<server id>/` ([chat.md](chat.md#archive)), which is encrypted with the
schedule's passphrase like the backups. An archive saved while the schedule had a passphrase stops
when the passphrase is removed, until Chat settings is saved again.

### A folder on a native install

systemd lets the server write only to its own folders. A drive that is mounted after the server started works without a setting, but only
until the server's next start. So give it the target's folder, such as a mounted drive, once. Run
`sudo systemctl edit neopbx-server`, add these lines and save:

```ini
[Service]
ReadWritePaths=-/mnt/backup
```

Then run `sudo systemctl restart neopbx-server`. Only the server restarts: Asterisk runs on, and calls that are up go on, those of web
callers and apps too. New calls take the failsafe until the server is back, a few seconds later. Updates keep the setting.

- Keep the `-` before the path. Without it systemd does not start the server while the folder is missing, as when the drive is unplugged.
- The drive may come and go while the server runs, also when it was away at the start. No restart is needed for it.
- Mount the drive first and then give its top folder to the server: `sudo chown neopbx: /mnt/backup`. The empty folder below the drive
  stays root's then, so the server cannot fill the system disk while the drive is away.
- A folder below `/home`, `/root` or `/run/user` is out of the server's reach, also with this setting.

### Two servers with the same id

A copy of a whole install, such as one for tests, and a backup restored on a second machine have the id and the
secret of the first server. They write into the same folders of a target, and each takes the other's copies and
backups for its own. So the server notices and removes nothing (`backup/copies/mark.go`, #2924):

- Each server leaves a mark, a random word, in `servers/<server id>/mark` on the target. It replaces it once an hour,
  before it copies and before it removes something. It keeps its last marks in `DATA_DIR/target-marks.json`, which
  is in no backup.
- When the mark on the target is none of its own, another server left it. From then on this one removes no copy and
  no backup there, writes `backup.target_other_server` into the audit log and leaves a mark, by which the other one
  notices too. Both still copy there.
- Admin home names the target (`backup_target_other_server`), and so does its row under **Backup targets**
  (`other_server_since`).
- **This server goes on here…** in the target's menu (`POST /api/backup-targets/{id}/take-over`) says which one goes on:
  with `backup.restore`, signed in and after the step-up, never with an API token (403
  `backup_target_needs_console`). That one removes again, also what the other one made and its schedule would remove.
  The other one removes nothing until somebody says the same there. Give it a target of its own.

| | What happens |
|---|---|
| A restore on the same machine | Nothing: the data folder keeps the marks |
| A restore on a new machine, also when a standby takes over | The new server asks at its first look. When the old one is gone for good, say that the new one goes on |
| A database and data folder moved to a new machine together | Nothing |
| The machine set back to an earlier snapshot | It does not know its later marks, so it asks too. Say that this server goes on |
| A copy of a whole disk | It has the marks too. The two notice each other as soon as one of them has looked since: at the start of the copy, or within the hour when the copy starts less than an hour after it was made |
| A target from before this version | The first server that looks leaves its mark. A second one finds it |

A deletion that has to wait for this is tried again every hour: a recording stays and says so, copies of voicemail
and faxes stay noted.

A target that something still uses is not deleted. The delete answers 409 with a code that says
what uses it, and the console shows the sentence that says where to change that:

| Code | Uses the target |
|---|---|
| `backup_target_in_use` | The schedule copies to it |
| `backup_target_used_by_chat_archive` | The chat archive writes to it (Chat settings) |
| `backup_target_used_by_recordings_archive` | The recordings archive writes to it (Settings > Recordings) |
| `backup_target_holds_recordings` | Recordings moved to the archive are kept only there and would no longer play; copied recordings do not count, they are still on the server |
| `backup_target_used_by_standby` | This server is a standby that reads the active server's backups from it ([failover.md](failover.md)) |

## On the server

```sh
neopbx-server backup --passphrase-file /root/neopbx-passphrase --name "Before the update"
neopbx-server backup list
neopbx-server backup changes /var/lib/neopbx/backups/neopbx-20261205-023000-scheduled-1a2b3c.tar
neopbx-server restore /var/lib/neopbx/backups/neopbx-20261205-023000-scheduled-1a2b3c.tar --passphrase-file /root/neopbx-passphrase --yes
neopbx-server restore --status
```

`neopbx-server backup` runs while the server runs. `backup changes FILE` counts, a line each as
`KEY=COUNT`, what the database holds from after FILE was made, which a restore of it takes out:
`calls` in the journal, `voicemails`, `faxes`, `recordings` and `chat_messages`. The Docker
manager's `rollback` names them before it asks. `neopbx-server restore` refuses while the server runs, since it swaps the
data folder; stop the server first, or add `--at-next-start`, which checks and prepares the restore
and leaves the swap to the server's next start. A server that has accounts needs `--yes`. A backup
without keys made on another server needs `--secret-file` with that server's `secret`.
`--passphrase-file -` reads the passphrase from standard input. `--database-as-is` (with `--yes`,
the server stopped) is for a database the server cannot open, such as one an update's failed
migration left: the restore does not open it, keeps it as it lies (SQLite with its `-wal` and `-shm`
files, PostgreSQL by `pg_dump`) in `backups/database-as-is-<time>` instead of a safety backup, and
puts the backup in its place. After a restore it swapped in
itself, it says what a PostgreSQL restore left out of the backup's database, by kind.

`neopbx-server restore --status` says how the latest restore ended from the data folder alone, so it
works while the server does not start: restored, with what it left out, or why it did not go
through and what to do next (exit status 1 then).

The server holds a lock on `DATA_DIR/.lock` while it runs; `restore` takes it, so the two never
touch the data folder at once.

### Native

```sh
sudo neopbx local backup --name "Before the change"
sudo systemctl stop neopbx-server
sudo neopbx local restore FILE --yes
sudo systemctl start neopbx-server
```

`neopbx local` runs as the server's account, so what it writes belongs to the server. That account
has to be able to read `FILE` and the passphrase file. When only root may read them, run the server's
binary as root:

```sh
sudo NEOPBX_ENV_FILE=/etc/neopbx/neopbx.env /opt/neopbx/bin/neopbx-server restore /root/FILE --passphrase-file /root/neopbx-passphrase --yes
```

Run as root, `neopbx-server backup` and `neopbx-server restore` open the files they are given and then
work with the rights of the account that owns the data folder. When they cannot take these rights, they
stop before they change anything.

With `--out DIR` the finished file is root's in every folder where the server's account can write neither to
`DIR` nor to a folder above it, such as `/root/backups`, `/home/admin/backups` or a USB disk; a folder of
root's in `/tmp` works too. The copy of the database is made in the backup folder on the way. Into any
other folder the server's account writes the backup itself and needs the right to. A file of the same
name is never replaced.

Up to 1.2.0 a restore by root left files the server could not read. A restore by root now gives what
belongs to root in the data folder to the server's account first, and says how many files that were.
Where it cannot, it stops and names the command:

```sh
sudo chown -hR neopbx: /var/lib/neopbx
```

A file of root's with a second name somewhere else (a hard link) may not belong to the server. The restore
stops there and names the file: look at it, and remove that name when it does not belong in the data folder.

In the Docker install the commands also work with `docker exec` without `-u neopbx`.

### Docker

```sh
sudo bash /opt/neopbx/neopbx-docker.sh backup --passphrase-file /root/neopbx-passphrase
sudo bash /opt/neopbx/neopbx-docker.sh restore /root/neopbx-20261205-023000-manual-1a2b3c.tar --passphrase-file /root/neopbx-passphrase
```

`backup` hands `.env` to the running server for the backup, which keeps it only with a passphrase.
Backups made in the console or by the schedule hold it too: the server's container mounts `.env`
read-only at `/etc/neopbx/settings.env` (`NEOPBX_SETTINGS_FILE`), readable by the server's group,
and the server reads it only for backups, never for its settings. When it cannot read the file (a
mode set by hand, a mount a security module blocks), the backup leaves it out as `unreadable`,
says so in its row and the log, and is made all the same. Like the database, the settings
file holds the server's passwords and keys, so it goes only into a backup with a passphrase.
`restore` stops the server (Asterisk keeps running with the failsafe), restores with a
one-off container of the server's image and starts the server again.

### PostgreSQL

A PostgreSQL database is backed up with `pg_dump`, whose major version
must be at least the database server's; the server checks and says what to install. The server's
image has `postgresql18-client`. A native install takes the PostgreSQL client package, and
`NEOPBX_POSTGRES_BIN_DIR` names its folder when it is not on `PATH`
(`/usr/lib/postgresql/18/bin`). The address in `NEOPBX_DATABASE_URL` goes to `pg_dump` without its
password, which it gets in `PGPASSWORD`.

NeoPBX rebuilds the schema from its own migrations up to the version recorded in the backup.
It reads only the table rows and sequence positions for that schema, including from older backups.
On startup it applies the remaining migrations. If the target schema contains a PostgreSQL
extension or any of its objects, move them to another schema or give NeoPBX a schema of its own
before restoring. NeoPBX checks before preparing the restore and again during the swap.
The `backup.restored` audit entry counts skipped lines by kind in `skipped_postgres_lines`,
including definitions, SQL `COMMENT` statements and data for extra tables. It does not count
blank lines or `--` comments. When a sequence would reuse a restored ID, NeoPBX advances it
to the highest ID in its column and lists its name in `adjusted_postgres_sequences`.
If the backup lacks required data or has a different migration history, restore stops and keeps
the previous installation. Use a complete backup from a compatible NeoPBX release.
A restore locks every table and index it makes: about 3,300 locks with the schema of 1.0.1, and as
many again when it drops the old schema afterwards. A PostgreSQL server with default settings
(`max_locks_per_transaction` 64, `max_connections` 100) has room for at least 6,400 across all its
sessions. When other databases on the server fill that table, the restore stops with "PostgreSQL's
lock table is full", the server runs on its data from before, and its log names the setting: set
`max_locks_per_transaction = 256` in `postgresql.conf`, restart PostgreSQL and start the restore again.
NeoPBX omits row values from its error messages. PostgreSQL can include them in its own error
log, so restrict access to that log.

## API and command line

| Route | Command | Permission |
|---|---|---|
| `GET /api/backups` | `neopbx backups list` | backup.view |
| `POST /api/backups` | `neopbx backups create` | backup.run, and backup.restore and a step-up with a passphrase |
| `GET /api/backups/status` | `neopbx backups status` | backup.view |
| `GET /api/backups/{id}` | `neopbx backups get` | backup.view |
| `DELETE /api/backups/{id}` | `neopbx backups delete` | backup.run |
| `GET /api/backups/{id}/download` | `neopbx backups download -o FILE` | backup.run, and backup.restore for a backup with keys; step-up |
| `POST /api/backups/upload` | (the raw file; `curl --data-binary`) | backup.restore, step-up |
| `GET /api/backups/found-files` | `neopbx backups found-files` | backup.view |
| `POST /api/backups/found-files/adopt`, `/remove` | (console only) | backup.restore, step-up, never an API token; recordings are deleted with recording.delete too |
| `POST /api/backups/{id}/restore` | (console only; on the server `neopbx-server restore`) | backup.restore, step-up, never an API token |
| `GET /api/backup-targets/{id}/backups` | `neopbx backups target-backups` | backup.restore |
| `POST /api/backup-targets/{id}/backups/{backup}/restore` | none: only a signed-in person after a step-up | backup.restore |
| `GET`, `PUT /api/backups/schedule` | `neopbx backups schedule`, `schedule-set` | backup.view, backup.run, and backup.restore to set a passphrase or, while one is saved, to change the targets; step-up to set or remove a passphrase or change the targets |
| `GET /api/backup-targets`, `/{id}` | `neopbx backups target-list`, `target-get` | backup.view |
| `POST /api/backup-targets`, `PATCH`, `DELETE /{id}`, `POST /{id}/test` | `neopbx backups target-add`, ... | backup.restore; step-up to add or change one |

Making a backup and restoring run in the background: the answer is the operation (202), and `GET
/api/backups/status` says what runs and how the last one ended. A backup, also the safety backup of
a restore, first waits for the conversion of recording transcripts to finish, if one runs: its step
is then `speech` with `done` and `total` ([speech.md](speech.md)), and it copies the database only
after it. One backup or restore runs at a
time. The step-up applies to browser sessions; an API token with the permission needs none (decision
P26). A restore replaces every account and setting, so only a signed-in person after a step-up
starts one in the console, or `neopbx-server restore` on the server; an API token or an app gets
403 `restore_needs_console`, whatever its permissions (decision P148a). Every change writes an audit
entry (`backup.*`).

## Settings

| Variable | Default | What it does |
|---|---|---|
| `NEOPBX_BACKUP_DIR` | `DATA_DIR/backups` | The folder of the server's backups |
| `NEOPBX_POSTGRES_BIN_DIR` | (PATH) | The folder with `pg_dump` |
| `NEOPBX_BACKUP_UPLOAD_MAX_BYTES` | 20 GiB | The largest upload the console takes |

## Tests

```sh
cd neopbx-server
go test ./backup/... ./cmd/devseed/
go test -run 'Restore|Copies' ./console/ ./fax/
go test -run 'Backup|LocalCommands' .
NEOPBX_TEST_POSTGRES_DSN=postgres://... NEOPBX_TEST_POSTGRES_BIN_DIR=/path/to/pg/bin go test ./backup/ .
```

The PostgreSQL tests need `pg_dump` of the server's version in
`NEOPBX_TEST_POSTGRES_BIN_DIR`; CI makes a wrapper that runs it from the `postgres:17-alpine`
image. Start the test server with `-c max_locks_per_transaction=1024`: one restore holds over
3,000 locks, and the tests run four at once. `install/test/e2e.sh` makes a backup of one install and restores it on a fresh one.

## Not there yet

- Restoring a SQLite backup into PostgreSQL or the other way round.
- FTP and SMB targets; S3 uploads over 5 GB (multipart).
- Restic: the targets give off-site copies; restic's own repository format is not carried over
  from NeoDesk.
