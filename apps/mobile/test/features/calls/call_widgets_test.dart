import 'dart:async';
import 'dart:convert';

import 'package:call_engine/call_engine.dart' as ce;
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:neopbx/core/platform/app_permissions.dart';
import 'package:neopbx/core/platform/phone_platform.dart';
import 'package:neopbx/design/design.dart';
import 'package:neopbx/features/calls/call_overlay.dart';
import 'package:neopbx/features/calls/call_providers.dart';
import 'package:neopbx/features/calls/call_quality.dart';
import 'package:neopbx/features/calls/call_screens.dart';
import 'package:neopbx/features/calls/call_service.dart';
import 'package:neopbx/features/calls/call_sheets.dart';
import 'package:neopbx/features/calls/call_state.dart';
import 'package:neopbx/features/calls/call_tones.dart';
import 'package:telecom/telecom.dart' as tc;

import '../../support/golden_frame.dart';

class _SpyActions implements CallActions {
  String? selectedAudioRoute;
  String? transferredTarget;
  bool? transferredAskFirst;

  @override
  void setAudioRoute(String route) => selectedAudioRoute = route;

  @override
  void transfer(String target, {required bool askFirst}) {
    transferredTarget = target;
    transferredAskFirst = askFirst;
  }

  @override
  void answer() {}
  @override
  void decline() {}
  @override
  void sendToVoicemail() {}
  @override
  void reply(String message) {}
  int hungUp = 0;

  @override
  void hangUp() => hungUp++;
  @override
  void setMuted(bool muted) {}
  @override
  void setHeld(bool held) {}
  @override
  void sendTone(String key) {}
  @override
  void setRecording(bool recording) {}
  @override
  void setVideo(bool video) {}
  @override
  void setNoiseSuppression(bool on) {}
  @override
  void completeTransfer() {}
  @override
  void addPerson(String target, {String name = '', bool quiet = false}) {}
  @override
  void moveTo(String deviceId) {}
  @override
  void moveBack() {}
  @override
  void swap() {}
  @override
  void join() {}
  @override
  void holdAndAnswer() {}

  /// The answers to the question beside an emergency call.
  final besideEmergency = <bool>[];

  @override
  void answerBesideEmergency({required bool take}) => besideEmergency.add(take);

  int unmuted = 0;

  @override
  void unmuteOther() => unmuted++;

  int takenAsFax = 0;

  @override
  void takeAsFax() => takenAsFax++;
  int micSettingsOpened = 0;

  int doorsOpened = 0;
  Uint8List? camera;

  @override
  void openDoor() => doorsOpened++;
  @override
  Future<Uint8List?> doorPicture(String callId) async => camera;
  @override
  void openMicrophoneSettings() => micSettingsOpened++;
}

/// A picture of one pixel.
final Uint8List _pixel = base64Decode(
  'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg==',
);

