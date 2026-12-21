# Upstream

Copied from neo-stk/neodesk, `neodesk-server/reload`, at commit 48f6d3f3d.

## What changed

- Module path renamed to neopbx.
- The Windows file is gone; ListenSIGHUP has no build tag. It catches SIGHUP before it returns and runs the callbacks on its own goroutine, so a SIGHUP right after the start cannot end the process. A test sends SIGHUP to the test process.
- Comments rewritten.
