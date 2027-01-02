# A person's own devices

A person usually has several devices at once: a desk phone, the web caller in one or more
browsers, the desktop app, and the phone apps. This page describes how NeoPBX treats them as
one person: each is a device of its own, a call rings all of them, answering or declining on one
settles the others, and a live call moves from one device to another without the other party
noticing more than a short gap.

| Part | Where |
|---|---|
| Devices of clients, credentials, the limit | `calling/credentials.go`, `calling/owndevices.go`, `console/sipws` |
| Routes | `console/routes/owndevices` (`/api/me/devices`, `/api/me/calls`) |
| Ringing, answered and declined elsewhere | `engine/ring.go`, `forwarding/ring.go` |
| Moving a call | `engine/move.go`, followed by `recording/companion.go` and `monitor/monitor.go` |
| Live events | `call.move` ([live-events.md](live-events.md)) |
| Web caller | `web-ui/src/lib/softphone` (`client.ts`, `owncalls.ts`, `softphone.ts`), `web-ui/src/lib/webcaller` |

## Every client is a device

Every browser, every desktop app install and every phone app keeps a random id of its own (the web
caller in the browser's local storage under `neopbx_client_id`, 32 characters) and sends it with
each request for its login:

```http
POST /api/webcaller/credentials
{"client_id": "k3J9...", "client_kind": "web"}
```

- The server finds the device of that client on the person's extension (`devices.client_id`, unique
  per extension) or makes one: a web device for a browser or the desktop app, an app device for a
  phone app, both on the WebSocket transport, each with its own SIP login of 12 hours that the
  client renews (decision P42).
- The new device gets a name the server proposes from the client, in the request's language: a
  browser's from its User-Agent ("Chrome on Windows", "Firefox on Linux"), the desktop app's from
  the computer's name it sends (`client_name`, "Desktop app on clara-laptop"), a phone app's from its
  model ("Phone app on Pixel 8"). A second device of the same name gets a number: "Chrome on
  Windows (2)". The person changes the name under Your devices.
- `last_seen_at` is set on each credentials request and when the device's socket opens, beside
  the socket: calls do not wait for it.
- A client without an id gets the person's one web device without one, as before (#270). The web
  device the web caller made before clients had ids ("Web caller") becomes the first client's, with
  its favourites; it gets a new password.
- `NEOPBX_OWN_DEVICES_MAX` (10 by default, 0 for no limit) is how many devices a person's clients
  may have. A client beyond it is refused with `device_limit` until the person removes one; a client
  that has its device keeps it at the limit. Desk phones and other devices an admin made do not
  count.
- `NEOPBX_OWN_DEVICES_UNSEEN_DAYS` (30 by default, 0 keeps them) is how long a client may go unseen
  (decision P125). A device whose client was not seen for that long (or, never seen, was made that
  long ago) no longer counts towards the limit, so browsers that keep no client id do not fill it. An
  hourly job removes such devices of browsers and desktop apps, each with the audit entry
  `device.removed_unseen`, and closes their sockets; a phone app's device goes with the app's
  sign-in.
- Two requests at once of the same person are one after the other: the extension's row is locked
  (`SELECT ... FOR UPDATE` on PostgreSQL; SQLite has one writer) and the unique index holds the rest,
  so they make one device and hand out one password that works (#328).

Each device has its own socket (`/ws/sip?device=`), so a browser, a desktop app and a phone app
of one person stay registered at once without closing one another's sockets. A newer socket of the
same device still closes the older one (4000): the same browser in a reload. Two tabs of one browser
share its device; the tab lock decides which one rings. Disabling a device, switching its transport
away from `ws` or removing it closes its open socket at once (4403).

## Your devices

`GET /api/me/devices` lists every device of the person's extension, oldest first: desk phones and
other devices an admin made with `own: false`, the clients' devices with `own: true`, each with its
kind, the kind of its client (`web`, `desktop`, `mobile`), whether it is registered and when it was
last used. The person renames (`PATCH /api/me/devices/{id}`) and removes (`DELETE`) their own; a
device an admin made answers `device_not_own`. Removing one closes its socket at once (4404) and
takes its endpoint out of Asterisk's configuration, so its registration ends; its client gets a new
device the next time it asks for credentials. An admin sees the clients' devices on the extension's
page with their kind and last use, and removes them there like any device.

The web caller has the list as Your devices on its settings page.

## Ringing all devices

A call for the person rings every device of the extension that their status and ring rules name
([forwarding.md](forwarding.md)), and the mobile when the status says so.

- **Answered on one**: the others stop with cause 26. Asterisk sends their CANCEL with
  `Reason: SIP;cause=200;text="Call completed elsewhere"`, which desk phones and the web caller read
  as answered elsewhere, so they show no missed call. The journal records their legs as
  `answered_elsewhere`.
- **Declined on one**: a decline is a decline for the person, on every device. A device that answers
  the INVITE with 603 Decline (cause 21) declines the call; the others and the mobile stop the same
  way as when one answers (cause 26, so no missed call there), their legs are recorded as
  `declined_elsewhere`, and the call takes the person's busy rule (voicemail, another destination,
  or busy). The web caller's Decline sends 603. A device that is busy (486) or cannot be reached is
  not a decline: the others go on ringing. Desk phones decline with whatever code they are set to;
  set them to answer a rejected call with 603 for this to hold on them too.
