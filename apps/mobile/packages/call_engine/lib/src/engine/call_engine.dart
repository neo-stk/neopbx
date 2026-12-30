import 'dart:async';
import 'dart:math';

import '../connectivity/connectivity_monitor.dart';
import '../media/audio_hooks.dart';
import '../media/media_engine.dart';
import '../media/quality_stats.dart';
import '../media/sdp.dart';
import '../models/audio_route.dart';
import '../models/call_engine_state.dart';
import '../models/call_snapshot.dart';
import '../models/call_state.dart';
import '../models/call_statistics.dart';
import '../models/credentials.dart';
import '../models/errors.dart';
import '../models/ice_server.dart';
import '../models/network_status.dart';
import '../sip/io_sip_socket.dart';
import '../sip/late_sockets.dart';
import '../sip/sip_client.dart';
import '../sip/sip_socket.dart';
import '../sip/sip_ua.dart';
import 'call_match.dart';
import 'dial_target.dart';
import 'end_reason.dart';

/// Configuration and injected ports for [CallEngine].
class CallEngineConfig {
  CallEngineConfig({
    required this.socketBase,
    required this.credentialProvider,
    required this.mediaEngine,
    this.socketConnector,
    this.userAgentFactory,
    List<IceServer> iceServers = const <IceServer>[],
    this.iceServerProvider,
    this.connectivityMonitor = const StaticConnectivityMonitor(),
    AudioRouteController? audioRouteController,
    NoiseSuppressionController? noiseSuppressionController,
    this.mergeDelegate,
    this.mayComeBack,
    this.audioCaptureConfig = const AudioCaptureConfig(),
    this.registerExpires = const Duration(seconds: 300),
    this.keepAliveInterval = const Duration(seconds: 25),
    this.reconnectMin = const Duration(seconds: 1),
    this.reconnectMax = const Duration(seconds: 30),
    this.recoveryTimeout = const Duration(seconds: 30),
    this.maxIceRestartAttempts = 3,
    this.statisticsInterval = const Duration(seconds: 2),
    this.microphoneStallPolls = 3,
    this.microphoneRetryEvery = const Duration(seconds: 2),
    this.microphoneRetryFor = const Duration(minutes: 2),
    this.endedCallRetention = const Duration(seconds: 5),
    this.refetchCredentialsAfterFailures = 2,
    this.iceGatheringTimeout = const Duration(seconds: 3),
    this.userAgent = 'NeoPBX mobile',
    this.restartGrace = const Duration(seconds: 30),
    this.random,
    DateTime Function()? clock,
  })  : iceServers = List<IceServer>.unmodifiable(iceServers),
        audioRouteController =
            audioRouteController ?? NoopAudioRouteController(),
        noiseSuppressionController = noiseSuppressionController ??
            DefaultNoiseSuppressionController(
              initialEnabled: audioCaptureConfig.noiseSuppression,
            ),
        clock = clock ?? _utcNow;

  /// Base WebSocket URL of the NeoPBX server (`wss://pbx.example.com`).
  final Uri socketBase;

  /// Fetches and renews short-lived device SIP credentials.
  final CredentialProvider credentialProvider;

  /// Creates peer connections and opens the microphone.
  final MediaEngine mediaEngine;

  /// Opens SIP WebSockets; defaults to [IoSipSocket.connect].
  final SipSocketConnector? socketConnector;

  /// Optional custom SIP UA factory; defaults to [SipClient].
  final SipUserAgentFactory? userAgentFactory;

  /// Initial STUN and TURN servers supplied by the app.
  final List<IceServer> iceServers;

  /// Optional provider to refresh STUN and TURN servers alongside credentials.
  final IceServerProvider? iceServerProvider;

  /// Feeds Wi-Fi, mobile data and offline transitions into the engine.
  final ConnectivityMonitor connectivityMonitor;

  /// Hook for routing audio (earpiece, speaker, Bluetooth, wired) and OS audio sessions.
  final AudioRouteController audioRouteController;

  /// Hook for switching on-device noise suppression on and off.
  final NoiseSuppressionController noiseSuppressionController;

  /// Optional server merge handler (`POST /api/calls/{id}/merge`) for three-way calls.
  final CallMergeDelegate? mergeDelegate;

  /// Whether the call [callId], which the person left for another one, may go
  /// on by itself now. [after] is the call that is over, null for one that
  /// could not be placed. Asked where other engines may have calls too: a
  /// call goes on by itself only when the person is in no other.
  final bool Function(String callId, {String? after})? mayComeBack;

  /// Audio capture constraints (echo cancellation, noise suppression, AGC).
  final AudioCaptureConfig audioCaptureConfig;

  final Duration registerExpires;
  final Duration keepAliveInterval;
  final Duration reconnectMin;
  final Duration reconnectMax;
  final Duration recoveryTimeout;
  final int maxIceRestartAttempts;
  final Duration statisticsInterval;

  /// Statistics samples in a row without captured sound after which a
  /// watched microphone counts as lost during a call (#1259).
  final int microphoneStallPolls;

  /// How often, and for how long, a call that lost its microphone opens it
  /// again by itself.
  final Duration microphoneRetryEvery;
  final Duration microphoneRetryFor;
  final Duration endedCallRetention;
  final int refetchCredentialsAfterFailures;
  final Duration iceGatheringTimeout;
  final String userAgent;

  /// How long the phone stays ready after the server said it goes away (a
  /// restart or an update): the SIP keeper holds Asterisk's side that long
  /// (#2311). Not registered again by then, it shows as reconnecting.
  final Duration restartGrace;

  /// The randomness of the SIP client (its tags, branches and retry
  /// jitter); a secure one when null. Tests pass a seeded one.
  final Random? random;
  final DateTime Function() clock;

  static DateTime _utcNow() => DateTime.now().toUtc();
}

const Map<int, CallEngineErrorCode> _fatalCloseErrors =
    <int, CallEngineErrorCode>{
  4000: CallEngineErrorCode.replaced,
  4401: CallEngineErrorCode.signedOut,
  4403: CallEngineErrorCode.deviceDisabled,
  4404: CallEngineErrorCode.deviceRemoved,
  1008: CallEngineErrorCode.server,
  1009: CallEngineErrorCode.server,
};

/// Signalling, media and call state engine for NeoPBX mobile apps.
///
/// Exposes immutable [CallEngineState] snapshots via [state] and [states].
/// Contains no UI, CallKit, ConnectionService or push code.
class CallEngine {
  CallEngine(this._config)
      : _iceServers = List<IceServer>.from(_config.iceServers),
        _noiseSuppressionEnabled = _config.noiseSuppressionController.isEnabled,
        _audioRoute = _config.audioRouteController.currentRoute,
        _lastNetwork = _config.connectivityMonitor.current {
    _state = _buildState();
  }

  final CallEngineConfig _config;

  final StreamController<CallEngineState> _stateController =
      StreamController<CallEngineState>.broadcast();
  final Map<String, _ManagedCall> _calls = <String, _ManagedCall>{};
  final List<String> _callOrder = <String>[];

  SipUserAgent? _ua;
  SipCredentials? _credentials;
  List<IceServer> _iceServers;
  LocalAudioTrack? _micTrack;
  Future<LocalAudioTrack>? _openingMic;

  RegistrationState _registration = RegistrationState.off;
  CallEngineErrorCode? _error;
  String? _activeCallId;

  /// What the person turned to last: a call, or a dial until its call is
  /// there (a [Completer] that ends with it). Dial, answer, resume and switch wait for others; after that they
  /// take the microphone only while nothing came after them.
  Object? _turnedTo;
  bool _muted = false;
  bool _noiseSuppressionEnabled;
  AudioRoute _audioRoute;
  bool _audioActive = false;

  bool _started = false;
  bool _disposed = false;
  // The handshakes this engine's SIP clients left behind (#1295)
  final LateSockets _lateSockets = LateSockets();
  bool _everConnected = false;
  bool _refetchingCredentials = false;
  int _generation = 0;
  int _consecutiveFailures = 0;

  NetworkStatus _lastNetwork;
  StreamSubscription<NetworkStatus>? _connectivitySub;
  StreamSubscription<AudioRoute>? _routeSub;
  StreamSubscription<void>? _micWatchSub;

  // The microphone's capture as the statistics show it (#1259).
  String? _captureTrack;
  double? _capturedSeconds;
  bool _captureSeen = false;
  int _captureStalls = 0;
  Timer? _micRetryTimer;
  Timer? _captureStart;
  int _micRetryTicksLeft = 0;
  bool _recoveringMic = false;

  /// Counts the times the microphone was let go with the last call: a
  /// retry or a switch started before then opens nothing for the next one.
  int _micGeneration = 0;

  /// The device of the microphone a loss took away, to tell a different
  /// one taken back.
  String? _lostDevice;

  Timer? _credentialRefreshTimer;
  Timer? _credentialRetryTimer;
  Timer? _statisticsTimer;
  // Runs while the server restarts: the phone stays ready meanwhile (#2311)
  Timer? _restartGraceTimer;
  bool get _restarting => _restartGraceTimer?.isActive ?? false;

  final StreamController<({SipStep step, int ms, int? status})>
      _stepController =
      StreamController<({SipStep step, int ms, int? status})>.broadcast(
    sync: true,
  );

  final StreamController<({String callId, SipDelivery what})> _deliveries =
      StreamController<({String callId, SipDelivery what})>.broadcast(
    sync: true,
  );

  /// What became of a call's hang-up or answer that could not go out at
  /// once (#2324), and of its INVITE, by the call's SIP Call-ID.
  Stream<({String callId, SipDelivery what})> get deliveries =>
      _deliveries.stream;

  /// Whether a hang-up waits for a socket: the engine must not stop then
  /// unless it has to (#2324).
  bool get hasPendingHangups => (_ua?.pendingHangups ?? 0) > 0;

  final StreamController<bool> _pendingHangupChanges =
      StreamController<bool>.broadcast(sync: true);

  /// [hasPendingHangups] each time it changes.
  Stream<bool> get pendingHangupChanges => _pendingHangupChanges.stream;

  /// Waits at most [limit] for the waiting hang-ups to go out: true when
  /// none waits any more.
  Future<bool> sendPendingHangups(Duration limit) =>
      _ua?.sendPendingHangups(limit) ?? Future<bool>.value(true);

  final List<Completer<bool>> _placeableWaiters = <Completer<bool>>[];

  void _settlePlaceable() {
    if (!canPlaceCalls) return;
    final waiters = List<Completer<bool>>.of(_placeableWaiters);
    _placeableWaiters.clear();
    for (final w in waiters) {
      if (!w.isCompleted) w.complete(true);
    }
  }

  /// True as soon as a call can go out ([canPlaceCalls]), false when that
  /// does not happen within [limit]: an emergency call waits for a system in
  /// a server's restart the moment its socket is back (#2311).
  Future<bool> whenPlaceable(Duration limit) {
    if (canPlaceCalls) return Future<bool>.value(true);
    final waiter = Completer<bool>();
    _placeableWaiters.add(waiter);
    return waiter.future.timeout(limit, onTimeout: () {
      _placeableWaiters.remove(waiter);
      return false;
    });
  }

  /// Whether a call can go out now: registered, and not in a server's
  /// restart with the socket still down (#2311).
  bool get canPlaceCalls =>
      _registration == RegistrationState.registered &&
      (!_restarting || (_ua?.isConnected ?? false));

  /// Each step of a SIP socket's start, for the log: where a connect or a
  /// registration stalled, and the server's restarts (#2311).
  Stream<({SipStep step, int ms, int? status})> get sipSteps =>
      _stepController.stream;

  late CallEngineState _state;

  /// Current immutable state snapshot.
  CallEngineState get state => _state;

  /// Broadcast stream emitting every state transition.
  Stream<CallEngineState> get states => _stateController.stream;

  /// Emits [state] immediately, then every subsequent [CallEngineState].
  Stream<CallEngineState> watchState() async* {
    yield _state;
    yield* _stateController.stream;
  }

  /// Replaces the STUN and TURN servers used for subsequent calls.
  void setIceServers(List<IceServer> servers) {
    _iceServers = List<IceServer>.from(servers);
  }

  /// Starts credential fetch, SIP WebSocket connection and registration.
  Future<void> start() async {
    _ensureNotDisposed();
    if (_started) {
      return;
    }
    if (_parting) {
      _startAfterEmergency = true;
      return;
    }
    _started = true;
    _error = null;
    _lastNetwork = _config.connectivityMonitor.current;
    _connectivitySub =
        _config.connectivityMonitor.changes.listen(_handleNetworkChange);
    _routeSub = _config.audioRouteController.routeChanges.listen((route) {
      if (_audioRoute != route) {
        _audioRoute = route;
        _emit();
      }
    });
    await _connect();
  }

