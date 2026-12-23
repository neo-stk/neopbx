# Calls in the console: the call log, live calls and the overview

This page describes the console's call pages, their routes and commands, who may see what, and
how they are tested. The docs pages for people who run NeoPBX are written from it. The call
journal itself, routing and the engine are in [calling.md](calling.md) and [engine.md](engine.md);
the live events the pages follow are in [live-events.md](live-events.md).

## Who sees what

| What | Without a permission | With a permission |
|---|---|---|
| Calls in the call log and the live calls | the calls of the extension one has, and those of one had while it was one's own | `call.view`: the calls of the departments it reaches |
| Resolved names on `GET /api/calls/{id}` | names of one's own extension's devices, plus `queue_name` on queue segments for queues one's extension is an agent or supervisor of | `trunk.view` or `call.view` adds `trunk_name` for trunks open to its departments; `queue.view` or `queue.edit` adds `queue_name` in its departments; `device.view` or `device.edit` adds device names in its departments; callers who may not read the call get 404 |
| Why a call went where it went (`GET /api/calls/{id}/trace`) | none, 404 | `call.view` in the call's department; each rule, trunk and destination is named only with the permission that shows it |
| Ending a live call | one's own calls (API and command line) | `call.control`: any call of the departments it reaches, except an emergency call, which only the people on it end |
| Devices on the overview | one's own extension's devices | `device.view`: the devices of its departments |
| Trunks on the overview | none | `trunk.view`: the trunks the departments may use |

The live calls page itself needs `call.view` (its navigation entry and the page); a person without
it sees their own calls in the call log. A call's department is the caller's extension's, or the
DID's for a call from outside. A call of a department the permission does not reach answers 404.

## The call log (`/supervisor/calls`, `/phone/calls`)

