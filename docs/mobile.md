# The phone app

`apps/mobile` is NeoPBX's phone app for iOS and Android, and the native desktop app for
Windows, macOS and Linux: one Flutter app with the app id `org.neopbx.app` and the name NeoPBX.
It talks to the person's own phone systems and to nothing else. The desktop part is in
"The desktop app" below. This page is for people who work on it: how it is built, where things are and how to add a
screen, a feature, a text or a platform channel. Each part of the app adds its section here.

The app opens on the dial pad in the middle of six tabs: Team, Contacts, Dial pad, Recent, Chat
and Voicemail, with settings behind the gear in the top bar. A tablet shows two columns: the dial
pad on the start side and the five list tabs on the end side.

## Versions and requirements

| What | Version | Why |
|---|---|---|
| Flutter | 3.50.2 (Dart 3.14.2), pinned in `pubspec.yaml` (`environment.flutter`) | The stable release at the start; CI reads it from there |
| iOS | 16.0 and later, iPhone and iPad | CallKit with PushKit (iOS 13 and later), passkeys through `ASAuthorizationPlatformPublicKeyCredentialProvider` (16 and later), `ASWebAuthenticationSession` with ephemeral sessions |
| Android | 9 (API 28) and later, phones and tablets | A self-managed `ConnectionService` (8.0 and later) and passkeys through the Credential Manager (9 and later) |
| Windows | 10 and later, x64 | Flutter's Windows embedder; CNG for the install key |
| macOS | 12 and later | Flutter's macOS deployment target |
| Linux | x64 with GTK 3, PulseAudio or PipeWire, and a keyring (GNOME Keyring, KWallet) | Flutter's GTK embedder, libwebrtc's PulseAudio audio, the Secret Service for secrets |

Material lives in the package `material_ui` since Flutter 3.47; the app imports
`package:material_ui/material_ui.dart`, never `package:flutter/material.dart`.

## Folder map

```
apps/mobile/
  lib/
    main.dart              starts the app with the platform's stores
    app/                   the app, the router (router.dart) and the DI root (providers.dart)
    core/                  everything that talks to the server or the platform, no widgets
      api/                 the HTTP client, DPoP proofs and app sessions, envelope, address rules
        generated/         the typed client from openapi.json (tool/gen_api.dart), never edited
      events/              the live event socket with its reconnect
      net/                 websocket handshakes with the session (/ws/console-events, /ws/sip)
      phone_systems/       the phone systems on this phone, their sessions, ServerConnection
      platform/            interfaces to native code and their channel implementations
      storage/             SecretStore (keychain, keystore) and PreferencesStore
    design/                the design system "Quiet": tokens.g.dart, theme, icons, layout, widgets/
    features/<name>/       one folder per feature: screens, its providers, its repository interfaces
    l10n/                  arb/ (written by tool/l10n.dart), gen/ (by flutter gen-l10n), l10n.dart
  packages/                call_engine, telecom and car: packages of their own (their workstreams)
  test/                    unit, widget and golden tests; test/support has the harness
  integration_test/        flows on an emulator or simulator against a real server
  tool/                    generators (tokens, API, languages) and the fake server
  l10n/keys.json           the product's text keys the app uses, with their names in the app
```

`lib/features/` holds `dialpad`, `contacts`, `recent`, `team`, `chat`, `voicemail`, `settings`,
`status`, `sign_in`, `calls`, `shell` and `gallery`. A feature imports `core/`, `design/` and
`l10n/`, and other features only through their providers.

## State, data and navigation

**State and dependency injection: Riverpod 3** (`flutter_riverpod`, no code generation). Every
service is a provider: `lib/app/providers.dart` holds the app-wide ones (stores, the phone
systems, the connection to the active one), and each feature declares its own next to its code.
`main.dart` overrides the platform ones; a test overrides whatever it fakes with
`ProviderScope(overrides: [...])`, as `test/support/harness.dart` does.

**How a feature gets its data.** Everything that touches the server or the platform is behind an
interface (`abstract interface class`) with a fake next to it, and a provider that returns the
fake until the real one exists:

| Interface | Provider | Fake | What it gives |
|---|---|---|---|
| `DialContactsRepository` | `dialContactsProvider` | `FakeDialContacts` | People the dial pad matches, and the redial row |
| `ContactsRepository` | `contactsRepositoryProvider` | `FakeContactsRepository` | Company and personal phonebooks (`ServerContactsRepository` on `/api/phonebook` and `/api/phonebook/{id}`) |
| `DeviceContacts` | `deviceContactsProvider` | `FakeDeviceContacts` | On-device contacts and the native add-contact sheet (`org.neopbx.app/contacts`) |
| `DialClipboard` | `dialClipboardProvider` | `FakeDialClipboard` | Privacy-preserving clipboard probe for smart paste and plain-text read on explicit paste (`org.neopbx.app/clipboard`) |
| `StatusRepository` | `statusRepositoryProvider` | `FakeStatusRepository` | The person's status, text, temporary timer and custom names (`ServerStatusRepository`) |
| `ForwardingRepository` | `forwardingRepositoryProvider` | `FakeForwardingRepository` | Own extension forwarding rules, ring time, mobile number and exceptions (`ServerForwardingRepository`) |
| `AccountSecurityRepository` | `accountSecurityRepositoryProvider` | `FakeAccountSecurityRepository` | Own signed-in sessions and registered devices (`ServerAccountSecurityRepository`) |
| `CallAudioService` | `callAudioServiceProvider` | `FakeCallAudioService` | Ring tone preview, audio routes, microphone level meter and test tone (`TelecomCallAudioService`) |
| `AppPermissions`, `BiometricAuthenticator`, `AppSwitcherShield`, `DiagnosticsExporter` | `appPermissionsProvider`, `biometricAuthenticatorProvider`, `appSwitcherShieldProvider`, `diagnosticsExporterProvider` | `FakeAppPermissions`, `FakeBiometricAuthenticator`, `FakeAppSwitcherShield`, `FakeDiagnosticsExporter` | Microphone, notification and Bluetooth route permissions, app lock, app switcher cover and redacted diagnostics export |
| `PhoneDialer` | `phoneDialerProvider` | `FakePhoneDialer` | Emergency handoff to the phone's own dialer, country ISO code and device model (`org.neopbx.app/phone`) |
| `CallStateSource` | `callStateSourceProvider` | `NoCallsSource` | The one `CallViewState` the call screens show, and `CallActions` (`MobileCallService`) |
| `CallStarter` | `callStarterProvider` | `NoCallStarter` | Places a call from the dial pad and rows (`MobileCallService`) |
| `ConnectionFactory` | `connectionFactoryProvider` | the fake server in tests | `ServerConnection`: the API and the live event socket of one phone system |
| `BrowserSignIn` | `browserSignInProvider` | test fakes | The system browser for an identity provider (Auth Tab, Custom Tabs, `ASWebAuthenticationSession`) |
| `InstallKeyStore` | `installKeyStoreProvider` | `MemoryInstallKeyStore` | Hardware-backed non-exportable P-256 install keys per phone system |
| `PasskeySignIn` | `passkeySignInProvider` | test fakes | Native passkey sign-in sheet (`AuthenticationServices`, Android Credential Manager) |
| `EnrolmentPlatform` | `enrolmentPlatformProvider` | test fakes | QR camera scanner, `.enrolment` file picker and `neopbx://enrol` deep links |
| `ChatRepository` | `chatSystemRepositoryProvider` | `FakeChatRepository` | Conversations, messages, files, search and live chat events for one phone system |
| `ChatCacheStore` | `chatCacheStoreProvider` | `MemoryChatCacheStore` | Per-phone-system local cache for conversations, last messages, drafts, outbox and files |
| `ChatPlatform` | `chatPlatformProvider` | `FakeChatPlatform` | System browser links, file and photo pickers, camera, open/save and cache folder |
| `ChatLocalNotifier` | `chatLocalNotifierProvider` | `FakeChatLocalNotifier` | Local OS notifications with inline reply and tap-to-open |
| `ChatNotificationHandler` | `chatNotificationHandlerProvider` | `DefaultChatNotificationHandler` | Entry point for push wakes and background live chat notifications |
| `SecretStore`, `PreferencesStore` | `secretStoreProvider`, `preferencesProvider` | `MemorySecretStore`, `MemoryPreferencesStore` | Storage |
| `VoicemailRepository` | `voicemailRepositoryProvider` | `FakeVoicemailRepository` | Mailboxes, messages, transcripts, greetings, settings and live refreshes |
| `VoicemailAudioPlatform` | `voicemailAudioPlatformProvider` | `FakeVoicemailAudioPlatform` | Output route switching, proximity sensor monitoring and screen-off keep-alive (`TelecomVoicemailAudioPlatform`) |
| `VoicemailAudioPlayer` | `voicemailPlayerProvider` | `FakeVoicemailAudioPlayer` | In-memory WAV playback with scrub, speed and route control |
| `PushServerApi` | `pushServerApiProvider` | test fakes | Push registration and the pending items of a wake (`ServerPushApi`; `PushService` in `lib/features/push/`) |
| `VoicemailGreetingRecorder` | `voicemailRecorderProvider` | `FakeVoicemailGreetingRecorder` | Microphone recording to in-memory 16 kHz mono PCM WAV with live level meter |

A real repository reads the server through `ref.watch(activeConnectionProvider)`, which is the
`ServerConnection` of the active phone system (null while it is signed out), and its `api` (the
generated `NeoPbxApi`) or `liveEvents()`. Replace the fake by overriding the provider's body in
the feature; screens do not change.

**Calls.** The call screens never ask anything: they draw one plain, immutable `CallViewState`
(`lib/features/calls/call_state.dart`) and call `CallActions`. `MobileCallService`
(`lib/features/calls/call_service.dart`) coordinates `packages/call_engine` and
`packages/telecom`, implements `CallStateSource`, `CallActions` and `CallStarter`, and overrides
`callStateSourceProvider` and `callStarterProvider`. The shell shows the call over the tabs while
one is up, the "Back to the call" strip while the person looks at a tab, and `ElsewhereCallStrip`
when the person is in a call on another own device.

**Navigation: go_router.** `lib/app/router.dart` has every route. The tabs are a
`StatefulShellRoute.indexedStack`, one branch per tab (`/team`, `/contacts`, `/dial`, `/recent`,
`/chat`, `/voicemail`), each with its own stack; `/setup` (first run after first sign-in),
`/no-microphone` (blocked state when microphone permission is off), `/settings` (and
`/settings/forwarding`, `/settings/sessions`, `/settings/licences`), `/add` (add a phone system or
sign in again with `?system=<id>`) and `/gallery` (debug builds) lie over the shell. Without a
phone system every route leads to `/add`. Sheets are not routes: `showNeoSheet` opens them.

## How to add a screen

1. Make the widget in `lib/features/<feature>/<name>_screen.dart`. Build it only from
   `design/` widgets and `context.neo` colours; read data through providers.
2. A page of its own: add a `GoRoute` in `router.dart`, under the branch of its tab when it
   belongs to one (`/recent/:id`), so Back and the tab's stack work. On a tablet a detail opens
   in the end column; check `NeoLayout.of(context).isTablet`.
3. Give every control a label a screen reader can say (the design widgets take one), and check
   it at 200 % text, in dark and from right to left: `test/support/harness.dart` pumps the whole
   app with a size, a text scale and a locale.
4. Add a widget test, and a golden test when it is a new look.

