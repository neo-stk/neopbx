# Upstream

Copied from neo-stk/neodesk, `neodesk-server/console/httpx`, at commit 48f6d3f3d.

## What changed

- Only time.go, json.go, body.go and proxyaddr.go are taken, with their tests.
- json.go is written anew: JSON is Go's encoding without the line separator rewrite, the ETag uses SHA-256, compression needs no mark on the request (every JSON answer of 1 KB or more is gzip-compressed when the client offers gzip), Accept-Encoding is read by the plain rules, and AddVary moved here. The Express vector test is gone.
- Left out: Express's static file sender, redirect, accepts, return URLs and the MIME table. The web app host uses net/http's file serving.
- Comments name NEOPBX_TRUST_PROXY and no longer the Node console.
