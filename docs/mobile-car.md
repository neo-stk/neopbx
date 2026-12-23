# The phone app in the car: Android Auto and CarPlay

The car package (`apps/mobile/packages/car`, `neopbx_car`) puts the phone system on the car's screen: favourites, the team with presence, recent calls, voicemail, conference rooms and today's meetings, status, queues and the phone system in use, and the call in progress. One wiring file in the app (`apps/mobile/lib/features/car/car_wiring.dart`) feeds it from the app's own data and does what the driver asks. This page says what the platforms allow, what NeoPBX does with it, and how it is built and tested.

## What the platforms allow

Read from Google's and Apple's documentation in December 2026 (sources at the end of this page): Android for Cars (communication apps, calling, notification messaging, the Car App Library 1.7 templates and their limits, the app quality guidelines, the Desktop Head Unit) and Apple's CarPlay Developer Guide of October 2026.

### Android Auto

- **Calling apps are a category of their own** (`androidx.car.app.category.CALLING`, Car App Library 1.4 and later). They may use the list, grid, tab, sectioned item, pane, message and sign-in templates. Google marks calling as beta: such apps may go to Google Play's internal and closed testing tracks only, and need Google's early access for open testing and production.
- **The call itself is Android Auto's.** Google's calling page: "While a call is ongoing, Android Auto automatically displays its in-call view for the duration of the call, replacing your app's templated screens." That view shows what Telecom reports about the call: the name, answer and decline, mute, the keypad, hang up, hold when the call can be held, and the steering wheel's buttons; the app's own screens are not reachable until the call ends. The quality rule CF-2 asks for a call's name and icon, the people of a meeting and mute. It gets the call from Telecom. Google's calling guide asks for the Jetpack Core-Telecom library (`CallsManager.addCall` with the remote-surface callbacks for answer, disconnect, hold and resume), used for every call, not only while a car is connected (quality rule CF-1 to CF-3).
- **The app's own screens** list people, calls and anything else to start a call from. A task may take at most five templates; the last one of a full task must be a pane, message or similar. Refreshing the same template with the same kind of content does not count, but a host throttles an app that refreshes in quick succession. Lists are cut to the car's limit (`ConstraintManager.CONTENT_LIMIT_TYPE_LIST`, often 6 on small screens, at most 12 here).
- **No typing while driving.** The search template's keyboard is off while the car moves; calling apps are not offered the search template among their templates. People are found by voice: "Call Hannah Becker with NeoPBX" through the assistant's call capability (`actions.intent.CREATE_CALL`) and the shortcuts the app publishes.
- **Messages** come through the phone's notifications: a `MessagingStyle` notification with a reply action (`SEMANTIC_ACTION_REPLY`, one `RemoteInput`, `setShowsUserInterface(false)`) and a mark-as-read action (`SEMANTIC_ACTION_MARK_AS_READ`). Android Auto reads them aloud and sends the spoken reply back. Nothing is shown to read. A templated messaging experience exists too and is also beta.
- **Locked phone and errors**: when the person must use the phone, the car says only to do so when it is safe (rule VI-1).
- **Testing**: the Desktop Head Unit (DHU) emulates a head unit on the computer, but it talks to the Android Auto app on the phone, which on Android 10 and later must come from Google Play with a signed-in Google account. The Car App Library ships a test host (`androidx.car.app:app-testing`) for templates and screens in unit tests.

### CarPlay

- **Entitlement**: a communication app needs `com.apple.developer.carplay-communication` (iOS 14 and later), granted by Apple on request for the developer account. The Xcode Simulator's CarPlay window also needs a provisioning profile that carries it; the CarPlay Simulator app needs a real iPhone.
- **Templates for communication apps**: action sheet, alert, grid, list, tab bar, contact, information, and since iOS 17 now playing; voice control from iOS 27. No keypad of the app's own and no search. At most five templates deep; tab bars take up to five tabs; some cars cut every list to 12 rows.
- **Calls** are CallKit's: CarPlay shows incoming and running calls with answer, decline, mute, keypad, hold and swap, and the steering wheel works, with or without the entitlement. A VoIP app must support CallKit and Siri's `INStartCallIntent`.
- **Messages** in CarPlay need the three SiriKit messaging intents (`INSendMessageIntent`, `INSearchForMessagesIntent`, `INSetMessageAttributeIntent`) and notifications in a category with `allowInCarPlay`; message text is never shown on the car's screen.
- **Rules**: never ask the driver to pick up the iPhone; every flow must work without it; nothing unrelated to the task (settings, account setup) on the car.