## How to add a feature

1. A folder `lib/features/<name>/`.
2. The data: an interface `<Name>Repository`, a fake with the sample company Fernhill IT, the
   real one on `activeConnectionProvider`, and a provider that returns the real one. Tests and
   the gallery override it with the fake.
3. State: a `Notifier` or `AsyncNotifier` in `<name>_providers.dart` when screens share it,
   else widget state.
4. Screens as above, texts as below.

## How to add a text

The app's texts are the product's: one set of language files for the console, the web caller
and the apps (`neopbx-server/console/static/files/lang`, 26 languages). No text is written
in an ARB file by hand.

1. Add the key under `mobile` in `en.json` and `de.json` (German says du), and a translation in
   each of the other 24 files. Keys are sorted, two spaces. A key the console has already may be
   used instead when it means the same.
2. Add the app's name for it to `apps/mobile/l10n/keys.json` (`"callHangUp": "mobile.call.hang_up"`).
   This file is also how the console's `lang-files.test.ts` knows the key is used.
3. In `apps/mobile`: `dart run tool/l10n.dart` (writes `lib/l10n/arb/`), then
   `flutter gen-l10n` (writes `lib/l10n/gen/`).
4. Use it as `context.l10n.callHangUp`, with placeholders as arguments.

`test/l10n/l10n_test.dart` fails when a language lacks a key, when a placeholder differs from the
English one, or when the ARB files are older than the language files. `meta.direction` `rtl`
(Arabic) turns the whole app around; numbers, the dial pad's keys and addresses stay left to right.

## How to add a platform channel

The app's own channels are named `org.neopbx.app/<name>`. The browser sign-in is the example:

1. Dart: an interface in `lib/core/platform/<name>.dart` with a `Platform<Name>` class that
   calls the `MethodChannel`, and a provider in `providers.dart`. Tests give a fake.
2. iOS: a class that implements `FlutterPlugin` in `ios/Runner/AppDelegate.swift` (no new file,
   so `project.pbxproj` stays untouched), registered in `didInitializeImplicitFlutterEngine`.
3. Android: a class in `android/app/src/main/kotlin/org/neopbx/app/`, attached in
   `MainActivity.configureFlutterEngine`.
4. Native code that grows past a screenful belongs in a package under `packages/` with its own
   tests (the telecom and car packages work that way).

## The server connection

`ServerConnection` (`lib/core/phone_systems/connection.dart`) is everything the app says to one
phone system. `connectionProvider(id)` makes it for a signed-in phone system and
`activeConnectionProvider` for the one the app shows; it is null while the system is signed out.

- **The API client** is generated: `dart run tool/gen_api.dart` writes
  `lib/core/api/generated/neopbx_api.g.dart` from `neopbx-server/openapi/openapi.json`, one class
  per schema and one method per operation on `NeoPbxApi`, which answers the `data` of the
  envelope. Its first line is the SHA-256 of the file it was made from;
  `test/core/api/generated_api_test.dart` fails when `openapi.json` changed and the client was
  not made again. Never edit it; a route the description lacks is a gap in the description.
  In CI a pull request that changes the app must bring the client (and the ARB files) up to
  date; a server pull request that changes only `openapi.json` or the language files is tested
  against freshly made ones and is not held up.
- **HTTP and app sessions** (`AppApiCaller`, `AppSessionManager`) authenticate with the install's
  non-exportable P-256 key (`InstallKeyStore`, channel `org.neopbx.app/install_key`) and rotating
  DPoP tokens (`Authorization: DPoP <access>` plus a fresh `DPoP` proof per request), without
  cookies, CSRF tokens or an `Origin` header (`docs/app-sign-in.md`). Refreshes are serialised per
  phone system inside an isolate and across isolates (`FileSessionRefreshLock`), the new pair is
  stored before it is used, a lost network answer retries once with the previous refresh token
  inside the 20-second grace window, and clock skew is calibrated from the server's `Date` header.
  A refresh refused with `401 token_invalid` (or `400 app_update_required`) signs only that phone
  system out with one sentence explaining why and deletes its tokens and install key; `403
  address_not_allowed`, `429` rate limits and `5xx` server errors keep the key and tokens intact
  and show one sentence explaining why the phone system cannot be reached from here. When app
  lock is enabled, `AppLockGuard` gates refresh token use after the chosen timeout with biometrics
  or the device passcode without wiping stored tokens if unlocking is cancelled. `HttpApiCaller`
  remains only for legacy unit tests; live phone system connections always use DPoP app sessions.
  Errors are `ApiException`: `refused` with the envelope's `code` and the server's sentence (in
  the person's language), `network`, `certificate`, `badAnswer` or `plainHttp`.
- **Certificates**: only what the platform trusts. There is no switch to accept another
  certificate. Plain `http` works only in a debug build made with
  `--dart-define=NEOPBX_ALLOW_HTTP=true`, for the test stack on an emulator
  (`http://127.0.0.1:<port>` over `adb reverse`, because the server's secure-origin check accepts
  loopback addresses and rejects `10.0.2.2`); the debug manifest allows cleartext to localhost and
  `127.0.0.1` (plus `10.0.2.2` for local development) only.
- **Live events**: `connection.liveEvents()` returns one shared `LiveEventSocket` on
  `/ws/console-events` (docs/live-events.md) per `ServerConnection`, started on demand through
  `connection.acquireLiveEvents()` and disposed in `ServerConnection.close()`. It opens with
  `openAppSocket` (fresh DPoP headers, no `Origin`), splits batches, passes `resync` on and emits
  a synthetic `resync` frame after every reconnect, and reconnects after 1, 2, 4, 8, 16, then 30
  seconds (or 30, 60, 120, 240, then 300 seconds when the server closes the socket with code 4000
  as replaced), each 20 % shorter or longer at random. On a 401 handshake refusal or a 1008 close,
  it asks `ServerConnection.refreshAppSession()` to rotate an expired access token once before
  treating the session as ended and marking the phone system signed out; a 403 or a revoked refresh
  stops for good.

### Calling device and SIP socket

Calling runs over the phone system's DPoP app session without cookies, CSRF tokens or an `Origin`
header (`docs/app-sign-in.md`, "Calling device integration"):

1. **SIP credentials**: `MobileCallService` calls `connection.api.issueAppSIPCredentials()`
   (`POST /api/app/sip-credentials`). The first request creates the install's linked calling device
   (`client_kind` `mobile`, `devices.kind` `app`).
2. **SIP WebSocket (`/ws/sip`)**: `MobileCallService` dials `/ws/sip?device=<id>` through
   `connection.openSipSocket(deviceId: creds.deviceId, path: creds.socketPath)`, which offers
   subprotocol `sip`, omits `Origin` and cookies, mints a fresh DPoP proof per upgrade (stripping
   `?device=` from `htu`), and refreshes the access token once on HTTP 401. Once accepted, `/ws/sip`
   remains open across 10-minute access token rotations as long as the app session stays active.

Renaming or removing the linked device updates or ends the app session on the server, and ending
the app session removes the linked calling device and its push registration.

## Sign-in and phone systems

`lib/features/sign_in/` is the flow, `SignInFlow`. On the start screen and in "Add a phone system",
"Scan QR code" is the first, primary action, with manual server address entry and `.enrolment`
setup file import right below it:

1. **Discovery first**: `ServerAddress.parse` (https without a scheme, host and port only), then
   `GET /api/app/discovery` without cookies or credentials. Only methods enabled by the server are
   shown. A NeoPBX server that does not expose `/api/app/discovery` gets a plain sentence asking
   to update the server, with no fallback to cookie sign-in.
2. **Password and second factor**: `POST /api/app/sign-in/password` with a fresh DPoP proof from
   the pending install key, followed by `POST /api/app/sign-in/second-factor` (authenticator code
   or recovery code) when required. An account that must enrol a factor first is told to do it in
   the web console.
3. **Identity provider**: `POST /api/app/sign-in/provider/start` with the phone's recognizable
   install name (such as `NeoPBX on Pixel 9`), opening the single-use two-minute `browser_url` at
   once in the system browser (`BrowserSignIn`, channel `org.neopbx.app/browser_sign_in`:
   `ASWebAuthenticationSession` on iOS, Auth Tab with Custom Tabs fallback through
   `androidx.browser:browser` on Android), where the server shows a confirmation page naming the
   install, the account and the server before issuing a code. On the `org.neopbx.app:/sign-in#...`
   fragment return (with `org.neopbx.app:/oauth/callback#...` also accepted), the app checks PKCE
   S256 and constant-time `state`, treats `error=sign_in_cancelled` as a cancel without a failure
   notice, and exchanges the code over `POST /api/app/sign-in/provider/exchange` signed with the
   same install key.
4. **Passkey**: `POST /api/app/sign-in/passkey/options`, then the native passkey sheet
   (`PasskeySignIn`, channel `org.neopbx.app/passkey`: `AuthenticationServices` on iOS,
   Credential Manager on Android, checking that `rpId` matches the user-chosen server host) when
   the server enables passkeys for this platform, and `POST /api/app/sign-in/passkey`. Self-built
   apps need platform domain association for passkeys to verify: on iOS, an Apple team ID and
   bundle ID configured in the server's app settings (`/.well-known/apple-app-site-association`)
   plus the `webcredentials:<host>` Associated Domains entitlement; on Android, the signing
   certificate's SHA-256 fingerprint and package name in `/.well-known/assetlinks.json` (plus
   `-PneopbxEnablePlayServices=true` or `google-services.json` when targeting Android 9 to 13 via
   Google Play Services; Android 14 and later use the system Credential Manager directly).
5. **QR code, link and setup file**: scan with the camera (permission asked only on first scan,
   CameraX and ZXing on Android, `AVFoundation` on iOS), open a `neopbx://enrol#...` deep link, or
   pick a `.enrolment` file (`EnrolmentPlatform`, channel `org.neopbx.app/enrolment`). The app
   asks `POST /api/app/enrolment` whose account the code signs in, without using it, and shows
   that name and username with the server address for confirmation before creating a key or
   sending anything to `POST /api/app/sign-in/enrolment`. An `account` field in the link is not
   shown: only the server's answer is. Expired or spent codes show a plain sentence and a way to
   scan or import again.
6. **Invitation** (`docs/app-sign-in.md`, Invitation): the scanner, a link and a setup file also take
   an admin's invitation, `https://<server>/invite#v=1&secret=...` or the browser page's
   `neopbx://invite#...` (`parseSetupUri` in `enrolment_uri.dart`). The app asks
   `POST /api/app/invitation` whose account it is and shows the name, username and server with
   **Continue**; only then it makes the install key and calls `POST /api/app/sign-in/invitation`.
   The session that answers can only set the person's own sign-in, so the next step
   (`SignInStep.setupSignIn`) is the choice of a password (`POST /api/app/setup/password`) or a
   passkey made on the phone (`PasskeyCreator`, `createCredential` on the channel
   `org.neopbx.app/passkey`, then `POST /api/app/setup/passkey` and the recovery codes once).
   Nothing is stored before that; afterwards the app refreshes to the full session and stores
   the phone system as in step 7. When the server allows neither in the app (it requires a
   second factor and passkeys are not set up for this platform), the app says to open the link in
   a browser and leaves the invitation unused.
7. **Profile and storage**: `GET /api/console/bootstrap` names the phone system and the person,
   `GET /api/webcaller/me` the extension, and `PhoneSystemsController.add` stores the phone system
   and its DPoP token pair under `session.<id>` in `SecretStore`.

