import 'dart:async';

import 'package:call_engine/call_engine.dart';
import 'package:call_engine/flutter_webrtc.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:flutter_webrtc/flutter_webrtc.dart' as rtc;

import 'fakes.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  const methodChannel = MethodChannel('FlutterWebRTC.Method');
  const pcId = 'pc-test-1';

  late Set<String> disposedTrackIds;
  late List<MethodCall> calls;
  late bool hasAttachedSenderTrack;
  late bool senderActive;
  // Before the two sides agreed, WebRTC lists no encoding of the sender
  late bool agreed;
  late int refusedParameters;
  Completer<void>? parametersGate;
  // The devices selected, and whether the call sent then
  late List<(Object?, bool)> selected;
  late Set<Object?> gone;
  late String currentDirection;
  // The addresses found, and whether they come after the description is set
  late bool gathersLate;
  late List<String> candidates;

  Future<void> emitPeerEvent(Map<String, Object?> event) async {
    final encoded = const StandardMethodCodec().encodeSuccessEnvelope(event);
    await TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
        .handlePlatformMessage(
          'FlutterWebRTC/peerConnectionEvent$pcId',
          encoded,
          (_) {},
        );
  }

  Map<String, Object?> buildSenderMap() => <String, Object?>{
    'senderId': 'sender-1',
    'ownsTrack': true,
    'track': hasAttachedSenderTrack
        ? <String, Object?>{
            'id': 'local-mic-1',
            'label': 'audio',
            'kind': 'audio',
            'enabled': true,
          }
        : <String, Object?>{},
    'rtpParameters': <String, Object?>{
      'transactionId': 'tx-1',
      'rtcp': <String, Object?>{'cname': 'c', 'reducedSize': false},
      'headerExtensions': <Object?>[],
      'encodings': <Object?>[
        if (agreed) <String, Object?>{
            'active': senderActive,
            // As the desktop's plugin gives a limit that is not set
            'maxBitrate': 0,
            'ssrc': 1,
          },
      ],
      'codecs': <Object?>[],
    },
  };

  Map<String, Object?> buildReceiverMap(String trackId) => <String, Object?>{
    'receiverId': 'receiver-1',
    'track': <String, Object?>{
      'id': trackId,
      'label': 'audio',
      'kind': 'audio',
      'enabled': true,
    },
    'rtpParameters': <String, Object?>{
      'transactionId': 'tx-2',
      'rtcp': <String, Object?>{'cname': 'c', 'reducedSize': false},
      'headerExtensions': <Object?>[],
      'encodings': <Object?>[],
      'codecs': <Object?>[],
    },
  };

  Map<String, Object?> buildTransceiverMap(String remoteTrackId) =>
      <String, Object?>{
        'transceiverId': '0',
        'mid': '0',
        'direction': currentDirection,
        'sender': buildSenderMap(),
        'receiver': buildReceiverMap(remoteTrackId),
      };

  setUp(() {
    selected = <(Object?, bool)>[];
    gone = <Object?>{};
    disposedTrackIds = <String>{};
    calls = <MethodCall>[];
    hasAttachedSenderTrack = true;
    senderActive = true;
    agreed = true;
    refusedParameters = 0;
    parametersGate = null;
    currentDirection = 'sendrecv';
    gathersLate = false;
    candidates = <String>[];

    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
        .setMockMethodCallHandler(
          'FlutterWebRTC/peerConnectionEvent$pcId' == ''
              ? methodChannel
              : const MethodChannel('FlutterWebRTC/peerConnectionEvent$pcId'),
          (MethodCall call) async => null,
        );

    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
        .setMockMethodCallHandler(methodChannel, (MethodCall call) async {
          calls.add(call);
          final args =
              (call.arguments as Map<Object?, Object?>?) ??
              const <Object?, Object?>{};
          switch (call.method) {
            case 'initialize':
              return null;
            case 'createPeerConnection':
              return <String, Object?>{'peerConnectionId': pcId};
            case 'addTransceiver':
              return buildTransceiverMap('remote-audio-1');
            case 'getTransceivers':
              return <String, Object?>{
                'transceivers': <Object?>[
                  buildTransceiverMap('remote-audio-1'),
                ],
              };
            case 'getSenders':
              return <String, Object?>{
                'senders': <Object?>[buildSenderMap()],
              };
            case 'getReceivers':
              return <String, Object?>{
                'receivers': <Object?>[buildReceiverMap('remote-audio-1')],
              };
            case 'rtpTransceiverSetDirection':
              currentDirection = (args['direction'] as String?) ?? 'sendrecv';
              return null;
            case 'createAnswer':
              return <String, Object?>{
                'sdp': buildTestSdp(direction: SdpDirection.sendrecv),
                'type': 'answer',
              };
            case 'createOffer':
              return <String, Object?>{
                'sdp': buildTestSdp(direction: SdpDirection.sendonly),
                'type': 'offer',
              };
            case 'setLocalDescription':
              agreed = true;
              if (gathersLate) {
                candidates = <String>[];
                return null;
              }
              await emitPeerEvent(<String, Object?>{
                'event': 'iceGatheringState',
                'state': 'complete',
              });
              return null;
            case 'getLocalDescription':
              return <String, Object?>{
                'sdp':
                    buildTestSdp(direction: SdpDirection.sendonly) +
                    candidates.map((c) => 'a=candidate:$c\r\n').join(),
                'type': 'offer',
              };
            case 'setRemoteDescription':
              return null;
            case 'mediaStreamTrackSetEnable':
              final trackId = args['trackId'] as String?;
              if (trackId != null && disposedTrackIds.contains(trackId)) {
                throw PlatformException(
                  code: 'error',
                  message: 'MediaStreamTrack has been disposed.',
                );
              }
              return null;
            case 'getSources':
              return <String, Object?>{
                'sources': <Object?>[
                  <String, Object?>{'deviceId': 'default', 'label': '', 'kind': 'audioinput', 'groupId': ''},
                ],
              };
            case 'selectAudioInput':
            case 'selectAudioOutput':
              final id = (call.arguments! as Map<Object?, Object?>)['deviceId'];
              if (gone.contains(id)) throw PlatformException(code: 'gone');
              selected.add((id, senderActive));
              return null;
            case 'rtpSenderSetParameters':
              if (parametersGate != null) {
                await parametersGate!.future;
              }
              if (refusedParameters > 0) {
                refusedParameters--;
                throw PlatformException(code: 'error', message: 'refused');
              }
              final parameters = args['parameters']! as Map<Object?, Object?>;
              final encodings = parameters['encodings']! as List<Object?>;
              final encoding = encodings.single! as Map<Object?, Object?>;
              expect(encoding.keys, unorderedEquals(<String>['active', 'priority']));
              senderActive = encoding['active']! as bool;
              return <String, Object?>{'result': true};
            case 'getUserMedia':
              return <String, Object?>{
                'streamId': 'stream-1',
                'audioTracks': <Object?>[
                  <String, Object?>{
                    'id': 'mic-native',
                    'label': 'audio',
                    'kind': 'audio',
                    'enabled': true,
                  },
                ],
                'videoTracks': <Object?>[],
              };
            case 'canInsertDtmf':
              // Match flutter_webrtc on Android and iOS, where canInsertDtmf is
              // not implemented on the native method channel.
              throw MissingPluginException(
                'No implementation for canInsertDtmf',
              );
            case 'sendDtmf':
              return 'success';
            case 'peerConnectionClose':
            case 'peerConnectionDispose':
              return null;
            default:
              return null;
          }
        });
  });

  tearDown(() {
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
        .setMockMethodCallHandler(methodChannel, null);
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
        .setMockMethodCallHandler(
          const MethodChannel('FlutterWebRTC/peerConnectionEvent$pcId'),
          null,
        );
  });

  test(
    'hold and resume survive Android disposed remote MediaStreamTrack wrappers',
    () async {
      final pc = await FlutterWebRtcPeerConnection.create(
        iceServers: const <IceServer>[],
        iceGatheringTimeout: const Duration(milliseconds: 50),
      );
      addTearDown(pc.close);

      // Initial call connects and emits a remote audio track.
      await emitPeerEvent(<String, Object?>{
        'event': 'onTrack',
        'streams': <Object?>[],
        'receiver': buildReceiverMap('remote-audio-1'),
        'track': <String, Object?>{
          'id': 'remote-audio-1',
          'label': 'audio',
          'kind': 'audio',
          'enabled': true,
        },
        'transceiver': buildTransceiverMap('remote-audio-1'),
      });
      await pc.setRemoteAudioEnabled(enabled: true);

      // Even if a native track wrapper is already disposed when toggled, the
      // fire-and-forget setter must not surface an uncaught PlatformException.
      disposedTrackIds.add('remote-audio-1');
      await pc.setRemoteAudioEnabled(enabled: false);
      await Future<void>.delayed(const Duration(milliseconds: 20));

      // Hold re-INVITE (`sendonly` offer -> `recvonly` remote answer) clears
      // the removed remote track so resume does not poke the disposed wrapper.
      calls.clear();
      await pc.createReInviteOffer(direction: SdpDirection.sendonly);
      await pc.setRemoteAnswer(buildTestSdp(direction: SdpDirection.recvonly));

      await pc.setRemoteAudioEnabled(enabled: true);
      await Future<void>.delayed(const Duration(milliseconds: 20));
      expect(
        calls.where((c) => c.method == 'mediaStreamTrackSetEnable'),
        isEmpty,
      );

      // Resume re-INVITE completes and emits a fresh live remote track wrapper.
      await pc.createReInviteOffer(direction: SdpDirection.sendrecv);
      await emitPeerEvent(<String, Object?>{
        'event': 'onTrack',
        'streams': <Object?>[],
        'receiver': buildReceiverMap('remote-audio-2'),
        'track': <String, Object?>{
          'id': 'remote-audio-2',
          'label': 'audio',
          'kind': 'audio',
          'enabled': false,
        },
        'transceiver': buildTransceiverMap('remote-audio-2'),
      });
      await pc.setRemoteAnswer(buildTestSdp(direction: SdpDirection.sendrecv));
      await Future<void>.delayed(const Duration(milliseconds: 20));

      final enableCalls = calls
          .where((c) => c.method == 'mediaStreamTrackSetEnable')
          .toList();
      expect(enableCalls, isNotEmpty);
      final lastArgs = enableCalls.last.arguments! as Map<Object?, Object?>;
      expect(lastArgs['trackId'], 'remote-audio-2');
      expect(lastArgs['enabled'], isTrue);
    },
  );

  test('an offer that restarts ICE waits for its own addresses, not for the '
      "last round's end (#3314)", () async {
    final pc = await FlutterWebRtcPeerConnection.create(
      iceServers: const <IceServer>[],
      iceGatheringTimeout: const Duration(seconds: 2),
    );
    addTearDown(pc.close);
    Future<void> gathering(String state) => emitPeerEvent(<String, Object?>{
      'event': 'iceGatheringState',
      'state': state,
    });
    await pc.createOffer();

    gathersLate = true;
    var done = false;
    final offer = pc
        .createReInviteOffer(
          direction: SdpDirection.sendrecv,
          iceRestart: true,
        )
        .whenComplete(() => done = true);
    await Future<void>.delayed(const Duration(milliseconds: 20));
    // The end of the round before can still be on its way
    await gathering('complete');
    await Future<void>.delayed(const Duration(milliseconds: 20));
    expect(done, isFalse, reason: 'it has no address yet');

    await gathering('gathering');
    candidates = <String>['1 1 udp 2130706431 192.0.2.7 40000 typ host'];
    await gathering('complete');
    expect(await offer, contains('192.0.2.7'));
  });

  test('a search for addresses that its dial gave up leaves the next one alone', () async {
    final pc = await FlutterWebRtcPeerConnection.create(
      iceServers: const <IceServer>[],
      iceGatheringTimeout: const Duration(seconds: 2),
    );
    addTearDown(pc.close);
    gathersLate = true;
    Future<void> gathering(String state) => emitPeerEvent(<String, Object?>{
      'event': 'iceGatheringState',
      'state': state,
    });
    final over = Completer<void>();
    final waited = Stopwatch()..start();
    final first = pc.createOffer(iceRestart: true, until: over.future);
    await Future<void>.delayed(const Duration(milliseconds: 20));
    await gathering('gathering');
    await gathering('complete');
    await first;

    // The time runs out while a later search is on
    final next = pc.createOffer(iceRestart: true);
    await Future<void>.delayed(const Duration(milliseconds: 20));
    over.complete();
    await Future<void>.delayed(const Duration(milliseconds: 20));
    await gathering('gathering');
    candidates = <String>['1 1 udp 2130706431 192.0.2.7 40000 typ host'];
    await gathering('complete');
    expect(await next, contains('192.0.2.7'));
    expect(waited.elapsed, lessThan(const Duration(seconds: 1)));

    // Over already, it waits for nothing
    waited.reset();
    await pc.createOffer(iceRestart: true, until: over.future);
    expect(waited.elapsed, lessThan(const Duration(seconds: 1)));
  });

  test('an offer the far side did not take is withdrawn for what was agreed '
      'before', () async {
    final pc = await FlutterWebRtcPeerConnection.create(
      iceServers: const <IceServer>[],
      iceGatheringTimeout: const Duration(milliseconds: 50),
    );
    addTearDown(pc.close);
    // The far side called: its description was an offer of both roles
    final theirs =
        '${buildTestSdp(direction: SdpDirection.sendrecv)}a=setup:actpass\r\n';
    await pc.setRemoteOffer(theirs);
    Future<void> state(String name) =>
        emitPeerEvent(<String, Object?>{'event': 'signalingState', 'state': name});

    await state('stable');
    calls.clear();
    await pc.withdrawOffer();
    expect(calls, isEmpty, reason: 'no offer is on its way');

    await pc.createReInviteOffer(direction: SdpDirection.sendonly);
    await state('have-local-offer');
    expect(currentDirection, 'sendonly');
    calls.clear();
    await pc.withdrawOffer();
    expect(currentDirection, 'sendrecv');
    expect(
      calls.map((c) => c.method),
      containsAllInOrder(['setLocalDescription', 'setRemoteDescription']),
    );
    final agreed =
        (calls.firstWhere((c) => c.method == 'setRemoteDescription').arguments!
            as Map<Object?, Object?>)['description']! as Map<Object?, Object?>;
    expect(agreed['type'], 'answer');
    expect(agreed['sdp'], theirs.replaceAll('actpass', 'passive'));
  });

  test(
    'sendDtmf sends RFC 4733 tones when canInsertDtmf is unimplemented on mobile',
    () async {
      final pc = await FlutterWebRtcPeerConnection.create(
        iceServers: const <IceServer>[],
        iceGatheringTimeout: const Duration(milliseconds: 50),
      );
      addTearDown(pc.close);

      // Remote SDP includes telephone-event -> insertDTMF runs despite
      // MissingPluginException from canInsertDtmf.
      await pc.setRemoteAnswer(
        '${buildTestSdp(direction: SdpDirection.sendrecv)}'
        'a=rtpmap:101 telephone-event/8000\r\n',
      );
      expect(await pc.sendDtmf('159#'), isTrue);
      final dtmfCalls = calls.where((c) => c.method == 'sendDtmf').toList();
      expect(dtmfCalls, hasLength(1));
      expect(
        (dtmfCalls.single.arguments! as Map<Object?, Object?>)['tone'],
        '159#',
      );

      // Remote SDP without telephone-event returns false for SIP INFO fallback.
      await pc.setRemoteAnswer(
        'v=0\r\n'
        'o=- 1 1 IN IP4 192.0.2.1\r\n'
        's=-\r\n'
        'c=IN IP4 192.0.2.1\r\n'
        't=0 0\r\n'
        'm=audio 10000 UDP/TLS/RTP/SAVPF 111\r\n'
        'a=rtpmap:111 opus/48000/2\r\n'
        'a=sendrecv\r\n',
      );
      expect(await pc.sendDtmf('1'), isFalse);

      // Detached local audio track (held call) returns false.
      await pc.setRemoteAnswer(
        '${buildTestSdp(direction: SdpDirection.sendrecv)}'
        'a=rtpmap:101 telephone-event/8000\r\n',
      );
      hasAttachedSenderTrack = false;
      expect(await pc.sendDtmf('1'), isFalse);
    },
  );

  group('a muted microphone (#3291)', () {
    setUp(() => FlutterWebRtcPeerConnection.tryAgainAfter = const Duration(milliseconds: 60));
    late FlutterWebRtcPeerConnection pc;
    late FlutterWebRtcLocalAudioTrack mic;

    setUp(() async {
      hasAttachedSenderTrack = false;
      pc = await FlutterWebRtcPeerConnection.create(
        iceServers: const <IceServer>[],
        iceGatheringTimeout: const Duration(milliseconds: 50),
      );
      addTearDown(pc.close);
      await pc.setRemoteOffer(
        '${buildTestSdp(direction: SdpDirection.sendrecv)}'
        'a=rtpmap:101 telephone-event/8000\r\n',
      );
      final stream = await rtc.navigator.mediaDevices.getUserMedia(
        <String, Object?>{'audio': true},
      );
      mic = FlutterWebRtcLocalAudioTrack(
        nativeStream: stream,
        nativeTrack: stream.getAudioTracks().single,
      );
    });

    List<Object?> sent() => <Object?>[
      for (final c in calls)
        if (c.method == 'rtpSenderReplaceTrack')
          (c.arguments! as Map<Object?, Object?>)['trackId'],
    ];
    Future<void> settle() => Future<void>.delayed(const Duration(milliseconds: 5));

    test('is taken by the call once it is unmuted', () async {
      mic.enabled = false;
      await pc.attachLocalTrack(mic);
      await settle();
      expect(sent(), isEmpty);
      expect(senderActive, isFalse, reason: 'WebRTC records for all that send');

      mic.enabled = true;
      await settle();
      expect(sent(), <Object?>['mic-native']);
      expect(senderActive, isTrue);

      // Muting during the call leaves it attached: WebRTC stops recording
      mic.enabled = false;
      mic.enabled = true;
      await settle();
      expect(sent(), hasLength(1));
    });

    test('keeps an incoming call silent from its answer on', () async {
      agreed = false;
      mic.enabled = false;
      await pc.attachLocalTrack(mic);
      expect(senderActive, isTrue, reason: 'nothing to switch off yet');
      await pc.createAnswer(direction: SdpDirection.sendrecv);
      expect(senderActive, isFalse);
      mic.enabled = true;
      await settle();
      expect(senderActive, isTrue);
      expect(sent(), <Object?>['mic-native']);
    });

    test('goes to no call that was put on hold or ended meanwhile', () async {
      mic.enabled = false;
      await pc.attachLocalTrack(mic);
      await pc.attachLocalTrack(null);
      calls.clear();
      mic.enabled = true;
      await settle();
      expect(sent(), isEmpty);
      // Resumed, it sends again
      await pc.attachLocalTrack(mic);
      expect(senderActive, isTrue);

      mic.enabled = false;
      await pc.attachLocalTrack(mic);
      await pc.close();
      calls.clear();
      mic.enabled = true;
      await settle();
      expect(sent(), isEmpty);
    });

    test('a call muted while it is up sends again after the other side changed it', () async {
      await pc.attachLocalTrack(mic);
      expect(senderActive, isTrue);
      mic.enabled = false;
      // The other side holds, or its network changed: a new offer
      await pc.createAnswer(direction: SdpDirection.sendrecv);
      mic.enabled = true;
      await settle();
      expect(senderActive, isTrue, reason: 'unmuted, the other side hears it');
    });

    test('unmutes after a second mute while WebRTC switches the sender off', () async {
      await pc.attachLocalTrack(mic);
      mic.enabled = false;
      parametersGate = Completer<void>();
      final answer = pc.setRemoteAnswer(buildTestSdp());
      await settle();
      expect(calls.last.method, 'rtpSenderSetParameters');
      mic.enabled = true;
      await settle();
      mic.enabled = false;
      parametersGate!.complete();
      await answer;
      expect(senderActive, isFalse);

      mic.enabled = true;
      await settle();
      expect(senderActive, isTrue);
    });

    test('is changed on a Mac while the call sends nothing, and the call sends again after', () async {
      await pc.attachLocalTrack(mic);
      expect(senderActive, isTrue);
      calls.clear();
      late bool sending;
      await FlutterWebRtcPeerConnection.whileNoneSends(() async => sending = senderActive);
      expect(sending, isFalse);
      expect(senderActive, isTrue);
      expect(sent(), <Object?>['', 'mic-native']);

      // One that does not change leaves no call silent
      await expectLater(
        FlutterWebRtcPeerConnection.whileNoneSends(() async => throw StateError('gone')),
        throwsStateError,
      );
      expect(senderActive, isTrue);

      // Muted meanwhile, it stays silent until it is unmuted
      await FlutterWebRtcPeerConnection.whileNoneSends(() async => mic.enabled = false);
      expect(senderActive, isFalse);
      mic.enabled = true;
      await settle();
      expect(senderActive, isTrue);
    });

    test('on a Mac another speaker takes the microphone again, one change after the other', () async {
      await pc.attachLocalTrack(mic);
      final devices = FlutterWebRtcSystemDevices(macOS: true);
      await Future.wait(<Future<void>>[
        devices.useMicrophone('headset-mic'),
        devices.useSpeaker('headset'),
      ]);
      expect(selected, <Object?>[
        // Whether the call sent meanwhile
        ('headset-mic', false),
        ('headset', true),
        ('headset-mic', false),
      ]);
      expect(senderActive, isTrue);

      // The microphone went with the headset: the system's default
      selected.clear();
      gone.add('headset-mic');
      await devices.useSpeaker('built-in');
      expect(selected, <Object?>[('built-in', true), ('default', false)]);
      expect(senderActive, isTrue);
    });

    test('on a Mac a muted call sends silence while the speaker changes, and nothing after', () async {
      await pc.attachLocalTrack(mic);
      mic.enabled = false;
      final devices = FlutterWebRtcSystemDevices(macOS: true);
      calls.clear();
      await devices.useSpeaker('headset');
      expect(selected, <Object?>[('headset', true), ('default', false)]);
      expect(sent(), everyElement(''), reason: 'nobody hears a muted microphone');
      expect(senderActive, isFalse);
      mic.enabled = true;
      await settle();
      expect(senderActive, isTrue);
      expect(sent().last, 'mic-native');

      // Unmuted meanwhile
      mic.enabled = false;
      final change = devices.useSpeaker('built-in');
      mic.enabled = true;
      await change;
      await settle();
      expect(senderActive, isTrue);
      expect(sent().last, 'mic-native');
    });

    test('on a Mac a call on hold sends nothing either while a device changes', () async {
      await pc.attachLocalTrack(mic);
      await pc.attachLocalTrack(null);
      expect(senderActive, isTrue, reason: 'WebRTC records for it');
      final devices = FlutterWebRtcSystemDevices(macOS: true);
      await devices.useMicrophone('headset-mic');
      await devices.useSpeaker('headset');
      expect(selected, <Object?>[
        ('headset-mic', false),
        ('headset', true),
        ('headset-mic', false),
      ]);
      expect(sent().last, '', reason: 'on hold it has no microphone');
      await pc.attachLocalTrack(mic);
      expect(senderActive, isTrue);
      expect(sent().last, 'mic-native');
    });

    test('tries on when WebRTC refuses to switch it on', () async {
      mic.enabled = false;
      await pc.attachLocalTrack(mic);
      expect(senderActive, isFalse);
      refusedParameters = 4;
      mic.enabled = true;
      await settle();
      expect(senderActive, isFalse, reason: 'refused twice');
      // Two more tries, as late as a busy machine makes them
      for (var i = 0; i < 500 && !senderActive; i++) {
        await settle();
      }
      expect(refusedParameters, 0);
      expect(senderActive, isTrue);
    });

    test('muted again before it could be switched on, it waits for the next time', () async {
      mic.enabled = false;
      await pc.attachLocalTrack(mic);
      refusedParameters = 2;
      mic.enabled = true;
      await settle();
      mic.enabled = false;
      await Future<void>.delayed(FlutterWebRtcPeerConnection.tryAgainAfter * 1.5);
      expect(senderActive, isFalse, reason: 'muted');
      mic.enabled = true;
      await settle();
      expect(senderActive, isTrue);
    });

    test('a call that ends no longer tries', () async {
      mic.enabled = false;
      await pc.attachLocalTrack(mic);
      refusedParameters = 1000;
      mic.enabled = true;
      await settle();
      await pc.close();
      calls.clear();
      await Future<void>.delayed(FlutterWebRtcPeerConnection.tryAgainAfter * 1.5);
      expect(calls, isEmpty);
    });

    test('a key goes another way until the call sends again', () async {
      mic.enabled = false;
      await pc.attachLocalTrack(mic);
      await pc.setRemoteAnswer(buildTestSdp());
      refusedParameters = 2;
      hasAttachedSenderTrack = true;
      mic.enabled = true;
      await settle();
      expect(senderActive, isFalse);
      expect(await pc.sendDtmf('1'), isFalse);
      expect(calls.map((c) => c.method), isNot(contains('sendDtmf')));
      await Future<void>.delayed(FlutterWebRtcPeerConnection.tryAgainAfter * 2);
      expect(senderActive, isTrue);
      expect(await pc.sendDtmf('1'), isTrue);
    });

    test('never leaves an unmuted call silent when WebRTC refuses once', () async {
      refusedParameters = 1;
      mic.enabled = false;
      await pc.attachLocalTrack(mic);
      expect(senderActive, isTrue, reason: 'the call goes on as before');
      mic.enabled = true;
      await settle();
      expect(sent(), <Object?>['mic-native']);

      mic.enabled = false;
      await pc.attachLocalTrack(mic);
      expect(senderActive, isFalse);
      refusedParameters = 1;
      mic.enabled = true;
      await settle();
      expect(senderActive, isTrue);
    });
  });
}
