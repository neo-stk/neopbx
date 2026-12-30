# The web caller

The web caller is NeoPBX's phone in the browser. This page describes its core: the SIP library
it is built on, the socket that carries its SIP to Asterisk, the short-lived credentials of a web
device, the softphone library, the app people use (`/phone`) and the browser call tests. Push and
installing the app are in [web-push.md](web-push.md), the phonebooks in [phonebook.md](phonebook.md).

```
Chromium, Firefox, Safari                    neopbx-server                       Asterisk
  softphone (web-ui/src/lib/softphone)
    JsSIP  ── wss://<console>/ws/sip ──▶  console/sipws  ── ws://127.0.0.1:8088/ws ──▶ res_pjsip_transport_websocket
    RTCPeerConnection ◀──────────── ICE, DTLS-SRTP, Opus or G.711 ────────────────▶ res_rtp_asterisk (10082-10999)
```

SIP goes through the server, on the console's own origin and certificate. Audio does not: it runs
between the browser and Asterisk's RTP ports with ICE and DTLS-SRTP, and Asterisk transcodes Opus
to the phones' G.711 with its Opus module (`codec_opus_open_source`, decision P28).

The RTP range leaves out UDP port 10080 (decision P85). Chromium and Firefox never send to it
(Chromium's `kRestrictedPorts` in net/base/port_util.cc, which its WebRTC sockets check, and
Firefox's `gBadPortList` in netwerk/base/nsIOService.cpp), so a call whose Asterisk port was 10080
stayed at ICE checking with no sound, about one browser call in 500 with the old range 10000 to
10999. No other port from 10082 to 10999 is on either list. The server refuses a new range that
holds 10080, and Admin Home names a range kept from before.

## The SIP library: JsSIP

The plan asked for SIP.js or JsSIP, chosen by a spike. JsSIP is pinned at 3.14.0 in
`web-ui/package.json`.

| | JsSIP 3.14.0 | SIP.js 0.21.2 |
|---|---|---|
| Maintenance | Released 2026-12-01, the release before on 2026-10-20; commits in the week of this spike; 22 open issues | Last release 2022-10-27; since then only merged pull requests for docs and small fixes; 99 open issues |
| Licence | MIT | MIT |
| TypeScript | Written in JavaScript with hand-written type files that cover the API we use | Written in TypeScript |
| Size | 290 kB minified with sdp-transform, events and debug, 56 kB with Brotli; loaded only by pages that use the web caller | 1.25 MB unpacked package without dependencies; not built here |
| With Asterisk 24 over WebSocket | Registers, calls both ways, re-INVITEs and BYE over the proxied socket, checked by the browser call tests | Not run |
| Hold | `hold()` and `unhold()` send a re-INVITE with sendonly and sendrecv; the far end's hold is reported | Through session description handler modifiers in the application |
| REFER | `refer(target, { replaces })`, with the NOTIFY results as events; 3.14.0 fixed the Replaces tags of an attended transfer from a call the browser took | `refer()` on a session |
| DTMF | RFC 4733 through the RTP sender's `insertDTMF`, or SIP INFO | RFC 4733 through the session description handler, INFO through `info()` |
| ICE restart | `renegotiate({ rtcOfferConstraints: { iceRestart: true } })` | An invite with `iceRestart` in the offer options |
| Reconnect | Reconnects the socket by itself with a growing pause between a minimum and a maximum, keeps calls while the socket is down, and registers again once it is back | `reconnect()` by the application, with a fixed delay and a number of attempts |
| Testing | The adapter is one file (`jssip.ts`) behind the softphone's own port; unit tests replace JsSIP with a stand-in | Would be the same: the port hides the library |

JsSIP is chosen because it is maintained and released now, it already does what the softphone
needs on its own (reconnect, re-registration, keeping calls across a lost socket), and it was
shown to work against NeoPBX's Asterisk in the browser call tests. SIP.js was judged from its
source and its release history, not run against Asterisk. The softphone talks to the library only
through `sip.ts`, so a switch later means one new adapter file.

JsSIP and the packages it brings (sdp-transform, events, debug, ms) are MIT and listed in
[THIRD_PARTY_NOTICES.md](../THIRD_PARTY_NOTICES.md); the build's licence check passes them.

## The socket: `/ws/sip`

`neopbx-server/console/sipws` registers the socket `GET /ws/sip?device=<device_id>` on the
console's port. It answers only an upgrade that:

- comes from the console's origin (or one of `NEOPBX_WS_ALLOWED_ORIGINS`), checked by the socket
  registry. A page over plain http at the server's name is another origin when the request came
  over https or the console's saved address is https at that name;
- carries the session cookie of an active session of an active account, not one that signs in as
  someone else and not one that must set up a second factor first, from an address the console's
  allow list takes;
- asks for the subprotocol `sip` (RFC 7118);
- names a web or client app device of that account on the WebSocket transport that is switched on
  and whose credentials have not run out.

It then opens a WebSocket with the subprotocol `sip` to Asterisk's WebSocket transport on the
address of `NEOPBX_ASTERISK_ARI_URL` (path `/ws`, loopback only) and passes each message on in
both directions. Refusals before the handshake: 401 signed out or credentials expired, 403
disabled or not allowed, 404 not the person's device, 400 without the subprotocol, 503 Asterisk
off or not answering.

What the socket holds a browser to:

| Rule | Limit | When broken |
|---|---|---|
| Message size from the browser | 64 KiB | close 1009 |
| Messages from the browser | 20 per second on average, 60 at once | close 1008 |
| What the browser sends | a CRLF keep-alive, a SIP response, or a request of a method a web caller uses (REGISTER, INVITE, ACK, BYE, CANCEL, OPTIONS, INFO, UPDATE, REFER, NOTIFY, SUBSCRIBE, MESSAGE, PRACK); its header lines end in CRLF and carry From and To once; a request outside a dialog names the device's own user in From, and credentials name the device's user | close 1008 |
| Sockets per device | one; a newer one closes the older (each browser has a device of its own, so this is the same browser after a reload) | close 4000 |
| The session | checked again every 5 seconds; a sign-out, a disabled account, an address the console's allow list no longer takes or the start of signing in as someone else closes the socket | close 4401 |
| The device | checked again every 5 seconds and at once when the device changes; disabled or switched off `ws` closes with 4403, removed closes with 4404 | close 4403, 4404 |
| Asterisk | its side closing or failing closes the browser's | close 1013 |

### Close codes

Every close code of `/ws/sip` in one place. The last column is what the desktop and phone apps do.
The web caller stops on 4000, 4401, 4403, 4404, 1008 and 1009 with their error, takes 4012 as a
server restart ([A call across the network](#a-call-across-the-network)), takes 4013 the same way
but opens its new socket at once and shows nothing meanwhile, closes its own socket
with 4010 when it renews it, and handles every other close as a lost connection: it shows
reconnecting and connects again.

| Code | Who sends it | Meaning | What the client does |
|---|---|---|---|
| 1000 | either side | a normal end: the client leaves, or the server ends the socket for no reason of the client's | the server ends the device's connection to Asterisk (with the keeper too) |
| 1001 | browser or proxy | the page unloads, or lives on without this socket | the server ends the device's calls unless a new socket of it opens within 30 seconds ([below](#what-keeps-a-call-up-across-the-network)) |
| 1001 | server | going away: the server stops, and no SIP keeper holds this device | a lost connection: reconnect, the phone shows reconnecting, calls recover |
| 1008 | server | a message broke a rule | stop, with its error |
| 1009 | server | a message over the size limit | stop, with its error |
| 1013 | server | Asterisk closed its side | a lost connection: reconnect |
| 4000 | server | replaced: a newer socket of the device took over | stop |
| 4010 | client | coming back: the client gives up a socket that stalled and opens a new one at once | the server leaves the connection to Asterisk to the keeper, as at its own stop, for the new socket; without one within 30 seconds the keeper ends it |
| 4012 | server | the server restarts and the SIP keeper holds this device's connection to Asterisk and its registration | reconnect every half second, keep the phone shown as ready for up to 30 seconds, calls stay as they are; a call placed meanwhile waits up to 5 seconds for the socket; an emergency call goes out on a system whose socket is up at once, else waits up to 20 seconds for the first system that can place it, this one included the moment its socket is back |
| 4013 | server | moved: the device had no call, and the server moves it off a SIP keeper an update drains ([#2319](https://github.com/neo-stk/neopbx/issues/2319)) | reconnect at once and register; the keeper parks the old connection meanwhile. A client that takes it as a lost connection comes back later, which works too |
| 4014 | web caller | the page unloads with a call up | the server ends the device's calls unless a new socket of it opens within 5 seconds ([below](#what-keeps-a-call-up-across-the-network)) |
| 4401 | server | signed out | stop, signed out |
| 4403 | server | the device is disabled | stop |
| 4404 | server | the device was removed | stop |

Any other end, a socket dropped without a close frame included, is a lost connection.

Credentials that run out do not close an open socket: calls go on, and the next REGISTER needs
the new password. An open socket counts as activity for the session's idle time, so a long call
does not sign anyone out; the session's absolute end still applies.

Asterisk sees every web caller from the server's loopback address, each on its own connection.
Validate in astconf refuses a trunk whose addresses include Asterisk's HTTP server, so no request
of a web caller can be taken for a trunk's.

Metrics (with `NEOPBX_METRICS_ASTERISK`): `neopbx_asterisk_ws_sockets` (open now),
`neopbx_asterisk_ws_messages_total` and `neopbx_asterisk_ws_bytes_total` by direction,
`neopbx_asterisk_ws_refused_total` and `neopbx_asterisk_ws_closed_total` by reason. `browser` is a
client that left, `heartbeat` one the server dropped because two pings in a row got no answer. The log
names a socket's device when it opens and closes, and why; it never logs a message.

### Across a server restart: the SIP keeper

A server restart or update closes the browser's socket, and the web caller connects again within
seconds. Asterisk keeps the call, but the dialog is bound to the WebSocket connection it came on:
a new connection is a new transport, so Asterisk's requests in the dialog (the far end's BYE, a
hold) would no longer reach the browser. The SIP keeper (`neopbx-server sip-keeper`, package
`sipkeep`) holds that connection instead of the server (#2016):

- It runs as its own unit or container under the server's user, in the server's network
  namespace (it reaches Asterisk's transport where the server would), and answers that user alone
  on its Unix socket (`/run/neopbx-sip-keeper/sock`, mode 0600, checked with `SO_PEERCRED`).
- The socket's checks stay in the server. The server attaches each checked browser socket to the
  keeper by its device and names its owner: the account and the id of its sign-in session. The
  keeper holds the Asterisk connection, the device and that owner, never a session's token. Only an
  attach for the same device, account and session takes a held connection over; any other ends it
  and gets a new one. A second tab of the same browser takes it over and the older tab ends as
  replaced (4000), as without the keeper.
- The server waits at most a second for the keeper and then opens Asterisk's transport itself. It
  attaches only to a keeper that runs as its own user (`SO_PEERCRED` on its side too).
- A second keeper started at the same socket refuses to start while the first answers there; only
  a dead socket file is replaced.
- A browser that leaves (tab closed, sign-out, a broken rule) closes its side normally, and the
  keeper closes the Asterisk connection at once, as before. A server that stops closes its side
  with "going away" (1001), and one that dies just drops it: the keeper then keeps the Asterisk
  connection for 30 seconds, holding Asterisk's messages (at most 64 or 256 KiB), also one whose
  write failed as the server went away. When the server stops, the Asterisk side closes first. The browser's
  reconnect, checked again by the new server, takes the same connection over and gets what waited.
  A browser that does not come back within the 30 seconds ends as before.
- **Calls to an app that is not back yet**
  ([#3247](https://github.com/neo-stk/neopbx/issues/3247)): Asterisk checks every app once a minute.
  A check that falls into the time the app is away gets no answer; Asterisk then calls the app
  unreachable and refuses to dial it until its next check, also after the app registered again. So
  the server asks the keepers as it starts which connections they hold without a client and for how
  much longer (`GET /status?parked=1` on the socket), and until then:
  - A call to such an app waits, and the caller hears ringing. The wait is part of the ring time.
    A phone app that can be woken gets its push at once. An emergency call never waits. In a queue
    an offer that only waited is no missed call. The wait goes on over another restart of the server.
  - As soon as the app's socket is attached again, the server has Asterisk check it (`pjsip qualify`),
    and the app rings. When many apps come back at once, ten are checked every tenth of a second.
  - An app that does not come back while the keeper holds its connection, or does not answer Asterisk
    within 5 seconds of its first check, counts as not registered: the call takes that rule.
  - When Asterisk does not list its contacts after the server connected, the server goes on with what
    Asterisk's events tell. An app they told nothing of may be unreachable, so a call to it waits the
    same way, and the server has it checked once it is back.
  - The app counts as registered meanwhile, in the presence too.

  The server also has an app checked whose line stood still and goes on with the same socket
  ([#3299](https://github.com/neo-stk/neopbx/issues/3299)): it answers a check later than the 3
  seconds Asterisk waits. That happens at most every 30 seconds per socket.

  Desk phones connect to Asterisk directly, so a restart of the server does not touch them.
- `neopbx-server sip-keeper status` prints how many connections the keeper holds (`--json`: also
  its version, its start and whether it drains). An install has two keeper slots, `sock` and
  `sock-b` in the same folder ([#2319](https://github.com/neo-stk/neopbx/issues/2319)). An
  update restarts or recreates the server alone, then starts the new keeper in the free slot and,
  once it answers, drains the keeper in the other (`sip-keeper drain`): that one takes no new
  device and ends once it holds no connection (in Docker it closes its socket and waits idle
  instead, and stays drained across restarts, [install.md](install.md)). The server moves idle
  devices off it (below), so it ends once the last call on it is over. The server attaches a device's socket to the
  keeper that holds its connection, else to a keeper that does not drain, the newest first, and
  to a draining one only while no other answers, which it logs as a warning. A new keeper that
  does not answer leaves the one before taking sockets, and the update says so. A keeper from a
  release before the second slot cannot say which devices it holds and takes no drain. The server
  sends a device to it while the device's connection may still be there: in the server's first
  minute, the reconnects after its restart (the keeper parks a connection 30 seconds from the old
  server's stop, so a minute from this server's start covers those with a margin), and later
  while this server process has the device's socket attached there or parked there within the
  keeper's 30 seconds (a socket the client renews keeps its call). A device that left for real
  (its app quit, the tab closed) or whose park ran out has nothing there and goes to the newer
  keeper. An update that finds a keeper from before the second slot holding nothing replaces it in
  place; the server moves its idle devices once the newer keeper runs (below). The native
  install runs the slots as `neopbx-sip-keeper.service` and `neopbx-sip-keeper-b.service`, the
  Docker install as the containers `neopbx-sip-keeper` and `neopbx-sip-keeper-b`
  ([install.md](install.md)).
- The server moves idle devices off a keeper an update drains, and off a keeper from before the
  second slot while a newer one runs, so the old keeper empties without anyone signing out
  ([#2319](https://github.com/neo-stk/neopbx/issues/2319)). It looks every 10 seconds and moves
  one device at a time, a second apart.
  - **Calm first:** nothing moves within an hour of the server's start, of the engine's last
    connect to Asterisk, or of a call seen in Asterisk's failsafe, nor while the engine is not
    connected. Asterisk's failsafe rings devices with a plain Dial the engine does not see, and an
    emergency call placed in the failsafe is in no journal while the emergency services may call
    back. These checks run again before each single move.
  - **Only an idle device:** the socket is still the device's, no call of the device is up,
    ringing or being set up (the call engine says so, and refuses while it is not connected), no
    SIP request waits for its answer either way (one older than 32 seconds is over), the socket
    carried nothing for 2 seconds, Asterisk accepted the device's REGISTER on this socket, and
    the refresh cannot be due within 5 seconds. Only the first half of the time Asterisk granted
    counts, as JsSIP refreshes at a random point after it. The last emergency call of the
    device, or of any device of its extension, must have ended over an hour ago: the emergency
    services call the number back, which rings every device of the extension.
  - **The move:** the engine hears of it first. Then, under the socket's lock, the server checks
    that the socket is still idle and marks it moved, so no message of the client reaches
    Asterisk after that check. A request that came in between stops the move. It closes the
    device's side of the old keeper as going away (1001), so the keeper parks the connection and
    the registration stays, and the client's socket with 4013. A client that knows 4013 (the web
    caller, the apps since #2416) opens its next socket at once and sends a request it had no
    answer to again on it, as after 4012. The next socket goes to the newer keeper and registers
    there, which replaces the old contact (one contact per device). Asterisk's answer reaches the
    client first, then the engine hears the move ended.
  - **Calls meanwhile:** a call to the device waits in the engine until then, at most 5 seconds
    for each call, and then rings on the new contact, or on the old one when the move did not
    finish. The wait takes nothing from a ring group's, a queue's or an extension's ring time:
    their timer starts when the dial goes out. A dial of an emergency call never waits: it goes
    to the old contact at once, and the client goes back to the old keeper, which hands it over.
    A call that becomes an emergency call sends its waiting dials out at once.
  - **A move that fails:** a client that comes back late still goes to the newer keeper within the
    old keeper's 30 seconds, unless a call went to its old contact meanwhile; then it goes back to
    the old keeper, which hands the call over. When Asterisk does not accept the REGISTER on the
    new keeper within 5 seconds, the server closes that socket with 4013 too, so the client comes
    back to the old keeper while its connection is parked there, unless the socket carries a call
    (an INVITE went either way, a request other than the REGISTER waits, or the engine has the
    device in a call): an INVITE needs no registration, and such a call stays. Either counts as a failed move,
    tried again after 10 minutes, then after 30, and then not until the server's next start,
    which the log says once.
  - Nothing on the socket dies with the move: the web caller and the apps keep no subscription or
    session timer on it, the keep-alives and Asterisk's OPTIONS go on the new socket, and a
    transfer's NOTIFY only comes during a call, which does not move. The server logs `moving it
    off the SIP keeper at <socket>`, then `moved to the SIP keeper at <socket>` or `moving it off
    the SIP keeper at <socket> failed (<why>)`.
- Both sides log each socket under a number, so one that hangs shows where. The keeper logs
  `device <id>: socket <n> attached`, then how long Asterisk took (`connected to Asterisk` or
  `took over the held connection`), the first message to and from Asterisk, a write to Asterisk
  that took over a second, and `the server side ended (<code>)`. The server logs
  `socket open (#<n>, attached to the SIP keeper in <ms>)`, the first message each way, and a
  close that the keeper or Asterisk took over a second to answer. An attach with `attached` and
  nothing after it waits for Asterisk's transport; one without its first message from Asterisk
  waits for Asterisk's answer.
- A server that stops closes the socket of each device the keeper holds with 4012 and every other
  socket with "going away" (1001), all at once, and waits at most half a second for the answers.
  The desktop and phone apps take 4012 as a restart: they open their socket again about every
  half second, keep the phone shown as ready for up to 30 seconds (the keeper's time), and only
  then show it as reconnecting. A 1001 is a lost connection to them. A final close (4000, 4401,
  4403, 4404) or a refused sign-in during those seconds ends the wait at once. Their log says
  `sip_step serverRestart` ([#2311](https://github.com/neo-stk/neopbx/issues/2311)).
  They take 4013 (moved to a newer keeper) the same way, with the first new socket at once, so
  the person sees nothing ([#2319](https://github.com/neo-stk/neopbx/issues/2319)).
- An app whose new socket gets no answer to its first REGISTER within 6 seconds (12, 24, then 48
  after each such stall) gives it up with 4010 and opens another at once, so the keeper keeps the
  device's connection to Asterisk for it. It never does while a call is up.
- In the desktop and phone apps, a call goes on while their socket is down in a restart, a
  ringing one too: its answer comes on the new socket. What the person does meanwhile waits for
  that socket and goes out on it, hang-ups first
  ([#2324](https://github.com/neo-stk/neopbx/issues/2324)):
  - A hang-up ends the call in the app at once. Its BYE (a ringing call's CANCEL, a declined
    call's refusal) has no time limit while the app runs, and moves to any new socket, also one
    the app opens itself after a network change. When the restart's 30 seconds pass without a
    socket, or the connection was lost without a restart, the app says the other side may still
    be connected, and once the hang-up goes out it says so.
  - The app does not stop while a hang-up waits: off the screen it stays awake for up to two
    minutes (on a phone the system may suspend it sooner; the hang-up then goes out when the app
    runs again), and a sign-out waits up to 5 seconds. On a computer, every way to quit waits up
    to 5 seconds and then asks, saying the other side may still be connected: Quit in the tray,
    closing the window (also without a tray) and quitting for an update, which waits. A hang-up
    given up at a stop is said as such.
  - An answer, hold, resume, key or transfer waits at most those 30 seconds. One that cannot go
    out leaves the call as it was and the app says it did not go through; a call whose answer
    could not go out ends and never shows as connected. One of a call hung up meanwhile is dropped.
  - A ringing outgoing call whose server does not come back within 30 seconds ends as a failure
    (an emergency number says it was not placed), and its CANCEL goes out on the next socket. An
    answer that still comes, also after a later failed attempt or for a call cancelled in the
    restart, gets its ACK and BYE.
  - A call that rings, here or there, while the app gives up its socket itself (a network change)
    keeps its dialog: the app closes the old socket with 4010, so the keeper keeps Asterisk's side
    for the new one, and the answer or the caller's hang-up comes there. A call placed here with no
    answer at all for 3 minutes ends with its CANCEL
    ([#2370](https://github.com/neo-stk/neopbx/issues/2370)).
  - What the server sends while the app has no network is lost with the old socket. So once the app
    is registered again, it reads the person's own calls while a call rings here. One the server
    listed before and that two reads in a row miss ends here as missed
    ([#3346](https://github.com/neo-stk/neopbx/issues/3346)). An empty list counts only after 15
    seconds in which every read was empty, none failed and the socket stayed the same: a server that
    just started may not know its calls yet. Nothing is read while the server restarts. An emergency
    call, and one that may be the emergency service calling back, rings until the server ends it.
  - An emergency number that rings while its socket is down says after 5 seconds that it may not
    have gone out and to use another phone if possible, until the socket is back or "not placed"
    replaces it. Emergency notices stay until closed; other notices wait behind them.
  - An answer's 200 OK is sent again until its ACK comes, and after 32 seconds without one the
    call ends with a BYE and the app says the answer did not go through.
- The Helm chart runs no keeper, so on Kubernetes a server restart ends the web callers' calls.
- Without a keeper at its socket the server opens Asterisk's transport itself, and a restart ends
  the web callers' calls. Guests of the website widget (`/ws/widget-sip`) always go straight to Asterisk.

## Credentials of a web device

`POST /api/webcaller/credentials` requires the person's own browser session. An administrator
using Sign in as cannot use it (403 `not_while_impersonating`), and the web caller says that this
browser cannot make or take calls then, without Try again. It answers the device's SIP user `dev-<device_id>`, its password, the
extension, the display name, the device's name and its client's kind, the host for SIP URIs and
when the password stops working. Every browser, desktop app and phone app install is a device of
its own: the client sends its kept client id (`client_id`, `client_kind` as `web`, `desktop` or
`mobile`, and the computer or phone model in `client_name`), and the server finds that client's
device or makes one (`kind = web` for browsers and desktop, `kind = app` for phone apps, both on
`transport = ws`), up to `NEOPBX_OWN_DEVICES_MAX` per person ([own-devices.md](own-devices.md)). While
more than half of the password's time (12 hours) is left the same password comes back; otherwise
the server makes a new one, writes the audit entry `webcaller.credentials_issued` and the old one
stops working. The softphone asks again when 40 % of the time is left.

The audit log shows `webcaller.credentials_issued` under the extension's department. A new
device with a client id also gets a `device.client_added` entry there. The server saves the
change and its audit entries together. Reusing the same login adds no entries. The phone app's
`POST /api/app/sip-credentials` writes `app_session.sip_credentials_issued` and, for a new device,
`device.client_added` under the extension's department too.

The login works only through the server's socket. The endpoints of web and app devices take SIP
requests only from the addresses the server connects to Asterisk from (the loopback addresses), so
the same user and password over UDP, TCP or TLS from anywhere else get 403, also from a client
whose session ended while its password still had time left.

The route and the socket get web devices from the interface `sipws.Devices`. The server gives
them core calling's store (`calling.Store.IssueWebCredential` and `WebDevice`, wired in
`console.New`); `MemoryDevices` stands in for the browser call tests, which write Asterisk's
configuration themselves. What the store does (#214):

- `Issue(ctx, accountID, client, audit)`: find the account's extension and its web device (kind `web`,
  transport `ws`), and make one named "Web caller" when there is none. With more than
  `sipws.ReuseAbove` left on the current password, return it with `Issued` false. Otherwise store
  a new random password, sealed, with `credential_expires_at` = now + `sipws.CredentialTTL`, in
  one transaction, and return it with `Issued` true. `ErrNoExtension` without an extension,
  `ErrDisabled` when the device or the extension is switched off.
- Return only once Asterisk has the new password: apply the configuration through
  `pbx.Service` and wait for the reload, so the browser's REGISTER right after the answer works.
- `Device(ctx, accountID, deviceID)`: `ErrNotYours` unless it is a web device or a client-owned app
  device on the WebSocket transport of the account's own extension, `ErrDisabled`, `ErrExpired`
  after `credential_expires_at`.
- A job gives every web and client app device whose credentials ran out a new random password
  nobody receives, and applies the configuration.

## Asterisk's side

A web device is an endpoint with `webrtc = yes`, which in Asterisk 24 turns on `rtcp_mux`,
`use_avpf`, `ice_support` and `use_received_transport`, and sets `media_encryption = dtls`,
`dtls_auto_generate_cert = yes`, `dtls_verify = fingerprint` and `dtls_setup = actpass`. Its
codecs are Opus first, then G.711. Its endpoint names no `transport`: the connection is the
WebSocket it registered over, and Asterisk finds it from the contact, which it rewrites to the
socket's address itself. With `transport = transport-ws` forced, every request Asterisk starts
(a call to the browser, a qualify OPTIONS) fails and the device shows as unavailable. It sets
`from_domain = neopbx.invalid`: otherwise Asterisk puts its host name into the From of what it
sends the browser, and a host name that starts with a digit, as a container's does, is not a valid
SIP host; JsSIP drops such a request without an answer, so the qualify fails and calls to the
browser never ring. The aor keeps one contact and replaces it on a new registration, and Asterisk
removes the contact when its WebSocket closes. Asterisk pings each WebSocket with a double CRLF
(RFC 5626) and the browser answers with one; the socket lets both through. See
[asterisk-config.md](asterisk-config.md).

### What keeps a call up across the network

A call has two paths: its signalling over the socket (browser, `/ws/sip`, Asterisk's WebSocket
transport) and its audio over ICE between the browser and Asterisk's RTP port. Either can break
while the other goes on. What Asterisk does, and what NeoPBX sets for it:

| Setting on a web device's endpoint | Value | Why |
|---|---|---|
| `rtp_timeout` | 45 | Asterisk hangs up a call from which it read no packet on any of its streams for this long: a tab that was closed or a laptop that went to sleep. Every packet counts, not only audio and video: a browser or an app that is muted and sends no sound still sends ICE checks and RTCP reports every few seconds, as long as its connection exists. The web caller restarts ICE within 30 seconds of a network change, so a call that recovers is never hit. Without it such a call stayed up on Asterisk's side until the far end hung up. |
| `rtp_timeout_hold` | 300 | The same on hold. The browser keeps sending audio on hold, but the far end may hold a call for long. After a hold the 45 seconds count from the resume. |
| `timers` | `no` | The web caller never asks for session timers. With them Asterisk may send its own refresh re-INVITE, and one that meets a socket that is reconnecting ends the call. Liveness comes from `rtp_timeout` and the socket instead. |

What happens when the socket closes and the client may come back:

- The proxy closes Asterisk's side of the connection; Asterisk removes the device's contact, so a
  new call to the person rings their other devices (or fails over) until the browser registers
  again. The call's dialog stays: Asterisk does not hang up a call because its transport closed.
- The browser opens a new socket and registers (JsSIP registers for 300 seconds and refreshes
  before; Asterisk's aor takes it). Then it sends a re-INVITE with an ICE restart in the call's
  dialog over the new socket. The re-INVITE is a target refresh: Asterisk takes the new contact as
  the dialog's target, so its requests in the call (a BYE, a re-INVITE for hold) go over the new
  socket from then on. Each socket is its own connection to Asterisk; there is no connection to
  reuse, and none is needed.
- A request Asterisk sends while the socket is down (the far end hangs up) fails; Asterisk ends
  its side, and the browser's re-INVITE later gets 481 and the call ends as `network`.
- The audio does not use the socket and keeps running where its path still works.
- After the ICE restart Asterisk sends to the address ICE chose. The server follows the call's
  sound to the browser's new address once a packet from there passed its signature check
  (DTLS-SRTP), also after minutes of a muted microphone, and a packet counts once
  (`docker/asterisk/signed-source.patch`, #3314). On a phone or line without DTLS-SRTP a new
  address counts at the start of the call and after a re-INVITE.

A client that is gone can no longer send its BYE, so the server ends its calls
([#1834](https://github.com/neo-stk/neopbx/issues/1834)): the call engine hangs up what the device
placed or answered, and the far side hears the end instead of 45 seconds of silence. A call that only
rings there is left to ring on the person's other devices, and an emergency call is never hung up
this way: it stays up as long as Asterisk keeps it. When the server hangs up:

- At once, when it closed the socket with a final code: the session ended (4401; signing out in
  another tab is found by the check every 5 seconds), the device was disabled or removed (4403,
  4404), a broken rule (1008, 1009). The web caller and the apps end their calls on each of these.
  A call it dialled just before may not be with the call engine yet: the engine gets the Call-ID of
  each INVITE nobody answered and hangs the call up as soon as it arrives
  ([#2599](https://github.com/neo-stk/neopbx/issues/2599)). A device on an emergency call is the
  exception, see [below](#an-emergency-call-when-the-device-or-the-session-ends).
- After 5 seconds without a new socket of the device, when the web caller closed with 4014: its page
  unloads with a call up (the tab or the window closed, a reload).
- After 30 seconds without one, when a browser's socket closed with 1001. That is no proof that the
  page is gone: Firefox closes a page's sockets with it when a link or a redirect turns into a
  download, and Caddy closes every socket with it when it reloads its configuration. Such a page
  connects again within seconds and its call goes on. Firefox also sends 1001 instead of 4014 at a
  reload, since it closes the socket before the page can.

A reloaded page cannot take its call back. The call stays up until `rtp_timeout`, and the person can
take it on another of their devices meanwhile ([own-devices.md](own-devices.md)).

A socket that drops without a close (the network, a browser that crashed), a renewed one (4010), one
a newer socket replaced (4000), a server that stops and a move to another keeper (4013) end no
call. Neither does a browser's 1000, since the web caller hangs up itself before it, nor an app's
1001. Without the call engine's link to Asterisk `rtp_timeout` ends the call, as before.

The registration's `qualify_frequency` of 60 seconds finds a browser that went away without
closing its socket; `remove_unavailable` then drops the contact. When a device's socket is back and
Asterisk calls it unreachable, the server has Asterisk check it at once instead of up to a minute
later, so it rings ([above](#across-a-server-restart-the-sip-keeper)).

### An emergency call when the device or the session ends

Whoever is on an emergency call keeps it until they or the emergency service end it, also when their
device is removed or switched off meanwhile, their extension goes to somebody else or their session
ends ([#2840](https://github.com/neo-stk/neopbx/issues/2840)). The server and the client each hold
it:

- The call engine remembers which devices were on an emergency call, for the hour in which the
  emergency service may call back (`engine.EmergencyDevices`). A call that may be the call back
  (`Call.MayBeCallBack`) rings such a device at its old extension, next to the devices the extension
  has now (who rings: below). The device can call an emergency number again and nothing else, and it hands no call on.
  Once the extension is somebody else's, the calls of such a device belong to no extension: the new
  holder does not have them in their live calls or call log, and cannot end or take them.
- The socket stays open for a device that was removed or switched off until that hour is over, and
  for one whose session ended until the call is over (`console/sipws/emergency.go`). The same session
  gets it back after a lost connection or a restart of the server. The socket then carries the calls, their requests and the
  registration; any other new request, and a new call after the session ended, gets 403. It carries no
  state of other phones or of the mailbox any more, no call is handed on over it (REFER), and only
  the calls it is kept for are renewed. The other calls of a device whose session ended end at once,
  and again at each check, so one that rang then cannot be answered over it
  ([#2598](https://github.com/neo-stk/neopbx/issues/2598)); those of a removed device end when the
  emergency call does. A call that may be the emergency service calling back counts as the emergency
  call here (`engine.EndOtherCalls`); closing the tab ends it like every other call.
- The endpoint stays in Asterisk's configuration for as long, so the registration does too
  (`pbx/emergency.go`). It has no mailbox and may subscribe to nothing, and Asterisk ends the
  subscriptions it had at once (`docker/asterisk/end-subscriptions.patch`, from level 3 of the
  build, [asterisk-build.md](asterisk-build.md)): a last NOTIFY without a state, and a refresh is
  refused.
- The web caller and the apps end no emergency call for a final close or refused credentials. They
  stop calling with their error, leave the call its audio, and end for good once it is over.
- Nothing but that call outlives the session, whoever ended it: the person with Sign out or Sign out
  everywhere, an admin, or its time. The web caller shows the call alone, with Mute and Hang up
  (`lib/shell/session-over.svelte.ts`, `lib/caller/EmergencyOnly.svelte`), and goes to the sign-in
  after it. The person's other calls end, a call that rings goes on ringing on their other devices
  only, and no new call goes out. A call the server says may be the emergency service calling back
  stays too.
- At the person's own Sign out the server marks the session as ending (`sessions.ending_at`) when one
  of its devices is on such a call: from then on it answers every request as signed out, in every
  tab, but for the call's phone socket, that socket's credentials and the sign-out itself. So a lost
  connection comes back as ever. The server ends the session by itself: with the socket once the call
  is over, or two minutes after the socket went, as with a browser that was killed, also when the
  server started since (`console/sipws/ending.go`). After every other end the hang-up reaches the
  server over the socket it kept; when that connection is lost, the audio goes on, and Asterisk ends
  the call once it hears nothing.
- The browser asks before the page is closed or loaded again, which takes the call from the page. The
  apps do the same ([mobile.md](mobile.md)).

All of it holds over a restart of the server
([#2854](https://github.com/neo-stk/neopbx/issues/2854)). While an emergency call runs and for the
hour after it, the setting `emergency.kept_devices` holds the devices that were on it: what the
engine remembers, the endpoint with its SIP password, the sign-in that may open the socket and the
app's push registration (`pbx/emergency_memory.go`). It is sealed with the server's secret like
every SIP password, and it is in the database, so a standby has it as far as the backup it takes
over with goes. A start reads it before the first configuration is written. Once the hour is over
the endpoint, the right to the socket and the setting go within a minute, also when the server
starts only then.

Who rings when the emergency service calls back the number the call showed, and that number leads to
the extension the person called from
([#2858](https://github.com/neo-stk/neopbx/issues/2858),
[#2870](https://github.com/neo-stk/neopbx/issues/2870)):

| Since the emergency call | Rings |
|---|---|
| Nothing changed | Every device of the extension, whatever the status says |
| The device was removed or switched off | The device that called, and what the extension has now |
| The extension is somebody else's, the person has another one | The device that called, every device at the person's new extension, and the new holder's devices |
| The extension is somebody else's, the person has none | The device that called, and the new holder's devices |
| The extension is somebody else's, who is on an emergency call now | The person's devices as above, and nothing of the new holder's |
| The extension was deleted or switched off | The device that called, and every device the person has at another extension. When nobody answers, the call goes where the number leads now |
| The person's account was switched off, or they signed out on that device | The extension's devices. The app or browser that called keeps its connection for the emergency call alone, and nothing wakes it later |

The devices at the person's new extension say which extension the call came in for
([#2881](https://github.com/neo-stk/neopbx/issues/2881)), and nothing about an emergency: `called` of
`GET /api/me/calls` has its number, which the web caller, the desktop app and the phone app show as
"Incoming on 201", and desk phones and the phone app get "For 201" with the caller's name, in the
server's language (`engine.Config.CalledForText`).

A device that called and is not connected rings only when it is a phone app that takes a wake
([mobile.md](mobile.md#push)). A decline on one device speaks for the devices of that extension
alone, so the new holder cannot decline for the person who called, and neither end nor send away the
call while it rings them (hang up, Send to voicemail, a phone's forward key). A device that was taken
away sends no call on. A deleted extension's number counts as its own when it leads nowhere else and is
the number the emergency call showed. When an extension changes hands,
its web callers, its apps and the softphones an administrator set up count as removed when they were
on an emergency call within the hour: the previous person's login leaves with them, and the
extension gets a new softphone like the old one, with its own login. A desk phone stays with the
extension and rings as its new holder's. Queues follow nobody to a new extension.

## The softphone library

`web-ui/src/lib/softphone` is framework-free TypeScript; one Svelte state module sits on top.

| File | What it is |
|---|---|
| `types.ts` | The states, errors, end reasons and the snapshot pages read |
| `sip.ts` | The port to a SIP library, and `dialTarget` |
| `jssip.ts` | The port on JsSIP |
| `media.ts` | The port to the browser's media: microphone, devices, speaker, tones |
| `owner.ts` | One owner across tabs |
| `quality.ts` | Call quality from `getStats()`: the stretch between two readings, the score, the summary ([call-quality.md](call-quality.md)) |
| `diagnostics.ts` | A call's connection in words for the console: states, candidate pairs |
| `softphone.ts` | The state machines of registration and calls |
| `softphone.svelte.ts` | `SoftphoneState`: the snapshot as `$state` |
| `browser.ts` | The real dependencies: the credentials route, JsSIP, media, the tab lock |
| `labels.ts` | The language key and status tone of every state |
| `client.ts` | The client's kept id and kind, sent with every credentials request |
| `owncalls.ts` | The person's calls on all their devices: take and move ([own-devices.md](own-devices.md)) |

```ts
const phone = new SoftphoneState(browserSoftphoneDeps());
phone.start();                       // waits for the tab lock, then registers
const id = await phone.phone.call('202');
phone.phone.hold(id);
phone.snapshot.calls;                // what the page shows
```

Every state has a name a page turns into text with `labels.ts`:

| | States |
|---|---|
| Registration | off, other_tab, fetching_credentials, connecting, registering, registered, reconnecting, failed |
| Call | dialing, ringing_out, ringing_in, connecting, active, held, remote_held, recovering, ended |
| Microphone | unknown, asking, granted, denied, unavailable |
| Error (`SoftphoneError.code`) | no_extension, device_disabled, device_removed, signed_out, replaced, registration_refused, unsupported_browser, microphone_denied, microphone_unavailable, network, emergency_unavailable, device_limit, server |
| End of a call | local, remote, busy, declined, not_found, unavailable, no_answer, answered_elsewhere, transferred, moved, network, microphone, failed |

What it does:

- Registration: fetches the credentials, opens the socket and registers. A refused credentials
  request stops with its error; a server that cannot be reached is tried again with a growing
  pause. Close codes 4401, 4403, 4404, 4000 and 1008 stop it with their error; any other loss
  reconnects (JsSIP's pause grows from 1 to 30 seconds), and after two failed connects in a row it
  asks for the credentials again, which tells a sign-out from a network problem. A refused
  REGISTER takes a new password once.
- Calls: several at once. Placing or answering a call holds the current one; `switchTo` resumes
  one and holds the others. Hold and resume are re-INVITEs; the far end's hold shows as
  remote_held when it sends one.
- Mute disables the microphone track, so every call sends silence; a microphone opened while muted
  stays muted. Every call is muted in JsSIP too (`SipSession.setMuted`), because JsSIP turns the
  sender's track on again when a hold ends or a call renegotiates unless it knows the call is
  muted.
- Each call sends its own clone of the microphone track (at the call's start, at the answer and at
  a device change), stopped when the call ends. A call's track is on only while that call is
  neither muted nor on hold, either side: a call on hold sends no microphone audio while the person
  talks on another, and holding one call never silences another.
- Keys go out as RFC 4733 events. A browser does not hand received RFC 4733 events to the page.
- Blind transfer (REFER) and attended transfer (REFER with Replaces of the consultation call);
  both calls end as transferred when the far end reports success. Asterisk may hang up the
  transferred call before its NOTIFY of the success arrives, so a hang-up from the far end after
  it took the REFER (202) ends the calls as transferred too
  ([#2492](https://github.com/neo-stk/neopbx/issues/2492)).
- Sign-out: the server closes the socket with the session, so the web caller first hangs up its
  calls and waits until Asterisk answered the BYE or CANCEL, at most 5 seconds; a call ringing
  here is left to ring on the person's other devices
  ([#1834](https://github.com/neo-stk/neopbx/issues/1834)). An emergency call stays
  ([above](#an-emergency-call-when-the-device-or-the-session-ends)). Signed out in another tab, by the server
  or by closing the tab, the server ends them ([above](#what-keeps-a-call-up-across-the-network)).
- Decline answers a ringing call with 603 Decline, which declines it on every device of the person;
  a call another device answered or declined ends as answered_elsewhere, so it is no missed call.
- A call that rings with the header `X-NeoPBX-Take` of a call this device asked to take
  (`expectTake`) is answered at once; a call that moved to another device ends as moved.
- Noise suppression: the browser's, on by default. The switch under the microphones in the call's
  Audio sheet opens the microphone again with it off or on, also during calls, and the browser
  keeps the choice ([#671](https://github.com/neo-stk/neopbx/issues/671)).
- Audio devices (`devices.ts`): the microphone, the speaker and where it rings are chosen in
  Settings, Sound, and under Audio during a call, also in the mini window and in a meeting. The
  choice counts at once: the microphone's track is replaced without a re-INVITE, the speaker and the
  ringing device change with `setSinkId` where the browser has it and lists speakers
  (`can_choose_speaker`). The browser keeps each person's choice for their next calls and meetings;
  a guest's in a meeting ends with the page.
  - The first entry is the system's default. It follows when the system gets another one.
  - A chosen device is found by its id, or by its name when the browser gave it another id. While it
    is away the call goes on with the default and the page says so (`device_gone`). It comes back by
    itself.
  - A microphone that fails to open is replaced by the system's default and then by any other one. It
    is tried again with the next call.
  - Once the browser may use the microphone, a call goes out, or is answered, after 0.3 seconds with
    silence and gets its microphone when it opens. The chosen one has 1.5 seconds before the next one
    is asked too, 0.3 on an emergency call, which has one within its second. The first to open is taken,
    and the chosen one when it comes later.
  - Firefox says that it may use the microphone from the first answer on, and still asks for every
    other one, so there its word does not count. It opens a microphone without a question while the
    page records from it and for an hour after; the page counts on half an hour. Beside one that may
    still open, an ordinary call asks for none that brings up a question.
  - Firefox shows one question at a time and holds back every other microphone meanwhile. An emergency
    call takes one that needs no question first, and asks for the chosen one beside it.
  - Where a question can be open, an ordinary call waits 10 seconds for the answer and then goes out
    with the note that no microphone is there. An emergency call goes out within its second and asks
    for the next microphone every 3 seconds.
  - A microphone picked during a call has 5 seconds. Until it is open every call, a new one too, has
    the one before, and the list says which one is opening (`microphone_opening`). It takes the place
    of one that may never open.
  - Windows lists a Bluetooth headset twice, for music and for calls. Only the one for calls is listed.
  - The ringing volume counts from the next ring on.
- Tones: ringback (the German one, 425 Hz, 1 s on, 4 s off) while a call rings without early
  media, and a ring tone on the chosen device. Both are generated with Web Audio; no sound files.
- Only the current call is heard and hears the person, and beside it an emergency call, always. The
  others that are up are on hold. One that still rings out can't be, so its sound (an announcement,
  the far end's ringback) and its microphone are off here while the person is in another call. When it
  answers, it waits on hold.
- An emergency call goes on hold only by the person's own Hold on it. Dialling, answering, resuming
  and switching to another call beside it ask first (`Softphone.askBeside`,
  `lib/caller/EmergencyQuestion.svelte`). Staying has the focus, Escape stays, and until the yes nothing
  goes out and the other call rings on or stays on hold. After the yes both calls have microphone and
  sound. The emergency call stays the current one, in the bar with its Mute and Hang up; the other one
  has its own Mute, Hold and Hang up in the row under it, and comes back from hold without another
  question while the same emergency call lasts. The question stands among the calls and covers
  nothing, in the mini window under the call, so the emergency call can be hung up meanwhile.
  - An emergency call that still rings counts too. Another emergency number asks nothing while the first
    one rings. Once it is answered it asks, and takes the place of an open question.
  - When the emergency call ends while the question is open, a call the person answered is answered.
    Nothing is dialled, resumed or switched by itself.
  - While an emergency call is up, Mute counts for one call alone, so muting another call never mutes the
    emergency service. Each call shows its own (`muted` in the snapshot). A new call taken beside it is
    heard, also when the person had muted themselves in a call before. One they come back to stays muted
    when it was.
  - When it ends, the call the person talks in takes the bar, before one on hold.
  - When the server says that a call is one with the emergency service and it takes another one's place in
    the bar, Mute and Hang up rest there for half a second: a click a moment before was meant for the other.
  - The desktop app asks a page to hold its call for one on another phone system. For an emergency call
    the page refuses and reports its state again, whose `emergency_call` says that there is one
    ([apps.md](apps.md)).
  - A call that rings beside an emergency call gives one quiet sign, and rings once that one is over.
  - With a loudspeaker the emergency service may hear the other caller, where the computer does not
    cancel the echo. A headset avoids it.
- The microphone is opened only for a call and closed with the last one, so the browser's
  recording mark goes away. `requestMicrophone()` asks ahead and closes it again. One request is
  open at a time: a call, an answer, a turn-on or a change of microphone while the prompt is open
  shares it, so no second stream is left open after the calls.
- An emergency call is never refused for the microphone (P84, P84a). It waits at most a second for
  the microphone; when the browser blocks it, has none or leaves its prompt open, the call goes out
  with a silent track that sends packets from the first moment (`Media.silence()`: a constant
  source at 0 into a Web Audio destination, in an audio context of the call's own), so a key
  pressed on the call reaches the far end. The call's own click lets the context run under the
  browser's autoplay rules; a call placed without a click on the page (the desktop app's tray, a
  `tel:` link) starts sending at the next click or key press, and the desktop app lets audio start
  without one (P84b). The microphone joins the call when the person allows
  it, or with `turnOnMicrophone(id)` or a change of microphone, without a re-INVITE; the silent
  track and its context end then, or with the call. A microphone allowed after the call ended is
  closed at once. The call's `microphone_off` stays until the far end can hear the person (the
  microphone is on the call and the call is neither muted nor on hold); `microphone_missing` says
  the microphone is not on it yet. When turning it on fails, the call screen says why: the browser
  blocks it, there is no microphone, or another program uses it (`SoftphoneError.microphone`).
  Whether a number is an emergency number the server says: while
  the microphone opens, the softphone asks `POST /api/emergency/check` (`neopbx emergency check`),
  which reads the number as the call engine does for the person at this device, with their
  department's outside lines (`9112`) and the country of the device's site (`144` at an Austrian
  site). A call that gets its microphone does not wait for the answer. The server's answer within
  the second decides; without one (no answer in time, an error) the softphone reads the number
  itself (`softphone/emergency.ts`): the server's list from `GET /api/emergency/numbers`, a run of
  `#` as the send key, any number of codes that hide or show the number before it, France's 3651
  only on a French server; without the list every country's numbers count (P90). Any other number
  is still refused without a microphone.
- An emergency number in a form that is no SIP target and that the number field refuses (a pause
  or tones after it, an extension written down, a plus after more than one code: `112p4`,
  `112 ext 5`, `112,1`, `#31#*31#+49112`) goes out as the bare emergency number, as the server would
  place it (`Softphone.dialTargetOf`, P158a (5)). Any other such text is still no number. The
  softphone's reading is tested against every string of `numbering/testdata/emergency_readings.json`
  (`emergency-readings.test.ts`).
- No call leaves without the registration. While the connection is down (after the page was
  registered once, until it is registered again, or failed), an emergency number on the dial pad,
  in any form `call()` takes (`112p4` too), says at once that this phone can't call the emergency
  services and to use another phone, the web caller connects again right away, and the dial pad
  says when calls go out again; `call()` refuses it with `emergency_unavailable` (#1904). The
  desktop app runs the web caller and does the same.
- Quality: every two seconds per call from `getStats()`: loss, concealment, jitter, round trip,
  bitrate and codec, with a score on the MOS scale, a level and the main reason; a summary to the
  server when the call ends ([call-quality.md](call-quality.md)).
- Recovery ([below](#a-call-across-the-network)).
- One owner across tabs: the tab that holds the Web Lock `neopbx-web-caller` registers, rings and
  plays calls; the others show other_tab and take over when it closes. A tab can ask for it with
  `takeOver()` over a BroadcastChannel; the owner lets go only when it has no call. A shared
  worker cannot own the phone, because WebRTC and the microphone exist only in a page.

### A call across the network

A call from the web caller survives a socket that drops, a network that changes under it (Wi-Fi to
cable or mobile, a VPN that goes up or down, sleep and wake) and a transport that stalls.

- **The socket drops.** Answered calls become `recovering` (`recovering_since` in the snapshot)
  and the registration `reconnecting` (`reconnecting_since`). The audio keeps its own path. While a
  call waits, the softphone tries a new socket every two seconds and drops an attempt that hangs
  longer than four, so it is back within a few seconds of the network; without a call JsSIP's own
  pause applies (1 to 30 seconds). Once registered again each call sends a re-INVITE with an ICE
  restart over the new socket.
- **The network changes.** The browser's `online` event, a change of `navigator.connection`, or a
  timer that fires far too late (the machine slept) drop the socket at once, even if it still
  looks open, and the calls recover over the new one with an ICE restart.
- **The transport stalls.** Every second the softphone reads each answered call's statistics. A
  recovery round starts only when the transport is in trouble (not on hold here): ICE changes to
  `disconnected` or `failed`, or the selected candidate pair receives neither STUN consent
  responses nor any bytes at all (RTP and RTCP together) for ten seconds, never on missing audio
  packets alone. Silence from a muted or held far side, silence suppression or a voicemail
  recording therefore does not disturb the call. When a stall triggers, the softphone logs the
  connection (candidate pairs, ICE and DTLS states) to the browser's console, drops the socket when
  no other call would lose a transaction by it (a re-INVITE sent on a dead socket ends the call),
  and restarts ICE. The call stays `recovering` until the transport shows life again (STUN consent
  responses or received bytes on a healthy ICE state). From the second round on, a call with a TURN
  relay in its ICE servers uses the relay only (`iceTransportPolicy` relay).
- **It gives up.** A call that has not recovered after 30 seconds is hung up and ends as `network`.
  The registration keeps trying, so the phone comes back by itself.
- **The server restarts** (4012: the SIP keeper holds the connection to Asterisk,
  [#2356](https://github.com/neo-stk/neopbx/issues/2356)). The web caller's socket for JsSIP
  (`keptsocket.ts`) keeps the change of WebSocket from JsSIP for up to 28 seconds: two less than
  the keeper's 30, which it counts from its own side's close, just before the 4012. JsSIP keeps
  every session and transaction, ringing calls both ways included. Calls stay as they are, with
  no recovery and no re-INVITE. It tries for a new socket every half second. What JsSIP sends
  meanwhile waits in the socket. On the new socket the REGISTER goes first, then hang-ups (BYE,
  CANCEL, the refusal of a ringing call), then answers, then the rest. A BYE, CANCEL, INVITE or
  REGISTER that had no answer when its socket went is sent again, and so is a refusal that saw
  no ACK. One whose answer the keeper hands over on the new socket first is not: Asterisk takes
  an INVITE sent again after its 200 OK as a new call and rings the callee a second time. A
  socket the web caller renews itself (a stall, a network change) closes with 4010 and is kept
  from JsSIP the same way, so the keeper keeps the connection for it. After the 28 seconds
  without a socket JsSIP is told the socket is gone, as for any lost connection. A tab told to
  stop (another tab took over, a sign-out, a final close) opens no socket again.
- **What the person does while the socket is down.** A hang-up ends the call at once, and its
  BYE, CANCEL or refusal waits for the next socket without a time limit. When the restart outlasts
  the 28 seconds, or the connection was lost without a restart, the web caller says the other
  side may still be connected, tries for a socket every two seconds, and says so once the
  hang-up went out. A try gets 4 seconds, and 8 after eight failed ones: Chromium then holds
  each new WebSocket back for up to 5. While a hang-up waits, the browser asks before the tab closes or reloads. A
  call ringing out when the 28 seconds run out ends as a lost connection, and its CANCEL goes out
  on the next socket. JsSIP has dropped that INVITE by then, so an answer that still comes for it
  gets its ACK from the web caller's socket, and a 200 also a BYE, so the far end does not stay
  connected ([#2381](https://github.com/neo-stk/neopbx/issues/2381)). An answer (shown as connecting), a hold (the microphone goes off at once)
  and a resume (the microphone stays off until it went out) wait up to 30 seconds; one that
  cannot go out puts the call back as it was and says it did not go through. An answer that
  could not go out ends the call here only, never shown as connected. A transfer, blind or
  attended, waits the same way and goes out once the socket is back
  ([#2381](https://github.com/neo-stk/neopbx/issues/2381)); one that cannot go out leaves the
  call with the person and says so. The words are the apps'
  ([#2324](https://github.com/neo-stk/neopbx/issues/2324)).
- **An emergency call while the socket is down.** One still dialling or ringing out says after 5
  seconds that it may not have gone out and to use another phone if possible. The notice goes
  once the socket is back; when the 28 seconds end, "The emergency call did not go out" replaces
  it. Both stay until closed, and other notices wait behind them.
- A socket closed for a message over 64 KiB (1009) stops with the error `server` like a refused
  message (1008); trying again would send the same message (#272).

Diagnostics go to the browser's console as warnings that start with `[web caller]`:
`socket_lost`, `network_changed`, `call_stalled` (with the connection), `call_recovering`,
`call_renegotiating`, `call_relay_only`, `call_recovered`, `call_lost`, `action_waits`,
`action_sent`, `action_not_sent`, `hangup_waits`, `call_not_placed`, `emergency_may_not_be_out`,
and ICE or connection states that fail or drop.

The desktop app runs this same code. The phone apps use the same routes: the ICE servers with TURN
credentials (`GET /api/media/ice-servers`, sessions and API tokens) and the quality summary
(`POST /api/webcaller/quality`).

Unit tests are in `web-ui/tests/unit/softphone`, with fakes of the SIP port, the media, the peer
connection's statistics and the tab lock (`fakes.ts`); `network.test.ts` plays the recovery with a
fake clock, and `keptsocket.test.ts` the socket for JsSIP with a fake WebSocket.

## The app

The web caller is its own part of the web app: `web-ui/src/routes/(caller)`, at `/phone` and below,
for every signed-in person with an extension. Its look is the caller's own design, Quiet
([caller-design.md](caller-design.md)). Every page has the same frame: one menu at the left (Calls,
People, Chat, Voicemail and Fax with their counts, only what the person has; below them Supervisor and
Admin for whoever may open them, Settings, and the person with their status), one field on top, and
under it a list with the page of whoever is picked from it. On a phone the menu is a bar at the
bottom: Keypad, Calls, People, Chat and More. A person without an extension gets the softphone's
sentence (`softphone.error.no_extension`).

`lib/webcaller/caller.svelte.ts` holds one softphone for the tab, the person's profile
(`GET /api/webcaller/me`), the names of the numbers calls show (`GET /api/phonebook/lookup`), the
colleagues with their presence (`GET /api/presence`, again every 15 seconds and after each
`extension.presence` event of the console's socket) and the favourites.
`lib/caller/ui.svelte.ts` holds what the screens share: what is typed in the field, the open sheet,
the short notice, who is picked, whether the call is shown large, a transfer that asks first,
recordings and since when a call is on hold or reconnecting. `lib/caller/counts.svelte.ts` reads the
menu's counts of chats and voicemail, which the desktop app's badges show too.

| Part | What it does |
|---|---|
| The field | "Name or number", above every page, on a phone above the calls and the people. It finds the colleagues (with their presence), both phonebooks (searched on the server), the recent calls and the lookup providers' contacts (`lib/caller/find.ts`): digits match numbers, extensions and names spelled on the keys, letters match names, and somebody found in several places counts once. Each hit has its own Call. Enter calls a number that was typed, or the Call chosen with the arrow keys; on a name it opens the person, and Ctrl+Enter calls them. It means the same with the focus elsewhere on the page. What is typed or pasted while nothing has the focus lands there too: a pasted "+49 (0)30 231 25-000" becomes `+493023125000`. Call beside it calls the typed number or the best hit; with nothing typed it rests, and the last number dialled stands first in the field's list and in the pad. |
| The dial pad | Opens beside the field, on a phone it is the page Keypad (`/phone`). With nothing typed it offers the redial and what the clipboard holds. Smart paste: where the browser lets the page read the clipboard without asking (Chromium once the person allowed it, the desktop app), a number on it waits as a row "Number from clipboard" that calls it; elsewhere, unless the person forbade it or there is no number to paste, the word Paste reads the clipboard on a click, which also works on a phone without a keyboard. Both follow the phone app's rules (`lib/caller/smartpaste.ts`, cases in `tests/fixtures/smart-paste.json`): Paste takes a number from a sentence, a `tel:` or `sip:` link, an emergency number or an extension; the offer is only a clear phone number of six digits and more, never a date, a link, or a sign-in code or TAN (four to eight digits that do not start with 0 or +, also written in groups such as "482 913"). |
| A call | A bar under the field: who, the number and the time (a click opens their page), Show the call large, Mute, Hold, Keypad, Transfer and Hang up; the page below stays usable. The team, the contacts and a person's page offer Transfer, whose menu has Transfer now and Ask first (`TransferButton.svelte`). It stands beside the place of Call and never in it, so a click that comes a moment after the call began or ended does nothing else; whoever is on the call has none. With the emergency service on the line the person stays: the call is not handed on, not part of a transfer that asked first and not parked, nobody is added, and no row or person page calls somebody else, which would put it on hold (`lib/caller/emergency-call.ts`); the field still calls, and asks first. The engine itself lets the people on such a call hand it on ([transfers.md](transfers.md)). Large, the call has every action as a round key with its word: also Camera (on a call between two web devices that may carry video), Add person, Record, Audio, Move this call, Take as fax and Mini window. A key that works again in a moment (ringing out, reconnecting, Transfer and Add person during a second call) stays dimmed in its place, one the server or the browser cannot do is not drawn. On a phone the call covers the screen and shrinks to a strip; it has no mini window there. A door's camera, a picture from the far side and an emergency call the other side cannot hear open the call large by themselves; made small again, the bar still says that the emergency service cannot hear the person, with Turn on microphone, and so does the mini window. The quality bars and their sentence show only when the call goes bad. Other calls are rows in the same place: one that rings during the call, with the line it came on (Hold and answer, Decline, and Voicemail where it can go there), one on hold (Swap, Join where the engine can join, Transfer after Ask first), one on another device of the person (Take it here) and parked ones (Take back). After Join the call is named by everyone in it ("Jonas Weber and Lukas Meyer"), read again from the engine on each call event while it lasts; a call moved here from another browser is named by its far party. A call that never came about or was cut short says why under the field ("This number does not exist.", "The line was busy.", "The connection was lost.") until the next key, call or click. |
| A call that rings | With no other call up it fills the page with Answer and Decline; the page behind it stays as it was. While the person types somewhere it is a row instead and takes no focus, so nothing they write is covered, lost or taken for an answer. |
| Calls (`/phone/recent`; `/phone` except on a phone) | The journal of one's own extension (`GET /api/calls?own=true`) by day, All or Missed, each number named by the phonebooks as they are now, else as at the time of the call; To follow up, with their count, while one's queues have abandoned calls (Call back, Mark handled; the menu counts one's own missed calls only), Recorded while there are recorded calls. Calls in a row with the same party are one row with their number, a missed one never hides among answered ones. `/phone/history` leads here. |
| People (`/phone/team`, `/phone/contacts`) | Team: the colleagues with their presence, favourites on top, with Pick up while a call rings there. Contacts: both phonebooks in one list ([phonebook.md](phonebook.md#in-the-web-caller)). |
| The page of a person | The same wherever somebody is met, in the calls, the team, the contacts, the voicemail, a chat, a fax or the field (`lib/caller/PersonPage.svelte`): Call or Pick up, during a call Transfer beside it, Chat with a colleague, SMS, Fax and Edit as far as each is possible, every number (each can be called), what a lookup provider knows, and under Recent what happened with them. A colleague comes from the people of the system: whoever holds `extension.edit` gets a link to their page in Admin, and everybody can keep a contact of their own for them; both are in the menu beside the star. The name of a number comes from the phonebooks (`GET /api/phonebook`), whatever the age of the call, and a contact saved here names its numbers at once. The lookup, which knows the providers' contacts too, is asked only while the server answers it: for a call of today's extension that ended within a day ([phonebook.md](phonebook.md)). |
| Recent, on that page | `GET /api/me/history` with the other side's numbers and extension: one's own calls, the voicemail and faxes of the boxes one reads, and the messages of the chats one may read, newest first. It shows nothing those lists leave out: a caller who hid their number is not among the calls of that number. A recorded call and a voicemail message open in place with their player, a fax and a message lead to theirs. |
| Chat (`/phone/chat`) | The conversations over the shared `ChatState` (`lib/caller/chat.svelte.ts`): New conversation, a search that opens on demand, an agent's filter, and beside them the open thread with day-grouped bubbles, live presence, Call, attachments and conversation actions. The name of the other side opens their page over the thread, which keeps what was typed. |
| Voicemail (`/phone/voicemail`) | The messages of one's own box (`GET /api/voicemail/my-boxes`, then its messages), all, new or heard; a message opens on the page of whoever left it, with its play bar (playing marks it heard), the transcript the speech part made (docs/speech.md) and Delete. |
| Fax (`/phone/fax`) | The faxes of the boxes one reads oneself (`GET /api/fax/boxes?mine=true`, `GET /api/faxes?mine=true`), received and sent in one list, newest first, unread ones bold with a dot and counted in the menu; a search that opens on demand, and the boxes as a filter for someone who reads more than one. A fax opens beside the list (on a phone in its place) with one page large and the strip of its pages (`GET /api/faxes/{id}/pages/{page}`; arrow keys and Page Up, Page Down move). The server sends the pictures with no-store, so the page holds those of the open fax in memory, fetches each once and only once it comes into view (the strip of a long fax asks for its pages as it scrolls), loads the pages next to the one in view ahead, and lets go of them when the fax closes. The server draws one page or preview at a time for each person, so the page asks one at a time too: the sender's preview, then the large page in view, the pages of the strip in view, then the pages read ahead; a page that leaves the view before it is drawn leaves the line. A page the server refuses for now (429, 503) is asked again after its Retry-After, a few times, and so is one the network drops or that has no answer after a minute (the line then moves on without it); one that still does not come says "This page could not be shown." with Try again. From there the PDF, Answer by fax, Call, Forward by mail, Mark unread and Delete. Forward by mail follows the forwarding setting of the limits answer (`GET /api/fax/limits`, `forward`: `any`, `domains` with `forward_domains`, or `off`; no field means any): off removes the item, listed domains are named under the address. While an admin is signed in as the person, Forward by mail says why it can't be used instead of offering the form. Select picks several faxes to delete them at once (`POST /api/faxes/delete`); a link names a box (`?box=`, the desktop app's printout notification) or a fax to open (`?fax=`). Send fax (also from a contact with a fax number) opens the sender: files dropped or chosen (several become one fax, in order), a number or a contact, the box only when one may send from several, a cover page with a subject and a note, and the pages as the recipient gets them (`POST /api/faxes/preview`), which also refuses a number or a file before anything is dialled. A page of the preview opens large enough to read in the same reader the opened fax has (arrow keys, Page Up and Page Down, a tap on the page zooms, Escape back to the sender with nothing lost); the large pages are asked once at the viewer's width, the fax's 1728 px at most, and kept while the fields stay. In the desktop app a print to the printer NeoPBX Fax opens the sender with its pages, whatever tab shows, and printouts that waited are offered with how many and since when ([desktop-fax.md](desktop-fax.md#how-to-print-to-fax)). A fax on its way says where it stands, with Cancel (a fax the queue started in that moment says so and keeps Cancel, #1518), Delete stops a fax on its way first for whom may send from its box, and Send again after a failure where a new try can work; the reason is the server's `fax.error` text: the stage, page and speed come with each `fax.changed` message (a step of a running fax redraws the line without loading the list). A person without an extension reads their box but sends nothing (`GET /api/fax/boxes?sendable=true` is empty): Send fax, Answer by fax and a contact's Send fax are left out, and the list says once why. The list, its rows, the reader, the progress line, the sender and the store are shared with the console's fax page (`web-ui/src/lib/fax`); each takes its scope, and what can be done with a fax is asked of the scope before the fax's state. `fax.changed` on the events socket loads the list again and tells about a fax that arrived in one of the tab's boxes (the socket also reaches whoever manages a box; those messages are left alone), in the page and, while the tab is hidden, as the browser's notification ([fax.md](fax.md#reading-faxes-in-the-web-caller)). |
| Settings (`/phone/settings/<topic>`) | One topic at a time. Sound: speaker, microphone with its level and a test, noise suppression, ring tone and ringing device. Notifications: this browser's permission, calls while the tab is hidden, push for this browser and the list of browsers, and the server's push settings for server.config. Status and forwarding: the same parts as `/phone/status`. Devices: the phone systems of the desktop app, Your devices (rename and remove the browsers and apps), setting up the phone app, installing, Click to call. Fax, for whoever receives or sends faxes. Appearance: light or dark, accessibility, Smart paste. `/phone/settings#fax` leads to Fax. |
| The other personal pages | The call log, recordings, transcripts and My queues stand behind the menu at the end of the words above the calls, the chat page and the meetings above the chats, the voicemail settings above the messages. They and Supervisor and Admin are pages of the console, whose opening ends the caller's softphone: while a call is up they open in a window of their own. |

The first time a browser opens the caller it offers an audio test (speaker, microphone with its
level, a test sound, Start). When the browser blocks the microphone, a call shows what to
do and one button that asks again. An emergency call goes out anyway; its call opens large and says the
emergency service can't hear you, with one button that turns the microphone on.

A call the phone system knows as a fax (`kind: fax` with its `fax` member, kept current by `call.fax`) shows as a fax: the fax mark, "Incoming fax" or "Outgoing fax" with the box, and the page (of the page count when it is a sent fax); it has no controls but Hang up. On an answered voice call from outside, a person with a fax box of their own has Take as fax, a round key with its word like the others (`POST /api/calls/{id}/fax`).

Settings has the topic Fax for everybody who receives or sends faxes: their own fax number (what faxes to their box arrive on and theirs go out with), the other boxes they read with their numbers, and, while mail to fax is on, their address for faxes by mail (`GET /api/fax/mail-to-fax/me`) with Copy and Make a new address, which asks first and ends the old address (`POST /api/fax/mail-to-fax/me/secret`). The sender then has one line, You can also send by mail, that opens it.

What the call screen offers follows the server (`features` of `GET /api/webcaller/me`); a control the
server cannot carry out is not shown:

- Transfer: Transfer now is a blind transfer (REFER). Ask first places a call to the target while the
  first waits on hold; Transfer between the two calls connects them. With the call engine
  (`features.transfer`) the app completes it through `POST /api/calls/{id}/transfer` with the
  other call's `call_id`, finding the engine's ids in `GET /api/calls/live` (`callmatch.ts`); without
  it the softphone sends a REFER with Replaces (#403).
- Join: while two calls are up and the call engine runs (`features.merge`,
  `POST /api/calls/{id}/merge`); the first call goes on with all three.
- Record: only when the server has `POST /api/calls/{id}/recording` and a link to Asterisk
  (`features.record`); the control is pressed and shows the recording's own time while it records.
  What the recording rules allow the server decides, and the page says why it refused.
- Move this call: when the server moves calls (`features.move`), a sheet (`MoveCallSheet`) lists
  the person's other connected devices and the mobile next to the current device; the line under
  the controls says how the move goes. A call on another device of the person is a row
  under the field with Take it here ([own-devices.md](own-devices.md)).
- Status: when the statuses part's `GET /api/me/status` exists (`features.status`), the status shows
  under the person's name in the menu and is changed in the sheet that opens there (on a phone
  under More).
- Mini window: a small window on top of the others with the call (320 by 120). It is Document
  Picture-in-Picture where the browser has it (Chromium), the app's own window in the desktop app,
  and a normal pop-up in a desktop browser without it (Firefox, Safari); a phone's browser has
  none. All are documents of the page's origin that the page draws into, so the one softphone of
  the tab serves them, with no second registration (`lib/caller/mini.ts`).
- Pop out the phone (the person's sheet, #402): the same window, taller, as a small phone of its own. While
  no call is up it shows a dial pad that dials through the main window (Call from and Number shown
  apply); a call that goes out or comes in shows there with its controls, and after the call the
  dial pad comes back. It stays open until the person closes it, unlike the mini window of a call.

Favourites belong to the account (`GET` and `PUT /api/me/favourites`): they need no web device,
follow the person to every browser and phone app, and stay when a browser's device is removed. The
server keeps the BLF keys of the person's web devices in step.

Incoming calls: the softphone rings with the chosen ring tone on the chosen device; the call is
looked up, announced to screen readers at once (`webcaller.incoming.announce`, assertive), and while
the tab is hidden shown as a notification when the person allowed them. Answer takes the focus, so
Enter answers; Escape declines, unless the person is typing. When the call engine runs, a ringing call also offers Send to
voicemail (`POST /api/me/calls/{id}/voicemail`, shown when the person has an enabled voicemail box)
and Reply with a message (`POST /api/me/calls/{id}/reply`, sending a direct chat message to a
colleague or an SMS to an outside caller when an enabled SMS number is available, and declining the
call).

One owner across tabs stays the core's: a second tab says that the phone is open in another tab
and offers "Use the phone here" (`takeOver()`).

Call from and Number shown (#402): when the person has another connected device (a desk phone, the
app, another browser) Call from stands beside Call; when their outside calls may show more than
one number, Number shown. Each select shows only when there is a choice, and the last
choice stays as the default for the next call, per extension in that browser
(`lib/webcaller/callfrom.ts`). A call from another device goes through `POST /api/calls` with its
`device_id`: that device rings first and dials once it is picked up. A call in the browser asks for
the number in the INVITE (`X-NeoPBX-Caller-ID`). Any of the person's own SIP devices may send that
header, not only the web caller: the list decides what it may show.

The list comes from `GET /api/me/caller-ids` (`engine.Routing.CallerIDs`): the person's own number
first, then the main numbers and numbers of the outside lines their department may use that belong
to their department, or to no department within their company. Another department's number on a
shared line is never on it, and with two companies on one line neither company gets the other's
numbers. The server checks the number again when the call is placed: `POST /api/calls` refuses a
number not on the list (`caller_id_not_allowed`), and the engine shows only a listed number on an
outside call and ignores the header otherwise. An emergency call ignores both choices: it goes out
from the browser at once and shows what the emergency rules say, also through `POST /api/calls`.

A choice never picks a line: the outbound rule of the dialled number does. Within the rule the line
that owns the chosen number goes first; when no line of the rule owns it, the call shows that line's
main number. A rule can also set the number its calls show (#346), and that number wins over the
choice: once a number is typed, the page asks `POST /api/me/caller-ids/shown`, which decides as the
engine does, and puts "Shown: ..." in place of the select. An emergency number is not asked, and the
server keeps the number nowhere. The call screen then says which number the call really shows ("Shown: ...", the
`shown_number` of `GET /api/me/calls`), whenever the person has more than one number. The call log
keeps it as `caller_id_presented`, and the audit entry `call.started` names the chosen `caller_id`
and, for Call from, the `device_id`. Calls from the field, a list, a person's page and the desktop app's phone
links follow the choice; Pick up and Ask first stay in the browser.

`/phone?dial=<number>` puts a number into the field, ready to call with Enter. In the desktop
app the web caller connects to the app's bridge (`lib/desktop/bridge.ts` and
`lib/desktop/systems.svelte.ts`): phone links and shortcuts dial, hold and hang up through it, the
incoming call window answers and declines through it, the web caller reports its registration, live
calls, status, unread counts and recent numbers to the tray, silences local ringtones while OS Do
Not Disturb is on, recovers signalling after sleep or network changes, and lists all configured
phone systems in the phone system switcher and settings ([apps.md](apps.md)).

### Video between colleagues

A call can carry video only between two web devices (browsers and the apps) whose departments allow
it (#396). The department's switch is "Video calls between colleagues" (`video_calls` on
`/api/departments/{id}`, on by default; in multi-company mode it is the company's own switch,
which its administrator changes like `hide_number`). The endpoint of such a device offers VP8 and
H.264 after its audio codecs and takes one video stream; other devices and departments with the
switch off offer audio only, so Asterisk refuses video there too.

The engine marks a call that may carry video (`video` on `GET /api/me/calls`): it talks, it is not
on hold, and both parties are on such devices. An emergency call, a fax, a third party, a party
on a line or a desk phone (after a transfer, or a queue that hands it on) clears it, and the web
caller drops to audio while the call goes on. A video call is taken over at a server restart like
an audio one and keeps its mark.

On the call screen such a call has Camera next to Mute. The camera goes on only by the person's
own click, and the browser asks for it then, not before; nothing the other side does turns it on.
Hold, a transfer, parking or a move to another device turns it off, and only a new click turns it
on again. While pictures come from the far side they fill the room the call screen has left above
the controls, so Mute and Hang up stay on the screen of a phone; the person's own picture is
small in a corner, as in a mirror. When the call stops carrying video the camera goes off and the
call goes on with audio. Every call of the web caller offers a video line that only receives, so
no camera is asked for; turning the camera on sends its picture on that line and changes the
line's direction with one re-INVITE, so Asterisk never has to add a stream to the other leg
(`lib/softphone/jssip.ts`). While no picture comes on it the audio alone keeps the call up: Asterisk's
`rtp_timeout` looks at all streams of a call (build level 13,
`docker/asterisk/rtp-timeout-any-stream.patch`, #3016). The department page has the switch Video
calls between colleagues.

Video uses the same media path and security as audio: DTLS-SRTP between each browser and Asterisk,
which passes the video through without transcoding it. There is no direct path between the two
browsers, so neither learns the other's address. A recorded call records audio only; the video is
never recorded. Listen-in and whisper by a supervisor get the audio only.

Accessibility: every control is a button with a name, toggles carry `aria-pressed`, the call timer
is a `timer`, touch targets are at least 44 px (the keys 72 px), presence marks have their word
next to them, the keyboard map is in [caller-design.md](caller-design.md), and the layout uses
logical properties for right-to-left (the dial pad keeps its order).

## The test page

`/dev/web-caller` shows the softphone's whole state and lets a person place, take, hold, switch
and transfer calls and send keys. Like the component kit it exists in the dev server and in builds
made with `NEOPBX_KIT=1`; any other build answers 404. The browser call tests drive it and read the
softphone through `window.neopbxWebCaller`.

## Browser call tests

The web caller in Chromium calls phones of the phone farm through NeoPBX's real Asterisk and call
engine, and the audio is checked by frequency on both ends.

```
sandbox network (internal: no route out)
  test process (Go, package calls/browsercalls)          Asterisk (neopbx-asterisk image)
    call engine, phone farm phones b1 and c1,              PJSIP, ws transport, RTP, Opus
    console server on HTTPS with its own certificate
    and the SIP socket, a SIP keeper, control API for the specs
  Chromium (Playwright image of the pinned version)
    web-ui/e2e/calls specs, fake microphone playing 2700 Hz
```

- Everything runs on the sandbox's internal Docker network ([call-tests.md](call-tests.md)),
  Chromium included: the Go test starts a container from `mcr.microsoft.com/playwright` of the
  version `web-ui` pins, with `web-ui` mounted read-only. Nothing in the test has a route out, so
  ICE can only pair Chromium's host candidate with Asterisk's, and RTP flows between the two
  containers. The test checks Chromium's container for a default route too.
- The console runs in the test process on HTTPS with a certificate the test makes, because the
  microphone needs a secure context; Chromium is told to accept it. The browser's socket goes to
  Asterisk through a SIP keeper in the test process, as on an installed server, and the control
  API restarts the console as an update does: the sockets close with 4012, nothing answers for the
  seconds asked, then a new console takes the same address, store and keeper.
- Chromium's microphone is a WAV file with a 2700 Hz tone (`--use-file-for-fake-audio-capture`),
  a tone of the phone farm's table that no phone of the test plays. In the page a ScriptProcessor
  taps the received audio and measures the table's tones with Goertzel filters in 20 ms blocks,
  with the phone farm's thresholds; DTMF keys in the audio are detected the same way.
- The specs drive the phones through a small control API of the Go test (dial, answer, hold,
  keys, audio checks, breaking or refusing the browser's socket, restarting the console, what the
  keeper holds and ended, loss on a phone's audio, the TURN relay, the console's call journal,
  Asterisk's endpoint state).
- The engine writes its call journal into the console's store too, so the quality summaries the
  browser sends find their leg.
- Video between colleagues (`video.spec.ts`, #396) adds two people with a browser of their own:
  Dana (204), whose web device may carry video like Ada's, and Erik (205), whose endpoint offers
  audio only, as a department with video calls off does. Chromium's camera is its fake one. The
  specs: Ada and Dana see each other, each camera only by its own click, Hold turns Ada's off, and
  on a phone the pictures leave Hang up on the screen; a browser with its camera on calls Ben's
  desk phone, both hear each other, and the INVITE to the phone has no video line; a call with
  Erik stays audio and his camera cannot go on. Two more go on past Asterisk's 45 seconds without a
  picture (#3016): a call to a desk phone without a camera and one on hold beside it, and a video call
  whose camera went off. The held one, once resumed, and the video call then end after those 45 seconds
  when the browser process is killed.
  With `-calls.shots` it saves the call screen with both pictures in light and dark.
- After these specs a second run puts Chromium on a network of its own: the test process (console
  and control API) and a coturn container (`coturn/coturn:4.7.0`, a test tool only) stand in both
  networks, Asterisk only in the first. The console hands out the relay with credentials from its
  shared secret, so the audio can reach Asterisk only through the relay. Its specs (`relay.spec.ts`,
  Playwright project `relay`): a call through the relay where both hear each other and the summary
  says `relayed`; and the relay paused for eight seconds during a call, which the call notices when
  ICE drops or the selected pair sees no consent responses or bytes, then recovers with an ICE
  restart once the relay runs again.

| Spec | What it shows |
|---|---|
| the browser calls a phone and both hear each other | Opus to G.711 both ways, each side hears only the other's tone |
| a phone calls the browser and both hear each other | ringing in the browser, answer, hang up from the browser |
| the browser holds and resumes, and so does the phone | music on hold on the other side, the tones again after resume |
| keys go both ways | RFC 4733 from the browser reaches the phone; the phone's keys reach the browser in the audio |
| mute sends silence | the phone hears silence, then the tone again |
| two tabs | only the first tab registers and rings; the second takes over when the first closes |
| a call goes on when the socket drops and comes back | the audio keeps flowing, the call recovers over the new socket, and the phone's hang-up reaches the browser |
| the socket is gone for ten seconds | the server refuses new sockets for ten seconds; the registration says reconnecting with its time, audio runs both ways meanwhile, the softphone is registered again within five seconds after, the tones are heard both ways and the far end's hang-up arrives |
| the browser goes offline and online | Playwright's offline mode for four seconds; the call goes through recovering, restarts ICE and both hear each other again |
| the far side holds for fifteen seconds | the phone holds for fifteen seconds while music plays; the call never enters recovering, records zero recoveries and both hear each other again after resume |
| the far side sends no RTP packets for fifteen seconds | the phone pauses RTP for fifteen seconds so zero inbound audio packets arrive while ICE consent stays healthy; the call stays active with zero recoveries and both hear each other again after RTP resumes |
| a call with lost audio | the phone drops its audio in bursts (30 % of the time); the call view shows "Poor connection: high packet loss" and the summary stored on the browser's leg says poor |
| signing out ends the registration | the socket closes, Asterisk drops the contact, a call to the browser fails |
| a blind transfer hands the phone to another one | the browser transfers the phone call to a second phone, the call ends as transferred, and the two phones hear each other |
| two browsers of one person (`devices.spec.ts`) | both ring; the one that answers takes the call and the other ends as answered elsewhere; a decline in one declines in both |
| Move this call, Take it here (`devices.spec.ts`) | the browser's call moves to Ada's desk phone, and a call on the desk phone comes to the browser, which answers by itself; audio checked both ways. The page's own calls and devices are answered by the spec, because the harness's console has no store of Ada's devices; the moves go through the harness's engine |
| a door station (`doors.spec.ts`) | the station rings, its camera shows before the answer, and Open the door sends the door's code to the station as telephone events, through the harness's engine ([doors.md](doors.md)) |
| (the first spec) | axe finds no violation on the test page during a call |
| the server restarts during a call (`restart.spec.ts`, [#2356](https://github.com/neo-stk/neopbx/issues/2356)) | a hold, a resume and a hang-up made while the console is down go out once it is back; a call that rang through the restart is answered in the browser; a call ringing out through it is answered by the phone or cancelled from the browser; after the restart the call stays as it is and the keeper keeps its connection to Asterisk |
| the server is down longer than the keeper waits | a hang-up says nothing for the window's 28 seconds, then says the other side may still be connected, and the BYE ends the phone's call well before Asterisk's 45 second audio timeout would, which the web caller says once it went out; a call ringing out ends after the 28 seconds and its CANCEL stops the phone ringing once the server is back |
| the web caller renews its socket | the old socket closes with 4010 and the keeper ends no connection to Asterisk; the call goes on and both hear each other |

`e2e/calls/app.spec.ts` runs the app (`/phone`, at 1280 px) the same way, through its buttons: a
call from the dial pad with Mute, Hold and Hang up; an incoming call answered with Enter on the
focused Answer button and keys from the left column; a call to a number nobody has, which ends at
once and says why; Decline; a second call during the first, taken with Hold and answer and
swapped; Transfer now; Ask first and Transfer (in this harness, which runs without the engine's link,
through a REFER with Replaces). Builds with the component kit expose the app's
softphone as `window.neopbxWebCaller`, so the specs use the same audio checks.

Run them (Linux, Docker, the Asterisk image, about 3.6 GB for the Playwright image):

```sh
docker/asterisk/get.sh
(cd web-ui && npx -y npm@11.6.2 ci && NEOPBX_KIT=1 npm run build)
docker pull mcr.microsoft.com/playwright:v1.64.1-noble     # the version of @playwright/test
docker pull coturn/coturn:4.7.0                            # the TURN relay of the relay run
cd neopbx-server
go test -tags browsercalls -v ./calls/browsercalls/
go test -tags browsercalls -v ./calls/browsercalls/ -calls.grep 'holds' -calls.repeat 5
go test -tags browsercalls -v ./calls/browsercalls/ -calls.grep 'goes bad' -calls.shots /tmp/shots   # screenshots of the call screen
```

On main CI runs them in the job "browser calls through Asterisk"; a pull request that touches the
server or the console places two of them, an emergency call among them. Before the first part was handed back the
set ran 20 times in a row on one stack, twice: 160 of 160 calls passed in one run and 159 of 160 in
the other, where one answered call stayed silent in the browser (#266). When the transport is
broken, such a call heals itself through the transport stall check and logs its connection
(candidate pairs, ICE and DTLS states, packet counts) to the test output. The two call specs ran
150 times each on one stack (300 answered calls): all heard the tones both ways and none stalled,
so the cause of #266 is still unknown; the next occurrence leaves its candidate pairs, ICE and DTLS
states in the test's output.

`sound.spec.ts` changes, unplugs and plugs in the microphone and the speaker of a real call, and holds
back Firefox's question about the microphone.

`beside.spec.ts` proves with sound that another call beside an emergency call takes nothing from it, in
Chromium and Firefox. The harness records what the emergency service's phone hears from the first ring of
the other call to its end (`listen` and `heard` in its control API), and the spec fails when the person is
missing for 400 ms or another tone is in it. With the emergency call on hold for 0.7 seconds it failed each time.
A browser without CPU sends nothing for a while either: its microphone source falls behind. The spec takes
that time off the gap, and prints what the browser sent and Asterisk got around any gap over 200 ms.

## Not built yet

- QR sign-in for the phone apps (#397).
- Banners and branding (#402).
