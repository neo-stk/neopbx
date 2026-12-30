# The call engine

Every call in NeoPBX enters Asterisk's Stasis application `neopbx`. From there the call engine in
Go decides what happens: who rings, who answers, what the caller hears, when the call ends. This
page describes the engine's interfaces, its call model, how to add a feature to it and how to test
it.

The code is in `neopbx-server`:

| Package | What it is |
|---|---|
| `asterisk` | The port: the one interface through which the engine talks to Asterisk, its types, events and errors |
| `asterisk/ari` | The port against a real Asterisk 24 over ARI |
| `asterisk/fake` | The port in memory, with scripted phones, for tests |
| `internal/clock` | Time as an interface, with a manual clock for tests |
| `engine` | The call engine: a state machine fed by the event stream |

The engine is a library. It has a constructor (`engine.New`) and `Run(ctx)`, and no HTTP API or
store of its own. The server wires it to the ARI client, the store and the event bus.

## The port

`asterisk.Port` speaks in engine terms, not in HTTP terms:

| Group | Operations |
|---|---|
| Channels | `Originate`, `Channel`, `Answer`, `Ring`, `StopRing`, `Progress`, `Hangup`, `Hold`, `Unhold`, `Mute`, `Unmute`, `SendDTMF`, `Variable`, `SetVariable`, `Redirect`, `Continue`, `TransferProgress`, `StartMOH`, `StopMOH` |
| Bridges | `CreateBridge`, `Bridge`, `AddToBridge`, `RemoveFromBridge`, `DestroyBridge`, `StartBridgeMOH`, `StopBridgeMOH` |
| Media | `Play`, `StopPlayback`, `Record`, `StopRecording`, `CancelRecording` |
| Listen and whisper | `Snoop` |
| Speech | `ExternalMedia` |
| State | `SetDeviceState`, `DeleteDeviceState` (BLF), `SetMailbox`, `DeleteMailbox` (message lamps), `Endpoint`, `ReloadModule`, `Application` |
| Events | `Events()`, one channel for one reader |

Rules every implementation keeps:

- Every operation takes a context.
- The caller chooses the ids of channels, bridges, playbacks, snoop channels and recordings. The
  engine registers an id before it asks Asterisk, because events about the object can arrive before
  the request returns.
- Errors are `*asterisk.Error` values. Compare them with `errors.Is` against `ErrNotFound`,
  `ErrNotInApplication`, `ErrConflict`, `ErrInvalidState`, `ErrInvalid`, `ErrUnavailable`,
  `ErrNotImplemented` and `ErrFailed`. An operation an implementation does not offer returns
  `ErrNotImplemented`; nothing is a silent no-op.
- A channel is in at most one bridge. Adding it to a second bridge moves it.
- After `ChannelDestroyed`, every operation on the channel returns `ErrNotFound`.

`Originate` makes a channel that enters the application at once (`StasisStart` with the request's
arguments, state Down) and then dials. Dial events report the progress (`RINGING`, `ANSWER`,
`BUSY`, ...), and `ChannelStateChange` to Up means the far end answered. Against ARI this is
`POST /channels/create` followed by `POST /channels/{id}/dial`.

Events are Go types such as `asterisk.StasisStart`, `asterisk.Dial` and `asterisk.ChannelDestroyed`.
Use a type switch. `asterisk.ChannelOf` returns the channel an event is about. Two events come from
the connection, not from Asterisk: `ConnectionLost` and `ConnectionRestored`.

### ARI

`asterisk/ari` opens the event WebSocket (`/ari/events?app=neopbx`) and sends each command as a
plain HTTP request to the same server on 127.0.0.1. It does not use ARI's newer REST over
WebSocket, because that cannot carry binary bodies such as recordings, needs request ids matched by
hand and stalls every command while the socket reconnects. It does not use outbound WebSockets
either: those need a listener and credentials in the Go server and more generated Asterisk
configuration, for no gain on one host.

Every request has a deadline: the operation's context, or `Config.RequestTimeout` (ten seconds)
when the context has none. When the dial request of `Originate` fails, or its create request gets
no answer, the client hangs the channel up in the background with its own deadline and returns
the error at once, so `Originate` never takes longer than its context allows.

Asterisk closes an HTTP connection that stays idle for `session_keep_alive` (15 s by default). The
client's own HTTP client lets go of an idle connection after `ari.IdleTimeout` (5 s), so a command
does not go out on a connection Asterisk is closing. When that still happens (the connection served
a request before and closes under the next one before any byte of the answer), the client sends the
request once more on a new connection, but only where a second request cannot act twice
(`asterisk/ari/repeat.go`):

- GET, PUT and DELETE, and the POSTs that set a state (answer, ring, progress, hold, mute, music on
  hold, variables, presence, the subscription). On that repeat only, a 404 for a DELETE or for
  stopping a recording and a 422 for taking a channel out of a bridge count as done, since the first
  request may have removed it; the same status on a first request is an error as always.
- The POSTs that make something with an id of ours: a bridge, an originated or created channel and
  an external media channel. When the first went through, Asterisk answers 409 "already exists" and
  the client reads the object instead. This holds for an emergency call's leg too: with the
  engine's own channel id a repeat can't place a second call while the first channel exists, and
  when the first request never reached Asterisk the repeat is what places the call. A second dial
  of a created channel that answers 409 "Channel is not in the 'Down' state" counts as done; its
  other 409, "Channel not in Stasis application", goes to the dial's wait as before.
- Never again: playing media (Asterisk takes the same playback id twice and would play it twice),
  DTMF, redirect, continue, transfer progress, recording, snooping (an existing snoop id fails as
  500, not as "exists") and adding a channel to a bridge. Those fail as `ErrUnavailable`.

`Client.Run` keeps the connection up. When it breaks, the stream gets `ConnectionLost` and the
client dials again with a growing pause. After each connect it subscribes the application to
`endpoint:PJSIP` again (for registration events) and sends `ConnectionRestored`, also after the
first connect. Asterisk refuses that subscription with 422 while no PJSIP endpoint exists, as on a
new server without devices. The client logs that once at info level and tries again while the
connection lasts: at once after each apply of Asterisk's configuration (`Client.Resubscribe`, which
the pbx service calls), and otherwise with a pause that grows to five times `MaxBackoff`, since each
refusal is a line in Asterisk's log. A registration before the subscription works is not reported. The pause before a reconnect
starts small again only after a connection stayed up for `MaxBackoff`; a connection that breaks
right after it was made makes the pauses grow.

