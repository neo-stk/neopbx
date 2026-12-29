# Call queues

A queue takes callers in turn: each caller waits in a holding bridge with music on hold while the
queue offers them to its agents by a strategy, says their place and the expected wait, offers a
callback, and sends them on when they wait too long or the queue is full. Agents log in and out per
queue, take breaks and get a wrap-up time after each call. The engine counts everything it does, so
the live numbers and the reports come from NeoPBX itself.

| Package | What it is |
|---|---|
| `neopbx-server/queues` | The Manager: the state machine that runs every queue inside the call engine |
| `neopbx-server/queues/queuestore` | The tables, the checks, the Snapshot the Manager runs on, and the Service that ties them together: it gives the Manager a new Snapshot after every change of a queue and, through `Service.Follow`, after every change of core calling (a deleted agent's extension, a cleared destination, #361) |
| `neopbx-server/console/routes/queues` | The API |
| `web-ui/src/routes/(console)/queues`, `my-queues` | The console pages |

## The model

- A queue has an internal number from the number space (`calling.Reserve`, kind `queue`), belongs
  to one department and is a destination `{kind: "queue", id}`: a DID, an inbound rule, a trunk's
  default destination and the destinations of other queues can point at it.
- Its agents are extensions, in an order that the hunting strategies follow, each with a skill level
  (1 is the best, 5 the worst) and a login state for this queue. One extension can be an agent of
  many queues and is logged in or out of each one on its own.
- A break (`queue_breaks`) holds an extension back from every queue until it ends.

### The strategies

Every strategy offers a caller only to agents who are logged in, not on a break, out of their
wrap-up time and on no other call, and never offers one agent two calls at once. An agent whose
devices cannot ring (none registered) is passed over and tried again after two seconds.

| Strategy | Who rings |
|---|---|
| `ring_all` | every free agent at once; agents who become free join the ringing |
| `hunt` | one agent at a time, in the order of the list |
| `hunt_random_start` | one at a time in list order, from a random place for each caller |
| `round_robin` | one at a time, starting after the agent the queue offered a call to last |
| `longest_waiting` | the agent who has been free the longest |
| `least_talk_time` | the agent with the least talk time in this queue since the counters' reset |
| `fewest_answered` | the agent who answered the fewest calls of this queue since the reset |
| `hunt_by_threes_random` | three agents at a time, picked at random |
| `hunt_by_threes_prioritized` | three agents at a time, in list order |
| `skills_ring_all`, `skills_hunt_random_start`, `skills_round_robin`, `skills_fewest_answered` | the agents of one skill level, with ring all, hunt from a random start, round robin or fewest answered within the level |

An offer rings for `ring_seconds`. When nobody answers, the next agent or agents are tried; once
every free agent was tried, the round starts again after two seconds. An agent who lets an offer
ring out or declines it has missed it; `missed_calls_logout` logs them out of the queue after that
many misses in a row (the engine writes the logout with the audit action `queue.agent_logged_out`
and the reason `missed_calls`).

The skills-based strategies move between levels by `escalation`:

- `availability`: the best level that has a free agent;
- `time`: level 1 first, then the next level of the logged-in agents every `escalation_seconds`;
- `cumulative`: level 1 first, then the next level joins every `escalation_seconds`.

### Order and fairness

All callers of all queues wait in one order: queues with a higher `priority` first, then callers
whose number matches one of the queue's `priority_callers` patterns (`+4930*`, `*1234`, a whole
number, `*`), then by arrival. When an agent becomes free, the engine walks that order, so an
agent who serves several queues takes the caller of the higher-priority queue first, and callers
who arrived at the same moment are served in the order they arrived.

### What callers hear