Each phone system has one account and its own hardware-backed P-256 install key (iOS Secure
Enclave or device-only Keychain; Android Keystore StrongBox or TEE), never included in device
backups. Signing out calls `DELETE /api/me/app-sessions/{session_id}`, deletes the stored tokens
and deletes the install key; the phone system stays, signed out, until removed. Removing a phone
system deletes its tokens, install key and per-system caches. Android backups leave the app out,
because keys and sessions cannot move to another phone.

## Status, forwarding, settings and first run

- **Status** (`lib/features/status/`): `ServerStatusRepository` reads `GET /api/me/status` and
  `GET /api/extensions/{id}/forwarding` (for the server's status definitions and custom names),
  updates and clears status via `PUT /api/extensions/{id}/status` (with text up to 120 characters
  and optional `duration_seconds` or `until` + `revert_to`), and refreshes on live events over
  `/ws/console-events` and when a timed status ends. The picker sits in the dial pad top bar and
  in Settings.
- **Forwarding** (`lib/features/settings/forwarding_repository.dart`, `forwarding_screen.dart`):
  `ServerForwardingRepository` reads the person's own extension via `GET /api/me/status`, reads
  and updates rules via `GET`/`PATCH /api/extensions/{id}/forwarding`, reads server status names
  via `GET /api/status-settings`, lists colleague targets via `GET /api/statuses` (excluding self)
  and voicemail boxes via `GET /api/voicemail/my-boxes`, and manages exceptions via
  `GET`/`POST /api/extensions/{id}/forwarding/exceptions` and
  `PATCH`/`DELETE /api/extensions/{id}/forwarding/exceptions/{exception_id}`. Server validation
  messages are shown at the field that failed.
- **Settings** (`lib/features/settings/`): one screen (two columns on a tablet) with Phone systems
  (active system for the dial pad, add, sign in again, rename on this phone, reorder and remove
  with confirmation clearing the session and per-system keys), Appearance and language (system,
  light or dark, the phone's language or any of the 26 product languages, system text size),
  Status and forwarding, Calls (ring tone with preview, vibration, default audio route, call
  waiting, phone call list, noise suppression default, smart paste, audio test with live microphone
  level meter and test tone, and Run setup again), Notifications (permission state with a link to
  phone settings when off; calls stay on; toggles for messages, voicemail and missed calls), Security
  (biometric or device-passcode app lock through `local_auth` with configurable timeout, refresh
  token guard and app switcher privacy cover, Sessions and devices via `GET /api/me/app-sessions`,
  `DELETE /api/me/app-sessions/{session_id}`, `GET /api/me/sessions`, `DELETE /api/me/sessions/{id}`,
  `POST /api/auth/logout-everywhere` and `GET /api/me/devices` with this phone marked and every app
  session removable including this phone's; ending another sign-in asks for the app's step-up
  first, `lib/features/sign_in/app_step_up.dart`, and sign out of this phone), and About (app version,
  server version per phone system from `GET /api/health`, open-source licences and Save diagnostics).
- **First run and microphone state** (`lib/features/settings/first_run_screen.dart`,
  `no_microphone_view.dart`): after the first sign-in, `/setup` walks through choosing the phone
  system (only when there are several), microphone permission with a plain reason, notification
  permission, the audio test and what keeps calls from ringing while the app is closed.
  Any step can be skipped and opened again from Settings. When microphone permission is denied,
  the dial pad, setup microphone and audio steps, and Settings audio test show the blocked state
  with one button to open the phone's settings.
- **Open-source licences**: `dart run tool/gen_licences.dart` generates `lib/core/licences.g.dart`
  from `pubspec.lock` and `THIRD_PARTY_NOTICES.md`. `test/core/licences_test.dart` fails when the
  generated file is out of date.
- **Redacted diagnostics**: `diagnostics_builder.dart` collects app and server versions,
  non-sensitive settings, permission states and system counts without tokens, addresses, phone
  numbers or personal names, then writes and shares a text file through
  `org.neopbx.app/diagnostics`.
- **Platform channels** added by settings and sign-in: `org.neopbx.app/permissions`
  (`Permissions.kt`, `AppPermissionsPlugin` in `AppDelegate.swift`), `org.neopbx.app/app_security`
  (`AppSecurity.kt` for `setRecentsScreenshotEnabled` on Android 13+ and `FLAG_SECURE` on
  Android 9-12 or when app lock is on, `AppSecurityPlugin` + privacy cover in `SceneDelegate.swift`,
  active whenever a phone system is signed in, a sign-in step is open, or app lock is on),
  `org.neopbx.app/diagnostics` (`Diagnostics.kt` with `FileProvider`, `DiagnosticsPlugin` in
  `AppDelegate.swift`), `org.neopbx.app/install_key` (`InstallKey.kt`, `InstallKeyPlugin`),
  `org.neopbx.app/passkey` (`PasskeySignIn.kt`, `PasskeySignInPlugin`) and
  `org.neopbx.app/enrolment` (`Enrolment.kt`, `QrScanActivity.kt`, `EnrolmentPlugin`).

## Chat

`lib/features/chat/` holds team chat and external SMS conversations (direct, group, department and
SMS where the server and permissions allow it).

- **Screens and layout.** `ChatScreen` shows the conversation list, search across conversations
  and messages, filters when external SMS conversations exist, and a new-conversation sheet. When
  the tab is at least 600 px wide (tablet landscape), the list and the open `ChatConversationView`
  sit side by side. On narrower screens tapping a row pushes `/chat/:id`. Messages use alignment
  and monochrome surfaces (`fill` for own messages, `bg` with a hairline border for others), never
  coloured bubbles.
- **Calls and person sheet.** The conversation header dials a colleague's extension or an external
  SMS phone number through `callStarterProvider`, disabled while another call is up. Tapping the
  header opens the person sheet (or members sheet for a group or department).
- **Offline queue and drafts.** Unsent text is kept per conversation. Messages written offline
  enter a per-system ordered outbox (`OutboxMessage`) with visible state, Cancel and Retry, and
  flush in order when the live socket reconnects, checking recent messages and incoming live events
  by `client_id` so interrupted sends do not post twice.
- **Local cache.** `FileChatCacheStore` writes atomic JSON files (temp file plus rename) inside
  one directory per phone system. Re-downloadable conversation snapshots, the last 100 messages
  per thread and downloaded attachments live under the OS cache folder
  (`<cache>/neopbx_chat/<encodedSystemId>/`). Unsent drafts (`drafts.json`) and offline outbox
  items (`outbox.json`) live in non-evictable private storage excluded from device backups
  (`noBackupFilesDir/neopbx_chat/` on Android, `Application Support/neopbx_chat/` with
  `isExcludedFromBackup = true` on iOS) so OS cache purging cannot drop unsent text. Signing out
  or removing a phone system deletes both directories recursively with no leftover database pages.
  Two phone systems never share a folder.
- **Notifications and push handoff.** The push workstream calls `ChatNotificationHandler`
  (`chatNotificationHandlerProvider`): `handleIncomingWake(systemId:, conversationId:, messageId:)`
  fetches the conversation and newest messages from that phone system, updates its cache and shows
  a local notification with inline reply unless the person is already looking at that conversation
  in the foreground. When the app is backgrounded while still connected to `/ws/console-events`,
  incoming `chat.message` events call `handleBackgroundLiveMessage`. Inline replies send directly
  when online or enter that phone system's outbox when offline. When "Hide sender and message text"
  is turned on under Settings (`NotificationSettings.hideMessagePreview`), chat notifications show
  only `NeoPBX` and the localized "New message" text and omit the inline reply action even when OS
  lock-screen previews stay enabled for other apps.
- **Photo metadata removal.** Every photo chosen through "Choose a photo" or captured with
  "Take a photo" has location and other non-display metadata removed before upload on both Android
  (`PhotoMetadataStripper.kt` via `ImageDecoder` and `Bitmap.compress`) and iOS
  (`PhotoMetadataStripper` in `AppDelegate.swift` via `ImageIO`), with `stripPhotoMetadata` in
  `lib/features/chat/photo_metadata.dart` as a second pass before the multipart upload. Removed
  metadata includes GPS coordinates, EXIF camera, device, lens, serial number and timestamp tags,
  MakerNotes, TIFF tags, XMP, IPTC/Photoshop blocks, text comments (`COM`, `tEXt`, `zTXt`, `iTXt`,
  `tIME`) and embedded thumbnails; display orientation, image pixels and colour profiles are
  preserved. Formats or damaged images whose metadata cannot be removed are refused rather than
  sent unstripped, with a notice telling the person to save as JPEG or PNG or use "Choose a file".
  Files sent through "Choose a file" are left untouched.
- **Platform channels.** `org.neopbx.app/chat_platform` handles system browser links, file and
  photo pickers, camera capture, opening or saving received files, and the cache folder.
  `org.neopbx.app/chat_notifications` shows and cancels local notifications and returns tap and
  inline-reply actions. Both live in `ios/Runner/AppDelegate.swift` and
  `android/app/src/main/kotlin/org/neopbx/app/{ChatPlatform,PhotoMetadataStripper,ChatNotifications}.kt`.

## Voicemail

`lib/features/voicemail/` implements the Voicemail tab (`/voicemail`), greeting management and
recording (`/voicemail/greetings`) and mailbox settings (`/voicemail/settings`), all nested under
the voicemail tab branch in `router.dart`.

- **Mailboxes and messages**: `ServerVoicemailRepository` loads the person's own and shared
  mailboxes from `GET /api/voicemail/my-boxes` and permissions from `GET /api/console/bootstrap`.
  When the person has more than one mailbox, a switcher chooses the active box and the tab bar
  shows the total new count across every reachable mailbox. Messages list in pages from
  `GET /api/voicemail/boxes/{id}/messages`, filter by all, new or heard, and expand inline on a
  phone or open in the end column on a tablet. Swipe actions (call back, delete with a 5 second
  undo bar) have matching buttons in the detail view for screen readers and keyboards. Starting a
  call back goes through `callStarterProvider`; opening a chat with a colleague uses
  `GET /api/chat/people` and `POST /api/chat/conversations`.
- **Private audio in memory only**: voicemail recordings (`GET /api/voicemail/messages/{id}/audio`)
  are private and the server marks them `Cache-Control: private, no-store`.
  `JustAudioVoicemailPlayer` keeps downloaded WAV bytes in RAM only and serves them to `just_audio`
  through a `StreamAudioSource` over its in-process loopback proxy; it never writes recordings to
  storage. The byte buffer is zero-filled on stop, when switching messages or phone systems, on
  sign-out and on dispose. `android/app/src/main/res/xml/network_security_config.xml` leaves
  cleartext off globally and permits only `127.0.0.1` for that loopback stream.
- **Audio routing, proximity and background playback**: playback starts through the earpiece and
  lets the person switch to the speaker or a connected Bluetooth headset, change speed (1, 1.5, 2)
  and scrub. `TelecomVoicemailAudioPlatform` (`lib/features/calls/telecom_audio_adapters.dart`)
  implements `VoicemailAudioPlatform` on top of `packages/telecom` so voicemail shares the native
  output routes and phone-call proximity sensor (active only while playing through the earpiece)
  alongside screen-off playback (`UIBackgroundModes` `audio` on iOS, `WAKE_LOCK` and audio session
  on Android). Playback pauses when a phone call starts.
- **Transcripts, greetings and settings**: full selectable transcripts load from
  `GET /api/speech/voicemail/{id}` with retry through `POST /api/speech/voicemail/{id}/transcribe`.
  Greeting recording captures 16 kHz mono 16-bit PCM into memory with a live level meter, encodes a
  RIFF/WAVE buffer (`wav_encoder.dart`) for preview before saving, uploads it as multipart `file`
  to `PUT /api/voicemail/boxes/{id}/greetings/{kind}` and wipes the buffer afterwards. Temporary
  greeting toggling, email delivery and PIN changes use `PATCH /api/voicemail/boxes/{id}`,
  `PUT /api/voicemail/boxes/{id}/pin` and `POST /api/voicemail/boxes/{id}/unlock` when the account
  is allowed to edit the selected mailbox.
- **Live updates**: `ServerVoicemailRepository` listens on `/ws/console-events` and refreshes
  mailboxes and messages on `voicemail.*` events, `call.ended` with `outcome` `"voicemail"` and
  `resync`.

## Contacts, recent calls, team, queues and dial pad

- **Contacts** (`lib/features/contacts/`): `ServerContactsRepository` loads the active phone
  system's company and personal phonebooks (`GET /api/phonebook` for `company` and `personal`
  scopes, `GET /api/phonebook/{id}` for `/contacts/:id`) and shows only what the server permits for
  that account (when `company` returns 403, the personal phonebook still loads). The "On this
  phone" section checks and requests contacts permission (`READ_CONTACTS` on Android, without
  `WRITE_CONTACTS`; `CNContactStore` on iOS) only after the person opens that section and taps
  "Allow contacts". On-device contacts stay in memory only and are never uploaded or cached on
  disk. Each contact detail view (`/contacts/:id`, or split pane on wide tablets) formats numbers
  and offers Call (`callStarterProvider`) and Chat (`/chat`).
