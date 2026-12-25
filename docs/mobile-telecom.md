# Mobile telecom integration

`apps/mobile/packages/telecom` is a self-contained Flutter plugin that connects NeoPBX to each phone's native call system. It wraps CallKit, PushKit and AVAudioSession on iOS and Android's self-managed `ConnectionService`, full-screen `CallStyle` notifications, communication audio devices and optional Firebase Messaging on Android.

The package contains no SIP stack and no app screens. The app shell (`apps/mobile`) wires it to the call engine (`apps/mobile/packages/call_engine`). Platform channel code is generated with Pigeon (`pigeon/messages.dart`) into Dart, Swift and Kotlin so all three sides stay in step.

## Minimum OS versions

The app shell and sibling packages should match these floors:

| Platform | Minimum version | Compile and target | Why |
|---|---|---|---|
| iOS | 16.0 | Xcode iOS SDK | Matches Flutter 3.50's baseline plus passkey support (`ASAuthorizationPlatformPublicKeyCredentialProvider`) needed by the app shell. Drops deprecated iOS 13/14 `CXProviderConfiguration(localizedName:)` initializers while supporting CallKit, PushKit, AVAudioSession voice chat routing and CarPlay call display on iPhone 8 and newer. |
| Android | API 28 (Android 9) | `compileSdk = 36`, `targetSdk = 36` | Matches `apps/mobile`'s Android 9 floor (self-managed `ConnectionService` and passkey Credential Manager). Uses `AudioManager.getAvailableCommunicationDevices()`, `setCommunicationDevice()`, `clearCommunicationDevice()` and `OnCommunicationDeviceChangedListener` on API 31+ with an API 28 to 30 `AudioManager` device fallback, `NotificationCompat.CallStyle`, Android 13 `POST_NOTIFICATIONS` checks, and Android 14 `FOREGROUND_SERVICE_PHONE_CALL`, `USE_FULL_SCREEN_INTENT` and `onMuteStateChanged` runtime API checks. |

The application ID on both platforms is `org.neopbx.app`. No keys, team IDs, signing settings, `google-services.json` files or provisioning profiles live in the repository.

## Dart API

Import `package:telecom/telecom.dart`. The main entry points are:

- `Telecom`: the abstract interface implemented by `PlatformTelecom` (Pigeon channels) and `FakeTelecom` (in-memory double for widget and unit tests).
- `Telecom.events`: broadcast `Stream<TelecomEvent>` carrying sealed event types from the host OS.

Core methods:

```dart
final telecom = PlatformTelecom();
await telecom.configure(const TelecomConfig(appName: 'NeoPBX', maxCallGroups: 2));
await telecom.reportIncomingCall(
  const IncomingCallRequest(callId: id, handle: '+493023125101'),
);
await telecom.updateCall(CallUpdate(callId: id, displayName: 'Anna Weber'));
await telecom.startOutgoingCall(
  const OutgoingCallRequest(callId: outId, handle: '+493023125102'),
);
await telecom.reportOutgoingCallConnecting(outId);
await telecom.reportCallConnected(outId);
await telecom.setHeld(id, held: true);
await telecom.setMuted(id, muted: true);
await telecom.swapCalls(activeCallId: outId, heldCallId: id);
await telecom.groupCalls(callId: outId, groupWithCallId: id);
await telecom.endCall(id, reason: TelecomEndReason.answeredElsewhere);
final routes = await telecom.getAudioRoutes();
await telecom.setAudioRoute(routes.first.id);
await telecom.setProximityEnabled(true);
final tokens = await telecom.registerForPush();
await telecom.simulatePush(payload);
final perms = await telecom.getPermissionsStatus();
```

Events delivered on `telecom.events`:

