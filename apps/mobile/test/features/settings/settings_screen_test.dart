import 'dart:async';
import 'dart:convert';

import 'package:flutter/foundation.dart' show TargetPlatform, defaultTargetPlatform;
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:neopbx/app/providers.dart';
import 'package:neopbx/app/router.dart';
import 'package:neopbx/core/api/app_session.dart';
import 'package:neopbx/core/api/generated/neopbx_api.g.dart' show AppSession;
import 'package:neopbx/core/api/server_address.dart';
import 'package:neopbx/core/licences.dart';
import 'package:neopbx/core/phone_systems/phone_system.dart';
import 'package:neopbx/core/phone_systems/phone_systems_repository.dart';
import 'package:neopbx/core/platform/app_permissions.dart';
import 'package:neopbx/core/platform/app_security.dart';
import 'package:neopbx/core/platform/desktop_window.dart';
import 'package:neopbx/core/platform/diagnostics_exporter.dart';
import 'package:neopbx/core/storage/stores.dart';
import 'package:neopbx/design/widgets/buttons.dart';
import 'package:neopbx/features/calls/call_providers.dart';
import 'package:neopbx/features/chat/chat_notifications.dart';
import 'package:neopbx/features/chat/chat_providers.dart';
import 'package:neopbx/features/chat/chat_repository.dart';
import 'package:neopbx/features/desktop/desktop_integration.dart';
import 'package:neopbx/features/desktop/desktop_providers.dart';
import 'package:neopbx/features/desktop/strip/strip_state.dart';
import 'package:neopbx/features/push/push_providers.dart';
import 'package:neopbx/features/settings/account_security_repository.dart';
import 'package:neopbx/features/settings/call_audio_service.dart';
import 'package:neopbx/features/settings/settings_providers.dart';
import 'package:neopbx/features/settings/settings_screen.dart';
import 'package:neopbx/features/sign_in/sign_in_controller.dart';

import '../../support/harness.dart';
import '../../support/settings.dart';

final _secondSystem = PhoneSystem(
  id: 'kanzlei',
  address: ServerAddress.parse('pbx.kanzlei.example').$1!,
  name: 'Kanzlei Voss & Partner',
  version: '0.0.95',
  username: 'clara',
  displayName: 'Clara Fernhill',
  extension: '31',
  signedIn: true,
);

/// A keyring that refuses to delete a session (a dismissed unlock prompt).
class _RefusingDeletes extends MemorySecretStore {
  _RefusingDeletes(super.values);

  bool refuse = true;

  @override
  Future<void> delete(String key) async {
    if (refuse && key.startsWith('session.')) throw StateError('unlock prompt dismissed');
    await super.delete(key);
  }
}

