import 'dart:async';
import 'dart:ui' show AppExitResponse;

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:neopbx/app/providers.dart';
import 'package:neopbx/core/logging/app_log.dart';
import 'package:neopbx/core/phone_systems/phone_system.dart';
import 'package:neopbx/core/platform/desktop_links.dart';
import 'package:neopbx/core/platform/desktop_window.dart';
import 'package:neopbx/features/calls/call_providers.dart';
import 'package:neopbx/features/calls/call_samples.dart';
import 'package:neopbx/features/calls/call_state.dart';
import 'package:neopbx/features/desktop/desktop_integration.dart';
import 'package:neopbx/features/desktop/desktop_providers.dart';
import 'package:neopbx/features/desktop/fax_printer/printer_controller.dart';
import 'package:neopbx/features/desktop/strip/strip_state.dart';
import 'package:neopbx/features/desktop/tray/system_tray.dart';
import 'package:neopbx/features/desktop/tray/tray_icon.dart';
import 'package:neopbx/features/desktop/tray/tray_model.dart';
import 'package:neopbx/features/desktop/tray/tray_providers.dart';
import 'package:neopbx/features/settings/settings_screen.dart';
import 'package:neopbx/l10n/gen/app_localizations_en.dart';

import '../../support/harness.dart';
import '../../support/settings.dart';
import '../../support/slow_log.dart';

/// Closing the window while the tray is there (P87): the first close says
/// once, in one sentence, that the app keeps running so calls still ring;
/// the answer becomes the setting "Keep running in the tray when you close
/// the window", on by default.

const _desktop = TargetPlatformVariant(<TargetPlatform>{TargetPlatform.linux});

class _HeldPage extends FaxPrinterController {
  @override
  PrinterView build() => const PrinterView(held: 'invoice');
}

class _Tray implements SystemTray {
  final _clicks = StreamController<String>.broadcast();

  void click(String id) => _clicks.add(id);

  @override
  Future<bool> set({required TrayIconImage icon, required String tooltip, required List<TrayItem> menu}) async => true;

  @override
  Future<void> remove() async {}

  @override
  Stream<String> get clicks => _clicks.stream;
}

class _Links implements DesktopLinks {
  const _Links();

  @override
  Future<List<String>> takeInitialLinks() async => const [];

  @override
  Future<bool> startedHidden() async => false;

  @override
  Future<String?> startServer() async => null;

  @override
  Stream<String> get links => const Stream.empty();
}

/// One screen whose both side edges are free.
const _screen = ScreenInfo(
  bounds: Rect.fromLTWH(0, 0, 1920, 1080),
  work: Rect.fromLTWH(0, 0, 1920, 1040),
  primary: true,
);

Future<void> _settle(WidgetTester tester) async {
  for (var i = 0; i < 10; i++) {
    await tester.pump(const Duration(milliseconds: 100));
  }
}

Future<(ProviderContainer, FixedDesktopWindow, _Tray)> _pump(
  WidgetTester tester, {
  Map<String, String> prefs = const {},
  bool printout = false,
  bool Function()? emergency,
  Stream<CallViewState?>? calls,
}) async {
  final window = FixedDesktopWindow(const DockCapabilities(DockMode.appBar), const [
    _screen,
  ], const Rect.fromLTWH(700, 200, 416, 720));
  final tray = _Tray();
  final container = await pumpApp(
    tester,
    size: const Size(416, 720),
    extraPrefs: {'desktop.dock': 'false', ...prefs},
    overrides: [
      desktopWindowProvider.overrideWithValue(window),
      desktopIntegrationProvider.overrideWithValue(
        DesktopIntegration(platform: TargetPlatform.android, environment: const {}),
      ),
      systemTrayProvider.overrideWithValue(tray),
      if (emergency != null) anyEmergencyUpProvider.overrideWithValue(emergency),
      if (calls != null) currentCallProvider.overrideWith((ref) => calls),
      if (printout) faxPrinterProvider.overrideWith(_HeldPage.new),
      desktopLinksProvider.overrideWithValue(const _Links()),
      // The icon is drawn from an image, which needs real time: not here.
      trayMarkToneProvider.overrideWith((ref) => Completer<TrayMarkTone>().future),
    ],
  );
  container.listen(trayProvider, (_, _) {});
  await _settle(tester);
  return (container, window, tray);
}

