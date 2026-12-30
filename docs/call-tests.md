# Call tests

Call tests place real calls between virtual phones through the real call engine and NeoPBX's own
Asterisk image, and check the audio by frequency in both directions. They are the proof that a call
feature works: a test fails when audio flows the wrong way, is mixed with another call or does not
flow at all.

| Folder | What it is |
|---|---|
| `neopbx-server/calls` | The harness (package `calls`) and the call tests (build tag `calls`) |
| `neopbx-server/calls/faxcalls` | The fax tests, a package of their own on the same harness, so they run in a test binary and a CI run of their own |
| `neopbx-server/calls/sandbox` | Runs tests on a Docker network with no way out, starts Asterisk containers |
| `neopbx-server/calls/docker` | A small client of the Docker Engine API over its Unix socket |
| `neopbx-server/carriersim` | The carrier simulator: the phone network the tests call into and out of |
| `neopbx-server/calls/browsercalls` | The web caller in Chromium against the same Asterisk and engine (build tag `browsercalls`, [web-caller.md](web-caller.md)) |
| `.github/test-stack` | `run.sh` runs every test that needs Asterisk, `clean.sh` removes what a killed run left |

The phones are the phone farm ([phonefarm.md](phonefarm.md)), the engine is described in
[engine.md](engine.md), the configuration in [asterisk-config.md](asterisk-config.md) and the image
in [asterisk-build.md](asterisk-build.md).

## Safety rules

These hold without exception, for every test:

- No test sends a packet to a real provider or dials a real emergency service. Every trunk and
  every outside number in a test is the carrier simulator.
- Emergency routing is tested only against the simulator's emergency sink.
- No trunk login, real phone number, host name or address goes into the repository, a log or a
  golden file. The numbers in the simulator are made up: `+49 30 23125 000` to `999`, the block the
  Bundesnetzagentur reserves for that. `go run ./cmd/repotool numbers-check` holds every file
  of the repository to the reserved numbers in `neopbx-server/examplenumbers/numbers.json`.

The sandbox makes the first rule structural instead of a matter of care:

- The tests run on a Docker network created with `--internal`. Docker gives such a network no
  gateway: a container on it has no default route, and the host's firewall drops what it sends
  anywhere but the network itself.
- The test binary itself runs in a container on that network, so the phones and the engine have no
  route out either.
- `sandbox.Main` refuses to run when Docker made the network without the internal flag, and every
  Asterisk container is checked after its start: one with a default route in `/proc/net/route`, or
  an IPv6 default route in `/proc/net/ipv6_route` other than the kernel's unreachable one, fails
  the test. The test process checks its own routes the same way.
- The Docker client the tests get (`Sandbox.Docker`) makes containers only on the run's own network
  and refuses any other network, or none, before it asks Docker.
- The harness refuses a trunk that points anywhere but the carrier simulator's address
  (`calls.CheckTrunkHosts`), before Asterisk sees the configuration.

`TestNothingLeavesTheSandbox` proves the guard on every run: sending to `192.0.2.1` (TEST-NET-1,
never routed) fails with "network unreachable" in the test process, in NeoPBX's Asterisk and in
the simulator. `TestEmergencyCallToAnOutsideTrunkCannotLeave` writes an emergency trunk to that
address by hand and shows that Asterisk cannot even send the INVITE.

## Running them

They need Linux, Docker and the Asterisk image:

```sh
docker/asterisk/get.sh            # pulls or builds the image of this checkout, tags neopbx-asterisk:dev
.github/test-stack/run.sh         # everything that needs Asterisk, with the race detector
cd neopbx-server
go test -tags calls ./calls/                                   # the call tests
go test -tags calls -run TestFirstDeviceToAnswerWins -v ./calls/
go test -tags calls ./carriersim/ ./phonefarm/                 # the simulator, the farm through Asterisk
go test -tags calls ./provisioning/                            # desk phones provisioned and registered
go test -tags asterisk ./asterisk/...                          # ARI integration, the config writer
go test -tags asterisk -run TestRealAsterisk ./pbx/             # the server's link to Asterisk
go test -tags asterisk ./certs/certtest/                       # ACME against Pebble, SIP over TLS
```

`CALLS_PART=2/6` runs the second of six parts of the same length. The parts are worked out from the
time each test took (`.github/ci/seconds.json`), so a new test needs no list. When they have grown
apart, `python3 .github/ci/seconds.py <run id>` writes the times of a run of CI into that file. A
package or a job that used 80 % of its time limit goes on the list of
[flaky-tests.md](flaky-tests.md) before it is cut off. `NEOPBX_ASTERISK_IMAGE` names another image. The tests use Docker's Unix socket (`DOCKER_HOST`
may name another one) and need nothing else: no Docker command line inside, no published ports, no
fixed address ranges. Test packages and the tests in them run in parallel,
in CI eight tests of a package at once: a call test waits for most of its time.

A run that is killed can leave containers and a network behind; they carry the label
`io.neopbx.sandbox.run`, and `.github/test-stack/clean.sh` removes them.