  /// Ends live calls, unregisters cleanly and closes the SIP WebSocket.
  Future<void> stop() async {
    if (!_started && _registration == RegistrationState.off) {
      return;
    }
    _started = false;
    _startAfterEmergency = false;
    _cancelExternalSubscriptions();
    await _teardown(endLiveCalls: true);
    _setRegistration(RegistrationState.off, clearError: true);
  }

  /// Stops the engine and closes its state stream permanently.
  Future<void> dispose() async {
    if (_disposed) {
      return;
    }
    _disposed = true;
    for (final call in _calls.values) {
      call.recoveryTimer?.cancel();
      call.recoveryTimer = null;
      call.retentionTimer?.cancel();
      call.retentionTimer = null;
      call.holdTimer?.cancel();
      call.holdTimer = null;
    }
    await stop();
    _lateSockets.dispose();
    await _stateController.close();
    await _stepController.close();
    await _deliveries.close();
    await _pendingHangupChanges.close();
  }

  // ---- Calling controls ----------------------------------------------------

  /// Places an outgoing call to [input] and returns its call ID.
  ///
  /// With [microphoneOptional] (an emergency number) the call goes on when
  /// the microphone cannot be opened: the other side still gets the
  /// caller's number and hears silence, the snapshot says
  /// `microphoneMissing`, and [retryMicrophone] tries again. Such a call goes
  /// out at once: the others are put aside when it is on its way, whatever
  /// the server answers to that. When it can't go out they stay as they are.
  /// Any other call goes out after the holds of the others.
  ///
  /// Throws [ArgumentError] if [input] is not a dialable number, or
  /// [CallEngineException] when not registered.
  ///
  /// [waitForSocket] false (an emergency call): during a server's restart a
  /// call whose socket is down fails at once instead of waiting for it, so
  /// the caller is told at once (#2311).
  Future<String> dial(
    String input, {
    bool microphoneOptional = false,
    bool waitForSocket = true,
  }) async {
    _ensureNotDisposed();
    final target = dialTarget(input);
    if (target == null) {
      throw ArgumentError.value(input, 'input', 'Not a dialable number');
    }
    final ua = _ua;
    if (ua == null || _registration != RegistrationState.registered) {
      throw const CallEngineException(
        CallEngineErrorCode.network,
        'Call engine is not registered',
      );
    }

    final before = _turnedTo;
    final turn = Completer<void>();
    final left = <_ManagedCall>[];
    _turnedTo = turn;
    try {
      return await _place(
        ua,
        target,
        turn: turn,
        left: left,
        microphoneOptional: microphoneOptional,
        waitForSocket: waitForSocket,
      );
    } catch (_) {
      // Nothing came of it: the person is back where they were
      if (identical(_turnedTo, turn)) {
        _turnedTo = before;
        await _backToDials(may: _mayComeBack);
        unawaited(_backToConversation(left));
      }
      rethrow;
    } finally {
      turn.complete();
    }
  }

  Future<String> _place(
    SipUserAgent ua,
    String target, {
    required Completer<void> turn,
    required List<_ManagedCall> left,
    required bool microphoneOptional,
    required bool waitForSocket,
  }) async {
    // An emergency call has one time for every search for an address, the one
    // before the first INVITE included
    final limit = microphoneOptional ? _Limit(_addressWait) : null;
    if (!microphoneOptional) {
      left.addAll(await _holdOthers(exceptId: null, turnedTo: turn));
    }

    final pc = await _config.mediaEngine.createPeerConnection(
      iceServers: _iceServers,
      iceGatheringTimeout: _config.iceGatheringTimeout,
    );
    await pc.addAudioTransceiver();

    final String offer;
    try {
      offer = await pc.createOffer(until: limit?.over);
    } catch (e) {
      await pc.close();
      rethrow;
    }

    if (_disposed ||
        !_started ||
        !identical(_ua, ua) ||
        _registration != RegistrationState.registered) {
      await pc.close();
      throw const CallEngineException(
        CallEngineErrorCode.network,
        'Call engine disconnected before INVITE could be sent',
      );
    }

    if (!waitForSocket && !ua.isConnected) {
      await pc.close();
      throw const CallEngineException(
        CallEngineErrorCode.network,
        'The socket is down: the call does not wait for it',
      );
    }

    _ManagedCall? call;
    void placed(SipCallSession session) {
      final created = _registerCall(
        session: session,
        initialState: CallState.dialing,
        peerConnection: pc,
        fallbackNumber: target,
      )
        ..microphoneOptional = microphoneOptional
        // Whoever muted an ordinary call is still heard by the service
        ..mutedAlone = microphoneOptional ? false : null
        ..leftForIt = left
        ..addressLimit = limit
        ..offer = offer;
      call = created;
      if (microphoneOptional || identical(_turnedTo, turn)) {
        _turnedTo = created;
        _activeCallId = created.id;
      } else {
        // The person went on to another call while this one was being placed
        created.putAside = true;
      }
    }

    final SipCallSession session;
    try {
      session = await ua.invite(target, offer, onCreated: placed);
    } catch (e) {
      if (call != null) {
        _calls.remove(call!.id);
        _callOrder.remove(call!.id);
        if (_activeCallId == call!.id) {
          _activeCallId = null;
        }
        if (identical(_turnedTo, call)) {
          _turnedTo = turn;
        }
      }
      await pc.close();
      // Every failure to place a call is one the app handles: never a SIP
      // client's own exception (#2311)
      if (e is CallEngineException) rethrow;
      throw CallEngineException(
        CallEngineErrorCode.network,
        'The call could not be placed: $e',
      );
    }

    if (call == null) {
      placed(session);
    }
    if (!call!.isEnded && identical(_turnedTo, call)) {
      _activeCallId = call!.id;
    }
    _emit();
    if (microphoneOptional) {
      _putOthersAside(call!);
    }
    return call!.id;
  }

  /// Answers a ringing incoming call; holds any currently active call.
  Future<void> answer(String callId) async {
    _ensureNotDisposed();
    final call = _requireLiveCall(callId);
    if (call.state != CallState.ringingIn || call.answering) {
      return;
    }
    call.answering = true;
    _turnedTo = call;

    LocalAudioTrack mic;
    try {
      mic = await _ensureMicrophone();
    } on CallEngineException {
      call.answering = false;
      if (!call.isEnded) {
        await _finishCall(call, CallEndReason.microphoneError);
        unawaited(call.session.hangup(rejectStatusCode: 480));
      }
      rethrow;
    }

    if (call.isEnded || !_started || _disposed) {
      call.answering = false;
      await _releaseAudioIfIdle();
      return;
    }

    await _ensureAudioActivated();
    await _holdOthers(exceptId: call.id, turnedTo: call);

    if (call.isEnded || !_started || _disposed) {
      call.answering = false;
      await _releaseAudioIfIdle();
      return;
    }

    final pc = await _config.mediaEngine.createPeerConnection(
      iceServers: _iceServers,
      iceGatheringTimeout: _config.iceGatheringTimeout,
    );
    if (call.isEnded || !_started || _disposed) {
      call.answering = false;
      await pc.close();
      await _releaseAudioIfIdle();
      return;
    }
    await call.attachPeerConnection(
      pc,
      onIceChange: (s) => _onIceStateChanged(call, s),
    );

    try {
      final remoteOffer = call.session.initialRemoteSdp;
      if (remoteOffer == null || remoteOffer.isEmpty) {
        throw const CallEngineException(
          CallEngineErrorCode.server,
          'Incoming INVITE has no SDP offer',
        );
      }
      await pc.setRemoteOffer(remoteOffer);
      await _give(call, pc, mic);
      await pc.setRemoteAudioEnabled(enabled: true);
      final answerSdp = await pc.createAnswer(direction: SdpDirection.sendrecv);
      if (!identical(_turnedTo, call)) {
        // The person went on to another call meanwhile
        await _leave(call);
      }
      if (call.isEnded || !_started || _disposed) {
        call.answering = false;
        await call.closePeerConnection();
        await _releaseAudioIfIdle();
        return;
      }
      call.answering = false;
      call.state = CallState.connecting;
      if (!call.putAside) {
        _activeCallId = call.id;
      }
      _emit();
      await call.session.answer(answerSdp);
    } catch (e) {
      call.answering = false;
      if (!call.isEnded) {
        await _finishCall(call, CallEndReason.failed, sipStatusCode: 500);
        unawaited(call.session.hangup(rejectStatusCode: 500));
        // The answer could not go out: never shown as connected (#2324)
        _throwIfConnectionLost(e, 'The answer did not reach the server');
        rethrow;
      }
      // The call ended while it was being answered (cancelled, answered
      // elsewhere): its peer connection is closed, which is why this failed.
      await call.closePeerConnection();
      await _releaseAudioIfIdle();
    }
  }

  /// Declines a ringing incoming call with SIP [statusCode] (default `603 Decline`).
  ///
  /// Pass `statusCode: 486, reasonPhrase: 'Busy Here'` when rejecting a second
  /// incoming call locally (call waiting off) so other devices stay ringing.
  /// [endReason] says why it ended when nobody here refused it.
  Future<void> decline(
    String callId, {
    int statusCode = 603,
    String reasonPhrase = 'Decline',
    CallEndReason? endReason,
  }) async {
    _ensureNotDisposed();
    final call = _requireLiveCall(callId);
    if (call.state != CallState.ringingIn) {
      return;
    }
    final reason = endReason ??
        (statusCode == 486 ? CallEndReason.busy : CallEndReason.declined);
    await _finishCall(call, reason, sipStatusCode: statusCode);
    await call.session.hangup(
      rejectStatusCode: statusCode,
      rejectReason: reasonPhrase,
    );
  }

  /// Cancels a dialling/ringing outgoing call, declines an incoming call, or hangs up.
  Future<void> hangup(String callId) async {
    _ensureNotDisposed();
    final call = _requireLiveCall(callId);
    await call.session.hangup();
    await _finishCall(call, CallEndReason.localHangup);
  }

  /// The call [callId] is an emergency call: another one that is dialled,
  /// answered or resumed no longer puts it on hold.
  void keepUp(String callId) => _calls[callId]?.keptUp = true;

  /// Puts a talking call on hold via an in-dialog re-INVITE (`sendonly`/`inactive`).
  ///
  /// When the server refuses it, the call goes on as before and this throws.
  /// With [forAnotherCall] the person talks in another call now: this one
  /// stays on hold here, without microphone and sound, whatever the server
  /// answers. A refused hold is asked for again until it is taken. One that is
  /// not up yet goes on hold when it is. An emergency call goes on as it is
  /// beside another one.
  Future<void> hold(String callId, {bool forAnotherCall = false}) async {
    _ensureNotDisposed();
    final call = _requireLiveCall(callId);
    if (forAnotherCall && call.staysUp) {
      return;
    }
    if (identical(_turnedTo, call)) {
      _turnedTo = null;
    }
    if (!call.localHold &&
        call.state != CallState.answered &&
        call.state != CallState.heldByRemote) {
      if (forAnotherCall && call.state != CallState.ringingIn) {
        await _leave(call);
      }
      return;
    }
    if (forAnotherCall) {
      call.putAside = true;
    }
    if (call.localHold) {
      return;
    }
    final pc = call.peerConnection;
    if (pc == null) {
      return;
    }
    final previousState = call.state;
    call.localHold = true;
    await _silence(call, pc);

    try {
      await _sendHold(call, pc);
    } catch (e) {
      if (!call.isEnded && !call.localHold) {
        // Resumed while the hold was on its way
        return;
      }
      if (call.putAside) {
        _sendHoldAgain(call, pc);
        return;
      }
      if (!call.isEnded) {
        call.putAside = false;
        call.localHold = false;
        call.state = previousState;
        await _withdrawOffer(call, pc);
        await pc.setRemoteAudioEnabled(enabled: true);
        if (_micTrack != null) {
          await _give(call, pc, _micTrack);
        }
        _emit();
      }
      _throwIfConnectionLost(e, 'The hold did not reach the server');
      rethrow;
    }
  }

  /// No microphone and no sound here: the call is on hold.
  Future<void> _silence(_ManagedCall call, CallPeerConnection pc) async {
    call.state = CallState.heldByMe;
    await pc.setRemoteAudioEnabled(enabled: false);
    await pc.attachLocalTrack(null);
    _emit();
  }

  Future<void> _sendHold(_ManagedCall call, CallPeerConnection pc) {
    final sent = () async {
      final offer =
          await pc.createReInviteOffer(direction: _desiredOfferDirection(call));
      final answer = await call.session.sendReInvite(offer);
      call.holdTaken = true;
      // Resumed meanwhile, the call has another offer on its way
      if (!call.isEnded && call.localHold && answer.isNotEmpty) {
        await pc.setRemoteAnswer(answer);
      }
    }();
    call.holdUnderWay = sent.catchError((Object _) {});
    return sent;
  }

  /// Both sides hear each other again as before a hold the server never took.
  /// An offer of a reconnect stays: its answer brings that.
  static Future<void> _withdrawOffer(
    _ManagedCall call,
    CallPeerConnection pc,
  ) async {
    if (call.recoveryInFlight) {
      return;
    }
    try {
      await pc.withdrawOffer();
    } on Object {
      // The next offer the server takes brings it back.
    }
  }

