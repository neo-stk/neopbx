# Call flows

A call flow is a voice application built from components: prompts, menus, digit input,
recordings, conditions, requests to other systems, mails and transfers. It has a number of the
number space, so extensions dial it and DIDs, inbound rules, IVR options and other flows send calls
to it as the destination kind `call_flow`. People build flows on the designer page, through the API
or with `neopbx call-flows`. The plan for the designer is [flow-designer.md](flow-designer.md).

The code:

| Package | What it is |
|---|---|
| `neopbx-server/callflows/expr` | The expression language: lexer, parser, type check, evaluation, templates |
| `neopbx-server/callflows` | The document, the components, the check, the store, the interpreter, the requester, the debugger and the ready-made flows |
| `neopbx-server/console/routes/callflows` | The API |
| `neopbx-server/serve_callflows.go` | Wires the interpreter to prompts, mail, the phonebook and the extension states |
| `web-ui/src/lib/callflows`, `web-ui/src/routes/(console)/call-flows` | The designer and the list page |

## The document

A flow is one JSON document, `format` `neopbx.call_flow` and `version` 1. The standalone JSON
Schema (2020-12) comes from `GET /api/call-flows/schema` or `neopbx call-flows schema --json`; the
same schemas are in openapi.json as `CallFlowDocument` and its parts, and a test keeps both equal to
what `callflows.Schemas` generates.

| Member | What it holds |
|---|---|
| `time_zone`, `language` | The zone date and time components use (empty: the server's) and the language of prompts (empty: the department's) |
| `variables` | Up to 100, each with `name`, `type` (`string`, `number` or `bool`) and `initial` |
| `nodes` | Up to 300, each with `id`, `type`, `label`, `x`, `y` and `config` |
| `edges` | `from`, `port` and `to`; one edge per port |
| `limits` | `steps`, `seconds`, `requests`, `mails`, `calls` per call; 0 takes the default |
| `fallback` | Where a call goes on failure or a limit that allows a fallback; null says the service is not available and hangs up |

`ParseDocument` refuses unknown members, documents over 512 KiB and anything that is not format
version 1. `Document.JSON` writes the canonical form: lists are never null and configs carry every
member, so an export reads back as the same document.

The defaults and maximums of the limits:

| Limit | Default | Maximum |
|---|---:|---:|
| Steps (components one call passes) | 200 | 1000 |
| Seconds one call stays | 3600 | 14400 |
| HTTP requests and lookups | 10 | 50 |
| Mails | 3 | 10 |
| Calls placed | 2 | 5 |

A call also stops after 100 steps in a row without waiting for the caller, and after it entered
flows 20 times (a flow that sends the call to itself, or flows that send it to each other): then
the flow's fallback takes the call, once per call and only when it is not a call flow, so two
flows that are each other's fallback cannot send the call between them without end. Otherwise
the caller hears that the service is not available and the call ends. A call also stops after
5000 steps in all its flows together, without a fallback. The check warns at a transfer or a
fallback that sends the call into the flow itself (`transfer_to_itself`), or to a destination
whose way on can send the call back (`transfer_round`): another flow's published version, a ring
group's no-answer destination, a queue's overflow, a voice menu's keys and office hours, a route
point's fallback, a voicemail box's operator, an extension's forwarding, and so on from there.

Each flow has its own `max_seconds` limit. The total time a call can spend in flows is the
longest of those limits. Time outside flows, such as waiting in a queue or talking to a person,
does not count. For example, after 60 seconds in a flow and two minutes in a queue, a fallback
flow with a 90-second limit has 30 seconds left. When either time limit is reached, even in
the first flow or on entry, the caller hears that the service is not available and the call
ends. A key, playback or step timeout at that instant cannot send the call on. The flow
does not use its fallback.

If time runs out while the caller is leaving a message, recording stops before the
announcement. The same rules apply as when the caller hangs up: the flow checks the
recording, deletes silence and handles a spoken message through the steps that need no
caller. That work can finish after the deadline, even after the call ends. It cannot
transfer the call, place another call or play another prompt.

## Components

`GET /api/call-flows/components` lists each type with its category, fields, ports and whether it
waits for the caller. Ports are the outputs a node has; edges connect them.

