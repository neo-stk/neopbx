# Video meetings

NeoPBX holds video meetings in the browser: personal rooms, scheduled and ad hoc meetings, guests
by link, a lobby, dial-in and dial-out by phone and recording. The media runs through a separate
SFU (selective forwarding unit) next to the server and Asterisk. The server decides who may join,
issues the SFU's tokens and writes the SFU's configuration.

## The spike: which SFU

The plan named LiveKit as the first candidate. Jitsi is the alternative that is serious for a
self-hosted product: mature, Apache-licensed, used for exactly this. mediasoup was left out
because it is a library (Node or Rust) without signalling, rooms or a recorder, so NeoPBX would
have to write the SFU server around it.

Checked on 2026-12-06 against the projects' repositories, release pages and sample configs.

| | LiveKit | Jitsi |
|---|---|---|
| Server | livekit-server v1.13.11 (2026-10-25), Go, one static binary, image 41 MB | jitsi-videobridge, stable 11509 (2026-11-16), Java; with Prosody (XMPP, Lua) and Jicofo (Java) |
| Licence | Apache-2.0 (server, SIP, Egress, JS client) | Apache-2.0 (videobridge, Jicofo, Jigasi, Jibri, lib-jitsi-meet) |
| Processes for one node | one; no Redis on a single node | three (Prosody, Jicofo, videobridge), plus the web app |
| Ports | 7880 TCP (API and signalling, here on 127.0.0.1 behind the server), a UDP range for media, 7881 TCP for ICE over TCP | 10000 UDP for media, 4443 TCP, Prosody's 5222/5280 on the host |
| TURN | built in (`turn:` with UDP 3478 and TLS 5349), or any TURN server with a shared secret | a separate coturn |
| Tokens | JWT (HS256) with the room and the rights (publish, subscribe, data, sources) in the claims; the server's own key | JWT through a Prosody token module, rights mostly host or not |
| Moderation from the server | RoomService over HTTP (Twirp, JSON): mute a track, remove a participant, update rights and attributes, send data; removed tokens can be revoked (`token_revocation`) | through XMPP as a moderator, no plain HTTP API |
| Recording | Egress v1.15.0 (2026-10-06): a separate service, needs Redis; room composite records the meeting through headless Chrome and GStreamer, an audio-only composite runs without Chrome; image 1.25 GB | Jibri: Chrome and ffmpeg, one Jibri per recording at a time, needs the kernel's ALSA loopback module per instance |
| Phone dial-in | LiveKit SIP v1.25.0 (2026-11-16): Go with libopus, needs Redis; takes SIP calls into rooms by dispatch rules, mixes the room for the caller; image 65 MB | Jigasi (Java): SIP into a conference through XMPP |
| JavaScript client | livekit-client 2.24.1 (2026-11-14), Apache-2.0, TypeScript; the minified build is 620 kB, 158 kB with gzip; loaded only by the meeting page | lib-jitsi-meet, Apache-2.0, larger and tied to Jitsi's XMPP signalling |
| Release pace | server and client every one to three weeks | monthly stable tags |

### Choice

LiveKit, pinned to:

| Part | Pin | Why it is there |
|---|---|---|
| livekit-server | v1.13.11 | The SFU |
| livekit/sip | v1.25.0 | The room's side of a phone caller (below) |
| livekit/egress | v1.15.0 | Recording |
| Valkey | 9.1.4 | The bus LiveKit SIP and Egress need (`redis:` in their configs) |
| livekit-client | 2.24.1 | The meeting page |

Each pin is older than two weeks on the day it was chosen. Valkey replaces Redis because Redis 7.4
and later are not under an open-source licence compatible with shipping it next to AGPL code;
Valkey is BSD-3-Clause and speaks the same protocol.

Why LiveKit over Jitsi:

- It is one Go process that runs without anything else for video meetings, and it is configured
  by one YAML file the server writes. Jitsi needs three Java and Lua processes before a single
  meeting runs.
- The server keeps full control: rooms are created only by the server (`auto_create: false`),
  tokens carry exactly the rights the server decided, and the server mutes, removes and changes
  rights over plain HTTP. Jitsi's moderation goes through XMPP.
- Recording and dial-in are optional processes next to it, each turned on only when needed.

What LiveKit costs: Egress is a large image with Chrome, and Egress and SIP need a Redis-protocol
bus. Both are optional; a server with only video meetings runs livekit-server alone.

### Dial-in: LiveKit SIP behind Asterisk

The plan asks for Asterisk to bridge phone callers. Two ways were weighed:

1. The Go server joins the room as a WebRTC participant (pion) and passes audio between the room
   and an Asterisk external media channel. It would have to mix every participant's Opus track
   into one stream for the caller, which needs an Opus decoder; the server is built without cgo.
2. LiveKit SIP as the room's side: Asterisk keeps the phone side (the DID, the trunk, the IVR that
   asks for the meeting number and PIN, the outbound rules for dial-out) in NeoPBX's engine, and
   then bridges the caller with a second leg that it dials to LiveKit SIP on 127.0.0.1. LiveKit
   SIP mixes the room for the caller and publishes the caller's audio into the room.

NeoPBX takes the second way. Nobody outside the machine reaches LiveKit SIP: it listens on
127.0.0.1 only and accepts calls only from Asterisk's address. Its own outbound calling is not
used; dial-out is an outbound call of NeoPBX's engine with the organiser's rights, bridged the
same way.

### Recording: Egress

Egress records a meeting as one file: a room composite (video grid with audio) through headless
Chrome, or audio only without Chrome. The files go into the server's data folder. A headless path
of NeoPBX's own (a recorder that joins the room) was not chosen: it would need the same WebRTC and
codec stack in the Go server that dial-in avoided.

## The parts

```
browsers ── HTTPS: /meet/<link>, /api/meet/<link>/... ──▶ neopbx-server ── HTTP on 127.0.0.1 ──▶ LiveKit (7880)
         ── WSS /sfu/rtc ─────────── passed on ─────────▶                                         ▲
         ◀═════ UDP 50000-50999, TCP 7881 (media) ═══════════════════════════════════════════▶   │ webhooks to 127.0.0.1:3378
phones ── SIP/RTP ──▶ Asterisk ── engine: IVR, rules ──▶ SIP on 127.0.0.1:5070 ──▶ LiveKit SIP ──┘ (with Valkey)
                                                                         Egress (with Valkey) ── MP4 files ──▶ data folder
```

