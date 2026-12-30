import 'dart:async';
import 'dart:math';

import 'package:call_engine/call_engine.dart';
import 'package:fake_async/fake_async.dart';
import 'package:flutter_test/flutter_test.dart';

import 'fakes.dart';

class _TestHarness {
  _TestHarness({
    required this.clock,
    String digestAlgorithm = 'MD5',
    List<IceServer> initialIceServers = const <IceServer>[],
    IceServerProvider? iceServerProvider,
    CallMergeDelegate? mergeDelegate,
    Duration endedCallRetention = const Duration(seconds: 5),
    Duration recoveryTimeout = const Duration(seconds: 30),
    int maxIceRestartAttempts = 3,
    FakeMicrophoneWatch? microphoneWatch,
    CallDevices? devices,
    void Function(SipCallSession session)? onSession,
    bool Function(String callId, {String? after})? mayComeBack,
  })  : server = FakeSipServer(digestAlgorithm: digestAlgorithm),
        media = FakeMediaEngine(),
        connectivity = FakeConnectivityMonitor(),
        audioRoute = FakeAudioRouteController(),
        noiseSuppression = FakeNoiseSuppressionController(),
        credentials = FakeCredentialProvider(clock: clock) {
    media.watch = microphoneWatch;
    media.devices = devices;
    engine = CallEngine(
      CallEngineConfig(
        socketBase: Uri.parse('wss://pbx.example.com'),
        credentialProvider: credentials,
        mediaEngine: media,
        socketConnector: server.connect,
        userAgentFactory: onSession == null
            ? null
            : (config) => _SeenClient(
                  config: config,
                  connectSocket: server.connect,
                  onSession: onSession,
                ),
        iceServers: initialIceServers,
        iceServerProvider: iceServerProvider,
        connectivityMonitor: connectivity,
        audioRouteController: audioRoute,
        noiseSuppressionController: noiseSuppression,
        mergeDelegate: mergeDelegate,
        mayComeBack: mayComeBack,
        endedCallRetention: endedCallRetention,
        recoveryTimeout: recoveryTimeout,
        maxIceRestartAttempts: maxIceRestartAttempts,
        clock: clock,
        // Seeded: the restart's retries are jittered, and a test counts them
        random: Random(2311),
      ),
    );
  }

  final DateTime Function() clock;
  final FakeSipServer server;
  final FakeMediaEngine media;
  final FakeConnectivityMonitor connectivity;
  final FakeAudioRouteController audioRoute;
  final FakeNoiseSuppressionController noiseSuppression;
  final FakeCredentialProvider credentials;
  late final CallEngine engine;

  Future<void> dispose() async {
    await engine.dispose();
    await connectivity.dispose();
    await audioRoute.dispose();
  }
}

/// Shows a test the session of each call it places.
class _SeenClient extends SipClient {
  _SeenClient({
    required super.config,
    required super.connectSocket,
    required this.onSession,
  });

  final void Function(SipCallSession session) onSession;

  @override
  Future<SipCallSession> invite(
    String target,
    String localSdpOffer, {
    void Function(SipCallSession session)? onCreated,
  }) =>
      super.invite(
        target,
        localSdpOffer,
        onCreated: (session) {
          onCreated?.call(session);
          onSession(session);
        },
      );
}