A pull request that touches calls runs a core set of 38 tests (a call in and out, hold, transfer,
queue, voicemail, recording, fax, emergency calls, the failsafe, a restart) in the job "calls of
these changes", and beside it the tests of the areas its files belong to. `.github/ci/areas.py`
holds the core set and the areas; a new test file goes into the `calls` of its area there, and a
check says so when it is missing. The job's summary names what ran and why.

Main, the nightly run and a run by hand run every test in the job "calls through Asterisk", in six
parts side by side with `CALLS_PART`.

The image of a recipe that is not on main yet is built once per run, by the static checks. A failed test is
repeated once ([flaky-tests.md](flaky-tests.md)).

## How the sandbox works

A package whose tests need Asterisk hands its `TestMain` to the sandbox:

```go
func TestMain(m *testing.M) { os.Exit(sandbox.Main(m)) }
```

When `go test` starts the test binary, `Main` makes an internal network
`neopbx-calls-<run id>` in an address range Docker picks (named in the network, so containers can
get a fixed address on it), starts the same binary in a container from the Asterisk image on that
network (with the package folder and Docker's socket mounted, as the user who ran the tests), and
passes its output and exit status through. Inside, `Main` runs the tests. When the binary ends,
everything of the run is removed, also what a crashed test left.

Inside, `sandbox.Get(t)` gives the network, the Docker client and the test process's own address,
and `sandbox.StartAsterisk(t, spec)` starts an Asterisk container: the files are uploaded before
Asterisk starts, it waits until Asterisk is fully booted, checks the route table, and removes the
container when the test ends. `Asterisk.ControlSocket` is its control socket, for a `pbx.Control`
as the server has it: the run folder of each Asterisk is a folder the test container sees too.
`Sandbox.NewIP` hands out an address for `AsteriskSpec.IP` when the configuration has to name the
container's address before it starts, as NeoPBX's ARI does: astconf takes only a loopback or, with
`AllowPrivateAddress`, a private address for Asterisk's HTTP
server. A failed test prints the container's state first (running, or the exit code and the
signal it died of, out of memory or not, and when), then its warnings and errors, its console
output and the log files the spec names, read from the stopped container too. Asterisk runs with
`TZ=UTC` and `-g`, so a crash can leave a core in the container.

