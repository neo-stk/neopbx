# Where devseed comes from

Written for NeoPBX after neo-stk/neodesk, `neodesk-server/cmd/devseed`, at commit 48f6d3f3d.
No code was copied: NeoDesk's devseed fills devices, heartbeats, an NTP answer and the demo data
through NeoDesk's API, none of which NeoPBX has.

Taken over as an idea:

- The marker rule: devseed writes only into a database whose `server_config` holds the row
  `('devseed_test_stack', '1')`.
- One account per role sharing one password, written to a secrets folder for the tests and never
  printed.

Different from NeoDesk:

- `devseed mark` writes the marker itself, but only into a database without accounts, so the test
  stack needs no SQLite or PostgreSQL client.
- devseed writes through the server's own packages (`authn`, `access`, `auditlog`) in one
  transaction per step instead of calling the API, and leaves an audit entry per step.
- The sample data is a list of steps (`steps.go`) that later parts extend.
