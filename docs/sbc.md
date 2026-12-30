# Remote sites and the gateway

A remote site is an office whose desk phones reach NeoPBX through a small gateway on the office
network, `neopbx-sbc`. The phones speak plain SIP and RTP to the gateway on the LAN. The gateway
carries their signalling and audio to the server through one outbound connection, so the office
needs no port forwarding, no public address and no SIP helper in its router. It also passes the
phones' provisioning requests to the server and answers SIP plug and play on the LAN. This is
what 3CX calls its SBC and its tunnel (inventory rows HOST-07, HOST-09, HOST-10, SEC-12, PHN-03).

This page is the design and the reference for people who work on it. The code:

| Package | What it is |
|---|---|
| `neopbx-server/sbc` | What both ends share: the frames of the tunnel, the pairing code, SIP and SDP reading and rewriting, media session ids |
| `neopbx-server/sbc/gateway` | The gateway: pairing, its state file, the tunnel client, the LAN side for SIP, media, provisioning and plug and play, status and metrics |
| `neopbx-server/cmd/neopbx-sbc` | The gateway's binary: commands and flags |
| `neopbx-server/sites` | The server's side: sites in the store, pairing codes, the tunnel's endpoint, the relay to Asterisk, the trust rule, the `pbx.Part` |
| `neopbx-server/console/routes/sites` | The API |
| `web-ui/src/routes/(console)/sites`, `web-ui/src/lib/sites` | The console pages |
| `install/sbc` | The systemd unit and the install script |

## What a gateway does for a site

- Phones register at the gateway's LAN address. Asterisk stays the only registrar: the gateway
  keeps no registrations and no SIP passwords; every REGISTER goes through to Asterisk, which
  challenges it as it would a phone on the internet.
- Phones behind the office's NAT work without port forwarding: the gateway dials out to the server
  and keeps that connection open; calls to a phone come back through it.
- One connection carries everything: SIP, the audio of every call, and provisioning.
- Phones fetch their provisioning files through the gateway. The gateway cannot read them (below).
- Phones that ask for a provisioning server over SIP plug and play on the LAN get the gateway's
  address for it.
- The console shows each site's gateway: connected or not, since when, its version and address,
  the phones that registered through it, the calls on it, and the last refusal.
- An admin changes a gateway's settings in the console; the server pushes them to the gateway over
  the tunnel (HOST-09).
