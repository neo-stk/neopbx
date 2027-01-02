# Attack protection

A phone system on the internet is scanned within minutes of going online (#153): scripts try
extension numbers and common passwords over SIP, and try to sign in to the web console. NeoPBX
answers with one address list that Asterisk and the console enforce, automatic blocks after
failed requests, address lists fetched from feeds, password rules, and limits of outside calls
against toll fraud. This page describes how they work and where the code is.

| Package | What it is |
|---|---|
| `neopbx-server/security` | The address list, the automatic blocks, feeds, events, notices, the password rules, the call limits and the `pbx.Part` |
| `neopbx-server/asterisk/ami` | A small client of Asterisk's manager interface that reads the security events |
| `neopbx-server/console/routes/security` | The API, the pipeline's step that refuses blocked addresses, and the check of new passwords |
| `neopbx-server/engine` (`guard.go`) | The call guard the engine and the dry runs ask before an outside call |
| `web-ui/src/lib/security`, `web-ui/src/routes/(console)/security` | The Security page |

## The address list

An entry allows or blocks one address, a network in CIDR form or a range (`203.0.113.10-203.0.113.20`),
IPv4 or IPv6. It has a reason, a source (`manual`, `local` for a command on the server, or the
automatic protection: `sip_password`, `sip_unknown_user`, `sip_bad_request`, `web_sign_in`), who made
it and when it ends (or never). The table is `security_addresses`; a range is stored as written and
turned into the fewest networks that cover it exactly.

- **An allow entry wins** over every block, also over automatic blocks and feeds.
- **What a block shuts off** follows from its source (`security.Reach`). `manual`, `local` and feeds:
  SIP and the console, for everybody, except for
  [emergency calls](#emergency-calls-from-a-blocked-address). `sip_password`, `sip_unknown_user` and
  `sip_bad_request`: SIP alone, so the console, the web caller and the apps stay open there, and their
  calls, emergency calls included, go out: they reach Asterisk through the server. `web_sign_in`: SIP
  and the console, except for whoever is signed in there already
  ([below](#where-it-is-enforced)). When sign-ins fail from an address that is blocked for SIP, its entry becomes
  `web_sign_in` and keeps the later of the two ends.
- A desk phone at a blocked address calls as long as it registered from there within the last day
  ([below](#where-it-is-enforced)). One that is new there reaches emergency numbers and nothing else
  until the entry is removed or ends. The Security page says so above the list.
- Networks wider than /8 (IPv4) or /16 (IPv6) are refused, so one typing error cannot shut out half
  the internet. Loopback and unspecified addresses are never blocked: the server reaches Asterisk
  and proxies the web caller from there.
- `POST /api/security/addresses/remove` removes up to 500 entries by `ids`, or every entry of a
  `source`, all or none. A selection with the allow entry that keeps the request's own address
  open is refused.
- An entry whose time ran out is deleted within 15 seconds (`Service.Expire`) and an event says so.
- Server-wide blocks require `server.config` and live here on `security_addresses`. Live chat
  visitor blocks set by department admins live separately per department (`chat_widget_blocks`,
  docs/live-chat.md) and only cover that department's live chat widgets. Any server-wide block made
  from the Live chat page before department blocks existed stays on `security_addresses` until it
  expires or a system admin removes it on the Security page.

The server keeps the list in memory (`security.Matcher`). Its networks are kept by prefix with the
prefix lengths present per address family, so a lookup costs one map read per length (at most 33
for IPv4, 129 for IPv6), however many networks the feeds bring; the longest prefix that holds an
address wins. The server reads the list again after a change in the console, on the command line
or of a feed; an automatic block is added to the list in memory instead (`Matcher.With`), so a
distributed scan that blocks hundreds of addresses never reads every entry and feed network again
(#462). Every change renews the row `security.list_revision` of `server_config`, so a change made by
another process (the local command below) reaches a running server within 15 seconds.

### Where it is enforced

From Asterisk's build level 15 on (`pbx.LevelBlockedEmergency`), NeoPBX's own module in Asterisk holds
the list for SIP ([below](#emergency-calls-from-a-blocked-address)), and the ACL (1) and the firewall
set (3) are empty: both refuse an address before anything reads the number it dials. On an older
build, and whenever the module doesn't confirm that it has the list, they hold it as described here.

1. **Asterisk's SIP ACL.** `security.Part` writes the blocked networks into `pjsip_acl.conf` as a
   PJSIP `type=acl` section (`neopbx-addresses`), followed by the allowed networks and every literal
   address of a trunk's host and match entries as `permit`. Asterisk takes the last rule that holds
   an address, so allow entries and providers always pass. `res_pjsip.so` reloads (held while calls
   are up, see below); requests from a
   denied address get 403 before any authentication. The file stays in Asterisk when the server
   stops, so blocks hold while the server is down or restarting. The ACL holds at most 20000
   networks: entries first, then feed networks until it is full; the status page counts what was
   left out (the console still refuses those). A network that holds Asterisk's HTTP address is
   never denied.
2. **The console's request pipeline.** The step "address list" comes right after the security
   headers, before sign-in and before any body is read: a blocked address gets 403 `address_blocked`
   under `/api` and a plain 403 elsewhere. The web caller's and the console's WebSockets are checked
   the same way before the upgrade. A block after failed SIP requests is none here
   (`Service.CheckConsole`).

   At an address blocked after failed sign-ins (`web_sign_in`), a request with a valid session of the
   console or an app goes on, so the web caller and the app on a computer keep calling, emergency
   numbers included, also after a restart of the server or a reload of the page. An app may renew its
   sign-in there with a valid refresh token. A phone app that sleeps is woken for a call as
   elsewhere: with the credential of its push registration it reads who calls and declines
   (`/api/me/push/pending`, `/api/me/devices/{id}/push/pending` and `/push/decline`), and it answers
   with its sign-in. The step "signed in" after the sign-in refuses everything
   else: requests without a session, API tokens, every socket but the web caller's and the console's
   events, and every route that signs in or proves a password, a code or a link, whoever calls it. The
   one exception is a session's own step-up, so an admin who is signed in there can remove the entry.
   The lockout of accounts.md counts wrong passwords there as elsewhere, and once it holds the whole
   address, a step-up waits for it. Somebody who steps up through a provider removes the entry from
   another address or with `neopbx-server security unblock` on the server.

3. **The firewall set**, where the firewall helper runs (decisions P154, P154a, P154b). The
   helper keeps one nftables table, `inet neopbx_sip_<instance>`, named after the server's instance
   (`NEOPBX_INSTANCE`, `neopbx` unless set; `inet neopbx_sip_neopbx`), so two servers on one host
   keep a table each, while the list blocks something (with nothing blocked there is no table): a
   set of the blocked networks and one input chain
   that drops what they send to each SIP listener's port with that listener's protocol only (UDP to
   the UDP port, TCP to the TCP and TLS ports), without an answer and without a log line. Nothing
   else of the firewall is touched. The set never holds an allowed network, a trunk's address
   (literal, or its host name looked up; when a lookup fails the last addresses stay), an address a
   phone or trunk was registered from in the last day (Asterisk's contacts), the server's own
   addresses, or loopback: such an address is cut out of a blocked network, which then becomes the
   smallest number of CIDR networks around it. The server works out the networks and ports and
   sends them to the helper at start and whenever the list, one of these addresses or a port
   changes; every 30 seconds it looks again and, when nothing changed, only asks whether the table
   is still there (a reload of the host's firewall rules removes it). While a reload of Asterisk's
   list waits for the firewall, it asks every 2 seconds, so a removed table puts the held blocks
   back into Asterisk's list at once (decision P154d). The table stays when the
   helper or the server stops or starts again, as at an update, so what is blocked stays dropped
   meanwhile; it goes when nothing is blocked any more, with `--no-sip-firewall`, with `uninstall`,
   and when the server runs with `NEOPBX_SIP_FIREWALL=off` (decision P154c). The helper's check at
   its start and at each hello leaves a table it cannot list alone. The ACL above
   stays as the second wall.

   The server holds a connection to the helper and hears the moment it goes. From then on it
   counts nothing as dropped by the firewall, so a reload of Asterisk's list that waited for the
   firewall goes out at once, and the Security page says the helper went: its table keeps dropping
   what was blocked, and an unblock reaches the firewall when the helper is back. The server looks
   for the helper again by itself, at once and then at growing intervals up to 30 seconds, so a
   helper that starts after the server, or again after an update, is taken up without a restart of
   the server. At its own start the server reloads what Asterisk still owes, the address list
   included; when Asterisk itself starts again, it reads the list and nothing waits any more. A
   server that starts while the helper is down cannot see a table the helper left: the Security
   page then says that such a table keeps dropping what was blocked until the helper answers, and
   that an unblock waits for it.

   The same addresses are permitted in Asterisk's ACL, after its denies, with or without the
   firewall, the server's own included (its interface addresses and its external address): a
   registered phone, a trunk or the host itself is never blocked, also inside a blocked network.

### Emergency calls from a blocked address

A device with a valid sign-in reaches the emergency numbers from a blocked address, whoever blocked it.
Everything else from there stays refused (#3205).

**Desk phones.** `res_pjsip_neopbx_limits.c` refuses what comes from the networks in the section
`[blocked]` of `neopbx_limits.conf` as the ACL does: 403 before anything else, with the same line in the
log. An INVITE to one of the section's numbers goes on to the check of its password, and a call that is
up keeps its ACK, BYE, hold and keys. REFER and `Replaces` are refused, since they lead to another call.
`security.Part` writes the same networks and the same exceptions as for the ACL, at most 100000 together,
and `astconf` the numbers: every whole form of an emergency number of the server's countries, also behind
an outside line with up to two codes that hide or show the number behind it, and the codes that may stand
before one. With so many countries and outside lines that the list would get longer than 200,000 numbers,
it has one code behind a line. Asterisk reads a list of 191,000 in about a quarter of a second and needs
about 50 MB for it.

That list is for the whole server. Whether a number is an emergency number **for the phone that calls**
the call engine decides: the dial plan hands it the address a call came from, and from a blocked one it
ends every other call (`engine/blocked.go`). With a site in another country, that country's numbers may be
extensions for everybody else. Nobody transfers, joins, merges, parks or moves such a call. Without the
engine the failsafe takes emergency numbers only, as always.

**The web caller and the apps** reach Asterisk through the server. At an address an admin or a feed
blocked, whoever is signed in gets what the call needs and nothing else: the page `/phone` with its files,
its start (`/api/console/bootstrap`, `/api/console/strings`, `/api/webcaller/me`), the SIP login
(`/api/webcaller/credentials`, `/api/app/sip-credentials`), the relay the sound may need
(`/api/media/ice-servers`), the emergency numbers and whether a dialled string is one
(`/api/emergency/numbers`, `/api/emergency/check`), the app's renewal of its sign-in
(`/api/app/refresh`) and the SIP socket (`callsEmergency` in `console/routes/security`). The socket carries
the registration and calls, which the engine checks as above, and no other request, also no call with
`Replaces`. What counts is the address the client sent the call from, even when it is gone or back from
somewhere else by the time the engine asks. When nobody knows that address, only an emergency call goes on.
Other people's calls don't ring there; the emergency service that calls back does, on every device of the
person who called: the engine marks such an INVITE with `X-NeoPBX-Callback`. The socket takes no `Contact`
with headers in its URI, since Asterisk writes those into the INVITEs it sends there.

A phone app that sleeps there is woken for that call and takes it: it reads the call with the handle of its
wake (`/api/me/devices/{id}/push/pending`) and answers it (`/api/me/calls/{id}/answer`) from the sign-in that
was woken (`mobilepush/callback.go`). Any other call that wakes it can be neither read nor answered there.

Nobody can sign in from there. After failed sign-ins or failed SIP requests the web caller and the apps go on as
[above](#the-address-list).

**Who holds the list.** `pbx/blocks.go` moves it so that somebody always does:

1. Asterisk names a level of 15 or more: `neopbx_limits.conf` gets the list too. The ACL and the firewall
   still refuse everything.
2. Asterisk confirms on its control socket that the module loaded the file ("reloaded successfully", which it
   says neither for a module that is not there nor while it starts): the ACL and the firewall set are
   emptied, and `res_pjsip.so` reloads once. Asterisk answers the same for a file it has seen, also one it
   could not read, so the server sets the file's time first and it is read again.

The server asks again after every start of Asterisk. An older build, a missing module or one that reports a
failure brings the ACL and the firewall set back at once, and the log says why. When Asterisk has the module
but did not load it, for a file it could not open at its start, the server loads it, with a few tries half a
minute apart: without it SIP requests have no limit either. After a restart of the server the files say who
holds the list, so nothing moves. A new block then reloads the module alone, which
touches no call, so no reload waits for a moment without calls. An older server that runs over these files
writes the ACL with its first apply.

**The limits.** Calls to emergency numbers from a blocked address have an allowance of their own: 20
requests a second per address and 1 a second per SIP user, ten seconds' worth at once, over TCP and TLS per
connection, and ten wrong passwords per phone. UDP counts apart from TCP and TLS. Two things follow:

- Others at the same address can use this up, and over UDP so can somebody who sends in its name. A phone on
  TCP or TLS keeps its own part. Remove the entry when a phone has to work there.
- Many desk phones don't dial while they aren't registered, and they can't register from a blocked address.
  Such a phone shows an error instead of calling.

**What is kept.** The call log says in the call's history that it came from a blocked address and names it for
those who see the whole server, and the security event `emergency_call` holds the address, the extension and
the number.

### A block that keeps somebody out

Admin Home names a block under **Needs attention** when it keeps a phone, a person or a remote site out
(`address_blocked`, `security.Hits`), with whom and one click that lifts it. Scanners and feeds bring thousands of
addresses nobody misses, so a block counts only when

- a phone was registered from its address last, and Asterisk doesn't spare that address any more (a day after the phone
  was there). The server keeps where each phone registered from last for 90 days, or until the phone is removed
  (`security.device_addresses` of `server_config`);
- somebody who is signed in sent a request from it within the last seven days, since the server started;
- the gateway of a remote site connected from it last.

Asterisk refuses a phone's own tries before it reads who calls, so a phone that never registered from the address isn't
named. At most three blocks show, those with the most first, and only to those who may change the list. Lifting one is what
the list does, with the same right, step-up and audit entry: an entry is removed, and an address of a feed is allowed.

### Where the server may change the firewall

The server never holds the right to change the firewall. A helper of its own does, and only where
the installer's `--sip-firewall` turned it on (decision P154b). The helper is the server binary's
`neopbx-server sip-firewall`; it runs apart from the server and talks to it over a Unix socket,
`/run/neopbx-sip-firewall/sock`.

- **Native install**: `neopbx.sh install --sip-firewall` (or `update --sip-firewall`) writes and
  starts the unit `neopbx-sip-firewall.service`. It runs as a user of its own made by systemd
  (`DynamicUser`), in the server's group, with `CAP_NET_ADMIN` as its only capability, ambient and
  in its bounding set alike, and the server unit's hardening (`NoNewPrivileges`,
  `ProtectSystem=strict`, no home folders, kernel settings, modules, logs or clock, Unix and
  netlink sockets only). The server unit starts after it and holds no `CAP_NET_ADMIN`. Updates
  keep the choice; `--no-sip-firewall` stops the helper and removes the unit and the table, and so
  does `uninstall`. Install `nftables` if `nft` is missing; the installer says so.
- **Docker**: `neopbx-docker.sh install --sip-firewall` (or `update --sip-firewall`) writes
  `compose.sip-firewall.yml` next to `compose.yml`, and every later `docker compose` call of the
  script takes both. It adds the container `neopbx-sip-firewall`: the server image's binary as root
  with `NET_ADMIN` alone (`cap_drop: [ALL]`), `no-new-privileges`, a read-only root, the host's
  network namespace so its table is in the host's firewall, and no volume but the socket's (an
  in-memory volume the server reads read-only). Updates rewrite the file for the new image and keep
  the choice; `--no-sip-firewall` removes the container, its table and the file, and so does
  `uninstall`. The server container holds no `NET_ADMIN`, not even in its bounding set.

A container of its own rather than a process the entrypoint starts before it drops rights: the
server's container then never holds `NET_ADMIN` at any moment, not even as root at its start, and
the right is added to the host only by a file the installer writes on request.

The socket answers the server's user alone: the helper checks every connection's peer (`SO_PEERCRED`)
and the socket is open to its group only. A message is one line of JSON with a typed request:
`hello`, `apply` with networks and ports (each a protocol and a number), `present`, or `remove`, and
the instance's name. The helper parses every value itself and refuses a message it cannot parse, an
unknown field, a second request on the line, another instance, and a port Asterisk's user does not
listen on with that protocol (it reads Asterisk's listening sockets from the kernel). A network that
holds loopback, the unspecified address or one of the host's interface addresses it leaves out alone:
the others go in, and the Security page names how many it left out (Asterisk's list still rejects
them). The server cuts the host's interface addresses out before it asks (a private address behind
NAT, docker0, link-local IPv6), so a blocked `10.0.0.0/8` on a host at `10.10.10.86` becomes the
smallest set of networks around that address. The helper builds the table's rules itself and writes
nothing but `inet neopbx_sip_<instance>`; it takes no nft text and runs no command built from a
message.

So the server's user can, through the helper, drop packets from chosen addresses to the ports
Asterisk listens on (SIP, and the audio ports of calls) and nothing else: no other port, no other
table, and never loopback or the host's own addresses.

The installers set up one server per host, named `neopbx`. A second server on the same host needs
`NEOPBX_INSTANCE` set to a name of its own, for the server and its helper, so each keeps its own
table. A table outlives its helper, so after renaming an instance, remove the old one by hand:
`nft delete table inet neopbx_sip_<old name>`.

`NEOPBX_SIP_FIREWALL=off` keeps the server from using the helper; it only asks a helper to remove
its table, since the table would no longer follow the list: at its start, and every 30 seconds
until a helper answers, so a helper that starts later loses its old table too.
Where no helper answers, `nft` is missing, or the helper may not change the firewall, Asterisk's
ACL rejects blocked addresses, and the Security page says so, with the reason in one sentence in
the reader's language; the log has the error once. This holds at every moment: when the helper
goes or its table is gone, the server counts nothing as dropped by the firewall any more, so a
reload of Asterisk's list that waited for the firewall goes out at once, and the page says
Asterisk's list is in effect. When the helper answers again, the firewall takes over again,
without a restart of the server.

| What runs | With which rights |
|---|---|
| The server | no capability to change the firewall (`CAP_NET_BIND_SERVICE` for ports below 1024 only) as user `neopbx` |
| The firewall helper | `CAP_NET_ADMIN` alone, only where `--sip-firewall` turned it on; changes only `inet neopbx_sip_<instance>` |
| `nft -f -` | started by the helper with the rules it built, inherits that capability |
| The meetings fence (Docker, with dial-in by phone) | `NET_ADMIN` alone; changes only `inet neopbx_meetings_<instance>`, built from the `rtp_port` line of LiveKit SIP's `sip.yaml` ([meetings.md](meetings.md#the-compose-install)) |
| Asterisk | unchanged: no capability, and its ACL as before |

### Without the firewall

Where the server may not change the firewall, Asterisk's ACL rejects blocked addresses with 403.
A small program between Asterisk and its log (`neopbx-asterisk-log`, next to the launcher) keeps
the two lines Asterisk writes for each rejected packet out of the log: it writes one line when an
address is first rejected and one with the count once it has been quiet for a minute. It touches
only lines that are, from start to end, Asterisk 24's own two lines (a notice `acl.c:<line>
ast_apply_acl_internal: SIP ACL: Rejecting '<address>' due to a failure to pass ACL '(BASELINE)'`
and a warning `res_pjsip_acl.c:<line> apply_acl: Incoming SIP message from <address>:<port> did not
pass ACL test`), takes nothing from them but an address that reads as an IP address, and runs or
evaluates nothing it reads; every other line passes byte for byte, also one that holds these words
in a caller's name or Call-ID. Its tests use lines captured from the Asterisk NeoPBX builds, and fail
when the recipe moves to another Asterisk until its lines are captured again. It counts at most
4,096 addresses at a time, the lines of further ones pass; a line whose time is more than five
seconds off the clock passes too. When the program ends, the rest of the log passes as it is; while
it is stopped (not ended), Asterisk's logger drops what does not fit into the pipe and says how
many it dropped once it can write again. It handles well over 20,000 lines a second with 2,000
addresses.
Only Asterisk's standard output goes through it, and a restart of Asterisk keeps the one program
it has. Asterisk's remote console (`asterisk -r`) still shows every line. The Security page says
which of the two is in effect and, without the firewall, why (`sip_block` in
`GET /api/security/status`).

A new block changes `pjsip_acl.conf` alone. Without the firewall Asterisk reloads `res_pjsip.so`
for it at once, as for every other change. With the firewall, which drops the new address at
once, the reload of a change that only adds blocks the table holds already waits while calls are
up and comes within 30 seconds of the last call's end, so such a block never touches running
calls. The calls are the call engine's and those in Asterisk's failsafe (a call the engine handed
over when it could not read its data, or one that came while the server was away), which the
server asks Asterisk for (`core show channels concise`, a channel in a `neopbx-failsafe-` context,
asked only when the reload could wait, with 3 seconds to answer, and once more right before the
reload goes out). When the engine or Asterisk cannot be asked, the reload waits too; after 10
minutes of failed looks the log and the Security page say which of the two does not answer, and
the reload stays held. An Asterisk that is not running has no calls: there is nothing to reload
into, and it reads the files when it starts. A reload held when the server stops is marked so in
Asterisk's configuration folder (`held` in the pending file): the next server sends it at its
start, as before, unless one of the PBX's own phones is in an emergency call in the failsafe then,
the moment such calls are there. It then waits for that call alone, with the firewall or without
it: an emergency call is not disturbed to refresh a block list. A call that came in on a line and
waits in the failsafe is an ordinary call and holds nothing at the start, and the start hold is for
the list held at the restart alone: a later change of the list follows the rule above (decisions
P154e, P154f). A removed block, a new allowed address, or a block the table does not hold yet
reloads at once, calls or not.

### The admin's own address

No change made in the console or the API can block the address of the request that makes it: a
block entry that holds it is refused, and so is deleting an allow entry that keeps it open (409
`security_locks_you_out`). The check builds the list as it would be after the change
(`Service.WouldBlock`). A feed never blocks the address of the person who adds or fetches it, nor a
known address (below).

The way back in for an admin blocked by the automatic protection or a feed is on the server:

```sh
neopbx-server security show 198.51.100.7
neopbx-server security unblock 198.51.100.7 --reason "Office"
neopbx-server security list
```

`unblock` deletes every block entry that holds the address and adds an allow entry for it; the
running server and Asterisk follow within 15 seconds. The console's network allow list has its own
escape, `neopbx-server console-allow-from clear` (accounts.md).

## Automatic blocks

### SIP

Asterisk's security event framework reports failed authentication. ARI carries none of these events
(`events.json` of Asterisk 24 has no security event), but the manager interface (AMI) has the class
`security`, and `res_security_log` writes the same events to the `security` log channel. NeoPBX
reads them from AMI: the configuration writer turns the manager on, on the address of Asterisk's
HTTP server (127.0.0.1 by default), port `NEOPBX_ASTERISK_AMI_PORT` (5038; 0 turns it off), with one
user `neopbx-security` that may read the security class and send the actions of the call class
(`write = call`). The server needs that class for res_fax's `FAXSessions` and `FAXSession`, the only
place a running fax's page is known ([fax.md](fax.md#what-asterisk-reports-while-a-fax-runs)).
Asterisk lets a user run an action when it holds any one of the action's classes, so with `call`
the user may also hang up, redirect and set or read variables of channels (Hangup, Redirect,
Setvar, Getvar); Originate, Command, CoreShowChannels and every other class stay refused (measured
against Asterisk 24). The ARI user, on the same address, can do all of that already. Its
password is derived from the ARI password, so the server keeps no second file. `asterisk/ami`
logs in with `Events: security`, sends a Ping every 30 seconds and connects again with a growing
pause. No log file is parsed. A simulated Asterisk (`NEOPBX_ASTERISK_SIMULATED`) has no manager
interface: the server writes the ACL but reads no security events, and the Security page says
that automatic SIP blocks are off.

| Event of PJSIP | Counts as |
|---|---|
| `ChallengeResponseFailed`, `InvalidPassword` | a wrong password (`sip_password`) |
| `InvalidAccountID` | a user that does not exist (`sip_unknown_user`) |
| `RequestBadFormat`, `RequestNotAllowed`, `AuthMethodNotAllowed`, `UnexpectedAddress`, `InvalidTransport` | a refused request (`sip_bad_request`) |
| `SuccessfulAuth` | makes the address known |
| `FailedACL`, `ChallengeSent` | nothing: blocked already, or the first answer to every request |

The address comes from `RemoteAddress` (`IPV4/TCP/203.0.113.7/41000`). Each address counts per kind;
an IPv6 address counts as its /64, because a host usually holds a whole /64. When an address reaches
the limit of its kind within the window, it is blocked for the block time.

An event counts only when it has every field Asterisk writes into its security events
(`security.EventOf`). What is left out is in the server's log, at most one line a minute.

**Only failures over a connection block.** Over TCP, TLS and WebSocket the address answered the
connection's handshake, so it is proven. Failures over UDP are counted by themselves: when they reach
the limit, the event `unproven` says so once per window, for at most 50 addresses in ten minutes, and
nobody is blocked. A successful sign-in makes the address known over UDP too, since it answers a
challenge made for that address.

What a sender on UDP meets instead: every request without the right password gets the same 401,
whether the user exists or not, and the [limit of SIP requests](#the-limit-of-sip-requests) holds per
address and per user. The server makes the SIP passwords of devices and bridges itself, 160 random
bits; nobody can choose one.

### The console

Every failed sign-in that authn records counts against its address (`web_sign_in`); a successful
one makes the address known. The account and address lockouts of authn stay as they are; the web
block reaches further: the console, the API and the web caller refuse everybody there who is not
signed in already.

### Settings

`GET` and `PATCH /api/security/settings`, keys `security.*` of `server_config`:

| Setting | Default | What it does |
|---|---|---|
| `sip_password_failures` | 10 | wrong SIP passwords within the window that block an address; 0 is off |
| `sip_unknown_users` | 5 | requests for SIP users that do not exist |
| `sip_bad_requests` | 20 | malformed or refused requests |
| `sip_window_seconds` | 600 | the window the SIP failures count in |
| `sip_block_seconds` | 86400 | how long a SIP block lasts; 0 until someone deletes it |
| `sip_phone_requests_per_second` | 30 | SIP requests one phone may send before anything is checked, at least 10; 0 is off ([below](#the-limit-of-sip-requests)) |
| `sip_address_requests_per_second` | 100 | the same for everyone at an address together, registered phones not counted, at least 20; 0 is off |
| `web_failures`, `web_window_seconds`, `web_block_seconds` | 20, 900, 3600 | the same for sign-ins |
| `trust_known_addresses` | on | spare an address a device registered or an account signed in from within 24 hours |
| `notify_mail`, `notify_interval_seconds`, `notify_to` | on, 3600, empty | the mails below |

A known address that reaches a limit is not blocked; an event `spared` says so once per window.
This keeps an office behind one NAT address working when one phone has a wrong password.

### Addresses in use

Some addresses are never blocked automatically, whatever fails from there and also with
`trust_known_addresses` off (`Service.inUse`); the event `spared` says so in the same way:

- a line's addresses: its host, outbound proxy, second server and match entries, and every address
  their names lead to, those of SRV records included (`pbx.Service.LineAddresses`),
- the address the gateway of a paired [remote site](sbc.md) connected from last,
- the server's own addresses,
- an address a phone was registered from within the last day, where Asterisk took it from the
  connection. With `trust_known_addresses` off, failed sign-ins to the console block it all the same;
  the phones registered there go on. A device with the NAT helpers off, except on TLS, the web caller
  and the apps name their address themselves: it is permitted in Asterisk's list and kept out of the
  firewall set, and no more.

When the gateways' addresses cannot be read, the block waits for the next failures.

The phones' addresses are kept in `server_config` (`security.phone_addresses`), written when a new one
comes and every ten minutes. After a restart the server knows them and the addresses people signed in
from within the last day (`sign_in_attempts`) before it writes Asterisk's list for the first time.

### The limit of SIP requests

Asterisk counts the SIP requests of each address and each phone right after the address list and
before it looks up a phone or asks for a password (3CX's rate barriers, SEC-02). The module is
NeoPBX's own, `docker/asterisk/res_pjsip_neopbx_limits.c`; `security.requestLimit` works out its
settings and `astconf` writes them into `neopbx_limits.conf`. It keeps working while the server is
down.

Each source has room for ten seconds of its rate at once, so a phone that starts is not held up,
and gains its rate a second after that. A limit that is not 0 is at least 10 per phone and 20 per
address: with less, an office takes very long to come back after an outage
(`security_request_limit_low`).

| Who | Counts against |
|---|---|
| A new call to an emergency number | nothing, whoever sends it and whatever they sent before |
| A request inside a call that is up, or a call's start sent again | nothing here; what is sent inside a call has an allowance of its own (below) |
| A line's provider or another NeoPBX of a bridge (its addresses, host names looked up) | nothing |
| A phone that registered, known by its address, port and user for two hours after each registration | its own limit only |
| Anyone else | the limit per phone (a SIP user at an address) and the limit per address (IPv6 as its /64) |
| The same at the server's own addresses, where web phones and the gateways of remote sites come from, and at allowed addresses | the limit per phone only |

So one broken phone in an office uses up its own limit and no other phone's: what is left out for
its sake does not count against the address. When a flood under many names uses up the whole
address, the phones there that registered go on calling.

What is sent inside a call counts for that call, whoever sends it, lines and other servers too, and
never for an address:

| Inside a call | A second | At once |
|---|---|---|
| REFER (a phone's transfer) | 2 | 10 |
| INVITE and UPDATE: hold and resume, a change of the media, session timers | 5 | 30 |
| Everything else, such as INFO: key presses over SIP, asking for a new picture | 20 | 150 |
| All but REFER in calls to an emergency number, beside that and for all of them on the server together | 100 | 300 |

ACK, BYE, CANCEL and PRACK never count, so a call can always be set up and ended. What is over the
allowance is left out before Asterisk handles it, the call goes on, and Asterisk's log names the
sender. Texts (MESSAGE) do not count here either: they have a limit of their own, which answers with
503 ([bridges.md](bridges.md)). A request that has to come again with the password counts twice.
These numbers are fixed. The last row needs a limit per phone or per address: without one Asterisk
has no list of the emergency numbers, and such a call has the allowance of any other.

A request that names a call that is not there gets 481 (Call/Transaction Does Not Exist). ACK, CANCEL,
REGISTER and NOTIFY are left to Asterisk, and so is a request sent again because its answer was lost.

A fifth of an address's limit is set aside for its phones that start again or come back on a new
port: only a REGISTER of a SIP user that registered from that address (IPv6: its /64) within the last
24 hours may use it, once the rest is used up. At the default that is 20 requests a second and 200 at
once, and a registration takes two; at the lowest limit, 20, it is 4 and 40. One user gets at most one
a second of it and ten at once, so a broken phone leaves it to the others. The limit per phone holds
too. Both parts together are the address's limit: from the first registration on, everybody else there
has four fifths. An address nobody registered from has nothing set aside, and a phone that
is new there registers once there is room. The share is fixed, and `trust_known_addresses` does not
change it. Asterisk keeps who registered in memory, so it starts empty when Asterisk restarts and
fills as the phones register.

The module reads a dialled number more widely than the engine and the failsafe do: a call passes
when its number ends in the digits of any form of an emergency number, whatever stands before it
or after it, within the 79 characters Asterisk dials. `TestEveryWayToDialAnEmergencyNumberPassesTheRequestLimit` holds the two together for
every country.

What a sender gets for a request over the limit:

| Over | Answer |
|---|---|
| UDP | none. A phone sends again after half a second, one second, two seconds, and gets through once there is room |
| TCP, TLS, WebSocket | `503 Service Unavailable` with `Retry-After: 5`, at most 50 in five seconds |

A request that is left out never reaches the check of a password, so it counts toward no block, and
the limit blocks nobody. A flood of wrong passwords below the limit is still blocked as above.

Every five seconds Asterisk reports who was over (the manager event `NeoPBXRequestLimit`). The
first report of a source writes the security event `limited` with the address, the SIP user, which
limit (`address` or `phone`) and the requests left out, and the event log's
`security.requests_limited`; later ones raise the count. Ten minutes without one, and the next is a
new event; at most 50 new events in ten minutes. A source that has been over for a minute shows on
Admin Home (`sip_requests_limited`) until two minutes after its last request over the limit: a phone
that registered by its name and extension, anybody else by the address, since a sender that did not
register can call itself anything. Without the manager interface the limit works and nothing is reported.

An Asterisk of a build level below 4 has no such module ([asterisk-build.md](asterisk-build.md));
nothing is limited there. Level 4 and 5 limit without setting anything aside. Admin Home and the
server's log say that such a build is older than expected and how to update it.

### Events, audit and notices

`security_events` keeps what the protection did, 90 days (`GET /api/security/events`): `blocked`
(with the attempts counted and the last user name), `spared`, `unproven`, `limited`, `expired`,
`feed_fetched`, `feed_failed`. Each automatic block also writes the audit entry `security.address_blocked` with the
actor "attack protection" and publishes `security_address_blocked` on the event bus; an expiry
publishes `security_address_unblocked`. Changes people make write `security.address_added`,
`security.address_changed`, `security.address_removed`, `security.settings_changed`,
`security.feed_added`, `security.feed_changed`, `security.feed_removed`, `security.feed_fetched`,
`security.password_policy_changed`, `security.call_limits_changed`,
`security.department_call_limits_changed` and, on the server, `security.address_unblocked_locally`.

With `notify_mail` on, the admins get at most one mail per `notify_interval_seconds` with every
block since the last mail (in the server's default language, `server.mail.security_blocked.*`),
sent to `notify_to` or to every active owner and system admin with a mail address. A failed send
keeps the blocks for the next try; a scan of thousands of addresses lists the last 200.

## Feeds

3CX's global blacklist is 3CX's own service. NeoPBX offers the generic form: a feed is a list of
addresses to block that the server fetches from an https address the admin names, one address,
network or range per line, comments after `#` or `;`. At most 20 feeds, 100000 networks per feed,
8 MB per list; refreshed every `refresh_seconds` (15 minutes to 7 days). The fetch goes through the
server's SSRF guard, so it cannot reach private or local addresses. A failed fetch keeps the last
good list and stores the error. Feeds are fetched on a loop of their own (`Service.RunFeeds`), so a
slow feed never holds up the expiry of entries or the notice mails. Networks that hold a known
address are left out, and so is the address of the person who adds or fetches the feed. Feed networks block like entries but never
reach the audit log one by one; the fetch does.

## Password rules

`GET` and `PUT /api/security/password-policy`: the fewest characters (8 to 128), upper and lower
case, a digit, a character that is no letter or digit, no common password (also with digits added
at the end; the list is `security/common_passwords.txt`), and no username in the password. They
apply on every path that sets a password of a local account: the first-run setup, a new account, a
password link and the own password change. The default is auth's length rule alone, so passwords
and scripts that worked before keep working; 3CX's rule (10 characters with upper and lower case)
is one save away. The pages that set a password still show the length rule alone (#408).

A sign-in with a password that breaks the rules flags the account in `weak_passwords` (with a
digest of the stored hash, so a new password makes the flag stale by itself);
`GET /api/security/weak-passwords` lists them, and admins send a password link from Users.

## Limits of outside calls

The engine asks a `CallGuard` (`engine/guard.go`) before every leg that leaves through a trunk;
`security.CallLimits` is the server's. `calling.Store.SetGuard` puts it into every reading of the
directory, so the engine and the dry run of `POST /api/outbound-rules/dry-run` ask the same guard.
Emergency calls never meet it.

There is one place for it (#461): `Call.DialTrunk` makes every trunk leg and asks
`Call.AdmitOutside` first, with the extension the call goes out for (`TrunkChoice.For`, filled by
`engine.Decide`). So the limits hold for a dialled call, a click to call, a blind transfer (for the
person who transfers), a forward to an outside number or to "my mobile" (for the extension whose
rule forwards), and a DID, inbound rule or menu key that points at an outside number (for its
department, counted under `department:<id>`; without a department, as from a line's default
destination, all such calls count together under `server`, with the server's own limits; the first refusal at once and
then one a day at most writes the event `security.outside_limited`, and Admin Home names the limit while the journal of the
last 30 days shows more such calls at once than it). A call that may be the
emergency service calling back counts for nobody. A refused leg is not made (`engine.ErrLimited`): the
call ends `limited`, and "my mobile" stays silent while the desk phones ring. An admitted call is
one of that extension's outside calls for the calls at once, gets its longest duration, and is
journalled with `outside_for` and `outside_number`, which the minutes of the day are summed from.
The next trunk after a failover is no new call. When a phone of the phone system answers and no
leg the call dialled out is up (the desk phone took a call while "my mobile" rang too), the call
gives the admission back: it no longer counts and has no longest duration.

No limit refuses an emergency call, and an emergency call never counts against the calls at once.
An outside call that becomes an emergency call (transferred or merged to an emergency number) keeps
its `outside_for` in the journal but stops counting for the calls at once and loses its longest
duration while the emergency service is on it. Once the service has left and two people stay, it
counts again and its longest duration runs from that moment, whichever of the two calls was merged
into the other. The talk with the emergency service counts toward no daily minutes: the journal
keeps it as `emergency_ms`, and the minutes of the day sum `talk_ms` without it. A call counts from
the moment it is answered: while it is up, right after it ends, and then from the journal.

An attended transfer or a merge that moves an outside party into another call carries the
admission with it: the call counts for whom the outside leg went out, and its longest duration runs
from the transfer.

A call can hold two outside numbers: one a person added (`POST /api/calls/{id}/add`), a merge
brought in or a blind transfer went to, beside the call's own. After a blind transfer the first number
counts on, because its line stays up, and the second counts from its answer, so the talk before the
transfer is never the second one's (#2709). Such a number counts by its leg (`call_legs.outside_for`,
`outside_number`, `outside_ms`), for whoever added it or made the call the merge took it from: as one
more of their calls at once while it is in the call, and with its own minutes from when it joined until
it left (#2669). When the call's own outside number leaves and two others talk on, its minutes end there
too and move to its leg (#2699). The shortest of the longest durations ends the call.

| Limit | Per | What happens |
|---|---|---|
| Allowed countries | server, department | an international number of another country is refused before any trunk (`country_refused`, outcome `blocked`). The server's own country is always allowed; an empty list allows all |
| Outside calls at once | extension | counts calls, not trunk legs: an inbound call transferred to an outside number is one, and a call to which someone added, merged or transferred a second outside number is two. A call beyond it ends with outcome `limited`, after the prompt `error.call_limit` |
| Longest outside call | extension | an answered outside call ends after it, the talk segment closes with `max_duration` |
| Longest internal or incoming call | call | an answered call that is no outside call ends after it (an internal call, a call over a bridge, a call that came in from a trunk), with the department of the caller's extension or of the DID; `max_internal_call_seconds`, off (0) by default, under **More call limits**. It never ends an incoming outside call to a department that made an emergency call in the last 60 minutes, or to any department when that call showed the server's emergency number or left over the server's emergency line, because the emergency service may be calling back |
| Minutes per day to national, mobile and foreign numbers | extension | once spent, the next call of that kind is refused (`limited`) until midnight in the server's time zone |

The country codes and the regions that use them are data (`security/countries.go`, from ITU-T
E.164; no code is the start of another). National, mobile and foreign come from the server's number
plan (`numbering`). The minutes of the day are summed from the call journal every 30 seconds, and
the engine adds the talk so far of the extension's calls that are still up, so a long call holds
back the next one of its kind while it lasts; the limit is a stand-in for a spending limit, which
needs prices NeoPBX does not know. A department may set any of its own values
(`department_call_limits`, null takes the server's). The defaults: every country, three calls at
once, three hours per call, no daily minutes. 3CX has no time-of-day rule for outside calls; office
hours belong to call routing.

## Console access restrictions and secure SIP

The network allow list for the console (3CX's console restriction) is the sign-in setting
`console.allow_from` (Settings › Sign-in, accounts.md), with its own lock-out guard. TLS for SIP and
SRTP for trunks are core calling and certificates (asterisk-config.md, certificates.md). SRTP per
device, 3CX's three modes and a rule that phones must use TLS are not built yet (#436).

## The API and the command line

| Routes | Permission |
|---|---|
| `/api/security/status`, `/api/security/addresses`, `/api/security/addresses/{id}`, `/api/security/addresses/check`, `/api/security/addresses/remove` | server.config |
| `/api/security/settings`, `/api/security/events` | server.config |
| `/api/security/feeds`, `/api/security/feeds/{id}`, `/api/security/feeds/{id}/fetch` | server.config |
| `/api/security/password-policy`, `/api/security/weak-passwords` | server.config |
| `/api/security/call-limits`, `/api/security/call-limits/departments/{id}`, `/api/security/countries` | server.config |

Every change needs a step-up in a browser session and none with an API token (decision P26).
The command line has the group `neopbx security` (`neopbx security list`, `add`, `remove`, `remove-many`, `check`,
`settings-set`, `feed-add`, `password-policy-set`, `call-limits-set`, ...); the
[command reference](https://docs.neopbx.org/command-line/reference/security) has every command.

## The console page

Attack protection is part of Settings, Sign-in and security (`/admin/settings/security#attack-protection`,
server.config), next to the password rules and the call limits on the same page: the state of the
protection, the list of addresses with its filters, adding, changing the end and removing
entries; under its More a check of one address, the automatic blocks, the feeds and the events.
The password rules (with the flagged accounts) and the call limits (the server's and each
department's own) follow as their own groups.

## Mobile push privacy

A mobile wake sends a push token, platform, wake kind and random handle to the configured relay.
Caller details, messages and voicemail stay on the phone system. The phone signs in as its own
device to read pending items. Changing relay settings needs `server.config` and a browser
step-up. The relay credential and phone push tokens are sealed in NeoPBX's store. Because the relay keeps no
device table, a registered server can address a push token it knows only with its own server id and
within its rate limit, and the app ignores wakes for unknown server ids. A device's
mobile registrations end when the device or its session is deleted. See [Mobile push relay](push-relay.md).

## Tests

```sh
cd neopbx-server
go test ./security/ ./engine/ ./console/ -run 'Security|Address|Guard|Password|Feed|ACL|Block|Limits'
go test -tags calls ./calls/attack/
cd ../web-ui && npx vitest run tests/unit/security
NEOPBX_URL=... E2E_SECRETS_DIR=... npx playwright test e2e/security
```

- `security/*_test.go`: the address forms, ranges and the allow rule; blocks after wrong passwords,
  unknown users and refused requests over a connection, only within the window, by /64 for IPv6;
  failures over UDP logged, without a block; addresses in use never blocked, also after a restart;
  known and allowed addresses spared; the block survives a restart and ends with its time; the local unblock reaches
  a running server; feeds; notices at most once per interval; the ACL written for Asterisk; the
  password rules; the call limits from the journal (SQLite and PostgreSQL).
- `engine/guard_test.go`: the guard against the fake Asterisk: countries refused before any trunk,
  calls at once and daily minutes, the maximum duration, emergency calls past every limit, an
  outside call sent to 112 that no longer counts against the calls at once, a merged call that
  counts again once the service leaves (in both orders), and a transferred outside call that keeps
  counting.
- `console/security_routes_test.go`: through the whole pipeline: the address list cannot lock the
  admin out, blocked addresses get 403 everywhere, one blocked after failed SIP requests keeps the
  console and the web caller, one blocked after failed sign-ins keeps whoever is signed in there and
  lets an admin remove the block, failed sign-ins block an address, the routes need
  server.config and a step-up, and the password rules on every path that sets a password.
- `calls/attack`: a scanner in its own container registers with wrong passwords and unknown users
  through the real Asterisk, over UDP without a block and then over TCP; its security events arrive over AMI, its address is blocked in the
  ACL, the right password from there is refused, a real phone on another address registers and
  calls with audio both ways, the block holds while the server is stopped and a new server writes
  the same ACL, and an allow entry lets the scanner in again. The manager user's command is refused.
  `TestCallLimitsHoldOnRealCalls` places outside calls to the carrier simulator with the server's
  guard read from the store: a second call at once is refused before any trunk, an emergency call
  still goes through, the answered call ends at its maximum duration, and a number in a country
  that is not allowed never reaches the trunk.
