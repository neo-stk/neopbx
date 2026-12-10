@Tags(['golden'])
library;

import 'dart:async';

import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_riverpod/misc.dart' show Override;
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:neopbx/core/platform/desktop_window.dart';
import 'package:neopbx/design/design.dart';
import 'package:neopbx/features/calls/call_providers.dart';
import 'package:neopbx/features/calls/call_samples.dart';
import 'package:neopbx/features/calls/call_screens.dart';
import 'package:neopbx/features/calls/call_state.dart';
import 'package:neopbx/features/desktop/desktop_integration.dart';
import 'package:neopbx/features/desktop/desktop_providers.dart';
import 'package:neopbx/features/desktop/strip/strip_state.dart';
import 'package:neopbx/features/settings/first_run_screen.dart';

import '../../support/harness.dart';

/// Calls that come after the app is up, as they do.
class _Calls implements CallStateSource {
  final _changes = StreamController<CallViewState?>.broadcast();

  @override
  CallViewState? current;

  void set(CallViewState? call) {
    current = call;
    _changes.add(call);
  }

  @override
  Stream<CallViewState?> get changes => _changes.stream;

  final done = <String>[];

  @override
  CallActions get actions => _Recorded(done);

  @override
  bool get microphoneAllowed => true;
}

/// Records Answer and Decline; the rest does nothing.
class _Recorded implements CallActions {
  _Recorded(this.done);

  final List<String> done;

  @override
  void answer() => done.add('answer');

  @override
  void decline() => done.add('decline');

  @override
  dynamic noSuchMethod(Invocation invocation) => null;
}

/// A ringing call pulses for ever: pump a while instead of settling.
Future<void> _settle(WidgetTester tester) async {
  for (var i = 0; i < 10; i++) {
    await tester.pump(const Duration(milliseconds: 100));
  }
}

const _desktop = TargetPlatformVariant(<TargetPlatform>{TargetPlatform.linux});

Future<(ProviderContainer, FixedDesktopWindow)> _pump(
  WidgetTester tester, {
  DockMode mode = DockMode.appBar,
  CallViewState? call,
  bool dark = false,
  List<Override> overrides = const [],
  _Calls? callSource,
  double textScale = 1,
  Map<String, String> extraPrefs = const {},
}) async {
  final window = FixedDesktopWindow(DockCapabilities(mode));
  final calls = callSource ?? _Calls();
  final container = await pumpApp(
    tester,
    size: const Size(416, 720),
    dark: dark,
    textScale: textScale,
    extraPrefs: extraPrefs,
    overrides: [
      desktopWindowProvider.overrideWithValue(window),
      // Nothing written to this machine's autostart or links.
      desktopIntegrationProvider.overrideWithValue(
        DesktopIntegration(platform: TargetPlatform.android, environment: const {}),
      ),
      callStateSourceProvider.overrideWithValue(calls),
      ...overrides,
    ],
  );
  await _settle(tester);
  if (call != null) {
    calls.set(call);
    await _settle(tester);
  }
  return (container, window);
}

/// Draws the window [size] wide, as the runner makes it.
Future<void> _resize(WidgetTester tester, Size size) async {
  tester.view.physicalSize = size * tester.view.devicePixelRatio;
  await _settle(tester);
}

