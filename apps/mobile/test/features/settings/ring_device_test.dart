import 'dart:convert';
import 'dart:io';

import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_riverpod/misc.dart' show Override;
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:neopbx/app/router.dart';
import 'package:neopbx/core/logging/app_log.dart';
import 'package:neopbx/core/platform/app_permissions.dart';
import 'package:neopbx/features/calls/call_devices.dart';
import 'package:neopbx/features/calls/call_providers.dart';
import 'package:neopbx/features/desktop/desktop_tone_player.dart';
import 'package:neopbx/features/settings/call_audio_service.dart';
import 'package:neopbx/features/settings/settings_providers.dart';

import '../../support/harness.dart';
import '../../support/settings.dart';

/// A computer rings on the output picked in Settings (#1291), through the
/// app's own Windows player and its channel to the runner.

/// The runner's side of `org.neopbx.app/desktop_sound`: its outputs, and
/// what it was asked to play.
class _Runner {
  _Runner(this.outputs);

  List<Map<String, Object>> outputs;
  final plays = <Map<Object?, Object?>>[];

  /// Whether the runner played on the system's own output instead.
  bool fallback = false;

  void install() {
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(
      ChannelSoundPlayer.defaultChannel,
      (call) async {
        switch (call.method) {
          case 'devices':
            return outputs;
          case 'play':
            plays.add(call.arguments as Map<Object?, Object?>);
            return {'fallback': fallback};
        }
        return null;
      },
    );
  }

  void uninstall() => TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(
    ChannelSoundPlayer.defaultChannel,
    null,
  );
}

const _two = [
  {'id': '{0.0.0.00000000}.{usb}', 'name': 'USB speaker'},
  {'id': '{0.0.0.00000000}.{headset}', 'name': 'Headset'},
];

Future<ProviderContainer> _settings(
  WidgetTester tester, {
  List<Override> overrides = const [],
  FakeAppPermissions? permissions,
}) async {
  final container = await pumpApp(
    tester,
    size: const Size(416, 900),
    appPermissions: permissions,
    overrides: [
      soundPlayerProvider.overrideWithValue(
        ChannelSoundPlayer()..microphoneAllowed = permissions == null ? null : () => macMicrophoneAllowed(permissions),
      ),
      // The harness plays no tones; here the computer's own player does.
      callTonePlayerProvider.overrideWith(desktopTonePlayer),
      ...overrides,
    ],
  );
  container.read(routerProvider).go('/settings');
  await tester.pumpAndSettle();
  await openSettingsTopic(tester, 'sound');
  await tester.scrollUntilVisible(
    find.byKey(const ValueKey('ring-device')),
    200,
    scrollable: find.byType(Scrollable).first,
  );
  return container;
}

Finder _rowSays(String text) =>
    find.descendant(of: find.byKey(const ValueKey('ring-device')), matching: find.text(text));

