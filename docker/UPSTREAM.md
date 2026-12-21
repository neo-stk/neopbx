# Upstream

`Dockerfile`, `entrypoint.sh` and `healthcheck.sh` follow the patterns of neo-stk/neodesk
`docker/Dockerfile.server`, `docker/server-entrypoint.sh`, `docker/ensure-app-user.sh` and
`docker/healthcheck.sh` at commit 48f6d3f3d. They are written new; no line is copied as it was.
`docker/asterisk/` has its own notes ([docs/asterisk-build.md](../docs/asterisk-build.md)).

## What was taken

- The build: the web app in a Node stage with npm 11, embedded with `cmd/embed-webui`, then a
  static Go binary (CGO off, `-trimpath`) on a small Alpine runtime.
- A container that starts as root only to give its volumes their owner, then drops to its own
  user with `su-exec`.
- A health check script that asks the API's health route.
- The binary is also reachable under the command line's name.

## What changed

- The web app and the Go binary build on the build machine's platform and cross-compile, so a
  multi-arch build emulates only the last stage. Base images are pinned by digest.
- The user is `neopbx` (uid 5061), a member of Asterisk's group (gid 5060), and the entrypoint
  also gives Asterisk's shared folders their owner and mode (docs/install.md).
- The health check also waits for the server to write Asterisk's configuration, so the compose
  file can start Asterisk after it.
- Left out: the RustDesk signal and relay ports, the relay node mode, the split console image,
  the old data paths, the database URL guessing, the enrolment defaults, the admin password
  bootstrap (the install script makes the owner through the setup route instead), tini, curl
  and the SQLite command line in the image.
