# Third-party notices

NeoPBX is under the AGPL-3.0 (see [LICENSE](LICENSE) and [NOTICE.md](NOTICE.md)). The server
binary includes the Go modules and the data listed here. Each licence allows use in an AGPL-3.0
program. The full licence texts ship in each module's source.

The Asterisk tarballs and the neopbx-asterisk image are separate programs with their own
notices: `share/licenses/` and `share/neopbx/sources.txt` in the tarball list every component
with its licence, and [NOTICE.md](NOTICE.md#asterisk) says where their source bundle is.

## Go modules of neopbx-server

| Module | Licence | Used for |
|---|---|---|
| github.com/coder/websocket | ISC | The server's websockets |
| github.com/quic-go/quic-go | MIT | The tunnel of remote site gateways (neopbx-sbc) over QUIC, on the server and in the gateway |
| golang.org/x/net | BSD-3-Clause | Part of quic-go; its idna package compares internationalised fax forward domains |
| github.com/jackc/pgx/v5 | MIT | PostgreSQL |
| github.com/jackc/pgpassfile, github.com/jackc/pgservicefile, github.com/jackc/puddle/v2 | MIT | Parts of pgx |
| github.com/prometheus/client_golang, client_model, common, procfs | Apache-2.0 | GET /metrics |
| github.com/beorn7/perks, github.com/cespare/xxhash/v2 | MIT | Parts of the Prometheus client |
| github.com/munnerz/goautoneg | BSD-3-Clause | Part of the Prometheus client |
| google.golang.org/protobuf | BSD-3-Clause | Part of the Prometheus client |
| modernc.org/sqlite, modernc.org/libc, modernc.org/mathutil, modernc.org/memory | BSD-3-Clause | SQLite without cgo |
| github.com/dustin/go-humanize, github.com/mattn/go-isatty, github.com/ncruces/go-strftime | MIT | Parts of modernc.org/sqlite |
| github.com/google/uuid, github.com/remyoudompheng/bigfft | BSD-3-Clause | Parts of modernc.org/sqlite |
| golang.org/x/sync, golang.org/x/sys, golang.org/x/term, golang.org/x/text | BSD-3-Clause | Go's extended packages; x/term reads a token from the terminal without showing it |
| github.com/go-jose/go-jose/v4 | Apache-2.0 | Checks the signatures of OpenID Connect ID tokens against the provider's keys |
| github.com/go-ldap/ldap/v3, github.com/go-asn1-ber/asn1-ber | MIT | Sign-in against an LDAP directory or Active Directory |
| github.com/Azure/go-ntlmssp | MIT | Part of go-ldap |
| golang.org/x/crypto | BSD-3-Clause | The ACME client (its package acme, RFC 8555) for Let's Encrypt and other directories; SSH for the SFTP backup target; part of go-ldap and go-webauthn |
| filippo.io/age, filippo.io/hpke | BSD-3-Clause | Encrypts backups with a passphrase |
| github.com/pkg/sftp | BSD-2-Clause | The SFTP backup target |
| github.com/kr/fs | BSD-3-Clause | Part of pkg/sftp |
| github.com/go-webauthn/webauthn, github.com/go-webauthn/x | BSD-3-Clause | Passkeys and security keys (WebAuthn) |
| github.com/fxamacker/cbor/v2, github.com/x448/float16, github.com/go-viper/mapstructure/v2, github.com/golang-jwt/jwt/v5, github.com/tinylib/msgp, github.com/philhofer/fwd | MIT | Parts of go-webauthn |
| github.com/google/go-tpm | Apache-2.0 | Part of go-webauthn (TPM attestation) |
| rsc.io/qr | BSD-3-Clause | The QR codes for desk phone provisioning and app enrolment in the CLI |
| github.com/hajimehoshi/go-mp3 | Apache-2.0 | Reading MP3 files admins upload as prompts or music on hold |
| github.com/go-text/typesetting | BSD-3-Clause (or the Unlicense) | Shapes and wraps the text of report PDFs (`neopbx-server/pdfdoc`) in every script of the console's languages |
| golang.org/x/image | BSD-3-Clause | Fax: reading uploaded WebP, BMP and colour TIFF images, and the Go fonts (also BSD-3-Clause, by Bigelow & Holmes) the cover page is set in; also part of go-text/typesetting |
| github.com/thomas-vilte/dave-go | Apache-2.0 | DAVE, the end-to-end encryption Discord requires in voice channels ([docs/discord.md](docs/discord.md)); carried with a small change in neopbx-server/third_party/dave-go ([NOTICE.md](neopbx-server/third_party/dave-go/NOTICE.md)) |
| github.com/thomas-vilte/mls-go | MIT | Messaging Layer Security (RFC 9420), part of dave-go |
| github.com/disgoorg/godave | Apache-2.0 | The DAVE session interface dave-go implements |
| github.com/darui3018823/opus | BSD-2-Clause; a Go port of libopus (BSD-3-Clause, Xiph.Org Foundation and others) | Opus, the codec of Discord voice channels: decodes the people in a channel and encodes the callers; also the virtual phones of the phone farm |

## Go modules of the phone farm

The phone farm (`neopbx-server/phonefarm`) is a test harness. The server binary holds it too, for the
real-network test (`neopbx-server realnet`), with every module below but pion/dtls, which only tests use.

| Module | Licence | Used for |
|---|---|---|
| github.com/emiago/sipgo | BSD-2-Clause | SIP for the virtual phones |
| github.com/icholy/digest | MIT | Digest authentication |
| github.com/gobwas/ws, github.com/gobwas/httphead | MIT | Parts of sipgo |
| github.com/pion/srtp/v3 | MIT | SRTP for the virtual phones |
| github.com/pion/dtls/v3 | MIT (parts CC0-1.0) | The DTLS handshake of WebRTC phones, in `phonefarm/farmdtls` |
| github.com/pion/rtp, github.com/pion/rtcp, github.com/pion/logging, github.com/pion/randutil | MIT (rtcp also CC0-1.0) | Parts of pion/srtp |
| github.com/pion/transport/v5 | MIT and BSD-3-Clause | Part of pion/srtp and pion/dtls; carries DTLS packets to the handshake |

`neopbx-server/phonefarm/g722.go` is ported from Asterisk's `codecs/g722` (SpanDSP by Steve
Underwood, public domain, based on the CMU G.722 codec by Chengxiang Lu and Alex Hauptmann);
`phonefarm/UPSTREAM.md` says what changed.

