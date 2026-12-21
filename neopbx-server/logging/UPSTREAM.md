# Upstream

Copied from neo-stk/neodesk, `neodesk-server/logging`, at commit 48f6d3f3d.

## What changed

- Module path renamed to neopbx.
- The rotating log file and SetDestination are gone: they served the Windows service, and NeoPBX runs on Linux only. Setup always writes to standard error.
- Test lines name NeoPBX parts instead of NeoDesk's.
