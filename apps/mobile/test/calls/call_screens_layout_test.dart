import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:neopbx/design/design.dart';
import 'package:neopbx/features/calls/call_providers.dart';
import 'package:neopbx/features/calls/call_samples.dart';
import 'package:neopbx/features/calls/call_screens.dart';
import 'package:neopbx/features/calls/call_sheets.dart';
import 'package:neopbx/features/calls/call_state.dart';

import '../support/golden_frame.dart';
import '../support/harness.dart';

class _FixedCallSource implements CallStateSource {
  const _FixedCallSource(this.current);

  @override
  final CallViewState current;

  @override
  Stream<CallViewState?> get changes => const Stream.empty();

  @override
  CallActions get actions => CallActions.none;

  @override
  bool get microphoneAllowed => true;
}

const _outgoingCall = CallViewState(
  party: CallParty(name: 'Nordlicht Bäckerei', number: '+49 30 23125 417'),
  phase: CallPhase.outgoing,
  outgoing: true,
  ringingOut: true,
  audioRoutes: ['Phone', 'Speaker'],
  audioRoute: 'Phone',
);

/// [CallSamples.ringingOut] once the other side answered.
final _answered = CallViewState(
  party: CallSamples.ringingOut.party,
  phase: CallPhase.active,
  outgoing: true,
  devices: CallSamples.ringingOut.devices,
  audioRouteItems: CallSamples.ringingOut.audioRouteItems,
);

/// Records what the call screens ask for.
class _Actions implements CallActions {
  final asked = <String>[];

  @override
  void noSuchMethod(Invocation invocation) => asked.add(
    '${invocation.memberName.toString().split('"')[1]}${invocation.positionalArguments.isEmpty ? '' : '(${invocation.positionalArguments.join(',')})'}',
  );
}

Future<void> _pump(
  WidgetTester tester,
  CallViewState state, {
  double w = 390,
  double h = 780,
  CallActions? actions,
  Look look = Look.light,
}) => pumpLook(
  tester,
  CallView(state: state, actions: actions ?? CallActions.none),
  look: look,
  width: w,
  height: h,
  padding: EdgeInsets.zero,
);

CallControl _key(WidgetTester tester, String label) =>
    tester.widget<CallControl>(find.byWidgetPredicate((w) => w is CallControl && w.label == label));

List<String> _keyLabels(WidgetTester tester) => [
  for (final c in tester.widgetList<CallControl>(find.byType(CallControl))) c.label,
];

