# Upstream

Copied from neo-stk/neodesk, `neodesk-server/metrics`, at commit 48f6d3f3d.

## What changed

- Metric names start with neopbx_ instead of neodesk_; the build info help names NeoPBX.
- The rendezvous and relay groups, the relay node collector and the hand-written server state (peers, relay sessions, client API drops) are gone: they measured NeoDesk's signal and relay servers.
- The event source reports published and dropped events only; the cluster queue count is gone.
- Access lost Guard and RemoteIP, which served the relay node's own listener. The console applies Access in front of its route.
- Settings name the NEOPBX_METRICS_* variables.
- The test of the legacy hand-written names is gone; a test of Access was added.
- New for NeoPBX: the Asterisk group (asterisk.go), neopbx_asterisk_* for the server's link to Asterisk.
