# Call flows

A call flow is a voice application built from components: prompts, menus, digit input,
recordings, conditions, requests to other systems, mails and transfers. It has a number of the
number space, so extensions dial it and DIDs, inbound rules, IVR options and other flows send calls
to it as the destination kind `call_flow`. People build flows in the editor, through the API
or with `neopbx call-flows`. How the editor is made is in [flow-designer.md](flow-designer.md).

The code:

| Package | What it is |
|---|---|
| `neopbx-server/callflows/expr` | The expression language: lexer, parser, type check, evaluation, templates |
| `neopbx-server/callflows` | The document, the components, the check, the store, the interpreter, the requester, the debugger and the ready-made flows |
| `neopbx-server/console/routes/callflows` | The API |
| `neopbx-server/serve_callflows.go` | Wires the interpreter to prompts, mail, the phonebook and the extension states |
| `web-ui/src/lib/callflows`, `web-ui/src/routes/(console)/admin/incoming-calls/call-flows` | The editor and the list page |

## The document

A flow is one JSON document, `format` `neopbx.call_flow` and `version` 1. The standalone JSON
Schema (2020-12) comes from `GET /api/call-flows/schema` or `neopbx call-flows schema --json`; the
same schemas are in openapi.json as `CallFlowDocument` and its parts, and a test keeps both equal to
what `callflows.Schemas` generates.

