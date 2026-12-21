# Upstream

Written after neo-stk/neodesk `neodesk-server/console/allowfrom/allowfrom.go` at commit 48f6d3f3d.

## What changed

- The list is the setting `console.allow_from` and is checked in the pipeline's access step
  (console/authn). The escape is `neopbx-server console-allow-from clear`.
