# Upstream

openapi.go is written new after neo-stk/neodesk `neodesk-server/openapi/openapi.go` at commit 48f6d3f3d: it reads the operations of the hand-written file and serves it with info.version set. NeoDesk's two-server handling (console and server API), x-left-out and x-command are gone: NeoPBX has one server, and the command table comes with the command line part. openapi.json is written new.
