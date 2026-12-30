# Hold, transfers and calls of three

This page describes how NeoPBX holds calls, hands them on (blind and attended transfers), joins two
calls into a call of three, and lets a device have several calls at once. It covers desk phones,
the web caller and the API alike: a phone's SIP REFER and the API's routes end in the same code of
the call engine.

The code:

| Package | What it is |
|---|---|
| `neopbx-server/engine` | `hold.go`, `transfer.go`, `consult.go`, `add.go`, `callcontrol.go`, `features.go`: hold, transfers, the transfer code, join, merge and adding a person |
| `neopbx-server/calling` | `features.go`: the call handling settings, the engine's `FeatureSource`, the `MusicPart` |
| `neopbx-server/console/routes/calling` | `control.go`: the API |
| `neopbx-server/asterisk`, `asterisk/ari` | `ChannelTransfer`, `TransferProgress` |

## Hold

A call is held in one of two ways.

- **From the phone.** The phone sends a re-INVITE with `sendonly` or `inactive`. Asterisk reports
  `ChannelHold` and its mixing bridge plays music on hold to the other party by itself, in the class
  the holding device's endpoint suggests (`moh_suggest`). The engine journals it.
- **Through the API** (`POST /api/calls/{id}/hold`). The engine takes the holding party's channel out
  of the call's bridge, so that device hears nothing, and plays music on hold into the bridge in the
  class of the call handling settings. `POST /api/calls/{id}/resume` puts the channel back. Only the
  party that held may resume; another party gets `call_held_by_other`. A hold the phone started is
  the phone's to end: resuming it through the API answers `call_held_by_phone`.

Either way the journal closes the talk segment with the result `held`, opens a `hold` segment for
the holding party and, on resume, a new `talk` segment. The live call list says `on_hold` and
`held_by`. In a call of three, hold through the API takes the holding party out of the bridge:
the other two go on talking to each other without music, and resume brings the party back. If one of
the two leaves meanwhile, the call is a held call of two and the one left hears the music.

## Several calls on one device

A device can have any number of calls. A second call to a device that is in a call rings it like the
first (call waiting); the phone holds one call and answers the other, and switches between them
with hold and resume. Each call is its own call in the journal.

## Blind transfer

A blind transfer hands the other party to a number. It comes from a phone (REFER with a Refer-To
number) or from the API (`POST /api/calls/{id}/transfer` with `number`).

