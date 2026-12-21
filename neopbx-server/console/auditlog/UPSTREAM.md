# Upstream

Written after neo-stk/neodesk `neodesk-server/console/auditlog` at commit 48f6d3f3d.

## What changed

- One table with actor, impersonator, via, address, action, target and department; `Redact`
  takes secrets out of details. The hash chain, the URL helpers and the Node row shapes are not
  copied.
- New: the department of an entry, so department managers read only their departments' entries.
