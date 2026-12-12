import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:neopbx/core/platform/desktop_window.dart';
import 'package:neopbx/features/calls/call_providers.dart';
import 'package:neopbx/features/contacts/contacts_providers.dart';
import 'package:neopbx/features/contacts/contacts_repository.dart';
import 'package:neopbx/features/desktop/desktop_integration.dart';
import 'package:neopbx/features/desktop/desktop_providers.dart';
import 'package:neopbx/features/desktop/strip/strip_state.dart';
import 'package:neopbx/features/recent/recent_providers.dart';
import 'package:neopbx/features/recent/recent_repository.dart';

import '../../support/harness.dart';

/// A computer has no address book the app reads or writes (#1194): the
/// phone's own contacts and "Add to contacts" are not offered there.

const _desktop = TargetPlatformVariant(<TargetPlatform>{TargetPlatform.linux, TargetPlatform.windows});

Future<void> _settle(WidgetTester tester) async {
  for (var i = 0; i < 10; i++) {
    await tester.pump(const Duration(milliseconds: 100));
  }
}

class _Starter implements CallStarter {
  final called = <String>[];

  @override
  Future<void> call(String target) async => called.add(target);
}

Future<ProviderContainer> _pump(WidgetTester tester, {CallStarter? starter}) async {
  final container = await pumpApp(
    tester,
    size: const Size(416, 900),
    extraPrefs: const {'desktop.dock': 'false'},
    overrides: [
      desktopWindowProvider.overrideWithValue(FixedDesktopWindow()),
      desktopIntegrationProvider.overrideWithValue(
        DesktopIntegration(platform: TargetPlatform.android, environment: const {}),
      ),
      contactsRepositoryProvider.overrideWithValue(FakeContactsRepository.sample()),
      recentRepositoryProvider.overrideWithValue(FakeRecentRepository.sample(now: DateTime(2026, 12, 7, 10))),
      recentNowProvider.overrideWithValue(() => DateTime(2026, 12, 7, 10)),
      if (starter != null) callStarterProvider.overrideWithValue(starter),
    ],
  );
  await _settle(tester);
  return container;
}

void main() {
  testWidgets('Contacts on a computer: the phonebook alone, no "On this phone"', (tester) async {
    final container = await _pump(tester);
    container.read(stripProvider.notifier).show(StripSection.contacts);
    await _settle(tester);
    expect(find.text('Kanzlei Voss & Partner'), findsOneWidget, reason: 'the phonebook is there');
    expect(find.text('On this phone'), findsNothing);
    expect(find.text('Phonebook'), findsNothing, reason: 'no choice of one');
  }, variant: _desktop);

  testWidgets('a call in Recent on a computer: no "Add to contacts"', (tester) async {
    final container = await _pump(tester);
    container.read(stripProvider.notifier).show(StripSection.recent);
    await _settle(tester);
    await tester.tap(find.text('Nordlicht Bäckerei'));
    await _settle(tester);
    expect(find.text('Copy number'), findsOneWidget, reason: 'the call is open');
    expect(find.text('Add to contacts'), findsNothing);
  }, variant: _desktop);

  testWidgets('Contacts on a computer has one search field: the column\'s, which filters and calls', (tester) async {
    final starter = _Starter();
    final container = await _pump(tester, starter: starter);
    container.read(stripProvider.notifier).show(StripSection.contacts);
    await _settle(tester);
    expect(find.text('Search contacts'), findsOneWidget, reason: 'the column\'s field says what it searches');
    expect(find.byType(TextField), findsOneWidget, reason: 'one search field per screen');

    await tester.enterText(find.byKey(const ValueKey('strip-field')), 'Kanzlei');
    await _settle(tester);
    expect(find.text('Kanzlei Voss & Partner'), findsOneWidget);
    expect(find.text('Nordlicht Bäckerei'), findsNothing, reason: 'the list is filtered in place');

    await tester.testTextInput.receiveAction(TextInputAction.go);
    await _settle(tester);
    expect(starter.called, ['+493023125682']);
  }, variant: _desktop);
}