  /// Puts every call but [emergency] aside at once and waits for none.
  void _putOthersAside(_ManagedCall emergency) {
    for (final other in _liveCalls()) {
      if (!identical(other, emergency)) {
        unawaited(
          hold(other.id, forAnotherCall: true).catchError((Object _) {}),
        );
      }
    }
  }

  /// Leaves a call that is not up, or not up yet: no microphone and no sound
  /// here. It goes on hold as soon as it is up ([_onSessionConfirmed]), one
  /// that reconnects with that.
  Future<void> _leave(_ManagedCall call) async {
    call.putAside = true;
    if (call.answeredAt != null) {
      call.localHold = true;
    }
    final pc = call.peerConnection;
    if (pc != null) {
      await pc.attachLocalTrack(null);
      await pc.setRemoteAudioEnabled(enabled: false);
    }
  }

  /// Asks for the hold the server refused again after [wait], and on with
  /// longer pauses up to [_holdAgainAtMost], until it is taken or the call is
  /// resumed or ended: until then the other side hears silence instead of music
  /// (#3329). A call that reconnects asks with that.
  void _sendHoldAgain(
    _ManagedCall call,
    CallPeerConnection pc, [
    Duration wait = const Duration(seconds: 1),
  ]) {
    bool over() =>
        _disposed ||
        call.isEnded ||
        !call.localHold ||
        call.holdTaken;
    if (over()) {
      return;
    }
    call.holdTimer?.cancel();
    call.holdTimer = Timer(wait, () async {
      call.holdTimer = null;
      if (over()) {
        return;
      }
      if (!call.recovering) {
        try {
          await _sendHold(call, pc);
          return;
        } on SipTransactionException catch (e) {
          if (e.statusCode == 481) {
            // The server has no such call any more
            return;
          }
        } on Object {
          // It stays on hold here.
        }
      }
      final longer = wait * 2;
      _sendHoldAgain(
        call,
        pc,
        longer < _holdAgainAtMost ? longer : _holdAgainAtMost,
      );
    });
  }

  static const Duration _holdAgainAtMost = Duration(seconds: 30);

  /// Resumes a locally held call via re-INVITE (`sendrecv`/`recvonly`), holding other calls.
  ///
  /// A call whose hold the server never took comes back whatever the server
  /// answers. One it holds and does not give back stays on hold, this throws,
  /// and the call that was left for it goes on if the server still has it.
  /// When the person turns to another call before this one is back, it stays
  /// on hold: the last one they turned to has the microphone.
  /// A dial put aside that still rings gets it when it is answered.
  Future<void> resume(String callId) async {
    _ensureNotDisposed();
    final call = _requireLiveCall(callId);
    if (!call.localHold) {
      if (call.putAside && call.ringsOut) {
        await _backToDials(may: (other) => identical(other, call));
      }
      return;
    }
    final pc = call.peerConnection;
    if (pc == null) {
      return;
    }
    call.putAside = false;
    call.holdTimer?.cancel();
    call.holdTimer = null;
    _turnedTo = call;

    final left = await _holdOthers(exceptId: call.id, turnedTo: call);
    if (call.isEnded || !_started || _disposed) {
      return;
    }
    final mic = await _microphoneFor(call);
    if (call.isEnded || !_started || _disposed) {
      await _releaseAudioIfIdle();
      return;
    }
    if (!identical(_turnedTo, call) && !call.staysUp) {
      call.putAside = true;
      _sendHoldAgain(call, pc);
      return;
    }
    if (!call.localHold) {
      return;
    }
    call.putAside = false;
    call.localHold = false;
    final recovering = call.recovering;
    if (!recovering) {
      call.state = _talkingState(call);
    }
    _activeCallId = call.id;
    await _give(call, pc, mic);
    if (!call.holdTaken) {
      await _withdrawOffer(call, pc);
    }
    // Nothing is heard of a call that was left again meanwhile
    await pc.setRemoteAudioEnabled(enabled: !call.localHold);
    _emit();

    // The server takes one re-INVITE at a time. A reconnect sends the
    // current direction itself, also when it changed while waiting.
    await call.holdUnderWay;
    if (call.isEnded || call.localHold || recovering || call.recovering) {
      return;
    }
    final dir =
        call.remoteHold ? SdpDirection.recvonly : SdpDirection.sendrecv;
    try {
      final offer = await pc.createReInviteOffer(direction: dir);
      final answer = await call.session.sendReInvite(offer);
      call.holdTaken = false;
      if (!call.isEnded && answer.isNotEmpty) {
        await pc.setRemoteAnswer(answer);
      }
    } catch (e) {
      if (!call.isEnded && !call.holdTaken) {
        return;
      }
      if (!call.isEnded) {
        call.localHold = true;
        call.state = CallState.heldByMe;
        await pc.attachLocalTrack(null);
        await pc.setRemoteAudioEnabled(enabled: false);
        if (identical(_turnedTo, call)) {
          await _goBackTo(left);
        }
        _emit();
      }
      _throwIfConnectionLost(e, 'The resume did not reach the server');
      rethrow;
    }
  }

  /// Gives back the calls [left] for one that could not be resumed, unless
  /// the server holds them: nobody is left without a call.
  Future<void> _goBackTo(List<_ManagedCall> left) async {
    for (final call in left) {
      call.holdTimer?.cancel();
      call.holdTimer = null;
      await call.holdUnderWay;
      final pc = call.peerConnection;
      if (call.isEnded || !call.localHold || call.holdTaken || pc == null) {
        continue;
      }
      call.putAside = false;
      call.localHold = false;
      call.state = _talkingState(call);
      _turnedTo = call;
      _activeCallId = call.id;
      await _give(call, pc, _micTrack);
      await _withdrawOffer(call, pc);
      await pc.setRemoteAudioEnabled(enabled: true);
    }
  }

  /// A request that could not reach the server, as a network error: the app
  /// says so instead of failing silently (#2324).
  static void _throwIfConnectionLost(Object e, String message) {
    if (e is SipTransactionException && e.connectionLost) {
      throw CallEngineException(CallEngineErrorCode.network, message);
    }
  }

  /// Switches the active call to [callId], holding all other live calls.
  Future<void> switchTo(String callId) async {
    _ensureNotDisposed();
    final call = _requireLiveCall(callId);
    if (call.localHold) {
      await resume(callId);
      return;
    }
    call.putAside = false;
    _turnedTo = call;
    await _holdOthers(exceptId: call.id, turnedTo: call);
    if (call.isEnded ||
        !_started ||
        _disposed ||
        !identical(_turnedTo, call)) {
      return;
    }
    _activeCallId = call.id;
    final pc = call.peerConnection;
    if (pc != null) {
      final mic = await _microphoneFor(call);
      if (call.isEnded || !_started || _disposed) {
        await _releaseAudioIfIdle();
        return;
      }
      if (!identical(_turnedTo, call)) {
        return;
      }
      await _give(call, pc, mic);
      await pc.setRemoteAudioEnabled(enabled: true);
    }
    _emit();
  }

  /// Swaps between the active call and another held live call.
  Future<void> swap() async {
    _ensureNotDisposed();
    final live = _liveCalls();
    if (live.length < 2) {
      return;
    }
    _ManagedCall? heldTarget;
    for (final c in live) {
      if (c.id != _activeCallId && c.localHold) {
        heldTarget = c;
        break;
      }
    }
    heldTarget ??= live.firstWhere((c) => c.id != _activeCallId);
    await switchTo(heldTarget.id);
  }

  /// Sends DTMF tones (`0-9`, `*`, `#`, `A-D`) as RFC 4733 events with SIP INFO fallback.
  /// The events go out between the packets of the sent sound. Muted there are none, so the tones
  /// go as SIP INFO then (#3298).
  Future<void> sendDtmf(String callId, String tones) async {
    _ensureNotDisposed();
    final normalized = normalizeDtmfTones(tones);
    if (normalized == null) {
      throw ArgumentError.value(tones, 'tones', 'Not valid DTMF keys');
    }
    final call = _requireLiveCall(callId);
    if (call.state != CallState.answered &&
        call.state != CallState.heldByRemote) {
      return;
    }

    final sent = _sendDtmf(call, normalized, call.sendingDtmf);
    call.sendingDtmf = sent;
    try {
      await sent;
    } on SipTransactionException {
      // The keys of a call that is over are nobody's loss.
      if (!call.isEnded) {
        rethrow;
      }
    } finally {
      if (identical(call.sendingDtmf, sent)) {
        call.sendingDtmf = null;
      }
    }
  }

  /// Sends [normalized] once the keys before it are out: one that waits for
  /// SIP must not follow a later one that went with the sound. When a key
  /// fails, the ones behind it are dropped with it, a menu would take them for
  /// something else.
  Future<void> _sendDtmf(
    _ManagedCall call,
    String normalized,
    Future<void>? previous,
  ) async {
    await previous;
    if (call.isEnded || call.isAside) {
      return;
    }
    const spacing = Duration(milliseconds: 170);
    final pc = call.peerConnection;
    final sentViaRtp = pc != null &&
        !_isMuted(call) &&
        await pc.sendDtmf(
          normalized,
          durationMs: 100,
          interToneGapMs: 70,
        );
    if (sentViaRtp) {
      // They are only queued: the next keys would replace the ones WebRTC has
      // yet to play.
      await Future<void>.delayed(spacing * normalized.length);
      return;
    }

    // Fallback to SIP INFO (`application/dtmf-relay`).
    for (var i = 0; i < normalized.length; i++) {
      if (call.isEnded || call.isAside) {
        return;
      }
      await call.session.sendDtmfInfo(normalized[i]);
      await Future<void>.delayed(spacing);
    }
  }

  /// Hands [callId] to [target] via SIP REFER (blind transfer).
  Future<void> blindTransfer(String callId, String target) async {
    _ensureNotDisposed();
    final cleaned = dialTarget(target);
    if (cleaned == null) {
      throw ArgumentError.value(target, 'target', 'Not a dialable number');
    }
    final call = _requireLiveCall(callId);
    call.transferring = true;
    _emit();
    await call.session.refer(cleaned);
  }

  /// Connects the remote parties of [callId] and [consultCallId] via REFER with Replaces.
  ///
  /// Matches the web caller (`softphone.ts`). See open issue #403 for Asterisk
  /// handling of WebSocket attended transfers.
  Future<void> attendedTransfer(String callId, String consultCallId) async {
    _ensureNotDisposed();
    final call = _requireLiveCall(callId);
    final consult = _requireLiveCall(consultCallId);
    final consultTarget = dialTarget(consult.remote.number);
    if (consultTarget == null) {
      throw ArgumentError.value(
        consult.remote.number,
        'consultCallId',
        'Consultation party is not a dialable number',
      );
    }
    final replaces = consult.session.replacesTarget;
    if (replaces == null) {
      throw StateError('Consultation call dialog is not established yet');
    }
    call.transferring = true;
    call.partnerId = consult.id;
    _emit();
    await call.session.refer(consultTarget, replaces: replaces);
  }

  /// Merges two calls into a three-way conference using [CallEngineConfig.mergeDelegate],
  /// then resumes [firstCallId] where all three parties talk.
  Future<void> mergeCalls(String firstCallId, String secondCallId) async {
    _ensureNotDisposed();
    final delegate = _config.mergeDelegate;
    if (delegate == null) {
      throw StateError('No CallMergeDelegate configured for three-way merge');
    }
    final deviceId = _credentials?.deviceId;
    if (deviceId == null || deviceId.isEmpty) {
      throw StateError('Call engine has no registered device ID');
    }
    final first = _requireLiveCall(firstCallId);
    final second = _requireLiveCall(secondCallId);

    await delegate.mergeCalls(
      first: first.toSnapshot(),
      second: second.toSnapshot(),
      deviceId: deviceId,
    );

    if (!first.isEnded) {
      first.merged = true;
      if (first.localHold) {
        await resume(first.id);
      } else {
        _emit();
      }
    }
  }

  // ---- Audio controls ------------------------------------------------------

  /// Mutes or unmutes the microphone across active calls, or only in the call
  /// [callId], where another one keeps the microphone (an emergency call).
  Future<void> setMuted({required bool muted, String? callId}) async {
    _ensureNotDisposed();
    if (callId == null) {
      _muted = muted;
      for (final call in _calls.values) {
        call.mutedAlone = null;
      }
    } else {
      _requireLiveCall(callId).mutedAlone = muted;
    }
    await _applyMute();
    _emit();
  }

  bool _isMuted(_ManagedCall call) => call.mutedAlone ?? _muted;

  /// Whether the microphone runs: some call has it unmuted.
  bool get _micOpen {
    final live = _liveCalls();
    return live.isEmpty ? !_muted : live.any((call) => !_isMuted(call));
  }

