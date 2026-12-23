# Call control

The call control API lets a program act on calls the way a person does on a phone, and decide
where calls go: make a call for an extension, end, hold, resume, transfer and merge calls, send DTMF,
read the live state of calls, devices and extensions, follow every change over a websocket, and run
route points, numbers whose calls an application routes (3CX's route point). This page is the
contract for programs and describes the routes, the commands, the console and the tests. The docs
pages for people who run NeoPBX are written from it.

The code:

| Where | What |
|---|---|
| `neopbx-server/console/routes/calling` | Making, ending, holding, transferring and merging calls ([calls.md](calls.md), [transfers.md](transfers.md)) |
| `neopbx-server/console/routes/callcontrol` | Route points, their waiting calls, DTMF, the live state |
| `neopbx-server/routepoints` | Route points in the store and in the call engine |
| `neopbx-server/console/apievents` | The events socket `/ws/api-events` |
| `neopbx-server/console/authn/tokensocket.go` | The token checks of the socket |
| `neopbx-server/engine/dtmf.go` | DTMF into a call |
| `neopbx-server/pbxcli/mcphttp.go`, `console/routes/mcp` | The MCP endpoint over HTTP ([cli.md](cli.md)) |

## Who may do what

A program signs in with an API token (`Authorization: Bearer npt_...`). A token acts as the account
that made it, with all of its permissions or only the ones chosen when it was made, and read-only
tokens only read ([accounts.md](accounts.md)). The rules are those of every call route:

| What | Without a permission | With a permission |
|---|---|---|
| See a call, live or in the journal | the calls of one's own extension, and those that began on it while it was theirs ([calling.md](calling.md)) | `call.view` in the call's department |
| Act on a call (end, hold, transfer, DTMF) | for one's own extension | `call.control` in the extension's department and in the call's, `extension_id` in the body; never on someone else's emergency call |
| See devices in the state and the socket | one's own extension's | `device.view` in their department |
| See presence in the state and the socket | one's own extension's | whoever the presence list shows ([presence.md](presence.md#who-may-see-whom)); a scoped token needs `presence.view` |
| See and manage route points | none | `route.view`, `route.edit` in their department |
| See the calls that wait at a route point | none | `call.view` in its department |
| Route or reject a waiting call | none | `call.control` in the route point's department |

The column "Without a permission" holds for a full token, which follows its account. A scoped token
has no extension of its own: it reaches the account's extension, its calls and their events only
through the permissions it carries, like anyone else's. An event addressed to the account alone
goes only to a full token. A scoped token can still receive the event through a separate
permission in the event's department.

So a token for an application that answers a hotline carries `call.control` (and `call.view`) in
the hotline's department and nothing else: it can route the hotline's calls and act on the calls of
that department's extensions, and nothing outside it. A record the token's permissions do not reach
answers 404. In multi-company mode a route point's target must lie in its department; nothing
crosses companies.

## The live state

`GET /api/call-control/state` answers the calls, devices and extensions the token may see, in the
shapes of [live-events.md](live-events.md), and whether the link to Asterisk is up. A program reads
it once, then follows the socket.

## The events socket

`GET /ws/api-events` is a websocket for programs, opened with an API token in the Authorization
header (a session cookie is refused with 401, an address outside the console's allow list with
403). It sends the live events (calls, device registrations, trunks, presence, the link to
Asterisk) and the calls that wait at route points, each as one frame in the order it happened, as
an event of the webhook catalogue ([webhooks.md](webhooks.md)) without its id. Each frame reaches
only a token whose permissions reach it: the audiences of live-events.md, and a route point's calls
for `call.control` in its department.

The socket checks its token every 10 seconds: a revoked or expired token, a disabled account or a
change of the allow list closes it with 1008 and the reason `token refused`; a changed permission
changes what it gets from then on. What the program sends is read and dropped. A program that does
not read fast enough (1024 frames waiting) loses frames and gets `{"type":"resync"}` once; it then
reads the state again.

<!-- socket:begin -->
```json
{
  "type": "call.answered",
  "occurred_at": "2026-12-05T09:14:03.120Z",
  "department_id": "1",
  "data": {
    "id": "8b77f6ec61610162",
    "state": "talking",
    "direction": "internal",
    "department_id": "1",
    "trunk_id": "",
    "trunk_name": "",
    "emergency": false,
    "help_line": false,
    "on_hold": false,
    "from": {
      "extension_id": "1",
      "extension": "200",
      "name": "Clara Fernhill",
      "device_id": "1",
      "number": "",
      "trunk_id": ""
    },
    "to": {
      "extension_id": "6",
      "extension": "301",
      "name": "Ben Schulz",
      "device_id": "",
      "number": "301",
      "trunk_id": ""
    },
    "answered_by": {
      "extension_id": "6",
      "extension": "301",
      "name": "Ben Schulz",
      "device_id": "9",
      "number": "",
      "trunk_id": ""
    },
    "ringing_device_ids": [],
    "started_at": "2026-12-05T09:13:57.120Z",
    "answered_at": "2026-12-05T09:14:03.120Z",
    "ended_at": null,
    "outcome": "",
    "ended_by": "",
    "parties": [
      {
        "extension_id": "1",
        "extension": "200",
        "name": "Clara Fernhill",
        "device_id": "1",
        "number": "",
        "trunk_id": ""
      },
      {
        "extension_id": "6",
        "extension": "301",
        "name": "Ben Schulz",
        "device_id": "9",
        "number": "",
        "trunk_id": ""
      }
    ],
    "held_by": null,
    "adding": null,
    "kind": "",
    "fax": null
  }
}
```

```json
{
  "type": "route_point.call_offered",
  "occurred_at": "2026-12-05T09:14:03.120Z",
  "department_id": "2",
  "data": {
    "route_point_id": "1",
    "route_point_number": "250",
    "timeout_at": "2026-12-05T09:14:13.120Z",
    "call": {
      "id": "8b77f6ec61610162",
      "state": "ringing",
      "direction": "inbound",
      "department_id": "2",
      "trunk_id": "1",
      "trunk_name": "Main line",
      "emergency": false,
      "help_line": false,
      "on_hold": false,
      "from": {
        "extension_id": "",
        "extension": "",
        "name": "",
        "device_id": "",
        "number": "+493023125017",
        "trunk_id": "1"
      },
      "to": {
        "extension_id": "",
        "extension": "",
        "name": "",
        "device_id": "",
        "number": "250",
        "trunk_id": ""
      },
      "answered_by": null,
      "ringing_device_ids": [],
      "started_at": "2026-12-05T09:13:57.120Z",
      "answered_at": null,
      "ended_at": null,
      "outcome": "",
      "ended_by": "",
      "parties": [],
      "held_by": null,
      "adding": null,
      "kind": "",
      "fax": null
    }
  }
}
```
<!-- socket:end -->

## Route points

A route point is an internal number (in the number space, like an extension or a ring group) of a
department with a waiting time (1 to 300 seconds, 10 by default) and a fallback destination. DIDs,
inbound rules, IVR menus and forwards point at it as at any destination (kind `route_point`).

A call that reaches it:

1. waits and hears ringing; the journal opens the segment `route_point` with the route point as its
   target;
2. is offered: the webhooks that subscribe to `route_point.call_offered` and the sockets of tokens
   with `call.control` in the department get the call with `timeout_at`;
3. goes where an application sends it with `POST /api/route-points/{id}/calls/{call_id}/route`: a
   destination `{kind, id}` or a number (an internal number, or an outside number in E.164, which goes
   out with the rules and trunks of the call's department); the segment closes with `routed` and the
   target as its detail;
4. or ends as refused (cause 21) with `POST .../reject`; the segment closes with `rejected`;
5. or, when no application acted in time, goes to the fallback destination (the segment closes with
   `timeout`), or ends with the outcome `no_answer` when there is none.

A call that is routed twice, or that the caller hung up, answers 409 `route_point_call_not_waiting`.

```sh
neopbx route-points create --number 265 --name "Hotline router" --timeout-seconds 8 --fallback '{"kind":"extension","id":"6"}'
neopbx route-points calls 1
neopbx route-points route 1 8b77f6ec61610162 --number 301
```

```json
{"destination": {"kind": "queue", "id": "3"}}
{"number": "+493023125017"}
```

## DTMF

`POST /api/calls/{id}/dtmf` with `{"digits": "1#"}` plays the digits into an answered call for an
extension's party: the other parties hear them, as when that extension's phone sends them (a menu at
the far end, a door opener). Digits are 0 to 9, A to D, `*` and `#`, at most 40.

## Picking up a call

`POST /api/calls/pickup` picks up a call that rings at a colleague. Your own devices ring and show the
caller, and the one that answers takes the call; the colleague's devices ring on until then. When someone
else answers first or the caller gives up, your devices stop. Asking again for the same call while they ring
answers with the same pickup. The body names the call or the extension it
rings at; without either it is the call that has rung longest anywhere you may pick up:

```json
{"call_id": "3f2a9c1e0b7d4a55"}
{"ringing_extension_id": "6", "device_id": "9"}
```

Who may pick up what is the rule of the pickup code ([presence.md](presence.md#pickup)). It works only for
the account's own extension: a full API token picks up as its account does, and a token made for named
permissions gets `token_not_for_self`. `pickup_refused` answers a call you see but may not take;
`nothing_to_pick_up` also one you may not see. The call that rings your devices is a call of its own in the
log and ends with the outcome `feature`, or `nothing_to_pick_up` when you came too late.

## Routes and commands

| Route | Command | Permission |
|---|---|---|
| `POST /api/calls` | `neopbx calls make` | own extension, else call.control |
| `POST /api/calls/{id}/hangup` | `neopbx calls hangup` | own call, else call.control (never someone else's emergency call); the person a call rings for declines only their part ([transfers.md](transfers.md)) |
| `POST /api/calls/{id}/hold`, `/resume` | `neopbx calls hold`, `resume` | own extension, else call.control |
| `POST /api/calls/{id}/transfer`, `/merge` | `neopbx calls transfer`, `merge` | own extension, else call.control |
| `POST /api/calls/{id}/fax` | `neopbx calls fax` | own call only, into one's own fax box ([fax.md](fax.md#take-as-fax)) |
| `POST /api/calls/{id}/dtmf` | `neopbx calls dtmf` | own extension, else call.control |
| `POST /api/calls/pickup` | `neopbx calls pickup` | own extension, by the pickup rule of the extension it rings at |
| `POST /api/calls/{id}/park` | `neopbx parking park` | own call, else call.control ([parking.md](parking.md)) |
| `GET /api/calls/{id}/recording`, `POST` | `neopbx calls recording`, `calls record` | party, call.view, call.control ([recording.md](recording.md)) |
| `POST /api/calls/{id}/monitor` | `neopbx monitor start` | listen, whisper or barge; who may is in [supervisor.md](supervisor.md) |
| `GET /api/calls/live` | `neopbx calls live` | own calls, call.view |
| `GET /api/call-control/state` | `neopbx calls state` | signed in |
| `GET /api/route-points` | `neopbx route-points list` | route.view |
| `POST /api/route-points` | `neopbx route-points create` | route.edit |
| `GET`, `PATCH`, `DELETE /api/route-points/{id}` | `neopbx route-points show`, `update`, `delete` | route.view, route.edit |
| `GET /api/route-points/{id}/calls` | `neopbx route-points calls` | call.view |
| `POST /api/route-points/{id}/calls/{call_id}/route` | `neopbx route-points route` | call.control |
| `POST /api/route-points/{id}/calls/{call_id}/reject` | `neopbx route-points reject` | call.control |
| `GET /ws/api-events` | (socket) | an API token |
| `POST /api/mcp` | (MCP clients; `neopbx mcp` on standard input) | an API token |

Every change writes an audit entry: `route_point.created`, `route_point.updated`,
`route_point.deleted`, `route_point.call_routed`, `route_point.call_rejected`, `call.dtmf_sent` (with
the number of digits, never the digits), `call.pickup_started` (with the picker's extension and the call that rings their devices), and the actions of calls.md and transfers.md.

## The console

The **API** part of Settings › Integrations and API (`/admin/settings/integrations#api-reference`) links the OpenAPI description, names the API's address, the events
socket and the MCP endpoint, lists the event catalogue with an example of each event and, with
`route.view`, the route points; `route.edit` adds, changes and deletes them there.

## The MCP endpoint over HTTP

`POST /api/mcp` serves the tools of `neopbx mcp` to AI agents over HTTP, signed in with an API token
as Bearer; [cli.md](cli.md) describes the tools and the protocol.

## The audit of console actions

`TestEveryConsoleActionHasARouteAndACommand` (in `console`) reads the web app's source for every API
request a console page makes and fails when one is not described in `openapi.json`, or has neither a
command nor a reason in `pbxcli/commands.json`. With `TestEveryRouteHasACommandOrAReason` it is the
plan's audit that every console action has an API route and a command.

## Tests

```sh
cd neopbx-server
go test ./routepoints/ ./console/apievents/
go test -run TestDTMFThroughTheAPIReachesTheOtherParty ./engine/
go test ./console/ -run 'TestRoutePointRoutes|TestAPIEventsSocketFollowsTheToken|TestMCPOverHTTP|TestEveryConsoleActionHasARouteAndACommand'
```

- `routepoints`: against the fake Asterisk, a waiting call hears ringing and is offered on the bus,
  routing through another route point or to itself is refused, a routed call talks to its target
  and its segment says where it went, a call nobody routes goes to the fallback or ends, a rejected
  call ends with cause 21, the store's checks and the number space.
- `engine`: DTMF reaches the other party and not the sender, and is refused before the answer and
  for digits that are no DTMF.
- `console`: route points through the whole pipeline with department scoping and audit, the socket
  refusing a session and sending a token only what its permissions reach and closing on revocation,
  the MCP endpoint, the audit of console actions.
- `apievents`: the frames in this page are what the code sends (`TestTheDocsShowTheRealFrames`).

## Not built yet

These rows of the inventory stay open, each with an issue:

- Audio streaming of a participant (3CX's raw PCM) and requests over the socket.
- Attached data on calls and properties on numbers (3CX's DN properties).
