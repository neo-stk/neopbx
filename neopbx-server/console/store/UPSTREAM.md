# Upstream

Copied from neo-stk/neodesk, `neodesk-server/console/store`, at commit 48f6d3f3d.

## What changed

- Kept from db.go: the one write and four read connections on SQLite with WAL, the 5 s busy timeout, foreign keys, the ? rebinding, Insert, InTx, InSnapshot, CopySQLiteTo and EscapeLike. Kept hold.go (the log of a long hold of the write connection) with its test, and the db tests.
- OpenPostgres opens and owns its pool from an address; Open picks the dialect from NEOPBX_DATABASE_URL. Ping and Stats were added for the health check and the metrics. Exec on SQLite uses the write handle directly.
- Written new: migrations.go and the migrations/ folders. NeoDesk created its tables from schema files and additive steps in code and detected two table shapes; NeoPBX applies numbered files per dialect, records them in schema_migrations and refuses a database a newer release set up. The PostgreSQL advisory lock (installation lock in NeoDesk) is taken around the migrations, keyed by the current schema.
- OpenSQLite and CopySQLiteTo make a new database file with mode 0600 before SQLite opens it
  (the driver would make it 0644); the -wal and -shm files follow the main file's mode.
- Written new: config.go, the server_config key and value store.
- Left out: the shape detection, the two-shape tables, the values helpers for Node's column types, the peer references, the old-install import and every NeoDesk table.
- storetest keeps SQLite, Postgres and Each with NEOPBX_TEST_POSTGRES_DSN and adds Migrated; the helpers that rewrote Node's recorded times are gone.
