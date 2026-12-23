# Conference rooms

A conference room is an internal number people dial to talk together: from desk phones, the web
caller, or from outside through a DID. Rooms can ask for a PIN, have moderators who mute, lock,
remove and call people in, play tones or names when people join and leave, open only at set times,
call people when they open, and be recorded. This page describes how rooms work and how they plug into the call engine. Video meetings
are a later part.

The code:

| Package | What it is |
|---|---|
| `neopbx-server/engine` (`conference.go`) | Rooms in the call engine: the room's bridge, PINs, roles, keys, talk detection, the moderator's actions |
| `neopbx-server/engine` (`conference_call.go`) | Calling extensions and outside numbers into a room |
| `neopbx-server/engine` (`conference_companion.go`), `recording` (`room.go`, `roomrules.go`) | Recording a room: what runs beside it, the rules, the recorder |
| `neopbx-server/conferences` | The rooms in the store, the PINs as keyed hashes, the engine's source, the directory, the call list and its schedule (`callout.go`) |
| `neopbx-server/pinhash` | The stored form of PINs people dial |
| `neopbx-server/console/routes/callfeatures` (`conferences.go`) | The API |
| `web-ui/src/routes/(console)/admin/devices/conferences` | The console pages |

## Rooms

A room is an internal number of the number space (kind `conference_room`) and a destination kind:
DIDs, inbound rules, menus and forwarding may send calls to it. It belongs to a department.

| Member | Default | What it does |
|---|---|---|
| `participant_pin`, `moderator_pin` | none | 4 to 12 digits, never one digit repeated or a run. The moderator PIN makes a caller a moderator; with only a moderator PIN, participants press # alone |
| `moderator_extension_ids` | none | Extensions that are moderators without a PIN; their people also control the room in the console |
| `max_participants` | 50 | 2 to 200 |
| `wait_for_moderator` | off | Participants hear music until a moderator is in the room |
| `end_with_moderator` | off | The conference ends when the last moderator leaves |
| `mute_on_join` | off | Participants join muted and cannot unmute with a key |
| `announce` | `tones` | `tones` (a rising tone for a join, a falling one for a leave), `names` (each caller records their name, the room speaks it) or `none` |
| `music_when_alone` | on | A person alone in the room hears music on hold |
| `dtmf_passthrough` | off | Keys pass on to the others (for a menu behind the conference), to nobody while a door station is in the room; off, the keys control the room |
| `opens_at`, `closes_at` | none | A scheduled conference: outside these times callers hear `conference.not_open` |
| `call_list` | empty | Who the room calls when it opens, at most 50: extensions, or numbers with a name; needs `opens_at` |

Two settings hold for all rooms (`GET`, `PATCH /api/conference-rooms/settings`, **Limits** on the rooms
page): `max_participants` (200), the most people in any room whatever its own size says, and
`max_scheduled_calls_per_day` (100), how many people schedules may call in 24 hours, per company in
multi-company mode. A room that was larger before the limit was lowered keeps its size, but the
engine lets no more people in than the limit.

The PINs are stored as HMAC-SHA256 of the PIN and the room under a key made from the server secret
(package `pinhash`), so the database alone does not give them away, and checking one while a caller
waits takes microseconds. They are never answered, logged, audited or written into the journal;
the API answers `has_participant_pin` and `has_moderator_pin`.

## A call to a room

Each caller is a call of its own whose application is the room:

1. The engine answers. A room outside its times, a locked or a full room says so and hangs up. A
   locked room still takes whom a moderator calls in.
2. A caller whose extension is a moderator extension is a moderator. A room without PINs takes
   everyone else as a participant. Otherwise the caller hears `conference.enter_pin` and dials the
   PIN and #; after 15 seconds without a key the digits so far count. Three wrong PINs end the call
   (`conference_refused`). Ten wrong PINs from one caller within 15 minutes refuse that caller in
   the room without asking until the window has passed. A caller from outside chooses the number
   it sends, so the room also counts the wrong PINs of all callers together: twenty within 15
   minutes hold the room's PIN prompt for everyone until the window has passed, and the audit log
   gets `conference.pin_locked` with the count. Moderators the room knows by their extension still
   get in.
