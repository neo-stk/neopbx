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
        generated/         the typed client from openapi.json (hook/build.dart), not in git
      events/              the live event socket with its reconnect
      net/                 websocket handshakes with the session (/ws/console-events, /ws/sip)
      phone_systems/       the phone systems on this phone, their sessions, ServerConnection
      platform/            interfaces to native code and their channel implementations
      storage/             SecretStore (keychain, keystore) and PreferencesStore
    design/                the design system "Quiet": tokens.g.dart, theme, icons, layout, widgets/
    features/<name>/       one folder per feature: screens, its providers, its repository interfaces
    l10n/                  arb/ (written by tool/l10n.dart), gen/ (by flutter gen-l10n), l10n.dart
  packages/                call_engine, telecom, car and sip_core (the native SIP engine, docs/sip-core.md)
  test/                    unit, widget and golden tests; test/support has the harness
  integration_test/        flows on an emulator or simulator against a real server
  hook/build.dart          writes the API client before every flutter test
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
when the person is in a call on another own device. `CallOverPages`
(`lib/features/calls/call_over_pages.dart`) sits above the app's navigator. When a call begins, is
answered or a second one rings while a page, sheet or dialog covers the shell, it pushes the call as
a page above all of them, and removes that page when the call ends. The pages below stay as they
are. Put aside, the call has its strip above them on phones and tablets.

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

- **The API client** is generated and not in git: `lib/core/api/generated/neopbx_api.g.dart`,
  made from `neopbx-server/openapi/openapi.json`, one class per schema and one method per
  operation on `NeoPbxApi`, which answers the `data` of the envelope. Two pull requests that
  change the API never conflict in it. Never edit it; a route the description lacks is a gap in
  the description.
  - `flutter test` writes it itself: Flutter runs the build hook `hook/build.dart` before it
    compiles the tests, and the hook writes the client when `openapi.json`, the file or the
    generator changed (Flutter then says "File modified during build" once; that is harmless).
  - `flutter run`, `build` and `drive` compile the app while the hooks run, so after a fresh
    clone or a change of `openapi.json` run `dart run tool/gen_api.dart` first. Without it a
    first run can stop with "Error when reading 'lib/core/api/generated/neopbx_api.g.dart'";
    the hook has written the file by then, so the next run works. `flutter analyze` and editors
    run no hook and need the same line.
  - In CI the `mobile` and `mobile-ios` jobs and every script under `tool/ci_*.sh` run the
    generator before they analyze or build. A merge to main that touches the app or
    `openapi.json` builds the app for iOS and macOS, so an app that uses what another pull
    request took out of the API fails there.
  - An app can be newer than its server. `tool/older_servers.json` lists the required members of
    answers that a released server does not send, each with what the app reads instead; `null` makes
    the member nullable in the app. The generator applies it, and nothing else in the app has to know.
    After a new required member in an answer the app reads, `dart run tool/older_servers.dart`
    compares `openapi.json` with the one of the last release (no pre-release) and adds what is
    missing: look at the values it writes. CI runs it with `--check` and fails while one is missing.
    Entries stay as long as servers of that release are in use.
  - Servers refuse members they do not know, so the app sends a new member only when the person used
    it.