| Package | What it is |
|---|---|
| `neopbx-server/meetings` | The store, the rules of lobby, roles and rights, the SFU's tokens, its server API client, its configuration files, recordings, invitations, and the engine's dial-in and dial-out |
| `neopbx-server/meetings/fakesfu` | LiveKit's server API in memory, for tests |
| `neopbx-server/console/routes/meetings` | The routes: `/api/meetings`, `/api/meet/{link}`, the socket `/sfu/rtc` |
| `neopbx-server/engine/meetings.go` | What the engine adds for meetings: a leg to an endpoint that is no device, work outside the loop, a call that starts from such a leg |
| `neopbx-server/asterisk/astconf/meetings.go` | The PJSIP endpoint `meet-sfu` the engine dials to reach LiveKit SIP |
| `web-ui/src/lib/meetings`, `web-ui/src/routes/(meeting)` | The meeting page; `routes/(console)/meetings` is the console page |

## Meetings

A meeting belongs to a department and has an organiser. There are three kinds:

- **Personal room**: one per account, always there, with the lobby on by default. People set it
  up once on the meetings page; its link and number stay the same.
- **Scheduled**: a start and an end (at most 31 days apart), a time zone for invitations and
  invitees, who get the invitation by mail with a calendar file.
- **Ad hoc** (`instant`): started now; it closes for good when it ends.

Every meeting has an unguessable link (128 random bits as 26 letters and digits), a meeting number
of nine digits for dial-in (unique on the server) and an optional passcode of 4 to 10 digits, the
same for browsers and phones. The passcode is sealed with a key made from the server secret; the
organiser and whoever may edit the meeting see it, everybody else sees only `has_passcode`.

Settings of a meeting:

| Setting | Effect |
|---|---|
| `lobby` | Participants wait until an organiser admits or denies them |
| `wait_for_organiser` | Participants wait until an organiser is in the meeting, then come in by themselves |
| `allow_guests` | People without an account of the meeting's company may join by link; off, only the company's accounts join (in multi-company mode: members of the department) |
| `locked` | Nobody but the organisers joins now |
| `profile` | `meeting` or `webinar`; a webinar's participants watch and chat unless its rights say more |
| `rights` | What participants may send: `audio`, `video`, `screen_share`, `chat` |

A meeting is held in sessions. The first admitted participant opens a room in the SFU (`live_since`);
when the room empties (LiveKit closes it 20 seconds after the last one left) or an organiser ends
it, the session ends, everybody's key stops working and the next session starts with a new room.

### Who may do what

- Every signed-in person may make meetings and run their own; no permission is needed. A scoped
  API token reaches its creator's meetings and invitations only with `meeting.view` (to see them)
  or `meeting.edit` (to make, change and run them and see their passcodes).
- `meeting.view` shows the meetings of the departments it reaches; `meeting.edit` lets an account
  change and run them. In the meeting itself an account with `meeting.edit` joins as co-organiser.
- An invitee whose mail address is an account's and who was invited as co-organiser joins as one.
  In multi-company mode only accounts of the meeting's company are matched by address.
- `recording.view` lets people list and download a meeting's recordings without `meeting.view`.
  Deleting a recording also needs `recording.delete`. Organisers can do both for their own
  meetings. A scoped token needs the recording permissions even for its creator's meetings.
- The meeting settings (`/api/meetings/settings`) need `server.config`; a browser session needs a
  step-up, an API token with the permission does not (decisions P26, P43).
- A meeting the account does not see answers 404.

### Participants and roles

Joining a meeting makes a participant with a name, a role (`organiser`, `co_organiser`,
`participant`), a state (`waiting`, `admitted`, `denied`, `removed`, `left`) and a key of 256
random bits. The meeting page sends the key as `X-Meeting-Key`; the server keeps only its SHA-256.
Guests have no account and need nothing else. A signed-in person joins with their account, and the
organiser and co-organisers need no passcode. A scoped API token joins by link as a guest and
cannot dial out. A full token follows the signed-in person's rights.

Ten wrong passcodes for one meeting from one address in 15 minutes stop further tries from that
address for the rest of the 15 minutes (`meeting_passcode_attempts`); an IPv6 network /64 counts as
one address, and by phone the calling number does, over all its calls. A meeting that got 30 wrong
ones within an hour from everywhere is only slowed down: one try every two seconds, so someone with
the link cannot lock its real guests out (#580). Passcodes are compared in constant time, the table
of counts keeps at most 10,000 entries (the oldest go first), and the participant limit is counted
and filled under one lock, so two joins at once cannot both pass it. It also holds for admitting the
whole lobby and for people who wait for an organiser, where whoever does not fit waits on, and for
calling a phone into the meeting (`meeting_full`).

Organisers can admit and deny people in the lobby (one or all), lock and unlock, mute a
participant's microphone, stop their camera or screen, make a participant co-organiser and back,
lower a hand, remove someone, call a phone into the meeting, start and stop the recording and end
the meeting for everybody. Each of these writes an audit entry in the meeting's department
(`meeting.participant_admitted`, `meeting.participant_removed`, `meeting.locked`, `meeting.ended`,
`meeting.dialled_out`, `meeting.recording_started`, ...). Guests' entries name the participant and
its address; they go in with `via` `system` and no account.

A removed participant is dropped by the SFU at once. If they come back with a token they still
hold, the server sees their `participant_joined` event and drops them again; they cannot get a new
token with their key.

### Who knocks

While somebody waits, in the lobby or for the organiser, and nobody who runs the meeting is in it,
its organiser sees them in the console and the web caller, with Admit and Deny and the way into the
meeting (`KnockNotices.svelte`; `GET /api/meetings/knocks` and the live event `meeting.knock`,
[live-events.md](live-events.md)). Browsers without an open tab get a push
([web-push.md](web-push.md)), at most one a minute per meeting, so a guest who joins and leaves again
and again does not ring each time. A browser that has not asked for 90 seconds counts as gone; a
caller waits until their call ends. An organiser counts as there while they are in the room, and for
a minute after they were let in. The notice names the first five and says how many more wait. What happens
in the lobby within a second is told together, to the organiser and to the room. 100 people can wait at
one meeting (409 `meeting_lobby_full`).

### Tokens

The server makes a token only for an admitted participant, after its own checks, and only for that
meeting's current room. A token lives two minutes (LiveKit hands a connected browser fresh tokens
itself) and carries exactly what the role and the meeting's rights allow: the sources it may publish
(`camera`, `microphone`, `screen_share`, `screen_share_audio`), subscribe, no data channel and no
metadata of its own. The participant's role and raised hand are attributes the server sets
(`neopbx.role`, `neopbx.hand`, `neopbx.participant`). A change of role or rights while someone is in
the room is pushed with LiveKit's `UpdateParticipant`; taking a right away also mutes what it
allowed.

### Updates in the room