- A site with a line of its own reaches the emergency services over it while the gateway can't reach
  the server ([A line of the site's own](#a-line-of-the-sites-own)).

Not part of it: two gateways for one site with failover (HOST-08), phones that run the gateway
themselves (PHN-30), the apps' tunnel (CLI-28), and audio that stays in the office when two phones
of the same site talk (see "Audio between two phones of a site"). Each has an issue.

## The choice of transport

The requirements, in order: it works through a firewall that lets only port 443 out; audio holds
up under packet loss, so no audio over TCP where UDP gets through, and a TCP fallback where it does
not; Asterisk needs as little as possible; we own little code; the licences fit AGPL-3.0; a
Raspberry Pi carries a site's calls.

| | WireGuard (wireguard-go) | SIP over WebSocket, media as WebRTC | Own tunnel over QUIC, WebSocket fallback |
|---|---|---|---|
| 443 only | UDP only. Through a TCP-only firewall it needs a second tunnel (wstunnel, udp2raw), which is another program and audio over TCP anyway | Signalling yes (WSS on 443). Media needs ICE to the server's RTP ports, and TURN over TCP 443 where UDP is blocked | QUIC on UDP 443; where UDP is blocked the same frames go over a WebSocket on the console's HTTPS port |
| Audio under loss | Good (UDP in UDP) | Good where UDP passes | Good: audio rides QUIC datagrams (RFC 9221), which are not retransmitted and do not wait for each other. Over the WebSocket fallback a lost packet delays the ones behind it; it still works |
| What Asterisk needs | A tunnel interface on the server. The server process needs CAP_NET_ADMIN, a TUN device in the container, routes per site and a way to keep sites with the same LAN range apart. Phones still send RTP to the address in Asterisk's SDP, which is not on their LAN, so SDP must be rewritten anyway | Each phone becomes a WebRTC endpoint (ICE, DTLS-SRTP, AVPF), and the gateway becomes a media gateway that turns plain RTP into DTLS-SRTP per call. Heavy on a Pi and much code | Nothing new. Phones look like phones behind NAT, which Asterisk handles already (`rtp_symmetric`, `force_rport`, `rewrite_contact`) |
| Code we own | Little for the tunnel, but SIP and SDP rewriting stays, plus interface and route management on both ends with root on both | A B2BUA with WebRTC media | Frames, SIP and SDP rewriting, a UDP relay: about the size of the bridge part |
| Licences | wireguard-go MIT, gVisor netstack Apache-2.0 | pion MIT | quic-go MIT, coder/websocket ISC (already used) |
| Pi CPU | Low | High (DTLS-SRTP per call) | Low: one TLS connection, no per-call crypto |
| Root | Yes on both ends | No | No on either end; the gateway's unit gives it CAP_NET_BIND_SERVICE for a plain HTTP port below 1024 |

**Decision: our own tunnel.** One QUIC connection from the gateway to the server's UDP port
(443 by default, `NEOPBX_SITES_TUNNEL_PORT`), with TLS 1.3 and the server's certificate. SIP and
control messages travel on one QUIC stream, audio as QUIC datagrams. When UDP does not get through
(no answer within 2 seconds), the gateway opens a WebSocket to `/ws/sites` on the console's HTTPS
address and sends the same frames over it, audio included. While it runs on the WebSocket the
gateway tries QUIC again, after 5 seconds and then twice as long each time up to every 10 minutes,
and moves over when no call is up.

WireGuard was close, but it solves the part that is easy (an encrypted pipe) and leaves the part
that is hard (SIP and SDP behind NAT) where it was, while asking for root and a network interface
on the server. A tunnel that understands SIP needs no interface at all: the server's end is a few
UDP sockets on the loopback interface that Asterisk sees as phones behind NAT.

## The tunnel

### Pairing

1. The admin adds a site in the console (name, department) and chooses **Pair a gateway**. The
   server makes a one-time code: 20 characters in groups of four from an alphabet without
   look-alikes (`KQ7M-2XJD-...`, 100 bits), valid for 24 hours. Only its SHA-256 is stored. The
   console shows the code and the line that installs and pairs the gateway.
2. On the office machine: `neopbx-sbc pair --server https://pbx.example.com --code KQ7M-...`. The
   gateway calls `POST /api/sites/pair` with the code, its version, host name and architecture.
3. The server checks the code (once, not expired, the site exists) and answers the site's id and
   name, a gateway secret (32 random bytes, base64url) and the tunnel's addresses. It stores only
   the secret's SHA-256. The code is gone after this answer, and a new pairing replaces the
   gateway's secret, so an old gateway is cut off.
4. The gateway writes `state.json` (mode 0600, in a folder of mode 0700, `/var/lib/neopbx-sbc` by
   default) with the server address, the secret and the certificate pins, and starts.

A wrong or used code answers 400 `site_code_invalid`; the route is limited per address like the
sign-in. Pairing writes the audit entry `site.paired` with the gateway's host name and address.

**Trust in the server.** The gateway checks the server's certificate against the system's roots and
the server name. A refused certificate is logged and shown by `neopbx-sbc status` with its reason
(another name, an unknown authority, expired). No setting turns the check off, and both ways to the
server are TLS: the gateway falls back from QUIC to the WebSocket over HTTPS and to nothing else. A
server with a self-signed certificate or one from its own CA is accepted when the SHA-256 of its
public key matches a pin: the console's install line carries `--pin sha256:<hex>` of the current
certificate, and the server sends its current pins over the tunnel whenever its certificate changes,
so a renewal does not cut the gateway off while it is connected.

### Frames

Every frame on the stream and on the WebSocket is one message:

```
type (1 byte) | length (3 bytes, big endian) | body
```

| Type | Direction | Body |
|---|---|---|
| `hello` | gateway to server | JSON: the secret, version, host name, architecture, LAN address, and in `can` what it knows (`emergency_line`) |
| `welcome` | server to gateway | JSON: the site's id and name, the settings, the certificate pins, and the site's own emergency line for a gateway that knows one |
| `config` | server to gateway | JSON: new settings, pins or emergency line |
| `sip` | both | flow id (2-byte length and text), then one SIP message as it is on the wire |
| `media` | both, only on the WebSocket | session id (4 bytes), RTCP flag (1 byte), the RTP or RTCP packet |
| `stats` | gateway to server | JSON: phones, calls, packets and bytes each way, every 30 seconds |
| `refused` | server to gateway | JSON: a flow and why its request was refused, for the gateway's log |
| `prov-open`, `prov-data`, `prov-close` | both | a provisioning connection: its id, bytes, the end |
| `prov-window` | both | a provisioning connection's id and how many more bytes its reader has room for (4 bytes each) |
| `ping`, `pong` | both | up to 32 bytes that start with a number; the gateway pings every 2 seconds and counts the round trip |
| `line` | both | JSON about the site's own emergency line. To the server: how the line is, a call that went over it, how a test call went. To the gateway: a call the server has written down, a test call to make |
| `end` | server to gateway, only on the WebSocket | text: why the server ends the connection. On QUIC the reason goes with the close |

On QUIC a `media` frame is a datagram with the same body (session id, RTCP flag, packet); it is
dropped when it does not fit, as a router drops a packet that is too big. A provisioning
connection is its own QUIC stream on QUIC, and `prov-*` frames on the WebSocket.

On the WebSocket each end grants 256 KiB when a provisioning connection opens and more as it
reads, and the other end waits for that, so a phone that downloads slowly holds up nothing else of
its site. An end from before `prov-window` ignores the frame and sends without waiting. A connection
that then has more than 4 MiB unread is closed, as is one that brings what all connections of the
tunnel have unread over 16 MiB. The gateway opens at most 256 at once, and further phones wait up to
10 seconds for their turn. It ends the connection of a phone that takes nothing for 30 seconds.

On both transports the server accepts at most 4 KiB for the `hello` body. It reads the next
frame only after it has verified the gateway and checked that the site is enabled.
A `hello` with a secret no site has ends the connection with `site_auth_failed`; the server counts the
failure against the address like a failed sign-in. After ten within 15 minutes it refuses the address
with `too_many_failures` before it reads a secret, so that nobody's guesses make a gateway think its site
is gone.

### Reconnecting

The server says goodbye to its gateways as the last step of a stop (reason `server_stopping`), so a
call placed while it shuts down still goes through. A shutdown step that hangs holds the goodbye up
for 25 seconds at most. A gateway that hears it, or whose tunnel ended after at least 10 seconds,
looks for the server at once: a new QUIC try every second, and after 2 seconds the WebSocket beside
it, for 2 minutes. After that, or when the server was reached and refused the gateway, the tries come
in rounds: 1 second apart, then twice as long each time up to a minute, with a random part of up to a
fifth.

A server that vanishes without a word is noticed by its silence:

| Nothing came for | What the gateway does |
|---|---|
| 2 seconds | It asks twice a second, on QUIC with datagrams. Otherwise a ping goes out every 2 seconds |
| 6 seconds | It looks for the server beside the tunnel it has |
| 12 seconds | It refuses ordinary calls, unless the search has reached the server |
| 30 seconds | The tunnel ends |

Silence alone ends nothing before that. When the old tunnel speaks again it stays, and calls that are up
go on. When the server answers a new connection and the old one stays silent for another half a second,
the gateway changes over. Anything the server sends counts as a sign of life, sound included. Without a
call, lines that lost 20 to 30 % each way with 500 ms there and back were not taken for silent once in
an hour. A server that started anew answers a packet of the old connection with a stateless reset (RFC
9000, 10.3), which ends that tunnel at once. Its key comes from the server's secret. A standby server
sends no resets: it has the same secret and answers for no tunnel of the active one.

The pings cost about 10 MB a day, as much as seven minutes of a G.711 call.

While it runs, the server keeps a site's SIP flows and media sessions for 2 minutes after the tunnel
broke. A gateway that comes back in that time gets the same UDP sockets toward Asterisk, so the phones'
registrations stay valid and calls go on once the audio flows again. The newest tunnel of a site is the
one that counts; the one before ends and cannot come back.

### Phones over a restart

Asterisk calls a phone at the port of its flow, and keeps the registration in its own database over
a restart. So the server's end keeps the ports too. They are in `server_config` under
`sites.phone_ports`: for each site the port, the phone's address, its user and until when. When the
gateway is back after a restart, or after more than the 2 minutes, every phone whose registration
lasts gets its old port before anything else opens one, and calls reach it without a new sign-in.
The server then has Asterisk ask those of the site's phones it did not reach meanwhile, instead of
taking them for offline until Asterisk's next round.

- A port counts for as long as Asterisk said the registration lasts, and one read from the database
  after a start for up to 2 hours longer. No other phone gets it in that time, also when the phone
  itself is on another one by then.
- The row is written 2 seconds after a phone is new and at the stop, with 2 hours more than the
  registration lasts, so phones that only refresh cause a write every few hours. A server that is
  killed within the 2 seconds loses the newest phones.
- A site keeps at most 2048 ports, and 32 for one user.
- When another program has the port after the restart, the phone gets a new one and rings once it has
  registered again, by its own timer.

### Calls over a restart

Asterisk and the gateway go on with a call while the server is away, and both keep sending its audio
where they did before. Only the relay between them is new. Nothing about calls is saved: once a site's
gateway is back, the server asks Asterisk for the calls of that site's devices, with their Call-ID,
Asterisk's own port and the port it sends to. The relay opens that port again for the call, and both
directions have their sound within a few seconds after the server is up.

- The session's id follows from the Call-ID, so the gateway notices nothing and needs no update.
- A call gets its port back only when its device belongs to the site and the port is on the site's own
  loopback address. What the relay knows of a call already, from an offer that came meanwhile, stays.
- A call that rings has no port yet. The relay notes Asterisk's, and opens one with the answer.
- The server asks as soon as the gateway is back and Asterisk is connected. For 10 minutes from then on,
  audio without a call has it ask again, after 2 seconds first and up to 30 seconds apart.
- All sites that wait share one look: a question for all channels, and one for each call of these sites,
  eight of them side by side. A call that Asterisk cannot tell about in 3 seconds does not hold up the
  others. After a look that failed the server waits 250 ms, then twice as long each time, up to 30 seconds.
- Asterisk does not say who started a call that is up, and nothing depends on it then: a hold or another
  change from either side keeps the port, also when it is refused, and a BYE from either side closes it.
- When something else has the port, the call may stay silent toward the phone until the next offer in it,
  such as hold and resume.

A restart of the gateway still takes the sound of the calls at its site until their next offer.

### A call while the tunnel is away

A call that the server has not answered at all, not even with a `100`, waits at the gateway. When the
tunnel ends, the next one brings it to the server, emergency calls first. The gateway refuses it with
`503 Service Unavailable` once it gives the server up, so the phone can try its next line and the
caller knows to take another phone. At a site with [a line of its own](#a-line-of-the-sites-own) the emergency
calls go there instead; the table is for a site without one, and for a call that line does not take:

| | An ordinary call | An emergency call |
|---|---|---|
| The server said goodbye | At once | After 2 seconds without a new tunnel |
| The tunnel ended otherwise | After 2 seconds without a new tunnel | After 2 seconds without a new tunnel |
| The server is silent | After 12 seconds of silence | Not while there is a tunnel, which is 30 seconds at most |

A call dialled later than these 2 seconds after the end gets `503` at once. An emergency number is one
of any country with a numbering plan, since the gateway does not know the server's rules.

A silent line can be one that only stands still, and an emergency call gets through once it is back. The
price: when the server is dead without a word, as after a power cut, somebody who dials 112 waits up to
about 30 seconds for the `503`.

A call the gateway refused must not ring on at the server. The gateway sends its `CANCEL` as soon as
there is a tunnel, and keeps late answers from the phone. The same goes for a phone that hangs up while
its call waits. The gateway cannot accept and end a call that was answered in between, because Asterisk
asks for the device's password on a `BYE`, and it takes a `CANCEL` after the answer without ending the
call. Asterisk hangs up by itself 32 seconds after an answer nobody confirmed, so the emergency service
may have a silent call for that long.

At most 256 calls or 2 MB of them wait, and as many emergency calls beside them.

Nothing dials again by itself. A caller at a site without a second way out, such as a line of its own or a mobile phone, has
no emergency call for those seconds: they have to hang up and dial again until the call goes through,
which it does within a few seconds of the server being up. Tell the people at such a site, and restart
the server while nobody is there.

### A line of the site's own

A site can have one line for emergency calls while the server is away: a device on the site's network
that takes calls over SIP on UDP, such as an analogue adapter with an outside port, a mobile gateway, or
the router with the office's phone line. The gateway calls the emergency numbers of the site's country
over it, in every form the server reads there (`0112`, `9112` with an outside line of 9), and nothing
else. A number that is only the server's country's, such as 110 at a site in Austria, would reach nobody
over the line and waits for the server. The server says how the site dials its emergency numbers, and the gateway
checks each against its own list of all countries: nothing else goes over the line but a test call. When a new version
brings a number the gateway does not know yet, the gateway says so in its log and leaves that number to the server until
it is updated. The server keeps the line's settings and gives them to the gateway with the numbers, and the
gateway keeps them in `state.json`, so the line works when gateway and server lost power together.

| The server | When a call to 112 goes over the site's line |
|---|---|
| is there | Never: the server has the call |
| said goodbye | At once |
| the tunnel ended otherwise | After 2 seconds without a new tunnel |
| is silent | After 8 seconds of silence: 6 for the gateway to give the tunnel up, 2 for its search |
| comes back while the line still tries | The server gets the call as well, and whoever answers first has it |

A call the server had answered in any way, if only with `100`, stays with it: Asterisk goes on with the call while
the server restarts, and the next server takes it over. If Asterisk is gone too, the person has to hang up and
dial again, and that call goes over the line.

When the server took a call from the line's try and then refuses it, because none of its own lines took it, the
site's line dials it once more, and the phone hears nothing of the refusal. The line does not go on beside the
server from the `100` on, because the server may dial then and the emergency services would get two calls. The new
try waits until the device has confirmed the end of the first one, 3 seconds at most, and a device that is still
busy after that is tried again for up to 3 seconds. If the line does not take the call either, the phone hears
`503`. A call that somebody refused (`486`, `600`, `603`) or that the phone hung up is not dialled again.

A silent server may have got the call as well, so the emergency services can get a second call that
nobody speaks on; the gateway cancels it as soon as it reaches the server.

- **A line that does not take the call** changes nothing: when it refuses or says nothing for 4 seconds,
  the call waits for the server as at a site without a line, and hears `503` when that is over. So does
  a call when all calls the line takes at once are in use (`calls`, 1 unless set). When a silent device says its first word
  later, within 32 seconds after the call was given up, the gateway takes the call back there at once.
- **A device that says only that it is trying** (`100`) has 20 seconds to ring, since a mobile adapter may
  look for its network first. The call does not wait for it alone: a server that is back gets it at once,
  and a tunnel that is silent gets it 5 seconds after it was dialled, because the line may only stand
  still. The server's first word ends the try at the line; a refusal without a word before it does not, and neither does its
  question for the phone's password (`401`), which Asterisk asks at every call. The line goes on with the phone's
  second `INVITE`, until the server has taken that one or the line rings. That `INVITE` has the same `Call-ID` and
  number and a higher `CSeq`. When none comes within 5 seconds, as from a phone that takes a new `Call-ID` for it,
  the try ends, and the phone's call counts as a new one. When the 20 seconds are over and there is no server, the phone
  hears `503`.
- **A call stays where it is.** Once it rings on the line it stays there when the server is back, and
  one that was answered ends only when one of the two hangs up. If the phone's confirmation of the
  answer never comes, the call goes on as long as the phone sends or answers anything.
- **A phone that is gone**, with an empty battery for example, must not keep the line. Once nothing at
  all came from the phone of an answered call for 10 seconds, no sound, no RTCP and no message, a new
  emergency call may take the line from it. The gateway asks that phone first, with `OPTIONS` inside the
  call, because one on hold or one that leaves out silence sends nothing either. Any answer within 2
  seconds keeps the call, and the new one is refused as on a line that is in use. Without a new call the
  gateway asks after 10 minutes of silence, and the call ends when the phone does not answer.
- **Who may use it:** any phone with an address in one of the gateway's own private networks. The
  gateway can't check a phone's password without the server. It has no list of who may call, because a
  call to the emergency services must not fail for that.
- **Afterwards** the gateway tells the server about every call the line had or did not take, with the
  phone's address and the user name the phone gave, which nobody checked. It says how long ago the call
  was, since a small machine may have the wrong time after a power cut. The server writes it into the
  call log and the event log and tells the people on site ([who hears of an emergency
  call](trunks-and-call-rules.md)). Their phones ring only for a call of the last 5 minutes. Until the
  server has written a call down, the gateway keeps it in `line-calls.json`, at most 200. The server writes down
  500 calls of a site at once, and further ones one every 10 seconds, in the order they came. A site has one queue
  for them, also when its tunnel comes back in between.
- **The number shown** is the site's emergency caller ID, in From and `P-Asserted-Identity`. Whether the
  device or its line uses it is up to them.
- **Audio** goes through the gateway, from the phone to the device. The two agree on the codec
  themselves, so the device needs one the phone has; G.711 works with every phone.

**Phones keep dialling.** A phone whose registration has run out may refuse to dial. So while the server
is away, the gateway of a site with a line answers a phone's `REGISTER` itself, for 60 seconds at
most. This is a registration nowhere on the server, and the phone's next `REGISTER` goes to the server
once it is back. An ordinary number hears `503` at once.

**The check.** Every minute the gateway asks the device whether it is there: with the account, when one
is set (`REGISTER`), else with `OPTIONS`. The site's page and Admin Home say when it doesn't answer or
refuses the account. The answer is for the admin only: a call is tried whatever the last check said.

**The test call** on the site's page calls an ordinary number over the line, plays a tone for 5 seconds
to whoever takes it and hangs up. A site makes at most 10 within 24 hours. No emergency number can be
tested, and an emergency call ends a test call.

**Setting it up.** Give the device a fixed address and a line that is in the building. If it asks for a
password, make an account that is only for this, because the password is also in the gateway's
`state.json`, which only its own user can read. If a gateway is lost or stolen, change that password on
the device. The people at the site should know that only emergency numbers work while the server is
away. A call back over the line does not reach NeoPBX (#3244), so keep a phone connected to it.

When the site is deleted or its gateway forgotten, a connected gateway drops the line and its password
before the tunnel ends. One that is away hears from the server that it does not know it any more
(`site_auth_failed`), and drops the line once that was so for 10 minutes without a welcome in between. A
server that was restored from an older backup, or a standby that is behind, may only not know it for a
while, and until then the line stays usable. When the server can't read the line's settings for a
moment, it tells the gateway to keep what it has.

The gateway may start before its network or a name server is there. For a call over the line it names its
own address on the way to that phone, and it opens the way to the device again every 5 seconds and at each
call.

A gateway from before this knows no such line. It gets neither the settings nor the password, answers
`503` as before, and the site's page says that it needs an update. A server from before this knows none either:
after going back to one, the gateway drops the line and its password, and somebody has to set the line up again
after the next update.

## Signalling

The gateway forwards SIP messages as they are. It is a relay at the transport level, not a SIP
proxy with its own transactions or a B2BUA: Asterisk does registration, authentication, dialogs
and retransmission timers, and the phones keep their own.

- **On the LAN** the gateway listens on port 5060 over UDP and TCP (setting `sip_port`). A flow is
  one phone's address and port; its id is that text (`192.168.1.20:5060`), with `/tcp` after it for
  a TCP connection ([Phones on TCP](#phones-on-tcp)).
- **On the server** each flow gets its own UDP socket on the loopback interface, bound to the
  site's address (below), and sends to Asterisk's SIP port. Asterisk sees each phone as a phone
  behind NAT: with `force_rport` it answers to that socket, with `rewrite_contact` it stores that
  socket as the phone's contact, so a call to the phone comes back through the tunnel.
- A message from Asterisk to a flow's socket goes to the gateway with the flow id, and the gateway
  sends it from its port 5060 to the phone's address.
- Every message over UDP leaves from a short-lived socket of its own on the SIP port, and every media
  session writes its own packets, so the loops that read the tunnel and the phones never wait for a
  phone. Where a message can't have its own socket, it leaves from the SIP port's, and the log says
  so once. In a network with more than 512 addresses, the gateway answers at most 256 addresses in
  four seconds that the server has not dealt with yet, and 256 more that ask again, as a phone does:
  Linux looks up 1024 at a time.

Toward Asterisk nothing but the SDP is rewritten: Asterisk's NAT handling covers Via and Contact,
the same as for a phone on the internet. Toward the phones the gateway also points every Contact
of a message from Asterisk at its own LAN address and SIP port, so a phone sends the later requests
of a dialog (ACK, BYE, re-INVITE) to the gateway instead of Asterisk's own address, which the office
cannot reach. A REGISTER's answer keeps its Contacts: they are the phone's own bindings.

### Phones on TCP

A phone set to TCP registers at the same port. Its connection is a flow like a UDP address, and
from the tunnel on nothing differs: the server's relay and Asterisk see UDP. The gateway names the
right transport in the first Via both ways (`TCP` toward the phone, `UDP` toward the server) and
adds `transport=tcp` to the Contacts it writes for the phone.

| Case | What the phone or the caller gets |
|---|---|
| The connection ends without a call | The phone connects and registers again, as TCP phones do |
| The connection ends during a call | The audio goes on, since it does not run over that connection. Once the phone has connected again, the call's later messages (the hang-up, a hold) reach it on the new connection |
| A new call for a phone whose connection ended | `480 Temporarily Unavailable` at once, so other devices ring and voicemail answers without a wait |
| The tunnel is down | `503 Service Unavailable`, as on UDP ([A call while the tunnel is away](#a-call-while-the-tunnel-is-away)) |
| A phone that stops reading | Its connection is closed; the site's other phones are not held up |
| Something that is no SIP, a message over 64 KB, more than 32 connections from one address or 1024 in all | The connection is closed |
| Another program holds the TCP port | The gateway logs `SIP over TCP is off` and serves the phones on UDP |

Provisioned phones of a site use UDP.

### The trust rule

A gateway may bring traffic only for the devices of its site. The server's relay reads every SIP
request from the tunnel before it goes to Asterisk:

- The request has one From, and its user must be `dev-<id>` (decision P8), spelled as the
  endpoint is, of a device assigned to the site. Asterisk identifies a device by that user
  (`identify_by=username`), so this decides which endpoint the request reaches. The relay reads
  the URI after a quoted display name, as Asterisk does.
- Every username in `Authorization` and `Proxy-Authorization` must be the same user.
- The device must be on.

Anything else is answered with `403 Forbidden` by the relay itself and never reaches Asterisk.
A response from a phone address the relay has no socket for is dropped. A site's relay keeps
sockets for at most 2048 phone addresses. When there are more, the quietest go of the addresses
Asterisk took no request from, and of a user with more than 32 addresses.
The site's status counts the refusals and keeps the last one (time, phone address, user, reason),
and the console shows it. Responses pass, because they only answer transactions Asterisk started
toward that flow.

Each site has an address of its own on the server's loopback interface (`127.77.<a>.<b>` from the
site's id), so Asterisk's log, `pjsip show contacts` and the security events name the site, and
sites never share a source address.

### Devices of a site

An admin assigns devices to a site in the console (`PUT /api/sites/{id}/devices`). A device
belongs to at most one site. In multi-company mode a site belongs to a department, and only that
department's devices can be assigned (nothing crosses companies). The `pbx.Part` of sites makes
sure Asterisk can reach those devices through the relay: UDP, the NAT helpers on, SDES-SRTP off
(the LAN is plain RTP by design, and the tunnel is encrypted), ICE off.

The phones of a site are listed with the address they registered from on the LAN, when, and their
User-Agent (`GET /api/sites/{id}/phones`), from what the relay saw.

## Audio

The gateway and the server relay audio per media session: one `m=` line of one call. A session's
id is the first 4 bytes of the SHA-256 of the Call-ID and the line's index, so both ends compute it
from the SDP each sees without telling each other.

Each end rewrites only the SDP that goes to its own side and learns only from the SDP that comes
from its own side:

| SDP | The gateway | The server's relay |
|---|---|---|
| from a phone (an offer or an answer) | notes where the phone wants audio (the `c=` address and `m=` port, RTCP on the port after or from `a=rtcp`) | rewrites `c=`, `o=` and the port to its own socket for the session on the site's loopback address, which it opens now, within [the limits](#ports) |
| from Asterisk | rewrites `c=`, `o=` and the port to its own LAN socket for the session, opened as [Ports](#ports) says | notes Asterisk's port; the address it sends to is Asterisk's (127.0.0.1), whatever the SDP says |

RTP from the phone arrives at the gateway's LAN socket, goes through the tunnel and leaves the
server's session socket toward Asterisk; Asterisk's `rtp_symmetric` sends its audio back to that
socket, and the gateway sends it to the phone from the LAN socket the phone sends to. RTCP takes
the next port on both ends. A gateway latches to the address a phone's audio actually comes from,
so a phone that sends from another port than its SDP names still hears.

Once a phone has sent from the port its SDP names, packets from its other ports are not part of
the call. Ports on the LAN come from `media_ports` (`20000-20999` by default).

### Ports

Asterisk answers an INVITE with 401 until it has the right password, and with `100 Trying` once it
takes the call. Both ends of the tunnel read that answer, and a call has ports of its own from then
on:

| | The gateway | The server's relay |
|---|---|---|
| A phone's INVITE | notes the call and opens nothing | opens the ports, because Asterisk's SDP has to name them: at most 256 sessions for calls without an answer, and 256 more for emergency calls. Over that the oldest gives way and gets the same port back when Asterisk takes the call |
| Asterisk takes it (1xx or 2xx) | opens the ports | keeps them |
| Asterisk refuses it (3xx to 6xx) | forgets the call | closes them |
| Asterisk's INVITE to a phone | opens the ports | opens them |
| ACK, PRACK, UPDATE and answers | count within a call that is there | the same |
| Any other method | never opens a port, its SDP passes as it is | the same |

- A call has at most 8 media lines; further ones are turned off.
- An INVITE nobody answers for 32 seconds, when SIP gives it up, is forgotten with its ports.
- An answer counts for the INVITE it belongs to, by its CSeq. A late 401 to the first INVITE leaves
  the second one, with the password, alone, and a call counts for the user and the number of the
  INVITE Asterisk took.
- The ports close with BYE, with CANCEL before the call is answered, and after 5 minutes without a
  packet or a message. A call that rings or is on hold for longer gets them back, on the same port
  if it is free, with the next SDP of either side.
- **All ports in use.** The gateway has as many sessions as `media_ports` has pairs, the relay
  2048 per site. A call that finds none takes one from a phone that has been called for 3 seconds
  and answered nothing, or from a caller that holds more than 16 (or half of a small range), a
  ringing call before one that is up. A phone's calls count for its user, calls to a phone for its
  address.
- **Without ports a call goes on.** Its SDP names port 9, where nobody listens. With port 0 the
  phone or Asterisk would refuse the call.

**Emergency calls.** A call to a number that is an emergency number in any country with a number
plan (`numbering.EmergencyAnywhere`) waits for its answer in a queue of its own, takes ports from
any ordinary call, and gives up its own only to another emergency call, when its phone has more
than its share. The gateway knows the number the phone sent and nothing else. It does not know a
number the admin added, one behind an outside line that no number plan has, an extension or a key
that leads to 112, and the emergency services calling back. Those are ordinary calls to it.

### Audio between two phones of a site

3CX's SBC keeps the audio of a call between two phones of the same office in the office. NeoPBX
does not do this yet: the call engine anchors every call in Asterisk (`direct_media` is off for
every device, so the engine can record, listen in and transfer), so a call between two phones of
one site goes to the server and back, twice the site's audio bandwidth. Doing it would need the
engine to give up the media of such calls, and lose recording and listening for them. Issue #635
tracks it.

### Bandwidth

A G.711 call is about 87 kbit/s each way with UDP and IP headers; QUIC adds about 40 bytes per
packet, about 16 kbit/s at 50 packets a second. A 10 Mbit/s uplink carries about 90 calls.

## Provisioning

Phones fetch their files from the gateway, and the gateway cannot read them.

The files hold the device's SIP password and the phone's admin password
([provisioning.md](provisioning.md), threat model). A gateway sits in an office, on hardware the
admin may not control. So the gateway does not end TLS: it accepts a TCP connection on its LAN
port (`provisioning_port`, 3377 by default, the same as the server's phones' port) and passes the
bytes through the tunnel unread. On the server the connection goes to the phones' listener in the
same process, `provisioning.PhoneServer`, as if the phone had dialled it: the phone's TLS session
ends at the server, with the server's certificate, and the server checks the phone's device
certificate exactly as it does for a phone that comes directly. Every rule of provisioning.md
holds: tokens, User-Agent, MAC, device certificates, first-contact window, fetch log.

- **The address.** The server sees the connection from the site's address (`fd4e:5042:5853::/48`
  plus the site's number in the next 16 bits, one /64 per site), so the first-contact rules treat a
  site like an office whose phones fetch from one public address. The fetch log names the site.
- **The name.** The phone checks the server's certificate against the host name in its URL. Either
  the office's DNS answers the server's name with the gateway's LAN address (split DNS, HOST-11),
  or the phones' URL names the gateway's address and the phone does not compare the name (Yealink
  does not by default). The site page shows the gateway's address with the SIP port and the
  provisioning URL, once a gateway connected.
- **Plain HTTP** (`provisioning_http_port`, off by default) is passed the same way to the server's
  plain listener, which hands out only the vendors' empty probe files.
- **Firmware.** Phones fetch firmware from the URL in their file. Firmware from the server comes
  through the same relay; firmware from a vendor's site goes directly.

### SIP plug and play on the LAN

With `pnp` on, the gateway joins 224.0.1.75 on the LAN and answers a phone's `SUBSCRIBE` for the
`ua-profile` event the way the server does ([provisioning.md](provisioning.md), SIP PnP), with
the MAC path on the gateway: `https://<gateway LAN address>:3377/provisioning/mac/`. It reports
each phone that asked (MAC, vendor, model, firmware, LAN address) to the server, which lists it
under the site.

## The server's side

### Settings

| Setting | Default | What |
|---|---|---|
| `NEOPBX_SITES_TUNNEL_PORT` | 443 | UDP port of the gateways' QUIC tunnel; 0 turns QUIC off and gateways use the WebSocket |

### The tunnel's port

The server has the UDP port open while there is a site, whether its gateway is paired or not, so also while a
setup code waits (`sites/quicport.go`). Without one, another program such as a reverse proxy with HTTP/3 can
have it.

- A server that has sites opens the port as it starts. It looks into the database for that, and when the
  database does not answer within five seconds, it opens the port anyway.
- The first site opens it before the answer to its creation goes out. The server looks again every ten
  seconds, so a site that came another way counts too.
- It closes 10 to 20 seconds after the last site is deleted, so the last gateway still hears that it is gone.
  A database that does not answer closes nothing, and neither does one that knows no site while a gateway is
  connected.
- When the port cannot be opened, the log, the site's page and Admin home say so, with the program that has
  it where the system tells: the server sees the programs of other users only as root, so on a native install
  it is mostly the user the program runs as, and in a container nothing. The server tries again every ten
  seconds.

A standby that never was the active server has no site in its own database, so it leaves the port alone until
it takes over. A former active server that is the standby now still has its sites there, and holds the port as
long as it does.

A gateway learns the port when it is paired, also while another program has it. It then runs over the
WebSocket, tries QUIC from time to time and moves over by itself. A gateway keeps the port it learned: after a
change of `NEOPBX_SITES_TUNNEL_PORT`, pair the gateways again, or they stay on the WebSocket.

### The store

| Table | Columns |
|---|---|
| `sites` | `id`, `name` (unique), `department_id` (nullable, on delete cascade), `country` (the country of the site's department for emergency numbers and tones, the same on every site of that department, empty for the server's), `emergency_caller_id` (E.164, what emergency calls from phones at the site show, empty for none), `emergency_line` (JSON: `address`, `port`, `user`, `password` sealed with the server's secret, `calls`; empty for none), `enabled`, `settings` (JSON: `sip_port`, `media_ports`, `provisioning_port`, `provisioning_http_port`, `pnp`, `log_level`), `secret_hash`, `code_hash`, `code_expires_at`, `gateway_host`, `gateway_version`, `gateway_arch`, `gateway_lan_address` (from the hello, null until the gateway connected), `paired_at`, `last_seen_at`, `last_address`, timestamps |
| `site_devices` | `site_id`, `device_id` (unique, on delete cascade) |
| `site_phones` | `site_id`, `device_id`, `lan_address`, `user_agent`, `last_seen_at`: who registered through the gateway |
| `site_discovered` | `site_id`, `mac`, `vendor`, `model`, `firmware`, `lan_address`, `last_seen_at`: plug and play |

The connection's live state (connected, transport, round trip, the counters, the last refusal) is
in memory and answered by the status route.

### The API

Reading needs `trunk.view`, every change `trunk.edit` with a scope over every department, the
same as bridges: a site is a line into the server. A site of a department is listed for the
accounts that may see that department. Assigning a device also needs `device.edit` in its
department.

| Route | What it does |
|---|---|
| `GET /api/sites` | The sites with their gateway's state |
| `POST /api/sites` | Adds a site |
| `GET /api/sites/countries` | The server's country and the countries a site can take, with their emergency numbers |
| `GET /api/sites/{id}` | One site |
| `PATCH /api/sites/{id}` | Changes a site, its country and its gateway's settings; a connected gateway gets them at once |
| `DELETE /api/sites/{id}` | Deletes a site; its gateway is cut off |
| `POST /api/sites/{id}/code` | A new pairing code and the install line (step-up for browser sessions) |
| `POST /api/sites/{id}/unpair` | Forgets the gateway: its secret stops working |
| `PUT`, `DELETE /api/sites/{id}/emergency-line` | The line of the site's own for emergency calls (step-up for browser sessions). The password goes in and never comes out |
| `POST /api/sites/{id}/emergency-line/test` | A test call over it to an ordinary number (step-up for browser sessions) |
| `GET /api/sites/{id}/status` | The tunnel: connected, transport, since, round trip, calls, counters, the last refusal; how the site's own line is and its last test call |
| `GET`, `PUT /api/sites/{id}/devices` | The devices that may come through the gateway |
| `GET /api/sites/{id}/phones` | The phones seen there and the phones found by plug and play |
| `POST /api/sites/pair` | The gateway redeems its code; no sign-in |

Audit actions: `site.created`, `site.updated`, `site.deleted`, `site.code_made`, `site.paired`,
`site.unpaired`, `site.devices_changed`, `site.emergency_line_set`, `site.emergency_line_removed`,
`site.emergency_line_tested`.

The tunnel's WebSocket is `/ws/sites`, authenticated by the gateway's secret in the
`Authorization` header; it is not part of the API.

### The command line

`neopbx sites list|countries|show|create|update|delete|code|unpair|status|devices|set-devices|phones|discovered|set-emergency-line|remove-emergency-line|test-emergency-line`;
`neopbx sites update 2 --country AT` gives a site and every other site of its department that country
([neopbx sites](https://docs.neopbx.org/command-line/reference/sites)).

### The console

**Lines › Sites** lists the sites with their department, the gateway's state and version, and the
phones. **Add site** opens a sheet, with the site's **Country** for emergency numbers and tones and its **Emergency caller ID**
([A site in another country](trunks-and-call-rules.md#a-site-in-another-country)). A site's page shows the gateway's state, **Pair a gateway**
(a step-up, then a dialog with the code and the install line), **Own line for emergency calls**, the devices of the site, the phones
seen there and the last refusal, the gateway's settings, **Forget gateway** and **Delete site**.

## The gateway

```sh
neopbx-sbc pair --server https://pbx.example.com --code KQ7M-2XJD-... [--pin sha256:...]
neopbx-sbc run                        # what the systemd unit starts
neopbx-sbc status                     # the state of the running gateway
neopbx-sbc version
```

| Flag or variable | Default | What |
|---|---|---|
| `--state-dir`, `SBC_STATE_DIR` | `/var/lib/neopbx-sbc` | The folder of `state.json` and `line-calls.json` |
| `--lan`, `SBC_LAN_ADDRESS` | found from the route to the server | The LAN address phones use |
| `--status`, `SBC_STATUS_ADDRESS` | `127.0.0.1:5098` | Status as JSON at `/status` and Prometheus metrics at `/metrics`; on the loopback address only unless set |

The gateway's variables start with `SBC_`, not `NEOPBX_`, because they are not server settings
(decision P16).

The log goes to standard error and the journal. It never holds the secret, the pairing code, SIP
passwords or digest responses: SIP messages are logged with `Authorization` values cut, and only at
`log_level = debug`.

### Status and metrics

`neopbx-sbc status` and `/status` answer: paired site, connected or not, transport, since, round
trip, phones, calls, packets and bytes each way, the last error. `/metrics` has
`neopbx_sbc_tunnel_up`, `neopbx_sbc_tunnel_reconnects_total`, `neopbx_sbc_rtt_seconds`,
`neopbx_sbc_phones`, `neopbx_sbc_media_sessions`, `neopbx_sbc_packets_total{direction}`,
`neopbx_sbc_bytes_total{direction}`.

### Install

The console's **Pair a gateway** shows the whole line, with the server's version and address:

```sh
curl -fsSL https://raw.githubusercontent.com/neo-stk/neopbx/main/install/sbc/install.sh |
  sudo sh -s -- --version 0.0.80 --server https://pbx.example.com --code KQ7M-2XJD-...
```

`install/sbc/install.sh` runs on Debian 12 and 13, Ubuntu 22.04 and 24.04 and Raspberry Pi OS
(64-bit and 32-bit). It downloads the gateway of that version for the machine's architecture
(amd64, arm64, armv7) from `ghcr.io/neo-stk/neopbx:<version>-sbc-linux-<arch>` and checks it
against the digest the registry names, or takes a binary with `--from FILE`. It installs it to
`/usr/local/bin`, makes the system user `neopbx-sbc`, writes `neopbx-sbc.service`, pairs and
starts the service. Run again, it replaces the binary and the unit and keeps the pairing.
`--uninstall` removes the gateway and keeps the pairing; `--uninstall --purge` removes both.

The unit (`install/sbc/neopbx-sbc.service`) starts only once `state.json` exists. It runs as
that user with `AmbientCapabilities=CAP_NET_BIND_SERVICE` (for a plain HTTP port below 1024, such
as 80), a private `/tmp`, a read-only system and `StateDirectory=neopbx-sbc` (mode 0700).

`install/sbc/build.sh` builds the three binaries. CI's job "gateway" keeps them as artifacts of
every run and runs `install/sbc/test.sh` on Debian and Ubuntu, on x86 and on ARM; the publish
workflow pushes them to the registry for each version.

### What it runs on

A Raspberry Pi 3B or newer, or any small Linux machine. A call costs the gateway two UDP sockets
and a packet copy each way, and the tunnel one AES-GCM operation per packet, which a Pi 4 does in
hardware-free software at well over 10 000 packets a second; 50 phones with 20 calls at once are
about 2000 packets a second. 3CX gave 20 phones for a Pi in older documents; the gateway has no
fixed limit, and the status counts phones and calls.

## Tests

- `sbc/*_test.go`: frames, the code, SIP reading, SDP rewriting both ways, session ids; which
  messages open and close ports, sound before the answer, a call that rings for minutes, on hold or
  with a change that fails, and who gets a port when all are in use (`calls_test.go`).
- `sites/*_test.go`: the store, pairing (once, expiry, a new pairing cuts the old gateway off), the
  trust rule, the relay against a fake Asterisk socket, the part.
- `sbc/gateway/*_test.go`: pairing against a test server, the state file's mode, reconnect with
  backoff, the media relay, the provisioning relay; and how messages and sound reach a phone, partly
  in a network of the test's own where the system lets it make one.
- `console/sites_routes_test.go`: permissions, step-up, the audit entries, the answers.
- `sites/stack_test.go`: the whole path in one process against a fake Asterisk, over QUIC and over
  the WebSocket: pairing with a pin, registration, a call's SIP and audio, provisioning through the
  gateway with a device certificate the server checks, the tunnel cut and back, a device of another
  site refused before Asterisk; and a phone on TCP whose connection ends during a call.
- `sites/restart_test.go`: the server's end stops, vanishes and comes back, with ordinary calls and calls
  to 112 placed before and meanwhile; a line that stands still for 4, 8 and 16 seconds with a call up; a
  line that loses 30 % each way; a gateway the server refuses.
- `sites/line_test.go`: calls over a line of the site's own after a goodbye, a tunnel that ended and a silent
  server; a line that refuses or says nothing; a server that is back, takes the call and refuses it; what other phones and numbers hear meanwhile; a gateway that starts
  without the server; one that knows no line; the test call. `sbc/gateway/ownline_test.go`: an emergency call during a
  test call, and a phone whose confirmation never comes.
- `sites/ports_test.go`: a phone rings after a stop, a kill and a long break without a new sign-in; a
  port that is taken; who gets a kept port, and how often the row is written.
- `sites/before_test.go`: a call that is up while the server stops or is killed has its sound again both
  ways, over QUIC and the WebSocket, and one of another site or address gets no port.
- `sites/media_ports_test.go`: a call to 112 beside calls that wait, with sound before the answer,
  through a tunnel that breaks while it rings and while it is up; and which phone addresses the relay
  keeps.
- `sites/e2e_calls_test.go` (tag `calls`, run by `.github/test-stack/run.sh`): the server's end in
  the test process next to the sandbox's Asterisk, a gateway on 127.0.0.2 and two phones of the farm
  on 127.0.0.3. Asterisk runs in its own container and cannot reach the office addresses, so the
  tunnel the gateway opens is the only way between them, as through a NAT that lets only outbound
  connections pass. Registration through the gateway; calls from the office to a phone at the
  server, back, and between the two office phones, each with audio checked by frequency both ways;
  the tunnel cut and a call to the office once it is back; a phone of the office that speaks for a
  device of another site, refused before Asterisk; and, once the server is away, a call to 112 over a line of the
  site's own with audio both ways and a hold. The same runs with phones on TCP and a tunnel over the WebSocket.
- `install/sbc/test.sh`: the install script and the unit on Debian and Ubuntu in a container that
  boots systemd.
- `web-ui/e2e/sites/sites.spec.ts`: the pages against the seeded server.
- The contract suite's group `sites`.

## What is not there yet

- Audio between two phones of a site stays in the office (#635).
- Two gateways for one site with failover (HOST-08, #636).
- SIP over TLS between phones and the gateway on the LAN (#637): the gateway has no certificate that
  phones trust for its LAN address.
- Ordinary calls while the tunnel is down: the gateway answers `503`.
- The site's own emergency line when the server is there and none of its lines takes the call (#3243),
  calls that come in on it, such as the emergency service calling back (#3244), and TLS to its device (#3245).
- The apps' own tunnel (CLI-28) and phones that run the gateway (PHN-30).
- A test of the gateway's plug and play answer, and the end-to-end test through a NAT that allows
  only outbound connections (#638).
