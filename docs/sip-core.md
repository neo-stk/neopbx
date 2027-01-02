# Native SIP engine

`apps/mobile/packages/sip_core` is the SIP engine of the native apps (the phone app and the
desktop app): baresip and libre (BSD-3-Clause) behind a small C interface, built for Android, iOS,
macOS, Windows and Linux by a Dart build hook and reached through FFI. It registers at NeoPBX and
at any ordinary SIP server, over UDP, TCP or TLS, with RTP or SRTP.

| Folder | What it is |
|---|---|
| `native/include/sipcore.h` | The C interface |
| `native/src/sipcore.c` | The engine thread, accounts, calls, busy lamps, audio choice, the event queue |
| `native/src/speexaec.c` | Echo cancellation and noise suppression for the desktops (speexdsp) |
| `native/src/testaudio.c` | The test audio driver `sctest`: tones, noise, a simulated echo, and players that measure what they hear |
| `native/build.sh`, `native/versions.env` | The build of every target from pinned sources |
| `native/src/trust.c` | Which certificates the engine takes, for TLS and secure WebSockets |
| `native/patches` | Our changes to baresip: the message lamp's timer, tested in `native/test/patches_test.c`, and access to the TLS context of its secure WebSockets, tested by `native/trusttest.sh` |
| `native/cli` | `sipcore-cli`: the engine on standard input and output, its self-test and device list |
| `hook/build.dart` | The build hook Flutter and Dart run; it bundles `libsipcore` with the app |
| `lib/sip_core.dart` | The Dart interface (`SipCore.instance`) |
| `example` | A Flutter app whose integration test calls over the loopback on each system |

## What it does

- TLS and secure WebSockets (WSS) check the server's certificate and host name, with TLS 1.2 at
  least. Without a CA file the system's authorities count: OpenSSL's default paths on Linux, the
  system's folders on Android, and on Windows, macOS and iOS the system itself checks the chain (so
  roots it fetches on demand and those a profile or an administrator added count too). A CA file
  replaces them. Nothing turns the check off, in no build.
- A registration or call that fails because of the certificate says why
  (`SipEvent.certificateProblem`): it is another server's, it has expired or is not valid yet, or
  the system does not know its authority. When several apply, the date comes first, then the name.
- Accounts by address, password, outbound proxy, transport (UDP, TCP, TLS, WS, WSS), media
  encryption (RTP, SDES-SRTP optional or required, DTLS-SRTP), STUN, TURN and ICE, codecs, the
  message lamp and RFC 5626 keep-alives. Several at once.
- Calls out and in, answer, decline, hold and resume, mute, RFC 4733 keys, blind transfer,
  attended transfer (REFER with Replaces), a local conference of every call (mixminus), call waiting.
- Busy lamps: dialog-info subscriptions to other extensions.
- Codecs: Opus, G.722, G.711 A-law and µ-law.
- Audio: the system's drivers (PulseAudio and ALSA on Linux, Core Audio on macOS, WASAPI on
  Windows, AAudio and OpenSL ES on Android, Audio Unit on iOS), their device lists, and the choice
  of input, output and ringer, also during a call. On the desktops speexdsp cancels the echo and
  suppresses noise; on the phones the system's voice processing does (AAudio's voice
  communication preset, iOS's voice processing unit).

Every function runs on the engine's thread, called from a helper isolate one after the other, and
completes when it is done there, so an engine that hangs never freezes the app. Events (a call
rings, a registration fails, a lamp changes) come in order on `SipCore.events`, through a native
port of the isolate that started the engine. When that isolate ends (a hot restart, a background
isolate that is done) the engine runs on, keeps the events, and the next `start()` takes it over
with its accounts and calls.