| Member | What it holds |
|---|---|
| `time_zone`, `language` | The zone date and time components use (empty: the server's) and the language of prompts (empty: the department's) |
| `variables` | Up to 100, each with `name`, `type` (`string`, `number` or `bool`) and `initial` |
| `nodes` | Up to 300, each with `id`, `type`, `label`, `x`, `y` and `config`, and `offset` when a person placed it by hand ([flow-designer.md](flow-designer.md#the-layout)) |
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
| Mails, SMS, team chat posts and webhook events together | 3 | 10 |
| Calls placed | 2 | 5 |

Requests, messages and calls placed count over all the flow's entries on one call: a flow the
call comes back to (after a call, from a sub-flow, through a transfer to itself) goes on counting
where it left off.

A call also stops after 100 steps in a row without waiting for the caller, and after it entered
flows 20 times (a flow that sends the call to itself, or flows that send it to each other; each
entry of a sub-flow and each way back counts): then the flow's fallback takes the call, once per call
and only when it is not a call flow, so two flows that are each other's fallback cannot send the call
between them without end. Otherwise the caller hears that the service is not available and the call
ends. A call also stops after 5000 steps in all its flows together, without a fallback. Flows run
each other at most 5 deep. The check warns at a transfer or a fallback that sends the call into the
flow itself (`transfer_to_itself`), or to a destination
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
transfer the call, enter or return from a sub-flow, place another call or play another prompt.

## Components

`GET /api/call-flows/components` lists each type with its category, fields, ports and whether it
waits for the caller. Ports are the outputs a node has; edges connect them.

| Type | Category | Ports | What it does |
|---|---|---|---|
| `start` | | `next` | Where every call enters; exactly one per flow |
| `play` | call | `next` | Says prompts, text or a recording; a key can stop it and goes on to the next menu or input |
| `menu` | call | its keys, `timeout`, `invalid` | Says the choices, waits for a key, repeats, counts wrong keys |
| `input` | call | `valid`, `invalid`, `timeout` | Takes digits with fewest and most digits, a stop key, timeouts and a check expression |
| `record` | call | `recorded`, `empty`, `not_kept` (may lead nowhere) | Records the caller after an optional beep (the catalogue's `tone.beep`), stops on silence, a key, the maximum length or the caller hanging up. The recording counts only when the caller was heard: at least `heard_ms` (500 by default) of it louder than `quiet_level` dBFS (-45 by default, which hears a soft voice on a mobile and not line noise). Else the step takes `empty` and the file is deleted, so a caller who says nothing until the silence limit, or waits and hangs up, leaves no message. A message the caller ends by hanging up is kept when it lasted a second and was heard: the flow takes `recorded` and runs on through every step that needs no caller (mail, HTTP requests, lookups, set, conditions, office hours, log), each once, to its end, and the call log's path shows them. It stops at a step that would talk to the caller, send them on or place a call; a limit or an error then sends nobody to the fallback. At a server stop, work a flow still has out finishes first, for at most the stop's timeout |
| `transfer` | call | `after_call` (may lead nowhere) | Sends the call to a destination or a number. When `after_call` leads somewhere and the other side hangs up first in a call of two, the caller comes back there with the flow's variables (`engine.ValueAfterCall`), once; otherwise the flow ends. `reach` says what a number from a template may reach ([below](#numbers-from-a-template)) |
| `discord` | call | `no_answer`, `unavailable`; `not_allowed`, `ended`, `time_up`, `declined` and `sent_on` (may lead nowhere) | Connects the caller with the people in a Discord voice channel, by the channel's own rules for who may enter ([discord.md](discord.md#where-a-call-goes-on)), and goes on by how it ended, with the flow's variables and in the version the call was in. `alone_seconds` is how long the caller stays with nobody from Discord there (60 by default, 0 without end), `max_minutes` the longest call; the channel's own longest call holds too. What the caller hears is the channel's to say, unless the step does: `welcome` (`standard`, `none` or an announcement's key), `waiting` (`music` of `music_class`, `ringing` or `none`) and `mute_hint` (`on` or `off`). With `enter` set to `ring` the call rings in Discord for `ring_seconds` (30 by default) until somebody there answers or declines it by a button; `join`, the default, lets the caller in at once. `chat_message` (`on` or `off`), `sound_join`, `sound_leave` and `sound_ring` (`standard`, `none` or an announcement's key) say what happens in Discord where the channel's settings should not count; a call that rings always has its message. A declined call takes `declined`, or `no_answer` while that leads nowhere; `sent_on` is for the **Send on** button, which is there only when this way leads somewhere. A caller who may not enter takes `not_allowed`, or `unavailable` while that leads nowhere; the trace and the call's Discord stretch name the reason (`not_allowed`, `wrong_pin`, `busy`, `lost`, `no_message`). Without a way for `ended` or `time_up` the call ends there. The time in the channel does not count against the flow's, nothing of it is recorded, and the channel's own fallback is not used |
| `disconnect` | call | | Says its prompts and hangs up |
| `set_language` | call | `next` | Speaks another language from here: the flow's prompts and the menus, queues, voicemail boxes and flows the call goes on to; the caller's choice wins over a queue's or box's own language. A language the server has no sound pack for (English it always has) is refused at the step (`language_no_sounds`) |
| `speech_input` | call | `recognized`, `no_match`, `error` | Records what the caller says and turns it into text with the speech-to-text engine of Settings › Speech ([speech.md](speech.md)); without a ready engine it takes `error` at once |
| `condition` | logic | its branch ids, `else` | Takes the first branch whose expression is true |
| `date_time` | logic | `match`, `no_match` | Checks weekdays and times, dates and the number dialled in the flow's zone |
| `office_hours` | logic | `open`, `closed`, `break`, `holiday` | Goes on by the state of a schedule ([office-hours.md](office-hours.md)) |
| `set` | logic | `next` | Gives variables new values from expressions |
| `loop` | logic | `repeat`, `done` | Goes round a number of times, then takes `done` |
| `log` | logic | `next` | Writes a line into the server's log and the test trace |
| `sub_flow` | logic | `done`, `error` | Runs another flow's published version in the same department, even in a single company. The other flow's variables named like the step's `inputs` start with their values; when it reaches `go_back`, the step's `outputs` take the values of its variables of the same name and the call goes on at `done` with this flow's variables as they were. A flow that does not exist, is not published, is out of reach, is the flow itself or would run more than 5 deep takes `error`. A try runs the other flow's published version too |
| `go_back` | logic | | Hands the call back to the flow that ran this one with `sub_flow`; a flow nobody ran fails here and its fallback takes the call |
| `http_request` | tools | `ok`, `error` | Asks another system over HTTP and keeps values from its JSON answer |
| `lookup` | tools | `found`, `not_found` | Finds the caller's name and company: `phonebook` in the company phonebook, `providers` with the server's lookup providers of the flow's department ([lookup.md](lookup.md)), the first in their order that knows the number, each with its own address guard and cache; they get only a number in E.164, other text takes `not_found`, and so does a call that may be the emergency service calling back |
| `email` | tools | `sent`, `failed` | Sends a mail through the mail queue ([mail.md](mail.md)); `recording` names the variable of a record step whose message goes along as a WAV file ([below](#messages-callers-leave)) |
| `send_sms` | tools | `sent`, `failed` | Queues an SMS through the chat part's outbox ([chat.md](chat.md)): to the caller by default, from the number called when it takes SMS, else from the first SMS number of the flow's department. It goes into the open conversation with the number, or into a closed one that waits for nobody; an answer opens a conversation as any other. A contact who sent STOP, a number turned off, the channel off and emergency numbers take `failed`. The call goes on at once; the provider is asked by the outbox |
| `chat_post` | tools | `sent`, `failed` | Writes a message into the team chat of the flow's department, with the flow's name as its author; the members are told as for any message |
| `webhook_event` | tools | `next` | Queues the webhook event `call_flow.event` ([webhooks.md](webhooks.md)) with the step's name for it, the call, and the values of the variables the step names, for the webhooks of the flow's department and of the whole server |
| `make_call` | phone system | `next` | Rings an extension and calls a number from it, now or after the caller hung up. `reach` says what a number from a template may reach ([below](#numbers-from-a-template)) |
| `tag_call` | phone system | `next` | Tags the call with a word or a few (1 to 40 characters), kept in the journal as a segment of kind `tag` with the tag as its detail; the call log filters by it (`GET /api/calls?tag=`, whole tag, without case) and its search finds it. A tag is kept once per call |
| `show_caller_as` | phone system | `next` | Sets the caller's name the phones show from here, a template such as `VIP {{caller.name}}`: in the record, on the live call, on the phones of the call and on those it rings later. Whitespace folds to one space and other control characters are dropped, at most 80 characters. A lookup provider's name that arrives afterwards does not replace it |
| `record_call` | phone system | `next` | `yes` records each answered conversation separately, subject to the parties' recording protections. Recording stops before a survey. `no` overrides automatic recording and stays in force across flows until the caller agrees to a new question. Leaving a message (`record`) and speaking to a `speech_input` step make separate recordings. The check warns (`record_without_yes`) when a path from silence or a wrong key leads to a recording step |
| `queue_status` | phone system | `available`, `busy`, `nobody`, `error` | Goes on by a queue's agents: one free, all logged-in ones busy, or nobody logged in; keeps the callers waiting and the longest wait in seconds. A queue out of the flow's reach (another company's in multi-company mode) takes `error` without being read, also on a draft called from one's own phone |
| `agent_login` | phone system | `done`, `not_agent` | Logs an extension in to a queue (`action` `login`) or out of it (`logout`), or of every queue it is an agent of when `queue_id` is empty, as the agent codes `*62` and `*63` do; the change counts as `call_flow` in the queue's history, and the audit entry names the extension, the call and the flow. It acts only for the extension whose own phone dialled the flow, on a call that came there directly: a call that was transferred, diverted, forwarded, picked up or parked on the way, or that the server placed for someone, changes nobody's log-in and takes `not_agent` (its trace says the call was handed on), as do a caller from outside, an extension that is no agent there, and a queue out of the flow's reach. A try in the editor logs nobody in or out |
| `extension_status` | phone system | `next` | Keeps what an extension is doing in a variable. Who edits the flow may newly pick only an extension whose status they see ([presence.md](presence.md#who-may-see-whom)); one the flow asks for already stays (403 `call_flow_extension_status_not_allowed`) |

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
- Names: the flow's variables and the built-in `caller.number`, `caller.name`,
  `caller.original`, `call.id`, `call.did`, `call.language`, `call.seconds` (how long the call has
  been going, waits included), `flow.id`, `flow.version`. `caller.number` and `caller.name` are
  the person on the line now: after a transfer or a join, the one who was transferred in, never
  whoever started the call. A person of the phone system is named by their extension's number,
  also one who took the call on their own mobile; a party from outside by the number in E.164
  (`+493023125017`), however the line writes it; a caller who hid their number by no number and no
  name, however they reached the flow. `caller.original` is the number the call started from; a
  flow cannot set it. The webhook event of a flow carries the same caller as `caller.number` and
  `caller.name`.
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
- steps with a number from a template for which nobody chose what it may reach
  (`number_reach_internal`, `number_reach_open`, warnings);
- type and name errors in expressions, settings out of range, prompts and their placeholders,
  destinations, extensions and office hours the department cannot reach, unknown secrets, headers
  that cannot be set, time zones, languages and numbers.

`POST /api/call-flows/check` checks a document without saving it; the editor calls it 500 ms after
each change and shows the findings at the steps, at the settings and at the ends of ways that lead
nowhere.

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
- A flow, or any other destination, that a published flow points at (a transfer, the fallback, a
  sub-flow, an extension it calls or checks, a queue its `queue_status` step checks) is not deleted: the delete answers
  `destination_in_use` until that flow publishes a version without it or is deleted itself (#592).
  Drafts do not hold it; their check names the step once it is gone. A publish checks what the
  flow names in the transaction that saves it, and a delete waits for a publish in progress and the
  other way round (a transaction lock on PostgreSQL, the one writer on SQLite), so nothing deleted
  at the same moment slips into a published version (#1763).
- In multi-company mode a flow moves to another department only when what its published version
  points at (destinations, extensions, queues it checks, office hours) lies there, and a record moves to another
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
- In an HTTP request or lookup, **More settings** lets you choose **Play while waiting**
  (`while_waiting`). The flow prepares any speech first, then plays up to 20 items while it
  asks for the answer. It takes one exit once both finish. An early answer or request timeout
  waits for the prompt to end. If the prompt cannot play, the request still runs. Hanging up
  or reaching the flow's time limit stops the wait. Work after a recorded message can still
  run without a caller and skips the prompts.
- A transfer to a destination checks it against the flow's department. A transfer to a number
  resolves internal numbers through the directory; anything else becomes E.164 through the
  server's number plan and goes out as `external_number` through the call rules.
- In multi-company mode a transfer and `make_call` follow the engine's reach rule
  ([calling.md](calling.md)) for every kind of destination (#584): what they reach must lie in the
  call's department and in the flow's, also for a call without a department. Anything else is an
  error, which takes the fallback.
- A flow that takes over a call starts without the hold music of a blind transfer or of a parked
  call that came back, as every destination that talks to the caller does
  ([transfers.md](transfers.md)). After a queue, the flow starts once the caller has
  left the queue's waiting music: Asterisk lets them out a moment after the server asked, and a
  prompt played in that moment would be lost (the engine waits at most two seconds).
- An error or a limit that allows a fallback sends the call there. The fallback follows the same
  reach rule as a transfer: in multi-company mode it must lie in the call's department and in the
  flow's, also for a call without a department. Without a fallback, or with one out of reach, the
  caller hears that the service is not available and the call ends.
- The call's journal gets a segment `call_flow` with the flow as target, the result (`transfer`,
  `disconnect`, `error`, `limit`, `loop_limit`, `not_published`, `left`) and the path of node ids as
  detail ([calling.md](calling.md)).
- Each step is a segment of its own, `call_flow_node`: the flow as target, the step's type and id as
  detail (`menu:main`), when the call entered and left it, and the output it left by as result (`1` for a
  menu's key, `valid` for an entry), or how the flow ended there (`left` when the caller hung up). A record
  step names the recording it kept. A segment never holds what a caller typed into an `input` step. A menu with
  `hide_key` leaves with the result `key_hidden` instead of the key; `timeout` and `invalid` still show, and so
  do the steps after it, so let the keys lead to the same step when nobody should tell them apart. One
  call keeps its first 200 steps, then one segment without a detail and with the result `steps_cut`; after a restart the interrupted step goes on in its segment. The segments
  are in `GET /api/calls/{id}` and the webhook event `call.record`; the call page does not list them.
- A flow plays back only the recordings it made itself.

HTTP requests go through the server's SSRF guard. By default they reach only public addresses over
HTTPS. The settings `callflow.allowed_networks` (addresses or networks such as `10.20.0.0/16`, at
most 50) and `callflow.allow_http` open more; they need `server.config` and a step-up from browser
sessions (`GET` and `PATCH /api/call-flows/settings`). Answers are read up to the node's byte limit
and cut there.

### Messages callers leave

What a caller says at a `record` step becomes a recording of the recording part
([recording.md](recording.md)) with the reason `call_flow_message`. It belongs to the flow's department,
so people with `recording.view` there find it under Recordings, and an extension that left it sees its own.
Encryption, archive, storage limit, transcripts and the webhook event `recording.ready` are those of every
recording. Messages are kept for a time of their own, 30 days unless the setting **Keep messages from call
flows for (days)** or a recording rule's own days say otherwise ([recording.md](recording.md#settings)).

The recording rules for the caller apply before the step records:

- A rule with a notice plays it first, once per call. With an objection key the caller can refuse; with a
  key to agree, only that key lets the step record.
- Nothing is recorded for an extension whose rule keeps others from recording it, for a caller whose last
  answer to the flow's own recording question was no yes, on a call to a help line, on an emergency call, on
  a fax, while the recording storage is full, when the notice does not play to its end, or when the file
  could not be kept. A `recording` segment says why (`objected`, `refused`, `storage_full`, `notice_failed`,
  `not_kept`).
- The step then takes `not_kept`, where the flow says what happens, for example a transfer to a person. A flow
  that leaves `not_kept` unconnected plays `flow.not_available` and takes `empty`, as after silence. A caller who
  objects hears `recording.objected` either way, and no `flow.not_available` after it. The two ready flows for
  messages say `flow.not_available` and goodbye there.
- A message that is lost because the storage is full, the notice does not play or the file cannot be kept, also
  one given up later, writes an event (`recording.message_no_room`, `recording.message_no_notice`,
  `recording.message_lost`) with the flow's name and the call's id. Admin home counts those of the last 7 days.
- After a record step that kept nothing, also because the caller said nothing, the prompt `flow.recorded`
  ("Your message has been recorded") is left out, whichever step says it.
- A rule with the mode `never` without protection does not stop a message: it is about conversations, and
  the caller speaks after the beep on purpose.

A message goes through the queue of every recording: when the database takes no row, it is tried again for up
to an hour, and nothing hears of the message before its row and file are there. A caller waits at most two
seconds for that. The check for silence before it takes about a tenth of a second, and at most five seconds when
Asterisk does not hand over the recording. Then the step takes `recorded`, a `recording` segment says `pending`, and the caller hears
neither that the message was recorded nor that it was not. The message is saved beside the call, and the segment
then says `kept` or `not_kept`, also after the call; the webhook event `call.record` has what it said when the call
ended. A mail step
that sends it along goes on at once too, and its mail waits up to two minutes for the file; after that it goes
out without the file and says so.

Asterisk's copy stays until the call ends, so the flow can play the message back, and goes then. An hourly
job removes copies a stopped server left after a day. What `speech_input` hears is deleted as soon as it was
turned into text.

A mail step can send the message along. The audio then leaves the server by mail, so:

- setting, changing or publishing such a step, importing a flow with one or moving it to another department
  needs `recording.view` in the flow's department besides `callflow.edit`; otherwise the request answers 403
  `call_flow_recording_mail_not_allowed`. A ready flow made by someone without it starts without the file.
- the recipient is one address typed into the step, never a variable (`mail_recording_recipient`), and the
  variable is one a record step fills (`mail_recording_invalid`).
- only a message of the same call and the flow's department goes along. The mail queue keeps a reference and
  reads the file when the mail goes out; a message deleted before that is not sent.
- a file over the limit for voicemail mails (Voicemail, settings, 10 MB by default) stays on the server, and
  the mail says so. So does one for which there is no message.

### Across a restart

A call in a flow goes on when the server restarts or updates (#2016) while the flow plays to the
caller or waits for their keys, at these steps:

| Step | After the restart |
|---|---|
| play | its prompts play again from their start |
| menu | it asks again, with all its tries |
| input | it asks again for the whole entry |
| disconnect | the goodbye plays again, then the call ends |
| transfer | the destination's own takeover applies (an extension that rings, a queue, a park slot, a menu) |

The flow keeps its variables, its rounds of loops, its path and its time limit. The variables stay
in the server's database (table `callflow_vars`, sealed with the server secret like the flows'
secrets), never in Asterisk, so what a caller entered or a request returned goes on across the
restart too. A flow that holds only its defaults writes no row. The server writes the row beside
the call engine, so a slow database holds up no call, and the call's snapshot names the row's
version only once it is written. A flow whose variables take more than 64 KB is not handed over.
At the start the server reads the rows before it takes calls over. A row that is missing, cannot
be opened or is from another step ends the flow as a failed read: the call goes to the flow's
fallback, or the caller hears that it is not available. The row goes when the call leaves the flow
or ends; the rows of calls the new server did not take over go a minute after its first connection
to Asterisk.

A call at any other step ends at a restart: a request, a lookup, a mail, a message, a recording,
speech, a consent question, a Discord channel, a step that sets variables, a flow run by another one (a sub-flow) or
going on after a call it put through, and a test call of a draft. A flow deleted or switched off
meanwhile tells the caller at once that it is not available; a step an edit removed sends the call
to the flow's fallback, or tells the caller. A variable an edit removed or gave another type takes
the flow's default. When the flows or the kept variables cannot be read from the database at the
start, the engine keeps the callers and tries again every two seconds, for up to 30 seconds.

### Messages across calls

The limit per call above bounds one call. Across calls, the texts, mails, team chat posts and
webhook events of flows have caps of their own, in the same settings:

| Setting | Default | What it caps |
|---|---:|---|
| `sms_per_flow_hour` | 20 | Text attempts by one flow in an hour |
| `sms_per_recipient_day` | 3 | Text attempts to one number by all flows in a department in 24 hours |
| `mails_per_flow_hour` | 60 | Mail attempts by one flow in an hour |
| `mails_per_recipient_day` | 100 | Mail attempts to one address by all flows in a department in 24 hours |
| `posts_per_flow_hour` | 120 | Team chat posts and webhook events of one flow together in an hour |

Each limit is 1 to 10000. People with `server.config` set them in the console under Settings,
Server, More, **Call flow messages**; a save needs a step-up. An attempt counts as soon as the
server admits it, even if queueing or delivery fails. Deleting a flow does not reset the department's daily recipient totals.
A message over a cap is not sent: the step takes `failed` (a webhook event
goes on at `next`), the call's record gets a segment of kind `call_flow_message` with the result
`refused` and the kind and reason as its detail (`sms:flow_hour`), and the home page lists the flow
under Needs attention for a day.

A flow texts as itself. It has no extension and keeps sending if the person who published it
leaves. The flow's department and the department handling the SMS number must both allow the
recipient. Chat checks their outbound blocks, the server's blocks and refused ranges, and the
country limits when it queues the text and before each delivery attempt. If the flow has moved,
Chat checks its new department. If the flow was deleted, Chat uses the department saved with
the queued text. It checks for emergency
numbers before adding the local area code. These checks also apply to numbers a caller typed or
said. A flow can text only mobile numbers at home and only explicitly allowed countries abroad
([security.md](security.md)). A draft tried from one's own phone sends no text (`sms:draft`).

If the text cannot be queued, the step takes `failed` and the call record gives the reason,
for example `sms:barred` or `sms:chat_contact_opted_out`. `sent` means chat queued the text.
The caller does not wait for the provider. A later delivery failure and its reason stay on the
chat message.

Adding or changing an SMS step, publishing a flow that has one, republishing a version with one
and moving such a flow to another department need the permission to send texts there
(`chat.view` in the flow's department) besides `callflow.edit`; otherwise the request answers 403
`call_flow_sms_not_allowed`. On publish, the error names the first SMS step by its label or ID.
The editor disables the SMS fields and the actions for a version with a text step. It names
the department in `sms_permission_required_in` on the flow and shows `sms_unavailable` from
each restricted version. Before you import a file or move a flow, the editor checks the target
department. A move checks both the saved draft and the published version. You can undo removal
of a text step until you save. After that, putting it back needs permission to send texts.
You can still remove a text step or edit the rest of the flow with
`callflow.edit`. Like saving a draft, restoring one through the API needs `chat.view` only if
it introduces a text step or changes an existing step's recipient or text. Restoring a draft
does not publish it.

## Test runs

`POST /api/call-flows/{id}/test` plays a call against the simulated phone system the engine tests
use, on its own clock. Nothing reaches a phone, a provider or a mail server.

The script names the caller's number and name, the number dialled, the start time, the keys the
caller presses (one entry each time the flow waits), what they do at each recording (`recordings`:
`speak` or `silent`; `silent_caller` decides for those without an entry), answers for each HTTP node, lookup results,
office hours states, speech results, extension states and how each queue looks (agents free, logged
in, callers waiting, the longest wait; a queue not named has nobody logged in), and how the caller's time in a
Discord channel ends (`discord`, by node). Office hours the
script names no state for take their own state at the start time. With `live_requests` the HTTP nodes send
real requests through the same guard as calls. A run takes the saved draft or the published
version.

The answer has the result, the path, every event with the time, node and port, the variables at the
end, the inputs used, the duration on the call's clock, and the mails, SMS, team chat posts and
webhook events the flow would have sent; a run sends none of them. The
editor plays it step by step ([flow-designer.md](flow-designer.md#trying-it)).

## A real call with the draft

`POST /api/call-flows/{id}/call-me` rings the person's own extension. When they answer, the call
runs the flow's saved draft through the phone system, as a call to the flow's number would, with
real prompts, keys, transfers, outbound calls and HTTP requests. The draft must pass the same
department checks as a published flow. It sends no SMS, mail, team chat post or webhook
event. The call record lists each skipped message by kind, without its contents. The flow follows
the success path and uses none of the limits across calls. Every other call to the number keeps running the
published version. It needs `callflow.edit`, an extension of one's own with a device online
(`no_extension`, `no_device_online`) and the phone system on. The audit log has
`call_flow.tested` with the call's id, and the call is in the call log like any other.

A person has one trial at a time. While their trial rings or runs, another one is refused with
`call_flow_trial_running`, and the editor says to hang up first. A trial whose call never came
up (no device rang, the attempt failed) frees the person at once. There is no other waiting time.

## Figures

`GET /api/call-flows/{id}/figures?days=7` (or 30) counts the calls that ran the flow from the call
log's flow segments and their paths: how many calls came through each step, how many went from one
step straight to another, and how the flow's visits ended. A call counts once per step and way,
also when it went round a menu twice or came back after a transfer. The journal cuts a path after
1000 characters; the step cut in half is left out. A call that tried the draft from one's own
phone has a segment of kind `call_flow_draft` and does not count. The map and the list show the counts at each
step and line when **More** is set to the calls of the last 7 or 30 days.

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
| `POST /api/call-flows/{id}/call-me` | Ring one's own phone with the draft |
| `GET /api/call-flows/{id}/figures` | The real calls of the last 7 or 30 days per step and way |
| `GET /api/call-flows/{id}/versions`, `versions/{version}` | The versions and one version's document |
| `POST /api/call-flows/{id}/versions/{version}/publish`, `restore` | Rollback and restore |
| `GET /api/call-flows/{id}/secrets`, `PUT`, `DELETE .../secrets/{name}` | Secret names, set and remove |

The command line has the same as `neopbx call-flows` ([neopbx call-flows](https://docs.neopbx.org/command-line/reference/call-flows)).

## Ready-made flows

`closed_hours` (the office hours, then the team or a message by mail), `menu` (1 for sales, 2 for
support), `recording_consent` (press 1 after the question to agree to recording the conversation;
an early key, silence, another key, a hang-up or a failed question never grants consent).
The press must start after the question finishes. Holding a key through the end does not count.
Use the recording question only in a menu and connect only the key it names to the recording step.
The call record shows when the question finished playing and the answer, or why there was none.
Changing the key also changes the spoken question. Other templates include
`survey_after_call` (the call goes to the team; when the other side hangs up first, the
caller rates the call with a key, which goes into the log; it speaks by text to speech), `queue_callback` (press 1 for a callback after the call, or wait in the queue),
`customer_lookup` (callers the phonebook knows go to their contact, the rest to the front desk),
`holiday` (holidays and closed days say so and hang up), `order_status` (asks the shop's API and
says the state, with a secret `api_key`) and `after_hours` (fixed times, then a message by mail).
What only the person can know (the destination, a mail address, who calls back) is left empty, so
the check names it at the step; the console fills in the department's office hours when the flow is
made. `POST /api/call-flows` with `template` starts a flow from one; without one a new flow plays a
short welcome and says goodbye. The sample company in devseed has an order line (680), messages
after hours (681) and a support triage draft (682).

## Numbers from a template

A transfer to a number and `make_call` have the setting `reach` (**May reach** in the editor), for a number with
expressions in it: `internal` for internal numbers only, `outside` for outside numbers too. The editor shows it only for
such a number, and a new step starts with `internal`. A number without an expression is the admin's and meets no rule here.
The rule is in `callflows/reach.go`, one for both steps.

It asks where the value comes from. A value is the caller's when it is

- a key, digits or speech of a `menu`, `input` or `speech_input` step;
- the caller's number or name, the number called, or any other built-in value except `call.id`, `flow.id` and
  `flow.version`;
- made in a `set` step with any of these in the expression, also only as the condition of `if`;
- handed over by a flow that runs this one, or given back by one it runs, when it is the caller's there.

The answer of an HTTP request or a lookup comes from elsewhere: "Ask the CRM who looks after this caller and transfer to that
mobile" works without a choice. Choose what the step may reach all the same; `internal` is the safe choice.

One step that fills a variable from the caller makes it the caller's in the whole flow, whatever way a call took.

| `reach` | The number is the caller's | It comes from elsewhere |
|---|---|---|
| `internal` | internal numbers | internal numbers |
| `outside` | outside numbers too, without premium, shared-cost, personal and short service numbers and the calling codes of no country such as +870 and +979 (`numbering.SpecialRate`). In a country without a number plan here (`numbering.KnownCountry`) only when the allowed countries that hold for the call name it | every number the call rules allow |
| not set (a step from before the setting) | internal numbers; the check warns with `number_reach_internal` | every number the call rules allow; the check warns with `number_reach_open` |

`make_call` without the setting calls the caller's own number back, except at those special rates. Block lists, refused
ranges, allowed countries, outbound rules, barring and the call limits hold in every case. For a number of the caller's a
transfer asks the call rules before it leaves the flow, so a refusal takes the same way as any other.

A transfer that is refused is an error of the flow: the fallback takes the call, or the caller hears that the service is not
available. `make_call` places no call and goes on at `next`. The trace and the server's log say why. Admin Home names the
published flows with a step under `number_reach_internal` (`call_flow_numbers_internal`) until a version with a choice is
published.

An emergency number the caller enters is left to the engine, whatever `reach` says.

## From a voice menu

`POST /api/call-flows/from-menu` (`neopbx call-flows from-menu`, the menu page's **Turn into a
call flow**) makes a flow that does what a voice menu does, on a number of its own: the menu's
office hours (breaks and holidays without their own destination use the closed destination,
or the menu if there is none), the greeting for every
language with what each key says, each key's destination, repeat, hang up and language keys, and
where calls go when no key or only wrong keys come. It is published when it checks clean. With
`move_numbers` the numbers that send calls to the menu send them to the flow, those the person may
change with `number.edit` (each a `did.updated` audit entry). Numbers that cannot reach the flow
or that the editor cannot change stay with the menu. The result counts them as `skipped`.

The answer lists what the flow leaves out: an uploaded greeting (the flow says the greeting's
prompt), dialling an extension during the menu, the language by the caller's number, greetings of
other languages and a key that went back to the menu before (it says goodbye). `dry_run` makes
nothing and answers only that list (200), which the sheet shows before anything moves. When the
list is not empty, `move_numbers` needs `accept_left` to name exactly what it holds, else the answer
is 409 `call_flow_menu_left_out`; the sheet leaves moving unticked then. Needs `callflow.edit` and
`ivr.view` in the menu's department; a menu out of reach answers `ivr_menu_not_found`.

A test runs the menu and the flow made from it on the fake Asterisk with the same keys (each key,
the time-out, wrong keys up to the limit, a repeat, the back key, an extension's number) and
compares what the caller hears and who rings: the only differences are those the list names.

## The editor

`/admin/incoming-calls/call-flows/{id}` shows the flow as a map that fills the window; why it is as
it is stands in [flow-designer.md](flow-designer.md). The code in `web-ui/src/lib/callflows`:

| File | What it is |
|---|---|
| `designer.svelte.ts` | The editor's one brain: the draft with undo, the names, the shape, and every edit; map, list, panel, picker and try-out work on it |
| `lanes.ts`, `layout.ts` | The flow's shape (lines, where ways meet, ways back) and where everything stands on the map |
| `list.ts` | The same shape as rows, for the list and the reading order of the map |
| `edits.ts`, `model.ts` | The edits as functions that return a new document |
| `sentence.ts`, `labels.ts`, `condition.ts` | Steps, lines and conditions in words |
| `FlowMap.svelte`, `FlowList.svelte` | The two drawings |
| `StepPanel.svelte`, `StepPicker.svelte`, `StepMenu.svelte` | The settings, "What should happen?", and a step's menu |
| `try.ts`, `TryPanel.svelte` | The try-out |

- The copy of a step is kept in the browser and written to the clipboard as JSON
  (`neopbx.call_flow_steps`), so it pastes into another flow and another server; pasted steps get
  free ids and bring the variables they use.
- Prompts are offered by what they say in the reader's language (`GET /api/prompts`, prompt.view);
  without that permission they are typed as catalogue keys.
- Without `callflow.edit` the same map and settings are there to read.
- **Publish…** lists what the draft changes against the published version, step by step.
- Under **More**: Call my phone with the draft, search, the calls of the last 7 or 30 days at each
  step and line, flow settings (variables, language, time zone, limits, fallback), name and number,
  versions, secrets, import and export of the canonical document, the keys, and delete. The fallback
  is also set at the start step. Trying a draft from your phone does not count as a call, even in a
  published flow the draft calls.

### A walk-through: the order line

The sample company's order line (number 680, `devseed`) reads as a list:

```text
When someone calls
Ask for 4 to 10 digits and keep them in order
  Entry fits
    Say "One moment, please. I am looking that up."
    Ask shop.example (GET)
      Answered
        Check which of these is true
          State is shipped
            Hang up, saying "Your order has been shipped and is on its way to you."
          Otherwise
            Go on at: Put the call through to 200
      Failed
        Go on at: Put the call through to 200
  Wrong entry
    Go on at: Put the call through to 200
  No key
    Hang up, saying "Goodbye."
Put the call through to 200
```

To see it work without a call: Try it, press `4711#`, and when the call stands at the request, answer
with the body `{"state":"shipped"}`. The caller hears the question, the wait sentence and the shipped
sentence; the map marks the six steps, and the variables `order`, `state` and `status` hold what was
typed and answered. The pictures of each step of this walk-through are on
the website's page for call flows (docs.neopbx.org, Phone system, Call flow editor); the
pictures live there, not in this repository.

## Tests

- `callflows/expr`: evaluation, errors with positions, short-circuiting, bounded strings, fuzzing.
- `callflows`: the check, the schema, the store on SQLite and PostgreSQL, every component on the
  fake Asterisk, the limits, the fallback, the visit limit, hang-ups, the requester and its guard,
  the debugger and the ready-made flows.
- `console`: the routes, department scope and a text for every refusal and finding; contract cases
  for every route.
- `calls`: calls through the real Asterisk ([call-tests.md](call-tests.md)): the order line, and a
  flow that speaks English, switches to German (heard by its own tone; the test speaker plays
  `language:prompt` tones) and goes on by `call.seconds`; and the queue check against the real queue
  Manager, one call for each way: Bob free, Bob on a call with Alice, Bob logged out; and a survey
  after the call: the caller talks with Bob, Bob hangs up, the caller hears the survey, presses 3 and
  hears goodbye, with two flow segments in the journal; and recording by the caller's answer: with
  "yes" and no rule the call is recorded, with "no" under a rule that records always nothing is;
  and the lookup providers: the real lookup part asks a fake NeoDesk, a known number goes to Bob, an
  unknown one takes "not found"; and a draft called from one's own extension: Alice answers her
  phone, hears the draft's prompt and talks with Bob, while a call from outside to the same number
  still hears the published goodbye.
- `web-ui`: see [flow-designer.md](flow-designer.md#tests).

## Not built yet

- A local text-to-speech engine: text items need the online service (#603).
- Parallel branches (#543) and steps to log agents in or out of a queue (#544).
- Power and predictive dialers (#547), call processing scripts per trunk or extension, route
  points and a holiday script type (#548).
- Reports on the steps of a flow; the figures in the editor count its calls.
- Deleting a flow or another destination leaves published flows that name it as they are; their
  transfer fails at call time and takes the fallback (#592).
