import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:telecom/src/messages.g.dart';
import 'package:telecom/telecom.dart';

class _RecordingHostApi implements TelecomHostApi {
  WireTelecomConfig? lastConfig;
  WireIncomingCallRequest? lastIncoming;
  WireOutgoingCallRequest? lastOutgoing;
  WireCallUpdate? lastUpdate;
  String? lastConnectingCallId;
  String? lastConnectedCallId;
  (String, bool)? lastHeld;
  (String, bool)? lastMuted;
  (String, String)? lastSwap;
  (String, String)? lastGroup;
  (String, WireEndReason)? lastEnd;
  String? lastAudioRouteId;
  bool? lastProximityEnabled;
  WirePushWakePayload? lastSimulatedPush;
  int batterySettingsOpens = 0;
  int fullScreenSettingsOpens = 0;
  PlatformException? nextError;

  List<WireAudioRoute> routesToReturn = <WireAudioRoute>[
    WireAudioRoute(
      id: 'earpiece',
      name: 'Earpiece',
      type: WireAudioRouteType.earpiece,
      isCurrent: true,
    ),
    WireAudioRoute(
      id: 'car-1',
      name: 'CarPlay',
      type: WireAudioRouteType.car,
      isCurrent: false,
    ),
  ];

  WirePushTokens tokensToReturn = WirePushTokens(
    voipToken: 'deadbeef',
    alertToken: 'cafebabe',
    fcmToken: null,
    pushCompiledIn: true,
  );

  WirePermissionsStatus permissionsToReturn = WirePermissionsStatus(
    notificationsGranted: true,
    fullScreenIntentGranted: false,
    bluetoothConnectGranted: true,
    batteryOptimizationRestricted: true,
    phoneAccountEnabled: true,
    pushCompiledIn: false,
  );

  void _maybeThrow() {
    final err = nextError;
    nextError = null;
    if (err != null) {
      throw err;
    }
  }

  @override
  Future<void> configure(WireTelecomConfig config) async {
    _maybeThrow();
    lastConfig = config;
  }

  @override
  Future<void> reportIncomingCall(WireIncomingCallRequest request) async {
    _maybeThrow();
    lastIncoming = request;
  }

  @override
  Future<void> startOutgoingCall(WireOutgoingCallRequest request) async {
    _maybeThrow();
    lastOutgoing = request;
  }

  @override
  Future<void> updateCall(WireCallUpdate update) async {
    _maybeThrow();
    lastUpdate = update;
  }

  @override
  Future<void> reportOutgoingCallConnecting(String callId) async {
    _maybeThrow();
    lastConnectingCallId = callId;
  }

  @override
  Future<void> reportCallConnected(String callId) async {
    _maybeThrow();
    lastConnectedCallId = callId;
  }

  @override
  Future<void> setHeld(String callId, bool held) async {
    _maybeThrow();
    lastHeld = (callId, held);
  }

  @override
  Future<void> setMuted(String callId, bool muted) async {
    _maybeThrow();
    lastMuted = (callId, muted);
  }

  @override
  Future<void> swapCalls(String activeCallId, String heldCallId) async {
    _maybeThrow();
    lastSwap = (activeCallId, heldCallId);
  }

  @override
  Future<void> groupCalls(String callId, String groupWithCallId) async {
    _maybeThrow();
    lastGroup = (callId, groupWithCallId);
  }

  @override
  Future<void> endCall(String callId, WireEndReason reason) async {
    _maybeThrow();
    lastEnd = (callId, reason);
  }

  @override
  Future<List<WireAudioRoute>> getAudioRoutes() async {
    _maybeThrow();
    return routesToReturn;
  }

  @override
  Future<WireAudioRoute?> getCurrentAudioRoute() async {
    _maybeThrow();
    return routesToReturn.first;
  }

  @override
  Future<void> setAudioRoute(String routeId) async {
    _maybeThrow();
    lastAudioRouteId = routeId;
  }

  @override
  Future<void> setProximityEnabled(bool enabled) async {
    _maybeThrow();
    lastProximityEnabled = enabled;
  }

