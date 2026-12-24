# Contract tests

The contract suite in `neopbx-server/console/contract` talks to a running server over HTTP, the way
the console and scripts do, and checks two things about every answer:

- it is the answer recorded in the suite's golden files, for every role;
- it is what `neopbx-server/openapi/openapi.json` describes for its operation.

The suite is a black box. It knows the server only by its address and imports nothing from the
console; the list of routes is openapi.json, which a test of package `console` keeps equal to the
server's route table.

## The parts

**The matrix** (`TestMatrix`). One request per route of openapi.json, for every role: signed out,
then the built-in roles from the least to the most privileged (user, receptionist, group admin,
manager, system admin, owner), each signed in with its seeded `e2e_<role>` account. Path parameters
get `999999999`, an id nothing has; writes send `{}` as JSON with the CSRF token; every twelfth
GET is sent as HEAD too. The matrix shows who may call what, what a refusal looks like, what the
checks in front of a route answer and which headers go out. The sign-in of each role is part of
it (`matrix/_session/sign-in.json`).

**The cases** (`TestCases`). Hand-written requests per area in `cases_<group>_test.go`: real
bodies, the answers of a success, the errors of each route. Each role's turn runs the group's
cases in order, and a case can capture values for the cases after it.

**The console's websocket** (`TestSockets`). `/ws/console-events` is no route of openapi.json. Every
role opens it after the cases, on their server: signed out is 401, a page of another origin 403, and
a change of the person's own status arrives as `extension.status`, and of an extension of each
department exactly those arrive as `extension.presence` that `GET /api/presence` shows the role
([live-events.md](live-events.md)).

**The rate limits** (`TestLimits`). The test stack raises the limits, so this layer has a server with
low ones: the 429 of a person and of an address, held against openapi.json, with `Retry-After`.

**The coverage check** (`TestEveryRouteIsCovered`). Every route of openapi.json has a matrix line
or a reason on the matrix's skip list, and at least one case or a reason in `caseExclusions`
(both lists are in `exclusions.go`). It needs no server.

**The schema check.** Every answer the matrix and the cases get is held against its operation in
openapi.json: the status is one of its responses, the headers a response marks required are
there (`Retry-After` on 429), the media type is one of its content types, and a JSON body follows
the schema: the envelope, the required members, no members the schema lacks, the types, `const`
and `enum`, times in the API's form (`format: date-time` is RFC 3339 in UTC with milliseconds and
`Z`) and patterns. Every JSON body a case sends must follow the operation's request schema. So a
new answer member without its schema entry fails CI, and so does a case that sends what the
schema does not describe.

Without a server, the go job runs the unit tests of the package, among them:

- `TestGoldenAnswersFollowTheirSchema`: the goldens against openapi.json, so a schema change that
  drops a member the server sends fails at once;
- `TestOpenAPIUsesOnlyKeywordsTheCheckKnows`: openapi.json uses no keyword the check would skip;
- `TestEveryOperationNamesTheSharedErrors`: every operation names the shared 401, 403 and 429
  responses where they apply;
- `TestEveryListFollowsThePageSchema`: every list page is `Page` with its own items;
- `TestEveryAreaHasATitleAndADescription`: every tag has `x-displayName` and a description.

## Running it

The suite runs against fresh servers of the test stack ([test-stack.md](test-stack.md)), one for
the matrix, one for the cases and one for the rate limits: the matrix writes to everything it
reaches, and the cases expect a server as the seed left it. `.github/test-stack/contract.sh` starts them, runs the suite and stops
them, the same way as CI:

```sh
cd neopbx-server
go build -o /tmp/neopbx-bin/neopbx-server . && go build -o /tmp/neopbx-bin/devseed ./cmd/devseed
../.github/test-stack/contract.sh all /tmp/neopbx-bin
STACK_DB=postgres ../.github/test-stack/contract.sh cases /tmp/neopbx-bin
```

The suite needs no web app in the binary. A pull request that touches the server runs the matrix of
every route and role, and the cases of the areas it touches, on SQLite (`CONTRACT_CASES`; the areas
are in `.github/ci/areas.py`, where a new group gets its place). On main the CI job "contract" runs
both layers on SQLite and on PostgreSQL. To run the tests against a server you started yourself:

```sh
cd neopbx-server/console/contract
CONTRACT_URL=$(../../../.github/test-stack/up.sh url main) \
CONTRACT_SECRETS_DIR=$(../../../.github/test-stack/up.sh secrets main) \
go test -tags contract -count=1 -run '^TestCases$'
```

Run `go test` in this folder without a package argument, else it hides the summary of a passing
run. A second run on the same server sees what the first one wrote and differs; use a fresh one.
One group runs alone too, on a fresh server or after `up.sh reset <name>`, which puts a SQLite stack
back to its seed in a few seconds: `-run '^TestCases$/^people$'`.

