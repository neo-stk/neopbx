# Upstream

Written new for NeoPBX, in the place of neo-stk/neodesk `neodesk-server/console/housekeeping` at commit 48f6d3f3d.

NeoDesk's package deletes rows of its own tables (heartbeat metrics, client audit rows, registrations, alerts) with SQL written per table and dialect, and sets stale devices offline. None of those tables exist here, so only the idea is kept: one hourly job, registered in the jobs registry, that deletes old rows. Parts register a rule (table, time column, how long rows stay) instead of the package knowing their tables.
