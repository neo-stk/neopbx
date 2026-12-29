# Mobile call engine

`apps/mobile/packages/call_engine` is the Dart package that handles SIP signalling, WebRTC audio
and call state for NeoPBX's mobile apps. It talks to the server's `/ws/sip` socket and to Asterisk
over ICE and DTLS-SRTP. It contains no screens, no push handling, no sign-in flow, no CallKit code
and no Android ConnectionService code. The app shell and the `telecom` package depend on it; it
depends on neither.

## Architecture and dependencies

The package exposes two entry points:

- `package:call_engine/call_engine.dart`: pure Dart signalling, media ports, immutable state models
  and `CallEngine`. Unit tests import only this file.
- `package:call_engine/flutter_webrtc.dart`: `FlutterWebRtcMediaEngine`, the production
  `MediaEngine` backed by `flutter_webrtc` 1.7.0.

SIP over WebSocket (RFC 3261, RFC 7118, RFC 5626 and RFC 3891) runs in a pure Dart client
(`SipClient`) behind the replaceable `SipUserAgent`, `SipCallSession` and `SipSocket` interfaces.
`sip_ua` 1.1.0 was inspected and left out because it hardcodes `flutter_webrtc` inside its session
class, pulls 12 extra packages (including `bloc` and `intl`), drops RFC 5626 keep-alives instead of
answering them, has a bug that sends SIP `UPDATE` even when `useUpdate` is false, does not answer
incoming re-INVITEs for remote hold, and lacks RFC 4733 to SIP `INFO` DTMF fallback. Keeping SIP
behind `SipUserAgent` allows swapping the transport or SIP implementation later without changing
`CallEngine`, media code or app callers.

Media uses `flutter_webrtc` 1.7.0 in Unified Plan mode with DTLS-SRTP, RTCP multiplexing and bundle.
SDP offers and answers reorder audio payloads so Opus comes first, then G.711 (PCMA, PCMU), then
G.722 and `telephone-event`. ICE candidates are gathered before sending an offer or answer
(non-trickle, matching Asterisk 24 and the web caller) with a 3 second hard cap.

## Public API

`CallEngine` takes a `CallEngineConfig` and publishes immutable `CallEngineState` snapshots on
`state`, `states` and `watchState()`.

```dart
import 'package:call_engine/call_engine.dart';
import 'package:call_engine/flutter_webrtc.dart';

final engine = CallEngine(
  CallEngineConfig(
    socketBase: Uri.parse('wss://pbx.example.com'),
    credentialProvider: myCredentialProvider,
    iceServerProvider: myIceServerProvider,
    connectivityMonitor: myConnectivityMonitor,
    audioRouteController: myAudioRouteController,
    noiseSuppressionController: myNoiseSuppressionController,
    mergeDelegate: myMergeDelegate,
    mediaEngine: const FlutterWebRtcMediaEngine(),
  ),
);

final sub = engine.watchState().listen((state) {
  // Render registration state, active call, held calls and 2-second stats.
});

await engine.start();
final callId = await engine.dial('+49 30 23125 201');
await engine.hold(callId);
await engine.resume(callId);
await engine.sendDtmf(callId, '159#');
await engine.blindTransfer(callId, '203');
await engine.stop();
await sub.cancel();
await engine.dispose();
```

### Ports the app and telecom package supply

| Port | Owner | Purpose |
|---|---|---|
| `CredentialProvider` | App shell | Fetches short-lived device credentials (`SipCredentials`) and cookies for `/ws/sip`. Called on start, after 60% of the credential's 12 hour lifetime, after a 401/403 registration refusal and after repeated socket drops. |
| `IceServerProvider` or `setIceServers()` | App shell | Supplies STUN and TURN servers fetched from the server. Refreshed when credentials renew. |
| `ConnectivityMonitor` | App shell | Emits Wi-Fi, mobile data, wired and offline transitions (`NetworkStatus`). |
| `CallMergeDelegate` | App shell | Calls `POST /api/calls/{id}/merge` for three-way calls; `matchEngineCall()` matches local `CallSnapshot` records to `GET /api/calls/live`. |
| `AudioRouteController` | `telecom` package | Bridges `earpiece`, `speaker`, `bluetooth` and `wired` routes and OS audio session activation (`onCallAudioActivated` and `onCallAudioDeactivated`). |
| `NoiseSuppressionController` | App shell or `telecom` | Switches on-device noise suppression on or off and optionally wraps the opened `LocalAudioTrack`. |

### Call and audio methods

