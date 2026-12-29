import 'dart:async';

import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:neopbx/app/router.dart';
import 'package:neopbx/design/design.dart';
import 'package:neopbx/features/calls/call_providers.dart';
import 'package:neopbx/features/calls/call_screens.dart';
import 'package:neopbx/features/calls/call_state.dart';
import 'package:neopbx/features/settings/settings_screen.dart';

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

CallViewState _call(
  String id, {
  CallPhase phase = CallPhase.active,
  Duration elapsed = Duration.zero,
  CallParty? waiting,
}) => CallViewState(
  id: id,
  party: CallParty(name: 'Person $id', number: '20'),
  phase: phase,
  elapsed: elapsed,
  waiting: waiting,
  devices: const [
    CallDevice(id: '1', name: 'This phone', detail: '', kind: CallDeviceKind.mobile, current: true),
    CallDevice(id: '2', name: 'Desk', detail: '', kind: CallDeviceKind.deskPhone),
  ],
  audioRouteItems: const [
    CallAudioRouteItem(id: 'e', name: '', kind: CallAudioRouteKind.earpiece, active: true),
    CallAudioRouteItem(id: 's', name: '', kind: CallAudioRouteKind.speaker, active: false),
    CallAudioRouteItem(id: 'b', name: 'Headset', kind: CallAudioRouteKind.bluetooth, active: false),
  ],
);

void main() {
  late _Calls calls;
  setUp(() => calls = _Calls());

  // Also one that a page covers
  final sheet = find.byType(NeoSheet, skipOffstage: false);

  Future<void> put(WidgetTester tester, CallViewState? call) async {
    calls.put(call);
    await tester.pumpAndSettle();
  }

  for (final (name, size) in [('a phone', const Size(390, 844)), ('a tablet', const Size(1024, 768))]) {
    testWidgets('each sheet of a call closes with it, on $name', (tester) async {
      await pumpApp(tester, size: size, overrides: [callStateSourceProvider.overrideWithValue(calls)]);
      for (final key in ['Keypad', 'Audio', 'Transfer', 'Add person', 'Move this call']) {
        await put(tester, _call('a'));
        await tester.tap(find.descendant(of: find.byType(CallView), matching: find.text(key)));
        await tester.pumpAndSettle();
        expect(sheet, findsOneWidget, reason: key);
        await put(tester, null);
        expect(sheet, findsNothing, reason: key);
      }
    });
  }

  testWidgets('the keypad stays while its call goes on, and closes when another call takes its place', (tester) async {
    await pumpApp(tester, overrides: [callStateSourceProvider.overrideWithValue(calls)]);
    await put(tester, _call('a'));
    await tester.tap(find.text('Keypad'));
    await tester.pumpAndSettle();
    for (final call in [
      _call('a', elapsed: const Duration(seconds: 5)),
      _call('a', phase: CallPhase.reconnecting),
      _call('a', phase: CallPhase.held),
    ]) {
      await put(tester, call);
      expect(sheet, findsOneWidget, reason: '${call.phase}');
    }
    await put(tester, _call('b'));
    expect(sheet, findsNothing);
    expect(find.text('Person b'), findsOneWidget);
  });

  testWidgets('the keypad closes too when a second call rings over it and takes its place', (tester) async {
    await pumpApp(tester, overrides: [callStateSourceProvider.overrideWithValue(calls)]);
    await put(tester, _call('a'));
    await tester.tap(find.text('Keypad'));
    await tester.pumpAndSettle();
    await put(
      tester,
      _call(
        'a',
        waiting: const CallParty(name: 'Person b', number: '21'),
      ),
    );
    expect(sheet, findsOneWidget);
    expect(sheet.hitTestable(), findsNothing);
    await put(tester, _call('b'));
    expect(sheet, findsNothing);
    expect(find.text('Person b'), findsOneWidget);
    await put(tester, null);
    expect(find.byType(CallView), findsNothing);
  });

  testWidgets('Reply closes when the call is answered or the caller gave up', (tester) async {
    await pumpApp(tester, overrides: [callStateSourceProvider.overrideWithValue(calls)]);
    for (final next in [_call('a'), null]) {
      await put(tester, _call('a', phase: CallPhase.incoming));
      await tester.tap(find.text('Reply with a message'));
      await tester.pumpAndSettle();
      expect(sheet, findsOneWidget);
      await put(tester, next);
      expect(sheet, findsNothing);
      await put(tester, null);
    }
  });

  testWidgets('a page under the call stays when the call ends with its keypad open', (tester) async {
    final container = await pumpApp(tester, overrides: [callStateSourceProvider.overrideWithValue(calls)]);
    unawaited(container.read(routerProvider).push('/settings'));
    await tester.pumpAndSettle();
    await put(tester, _call('a'));
    await tester.tap(find.text('Keypad'));
    await tester.pumpAndSettle();
    // Done and the end of the call in one moment: only the keypad closes for it
    await tester.tap(find.text('Done'));
    calls.put(null);
    await tester.pumpAndSettle();
    expect(sheet, findsNothing);
    expect(find.byType(SettingsScreen), findsOneWidget);
  });
}