- Call actions: `CallAnsweredEvent`, `CallEndedEvent` (with `TelecomEndReason`: `remoteEnded`, `localEnded`, `answeredElsewhere`, `declined`, `declinedElsewhere`, `unanswered`, `failed`), `CallHeldEvent`, `CallMutedEvent`, `CallDtmfEvent`, `CallsGroupedEvent`, `CallsSwappedEvent`, `OutgoingCallStartedEvent`.
- Audio and proximity: `AudioSessionStateEvent` (CallKit `didActivate` / `didDeactivate`, Android audio focus), `AudioRoutesChangedEvent` (`earpiece`, `speaker`, `bluetooth`, `wired`, `car`, `unknown`), `ProximityChangedEvent`.
- Push: `PushTokensChangedEvent` (`voipToken`, `alertToken`, `fcmToken`, `pushCompiledIn`), `PushWakeReceivedEvent` (`PushWakePayload` with `handle`, `serverId`, `kind`, optional `callId`, `alreadyEnded`, `hasVideo`, plus `provisionalCallId`).

`FakeTelecom` mirrors the native state machine in memory and provides `simulateSystemAnswer`, `simulateSystemEnd`, `simulateSystemHold`, `simulateSystemMute`, `simulateSystemDtmf`, `simulateSystemGroup`, `simulateSystemSwap`, `simulateSystemOutgoingCall`, `simulateAudioSessionState`, `simulateAudioRoutes`, `simulateProximityNear` and `simulatePushTokens` for widget tests.

## Platform comparison