- Registration: `start()`, `stop()`, `dispose()`, `setIceServers(servers)`.
- Calls: `dial(input)`, `answer(callId)`, `decline(callId)`, `hangup(callId)`.
- Hold and multiple calls: `hold(callId)`, `resume(callId)`, `switchTo(callId)`, `swap()`. A call that is put aside for another one (`hold(callId, forAnotherCall: true)`, and every other call when one is answered, resumed or placed) stays on hold in the app until it is resumed, whatever the server answers; a refused hold is asked for again after a second and then with longer pauses, every 30 seconds in the end, until the server takes it or the call is resumed or over. Until then the other side hears silence instead of music. A call whose hold the server never took comes back on resume at once and is heard on both sides, whatever the server answers to that; if a call the server does hold can't be resumed, the one left for it goes on. The call the person turned to last has the microphone: a dial, answer, resume or switch that still waits for a hold when they turn to another call leaves its own call on hold. A dial that still rings goes on hold when it is answered while another call is up, and has the microphone when that one is over by then. An emergency number (`microphoneOptional`) goes out before anything else: the other calls, also those of other phone systems, are put aside once its INVITE is sent, and nothing waits for their holds. An emergency call that is put aside goes on with microphone and sound until the server has taken its hold, and stays so when the hold is refused. A refused `hold(callId)` gives the call back and throws.
- Transfers and merge: `blindTransfer(callId, target)`, `attendedTransfer(callId, consultCallId)`,
  `mergeCalls(firstCallId, secondCallId)`.
- Tones and audio: `sendDtmf(callId, tones)`, `setMuted(muted: ...)`, `setAudioRoute(route)`,
  `setNoiseSuppression(enabled: ...)`, `setEchoCancellation(enabled: ...)`.

## State machine

### Registration states (`RegistrationState`)

| State | Meaning |
|---|---|
| `off` | Stopped or not started yet. |
| `fetchingCredentials` | Requesting device credentials from `CredentialProvider`. |
| `connecting` | Opening `/ws/sip?device=<id>` with subprotocol `sip`. |
| `registering` | Socket open; waiting for `REGISTER` `200 OK`. |
| `registered` | Registered with Asterisk; ready to place and receive calls. |
| `reconnecting` | Socket closed or `REGISTER` failed with a transient error; retrying with exponential backoff (1s to 30s). |
| `failed` | Permanent refusal (`signedOut`, `noExtension`, `deviceDisabled`, `replaced`, `registrationRefused` or policy `server` error). Does not reconnect until `start()` runs again. |

### Call states (`CallState`)

| State | Direction | Trigger and behavior |
|---|---|---|
| `dialing` | Outgoing | Initial `INVITE` sent. Audio session and microphone are still off. |
| `ringingOut` | Outgoing | `180 Ringing` received. Audio session activates for ringback; microphone stays closed. |
| `earlyMedia` | Outgoing | `183 Session Progress` with SDP received. Remote answer is applied and remote audio plays; microphone stays closed. |
| `ringingIn` | Incoming | `INVITE` received and `180 Ringing` sent. No peer connection, microphone or audio session is started until `answer()`. |
| `connecting` | Both | `answer()` sent `200 OK` (waiting for `ACK`), or outgoing `200 OK` received (applying answer and opening microphone). |
| `answered` | Both | Confirmed talking call. Two-way audio active; 2-second stats timer runs. |
| `heldByMe` | Both | Local `hold()` sent a re-INVITE (`sendonly`, or `inactive` if also held by remote). Microphone detached and remote audio silenced. |
| `heldByRemote` | Both | Remote sent a hold re-INVITE (`sendonly`, `inactive`, or `0.0.0.0`). Answered `recvonly`; remote audio stays on so music on hold plays. |
| `reconnecting` | Both | Socket dropped, device went offline, network switched or ICE entered `failed`. Re-registers and sends an ICE-restart re-INVITE up to 3 times within 30 seconds. |
| `ended` | Both | Call finished with a fixed `CallEndReason` and optional `sipStatusCode`. Kept for 5 seconds before pruning. |

### End reasons (`CallEndReason`)

`localHangup`, `remoteHangup`, `busy` (486/600), `declined` (local decline or remote 603),
`notFound` (404/484/604), `unavailable` (410/480/503), `noAnswer` (408/487), `answeredElsewhere`
(incoming `CANCEL` or `BYE` with `Reason: SIP;cause=200`), `transferred` (REFER `NOTIFY` 2xx),
`lostNetwork` (recovery timeout, failed ICE restart or transport loss), `microphoneError`
(capture denied or unavailable) and `failed` (other SIP failure codes, with `sipStatusCode` set).

### A call while the network is gone

A computer's app is not told that the network is gone, so it has to notice. What the app shows and
what happens at the other end stay the same:

- **No offer without an address.** Once Asterisk has had an offer without one, no later offer brings
  the call any sound. A dial made without a network gets a new offer when the server's challenge
  shows that the network carries. It waits up to 5 seconds for an address and fails without one,
  before it rings anywhere. An emergency call leaves all the same, without sound, 5
  seconds after it was dialled: whoever takes it sees the number and can call back. A reconnect waits with its offer in the same way, for 30
  seconds.
- **A reconnect needs a connection that answers.** After an outage the old one can stall on for many
  seconds. When a `REGISTER` gets no answer within 2 seconds, a new one takes over before the offer
  goes out.
- **A dial that waits for its challenge** goes out again on the next connection when the app opens one
  for a new network.