void main() {
  final states = <String, CallViewState>{
    'incoming': CallSamples.incoming,
    'outgoing': _outgoingCall,
    'ringing-out': CallSamples.ringingOut,
    'active': CallSamples.active,
    'muted': CallSamples.muted,
    'on-hold': CallSamples.onHold,
    'two-calls': CallSamples.twoCalls,
    'ask-first': CallSamples.transferAskFirst,
    'joined': CallSamples.joined,
    'second-rings': CallSamples.secondRings,
    'emergency-other-muted': const CallViewState(
      party: CallParty(name: '112', number: '112'),
      phase: CallPhase.active,
      emergency: true,
      otherTalks: true,
      otherMuted: true,
      joinAllowed: true,
      onHoldCall: CallParty(name: 'Kanzlei Voss & Partner', number: '+49 30 23125 682'),
      onHoldFor: Duration(minutes: 5, seconds: 33),
    ),
    'emergency-asks': const CallViewState(
      party: CallParty(name: '112', number: '112'),
      phase: CallPhase.active,
      emergency: true,
      asksBesideEmergency: true,
      waiting: CallParty(name: 'Kanzlei Voss & Partner', number: '+49 30 23125 682'),
    ),
    'weak': CallSamples.weak,
    'reconnecting': CallSamples.reconnecting,
    'moved': CallSamples.moved,
  };

  testWidgets('all call screens fit every phone, landscape, tablet, large text and RTL without overflow', (
    tester,
  ) async {
    const cases = <(String, double, double, Look, Locale)>[
      ('320x452 shell', 320, 452, Look.light, Locale('en')),
      ('320x452 shell-large', 320, 452, Look.large, Locale('en')),
      ('320x568 small', 320, 568, Look.light, Locale('en')),
      ('320x568 large-text', 320, 568, Look.large, Locale('en')),
      ('320x568 rtl', 320, 568, Look.light, Locale('ar')),
      ('320x568 german', 320, 568, Look.light, Locale('de')),
      ('390x844 standard', 390, 844, Look.dark, Locale('en')),
      ('430x932 large', 430, 932, Look.light, Locale('en')),
      ('430x932 rtl', 430, 932, Look.light, Locale('ar')),
      ('568x208 shell-landscape-large', 568, 208, Look.large, Locale('en')),
      ('568x320 small-landscape', 568, 320, Look.light, Locale('en')),
      ('667x375 landscape', 667, 375, Look.dark, Locale('en')),
      ('640x712 tablet-column', 640, 712, Look.light, Locale('en')),
      ('1024x768 tablet', 1024, 768, Look.light, Locale('en')),
    ];

    for (final (label, w, h, look, locale) in cases) {
      for (final entry in states.entries) {
        await pumpLook(
          tester,
          CallView(state: entry.value, actions: CallActions.none),
          look: look,
          width: w,
          height: h,
          locale: locale,
          padding: EdgeInsets.zero,
        );
        expect(tester.takeException(), isNull, reason: '${entry.key} overflowed on $label');

        // Hang up, Answer and Decline stay inside the screen at every size and text scale.
        if (entry.value.phase == CallPhase.incoming) {
          for (final action in tester.widgetList(find.byType(RoundCallAction))) {
            final rect = tester.getRect(find.byWidget(action));
            expect(rect.bottom, lessThanOrEqualTo(h + 0.5), reason: 'Answer or Decline off the screen on $label');
          }
        } else {
          final hangRect = tester.getRect(find.byType(HangUpButton));
          expect(
            hangRect.bottom,
            lessThanOrEqualTo(h + 0.5),
            reason: 'Hang up off the screen on $label (${entry.key})',
          );
        }
      }
    }
  });

  testWidgets(
    'at the normal text size every call screen fits without scrolling, from the smallest phone to landscape',
    (tester) async {
      for (final (w, h) in const [(320.0, 568.0), (390.0, 844.0), (430.0, 932.0), (568.0, 320.0), (740.0, 360.0)]) {
        for (final entry in states.entries) {
          await _pump(tester, entry.value, w: w, h: h);
          for (final scrollable in tester.stateList<ScrollableState>(find.byType(Scrollable))) {
            expect(scrollable.position.maxScrollExtent, 0, reason: '${entry.key} scrolls on ${w}x$h');
          }
        }
      }
    },
  );

  testWidgets('keys, Answer, Decline and the name grow from the smallest to the largest phone', (tester) async {
    Future<({double key, double name, double answer})> measure(double w, double h) async {
      await _pump(tester, CallSamples.active, w: w, h: h);
      final key = _key(tester, 'Mute').size;
      final name = tester.widget<Text>(find.text('Nordlicht Bäckerei')).style!.fontSize!;
      await _pump(tester, CallSamples.incoming, w: w, h: h);
      final answer = tester.widget<RoundCallAction>(find.byType(RoundCallAction).last).size;
      return (key: key, name: name, answer: answer);
    }

    final small = await measure(320, 568);
    final large = await measure(430, 932);
    expect(small.key, greaterThanOrEqualTo(NeoSize.touch));
    expect(large.key, greaterThan(small.key + 8));
    expect(large.key, lessThanOrEqualTo(80));
    expect(large.name, greaterThan(small.name));
    expect(large.answer, greaterThan(small.answer + 10));
  });

  testWidgets('the keys sit low on a tall phone, right above Hang up at the foot', (tester) async {
    await _pump(tester, CallSamples.active, w: 390, h: 844);
    final keys = tester
        .getRect(find.byType(CallControl).first)
        .expandToInclude(tester.getRect(find.byType(CallControl).last));
    final hangUp = tester.getRect(find.byType(HangUpButton));
    expect(keys.top, greaterThan(844 * 0.4));
    expect(hangUp.top - keys.bottom, lessThanOrEqualTo(NeoSpace.s5 + 1));
    expect(hangUp.bottom, greaterThan(844 - 40));
  });

  testWidgets('no avatar and no quality bars on a good call; the number only, no "called you" line', (tester) async {
    await _pump(tester, CallSamples.incoming);
    expect(find.byType(Avatar), findsNothing);
    await _pump(tester, CallSamples.active);
    expect(find.byType(Avatar), findsNothing);
    expect(find.byType(QualityBars), findsNothing);
    expect(find.text('+49 30 23125 417, Greta Hansen'), findsOneWidget);
    expect(find.textContaining('Called you'), findsNothing);
    await _pump(tester, CallSamples.weak);
    expect(find.byType(QualityBars), findsOneWidget);
  });

  testWidgets('ringing out keeps every key in its place, dimmed, with Audio live', (tester) async {
    await _pump(tester, CallSamples.ringingOut);
    final ringing = {for (final l in _keyLabels(tester)) l: tester.getCenter(find.byWidget(_key(tester, l)))};
    expect(
      [
        for (final l in ringing.keys)
          if (_key(tester, l).onPressed != null) l,
      ],
      ['Audio', 'Noise suppression'],
    );
    await _pump(tester, _answered);
    final talking = {for (final l in _keyLabels(tester)) l: tester.getCenter(find.byWidget(_key(tester, l)))};
    expect(talking, ringing, reason: 'a key moved when the call was answered');
    expect([
      for (final l in talking.keys)
        if (_key(tester, l).onPressed == null) l,
    ], isEmpty);
  });

  testWidgets('during a second call Transfer and Add person stay in place, dimmed; the other call has pills', (
    tester,
  ) async {
    await _pump(tester, CallSamples.twoCalls);
    expect(_key(tester, 'Transfer').onPressed, isNull);
    expect(_key(tester, 'Add person').onPressed, isNull);
    expect(_key(tester, 'Mute').onPressed, isNotNull);
    expect(find.text('Swap'), findsOneWidget);
    expect(find.text('Join'), findsOneWidget);
  });

  testWidgets('a joined call is named by everyone in it, without a number', (tester) async {
    await _pump(tester, CallSamples.joined);
    expect(find.text('Lea Brandt and Nordlicht Bäckerei'), findsOneWidget);
    expect(find.text('202'), findsNothing);
    await _pump(
      tester,
      const CallViewState(
        party: CallParty(name: 'Lea Brandt', number: '202'),
        phase: CallPhase.active,
        others: ['Lea Brandt', 'Jonas Weber', 'Lukas Meyer'],
      ),
      look: Look.light,
    );
    expect(find.text('Lea Brandt, Jonas Weber and Lukas Meyer'), findsOneWidget);
  });

  testWidgets('after Ask first the Transfer key says Hand over and hands the held call over (#1034)', (tester) async {
    final actions = _Actions();
    await _pump(tester, CallSamples.transferAskFirst, actions: actions);
    expect(_key(tester, 'Add person').onPressed, isNull);
    expect(find.text('Transfer'), findsNothing);
    expect(find.text('Hand over'), findsOneWidget);
    await tester.tap(find.bySemanticsLabel('Hand Nordlicht Bäckerei over to Lea Brandt'));
    expect(actions.asked, ['completeTransfer']);

    // While the colleague's phone still rings the person may hand over
    // already, as on main and in the web caller.
    actions.asked.clear();
    await _pump(
      tester,
      CallViewState(
        party: CallSamples.transferAskFirst.party,
        phase: CallPhase.outgoing,
        outgoing: true,
        ringingOut: true,
        onHoldCall: CallSamples.transferAskFirst.onHoldCall,
        consulting: true,
      ),
      actions: actions,
    );
    await tester.tap(find.bySemanticsLabel('Hand Nordlicht Bäckerei over to Lea Brandt'));
    expect(actions.asked, ['completeTransfer']);
  });

  testWidgets('keys below the fold at the largest text show the scroll bar (#1036)', (tester) async {
    ScrollPosition body() => tester
        .state<ScrollableState>(
          find.descendant(of: find.byType(SingleChildScrollView), matching: find.byType(Scrollable)).first,
        )
        .position;

    await _pump(tester, CallSamples.twoCalls, w: 320, h: 568, look: Look.large);
    expect(body().maxScrollExtent, greaterThan(0), reason: 'some keys are below the fold');
    await tester.pump();
    expect(tester.widget<Scrollbar>(find.byType(Scrollbar)).thumbVisibility, isTrue);

    await _pump(tester, CallSamples.twoCalls);
    await tester.pump();
    expect(body().maxScrollExtent, 0);
  });

  testWidgets('a key this server or phone cannot offer is not drawn', (tester) async {
    await _pump(tester, CallSamples.active);
    expect(_keyLabels(tester), [
      'Mute', 'Hold', 'Keypad', 'Audio', 'Transfer', 'Add person', 'Record', 'Move this call', 'Noise suppression', //
    ]);
    await _pump(
      tester,
      const CallViewState(
        party: CallParty(name: 'Lea Brandt', number: '202'),
        phase: CallPhase.active,
        recordAllowed: false,
        devices: [CallDevice(id: 'me', name: 'This phone', detail: '', kind: CallDeviceKind.mobile, current: true)],
        audioRoutes: ['Phone', 'Speaker'],
      ),
    );
    expect(_keyLabels(tester), [
      'Mute',
      'Hold',
      'Keypad',
      'Audio',
      'Transfer',
      'Add person',
      'Move this call',
      'Noise suppression',
    ]);
    await _pump(
      tester,
      const CallViewState(
        party: CallParty(name: 'Lea Brandt', number: '202'),
        phase: CallPhase.active,
        recordAllowed: false,
        moveAllowed: false,
        audioRoutes: ['Phone', 'Speaker'],
      ),
    );
    expect(_keyLabels(tester), ['Mute', 'Hold', 'Keypad', 'Audio', 'Transfer', 'Add person', 'Noise suppression']);
  });

  testWidgets('a device that comes or goes during the call moves no key (#1035)', (tester) async {
    const alone = [CallDevice(id: 'me', name: 'This phone', detail: '', kind: CallDeviceKind.mobile, current: true)];
    const withDesk = [...alone, CallDevice(id: 'desk', name: 'Desk phone', detail: '', kind: CallDeviceKind.deskPhone)];
    CallViewState call(List<CallDevice> devices) => CallViewState(
      party: const CallParty(name: 'Lea Brandt', number: '202'),
      phase: CallPhase.active,
      recording: true,
      devices: devices,
      audioRoutes: const ['Phone', 'Speaker'],
    );
    Map<String, Offset> places() => {
      for (final c in tester.widgetList<CallControl>(find.byType(CallControl)))
        c.label: tester.getCenter(find.byWidget(c)),
    };

    await _pump(tester, call(alone));
    final before = places();
    expect(_key(tester, 'Move this call').onPressed, isNull);
    expect(_key(tester, 'Move this call').whyOff, 'None of your other devices is connected.');

    await _pump(tester, call(withDesk));
    expect(places(), before);
    expect(_key(tester, 'Move this call').onPressed, isNotNull);
  });

  testWidgets('Audio says where the sound is, and with only the ear and the speaker one tap switches', (tester) async {
    final actions = _Actions();
    await _pump(tester, CallSamples.ringingOut, actions: actions);
    expect(_key(tester, 'Audio').on, isFalse);
    await tester.tap(find.bySemanticsLabel('Audio'));
    expect(actions.asked, ['setAudioRoute(speaker)']);
    expect(find.byType(AudioSheet), findsNothing);

    await _pump(tester, CallSamples.muted, actions: actions);
    expect(_key(tester, 'Speaker').on, isTrue);

    // With a headset there is more to choose from: the key opens the sheet.
    actions.asked.clear();
    await _pump(
      tester,
      const CallViewState(
        party: CallParty(name: 'Lea Brandt'),
        phase: CallPhase.active,
        audioRouteItems: [
          CallAudioRouteItem(id: 'earpiece', name: '', kind: CallAudioRouteKind.earpiece, active: false),
          CallAudioRouteItem(id: 'speaker', name: '', kind: CallAudioRouteKind.speaker, active: false),
          CallAudioRouteItem(id: 'bt', name: 'AirPods Pro', kind: CallAudioRouteKind.bluetooth, active: true),
        ],
      ),
      actions: actions,
    );
    expect(_key(tester, 'AirPods Pro').on, isTrue);
    await tester.tap(find.bySemanticsLabel('AirPods Pro'));
    await tester.pumpAndSettle();
    expect(find.byType(AudioSheet), findsOneWidget);
    expect(actions.asked, isEmpty);
  });

  test('the one-tap Audio key goes to the speaker unless the speaker is on', () {
    String? target({required bool ear, required bool speaker}) => speakerToggleTarget(
      CallViewState(
        party: const CallParty(name: 'Lea Brandt'),
        phase: CallPhase.active,
        audioRouteItems: [
          CallAudioRouteItem(id: 'earpiece', name: '', kind: CallAudioRouteKind.earpiece, active: ear),
          CallAudioRouteItem(id: 'speaker', name: '', kind: CallAudioRouteKind.speaker, active: speaker),
        ],
      ),
    );
    expect(target(ear: true, speaker: false), 'speaker');
    expect(target(ear: false, speaker: true), 'earpiece');
    // The phone has not named its route yet (the audio is not up): the
    // person pressed it to hear the speaker.
    expect(target(ear: false, speaker: false), 'speaker');
  });

  testWidgets('the open Audio sheet follows the call as the call screen gets a new state', (tester) async {
    CallViewState withRoute(CallAudioRouteKind active) => CallViewState(
      party: const CallParty(name: 'Lea Brandt'),
      phase: CallPhase.active,
      audioRouteItems: [
        for (final (id, kind) in const [
          ('earpiece', CallAudioRouteKind.earpiece),
          ('speaker', CallAudioRouteKind.speaker),
          ('bt', CallAudioRouteKind.bluetooth),
        ])
          CallAudioRouteItem(id: id, name: id == 'bt' ? 'AirPods Pro' : '', kind: kind, active: kind == active),
      ],
    );
    await _pump(tester, withRoute(CallAudioRouteKind.bluetooth));
    await tester.tap(find.bySemanticsLabel('AirPods Pro'));
    await tester.pumpAndSettle();
    bool picked(String title) => tester.widget<OptionRow>(find.widgetWithText(OptionRow, title)).selected;
    expect(picked('AirPods Pro'), isTrue);

    // The headset is put down: the service sends the call again, the screen
    // rebuilds under the open sheet, and the sheet shows the speaker.
    await _pump(tester, withRoute(CallAudioRouteKind.speaker));
    expect(tester.takeException(), isNull);
    await tester.pump();
    expect(find.byType(AudioSheet), findsOneWidget);
    expect(picked('Speaker'), isTrue);
    expect(picked('AirPods Pro'), isFalse);
  });

  testWidgets('Hang up stays at the same rect during reconnecting on small, large and landscape screens', (
    tester,
  ) async {
    for (final (w, h) in const [(320.0, 568.0), (430.0, 932.0), (667.0, 375.0)]) {
      await pumpLook(
        tester,
        CallView(state: CallSamples.active, actions: CallActions.none),
        look: Look.light,
        width: w,
        height: h,
        padding: EdgeInsets.zero,
      );
      final before = tester.getRect(find.byType(HangUpButton));
      await pumpLook(
        tester,
        CallView(state: CallSamples.reconnecting, actions: CallActions.none),
        look: Look.light,
        width: w,
        height: h,
        padding: EdgeInsets.zero,
      );
      expect(tester.getRect(find.byType(HangUpButton)), before, reason: 'Hang up moved on ${w}x$h');
    }
  });

  testWidgets('in-call KeypadSheet scales keys with screen size and keeps letters visible without overflow', (
    tester,
  ) async {
    Future<double> measureKeypad(double w, double h, {Look look = Look.light}) async {
      await pumpLook(
        tester,
        Align(
          alignment: Alignment.bottomCenter,
          child: ConstrainedBox(
            constraints: BoxConstraints(maxHeight: h * 0.86),
            child: const KeypadSheet(actions: CallActions.none),
          ),
        ),
        look: look,
        width: w,
        height: h,
        padding: EdgeInsets.zero,
      );
      expect(tester.takeException(), isNull, reason: 'KeypadSheet overflowed at ${w}x$h');
      expect(find.text('ABC'), findsOneWidget);
      expect(find.text('WXYZ'), findsOneWidget);
      return tester.widget<DialKey>(find.byType(DialKey).first).size;
    }

    final smallKey = await measureKeypad(320, 568);
    final largeKey = await measureKeypad(430, 932);
    await measureKeypad(667, 375);
    await measureKeypad(320, 568, look: Look.large);

    expect(smallKey, greaterThanOrEqualTo(44));
    expect(largeKey, greaterThan(smallKey + 10));
    expect(largeKey, lessThanOrEqualTo(DialPadLayout.maxKey));
  });

  testWidgets('Hang up, Answer and Decline never sit under system bars on phone or tablet', (tester) async {
    const topInset = 24.0;
    const bottomInset = 34.0;
    tester.platformDispatcher.accessibilityFeaturesTestValue = const FakeAccessibilityFeatures(disableAnimations: true);
    addTearDown(tester.platformDispatcher.clearAccessibilityFeaturesTestValue);
    addTearDown(tester.view.resetPadding);
    addTearDown(tester.view.resetViewPadding);

    for (final size in const [Size(320, 568), Size(1024, 768)]) {
      for (final sample in [CallSamples.active, CallSamples.incoming]) {
        tester.view
          ..padding = const FakeViewPadding(top: topInset, bottom: bottomInset)
          ..viewPadding = const FakeViewPadding(top: topInset, bottom: bottomInset);
        await pumpApp(
          tester,
          size: size,
          pixelRatio: 1,
          overrides: [callStateSourceProvider.overrideWithValue(_FixedCallSource(sample))],
        );
        expect(tester.takeException(), isNull);
        final safeBottom = size.height - bottomInset + 0.5;
        if (sample.phase == CallPhase.incoming) {
          final decline = tester.getRect(find.byType(RoundCallAction).first);
          final answer = tester.getRect(find.byType(RoundCallAction).last);
          expect(decline.top, greaterThanOrEqualTo(topInset));
          expect(decline.bottom, lessThanOrEqualTo(safeBottom), reason: 'Decline under system bar at $size');
          expect(answer.bottom, lessThanOrEqualTo(safeBottom), reason: 'Answer under system bar at $size');
        } else {
          final hang = tester.getRect(find.byType(HangUpButton));
          expect(hang.top, greaterThanOrEqualTo(topInset));
          expect(hang.bottom, lessThanOrEqualTo(safeBottom), reason: 'Hang up under system bar at $size');
        }
      }
    }
  });
}
