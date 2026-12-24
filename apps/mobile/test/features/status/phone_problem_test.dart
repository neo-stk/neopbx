import 'package:flutter/foundation.dart';
import 'package:flutter/widgets.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/core/platform/desktop_window.dart';
import 'package:neopbx/features/calls/call_providers.dart';
import 'package:neopbx/features/calls/phone_watch.dart';
import 'package:neopbx/features/desktop/desktop_integration.dart';
import 'package:neopbx/features/desktop/desktop_providers.dart';
import 'package:neopbx/features/desktop/strip/strip_state.dart';

import '../../support/harness.dart';

class _Problems extends PhoneProblems {
  @override
  Map<String, PhoneProblem> build() => const {'fernhill': PhoneProblem.network};

  void clear() => state = const {};
}

void main() {
  testWidgets('a missing phone is said on every page with its reason, until it is back (#3059)', (tester) async {
    final desktop = defaultTargetPlatform == TargetPlatform.linux;
    final container = await pumpApp(
      tester,
      size: desktop ? const Size(416, 720) : const Size(390, 844),
      overrides: [
        phoneProblemsProvider.overrideWith(_Problems.new),
        desktopWindowProvider.overrideWithValue(FixedDesktopWindow(const DockCapabilities(DockMode.floating))),
        desktopIntegrationProvider.overrideWithValue(
          DesktopIntegration(platform: TargetPlatform.android, environment: const {}),
        ),
      ],
    );
    final row = find.text('No calls on this device right now. The server cannot be reached.');
    expect(row, findsOneWidget);
    await tester.tap(desktop ? find.byKey(const ValueKey('strip-chat')) : find.text('Chat'));
    await tester.pumpAndSettle();
    expect(row, findsOneWidget);

    (container.read(phoneProblemsProvider.notifier) as _Problems).clear();
    await tester.pumpAndSettle();
    expect(row, findsNothing);
  }, variant: const TargetPlatformVariant({TargetPlatform.linux, TargetPlatform.android}));
}