void main() {
  testWidgets("a door's camera shows while it rings, and one large key opens it once answered (#1197, #1198)", (
    tester,
  ) async {
    final actions = _SpyActions()..camera = _pixel;
    const party = CallParty(name: 'Front door', number: '211');
    Future<void> show(CallPhase phase, CallDoor? door) => pumpLook(
      tester,
      CallView(
        state: CallViewState(party: party, phase: phase, door: door),
        actions: actions,
      ),
      look: Look.light,
      height: 640,
    );
    final key = find.byKey(const ValueKey('call-open-door'));
    final camera = find.bySemanticsLabel('Camera of Front door');

    await show(CallPhase.incoming, const CallDoor(callId: 'c1', name: 'Front door', camera: true));
    await tester.pump();
    expect(camera, findsOneWidget);
    expect(key, findsNothing);

    await show(CallPhase.active, const CallDoor(callId: 'c1', name: 'Front door', camera: true, canOpen: true));
    await tester.pump();
    expect(camera, findsOneWidget);
    expect(tester.getSize(key).height, greaterThanOrEqualTo(56));
    await tester.tap(key);
    expect(actions.doorsOpened, 1);

    // While the code goes out and right after it the key rests.
    await show(
      CallPhase.active,
      const CallDoor(callId: 'c1', name: 'Front door', canOpen: true, state: CallDoorState.opened),
    );
    expect(find.text('Door opened'), findsOneWidget);
    await tester.tap(key, warnIfMissed: false);
    expect(actions.doorsOpened, 1);

    // The camera is gone: no picture, and the call goes on.
    actions.camera = null;
    await show(CallPhase.active, const CallDoor(callId: 'c2', name: 'Front door', camera: true));
    await tester.pump();
    expect(camera, findsNothing);
    expect(key, findsNothing);
    await show(CallPhase.active, null);
    await tester.pump(const Duration(seconds: 6));
    expect(tester.takeException(), isNull);
  });

  testWidgets('ActiveCallScreen shows outgoing state, remote hold and localized quality reasons', (tester) async {
    const party = CallParty(name: 'Jonas Weber', number: '201');

    // Outgoing dialing & ringing states.
    await pumpLook(
      tester,
      const CallView(
        state: CallViewState(party: party, phase: CallPhase.outgoing, outgoing: true, ringingOut: false),
        actions: CallActions.none,
      ),
      look: Look.light,
      height: 780,
    );
    expect(find.text('Calling'), findsOneWidget);

    await pumpLook(
      tester,
      const CallView(
        state: CallViewState(party: party, phase: CallPhase.outgoing, outgoing: true, ringingOut: true),
        actions: CallActions.none,
      ),
      look: Look.light,
      height: 780,
    );
    expect(find.text('Ringing'), findsOneWidget);

    // Remote hold + poor quality reason in words.
    await pumpLook(
      tester,
      const CallView(
        state: CallViewState(
          party: party,
          phase: CallPhase.active,
          elapsed: Duration(seconds: 42),
          remoteHeld: true,
          quality: CallQuality.weak,
          qualityLevel: QualityLevel.poor,
          qualityReason: QualityReason.packetLoss,
        ),
        actions: CallActions.none,
      ),
      look: Look.light,
      height: 780,
    );
    expect(find.text('Held by the other side'), findsOneWidget);
    expect(find.text('Poor connection: high packet loss'), findsOneWidget);
  });

  testWidgets('a number typed on after it was picked is not transferred to as it was', (tester) async {
    final actions = _SpyActions();
    await pumpLook(
      tester,
      CallView(
        state: const CallViewState(
          party: CallParty(name: 'Nordlicht Bäckerei'),
          phase: CallPhase.active,
          transferAllowed: true,
        ),
        actions: actions,
      ),
      look: Look.light,
      height: 780,
    );
    await tester.tap(find.text('Transfer'));
    await tester.pumpAndSettle();
    await tester.enterText(find.byType(EditableText), '0302312');
    await tester.pump();
    await tester.tap(find.byType(OptionRow));
    await tester.pump();
    await tester.enterText(find.byType(EditableText), '03023125417');
    await tester.pump();
    await tester.tap(find.text('Send now'), warnIfMissed: false);
    await tester.pumpAndSettle();
    expect(actions.transferredTarget, isNull);
    await tester.tap(find.byType(OptionRow));
    await tester.pump();
    await tester.tap(find.text('Send now'));
    await tester.pumpAndSettle();
    expect(actions.transferredTarget, '03023125417');
  });

  testWidgets('a colleague in do not disturb gets only a possible call-back, and is not asked first (#2690)', (
    tester,
  ) async {
    for (final callBack in [false, true]) {
      final actions = _SpyActions();
      await pumpLook(
        tester,
        CallView(
          key: ValueKey(callBack),
          state: CallViewState(
            party: const CallParty(name: 'Nordlicht Bäckerei'),
            phase: CallPhase.active,
            transferAllowed: true,
            mayBeCallBack: callBack,
          ),
          actions: actions,
        ),
        look: Look.light,
        height: 780,
      );
      await tester.tap(find.text('Transfer'));
      await tester.pumpAndSettle();
      await tester.enterText(find.byType(EditableText), 'Ben');
      await tester.pump();
      await tester.tap(find.text('Ben Schulz'), warnIfMissed: false);
      await tester.pump();
      await tester.tap(find.text('Ask first'), warnIfMissed: false);
      await tester.pump();
      expect(actions.transferredTarget, isNull, reason: 'a call between colleagues would not ring them');
      await tester.tap(find.text('Send now'), warnIfMissed: false);
      await tester.pumpAndSettle();
      expect(actions.transferredTarget, callBack ? '301' : null);
      if (!callBack) {
        await tester.tapAt(const Offset(5, 5));
        await tester.pumpAndSettle();
      }
    }
  });

  testWidgets('a phone keeps Audio in its place, dimmed until it knows the routes', (tester) async {
    await pumpLook(
      tester,
      const CallView(
        state: CallViewState(
          party: CallParty(name: 'Lea Brandt', number: '202'),
          phase: CallPhase.active,
        ),
        actions: CallActions.none,
      ),
      look: Look.light,
      height: 780,
    );
    expect(find.text('Audio'), findsOneWidget);
  });

  testWidgets('an emergency call that waits for the connection says so, how long, and only offers Hang up (#3219)', (
    tester,
  ) async {
    const wait = EmergencyWait(number: '112', left: Duration(seconds: 14));
    Future<void> show(CallViewState state) => pumpLook(
      tester,
      CallView(state: state, actions: _SpyActions()),
      look: Look.light,
      height: 780,
    );
    await show(
      const CallViewState(
        party: CallParty(name: '112', number: '112'),
        phase: CallPhase.outgoing,
        outgoing: true,
        emergencyWait: wait,
      ),
    );
    const advice = 'The emergency call has not gone out yet. Use another phone if you can.';
    expect(find.text('112'), findsOneWidget);
    expect(find.text('Waiting for the connection, 14\u00a0s\u00a0left'), findsOneWidget);
    expect(tester.getSemantics(find.text(advice)), isSemantics(isLiveRegion: true));
    expect(find.bySemanticsLabel('Hang up'), findsOneWidget);
    expect(find.bySemanticsLabel('Mute'), findsNothing);

    // Beside a call that is up it is a line on that one's screen
    await show(
      const CallViewState(
        id: 'fernhill|1',
        party: CallParty(name: 'Greta Hansen', number: '203'),
        phase: CallPhase.active,
        emergencyWait: wait,
      ),
    );
    expect(find.text('112: Waiting for the connection, 14\u00a0s\u00a0left'), findsOneWidget);
    expect(find.text(advice), findsOneWidget);
    expect(find.bySemanticsLabel('Mute'), findsOneWidget);
  });

  testWidgets('an emergency call without the microphone says so and offers the one action that turns it on (P84)', (
    tester,
  ) async {
    final actions = _SpyActions();
    await pumpLook(
      tester,
      CallView(
        state: const CallViewState(
          party: CallParty(name: '112', number: '112'),
          phase: CallPhase.active,
          microphoneMissing: true,
        ),
        actions: actions,
      ),
      look: Look.light,
      height: 780,
    );
    expect(find.text("Your microphone is off: the other side can't hear you."), findsOneWidget);
    expect(
      tester.getSemantics(find.text("Your microphone is off: the other side can't hear you.")),
      isSemantics(isLiveRegion: true),
      reason: 'a screen reader says it when it appears',
    );
    expect(
      tester.getSemantics(find.bySemanticsLabel('Mute')),
      isSemantics(label: 'Mute', hint: "Your microphone is off: the other side can't hear you."),
      reason: 'nothing to mute without a microphone',
    );
    await tester.tap(find.byKey(const ValueKey('call-mic-turn-on')));
    expect(actions.micSettingsOpened, 1);
  });

  testWidgets('a call that took another microphone says which, and without a name that it is the computer\'s', (
    tester,
  ) async {
    for (final (name, line) in [
      ('Logitech C920', 'Microphone changed to Logitech C920'),
      ('', "Microphone changed to the computer's default"),
    ]) {
      await pumpLook(
        tester,
        CallView(
          state: CallViewState(
            party: const CallParty(name: 'Jonas Weber', number: '201'),
            phase: CallPhase.active,
            microphoneChangedTo: name,
          ),
          actions: _SpyActions(),
        ),
        look: Look.light,
        height: 780,
      );
      expect(find.text(line), findsOneWidget);
    }
  });

  testWidgets('Audio sheet lists the routes from telecom, follows the live call and picks by id', (tester) async {
    final actions = _SpyActions();
    const state = CallViewState(
      party: CallParty(name: 'Jonas Weber', number: '201'),
      phase: CallPhase.active,
      audioRouteItems: [
        CallAudioRouteItem(id: 'earpiece', name: '', kind: CallAudioRouteKind.earpiece, active: true),
        CallAudioRouteItem(id: 'speaker', name: '', kind: CallAudioRouteKind.speaker, active: false),
        CallAudioRouteItem(id: 'wired-1', name: '', kind: CallAudioRouteKind.wired, active: false),
        CallAudioRouteItem(id: 'bt-airpods', name: 'AirPods Pro', kind: CallAudioRouteKind.bluetooth, active: false),
        CallAudioRouteItem(id: 'car-1', name: '', kind: CallAudioRouteKind.car, active: false),
      ],
    );

    final live = ValueNotifier(state);
    addTearDown(live.dispose);
    await pumpLook(
      tester,
      Builder(
        builder: (ctx) => Center(
          child: TextButton(
            onPressed: () => unawaited(showAudioSheet(ctx, live: live, actions: actions)),
            child: const Text('Open Audio'),
          ),
        ),
      ),
      look: Look.light,
      height: 780,
    );

    await tester.tap(find.text('Open Audio'));
    await tester.pumpAndSettle();

    expect(find.widgetWithText(OptionRow, 'Phone'), findsOneWidget);
    expect(find.widgetWithText(OptionRow, 'Speaker'), findsOneWidget);
    expect(find.widgetWithText(OptionRow, 'Wired headset'), findsOneWidget);
    expect(find.widgetWithText(OptionRow, 'AirPods Pro'), findsOneWidget);
    expect(find.widgetWithText(OptionRow, 'Car audio'), findsOneWidget);
    bool picked(String title) => tester.widget<OptionRow>(find.widgetWithText(OptionRow, title)).selected;
    expect(picked('Phone'), isTrue);

    // A route that changes while the sheet is open (the car took the call) shows at once.
    live.value = CallViewState(
      party: state.party,
      phase: state.phase,
      audioRouteItems: [
        for (final r in state.audioRouteItems)
          CallAudioRouteItem(id: r.id, name: r.name, kind: r.kind, active: r.kind == CallAudioRouteKind.car),
      ],
    );
    await tester.pump();
    expect(picked('Car audio'), isTrue);
    expect(picked('Phone'), isFalse);

    // A tap asks for the route and closes the sheet; it never marks a route the phone has not taken.
    await tester.tap(find.widgetWithText(OptionRow, 'AirPods Pro'));
    await tester.pumpAndSettle();
    expect(actions.selectedAudioRoute, 'bt-airpods');
    expect(find.widgetWithText(OptionRow, 'AirPods Pro'), findsNothing);
  });

  testWidgets('CallSessionHost shows emergency dialer sheet and one-sentence permission rationale', (tester) async {
    final dialer = FakePhoneDialer(countryIsoValue: 'DE', modelName: 'Pixel 8');
    final permissions = FakeAppPermissions(
      microphone: PermissionState.notDetermined,
      requestMicrophoneResult: PermissionState.granted,
    );
    final telecom = tc.FakeTelecom();
    final service = MobileCallService(
      telecom: telecom,
      permissions: permissions,
      phoneDialer: dialer,
      connectivity: ce.StaticConnectivityMonitor(),
      tonePlayer: FakeCallTonePlayer(),
      tickInterval: const Duration(hours: 1),
    );
    addTearDown(() async {
      await service.dispose();
      await telecom.dispose();
    });

    await pumpLook(
      tester,
      ProviderScope(
        overrides: [
          phoneDialerProvider.overrideWithValue(dialer),
          callStateSourceProvider.overrideWithValue(service),
          callNoticesProvider.overrideWith((ref) => service.notices),
        ],
        child: const CallSessionHost(child: Center(child: Text('Body'))),
      ),
      look: Look.light,
      height: 780,
    );

    // 1. Dialing 112 opens the phone dialer and shows the emergency explanation sheet.
    await service.call('112');
    await tester.pumpAndSettle();
    expect(dialer.openedNumbers, ['112']);
    expect(find.text('Emergency call'), findsOneWidget);
    expect(find.text('Open phone dialer'), findsOneWidget);
    await tester.tap(find.text('Close'));
    await tester.pumpAndSettle();

    // 2. Dialing a normal number with undetermined mic shows 1-sentence rationale sheet first.
    final callFuture = service.call('201');
    await tester.pumpAndSettle();
    expect(find.text('Microphone'), findsOneWidget);
    expect(find.text('Allow'), findsOneWidget);
    expect(permissions.requestedMicrophoneCount, 0);
    await tester.tap(find.text('Allow'));
    await tester.pumpAndSettle();
    await callFuture;
    expect(permissions.requestedMicrophoneCount, 1);
  });

  testWidgets('the question beside an emergency call stands on the call screen, with Hang up in reach', (tester) async {
    final actions = _SpyActions();
    for (final (width, height) in const [(390.0, 780.0), (320.0, 568.0), (740.0, 360.0)]) {
      await pumpLook(
        tester,
        CallView(
          state: const CallViewState(
            party: CallParty(name: '112', number: '112'),
            phase: CallPhase.active,
            emergency: true,
            asksBesideEmergency: true,
            waiting: CallParty(name: 'Clara Fernhill', number: '200'),
          ),
          actions: actions,
        ),
        look: Look.light,
        width: width,
        height: height,
      );
      const question = 'Take another call during the emergency call? The emergency service keeps hearing you.';
      expect(find.text(question).hitTestable(), findsOneWidget);
      expect(find.text('Clara Fernhill'), findsOneWidget);
      actions
        ..besideEmergency.clear()
        ..hungUp = 0;
      for (final act in [
        () => tester.sendKeyEvent(LogicalKeyboardKey.enter),
        () => tester.sendKeyEvent(LogicalKeyboardKey.escape),
        () => tester.tap(find.text('Stay in the emergency call')),
        () => tester.tap(find.text('Take the other call')),
        () => tester.tap(find.byType(HangUpButton)),
      ]) {
        await act();
        await tester.pump();
      }
      expect(actions.besideEmergency, [false, false, false, true], reason: '$width x $height');
      expect(actions.hungUp, 1, reason: '$width x $height');
    }
  });

  testWidgets('beside an emergency call the other one goes on hold and comes back, without Swap', (tester) async {
    for (final talks in [true, false]) {
      await pumpLook(
        tester,
        CallView(
          state: CallViewState(
            party: const CallParty(name: '112', number: '112'),
            phase: CallPhase.active,
            emergency: true,
            otherTalks: talks,
            onHoldCall: const CallParty(name: 'Clara Fernhill', number: '200'),
            onHoldFor: const Duration(seconds: 31),
          ),
          actions: CallActions.none,
        ),
        look: Look.light,
        height: 780,
      );
      expect(find.text('Swap'), findsNothing);
      expect(find.text(talks ? '00:31' : 'On hold 00:31'), findsOneWidget);
      expect(find.text('Resume'), talks ? findsNothing : findsOneWidget);
    }
  });

  testWidgets('a muted call beside the emergency call says so, and Unmute takes it back', (tester) async {
    final actions = _SpyActions();
    await pumpLook(
      tester,
      CallView(
        state: const CallViewState(
          party: CallParty(name: '112', number: '112'),
          phase: CallPhase.active,
          emergency: true,
          otherTalks: true,
          otherMuted: true,
          onHoldCall: CallParty(name: 'Clara Fernhill', number: '200'),
          onHoldFor: Duration(seconds: 31),
        ),
        actions: actions,
      ),
      look: Look.light,
      height: 780,
    );
    expect(find.text('Muted, 00:31'), findsOneWidget);
    await tester.tap(find.text('Unmute'));
    expect(actions.unmuted, 1);
  });

  // An emergency notice stays until it is closed, and a later notice of
  // another kind waits behind it (#2324 review 99)
  testWidgets('an emergency notice stays until closed and is not replaced by a later notice', (tester) async {
    final notices = StreamController<CallNotice>.broadcast();
    addTearDown(notices.close);
    await pumpLook(
      tester,
      ProviderScope(
        overrides: [
          callStateSourceProvider.overrideWithValue(const _NoCalls()),
          callNoticesProvider.overrideWith((ref) => notices.stream),
        ],
        child: const CallSessionHost(child: Center(child: Text('Body'))),
      ),
      look: Look.light,
      height: 780,
    );
    const mayNot = 'The emergency call may not have gone out. Use another phone if you can. Still trying.';
    const notPlaced = 'The emergency call did not go out. Use another phone.';
    notices.add(const CallNotice(kind: CallNoticeKind.emergencyMayNotBeOut, number: '112'));
    await tester.pumpAndSettle();
    expect(find.text(mayNot), findsOneWidget);
    // The socket is back: it goes
    notices.add(const CallNotice(kind: CallNoticeKind.emergencyBack));
    await tester.pumpAndSettle();
    expect(find.text(mayNot), findsNothing);

    notices.add(const CallNotice(kind: CallNoticeKind.emergencyMayNotBeOut, number: '112'));
    await tester.pumpAndSettle();
    // The restart ended without a socket: "not placed" replaces it
    notices.add(const CallNotice(kind: CallNoticeKind.emergencyNotPlaced, number: '112'));
    await tester.pumpAndSettle();
    expect(find.text(mayNot), findsNothing);
    expect(find.text(notPlaced), findsOneWidget);
    // A later notice of another kind waits behind it, also past the 4 s a notice shows
    notices.add(const CallNotice(kind: CallNoticeKind.hangupSent));
    await tester.pumpAndSettle();
    await tester.pump(const Duration(seconds: 10));
    await tester.pumpAndSettle();
    expect(find.text(notPlaced), findsOneWidget);
    expect(find.text('The hang-up reached the server.'), findsNothing);
    // Closed by the person: the waiting one shows
    await tester.tap(find.byIcon(Icons.close));
    await tester.pumpAndSettle();
    expect(find.text(notPlaced), findsNothing);
    expect(find.text('The hang-up reached the server.'), findsOneWidget);
  });

  // An emergency notice comes before every waiting notice, and a notice
  // that stays and steps aside for it comes back after it (#2324)
  Future<StreamController<CallNotice>> noticeHost(WidgetTester tester) async {
    final notices = StreamController<CallNotice>.broadcast();
    addTearDown(notices.close);
    await pumpLook(
      tester,
      ProviderScope(
        overrides: [
          callStateSourceProvider.overrideWithValue(const _NoCalls()),
          callNoticesProvider.overrideWith((ref) => notices.stream),
        ],
        child: const CallSessionHost(child: Center(child: Text('Body'))),
      ),
      look: Look.light,
      height: 780,
    );
    return notices;
  }

  const mayNotText = 'The emergency call may not have gone out. Use another phone if you can. Still trying.';
  const notPlacedText = 'The emergency call did not go out. Use another phone.';
  const notSentText =
      'Hung up here, but the other side may still be connected. The hang-up goes out as soon as the server is back.';

  Future<void> closeNotice(WidgetTester tester) async {
    await tester.tap(find.byIcon(Icons.close));
    await tester.pumpAndSettle();
  }

  testWidgets('"did not go out" comes before a notice that waited behind "may not have gone out"', (tester) async {
    // Closed by noticeHost's tear-down
    // ignore: close_sinks
    final notices = await noticeHost(tester);
    notices.add(const CallNotice(kind: CallNoticeKind.emergencyMayNotBeOut, number: '112'));
    await tester.pumpAndSettle();
    notices.add(const CallNotice(kind: CallNoticeKind.hangupNotSent));
    await tester.pumpAndSettle();
    expect(find.text(mayNotText), findsOneWidget);
    expect(find.text(notSentText), findsNothing);
    notices.add(const CallNotice(kind: CallNoticeKind.emergencyNotPlaced, number: '112'));
    await tester.pumpAndSettle();
    expect(find.text(notPlacedText), findsOneWidget);
    expect(find.text(mayNotText), findsNothing);
    expect(find.text(notSentText), findsNothing);
    await closeNotice(tester);
    expect(find.text(notSentText), findsOneWidget);
    await closeNotice(tester);
    expect(find.text(notSentText), findsNothing);
    expect(find.text(mayNotText), findsNothing, reason: 'the replaced notice came back');
  });

  testWidgets('a notice that stays steps aside for an emergency notice and comes back after it', (tester) async {
    // Closed by noticeHost's tear-down
    // ignore: close_sinks
    final notices = await noticeHost(tester);
    notices.add(const CallNotice(kind: CallNoticeKind.hangupNotSent));
    await tester.pumpAndSettle();
    expect(find.text(notSentText), findsOneWidget);
    notices.add(const CallNotice(kind: CallNoticeKind.emergencyNotPlaced, number: '112'));
    await tester.pumpAndSettle();
    expect(find.text(notPlacedText), findsOneWidget);
    expect(find.text(notSentText), findsNothing);
    await closeNotice(tester);
    expect(find.text(notSentText), findsOneWidget, reason: 'the notice that stayed was lost');
    await closeNotice(tester);
    expect(find.text(notSentText), findsNothing);
  });

  testWidgets('a notice that stepped aside for "may not have gone out" comes back when the socket is back', (
    tester,
  ) async {
    // Closed by noticeHost's tear-down
    // ignore: close_sinks
    final notices = await noticeHost(tester);
    notices.add(const CallNotice(kind: CallNoticeKind.hangupNotSent));
    await tester.pumpAndSettle();
    notices.add(const CallNotice(kind: CallNoticeKind.emergencyMayNotBeOut, number: '112'));
    await tester.pumpAndSettle();
    expect(find.text(mayNotText), findsOneWidget);
    expect(find.text(notSentText), findsNothing);
    notices.add(const CallNotice(kind: CallNoticeKind.emergencyBack));
    await tester.pumpAndSettle();
    expect(find.text(mayNotText), findsNothing);
    expect(find.text(notSentText), findsOneWidget, reason: 'the notice that stayed was lost');
  });

  testWidgets('ElsewhereCallStrip shows device name and triggers Take it here', (tester) async {
    var took = false;
    await pumpLook(
      tester,
      ElsewhereCallStrip(
        call: const ElsewhereCall(id: 'c-1', systemId: 'fernhill', deviceName: 'Desktop app', remoteName: 'Nordlicht'),
        onTake: () => took = true,
      ),
      look: Look.light,
      height: 120,
    );

    expect(find.text('In a call on your Desktop app'), findsOneWidget);
    expect(find.text('Take it here'), findsOneWidget);
    await tester.tap(find.text('Take it here'));
    expect(took, isTrue);
  });
}

class _NoCalls implements CallStateSource {
  const _NoCalls();

  @override
  CallViewState? get current => null;

  @override
  Stream<CallViewState?> get changes => const Stream.empty();

  @override
  CallActions get actions => CallActions.none;

  @override
  bool get microphoneAllowed => true;
}