`intro_prompt` and `comfort_prompts` name prompts of the catalogue or announcements of the admin's own
(`announcement.<id>`, [prompts.md](prompts.md#announcements)).

- The caller is answered and waits in a holding bridge of their own with the queue's music on hold
  class (`music_class`; empty is the default class; a class that does not exist is refused with
  `music_class_not_found`).
- `intro_prompt` plays when the caller enters; with `intro_full` no agent rings before it ends.
- Every `position_interval_seconds` the caller hears their place, with `announce_wait` also the
  expected wait: the queue's mean handling time (talk plus wrap-up) times the callers ahead per
  logged-in agent, rounded up to ten seconds and at most 30 minutes; nothing while the queue has
  answered no call to learn from.
- Every `comfort_interval_seconds` the next of `comfort_prompts` plays, in order or at random
  (`comfort_random`).
- Prompts are played through `queues.Announcer`. The server uses `queues.PromptPlayer`, which
  resolves them in the prompt catalogue (package `prompts`, the sound packs and the prompt sets'
  recordings) in the language the caller chose (a menu's language key, a call flow's language
  step), then the queue's `language`, then the server's, then English: the caller's choice wins
  over the queue's own language. The call tests use
  `queues.DefaultTones` instead: one tone per prompt, so a test hears which one played.

### Callbacks

With `callback: "offer"` the caller hears after `callback_after_seconds` that `callback_key` books a
callback. The caller hangs up and keeps their place. When it is their turn and an agent is free,
the engine rings the agent first (as `POST /api/calls` does) and, once the agent answers, dials the
caller's number with every rule of a call the agent dialled; `callback_prefix` goes before an
outside number that is not in E.164, never before an extension's number. With `callback_on_timeout` a caller who reaches `max_wait_seconds`
books a callback instead of going to the timeout destination. A callback the agent does not take
goes to the next agent; a callback the caller does not answer counts as failed. Callers without a
number are not offered a callback.

### Where callers go

- `max_wait_seconds` (0 is no limit): the caller goes to `timeout_destination`.
- `max_callers` (0 is no limit): a caller beyond it goes to `full_destination`.
- `no_agents_destination`: when no agent is logged in, callers go there; without it they wait.
- `leave_prompts` (on by default): before the queue sends a caller on or ends the call, it answers
  and tells them why: `queue.full` at a full queue, `queue.no_agents` when no agent is logged in or
  the maximum wait is reached. The agents' phones stop ringing while it plays. A caller who hangs up
  during it counts as sent on, not as abandoned. Off sends them on at once.
- A missing destination ends the call with no answer (`engine.Config.Next` may still send it on).
- A queue's destinations may not lead back to it through other queues (`queue_loop`), and one call
  enters queues at most five times. Offers that go unanswered within one stay do not count, and
  neither does the takeover after a restart.

### Agents

- Feature codes: `*62` logs the calling extension into every queue it is an agent of, `*63` out of
  every one; `*62700` and `*63700` change queue 700 alone. `*64` toggles: out of every queue while
  the agent is logged in to any, else into every one; `*64700` toggles queue 700. The caller hears
  a confirmation tone (or prompt) and the change is written with an audit entry that names the
  extension and the call. A change by code counts as one by hand: a status or the office hours
  no longer bring the agent back where the code changed it.
- Queue login keys: a phone key of the kind `queue_login` (the queue's number, or empty for all
  queues) is provisioned as a BLF key on `*64<queue>*<own number>`, such as `*64700*201`. Its
  lamp is on while the agent is logged in to that queue, or to at least one queue for the key of
  all queues; a press dials it and toggles the login. The number after the second `*` must be the
  caller's own: any other gets "You are not allowed to use this feature" and changes nothing.
  The queue part writes a hint only for the keys on provisioned devices, in the department of the
  key's extension, and none for a queue of another department. A key typed in by hand on a phone
  NeoPBX does not provision gets no lamp; it still toggles the login.
- The codes act only for the extension whose own phone dials them, on a call that reaches them
  directly. A call that was transferred, diverted, forwarded, picked up or parked on the way, or
  that the server placed for the extension without the person's own request, changes nobody's
  log-in: the caller hears "You are not allowed to use this feature", and the call ends.
- In the console: My queues (`/phone/queues`, under **Phone**) for one's own queues, logins and break; the live view of
  a queue for supervisors with `queue.agents`.
- The name on ringing phones: `show_name` (**On ringing phones**: `off`, `before` or `after`, off by
  default) puts the queue's name with the caller's on the agents' ringing devices, as "Sales: Max
  Weber" or "Max Weber (Sales)". It works as for a number
  ([trunks-and-call-rules.md](trunks-and-call-rules.md#the-numbers-name-on-ringing-phones)).
- Mobiles: a queue with `ring_mobiles` (**Ring agents' mobile numbers**, off by default) rings an
  agent's mobile number together with their devices, while the agent's current status has "Ring my
  mobile" on and a mobile number is set. It goes out over the agent's outbound route with its
  rights and limits. When the mobile answers, the agent hears `queue.mobile_offer` ("A call from
  queue 801. To take it, press 1.") and has 10 seconds to press 1. Until then the caller hears
  none of it; without the key the mobile leg goes (a mailbox that answers takes nothing) and the
  devices ring on. With the key the devices stop and the call counts as answered by the agent:
  the live board shows them busy, wrap-up and the queue's recording rules apply, and the call log has
  it as the agent's, with the line and the mobile's number. The mobile leg
  stops when a device answers or the offer ends, and rings only while a device of the agent rings,
  with one exception: an agent whose only reachable device is a sleeping phone app that their
  status keeps out of calls (push off, [forwarding.md](forwarding.md#what-a-status-does)). Their
  mobile rings alone, for the offer's ring time. It is an outside call that may cost money, so it
  is dialled once per offer: when it is busy, declines or nobody presses 1, the offer ends, the next
  agent gets the caller, and this agent gets no other offer before that ring time is over. An
  offer nobody answered counts as missed. An agent with no device at all online, and no app to
  wake, gets no outside call.
- A call that may be the emergency service calling back
  ([forwarding.md](forwarding.md#a-call-back-after-an-emergency-call)) wakes the apps of the agents
  who are logged in. It rings no agent who is logged out, and do not disturb logs out by default, so
  a number people give as the emergency caller ID should not lead to a queue alone.
- A queue never follows an agent's forward rules (busy, always, no answer).
- Agent states: `available`, `ringing`, `busy` (on any call, or talking on their mobile),
  `wrap_up`, `on_break`, `logged_out`.
- After a queue call ends, the agent stays in `wrap_up` for the queue's `wrap_up_seconds`. An agent who
  hands the call on (a transfer, a parked call), also while they are on another call, has their wrap-up from then, and the talk time counts up
  to then; if the call comes back to them, they have another wrap-up after it.
- An agent who becomes free, also because a call they handed on goes on without them, gets the next
  waiting caller at once.
- A queue call the agent moves to another device or to their mobile stays theirs: they are `busy` on it
  until it ends.
- When the queue sends a caller on to an extension and nobody answers there, the call goes to that
  extension's voicemail, as a direct call does ([voicemail.md](voicemail.md#leaving-a-message)).

### Office hours

A queue can follow office hours (`schedule_id`, none by default; **Office hours** in the queue's
sheet). While they are not open (closed, on a break or a holiday) the queue logs out every agent
logged in and marks them, and nobody can log in: a login in the console, the web caller or the
phone app is refused with `queue_closed`, and `*62` plays `hours.closed` and changes nothing. When
the hours open again, the agents the queue logged out are logged back in; an agent who logged out
by hand in between stays out. The queue service reads the hours once a minute and writes each
login and logout with an audit entry (`reason` `office_hours`). A status that would log an agent
back in while the queue is closed brings them back when it opens instead.
### Chats

A queue offers the chats that wait for it (SMS and website chats, [chat.md](chat.md#chats-in-a-queue))
by its strategy too: to one agent at a time for the ring time, to everyone at once with ring all.
**Chats per agent at once** (`chat_limit`, 0 to 100, 3 by default, 0 for no limit; 400
`queue_chat_limit_invalid` outside) is how many open chats an agent may hold before the queue
offers them no other, and **Offer chats during calls** (`chat_during_calls`, off by default)
offers chats to agents on a call or in wrap-up too; off, such an agent is skipped, and while every
agent is busy the chat waits for the first one who is free. An agent declines a chat with
**Decline**; neither a declined nor a missed chat counts towards the missed-calls logout. The chat
side reads the agents' states and the strategy's order from `queues/chat.go`
(`Manager.ChatAgentStates`, `ChatOrder`) and changes nothing on the call side. The queue's chats
have numbers of their own beside the calls' ([Chat numbers](#chat-numbers)).

### Transcripts

**Recording transcripts** (`recording_transcripts`: `server`, `on` or `off`, `server` by default) says
whether the recordings of the queue's calls get a transcript
([speech.md](speech.md#per-queue-and-per-extension)).

### Mails to supervisors

A queue mails its supervisors (the accounts of the extensions in `queue_supervisors`) about the
events in `supervisor_mails` (**Mail supervisors about** in the queue's sheet): `callback_booked`,
`callback_failed`, `sla_breached`, `abandoned` and `agent_logged_out`. `callback_failed` and
`agent_logged_out` are on by default.

- A booked or failed callback and an agent logged out after missed calls go out at once.
- Callers who waited past the SLA or hung up are collected and go out every 15 minutes, one mail per
  queue that lists them. The interval is fixed.
- Each supervisor gets the mail in their account's language and time zone. A supervisor whose account
  has no address or is not active gets none. Nothing goes out while the server has no mail settings.
- A caller who withheld their number shows as "Withheld number", never by number or name.
- The texts are the mail templates `queue_callback_booked`, `queue_callback_failed`,
  `queue_agent_logout` and `queue_digest`, which an admin can change and preview like the other
  mails ([system.md](system.md)).

### Following up abandoned calls

A caller who hangs up while waiting stays on the queue's follow-up list for `followup_days` (7 by
default, 0 keeps no list). `GET /api/me/queue-missed` lists the entries of every queue whose waiting
callers the person sees: the queue's agents and supervisors, and `queue.view` in its department
(in multi-company mode only in their own company). The web caller shows them under Recent, Queues.

An entry drops off when someone of the team marks it handled or calls back
(`POST /api/me/queue-missed/{call_id}/handled`, which publishes `queue.missed_handled`), when the
caller later gets through to the queue (a call from the same number that went through the queue
and was answered), or when the days pass. A caller who hid their number shows no number and no
name, and offers no call back. The CLI has `neopbx queue-missed list` and `handle`.

## Across a restart

A caller waiting in a queue goes on when the server restarts or updates (#2016). They wait in the
queue's holding bridge, so Asterisk keeps playing the wait music, and the new engine gives the call
back to the queue: the caller keeps their place (their arrival time and priority) and their
waiting time, the longest wait, the service level and the callback offer count from their arrival,
and the queue offers them again at once. Agents that rang for them at the restart stop and are
rung again by the strategy; an agent who answered while the server was away talks to the caller at
once. A caller whose longest wait ran out meanwhile goes on to the timeout destination without an
agent ringing first. The callback offer, the comfort prompts and a missed service level are kept,
so a caller does not hear the offer twice. The call log's waiting covers the restart.

The server reads the queues from the database after its engine connected to Asterisk, so the
engine keeps the waiting callers (and the orphan clean-up leaves them alone) until the queues are
loaded, at most 30 seconds. Emergency calls are taken over before any queue caller. A caller whose
callback is booked, who is being sent on or whom an agent had answered before the restart is not
handed over this way (an answered one is a talking call and goes on as one).

## The journal

The engine writes the stretches of a queue call into `call_segments`, each with `target`
`{kind: "queue", id}`:

| Segment | When | Result |
|---|---|---|
| `queue` | the caller waits and no agent rings | why it ended: `abandoned`, `timeout`, `full`, `no_agents`, `callback`, `deleted` |
| `queue_offer` | one or more agents ring; `extension_id` is set when one rings | `answered`, `no_answer`, `rejected`, `busy`, `abandoned`, ... |
| `queue_callback` | on the callback call the queue placed, while it rings the agent | |

The offers themselves are the call's legs (one per agent device, with ringing and answer times and
their result). Reports read the queue's calls from these rows.

## Live state and counters

The Manager keeps per queue: calls, answered, answered within the SLA time, abandoned, timed out,
full, no agents, missed offers, SLA breaches, callbacks booked, answered and failed, the summed
wait of answered callers and the summed talk time. A caller waiting longer than `sla_seconds` is
flagged. The counters start again at midnight in the server's time zone (`stats_reset`: daily,
weekly on Monday, monthly on the first, or never) and on `POST /api/queues/{id}/counters/reset`.
They live in memory and start at zero when the server starts.

After every change the Manager publishes the queue's numbers on the event bus as `queue_changed`
(`queue_id`, `waiting`, `longest_waiting_since`, `agents_<state>`).

### Chat numbers

A queue's chats count beside its calls, never in them (#523): `chats` in
`GET /api/queues/{id}/live`, `GET /api/supervisor/queues/{id}`, each queue of
`GET /api/supervisor/live`, and each queue and the totals of a wallboard. They are worked out from
the stored conversations (`chat/queuestats.go`), so a restart keeps them.

- **Waiting** (`waiting`): conversations that wait for the queue now (waiting, nobody's, the
  queue as destination), also one offered to an agent, as `GET /api/chat/unread` counts them for
  the agents.
- **Longest wait** (`longest_waiting_since`): when the chat that waits longest started waiting
  for the queue: when the conversation started, or its latest hand on to a destination or
  reopening when that came later; null while none waits.
- **Taken** (`taken`): chats an agent or supervisor took (Take, or the first answer) while they
  waited for the queue, since the call counters started (`counters.since`: midnight in the
  server's time zone with the default daily reset, a reset, or the server's start). The take's
  system line stores the queue and the wait in the vars `_queue_id` and `_waited_ms`, which the
  API leaves out, so a chat counts for the queue it waited in, also after it moved on.
- **Service level** (`taken_in_sla`, `service_level_percent`): the share of taken chats that
  waited no longer than the queue's **SLA time** (`sla_seconds`, the calls' setting), from the
  start of their wait to the take. Like the calls', it counts taken chats only: a chat that was
  closed, expired or handed on while it waited is in neither part, as a caller who hung up is
  not in the calls' share. Null without an SLA time or a chat taken. A wallboard's total counts
  only the queues with an SLA time.

A close or a hand on of a chat that waits for the queue stores the queue and the wait in its line
too; the report `queue_chats` counts the chats per period from these lines
([reports.md](reports.md#queue-chats)).

The numbers need the call engine for `counters.since`; without it the pages show no live
numbers at all. A chat that starts waiting for a queue, is taken, handed on or closed makes the
Manager publish the queue's numbers again (`Manager.ChatsChanged`, `queue_changed` with the call
numbers unchanged and `ChatsOnly` set), so the pages that follow `queue.changed` load them anew;
the `queue.changed` webhook skips such a summary, as its call numbers did not change. The queue's live
sheet, the live board's queue row and the wallboard show the chats only while the queue has one
waiting or taken: the sheet and the row as one line, the wallboard as its own group (chats
waiting, the longest wait, taken, the service level) and, on a board of several queues, a column
of waiting chats. While chats wait and no caller does, the wallboard's headline says "No caller
is waiting" instead of "Nobody is waiting".

## The API

| Route | Permission | What it does |
|---|---|---|
| `GET /api/queues` | queue.view | the queues with their agents and live numbers (`live` is null while the call engine does not run) |
| `POST /api/queues`, `PATCH /api/queues/{id}`, `DELETE /api/queues/{id}` | queue.edit | make, change and delete a queue; `agents` replaces the list, and an agent without `logged_in` keeps the login they have |
| `GET /api/queues/{id}/live` | queue.view | the callers in order and every agent's state; 409 `asterisk_off` while the engine does not run |
| `POST /api/queues/{id}/counters/reset` | queue.edit | start the counters again |
| `PATCH /api/queues/{id}/agents/{extension_id}` | queue.agents | log an agent in or out on their behalf |
| `GET /api/me/queues`, `PATCH /api/me/queues/{id}` | signed in, with an extension | one's own queues and login |
| `GET /api/me/agent`, `PATCH /api/me/agent` | signed in, with an extension | one's break (with optional `reason` or `reason_id` from server-wide or own-department reasons) and the login to every queue |
| `GET /api/me/agent/break-reasons` | signed in, with an extension | server-wide and own-department break reasons the agent may choose when taking a break |
| `GET /api/queues/break-reasons` | queue.view | configured server-wide break reasons and those of departments in scope |
| `POST /api/queues/break-reasons`, `PATCH /api/queues/break-reasons/{id}`, `DELETE /api/queues/break-reasons/{id}` | queue.edit | add, update and delete break reasons (department-scoped needs `queue.edit` in that department; server-wide needs system-wide `queue.edit`) |

Every change writes an audit entry: `queue.created`, `queue.updated`, `queue.deleted`,
`queue.counters_reset`, `queue.agent_logged_in`, `queue.agent_logged_out`, `queue.break_started`,
`queue.break_ended`, `queue.break_reason_created`, `queue.break_reason_updated`,
`queue.break_reason_deleted`. The command line has the group `queues` (`neopbx queues list`, `live`,
`agent`, `mine`, `login`, `set-agent-state`, `break-reasons`, ...).

## Tests

```sh
cd neopbx-server
go test ./queues/... ./console/ -run 'Queue|Agents'
go test ./chat/ -run 'Queue|Offer|Chat'
go test -tags calls -run TestQueue ./calls/
```

`queues/*_test.go` run the Manager inside the engine against the fake Asterisk on a manual clock:
every strategy, skills and escalation, wrap-up, breaks, no agent rung twice, fairness, missed
calls and the automatic logout, priority callers and queues, maximum wait and callers, overflow
and its loop guard, SLA flags, counter resets, announcements, callbacks, feature codes, reloads,
and a load of 200 callers and 50 agents with four strategies. `calls/queues_test.go` places queue
calls through the real Asterisk with music on hold, a prompt, a callback and a feature code, and
checks the audio by frequency. `queues/chat_test.go` covers what the chat side reads (the agents'
states and the strategies' order for chats) and that a change of a queue's chats publishes its
call numbers unchanged, `chat/offers_test.go` the offers of chats, `chat/queuestats_test.go` the
chat numbers (an offered chat waits, the longest wait from a hand on, the SLA time and exactly at
it, a chat closed untaken, another queue's chats, the counters' midnight) and
`supervisor/board_chats_test.go` a wallboard's sum. The console pages have unit tests in `web-ui/tests/unit/queues`
and browser tests in `web-ui/e2e/queues`.

Queue supervisors, their live queue monitor, listen, whisper and barge, the wallboards and the
switchboard are in [supervisor.md](supervisor.md).

## Not built here

Queue reports, mails to supervisors, the abandoned-calls follow-up list, logging agents in and out by
status or office hours, and following an agent's forwarding: the issues of this part name them.