- **Dial pad paste and smart paste** (`lib/features/dialpad/number_format.dart`,
  `smart_paste.dart`, `lib/core/platform/dial_clipboard.dart`): pasting onto the dial pad (long
  press on the number field, Paste action, or `Ctrl+V` / `Cmd+V`) strips formatting, `tel:` and
  `sip:` URI wrappers and post-dial suffixes, extracts a phone number from short surrounding text,
  and refuses URLs, dates, emails, lookalike digits from other scripts and non-numbers with a clear
  notice. When the dial pad is visible and empty on app resume and Smart paste is enabled in
  Settings -> Calls, `DialClipboard` (channel `org.neopbx.app/clipboard`, `DialClipboard.kt` and
  `DialClipboardPlugin` in `AppDelegate.swift`) checks `UIPasteboard.general.detectPatterns` for
  `phoneNumbers` on iOS without reading clipboard text until the person taps "Call copied number"
  or "Paste", and on Android inspects `ClipDescription` first (skipping `EXTRA_IS_SENSITIVE`,
  non-plain-text clips, unchanged timestamps and text over 160 characters). Clipboard contents and
  in-memory deduplication fingerprints never reach logs, preferences, diagnostics or the network.
  Emergency numbers pasted or chosen through smart paste go through the same native-dialer handoff
  as typed ones. Smart paste never offers four to eight digits that do not start with 0 or +, also
  written in groups such as "482 913" (a sign-in code or TAN); Paste still takes them. On iOS the
  offer shows before the app may read the text, so its Call checks the text by the same rule and
  puts a code into the field instead of calling it. The web caller has the same rules
  (`web-ui/src/lib/caller/smartpaste.ts`), and both test suites read the same cases from
  `web-ui/tests/fixtures/smart-paste.json`: a change to the rules is a change to that file and
  both implementations.
- **Dial pad matches** (`lib/features/dialpad/real_dial_contacts.dart`, `matching.dart`):
  `RealDialContactsRepository` merges colleagues (`GET /api/presence`), personal and company
  phonebooks (`GET /api/phonebook`), the person's recent calls (`GET /api/calls`) and the phone's
  own contacts (`DeviceContacts`, read only after permission is granted and never uploaded). Entries
  are deduplicated by canonical number (colleague, phonebook, device, recent) and indexed in
  `ContactSearchIndex` so every key press searches digits, T9 names and letters without regex work
  in the inner loop. All phone numbers shown in the app go through `formatNumber` in
  `lib/features/dialpad/number_format.dart`.
- **Recent calls** (`lib/features/recent/`): `ServerRecentRepository` loads the person's own calls
  page by page (`GET /api/calls?extension_id=...`), classifies them from the person's extension as
  missed, incoming or outgoing, groups rows by day and refreshes on `call.ended` and `resync` live
  events. Unseen missed calls are counted on the Recent tab using a per-system timestamp in
  `PreferencesStore`. The call detail (`/recent/:id` on phones and narrow panes, split view on wide
  tablet panes) reads `GET /api/calls/{id}` (including `legs[].quality` when the server sends it),
  resolves device, line and queue names from `/api/overview`, `/api/calls/filters` and
  `/api/me/queues`, and loads recordings (`/api/recordings`, `/api/recordings/{id}/audio`) and
  transcripts (`/api/speech/recordings/{id}`, `POST /api/speech/recordings/{id}/transcribe`). Call
  back always goes through `callStarterProvider`; Chat navigates to `/chat`.
- **Team and queues** (`lib/features/team/`): `ServerTeamRepository` loads colleagues and their
  presence (`GET /api/presence`, `GET /api/status-settings`) and keeps line states live over
  `extension.presence` events. Only departments present on visible colleagues are shown; when
  `GET /api/departments` returns 403 for plain users, names fall back to `GET /api/chat/people`.
  Favourites are stored on the server in `GET`/`PUT /api/devices/{web_device_id}/keys` (kind `blf`,
  preserving other keys) when the account has an editable web device, and fall back to
  `PreferencesStore` on the phone when it does not. A colleague's sheet (`showPersonSheet` on phones
  or split view on wide tablet panes) offers Call (`callStarterProvider`), Chat (`/chat`), Video
  (`videoCallStarterProvider`, delegating to `callStarterProvider`), formatted numbers and the
  favourite switch. When the person is an agent of one or more queues, My queues (`GET /api/me/queues`,
  `PATCH /api/me/queues/{id}`, `GET`/`PATCH /api/me/agent`) shows waiting counts, per-queue login,
  log in/out of all and taking or ending a break.
- **Native channels**: `org.neopbx.app/contacts` (`lib/core/platform/device_contacts.dart`,
  `DeviceContacts.kt`, `AppDelegate.swift`) checks permission, reads on-device contacts (only
  `READ_CONTACTS` on Android) and opens the phone's own add-contact sheet pre-filled with name and
  number (`ContactsContract.Intents.Insert.ACTION` on Android without `WRITE_CONTACTS`,
  `CNContactViewController(forNewContact:)` on iOS) instead of writing contacts silently.
  `org.neopbx.app/recording_audio` (`lib/core/platform/recording_audio.dart`, `RecordingAudio.kt`,
  `AppDelegate.swift`) plays recording WAV bytes with seeking and earpiece or speaker routing.

## Real calls

`lib/features/calls/` connects the call screens, dial pad, settings and voicemail audio to
`packages/call_engine` (SIP over WebSocket and WebRTC) and `packages/telecom` (iOS CallKit /
PushKit and Android self-managed `ConnectionService`).

- **Registration across phone systems**: `MobileCallService` (`call_service.dart`, exposed by
  `mobileCallServiceProvider`) keeps one `CallEngine` running for every signed-in phone system.
  Each system obtains short-lived SIP credentials for its app-session-linked calling device from
  `POST /api/app/sip-credentials` (`client_kind` `"mobile"`, `devices.kind` `"app"`) and ICE servers
  from `GET /api/media/ice-servers`, then registers over `/ws/sip` authenticated with a fresh DPoP
  proof per upgrade through `ServerConnection.openSipSocket`. Outgoing calls use the active system;
  incoming calls ring on every signed-in system, signing out or removing a system unregisters and
  ends its calls, and `/ws/sip` close codes `4401` (checked against `POST /api/app/refresh` so IP
  allow-list blocks keep stored tokens and the install key intact), `4403` (device disabled) and
  `4404` (device removed, clearing cached credentials) stop reconnect loops at once.
- **Emergency numbers**: `EmergencyNumbers` (`emergency_numbers.dart`) matches universal (`110`,
  `112`, `911`), country-specific and server-configured (`GET /api/emergency`) emergency numbers
  across plain digits, spaces, international prefixes (`+49 112`, `0049 112`), outside-line `0`
  (`0112`), service prefixes (`#31#`), `tel:`/`sip:` URIs and post-dial pause suffixes. Every
  outgoing call, transfer, add-person and system/car outgoing call passes through this check first,
  opens the phone's own dialer over `org.neopbx.app/phone` and shows an explanatory sheet without
  sending a SIP `INVITE` or `REFER`.