- **An answer that is of no use for the sound** ends the call on both sides, with a `BYE`. Only an
  emergency call that left without an address stays up at the other end.
- **A dial that is given up** (no answer to its `INVITE` for 32 seconds, or its socket is lost while
  it rings) ends with a `CANCEL`, on the next socket when none is open. A challenge that comes later
  is not answered with another `INVITE`, and a late `200 OK` gets its `ACK` and `BYE`.

## Comparison with the web caller

### Same as the web caller (`docs/web-caller.md`)

- Connects to `/ws/sip?device=<id>` with WebSocket subprotocol `sip` and session cookies.
- Complies with `neopbx-server/console/sipws` rules: strict CRLF headers, no folded lines, single
  `From` and `To`, device username in out-of-dialog `From` and Digest auth, RFC 5626 CRLF
  keep-alives.
- Renews 12-hour credentials after 60% of remaining lifetime has passed (40% left) and retries once
  after a 401/403 registration refusal.
- Stops reconnecting on fatal close codes (`4000`, `4401`, `4403`, `1008`, `1009`) and reconnects
  with exponential backoff (1s to 30s) on transient drops.
- Uses non-trickle ICE gathering, DTLS-SRTP and Opus before G.711.
- Uses in-dialog re-INVITE (never SIP `UPDATE`) for hold and resume, and updates remote identity
  from `P-Asserted-Identity` on `200 OK`, re-INVITE and `UPDATE`.
- Sends DTMF as RFC 4733 events first with SIP `INFO` (`application/dtmf-relay`) fallback.
- Uses `REFER` for blind transfer, `REFER` with RFC 3891 `Replaces` for attended transfer, and
  server-side `POST /api/calls/{id}/merge` with `matchEngineCall()` for three-way calls.
- Polls WebRTC audio stats every 2 seconds (`rttMs`, `jitterMs`, `packetsLostPercent`, `codec`).

### Differences from the web caller

- **SIP stack**: pure Dart `SipClient` instead of browser JsSIP, with strict `sipws` framing and
  direct support for fake sockets in offline unit tests.
- **No browser audio elements**: `flutter_webrtc` plays remote tracks directly through the OS
  audio stack. Audio routing (`AudioRouteController`) and noise suppression
  (`NoiseSuppressionController`) are explicit ports for native mobile integration.
- **Network handoff**: consumes a `ConnectivityMonitor` stream for Wi-Fi, mobile data and offline
  changes, reconnecting the socket immediately and sending an ICE-restart re-INVITE with a 30
  second recovery cap and 3 retry attempts. Another change during that starts it over, with the
  addresses of the new network. A hold or resume that comes meanwhile goes out with it or right
  after its answer.
- **Connections of the network before**: each change of the network also gives the app's requests to a
  phone system new connections (`ServerConnection.networkChanged`), before the engine hears of it. One
  kept from the network before leads nowhere, and only the time limit of 20 seconds would tell.
- **Network handoff on a computer**: no desktop system reports a change in a way all three share. So
  `DesktopConnectivityMonitor` asks the system every 2 seconds which address it would reach the
  signed-in phone systems from (a UDP `connect` and `getsockname`, which send nothing). Another
  address, seen twice half a second apart, is another network. No address at all means offline. A new
  interface the phone system isn't reached over, such as a container's or a VPN's, changes nothing.
- **Audio gating**: does not start OS call audio or open the microphone during `ringingIn` or
  `dialing`. Audio activates on `180`/`183` or `answer()`, and the microphone opens only when a
  call is answered.

## Limits

- **Attended transfer**: `attendedTransfer()` sends `REFER` with RFC 3891 `Replaces` in the same
  format as the web caller (`<sip:target@domain?Replaces=callId;to-tag=remote;from-tag=local>`).
  Asterisk's handling of WebSocket attended transfers is tracked in issue #403.
- **Audio quality score**: `CallStatistics` exposes raw numbers (`rttMs`, `jitterMs`,
  `packetsLostPercent`, `codec`, `packetsReceived`, `packetsLost`) because `main` has no quality
  score formula yet.
- **No media encryption downgrade**: WebRTC peer connections require DTLS-SRTP; plain RTP is not
  offered.

## Example app and tests

Run offline unit tests (no server or network needed):

```sh
cd apps/mobile/packages/call_engine
flutter analyze
flutter test
```

Run the minimal example app against a local NeoPBX server (Linux desktop):

```sh
cd apps/mobile/packages/call_engine/example
flutter run -d linux
```

Run the real-Asterisk integration test on Linux (requires built `neopbx-server`, `devseed`,
NeoPBX's Asterisk image via `docker/asterisk/get.sh`, PulseAudio and `xvfb-run`):

```sh
cd apps/mobile/packages/call_engine/example
flutter build linux --release
cd ../../../../..
NEOPBX_BIN_DIR=/tmp/neopbx-bin apps/mobile/packages/call_engine/tool/asterisk_test/run.sh
```