  /// Gives [call] the microphone, or nothing while only this call is muted: the
  /// calls share one track, and muting that silences them all.
  Future<void> _give(
    _ManagedCall call,
    CallPeerConnection pc,
    LocalAudioTrack? mic,
  ) {
    call.silenced = _isMuted(call) && _micOpen;
    return pc.attachLocalTrack(call.silenced ? null : mic);
  }

  /// Brings the shared track and every call that has it in line with who is
  /// muted.
  Future<void> _applyMute() async {
    final mic = _micTrack;
    if (mic == null) {
      return;
    }
    // Off first, so that nobody muted is heard as it goes on
    final open = _micOpen;
    for (final call in _liveCalls()) {
      final pc = call.peerConnection;
      if (pc == null || call.isAside || call.microphoneLost) {
        continue;
      }
      if (call.silenced != (_isMuted(call) && open)) {
        await _give(call, pc, mic);
      }
    }
    if (identical(mic, _micTrack)) {
      mic.enabled = _micOpen;
    }
  }

  /// Requests an audio route change through the app's [AudioRouteController].
  Future<void> setAudioRoute(AudioRoute route) async {
    _ensureNotDisposed();
    await _config.audioRouteController.setRoute(route);
    _audioRoute = _config.audioRouteController.currentRoute;
    _emit();
  }

  /// Switches the on-device noise suppression stage on or off.
  Future<void> setNoiseSuppression({required bool enabled}) async {
    _ensureNotDisposed();
    _noiseSuppressionEnabled = enabled;
    await _config.noiseSuppressionController.setEnabled(enabled: enabled);
    if (_micTrack != null) {
      final oldMic = _micTrack!;
      final LocalAudioTrack nextMic;
      try {
        nextMic = await _openRawMicrophone();
      } on Object {
        // The microphone in use stays; the setting applies when it opens
        // next (#1259).
        _emit();
        return;
      }
      if (_disposed || !_started || !identical(_micTrack, oldMic)) {
        await nextMic.dispose();
        return;
      }
      _micTrack = nextMic;
      for (final call in _liveCalls()) {
        if (!call.isAside && call.peerConnection != null) {
          await _give(call, call.peerConnection!, nextMic);
        }
      }
      await oldMic.dispose();
    }
    _emit();
  }

  // ---- Registration & credential lifecycle ---------------------------------

  Future<void> _connect() async {
    final gen = ++_generation;
    _setRegistration(RegistrationState.fetchingCredentials, clearError: true);

    final credsResult = await _fetchCredentials();
    if (gen != _generation || !_started) {
      return;
    }
    if (credsResult.error != null) {
      final err = credsResult.error!;
      if (err == CallEngineErrorCode.network ||
          err == CallEngineErrorCode.server) {
        _setRegistration(RegistrationState.reconnecting, error: err);
        final delayMs = min(
          _config.reconnectMin.inMilliseconds * (1 << min(_consecutiveFailures, 10)),
          _config.reconnectMax.inMilliseconds,
        );
        _consecutiveFailures++;
        _credentialRetryTimer?.cancel();
        _credentialRetryTimer = Timer(Duration(milliseconds: delayMs), () {
          if (gen == _generation && _started) {
            unawaited(_connect());
          }
        });
        return;
      }
      _enterFailedRegistration(err);
      return;
    }

    final creds = credsResult.credentials!;
    _credentials = creds;
    _scheduleCredentialRefresh(creds);
    await _refreshIceServersBestEffort();
    if (gen != _generation || !_started) {
      return;
    }

    final uaConfig = SipUaConfig(
      socketUri: creds.buildSocketUri(_config.socketBase),
      username: creds.username,
      password: creds.password,
      domain: creds.domain,
      displayName: creds.displayName,
      socketHeaders: creds.socketHeaders,
      registerExpires: _config.registerExpires,
      keepAliveInterval: _config.keepAliveInterval,
      reconnectMin: _config.reconnectMin,
      reconnectMax: _config.reconnectMax,
      userAgent: _config.userAgent,
    );

    final ua = _createUa(uaConfig);
    _ua = ua;

    bool isMine() => identical(_ua, ua);

    ua.onConnected = () {
      if (!isMine()) {
        return;
      }
      _consecutiveFailures = 0;
      _everConnected = true;
      // Back after a server restart: still ready while it registers again,
      // and calls can go out again (#2311)
      if (_restarting) {
        _settlePlaceable();
        return;
      }
      _setRegistration(RegistrationState.registering, clearError: true);
    };
    ua.onPendingHangups = (count) {
      if ((isMine() || count == 0) && !_pendingHangupChanges.isClosed) {
        _pendingHangupChanges.add(count > 0);
      }
    };
    ua.onDelivery = (callId, what) {
      // A hang-up dropped at a stop comes after the engine let go of its UA
      if ((isMine() || what == SipDelivery.hangupDropped) &&
          !_deliveries.isClosed) {
        _deliveries.add((callId: callId, what: what));
      }
    };
    ua.onStep = (step, ms, status) {
      if (!isMine()) {
        return;
      }
      // A socket that stalled after a restart is given up: from here it is
      // a lost connection, and calls recover as after one (#2311)
      if (step == SipStep.registerStalled) {
        _endRestartGrace();
      }
      if (!_stepController.isClosed) {
        _stepController.add((step: step, ms: ms, status: status));
      }
    };
    ua.onDisconnected = (int code, String reason) {
      if (!isMine()) {
        return;
      }
      _handleSocketLost(code, reason);
    };
    ua.onRegistered = () {
      if (!isMine()) {
        return;
      }
      _endRestartGrace();
      _setRegistration(RegistrationState.registered, clearError: true);
      _settlePlaceable();
      _recoverReconnectingCalls();
    };
    ua.onUnregistered = () {
      if (!isMine() || !_started) {
        return;
      }
      if (_registration == RegistrationState.registered) {
        _setRegistration(RegistrationState.registering, clearError: true);
      }
    };
    ua.onRegistrationFailed = (int status) {
      if (!isMine()) {
        return;
      }
      if (status == 401 || status == 403) {
        unawaited(_refreshCredentials(afterRefusal: true));
        return;
      }
      _setRegistration(
        RegistrationState.reconnecting,
        error: CallEngineErrorCode.network,
      );
    };
    ua.onIncomingCall = (SipCallSession session) {
      if (!isMine()) {
        return;
      }
      _handleIncomingCall(session);
    };

    _setRegistration(RegistrationState.connecting, clearError: true);
    ua.start();
  }

  SipUserAgent _createUa(SipUaConfig config) {
    final factory = _config.userAgentFactory;
    if (factory != null) {
      return factory(config);
    }
    return SipClient(
      config: config,
      connectSocket: _config.socketConnector ?? IoSipSocket.connect,
      lateSockets: _lateSockets,
      random: _config.random,
    );
  }

  Future<({SipCredentials? credentials, CallEngineErrorCode? error})>
      _fetchCredentials() async {
    try {
      final creds = await _config.credentialProvider.fetchCredentials();
      return (credentials: creds, error: null);
    } on CallEngineException catch (e) {
      return (credentials: null, error: e.code);
    } catch (_) {
      return (credentials: null, error: CallEngineErrorCode.network);
    }
  }

  Future<void> _refreshIceServersBestEffort() async {
    final provider = _config.iceServerProvider;
    if (provider == null) {
      return;
    }
    try {
      _iceServers = List<IceServer>.from(await provider.fetchIceServers());
    } catch (_) {
      // Relay credentials are helpful, not mandatory for LAN or direct ICE.
    }
  }

  void _scheduleCredentialRefresh(SipCredentials creds) {
    _credentialRefreshTimer?.cancel();
    final remaining = creds.expiresAt.difference(_config.clock());
    if (remaining <= Duration.zero) {
      _credentialRefreshTimer = Timer(const Duration(seconds: 30), () {
        unawaited(_refreshCredentials(afterRefusal: false));
      });
      return;
    }
    // Ask again when 40% of remaining time is left (after 60% elapsed), matching softphone.ts.
    final delayMs = max((remaining.inMilliseconds * 0.6).round(), 30000);
    _credentialRefreshTimer = Timer(Duration(milliseconds: delayMs), () {
      unawaited(_refreshCredentials(afterRefusal: false));
    });
  }

  Future<void> _refreshCredentials({required bool afterRefusal}) async {
    if (_refetchingCredentials || _ua == null) {
      return;
    }
    _refetchingCredentials = true;
    final gen = _generation;
    try {
      final result = await _fetchCredentials();
      if (gen != _generation || _ua == null) {
        return;
      }
      if (result.error != null) {
        final err = result.error!;
        if (err == CallEngineErrorCode.network ||
            err == CallEngineErrorCode.server) {
          if (afterRefusal) {
            _setRegistration(
              RegistrationState.reconnecting,
              error: CallEngineErrorCode.registrationRefused,
            );
          }
          _scheduleCredentialRefreshRetry(afterRefusal: afterRefusal);
          return;
        }
        await _endFor(err);
        return;
      }

      final creds = result.credentials!;
      final previous = _credentials;
      // Another device than the one an emergency call is on: that one stays
      // with the server for the call (#2840)
      if (previous != null &&
          creds.deviceId != previous.deviceId &&
          _liveCalls().any((call) => call.microphoneOptional)) {
        return;
      }
      final changed = creds.password != previous?.password;
      final identityChanged = previous != null &&
          (creds.deviceId != previous.deviceId ||
              creds.username != previous.username ||
              creds.domain != previous.domain ||
              creds.socketPath != previous.socketPath);
      _credentials = creds;
      _scheduleCredentialRefresh(creds);
      await _refreshIceServersBestEffort();
      if (gen != _generation || _ua == null) {
        return;
      }

      if (identityChanged && _liveCalls().isEmpty) {
        _refetchingCredentials = false;
        await _teardown(endLiveCalls: false);
        if (_started && !_disposed) {
          await _connect();
        }
        return;
      }

      _ua!.updateCredentials(
        password: creds.password,
        socketHeaders: creds.socketHeaders,
      );
      if (changed) {
        _ua!.register();
      } else if (afterRefusal) {
        await _endFor(CallEngineErrorCode.registrationRefused);
      }
    } finally {
      _refetchingCredentials = false;
    }
  }

  void _scheduleCredentialRefreshRetry({required bool afterRefusal}) {
    final gen = _generation;
    final delayMs = min(
      _config.reconnectMin.inMilliseconds *
          (1 << min(_consecutiveFailures, 10)),
      _config.reconnectMax.inMilliseconds,
    );
    _credentialRetryTimer?.cancel();
    _credentialRetryTimer = Timer(Duration(milliseconds: delayMs), () {
      if (gen == _generation && _started && _ua != null) {
        unawaited(_refreshCredentials(afterRefusal: afterRefusal));
      }
    });
  }

  void _handleSocketLost(int closeCode, [String reason = '']) {
    if (_parting) {
      return;
    }
    final fatal = _fatalCloseErrors[closeCode];
    final authHandshakeRefused =
        reason.startsWith('HTTP 401:') || reason.startsWith('HTTP 403:');
    // A final close (replaced, signed out, removed) or a refused sign-in
    // ends a server's restart at once, with its own state (#2311)
    if (fatal != null || authHandshakeRefused) {
      _endRestartGrace();
    }
    // The server restarts and the SIP keeper holds this device's connection
    // and its registration (4012), or moves it to a newer keeper (4013): the
    // socket opens again within seconds, so
    // the phone stays ready and calls go on (#2311). Any other close,
    // going away (1001) included, is a lost connection.
    if (sipCloseKeepsDevice(closeCode) &&
        (_registration == RegistrationState.registered || _restarting)) {
      _restartGraceTimer ??= Timer(_config.restartGrace, _restartTooLong);
      return;
    }
    // A socket that does not open while the server comes back is part of
    // the restart
    if (_restarting) {
      return;
    }
    if (fatal != null) {
      if (fatal == CallEngineErrorCode.deviceRemoved) {
        _credentials = null;
      }
      unawaited(_endFor(fatal));
      return;
    }

    for (final call in _liveCalls()) {
      if (call.isEstablished || call.state == CallState.connecting) {
        _markCallReconnecting(call);
      }
    }

    _consecutiveFailures++;
    _setRegistration(
      RegistrationState.reconnecting,
      error: CallEngineErrorCode.network,
    );
    if (authHandshakeRefused ||
        _consecutiveFailures >= _config.refetchCredentialsAfterFailures) {
      unawaited(_refreshCredentials(afterRefusal: false));
    }
  }

  /// The server did not come back within [CallEngineConfig.restartGrace]:
  /// as after a lost network.
  void _restartTooLong() {
    _restartGraceTimer = null;
    if (!_started || _registration != RegistrationState.registered) {
      return;
    }
    _handleSocketLost(1006, 'the server did not come back');
  }

  void _endRestartGrace() {
    _restartGraceTimer?.cancel();
    _restartGraceTimer = null;
  }

  /// The engine is over but for an emergency call that goes on ([_endFor]).
  bool _parting = false;