- **Forwarded with the phone's forward key**: a device that answers the INVITE with a redirect
  (302, the forward or deflect key) names a number. Asterisk never follows it. When the call rings
  the person's extension alone (it was dialled or sent there), the engine diverts it to that number
  as the person's own divert (`POST /api/calls/{id}/divert`) would, with the person's rights: their
  outbound rules and caller ID rules apply, the other devices stop with cause 26, and the call
  record's ring segment of the extension ends `diverted`. It counts as a forward, so it never goes
  back to the extension, to a place the call was at, or past five forwards. A number the divert
  refuses (an emergency number, the extension itself, one nobody has), an emergency call, and a
  redirect from a member of a ring group, a queue or any call that rings several people are the
  device's decline as above: for a group or queue call only that member's part ends, and a queue
  counts it as a missed offer like any decline.
- **Sent to voicemail or answered with a message**: while a direct call rings at the person's
  extension, `POST /api/me/calls/{id}/voicemail` stops the person's devices with cause 26, diverts
  the caller straight to the person's own enabled voicemail box, and writes the audit entry
  `call.sent_to_voicemail` (shared ring-group and queue calls are refused with `transfer_refused` so
  one agent cannot take a group call away from the others). `POST /api/me/calls/{id}/reply` sends a
  short message to the caller (a direct chat message to an internal colleague with an account, or an
  SMS through an enabled SMS number after screening the caller's number against the person's
  outbound rules and emergency numbers), declines the ringing call for the person's extension, and
  writes `call.replied`. Both routes act on the signed-in person's own extension only and are
  refused while an admin is signed in as someone else.

## Live calls on all devices

