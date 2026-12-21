# Upstream

Written after neo-stk/neodesk `neodesk-server/console/passwordlinks/links.go` at commit 48f6d3f3d.

## What changed

- The token is in the link's fragment (`/set-password#<token>`) and stored as SHA-256. Mail
  delivery (`mail.go`) is not copied: the admin gets the link until the mail part exists.
