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

  List<Map<String, String>> outputs;
  final plays = <Map<Object?, Object?>>[];

  /// Whether the runner played on the system's own output instead.
  bool fallback = false;

  void install() {
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(
      WindowsSoundPlayer.defaultChannel,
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
    WindowsSoundPlayer.defaultChannel,
    null,
  );
}

const _two = [
  {'id': '{0.0.0.00000000}.{usb}', 'name': 'USB speaker'},
  {'id': '{0.0.0.00000000}.{headset}', 'name': 'Headset'},
];

Future<ProviderContainer> _settings(WidgetTester tester, {List<Override> overrides = const []}) async {
  final container = await pumpApp(
    tester,
    size: const Size(416, 900),
    overrides: [
      soundPlayerProvider.overrideWithValue(WindowsSoundPlayer()),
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
    expect(_rowSays('Same as the computer'), findsOneWidget);

    // A speaker plugged in since Settings opened is in the list.
    runner.outputs = [
      ..._two,
      {'id': '{0.0.0.00000000}.{dock}', 'name': 'Dock speaker'},
    ];
    await tester.tap(find.byKey(const ValueKey('ring-device')));
    await tester.pumpAndSettle();
    expect(find.text('Dock speaker'), findsOneWidget);
    await tester.tap(find.text('Headset'));
    await tester.pumpAndSettle();
    expect(container.read(callSettingsProvider).value?.ringDevice, '{0.0.0.00000000}.{headset}');
    await tester.tapAt(const Offset(10, 10));
    await tester.pumpAndSettle();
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
  }, variant: const TargetPlatformVariant({TargetPlatform.windows}));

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
    await tester.runAsync(tones.playTestTone);
    await tester.pumpAndSettle();
    expect(_rowSays('Not connected: rings on the computer\'s output'), findsOneWidget);
    await tester.runAsync(tones.dispose);
  }, variant: const TargetPlatformVariant({TargetPlatform.windows}));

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
        WindowsSoundPlayer.defaultChannel.name,
        const StandardMethodCodec().encodeMethodCall(const MethodCall('fellBack')),
        (_) {},
      ),
    );
    await tester.pumpAndSettle();
    expect(_rowSays('Not connected: rings on the computer\'s output'), findsOneWidget);
    await tester.runAsync(tones.dispose);
  }, variant: const TargetPlatformVariant({TargetPlatform.windows}));

  testWidgets('no list of outputs, no ring output row', (tester) async {
    final runner = _Runner(const [])..install();
    addTearDown(runner.uninstall);
    await pumpApp(
      tester,
      size: const Size(416, 900),
      overrides: [soundPlayerProvider.overrideWithValue(WindowsSoundPlayer())],
    );
    final container = ProviderScope.containerOf(tester.element(find.byType(MaterialApp)));
    container.read(routerProvider).go('/settings');
    await tester.pumpAndSettle();
    await openSettingsTopic(tester, 'sound');
    // The row would sit right under the ring tone.
    await tester.scrollUntilVisible(find.text('Ring tone'), 200, scrollable: find.byType(Scrollable).first);
    await tester.pumpAndSettle();
    expect(find.byKey(const ValueKey('ring-device'), skipOffstage: false), findsNothing);
  }, variant: const TargetPlatformVariant({TargetPlatform.windows}));

  testWidgets('a Mac says in the ring tone sheet that it rings on its own output', (tester) async {
    final container = await pumpApp(tester, size: const Size(416, 900));
    container.read(routerProvider).go('/settings');
    await tester.pumpAndSettle();
    await openSettingsTopic(tester, 'sound');
    await tester.scrollUntilVisible(find.text('Ring tone'), 200, scrollable: find.byType(Scrollable).first);
    await tester.tap(find.text('Ring tone'));
    await tester.pumpAndSettle();
    expect(find.text('A Mac rings on its own sound output.'), findsOneWidget);
  }, variant: const TargetPlatformVariant({TargetPlatform.macOS}));

  test('a ring the computer cannot play goes into the log with the system\'s code', () async {
    final dir = Directory.systemTemp.createTempSync('neopbx-ring-log');
    final log = appLog = AppLog(dir.path);
    addTearDown(() {
      appLog = null;
      dir.deleteSync(recursive: true);
    });
    TestWidgetsFlutterBinding.ensureInitialized();
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(
      WindowsSoundPlayer.defaultChannel,
      (call) async => throw PlatformException(code: 'play_failed', details: 263),
    );
    addTearDown(
      () => TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(
        WindowsSoundPlayer.defaultChannel,
        null,
      ),
    );
    final player = WindowsSoundPlayer();
    await expectLater(player.play('ring.wav', loop: true), throwsA(isA<PlatformException>()));
    await log.flush(limit: const Duration(minutes: 2));
    final records = [for (final l in File(log.path).readAsLinesSync()) jsonDecode(l) as Map<String, Object?>];
    expect(records.where((r) => r['event'] == 'ring_failed').single['error'], 263);
    await log.close();
  });

  test('the ring output is kept with the call settings, and cleared again', () {
    const set = CallSettings(ringDevice: 'usb-speaker');
    expect(CallSettings.fromJson(set.toJson()).ringDevice, 'usb-speaker');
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
