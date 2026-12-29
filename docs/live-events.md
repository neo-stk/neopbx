# Live events

The console learns what changes on the phone system as it happens: calls, the registrations of
devices, the state of trunks, the presence of extensions and the link to Asterisk. This page is
the contract between the server and the pages that show live state: the live calls, the
overview, and later the web caller, the BLF panel and the wallboard.

## Where the events come from

```
Asterisk --ARI--> call engine --live events--> live.Hub --bus "live"--> livepush --/ws/console-events--> browsers
         \                                     ^
          +--endpoint events, registrations----+ (pbx.Service)
```

- The call engine (`engine`) publishes a live event for each change of a call: started, ringing,
  answered, held, resumed, transferred, ended, and the loss and return of the link to Asterisk.
- The link to Asterisk (`pbx`) passes on each device's registration (ARI's endpoint events, and
  every device's state after a connect) and each trunk's registration (the poll of
  `pjsip show registrations` every 15 seconds) and reachability (the trunk endpoint's events).
- `live.Hub` keeps the current state of calls, devices and trunks and publishes every change on the
  event bus as a `live.Message` (bus type `live`). It publishes only what changed: the same
  registration twice is one message.
- `presence.Service` works out what each extension does, for the presence API, the lamps of desk
  phones, call flows and `extension.presence` alike ([presence.md](presence.md)), and publishes each
  change as a `live.Message` too.
- `console/livepush` sends each message to the sockets whose account may see it.

## The socket

`GET /ws/console-events` is a websocket, one per browser tab. The console's shell opens it
(`web-ui/src/lib/shell/live-events.svelte.ts`); pages listen with `onConsoleEvents()`.

Opening it takes a session cookie of an active session of an active account, from an address the
console's allow list takes. It answers 401 without one, 403 outside the allow list or from a page
of another origin, and 503 when the store does not answer. API tokens do not open it. A session
that must enrol a second factor first gets the socket but no message that needs a permission.

While it is open, the server checks its holder again every 10 seconds, and at once after a change
of the sign-in settings or of who belongs where (a membership, a system role, an extension's person,
multi-company mode): the allow list, the session (signed out, ended, idle), the account's
status and the start or end of "sign in as". The check reads the session without ending it, so
the browser's next request still learns why it ended (idle, expired). A check that fails closes the socket with 1008 and
the reason `session ended`. The same check reloads the account's permissions and extension, so a
changed role changes what the socket gets from then on. While an admin is signed in as somebody, the socket
gets no `chat.message`, `chat.conversation`, `chat.read`, `chat.typing` or `voicemail.*`. The browser ignores what it sends.

The phone app says one thing on the socket: `{"type":"rest","on":true}` while it stays connected only to
ring, and `"on":false` once it no longer does ([mobile.md](mobile.md#without-push)). It holds for all
sockets of the app's session until one of them takes it back or the last one that said it ends. The server
drops everything else a client sends, and closes the socket with 1009 for a message over 256 bytes.

An app that rests gets only what reaches its person at once (`console/livepush/rest.go`, #3425): their own
calls and moves, `chat.message`, `chat.conversation` and their own `chat.read`, the `voicemail.*` of their
own and shared boxes, `fax.changed` of their boxes and of the faxes they sent, except the `progress` of one
received, `calls.missed_seen` and `emergency.changed`. When it left anything out, the server says `{"type":"resync","held":true}` as soon as
the rest ends, and the app loads its lists again.

## Frames

The server sends at most one frame per 250 ms to each socket. A frame is one of:

- a message (below);
- `{"type": "batch", "events": [message, ...]}`: several messages in the order they happened. The
  shell hands them to the listeners one by one;
- `{"type": "resync"}`: messages were left out, because more than 200 things changed in one
  frame or the server dropped messages under load. A page that shows live state loads it again
  from its route (`GET /api/calls/live`, `GET /api/overview`). The console and the apps
  hand their pages the same message when their socket opens and something was missed: it was
  open before, an attempt to open it failed, or a read (a GET) got no answer. A read that
  began before the socket opened and gets no answer afterwards brings one too. At a start
  where every read is answered there is none, so nothing loads twice.

Within a frame the newest message about a thing replaces the older ones: a call that started and
started ringing within 250 ms arrives once, as `call.ringing`. Each message carries the whole
thing it is about, so a page never needs an older message to show the newest state. The stream is
bounded by the number of things that change, not by the number of events: 200 calls set up at
once make about two messages per call for a browser that sees them all
(`TestTwoHundredCallsMakeABoundedStream`, `BenchmarkLivePushOf200Calls`).

## Messages

Every message has `type`, `at` (RFC 3339 UTC with milliseconds) and one member named after what it
is about.

| Type | Member | Who gets it |
|---|---|---|
| `call.started`, `call.ringing`, `call.answered`, `call.held`, `call.resumed`, `call.changed`, `call.transferred`, `call.fax`, `call.ended` | `call` | `call.view` in the call's department, and the people on the call now or whom it rings for (decision P144), by who had the extension when it came to the call ([calling.md](calling.md)); someone the call leaves, such as a person who hands it on, gets `call.ended` with the call as they last saw it unless `call.view` shows it to them anyway |
| `call.move` | `move` | the person whose call moves, and `call.view` in the call's department ([own-devices.md](own-devices.md)) |
| `device.registration` | `device` | `device.view` in the device's department, and the owner of its extension |
| `trunk.state`, `trunk.calls`, `trunk.testing` | `trunk` | `trunk.view` in a department the trunk is assigned to, as `GET /api/trunks` lists it; a trunk without departments only for system roles |
| `extension.presence` | `extension` | whoever sees the extension in `GET /api/presence` ([presence.md](presence.md#who-may-see-whom)), and its owner; also for an extension hidden in the phonebook, which that list leaves out |
| `extension.status` | `status` | whoever gets its `extension.presence` |
| `extension.forwarding` | `forwarding` (`extension_id`) | the extension's person, and `status.edit`, `forwarding.edit`, `extension.view` or `extension.edit` in its department, when one of its call forwards changes ([forwarding.md](forwarding.md#call-forwards)); the client reads the forwarding again |
| `pbx.link` | `link` | everyone signed in |
| `settings.readings` | none | everyone signed in, when calls begin or stop to run on older settings because the database cannot be read; `GET /api/console/home` says since when |
| `queue.changed` | `queue` | `queue.view` in the queue's department, the queue's supervisors (full view), and the queue's own agents (only `id`, `waiting`, `logged_in`, `state`) ([supervisor.md](supervisor.md#live-events)) |
| `parking.changed` | `slot` | `parking.view` in the slot's department |
| `ring_group.call` | `ring_group_call` | `ringgroup.view` in the ring group's department ([ring-groups.md](ring-groups.md)) |
| `paging_group.call` | `paging_call` | `ringgroup.view` in the paging group's department |
| `emergency.changed` | none | everyone signed in: the server's country and so its emergency numbers changed; the apps read `GET /api/emergency/numbers` again |
| `conference.changed` | `room` | `conference.view` in the room's department, and the people of its moderator extensions |
| `hotdesk.changed` | `desk` | `device.view` in the phone's department, and the person logged in |
| `chat.message`, `chat.conversation`, `chat.read`, `chat.typing` | `chat` | the conversation's readers (members, candidates or assignee, plus `chat.edit` supervisors for external conversations) ([chat.md](chat.md#live-events-and-notifications)) |
| `chat.online` | `chat` | other accounts that may see the person in `GET /api/chat/people` (own departments, `presence.view`, or published departments outside multi-company mode) or share a direct/group conversation within the same company (or with a host system role) |
| `voicemail.message_created`, `voicemail.message_updated`, `voicemail.message_deleted`, `voicemail.box_updated` | `voicemail` | the box's owner extension, the member extensions of a shared box, and `voicemail.view` or `voicemail.edit` in the box's department |
| `fax.changed` | `fax` | the box's readers (the person of a personal box, the members of a team's box, the members of a department's box), `fax.edit` in the box's department, and `fax.view` there for every box but a person's own (decision P107) |
| `fax.print_waiting` | `computer`, the id of the computer | only the account whose desktop app offers that computer's printers: a fax waits for one of them ([fax.md](fax.md#through-a-computer)) |
| `calls.missed_seen` | `missed_calls` | only the signed-in account whose missed calls were marked seen |
| `pictures.changed` | none | on one company everyone signed in; with several companies the departments of the person whose picture changed, that person and the system roles |
| `queue.missed_handled` | `queue_missed` (`call_id`, `queue_id`) | `queue.view` in the queue's department, and the queue's agents and supervisors by their extensions: who sees the queue's follow-up list ([queues.md](queues.md#following-up-abandoned-calls)) |
| `app_enrolment.redeemed` | `enrolment` | the account whose setup code was redeemed (own sockets only, not while an admin is signed in as that account) |

A call in which a supervisor listens to another call goes, instead of the call audience, to
`call.listen` in the department of the call listened to and to the supervisor.

A call's department is its caller's extension's, or the DID's for a call from outside.
The live list and both events sockets show `trunk_name` only when `call.view` or `trunk.view`
reaches a department that can use the line. Otherwise the name is empty, even for a caller.

### call

The shape of `GET /api/calls/live` (`LiveCall` in openapi.json):

```json
{
  "type": "call.answered",
  "at": "2026-12-05T09:14:03.120Z",
  "call": {
    "id": "8b77f6ec61610162",
    "state": "talking",
    "direction": "internal",
    "department_id": "1",
    "trunk_id": "",
    "trunk_name": "",
    "emergency": false,
    "on_hold": false,
    "from": {"extension_id": "1", "extension": "200", "name": "Clara Fernhill", "device_id": "1", "number": "", "trunk_id": ""},
    "to": {"extension_id": "6", "extension": "301", "name": "Ben Schulz", "device_id": "", "number": "301", "trunk_id": ""},
    "answered_by": {"extension_id": "6", "extension": "301", "name": "Ben Schulz", "device_id": "9", "number": "", "trunk_id": ""},
    "ringing_device_ids": [],
    "started_at": "2026-12-05T09:13:57.002Z",
    "answered_at": "2026-12-05T09:14:03.118Z",
    "ended_at": null,
    "outcome": "",
    "ended_by": "",
    "parties": [
      {"extension_id": "1", "extension": "200", "name": "Clara Fernhill", "device_id": "1", "number": "", "trunk_id": ""},
      {"extension_id": "6", "extension": "301", "name": "Ben Schulz", "device_id": "9", "number": "", "trunk_id": ""}
    ],
    "held_by": null,
    "adding": null,
    "kind": "voice",
    "fax": null
  }
}
```

- `state` is `routing`, `ringing`, `talking` or `ended`; `on_hold` is set while a party holds
  the call, from its phone or through the API, and `held_by` names it (`call.held`, `call.resumed`).
- `call.changed`: the parties changed (`parties`): a transfer, a merge into a call of three, a
  person who was added, or a party that left a conference ([transfers.md](transfers.md)).
- `adding` is set while someone rings to join the call: `party`, `state` `ringing`. When nobody
  joined, it says so for ten seconds with `state` `failed` and the `reason` (`no_answer`, `busy`,
  `declined`, `unavailable` or `failed`). Both changes come as `call.changed`.
- `call.transferred`: Asterisk carried out a phone's transfer itself (a leg without the engine's
  transfer handling), so `call.ended` follows at once.
- `call.ended` carries `outcome` (as in the call journal), `ended_by` (`caller`, `callee`,
  `system`) and `ended_at`. The call then leaves the live list; the journal has its record.
- `kind` is `fax` for a call that became a fax (received into a box, detected, taken as a fax, or
  sent from a box from its first moment) and `voice` for every other. A fax call's `fax` has
  `box_id`, `direction` (`in`, `out`), `stage` (`dialling`, `connected`, `transferring`, `ended`),
  `page`, `pages_done`, `page_count` (a sent fax's, 0 for a received one), `rate_bps`, `t38`,
  `page_elapsed_ms`, `page_estimate_ms` and `left_ms`;
  a voice call's is null. `call.fax` carries a fax call whose fax got further (a page, the speed,
  the stage), at most once a second ([fax.md](fax.md#a-fax-call-in-the-call-data)). Webhooks do not
  get `call.fax`.

### move

A move of a live call to another device of the person who talks in it, or to their mobile: it
rings there, it is done, or it failed and the call stayed where it was.

```json
{"type": "call.move", "at": "…", "move": {"call_id": "8b77f6ec61610162", "extension_id": "6", "from_device_id": "9", "to_device_id": "14", "to_mobile": false, "take": false, "state": "ringing", "reason": "", "started_at": "…", "ended_at": null}}
```

`state` is `ringing`, `moved` or `failed`; `reason` says why a move failed (`no_answer`, `busy`,
`declined`, `unavailable`, `call_ended`, `not_confirmed`, `failed`). `take` is set when the target
device asked for the call. A done move also changes the call's parties (`call.changed`).

### device

```json
{"type": "device.registration", "at": "…", "device": {"id": "9", "extension_id": "6", "department_id": "2", "registered": true}}
```

### trunk

```json
{"type": "trunk.state", "at": "…", "trunk": {"id": "1", "name": "Main line", "state": "up", "registration": "Registered", "reachable": true, "since": "…", "calls_up": 2}}
```

`state` is `up` (the registration holds, or Asterisk reaches a provider that takes no
registration), `down` (the registration was refused or lapsed, or the provider is not reached) or
`unknown` (Asterisk has said nothing yet). `registration` is Asterisk's word, empty for a trunk
that does not register; `reachable` is null when Asterisk does not check the provider. `since` is
when the trunk's state began as [lines.md](lines.md#states) says it (null while unknown), and
`calls_up` counts its live calls. `testing` is true while a connection test of the trunk runs (left out
otherwise); the other members keep what they were before it, and `trunk.testing` comes when such a test starts
and ends. `trunk.calls` has the same member and comes when a call on the
trunk starts or ends, so a list of lines shows its calls without asking; the Lines pages load a
line's state in words again on `trunk.state` ([lines.md](lines.md)). Webhooks hear only
`trunk.state`.

### extension

```json
{"type": "extension.presence", "at": "…", "extension": {"id": "6", "extension": "301", "department_id": "2", "state": "on_call", "ringing": false, "status": "available", "status_message": "", "registered_devices": 1, "calls": 1}}
```

The presence service sends it when the line, the status, the calls or the registered devices of an
extension change. `state` is the `line` of `GET /api/presence` in these words:

| State | When |
|---|---|
| `offline` | none of the extension's devices is registered and it has no call |
| `idle` | a device is registered and there is no call |
| `ringing` | a call rings at the extension |
| `on_call` | the extension calls out (`calling`) or talks (`in_call`), also while the other side holds the call |
| `on_hold` | the extension holds its only call |

`ringing` is true while a call rings there, also during another call. `status` is the status the
person set (`available`, `away`, `dnd`, `custom_1`, `custom_2`) and `status_message` its text; they do
not change `state`. `extension.status` says the same change with its end (`until`). `calls` counts the
calls the extension is on or that ring there; a fax is none. An extension that is switched off or
deleted is sent once more as `offline`.

### status

Sent when an extension's user-selected status changes (through the API, a dial code, the status schedule or the expiry of a temporary status).

```json
{"type": "extension.status", "at": "…", "status": {"extension_id": "6", "extension": "301", "department_id": "2", "status": "away", "message": "Back at 14:00", "until": "2026-12-07T13:00:00.000Z"}}
```

`until` is null when the status has no expiry. Delivered only to accounts that may read that extension's status over HTTP (the table above).

### chat.online

Sent when an account's count of active non-restricted `/ws/console-events` sockets moves between zero and one.

```json
{"type": "chat.online", "at": "…", "chat": {"account_id": "7", "online": true}}
```

Delivered only to other accounts that may see the person in `GET /api/chat/people` or share a direct or group conversation with them within the same company (or with a host system role).

### slot, room and desk

Parking, conference rooms and hot desking say that something changed; the pages load the details
from their routes, which check each record ([parking.md](parking.md),
[conferences.md](conferences.md), [hot-desking.md](hot-desking.md)).

```json
{"type": "parking.changed", "at": "…", "slot": {"id": "3", "department_id": "1", "number": "700", "calls": 1}}
{"type": "conference.changed", "at": "…", "room": {"id": "2", "department_id": "1", "participants": 3, "locked": false, "talking": ["8b77f6ec61610162"]}}
{"type": "hotdesk.changed", "at": "…", "desk": {"device_id": "12", "department_id": "1", "extension_id": "4", "by": "phone"}}
```

A call to a ring group and a page carry their state; the ring groups page shows who rings now:

```json
{"type": "ring_group.call", "at": "…", "ring_group_call": {"ring_group_id": "7", "department_id": "1", "call_id": "8b77f6ec61610162", "state": "ringing", "ringing": ["2", "3"], "answered_by": ""}}
{"type": "paging_group.call", "at": "…", "paging_call": {"paging_group_id": "5", "department_id": "1", "call_id": "8b77f6ec61610163", "state": "dialling", "devices": 4, "answered": 3}}
```

A ring group call's `state` is `ringing` (with the member extension ids that ring now), `answered`
(with `answered_by`), `no_answer` or `cancelled`. A page's is `dialling` while it goes on, then
`refused`, `unavailable`, `no_answer`, `cancelled` or `ended`. The ring group runtime publishes
them (`live.PublishRingGroupCall`, `live.PublishPagingCall`) next to its bus events.

`calls` is how many calls wait on the slot, `talking` the call ids of who speaks, `extension_id`
who is logged in at the phone ("" after a logout) and `by` is `phone`, `api`, `automatic` or
`roaming`. They are published by the three parts themselves (`live.PublishParking`,
`live.PublishConference`, `live.PublishHotDesk`), not by the hub, which keeps no state for them.

### enrolment

Sent when a phone or desktop app redeems a one-time setup code (`POST /api/app/sign-in/enrolment`).
It reaches only that account's own open sockets (not other accounts and not an admin signed in as
that account) and carries no secret or token. Pages that show the QR code clear it at once and
reload the account's app sessions.

```json
{"type": "app_enrolment.redeemed", "at": "…", "enrolment": {"session_id": "…", "name": "NeoPBX on Pixel 9", "kind": "mobile"}}
```

### link

```json
{"type": "pbx.link", "at": "…", "link": {"connected": false}}
```

Sent when the link to Asterisk is lost or comes back. A page that shows calls loads them again.

### queue

Sent when a queue's waiting count or any of its agents' states changes.

For accounts with `queue.view` in the queue's department and the queue's supervisors:

```json
{"type": "queue.changed", "at": "…", "queue": {"id": "5", "department_id": "1", "waiting": 2, "longest_waiting_since": "2026-12-07T09:14:03.120Z", "agents": {"available": 2, "ringing": 0, "busy": 1, "wrap_up": 0, "on_break": 0, "logged_out": 1}}}
```

For a plain agent of the queue (without `queue.view` and not a supervisor), narrowed to the fields the agent may read on `GET /api/me/queues`:

```json
{"type": "queue.changed", "at": "…", "queue": {"id": "5", "waiting": 2, "logged_in": true, "state": "available"}}
```

An account that holds both `queue.view` (or supervises the queue) and is an agent of it receives the full view plus its own `logged_in` and `state`.

### voicemail

Sent when a voicemail message arrives, changes (heard state or transcript status), is deleted, moved or forwarded, or when a mailbox changes or is deleted.

```json
{"type": "voicemail.message_created", "at": "…", "voicemail": {"box_id": "4", "department_id": "1", "message_id": "19", "new_messages": 2, "total_messages": 5, "heard": false}}
{"type": "voicemail.message_updated", "at": "…", "voicemail": {"box_id": "4", "department_id": "1", "message_id": "19", "new_messages": 1, "total_messages": 5, "heard": true, "transcript_status": "done"}}
{"type": "voicemail.message_deleted", "at": "…", "voicemail": {"box_id": "4", "department_id": "1", "message_id": "19", "new_messages": 1, "total_messages": 4}}
{"type": "voicemail.box_updated", "at": "…", "voicemail": {"box_id": "4", "department_id": "1", "new_messages": 1, "total_messages": 4}}
```

- `new_messages` and `total_messages` are the box's counts after the change.
- `message_id`, `heard` and `transcript_status` are omitted on `voicemail.box_updated` and when empty; `deleted` is true on `voicemail.box_updated` when a box was deleted.
- Moving a message between boxes publishes `voicemail.message_deleted` for the source box (to its audience) and `voicemail.message_created` for the destination box (to its audience).
- Delivered only to accounts that may open the box over HTTP: the box's owner extension, shared box members, and accounts with `voicemail.view` or `voicemail.edit` in the box's department.

### fax

Sent when a fax of a box arrives or is queued, at each step of its sending or receiving, and when
it is read, marked unread or deleted. `event` says what happened: `received`, `queued`, `sending`,
`receiving`, `progress` (a running fax got further: a page, the speed, the stage), `sent`,
`failed`, `retry_scheduled`, `cancelled`, `read`, `unread`, `print` (its way to the paper got further:
read the fax for its `print`) or `deleted`. The message carries how far
the fax got, with the members of `GET /api/faxes/{id}`: `stage`, `page`, `pages_done`, `pages`,
`rate_bps`, `page_elapsed_ms`, `page_estimate_ms`, `left_ms`, `t38`, `attempts`, `max_attempts`,
`next_attempt_at` and `error` ([fax.md](fax.md#progress), which has the model and two example
sequences). A running fax goes out at most once a second, with its newest state; between two messages the
client draws the movement of the page itself ([fax.md](fax.md#movement-within-a-page)). The web caller's Fax tab loads its list and its unread
count again and tells about a fax that arrived ([fax.md](fax.md#reading-faxes-in-the-web-caller)).

```json
{"type": "fax.changed", "at": "…", "fax": {"id": "41", "box_id": "3", "department_id": "2", "direction": "out", "status": "sending", "event": "progress", "stage": "sending", "page": 3, "pages_done": 2, "pages": 7, "rate_bps": 14400, "page_elapsed_ms": 500, "page_estimate_ms": 21000, "left_ms": 102500, "t38": true, "attempts": 1, "max_attempts": 3, "next_attempt_at": null, "error": ""}}
{"type": "fax.changed", "at": "…", "fax": {"id": "31", "box_id": "4", "department_id": "1", "direction": "in", "status": "received", "event": "read", "stage": "done", "page": 0, "pages_done": 2, "pages": 2, "rate_bps": 9600, "page_elapsed_ms": 0, "page_estimate_ms": 0, "left_ms": 0, "t38": false, "attempts": 0, "max_attempts": 1, "next_attempt_at": null, "error": ""}}
```

### missed_calls

Sent when one of a person's devices marks missed calls seen (`POST /api/me/missed-calls/seen`). Delivered only to that signed-in account's open sockets.

```json
{"type": "calls.missed_seen", "at": "…", "missed_calls": {"unseen": 0, "seen_at": "2026-12-07T10:00:05.120Z"}}
```

Sent when a profile picture was set, changed or removed: by the person, by an admin, or taken from
a sign-in or the directory. It names nobody; the apps read `GET /api/users/avatars` again, which
lists only the people the reader sees, and otherwise read it once a minute.

```json
{"type": "pictures.changed", "at": "…"}
```

## For the parts that build on it

- **Web caller and apps**: listen for the calls of the person's own extension; they come without
  a permission. The softphone's own call state stays the SIP stack's; these events tell about the
  other devices of the extension, and `GET /api/me/calls` says which device each call is on
  ([own-devices.md](own-devices.md)).
- **BLF panel**: `extension.presence` reaches everyone who sees the extension in the presence list,
  published and shared departments included.
- **Wallboard and queues**: add their own message types and a member each, with an audience, in
  package `live`; the socket, the coalescing and the checks stay as they are. A new type needs a
  `Key()` so that newer messages replace older ones.

## Testing without Asterisk

`NEOPBX_ASTERISK_SIMULATED=on` (with `NEOPBX_ASTERISK=on`) runs the real call engine against an
Asterisk simulated in memory (`asterisk/simulated`): every device that is on is a phone, registered
except web callers, that answers after three seconds and hangs up after 15 minutes; every trunk
that is on is a provider that answers. Calls made with `POST /api/calls` then go through the
engine, the journal and the live events as on a real server. The browser tests use it
(`web-ui/e2e/call-pages/live.spec.ts`, [test-stack.md](test-stack.md)); never use it for real calls.
