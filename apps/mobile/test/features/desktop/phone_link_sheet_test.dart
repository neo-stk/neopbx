import 'dart:async';

import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:neopbx/app/router.dart';
import 'package:neopbx/features/calls/call_providers.dart';
import 'package:neopbx/features/desktop/desktop_link.dart';
import 'package:neopbx/features/desktop/desktop_settings_section.dart';
import 'package:neopbx/features/desktop/phone_link_sheet.dart';
import 'package:neopbx/features/dialpad/dial_controller.dart';

import '../../support/harness.dart';
import '../../support/settings.dart';

class _Starter implements CallStarter {
  final calls = <String>[];

  @override
  Future<void> call(String target) async => calls.add(target);
}

void main() {
  const link = PhoneLink(number: '+493023125417', scheme: 'tel');

  Future<void> open(WidgetTester tester, ProviderContainer container) async {
    final router = container.read(routerProvider);
    final context = router.routerDelegate.navigatorKey.currentContext!;
    unawaited(showPhoneLinkSheet(context, link));
    await tester.pumpAndSettle();
  }

  testWidgets('a phone link calls only when the person clicks Call', (tester) async {
    final starter = _Starter();
    final container = await pumpApp(tester, overrides: [callStarterProvider.overrideWithValue(starter)]);
    await open(tester, container);
    expect(find.byKey(const ValueKey('phone-link-sheet')), findsOneWidget);
    expect(find.text('+49 30 23125 417'), findsOneWidget);
    expect(find.text('From a tel: link'), findsOneWidget);
    expect(starter.calls, isEmpty, reason: 'a link never calls by itself');
    await tester.tap(find.byKey(const ValueKey('phone-link-call')));
    await tester.pumpAndSettle();
    expect(starter.calls, ['+493023125417']);
    expect(find.byKey(const ValueKey('phone-link-sheet')), findsNothing);
  });

  testWidgets('a link to an emergency number says so, and Enter alone calls nobody (#1184)', (tester) async {
    final starter = _Starter();
    final container = await pumpApp(
      tester,
      overrides: [
        callStarterProvider.overrideWithValue(starter),
        emergencyNumberProvider.overrideWithValue((n) async => n == '112' ? '112' : null),
      ],
    );
    final context = container.read(routerProvider).routerDelegate.navigatorKey.currentContext!;
    unawaited(showPhoneLinkSheet(context, const PhoneLink(number: '112', scheme: 'tel')));
    await tester.pumpAndSettle();
    expect(find.text('This is an emergency number. Check it before you call.'), findsOneWidget);
    await tester.sendKeyEvent(LogicalKeyboardKey.enter);
    await tester.sendKeyEvent(LogicalKeyboardKey.space);
    await tester.sendKeyEvent(LogicalKeyboardKey.numpadEnter);
    await tester.pumpAndSettle();
    expect(starter.calls, isEmpty, reason: 'no button has the focus');
    expect(find.byKey(const ValueKey('phone-link-sheet')), findsOneWidget);
    await tester.tap(find.byKey(const ValueKey('phone-link-call')));
    await tester.pumpAndSettle();
    expect(starter.calls, ['112'], reason: 'a click on Call places it');
  });

  testWidgets('any other number shows no emergency sentence', (tester) async {
    final container = await pumpApp(
      tester,
      overrides: [
        callStarterProvider.overrideWithValue(_Starter()),
        emergencyNumberProvider.overrideWithValue((n) async => n == '112' ? '112' : null),
      ],
    );
    await open(tester, container);
    expect(find.byKey(const ValueKey('phone-link-emergency')), findsNothing);
  });

  testWidgets('a second link while the first is asked does not take its place', (tester) async {
    final starter = _Starter();
    final container = await pumpApp(tester, overrides: [callStarterProvider.overrideWithValue(starter)]);
    await open(tester, container);
    final context = container.read(routerProvider).routerDelegate.navigatorKey.currentContext!;
    unawaited(showPhoneLinkSheet(context, const PhoneLink(number: '+493023125999', scheme: 'tel')));
    await tester.pumpAndSettle();
    expect(find.byKey(const ValueKey('phone-link-sheet')), findsOneWidget);
    expect(find.text('+49 30 23125 999'), findsNothing);
    await tester.tap(find.byKey(const ValueKey('phone-link-call')));
    await tester.pumpAndSettle();
    expect(starter.calls, ['+493023125417'], reason: 'the call goes to the number the person read');
    // Once answered, the next link is asked again.
    unawaited(showPhoneLinkSheet(context, const PhoneLink(number: '+493023125999', scheme: 'tel')));
    await tester.pumpAndSettle();
    expect(find.text('+49 30 23125 999'), findsOneWidget);
  });

  testWidgets('two links in the same moment open one question', (tester) async {
    final starter = _Starter();
    final container = await pumpApp(tester, overrides: [callStarterProvider.overrideWithValue(starter)]);
    final context = container.read(routerProvider).routerDelegate.navigatorKey.currentContext!;
    unawaited(showPhoneLinkSheet(context, link));
    unawaited(showPhoneLinkSheet(context, const PhoneLink(number: '+493023125999', scheme: 'tel')));
    await tester.pumpAndSettle();
    expect(find.byKey(const ValueKey('phone-link-sheet')), findsOneWidget);
    expect(find.text('+49 30 23125 417'), findsOneWidget);
  });

  testWidgets('Put in dial pad puts the number in the dial field and calls nobody', (tester) async {
    final starter = _Starter();
    final container = await pumpApp(tester, overrides: [callStarterProvider.overrideWithValue(starter)]);
    await open(tester, container);
    await tester.tap(find.text('Put in dial pad'));
    await tester.pumpAndSettle();
    expect(container.read(dialProvider).typed, '+493023125417');
    expect(starter.calls, isEmpty);
  });

  testWidgets('without a signed-in phone system the link says what to do first', (tester) async {
    final starter = _Starter();
    final container = await pumpApp(
      tester,
      systems: [fernhill(signedIn: false)],
      overrides: [callStarterProvider.overrideWithValue(starter)],
    );
    await open(tester, container);
    expect(find.text('Add a phone system first, then open the link again.'), findsOneWidget);
    expect(find.byKey(const ValueKey('phone-link-call')), findsNothing);
  });

  testWidgets('Settings show start and phone links on a computer', (tester) async {
    final container = await pumpApp(tester);
    final router = container.read(routerProvider);
    router.go('/settings');
    await tester.pumpAndSettle();
    await openSettingsTopic(tester, 'computer');
    await tester.scrollUntilVisible(find.byType(DesktopSettingsSection), 300);
    expect(find.text('Start at sign-in'), findsOneWidget);
  }, variant: TargetPlatformVariant.only(TargetPlatform.linux));

  testWidgets('Settings show no computer settings on a phone', (tester) async {
    final container = await pumpApp(tester);
    container.read(routerProvider).go('/settings');
    await tester.pumpAndSettle();
    expect(find.byType(DesktopSettingsSection), findsNothing);
  });
}