| Type | Category | Ports | What it does |
|---|---|---|---|
| `start` | | `next` | Where every call enters; exactly one per flow |
| `play` | call | `next` | Says prompts, text or a recording; a key can stop it and goes on to the next menu or input |
| `menu` | call | its keys, `timeout`, `invalid` | Says the choices, waits for a key, repeats, counts wrong keys |
| `input` | call | `valid`, `invalid`, `timeout` | Takes digits with fewest and most digits, a stop key, timeouts and a check expression |
| `record` | call | `recorded`, `empty` | Records the caller after an optional beep (the catalogue's `tone.beep`), stops on silence, a key, the maximum length or the caller hanging up. The recording counts only when the caller was heard: at least `heard_ms` (500 by default) of it louder than `quiet_level` dBFS (-45 by default, which hears a soft voice on a mobile and not line noise). Else the step takes `empty` and the file is deleted, so a caller who says nothing until the silence limit, or waits and hangs up, leaves no message. A message the caller ends by hanging up is kept when it lasted a second and was heard: the flow takes `recorded` and runs on through every step that needs no caller (mail, HTTP requests, lookups, set, conditions, office hours, log), each once, to its end, and the call log's path shows them. It stops at a step that would talk to the caller, send them on or place a call; a limit or an error then sends nobody to the fallback. At a server stop, work a flow still has out finishes first, for at most the stop's timeout |
| `transfer` | call | | Sends the call to a destination or a number; the flow ends |
| `disconnect` | call | | Says its prompts and hangs up |
| `set_language` | call | `next` | Speaks another language from here: the flow's prompts and the menus, queues, voicemail boxes and flows the call goes on to; the caller's choice wins over a queue's or box's own language. A language the server has no sound pack for (English it always has) is refused at the step (`language_no_sounds`) |
| `speech_input` | call | `recognized`, `no_match`, `error` | Records what the caller says and turns it into text with the speech-to-text engine of Settings › Speech ([speech.md](speech.md)); without a ready engine it takes `error` at once |
| `condition` | logic | its branch ids, `else` | Takes the first branch whose expression is true |
| `date_time` | logic | `match`, `no_match` | Checks weekdays and times, dates and the number dialled in the flow's zone |
| `office_hours` | logic | `open`, `closed`, `break`, `holiday` | Goes on by the state of a schedule ([office-hours.md](office-hours.md)) |
| `set` | logic | `next` | Gives variables new values from expressions |
| `loop` | logic | `repeat`, `done` | Goes round a number of times, then takes `done` |
| `log` | logic | `next` | Writes a line into the server's log and the test trace |
| `http_request` | tools | `ok`, `error` | Asks another system over HTTP and keeps values from its JSON answer |
| `lookup` | tools | `found`, `not_found` | Finds the caller's name and company in the company phonebook |
| `email` | tools | `sent`, `failed` | Sends a mail through the mail queue ([mail.md](mail.md)) |
| `make_call` | phone system | `next` | Rings an extension and calls a number from it, now or after the caller hung up |
| `extension_status` | phone system | `next` | Keeps what an extension is doing in a variable |

Prompts come from the catalogue group `flow` (`flow.say_number`, `flow.say_digits`,
`flow.say_phone`, `flow.say_date`, `flow.say_time`, `flow.say_duration` and a few fixed sentences,
[prompts.md](prompts.md)), from the other groups, from text to speech (the text-to-speech engine of Settings › Speech; a text is left out
while none is set) or from a
recording the flow made earlier in the call.

## The expression language

Conditions, `set`, the check of `input` and templates in texts, URLs, headers and bodies use a small
language with its own hand-written parser. Nothing in it reaches the file system, the network or
the server's state, and it cannot loop.

- Types: string, number, bool. Literals `'text'` or `"text"` (escapes `\\`, `\'`, `\"`, `\n`,
  `\t`), numbers, `true`, `false`.
- Operators: `+` (adds numbers, joins strings), `-`, `*`, `/`, `%`, comparisons, `&&`, `||`, `!`
  with the usual precedence and short-circuiting.
- Names: the flow's variables and the built-in `caller.number`, `caller.name`, `call.id`,
  `call.did`, `call.language`, `call.seconds` (how long the call has been going, waits included),
  `flow.id`, `flow.version`.
- Functions: `len`, `upper`, `lower`, `trim`, `digits`, `contains`, `starts_with`, `ends_with`,
  `substr`, `replace`, `number`, `is_number`, `string`, `round`, `floor`, `ceil`, `abs`, `min`,
  `max`, `if`, and for the call's time in the flow's zone `hour`, `minute`, `weekday`, `day`,
  `month`, `year`, `today`, `time_of_day`.
- Templates: `Order {{order}} is {{status}}`. `{{secret.NAME}}` puts in a sealed secret and is
  allowed only in the URL, headers and body of an HTTP request; traces show it as `••••`.
- Limits: 4096 characters per expression, nesting 40 deep, strings up to 64 KiB.

The check types every expression against the flow's variables and names the field and the
position of a mistake. `FuzzParse` and `FuzzTemplate` keep the parser from panicking and check that
the canonical form parses back to the same tree.

## The check

`callflows.Check` returns the compiled program and a list of findings, each with `severity`
(`error` or `warning`), `code`, `node_id`, `field` and `params`. The API adds a `message` in the
reader's language. Errors stop publishing and test runs; warnings do not. It finds, among others:

- a missing or second start, duplicate ids, edges from or to nodes that do not exist, ports a node
  does not have, a port connected twice, open ports (warning);
- nodes no call reaches, groups of nodes a call never leaves, and loops that never wait for the
  caller (strongly connected parts of the graph);
- type and name errors in expressions, settings out of range, prompts and their placeholders,
  destinations, extensions and office hours the department cannot reach, unknown secrets, headers
  that cannot be set, time zones, languages and numbers.

`POST /api/call-flows/check` checks a document without saving it; the designer calls it 500 ms after
each change and marks the findings on the nodes, in the outline and in the panel.

## Drafts, versions and secrets

Tables `call_flows`, `call_flow_versions` and `call_flow_secrets` (migration 0029).

- A flow has a draft and published versions 1, 2, 3 and so on. Saving the draft never changes what
  calls run. `draft_changed` says the draft differs from the published version.
- Publishing checks the draft and stores it as the next version with a note. Calls run the newest
  version.
- Rollback publishes an old version again as a new version and leaves the draft alone. Restore
  copies an old version into the draft.
- Secrets (up to 20 per flow) are sealed with the server's secret and never read back through the
  API; only their names are listed. HTTP requests put them in at run time.
- Each secret goes to one host only (#587): the host given when it is saved, or without one the
  host every request of the draft that names it fixes in its URL (`call_flow_secret_host` when no
  request does or two name different hosts). A request whose rendered URL goes to another host is
  not sent and leaves by its error port, in a test run with live requests too, and a redirect to
  another host is not followed. Saving a draft in which a request now goes to another host removes
  the secrets it names, unless one is bound to the new host already (`call_flow.secret_deleted`
  with the reason `host_changed`). So someone with `callflow.edit` can use a flow's secrets but
  cannot send them to a host of their own.
- Deleting a flow releases its number and removes it as the destination of DIDs, rules and options.
- In multi-company mode a flow moves to another department only when what its published version
  points at (destinations, extensions, office hours) lies there, and a record moves to another
  department only while no published flow of the one it leaves points at it (#585). Both are
  refused with `used_by_another_company`.

A flow belongs to a department. `callflow.view` lists and reads flows of the departments a person
has it in; `callflow.edit` changes them. Every change writes an audit entry (`call_flow.created`,
`call_flow.draft_saved`, `call_flow.published`, `call_flow.rolled_back`,
`call_flow.version_restored`, `call_flow.secret_set`, `call_flow.secret_deleted`,
`call_flow.tested`, `call_flow.updated`, `call_flow.deleted`, `call_flow.settings_updated`).

## What a call does

The interpreter is an engine application ([engine.md](engine.md)). The resolver of `call_flow`
loads the published version through a cache that a publish clears, and enters the start node.

- Each node runs until it waits for the caller, for a timer or for an answer, then the program
  follows the edge of the port it took. A port without an edge counts as an error (the check
  warns about it).
- Blocking work (HTTP requests, lookups, mails) runs outside the engine loop and hands its result
  back through `Engine.Exec`; a result that arrives after the call moved on is dropped.
- A transfer to a destination checks it against the flow's department. A transfer to a number
  resolves internal numbers through the directory; anything else becomes E.164 through the
  server's number plan and goes out as `external_number` through the call rules.
- In multi-company mode a transfer and `make_call` follow the engine's reach rule
  ([calling.md](calling.md)) for every kind of destination (#584): what they reach must lie in the
  call's department and in the flow's, also for a call without a department. Anything else is an
  error, which takes the fallback.
- An error or a limit that allows a fallback sends the call there. Without a fallback the
  caller hears that the service is not available and the call ends.
- The call's journal gets a segment `call_flow` with the flow as target, the result (`transfer`,
  `disconnect`, `error`, `limit`, `loop_limit`, `not_published`, `left`) and the path of node ids as
  detail ([calling.md](calling.md)).
- Recordings are kept in Asterisk's recording folder under `callflows/` and removed after 30 days
  by a job. A flow plays back only the recordings it made itself.

HTTP requests go through the server's SSRF guard. By default they reach only public addresses over
HTTPS. The settings `callflow.allowed_networks` (addresses or networks such as `10.20.0.0/16`, at
most 50) and `callflow.allow_http` open more; they need `server.config` and a step-up from browser
sessions (`GET` and `PATCH /api/call-flows/settings`). Answers are read up to the node's byte limit
and cut there.

## Test runs

`POST /api/call-flows/{id}/test` plays a call against the simulated phone system the engine tests
use, on its own clock. Nothing reaches a phone, a provider or a mail server.

The script names the caller's number and name, the number dialled, the start time, the keys the
caller presses (one entry each time the flow waits), answers for each HTTP node, lookup results,
office hours states, speech results and extension states. Office hours the script names no state
for take their own state at the start time. With `live_requests` the HTTP nodes send
real requests through the same guard as calls. A run takes the saved draft or the published
version.

The answer has the result, the path, every event with the time, node and port, the variables at the
end, the inputs used, the duration on the call's clock and the mails the flow would have sent. The
designer draws the path on the canvas and lists the trace.

## The API

| Route | What it does |
|---|---|
| `GET /api/call-flows`, `POST /api/call-flows` | List (limit, offset, `q`) and create, from a template or a document |
| `GET /api/call-flows/components`, `schema`, `templates` | The catalogue, the JSON Schema, the ready-made flows |
| `POST /api/call-flows/check` | Check a document for a department or as a flow's draft |
| `GET`, `PATCH /api/call-flows/settings` | The guard settings |
| `GET`, `PATCH`, `DELETE /api/call-flows/{id}` | Read, rename, renumber, move, delete |
| `PUT /api/call-flows/{id}/draft` | Save the draft |
| `POST /api/call-flows/{id}/publish` | Publish the draft |
| `POST /api/call-flows/{id}/test` | Test run |
| `GET /api/call-flows/{id}/versions`, `versions/{version}` | The versions and one version's document |
| `POST /api/call-flows/{id}/versions/{version}/publish`, `restore` | Rollback and restore |
| `GET /api/call-flows/{id}/secrets`, `PUT`, `DELETE .../secrets/{name}` | Secret names, set and remove |

The command line has the same as `neopbx call-flows` ([neopbx call-flows](https://docs.neopbx.org/command-line/reference/call-flows)).

## Ready-made flows

`closed_hours` (the office hours, then the team or a message by mail), `menu` (1 for sales, 2 for
support), `queue_callback` (press 1 for a callback after the call, or wait in the queue),
`customer_lookup` (callers the phonebook knows go to their contact, the rest to the front desk),
`holiday` (holidays and closed days say so and hang up), `order_status` (asks the shop's API and
says the state, with a secret `api_key`) and `after_hours` (fixed times, then a message by mail).
What only the person can know (the destination, a mail address, who calls back) is left empty, so
the check names it at the step; the console fills in the department's office hours when the flow is
made. `POST /api/call-flows` with `template` starts a flow from one; without one a new flow plays a
short welcome and says goodbye. The sample company in devseed has an order line (680), messages
after hours (681) and a support triage draft (682).

## The designer

`/admin/incoming-calls/call-flows/{id}` shows the flow as a story ([flow-designer.md](flow-designer.md)):
each step is one sentence that reads from top to bottom ("Check the office hours Head office",
"Put the call through to Support line (600)"), and a step with several ways on shows each way as an
indented branch headed by when it is taken ("When closed, on a break or on a holiday"). Ways that
lead to the same step head one branch together.

- A step is written once, under the way that reaches it with the least indentation; every other way
  to it is a row "Go on at: …" that goes to it. A way that leads nowhere is a row "Nothing set here
  yet", and steps no call reaches come last under their own heading.
- Choosing a sentence opens its settings under it: the ones the step needs first, the rest and the
  label under More settings. A variable named in a setting is made when the flow lacks it, and a new
  step that keeps something (a recording, digits, speech) gets its variable at once.
- Add step (the + of a row, or Insert) asks "What should happen?" with the steps in plain words, a
  search, "Go on at another step" and the copied steps. A new step takes the place where it was
  added, and what came after it follows its first way on. Removing a step with one way on joins
  the ways around it; removing one with branches removes what follows only from it too, after a
  question.
- Copy, cut and paste take a step with everything that follows only from it. The copy is kept in
  the browser and written to the clipboard as JSON (`neopbx.call_flow_steps`), so it pastes into
  another flow and another server; pasted steps get free ids and bring the variables they use.
- The server's findings show at the step they are about, with a mark and the sentence; whole-flow
  findings show above the story. "Changes not published" lists what the draft changes against the
  published version, step by step.
- Search finds sentences, prompts, labels and ids, unfolds the branch and goes to the step; Enter
  goes to the next match.
- By keyboard: Up and Down go from row to row, Left folds a branch or goes to the branch above,
  Right unfolds, Enter or Space opens a step or follows a "go on at", Insert adds a step, Delete
  removes one, Ctrl+C, Ctrl+X and Ctrl+V copy, cut and paste, Ctrl+Z and Ctrl+Y undo and redo,
  Ctrl+F searches.
- Prompts are picked by what they say in the reader's language (`GET /api/prompts`, prompt.view);
  without that permission they are typed as catalogue keys.
- The map is the second tab: the same flow on a hand-written SVG canvas. Each node is a button named
  by its content; the arrow keys go to the nearest node, Shift with an arrow moves it, Enter opens
  the properties panel, whose outputs are selects, so every connection can be made without a
  pointer. The map uses no third-party graph library: the ones considered draw with their own DOM
  and CSS, which fights the console's tokens and dark mode, and none connects nodes from the
  keyboard.
- Try it saves the draft and opens the debugger: keys, the time of the call, the caller's number,
  office hours (as they are at that time, or a state picked for the try), HTTP answers. The result
  lists what the caller hears and presses, the path, and steps through it one by one; the story and
  the map mark the path.
- Import takes a file exported from any server into the draft; export saves the canonical document.

## Tests

- `callflows/expr`: evaluation, errors with positions, short-circuiting, bounded strings, fuzzing.
- `callflows`: the check, the schema, the store on SQLite and PostgreSQL, every component on the
  fake Asterisk, the limits, the fallback, the visit limit, hang-ups, the requester and its guard,
  the debugger and the ready-made flows.
- `console`: the routes, department scope and a text for every refusal and finding; contract cases
  for every route.
- `calls`: calls through the real Asterisk ([call-tests.md](call-tests.md)): the order line, and a
  flow that speaks English, switches to German (heard by its own tone; the test speaker plays
  `language:prompt` tones) and goes on by `call.seconds`.
- `web-ui`: unit tests of the model, the story (rows, folding, every edit, copy and paste, changes)
  and the canvas keyboard; Playwright tests of the story, the map, a try, ready flows and the seeded
  flows saved back unchanged against the seeded stack.

## Not built yet

- A local text-to-speech engine: text items need the online service (#603).
- Parallel branches (#543), and queue status and agent login components (#544).
- Mail attachments, such as a recording sent with the `email` component (#545).
- Recordings through the recording part, with its retention and encryption (#546).
- Power and predictive dialers (#547), call processing scripts per trunk or extension, route
  points and a holiday script type (#548).
- Journal segments per node; the path is in the flow's one segment (#549).
- Deleting a flow or another destination leaves published flows that name it as they are; their
  transfer fails at call time and takes the fallback (#592).
