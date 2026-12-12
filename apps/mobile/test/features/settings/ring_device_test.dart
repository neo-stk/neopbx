import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:neopbx/app/router.dart';
import 'package:neopbx/features/calls/call_providers.dart';
import 'package:neopbx/features/desktop/desktop_tone_player.dart';
import 'package:neopbx/features/settings/settings_providers.dart';

import '../../support/harness.dart';

/// A computer rings on the output picked in Settings (#1291).

class _Outputs implements SoundPlayer {
  _Outputs([this.list = const [SoundDevice('usb-speaker', 'USB speaker'), SoundDevice('headset', 'Headset')]]);

  final List<SoundDevice> list;

  @override
  Future<List<SoundDevice>> devices() async => list;

  @override
  Future<void> play(String path, {required bool loop, String? device}) async {}

  @override
  Future<void> stop() async {}
}

Future<ProviderContainer> _settings(WidgetTester tester, SoundPlayer outputs) async {
  final container = await pumpApp(
    tester,
    size: const Size(416, 900),
    overrides: [soundPlayerProvider.overrideWithValue(outputs)],
  );
  container.read(routerProvider).go('/settings');
  await tester.pumpAndSettle();
  return container;
}

void main() {
  testWidgets('the ring output: the system\'s own by default, the picked one saved', (tester) async {
    final container = await _settings(tester, _Outputs());
    await tester.scrollUntilVisible(
      find.byKey(const ValueKey('ring-device')),
      200,
      scrollable: find.byType(Scrollable).first,
    );
    expect(
      find.descendant(of: find.byKey(const ValueKey('ring-device')), matching: find.text('Same as the computer')),
      findsOneWidget,
    );
    await tester.tap(find.byKey(const ValueKey('ring-device')));
    await tester.pumpAndSettle();
    await tester.tap(find.text('USB speaker'));
    await tester.pumpAndSettle();
    expect(container.read(callSettingsProvider).value?.ringDevice, 'usb-speaker');
  }, variant: const TargetPlatformVariant({TargetPlatform.linux, TargetPlatform.windows}));

  testWidgets('no list of outputs, no ring output row', (tester) async {
    await _settings(tester, _Outputs(const []));
    // The row would sit right under the ring tone.
    await tester.scrollUntilVisible(find.text('Ring tone'), 200, scrollable: find.byType(Scrollable).first);
    await tester.pumpAndSettle();
    expect(find.byKey(const ValueKey('ring-device'), skipOffstage: false), findsNothing);
  }, variant: const TargetPlatformVariant({TargetPlatform.linux}));

  test('the ring output is kept with the call settings, and cleared again', () {
    const set = CallSettings(ringDevice: 'usb-speaker');
    expect(CallSettings.fromJson(set.toJson()).ringDevice, 'usb-speaker');
    expect(set.copyWith(ringDevice: () => null).ringDevice, isNull);
    expect(CallSettings.fromJson(const CallSettings().toJson()).ringDevice, isNull);
  });
}