| Capability | iOS | Android | Notes |
|---|---|---|---|
| System call UI on locked phone | Native CallKit full-screen call sheet | Full-screen `CallStyle` notification plus `IncomingCallActivity` over keyguard | Android 14+ gates full-screen intents behind `USE_FULL_SCREEN_INTENT` special access until Play Store approves the app as a calling app. |
| Recent calls list integration | `CXProviderConfiguration.includesCallsInRecents` | `PhoneAccount.EXTRA_LOG_SELF_MANAGED_CALLS` | Controlled by `TelecomConfig.includesCallsInRecents`. |
| Delayed caller display name | `CXProvider.reportCall(with:updated:)` | Updates `Connection.setCallerDisplayName` and refreshes the notification | Used after a push arrives with only an opaque handle. |
| One or two calls at once | `maximumCallGroups` (1 or 2), swap and group transactions | `TelecomCoordinator` holds call 1 on call 2 answer, supports swap and group | Enforced in both native managers and `FakeTelecom`. |
| Another app's or cellular call | CallKit handles hold-and-accept and end-and-accept via `CXSetHeldCallAction` and `CXEndCallAction` | Self-managed `Connection` receives `onHold()` or `onDisconnect()` from Android Telecom | Both emit `CallHeldEvent` or `CallEndedEvent` to Dart. |
| Call end reasons | Maps to `CXCallEndedReason` (`remoteEnded`, `answeredElsewhere`, `declinedElsewhere`, `unanswered`, `failed`); local decline uses `CXEndCallAction`; outgoing remote decline maps to `remoteEnded` because CallKit has no separate outgoing-declined enum | Maps to `DisconnectCause` (`REMOTE`, `LOCAL`, `ANSWERED_ELSEWHERE`, `REJECTED`, `MISSED`, `ERROR`) | |
| Audio session and focus | Configures `.playAndRecord` / `.voiceChat` only; CallKit activates and deactivates the session | Telecom sets `MODE_IN_COMMUNICATION` and takes audio focus for the calls it carries; the app takes neither then. Only a call Telecom refused (no telecom on the device) gets the app's own `AudioFocusRequest` and mode | Taking focus or setting the mode next to Telecom makes the app the mode owner and breaks Telecom's routing. |
| Audio routes | `AVAudioSession` inputs plus speaker override (`earpiece`, `speaker`, `bluetooth`, `wired`, `car`); the chosen speaker is applied again on CallKit's activation, on route changes for an override or a category change and after an interruption, whenever iOS fell back to the earpiece. Bluetooth as a headset (HFP) only | From the connection: `onAvailableCallEndpointsChanged` and `onCallEndpointChanged` (API 34+), `onCallAudioStateChanged` (API 28 to 33); changes through `requestCallEndpointChange` or `setAudioRoute` / `requestBluetoothAudio`. The route shown changes when Telecom reports it. `AudioManager` routing only for calls Telecom refused | The system's call screen, a watch or a car switch the same route, and the app shows it. |
| Ringing and call tones | CallKit rings with the configured sound: the ring tone chosen in Settings, a file of the app bundle (`ios/Runner/neopbx_ring_*.wav`, the app's own synthesized tones, kept equal to them by `ring_tone_files_test.dart`), or the phone's own. Ring-back, busy, call waiting and call-ended tones (425 Hz, the same cadences as Android) play through `AVAudioPlayer` on the session CallKit activated (`org.neopbx.telecom/tones`); a tone asked for before the activation starts with it, and the deactivation stops it | Telecom does not ring for a self-managed call. `CallRinger` rings in a loop on the ring stream with the chosen tone or the phone's, follows silent and vibrate mode, Do Not Disturb and the ring vibration setting, and stops on answer, end, decline or a volume key (`onSilence`). Ring-back, busy, call waiting and call-ended tones play on the voice stream (`CallTones.kt`, 425 Hz) | The incoming call channel is silent so the phone rings once. |
| Keeping the call | CallKit and the `voip` and `audio` background modes | `CallForegroundService` of type `phoneCall`, plus `microphone` whenever the app is visible during a call; a partial wake lock and a Wi-Fi lock while a call rings or runs; the Flutter engine belongs to the process, not to the activity | See "Calls in the background" below. |
| Proximity sensor | `UIDevice.isProximityMonitoringEnabled` plus `proximityStateDidChangeNotification` | `PowerManager.PROXIMITY_SCREEN_OFF_WAKE_LOCK` plus `Sensor.TYPE_PROXIMITY` | Both turn off automatically when the last active call ends. |
| Push wake channel | PushKit `.voIP` token plus standard APNs alert token | Optional `FirebaseMessagingService` for high-priority data messages; compiled out when `google-services.json` is absent (`pushCompiledIn == false`) | Both expose `simulatePush` running the same native push handler path. |
| Battery optimization check | Not applicable (always `false`) | `PowerManager.isIgnoringBatteryOptimizations` and `ACTION_IGNORE_BATTERY_OPTIMIZATION_SETTINGS` | |
| Car screens (calling) | CarPlay displays CallKit incoming and active calls, steering-wheel controls and `.carAudio` routing with no extra entitlement | `ConnectionService`, `CallStyle` notifications and `res/xml/automotive_app_desc.xml` (`<uses name="notification" />`) show calls on Android Auto | Browsing templates (recent calls, favourites, keypad) belong to `mobile-car-video`; hooks live in `CarPlaySceneHook.swift` and `AndroidAutoHook.kt`. |

### What simulators and emulators cannot cover

- **iOS Simulator**: CallKit does not render the native incoming or active call UI, PushKit and APNs do not deliver real pushes, `AVAudioSession` has no real Bluetooth or CarPlay hardware, and `UIDevice` has no proximity sensor. Swift unit tests cover all logic around CallKit, PushKit, audio routes and proximity by placing `CXProvider`, `CXCallController`, `AVAudioSession`, `UIDevice` and `PKPushRegistry` behind protocols.
- **Android Emulator**: No real cellular network call can interrupt a VoIP call, no physical proximity sensor or Bluetooth headset is attached, Telecom offers only the speaker route (no earpiece), and Firebase Messaging is compiled out without `google-services.json`. Instrumented tests on the emulator verify the merged manifest, `CallStyle` full-screen incoming notification, Answer and Hang up actions, two-call hold and swap, real `AudioManager` communication device switching, and simulated push wake and cancellation.

## Platform rules followed by the code

1. **iOS VoIP push mandatory CallKit report (iOS 13+):** Every `PKPushType.voIP` delivery must invoke `CXProvider.reportNewIncomingCall(with:update:completion:)` synchronously inside `pushRegistry(_:didReceiveIncomingPushWith:for:completion:)` before calling `completion()`. If an app skips this, iOS terminates the process and stops delivering VoIP pushes. `TelecomCallManager` starts `SystemPushRegistry` on `.main` at launch before Dart runs, calls `handlePushPayload` synchronously from the opaque handle alone, starts a headless `FlutterEngine` if needed, and buffers and retries `PushWakeReceivedEvent` until Dart registers its channel listener. If a VoIP push arrives for a call that is already gone (`alreadyEnded == true`), duplicates a live call, exceeds `maxCallGroups`, or delivers `ended_elsewhere` over the VoIP channel, the manager still reports a call UUID to CallKit and immediately ends it inside the report completion handler. In production, the push relay should send `ended_elsewhere` over standard APNs or the app's WebSocket rather than PushKit VoIP.
2. **iOS CallKit audio session rule:** Apps must configure `AVAudioSession` (`.playAndRecord`, mode `.voiceChat`, Bluetooth options) without calling `setActive(true)`. CallKit owns activation to avoid audio priority conflicts with cellular calls and Siri. The plugin emits `AudioSessionStateEvent` strictly from `provider(_:didActivate:)` and `provider(_:didDeactivate:)`.
3. **Android foreground service, microphone and CallStyle rules:** `CallForegroundService` always runs with `FOREGROUND_SERVICE_TYPE_PHONE_CALL` (authorized by `FOREGROUND_SERVICE_PHONE_CALL` plus `MANAGE_OWN_CALLS`), which Android allows from a background push wake. Android gives the microphone to a background app only through a foreground service of type `microphone`, and lets a service add that type only while the app is visible or from a notification the person tapped ("Restrictions on starting foreground services that need while-in-use permissions"). Without it the other side hears silence as soon as the app leaves the screen. So the service adds `FOREGROUND_SERVICE_TYPE_MICROPHONE` (`FOREGROUND_SERVICE_MICROPHONE`) whenever `RECORD_AUDIO` is granted and an activity of the app is started (`AppVisibility`): when a call is placed or answered in the app, on the screen over the lock screen, or from the notification. The notification's Answer opens `IncomingCallActivity`, which answers while visible; a broadcast would answer without the microphone. Android 14 also requires `CallStyle.forOngoingCall` notifications (which carry no `fullScreenIntent`) to be posted only through `Service.startForeground()`, never through `NotificationManager.notify()`, and requires every `startForegroundService()` call to invoke `startForeground()` before stopping. `CallNotificationManager` and `CallForegroundService` enforce both rules.
4. **Android 14 full-screen intent gate:** Starting with API 34, `USE_FULL_SCREEN_INTENT` is only granted automatically to apps Google Play classifies as calling or alarm apps. Side-loaded builds and unapproved apps must check `NotificationManager.canUseFullScreenIntent()` and direct the user to `Settings.ACTION_MANAGE_APP_USE_FULL_SCREEN_INTENT`. `AndroidPermissionsAdapter` reports `fullScreenIntentGranted` and provides `openFullScreenIntentSettings()`.
5. **Android notification denial and background restriction policy:** If the user denies `POST_NOTIFICATIONS` on Android 13+, disables app notifications in Settings, or mutes the `neopbx_incoming_calls_silent` channel, `CallForegroundService` still enters `phoneCall` foreground state without crashing, while Android suppresses the heads-up banner and `fullScreenIntent`. `AndroidPermissionsAdapter` checks `POST_NOTIFICATIONS`, `NotificationManager.areNotificationsEnabled()` and the incoming channel importance together. Google Play restricts `REQUEST_IGNORE_BATTERY_OPTIMIZATIONS` direct dialogs, so the plugin checks both `!PowerManager.isIgnoringBatteryOptimizations(packageName)` and `ActivityManager.isBackgroundRestricted()` and opens `Settings.ACTION_IGNORE_BATTERY_OPTIMIZATION_SETTINGS`.
6. **Android optional Firebase Messaging:** Without a Google account there is no `google-services.json`. `android/build.gradle.kts` checks whether the host app provides `google-services.json` (or `-PneopbxEnableFcm=true`). When absent, `firebase-messaging` is excluded from dependencies, `TelecomFirebaseMessagingService` is omitted from the merged manifest, `PlatformPushBackend.isCompiledIn` returns `false`, and `simulatePush` still runs the same parser and `TelecomCoordinator.handlePushPayload` path. Firebase's service and the debug build's test entry both call `TelecomRuntime.handlePushData`: it rings or ends the call at once, then starts the host app's Flutter engine through `TelecomRuntime.backgroundEngineStarter` when no Dart listens. The parser takes the relay's kinds (`incoming_call`, `ended_elsewhere`, `message`, `voicemail`) and drops a kind it does not know. The last configuration Dart gave (with the provisional caller name in the person's language and the relay ids of the signed-in phone systems, `pushServerIds`) is kept in the plugin's shared preferences for a push that starts the process. A wake whose server id is not in that list rings nothing and starts no Dart; a configuration without the list keeps the last one.

## Permissions

### Android

| Permission | Kind | Since | Why it is needed |
|---|---|---|---|
| `MANAGE_OWN_CALLS` | Normal | API 26 | Registers a self-managed `ConnectionService` and authorizes `FOREGROUND_SERVICE_TYPE_PHONE_CALL`. |
| `FOREGROUND_SERVICE` | Normal | API 28 | Runs `CallForegroundService` while a call rings or is active. |
| `FOREGROUND_SERVICE_PHONE_CALL` | Normal | API 34 | Required for `android:foregroundServiceType="phoneCall"`. |
| `FOREGROUND_SERVICE_MICROPHONE` | Normal | API 34 | Required for the `microphone` type, which keeps the call's microphone in the background. |
| `VIBRATE` | Normal | API 1 | The ringer vibrates for an incoming call as the phone is set to. |
| `POST_NOTIFICATIONS` | Runtime | API 33 | Shows incoming and ongoing `CallStyle` notifications. |
| `USE_FULL_SCREEN_INTENT` | Special app access on API 34+ | API 29 / 34 | Displays `IncomingCallActivity` over a locked screen when a call rings. |
| `BLUETOOTH` (`maxSdkVersion="30"`) | Normal | API 1 to 30 | Routes call audio to Bluetooth headsets on Android 9 to 11. |
| `BLUETOOTH_CONNECT` | Runtime | API 31 | Reads connected Bluetooth headset names and routes voice audio to them on Android 12+. |
| `MODIFY_AUDIO_SETTINGS` | Normal | API 1 | Sets `MODE_IN_COMMUNICATION` and selects communication audio devices. |
| `WAKE_LOCK` | Normal | API 1 | Acquires `PROXIMITY_SCREEN_OFF_WAKE_LOCK` during earpiece calls, and a partial wake lock and a Wi-Fi lock while a call rings or runs. |

`READ_PHONE_STATE` and `CALL_LOG` are not requested because self-managed `ConnectionService` does not need them.

### iOS

| Info.plist / capability | Kind | Why it is needed |
|---|---|---|
| `UIBackgroundModes`: `voip`, `audio` | Info.plist | Lets PushKit wake the app for incoming VoIP pushes and keeps call audio running in the background. |
| `NSMicrophoneUsageDescription` | Runtime prompt | Required by iOS when voice call audio captures the microphone. |
| User notifications (`UNUserNotificationCenter`) | Runtime prompt | Shows alert notifications (missed calls, chat messages) and registers the standard APNs alert token. |

## What to do when Apple and Google accounts exist

No Apple or Google developer accounts exist for NeoStack Systems yet (decision P60). On the day they exist, complete these steps in the app shell (`apps/mobile`) and the push relay without rewriting this plugin:

### Apple (iOS)

1. Register App ID `org.neopbx.app` in Apple Developer under the NeoStack Systems team.
2. Enable the **Push Notifications** capability on `org.neopbx.app` and create an APNs key (`.p8`, for alert pushes) and a VoIP Services certificate or APNs token key for the push relay. Store keys in the vault, never in the repository.
3. Add `aps-environment` (`development` or `production`) to the host app's `.entitlements` file and configure Xcode signing team ID and provisioning profiles via CI secrets or local untracked `.xcconfig` files.
4. Confirm `Info.plist` keeps `UIBackgroundModes` with `voip` and `audio`.
5. Request Apple's **CarPlay Calling** entitlement (`com.apple.developer.carplay-calling`) for `org.neopbx.app`. Once approved, enable it behind a build setting in `mobile-car-video` and wire `CPTemplateApplicationSceneDelegate` to `TelecomRuntime.shared.carPlayBrowsingDelegate`.
6. Test end-to-end VoIP push delivery on a physical iPhone (locked screen, app terminated, `ended_elsewhere`, already-gone call, Bluetooth headset, CarPlay).

### Google (Android)

1. Create a Firebase project under the NeoStack Systems Google account and register Android app `org.neopbx.app`.
2. Download `google-services.json` and supply it outside git (for example from a CI secret into `apps/mobile/android/app/google-services.json`). Do not commit it.
3. `apps/mobile/android/app/build.gradle.kts` applies the Google Services Gradle plugin (`com.google.gms.google-services`) when `google-services.json` exists; this package then compiles `src/fcm/`, merges `TelecomFirebaseMessagingService` and reports `pushCompiledIn` as `true`.
4. Provide the Firebase service account key to the push relay (stored in the vault) so the relay can send high-priority FCM data messages (`priority: "high"`, data keys `handle`, `server_id`, `kind`).
5. In Google Play Console, declare `USE_FULL_SCREEN_INTENT` as a core calling app functionality so Android 14+ devices grant full-screen incoming call permission automatically on install.
6. Configure release keystore signing via CI environment variables or untracked `key.properties`.

## Building and testing

Regenerate Pigeon channel files after editing `pigeon/messages.dart`:

```sh
cd apps/mobile/packages/telecom
dart run pigeon --input pigeon/messages.dart
```

Run Dart analysis, Dart unit tests and example widget tests:

```sh
cd apps/mobile/packages/telecom
flutter pub get
flutter analyze
flutter test
cd example
flutter pub get
flutter analyze
flutter test
```

Run Android Kotlin unit tests, debug APK build and emulator instrumented tests:

```sh
cd apps/mobile/packages/telecom/example
flutter build apk --debug
cd android
./gradlew :telecom:testDebugUnitTest
./gradlew :app:connectedDebugAndroidTest
```

To verify the optional FCM source set compiles without committing `google-services.json`:

```sh
cd apps/mobile/packages/telecom/example/android
./gradlew :telecom:compileDebugKotlin -PneopbxEnableFcm=true
```

Run the unsigned iOS simulator build and Swift unit tests (macOS):

```sh
cd apps/mobile/packages/telecom/example
flutter build ios --simulator --no-codesign
cd ios
xcodebuild test -workspace Runner.xcworkspace -scheme Runner \
  -destination 'platform=iOS Simulator,name=iPhone 16' CODE_SIGNING_ALLOWED=NO
```

CI runs the Android suite (`mobile-telecom-android`) and the iOS suite (`mobile-telecom-ios`) in `.github/workflows/ci.yml` whenever `apps/mobile/packages/telecom` changes in a pull request, plus on nightly runs and runs by hand. A merge to main runs the Android suite only.
