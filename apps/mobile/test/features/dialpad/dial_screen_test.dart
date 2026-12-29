import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:neopbx/app/providers.dart';
import 'package:neopbx/core/platform/dial_clipboard.dart';
import 'package:neopbx/core/platform/phone_platform.dart';
import 'package:neopbx/design/design.dart';
import 'package:neopbx/features/calls/call_providers.dart';
import 'package:neopbx/features/dialpad/dial_contacts.dart';
import 'package:neopbx/features/dialpad/dial_controller.dart';
import 'package:neopbx/features/dialpad/dial_screen.dart';

import '../../support/harness.dart';

class _Calls implements CallStarter {
  final placed = <String>[];

  @override
  Future<void> call(String target) async => placed.add(target);
}

/// A phonebook that never answers.
class _LoadingContacts implements DialContactsRepository {
  const _LoadingContacts();

  @override
  Future<List<DialContact>> candidates(String query) => Completer<List<DialContact>>().future;

  @override
  Future<DialContact?> lastDialled() async => null;
}

Finder _key(String label) => find.bySemanticsLabel(label);

void main() {
  testWidgets('the keys type a number that is shown in groups', (tester) async {
    await pumpApp(tester);
    for (final d in '03023125417'.split('')) {
      await tester.tap(_key(d));
    }
    await tester.pumpAndSettle();
    expect(find.text('030 23125 41'), findsOneWidget, reason: 'all but the newest digit');
    expect(find.text('7'), findsWidgets);
    expect(find.bySemanticsLabel('030 23125 417'), findsOneWidget);
  });

  testWidgets('the typed number steps down from 44 to 32 to 24 px', (tester) async {
    final container = await pumpApp(tester);
    double size() => tester
        .widget<Text>(find.descendant(of: find.byType(TypedNumber), matching: find.byType(Text)).first)
        .style!
        .fontSize!;
    container.read(dialProvider.notifier).paste('202');
    await tester.pumpAndSettle();
    expect(size(), NeoType.size6);
    container.read(dialProvider.notifier).paste('+493023125417');
    await tester.pumpAndSettle();
    expect(size(), NeoType.size5);
    container.read(dialProvider.notifier).paste('+4930231254170049302312541');
    await tester.pumpAndSettle();
    expect(size(), NeoType.size4);
    expect(tester.takeException(), isNull);
  });

  testWidgets('holding 0 types a plus only at the start, erase deletes, holding erase clears', (tester) async {
    final container = await pumpApp(tester);
    await tester.longPress(_key('0'));
    await tester.tap(_key('3'));
    await tester.longPress(_key('0'));
    await tester.pumpAndSettle();
    expect(container.read(dialProvider).typed, '+30', reason: 'after the start, holding 0 types a 0');
    await tester.tap(_key('Delete the last character'));
    expect(container.read(dialProvider).typed, '+3');
    await tester.tap(_key('5'));
    await tester.longPress(_key('Delete the last character'));
    expect(container.read(dialProvider).typed, '');
  });

  testWidgets('matches show while typing and the Call button calls the best one', (tester) async {
    final calls = _Calls();
    final container = await pumpApp(tester, overrides: [callStarterProvider.overrideWithValue(calls)]);
    await tester.tap(_key('2'));
    await tester.tap(_key('0'));
    await tester.tap(_key('2'));
    await tester.pumpAndSettle();
    expect(find.text('Lea Brandt'), findsOneWidget);
    expect(find.bySemanticsLabel('Call Lea Brandt'), findsWidgets);
    await tester.tap(find.byType(CallButton));
    await tester.pumpAndSettle();
    expect(calls.placed, ['202']);
    container.read(dialProvider.notifier).paste('0301234');
    await tester.pumpAndSettle();
    await tester.tap(find.byType(CallButton));
    await tester.pumpAndSettle();
    expect(calls.placed.last, '0301234');
  });

  testWidgets("a typed national number is the phone system's country's, not a German contact's", (tester) async {
    final calls = _Calls();
    final container = await pumpApp(
      tester,
      overrides: [
        callStarterProvider.overrideWithValue(calls),
        systemCountryProvider.overrideWith((ref) async => 'AT'),
      ],
    );
    container.read(dialProvider.notifier).paste('03023125417');
    await tester.pumpAndSettle();
    expect(find.bySemanticsLabel('Call Nordlicht Bäckerei'), findsNothing);
    await tester.tap(find.byType(CallButton));
    await tester.pumpAndSettle();
    expect(calls.placed, ['03023125417']);
  });

  testWidgets('a typed number is called while the contacts still load', (tester) async {
    final calls = _Calls();
    final container = await pumpApp(
      tester,
      overrides: [
        callStarterProvider.overrideWithValue(calls),
        dialContactsProvider.overrideWithValue(const _LoadingContacts()),
      ],
    );
    container.read(dialProvider.notifier).paste('112');
    await tester.pump();
    await tester.tap(find.byType(CallButton));
    await tester.pump();
    expect(calls.placed, ['112']);
  });

  testWidgets('with nothing typed Call fills in the last number', (tester) async {
    final calls = _Calls();
    final container = await pumpApp(tester, overrides: [callStarterProvider.overrideWithValue(calls)]);
    expect(find.bySemanticsLabel('Call, fills in Lea Brandt'), findsOneWidget);
    await tester.tap(find.byType(CallButton));
    await tester.pumpAndSettle();
    expect(container.read(dialProvider).typed, '202');
    expect(calls.placed, isEmpty);
  });

  testWidgets('a typed name without a match cannot be called', (tester) async {
    final container = await pumpApp(
      tester,
      overrides: [dialContactsProvider.overrideWithValue(const FakeDialContacts(empty: true))],
    );
    container.read(dialProvider.notifier).type('Zed');
    await tester.pumpAndSettle();
    final button = tester.widget<CallButton>(find.byType(CallButton));
    expect(button.onPressed, isNull);
  });

  testWidgets('the dial pad meets the tap target and label guidelines', (tester) async {
    final handle = tester.ensureSemantics();
    await pumpApp(tester);
    // The design's smallest target is 44 px (NeoSize.touch), as Apple asks.
    await expectLater(tester, meetsGuideline(iOSTapTargetGuideline));
    await expectLater(tester, meetsGuideline(labeledTapTargetGuideline));
    // Contrast is checked on the colour pairs (test/design/contrast_test.dart):
    // the guideline samples anti-aliased pixels and misreads 12 px text.
    handle.dispose();
  });

  testWidgets(
    'the dial pad fits every phone and tablet size, both orientations, 200 % text and RTL without scrolling',
    (tester) async {
      final cases = <(Size, double, Locale?)>[
        (const Size(320, 568), 1.0, null),
        (const Size(320, 568), 2.0, null),
        (const Size(390, 844), 1.0, null),
        (const Size(390, 844), 2.0, null),
        (const Size(430, 932), 1.0, null),
        (const Size(430, 932), 2.0, null),
        (const Size(568, 320), 1.0, null),
        (const Size(844, 390), 1.0, null),
        (const Size(932, 430), 1.0, null),
        (const Size(768, 1024), 1.0, null),
        (const Size(1024, 768), 1.0, null),
        (const Size(390, 844), 1.0, const Locale('ar')),
        // Portrait phone while the soft keyboard is still closing after sign-in.
        (const Size(392, 460), 1.0, null),
      ];
      for (final (size, scale, locale) in cases) {
        await pumpApp(tester, size: size, pixelRatio: 1, textScale: scale, locale: locale);
        expect(tester.takeException(), isNull, reason: '$size at $scale ($locale)');
        expect(
          find.descendant(of: find.byType(DialScreen), matching: find.byType(Scrollable)),
          findsNothing,
          reason: 'dial screen must fit without scrolling at $size ($scale)',
        );
        expect(find.bySemanticsLabel('5'), findsOneWidget);
        // Letters under the digits and + under 0 must be visible on every size.
        expect(find.text('ABC'), findsOneWidget, reason: 'letters must appear on 2 at $size ($scale)');
        expect(find.text('WXYZ'), findsOneWidget, reason: 'letters must appear on 9 at $size ($scale)');
        expect(find.text('+'), findsOneWidget, reason: '+ must appear under 0 at $size ($scale)');
      }
    },
  );

  testWidgets('dial pad keys scale with screen height and stay within comfortable bounds', (tester) async {
    Future<(double keySize, double digitSize, double gridHeight)> measure(Size size) async {
      await pumpApp(tester, size: size, pixelRatio: 1);
      final pad = tester.widget<DialPad>(find.byType(DialPad));
      final key2 = tester.widget<DialKey>(find.byWidgetPredicate((w) => w is DialKey && w.digit == '2'));
      final digitText = tester.widget<Text>(find.descendant(of: find.byWidget(key2), matching: find.text('2')));
      final rect = tester.getRect(find.byType(DialPad));
      return (pad.keySize, digitText.style!.fontSize!, rect.height);
    }

    final small = await measure(const Size(320, 568));
    final large = await measure(const Size(430, 932));

    expect(small.$1, greaterThanOrEqualTo(48.0), reason: 'keys stay comfortable to tap on smallest phone');
    expect(large.$1, greaterThan(small.$1), reason: 'keys grow on a larger phone');
    expect(large.$1, lessThanOrEqualTo(DialPadLayout.maxKey), reason: 'keys do not look inflated');
    expect(large.$2, greaterThan(small.$2), reason: 'digits scale with keys');
    expect(large.$3, greaterThan(420), reason: 'key grid fills the vertical space on a large phone');
  });

  testWidgets('long-press on typed number offers Paste, cleans formatting and extracts numbers from sentences', (
    tester,
  ) async {
    final clipboard = FakeDialClipboard(text: '+49 (0)30 23125-417');
    await pumpApp(tester, dialClipboard: clipboard);

    final menuPaste = find.descendant(of: find.byType(AdaptiveTextSelectionToolbar), matching: find.text('Paste'));
    await tester.longPress(find.byType(TypedNumber));
    await tester.pumpAndSettle();
    expect(menuPaste, findsOneWidget);

    await tester.tap(menuPaste);
    await tester.pumpAndSettle();
    expect(find.bySemanticsLabel('+49 30 23125 417'), findsOneWidget);

    clipboard.text = 'call me on 030 23125 417 tomorrow';
    await tester.longPress(find.byType(TypedNumber));
    await tester.pumpAndSettle();
    await tester.tap(menuPaste);
    await tester.pumpAndSettle();
    expect(find.bySemanticsLabel('030 23125 417'), findsOneWidget);
  });

  testWidgets('hardware keyboard Ctrl+V and Cmd+V paste without typing the letter v', (tester) async {
    final clipboard = FakeDialClipboard(text: 'tel:+49 (0)30 23125-417');
    final container = await pumpApp(tester, dialClipboard: clipboard);

    await tester.sendKeyDownEvent(LogicalKeyboardKey.controlLeft);
    await tester.sendKeyDownEvent(LogicalKeyboardKey.keyV);
    await tester.sendKeyUpEvent(LogicalKeyboardKey.keyV);
    await tester.sendKeyUpEvent(LogicalKeyboardKey.controlLeft);
    await tester.pumpAndSettle();

    expect(container.read(dialProvider).typed, '+493023125417');
    expect(find.bySemanticsLabel('+49 30 23125 417'), findsOneWidget);

    clipboard.text = '030 23125 418';
    await tester.sendKeyDownEvent(LogicalKeyboardKey.metaLeft);
    await tester.sendKeyDownEvent(LogicalKeyboardKey.keyV);
    await tester.sendKeyUpEvent(LogicalKeyboardKey.keyV);
    await tester.sendKeyUpEvent(LogicalKeyboardKey.metaLeft);
    await tester.pumpAndSettle();

    expect(container.read(dialProvider).typed, '03023125418');
  });

  testWidgets('pasting a non-number refuses with a clear sentence and keeps typed digits', (tester) async {
    final clipboard = FakeDialClipboard(text: 'Meeting on 17.04.2026 at 14:30');
    final container = await pumpApp(tester, dialClipboard: clipboard);

    await tester.tap(_key('2'));
    await tester.tap(_key('0'));
    await tester.tap(_key('2'));
    await tester.pumpAndSettle();

    await tester.longPress(find.byType(TypedNumber));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Paste'));
    await tester.pumpAndSettle();

    expect(find.text('That does not contain a phone number.'), findsOneWidget);
    expect(container.read(dialProvider).typed, '202');

    // Typing clears the refusal notice.
    await tester.tap(_key('3'));
    await tester.pumpAndSettle();
    expect(find.text('That does not contain a phone number.'), findsNothing);
    expect(container.read(dialProvider).typed, '2023');
  });

  testWidgets('a pasted emergency number takes the same emergency handoff path as a typed one', (tester) async {
    final clipboard = FakeDialClipboard(text: 'tel:112;phone-context=+49');
    final dialer = FakePhoneDialer(countryIsoValue: 'DE');
    await pumpApp(
      tester,
      dialClipboard: clipboard,
      overrides: [
        phoneDialerProvider.overrideWithValue(dialer),
        callStarterProvider.overrideWith((ref) => ref.watch(mobileCallServiceProvider)),
        callStateSourceProvider.overrideWith((ref) => ref.watch(mobileCallServiceProvider)),
      ],
    );

    final menuPaste = find.descendant(of: find.byType(AdaptiveTextSelectionToolbar), matching: find.text('Paste'));
    await tester.longPress(find.byType(TypedNumber));
    await tester.pumpAndSettle();
    await tester.tap(menuPaste);
    await tester.pumpAndSettle();
    expect(find.bySemanticsLabel('112'), findsOneWidget);

    await tester.tap(find.byType(CallButton));
    await tester.pumpAndSettle();
    expect(dialer.openedNumbers, ['112']);
  });

  testWidgets('only a phone hands emergency numbers to its own dialer, a computer calls them (#1098)', (tester) async {
    final container = await pumpApp(tester);
    try {
      for (final platform in TargetPlatform.values) {
        debugDefaultTargetPlatformOverride = platform;
        container.invalidate(mobileCallServiceProvider);
        final computer = {TargetPlatform.linux, TargetPlatform.macOS, TargetPlatform.windows}.contains(platform);
        expect(container.read(mobileCallServiceProvider).emergencyToPhoneDialer, !computer, reason: '$platform');
      }
    } finally {
      debugDefaultTargetPlatformOverride = null;
    }
  });
}
