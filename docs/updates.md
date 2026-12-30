# Updates

This page is for people who run or work on the server. It describes how NeoPBX finds a new
release, checks it and installs it, and how a release is made and signed.

The code: `neopbx-server/updater` (manifest, signatures, download, swap, rollback),
`neopbx-server/console/routes/sysadmin/updates.go` (the routes), `subcommands_update.go`
(`neopbx-server update`), `cmd/releasesign` (keys and signing), `.github/workflows/release.yml`.

## A release

A release is a GitHub release of neo-stk/neopbx with the tag `vX.Y.Z` (or `vX.Y.Z-rc.N`), made
by the workflow Release. What an admin has to do after an update is in
[upgrade-notes.md](upgrade-notes.md), and the release notes repeat it. It holds:

| File | What it is |
|---|---|
| `neopbx-server-linux-amd64`, `neopbx-server-linux-arm64` | The server binary, with the console in it |
| `manifest.json` | Product, version, commit, time, pre-release flag, and each binary's size and SHA-256 |
| `manifest.json.sig` | The ed25519 signature of `manifest.json`, the 64 raw bytes |
| `install.sh`, `neopbx-docker.sh`, `neopbx.sh`, `compose.yml` | The install files |
| `neopbx-VERSION-amd64.qcow2`, `.ova`, `.vhdx.zip`, `.raw.xz`, `.packages.txt` | The VM image in four formats and its Debian packages ([vm-image.md](vm-image.md)) |
| `neopbx-appliance-VERSION-linux-amd64.tar` | The VM image's update bundle, signed, which its update service installs |
| `neopbx-image-linux-amd64.tar.gz`, `neopbx-image-linux-arm64.tar.gz`, `neopbx-asterisk-image-linux-amd64.tar.gz`, `neopbx-asterisk-image-linux-arm64.tar.gz` | The server's and Asterisk's images for `docker load`, by the digests `compose.yml` names, for an install without the registry |
| `SHA256SUMS`, `SHA256SUMS.sig` | The SHA-256 of every file and its ed25519 signature, for the installers |

The public key is compiled into the server: `neopbx-server/updater/release-key.pub`, a PEM
`PUBLIC KEY` block read with `go:embed`. `install/install.sh` carries the same key in `RELEASE_KEY`,
and `install/test/release.sh` fails when the two differ.

Servers built before the release key was added refuse to install a release (`update_no_key`).
Use an installer that includes the public key to install the first signed release.

## How the server checks a release

