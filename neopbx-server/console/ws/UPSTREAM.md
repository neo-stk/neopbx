# Upstream

conn.go is copied from neo-stk/neodesk `neodesk-server/console/ws/conn.go` at commit 48f6d3f3d: the queued writer, Read with its size and UTF-8 checks, KeepAlive, Heartbeat, Wait and ProtocolError.

## What changed

- conn.go: the default message limit is 1 MiB instead of the Node library's 100 MiB; comments no longer refer to the Node services.
- conn.go: HeartbeatFrom, a Heartbeat whose first ping comes at a moment of its own.
- registry.go and origin.go are written new. NeoDesk's registry matches paths the way Node's upgrade router did, reads sessions and permissions itself and has relay passes (pass.go, target.go, dial.go). NeoPBX's uses http.ServeMux patterns, takes who is signed in from an injected Subject function (the sign-in part sets it), pings every 30 seconds and drops a peer after two missed answers, and keeps at most 10 sockets per person and kind.
- The origin policy keeps NeoDesk's rule (own host or the allow list) but lets an upgrade without Origin through: only browsers send cookies with Origin.
- Accept runs the origin policy itself when the handler did not call CheckOrigin, so a socket cannot skip it by mistake.