void main() {
  testWidgets('folded, only the strip; Call opens the column with the field', (tester) async {
    final (container, window) = await _pump(tester);
    expect(find.byKey(const ValueKey('strip')), findsOneWidget);
    expect(find.byKey(const ValueKey('strip-field')), findsNothing);
    expect(window.docks.last, (edge: DockEdge.right, width: 76, reserve: 76, focus: false));

    await tester.tap(find.byKey(const ValueKey('strip-call')));
    await _settle(tester);
    expect(find.byKey(const ValueKey('strip-field')), findsOneWidget);
    expect(window.docks.last, (edge: DockEdge.right, width: 416, reserve: 76, focus: true));

    // Esc folds it again.
    await tester.sendKeyEvent(LogicalKeyboardKey.escape);
    await _settle(tester);
    expect(container.read(stripProvider).expanded, isFalse);
    expect(find.byKey(const ValueKey('strip-field')), findsNothing);
  }, variant: _desktop);

  testWidgets('the window narrows to the strip only after the first run has gone', (tester) async {
    final (_, window) = await _pump(tester, extraPrefs: {'first_run_pending': 'true'});
    expect(find.byType(FirstRunScreen), findsOneWidget);
    expect(window.docks, isEmpty, reason: 'the first run needs the whole window');
    await tester.tap(find.text('Skip'));
    // Frame by frame: never docked while the first run is still drawn.
    for (var i = 0; i < 40; i++) {
      await tester.pump(const Duration(milliseconds: 25));
      if (find.byType(FirstRunScreen).evaluate().isNotEmpty) {
        expect(window.docks, isEmpty, reason: 'docked under the first run, frame $i');
      }
    }
    expect(find.byType(FirstRunScreen), findsNothing);
    expect(window.docks, isNotEmpty);
  }, variant: _desktop);

  testWidgets('typing searches; a section opens and the same section folds', (tester) async {
    final (container, _) = await _pump(tester);
    await tester.tap(find.byKey(const ValueKey('strip-call')));
    await _settle(tester);
    await tester.enterText(find.byKey(const ValueKey('strip-field')), '030 23125 417');
    await _settle(tester);
    expect(find.byKey(const ValueKey('strip-results')), findsOneWidget);
    expect(
      find.descendant(of: find.byKey(const ValueKey('strip-results')), matching: find.textContaining('23125 417')),
      findsOneWidget,
    );

    await tester.tap(find.byKey(const ValueKey('strip-voicemail')));
    await _settle(tester);
    expect(container.read(stripProvider), const StripState(expanded: true, section: StripSection.voicemail));
    await tester.tap(find.byKey(const ValueKey('strip-voicemail')));
    await _settle(tester);
    expect(container.read(stripProvider).expanded, isFalse);
  }, variant: _desktop);

  testWidgets('a ringing call opens the column; Enter answers, Esc declines; folded, the strip shows both', (
    tester,
  ) async {
    final calls = _Calls();
    final (container, _) = await _pump(tester, call: CallSamples.incoming, callSource: calls);
    expect(find.text('Answer'), findsWidgets);
    expect(find.text('Enter'), findsOneWidget, reason: 'the key beside Answer');
    expect(container.read(stripProvider), const StripState(expanded: true, section: StripSection.call));
    await tester.sendKeyEvent(LogicalKeyboardKey.enter);
    await tester.sendKeyEvent(LogicalKeyboardKey.escape);
    await _settle(tester);
    expect(calls.done, ['answer', 'decline']);
    container.read(stripProvider.notifier).toggle();
    await _settle(tester);
    expect(container.read(stripProvider).expanded, isFalse, reason: 'a call that only rings can be folded');
    await _resize(tester, const Size(76, 720));
    expect(find.byKey(const ValueKey('strip-live')), findsOneWidget);
    expect(find.text('Answer'), findsOneWidget);
    expect(find.text('Decline'), findsOneWidget);
  }, variant: _desktop);

  testWidgets('during a call the column shows it and Esc does not fold it', (tester) async {
    final (container, _) = await _pump(tester, call: CallSamples.active);
    container.read(stripProvider.notifier).show(StripSection.call);
    await _settle(tester);
    expect(find.text('Hang up'), findsWidgets);
    container.read(stripProvider.notifier).fold();
    await _settle(tester);
    expect(container.read(stripProvider).expanded, isTrue, reason: 'a running call keeps the column open');
    // The mark folds it, and the strip shows the call with Hang up.
    container.read(stripProvider.notifier).toggle();
    await _settle(tester);
    expect(container.read(stripProvider).expanded, isFalse);
    await _resize(tester, const Size(76, 720));
    expect(find.descendant(of: find.byKey(const ValueKey('strip')), matching: find.text('Hang up')), findsOneWidget);
  }, variant: _desktop);

  testWidgets('where the system cannot dock, a normal window with strip and column and no fold', (tester) async {
    final (container, window) = await _pump(tester, mode: DockMode.window);
    expect(find.byKey(const ValueKey('strip-field')), findsOneWidget);
    expect(find.bySemanticsLabel('Fold in'), findsNothing);
    expect(window.docks, isEmpty, reason: 'a normal window is left where the person put it');
    expect(container.read(stripProvider).expanded, isFalse);
  }, variant: _desktop);

  testWidgets('the edge in the settings moves the strip and the window', (tester) async {
    final (container, window) = await _pump(tester);
    await container.read(desktopSettingsProvider.notifier).setEdge(DockEdge.left);
    await _settle(tester);
    expect(window.docks.last.edge, DockEdge.left);
    final strip = tester.getRect(find.byKey(const ValueKey('strip')));
    expect(strip.left, 0);
  }, variant: _desktop);

  group('the call in the column', () {
    // Short: a 768 px screen less a task bar. Tall: a 1080 px screen.
    const short = Size(416, 720);
    const tall = Size(416, 1024);
    final states = {
      'incoming': CallSamples.incoming,
      'call': CallSamples.active,
      'on hold': CallSamples.onHold,
      'second call': CallSamples.secondRings,
      'two calls': CallSamples.twoCalls,
      'transfer': CallSamples.transferAskFirst,
      'reconnecting': CallSamples.reconnecting,
    };
    for (final MapEntry(key: name, value: call) in states.entries) {
      for (final (size, scale) in [(short, 1.0), (short, 2.0), (tall, 1.0), (tall, 2.0)]) {
        testWidgets('$name fits ${size.height.toInt()} px high at text ${scale}x without scrolling', (tester) async {
          final (container, _) = await _pump(tester, call: call, textScale: scale);
          container.read(stripProvider.notifier).show(StripSection.call);
          await _settle(tester);
          await _resize(tester, size);
          for (final scrollable in tester.stateList<ScrollableState>(
            find.descendant(of: find.byType(CallView), matching: find.byType(Scrollable)),
          )) {
            expect(scrollable.position.maxScrollExtent, 0, reason: 'the call scrolls');
          }
          final bottom = size.height;
          final last = call.phase == CallPhase.incoming ? find.text('Answer') : find.text('Hang up');
          expect(tester.getRect(last).bottom, lessThanOrEqualTo(bottom));
          final keys = tester.widgetList<CallControl>(find.byType(CallControl)).map((k) => k.size).toList();
          final answer = tester.widgetList<RoundCallAction>(find.byType(RoundCallAction)).map((k) => k.size).toList();
          if (scale == 1 && size == tall) {
            // The keys fill the column's width: three of about 90 px.
            for (final k in keys) {
              expect(k, greaterThanOrEqualTo(84), reason: 'a key of $k px');
            }
            for (final a in answer) {
              expect(a, greaterThanOrEqualTo(96), reason: 'Answer and Decline of $a px');
            }
          }
          for (final k in [...keys, ...answer]) {
            expect(k, greaterThanOrEqualTo(44), reason: 'smaller than a touch target');
          }
        }, variant: _desktop);
      }
    }

    testWidgets('Audio is left out with one output; a key off for now says why', (tester) async {
      const oneOutput = CallViewState(
        party: CallParty(name: 'Lea Brandt', number: '202'),
        phase: CallPhase.active,
        recordAllowed: true,
      );
      final calls = _Calls();
      final (container, _) = await _pump(tester, call: oneOutput, callSource: calls);
      container.read(stripProvider.notifier).show(StripSection.call);
      await _settle(tester);
      expect(find.text('Mute'), findsOneWidget);
      expect(find.text('Audio'), findsNothing);

      calls.set(CallSamples.reconnecting);
      await _settle(tester);
      final mute = find.ancestor(of: find.text('Mute'), matching: find.byType(Tooltip));
      expect(tester.widget<Tooltip>(mute).message, 'Works again once the call is back');
      expect(
        tester.getSemantics(find.bySemanticsLabel('Mute')),
        isSemantics(label: 'Mute', hint: 'Works again once the call is back'),
      );

      calls.set(CallSamples.twoCalls);
      await _settle(tester);
      final add = find.ancestor(of: find.text('Add person'), matching: find.byType(Tooltip));
      expect(tester.widget<Tooltip>(add).message, 'Works with one call: join or end the other first');
      // A key that works has no reason.
      expect(find.ancestor(of: find.text('Mute'), matching: find.byType(Tooltip)), findsNothing);
    }, variant: _desktop);
  });

  group('goldens', () {
    final states = <String, (Size, CallViewState?, void Function(ProviderContainer))>{
      'folded': (const Size(76, 720), null, (_) {}),
      'recent': (const Size(416, 720), null, (c) => c.read(stripProvider.notifier).show(StripSection.recent)),
      'dial': (const Size(416, 720), null, (c) => c.read(stripProvider.notifier).type('jonas')),
      'team': (const Size(416, 720), null, (c) => c.read(stripProvider.notifier).show(StripSection.team)),
      'chat': (const Size(416, 720), null, (c) => c.read(stripProvider.notifier).show(StripSection.chat)),
      'voicemail': (const Size(416, 720), null, (c) => c.read(stripProvider.notifier).show(StripSection.voicemail)),
      'settings': (const Size(416, 720), null, (c) => c.read(stripProvider.notifier).show(StripSection.settings)),
      'incoming-folded': (const Size(76, 720), CallSamples.incoming, (c) => c.read(stripProvider.notifier).fold()),
      'incoming': (
        const Size(416, 720),
        CallSamples.incoming,
        (c) => c.read(stripProvider.notifier).show(StripSection.call),
      ),
      'call': (const Size(416, 720), CallSamples.active, (c) => c.read(stripProvider.notifier).show(StripSection.call)),
      'call-folded': (const Size(76, 720), CallSamples.active, (c) => c.read(stripProvider.notifier).toggle()),
      'two-calls': (
        const Size(416, 720),
        CallSamples.twoCalls,
        (c) => c.read(stripProvider.notifier).show(StripSection.call),
      ),
      'transfer': (
        const Size(416, 720),
        CallSamples.transferAskFirst,
        (c) => c.read(stripProvider.notifier).show(StripSection.call),
      ),
      'call-no-microphone': (
        const Size(416, 720),
        const CallViewState(
          party: CallParty(name: '112', number: '112'),
          phase: CallPhase.active,
          elapsed: Duration(seconds: 12),
          microphoneMissing: true,
        ),
        (c) => c.read(stripProvider.notifier).show(StripSection.call),
      ),
      'incoming-tall': (
        const Size(416, 1024),
        CallSamples.incoming,
        (c) => c.read(stripProvider.notifier).show(StripSection.call),
      ),
      'call-tall': (
        const Size(416, 1024),
        CallSamples.active,
        (c) => c.read(stripProvider.notifier).show(StripSection.call),
      ),
      'two-calls-tall': (
        const Size(416, 1024),
        CallSamples.twoCalls,
        (c) => c.read(stripProvider.notifier).show(StripSection.call),
      ),
      'transfer-tall': (
        const Size(416, 1024),
        CallSamples.transferAskFirst,
        (c) => c.read(stripProvider.notifier).show(StripSection.call),
      ),
      'wide': (
        const Size(796, 720),
        CallSamples.active,
        (c) => c.read(stripProvider.notifier).show(StripSection.recent),
      ),
    };
    for (final dark in [false, true]) {
      for (final MapEntry(key: name, value: (size, call, setUp)) in states.entries) {
        testWidgets('strip $name ${dark ? 'dark' : 'light'}', (tester) async {
          final (container, _) = await _pump(tester, call: call, dark: dark);
          setUp(container);
          await _settle(tester);
          await _resize(tester, size);
          await expectLater(
            find.byType(MaterialApp),
            matchesGoldenFile('goldens/strip/$name-${dark ? 'dark' : 'light'}.png'),
          );
        }, variant: _desktop);
      }
    }
    testWidgets('strip docked left light', (tester) async {
      final (container, _) = await _pump(tester);
      await container.read(desktopSettingsProvider.notifier).setEdge(DockEdge.left);
      container.read(stripProvider.notifier).show(StripSection.recent);
      await _settle(tester);
      await expectLater(find.byType(MaterialApp), matchesGoldenFile('goldens/strip/docked-left-light.png'));
    }, variant: _desktop);
  });

  group('the incoming-call window', () {
    Future<(ProviderContainer, FixedDesktopWindow, _Calls)> inTray(WidgetTester tester, {bool dark = false}) async {
      final calls = _Calls();
      final (container, window) = await _pump(tester, dark: dark, callSource: calls);
      container.listen(incomingPopupProvider, (_, _) {});
      window.shown = false;
      window.events.clear();
      calls.set(CallSamples.incoming);
      await _settle(tester);
      return (container, window, calls);
    }

    testWidgets('in the tray, a ringing call brings it up; Answer brings the strip back with the call', (tester) async {
      final (container, window, calls) = await inTray(tester);
      expect(window.events, ['popup 360x104']);
      expect(container.read(stripProvider).popup, isTrue);
      await _resize(tester, popupSize);
      expect(find.byKey(const ValueKey('incoming-popup')), findsOneWidget);
      expect(find.text('Nordlicht Bäckerei'), findsOneWidget);

      calls.set(CallSamples.active);
      await _settle(tester);
      expect(window.events, ['popup 360x104', 'show']);
      expect(container.read(stripProvider).popup, isFalse);
      expect(container.read(stripProvider).section, StripSection.call);
    }, variant: _desktop);

    testWidgets('declined or ended, the app goes back to the tray', (tester) async {
      final (_, window, calls) = await inTray(tester);
      calls.set(null);
      await _settle(tester);
      expect(window.events, ['popup 360x104', 'hide']);
    }, variant: _desktop);

    testWidgets('with the window on the screen the strip shows the call, no second window', (tester) async {
      final calls = _Calls();
      final (container, window) = await _pump(tester, callSource: calls);
      container.listen(incomingPopupProvider, (_, _) {});
      window.events.clear();
      calls.set(CallSamples.incoming);
      await _settle(tester);
      expect(window.events, isEmpty);
      expect(container.read(stripProvider).popup, isFalse);
    }, variant: _desktop);

    for (final dark in [false, true]) {
      testWidgets('incoming window ${dark ? 'dark' : 'light'}', (tester) async {
        await inTray(tester, dark: dark);
        await _resize(tester, popupSize);
        await expectLater(
          find.byType(MaterialApp),
          matchesGoldenFile('goldens/strip/incoming-window-${dark ? 'dark' : 'light'}.png'),
        );
      }, variant: _desktop);
    }
  });
}
