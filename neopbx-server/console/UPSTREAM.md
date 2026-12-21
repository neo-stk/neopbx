# Upstream

server.go, pipeline.go and routes.go are written new after neo-stk/neodesk `neodesk-server/console/server.go`, `pipeline.go` and `routes.go` at commit 48f6d3f3d.

Kept: one handler with the steps in NeoDesk's order, sockets that skip the pipeline, the HTTP metrics labelled by the route that answered or would have, and the list of route groups in routes.go.

Left out: the early stage for the RustDesk client and device API, the static folders, impersonation, the panel access guard, the second listener for the client API and the Node error pages. The sign-in, the access check and the permission lookup are seams (Seams) that the sign-in part fills. The routes under routes/system and routes/languages are new.