void main() {
  testWidgets('the ring output: the system\'s own by default; the picked one is what the runner plays on', (
    tester,
  ) async {
    final runner = _Runner([..._two])..install();
    addTearDown(runner.uninstall);
    final container = await _settings(tester);
    expect(_rowSays('The system\'s default'), findsOneWidget);

    // A speaker plugged in since Settings opened is in the list.
    runner.outputs = [
      ..._two,
      {'id': '{0.0.0.00000000}.{dock}', 'name': 'Dock speaker'},
    ];
    await tester.tap(_rowSays('The system\'s default'));
    await tester.pumpAndSettle();
    expect(find.text('Dock speaker'), findsOneWidget);
    await tester.tap(find.text('Headset'));
    await tester.pumpAndSettle();
    expect(container.read(callSettingsProvider).value?.ringDevice, '{0.0.0.00000000}.{headset}');
    expect(_rowSays('Headset'), findsOneWidget);

    // The ringer plays on it, by its endpoint; ring-back where the call plays.
    final tones = container.read(callTonePlayerProvider);
    await tester.runAsync(() => tones.playRingtone(RingToneChoice.chord));
    expect(runner.plays.last['device'], '{0.0.0.00000000}.{headset}');
    await tester.runAsync(tones.stopRingtone);
    await tester.runAsync(tones.playRingback);
    expect(runner.plays.last.containsKey('device'), isFalse);
    await tester.runAsync(tones.stopRingback);
    await tester.runAsync(tones.dispose);
  }, variant: const TargetPlatformVariant({TargetPlatform.windows, TargetPlatform.macOS}));

  testWidgets('a picked output that is not there, or would not play, says it rings on the computer\'s own', (
    tester,
  ) async {
    final runner = _Runner([..._two])..install();
    addTearDown(runner.uninstall);
    final container = await _settings(
      tester,
      overrides: [
        callSettingsProvider.overrideWith(
          () => _Settings(const CallSettings(ringDevice: '{0.0.0.00000000}.{unplugged}')),
        ),
      ],
    );
    expect(_rowSays('Not connected: rings on the computer\'s output'), findsOneWidget);

    // Chosen and listed, but the runner played on the default.
    await container
        .read(callSettingsProvider.notifier)
        .updateSettings((s) => s.copyWith(ringDevice: () => '{0.0.0.00000000}.{usb}'));
    await tester.pumpAndSettle();
    expect(_rowSays('USB speaker'), findsOneWidget);
    runner.fallback = true;
    final tones = container.read(callTonePlayerProvider);
    await tester.runAsync(() => tones.playRingtonePreview(RingToneChoice.chord));
    await tester.pumpAndSettle();
    expect(_rowSays('Not connected: rings on the computer\'s output'), findsOneWidget);
    await tester.runAsync(tones.dispose);
  }, variant: const TargetPlatformVariant({TargetPlatform.windows, TargetPlatform.macOS}));

  testWidgets('unplugged during a ring: the runner rings on the system\'s own, and the row says so', (tester) async {
    final runner = _Runner([..._two])..install();
    addTearDown(runner.uninstall);
    final container = await _settings(
      tester,
      overrides: [
        callSettingsProvider.overrideWith(() => _Settings(const CallSettings(ringDevice: '{0.0.0.00000000}.{usb}'))),
      ],
    );
    await tester.pumpAndSettle();
    final tones = container.read(callTonePlayerProvider);
    await tester.runAsync(() => tones.playRingtone(RingToneChoice.chord));
    await tester.pumpAndSettle();
    expect(_rowSays('USB speaker'), findsOneWidget);
    // The runner's watch finds the output gone and rings on the default.
    await tester.runAsync(
      () => TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.handlePlatformMessage(
        ChannelSoundPlayer.defaultChannel.name,
        const StandardMethodCodec().encodeMethodCall(const MethodCall('fellBack')),
        (_) {},
      ),
    );
    await tester.pumpAndSettle();
    expect(_rowSays('Not connected: rings on the computer\'s output'), findsOneWidget);
    await tester.runAsync(tones.dispose);
  }, variant: const TargetPlatformVariant({TargetPlatform.windows, TargetPlatform.macOS}));

  testWidgets('no list of outputs, no ring output row', (tester) async {
    final runner = _Runner(const [])..install();
    addTearDown(runner.uninstall);
    await pumpApp(
      tester,
      size: const Size(416, 900),
      overrides: [soundPlayerProvider.overrideWithValue(ChannelSoundPlayer())],
    );
    final container = ProviderScope.containerOf(tester.element(find.byType(MaterialApp)));
    container.read(routerProvider).go('/settings');
    await tester.pumpAndSettle();
    await openSettingsTopic(tester, 'sound');
    expect(find.text('Ring tone'), findsOneWidget);
    expect(find.byKey(const ValueKey('ring-device'), skipOffstage: false), findsNothing);
  }, variant: const TargetPlatformVariant({TargetPlatform.windows, TargetPlatform.macOS}));

  test('a ring the computer cannot play goes into the log with the system\'s code', () async {
    final dir = Directory.systemTemp.createTempSync('neopbx-ring-log');
    final log = appLog = AppLog(dir.path);
    addTearDown(() {
      appLog = null;
      dir.deleteSync(recursive: true);
    });
    TestWidgetsFlutterBinding.ensureInitialized();
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(
      ChannelSoundPlayer.defaultChannel,
      (call) async => throw PlatformException(code: 'play_failed', details: 263),
    );
    addTearDown(
      () => TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(
        ChannelSoundPlayer.defaultChannel,
        null,
      ),
    );
    final player = ChannelSoundPlayer();
    await expectLater(player.play('ring.wav', loop: true), throwsA(isA<PlatformException>()));
    await log.flush(limit: const Duration(minutes: 2));
    final records = [for (final l in File(log.path).readAsLinesSync()) jsonDecode(l) as Map<String, Object?>];
    expect(records.where((r) => r['event'] == 'ring_failed').single['error'], 263);
    await log.close();
  });

  // P160: a ring never makes macOS ask for the microphone. Without the permission a headset (an output
  // that also takes sound in) is not rung on: the computer's own output rings, and Settings says why with
  // the one action that gets the permission. With it, the headset rings; an output without an input side
  // rings either way.
  testWidgets('macOS: a headset rings once the app has the microphone permission, and Settings says so until then', (
    tester,
  ) async {
    final runner = _Runner([
      {'id': 'usb-speaker', 'name': 'USB speaker'},
      {'id': 'headset', 'name': 'Headset', 'input': true},
    ])..install();
    addTearDown(runner.uninstall);
    final permissions = FakeAppPermissions(microphone: PermissionState.notDetermined);
    final container = await _settings(
      tester,
      permissions: permissions,
      overrides: [callSettingsProvider.overrideWith(() => _Settings(const CallSettings(ringDevice: 'headset')))],
    );
    final notice = find.byKey(const ValueKey('ring-needs-microphone'));
    // Not asked yet: the ring is held off the headset, the row says why and asks
    expect(notice, findsOneWidget);
    expect(
      find.descendant(of: notice, matching: find.text('Ringing on a headset needs the microphone permission.')),
      findsOneWidget,
    );
    expect(find.descendant(of: notice, matching: find.text('Allow microphone')), findsOneWidget);
    final tones = container.read(callTonePlayerProvider);
    await tester.runAsync(() => tones.playRingtone(RingToneChoice.chord));
    expect(runner.plays.last['device'], 'headset');
    expect(runner.plays.last['microphone'], isFalse);
    expect(permissions.requestedMicrophoneCount, 0, reason: 'a ring never asks');
    await tester.runAsync(tones.stopRingtone);
    // Not in the row's own words: Settings still names the headset as chosen, not as gone
    expect(_rowSays('Headset'), findsOneWidget);

    // The one action asks; with the permission the headset rings and the row goes
    await tester.tap(notice);
    await tester.pumpAndSettle();
    expect(permissions.requestedMicrophoneCount, 1);
    expect(notice, findsNothing);
    await tester.runAsync(() => tones.playRingtone(RingToneChoice.chord));
    expect(runner.plays.last['microphone'], isTrue);
    await tester.runAsync(tones.stopRingtone);

    // Denied: the row opens the system's settings instead, as nothing can ask again
    permissions.microphone = PermissionState.denied;
    await container.read(permissionsProvider.notifier).refresh();
    await tester.pumpAndSettle();
    expect(find.descendant(of: notice, matching: find.text('Open system settings')), findsOneWidget);
    await tester.tap(notice);
    await tester.pumpAndSettle();
    expect(permissions.openedSettingsCount, 1);
    expect(permissions.requestedMicrophoneCount, 1);

    // An output without an input side: no row, and nothing held
    await container
        .read(callSettingsProvider.notifier)
        .updateSettings((s) => s.copyWith(ringDevice: () => 'usb-speaker'));
    await tester.pumpAndSettle();
    expect(notice, findsNothing);
    await tester.runAsync(tones.dispose);
  }, variant: const TargetPlatformVariant({TargetPlatform.macOS}));

  test('the headset rule: macOS only, an output that takes sound in, and no microphone permission', () {
    const devices = [SoundDevice('usb', 'USB speaker'), SoundDevice('headset', 'Headset', input: true)];
    bool needs(TargetPlatform platform, String? chosen, PermissionState? microphone) =>
        ringNeedsMicrophone(platform: platform, chosen: chosen, devices: devices, microphone: microphone);
    expect(needs(TargetPlatform.macOS, 'headset', PermissionState.notDetermined), isTrue);
    expect(needs(TargetPlatform.macOS, 'headset', PermissionState.denied), isTrue);
    expect(needs(TargetPlatform.macOS, 'headset', null), isTrue);
    expect(needs(TargetPlatform.macOS, 'headset', PermissionState.granted), isFalse);
    expect(needs(TargetPlatform.macOS, 'usb', PermissionState.denied), isFalse);
    expect(needs(TargetPlatform.macOS, null, PermissionState.denied), isFalse);
    expect(needs(TargetPlatform.windows, 'headset', PermissionState.denied), isFalse);
  });

  test('the player asks only whether the permission is there, and only for a chosen output', () async {
    final runner = _Runner(const [])..install();
    addTearDown(runner.uninstall);
    var asked = 0;
    var allowed = false;
    final player = ChannelSoundPlayer()
      ..microphoneAllowed = () async {
        asked++;
        return allowed;
      };
    await player.play('/ring.wav', loop: true, device: 'headset');
    expect(runner.plays.last['microphone'], isFalse);
    allowed = true;
    await player.play('/ring.wav', loop: true, device: 'headset');
    expect(runner.plays.last['microphone'], isTrue);
    await player.play('/ring.wav', loop: true);
    expect(runner.plays.last['microphone'], isTrue, reason: 'the default needs no answer');
    expect(asked, 2);
    // No answer is no
    final permissions = _ThrowingPermissions();
    expect(await macMicrophoneAllowed(permissions), isFalse);
    expect(await macMicrophoneAllowed(FakeAppPermissions(microphone: PermissionState.granted)), isTrue);
    expect(await macMicrophoneAllowed(FakeAppPermissions(microphone: PermissionState.denied)), isFalse);
  });

  test('the ring output is kept with the call settings, and cleared again', () {
    const set = CallSettings(ringDevice: 'usb-speaker');
    expect(CallSettings.fromJson(set.toJson()).ringDevice, 'usb-speaker');
    const chosen = CallSettings(
      ringVolume: 0.4,
      microphone: CallDevice('mic', 'Jabra Evolve2 65'),
      speaker: CallDevice('out', 'Jabra Evolve2 65'),
    );
    final kept = CallSettings.fromJson(jsonDecode(jsonEncode(chosen.toJson())) as Map<String, Object?>);
    expect((kept.ringVolume, kept.microphone, kept.speaker), (0.4, chosen.microphone, chosen.speaker));
    expect(set.copyWith(ringDevice: () => null).ringDevice, isNull);
    expect(CallSettings.fromJson(const CallSettings().toJson()).ringDevice, isNull);
    expect(debugDefaultTargetPlatformOverride, isNull);
  });
}

class _Settings extends CallSettingsController {
  _Settings(this.start);

  final CallSettings start;

  @override
  Future<CallSettings> build() async => start;
}

class _ThrowingPermissions extends FakeAppPermissions {
  @override
  Future<PermissionState> microphoneStatus() => Future.error(PlatformException(code: 'gone'));
}