Each group passes alone and in a whole run, with the same goldens (#2549):

- Before the groups every role signs in and picks English. A browser that stepped up is not used
  again after its group, so a group that needs a step-up has a case for it.
- A group puts back what it changes. One that cannot (it ends a seeded status, a revoked token stays on
  the list) stands in `runFirst` or `runLast` in `cases.go` with the reason.
- An id that happens to equal a captured one of another kind takes its name in the golden: `PlainIDs` on
  the case keeps `<id>`.

`contract.sh alone` proves it: it puts the server back to the seed before each group (`CONTRACT_RESET`), on four servers side by side.
CI runs it at night and in runs started by hand.

| Variable | Meaning |
|---|---|
| `CONTRACT_URL` | The server to test. Required. |
| `CONTRACT_SECRETS_DIR` | The test stack's secrets folder: `e2e_password` and the secrets cases send. Required. |
| `CONTRACT_RECORD` | `1` writes goldens from this run instead of comparing. |
| `CONTRACT_REWRITE` | With `CONTRACT_RECORD=1`, a regular expression of the golden names to write (`cases/users/.*`); the other goldens are compared. |
| `CONTRACT_GOLDEN` | The golden folder. Default `testdata/golden`. |
| `CONTRACT_TIMEOUT` | The limit for one request. Default `30s`. |
| `CONTRACT_RESET` | A command that puts the server back to its seed. With it, each group of the cases runs after a reset. |
| `CONTRACT_PART` | With `CONTRACT_RESET`, `2/4` runs the second of four parts of the groups. |

Subtests are named `TestMatrix/<role>/<group>.<METHOD>_<path>` and
`TestCases/<group>/<role>/<case>`, so a failure names the request it is about.

## A case for a new route

A new route gets its operation in openapi.json, a line of the matrix by itself, and a case. Put
the cases of an area into `cases_<group>_test.go`, one `contract.Group` call in an `init`
function:

```go
//go:build contract

package contract_test

import (
	"net/url"

	"github.com/neodeskapp/neopbx/neopbx-server/console/contract"
)

func init() {
	contract.Group("extensions",
		contract.Case{Name: "list", Path: "/api/extensions", Query: url.Values{"limit": {"10"}}},
		contract.Case{
			Name: "create", Method: "POST", Path: "/api/extensions",
			Body:    map[string]any{"number": "210", "name": "Reception"},
			Capture: map[string]string{"extension": "data.id"},
		},
		contract.Case{Name: "read", Path: "/api/extensions/{extension}"},
		contract.Case{
			Name: "create-without-number", Method: "POST", Path: "/api/extensions",
			Body: map[string]any{"name": "Reception"}, BadBody: "number is required",
			Roles: contract.Roles("owner"),
		},
		contract.Case{Name: "delete", Method: "DELETE", Path: "/api/extensions/{extension}"},
		contract.Case{Name: "delete-left", Method: "DELETE", Path: "/api/extensions/{extension}", As: "owner"},
	)
}
```

- The cases run in the order listed, once per role, least privilege first. `Roles` limits a case
  to some roles; the default is all seven.
- `Capture` takes a value out of the answer (`"data.id"`, `"header:Location"`,
  `"cookie:<name>"`). `{name}` in a later path, query, header or body of the same turn is
  replaced by it; a body string that is only `"{extension}"` gets the value with its type. A
  variable nothing captured is `999999999`, so a role that could not create the extension asks
  for one that does not exist and shows its refusal.
- `As` sends a case as one fixed role in every role's turn: setup and cleanup. Leave the server
  as you found it: delete what a group creates, and add a `delete-left` case as the owner for
  what a role made but could not delete.
- A body follows the operation's request schema. A case that sends a wrong body on purpose says
  why in `BadBody`; the run fails when such a body follows the schema after all.
- `NoCSRF`, `NoSession`, `NoCookies`, `Headers`, `RawBody` with `ContentType`, `Multipart` and
  `FollowRedirects` shape the request. A sign-in of another account goes with `NoSession`, so
  the role's own browser keeps its session.
- `Covers` names routes a case stands for when its method and path do not say it.
- Name no group after an operating system or CPU (`windows`, `arm64`): Go would read the file for
  that system only.

`contract.Group` panics on a case it cannot run, so a mistake shows before the first request.

A route the matrix must not send a placeholder to (it ends the role's session, or everyone's) goes
on `matrixSkips` with its reason, and needs a case. A route no case can cover goes into
`caseExclusions` with its reason; keep that list short.

### Secrets and codes

A case sends a secret as `{secret:<name>}`: a file of the secrets folder (`e2e_password`,
`second_factor_totp_secret`, `expired_password_link`), or a value an earlier case of the turn took
with `CaptureSecret` (an API token, a sign-in challenge, a password link). A known secret is
masked as `{secret:<name>}` in every answer, message and golden, and a recording refuses to write a
golden that would hold one. `Compute` makes values from earlier ones: `totp(secret:x)` the current
two-factor code, `totp_next(x)` the next one, `fragment(secret:link)` the token after `#` of a
password link, as a secret.

Codes and step-ups count against a limit of ten per address in five minutes, and password changes
against three per person: keep the cases that send them few.

## Goldens

One file per matrix route (`testdata/golden/matrix/<group>/<METHOD>_<path>.json`) and per case
(`testdata/golden/cases/<group>/<name>.json`). `request` describes what was sent and is not
compared. `answers` holds each distinct answer once, with the roles that got it: the status, the
headers on the allowlist (`keptHeaders` in `answer.go`) and the body. JSON bodies are kept parsed;
any other body as media type, length, SHA-256 and its first 300 bytes.

Ids, times and tokens differ between two servers and between SQLite and PostgreSQL, so goldens
hold placeholders by rule (`placeholders.go`):

| Value | Placeholder |
|---|---|
| The string of a member named `id` or ending in `_id`, and each string of a member ending in `_ids` | `"{name}"` when it is the value of a variable the turn captured, else `"<id>"` |
| A string in the API's time form, `2026-12-05T14:03:05.123Z` | `"<time>"` |
| The value of a member named `token`, `secret` or `challenge` or ending in `_token` or `_secret`, in the form of a token, and each of `recovery_codes`, also where it shows elsewhere in the answer | `"<token>"`, after a prefix like `npt_` |
| The part after `#` of an address, when it is a token | `#<token>` |
| The server's address, the client's address, the product version | `<base>`, `<host>`, `<client-ip>`, `<version>` |
| A cookie's value, `Expires` and `Max-Age`; `ETag`; the numbers of the `RateLimit` headers and `Retry-After` | `<value>`, `<date>`, `<n>`, `<present>` |

An answer is compared after the same rules, so a placeholder says that the value is there and has
its form: an id sent as a number or a time without milliseconds stays as it is and fails.

What else changes from run to run is marked by hand, on a case (`Volatile`, `VolatileHeaders`) or
for a matrix route (`matrixVolatile`, `matrixVolatileHeaders` in `exclusions.go`):

- a path frees the value there; only its JSON type is compared (`"data.uptime_seconds"`, `"$"` for
  the whole body);
- `items[#]` frees the length of an array; every element is compared with the first, which the
  golden keeps as the sample;
- `@data.permissions` takes the elements in any order;
- `?data.last_seen_at` lets the member be missing; `?Vary` in `VolatileHeaders` lets the header be missing.

The marked values are masked in the golden (`"<volatile>"`, `0`, `false`, `{}`, `[]`).

## Recording

Goldens are recorded from the server. After a change that alters answers on purpose, or for a new
case, record the goldens it touches on a fresh server and look at the diff:

```sh
CONTRACT_RECORD=1 CONTRACT_REWRITE='cases/extensions/.*' ../.github/test-stack/contract.sh cases /tmp/neopbx-bin
CONTRACT_RECORD=1 CONTRACT_REWRITE='matrix/extensions/.*' ../.github/test-stack/contract.sh matrix /tmp/neopbx-bin
CONTRACT_RECORD=1 ../.github/test-stack/contract.sh all /tmp/neopbx-bin     # everything
```

`CONTRACT_REWRITE` must match the golden's whole name, its path under the golden folder without
`.json`. A recording without it writes every golden of the layer and removes the files no route
or case stands for any more. A recording still holds every answer against openapi.json and fails
when one departs from it.

Then check the new goldens on PostgreSQL, which no recording runs on:

```sh
STACK_DB=postgres ../.github/test-stack/contract.sh all /tmp/neopbx-bin
```

What differs there, and on a second fresh run, is a value that belongs to one run: mark it by hand
or make the server answer the same.

## Reading a failure

```
--- FAIL: TestCases/users/owner/read
    GET /api/users/{user} as owner differs from testdata/golden/cases/users/read.json
        status: expected 200, got 404
        body data.first_name: expected "Carlotta", got "Carla"
        body data: unexpected key "nickname" with value "Carl"
--- FAIL: TestCases/users/owner/read
    GET /api/users/17 answers what openapi.json does not describe:
        response 200 of GET /api/users/{id}: data.nickname: the schema has no member "nickname" (unevaluatedProperties is false)
```

The first line names the request, the role and the golden; each line after it is one difference.
The schema check names the operation and the path in the body. A member the server sends but
openapi.json lacks fails both; describe it in openapi.json, then record the golden. The run ends
with a summary per group, the count of answers held against openapi.json, and findings: requests
without an answer, sessions a request ended, requests slower than three seconds.