A test that fails through `must` first logs what Asterisk holds at that moment, while the calls are
still up (`calls.Explain`, `Asterisk.CallState`): every channel with its bridge, application and
variables, every bridge with its members, and the engine's adoption snapshots. A failure about
what a phone hears names the strongest frequencies of the audio no known tone explains ("other
audio 58% (425 Hz 40%)"), so a red run says what the caller heard besides the other party.

Cores and backtraces are taken by hand on a private machine, never in CI: a backtrace of a fault
in Asterisk can say more than should be public before Asterisk's maintainers have it. On a machine
whose kernel `core_pattern` is a bare `core` (the core lands in `/var/lib/asterisk`) or an absolute
path under `/tmp`, the report saves the core to `NEOPBX_CALLS_CORES` (default `neopbx-calls-cores`
in the temporary folder; the test container writes it to the host). With
`NEOPBX_CALLS_CORE_ON_FAILURE=1` a failed test's report first sends SIGABRT to an Asterisk that
still runs, so a hang leaves a core too. `.github/test-stack/backtrace.sh IMAGE DIR` then prints
every thread's backtrace with gdb in a Debian container that reads the image's exported files as
its sysroot. The image keeps its symbol tables, so the frames name Asterisk's functions, without
line numbers. A pattern that pipes to a program, as on GitHub's runners, keeps the core out of the
container, and the report says so.

### A server behind a NAT

`Setup.Outside` puts the carrier simulator on a second network, the public one, and leaves the run's
network as the office. With `calls.BehindNAT`, Asterisk's machine has a private address only, and a
router container holds the public address (`sandbox.NATHost`). The router replaces the machine's
address in the IP header and forwards port 5060 over UDP and TCP, port 5061 and the audio ports; it changes nothing in the SIP
messages. With `calls.OwnPublicAddress` Asterisk has an address on both networks. `PBX.Public.IP` is
the test process's address outside, for phones at home, and `PBX.PublicIP` the server's. The public
network takes addresses from 198.18.0.0/15, which code that tells public from private addresses takes
as public, and has no route out either.

Machine and router are the test binary in another role, so no other image is needed. The machine's
way out is a tun device, which needs `/dev/net/tun` on the host.
`NATHost.Run` runs a function of `sandbox.Checks` on the machine, where the kernel's addresses and
routes are those of a server behind a NAT.

`Setup.Names` gives the simulator host names under `.invalid`, with an IPv4 address, an IPv6 address
or both. A name server in the test process answers Asterisk's queries. `PBX.NameServer` changes the
addresses during a test, serves SRV records, and can fall silent. `Setup.Streams` lets the simulator
speak SIP over TCP and TLS too.

## The harness

```go
func TestFirstDeviceToAnswerWins(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, calls.Setup{Extensions: []calls.Extension{
		{ID: "alice", Number: "201", Name: "Alice", Devices: []calls.Device{{ID: "a1"}}},
		{ID: "bob", Number: "202", Name: "Bob", Devices: []calls.Device{{ID: "b1"}, {ID: "b2"}}},
	}})
	ctx := pbx.Context()
	out, _ := pbx.Phone("a1").Dial(ctx, "202")
	in1, _ := pbx.Phone("b1").WaitCall(ctx)
	in2, _ := pbx.Phone("b2").WaitCall(ctx)
	must(t, in2.Answer(ctx))
	must(t, in1.WaitEnded(ctx))                          // b1 stops ringing
	must(t, out.HearsOnly(ctx, pbx.Phone("b2").Tone()))  // audio both ways
	must(t, in2.HearsOnly(ctx, pbx.Phone("a1").Tone()))
	must(t, out.Hangup(ctx))
	rec, _ := pbx.WaitEnded(ctx, "c1")                   // the journal record
	// check rec.Outcome, rec.EndedBy, the legs ...
	pbx.AssertIdle(ctx)                                  // nothing left in the engine or Asterisk
}
```

`calls.Start` does, in this order:

1. With `Setup.Carrier`, starts the carrier simulator.
2. Builds an `astconf.Config` from the setup, with ARI on the address the container will get:
   one endpoint `dev-<id>` per device, hints, music on
   hold, and with the simulator the trunks `addr` (address-based, the emergency trunk) and `reg`
   (registration), the emergency caller IDs and the inbound fallback. It renders the files and
   writes them with `astconf.Apply` into a folder of the test process, as the server will.
3. Starts NeoPBX's Asterisk with that folder and fails when Asterisk warned while loading it.
   Warnings Asterisk logs by chance while it starts are not counted: pjproject's "registered
   during operation", when a trunk's first request goes out before every module has loaded
   (`sandbox.ProblemLines`).
4. Tells the simulator NeoPBX's address, where its address-based trunk sends calls.
5. Runs the call engine in the test process with an in-memory directory and journal. ARI goes
   through a small proxy in the test process so a test can cut the connection.
6. Starts a phone of the farm for every device and registers it, unless the device is `Offline`.
   A device with `SRTP` is a desk phone on SIP over TLS with SDES-SRTP: Asterisk then gets a TLS
   listener on 5061 with a throwaway certificate that names Asterisk's and the test process's
   addresses and is its own authority.

`Setup.Configure` changes the configuration before Asterisk starts, once the simulator runs.
`Setup.FaxSessions` turns on the manager interface with the server's own manager user and hands the
engine the pages of a running fax from it, as the server does; `calls.FaxTestPage`,
`SameFaxPages`, `FaxContext` and `WaitFaxResult` are the fax pages and waits the fax tests share.
`Setup.Peers` names the addresses of other phone systems of the same test that trunks may point
at, such as the other server of a bridge; `WaitEndpoint` waits until a PJSIP endpoint is online,
such as a bridge's trunk the other server registers at. A
test that takes the configuration from the store puts calling.Part's output in there; its devices
carry the store's passwords in `Device.Password`, and its trunks must still point at the simulator.

What a test can do with the `*calls.PBX`:

| Method | What it does |
|---|---|
| `Phone(device)` | The phone of a device |
| `Context()` | A context for phone steps (15 seconds) |
| `WaitEnded(ctx, "c1")` | Waits until the call has ended and the engine let go of it; returns the journal record. Call ids are `c1`, `c2`, ... in the order calls start |
| `WaitRecord(ctx, id, cond)` | Waits until the call's record meets a condition, for example answered |
| `AssertIdle(ctx)` | Fails unless the engine holds nothing and Asterisk has no channel and no bridge |
| `StopEngine()`, `StartEngine()` | Stops the engine as a stopping server does; starts a new one |
| `CutAsterisk()`, `RestoreAsterisk()` | Breaks and restores the engine's ARI connection; Asterisk and its calls go on |
| `Reconfigure(ctx, func(*astconf.Config))` | Changes the configuration through `astconf.Apply` and reloads what changed |
| `AddDevice(ctx, user, device)` | A new device while the system runs |
| `DevicePassword(device)`, `WaitOnline(ctx, device)`, `EndpointState(ctx, device)` | For a device with `WebRTC` set, which a browser registers instead of a phone: its password and its state in Asterisk |
| `Leftovers(ctx)` | What the engine or Asterisk still holds, "" when nothing (AssertIdle without failing) |
| `WaitEvent(ctx, match)` | Waits for an Asterisk event the engine got |
| `Live()`, `Journal`, `Directory`, `Config`, `Asterisk`, `Carrier`, `Farm` | What is inside |

Every test also checks, when it ends, that the engine got no Asterisk event twice. A failed test
prints the engine's events and log in order, the journal records, the live events, the
simulator's records, every phone's SIP log and NeoPBX's Asterisk log with the dialplan steps.

Rules for call tests:

- Mark them `t.Parallel()`. Each test has its own Asterisk and runs alone in it.
- Never sleep; wait for a condition (`Wait...`, `Hears...`, `WaitRecord`, `WaitEvent`).
- A phone sees the answer before the engine has bridged the call. Wait for the record's
  `AnsweredAt` before you cut the connection or check what only the bridge does.
- Check the audio both ways with `HearsOnly`, the journal and `AssertIdle`.
- Check that a new test fails when the behaviour it covers is broken.

### The take-as-fax timing

`TestAFaxTakenHalfAMinuteAfterTheAnswerStillArrives` (in `calls/faxcalls`, the fax part of CI) takes
a call from the fax peer as a fax 30 seconds after the answer, or after `NEOPBX_TAKE_AS_FAX_AFTER`:
it passes at 30 and 50 seconds and fails at 60, when the fax peer gave up
([fax.md](fax.md#take-as-fax)). To try another time by hand:

```sh
NEOPBX_TAKE_AS_FAX_AFTER=60s go test -tags calls -run TestAFaxTakenHalfAMinuteAfterTheAnswerStillArrives ./calls/faxcalls/
```

## The carrier simulator

The simulator is a second Asterisk from the same image with its own hand-written configuration in
`carriersim/etc/` (Go templates for passwords, addresses and phones). Its dialplan is the test
tool's behaviour; NeoPBX's own behaviour is never dialplan.

### What it offers NeoPBX

| Trunk | How NeoPBX connects | How the simulator tells it apart |
|---|---|---|
| Registration | registers as `neopbx-reg` with a password the simulator makes | the user `neopbx-reg` in From |
| Address-based | sends to the simulator's address, port 5060, no login | any address of the sandbox network that is not known by its user, from the start; `ConnectPBX` sets where the simulator sends its calls |
| Provider (`Options.Provider`) | registers as the provider's login at its SIP domain (`ProviderDomain`, `sip.provider.invalid`), which resolves nowhere, with the simulator's address as the outbound proxy | the login in From, or the login it answers a challenge with; the address of record is `<login>@<domain>`, so a REGISTER for any other domain is refused |

`sim.NewBulkRegistrar(ip)` puts a registrar for blocks of numbers (RFC 6140) in front of the
registration trunk, on an address of the test process. It takes a REGISTER only with a Contact
without a user and with `bnc`, and `gin` in Require and Proxy-Require and `path` in Supported, and
refuses any other with 400 (`Refused` says why). A call to a number of the block goes to the
registered Contact with the number as its user and without `bnc`, as section 5.2 asks.

NeoPBX's Asterisk registers one to ten seconds after it started; a test that needs the
registration waits for it with `sim.WaitRegistered`.

The provider trunk plays a provider that has no template, like the variant of Plusnet's that
registers at `sip.plusnet.de` through a `proxyNN` host. It takes the caller's number from one
header only (`CallerIDHeader`: `pai`, `ppi` or `from`) and only as one of its own numbers
(`Numbers`) in one form (`CallerIDFormat`); any other caller ID is replaced with its main number,
the first of `Numbers`, and the record says `CallerID: "replaced"`. A call to one of its numbers
goes back to NeoPBX through it, with the caller's number in the national form, and with
`CalledHeader` the dialled number only in that header (the Request-URI and To then name
NeoPBX's registered contact). With the provider trunk the address-based trunk no longer takes
requests from every address of the network.

### Its number plan

Numbers from NeoPBX arrive in national (`030...`), international (`0049...`, `49...`) or E.164
form; the simulator turns them into E.164 before it looks at them, and records them as dialled.

| Number | Behaviour | Helper |
|---|---|---|
| `110`, `112` (or `Options.EmergencyNumbers`; `calls.Setup.Country` sets them to that country's) | the emergency sink: answers, plays `EmergencyTone` (2800 Hz) and records the caller; with `Options.EmergencyOperator` it rings that phone instead of the tone; with `Options.RefuseEmergency` it refuses calls through that trunk with `RefuseEmergencyCode` (503 by default) | |
| `+49 30 23125 400` to `699` | fails with the SIP code of its last three digits | `FailingNumber(code)` |
| `+49 30 23125 700` to `799` | the n-th phone registered at the simulator | `PhoneNumber(n)` |
| `+49 30 23125 800` to `849` | NeoPBX's numbers through the address-based trunk | `AddressDID(n)` |
| `+49 30 23125 850` to `899` | NeoPBX's numbers through the registration trunk | `RegistrationDID(n)` |
| `+49 30 23125 91x` | rings until the caller gives up | `RingingNumber(n)` |
| `+49 30 23125 92x` | busy (486) | `BusyNumber(n)` |
| `+49 30 23125 93x` | answers and plays a tone, `x` counting the phone farm's tones from 0 | `ToneNumber(hz)` |
| `+49 30 23125 94x` | a fax machine: answers and receives a fax, over T.38 when NeoPBX offers it, else as audio; the call's record has the result in `Fax`, `ReadFile` gets its pages | `FaxNumber(n)` |
| `+49 30 23125 95x` | a fax machine that receives as audio only (G.711) | `AudioFaxNumber(n)` |
| `+49 30 23125 96x` | a fax machine that receives as audio, and is busy (486) while `SetFaxBusy(ctx, n, true)` made it busy | `BusyFaxNumber(n)` |
| anything else | 404 | |

`SendFax` sends a TIFF to NeoPBX the way a fax machine of the outside world does, over T.38 or as
audio ([fax.md](fax.md)).

`carriersim.StartAdapter` starts a third Asterisk that plays an analogue adapter registered as a
device of NeoPBX, with a fax machine on its phone port. The machine speaks audio only, over a wire
that carries no T.38, and the adapter turns the audio into T.38 towards NeoPBX and back
(`FAXOPT(gateway)`), or refuses T.38 with `AudioOnly`. `Adapter.SendFax` dials a number on the
machine, `WaitFax` waits for a fax sent or `Received`, `ReadFile` gets the pages.

### What a test does with it

```go
sim := carriersim.Start(t, carriersim.Options{Phones: []carriersim.Phone{{User: "outside"}}})
outside, _ := sim.RegisterPhone(ctx, farm, "outside")     // a phone of the outside world
key, _ := sim.Call(ctx, carriersim.CallRequest{          // a provider delivers a call to NeoPBX
	Trunk: carriersim.Registration, To: carriersim.RegistrationDID(7),
	From: carriersim.National(carriersim.PhoneNumber(42)), Name: "Outside Caller",
	PAI: true, Anonymous: true, Tone: phonefarm.Tones[7],
})
rec, _ := sim.WaitRecord(ctx, func(r carriersim.Record) bool { return r.Key == key && r.Ended() })
emergency, _ := sim.WaitRecord(ctx, func(r carriersim.Record) bool { return r.Emergency() })
```

`Call` sends the caller ID exactly as given: E.164 with or without plus, national, with
P-Asserted-Identity, anonymous (From says anonymous; with `PAI` the number goes only into
P-Asserted-Identity with `Privacy: id`). `AnonymousFrom` sends an anonymous From and the number in
P-Asserted-Identity without a Privacy header, and `Privacy` adds that header to a From that names
the caller. Once NeoPBX answers, the caller plays the request's tone.
A phone at the simulator that dials a NeoPBX number calls through the trunk the number belongs to,
with its own number as caller ID, so both ends are phones of the farm and the audio is checked
both ways.

Every call the simulator sees is a `Record`: where it came from (`pbx`, `phone`, `test`), the trunk,
the number as dialled, the caller ID as Asterisk read it, the raw From, P-Asserted-Identity and
Privacy headers, when it was answered and ended, the hangup cause and the simulator's own dial
result. The dialplan writes them as `SIMREC` lines to `carrier.log`, and `Records` reads them.

## What the tests cover

| File | Tests |
|---|---|
| `calls/calls_test.go` | a call both ways, caller and callee hang up, two devices where the first answer wins, the caller gives up while it rings, the ring timeout, busy on every device, one busy and one ringing, a callee that is not registered, an unknown number, two calls at once, DTMF both ways, hold with music on hold, desk phones on TLS with SDES-SRTP calling each other and a plain RTP phone, a G.722 phone calling a G.711 phone, an Opus phone and a G.711 phone calling each other, a WebRTC phone of the farm (WebSocket, ICE, DTLS-SRTP, Opus) and a desk phone calling each other |
| `calls/behind_nat_test.go` | the addresses in Via, Contact, From and the SDP and the audio of calls between an inside phone, a phone at home and the provider: behind a NAT over UDP, and over TCP and TLS, and with a public address of its own; the check of the external address on a machine behind a NAT (#156) |
| `calls/ipv6_line_test.go` | a line that reaches its provider by name over IPv6: a name with an IPv6 address only, with both, and with both set to IPv6; registration, calls and audio on that version (#2657) |
| `calls/external_name_test.go` | the server's own service behind a NAT with a host name as the external address: 112 and calls outside after a change of the address, a reload without a record, a reload with a silent name server, restarts of Asterisk and of the server in silence, in the failsafe, and with no address ever known (#2980) |
| `calls/provider_dns_test.go` | the server's own service with SIP over IPv6 on: a line follows its provider's name and the server's routes between IPv6 and IPv4 while a call stays up, and goes where the SRV records lead (#2972, #2981) |
| `calls/web_caller_outside_test.go` | a web caller on the public network and a server behind a NAT, calls each way with audio by ICE (#2971) |
| `calls/farm_test.go` | abilities of the farm's phones that the product's configuration does not ask for, turned on in Asterisk's custom folder for the test: a registration and a subscription granted for four seconds are renewed, and a phone that does not renew is no longer called; early media both ways with PRACK on both legs; a phone with symmetric RTP heard by a server whose SDP names a wrong address, and one without it not; keys as SIP INFO turned into RFC 4733 and back; a phone on IPv6 and one on IPv4 calling each other; session timers refreshed by the phone on one leg and by Asterisk on the other |
| `calls/connection_test.go` | the engine loses ARI during a call and gets it back (the call goes on, new calls take the failsafe), a call that ended meanwhile is cleaned up, a new engine clears calls it does not know, registrations reach the engine once the first device exists |
| `calls/transfer_test.go` | a blind transfer by a phone with the connected line on both phones, ring back to the transferrer, an attended transfer by a phone, call waiting and switching between calls, hold through the API, a call of three, an inbound call transferred to an outside number of the simulator ([transfers.md](transfers.md)) |
| `calls/routing_test.go` | with `Setup.Routing` (`calls.SimRouting`): a DID call with audio both ways, an outbound call with the caller ID in the trunk's format, an anonymous call, failover on 503 and none on 486, a blocked number, an emergency call from a barred device, the trunk call limit, emergency calls in multi-company mode through the company's own line first and another company's last, a 403 on a line under a connection test that takes the next line ([calling.md](calling.md)) |
| `calls/slowprovider_test.go` | a provider whose packets come 1.5 seconds late (a relay in the test process) and whose first unregister is answered 12 or 16 seconds late: Test connection ends still trying and the line is signed in again; the sign-in Asterisk scheduled waits for the unregister and goes out within seconds of its final answer, with no second unregister; an explicit unregister cancels it; a password change while it waits takes effect ([lines.md](lines.md#test-connection), #898, #1314) |
| `calls/forwarding_test.go` | with `Setup.Destinations` and `Setup.DialCodes` (package `forwarding`): a no-answer forward to another extension with audio, do not disturb sending an outside caller back out to the simulator, my mobile ringing with the desk phone and accepting with 1, the status dial code ([forwarding.md](forwarding.md)) |
| `calls/blf_test.go` | with `Setup.Presence`: BLF lamps and presence for every state through dialog-info and PIDF subscriptions, a subscription across departments refused, directed and group pickup with audio both ways, a pickup from another department refused, the message lamp ([presence.md](presence.md)) |
| `calls/ringgroups_test.go` | with `Setup.Extend`: a hunt that moves to the next member, ring all, a page whose devices hear only the caller while the caller hears nothing, intercom with its auto-answer headers and audio both ways ([ring-groups.md](ring-groups.md)) |
| `calls/ivr_test.go` | with `Setup.Engine`: an IVR menu called from the simulator's phone takes a key as RFC 4733 and as a tone on a trunk with in-band DTMF, a phone dials an extension during the menu, closed office hours send a caller past the menu ([ivr.md](ivr.md)) |
| `calls/callflows_test.go` | with `Setup.Engine` and `callflows.Runtime`: a call flow called from the simulator's phone plays its menu, takes a key and an order number, asks an HTTP server in the test process through the SSRF guard, follows a condition and transfers the caller to an extension with audio both ways, or says goodbye when the server does not know the order ([call-flows.md](call-flows.md)) |
| `calls/monitor_test.go` | with `Setup.DialCodes` and `RunInEngine` (package `monitor`): listen, whisper and barge by dial code, who hears whom checked by frequency, a mode change by key, the session ending with the call ([supervisor.md](supervisor.md)) |
| `calls/faxcalls/fax_test.go` | with `Setup.Extend` and the fax service: a fax from the simulator into a fax box and one from the console out to the simulator, each over T.38 and as audio, compared page by page, and a fax machine detected on a voice number ([fax.md](fax.md)) |
| `calls/faxcalls/silent_line_test.go` | the server of a fax's first line sends nothing back: the next line is dialled after about 4 seconds, and the page arrives as it was sent (#3390) |
| `calls/faxcalls/progress_test.go`, `service_test.go` | with `Setup.FaxSessions` (the manager interface with the server's own user): three pages out and in over T.38 and as audio report each stage and page in order, cancel mid-page ends the call with the page that went over, and through the fax service a busy fax machine gives the retry state before the fax goes out, and a cancelled fax keeps its page and is not tried again ([fax.md](fax.md#progress)) |
| `calls/faxcalls/faxlisten_test.go`, `faxlisten_dest_test.go`, `faxlisten_more_test.go` | fax detection next to the call: a number that listens rings Alice's phone as fast as one that does not (the medians of three calls each, within a second) while the caller hears ringing in the answered call, a fax stops the ringing phone and a ring group as answered elsewhere and lands page by page, an answered voice call stays a call with audio and keys both ways, a ringback tone and a steady 1100 Hz tone, a person takes a call from the fax peer as a fax and someone not on it cannot ([fax.md](fax.md#fax-detection)) |
| `calls/faxcalls/faxlisten_missed_test.go` | the fax peer hangs up right after the calling tone took the call from Alice's ringing phone: her phone stopped as answered elsewhere and the call is her missed call (`missed`); a voice call nobody answers on a listening number hears the congestion tone after the ring time and ends as not answered with cause 19 ([fax.md](fax.md#a-detected-fax-that-brings-no-page-is-a-missed-call)) |
| `calls/faxcalls/adapter_test.go` | a fax machine behind an analogue adapter in T.38 gateway mode: its page into a fax box and to the simulator's fax machine, the simulator's page to the machine, each over T.38 and compared page by page, and the machine behind an adapter without T.38 into a fax box as audio ([fax.md](fax.md)) |
| `calls/faxcalls/faxvoicemail_test.go` | a page from the fax peer to a listening number whose destination is a voicemail box that records at once (no sound pack): the fax lands, and the box and Asterisk's recording folder stay empty ([fax.md](fax.md#fax-calls-are-not-recorded)) |
| `calls/faxcalls/fax_printed_test.go` | two documents printed to the desktop app's fax printer and joined into one fax, sent from NeoPBX to the simulator over T.38 and as audio and compared page by page with the printer's pages ([desktop-fax.md](desktop-fax.md)) |
| `calls/parkconf_test.go` | a phone parks a call by transfer and another takes it by dialling the slot, a parked call comes back to the parker's phone, three phones in a conference room hear each other and a muted person goes quiet, a room's PIN, a shared desk phone that logs in by code and PIN and then rings for the extension ([parking.md](parking.md), [conferences.md](conferences.md), [hot-desking.md](hot-desking.md)) |
| `calls/late_return_test.go` | Asterisk stands still as it is asked for the next phone of a parked call that comes back, or of a transfer: the caller is not hung up, the phone rings a moment later, and no channel of an earlier try stays (#2995) |
| `calls/recording_cut_test.go` | the file of a mixed recording keeps the time of the call while keys are pressed (RFC 4733, in the audio, SIP INFO, G.722, Opus, held for two seconds, as it starts and as it stops), a pause and a stop are where the entry says also when Asterisk stops late, and a conference's file ends before whoever missed the notice speaks (#2996) |
| `calls/door_test.go` | a farm phone plays a door station: a listed person's key opens it with the code as telephone events and as SIP INFO, the keys and the code others press do not reach the station, the recording holds silence meanwhile and the code is nowhere in it, also when the call is held and opened again; a phone outside opens it only as the number a listed person sent the door on to; keys in a conference room do not reach a station in it ([doors.md](doors.md)) |
| `calls/failsafe_test.go` | with the engine stopped: an emergency call reaches the emergency trunk with the device's or the server's caller ID and audio both ways, other numbers are refused, inbound calls through either trunk ring the fallback with audio |
| `calls/bulk_registration_test.go` | a line signs in for a block of numbers at a registrar that takes nothing else, calls to two numbers of the block reach their extensions, a call out shows a number of the block; an ordinary registration is refused there (#211) |
| `calls/block_lines_test.go` | two blocks of numbers as two lines at the same address, the second from Plusnet's template: each call comes over its block's line and goes out over it (#104) |
| `calls/emergency_location_test.go` | an emergency call with the caller's place over a line that sends nothing back goes out without it after four seconds; a late answer to the first is ended at once and the caller keeps the one call with sound; a line that says it is trying keeps the call, and one that refuses it with 403 gets it again without the place; Asterisk stands still as it is asked about the silent line: a provider that answers meanwhile keeps the call, a silent one gets it without the place; turning the setting on reaches an Asterisk that runs (#2696) |
| `calls/emergency_notice_test.go` | the people on site are called, get a message and a mail while an emergency call is up, also when the caller gives up at once (#2696) |
| `calls/emergency_unsaved_test.go` | the server restarts during an emergency call of which nothing is saved: a caller nobody was connected to reaches the next line, whether theirs goes before the start or after it, and one who was connected is not put through again after the emergency service hung up |
| `calls/emergency_start_frozen_test.go` | the server restarts during an emergency call, and Asterisk is frozen for 7 seconds at the new one's first question. The call rings: the line's answer connects the caller, also when it came meanwhile, and the next line has its turn after the ring time. The last server kept the call without a line as it stopped: the caller stays, and reaches the line that is back by then (#3230, #3271) |
| `calls/emergency_late_hangup_test.go` | the hang-up of an emergency call's first line reaches Asterisk only after the line's answer: the caller is connected, and goes on to the next line when Asterisk carries it out (#3246) |
| `calls/emergency_ring_test.go` | the carrier simulator's emergency sink rings without answering on the address line (`carriersim.Options.RingEmergency`): with the engine up and in the failsafe an emergency call leaves it after the ring time per line and reaches the sink on the registration line; with the sink answering late there (`AnswerEmergencyAfter`) and the registration line refusing, the call goes back to the address line and is answered ([lines.md](lines.md#emergency-calls), #2264) |
| `calls/meeting_room_test.go` | the engine dials a meeting's room by its address on the meetings' endpoint, a stand-in for LiveKit SIP takes the call, and then the phone the meeting calls rings and has it |
| `calls/emergency_unanswered_dial_test.go` | Asterisk is frozen as it is asked for the first line of an emergency call, and nothing comes back from the other one: the call leaves that one after 4 seconds and goes out over the first, which has it once (#3465) |
| `calls/emergency_queue_test.go` | the emergency service plays an announcement before it answers, for three minutes on the only line, and for 40 seconds with another line to go and a ring time of 15, also when the server restarts meanwhile: the call stays there, and the service gets one call (#3502) |
| `calls/emergency_silent_line_test.go` | an emergency call and a line whose server sends nothing back: the other line has the call after 4 seconds; the silent one takes it when it is back while the other only rings; and one Asterisk refuses, because its provider needs longer than 3 seconds for a check, is reached by its address (#3262). A line's second server that is back while the first says nothing has the call within seconds. A provider that needs 12 seconds for its first word has the call by the very last dial, as the only line and as the last of two |
| `calls/emergency_unchecked_line_test.go` | the provider is away as Asterisk checks lines of the emergency route, and back before the next check: once no other line takes the call they are checked again, and it goes out over the first that is back as before, with everything the provider sees; for the only line, the first or the last of two, both, a line's second server, by name over TCP, TLS, IPv6 and with several addresses, and through a proxy; with the caller's location. One to three lines whose providers are gone, or have a certificate for another name: the call ends after the same 4 seconds; a caller who hangs up during the check leaves no call. A line that rings at the end of its ring time rings on while another is checked, and its answer connects. Asterisk stands still for 6 seconds as the check begins: the call goes out once it goes on. A line that answered stays available when an older check runs out (#3224). Six calls at once with six lines of which one is back, while the server asks Asterisk for much else and reloads: all get through. The checks go over Asterisk's control socket |
| `calls/down_line_test.go` | the provider of a line is away as Asterisk checks it, with ten minutes to the next check: Asterisk asks the line again, on an image before build level 15 the server, and it takes calls about half a minute after the provider is back at the latest |
| `calls/moved_media_test.go` | a web phone's audio comes from another address during a call: after an ICE restart while it was silent for 30 seconds and while it speaks, and without one. The server follows it once a packet from there passed its signature check, a packet counts once and so does a key, and a phone without DTLS-SRTP is heard from the address it began with (#3314) |
| `calls/line_check_test.go` | a line whose provider is away is asked every 8 seconds although its interval is ten minutes, each address of its name once, and a phone that is away is not; soon after the provider is back the line is up and asked at its interval again, and an emergency call without the server goes out over it (`line-check.patch`, #3224). A line that sends the caller's place has two endpoints and is asked once at a time, by Asterisk or on an older image by the server |
| `calls/emergency_forms_test.go` | every form of 110 and 112 (`+49112`, `0049112`, `+49 (0) 112`, `#31#112`, ...) reaches the emergency sink as the bare number from a device that may not call outside, with the engine and through the failsafe; also with tones, URI parameters, a pause, a wait or `ext`, or a send key after it, also a run of them (`112,1`, `112;phone-context=+49`, `112p4`, `112ext5`, `112#`, `112##`, `#31#112##`, `9112##`), and after any number of codes that hide or show the number (`#31#*31#112`, `#31#*31#9112`, `9#31#*31#112`); numbers that only look like one (`1120`, `+491120`, `+43112`, `49112`, `112a`, `11##2`, `11p2`, `11ext2`, `112e5`) do not ([calling.md](calling.md)) |
| `calls/store_failsafe_test.go` | with the engine stopped and the configuration calling.Part writes from a store: an emergency call through a department's own trunk on a server without one (in the 0112 form), the next trunk after a 503, and the server's trunk once it has one |
| `calls/bridge_test.go` | two NeoPBX servers, each with its own Asterisk and engine, joined by a bridge (one accepts, the other registers with what the pairing code carries): calls both ways by prefix with audio both ways and the caller's number with the prefix, a number the other side does not have ([bridges.md](bridges.md)) |
| `calls/dialled_test.go` | `*31#` before a number shows the caller's number at the simulator, URI parameters after it are dropped, and the tones after it (`,,5`) reach the outside phone once it answered ([calling.md](calling.md)) |
| `calls/country_test.go` | Austrian, Swiss, French, Italian, Luxembourg and British servers send forms of their emergency numbers ("0144", "+43(0)140", "01415", "#31#+41143", "15", "365115", "0118", "+352113", "141999") to the emergency trunk, with the engine and through the failsafe; lookalikes such as "1330", "14140", "+41144" in Austria, "150" or "1522" are not emergency calls |
| `calls/music_test.go` | hold plays the uploaded music on hold class of the holding phone, converted the way the music routes convert it; a device held to emergency calls reaches the emergency sink and nothing else ([media.md](media.md)) |
| `calls/sandbox_test.go` | the guard |
| `calls/attack` | a SIP scanner in a container of its own blocked through Asterisk's security events and ACL while a real phone keeps calling, the block through a server stop and restart, an allow entry ([security.md](security.md)) |
| `calls/realnet_test.go` | the real-network smoke test against the simulator's provider trunk: the trunk made with its settings and password on standard input, the probe, the smoke run, the cap and a number off the list refused, the password in no log or file ([real-network-test.md](real-network-test.md)) |
| `calls/move_test.go` | a person's devices: the others stop with `Reason: SIP;cause=200` when one answers or declines, and a call moves to another device with audio both ways before and after, internal, inbound and outbound over a trunk, a queue call and a recorded call whose file holds both parties before and after ([own-devices.md](own-devices.md)) |
| `calls/browsercalls` | the web caller in Chromium: calls both ways, hold, keys, mute, two tabs, a dropped socket, sign-out, two browsers of one person, moving and taking a call ([web-caller.md](web-caller.md)) |
| `carriersim/sim_test.go` | the simulator: tone, ringing, busy and failing numbers, number formats, the emergency sink with and without operator, phones calling each other, both trunks and every caller ID format |
| `phonefarm/asterisk_calls_test.go` | the phone farm through Asterisk: registration, audio, hold, DTMF |
| `asterisk/ari/integration_test.go` | the ARI client against Asterisk (tag `asterisk`) |
| `asterisk/astconf/asterisk_test.go` | the generated configuration in a real Asterisk (tag `asterisk`) |
| `provisioning/e2e_calls_test.go` | fake Snom and Yealink phones fetch their files over TLS with a device certificate, register with the credentials in them, call with audio both ways, and get check-sync NOTIFYs through Asterisk ([provisioning.md](provisioning.md)) |
| `pbx/asterisk_test.go` | the server's link: first start on an empty folder, reload of a settings change, restart for a transport change, the failsafe after the server stops (tag `asterisk`) |
