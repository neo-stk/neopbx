# Conference rooms

A conference room is an internal number people dial to talk together: from desk phones, the web
caller, or from outside through a DID. Rooms can ask for a PIN, have moderators who mute, lock,
remove and call people in, play tones or names when people join and leave, and open only at set
times. This page describes how rooms work and how they plug into the call engine. Video meetings
are a later part.

The code:

| Package | What it is |
|---|---|
| `neopbx-server/engine` (`conference.go`) | Rooms in the call engine: the room's bridge, PINs, roles, keys, talk detection, the moderator's actions |
| `neopbx-server/conferences` | The rooms in the store, the PINs as keyed hashes, the engine's source, the directory |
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
| `dtmf_passthrough` | off | Keys pass on to the others (for a menu behind the conference); off, the keys control the room |
| `opens_at`, `closes_at` | none | A scheduled conference: outside these times callers hear `conference.not_open` |

The PINs are stored as HMAC-SHA256 of the PIN and the room under a key made from the server secret
(package `pinhash`), so the database alone does not give them away, and checking one while a caller
waits takes microseconds. They are never answered, logged, audited or written into the journal;
the API answers `has_participant_pin` and `has_moderator_pin`.

## A call to a room

Each caller is a call of its own whose application is the room:

1. The engine answers. A room outside its times, a locked or a full room says so and hangs up.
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

`/api/conference-rooms/{id}/participants` answers who is in the room, their role, whether they are
muted and whether they speak now, and `can_moderate`. People with conference.moderate in the
room's department, and the people of its moderator extensions, mute and unmute one person or every
participant, remove a person, lock and unlock the room, end the conference for everyone (each hears
`conference.ended`), and call an extension into the room: its devices ring with the room's name
and number, and the first to answer joins without a PIN, as a participant or a moderator.

### Across a restart

A conference goes on when the server restarts or updates (#2016). The people in a room stay in its
bridge, which Asterisk keeps mixing, and the new engine gives each call back to the room: the room
keeps its bridge, its start, its lock and its music, and each person their role, name and mute. The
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
| `POST /api/conference-rooms/{id}/participants` (call in), `PATCH`, `DELETE .../participants/{call_id}`, `POST .../lock`, `.../mute`, `.../end` | conference.moderate, or a moderator extension |

Every change writes an audit entry: `conference_room.created`, `conference_room.updated` (with
`participant_pin_changed` when a PIN changed, never the PIN), `conference_room.deleted`,
`conference.invited`, `conference.participant_muted`, `conference.participant_removed`,
`conference.locked`, `conference.muted_all`, `conference.ended`, and the engine writes
`conference.pin_locked` when a room holds its PIN prompt. The command line has the group
`neopbx conferences`.

## The console

The page Conference rooms (`/admin/devices/conferences`, under **Admin › Devices**) lists the rooms with their number, whether they
ask for a PIN, how many people are in them now and whether they are locked. A room's page shows
the people in it live, with who speaks, and the moderator's actions: mute one or all, remove, lock,
call in, end. Admins with conference.edit add and change rooms in a sheet.

## What is not there yet

- Recording a conference: it waits for the recording part's interface.
- Calling outside numbers into a room (CALL-17), and calling a list of people at a scheduled
  start (CALL-18).
- Video: meetings are their own part (phase 11).

## Tests

```sh
cd neopbx-server
go test -run 'Room|PIN|Moderator|Conference|Keys|Speaks|Invited' ./engine/
go test ./conferences/ ./pinhash/
go test -run 'ConferenceRooms|ModeratorExtension' ./console/
go test -tags calls -run 'TestThreePhones|TestAConferenceRoomAsks' ./calls/
```

The engine's rules are unit tests against the fake Asterisk (`engine/conference_test.go`). The
call tests put three phones of the farm in a room through the real Asterisk: each hears the other
two by frequency, a muted person is no longer heard, talk detection marks all three as speaking,
and a room with a PIN takes the right PIN and ends a call after three wrong ones.