1. The number is resolved like a number the transferring extension dials, with its rights: barring,
   block lists, refused ranges, outbound rules and the caller ID it presents. An internal number goes
   to its destination through the registry (calling.md), an outside number out through a trunk, an
   emergency number to the emergency route. A number that leads nowhere, or the transferring
   extension itself, refuses the transfer: the phone is told so (NOTIFY with 603) and keeps its call,
   the API answers `transfer_refused`. A call the other party holds through the API is refused
   the same way, with `call_held_by_other`, until that party resumes it. A Refer-To URI of another
   domain counts by its number: the host is not looked at, as for a call (calling.md, "Numbers in
   SIP URIs").
2. The transferring leg is hung up with the result `transferred`, and the talk segment closes with the
   same word. The phone is told the transfer worked (NOTIFY with 200).
3. The other party stays in the call's bridge and hears music on hold while the target rings, in
   place of the ringing tone. The target's devices show the waiting party's name and number. A
   target that talks to the caller instead (a voice menu, voicemail, a call flow, a conference, a
   page, a queue) stops the music first, so the caller hears it alone. The same holds for a parked
   call that comes back.
4. When the target answers, the two talk. Both phones are told who they talk to now (connected line,
   see below). The call keeps its first answer time and who answered first; the new talk segment
   names the target.
5. When the target does not answer within the transfer ring time, is busy or cannot be reached, the
   transferring extension rings again with the waiting party's caller ID (ring back), if the settings
   say so. When it does not answer either, or ring back is off, the call ends. Its outcome stays
   `answered`; the segments say what happened.

`engine.Config.Next` comes before the ring back: when a later part plugs in forwarding or voicemail
after no answer, a transfer to an extension with voicemail ends there (the seam for "transfer to
voicemail").

## Attended transfer

An attended transfer joins the other parties of two calls of the same extension. It comes from a
phone (REFER with Replaces naming its other call) or from the API (`POST /api/calls/{id}/transfer`
with `call_id`, "connect these two calls").

- The other party of the second call moves into the first call's bridge, the extension's two legs are
  hung up with the result `transferred`, and the second call ends with the outcome `answered`. Its
  record keeps the moved leg with the result `transferred`; the first call's record has it again
  with the role `transfer`.
- Both phones are told who they talk to now. Music for a hold the extension's phone started stops.
- From a phone, the call its Replaces names (the extension's second leg) is hung up 2 seconds after
  the engine told the phone the transfer was taken, not at once, unless the phone ends it first.
  Asterisk sends the phone the NOTIFYs about the transfer on its own schedule, and phones end that
  call themselves after the final one; hanging it up while they were still going out sometimes left
  the phone's other call without answers (#1270). The record shows the leg with the result
  `transferred` from the moment of the transfer.
- When the second call still rings (the extension transfers before the target answers), the ringing
  call ends and the first call is transferred blind to the number it rang. Everything that can refuse
  that transfer is checked before the ringing call ends, so a refused transfer leaves both calls:
  the extension's rights, and the call limits (security.md), for which the ringing call does not
  count as one of the extension's outside calls since it ends for the transfer.
- Both calls must be the same extension's, and the first must be an answered call of two; otherwise
  the API answers `calls_not_joinable`, `call_party_not_found` or `call_has_three_parties`, and the
  phone is told the transfer did not happen.
- A phone's Replaces decides which call is joined. Most phones (desk phones, baresip, Linphone) also
  put the target's number in Refer-To, in any form, or a URI of another domain; Asterisk passes on
  only its user part, and the engine does not use it for an attended transfer. A Replaces that names
  a dialog Asterisk does not know, or a call of another extension or company, refuses the transfer.
  It never becomes a blind transfer to the number in Refer-To.

## Attended transfer with a key code

With **Transfer code** set (`transfer_code`, off at first), a person hands a call on with the phone's number
keys alone, without its transfer key (`engine/consult.go`, #3269):

1. During an answered call that came in to their extension they press the code, such as `#`. The caller
   waits with music, and the person hears a dial tone.
2. They dial a number. It is whole after 3 seconds without a key, or with `#` at its end. It is resolved
   with the extension's rights, block lists and call limits, as for a blind transfer.
3. The colleague answers and sees the person who asks. The two talk, and the caller hears nothing of it.
4. The person hangs up: the caller and the colleague talk, and both phones show who they talk to.

| What happens | What follows |
|---|---|
| The person hangs up while it still rings | The call goes to the number as a blind transfer, with its ring time and ring back |
| `*` at any time | The caller is back; a colleague who answered is hung up |
| Nobody answers within the transfer ring time, or the colleague hangs up | The caller is back |
| Busy, declined, not reachable, a number that leads nowhere or is not allowed | An error tone for 1.5 seconds, then the caller is back |
| An emergency number, with a prefix or without | The error tone with the last digit: nothing is dialled, and the caller is back. It is called on its own, as when adding a person |
| No key for 10 seconds after the code | The caller is back |
| The caller hangs up | Everybody else hears the busy tone for 1.5 seconds, and the call ends |
| The person hangs up before anybody rings | The extension rings again, as after a blind transfer nobody took, or the call ends when ring back is off |
| The server restarts | The caller is back; the colleague or the ringing ends |
| Asterisk does not answer as the caller comes back | The engine asks where the caller is and tries again every second. After 15 tries the call ends, so nobody stays with the music |

**A queue, a ring group, a menu, a mailbox or a room** rings nobody for a talk. The person hears the ringing
tone; hanging up hands the call on, `*` brings the caller back.

**Where the code works.** Only for the extension that was called, in a call of two. It does nothing in a call
the extension started, so `#` still reaches the menu of a hotline, in an emergency call or one that may be
the emergency service calling back, on a help line, in a call of three, in a call with a door station, while
the call is on hold or a person is being added. An outside caller, and a mobile a call was forwarded to, have no code.

**The other keys.** Asterisk keeps the keys of a called extension out of the bridge while a code is set, so
nobody hears the code, and the engine sends every key that is not part of it on to the other side. A code of
one key acts at once. With a longer one the first keys wait for the rest for 1.5 seconds and then go on, in
their order. Without a code no key is taken out of a call. The setting counts for calls answered after it was
saved.

**How phones send keys.** The code works with keys as events (RFC 4733, the default) and by SIP INFO, and with
tones in the sound when the device is set to that. A phone that sends tones in the sound while its device is
not set to them does not reach the server's menus either.

**Recording.** A recording takes each party's own channel. It holds silence from the code until the caller is
back or connected, so nothing of the question to the colleague is in the file, and the time line stays.

**Meanwhile nothing else changes the call.** Hold, resume, transfer, park, merge, adding a person, keys
through the API, and taking the call as a fax answer `party_being_added`; the phone's own transfer key, on
either side, is told that the transfer did not happen. Moving the call to another device answers
`call_on_hold`, and `call_not_movable` for the caller; opening a door `call_on_hold`. Whoever listens in on the call hears no more of it from the code on, and
nobody can listen in until the caller is back.

**Going back to an older version.** A server from before this does not take over a call while the person talks to
the colleague: it ends. In a call it does take over, a phone whose keys the newer server kept out of the bridge
sends none for the rest of the call. So go back when nobody is calling, or remove the code and wait until the
calls that are up are over.

## Calls of three

`POST /api/calls/{id}/merge` with `call_id` joins two calls of an extension into one call of three:
the other party of the second call moves into the first call's bridge and the second call ends with
its legs' result `merged`. The three talk in the first call; its segment is `conference`. When a
party leaves, the other two go on (a `talk` segment again); when one is left, the call ends. When
the extension that merged leaves, the other two stay connected only as a transfer of theirs would
leave them: the call's companions are asked as for any change of parties (a recording that has no
consent for the two refuses it), and a refusal ends the call for both, the `conference` segment
closed with `transfer_refused`. The extension's phone still holds the first call when it held it
before; it hears the others once it resumes.

### Adding a person directly

`POST /api/calls/{id}/add` with `number` adds a third person without a second call first.

1. The number is resolved like one the extension dials, with its rights, call limits and caller ID.
   A person of the phone system or an outside number can be added. A menu, a queue, a ring group, a
   mailbox or someone who is in the call already is refused with `number_not_addable`, and an
   emergency number with `emergency_not_addable`: it is called on its own, with everything the engine
   does for such a call, and merged afterwards. Nobody is added to an emergency call.
2. The person's devices ring, for the transfer ring time of the settings, or the outside number is
   dialled through the trunks of the outbound rule. The two go on talking. The phone that rings
   shows the person who adds. The devices ring by the person's status: do not disturb, a status that
   rings nothing, or no device online answers `person_not_reachable` at once. Forwarding rules, the
   mobile that rings along and voicemail take no part, since they would join the call themselves.
   A sleeping phone app is woken as for any call. On a call that may be the emergency service calling
   back the devices ring and the app is woken whatever the status says
   ([forwarding.md](forwarding.md#a-call-back-after-an-emergency-call)); when nobody answers, the two
   keep their call, and no rule of the person follows.
3. The first device to answer joins the bridge and the three talk, as after a merge: a hold ends, the
   talk segment closes with `merged` and a `conference` segment opens. A recording ends before the
   third person hears anything, by the same rules as for a merge.
4. When nobody answers, or the person is busy or declines, the two keep their call and the live call
   says why (`adding`, [live-events.md](live-events.md)). `POST /api/calls/{id}/add/cancel` stops the
   ringing. So does a transfer, a merge or the end of the call.

An outside number counts against the extension's calls at once and minutes next to an outside party
the call has already, and brings its longest duration. The call log names it next to the number the
call was made to (`also_called`), and a search by either number finds the call.

A call to which someone adds a help line (decision P86) stays what it was until the help line answers
and joins: when it does not, the call keeps its number, its recording and its place in the log. The
help line's own number is shown and stored nowhere, also while it rings.

A phone that starts a call of three by itself mixes the two calls on the phone. NeoPBX sees two
calls, each taken off hold, and needs nothing more.

## What the far phones show

After a transfer or a join, the engine sets the connected line of every device leg
(`CONNECTEDLINE(all)`), and Asterisk sends it to the phone in a re-INVITE with
P-Asserted-Identity: device endpoints are written with `send_pai = yes` (asterisk-config.md). A
transfer target sees the waiting party as the caller.

A provider is told nothing (#2950). Its endpoint has `send_connected_line = no`, so a change here
sends no message, and `NPBX_NUMBER_KEPT`, so an INVITE, UPDATE or answer the call sends for
another reason repeats the P-Asserted-Identity of its first INVITE (Asterisk build level 9,
`docker/asterisk/hidden-caller.patch`). A refresh by the session timer has no such header, only the
From of the first INVITE. The provider reads the caller ID the call went out with until
the call ends, never an extension's number or name, also after a transfer and on an emergency call. On
a call that came in on the line, no message names anybody here. A bridge goes on telling the other
server who is there, because the phones over there show it.

Asterisk updates the connected line by itself whenever a bridge of two changes, from the other
channel's caller ID. A channel the engine dialled carries the identity it showed to that phone,
which is the other side's, so the engine sets each answering party's caller ID to its own
(`CALLERID(all)`) before it joins the bridge. Without that the caller's phone would show its own
number once the call is answered, in every call and not only after transfers.

## How a phone's REFER reaches the engine

Asterisk 24 carries out a phone's transfer itself unless the channel's transfer handling says
otherwise. The engine sets `PJSIP_TRANSFER_HANDLING()=ari-only` on every leg: on a device's or a
trunk's channel when it enters the application, and on every channel it originates. A REFER then
reaches the application as `ChannelTransfer` (the number, or the channel of the dialog Replaces
names, with the channels bridged to both), Asterisk answers the REFER with 202 and waits; the
engine reports with `POST /channels/{id}/transfer_progress` (`channel_answered` or
`channel_declined`), which Asterisk passes on to the phone in a NOTIFY, and Asterisk repeats the
event with that state (the engine ignores the repeat). No dialplan is involved.

A transfer from a trunk's channel is declined: only an extension hands a call on. Asterisk refuses it
itself (603), because every trunk's endpoint is written with `allow_transfer = no`, so this holds with
the server down too. A provider can also ask for a call on a new connection (INVITE with Replaces).
Asterisk (build level 8, `docker/asterisk/refuse-replaces.patch`) refuses that with 403 by the same
setting, before the request gets a channel: the call goes on over the connection it has, and nobody
on it hears of the request, so a caller who withholds their number stays anonymous and any other
caller goes on showing (#2940).

A channel without the transfer handling (when the
engine could not set it) falls back to Asterisk's own transfer, which brings Local channels into
the call; the engine cannot follow that and ends the call with `transfer_unsupported` (engine.md).

## Settings

`GET` and `PATCH /api/calling/call-handling` (permission server.config):

| Member | Default | What it does |
|---|---|---|
| `music_on_hold_class` | `default` | The class a party held through the API hears, and a party that waits for a transfer target. Devices suggest it for holds from the phone, when Asterisk's configuration has the class. 1 to 40 lowercase letters, digits, dashes or underscores, and a class that exists (`music_class_not_found` otherwise). |
| `transfer_ring_seconds` | 20 | How long the target of a blind transfer to an extension rings, and a person added to a call; 0 for the target's own ring time. At most 300. |
| `transfer_ring_back` | true | Ring the transferring extension again when the target does not take the call. |
| `transfer_code` | empty | The keys that begin an [attended transfer during a call](#attended-transfer-with-a-key-code): 1 to 4 keys, the first `*` or `#` (`transfer_code_invalid`). Empty is off. It and the recording's codes must not begin with each other (`transfer_code_taken`, also when the recording's codes change). |
| `dial_by_name_per_day` | 30 | How many names an outside caller looks for in 24 hours in the menus that dial by name ([ivr.md](ivr.md#dial-by-name)); 0 for no limit. At most 1000. |

The console has them under Settings > Calling, the last one under **More calling settings**; the command line has
`neopbx calls handling` and `neopbx calls update-handling`.

## The API

| Route | What it does |
|---|---|
| `POST /api/calls/{id}/hold`, `/resume` | Hold and resume for an extension's party |
| `POST /api/calls/{id}/transfer` | `number`: blind transfer; `call_id`: attended transfer |
| `POST /api/calls/{id}/merge` | `call_id`: a call of three |
| `POST /api/calls/{id}/add`, `/add/cancel` | `number`: rings a third person, and stops it |
| `GET`, `PATCH /api/calling/call-handling` | The settings above |

Each control route takes `extension_id`, the extension whose part of the call acts: one's own when
left out. A person controls the calls of their own extension without a permission; acting for
another extension needs `call.control` in its department and in the department of the call (of both
calls for a merge or an attended transfer). An emergency call belongs to the people on it: hold,
resume, transfer, merge, park, DTMF and the recording for someone else answer `call_is_emergency`,
and ending it answers `emergency_call_not_yours`, whatever permissions they hold. On a call to a help
line nobody acts for someone else either, except to end it (`not_possible_for_this_call`): a transfer,
a merge or an added person would put someone else on the line. Whoever acts for a colleague puts
themselves on the colleague's call only with the right to listen in on it (`call.listen` in the
colleague's department, or as a supervisor of the queue the call came through): adding their own
extension, their mobile or their direct number, or merging the call with one they are on, answers 403 without it.
The live board's
`control_extension_ids` names the extensions a person may act for on each call. A call the person
cannot see (not their own, no `call.view` in its department) answers 404. Every change writes an audit entry:
`call.held`, `call.resumed`, `call.transferred`, `call.joined`, `call.merged`,
`call.party_added`, `call.party_add_cancelled`, `calling.call_handling_updated`, `call.declined`. The
command line has `neopbx calls hold`, `resume`, `transfer`, `merge`, `add` and `cancel-add`. On
Supervisor > Live every answered call has Hold, Transfer and, under More, Add person and Merge; the
Transfer sheet also connects two calls of one person. The live call list (`GET /api/calls/live`) names the parties that talk now (`parties`) and
whether the call is held. A call is someone's own, in every view and on every channel (the live
list, the control routes and DTMF, the presence board, the switchboard, the status's "on a call",
the console socket, API tokens), while they are on it or it rings for them (decision P144). The
person a call rings for and who is not on it yet may decline it: `POST /api/calls/{id}/hangup`
stops their phones and the call goes on, as when they let it ring out (audit `call.declined`).
Hold and resume answer 409 `call_not_answered` for them until they answer. The caller who stays on the line keeps
it, with its controls, while the new extension rings, while it rings back to the person who
transferred, and inside a queue or a call flow. Whoever hands a call on loses it everywhere: their
console gets `call.ended` with the call as they last saw it, and nothing after that. It stays in
their call log. `call.view` in the call's department still shows it to everyone who holds it.

## Tests

```sh
cd neopbx-server
go test -run 'Hold|Transfer|Join|Merge|Add|HandsTheCallOn' ./engine/
go test -run 'TestCallControl|TestCallHandlingSettings' ./console/
go test -run 'TestCallHandlingReachesTheEngine|TestMusicPartSetsTheDevicesClass' ./calling/
go test -run TestChannelTransferIsDecoded ./asterisk/ari/
go test -tags calls -run 'Transfer|Hold|Merge|Added|CallWaiting' ./calls/
```

The engine's rules are unit tests against the fake Asterisk (`engine/transfer_test.go`); the fake's
phones send `ChannelTransfer` when their channel has the `ari-only` handling. The call tests
(`calls/transfer_test.go`) run the same through the real Asterisk with phones of the farm and check
the audio by frequency: a blind transfer by a phone with the connected line, ring back, an attended
transfer by a phone, call waiting and switching, hold through the API, a call of three, and an
inbound call transferred to an outside number of the carrier simulator.
