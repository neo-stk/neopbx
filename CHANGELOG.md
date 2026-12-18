## [Unreleased]

### Changed
- _(none yet)_

---

## [1.0.0-rc.1] — 2026-12-18

The first release candidate of NeoPBX 1.0: a phone system you run yourself, a Go server with a web
console, a web caller and apps, on top of NeoPBX's own Asterisk build.

### Added
- Install with Docker Compose, natively as systemd units on Debian 12 and 13 and Ubuntu 22.04 and
  24.04, or as a VM image (qcow2, raw, OVA, VHDX). Each release is signed; the installer checks
  `SHA256SUMS` against the release key ([install.md](docs/install.md)).
- Updates from the console or the command line, with a way back to the version before. A Docker
  install updates to a release with `neopbx-docker.sh update --release X.Y.Z`, which checks the
  release with the key the install holds ([updates.md](docs/updates.md)).
- Extensions, devices with provisioning, trunks and call rules, ring groups, queues, IVRs and the
  call flow designer, office hours, forwarding, transfers, parking, conferences and voicemail.
- Recordings, fax with the desktop fax printer, chat, live chat for websites, the phonebook and
  caller lookup, presence and reports.
- Video meetings through LiveKit, with dial-in by phone in the Docker and the native install
  ([meetings.md](docs/meetings.md)).
- The web caller in the browser, and the desktop app for Windows and Linux (unsigned packages,
  released on their own `desktop-v` tags).
- Sign-in with passwords, passkeys, a second factor, OpenID Connect and LDAP; roles and
  departments; blocked SIP addresses dropped in the firewall with `--sip-firewall`.
- The API with its OpenAPI description, the `neopbx` command line, webhooks and backups.
- The console in English and German, with 24 more languages translated in part.

### Known limits
- An emergency call can wait on a line that rings without an answer before it moves on (#2264).
- Help lines of a site's own country are recorded as help lines, but not yet routed by the site's
  plan (#2477).
- In multi-company mode, an extension moved to another company leaves its voicemail box behind;
  the box stays only if its person stays in the old company ([accounts.md](docs/accounts.md)).

---
[1.0.0-rc.1]: https://github.com/neodeskapp/neopbx/releases/tag/v1.0.0-rc.1