## Data

| Data | Licence | Where |
|---|---|---|
| G.722 tables and algorithm, after Steve Underwood's spandsp code, based on the CMU G.722 codec (Chengxiang Lu and Alex Hauptmann) | Public domain; the CMU code may be used freely with its notice kept | `neopbx-server/audio/g722.go` |
| Time zones and their countries from `zone.tab` and the links in `tzdata.zi` of the tz database 2026f (IANA) | Public domain | `apps/mobile/lib/core/platform/time_zone_countries.dart`, written by `apps/mobile/tool/gen_time_zones.dart` |
| Unicode CLDR 48.2 (number, date and plural data) | Unicode License v3 | `neopbx-server/humanize/cldr.json`, `locales.json` |
| Noto Sans, Noto Sans Arabic, Noto Sans Devanagari and Noto Sans Thai (Regular), copyright 2022 The Noto Project Authors | SIL Open Font License 1.1, text in `Noto-OFL.txt` | `neopbx-server/pdfdoc/fonts/`, the glyphs a report PDF uses are embedded in it |
| Nanum Gothic (Regular), copyright 2010 NHN Corporation | SIL Open Font License 1.1, text in `NanumGothic-OFL.txt` | `neopbx-server/pdfdoc/fonts/` |
| Droid Sans Fallback (DroidSansFallbackFull), copyright 2006 to 2010 Google Corp. | Apache-2.0, text in `DroidSansFallback-Apache-2.0.txt` | `neopbx-server/pdfdoc/fonts/` |
| Three CCITT test images (`bw-gopher.*`) from golang.org/x/image/ccitt | BSD-3-Clause, The Go Authors | `neopbx-server/fax/ccitt/testdata/`, test data only |
| Snom's certificate authority (the SHA-256 root and intermediate), public certificates downloaded from Snom | Published by Snom for servers to check its phones | `neopbx-server/provisioning/vendors/snom/ca/` with `SOURCE.md` |