  /// [start] was called meanwhile.
  bool _startAfterEmergency = false;

  /// Ends the engine for an error it does not come back from by itself. An
  /// emergency call goes on until one of its parties ends it (#2840): its
  /// audio does not need the socket. The other calls end now, and the rest
  /// once the emergency call is over. The server keeps such a device's
  /// socket open itself; this is for when the socket or the session ends
  /// all the same.
  Future<void> _endFor(CallEngineErrorCode error) async {
    if (!_liveCalls().any((call) => call.microphoneOptional)) {
      final down = _teardown(endLiveCalls: true);
      _enterFailedRegistration(error);
      await down;
      return;
    }
    _parting = true;
    _generation++;
    _credentialRefreshTimer?.cancel();
    _credentialRefreshTimer = null;
    _credentialRetryTimer?.cancel();
    _credentialRetryTimer = null;
    _ua?.detach();
    _enterFailedRegistration(error);
    for (final call in _liveCalls().where((c) => !c.microphoneOptional).toList()) {
      unawaited(call.session.hangup());
      await _finishCall(call, CallEndReason.localHangup);
    }
  }

  /// The last emergency call of an engine that is over ended.
  Future<void> _parted() async {
    _parting = false;
    await _teardown(endLiveCalls: true);
    final again = _startAfterEmergency;
    _startAfterEmergency = false;
    if (again && !_disposed) {
      await start();
    }
  }

  Future<void> _teardown({required bool endLiveCalls}) async {
    _parting = false;
    _generation++;
    _endRestartGrace();
    _credentialRefreshTimer?.cancel();
    _credentialRefreshTimer = null;
    _credentialRetryTimer?.cancel();
    _credentialRetryTimer = null;
    _stopStatisticsTimer();

    if (endLiveCalls) {
      for (final call in _liveCalls()) {
        unawaited(call.session.hangup());
        await _finishCall(call, CallEndReason.localHangup);
      }
    }

    final ua = _ua;
    _ua = null;
    if (ua != null) {
      await ua.stop();
    }

    _everConnected = false;
    _consecutiveFailures = 0;
    await _releaseAudioIfIdle(force: true);
  }

  // ---- Connectivity & ICE restart recovery ---------------------------------

  /// Whether the registration still holds: the registrar answers over the
  /// socket within [timeout]. A socket can be half-open (a network change
  /// the phone did not report, a NAT that dropped the flow) while the state
  /// says registered; then a new one opens and this answers false (#1296).
  Future<bool> confirmRegistered({
    Duration timeout = const Duration(seconds: 2),
  }) async {
    final ua = _ua;
    if (_disposed || !_started || ua == null || _registration != RegistrationState.registered) {
      return false;
    }
    return ua.checkAlive(timeout);
  }

  /// Forces an immediate reconnect or retries startup after connectivity returns
  /// or the app resumes from background.
  Future<void> reconnectNow() async {
    if (_disposed || !_started) {
      return;
    }
    final ua = _ua;
    if (ua == null) {
      if (_registration == RegistrationState.reconnecting ||
          _registration == RegistrationState.off) {
        _credentialRetryTimer?.cancel();
        _credentialRetryTimer = null;
        await _connect();
      }
      return;
    }
    if (_registration == RegistrationState.connecting) {
      // The first socket of this start is still opening: it is new already,
      // and closing it would only delay the registration (#1061). A handshake
      // that hangs is left after a short wait (#1294).
      ua.reconnectIfStuck();
      return;
    }
    if (_liveCalls().isNotEmpty) {
      for (final call in _liveCalls()) {
        if (call.isEstablished || call.state == CallState.connecting) {
          _markCallReconnecting(call);
        }
      }
    }
    ua.reconnectNow();
  }

  void _handleNetworkChange(NetworkStatus next) {
    final previous = _lastNetwork;
    _lastNetwork = next;
    final ua = _ua;
    if (ua == null) {
      if (!previous.connected &&
          next.connected &&
          _started &&
          _registration == RegistrationState.reconnecting) {
        _credentialRetryTimer?.cancel();
        _credentialRetryTimer = null;
        unawaited(_connect());
      }
      return;
    }
    if (!_everConnected) {
      // Back online, or on another network (Wi-Fi to mobile data) while the
      // first socket opens: that socket may be stuck on the old one (#1061).
      if (next.movedFrom(previous)) {
        ua.reconnectNow();
      }
      return;
    }

    if (!next.connected) {
      for (final call in _liveCalls()) {
        if (call.isEstablished || call.state == CallState.connecting) {
          _markCallReconnecting(call);
        }
      }
      _emit();
      return;
    }

    if (next.movedFrom(previous)) {
      final switchedTransport = previous.connected;
      final hasCalls = _liveCalls().isNotEmpty;
      if (hasCalls) {
        for (final call in _liveCalls()) {
          if (call.isEstablished || call.state == CallState.connecting) {
            call.networkChanged.complete();
            call.networkChanged = Completer<void>();
            if (call.recovering) {
              // Begun on the network before: it starts over with this one
              call.iceRestartAttempts = 0;
              _limitRecovery(call);
            }
            _markCallReconnecting(call);
          }
        }
      }
      if (hasCalls ||
          switchedTransport ||
          _registration != RegistrationState.registered) {
        ua.reconnectNow();
      }
    }
  }

  void _markCallReconnecting(_ManagedCall call) {
    if (call.isEnded) {
      return;
    }
    if (call.recovering) {
      return;
    }
    call.recovering = true;
    call.state = CallState.reconnecting;
    _limitRecovery(call);
    _emit();
  }

  void _limitRecovery(_ManagedCall call) {
    call.recoveryTimer?.cancel();
    call.recoveryTimer = Timer(_config.recoveryTimeout, () {
      if (call.isEnded) {
        return;
      }
      unawaited(_finishCall(call, CallEndReason.lostNetwork));
      unawaited(call.session.hangup());
    });
  }

  /// The call is back.
  void _endRecovery(_ManagedCall call, CallPeerConnection pc) {
    call.recovering = false;
    if (pc.iceState == PeerIceState.connected ||
        pc.iceState == PeerIceState.completed) {
      call.iceRestartAttempts = 0;
    }
    call.recoveryTimer?.cancel();
    call.recoveryTimer = null;
    call.state = _talkingState(call);
    _emit();
  }

  /// The call is back, only the hold or resume that came meanwhile is not
  /// taken. A hold stays here; a call the server still holds is shown so, and
  /// can be resumed again.
  Future<void> _giveUpCorrection(
    _ManagedCall call,
    CallPeerConnection pc,
  ) async {
    if (call.isEnded) {
      return;
    }
    if (call.holdTaken && !call.localHold) {
      call.localHold = true;
      await _silence(call, pc);
    }
    if (!call.isEnded) {
      _endRecovery(call, pc);
      _sendHoldAgain(call, pc);
    }
  }

  void _recoverReconnectingCalls() {
    for (final call in _liveCalls()) {
      if (call.recovering && !call.recoveryInFlight) {
        unawaited(_runIceRestartRecovery(call, newSocket: true));
      }
    }
  }

  Future<void> _runIceRestartRecovery(
    _ManagedCall call, {
    bool newSocket = false,
  }) async {
    if (call.isEnded || !call.recovering || call.recoveryInFlight) {
      return;
    }
    final pc = call.peerConnection;
    if (pc == null) {
      return;
    }
    call.recoveryInFlight = true;
    var alive = newSocket;
    var restartIce = true;
    var corrections = 0;
    try {
      while (!call.isEnded &&
          call.recovering &&
          _registration == RegistrationState.registered) {
        if (restartIce &&
            call.iceRestartAttempts >= _config.maxIceRestartAttempts) {
          await _finishCall(call, CallEndReason.lostNetwork);
          unawaited(call.session.hangup());
          return;
        }
        try {
          final networkChanged = call.networkChanged;
          final dir = _desiredOfferDirection(call);
          final offer = await pc.createReInviteOffer(
            direction: dir,
            iceRestart: restartIce,
          );
          if (networkChanged.isCompleted) {
            // These addresses are of the network before
            alive = false;
            restartIce = true;
            continue;
          }
          if (!hasAddress(offer)) {
            // Still no network: the recovery's own limit ends the wait
            await Future<void>.delayed(_config.reconnectMin);
            continue;
          }
          // After an outage the old connection can stall on for many seconds,
          // and an answer that comes so late finds Asterisk's end given up. A
          // new one takes over, and its registration goes on with this
          alive = alive ||
              (await _ua?.checkAlive(const Duration(seconds: 2)) ?? false);
          if (call.isEnded) {
            return;
          }
          if (networkChanged.isCompleted) {
            // Changed during that check, its new socket can be up already
            alive = false;
            restartIce = true;
            continue;
          }
          if (!alive) {
            return;
          }
          if (_isHold(dir) != _isHold(_desiredOfferDirection(call))) {
            // Put on hold or resumed while the addresses were looked for
            continue;
          }
          if (restartIce) {
            call.iceRestartAttempts++;
          }
          // An answer to the old socket never comes
          final answer = await Future.any(<Future<String?>>[
            call.session.sendReInvite(offer),
            networkChanged.future.then((_) => null),
          ]);
          if (answer == null) {
            alive = false;
            restartIce = true;
            continue;
          }
          call.holdTaken = _isHold(dir);
          if (call.isEnded) {
            return;
          }
          if (answer.isNotEmpty) {
            await pc.setRemoteAnswer(answer);
          }
          if (call.isEnded) {
            return;
          }
          if (_isHold(dir) != _isHold(_desiredOfferDirection(call))) {
            // The addresses are agreed. The hold or resume that came during
            // the answer goes out without another ICE restart, with time of
            // its own.
            restartIce = false;
            _limitRecovery(call);
            continue;
          }
          _endRecovery(call, pc);
          return;
        } on SipTransactionException catch (e) {
          if (!restartIce &&
              e.statusCode != 481 &&
              !e.connectionLost &&
              ++corrections >= 3) {
            await _giveUpCorrection(call, pc);
            return;
          }
          // Non-recoverable SIP error (for example 481 Call/Transaction Does Not Exist).
          if (e.statusCode >= 400 &&
              (restartIce || e.statusCode == 481) &&
              e.statusCode != 408 &&
              e.statusCode != 491 &&
              e.statusCode != 500 &&
              e.statusCode != 503) {
            await _finishCall(
              call,
              CallEndReason.lostNetwork,
              sipStatusCode: e.statusCode,
              sipReasonPhrase: e.reasonPhrase,
            );
            unawaited(call.session.hangup());
            return;
          }
          if (restartIce &&
              call.iceRestartAttempts >= _config.maxIceRestartAttempts) {
            await _finishCall(
              call,
              CallEndReason.lostNetwork,
              sipStatusCode: e.statusCode == 0 ? null : e.statusCode,
              sipReasonPhrase: e.reasonPhrase.isEmpty ? null : e.reasonPhrase,
            );
            unawaited(call.session.hangup());
            return;
          }
          await Future<void>.delayed(_config.reconnectMin);
        } catch (_) {
          if (!restartIce) {
            await _giveUpCorrection(call, pc);
            return;
          }
          if (call.iceRestartAttempts >= _config.maxIceRestartAttempts) {
            await _finishCall(call, CallEndReason.lostNetwork);
            unawaited(call.session.hangup());
            return;
          }
          await Future<void>.delayed(_config.reconnectMin);
        }
      }
    } finally {
      call.recoveryInFlight = false;
    }
  }

  void _onIceStateChanged(_ManagedCall call, PeerIceState iceState) {
    if (call.isEnded) {
      return;
    }
    if (iceState == PeerIceState.connected ||
        iceState == PeerIceState.completed) {
      call.iceRestartAttempts = 0;
      _watchCaptureStart();
      return;
    }
    if (iceState == PeerIceState.failed && call.isEstablished) {
      if (call.iceRestartAttempts >= _config.maxIceRestartAttempts) {
        unawaited(_finishCall(call, CallEndReason.lostNetwork));
        unawaited(call.session.hangup());
        return;
      }
      _markCallReconnecting(call);
      if (_registration == RegistrationState.registered) {
        unawaited(_runIceRestartRecovery(call));
      }
    }
  }

  // ---- Call lifecycle wiring -----------------------------------------------

  void _handleIncomingCall(SipCallSession session) {
    // Do NOT open microphone or activate audio while ringing in.
    _registerCall(
      session: session,
      initialState: CallState.ringingIn,
      peerConnection: null,
    );
    _emit();
  }

