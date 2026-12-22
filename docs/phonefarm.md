# Phone farm

The phone farm is a Go test harness of virtual SIP phones, in `neopbx-server/phonefarm`. Each
phone registers, calls, answers, holds, transfers and sends DTMF like a desk phone, plays a sine
tone of its own frequency during every call and checks what it hears by frequency. A test fails
when audio flows the wrong way, is mixed with another phone's audio or does not flow at all.

Every call feature of NeoPBX gets a phone farm test against a real Asterisk. The package also
has self-tests that run without any PBX in the normal `go test`.

## Writing a call test

```go
func TestInternalCall(t *testing.T) {
	f := phonefarm.New(t, phonefarm.WithRegistrar("203.0.113.10:5060"))
	ctx := f.Context() // ends after 10 seconds or with the test

	alice := f.Phone("dev-alice", phonefarm.Password("pw-a"), phonefarm.DisplayName("Alice"))
	bob := f.Phone("dev-bob", phonefarm.Password("pw-b"))
	must(t, alice.Register(ctx))
	must(t, bob.Register(ctx))

	out, err := alice.Dial(ctx, "101")
	must(t, err)
	in, err := bob.WaitCall(ctx)
	must(t, err)
	must(t, in.Ring(ctx))
	must(t, out.WaitRinging(ctx))
	must(t, in.Answer(ctx))
	must(t, out.WaitAnswered(ctx))

	must(t, out.HearsOnly(ctx, bob.Tone()))   // bob's audio reaches alice
	must(t, in.HearsOnly(ctx, alice.Tone()))  // and alice's reaches bob

	must(t, out.Hold(ctx))
	must(t, out.HearsSilence(ctx))
	must(t, in.HearsOtherAudio(ctx))          // music on hold, not a phone
	must(t, out.Resume(ctx))

	must(t, out.SendDTMF(ctx, "123#"))
	must(t, in.WaitDTMF(ctx, "123#"))

	must(t, in.Hangup(ctx))
	must(t, out.WaitEnded(ctx))
}
```

Rules that keep these tests fast and stable:

- Never sleep. Every `Wait...` and `Hears...` call waits for its condition and returns as soon
  as it holds, or fails when the context ends. The error says what the phone heard instead, for
  example `alice did not hear 1700 Hz: context deadline exceeded; heard silence (-96 dBFS)`.
- Use `f.Context()` for one step or the whole test. Give a check that is meant to fail its own
  short context.
- The farm closes every phone when the test ends: answered calls get a BYE, outgoing calls that
  still ring a CANCEL, incoming ones a 480. All phones hang up before any of them stops, so each
  far side still answers. No goroutine or socket stays behind (`TestNoLeaks` checks this). An answer
  that never got its ACK keeps closing waiting until sipgo's next repetition of the 200 OK, at
  most 4 seconds. When the test failed, the farm prints each phone's log: every SIP message it
  sent and received, media events and errors, with RFC 3339 UTC timestamps.

### Phones and calls

