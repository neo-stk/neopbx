# Upstream

Copied from neo-stk/neodesk `neodesk-server/console/contract` at commit 48f6d3f3d and cleaned.

Taken over, with the names of NeoPBX: the matrix (one request per route per role), the hand-written
cases per group with variables, captures, secrets and TOTP codes (`cases.go`, `secrets.go`,
`compute.go`), the HTTP client with the browser's cookies and CSRF token (`client.go`), the answer
with its header allowlist and normalizing (`answer.go`), the goldens grouped by role
(`golden.go`), the comparison and the JSON paths (`compare.go`, `jsonpath.go`), the coverage check
and the summary.

What changed:

- The route list is `openapi/openapi.json`, not a route inventory: a route's group is its first
  tag, its path has `{name}` parameters. The Express path parser, `routes.json`, its generator and
  the "unreachable" and "shadowed" routes are gone.
- The roles are NeoPBX's built-in roles (signed out, user, receptionist, group admin, manager,
  system admin, owner), each with its seeded `e2e_<role>` account of the test stack.
- Goldens are recorded from NeoPBX in one run (`CONTRACT_RECORD=1`). NeoDesk's two recordings on
  two instances, which found volatile values by their difference and derived their formats
  (`volatile.go`, `format.go`), are replaced by stable placeholders for ids, times and tokens by
  rule (`placeholders.go`) and marks set by hand.
- Gone with the Node console: the routing report (`/__nd/routing`), frozen goldens,
  `CONTRACT_RECORD_NEW`, `CONTRACT_REQUIRE_GO`, `CONTRACT_NODE_ONLY`, the merge of a second
  recording, the protobuf frames and the websocket cases (NeoPBX's one socket is not in
  openapi.json; an issue tracks cases for it), the HTML page normalizing of the web app.
- New: every answer is held against its operation in openapi.json, and every case body against
  the request schema (`schema.go`); the goldens are checked without a server
  (`goldens_test.go`); a case that sends a body against the schema on purpose says why
  (`BadBody`); the coverage check also asks for a case or a reason per route
  (`caseExclusions`); a secret a case could not capture is `999999999` like a variable; the
  `fragment` function takes the token out of a password link.
- Settings are `CONTRACT_*` variables (`settings.go`); `CONTRACT_REWRITE` limits a recording to
  some goldens and compares the rest.