  _ManagedCall _registerCall({
    required SipCallSession session,
    required CallState initialState,
    required CallPeerConnection? peerConnection,
    String? fallbackNumber,
  }) {
    final party = session.remote.number.isEmpty && fallbackNumber != null
        ? session.remote.copyWith(number: fallbackNumber)
        : session.remote;

    final call = _ManagedCall(
      id: session.id,
      session: session,
      direction: session.direction,
      state: initialState,
      remote: party,
      createdAt: _config.clock(),
    );
    if (peerConnection != null) {
      call.attachPeerConnectionSync(
        peerConnection,
        onIceChange: (s) => _onIceStateChanged(call, s),
      );
    }

    _calls[call.id] = call;
    _callOrder.add(call.id);
    if (_micTrack == null && _openingMic == null) {
      final watch = _config.mediaEngine.microphoneWatch?..retry();
      unawaited(watch?.prepare());
    }

    session.onProgress = (int statusCode, String? remoteSdp) {
      unawaited(_onSessionProgress(call, statusCode, remoteSdp));
    };
    session.onAccepted = (String remoteSdp) =>
        _onSessionAccepted(call, remoteSdp);
    session.onConfirmed = () {
      _onSessionConfirmed(call);
    };
    session.onEnded = (SipSessionEnd end) {
      final reason =
          mapSessionEndReason(end, transferredOk: call.transferredOk);
      unawaited(
        _finishCall(
          call,
          reason,
          sipStatusCode: end.statusCode == 0 ? null : end.statusCode,
          sipReasonPhrase: end.reasonPhrase.isEmpty ? null : end.reasonPhrase,
        ),
      );
    };
    session.onRemoteReInvite =
        (String? remoteSdp, CallParty? updatedParty) async {
      return _onRemoteReInvite(call, remoteSdp, updatedParty);
    };
    session.onNewOffer = () => _offerWithAddress(call);
    session.onRemoteAckAnswer = (String remoteSdp) {
      unawaited(_onRemoteAckAnswer(call, remoteSdp));
    };
    session.onRemoteIdentityUpdate = (CallParty updated) {
      if (!call.isEnded) {
        call.remote = updated;
        _emit();
      }
    };
    session.onTransferResult = (bool ok, int? _) {
      unawaited(_onTransferResult(call, ok: ok));
    };

    return call;
  }

  /// A new offer for a dial, once there is an address in it: when the network
  /// is back, WebRTC finds it only seconds later. Without one after 5 seconds
  /// the dial fails before it rings anywhere. An emergency call leaves then
  /// without sound: whoever takes it sees the number and can call back. Its 5
  /// seconds began when it was dialled.
  Future<String> _offerWithAddress(_ManagedCall call) async {
    final emergencyLimit = call.addressLimit;
    final limit = emergencyLimit ?? _Limit(_addressWait);
    try {
      while (!limit.isOver && !call.isEnded) {
        try {
          call.offer = await call.peerConnection!.createOffer(
            iceRestart: true,
            until: limit.over,
          );
          if (hasAddress(call.offer)) {
            return call.offer;
          }
        } on Object {
          // WebRTC refused: the offer before it is still there.
        }
        if (!limit.isOver) {
          await Future.any(<Future<void>>[
            Future<void>.delayed(const Duration(milliseconds: 500)),
            limit.over,
          ]);
        }
      }
    } finally {
      // The emergency call's runs on: cancelled, it would never be over, and
      // another search would have no end
      if (emergencyLimit == null) {
        limit.cancel();
      }
    }
    if (call.microphoneOptional && !call.isEnded) {
      return call.offer;
    }
    throw const SipTransactionException('No network', connectionLost: true);
  }

  Future<void> _onSessionProgress(
    _ManagedCall call,
    int statusCode,
    String? remoteSdp,
  ) async {
    if (call.isEnded ||
        (call.state != CallState.dialing &&
            call.state != CallState.ringingOut &&
            call.state != CallState.earlyMedia)) {
      return;
    }
    await _ensureAudioActivated();
    if (call.isEnded) {
      return;
    }

    if (statusCode == 183 && remoteSdp != null && remoteSdp.isNotEmpty) {
      call.state = CallState.earlyMedia;
      final pc = call.peerConnection;
      if (pc != null) {
        await pc.setRemoteAnswer(remoteSdp, provisional: true);
        call.lastProvisionalRemoteSdp = remoteSdp;
        await pc.setRemoteAudioEnabled(enabled: !call.isAside);
      }
      _emit();
      return;
    }

    if (call.state == CallState.dialing) {
      call.state = CallState.ringingOut;
      _emit();
    }
  }

  Future<void> _onSessionAccepted(_ManagedCall call, String remoteSdp) async {
    if (call.isEnded) {
      return;
    }
    await _ensureAudioActivated();
    final pc = call.peerConnection;
    final finalSdp = remoteSdp.isNotEmpty
        ? remoteSdp
        : (call.lastProvisionalRemoteSdp ?? '');
    if (pc != null && finalSdp.isNotEmpty) {
      await pc.setRemoteAnswer(finalSdp);
      call.lastProvisionalRemoteSdp = null;
      await pc.setRemoteAudioEnabled(enabled: !call.isAside);
    }

    try {
      final mic = await _ensureMicrophone();
      if (!call.isEnded && pc != null && !call.isAside) {
        await _give(call, pc, mic);
      }
    } on CallEngineException {
      if (!call.microphoneOptional) {
        await _finishCall(call, CallEndReason.microphoneError);
        unawaited(call.session.hangup());
        return;
      }
      call.microphoneMissing = true;
      _emit();
    }

    if (!call.isEnded &&
        call.state != CallState.answered &&
        call.state != CallState.heldByMe) {
      call.state = CallState.connecting;
      _emit();
    }
  }

  void _onSessionConfirmed(_ManagedCall call) {
    if (call.isEnded) {
      return;
    }
    call.answeredAt ??= _config.clock();
    final pc = call.peerConnection;
    if (call.putAside && !call.localHold && pc != null) {
      // The person went on to another call before this one was up
      call.localHold = true;
      _sendHoldAgain(call, pc);
    }
    if (!call.recovering) {
      call.state = _talkingState(call);
    }
    _startStatisticsTimer();
    _emit();
  }

  Future<String> _onRemoteReInvite(
    _ManagedCall call,
    String? remoteSdp,
    CallParty? updatedParty,
  ) async {
    if (updatedParty != null) {
      call.remote = updatedParty;
    }
    final pc = call.peerConnection;
    if (pc == null) {
      throw StateError('No peer connection for re-INVITE');
    }
    if (remoteSdp == null || remoteSdp.isEmpty) {
      final dir = _desiredOfferDirection(call);
      return pc.createReInviteOffer(direction: dir);
    }

    call.remoteHold = isRemoteHoldSdp(remoteSdp);
    await pc.setRemoteOffer(remoteSdp);

    final SdpDirection answerDir;
    if (call.localHold && call.remoteHold) {
      answerDir = SdpDirection.inactive;
    } else if (call.localHold) {
      answerDir = SdpDirection.sendonly;
    } else if (call.remoteHold) {
      // Keep receiving remote audio (music on hold) while held by remote.
      answerDir = SdpDirection.recvonly;
    } else {
      answerDir = SdpDirection.sendrecv;
    }

    await pc.setRemoteAudioEnabled(enabled: !call.localHold);
    final answer = await pc.createAnswer(direction: answerDir);

    if (!call.isEnded && !call.recovering) {
      call.state = _talkingState(call);
      _emit();
    }
    return answer;
  }

  Future<void> _onRemoteAckAnswer(_ManagedCall call, String remoteSdp) async {
    if (call.isEnded || remoteSdp.isEmpty) {
      return;
    }
    final pc = call.peerConnection;
    if (pc == null) {
      return;
    }
    call.remoteHold = isRemoteHoldSdp(remoteSdp);
    await pc.setRemoteAnswer(remoteSdp);
    if (call.isEnded) {
      return;
    }
    await pc.setRemoteAudioEnabled(enabled: !call.localHold);
    if (!call.recovering) {
      call.state = _talkingState(call);
      _emit();
    }
  }

  Future<void> _onTransferResult(_ManagedCall call, {required bool ok}) async {
    call.transferring = false;
    call.transferredOk = ok;
    _emit();
    if (!ok) {
      return;
    }
    final partner =
        call.partnerId != null ? _calls[call.partnerId] : null;
    for (final leg in <_ManagedCall?>[call, partner]) {
      if (leg == null || leg.isEnded) {
        continue;
      }
      leg.transferredOk = true;
      await _finishCall(leg, CallEndReason.transferred);
      unawaited(leg.session.hangup());
    }
  }

  Future<void> _finishCall(
    _ManagedCall call,
    CallEndReason reason, {
    int? sipStatusCode,
    String? sipReasonPhrase,
  }) async {
    if (call.isEnded) {
      return;
    }
    call.recoveryTimer?.cancel();
    call.recoveryTimer = null;
    call.holdTimer?.cancel();
    call.holdTimer = null;
    call.recovering = false;
    call.transferring = false;
    call.state = CallState.ended;
    call.endReason = call.transferredOk ? CallEndReason.transferred : reason;
    call.sipStatusCode = sipStatusCode;
    call.sipReasonPhrase = sipReasonPhrase;
    call.endedAt = _config.clock();
    call.addressLimit?.cancel();
    _muteIdleMicrophone();
    await call.closePeerConnection();
    if (_audioInUse) {
      await _applyMute();
    }
    if (identical(_turnedTo, call)) {
      await _backToDials(may: (other) => _mayComeBack(other, after: call));
      if (call.answeredAt == null) {
        unawaited(_backToConversation(call.leftForIt, after: call));
      }
    }

    if (_activeCallId == call.id) {
      _ManagedCall? nextActive;
      for (final other in _liveCalls()) {
        if (other.state == CallState.answered ||
            other.state == CallState.heldByMe ||
            other.state == CallState.heldByRemote) {
          nextActive = other;
          break;
        }
      }
      _activeCallId = nextActive?.id;
    }

    if (_liveCalls().isEmpty) {
      _stopStatisticsTimer();
    }
    if (_parting && !_liveCalls().any((other) => other.microphoneOptional)) {
      unawaited(_parted());
    }
    await _releaseAudioIfIdle();
    _emit();

    call.retentionTimer?.cancel();
    if (_config.endedCallRetention <= Duration.zero) {
      _calls.remove(call.id);
      _callOrder.remove(call.id);
      _emit();
      return;
    }
    call.retentionTimer = Timer(_config.endedCallRetention, () {
      if (_disposed) {
        return;
      }
      _calls.remove(call.id);
      _callOrder.remove(call.id);
      _emit();
    });
  }

  /// Puts the other calls aside for [turnedTo] and answers with those talked
  /// in until now. It stops when the person turns to yet another call, and
  /// goes on when that was a dial that fails. An emergency call is never put
  /// aside.
  Future<List<_ManagedCall>> _holdOthers({
    required String? exceptId,
    required Object turnedTo,
  }) async {
    final left = <_ManagedCall>[];
    while (true) {
      for (final other in _liveCalls()) {
        if (!identical(_turnedTo, turnedTo)) {
          break;
        }
        if (other.id == exceptId || other.staysUp) {
          continue;
        }
        if (other.localHold) {
          // Also one whose hold the server has not answered yet
          other.putAside = true;
          continue;
        }
        if (other.ringsOut ||
            other.state == CallState.connecting ||
            other.state == CallState.reconnecting) {
          await _leave(other);
          continue;
        }
        if (other.state == CallState.answered ||
            other.state == CallState.heldByRemote) {
          left.add(other);
          try {
            await hold(other.id, forAnotherCall: true);
          } catch (_) {
            // Keep proceeding with the new call if hold fails on an older leg.
          }
        }
      }
      final dial = _turnedTo;
      if (identical(dial, turnedTo) ||
          dial is! Completer<void> ||
          dial.isCompleted) {
        return left;
      }
      await dial.future;
    }
  }

  /// The call the person turned to is over: a dial they left for it while it
  /// rang gets the microphone when it is answered.
  Future<void> _backToDials({required bool Function(_ManagedCall call) may}) async {
    for (final call in _liveCalls()) {
      if (call.putAside && call.ringsOut && may(call)) {
        call.putAside = false;
        await call.peerConnection?.setRemoteAudioEnabled(enabled: true);
      }
    }
  }

  /// Nobody took the call the person placed: the conversation they left for it
  /// ([left]) goes on. One they turned to meanwhile, or ended, stays as it is,
  /// and so does any while the person is in another call: then they press
  /// Resume.
  Future<void> _backToConversation(List<_ManagedCall> left, {_ManagedCall? after}) async {
    for (final call in left) {
      if (call.isEnded || !call.localHold || !call.putAside) {
        continue;
      }
      if (_liveCalls().any((c) => c.ringsOut || c.answering) || !_mayComeBack(call, after: after)) {
        return;
      }
      try {
        await resume(call.id);
      } on Object {
        // It stays on hold, and the person resumes it.
      }
      return;
    }
  }

  bool _mayComeBack(_ManagedCall call, {_ManagedCall? after}) =>
      _config.mayComeBack?.call(call.id, after: after?.id) ?? true;

  CallState _talkingState(_ManagedCall call) {
    if (call.localHold) {
      return CallState.heldByMe;
    }
    if (call.remoteHold) {
      return CallState.heldByRemote;
    }
    return CallState.answered;
  }

