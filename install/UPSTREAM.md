# Upstream

The scripts and the compose file here follow the patterns of neo-stk/neodesk `install/install.sh`,
`install/neodesk-docker.sh` and `install/docker-compose.quick.single.yml` at commit 48f6d3f3d.
They are written new for NeoPBX's two containers; no function is copied as it was.

## What was taken

- An installer that checks the system and hands over to a manager script, which is copied into
  the install folder and has the commands install, update, status, logs, stop, start and
  uninstall.
- One folder with the compose file and a `.env` that the manager writes once and never
  overwrites, a health wait after every start, and messages in the form "what is wrong, then one
  line for each thing to do".
- The first owner password in a file in the data folder (mode 0600), never on the terminal or in
  a log, and a command that prints it (NeoDesk's `.admin_credentials` and
  `neodesk-show-admin-credentials`).
- `uninstall` keeps the data unless `--purge`, and asks first.
- The functions are testable by sourcing the script (`main` runs only when started directly).

The native manager `neopbx.sh` follows the patterns of `install/neodesk.sh` at the same commit,
also written new:

- A systemd unit per program with NeoDesk's sandbox lines (`ProtectSystem=strict`,
  `NoNewPrivileges`, the system call filter, no capabilities but `CAP_NET_BIND_SERVICE` where a
  port needs it) and `SuccessExitStatus=3` for a restart the server asks for.
- The binary replaced by a rename with the old one kept as `.prev`, and put back when the new one
  does not come up.
- Files the running script may read replaced by a rename, never written over.

## What changed

- Two containers on the host's network instead of one with published ports (decision P20), data
  in bind mounts under the install folder, and an update that recreates Asterisk only when its
  image changed and no call is up.
- Docker comes from Docker's apt repository with a fingerprint check, not from get.docker.com.
- No release download yet: no SHA256SUMS or signature check (#121), no logo (#122). Images come
  from `--images-from` tarballs or the registry.
- The native install runs two units, the server and Asterisk from its own tarball, that do not
  depend on each other; it downloads by digests pinned in the script instead of a release, keeps
  a copy of the SQLite database for the rollback, and has none of neodesk.sh's menus, Go builds
  from source, PostgreSQL setup, reverse proxy writer or relay node.
- Left out: Traefik and Let's Encrypt, PostgreSQL in compose, IPv6 networks, macvlan, the relay
  node, Windows, the RustDesk key import, firewall rules, backups and rollback (#123), the
  migration of old install folders.
