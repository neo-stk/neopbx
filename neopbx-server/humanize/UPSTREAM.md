# Upstream

Copied from neo-stk/neodesk, `neodesk-server/humanize`, at commit 48f6d3f3d.

## What changed

- The account zone falls back to NEOPBX_TIMEZONE (package serverzone).
- The generator's package name and the paths in the scripts' comments name neopbx-server.
- The CLDR data (cldr.json, locales.json) and the browser Intl vectors are unchanged.
- PluralCategory was added for the console's count texts, with a test.
