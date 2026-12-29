# Standby server

This page is for people who run NeoPBX on two machines. It describes what a standby server is,
what it copies, how it decides that the active server is gone, what has to move when it takes
over, and what it does not do.

The code: `neopbx-server/failover`, the routes in `console/routes/sysadmin/standby.go`.

## The idea

A second NeoPBX install waits next to the active one. It does not take calls. It keeps itself
current from the active server's scheduled backups, checks each one the way a restore would, and
watches the active server's health check. When the active server is gone, an admin takes over
with one command, or the standby does it by itself when the automatic rule is on. Taking over is
a restore of the newest checked backup followed by a restart: the standby then runs with the
active server's data, numbers, trunks and certificates.

This is the cheap and safe form of 3CX's failover. It costs one more machine and a shared
backup target, and it never runs two servers against one database.

## What is copied, and how

| Data | How it reaches the standby |
|---|---|
| The database (SQLite or PostgreSQL) | In every backup (`VACUUM INTO` or `pg_dump`) |
| The server secret, the ARI password, the certificates | In backups with a passphrase (the standby needs the passphrase) |
| The settings file `NEOPBX_ENV_FILE` | In backups with a passphrase |
| Prompts and music on hold uploads | In every backup |
| Recordings, voicemail, faxes | In backups that do not leave them out |
| Asterisk's `custom/` folder | In every backup |

The active server's backup schedule copies each backup to a target (folder, SFTP or S3,
[backup.md](backup.md)). The standby has the same target as one of its own backup targets and
looks at it every `sync_minutes` (default 15). It takes a backup only when it is newer than the
one it has and was not made by itself (the manifest names the server that made it, `server_id`), stages it to
check the manifest, the version, every checksum, the passphrase and the database, then keeps it
in its backup folder and deletes the one before. A file whose manifest is another backup's than its
name says is refused. A download ends at `NEOPBX_BACKUP_UPLOAD_MAX_BYTES`
(20 GiB), and a larger one is not fetched: the sync's error names the setting. Set it
higher on the standby when the active server's backups are larger.

The backup counts for the source it came from: the active server's address, the target, and the
place that target points at. When one of them changes, or the role, the standby drops the backup and
the failed health checks, syncs at once, and does not take over until it has checked a backup of the
new source. That one replaces the old one in the backup folder. While the server takes over, the
settings cannot be changed (409 `standby_busy`). While the server is a standby, its target cannot be
deleted (409 `backup_target_used_by_standby`).

**Whose backup it is.** A target is not trusted, and nobody looks at a backup before the standby
restores it. So it takes only one that the saved passphrase opens, or one without a passphrase
whose signature checks with a secret this server keeps from an earlier restore
(`DATA_DIR/kept-secrets/`). Give the active server's schedule a passphrase and save the same one
on the standby: without one a new standby cannot use the backups anyway, as they hold no keys. A
file that does not pass is left out, and the next older one is tried. The sync's error names the
file and the reason, also when an older backup was taken. The start of a file is checked before it
is fetched. One sync reads the start of at most 100 files, tries the passphrase on at most ten and
fetches at most three. `POST /api/system/standby/sync` answers the state when the standby has a checked
backup, with the file that was left out in `sync_error`, and an error when it has none.

At each sync the standby also checks the backup it has. If nothing vouches for it, it no longer
counts: a takeover answers that there is no checked backup, and the sync takes the next one that
passes. The same holds when its file is no longer in the backup folder, and the sync fetches it
again while the target has it. The console and the API do not delete the backup the standby takes over
with (409 `backup_used_by_standby`), and the standby's own backup schedule neither removes nor counts it.
To delete it, first change the standby's source (another target or active server) or make the server the
active one.
A scheduled backup says by when the next one is overdue (`overdue_at` in the manifest: 2 hours, 26 hours or 8 days after it for an
hourly, daily or weekly schedule). When that has passed, with an hour and the time for the backup's size at 1 MB a second on top, and
nothing newer is on the target, the sync's error says so: the active server's backup or its copy to the target does not work.
It says so too after the schedule was changed to run less often or turned off. A backup made by hand there, with a copy to this target,
ends it: it carries the schedule of then.
While there is no backup, `failover.sync_failed` says so in the event log and the system
notifications, at once and then once a day, and Admin home shows the reason. A file nothing vouches for stays in the
backup folder. An admin who knows where it comes from restores it from the list of backups,
confirmed by its name. That restore runs no hook, so the address has to be moved by hand.