The journal, newest first, 50 calls a page. Each row: when it started, who called (name and
number), who was called, the direction, the talk time, how it ended and the trunk. A call that is
still up says "Still up". A call to a help line says "Help line" where the number would be and has
no call back: the server keeps no number of it ([calling.md](calling.md#help-lines)).

Filters, all in the address so a link shows the same list: part of a number, the direction
(internal, inbound, outbound, emergency), how it ended (answered, not answered, busy, cancelled, not
reachable, failed and the other outcomes of the journal), an extension, a department, a trunk, and
the days from and to (whole days in the reader's time zone). The extension, department and trunk
filters show only when there is more than one to choose from; their names come from
`GET /api/calls/filters`.

A call flow's "Tag the call" step tags a call ([call-flows.md](call-flows.md)). The search finds
calls by a part of a tag, the API's `tag` filter by the whole tag without case, and the call's path
shows each tag as a step ("Tagged: order line").

A click on a call opens its details in a sheet: start, answer and end, direction, outcome, who
ended it, ring and talk time, department, trunk, the number called (DID), the caller ID as received
and as sent, the hangup cause, and the call's id to copy. Below them the timeline: the call's
steps (ringing, talking, dialling out; later parts add queues and voicemail) and its legs (the
caller, each device that rang, the trunk), each as a line of words and a bar on one scale from the
call's start. A leg of a web caller or phone app that sent its quality summary gets a section
"Call quality": the level with its main reason, the score, the means, the worst ten seconds and the
share of each level ([call-quality.md](call-quality.md)). The technical details of the call's page
list under "Why it went there" what the server decided: the rules, the office hours, the trunks tried and why one did not take the call
([calling.md](calling.md#why-a-call-went-where-it-went)). It shows with `call.view` only, and not for calls
from before the server kept it.

**Export CSV** (the page's one primary action) writes the calls of the current filters into a CSV
file, at most 100,000, and says how many it holds. The file is UTF-8 with a byte order mark, comma
separated, times in UTC (RFC 3339 with milliseconds), numbers as text when a spreadsheet would read
them as a formula. Each export is written to the audit log (`call.exported`, with the filters and
the number of rows).

When a call ends, the first page loads again a moment later. While live updates are paused it
says "New entries, show them" instead.

## Live calls (`/supervisor/live`)

The calls up now: the caller, who was called (who answered, once someone did), the state
(connecting, ringing, talking, on hold), the trunk ("Internal" without one), since when, and a
timer since the answer (or the start). A search box filters the list in the browser.

The page loads `GET /api/calls/live` once and then follows the console's live events: a call
appears, changes and disappears without a reload. A `resync` frame or a change of the link to
Asterisk loads the list again. While live updates are paused the list holds still, the timers
stop, and "New entries, show them" loads it once.

**End call…** in a row's menu (with `call.control`) asks first ("End this call?") and ends the call
for every side (`POST /api/calls/{id}/hangup`), except someone else's emergency call; a toast says it was ended or why not. Each hang-up
is written to the audit log (`call.ended`).

The list stays responsive with 200 calls: the table renders only the rows in view above 100 rows,
and the socket sends at most four frames a second.

## The overview (`/`)

The first page after sign-in, in sentences and rows:

- the link to Asterisk: connected, not reachable (calls in progress go on, new calls get only the
  failsafe) or switched off, with a link to the Asterisk page for `server.config`;
- the calls up now, with a link to the live calls (or the call log without `call.view`);
- "Registered devices: 9 of 13." and the devices, those that are on but not registered first;
- with `trunk.view`, "Trunks up: 1 of 2 that are on." and each trunk with its state (up, down, not
  known yet, off), its registration as Asterisk names it, and its calls now.

It loads again after a live event that changes it (a call starts or ends, a registration, a
trunk, the link) and every 30 seconds, unless live updates are paused.

## Routes and commands

| Route | Command | What |
|---|---|---|
| `GET /api/calls` | `neopbx calls list` | the journal; filters `own`, `extension_id`, `direction`, `outcome`, `trunk_id`, `number`, `department_id`, `ended_by`, `from`, `to` |
| `GET /api/calls/{id}` | `neopbx calls show` | a call with its legs (with the quality a device measured), segments and resolved trunk, queue and permitted device names |
| `GET /api/calls/{id}/trace` | `neopbx calls trace` | why the call went where it went |
| `GET /api/calls/export` | `neopbx calls export -o calls.csv` | the journal as CSV, the same filters |
| `GET /api/calls/filters` | `neopbx calls filters` | departments, extensions and trunks the log can filter by |
| `GET /api/calls/live` | `neopbx calls live` | the calls up now |
| `POST /api/calls/{id}/hangup` | `neopbx calls hangup` | end a call |
| `GET /api/me/missed-calls` | (app) | unseen missed calls count and `seen_at` watermark for the signed-in account's own extension (no extra permission) |
| `POST /api/me/missed-calls/seen` | (app) | advance the signed-in account's missed-call `seen_at` watermark (by `seen_at`, own `call_id` or now) and notify their other devices via `calls.missed_seen` (no extra permission) |
| `GET /api/overview` | `neopbx pbx overview` | the state of the phone system as the person may see it |
| `GET /ws/console-events` | (socket) | the live events ([live-events.md](live-events.md)) |

openapi.json describes each route with its answers.

## Code

| Where | What |
|---|---|
| `neopbx-server/live` | the live state and its messages |
| `neopbx-server/console/livepush` | the events socket |
| `neopbx-server/console/routes/calling/calls.go`, `calllog.go` | the journal, live calls, export and filter routes |
| `neopbx-server/console/routes/overview` | the overview route |
| `neopbx-server/asterisk/simulated` | the simulated Asterisk for tests and demos |
| `web-ui/src/lib/api/calls.ts` | the schemas and calls of the pages |
| `web-ui/src/lib/calls/` | the pages' logic: the log's view and timeline, the live list, the overview |
| `web-ui/src/routes/(console)/calls/`, `+page.svelte` | the pages |

## Tests

```sh
cd neopbx-server
go test ./live ./console/livepush ./engine ./pbx ./asterisk/simulated ./cmd/devseed
go test ./console -run 'TestConsoleEventsSocket|TestTheJournal|TestTheExport|TestTheCallLogFilters|TestTheOverview'
go test ./console/livepush -bench LivePush -run '^$'
cd ../web-ui
npx vitest run tests/unit/calls
npx playwright test e2e/call-pages --project chromium   # with the stacks of test-stack.md
```

- Go: the socket follows the allow list, the session and the permissions while it is open
  (`TestConsoleEventsSocketFollowsTheAllowList`, `TestConsoleEventsSocketEndsWithTheSession`,
  `TestConsoleEventsSocketFollowsThePermissions`); 200 calls through the engine make a bounded
  stream (`TestTwoHundredCallsMakeABoundedStream`); the journal's filters, the export and its
  audit entry, the filter names and the overview by permission.
- Web: the log's view and timeline, the live list following events, the overview's words, the
  recorded answers against openapi.json (`tests/unit/calls`).
- Browser: the call log and the overview on the seeded server (`e2e/call-pages/calllog.spec.ts`); the
  live calls, ending a call, the pause, a group admin's view and 200 calls at once on a server with
  the simulated Asterisk (`e2e/call-pages/live.spec.ts`).

## Not built yet

- The call log does not show recordings, transcripts, summaries, quality or cost: they come with
  their parts (recording, speech, reports).
- Listen, whisper and barge, transfers and parking from the live calls come with the call centre
  and call control parts.
- The engine does not carry transfers out yet; a transferred call ends (calling.md).