3. In a room that announces names the caller says their name after the tone (at most 3 seconds,
   # ends it). The recordings are files `neopbx-conference/<room>-<nn>` in Asterisk's recording
   folder, a hundred per room, used in turn.
4. The caller's channel moves into the room's mixing bridge, which the first caller opens and the
   last one's leaving destroys. The caller hears that they joined and how many others are there,
   the room plays the join tone or the name. Talk detection (`TALK_DETECT`) is set on the channel.
5. The call is answered (its record's answer time is the join) and gets the segment
   `conference_room`, closed with `left` when the caller leaves.

### Keys

With `dtmf_passthrough` off:

| Key | Who | What |
|---|---|---|
| 1 | everyone | Mute or unmute yourself (not after a moderator muted you) |
| 2 | moderators | Lock or unlock the room |
| 3 | moderators | Mute every participant |
| 4 | moderators | Unmute every participant |

Muting stops a channel's audio into the bridge (`Mute` with direction in), so the others no longer
hear that person and the person still hears them.

### Moderators in the console and the API

`GET /api/me/conference-rooms` lists the rooms the signed-in person's extension moderates, for the
apps: number, name, opening times, how many people are in and whether it is locked. It needs no
permission, says nothing about PINs, and in multi-company mode holds only rooms of the person's own
company.

`/api/conference-rooms/{id}/participants` answers who is in the room, their role, whether they are
muted and whether they speak now, and `can_moderate`. People with conference.moderate in the
room's department, and the people of its moderator extensions, mute and unmute one person or every
participant, remove a person, lock and unlock the room, end the conference for everyone (each hears
`conference.ended`), record it ([below](#recording-a-room)) and call people into the room.

## Calling people in

`POST /api/conference-rooms/{id}/participants` calls an extension or a number:

- **An extension's** devices ring with the room's name and number, and the first to answer joins
  without a PIN, as a participant or a moderator.
- **A number** goes out as a call of the person who asks, who needs an extension of their own. The
  extension's outbound rules, refused ranges and allowed countries decide, the call shows its caller
  ID, counts toward its call limits and minutes, and ends at its longest duration. The call log lists
  it as that person's call. Whoever answers hears `conference.called_in` and presses 1 to join, so a
  mailbox that takes the call never talks to the room; after three prompts without a key it is hung up.

Nobody is called while the room is not open (`conference_not_open`).

An emergency number and a help line are never called into a room, whatever country the person's
phones stand in and also behind an outside line, and nothing keeps the number of a help line. It is
checked when a list is saved, when the room opens and when the call is placed. Neither can a call to
the emergency service or a help line be transferred into a room: the call stays as it is. One that
reaches a room by a detour, such as a call flow, stops the room's recording before it comes in.

The live answer lists the people who were called and are not in the room (`calling`) with the state
of their call: `ringing`, `no_answer`, `busy`, `declined`, `unavailable`, or `left` for one who was in
the room and hung up. They show for ten minutes, or until the conference ends. The page offers **Call again** and, while they
ring, **Stop calling** (`DELETE .../participants/{call_id}`). People who ring count toward the room's
size. Nobody is called twice at once, and ending the conference stops every call that still rings.

### A list at the opening time

A room with `opens_at` and a `call_list` calls everyone on it when it opens, once per opening time;
a new opening time calls them again. The calls are those of the person who last changed the list or
the opening time (`call_out_extension_id`): the numbers go out with their extension's rights, caller
ID and limits, as above. A change of anything else leaves them responsible.

Before anyone is called, the job (`conferences.CallOut`, every five seconds while Asterisk is
connected) checks in one transaction that the person still holds conference.edit in the room's
department with an active account and, for numbers, that the extension is still theirs and switched
on, and in multi-company mode that it is an extension of the room's company. Otherwise nobody is
called, the audit log gets `conference.call_out_refused` with the reason (`permission`, `account`,
`extension`, or `too_late` more than ten minutes after the opening time, after the server was down),
and the room's page says it (`call_out_problem`, also `limit` when the limit per day left someone
out) until the next opening time. The same transaction marks the opening as handled and counts the calls
against the limit per day, so a restart calls nobody twice. `conference.called_out` names who was
called. Someone the engine could not call shows on the page as `refused` (the rules do not allow the
number) or `limited` (a call limit, or the room is full). With the default call limits an extension
has three outside calls at once, so a longer list of numbers needs a higher limit for that extension.

## Recording a room

A room is recorded only by a recording rule of its own (`applies_to: conference_room`, Settings ›
Recording and speech, or `POST /api/recording-rules`): `always` while two people or more talk in it,
`on_demand` when a moderator starts it, or `never`. The rules of extensions, queues, lines,
departments and the server record calls, not rooms; what they ask for before they record holds in
the room all the same (`recording.DecideRoom`):

- The strictest announcement of the room's rule and of the rules of the people in it plays.
- Someone whose rule protects them, who has to agree first, or who said no to recording in a call
  flow keeps the room from being recorded while they are in it.

Nobody is recorded before they heard the announcement. The room hears it before a recording starts;
whoever comes later hears it before they enter, while the room does not hear them yet. With
`notice_key` anybody can object with the key: the recording stops, and nothing is recorded while
they are in the room. Someone who keeps the room from being recorded comes in only once Asterisk
stopped the recording; when it cannot be stopped they hear `recording.not_stopped` and do not come
in (decision P138). The recording also stops when its rule is changed so that it no longer applies,
switched off or deleted, and when fewer than two people are left or a room that waits for its
moderator plays music. A rule that begins to ask for a notice makes the room hear it first. Someone
who waits at the door is judged again when their announcement ends: when the room needs a stricter one
by then, they hear that too. Someone whose phone had the room on hold for a part of the announcement
has not heard it: when they come back, the recording stops, the room hears the announcement again, and
the recording goes on in a new file; at the door it plays to them again (#2721). The same happens
when the server restarted or lost its connection to Asterisk meanwhile, as nobody saw whether they came back.
What was recorded in such a gap is cut from the file, the others' words too: while someone who missed the
announcement has the room on hold, the recorder checks every two seconds that they still do and keeps that
moment, and the file ends there, also when everybody left before the server was back (#2760). Asterisk has the
moment in the recording's variable (`NPBX_RECSPAN_<recording id>`), before whoever missed it is in the room, and
the row a moment later (`limit_ms`), so it holds when the database takes nothing until the server stops (#2896).
When neither takes it, the recording ends. When the server and Asterisk stop together, as in a power cut, the
file ends at the last moment the row was surely up to date: while a room is recorded the server writes one every
few seconds. So up to about four seconds from before the gap go as well, more while the server
is behind with its events. When no moment was kept, nothing of that file stays. Each cut is in the audit log
(`recording.cut`, with the length kept), and the recording says it itself: `cut` has the reason
(`notice_missed`), where the file ends (`from`) and until when the room was recorded and cut (`to`, null when
the server did not see the end). The room's page shows the last cut of the conference. The file is cut before
anything archives, sends or transcribes it.

When the same person comes back a second time without having heard the announcement, the recording goes on without
them, at once and without another announcement, for the rest of the conference or until a moderator records again after
recording ended (below, #2895). The others go on hearing them. What Asterisk records then is a second bridge that
nobody hears: it holds a listening channel for each person who is recorded (`engine.LiveRoom.RecordPeople`). The room's
page names who is left out (`left_out` in the live state), they hear so themselves (`recording.left_out`, below), the recording says that somebody is (`cut` with the reason
`left_out`, its `from` the start of the file; one that ends early for another reason has `left_out` beside it), their
call names no recording, and the audit log names who it was (`recording.left_out`). A person is their extension or
their number, so hanging up and dialling in again starts no new count; callers without a number count as one person,
and are left out together. Somebody who calls from a second number counts as a new person. After a restart such a
recording begins anew once the others heard the announcement again.

Whoever is left out hears that the conference is recorded without them (#2931): once as it happens, and once each time
they come back into the room in a new call while it is recorded. It plays on their phone alone. The others do not hear
it, it is not in the recording, and nothing waits for it. While it plays, for about two seconds, they and the room do
not hear each other, as with every prompt to one person. Whoever has the room on hold hears it when they are back. A hold
or a restart of the server does not repeat it.

When people came back so six times in a conference, whoever they were, the recording ends for the rest of it: the room
hears `recording.stopped`, the room's page says why (`halted`), and so does the last recording (`cut` with the reason
`halted`). A moderator can allow recording again (`start`), also where a rule records the room and nobody may stop that
(#2795). Everybody then hears the announcement from the start before anything is recorded, whoever hears an older one
at the door hears it again, and the recording is a new one. Until the conference ends, nobody is recorded any more
without a notice, also where the rules ask for none. Whoever was left out is recorded again too, once they heard it.
The six turns start anew, each person's own count does not: who misses it once more is left out at once. The audit log
names who it was (`recording.halted`). This also ends a recording the room's rule starts by itself and lets nobody
stop. The counts hold across a restart and end when the last person leaves. A key somebody presses during the
announcement, such as 1 to mute themselves, works at once, but its spoken answer waits until the announcement is over,
so they hear all of it. An announcement that may have ended while the connection to Asterisk was lost plays again. The
server knows of a hold only when the phone tells it (a hold in SIP); one that plays music of its own into the call
instead counts as somebody who hears the room. When a person in the room moves their call to their mobile, the
recording stops before that phone can be heard and goes on after a new announcement; when it does not stop, the move is
refused.

A moderator starts and stops a recording (`POST /api/conference-rooms/{id}/recording`) where the rule
is on demand or allows control. The recorder records the room's bridge, mixed, into one file per
stretch. The recording belongs to the room's department: `recording.view` there lists, plays and
downloads it. Being in the room, or moderating it, gives no access: the recording lists no parties.
The calls of the people in it get a `recording` segment, which names the recording to those who may
hear it. Files, encryption, retention, the archive and the transcripts work as for calls
([recording.md](recording.md)). A recording goes on in the same file across a restart of the server.

### Across a restart

A conference goes on when the server restarts or updates (#2016). The people in a room stay in its
bridge, which Asterisk keeps mixing, and the new engine gives each call back to the room: the room
keeps its bridge, its start, its lock, its music and its recording, and each person their role, name
and mute. The
live state shows them again once the engine is connected. This holds for a person invited into the
room too. Someone still entering the room (the PIN, the name) is ended as before, and so is a call
that still rings an invited extension.

Once everyone is back, the room's settings apply to who is there now: one left alone by someone
who hung up during the restart hears the music, and a room that ends with its moderator ends when
the moderator left meanwhile. A muted person stays muted (Asterisk is told again), a locked room
stays locked, a room that asks for a PIN lets nobody in without it, and someone removed or a room
that was ended does not come back. When the rooms cannot be read from the database at the start,
the engine keeps the people in the room and tries again every two seconds, for up to 30 seconds.

## Live state

The engine tells the server after every join, leave, start and end of talking and every
moderator's change; the server publishes the bus event `conference_changed` with `room_id`,
`department_id`, `participants`, `locked` and `talking` (the call ids of who speaks), and the
live event `conference.changed` ([live-events.md](live-events.md)), which also reaches the people of
the room's moderator extensions. The console pages read the rooms and the participants again on
each one.

## The API

| Route | Permission |
|---|---|
| `GET`, `POST /api/conference-rooms`, `GET`, `PATCH`, `DELETE /api/conference-rooms/{id}` | conference.view, conference.edit |
| `GET /api/conference-rooms/{id}/participants` | conference.view, or a moderator extension |
| `POST /api/conference-rooms/{id}/participants` (call in), `PATCH`, `DELETE .../participants/{call_id}`, `POST .../lock`, `.../mute`, `.../recording`, `.../end` | conference.moderate, or a moderator extension |
| `GET`, `PATCH /api/conference-rooms/settings` | conference.view; server.config with a step-up |

Every change writes an audit entry: `conference_room.created`, `conference_room.updated` (with
`participant_pin_changed` when a PIN changed, never the PIN), `conference_room.deleted`,
`conference.invited`, `conference.participant_muted`, `conference.participant_removed`,
`conference.locked`, `conference.muted_all`, `conference.recording_started`,
`conference.recording_stopped`, `conference.ended`, `conference.settings_updated`, the schedule writes
`conference.called_out` and `conference.call_out_refused`, and the engine writes
`conference.pin_locked` when a room holds its PIN prompt. The command line has the group
`neopbx conferences`.

## The console

The page Conference rooms (`/admin/devices/conferences`, under **Admin › Devices**) lists the rooms with their number, whether they
ask for a PIN, how many people are in them now and whether they are locked. A room's page shows
the people in it live, with who speaks and who was called and is not there, and the moderator's
actions: mute one or all, remove, lock, call in, record, end. Admins with conference.edit add and
change rooms in a sheet, which offers the call list once an opening time is set.

## What is not there yet

- Video: meetings are their own part (phase 11).

## Tests

```sh
cd neopbx-server
go test -run 'Room|PIN|Moderator|Conference|Keys|Speaks|Invited|Mailbox' ./engine/
go test -run 'Room|Conference|Objection|Protected' ./recording/
go test ./conferences/ ./pinhash/
go test -run 'ConferenceRoom|ModeratorExtension' ./console/
go test -tags calls -run 'TestThreePhones|TestAConferenceRoomAsks|TestARecordedConference' ./calls/
```

The engine's rules are unit tests against the fake Asterisk (`engine/conference_test.go`). The
call tests put three phones of the farm in a room through the real Asterisk: each hears the other
two by frequency, a muted person is no longer heard, talk detection marks all three as speaking,
and a room with a PIN takes the right PIN and ends a call after three wrong ones. In
`calls/conference_calls_test.go` a recorded room calls a person at the carrier simulator: they hear
nothing before the key, then the notice, then the room, and the file holds the tone of all three.
`recording/room_test.go` checks the rules of the recording, and
`console/conference_calls_routes_test.go` who reaches what over two companies.