void main() {
  // #1834: the person's sign-out during a call waits for its end; Settings says so and offers to take it back
  testWidgets('a sign-out during a call shows that it waits, and Stay signed in takes it back', (tester) async {
    final container = await pumpApp(tester);
    container.read(systemsInCallProvider.notifier).set({'fernhill'});
    await tester.tap(find.bySemanticsLabel('Settings'));
    await tester.pumpAndSettle();
    await tester.tap(find.widgetWithText(NeoButton, 'Sign out').first);
    await tester.pumpAndSettle();
    expect(container.read(phoneSystemsProvider).value!.byId('fernhill')!.signedIn, isTrue);
    expect(find.text('Signs out when the call ends.'), findsOneWidget);
    await tester.tap(find.widgetWithText(NeoButton, 'Stay signed in'));
    await tester.pumpAndSettle();
    expect(find.text('Signs out when the call ends.'), findsNothing);
    expect(container.read(pendingSignOutsProvider), isEmpty);
    expect(find.widgetWithText(NeoButton, 'Sign out'), findsWidgets);
  });

  testWidgets('a sign-out the keyring would not delete: signed out, and the row says it is tried again', (
    tester,
  ) async {
    final (_, stored) = storesWith([fernhill()]);
    final keyring = _RefusingDeletes(stored.values);
    final container = await pumpApp(tester, overrides: [secretStoreProvider.overrideWithValue(keyring)]);
    await tester.tap(find.bySemanticsLabel('Settings'));
    await tester.pumpAndSettle();

    await tester.tap(find.widgetWithText(NeoButton, 'Sign out').first);
    // The server's sign-out goes out on the real clock, the app's own steps
    // on the test's.
    bool signedIn() => container.read(phoneSystemsProvider).value!.byId('fernhill')!.signedIn;
    for (var i = 0; i < 100 && signedIn(); i++) {
      await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 20)));
      await tester.pump();
    }
    await tester.pumpAndSettle();
    expect(container.read(phoneSystemsProvider).value!.byId('fernhill')!.signedIn, isFalse);
    expect(find.text('Sign in again'), findsOneWidget);
    const notice = 'Signed out. The saved sign-in could not be deleted from this device yet. NeoPBX tries again.';
    expect(find.text(notice), findsOneWidget);
    expect(keyring.values[fernhill().sessionKey], isNotNull);

    keyring.refuse = false;
    await container.read(phoneSystemsRepositoryProvider).retryDeletes();
    await tester.pumpAndSettle();
    expect(find.text(notice), findsNothing);
    expect(keyring.values[fernhill().sessionKey], isNull);
  });

  testWidgets('phone systems can be renamed, reordered and removed with per-system data cleanup', (tester) async {
    final container = await pumpApp(tester, systems: [fernhill(), _secondSystem]);
    final prefs = container.read(preferencesProvider);
    await prefs.setString('system.kanzlei.draft', 'secret');
    await PhoneSystemsController.registerSystemKey(prefs, 'kanzlei', 'system.kanzlei.draft');

    await tester.tap(find.bySemanticsLabel('Settings'));
    await tester.pumpAndSettle();

    // Rename Fernhill IT on this phone.
    await tester.tap(find.text('Rename').first);
    await tester.pumpAndSettle();
    await tester.enterText(find.byKey(const Key('rename-system-field')), 'Fernhill Office');
    await tester.tap(find.text('Save'));
    await tester.pumpAndSettle();
    expect(container.read(phoneSystemsProvider).value!.byId('fernhill')!.name, 'Fernhill Office');

    // Reorder: move first system down.
    await tester.tap(find.text('Move down').first);
    await tester.pumpAndSettle();
    expect(container.read(phoneSystemsProvider).value!.systems.map((s) => s.id), ['kanzlei', 'fernhill']);

    // Remove Kanzlei with confirmation and check its local key is wiped.
    await tester.tap(find.text('Remove from this phone').first);
    await tester.pumpAndSettle();
    await tester.tap(find.text('Remove from this phone').last);
    await tester.pumpAndSettle();
    expect(await prefs.getString('system.kanzlei.draft'), isNull);
    expect(container.read(phoneSystemsProvider).value!.systems.map((s) => s.id), ['fernhill']);
  });

  // Without the phone system the app has no screen to hang up on (#2598)
  testWidgets('a phone system with an emergency call up is not removed, also when the call starts at the question', (
    tester,
  ) async {
    var up = true;
    final container = await pumpApp(
      tester,
      systems: [fernhill(), _secondSystem],
      overrides: [emergencyUpProvider.overrideWithValue((id) => up && id == 'fernhill')],
    );
    List<String> systems() => [for (final s in container.read(phoneSystemsProvider).value!.systems) s.id];
    final said = find.text('An emergency call is up. Hang up first.');
    await tester.tap(find.bySemanticsLabel('Settings'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Remove from this phone').first);
    await tester.pumpAndSettle();
    expect(said, findsOneWidget);
    await tester.tap(find.widgetWithText(NeoButton, 'Close'));
    await tester.pumpAndSettle();

    up = false;
    await tester.tap(find.text('Remove from this phone').first);
    await tester.pumpAndSettle();
    expect(said, findsNothing);
    up = true;
    await tester.tap(find.text('Remove from this phone').last);
    await tester.pumpAndSettle();
    expect(said, findsOneWidget);
    expect(systems(), ['fernhill', 'kanzlei']);
  });

  testWidgets('calls section persists toggles, ring tone, audio route and runs audio test', (tester) async {
    final audio = FakeCallAudioService();
    addTearDown(audio.dispose);
    final container = await pumpApp(tester, callAudioService: audio);

    await tester.tap(find.bySemanticsLabel('Settings'));
    await tester.pumpAndSettle();

    // Pick Bright ring tone and preview it.
    await tester.scrollUntilVisible(find.text('Ring tone'), 200);
    await tester.tap(find.text('Ring tone'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Bright'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Play the ring tone'));
    await tester.pumpAndSettle();
    expect(audio.previewedRingTones, [RingToneChoice.bright]);
    await tester.tap(find.text('Done'));
    await tester.pumpAndSettle();
    expect(audio.playingRingTone, isNull);
    expect(container.read(callSettingsProvider).value!.ringTone, RingToneChoice.bright);

    // Toggle vibration and noise suppression.
    await tester.scrollUntilVisible(find.text('Vibration'), 200);
    await tester.tap(find.text('Vibration'));
    await tester.pumpAndSettle();
    expect(container.read(callSettingsProvider).value!.vibration, isFalse);

    await tester.scrollUntilVisible(find.text('Test the microphone'), 200);
    await tester.tap(find.text('Test the microphone'));
    await tester.pump(const Duration(milliseconds: 250));
    expect(audio.micTestActive, isTrue);
    expect(find.byKey(const Key('audio-level-meter')), findsOneWidget);
    await tester.tap(find.text('Stop'));
    await tester.pumpAndSettle();
    expect(audio.micTestActive, isFalse);
    expect(find.text('Test the microphone'), findsOneWidget);

    await tester.tap(find.text('Play a test sound'));
    await tester.pumpAndSettle();
    expect(audio.playingTestTone, isTrue);
    await tester.tap(find.text('Stop'));
    await tester.pumpAndSettle();
    expect(audio.playingTestTone, isFalse);
  });

  testWidgets('on a computer Settings says computer and leaves out what only a phone has (#1263)', (tester) async {
    final container = await pumpApp(tester, size: const Size(416, 900));
    container.read(routerProvider).go('/settings');
    await tester.pumpAndSettle();
    final linux = defaultTargetPlatform == TargetPlatform.linux;
    await openSettingsTopic(tester, 'security');
    expect(find.text('Sign out of this computer'), findsOneWidget);
    expect(find.text('Sign out of this phone'), findsNothing);
    expect(find.text('Show calls in the phone’s own call list'), findsNothing, reason: 'a computer has no call list');
    expect(find.text('App lock'), linux ? findsNothing : findsOneWidget, reason: 'Linux has no system lock');
    if (!linux) {
      expect(find.textContaining('Windows Hello'), findsOneWidget);
    }
    expect(find.textContaining('fingerprint'), findsNothing);
    expect(find.text('Calls when the app is closed', skipOffstage: false), findsNothing, reason: 'no push (#1194)');
  }, variant: const TargetPlatformVariant({TargetPlatform.linux, TargetPlatform.windows}));

  testWidgets('a phone keeps its own wording and the call list switch', (tester) async {
    final container = await pumpApp(tester);
    container.read(routerProvider).go('/settings');
    await tester.pumpAndSettle();
    await tester.scrollUntilVisible(find.text('Sign out of this phone'), 200);
    expect(find.text('Sign out of this computer'), findsNothing);
    await tester.scrollUntilVisible(find.text('Show calls in the phone’s own call list'), -200);
    expect(find.text('Calls when the app is closed', skipOffstage: false), findsOneWidget);
  });

  testWidgets('notifications show system permission state and keep incoming calls always on', (tester) async {
    final perms = FakeAppPermissions(notifications: PermissionState.denied);
    final container = await pumpApp(tester, appPermissions: perms);

    await tester.tap(find.bySemanticsLabel('Settings'));
    await tester.pumpAndSettle();

    await tester.scrollUntilVisible(find.text('Open phone settings'), 200);
    await tester.ensureVisible(find.text('Open phone settings'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Open phone settings'));
    await tester.pumpAndSettle();
    expect(perms.openedSettingsCount, 1);

    await tester.scrollUntilVisible(find.text('Messages'), 200);
    await tester.tap(find.text('Messages'));
    await tester.pumpAndSettle();
    expect(container.read(notificationSettingsProvider).value!.messages, isFalse);
    expect(container.read(notificationSettingsProvider).value!.incomingCalls, isTrue);
  });

  for (final available in [false, true]) {
    testWidgets(
      'notifications say calls arrive only while open in a build without push: push ${available ? 'on' : 'off'}',
      (tester) async {
        await pumpApp(tester, overrides: [pushAvailableProvider.overrideWith((ref) => Stream.value(available))]);
        await tester.tap(find.bySemanticsLabel('Settings'));
        await tester.pumpAndSettle();
        await tester.scrollUntilVisible(find.text('Messages'), 200);
        await tester.pumpAndSettle();
        const sentence = 'This build has no push service, so calls arrive only while NeoPBX is open.';
        expect(find.text(sentence), available ? findsNothing : findsOneWidget);
      },
    );
  }

  testWidgets('hiding notification previews persists and redacts chat notifications', (tester) async {
    final notifier = FakeChatLocalNotifier();
    addTearDown(notifier.dispose);
    final repo = FakeChatRepository.fernhill();
    addTearDown(repo.dispose);
    final container = await pumpApp(
      tester,
      overrides: [
        chatLocalNotifierProvider.overrideWithValue(notifier),
        chatSystemRepositoryProvider('fernhill').overrideWith((ref) async => repo),
      ],
    );

    // Off by default: notification carries sender and message text.
    final handler = container.read(chatNotificationHandlerProvider);
    await handler.handleIncomingWake(systemId: 'fernhill', conversationId: '1');
    expect(notifier.shown.length, 1);
    expect(notifier.shown.last.title, 'Jonas Weber');
    expect(notifier.shown.last.hidePreview, isFalse);

    // Turn on Hide sender and message text in Settings.
    await tester.tap(find.bySemanticsLabel('Settings'));
    await tester.pumpAndSettle();
    await tester.scrollUntilVisible(find.text('Hide sender and message text'), 200);
    await tester.ensureVisible(find.text('Hide sender and message text'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Hide sender and message text'));
    await tester.pumpAndSettle();

    expect(container.read(notificationSettingsProvider).value!.hideMessagePreview, isTrue);
    final raw = await container.read(preferencesProvider).getString(NotificationSettingsController.key);
    final decoded = jsonDecode(raw!) as Map<String, Object?>;
    expect(decoded['hide_message_preview'], isTrue);

    // Next wake hides sender and text and omits inline reply.
    await handler.handleIncomingWake(systemId: 'fernhill', conversationId: '1');
    expect(notifier.shown.length, 2);
    expect(notifier.shown.last.title, 'NeoPBX');
    expect(notifier.shown.last.body, 'New message');
    expect(notifier.shown.last.senderName, isEmpty);
    expect(notifier.shown.last.hidePreview, isTrue);
  });

  testWidgets('security enables app lock with biometrics, protects app switcher and locks after timeout', (
    tester,
  ) async {
    var clock = DateTime(2026, 12, 7, 10, 0);
    final bio = FakeBiometricAuthenticator();
    final shield = FakeAppSwitcherShield();
    final container = await pumpApp(
      tester,
      biometricAuthenticator: bio,
      appSwitcherShield: shield,
      overrides: [settingsClockProvider.overrideWithValue(() => clock)],
    );

    await tester.tap(find.bySemanticsLabel('Settings'));
    await tester.pumpAndSettle();

    await tester.scrollUntilVisible(find.text('App lock'), 250);
    await tester.tap(find.text('App lock'));
    await tester.pumpAndSettle();
    expect(container.read(appLockSettingsProvider).value!.enabled, isTrue);
    expect(shield.protected, isTrue);
    expect(shield.blockingScreenshots, isTrue);

    // Entering inactive immediately covers app content for the app switcher.
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.inactive);
    await tester.pump();
    expect(find.byKey(const Key('app-switcher-cover')), findsOneWidget);

    // Resuming before the 60s timeout does NOT lock.
    clock = clock.add(const Duration(seconds: 20));
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
    await tester.pumpAndSettle();
    expect(find.byKey(const Key('app-switcher-cover')), findsNothing);
    expect(find.byKey(const Key('app-lock-screen')), findsNothing);

    // Backgrounding longer than 60s locks and prompts biometrics (fail first -> stays locked).
    bio.nextResult = false;
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.paused);
    await tester.pump();
    clock = clock.add(const Duration(seconds: 90));
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
    await tester.pumpAndSettle();
    expect(find.byKey(const Key('app-lock-screen')), findsOneWidget);

    // Retrying Unlock when biometrics pass unlocks the app.
    bio.nextResult = true;
    await tester.tap(find.text('Unlock'));
    await tester.pumpAndSettle();
    expect(find.byKey(const Key('app-lock-screen')), findsNothing);

    // Rewinding the system clock backwards still locks at once.
    bio.nextResult = false;
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.paused);
    await tester.pump();
    clock = clock.subtract(const Duration(minutes: 10));
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
    await tester.pumpAndSettle();
    expect(find.byKey(const Key('app-lock-screen')), findsOneWidget);

    // While locked, system back does not pop Settings underneath the lock overlay.
    expect(await tester.binding.handlePopRoute(), isTrue);
    await tester.pump();
    expect(find.byKey(const Key('app-lock-screen')), findsOneWidget);

    bio.nextResult = true;
    await tester.tap(find.text('Unlock'));
    await tester.pumpAndSettle();
    expect(find.byKey(const Key('app-lock-screen')), findsNothing);
    expect(find.byType(SettingsScreen), findsOneWidget);
    expect(find.text('App lock'), findsOneWidget);

    // Deep-sleep boot uptime locks even if an attacker sets wall time inside [0, 60s).
    shield.elapsedRealtime = 100000;
    bio.nextResult = false;
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.paused);
    await tester.pumpAndSettle();
    shield.elapsedRealtime = 100000 + 120000;
    clock = clock.add(const Duration(seconds: 5));
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
    await tester.pumpAndSettle();
    expect(find.byKey(const Key('app-lock-screen')), findsOneWidget);

    bio.nextResult = true;
    await tester.tap(find.text('Unlock'));
    await tester.pumpAndSettle();

    // Turning app lock off requires authentication too.
    bio.nextResult = false;
    await tester.tap(find.text('App lock'));
    await tester.pumpAndSettle();
    expect(container.read(appLockSettingsProvider).value!.enabled, isTrue);

    bio.nextResult = true;
    await tester.tap(find.text('App lock'));
    await tester.pumpAndSettle();
    expect(container.read(appLockSettingsProvider).value!.enabled, isFalse);
    // Phone system is still signed in: app switcher stays protected, while
    // screenshot blocking relaxes now that biometric app lock is off.
    expect(shield.protected, isTrue);
    expect(shield.blockingScreenshots, isFalse);
  });

  testWidgets('on a computer a window without the focus keeps showing the app, with no cover and no lock', (
    tester,
  ) async {
    var clock = DateTime(2026, 12, 7, 10, 0);
    final bio = FakeBiometricAuthenticator();
    final container = await pumpApp(
      tester,
      size: const Size(416, 900),
      biometricAuthenticator: bio,
      overrides: [
        settingsClockProvider.overrideWithValue(() => clock),
        desktopWindowProvider.overrideWithValue(FixedDesktopWindow(const DockCapabilities(DockMode.appBar))),
        // Nothing read from this machine's autostart.
        desktopIntegrationProvider.overrideWithValue(
          DesktopIntegration(platform: TargetPlatform.android, environment: const {}),
        ),
      ],
    );
    // The strip waits for what the window can do (read before the first
    // frame in the app).
    for (var i = 0; i < 5; i++) {
      await tester.pump(const Duration(milliseconds: 50));
    }
    expect(find.byKey(const ValueKey('strip')), findsOneWidget);

    // Another window takes the focus: the strip stays in view, uncovered.
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.inactive);
    await tester.pump();
    expect(find.byKey(const Key('app-switcher-cover')), findsNothing, reason: 'the logo covered the unfocused window');
    expect(find.byKey(const ValueKey('strip')).hitTestable(), findsOneWidget);

    // With App lock on, focus lost for long is not leaving the app.
    await container.read(appLockSettingsProvider.notifier).setEnabled(true);
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
    await tester.pump();
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.inactive);
    clock = clock.add(const Duration(minutes: 30));
    await tester.pump();
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
    await tester.pumpAndSettle();
    expect(find.byKey(const Key('app-lock-screen')), findsNothing, reason: 'focus lost locked the app');
    expect(find.byKey(const Key('app-switcher-cover')), findsNothing);
  }, variant: const TargetPlatformVariant({TargetPlatform.windows, TargetPlatform.linux}));

  testWidgets('hides screen in app switcher whenever signed in or sign-in is open, even with app lock off', (
    tester,
  ) async {
    final bio = FakeBiometricAuthenticator();
    final shield = FakeAppSwitcherShield();
    final container = await pumpApp(tester, biometricAuthenticator: bio, appSwitcherShield: shield);

    // Signed in with biometric App Lock off: native switcher shield is active.
    expect(container.read(appLockSettingsProvider).value!.enabled, isFalse);
    expect(shield.protected, isTrue);
    expect(shield.blockingScreenshots, isFalse);

    // Leaving foreground covers screen content with the plain brand cover.
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.inactive);
    await tester.pump();
    expect(find.byKey(const Key('app-switcher-cover')), findsOneWidget);

    // Returning uncovers immediately without a biometric prompt.
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
    await tester.pumpAndSettle();
    expect(find.byKey(const Key('app-switcher-cover')), findsNothing);
    expect(find.byKey(const Key('app-lock-screen')), findsNothing);
    expect(bio.reasons, isEmpty);

    // Signing out of the only phone system clears switcher protection when not on sign-in.
    await container.read(phoneSystemsProvider.notifier).markSignedOut('fernhill');
    await tester.pumpAndSettle();
    expect(shield.protected, isFalse);
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.inactive);
    await tester.pump();
    expect(find.byKey(const Key('app-switcher-cover')), findsNothing);
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
    await tester.pump();

    // Opening the sign-in flow while signed out enables switcher protection again.
    await tester.tap(find.bySemanticsLabel('Settings'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Sign in again'));
    await tester.pumpAndSettle();
    expect(shield.protected, isTrue);
    expect(shield.blockingScreenshots, isFalse);

    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.inactive);
    await tester.pump();
    expect(find.byKey(const Key('app-switcher-cover')), findsOneWidget);
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
    await tester.pumpAndSettle();
    expect(find.byKey(const Key('app-switcher-cover')), findsNothing);
    expect(bio.reasons, isEmpty);

    // Backing out of sign-in while still signed out drops switcher protection again.
    await tester.tap(find.bySemanticsLabel('Back'));
    await tester.pumpAndSettle();
    expect(shield.protected, isFalse);
  });

  test('PlatformAppSwitcherShield forwards enabled and blockScreenshots to native channel', () async {
    TestWidgetsFlutterBinding.ensureInitialized();
    final calls = <MethodCall>[];
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(
      PlatformAppSwitcherShield.defaultChannel,
      (call) async {
        calls.add(call);
        return null;
      },
    );
    addTearDown(
      () => TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(
        PlatformAppSwitcherShield.defaultChannel,
        null,
      ),
    );
    const shield = PlatformAppSwitcherShield();
    await shield.setProtected(true);
    await shield.setProtected(true, blockScreenshots: true);
    await shield.setProtected(false);
    expect(calls.map((c) => c.method).toList(), ['setScreenProtection', 'setScreenProtection', 'setScreenProtection']);
    expect(calls.map((c) => c.arguments).toList(), [
      {'enabled': true, 'blockScreenshots': false},
      {'enabled': true, 'blockScreenshots': true},
      {'enabled': false, 'blockScreenshots': false},
    ]);
  });

  testWidgets('a phone has no switch for the echo cancellation, its own stays on (#785)', (tester) async {
    await pumpApp(tester);
    await tester.tap(find.bySemanticsLabel('Settings'));
    await tester.pumpAndSettle();
    await tester.scrollUntilVisible(find.text('Smart paste'), 100);
    expect(find.text('Noise suppression by default'), findsOneWidget);
    expect(find.text('Echo cancellation'), findsNothing);
  });

  testWidgets('cold launch locks immediately when app lock is enabled in preferences', (tester) async {
    final bio = FakeBiometricAuthenticator(nextResult: false);
    await pumpApp(
      tester,
      biometricAuthenticator: bio,
      extraPrefs: {
        'app_lock_settings': jsonEncode({'enabled': true, 'timeout_seconds': 60}),
      },
    );
    expect(find.byKey(const Key('app-lock-screen')), findsOneWidget);
    expect(bio.reasons, isNotEmpty);
  });

  testWidgets('sessions screen, licences screen and redacted diagnostics export all work', (tester) async {
    final securityRepo = FakeAccountSecurityRepository(
      initial: FakeAccountSecurityRepository.defaultSnapshot(devicesPermissionDenied: true),
      serverVersions: {'fernhill': '0.0.99'},
    );
    final exporter = FakeDiagnosticsExporter();
    await pumpApp(tester, accountSecurityRepository: securityRepo, diagnosticsExporter: exporter);

    await tester.tap(find.bySemanticsLabel('Settings'));
    await tester.pumpAndSettle();

    // Open Sessions and devices.
    await tester.scrollUntilVisible(find.text('Sessions and devices'), 250);
    await tester.tap(find.text('Sessions and devices'));
    await tester.pumpAndSettle();
    expect(find.text('This phone'), findsOneWidget);
    expect(find.text('Firefox on Linux'), findsOneWidget);
    expect(find.textContaining('administrators'), findsOneWidget);

    await tester.tap(find.text('End'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('End').last);
    await tester.pumpAndSettle();
    expect(securityRepo.endedSessionIds, ['sess-desktop']);
    expect(find.text('Firefox on Linux'), findsNothing);

    // Go back to Settings.
    await tester.tap(find.bySemanticsLabel('Back'));
    await tester.pumpAndSettle();

    // About: server version, Open-source licences, Save diagnostics.
    await tester.scrollUntilVisible(find.text('Fernhill IT: server 0.0.99'), 250);
    expect(find.text('Fernhill IT: server 0.0.99'), findsOneWidget);

    await tester.scrollUntilVisible(find.text('Save diagnostics'), 250);
    await tester.tap(find.text('Save diagnostics'));
    await tester.pumpAndSettle();
    expect(exporter.exports, hasLength(1));
    expect(exporter.exports.single.content, isNot(contains('Fernhill IT')));
    expect(exporter.exports.single.content, isNot(contains('pbx.fernhill.example')));
    // The call log is in it, to see why a call had no sound or ended.
    expect(exporter.exports.single.content, contains('call_state call=c1 direction=outgoing state=answered'));
    expect(find.textContaining('Diagnostics saved to'), findsOneWidget);

    registerFontLicences();
    await tester.tap(find.text('Licences'));
    await tester.pumpAndSettle();
    expect(find.text('Packages'), findsOneWidget);
    expect(find.text('local_auth'), findsOneWidget);
    expect(find.text('webdriver'), findsNothing);

    await tester.ensureVisible(find.text('Funnel Display (variable)'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Funnel Display (variable)'));
    await tester.pumpAndSettle();
    expect(find.textContaining('SIL OPEN FONT LICENSE'), findsOneWidget);
  });

  testWidgets('the diagnostics say in words when the notes of spent tokens could not be written (#1189)', (
    tester,
  ) async {
    final exporter = FakeDiagnosticsExporter();
    final notes = MemorySpentTokenNotes()..problem = SpentNotesProblem.unwritable.words;
    await pumpApp(tester, diagnosticsExporter: exporter, overrides: [spentTokenNotesProvider.overrideWithValue(notes)]);
    await tester.tap(find.bySemanticsLabel('Settings'));
    await tester.pumpAndSettle();
    await tester.scrollUntilVisible(find.text('Save diagnostics'), 250);
    await tester.ensureVisible(find.text('Save diagnostics'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Save diagnostics'));
    for (var i = 0; i < 50 && exporter.exports.isEmpty; i++) {
      await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 20)));
      await tester.pump();
    }
    expect(
      exporter.exports.single.content,
      contains('Session notes: the notes of a session could not be written; renewals go without them'),
    );
  });

  testWidgets('sessions screen lists app and browser sessions, marks this phone, and allows ending this phone', (
    tester,
  ) async {
    // The server names this phone's session by the id stored here.
    final securityRepo = FakeAccountSecurityRepository(
      initial: FakeAccountSecurityRepository.defaultSnapshot(
        currentAppSessionId: 'sess-1',
        appSessions: const [
          AppSession(
            id: 'sess-1',
            name: 'NeoPBX on Pixel 9',
            kind: 'mobile',
            createdAt: '2026-12-01T08:00:00.000Z',
            lastUsedAt: '2026-12-07T09:15:00.000Z',
            expiresAt: '2027-03-01T08:00:00.000Z',
          ),
          AppSession(
            id: 'app-desktop',
            name: 'NeoPBX on ThinkPad',
            kind: 'desktop',
            createdAt: '2026-12-02T10:00:00.000Z',
            lastUsedAt: '2026-12-06T17:40:00.000Z',
            expiresAt: '2027-03-02T10:00:00.000Z',
          ),
        ],
      ),
    );
    final container = await pumpApp(tester, accountSecurityRepository: securityRepo);

    await tester.tap(find.bySemanticsLabel('Settings'));
    await tester.pumpAndSettle();
    await tester.scrollUntilVisible(find.text('Sessions and devices'), 250);
    await tester.tap(find.text('Sessions and devices'));
    await tester.pumpAndSettle();

    expect(find.text('App sessions'), findsOneWidget);
    expect(find.text('Browser sessions'), findsOneWidget);
    expect(find.text('NeoPBX on Pixel 9'), findsOneWidget);
    expect(find.text('NeoPBX on ThinkPad'), findsOneWidget);
    expect(find.textContaining('This phone'), findsOneWidget);
    expect(find.text('Firefox on Linux'), findsOneWidget);

    // End another app session.
    await tester.tap(find.byKey(const ValueKey('end-app-session-app-desktop')));
    await tester.pumpAndSettle();
    await tester.tap(find.text('End').last);
    await tester.pumpAndSettle();
    expect(securityRepo.endedAppSessionIds, ['app-desktop']);
    expect(find.text('NeoPBX on ThinkPad'), findsNothing);

    // End this phone's own app session: confirms and signs out locally.
    await tester.tap(find.byKey(const ValueKey('end-app-session-sess-1')));
    await tester.pumpAndSettle();
    expect(find.textContaining('signs this phone out'), findsOneWidget);
    await tester.tap(find.text('End').last);
    await tester.pumpAndSettle();
    expect(securityRepo.endedAppSessionIds, ['app-desktop', 'sess-1']);
    expect(container.read(phoneSystemsProvider).value!.active!.signedIn, isFalse);
  });

  testWidgets('sessions screen shows plain note when server restricts browser sessions to web console', (tester) async {
    final securityRepo = FakeAccountSecurityRepository(
      initial: FakeAccountSecurityRepository.defaultSnapshot(
        currentAppSessionId: 'app-this',
        browserSessionsUnavailable: true,
        appSessions: const [
          AppSession(
            id: 'app-this',
            name: 'NeoPBX on Pixel 9',
            kind: 'mobile',
            createdAt: '2026-12-01T08:00:00.000Z',
            lastUsedAt: '2026-12-07T09:15:00.000Z',
            expiresAt: '2027-03-01T08:00:00.000Z',
          ),
        ],
      ),
    );
    await pumpApp(tester, accountSecurityRepository: securityRepo);
    await tester.tap(find.bySemanticsLabel('Settings'));
    await tester.pumpAndSettle();
    await tester.scrollUntilVisible(find.text('Sessions and devices'), 250);
    await tester.tap(find.text('Sessions and devices'));
    await tester.pumpAndSettle();

    expect(find.text('NeoPBX on Pixel 9'), findsOneWidget);
    expect(find.textContaining('web console'), findsOneWidget);
  });

  testWidgets('app switcher fails closed on cold start, covers open sheets, and covers the second-factor step', (
    tester,
  ) async {
    final systemsReady = Completer<void>();
    final (basePrefs, baseSecrets) = storesWith([fernhill()]);
    final delayedPrefs = _DelayedSystemsPreferencesStore(basePrefs, systemsReady.future);
    final shield = FakeAppSwitcherShield();

    await pumpApp(
      tester,
      appSwitcherShield: shield,
      overrides: [
        preferencesProvider.overrideWithValue(delayedPrefs),
        secretStoreProvider.overrideWithValue(baseSecrets),
      ],
    );

    // Even after appLockSettingsProvider loads (enabled: false) while phoneSystemsProvider
    // is still loading, native app-switcher protection never drops to false.
    expect(shield.protected, isTrue);
    expect(shield.history, isNot(contains(false)));
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.inactive);
    await tester.pump();
    expect(find.byKey(const Key('app-switcher-cover')), findsOneWidget);
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
    await tester.pump();

    systemsReady.complete();
    await tester.pumpAndSettle();
    expect(shield.protected, isTrue);
    expect(shield.history, [true]);

    // Open a modal sheet over the page (Status picker sheet) and verify the cover hides it.
    await tester.tap(find.text('Available').first);
    await tester.pumpAndSettle();
    expect(find.text('Do not disturb'), findsOneWidget);
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.inactive);
    await tester.pump();
    expect(find.byKey(const Key('app-switcher-cover')), findsOneWidget);
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
    await tester.pumpAndSettle();
    await tester.binding.handlePopRoute();
    await tester.pumpAndSettle();

    // Sign out, open Sign in again, advance to the second-factor step, and verify switcher protection.
    await ProviderScope.containerOf(tester.element(find.byType(MaterialApp)))
        .read(phoneSystemsProvider.notifier)
        .markSignedOut('fernhill');
    await tester.pumpAndSettle();
    expect(shield.protected, isFalse);

    await tester.tap(find.bySemanticsLabel('Settings'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Sign in again'));
    await tester.pumpAndSettle();

    final container = ProviderScope.containerOf(tester.element(find.byType(MaterialApp)));
    container.read(signInProvider.notifier).state = SignInState(
      step: SignInStep.secondFactor,
      address: fernhill().address,
      methods: const ['totp', 'recovery_code'],
      username: 'clara',
    );
    await tester.pumpAndSettle();
    expect(shield.protected, isTrue);
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.inactive);
    await tester.pump();
    expect(find.byKey(const Key('app-switcher-cover')), findsOneWidget);
  });

  testWidgets('settings works on tablet two columns, Arabic RTL and 200% text scale', (tester) async {
    for (final cfg in [
      (size: const Size(1024, 768), scale: 1.0, locale: const Locale('en')),
      (size: const Size(390, 844), scale: 2.0, locale: const Locale('ar')),
    ]) {
      await pumpApp(tester, size: cfg.size, textScale: cfg.scale, locale: cfg.locale);
      await tester.tap(find.byIcon(Icons.settings_outlined));
      await tester.pumpAndSettle();
      expect(tester.takeException(), isNull);
    }
  });
}

class _DelayedSystemsPreferencesStore implements PreferencesStore {
  _DelayedSystemsPreferencesStore(this._inner, this._gate);

  final PreferencesStore _inner;
  final Future<void> _gate;

  @override
  Future<String?> getString(String key) async {
    if (key == PhoneSystemsRepository.key) {
      await _gate;
    }
    return _inner.getString(key);
  }

  @override
  Future<void> setString(String key, String value) => _inner.setString(key, value);

  @override
  Future<void> remove(String key) => _inner.remove(key);
}
