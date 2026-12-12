import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:neopbx/app/providers.dart';
import 'package:neopbx/core/api/server_address.dart';
import 'package:neopbx/core/phone_systems/phone_system.dart';
import 'package:neopbx/core/platform/app_permissions.dart';
import 'package:neopbx/features/dialpad/dial_screen.dart';
import 'package:neopbx/features/settings/call_audio_service.dart';
import 'package:neopbx/features/settings/first_run_screen.dart';
import 'package:neopbx/features/settings/no_microphone_view.dart';

import '../../support/harness.dart';

final _kanzlei = PhoneSystem(
  id: 'kanzlei',
  address: ServerAddress.parse('pbx.kanzlei.example').$1!,
  name: 'Kanzlei Voss & Partner',
  username: 'clara',
  displayName: 'Clara Fernhill',
  extension: '31',
  signedIn: true,
);

void main() {
  testWidgets('first sign-in with one phone system opens a 4-step first run and finishes on the dial pad', (
    tester,
  ) async {
    final perms = FakeAppPermissions(
      microphone: PermissionState.notDetermined,
      notifications: PermissionState.notDetermined,
    );
    final audio = FakeCallAudioService();
    addTearDown(audio.dispose);

    final container = await pumpApp(tester, systems: const [], appPermissions: perms, callAudioService: audio);

    // Adding the first phone system triggers first run.
    await container.read(phoneSystemsProvider.notifier).addAppSession(fernhill(), testAppSession());
    await tester.pumpAndSettle();

    // With one phone system there is nothing to choose: the first step is the microphone.
    expect(find.byType(FirstRunScreen), findsOneWidget);
    expect(find.text('Choose your phone system'), findsNothing);
    expect(find.text('Step 1 of 4'), findsOneWidget);
    expect(find.text('Allow the microphone'), findsOneWidget);
    await tester.tap(find.text('Allow microphone'));
    await tester.pumpAndSettle();
    expect(perms.requestedMicrophoneCount, 1);
    expect(find.text('Microphone allowed.'), findsOneWidget);

    await tester.tap(find.text('Continue'));
    await tester.pumpAndSettle();

    // Notification permission.
    expect(find.text('Step 2 of 4'), findsOneWidget);
    await tester.tap(find.text('Allow notifications'));
    await tester.pumpAndSettle();
    expect(perms.requestedNotificationsCount, 1);
    expect(find.text('Notifications allowed.'), findsOneWidget);

    await tester.tap(find.text('Continue'));
    await tester.pumpAndSettle();

    // Audio test with level meter and test sound.
    expect(find.text('Step 3 of 4'), findsOneWidget);
    expect(find.text('Test your audio'), findsOneWidget);
    await tester.tap(find.text('Test the microphone'));
    await tester.pump(const Duration(milliseconds: 200));
    expect(audio.micTestActive, isTrue);
    expect(find.byKey(const Key('audio-level-meter')), findsOneWidget);
    await tester.tap(find.text('Stop'));
    await tester.pumpAndSettle();

    await tester.tap(find.text('Play a test sound'));
    await tester.pumpAndSettle();
    expect(audio.playingTestTone, isTrue);

    await tester.tap(find.text('Continue'));
    await tester.pumpAndSettle();

    // Step 5: what keeps calls from ringing while the app is closed, and the test call (#799, #859).
    expect(find.text('Step 4 of 4'), findsOneWidget);
    expect(find.text('Calls when the app is closed'), findsOneWidget);
    expect(find.text('Nothing on this phone keeps calls from ringing.'), findsOneWidget);
    expect(find.text('Send a test call to this phone'), findsOneWidget);

    await tester.tap(find.text('Start'));
    await tester.pumpAndSettle();

    expect(find.byType(DialScreen), findsOneWidget);
    expect(find.byType(FirstRunScreen), findsNothing);
    expect(audio.playingTestTone, isFalse);
  });

  testWidgets('on a computer the first run has no step for calls while the app is closed (#1194)', (tester) async {
    final container = await pumpApp(tester, systems: const [], size: const Size(416, 900));
    await container.read(phoneSystemsProvider.notifier).addAppSession(fernhill(), testAppSession());
    await tester.pumpAndSettle();
    expect(find.text('Step 1 of 3'), findsOneWidget, reason: 'microphone, notifications, audio: no push on a computer');
    expect(find.text('Step 1 of 4'), findsNothing);
  }, variant: const TargetPlatformVariant({TargetPlatform.linux, TargetPlatform.windows}));

  testWidgets('person can skip first run and return to it from Settings', (tester) async {
    await pumpApp(tester, systems: [fernhill(), _kanzlei], extraPrefs: {'first_run_pending': 'true'});
    expect(find.byType(FirstRunScreen), findsOneWidget);

    // Switch active system on Step 1 then skip straight to dial pad.
    await tester.tap(find.text('Kanzlei Voss & Partner'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Skip'));
    await tester.pumpAndSettle();

    expect(find.byType(DialScreen), findsOneWidget);
    expect(find.text('Extension 31'), findsOneWidget);

    // Return to setup from Settings.
    await tester.tap(find.bySemanticsLabel('Settings'));
    await tester.pumpAndSettle();
    await tester.scrollUntilVisible(find.text('Run setup again'), 250);
    await tester.ensureVisible(find.text('Run setup again'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Run setup again'));
    await tester.pumpAndSettle();

    expect(find.byType(FirstRunScreen), findsOneWidget);
    expect(find.text('Step 1 of 5'), findsOneWidget);
  });

  testWidgets('blocked microphone shows no-microphone state with one settings button on dial pad and setup', (
    tester,
  ) async {
    final perms = FakeAppPermissions(microphone: PermissionState.denied);
    await pumpApp(tester, appPermissions: perms);

    // Dial pad shows NoMicrophonePermissionView when mic is blocked.
    expect(find.byType(NoMicrophonePermissionView), findsOneWidget);
    expect(find.text('Allow the microphone'), findsOneWidget);
    await tester.tap(find.text('Open phone settings'));
    await tester.pumpAndSettle();
    expect(perms.openedSettingsCount, 1);

    // Returning from phone settings directly onto the dial pad unlocks calls.
    perms.microphone = PermissionState.granted;
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
    await tester.pumpAndSettle();

    expect(find.byType(NoMicrophonePermissionView), findsNothing);
    expect(find.text('Type a name or number'), findsOneWidget);
  });

  testWidgets('skipping microphone step still shows plain reason before prompting on audio test step', (tester) async {
    final perms = FakeAppPermissions(
      microphone: PermissionState.notDetermined,
      notifications: PermissionState.notDetermined,
    );
    await pumpApp(tester, appPermissions: perms, extraPrefs: {'first_run_pending': 'true'});

    // Advance past the microphone step (without tapping Allow microphone) and the notification step.
    for (var i = 0; i < 2; i++) {
      await tester.tap(find.text('Continue'));
      await tester.pumpAndSettle();
    }
    expect(perms.requestedMicrophoneCount, 0);
    expect(perms.requestedNotificationsCount, 0);

    // The audio step shows the plain microphone reason before any OS prompt is fired.
    expect(find.text('Step 3 of 4'), findsOneWidget);
    expect(find.textContaining('NeoPBX needs the microphone to make and take calls'), findsOneWidget);
    expect(find.text('Allow microphone'), findsOneWidget);

    await tester.tap(find.text('Allow microphone'));
    await tester.pumpAndSettle();
    expect(perms.requestedMicrophoneCount, 1);
    expect(find.text('Test the microphone'), findsOneWidget);
  });

  testWidgets('first run works on tablet landscape/portrait, Arabic RTL and 200% text scale', (tester) async {
    for (final cfg in [
      (size: const Size(1024, 768), scale: 1.0, locale: const Locale('en')),
      (size: const Size(768, 1024), scale: 1.0, locale: const Locale('en')),
      (size: const Size(390, 844), scale: 2.0, locale: const Locale('ar')),
    ]) {
      await pumpApp(
        tester,
        size: cfg.size,
        textScale: cfg.scale,
        locale: cfg.locale,
        extraPrefs: {'first_run_pending': 'true'},
      );
      expect(find.byType(FirstRunScreen), findsOneWidget);
      expect(tester.takeException(), isNull);
    }
  });
}