When another client registers the application `neopbx` (a second server process on the same
Asterisk), Asterisk sends `ApplicationReplaced` and gives that client the events from then on. The
client passes the event on, drops its socket, sends `ConnectionLost` with `ari.ErrReplaced` and
connects again after `MaxBackoff` (30 s), so two processes do not take the application from each
other every moment. It connects sooner when the other client is gone. That happens after Asterisk
stalled: it also answers connection attempts whose server gave them up or was restarted, and gives
such a closed connection the application (#2520). Every connection therefore also registers the
application `neopbx-holder`, which nothing uses and which Asterisk removes as soon as the connection
that holds it closes. The replaced client asks for it, at first after 500 ms and then at most every
2 s, and connects again once Asterisk answers 404. The engine logs an error, publishes
`asterisk.lost`, and after the next `ConnectionRestored` checks its own calls but leaves channels
and bridges it does not know alone, because they may be the other process's calls. A later
reconnect clears them as usual.

The end of such an abandoned connection can also switch off the application of the connection made
after it (#2841). That connection stays up and brings no events, and Asterisk says nothing on it.
While a call holds the application, `GET /applications/neopbx` still answers as if it were in use
(#3013). So a connected client asks for an event of its own (`POST /events/user/neopbx-hears`),
first after 500 ms and then every 5 s. When it does not come within 2 s while no other event comes
either, twice in a row, or when Asterisk answers 404, the client connects again. Asterisk refuses a
call between devices after some five seconds without the server, so the client is quicker when
Asterisk stood still for a dial (it was given up, or took a second): it waits 500 ms instead of 2 s
for the first event, and connects again after 100 ms. It does so once (#3168), until a connection has
brought an event.

After every connect the engine compares its calls with Asterisk. A call whose channel is gone ends.
When a talking call of two has only one party in its bridge, seen twice within the orphan grace, the
other is put back, as after a hold Asterisk carried out late. When Asterisk refuses that, the call
ends. Calls held through the API, emergency calls and possible call backs are left alone. What
Asterisk gave no answer about is asked again every 5 s while the connection is up, beside the
engine's loop, so no other call waits for it. A call that was up at the start is kept meanwhile and
taken over once Asterisk answers: only an answer gives it up (#3022), an emergency call too (#3230).

What Asterisk 24.0.0 does, checked with the integration tests and the samples in
`asterisk/ari/testdata/asterisk-24.0.0`, and what the fake does the same way:

- `Originate` to an endpoint that does not exist or has no registered contact fails at once with
  status 500 ("Allocation failed"), which is `ErrFailed`. No channel is made.
- `POST /channels/create` answers before the channel has entered the application. A dial in that
  moment fails with 409 "Channel not in Stasis application" (seen on a busy machine), so the client
  tries the dial again with a short, growing pause for up to a second.
- A dial whose far end hangs up or refuses the call sends no final `Dial` event. The cause of
  `ChannelHangupRequest` and `ChannelDestroyed` says why (17 busy, 18 no response, 21 declined).
  Only a far end that signals busy in-band, as the dialplan application `Busy()` does, gives a
  final `Dial` with `BUSY` first.
- A dial that reaches the timeout of `Originate` ends with a soft `ChannelHangupRequest` with cause
  32 and a `ChannelDestroyed` with cause 19.
- A hang-up through ARI sends `ChannelHangupRequest` with `soft` set and cause 32; only
  `ChannelDestroyed` carries the cause that was asked for.
- Hanging up a channel in a bridge sends `ChannelHangupRequest`, `ChannelLeftBridge`, `StasisEnd`
  and `ChannelDestroyed`, in that order (with a `ChannelVarset` for `STASISSTATUS` before the
  last).
- `PlaybackStarted` comes before a playback can be stopped: Asterisk publishes the state
  "playing" and only then marks the playback controllable, and a stop in between answers 500
  "Could not stop playback". `StopPlayback` tries again for up to a second.
- ARI takes the media of a playback as one comma-separated parameter, so a media URI must not
  contain a comma. The client refuses one with `ErrInvalid`.
- Channels stay in the application while no client is connected, and are still there after the
  reconnect.
- Every event about a channel in the application comes twice, once for the channel and once for
  its PJSIP endpoint, because the application also subscribes to `endpoint:PJSIP`. The two copies
  are the same message byte for byte, but other messages can come between them under load. The
  client keeps a SHA-256 of the last 4096 messages it read on the connection and drops a message
  it has seen, so the engine gets each event once.
- A phone that puts the call on hold sends `ChannelHold` and stops its audio. The mixing bridge
  passes the hold on: Asterisk plays music on hold (the holding endpoint's `moh_suggest` class) to
  the other channel, without a re-INVITE to its phone, until `ChannelUnhold`. The fake's `Hold` and
  `Resume` do the same. The holding phone usually gets no audio, but a hold right after the bridge
  formed was once seen to keep getting the other side's audio.
- After the event socket closes, Asterisk keeps the application registered but inactive while it
  has subscriptions (`endpoint:PJSIP`), so `ari show apps` still lists it. `Stasis()` fails all the
  same. `ari show websocket sessions` shows whether a client is connected.
- After `StasisEnd` Asterisk sends nothing more about a channel the application has no other
  subscription to (`app_send_end_msg` in `res/res_stasis.c`). Channels made with `Originate`
  have a second subscription and send `ChannelDestroyed`. A phone's channel that came in through
  the dialplan sends it only through the `endpoint:PJSIP` subscription; without that
  subscription it sends nothing after `StasisEnd`.
- A REFER on a channel whose `PJSIP_TRANSFER_HANDLING()` is `ari-only` (Asterisk 22.3 and later)
  sends `ChannelTransfer`: `referred_by` names the channel the REFER came in on and the channel
  bridged with it, `refer_to` the number of a blind transfer, or for an attended one the Call-ID
  of the dialog Replaces names with that dialog's channel and the channel bridged with it.
  Asterisk answers the REFER with 202 and does nothing more until
  `POST /channels/{id}/transfer_progress` reports `channel_answered`, `channel_declined` or
  another state; it then sends the phone a NOTIFY and repeats `ChannelTransfer` with that `state`.
  Samples are in `asterisk/ari/testdata/asterisk-24.0.0/ChannelTransfer-*.json`.
- Without that handling, a phone that transfers a call in a bridge of the application (SIP REFER)
  brings Local channels into it. Blind: `Local/<number>@neopbx-devices;2` enters with the argument `device`, then `;1`
  enters with no arguments and the transferring channel as `Replaced`, and takes its place in
  the bridge. Attended: `Local/_attended@transfer;1` and `;2` replace the transferring phone's
  channel in each of its two calls. Local channels send nothing after `StasisEnd`, and Asterisk
  drops one subscription to the replaced channel.

What happens to calls while the connection is down:

- Asterisk keeps every channel and bridge of the application. Answered calls go on talking.
- Events in between are lost. Commands fail with `ErrUnavailable`.
- New calls cannot enter the application. `Stasis()` fails and the generated failsafe dialplan
  takes them (emergency numbers, the fallback destination).
- On `ConnectionRestored` the engine asks Asterisk about every leg it knows. A leg that is gone
  counts as hung up, a leg that is up counts as answered, and calls that ended in the meantime
  finish their clean-up. A channel Asterisk does not answer about skips the rest of its call; the
  other calls are still checked. Channels and bridges in the application that no call knows are removed
  after a grace of two seconds, which also clears calls a previous server process left behind.
- While connected, the engine also ends a channel that sits in the application without the engine
  knowing it: one that two checks in a row found unknown, the first of them more than 30 seconds
  before by the engine's own clock. One log line names the channel. Nothing is checked while the
  connection is down; the channels in the application when the engine connects and bridges are
  never touched; a standby server runs no engine.

## The engine

### One loop

The engine runs one loop in one goroutine. Every event, every timer and every question from
outside (`Calls`, `Stats`, `Sync`) is handled there, one after the other, and all call state belongs
to that loop. There are no locks around call state.

This was chosen over one goroutine per call because the features ahead work across calls:
transfers join two calls, pickup takes a ringing leg from another call, queues hand callers to
agents that other calls compete for, and BLF follows every call of a device. In one loop these are
plain function calls on plain data. The price is that a slow Asterisk command holds up all calls.
ARI is on 127.0.0.1 and answers in about a millisecond, and every command has a timeout
(`Config.CommandTimeout`, five seconds by default). A request Asterisk does not answer holds the
loop until that timeout and then fails like any other error: the call it belongs to fails, goes
on without it or has it asked again beside the loop, and every other call goes on. No command from the loop waits without a deadline.

### What it needs

```go
eng, err := engine.New(engine.Config{
	Asterisk:    ariClient,        // asterisk.Port
	Directory:   directory,        // who is this number, which devices does an extension have
	Journal:     journal,          // call records
	Sink:        sink,             // live state, optional
	Clock:       clock.Real(),     // optional
	RingTimeout: 30 * time.Second, // optional
})
go ariClient.Run(ctx)
go eng.Run(ctx)
```

- `Directory` resolves a dialled number to a destination (phase 0 knows extensions), names the device
  behind a PJSIP endpoint and lists an extension's devices. A device's endpoint is `dev-<device id>`
  (decision P8). `engine.MemoryDirectory` is the in-memory version.
- `Journal.Save` gets the whole call record each time it changes and replaces the earlier version.
  `engine.MemoryJournal` keeps them in memory.
- `Sink.Publish` gets live events (`call.started`, `call.ringing`, `call.answered`, `call.held`,
  `call.resumed`, `call.changed`, `call.ended`, `asterisk.lost`, `asterisk.restored`). It must not
  block.
- `Features` gives the settings for hold and transfer (`engine.Features`); nil means the defaults.
- `Companions` gives the companions of an answered call (below); nil means none.
- `BridgeDTMF` makes every call's bridge pass the parties' digits to the engine
  (`dtmf_events`). Without it Asterisk may bridge the media natively and the digits never reach
  the engine. The server sets it, since the recording codes are dialled during a call.

### The call model

- A **call** starts when a device's channel enters the application with the argument `device`,
  or a trunk's with the argument `trunk`. Calls to and from the outside world follow the routing
  data (`Config.Routing`), and every destination goes through the registry `Config.Destinations`;
  [calling.md](calling.md) describes both.
- Each channel of a call is a **leg**: the caller's leg, and one leg per device the engine dials.
  A leg has a role (caller or callee), a device, a state (new, ringing, up), a dial status, and once
  it is gone a cause and a result.
- A call is in one **application** at a time. Phase 0 has two: `RingExtension` rings every online device
  of an extension at once, `Talk` is the answered call with caller and callee in the call's mixing bridge. When the callee hangs up
  first in a call of two and the call carries `ValueAfterCall` (a destination), the caller goes there
  once instead of the call ending; a call flow uses it to go on after a transfer.
- The engine updates legs from events before the application sees the event. A leg is gone after
  `ChannelHangupRequest`, `StasisEnd` or `ChannelDestroyed`, or when Asterisk took the engine's own
  hang-up. A soft `ChannelHangupRequest` the engine did not send (Asterisk's own dial limit, a
  hang-up on Asterisk's console) carries cause 32; a leg the engine dialled then waits for
  `ChannelDestroyed`, whose cause decides the leg's result (19 is `no_answer`).
- `Call.End` ends a call: the application leaves, every remaining leg hangs up (the caller with the
  call's cause, the others with normal clearing), the bridge is destroyed and the journal gets the
  final record. When a hang-up or the bridge's removal fails (Asterisk did not answer in time), the
  engine tries the clean-up again after 1, 2, 4, 8 and 16 seconds; after that it forgets the call
  and leaves its channels and bridge to the orphan check. The engine forgets the call when its bridge is gone and every leg is destroyed or
  has left the application. For a leg that left without `ChannelDestroyed` it waits two seconds
  for that event, to keep the cause it carries, and then forgets the call anyway.
- A leg's `Held` follows the phone's hold (`ChannelHold`, `ChannelUnhold`); the live events
  `call.held` and `call.resumed` and `CallSnapshot.Held` carry it.
- A pickup code (`Config.Pickup`) moves the dialling phone's channel into a call that rings
  elsewhere: the ringing devices stop as answered elsewhere and the call connects there with the
  picking leg in the role `pickup` ([presence.md](presence.md)).
- Transfers by phones are not carried out yet (phase 1). When a channel enters the application in
  place of a leg, the engine adds it to the call as a leg with the role `transfer` and ends the
  call: every leg hangs up, the transferring leg gets the result `transfer_unsupported`, the open
  segment closes with the same word, the call keeps its outcome (`answered`) and is ended by the
  side that transferred. The `;2` half of a blind transfer enters as a call from an unknown device
  and ends with `failed`.
- A party moves its call to another of its devices (`Engine.MoveCall`, `move.go`): the new device
  rings as a leg of the same call and takes the old leg's place once it answers
  ([own-devices.md](own-devices.md)).
- An answered call has its **parties**: the legs that talk, two or three. A transfer changes them,
  a merge makes three, and the caller's place (`Caller`) goes to whoever stays when the caller
  leaves. Hold, blind and attended transfers and calls of three are in [transfers.md](transfers.md).
- The engine carries out every phone's transfer itself: it sets `PJSIP_TRANSFER_HANDLING()` to
  `ari-only` on every leg, so a REFER arrives as `ChannelTransfer`. When a channel without it
  enters the application in place of a leg (Asterisk carried the transfer out with Local
  channels), the engine adds it as a leg with the role `transfer` and ends the call: every leg
  hangs up, the transferring leg gets the result `transfer_unsupported`, the open segment closes
  with the same word, the call keeps its outcome (`answered`) and is ended by the side that
  transferred.
- A call that was answered keeps the outcome `answered` however it ends, also when a transfer target
  did not answer; the segments say what happened.

How a phase 0 call goes:

1. The caller's device channel enters the application. The engine finds the device, the extension and
   the dialled number in the directory.
2. Unknown number: the caller is hung up with cause 1 (unallocated), outcome `unknown_number`. Own
   extension: cause 17 (busy), outcome `self_call`.
3. `RingExtension` dials every device of the callee whose endpoint Asterisk knows. A device Asterisk
   reports offline is dialled only while it has a contact Asterisk has not checked yet: Asterisk 24
   reports a device that just registered, and after its own start every device, as offline until it
   answered the first OPTIONS, and dials it all the same (#125, #3064). The engine keeps the contacts
   (`asterisk.Contacts`) from the `ContactStatusChange` events and from the list the server reads
   after every connection (`ContactsListed`), since Asterisk says nothing of the contacts it brought
   back from its database. Until that list is there, a device that is offline is dialled; when the
   list keeps failing for 5 seconds, the events alone decide until one comes. A device
   with no such contact (no registration, or only contacts measured as unreachable) is not dialled at
   all, since Asterisk would refuse it with two errors in its log, and is left out of the record. The
   caller gets ringing. No device that can be dialled: cause 20, outcome `unavailable`. A device that
   went away while Asterisk was down rings for the usual time until Asterisk has checked it. When it
   starts, Asterisk itself removes the contacts it rewrote to the address of a TCP, TLS or WebSocket
   connection (`prune_on_boot`, for devices with `rewrite_contact`, the default), since that
   connection is gone. Such a phone has no registration after a restart and is not dialled until it
   signs in again, which depends on the phone: at the latest at its next registration, and Asterisk
   grants a device on TCP or TLS 90 seconds at most (`astconf.StreamRegisterSeconds`, #3077). Ring
   groups, pages and intercom calls decide the same way.
4. The first device to answer wins. The others are hung up with cause 26 (answered elsewhere). A
   device that declines (603, cause 21) declines for all: the others stop the same way and the call
   gives up as busy ([own-devices.md](own-devices.md)). The
   engine makes the call's mixing bridge and adds the answering device, then answers the caller and
   adds it, and the call enters `Talk`. The caller is answered only once someone is in the bridge,
   so a failure on the way ends a call that was never answered.
5. A device that is busy or fails drops out. When none is left, the outcome is `busy` if any was
   busy or declined, otherwise `no_answer` or `unavailable`.
6. The ring time ends (the extension's own or `Config.RingTimeout`): every device stops, the caller is
   hung up with cause 19, outcome `no_answer`.
7. Either side hangs up while talking: the other side is hung up, the bridge goes, outcome
   `answered` with `ended_by` caller or callee.

The journal record (`engine.CallRecord`) holds who called (extension id and number, device, number), who was
called, who answered on which device, the start, answer and end times, the outcome, who ended the
call, the cause, every leg with its times and result, and the segments (ringing, talking). Its JSON
form follows the formats standard: snake_case names, timestamps in RFC 3339 UTC with milliseconds
and `Z`, `ring_ms` and `talk_ms` in whole milliseconds, null for what has not happened.

### A dial Asterisk does not answer

When Asterisk does not answer the dial of a device within the command timeout, nobody knows whether it makes the
channel, and somebody waits for that phone. So the leg stays, without a channel, and the engine dials again a second
later beside its loop, for half a minute at most (`engine/dialagain.go`, #2995). Each try has a channel id of its own; the
ARI client hangs up a channel of an earlier try should Asterisk make it after all. The ring time begins once every dial
of the call went out (`AfterDials`). When the last try fails too, the device counts as out of reach. This goes for all
that rings a device: a call, a transfer and its return, ring groups, queues, forwarding, a call the API places. An
emergency call never waits. A dial over a line goes on with the next line. When no line is left and Asterisk did
not answer the dial of one, that line is dialled once more as soon as Asterisk answers a question, which it is asked
beside the loop for half a minute at most, also for an emergency call (#3015).

### An answer Asterisk does not connect

When Asterisk does not answer one of the requests that connect two people (the bridge, the two channels in it, the
answer to the caller), it may have carried it out all the same. The engine then looks at what is there and asks for
what is missing, beside its loop, until both are connected or half a minute has passed (`engine/connecting.go`,
#3015). Nobody is hung up until then, and an emergency call goes the same way: the first try is what it always was,
and the second follows at once. Whoever hangs up meanwhile ends the call as answered. The adoption snapshot from
before the answer stays, so a server that starts in between connects the two.

A bridge Asterisk makes only after the engine gave it up is removed, for a call, a holding bridge, a conference, the
recording of one and a Discord channel (`Engine.lateBridge`, #3026). An empty bridge is in no list of the
application, so the orphan check would not find it.

### Restarts

Asterisk keeps a call's channels and bridge while the server restarts or updates. A fresh engine
adopts the calls it can rebuild instead of ending them (#2016):

- While a call talks between two parties in its own bridge, the engine keeps a snapshot for both
  channels: the record's fixed fields, the live legs with their device or line,
  results and hold state, the open segment, the counters of ids, and the end of a maximum duration.
  It does not grow with the call: the history (every leg and segment so far) comes back from the
  journal by the call's id (`JournalReader`), from its queue or the database. The engine writes the
  snapshot again when it changes. A write that fails takes it off every channel it went to, so a
  restart never adopts an old one, and logs one line; the next save tries again.
- The snapshots live in Asterisk's global variables, one per channel: `NPBX_ADOPT_<channel id>`
  (`engine.SnapshotVar`). Asterisk writes a channel's own variables only after a playback on that
  channel ends (a menu's greeting, a queue's prompt), a global one at once. The name comes from the
  channel id alone, as Asterisk or the engine gave it, never from caller ID or a header, and a
  snapshot counts only for a channel it names. Global variables do not survive a restart of
  Asterisk, as the channels do not. They do outlive their channels, so the engine removes a
  channel's snapshot when its call leaves the state the snapshot describes or ends, and keeps an
  index of the channels that have one in 32 more globals (`NPBX_ADOPTIDX_00` to `31`), as ARI cannot
  list global variables. At its first connect the engine first reads the emergency marks and the
  snapshots of the marked channels and takes the emergency calls over; only then does it read the
  index (32 reads), remove the snapshots of channels that are gone, read one snapshot per other
  channel it does not know (about half a millisecond each, so 500 calls of two channels take about
  half a second), and after the adoption remove those of channels nothing took over. A channel
  leaves the index only once its snapshot is gone; a batch writes the index with its new channels
  before the snapshots. A shard that cannot be read is not written until it has been read, and
  what Asterisk did not take is tried again after five seconds. The generated `extensions.conf`
  sets `clearglobalvars = no`, so a dialplan reload (any change of an extension, device or line)
  keeps the snapshots. A snapshot is about 1.5 KB; a value may be
  up to the body limit of Asterisk's HTTP server (over 16 KB, under 64 KB), and an index shard of
  500 calls holds about 30 channel ids. The ARI client sends variables in the body, since the server
  refuses a request line over 4 KB.
- Every dialplan context could read a snapshot with `GLOBAL()`. The generated dialplan reads none,
  phones run no dialplan functions of their own, and a snapshot holds no secret: ids, numbers and
  names of the parties, times, counters and the application's state.
- Up to 0.0.531 the snapshot was the channel variable `NPBX_ADOPT`. For one release the engine
  still reads it when a channel has no global one, so an update from such a version keeps its
  calls, and clears it then. It reads it only while the global `NPBX_ADOPTIDX_V` is not set: the
  first engine with globals sets it, so after that start an old value left in a channel never
  comes back. The emergency marks (`NPBX_EMERGENCY`) stay channel variables: they
  are set in the originate or once when a call becomes an emergency call, when no playback runs on
  its channels, and the orphan check reads them per channel without the engine's index.
- At its first connect, before the orphan check, the engine reads the snapshots of the channels it
  does not know. It adopts a call when its bridge holds exactly the two channels, both are up, each
  channel's endpoint is the device or line the snapshot names, and every device is still known. It
  rebuilds the call as `Talk`, with the live legs and the open segment reopened where the journal
  closed them at its start, and attaches the companions again, so hold, transfer, recording and
  hang-up work as before. After a takeover by another client it adopts nothing.
- A call that rang an extension's devices (as it came in, or after a menu or a flow) keeps a
  snapshot too, with where it goes, when its ring time ends and whether the caller hears the
  ringing tone inside the call. Both ringers can hand their ringing over (`RingTakeover`): the
  status ringer of package forwarding, which rings every extension on a server, and
  `RingExtension`. They do so only while devices alone ring: not while a mobile rings, a
  confirmation or announcement plays, or after a decline. The new engine resolves the destination
  again and gives the ringing legs to a fresh ringer of it, so the call goes on as without the
  restart. The device that answers is connected and the others stop as answered elsewhere. A
  decline stops the others and ends the call busy. When the ring time runs out, the status rules
  decide what follows (a forward, the voicemail box).
- A device whose app was not back from the restart before has no channel in such a call: its dial
  waits ([web-caller.md](web-caller.md#across-a-server-restart-the-sip-keeper)). The snapshot marks
  it (`waits`), and the new engine dials it again beside the devices that ring on, for what is left
  of the ring time. When whose devices rang no longer exists, the call ends as unavailable. A call
  somebody places with a click whose own app is the one that waits is lost over such a second restart.
- A caller who was up when the ringing began (a menu or a flow answered them, or the API made the
  call) hears the ringing tone inside the call. The snapshot says so (`tones`), and a call that
  rings at the takeover with its caller up and no music in its bridge counts as one that plays the
  tone, whatever the snapshot says. Whichever application goes on with the ringing stops the tone
  when it leaves, before the caller is connected (`Call.StopRingingCaller`). An emergency call
  does the same; a phone that dialled one is not up and gets no such command. A call that talks at
  the takeover gets no stop: Asterisk would end the music a held caller hears with it. Neither
  does one whose last snapshot still says it rings but whose caller is in the call's bridge with a
  leg that answered: the takeover goes on with that bridge (#2623), also when only the answered leg
  or nobody had entered it yet, and puts the missing ones in (#2652). An emergency call's caller is
  connected first and the tone stopped after it, so a slow Asterisk does not delay the connect; its
  takeover sends the stop also when the call was connected, if the tone had been played.
- An application can hand its call over too (`AppTakeover`): it names the destination that makes
  it again and the little state it needs, and the new engine resolves that destination and lets a
  fresh application `Resume` with the caller (in its holding bridge, which Asterisk kept playing)
  and the legs it had. A caller waiting in a queue does so ([queues.md](queues.md#across-a-restart)),
  and so does a parked call ([parking.md](parking.md#across-a-restart)) and each person in a
  conference room ([conferences.md](conferences.md#across-a-restart)), whose call talks in the
  room's bridge.
  A destination whose configuration comes after the engine connected (the queues, read from the
  database) says so with `Destinations.Wait` and `Ready`: until then the engine holds those
  takeovers and keeps their channels and bridges from the orphan clean-up, for at most 30 seconds.
  The resolver sees `Call.TakingOver` and skips checks meant for new entries; one that cannot read
  its configuration right now answers `ErrNotReady`, and the engine holds the takeover the same
  way and tries again every two seconds.
- A companion can hand its work over too (`CompanionTakeover`): its state rides in the snapshot
  (rewritten with every save, or at once with `Call.SnapshotChanged`), and the new engine attaches
  the companions of an adopted call at once and lets them `Resume` before their first `Changed`.
  They claim what runs on in Asterisk with `AdoptRecordingFor` and `AdoptSnoopFor`. The recorder
  does so with a running recording ([recording.md](recording.md#across-a-restart)).
- The engine writes the snapshots outside its loop, one batch at a time; the writes that wait
  meanwhile wait per channel, the latest value of each channel winning, so a removal is never
  dropped for a write that does not name that channel.
- A snapshot lives only while the call is in the state it describes: once the call leaves it (a
  parked call that comes back, a conference that ended, a talking call put on hold), the engine
  takes the snapshot off the channels, so a fresh engine never takes a call over as it was. A
  ringing or app snapshot names the caller first, whatever its role, so a call whose caller left
  by a transfer, or a person invited into a room, is taken over too.
- A caller in a menu goes on there too ([ivr.md](ivr.md#across-a-restart)), and so does a call in a
  flow at a step that plays or waits for keys
  ([call-flows.md](call-flows.md#across-a-restart)).
- Transfers go on too. A call a party put through blindly whose target still rings at the restart
  rings on, with the music in its bridge, and the target's answer connects it. If the target does
  not answer, the transferrer's phone rings again once the ring time is up, counted from when the
  target's phone began to ring, and shows the party that was put through. Phones the call rings
  after the restart show that party too. A parked call that comes back to its parker and the
  ring-back itself ring the extension's devices as before the restart, not through its status
  rules. Only the party holding a held call can take it back after the restart. A call held through
  the API (the console's attended transfer: its holder is out of the bridge, which plays music to
  the other party) stays held, and the holder can take it back or join it with the consultation
  call after the restart. An attended transfer by the phone (a phone hold and a second call) was
  already two talking calls that are taken over each.
- Anything else is an orphan as before: a call at another step of a flow when the server stopped.
- Emergency calls are never ended as orphans and never left stuck. Their channels carry
  `NPBX_EMERGENCY=<call id>:<role>` from the moment the call becomes one (set on the legs that are
  up, and in the originate of legs dialled later), and an emergency call keeps a snapshot while its
  lines ring too. The adoption takes emergency calls first, before any other call is taken over
  (other takeovers ring agents and devices): a talking one as any call, one whose
  line still rings by the rules below (#2358). Without a usable snapshot it pairs the marked
  channels of one call, the caller's and the line legs, from the marks. A marked channel it cannot
  pair is ended 10 seconds after the start, with its call's bridge, so the caller can dial again,
  unless it may be a line leg of an emergency call the engine has (see the rules); the orphan
  check and the orphan scan leave marked channels to that. A channel whose mark Asterisk did not tell
  counts as marked. It keeps its snapshot, and goes back to the takeover once Asterisk says what its
  mark is, or that it has none (#3028).
- An emergency call Asterisk gives no answer about as the server starts goes on as it is, with every
  channel marked as its own, and is taken over once Asterisk answers (#3230). It is asked about at
  once, every 5 seconds, when one of its channels is answered or gone, and at the end of its wait,
  always beside the loop. A channel Asterisk says nothing about is gone when the application's list
  no longer has it. A call that still rings waits 10 seconds at most: it is then taken over with the
  caller's channel, the line's or the snapshot left open, so a line that answers is connected and the
  next one is dialled. One that talks is only given up on an answer. A snapshot that was read once is
  kept for the takeover that follows, also when Asterisk does not tell it again, until another client had
  the application. A caller without a
  line whose snapshot nobody could read waits for it, since only the snapshot tells whether lines are
  left to try. When one more channel turns out to be the call's, the takeover is tried again at once with
  that one too. The doubt outlives a reconnect, also one after another client had the application; then
  nothing but the call in doubt is taken over or ended.
- An Asterisk that stands still holds the takeover up only briefly: after two commands in a row that
  ran out, each further one of that look gets a twentieth of the command timeout (at least 50 ms)
  until one is answered.
- A clean-up that is due while the server is not connected waits. When another client had the
  application since the server found an orphan or an unpaired channel, the one that has a snapshot
  again is in a call that client took over, and stays with its bridge. Everything else is still
  ended: the other client may have been a connection the server had given up itself (#3013). The
  bridge of an unpaired call stays as long as one of its channels is left alone.
- An emergency call that was answered is never ended by a takeover, whatever its last snapshot says
  (#2625). The takeover goes on with the bridge of the call's id where there is one: a leg in it
  counts as answered, also when its channel cannot be read, and is preferred to another leg that is
  up. When Asterisk does not tell on which line a paired channel is, it is asked every 3 seconds, also while the
  caller talks, and the call counts on that line from then on (`Call.learnLine`). When the bridge cannot be read, both sides are added again, and a refusal does not end the
  call. Two marked channels that talk in their call's bridge but cannot be paired stay up without
  the engine; it asks every 3 seconds, beside the loop, and ends the one that is left once the other
  hung up. While Asterisk does not tell about that bridge, two marked channels of the application count
  as such a talk, unless both are on lines and one of them only rings: those were dialled for a caller
  who is gone.

#### The lines of an emergency call

An emergency dial (`OutboundDial`) tries the hops of its route in turn: each line, and a line's
second server as a hop of its own. A hop with another to go rings for the emergency ring time per
line (`Routing.EmergencyRing`) and is then left, one that plays something for the outbound ring time; the last one stays
(#2264, `staysLast`). Before it hangs up a line at the ring time, the engine asks Asterisk for the channel's
state and keeps a line that is up, so an answer whose event is still on the way is never cut.
It asks beside the loop, about every line leg at once, and an answer that comes meanwhile connects.
A line whose channel Asterisk cannot tell about may have answered: it is asked about for the pair wait
(10 s) more before the dial leaves it. An Asterisk that answers nothing at all is asked again until it
does, before the dial moves on to the next hop; at the last hop's end for half a minute at most
(`silentFor`), and the caller hears the ringing tone meanwhile. Asterisk's own limit for the last hop's
dial is that much longer, so it does not end the line first. An Asterisk that stood still has a quarter
of a second to read an answer that came meanwhile, and is then asked once more.

The hang-up of a line the dial leaves goes beside the loop too, so no other call waits for it. The next
hop is dialled once Asterisk hung the line up or said that it is gone. An answer of the line that comes
meanwhile counts after that: it connects only when the hang-up failed. Then a line that still rings is
asked about and hung up again a second later.

A hang-up Asterisk gave no answer to may still be carried out when it goes on, also after the line's answer
(#3246). The caller is connected to that line at once all the same (`OutboundDial.connect`): most such lines
stay, and nobody at the emergency service waits in silence. When the line then goes for the old hang-up, the
call does not end but goes on as if the line had been hung up in time, with the next hop, and the caller hears
the ringing tone again (`Call.lineCut`). The old hang-up shows as a soft `ChannelHangupRequest`, or as an end
nobody told about; when the other side hangs up, the call ends. A line that is found gone before its events are here
has a second for them to say which it was (`whyWaits`, `unsureLine.gone`); without a word it counts as cut, and the
caller waits that second for the next line. The engine asks for the channel every 3 seconds,
beside the loop, until Asterisk has told for half a minute (`hangupReadFor`) that it is there. From then on the
end of the line ends the call as always.

The same holds after a restart. The call's snapshot says of the line since when its hang-up is out (`hangup_at`,
moved on while Asterisk stands still), from the moment Asterisk is asked until that half minute is over, and keeps
the dial's place while the caller talks on the line. The next server goes on with that time, also after several
restarts, but watches a line that is still there for 10 seconds at least (`hangupWatchFor`). It builds the dial from
the place only when the line goes (`Engine.dialAgainAt`). When the line was gone as the server started, nobody saw
why: if the server began within the half minute, the call goes on with its next hop too, as long as the caller is
there (`Engine.lineCut`, `adoptSnapshot.afterLineCut`), however late Asterisk tells the state. So it does when the
line goes just as the server takes the call over (`whyLineLeft`). A recording of the talk ends there. Else, also with
a time that is missing or still to come, a line that is gone ends the call as any other. A server that does not know
the time takes the call over as it always did, and the end of the line ends the call.

A call taken over from its marks because Asterisk did not tell its state counts as one whose line has a hang-up out
(`adoptedRing.untold`, #3334): for half a minute after Asterisk answers about the state again. When the line goes for
that, or fails before it answers, the route is built anew from the number the caller dialled, and the lines in it are
dialled from the start, the one that went last. A caller who did not dial the number themselves, as after a transfer,
has no such route, and the call ends. Only the server that sees the line go does so: the snapshot it writes says
nothing of a hang-up, so after another restart a line that is gone ends the call.

The lines and the caller of an emergency call that ends
while it rings are hung up beside the loop as well, until Asterisk answers; the call counts as over at
once. A call with a bridge ends in the loop, as every other call does.
A hop that was left is kept, and the call never ends while one exists: once the route is through,
the dial goes back to the hops it left, in their order, the last of them with the outbound ring
time, and those count as hops still to go for the ones before it. A hop that refused or failed is
not dialled again. A hop left again in that round is kept for one more round only if the round's
last hop fails, so each round is shorter than the one before. A line that goes once its ring time is over counts as
left, also when the engine had not hung it up yet. A hop with early media and no answer
is left later than one that rings (`playsOn`) and dialled again too. The failsafe does the same in
`neopbx-failsafe-emergency-next` ([asterisk-config.md](asterisk-config.md)).

**The short first round** (#3262). While the route has another hop, a hop that sends nothing back at all is left after
4 seconds, 8 over TCP and TLS (`hearLine`, `dropSilent`). It goes to the end of the route (`OutboundDial.owe`,
`TrunkChoice.waited`), and once the route was tried, those hops have their turn with the emergency ring time. The hops
Asterisk refused in that round have theirs among them, in the route's order (`queueRefused`). From then on the call
follows the timetable it would have without the short round (`wholeRounds`), so that nothing comes earlier than that:

- A line that is alone in its turn, because the others failed, is left at its ring time all the same when it was not the
  last one of the route (`wasNotLast`), and dialled again.
- When the route is through sooner, because a line refused the call at once now, the time that is left is for checks of
  the silent and refused hops (`waitsForRoute`). One that answers has its turn at once. A check that fails in that time is
  not the last one.
- A hop Asterisk refuses only since the call is later (`refusedTurn`, `Engine.linesDown`) counts for its whole ring time
  there: without the short round the call would be out for it.

No hop that says nothing is given up while the call goes on: it rests (`OutboundDial.resting`). While a line rings as the
last one, the resting hops are checked every 10 seconds (`checkResting`), and so are the silent ones the call left. One
whose provider answers has its turn after the ringing line's ring time. In the end each is dialled once by its address
(`Trunk.Address`), which Asterisk does not refuse, for 8 seconds, and checked a last time before the call ends. The very last
of these dials stays for as long as Asterisk repeats the call, 32 seconds, when nothing came back (`waitLong`): a slow provider
may answer yet. When that line had a whole ring time before and another one never did, as when Asterisk refused it each time,
the other one is dialled once more and has the long time (`lastAgain`). The resting hops are checked every 5 seconds meanwhile.
One that is back is dialled at once as long as the last line has said nothing, and that one has its try again when it does not
take the call. A line that still rings as its ring time ends the call rings on for that check (`endRing`).

A line whose dial Asterisk did not answer counts as one that is still to try (`unanswered`, #3465). So the last line of the route
is left after those few seconds too when it says nothing, and the unanswered one is dialled again before the silent ones have
their turn: once, in its own turn, and only after Asterisk answers a question and has no channel of the first dial
(`awaitAsterisk`). When Asterisk stands still for longer than half a minute, it has its turn with the silent ones.
The line never has two calls at once by that: a dial goes out only after its channel was made, and a channel that comes late
is hung up. At most it sees a call that is cancelled, and then a new one.

Such a call can be through its lines sooner. The time is the caller's (`staysFor`): the last line rings on, or the resting lines
are looked at every 5 seconds, until the call has lasted about as long as it would have without that dial.

**While the ringing line says nothing** at its turn after the short round, all other silent and refused hops are checked
after 4 seconds, 8 over TCP and TLS, and every 5 seconds from then on (`checkResting`, `quietAgain`), and so is its own
provider: Asterisk repeats a call only after up to 16 seconds. One whose provider answers is dialled at once
(`isSooner`), after Asterisk said that nothing came back from the ringing line and has hung it up. That line has the next
turn, with its whole ring time (`waitsAgain`). While Asterisk cannot say it, the line keeps the call.

- A line that answered anything, also with `100 Trying`, keeps its ring time.
- A line whose own provider answers a check keeps the call for 5 seconds more (`aliveFor`): it is there, and may only be
  slow with the call. An answer of another provider waits half a second for that one (`ownFirst`).
- A hop goes before others once in a call, since a provider may answer checks and no calls. When it says nothing either,
  it is left after the time of the short round, and has its own turn later.
- What this saves is not lost for the lines behind it: from the first time on, refused hops are checked until each hop
  of the route would have had its ring time (`wholeRounds.until`).

While the call waits with no line ringing (`waitsForRoute`), the resting hops are checked every 5 seconds too (`waits`).

**The call has an end** (`overdue`), also when providers answer checks and take no call. Its time is what the rounds over
the route take when every hop is left each time (`mostTime`): each round is one hop shorter, the last hop rings for the
outbound ring time, and 8 seconds for each hop come on top for the short first round. It is 13 ring times at most, six and
a half minutes by default, and never less than one whole turn for each hop. After it no hop is dialled in turn any more, and none
is checked. Each hop that said nothing has its one try by address, the last one for up to 32 seconds. All in all the call stays
under 14 minutes ([lines.md](lines.md#emergency-calls)): the more hops still have their try by address, the sooner the rounds are
over (`endTakesLonger`), and a line that is back is dialled once more only while there is time for it (`hasTimeFor`). The snapshot has how much of that time is left (`adoptDial.TimeLeft`, not a time of day,
since the next server may have another clock) and which hops had their try by address (`Addressed`). The server saves it
every 10 seconds while it dials. So a call goes on with its time over a restart, however often the server restarts, and
gets a line for one ring time at least from each server. When the last line rang for the outbound ring time before the time was
over and nobody answered, the resting hops have their try by address too before the call ends.

**Before it ends, a line has had long enough to answer** (`staysLast`), whatever ended the rounds: the emergency service may have
the caller in its queue, and calling again puts them at its end. The line that rings or plays when nothing else is left stays until
ten minutes after the start of the call, and for five minutes from its own dial at least (`Config.EmergencyStays`, and half of it).
When none rings then, the hop that rang last is dialled once more (`ringsLast`), and at its address when Asterisk refuses it. A
line that rings at its try by address counts too: then it stays, and the call does not go back to the other one. It happens once in
a call, and not for a line that refused the call since. Asterisk's own limit for each dial is as long, since any line may turn out to
be the last one. A line that rings at its try by address while another address is still to try is left for that one and has the call
back after it, also when another line had the time already. One that had it itself does not. When nobody answers, the caller hears the announcement. A server that
takes the call over during it plays it from the start once more and then ends the call, and a third one ends it at once
(`refusesOn`). The snapshot has the hop and whether one had the time
(`RangLast`, `RangLong`), and for how long the call goes on (`Lasts`).

**A line that plays before it answers keeps the call for the outbound ring time**, also with another line to go (`playsOn`). At the
end of the ring time per line Asterisk is asked whether sound has arrived from it (`CHANNEL(rtcp,rxcount)`), since it reports each
`183 Session Progress`, also one without sound. Without an answer to that the line counts as ringing. Whether the sound is an
announcement or the provider's ringing tone, nobody can tell.

The snapshot keeps all of it among the hops the dial left: `waited` for one that has its turn to come, `refused` for one
that rests. A server that does not know the first goes back to it as to any hop it left. A server that takes the call
over does not leave its ringing hop early.

Asterisk refuses to create a channel to a line whose last check got no answer. The dial goes on to the
next hop at once and keeps the refused one apart (`OutboundDial.refused`, #3224). Once no hop is left to
try but those, it has all of them checked again at the same time, beside the loop
(`OutboundDial.checkedHop`, `Config.LineAnswers`: `pjsip qualify`, then the state of the line's contact):

- The checks have 4 seconds together (`lineCheckFor`). A hop whose provider answers is dialled as any other,
  with the caller's location where the line takes one, and rings for the emergency ring time while another
  hop is to go. The rest rest (above). Then the dial goes back to the hops it left at the ring time.
- The first hop whose provider answers is dialled at once, while the other checks go on: a dead line holds
  up none that lives. It only waits a quarter of a second (`lineOrderFor`) for a hop before it in the route,
  whose answer may be a moment behind. An answer that comes while a line rings counts once that line is
  through; nothing is dialled beside it.
- When Asterisk refuses the hop again although its provider answered, it is checked once more, in the time
  left, or in 4 new seconds when that time ran out while a line rang. Then it rests.
- An error from `Config.LineAnswers` says that Asterisk stood still or turned the commands away, and the
  provider had less than 2 seconds to answer: nobody knows about the line, so it is checked anew, with 4 new
  seconds and 7 times more at most (`lineStands`).
- When another server took the application over, an answer dials nothing until this one has it back. A
  server that stops during a check leaves the hop to the next one.
- A line that rings at the end of its ring time stays up while the others are checked. When none of their
  providers answers and there is no hop to go back to, it rings on as the last one does.
- Hops whose dial Asterisk did not answer at all come first: nothing says that their line is down.

An emergency dial between two lines, also one that waits for the checks or for Asterisk, has no line leg and
keeps its snapshot all the same.

Asterisk takes a check that ran out for the line's state, also when a newer one was answered. So
`pbx.LineAnswers` has a line that answered checked once more after 3.5 seconds, when the ones before are over.
Calls that wait for the same line share its looks and its checks, one check a second. Their commands stand
behind no other on the control socket ([pbx-link.md](pbx-link.md#the-control-socket)).

#### An emergency call that rings at the start

An emergency dial keeps its place in the call's snapshot: the lines it reached, whether the
ringing hop is a line's second server and whether that line's other server is still to try, when
the hop's ring time ends, whether it carries the caller's location, the hops it left at the ring time
and those of the round over them still to dial (#2264; a snapshot from before has none), the hops Asterisk
refused, marked among those it left (#3224; a server that does not know the mark goes back to them), and the extension, device and number its route was built for (who
dialled, or who transferred the call to the number; a help line's number stays out). A fresh
engine takes such a call over by these rules, each pinned by the test named after it in
engine/emergency_takeover_test.go:

| Rule | What the takeover does |
|---|---|
| 1. Resumes only an emergency dial (`TestTakeoverRule1ResumesOnlyAnEmergencyDial`) | Only a call whose own emergency dial wrote the place resumes as a dial; for one release also an older snapshot whose ringing callee is a line leg to the emergency number. So does a caller nobody was connected to, without a line and with nothing saved: the former engine stopped before its first snapshot, and the route begins (`neverSaved`). Everything else keeps the plain ringing takeover (`adoptedRing`), which connects an answer and ends the call at the first failure: a phone, a mobile or an outside number the emergency service was handed on to, and channels paired without a snapshot. When the lines of paired channels fail and nobody was connected to the caller, the route is built from the number they dialled and the call goes on in it (`adoptedRing.unsaved`). A line leg or a phone of such a call whose mark or channel is read later rings on for it until one answers. |
| 2. The call's line legs (`TestTakeoverRule2TheCallsLineLegs`) | Every live channel Asterisk has that is marked as the call's callee on a line endpoint, named in the snapshot or not. A channel that cannot be read counts as alive. A channel whose mark cannot be read, or that has the mark and cannot be read itself, holds the next hop for the pair wait (10 s) at most; after that the next hop may go out, but the engine never hangs that channel up: once both can be read and it is the call's, it joins the dial, or is released as answered elsewhere if the caller already talks. |
| 3. What happens to the line legs (`TestTakeoverRule3WhatHappensToTheLineLegs`) | All are taken over. An answer on any of them connects the caller, and the others are ended as answered elsewhere only after the caller is connected. Otherwise the engine hangs none up and dials none again. A leg that cannot be read is asked about every 3 s until a read works. |
| 4. A live leg's ring time (`TestTakeoverRule4ALiveLegsRingTime`) | Its own start plus the ring time: the place's end for the hop it names, the start an older snapshot gives its hop, the channel's creation for a leg no snapshot names. The ring time is the emergency ring time per line while another hop is to go (a hop of the route, or a hop left at the ring time to go back to), else the outbound ring time. When it runs out the dial leaves the line, keeps it to go back to and tries the next hop, or on the last hop gives up, as without the restart (#2264). A leg the engine learns only after the takeover (`TestTakeoverRule4ALegLearnedLate`) has the same ring time from its channel's creation, also when that is over by then; beside another live leg the later end counts, and a line that rings is no hop to go. The place in the snapshot is that of the first line leg it names. When that leg goes while another one rings, the other one's hop takes its place, and the other server of the line that went is tried after the lines of the route. A leg the snapshot names and that Asterisk still cannot tell about when its ring time is over (`TestTakeoverRule4ALegUnreadAtItsRingTime`) is kept for the pair wait at most, counted from that end or from when the engine learned of it, and asked about every 3 s: it may have answered while no engine ran. |
| 5. The next hop (`TestTakeoverRule5TheNextHop`) | Dialled only when no line leg of the call is alive: the first hop of the route built again for the place's extension, device and number whose line neither the place nor a live leg has reached, the line's other server first when the place or a leg says it is still to try. An older snapshot counts the lines up to its ringing line in the route built again as reached, and reads which server rang from the channel. A line the engine learns only after the takeover (a channel read late, or whose mark is read late) stays in the hops to try, behind the lines nobody tried yet. A line removed meanwhile is not tried again. Once the route is through, the hops Asterisk refused, after a check (#3224), and those the snapshot names as left at the ring time, in their order (#2264). The hop the snapshot says is ringing counts as left too when the former engine went on from it at its ring time and stopped before it wrote that down (`TestAnEmergencyCallGoesBackToTheLineItsStateStillNames`, #3246): its leg is gone, and its ring time was over when the leg the snapshot does not name was made, or by now when there is none. A hop whose leg went before that had failed. When it was the last one to try, it is dialled once more: nobody saw why it went. When it had the caller's location, the call comes back to it without. A hop of an earlier round that rings is not dialled again in that round. |
| 6. Ending (`TestTakeoverRule6Ending`) | Only when no hop is left, neither of the route nor one Asterisk refused or one left at the ring time, or by the last hop's ring time of rule 4. |

**Nobody dials the emergency service again after it hung up.** A caller whose line answered and went while no
engine ran was connected, whatever the saved state says: the call ends as answered, and no other line is dialled
(`Engine.wasConnected`). Asterisk says who that is: a caller who was not up when the state was saved, or of whom
nothing is saved, and is up now. One who was up before a line answered, as after a menu or a transfer, has a mark on
their channel (`NPBX_EMERGENCY_CALLER`): `waits` as long as the call rings, `connected` from the moment a line has
them. The engine writes it beside the loop. Two cases are different on purpose: a line that goes for a hang-up from
before its answer (above), whether the talk was saved or not (`Engine.mayHaveCut`), and a call whose state Asterisk
did not tell while the two talked, for half a minute. There the end of the line does not say that the service hung up.
Without the mark, as from an older server, a caller who is up counts as connected when nothing is saved, and as one
who waits when the saved state had them up already.

The caller's phone stays unanswered with its own ringing tone throughout; no audio reaches it
before an answer (measured in the farm test
`TestAnEmergencyCallThatRingsAtARestartGoesOnToTheNextLineWhenItsLineFails`). When no line leg
is left at the takeover, the caller's phone is told to ring again, unless the bridge plays music.

#### An emergency call while the server stops

The engine is the last part of the server to stop: requests, jobs and flows that are still out need it, and
may take several seconds. It learns of the stop first (`Engine.Leaving`). Until its own end it goes on as
always, with calls that end, ring times that run out and new calls, and gives no emergency call up:

- When no line took the call, the caller goes on hearing the ringing tone. The call is saved with every line
  of its route still to try (`OutboundDial.staysForNext`). The engine tries them again after 1 second, then
  after 2 and then every 4 (`leavingAgain`), as long as it runs, and the next server does so when it starts. With no line in the route the caller hears that at
  once.
- When the ring time of the last line is over, the line rings on for the emergency ring time, which the next
  server keeps to. Asterisk's own limit for the line ends that at the latest, and then the route is dialled
  anew.
- A marked channel that could not be paired is left to the next server.

### A line that is gone

Calls over a line do not end by themselves for now when the provider is gone: a fault in Asterisk, details with
the lead. Such a call stays up until somebody on it hangs up.

What ends them is built and tested, but no line has it (`astconf.AskSilentLines` is off, #2959). The call tests
turn it on for their lines (`Trunk.SilenceSeconds`). With it on, `docker/asterisk/silent-line.patch` sends a
refresh of the session when an answered call on a line or a bridge got neither RTP nor RTCP for 60 seconds
(`NPBX_LINE_SILENCE_SECONDS` on the endpoint): an UPDATE where the other side takes it, else a re-INVITE with the
audio as it is.

- Any answer but 481 and 408 keeps the call up, a refusal too, and the question comes again after the next
  60 silent seconds. With 481 or 408 the call ends at once.
- Without any answer the call ends about two minutes after the line went away: 60 seconds, 32 for the question and
  32 for the BYE. The line's leg has the result `line_lost`, the call `ended_by` `system`, and the call log says
  "the other side was gone".
- On a line over TCP or TLS that refuses the connection the question is tried again every 8 seconds. After 32
  seconds without one the call ends in the same way (build level 10, #2975). It stays when the line takes a
  connection again or sends audio meanwhile, or when somebody takes the connection with a certificate Asterisk does
  not accept: that does not say that the provider is gone (#3017). A question Asterisk cannot even try to send, because the call came
  over another transport than the line is set to, ends nothing.
- During a T.38 fax nobody is asked. The fax has its own longest duration.

An emergency call is never asked, nor is a call that may be the emergency service calling back. Their channels on
a line have the mark `NPBX_LINE_STAYS`, whether the question is on or off, also when the call goes on to a number
outside. With the server up the engine sets it, for the numbers a call back can reach. With the server down the
failsafe sets it on its emergency calls and on every call that comes in within an hour of the last emergency call
(#2976), since it knows no departments. It takes the time of that call from four places: the global variable
`NPBX_EMERGENCY_AT` and the entry `neopbx-failsafe/server-emergency` of Asterisk's database, which the engine sets
when an emergency call goes out, when it ends and when it connects to Asterisk; and, for the failsafe's own emergency
calls, the global variable `NPBX_FS_EMERGENCY_AT` from the start on and the entry `neopbx-failsafe/emergency` from the
end on. The entries outlive a restart of Asterisk (#3018). An emergency call waits for no disk: the engine writes its
entry beside the loop, over the control socket (`Config.KeepEmergencyAt`; ARI may not write to the database), and the failsafe writes nothing to the database at the start. When the server stops during an emergency call, the hour counts
from that call's start.

A session timer that runs out also ends the leg with `line_lost`.

### Companions

A companion (`engine.Companion`) runs next to a call's application from the answer to the end,
without the application knowing it; call recording is one ([recording.md](recording.md)). The
engine attaches them on the first answer and then calls, always inside its loop:

- `Changed(c)` after any event that changed the call's parties (`Call.Parties`) or bridge;
- `Event(c, leg, ev)` with every event of the call's legs (DTMF too), and with the events of the
  playbacks, recordings and snoop channels the companion started (`leg` is nil for those);
- `End(c)` once, before the call's legs hang up.

Its tools on the call: `PlayFor` and `StopPlaybackFor`, `RecordFor` and `StopRecordingFor` (a
channel, or the bridge), `StopRecordingLater`, which asks Asterisk outside the loop and hands the
answer back into it, `SnoopFor` and `HangupSnoop`, and `AddSpan` and `UpdateSpan` for journal
segments. A snoop channel enters the application with the arguments `snoop` and the call id; the
engine hands it to its companion, never starts a call for it, and the orphan check leaves it alone.
Snoops and companion media still running when the call ends are cleaned up with it.
`Engine.WithCall` runs a function on a live call inside the loop, for an API that acts on a call.

A companion that is also an `engine.PartyGuard` is asked before anyone else joins an answered call
(a blind or attended transfer, parking, a merge), before the bridge changes. While a stop it asked
for with `StopRecordingLater` is not answered, the engine holds the change back and runs it again
once every answer is in (`Engine.guarded`), up to three times; the loop serves every other call
meanwhile, and the API request or the phone's transfer waits for the result. An API request
whose context ends during the wait gets its error and the change is not carried out. A guard that answers
false refuses the change. An emergency call, a transfer to an emergency number and a join or merge
with an emergency call are never held back or refused. A companion that is an `engine.MoveGuard` is asked the
same way when a call moves to a phone number, before the person who answered there is bridged. A supervisor's barge asks the call it speaks into
with `PartyChange.Quiet`: a refusal is told to the supervisor, not into the call. An application
that changes another call's parties runs the change in `Call.Guarded`, which runs it again once a
stop is answered.

### Listening for fax machines

A call for a number or line with fax detection listens next to its application, not in one
(`engine/faxlisten.go`, [fax.md](fax.md#fax-detection)). `Call.ListenForFax` answers the caller,
sets `FAXOPT(faxdetect)`, starts the journal segment `fax_detect` (a span next to the others) and
returns; the call then goes to its destination as without detection. The engine ends the listening
when a person answers (`stepDone` sees the record answered), when its time is over and when the
call ends. It turns detection off from outside the loop, because Asterisk carries out a command on
a channel only after the playback that runs on it (a menu's greeting), and the loop must not wait
for that.

When Asterisk hears the calling tone, its jump to the `fax` extension sends, in this order,
`ChannelVarset` of `FAXEXTEN`, `ChannelLeftBridge` when the channel was in a bridge,
`PlaybackFinished` (state `failed`) for a playback on it, `StasisEnd`, and `StasisStart` with the
argument `fax-detected`. `dispatch` hands these events of the listening caller to
`Call.faxEvent` before the application sees them, in every state of the call: at `FAXEXTEN` the
call becomes a fax (`turnIntoFax`: every other leg hangs up, ringing ones with cause 26 as
answered elsewhere; companions end; calls that listen in end), the application leaves through
`Call.Enter` of a waiting application, and the `StasisStart` sends the call to the fax box. The
caller's `expectLeave` keeps its `StasisEnd` from making it gone.

A caller answered only for the listening and then refused by the system (busy, no answer,
unavailable, no route, an unknown number) does not hang up at once: `Call.End` hands the call to
`refusalTone`, which hangs up the legs the application left (a phone that answered as the bridge
failed), plays the busy tone, the announcement that nobody is available (`Config.Announcements`,
the prompts `unavailable.person` or `queue.no_agents` and `unavailable.try_later`) or the
congestion tone, and then ends the call with the outcome and cause it was given, no earlier than
the listening. An application that told the caller why the call ends (the goodbye of a meeting's
dial-in) calls `Call.SaidWhy` first, and the call then ends without `refusalTone`.

The same goes for a caller whose channel a voice menu, a call flow or a queue answered
(`Call.AnswerAsService`) and whom nobody took: when `Call.GiveUp` ends such a call (no answer,
busy, unavailable, no route), the caller hears why through `refusalTone` first, because an
answered call that ends in silence tells them nothing (#1484). Nobody else does: a caller nobody
answered still gets their network's tone, an application that told them why itself
(`Call.SaidWhy`) adds nothing, and a call whose caller was up already (a person's own click to
call, a queue callback, a voicemail call-back, a meeting's dial-out) ends as before.

An application that records the caller (voicemail, a call flow's record step, a conference name)
drops what it recorded when the call turns into a fax (`Call.FaxCall` in its `Leave`) with
`Call.DiscardRecording`, which cancels a live recording, removes the stored file (Asterisk ends and
stores a recording itself at the jump to the fax extension) and, for a fax call, removes it once
more after two seconds in case it was stored after the first removal. The stored file is removed
through `Config.Recordings`, the ARI client, since the server's and the call tests' ports wrap it. An application that holds the call for a person (voicemail) implements
`ForAPerson`, so a call the detection takes from it counts as taken from ringing devices.

When the detection took the call from ringing devices (`Call.FaxDiverted`) and the call ends without
a received page, `Call.End` marks the listening segment with the detail `missed`
(`Call.MissedAsFax`, `noteFaxMissed`), and the live call's `FaxDiverted` and `MissedAsFax` tell the
push notifiers to wait for the end and to send a missed call then.

A fax call (`Call.FaxCall`) refuses hold, resume, transfer, join and merge (`Engine.control`),
recording control and listening in with `ErrFaxCall`; `Engine.TakeAsFax` turns an answered call of
two into one, with the other party as the fax machine.

## Adding an application

A new feature (queue, IVR menu, voicemail, parking, conference) is a new type that implements
`engine.Application`:

```go
type Application interface {
	Name() string
	Enter(c *Call)
	Event(c *Call, leg *Leg, ev asterisk.Event)
	Timer(c *Call, name string)
	Leave(c *Call)
}
```

- `Enter` starts it. `Event` gets every event about the call's legs, and about playbacks and
  recordings the call started (`leg` is then their target, or nil for the bridge). `Timer` gets the
  timers set with `c.After(name, d)`. `Leave` stops what the application started; it runs before
  the call moves on or ends.
- The application acts only through the `*Call`: `c.Dial`, `c.Hangup`, `c.Answer`, `c.Connect`,
  `c.Play`, `c.StartRecording`, `c.After`, `c.Cancel`, `c.Background` (work outside the loop, such
  as the store, with its result back in the loop), `c.DialAs` (a number placed as an extension
  dials it), `c.StartSegment` and `c.EndSegment`, `c.LeaveBridge`, and `c.Do` for any other port operation with
  the command timeout.
- An application that rings or pages many devices of many extensions (ring groups, paging,
  intercom) has more in `engine/groups.go`: `c.DialWith` (a dial with channel variables such as
  SIP headers), `c.DeviceInCall`, `c.ExtensionInEmergencyCall`, `c.Join` (a leg into the call's
  bridge, listen-only or not, with the application staying in charge; the bridge it makes has
  proxy media, so the mute holds also with two in it), `c.MarkAnswered`,
  `c.AddSegment`, `c.CloseSegment`, `c.NameCallee` and `c.From` ([ring-groups.md](ring-groups.md)).
- It ends in one of three ways: `c.Enter(next)` hands the call to another application, `c.GiveUp`
  says it could not place the call (the engine asks `Config.Next`, then ends the call), and `c.End`
  ends it.
- Dial codes (`*32`) run through `Config.Features`: a feature registers its handler with
  `Features.Handle`, the codes come from the feature code table ([forwarding.md](forwarding.md)).
- `Call.Forward` counts forwards and refuses loops and chains longer than `MaxForwards`; every
  feature that sends a call on uses it.
- A destination kind maps to an application in `Config.Route`. What follows a give-up (forwarding,
  voicemail after no answer) comes from `Config.Next`.

Parking (`park.go`) and conference rooms (`conference.go`) are applications of the engine itself,
because they move channels between calls and keep bridges of their own; `Config.Parking` and
`Config.Conferences` turn them on ([parking.md](parking.md), [conferences.md](conferences.md)).
Applications that speak take an `engine.Speaker`, which the server makes from the prompt
catalogue. The port reports talk detection as `ChannelTalkingStarted` and
`ChannelTalkingFinished` once `TALK_DETECT(set)` is set on a channel.

A sketch of an announcement that plays a prompt and hangs up, as `engine/next_test.go` has it:

```go
type announce struct{ media string; playback asterisk.PlaybackID }

func (a *announce) Name() string { return "announce" }
func (a *announce) Enter(c *engine.Call) {
	if err := c.Answer(); err != nil {
		c.End(engine.OutcomeFailed, engine.EndedBySystem, asterisk.CauseFailure)
		return
	}
	a.playback, _ = c.Play(c.Caller(), a.media)
}
func (a *announce) Event(c *engine.Call, leg *engine.Leg, ev asterisk.Event) {
	if f, ok := ev.(asterisk.PlaybackFinished); ok && f.Playback.ID == a.playback {
		c.End(engine.OutcomeNoAnswer, engine.EndedBySystem, asterisk.CauseNormal)
	}
}
func (a *announce) Timer(c *engine.Call, name string) {}
func (a *announce) Leave(c *engine.Call)              {}
```

The engine ends the call itself when the caller hangs up and the application did not, so a
forgotten case leaves nothing behind.

Prompts are played through a `prompts.Player`, which picks the language and the prompt set and
speaks numbers, dates and durations; `Player.Announce` is the announcement above, made from
prompts ([prompts.md](prompts.md#playing-prompts)).

## Testing against the fake

`asterisk/fake` is an Asterisk in memory on a manual clock. A test adds phones at endpoints and
scripts them:

```go
clk := clock.NewManual(start)
ast := fake.New(clk, fake.Options{})
bob := ast.AddPhone("dev-b1", asterisk.Party{Name: "Bob", Number: "202"},
	fake.Behaviour{AnswerAfter: 3 * time.Second, HangUpAfter: time.Minute})
```

| Behaviour | Phone |
|---|---|
| zero value | rings until the call ends or the test calls `Answer` |
| `AnswerAfter` | answers after ringing that long |
| `Busy` | refuses every call as busy |
| `BusyInBand` | signals busy in-band: a final `Dial` with `BUSY`, and the channel stays until hung up |
| `Unqualified` | is registered and can be dialled, but its endpoint reports offline, as before the first OPTIONS answer |
| `Unreachable` | never responds; the dial fails after `UnreachableAfter` (32 s by default) |
| `HangUpAfter` | hangs up that long after the call is up |
| `DTMF`, `DTMFAfter` | sends digits after the call is up |
| `RespondAfter` | waits that long before it rings or says busy |

A phone can also act by hand: `Dial(number)`, `Answer()`, `HangUp()` (declines a ringing call),
`SendDTMF`, `Hold` and `Resume` (the phone stops and starts its audio), `SetOnline(false)`, `Transfer(number)`, `AttendedTransfer()` and `ReferReplacing(Replaces)` (REFER with Replaces that names a number in Refer-To, a dialog Asterisk does not know, another phone's call or a call that still rings; the events
Asterisk sends for a phone's REFER: `ChannelTransfer` when the engine set the `ari-only` handling,
Local channels after `LetAsteriskTransfer`), and `LeaveApplication()` (the channel leaves Stasis by
itself, as when Asterisk moves it into a bridge outside the application). `RequestHangup(id, cause)`
hangs a channel up from outside the application, as Asterisk's console or its dial limit does, and
`Replace()` plays another client taking the application over.

The fake delivers events the way Asterisk's subscriptions do: nothing about a dialplan channel
after its `StasisEnd` unless the application is subscribed to `endpoint:PJSIP`, which
`fake.Options{NoEndpointSubscription: true}` turns off. `Stall(op, n)` makes the next `n`
operations named `op` ("originate", "hang up channel", ...) hang like a request Asterisk does
not answer, until their context ends. A test asserts on the phone (`Ringing`, `Calls`, `Hears`,
`TalksTo`, `ShownCaller`, `ConnectedLine`, `TransferStates`, `ReceivedDTMF`), on the operations the engine called (`Actions`, `Did`,
`Count`) and on what is left (`Leftovers`). `Disconnect` and `Reconnect` drop the connection.

`Redirect` answers a call that was not answered yet with SIP 302 (`Phone.RedirectedTo`) and
`ExternalMedia` gives an outside program its channel (`ExternalHears`). `TestRealRedirectIsWhatTheFakeDoes`
(tag `asterisk`, package `asterisk/ari`) plays the same redirects on the real Asterisk and on the fake.

For fax, the fake plays the dialplan itself: `InDialplan` says where a channel the engine sent out
of the application went, `SetDialplanVars` and `ReturnToApp` play the fax helpers, and
`FaxTone(channel)` plays a fax machine's calling tone. With detection on it sends the events of
Asterisk 24's jump to the `fax` extension in their order (`FAXEXTEN`, leaving the bridge, the end
of a playback, `StasisEnd`, `StasisStart` with `fax-detected`), in whatever state the call is.

The engine's own tests use a harness (`engine/harness_test.go`, inside the package) that runs the
engine on the fake:

```go
func TestCalleeHangingUpEndsTheCall(t *testing.T) {
	h := newHarness(t)
	alice := h.user("alice", "201", "Alice")
	bob := h.user("bob", "202", "Bob")
	a1 := h.device(alice, "a1", fake.Behaviour{})
	b1 := h.device(bob, "b1", fake.Behaviour{AnswerAfter: time.Second, HangUpAfter: 10 * time.Second})
	a1.Dial("202")
	h.advance(11 * time.Second)
	if a1.Calls() != 0 {
		t.Fatal("caller still has the call")
	}
	if rec := h.call("c1"); rec.EndedBy != EndedByCallee {
		t.Errorf("ended by %s", rec.EndedBy)
	}
	h.assertClean()
}
```

- `h.settle()` returns when the engine has handled everything that happened (`Engine.Sync`).
- `h.advance(d)` moves the clock one timer at a time and settles after each, so timers fire in the
  order they would in real time. A whole call takes milliseconds.
- `h.assertClean()` checks that nothing is left: no channel, bridge, playback or recording in the
  fake, and no call, leg, bridge, media or timer in the engine. The harness also checks that no
  goroutine is left when the test ends.
- Call ids are `c1`, `c2`, ... in the order calls start; leg channels are `<call>-<n>`.

Check that each new test fails when the behaviour it covers is broken, then restore the code.

## Integration tests

`asterisk/ari/integration_test.go` runs against a real Asterisk behind the build tag `asterisk`.
Without settings it starts NeoPBX's Asterisk image in the sandbox (see
[call-tests.md](call-tests.md)); with `NEOPBX_TEST_ARI_URL` it runs against an Asterisk of your own:

```sh
go test -tags asterisk ./asterisk/ari/
NEOPBX_TEST_ARI_URL=http://127.0.0.1:8088/ari \
NEOPBX_TEST_ARI_USER=neopbx NEOPBX_TEST_ARI_PASSWORD=example-secret \
go test -tags asterisk ./asterisk/ari/
```

They need only an ARI user, no dialplan and no phones: they use external media channels, which
enter the application without SIP, to check the wire format, the order of events, bridges, playback
and hang-up causes. Calls between phones through the engine are the call tests in
`neopbx-server/calls` ([call-tests.md](call-tests.md)); CI runs both in the job "calls through
Asterisk".