The database also holds which devices stay reachable for the call back after an emergency call
([web-caller.md](web-caller.md#an-emergency-call-when-the-device-or-the-session-ends)), sealed with
the server secret.

So the standby is as current as the active server's newest backup: with an hourly schedule, up to
an hour behind, plus the sync interval. Calls of that last hour are in the active server's
journal only.

**PostgreSQL.** The same works with PostgreSQL: the backup carries a dump. For a smaller gap,
run PostgreSQL streaming replication outside NeoPBX and point the standby's
`NEOPBX_DATABASE_URL` at the replica only after promoting it; NeoPBX does not manage the
replication. The standby's own database is a separate one until it takes over.

## How the standby knows the active server is gone

Every `probe_seconds` (default 30) the standby asks `GET <active_url>/api/health` with a five
second timeout. An answer of 200 counts as up; anything else, or no answer, as a failure. After
`failures_to_take_over` failures in a row (default 6, so three minutes) the active server counts
as down, and the event log says so (`failover.active_down`, and `failover.active_back` when it
answers again).

An unanswered check can also mean that only the way between the two servers is broken. If the standby took over then,
two servers would answer for the same numbers (split brain): both register the same trunks, phones register with
whichever they reach, and calls get lost. So the automatic takeover is off by default, and it asks a witness first.

### The witness

The witness is the backup target both servers use anyway (`failover/witness.go`).

- The standby leaves a note on the target, renewed every hour. The active server looks
  for it at its start and then every five minutes on the targets of its backup schedule, and leaves a **sign of life** there
  every minute. A standby that takes over by hand only leaves its note too, and says in it that it needs no signs: the active
  server then keeps its own times, which it needs [when it comes back](#when-the-old-active-server-comes-back). As long as no standby ever asked, it looks once an hour, so a new standby may wait that long for the first sign.
  Restart the active server to have it look at once.
- When the health check fails often enough, the standby goes by the signs:

| Signs of life | What it means | The standby |
|---|---|---|
| New ones came since the first failed check | The active server runs, and this one does not reach it | stays a standby |
| The target answers, and none came for as long as the failed checks take, three minutes at least | The active server is gone | takes over |
| They came before, and cannot be read now | This server may be the one that is cut off | stays a standby |
| None ever came | The active server is older, its schedule does not copy to this target, or the standby may not write there | takes over as without a witness |

  A standby that stays one says why on Admin home (`standby_witness`), in the event log and in the system notifications
  (`failover.takeover_failed`). **Take over** by hand always works.
  When a server dies, its last sign is from right before. The standby then waits without a word until none has come for that long.
- The standby counts by its own clock from the last new sign, so the clocks of the two need not agree.

What it does not guard against:

- **The target stands beside the active server**, such as a NAS in the same rack. A power cut takes both, so the standby
  cannot tell and does not take over by itself. Use a target elsewhere, or turn **Look for signs of life first** off.
- The active server loses the target and the standby at once, but still serves its phones. Then the standby takes over and
  both are active, until a person chooses on Admin home which one goes on. Have the hook fence the old one, for example by taking its
  floating address or stopping it over its own management interface.
- The server program runs, but Asterisk does not. As with the health check, that counts as alive.

It is on for an automatic takeover that is turned on now. One from before there was a witness stays as it was, and Admin home
suggests it until somebody turns it on or chooses **Leave off**.

**The notes.** They are in `standby/` on the target: `<server id>.standby` and `<server id>.alive`, a few hundred bytes with the
random ids of the servers, a count and a signature. They hold no name, no address and no secret. The key of the signature
comes from the active server's secret, and the standby gets it from the backup it checks, so the witness begins with the first
backup it takes after the update. A sign counts only when it is signed with that key and its count is higher than all before.
So somebody who can write to the target, but has no key, cannot make a server look alive: an old note put back, or one of
another pair of servers, counts for nothing. They can delete the notes. Then the standby cannot tell and stays one.
On S3 the keys of both servers need to list, read and write below `standby/`. With a key that may only read, the standby has
no witness, and its settings say why.

After a restore of another server's backup on the active server its signs have another key. Admin home of the standby says so.
Make a backup on the active server by hand with a copy to the target: the standby gets the key from it.

**What it costs.** With a check every 30 seconds the standby makes about 2,900 lists and 2,900 reads a day, and the active server
1,440 writes and 290 lists. At Amazon's prices that is roughly a dollar a month. With a
standby that takes over by hand only it is a few hundred lists and reads a day. A server without a standby makes 24 lists a day.

## What moves when it takes over

1. **The checks.** The backup is unpacked and checked like a restore in the console: whose it is, the
   passphrase, the checksums, the database. Then the standby looks at what the restore needs: that
   PostgreSQL answers, that no other restore waits, that the disk has room and that the folders take
   files. When something is wrong, the takeover stops here and the address stays where it is.
2. **The hook.** A script named in `hook` runs, as the server's user, with the arguments
   `take-over` and the backup's id, for at most two minutes, then it is ended with the
   programs it started. It moves what makes phones and
   trunks reach the standby: a floating IP address, or the DNS name of the server, usually
   through the hosting provider's or the DNS provider's API. It runs inside the server's
   sandbox (on a native install the systemd unit allows no privileges), so a step that needs
   root goes through something the admin set up for it, such as a unit the server's user may
   start. If the hook fails, the takeover stops and nothing changes.
3. **The restore.** The backup's files are copied next to their places, and the server restarts
   (exit status 3). At the start the swap runs before the store
   opens; the server then starts as the active server, with Asterisk.
4. **The trunks.** The restored server writes Asterisk's configuration from its data and
   registers the trunks again from this machine. Providers that check the source address need
   the moved address or an entry for the standby's address.
5. **The certificate.** The certificate and its key come with the backup. ACME renews it on the
   new machine once the name points there.
6. **The backup targets.** The new server has the id of the old one, which may come back. So it removes no old backup and
   no copy on the targets until an admin says there that it goes on
   ([backup.md](backup.md#two-servers-with-the-same-id)). Admin home says so.

An automatic takeover that does not go through is tried again after a minute, then after 2, 4 and 8, and
then every 10. The hook runs until it worked once. From then on the address is here, so the standby
goes on with the restore without the hook, also after a restart and also when the health check answers
again, as this server may be the one that answers it. Only turning the automatic rule off, or
changing the hook or the source, ends that, however long it takes. Until then Admin home of the standby and `failover.takeover_failed` say
that the address is here, that the old server must not run beside it, and to turn the rule off if you moved the
address back. Saving the standby's settings has the next try begin at once. **Take over** by hand
runs the hook each time.

The settings of the standby itself are gone after the takeover, because the database is the
active server's.

### When the old active server comes back

It comes back as the active server it was, also by itself after a power cut, and Asterisk signs its lines in before the
NeoPBX server runs. That is on purpose: Asterisk's failsafe can place an emergency call then whatever else is missing. Then the
server steps back by itself (`failover/active.go`):

1. After a takeover the new active server leaves a signed note on the backup target, `standby/<server id>.active`: it took over
   from the server with this id, at this time. It does so once its Asterisk is there: one without a phone engine takes nobody's lines.
2. The old one looks there when it starts, before it connects to Asterisk, then every minute for ten minutes and every five after that. When it finds the note, reads it
   again four seconds later and was off when the other one took over (its last minute before a stop counts as off), it signs its lines out and answers with
   `standby/<server id>.back`.
3. The new one sees the answer within a minute and signs its lines in again, once: at a provider that knows one sign-in for an
   account the old server had taken its place. Asterisk signs a line out first for that, and in again up to ten seconds later.

Only the sign-ins go. Calls that are up go on. The lines still carry calls out, and emergency calls go out over them as before, from
the server and from Asterisk's failsafe. The backup schedule makes no backups while a server has stepped back. Admin home
(`standby_other_active`), the event log and the system notifications (`failover.other_active`) say what happened, and
**Settings**, **Backup and updates** offers two choices:

- **Make this one the standby** fills in the role, the address and the target; save it and restart the server. It can keep its
  data folder, and takes the passphrase from its own backup schedule.
- **Go on with this one** signs the lines in and leaves a note of its own with a higher count, by which the other server steps back.
  It is refused when the server cannot write that to its data folder: after its next start both would have stepped back.

### When nobody has the lines

The worst that can come of stepping back is that neither server has the lines. So a server that stepped back watches the other one, which
leaves signs of life for it and says in them whether its lines are signed in.

- When none has said so for ten minutes, or for an hour while the target cannot be read, the one that stepped back says **No server has the
  lines** on Admin home and in the standby's settings, and `failover.no_lines` goes into the event log and the system notifications, at once
  and then once a day. The other server may have died, have lost its Asterisk, have stepped back itself or have become a standby.
- The other side says it too: a standby whose active server runs without its lines says so on its Admin home and with the same event, and
  a server whose Asterisk is gone says that anyway.
- Nothing signs in by itself then, as nobody can tell from a missing sign whether the other server still takes calls. **Go on with this
  one** does it.
- A server that finds its own note on the target as the newest one goes by that, also when its data folder does not know it, as after the
  folder was put back from a copy. The answer of the other server counts for the same.

**What callers notice.** Measured with two Docker installs and a provider that gives the calls to whoever signed in last: 34 seconds
passed from the old server's sign-in until calls reached the new one again. For the first ten Asterisk on the old server refused them
(503), as its NeoPBX server was not up yet. Then nobody was signed in, and it is the provider that answers. A machine that starts
slowly adds to the first part, and the second can take a minute longer, as the new server looks once a minute.

To avoid even that, keep the old machine off the network until it is the standby: unplug it before you turn it on, or start it without
its uplink, open the console on the machine's own network, choose **Make this one the standby** and connect it again.

What keeps a server from losing its lines by mistake:

- A note counts only with the signature of this pair, when it names this server as the one replaced, and when it is newer than all
  this server knows: the higher count wins, and with the same one the later takeover. An old note put back or one of other
  servers on the same target counts for nothing.
- A server steps back once for each note.
- A server that **ran** while another one took over keeps its lines. That can be a copy of the standby that somebody started for a
  test, or a standby that saw neither the server nor its signs of life. Both are active then, Admin home says so, and a person
  chooses which one goes on. The server knows its own times from `DATA_DIR/standby-pair.json`, from when it first saw a standby's
  note on: at its start or within an hour. One that does not know them keeps its lines too.
- When the target cannot be read, the lines stay in, and the server goes on looking.

A backup made before NeoPBX had server ids names no server, so the old one cannot learn of that takeover: stop its Asterisk first then
(`docker stop neopbx-asterisk`, native `systemctl stop neopbx-asterisk`), or keep it off the network.

Both servers have the same secret then, and tell their backups apart by the random id in
`DATA_DIR/server-id`, which no backup holds and no restore replaces. A backup made before NeoPBX had
these ids names no server, and one with the same secret counts as the standby's own, so update the
active server first. When the sync finds nothing else, its error says how many files it left out and why.
A takeover brings only what the backup holds: files of the old active server that the new one does not
have are not kept. Where a drive is mounted at one of its folders, such as the recordings, they stay on the drive.
**Settings**, **Backup and updates** lists them under **Files without an entry**, where they can only be deleted
([backup.md](backup.md#files-without-an-entry)). A copy of a whole machine has the
id too: delete the file on the copy before you make that one the standby.

## What a standby server does while it waits

- It runs the console and the API, so an admin can sign in (with the standby's own accounts) and
  see its state on Settings, System, Standby server.
- It keeps the link to Asterisk off: it takes no calls and registers no trunks.
  A changed role applies at the next start. On a server that was the active one before, Asterisk runs on with the
  configuration from then: the standby takes the lines' registrations out of `pjsip_trunks.conf`, has Asterisk sign them
  out, and leaves the rest, so a phone that still reaches this machine can call an emergency number. Registrations in
  `custom/` are yours: take them out by hand. The takeover writes the configuration anew.
- It does not run its own backup schedule unless an admin sets one up; backups it makes of
  itself are never taken as the active server's.

## Settings

| Setting | Meaning |
|---|---|
| `role` | `active` (default) or `standby` |
| `active_url` | The active server's console address, `https://pbx.example.com` |
| `target_id` | The backup target of this server that the active server copies to |
| `passphrase` | The passphrase of the active server's scheduled backups, stored sealed |
| `sync_minutes` | 5 to 1440, default 15 |
| `probe_seconds` | 10 to 600, default 30 |
| `failures_to_take_over` | 2 to 100, default 6 |
| `auto_take_over` | Take over by itself once the active server is down; off by default |
| `witness` | Look for signs of life of the active server on the target before an automatic takeover; on, but for one from before there was a witness (`witness_decided` is false then) |
| `hook` | Absolute path of the hook script, empty for none |

Changing them needs `backup.restore` (the owner by default) and a step-up in a browser, because
the passphrase opens backups with keys, which hold the server secret.

## Routes and commands

| Route | Permission | What it does |
|---|---|---|
| `GET /api/system/standby` | `server.config` | Settings and state |
| `PUT /api/system/standby` | `backup.restore`, a console session with step-up | Change the settings |
| `POST /api/system/standby/sync` | `server.config` | Take and check the newest backup now |
| `POST /api/system/standby/take-over` | `backup.restore`, a console session with step-up | Take over now |

A standby with automatic take-over restores a backup by itself, and a take-over restores one at
once, so both routes refuse API tokens and apps, even a full token, with 403
`standby_needs_console`, as a restore does. The backup target such a standby restores from is a
sign-in setting ([identity.md](identity.md#routes)): changing it needs a step-up in the
console, and an API token changes it only while **API tokens may change sign-in and mail server
settings** is on, with the owners told afterwards (decisions P151a and P151b). The command line has `neopbx standby show|sync`. The audit log has
`standby.changed` and `standby.take_over`. A refused takeover's entry has `outcome` `refused` and
the code in `error`. One that goes through restores the active server's backup at the restart,
which replaces the standby's database: the restore carries the takeover, and the start that swaps
it in writes `standby.take_over` with `outcome` `taken_over`, who asked for it (none for an
automatic one) and `reason`, and `failover.took_over`, into the restored database. The event log has `failover.sync_failed`,
`failover.active_down`, `failover.active_back`, `failover.took_over` and, when an automatic takeover
fails, `failover.takeover_failed` with the reason, once for each reason. The system
notifications mail ([system.md](system.md)).

While the last sync failed, Admin home of the standby says so with the reason and the date of the newest
checked backup, and the metric `neopbx_standby_sync_ok` is 0; it is 1 after a sync that worked and NaN on a
server that is no standby or has not synced yet.

## Tests

`failover/failover_test.go` runs two installs on one machine: the active one backs up to a shared
folder and answers its health check; the standby takes the newest backup, skips its own, replaces
an older one, takes over after the third failed check, runs the hook, and after the restart's
swap holds the active server's data and is active itself. A second test checks that without the
automatic rule the standby only reports, that a backup with another passphrase is refused, and
that a manual takeover leaves a restore waiting for the restart. Others check that files nothing
vouches for are left out, also one that is stored already, and that signed backups without a
passphrase work where the standby keeps the active server's secret. `failover/witness_test.go` runs a pair with one clock: a
broken way between them, a standby that is cut off, an older active server, and notes that are old, forged or of another pair.

## Not built

What is left is in #607.

- Moving phones' registrations without a floating address or DNS: the hook is the place for it.
- Copying recordings and voicemail between backups (they come with the next backup only).