  static bool _isHold(SdpDirection dir) =>
      dir == SdpDirection.sendonly || dir == SdpDirection.inactive;

  SdpDirection _desiredOfferDirection(_ManagedCall call) {
    if (call.localHold && call.remoteHold) {
      return SdpDirection.inactive;
    }
    if (call.localHold) {
      return SdpDirection.sendonly;
    }
    if (call.remoteHold) {
      return SdpDirection.recvonly;
    }
    return SdpDirection.sendrecv;
  }

  // ---- Audio session & microphone management -------------------------------

  /// The microphone for [call]; null for a call placed with the microphone
  /// optional when it cannot be opened, which then says so.
  Future<LocalAudioTrack?> _microphoneFor(_ManagedCall call) async {
    try {
      final mic = await _ensureMicrophone();
      // A microphone lost during the call is back when it captures again.
      if (call.microphoneMissing && !call.microphoneLost) {
        call.microphoneMissing = false;
        _emit();
      }
      return mic;
    } on CallEngineException {
      if (!call.microphoneOptional && !call.microphoneLost) {
        rethrow;
      }
      if (!call.microphoneMissing) {
        call.microphoneMissing = true;
        _emit();
      }
      return null;
    }
  }

  /// Tries the microphone again for a call that runs without one (after
  /// the person turned it on). True when the call has it now.
  Future<bool> retryMicrophone(String callId) async {
    _ensureNotDisposed();
    final call = _calls[callId];
    if (call == null || call.isEnded) {
      return false;
    }
    if (!call.microphoneMissing) {
      return true;
    }
    if (call.microphoneLost) {
      await _recoverMicrophone();
      return !call.microphoneMissing;
    }
    final mic = await _microphoneFor(call);
    final pc = call.peerConnection;
    if (call.isEnded || !_started || _disposed) {
      // Ended while the microphone opened: no microphone stays on after it.
      await _releaseAudioIfIdle();
      return false;
    }
    if (mic == null) {
      return false;
    }
    if (pc != null && !call.isAside) {
      await _give(call, pc, mic);
    }
    return true;
  }

  Future<LocalAudioTrack> _ensureMicrophone() async {
    if (_micTrack != null) {
      // Muted when the call before ended ([_muteIdleMicrophone])
      return _micTrack!..enabled = _micOpen;
    }
    if (_openingMic != null) {
      return _openingMic!;
    }
    _config.mediaEngine.microphoneWatch?.retry();
    final future = _openRawMicrophone();
    _openingMic = future;
    try {
      final track = await future;
      if (_disposed || !_started) {
        await track.dispose();
        throw const CallEngineException(
          CallEngineErrorCode.microphoneUnavailable,
          'Call engine stopped while opening microphone',
        );
      }
      _micTrack = track;
      return track;
    } finally {
      if (identical(_openingMic, future)) {
        _openingMic = null;
      }
    }
  }

  Future<LocalAudioTrack> _openRawMicrophone() async {
    final capture = AudioCaptureConfig(
      echoCancellation: _config.audioCaptureConfig.echoCancellation,
      noiseSuppression: _noiseSuppressionEnabled,
      autoGainControl: _config.audioCaptureConfig.autoGainControl,
    );
    var track = await _config.mediaEngine.openMicrophone(capture);
    track = await _config.noiseSuppressionController.applyToTrack(
      track,
      enabled: _noiseSuppressionEnabled,
    );
    track.enabled = _micOpen;
    return track;
  }

  Future<void> _ensureAudioActivated() async {
    if (_audioActive) {
      return;
    }
    _audioActive = true;
    await _config.audioRouteController.onCallAudioActivated();
  }

  /// Whether a call has the microphone or is about to: one that is being
  /// answered counts, one that only rings does not.
  bool get _audioInUse => _liveCalls().any(
        (c) =>
            c.answering ||
            (c.state != CallState.ringingIn && c.state != CallState.dialing),
      );

  /// Mutes the microphone before the last call's connection closes. The
  /// connections share the track, and WebRTC stops recording once none of
  /// them has it unmuted. One that closes unmuted before it ever sent, a call
  /// that ends while it connects, would leave the system recording (#3286).
  void _muteIdleMicrophone() {
    if (!_audioInUse) {
      _micTrack?.enabled = false;
    }
  }

  Future<void> _releaseAudioIfIdle({bool force = false}) async {
    if (force || _liveCalls().isEmpty) {
      _config.mediaEngine.microphoneWatch?.unprepare();
    }
    if (!force && _audioInUse) {
      return;
    }
    final mic = _micTrack;
    _micTrack = null;
    // A retry still opening a microphone does not keep it for no call.
    _micGeneration++;
    _capturedSeconds = null;
    _captureStalls = 0;
    if (mic != null) {
      await mic.dispose();
    }
    if (_audioActive) {
      _audioActive = false;
      await _config.audioRouteController.onCallAudioDeactivated();
    }
  }

  // ---- Periodic 2-second audio statistics ----------------------------------

  void _startStatisticsTimer() {
    if (_statisticsTimer != null || _config.statisticsInterval <= Duration.zero) {
      return;
    }
    _statisticsTimer = Timer.periodic(_config.statisticsInterval, (_) {
      unawaited(_pollStatistics());
    });
  }

  void _stopStatisticsTimer() {
    _statisticsTimer?.cancel();
    _statisticsTimer = null;
  }

  Future<void> _pollStatistics() async {
    if (_disposed) {
      return;
    }
    var changed = false;
    final now = _config.clock();
    List<RtcStatEntry>? sending;
    for (final call in _liveCalls()) {
      final pc = call.peerConnection;
      if (pc == null || call.answeredAt == null) {
        continue;
      }
      try {
        final raw = await pc.getStats();
        if (call.isEnded) {
          continue;
        }
        // A call on hold, or one the other side holds (receive-only),
        // sends no sound: its capture says nothing about the microphone.
        if (!call.localHold && !call.remoteHold && !_isMuted(call)) {
          sending ??= raw;
        }
        call.statistics = parseCallStatistics(raw, sampledAt: now);
        changed = true;
      } catch (_) {
        // Ignore stats errors on closing peer connections.
      }
    }
    if (changed && !_disposed) {
      _emit();
    }
    if (!_disposed && _started) {
      _checkCapture(sending);
    }
  }

  // ---- A microphone lost during a call (#1259) -----------------------------
  //
  // Where the media engine watches the microphones (computers), a call
  // whose microphone goes away (unplugged, taken by another program,
  // switched off in the privacy settings) says so: "microphone off", Mute
  // not offered. The engine opens it again when the devices change and
  // every [CallEngineConfig.microphoneRetryEvery] for
  // [CallEngineConfig.microphoneRetryFor], and the call has it back when
  // its statistics show sound captured again.

  /// The devices changed: follow the system's microphone when the one in
  /// use is gone, call it lost when there is none, or try again for the
  /// calls that lost it.
  Future<void> _onMicrophonesChanged() async {
    final watch = _config.mediaEngine.microphoneWatch;
    if (watch == null || _disposed || !_started) {
      return;
    }
    if (_liveCalls().any((c) => c.microphoneLost)) {
      await _recoverMicrophone(afterChange: true);
      return;
    }
    final mic = _micTrack;
    if (mic == null) {
      return;
    }
    final generation = _micGeneration;
    final List<String> inputs;
    try {
      inputs = await watch.microphones();
    } on Object {
      return;
    }
    if (_disposed || !_started || generation != _micGeneration || !identical(_micTrack, mic)) {
      return;
    }
    final device = mic.deviceId;
    if (device != null && inputs.contains(device)) {
      await _followMicrophone(mic, watch, inputs.length);
      return;
    }
    if (!_liveCalls().any((c) => c.answeredAt != null)) {
      return;
    }
    if (inputs.isEmpty) {
      await _loseMicrophone();
      return;
    }
    if (device == null) {
      return;
    }
    // The one in use is gone: the call goes on with the system's own, and
    // says which.
    final LocalAudioTrack next;
    try {
      next = await _openRawMicrophone();
    } on Object {
      if (generation == _micGeneration) await _loseMicrophone();
      return;
    }
    if (await _useMicrophone(next, previous: mic, generation: generation)) {
      await _sayMicrophoneChanged(next, watch);
    }
  }

  /// The microphone in use is there, and another one is wanted: the person
  /// chose it, it came back, or it is the system's new default. The calls keep
  /// their track, so nothing is held and nobody hears a click.
  Future<void> _followMicrophone(LocalAudioTrack mic, MicrophoneWatch watch, int tries) async {
    final before = mic.deviceId;
    for (var i = 0; i < tries; i++) {
      final wanted = await watch.wantedMicrophone();
      if (_disposed || !identical(_micTrack, mic) || wanted == null || wanted == before) {
        return;
      }
      try {
        await watch.use(wanted);
      } on Object {
        watch.failed(wanted);
        continue;
      }
      // Its capture counts from the start
      _captureTrack = null;
      _captureStalls = 0;
      _watchCaptureStart();
      for (final call in _liveCalls()) {
        call.microphoneChangedTo = null;
      }
      _emit();
      return;
    }
  }

  /// Twice a second, at a call's start and after another microphone is taken:
  /// one that delivers nothing in three seconds, not even silence, gives way
  /// to another one. A Bluetooth headset takes up to two to begin.
  void _watchCaptureStart() {
    final watch = _config.mediaEngine.microphoneWatch;
    _captureStart?.cancel();
    if (watch == null) {
      return;
    }
    double? begun;
    var silent = 0;
    _captureStart = Timer.periodic(const Duration(milliseconds: 500), (timer) async {
      final calls = _liveCalls();
      if (_disposed || calls.isEmpty) {
        timer.cancel();
        return;
      }
      final mic = _micTrack;
      final pc = calls
          .where((c) => c.answeredAt != null && !c.localHold && !c.remoteHold && !c.microphoneLost && !_isMuted(c))
          .map((c) => c.peerConnection)
          .nonNulls
          .where((pc) => pc.iceState == PeerIceState.connected || pc.iceState == PeerIceState.completed)
          .firstOrNull;
      if (mic == null || pc == null || !_micOpen) {
        return;
      }
      final double? seconds;
      try {
        seconds = capturedAudioSeconds(await pc.getStats(), mic.id);
      } on Object {
        return;
      }
      final before = begun ??= seconds;
      if (!timer.isActive) {
        return;
      }
      if (seconds == null || before == null || seconds > before) {
        timer.cancel();
      } else if (++silent > 6 && identical(_micTrack, mic)) {
        silent = 0;
        if (mic.deviceId case final id?) {
          watch.failed(id);
          await _followMicrophone(mic, watch, (await watch.microphones()).length);
        }
      }
    });
  }

  /// Every live call says which microphone it has now: [next]'s name.
  Future<void> _sayMicrophoneChanged(LocalAudioTrack next, MicrophoneWatch watch) async {
    final device = next.deviceId;
    String? name;
    try {
      name = device == null ? null : await watch.nameOf(device);
    } on Object {
      name = null;
    }
    if (_disposed || !identical(_micTrack, next)) {
      return;
    }
    for (final call in _liveCalls()) {
      call.microphoneChangedTo = (name == null || name.isEmpty) ? '' : name;
    }
    _emit();
  }

  /// Puts [next] in place of [previous] on every call that sends sound, if
  /// the calls [generation] was taken for still run. When a call does not
  /// take it, the calls keep [previous] (and say what they said): false,
  /// and [next] is closed.
  Future<bool> _useMicrophone(
    LocalAudioTrack next, {
    required LocalAudioTrack? previous,
    required int generation,
  }) async {
    bool still() =>
        !_disposed &&
        _started &&
        generation == _micGeneration &&
        identical(_micTrack, previous) &&
        _liveCalls().isNotEmpty;
    if (!still()) {
      await next.dispose();
      return false;
    }
    final taken = <(_ManagedCall, CallPeerConnection)>[];
    for (final call in _liveCalls()) {
      final pc = call.peerConnection;
      if (pc == null || call.isAside || call.answeredAt == null) {
        continue;
      }
      try {
        await _give(call, pc, next);
        taken.add((call, pc));
      } on Object {
        if (call.isEnded) {
          continue;
        }
        // It did not take the new one: all keep the one before.
        for (final (other, back) in taken) {
          try {
            await _give(other, back, previous);
          } on Object {
            // A closing peer connection.
          }
        }
        await next.dispose();
        return false;
      }
      if (!still()) {
        for (final (other, back) in taken) {
          try {
            await _give(other, back, previous);
          } on Object {
            // A closing peer connection.
          }
        }
        await next.dispose();
        return false;
      }
    }
    _micTrack = next;
    _captureTrack = null;
    _captureStalls = 0;
    if (!_micOpen) {
      _emit();
    }
    await previous?.dispose();
    return true;
  }

