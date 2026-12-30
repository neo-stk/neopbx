import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:neopbx/app/providers.dart';
import 'package:neopbx/core/platform/dial_clipboard.dart';
import 'package:neopbx/core/platform/phone_platform.dart';
import 'package:neopbx/core/storage/stores.dart';
import 'package:neopbx/design/design.dart';
import 'package:neopbx/features/calls/call_providers.dart';
import 'package:neopbx/features/dialpad/dial_controller.dart';
import 'package:neopbx/features/settings/diagnostics_builder.dart';
import 'package:neopbx/features/settings/settings_providers.dart';

import '../../support/harness.dart';

class _RecordingCalls implements CallStarter {
  final placed = <String>[];

  @override
  Future<void> call(String target) async => placed.add(target);
}

void main() {
  testWidgets('smart paste offers Call and Paste on resume, calls number, and never repeats same number', (
    tester,
  ) async {
    final calls = _RecordingCalls();
    final clipboard = FakeDialClipboard(text: 'call me on 030 23125 417 tomorrow', token: '100');
    final container = await pumpApp(
      tester,
      dialClipboard: clipboard,
      overrides: [
        callStarterProvider.overrideWithValue(calls),
        systemCountryProvider.overrideWith((ref) async => 'DE'),
      ],
    );

    expect(find.text('Call 030 23125 417'), findsOneWidget);
    expect(find.text('Paste'), findsOneWidget);

    await tester.tap(find.text('Call 030 23125 417'));
    await tester.pumpAndSettle();
    expect(calls.placed, ['03023125417']);
    expect(find.text('Call 030 23125 417'), findsNothing);

    // Resuming with the same clip does not offer it again.
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.paused);
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
    await tester.pumpAndSettle();
    expect(find.text('Call 030 23125 417'), findsNothing);

    // Copying the same number written another way (new token) is still not re-offered.
    clipboard.setClip('+49 (0)30 23125-417', newToken: '200');
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.paused);
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
    await tester.pumpAndSettle();
    expect(find.textContaining('23125 417'), findsNothing);

    // A different number is offered cleanly.
    clipboard.setClip('030 23125 418', newToken: '300');
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.paused);
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
    await tester.pumpAndSettle();
    expect(find.text('Call 030 23125 418'), findsOneWidget);

    // Nothing from the clipboard was ever stored in preferences or secrets.
    final prefs = container.read(preferencesProvider) as MemoryPreferencesStore;
    final secrets = container.read(secretStoreProvider) as MemorySecretStore;
    expect(prefs.values.values.join(' '), isNot(contains('23125')));
    expect(secrets.values.values.join(' '), isNot(contains('23125')));
  });

  testWidgets('several numbers in one text are shown to pick from, the fax named, and none is called (#1037)', (
    tester,
  ) async {
    final calls = _RecordingCalls();
    final clipboard = FakeDialClipboard(text: 'Tel 030 23125 417, Fax 030 23125 418', token: '100');
    final container = await pumpApp(
      tester,
      dialClipboard: clipboard,
      overrides: [callStarterProvider.overrideWithValue(calls)],
    );
    // Offered by itself
    expect(find.text('030 23125 417'), findsOneWidget);
    expect(find.bySemanticsLabel('030 23125 418, Fax'), findsOneWidget);
    await tester.tap(find.text('030 23125 417'));
    await tester.pumpAndSettle();
    expect(container.read(dialProvider).typed, '03023125417');

    // Used once, it does not come back by itself; Paste shows it again
    container.read(dialProvider.notifier).clear();
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.paused);
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
    await tester.pumpAndSettle();
    expect(find.text('030 23125 418'), findsNothing);
    expect(container.read(dialProvider.notifier).tryPasteNumber(clipboard.text!), isTrue);
    await tester.pumpAndSettle();
    expect(find.text('030 23125 418'), findsOneWidget);
    expect(container.read(dialProvider).typed, isEmpty);
    expect(calls.placed, isEmpty);
    // A key sets them aside
    container.read(dialProvider.notifier).key('0');
    await tester.pumpAndSettle();
    expect(find.text('030 23125 418'), findsNothing);
  });

  testWidgets('iOS detect-only mode: a tap on a text with several numbers shows them and calls none (#1037)', (
    tester,
  ) async {
    final calls = _RecordingCalls();
    final container = await pumpApp(
      tester,
      dialClipboard: FakeDialClipboard(
        text: 'Fax 030 23125 418, Tel 030 23125 417',
        token: '7',
        detectOnly: true,
        probablePhoneNumber: true,
      ),
      overrides: [callStarterProvider.overrideWithValue(calls)],
    );
    await tester.tap(find.text('Call copied number'));
    await tester.pumpAndSettle();
    expect(calls.placed, isEmpty);
    expect(container.read(dialProvider).choice, [
      (number: '03023125418', fax: true),
      (number: '03023125417', fax: false),
    ]);
    expect(find.text('030 23125 417'), findsOneWidget);
  });

  testWidgets('iOS detect-only mode never reads clipboard text on resume until the user taps', (tester) async {
    final calls = _RecordingCalls();
    final clipboard = FakeDialClipboard(
      text: '+49 (0)30 23125-417',
      token: '7',
      detectOnly: true,
      probablePhoneNumber: true,
    );
    final container = await pumpApp(
      tester,
      dialClipboard: clipboard,
      overrides: [callStarterProvider.overrideWithValue(calls)],
    );

    expect(find.text('Call copied number'), findsOneWidget);
    expect(find.text('Paste'), findsOneWidget);
    expect(clipboard.readTextCalls, 0, reason: 'iOS detectPatterns must not read clipboard string before tap');

    // Tapping Paste reads clipboard now and fills the dial pad.
    await tester.tap(find.text('Paste'));
    await tester.pumpAndSettle();
    expect(clipboard.readTextCalls, 1);
    expect(container.read(dialProvider).typed, '+493023125417');
    expect(find.text('Call copied number'), findsNothing);

    // Clear dial pad, copy a new number on iOS, resume, tap Call copied number.
    container.read(dialProvider.notifier).clear();
    await tester.pumpAndSettle();
    clipboard.setClip('030 23125 418', newToken: '8', isPhoneNumber: true);
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.paused);
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
    await tester.pumpAndSettle();
    expect(find.text('Call copied number'), findsOneWidget);
    expect(clipboard.readTextCalls, 1, reason: 'still not read until tap');

    await tester.tap(find.text('Call copied number'));
    await tester.pumpAndSettle();
    expect(clipboard.readTextCalls, 2);
    expect(calls.placed, ['03023125418']);

    // iOS takes a sign-in code for a phone number: Call puts it in the
    // field and calls nobody.
    container.read(dialProvider.notifier).clear();
    await tester.pumpAndSettle();
    clipboard.setClip('482 913', newToken: '9', isPhoneNumber: true);
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.paused);
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
    await tester.pumpAndSettle();
    await tester.tap(find.text('Call copied number'));
    await tester.pumpAndSettle();
    expect(calls.placed, ['03023125418']);
    expect(container.read(dialProvider).typed, '482913');
  });

  testWidgets('smart paste disappears when dismissed or when typing begins, and ignores sensitive clips', (
    tester,
  ) async {
    final clipboard = FakeDialClipboard(text: '030 23125 417', token: '1');
    await pumpApp(tester, dialClipboard: clipboard);
    expect(find.text('Call 030 23125 417'), findsOneWidget);

    // Dismissing hides it and prevents repeating on next resume.
    await tester.tap(find.bySemanticsLabel('Close'));
    await tester.pumpAndSettle();
    expect(find.text('Call 030 23125 417'), findsNothing);

    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.paused);
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
    await tester.pumpAndSettle();
    expect(find.text('Call 030 23125 417'), findsNothing);

    // New clip shows up, then disappears immediately when typing begins.
    clipboard.setClip('030 23125 418', newToken: '2');
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.paused);
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
    await tester.pumpAndSettle();
    expect(find.text('Call 030 23125 418'), findsOneWidget);

    await tester.tap(find.bySemanticsLabel('2'));
    await tester.pumpAndSettle();
    expect(find.text('Call 030 23125 418'), findsNothing);

    // Sensitive clipboard item (e.g. Android EXTRA_IS_SENSITIVE) is never offered.
    await tester.longPress(find.byIcon(NeoIcons.erase));
    await tester.pumpAndSettle();
    clipboard.setClip('030 23125 419', newToken: '3', isSensitive: true);
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.paused);
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
    await tester.pumpAndSettle();
    expect(find.textContaining('23125 419'), findsNothing);
  });

  testWidgets('switching Smart paste off in Settings -> Calls stops clipboard probing on resume', (tester) async {
    final clipboard = FakeDialClipboard(text: '030 23125 417', token: '1');
    final container = await pumpApp(tester, dialClipboard: clipboard);
    expect(find.text('Call 030 23125 417'), findsOneWidget);

    // Open Settings and toggle Smart paste off.
    await tester.tap(find.bySemanticsLabel('Settings'));
    await tester.pumpAndSettle();
    await tester.scrollUntilVisible(find.text('Smart paste'), 200);
    await tester.tap(find.text('Smart paste'));
    await tester.pumpAndSettle();
    expect(container.read(callSettingsProvider).value?.smartPaste, isFalse);

    // Return to dial pad.
    await tester.scrollUntilVisible(find.byIcon(NeoIcons.back), -200);
    await tester.ensureVisible(find.byIcon(NeoIcons.back));
    await tester.pumpAndSettle();
    await tester.tap(find.byIcon(NeoIcons.back));
    await tester.pumpAndSettle();
    expect(find.text('Call 030 23125 417'), findsNothing);

    final probesBefore = clipboard.probeCalls;
    clipboard.setClip('030 23125 420', newToken: '2');
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.paused);
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
    await tester.pumpAndSettle();
    expect(clipboard.probeCalls, probesBefore, reason: 'smart paste off must not probe the clipboard');
    expect(find.textContaining('23125 420'), findsNothing);

    // Diagnostics records only the boolean toggle, never any clipboard number.
    final diag = buildRedactedDiagnostics(
      timestamp: DateTime.utc(2026, 4, 17),
      systems: container.read(phoneSystemsProvider).value!,
      serverVersions: const {},
      themeMode: ThemeMode.light,
      locale: null,
      callSettings: container.read(callSettingsProvider).value!,
      notificationSettings: const NotificationSettings(),
      appLockSettings: const AppLockSettings(),
      permissions: null,
    );
    expect(diag, contains('smart_paste=false'));
    expect(diag, isNot(contains('23125')));
  });

  testWidgets('smart paste emergency number uses the emergency dialer handoff and fits 320x568 at 200 % text', (
    tester,
  ) async {
    final clipboard = FakeDialClipboard(text: '112', token: '9');
    final dialer = FakePhoneDialer(countryIsoValue: 'DE');
    await pumpApp(
      tester,
      size: const Size(320, 568),
      pixelRatio: 1,
      textScale: 2,
      dialClipboard: clipboard,
      overrides: [
        phoneDialerProvider.overrideWithValue(dialer),
        callStarterProvider.overrideWith((ref) => ref.watch(mobileCallServiceProvider)),
        callStateSourceProvider.overrideWith((ref) => ref.watch(mobileCallServiceProvider)),
      ],
    );
    expect(tester.takeException(), isNull);
    expect(find.text('Call 112'), findsOneWidget);

    await tester.tap(find.text('Call 112'));
    await tester.pumpAndSettle();
    expect(dialer.openedNumbers, ['112']);
  });

  testWidgets('resuming on another tab does not probe the clipboard until returning to Dial pad', (tester) async {
    final clipboard = FakeDialClipboard();
    await pumpApp(tester, dialClipboard: clipboard);

    await tester.tap(find.text('Chat'));
    await tester.pumpAndSettle();
    final probesOnChat = clipboard.probeCalls;

    clipboard.setClip('030 23125 417', newToken: '50');
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.paused);
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
    await tester.pumpAndSettle();
    expect(clipboard.probeCalls, probesOnChat, reason: 'do not probe clipboard while on Chat tab');

    await tester.tap(find.text('Dial pad'));
    await tester.pumpAndSettle();
    expect(clipboard.probeCalls, greaterThan(probesOnChat));
    expect(find.text('Call 030 23125 417'), findsOneWidget);
  });

  testWidgets('cold start with Smart paste persisted off never probes the clipboard', (tester) async {
    final clipboard = FakeDialClipboard(text: '030 23125 417', token: '1');
    await pumpApp(tester, dialClipboard: clipboard, extraPrefs: const {'call_settings': '{"smart_paste":false}'});

    expect(clipboard.probeCalls, 0, reason: 'persisted smart_paste=false must suppress cold-start clipboard probe');
    expect(find.textContaining('23125 417'), findsNothing);
  });

  testWidgets('typing while an offer is up marks that number handled so it does not return on next resume', (
    tester,
  ) async {
    final clipboard = FakeDialClipboard(text: '030 23125 417', token: '1');
    final container = await pumpApp(tester, dialClipboard: clipboard);
    expect(find.text('Call 030 23125 417'), findsOneWidget);

    // Typing hides the row and remembers the offered number.
    await tester.tap(find.bySemanticsLabel('2'));
    await tester.pumpAndSettle();
    expect(find.text('Call 030 23125 417'), findsNothing);

    container.read(dialProvider.notifier).clear();
    await tester.pumpAndSettle();
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.paused);
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
    await tester.pumpAndSettle();
    expect(find.text('Call 030 23125 417'), findsNothing);
  });
}