The server tells the browsers in a room what changed through LiveKit's data channel, topic
`neopbx.update`: `{"kind":"lobby"}`, `participants`, `meeting`, `recording`, `questions`, `polls`, `shown`, `stroke`, `erased`, and
`{"kind":"chat","message":{...}}`. The meeting page reads the server again on each, and every 15
seconds anyway. Guests in the lobby are not in the room; their page asks `GET /api/meet/{link}/me`
every two seconds.

### Chat

The chat of a meeting is stored per session in `meeting_messages` (at most 2000 characters a
message) and sent into the room. `meetings.Chat` is the seam the chat part takes over with its
conversations once it is built; until then the meeting has its own table.

Messages, questions and polls of a meeting go with the chat's retention (`chat.retention_days`,
[chat.md](chat.md)), counted from the end of the session. With 0 they stay until the meeting is deleted.

Whoever may write may send files too (`POST /api/meet/{link}/files`), up to 32 MB each and 512 MB in a
session. They are the kinds a website visitor may send, and the chat's malware scanner checks them
([chat.md](chat.md)). A file is a message with `file` and an empty body. Everybody in the meeting can
save it; the server never shows one in a page. They lie in `DATA_DIR/meeting-files` and are deleted
when the session ends, at the latest within the hour after a server that stopped in between comes
back. Backups do not hold them.

### Questions

A participant asks who runs the meeting (`/api/meet/{link}/questions`). In a meeting everybody sees
the questions and can ask for the same answer, which moves a question up. In a webinar a participant
sees their own and the answered ones. Who runs the meeting answers in writing or aloud, dismisses
and opens again; a dismissed question only its author and they see. Who asked a question can delete it, who
runs the meeting any. A person has at most ten open questions.

### Polls

Who runs the meeting starts a poll with two to ten answers (`/api/meet/{link}/polls`); everybody in it
votes once. The result shows to everybody when the poll is closed, or the meeting ends.

Nobody sees who chose what:

- A vote has no time, no audit entry and no log line of its own, and what is sent into the room says
  only that something changed.
- Each vote writes all answers of the poll and all who voted anew, sorted. Neither the order of the
  rows nor their last change belongs to one vote.
- While the poll is open nobody sees the counts, only how many have voted. That goes for who runs the
  meeting too, since a count that changes as somebody votes would tell.
- Who voted is deleted when the poll is closed; how many did stays.
- A vote cannot be changed, since the server does not know what it was.

A result of few people can still say who chose what. With fewer than five in the meeting the poll says so
before the vote, and with fewer than five votes beside the result. When only one person voted, it shows
no result.

A poll among guests is not a ballot. The page keeps a random key in the browser's tab and sends it with each join
(`guest_key`), so a guest who leaves and comes in again, or loads the page anew, is the same person for
polls, questions and their limit (`persons.go`). The server keeps a hash of it that is another one in each
session. A guest who opens the link in another browser is somebody new and can vote again.

### Documents and the whiteboard

A meeting looks at one thing together (`meetings/shown.go`, `/api/meet/{link}/shown`): a PDF of up to 300 pages, a
picture, or a whiteboard. Whoever may share a screen may show it; what somebody else shows only who runs the
meeting replaces. Who shows it and who runs the meeting turn the pages and take it down.

- The browsers never get the document, only pictures of its pages. The server draws a PDF's page with
  poppler, under the limits faxes have ([fax.md](fax.md)), when somebody first asks for it, and encodes
  a picture anew. So nothing of the file but its look reaches the others. Without poppler-utils only pictures
  and the whiteboard can be shown (`pdf` of the answer, 409 `meeting_show_no_pdf`).
- The file goes through the checks of a file in the chat first, malware scanner included. A picture has the
  limits of a profile picture (24 million pixels, 10,000 on a side), read before anything is decoded. A
  page is drawn at most 1920 by 2720 pixels large.
- The document and the pictures of its pages count towards the 512 MB of the session's files. When the space is
  used up, the pictures of its other pages go; they are drawn again when somebody turns back. Only the page
  everybody sees has a picture.
- Everybody sees the file's name, without its folder. The page says so to whoever shows it.
- Everybody in a meeting draws on the page, in a webinar only who shows it and who runs it. A line is a colour, a width
  and points in ten-thousandths of the page's width, so it looks the same on every screen. Everybody
  takes off their own lines; who shows it and who runs the meeting any, or all of a page.
- The room gets each new line (`stroke`) and each one taken off (`erased`) as an update, without who drew it.
  Everything else (`shown`) makes the browsers read it again.
- What was drawn on a document or whiteboard has at most 5000 lines and 3 MB, so a page loads fast. One person
  has a quarter of that and 20 lines in two seconds, so there is room for the others; whoever reaches a limit
  reads which. A line has at most 1000 points; the page begins the next one by itself.
- Files, pages and lines are deleted when somebody shows something else, takes it down or the session ends.
  "Save as a picture" keeps a page with its lines on one's own device.