- **System call integration and audio**: incoming and outgoing calls report to CallKit on iOS and
  the self-managed `ConnectionService` on Android without placing SIP usernames, tokens or
  passwords in handles or logs. On iOS, CallKit owns `AVAudioSession` activation and bridges
  `didActivate`/`didDeactivate` to WebRTC's `RTCAudioSession`; ringback tones play without
  activating `AVAudioSession` on their own. On Android, Telecom owns the audio mode, audio focus
  and the route of every call it carries (`FlutterWebRTC`'s internal `AudioSwitch` is disabled):
  the routes come from the connection's endpoint callbacks, a change is asked of Telecom, and the
  call screen shows a route only once Telecom reports it (`TelecomAudioRouteBridge`,
  `TelecomAudioRoutes.kt`). The bridge maps earpiece, speaker, wired, Bluetooth and car routes
  and enables the proximity sensor only on the earpiece during an active call.
  `TelecomCallAudioService` powers Settings -> Calls (synthesized ring tones and test chime in
  `call_tones.dart`, route list and live PCM16 microphone meter).
- **Call sounds on Android**: Telecom does not ring for a self-managed call, so the app does
  (`CallRinger.kt`): in a loop on the ring stream, with the ring tone of Settings -> Calls (the
  app writes the synthesized tone to a file) or the phone's own, silent in silent mode, only
  vibrating in vibrate mode, held back by Do Not Disturb unless it lets calls from anyone
  through, vibrating as the phone vibrates for calls and only when the app's vibration setting is
  on. It stops on answer, end, decline and a volume key. During a call a second call plays the
  call-waiting tone instead. Ring-back while the other side rings, the busy tone and the
  call-ended tone play on the call's own voice stream (`CallTones.kt`, 425 Hz as in Germany), so
  they come out where the call's audio comes out; `TelecomCallTonePlayer` falls back to
  `just_audio` on iOS. A call that ended busy or from the other side keeps its route for 1.5 s
  for the tone.
- **Calls in the background**: the call's foreground service has the type `phoneCall`, and
  `microphone` whenever the app is visible during a call, which keeps the microphone once the app
  leaves the screen (docs/mobile-telecom.md, rule 3). The notification's Answer opens the
  incoming call screen, which answers while visible. A ringing or running call holds a partial
  wake lock and a Wi-Fi lock. The Flutter engine that runs SIP and WebRTC belongs to the process
  (`MainActivity` keeps it in `FlutterEngineCache`), so a destroyed activity does not end a call;
  the next activity shows the same engine.
- **Diagnostics**: `CallDiagnosticsLog` (`call_diagnostics.dart`) records registration and call
  states with their reasons, routes and media statistics, and the Android side records Telecom
  callbacks, focus, routes, the foreground service, the ringer and the locks
  (`CallDiagnostics.kt`). Settings -> Save diagnostics puts both into the file, in time order,
  without numbers, names, logins or tokens.
- **In-call controls, move, take and push wakes**: `MobileCallService` drives mute, hold/resume,
  two-call swap, conference merge (`POST /api/calls/{id}/merge`), blind and attended transfer
  (`POST /api/calls/{id}/transfer` with SIP `REFER` fallback), RFC 4733 / SIP `INFO` DTMF, noise
  suppression, server call recording (`POST /api/calls/{id}/recording`), sending an incoming call
  straight to voicemail (`POST /api/me/calls/{id}/voicemail`), replying with a short chat or SMS
  message (`POST /api/me/calls/{id}/reply`), moving a live call to another registered device or
  mobile number (`POST /api/me/calls/{id}/move` with `call.move` live events received through a
  `ServerConnection.acquireLiveEvents()` lease on the shared `/ws/console-events` socket), and
  taking a call active on another own device (`ElsewhereCallStrip`, `POST /api/me/calls/{id}/take`).
  When woken by a push for a pending incoming call, `handleWake` brings up SIP registration, arms
  the expected `X-NeoPBX-Take` call id, calls `POST /api/me/calls/{id}/answer` and auto-answers
  only the matching SIP `INVITE`.
- **Call quality**: `CallQualityTracker` (`call_quality.dart`) scores 2-second WebRTC RTP stretches
  with the ITU-T G.107 E-model, shows localized weak-connection causes (`packet_loss`, `jitter`,
  `latency`, `no_audio`) in the call screen and posts the end-of-call summary (`direction`
  `"incoming"` or `"outgoing"`) to `POST /api/webcaller/quality`, retrying `404` up to three times
  while the server writes the call journal.
- **Platform channels**: `org.neopbx.app/phone` (`PhonePlatform.kt`, `PhonePlatformPlugin` in
  `AppDelegate.swift`) opens the native dialer, reads the SIM or locale country ISO code and reads
  the device model; `org.neopbx.app/connectivity` streams network transitions (`ConnectivityManager`
  on Android, `NWPathMonitor` on iOS) so `CallEngine` re-registers and runs ICE restarts on network
  switches. `org.neopbx.app/permissions` also checks and requests Android 12+ `BLUETOOTH_CONNECT`
  when the person picks a Bluetooth route.

## Testing calls on a phone

The CI job `mobile-calling-android` proves on an emulator: ring-back by frequency while the far
phone rings; the route the app shows equals the device Android routes the call to
(`dumpsys audio`) for each route Telecom offers; two-way audio after the home button, with
another app in front, with the screen off, after a minute in the background and with the app's
activity destroyed ("Don't keep activities"), with a wake lock held; an incoming call that rings
out loud and keeps ringing while another app is in front, answered and hung up from the
notification; an incoming call on a locked phone that turns the screen on and is answered over
the lock screen. The emulator has no earpiece (Telecom offers it only the speaker), no Bluetooth
or wired headset, no proximity sensor, no vibration motor and none of a manufacturer's battery
rules. These need a phone. Install a debug build, sign in, allow microphone and notifications (and on a
side-loaded Android 14 or later build, turn on Special app access -> Full screen notifications for
NeoPBX), and call a colleague or the echo service; for each check, Settings -> Save diagnostics
right after a failure and send the file.

1. Earpiece: place a call with the phone at your ear. You hear the ring-back (a 425 Hz beep, one
   second in five) until the other side answers, then both of you hear each other. The screen
   turns off when the phone is at your ear and on again when you take it away.
2. Speaker and back: tap Audio in the call (it says Speaker now), then tap it again. The sound
   moves each time, and the key shows the route you hear. With a watch or a car that can switch the
   route, switch it there: the app follows.
3. Headsets: plug in a wired headset during a call, then connect a Bluetooth headset or car. The
   sound moves to each, the Audio key shows it by name, and the Audio sheet lists every route. Unplug or
   disconnect: the sound returns to the earpiece. On Android 12 and later the app asks for the
   nearby devices permission the first time you pick Bluetooth.
4. Leaving the app: during a call press Home, open another app, swipe NeoPBX away from the recent
   apps list, lock the phone, wait two minutes. The other side hears you all the time and you hear
   them. Tap the call notification: the call screen opens. Hang up from the notification: the call
   ends on both sides.
5. Incoming, phone locked: press Home, lock the phone, wait a minute, call it. The screen turns on
   with the incoming call over the lock screen and the phone rings with your ring tone until you
   answer. Answer: you talk in both directions, also after the screen goes off. (Waking an app
   that was swiped away while no call was running needs a build with push; see "Push" below.)
6. Incoming, another app in front: the call shows as a notification and rings; Answer in the
   notification opens the call screen and the microphone works.
7. Ringer settings: set the phone to vibrate, then silent, then turn on Do Not Disturb; call it
   each time. Vibrate: only vibration. Silent: neither sound nor vibration. Do Not Disturb: no
   ring unless it lets calls from anyone through. Press a volume key while it rings: the ring
   stops and the call keeps ringing on screen.
8. Busy and ended: call a colleague who is busy (or declines): you hear the busy tone. Let the
   other side hang up a call: you hear three short beeps.
9. Battery rules: on a Samsung, Settings -> Apps -> NeoPBX -> Battery: try "Unrestricted" and
   "Optimised", and "Put unused apps to sleep" in Battery -> Background usage limits. With the
   app in the background for an hour, a call must still ring. If it does not with "Optimised",
   say so with the diagnostics file.
10. A second call: during a call, let a colleague call you. You hear the call-waiting beeps in the
    call, not the ring. Answer: the first call is held; swap and end each one.

## The fake server

`tool/src/fake_server.dart` is a NeoPBX for tests, in plain Dart. It answers the routes the app
uses with the real server's recorded answers (the contract goldens in
`neopbx-server/console/contract/testdata/golden/cases`) and keeps sessions, the CSRF token,
second-factor challenges, the provider sign-in for apps and the live event socket. Tests start it
in the test (`test/features/sign_in/sign_in_flow_test.dart`); `dart run tool/fake_server.dart`
runs it alone for an emulator. A route the app starts to use gets an answer here from its golden
case.

## Tests and CI

- `test/` holds unit, widget and golden tests; `test/support/harness.dart` pumps the whole app
  with memory stores and any overrides, at a size, text scale, theme and locale.
- Golden pictures (`test/**/goldens/`) show every component and screen in light, dark and at
  200 % text. They are made and compared on Linux only; elsewhere these tests mark themselves
  skipped. After a deliberate change of a look, run `flutter test --update-goldens --tags golden`
  on Linux and check the pictures before committing them.
- `integration_test/sign_in_test.dart` signs in to a seeded server of the test stack through the
  app routes with password (and restarts to check persistence), second factor and QR enrolment on an
  emulator, signs out and takes the screenshots. `neopbx-server/console/appsession/testdata/dpop_vectors.json`
  holds shared Go and Dart DPoP proof test vectors verified by both `go test ./console/appsession`
  and `test/core/api/dpop_test.dart`.
- `integration_test/calling_test.dart` runs in the `mobile-calling-android` CI job
  (`tool/ci_android_calling.sh` and `packages/call_engine/tool/asterisk_test`) on an Android
  emulator wired to PulseAudio virtual microphone and speaker sinks against a seeded NeoPBX server,
  Asterisk 24 and `phonefarm`, verifying mobile device registration, outgoing and incoming calls,
  two-way audio by Goertzel tone frequency, hold/resume, DTMF and hang-up.
- `tool/format.sh` formats everything but the generated files; `--check` is what CI runs.
- The CI job `mobile` (in `.github/workflows/ci.yml`) runs when the app or a file it reads
  changed: `checks` (format, analyze, the generated files, `flutter test`), `android` (a debug
  APK, the server and the sign-in on an emulator, the screenshots as the artifact
  `mobile-screenshots`) and `ios` (a simulator build without signing).

## The design system

The design is "Quiet" (`design/quiet/tokens.json` at the top of the repository, shared with the
web caller). `dart run tool/gen_tokens.dart` writes `lib/design/tokens.g.dart` from it, and
`test/design/tokens_test.dart` fails when the two differ.

- Colours come from `context.neo` (`NeoColors`, light and dark). Ink on the background by
  default; lime only on the one button that starts or picks up a call; red only on what ends
  one; amber only for a call in trouble.
- Type: `NeoText`. Funnel Display for the typed number, names on call screens and page titles;
  IBM Plex Sans with tabular figures for everything else. Sizes 12, 14, 16, 24, 32, 44 only.
- Sizes, spacing, radii and motion: `NeoSize`, `NeoSpace`, `NeoRadius`, `NeoMotion`. With the
  system's reduced motion every animation is instant (`context.reduceMotion`).
- Components (`lib/design/widgets/`): `DialKey`, `DialPad`, `TypedNumber` (44, 32, 24 px),
  `CallControl` with its on-state, `CallButton`, `HangUpButton`, `RoundCallAction`,
  `CallPillButton`, `NeoButton`, `NeoRow`, `LineRow`, `OptionRow`, `NeoSwitch`, `FilterChips`,
  `NeoSheet` and `showNeoSheet` (bottom sheet on a phone, popover on a tablet), `NeoTopBar`,
  `NeoTabBar`, `NeoListTabs`, `StatusPicker`, `PhoneSystemPicker`, `QualityBars`, `Avatar`,
  `PresenceMark`, `EmptyState`, `NeoTextField`. Every tappable thing is a `NeoPressable`.
- Flat, as the console and the web caller ("Flat" in design/console/README.md): a page is one
  surface, lists are rows with hairlines, no card, no box and no bar at an edge. `NeoButton`'s
  default is a word without a frame (`NeoButtonKind.text`); one filled action per page
  (`primary`, or `lime` for the one that starts a call); `fill` is a filled shape without a frame
  for an action of a call next to it (Chat beside Call back). `NeoIconButton(disc: true)` is the
  call keys' filled disc. Filters (`FilterChips`) are words, the chosen one underlined, in one
  line that scrolls sideways. `NoticeBox` is a plain row with its mark; `StateMark` is the icon
  alone. A search field shows its label inside. `LineRow(opens: false)` drops the chevron of a
  row that acts at once (Copy number). `test/app/pages_golden_test.dart` draws every tab and
  Settings on 320 by 568, 430 by 932 and 1024 by 768, in light, dark and at 200 % text.
- The gallery (Settings, Component gallery, debug builds) shows all of them and every call
  screen. The golden tests in `test/design/` draw the components in light, dark and at 200 %
  text; `test/calls/` draws every call screen on the smallest phone (320 by 568), a large phone
  (430 by 932) and a phone on its side (740 by 360), each in light, dark and at the largest
  text.

The fonts are under the SIL Open Font License 1.1; their notices are in `assets/fonts/` and on
the app's licence page. The icons are Flutter's Material icons (Apache-2.0).

The app icon and the small icon of every notification on Android come unchanged from
neodeskapp/branding (`neopbx/android/`, written by `neopbx/make_logo.py`). Android draws a
notification's small icon from its alpha only, so it is the one-colour mark
(`res/drawable/ic_stat_neopbx.xml`); the accent is the call button's lime from the tokens
(`res/values*/colors.xml`). `packages/telecom` uses them for the call notifications through
`TelecomRuntime.notificationSmallIcon` and `notificationAccentColor`, which `NeoPbxApplication`
sets. `test/app_icon_test.dart` fails when a notification uses another small icon.