## Web console code

The Svelte console in `web-ui/` bundles these npm packages into the code the browser loads. They
are under the MIT License unless named otherwise; each package ships its license, and the resolved versions are in
`web-ui/package-lock.json`.

- Svelte, copyright Svelte contributors
- SvelteKit (`@sveltejs/kit`, its client runtime), copyright SvelteKit contributors
- devalue (used by SvelteKit), copyright devalue contributors
- clsx (used by Svelte), copyright Luke Edwards
- Valibot, copyright Fabian Hiller
- qrcode-generator, copyright Kazuhiko Arase
- JsSIP (the web caller's SIP), copyright José Luis Millán, Versatica
- sdp-transform (used by JsSIP), copyright Eirik Albrigtsen
- events (used by JsSIP), copyright Joyent, Inc. and other Node contributors
- debug (used by JsSIP), copyright TJ Holowaychuk and Josh Junon
- ms (used by debug), copyright Vercel, Inc.

The meeting page bundles LiveKit's JavaScript client and what it uses. They are under the Apache
License 2.0 unless named otherwise:

- livekit-client, @livekit/protocol and @livekit/mutex, copyright LiveKit, Inc.
- @bufbuild/protobuf, copyright Buf Technologies, Inc. (Apache-2.0 and BSD-3-Clause)
- rxjs, copyright Google LLC, Netflix, Inc., Microsoft Corp. and contributors
- webrtc-adapter, copyright The WebRTC project authors (BSD-3-Clause)
- jose (MIT), copyright Filip Skokan
- loglevel (MIT), copyright Tim Perry
- machina (MIT), copyright Jim Cowart
- sdp (MIT), copyright Philipp Hancke
- typed-emitter (MIT), copyright Andy Wermke
- tslib (0BSD), copyright Microsoft Corp.

The blurred background of a meeting uses MediaPipe, copyright The MediaPipe Authors, Apache License 2.0:

- `@mediapipe/tasks-vision` 1.5.0. The build changes its script: what it reports to Google about its use is taken
  out (`web-ui/vite-plugins/mediapipe.ts`). Its NOTICE, with the licenses of the parts in its WebAssembly file,
  is served as `mediapipe-notice.txt` next to `licenses.txt`; what it says about metrics does not apply to this build.
- The model Selfie Segmenter (`web-ui/src/lib/meetings/selfie_segmenter.tflite`, unchanged), copyright Google LLC.
  Its [model card](https://storage.googleapis.com/mediapipe-assets/Model%20Card%20MediaPipe%20Selfie%20Segmentation.pdf)
  names the license.

Each build writes the full license text of every bundled package to `licenses.txt` next to the
code, and the build fails when a bundled package is under a license other than MIT, ISC, 0BSD,
BSD-2-Clause, BSD-3-Clause or Apache-2.0 (`web-ui/vite-plugins/licenses.ts`). Keep this list in
step with that file.

Build and test tools in `web-ui/package.json` (Vite, TypeScript, Vitest, Playwright, ESLint, axe
and others) are not part of what the console serves.

## Web console fonts and images

The console self-hosts these fonts in `web-ui/static/fonts/`:

- IBM Plex Sans (Latin, Latin Extended, Cyrillic, Greek and Vietnamese subsets, variable weight)
  and IBM Plex Mono (Latin, Latin Extended and Cyrillic subsets, weights 400 and 600), SIL Open
  Font License 1.1, copyright IBM Corp. License text: `web-ui/static/fonts/IBMPlex-OFL.txt`.
- Material Symbols Outlined (subset), Apache License 2.0, from github.com/google/material-design-icons
  at commit 10ecc14790612ca8fd164e3f4ffe9c16fc50d5b7 (font version 2.978), instanced at optical size
  20 by `web-ui/scripts/build-material-symbols.py`; see
  `web-ui/static/fonts/MATERIAL_SYMBOLS_VERSION.txt`.
- Funnel Display (variable weight), SIL Open Font License 1.1, copyright 2024 The Funnel Project
  Authors (https://github.com/Dicotype/Funnel), taken unchanged from neo-stk/branding
  (`fonts/FunnelDisplay.ttf`). Only the web caller loads it. License text:
  `web-ui/static/fonts/FunnelDisplay-OFL.txt`.

Language flags in `web-ui/static/img/flags/` are from Twemoji (https://github.com/jdecked/twemoji),
taken from the `@twemoji/svg` 15.0.0 package. Graphics licensed under CC-BY 4.0
(https://creativecommons.org/licenses/by/4.0/), copyright Twitter, Inc and other contributors. The
files are renamed to the language code they stand for; the drawings are unchanged.

## Programs built for the native install (install/bundled)

NeoPBX builds two programs from their pinned sources for the native install's dial-in by phone
([meetings.md](docs/meetings.md)). Each tarball carries the licence texts below, and `SOURCE` names
the commit and how to build it again.

- LiveKit SIP, copyright LiveKit, Inc., under the Apache License 2.0, with its `NOTICE`. The
  tarball also carries the licence of every Go module linked into it and of the Go standard
  library. github.com/gotranspile/g722 states its terms (BSD, and public domain for parts) in its
  README only, which goes in as its licence. libopus, libopusfile and libsoxr (LGPL-2.1) are not
  in the tarball: the program links the distribution's packages at run time.
- Valkey (`valkey-server`), under the BSD 3-Clause License, with jemalloc and Lua from its own
  sources under the licences its `COPYING` lists.

## Desktop app (apps/desktop)

| Component | Licence | Used for |
|---|---|---|
| Electron 45.4.1 | MIT | The app's runtime. It includes Chromium (BSD-3-Clause and the licences listed in `LICENSES.chromium.html`, which ships next to the app's binary) and Node.js (MIT) |
| IBM Plex Sans (subsetted WOFF2 files copied from `web-ui/static/fonts/`), copyright IBM Corp. | SIL Open Font License 1.1 (`web-ui/static/fonts/IBMPlex-OFL.txt`) | Typography on the app's own setup, settings, alert and picker windows |

Built with these tools, which do not ship in the installers: electron-builder (MIT), esbuild (MIT),
TypeScript (Apache-2.0), Vitest (MIT), jsdom (MIT) and Playwright (Apache-2.0). The app's icons
are NeoPBX's own (neo-stk/branding).

## Browser extension (apps/browser-extension)

The extension holds only NeoPBX's own code, the texts of the language files and the number plans
of `neopbx-server/numbering`. Built with esbuild (MIT) and TypeScript (Apache-2.0), tested with
Vitest (MIT), jsdom (MIT) and Playwright (Apache-2.0), with the type definitions of
@types/chrome (MIT); none of them ships in the extension.

## Phone app (apps/mobile)

The app is built with the Flutter SDK (BSD-3-Clause, with its engine's notices) and these
packages from pub.dev, pinned in `apps/mobile/pubspec.yaml` and `pubspec.lock`. The app's
licence page lists every package's licence text, which Flutter collects at build time.

| Package | Licence | Used for |
|---|---|---|
| material_ui, cupertino_ui | BSD-3-Clause | Flutter's Material and Cupertino widgets, which the design's widgets are built on |
| flutter_riverpod, riverpod, state_notifier | MIT | State and dependency injection |
| go_router | BSD-3-Clause | Navigation: the tabs and the pages over them |
| flutter_secure_storage and its platform packages | BSD-3-Clause | The sessions in the iOS and macOS keychain, the Android keystore and Windows' Credential Manager |
| dbus 0.8.1 | MPL-2.0 | The sessions and the install key in the Linux keyring (the Secret Service) over D-Bus |
| xml, petitparser | MIT | Parts of dbus |
| file_selector and its platform packages, cross_file | BSD-3-Clause | The system's file dialog on a computer, for a setup file |
| pointycastle 4.0.0 | MIT | The install key's P-256 signatures on Linux, which has no key store every computer has |
| ed25519_edwards 0.3.2 | Apache-2.0 | Checks the ed25519 signature of a desktop app update before it is installed |
| adaptive_number | BSD-3-Clause | Part of ed25519_edwards |
| local_auth and its platform packages | BSD-3-Clause | App lock with fingerprint, face or the device's unlock prompt |
| shared_preferences and its platform packages | BSD-3-Clause | Settings that are no secret: the phone systems, the theme, the language |
| intl | BSD-3-Clause | The app's texts in 26 languages (with flutter_localizations from the SDK) |
| crypto | BSD-3-Clause | SHA-256 for PKCE, SHA-1 for the websocket handshake |
| qr | BSD-3-Clause | The QR code that sets up the phone app, shown by the desktop app |
| just_audio, just_audio_platform_interface, just_audio_web, audio_session, synchronized | MIT | Ring tone and ringback playback, audio session |
| record and its platform packages | BSD-3-Clause | Recording voicemail greetings and Settings microphone level metering |
| flutter_webrtc, dart_webrtc, webrtc_interface, logger | MIT | WebRTC peer connections, ICE, DTLS-SRTP and call audio capture (via `packages/call_engine`); links Google's libwebrtc (BSD-3-Clause) and `com.twilio:audioswitch` (Apache-2.0) on Android |
| rxdart | Apache-2.0 | Reactive streams used by just_audio and audio_session |
| material_color_utilities, clock, fake_async | Apache-2.0 | Parts of material_ui and the SDK |
| uuid, yaml | MIT | Parts of the SDK's tools that come with the packages above |
| collection, characters, meta, path, path_provider, plugin_platform_interface, platform, async, vector_math, web, win32, ffi, jni, objective_c, xdg_directories, http, http_parser and the other parts of the packages above | BSD-3-Clause | Parts of the packages above |
| androidx.browser:browser 1.9.0 | Apache-2.0 | Android Auth Tab and Custom Tabs for identity provider sign-in |
| androidx.credentials:credentials 1.5.0 | Apache-2.0 | Android Credential Manager for passkey sign-in (optional androidx.credentials:credentials-play-services-auth 1.5.0 for Android 9 to 13 compiled in only with -PneopbxEnablePlayServices=true or google-services.json) |
| androidx.camera:camera-core, camera-camera2, camera-lifecycle, camera-view 1.4.2 | Apache-2.0 | Android camera preview and analysis for QR code setup scanning |
| com.google.zxing:core 3.5.3 | Apache-2.0 | Android QR code decoding for one-time phone setup |

Tested with `flutter_test`, `integration_test` and `flutter_driver` from the Flutter SDK
(BSD-3-Clause) and `flutter_lints` (BSD-3-Clause); none of them ships in the app.

### Phone app fonts and images

| What | Licence | Where |
|---|---|---|
| Funnel Display (variable) | SIL Open Font License 1.1 | `apps/mobile/assets/fonts/FunnelDisplay.ttf`, notice `OFL-FunnelDisplay.txt`; from neo-stk/branding |
| IBM Plex Sans Regular, Medium and SemiBold | SIL Open Font License 1.1 | `apps/mobile/assets/fonts/IBMPlexSans-*.ttf`, notice `OFL-IBMPlexSans.txt`; from IBM/plex |
| Material icons | Apache-2.0 | The icon font of the Flutter SDK |
| The NeoPBX logo and app icon | See [TRADEMARKS.md](TRADEMARKS.md) | `apps/mobile/assets/logo/`, the app icons; unchanged files from neo-stk/branding |

## Mobile call engine (apps/mobile/packages/call_engine)

| Package | Licence | Used for |
|---|---|---|
| flutter_webrtc 1.7.0 (with dart_webrtc and webrtc_interface) | MIT | WebRTC peer connections, ICE, DTLS-SRTP and audio capture; links Google's libwebrtc (BSD-3-Clause) and `com.twilio:audioswitch` (Apache-2.0) on Android |
| crypto 3.0.8 | BSD-3-Clause | MD5 and SHA-256 digests for SIP Digest authentication |
| meta 1.19.0 | BSD-3-Clause | Immutability annotations on state models |

Transitive runtime packages pulled by `flutter_webrtc` (including `path_provider`, `synchronized`,
`logger`, `logging`, `jni`, `objective_c` and `ffi`) are under MIT or BSD-3-Clause. Checked and
tested with `flutter_lints` (BSD-3-Clause) and `fake_async` (Apache-2.0), which do not ship in the
package.

## Native SIP engine (apps/mobile/packages/sip_core)

Built from source at the commits in `native/versions.env` and linked into one library
(`libsipcore`, `sipcore.dll`). Linux uses the system's OpenSSL 3; Android, iOS, macOS and Windows
link OpenSSL 3.5.10 statically.

| Component | Licence | Used for |
|---|---|---|
| baresip 4.14.0 | BSD-3-Clause | SIP user agent: accounts, calls, hold, transfers, audio pipeline, SRTP, ICE and the message lamp; `native/patches` fixes the message lamp's subscription timer |
| libre 4.14.0 | BSD-3-Clause | SIP stack, SDP, RTP, STUN, TURN, ICE, TLS, DTLS and SRTP underneath baresip |
| Opus 1.6.1 | BSD-3-Clause | The Opus codec |
| libg722 1.2.0 | Public domain (CMU, Steve Underwood) and BSD-2-Clause (Sippy Software) | The G.722 codec |
| speexdsp 1.2.1 | BSD-3-Clause | Echo cancellation and noise suppression on the desktops |
| OpenSSL 3.5.10 (Android, iOS, macOS, Windows) or the system's OpenSSL 3 (Linux) | Apache-2.0 | TLS, DTLS and the SRTP ciphers |
| Dart SDK 3.14.2 headers (`native/third_party/dart`) | BSD-3-Clause | The layout of the table that hands the engine `Dart_PostInteger` for its events port |
| ffi 2.2.0 | BSD-3-Clause | Strings and memory across Dart's FFI |

Checked and tested with `lints` 6.1.0 and `test` 1.32.0 (BSD-3-Clause), which do not ship.

## Mobile telecom plugin (apps/mobile/packages/telecom)

| Component | Licence | Used for |
|---|---|---|
| meta 1.19.0 | BSD-3-Clause | Dart annotations used by Pigeon generated channel code |
| androidx.core:core-ktx 1.15.0 | Apache-2.0 | Android CallStyle notifications, foreground service helpers and permission checks |
| org.jetbrains.kotlinx:kotlinx-coroutines-android 1.10.2 | Apache-2.0 | Kotlin coroutine support for Pigeon async platform channels |
| com.google.firebase:firebase-messaging 24.1.2 (optional) | Apache-2.0 | Android push wake receiver; compiled in only when the host app supplies `google-services.json` |
| com.google.gms:google-services 4.4.3 (optional, build only) | Apache-2.0 | Gradle plugin that reads a self-built app's `google-services.json` for Firebase Messaging; applied only when that file exists, not part of the app |

Built and tested with tools that do not ship in the plugin: pigeon 29.2.0 (BSD-3-Clause),
flutter_lints 6.0.0 (BSD-3-Clause), material_ui 1.12.0 (BSD-3-Clause, example app only),
kotlin-test (Apache-2.0), kotlinx-coroutines-test 1.10.2 (Apache-2.0), JUnit Jupiter 5.12.2
(EPL-2.0) and AndroidX Test 1.2.1 / 1.6.1 / 1.6.2 (Apache-2.0).

## Mobile car plugin (apps/mobile/packages/car)

| Component | Licence | Used for |
|---|---|---|
| meta 1.19.0 | BSD-3-Clause | Dart immutability and visibility annotations |
| androidx.car.app:app 1.7.0 | Apache-2.0 | Android for Cars App Library (`CarAppService`, templates and `ConstraintManager`) |
| androidx.core:core-ktx 1.15.0 | Apache-2.0 | Android icons and dynamic shortcuts (`ShortcutManagerCompat`, `Person`) for Google Assistant |
| org.jetbrains.kotlinx:kotlinx-coroutines-android 1.10.1 | Apache-2.0 | Coroutines used by the Pigeon-generated Flutter API bridge on Android |

iOS uses Apple system frameworks (`CarPlay`, `Intents`, `UIKit`, `Foundation`) and the Flutter
engine only. Code generation and tests use tools that do not ship in the app: pigeon 29.2.0
(BSD-3-Clause), flutter_lints 6.0.0 (BSD-3-Clause), material_ui 1.12.0 (BSD-3-Clause, example app
only), androidx.car.app:app-testing 1.7.0 (Apache-2.0), androidx.test:core 1.6.1 (Apache-2.0),
Robolectric 4.14.1 (MIT), JUnit 4.13.2 (EPL-1.0) and JUnit Platform 5.11.4 (EPL-2.0).