- **HTTP and app sessions** (`AppApiCaller`, `AppSessionManager`) authenticate with the install's
  non-exportable P-256 key (`InstallKeyStore`, channel `org.neopbx.app/install_key`) and rotating
  DPoP tokens (`Authorization: DPoP <access>` plus a fresh `DPoP` proof per request), without
  cookies, CSRF tokens or an `Origin` header (`docs/app-sign-in.md`). Refreshes are serialised per
  phone system inside an isolate and across isolates (`FileSessionRefreshLock`), the new pair is
  stored before it is used, a lost network answer sends the previous refresh token again once its
  proof is stale, then with backoff (see notes of spent tokens below), and clock skew is calibrated from
  the server's `Date` header. A refresh refused with `401` (`token_invalid`, `refresh_reused`,
  `session_not_kept`) or `400 app_update_required` signs only that phone system out with one
  sentence for its code and deletes its tokens and install key; `403
  address_not_allowed`, `429` rate limits and `5xx` server errors keep the key and tokens intact
  and show one sentence explaining why the phone system cannot be reached from here. When app
  lock is enabled, `AppLockGuard` gates refresh token use after the chosen timeout with biometrics
  or the device passcode without wiping stored tokens if unlocking is cancelled. `HttpApiCaller`
  remains only for legacy unit tests; live phone system connections always use DPoP app sessions.
  Errors are `ApiException`: `refused` with the envelope's `code` and the server's sentence (in
  the person's language), `network`, `certificate`, `badAnswer` or `plainHttp`.
- **Certificates**: only what the platform trusts, for requests and WebSockets alike. There is no
  switch to accept another certificate. `ApiException.certificate` says why one was refused
  (expired or not valid yet, another server's, an unknown authority), the sign-in page and the
  notice of an unreachable phone system show it. Plain `http` works only in a debug build made with
  `--dart-define=NEOPBX_ALLOW_HTTP=true`, for the test stack on an emulator
  (`http://127.0.0.1:<port>` over `adb reverse`, because the server's secure-origin check accepts
  loopback addresses and rejects `10.0.2.2`); the debug manifest allows cleartext to localhost and
  `127.0.0.1` (plus `10.0.2.2` for local development) only.
  An organisation's own authority counts where the administrator put it into the system's store on
  Windows, macOS, Linux and iOS. On Android an administrator enters it for the app, in
  [the device management](#your-own-certificate-authority-on-android).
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

## Your own certificate authority on Android

A NeoPBX server may have a certificate of your organisation's own authority. The Android app trusts that
authority when an administrator enters it for the app in the device management, as the app's **managed
configuration**. This works on devices and work profiles that a device management runs, and nowhere else.

| Key | Type | Value |
|---|---|---|
| `certificate_authorities` | string | The authority's certificate in PEM (`-----BEGIN CERTIFICATE-----` to `-----END CERTIFICATE-----`), up to 20 one after the other |
| `app_updates` | bool | `false` stops [the APK from GitHub](#updates-of-the-apk-from-github) from looking for updates |

Line breaks may be missing or written as `\n`, as a form with one line makes them.

In Microsoft Intune: **Apps**, **Configuration**, **Create**, **Managed devices**. Choose **Android Enterprise &
AOSP** as the platform and NeoPBX under **Targeted app**. On the page **Settings**, set **Configuration settings
format** to **Use configuration designer**, select **Add**, choose **Certificate authorities (PEM)** and paste the
certificate as the **Configuration value**. Then assign the policy to your users or devices
([Microsoft's guide](https://learn.microsoft.com/en-us/intune/app-management/configuration/configure-managed-android)).
The configuration designer is for Managed Google Play apps. An APK uploaded as a line-of-business app takes an app
configuration only on fully managed and dedicated devices, not in a work profile.

- The app reads it when it starts and whenever the management changes it. New connections follow at once, nobody
  signs in again. One that is taken away counts no more from the next connection on; connections that are open
  stay until they end.
- It counts in addition to the authorities Android knows, for HTTPS, the live events and the calls' WebSocket to the
  NeoPBX server, and for no other address. The server's name and the dates are checked as always.
- What is not the certificate of an authority is ignored. **Save diagnostics** in the settings says for each
  certificate whether it is trusted, or why not.
- An authority in Android's own store does not count, also when the device management put it there: an app
  cannot find out whether the management or a person added it.
- Emergency calls go to the phone's own dialer and do not depend on any of this.

`ManagedAuthorities.kt` reads the configuration (`res/xml/app_restrictions.xml` describes it),
`lib/core/platform/managed_authorities.dart` holds what counts, and `secureHttpClient` asks it at every connection.
`test_driver/managed_authorities_test.dart` runs it on an emulator with a device owner.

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
   No phone system is stored before that; afterwards the app refreshes to the full session and
   stores the phone system as in step 7. Until then the setup session, its install key id and
   whose account it is wait in the secret store (`invitation_setup.unfinished`): when the app is
   closed or the person leaves, the next sign-in screen, or a scan of the same code, goes on at
   the choice of the sign-in, and a setup whose session ended is removed with its install key.
   When the server allows neither in the app (it requires a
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
  and voicemail boxes via `GET /api/voicemail/my-boxes`, the queues, ring groups, menus, call flows and
  fax boxes via `GET /api/extensions/{id}/forwarding/targets`, and manages exceptions via
  `GET`/`POST /api/extensions/{id}/forwarding/exceptions` and
  `PATCH`/`DELETE /api/extensions/{id}/forwarding/exceptions/{exception_id}`. Server validation
  messages are shown at the field that failed. An exception offers what the console's does
  ([forwarding.md](forwarding.md), #2681): the department's office hours instead of days and times, days
  and times without the holidays, and ringing here again. The office hours show only where the
  department has some, or where the exception follows them already. The same goes for the status by
  office hours. A place the person cannot see stays as it is when they save.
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
- **Opening files.** A computer opens the documents and pictures the team chat takes; any other file
  can only be saved. A phone hands every file but programs, scripts, configuration profiles and web
  pages to its viewer (`isSafeToOpenAttachment`). The name on disk has at most 120 characters and
  keeps its ending, and a file is opened only when that ending is the one of the name in the chat.
- **Notifications and push handoff.** The push workstream calls `ChatNotificationHandler`
  (`chatNotificationHandlerProvider`): `handleIncomingWake(systemId:, conversationId:, messageId:)`
  fetches the conversation and newest messages from that phone system, updates its cache and shows
  a local notification with inline reply unless the person is already looking at that conversation
  in the foreground. A locked phone asks for its unlock before a reply. When the app is
  backgrounded while still connected to `/ws/console-events`,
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
  inline-reply actions. On Android a reply or a read mark is kept on the phone until the app has
  dealt with it (`keptActions`, `actionDone`), and starts the engine without a screen when the app
  is closed. Both live in `ios/Runner/AppDelegate.swift` and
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
  `NativeVoicemailPlayer` hands the downloaded WAV bytes to the app's own native player on the
  channel `org.neopbx.app/voicemail_audio` (Android `MediaPlayer` over a `MediaDataSource`, iOS
  `AVAudioPlayer(data:)`): no file on storage and no local HTTP server. Android zero-fills its copy
  on stop, when switching messages or phone systems, on sign-out and on dispose.
  `android/app/src/main/res/xml/network_security_config.xml` leaves cleartext off for every host.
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

## Fax

`lib/features/fax/` is fax in the app (docs/fax.md has the server's side). On a phone the Voicemail
tab holds both: a switch "Voicemail / Fax" at its top (`MessagesSwitch`, shown on the two lists)
and one count on the tab that adds new voicemails and unread faxes; the bar keeps its six tabs
(P67). On a tablet and in the desktop window Fax is an entry of its own next to Voicemail (the
tablet's list tabs, the strip's `StripSection.fax`). Fax is a branch of the router of its own,
`/fax`, with `/fax/new?to=&name=` (the sender) and `/fax/:id` (a fax); on a phone both lie over the
tabs (the root navigator), on a computer they stay in the column. An account without NeoPBX's API
(a plain SIP account, P81) has no fax: `faxRepositoryProvider` is null and every entry, switch,
action and setting is left out.

- **The list** (`FaxScreen`, `FaxController`): received and sent faxes of the boxes the person
  reads (`GET /api/faxes?mine=true`), newest first, unread marked, a search over the name, the
  subject, the box and three or more digits of the number in either form, and a box filter only
  for someone who reads more than one box. Wider than 720 px the opened fax sits beside the list.
- **Live**: `faxLiveChangesProvider` takes `fax.changed` from the live socket. A known fax takes
  the members the message carries (its stage, page, speed, tries); a new fax of one of the
  person's own boxes, and one read or unread elsewhere, is read whole (the socket also brings faxes
  that `fax.view` and `fax.edit` reach, which the list leaves out); `resync` loads the list again
  and reads each fax the person follows in the sending line. The unread count reloads after
  every message that is no page.
- **Progress** (`fax_progress.dart`): one line drawn from the stage model alone, in the web
  caller's words: "Waiting to be sent", "Dialling", "Connected", "Sending page 3 of 7, 14,4
  kbit/s" (a received fax knows only its page), "Busy, trying again at 14:05 (2 of 3)", "Not
  sent." with the reason of `fax.error.<code>` (the refusals of a number in the API's words), and
  a thin meter under a fax whose pages move. A server without the stage model gets one from the
  status. `FaxSendingStrip` keeps a fax the person sent in sight above every other page of the
  phone until it ends.
- **Movement** (`fax_pace.dart`): between two messages the line moves on by itself from the numbers of the
  server ([fax.md](fax.md#movement-within-a-page)), and says about how long a sent fax still takes in
  place of its speed. The strip above the pages (`FaxSendingStrip`) also follows a fax of the person's own
  box that ran before the app started; in the desktop window it stands above every section but Fax, with
  a line under the strip's Fax entry and a row in the tray's menu that opens the fax. On Android a
  notification with the system's progress bar shows it while the app is in the background
  (`faxProgressNotifierProvider`); it names the recipient only on an unlocked phone and goes by itself when
  the system stopped the app. iOS shows such progress only as a Live Activity, which needs a widget
  extension the app does not have; there the notification at the end is the only one.
- **The reader** (`FaxReader`): one page at a time from `GET /api/faxes/{id}/pages/{n}?width=`
  at the server's next width step, swipe and pinch on a phone; where there is room a strip of
  pages beside it and the arrow keys. Opening a received fax marks it read. Answer by fax, Call,
  Share PDF, and under More: Download as PDF, Forward by mail, Mark unread, Delete. Forward by mail
  follows the server's setting from `GET /api/fax/limits` (`forward`): left out when it is `off`;
  with `domains` the sheet names `forward_domains` under the address; a refused address shows the
  server's words. Limits the app names in its own words (pages, size) come from that answer only;
  until it is there, a refusal shows the server's words. Stop on a fax
  that runs, Send again on one that failed or was stopped. Share PDF opens the phone's share sheet
  (the chat channel's `shareFile`: `ACTION_SEND` on Android, the activity sheet on iOS), not a
  viewer. Share PDF and Download write the PDF to
  the app's cache (`fax/` in the chat's cache folder, which no backup takes); only the latest stays,
  and signing out of any phone system removes it. Pages and scans stay in memory.
- **The sender** (`FaxSenderScreen`): a number, or a phonebook contact with a fax number found by
  name; the box when the person may send from more than one; PDFs and pictures from the files
  (`FaxFilePlatform`: the chat's pickers on a phone, the system's file dialog on a computer),
  photos, and scans, in an order the person changes; an optional cover page with a note. Every
  change asks `POST /api/faxes/preview`, which shows the pages as the recipient gets them and every
  refusal before anything is dialled, in words that say what to do. An emergency number is refused
  in the app and never handed to the phone's dialer. A person who may send from no box (no
  extension) is told so once.
- **Print to fax on a computer**: choose **NeoPBX Fax** in any program. The app comes to the
  front, also from the tray, with **New fax** open and the printout's pages in it
  (`faxSenderSeedProvider`). Type a number or choose a fax contact or recent recipient, choose
  **From** if you have several lines, and send. Closing the sender keeps the printout in **Fax**.
  Another printout waits until this one is sent or discarded. Calls, Settings and switching tabs leave
  a draft in the full sender in place. Printouts from while the app was
  closed or the person signed out wait in **Fax** with their count, time, **Open** and **Discard**.
  **Settings → Fax → Fax printer** shows the state and **Set up the printer** when the computer
  needs an administrator. On Linux and macOS the app never changes CUPS group membership.
  See [Print to fax](desktop-fax.md) for the channel and what stays on the computer.
- **The scan** (`fax_scan.dart`, `fax_image.dart`): behind `FaxScanner`. On iOS VisionKit's
  document camera (`org.neopbx.app/fax_scanner` in `AppDelegate.swift`) takes several pages and
  straightens them; elsewhere, and where VisionKit is not supported (the simulator), the phone's
  default camera app takes a photo (the chat's `takePhoto`, Android's `ACTION_IMAGE_CAPTURE`), the
  page's edges are found (the largest bright region on a darker ground), the person can move its
  corners, and the page is straightened (a homography). On Android the app asks for the camera
  permission first (`CameraGate.kt`), since the app declares it for the QR scan and Android then
  refuses the camera app without it; refused once or for good, the sender and the chat say that
  the camera is off for NeoPBX and offer **Open phone settings**. Every
  page then becomes black and white against its neighbourhood (an adaptive threshold), so shadows
  turn white and strokes stay black, and goes up as PNG. Android's own document scanner is part
  of Google Play services under Google's terms, which the app's licence rules leave out.
- **Calls**: a call that became a fax (`kind: fax` of `GET /api/me/calls`) carries `CallFax`: the
  call screen shows the fax mark, "Incoming fax, <box>" and the page, and no key but Hang up; the
  car screens show "Fax" and Hang up only. An answered call of two with someone from outside has
  "Take as fax", a round key like the others (`POST /api/calls/{id}/fax`). Recent marks fax calls
  with the fax icon and a missed call the server marks `missed_as_fax` with "Missed call, sounded
  like a fax machine".
- **Notifications**: a fax wake (below) shows "New fax", or that a fax the person sent went out or
  why it was not sent; a tap opens Fax. Settings, Notifications, Faxes turns them off. An Android
  phone without push shows the same ([Without push](#without-push)). So does a
  computer (Messages as notifications, below).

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
  puts a code into the field instead of calling it. A text with several phone numbers shows them all
  to pick from (at most six), a fax named as one, and none is called by itself: the one picked goes
  into the field, and in the desktop app's field a click calls it. Several counts only what is clearly
  a number each: it starts with + or 0, stands behind a word such as Tel or Fax, or is written in
  groups of nine digits and more; an emergency number is never among them. Right before a number only the
  phone system's own emergency numbers are kept apart ("911 (212) 555-0142" in the US), since those of other
  countries begin ordinary numbers. The web caller has the same rules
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
  or split view on wide tablet panes) offers Call (`callStarterProvider`), Chat (`/chat`),
  formatted numbers and the favourite switch. When the person is an agent of one or more queues, My queues (`GET /api/me/queues`,
  `PATCH /api/me/queues/{id}`, `GET`/`PATCH /api/me/agent`) shows waiting counts, per-queue login,
  log in/out of all and taking or ending a break.
- **Native channels**: `org.neopbx.app/contacts` (`lib/core/platform/device_contacts.dart`,
  `DeviceContacts.kt`, `AppDelegate.swift`) checks permission, reads on-device contacts (only
  `READ_CONTACTS` on Android) and opens the phone's own add-contact sheet pre-filled with name and
  number (`ContactsContract.Intents.Insert.ACTION` on Android without `WRITE_CONTACTS`,
  `CNContactViewController(forNewContact:)` on iOS) instead of writing contacts silently.
  `org.neopbx.app/recording_audio` (`lib/core/platform/recording_audio.dart`, `RecordingAudio.kt`,
  `AppDelegate.swift`) plays recording WAV bytes with seeking and earpiece or speaker routing.
- **Recordings** (`lib/features/recordings/`, `/recent/recordings`, #417): the person's own call
  recordings, and those of the departments `recording.view` reaches (`GET /api/recordings`), by day.
  Recent shows the way there once there is one. A tap opens the player; **Delete** shows only where
  the account holds `recording.delete` in the recording's department, and a recording leaves the list
  only after the server deleted it: its refusal shows under the recording. List and audio stay in
  memory; the audio is dropped when it stops, the page closes or the sign-in ends. A call that rings
  pauses it.
- **Playing on a computer** (`lib/features/desktop/desktop_audio_channel.dart`): recordings and
  voicemail use the same two channels as on a phone, answered in Dart. The samples go from memory to
  `paplay`, `pw-cat` or `aplay` through its standard input on Linux, to `waveOut` on Windows
  (`desktop_sound.cpp`) and to `AVAudioPlayer` on macOS (`DesktopSoundPlugin`), never into a file,
  and beside a ring. Another speed also changes the pitch there.

## Real calls

`lib/features/calls/` connects the call screens, dial pad, settings and voicemail audio to
`packages/call_engine` (SIP over WebSocket and WebRTC) and `packages/telecom` (iOS CallKit /
PushKit and Android self-managed `ConnectionService`).

- **Registration across phone systems**: `MobileCallService` (`call_service.dart`, exposed by
  `mobileCallServiceProvider`) keeps one `CallEngine` running for every signed-in phone system.
  Each system obtains short-lived SIP credentials for its app-session-linked calling device from
  `POST /api/app/sip-credentials` (`client_kind` `"mobile"`, `devices.kind` `"app"`) and ICE servers
  from `GET /api/media/ice-servers`, both at once and the ICE servers for two seconds at most (they count
  when they come later; a call dialled or answered before their first answer waits for it, two seconds
  at most, and rings meanwhile), then registers over `/ws/sip` authenticated with a fresh DPoP
  proof per upgrade through `ServerConnection.openSipSocket`. Outgoing calls use the active system;
  incoming calls ring on every signed-in system, signing out or removing a system unregisters and
  ends its calls, and `/ws/sip` close codes `4401` (checked against `POST /api/app/refresh` so IP
  allow-list blocks keep stored tokens and the install key intact), `4403` (device disabled) and
  `4404` (device removed, clearing cached credentials) stop reconnect loops at once.
- **A phone that is not registered**: `PhoneWatch` (`phone_watch.dart`) knows every signed-in phone
  system whose phone should be registered here and is not. After 15 seconds `PhoneProblemRow` says
  so with the reason on every page, on a computer under the search field and on a phone under the top
  bar, with Try again. The app also tries by itself: the engine after a lost connection, and the
  service after 5 seconds, then slower up to once a minute, when the stored sign-in could not be read
  or the server refused the device. A device somebody removed (`4404`) and one whose password Asterisk
  refused come back only with Try again or a restart: each try with a refused password counts towards
  the automatic block of the address, which an office shares. One another copy of the app took over
  (`4000`) also tries once whenever the app comes to the front or the network changes, but never by
  the clock: two copies would take it from each other. A person without an extension has no phone to
  miss: the dial pad's status says that they have no extension.
- **The connection after a sign-in**: `connectionProvider` changes in the same step as the phone
  systems, so whoever asks right after a sign-in gets the new session's connection and never the one
  of before.
  The server keeps only a device's newest socket and closes the older one with `4000`, which
  also ends reconnecting, so a system never has two SIP sockets open or opening: a reconnect
  asked for during a handshake (the app coming to the front, a network change) waits for it and
  then opens the next one. During the first handshake after a start only a network change does
  that; the app coming to the front or a wake keeps that handshake. A handshake still open 3
  seconds after such a request is taken as stuck on a network that went away, and the next socket
  opens without it. When such a left handshake still opens later, the server keeps it and
  closes the newer socket with `4000`; the app closes the late one and connects again. Each left
  handshake excuses one `4000`, from the time it is left until 5 seconds after it opened or
  failed. A handshake that got no answer in 15 seconds is closed with its connection and excuses one
  for 2 minutes: a line that stood still hands it to the server once it moves again. The app takes
  at most three `4000` that way within 2 minutes, 1, 2 and 4 seconds apart.
  Any other `4000` stays final, so two apps that hold the same device do not take it from
  each other without end.
- **Emergency numbers**: `EmergencyNumbers` (`emergency_numbers.dart`) matches universal (`110`,
  `112`, `911`), country-specific and the phone system's (`GET /api/emergency/numbers`) emergency numbers
  across plain digits, spaces, international prefixes (`+49 112`, `0049 112`), outside-line `0`
  (`0112`), service prefixes (`#31#`, France's `3651`), `tel:`/`sip:` URIs and post-dial pause
  suffixes. Every outgoing call, transfer, add-person and system/car outgoing call passes through
  this check first. An emergency number of the country the phone is in, or 110, 112 or 911, opens
  the phone's own dialer over `org.neopbx.app/phone` and shows an explanatory sheet without sending
  a SIP `INVITE` or `REFER`. The dialer gets the bare number, whatever was dialled around it
  (`#31#112##` and `112,5` reach it as `112`). Whether the device has a dialer is asked first, by
  what the system says it can do: voice capable with a default dialer on Android (the intent goes
  to that dialer only), able to open a `tel:` link on iOS. A device that has none (a data-only
  tablet, an iPad without a linked iPhone) places the call through the phone system as the bare
  number, with the microphone optional, listed with the phone's call system as a SIP call, and a
  note says so. Android's call system gets it as `112@<the server>` for the whole call, because Android
  refuses the number alone from any app but the dialer. When it refuses the call all the same, the call
  goes on as one the call system does not carry: sound, notification with its hang-up and running in
  the background stay, and only the person or the server ends it (`goesOnWhenRefused`, #3162), also when
  a car, a watch or the phone's call list started it. The same holds for a number only the server knows as
  an emergency number, such as `9112` with an outside line: `GET /api/me/calls`, which the app reads at every
  event of a call, once more as it rings, and up to three more times in the first 40 seconds while nobody
  answers and the server's call is not known, says `emergency` for the call with the Call-ID of the app's
  INVITE (`sip_call_id`). The call goes out before and never waits for it; without that answer it is an
  ordinary call, which Android ends when nobody answers for two minutes (#3167). An emergency call goes out on any signed-in phone system that is
  registered, the one on screen first, and waits up to 20 seconds for one to register; when none can, the
  note says "The emergency call did not go out. Use another phone." During that wait the call screen shows
  the number, "Waiting for the connection" with the seconds left, and that the call has not gone out yet
  (#3219). Hang up there ends the wait, and nothing goes out afterwards. When the phone's call system ends
  it, as for a cellular call taken instead, from the car or on the watch, the note says that it did not go
  out. During another call the wait is a line on that call's screen, and Hang up is that call's. A call that went out
  and that the server has not answered at all (`100 Trying`) after 5 seconds, as on a computer that has not
  noticed that its network is gone, gets the note "The emergency call may not have gone out", until the
  server answers.
  Once the dialer was offered the number the app places nothing more, also when the dialer says no:
  on iOS that may be the person cancelling "Call 112?" (P158c, P158d). A transfer or an added
  person moves the phone system's own call, so its target always goes to the phone system, an
  emergency number as the bare number, never to the phone's dialer. Another country's emergency number goes through the phone system, which
  routes it by its own number plan, because the phone's network would read the short code as one of
  its own: a German phone on a French server that dials 115 or `+33 17` places the call through the
  server, which sends it to France's emergency service, where the German network would have taken
  115 for its public-service line. The other way round, a French phone on a German server that dials
  17 hands it to its dialer as France's police, so an extension 17 cannot be reached from the app
  while the phone is on a French network.
  A number that is only a **help line** where the phone is (`EmergencyNumbers.helpLines`, the numbers the
  server's plans mark as help lines on a country's emergency list: counselling, children, medical
  advice) gives way to an extension with the same digits: a phone in Austria that dials 142 calls the
  German server's extension 142 (#2692). The app asks the server first (`POST /api/emergency/check`, its
  `extension`). In every doubt the emergency number wins and the phone's dialer gets it: no answer within
  2 seconds, a server from before that answer, the number on any signed-in phone system's list, anything
  dialled besides the digits (`142#`, `0142`, `+43 142`), and 110, 112 and 911 in every country. A number
  that calls the police, the fire brigade, an ambulance or a rescue service in any country the app knows never
  gives way, such as Belgium's 104 or France's 119, because a phone can be wrong about the country it is in.
  The phone's call system gets such a call as `142@<the server>`: where Android counts 142 as an emergency
  number it refuses the digits from any app but the dialer, as a SIP call too. When it refuses the call all the
  same, the call goes on as an emergency call does.
- **System call integration and audio**: incoming and outgoing calls report to CallKit on iOS and
  the self-managed `ConnectionService` on Android without placing SIP usernames, tokens or
  passwords in handles or logs. On iOS, CallKit owns `AVAudioSession` activation and bridges
  `didActivate`/`didDeactivate` to WebRTC's `RTCAudioSession`; ringback tones play without
  activating `AVAudioSession` on their own. A route the person chooses on iOS is the one of the call
  they hear: a new call starts on the earpiece or the headset, also beside a held call on the
  speaker, and the held one gets its route back when they return to it. On Android, Telecom owns the audio mode, audio focus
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

Signed in, it also fills the lists beside the strip: calls, contacts, voicemail boxes and their
messages, the person's queues and departments, from the goldens of the person's role, several of
one list joined into a page, each `<id>` a new id and each named id (`{ownerbox}`) the same every
time (`test/tool/fake_server_lists_test.dart`). The chat and the team come from
`tool/src/fake_chat.dart`.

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
neo-stk/branding (`neopbx/android/`, written by `neopbx/make_logo.py`). Android draws a
notification's small icon from its alpha only, so it is the one-colour mark
(`res/drawable/ic_stat_neopbx.xml`); the accent is the call button's lime from the tokens
(`res/values*/colors.xml`). `packages/telecom` uses them for the call notifications through
`TelecomRuntime.notificationSmallIcon` and `notificationAccentColor`, which `NeoPbxApplication`
sets. `test/app_icon_test.dart` fails when a notification uses another small icon.

A call from a colleague with a profile picture shows that picture in the call notification on
Android, ringing and answered (#1101). The app looks up the 96 px copy by the calling extension
on the phone system the call came from, after the call rings, so the ring never waits for it.
CallKit on iOS takes no picture for a call, and the app writes no colleagues into the phone's
address book: those contacts are the person's own, and other apps read them.

The desktop app's icon on Windows is the mark alone on a transparent ground, with no tile behind
it: `desktop-icon.ico` (16 to 256 px) from neo-stk/branding (`neopbx/png/`, made by
`tools/make_png.mjs` and `tools/make_icons.py`), unchanged, as
`windows/runner/resources/app_icon.ico`. The receiver is cut out, so it takes the colour of the
taskbar behind it. macOS 26 draws its own light tile behind such an icon in the Dock, so the Mac
keeps the mark on the dark tile. The tray keeps the one-colour mark.
`test/desktop_icon_test.dart` fails when the Windows icon has a tile again.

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

There are no Apple or Google accounts for NeoPBX yet (decision P60). The app builds and
runs without any: debug builds, an unsigned release APK, and the iOS simulator. The APK of our releases is signed
in the release workflow ([updates.md](updates.md#the-android-app)). For a build of your own, keys come from
files that are never in the repository: `android/key.properties` for the release signing, and the
iOS team is set in Xcode by whoever has the account. No `google-services.json`, provisioning
profile or team id goes into the repository.

## The APK from GitHub

Each release has an APK, as a preview ([updates.md](updates.md#the-android-app)). It is the same app as a store's
build, with two more parts in `android/app/src/direct`: it updates itself, and it [stays connected without
push](#without-push). They and their permissions are compiled in only with the Gradle property `neopbxDirect`;
`NEOPBX_DIRECT` tells the Dart side. `tool/android_release_build.sh` sets both, and
`tool/check_android_direct.sh` checks in CI that a store's build has neither.

A store refuses apps that install packages (`REQUEST_INSTALL_PACKAGES`), so a build for a store must not have it.

### Updates of the APK from GitHub

The app looks about every six hours, and when somebody opens it after a longer time. It checks a release the way the
desktop app does (`DesktopUpdater` with `UpdateProduct.android`): the list's signature against the release key, the
product, the version, the release channel, the hosts, and the APK's size and SHA-256. It downloads over Wi-Fi alone
until the person allows any connection. Then one line above the app's pages says that the version is ready.

Nothing installs without a tap on **Update**, and nothing while a call is up or rings, a fax is on its way, or a
hang-up has not reached its server. `AppUpdates.kt` then checks the file once more: the package name, that its only
certificate is ours, and a higher version code. It copies the APK into an installer session, compares the SHA-256 of
what it copied, asks again whether a call is up, and commits.

Before the first update the person allows NeoPBX to install apps, on a page of Android's; the app says so first and
goes on when they come back. From Android 12 on nothing more is asked. Android 9 to 11 ask at every update, and a
call that begins while the question is open takes the update back. Android ends the app, and the new one registers
again without being opened, after 10 to 20 seconds in our tests.

The app does not update itself

- when a store or a device management installed it: they update it;
- when the administrator set `app_updates` to `false` in the [managed configuration](#your-own-certificate-authority-on-android);
- when somebody else built and signed it.

Settings says which of these it is. When Android refuses an update because Google does not know the developer
([updates.md](updates.md#googles-developer-verification)), the app says that too.

## Building and testing

```sh
cd apps/mobile
flutter pub get
dart run tool/gen_api.dart            # the API client; flutter test writes it itself, run and build need it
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
- What a computer does not have is not offered there (#1194): no push, so no first-run step and
  no Settings page for calls while the app is closed (the app in the tray takes them); no address
  book the app reads or writes, so Contacts is the phonebook alone and a call in Recent has no
  "Add to contacts". Contacts, like Team, is searched with the column's own field, which filters
  the list in place; Enter calls the first contact shown.
- The dial pad on a computer has no line "Type a name or number" of its own: the column's field
  above it says that. A number typed on the pad is drawn smaller to fit rather than cut, and the
  status and the extension above the pad go on two lines where both do not fit on one.
- **One app per session, and links.** A second start hands its command line to the running app
  and ends: on Windows over `WM_COPYDATA` to the window, guarded by the mutex
  `Local\org.neopbx.app` (`windows/runner/single_instance.cpp`); on Linux through GApplication's
  uniqueness on the session bus (`linux/runner/my_application.cc`, `main.cc`). On both a start that
  finds the running app closing waits for its end, up to 30 seconds, and then opens the app with its
  own link; not while an update installs, which starts the app itself. On macOS LaunchServices runs
  one app (`LSMultipleInstancesProhibited`) and sends links as Apple events; an app that gets a start or
  a link while it closes starts itself again with it once it has ended (`AppDelegate.swift`). The channel
  `org.neopbx.app/desktop_links` gives Dart the start's links and each later one
  (`DesktopLinks`), and `classifyDesktopLink` (`lib/features/desktop/`) tells them apart:
  - `neopbx://enrol` and `neopbx://invite` go to the sign-in, as on a phone;
  - `org.neopbx.app:/sign-in#...` finishes an identity provider's sign-in: on a computer the
    provider's page opens in the default browser (`DesktopBrowserSignIn`, only `https` or this
    computer's `http`), and the server sends the browser back to that link;
  - `tel:`, `callto:` and `sip:` open a sheet with the number, Call and Put in dial pad: a link
    comes from any page, so it never calls without a click. One link is asked at a time: a link
    that arrives while the sheet is open is dropped, so no other number slides in under the click.
    A link to an emergency number (the phone system's list, `GET /api/emergency/numbers`, and the
    country's numbers) says so on the sheet, and no button has the focus, so Enter alone places
    no call (#1184).
- **Start and links in Settings** ("Start and phone links", on a computer only): start at sign-in
  (the `Run` key on Windows, a launch agent on macOS, an XDG autostart entry on Linux, each with
  `--hidden`, which starts the window minimised; on Windows the app reads the whole `Run` key, so a
  key it can't read leaves the state unknown, not off) and "Open phone links with NeoPBX"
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
  opens, the next start has only the spent token and sends it: the server answers it again while the
  renewed pair was never used, and ends the session when it was (after one renewal already); then
  the person signs in again, told that the device couldn't store the sign-in.
- **Writes and deletes of a sign-in** (`PhoneSystemsRepository`, #1191): each phone system has one
  queue of keyring writes and deletes, run in the order they came, so a write that waits for the
  unlock prompt can't land after the sign-out, and a sign-out's delete can't land after the next
  sign-in. Every call to the keyring has a deadline (3 minutes in the queue; on Linux 20 seconds for
  each D-Bus call, the person's answer to a prompt aside); one past it counts as refused and the
  queue goes on. Each phone system knows the session it is signed in with here: a sign-in sets it, a
  sign-out ends it. A sign-out marks the session ended in the preferences
  (`phone_systems.pending_deletes`) before anything is deleted, and from then on no read hands its
  pair out again, also after a new start, whether or not the keyring still holds it; the mark goes
  only after a new sign-in's pair was written or the delete went through; a delete that waits
  because a new sign-in's pair is on its way to the keyring keeps it and is tried again. Then the
  system is saved signed out in the list, the server is told (at most 10 seconds), and the pair, the
  install key and the system's data are deleted. A renewed pair of a session that ended is not
  stored. A sign-out, a refused refresh, a removal, ending this device's session in Sessions and
  devices or Sign out everywhere captures its phone system and session when it starts and acts only
  on them: a newer sign-in to the same system keeps its tokens, install key and data, and a switch
  to another system leaves that one alone. A new sign-in's pair goes to the keyring first and
  becomes the system's session in one step with the list, its install key included; until then an
  open connection keeps its pair and key, and a write the keyring refuses leaves everything as it
  was. A renewal the open connection makes meanwhile goes to readers but is not stored
  (`SessionPairHeld`): the connection keeps it and writes it again. The sign-in hands its install
  key to the phone systems before that write, so leaving it while the keyring asks deletes nothing.
  When the keyring refuses a delete (a dismissed unlock prompt), the system is signed out all the
  same, Settings says at the system that the saved sign-in could not be deleted yet, and the app
  tries again when the keyring is unlocked: after 30 seconds, doubling up to ten minutes, and at the
  next start, unless a new sign-in stored its own pair since. The system's other secrets (its
  calling device sign-in) are deleted the same way. An install key made for a sign-in the person
  left meanwhile is deleted once it exists.
- **Notes of spent tokens** (#1189): before a refresh token goes to the server, the app notes its
  SHA-256 (no secret) with the time of the last request with it (on the server's clock), how many
  requests went out with it, and whether the server answered with the pair after it. Each session has notes of its own: on a computer a file
  per session in `session-notes` in the app's folder (`FileSpentTokenNotes`, replaced as a whole; on
  Linux and macOS the folder is 700 and each file 600), on a phone a preference per session
  (`PreferencesSpentTokenNotes`). A note stays until the pair after its token is stored; a renewed
  pair of a session that ended here is not stored, and its notes go with the sign-out's cleanup,
  after a delete that went through, under the refresh lock. A new sign-in drops the notes of the
  sessions it replaces. Only a request that may have reached the server counts as sent: one that
  provably never left (no connection, the name not found, a refused connection or TLS handshake, a
  proof the key store would not sign, a refused keyring read) gives its note back. A token whose
  answer was lost (a timeout or a broken connection after the request went out, a non-JSON answer,
  a success without a pair), or whose sender ended before the answer, goes out again, never at once:
  only once the proof of its last request is stale (70 seconds after it; the server takes a proof
  for 60), so a late first request can't arrive after its retry, then after 2, 4 and 8 minutes and
  every 10 minutes from then on. The note keeps that count and time, so a restart doesn't start
  over; a refresh that has to wait fails like a lost connection. Ten lost answers in a row take
  about an hour. The server answers the token again with a fresh pair while the pair it got is
  unused (#1832, `docs/app-sign-in.md`). Meanwhile
  the person stays signed in, the app says nothing and shows no sign-in page. A gateway's answer is
  told by its status before its body (a proxy writes the body as it likes). A 504 (it had the server
  on the line) keeps the note: the next renewal sends the token again. A 502 or 503 (the server
  restarting behind its proxy, for an update) counts as not arrived: the note goes back. A renewed
  pair held in memory while a new sign-in's write waits at the keyring is not stored, so its notes
  stay. Only a `401` signs out, with one sentence per code: `refresh_reused` "An older copy of this
  sign-in was used, so it was ended for safety. Sign in again, and check Sessions for devices you
  don't know.", `token_invalid` "This phone system no longer knows this sign-in. Sign in again.",
  `session_not_kept` "The new sign-in couldn't be stored on this device. Unlock the device or its
  keyring, check its storage, then sign in again." A `refresh_reused` for a token whose note says
  the server had answered it (the keyring refused the pair, then it was lost) gets that last
  sentence too: the device lost the pair, nobody stole it. Notes it can't make sense of are put
  aside (`.damaged-<time>`) and the session starts with none; notes that can't be read or written
  sign nobody out: the renewal goes without them. Both go to the log
  (`session_notes`) and to the diagnostics, in words. The refresh keeps the per-system refresh lock
  until the new pair is stored, and the sign-out's cleanup takes the same lock, so neither reads a
  pair whose token is spent while its successor is on its way. A refresh while that write still
  waits goes on with the new pair in memory.
- **A sign-out the app finds by itself never ends a call** (#1189): a renewal that ends in "sign in
  again", a refused refresh or a revoked session, while a call is up on that phone system, leaves
  the system its call engine and connection, says "Your session ended. Sign in again after this
  call." for the call's own system (the call window and, under the call's time, the strip on a
  computer; the call screen on a phone), and signs out once the last call there has ended
  (`PhoneSystemsController.markSignedOut`, `MobileCallService.systemsInCall`). Sign out in Settings during a call waits the same way, and the person
  can take it back until then; ending this device's session in Sessions and devices and Sign out
  everywhere go at once ([#1834](https://github.com/neo-stk/neopbx/issues/1834)):
  - The sign-out that waits is noted in the preferences, so a restart during the call starts signed
    out. It is only for the session it was noted for: signing in again meanwhile takes it back.
  - The last call's end takes the system's phone away in the same step, so no call is answered or
    placed before the sign-out.
  - A call that never ends does not hold it for good. Once a minute the app looks at the calls that
    hold one back: a call counts no more when for 15 minutes no audio packet came, or it stayed
    ringing or connecting that long. For a call on hold and one whose packets the system does not
    count it is two hours. A call that is heard is never cut, and an emergency call never either.
- **An emergency call holds no sign-out back and outlives every one**
  ([#2598](https://github.com/neo-stk/neopbx/issues/2598)), also Sign out everywhere and the end of
  this device's session. The system is signed out at once: its lists and chats go, its other calls
  end, one that only rings here goes on ringing on the person's other devices, and nothing can be
  dialled on it. The emergency call stays on the screen with Mute and Hang up until somebody hangs up
  (`MobileCallService._endSlot`), and says that the person signs in again after it. A sign-in
  meanwhile gets its phone once that call is over. When the person signs out themselves, the session
  ends on the server only after the call, out of their sight: until then its phone can connect again,
  as from Wi-Fi to mobile data, and the hang-up arrives. A restart in between carries the sign-out
  out at the start. Signing in again takes it back. A sign-out that already waits for another call
  still waits for that one. While it is up, the app does not remove its phone system and says to hang
  up first. All of this holds as well for a call back of the emergency service that the person
  answered on the phone they called from ([#3183](https://github.com/neo-stk/neopbx/issues/3183)): the
  server says so with the person's live calls (`outlives_session` of `GET /api/me/calls`).
- **A sign-out reaches the server** also when the preferences refuse the note of it
  ([#2479](https://github.com/neo-stk/neopbx/issues/2479)): it is sent at once, and while the server
  does not answer it is sent again as long as the app runs. The note is for a restart in between.
- **Emergency numbers** go through the phone system on a computer, as in the web caller: a computer
  has no phone dialer and no mobile network that knows where it is
  (`MobileCallService.emergencyToPhoneDialer`, off on a computer, #1098). The phone system routes
  them by its emergency rules ([calling.md](calling.md#emergency-calls)). A phone keeps handing them
  to its own dialer. An emergency call is never refused because the microphone is off or not allowed
  (P84): it is placed with the microphone optional (`CallEngine.dial(microphoneOptional:)`), the
  control centre gets the number and can call back, and the call screen says the microphone is off
  with Turn on microphone, after which the call tries it again every 2 s for 2 minutes. A number
  the app's list does not know as one (an outside line's `9112`, a site's own number) is asked of
  the server (`POST /api/emergency/check`, at most 2 s) before the call would be refused for the
  microphone: when the server reads it as an emergency call for the person at this device, it goes
  out as the bare number, microphone optional; without its answer the call is refused as before
  (#1916). On a
  computer the same holds for every call whose microphone goes away during it (#1259): the engine
  watches the system's microphones and the sound the call captures (`MediaEngine.microphoneWatch`,
  the `media-source` statistics). When the one in use is unplugged and another is left, the call
  goes on with the system's own and says so in the call strip ("Microphone changed to" with its
  name); when none is left, or the captured time stands still for three samples (6 s), the call says the
  microphone is off and offers no Mute, and the engine opens it again when the devices change and
  every 2 s for 2 minutes, until the call is heard capturing sound again: a sample without a
  capture report changes nothing. A call also says so when its microphone delivers nothing from the
  start, counted from when the call is connected (#1507): one the system's privacy settings block,
  or a computer without one, still opens. Such a microphone stays on the call, so that a headset
  that starts late is heard from its first sound; it is opened again when the person presses Turn on
  microphone, and goes when the system says it is gone. A quiet or silent one is not meant: the
  captured time grows on Windows, macOS and Linux as long as the microphone runs, whatever is heard.
  Nothing is sampled while the call is muted, on hold or only receives (the other side holds it, or
  plays an announcement), and the count starts from zero when it sends again. A
  new microphone a call does not take leaves it with the one it had. A retry or a switch belongs to
  the calls it started for: one that finishes after the last call ended closes what it opened, so
  no microphone stays open between calls. None of this ends a call or puts it on hold, an
  emergency call included. Which
  numbers are emergency numbers: the phone system's (`GET /api/emergency/numbers`, which every
  signed-in person may read: the country, its numbers and every form the server takes them in) and
  the phone's country. The app reads the list when a phone system starts, again when the server
  says its country changed (`emergency.changed`) or the live socket comes back (`resync`), and keeps
  it in its preferences, so it holds while the server cannot be reached; on a German server 15, 17
  and 18 are then ordinary extensions. A list of more than 64 numbers, 5,000 forms or a form over
  40 characters counts as none and is not kept (`EmergencyNumbers.listFits`).
  Only as long as one of the person's phone systems has given no list yet, every emergency number
  of the countries a server can be in counts
  ([trunks-and-call-rules.md](trunks-and-call-rules.md#settings--calling)), on a computer and on a phone, in every form the server takes (`+43 133`, `00112`,
  `00049 112`, `3651 17`): an emergency call is never held back because the app was unsure (P90). The
  digits of a number that is only a help line in some of those countries do not count alone, so an
  office's extensions 102 to 108 are none because of Belgium's; they do on a phone in that country.
  `emergency_forms_test.dart` reads those forms from the server's list of them
  (`neopbx-server/numbering/testdata/emergency_forms.json`) and fails when the app misses one or a
  server's country is missing from the app. It also reads how the server reads dialled strings
  (`emergency_readings.json` beside it) and fails when the app reads one differently: `112#` and
  `112##` are 112, the number ends at a comma, colon, p, w, x or "ext" (`112p4` and `112 ext 5`
  are 112), and any number of codes that hide or show the number may come before it
  (`#31#*31#112` is 112). Where the app read more than the server before, it still does (P158c):
  `*67` before an emergency number on every phone (`*82` only in North America, since elsewhere it
  is the barge code), a plus anywhere but at the start or after a code (`112+`), a `?` after the
  number and one before it (`?112`), typographic dashes and spaces, full-width and heavy `#`, `*`
  and `+`, and a `tel:` link with a host. Letters next to the number (`112a`), a colon inside the
  digits (`11:5`), digits joined across p, w, x or ext (`11ext5`), a number in a link's host part
  (`tel:@112`) and `+39 0112` stay refused. A phone whose country is not known counts as outside
  North America for `*82`. A link of any length is
  read, and one with broken percent-encoding is refused. For an office that uses 15, 17 or
  18 (France's emergency numbers) or another country's emergency number as extensions, this means,
  until the app has the list: the call is placed, never refused; with the microphone off it goes
  out with the note on the call screen instead of being refused; a link to it says it may be an
  emergency number; before the app was ever allowed the microphone, it does not ask with its own
  question before the call. A phone does not hand such a number to its own dialer
  unless it is an emergency number of the country the phone is in (P95, `phoneCountry` in
  `lib/core/platform/phone_country.dart`), read anew at every call: on Android the mobile
  network's country, else the SIM's; then, and first on iPhone, which tells no carrier country, the
  country of the phone's time zone, which the phone sets from where it is unless the person fixed
  it by hand; then the region setting, for a zone of no country (UTC). A German iPhone in France
  hands 15 and 18 to its dialer; back home with the app still open it sends 15 to its phone system.
  A time zone fixed by hand keeps the country it names, wherever the phone is. The table of zones
  and countries (`time_zone_countries.dart`) is written by `dart run tool/gen_time_zones.dart` from
  the tz database's `zone.tab`, which gives each zone the one country it lies in (`zone1970.tab`
  joins countries in one zone, Germany and Denmark in Europe/Berlin), and the link lines of
  `tzdata.zi`, which give the older names phones still report (`Europe/Kiev`, `Asia/Calcutta`)
  their zone's country ([#1443](https://github.com/neo-stk/neopbx/issues/1443)). A tz database
  built without its older data links some of them to another country (`Iceland` to Abidjan): the
  tool refuses it. Names of no place (`CET`, `UTC`) stay out. The nightly run fails when its tz
  database has a zone the table lacks (`--check`).
- A window without the keyboard focus is on screen: on a computer `inactive` is not leaving the
  app (`appOnScreen`). There is no app switcher cover, App lock counts only from minimised or
  hidden, and chat stays in front while the window is visible.
- CallKit, the telecom framework, push and the car have no desktop part: the call service runs
  without them, and a computer stays registered while the app runs.
- Sound: the call engine plays and records the call itself. The app's own tones (ring-back, the
  ring tone of Settings, the test tone) are the phone app's (`CallToneGenerator`), played by the
  system's own player (`DesktopTonePlayer`: `PlaySound` in `windows/runner/desktop_sound.cpp`;
  `paplay`, `pw-play` or `aplay` on Linux; an AVPlayer in `DesktopSoundPlugin` of
  `macos/Runner/AppDelegate.swift`). The call's own audio is the call engine's.
- Ringing: a phone's call system rings (CallKit, the Android ringer); a computer has none, so the
  app rings itself while a call rings and no other call runs (`MobileCallService.ringsItself`).
  A call that rings during a call plays the call-waiting tone instead (425 Hz, twice 0.2 s, then
  5 s quiet, low under the call; `CallToneGenerator.callWaitingWav`), silent under do not disturb
  like the ringer (#1289). A phone's call system plays its own.
- **Ring on** (Settings, Calls; #1291, on macOS #1502): the output the ringer and the test tone
  play on, "Same as the computer" by default, so a loudspeaker can ring while the headset talks.
  Ring-back and the call-waiting tone belong to the call and play where it plays. The list is read
  again each time the picker opens, so an output plugged in since Settings opened is in it. A call
  that rings right after the start waits for the saved settings (at most a second), so it rings on
  the chosen output too.
  - Linux lists PulseAudio's sinks (`pactl -f json list sinks`, also PipeWire's) and passes the
    sink to `paplay --device` or `pw-play --target`. `aplay` can't name a sink: with an output
    chosen it rings on the default and the row says so. A player that fails on the chosen sink
    plays again on the default; one that fails there too is left out for the rest of that ring,
    and tried again at the next.
  - Windows keeps the output's endpoint ID, which stays the same when other devices come and go,
    and looks up its `waveOut` index each time it plays (`windows/runner/desktop_sound_outputs.cpp`,
    checked by `desktop_sound_test.exe` in the Windows smoke test). Two outputs with the same name
    are numbered in the picker. While a ring plays on the chosen output, the runner looks every
    second whether the output is still there and still takes the sound; when not, the ring goes
    on on the system's own output and the row says so (a check on real hardware: #1581). When
    the system's own output refuses it too, the log says so with the system's code
    (`ring_failed`).
  - An output that is gone, or that would not play, rings on the system's own output, never
    silently, and the row says "Not connected: rings on the computer's output".
  - One tone plays at a time, in this order: the ringer, the call-waiting tone, ring-back, then
    Settings' preview and test tone. A ring tone preview never stops a call's ringing, and ring-back
    waits while the call-waiting tone plays. On a computer the app plays the call-waiting tone
    itself (a phone's call system plays its own).
  - macOS lists the devices with output channels by name and UID (CoreAudio) and keeps the UID.
    It plays through an AVPlayer set to that device (`audioOutputDeviceUniqueID`), as `just_audio`
    plays: an AVAudioEngine or AVAudioPlayer opens the input side too on a device that has one (a
    headset), and macOS asks for the microphone. A ring never makes macOS ask for it (P160): while the
    app does not have the microphone permission (not asked, or denied), a ring on an output that also
    takes sound in plays on the computer's own output, and Settings says under Ring on that ringing on
    a headset needs the microphone permission, with the one action that gets it. With the permission
    the chosen output rings; an output without an input side rings either way. A ring's rounds lie back to back in what
    the player plays (an `AVMutableComposition`), so no round ends in a pause (#2702). The app only reads the
    permission at a ring, never asks. On the default output the ring is checked no more than
    `just_audio`'s was (coreaudiod checks a process's first sound, whichever player plays it; the
    macOS job counts both). An output that is not there rings on the default. While it
    rings the app looks every second whether the chosen output is still there and the ring still
    plays; when not, the ring goes on on the default and the row says so. When the player cannot
    play at all (an error, a build without the player), the same sound plays through `just_audio`
    on the default (`BackedSoundPlayer`), the log says so with the system's code
    (`ring_fallback`) and the row says it rings on the computer's output. Where the system lists
    no outputs the row is not shown. A preview whose sound is still being prepared when a call
    rings does not start. The macOS job plays all of this on two virtual outputs, measures it in
    recordings of both, and checks that no microphone request reached macOS while it rang
    (`tool/ci_desktop_sound_macos.sh`).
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
  makes. In front, the app's window shows the call and nothing else does. When another call rings in
  place of the first, the notification is replaced and names it, so Answer answers the call it
  names; a click on a notification the call outran does nothing. A call that began ringing with the window in
  front gets its notification (or the flash) once the window leaves the front, and it goes when the
  window is back (`appFrontChangesProvider`, #1290).
- **Messages as notifications** (`DesktopChatNotifier`,
  `lib/features/desktop/message_notifications.dart`, #3442): a chat message, a new voicemail, a
  received fax and the end of a fax the person sent, by the same rules as on a phone without push,
  while another program is in front or the app is in the tray. In front, the app shows them itself. One
  stands for each conversation, and it goes once the message was read, here or on another device. A
  click brings the window forward and opens the chat, Voicemail or Fax. On a locked computer, and with
  **Hide sender and message text** on, it says only "New message". The computer's own do not disturb holds
  them back or not, as for every program. While a call rings a message waits, the newest of each
  conversation: Windows shows it where the call's window has Answer and Decline.
  - Linux: the freedesktop service, with its activation token, so the window may come forward on
    Wayland. They end with the app. Whether the screen is locked it asks the login manager (GNOME, KDE)
    and the desktop's screen saver service. Lockers such as i3lock, swaylock and slock tell nobody, so
    with one of them only **Hide sender and message text** keeps the text off the screen.
  - macOS: the Notification Center (`CallNotificationsPlugin`, one delegate for calls and messages). It
    asks the person at the first message if the setup did not. Where macOS hides previews on the
    locked screen, "New message" stands there for those that came before.
  - Windows: toasts (`windows/runner/desktop_messages.cpp`). The app names itself under
    `HKCU\Software\Classes\AppUserModelId\org.neopbx.app`, which the uninstaller takes out again
    (`winfiles.DropEntries` for the MSI, `neopbx.nsi` for one person). A click opens a link of the app's
    own with this install's key (`messageLinkKeyProvider`), so it also works from the notification centre
    and after the app was closed.
  A conversation counts as read only while the person has it in front of them: not behind another
  program, not while it stays open behind another tab or section, and not on a locked computer. There it
  is read once the screen is unlocked and it still is in front.
- **The tray** (`trayProvider`, `lib/features/desktop/tray/`): the mono mark with a lamp (lime in a
  call, red and blinking while one rings) and the count of missed calls, unheard voicemail and
  unread chat. Its menu is concept C's: the state, "Call from" per phone system, Available, Away
  and Do not disturb, the last three people to call back, Show NeoPBX, Settings and Quit. A click
  on the icon shows the app (on macOS it opens the menu, as every menu bar item does). Windows:
  `Shell_NotifyIcon` (`windows/runner/desktop_tray.cpp`); macOS: an `NSStatusItem` drawn from its
  shape (`TrayPlugin`); Linux: a StatusNotifierItem with a dbusmenu menu over D-Bus
  (`LinuxSystemTray`), which KDE Plasma, Xfce, Cinnamon, MATE, LXQt, the wlroots bars and GNOME
  with the AppIndicator extension show. On Linux the mark is the dark one on a light panel and the
  light one on a dark panel: GNOME's top bar is dark, elsewhere the desktop's colour scheme (the
  settings portal) or a GTK theme named dark decides, light when nothing says (`linuxTrayTone`).
  Where docking can be done right, the menu also has "Dock to the screen edge", checked while
  docked. While the tray is there, the runner hands a close of
  the window to the app (`onClose` on `org.neopbx.app/desktop_window`; without an answer it hides
  the window): the first close asks once, "Keep running in the tray when you close the window",
  with Keep running and Quit, and the answer becomes the setting of that name (Settings, on by
  default, P87); after that the setting decides without asking. A start at sign-in goes straight to the tray. Where there is no tray (GNOME
  without the extension) the window closes and starts as usual, and the setting is not shown.
- **Quit during an emergency call**, also one dialled while the app closes: the app stays and shows
  the call, which the person hangs up first.
- **The end of the computer's session**: the app quits without its question. On Linux the session
  manager's SIGTERM (or a closed terminal's SIGHUP) ends it with code 0 after the log line
  `session_ending` with `source` `sigterm` or `sighup` (`lib/app/session_end.dart`);
  `tool/ci_desktop_session_end.sh` checks both in the Linux desktop job.
- **The badge** (`badgeProvider`, `lib/features/desktop/badge.dart`): the tray's count on the
  app's icon. Windows: an overlay icon on the taskbar button the app draws
  (`ITaskbarList3::SetOverlayIcon`); macOS: the dock icon's badge; Linux: the
  `com.canonical.Unity.LauncherEntry` signal, which KDE Plasma, Ubuntu's dock and Dash to Dock
  show.
- **Shortcuts outside the window** (`shortcutsProvider`, `lib/features/desktop/shortcuts/`): Show
  NeoPBX (Ctrl+Shift+Space, the column opens with the field ready), call the selected number
  (Ctrl+Shift+D: the selection on Linux, else the clipboard; it calls only the number that is meant:
  several show to pick from, and a text without a clear one, with one that may be two ("202 203"), or with an
  emergency number among other words goes into the field, at most 60 characters; an emergency number alone is
  always called),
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
    "fax_printer": true,
    "shortcuts": { "show": "Ctrl+Shift+Space", "call_selection": "", "answer": "Ctrl+Shift+A", "hang_up": "" },
    "call_page": { "url": "https://crm.example.com/search?number={number}", "when": "ringing" }
  }
  ```

  Every key is optional. `server` (https only) is set up on the first start without asking, as
  `--server=https://pbx.example.com` on the command line does; for the file's server the sign-in
  screen says "Your administrator set this server" with the host, while it checks the server and
  beside the password and the second factor, and Settings says it too. The same holds for the
  server the MSI keeps in `HKLM\SOFTWARE\NeoPBX` on Windows, which the file's server overrides (a
  server from the command line is not said to be the administrator's). The other keys are fixed: Settings shows them disabled, says the
  administrator set them, and start at sign-in follows the file at every start. `fax_printer`
  fixes the switch on or off; on still requires a signed-in system with a box to send from. An empty shortcut
  means none; keys the file gives one action leave the person's other action, and keys it gives
  two actions go to neither (both have none while the file holds). With the file gone, the person's own choices come back: start at
  sign-in as it was before the file (kept in `desktop.autostart_before_policy` until the system
  says it is back, tried again at the next start otherwise; an unknown earlier state is left as
  it is), phone links and shortcuts as set. With phone links off, a link the system still hands over is not taken, and
  on macOS the phone links this app has go to another program that takes them. What the app does
  not understand it leaves out and names by a code (`unknown_key:colour`, `shortcut_twice:answer`)
  in the diagnostics.

  The file is used only when it is an administrator's file that no standard user can change or
  replace (`readPolicyFile`). A file made by hand by an administrator, or by Intune or a group
  policy, with the access its folder gives by default, is used as it is. Windows: the file and
  each folder above it up to ProgramData belong to Administrators, SYSTEM, TrustedInstaller or a
  member of the local Administrators group; nobody else may change, delete, re-permission or take
  the file, nor delete, rename, re-permission or take a folder (adding files to the folder is
  fine); none is a junction or other reparse point. Linux and macOS: root owns the file and every
  folder above it, none lets group or others write or is a link, and an access list (Linux: any;
  macOS: one that lets an account other than root, wheel or admin write, append, delete or change
  it; a folder's add_file and add_subdirectory only add entries and are fine) is refused. The
  check, the read and taking the JSON apart run on an isolate of their own within 30 seconds,
  which is ended when the time is up, and a file over 64 KiB is not used. The window does not wait
  for them: the managed values apply when the check answers. On Windows the app's helper makes the
  check (`neopbx-fax-printer policy`, `neopbx-server/winfiles`), and only when a file is there.
  A file that is there and cannot be read, checked in time or understood never gives a managed
  computer more than its administrator allowed (`UnreadPolicy`): the policy read last applies, and
  without one the fax printer, the start at sign-in and updates of the app stay off. Settings says
  so with the reason, and the app looks again every minute. A file that was checked and is not an
  administrator's sets nothing and forbids nothing, since anybody can put one there.
  Such a file shows one line in Settings with the reason
  ("A policy file was found but is not used: its owner is not an administrator"), and the
  diagnostics carry its code (`file_owner`, `file_writable`, `file_link`, `file_too_large`,
  `not_json`, ...). For the owner on Windows: `icacls "%ProgramData%\NeoPBX" /setowner
  *S-1-5-32-544 /T`.
- **The page for incoming calls** (`callPageProvider`, `lib/features/desktop/call_page.dart`): a
  web address with `{number}` (Settings, or `call_page` in the policy file), such as a search in a
  customer system, opens in the default browser once per incoming call, when it rings or when it
  is answered, as set. Only https (http only to this computer), `{number}` once, and the page must
  stay on the address's own site whatever the number holds (#528).
- **Awake during calls** (`keepAwakeWhileCallingProvider`): while a call rings or runs the computer
  does not go to sleep: `SetThreadExecutionState` on Windows, an IOKit power assertion on macOS,
  systemd-logind's sleep and idle inhibitor on Linux.
- **Diagnostics** (`desktopDiagnosticsProvider`, `DesktopDiagnosticsExporter`): Settings, Save
  diagnostics, writes the redacted report where the person says in the system's save dialog, with
  a Desktop part: how the window sits, whether the tray took its icon, the shortcuts (set, held by
  another program, or not offered by the desktop), what the policy file sets and what in it the app
  did not understand, and whether the system's do not disturb is on.
- **A headset's buttons** (`headsetProvider`, `lib/features/desktop/headset/`, #1482): while a
  call rings or runs, the call button (play/pause) answers a ringing call and hangs up a running
  one, stop declines or hangs up, and the microphone button mutes and unmutes a running call. The
  rest of the time the buttons belong to the music player. Windows: `WM_APPCOMMAND` while the
  window is in front and the shell hook's `HSHELL_APPCOMMAND` while another program is and leaves
  them (`windows/runner/desktop_headset.cpp`); macOS: `MPRemoteCommandCenter`, the app "playing"
  only during the call (`HeadsetPlugin`); Linux: a media player on the session bus,
  `org.mpris.MediaPlayer2.neopbx`, which GNOME and KDE send the media keys to. The player shows
  "NeoPBX" and never the caller, since it can show on the lock screen. Linux and macOS have no
  microphone button of their own; headsets that send the HID telephony page only are not read.
- **Updates** (`DesktopUpdater`, `updatesProvider`, `lib/features/desktop/updates/`): a minute
  after the start and every six hours the app looks for the newest `desktop-vX.Y.Z` release on
  GitHub newer than itself, checks its `manifest.json` against the ed25519 release key (the
  server's, copied into `release_key.dart`), and downloads the package for its system and kind.
  It reads the release list a page of 100 at a time, newest first, up to the page with the newest
  desktop release (at most 10 pages), so server releases after it do not hide it. The channel is
  the signed manifest's `prerelease`: on the stable channel a release whose manifest says
  pre-release is refused, whatever GitHub's unsigned flag says, and a manifest without it is
  refused on both. The list is read entry by entry: an entry the app cannot use is left out, the
  others stay. Package names are the package scripts' own (`-windows-x64.exe`/`.msi`,
  `-macos-universal.dmg`, `-linux-amd64.deb`, `-linux-x86_64.rpm` and `.AppImage`), the
  architecture read as x64 for x64, x86_64 and amd64, arm64 for arm64 and aarch64, and the
  universal disk image for both on macOS. It looks again while a release waits: one withdrawn or
  replaced meanwhile goes, with its files. An administrator's policy file switches updates off
  (`"updates": false`) or fixes the channel (`"update_channel": "stable"` or `"prerelease"`);
  nothing a phone system says reaches either.
  An exe or an AppImage installs a waiting update by itself at a quiet moment (`QuietMoment`,
  `quiet_moment.dart`): no call in any phone system of the app, ringing and held ones included, no
  emergency call in the last hour (the time the server keeps for its call back, counted by a clock
  nobody can set within one run of the app), no fax on its way or being written, no printout
  waiting, no voicemail, greeting or recording that plays or is being recorded, no file in a chat
  that uploads or waits to be sent, no open sheet and no words in the field with the keyboard, and
  ten minutes without a key, a click, a call or a fax in the app. The ten minutes count from the
  start and from a wake from sleep too. The app looks every minute, looks once more on GitHub right
  before (a release withdrawn meanwhile stays out, and one of a channel the policy has left; while
  GitHub does not answer it asks once an hour), asks for the quiet again right before and after it
  hands the package over, and cancels when something began meanwhile. It asks nothing; the app comes
  back in the tray when it was there, else with its window behind the one the person works in,
  without the keyboard (on Wayland, where a program cannot refuse the keyboard, minimized)
  (`--behind`). No version installs by itself twice (`UpdateTry`, kept in the preferences before the
  hand-over), and between two such installs lies a day, also after one that worked; a cancelled one
  does not count. When the app comes back as the version before, it says so once. **Install updates
  while NeoPBX is not in use** in Settings switches this off, and `"update_install": "on_quit"` in
  the policy file does so for everyone (`"automatic"` fixes it on); any other value counts as
  `on_quit`, and so does a policy file that cannot be read. While an update waits, the strip has
  **Restart now** above Recent, so that no button below it moves, and not during a call; when a fax
  or a hang-up is still on its way it says so.
  Besides, the update installs when the person quits from the tray or presses "Install version …" in
  Settings, through the same checks as Quit (P155): never while a call runs or a fax is being
  handed to the phone system, and with Quit's question when printouts wait in the fax printer,
  which stays paused until the install has started. One install at a time. A call or a fax that
  starts while the package is handed over cancels the update for now (P155a (3)): the app tells
  the install step to give up, the fax printer goes on, nothing quits, and the update waits for
  the next time. The install quits the app itself, so the tray's Quit does not quit twice. An
  install that does not start (someone else has NeoPBX open, the system's prompt was declined, the
  step failed) says so once: in Settings when it was asked there, at the next start when Quit asked
  it, in which case Quit quits without asking about printouts again. That version is offered again
  at the next check.

  How each package installs. On Windows the steps are the fax printer program's own
  (`neopbx-fax-printer update helper|raised|finish|wait`), not scripts:
  - Windows installer (exe, for one person): the app copies the fax printer program beside the
    package and starts its `update helper`, which waits with no time limit until the app has ended
    or cancelled, then until every fax printer program of the install folder has ended, runs the
    installer silently and starts the app again, in the tray when it was there, so calls ring
    again. When a fax printer program does not end, nothing is installed and the app comes back.
    A failure is left in `%LOCALAPPDATA%\NeoPBX\update-result` for the next start. The helper
    runs from the download's folder (`%TEMP%\neopbx-update-*`) while it starts the new app, so
    that folder stays; each start of the app takes out such folders whose files are an hour old or
    older and that Windows lets go, on Linux and macOS too.
  - MSI (for the whole computer): not updated from a person's account. Without administrator
    rights Settings says that the version is out and that an administrator of this computer
    installs it, and nothing is downloaded. For an administrator the helper, from the install
    folder, asks for the system's prompt once and runs `update raised` from there. The raised step
    makes its own folder inside the install folder (`updates\<a new name>`, which only
    administrators can make there), with a descriptor that lets only administrators and the system
    read and write, reads its owner and every entry back, and refuses a link or junction anywhere on
    the way. It copies the signed list there first and checks it against the release key the
    program carries, then only the package the list names, no larger than its signed size, and
    checks that; only then may the accounts read the folder (the account's waiting step runs from
    there). It refuses while NeoPBX or its fax printer runs in another person's session
    ("Someone else on this computer has NeoPBX open."). It then hands over to a copy of itself in
    that folder (`update finish`), which waits for the app and its fax printer programs, checks
    again that nobody opened NeoPBX meanwhile and that the copy is still the checked one, and runs
    Windows' own msiexec on it. The account's `update wait`, also from that folder, starts the app
    again once the install is done, never while the old app still runs. An upgrade keeps the
    server an administrator preset (#1838). A finished update's folder stays until the next
    update; uninstalling removes them all (`update clean`, run by the MSI as the system).
  - AppImage: the hand-over writes a new file beside the old one and checks it; nothing else changes
    until the app's last word before it quits, so a cancelled one leaves nothing. Then, unless a
    call or a fax has begun, the running file gets a second name (`<name>.before-update`) and the
    new one is moved over it, started by a small shell once the old app has ended, in the tray when
    it was there. A call or a fax that begins after the file was moved goes on, with the fax printer
    running: the app ends once it is over (after an emergency call an hour later, and at the next
    quiet moment when nobody asked). Until then nothing else is downloaded or installed, and
    **Restart now** only ends the app. Quit ends it too, and the new version starts, as after every
    install at Quit (P155 (1)). Switching updates off during that time changes nothing, because the
    new file is in place. Whether the app comes back in the tray or with its window is settled when
    the file is moved. When the new one ends with an error in its first 20 seconds while the session
    goes on, the shell puts the old one back and starts it; being told to end, as at a sign-out or a
    shutdown, is no such error. The app takes the old file away once it has run for 25 seconds. The
    download goes as soon as the new file is in its place. When
    the shell does not start, the old file goes back. A file that is no longer the one the app was
    started from is neither replaced nor kept. An AppImage in a folder the account cannot change
    (put in /opt by root) is not offered: Settings says to move it. Two accounts that share one
    AppImage in a folder both can change update it under each other: the one still running keeps its
    version until it ends. A sign-out is told from a crash by the session's screen and by
    `loginctl`; where neither says so, an app that ends with an error at the sign-out brings the old
    file back, and the update waits for Quit or **Restart now**.
  - deb and rpm: **Install version …** in Settings, with an administrator's password each time,
    never by itself and not at Quit. The app sends the signed list, its signature and the package
    through stdin to `neopbx-fax-printer install-update`, which pkexec starts as root. Nothing comes
    as an argument, and root opens no file of the account's. The package's polkit action
    (`linux/org.neopbx.app.policy`) covers that one command, asks each time (`auth_admin`), and only
    somebody at the computer itself. Started through pkexec, the program refuses every command but
    this one and `cups-setup`.
    The step first drops what it inherits from its caller: resource limits, open files, the
    environment. It reads the policy file itself and makes a new folder in
    `/var/lib/neopbx-desktop`, after reading back that every folder on the way is root's, no link,
    and for nobody else to write. The same holds for the policy file and its folder: one that cannot
    be read, or that others can write, holds updates off. It checks the list with the key it
    carries, takes from it the package of its own kind and processor, at most at the size signed
    there, and refuses a version that is not newer than the installed one, a package that calls
    itself something else, a full disk, a package database that stays locked for a minute, and
    another person's open NeoPBX. Then it says `ready`, and waits for the app's `go`. A closed stdin
    before that cancels, after it nothing does.
    The install itself is `finish-update`, in a systemd unit of its own (`neopbx-desktop-update`),
    so neither the app's end nor a sign-out cuts the package manager off, and a shutdown waits for
    the package manager. It waits for the app as long as that runs, since a call that began after
    the `go` goes on, then for its fax printer. It asks the policy file and the installed version
    again, checks the package again, and runs apt-get, dnf or zypper: no questions, nothing removed,
    the repositories' signature checks as they are. A shutdown before that ends it, and it takes its
    folder away. Meanwhile a second install on the computer is told that one is on its way. What
    came of it is in `/var/lib/neopbx-desktop/result`; a small shell of the account's waits for that
    and starts the app again, installed or not, and never while the unit runs. Once the package is
    installed the shell takes its download folder away; after a failure the folder stays.
    An install that broke off is repaired by the next one, also at the same version. After a dpkg
    that was killed, also in the middle of this install, apt-get installs nothing
    until `dpkg --configure -a` has run. That finishes other packages too, so the step leaves it to the
    administrator, and Settings names the command.
    Where this cannot work, Settings only says that the version is out and who installs it: no
    pkexec, no systemd, a system whose `/usr` is read-only, an app that runs as root, or a session
    polkit does not count as active, such as a remote one (`can-install-update`).
  - Disk image: installed for the whole computer, with no raised step of the app's (P155a (5)):
    Settings only says that the version is out and who installs it; nothing is downloaded and no
    installer is offered.

  It fetches only over https from GitHub's hosts (`updateHosts`), each redirect checked by hand,
  through the system's proxy for https (Windows' Internet settings, macOS' `scutil --proxy`, else
  the environment's; a proxy script is not followed). The release list is asked with the ETag of
  its last answer, and the checks are spread (the first one to 30 minutes after the start, then
  every five and a half to six and a half hours) so the computers behind one address stay under
  GitHub's limit. The release list, manifest and signature, and the bodies of redirects and
  errors, are read with small caps and a deadline; the package is streamed into a new file in a
  folder made for it that only the account may use, never more than its signed size and within 20
  minutes, its SHA-256 counted as it comes and compared whole; a part that does not match is
  deleted. Right before the package starts, the app checks the file once more (a plain file of its
  size and SHA-256). A check that fails is logged (`update`, `check_failed`) and said in Settings,
  a signature that does not check with its own sentence. Versions follow SemVer order. An
  AppImage's new file starts from a small shell that waits until the app it replaces has ended,
  so the new one does not hand its start to the old one still running.

  The updater is off, decided at the start, without a valid release key (one that is missing,
  malformed, all zero or of small order), without the build's own version
  (`--dart-define=NEOPBX_VERSION=X.Y.Z`), or for a build not installed from a package
  (`package-kind` next to the program: exe, msi, dmg, deb, rpm; or an AppImage). The package
  scripts write the marker and build with the version; nothing is offered until a signed desktop
  release with its manifest exists (#1519). The diagnostics say why it is off.
- **Do not disturb**: while the computer's do not disturb or Focus is on, a call rings silently
  and still shows (`SystemDoNotDisturb`, `MobileCallService.mayRing`). Windows: notifications or
  their sounds off. macOS: an active Focus, readable only with Full Disk Access, else taken as
  off. Linux: GNOME's banners off, or KDE Plasma's do not disturb until a time still to come.
- **A window with the strip** (the owner's concept C, a window by default since P87): on a
  computer the router's tabs live in `StripShell` (`lib/features/desktop/strip/`) instead of
  `HomeShell`. The app is a normal window of the system (title bar, taskbar, movable,
  resizable; first 416 by 720, at least 416 by 480) with a 76 px strip at its side: the mark,
  Call, the favourites with their busy lamps, Team, Recent, Voicemail and Chat with their counts,
  one mark per phone system and Settings. The content is always beside it and nothing folds; from
  716 px wide a section shows its list and the chosen item side by side. Typing a name or number
  and Enter calls the first match (`StripController`, `stripMatchesProvider`). The strip's words scale
  down to fit its 76 px in every language and text size, and rows of Settings wrap instead of being
  cut off (`NeoRow(wrap:)`). In the lists a phone number in a row's second line is whole or not
  there (`NumberLine`), the words beside it are cut at their end, a number that is a row's whole
  title or second line is drawn smaller where the room ends instead of being cut, a name has its
  full text on hover, and no row says in words what its icon shows (Recent's arrows).
  `test/features/desktop/list_rows_test.dart` opens every list at the window's smallest width in
  all 26 languages, and at a large text size in the languages with the longest words, and fails
  when a row runs over or a number is cut.
- **Where the window opens** (`lib/features/desktop/window/`): the first time on the screen the
  pointer is on, fully inside its work area; after that where it was, kept per screen layout
  (`layoutKey`), brought back on screen when a monitor is gone (`bringOnScreen`). The rules are
  plain functions with unit tests over monitor layouts, among them the owner's three monitors.
  The runner reports its screens, the pointer and the frame (`screens`, `pointer`, `frame`,
  `setFrame` on `org.neopbx.app/desktop_window`); on Wayland it reports none and the system
  places the window.
- **The log** (`lib/core/logging/app_log.dart`): `logs/neopbx.log` in the app's folder (Windows
  `%LOCALAPPDATA%\NeoPBX`, macOS `~/Library/Application Support/org.neopbx.app`, Linux
  `$XDG_STATE_HOME/neopbx`), one JSON object per line, rotated at 1 MiB (counted in bytes) with
  three older files kept. It holds the start with the version, the system's version numbers and
  the screens with their bounds and scaling, the window's place, one record each time the strip
  docks or stops docking (written by the strip's window, `stripWindowProvider`), lifecycle changes, how many phone systems are signed in, the SIP registration, the calls' states
  and statistics (the call diagnostics, which hand the log typed fields, not their text), what
  the app does with its fax printer (`fax_printer`: the program it starts or follows, its state, a
  printout announced or finished by how, letting go at a quit, a wake by the printer's link;
  never a printout's name or pages) and uncaught errors. Only the events and fields of `logEvents` go in, each value of its kind (a
  number, on or off, an app's own code such as a state's name, a place on the screen, a codec of
  `logCodecs` or `other`); any other value is written as `?`, and a line over 1 KiB is not
  written. An uncaught error is written as one of a fixed set of type names and codes, `unknown`
  for any other (`errorFields`), never by its text, its own idea of its type or its stack; the
  handlers from before run also when logging fails. The folder is the account's alone, also when
  it was there before: mode 700 and its files 600 on Linux and macOS (with any access list taken
  off on macOS), on Windows owned by the account, nothing inherited, the account's full control
  the only entry, and each file from before taking the folder's list again, all checked after (by the
  app's helper, `neopbx-fax-printer log-folder`). A
  folder or file that is a link, or one the app cannot make so, leaves the log off, and the
  diagnostics' code says why (`log.problem`). The files are written on an isolate of their own;
  at most 256 lines wait; the first write that fails switches the log off until the app starts
  again; a line the last run could not finish goes; on a quit the app controls, what waits is
  written for at most half a second. Without the tray, closing the window first lets the app
  write what waits (at most 1.5 s, `native/close_flow.h`); a second close while it writes waits
  for the same answer on Windows and Linux. With the tray on Windows, a close goes to the app before Flutter's engine, which
  would take it for a quit and let the fax printer go while the window only hides. Settings, About, "Open log folder" shows the folder.
- **Docked to a screen edge** (Settings, "Dock to the screen edge", off by default): the strip
  alone at the edge, which opens into the column on a call, when the person types or picks a
  section, and folds 2.5 s after the last call and on Esc. Turned on, it docks at an outer edge
  of the window's screen (`outerEdge`); where another monitor begins at both sides, it asks for
  the screen and the edge first and docks nowhere before. Turned off, the window comes back
  where it was. Per system:

  | System | Docked | The edge kept free |
  |---|---|---|
  | Windows | No frame, on top, an app bar (`SHAppBarMessage`, `windows/runner/desktop_window.cpp`); a full-screen app goes over it | Yes, the strip's width |
  | macOS | A borderless window at the `.floating` level on every Space (`DesktopWindowPlugin`) | No: macOS has no way; Settings says other windows can go under it |
  | Linux, X11 | Folded a dock window with `_NET_WM_STRUT_PARTIAL`, open a normal window without frame on top (`linux/runner/desktop_window.cc`) | Yes, while folded |
  | Linux, Wayland | Not offered: a layer surface cannot turn back into a window | - |

  `NEOPBX_DOCK=off` in the environment turns docking off on any Linux desktop.
- Settings, "Start and phone links" and "Screen edge", show on a computer only; the dock option only where the system can dock.
- macOS runs without the App Sandbox and with the microphone entitlement, as the Electron app;
  the builds are unsigned (decision P60).

Building needs the system's Flutter desktop tools (Visual Studio with C++ on Windows, Xcode on
macOS; on Linux `clang cmake ninja-build pkg-config libgtk-3-dev libsecret-1-dev libpulse-dev`),
and a JDK for the `jni` package that comes with `path_provider`:

```sh
cd apps/mobile
flutter run -d linux --dart-define=NEOPBX_ALLOW_HTTP=true    # or -d windows, -d macos
```

The CI job `desktop app` proves it on each system:

- **Every system**: `integration_test/desktop_fax_printer_test.dart` prints with `lp` or Windows
  `Out-Printer`, checks the TIFF in the sender and closes it without sending. The computer's print
  system and the printer program are real; the signed-in phone system is a test fixture.
- **Linux**: `integration_test/desktop_calling_test.dart` (`tool/ci_desktop_calling.sh`) signs in
  to a seeded server with Asterisk and the phone farm, registers, calls phone B (the harness hears
  the app's ring-back while B rings) and takes a call
  from it, with two-way audio checked by frequency through PulseAudio's virtual microphone and
  speaker, hold with music on hold, DTMF and hang-up; then 112, which the phone system journals
  as an emergency call from the desktop device and sends over its emergency route. That route is a
  line to the carrier simulator (`neopbx-server/carriersim`), which the harness starts on an
  internal Docker network (`NEOPBX_CARRIER_NETWORK`, no route out; `sandbox.Outside` refuses any
  other) and sets up through the API; the test checks that the simulator's emergency sink took the
  call with the caller ID the journal shows (`/step/carrier-emergency`). Without the network the
  stack's lines are off and the call ends at the phone system. The harness takes the window's pictures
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

### Packages

The desktop app's packages are built in CI, unsigned, with the release's version
(`VERSION`), which the build carries as `--dart-define=NEOPBX_VERSION` and `--build-name` and
shows in Settings and the log's start line. `tool/fax_printer.sh` builds `neopbx-fax-printer`
from the same revision with Go. The package checks start it next to the app and check its icons.
Both Windows uninstallers run its `remove` command for this account, not on upgrade. On Linux
removing the deb or rpm checks each local fax queue's name, address, description and permitted
account. It leaves ambiguous queues in place and reports them. Before deleting the AppImage or the macOS app,
turn the printer off in Settings.

- Linux (`tool/package_linux.sh`): a deb and an rpm named `neopbx-desktop`, which install the
  release build in `/opt/neopbx` with `/usr/bin/neopbx`, the menu entry `neopbx.desktop` and the
  icons as `org.neopbx.app`, and an AppImage that holds the same build. Next to the program each
  has a file `package-kind` (`deb`, `rpm`, `appimage`) that says which package it came from.
  It is built on Ubuntu 22.04, the oldest system it runs on, and the deb and the rpm name every
  library the app needs on a bare system (`tool/check_bare_linux.sh` starts both in one).
  appimagetool and the AppImage runtime are pinned by their SHA-256 in CI. The files are
  `neopbx-desktop-<version>-linux-<arch>.<deb|rpm|AppImage>`.
- Windows (`tool/package_windows.sh`, `windows/packaging/`): both packages bring the Visual C++
  runtime next to `neopbx.exe` (`msvcp140.dll`, `vcruntime140.dll`, `vcruntime140_1.dll`), so a
  Windows without it starts the app. An installer for one person
  (NSIS) that puts the build in `%LOCALAPPDATA%\Programs\NeoPBX` without administrator rights, adds a
  Start menu entry and an uninstaller that Apps & features lists (`/S` installs and removes it
  without asking; uninstalling also takes back the app's start at sign-in and the link handlers
  that point to this install), and an MSI (WiX 5) for roll-out that puts it in
  `C:\Program Files\NeoPBX` for every person. A computer has one kind: the installer for one person
  stops with exit code 3 while the MSI is installed, and the MSI stops (1603) while the account
  that runs it has the installer's install; each says to remove the other in Settings first.
  The uninstaller of the installer for one person first asks a running app to quit (`neopbx.exe
  --quit`, which only quits a running app and never opens one): it quits as Quit does and asks
  nothing. During a call, a fax being sent or a hang-up that has not reached its server, the app
  stays and the uninstaller removes nothing. Apps & features runs the uninstaller in place (`_?=`),
  so its exit code reaches whoever started it: 0 removed, 4 the fax printer could not be removed,
  5 the app stayed (nothing removed; it says why unless `/S`), 6 files in use stayed (Apps &
  features keeps the entry). A copy NSIS starts from the temp folder always ends with 0
  ([#2351](https://github.com/neo-stk/neopbx/issues/2351)).
  `msiexec /i neopbx-desktop-<version>-windows-x64.msi
  /qn SERVER=https://pbx.example.com` keeps that phone system under `HKLM\SOFTWARE\NeoPBX`
  (`Server`), which only administrators can write. The app reads it at every start through the
  registry's own API (`readMachineServer`, 64-bit view), with no program or environment variable
  involved, and sets the phone system up on the first start; the sign-in screen says the
  administrator set it, as for the policy file. A policy file's server wins over it, and it wins
  over `--server=`. It is read as the sign-in reads an address: plain http, credentials or a query
  are refused, the diagnostics say "MSI server: refused", and the log says `preset_server` with
  `taken` false (never the address). The app's other registry reads and writes (start at sign-in,
  the links it takes, the microphone switch, do not disturb, the taskbar's theme) go through the
  same API (`lib/core/platform/windows_registry.dart`); the Electron app asks its fax printer
  program (`neopbx-fax-printer dnd`), as Node has no registry API. A newer MSI without `SERVER=` keeps the value the computer
  has; uninstalling the MSI takes it away. A newer MSI replaces an older one. The package kinds are `exe` and `msi`.
- macOS (`tool/package_macos.sh`): a disk image with `NeoPBX.app` (both processor types) and a
  link to Applications. Its `package-kind` (`dmg`) is next to the program inside the app, which is
  then signed again ad hoc, for no developer ID: a downloaded copy needs the owner's signature and
  notarisation before Gatekeeper opens it without a warning.
- The job `desktop-packages` (`tool/ci_desktop_packages.sh`) builds and packages the app, then
  installs the deb with apt, starts it as a new person under its own X server and checks the log's
  start line for the version, and removes it again, nothing left behind. The AppImage is started
  the same way; the rpm is installed and removed with dnf on Fedora. On Windows it installs the
  installer silently, checks Apps & features and starts the app with a folder of its own, then
  uninstalls it as Apps & features does quietly while the app runs (the app ends, the exit code is
  0, nothing stays); it installs the MSI with a preset server, checks the value in `HKLM`, starts the
  app, upgrades to an MSI one version newer without `SERVER=` and checks the value stayed, and
  removes the MSI, the value too, nothing left behind.
  The macOS job `desktop-app-macos` does the same with the disk image: copies its app to
  Applications, checks its kind and signature, starts it as a new person and deletes it. On the way
  it sends the app the quit event (`tool/quit_event.swift`): a plain one is answered as cancelled
  while the app decides, then the app ends; one with loginwindow's logout reason is answered at
  once, as NeoPBX never holds the end of a session.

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
   starts its background engine from PushKit. Both keep the wakes of the last two minutes, and
   `PushService.start` takes them (`Telecom.takeRecentWakes`), so a Dart that starts late still
   names and answers the call.
3. `PushService` finds the phone system by the server id and reads the item with
   `GET /api/me/devices/{id}/push/pending?handle=` and `Authorization: Device <credential>`, which
   needs no session. `MobileCallService.resolvePushCall` names the caller on the call screen, or
   ends the call: missed (with the caller's name, as a missed call) when the item says so,
   answered elsewhere when the item is gone.
4. Answer on the call screen, the notification or the lock screen calls `handleWake`: SIP
   registers, `POST /api/me/calls/{id}/answer` asks the server to ring this device with
   `X-NeoPBX-Take`, and that INVITE is answered at once and bound to the ringing call. A SIP call
   and a push call are one call when the INVITE's `X-NeoPBX-Call` names the push item's call id
   (the caller's number only when one of them has no id). When the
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
   without news it ends as unanswered. When no read reached the server for 20 seconds
   (`offlineEndAfter`: airplane mode, a tunnel, a server that does not answer; long enough for a
   move from Wi-Fi to mobile data), the call cannot be answered any more. A server that answers
   with an error does not count, nor a call the person already tapped Answer on. Such a call
   ends as unanswered, which the phone's call list shows as missed, and a
   notification says "The call ended while this phone was offline." (Settings, Notifications,
   Missed calls), without the caller; tapping it opens Recent.

Races: a second push for the same call rings once; a SIP call from the same caller that rings
while the push call shows is joined to it, not shown twice. A wake for a phone system the phone is
not signed in to rings nothing: Dart gives `telecom` the relay ids of the signed-in phone systems
(`TelecomConfig.pushServerIds`, kept on the phone for the next cold start), and the native side
drops a wake for another id before it rings. iOS must report every VoIP push to CallKit, so there
the call of such a wake ends in the moment it is reported. The iPhone starts Dart for it all the
same: the id may be a new one of a phone system it knows, which changes when an admin turns the
relay off and on, so the app asks its phone systems for theirs, every ten minutes at most.

In doubt the phone rings. A phone that was never given a list rings for every wake. Between an
iPhone's start and its first unlock the app can read neither its list of phone systems nor their
states: Dart hands over no list then, and the iPhone would not take one. A phone system whose state
can't be read later stays in the list with the id it had (`push.server_ids`), and its state is read
again the next time it is needed.

A wake that comes late finds the call gone and ends it. Declining a push call, also before the app
read the wake, sends `POST /api/me/devices/{id}/push/decline` with the device credential: the server
stops offering the call to this phone, records no missed call here and keeps ringing the person's
other devices (when none rings any more, the person declined the call).

An app whose device was taken away after an emergency call is woken like this as well when the
emergency service may be calling back, for the hour it may do so in
([web-caller.md](web-caller.md#an-emergency-call-when-the-device-or-the-session-ends)). The server
keeps the registration the device had (`mobilepush/kept.go`); the app needs nothing new. While that
call rings, `POST /api/app/sip-credentials` answers the login of the device that was taken away
instead of `no_extension`, to the sign-in that called and to nobody else, and
`POST /api/me/calls/{id}/answer` takes its id. An app that has a device at a new extension by then
answers with that one. No other notice uses the kept registration, and it ends with the sign-in.

At a blocked address the app reads and answers a call back like this too, and no other call
([security.md](security.md#emergency-calls-from-a-blocked-address)). A decline doesn't reach the server from
there: the phone stops ringing, the person's other devices ring on.

### Off the screen

Android freezes an app soon after it leaves the screen, and iOS suspends it. A frozen app keeps its
SIP socket open and answers nothing, so the server would ring it there and send no push. The app
therefore unregisters 5 seconds after it left the screen, when no call is up and push reaches that
phone system (`MobileCallService.checkIdle`), and registers again when it is back on the screen or
a wake needs SIP. Without push the app does not unregister, but that alone keeps no call coming: Android
freezes it like any other app. Only the APK from GitHub stays connected ([Without push](#without-push)); any
other build without push gets calls while it is open.
Before it leaves SIP the app registers its push token once more (`PushService.confirmReach`, once
per time off the screen): when the answer has no relay id (push turned off) or says
`wakes_failing` (the last wake to this token did not go out, such as a relay without keys for the
platform or a token the provider dropped), it stays registered.

The server does not trust a registration it cannot hear either. The app sends a keep-alive every 25
seconds; an app device whose socket carried nothing for 40 seconds (`sipws.SilentAfter`) still rings
over SIP and gets a wake as well, because the phone may have frozen the app before it could
unregister. Asking the app first (a qualify) would hold up every ring to such a device by the time
the question takes, while ringing both costs nothing: the app shows a SIP call and a push call from
the same caller as one, and Answer on the push call waits for the SIP call when the server says it
rings this device already (`answer_in_progress`). The app pairs the two by the call id in
`X-NeoPBX-Call`.

An app that unregisters in the moment a call reaches the server was still registered when the call
chose its devices: its SIP leg fails as unavailable, and the server then offers it a wake instead
(`RingExtension.Event`).

### Without push

There is no push service for the app yet, so the APK from GitHub stays connected instead
(`-PneopbxDirect=true`, `src/direct`). A store's build has none of this.

`StayConnectedService` is a foreground service with a quiet, lasting notification. It keeps the app's process, and
with it the connection to every signed-in phone system. It runs while

- somebody is signed in to a phone system no push reaches, and
- **Stay connected for calls** is on (Settings, Calls when the app is closed; on by default).

It ends with the last sign-out, and as soon as push works. It starts again by itself after a restart of the phone,
once the phone was unlocked, and after an update of the app; the app then signs in without a screen. When Android
ended the app, the next alarm starts it again, also when a maker's system ended it because the person wiped it off
the list of recent apps. Where Android does not allow that, a notification says that calls do not ring now, and
opening the app connects it.

When the person stops the app, it stays stopped until they open it. After **Stop** in Android's list of running apps
the notification says so at the next alarm. After **Force stop** in the phone's settings Android lets the app do
nothing at all. In both cases a line above the app's pages says at the next opening since when calls did not ring
(`MissedCalls.kt`), as after any longer time without the service.

A sleeping phone stops the app's timers. The app therefore asks for registrations of 20 minutes, and an alarm wakes
it to look at every connection (`MobileCallService.confirmConnections`): each phone system must answer a REGISTER,
else the app connects to it anew. One that does not answer holds up no other, and one with a call up or ringing is
not asked. The phone stays awake for that for 9 seconds at most.

What wakes a phone that lies still:

| | How often |
|---|---|
| The app's alarm (`USE_EXACT_ALARM`, on Android 12 `SCHEDULE_EXACT_ALARM`) | every 4 minutes; 10 where the person took that right away |
| The server's ping on the SIP connection and on the one for live events, both at the same moment | every 30 seconds |
| Asterisk's OPTIONS | every 60 seconds |

The app has timers of its own too, which run only while something else keeps the phone awake: a ping on both
connections every 30 seconds and SIP's keep-alive every 25. An emulator does not stop them. Counted there over eight
minutes, a phone sends or receives in about six short bursts a minute. The server begins two of them, since it pings all
connections of a person together; people have moments of their own (`firstPing` in `console/ws/registry.go`).

The notification says **Ready for calls**. A phone system that is away for more than 20 seconds is named there, and
when all of them are, it says that calls do not ring now.

While the app is on no screen, a new voicemail, a received fax and the end of a fax the person sent show the same
notifications as with push, from the connection for live events (`liveAlertsProvider`,
`lib/features/push/live_alerts.dart`, #3433). They follow the same switches and the language chosen in the app, and
name no caller or sender. A voicemail or fax counts only for a box the person reads, not for one their rights let them
look into. What came while the phone had no connection, or was off, shows once it is connected again: the app keeps the
newest one it knows of. The notification goes when everything was heard or opened elsewhere, also one that stands since
before a restart of the app. A phone system whose push reaches the app shows none of these from the connection, so
nobody gets one twice. A phone with push that registered there before counts as reached, one that never could for
three minutes does not (`PushService.isOutOfReach`).

This holds for every phone system the person is signed in to (#3444): the app keeps the connection for live events to
each that no push reaches, and says the chat messages of one that is not the active one too, also while the app is in
front, since no screen shows them. Of the chat and `liveAlertsProvider`, which both listen, the first to take a message says
it (`SaidChats`), so none is lost or said twice in the moment of a switch. Events that come within half a second are
one question to the server. A tap opens the message on its phone system. After a sign-out the notifications of
that phone system go, at the latest at the app's next start.

What a person can rely on:

- The app rings while it is closed and the phone is locked, as long as its notification says that it is ready.
- It costs battery, on mobile data more than on Wi-Fi, because the phone keeps answering its phone system.
- Android may still put it to sleep or end it. The battery exemption makes that less likely (Settings, Calls when the
  app is closed). Some makers end apps in the background whatever the person chose.
- A phone without a network gets no call and learns of it only later.
- Emergency calls do not depend on it: they go to the phone's own dialer.

So it is a preview: whoever must not miss a call keeps a desk phone, or forwards calls to the mobile number when the
app does not answer.

This was tried on emulators with Android 9, 14 and 17: a call rang within a second out of forced deep idle, without
the battery exemption, after a restart and after an update nobody opened the app after. An emulator does not sleep as
a phone does, so battery use and the makers' own savers are not measured.

### Message, voicemail and fax wakes

All three read their item the same way. A chat message goes to `ChatNotificationHandler.handleIncomingWake`,
which updates the cache and shows a notification with reply, or with "New message" only when
previews are hidden. Settings, Notifications, Messages off shows nothing. A voicemail shows "New
voicemail" without the caller and without reply; tapping it opens the Voicemail tab. Voicemail
off in the settings shows nothing.
A fax wake (kind `fax`) reads the fax under the session: "New fax" without the sender for one
that arrived, "The fax to <name> went out." or why it was not sent for one the person sent;
tapping it opens Fax, and Faxes off in the settings shows nothing.
A sign-in without an extension has no calling device; the app then registers its alert token
for the account's notices (`PUT /api/me/push`, [push-relay.md](push-relay.md)), so messages,
voicemail and faxes still wake the phone, and reads the wake's item from the account route.
When the app comes back to the screen it asks for SIP credentials again, so a person who has
been given an extension meanwhile gets the calling device, and the phone's alert token moves to
it. The "no extension" notice shows once until then.
The three switches also go to every signed-in phone system with the push registration
(`alerts_off`, [push-relay.md](push-relay.md)), and the app registers again whenever one changes,
so a phone system sends no wake at all for a kind that is off. On iOS that matters because the
system shows an alert wake (`push_message`, `push_voicemail`, `push_fax`) by itself until a
notification service extension exists (#861).

The app's icon carries the count of missed calls, new voicemail and unread chat, the sum the
tabs show (`phoneIconBadgeKeeperProvider`, `lib/features/shell/app_icon_badge.dart`). It is
set whenever the count changes while the app runs, a wake's run in the background included,
and once more when the app leaves the screen, through `setBadge` on `org.neopbx.app/phone`:
iOS sets the icon's badge (`setBadgeCount`), Android keeps the number for the app's
notifications (`Notification.Builder.setNumber`), which launchers that show a number read.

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
  CI builds a second debug APK with placeholder project data and checks the merged debug and
  release manifests. It never installs or publishes that APK. The saved APK has no push project.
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
