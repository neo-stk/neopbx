import 'dart:async';

import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:neopbx/app/router.dart';
import 'package:neopbx/features/calls/call_providers.dart';
import 'package:neopbx/features/calls/call_samples.dart';
import 'package:neopbx/features/calls/call_screens.dart';
import 'package:neopbx/features/calls/call_state.dart';
import 'package:neopbx/features/desktop/strip/strip_shell.dart';
import 'package:neopbx/features/desktop/strip/strip_state.dart';
import 'package:neopbx/features/settings/settings_screen.dart';
import 'package:neopbx/features/shell/home_shell.dart';

import '../../support/harness.dart';

class _Calls implements CallStateSource {
  final _changes = StreamController<CallViewState?>.broadcast(sync: true);

  @override
  CallViewState? current;

  void put(CallViewState? call) => _changes.add(current = call);

  @override
  Stream<CallViewState?> get changes => _changes.stream;

  @override
  CallActions get actions => CallActions.none;

  @override
  bool get microphoneAllowed => true;
}

void main() {
  late _Calls calls;
  setUp(() => calls = _Calls());

  Future<void> open(WidgetTester tester, {Size size = const Size(390, 844)}) async {
    final container = await pumpApp(tester, size: size, overrides: [callStateSourceProvider.overrideWithValue(calls)]);
    unawaited(container.read(routerProvider).push('/settings'));
    await tester.pumpAndSettle();
    expect(find.byType(SettingsScreen), findsOneWidget);
  }

  Future<void> put(WidgetTester tester, CallViewState? call) async {
    calls.put(call);
    await tester.pumpAndSettle();
  }

  Finder hangUp() => find.descendant(of: find.byType(CallView), matching: find.text('Hang up'));

  testWidgets('the question beside an emergency call comes to the front, also where the person looks elsewhere', (
    tester,
  ) async {
    const call = CallViewState(
      party: CallParty(name: '112', number: '112'),
      phase: CallPhase.active,
      emergency: true,
    );
    const asks = CallViewState(
      party: CallParty(name: '112', number: '112'),
      phase: CallPhase.active,
      emergency: true,
      asksBesideEmergency: true,
    );
    final question = find.text('Stay in the emergency call');
    final container = await pumpApp(tester, overrides: [callStateSourceProvider.overrideWithValue(calls)]);
    await put(tester, call);
    container.read(callBrowsingProvider.notifier).set(true);
    await tester.pumpAndSettle();
    await put(tester, asks);
    expect(question.hitTestable(), findsOneWidget);
    await put(tester, call);
    // Under a page
    container.read(callBrowsingProvider.notifier).set(true);
    unawaited(container.read(routerProvider).push('/settings'));
    await tester.pumpAndSettle();
    await put(tester, asks);
    expect(question.hitTestable(), findsOneWidget);
    expect(hangUp().hitTestable(), findsOneWidget);
  });

  testWidgets('a call comes above Settings, and leaves the person where they were', (tester) async {
    await open(tester);
    await tester.drag(find.byType(SettingsScreen), const Offset(0, -400));
    await tester.pumpAndSettle();
    final place = tester.state<ScrollableState>(find.byType(Scrollable).last).position.pixels;
    expect(place, greaterThan(0));

    await put(tester, CallSamples.incoming);
    expect(find.text('Answer'), findsOneWidget);
    await put(tester, CallSamples.active);
    expect(hangUp(), findsOneWidget);
    expect(find.byType(SettingsScreen), findsNothing);

    await put(tester, null);
    expect(find.byType(CallView), findsNothing);
    expect(find.byType(SettingsScreen), findsOneWidget);
    expect(tester.state<ScrollableState>(find.byType(Scrollable).last).position.pixels, place);
  });

  testWidgets('it comes above a dialog with typed words, which are still there afterwards', (tester) async {
    await open(tester);
    final context = tester.element(find.byType(SettingsScreen));
    unawaited(
      showDialog<void>(
        context: context,
        builder: (_) => const Dialog(child: TextField(key: ValueKey('note'))),
      ),
    );
    await tester.pumpAndSettle();
    await tester.enterText(find.byKey(const ValueKey('note')), 'half a sentence');
    await put(tester, CallSamples.ringingOut);
    expect(find.byKey(const ValueKey('note')), findsNothing);
    expect(hangUp(), findsOneWidget);
    await put(tester, null);
    expect(find.text('half a sentence'), findsOneWidget);
  });

  testWidgets('left during the call, a strip leads back; a second call comes to the front again', (tester) async {
    await open(tester);
    await put(tester, CallSamples.active);
    await tester.tap(find.bySemanticsLabel('Back'));
    await tester.pumpAndSettle();
    expect(find.byType(SettingsScreen), findsOneWidget);
    await tester.tap(find.text('Back to the call'));
    await tester.pumpAndSettle();
    expect(hangUp(), findsOneWidget);
    expect(find.text('Back to the call'), findsNothing);

    await tester.tap(find.bySemanticsLabel('Back'));
    await tester.pumpAndSettle();
    await put(tester, CallSamples.secondRings);
    expect(find.byType(CallView), findsOneWidget);
  });

  for (final (name, size) in [('a phone', const Size(390, 844)), ('a tablet', const Size(1024, 768))]) {
    testWidgets('without a page over it the frame alone shows the call, on $name', (tester) async {
      await pumpApp(tester, size: size, overrides: [callStateSourceProvider.overrideWithValue(calls)]);
      await put(tester, CallSamples.active);
      expect(find.byType(CallView), findsOneWidget);
      expect(Navigator.of(tester.element(find.byType(CallView))).canPop(), isFalse);
    });
  }

  testWidgets('on a tablet it comes above Settings once', (tester) async {
    await open(tester, size: const Size(1024, 768));
    await put(tester, CallSamples.active);
    expect(find.byType(CallView), findsOneWidget);
    await put(tester, null);
    expect(find.byType(SettingsScreen), findsOneWidget);
  });

  testWidgets('on a computer it comes above a page that covers the window, and is not doubled beside it', (
    tester,
  ) async {
    final container = await pumpApp(
      tester,
      size: const Size(1000, 760),
      overrides: [callStateSourceProvider.overrideWithValue(calls)],
    );
    unawaited(container.read(routerProvider).push('/settings/licences'));
    await tester.pumpAndSettle();
    await put(tester, CallSamples.active);
    expect(find.byType(CallView), findsOneWidget);
    await put(tester, null);
    expect(find.byType(CallView), findsNothing);
    expect(tester.takeException(), isNull);
  }, variant: TargetPlatformVariant.only(TargetPlatform.linux));

  testWidgets("a computer's small window for an incoming call shows the call, not the page behind it", (tester) async {
    final container = await pumpApp(
      tester,
      size: const Size(1000, 760),
      overrides: [callStateSourceProvider.overrideWithValue(calls)],
    );
    unawaited(container.read(routerProvider).push('/settings/licences'));
    await tester.pumpAndSettle();
    // From the tray: the window is made small as the call rings
    container.read(stripProvider.notifier).setPopup(true);
    tester.view.physicalSize = popupSize * tester.view.devicePixelRatio;
    calls.put(CallSamples.incoming);
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 100));
    expect(find.byType(IncomingPopup).hitTestable(), findsOneWidget);
    expect(find.byType(CallView), findsNothing);
    expect(tester.takeException(), isNull);
  }, variant: TargetPlatformVariant.only(TargetPlatform.linux));
}