- Egress records what LiveKit carries, so a recording holds no shown document and no whiteboard (#3573). The
  page says so to whoever shows something during a recording; sharing a screen is recorded.

### Hidden names

With `hide_names` the participants do not see each other's names (`names.go`). They read a participant's
place in the session instead, such as `#3`. Who runs the meeting sees the names, and is seen by theirs.
The names do not reach the other browsers: the SFU gets the place for a name, a caller's leg into the
room has the place and the participant's id instead of the number, and a new message goes into the
room without its content, so each browser reads it as its person may. A recording shows the names the SFU
has, so the places too; its file is named after ids, and no announcement to callers says a name. The setting changes only while
nobody is in the meeting (409 `meeting_names_live`).

## The SFU next to the server

### Settings

| Variable | Default | What it does |
|---|---|---|
| `NEOPBX_MEETINGS` | off | Runs meetings. Off, the console's meetings still work and everything that needs the SFU answers `meetings_off` |
| `NEOPBX_MEETINGS_SFU_URL` | `http://127.0.0.1:7880` | LiveKit's HTTP address, always a loopback address |
| `NEOPBX_MEETINGS_EVENTS_PORT` | 3378 | The server's listener on 127.0.0.1 for LiveKit's webhooks |
| `NEOPBX_MEETINGS_CONFIG_DIR` | `DATA_DIR/meetings` | Where the server writes `livekit.yaml`, `sip.yaml`, `egress.yaml` and `valkey.conf`. In the Docker install it stays `DATA_DIR/meetings`: only that folder is mounted into the other containers |
| `NEOPBX_MEETINGS_RTC_PORT_START`, `_END` | 50000, 50999 | The UDP media ports; must not overlap Asterisk's RTP ports |
| `NEOPBX_MEETINGS_RTC_TCP_PORT` | 7881 | ICE over TCP for networks that block UDP |
| `NEOPBX_MEETINGS_NODE_IP` | (none) | The address browsers reach the media ports by, such as the public one behind NAT |
| `NEOPBX_MEETINGS_DIAL_IN` | off | Runs LiveKit SIP for dial-in and dial-out |
| `NEOPBX_MEETINGS_NATIVE_DIAL_IN` | off | Set by `neopbx.sh` in the server's unit when it runs LiveKit SIP and Valkey; a native server refuses dial-in without it |
| `NEOPBX_MEETINGS_SIP_PORT` | 5070 | LiveKit SIP on 127.0.0.1; its RTP ports follow the media range (200 ports after it) |
| `NEOPBX_MEETINGS_BUS_ADDRESS` | `127.0.0.1:6390` | Valkey, which LiveKit SIP and Egress need |
| `NEOPBX_MEETINGS_RECORDING` | off | Runs Egress |
| `NEOPBX_MEETINGS_RECORDINGS_DIR` | `DATA_DIR/meetings/recordings` | Where Egress writes; the same path for Egress and the server. In the Docker install a folder outside `DATA_DIR/meetings` also has to be mounted into the `egress` service in `compose.yml` |

Settings people change in the console (`PUT /api/meetings/settings`): the most people in one
meeting (100), how long recordings are kept (90 days, 0 keeps them) and the dial-in number
invitations name.

### What the server writes

At every start the server reads the SFU's secrets from the store, making them the first time:
LiveKit's API secret and Valkey's password, 256 random bits each, sealed with a key made from the
server secret (`meetings.sfu_secret`, `meetings.bus_password` in `server_config`). It then writes the
configuration files (mode 0640, through a temporary file, only when their content changed):

- `livekit.yaml`: the API and signalling on the loopback only, the media ports, `auto_create: false`
  (rooms exist only when the server made them), the webhook to the server's events listener, and
  with dial-in or recording the bus.
- `sip.yaml`: LiveKit SIP on 127.0.0.1 only, its RTP ports, the bus.
- `egress.yaml`: the bus; the default layout composed by GStreamer instead of Chrome.
- `valkey.conf`: bound to 127.0.0.1 with the password.

With meetings off the files are removed. A change of these settings takes a restart of the SFU's
processes; `neopbx-docker.sh update` does that in the Compose install (below).

### The signalling socket and the webhooks

Browsers reach LiveKit's signalling through the server: `wss://<console>/sfu/rtc` and
`/sfu/rtc/v1`, which newer clients try first. The server checks the origin like every socket's,
refuses a request without `access_token`, and passes the messages on to LiveKit on the loopback in
both directions (at most 1 MiB a message from the browser). LiveKit refuses a bad token itself and
the browser gets its status. The media does not pass the server.

LiveKit's events come to a listener of their own on 127.0.0.1 (`NEOPBX_MEETINGS_EVENTS_PORT`),
outside the console, so nothing outside the machine reaches it; each must carry LiveKit's token over
the SHA-256 of the body. The server uses `participant_joined`, `participant_left`, `room_finished`
and the egress events.

### Health

`GET /api/meetings/status` answers whether meetings are on, whether the SFU answers (`off`, `ok`,
`unreachable`), dial-in, recording and how many meetings are live; the meetings page shows it to
administrators, and says when meetings are off or the SFU does not answer.

### The Compose install

`install/compose.yml` has four services next to the server and Asterisk, each only with its profile
in `COMPOSE_PROFILES` in `.env`: `livekit` (profile `meetings`), `livekit-sip`
(`meetings-dial-in`), `egress` (`meetings-recording`) and `valkey` (either of the last two). They use
the host's network and run as the server's user, read their configuration from
`data/neopbx/meetings`, and start after the server is healthy. The env file the installer writes
has the settings commented out; turning meetings on is

```sh
NEOPBX_MEETINGS=on
COMPOSE_PROFILES=meetings
```

in `.env` and `neopbx-docker.sh update`. Open the media ports (UDP 50000 to 50999, TCP 7881) in the
firewall. The installer checks that they are free when meetings are on.

An update brings the meetings' containers in line with `compose.yml` and `.env` (#2449), after the
server is healthy:

- It starts the services of the profiles that are on, and makes a container again when its image or
  its part of `compose.yml` changed.
- It starts a running service again when the server wrote a new configuration file for it, such as
  `livekit.yaml` after a change of the media ports.
- It removes the containers of the profiles that are off: LiveKit SIP and Egress before LiveKit and
  Valkey.
- Making LiveKit, LiveKit SIP, Egress or Valkey again ends live meetings, dial-in calls or
  recordings. So the update first asks the server how many meetings are live.
  - When some are, or the server doesn't say, it stops before any container changes.
  - When the change is only a new configuration file and the server is already updated, it warns
    and keeps the running container on its old configuration.
  - Run it again once the meetings have ended, or end them with `--force`.

LiveKit SIP opens each call's RTP socket on every address, on the 200 UDP ports after the media
range. With `meetings-dial-in` the service `meetings-fence` keeps those ports to this machine
(#2407):

- It runs the server's image as root with `NET_ADMIN` alone, a read-only root and the host's
  network, in the server's group to read the meetings folder. Its only input is the `rtp_port` line
  of the `sip.yaml` LiveKit SIP runs on, read as two numbers.
- It writes the table `inet neopbx_meetings_neopbx` with one rule: UDP to those ports that does not
  come in on the loopback is dropped. Every second it checks the table is exactly its own for the
  ports in `sip.yaml`, and writes it again if not: after a firewall reload that flushed the ruleset,
  the ports are open for up to a second. A change of the media ports moves the table the same way.
- While the table holds them, it keeps a mark in a folder in memory and touches it every second. A
  mark older than 30 seconds, or for other ports, counts as none.
- LiveKit SIP's container starts its program only behind a fresh mark for the ports in `sip.yaml`,
  also after a reboot, when Docker starts the containers in no order. When the server writes other
  ports into `sip.yaml`, it ends LiveKit SIP, and the container starts again behind the fence for
  them.
- The server offers dial-in only while there is such a mark. Otherwise the meetings page says the
  fence is down (`dial_in_state` `fence_down`), and callers hear that meetings are unavailable.
- `install` and `update` with the profile check first that nftables takes the table, and stop with
  the reason when it does not. An update starts the fence once the server is healthy. An update
  without the profile removes LiveKit SIP, then the fence with its table and mark; `uninstall`
  removes them too. The table stays when the fence only stops.

### The native install

With `NEOPBX_MEETINGS=on` in `/etc/neopbx/neopbx.env`, `neopbx.sh install` and `update` fetch
LiveKit's release binary (1.13.11, from LiveKit's GitHub releases, or `livekit_1.13.11_linux_ARCH.tar.gz`
beside the build with `--from DIR`), check it against the SHA-256 the script names, put it in
`/opt/neopbx/livekit` and run it as `neopbx-livekit.service`, after the server. To turn meetings on
or off, or to change a meetings setting, edit the settings file and run
`sudo bash /opt/neopbx/neopbx.sh update`: the server reads these settings only at its start, so the
update starts it again when they changed (that ends no call), and LiveKit then runs the
configuration the server writes.

- The unit runs as a user systemd makes for each start (`DynamicUser=yes`), not the server's: it
  cannot read the server's database, settings or data folder. Before each start a step of the unit
  that runs as root copies the `livekit.yaml` the server writes into `/var/lib/neopbx/meetings` to
  the unit's runtime folder `/run/neopbx-livekit` (0700, the unit's user's; gone when it stops).
  This works in a container too, where systemd cannot hand over credentials. LiveKit writes no
  files. `NEOPBX_MEETINGS_CONFIG_DIR` stays at that folder.
- It holds no capability, and its API listens on 127.0.0.1:7880 only, behind the server; its media
  use UDP 50000 to 50999 and TCP 7881 on every address (open them in the firewall). Without a
  capability it cannot take a port below 1024, so the install refuses such a
  `NEOPBX_MEETINGS_RTC_TCP_PORT`. The install, and an update that changes the meetings settings,
  check that these ports and the server's events port (3378) are free.
- An update or a start runs a new binary or a new configuration only while no meeting is live, as
  `neopbx-server meetings live` says; otherwise LiveKit keeps running and the next update or start
  tries again. A count that fails holds it too. Turning meetings off follows the same rule: the
  update stops before it changes anything while a meeting is live. `--force` ends the meetings.
- `status` shows the unit, the LiveKit version that runs and the live meetings, and says when a new
  binary or configuration waits for the meetings to end; `stop` stops it with the rest; `uninstall`
  removes the unit and the binary. With meetings off again, an update removes them.

Recordings (Egress) run in the Docker install only: the native install refuses
`NEOPBX_MEETINGS_RECORDING` with an error that names Docker, and so does a native server started by
hand. The Helm chart runs no SFU and leaves meetings off ([kubernetes.md](kubernetes.md)).

Dial-in by phone runs natively with LiveKit SIP and Valkey as units of their own (#2257), from
NeoPBX's builds of them: the tarballs `neopbx-livekit-sip-1.25.0-linux-ARCH.tar.gz` and
`neopbx-valkey-9.1.4-linux-ARCH.tar.gz`, published in the public packages
`ghcr.io/neo-stk/neopbx-livekit-sip` and `ghcr.io/neo-stk/neopbx-valkey`. `neopbx.sh` pins each
tarball's SHA-256. A native server started by hand without `neopbx.sh` refuses
`NEOPBX_MEETINGS_DIAL_IN` with an error that names Docker. With dial-in on, `install` and `update`
do the following:

- They download each tarball by the digest the script pins, which is its SHA-256, and check it.
  With `--from DIR` a tarball beside the build, with its `.sha256`, is taken instead and checked
  against both. They put the programs with their licences in `/opt/neopbx/livekit-sip` and
  `/opt/neopbx/valkey` (root's). The distribution's libopus0, libopusfile0 and libsoxr0 are
  installed when missing.
- They run `neopbx-valkey.service`, then LiveKit, then `neopbx-livekit-sip.service`. LiveKit's
  configuration names Valkey while dial-in is on. The server's unit says
  `NEOPBX_MEETINGS_NATIVE_DIAL_IN=on` and names Valkey's socket, so the server takes dial-in.
- Both units are of LiveKit's kind: a user systemd makes for each start, no capability (all their
  ports are above 1024), no access to the server's database, settings or configuration files, and a
  memory limit of 512 MB. Before each start a root step copies the configuration the server writes
  into the unit's runtime folder (`/run/neopbx-valkey`, `/run/neopbx-livekit-sip`, 0700, the unit's
  user's, gone when it stops). It copies only a plain file of the server's user, and reads it as
  that user, so a link put in its place stops the start instead of copying what it points to. The
  same step starts LiveKit.
- Valkey takes no network port. Its socket is `/run/neopbx-bus/valkey.sock`, in a folder of root
  and the group `neopbx-bus` (0770), which the install makes and only the three meetings units are
  in. Valkey runs with that group, LiveKit and LiveKit SIP have it as a second group, and its unit
  can open no network socket at all. Valkey keeps nothing on disk (`save ""`, no append-only file)
  and refuses writes past 64 MB.
- Valkey's password is made by the server at random, kept sealed in its database, and written only
  into `valkey.conf`, `livekit.yaml` and `sip.yaml` in `/var/lib/neopbx/meetings` (neopbx:neopbx,
  0640) and into the units' runtime copies. It appears in no unit file, no command line and not in
  the settings. Only LiveKit and LiveKit SIP hold it, and only the three units reach the socket.
- LiveKit SIP listens on 127.0.0.1:5070 (UDP and TCP, `NEOPBX_MEETINGS_SIP_PORT`). It opens each
  call's RTP socket on every address, on one of the 200 UDP ports after the media range; its unit
  lets only the loopback reach its sockets (`IPAddressDeny=any`, `IPAddressAllow=localhost`), so
  packets from anywhere else are dropped. Nothing of dial-in needs a port in the firewall. The
  install, and an update that changes the meetings settings, check that LiveKit SIP's port is free
  and name the program that holds it; another program's port among its RTP ports only warns, as
  for LiveKit's media range, since both lie among the ports Linux gives outgoing sockets. The server
  refuses settings that put those RTP ports below 1024 or on Asterisk's RTP ports.
- A new program or configuration replaces a running one only while no meeting is live, as for
  LiveKit; `--force` ends the meetings. Turning dial-in off stops LiveKit SIP and Valkey, so it waits
  for the live meetings like turning meetings off does. Then it removes both units, their programs
  and Valkey's configuration, and starts LiveKit again with a configuration without the bus, in the
  same update. LiveKit that loses Valkey under it keeps running, but its API answers 406 and it tries
  the socket again twice a second; once Valkey is back it answers again by itself.
- The server offers dial-in only while LiveKit SIP takes a connection on its port and LiveKit answers
  for SIP over the bus, checked at most every ten seconds. Otherwise a caller to the dial-in number
  hears that meetings are unavailable, dial-out is not offered, and the meetings page says which of
  the two does not answer.
- `stop` stops both units, `uninstall` removes them, and `status` shows both with their versions.

The builds come from `install/bundled/`. Each is pinned in `install/bundled/pins.env` by the version
`compose.yml` runs and the commit its tag names:

- LiveKit SIP comes through the Go module proxy, whose checksum database vouches for the pinned
  module sum. It links the distribution's libopus, libopusfile and libsoxr at run time.
- Valkey is built from its commit, with jemalloc and Lua from its own sources.
- Both are built on Ubuntu 22.04, the oldest system the native install takes, for amd64 and arm64.

Each tarball holds the program, the project's licence and notice, the licences of everything linked
into it, and `SOURCE` with the commit and the command that builds it again. The workflow Native
bundled builds builds and checks them for a pull request that changes `install/bundled/`. The check
runs them on Debian 12 and 13 and Ubuntu 22.04 and 24.04, including Valkey on 127.0.0.1 with a
password, no persistence and a memory limit. On main it publishes them as
`ghcr.io/neo-stk/neopbx-NAME:<version>-<recipe hash>-linux-ARCH` (`install/bundled/ref.sh`): one
blob per tarball, so the digest is the tarball's SHA-256. A published tag never moves, and a pull request
after the recipe's pins the new digests in `install/neopbx.sh`. CI's native install
downloads them by those pins for its dial-in part.

`install/bundled/check-pins.sh` fails when a tag no longer names its pinned commit, or when the
versions differ from `compose.yml`'s. A new upstream version therefore takes one pull request that
changes `compose.yml`'s tag and digest and `pins.env` together.

## Dial-in and dial-out

A DID, an inbound rule or a trunk's default destination points at `{meeting_dial_in, <department
id>}`. A caller hears a welcome, enters the meeting number and `#`, then the passcode when the
meeting has one (three tries each), waits with a notice while the lobby holds them, and is then
bridged: the engine dials `PJSIP/meet-sfu/sip:<room>@127.0.0.1:5070` with the header
`X-NeoPBX-Participant` and connects the caller to that leg. LiveKit SIP puts the call into the room
(a dispatch rule by the called number, made by the server at the start) and mixes the room for the
caller. Only meetings of the destination's department are found, so in multi-company mode a
company's number reaches its own meetings only. A caller shows in the meeting by their number; an
organiser can mute and remove them like everybody else.

Dial-out (`POST /api/meetings/{id}/dial-out`, "Call a phone…" on the meeting page) is an engine call
that starts with the room's leg and then dials the number with every rule of the organiser's
extension: outbound rules, barring, caller ID, limits. Emergency numbers, help lines and numbers the
rules block, bar or cannot route are refused before anything is dialled or written down. Internal numbers work too; a
person reached that way whose calls forward to an outside number forwards only what the
organiser's extension may call itself. The audit entry `meeting.dialled_out` records each attempt;
when the engine cannot start the call, `meeting.dial_out_failed` follows it and the phone participant
leaves.

Join by phone (`POST /api/meetings/{id}/join-by-phone`, the car's Join) calls only the signed-in
person's own extension, for the meeting's invitees and for those who may see it. When a device
answers, the person enters the meeting's dial-in application without being asked for the number;
the passcode is asked only of someone who may see the meeting without knowing it (invitees,
organisers, co-organisers and those who may edit it know it), as the browser asks them. From there
it goes as for a caller of the dial-in number: into the lobby when the meeting has one or waits for
its organiser, into the room otherwise; organisers and co-organisers come in at once. A locked
meeting refuses an invitee, and the lock and the invitation are checked again when the phone
answers. One ring at a time per person and meeting, and none while they are in it by phone (409
`meeting_phone_join_busy`); with none of their phones online the answer is 409
`meeting_no_phone_online`, which the car shows. It writes `meeting.joined_by_phone` once a phone
rings; the participant shows with the person's name. `GET /api/meetings?scope=invited` lists the meetings the
person is invited to, without their invitees.

The prompts are the group `meeting` of the catalogue (`meeting.welcome`, `meeting.enter_number`,
`meeting.enter_passcode`, `meeting.waiting`, ...) in English and German.

## Recording

**Everybody knows that a meeting is recorded** (#3545). A browser shows it before joining, in the
lobby and in the meeting, and says so when a recording starts; one that starts between opening the
page and pressing Join stops the join once, so the person reads it first. A caller by phone hears
it (`meeting.recorded`, in the language of the meeting's department), whether they dialled in, were
called from the meeting or joined by their own phone (`meetings/notice.go`):

- Who comes in while a recording runs hears it before they are put into the room.
- Before a recording starts, the engine mutes the meeting's callers in Asterisk, and only then is
  Egress asked. Each hears the notice and speaks again once it has played to its end.
- Whoever has the call on hold, or cannot be played the notice in three tries, stays muted for as long
  as the recording runs, and hears it as soon as they can. The people list says so
  (`recording_unheard` of a participant). So the recording holds nobody who was not told.
- When Asterisk does not carry out the mute, no recording starts (409
  `meeting_recording_callers_untold`), and one that runs ends (`recording_problem` `callers_untold`). The
  call goes on.
- The person a caller hands the call on to is a new person: they are muted and told as well. The room hears
  nothing of the call from before they join until they are muted. The notice goes along when the
  room moves into another call, as after an attended transfer; one that was cut plays anew there.
- Whoever dials in or is called from the meeting is muted before the room hears them for the first time.
- A call with the emergency service or a help line on it is left alone: nobody in it is muted,
  hears a notice or is hung up on, and whoever was muted before can be heard again. The recording ends
  instead, and none starts while they are in the room. One leg cannot be left out of it, because
  Egress records the whole room. The same goes for a call that leads into two meetings' rooms. Its file can hold the first moment of that call, until Egress has stopped.
- It goes on over a restart of the server, also after a crash: whoever may be heard is unmuted once by the next
  server. No recording starts while a caller is in the room whom a server
  from before this put there, as this one cannot tell them.
- After a step back to a server from before this, a caller who was muted at that moment stays muted:
  they have to call again.

A sound pack without the notice plays `recording.started`.

`start_recording` asks Egress for a room composite of the current session into an MP4 file
`meeting-<id>-<recording>-<time>.mp4` in the recordings folder; the egress events move the row
from `starting` to `recording` to `done` (with size and length) or `failed`. Only one recording
runs per meeting; ending the meeting stops it. When Egress never reports back, the row ends as
`failed` with the error `timeout` (#581): still `starting` after two minutes, or not done five
minutes after the stop or after the session ended. A job checks every minute, and a new
recording checks before it starts, so a dead egress never blocks the next one. The organiser and `recording.view` in the meeting's
department list and download recordings, the organiser and `recording.delete` delete them. A download
writes the audit entry `meeting.recording_downloaded`. A job
deletes recordings older than the retention setting every hour, with their files. Deleting a
meeting deletes its recordings and their files too; a live meeting waits until no recording of it
runs. While the drive with the recordings folder is away none is deleted (#2862): not for its age, and a
person who deletes one, or a meeting that has any, gets 409 `meeting_files_away`. The file
`.neopbx-files` in the folder says that it is there, as for call recordings
([recording.md](recording.md#retention-archive-encryption-backups)); Admin home says **The files of
meeting recordings are missing**. Egress writes the file by itself, also below the mount point of a
drive that is away. The server takes a recording that ended meanwhile into `meeting-recordings-waiting` in
the data folder, where it plays and is deleted like any other, and moves it to the drive within a minute
after that is back, once the copy there was read back with the same size and SHA-256
(`meetings/waiting.go`, #2888). 
While a recording runs, the server keeps the folder open in which Egress writes it (`meetings/running.go`, #2925). So one
that began while the drive was away and ends once it is back is found below the mount point and moved to the drive, and
one whose drive goes is taken into the data folder when it ends, as long as the file can still be read. One that starts while
the drive is away begins in `recordings-away` in `NEOPBX_MEETINGS_CONFIG_DIR`, which Egress reads its configuration from and no
drive at the recordings folder covers. So a server that was restarted meanwhile finds it too (#2949), and moves it like the
others once it has ended. Mount the drive at the recordings folder itself, not at the folder above it.
A recording that ended and has no file becomes `failed` with the error `no_file`, but not while the drive is away; when the
file turns up it is `done` again. One whose end the server missed is `done` when its MP4 file is whole.

A recording on the server's own disk, which is where the folder is by default, ends before that disk is full by the limits
of **Storage**: the server looks every minute with 100 MB to spare, stops Egress, and the row has the error `disk_full`. It
plays up to there. None starts then (409 `meeting_recording_no_room`). One on a drive of its own is left alone.
Admin home counts both for a week (`meeting_recordings_lost`, `meeting_recordings_cut`).

When Egress ends a recording with an error, or never reports back, the server tells the room, and who runs the meeting
reads that it is not recorded any more and why (`recording_problem` of `GET /api/meet/{link}/me`, empty for everybody
else, #2962). It is also said when the server ended the recording for its disk, or because a caller
could not be told of it (`callers_untold`). The row's error is `not_writable`,
`disk_full` or `drive_away` when Egress's message and the server's own look at the folder and the disk say so, else
Egress's message, which the server's log has in any case. Admin home counts these for a week
(`meeting_recordings_failed`) with the reason of the last one. A recording that Egress did not take, which the person is
told at once, or that somebody stopped before it began is not counted. After a restore, recordings the
database does not know are listed ([backup.md](backup.md#files-without-an-entry)). The browsers see
"Recording" while one runs. When the recording part's storage lands, meeting recordings move into
its archive targets and rights (#507).

## Invitations

`POST /api/meetings/{id}/invitations` mails each invitee of a scheduled meeting (or those named) in
the server's default language: when, the link, the meeting number, the passcode, the dial-in number
when dial-in is on, and the calendar file, attached as meeting.ics and by link. The links use the
console address (server.public_url or `NEOPBX_PUBLIC_URL`); without one, invitations are refused
(`meeting_invitations_need_address`), because a link in a mail is never built from the request.
`GET /api/meetings/{id}/invitation.ics` is the calendar file (RFC 5545, method REQUEST, times in
UTC, with the passcode for whoever may change the meeting); `GET /api/meet/{link}/invitation.ics` is
the same without the passcode, for the link in the mail.

## The meeting page

`/meet/<link>` is its own part of the web app (`routes/(meeting)`): no console shell, the same page
for guests and colleagues, who see nothing else of the console.

1. Before joining: the meeting's title and organiser, a camera preview and a microphone meter,
   "Audio and video…" with the devices and "Test the connection" (below), whether to come in with microphone and camera on, the name to show (a colleague's is
   filled in) and the passcode when needed.
2. The lobby: one sentence while an organiser decides, and Leave.
3. The meeting: the grid, or the speaker layout with a shared screen or the one who spoke last
   large; each tile names the person and marks a muted microphone, a raised hand and a caller by
   phone. The controls: microphone, camera, screen (with the tab's sound in Chromium), raise hand,
   chat (with the count of new messages), people (with the count waiting), and a menu with one's own
   audio and video, the connection's quality, hiding the names in one's own view and the link as a QR
   code, for organisers also lock, recording, calling a phone and ending for everybody; Leave apart.
   The head has the layout, the link and full screen. The link goes to the device's own share menu,
   or into the clipboard where there is none. The people panel lists the lobby with Admit and Deny
   and everybody in the meeting with the organiser's actions; removing asks first.
4. Captions: a live region under the stage that shows the last lines of `MeetingSession.captions`;
   the speech part fills it through `pushCaption` (seam).
5. The end: why (left, removed, denied, ended, network), and Join again where that makes sense.

**What the meeting looks at together** (`SharedPage.svelte`, `shown.svelte.ts`, `drawing.ts`) is as large as
fits, with the tiles in a row under it. When somebody shares a screen meanwhile, that is large until it
ends. The pen is on for a whiteboard and off for a document; colours, widths, Erase and Undo show
with it.

**Shown large.** An organiser shows one participant large to everybody (`spotlight`,
`end_spotlight`), before a shared screen and in both layouts. It is the attribute
`neopbx.spotlight` in the SFU, so it outlives a restart of the server and ends with the
participant's connection.

**Asking for a camera.** `ask_camera` sends `{"kind":"ask_camera","name":"..."}` to that one
participant. Their page shows who asks, and only they turn the camera on. One participant can be
asked once a minute (429 `meeting_camera_asked`), and not where the meeting has cameras off for them.

**Audio and video** (`media.ts`, kept in the browser): microphone, speaker (where the browser lets a
page choose it) and camera, the picture's quality, and the browser's echo cancellation, noise
suppression and automatic gain, all on at first. Save data sends 360p and gets the others' cameras
small, Standard sends 720p, Full HD 1080p; a camera that has less sends what it has. A change counts
at once, also in the meeting.

**The blurred background** (`blur.ts`, `blur.worker.ts`) is a switch there, off at first and kept in the browser
like the rest. MediaPipe's Selfie Segmenter finds the person in a worker on the person's own device, and only
they stay sharp; the rest goes through a picture 48 pixels wide, so nothing on a wall or a screen can be read.

- The camera's own picture never goes out while the blur is on. The blur takes the camera itself, and
  LiveKit gets only the track it gives, which exists once the first blurred picture does. The preview and
  the connection test have the same track. While the blur loads, and when it cannot run, no picture is sent and
  the page says why. Turning it on in a meeting takes the camera away until it runs.
- It needs WebGL 2, and Firefox also a real graphics chip: MediaPipe refuses the software one there. Elsewhere, without a graphics chip it runs on the processor: at half the picture's size when ten pictures a
  second are too many for the device, and when that is too much as well, blur and camera go off with one
  sentence. The camera goes too, since the room behind the person would show otherwise. The person can turn it on
  again without the blur; the next meeting tries the blur again.
- `@mediapipe/tasks-vision` and the model (`selfie_segmenter.tflite`) come with the server. The build checks
  the script, the WebAssembly file and the model against the SHA-256 in `web-ui/vite-plugins/mediapipe.ts`.
  The library reports its use to Google and has no setting against it: the build cuts that out, and
  fails when a new version looks different.
- The worker's script has a Content-Security-Policy of its own (`BlurWorkerPolicy` in `console/webui`): WebAssembly
  may run there (`'wasm-unsafe-eval'`) and on no page, and it reaches only this server.
- The WebAssembly file is in the package only compressed, 3.8 MB instead of 13.8. The server unpacks it for
  a browser that does not take gzip. A browser loads it when somebody turns the blur on.

**The connection's quality** (`stats.ts`) is what the browser counts of its own connections, read
every two seconds while the dialog is open: rate, loss, jitter, round trip and the picture's size,
each way. Poor is more than 8% lost, 800 ms of round trip or 100 ms of jitter, fair more than 2%,
300 ms or 40 ms. Jitter is the sound's, since a picture comes in bursts of packets. Nothing of it
goes to the server.

**The self test** (`selftest.ts`, `POST /api/meet/{link}/check`) sends the preview's camera and
microphone into a room of its own and receives them there again over a second connection, on the path
a meeting takes, and rates what came back over eight seconds with the same bounds. The page says it in a
sentence and shows the figures only when the connection is not good. It needs no
passcode, since nobody else can come into that room. The room closes after 45 seconds; one address
gets six tests in ten minutes, and at most 20 run at once (429 `meeting_check_limit`).

The page talks to LiveKit only through `lib/meetings/room.ts`'s port; `livekit.ts` is the one
adapter, loaded only on this page (about 580 kB minified in its own chunk). Builds with the
component kit expose the session as `window.neopbxMeeting` for the browser tests.

## The API and the command line

| Routes | Command | Who |
|---|---|---|
| `GET/POST /api/meetings`, `GET/PATCH/DELETE /api/meetings/{id}` | `meetings list`, `create`, `get`, `update`, `delete` | signed in; others' with meeting.view, meeting.edit; a scoped token one's own too |
| `GET/POST /api/meetings/personal` | `meetings personal`, `personal-setup` | signed in; a scoped token with meeting.view or meeting.edit (making it: meeting.edit) |
| `GET /api/meetings/knocks` | `meetings knocks` | signed in: who waits for the person's own meetings while nobody who runs them is there |
| `GET /api/meetings/status` | `meetings status` | signed in |
| `GET/PUT /api/meetings/settings` | `meetings settings`, `settings-set` | server.config |
| `GET /api/meetings/{id}/participants`, `POST .../participants/{pid}/actions`, `POST /api/meetings/{id}/actions` | `meetings participants`, `participant-action`, `action` | the organiser, meeting.edit |
| `POST /api/meetings/{id}/dial-out` | `meetings dial-out` | the organiser with an extension |
| `POST /api/meetings/{id}/invitations`, `GET .../invitation.ics` | `meetings invite`, `ics` | the organiser, meeting.edit |
| `GET /api/meetings/{id}/recordings`, `GET /api/meetings/recordings/{id}/file`, `DELETE /api/meetings/recordings/{id}` | `meetings recordings`, `recording-download`, `recording-delete` | the organiser, recording.view, recording.delete |
| `/api/meet/{link}`, `/check`, `/files`, `/questions`, `/polls`, `/shown`, `/join`, `/me`, `/token`, `/leave`, `/participants`, `/participants/{pid}/actions`, `/actions`, `/hand`, `/messages`, `/dial-out`, `/invitation.ics` | (the meeting page) | no sign-in; the participant's key |

openapi.json describes every route; the meeting page's routes are excluded from the command line
because only the page has a participant's key.

## Tests

```sh
cd neopbx-server
go test ./meetings/... ./asterisk/astconf/ ./console/ -run 'Meeting|SFU|Caller|DialOut|Lobby|Passcode'
cd ../web-ui
npx vitest run tests/unit/meetings
NEOPBX_URL=... E2E_SECRETS_DIR=... npx playwright test e2e/meetings/meetings.spec.ts
E2E_MEET=1 NEOPBX_URL=... E2E_SECRETS_DIR=... npx playwright test e2e/meetings/room.spec.ts
```

- `meetings/meetings_test.go`: links and numbers, who may see and change, scheduled meetings and
  invitees, the personal room, passcodes and their limit, tokens per role and profile, the lobby,
  waiting for the organiser, the lock, removal with the webhook that drops a returning participant,
  mute, promotion, the end of a session, isolation between companies and rooms, the chat, the
  webhook's signature, recordings and their retention, the configuration files, the sealed keys,
  the calendar file. They run against `fakesfu`.
- `meetings/dialin_test.go`: the engine on the fake Asterisk: a caller enters number and passcode
  and is bridged into the room with the participant header, three wrong passcodes end the call,
  another company's meeting is not found, the lobby holds a caller until admitted, dial-out with the
  organiser's rules (an emergency number refused).
- `meetings/notice_test.go`: a caller is muted before Egress is asked and speaks after the notice; who comes
  in, is called or gets the call handed on hears it first; on hold, without a prompt and without a mute; late and failed answers of the store.
- `meetings/notice_emergency_test.go`: an emergency joins a recorded call or the call is handed on to one, and the notice
  goes with the room into another call.
- `console/meetings_routes_test.go`: the routes through the whole pipeline, department isolation,
  the events listener, and the `/sfu` socket against a stand-in for LiveKit.
- `e2e/meetings/room.spec.ts` (CI job "meetings through the SFU"): a seeded server with meetings on
  and LiveKit v1.13.11; Chromium with fake cameras and microphones that play 700, 1300 and 2100 Hz.
  Two browsers (a guest admitted from the lobby), then three: each must see the others' video frames
  moving and hear each one's tone on that participant's own track, by frequency (Goertzel). The chat
  and a raised hand reach the others, a removed guest is dropped and told why, and a second meeting
  sees nobody of the first.
- `e2e/meetings/meetings.spec.ts`: the console page against the seeded server.

## Not built yet

Each has an issue:

- Dial-in with a real phone of the phone farm through Asterisk and LiveKit SIP in CI (the engine's
  side is tested against the fake Asterisk) (#505).
- Recordings in the native install (#2257).
- Meeting recordings in the recording part's storage, archive targets and rights; a recording test
  through a real Egress in CI (#507).
- Whiteboard, PDF and image sharing, live streaming and the talk link for queues and
  ring groups (#508).
- TURN for browsers whose networks block UDP and TCP to the media ports (#509).
