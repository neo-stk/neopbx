# A line's state and its connection test

How the console says what state a line to a provider (a trunk) is in, and what Test connection
tries. Package `lines` (`neopbx-server/lines`) decides both. A trunk's status, the Lines pages and
Admin home read it from there, so they say the same thing. The pages are described in
[trunks-and-call-rules.md](trunks-and-call-rules.md). Admin home's setup guide counts its step
Connect a line done once a line is `up`; a line that is only switched on is not connected yet.

## States

| State | Reason | The console says | When |
|---|---|---|---|
| `up` | `registered` | Registered | the provider took the line's sign-in |
| `up` | `reached` | Connected | the line does not sign in and the provider answers Asterisk's checks |
| `up` | `not_checked` | Not checked | the line does not sign in and its provider's template turns Asterisk's checks (OPTIONS) off: it carries calls, and nothing says whether the provider answers |
| `down` | `rejected` | Down: the provider refused the sign-in | Asterisk's registration says Rejected and the provider answers Asterisk's checks (user name or password) |
| `down` | `unreachable` | Down: the provider does not answer | the provider is not reached, with or without a sign-in; Asterisk also says Rejected when it gave up on a provider that never answered or whose name does not resolve |
| `down` | `not_registered` | Down: no answer to the sign-in | the registration lapsed and nothing says the provider is unreachable |
| `down` | `host_is_local` | Down: the line's host name now leads to this server itself | the line's host or a provider address is a name that resolved to a loopback, link-local or other refused address, or to Asterisk's HTTP server, at the last apply; the line is left out of Asterisk (not registered, not dialled) and comes back at the first apply that finds the name right again |
| `off` | | Off | the line is turned off; it carries no calls |
| `waiting` | | Waiting for the phone engine | Asterisk has said nothing about the line yet; for a line that signs in, also until the provider answered its sign-in after a start of Asterisk, for a minute and the next look of the poll at most, about 75 seconds (#3106) |
| `testing` | | Testing | a connection test of the line runs; the line still carries calls |
| `no_engine` | `engine_off`, `engine_lost` | Not known | the phone engine is off (`NEOPBX_ASTERISK`) or not connected; an old registration is not shown as the line's state |

A line that signs in keeps trying for good, so it comes back by itself once the provider takes
the sign-in again. Asterisk sends the next sign-in after a minute when the provider did not answer
or answered 408, 500, 502, 503, 504 or 6xx, and after five minutes when the provider refused it:
a 401 or 407 to the sign-in with the password (a wrong user name or password), a 403, or any other
answer, other 5xx included. A Retry-After in the answer sets the wait instead. Before #922 a refused password was tried again every minute; some providers block
an address after a few refused sign-ins. Register again signs in at once, and so does a new login
(user name, password, realm) of a refused line: Asterisk would wait for its next try, so the
server sends the sign-in after the reload (`pbx.Service.signInNewLogins`).

`since` is when the line's state began (the live hub keeps it); it is null for `off`, `waiting`,
`testing` and `no_engine`. For a change the server sees, that is when it saw it. For the state a
line is in when the server starts, it is the time of the line's last `trunk.up` or `trunk.down` in
the event log when that is the same state (`eventlog.LastTrunkStates`, `live.Hub.SeedTrunks`), so
a restart or an update does not move it. That holds only when the server was away for two minutes at
most, by the event log's last `server.stopped`: nobody watched the line meanwhile. After a longer
break or a crash, and for a line whose state is another one now, nothing tells when the state began: `since` is when the
server first saw it, `since_at_least` is true, and the console says "since at least". A line made
while the server runs starts when the server first sees it. The event log's watcher starts from
the same last states, so a line still down after a restart writes no second `trunk.down`.
`calls_up` counts the live calls on the line.

After every connect the server reads from Asterisk's contacts whether it reaches each line's
provider (`pbx.Service.seedTrunkReach`), as it reads the devices' registrations: Asterisk reports
reachability only when it changes, so an address line whose provider never answers would stay
`waiting` after a restart. A line Asterisk does not qualify (NonQual) gets no reachability, also
in the live state: the background poll (every 15 seconds) reads the contacts too, and an endpoint
event of such a line passes on no reachability (#510). Its endpoint says offline after Asterisk
starts and online after a reload, which tells nothing about the provider.

Asterisk checks a line every minute by default (OPTIONS) and refuses calls over a line whose last check
got no answer until the next one. So NeoPBX's Asterisk (build level 15, `line-check.patch`) asks such a line
again 5 seconds after the check failed, which it does after 3 seconds without an answer, and once the line is
down for 10 minutes, 30 seconds after it, also while the server is down. Once the line answers it is asked
every minute again from the next check on. A check is never later than the line's own interval says. A line
that goes down anew starts with the short pause; a reload changes nothing. Asterisk asks each line by itself,
however many are at one provider. Over UDP it repeats a request without an answer for 32 seconds, so one check
is up to 11 datagrams to each address of the provider's name: a provider that is away gets about 80 a minute
for each line, and 20 after 10 minutes. Phones, and other systems that sign in here, are asked once a minute as
before.

Over UDP calls go out over the line again within seconds of its provider's return, or within about 33 seconds
once it is down for 10 minutes. Over TCP and TLS that is so when the provider refused the connection meanwhile.
When it sent nothing back at all, the connection from before stays open and the checks wait in it until the
system sends again, which it does ever less often: the longer the provider was away, the longer the line takes,
up to two minutes.

On an older Asterisk image the server has such a line checked sooner instead (`pbx/downlines.go`); it reads the
build after every connect and leaves the lines to an Asterisk that asks them itself. It checks a line at once,
then every 30 seconds for the first five minutes and every minute until it is down for half an hour. After
that only Asterisk's own checks go on, since a provider may take many requests for an attack.

The lines whose requests go to the same host (the proxy, or else the provider) share the server's pauses,
whatever their port and transport: it has one of them checked at a time, in turn, and the others as soon as
one answers. Two names of one provider count as two hosts. A line that is not checked (`not_checked`) gets no
request from the server either, nor does one while a connection test has it, and while the server is down
Asterisk checks alone.

A provider that answers Asterisk's checks does not make a line `up` that signs in: only its sign-in does. When
Asterisk has started again, the server forgets what the last one said about the sign-ins, asks for them at
once and shows such a line as `waiting` until the provider answered. Live events and webhooks (`trunk.state`) say
`unknown` meanwhile. `GET /api/trunks/{id}/status` asks Asterisk
first and takes `state` from the same answer, so `state` and `registered` agree (#3106).

Whom Asterisk reached before its restart stays known until it says otherwise, so a line on its second server
stays there, and an emergency call does not try a dead first server first. Asterisk sends no event for a server
that is dead from its start on: the background poll reads that from the contacts, also when the server started
together with Asterisk.

A number whose line is off or carries no incoming calls refuses its calls
(`lines.RefusesIncoming`); `GET /api/incoming-paths` shows that as "line off".

| Route | Permission | Answer |
|---|---|---|
| `GET /api/trunks/states` | trunk.view | the state of every line `GET /api/trunks` lists |
| `GET /api/trunks/{id}/status` | trunk.view | the state with Asterisk's own words and the line's address; `same_provider` names the other lines at its provider in multi-company mode, of those the reader may see, and says since when a line no longer counts as one |
| `POST /api/trunks/{id}/test` | trunk.edit (system role) | the connection test |
| `GET /api/trunks/{id}/history` | trunk.view | when the line went down and came back up, from the event log, with why it went down (`reason`, the rule of its state: `lines.DownReason`) |

The live events `trunk.state`, `trunk.testing` and `trunk.calls` ([live-events.md](live-events.md))
carry each change; the pages load the states again on `trunk.state`, `trunk.testing`, `pbx.link`
and `resync` and take the calls from `trunk.calls`. They never ask on a timer.

## Test connection

`POST /api/trunks/{id}/test` names the first thing that failed:

1. The phone engine: `engine_off` or `engine_lost`.
2. The line is on: `line_off`.
3. The provider's address resolves, unless it is an IP address: its A or AAAA records, else the
   SIP service records Asterisk follows (`_sip._udp`, `_sip._tcp`, `_sips._tcp`, the line's
   transport first): `address_unknown` when none answers (`lines.ResolveAddress`).
4. Asterisk sends the provider an OPTIONS request now (`pjsip qualify`), which changes nothing on
   the line.
5. For a line that does not sign in: `answers` when the provider answers it (a new round trip, or
   the contact turning available), `no_answer` when Asterisk calls it unavailable (after 3
   seconds), `not_checked` when Asterisk does not check the provider (a contact without qualify);
   only a call shows more then.
6. For a line that signs in, Asterisk sends the sign-in again (`pjsip send register`) and the test
   waits for the provider's answer to it, up to 30 seconds: `signed_in`, `rejected` (refused while
   the provider answers its checks), `no_answer` (the provider does not answer its checks), or
   `still_trying` when no answer came in time.
7. When the provider was looked up, the test checks the external address and the local networks for
   this line (`nat_problem`, the table in [pbx-link.md](pbx-link.md#settings)). From behind a NAT the
   server cannot know its public address, but the provider does: a SIP server writes the address a
   request came from into its answer (`received` in Via). The server sends the line's provider one
   OPTIONS request of its own, over the line's transport (`lines.SeenAddress`), and compares. Another
   address than the external one is `external_wrong`; without an external one the page names the
   address to enter. The setting never changes by itself.
8. After `still_trying`, `no_answer` or `rejected` the server watches the line's sign-in once the
   test is over (`pbx.Service.WatchRegistration`, see below), and the line's state says when the
   answer comes.

Asterisk 24 has no command that sends a registration without unregistering first
(`res_pjsip_outbound_registration`: `pjsip send register` and the manager action `PJSIPRegister`
both queue an unregister and schedule the registration 1 to 10 seconds later by default; an
auth change re-registers only lines that were refused for good). So the test holds the line while
it runs (`pbx.Service.HoldTrunk`): the engine keeps using it, its state reads `testing` (the live
event `trunk.testing` says when a test starts and ends), and what Asterisk says meanwhile reaches neither the
line's state, its since, its history nor Admin home's lines down. When the test ends, what Asterisk
says then counts as usual. For those seconds the provider may refuse calls on the line as it does
for a line that is not signed in: an outside call the provider rejects on a held line (401, 403
or 407; busy, no answer and a number the provider does not know end the call as usual) tries the
outgoing rule's next line, as it would for a line that is down
(`engine.Config.TrunkHeld`, #899). The page says before the click that new incoming calls may not
reach the line for a few seconds and new outgoing calls may go out over the next line; calls that
are up stay up.

The answer to the new sign-in is told from a stale state two ways: Asterisk first answers
Unregistered (the unregister) and then Registered or Rejected, and each answer sets the time of the
next registration (the provider's expiry, or the retry after a refusal) beyond the initial
delay of the sign-in (`pbx.SignInAnswer`, the same rule the sign-in guard below uses).

Stock Asterisk 24.0.0 can lose the scheduled sign-in while the unregister is under way (#898,
#1314), in two ways. When its timer fires while the unregister's request is still waiting for an
answer, pjsip's client is busy, the REGISTER is dropped and nothing schedules it again. And between
the provider's challenge to the unregister and Asterisk's authenticated resend the client is not
busy, so the REGISTER goes out and the unregister goes unanswered. NeoPBX's build
(`docker/asterisk/defer-register.patch`) marks an unregister from the moment it is sent until its
final answer is handled, and its timer looks again a second later while the mark is set or the
client is busy. Meanwhile `pjsip show registrations` keeps showing the
time the sign-in was due, so the test does not take the wait for an answer. It sends the sign-in
once the unregister is done, without starting another one. After 64 seconds without a final answer
it registers anyway and logs a warning that names the line. Stopping or replacing the registration
cancels the pending work.

Which installs have the patch: every Asterisk built from the recipe 24.0.0-6ab355b03308 or a later
one of main (the recipe ref is the Asterisk image's tag and is in the tarball's name).

| Install | Has it from |
|---|---|
| Docker Compose (`neopbx-docker.sh --pull`, `update`) | 0.0.394: its `compose.yml` names 24.0.0-6ab355b03308 |
| Kubernetes (Helm chart) | appVersion 0.0.394: its `asteriskImage.tag` names 24.0.0-6ab355b03308 |
| Native, `--download` | 0.0.396: the first build `install/neopbx.sh` pins with 24.0.0-6ab355b03308 |
| Native, `--from DIR`, and the VM image | a tarball named `neopbx-asterisk-24.0.0-6ab355b03308-…` or of a later recipe |

An install on an older build keeps stock Asterisk until its next update.

The server also watches the line itself. On a build without the patch this is a best effort and no
more: each sign-in it sends again is another unregister followed by a REGISTER, which meets the same
fault. In the runs of #1314 against a provider that held the unregister's answers 16 s, it brought
the line back in 10 of 10 runs with Asterisk's default delay before the sign-in, and in none of 20
with a delay of 1 s (all 20 still unregistered after 5 sign-ins sent again). Without the watch (a
sign-in sent from Asterisk's own command line) stock Asterisk lost the line in every run. Those
runs were before one sign-in at a time (below): the re-sends that brought the line back overlapped
an earlier unregister, which the server no longer does on NeoPBX's Asterisk (level 1 and up), so a
slow provider needs the patched build.
On this build the watch is not needed. After a test that got no answer, and
after Register again (`POST /api/trunks/{id}/register`), the server looks at the registration
every 2 seconds for up to 3 minutes. When it is more than 5 seconds overdue it sends the sign-in
again, at most 5 times and 15 seconds apart; it stops once Asterisk has the provider's answer (the
next registration more than 12 seconds away: the provider's expiry, or Asterisk's own retry after
a refusal or a timeout). Each look updates the line's state as the background poll does. One
watch runs per line. The background poll (every 15 seconds) starts the same watch for any line
whose sign-in it finds more than 5 seconds overdue: Asterisk dropped it and sends none by itself.
So a line whose watch a server restart or update ended gets its sign-in back, and so does one
dropped at any other time (#923). A line Asterisk shows as Rejected is left to Asterisk's own
retry, and a line whose watch ended with its sign-in still dropped is left alone for 30 minutes.

One sign-in of a line is under way at a time (#1867). A second `pjsip send register` while the
first one's unregister waits for its answer could start a second unregister in the moment before
Asterisk handles that answer, and the answer would then end early the wait our Asterisk patch
adds (#1807). So on NeoPBX's Asterisk, after the server sends a sign-in (the test's, Register
again's or the watch's), it sends none for that line until Asterisk shows the answer, and at most
for 70 seconds, longer than the 64 seconds the patched Asterisk waits for an unregister's answer.
Asterisk shows the answer when the registration is Registered or Rejected and either its state
changed since the send or its next registration moved more than 12 seconds past the send:
Asterisk sets the next registration 1 to 11 seconds ahead when told to sign in, so only the
provider's expiry or a retry after a refusal puts it further. The second rule is what lets a line
go that was already Rejected or Unregistered before, where the state may not change. A look at
Asterisk that fails counts as "still under way". Meanwhile Test connection and Register again
answer 409 `trunk_sign_in_under_way` with `Retry-After`, the seconds until the 70 are over; the
line's page says that the line signs in by itself and when to try again at the latest, instead of
an error. The watch looks again instead: when a sign-in it sent again is never answered, it sends
the next one only after the 70 seconds, so up to three in its 3 minutes. Each line has its own
turn; a line does not wait for another's sign-in.

The guard is only right on an Asterisk with the patch (P159). The server reads which build it
talks to from Asterisk's build user, `neopbx level <level> <recipe ref>` ([asterisk-build.md](asterisk-build.md)),
after every connect, and turns the guard on from level 1. When the connection is lost it forgets
the build, and until the next connect has read it, it asks Asterisk again before a sign-in. On an
older or unknown build (a stock Asterisk, ours from before the level, or one whose version names
no build) and when the build can't be read, it sends sign-ins as before: there the watch's
overlapping re-sends are what brings a line at a slow provider back (36.5 s against a provider that
holds every unregister's answers 16 s, where the guard would have left the line signed out).

An Asterisk that is not the build the server expects, older or unnamed, shows on Admin Home as
`asterisk_outdated` ("This Asterisk is not the build this server expects") while the server is
connected to it, and goes into the event log and the server log once per server start. The fix is
to update NeoPBX at a moment without calls: the Docker and the native update replace Asterisk only
while no call is up. If the Asterisk image is pinned (`ASTERISK_TAG` in `.env`, or
`asteriskImage.tag` in the Helm values), remove the pin first, since the update keeps a pinned
image. The notice links to the phone engine in Settings, which shows the build Asterisk names (its
level and recipe, or its build user) next to the version, and the expected level when it is
another. `GET /api/pbx/status` has both in `asterisk.build` and `asterisk.expected_level`.

One test of a line runs at a time (409 `trunk_test_running`); a line is tested again only 10
seconds after its last test started, and at most 4 tests run on the server at once (429
`trunk_test_too_soon`, with `Retry-After`). Nothing is dialled. The test writes
`trunk.connection_tested` to the audit log.

A `trunk.down` keeps Asterisk's word and whether the provider answered Asterisk's checks
(`reachable`), so the history tells a provider that does not answer from a refused sign-in, as the
state does; an event written before it kept that says the refusal by Asterisk's word alone.

The event log leaves out a line's first state while it is Unregistered (a new line, or every line
after a start, before the provider first answers), so a new line does not start with "Went down".

## IPv4 or IPv6

With SIP over IPv6 on (`NEOPBX_SIP_IPV6`, off by default), a line can reach its provider over
either. A line at an IP address uses that address. A line at a name (its outbound proxy, or else its
server) has the choice **Internet protocol** (`ip_version` in `settings` or `inputs`):

- Automatic (missing or empty): IPv4 while the name has an IPv4 address and the server has a route
  to it, else IPv6. IPv4 wins where both work, because turning IPv6 on, for phones above all, must
  not move a line that works: the provider may know the server by its IPv4 address.
- `ipv4` or `ipv6`: that version only. `ipv6` is for a provider that serves a connection over IPv6
  alone although its name has both, as some do for DS-Lite. The server refuses it while SIP over
  IPv6 is off (400 `trunk_ipv6_off`).

Sign-in, calls and audio go over the same version. The server decides it
(`astconf.WithTrunkFamilies`). It goes by the addresses the line's requests will go to: for a line
without a port those of the name's SRV records for the line's transport (`_sip._udp`, `_sip._tcp` or
`_sips._tcp`), and the name's own only without such records. The server writes those addresses for
Asterisk (`neopbx_names.conf`, [asterisk-config.md](asterisk-config.md)), so Asterisk asks no name
server for a line's name and never follows its NAPTR records; the line's version is the same whether
or not the provider publishes NAPTR (#2991, #2998).

The server looks again every minute. When the provider changed its records, or the server's own way to
IPv4 came or went, and a second look 15 seconds later says the same, the line moves and signs in there.
Calls that are up stay where they are. A name without an answer keeps what it had, and so does every
line when a setting changes. The second server's name has its own answer.

## A second server

A line made by hand can name a second server at the same provider ("Second server" on the line's
page; `second_server` in its settings: `host`, `port`, `outbound_proxy`, `outbound_proxy_port` and
`register`). It uses the line's own login and password; no provider in the templates needs a
second password, and no template names a second server, since none of their providers documents
a second registrar.

- Calls in: a call from the second server's address is the line's, as one from the first is,
  whether or not the line ever moved there (the line's `identify` matches both).
- Sign-in, "Register at the second server": "Only while the first fails" (`on_failure`, the
  default) or "Always" (`always`). A line that does not sign in ignores it.
- Only while the first fails: the server registers the line at its second server once the first
  has not been registered for 2 minutes (`pbx.SecondServerAfter`; Asterisk's own retries of the
  first go on meanwhile), and goes back once the first is registered again and the line has been
  on the second for at least 15 minutes (`pbx.SecondServerStay`), so a first server that comes and
  goes does not move the line every few minutes. Each move applies Asterisk's configuration again.
  The configuration notes since when the line runs on its second server, so after a restart of the
  server the line stays there and registers there at once, and goes back once the stay is over.
- Always: the line signs in at both all the time and is on the second while only that sign-in
  holds.
- A line is `registered` while either sign-in holds. Its state carries `server` (`first` or
  `second`, empty for a line without a second server) and `server_since` (when it moved there,
  null when it has not moved since the server started); the line's page says "On the second
  server since ...". Admin home shows "Main line runs on its second server" under Needs attention
  (`lines_on_second_server`, a warning) while a line is there.
- Calls out: an outside call goes to the line's second server when the first could not take it
  (no answer, 408, 5xx, as for the next line) and before the next line; while the first counts as
  down it goes to the second at once. A line that signs in counts each server down by its own
  registration; a line that does not counts its first down while it does not answer Asterisk's
  checks (OPTIONS) and the second does, and then runs on the second (`server` says so). The
  second server's calls use the endpoint `trk-<id>-2` with the line's login, and count on the
  line's call limits. A busy or refused number goes to no other server.
- A server that sends nothing back at all, not even `100 Trying`, loses the call after 4 seconds, 8 on a line
  over TCP or TLS, when another server or line can take it now (`serverSilence`). One that answered anything,
  a question for the password (401, 407) too, keeps the call for its ring time. With nothing left to try the call stays, until Asterisk gives the server up
  after 32 seconds. When the server that was left answers after all, that call ends at once and the caller does
  not hear it. This holds for every call to an outside number but an emergency call, which has rules of its
  own. A mobile that rings beside an extension's phones or for a queue, somebody a conference room calls or who is
  added to a call, a call that moves to an outside number and a fax go from line to line, not to a line's second
  server (`Call.LeaveSilent`).
- Emergency calls: the line's second server comes right after the line in the emergency order,
  with the same caller ID, after any failure, busy included, as for the next line; the line's
  limits and registrations count for neither server, as for the line. While the line runs on its
  second server (`server` is `second`), the second comes first and the line's first server right
  after it; neither is ever skipped. The failsafe's route has the same hops in the same order
  (`NPBX_EMERGENCY_TRUNK_<n>=trk-<id>-2`, also in a device's own route), as of the configuration
  last written: a line that signs in writes it when it moves, the others at the next apply.
  Under the failsafe's 256 hops every line of the order comes first; second servers fill the room
  that is left, each right after its line, the earliest lines' first. A server that does not
  answer at all costs the call Asterisk's transaction timeout (32 s) before the next hop, so a
  line whose two servers are both silent reaches the next line after 64 s. That is the failsafe; with the server
  running it is after 8 s ([Emergency calls](#emergency-calls)).

## Where the called number arrives

Each inbound call names the number the caller dialled somewhere: in the request, in To or in a
header such as `P-Called-Party-ID`. The engine reads it as [calling.md](calling.md) says
(incoming calls, step 2): the place the line's template names, and for a call to the line's
registration (`s`) `P-Called-Party-ID` when it holds a number, else To. A To that names the account
the line signs in with (its login, digest user, From user or contact user; providers put it there)
is no called number: the call log shows none. Anything else in To, such as short direct-dial
digits, shows as it came. Neither matches an entered number, so such a call takes the line's
default destination.

The engine keeps what the request, To and `P-Called-Party-ID` carried on each line's last 10 calls,
and which place it read, until the server restarts. The line's page shows them under "Where the
last calls carried the called number" (`GET /api/trunks/{id}/called-places`,
`neopbx trunks called-places`) to accounts whose `trunk.edit` reaches every department, since To
may hold the account's name. A line made by hand picks the place there ("Called number from":
automatic, To or `P-Called-Party-ID`, stored as `inbound_source` and `inbound_header`), so a
person picks the place with the full number without running the probe. A line from a template
reads the place its template names.

A call that matches no entered number takes the line's default destination, or listens for a fax
machine first when the line has fax detection ([fax.md](fax.md#fax-detection)).

## Emergency calls

A line can be chosen as the server's or a department's emergency line only when it carries the
emergency caller ID: a line that sends its own account in From needs the caller ID in
P-Asserted-Identity or P-Preferred-Identity (on a line set up by hand, **Caller ID in**). A new
choice of another line, or a change that turns a chosen line that carries the number into one that
does not, is refused with `emergency_line_hides_caller_id` (#921). A line chosen before this check
stays chosen and first, other settings and other edits of it still save, and Home names it until
it carries the number or another line is chosen (P42a).

The order, with the engine up and in the failsafe alike (`engine.Routing.EmergencyOrder`): the
chosen emergency lines as chosen, then the lines with **Outgoing calls** on that carry the caller
ID, then those that cannot (P42), then the lines with **Outgoing calls** off in the same two parts.
Those last two groups are tried only when every other line failed (#1997); a line that cannot
carry the caller ID is never left out. Every line sends the emergency caller ID the rules give,
also when it comes last.

An emergency call rings on a line for the ring time per line before it tries the next line, or
the line's second server, with the engine up and in the failsafe alike (#2264). It is **Ring time
per line in seconds** on the Emergency calls page (`ring_seconds` of `PUT /api/emergency`,
`neopbx emergency set --ring-seconds`), else `NEOPBX_EMERGENCY_RING_SECONDS`: 30 seconds by
default, from 15 to 120. An answer is never cut, also one that comes as the ring time runs out.
The call's journal shows a line it left with its leg not answered (`no_answer`, cause 19).

**A line from which nothing comes back** does not hold the call that long. While the route has another line or
second server, the server goes on after 4 seconds, 8 over TCP and TLS, when the provider sent nothing at all, not
even `100 Trying` (#3262). It does the same when Asterisk gave no answer as it was asked for another line, and then dials that one
again (#3465). A line that answered anything keeps the ring time. Once the call was everywhere, all goes as
if that short round had not been: each silent line has its turn again, in the route's order and with its whole ring
time, and then the call goes back to the lines it left. So a provider that is back is reached as before, only a few
seconds later at most, unless a line before it is back too and rings.

A line that says nothing is not given up as long as the call goes on. While the call waits for such a line, the server
checks all silent lines and those Asterisk refused every 5 seconds, and dials one whose provider answers at once. Each
line goes before others like this once in a call, and only for some seconds when nothing comes back from it either. Then
the line that was left has its turn again. A line whose own provider answers checks may only be slow: it keeps the call
5 seconds longer. While another line rings as the last one, the server checks the silent ones every 10 seconds, and one
whose provider answers has its turn once the ringing line had its ring time. Only a line that refused the call, or
answered with an error, is not tried again.

The caller hears the ringing tone the whole time, also between two lines and while lines are checked. When no line
took the call they hear the announcement. With the default ring time no line is dialled in turn any more after six and a
half minutes, or once every line of a longer route had its turn. Each silent line then has a last try, the very last one for
up to 32 seconds, since a provider may be slow. And before the call ends, one line has rung for two minutes, since the
emergency service may answer late: the one that rings, or that rang last. A tone or an announcement without an answer counts
as ringing. Measured with every mix of lines that say nothing, only ring or refuse the call, a call nobody takes lasts at most:

| Lines | Without second servers | Each with a second server |
| --- | --- | --- |
| One | 2 min | 5 min 42 s |
| Two | 7 min 2 s | 9 min 54 s |
| Three | 9 min 46 s | 9 min 59 s |

An emergency call never ends while a line that only rang could still be tried. A line that was
left at the ring time is kept: once every line of the route has been tried, the call goes back to
the lines it left, in their order, and the last of them rings without the ring time per line,
as the last line of the route does: with the engine up until ten minutes after the start of the call and for five minutes at
least, since calling again puts the caller at the end of the emergency service's queue, in the failsafe until the caller or the
provider hangs up. A line that refused the call or failed
is not tried again. Each server of a line with a second server counts as a line of its own here.
If the last line fails at once, the call goes round the lines it left in that round once more, so
each round is shorter than the one before. The call ends only when no line is left that only rang,
or when the last line rang for its full time without an answer. A line that plays something before it answers (183 with
audio), as an emergency service whose lines are all busy, keeps the call for two minutes before the next line has its turn. The
call comes back to it like to one that rang.

Asterisk does not dial a line whose last check (OPTIONS) got no answer until a later check gets one, some
seconds later (up to two minutes over TCP and TLS, see [States](#states), and up to a minute by default on an
older Asterisk image), though the provider may only have been slow, or away for a moment. An emergency call
passes over such a line at once. When no other line took the call, the server has all lines it passed over
checked again, at the same time, and dials those whose provider answers, in their order, each with the ring
time per line (#3224). After that the call goes back to the lines that only rang. The providers have 4
seconds together. A provider that needs longer for a check gets the call all the same: before it ends, the server
sends it once to the address of each line that is left, whatever Asterisk's checks said, for 8 seconds or for the ring
time when the provider answers anything. Then all of them are checked a last time, and the caller hears that no line
took the call. Only when Asterisk itself stands still during the check is it repeated once
Asterisk goes on, for about 30 seconds at most. A line that still rings when its ring time is over is not hung up for the check:
it rings on, and as the last line when no other provider answers. The failsafe does not check a line again.
The call's page shows it in the technical details, under **Why it went there**: the line "failed", and when
its provider answered the check, the same line "tried" after it.

Below 15 seconds a line that works could be left while the provider is still putting the call
through to the control room; above 120 the engine's outbound ring time ends the dial first.

`GET /api/emergency` says what an emergency call does with the engine's own decision
(`engine.Routing.EmergencyTrunks`, which `engine.Decide` and the emergency dry run use), worked out
by `lines.Plan`:

- `routes[0]` is the route of calls without one of their own: the lines in the order the engine
  tries them, the number every line shows (`caller_id`, empty when each line shows its own main
  number) and the gap (`lines.EmergencyGap`): `none` when no line is on, `no_trunk_set` when the
  server's route has no chosen line, `trunk_off` when the chosen one is off or gone.
- Then one route per department that set its own line or number, for the departments the person
  sees with route.view. Its gap is `trunk_off` when its own line is off (`lines.DepartmentGap`).
  In multi-company mode also one per company the person sees whose own lines give its calls
  another order than `routes[0]`, since a company's own lines come before other companies'.
- In multi-company mode `last_resort` marks a line only other companies may use, which a call
  takes after every line of its company ([calling.md](calling.md#emergency-calls), decision
  P71). A line the person may not see carries the mark too, without its id or number. The page
  says, under the route's sentence, that the call takes such lines as a last resort and that the
  emergency service may then see that line's number, or that it takes only other companies'
  lines when no line of the caller's company is on.
- `outgoing_off` marks a line with **Outgoing calls** off that nobody chose for emergency calls.
  The page says, under the route's sentence, that such lines come last and that the call takes
  them only when every other line failed. Try a number marks them too.
- `second_server` says what the call does with a line's second server: `after`, right after the
  line, or `first`, first while the line runs on it, with the line right after. The page names it
  in the route's sentence ("Main line and its second server", "Main line (its second server
  first)"), and Try a number marks the line's row. Left out for a line without one and for a line
  the person may not see.
- `site_caller_ids` names, for each site the person sees, the number an emergency call from a
  phone of the site's department there shows and its `source` (`site`, `department`, `server`, or
  empty when each line shows its own). The page says it in one sentence per site.
- Try a number (`POST /api/emergency/dry-run`) takes the extension and, when one is picked, one of
  its phones (`device_id`): a phone at a site, or with a number of its own, decides the caller ID.
  The answer's `caller_id_source` says where it comes from (`device`, `extension`, `site`,
  `department`, `server`, empty when each line shows its own), and the page says it in one line.
- `callers` are the extensions and devices whose emergency calls show another number than their
  department's (at most 200, `callers_total` counts them all), in the departments the person sees.
  Only extensions the person may also see with extension.view are named, and their devices only
  with device.view.

A line the person may not see (`GET /api/trunks` does not list it) keeps its place in a route with
an empty `trunk_id` and is counted in `hidden_lines`. Sites have no emergency route of their own.
The page says the first route as one sentence ("unless" when departments or callers below have
their own), then a sentence per department and the callers behind a disclosure.

Admin home turns the gaps into the attention item `emergency` (`lines.Warning`), once the server
has a line at all: `none` (critical) to everyone with route.view, a gap of the server's route only
to someone with trunk.edit of a system role (the only one who can change it), and
`department_trunk_off` (with the first department's name and the count) to someone with
route.edit in a department whose own line is off.

`dial_code_clashes` lists the saved dial codes that call the emergency services when dialled
(feature and code), so their feature never runs ([forwarding.md](forwarding.md#dial-codes)). The
page names them in one line (up to ten, and how many more), and Admin home shows them to everyone
with route.view as the attention item `dial_code_emergency` (up to three codes in `codes`, the
first code and feature, and the count).

`number_clashes` lists the internal numbers in the departments the person sees that call the
emergency services when dialled, also behind an outside line of an outbound rule (number, kind,
department and the emergency number; [calling.md](calling.md#emergency-calls)). The page names them
in one line (up to ten, and how many more), and Admin home shows them to everyone with route.view
as the attention item `number_emergency` (up to three numbers in `numbers`, the first number, its
emergency number and the count).