### The call screens

`lib/features/calls/call_screens.dart` draws the ringing screen and the call by the same rules as
the web caller (docs/caller-design.md), so the two read as one product:

- The name large, one quiet line under it (the number when it is not the name, and the contact
  person), then the time. No picture or initials, no "called you" line. Quality bars and their
  sentence only when the call goes bad. A call of three or more is named by everyone in it
  ("Lea Brandt and Jonas Weber"), read from the engine after Join and on every call event.
- Ringing: Send to voicemail and Reply as two quiet words under the name, Decline and Answer
  large at the foot. The line it came in on under the number. The lock screen's own ringing
  screen on Android (`packages/telecom`, `IncomingCallActivity`) has the same parts.
- Every action of a call is a round key with its word under it: Mute, Hold, Keypad, Audio,
  Transfer, Add person, Record, Move this call, Noise suppression (and Video once video calls
  exist). A key that works again in a moment stays in its place, dimmed: all but Audio and
  Noise suppression while the call rings out; Mute, Keypad and Record on hold; Transfer and Add
  person while a second call is up; all of them while the call reconnects. A key the server or
  the phone cannot offer is not drawn (Record without the server's recorder, Move this call
  without another device, Video). After Ask first the same Transfer key hands the held call
  over.
- Audio says where the sound is: "Audio" at the ear, and filled, with the route's name
  (Speaker, AirPods Pro, Car audio), anywhere else. With only the earpiece and the speaker one
  tap switches between them; with more routes it opens the Audio sheet, which follows the call
  while it is open and closes on a pick.
- The other call is a plain row at the top with a hairline under it and its actions as pills
  (Decline and Hold and answer while it rings, Swap and Join while it waits on hold); on a
  phone on its side it runs across the top on one line.
- Hang up is the widest thing on the screen, at the foot, in the same place in every state.

`CallLayout.compute` takes every size from the space the screen has: the keys four to a row
(three when four would leave one or two alone in the last row, below 332 px and with large
text), each as large as its column allows up to 60 px on a 320 px phone and 80 px from 430 px,
smaller when the height is short, never under 44 px. Answer and Decline 64 to 84 px. The name
24 px on screens under 640 px high, 32 px above. On a tall phone the keys sit right above Hang
up, in reach of the thumb; on a phone on its side the call is on the left and the keys on the
right. Text follows the system's size up to 1.5 times (`callTextScaleLimit`); the words under
the keys take two lines, and a word longer than its column is drawn smaller. At the normal text
size nothing scrolls from 320 by 568 up, also with two calls; at the largest text the smallest
phones scroll the upper part and keep Hang up, Answer and Decline in place.
`test/calls/call_screens_layout_test.dart` holds these rules.

## Accounts and keys

There are no Apple, Google or signing accounts for NeoPBX yet (decision P60). The app builds and
runs without any: debug builds, an unsigned release APK, and the iOS simulator. Keys come from
files that are never in the repository: `android/key.properties` for the release signing, and the
iOS team is set in Xcode by whoever has the account. No `google-services.json`, provisioning
profile or team id goes into the repository.

## Building and testing

```sh
cd apps/mobile
flutter pub get
flutter analyze --fatal-infos
flutter test                          # unit and widget tests; goldens compare on Linux only
flutter test --update-goldens         # on Linux, after a deliberate change of a look
flutter run --dart-define=NEOPBX_ALLOW_HTTP=true   # debug build that may use the test stack's http
```

Golden pictures are made and compared on Linux, because text is drawn slightly differently on
each system; on other systems those tests mark themselves skipped.

## The desktop app

The same app runs on Windows, macOS and Linux (`windows/`, `macos/`, `linux/` next to `android/`
and `ios/`). It stays in `apps/mobile`: every screen, the call engine and the stores are the
phone app's, and moving the folder would break every branch that works on the app now. The
folder can take a name that fits both once the Electron app (`apps/desktop`) is gone.

A computer is told apart by `isDesktopPlatform` (`lib/core/platform/desktop_platform.dart`,
following `defaultTargetPlatform`, so widget tests can set it with `TargetPlatformVariant`).
What differs from a phone:

| Part | Windows | macOS | Linux |
|---|---|---|---|
| Install key (`InstallKeyStore`) | CNG: the TPM where there is one, else the software key storage, not exportable (`windows/runner/install_key.cpp`) | The keychain; the Secure Enclave once the app is signed with a team (`InstallKeyPlugin` in `macos/Runner/AppDelegate.swift`) | Made in the app (`SecretInstallKeyStore`), the private part in the keyring |
| Secrets (`SecretStore`) | `flutter_secure_storage` (DPAPI) | `flutter_secure_storage`, the login keychain (the data protection keychain needs a signed app) | `LinuxSecretStore`: the Secret Service over D-Bus |
| Microphone permission | Settings, Privacy, Microphone, read from the registry (`DesktopAppPermissions`) | Asked by the system (`AppPermissionsPlugin`) | None |
| Setup file | The system's file dialog (`DesktopEnrolmentPlatform`) | Same | Same |

Who else can use the install key and the session on the same computer:

| System | Other programs of the same account | Other accounts |
|---|---|---|
| Windows with a TPM | Can ask the TPM to sign with the key while the account is signed in; nobody can copy it out | No |
| Windows without a TPM | Can sign with the key: it is in the software key storage under DPAPI, and "not exportable" is a policy there, not a wall. They can read the session too | No (DPAPI per account); an administrator can |
| macOS, unsigned build (P60) | Get the system's prompt: the keychain items name this build in their access list. After an update the new build is another program to the keychain, so the app asks for the login password once per item (session and install key) | No; an administrator can |
| Linux | Can read every item while the keyring is open: GNOME Keyring and KWallet have no access list per program | No (each account has its own session bus); root can |

- The install signs in with the kind `desktop`; the server gives it a calling device with the
  client kind `desktop` (the device kind is `web`, as for the Electron app and browsers).
- There is no QR scanner on a computer: the sign-in starts with the server address, a setup
  file below it.