```dart
final core = SipCore.instance;
core.events.listen(print);
await core.start();
await core.addAccount('office', const SipAccountConfig(
  aor: 'sip:201@pbx.example.com',
  password: '…',
  transport: SipTransport.tls,
  mediaEncryption: SipMediaEncryption.sdes,
  messageWaiting: true,
));
final call = await core.dial('office', 'sip:202@pbx.example.com');
await core.hold(call);
await core.attendedTransfer(call, consult);
```

## Building

Flutter and Dart run the build hook when a build or test needs the library. The first build of a
target takes some minutes and is kept in the hooks' folder (`.dart_tool/hooks_runner`) until
`native/` changes. The hook needs:

- bash (on Windows the one of Git for Windows), git, CMake 3.18 and a C compiler;
- OpenSSL is built from source for Android, iOS, macOS and Windows: perl and make on Android, iOS
  and macOS; Strawberry Perl and Visual Studio's C++ tools (nmake) on Windows (`OPENSSL_PERL`
  names another Windows perl);
- OpenSSL 3 on Linux (`libssl-dev`);
- on Linux `libpulse-dev` and `libasound2-dev` for the sound drivers;
- for Android the NDK the app builds with, and a Linux or macOS machine (OpenSSL's build needs
  make).

By hand, for one target:

```sh
native/build.sh linux-x64 /tmp/sipcore              # also macos-arm64, windows-x64, windows-arm64, android-arm64-v8a, ios-sim-arm64 …
native/selftest.sh /tmp/sipcore/prefix/bin/sipcore-cli
/tmp/sipcore/prefix/bin/sipcore-cli --devices
```

## Tests

- `native/selftest.sh`: two accounts of one engine call each other over the loopback with the
  audio checked by frequency both ways (the phone farm's tones and checks): UDP with G.711, TLS
  with SRTP and G.722, UDP with SRTP and Opus, TCP; and echo cancellation (the echo of a simulated
  speaker must drop by 20 dB) and noise suppression (by 10 dB) at 8 and 48 kHz. The echo variants
  run on Linux and Windows: macOS runners stall ordinary threads for up to 300 ms, which the test
  audio cannot ride out (`SIPCORE_SELFTEST_NO_AEC=1` leaves them out). A variant still running
  after 180 s fails (`SIPCORE_SELFTEST_LIMIT` sets other seconds). `SIPCORE_AEC_DEBUG=1` prints
  the echo canceller's alignment every second.
- `native/trusttest.sh` with `native/test/trust-ca.sh`: a call over TLS and a registration over a
  secure WebSocket (`native/cli/wssserver.c` answers it), both without a CA file. A throwaway
  authority's certificate is refused, then accepted once the authority is in the system's store;
  its certificate for another address and its expired one stay refused, each with its reason. Each CI job adds the authority to its
  system's store (`update-ca-certificates`, `security add-trusted-cert`, `certutil`, the
  simulator's keychain, /system in the emulator with `native/test/android-trust.sh`).
- `native/test/patches_test.c`: the message lamp's patch, failing without it.
- `neopbx-server/calls/sipcore`: the engine as an ordinary SIP device of NeoPBX's Asterisk, with
  phones of the farm at the other end: registration over UDP and over TLS, the busy lamp and the
  message lamp, calls both ways with Opus and with G.722 over SRTP, hold both ways, keys both
  ways, blind and attended transfer, a local conference of three
  (`NEOPBX_SIPCORE_DIR=<build>/bin go test -tags calls ./calls/sipcore/`).
- `test/sip_core_test.dart` (`dart test`) and `example/integration_test` (`flutter test
  integration_test -d <device>`): the loopback call through the Dart interface. The Dart test also
  starts the engine in an isolate that ends, has the engine report events while no isolate listens
  and takes it over; and checks that a call into a stuck engine (`testStall`) leaves the calling
  isolate running and that calls keep their order.

CI runs them in the jobs "sip core on Linux", "… on macOS", "… on Windows" (x64 and arm64), "… on Android" (the
example app built for arm, arm64 and x86_64, the call in the emulator) and "… on iOS" (built for
devices; the self-test and the example app's call in the simulator).