void main() {
  final l10n = AppLocalizationsEn();

  testWidgets('window close, tray Quit and native exit share one discard decision', (tester) async {
    final (_, window, tray) = await _pump(tester, printout: true);
    window.close();
    await _settle(tester);
    expect(find.text(l10n.desktopFaxQuitDiscard), findsOneWidget);
    expect(window.closing, isFalse, reason: 'a new start shows the question');
    await tester.tap(find.text(l10n.desktopFaxQuitBack));
    await _settle(tester);
    expect(window.events, isNot(contains('quit')));
    expect(window.closing, isFalse, reason: 'the app stays');
    tray.click(TrayAction.quit);
    await _settle(tester);
    final native = tester.binding.handleRequestAppExit();
    await _settle(tester);
    expect(find.text(l10n.desktopFaxQuitDiscard), findsOneWidget);
    await tester.tap(find.text(l10n.desktopFaxQuitDiscard));
    await _settle(tester);
    expect(find.text(l10n.desktopFaxQuitDiscard), findsNothing);
    expect(await native, AppExitResponse.exit);
    expect(window.closing, isTrue, reason: 'a new start waits for the end');
    expect(window.events.where((event) => event == 'quit'), hasLength(1));
    expect(await tester.binding.handleRequestAppExit(), AppExitResponse.exit);
  }, variant: _desktop);

  testWidgets('Quit never ends the app during an emergency call, also one dialled while the app closes', (
    tester,
  ) async {
    // Looked at as Quit begins, and again once the app could end
    final up = [true, false, true];
    final (container, window, _) = await _pump(tester, emergency: () => up.isNotEmpty && up.removeAt(0));
    final quit = container.read(desktopQuitProvider);
    for (var i = 0; i < 2; i++) {
      window.events.clear();
      final native = tester.binding.handleRequestAppExit();
      await _settle(tester);
      expect(await native, AppExitResponse.cancel);
      expect(window.events, ['show'], reason: 'the call is there to hang up');
      expect(window.closing, isFalse);
    }
    expect(up, isEmpty);
    final over = quit();
    await _settle(tester);
    expect(await over, isTrue);
  }, variant: _desktop);

  testWidgets('closing the window without a tray during an emergency call shows the call', (tester) async {
    var up = false;
    final calls = StreamController<CallViewState?>();
    addTearDown(calls.close);
    final (_, window, _) = await _pump(tester, emergency: () => up, calls: calls.stream);
    expect(window.closeToTray, isFalse);
    up = true;
    calls.add(CallSamples.active);
    await _settle(tester);
    expect(window.closeToTray, isTrue, reason: 'or the system closes it, and the app with it');
    window.close();
    await _settle(tester);
    expect(window.events, ['show']);
    expect(find.byKey(const ValueKey('tray-close')), findsNothing);
    up = false;
    calls.add(null);
    await _settle(tester);
    expect(window.closeToTray, isFalse);
  }, variant: _desktop);

  testWidgets('closing the window while an emergency call is still being placed keeps the app', (tester) async {
    var up = false;
    final (container, window, _) = await _pump(tester, emergency: () => up);
    up = true;
    container.read(systemsInEmergencyProvider.notifier).set({'fernhill'});
    await _settle(tester);
    expect(window.closeToTray, isTrue);
    window.close();
    await _settle(tester);
    expect(window.events, ['show']);
  }, variant: _desktop);

  testWidgets('an emergency call dialled while the log is written keeps the app', (tester) async {
    var up = false;
    final (_, window, tray) = await _pump(tester, emergency: () => up);
    appLog = SlowLog(() => up = true);
    addTearDown(() => appLog = null);
    tray.click(TrayAction.quit);
    await _settle(tester);
    expect(window.events, ['show']);
    expect(window.closing, isFalse);
    // Over, and Quit asked again
    appLog = SlowLog(() => up = false);
    up = false;
    tray.click(TrayAction.quit);
    await _settle(tester);
    expect(window.events, ['show', 'quit']);
  }, variant: _desktop);

  testWidgets('the first close asks once; Keep running hides the window now and at every close after', (tester) async {
    final (container, window, _) = await _pump(tester);
    window.close();
    await _settle(tester);
    expect(find.byKey(const ValueKey('tray-close')), findsOneWidget);
    // The question and its two answers, nothing that repeats the question.
    final words = find.descendant(of: find.byKey(const ValueKey('tray-close')), matching: find.byType(Text));
    expect(words.evaluate().map((e) => (e.widget as Text).data).toList(), [
      l10n.desktopKeepInTray,
      l10n.desktopTrayKeepRunning,
      l10n.desktopTrayQuit,
    ]);
    expect(window.events, isEmpty, reason: 'nothing happens before the person answers');

    await tester.tap(find.byKey(const ValueKey('tray-close-keep')));
    await _settle(tester);
    expect(window.events, ['hide']);
    expect(container.read(desktopSettingsProvider).value!.keepInTray, isTrue);
    expect(await container.read(preferencesProvider).getString(trayCloseToldKey), 'true');

    window.close();
    await _settle(tester);
    expect(find.byKey(const ValueKey('tray-close')), findsNothing, reason: 'said once');
    expect(window.events, ['hide', 'hide']);
  }, variant: _desktop);

  testWidgets('closing again while the question is open asks nothing more', (tester) async {
    final (_, window, _) = await _pump(tester);
    window
      ..close()
      ..close();
    await _settle(tester);
    window.close();
    await _settle(tester);
    expect(find.byKey(const ValueKey('tray-close')), findsOneWidget);
    await tester.tap(find.byKey(const ValueKey('tray-close-keep')));
    await _settle(tester);
    expect(find.byKey(const ValueKey('tray-close')), findsNothing);
    expect(window.events, ['hide']);
  }, variant: _desktop);

  testWidgets('closed from the panel while minimized, the window comes back for the question', (tester) async {
    final (_, window, _) = await _pump(tester);
    window
      ..shown = false
      ..close();
    await _settle(tester);
    expect(find.byKey(const ValueKey('tray-close')), findsOneWidget);
    expect(window.events, ['show']);
  }, variant: TargetPlatformVariant.only(TargetPlatform.linux));

  testWidgets('a wide window asks too', (tester) async {
    final (_, window, _) = await _pump(tester);
    tester.view.physicalSize = const Size(1200, 800) * tester.view.devicePixelRatio;
    await _settle(tester);
    window.close();
    await _settle(tester);
    await tester.tap(find.byKey(const ValueKey('tray-close-keep')));
    await _settle(tester);
    expect(window.events, ['hide']);
  }, variant: _desktop);

  testWidgets('a docked strip opens its column for the question', (tester) async {
    final (container, window, _) = await _pump(tester, prefs: {'desktop.dock': 'true'});
    container.read(stripProvider.notifier).fold();
    await _settle(tester);
    expect(container.read(stripProvider).expanded, isFalse);
    window.close();
    await _settle(tester);
    expect(container.read(stripProvider).expanded, isTrue);
    expect(find.byKey(const ValueKey('tray-close')), findsOneWidget);
    expect(tester.takeException(), isNull, reason: 'nothing runs over');
  }, variant: _desktop);

  testWidgets('Quit at the first close quits, and turns the setting off so later closes quit too', (tester) async {
    final (container, window, _) = await _pump(tester);
    window.close();
    await _settle(tester);
    await tester.tap(find.byKey(const ValueKey('tray-close-quit')));
    await _settle(tester);
    expect(window.events, ['quit']);
    expect(container.read(desktopSettingsProvider).value!.keepInTray, isFalse);

    window.close();
    await _settle(tester);
    expect(find.byKey(const ValueKey('tray-close')), findsNothing);
    expect(window.events, ['quit', 'quit']);
  }, variant: _desktop);

  testWidgets('dismissing the question leaves the window open and asks again at the next close', (tester) async {
    final (_, window, _) = await _pump(tester);
    window.close();
    await _settle(tester);
    await tester.tap(find.bySemanticsLabel('Close').last);
    await _settle(tester);
    expect(window.events, isEmpty);

    window.close();
    await _settle(tester);
    expect(find.byKey(const ValueKey('tray-close')), findsOneWidget);
  }, variant: _desktop);

  testWidgets('the setting is in Settings while the tray is there, and decides the close', (tester) async {
    final (container, window, _) = await _pump(tester, prefs: {trayCloseToldKey: 'true'});
    container.read(stripProvider.notifier).show(StripSection.settings);
    await _settle(tester);
    await openSettingsTopic(tester, 'computer');
    expect(find.byKey(const ValueKey('desktop-keep-in-tray')), findsNothing, reason: 'no tray yet: no dead control');

    container.read(trayShownProvider.notifier).set(true);
    await _settle(tester);
    await tester.dragUntilVisible(
      find.byKey(const ValueKey('desktop-keep-in-tray')),
      find.byType(SettingsScreen),
      const Offset(0, -200),
    );
    await _settle(tester);
    await tester.tap(find.byKey(const ValueKey('desktop-keep-in-tray')));
    await _settle(tester);
    expect(container.read(desktopSettingsProvider).value!.keepInTray, isFalse);

    window.close();
    await _settle(tester);
    expect(window.events, ['quit']);
  }, variant: _desktop);

  testWidgets('phone links sit below startup and before docking in This computer', (tester) async {
    final (container, _, _) = await _pump(tester);
    container.read(stripProvider.notifier).show(StripSection.settings);
    await _settle(tester);
    await openSettingsTopic(tester, 'computer');
    await tester.dragUntilVisible(
      find.byKey(const ValueKey('desktop-dock')),
      find.byType(SettingsScreen),
      const Offset(0, -200),
    );
    await _settle(tester);
    final links = tester.getRect(find.byKey(const ValueKey('desktop-open-links')));
    expect(tester.getRect(find.byKey(const ValueKey('desktop-start-at-sign-in'))).bottom, lessThanOrEqualTo(links.top));
    expect(links.bottom, lessThanOrEqualTo(tester.getRect(find.byKey(const ValueKey('desktop-dock'))).top));
    expect(find.text(l10n.desktopSettingsKeyboard), findsNothing);
  }, variant: _desktop);

  testWidgets('Dock to the screen edge in the tray menu docks at a free edge, and undocks', (tester) async {
    final (container, window, tray) = await _pump(tester);
    expect(container.read(trayViewProvider).menu.where((i) => i.id == TrayAction.dock).single.checked, isFalse);
    tray.click(TrayAction.dock);
    await _settle(tester);
    expect(container.read(desktopSettingsProvider).value!.dockToEdge, isTrue);
    expect(window.events, ['show']);
    expect(container.read(trayViewProvider).menu.where((i) => i.id == TrayAction.dock).single.checked, isTrue);

    tray.click(TrayAction.dock);
    await _settle(tester);
    expect(container.read(desktopSettingsProvider).value!.dockToEdge, isFalse);
  }, variant: _desktop);

  test('the menu has no dock item where the system cannot dock', () {
    TrayView view(bool? docked) => trayView(
      l10n: l10n,
      call: null,
      systems: PhoneSystems.empty,
      status: null,
      recent: const [],
      count: 0,
      docked: docked,
    );
    expect(view(null).menu.map((i) => i.id), isNot(contains(TrayAction.dock)));
    expect(view(false).menu.map((i) => i.id).toList(), ['state', '', 'show', 'dock', 'settings', 'quit']);
    expect(view(true).menu.singleWhere((i) => i.id == TrayAction.dock).checked, isTrue);
  });
}
