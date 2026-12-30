# The NeoPBX VM image

NeoPBX also comes as a ready virtual machine: import it into Proxmox VE, VMware, Hyper-V or
VirtualBox, start it, open the address its screen shows, and make the owner account. Nobody needs
a shell for the daily work: updates of NeoPBX and of the system, backups and certificates are
handled in the web console.

The first part of this page is for admins who run the appliance, the second for people who
work on it. The image is not a fourth way to run NeoPBX: inside is the native install of
[install.md](install.md#the-native-install), on Debian 13, plus a few files of the appliance's own.

## For admins

### The files

Each release carries the image in four formats, built from the same disk, and the list of the
Debian packages in it. The release's signed `SHA256SUMS` has the SHA-256 of each:

| File | For |
|---|---|
| `neopbx-VERSION-amd64.qcow2` | Proxmox VE, KVM, libvirt, OpenStack |
| `neopbx-VERSION-amd64.ova` | VMware ESXi and Workstation, VirtualBox |
| `neopbx-VERSION-amd64.vhdx.zip` | Hyper-V, generation 2; unpack the VHDX from it first |
| `neopbx-VERSION-amd64.raw.xz` | Anything that takes a raw disk; unpack it with `xz -d` |
| `neopbx-VERSION-amd64.packages.txt` | Each Debian package in the image with its version, one per line |

Each release on GitHub has these files. For a build of main, build the image from a checkout (see
[Building the image](#building-the-image)).

Check a download before you import it: the signature of the release's `SHA256SUMS` with the
[release key](updates.md) (saved as `release-key.pub`), then the files against it:

```sh
openssl pkeyutl -verify -pubin -inkey release-key.pub -rawin -in SHA256SUMS -sigfile SHA256SUMS.sig
sha256sum -c SHA256SUMS --ignore-missing
```

The virtual machine needs 2 CPUs, 4 GB of memory and the disk of the image (32 GB, thin: it takes
about 2 GB on the host until NeoPBX stores more). Give it one network card in the network of the
phones. It uses UEFI or BIOS, whichever the hypervisor offers.

### Import

**Proxmox VE.** Make a VM without a disk (OS: "Do not use any media", machine q35, the CPU type
`host` or `x86-64-v2-AES`, a VirtIO network card), then import the disk on the host and make it
the boot disk:

```sh
qm disk import 120 neopbx-VERSION-amd64.qcow2 local-lvm
qm set 120 --scsihw virtio-scsi-single --scsi0 local-lvm:vm-120-disk-0,discard=on --boot order=scsi0
qm start 120
```

**VMware ESXi and Workstation.** "Deploy a virtual machine from an OVF or OVA file" (ESXi) or
File > Open (Workstation), pick the OVA, choose the network. The machine has an LSI Logic disk
controller and an E1000 network card.

**VirtualBox.** File > Import Appliance, pick the OVA. Set the network card to "Bridged Adapter"
so phones reach the VM; NAT hides it from the network.

**Hyper-V.** New > Virtual Machine, generation 2, 4096 MB of startup memory, a virtual switch with
the phones' network, "Use an existing virtual hard disk" with the VHDX unpacked from the `.vhdx.zip`. Before the first start, in
the VM's settings under Security, set the Secure Boot template to "Microsoft UEFI Certificate
Authority": Debian starts through the shim that Microsoft signs with that authority.

**Other hypervisors.** Unpack the raw image and write it to the VM's disk, or convert it with
`qemu-img convert`.

### The first start

The VM gets its address by DHCP. The first start takes a minute longer than later ones: the
appliance grows its file system to the disk, and NeoPBX makes its secret, its keys and a
self-signed certificate, which belong to this VM alone.

Then the VM's screen shows:

```
  NeoPBX 0.1.0

  Open NeoPBX in a browser:

    https://192.168.1.20

  Setup code for the first owner:  K7QM-4XPD

  Server: running    Asterisk: running
  Time zone: Etc/UTC    Host name: neopbx

  Press Enter for the menu.
```

Open the address. The browser warns about the certificate once: it is the VM's own until you set
a host name and Let's Encrypt in the console ([install.md](install.md#https)). The first-run page
asks for the company name, the owner's account and the setup code from the screen. The code
keeps someone else on the network from making the owner account first; it is gone once the owner
exists.

There is no default password anywhere. The system's `root` account has no password, no other
account can sign in, and SSH is off.

### SSH

SSH stays off until someone switches it on under Admin > Settings > Backup and updates, on the
System page (tab Updates, section SSH). Paste one or more public keys, one per line as in
`authorized_keys`. SSH then lets in the account `admin` with those keys, and `admin` may use
`sudo` without a password: whoever holds one of the keys has root on the VM. Root itself and
passwords never get in.

Switching on takes the permission `server.ssh`, which only the owner holds by default (a role can
be given it in the role editor), and a browser session with a step-up: an API token or an app
sign-in cannot switch SSH on. Switching off takes `server.config` and works with a token too
(`neopbx ssh off`). The audit log records each request with the keys' fingerprints, and no
request goes out without its entry; the root unit's result is recorded too (`system.ssh_applied`
or `system.ssh_failed`).

The server only writes the request. The root unit `neopbx-appliance-ssh.service` checks the keys
again and makes `admin`. It writes the keys to `/etc/ssh/neopbx-authorized-keys/admin`, which only
root may change, and starts `ssh.service`. The page shows the result within seconds. Keys with
options (`command=`, `from=`), DSA keys, RSA keys below 2048 bits and more than 10 keys are
refused. Switching off, on the page or on the VM's screen (menu, Switch SSH off, always there),
stops SSH, removes the keys and the sudo rule, locks `admin` and ends its sessions. It does not
undo what was done as root while SSH was on. The screen asks the system whether SSH is on (sshd
running, or keys in root's file), not a file the server could write.

### The VM's screen

Enter on the VM's screen opens a menu. It asks for nothing secret, and whoever sees the VM's
screen controls the VM anyway.

| Entry | What it does |
|---|---|
| Network | DHCP, or a fixed address with prefix length, gateway and DNS servers. The change applies at once. |
| Time zone | The system's time zone, such as `Europe/Berlin`. The window for security updates follows it. The time zone NeoPBX shows in the console is its own setting (Settings > Server). |
| New password for an account | A new random password for the user name you enter, shown once on the screen. Every session of the account ends. Use it when the owner is locked out. For an owner who signs in through a provider or the directory it asks first whether they are to sign in with a password here from now on ([identity.md](identity.md#an-owner-who-cannot-sign-in-there)). |
| Switch SSH off | Always there; the screen says when SSH is on. Switching it on again happens in the console. |
| Restart, Shut down | After asking. Calls that are up end. |

The screen refreshes every 30 seconds, so an address that arrives later shows by itself.

The screen speaks the console's default language (Settings > General), which it reads again at
each refresh. Its texts come from the console's language files through `neopbx local texts`. The
VM's text console draws Latin, Cyrillic and Greek letters (the font Uni2), so in Arabic, Hindi,
Japanese, Korean, Thai, Vietnamese and both Chinese the screen stays English. Before the server
has started once, it is English too.

### Updates of NeoPBX

Under Admin > Settings > Backup and updates, the System page (tab Updates) shows the running version, the
newest release of the channel (stable, or prerelease for release candidates too), and a link to
what changed. **Install** installs it after a step-up:

1. The server asks the appliance's root unit for the version. The unit downloads the release's
   appliance bundle, checks its signature with the key compiled into the running NeoPBX, and
   refuses it when anything does not match.
2. It makes a backup in the backup folder and keeps a copy of the database. Only the three newest
   backups made before an update stay; the others of that kind are removed.
3. It installs the bundle with the native manager: the new server, the new Asterisk build when it
   changed and no call is up, the sound packs, and the appliance's own files.
4. It waits until the new server answers as the new version and is connected to Asterisk. When it
   does not within four minutes, it puts the old server and the database copy back and starts it
   again: a failed update rolls back by itself.

Before the download, and again once the bundle is unpacked, the unit checks the free disk space:
room for the bundle and its unpacked files, two copies of the database (the backup and the
manager's copy) and 512 MB to spare. When it is short, the update stops before it changes anything
and the page says how much was free and how much it needed. The manager checks once more before it
copies the database; when the copy cannot be made, it starts the server it stopped again and ends.

When the new server runs but a later step does not finish (the new Asterisk build does not start
and the one before is put back, or the appliance's own files of the new version do not go in), the
page shows the update as installed with a warning that a step did not finish, and the update
service's log (`journalctl -u neopbx-update`) says which. When calls are up, Asterisk keeps the
build before and the page says it takes the new one with the next update.

The page shows each step while it runs. The steps are written to a file the root unit keeps, so
the page picks them up again after the server's own restart. The outcome goes to the event log
(update installed, rolled back or failed), and to the system notification mails when the topic
Updates is on.

**Go back** on the same page puts the version before the last update back, together with the
database as it was before that update. Changes made since the update are lost, and the page says
so before it asks for the step-up. When the update also brought a new Asterisk build, the build
before comes back too; while calls are up, Go back changes nothing and says so, so try it again once
the calls are over. The page offers it for 14 days after
the update; then the server deletes the database from before.

Who may: accounts with the permission `server.config` (the owner and system admins), always with
a step-up. Every install, rollback and upload is in the audit log.

**What the check sends.** With the daily check on (the default), the server asks GitHub's API for
the releases of `neo-stk/neopbx` once a day: one request for the list, and for a newer release
its manifest and signature. Nothing else goes out: no instance id, no counts, no version in the
request. Settings > Backup and updates switches the daily check off; the page then looks only when
someone presses **Check now**. `NEOPBX_UPDATE_SOURCE` points the check at another server, such as
a mirror inside the company.

**Without internet access.** Download the bundle `neopbx-appliance-VERSION-linux-amd64.tar` on
another machine and upload it on the same page (**Upload an update**). The server checks its
signature before it takes it, and the root unit checks it again before it installs it.

### Updates of the system

Debian's security updates install by themselves every night in the update window, by default
from 03:00 to 06:00 in the VM's time zone (unattended-upgrades, security archive only); they start
in the window's first hour. When one needs a restart, for a new kernel, the VM restarts in the same
window, but only once no call is up: the root unit `neopbx-appliance-os-restart.timer` asks
Asterisk every five minutes (`core show calls`) and restarts the VM when it has no call up, an
emergency call included. It asks twice, five seconds apart, and restarts right after the second
answer; a call that starts in those few seconds ends with the restart. It also waits while the
system's updates run and while NeoPBX updates itself (the update the console or `neopbx updates install`
asked for). When calls stay up the whole window, or Asterisk does not answer, the restart waits for
the next window, and the console says why. unattended-upgrades itself never restarts the VM.

Once the server is back, the audit log has `system.restarted_for_updates` by "the VM's root unit",
with the packages that needed the restart, since when it was needed and how long it waited, and
the System page shows the last restart for updates.

The console shows the system under Admin > Settings > Backup and updates, on the System page (tab
Updates, section System updates): the waiting updates and how many of them are security updates,
since when the oldest security update waits, the last run, a waiting restart, for which packages,
since when and why it still waits, whether the clock is synced, and the journal's size. A root timer
(`neopbx-appliance-os-status.timer`) reads them two minutes after a start and every 15 minutes,
keeps them in its own folder `/var/lib/neopbx-appliance/os` and writes the console's copy from there.
The list names the first 300 updates, security updates and the oldest first; the counts cover all.
The window's start shown is the one systemd's timer has in effect.
The same section sets the hour the window starts, how many hours it lasts (1 to 8) and whether the
VM may restart in it (off: a restart waits for someone to restart the VM); with `server.config`
and a step-up, or `neopbx os set`. The server only writes the request; the root unit `neopbx-appliance-os.service`
checks it again and writes the window into files of its own, which an update leaves alone; the
window's drop-in `zz-neopbx-window-set.conf` sorts after the image's `neopbx-window.conf`, so
systemd takes it. Root reads what the server's account can write only as a regular file, never
through a link and never a FIFO. Each
change is in the audit log.

### What the appliance looks after

| What | How |
|---|---|
| Disk space | The server's disk watcher writes `storage.low` below 15 % free and `storage.full` below 5 % to the event log and mails them ([system.md](system.md#storage-and-retention)). The appliance grows its file system to the disk at every start: make the disk bigger in the hypervisor and restart the VM. |
| The clock | systemd-timesyncd sets it from Debian's NTP pool (`debian.pool.ntp.org`); phones, certificates and sign-in codes need the right time. |
| Certificates | The server's own: a self-signed one, or Let's Encrypt once a host name is set, renewed 30 days before the end ([certificates.md](certificates.md)). |
| Backups | The server's schedule and targets ([backup.md](backup.md)). A backup only on the VM's own disk is lost with the VM: set a target outside it (SMB, SFTP, FTP, S3 or a folder on a mounted drive). |
| Logs | The journal keeps at most 10 % of the file system; Asterisk writes no log files ([install.md](install.md#the-units)). |
| Security updates | See above. |

Admin Home names what the VM's own system needs, under what needs attention, linking to the
System page:

| Item | When |
|---|---|
| `appliance_security_updates` | Security updates have waited more than three days: the window does not run or the install fails |
| `appliance_restart_waiting` | An update needs a restart and the VM may not restart by itself, or it has waited through more than three windows because calls were up |
| `appliance_clock_not_synced` | The clock is not synced to a time server |
| `appliance_backup_on_vm_only` | No backup target is set up outside the VM |
| `appliance_update_rolled_back` | The last update of NeoPBX rolled back |

Each goes once its cause does. The disk, certificates and failed or overdue backups show there
through the server's own items.

### Moving, resizing, restoring

- **Bigger disk.** Grow the disk in the hypervisor, restart the VM. The appliance grows the
  partition and the file system at the start.
- **Another host.** Shut the VM down, move or export it with the hypervisor's tools, start it
  there. The network file matches every Ethernet card by type, so a new card with a new MAC
  address gets an address by DHCP again (or the fixed address set before).
- **Restore into a new VM.** Import a fresh image of the same or a newer version, make an owner
  on the first-run page (any name; the restore replaces it), then Settings > Backups > Upload a
  backup and restore it. A backup with its keys (passphrase) brings the server's secret along, so
  the second factors and stored passwords keep working ([backup.md](backup.md#restore)).

### When it does not start

- **The screen shows no address.** The VM has no DHCP answer: check the network card's network
  in the hypervisor, or set a fixed address in the menu (Network).
- **The address does not answer.** The screen says whether the server and Asterisk run. A server
  that does not run comes back by itself within seconds; when it stays down, restart the VM.
- **Hyper-V stops at "No operating system was loaded".** The Secure Boot template is "Microsoft
  Windows": set it to "Microsoft UEFI Certificate Authority".
- **VirtualBox or VMware shows nothing after GRUB.** Use the OVA's settings as they are
  (BIOS firmware, LSI Logic controller).
- **Locked out of the console.** Menu, New password for an account, with the owner's user name.
- **Anything else.** Switch [SSH](#ssh) on in the console, or boot the VM's rescue mode from the
  hypervisor's console, and read the logs:
  `journalctl -u neopbx-server -u neopbx-asterisk -u neopbx-update`.

### Not there yet

- The release itself: the Release workflow building, signing and attaching the images and the
  update bundle (#821).

## For developers

### Decisions

| Topic | Chosen | Not chosen, and why |
|---|---|---|
| Base | Debian 13's generic cloud image, pinned by build and SHA-512, and its packages from Debian's archive as snapshot.debian.org kept it at a set time, so two builds of one commit hold the same packages (`appliance/base.env`); the VM's own updates come from the live archive | Ubuntu 24.04 LTS: also supported by the native install, but larger, with snap and cloud tooling the appliance removes. Debian's image is what the Asterisk image builds on. The "generic" image over "genericcloud": its kernel drives the disks and cards of VMware, Hyper-V and VirtualBox. |
| What runs inside | The native install (`install/neopbx.sh`) | The Docker install: its updates and rollbacks are image swaps, but in a VM it adds an engine to patch, a second copy of every layer on the disk, and the console cannot update it today (the page only shows the command). The native install has the console's update path through a root unit, a rollback with the database copy, journald, the units' sandbox and the same server and Asterisk builds. |
| Build | QEMU boots Debian's image once with a seed disk; cloud-init runs `appliance/provision.sh`, which runs the native installer and removes everything of one machine, then cloud-init itself; `qemu-img` converts | Packer: its licence is no longer open source, and it adds a plugin download. mkosi: builds from packages without booting, but its configuration changes between versions and the runners ship an old one. debootstrap by hand: we would own the partitions and the boot loader. |
| Formats | qcow2, OVA (streamOptimized VMDK, LSI Logic, E1000, BIOS), VHDX (dynamic, zipped in a release because it passes 2 GiB), raw.xz | VMDK alone (VirtualBox and VMware take the OVA), a Vagrant box (not for this audience). |
| Checks of a download | `SHA256SUMS`, signed with the release key (P60) | A second key for images: one key is easier to keep. |
| First start | DHCP on every Ethernet port (systemd-networkd), the screen on tty1 with the address and a setup code, the first-run page in the browser asks for the code | An open first-run page (whoever comes first becomes owner), a default password (forbidden), cloud-init at every start (it would own the network and SSH keys; admins of Proxmox's cloud-init drive set the network on the screen instead). |
| Root access | `root` locked, no user, SSH off and masked; the console switches it on for `admin` with sudo and the keys pasted there, root writes the keys outside the account's home | A console login with a password shown on the screen; root over SSH; keys in `~/.ssh`, which the account itself could change. |
| NeoPBX updates | The root unit installs a signed appliance bundle through the native manager, after a backup; rollback by the manager's health wait; progress in a file | The server updating itself (it may not write its binary), apt packages of NeoPBX (we would run a repository and sign it, and lose the manager's rollback). |
| The channel | The GitHub releases the server checks already (`NEOPBX_UPDATE_SOURCE`, channels stable and prerelease) | A separate update server: it would need a domain, hosting and its own signing. |
| Offline updates | Upload of the same bundle in the console | A second virtual disk with the update: harder to explain than an upload. |
| System updates | unattended-upgrades, security archive only, in a window, restart in the window when needed and no call is up | Updates by hand (they would not happen), full upgrades between Debian releases (a new image is the way). |

### The update service

The console writes `DATA_DIR/updates/request.json`; the native install's path unit starts
`neopbx-update.service`, whose drop-in on the appliance runs
`neopbx-server appliance apply-request` as root. It takes the request once, then:

1. Gets the bundle: the release's asset `neopbx-appliance-VERSION-linux-ARCH.tar` (after the
   release's manifest checked), or the upload, copied without following a link into root's own
   folder `/var/lib/neopbx-appliance/update`.
2. Checks it (`updater/bundle.go`): the first member is `bundle.json`, the second its ed25519
   signature with the release key compiled into the running server; every other member is a
   regular file the list names with its size and SHA-256; nothing else is in it. It unpacks into
   a folder only root can write.
3. Makes a backup as the server's account (`neopbx local backup`), into the backup folder.
4. Runs the bundle's `appliance/apply.sh`, which runs its `neopbx.sh update --from` (the native
   manager's update with the database copy, the health wait and the rollback) and then installs
   the appliance's own files of that version.
5. Records the outcome by the version the installed binary says it is: `installed`,
   `rolled_back`, or `failed`; Go back records `went_back`.

Each step goes to `DATA_DIR/updates/progress.json`, which the page reads; the file goes when the
run ends. A run that was stopped or lost its power leaves it behind: the boot unit removes it at
the next start, and a step that began more than an hour ago blocks no new request. `appliance/bundle.sh` makes a bundle from the native install's `--from` layout with
`releasesign bundle`.

### The parts

```
appliance/
  base.env               Debian's image, its SHA-512, the archive snapshot, the disk size, CPUs and memory
  build.sh               the build: seed disk, QEMU, conversions, the package list, SHA256SUMS
  bundle.sh              the update bundle of one version, signed
  apply.sh               installs a bundle (and the appliance's files at the build)
  ova.sh                 the OVA from a disk
  provision.sh           runs once inside the build VM
  seed/                  cloud-init's user-data and meta-data for the build VM
  rootfs/                the appliance's own files, copied into the image
    etc/neopbx/neopbx.env                 HTTPS on, the plain port on 127.0.0.1 only, the setup code file
    etc/systemd/network/10-neopbx.network DHCP on every Ethernet port
    etc/systemd/system/neopbx-appliance-boot.service      grow the disk, the setup code
    etc/systemd/system/neopbx-appliance-asterisk.service  Asterisk once its configuration exists
    etc/systemd/system/neopbx-console.service             the screen on tty1
    etc/systemd/system/neopbx-appliance-os.path, .service  set the update window as the console asked
    etc/systemd/system/neopbx-appliance-os-status.timer, .service  read the system's updates for the console
    etc/systemd/system/neopbx-appliance-os-restart.timer, .service  restart for an update in the window once no call is up
    etc/systemd/system/apt-daily-upgrade.timer.d/         the update window
    etc/apt/apt.conf.d/52neopbx-unattended-upgrades       security updates, never a restart of their own
    etc/ssh/                                              keys only, for admin from root's folder, host keys made at the first SSH start
    etc/systemd/system/neopbx-appliance-ssh.path, .service  switch SSH on or off as the console asked
    usr/lib/neopbx-appliance/neopbx-appliance             the root tasks
    usr/lib/neopbx-appliance/neopbx-console               the screen
    usr/lib/neopbx-appliance/texts.sh                     the screen's texts in the owner's language
    etc/default/console-setup                             the console font that draws them
    usr/share/doc/neopbx-appliance/NOTICE                 what the image holds and its licences
  test/boot.sh           boots an image and checks it from the outside
  test/update.sh         updates an image through the console, a rollback, go back
  test/formats.sh        the formats against the qcow2
  test/contents.sh       the image holds nothing that belongs to one machine
  test/unit.sh           the root tasks' checks of what people type
```

The server knows the appliance by `NEOPBX_INSTALL_KIND=appliance`, which a drop-in of
`neopbx-server.service` sets. For the update path it is the native kind: the server writes the
request, the root unit installs. `NEOPBX_SETUP_CODE_FILE` names the file the first-run setup
checks; a missing file keeps the setup closed, and `GET /api/auth/state` says
`setup_code_required`.

### What the image holds, and what it does not

The build runs the native installer with `--no-setup` against the files in `--from`, the same
server binary and Asterisk tarball as every other install of that version. Then it stops both
units and deletes every file (not folder) under the data folders, Asterisk's configuration and
spool, so a VM made from the image makes its own server secret, ARI password, certificate and
database at its first start. It also removes the SSH host keys, the machine id, systemd's random
seed and credential secret, cloud-init with its user, the apt lists and the logs. Asterisk's unit
asserts its configuration file; `neopbx-appliance-asterisk.service` starts it once the server has
written it, which on later starts is at once.

### Building the image

`appliance/build.sh` takes the native install's `--from` layout:

```sh
docker buildx build -f docker/Dockerfile --target binary --output type=local,dest=dist .
mv dist/neopbx-server dist/neopbx-server-$(cat VERSION)-linux-amd64
(cd dist && sha256sum neopbx-server-*-linux-amd64 > neopbx-server-$(cat ../VERSION)-linux-amd64.sha256)
docker buildx build docker/asterisk --target tarball --build-arg RECIPE_REF="$(docker/asterisk/ref.sh)" --output type=local,dest=dist
appliance/build.sh --from dist --out out --formats qcow2,ova,vhdx,raw
```

It needs `qemu-system-x86_64`, `qemu-img`, `mkfs.vfat` and `mcopy`, `xz` and `curl`, and
`/dev/kvm` to take minutes instead of most of an hour. The build VM's console goes to
`out/*.console.log` when it fails, provision.sh's output to `out/*.provision.log` always.
The sound packs go into `dist/sounds/` as `install.md` describes; without them the appliance
starts with the chime for music on hold.

### Tests

| What | Where it runs | What it proves |
|---|---|---|
| `appliance/test/unit.sh` | CI (install-checks) | The root tasks refuse addresses, prefixes, gateways, DNS servers, time zones and user names that do not read; the network file for DHCP and for a fixed address; the setup code's form and alphabet; a refusal in English without the server and in the server's language with it; `ssh show` and `ssh off`; the scripts' English texts are en.json's; ShellCheck covers the scripts; `release-dist.sh` refuses a server binary of another version and an Asterisk tarball without the SHA-256 `neopbx.sh` pins |
| `install/test/release.sh`, `updater/bundle_name_test.go` | CI (install-checks, go) | The Release workflow runs `vm-release` on the build job's binary without a secret, `publish` waits for it and the update test, takes its files only with the SHA-256 it printed and makes the bundle before Sign, under the name the update service fetches |
| `TestSSHKeysAreOnlyPlainStrongPublicKeys`, `TestTheSSHRequestIsTakenOnceAndCheckedAgain`, `TestSSHOnTheVMImageIsSwitchedOnAndOffByRoot`, `TestTheVMImageSwitchesSSHOnWithAKeyFromTheConsole`, `TestOnlyTheVMImageSwitchesSSH` | CI (go) | SSH takes only plain public keys (no options, no weak RSA, no second key on a line, at most 10); the root unit takes a request once, never through a link, and checks its keys again; on makes admin with sudo, its keys in root's folder and starts SSH, off takes all of it away, a failed step leaves SSH off; the routes need server.config and a step-up, write the request, audit the fingerprints, and refuse outside the VM image |
| `TestTheTextsCommandPrintsTheConsoleScreensTextsInTheOwnersLanguage` | CI (go) | `texts` prints the screen's texts in the language saved in Settings > General, else the environment's, in English for a language outside `--within` or unknown, and never makes a database |
| `appliance/test/update.sh IMAGE OLD NEW GOOD BROKEN` | CI (VM image) | Through the console's routes, with the owner signed in and stepped up: a bundle whose server never starts is uploaded, installed and rolled back by itself (the page says rolled_back, OLD answers, the owner signs in with the same password); the good bundle of NEW installs (the page shows the steps download, backup and install, NEW answers and is connected to Asterisk, the owner signs in with the same password, the page offers to go back); Go back puts OLD back (went_back). The image trusts a key made for the run alone |
| `updater/appliance_test.go`, `console/sysadmin_updates_routes_test.go` | CI (go) | The bundle: a changed file, another key, another processor, a file not listed, a path out of the folder, a missing file and a cut-off file are refused and leave nothing behind. The root unit's run downloads the release's bundle from a fake of GitHub's API, makes the backup before the install, records installed, rolled_back and went_back by what the installed binary says, refuses a version that is not newer and a bundle that does not check before its backup, installs an upload. The routes: upload and go back need a step-up, only the VM image takes them, a file that is no bundle is refused and not kept, the progress shows while the root unit works |
| `appliance/test/boot.sh IMAGE VERSION` | CI (VM image) | Boots the qcow2 in QEMU with a disk 8 GB bigger: the server answers on HTTPS with its own certificate and names the version, the plain HTTP port 3376 does not answer from outside the VM, it is connected to Asterisk, the serial port shows the address and a setup code, SSH is closed, SSH switched on through the console lets a key in as `admin` with sudo and neither root nor another key, and off closes it, the setup refuses no code and a wrong one and makes the owner with the code, the owner signs in, `GET /api/pbx/status` is connected, the file system grew; the console shows the system's updates as the root timer read them and the root unit sets the window the console asks for, and systemd's timer and apt have it in effect (read over SSH); with the window on, no call up and `/run/reboot-required`, the restart unit restarts the VM and the server comes back; two farm phones register on the VM's Asterisk over a tap network and call each other, with ringing, audio both ways checked by frequency, DTMF and the hang-up (`phonefarm/vmcall`); after a clean shutdown and a new start the owner signs in again and the code is gone |
| `appliance/test/contents.sh IMAGE` | CI (VM image) | Reads the image's root file system without booting it (debugfs): the machine id is empty; no SSH host keys, setup code, random seed, systemd credential secret, cloud-init state, shell history or root's SSH folder; no files under the server's data folders, Asterisk's configuration and spool, the DHCP and network state and /home; no journal and every log file empty; root locked, no account with a password, ssh.socket masked |
| The formats | CI (VM image) | `qemu-img compare` finds each of OVA's VMDK, VHDX and the unpacked raw image identical to the qcow2; the OVA lists descriptor, manifest and disk in that order, and the manifest's SHA-256 match |
| `TestTheVMImagesSystemStatusReadsWhatTheSystemSays`, `TestTheVMImagesUpdateWindowIsWrittenAndReadBack`, `TestTheSystemSettingsRequestIsTakenOnceAndChecked`, `TestRootReadsNoLinkAndNoFIFOFromTheServersFolders`, `TestRootKeepsItsOwnCopyOfTheSystemsState`, `TestTheWindowIsReadFromSystemd`, `TestTheWindowDropInSortsAfterTheImages`, `TestTheSystemStatusIsBounded`, `TestARestartWaitsUntilNoCallIsUp`, `TestARestartChecksTwiceAndWaitsForNeoPBXsOwnUpdate`, `TestTheRestartsHoldReachesTheConsole`, `TestTheVMImageShowsTheSystemsUpdatesAndSetsTheWindow`, `TestOnlyTheVMImageSetsTheUpdateWindow` | CI (go) | The system's status from `apt-get -s` (the security updates apart, since when each waits, at most 300 named, all counted), the last run, a waiting restart, the clock and the journal; root's own copy, which the console's copy does not reach; the status file and an upload refused through a link and as a FIFO; the window written to the root unit's own files, its drop-in read after the image's, and read back from systemd; a restart only in the window (also past midnight), only when allowed and needed, never while calls are up (asked twice), the updates or NeoPBX's own update run or Asterisk does not answer, why it waits shown in the console, and the restart audited once; a request taken once, never through a link, checked again; the routes need server.config and a step-up, show the status, write the request, audit it, and refuse outside the VM image |
| `TestHomeNamesWhatTheVMImagesSystemNeeds`, `TestHomeNamesNoVMImageItemsElsewhere` | CI (go) | Admin Home on the VM image names security updates waiting more than three days (counted over all of them, not only the named ones), a restart the VM may not make by itself or one that waited through more than three windows, a clock not synced, backups only on the VM and a rolled-back update, each gone once its cause is; a native install names none of them |
| `TestSetupAsksForTheCodeOfTheFile` | CI (go) | The setup with the setting: refused while the file is missing, without a code and with a wrong one; the code as people type it opens it |

For the call, RTP needs addresses that the VM and the farm phones on the runner both reach, which
QEMU's user network does not give. The workflow adds a tap interface: the runner is 192.168.100.1,
and dnsmasq gives the VM 192.168.100.10 with no route and no DNS, so the VM's own traffic keeps
using the user network. `boot.sh` adds the VM's second card and the call only when
`NEOPBX_VM_TAP` names that interface, and says it skipped the call otherwise.

The workflow `.github/workflows/vm-image.yml` runs the tests: CI calls it for a pull request
that changes `appliance/`, `install/`, the updater's code or that workflow, every night and on a
run by hand, and the Release workflow calls it for every release; the check "CI passed" counts
it as passed when a pull request leaves it out. On GitHub's Linux runners QEMU has KVM. On t3vm
with KVM the provisioning took six to seven minutes, the conversions to all four formats about
six, the boot test three and the update test five.

The update test uploads the bundles through the console. Downloading them from a release is
tested in Go against `updater/updatertest`, a fake of GitHub's API: the server inside the VM
only takes `https` sources or `http` on a loopback address, and the test's VM has no loopback
address of the host.

### What a release does

The Release workflow builds the image twice. The update test needs an image that trusts a key
made for that run, and the image that ships must trust only the real release key, so one image
can't be both.

1. `vm-image` (`.github/workflows/vm-image.yml`) builds an image from source with a key made
   for the run, boots it and runs the update test, as CI does.
2. `vm-release` (`.github/workflows/vm-release.yml`) lays out the build job's own amd64 server
   binary, the Asterisk tarball `install/neopbx.sh` pins (checked against its SHA-256, and its
   ref must be the checkout's recipe) and the locked sound packs (`appliance/release-dist.sh`).
   It builds the four formats from them, checks them and boots the qcow2 with a call
   (`.github/actions/vm-image`, the same steps as CI). It stops when a file is 2 GiB or more,
   which a GitHub release does not take, and prints the SHA-256 of every file it hands on. It has
   no secret.
3. `publish` waits for both. `appliance/release-check.sh` takes `vm-release`'s files only when
   each has the SHA-256 that job printed, so the release carries the image that was booted, byte
   for byte. It also checks that the layout's server binary is the release's own and that its
   Asterisk tarball has the pinned SHA-256. Then a step of its own, the only one with the release
   key, makes `neopbx-appliance-VERSION-linux-amd64.tar` with `appliance/bundle.sh` from that
   layout. Both go into the release before it signs `SHA256SUMS`.

Every job of the run checks out the commit the tag named when the run started, and `publish`
stops when the tag names another commit by then. `vm-release` keeps its files for three days, so
`publish` alone can be run again within that time; later, the whole release runs again.

`vm-release` can be run by hand on a ref (Actions, VM release image, Run workflow). It then
builds the server binary of that ref itself and keeps the files as an artifact; nothing is
published. A run of 0.0.624 gave these files:

| File | Size |
|---|---|
| `neopbx-0.0.624-amd64.qcow2` | 677 MB |
| `neopbx-0.0.624-amd64.ova` | 662 MB |
| `neopbx-0.0.624-amd64.vhdx.zip` | 647 MB (the VHDX in it: 2.2 GB) |
| `neopbx-0.0.624-amd64.raw.xz` | 564 MB |

A download page on neopbx.org is a separate task (neo-stk/neopbx-website#36).

Neither the image nor this repository holds a private signing key or a default password. The
image sends nothing but the update check and the downloads described above.

### What NeoDesk can take

NeoDesk's issue neo-stk/neodesk#987 asks for the same appliance. The parts that carry over
with little change: `build.sh`, `ova.sh`, `seed/`, the boot unit's disk growing, the network
menu and its checks, the screen with address and setup code, the update window, and the boot
test's way of reading the serial port. What differs: the installer `provision.sh` calls, the
units the screen shows, and the bundle's contents.