- **One app per session, and links.** A second start hands its command line to the running app
  and ends: on Windows over `WM_COPYDATA` to the window, guarded by the mutex
  `Local\org.neopbx.app` (`windows/runner/single_instance.cpp`); on Linux through GApplication's
  uniqueness on the session bus (`linux/runner/my_application.cc`); on macOS LaunchServices runs
  one app (`LSMultipleInstancesProhibited`) and sends links as Apple events. The channel
  `org.neopbx.app/desktop_links` gives Dart the start's links and each later one
  (`DesktopLinks`), and `classifyDesktopLink` (`lib/features/desktop/`) tells them apart:
  - `neopbx://enrol` and `neopbx://invite` go to the sign-in, as on a phone;
  - `org.neopbx.app:/sign-in#...` finishes an identity provider's sign-in: on a computer the
    provider's page opens in the default browser (`DesktopBrowserSignIn`, only `https` or this
    computer's `http`), and the server sends the browser back to that link;
  - `tel:`, `callto:` and `sip:` open a sheet with the number, Call and Put in dial pad: a link
    comes from any page, so it never calls without a click. One link is asked at a time: a link
    that arrives while the sheet is open is dropped, so no other number slides in under the click.
    A link to an emergency number (the phone system's list, `GET /api/emergency`, and the
    country's numbers) says so on the sheet, and no button has the focus, so Enter alone places
    no call (#1184).
- **Start and links in Settings** ("Start and phone links", on a computer only): start at sign-in
  (the `Run` key on Windows, a launch agent on macOS, an XDG autostart entry on Linux, each with
  `--hidden`, which starts the window minimised) and "Open phone links with NeoPBX"
  (`DesktopIntegration`). A release build takes `neopbx` and `org.neopbx.app` at every start, and
  `tel`, `callto` and `sip` when the setting is on: `HKCU\Software\Classes` on Windows,
  `LSSetDefaultHandlerForURLScheme` on macOS, a desktop entry in `~/.local/share/applications`
  with `xdg-mime` on Linux. Debug builds leave the system's handlers alone.
- Linux without a keyring: `LinuxSecretStore` throws `SecretStoreException`, and the sign-in
  says so before the password (`SignInProblem.noKeyring`). A keyring that is locked or missing
  when the app starts shows the same sentence with Try again, and the sign-in is kept. It talks to the Secret Service itself
  because libsecret's wrapper in `flutter_secure_storage` ends the process on such an error.
- A keyring that locks while a token refresh is on its way: the server has already spent the old
  refresh token, so the new pair stays in memory and the session goes on with it
  (`AppSessionManager`), and the sign-out and a new connection read it from memory as well
  (`PhoneSystemsRepository`); it is stored again before the next refresh, and on a timer from 30
  seconds up to ten minutes. The timer writes only while the keyring is unlocked (its `Locked`
  property, `SecretStoreLock`), so a dismissed unlock prompt comes up again only with the next
  refresh, not on the timer (#1190). A refresh waits at most five seconds for the store in all, and an unlock
  prompt nobody answers is dismissed after two minutes. If the app quits before the keyring
  opens, the next start has only the spent token, and the person signs in again.
- **Emergency numbers** go through the phone system on a computer, as in the web caller: a computer
  has no phone dialer and no mobile network that knows where it is
  (`MobileCallService.emergencyToPhoneDialer`, off on a computer, #1098). The phone system routes
  them by its emergency rules ([calling.md](calling.md#emergency-calls)). A phone keeps handing
  them to its own dialer. An emergency call is never refused because the microphone is off or not
  allowed (P84): it is placed with the microphone optional (`CallEngine.dial(microphoneOptional:)`),
  the control centre gets the number and can call back, and the call screen says the microphone is
  off with Turn on microphone, after which the call tries it again every 2 s for 2 minutes.
- CallKit, the telecom framework, push and the car have no desktop part: the call service runs
  without them, and a computer stays registered while the app runs.
- Sound: the call engine plays and records the call itself. The app's own tones (ring-back, the
  ring tone of Settings, the test tone) are the phone app's (`CallToneGenerator`), played on
  Windows and Linux by the system's own player (`DesktopTonePlayer`: `PlaySound` in
  `windows/runner/desktop_sound.cpp`; `paplay`, `pw-play` or `aplay` on Linux) and on macOS with
  `just_audio`. There is no audio engine of the app's; devices come with the call engine.
- Ringing: a phone's call system rings (CallKit, the Android ringer); a computer has none, so the
  app rings itself while a call rings and no other call runs (`MobileCallService.ringsItself`).
- **The incoming-call window** (`incomingPopupProvider`, `IncomingPopup`): while the app is in the
  tray, a ringing call turns the window into concept C's small window, 360 by 104, at the lower
  corner on the strip's side, on top of other programs and without taking the keyboard: who
  calls, their number, the line, Decline and Answer. Answer brings the strip back with the call;
  Decline, or the call ending, puts the app back in the tray. The runners place it (`popup` on
  `org.neopbx.app/desktop_window`); GNOME on Wayland places windows itself, so there it opens where
  GNOME puts it.
- **A ringing call while the window is on the screen but not in front** (`callNotificationsProvider`,
  `lib/features/desktop/call_notifications.dart`): on Linux a notification of the freedesktop
  service with Answer and Decline, critical so it stays until the call is answered or ends; on
  macOS a notification of the Notification Center with the same two actions
  (`CallNotificationsPlugin`); on Windows the taskbar button flashes until the person looks. The
  system's toasts on Windows need the app's id on a Start menu shortcut, which the installer
  makes. In front, the strip shows the call and nothing else does. When another call rings in
  place of the first, the notification is replaced and names it, so Answer answers the call it
  names; a click on a notification the call outran does nothing.
- **The tray** (`trayProvider`, `lib/features/desktop/tray/`): the mono mark with a lamp (lime in a
  call, red and blinking while one rings) and the count of missed calls, unheard voicemail and
  unread chat. Its menu is concept C's: the state, "Call from" per phone system, Available, Away
  and Do not disturb, the last three people to call back, Show NeoPBX, Settings and Quit. A click
  on the icon shows the app (on macOS it opens the menu, as every menu bar item does). Windows:
  `Shell_NotifyIcon` (`windows/runner/desktop_tray.cpp`); macOS: an `NSStatusItem` drawn from its
  shape (`TrayPlugin`); Linux: a StatusNotifierItem with a dbusmenu menu over D-Bus
  (`LinuxSystemTray`), which KDE Plasma, Xfce, Cinnamon, MATE, LXQt, the wlroots bars and GNOME
  with the AppIndicator extension show. While the tray is there, closing the window hides it and a
  start at sign-in goes straight to the tray; where there is none (GNOME without the extension)
  the window closes and starts as usual.
- **The badge** (`badgeProvider`, `lib/features/desktop/badge.dart`): the tray's count on the
  app's icon. Windows: an overlay icon on the taskbar button the app draws
  (`ITaskbarList3::SetOverlayIcon`); macOS: the dock icon's badge; Linux: the
  `com.canonical.Unity.LauncherEntry` signal, which KDE Plasma, Ubuntu's dock and Dash to Dock
  show.
- **Shortcuts outside the window** (`shortcutsProvider`, `lib/features/desktop/shortcuts/`): Show
  NeoPBX (Ctrl+Shift+Space, the column opens with the field ready), call the selected number
  (Ctrl+Shift+D: the selection on Linux, else the clipboard; without a number the field opens),
  Answer (Ctrl+Shift+A) and Hang up (Ctrl+Shift+E, declines a ringing call). Settings, Keyboard,
  changes them: a click on a row waits for the keys, Backspace takes the shortcut away, Esc keeps
  it; keys another action had move to the new one. Keys another program holds show as such.
  Windows: `RegisterHotKey` (`windows/runner/desktop_shortcuts.cpp`); macOS: Carbon's
  `RegisterEventHotKey` (`ShortcutsPlugin`), which needs no accessibility rights; X11: key grabs on
  the root window (`linux/runner/desktop_shortcuts.cc`). Wayland gives no app keys while another
  program is in front, so Settings says so there instead of the rows.
- **The policy file** (`DesktopPolicy`, `lib/features/desktop/policy.dart`): what an
  administrator sets for every person on the computer, in `/etc/neopbx/policy.json` (Linux),
  `%ProgramData%\NeoPBX\policy.json` (Windows) or `/Library/Application Support/NeoPBX/policy.json`
  (macOS); an installer, Intune, a group policy or a configuration tool writes it (#529):

  ```json
  {
    "server": "https://pbx.example.com",
    "start_at_sign_in": true,
    "open_phone_links": true,
    "shortcuts": { "show": "Ctrl+Shift+Space", "call_selection": "", "answer": "Ctrl+Shift+A", "hang_up": "" },
    "call_page": { "url": "https://crm.example.com/search?number={number}", "when": "ringing" }
  }
  ```

  Every key is optional. `server` (https only) is set up on the first start without asking, as
  `--server=https://pbx.example.com` on the command line does. The other keys are fixed: Settings
  shows them disabled, says the administrator set them, and start at sign-in follows the file at
  every start. An empty shortcut means none; keys the file gives one action leave the person's
  other action. What the app does not understand it leaves out and lists in the diagnostics.
- **Diagnostics** (`desktopDiagnosticsProvider`, `DesktopDiagnosticsExporter`): Settings, Save
  diagnostics, writes the redacted report where the person says in the system's save dialog, with
  a Desktop part: how the window sits, whether the tray took its icon, the shortcuts (set, held by
  another program, or not offered by the desktop), what the policy file sets and what in it the app
  did not understand, and whether the system's do not disturb is on.
- **Updates** (`DesktopUpdater`, `updatesProvider`, `lib/features/desktop/updates/`): a minute
  after the start and every six hours the app looks for the newest `desktop-vX.Y.Z` release on
  GitHub newer than itself, checks its `manifest.json` against the ed25519 release key (the
  server's, copied into `release_key.dart`), downloads the package for its system and kind and
  checks its size and SHA-256. The update installs when the person quits from the tray or presses
  "Install version …" in Settings, and never while a call runs. The kind is the installer's
  (`package-kind` next to the program: exe, msi, dmg, deb, rpm) or an AppImage's; a build from
  source is not updated. Every check fails closed, and there is no release key yet (P60, #605), so
  today the app finds releases and installs none. A preview build (`X.Y.Z-preview.<commit>`) is
  on no release channel and never looks for an update. The diagnostics say why.
- **The page for incoming calls** (`callPageProvider`, `lib/features/desktop/call_page.dart`): a
  web address with `{number}` (Settings, or `call_page` in the policy file), such as a search in a
  customer system, opens in the default browser once per incoming call, when it rings or when it
  is answered, as set. Only https (http only to this computer), `{number}` once, and the page must
  stay on the address's own site whatever the number holds (#528).
- **Awake during calls** (`keepAwakeWhileCallingProvider`): while a call rings or runs the computer
  does not go to sleep: `SetThreadExecutionState` on Windows, an IOKit power assertion on macOS,
  systemd-logind's sleep and idle inhibitor on Linux.
- **Do not disturb**: while the computer's do not disturb or Focus is on, a call rings silently
  and still shows (`SystemDoNotDisturb`, `MobileCallService.mayRing`). Windows: notifications or
  their sounds off. macOS: an active Focus, readable only with Full Disk Access, else taken as
  off. Linux: GNOME's banners off, or KDE Plasma's do not disturb until a time still to come.
- **The window is the strip** (the owner's concept C): on a computer the router's tabs live in
  `StripShell` (`lib/features/desktop/strip/`) instead of `HomeShell`. A 76 px strip on a screen
  edge holds the mark, Call, the favourites with their busy lamps (a click calls, or asks first
  with "Ask before calling from the strip"), Team, Recent, Voicemail and Chat with their counts,
  one mark per phone system and Settings. The column beside it (340 px, wider by dragging its
  outer edge, a list and a detail side by side from 640 px) opens on a call, when the person
  types or picks a section, and folds 2.5 s after the last call and on Esc; a running call keeps
  it open, the mark folds it anyway and the strip then shows the call with Hang up. Typing a name
  or number and Enter calls the first match (`StripController`, `stripMatchesProvider`). Before
  sign-in the window is a normal 400 by 760 window.
- **The edge, per system** (`DesktopWindow`, channel `org.neopbx.app/desktop_window`):

  | System | What the window does | The edge kept free |
  |---|---|---|
  | Windows | No frame, on top, an app bar (`SHAppBarMessage`, `windows/runner/desktop_window.cpp`); a full-screen app goes over it | Yes, the strip's width |
  | macOS | A borderless window at the `.floating` level on every Space (`DesktopWindowPlugin`) | No: macOS has no way; Settings says other windows can go under it |
  | Linux, X11 | Folded a dock window with `_NET_WM_STRUT_PARTIAL`, open a normal window without frame on top (some window managers give a dock no keyboard) (`linux/runner/desktop_window.cc`) | Yes, while folded |
  | Linux, Wayland with layer-shell (KDE Plasma, wlroots) | A layer surface on the edge; `libgtk-layer-shell.so.0` is used when it is installed | Yes, its exclusive zone |
  | Linux, Wayland on GNOME | A normal narrow window with the strip and the column, always open; Settings says why | No |

  `NEOPBX_DOCK=off` in the environment makes it a normal window on any Linux desktop. The edge
  (left or right) is in Settings, "Screen edge".
- Settings, "Start and phone links" and "Screen edge", show on a computer only.
- macOS runs without the App Sandbox and with the microphone entitlement, as the Electron app;
  the builds are unsigned (decision P60).

**Packages** (`apps/mobile/packaging/`), unsigned until the owner's keys exist (P60):

| System | Package | Installs |
|---|---|---|
| Windows | `neopbx-desktop-X.Y.Z-windows-x64-setup.exe` (NSIS) | For the person who runs it, without an administrator, into `%LOCALAPPDATA%\Programs\NeoPBX`; `/S` installs without asking |
| Windows | `neopbx-desktop-X.Y.Z-windows-x64.msi` (WiX 5) | For everyone, into Program Files: `msiexec /i … /qn SERVER=https://pbx.example.com` sets up that phone system (the machine policy `HKLM\SOFTWARE\Policies\NeoPBX\Server`, which Intune or a group policy can set too) |
| macOS | `neopbx-desktop-X.Y.Z-macos-universal.dmg` | Drag NeoPBX to Applications |
| Linux | `neopbx-desktop-X.Y.Z-linux-x64.deb`, `.rpm` | Into `/opt/neopbx` with the menu entry and the icon; needs glibc 2.35 or newer |
| Linux | `neopbx-desktop-X.Y.Z-linux-x64.AppImage` | Runs where it is; needs GTK 3 and libsecret, which desktops have |

Each package writes `package-kind` next to the program (in the app's resources on macOS), and an
update comes as the same kind. Build a release with `--dart-define=NEOPBX_APP_VERSION=X.Y.Z` and the
same `--build-name`, then `packaging/<system>/package.sh BUILD X.Y.Z OUT`. The CI job `desktop
packages` builds them on each system and tests them as a person uses them
(`packaging/<system>/test.sh`): install, start (the window comes up, a second start hands its
`tel:` link over and ends), install the next version over it, start, remove, and nothing is left.
Linux tests the deb on Ubuntu 22.04, the rpm on Fedora 41 and the AppImage; Windows the installer
and the MSI with `SERVER=`; macOS the disk image. A call is not part of it: the calls are the
`desktop app` job's, with the same code in a test build.

Building needs the system's Flutter desktop tools (Visual Studio with C++ on Windows, Xcode on
macOS; on Linux `clang cmake ninja-build pkg-config libgtk-3-dev libsecret-1-dev libpulse-dev`),
and a JDK for the `jni` package that comes with `path_provider`:

```sh
cd apps/mobile
flutter run -d linux --dart-define=NEOPBX_ALLOW_HTTP=true    # or -d windows, -d macos
```

The CI job `desktop app` proves it on each system:

- **Linux**: `integration_test/desktop_calling_test.dart` (`tool/ci_desktop_calling.sh`) signs in
  to a seeded server with Asterisk and the phone farm, registers, calls phone B (the harness hears
  the app's ring-back while B rings) and takes a call
  from it, with two-way audio checked by frequency through PulseAudio's virtual microphone and
  speaker, hold with music on hold, DTMF and hang-up; then 112, which the phone system journals
  as an emergency call from the desktop device (the test stack's trunks are off, so it goes no
  further). The harness takes the window's pictures
  (`/step/desktop-shot`); they are the artifact `desktop-screenshots`. The session has a login
  keyring (`gnome-keyring-daemon --login`), as a desktop login makes one.
- **Every system**: `integration_test/desktop_smoke_test.dart` (`tool/ci_desktop_smoke.sh`)
  signs in to the fake server, which checks every DPoP proof, with the install key in the
  system's key store and the session in its secret store; starts the app a second time with a
  `tel:` link and checks that the running app shows it; then opens the microphone and carries its
  audio between two peer connections over ICE and DTLS-SRTP. A runner without an audio input
  device says so in the log. It also checks that the folded window is the strip's 76 px where the
  system docks, and on X11 that `_NET_WM_STRUT_PARTIAL` keeps the right edge, that the tray takes its icon (Windows and macOS), and that pressing Ctrl+Shift+Space
  for real (xdotool on X11, SendInput on Windows) opens the folded column. Windows and macOS
  runners have no Docker for Asterisk, so this is their test.

## Push

A phone system wakes the app through the push relay ([push-relay.md](push-relay.md)) when a call
rings for the person, a chat message or a voicemail arrives, and the app is not registered over
SIP (closed, swiped away, asleep). The wake carries a random handle, the relay's id of the phone
system and a kind, nothing about the caller or the message. The app reads those from the
person's own server after the wake.

### Registration

`PushService` (`lib/features/push/push_service.dart`, started by `createAppContainer()` in
`main.dart` before the first screen) asks `telecom` for the platform's tokens: the FCM token on
Android, the PushKit VoIP token and the APNs alert token on iOS. For every signed-in phone system
it sends them to `PUT /api/me/devices/{id}/push` once `MobileCallService` has the system's calling
device and SIP password (`appDeviceChanges`), with one device credential per sign-in (two random
16-byte values in base64url). It sends them again when the platform changes a token, and on the
next start. The credential, the device and the relay's server id stay in `SecretStore` under
`push.<system id>`, a key of the phone system, so signing out and removing the system delete them;
the server removes the registration with the app session. Several phone systems each get their
own registration and credential.

A build without push (Android without `google-services.json`) has no token. Settings then says
in one sentence that calls arrive only while the app is open (`pushAvailableProvider`).

### A call wake

1. The native side rings at once, before Dart runs: CallKit on iOS (Apple ends apps that report
   no call for a VoIP push), the self-managed connection with the app's ringer and the
   full-screen call screen on Android. It shows "NeoPBX call" in the person's language
   (`mobile.push.provisional_caller`), which `telecom` keeps on the phone for the next cold
   start.
2. On Android a push that finds no Dart listener starts the app's process-wide Flutter engine
   without a screen (`NeoPbxApplication` sets `TelecomRuntime.backgroundEngineStarter`); iOS
   starts its background engine from PushKit.
3. `PushService` finds the phone system by the server id and reads the item with
   `GET /api/me/devices/{id}/push/pending?handle=` and `Authorization: Device <credential>`, which
   needs no session. `MobileCallService.resolvePushCall` names the caller on the call screen, or
   ends the call: missed (with the caller's name, as a missed call) when the item says so,
   answered elsewhere when the item is gone.
4. Answer on the call screen, the notification or the lock screen calls `handleWake`: SIP
   registers, `POST /api/me/calls/{id}/answer` asks the server to ring this device with
   `X-NeoPBX-Take`, and that INVITE is answered at once and bound to the ringing call. When the
   ring time ends while that device connects, nothing moves on at "no answer" until it answered or
   its own ring time is over: not the person's forward on no answer or voicemail, not a ring
   group's next member, no-answer destination or live state, not a queue's missed offer or
   maximum wait. The person's other devices ring on meanwhile, and the call's records and the
   queue's counts say answered when it answers. An Answer that arrives after the ring time ended
   is refused (`call_not_ringing`), so the call cannot ring on without end; a decline on that
   device ends the wait at once. Every application takes this step through
   `engine.Call.AwaitPendingAnswer`.
5. While it rings, the app asks for the item every 4 seconds and ends the call when it stops
   ringing (the `ended_elsewhere` wake does the same at once on Android); after 90 seconds
   without news it ends as unanswered. When three reads in a row reach no server (about 12
   seconds: airplane mode, a tunnel, a server that does not answer), the call cannot be answered
   any more: it ends as unanswered, which the phone's call list shows as missed, and a
   notification says "The call ended while this phone was offline." (Settings, Notifications,
   Missed calls), without the caller; tapping it opens Recent.

Races: a second push for the same call rings once; a SIP call from the same caller that rings
while the push call shows is joined to it, not shown twice. On Android a wake for a phone system
the phone is not signed in to rings nothing: Dart gives `telecom` the relay ids of the signed-in
phone systems (`TelecomConfig.pushServerIds`, kept on the phone for the next cold start), and the
native side drops a wake for another id before it rings or starts Dart. iOS must report every VoIP
push to CallKit, so there such a wake ends its call as soon as Dart reads it and asks no server. A
wake that comes late finds the call gone and ends it. Declining a push call, also before the app read the wake, sends
`POST /api/me/devices/{id}/push/decline` with the device credential: the server stops offering the
call to this phone, records no missed call here and keeps ringing the person's other devices (when
none rings any more, the person declined the call).

### Off the screen

Android freezes an app soon after it leaves the screen, and iOS suspends it. A frozen app keeps its
SIP socket open and answers nothing, so the server would ring it there and send no push. The app
therefore unregisters 5 seconds after it left the screen, when no call is up and push reaches that
phone system (`MobileCallService.checkIdle`), and registers again when it is back on the screen or
a wake needs SIP. A build without push stays registered: that is its only way to get calls.

The server does not trust a registration it cannot hear either. The app sends a keep-alive every 25
seconds; an app device whose socket carried nothing for 40 seconds (`sipws.SilentAfter`) still rings
over SIP and gets a wake as well, because the phone may have frozen the app before it could
unregister. Asking the app first (a qualify) would hold up every ring to such a device by the time
the question takes, while ringing both costs nothing: the app shows a SIP call and a push call from
the same caller as one, and Answer on the push call waits for the SIP call when the server says it
rings this device already (`answer_in_progress`).

### Message and voicemail wakes

Both read their item the same way. A chat message goes to `ChatNotificationHandler.handleIncomingWake`,
which updates the cache and shows a notification with reply, or with "New message" only when
previews are hidden. Settings, Notifications, Messages off shows nothing. A voicemail shows "New
voicemail" without the caller and without reply; tapping it opens the Voicemail tab. Voicemail
off in the settings shows nothing.

### Locked phones, Doze and Do Not Disturb

The relay sends Android high-priority data messages, which Doze and app standby deliver and which
put the app on the temporary power allowlist, so it may start its call's foreground service. The
full-screen call screen needs the full-screen intent permission on Android 14 and later (granted
to calling apps from the Play Store, asked for in the phone's settings otherwise). Battery saving
rules of a manufacturer can still hold back a wake. Do Not Disturb applies as for any call: the
app's ringer stays silent unless calls from anyone may ring. On iOS, CallKit follows the Focus
mode the person set for calls.

### Calls when the app is closed

Settings, Calls, "Calls when the app is closed" (`/settings/calls-closed`, and the last step of the
first run) lists what on this phone keeps calls from ringing, each in one sentence with the button
to the system's page for it (`PhoneChecks` in `lib/features/push/phone_checks.dart`): the
microphone and notification permissions, the full-screen permission on Android 14 and later,
battery rules (`PowerManager` and background restrictions) and Do Not Disturb when it holds back
calls from anyone (`callsHeldByDoNotDisturb` on `org.neopbx.app/permissions`, the ringer's rule).
The page reads them again when the app comes back from the system's settings.

"Send a test call to this phone" asks `POST /api/me/devices/{id}/push/test` for a wake in 10
seconds, so the person can close the app or lock the phone first. The phone rings with "NeoPBX test
call"; Answer and Decline only end it, and it is no missed call. The request and whether the wake
came are kept in the preferences (`push.test_call`), because the process that asked is often gone
when the wake comes. Back in the app the page says what happened: it rang; it is on its way; the
relay or the push service refused it (the pending item's `test_failed`); or it left the phone
system and never arrived. A refusal of the request itself (push off, no registration for calls,
once a minute) shows the server's sentence.

### A self-built app with push

The repository holds no keys. A build with push needs:

- Android: a Firebase project with an Android app for your application id. Put its
  `google-services.json` in `apps/mobile/android/app/` (git ignores it). The build then applies
  the Google services plugin and compiles in Firebase Messaging (`packages/telecom`,
  `TelecomFirebaseMessagingService`); without the file both stay out. The relay needs a service
  account of the same project with permission to send FCM messages.
- iOS: an App ID with Push Notifications, an APNs key (`.p8`) with its key id and team id for the
  relay, the `aps-environment` entitlement and your signing team, set in Xcode or an untracked
  xcconfig. `Info.plist` already has the `voip` and `audio` background modes.
- A relay that holds these keys ([push-relay.md](push-relay.md#run-your-own-relay)), and the phone
  system set to it (or the default relay for the official app).

### Testing push on a phone

Once the keys exist, with a build from above, signed in to a phone system that uses the relay:

1. Close the app (swipe it away), lock the phone, wait a minute and call it from a colleague. It
   rings with "NeoPBX call", then shows the caller. Answer on the lock screen: you talk in both
   directions.
2. Call again and let the colleague hang up while it rings: the call leaves the screen within a
   few seconds and shows as missed with the caller's name. Call again and answer on a desk phone:
   it leaves the screen, not as missed.
3. With the app closed, send the person a chat message from the web console: a notification
   shows it, with reply. Turn Messages off in Settings, Notifications: no notification. Turn
   hidden previews on: "New message" only.
4. Leave a voicemail: "New voicemail" shows.
5. Sign out of the phone system while the phone is online and call: the phone does not ring.
6. Android: put the phone in battery saver and leave it for an hour, then call. With "Optimised"
   battery use on a Samsung, also try "Unrestricted". Save diagnostics right after a failure.

### Testing push in CI

The job `mobile push (Android)` (`tool/ci_android_push.sh`) runs a seeded server with Asterisk
and the phone farm, and the harness (`packages/call_engine/tool/asterisk_test/push_steps.go`)
runs the relay with `pushfake`'s fake Firebase service on loopback; the server trusts its
certificate and allows its network. On the emulator, `integration_test/push_test.dart` signs in
and registers. The harness then kills the app's process, locks the phone and calls the person
from phone B: the wake must reach the fake service, the phone must ring out loud with the screen
on, show the caller's name from the server, be answered over the lock screen and carry two-way
audio. A minute after that first call, with the app it woke off the screen, a second call must ring
through a push again. Then a chat message must show its text in a notification of the closed app.
Last, the harness opens the app, sends it to the background and stops its process with `SIGSTOP`, as
Android's freezer does: once its socket has been silent, a call must reach the fake service as a wake
while the registration stays, and ring and connect after the harness lets the process run again.

Two links of the chain are faked: Firebase is the fake service (the real relay code signs in to
it and sends the data message), and the fake's delivery to the phone is the harness, which hands
the data message to the debug build's test entry (`DebugPushReceiver`, a broadcast only adb's
shell may send, in `android/app/src/debug/` only) after putting the app on the temporary power
allowlist as a high-priority message does. The emulator has no Play services. The same test
entry gives the app a push token in place of Firebase.

iOS is covered by the unit tests of the PushKit handler (`packages/telecom`) and the simulator
build; the simulator delivers no VoIP push.