  /// Every answered call says it has no microphone, and the engine tries
  /// to open it again.
  Future<void> _loseMicrophone() async {
    final answered = _liveCalls().where((c) => c.answeredAt != null).toList();
    if (answered.isEmpty) {
      return;
    }
    for (final call in answered) {
      call.microphoneMissing = true;
      call.microphoneLost = true;
      final pc = call.peerConnection;
      if (pc != null && !call.isAside) {
        try {
          await pc.attachLocalTrack(null);
        } on Object {
          // A closing peer connection.
        }
      }
    }
    final mic = _micTrack;
    if (mic?.deviceId case final id?) {
      _config.mediaEngine.microphoneWatch?.failed(id);
    }
    _lostDevice = mic?.deviceId ?? _lostDevice;
    _micTrack = null;
    _captureTrack = null;
    await mic?.dispose();
    _emit();
    _micRetryTicksLeft = max(
      1,
      _config.microphoneRetryFor.inMilliseconds ~/
          max(1, _config.microphoneRetryEvery.inMilliseconds),
    );
    _micRetryTimer ??= Timer.periodic(_config.microphoneRetryEvery, (_) {
      if (_disposed ||
          !_started ||
          _micRetryTicksLeft-- <= 0 ||
          !_liveCalls().any((c) => c.microphoneLost)) {
        _micRetryTimer?.cancel();
        _micRetryTimer = null;
        return;
      }
      unawaited(_recoverMicrophone());
    });
  }

  /// Opens the microphone again for the calls that lost it, unless the one
  /// opened last has not been seen silent yet. The calls stay without it
  /// until the statistics show it capturing.
  Future<void> _recoverMicrophone({bool afterChange = false}) async {
    if (_recoveringMic || _disposed || !_started) {
      return;
    }
    final current = _micTrack;
    if (current != null && !afterChange && _captureStalls == 0) {
      return;
    }
    final generation = _micGeneration;
    _recoveringMic = true;
    try {
      final watch = _config.mediaEngine.microphoneWatch;
      if (watch != null) {
        final inputs = await watch.microphones();
        if (generation != _micGeneration) {
          return;
        }
        if (inputs.isEmpty) {
          // Unplugged again before it was heard
          if (afterChange && current != null && identical(current, _micTrack)) {
            await _loseMicrophone();
          }
          return;
        }
        if (afterChange &&
            current != null &&
            _captureStalls == 0 &&
            inputs.contains(current.deviceId)) {
          return;
        }
      }
      if (current?.deviceId case final id? when watch != null && _captureStalls > 0) {
        watch.failed(id);
      }
      final next = await _openRawMicrophone();
      final lost = _lostDevice;
      if (await _useMicrophone(next, previous: current, generation: generation) &&
          watch != null &&
          lost != null &&
          next.deviceId != null &&
          next.deviceId != lost) {
        // Another microphone than the one lost: the calls say which.
        await _sayMicrophoneChanged(next, watch);
      }
    } on Object {
      // Tried again on the next tick or device change.
    } finally {
      _recoveringMic = false;
    }
  }

  void _microphoneBack() {
    var changed = false;
    for (final call in _liveCalls()) {
      if (call.microphoneLost) {
        call.microphoneLost = false;
        call.microphoneMissing = false;
        changed = true;
      }
    }
    if (changed) {
      _micRetryTimer?.cancel();
      _micRetryTimer = null;
      _emit();
    }
  }

  /// Reads the microphone's capture from a sending call's statistics. While
  /// the person has muted it, or no call sends sound (on hold, held by the
  /// other side), there is nothing to read: the count starts from zero when
  /// a call sends sound again.
  void _checkCapture(List<RtcStatEntry>? report) {
    if (_config.mediaEngine.microphoneWatch == null) {
      return;
    }
    final mic = _micTrack;
    if (report == null || mic == null || !_micOpen) {
      _capturedSeconds = null;
      _captureStalls = 0;
      return;
    }
    final lost = _liveCalls().any((c) => c.microphoneLost);
    if (_captureTrack != mic.id) {
      _captureTrack = mic.id;
      _capturedSeconds = null;
      _captureSeen = false;
      _captureStalls = 0;
    }
    final seconds = capturedAudioSeconds(report, mic.id);
    if (seconds == null) {
      // Statistics without a capture report cannot say: a lost microphone
      // stays lost until its successor is heard capturing.
      return;
    }
    final before = _capturedSeconds;
    _capturedSeconds = seconds;
    final grew = before == null ? seconds > 0 : seconds > before;
    if (grew) {
      _captureSeen = true;
      _captureStalls = 0;
      if (lost) {
        _microphoneBack();
      }
      return;
    }
    if (before == null) {
      return;
    }
    _captureStalls++;
    if (lost || !_captureSeen) {
      return;
    }
    if (_captureStalls >= _config.microphoneStallPolls) {
      unawaited(_loseMicrophone());
    }
  }

  // ---- Helpers -------------------------------------------------------------

  List<_ManagedCall> _liveCalls() =>
      _callOrder.map((id) => _calls[id]).whereType<_ManagedCall>().where((c) => !c.isEnded).toList();

  _ManagedCall _requireLiveCall(String callId) {
    final call = _calls[callId];
    if (call == null || call.isEnded) {
      throw StateError('No active call with id $callId');
    }
    return call;
  }

  /// Watches the system's microphones only while a call is live: the
  /// device list has nothing to say between calls, and its event channel
  /// stays shut then.
  void _syncMicWatch() {
    final live = _started && _liveCalls().isNotEmpty;
    if (live && _micWatchSub == null) {
      _micWatchSub = _config.mediaEngine.microphoneWatch?.changes
          .listen((_) => unawaited(_onMicrophonesChanged()));
    } else if (!live && _micWatchSub != null) {
      unawaited(_micWatchSub!.cancel());
      _micWatchSub = null;
    }
  }

  void _cancelExternalSubscriptions() {
    if (_connectivitySub != null) {
      unawaited(_connectivitySub!.cancel());
      _connectivitySub = null;
    }
    if (_routeSub != null) {
      unawaited(_routeSub!.cancel());
      _routeSub = null;
    }
    if (_micWatchSub != null) {
      unawaited(_micWatchSub!.cancel());
      _micWatchSub = null;
    }
    _micRetryTimer?.cancel();
    _micRetryTimer = null;
    _captureStart?.cancel();
    _captureStart = null;
  }

  void _enterFailedRegistration(CallEngineErrorCode error) {
    _started = false;
    _cancelExternalSubscriptions();
    _setRegistration(RegistrationState.failed, error: error);
  }

  void _setRegistration(
    RegistrationState next, {
    CallEngineErrorCode? error,
    bool clearError = false,
  }) {
    _registration = next;
    if (clearError) {
      _error = null;
    } else if (error != null) {
      _error = error;
    }
    _emit();
  }

  CallEngineState _buildState() {
    final snapshots = <CallSnapshot>[
      for (final id in _callOrder)
        if (_calls[id] != null)
          _calls[id]!.toSnapshot(
            muted: _isMuted(_calls[id]!),
            mutedInputReady: _isMuted(_calls[id]!) && _micTrack != null,
          ),
    ];
    return CallEngineState(
      registration: _registration,
      error: _error,
      deviceId: _credentials?.deviceId,
      extension: _credentials?.extension,
      displayName: _credentials?.displayName,
      muted: _muted,
      noiseSuppressionEnabled: _noiseSuppressionEnabled,
      audioRoute: _audioRoute,
      calls: snapshots,
      activeCallId: _activeCallId,
    );
  }

  void _emit() {
    if (_disposed) {
      return;
    }
    _syncMicWatch();
    _state = _buildState();
    if (!_stateController.isClosed) {
      _stateController.add(_state);
    }
  }

  void _ensureNotDisposed() {
    if (_disposed) {
      throw StateError('CallEngine has been disposed');
    }
  }
}

/// How long a dial waits for an address.
const Duration _addressWait = Duration(seconds: 5);

/// A time that runs out. A timer, not the clock: the clock can jump just when
/// the network is back.
class _Limit {
  _Limit(Duration time) {
    _timer = Timer(time, _over.complete);
  }

  late final Timer _timer;
  final Completer<void> _over = Completer<void>();

  Future<void> get over => _over.future;

  bool get isOver => _over.isCompleted;

  void cancel() => _timer.cancel();
}

class _ManagedCall {
  _ManagedCall({
    required this.id,
    required this.session,
    required this.direction,
    required this.state,
    required this.remote,
    required this.createdAt,
  });

  final String id;
  final SipCallSession session;
  final CallDirection direction;
  CallState state;
  CallParty remote;
  final DateTime createdAt;

  DateTime? answeredAt;
  DateTime? endedAt;
  CallEndReason? endReason;
  int? sipStatusCode;
  String? sipReasonPhrase;

  bool localHold = false;
  bool remoteHold = false;
  bool answering = false;

  /// Placed with the microphone optional: it goes on when capture fails.
  bool microphoneOptional = false;

  /// An emergency call that is known as one only since it began
  /// ([CallEngine.keepUp]).
  bool keptUp = false;

  /// Muted or not whatever the others are; null: as the whole engine.
  bool? mutedAlone;

  /// It has no track while only this call is muted.
  bool silenced = false;

  /// Whether it keeps microphone and sound beside another call.
  bool get staysUp => microphoneOptional || keptUp;

  /// How long an emergency call may look for an address, from its dial on.
  _Limit? addressLimit;

  /// The last offer made for a dial.
  String offer = '';
  bool microphoneMissing = false;

  /// The microphone went away during the call; it is back when it
  /// captures again (#1259).
  bool microphoneLost = false;

  /// The name of the microphone the call took when its own went away; ''
  /// when the system gives no name; null while it has its first.
  String? microphoneChangedTo;
  bool transferring = false;
  bool transferredOk = false;
  bool merged = false;
  String? lastProvisionalRemoteSdp;
  String? partnerId;

  bool recovering = false;
  bool recoveryInFlight = false;
  int iceRestartAttempts = 0;
  Timer? recoveryTimer;
  Timer? retentionTimer;

  /// The conversations put aside to place this call.
  List<_ManagedCall> leftForIt = const [];

  /// The person went on with another call: it stays on hold here until it is
  /// resumed, whatever the server answers ([CallEngine.hold]).
  bool putAside = false;

  /// The server has the call on hold: it took the last hold and no resume since.
  bool holdTaken = false;

  /// On hold here, or on its way there before it is up.
  bool get isAside => localHold || putAside;

  /// Completes when the phone goes to another network. The next change has its
  /// own.
  Completer<void> networkChanged = Completer<void>();

  /// The last hold sent; it completes with the server's answer, also a refusal.
  Future<void>? holdUnderWay;

  /// The last keypad entry on this call, including any earlier entries.
  Future<void>? sendingDtmf;

  /// Sends a refused hold once more ([CallEngine.hold]).
  Timer? holdTimer;

  CallStatistics? statistics;
  CallPeerConnection? peerConnection;
  StreamSubscription<PeerIceState>? _iceSub;

  bool get isEnded => state == CallState.ended;

  /// Placed from here and not answered yet.
  bool get ringsOut =>
      state == CallState.dialing ||
      state == CallState.ringingOut ||
      state == CallState.earlyMedia;

  bool get isEstablished =>
      state == CallState.answered ||
      state == CallState.heldByMe ||
      state == CallState.heldByRemote ||
      state == CallState.reconnecting;

  void attachPeerConnectionSync(
    CallPeerConnection pc, {
    required void Function(PeerIceState state) onIceChange,
  }) {
    peerConnection = pc;
    _iceSub = pc.iceStateChanges.listen(onIceChange);
  }

  Future<void> attachPeerConnection(
    CallPeerConnection pc, {
    required void Function(PeerIceState state) onIceChange,
  }) async {
    if (peerConnection != null && !identical(peerConnection, pc)) {
      await closePeerConnection();
    }
    attachPeerConnectionSync(pc, onIceChange: onIceChange);
  }

  Future<void> closePeerConnection() async {
    if (_iceSub != null) {
      unawaited(_iceSub!.cancel());
      _iceSub = null;
    }
    final pc = peerConnection;
    peerConnection = null;
    if (pc != null) {
      await pc.close();
    }
  }

  /// [mutedInputReady]: a microphone is open and muted. One that came back
  /// shows no capture then: it counts as there, so that the person can unmute it.
  CallSnapshot toSnapshot({bool muted = false, bool mutedInputReady = false}) {
    return CallSnapshot(
      id: id,
      direction: direction,
      state: state,
      remote: remote,
      createdAt: createdAt,
      answeredAt: answeredAt,
      endedAt: endedAt,
      endReason: endReason,
      sipStatusCode: sipStatusCode,
      sipReasonPhrase: sipReasonPhrase,
      localHold: localHold,
      remoteHold: remoteHold,
      transferring: transferring,
      merged: merged,
      takeCallId: session.takeCallId,
      serverCallId: session.serverCallId,
      statistics: statistics,
      muted: muted,
      microphoneMissing: microphoneMissing && !(microphoneLost && mutedInputReady),
      microphoneChangedTo: microphoneChangedTo,
    );
  }
}