| What | How |
|---|---|
| Start a phone | `f.Phone(user, options...)`, or `NewPhone(Config)` without a farm |
| Options | `Password`, `AuthUser`, `DisplayName`, `Codecs`, `Tone`, `SendsDTMF`, `UsesTransport`, `Configure(func(*Config))` |
| Transports | UDP (default), TCP, TLS, and SIP over WebSocket (RFC 7118) as WS and WSS; `Config.WebSocketPath` names the registrar's WebSocket path, `/ws` for Asterisk |
| Codecs | PCMU and PCMA, and G.722 in its 8 kHz mode: the phone codes its 8 kHz audio as G.722's low band and leaves the high band at rest, and hears the low band of what arrives. Every table tone lies in the low band, so a full G.722 peer such as Asterisk hears it. The code is ported from Asterisk's `codecs/g722` (see `phonefarm/UPSTREAM.md`). Opus in mono with 20 ms packets, offered as `opus/48000/2` with payload type 111: it codes the phone's 8 kHz audio and hears the part below 4 kHz of what arrives |
| SRTP | `Config.Media = SDESSRTP`: the phone offers and takes only RTP/SAVP with an `AES_CM_128_HMAC_SHA1_80` key in `a=crypto` (RFC 4568), refuses plain RTP with 488, and drops packets that fail the SRTP check. Keys come from [pion/srtp](https://github.com/pion/srtp) (MIT) |
| WebRTC media | `Config.Media = DTLSSRTP` with `Config.DTLS = farmdtls.New()` (package `phonefarm/farmdtls`): the phone offers and takes only UDP/TLS/RTP/SAVPF with ICE and `rtcp-mux`, as a browser does. It names one host candidate and answers connectivity checks; the phone that placed the call checks the far side's candidates and nominates one. The SRTP keys come from the DTLS handshake, which fails when the far side's certificate does not have the fingerprint of its SDP. One DTLS connection lasts the whole call, through holds. The phone sends no RTCP and ignores what arrives. In the call tests, `calls.Device{WebRTC: true, FarmPhone: true}` puts such a phone in the browser's place, on Asterisk's WebSocket and with Opus first |
| Farm defaults | `WithRegistrar`, `WithDomain`, `WithIP`, `WithTransport`, `WithTLSConfig`, `WithStableWindow`, `WithTimeout` |
| Register | `Register(ctx)`, `Unregister(ctx)`; digest MD5 and SHA-256; a refusal is a `*StatusError` with the code. The phone renews the registration when half of the time the registrar granted is over (`Config.RegisterExpires`, 300 seconds asked for by default) and stops when the registrar refuses |
| Leave things to run out | `Config.NoRefresh`: the phone renews neither registrations nor subscriptions, as one that lost its power |
| Challenges | the phone answers a 401 or 407 to any request once, also inside a call (re-INVITE, REFER, NOTIFY, BYE); the ACK of a re-INVITE carries the same credentials |
| Place a call | `Dial(ctx, target)`: a number or user goes to the registrar, `user@host` and `sip:` URIs go there directly |
| Take a call | `WaitCall(ctx)`, then `Ring`, `Answer` or `Reject(ctx, phonefarm.Busy)` (486), `Decline` (603) or any code |
| Early media | `Progress(ctx)` sends 183 with the phone's SDP before the answer: the phone plays its tone and hears the caller, and `Answer` goes on with the same media. A calling phone hears early media; with `Config.EarlyMedia` it also sends its tone before the answer |
| Reliable provisional responses | `Config.PRACK`: the phone requires `100rel` in the calls it places and confirms each reliable response with PRACK (RFC 3262). When its caller takes them, `Ring` and `Progress` repeat their response until the PRACK comes, and return then |
| Session timers | `Config.SessionExpires` and `Config.SessionRefresher` (RFC 4028): the side that refreshes sends a re-INVITE at half of the time, the other hangs up when none came; `SessionRefreshes()` counts them. A 422 ends the call: the phone does not try again with a longer time |
| Follow a call | `WaitRinging`, `WaitAnswered` (a `*StatusError` with the final code when the call fails), `WaitFailed` (returns the code), `WaitEnded`, `State`, `Status`, `EndedByRemote` |
| End a call | `Hangup(ctx)`: CANCEL while it rings, BYE once answered |
| Caller ID and headers | `Remote()` (user, display name, URI), `Header(name)`, `Headers(name)` of the INVITE (incoming) or the newest response (outgoing) |
| Connected line | `Identity()` and `WaitIdentity(ctx, user)`: the P-Asserted-Identity of the far side's newest re-INVITE, which Asterisk sends after a transfer; `Remote()` until one came |
| Hold | `Hold` (sendonly), `HoldInactive`, `Resume`; with an ended context they fail and send nothing; `RemoteHold()` and `WaitRemoteHold(ctx, held)` for the far side's hold |
| Transfer | `Transfer(ctx, target)` (blind, REFER), `AttendedTransfer(ctx, consult)` (REFER with Replaces), `AttendedTransferTo(ctx, consult, target)` (Refer-To names the target, a number or a URI, and carries Replaces, as desk phones do; consult may still ring), `WaitTransferResult` (the final code from NOTIFY) |
| Being transferred | a phone follows a REFER by itself, as a desk phone does; `WaitReferredCall` returns the new call, `Replaces()` names the call an incoming INVITE replaced |
| DTMF | `SendDTMF` (RFC 4733 by default; `SendsDTMF` or `Config.DTMF` choose in-band tones or SIP INFO with `application/dtmf-relay`), `SendDTMFInband`, `WaitDTMF(ctx, keys)`, `DTMF()`; received keys come from RFC 4733 events, in-band tones and SIP INFO |
| Subscriptions | `SubscribeMWI`, `SubscribeDialog`, `SubscribePresence`, `Subscribe(ctx, event, target, accept)`, then `Wait`, `WaitDialog`, `WaitPresence`, `Latest` and `Notifications`; the phone renews a subscription inside its dialog like a registration (`Config.SubscribeExpires`, 600 seconds), and `Refresh` does it at once; `MessagesWaiting`, `Dialog` (state, direction, hold, the other side), `Presence` (basic, note, the person's presence) read the bodies; NOTIFY without a subscription lands in `Phone.Notifications` |
| User agent | `UserAgent(name)`: the User-Agent of every request; Asterisk adds the person's presence to PIDF for Digium and Sangoma phones |
| RTP | `Stats()`: packets sent, received and lost, the senders' addresses (`LastSource`) and the number of SSRCs |
| Symmetric RTP | `Config.SymmetricRTP`: the phone sends to the address the far side's RTP comes from, once some came, instead of the one in its SDP |
| IPv6 | `Config.IP` with an IPv6 address: SIP, SDP and RTP run on it |
| Break audio on purpose | `Mute(true)` sends silence, `PauseRTP(true)` sends nothing, `SetTone` and `PlayTones` change what the phone plays |

A phone with a registrar sends every request to the registrar, as an outbound proxy. Phones that
call each other directly have no registrar. A UDP phone sends every request from its own SIP
socket, also those inside a call to a far side whose Contact is not the address it sends from.

## Audio checks

Every phone plays a continuous sine tone of its own frequency while it is in a call and not on
hold, at about -12 dBFS. What it receives is decoded and cut into 20 ms blocks (160 samples), and
the Goertzel algorithm measures how much of a block's energy lies at a given frequency.

| Check | Passes when |
|---|---|
| `Hears(ctx, hz)` | the tone holds at least a quarter of the energy of every block in the stable window (200 ms by default). Other tones may be mixed in, as in a conference. |
| `HearsOnly(ctx, hz)` | the tone holds at least 80 % and no other table tone more than 5 % of every block in the window. It fails at once when another table tone is present in the whole window: the audio is mixed or crossed. |
| `HearsSilence(ctx)` | no block above -47 dBFS arrived for a whole window that starts when the check starts. Missing packets count as silence. |
| `StopsHearing(ctx, hz)` | a whole window that starts when the check starts has none of the tone: a party that left a call of three is no longer heard. |
| `HearsOtherAudio(ctx)` | in a doubled window, at least half of the blocks are audible and the table tones together hold less than half of their energy: music on hold, a prompt, a ring-back tone. |

Audio counts only if it arrived in the last window and the newest block is at most 100 ms old,
so a tone that stopped a moment ago does not pass a check now.

### Tone table

The farm gives its n-th phone `Tones[n % 8]`:

| Phone | 1st | 2nd | 3rd | 4th | 5th | 6th | 7th | 8th |
|---|---|---|---|---|---|---|---|---|
| Hz | 1550 | 1700 | 1900 | 2000 | 2200 | 2500 | 2700 | 2800 |

How they were chosen (`TestToneTable` checks all of it):

- Each is a multiple of 50 Hz, so it fills whole cycles in a 20 ms block and the Goertzel filters
  of two table tones do not see each other.
- They lie between 1500 and 3000 Hz, well inside the G.711 band, and survive A-law and mu-law
  with more than 95 % of their energy at the tone (`TestTonesSurviveTheCodecs`).
- They keep at least 60 Hz from the DTMF frequencies (697 to 1633 Hz), the dial, ring and busy
  tones of Germany and North America (350, 425, 440, 480, 620 Hz), the special information
  tones (950, 1400, 1800 Hz), the 1004 Hz test tone, the fax tones (1100, 2100 Hz) and 2600 Hz.
- Their second and third harmonics, folded at 4 kHz, keep 60 Hz from every other table tone and
  from DTMF.

### DTMF

RFC 4733 events go out with payload type 101, or what the far side's SDP names, and on
Opus's 48 kHz clock when the call uses Opus and the far side takes them there: one packet per
20 ms for 100 ms with a growing duration, three end packets, then 60 ms of normal audio. In-band
DTMF plays both frequencies for 100 ms at the same total level, then 60 ms of silence; the
receiver counts a key after two blocks in a row and again only after a block without it.

## Libraries

SIP runs on [sipgo](https://github.com/emiago/sipgo) v1.7.4 (BSD-2-Clause): transports, the
transaction layer, dialogs and digest authentication. The farm builds its phones on top: SDP
offer and answer, hold, REFER and NOTIFY, Replaces, SUBSCRIBE, and its own RTP sender and
receiver with G.711. SRTP packets are protected and checked with pion/srtp v3 (MIT).

Opus is [darui3018823/opus](https://github.com/darui3018823/opus) v1.9.1 (BSD-2-Clause), a port of
libopus in pure Go that the server already uses for Discord. So the farm adds no module for it, and
the test binaries build without cgo and without libopus.

sipgo v1.7.4 and v1.7.5 mark a client transaction done before they set its error when it is
terminated. A phone that closes while a CANCEL of its call waits for an answer ends that
transaction, and sipgo then reads the status code of an answer that is not there. The farm takes
that one panic while the phone is stopping and ends the call (`sipgoWaitAnswer` in `call.go`).

The plan named [diago](https://github.com/emiago/diago) for media. A spike with v0.42.2 found:

- It plays and records audio streams well, but the farm needs to break the audio path on purpose
  (mute, stop RTP, swap the tone), see each packet's source address, count loss per sender and
  hold with sendonly and inactive. diago's readers and writers hide most of that, and its hold
  always offers sendonly.
- It pulls in Pion WebRTC, ICE and an Opus binding in cgo that the farm does not need.
- Its DTLS comes from [pion/dtls](https://github.com/pion/dtls), which the farm uses directly.
- It is at version 0.x with frequent API changes, and it is MPL-2.0 (compatible, but one more
  licence to track).

A small RTP layer of our own was less code than wrapping diago.

The DTLS handshake is pion/dtls v3 (MIT). Only the package `phonefarm/farmdtls` imports it, and only
tests import that package: `phonefarm` itself is part of the server binary, because the
[real-network test](real-network-test.md) (`neopbx-server realnet`) calls with its phones. The STUN
messages ICE needs are a small file of the farm (`ice.go`), checked against the samples of RFC 5769.

## Running against Asterisk

`asterisk_calls_test.go` registers two phones at NeoPBX's Asterisk image and calls through the call
engine: audio both ways, hold with music on hold, RFC 4733 DTMF both ways, hang up and unregister.
It builds only with the tag `calls`, and with that tag the package's tests run in the sandbox, on a
Docker network without a way out:

```sh
docker/asterisk/get.sh
cd neopbx-server
go test -tags calls ./phonefarm/
```

The harness that starts Asterisk and the engine and gives a test its phones is described in
[call-tests.md](call-tests.md); the call tests there use the farm the same way.

CI runs it in the job "calls through Asterisk". The job "phone farm" vets the `calls` tag and runs
the self-tests five times in a row with the race detector.

## Not covered yet

- ICE beyond one host candidate: STUN and TURN servers, trickled candidates, ICE restarts, IPv6
  candidates next to IPv4 ones. RTCP is neither sent nor read.
- Asterisk 24 never challenges a request inside a call, so the answers to such a challenge are proven
  only against a peer in the self-tests (`TestRequestsInACallAnswerAChallenge`).
- UPDATE (the phone does not list it in `Allow`, so far sides use a re-INVITE), more than one media
  stream, video.
- Keys as SIP INFO before the answer, and offers in a PRACK.