void main() {
  group('Registration, credentials, keep-alive and reconnect', () {
    test('registers with Digest auth, re-registers, renews 12h credentials and unregisters',
        () {
      fakeAsync((async) {
        final h = _TestHarness(
          clock: () => async.getClock(DateTime.utc(2026, 12, 7, 10, 0)).now(),
          digestAlgorithm: 'SHA-256',
          iceServerProvider: CallbackIceServerProvider(
            () async => <IceServer>[
              IceServer(urls: const <String>['stun:stun.example.com:3478']),
            ],
          ),
        );

        unawaited(h.engine.start());
        async.flushMicrotasks();

        expect(h.engine.state.registration, RegistrationState.registered);
        expect(h.engine.state.deviceId, 'dev-web-1');
        expect(h.engine.state.extension, '200');
        expect(h.server.registerSuccessCount, 1);
        expect(h.credentials.fetchCount, 1);

        // Keep-alive sent after 25 seconds.
        async.elapse(const Duration(seconds: 25));
        expect(h.server.keepAliveCount, 1);

        // Incoming OPTIONS receives 200 OK.
        final optFuture = h.server.sendOptions();
        async.flushMicrotasks();
        expect(h.server.optionsOkCount, 1);
        unawaited(optFuture);

        // Re-REGISTER fires before 300s expiry (at 240s = 80%).
        async.elapse(const Duration(seconds: 220));
        expect(h.server.registerSuccessCount, greaterThanOrEqualTo(2));

        // Rotate password on server + provider before 60% of 12h (7h 12m).
        h.server.password = 'secret-2';
        h.credentials.password = 'secret-2';

        final regBeforeRenewal = h.server.registerSuccessCount;
        async.elapse(const Duration(hours: 7, minutes: 15));
        expect(h.credentials.fetchCount, 2);
        expect(h.server.registerSuccessCount, greaterThan(regBeforeRenewal));
        expect(h.engine.state.registration, RegistrationState.registered);

        // Clean stop sends REGISTER Expires: 0.
        unawaited(h.engine.stop());
        async.flushMicrotasks();
        expect(h.server.unregisterCount, 1);
        expect(h.engine.state.registration, RegistrationState.off);
        expect(h.server.sipwsViolations, isEmpty);

        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test('refetches credentials on 401 refusal and fails if password unchanged', () {
      fakeAsync((async) {
        final h = _TestHarness(
          clock: () => async.getClock(DateTime.utc(2026, 12, 7, 10, 0)).now(),
        );
        // Server expects a different password than initial credentials.
        h.server.password = 'rotated-secret';

        // First refusal triggers refetch: supply the new password -> recovers.
        h.credentials.password = 'stale-secret';
        unawaited(h.engine.start());
        async.flushMicrotasks();
        // Wait: refetch happened automatically with the same password, so it failed.
        expect(h.engine.state.registration, RegistrationState.failed);
        expect(h.engine.state.error, CallEngineErrorCode.registrationRefused);
        expect(h.credentials.fetchCount, 2);

        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test('recovers from 401 refusal when credential provider returns rotated password',
        () {
      fakeAsync((async) {
        final h = _TestHarness(
          clock: () => async.getClock(DateTime.utc(2026, 12, 7, 10, 0)).now(),
        );
        h.server.password = 'new-secret';
        var calls = 0;
        final rotating = CallbackCredentialProvider(() async {
          calls++;
          return SipCredentials(
            deviceId: 'dev-web-1',
            username: 'dev-web-1',
            password: calls == 1 ? 'old-secret' : 'new-secret',
            domain: 'pbx.example.com',
            extension: '200',
            displayName: 'Clara Fernhill',
            expiresAt: DateTime.utc(2026, 12, 7, 22, 0),
          );
        });
        final engine = CallEngine(
          CallEngineConfig(
            socketBase: Uri.parse('wss://pbx.example.com'),
            credentialProvider: rotating,
            mediaEngine: h.media,
            socketConnector: h.server.connect,
            clock: h.clock,
          ),
        );

        unawaited(engine.start());
        async.flushMicrotasks();
        expect(calls, 2);
        expect(engine.state.registration, RegistrationState.registered);
        expect(h.server.sipwsViolations, isEmpty);

        unawaited(engine.dispose());
        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test('stops permanently on fatal WebSocket close codes', () {
      const cases = <int, CallEngineErrorCode>{
        4000: CallEngineErrorCode.replaced,
        4401: CallEngineErrorCode.signedOut,
        4403: CallEngineErrorCode.deviceDisabled,
        4404: CallEngineErrorCode.deviceRemoved,
        1008: CallEngineErrorCode.server,
        1009: CallEngineErrorCode.server,
      };
      for (final entry in cases.entries) {
        fakeAsync((async) {
          final h = _TestHarness(
            clock: () => async.getClock(DateTime.utc(2026, 12, 7, 10, 0)).now(),
          );
          unawaited(h.engine.start());
          async.flushMicrotasks();
          expect(h.engine.state.registration, RegistrationState.registered);

          final connectsBefore = h.server.connectCount;
          h.server.activeSocket!.closeFromServer(entry.key, 'fatal');
          async.elapse(const Duration(seconds: 60));

          expect(h.engine.state.registration, RegistrationState.failed);
          expect(h.engine.state.error, entry.value);
          expect(h.server.connectCount, connectsBefore);

          unawaited(h.dispose());
          async.flushMicrotasks();
        });
      }
    });

    // #2840: whoever takes the device or the session away does not end the
    // person's side of an emergency call
    test('an emergency call goes on over a fatal close; the engine starts again after it', () {
      for (final code in <int>[4401, 4403, 4404]) {
        fakeAsync((async) {
          final h = _TestHarness(
            clock: () => async.getClock(DateTime.utc(2026, 12, 7, 10, 0)).now(),
          );
          unawaited(h.engine.start());
          async.flushMicrotasks();
          h.server.outgoingInviteStatus = 200;
          h.server.outgoingInviteReason = 'OK';
          late String ordinary;
          unawaited(h.engine.dial('202').then((v) => ordinary = v));
          async.flushMicrotasks();
          late String emergency;
          unawaited(h.engine
              .dial('112', microphoneOptional: true)
              .then((v) => emergency = v));
          async.flushMicrotasks();

          final connectsBefore = h.server.connectCount;
          h.server.activeSocket!.closeFromServer(code, 'fatal');
          async.elapse(const Duration(seconds: 60));
          expect(h.engine.state.registration, RegistrationState.failed);
          expect(h.engine.state.callById(emergency)!.isLive, isTrue);
          expect(h.engine.state.callById(ordinary)?.isLive ?? false, isFalse);

          // Starting again waits for the call's end
          unawaited(h.engine.start());
          async.elapse(const Duration(seconds: 5));
          expect(h.engine.state.callById(emergency)!.isLive, isTrue);
          expect(h.server.connectCount, connectsBefore);
          unawaited(h.engine.hangup(emergency));
          async.elapse(const Duration(seconds: 5));
          expect(h.engine.state.registration, RegistrationState.registered);

          unawaited(h.dispose());
          async.flushMicrotasks();
        });
      }
    });

    // The credentials are asked for again while the call is up: the server
    // has another device for the person by then, or none
    test('an emergency call goes on over credentials of another device or none', () {
      for (final other in <bool>[true, false]) {
        fakeAsync((async) {
          final h = _TestHarness(
            clock: () => async.getClock(DateTime.utc(2026, 12, 7, 10, 0)).now(),
          );
          unawaited(h.engine.start());
          async.flushMicrotasks();
          h.server.outgoingInviteStatus = 200;
          h.server.outgoingInviteReason = 'OK';
          late String emergency;
          unawaited(h.engine
              .dial('112', microphoneOptional: true)
              .then((v) => emergency = v));
          async.flushMicrotasks();
          if (other) {
            h.credentials
              ..deviceId = 'dev-web-2'
              ..username = 'dev-web-2'
              ..password = 'secret-2';
          } else {
            h.credentials.nextError = const CallEngineException(
              CallEngineErrorCode.deviceRemoved,
              'no device',
            );
          }
          async.elapse(const Duration(hours: 7, minutes: 15));
          expect(h.credentials.fetchCount, 2);
          expect(h.engine.state.callById(emergency)!.isLive, isTrue);

          unawaited(h.dispose());
          async.flushMicrotasks();
        });
      }
    });

    test('reconnects with exponential backoff and refetches credentials after 2 failures',
        () {
      fakeAsync((async) {
        final h = _TestHarness(
          clock: () => async.getClock(DateTime.utc(2026, 12, 7, 10, 0)).now(),
        );
        unawaited(h.engine.start());
        async.flushMicrotasks();
        expect(h.server.connectCount, 1);

        // Next 2 reconnect attempts fail, 3rd succeeds.
        h.server.failNextConnects = 2;
        h.server.activeSocket!.closeFromServer(1006, 'dropped');
        async.flushMicrotasks();
        expect(h.engine.state.registration, RegistrationState.reconnecting);

        // 1st retry after 1s -> fails (failure count = 2 -> triggers credential refetch).
        async.elapse(const Duration(seconds: 1));
        expect(h.server.connectCount, 2);
        expect(h.credentials.fetchCount, 2);

        // 2nd retry after 2s -> fails.
        async.elapse(const Duration(seconds: 2));
        expect(h.server.connectCount, 3);

        // 3rd retry after 4s -> succeeds and re-registers.
        async.elapse(const Duration(seconds: 4));
        expect(h.server.connectCount, 4);
        expect(h.engine.state.registration, RegistrationState.registered);
        expect(h.server.sipwsViolations, isEmpty);

        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test('refreshes expired 12h credential on HTTP 401 socket upgrade and allows start() after fatal failure',
        () {
      fakeAsync((async) {
        final h = _TestHarness(
          clock: () => async.getClock(DateTime.utc(2026, 12, 7, 10, 0)).now(),
        );
        unawaited(h.engine.start());
        async.flushMicrotasks();
        expect(h.engine.state.registration, RegistrationState.registered);

        // Simulate waking from background after 12h SIP credential expired:
        // /ws/sip returns HTTP 401 on upgrade while session is still valid.
        h.server.password = 'renewed-secret';
        h.credentials.password = 'renewed-secret';
        h.server.nextConnectError = const SipSocketConnectException(
          'was not upgraded to websocket, HTTP status code: 401',
          httpStatus: 401,
        );
        h.server.activeSocket!.closeFromServer(1006, 'asleep');
        async.flushMicrotasks();

        // Credential refresh runs immediately and reconnects with renewed-secret.
        async.elapse(const Duration(seconds: 2));
        expect(h.engine.state.registration, RegistrationState.registered);
        expect(h.credentials.fetchCount, 2);

        // Now session truly signs out: /ws/sip HTTP 401 + credential provider signedOut -> failed.
        h.credentials.nextError = const CallEngineException(
          CallEngineErrorCode.signedOut,
          'Session expired',
          401,
        );
        h.server.nextConnectError = const SipSocketConnectException(
          'was not upgraded to websocket, HTTP status code: 401',
          httpStatus: 401,
        );
        h.server.activeSocket!.closeFromServer(1006, 'signed out');
        async.flushMicrotasks();
        async.elapse(const Duration(seconds: 2));

        expect(h.engine.state.registration, RegistrationState.failed);
        expect(h.engine.state.error, CallEngineErrorCode.signedOut);

        // Calling start() again after signing back in must recover cleanly.
        unawaited(h.engine.start());
        async.flushMicrotasks();
        expect(h.engine.state.registration, RegistrationState.registered);
        expect(h.engine.state.error, isNull);

        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });
  });

  group('Outgoing, early media and incoming calls + audio gating', () {
    test('outgoing call goes dialing -> ringingOut -> answered and delays audio start',
        () {
      fakeAsync((async) {
        final h = _TestHarness(
          clock: () => async.getClock(DateTime.utc(2026, 12, 7, 10, 0)).now(),
          initialIceServers: <IceServer>[
            IceServer(
              urls: const <String>['turn:turn.example.com:3478'],
              username: 'u',
              credential: 'p',
            ),
          ],
        );
        h.server.autoAnswerOutgoing = false;

        unawaited(h.engine.start());
        async.flushMicrotasks();

        late String callId;
        unawaited(h.engine.dial('+49 30 23125 201').then((id) => callId = id));
        async.flushMicrotasks();

        expect(h.engine.state.callById(callId)?.state, CallState.dialing);
        // Audio and microphone must NOT start while dialling.
        expect(h.audioRoute.activatedCount, 0);
        expect(h.media.openedTracks, isEmpty);
        expect(h.media.createdPeers.single.iceServers, hasLength(1));

        // 180 Ringing activates call audio for ringback but still does not open mic.
        h.server.respondToOutgoingInvite(
          callId,
          statusCode: 180,
          reasonPhrase: 'Ringing',
        );
        async.flushMicrotasks();
        expect(h.engine.state.callById(callId)?.state, CallState.ringingOut);
        expect(h.audioRoute.activatedCount, 1);
        expect(h.media.openedTracks, isEmpty);

        // 200 OK opens mic, applies PAI, attaches track and transitions to answered.
        h.server.respondToOutgoingInvite(
          callId,
          statusCode: 200,
          reasonPhrase: 'OK',
          sdp: buildTestSdp(),
          paiHeader: '"Jonas Weber" <sip:201@pbx.example.com>',
        );
        async.flushMicrotasks();

        final answered = h.engine.state.callById(callId)!;
        expect(answered.state, CallState.answered);
        expect(answered.remote.displayName, 'Jonas Weber');
        expect(answered.remote.number, '201');
        expect(h.media.openedTracks, hasLength(1));
        expect(h.media.createdPeers.single.attachedTrack, isNotNull);

        // Hangup sends BYE, closes peer, disposes mic and deactivates audio.
        unawaited(h.engine.hangup(callId));
        async.flushMicrotasks();
        expect(h.server.byeCount, 1);
        expect(h.engine.state.callById(callId)?.state, CallState.ended);
        expect(
          h.engine.state.callById(callId)?.endReason,
          CallEndReason.localHangup,
        );
        expect(h.media.createdPeers.single.closed, isTrue);
        expect(h.media.openedTracks.single.disposed, isTrue);
        expect(h.audioRoute.deactivatedCount, 1);
        expect(h.server.sipwsViolations, isEmpty);

        // Ended snapshot is pruned after retention period.
        async.elapse(const Duration(seconds: 5));
        expect(h.engine.state.calls, isEmpty);

        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test('handles 183 early media SDP and 407 Proxy-Authenticate on INVITE', () {
      fakeAsync((async) {
        final h = _TestHarness(
          clock: () => async.getClock(DateTime.utc(2026, 12, 7, 10, 0)).now(),
        );
        h.server.autoAnswerOutgoing = false;
        h.server.challengeInviteWith407 = true;

        unawaited(h.engine.start());
        async.flushMicrotasks();

        late String callId;
        unawaited(h.engine.dial('201').then((id) => callId = id));
        async.flushMicrotasks();

        h.server.respondToOutgoingInvite(
          callId,
          statusCode: 183,
          reasonPhrase: 'Session Progress',
          sdp: buildTestSdp(),
        );
        async.flushMicrotasks();

        expect(h.engine.state.callById(callId)?.state, CallState.earlyMedia);
        expect(h.media.createdPeers.single.remoteAnswers, hasLength(1));
        expect(
          h.media.createdPeers.single.remoteAnswerTypes,
          <String>['pranswer'],
        );
        expect(
          h.media.createdPeers.single.signalingState,
          'have-remote-pranswer',
        );
        expect(h.media.createdPeers.single.remoteAudioEnabled, isTrue);
        expect(h.audioRoute.activatedCount, 1);
        expect(h.media.openedTracks, isEmpty);

        h.server.respondToOutgoingInvite(
          callId,
          statusCode: 200,
          reasonPhrase: 'OK',
          sdp: buildTestSdp(),
        );
        async.flushMicrotasks();
        expect(h.engine.state.callById(callId)?.state, CallState.answered);
        expect(
          h.media.createdPeers.single.remoteAnswerTypes,
          <String>['pranswer', 'answer'],
        );
        expect(h.media.createdPeers.single.signalingState, 'stable');
        expect(h.server.sipwsViolations, isEmpty);

        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test('an incoming call carries the server call id of X-NeoPBX-Call (#761)',
        () {
      fakeAsync((async) {
        final h = _TestHarness(
          clock: () => async.getClock(DateTime.utc(2026, 12, 7, 10, 0)).now(),
        );
        unawaited(h.engine.start());
        async.flushMicrotasks();

        final named = h.server.sendIncomingInvite(
          callId: 'in-call-1',
          extraHeaders: const [SipHeader('X-NeoPBX-Call', 'c-4711')],
        );
        final taken = h.server.sendIncomingInvite(
          callId: 'in-call-2',
          extraHeaders: const [SipHeader('X-NeoPBX-Take', 'c-4712')],
        );
        final plain = h.server.sendIncomingInvite(callId: 'in-call-3');
        async.flushMicrotasks();

        expect(h.engine.state.callById(named)!.serverCallId, 'c-4711');
        expect(h.engine.state.callById(taken)!.serverCallId, 'c-4712');
        expect(h.engine.state.callById(taken)!.takeCallId, 'c-4712');
        expect(h.engine.state.callById(plain)!.serverCallId, isNull);
        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test('incoming call stays silent while ringingIn and sends sendrecv answer on answer()',
        () {
      fakeAsync((async) {
        final h = _TestHarness(
          clock: () => async.getClock(DateTime.utc(2026, 12, 7, 10, 0)).now(),
        );
        unawaited(h.engine.start());
        async.flushMicrotasks();

        final callId = h.server.sendIncomingInvite(
          fromNumber: '201',
          fromName: 'Jonas Weber',
        );
        async.flushMicrotasks();

        final ringing = h.engine.state.callById(callId)!;
        expect(ringing.state, CallState.ringingIn);
        expect(ringing.direction, CallDirection.incoming);
        expect(ringing.remote.displayName, 'Jonas Weber');
        // No peer connection, no microphone, no audio session while ringing in.
        expect(h.media.createdPeers, isEmpty);
        expect(h.media.openedTracks, isEmpty);
        expect(h.audioRoute.activatedCount, 0);

        unawaited(h.engine.answer(callId));
        async.flushMicrotasks();
        expect(h.engine.state.callById(callId)?.state, CallState.connecting);
        expect(
          h.media.createdPeers.single.answerDirections,
          <SdpDirection?>[SdpDirection.sendrecv],
        );

        h.server.sendAckForIncoming(callId);
        async.flushMicrotasks();
        expect(h.engine.state.callById(callId)?.state, CallState.answered);

        // Server sends UPDATE with P-Asserted-Identity -> updates remote party.
        final updFuture = h.server.sendRemoteUpdate(
          callId,
          paiNumber: '203',
          paiName: 'Lukas Meyer',
        );
        async.flushMicrotasks();
        expect(h.engine.state.callById(callId)?.remote.number, '203');
        expect(h.engine.state.callById(callId)?.remote.displayName, 'Lukas Meyer');
        unawaited(updFuture);

        expect(h.server.sipwsViolations, isEmpty);
        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test('incoming CANCEL while answer() awaits ICE gathering does not resurrect call or leak audio',
        () {
      fakeAsync((async) {
        final h = _TestHarness(
          clock: () => async.getClock(DateTime.utc(2026, 12, 7, 10, 0)).now(),
        );
        unawaited(h.engine.start());
        async.flushMicrotasks();

        final gate = Completer<void>();
        h.media.nextPeerAnswerGate = gate;

        final callId = h.server.sendIncomingInvite(callId: 'in-race-cancel');
        async.flushMicrotasks();

        Object? answerError;
        var answered = false;
        unawaited(
          h.engine.answer(callId).then(
                (_) => answered = true,
                onError: (Object e) => answerError = e,
              ),
        );
        async.flushMicrotasks();
        expect(h.media.createdPeers, hasLength(1));

        // Another device answers first while createAnswer() is gathering ICE.
        h.server.sendCancelForIncoming(
          callId,
          reasonHeader: 'SIP;cause=200;text="Call completed elsewhere"',
        );
        async.flushMicrotasks();
        expect(h.engine.state.callById(callId)?.state, CallState.ended);
        expect(
          h.engine.state.callById(callId)?.endReason,
          CallEndReason.answeredElsewhere,
        );

        // Complete createAnswer() after CANCEL: call must stay ended and release mic/audio.
        gate.complete();
        async.flushMicrotasks();

        expect(h.engine.state.callById(callId)?.state, CallState.ended);
        expect(
          h.engine.state.callById(callId)?.endReason,
          CallEndReason.answeredElsewhere,
        );
        expect(h.engine.state.activeCallId, isNull);
        expect(h.media.createdPeers.single.closed, isTrue);
        expect(h.media.openedTracks.single.disposed, isTrue);
        expect(h.audioRoute.deactivatedCount, 1);
        // The answer of a call that is gone ends quietly (#1061).
        expect(answerError, isNull);
        expect(answered, isTrue);

        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });
  });

  group('One SIP socket at a time (#1061)', () {
    test('a reconnect while the first socket is opening opens no second one',
        () {
      fakeAsync((async) {
        final h = _TestHarness(
          clock: () => async.getClock(DateTime.utc(2026, 12, 10, 20, 45)).now(),
        );
        h.server.holdConnects = true;
        // A wake starts the engine, then the app comes to the front and
        // asks for a reconnect while the handshake is still in flight.
        unawaited(h.engine.start());
        async.flushMicrotasks();
        expect(h.engine.state.registration, RegistrationState.connecting);
        expect(h.server.heldConnectCount, 1);

        unawaited(h.engine.reconnectNow());
        async.flushMicrotasks();
        expect(h.server.connectCount, 1);

        h.server.releaseConnect(0);
        async.flushMicrotasks();
        expect(h.engine.state.registration, RegistrationState.registered);
        expect(h.server.maxOpenSockets, 1);
        expect(h.server.sockets.where((s) => s.isOpen), hasLength(1));

        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test('a network change while the first socket is opening waits for it',
        () {
      fakeAsync((async) {
        final h = _TestHarness(
          clock: () => async.getClock(DateTime.utc(2026, 12, 10, 20, 45)).now(),
        );
        h.server.holdConnects = true;
        unawaited(h.engine.start());
        async.flushMicrotasks();
        expect(h.server.heldConnectCount, 1);

        // The network drops and comes back before the handshake ends: the
        // socket being opened may be on the old network, so a new one
        // follows, but only after the first has opened and closed.
        h.connectivity.setStatus(const NetworkStatus.offline());
        async.flushMicrotasks();
        h.connectivity.setStatus(const NetworkStatus.online(NetworkType.wifi));
        async.flushMicrotasks();
        expect(h.server.connectCount, 1);

        h.server.releaseConnect(0);
        async.flushMicrotasks();
        expect(h.server.connectCount, 2);
        expect(h.server.sockets.single.isOpen, isFalse);

        h.server.releaseConnect(1);
        async.flushMicrotasks();
        expect(h.engine.state.registration, RegistrationState.registered);
        expect(h.server.maxOpenSockets, 1);
        expect(h.server.sockets.where((s) => s.isOpen), hasLength(1));

        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test('says once that the server has an outgoing call (#3219)', () {
      fakeAsync((async) {
        final h = _TestHarness(clock: () => DateTime.utc(2026, 12, 29));
        unawaited(h.engine.start());
        async.flushMicrotasks();
        final answers = <String>[];
        final sub = h.engine.deliveries
            .where((d) => d.what == SipDelivery.inviteAnswered)
            .listen((d) => answers.add(d.callId));

        h.server.dropOutgoingInvites = true;
        unawaited(h.engine.dial('112', microphoneOptional: true));
        async.elapse(const Duration(seconds: 5));
        expect(answers, isEmpty);
        h.server
          ..dropOutgoingInvites = false
          ..sendEarlyMedia183 = true;
        unawaited(h.engine.dial('112', microphoneOptional: true));
        async.elapse(const Duration(seconds: 5));
        expect(answers, [h.engine.state.calls.last.id]);

        unawaited(sub.cancel());
        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test(
        'a server restart (4012, the keeper holds it) keeps the phone ready and registers again '
        'within seconds, without a backoff (#2311)', () {
      fakeAsync((async) {
        final h = _TestHarness(
          clock: () => async.getClock(DateTime.utc(2026, 12, 17, 13)).now(),
        );
        unawaited(h.engine.start());
        async.flushMicrotasks();
        expect(h.engine.state.registration, RegistrationState.registered);
        final seen = <RegistrationState>[];
        final steps = <SipStep>[];
        final sub = h.engine.states.listen((s) => seen.add(s.registration));
        final stepSub = h.engine.sipSteps.listen((s) => steps.add(s.step));

        // The server stops for an update and is back after about two seconds
        h.server.failNextConnects = 3;
        h.server.activeSocket!.closeFromServer(sipCloseRestartHeld, 'the server restarts');
        async.flushMicrotasks();
        async.elapse(const Duration(milliseconds: 1600));
        expect(h.engine.state.registration, RegistrationState.registered);
        expect(h.server.connectCount, 4);
        async.elapse(const Duration(milliseconds: 500));
        expect(h.server.connectCount, 5);
        expect(h.engine.state.registration, RegistrationState.registered);
        expect(h.server.registerSuccessCount, 2);
        expect(seen, everyElement(RegistrationState.registered),
            reason: 'the phone showed as not ready during the restart');
        expect(steps, contains(SipStep.serverRestart));

        unawaited(sub.cancel());
        unawaited(stepSub.cancel());
        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test(
        'a move to a newer keeper (4013) opens the new socket at once, keeps '
        'the phone ready and registers on it, with nothing said (#2319)', () {
      fakeAsync((async) {
        final h = _TestHarness(
          clock: () => async.getClock(DateTime.utc(2026, 12, 17, 13)).now(),
        );
        unawaited(h.engine.start());
        async.flushMicrotasks();
        expect(h.engine.state.registration, RegistrationState.registered);
        final seen = <RegistrationState>[];
        final sub = h.engine.states.listen((s) => seen.add(s.registration));
        final connects = h.server.connectCount;

        h.server.activeSocket!.closeFromServer(sipCloseMoved, 'moved');
        async.flushMicrotasks();
        async.elapse(const Duration(milliseconds: 1));
        expect(h.server.connectCount, connects + 1, reason: 'the new socket opens at once');
        expect(h.engine.state.registration, RegistrationState.registered);
        expect(h.server.registerSuccessCount, 2, reason: 'REGISTER on the new socket');
        expect(seen, everyElement(RegistrationState.registered),
            reason: 'the phone showed as not ready during the move');
        expect(h.engine.state.error, isNull);

        unawaited(sub.cancel());
        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test(
        'a move to a newer keeper (4013) whose first socket fails goes on '
        'as a restart: every half second, the phone ready', () {
      fakeAsync((async) {
        final h = _TestHarness(
          clock: () => async.getClock(DateTime.utc(2026, 12, 17, 13)).now(),
        );
        unawaited(h.engine.start());
        async.flushMicrotasks();
        final connects = h.server.connectCount;
        h.server.failNextConnects = 2;
        h.server.activeSocket!.closeFromServer(sipCloseMoved, 'moved');
        async.flushMicrotasks();
        async.elapse(const Duration(milliseconds: 1));
        expect(h.server.connectCount, connects + 1);
        async.elapse(const Duration(milliseconds: 1300));
        expect(h.server.connectCount, connects + 3);
        expect(h.engine.state.registration, RegistrationState.registered);
        expect(h.server.registerSuccessCount, 2);

        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test(
        'a server that does not come back within 30 seconds shows the phone '
        'as reconnecting', () {
      fakeAsync((async) {
        final h = _TestHarness(
          clock: () => async.getClock(DateTime.utc(2026, 12, 17, 13)).now(),
        );
        unawaited(h.engine.start());
        async.flushMicrotasks();
        h.server.failNextConnects = 1000;
        h.server.activeSocket!.closeFromServer(sipCloseRestartHeld, 'the server restarts');
        async.flushMicrotasks();
        async.elapse(const Duration(seconds: 29));
        expect(h.engine.state.registration, RegistrationState.registered);
        async.elapse(const Duration(seconds: 2));
        expect(h.engine.state.registration, RegistrationState.reconnecting);
        expect(h.engine.state.error, CallEngineErrorCode.network);

        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test(
        'the retries in a server restart come about every half second, 0.75 '
        'to 1.25 of it apart (#2311 review N2)', () {
      fakeAsync((async) {
        final h = _TestHarness(
          clock: () => async.getClock(DateTime.utc(2026, 12, 17, 13)).now(),
        );
        unawaited(h.engine.start());
        async.flushMicrotasks();
        h.server.failNextConnects = 8;
        h.server.activeSocket!.closeFromServer(sipCloseRestartHeld, 'the server restarts');
        async.flushMicrotasks();
        final at = <int>[0];
        var seen = h.server.connectCount;
        for (var ms = 0; ms < 6000 && at.length < 9; ms += 5) {
          async.elapse(const Duration(milliseconds: 5));
          if (h.server.connectCount != seen) {
            seen = h.server.connectCount;
            at.add(ms + 5);
          }
        }
        expect(at.length, 9);
        for (var i = 1; i < at.length; i++) {
          final gap = at[i] - at[i - 1];
          expect(gap, inInclusiveRange(375, 630), reason: 'retry $i came $gap ms after the one before');
        }

        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test(
        'a socket that stalls after a restart ends the window: the phone no '
        'longer shows as ready (#2311 review 93)', () {
      fakeAsync((async) {
        final h = _TestHarness(
          clock: () => async.getClock(DateTime.utc(2026, 12, 17, 13)).now(),
        );
        unawaited(h.engine.start());
        async.flushMicrotasks();
        h.server.silentNextSockets = 2;
        h.server.activeSocket!.closeFromServer(sipCloseRestartHeld, 'the server restarts');
        async.flushMicrotasks();
        async.elapse(const Duration(seconds: 5));
        expect(h.engine.state.registration, RegistrationState.registered);
        async.elapse(const Duration(seconds: 3));
        expect(h.engine.state.registration, isNot(RegistrationState.registered),
            reason: 'the window outlived the stall');

        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test(
        'a plain going away (1001, no keeper) is a lost connection: the phone '
        'shows reconnecting and a live call recovers (#2311 review B4)', () {
      fakeAsync((async) {
        final h = _TestHarness(
          clock: () => async.getClock(DateTime.utc(2026, 12, 17, 13)).now(),
        );
        unawaited(h.engine.start());
        async.flushMicrotasks();
        late String callId;
        unawaited(h.engine.dial('201').then((id) => callId = id));
        async.flushMicrotasks();
        async.elapse(const Duration(seconds: 4));
        expect(h.engine.state.callById(callId)?.state, CallState.answered);
        h.server.failNextConnects = 1000;
        h.server.activeSocket!.closeFromServer(1001, 'the server stops');
        async.flushMicrotasks();
        expect(h.engine.state.registration, RegistrationState.reconnecting);
        expect(h.engine.state.callById(callId)?.state, CallState.reconnecting);
        expect(h.engine.canPlaceCalls, isFalse);

        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test(
        'a final close in a restart ends it at once with its own state: '
        'replaced (4000) is not left as reconnecting (#2311 review B2)', () {
      fakeAsync((async) {
        final h = _TestHarness(
          clock: () => async.getClock(DateTime.utc(2026, 12, 17, 13)).now(),
        );
        unawaited(h.engine.start());
        async.flushMicrotasks();
        // The server is back, but its first answer does not come
        h.server.silentNextSockets = 1;
        h.server.activeSocket!.closeFromServer(sipCloseRestartHeld, 'the server restarts');
        async.flushMicrotasks();
        async.elapse(const Duration(seconds: 1));
        expect(h.engine.state.registration, RegistrationState.registered);
        // Another app of the device takes over
        h.server.activeSocket!.closeFromServer(4000, 'replaced');
        async.flushMicrotasks();
        expect(h.engine.state.registration, RegistrationState.failed);
        expect(h.engine.state.error, CallEngineErrorCode.replaced);
        async.elapse(const Duration(seconds: 40));
        expect(h.engine.state.registration, RegistrationState.failed);

        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test(
        'a sign-in refused at the handshake in a restart ends it and asks '
        'for credentials again (#2311 review B2)', () {
      fakeAsync((async) {
        final h = _TestHarness(
          clock: () => async.getClock(DateTime.utc(2026, 12, 17, 13)).now(),
        );
        unawaited(h.engine.start());
        async.flushMicrotasks();
        final fetched = h.credentials.fetchCount;
        h.server.nextConnectError = const SipSocketConnectException(
          'not upgraded',
          httpStatus: 401,
        );
        h.server.failNextConnects = 0;
        h.server.activeSocket!.closeFromServer(sipCloseRestartHeld, 'the server restarts');
        async.flushMicrotasks();
        async.elapse(const Duration(milliseconds: 700));
        expect(h.engine.state.registration, isNot(RegistrationState.registered),
            reason: 'a refused device showed as ready');
        expect(h.credentials.fetchCount, greaterThan(fetched));

        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test(
        'a call placed in a restart waits for the socket and goes out once it '
        'is back (#2311 review B1)', () {
      fakeAsync((async) {
        final h = _TestHarness(
          clock: () => async.getClock(DateTime.utc(2026, 12, 17, 13)).now(),
        );
        unawaited(h.engine.start());
        async.flushMicrotasks();
        h.server.failNextConnects = 2;
        h.server.activeSocket!.closeFromServer(sipCloseRestartHeld, 'the server restarts');
        async.flushMicrotasks();
        expect(h.engine.canPlaceCalls, isFalse);
        String? callId;
        Object? failed;
        unawaited(h.engine.dial('201').then((id) => callId = id, onError: (Object e) => failed = e));
        async.elapse(const Duration(seconds: 4));
        expect(failed, isNull);
        expect(h.engine.canPlaceCalls, isTrue);
        expect(h.engine.state.callById(callId!)?.state, CallState.answered);

        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test(
        'a call placed in a restart that does not come back in 5 seconds '
        'ends as not placed, never as an exception (#2311 review B1)', () {
      fakeAsync((async) {
        final h = _TestHarness(
          clock: () => async.getClock(DateTime.utc(2026, 12, 17, 13)).now(),
        );
        unawaited(h.engine.start());
        async.flushMicrotasks();
        h.server.failNextConnects = 1000;
        h.server.activeSocket!.closeFromServer(sipCloseRestartHeld, 'the server restarts');
        async.flushMicrotasks();
        String? callId;
        Object? failed;
        unawaited(h.engine.dial('201').then((id) => callId = id, onError: (Object e) => failed = e));
        async.elapse(const Duration(seconds: 3));
        expect(failed, isNull);
        expect(h.engine.state.callById(callId!)?.state, CallState.dialing,
            reason: 'the call shows as calling while it waits');
        async.elapse(const Duration(seconds: 6));
        expect(failed, isNull, reason: 'an exception escaped: $failed');
        final snap = h.engine.state.callById(callId!);
        expect(snap == null || snap.isEnded, isTrue, reason: 'the call still waits: $snap');
        expect(h.server.receivedMessages.where((m) => m is SipRequest && m.method == 'INVITE'), isEmpty);

        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test(
        'the 6 second rule waits while a call is up, so a call that came '
        'through a restart is not cut (#2311 review B3)', () {
      fakeAsync((async) {
        final h = _TestHarness(
          clock: () => async.getClock(DateTime.utc(2026, 12, 17, 13)).now(),
        );
        unawaited(h.engine.start());
        async.flushMicrotasks();
        late String callId;
        unawaited(h.engine.dial('201').then((id) => callId = id));
        async.flushMicrotasks();
        async.elapse(const Duration(seconds: 4));
        expect(h.engine.state.callById(callId)?.state, CallState.answered);
        h.server.silentNextSockets = 1;
        h.server.activeSocket!.closeFromServer(sipCloseRestartHeld, 'the server restarts');
        async.flushMicrotasks();
        async.elapse(const Duration(seconds: 1));
        final connects = h.server.connectCount;
        async.elapse(const Duration(seconds: 10));
        expect(h.server.connectCount, connects, reason: 'the socket with the call on it was given up');
        expect(h.engine.state.callById(callId)?.state, CallState.answered);

        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test(
        'a socket that opens but never answers the REGISTER gives way to a '
        'fresh one after 6 seconds, not 19 (#2311)', () {
      fakeAsync((async) {
        final h = _TestHarness(
          clock: () => async.getClock(DateTime.utc(2026, 12, 17, 13)).now(),
        );
        final steps = <({SipStep step, int ms, int? status})>[];
        final stepSub = h.engine.sipSteps.listen(steps.add);
        h.server.silentNextSockets = 1;
        unawaited(h.engine.start());
        async.flushMicrotasks();
        expect(h.server.connectCount, 1);
        async.elapse(const Duration(milliseconds: 5900));
        expect(h.server.connectCount, 1);
        expect(h.engine.state.registration, isNot(RegistrationState.registered));
        async.elapse(const Duration(milliseconds: 200));
        expect(h.server.connectCount, 2);
        async.flushMicrotasks();
        expect(h.engine.state.registration, RegistrationState.registered);
        expect(
          steps.map((s) => s.step),
          containsAllInOrder(<SipStep>[
            SipStep.socketOpen,
            SipStep.registerSent,
            SipStep.registerStalled,
            SipStep.socketOpen,
            SipStep.registerSent,
            SipStep.registerAnswer,
          ]),
        );
        expect(steps.last.status, 401, reason: 'the first answer is the challenge');
        // Given up as coming back, so the keeper keeps its connection for the
        // new socket (review B3)
        expect(h.server.sockets.first.clientCloseCode, sipCloseComingBack);

        unawaited(stepSub.cancel());
        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test('a reconnect waits at most 3 seconds for a stuck handshake', () {
      fakeAsync((async) {
        final h = _TestHarness(
          clock: () => async.getClock(DateTime.utc(2026, 12, 10, 20, 45)).now(),
        );
        h.server.holdConnects = true;
        unawaited(h.engine.start());
        async.flushMicrotasks();
        expect(h.server.heldConnectCount, 1);

        // The network goes away and comes back while the handshake is in
        // flight, and that handshake never ends: a wake must not wait for
        // its 15 second connect timeout.
        h.connectivity.setStatus(const NetworkStatus.offline());
        async.flushMicrotasks();
        h.connectivity.setStatus(const NetworkStatus.online(NetworkType.wifi));
        async.flushMicrotasks();
        async.elapse(const Duration(milliseconds: 2900));
        expect(h.server.connectCount, 1);

        async.elapse(const Duration(milliseconds: 100));
        expect(h.server.connectCount, 2);
        h.server.releaseConnect(1);
        async.flushMicrotasks();
        expect(h.engine.state.registration, RegistrationState.registered);
        expect(h.server.sockets.where((s) => s.isOpen), hasLength(1));

        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test(
        'a switch from Wi-Fi to mobile data during the first handshake '
        'opens a socket on the new network', () {
      fakeAsync((async) {
        final h = _TestHarness(
          clock: () => async.getClock(DateTime.utc(2026, 12, 10, 20, 45)).now(),
        );
        h.server.holdConnects = true;
        unawaited(h.engine.start());
        async.flushMicrotasks();
        expect(h.server.heldConnectCount, 1);

        h.connectivity.setStatus(const NetworkStatus.online(NetworkType.mobile));
        async.flushMicrotasks();
        async.elapse(const Duration(seconds: 3));
        expect(h.server.connectCount, 2);

        h.server.releaseConnect(1);
        async.flushMicrotasks();
        expect(h.engine.state.registration, RegistrationState.registered);
        expect(h.server.sockets.where((s) => s.isOpen), hasLength(1));

        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test(
        'a wake or the app coming to the front during a hung first handshake '
        'opens a new socket after 3 seconds (#1294)', () {
      fakeAsync((async) {
        final h = _TestHarness(
          clock: () => async.getClock(DateTime.utc(2026, 12, 10, 20, 45)).now(),
        );
        h.server.holdConnects = true;
        unawaited(h.engine.start());
        async.flushMicrotasks();
        expect(h.engine.state.registration, RegistrationState.connecting);

        // No network change is reported: the access point's uplink is gone
        unawaited(h.engine.reconnectNow());
        async.elapse(const Duration(milliseconds: 2900));
        expect(h.server.connectCount, 1);
        async.elapse(const Duration(milliseconds: 100));
        expect(h.server.connectCount, 2);

        h.server.releaseConnect(1);
        async.flushMicrotasks();
        expect(h.engine.state.registration, RegistrationState.registered);
        expect(h.server.sockets.where((s) => s.isOpen), hasLength(1));

        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test('a first handshake that opens in time is kept after a wake', () {
      fakeAsync((async) {
        final h = _TestHarness(
          clock: () => async.getClock(DateTime.utc(2026, 12, 10, 20, 45)).now(),
        );
        h.server.holdConnects = true;
        unawaited(h.engine.start());
        async.flushMicrotasks();
        unawaited(h.engine.reconnectNow());
        async.elapse(const Duration(seconds: 1));
        h.server.releaseConnect(0);
        async.flushMicrotasks();
        expect(h.engine.state.registration, RegistrationState.registered);

        async.elapse(const Duration(seconds: 5));
        expect(h.server.connectCount, 1);
        expect(h.server.sockets.single.isOpen, isTrue);
        expect(h.engine.state.registration, RegistrationState.registered);

        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test(
        'a handshake left after 3 seconds that still opens does not end '
        'the registration (#1295)', () {
      fakeAsync((async) {
        final h = _TestHarness(
          clock: () => async.getClock(DateTime.utc(2026, 12, 10, 20, 45)).now(),
        );
        h.server.holdConnects = true;
        unawaited(h.engine.start());
        async.flushMicrotasks();
        unawaited(h.engine.reconnectNow());
        async.elapse(const Duration(seconds: 3));
        expect(h.server.connectCount, 2);
        h.server.releaseConnect(1);
        async.flushMicrotasks();
        expect(h.engine.state.registration, RegistrationState.registered);

        // The left handshake opens now: the server keeps it and closes the
        // app's current socket as replaced; the app closes the late one
        h.server.releaseConnect(0);
        async.flushMicrotasks();
        async.elapse(const Duration(seconds: 2));
        expect(h.server.connectCount, 3);
        h.server.releaseConnect(2);
        async.flushMicrotasks();
        expect(h.engine.state.registration, RegistrationState.registered);
        expect(h.engine.state.error, isNull);
        expect(h.server.sockets.where((s) => s.isOpen), hasLength(1));

        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test(
        'an engine started again while its old handshake is open keeps '
        'its registration when that handshake opens', () {
      fakeAsync((async) {
        final h = _TestHarness(
          clock: () => async.getClock(DateTime.utc(2026, 12, 10, 20, 45)).now(),
        );
        h.server.holdConnects = true;
        unawaited(h.engine.start());
        async.flushMicrotasks();
        // The slot falls asleep and a wake starts it again at once
        unawaited(h.engine.stop());
        async.flushMicrotasks();
        unawaited(h.engine.start());
        async.flushMicrotasks();
        expect(h.server.connectCount, 2);
        h.server.releaseConnect(1);
        async.flushMicrotasks();
        expect(h.engine.state.registration, RegistrationState.registered);

        h.server.releaseConnect(0);
        async.flushMicrotasks();
        async.elapse(const Duration(seconds: 2));
        h.server.releaseConnect(2);
        async.flushMicrotasks();
        expect(h.engine.state.registration, RegistrationState.registered);
        expect(h.server.sockets.where((s) => s.isOpen), hasLength(1));

        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test('every late handshake of a long-running app is forgiven once', () {
      fakeAsync((async) {
        final h = _TestHarness(
          clock: () => async.getClock(DateTime.utc(2026, 12, 10, 20, 45)).now(),
        );
        h.server.holdConnects = true;
        unawaited(h.engine.start());
        async.flushMicrotasks();
        unawaited(h.engine.reconnectNow());
        async.elapse(const Duration(seconds: 3));
        h.server.releaseConnect(1);
        async.flushMicrotasks();
        h.server.releaseConnect(0);
        async.flushMicrotasks();
        async.elapse(const Duration(seconds: 2));
        h.server.releaseConnect(2);
        async.flushMicrotasks();
        expect(h.engine.state.registration, RegistrationState.registered);

        // Later the network changes twice while the next socket opens: that
        // handshake is left too and opens late
        async.elapse(const Duration(minutes: 10));
        unawaited(h.engine.reconnectNow());
        async.flushMicrotasks();
        expect(h.server.connectCount, 4);
        unawaited(h.engine.reconnectNow());
        async.elapse(const Duration(seconds: 3));
        expect(h.server.connectCount, 5);
        h.server.releaseConnect(4);
        async.flushMicrotasks();
        expect(h.engine.state.registration, RegistrationState.registered);
        h.server.releaseConnect(3);
        async.flushMicrotasks();
        async.elapse(const Duration(seconds: 2));
        expect(h.server.connectCount, 6);
        h.server.releaseConnect(5);
        async.flushMicrotasks();
        expect(h.engine.state.registration, RegistrationState.registered);
        expect(h.engine.state.error, isNull);
        expect(h.server.sockets.where((s) => s.isOpen), hasLength(1));

        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test('a late handshake forgives one replacement, not a second one', () {
      fakeAsync((async) {
        final h = _TestHarness(
          clock: () => async.getClock(DateTime.utc(2026, 12, 10, 20, 45)).now(),
        );
        h.server.holdConnects = true;
        unawaited(h.engine.start());
        async.flushMicrotasks();
        unawaited(h.engine.reconnectNow());
        async.elapse(const Duration(seconds: 3));
        h.server.releaseConnect(1);
        async.flushMicrotasks();
        h.server.releaseConnect(0);
        async.flushMicrotasks();
        async.elapse(const Duration(seconds: 1));
        h.server.releaseConnect(2);
        async.flushMicrotasks();
        expect(h.engine.state.registration, RegistrationState.registered);

        // Within the late handshake's window another app takes the device
        h.server.activeSocket!.closeFromServer(4000, 'replaced');
        async.flushMicrotasks();
        async.elapse(const Duration(seconds: 30));
        expect(h.engine.state.registration, RegistrationState.failed);
        expect(h.engine.state.error, CallEngineErrorCode.replaced);
        expect(h.server.connectCount, 3);

        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test('a timed-out handshake the server opens late does not end the phone', () {
      fakeAsync((async) {
        final h = _TestHarness(
          clock: () => async.getClock(DateTime.utc(2026, 12, 27, 16, 55)).now(),
        );
        // The line stands still for over 30 seconds: two handshakes time out
        h.server.stallNextConnects = 2;
        unawaited(h.engine.start());
        async.elapse(const Duration(seconds: 40));
        expect(h.server.connectCount, 3);
        expect(h.engine.state.registration, RegistrationState.registered);

        // What the line held arrives after the live socket opened
        h.server.openGivenUp();
        h.server.openGivenUp();
        async.elapse(const Duration(seconds: 5));
        expect(h.engine.state.error, isNull);
        expect(h.engine.state.registration, RegistrationState.registered);
        expect(h.server.connectCount, 4);

        // Minutes later it is another copy of the app
        async.elapse(const Duration(minutes: 3));
        h.server.activeSocket!.closeFromServer(4000, 'replaced');
        async.elapse(const Duration(minutes: 3));
        expect(h.engine.state.error, CallEngineErrorCode.replaced);
        expect(h.server.connectCount, 4);

        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test('another copy of the app ends the phone also after many timed-out handshakes', () {
      fakeAsync((async) {
        final h = _TestHarness(
          clock: () => async.getClock(DateTime.utc(2026, 12, 27, 16, 55)).now(),
        );
        h.server.stallNextConnects = 6;
        unawaited(h.engine.start());
        while (h.engine.state.registration != RegistrationState.registered) {
          async.elapse(const Duration(seconds: 1));
        }
        expect(h.server.connectCount, 7);

        // The other copy takes the device again each time, at once
        final waits = <int>[];
        while (h.engine.state.registration != RegistrationState.failed) {
          h.server.activeSocket!.closeFromServer(4000, 'replaced');
          async.flushMicrotasks();
          var waited = 0;
          while (h.engine.state.registration != RegistrationState.registered &&
              h.engine.state.registration != RegistrationState.failed) {
            async.elapse(const Duration(seconds: 1));
            waited++;
          }
          if (waited > 0) waits.add(waited);
        }
        expect(h.engine.state.error, CallEngineErrorCode.replaced);
        expect(waits, <int>[1, 2, 4]);

        // Two minutes later the count starts anew
        async.elapse(const Duration(minutes: 2));
        h.server.stallNextConnects = 1;
        unawaited(h.engine.start());
        async.elapse(const Duration(seconds: 20));
        h.server.activeSocket!.closeFromServer(4000, 'replaced');
        async.elapse(const Duration(seconds: 1));
        expect(h.engine.state.registration, RegistrationState.registered);

        unawaited(h.dispose());
        async.flushMicrotasks();
        // Only the ended calls' own timers may be left, none of the counts
        expect(async.pendingTimers.where((t) => t.duration == const Duration(minutes: 2)), isEmpty);
      });
    });

    test('a replaced socket with no late handshake of the app stays final', () {
      fakeAsync((async) {
        final h = _TestHarness(
          clock: () => async.getClock(DateTime.utc(2026, 12, 10, 20, 45)).now(),
        );
        unawaited(h.engine.start());
        async.flushMicrotasks();
        expect(h.engine.state.registration, RegistrationState.registered);
        // Another app took the device over
        h.server.activeSocket!.closeFromServer(4000, 'replaced');
        async.flushMicrotasks();
        async.elapse(const Duration(seconds: 30));
        expect(h.engine.state.registration, RegistrationState.failed);
        expect(h.engine.state.error, CallEngineErrorCode.replaced);
        expect(h.server.connectCount, 1);

        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test('a slow network that answers the challenge in time keeps its socket (#1436)', () {
      fakeAsync((async) {
        final h = _TestHarness(
          clock: () => async.getClock(DateTime.utc(2026, 12, 10, 20, 45)).now(),
        );
        unawaited(h.engine.start());
        async.flushMicrotasks();
        expect(h.engine.state.registration, RegistrationState.registered);

        // The registrar's second answer takes 3 seconds; its challenge comes
        // at once.
        h.server.authedRegisterDelay = const Duration(seconds: 3);
        bool? alive;
        unawaited(h.engine.confirmRegistered().then((v) => alive = v));
        async.elapse(const Duration(milliseconds: 100));
        expect(alive, isTrue);
        async.elapse(const Duration(seconds: 4));
        expect(h.server.connectCount, 1);
        expect(h.engine.state.registration, RegistrationState.registered);

        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test('a wake confirms a registered socket before it trusts it (#1296)', () {
      fakeAsync((async) {
        final h = _TestHarness(
          clock: () => async.getClock(DateTime.utc(2026, 12, 10, 20, 45)).now(),
        );
        unawaited(h.engine.start());
        async.flushMicrotasks();
        expect(h.engine.state.registration, RegistrationState.registered);

        bool? alive;
        unawaited(h.engine.confirmRegistered().then((v) => alive = v));
        async.flushMicrotasks();
        expect(alive, isTrue);
        expect(h.server.connectCount, 1);

        // The flow dies without the phone noticing: the state still says
        // registered, the registrar gets nothing
        h.server.halfOpen.add(h.server.activeSocket!);
        h.server.activeSocket!.closeDelay = const Duration(seconds: 5);
        alive = null;
        RegistrationState? registrationWhenAnswered;
        unawaited(h.engine.confirmRegistered().then((v) {
          alive = v;
          registrationWhenAnswered = h.engine.state.registration;
        }));
        async.elapse(const Duration(milliseconds: 1900));
        expect(alive, isNull);
        async.elapse(const Duration(milliseconds: 200));
        expect(alive, isFalse);
        // The dead socket may take seconds to close: a waiter must not see
        // registered in the meantime and send the call to it
        expect(registrationWhenAnswered, isNot(RegistrationState.registered));
        // The next socket opens at once, not after the dead one's close
        // handshake gave up (#1436).
        async.elapse(const Duration(milliseconds: 500));
        expect(h.server.connectCount, 2);
        async.elapse(const Duration(seconds: 7));
        expect(h.server.connectCount, 2);
        expect(h.engine.state.registration, RegistrationState.registered);
        expect(h.server.sockets.where((s) => s.isOpen && !h.server.halfOpen.contains(s)), hasLength(1));

        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });
  });

  group('What a call sends while the server restarts (#2324)', () {
    _TestHarness started(FakeAsync async) {
      final h = _TestHarness(
        clock: () => async.getClock(DateTime.utc(2026, 12, 17, 16)).now(),
      );
      unawaited(h.engine.start());
      async.flushMicrotasks();
      return h;
    }

    String answeredCall(_TestHarness h, FakeAsync async) {
      late String callId;
      unawaited(h.engine.dial('201').then((id) => callId = id));
      async.flushMicrotasks();
      async.elapse(const Duration(seconds: 4));
      expect(h.engine.state.callById(callId)?.state, CallState.answered);
      return callId;
    }

    void restart(_TestHarness h, FakeAsync async, {required int failures}) {
      h.server.failNextConnects = failures;
      h.server.activeSocket!
          .closeFromServer(sipCloseRestartHeld, 'the server restarts');
      async.flushMicrotasks();
    }

    List<SipMessage> sentAfter(_TestHarness h, int from) => h
        .server.receivedMessages
        .sublist(from)
        .where((m) => !(m is SipRequest && m.method == 'REGISTER'))
        .toList();

    bool isOkFor(SipMessage m, String callId) =>
        m is SipResponse &&
        m.statusCode == 200 &&
        m.cseq?.method == 'INVITE' &&
        m.callId == callId;

    for (final late in [false, true]) {
      test('a muted key waiting for SIP and the next unmuted key '
          '${late ? 'expire together' : 'go out in order'}', () {
        fakeAsync((async) {
          final h = started(async);
          final id = answeredCall(h, async);
          final media = h.media.createdPeers.single;
          restart(h, async, failures: late ? 20 : 0);
          final errors = <Object>[];
          void press(String key) {
            unawaited(h.engine.sendDtmf(id, key).catchError(errors.add));
            async.flushMicrotasks();
          }

          unawaited(h.engine.setMuted(muted: true));
          press('1');
          unawaited(h.engine.setMuted(muted: false));
          press('2');
          expect(media.rtpDtmfSent, isEmpty);
          expect(h.server.dtmfInfos, isEmpty);

          async.elapse(SipCallSession.dtmfTimeout);
          if (late) {
            expect(errors, hasLength(2));
            h.server.failNextConnects = 0;
            async.elapse(const Duration(seconds: 1));
            expect(h.server.activeSocket!.isOpen, isTrue);
            expect(h.server.dtmfInfos, isEmpty);
            expect(media.rtpDtmfSent, isEmpty);
            press('3');
            expect(media.rtpDtmfSent, ['3']);
          } else {
            expect(errors, isEmpty);
            expect(h.server.dtmfInfos.single.signal, '1');
            expect(media.rtpDtmfSent, ['2']);
          }
          unawaited(h.dispose());
          async.flushMicrotasks();
        });
      });
    }

    test('a key behind a long code goes out once the code is through', () {
      fakeAsync((async) {
        final h = started(async);
        final id = answeredCall(h, async);
        final code = '12345' * 6;
        unawaited(h.engine.sendDtmf(id, code));
        unawaited(h.engine.sendDtmf(id, '#'));
        async.elapse(const Duration(seconds: 5));
        expect(h.media.createdPeers.single.rtpDtmfSent, [code]);
        async.elapse(const Duration(seconds: 1));
        expect(h.media.createdPeers.single.rtpDtmfSent, [code, '#']);
        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test('a key that waits when its call is hung up is no failure', () {
      fakeAsync((async) {
        final h = started(async);
        final id = answeredCall(h, async);
        restart(h, async, failures: 20);
        final errors = <Object>[];
        unawaited(h.engine.setMuted(muted: true));
        unawaited(h.engine.sendDtmf(id, '1').catchError(errors.add));
        async.flushMicrotasks();
        unawaited(h.engine.hangup(id).catchError((Object _) {}));
        async.elapse(const Duration(seconds: 10));
        expect(errors, isEmpty);
        expect(h.server.dtmfInfos, isEmpty);
        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test(
        'a hang-up and an answer in a restart go out on the new socket, the '
        'hang-up first, and nothing tells the person the hang-up failed', () {
      fakeAsync((async) {
        final h = started(async);
        final notSent = <String>[];
        final sub = h.engine.deliveries
            .where((d) => d.what == SipDelivery.hangupWaiting)
            .listen((d) => notSent.add(d.callId));
        final first = answeredCall(h, async);
        final second = h.server.sendIncomingInvite(callId: 'in-2324');
        async.flushMicrotasks();
        restart(h, async, failures: 2);
        final from = h.server.receivedMessages.length;

        var hungUp = false;
        unawaited(h.engine.hangup(first).then((_) => hungUp = true));
        async.flushMicrotasks();
        expect(hungUp, isTrue, reason: 'the hang-up waited for the socket');
        final ended = h.engine.state.callById(first);
        expect(ended == null || ended.isEnded, isTrue,
            reason: 'the call is still up here: $ended');
        unawaited(h.engine.answer(second));
        async.flushMicrotasks();
        expect(h.engine.state.callById(second)?.state, CallState.connecting,
            reason: 'an answer not sent yet shows as connecting');
        expect(h.server.byeCount, 0);

        async.elapse(const Duration(seconds: 3));
        final sent = sentAfter(h, from);
        final bye = sent
            .indexWhere((m) => m is SipRequest && m.method == 'BYE');
        final ok = sent.indexWhere((m) => isOkFor(m, second));
        expect(bye, greaterThanOrEqualTo(0), reason: 'no BYE: $sent');
        expect(ok, greaterThan(bye), reason: 'the hang-up did not go first');
        expect(h.server.byeCount, 1);
        h.server.sendAckForIncoming(second);
        async.flushMicrotasks();
        expect(h.engine.state.callById(second)?.state, CallState.answered);
        expect(notSent, isEmpty);

        unawaited(sub.cancel());
        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test(
        'a hang-up whose restart ends without a socket is told to the '
        'person and still goes out once a socket is back', () {
      fakeAsync((async) {
        final h = started(async);
        final notSent = <String>[];
        final sub = h.engine.deliveries
            .where((d) => d.what == SipDelivery.hangupWaiting)
            .listen((d) => notSent.add(d.callId));
        final callId = answeredCall(h, async);
        restart(h, async, failures: 100000);
        unawaited(h.engine.hangup(callId));
        async.elapse(const Duration(seconds: 20));
        expect(notSent, isEmpty, reason: 'told while the restart still ran');
        async.elapse(const Duration(seconds: 20));
        expect(notSent, <String>[callId]);
        expect(h.server.byeCount, 0);

        h.server.failNextConnects = 0;
        async.elapse(const Duration(seconds: 60));
        expect(h.server.byeCount, 1, reason: 'the hang-up was dropped');
        expect(notSent, hasLength(1));

        unawaited(sub.cancel());
        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test(
        'a hang-up after a lost connection is told at once and goes out on '
        'the next socket', () {
      fakeAsync((async) {
        final h = started(async);
        final notSent = <String>[];
        final sub = h.engine.deliveries
            .where((d) => d.what == SipDelivery.hangupWaiting)
            .listen((d) => notSent.add(d.callId));
        final callId = answeredCall(h, async);
        h.server.failNextConnects = 1;
        h.server.activeSocket!.closeFromServer(1006, 'lost');
        async.flushMicrotasks();
        unawaited(h.engine.hangup(callId));
        async.flushMicrotasks();
        expect(notSent, <String>[callId]);
        async.elapse(const Duration(seconds: 10));
        expect(h.server.byeCount, 1);

        unawaited(sub.cancel());
        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test(
        'a BYE lost with the socket that closed under it goes out again on '
        'the new one', () {
      fakeAsync((async) {
        final h = started(async);
        final callId = answeredCall(h, async);
        // What the app sends from here reaches nobody, as when the server
        // stops reading
        h.server.halfOpen.add(h.server.activeSocket!);
        unawaited(h.engine.hangup(callId));
        async.flushMicrotasks();
        expect(h.server.byeCount, 0);
        restart(h, async, failures: 0);
        async.elapse(const Duration(seconds: 2));
        expect(h.server.byeCount, 1);

        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test(
        'an answer the server never got is sent again on the new socket '
        'until the ACK comes', () {
      fakeAsync((async) {
        final h = started(async);
        final callId = h.server.sendIncomingInvite(callId: 'in-resend');
        async.flushMicrotasks();
        h.server.halfOpen.add(h.server.activeSocket!);
        unawaited(h.engine.answer(callId));
        async.flushMicrotasks();
        final from = h.server.receivedMessages.length;
        restart(h, async, failures: 0);
        async.elapse(const Duration(seconds: 2));
        expect(sentAfter(h, from).where((m) => isOkFor(m, callId)),
            isNotEmpty);
        h.server.sendAckForIncoming(callId);
        async.flushMicrotasks();
        expect(h.engine.state.callById(callId)?.state, CallState.answered);

        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test(
        'an answer whose socket does not come back is never shown as '
        'connected and ends as a network error', () {
      fakeAsync((async) {
        final h = started(async);
        final states = <CallState>[];
        final callId = h.server.sendIncomingInvite(callId: 'in-lost');
        async.flushMicrotasks();
        final sub = h.engine.states.listen((s) {
          final call = s.callById(callId);
          if (call != null) states.add(call.state);
        });
        restart(h, async, failures: 100000);
        Object? failed;
        unawaited(h.engine.answer(callId).catchError((Object e) {
          failed = e;
        }));
        async.elapse(const Duration(seconds: 40));
        expect(
          failed,
          isA<CallEngineException>().having(
              (e) => e.code, 'code', CallEngineErrorCode.network),
        );
        final call = h.engine.state.callById(callId);
        expect(call == null || call.isEnded, isTrue, reason: '$call');
        expect(states, isNot(contains(CallState.answered)));
        expect(
            h.server.receivedMessages.where((m) => isOkFor(m, callId)),
            isEmpty);

        unawaited(sub.cancel());
        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    String ringingCall(_TestHarness h, FakeAsync async) {
      h.server.autoAnswerOutgoing = false;
      late String callId;
      unawaited(h.engine.dial('201').then((id) => callId = id));
      async.flushMicrotasks();
      async.elapse(const Duration(milliseconds: 100));
      h.server.respondToOutgoingInvite(callId,
          statusCode: 180, reasonPhrase: 'Ringing');
      async.flushMicrotasks();
      expect(h.engine.state.callById(callId)?.isEnded, isFalse);
      return callId;
    }

    List<SipDelivery> deliveriesOf(_TestHarness h) {
      final seen = <SipDelivery>[];
      h.engine.deliveries
        // That a call went out is every call's
        .where((d) => d.what != SipDelivery.inviteAnswered)
        .listen((d) => seen.add(d.what));
      return seen;
    }

    test(
        'a ringing call goes on through a restart and is answered on the new '
        'socket with its ACK (review 96 B3)', () {
      fakeAsync((async) {
        final h = started(async);
        final callId = ringingCall(h, async);
        restart(h, async, failures: 2);
        expect(h.engine.state.callById(callId)?.isEnded, isFalse,
            reason: 'the 4012 ended the ringing call');
        async.elapse(const Duration(seconds: 3));
        final from = h.server.receivedMessages.length;
        h.server.respondToOutgoingInvite(callId,
            statusCode: 200, sdp: buildTestSdp());
        async.elapse(const Duration(seconds: 1));
        expect(h.engine.state.callById(callId)?.state, CallState.answered);
        expect(
            sentAfter(h, from)
                .where((m) => m is SipRequest && m.method == 'ACK'),
            hasLength(1));
        expect(h.server.byeCount, 0);

        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test(
        'a ringing call cancelled in a restart sends its CANCEL on the new '
        'socket (review 96 B3)', () {
      fakeAsync((async) {
        final h = started(async);
        final callId = ringingCall(h, async);
        restart(h, async, failures: 2);
        unawaited(h.engine.hangup(callId));
        async.flushMicrotasks();
        expect(h.server.cancelCount, 0);
        final ended = h.engine.state.callById(callId);
        expect(ended == null || ended.isEnded, isTrue);
        async.elapse(const Duration(seconds: 3));
        expect(h.server.cancelCount, 1);

        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test(
        'a ringing call whose server does not come back ends as a failure '
        'when the restart is over, and its CANCEL goes out on the next '
        'socket (review 96 B3)', () {
      fakeAsync((async) {
        final h = started(async);
        final callId = ringingCall(h, async);
        restart(h, async, failures: 100000);
        async.elapse(const Duration(seconds: 20));
        expect(h.engine.state.callById(callId)?.isEnded, isFalse,
            reason: 'ended while the restart still ran');
        async.elapse(const Duration(seconds: 20));
        final ended = h.engine.state.callById(callId);
        expect(ended == null || ended.isEnded, isTrue,
            reason: 'still ringing after the restart: $ended');
        expect(h.server.cancelCount, 0);
        h.server.failNextConnects = 0;
        async.elapse(const Duration(seconds: 60));
        expect(h.server.cancelCount, 1);

        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test(
        'a BYE on a socket the app gives up for a new network goes out on '
        'the new socket (review 96 B2)', () {
      fakeAsync((async) {
        final h = started(async);
        final callId = answeredCall(h, async);
        h.server.halfOpen.add(h.server.activeSocket!);
        unawaited(h.engine.hangup(callId));
        async.flushMicrotasks();
        h.connectivity
            .setStatus(const NetworkStatus.online(NetworkType.mobile));
        async.elapse(const Duration(seconds: 10));
        expect(h.server.byeCount, 1);

        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test(
        'a stop drops a waiting hang-up and says so, and the engine knows '
        'while one waits (review 96 B1)', () {
      fakeAsync((async) {
        final h = started(async);
        final seen = deliveriesOf(h);
        final callId = answeredCall(h, async);
        restart(h, async, failures: 100000);
        expect(h.engine.hasPendingHangups, isFalse);
        unawaited(h.engine.hangup(callId));
        async.flushMicrotasks();
        expect(h.engine.hasPendingHangups, isTrue);
        bool? sent;
        unawaited(h.engine
            .sendPendingHangups(const Duration(seconds: 5))
            .then((v) => sent = v));
        async.elapse(const Duration(seconds: 6));
        expect(sent, isFalse);
        unawaited(h.engine.stop());
        async.flushMicrotasks();
        expect(seen, contains(SipDelivery.hangupDropped));
        expect(h.engine.hasPendingHangups, isFalse);

        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test(
        'waiting for the hang-ups ends as soon as they went out, and a '
        'hang-up told as waiting is told as sent', () {
      fakeAsync((async) {
        final h = started(async);
        final seen = deliveriesOf(h);
        final callId = answeredCall(h, async);
        h.server.failNextConnects = 3;
        h.server.activeSocket!.closeFromServer(1006, 'lost');
        async.flushMicrotasks();
        unawaited(h.engine.hangup(callId));
        async.flushMicrotasks();
        bool? sent;
        unawaited(h.engine
            .sendPendingHangups(const Duration(minutes: 2))
            .then((v) => sent = v));
        async.elapse(const Duration(seconds: 20));
        expect(sent, isTrue);
        expect(h.server.byeCount, 1);
        expect(seen,
            <SipDelivery>[SipDelivery.hangupWaiting, SipDelivery.hangupSent]);

        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test(
        'an answer with no ACK is sent again and ends the call with a BYE '
        'after 32 seconds (review 96 N1)', () {
      fakeAsync((async) {
        final h = started(async);
        final seen = deliveriesOf(h);
        final callId = h.server.sendIncomingInvite(callId: 'in-noack');
        async.flushMicrotasks();
        unawaited(h.engine.answer(callId));
        async.flushMicrotasks();
        async.elapse(const Duration(seconds: 10));
        expect(h.server.receivedMessages.where((m) => isOkFor(m, callId)).length,
            greaterThan(2),
            reason: 'the 200 OK was not sent again');
        expect(h.engine.state.callById(callId)?.state, CallState.connecting);
        async.elapse(const Duration(seconds: 25));
        final call = h.engine.state.callById(callId);
        expect(call == null || call.isEnded, isTrue, reason: '$call');
        expect(h.server.byeCount, 1);
        expect(seen, <SipDelivery>[SipDelivery.answerUnconfirmed]);

        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test(
        'a hold that waits for the socket is dropped when the call is hung '
        'up meanwhile: only the BYE goes out (review 96 N2)', () {
      fakeAsync((async) {
        final h = started(async);
        final callId = answeredCall(h, async);
        restart(h, async, failures: 2);
        final from = h.server.receivedMessages.length;
        unawaited(h.engine.hold(callId).catchError((Object _) {}));
        async.flushMicrotasks();
        unawaited(h.engine.hangup(callId));
        async.flushMicrotasks();
        async.elapse(const Duration(seconds: 3));
        final requests = sentAfter(h, from)
            .whereType<SipRequest>()
            .map((r) => r.method)
            .toList();
        expect(requests, <String>['BYE']);

        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test('a call declined in a restart sends its refusal on the new socket',
        () {
      fakeAsync((async) {
        final h = started(async);
        final callId = h.server.sendIncomingInvite(callId: 'in-decline');
        async.flushMicrotasks();
        restart(h, async, failures: 2);
        final from = h.server.receivedMessages.length;
        unawaited(h.engine.decline(callId));
        async.flushMicrotasks();
        bool refused() => h.server.receivedMessages
            .skip(from)
            .any((m) => m is SipResponse && m.statusCode == 603);
        expect(refused(), isFalse);
        async.elapse(const Duration(seconds: 3));
        expect(refused(), isTrue);

        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    for (final cancelled in [false, true]) {
      test(
          'a late answer to a ringing call ${cancelled ? 'cancelled in a restart' : 'given up after a restart'} '
          'gets its ACK and BYE on the next socket, past failed attempts '
          '(review 99 N2)', () {
        fakeAsync((async) {
          final h = started(async);
          final callId = ringingCall(h, async);
          h.server.ignoreCancel = true;
          restart(h, async, failures: 100000);
          if (cancelled) {
            unawaited(h.engine.hangup(callId));
            async.flushMicrotasks();
          }
          // The restart is over, and more attempts fail after it
          async.elapse(const Duration(seconds: 50));
          final ended = h.engine.state.callById(callId);
          expect(ended == null || ended.isEnded, isTrue);
          h.server.failNextConnects = 0;
          async.elapse(const Duration(seconds: 60));
          expect(h.server.cancelCount, 1);
          final from = h.server.receivedMessages.length;
          h.server.respondToOutgoingInvite(callId,
              statusCode: 200, sdp: buildTestSdp());
          async.elapse(const Duration(seconds: 2));
          final requests = sentAfter(h, from)
              .whereType<SipRequest>()
              .map((r) => r.method)
              .toList();
          expect(requests, containsAllInOrder(<String>['ACK', 'BYE']));

          unawaited(h.dispose());
          async.flushMicrotasks();
        });
      });
    }

    test(
        'a ringing call goes on through a network change: the old socket '
        'says it comes back, and the answer on the new one is taken (#2370)',
        () {
      fakeAsync((async) {
        final h = started(async);
        final callId = ringingCall(h, async);
        final old = h.server.activeSocket!;
        h.connectivity
            .setStatus(const NetworkStatus.online(NetworkType.mobile));
        async.elapse(const Duration(seconds: 3));
        expect(old.clientCloseCode, sipCloseComingBack);
        expect(h.engine.state.callById(callId)?.isEnded, isFalse);
        h.server.respondToOutgoingInvite(callId,
            statusCode: 200, sdp: buildTestSdp());
        async.elapse(const Duration(seconds: 1));
        expect(h.engine.state.callById(callId)?.state, CallState.answered);

        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test(
        'a call that rings here goes on through a network change: the old '
        'socket says it comes back, and the caller who gives up ends it on '
        'the new one (#3346)', () {
      fakeAsync((async) {
        final h = started(async);
        final callId = h.server.sendIncomingInvite(callId: 'in-network');
        async.flushMicrotasks();
        final old = h.server.activeSocket!;
        h.connectivity
            .setStatus(const NetworkStatus.online(NetworkType.mobile));
        async.elapse(const Duration(seconds: 3));
        expect(old.clientCloseCode, sipCloseComingBack);
        expect(h.server.activeSocket, isNot(same(old)));
        expect(h.engine.state.callById(callId)?.state, CallState.ringingIn);
        h.server.sendCancelForIncoming(callId);
        async.flushMicrotasks();
        expect(h.engine.state.callById(callId)?.state, CallState.ended);

        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test(
        'a ringing call that hears nothing after a network change ends '
        'after 3 minutes with its CANCEL, never rings for good (#2370)', () {
      fakeAsync((async) {
        final h = started(async);
        final callId = ringingCall(h, async);
        h.connectivity
            .setStatus(const NetworkStatus.online(NetworkType.mobile));
        async.elapse(const Duration(minutes: 2));
        expect(h.engine.state.callById(callId)?.isEnded, isFalse);
        expect(h.server.cancelCount, 0);
        async.elapse(const Duration(minutes: 1, seconds: 5));
        final ended = h.engine.state.callById(callId);
        expect(ended == null || ended.isEnded, isTrue, reason: '$ended');
        expect(h.server.cancelCount, 1);

        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test(
        'a cancelled call acknowledges its 487 and sends no BYE: the answer '
        'to the CANCEL is no answer to the call (#2371)', () {
      fakeAsync((async) {
        final h = started(async);
        final callId = ringingCall(h, async);
        final from = h.server.receivedMessages.length;
        unawaited(h.engine.hangup(callId));
        async.elapse(const Duration(seconds: 2));
        final requests = sentAfter(h, from).whereType<SipRequest>().toList();
        expect(requests.map((r) => r.method), <String>['CANCEL', 'ACK']);
        expect(requests.last.cseq?.method, 'ACK');
        expect(requests.last.cseq?.sequence,
            requests.first.cseq?.sequence,
            reason: 'the ACK is for the INVITE that got the 487');
        expect(h.server.byeCount, 0);

        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test(
        'a call whose INVITE gets no answer ends with its CANCEL, and an '
        'answer that comes later is ended too', () {
      fakeAsync((async) {
        final h = started(async);
        h.server
          ..dropOutgoingInvites = true
          ..ignoreCancel = true;
        late String callId;
        unawaited(h.engine.dial('201').then((id) => callId = id));
        async.elapse(const Duration(seconds: 31));
        expect(h.engine.state.callById(callId)?.isEnded, isFalse);
        expect(h.server.cancelCount, 0);
        async.elapse(const Duration(milliseconds: 1500));
        expect(h.engine.state.callById(callId)?.endReason,
            CallEndReason.lostNetwork);
        expect(h.server.cancelCount, 1);
        h.server.respondToOutgoingInvite(callId,
            statusCode: 200, sdp: buildTestSdp());
        async.elapse(const Duration(seconds: 1));
        expect(h.server.byeCount, 1);

        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test('a call hung up before its challenge comes never starts to ring', () {
      fakeAsync((async) {
        final h = started(async);
        h.server
          ..challengeInviteWith407 = true
          ..challengeDelay = const Duration(seconds: 1);
        late String callId;
        unawaited(h.engine.dial('201').then((id) => callId = id));
        async.elapse(const Duration(milliseconds: 500));
        unawaited(h.engine.hangup(callId));
        async.elapse(const Duration(seconds: 3));
        expect(
          h.server.receivedMessages
              .whereType<SipRequest>()
              .where((r) => r.method == 'INVITE'),
          hasLength(1),
        );

        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test(
        'a ringing call whose connection drops ends, and its CANCEL goes out '
        'on the next socket', () {
      fakeAsync((async) {
        final h = started(async);
        final callId = ringingCall(h, async);
        h.server.activeSocket!.closeFromServer(1006, 'dropped');
        async.elapse(const Duration(milliseconds: 100));
        expect(h.engine.state.callById(callId)?.endReason,
            CallEndReason.lostNetwork);
        async.elapse(const Duration(seconds: 5));
        expect(h.server.cancelCount, 1);

        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    for (final back in [true, false]) {
      test(
          'a dial without a network '
          '${back ? 'rings with a new offer once there is an address' : 'fails after seconds and rings nowhere'}',
          () {
        fakeAsync((async) {
          final h = started(async);
          h.media.offline = true;
          h.server.challengeInviteWith407 = true;
          late String callId;
          unawaited(h.engine.dial('201').then((id) => callId = id));
          async.elapse(const Duration(seconds: 3));
          expect(h.engine.state.callById(callId)?.state, CallState.dialing);
          h.media.createdPeers.last.offline = !back;
          async.elapse(const Duration(milliseconds: 2100));
          expect(
            h.server.receivedMessages
                .whereType<SipRequest>()
                .where((r) => r.method == 'INVITE')
                .map((r) => r.body.contains('a=candidate:')),
            <bool>[false, if (back) true],
          );
          if (back) {
            expect(h.engine.state.callById(callId)?.state, CallState.answered);
          } else {
            expect(h.engine.state.callById(callId)?.endReason,
                CallEndReason.lostNetwork);
          }

          unawaited(h.dispose());
          async.flushMicrotasks();
        });
      });
    }

    for (final back in [true, false]) {
      test(
          'a reconnect without a network sends no offer, '
          '${back ? 'and goes on when it is back' : 'and ends the call after its time'}',
          () {
        fakeAsync((async) {
          final h = started(async);
          final callId = answeredCall(h, async);
          final media = h.media.createdPeers.last
            ..offline = true
            ..emitIceState(PeerIceState.failed);
          async.elapse(const Duration(seconds: 20));
          expect(h.engine.state.callById(callId)?.state,
              CallState.reconnecting);
          expect(h.server.clientReInvites, isEmpty);
          media.offline = !back;
          async.elapse(const Duration(seconds: 11));
          expect(h.server.clientReInvites, hasLength(back ? 1 : 0));
          expect(h.server.byeCount, back ? 0 : 1);
          if (back) {
            expect(h.engine.state.callById(callId)?.state, CallState.answered);
          }

          unawaited(h.dispose());
          async.flushMicrotasks();
        });
      });
    }

    test('an emergency number whose search found an address once has no more '
        'than its 5 seconds for another', () {
      fakeAsync((async) {
        late SipCallSession session;
        final h = _TestHarness(
          clock: () => async.getClock(DateTime.utc(2026, 12, 7, 10, 0)).now(),
          onSession: (created) => session = created,
        );
        unawaited(h.engine.start());
        async.flushMicrotasks();
        h.media.offline = true;
        h.server
          ..challengeInviteWith407 = true
          ..autoAnswerOutgoing = false;
        unawaited(h.engine.dial('112', microphoneOptional: true));
        async.flushMicrotasks();
        final media = h.media.createdPeers.last..offline = false;
        async.elapse(const Duration(seconds: 1));
        expect(
          h.server.receivedMessages
              .whereType<SipRequest>()
              .where((r) => r.method == 'INVITE')
              .last
              .body,
          contains('a=candidate:'),
        );

        media.offline = true;
        String? offer;
        final again = (session as dynamic).onNewOffer as Future<String> Function();
        unawaited(again().then((o) => offer = o));
        async.elapse(const Duration(milliseconds: 3900));
        expect(offer, isNull);
        async.elapse(const Duration(milliseconds: 200));
        expect(offer, contains('m=audio'));

        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    // 3 seconds of them are over before the server hears of the call at all
    for (final refuses in [false, true]) {
      test(
          'an emergency number leaves 5 seconds after its dial, '
          '${refuses ? 'also when WebRTC makes no new offer' : 'however long each search for an address takes'}',
          () {
        fakeAsync((async) {
          final h = started(async);
          h.media
            ..offline = true
            ..slowGathering = true;
          h.server
            ..challengeInviteWith407 = true
            ..autoAnswerOutgoing = false;
          unawaited(h.engine.dial('112', microphoneOptional: true));
          async.flushMicrotasks();
          h.media.createdPeers.last.refusesOffers = refuses;
          List<SipRequest> invites() => h.server.receivedMessages
              .whereType<SipRequest>()
              .where((r) => r.method == 'INVITE')
              .toList();
          async.elapse(const Duration(milliseconds: 4900));
          expect(invites(), hasLength(1));
          async.elapse(const Duration(milliseconds: 200));
          expect(invites(), hasLength(2));
          expect(invites().last.body, contains('m=audio'));

          unawaited(h.dispose());
          async.flushMicrotasks();
        });
      });
    }

    for (final emergency in [true, false]) {
      test(
          '${emergency ? 'an emergency number leaves' : 'another number ends'} '
          'when there is no address after 5 seconds', () {
        fakeAsync((async) {
          final h = started(async);
          h.media.offline = true;
          h.server
            ..challengeInviteWith407 = true
            ..autoAnswerOutgoing = false;
          late String callId;
          unawaited(
            h.engine
                .dial(emergency ? '112' : '201', microphoneOptional: emergency)
                .then((id) => callId = id),
          );
          Iterable<SipRequest> invites() => h.server.receivedMessages
              .whereType<SipRequest>()
              .where((r) => r.method == 'INVITE');
          async.elapse(const Duration(milliseconds: 4900));
          expect(invites(), hasLength(1));
          expect(h.engine.state.callById(callId)?.state, CallState.dialing);
          async.elapse(const Duration(milliseconds: 200));
          expect(invites(), hasLength(emergency ? 2 : 1));
          expect(h.engine.state.callById(callId)?.endReason,
              emergency ? null : CallEndReason.lostNetwork);
          if (emergency) {
            // Nothing comes of the answer here, but the call stays there
            h.media.createdPeers.last.refusesAnswers = true;
            h.server.respondToOutgoingInvite(callId,
                statusCode: 200, sdp: buildTestSdp());
            async.elapse(const Duration(seconds: 1));
            expect(h.engine.state.callById(callId)?.endReason,
                CallEndReason.lostNetwork);
            expect(h.server.byeCount, 0);
          }

          unawaited(h.dispose());
          async.flushMicrotasks();
        });
      });
    }

    test(
        'a reconnect over a connection that stalls opens a new one for its '
        'offer', () {
      fakeAsync((async) {
        final h = started(async);
        final callId = answeredCall(h, async);
        final stalled = h.server.activeSocket!;
        h.server.halfOpen.add(stalled);
        h.media.createdPeers.last.emitIceState(PeerIceState.failed);
        async.elapse(const Duration(seconds: 1));
        expect(h.engine.state.callById(callId)?.state, CallState.reconnecting);
        async.elapse(const Duration(seconds: 4));
        expect(h.server.activeSocket, isNot(same(stalled)));
        expect(h.server.clientReInvites, hasLength(1));
        expect(h.engine.state.callById(callId)?.state, CallState.answered);

        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test(
        'a switch while a reconnect asks whether its connection is alive goes '
        'on with the new network', () {
      fakeAsync((async) {
        final h = started(async);
        final callId = answeredCall(h, async);
        final media = h.media.createdPeers.last;
        h.server.halfOpen.add(h.server.activeSocket!);
        media.emitIceState(PeerIceState.failed);
        async.elapse(const Duration(seconds: 1));
        expect(media.reInviteOffers, hasLength(1));
        h.connectivity
            .setStatus(const NetworkStatus.online(NetworkType.mobile));
        async.elapse(const Duration(seconds: 2));
        expect(h.engine.state.callById(callId)?.state, CallState.answered);
        expect(media.reInviteOffers, hasLength(2));
        expect(h.server.clientReInvites.single.iceUfrag, 'ufrag3');

        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test('a dial that got lost with the network goes out on the new connection',
        () {
      fakeAsync((async) {
        final h = started(async);
        h.server.halfOpen.add(h.server.activeSocket!);
        late String callId;
        unawaited(h.engine.dial('201').then((id) => callId = id));
        async.elapse(const Duration(seconds: 2));
        expect(h.engine.state.callById(callId)?.state, CallState.dialing);
        h.connectivity
            .setStatus(const NetworkStatus.online(NetworkType.mobile));
        async.elapse(const Duration(seconds: 1));
        expect(h.engine.state.callById(callId)?.state, CallState.answered);
        expect(
          h.server.receivedMessages
              .whereType<SipRequest>()
              .where((r) => r.method == 'INVITE'),
          hasLength(1),
        );

        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test('an answer that is of no use ends the call on both sides', () {
      fakeAsync((async) {
        final h = started(async);
        final callId = ringingCall(h, async);
        h.media.createdPeers.last.refusesAnswers = true;
        h.server.respondToOutgoingInvite(callId,
            statusCode: 200, sdp: buildTestSdp());
        async.elapse(const Duration(milliseconds: 100));
        expect(h.engine.state.callById(callId)?.endReason,
            CallEndReason.lostNetwork);
        expect(h.server.byeCount, 1);

        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test('a hold in a restart waits for the new socket and goes out on it',
        () {
      fakeAsync((async) {
        final h = started(async);
        final callId = answeredCall(h, async);
        restart(h, async, failures: 2);
        Object? failed;
        var held = false;
        unawaited(h.engine.hold(callId).then((_) => held = true,
            onError: (Object e) => failed = e));
        async.flushMicrotasks();
        expect(held, isFalse);
        expect(h.engine.state.callById(callId)?.state, CallState.heldByMe);
        async.elapse(const Duration(seconds: 3));
        expect(failed, isNull);
        expect(held, isTrue);
        expect(h.server.clientReInvites, hasLength(1));
        expect(h.engine.state.callById(callId)?.state, CallState.heldByMe);

        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test(
        'a hold that cannot go out goes back to the call and fails as a '
        'network error', () {
      fakeAsync((async) {
        final h = started(async);
        final callId = answeredCall(h, async);
        restart(h, async, failures: 100000);
        Object? failed;
        unawaited(h.engine.hold(callId).catchError((Object e) {
          failed = e;
        }));
        async.elapse(const Duration(seconds: 40));
        expect(
          failed,
          isA<CallEngineException>().having(
              (e) => e.code, 'code', CallEngineErrorCode.network),
        );
        expect(h.engine.state.callById(callId)?.state, CallState.answered);
        expect(h.server.clientReInvites, isEmpty);

        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });
  });

  group('Hold, resume, remote hold and multiple calls', () {
    test('local hold/resume uses re-INVITE (never UPDATE) and remote hold keeps MOH audio',
        () {
      fakeAsync((async) {
        final h = _TestHarness(
          clock: () => async.getClock(DateTime.utc(2026, 12, 7, 10, 0)).now(),
        );
        unawaited(h.engine.start());
        async.flushMicrotasks();

        late String callId;
        unawaited(h.engine.dial('201').then((id) => callId = id));
        async.flushMicrotasks();
        expect(h.engine.state.callById(callId)?.state, CallState.answered);

        // Local hold -> re-INVITE sendonly, silences remote audio, detaches mic.
        unawaited(h.engine.hold(callId));
        async.flushMicrotasks();
        expect(h.engine.state.callById(callId)?.state, CallState.heldByMe);
        expect(h.engine.state.callById(callId)?.localHold, isTrue);
        expect(h.server.clientUpdates, isEmpty);
        expect(h.server.clientReInvites.last.direction, SdpDirection.sendonly);
        expect(h.media.createdPeers.single.remoteAudioEnabled, isFalse);
        expect(h.media.createdPeers.single.attachedTrack, isNull);

        // Resume -> re-INVITE sendrecv, re-enables remote audio, reattaches mic.
        unawaited(h.engine.resume(callId));
        async.flushMicrotasks();
        expect(h.engine.state.callById(callId)?.state, CallState.answered);
        expect(h.server.clientReInvites.last.direction, SdpDirection.sendrecv);
        expect(h.media.createdPeers.single.remoteAudioEnabled, isTrue);
        expect(h.media.createdPeers.single.attachedTrack, isNotNull);

        // Remote puts us on hold (sendonly) -> heldByRemote, answers recvonly, keeps remote audio ON for MOH.
        SipResponse? reInviteResp;
        unawaited(
          h.server
              .sendRemoteReInvite(
                callId,
                direction: SdpDirection.sendonly,
                paiNumber: '201',
                paiName: 'Jonas Weber',
              )
              .then((r) => reInviteResp = r),
        );
        async.flushMicrotasks();
        expect(reInviteResp?.statusCode, 200);
        expect(readAudioDirection(reInviteResp!.body), SdpDirection.recvonly);
        expect(h.engine.state.callById(callId)?.state, CallState.heldByRemote);
        expect(h.engine.state.callById(callId)?.remoteHold, isTrue);
        expect(h.media.createdPeers.single.remoteAudioEnabled, isTrue);

        // Local hold while remotely held -> heldByMe wins, offers inactive, silences audio.
        unawaited(h.engine.hold(callId));
        async.flushMicrotasks();
        expect(h.engine.state.callById(callId)?.state, CallState.heldByMe);
        expect(h.server.clientReInvites.last.direction, SdpDirection.inactive);
        expect(h.media.createdPeers.single.remoteAudioEnabled, isFalse);

        // Resume while still remotely held -> returns to heldByRemote, offers recvonly.
        unawaited(h.engine.resume(callId));
        async.flushMicrotasks();
        expect(h.engine.state.callById(callId)?.state, CallState.heldByRemote);
        expect(h.server.clientReInvites.last.direction, SdpDirection.recvonly);
        expect(h.media.createdPeers.single.remoteAudioEnabled, isTrue);

        // Remote unholds -> answered.
        unawaited(
          h.server.sendRemoteReInvite(callId, direction: SdpDirection.sendrecv),
        );
        async.flushMicrotasks();
        expect(h.engine.state.callById(callId)?.state, CallState.answered);

        // Offerless remote re-INVITE puts offer in 200 OK and applies answer from ACK,
        // returning signalingState to stable so subsequent hold() works.
        SipResponse? offerlessResp;
        unawaited(
          h.server
              .sendOfferlessRemoteReInvite(callId)
              .then((r) => offerlessResp = r),
        );
        async.flushMicrotasks();
        expect(offerlessResp?.statusCode, 200);
        expect(offerlessResp?.body, isNotEmpty);
        expect(h.media.createdPeers.single.signalingState, 'have-local-offer');

        h.server.sendAckWithSdp(
          callId,
          cseq: offerlessResp!.cseq!.sequence,
          sdp: buildTestSdp(direction: SdpDirection.sendonly),
        );
        async.flushMicrotasks();
        expect(h.media.createdPeers.single.signalingState, 'stable');
        expect(h.engine.state.callById(callId)?.state, CallState.heldByRemote);

        // Subsequent local hold works without signalingState error.
        unawaited(h.engine.hold(callId));
        async.flushMicrotasks();
        expect(h.engine.state.callById(callId)?.state, CallState.heldByMe);
        expect(h.media.createdPeers.single.signalingState, 'stable');
        expect(h.server.sipwsViolations, isEmpty);

        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test('two calls at once hold the first call and swap switches active leg', () {
      fakeAsync((async) {
        final h = _TestHarness(
          clock: () => async.getClock(DateTime.utc(2026, 12, 7, 10, 0)).now(),
        );
        unawaited(h.engine.start());
        async.flushMicrotasks();

        late String call1;
        late String call2;
        unawaited(h.engine.dial('201').then((id) => call1 = id));
        async.flushMicrotasks();

        // Dialling second call automatically puts call1 on hold.
        unawaited(h.engine.dial('203').then((id) => call2 = id));
        async.flushMicrotasks();

        expect(h.engine.state.callById(call1)?.state, CallState.heldByMe);
        expect(h.engine.state.callById(call2)?.state, CallState.answered);
        expect(h.engine.state.activeCallId, call2);

        // Swap makes call1 active and holds call2.
        unawaited(h.engine.swap());
        async.flushMicrotasks();
        expect(h.engine.state.callById(call1)?.state, CallState.answered);
        expect(h.engine.state.callById(call2)?.state, CallState.heldByMe);
        expect(h.engine.state.activeCallId, call1);

        // Hanging up active call shifts activeCallId to remaining call2.
        unawaited(h.engine.hangup(call1));
        async.flushMicrotasks();
        expect(h.engine.state.activeCallId, call2);
        expect(h.server.sipwsViolations, isEmpty);

        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });
  });

  group('A call put aside for another one', () {
    // The first call talks and a second one rings; the server refuses the
    // next hold requests with [refusals].
    ({_TestHarness h, String first, String second, FakePeerConnection media})
        talkingAndRinging(
      FakeAsync async,
      List<int> refusals, {
      bool emergency = false,
    }) {
      final h = _TestHarness(
        clock: () => async.getClock(DateTime.utc(2026, 12, 7, 10, 0)).now(),
      );
      unawaited(h.engine.start());
      async.flushMicrotasks();
      late String first;
      unawaited(
        h.engine
            .dial(emergency ? '112' : '201', microphoneOptional: emergency)
            .then((id) => first = id),
      );
      async.flushMicrotasks();
      final second = h.server.sendIncomingInvite(callId: 'in-second');
      async.flushMicrotasks();
      h.server.nextReInviteErrorStatuses.addAll(refusals);
      return (
        h: h,
        first: first,
        second: second,
        media: h.media.createdPeers.first,
      );
    }

    void expectAside(_TestHarness h, String call, FakePeerConnection media) {
      expect(h.engine.state.callById(call)?.state, CallState.heldByMe);
      expect(media.attachedTrack, isNull);
      expect(media.remoteAudioEnabled, isFalse);
    }

    void answer(_TestHarness h, String call, FakeAsync async) {
      unawaited(h.engine.answer(call));
      async.flushMicrotasks();
      h.server.sendAckForIncoming(call);
      async.flushMicrotasks();
    }

    void done(_TestHarness h, FakeAsync async) {
      unawaited(h.dispose());
      async.flushMicrotasks();
    }

    test(
        'stays on hold when the server refuses it, asks again with longer '
        'pauses until it is taken, and resumes (#3329)', () {
      fakeAsync((async) {
        final (:h, :first, :second, :media) =
            talkingAndRinging(async, [491, 491, 500, 491]);
        final asked = <int>[];
        final begun = async.elapsed;
        answer(h, second, async);
        expectAside(h, first, media);
        expect(h.engine.state.callById(second)?.state, CallState.answered);
        expect(h.media.createdPeers.last.attachedTrack, isNotNull);

        for (var s = 0; s <= 120; s++) {
          while (asked.length < h.server.clientReInvites.length) {
            asked.add((async.elapsed - begun).inSeconds);
          }
          async.elapse(const Duration(seconds: 1));
        }
        expect(asked, [0, 1, 3, 7, 15]);
        expect(
          h.server.clientReInvites.map((r) => r.direction).toSet(),
          {SdpDirection.sendonly},
        );
        expectAside(h, first, media);

        unawaited(h.engine.resume(first));
        async.flushMicrotasks();
        expect(h.engine.state.callById(first)?.state, CallState.answered);
        expect(media.attachedTrack, isNotNull);
        expect(media.remoteAudioEnabled, isTrue);
        expectAside(h, second, h.media.createdPeers.last);
        done(h, async);
      });
    });

    test(
        'a hold the server never takes is asked for every 30 seconds in the '
        'end, and no more once the call is over', () {
      fakeAsync((async) {
        final (:h, :first, :second, :media) =
            talkingAndRinging(async, List.filled(100, 488));
        answer(h, second, async);
        async.elapse(const Duration(seconds: 61));
        final asked = h.server.clientReInvites.length;
        async.elapse(const Duration(seconds: 300));
        expect(h.server.clientReInvites, hasLength(asked + 10));
        expectAside(h, first, media);
        unawaited(h.engine.hangup(first));
        async.elapse(const Duration(seconds: 100));
        expect(h.server.clientReInvites, hasLength(asked + 10));
        done(h, async);
      });
    });

    test('a hold is not asked for again when the server has no such call', () {
      fakeAsync((async) {
        final (:h, first: _, :second, media: _) =
            talkingAndRinging(async, [491, 481, 491]);
        answer(h, second, async);
        async.elapse(const Duration(seconds: 100));
        expect(h.server.clientReInvites, hasLength(2));
        done(h, async);
      });
    });

    test('is not asked for again once it was resumed', () {
      fakeAsync((async) {
        final (:h, :first, :second, :media) = talkingAndRinging(async, [500]);
        answer(h, second, async);
        unawaited(h.engine.resume(first));
        async.elapse(const Duration(seconds: 5));
        expect(h.engine.state.callById(first)?.state, CallState.answered);
        expect(media.attachedTrack, isNotNull);
        expect(
          h.server.clientReInvites
              .where((r) => r.direction == SdpDirection.sendonly),
          hasLength(2),
          reason: 'one for each call that was put aside',
        );
        done(h, async);
      });
    });

    test('the hold button of a single call gives the call back when refused',
        () {
      fakeAsync((async) {
        final (:h, :first, second: _, :media) =
            talkingAndRinging(async, [491]);
        Object? failed;
        unawaited(h.engine.hold(first).catchError((Object e) => failed = e));
        async.elapse(const Duration(seconds: 5));
        expect(failed, isNotNull);
        expect(h.engine.state.callById(first)?.state, CallState.answered);
        expect(media.attachedTrack, isNotNull);
        expect(h.server.clientReInvites, hasLength(1));
        done(h, async);
      });
    });

    void expectTalking(
        _TestHarness h, String call, FakePeerConnection media) {
      expect(h.engine.state.callById(call)?.state, CallState.answered);
      expect(media.attachedTrack, isNotNull);
      expect(media.remoteAudioEnabled, isTrue);
      expect(media.receives, isTrue);
    }

    for (final known in [true, false]) {
      for (final (what, turn)
          in <(String, Future<void> Function(_TestHarness, String))>[
        ('answered', (h, second) => h.engine.answer(second)),
        ('dialled', (h, _) => h.engine.dial('203')),
        (
          'another emergency call',
          (h, _) => h.engine.dial('110', microphoneOptional: true)
        ),
      ]) {
        test(
            'an emergency call${known ? '' : ' known as one only later'} is '
            'never put on hold for a call that is $what: both are heard', () {
          fakeAsync((async) {
            final (:h, :first, :second, :media) =
                talkingAndRinging(async, [], emergency: known);
            if (!known) h.engine.keepUp(first);
            unawaited(turn(h, second));
            async.flushMicrotasks();
            if (what == 'answered') h.server.sendAckForIncoming(second);
            async.elapse(const Duration(seconds: 5));
            final other = h.media.createdPeers.last;
            final otherId = h.engine.state.calls.last.id;
            expect(h.server.clientReInvites, isEmpty);
            expectTalking(h, first, media);
            expectTalking(h, otherId, other);

            // The other one goes on hold and comes back beside it
            unawaited(h.engine.hold(otherId));
            async.elapse(const Duration(seconds: 1));
            expectAside(h, otherId, other);
            unawaited(h.engine.resume(otherId));
            async.elapse(const Duration(seconds: 1));
            expectTalking(h, otherId, other);
            expectTalking(h, first, media);
            done(h, async);
          });
        });
      }
    }

    test(
        'Resume of an emergency call goes on although the person turns back '
        'to the other call before that one is on hold', () {
      fakeAsync((async) {
        final (:h, :first, :second, :media) =
            talkingAndRinging(async, [], emergency: true);
        answer(h, second, async);
        final other = h.media.createdPeers.last;
        unawaited(h.engine.hold(first));
        async.elapse(const Duration(seconds: 1));
        expect(h.engine.state.callById(first)?.state, CallState.heldByMe);
        final gate = other.reInviteGate = Completer<void>();
        unawaited(h.engine.resume(first));
        async.flushMicrotasks();
        unawaited(h.engine.resume(second));
        async.flushMicrotasks();
        other.reInviteGate = null;
        gate.complete();
        async.elapse(const Duration(seconds: 2));
        expectTalking(h, first, media);
        done(h, async);
      });
    });

    test('comes back also when the server refuses every request', () {
      fakeAsync((async) {
        final (:h, :first, :second, :media) =
            talkingAndRinging(async, List<int>.filled(20, 488));
        answer(h, second, async);
        async.elapse(const Duration(seconds: 2));
        final other = h.media.createdPeers.last;
        expectAside(h, first, media);
        expectTalking(h, second, other);

        // Back and forth: one of the two always talks
        for (var i = 0; i < 2; i++) {
          unawaited(h.engine.resume(first));
          async.elapse(const Duration(seconds: 2));
          expectTalking(h, first, media);
          expectAside(h, second, other);
          expect(h.engine.state.activeCallId, first);

          unawaited(h.engine.swap());
          async.elapse(const Duration(seconds: 2));
          expectTalking(h, second, other);
          expectAside(h, first, media);
          expect(h.engine.state.activeCallId, second);
        }
        done(h, async);
      });
    });

    test('the call left for one the server does not give back goes on', () {
      fakeAsync((async) {
        final (:h, :first, :second, :media) = talkingAndRinging(async, []);
        answer(h, second, async);
        final other = h.media.createdPeers.last;
        expectAside(h, first, media);

        h.server.nextReInviteErrorStatuses.addAll([488, 488]);
        Object? failed;
        unawaited(h.engine.resume(first).catchError((Object e) => failed = e));
        async.elapse(const Duration(seconds: 2));
        expect(failed, isNotNull);
        expectAside(h, first, media);
        expectTalking(h, second, other);
        expect(h.engine.state.activeCallId, second);

        unawaited(h.engine.resume(first));
        async.elapse(const Duration(seconds: 2));
        expectTalking(h, first, media);
        done(h, async);
      });
    });

    test('a resume talks at once and asks the server after the hold on its way',
        () {
      fakeAsync((async) {
        final (:h, :first, second: _, :media) = talkingAndRinging(async, [491]);
        h.server.reInviteDelay = const Duration(milliseconds: 300);
        unawaited(h.engine.hold(first, forAnotherCall: true));
        async.elapse(const Duration(milliseconds: 100));
        unawaited(h.engine.resume(first));
        async.elapse(const Duration(milliseconds: 100));
        expectTalking(h, first, media);
        expect(h.server.clientReInvites.map((r) => r.direction),
            [SdpDirection.sendonly]);
        async.elapse(const Duration(seconds: 3));
        expect(h.server.clientReInvites.map((r) => r.direction),
            [SdpDirection.sendonly, SdpDirection.sendrecv]);
        expectTalking(h, first, media);
        done(h, async);
      });
    });

    for (final refusals in <List<int>>[
      <int>[],
      <int>[491],
      List<int>.filled(20, 488),
    ]) {
      final answers = refusals.isEmpty
          ? 'takes every request'
          : refusals.length == 1
              ? 'refuses one'
              : 'refuses all';
      test(
          'the call turned to last has the microphone alone when the server '
          '$answers', () {
        // Two steps of the person, the second before the first is through
        void steps(
          Future<void> Function(_TestHarness h, String first, String second)
              one,
          Future<void> Function(_TestHarness h, String first, String second)
              two, {
          required bool endsWithFirst,
          bool answered = true,
        }) {
          fakeAsync((async) {
            final (:h, :first, :second, :media) = talkingAndRinging(async, []);
            if (answered) {
              answer(h, second, async);
            }
            h.server
              ..reInviteDelay = const Duration(milliseconds: 300)
              ..nextReInviteErrorStatuses.addAll(refusals);
            unawaited(one(h, first, second).catchError((Object _) {}));
            async.elapse(const Duration(milliseconds: 100));
            unawaited(two(h, first, second).catchError((Object _) {}));
            async.elapse(const Duration(milliseconds: 700));
            if (!answered) {
              h.server.sendAckForIncoming(second);
            }
            async.elapse(const Duration(seconds: 10));
            final other = h.media.createdPeers[1];
            expectTalking(
                h, endsWithFirst ? first : second, endsWithFirst ? media : other);
            expectAside(
                h, endsWithFirst ? second : first, endsWithFirst ? other : media);
            expect(h.engine.state.activeCallId, endsWithFirst ? first : second);
            done(h, async);
          });
        }

        steps((h, first, _) => h.engine.resume(first),
            (h, _, second) => h.engine.resume(second),
            endsWithFirst: false);
        steps((h, first, _) => h.engine.resume(first),
            (h, _, second) => h.engine.switchTo(second),
            endsWithFirst: false);
        steps((h, _, second) => h.engine.answer(second),
            (h, first, _) => h.engine.resume(first),
            endsWithFirst: true, answered: false);
      });
    }

    for (final emergency in [false, true]) {
      for (final failsAfter in [Duration.zero, const Duration(seconds: 3)]) {
        test(
            'the call the person went back to talks when '
            '${emergency ? 'an emergency' : 'a'} dial fails after '
            '${failsAfter.inSeconds} s', () {
          fakeAsync((async) {
            final (:h, :first, :second, :media) = talkingAndRinging(async, []);
            answer(h, second, async);
            h.server.reInviteDelay = const Duration(milliseconds: 300);
            unawaited(h.engine.resume(first));
            async.elapse(const Duration(milliseconds: 100));
            h.media.failPeerConnectionAfter = failsAfter;
            Object? failed;
            unawaited(
              h.engine
                  .dial('112', microphoneOptional: emergency)
                  .then<void>((_) {}, onError: (Object e) => failed = e),
            );
            async.elapse(const Duration(seconds: 10));
            expect(failed, isNotNull);
            expectTalking(h, first, media);
            expectAside(h, second, h.media.createdPeers.last);
            expect(h.engine.state.activeCallId, first);
            done(h, async);
          });
        });
      }
    }

    test('a call placed while the person went back to the first goes on hold',
        () {
      fakeAsync((async) {
        final (:h, :first, second: _, :media) = talkingAndRinging(async, []);
        h.server.reInviteDelay = const Duration(milliseconds: 300);
        late String third;
        unawaited(h.engine.dial('203').then((id) => third = id));
        async.elapse(const Duration(milliseconds: 100));
        unawaited(h.engine.resume(first));
        async.elapse(const Duration(seconds: 5));
        expectTalking(h, first, media);
        expectAside(h, third, h.media.createdPeers.last);
        expect(h.engine.state.activeCallId, first);
        expect(h.server.clientReInvites.last.callId, isNot(first));
        done(h, async);
      });
    });

    for (final (what, back) in <(String, bool)>[
      ('is busy', true),
      ('is given up while it rings', true),
      ('was answered', false),
      ('was left for a third one', false),
    ]) {
      test(
          'the conversation ${back ? 'goes on' : 'stays on hold'} when the '
          'call placed beside it $what', () {
        fakeAsync((async) {
          final (:h, :first, :second, :media) = talkingAndRinging(async, []);
          h.server
            ..autoAnswerOutgoing = back || what == 'was answered'
            ..outgoingInviteStatus = what == 'is busy' ? 486 : 200;
          if (what == 'is given up while it rings') {
            h.server.autoAnswerOutgoing = false;
          }
          late String placed;
          unawaited(h.engine.dial('203').then((id) => placed = id));
          async.elapse(const Duration(milliseconds: 50));
          if (what == 'was left for a third one') {
            answer(h, second, async);
          }
          if (what != 'is busy') {
            unawaited(h.engine.hangup(placed));
          }
          async.elapse(const Duration(seconds: 3));
          expect(h.engine.state.callById(placed)?.isLive ?? false, isFalse);
          if (back) {
            expectTalking(h, first, media);
            expect(h.engine.state.activeCallId, first);
          } else {
            expectAside(h, first, media);
          }
          done(h, async);
        });
      });
    }

    for (final rings in [true, false]) {
      test(
          '${rings ? 'a dial that rings' : 'the conversation'} stays aside '
          'while the person is in a call of another engine', () {
        fakeAsync((async) {
          final asked = <(String, String?)>[];
          final h = _TestHarness(
            clock: () => async.getClock(DateTime.utc(2026, 12, 7, 10, 0)).now(),
            mayComeBack: (id, {after}) {
              asked.add((id, after));
              return false;
            },
          );
          unawaited(h.engine.start());
          async.flushMicrotasks();
          h.server.autoAnswerOutgoing = !rings;
          late String first, second;
          unawaited(h.engine.dial('201').then((id) => first = id));
          async.elapse(const Duration(seconds: 1));
          h.server.autoAnswerOutgoing = false;
          unawaited(h.engine.dial('203').then((id) => second = id));
          async.elapse(const Duration(seconds: 1));
          unawaited(h.engine.hangup(second));
          async.elapse(const Duration(seconds: 1));
          expect(asked, contains((first, second)));
          if (rings) {
            h.server.respondToOutgoingInvite(first,
                statusCode: 200, sdp: buildTestSdp());
            async.elapse(const Duration(seconds: 3));
          }
          expectAside(h, first, h.media.createdPeers.first);
          done(h, async);
        });
      });
    }

    test('a call left again while it comes back stays without sound', () async {
      for (var after = 0; after < 40; after++) {
        final h = _TestHarness(clock: () => DateTime.utc(2026, 12, 7, 10));
        await h.engine.start();
        await pumpEventQueue();
        final call = await h.engine.dial('201');
        await pumpEventQueue();
        await h.engine.hold(call, forAnotherCall: true);
        final back = h.engine.resume(call);
        for (var i = 0; i < after; i++) {
          await Future<void>.microtask(() {});
        }
        await h.engine.hold(call, forAnotherCall: true);
        await back;
        await pumpEventQueue();
        final media = h.media.createdPeers.first;
        expect(
          (media.attachedTrack, media.remoteAudioEnabled),
          (null, false),
          reason: 'left after $after steps',
        );
        expect(h.engine.state.callById(call)?.state, CallState.heldByMe);
        await h.dispose();
      }
    });

    test('the conversation stays on hold when a dial is busy beside one that still rings', () {
      fakeAsync((async) {
        final h = _TestHarness(
          clock: () => async.getClock(DateTime.utc(2026, 12, 7, 10, 0)).now(),
        );
        unawaited(h.engine.start());
        async.flushMicrotasks();
        h.server.autoAnswerOutgoing = false;
        late String rings, busy;
        unawaited(h.engine.dial('202').then((id) => rings = id));
        async.elapse(const Duration(milliseconds: 50));
        final talk = h.server.sendIncomingInvite(callId: 'in-first');
        async.flushMicrotasks();
        answer(h, talk, async);
        final [dial, media] = h.media.createdPeers;
        expectTalking(h, talk, media);
        unawaited(h.engine.dial('203').then((id) => busy = id));
        async.elapse(const Duration(milliseconds: 50));
        unawaited(h.engine.hangup(busy));
        async.elapse(const Duration(seconds: 1));
        expect(h.engine.state.callById(rings)?.isLive, isTrue);
        expect(dial.remoteAudioEnabled, isTrue);
        expectAside(h, talk, media);
        done(h, async);
      });
    });

    test('the conversation stays on hold when a dial is busy while another call is being answered', () {
      fakeAsync((async) {
        final (:h, :first, :second, :media) = talkingAndRinging(async, []);
        h.server
          ..autoAnswerOutgoing = false
          ..reInviteDelay = const Duration(milliseconds: 20);
        late String busy;
        final gate = h.media.answerGate = Completer<void>();
        unawaited(h.engine.answer(second));
        unawaited(h.engine.dial('203').then((id) => busy = id));
        async.elapse(const Duration(milliseconds: 50));
        expect(h.engine.state.callById(second)?.state, CallState.ringingIn);
        unawaited(h.engine.hangup(busy));
        async.elapse(const Duration(seconds: 1));
        expectAside(h, first, media);
        gate.complete();
        async.elapse(const Duration(seconds: 1));
        done(h, async);
      });
    });

    test('Resume of a dial that was left gives sound to that one only', () {
      fakeAsync((async) {
        final h = _TestHarness(
          clock: () => async.getClock(DateTime.utc(2026, 12, 7, 10, 0)).now(),
        );
        unawaited(h.engine.start());
        async.flushMicrotasks();
        h.server.autoAnswerOutgoing = false;
        final ids = <String>[];
        for (final number in ['201', '202', '203']) {
          unawaited(h.engine.dial(number).then(ids.add));
          async.elapse(const Duration(milliseconds: 50));
        }
        bool heard(int i) => h.media.createdPeers[i].remoteAudioEnabled;
        expect([heard(0), heard(1)], [false, false]);
        unawaited(h.engine.resume(ids[1]));
        async.elapse(const Duration(milliseconds: 50));
        expect([heard(0), heard(1)], [false, true]);
        done(h, async);
      });
    });

    test('a call the person held themselves stays on hold when another fails',
        () {
      fakeAsync((async) {
        final (:h, :first, second: _, :media) = talkingAndRinging(async, []);
        unawaited(h.engine.hold(first));
        async.elapse(const Duration(seconds: 1));
        h.server.outgoingInviteStatus = 486;
        unawaited(h.engine.dial('203'));
        async.elapse(const Duration(seconds: 3));
        expectAside(h, first, media);
        done(h, async);
      });
    });

    test('an emergency call that fails leaves the conversation on hold', () {
      fakeAsync((async) {
        final (:h, :first, second: _, :media) = talkingAndRinging(async, []);
        h.server.outgoingInviteStatus = 486;
        unawaited(h.engine.dial('112', microphoneOptional: true));
        async.elapse(const Duration(seconds: 3));
        expectAside(h, first, media);
        done(h, async);
      });
    });

    test('an emergency number goes out at once, whatever becomes of the hold',
        () {
      for (final (what, delay, refusals) in <(String, Duration, List<int>)>[
        ('answered', const Duration(milliseconds: 300), <int>[]),
        ('refused', const Duration(milliseconds: 300), <int>[488, 488]),
        ('never answered', const Duration(hours: 1), <int>[]),
      ]) {
        fakeAsync((async) {
          final (:h, :first, second: _, :media) =
              talkingAndRinging(async, refusals);
          h.server.reInviteDelay = delay;
          final from = h.server.receivedMessages.length;
          late String emergency;
          unawaited(
            h.engine
                .dial('112', microphoneOptional: true, waitForSocket: false)
                .then((id) => emergency = id),
          );
          async.flushMicrotasks();
          expect(
            h.server.receivedMessages
                .skip(from)
                .whereType<SipRequest>()
                .where((r) => r.method == 'INVITE')
                .map((r) => r.requestUri),
            [startsWith('sip:112@'), isNot(startsWith('sip:112@'))],
            reason: 'the emergency number, then the hold; $what',
          );
          final own = h.media.createdPeers.last;
          for (final wait in [Duration.zero, const Duration(minutes: 1)]) {
            async.elapse(wait);
            expectTalking(h, emergency, own);
            expectAside(h, first, media);
            expect(h.engine.state.activeCallId, emergency);
          }
          done(h, async);
        });
      }
    });

    test('an emergency call has the microphone alone when an answer or a '
        'resume was still waiting', () {
      for (final resuming in [false, true]) {
        fakeAsync((async) {
          final (:h, :first, :second, :media) = talkingAndRinging(async, []);
          if (resuming) {
            answer(h, second, async);
          }
          h.server.reInviteDelay = const Duration(seconds: 3);
          unawaited(
            resuming ? h.engine.resume(first) : h.engine.answer(second),
          );
          async.elapse(const Duration(seconds: 1));
          late String emergency;
          unawaited(
            h.engine
                .dial('112', microphoneOptional: true, waitForSocket: false)
                .then((id) => emergency = id),
          );
          async.flushMicrotasks();
          final own = h.media.createdPeers.last;
          expectTalking(h, emergency, own);
          async.elapse(const Duration(seconds: 3));
          if (!resuming) {
            h.server.sendAckForIncoming(second);
          }
          async.elapse(const Duration(seconds: 10));
          expectTalking(h, emergency, own);
          expect(h.engine.state.activeCallId, emergency);
          for (final peer in h.media.createdPeers.where((p) => p != own)) {
            expect(peer.attachedTrack, isNull);
            expect(peer.remoteAudioEnabled, isFalse);
          }
          expectAside(h, first, media);
          expect(h.engine.state.callById(second)?.state, CallState.heldByMe);
          done(h, async);
        });
      }
    });

    test('an emergency call keeps the microphone when the connection is lost',
        () {
      fakeAsync((async) {
        final (:h, :first, second: _, :media) = talkingAndRinging(async, []);
        h.server.reInviteDelay = const Duration(hours: 1);
        late String emergency;
        unawaited(
          h.engine
              .dial('112', microphoneOptional: true, waitForSocket: false)
              .then((id) => emergency = id),
        );
        async.flushMicrotasks();
        final own = h.media.createdPeers.last;
        h.server.activeSocket!.closeFromServer(1006, 'dropped');
        h.server.reInviteDelay = Duration.zero;
        async.elapse(const Duration(seconds: 20));
        expectTalking(h, emergency, own);
        expectAside(h, first, media);
        done(h, async);
      });
    });

    for (final overFirst in [false, true]) {
      test(
          'a dial that rings while a second one is up '
          '${overFirst ? 'has the microphone when that one is over' : 'goes on hold when it is answered'}',
          () {
        fakeAsync((async) {
          final h = _TestHarness(
            clock: () => async.getClock(DateTime.utc(2026, 12, 7, 10, 0)).now(),
          );
          unawaited(h.engine.start());
          async.flushMicrotasks();
          h.server.autoAnswerOutgoing = false;
          late String first, second;
          unawaited(h.engine.dial('201').then((id) => first = id));
          async.flushMicrotasks();
          h.server.autoAnswerOutgoing = true;
          unawaited(h.engine.dial('203').then((id) => second = id));
          async.elapse(const Duration(seconds: 2));
          final [one, two] = h.media.createdPeers;
          expectTalking(h, second, two);
          if (overFirst) {
            unawaited(h.engine.hangup(second));
            async.elapse(const Duration(seconds: 1));
          }
          h.server.respondToOutgoingInvite(first,
              statusCode: 200, sdp: buildTestSdp());
          async.elapse(const Duration(seconds: 3));
          if (overFirst) {
            expectTalking(h, first, one);
          } else {
            expectTalking(h, second, two);
            expectAside(h, first, one);
            expect(h.server.clientReInvites.single.direction,
                SdpDirection.sendonly);
          }
          done(h, async);
        });
      });
    }

    test('a call that is not up yet goes on hold for an emergency call', () {
      fakeAsync((async) {
        final h = _TestHarness(
          clock: () => async.getClock(DateTime.utc(2026, 12, 7, 10, 0)).now(),
        );
        unawaited(h.engine.start());
        async.flushMicrotasks();
        h.server.autoAnswerOutgoing = false;
        late String first;
        unawaited(h.engine.dial('201').then((id) => first = id));
        async.flushMicrotasks();
        h.server.autoAnswerOutgoing = true;
        late String emergency;
        unawaited(
          h.engine
              .dial('112', microphoneOptional: true)
              .then((id) => emergency = id),
        );
        async.flushMicrotasks();
        h.server.respondToOutgoingInvite(first, statusCode: 200, sdp: buildTestSdp());
        async.elapse(const Duration(seconds: 5));
        expectTalking(h, emergency, h.media.createdPeers.last);
        expectAside(h, first, h.media.createdPeers.first);
        expect(h.server.clientReInvites.single.callId, first);
        done(h, async);
      });
    });

    test('an emergency number that can not go out leaves the first call as it is',
        () {
      fakeAsync((async) {
        final (:h, :first, second: _, :media) = talkingAndRinging(async, []);
        h.media.failPeerConnectionAfter = Duration.zero;
        Object? failed;
        unawaited(
          h.engine
              .dial('112', microphoneOptional: true)
              .then<void>((_) {}, onError: (Object e) => failed = e),
        );
        async.elapse(const Duration(seconds: 1));
        expect(failed, isNotNull);
        expectTalking(h, first, media);
        done(h, async);
      });
    });

    test('an ordinary second call goes out after the hold of the first', () {
      fakeAsync((async) {
        final (:h, first: _, second: _, media: _) =
            talkingAndRinging(async, []);
        h.server.reInviteDelay = const Duration(milliseconds: 300);
        bool placed() => h.server.receivedMessages.any((m) =>
            m is SipRequest &&
            m.method == 'INVITE' &&
            m.requestUri.startsWith('sip:203@'));
        unawaited(h.engine.dial('203'));
        async.elapse(const Duration(milliseconds: 200));
        expect(placed(), isFalse);
        async.elapse(const Duration(milliseconds: 200));
        expect(placed(), isTrue);
        done(h, async);
      });
    });

    test('comes back at once and asks the server again when it never answers',
        () {
      fakeAsync((async) {
        final (:h, :first, :second, :media) = talkingAndRinging(async, []);
        h.server.reInviteDelay = const Duration(hours: 1);
        unawaited(h.engine.answer(second));
        async.elapse(const Duration(seconds: 33));
        h.server.sendAckForIncoming(second);
        async.elapse(const Duration(seconds: 3));
        expectAside(h, first, media);
        final asked = h.server.clientReInvites.length;
        h.server.reInviteDelay = Duration.zero;
        unawaited(h.engine.resume(first));
        async.elapse(const Duration(milliseconds: 500));
        expectTalking(h, first, media);
        async.elapse(const Duration(seconds: 33));
        expectTalking(h, first, media);
        expect(
          h.server.clientReInvites.skip(asked).map((r) => r.direction),
          contains(SdpDirection.sendrecv),
        );
        done(h, async);
      });
    });

    test('a resume during a reconnect leaves the offer of the reconnect alone',
        () {
      fakeAsync((async) {
        final (:h, :first, :second, :media) =
            talkingAndRinging(async, [488, 488]);
        answer(h, second, async);
        async.elapse(const Duration(seconds: 3));
        expectAside(h, first, media);
        h.server.reInviteDelay = const Duration(milliseconds: 500);
        h.server.activeSocket!.closeFromServer(1006, 'dropped');
        async.elapse(const Duration(milliseconds: 1200));
        expect(media.reInviteOffers.last.iceRestart, isTrue);
        unawaited(h.engine.resume(first));
        async.flushMicrotasks();
        expect(media.withdrawn, 0);
        async.elapse(const Duration(seconds: 30));
        expectTalking(h, first, media);
        done(h, async);
      });
    });

    test('a refused hold of the button leaves the call heard on both sides',
        () {
      fakeAsync((async) {
        final (:h, :first, second: _, :media) = talkingAndRinging(async, [488]);
        unawaited(h.engine.hold(first).catchError((Object _) {}));
        async.elapse(const Duration(seconds: 1));
        expectTalking(h, first, media);
        done(h, async);
      });
    });

    test('answering while the first call gathers addresses sends only a hold',
        () {
      fakeAsync((async) {
        final (:h, :first, :second, :media) = talkingAndRinging(async, []);
        media
          ..reInviteGate = Completer<void>()
          ..emitIceState(PeerIceState.failed);
        async.flushMicrotasks();
        expect(media.reInviteOffers.single.direction, SdpDirection.sendrecv);
        answer(h, second, async);
        media.reInviteGate!.complete();
        async.flushMicrotasks();
        expectAside(h, first, media);
        expect(h.server.clientReInvites.single.direction, SdpDirection.sendonly);
        done(h, async);
      });
    });

    test('a call that reconnects goes on hold when the person turns to another',
        () {
      fakeAsync((async) {
        final (:h, :first, :second, :media) = talkingAndRinging(async, []);
        answer(h, second, async);
        async.elapse(const Duration(seconds: 3));
        expectAside(h, first, media);
        h.server.reInviteDelay = const Duration(milliseconds: 500);
        h.server.activeSocket!.closeFromServer(1006, 'dropped');
        async.elapse(const Duration(milliseconds: 1200));
        expect(
          h.engine.state.callById(second)?.state,
          CallState.reconnecting,
        );
        final before = h.server.clientReInvites.length;
        unawaited(h.engine.resume(first));
        async.flushMicrotasks();
        expect(h.server.clientReInvites, hasLength(before));
        async.elapse(const Duration(seconds: 30));
        expectTalking(h, first, media);
        expectAside(h, second, h.media.createdPeers[1]);
        for (final (id, dir) in [
          (first, SdpDirection.sendrecv),
          (second, SdpDirection.sendonly),
        ]) {
          final offers = h.server.clientReInvites.where((r) => r.callId == id);
          final correction = offers.skip(offers.length - 2);
          expect(correction.last.direction, dir);
          expect(correction.last.iceUfrag, correction.first.iceUfrag);
        }
        done(h, async);
      });
    });

    for (final refused in [false, true]) {
      for (final back in [false, true]) {
        test(
            '${back ? 'a resume' : 'a hold'} during the answer of a reconnect '
            '${refused ? 'that the server refuses leaves the call up' : 'follows it'}',
            () {
          fakeAsync((async) {
            final (:h, :first, :second, :media) = talkingAndRinging(async, []);
            if (back) {
              unawaited(h.engine.hold(first));
              async.elapse(const Duration(seconds: 3));
              expectAside(h, first, media);
            }
            h.server
              ..clientReInvites.clear()
              ..reInviteDelay = const Duration(milliseconds: 500);
            media.emitIceState(PeerIceState.failed);
            async.elapse(const Duration(milliseconds: 100));
            Iterable<SdpDirection> sent() => h.server.clientReInvites
                .where((r) => r.callId == first)
                .map((r) => r.direction);
            final (before, after) = back
                ? (SdpDirection.sendonly, SdpDirection.sendrecv)
                : (SdpDirection.sendrecv, SdpDirection.sendonly);
            expect(sent(), [before]);
            if (back) {
              unawaited(h.engine.resume(first));
            } else {
              answer(h, second, async);
            }
            async.elapse(const Duration(milliseconds: 500));
            if (refused) {
              h.server.nextReInviteErrorStatuses.addAll([488, 488, 488, 488]);
            }
            async.elapse(const Duration(seconds: 40));
            // A hold is asked for until the server takes it (#3329): here the
            // fifth time. A resume it refuses waits for the person
            final times = !refused ? 1 : (back ? 3 : 5);
            expect(sent(), [before, for (var i = 0; i < times; i++) after]);
            expect(h.server.byeCount, 0);
            if (back && !refused) {
              expectTalking(h, first, media);
            } else {
              expectAside(h, first, media);
            }
            done(h, async);
          });
        });
      }
    }

    test('stays on hold when the button asked and the answer comes after', () {
      fakeAsync((async) {
        final (:h, :first, :second, :media) = talkingAndRinging(async, [491]);
        unawaited(h.engine.hold(first).catchError((Object _) {}));
        answer(h, second, async);
        expectAside(h, first, media);
        expect(h.engine.state.callById(second)?.state, CallState.answered);
        done(h, async);
      });
    });
  });

  group('Transfers, three-way merge and DTMF', () {
    test('blind transfer succeeds on NOTIFY 200 and keeps call alive on NOTIFY 603',
        () {
      fakeAsync((async) {
        final h = _TestHarness(
          clock: () => async.getClock(DateTime.utc(2026, 12, 7, 10, 0)).now(),
        );
        unawaited(h.engine.start());
        async.flushMicrotasks();

        late String callId;
        unawaited(h.engine.dial('201').then((id) => callId = id));
        async.flushMicrotasks();

        // First attempt rejected by NOTIFY 603 -> call stays answered.
        unawaited(h.engine.blindTransfer(callId, '203'));
        async.flushMicrotasks();
        expect(h.engine.state.callById(callId)?.transferring, isTrue);
        expect(h.server.refers.last.referTo, '<sip:203@pbx.example.com>');

        unawaited(h.server.sendReferNotify(callId, 100, 'Trying'));
        async.flushMicrotasks();
        expect(h.engine.state.callById(callId)?.transferring, isTrue);

        unawaited(h.server.sendReferNotify(callId, 603, 'Declined'));
        async.flushMicrotasks();
        expect(h.engine.state.callById(callId)?.transferring, isFalse);
        expect(h.engine.state.callById(callId)?.state, CallState.answered);

        // Second attempt succeeds with NOTIFY 200 -> ends with transferred.
        unawaited(h.engine.blindTransfer(callId, '203'));
        async.flushMicrotasks();
        unawaited(h.server.sendReferNotify(callId, 200, 'OK'));
        async.flushMicrotasks();

        final ended = h.engine.state.callById(callId)!;
        expect(ended.state, CallState.ended);
        expect(ended.endReason, CallEndReason.transferred);
        expect(h.server.sipwsViolations, isEmpty);

        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test('attended transfer sends REFER with RFC 3891 Replaces and ends both legs',
        () {
      fakeAsync((async) {
        final h = _TestHarness(
          clock: () => async.getClock(DateTime.utc(2026, 12, 7, 10, 0)).now(),
        );
        unawaited(h.engine.start());
        async.flushMicrotasks();

        late String call1;
        late String call2;
        unawaited(h.engine.dial('201').then((id) => call1 = id));
        async.flushMicrotasks();
        unawaited(h.engine.dial('203').then((id) => call2 = id));
        async.flushMicrotasks();

        unawaited(h.engine.attendedTransfer(call1, call2));
        async.flushMicrotasks();

        final referTo = h.server.refers.last.referTo;
        expect(referTo, startsWith('<sip:203@pbx.example.com?Replaces='));
        final decoded = Uri.decodeComponent(referTo);
        expect(decoded, contains(call2));
        expect(decoded, contains(';to-tag='));
        expect(decoded, contains(';from-tag='));

        unawaited(h.server.sendReferNotify(call1, 200, 'OK'));
        async.flushMicrotasks();

        expect(h.engine.state.callById(call1)?.endReason, CallEndReason.transferred);
        expect(h.engine.state.callById(call2)?.endReason, CallEndReason.transferred);
        expect(h.server.sipwsViolations, isEmpty);

        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test('three-way merge invokes merge delegate, marks merged and resumes first leg',
        () {
      fakeAsync((async) {
        final merger = FakeCallMergeDelegate();
        final h = _TestHarness(
          clock: () => async.getClock(DateTime.utc(2026, 12, 7, 10, 0)).now(),
          mergeDelegate: merger,
        );
        unawaited(h.engine.start());
        async.flushMicrotasks();

        late String call1;
        late String call2;
        unawaited(h.engine.dial('201').then((id) => call1 = id));
        async.flushMicrotasks();
        unawaited(h.engine.dial('203').then((id) => call2 = id));
        async.flushMicrotasks();
        expect(h.engine.state.callById(call1)?.state, CallState.heldByMe);

        unawaited(h.engine.mergeCalls(call1, call2));
        async.flushMicrotasks();

        expect(merger.calls, hasLength(1));
        expect(merger.calls.single.deviceId, 'dev-web-1');
        expect(merger.calls.single.first.id, call1);
        expect(merger.calls.single.second.id, call2);
        expect(h.engine.state.callById(call1)?.merged, isTrue);
        expect(h.engine.state.callById(call1)?.state, CallState.answered);
        expect(h.server.sipwsViolations, isEmpty);

        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test('DTMF uses RFC 4733 first and falls back to SIP INFO when unavailable', () {
      fakeAsync((async) {
        final h = _TestHarness(
          clock: () => async.getClock(DateTime.utc(2026, 12, 7, 10, 0)).now(),
        );
        unawaited(h.engine.start());
        async.flushMicrotasks();

        late String callId;
        unawaited(h.engine.dial('201').then((id) => callId = id));
        async.flushMicrotasks();

        // RFC 4733 path succeeds -> no SIP INFO sent.
        unawaited(h.engine.sendDtmf(callId, '159#'));
        async.elapse(const Duration(milliseconds: 700));
        expect(h.media.createdPeers.single.rtpDtmfSent, <String>['159#']);
        expect(h.server.dtmfInfos, isEmpty);

        // Muted, no sound goes out that could carry them (#3298).
        unawaited(h.engine.setMuted(muted: true));
        unawaited(h.engine.sendDtmf(callId, '7'));
        async.elapse(const Duration(milliseconds: 250));
        expect(h.media.createdPeers.single.rtpDtmfSent, <String>['159#']);
        expect(h.server.dtmfInfos.map((d) => d.signal).toList(), <String>['7']);
        expect(h.engine.state.muted, isTrue);
        h.server.dtmfInfos.clear();
        unawaited(h.engine.setMuted(muted: false));

        // Disable RTP DTMF -> falls back to SIP INFO application/dtmf-relay.
        h.media.createdPeers.single.canSendRtpDtmf = false;
        unawaited(h.engine.sendDtmf(callId, '4*'));
        async.elapse(const Duration(milliseconds: 250));
        expect(h.server.dtmfInfos.map((d) => d.signal).toList(), <String>['4', '*']);
        expect(h.server.dtmfInfos.first.durationMs, 100);

        // Invalid tones throw ArgumentError.
        expect(
          () => h.engine.sendDtmf(callId, 'XYZ'),
          throwsA(isA<ArgumentError>()),
        );
        expect(h.server.sipwsViolations, isEmpty);

        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });
  });

  group('All end reasons', () {
    test('maps answeredElsewhere, declined, busy, notFound, unavailable, noAnswer, failed, remoteHangup, microphoneError',
        () {
      fakeAsync((async) {
        final h = _TestHarness(
          clock: () => async.getClock(DateTime.utc(2026, 12, 7, 10, 0)).now(),
        );
        unawaited(h.engine.start());
        async.flushMicrotasks();

        // 1. Answered elsewhere on incoming CANCEL.
        final in1 = h.server.sendIncomingInvite(callId: 'in-elsewhere');
        async.flushMicrotasks();
        h.server.sendCancelForIncoming(
          in1,
          reasonHeader: 'SIP;cause=200;text="Call completed elsewhere"',
        );
        async.flushMicrotasks();
        expect(
          h.engine.state.callById(in1)?.endReason,
          CallEndReason.answeredElsewhere,
        );

        // 2. Local decline -> 603 Decline.
        final in2 = h.server.sendIncomingInvite(callId: 'in-decline');
        async.flushMicrotasks();
        unawaited(h.engine.decline(in2));
        async.flushMicrotasks();
        expect(h.engine.state.callById(in2)?.endReason, CallEndReason.declined);
        expect(h.engine.state.callById(in2)?.sipStatusCode, 603);

        // 3. Outgoing failure codes: busy, declined, notFound, unavailable, noAnswer, failed(500).
        const failureCases = <({int code, String reason, CallEndReason expected})>[
          (code: 486, reason: 'Busy Here', expected: CallEndReason.busy),
          (code: 603, reason: 'Decline', expected: CallEndReason.declined),
          (code: 404, reason: 'Not Found', expected: CallEndReason.notFound),
          (
            code: 480,
            reason: 'Temporarily Unavailable',
            expected: CallEndReason.unavailable,
          ),
          (code: 408, reason: 'Request Timeout', expected: CallEndReason.noAnswer),
          (
            code: 500,
            reason: 'Server Internal Error',
            expected: CallEndReason.failed,
          ),
        ];

        for (final c in failureCases) {
          h.server.outgoingInviteStatus = c.code;
          h.server.outgoingInviteReason = c.reason;
          late String id;
          unawaited(h.engine.dial('201').then((v) => id = v));
          async.flushMicrotasks();
          final snap = h.engine.state.callById(id)!;
          expect(snap.state, CallState.ended);
          expect(snap.endReason, c.expected);
          expect(snap.sipStatusCode, c.code);
        }

        // 4. Remote hangup (BYE).
        h.server.outgoingInviteStatus = 200;
        h.server.outgoingInviteReason = 'OK';
        late String remoteByeId;
        unawaited(h.engine.dial('201').then((v) => remoteByeId = v));
        async.flushMicrotasks();
        unawaited(h.server.sendRemoteBye(remoteByeId));
        async.flushMicrotasks();
        expect(
          h.engine.state.callById(remoteByeId)?.endReason,
          CallEndReason.remoteHangup,
        );

        // 5. Microphone error on answer() and on outgoing 200 OK.
        h.media.failMicrophone = true;
        final inMic = h.server.sendIncomingInvite(callId: 'in-mic-fail');
        async.flushMicrotasks();
        Object? answerErr;
        unawaited(h.engine.answer(inMic).catchError((Object e) => answerErr = e));
        async.flushMicrotasks();
        expect(answerErr, isA<CallEngineException>());
        expect(
          h.engine.state.callById(inMic)?.endReason,
          CallEndReason.microphoneError,
        );

        late String outMicId;
        unawaited(h.engine.dial('201').then((v) => outMicId = v));
        async.flushMicrotasks();
        expect(
          h.engine.state.callById(outMicId)?.endReason,
          CallEndReason.microphoneError,
        );
        expect(h.server.sipwsViolations, isEmpty);

        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });
  });

  test('an emergency call placed with the microphone optional goes on without one and takes it later', () {
    fakeAsync((async) {
      final h = _TestHarness(
        clock: () => async.getClock(DateTime.utc(2026, 12, 7, 10, 0)).now(),
      );
      unawaited(h.engine.start());
      async.flushMicrotasks();
      h.server.outgoingInviteStatus = 200;
      h.server.outgoingInviteReason = 'OK';
      h.media.failMicrophone = true;

      late String id;
      unawaited(h.engine.dial('112', microphoneOptional: true).then((v) => id = v));
      async.flushMicrotasks();
      var snap = h.engine.state.callById(id)!;
      expect(snap.isLive, isTrue, reason: 'the call is not refused');
      expect(snap.endReason, isNull);
      expect(snap.microphoneMissing, isTrue);
      final pc = h.media.createdPeers.last;
      expect(pc.attachedTrack, isNull);

      // Still off: the call goes on and still says so.
      late bool first;
      unawaited(h.engine.retryMicrophone(id).then((v) => first = v));
      async.flushMicrotasks();
      expect(first, isFalse);
      expect(h.engine.state.callById(id)!.microphoneMissing, isTrue);

      // The person turned it on.
      h.media.failMicrophone = false;
      late bool second;
      unawaited(h.engine.retryMicrophone(id).then((v) => second = v));
      async.flushMicrotasks();
      expect(second, isTrue);
      snap = h.engine.state.callById(id)!;
      expect(snap.microphoneMissing, isFalse);
      expect(pc.attachedTrack, isNotNull);

      unawaited(h.dispose());
      async.flushMicrotasks();
    });
  });

  test('a microphone that opens only after the emergency call ended is closed again', () {
    fakeAsync((async) {
      final h = _TestHarness(
        clock: () => async.getClock(DateTime.utc(2026, 12, 7, 10, 0)).now(),
      );
      unawaited(h.engine.start());
      async.flushMicrotasks();
      h.server.outgoingInviteStatus = 200;
      h.server.outgoingInviteReason = 'OK';
      h.media.failMicrophone = true;

      late String id;
      unawaited(h.engine.dial('112', microphoneOptional: true).then((v) => id = v));
      async.flushMicrotasks();
      expect(h.engine.state.callById(id)!.microphoneMissing, isTrue);

      // The person turns it on; the system takes its time, and the call
      // ends meanwhile.
      h.media.failMicrophone = false;
      final gate = Completer<void>();
      h.media.microphoneGate = gate;
      late bool took;
      unawaited(h.engine.retryMicrophone(id).then((v) => took = v));
      async.flushMicrotasks();
      unawaited(h.engine.hangup(id));
      async.flushMicrotasks();
      gate.complete();
      async.flushMicrotasks();

      expect(took, isFalse);
      expect(h.media.openedTracks.single.disposed, isTrue,
          reason: 'no microphone stays open after the call');

      unawaited(h.dispose());
      async.flushMicrotasks();
    });
  });

  group('Network switches, ICE restart and clean give-up', () {
    test('Wi-Fi to mobile switch reconnects SIP and sends ICE restart re-INVITE',
        () {
      fakeAsync((async) {
        final h = _TestHarness(
          clock: () => async.getClock(DateTime.utc(2026, 12, 7, 10, 0)).now(),
        );
        unawaited(h.engine.start());
        async.flushMicrotasks();

        late String callId;
        unawaited(h.engine.dial('201').then((id) => callId = id));
        async.flushMicrotasks();
        expect(h.engine.state.callById(callId)?.state, CallState.answered);

        final states = <CallState>[];
        final sub = h.engine.states.listen((s) {
          final c = s.callById(callId);
          if (c != null && (states.isEmpty || states.last != c.state)) {
            states.add(c.state);
          }
        });

        final connectsBefore = h.server.connectCount;
        // Switch from Wi-Fi to mobile data.
        h.connectivity.setStatus(
          const NetworkStatus(connected: true, type: NetworkType.mobile),
        );
        async.flushMicrotasks();

        expect(h.server.connectCount, connectsBefore + 1);
        expect(h.engine.state.registration, RegistrationState.registered);
        expect(h.engine.state.callById(callId)?.state, CallState.answered);
        expect(states, contains(CallState.reconnecting));
        expect(h.media.createdPeers.single.reInviteOffers.last.iceRestart, isTrue);
        expect(h.server.clientReInvites.last.iceUfrag, 'ufrag2');
        expect(h.server.sipwsViolations, isEmpty);

        unawaited(sub.cancel());
        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test('a computer at another address takes its call along, at the same one '
        'nothing happens (#3344)', () {
      fakeAsync((async) {
        final h = _TestHarness(
          clock: () => async.getClock(DateTime.utc(2026, 12, 7, 10, 0)).now(),
        );
        void at(String address) {
          h.connectivity.setStatus(
              NetworkStatus.online(NetworkType.other, address: address));
          async.flushMicrotasks();
        }

        at('192.0.2.10');
        unawaited(h.engine.start());
        async.flushMicrotasks();
        late String callId;
        unawaited(h.engine.dial('201').then((id) => callId = id));
        async.flushMicrotasks();
        final connects = h.server.connectCount;
        at('192.0.2.10');
        expect(h.server.connectCount, connects);
        expect(h.server.clientReInvites, isEmpty);

        at('203.0.113.4');
        expect(h.server.connectCount, connects + 1);
        expect(h.server.clientReInvites.single.iceUfrag, 'ufrag2');
        expect(h.engine.state.callById(callId)?.state, CallState.answered);

        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    for (final answering in [false, true]) {
      test(
          'another switch while the first one ${answering ? 'waits for its answer' : 'looks for addresses'} '
          'starts over with the addresses of the new network', () {
        fakeAsync((async) {
          final h = _TestHarness(
            clock: () => async.getClock(DateTime.utc(2026, 12, 7, 10, 0)).now(),
          );
          unawaited(h.engine.start());
          async.flushMicrotasks();
          late String callId;
          unawaited(h.engine.dial('201').then((id) => callId = id));
          async.flushMicrotasks();
          final media = h.media.createdPeers.single;
          final gate = Completer<void>();
          if (answering) {
            h.server.reInviteDelay = const Duration(milliseconds: 200);
          } else {
            media.reInviteGate = gate;
          }
          void switchTo(NetworkType type) {
            h.connectivity.setStatus(NetworkStatus(connected: true, type: type));
            async.flushMicrotasks();
          }

          switchTo(NetworkType.mobile);
          expect(media.reInviteOffers, hasLength(1));
          switchTo(NetworkType.wifi);
          gate.complete();
          async.elapse(const Duration(seconds: 3));
          // The server refuses the second one while it still answers the first
          expect(h.server.clientReInvites, hasLength(answering ? 3 : 1));
          // The last offer made, and not the first
          expect(media.reInviteOffers.length, greaterThan(1));
          expect(h.server.clientReInvites.last.iceUfrag,
              'ufrag${media.reInviteOffers.length + 1}');
          expect(h.engine.state.callById(callId)?.state, CallState.answered);

          unawaited(h.dispose());
          async.flushMicrotasks();
        });
      });
    }

    for (final arrives in [true, false]) {
      test(
          'an offer given up for a new network '
          '${arrives ? 'whose answer comes late after all' : 'that never reached the server'} '
          'does no harm', () {
        fakeAsync((async) {
          final h = _TestHarness(
            clock: () => async.getClock(DateTime.utc(2026, 12, 7, 10, 0)).now(),
          );
          unawaited(h.engine.start());
          async.flushMicrotasks();
          late String callId;
          unawaited(h.engine.dial('201').then((id) => callId = id));
          async.flushMicrotasks();
          final media = h.media.createdPeers.single
            ..reInviteGate = Completer<void>();
          h.server.reInviteDelay = const Duration(hours: 1);
          void switchTo(NetworkType type) {
            h.connectivity.setStatus(NetworkStatus(connected: true, type: type));
            async.flushMicrotasks();
          }

          switchTo(NetworkType.mobile);
          if (!arrives) h.server.halfOpen.add(h.server.activeSocket!);
          media.reInviteGate!.complete();
          async.flushMicrotasks();
          expect(h.server.clientReInvites, hasLength(arrives ? 1 : 0));

          h.server.reInviteDelay = Duration.zero;
          switchTo(NetworkType.wifi);
          async.elapse(const Duration(seconds: 3));
          expect(h.engine.state.callById(callId)?.state, CallState.answered);
          List<SipRequest> got(String method) => h.server.receivedMessages
              .whereType<SipRequest>()
              .where((r) => r.method == method && r.callId == callId)
              .toList();
          final offers =
              got('INVITE').where((r) => r.to?.tag?.isNotEmpty ?? false);
          expect(offers, hasLength(arrives ? 2 : 1));
          List<int?> acks() =>
              got('ACK').map((r) => r.cseq?.sequence).toList();
          final (old, current) =
              (offers.last.cseq!.sequence - 1, offers.last.cseq!.sequence);
          expect(acks().skip(1), [old, current]);

          if (arrives) {
            h.server.answerReInvite(offers.first);
            async.flushMicrotasks();
            expect(acks().last, old);
            // And the answer to the one agreed since, once more
            h.server.answerReInvite(offers.last);
            async.flushMicrotasks();
            expect(acks().last, current);
          }
          unawaited(h.engine.hold(callId));
          async.elapse(const Duration(minutes: 1));
          expect(h.engine.state.callById(callId)?.state, CallState.heldByMe);
          expect(h.server.clientReInvites.last.direction, SdpDirection.sendonly);
          expect(h.server.byeCount, 0);

          unawaited(h.dispose());
          async.flushMicrotasks();
        });
      });
    }

    for (final challenged in [false, true]) {
      test(
          'an offer ${challenged ? 'sent again after a challenge ' : ''}whose '
          'answer got lost with its socket does not keep the server from the '
          'next one', () {
        fakeAsync((async) {
          final h = _TestHarness(
            clock: () => async.getClock(DateTime.utc(2026, 12, 7, 10, 0)).now(),
          );
          unawaited(h.engine.start());
          async.flushMicrotasks();
          late String callId;
          unawaited(h.engine.dial('201').then((id) => callId = id));
          async.flushMicrotasks();
          final before = h.server.receivedMessages.length;
          h.server
            ..challengeReInvites = challenged
            // The server answers in a moment, on a socket that is gone by then
            ..reInviteDelay = const Duration(milliseconds: 100);
          void switchTo(NetworkType type) {
            h.connectivity.setStatus(NetworkStatus(connected: true, type: type));
            async.flushMicrotasks();
          }

          switchTo(NetworkType.mobile);
          async.elapse(const Duration(milliseconds: 50));
          // The next socket comes once the server has answered
          h.server.stallNextConnects = 1;
          switchTo(NetworkType.wifi);
          async.elapse(const Duration(seconds: 20));

          final sent = h.server.receivedMessages
              .skip(before)
              .whereType<SipRequest>()
              .where((r) => r.method == 'INVITE' || r.method == 'ACK')
              .map((r) => '${r.method} ${r.cseq!.sequence}')
              .toList();
          final first = int.parse(sent.first.split(' ').last);
          expect(
            sent,
            challenged
                ? [
                    'INVITE $first',
                    'ACK $first',
                    'INVITE ${first + 1}',
                    // The one the server took
                    'ACK ${first + 1}',
                    'INVITE ${first + 2}',
                    'ACK ${first + 2}',
                    'INVITE ${first + 3}',
                    'ACK ${first + 3}',
                  ]
                : [
                    'INVITE $first',
                    'ACK $first',
                    'INVITE ${first + 1}',
                    'ACK ${first + 1}',
                  ],
          );
          expect(h.engine.state.callById(callId)?.state, CallState.answered);
          expect(h.server.byeCount, 0);

          unawaited(h.dispose());
          async.flushMicrotasks();
        });
      });
    }

    test('brief offline recovers when network returns; prolonged offline ends as lostNetwork',
        () {
      fakeAsync((async) {
        final h = _TestHarness(
          clock: () => async.getClock(DateTime.utc(2026, 12, 7, 10, 0)).now(),
          recoveryTimeout: const Duration(seconds: 30),
        );
        unawaited(h.engine.start());
        async.flushMicrotasks();

        late String callId;
        unawaited(h.engine.dial('201').then((id) => callId = id));
        async.flushMicrotasks();

        // Go offline for 5s, then come back online -> recovers.
        h.connectivity.setStatus(const NetworkStatus.offline());
        async.flushMicrotasks();
        expect(h.engine.state.callById(callId)?.state, CallState.reconnecting);

        async.elapse(const Duration(seconds: 5));
        h.connectivity.setStatus(
          const NetworkStatus(connected: true, type: NetworkType.wifi),
        );
        async.flushMicrotasks();
        expect(h.engine.state.callById(callId)?.state, CallState.answered);

        // Now go offline past the 30s limit -> ends cleanly with lostNetwork.
        h.connectivity.setStatus(const NetworkStatus.offline());
        async.flushMicrotasks();
        expect(h.engine.state.callById(callId)?.state, CallState.reconnecting);

        async.elapse(const Duration(seconds: 30));
        final ended = h.engine.state.callById(callId)!;
        expect(ended.state, CallState.ended);
        expect(ended.endReason, CallEndReason.lostNetwork);
        expect(h.server.sipwsViolations, isEmpty);

        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test('ICE failure gives up cleanly when re-INVITE returns 481', () {
      fakeAsync((async) {
        final h = _TestHarness(
          clock: () => async.getClock(DateTime.utc(2026, 12, 7, 10, 0)).now(),
        );
        unawaited(h.engine.start());
        async.flushMicrotasks();

        late String callId;
        unawaited(h.engine.dial('201').then((id) => callId = id));
        async.flushMicrotasks();

        h.server.nextReInviteErrorStatuses.add(481);
        h.media.createdPeers.single.emitIceState(PeerIceState.failed);
        async.flushMicrotasks();

        final ended = h.engine.state.callById(callId)!;
        expect(ended.state, CallState.ended);
        expect(ended.endReason, CallEndReason.lostNetwork);
        expect(ended.sipStatusCode, 481);
        expect(h.server.sipwsViolations, isEmpty);

        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test('caps repeated ICE failures at maxIceRestartAttempts even when SIP re-INVITE succeeds',
        () {
      fakeAsync((async) {
        final h = _TestHarness(
          clock: () => async.getClock(DateTime.utc(2026, 12, 7, 10, 0)).now(),
          maxIceRestartAttempts: 3,
        );
        unawaited(h.engine.start());
        async.flushMicrotasks();

        late String callId;
        unawaited(h.engine.dial('201').then((id) => callId = id));
        async.flushMicrotasks();
        final pc = h.media.createdPeers.single;

        // Emit 3 ICE failures where SIP re-INVITE returns 200 OK over WSS,
        // without ICE ever reaching connected/completed.
        for (var i = 1; i <= 3; i++) {
          pc.emitIceState(PeerIceState.failed);
          async.flushMicrotasks();
          expect(pc.reInviteOffers, hasLength(i));
          expect(h.engine.state.callById(callId)?.state, CallState.answered);
        }

        // 4th failure exceeds maxIceRestartAttempts (3) -> terminates cleanly as lostNetwork.
        pc.emitIceState(PeerIceState.failed);
        async.flushMicrotasks();
        expect(pc.reInviteOffers, hasLength(3));
        expect(h.engine.state.callById(callId)?.state, CallState.ended);
        expect(
          h.engine.state.callById(callId)?.endReason,
          CallEndReason.lostNetwork,
        );
        expect(h.server.byeCount, 1);

        // Also verify dead-socket local INVITE timeout maps to lostNetwork (status null).
        h.server.dropOutgoingInvites = true;
        late String deadId;
        unawaited(h.engine.dial('203').then((id) => deadId = id));
        async.flushMicrotasks();
        async.elapse(const Duration(seconds: 33));
        final timedOut = h.engine.state.callById(deadId)!;
        expect(timedOut.state, CallState.ended);
        expect(timedOut.endReason, CallEndReason.lostNetwork);
        expect(timedOut.sipStatusCode, isNull);

        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });
  });

  group('Audio controls and 2-second call statistics', () {
    test('mute, audio route, noise suppression and 2s statistics polling', () {
      fakeAsync((async) {
        final h = _TestHarness(
          clock: () => async.getClock(DateTime.utc(2026, 12, 7, 10, 0)).now(),
        );
        unawaited(h.engine.start());
        async.flushMicrotasks();

        // Pre-mute applies when mic opens.
        unawaited(h.engine.setMuted(muted: true));
        async.flushMicrotasks();
        expect(h.engine.state.muted, isTrue);

        late String callId;
        unawaited(h.engine.dial('201').then((id) => callId = id));
        async.flushMicrotasks();
        expect(h.media.openedTracks.single.enabled, isFalse);

        unawaited(h.engine.setMuted(muted: false));
        async.flushMicrotasks();
        expect(h.media.openedTracks.single.enabled, isTrue);

        // Muted, then hold and resume: the microphone stays off until unmute.
        unawaited(h.engine.setMuted(muted: true));
        async.flushMicrotasks();
        unawaited(h.engine.hold(callId));
        async.flushMicrotasks();
        unawaited(h.engine.resume(callId));
        async.flushMicrotasks();
        expect(h.engine.state.callById(callId)?.state, CallState.answered);
        expect(h.media.createdPeers.single.attachedTrack, isNotNull);
        expect(h.media.openedTracks.every((t) => !t.enabled), isTrue);
        expect(h.engine.state.muted, isTrue);
        unawaited(h.engine.setMuted(muted: false));
        async.flushMicrotasks();
        expect(h.media.openedTracks.last.enabled, isTrue);

        // Audio route changes via API and external OS event.
        unawaited(h.engine.setAudioRoute(AudioRoute.speaker));
        async.flushMicrotasks();
        expect(h.engine.state.audioRoute, AudioRoute.speaker);
        expect(h.audioRoute.requestedRoutes, <AudioRoute>[AudioRoute.speaker]);

        h.audioRoute.simulateExternalRouteChange(AudioRoute.bluetooth);
        async.flushMicrotasks();
        expect(h.engine.state.audioRoute, AudioRoute.bluetooth);

        // Noise suppression toggle reopens mic with new flag and replaces track.
        unawaited(h.engine.setNoiseSuppression(enabled: false));
        async.flushMicrotasks();
        expect(h.engine.state.noiseSuppressionEnabled, isFalse);
        expect(h.noiseSuppression.setEnabledCalls, <bool>[false]);
        expect(h.media.openedTracks, hasLength(2));
        expect(h.media.openedTracks[0].disposed, isTrue);
        expect(h.media.openedTracks[1].captureConfig.noiseSuppression, isFalse);
        expect(h.media.createdPeers.single.attachedTrack, h.media.openedTracks[1]);

        // 2-second statistics polling updates CallSnapshot.statistics.
        h.media.createdPeers.single.nextStats = <RtcStatEntry>[
          RtcStatEntry(
            id: 'c1',
            type: 'codec',
            values: <String, Object?>{'mimeType': 'audio/opus'},
          ),
          RtcStatEntry(
            id: 'in1',
            type: 'inbound-rtp',
            values: <String, Object?>{
              'kind': 'audio',
              'codecId': 'c1',
              'jitter': 0.008,
              'packetsReceived': 99,
              'packetsLost': 1,
            },
          ),
          RtcStatEntry(
            id: 'cp1',
            type: 'candidate-pair',
            values: <String, Object?>{
              'state': 'succeeded',
              'nominated': true,
              'currentRoundTripTime': 0.031,
            },
          ),
        ];

        async.elapse(const Duration(seconds: 2));
        final stats = h.engine.state.callById(callId)?.statistics;
        expect(stats, isNotNull);
        expect(stats!.codec, 'opus');
        expect(stats.rttMs, closeTo(31.0, 0.001));
        expect(stats.jitterMs, closeTo(8.0, 0.001));
        expect(stats.packetsLostPercent, closeTo(1.0, 0.001));
        expect(h.server.sipwsViolations, isEmpty);

        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });
  });

  group('The microphone after a call (#3286)', () {
    ({_TestHarness h, String first}) connecting(FakeAsync async) {
      final h = _TestHarness(
        clock: () => async.getClock(DateTime.utc(2026, 12, 27, 18, 0)).now(),
      );
      unawaited(h.engine.start());
      async.flushMicrotasks();
      final first = h.server.sendIncomingInvite(callId: 'in-first');
      async.flushMicrotasks();
      unawaited(h.engine.answer(first));
      async.flushMicrotasks();
      expect(h.engine.state.callById(first)!.state, CallState.connecting);
      expect(h.media.createdPeers.single.attachedTrack!.enabled, isTrue);
      return (h: h, first: first);
    }

    for (final far in <bool>[true, false]) {
      test('a call ${far ? 'the other side' : 'this side'} ends while it connects releases it', () {
        fakeAsync((async) {
          final (:h, :first) = connecting(async);
          if (far) {
            unawaited(h.server.sendRemoteBye(first));
          } else {
            unawaited(h.engine.hangup(first));
          }
          async.elapse(const Duration(seconds: 1));
          expect(h.media.createdPeers.single.closed, isTrue);
          expect(h.media.createdPeers.single.closedWithSound, isFalse);
          expect(h.media.openedTracks.single.disposed, isTrue);

          // The next call has its own
          final next = h.server.sendIncomingInvite(callId: 'in-next');
          async.flushMicrotasks();
          unawaited(h.engine.answer(next));
          async.flushMicrotasks();
          expect(h.media.createdPeers.last.attachedTrack!.enabled, isTrue);

          unawaited(h.dispose());
          async.flushMicrotasks();
        });
      });
    }

    test('a call that goes on keeps it when another one ends', () {
      fakeAsync((async) {
        final (:h, :first) = connecting(async);
        h.server.sendAckForIncoming(first);
        async.flushMicrotasks();
        final mic = h.media.openedTracks.single;
        final second = h.server.sendIncomingInvite(callId: 'in-second');
        async.flushMicrotasks();
        unawaited(h.engine.answer(second));
        async.elapse(const Duration(seconds: 1));
        expect(h.engine.state.callById(first)!.state, CallState.heldByMe);

        // The one that connects ends; the held one comes back with sound
        unawaited(h.server.sendRemoteBye(second));
        async.elapse(const Duration(seconds: 1));
        expect(mic.enabled, isTrue);
        expect(mic.disposed, isFalse);
        unawaited(h.engine.resume(first));
        async.elapse(const Duration(seconds: 1));
        expect(h.media.createdPeers.first.attachedTrack, same(mic));

        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test('a call being answered keeps it when the one before ends just then', () {
      fakeAsync((async) {
        final (:h, :first) = connecting(async);
        h.server.sendAckForIncoming(first);
        async.flushMicrotasks();
        final second = h.server.sendIncomingInvite(callId: 'in-second');
        async.flushMicrotasks();
        final gate = h.media.nextPeerAnswerGate = Completer<void>();
        unawaited(h.engine.answer(second));
        async.flushMicrotasks();
        expect(h.engine.state.callById(second)!.state, CallState.ringingIn);

        unawaited(h.server.sendRemoteBye(first));
        async.elapse(const Duration(seconds: 1));
        gate.complete();
        async.flushMicrotasks();
        expect(h.engine.state.callById(second)!.state, CallState.connecting);
        final mic = h.media.createdPeers.last.attachedTrack! as FakeLocalAudioTrack;
        expect(mic.disposed, isFalse);
        expect(mic.enabled, isTrue);

        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });
  });

  group('the chosen microphone and speaker', () {
    const own = CallDevice('own', 'Built-in microphone');
    const headset = CallDevice('headset', 'Jabra Evolve2 65');
    const webcam = CallDevice('webcam', 'Logitech C920');
    const speakers = CallDevice('speakers', 'Built-in speakers');
    const headphones = CallDevice('headphones', 'Jabra Evolve2 65');

    ({_TestHarness h, String id, FakePeerConnection pc, FakeSystemDevices system, CallDevices devices}) call(
      FakeAsync async, {
      CallDevice? microphone,
      CallDevice? speaker,
      void Function(FakeSystemDevices system)? before,
      String number = '201',
    }) {
      final system = FakeSystemDevices([own, headset, webcam], [speakers, headphones]);
      final devices = CallDevices(system)..choose(microphone: microphone, speaker: speaker);
      before?.call(system);
      final h = _TestHarness(
        clock: () => async.getClock(DateTime.utc(2026, 12, 12, 10, 0)).now(),
        devices: devices,
      );
      unawaited(h.engine.start());
      async.flushMicrotasks();
      h.server.outgoingInviteStatus = 200;
      h.server.outgoingInviteReason = 'OK';
      late String id;
      unawaited(h.engine.dial(number, microphoneOptional: number == '112').then((v) => id = v));
      async.elapse(const Duration(seconds: 1));
      expect(h.engine.state.callById(id)!.state, CallState.answered);
      return (h: h, id: id, pc: h.media.createdPeers.last, system: system, devices: devices);
    }

    RtcStatEntry capture(LocalAudioTrack track, double seconds) => RtcStatEntry(
          id: 'source',
          type: 'media-source',
          values: <String, Object?>{'kind': 'audio', 'trackIdentifier': track.id, 'totalSamplesDuration': seconds},
        );

    void ends(FakeAsync async, _TestHarness h) {
      expect(h.server.byeCount, 0);
      unawaited(h.dispose());
      async.flushMicrotasks();
    }

    test('one picked during a call is used at once, with the same track and no hold', () {
      fakeAsync((async) {
        final (:h, :id, :pc, :system, :devices) = call(async);
        final track = pc.attachedTrack;
        expect(track!.deviceId, 'own');
        devices.choose(microphone: headset, speaker: headphones);
        async.flushMicrotasks();
        expect(system.used, containsAll(<String>['headset', 'headphones']));
        expect(pc.attachedTrack, same(track));
        expect(track.deviceId, 'headset');
        final snap = h.engine.state.callById(id)!;
        expect(snap.localHold, isFalse);
        expect(snap.microphoneChangedTo, isNull);
        ends(async, h);
      });
    });

    test('a chosen headset that goes leaves the call on the default, and comes back by itself', () {
      fakeAsync((async) {
        final (:h, :id, :pc, :system, :devices) = call(async, microphone: headset, speaker: headphones);
        expect(pc.attachedTrack!.deviceId, 'headset');
        system
          ..microphones = [own, webcam]
          ..speakers = [speakers]
          ..changed();
        async.flushMicrotasks();
        expect(pc.attachedTrack!.deviceId, 'own');
        expect(system.used.last, 'speakers');
        expect(h.engine.state.callById(id)!.microphoneMissing, isFalse);
        system
          ..microphones = [own, webcam, const CallDevice('another id', 'Jabra Evolve2 65')]
          ..speakers = [speakers, headphones]
          ..changed();
        async.flushMicrotasks();
        expect(pc.attachedTrack!.deviceId, 'another id');
        expect(system.used, contains('headphones'));
        expect(h.engine.state.callById(id)!.microphoneChangedTo, isNull);
        ends(async, h);
      });
    });

    test('without a choice the call follows the system to its new default', () {
      fakeAsync((async) {
        final (:h, :id, :pc, :system, :devices) = call(async);
        system
          ..microphone = 'webcam'
          ..speaker = 'headphones'
          ..changed();
        async.flushMicrotasks();
        expect(pc.attachedTrack!.deviceId, 'webcam');
        expect(system.used, containsAll(<String>['webcam', 'headphones']));
        ends(async, h);
      });
    });

    test('a chosen microphone that delivers nothing gives way to another one, and is tried again at the next call', () {
      fakeAsync((async) {
        final (:h, :id, :pc, :system, :devices) = call(async, microphone: headset);
        pc.nextStats = <RtcStatEntry>[capture(pc.attachedTrack!, 1)];
        async.elapse(const Duration(seconds: 12));
        expect(pc.attachedTrack!.deviceId, 'own');
        pc.nextStats = <RtcStatEntry>[capture(pc.attachedTrack!, 1)];
        async.elapse(const Duration(seconds: 2));
        expect(h.engine.state.callById(id)!.microphoneMissing, isFalse);
        unawaited(h.engine.hangup(id));
        async.elapse(const Duration(seconds: 6));
        unawaited(h.engine.dial('202'));
        async.elapse(const Duration(seconds: 1));
        expect(h.media.createdPeers.last.attachedTrack!.deviceId, 'headset');
        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test('a chosen microphone that never delivers anything gives way as well, once the call is connected', () {
      fakeAsync((async) {
        final (:h, :id, :pc, :system, :devices) = call(async, microphone: headset);
        final track = pc.attachedTrack!;
        pc.nextStats = <RtcStatEntry>[capture(track, 0)];
        async.elapse(const Duration(seconds: 12));
        expect(track.deviceId, 'headset', reason: 'not connected yet');
        pc.emitIceState(PeerIceState.connected);
        async.elapse(const Duration(milliseconds: 2900));
        expect(track.deviceId, 'headset', reason: 'a Bluetooth headset takes its time');
        async.elapse(const Duration(seconds: 1));
        expect(track.deviceId, 'own');
        expect(pc.attachedTrack, same(track));
        // It is heard now, and stays
        pc.nextStats = <RtcStatEntry>[capture(track, 1)];
        async.elapse(const Duration(seconds: 2));
        pc.nextStats = <RtcStatEntry>[capture(track, 3)];
        async.elapse(const Duration(seconds: 2));
        expect(track.deviceId, 'own');

        // As one picked during the call
        devices.choose(microphone: webcam, speaker: null);
        async.elapse(const Duration(seconds: 1));
        expect(track.deviceId, 'webcam');
        async.elapse(const Duration(seconds: 4));
        expect(track.deviceId, 'own');
        expect(h.engine.state.callById(id)!.microphoneMissing, isFalse);
        ends(async, h);
      });
    });

    test('when the headset is the default too, the one after a silent headset is another device', () {
      fakeAsync((async) {
        final (:h, :id, :pc, :system, :devices) = call(
          async,
          microphone: headset,
          before: (system) => system
            ..microphone = SystemDevices.followed
            ..followed = headset.name,
        );
        final track = pc.attachedTrack!;
        pc.nextStats = <RtcStatEntry>[capture(track, 0)];
        pc.emitIceState(PeerIceState.connected);
        async.elapse(const Duration(seconds: 4));
        expect(system.used, isNot(contains(SystemDevices.followed)));
        expect(track.deviceId, 'own');
        ends(async, h);
      });
    });

    test('while a pick opens the calls have the one before, and the list can say which is opening', () {
      fakeAsync((async) {
        final (:h, :id, :pc, :system, :devices) = call(async);
        system.gate = Completer<void>();
        var told = 0;
        final sub = devices.inUseChanges.listen((_) => told++);
        devices.choose(microphone: headset, speaker: null);
        async.flushMicrotasks();
        expect((devices.microphoneInUse, devices.microphoneOpening), ('own', 'headset'));
        expect(devices.microphoneShown, (inUse: null, moving: true, to: 'headset'));
        system.gate!.complete();
        async.flushMicrotasks();
        expect((devices.microphoneInUse, devices.microphoneOpening), ('headset', null));
        expect(devices.microphoneShown.inUse, 'headset');
        // Back to the default: the headset is in use until then
        system.gate = Completer<void>();
        devices.choose(microphone: null, speaker: null);
        async.flushMicrotasks();
        expect(devices.microphoneShown, (inUse: 'headset', moving: true, to: null));
        system.gate!.complete();
        async.flushMicrotasks();
        expect(devices.microphoneShown, (inUse: null, moving: false, to: null));
        expect(told, greaterThanOrEqualTo(2));
        unawaited(sub.cancel());
        ends(async, h);
      });
    });

    test('one that cannot be taken leaves the call on what works', () {
      fakeAsync((async) {
        final (:h, :id, :pc, :system, :devices) = call(async);
        system.refused = {'headset', 'headphones'};
        devices.choose(microphone: headset, speaker: headphones);
        async.flushMicrotasks();
        expect(pc.attachedTrack!.deviceId, 'own');
        expect(system.used.last, 'speakers');
        ends(async, h);
      });
    });

    test('an emergency call does not wait for a system that lists no devices', () {
      fakeAsync((async) {
        final (:h, :id, :pc, :system, :devices) =
            call(async, microphone: headset, number: '112', before: (system) => system.hangs = true);
        expect(pc.attachedTrack, isNotNull);
        ends(async, h);
      });
    });
  });

  test('of a Bluetooth headset that Windows lists twice only the one for calls, under its own name', () {
    const music = CallDevice('music', 'Headphones (Jabra Evolve2 65 Stereo)');
    const calls = CallDevice('calls', 'Headset (Jabra Evolve2 65 Hands-Free AG Audio)');
    const other = CallDevice('usb', 'Speakers (USB Stereo Adapter)');
    expect(forCalls([music, calls, other]), const [CallDevice('calls', 'Jabra Evolve2 65'), other]);
    expect(forCalls([music]), const [CallDevice('music', 'Jabra Evolve2 65')]);
    expect(findDevice([music, other], const CallDevice('old', 'Speakers (USB Stereo Adapter)')), other);
    expect(findDevice([music], other), isNull);
  });

  group('a microphone lost during a call (#1259)', () {
    RtcStatEntry capture(LocalAudioTrack track, double seconds) => RtcStatEntry(
          id: 'source-${track.id}',
          type: 'media-source',
          values: <String, Object?>{
            'kind': 'audio',
            'trackIdentifier': track.id,
            'totalSamplesDuration': seconds,
          },
        );

    ({_TestHarness h, String id, FakePeerConnection pc}) call(
      FakeAsync async, {
      FakeMicrophoneWatch? watch,
    }) {
      final h = _TestHarness(
        clock: () => async.getClock(DateTime.utc(2026, 12, 12, 10, 0)).now(),
        microphoneWatch: watch,
      );
      unawaited(h.engine.start());
      async.flushMicrotasks();
      h.server.outgoingInviteStatus = 200;
      h.server.outgoingInviteReason = 'OK';
      late String id;
      unawaited(h.engine.dial('201').then((v) => id = v));
      async.flushMicrotasks();
      final pc = h.media.createdPeers.last;
      expect(h.engine.state.callById(id)!.state, CallState.answered);
      expect(pc.attachedTrack, isNotNull);
      return (h: h, id: id, pc: pc);
    }

    test('a computer\'s microphone that stops capturing: the call says so, and has it back when it captures again', () {
      fakeAsync((async) {
        final (:h, :id, :pc) = call(async, watch: FakeMicrophoneWatch());
        final first = h.media.openedTracks.last;

        // It captures, then stops: two silent samples are not enough.
        pc.nextStats = <RtcStatEntry>[capture(first, 1.0)];
        async.elapse(const Duration(seconds: 2));
        async.elapse(const Duration(seconds: 4));
        expect(h.engine.state.callById(id)!.microphoneMissing, isFalse);

        // The third is: the call goes on, without it, and says so.
        async.elapse(const Duration(seconds: 2));
        var snap = h.engine.state.callById(id)!;
        expect(snap.isLive, isTrue);
        expect(snap.microphoneMissing, isTrue);
        expect(pc.attachedTrack, isNull);
        expect(first.disposed, isTrue);

        // The engine opens it again by itself; still silent, still said.
        async.elapse(const Duration(seconds: 2));
        final second = h.media.openedTracks.last;
        expect(second, isNot(same(first)));
        expect(pc.attachedTrack, same(second));
        pc.nextStats = <RtcStatEntry>[capture(second, 0)];
        async.elapse(const Duration(seconds: 4));
        expect(h.engine.state.callById(id)!.microphoneMissing, isTrue);

        // Opened again after it stayed silent; this one captures.
        async.elapse(const Duration(seconds: 2));
        final third = h.media.openedTracks.last;
        expect(third, isNot(same(second)));
        expect(second.disposed, isTrue);
        pc.nextStats = <RtcStatEntry>[capture(third, 0.4)];
        async.elapse(const Duration(seconds: 2));
        snap = h.engine.state.callById(id)!;
        expect(snap.microphoneMissing, isFalse);
        expect(pc.attachedTrack, same(third));

        // Back, and capturing: no more opening.
        final opened = h.media.openedTracks.length;
        for (var i = 1; i <= 5; i++) {
          pc.nextStats = <RtcStatEntry>[capture(third, 0.4 + 2.0 * i)];
          async.elapse(const Duration(seconds: 2));
        }
        expect(h.media.openedTracks.length, opened);
        expect(h.engine.state.callById(id)!.microphoneMissing, isFalse);

        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test('the microphones are watched only while a call is live', () {
      fakeAsync((async) {
        final watch = FakeMicrophoneWatch(<String>['headset']);
        final h = _TestHarness(clock: () => async.getClock(DateTime.utc(2026, 12, 12, 10, 0)).now(), microphoneWatch: watch);
        unawaited(h.engine.start());
        async.flushMicrotasks();
        expect(watch.listened, isFalse, reason: 'no call yet');

        h.server.outgoingInviteStatus = 200;
        h.server.outgoingInviteReason = 'OK';
        late String id;
        unawaited(h.engine.dial('201').then((v) => id = v));
        async.flushMicrotasks();
        expect(watch.listened, isTrue);

        unawaited(h.engine.hangup(id));
        async.elapse(const Duration(seconds: 5));
        expect(watch.listened, isFalse, reason: 'the call is over');

        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test('the only microphone unplugged: the call says so; plugged in again, the call takes it', () {
      fakeAsync((async) {
        final watch = FakeMicrophoneWatch(<String>['headset']);
        final (:h, :id, :pc) = call(async, watch: watch);
        final first = h.media.openedTracks.last;

        watch.set(<String>[]);
        async.flushMicrotasks();
        expect(h.engine.state.callById(id)!.microphoneMissing, isTrue);
        expect(pc.attachedTrack, isNull);
        expect(first.disposed, isTrue);

        // Nothing to open while the system lists none.
        final opened = h.media.openedTracks.length;
        async.elapse(const Duration(seconds: 10));
        expect(h.media.openedTracks.length, opened);
        expect(h.engine.state.callById(id)!.microphoneMissing, isTrue);

        watch.set(<String>['headset']);
        async.flushMicrotasks();
        final back = h.media.openedTracks.last;
        expect(back, isNot(same(first)));
        expect(pc.attachedTrack, same(back));
        pc.nextStats = <RtcStatEntry>[capture(back, 0.3)];
        async.elapse(const Duration(seconds: 2));
        expect(h.engine.state.callById(id)!.microphoneMissing, isFalse);

        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test('unmuted after a long mute, a first flat sample is no lost microphone', () {
      fakeAsync((async) {
        final (:h, :id, :pc) = call(async, watch: FakeMicrophoneWatch());
        final mic = h.media.openedTracks.last;
        pc.nextStats = <RtcStatEntry>[capture(mic, 1.0)];
        async.elapse(const Duration(seconds: 2));
        unawaited(h.engine.setMuted(muted: true));
        async.flushMicrotasks();
        // Muted for a minute: the capture stands still, as it should.
        async.elapse(const Duration(minutes: 1));
        unawaited(h.engine.setMuted(muted: false));
        async.flushMicrotasks();
        async.elapse(const Duration(seconds: 2));
        expect(h.engine.state.callById(id)!.microphoneMissing, isFalse);
        expect(pc.attachedTrack, same(mic));
        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test('resumed after the person\'s hold, a first flat sample is no lost microphone', () {
      fakeAsync((async) {
        final (:h, :id, :pc) = call(async, watch: FakeMicrophoneWatch());
        final mic = h.media.openedTracks.last;
        pc.nextStats = <RtcStatEntry>[capture(mic, 1.0)];
        async.elapse(const Duration(seconds: 2));
        // Two flat samples before the hold (a moment the device lagged).
        async.elapse(const Duration(seconds: 4));
        unawaited(h.engine.hold(id));
        async.flushMicrotasks();
        async.elapse(const Duration(minutes: 1));
        unawaited(h.engine.resume(id));
        async.flushMicrotasks();
        async.elapse(const Duration(seconds: 2));
        expect(h.engine.state.callById(id)!.microphoneMissing, isFalse);
        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test('resumed after the other side\'s hold, a first flat sample is no lost microphone', () {
      fakeAsync((async) {
        final (:h, :id, :pc) = call(async, watch: FakeMicrophoneWatch());
        final mic = h.media.openedTracks.last;
        pc.nextStats = <RtcStatEntry>[capture(mic, 1.0)];
        async.elapse(const Duration(seconds: 2));
        // Two flat samples before the hold (a moment the device lagged).
        async.elapse(const Duration(seconds: 4));
        unawaited(h.server.sendRemoteReInvite(id, direction: SdpDirection.sendonly));
        async.flushMicrotasks();
        expect(h.engine.state.callById(id)!.remoteHold, isTrue);
        // Receive-only for a minute: the sender's count stands still.
        async.elapse(const Duration(minutes: 1));
        unawaited(h.server.sendRemoteReInvite(id, direction: SdpDirection.sendrecv));
        async.flushMicrotasks();
        async.elapse(const Duration(seconds: 2));
        expect(h.engine.state.callById(id)!.microphoneMissing, isFalse);
        expect(pc.attachedTrack, same(mic));
        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test('the system\'s microphone taken when the one in use goes: the call says its name', () {
      fakeAsync((async) {
        final watch = FakeMicrophoneWatch(<String>['headset', 'webcam'])
          ..names = <String, String>{'headset': 'Jabra Evolve2 65', 'webcam': 'Logitech C920'};
        final (:h, :id, :pc) = call(async, watch: watch);
        expect(h.engine.state.callById(id)!.microphoneChangedTo, isNull);
        watch.set(<String>['webcam']);
        async.flushMicrotasks();
        expect(pc.attachedTrack!.deviceId, 'webcam');
        expect(h.engine.state.callById(id)!.microphoneChangedTo, 'Logitech C920');
        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test('a lost microphone stays said until its successor is heard: one poll without a capture report changes nothing', () {
      fakeAsync((async) {
        final watch = FakeMicrophoneWatch(<String>['headset']);
        final (:h, :id, :pc) = call(async, watch: watch);
        watch.set(<String>[]);
        async.flushMicrotasks();
        watch.set(<String>['headset']);
        async.flushMicrotasks();
        final back = h.media.openedTracks.last;
        expect(pc.attachedTrack, same(back));
        pc.nextStats = <RtcStatEntry>[];
        async.elapse(const Duration(seconds: 2));
        expect(h.engine.state.callById(id)!.microphoneMissing, isTrue, reason: 'nothing says it captures');
        pc.nextStats = <RtcStatEntry>[capture(back, 0.4)];
        async.elapse(const Duration(seconds: 2));
        expect(h.engine.state.callById(id)!.microphoneMissing, isFalse);
        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test('a new microphone the call does not take: it keeps the one it had', () {
      fakeAsync((async) {
        final watch = FakeMicrophoneWatch(<String>['headset', 'webcam']);
        final (:h, :id, :pc) = call(async, watch: watch);
        final first = h.media.openedTracks.last;
        pc.refuseTrack = true;
        watch.set(<String>['webcam']);
        async.flushMicrotasks();
        final refused = h.media.openedTracks.last;
        expect(refused, isNot(same(first)));
        expect(refused.disposed, isTrue);
        expect(first.disposed, isFalse);
        expect(pc.attachedTrack, same(first));
        expect(h.engine.state.callById(id)!.microphoneChangedTo, isNull);
        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test('an emergency call that loses its microphone stays connected, not held, and takes it back', () {
      fakeAsync((async) {
        final watch = FakeMicrophoneWatch(<String>['headset']);
        final h = _TestHarness(
          clock: () => async.getClock(DateTime.utc(2026, 12, 12, 10, 0)).now(),
          microphoneWatch: watch,
        );
        unawaited(h.engine.start());
        async.flushMicrotasks();
        h.server.outgoingInviteStatus = 200;
        h.server.outgoingInviteReason = 'OK';
        late String id;
        unawaited(h.engine.dial('112', microphoneOptional: true).then((v) => id = v));
        async.flushMicrotasks();
        final pc = h.media.createdPeers.last;
        expect(h.engine.state.callById(id)!.state, CallState.answered);
        watch.set(<String>[]);
        async.flushMicrotasks();
        async.elapse(const Duration(seconds: 30));
        watch.set(<String>['headset']);
        async.flushMicrotasks();
        final snap = h.engine.state.callById(id)!;
        expect(snap.state, CallState.answered);
        expect(snap.localHold, isFalse);
        expect(h.server.byeCount, 0, reason: 'never ended by any of this');
        expect(pc.attachedTrack, same(h.media.openedTracks.last));
        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    for (final hadTrack in [true, false]) {
      test('a microphone still opening when the last call ends is closed, not kept'
          '${hadTrack ? '' : ' (the retry began with none)'}', () {
        fakeAsync((async) {
          final watch = FakeMicrophoneWatch(<String>['headset', 'webcam']);
          final (:h, :id, :pc) = call(async, watch: watch);
          if (!hadTrack) {
            watch.set(<String>[]);
            async.flushMicrotasks();
            expect(h.engine.state.callById(id)!.microphoneMissing, isTrue);
          }
          // The system's open waits (a prompt, a slow device) past the hang-up.
          h.media.microphoneGate = Completer<void>();
          watch.set(<String>['webcam']);
          async.flushMicrotasks();
          unawaited(h.engine.hangup(id));
          async.elapse(const Duration(seconds: 5));
          h.media.microphoneGate!.complete();
          h.media.microphoneGate = null;
          async.flushMicrotasks();
          async.elapse(const Duration(seconds: 5));
          expect(h.media.openedTracks.every((t) => t.disposed), isTrue, reason: 'no capture open between calls');
          unawaited(h.dispose());
          async.flushMicrotasks();
        });
      });
    }

    test('the headset unplugged with the laptop\'s microphone left: the call goes on with that one', () {
      fakeAsync((async) {
        final watch = FakeMicrophoneWatch(<String>['headset', 'laptop']);
        final (:h, :id, :pc) = call(async, watch: watch);
        final first = h.media.openedTracks.last;
        expect(first.deviceId, 'headset');

        watch.set(<String>['laptop']);
        async.flushMicrotasks();
        final next = h.media.openedTracks.last;
        expect(next.deviceId, 'laptop');
        expect(pc.attachedTrack, same(next));
        expect(first.disposed, isTrue);
        expect(h.engine.state.callById(id)!.microphoneMissing, isFalse);

        // Another device coming changes nothing.
        watch.set(<String>['laptop', 'webcam']);
        async.flushMicrotasks();
        expect(h.media.openedTracks.last, same(next));

        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test('a reconnected headset stays muted and can be unmuted before it captures', () {
      fakeAsync((async) {
        final watch = FakeMicrophoneWatch(<String>['headset']);
        final (:h, :id, :pc) = call(async, watch: watch);
        unawaited(h.engine.setMuted(muted: true));
        async.flushMicrotasks();

        for (var i = 0; i < 2; i++) {
          watch.set(<String>[]);
          async.flushMicrotasks();
          expect(h.engine.state.callById(id)!.microphoneMissing, isTrue);
          watch.set(<String>['headset']);
          async.flushMicrotasks();
          expect(h.engine.state.callById(id)!.microphoneMissing, isFalse);
          expect(h.engine.state.muted, isTrue);
          expect(pc.attachedTrack!.enabled, isFalse);
        }

        unawaited(h.engine.setMuted(muted: false));
        async.flushMicrotasks();
        expect(pc.attachedTrack!.enabled, isTrue);
        expect(h.engine.state.callById(id)!.microphoneMissing, isTrue);
        pc.nextStats = <RtcStatEntry>[capture(pc.attachedTrack!, 0.4)];
        async.elapse(const Duration(seconds: 2));
        expect(h.engine.state.callById(id)!.microphoneMissing, isFalse);

        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test('muted, a silent microphone is not a lost one', () {
      fakeAsync((async) {
        final (:h, :id, :pc) = call(async, watch: FakeMicrophoneWatch());
        final mic = h.media.openedTracks.last;
        pc.nextStats = <RtcStatEntry>[capture(mic, 1.0)];
        async.elapse(const Duration(seconds: 2));
        unawaited(h.engine.setMuted(muted: true));
        async.elapse(const Duration(seconds: 20));
        expect(h.engine.state.callById(id)!.microphoneMissing, isFalse);
        expect(pc.attachedTrack, same(mic));

        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test('a phone does not watch its microphone: silence changes nothing', () {
      fakeAsync((async) {
        final (:h, :id, :pc) = call(async);
        final mic = h.media.openedTracks.last;
        pc.nextStats = <RtcStatEntry>[capture(mic, 1.0)];
        async.elapse(const Duration(seconds: 30));
        expect(h.engine.state.callById(id)!.microphoneMissing, isFalse);
        expect(pc.attachedTrack, same(mic));

        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });

    test('noise suppression switched while the microphone cannot open: the call keeps the one it has', () {
      fakeAsync((async) {
        final (:h, :id, :pc) = call(async);
        final mic = h.media.openedTracks.last;
        h.media.failMicrophone = true;
        Object? error;
        unawaited(
          h.engine
              .setNoiseSuppression(enabled: false)
              .catchError((Object e) => error = e),
        );
        async.flushMicrotasks();
        expect(error, isNull);
        expect(pc.attachedTrack, same(mic));
        expect(mic.disposed, isFalse);
        expect(h.engine.state.callById(id)!.isLive, isTrue);

        unawaited(h.dispose());
        async.flushMicrotasks();
      });
    });
  });
}
