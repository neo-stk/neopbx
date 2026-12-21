# Upstream

Written new for NeoPBX after neo-stk/neodesk `neodesk-server/console/middleware` at commit 48f6d3f3d.

NeoDesk's package reads bodies as JavaScript values (jsonvalue.go, jsnumber.go, querystring.go) so handlers see what Express saw, serves the static folders like send, and marks compression per mount. None of that is taken.

Kept: the security headers and their order in the pipeline, CORS for /api with a fixed list and no credentials, a body limit with 413, no-store on API answers and the JSON content-type rule for writes. New: one JSON body read once and decoded with Bind (unknown fields refused), errors in the answer envelope with a code, UploadLimit for routes that take files, and HSTS sent only on requests that came over HTTPS.

Also new: BodyDeadline, which gives a request body a fixed time to arrive, and BodiesWhen, which the pipeline uses to read a JSON body only for a request a route takes, after the rate limits.
