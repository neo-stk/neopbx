# Upstream

Written after neo-stk/neodesk `neodesk-server/console/session` at commit 48f6d3f3d.

## What changed

- Kept: the sessions table, idle timeout, absolute age, remember me, the limit per account (the
  oldest session ends) and sign-out everywhere.
- The cookie is `neopbx.sid` with 64 random hex characters; the table keeps its SHA-256 instead of
  NeoDesk's signed Express session id. The Node session format, device sessions, the ephemeral
  store and the user agent parser are gone.
- "Sign in as" is stored on the admin's own session (impersonating_id and the fields after it),
  so stopping it needs no second cookie.