`GET /api/me/calls` lists the person's live calls with the device each is on (`device_id`,
`device_name`), the devices that ring for it (`ringing_device_ids`), the other side (`remote`),
whether it is on hold, whether the person may move it now (`movable`) and the move that rings
(`move`), and whether the emergency service may be on it, calling back (`may_be_callback`,
[forwarding.md](forwarding.md#a-call-back-after-an-emergency-call)), and the door station on the call for
the people who may open it (`door`, [doors.md](doors.md)). The phone apps poll it; the web caller reads it after each call event of its socket. It
answers without a permission and only the person's own calls: a person without `call.view` sees
their calls here and in the web caller (#343).

A call that is gone from the list is over. So the server never leaves one out that may still be up
(#3346):

- After a start it takes the calls over from Asterisk. Until then it answers 503
  `asterisk_unavailable` instead of a list, also while it stops.
- A single call may take longer: Asterisk gives no answer about it, which can last until it does, or
  the configuration of where it goes can't be read yet, for 30 seconds at most. The list shows such a
  call as it was saved before the start, and it can't be moved.
- When Asterisk doesn't say which call a channel belongs to, or another server had the phone system,
  nothing is known of such a call. The answer is 503 then, for two minutes at most: no phone rings
  longer.

On a 503 a client keeps what it had and asks again. Servers up to 1.4.0 answer with a list without
the call, or an empty one.

## Moving a live call

The person moves an answered call from the device it is on to another of their devices, or to the
mobile number of their forwarding settings:

- **Send**: from the device in the call, "Move this call" picks the target
  (`POST /api/me/calls/{id}/move` with `{"device_id": "14"}` or `{"to": "mobile"}`).
- **Take**: every other device learns "you are in a call on Desk phone" and offers "Take it here"
  (`POST /api/me/calls/{id}/take` with its own device). The engine rings only that device, with the
  SIP header `X-NeoPBX-Take: <call id>`; the web caller and phone app answer such a call by
  themselves when they asked for exactly that call, and ring as usual for any other.
- **Back after a reload**: a web caller whose page was loaded anew takes the call of its own device back, with
  `"back": true` in the same request ([web-caller.md](web-caller.md#what-keeps-a-call-up-across-the-network)). Without it a
  take by the device that has the call is refused (409 `same_device`).
- **Call id on every ring**: every INVITE the engine sends to a device carries
  `X-NeoPBX-Call: <call id>`. The phone app pairs a SIP call with its push wake and with the call
  in `GET /api/me/calls` by that id, so a withheld number or two calls from the same number show
  as the right calls; without the header it falls back to the caller's number.
- **A call that may be the emergency service calling back**: the INVITE to a device of the person who called
  for help in the hour before carries `X-NeoPBX-Callback`. At a blocked address a device rings for such a call alone
  ([security.md](security.md#emergency-calls-from-a-blocked-address)). `stays` says that the device placed the
  emergency call: the web caller leaves the call up as the person signs out, also where it cannot read
  `GET /api/me/calls`. Any other device gets `rings`.
- **Call-ID of a call the device made**: for a call the person's device placed, `GET /api/me/calls`
  gives the Call-ID of the device's INVITE (`sip_call_id`), so the phone app finds its own call
  among two to the same number; it is empty for a call the server rang the device with. By the same
  Call-ID it learns from `emergency` that its call is an emergency call, whatever was dialled (#3167).
- **Answer a pending ringing call**: a waking phone app, or a browser its push opened, calls
  `POST /api/me/calls/{id}/answer` with its `device_id` to take the exact ringing call it showed from
  push. The engine checks that the device belongs to the signed-in person's extension and that the call
  rings that extension or woke one of its devices, or that the person is being added to it, then rings only that device with `X-NeoPBX-Take: <call id>`. When the app
  answers, the engine connects it to that call and cancels the other ringing legs of that call while
  leaving any second ringing call untouched. Refusals: `call_not_ringing` (409) when the call is no
  longer ringing, `answer_in_progress` (409) when that device already has an answer leg ringing,
  `device_offline` (409), `call_not_found` (404), `device_not_found` (404). A device
  that declined the call cannot take it any more. Desk phones keep directed pickup, and so does the web
  caller for a call that rings at the extension.

### From a desk phone

The dial code `*88` (`call.take`, [forwarding.md](forwarding.md#dial-codes)) takes the person's own answered call from another of
their devices to the phone that dials it (#678). The phone's call takes the old device's place at once
(`engine/take.go`), with the same steps as an answered move below, so nothing rings and the other
party hears no music. With several calls the one that talks comes over before one the other phone
holds, and among those the one answered last. Only calls of the extension the phone belongs to
count, never a colleague's, one that still rings, or one the extension listens to. Without such a call
the phone's call ends with `nothing_to_pick_up`. An emergency call is taken like any other. When a take
fails, the call stays on the device it is on.

An installation where another code starts `*88` (an administrator's `*8`) has the code switched off, as
`#88#`, until someone gives it one that fits.

### The engine's steps

1. The engine finds the person's leg in the call: a party of an answered call on a device of their
   extension, or the caller of a conference room's call.
2. It dials the target device as a new leg of the same call (role `move`), showing the other
   party's name and number (the room's for a conference). For the mobile it decides the number like
   one the person dials: their barring, the block lists, the refused ranges, their outbound rules
   and trunks; the call guard counts the new leg like any outside call ([security.md](security.md));
   an emergency number is refused. With the forwarding setting "the mobile confirms", the person
   presses 1 there first, so a mailbox that answers does not take the call.
3. The call goes on as it was while the target rings: no hold, no music.
4. When the target answers, the engine adds its channel to the call's bridge (or the room's, muted
   when the person was muted there), then hangs up the old leg with the result `moved`. The new leg
   takes the old one's place among the parties and as the caller when the old one was. The other
   party hears at most the moment between the two.
5. When the old device held the call, the hold ends: the other party hears the person again.
6. The journal closes the talk segment with `moved`, adds a segment `move` (the new device or trunk,
   the old device in `detail`, the time) and opens a new talk segment. The call keeps its id, its
   answer time and its outcome, so reports count it once.

When the target does not answer within the person's ring time, is busy, declines, cannot be reached
or does not confirm, its leg ends and the call stays where it was; the live event `call.move` says
why (`no_answer`, `busy`, `declined`, `unavailable`, `not_confirmed`). When the call ends while the
target rings, the target stops and the move fails with `call_ended`.

### What moves with the call

- **Calls over a trunk**, both ways: the trunk's leg stays, only the person's leg changes. The call
  counts once against its trunk's limits.
- **Queue calls**: the agent stays busy while the call moves and after; the queue counts one answered
  call with its whole talk time, and the wrap-up starts when the call ends.
- **Recording**: a recording of the mixed bridge goes on without a break. A stereo recording ends the
  person's piece on the old leg and starts the next on the new one; the file has both pieces in the
  person's channel at their times, so the gap in the file is the gap in the call. A paused recording
  stays paused, and the person resumes it from the new device. It stays one recording. A recording
  that a caller's yes in a call flow started is the exception for a move to a phone number:
  whoever answers there was not asked, so it ends before they are bridged, and only a rule that
  records the person without asking starts a new one ([recording.md](recording.md#rules)). The
  move waits for Asterisk to stop it; a person who hangs up the old device meanwhile keeps the
  call. When Asterisk does not stop it, the move fails: the number hears "please try again later"
  and is hung up, and the call stays where it was.
- **Listening in**: a supervisor who listens to the person goes on listening, through a new snoop
  channel on the new leg.
- **Conference rooms**: the person stays in the room with their role and mute state.

### What does not move

| Refusal | Code | Status |
|---|---|---|
| The call still rings: a ringing call is not a live call yet | `call_not_answered` | 409 |
| The call is on no device: parked, waiting in a queue or a menu | `call_not_on_device` | 409 |
| A call that listens to another call, a fax | `call_not_movable` | 409 |
| The person held the call through the API (a hold by the other side is fine) | `call_on_hold` | 409 |
| A move of the call rings already | `move_in_progress` | 409 |
| The call is on that device already | `same_device` | 409 |
| The device is not connected | `device_offline` | 409 |
| No mobile number in the forwarding settings | `no_mobile` | 409 |
| The mobile may not be called from here (emergency, barred, blocked, a call limit) | `number_refused` | 409 |
| The call does not exist, or the person takes no part in it | `call_not_found` | 404 |
| A device that is not the person's | `device_not_found` | 404 |

Only the person moves their own part of a call (decision P43: on an answered call only its parties
act on it). Nobody else does: the routes act on the signed-in person's own extension only, an admin
cannot move someone's call, and both routes are refused while an admin is signed in as someone
else. Each move and take writes the audit entry `call.move_started` or `call.take_started`; the
journal has the outcome.

## The web caller

- The softphone sends its client id, kind and (in the desktop app) the computer's name with every
  credentials request (`lib/softphone/client.ts`) and shows the device's name.
- `OwnCalls` (`lib/softphone/owncalls.ts`) keeps the person's live calls on all devices, the calls on
  other devices (`elsewhere`), `take()` and `move()`, and the moves the live events report. A take
  first tells the softphone to expect the call (`expectTake`); a move marks the softphone's call
  (`markMoving`), so it ends as `moved` instead of hung up when the engine lets go of it.
- The app shows a line per call on another device with Take it here, the call screen has Move this
  call with the person's connected devices and the mobile, and the settings page has Your devices.

## Tests

| Where | What |
|---|---|
| `calling/owndevices_test.go` | a device per client, the limit, requests at once on SQLite and PostgreSQL, the old web device, rename and remove |
| `console/sipws/proxy_test.go`, `console/webcaller_test.go` | two browsers or a web caller and a phone app stay connected; disabling or removing a device closes its socket at once |
| `engine/move_test.go`, `engine/wake_test.go` | moves of callee and caller, take, answering a specific pending ringing call among two ringing calls, failures, refusals, hold, decline and answer elsewhere, own calls, trunk calls and the mobile, the mobile's confirmation, conference rooms |
| `forwarding/engine_test.go` | a decline on one device stops the others and the mobile, and the busy rule takes the call |
| `recording/move_test.go`, `monitor/monitor_test.go`, `queues/move_test.go` | one recording in stereo and mixed, the pause kept, listening follows, the queue's numbers |
| `console/own_devices_routes_test.go` | the routes through the whole server with the engine on the fake Asterisk |
| `engine/take_test.go`, `calls/take_test.go` | the dial code: callee and caller, with a phone's send key, nobody else's call, the talking call of two, an emergency call and a take that fails; on the real Asterisk with audio both ways |
| `calls/move_test.go` | through the real Asterisk with audio checked both ways before and after: internal, inbound and outbound trunk calls, a queue call, a recorded call read back from the file, and the Reason other devices get |
| `web-ui/e2e/calls/devices.spec.ts` | in Chromium against the real Asterisk: two browsers ring, the other stops as answered elsewhere, a decline in one, Move this call and Take it here with audio |
| `web-ui/e2e/webcaller/devices.spec.ts` | Your devices and the line about a call on another device against seeded servers |
