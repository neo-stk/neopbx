# Upstream

Copied from neo-stk/neodesk, `neodesk-server/internal/envvar`, at commit 48f6d3f3d.

## What changed

- Module path renamed to neopbx.
- DatabaseFrom reads only NEOPBX_DATABASE_URL. The older names DATABASE_URL, DB_URL and DB_TYPE and their warnings are gone.
- IsPostgresURL is exported for the store.
- Tests rewritten for the one variable.