1. It asks `NEOPBX_UPDATE_SOURCE` (GitHub's API for the repository) for the releases and picks
   the newest one newer than itself: releases only on the channel `stable`, release candidates
   too on `prerelease`. Drafts never count.
2. It downloads `manifest.json` and its signature and checks the signature with the compiled-in
   key. A release whose signature does not check is an error (`update_bad_signature`), never "no
   update": someone changed its files.
3. For an install it downloads the binary for its own processor, checks its size and SHA-256
   against the manifest, and runs `<binary> version`, which must name the release's version and
   commit. The server downloads into `DATA_DIR/updates/<version>/`; the command line downloads
   into a new folder next to the installed binary that only its own account can write.

Every step that fails leaves the running binary alone.

## How it is installed

How depends on the install (`NEOPBX_INSTALL_KIND`):

| Kind | Who installs | What the Updates page does |
|---|---|---|
| `docker` | The installed manager updates to the release, its files checked with the install's release key: `sudo /opt/neopbx/neopbx-docker.sh update --release X.Y.Z` | Shows what is available and that command |
| `native` | The root unit `neopbx-update.service`, which `neopbx.sh` writes | Writes `DATA_DIR/updates/request.json`; the path unit `neopbx-update.path` starts the service |
| `binary` | The server itself, when it may write its binary's folder | Installs and restarts |
| `appliance` | The VM image's root unit, which installs the whole appliance bundle after a backup ([vm-image.md](vm-image.md#the-update-service)) | Writes the request as the native install does; also takes an update file and goes back to the version before |

`auto` (the default) is `docker` inside a container and `binary` elsewhere. The Docker image sets
`docker`, the native unit `native`, and the VM image a drop-in of the native unit `appliance`.

**Binary.** The server keeps the running binary as `<binary>.prev` (a hard link, else a copy),
copies the new one next to it and renames it into place, so every failure before the rename
leaves the old binary. It writes `<binary>.update-pending.json` and ends with exit status 3,
which the supervisor (systemd's `SuccessExitStatus=3` with `Restart=always`, Docker's restart
policy) answers with a start. The first thing a start does is count itself in the marker; once
the server listens and its database is migrated, the marker goes. The fourth start without that
puts `.prev` back and ends with status 3 again, so the old version runs, with its own database.

**Native.** The server cannot and must not write `/opt/neopbx/bin` (the unit has
`ProtectSystem=strict`). The root unit runs the installed binary:
`neopbx-server update install --request --systemd-unit neopbx-server.service --sip-keeper-unit neopbx-sip-keeper.service`. It takes the
request once, downloads and checks the release itself next to the binary (it never trusts files
the server wrote, and never lets the server's account reach the download between its check and
the swap), swaps the binary the same way, restarts the unit and waits two minutes for `/api/health` to name
the new version. When it does not, it puts the old binary back and restarts again. After an
install it restarts the SIP keeper's unit too, only while the keeper holds no connection of a
signed-in app or web caller; it waits up to a minute for that, and otherwise the keeper keeps the binary before until the next update. A request for
a version that is not newer is refused. The request must be a regular file in the updates
folder. Neither the file nor that folder can be a symbolic link.

**The database.** Both kinds keep the SQLite database from before
([The database at an update](#the-database-at-an-update)).

**The native install's manager.** An update from the console swaps the server binary alone, so
`/opt/neopbx/neopbx.sh` stays the one of the release before (1.0.0's downloads from the registry
path that answers 403 since the organisation's rename). A release therefore looks at the script a
minute after each start. When its `VERSION` is older than the server's own release, the server
writes a request with the action `manager`, and the same root unit runs the installed binary, which
downloads `neopbx.sh` of its own version: the signature of `SHA256SUMS`, the release's manifest in
those sums, the script's SHA-256 and its `VERSION` have to check, or the old script stays and the
unit's log (`journalctl -u neopbx-update`) says why. The request only starts this: the version is the
binary's, the source comes from root's settings file, and nothing of the server's account is read or
run. The new script is written beside the old one, which only root can do, and renamed over it.
Nothing restarts. A failed try is repeated a day later. A script that is newer than the server, as
after a rollback, stays, and a build of main asks for nothing: no release has its script. An install
an admin asks for takes the place of a waiting request for the script. Asterisk and the units still
come with `sudo bash /opt/neopbx/neopbx.sh update --download`.

The outcome of the last install is `DATA_DIR/updates/result.json`; the root unit writes it
through a new file that never follows a link and gives it the data folder's owner, so the
server can read it. The Updates page shows it, and
the server writes it to the event log (`update.installed`, `update.rolled_back`,
`update.failed`) once.

## The database at an update

A release may change the database, and the version before refuses a database that is newer than
itself. So on a `native` and a `binary` install the new version leaves the SQLite database alone until
it has shown that it runs (`neopbx-server/dbupdate`, `serve_update.go`). This holds whoever swapped the
binary, 1.0.0's update service too, because the new version does it at its own first start:

1. It takes the data folder's lock, checks the disk for the database's size and 256 MB, and writes the
   database's log into its file. It gives the file a second name in `before-update.new`, or copies it
   there when the data folder is on another disk, and copies it to `neopbx.db.update`. Until step 4 it
   holds the write lock of `neopbx.db`: a command such as `neopbx local reset-password` gets an error then.
2. It migrates the copy and starts on it.
3. It asks its own `GET /api/health`. Everyone else gets 503 `update_unfinished` until step 4 is done, so
   an update service never takes a version for healthy whose database is not in place. A start that
   takes more than three minutes after the migrations ends itself.
4. It renames the copy over `neopbx.db`, then `before-update.new` to `before-update`. There the database
   from before stays, with its version, the time and the version that replaced it in `.version.json`. Only
   the server's user can open the folder. The copy of an earlier update goes. Then the server's jobs
   start.

15 seconds later, or at the next start, the server notes in `.version.json` that it runs on the new database
(`settled`). From then on nothing puts the old one back by itself: the version before may have run on the same
database for weeks since. The next update keeps a new one.

**How long it is kept.** The server deletes the database from before 14 days after the update came through,
since it still holds personal data that was deleted meanwhile. The Updates page says until when it stays.
After that `rollback --with-database` says that it is gone and points to the backups. The same holds for the
copy the VM image's manager makes; its Updates page then offers no way back any more.

A first start is one with migrations the database lacks, or of another version than the last one that ran
(`updates/ran.json`). Later starts copy nothing.

Whose database it is, its migrations say: a version opens one with as many migrations as it has itself, or
fewer, and refuses one with more. The server asks the older binary beside it (`.prev`) how many it has, with
`migrate --status` on an empty folder, which every release since 1.0.0 answers. When that version can't open
the database, it isn't its database. Then the start keeps no new copy, and the one from before stays.

What the version before finds when the new one does not come up:

| What happens | On the disk | What runs then |
|---|---|---|
| The start fails, or the server is stopped at any moment before step 4 | `neopbx.db` as it was; the copy is removed | The version before, with its database, once its binary is back |
| The process is killed or the power goes during the copy, the migration or the start | `neopbx.db` as it was, and a `neopbx.db.update` without meaning | Either version. The next start of 1.1.0 or newer removes the leftover; 1.0.0 lets it lie, and it may be deleted |
| The same, on 1.0.0 | Also `before-update.new`: a second name of `neopbx.db`, or its copy on another disk | As above; its inode is not the one of `neopbx.db`, so the next start of 1.1.0 or newer removes it |
| The power goes right after the rename | The new database, the one from before in `before-update.new` | The new version, which finishes step 4 |
| The version before was put back just as the new one's database came into place | The new database | The new version sees at its stop that its binary was replaced within the last 15 seconds, and renames the database back |
| No disk space | Nothing changed | The start ends and says how much it needs; the version before comes back |

Two states need a person:

- The new version was healthy, its database is in place, and it stops working for good before the update
  service has asked it, which it does every second. The version before then refuses the newer
  database. `sudo bash /opt/neopbx/neopbx.sh rollback --with-database` puts its own back.
- The power goes during an update to a version that does not start. After the boot nobody waits for that
  version any more, on a native install, and systemd starts it again and again. The database is
  still the one from before: `sudo bash /opt/neopbx/neopbx.sh rollback` goes back.

1.0.0's update service waits two minutes for the new version, the copy and the migration included. A
database too large for that brings 1.0.0 back unharmed; update with the new release's
`neopbx.sh update --download` then. From 1.1.0 on the service and `neopbx.sh update` wait longer for a
larger database.

From 1.1.0 on the Updates page, `neopbx-server update install` and `neopbx.sh update` check the disk
space first and change nothing when it is short. 1.0.0 does not: the new version ends at its
start, its reason is in `sudo bash /opt/neopbx/neopbx.sh logs server`, and 1.0.0 is back after two minutes.

With PostgreSQL there is no copy. The Updates page says so: make a backup first. The Docker install and
the VM image make no second copy either. Their managers make a backup, or their own copy, before
the new version starts, and it migrates the database in place.

### Ways through updates and rollbacks

"Fits" means that a version can open the database. A is the version before, B the newer one, and the copy is
the kept database of A.

| Where you are | Step | What happens |
|---|---|---|
| A runs | Update to B | B runs with all data. The copy is A's database from just before |
| A runs | Update to B, which does not come up | A runs with all data. The copy and the older binary from an earlier update are there as before |
| B runs, its database fits A (B brought no migration) | `rollback` | A runs with all data. The copy stays; the way forward keeps a new one |
| B runs, its database does not fit A | `rollback` | Nothing changes, the server is not stopped. The message names `rollback --with-database` and what is lost with it, or without a copy a backup |
| B runs | `rollback --with-database` | A runs with the copy, which is used up |
| B runs, A does not come up | Either rollback | B runs again with all its data, and the copy is there again |
| A is in place but down, the database is B's (`rollback` of 1.0.0's script or 1.1.0-rc.2's) | `rollback --with-database` | A runs with the copy; the binaries stay |
| The same | `rollback`, or an update to B or newer | B, or the newer one, runs with all data. The copy of A stays |
| A runs with its own newer data, the copy is from before a later update | `rollback --with-database` | Refused: A runs already |
| B runs, the copy's time is over | `rollback --with-database` | Refused: the copy is gone, a backup is the way |
| Any rollback, the power goes in the middle | The machine starts | The newer server with either database, or A with the copy. Each of them starts. The newest database lies beside unless it is the one in place |
| After that | `rollback --undo` | The newest database is back, with the server that opens it. It says since when the one in place ran and what goes with it, and sets that one aside |
| After that | Any command of the script | It says where the newest database lies, until when, and how to take it back. A command that changes something first finishes what the cut left of the binaries |
| B comes up only after the script gave up, and A does not say whether it opens the database | Update | B stays with all data. It kept no copy, and the message says so |

The same step twice gives the row for where the first one led. `install/test/native-walk.sh` walks every way of
up to four steps through the script, with a power cut before each change of a file, 1.0.0's own script, a server
that does not answer and a database on another disk. It fails when data is gone that the script had not named as
lost, and it carries out each command a message names. `dbupdate/walk_test.go` walks them through the server's
side with real databases, with days passing in between.

`rollback --with-database` writes a second copy of the kept database beside the server's while the server still
runs, so no server ever starts on the only one. Without room for a second copy it takes the only one, or refuses
when the database is on another disk. Then it stops the server and sets the newest database aside as
`neopbx.db.before-rollback-TIME`. The script removes that file once the version before has come up. When it does
not, the file is the database again.

Right before and after that the newer server's binary runs `way-back` (`subcommands_wayback.go`), as after a
restore ([backup.md](backup.md)): every sign-in and open link of the database put back ends, revoked API tokens
stay revoked, disabled accounts stay disabled and deleted ones come back disabled, and its audit log says who
went back. The Docker manager does the same with the update's image. When it fails, the way back goes on and the
script says to look through the accounts and tokens. `rollback --undo` does it with the database it takes back:
its sign-ins end, tokens revoked meanwhile stay revoked, and accounts disabled meanwhile stay disabled. An update that puts its own database back after a failure
does not do this. Passwords, roles and second factors are the ones from before the update.

No server removes it at a start, since after a cut it may be the only one with the newest data. It goes when
`rollback --undo` takes it back, or 14 days after the cut, by the server or the script's next run. 1.0.0 and
1.1.0-rc.2 don't know the name: while one of them runs after a cut, the file stays until the script runs again.
Don't use the name `neopbx.db.undo`: 1.1.0-rc.2 deletes that file at every start. The database that `--undo` puts
away ends in `.undone`. The script names it once, and it goes after 14 days in the same way.

`uninstall --purge` removes the data folder and nothing beside a database that lies outside it: the database
itself, what a rollback set aside there and `neopbx.db.back` stay.

Which version a database belongs to is in `updates/ran.json` too, for 1.1.0-rc.2: when that file doesn't name
rc.2, its start takes the database for the one of an older server beside it and drops the kept one. The
script therefore writes the version that starts into the file when the server beside it can't open the database,
and it never removes the file.

One command of the script that changes something runs at a time (`/run/neopbx-manager.lock`), and the console's
update service takes the same lock. When it is held, the second one changes nothing and says so. The update
services of 1.0.0 to 1.1.0-rc.2 don't take it: don't start the script while one of them installs an update.

Asking a kept database for its migrations writes nothing to it (`neopbx-server update migrations FILE`). When only
older servers are there, they get a copy to look at.

An update keeps the binary that lay beside the running one as `neopbx-server.older` until it is through. When the
update fails, that binary goes back, so a copy from an earlier update still has its server.

A start of the server that fails takes at least two seconds, and one after a crash waits a second first. systemd refuses
the sixth start of a unit within ten seconds for good, and the version before has to get one of them. From
1.1.0 on the update service clears that count before each restart.

A start on a database that a restore has just put in place is no update and makes no copy. A second
server on the same data folder does not start, because the first holds the folder's lock, and
`rollback --with-database` changes nothing while another process holds it. A standby server has its
own data folder and keeps its own copy. The SIP keeper does not open the database.

What a server wrote besides the database in the seconds of a start that did not get through, such as a
recording, has no entry in the database from before. The next version that starts notices this as after a
restore: it deletes no such file for a while and lists them in Settings, Backup.

## Calls during an update

An update of NeoPBX restarts the server, not Asterisk. Asterisk keeps every call up while the
server is away, and the new server takes the calls over within seconds of its start, so you can
update while people are on the phone. What callers notice:

- A call that talks goes on without a break. A held call stays held, and a recording goes on in
  the same file.
- A phone that rings keeps ringing. Its ring time counts from when it began, and what follows no
  answer (voicemail, the status rules) happens as without the update. A blind transfer whose target
  rings goes on the same way, and rings the transferrer again if nobody answers.
- A caller waiting in a queue keeps their place ([queues.md](queues.md#across-a-restart)).
- A parked call stays on its slot and comes back on time ([parking.md](parking.md#across-a-restart)).
- A conference goes on with everyone in it ([conferences.md](conferences.md#across-a-restart)).
- A caller in a menu, or in a call flow that plays to them or waits for their keys, hears the
  prompt again from its start and can press their key then ([ivr.md](ivr.md#across-a-restart),
  [call-flows.md](call-flows.md#across-a-restart)).
- A web caller call goes on through the SIP keeper ([web-caller.md](web-caller.md#across-a-server-restart-the-sip-keeper)).
- Emergency calls are always kept.

While the server is away, for a few seconds, a new call takes the failsafe: emergency calls go
out, and inbound calls ring the fallback. Keys a caller presses in that time are lost.

A call ends at an update only when it is in a call flow at a step that does something once (a
request, a lookup, a mail or message, a recording, speech), in a flow another flow runs, in a test
call of a draft, or in a flow whose variables hold more than 64 KB.

Asterisk itself is replaced only while no call is up. The Docker manager recreates it only then
(`update --force` does it anyway and ends the calls). The native install's update from the console
swaps the server alone. The VM image keeps the Asterisk build before while calls are up and takes the
new one with the next update (`asterisk_waits`). Web caller and app calls go on through the SIP keeper;
a server binary run by hand without a keeper beside it ends them at its restart, while desk phone
calls go on. The confirmation on the Updates page says this for the install it runs on
(`system.updates.install_message`, `install_native_message`, `install_appliance_message`).

An update that brings a new Asterisk installs it only while no call is up, and otherwise keeps the
old one until the next update ([install.md](install.md#update)); `--force` installs it anyway and
ends the calls. A restart of the machine ends every call, so leave operating system updates that
need one for a quiet hour.

## The daily check

With `NEOPBX_UPDATE_CHECK` on (saved `updates.check`), the server looks for a release five minutes
after its start and then once a day. A new version goes to the event log once
(`update.available`), and the system notifications mail it when the topic "Updates" is on
([system.md](system.md)).

## Routes and commands

| Route | Permission | What it does |
|---|---|---|
| `GET /api/system/updates` | `server.config` | The status without asking the source |
| `POST /api/system/updates/check` | `server.config` | Look for a release now |
| `POST /api/system/updates/install` | `server.config`, step-up | Install (binary) or request (native) |
| `DELETE /api/system/updates/request` | `server.config`, step-up | Take back a request the root unit has not taken |
| `POST /api/system/updates/go-back` | `server.config`, step-up | The VM image: back to the version before the last update, with its database |
| `POST /api/system/updates/upload` | `server.config`, step-up | The VM image: an update file (appliance bundle) for a machine without internet access |
| `GET`, `PUT /api/settings/updates` | `server.config`, step-up to change | The channel and the daily check |

The command line has `neopbx updates status|check|install|cancel|go-back|settings|set-settings`. On the
server machine: `neopbx-server update check`, `neopbx-server update status` and
`neopbx-server update install [VERSION]` for standalone binaries. For a native install use the console
or `sudo neopbx-server update install --systemd-unit neopbx-server.service [VERSION]` so the service
can roll back an unsuccessful start. Every install and request is in the audit log
(`update.installed`, `update.requested`, `update.request_cancelled`, `settings.updates_changed`,
and on the VM image `update.uploaded` and `update.go_back_requested`).

An audio port range that carries fewer calls at once than the enabled trunks' and bridges' call
limits add up to is named before an update gets busy: the Updates page shows it with both numbers
and a link to the range (`audio_ports_short` in `GET /api/system/updates`, null otherwise), and
`neopbx-server update status`, `update check` and `update install` print the same line. The Docker
and native install scripts print it at install, update and `status`; they read it from
`neopbx-server audio-ports`, which prints `carried=N` and `limits=M` from the saved settings and
the database.

## What workflows push to main

Changes come to main through a pull request. Four workflows also push a commit of their own: Version Bump
the next build's version, and Native pins, Sound packs and Speech engine the digests of what they published.
All four push with `.github/push-main.sh`. The next step, such as Docker publish after a bump, they start by hand
(`gh workflow run`).

- **The key.** A rule set for main cannot let the workflow token through, but it can let a deploy key
  through. The key with write access is the secret `MAIN_PUSH_KEY` of the environment `main-push`. Only the
  step that pushes reads it. Without the secret the push uses the workflow token. With a key that
  GitHub refuses the run fails, so the secret goes in only once the deploy key is in the repository.
- **The environment.** In the repository's Settings, Environments, `main-push` (a run makes it, without rules,
  the first time a job names it): Deployment branches and tags, Selected branches and tags, and add the
  branch `main` alone. Do that before the secret goes in, or a workflow of any branch could read it.
- **No workflow starts.** A push with a key starts workflows, one with the workflow token does not. So these
  commits have `[skip ci]` below their subject, and the script refuses one without it: a pin would start a
  bump, the bump a build, and the build the next pin. GitHub also skips the workflows of a pull request whose
  newest commit has that marker, and of a merge whose message has it. Leave it out of every other commit.
  Tag a release commit only: a tag on a bump or a pin may start nothing.

`.github/ci/test_ci.py` (`MainPush`) keeps these rules.

## Making a release

1. The owner makes the key once and keeps the private half secret:

   ```sh
   cd neopbx-server
   go run ./cmd/releasesign keygen -out /secure/folder
   ```

   `release-signing-key.pem` goes into the vault and into the secret `RELEASE_SIGNING_KEY` of the
   repository's environment `release`; `release-key.pub` replaces
   `neopbx-server/updater/release-key.pub`, and its PEM text goes into `RELEASE_KEY` in
   `install/install.sh`, in one pull request.
2. The environment `release` takes only tags, so only a release run on a tag can read the key. Set
   it up once, in the repository's Settings:
   1. Environments: `release`, or New environment with that name when it is not listed (a release
      run makes it, without rules, the first time a job names it).
   2. Deployment branches and tags: Selected branches and tags; add the tag rules `v*` and
      `desktop-v*`, and no branch.
   3. Environment secrets: add `RELEASE_SIGNING_KEY` with the content of
      `release-signing-key.pem`.
   4. Secrets and variables, Actions: delete the repository secret `RELEASE_SIGNING_KEY`.

   Only the jobs that name the environment read the key: in Release the key test and the signing
   job, in Desktop release the key test and the signing step on a tag push. `.github/ci/test_ci.py`
   (`ReleaseKey`) fails when any other job of any workflow names the secret.
3. A tag `vX.Y.Z` that names the version in `VERSION` starts the workflow Release. It refuses to
   go on without the secret in the environment or without the public key, builds both binaries
   with the Docker image's build, names the Docker images by digest in the release's
   `compose.yml`, signs with `releasesign sign`, checks with `releasesign verify` and publishes.
   Started again by hand, it runs on the tag: `gh workflow run release.yml --ref vX.Y.Z`.

Versions are year, release and fix. `27.1.0` is the first feature release of 2027, `27.1.1` a fix
for it and `27.2.0` the next feature release; 2028 starts at `28.1.0`. The server and the apps of a
release share the first two numbers, and each counts its own fixes. An app without changes skips a
release. The number does not say whether an update needs work from an admin:
[upgrade-notes.md](upgrade-notes.md) does.

How to cut a release:

1. Check that Native pins has run on main since the Asterisk recipe last changed:
   `install/release-native-pins.sh --check-asterisk` on main's head says
   `install/neopbx.sh pins Asterisk ..., this commit's recipe`. If it does not, run
   `gh workflow run native-pins.yml --ref main` and wait for its commit
   `chore: pin the native install to ...`. The release's `neopbx.sh` keeps main's Asterisk pins,
   so a release commit made before that commit is refused: Release stops in its first job with
   the same message, and the version has to be released again from a newer release commit with
   the next version (`.github/release-commit.sh` builds no version twice).
2. Make the release's pull request (step 3 says what is in it) and run everything on its branch:

   ```sh
   gh workflow run ci.yml --ref <release branch>
   ```

   The release waits until this run is green. The pull request's own checks are not enough, and
   neither is main's run: a merge leaves out the native engine on macOS and iOS and the car and
   telecom packages on iOS, which run here and at night only. When main moved on after the run, merge
   it into the branch and run everything again. `desktop-calls` can fail by chance (#785): read its
   log, then start that job again. "docker install from start to end" stops in its first seconds when
   GitHub's runner holds port 443 or 80 itself: start it again too, since only this run and the night
   insist on those ports.
3. Merge nothing else until the tag is pushed. Merge the pull request that runs
   `go -C neopbx-server run ./cmd/repotool bump-version --set X.Y.Z` (or `X.Y.Z-rc.N` for a
   pre-release; `--release` in place of `--set X.Y.Z` takes the next feature release) and fills the
   version's section in `CHANGELOG.md`. `--set` refuses any other pre-release name: `beta` sorts below main's `dev` builds of the same version, so no server
   would be offered it. Its squashed commit's subject is
   `chore: release X.Y.Z`: Version bump keeps that commit's version, and starts Docker publish for
   it while it is main's head. It does that only when the subject names exactly the commit's
   `VERSION`, that is a release or a release candidate (`X.Y.Z` or `X.Y.Z-rc.N`), `CHANGELOG.md` has
   text in its section, and the registry has no image of that version yet
   (`.github/release-commit.sh`).
4. Wait until Docker publish has ended: it pushes `ghcr.io/neo-stk/neopbx:X.Y.Z` and the native
   install's `X.Y.Z-linux-amd64` and `-arm64` for that commit. Native pins then pushes
   `chore: pin the native install to X.Y.Z` on top; that commit is not the release's.
5. Tag the release commit, not main's head: `git tag vX.Y.Z <release commit>` and
   `git push origin vX.Y.Z`.

Release then checks:
- the signing key against `release-key.pub`, that `CHANGELOG.md` has the version's section, and
  that `install/neopbx.sh` pins the Asterisk recipe of the tag's commit, at once;
- that each binary it built is, byte for byte, the one Docker publish pushed for the commit
  (`install/release-native-pins.sh --check-binary`), as soon as it is built. For arm64 a difference
  only shows as a failed step and the release goes on, until one release has shown the two equal;
- that the server's image carries the tag's commit as its revision on both platforms
  (`install/release-images.sh`), and that Asterisk's image for the recipe is there, within ten
  minutes, otherwise it stops and says which commit the image was built from. Asterisk's image
  follows the recipe, which Asterisk build publishes on main.

The release's `neopbx.sh` pins the release's own server build (`install/release-native-pins.sh`),
so `install.sh --native --release X.Y.Z` installs that version. The release notes are the version's
section of `CHANGELOG.md`. A version with a suffix (`1.0.0-rc.1`) is published as a pre-release:
only servers on the `prerelease` update channel are offered it. A server on the stable channel
goes by the signed manifest, not by how GitHub lists the release: a version with a suffix is never
offered there, and a release whose manifest says pre-release is an error, as a changed manifest is.

Two builds of one commit with `docker/Dockerfile` give the same binary: `BUILD_DATE` is the commit's
time and also the time of every embedded file, the web app's version is a hash of its sources
(`web-ui/vite-plugins/version.ts`), and `-trimpath` keeps folder names out. To check it, build
`--target binary` twice with `--no-cache`, in two folders, with the same `COMMIT` and `BUILD_DATE`,
and compare the SHA-256.

After the release, the next push to main moves `VERSION` to a build below the next release:
`1.0.0-rc.1.dev.1` after `1.0.0-rc.1`, `1.0.1-dev.1` after `1.0.0`. So every release is newer than
the builds before it, and a release's image tags are its own.

`releasesign verify -dir DIST -key release-key.pub` checks a release folder the way the server and
the installer do.

### A release and the tests

The organisation has 60 GitHub runners at once for all its repositories, 5 of them macOS, and their
queue knows no priority. Three things keep a release from waiting behind tests:

- A pull request takes about ten runners. A full run takes about 40 at its start: its slow jobs
  share lanes (`LANES` in `.github/ci/jobs.py`).
- The workflow Release, and Docker publish for a release commit, cancel the runs of CI for pull
  requests first and start them again at the end (`.github/release-room.sh`).
- That job needs a runner itself. When the queue is long already, set the repository variable
  `PR_RUNS_PAUSED` to `true` and cancel the waiting runs before the release commit is merged:
  pull requests then start no job until the variable is gone.

## Tests

- `updater/updater_test.go`: signatures from another key and changed manifests are refused, the
  channel picks the right release, a replaced binary and a binary naming another version are
  refused, the swap keeps `.prev`, the fourth start rolls back, `Ready` ends the update, the
  root install puts the old binary back when the new one does not answer. The release source is
  `updater/updatertest`, a fake of GitHub's API with releases signed by a test key.
- `dbupdate/dbupdate_test.go`, `serve_update_test.go`: a start that ends at each of the steps leaves the
  version before its own database, the next start tidies up, a kept database is never put back over
  one it does not belong to, and nobody writes to the old database during the start.
- `updater/room_test.go`: without room for the copy nothing is swapped, requested or restarted.
- `updater/manager_test.go`: only an older script of a native install is asked for, an admin's
  request comes first, and a changed script, changed sums and another release's signed sums leave
  the old script in place.
- `cmd/releasesign`: the signed folder passes `verify`, a changed file fails it, and openssl
  accepts the `SHA256SUMS` signature (what the installer runs).
- `console/sysadmin_updates_routes_test.go`: the routes, the request of a native install, the
  Docker command, a refused signature, the permissions.
- `install/test/release.sh`: the installer's signature and checksum checks, that it carries
  the server's key, that `install/release-images.sh` takes only images built from the tag's commit
  for both platforms, and that `install/pin-digests.sh` names the server's and Asterisk's images by
  digest in a release's `compose.yml`, and that `install/release-tarballs.sh` saves both images
  for both architectures by those digests and refuses a tarball that holds another image, another
  tag or nothing, in steps that run before the workflow signs; skopeo runs by digest and sees
  only an empty folder of its own.
- `install/test/unit.sh`: `--images-from` checks the tarballs against a release's signed
  `SHA256SUMS` and loads only the copies it checked, so a file changed or added afterwards does
  not load. It stops on a tarball the sums don't name or that doesn't match them, on a bad or
  missing signature, on another release's `compose.yml`, and without `SHA256SUMS` unless
  `--load-unchecked-images` is given.

## The desktop app

The desktop app ships for Windows on x64 and on ARM64 (an installer for one person and an MSI for every
person on the computer), macOS (one disk image for Apple silicon and Intel) and Linux (deb, rpm and AppImage). The
app checks its own releases the same way:
a GitHub release tagged `desktop-vX.Y.Z` with `manifest.json` (product `neopbx-desktop`, one
file per package with `os`, `arch`, `size_bytes` and `sha256`) and `manifest.json.sig`, signed
with the same release key. The app carries a copy of `neopbx-server/updater/release-key.pub` in
`apps/mobile/lib/features/desktop/updates/release_key.dart`; a test keeps the two equal. Without
a key, a signature that does not check, a manifest for another version or a download that does
not match, it installs nothing. It installs only when no call runs (docs/mobile.md).


A tag `desktop-vX.Y.Z` on a commit of main starts the workflow Desktop release
(`.github/workflows/desktop-release.yml`); a tag on any other commit is refused. Each system builds in
a job of its own (`.github/workflows/desktop-release-build.yml`, no secrets): Windows (installer and
MSI, on x64 and on ARM64), macOS (disk image, signed in the job after it) and Linux (deb, rpm, AppImage), with that
version as build name and
`NEOPBX_VERSION` (`apps/mobile/tool/desktop_release_build.sh`). Each job prints its packages' SHA-256
sums as its output. The sign job takes each system's artifact by its name and checks it with
`apps/mobile/tool/desktop_release_check.sh`: exactly that system's packages (`releasesign
desktop-names`), with the sums its job printed. Only then does it write and sign the manifest with
`releasesign desktop`, which needs the full set of the systems that ship (`desktopShipped`: four packages
for Windows, three for Linux and the disk image) and nothing else, and check it with
`releasesign desktop-verify` against the public key the app carries. The job publish then compares
the files with the sums the sign job printed and publishes the release. Its token alone may write to
the repository; it runs on a tag only and has no code of the repository. The
release is not marked as the repo's latest; that stays the server's. The workflow refuses to go on
without the secret `RELEASE_SIGNING_KEY` of the environment `release`, which only the key test and the
signing step read, on a tag push. `.github/ci/test_ci.py` keeps these rules. A build fails when the helper in it
(`neopbx-fax-printer`) takes updates signed with a test key, as the CI's packages do.

Each installer writes the package's kind next to the program (`package-kind`, `appimage` inside the
AppImage), which tells the app which package of the release to take. An AppImage replaces its own file
(`APPIMAGE`) only while the program runs from that image.

A desktop release shares year and release with the server's: `desktop-v27.1.0` and
`desktop-v27.1.1` go with `v27.1.0` and with every fix of it. A release candidate (`desktop-vX.Y.Z-rc.N`) is a pre-release: its
GitHub release and its signed manifest say so, and only the updater's pre-release channel offers it, so
a stable install never gets one. An installed candidate on the stable channel takes the release of the
same version once it is out. The files carry the whole version; each package format has its own form of
it: deb and rpm `X.Y.Z~rc.N`, which sorts before `X.Y.Z`. Windows Installer takes numbers only, so the
MSI and the installer's file version say `X.Y.Z`, and the MSI of the release replaces the candidate's
of the same `X.Y.Z`. The app itself shows the whole version.

Started by hand (Run workflow, a version to try), the same workflow is a dry run: the same build,
signed with a key made for the run and checked with it, kept as the artifact `desktop-release`.
Nothing is tagged, signed with the release key or published.

`releasesign desktop-verify -dir DIST -key release-key.pub -version X.Y.Z` checks a desktop release
folder the way the app does.

### macOS

Two jobs of `.github/workflows/desktop-release.yml` make the disk image:

1. **macos / packages** builds `neopbx-desktop-X.Y.Z-macos-universal.dmg` without any secret and prints its
   SHA-256.
2. **macOS (signed)** compares that sum, then signs every program in the app with our Developer ID and the
   hardened runtime, has Apple notarise the app and the image, and staples both (`apps/mobile/tool/mac_sign.sh`).
   It then checks the result as a Mac would (`spctl`, `stapler`), and prints its sum for the sign job.

Its four secrets belong in the environment `release`, which takes only tags:

| Secret | What it is |
|---|---|
| `MACOS_P12_BASE64` | The certificate Developer ID Application with its key, as a PKCS12 file in base64 |
| `MACOS_P12_PASSWORD` | That file's password |
| `MACOS_CODESIGN_IDENTITY` | The certificate's SHA-1 fingerprint |
| `MACOS_NOTARIZE_JSON` | The App Store Connect key for the notary service, in the form `rcodesign encode-app-store-connect-api-key` writes |

Without them, or when Apple does not notarise it, the job fails and nothing is published. A dry run signs
for the runner only: all but Apple's part.

The app installs an update itself when the person may change the folder it is in, which an administrator may
for Applications. The helper beside the app (`neopbx-fax-printer update helper --kind dmg`,
`update_mac.go`):

1. checks the signed list beside the image itself, and refuses an image the list doesn't name and a version that
   isn't newer than the one that runs. It then takes the new app out of the image into a folder beside the old one,
   and refuses it when it isn't NeoPBX, isn't signed by our team or has another version than announced. Nothing was
   changed until then;
2. waits until the app has ended. A call or a fax that begins meanwhile cancels the update;
3. lets the two apps change places in one step and starts the new one;
4. deletes the old one once the new one has started. When the new one crashes, or doesn't show within 90
   seconds that it runs, the old one comes back and starts, and Settings says that the update failed.

Without the right to change the folder, Settings says that the version is out and that an administrator
installs it. An app that runs from its disk image or from Downloads asks to be moved to Applications first.

### Windows

Two kinds of jobs of `.github/workflows/desktop-release.yml` make the installer and the MSI, for x64 and ARM64:

1. **windows / packages** and **windows-arm64 / packages** build the programs, each on a computer with that
   processor, without any secret, and print the SHA-256 of the archive that holds them.
2. **Windows (signed)** compares those sums, then signs every program and library that has no signature yet,
   and the uninstaller, packs them (`apps/mobile/tool/package_windows.sh`) and signs the installer and the MSI.
   Microsoft's own libraries keep their signature. `apps/mobile/tool/windows_signed.ps1` then checks every file.

It signs with Azure Artifact Signing (`.github/actions/sign-windows`), as `Rath & Blume GbR`, with Microsoft's
timestamp, so a signature stays valid after its certificate ended. Its three secrets belong in the environment
`release`, which takes only tags: `AZURE_TENANT_ID`, `AZURE_CLIENT_ID` and `AZURE_CLIENT_SECRET`. Without them
the job fails and nothing is published. A dry run signs with a certificate made for the run: all but Azure's
part.

The app's updater and its helper look at the signed list and the file's SHA-256, not at who signed the file. So a version from
before the packages were signed takes a signed one. CI's Windows package test updates the installer and the MSI
from unsigned to signed.

### The Android app

The Android app comes with the desktop release, under the same tag: `neopbx-android-X.Y.Z-arm64.apk` for
Android 9 and later on 64-bit ARM phones, and a list of its own, `android-manifest.json` with
`android-manifest.json.sig`. No desktop app reads that list, and the Android app reads no other. It has the
fields of `manifest.json` with the product `neopbx-android`, and also `package` (`org.neopbx.app`),
`certificate_sha256` and, per file, `version_code`.

The version code is Android's own number of a version, and an update needs a higher one:
(major × 10000 + minor × 100 + patch) × 1000, plus N for `-rc.N` and 900 for the release itself. 27.1.0 is
270100900. 901 to 999 are free for a store's builds of the same version. A build that is no release has the
version code 1, below every release's.

Two jobs of `.github/workflows/desktop-release.yml` make it:

1. **Android app (unsigned)** builds it with `apps/mobile/tool/android_release_build.sh`, without any secret,
   and prints its SHA-256.
2. **Android app (signed)** checks out nothing and runs only the runner's own tools: it compares the sum, signs
   with the secrets `ANDROID_SIGNING_KEYSTORE` (a PKCS12 file in base64, alias `neopbx`) and
   `ANDROID_SIGNING_PASSWORD`, and compares the APK's certificate with
   `neopbx-server/cmd/releasesign/android-certificate.txt`.

Both secrets belong in the environment `release`, which takes only tags, like the release key (step 2 of
[Making a release](#making-a-release)), and not in the repository's own secrets.

The sign job reads the certificate from the APK again before it signs `android-manifest.json` with the release
key (`releasesign android`, `releasesign android-verify`). Without the secrets, or when one of the two jobs
fails, the release goes out without an APK, and its text says so. A dry run signs with a key made for the run.
`.github/ci/test_ci.py` keeps these rules.

Android takes an update only with the certificate of the installed app. When the key is lost, every person has
to remove the app and install it anew, so the key is in the vault, and the certificate's SHA-256 is in the
repository and in the app.

How the app looks for updates and installs them: [mobile.md](mobile.md#updates-of-the-apk-from-github).

#### Google's developer verification

As of 27 December 2026. Google is starting to let certified Android devices install only apps whose developer is
registered with Google.

- An APK from GitHub installs in Germany, Austria and Switzerland as before. So far only apps from seven app
  stores in Brazil, Indonesia, Singapore and Thailand are checked, since 30 September 2026.
- The worldwide rollout begins in January 2027 with these stores and then covers "all installation sources" in
  all countries "over several months". Google names no date per country
  ([Google, 19 November 2026](https://developer.android.com/blog/posts/android-developer-verification-2027)).
- From then on an app that is not registered neither installs nor updates
  ([Google's answers](https://developer.android.com/developer-verification/guides/faq)), unless the person turned
  on **Allow apps from unverified developers** in the phone's developer options, which takes a day
  ([Android Help](https://support.google.com/android/answer/17588095)).
- Apps a device management installs on managed devices are not checked.
- NeoPBX is not registered yet. It takes an account in the Android Developer Console for the company, and then
  the package name with the certificate above.

When Android refuses an update for this reason, the app says so and names the developer options.

### Installing a package

- Windows: the installer and the MSI are signed by Rath & Blume GbR, and the MSI's administrator prompt names
  that publisher. SmartScreen can still warn ("Windows protected your PC") while a release is new and few people
  have downloaded it. **More info** then shows the publisher, and **Run anyway** installs it.
- macOS: the disk image is signed and notarised and opens without a warning.
- Linux: the deb and rpm are not signed by a repository key. `apt install ./neopbx-desktop-*.deb` and
  `dnf install ./neopbx-desktop-*.rpm` install a downloaded file without asking for one. The AppImage
  needs `chmod +x` before its first start.

Each file's SHA-256 is beside it on the release page and in its `manifest.json`. To check a download:

```sh
sha256sum neopbx-desktop-1.0.0-linux-amd64.deb
Get-FileHash .\neopbx-desktop-1.0.0-windows-x64.exe -Algorithm SHA256
```

The app's updater checks the same sums itself against the signed manifest before it installs an
update.
