# Upstream

Copied from neo-stk/neodesk, `neodesk-server/internal/clientaddr`, at commit 48f6d3f3d.

## What changed

- Module path renamed to neopbx.
- Rightmost drops the port of every hop (EntryIP) before the trust check and in its answer, so
  an X-Forwarded-For entry written as ip:port or [ip]:port is the address alone.
