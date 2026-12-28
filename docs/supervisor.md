# Supervisors, wallboards and the switchboard

The call centre's live tools: a supervisor listens to a live call, whispers to the agent or barges
in; queues have supervisors who watch them and change their agents; wallboards show a queue's
numbers on a screen in the room, also through a read-only kiosk link; the switchboard is the
receptionist's view of every extension and the calls that wait. This page is for people who work
on NeoPBX.

| Part | Where |
|---|---|
| Listen, whisper and barge in the engine | `neopbx-server/monitor`, `engine/monitor.go` |
| Diverting a waiting call | `engine/divert.go` |
| Supervisors, settings, wallboards, kiosk links, the permission check, audit | `neopbx-server/supervisor` |
| The API | `neopbx-server/console/routes/supervision` |
| The queues' live numbers on the events socket | `neopbx-server/live/queue.go`, `supervisor/push.go` |
| The live board | `console/routes/supervision/live.go`, `web-ui/src/routes/(console)/supervisor/live`, `web-ui/src/lib/supervisor/live-board.ts` |
| The other console pages | `web-ui/src/routes/(console)/supervisor/wallboard`, `(public)/kiosk`, `web-ui/src/lib/supervisor` |

## Listen, whisper and barge

Nobody listens to a call to a help line: the board offers no listening for it, and the engine
refuses all three modes with "That is not possible for this call." ([calling.md](calling.md#help-lines)).
Nobody listens to a fax either: a call that turns into one ends the sessions that listened, and the
engine refuses new ones with "This call is a fax. You can only end it." ([fax.md](fax.md#fax-calls-are-not-recorded)).

A supervisor joins a call in one of three modes. The engine makes a snoop channel on the agent's
channel of the call (`asterisk.Port.Snoop`) and bridges it with the supervisor's device in a call
of its own:

| Mode | Snoop spy | Snoop whisper | The supervisor hears | Who hears the supervisor |
|---|---|---|---|---|
| `listen` | both | none | agent and caller | nobody |
| `whisper` | both | out (to the agent's phone) | agent and caller | the agent |
| `barge` | both | both (also into the call) | agent and caller | agent and caller |

- **Started three ways.** The dial codes `*80`, `*81` and `*82` followed by an extension's number
  (`*80201`) listen, whisper or barge into that extension's newest answered call
  (`monitor.listen`, `monitor.whisper`, `monitor.barge` in the feature code table; an admin can
  change them). In multi-company mode the codes answer the same at every extension of another company,
  unless the person may listen there. `POST /api/calls/{id}/monitor` with `mode` rings the person's device first (one
  device with `device_id`, else every device of their extension) and joins once it answers; the
  live calls page and the queue monitor use it. During a session the supervisor's keys 4, 5 and 6
  switch to listen, whisper and barge, as Asterisk's ChanSpy has them; `PATCH
  /api/monitor/sessions/{id}` does the same from the console.
- **The call listened to learns nothing.** The supervisor's call is its own call in the engine and
  the journal: the call listened to keeps its legs, parties, record and live events. Its parties
  hear nothing unless the setting `monitor.tone` is on (Settings, Calling, "Tone when someone
  listens in", `PATCH /api/settings/monitor`), which plays the prompt `tone.monitor` into the
  call when someone starts to listen. The supervisor's call shows only to the supervisor and to
  call.listen in the department of the call listened to, in `GET /api/calls/live` and on the
  events socket (the engine's `CallSnapshot.Monitor`).
- **A barge and the recording.** Barging puts the supervisor's voice into the call, so the
  recorder treats it like someone joining: the recording of the call ends before the supervisor
  is heard, and while they barge in the call is recorded only if the rules record the supervisor
  without asking, as the first rule that applies to them alone decides: their extension's rule,
  else a rule of the call's trunk, their department's or the whole server's (neither the other
  parties' rules nor a caller's yes cover them). Nobody starts a recording on demand meanwhile.
  When they leave or switch to listening or whispering, the rules decide again; a recording the
  parties had paused stays paused. The barge waits until Asterisk has answered the stop of the
  recording, without holding up anything else. When the recording cannot be stopped, the barge
  is refused: only the supervisor hears `status.monitor_refused` (the API answers
  `recording_not_stopped`), the call hears nothing, and a supervisor who was listening or
  whispering goes on doing so ([recording.md](recording.md)). While a barge waits, the last
  request wins: a switch to listening or whispering replaces it (the API answers the barge's
  request `monitor_mode_replaced`), and a barge whose API request ends or times out during the
  wait is not carried out. Listening and whispering put no voice into the call or its recording
  and change nothing. A stereo recording holds each party's own voice only, so it never holds a
  supervisor, also one whose own rule records the barge; a mixed recording holds them then.
- **Never an emergency call**, and never a call the supervisor takes part in or another listen-in
  call. The engine refuses them in `Call.TargetOf` and again when it makes the snoop channel, so a
  call that became an emergency call in between is refused too. A session whose call becomes an
  emergency call while it runs (a transfer or a merge with one) ends at once: the snoop channel
  goes and the supervisor hears `status.monitor_refused` (`Engine.OnEmergency`).
- **The session ends** when the supervisor hangs up, when the call listened to ends or the agent
  leaves it (Asterisk destroys the snoop channel with the channel it snoops on), or with
  `DELETE /api/monitor/sessions/{id}`.
- **Only the supervisor who started a session switches or ends it.** `GET /api/monitor/sessions`
  lists one's own sessions and those of others in the departments where one has call.listen,
  with `own` set on one's own; `PATCH` and `DELETE` on another's session answer 403
  `monitor_not_own`, so nobody can switch a colleague's session to barge and make them audible.
- **Journal.** The supervisor's call has a segment `listen`, `whisper` or `barge` with the target
  `{kind: "call", id}` and the party's extension id as its detail; a mode change closes it with
  `mode_changed` and opens the next. The snoop channel is a leg with the role `snoop`.
  The call log, its details and the CSV export follow the live list. Only the supervisor
  sees that entry without call.listen in the target call's department. If the target call
  has left the log, only the supervisor sees the entry.

### Who may listen to whom

`supervisor.MayListen` decides, for the dial codes and for the API alike:

1. never on an emergency call;
2. with call.listen in the department of the listened party's extension (the built-in manager
   has it; system admins do not, as in NeoDesk's rule that admins do not listen in);
3. as a supervisor of a queue the call went through (its `queue` segments), when the party is an
   agent of that queue.

A dial code checks the grants of the account the supervisor's extension belongs to; the API
checks the person who asks, who must have an extension (`monitor_no_extension`). A call the person
may not see answers 404, one they see but may not listen to `monitor_not_allowed`.

### Audit

Every session writes `call.monitor_started`, `call.monitor_mode_changed`, `call.monitor_ended`, or
`call.monitor_refused` with the reason (`no_call`, `not_allowed`, `emergency`, `failed`), with the
supervisor's account as the actor, the call listened to as the target and the supervisor's
extension, the party, the mode and the source (`dial_code`, `api`) in the details. The API adds
`call.monitor_requested`, `call.monitor_mode_set` and `call.monitor_stopped` with the person who
asked. `settings.monitor_updated` records the tone setting. A session that started is also the
webhook event `supervision.started` ([webhooks.md](webhooks.md)).

## Queue supervisors

A queue has supervisors: extensions (`queue_supervisors`, `GET` and `PUT
/api/queues/{id}/supervisors`, queue.view and queue.edit). In multi-company mode a supervisor is
an extension of the queue's department. A supervisor, without any permission of their role:

- finds Live and Wallboard in the Supervisor menu, sees the queue in the queue monitor
  (`GET /api/supervisor/queues`, `GET /api/supervisor/queues/{id}`) and opens its wallboards;
- logs the queue's agents in and out of it and starts or ends their break
  (`PATCH /api/supervisor/queues/{id}/agents/{extension_id}`, which queue.agents in the queue's
  department may also do). A break holds in every queue of the agent, so it changes only for an
  agent signed in to the queue (409 `queue_agent_signed_out` otherwise), and only for a person who
  may change the agents of every queue the agent is signed in to: supervises it, or holds
  queue.agents in its department (403 `queue_break_other_queues` otherwise, which suggests
  logging the agent out of the queue instead). Ending a break follows the same rule. The answers
  say where it may (`may_break` on each agent of the queue monitor and of the live board), and
  the board offers Pause and Resume only there. The agent's own break (`PATCH /api/me/agent`) is
  not limited. With the audit entries
  `queue.agent_logged_in`, `queue.agent_logged_out`, `queue.break_started`, `queue.break_ended`
  and the reason `supervisor`;
- listens to the calls of its agents that went through the queue.

`queue.supervisors_updated` records a change of the list.

## Wallboards

A wallboard shows one or more queues of one department (`wallboards`, at most 20 queues). The
board (`GET /api/wallboards/{id}/live`, `supervisor.BuildBoard`) has per queue and in all: callers
waiting and those past the SLA time, the longest wait, the agents by state, calls, answered and
abandoned since the counters' reset (today with the default daily reset), the share answered
within the SLA time, the queue's chats beside its calls (`chats`, [queues.md](queues.md#chat-numbers)),
and every agent of its queues in the state that says most about them (busy before ringing before
wrap-up before available before on a break before logged out). The page shows the chats as their
own group only while a queue of the board has a chat waiting or taken.

The page (`/supervisor/wallboard/{id}`) is read across a room: plain large sentences and rows, no tiles and
no charts, text that grows with the screen from the type tokens, Full screen through the browser's
fullscreen. It loads again when the events socket says one of its queues changed (`queue.changed`,
below) and every five seconds.

queue.view in the board's department lists and opens boards; queue.edit makes, changes and
deletes them. A queue's supervisor sees the boards whose queues they all supervise.

### Kiosk links

`POST /api/wallboards/{id}/kiosk-link` (queue.edit, a step-up from a browser session) makes a
read-only token `npk_<12 hex>_<40 hex>`; only its SHA-256 and its first 12 characters are stored,
and a new link replaces the old one. The answer carries the token once and the console address
`/kiosk#<token>`. The kiosk page keeps the token in the address's fragment, which browsers never
send to a server, and sends it in the header `X-NeoPBX-Kiosk` to `GET /api/kiosk/wallboard`, which
needs no sign-in and answers that one board. `DELETE /api/wallboards/{id}/kiosk-link` ends it.
`wallboard.created`, `wallboard.updated`, `wallboard.deleted`, `wallboard.kiosk_link_created` and
`wallboard.kiosk_link_revoked` are written; no token is in any entry. The kiosk page polls every
five seconds; it has no events socket, which takes a session.

## The live board

Supervisor > Live (`/supervisor/live`) is one board for the calls up now, the callers waiting in
queues, the queues and ring groups, the agents and the parked calls. It loads
`GET /api/supervisor/live` once and then follows the events socket; an event that changes a count
the server decides loads the answer again: once per 400 ms while changes come in, one request at
a time, nothing while idle (`boardSync` in `live-board.ts`). The people are not in that answer:
the board loads every page of `GET /api/supervisor/live/people` once (again after a `resync`, and
with a reload once they are a minute old, since no event says that someone was added, renamed,
moved or removed), follows their line and status in `extension.presence` and `extension.status`,
and takes their calls from `people_calls` of each reload. So a reload does not grow with the number of
extensions, and none is left out: the route pages instead of stopping at a cap. Each part follows
the permission of the page it replaced: calls with call.view, queues with queue.view in the
queue's department or as the queue's supervisor, people with presence.view and a supervisor's
role, parking with parking.view.

The server defines the words the board counts with, in `live.go`:

- An **agent** is an extension that is a member of a queue the person may watch. Rooms, door
  phones and hot desks are extensions but no agents. `agents` lists them,
  `GET /api/supervisor/live/people` every extension presence.view shows (the targets of a transfer
  and the people of a board without queues).
- An agent is **free** in a queue (`isAgentFree`) when they are signed in to it, not on a break,
  the queue engine offers them calls and, where presence shows them, their phones are idle and
  their status is available. An agent is free when free in one of their queues. The ribbon's
  "agents free", each queue card's free count and the agents list all count this one flag; an
  event that changes an agent's line or status loads the board again.
- A caller is **waiting** when they wait in a queue the person may watch; a call that rings a
  person directly is a call up now. The ribbon's count is the sum of the queues' own counts.

What the old Queue monitor showed sits here: each waiting row has the caller's place in the queue
and its marks (past the SLA time, a priority caller, a booked callback); a queue's card opens to
its answered and abandoned calls and its service level since the counters started, and a queue
with chats has a second line with its chats waiting, taken and their service level; an agent's row
counts down their wrap-up and, with a queue chosen, says how many of its calls they took. An agent
of a queue without queue.view sees only their own queues ("Your queues": state, how many wait, the
calls offered to them now).

The People list (from the Agents heading) loads every page of `GET /api/statuses` when it opens:
every extension with its status, message and end, a filter by status, and a link to an
extension's status and forwarding for those who may read them.

**Set status** on an agent's or a person's row (`may_set_status`: their own, or one `status.edit` or
`extension.edit` reaches in its department) opens the status section of the person's status page in a
sheet: the status, a message and how long it lasts (`PUT /api/extensions/{id}/status`). The audit entry
`extension.status_changed` names who set it. **Compact** shows the lists with one line per person and
is remembered in the browser.

## The switchboard

`GET /api/switchboard` (presence.view) answers every extension the person may see (all of them,
without a cap) with its status
and line, the calls each has, the calls that wait to be taken (ringing, or waiting in a queue;
calls an extension makes itself are left out), and the person's own queues as an agent with
login, state, who waits and the calls offered to them now. The board's Transfer sheet replaced the
page's drag and drop.

A waiting call is diverted (`POST /api/calls/{id}/divert`,
`engine.Divert`): the call leaves where it waited and goes to the number, resolved like a number
the person's extension dials. A call an extension talks in is transferred blind with the call
control API (`POST /api/calls/{id}/transfer` with that extension). Pick up diverts a waiting call
to the person's own extension, whose phones then ring. A divert of a call that rings for the
person's own extension now needs no permission; any other needs call.control in the call's
department. Whoever handed the call on has no part in it any more (decision P144): without
call.view the call is not found for them, and the caller sees it but has no divert of their own.
The switchboard's and the board's `may_divert` follow the same rule, and the board's controls
follow who is on the call or whom it rings for.
Emergency calls are never diverted. `call.diverted` is written.

**Park** on a talking call (`POST /api/calls/{id}/park`) parks the other party for the extension the
person acts for, with call.control in the call's and the extension's department; the parked calls and
**Take back** stand below. Nobody parks a colleague's emergency or help line call.

## Live events

The queue engine publishes `queue_changed` on the bus after every change; `supervisor.PushQueues`
turns it into the live message `queue.changed` with the member `queue`. Accounts with `queue.view`
in the queue's department and the queue's supervisors receive the full numbers (`id`,
`department_id`, `waiting`, `longest_waiting_since`, `agents` by state). The queue's own agent
extensions also receive `queue.changed`, narrowed to the fields an agent may read on
`GET /api/me/queues` (`id`, `waiting`, `logged_in` and their own `state`). Accounts that hold
both roles receive the full numbers plus their own `logged_in` and `state`. The counters of the day
are not in it: a page that shows them loads its route again when the message comes.

## The command line

`neopbx monitor start|sessions|set-mode|stop|settings|update-settings`, `neopbx supervisor
queues|queue|set-agent`, `neopbx queues supervisors|set-supervisors`, `neopbx wallboards
list|get|create|update|delete|live|kiosk-link|kiosk-revoke`, `neopbx switchboard show` and
`neopbx calls divert` ([command reference](https://docs.neopbx.org/command-line/reference)).

## Tests

```sh
cd neopbx-server
go test ./monitor/ ./engine/ -run 'Listen|Whisper|Barge|Mode|Refused|Emergency|Tone|Divert|Target|NoCall|OwnCall'
go test ./console/ -run 'Supervisor|Wallboard|ListenIn|Switchboard'
go test ./recording/ -run 'Barge|Barging'
go test -tags calls -run 'TestListenLets|TestWhisperReaches|TestBargeLets|TestAWhisperIsNotInTheRecording' ./calls/
cd ../web-ui && npx vitest run tests/unit/supervisor
```

`monitor/monitor_test.go` runs the sessions on the fake Asterisk, whose `Phone.Audible` follows
snoop channels through bridges: who hears whom in each mode, mode changes by key and by the API,
the refusals (no call, not allowed, an emergency call, the supervisor's own call), the tone, the
API's session that rings first, and that the call listened to never changes. `calls/monitor_test.go`
places the calls through the real Asterisk with the phone farm and checks by frequency that in
listen the supervisor hears both and nobody hears the supervisor, in whisper only the agent hears
the supervisor, and in barge all three hear each other; each test fails when the snoop directions
are wrong; `TestAWhisperIsNotInTheRecording` records a whispered call mixed and does not find the
supervisor's tone in the file. `recording/barge_test.go`, `recording/bargestop_test.go` and
`recording/bargewait_test.go` check who a barge records, a barge the recording refuses (only the
supervisor hears it, the listening goes on), a pause that lasts through a barge, that nothing
starts on demand during one, that the last mode change wins while a barge waits, that a barge
whose request gave up is not carried out, and that a session ends when its call becomes an
emergency call. The route tests check the rights of supervisors and departments, the kiosk token and
the step-ups; the contract group `supervision` records every route's answers.

## Not built yet

The kiosk page polls instead of a socket.
Mails to supervisors and live SLA alerts are separate rows (QUE-21, QUE-35).