## What follows for NeoPBX

| | Android Auto | CarPlay |
|---|---|---|
| Category | Calling (`androidx.car.app.category.CALLING`), notifications (`<uses name="notification"/>`) | Communication, built behind `NEOPBX_ENABLE_CARPLAY` |
| Answer, decline, end, mute, keypad, steering wheel | Android Auto's in-call view from Telecom. The app's incoming-call row and call screen are in the model but hidden while the call runs | CallKit, without an entitlement |
| Hold and swap | Android Auto's in-call view, through Telecom: every NeoPBX call says it can be held (`CAPABILITY_HOLD`, `CAPABILITY_SUPPORT_HOLD`), and switching between two calls holds one and resumes the other (`onHold`, `onUnhold`) | CallKit, and the app's call screen |
| Merge two calls | Not offered: it needs a Telecom conference (`CAPABILITY_MERGE_CONFERENCE` and `ConnectionService.onConference`), which the telecom package does not make (#979) | CallKit groups calls; the app's call screen has no merge |
| Transfer, add someone | Not reachable while driving: Android Auto's view has neither, and the app's call screen is hidden during the call. On the phone's call screen when parked; the Assistant has no transfer | The app's call screen (the CarPlay app stays reachable during a call) |
| Favourites, team with presence, recent calls, contacts | Lists, missed calls on top | Lists in tabs |
| Voice | Assistant shortcuts for favourites, the team and the phonebook | Siri `INStartCallIntent` and donated contacts |
| Conference rooms, meetings, Discord channels | Lists, joined with one tap | Same |
| Voicemail | Play over the car, call back, mark heard, delete | Same |
| Messages | Read aloud and answered by voice through the chat notifications | Not yet: needs the SiriKit messaging intents in an Intents extension, which needs the Apple account (#741) |
| Status, queues, phone systems | Lists | Same |
| Dial pad | None: the in-call view has the keypad for a running call | None: Apple has no keypad template for apps |

## Decisions

- **Dart builds the screens, the platforms draw them.** The package turns a plain `CarState` into a `CarModel`: screens with sections of rows, one-sentence notices and panes with two buttons. Android Auto draws it with `TabTemplate`, `ListTemplate`, `PaneTemplate` and `MessageTemplate`; CarPlay with `CPTabBarTemplate`, `CPListTemplate` and its empty list text. A row carries an action id (a `CarCommand` such as `call|201|Jonas%20Weber`) or the id of the screen it opens. No text is made natively, so all 26 languages come from the product's language files (`mobile.car.*`) and both platforms show the same thing.
- **Only what the car was given comes back.** The bridge passes on an action id only when it is in the model the car shows, and nothing while the phone is locked or signed out; voice calls are resolved against the people the app donated.
- **Four tabs**: Favourites (with the call in progress and a meeting that starts within 15 minutes on top), Recent (missed on top), Voicemail, More (team, contacts, meetings and rooms, status, queues, phone system). Every task takes at most three screens.
- **Lists are cut to the car's limit**, at most 12 rows; a person with several numbers opens their numbers.
- **Refreshes are coalesced** (#740): the bridge pushes a busy model at most once a second; locking, signing out, a notice and the call changing go at once, and an unchanged model is not sent again.
- **Lists load only while a car is connected.** Without a car the app hands over only whether the car may show anything.
- **Conference rooms**: a room is joined by calling its number. The server never tells anyone a room's PIN, so the car offers a room only when the call asks no PIN (the room has no PIN at all, or the person is one of its moderators, who join without one); other rooms, also those with only a moderator's PIN, say "Needs a PIN". **Meetings** are today's meetings the person organises or is invited to (`GET /api/meetings`, and with `scope=invited`); the car joins them by the server calling the person's own extension (`POST /api/meetings/{id}/join-by-phone`), into the lobby when the meeting has one. Without an extension of their own, meetings say "Not by phone" (#939). The rooms the person moderates come from `GET /api/me/conference-rooms`, which needs no permission; the others from the room list, which needs `conference.view`. **Discord channels** the phone system connects are listed under Meetings and rooms and called by their number; the phone system asks only callers from outside for a channel's PIN, so a channel with a PIN is offered too, and the list needs `discord.view` (#945).
- **Voicemail plays over the car** as spoken media (usage media, content speech, transient focus): Android Auto and CarPlay send media to the car's speakers, and without a car it comes out of the phone's speaker. The car leaves Telecom's communication route alone: it steers call audio only, and a route set outside a call would follow the next call. A call that comes in pauses the message (#967).
- **Notices**: locked, signed out, no network, the phone system not answering, no microphone: one sentence each, worded to act "when you are parked" and never "on your phone" (Apple's rule 2).
- **Privacy**: the car gets names, numbers, times and lengths; never message text, transcripts or recordings. A locked phone (before the first unlock, or the app lock) gets one sentence and nothing else; the chat notifications in the car follow the app's "hide previews" setting, which leaves nothing to read aloud.
- **Telecom stays as it is for now.** The telecom package uses a self-managed `ConnectionService`. Core-Telecom runs a `ConnectionService` itself up to Android 13 and Telecom's transactional calls from Android 14; Google's calling guide asks for Core-Telecom and its remote-surface callbacks. Moving the telecom package is other work's ground and needs a phone with Android Auto to verify (#938).
- **Proof without a head unit.** The DHU needs the Android Auto app from Google Play signed in to a Google account, which CI does not have (P60). So: the templates are tested with the Car App Library's test host (Robolectric), and the whole path from a tap in the car's model through the plugin, Dart, the app, the call engine, Asterisk and the phone farm runs on an emulator in CI, driven by a test host in the plugin's debug source set (`CarTestHost`: a release build has no class of it, which CI checks) the same way Android Auto's session and a row's click listener drive it.

## What the car and voice may do

A call is placed only when the person asked for it on a screen or the platform vouches for the request (#980):

- **A row tapped on the car's screen.** The bridge takes only action ids of the model the car shows, and none while the phone is locked or signed out.
- **Android Auto's session.** Only hosts on the Car App Library's allowlist may bind the car service, in debug builds too (`NeoPbxCarAppService`): Android Auto, which the Desktop Head Unit goes through, and Android Automotive's host. Call intents sent into the session (the car's call button, the Assistant in the car, `tel:` from the car) come from that host.
- **The app's own shortcuts.** Each shortcut the app publishes for the Assistant and the launcher carries a random token of the install (`CarContactShortcuts`). Android returns a shortcut's intent only to the app that published it; the launcher and the Assistant start it without reading it, so no other app can copy the token. A `neopbx://call` with the token was started from one of these shortcuts.
- **Siri.** On iOS calls come only as `INStartCallIntent` from the system. The app takes no call URL: `neopbx://` opens only enrolment and invitation links, and Flutter's deep linking is off.

Every other request opens the app on the dial pad with the person's number and the Call button, and places nothing. This includes a `neopbx://call` from another app on Android and the Assistant's call through the static capability in `neopbx_car_shortcuts.xml` for a name that has no shortcut: Android does not tell the app who sent a link (`getReferrer` can be set by the sender, and `getLaunchedFromPackage` names only senders that share their identity), so those two cannot be told apart and are both treated as untrusted.

A voice call that starts the app (the car or the Assistant while the app is closed) waits up to five seconds for the app to read its phone systems and its app lock, then is placed, or is dropped while the car says why: signed out or locked (#981). The app lock is read from its setting, so it also holds when a car starts the app in the background without a screen.

## How it works

```
the app's providers ──carStateProvider──▶ CarState ──buildCarModel──▶ CarModel ──Pigeon──▶ CarDataStore (Kotlin) / CarDataStore (Swift)
                                                                                              │
Android Auto session (CarRootScreen, CarModelScreen)   CarPlay scene (CPTabBarTemplate, CPListTemplate)
                                                                                              │ action id of a tapped row
CarService.handle(CarCommand) ◀── bridge.commands ◀── only ids in the model shown ◀───────────┘
```

- `packages/car/lib/src/state.dart`: `CarState` and its records (people, calls, voicemail, rooms, meetings, status, queues, phone systems, the call).
- `screens.dart`: `buildCarModel` and the screen ids (`CarScreenIds`). `commands.dart`: the sealed `CarCommand` and its action ids. `distraction.dart`: `CarLimits` and `sanitizeCarModel`. `strings.dart`: `CarText` (the keys under `mobile.car`) with English and German inline.
- `car_bridge.dart`: `PlatformCarBridge` (Pigeon, coalescing, the action filter); `fake_car_bridge.dart` for the app's tests.
- Android: `CarScreens.kt` draws the model; `NeoPbxCarSession.kt` reports the car and starts the app's engine through `CarRuntime.backgroundEngineStarter` (set in `NeoPbxApplication`) when the car connects while the app is closed; `NeopbxCarPlugin.kt`, `CarDataStore.kt`, `CarVoiceIntentParser.kt` and `CarContactShortcuts.kt` for voice.
- iOS: `CarPlaySceneCoordinator.swift` and `CarPlayTemplateBuilder.swift` draw the model; `SiriCallIntentHandler.swift` resolves "Call … with NeoPBX".
- Pictures (#1101): a colleague's 96 px profile picture goes with their row in favourites, the team and recent calls, and both platforms draw it round in place of the row's icon (`CarPictures` in `CarScreens.kt`; `roundPicture` in `CarPlayTemplateBuilder.swift`, drawn at `CPListItem.maximumImageSize` with the car screen's scale from `carTraitCollection`, so CarPlay scales nothing); the text still says the presence or the kind of call. The app loads pictures for the favourites and the latest calls, as many as a car list shows; the team list uses those already loaded. Phonebook contacts have none.
- The app: `lib/features/car/car_wiring.dart` (`carStateProvider`, `CarService`, `carStringsFor`); `main.dart` listens to `carServiceProvider`; the Android manifest picks the car package's `automotive_app_desc` (template and notification) and adds the `neopbx://call` filter and shortcuts to `MainActivity`.

## Building and testing

```sh
# Package: Dart tests (screens, commands, limits, texts, bridge)
cd apps/mobile/packages/car && flutter test

# Kotlin: the templates with the Car App Library's test host
cd example && flutter build apk --debug && cd android && ./gradlew :neopbx_car:testDebugUnitTest

# The app: the wiring with the app's fakes
cd apps/mobile && flutter test test/features/car

# End to end on an emulator with the test stack (CI job "mobile car end to end (Android)")
apps/mobile/tool/ci_android_car.sh
```

The end-to-end test (`apps/mobile/integration_test/car_test.dart`) signs in on the emulator, connects the car and from the car's model: calls Jonas Weber (farm phone B) with ring-back and two-way audio checked by frequency, mutes and hangs up; answers a call from phone B and checks the audio; joins conference room 851 and finds the phone in the server's participant list (and that room 850 is offered to its moderator without a PIN); plays the newest voicemail from the car and hears it on the emulator's speaker, then stops it from the car. The test host only sends the model's action ids: it proves the model, the app and the call path, not what a driver can tap in Android Auto's own call view (#979).

To try Android Auto on a real phone: install a debug build, enable Android Auto's developer mode, start the head unit server, `adb forward tcp:5277 tcp:5277` and run `desktop-head-unit` from the SDK's `extras/google/auto`.

### CarPlay in the app

The app's iOS project (`apps/mobile/ios`) has the same switch as the example: `Flutter/CarPlay.xcconfig` sets `NEOPBX_ENABLE_CARPLAY = 0`; with `1` the build uses `Runner/Info-CarPlay.plist` (the CarPlay scene, Siri's `INStartCallIntent`), `Runner/Runner-CarPlay.entitlements` (the two entitlement keys only) and compiles the CarPlay sources of the car package into the app, and `AppDelegate` and `SceneDelegate` install the scene and Siri. `test/features/car/car_ios_plist_test.dart` keeps `Info-CarPlay.plist` equal to `Info.plist` plus those keys, so a change to one is made to both. The CI job "phone app (ios)" checks that the normal build has no CarPlay scene and links neither CarPlay nor Intents, and builds the app with CarPlay on.

```sh
cd apps/mobile/ios
xcodebuild -workspace Runner.xcworkspace -scheme Runner -configuration Debug \
  -sdk iphonesimulator CODE_SIGNING_ALLOWED=NO NEOPBX_ENABLE_CARPLAY=1 build
```

### CarPlay in the Simulator

```sh
cd apps/mobile/packages/car/example/ios
xcodebuild -workspace Runner.xcworkspace -scheme Runner -configuration Debug \
  -sdk iphonesimulator CODE_SIGNING_ALLOWED=NO NEOPBX_ENABLE_CARPLAY=1 build
```

Then I/O > External Displays > CarPlay in the Simulator. Without a provisioning profile that carries the CarPlay entitlement the app does not appear there; the unit tests (`RunnerTests`) check the templates instead.

## What the owner must do

### For CarPlay (Apple)

1. Enrol NeoStack Systems in the Apple Developer Program and register the App ID `org.neopbx.app`.
2. Request the CarPlay communication entitlement at https://developer.apple.com/carplay, accept the CarPlay Entitlement Addendum, and describe NeoPBX as a VoIP calling app with CallKit, SiriKit `INStartCallIntent`, lists of colleagues, calls, voicemail and meetings.
3. When Apple grants it: enable CarPlay communication and Siri on the App ID, make development and distribution profiles with them, and build the app with `NEOPBX_ENABLE_CARPLAY = 1` (in `apps/mobile/ios/Flutter/CarPlay.xcconfig` for the release configuration, or on the `xcodebuild` line) (the entitlements file `Runner-CarPlay.entitlements` holds only the two keys; no team id is committed).
4. For messages in CarPlay, an Intents extension with the SiriKit messaging intents and an App Group (#741).

### For Android Auto (Google Play)

1. Register NeoStack Systems on Google Play with the application id `org.neopbx.app`.
2. Opt in to Android Auto under Release, Setup, Advanced settings, Form factors.
3. Publish to the internal or closed testing track only (calling is beta), and ask for early access for production through Google's form.
4. Before that, check on a phone with Android Auto and the DHU that calls appear in Android Auto's in-call view (#938).

## Sources

- Google, Build calling experiences for Android Auto: https://developer.android.com/training/cars/communication/calling
- Google, Communication apps for cars: https://developer.android.com/training/cars/communication
- Google, Extend messaging notifications to Android Auto: https://developer.android.com/training/cars/communication/notification-messaging
- Google, Use the Android for Cars App Library: https://developer.android.com/training/cars/apps
- Google, Template restrictions: https://developer.android.com/training/cars/apps/library/template-restrictions
- Google, Android app quality for cars: https://developer.android.com/docs/quality-guidelines/car-app-quality
- Google, Communications apps (design): https://developer.android.com/design/ui/cars/guides/app-types/communications
- Google, Core-Telecom for calling apps, remote surfaces: https://developer.android.com/develop/connectivity/telecom/voip-app/telecom
- Google, Test with the Desktop Head Unit: https://developer.android.com/training/cars/testing/dhu
- Google, Car App Library releases: https://developer.android.com/jetpack/androidx/releases/car-app
- Google, SearchTemplate: https://developer.android.com/reference/androidx/car/app/model/SearchTemplate
- Apple, CarPlay Developer Guide (October 2026): https://developer.apple.com/download/files/CarPlay-Developer-Guide.pdf
- Apple, CarPlay entitlements: https://developer.apple.com/documentation/carplay/requesting-carplay-entitlements
- Apple, CarPlay framework: https://developer.apple.com/documentation/carplay