  @override
  Future<WirePushTokens> registerForPush() async {
    _maybeThrow();
    return tokensToReturn;
  }

  @override
  Future<void> simulatePush(WirePushWakePayload payload) async {
    _maybeThrow();
    lastSimulatedPush = payload;
  }

  @override
  Future<WirePermissionsStatus> getPermissionsStatus() async {
    _maybeThrow();
    return permissionsToReturn;
  }

  @override
  Future<WirePermissionsStatus> requestPermissions() async {
    _maybeThrow();
    return permissionsToReturn;
  }

  @override
  Future<void> openBatteryOptimizationSettings() async {
    _maybeThrow();
    batterySettingsOpens++;
  }

  @override
  Future<void> openFullScreenIntentSettings() async {
    _maybeThrow();
    fullScreenSettingsOpens++;
  }

  @override
  // ignore: non_constant_identifier_names
  BinaryMessenger? get pigeonVar_binaryMessenger => null;

  @override
  // ignore: non_constant_identifier_names
  String get pigeonVar_messageChannelSuffix => '';
}

Future<void> _sendFlutterApiMessage(
  String method,
  List<Object?> args,
) async {
  final channel = 'dev.flutter.pigeon.telecom.TelecomFlutterApi.$method';
  final encoded = TelecomFlutterApi.pigeonChannelCodec.encodeMessage(args)!;
  final completer = Completer<ByteData?>();
  TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
      .handlePlatformMessage(channel, encoded, completer.complete);
  await completer.future;
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  group('PlatformTelecom', () {
    test('tells Android it listens once its event handlers are set up', () async {
      const channel = MethodChannel('org.neopbx.telecom/android');
      final calls = <String>[];
      final messenger =
          TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
      messenger.setMockMethodCallHandler(channel, (call) async {
        calls.add(call.method);
        if (call.method == 'takeRecentWakes') {
          return <Object?>[
            <String, Object?>{
              'handle': 'h-1',
              'serverId': 'srv',
              'kind': 'INCOMING_CALL',
              'hasVideo': false,
              'provisionalCallId': 'call-1',
            },
          ];
        }
        return null;
      });
      addTearDown(() => messenger.setMockMethodCallHandler(channel, null));

      final telecom = PlatformTelecom(hostApi: _RecordingHostApi());
      addTearDown(telecom.dispose);
      await Future<void>.delayed(Duration.zero);
      expect(calls, contains('listen'));

      final wakes = await telecom.takeRecentWakes();
      expect(wakes.single.payload.handle, 'h-1');
      expect(wakes.single.payload.kind, PushWakeKind.incomingCall);
      expect(wakes.single.provisionalCallId, 'call-1');
    });

    test('an iPhone plays the call tones through the tone channel, Android through its own (#796)', () async {
      final messenger =
          TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
      const tones = MethodChannel('org.neopbx.telecom/tones');
      const android = MethodChannel('org.neopbx.telecom/android');
      final toneCalls = <String>[];
      final androidCalls = <String>[];
      messenger.setMockMethodCallHandler(tones, (call) async {
        toneCalls.add('${call.method} ${(call.arguments as Map?)?['tone'] ?? ''}'.trim());
        return call.method == 'playTone' ? true : null;
      });
      messenger.setMockMethodCallHandler(android, (call) async {
        androidCalls.add(call.method);
        return call.method == 'playTone' ? true : null;
      });
      addTearDown(() {
        messenger.setMockMethodCallHandler(tones, null);
        messenger.setMockMethodCallHandler(android, null);
        debugDefaultTargetPlatformOverride = null;
      });

      debugDefaultTargetPlatformOverride = TargetPlatform.iOS;
      final telecom = PlatformTelecom(hostApi: _RecordingHostApi());
      addTearDown(telecom.dispose);
      expect(await telecom.playCallTone(CallTone.ringback), isTrue);
      await telecom.stopCallTone();
      expect(toneCalls, ['playTone RINGBACK', 'stopTone']);
      expect(androidCalls.where((m) => m.contains('Tone')), isEmpty);

      debugDefaultTargetPlatformOverride = TargetPlatform.android;
      expect(await telecom.playCallTone(CallTone.busy), isTrue);
      expect(androidCalls, contains('playTone'));
      expect(toneCalls, hasLength(2));
      debugDefaultTargetPlatformOverride = null;
    });

    test('an iPhone takes the wakes Dart missed from its own channel (#872)', () async {
      final messenger =
          TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
      const wakes = MethodChannel('org.neopbx.telecom/wakes');
      messenger.setMockMethodCallHandler(wakes, (call) async {
        expect(call.method, 'takeRecentWakes');
        return <Object?>[
          <String, Object?>{
            'handle': 'h-ios',
            'serverId': 'srv',
            'kind': 'INCOMING_CALL',
            'hasVideo': false,
            'provisionalCallId': 'call-9',
          },
        ];
      });
      addTearDown(() {
        messenger.setMockMethodCallHandler(wakes, null);
        debugDefaultTargetPlatformOverride = null;
      });
      debugDefaultTargetPlatformOverride = TargetPlatform.iOS;
      final telecom = PlatformTelecom(hostApi: _RecordingHostApi());
      addTearDown(telecom.dispose);
      final taken = await telecom.takeRecentWakes();
      expect(taken.single.payload.handle, 'h-ios');
      expect(taken.single.provisionalCallId, 'call-9');
      debugDefaultTargetPlatformOverride = null;
    });

    late _RecordingHostApi hostApi;
    late PlatformTelecom telecom;

    setUp(() {
      hostApi = _RecordingHostApi();
      telecom = PlatformTelecom(hostApi: hostApi);
    });

    tearDown(() async {
      await telecom.dispose();
    });

    test('forwards call lifecycle and configuration through Pigeon host API', () async {
      await telecom.configure(
        const TelecomConfig(
          appName: 'NeoPBX',
          maxCallGroups: 2,
          maxCallsPerCallGroup: 2,
          supportsVideo: true,
          includesCallsInRecents: false,
          ringtoneSound: 'ring.caf',
          iconAssetName: 'CallKitIcon',
          provisionalCallerName: 'Incoming call',
          carSupportEnabled: true,
        ),
      );
      expect(hostApi.lastConfig?.appName, 'NeoPBX');
      expect(hostApi.lastConfig?.includesCallsInRecents, isFalse);
      expect(hostApi.lastConfig?.ringtoneSound, 'ring.caf');

      await telecom.reportIncomingCall(
        const IncomingCallRequest(
          callId: 'call-1',
          handle: '+493023125101',
          handleType: TelecomHandleType.phoneNumber,
          hasVideo: true,
          serverId: 'pbx.example.org',
        ),
      );
      expect(hostApi.lastIncoming?.callId, 'call-1');
      expect(hostApi.lastIncoming?.displayName, isNull);
      expect(hostApi.lastIncoming?.hasVideo, isTrue);

      await telecom.updateCall(
        const CallUpdate(
          callId: 'call-1',
          displayName: 'Anna Weber, Fernhill IT',
        ),
      );
      expect(hostApi.lastUpdate?.displayName, 'Anna Weber, Fernhill IT');

      await telecom.startOutgoingCall(
        const OutgoingCallRequest(
          callId: 'call-2',
          handle: '+493023125102',
          handleType: TelecomHandleType.phoneNumber,
          displayName: 'Jonas Richter',
        ),
      );
      expect(hostApi.lastOutgoing?.callId, 'call-2');

      await telecom.reportOutgoingCallConnecting('call-2');
      await telecom.reportCallConnected('call-2');
      expect(hostApi.lastConnectingCallId, 'call-2');
      expect(hostApi.lastConnectedCallId, 'call-2');

      await telecom.setHeld('call-1', held: true);
      await telecom.setMuted('call-2', muted: true);
      await telecom.swapCalls(activeCallId: 'call-2', heldCallId: 'call-1');
      await telecom.groupCalls(callId: 'call-1', groupWithCallId: 'call-2');
      await telecom.endCall('call-1', reason: TelecomEndReason.answeredElsewhere);

      expect(hostApi.lastHeld, ('call-1', true));
      expect(hostApi.lastMuted, ('call-2', true));
      expect(hostApi.lastSwap, ('call-2', 'call-1'));
      expect(hostApi.lastGroup, ('call-1', 'call-2'));
      expect(hostApi.lastEnd, ('call-1', WireEndReason.answeredElsewhere));
    });

    test('forwards audio, proximity, push and permissions calls', () async {
      final routes = await telecom.getAudioRoutes();
      expect(routes.length, 2);
      expect(routes[1].type, TelecomAudioRouteType.car);

      final current = await telecom.getCurrentAudioRoute();
      expect(current?.id, 'earpiece');

      await telecom.setAudioRoute('car-1');
      expect(hostApi.lastAudioRouteId, 'car-1');

      await telecom.setProximityEnabled(true);
      expect(hostApi.lastProximityEnabled, isTrue);

      final tokens = await telecom.registerForPush();
      expect(tokens.voipToken, 'deadbeef');
      expect(tokens.alertToken, 'cafebabe');
      expect(tokens.pushCompiledIn, isTrue);

      await telecom.simulatePush(
        const PushWakePayload(
          handle: 'opaque-99',
          serverId: 'pbx.example.org',
          kind: PushWakeKind.incomingCall,
          alreadyEnded: true,
        ),
      );
      expect(hostApi.lastSimulatedPush?.handle, 'opaque-99');
      expect(hostApi.lastSimulatedPush?.alreadyEnded, isTrue);

      final perms = await telecom.getPermissionsStatus();
      expect(perms.batteryOptimizationRestricted, isTrue);
      expect(perms.fullScreenIntentGranted, isFalse);
      expect(perms.pushCompiledIn, isFalse);

      await telecom.openBatteryOptimizationSettings();
      await telecom.openFullScreenIntentSettings();
      expect(hostApi.batterySettingsOpens, 1);
      expect(hostApi.fullScreenSettingsOpens, 1);
    });

    test('maps PlatformException to TelecomException', () async {
      hostApi.nextError = PlatformException(
        code: 'call_not_found',
        message: 'No active call',
      );
      await expectLater(
        telecom.setHeld('missing', held: true),
        throwsA(
          isA<TelecomException>()
              .having((e) => e.code, 'code', 'call_not_found')
              .having((e) => e.message, 'message', 'No active call'),
        ),
      );
    });

    test('decodes every Pigeon FlutterApi callback into typed TelecomEvents', () async {
      final received = <TelecomEvent>[];
      final sub = telecom.events.listen(received.add);

      await _sendFlutterApiMessage('onCallAnswered', <Object?>['c1']);
      await _sendFlutterApiMessage('onCallEnded', <Object?>[
        'c1',
        WireEndReason.declined,
      ]);
      await _sendFlutterApiMessage('onCallHeld', <Object?>['c1', true]);
      await _sendFlutterApiMessage('onCallMuted', <Object?>['c1', true]);
      await _sendFlutterApiMessage('onCallDtmf', <Object?>['c1', '5']);
      await _sendFlutterApiMessage('onCallsGrouped', <Object?>['c1', 'c2']);
      await _sendFlutterApiMessage('onCallsSwapped', <Object?>['c2', 'c1']);
      await _sendFlutterApiMessage('onOutgoingCallStarted', <Object?>[
        'c3',
        '+493023125105',
        false,
      ]);
      await _sendFlutterApiMessage('onAudioSessionStateChanged', <Object?>[
        true,
      ]);
      await _sendFlutterApiMessage('onAudioRoutesChanged', <Object?>[
        <WireAudioRoute>[
          WireAudioRoute(
            id: 'bt-1',
            name: 'Office headset',
            type: WireAudioRouteType.bluetooth,
            isCurrent: true,
          ),
        ],
        WireAudioRoute(
          id: 'bt-1',
          name: 'Office headset',
          type: WireAudioRouteType.bluetooth,
          isCurrent: true,
        ),
      ]);
      await _sendFlutterApiMessage('onProximityChanged', <Object?>[true]);
      await _sendFlutterApiMessage('onPushTokensChanged', <Object?>[
        WirePushTokens(voipToken: 'v1', alertToken: 'a1', pushCompiledIn: true),
      ]);
      await _sendFlutterApiMessage('onPushWakeReceived', <Object?>[
        WirePushWakePayload(
          handle: 'opaque-1',
          serverId: 'pbx.example.org',
          kind: WirePushWakeKind.incomingCall,
          alreadyEnded: false,
          hasVideo: false,
        ),
        'prov-1',
      ]);

      await sub.cancel();

      expect(received, <TelecomEvent>[
        const CallAnsweredEvent('c1'),
        const CallEndedEvent('c1', TelecomEndReason.declined),
        const CallHeldEvent('c1', held: true),
        const CallMutedEvent('c1', muted: true),
        const CallDtmfEvent('c1', '5'),
        const CallsGroupedEvent('c1', groupWithCallId: 'c2'),
        const CallsSwappedEvent(activeCallId: 'c2', heldCallId: 'c1'),
        const OutgoingCallStartedEvent(
          callId: 'c3',
          handle: '+493023125105',
          hasVideo: false,
        ),
        const AudioSessionStateEvent(active: true),
        const AudioRoutesChangedEvent(
          routes: <AudioRoute>[
            AudioRoute(
              id: 'bt-1',
              name: 'Office headset',
              type: TelecomAudioRouteType.bluetooth,
              isCurrent: true,
            ),
          ],
          current: AudioRoute(
            id: 'bt-1',
            name: 'Office headset',
            type: TelecomAudioRouteType.bluetooth,
            isCurrent: true,
          ),
        ),
        const ProximityChangedEvent(isNear: true),
        const PushTokensChangedEvent(
          PushTokens(voipToken: 'v1', alertToken: 'a1', pushCompiledIn: true),
        ),
        const PushWakeReceivedEvent(
          payload: PushWakePayload(
            handle: 'opaque-1',
            serverId: 'pbx.example.org',
            kind: PushWakeKind.incomingCall,
          ),
          provisionalCallId: 'prov-1',
        ),
      ]);
    });
  });

  group('FakeTelecom', () {
    late FakeTelecom fake;

    setUp(() {
      fake = FakeTelecom();
    });

    tearDown(() async {
      await fake.dispose();
    });

    test('supports full call lifecycle, delayed display name and auto proximity cleanup', () async {
      final events = <TelecomEvent>[];
      fake.events.listen(events.add);

      await fake.reportIncomingCall(
        const IncomingCallRequest(
          callId: 'c1',
          handle: '+493023125101',
        ),
      );
      expect(fake.calls['c1']?.displayName, isNull);
      expect(fake.calls['c1']?.state, FakeCallState.ringing);

      await fake.updateCall(
        const CallUpdate(callId: 'c1', displayName: 'Anna Weber'),
      );
      expect(fake.calls['c1']?.displayName, 'Anna Weber');

      fake.simulateSystemAnswer('c1');
      await fake.setHeld('c1', held: true);
      await fake.setHeld('c1', held: false);
      await fake.setMuted('c1', muted: true);
      await fake.setProximityEnabled(true);
      fake.simulateProximityNear(isNear: true);
      fake.simulateSystemDtmf('c1', '9');

      expect(fake.calls['c1']?.state, FakeCallState.active);
      expect(fake.calls['c1']?.muted, isTrue);
      expect(fake.isProximityEnabled, isTrue);
      expect(fake.isProximityNear, isTrue);

      await fake.endCall('c1', reason: TelecomEndReason.remoteEnded);
      await Future<void>.delayed(Duration.zero);
      expect(fake.calls['c1']?.state, FakeCallState.ended);
      expect(fake.calls['c1']?.endReason, TelecomEndReason.remoteEnded);
      expect(fake.isProximityEnabled, isFalse);
      expect(fake.isAudioSessionActive, isFalse);
      expect(events, contains(const CallAnsweredEvent('c1')));
      expect(events, contains(const CallHeldEvent('c1', held: true)));
      expect(events, contains(const CallMutedEvent('c1', muted: true)));
      expect(events, contains(const CallDtmfEvent('c1', '9')));
    });

    test('enforces maxCallGroups and swaps or groups two calls', () async {
      await fake.configure(const TelecomConfig(maxCallGroups: 1));
      await fake.reportIncomingCall(
        const IncomingCallRequest(callId: 'c1', handle: '+493023125101'),
      );
      await expectLater(
        fake.reportIncomingCall(
          const IncomingCallRequest(callId: 'c2', handle: '+493023125102'),
        ),
        throwsA(
          isA<TelecomException>().having(
            (e) => e.code,
            'code',
            'call_limit_reached',
          ),
        ),
      );

      await fake.configure(const TelecomConfig(maxCallGroups: 2));
      fake.simulateSystemAnswer('c1');
      await fake.reportIncomingCall(
        const IncomingCallRequest(callId: 'c2', handle: '+493023125102'),
      );
      fake.simulateSystemAnswer('c2');

      expect(fake.calls['c1']?.state, FakeCallState.held);
      expect(fake.calls['c2']?.state, FakeCallState.active);

      await fake.swapCalls(activeCallId: 'c2', heldCallId: 'c1');
      expect(fake.calls['c1']?.state, FakeCallState.active);
      expect(fake.calls['c2']?.state, FakeCallState.held);

      await fake.groupCalls(callId: 'c1', groupWithCallId: 'c2');
      expect(fake.calls['c1']?.groupWithCallId, 'c2');
      expect(fake.calls['c2']?.groupWithCallId, 'c1');
    });

    test('switches audio routes and rejects unknown route ids', () async {
      await fake.setAudioRoute('speaker');
      final current = await fake.getCurrentAudioRoute();
      expect(current?.id, 'speaker');
      expect(current?.type, TelecomAudioRouteType.speaker);

      await expectLater(
        fake.setAudioRoute('missing-route'),
        throwsA(
          isA<TelecomException>().having((e) => e.code, 'code', 'route_not_found'),
        ),
      );
    });

    test('handles simulated incoming, ended-elsewhere and already-ended pushes', () async {
      final events = <TelecomEvent>[];
      fake.events.listen(events.add);

      await fake.simulatePush(
        const PushWakePayload(
          handle: 'opaque-42',
          serverId: 'pbx.example.org',
          kind: PushWakeKind.incomingCall,
        ),
      );
      final wakeEvent = events.whereType<PushWakeReceivedEvent>().single;
      final provisionalId = wakeEvent.provisionalCallId!;
      expect(fake.calls[provisionalId]?.state, FakeCallState.ringing);
      expect(fake.calls[provisionalId]?.displayName, 'Incoming call');

      await fake.simulatePush(
        const PushWakePayload(
          handle: 'opaque-42',
          serverId: 'pbx.example.org',
          kind: PushWakeKind.callEndedElsewhere,
        ),
      );
      expect(fake.calls[provisionalId]?.state, FakeCallState.ended);
      expect(
        fake.calls[provisionalId]?.endReason,
        TelecomEndReason.answeredElsewhere,
      );

      await fake.simulatePush(
        const PushWakePayload(
          handle: 'opaque-gone',
          serverId: 'pbx.example.org',
          kind: PushWakeKind.incomingCall,
          callId: 'gone-call',
          alreadyEnded: true,
        ),
      );
      await Future<void>.delayed(Duration.zero);
      expect(fake.calls['gone-call']?.state, FakeCallState.ended);
      expect(
        events,
        contains(const CallEndedEvent('gone-call', TelecomEndReason.answeredElsewhere)),
      );
    });
  });
}
