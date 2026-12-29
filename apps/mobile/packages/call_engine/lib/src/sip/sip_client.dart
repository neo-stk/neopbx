import 'dart:async';
import 'dart:math';

import '../media/sdp.dart';
import '../models/call_snapshot.dart';
import '../models/call_state.dart';
import 'digest_auth.dart';
import 'late_sockets.dart';
import 'sip_message.dart';
import 'sip_socket.dart';
import 'sip_ua.dart';
import 'sip_uri.dart';

/// Fatal WebSocket close codes from NeoPBX `/ws/sip` that must not reconnect.
const Set<int> _fatalCloseCodes = <int>{4000, 4401, 4403, 4404, 1008, 1009};

/// How long a reconnect asked for during a WebSocket handshake waits for it.
/// A handshake still open after that is likely stuck on a network that went
/// away (the connect timeout is 15 seconds, a wake waits 10 for the
/// registration), so a new socket opens without it (#1061).
const Duration _handshakeWait = Duration(seconds: 3);

const String _allowMethods =
    'INVITE, ACK, CANCEL, BYE, UPDATE, REFER, NOTIFY, INFO, OPTIONS';

/// Pure-Dart SIP over WebSocket (RFC 3261 + RFC 7118) implementation of [SipUserAgent].
class SipClient implements SipUserAgent {
  SipClient({
    required SipUaConfig config,
    required SipSocketConnector connectSocket,
    Random? random,
    LateSockets? lateSockets,
  })  : _config = config,
        _connectSocket = connectSocket,
        _late = lateSockets ?? LateSockets(),
        _random = random ?? Random.secure(),
        _digest = DigestAuth(random: random) {
    _instanceHost = '${_randomToken(12)}.invalid';
    _registerCallId = _randomToken(20);
    _registerFromTag = _randomToken(10);
    _viaTransport =
        _config.socketUri.scheme.toLowerCase() == 'wss' ? 'WSS' : 'WS';
    _password = _config.password;
    _socketHeaders = Map<String, String>.from(_config.socketHeaders);
  }

  final SipUaConfig _config;
  final SipSocketConnector _connectSocket;
  final LateSockets _late;
  LateSocketAttempt? _attempt;
  final Random _random;
  final DigestAuth _digest;

  late final String _instanceHost;
  late final String _registerCallId;
  late final String _registerFromTag;
  late final String _viaTransport;

  String _password = '';
  Map<String, String> _socketHeaders = <String, String>{};
  int _registerCSeq = 0;

  SipSocket? _socket;
  StreamSubscription<String>? _messageSub;
  Timer? _keepAliveTimer;
  Timer? _registerRefreshTimer;
  Timer? _reconnectTimer;
  Timer? _handshakeWaitTimer;

  bool _started = false;
  bool _stopped = false;
  bool _connecting = false;
  // A reconnect asked for while a socket was still opening: that socket is
  // closed as soon as it opens, and then the next one opens (#1061).
  bool _reconnectWhenOpen = false;
  // reconnectIfStuck asked for a new socket if the open handshake takes
  // longer than _handshakeWait; one that opens in time stays (#1294).
  bool _abandonIfSlow = false;
  bool _registered = false;
  int _reconnectAttempt = 0;
  int _registerRetryAttempt = 0;
  int _connectGeneration = 0;

  // Where the socket's start is, for the log (#2311): since the connect
  // began, then since the socket opened, then since the first REGISTER.
  final Stopwatch _stepWatch = Stopwatch();
  // The socket's first REGISTER still waits for its first answer
  bool _awaitingFirstAnswer = false;
  bool _firstRegisterSent = false;
  Timer? _firstAnswerTimer;
  // The next socket opens at once: the device moved to a newer keeper (4013)
  bool _reconnectNow = false;

  // Quick reconnects left after the server restarted with the keeper (4012)
  int _restartRetriesLeft = 0;
  // The server restarts and the keeper holds this device: calls placed
  // meanwhile wait for the socket (#2311)
  bool _restarting = false;
  final List<Completer<bool>> _socketWaiters = <Completer<bool>>[];
  // Hang-ups waiting for a socket: they never time out (#2324)
  final List<Completer<bool>> _hangupWaiters = <Completer<bool>>[];
  // The calls whose hang-up waits for a socket
  final Map<String, _PendingHangup> _pendingHangups =
      <String, _PendingHangup>{};
  final List<Completer<void>> _hangupsGoneWaiters = <Completer<void>>[];
  // How long the next socket waits for its REGISTER's first answer: doubled
  // after each stall, so a slow link still registers (#2311)
  late Duration _stallTimeout = _config.registerAnswerTimeout;

  final Map<String, _ClientTransaction> _transactions =
      <String, _ClientTransaction>{};
  final Map<String, _SipClientSession> _sessionsByCallId =
      <String, _SipClientSession>{};

  @override
  void Function()? onConnected;

  @override
  void Function(int code, String reason)? onDisconnected;

  @override
  void Function()? onRegistered;

  @override
  void Function()? onUnregistered;

  @override
  void Function(int statusCode)? onRegistrationFailed;

  @override
  void Function(SipCallSession session)? onIncomingCall;

  @override
  void Function(SipStep step, int ms, int? status)? onStep;
  @override
  void Function()? onChecked;

  @override
  void Function(String callId, SipDelivery what)? onDelivery;

  @override
  int get pendingHangups => _pendingHangups.length;

  @override
  void Function(int count)? onPendingHangups;

  @override
  Future<bool> sendPendingHangups(Duration limit) {
    if (_pendingHangups.isEmpty) return Future<bool>.value(true);
    final gone = Completer<void>();
    _hangupsGoneWaiters.add(gone);
    return gone.future.then((_) => true).timeout(limit, onTimeout: () {
      _hangupsGoneWaiters.remove(gone);
      return _pendingHangups.isEmpty;
    });
  }

  @override
  bool get isConnected => _socket?.isOpen ?? false;

  /// Settles every call waiting for the socket during a restart.
  void _settleSocketWaiters(bool open) {
    final waiters = List<Completer<bool>>.of(_socketWaiters);
    _socketWaiters.clear();
    for (final w in waiters) {
      if (!w.isCompleted) w.complete(open);
    }
  }

  /// Waits at most [limit] for the socket during a server's restart: true
  /// once it is open, false when it did not open in time or the restart
  /// ended without it.
  Future<bool> _waitForSocket(Duration limit) {
    if (isConnected) return Future<bool>.value(true);
    if (!_restarting || _stopped) return Future<bool>.value(false);
    final waiter = Completer<bool>();
    _socketWaiters.add(waiter);
    return waiter.future.timeout(limit, onTimeout: () {
      _socketWaiters.remove(waiter);
      return false;
    });
  }

  /// How long an answer or a request in a call waits for the socket during
  /// a server's restart: the SIP keeper's time (#2324). The restart's end
  /// settles it sooner.
  static const Duration dialogWaitsForSocket = Duration(seconds: 30);

  /// Waits for a socket to send a hang-up on: true once one is open, false
  /// when the client stops. No limit: a hang-up is never dropped while the
  /// client runs (#2324). A [bye] is told to the app as waiting when no
  /// restart is under way, or when the restart ends without a socket.
  Future<bool> _socketForHangup(String callId, {bool bye = false}) {
    if (isConnected) return Future<bool>.value(true);
    if (_stopped) return Future<bool>.value(false);
    if (!_pendingHangups.containsKey(callId)) {
      _pendingHangups[callId] = _PendingHangup(bye: bye);
      onPendingHangups?.call(_pendingHangups.length);
    }
    if (!_restarting) _reportHangups();
    final waiter = Completer<bool>();
    _hangupWaiters.add(waiter);
    return waiter.future;
  }

  /// A call's hang-up went out ([sent]) or is over: a BYE told as waiting is
  /// told as sent.
  void _hangupDone(String callId, {required bool sent}) {
    final pending = _pendingHangups.remove(callId);
    if (pending == null) return;
    onPendingHangups?.call(_pendingHangups.length);
    if (sent && pending.bye && pending.reported) {
      onDelivery?.call(callId, SipDelivery.hangupSent);
    }
    if (_pendingHangups.isEmpty) {
      final waiters = List<Completer<void>>.of(_hangupsGoneWaiters);
      _hangupsGoneWaiters.clear();
      for (final w in waiters) {
        if (!w.isCompleted) w.complete();
      }
    }
  }

  /// Sends a CANCEL or the refusal of a ringing call now, or on the next
  /// socket.
  void _sendHangupFrame(String callId, String frame) {
    if (isConnected) {
      _sendRaw(frame);
      return;
    }
    unawaited(_socketForHangup(callId).then((open) {
      if (!open) return;
      _sendRaw(frame);
      _hangupDone(callId, sent: true);
    }));
  }

  /// Tells the app about each BYE that waits with no restart to wait for.
  void _reportHangups() {
    if (_stopped) return;
    for (final entry in _pendingHangups.entries.toList()) {
      final pending = entry.value;
      if (!pending.bye || pending.reported) continue;
      pending.reported = true;
      onDelivery?.call(entry.key, SipDelivery.hangupWaiting);
    }
  }

  /// The client stops: each BYE still waiting is given up, and told so.
  void _dropHangups() {
    final dropped = Map<String, _PendingHangup>.of(_pendingHangups);
    for (final entry in dropped.entries) {
      _hangupDone(entry.key, sent: false);
      if (entry.value.bye) {
        onDelivery?.call(entry.key, SipDelivery.hangupDropped);
      }
    }
  }

  /// Keeps the INVITE transaction of [branch] until its answer comes or the
  /// client stops (#2324).
  void _keepInvite(String? branch) {
    final tx = branch == null ? null : _transactions[branch];
    if (tx != null && tx.method == 'INVITE') tx.kept = true;
  }

  void _settleHangupWaiters(bool open) {
    final waiters = List<Completer<bool>>.of(_hangupWaiters);
    _hangupWaiters.clear();
    for (final w in waiters) {
      if (!w.isCompleted) w.complete(open);
    }
  }

  /// Sends again each 200 OK not acknowledged yet: one sent as the old
  /// socket closed may never have arrived (RFC 3261 13.3.1.4, #2324).
  void _resendUnconfirmedAnswers() {
    for (final session in _sessionsByCallId.values.toList()) {
      final frame = session._answerFrame;
      if (frame != null && !session._ended && !session._confirmed) {
        _sendRaw(frame);
      }
    }
  }

  /// Sends again each INVITE that waits for its challenge: one sent while the
  /// network was gone may never have arrived. Without the signature it has rung
  /// nowhere.
  void _resendUnansweredInvites() {
    for (final session in _sessionsByCallId.values.toList()) {
      final invite = session._activeInitialInvite;
      if (invite != null &&
          session._ringingOut &&
          !session._provisionalSeen &&
          invite.header('Authorization') == null &&
          invite.header('Proxy-Authorization') == null) {
        _sendRaw(invite.serialize());
      }
    }
  }

  void _step(SipStep step, [int? status]) {
    final ms = _stepWatch.elapsedMilliseconds;
    _stepWatch
      ..reset()
      ..start();
    onStep?.call(step, ms, status);
  }

  String get _contactUri =>
      'sip:${_config.username}@$_instanceHost;transport=ws;ob';

  String get _localAor => 'sip:${_config.username}@${_config.domain}';

  String _formatLocalFrom(String tag) {
    final addr = SipNameAddr(
      displayName: _config.displayName,
      uri: SipUri(
        scheme: 'sip',
        user: _config.username,
        host: _config.domain,
      ),
      parameters: <String, String?>{'tag': tag},
    );
    return addr.format();
  }

  @override
  void start() {
    if (_started) {
      return;
    }
    _started = true;
    _stopped = false;
    unawaited(_openSocket());
  }

  /// No new socket opens ([detach]).
  bool _detached = false;

  @override
  void detach() {
    _detached = true;
    _reconnectTimer?.cancel();
    _reconnectTimer = null;
  }

  @override
  Future<void> stop() async {
    if (_stopped) {
      return;
    }
    if (_connecting) {
      _attempt?.leave(_late);
    }
    _stopped = true;
    _started = false;
    _reconnectWhenOpen = false;
    _abandonIfSlow = false;
    _connectGeneration++;
    _cancelTimers();
    _endRestart();
    _dropHangups();
    _settleHangupWaiters(false);

    // Terminate any open call sessions cleanly before closing the socket.
    final sessions = _sessionsByCallId.values.toList();
    for (final session in sessions) {
      if (!session._ended) {
        try {
          await session.hangup();
        } catch (_) {
          // Best-effort hangup during shutdown.
        }
      }
    }

    if (_socket != null && _socket!.isOpen && _registered) {
      try {
        await _sendRegister(expiresSeconds: 0)
            .timeout(const Duration(seconds: 2));
      } catch (_) {
        // Best-effort unregister on shutdown.
      }
    }

    _registered = false;
    _failAllTransactions('UA stopped', stopping: true);
    await _closeCurrentSocket(1000, 'stopped');
  }

  @override
  void register() {
    if (_stopped) {
      return;
    }
    if (_socket == null || !_socket!.isOpen) {
      if (!_connecting) {
        _reconnectTimer?.cancel();
        _reconnectTimer = null;
        unawaited(_openSocket());
      }
      return;
    }
    unawaited(_performRegister());
  }

  @override
  void updateCredentials({
    required String password,
    Map<String, String>? socketHeaders,
  }) {
    _password = password;
    if (socketHeaders != null) {
      _socketHeaders = Map<String, String>.from(socketHeaders);
    }
  }

  @override
  void reconnectNow() => _reconnect();

  /// [waitForClose] false: the old socket is dead, so the next one opens
  /// without waiting for a close handshake its peer cannot answer (dart:io
  /// waits up to 5 seconds for it, #1436).
  void _reconnect({
    bool waitForClose = true,
    int code = 1000,
    String reason = 'network changed',
  }) {
    if (_stopped || !_started) {
      return;
    }
    _reconnectTimer?.cancel();
    _reconnectTimer = null;
    _reconnectAttempt = 0;
    // A ringing call's dialog stays with the SIP keeper for the new socket: its
    // answer can still come (#2370), or that the caller gave up (#3346)
    if (code == 1000 &&
        _sessionsByCallId.values.any((s) => s._ringingOut || s._ringingIn)) {
      code = sipCloseComingBack;
      reason = 'a new socket follows';
    }
    if (_connecting) {
      // Never two sockets at once: the server keeps only the device's newest
      // one and closes the other as replaced, which ends the registration.
      _reconnectWhenOpen = true;
      _handshakeWaitTimer ??= Timer(_handshakeWait, _abandonHandshake);
      return;
    }
    _connectGeneration++;
    unawaited(
      _reconnectSequence(
        _connectGeneration,
        waitForClose: waitForClose,
        code: code,
        reason: reason,
      ),
    );
  }

  @override
  Future<bool> checkAlive(Duration timeout) async {
    if (_stopped || !_started || _socket == null || !_socket!.isOpen || !_registered) {
      return false;
    }
    final socket = _socket;
    // Any answer to the REGISTER, its digest challenge included, proves the
    // socket carries both ways: one round trip, not two (#1436). The
    // registration goes on in the background and renews as usual.
    final heard = Completer<void>();
    final register = _sendRegister(
      expiresSeconds: _config.registerExpires.inSeconds,
      onResponse: (_) {
        if (!heard.isCompleted) heard.complete();
      },
    );
    unawaited(register.then((response) {
      if (response.isSuccess && identical(_socket, socket)) {
        _scheduleRegisterRefresh(_parseRegisterExpires(
          response,
          fallbackSeconds: _config.registerExpires.inSeconds,
        ));
      }
    }, onError: (Object _) {}));
    try {
      await heard.future.timeout(timeout);
      return true;
    } catch (_) {
      // No answer in time: the socket is half-open
    }
    if (identical(_socket, socket)) {
      // Closing a dead socket can take seconds: say at once that this
      // registration is gone, so no waiter takes it for the new one
      if (_registered) {
        _registered = false;
        onUnregistered?.call();
      }
      _reconnect(waitForClose: false);
    }
    return false;
  }

  @override
  void reconnectIfStuck() {
    if (_stopped || !_started || !_connecting) {
      return;
    }
    _abandonIfSlow = true;
    _handshakeWaitTimer ??= Timer(_handshakeWait, _abandonHandshake);
  }

  void _abandonHandshake() {
    _handshakeWaitTimer = null;
    if (_stopped || !_connecting || !(_reconnectWhenOpen || _abandonIfSlow)) {
      return;
    }
    _reconnectWhenOpen = false;
    _abandonIfSlow = false;
    _attempt?.leave(_late);
    _connecting = false;
    // _openSocket moves the generation on: the stuck socket is closed as
    // superseded if it ever opens.
    unawaited(_openSocket());
  }

  Future<void> _reconnectSequence(
    int generation, {
    bool waitForClose = true,
    int code = 1000,
    String reason = 'network changed',
  }) async {
    final hadSocket = _socket != null;
    final closing = _closeCurrentSocket(code, reason);
    if (waitForClose) {
      await closing;
    } else {
      unawaited(closing.catchError((Object _) {}));
    }
    if (_stopped || generation != _connectGeneration) {
      return;
    }
    if (hadSocket) {
      _registered = false;
      onDisconnected?.call(1006, 'network changed');
    }
    if (_stopped || generation != _connectGeneration) {
      return;
    }
    await _openSocket();
  }

  @override
  Future<SipCallSession> invite(
    String target,
    String localSdpOffer, {
    void Function(SipCallSession session)? onCreated,
  }) async {
    // During a server's restart the call waits for the socket (#2311); else a
    // closed socket fails it at once
    final waitForSocket = !_stopped && !isConnected && _restarting;
    if (_stopped || (!isConnected && !waitForSocket)) {
      throw const SipTransactionException('SIP WebSocket is not connected');
    }
    final callId = _randomToken(20);
    final localTag = _randomToken(10);
    final targetUri = 'sip:$target@${_config.domain}';
    final session = _SipClientSession(
      client: this,
      callId: callId,
      direction: CallDirection.outgoing,
      remote: CallParty(number: target),
      localTag: localTag,
      localFrom: _formatLocalFrom(localTag),
      remoteToUri: SipNameAddr(
        uri: SipUri(scheme: 'sip', user: target, host: _config.domain),
      ),
      remoteTarget: targetUri,
    );
    _sessionsByCallId[callId] = session;
    onCreated?.call(session);
    if (waitForSocket) {
      unawaited(_inviteWhenBack(session, localSdpOffer));
    } else {
      session._sendInitialInvite(localSdpOffer);
    }
    return session;
  }

  Future<void> _openSocket() async {
    if (_stopped || _detached || _connecting) {
      return;
    }
    _connecting = true;
    final generation = ++_connectGeneration;
    _stepWatch
      ..reset()
      ..start();
    final attempt = LateSocketAttempt();
    _attempt = attempt;
    try {
      final SipSocket socket;
      try {
        socket = await _connectSocket(
          _config.socketUri,
          headers: _socketHeaders,
        );
        attempt.settle(_late);
      } on Object catch (e) {
        attempt.settle(_late, timedOut: e is SipSocketConnectException && e.timedOut);
        rethrow;
      }
      if (_stopped || generation != _connectGeneration) {
        await socket.close(1000, 'superseded');
        return;
      }
      if (_reconnectWhenOpen) {
        _reconnectWhenOpen = false;
        _cancelHandshakeWait();
        await socket.close(1000, 'network changed');
        _connecting = false;
        if (_stopped || generation != _connectGeneration) {
          return;
        }
        await _openSocket();
        return;
      }
      // A handshake that opened in time is kept
      _abandonIfSlow = false;
      _cancelHandshakeWait();
      _socket = socket;
      _connecting = false;
      _reconnectAttempt = 0;
      _restartRetriesLeft = 0;
      _restarting = false;
      _step(SipStep.socketOpen);
      _awaitingFirstAnswer = true;
      _firstRegisterSent = false;
      _firstAnswerTimer?.cancel();
      _firstAnswerTimer = Timer(_stallTimeout, () => _registerStalled(socket));
      // Hang-ups go out first, then answers and what else waited (#2324)
      _settleHangupWaiters(true);
      scheduleMicrotask(_resendUnconfirmedAnswers);
      scheduleMicrotask(_resendUnansweredInvites);
      _settleSocketWaiters(true);
      _messageSub = socket.messages.listen(_handleRawFrame);
      _startKeepAlive();
      onConnected?.call();
      unawaited(_performRegister());

      unawaited(
        socket.done.then((closeEvent) {
          if (identical(_socket, socket)) {
            _handleSocketClosed(closeEvent);
          }
        }),
      );
    } on SipSocketConnectException catch (e) {
      if (generation == _connectGeneration) {
        _connecting = false;
        _reconnectWhenOpen = false;
        _abandonIfSlow = false;
        _cancelHandshakeWait();
      }
      if (_stopped || generation != _connectGeneration) {
        return;
      }
      final reason = e.httpStatus != null
          ? 'HTTP ${e.httpStatus}: ${e.message}'
          : e.message;
      _handleSocketClosed(SipSocketCloseEvent(code: 1006, reason: reason));
    } catch (e) {
      if (generation == _connectGeneration) {
        _connecting = false;
        _reconnectWhenOpen = false;
        _abandonIfSlow = false;
        _cancelHandshakeWait();
      }
      if (_stopped || generation != _connectGeneration) {
        return;
      }
      _handleSocketClosed(SipSocketCloseEvent(code: 1006, reason: '$e'));
    }
  }

  void _handleSocketClosed(SipSocketCloseEvent closed) {
    var event = closed;
    if (event.code == 4000 && _late.take()) {
      // A handshake this app left opened after this socket: the server kept
      // that one and closed this one. Not another app: connect again, once
      // for each left handshake (#1295), and later each time.
      _reconnectAttempt = _late.taken - 1;
      event = const SipSocketCloseEvent(code: 1006, reason: 'replaced by a late socket of this app');
    }
    _cancelSocketTimers();
    if (_messageSub != null) {
      unawaited(_messageSub!.cancel());
      _messageSub = null;
    }
    final wasOpen = _socket != null;
    _socket = null;
    final wasRegistered = _registered;
    _registered = false;
    // In a server's restart the SIP keeper holds the calls' dialogs: an
    // INVITE's answer comes on the new socket, so a ringing call goes on
    // through the restart and the attempts to reach the server again
    // (#2324)
    final keepInvites =
        (sipCloseKeepsDevice(event.code) || _restarting) && !_stopped;
    if (!keepInvites &&
        !_stopped &&
        !_fatalCloseCodes.contains(event.code)) {
      // The call may ring or be answered there all the same: it ends here
      // and its CANCEL waits for the next socket
      for (final session in _sessionsByCallId.values.toList()) {
        session._giveUpRinging();
      }
    }
    _failAllTransactions(
      'WebSocket closed (${event.code})',
      keep: keepInvites ? (tx) => tx.method == 'INVITE' : null,
    );

    if (_stopped) {
      return;
    }
    // The server restarts and the SIP keeper holds this device's
    // connection to Asterisk (4012), and the registration with it: the
    // socket opens again at once and often, without a backoff (#2311). A
    // move to a newer keeper (4013) is the same, with the first socket at
    // once. Any other close is a lost connection.
    final restart = sipCloseKeepsDevice(event.code);
    _reconnectNow = event.code == sipCloseMoved;
    if (restart) {
      _step(SipStep.serverRestart);
      _restartRetriesLeft = _config.restartRetries;
      _restarting = true;
    } else {
      if (wasOpen) _step(SipStep.socketLost, event.code);
      if (_fatalCloseCodes.contains(event.code)) _endRestart();
    }
    if (wasRegistered && !restart) {
      onUnregistered?.call();
    }
    onDisconnected?.call(event.code, event.reason);

    if (_stopped || _fatalCloseCodes.contains(event.code)) {
      return;
    }
    _scheduleReconnect();
  }

  /// How long a call placed during a server's restart waits for the socket
  /// before it fails (#2311).
  static const Duration callWaitsForSocket = Duration(seconds: 5);

  /// Sends a call's INVITE once the socket is back after a server's restart,
  /// or ends the call as a connection error when it does not come in time.
  Future<void> _inviteWhenBack(_SipClientSession session, String offer) async {
    final open = await _waitForSocket(callWaitsForSocket);
    if (session._ended) {
      return;
    }
    if (open) {
      session._sendInitialInvite(offer);
      return;
    }
    session._finish(
      const SipSessionEnd(
        originator: SipEndOriginator.system,
        cause: 'connection_error',
      ),
    );
  }

  /// The restart is over without the socket: calls that waited for it fail.
  void _endRestart() {
    final wasRestarting = _restarting;
    _restarting = false;
    _restartRetriesLeft = 0;
    _settleSocketWaiters(false);
    if (wasRestarting && !_stopped) {
      // The INVITEs the restart kept: a ringing call ends as a failure, its
      // CANCEL waits for the next socket and a late answer still gets its
      // ACK and BYE; a re-INVITE fails as lost
      final ringing = <String>{};
      for (final session in _sessionsByCallId.values.toList()) {
        final branch = session._activeInitialInvite?.topViaBranch;
        if (session._giveUpRinging() && branch != null) ringing.add(branch);
      }
      _failAllTransactions(
        'The server did not come back',
        keep: (tx) => tx.method != 'INVITE' || ringing.contains(tx.branch),
      );
    }
    _reportHangups();
  }

  /// The socket opened but its first REGISTER had no answer in time: a
  /// fresh socket takes over instead of waiting on one that answers nothing
  /// (#2311). Never while a call is up: its dialog is on this socket. The
  /// socket is given up with [sipCloseComingBack], so the server leaves the
  /// connection to Asterisk to the SIP keeper for the new socket.
  void _registerStalled(SipSocket socket) {
    if (_stopped || !identical(_socket, socket) || !_awaitingFirstAnswer) {
      return;
    }
    if (_sessionsByCallId.values.any((s) => !s._ended)) {
      return;
    }
    _awaitingFirstAnswer = false;
    _step(SipStep.registerStalled);
    final doubled = _stallTimeout * 2;
    const cap = Duration(seconds: 48);
    _stallTimeout = doubled > cap ? cap : doubled;
    _reconnect(
      waitForClose: false,
      code: sipCloseComingBack,
      reason: 'a new socket follows',
    );
  }

  void _scheduleReconnect() {
    _reconnectTimer?.cancel();
    final minMs = _config.reconnectMin.inMilliseconds;
    final maxMs = _config.reconnectMax.inMilliseconds;
    final exponent = min(_reconnectAttempt, 10);
    var delayMs = min(minMs * (1 << exponent), maxMs);
    if (_reconnectNow) {
      // Moved to a newer keeper: the server is up, the new socket opens now
      _reconnectNow = false;
      delayMs = 0;
    } else if (_restartRetriesLeft > 0) {
      // The server comes back within seconds: look every half second, a
      // little apart for each app so they do not all knock at once
      _restartRetriesLeft--;
      delayMs = (_config.restartRetry.inMilliseconds *
              (0.75 + 0.5 * _random.nextDouble()))
          .round();
    } else {
      if (_restarting) _endRestart();
      _reconnectAttempt++;
    }
    _reconnectTimer = Timer(Duration(milliseconds: delayMs), () {
      if (!_stopped && _started) {
        unawaited(_openSocket());
      }
    });
  }

  Future<void> _closeCurrentSocket(int code, String reason) async {
    _cancelSocketTimers();
    if (_messageSub != null) {
      unawaited(_messageSub!.cancel());
      _messageSub = null;
    }
    final socket = _socket;
    _socket = null;
    // A ringing call on a socket this client gives up never rings for good:
    // without any answer for a while it ends with its CANCEL (#2370)
    for (final session in _sessionsByCallId.values.toList()) {
      if (session._ringingOut) session._watchRinging();
    }
    // What waits for an answer on a socket this client gives up goes again
    // on the next one: a BYE above all (#2324). INVITEs keep their
    // transaction, a REGISTER is sent again anyway.
    _failAllTransactions(
      'WebSocket replaced',
      keep: (tx) => tx.method == 'INVITE' || tx.method == 'REGISTER',
    );
    if (socket != null) {
      await socket.close(code, reason);
    }
  }

  /// While the app rests without push, the WebSocket's own pings are enough: each
  /// message costs a phone battery (#3235).
  @override
  set resting(bool on) => _resting = on;
  bool _resting = false;

  void _startKeepAlive() {
    _keepAliveTimer?.cancel();
    if (_config.keepAliveInterval <= Duration.zero) {
      return;
    }
    _keepAliveTimer = Timer.periodic(_config.keepAliveInterval, (_) {
      if (!_resting && _socket != null && _socket!.isOpen) {
        try {
          _socket!.send('\r\n\r\n');
        } catch (_) {
          // Socket close listener handles dropped connections.
        }
      }
    });
  }

  void _cancelSocketTimers() {
    _keepAliveTimer?.cancel();
    _keepAliveTimer = null;
    _firstAnswerTimer?.cancel();
    _firstAnswerTimer = null;
    _awaitingFirstAnswer = false;
    _registerRefreshTimer?.cancel();
    _registerRefreshTimer = null;
  }

  void _cancelTimers() {
    _cancelSocketTimers();
    _cancelHandshakeWait();
    _reconnectTimer?.cancel();
    _reconnectTimer = null;
  }

  void _cancelHandshakeWait() {
    _handshakeWaitTimer?.cancel();
    _handshakeWaitTimer = null;
  }

  Future<void> _performRegister() async {
    if (_awaitingFirstAnswer && !_firstRegisterSent) {
      _firstRegisterSent = true;
      _step(SipStep.registerSent);
    }
    try {
      final response = await _sendRegister(
        expiresSeconds: _config.registerExpires.inSeconds,
        onResponse: (response) {
          if (_awaitingFirstAnswer) {
            _awaitingFirstAnswer = false;
            _firstAnswerTimer?.cancel();
            _firstAnswerTimer = null;
            _step(SipStep.registerAnswer, response.statusCode);
          }
        },
      );
      if (_stopped) {
        return;
      }
      if (response.isSuccess) {
        _registered = true;
        _registerRetryAttempt = 0;
        _stallTimeout = _config.registerAnswerTimeout;
        final granted = _parseRegisterExpires(
          response,
          fallbackSeconds: _config.registerExpires.inSeconds,
        );
        _scheduleRegisterRefresh(granted);
        onRegistered?.call();
      } else {
        _registered = false;
        if (response.statusCode == 408 ||
            response.statusCode == 480 ||
            response.statusCode >= 500) {
          _scheduleRegisterRetry();
        }
        onRegistrationFailed?.call(response.statusCode);
      }
    } catch (_) {
      if (!_stopped) {
        _registered = false;
        _scheduleRegisterRetry();
        onRegistrationFailed?.call(0);
      }
    }
  }

  void _scheduleRegisterRetry() {
    if (_stopped || _socket == null || !_socket!.isOpen) {
      return;
    }
    _registerRefreshTimer?.cancel();
    final minMs = _config.reconnectMin.inMilliseconds;
    final maxMs = _config.reconnectMax.inMilliseconds;
    final exponent = min(_registerRetryAttempt, 10);
    final delayMs = min(minMs * (1 << exponent), maxMs);
    _registerRetryAttempt++;
    _registerRefreshTimer = Timer(Duration(milliseconds: delayMs), () {
      if (!_stopped && _socket != null && _socket!.isOpen) {
        unawaited(_performRegister());
      }
    });
  }

  Future<SipResponse> _sendRegister({
    required int expiresSeconds,
    void Function(SipResponse response)? onResponse,
  }) async {
    final registrarUri = 'sip:${_config.domain}';
    final aor = '<$_localAor>';
    return _sendRequestWithAuth(
      method: 'REGISTER',
      requestUri: registrarUri,
      onResponse: onResponse,
      buildRequest: (String branch, String? authHeaderName, String? authValue) {
        _registerCSeq++;
        final headers = <SipHeader>[
          SipHeader(
            'Via',
            'SIP/2.0/$_viaTransport $_instanceHost;branch=$branch;rport',
          ),
          const SipHeader('Max-Forwards', '70'),
          SipHeader('To', aor),
          SipHeader('From', _formatLocalFrom(_registerFromTag)),
          SipHeader('Call-ID', _registerCallId),
          SipHeader('CSeq', '$_registerCSeq REGISTER'),
          SipHeader('Contact', '<$_contactUri>;expires=$expiresSeconds'),
          SipHeader('Expires', '$expiresSeconds'),
          const SipHeader('Allow', _allowMethods),
          const SipHeader('Supported', 'replaces, outbound'),
          SipHeader('User-Agent', _config.userAgent),
          if (authHeaderName != null && authValue != null)
            SipHeader(authHeaderName, authValue),
        ];
        return SipRequest(
          method: 'REGISTER',
          requestUri: registrarUri,
          headers: headers,
        );
      },
    );
  }

  int _parseRegisterExpires(
    SipResponse response, {
    required int fallbackSeconds,
  }) {
    for (final contact in response.allHeaders('Contact')) {
      final match =
          RegExp(r';\s*expires=(\d+)', caseSensitive: false).firstMatch(contact);
      if (match != null) {
        final parsed = int.tryParse(match.group(1)!);
        if (parsed != null && parsed > 0) {
          return parsed;
        }
      }
    }
    final expiresHeader = response.header('Expires');
    if (expiresHeader != null) {
      final parsed = int.tryParse(expiresHeader.trim());
      if (parsed != null && parsed > 0) {
        return parsed;
      }
    }
    return fallbackSeconds;
  }

  void _scheduleRegisterRefresh(int grantedSeconds) {
    _registerRefreshTimer?.cancel();
    final refreshSeconds = max(15, (grantedSeconds * 0.8).round());
    _registerRefreshTimer = Timer(Duration(seconds: refreshSeconds), () {
      if (!_stopped && _socket != null && _socket!.isOpen) {
        unawaited(_performRegister());
      }
    });
  }

  Future<SipResponse> _sendRequestWithAuth({
    required String method,
    required String requestUri,
    required SipRequest Function(
      String branch,
      String? authHeaderName,
      String? authValue,
    ) buildRequest,
    void Function(SipResponse response)? onProvisional,
    void Function(SipResponse response)? onResponse,
    bool sendAckOnFailure = false,
    bool Function()? stillWanted,
    Future<void> Function()? beforeRetry,
    void Function(SipRequest request)? onSent,
  }) async {
    var attempts = 0;
    String? authHeaderName;
    String? authHeaderValue;

    while (true) {
      final branch = _newBranch();
      final request = buildRequest(branch, authHeaderName, authHeaderValue);
      final response = await _sendTransaction(
        branch: branch,
        request: request,
        onProvisional: onProvisional,
        stillWanted: stillWanted,
        onSent: onSent,
      );
      onResponse?.call(response);

      if ((response.statusCode == 401 || response.statusCode == 407) &&
          attempts < 2) {
        if (sendAckOnFailure) {
          _sendNon2xxAck(request, response);
        }
        final isProxy = response.statusCode == 407;
        final challengeHeaders = response.allHeaders(
          isProxy ? 'Proxy-Authenticate' : 'WWW-Authenticate',
        );
        final challenge = _selectChallenge(challengeHeaders);
        if (challenge == null) {
          return response;
        }
        if (attempts > 0 && !challenge.stale) {
          return response;
        }
        final builtAuth = _digest.tryBuildAuthorization(
          challenge: challenge,
          username: _config.username,
          password: _password,
          method: method,
          uri: requestUri,
        );
        await beforeRetry?.call();
        // A call given up meanwhile never starts to ring
        if (builtAuth == null || (stillWanted != null && !stillWanted())) {
          return response;
        }
        attempts++;
        authHeaderName = isProxy ? 'Proxy-Authorization' : 'Authorization';
        authHeaderValue = builtAuth;
        continue;
      }

      if (sendAckOnFailure && response.isFailure) {
        _sendNon2xxAck(request, response);
      }
      return response;
    }
  }

  Future<SipResponse> _sendTransaction({
    required String branch,
    required SipRequest request,
    void Function(SipResponse response)? onProvisional,
    bool Function()? stillWanted,
    void Function(SipRequest request)? onSent,
  }) {
    if (_socket == null || !_socket!.isOpen) {
      if (!_restarting || _stopped) {
        return Future<SipResponse>.error(_notOpen);
      }
      // The server restarts: the request waits for the new socket (#2324)
      return _waitForSocket(dialogWaitsForSocket).then((open) {
        if (!open) throw _notOpen;
        // A hold or a key of a call hung up meanwhile never goes out
        if (stillWanted != null && !stillWanted()) {
          throw const SipTransactionException('Session already ended');
        }
        return _sendTransaction(
          branch: branch,
          request: request,
          onProvisional: onProvisional,
          stillWanted: stillWanted,
          onSent: onSent,
        );
      });
    }
    final completer = Completer<SipResponse>();
    final tx = _ClientTransaction(
      branch: branch,
      method: request.method,
      completer: completer,
      onProvisional: onProvisional,
    );
    _transactions[branch] = tx;
    tx.timer = Timer(_config.transactionTimeout, () {
      // A call's INVITE may still arrive, as on a connection that stalls: the
      // call ends with its CANCEL behind it, and a late answer is ended too
      for (final session in _sessionsByCallId.values.toList()) {
        if (session._activeInitialInvite?.topViaBranch == branch) {
          session._giveUpRinging();
        }
      }
      if (tx.kept) {
        return;
      }
      if (_transactions.remove(branch) != null && !completer.isCompleted) {
        completer.completeError(
          const SipTransactionException(
            'SIP transaction timed out',
            reasonPhrase: 'Request Timeout',
          ),
        );
      }
    });
    onSent?.call(request);
    _sendRaw(request.serialize());
    return completer.future;
  }

  static const SipTransactionException _notOpen = SipTransactionException(
    'SIP WebSocket is not open',
    connectionLost: true,
  );

  void _sendNon2xxAck(SipRequest original, SipResponse failure) {
    final headers = <SipHeader>[
      for (final via in original.allHeaders('Via')) SipHeader('Via', via),
      const SipHeader('Max-Forwards', '70'),
      for (final route in original.allHeaders('Route'))
        SipHeader('Route', route),
      if (failure.header('To') != null)
        SipHeader('To', failure.header('To')!)
      else if (original.header('To') != null)
        SipHeader('To', original.header('To')!),
      if (original.header('From') != null)
        SipHeader('From', original.header('From')!),
      if (original.header('Call-ID') != null)
        SipHeader('Call-ID', original.header('Call-ID')!),
      if (original.cseq != null)
        SipHeader('CSeq', '${original.cseq!.sequence} ACK'),
      SipHeader('User-Agent', _config.userAgent),
    ];
    _sendRaw(
      SipRequest(
        method: 'ACK',
        requestUri: original.requestUri,
        headers: headers,
      ).serialize(),
    );
  }

  void _sendRaw(String frame) {
    final socket = _socket;
    if (socket == null || !socket.isOpen) {
      return;
    }
    try {
      socket.send(frame);
    } catch (_) {
      // Closed socket triggers disconnect callback.
    }
  }

  void _failAllTransactions(
    String reason, {
    bool Function(_ClientTransaction tx)? keep,
    bool stopping = false,
  }) {
    final pending = _transactions.values
        .where((tx) => stopping || !tx.kept)
        .where((tx) => keep == null || !keep(tx))
        .toList();
    for (final tx in pending) {
      _transactions.remove(tx.branch);
      tx.timer?.cancel();
      if (!tx.completer.isCompleted) {
        tx.completer.completeError(
          SipTransactionException(reason, connectionLost: true),
        );
      }
    }
  }

  DigestChallenge? _selectChallenge(List<String> headers) {
    DigestChallenge? fallbackMd5;
    for (final raw in headers) {
      final parsed = DigestChallenge.tryParse(raw);
      if (parsed == null || !parsed.isSupported) {
        continue;
      }
      if (parsed.canonicalAlgorithm == 'SHA-256') {
        return parsed;
      }
      fallbackMd5 ??= parsed;
    }
    return fallbackMd5;
  }

  void _handleRawFrame(String raw) {
    // RFC 5626 keep-alive: Asterisk sends double CRLF; client replies single CRLF.
    if (raw == '\r\n\r\n') {
      _sendRaw('\r\n');
      return;
    }
    if (raw == '\r\n' || raw.trim().isEmpty) {
      return;
    }

    try {
      final message = SipMessage.tryParse(raw);
      if (message == null) {
        return;
      }

      switch (message) {
        case SipResponse():
          _handleResponse(message);
        case SipRequest():
          _handleRequest(message);
      }
    } catch (_) {
      // Drop unexpected malformed frames from the socket without crashing.
    }
  }

  void _handleResponse(SipResponse response) {
    final branch = response.topViaBranch;
    if (branch != null) {
      // A CANCEL shares its INVITE's branch: a response belongs to the
      // transaction of its CSeq method too (RFC 3261 17.1.3, #2371)
      final tx = _transactions[branch];
      if (tx != null && tx.method == response.cseq?.method) {
        if (response.isProvisional) {
          // Reset transaction timer while provisional responses keep arriving
          // (for example ringing an outgoing INVITE longer than 32s).
          if (tx.method == 'INVITE') {
            tx.timer?.cancel();
            tx.timer = null;
          }
          tx.onProvisional?.call(response);
          return;
        }
        _transactions.remove(branch);
        tx.timer?.cancel();
        if (!tx.completer.isCompleted) {
          tx.completer.complete(response);
        }
        return;
      }
    }

    // Handle retransmitted 2xx for an established INVITE dialog by resending ACK.
    if (response.isSuccess && response.cseq?.method == 'INVITE') {
      final callId = response.callId;
      if (callId != null) {
        _sessionsByCallId[callId]?._handleRetransmitted2xx(response);
      }
    }
  }

  void _handleRequest(SipRequest request) {
    switch (request.method) {
      case 'OPTIONS':
        _replySimple(request, 200, 'OK', includeAllow: true);
        onChecked?.call();
        return;
      case 'INVITE':
        _handleIncomingInvite(request);
        return;
      case 'CANCEL':
        _handleIncomingCancel(request);
        return;
      case 'ACK':
        final callId = request.callId;
        if (callId != null) {
          _sessionsByCallId[callId]?._handleIncomingAck(request);
        }
        return;
      case 'BYE':
        final callId = request.callId;
        final session = callId == null ? null : _sessionsByCallId[callId];
        if (session == null) {
          _replySimple(request, 481, 'Call/Transaction Does Not Exist');
          return;
        }
        _replySimple(request, 200, 'OK');
        session._handleIncomingBye(request);
        return;
      case 'UPDATE':
        final callId = request.callId;
        final session = callId == null ? null : _sessionsByCallId[callId];
        if (session == null) {
          _replySimple(request, 481, 'Call/Transaction Does Not Exist');
          return;
        }
        unawaited(session._handleIncomingUpdate(request));
        return;
      case 'NOTIFY':
        final callId = request.callId;
        final session = callId == null ? null : _sessionsByCallId[callId];
        if (session == null) {
          _replySimple(request, 200, 'OK');
          return;
        }
        _replySimple(request, 200, 'OK');
        session._handleIncomingNotify(request);
        return;
      case 'INFO':
        _replySimple(request, 200, 'OK');
        return;
      default:
        _replySimple(request, 405, 'Method Not Allowed', includeAllow: true);
        return;
    }
  }

  void _handleIncomingInvite(SipRequest request) {
    final callId = request.callId;
    if (callId == null || callId.isEmpty) {
      _replySimple(request, 400, 'Bad Request');
      return;
    }
    final to = request.to;
    final hasToTag = to?.tag != null && to!.tag!.isNotEmpty;

    if (hasToTag) {
      final session = _sessionsByCallId[callId];
      if (session == null) {
        _replySimple(request, 481, 'Call/Transaction Does Not Exist');
        return;
      }
      unawaited(session._handleIncomingReInvite(request));
      return;
    }

    // Ignore duplicate initial INVITE retransmissions for an existing session.
    if (_sessionsByCallId.containsKey(callId)) {
      return;
    }

    final from = request.from;
    if (from == null || from.tag == null) {
      _replySimple(request, 400, 'Bad Request');
      return;
    }

    final localTag = _randomToken(10);
    final party = _extractRemoteParty(request);
    final remoteTarget =
        request.contact?.uri.toUriString() ?? from.uri.toUriString();
    final routeSet = request.allHeaders('Record-Route');

    final localToWithTag = (to ??
            SipNameAddr(
              uri: SipUri(
                scheme: 'sip',
                user: _config.username,
                host: _config.domain,
              ),
            ))
        .withTag(localTag);

    final takeHeader = request.header('X-NeoPBX-Take')?.trim();
    final callHeader = request.header('X-NeoPBX-Call')?.trim();
    final session = _SipClientSession(
      client: this,
      callId: callId,
      direction: CallDirection.incoming,
      remote: party,
      localTag: localTag,
      localFrom: localToWithTag.format(),
      remoteToUri: from,
      remoteTarget: remoteTarget,
      remoteTag: from.tag,
      routeSet: routeSet,
      initialInvite: request,
      initialRemoteSdp: request.body.isEmpty ? null : request.body,
      takeCallId: (takeHeader != null && takeHeader.isNotEmpty)
          ? takeHeader
          : null,
      serverCallId: (callHeader != null && callHeader.isNotEmpty)
          ? callHeader
          : (takeHeader != null && takeHeader.isNotEmpty)
              ? takeHeader
              : null,
    );
    _sessionsByCallId[callId] = session;

    _replyToRequest(request, 100, 'Trying');
    _replyToRequest(
      request,
      180,
      'Ringing',
      localTag: localTag,
      includeContact: true,
    );

    onIncomingCall?.call(session);
  }

  void _handleIncomingCancel(SipRequest request) {
    final callId = request.callId;
    final session = callId == null ? null : _sessionsByCallId[callId];
    if (session == null || session.direction != CallDirection.incoming) {
      _replySimple(request, 481, 'Call/Transaction Does Not Exist');
      return;
    }
    _replyToRequest(request, 200, 'OK', localTag: session._localTag);
    session._handleIncomingCancel(request);
  }

  CallParty _extractRemoteParty(SipRequest request) {
    final pai = request.pAssertedIdentity;
    if (pai != null && (pai.uri.user ?? '').isNotEmpty) {
      return CallParty(
        number: pai.uri.user!,
        displayName: pai.displayName,
      );
    }
    final from = request.from;
    return CallParty(
      number: from?.uri.user ?? '',
      displayName: from?.displayName ?? '',
    );
  }

  void _replySimple(
    SipRequest request,
    int statusCode,
    String reasonPhrase, {
    bool includeAllow = false,
  }) {
    _replyToRequest(
      request,
      statusCode,
      reasonPhrase,
      localTag: request.to?.tag ?? _randomToken(8),
      includeAllow: includeAllow,
    );
  }

  void _replyToRequest(
    SipRequest request,
    int statusCode,
    String reasonPhrase, {
    String? localTag,
    bool includeContact = false,
    bool includeAllow = false,
    String? contentType,
    String body = '',
  }) {
    _sendRaw(
      _responseFrame(
        request,
        statusCode,
        reasonPhrase,
        localTag: localTag,
        includeContact: includeContact,
        includeAllow: includeAllow,
        contentType: contentType,
        body: body,
      ),
    );
  }

  String _responseFrame(
    SipRequest request,
    int statusCode,
    String reasonPhrase, {
    String? localTag,
    bool includeContact = false,
    bool includeAllow = false,
    String? contentType,
    String body = '',
  }) {
    var toValue = request.header('To') ?? '';
    if (localTag != null && statusCode > 100) {
      final parsedTo = SipNameAddr.tryParse(toValue);
      if (parsedTo != null && (parsedTo.tag == null || parsedTo.tag!.isEmpty)) {
        toValue = parsedTo.withTag(localTag).format();
      }
    }

    final headers = <SipHeader>[
      for (final via in request.allHeaders('Via')) SipHeader('Via', via),
      for (final rr in request.allHeaders('Record-Route'))
        SipHeader('Record-Route', rr),
      if (request.header('From') != null)
        SipHeader('From', request.header('From')!),
      SipHeader('To', toValue),
      if (request.header('Call-ID') != null)
        SipHeader('Call-ID', request.header('Call-ID')!),
      if (request.header('CSeq') != null)
        SipHeader('CSeq', request.header('CSeq')!),
      if (includeContact) SipHeader('Contact', '<$_contactUri>'),
      if (includeAllow) const SipHeader('Allow', _allowMethods),
      if (includeAllow || includeContact)
        const SipHeader('Supported', 'replaces'),
      SipHeader('User-Agent', _config.userAgent),
      if (contentType != null) SipHeader('Content-Type', contentType),
    ];

    return SipResponse(
      statusCode: statusCode,
      reasonPhrase: reasonPhrase,
      headers: headers,
      body: body,
    ).serialize();
  }

  void _removeSession(String callId) {
    _sessionsByCallId.remove(callId);
  }

  String _newBranch() => 'z9hG4bK${_randomToken(14)}';

  String _randomToken(int length) {
    const chars = 'abcdefghijklmnopqrstuvwxyz0123456789';
    final buf = StringBuffer();
    for (var i = 0; i < length; i++) {
      buf.write(chars[_random.nextInt(chars.length)]);
    }
    return buf.toString();
  }
}

class _PendingHangup {
  _PendingHangup({required this.bye});

  final bool bye;
  bool reported = false;
}

class _ClientTransaction {
  _ClientTransaction({
    required this.branch,
    required this.method,
    required this.completer,
    this.onProvisional,
  });

  final String branch;
  final String method;
  final Completer<SipResponse> completer;
  final void Function(SipResponse response)? onProvisional;
  Timer? timer;

  // The INVITE of a call given up or cancelled while the socket was down:
  // its answer, however late, still gets its ACK and BYE (#2324). Only a
  // stop ends it.
  bool kept = false;
}

class _SipClientSession implements SipCallSession {
  _SipClientSession({
    required SipClient client,
    required String callId,
    required this.direction,
    required CallParty remote,
    required String localTag,
    required String localFrom,
    required SipNameAddr remoteToUri,
    required String remoteTarget,
    String? remoteTag,
    List<String> routeSet = const <String>[],
    SipRequest? initialInvite,
    this.initialRemoteSdp,
    this.takeCallId,
    this.serverCallId,
  })  : _client = client,
        _callId = callId,
        _remote = remote,
        _localTag = localTag,
        _localFrom = localFrom,
        _remoteToUri = remoteToUri,
        _remoteTarget = remoteTarget,
        _remoteTag = remoteTag,
        _routeSet = List<String>.from(routeSet),
        _initialInvite = initialInvite;

  final SipClient _client;
  final String _callId;
  @override
  final CallDirection direction;
  CallParty _remote;
  final String _localTag;
  final String _localFrom;
  final SipNameAddr _remoteToUri;
  String _remoteTarget;
  String? _remoteTag;
  List<String> _routeSet;
  final SipRequest? _initialInvite;
  @override
  final String? initialRemoteSdp;
  @override
  final String? takeCallId;
  @override
  final String? serverCallId;

  int _cseq = 0;
  SipRequest? _activeInitialInvite;
  bool _confirmed = false;
  bool _answered = false;
  bool _ended = false;
  bool _provisionalSeen = false;
  bool _cancelPending = false;
  bool _cancelSent = false;
  bool _awaitingAckAnswer = false;
  int? _last2xxCSeq;

  /// The re-INVITEs no answer came for yet, and the socket each went out on.
  final List<({int cseq, SipSocket? socket})> _unansweredReInvites = [];
  // The 200 OK that answered this call, sent again on a new socket until
  // the ACK comes (#2324)
  String? _answerFrame;
  Timer? _answerTimer;
  Duration _answerWaited = Duration.zero;

  @override
  String get id => _callId;

  @override
  CallParty get remote => _remote;

  @override
  SipReplacesTarget? get replacesTarget {
    if (_remoteTag == null || _remoteTag!.isEmpty) {
      return null;
    }
    return SipReplacesTarget(
      callId: _callId,
      remoteTag: _remoteTag!,
      localTag: _localTag,
    );
  }

  @override
  void Function(int statusCode, String? remoteSdp)? onProgress;

  @override
  FutureOr<void> Function(String remoteSdp)? onAccepted;

  @override
  void Function()? onConfirmed;

  @override
  void Function(SipSessionEnd end)? onEnded;

  @override
  Future<String> Function(String? remoteSdp, CallParty? updatedParty)?
      onRemoteReInvite;

  @override
  FutureOr<void> Function(String remoteSdp)? onRemoteAckAnswer;

  @override
  Future<String> Function()? onNewOffer;

  @override
  void Function(CallParty party)? onRemoteIdentityUpdate;

  @override
  void Function(bool ok, int? statusCode)? onTransferResult;

  String get _remoteToFormatted {
    if (_remoteTag != null && _remoteTag!.isNotEmpty) {
      return _remoteToUri.withTag(_remoteTag!).format();
    }
    return _remoteToUri.format();
  }

  void _sendInitialInvite(String localSdpOffer) {
    unawaited(_runInitialInvite(localSdpOffer));
  }

  Future<void> _runInitialInvite(String localSdpOffer) async {
    var offer = localSdpOffer;
    try {
      final response = await _client._sendRequestWithAuth(
        method: 'INVITE',
        requestUri: _remoteTarget,
        sendAckOnFailure: true,
        stillWanted: () => !_ended,
        // The challenge came: the network carries again
        beforeRetry: () async {
          final newOffer = onNewOffer;
          if (!_ended && newOffer != null && !hasAddress(offer)) {
            offer = await newOffer();
          }
        },
        buildRequest:
            (String branch, String? authHeaderName, String? authValue) {
          _cseq++;
          final req = SipRequest(
            method: 'INVITE',
            requestUri: _remoteTarget,
            headers: <SipHeader>[
              SipHeader(
                'Via',
                'SIP/2.0/${_client._viaTransport} ${_client._instanceHost};'
                    'branch=$branch;rport',
              ),
              const SipHeader('Max-Forwards', '70'),
              SipHeader('To', _remoteToFormatted),
              SipHeader('From', _localFrom),
              SipHeader('Call-ID', _callId),
              SipHeader('CSeq', '$_cseq INVITE'),
              SipHeader('Contact', '<${_client._contactUri}>'),
              const SipHeader('Allow', _allowMethods),
              const SipHeader('Supported', 'replaces'),
              SipHeader('User-Agent', _client._config.userAgent),
              const SipHeader('Content-Type', 'application/sdp'),
              if (authHeaderName != null && authValue != null)
                SipHeader(authHeaderName, authValue),
            ],
            body: offer,
          );
          _activeInitialInvite = req;
          return req;
        },
        onProvisional: (SipResponse resp) {
          if (!_provisionalSeen) _client.onDelivery?.call(_callId, SipDelivery.inviteAnswered);
          _provisionalSeen = true;
          if (_ringingWatch != null) _watchRinging();
          _updateDialogFromResponse(resp);
          if (_cancelPending && !_cancelSent) {
            _sendCancel();
            return;
          }
          if (_ended) {
            return;
          }
          if (resp.statusCode == 180 || resp.statusCode == 183) {
            final sdp = resp.statusCode == 183 && resp.body.isNotEmpty
                ? resp.body
                : null;
            onProgress?.call(resp.statusCode, sdp);
          }
        },
      );

      if (_ended) {
        if (response.isSuccess) {
          _updateDialogFromResponse(response);
          _send2xxAck(response);
          unawaited(_sendBye());
        }
        return;
      }

      if (response.isSuccess) {
        _updateDialogFromResponse(response);
        _answered = true;
        _last2xxCSeq = response.cseq?.sequence;
        _send2xxAck(response);
        await onAccepted?.call(response.body);
        if (_ended) {
          return;
        }
        _confirmed = true;
        if (_cancelPending) {
          unawaited(hangup());
          return;
        }
        onConfirmed?.call();
      } else {
        _finish(
          SipSessionEnd(
            originator: SipEndOriginator.remote,
            statusCode: response.statusCode,
            reasonPhrase: response.reasonPhrase,
            cause: _causeFromStatus(response.statusCode),
            answeredElsewhere:
                isAnsweredElsewhereReason(response.header('Reason')),
          ),
        );
      }
    } on SipTransactionException catch (e) {
      if (!_ended) {
        _finish(
          SipSessionEnd(
            originator: SipEndOriginator.system,
            statusCode: e.statusCode,
            reasonPhrase: e.reasonPhrase,
            cause: e.statusCode == 408 ? 'no_answer' : 'connection_error',
          ),
        );
      }
    } catch (_) {
      if (!_ended) {
        _finish(
          const SipSessionEnd(
            originator: SipEndOriginator.system,
            cause: 'connection_error',
          ),
        );
        // Whoever answered is not left on a line without sound. An emergency
        // call that left without an address stays there: the number is seen
        if (_answered && hasAddress(offer)) unawaited(_sendBye());
      }
    }
  }

  void _updateDialogFromResponse(SipResponse response) {
    final toTag = response.to?.tag;
    if (toTag != null && toTag.isNotEmpty) {
      _remoteTag = toTag;
    }
    final contactUri = response.contact?.uri.toUriString();
    if (contactUri != null && contactUri.isNotEmpty) {
      _remoteTarget = contactUri;
    }
    final recordRoutes = response.allHeaders('Record-Route');
    if (recordRoutes.isNotEmpty) {
      _routeSet = recordRoutes.reversed.toList();
    }
    final pai = response.pAssertedIdentity;
    if (pai != null && (pai.uri.user ?? '').isNotEmpty) {
      final nextParty = CallParty(
        number: pai.uri.user!,
        displayName: pai.displayName,
      );
      if (nextParty != _remote) {
        _remote = nextParty;
        onRemoteIdentityUpdate?.call(nextParty);
      }
    }
  }

  void _send2xxAck(SipResponse response) =>
      _sendAck(response.cseq?.sequence ?? _cseq);

  void _sendAck(int seq) {
    final branch = _client._newBranch();
    final headers = <SipHeader>[
      SipHeader(
        'Via',
        'SIP/2.0/${_client._viaTransport} ${_client._instanceHost};'
            'branch=$branch;rport',
      ),
      const SipHeader('Max-Forwards', '70'),
      for (final route in _routeSet) SipHeader('Route', route),
      SipHeader('To', _remoteToFormatted),
      SipHeader('From', _localFrom),
      SipHeader('Call-ID', _callId),
      SipHeader('CSeq', '$seq ACK'),
      SipHeader('User-Agent', _client._config.userAgent),
    ];
    _client._sendRaw(
      SipRequest(
        method: 'ACK',
        requestUri: _remoteTarget,
        headers: headers,
      ).serialize(),
    );
  }

  void _handleRetransmitted2xx(SipResponse response) {
    if (_last2xxCSeq != null && response.cseq?.sequence == _last2xxCSeq) {
      _send2xxAck(response);
    }
  }

  void _sendCancel() {
    if (_cancelSent) {
      return;
    }
    final invite = _activeInitialInvite;
    if (invite == null) {
      return;
    }
    final via = invite.header('Via');
    final seq = invite.cseq?.sequence;
    if (via == null || seq == null) {
      return;
    }
    _cancelSent = true;
    final cancelReq = SipRequest(
      method: 'CANCEL',
      requestUri: invite.requestUri,
      headers: <SipHeader>[
        SipHeader('Via', via),
        const SipHeader('Max-Forwards', '70'),
        if (invite.header('To') != null) SipHeader('To', invite.header('To')!),
        SipHeader('From', _localFrom),
        SipHeader('Call-ID', _callId),
        SipHeader('CSeq', '$seq CANCEL'),
        SipHeader('User-Agent', _client._config.userAgent),
      ],
    );
    _client._sendHangupFrame(_callId, cancelReq.serialize());
  }

  @override
  Future<void> answer(String localSdpAnswer) async {
    if (_ended || direction != CallDirection.incoming) {
      return;
    }
    final invite = _initialInvite;
    if (invite == null) {
      return;
    }
    if (!_client.isConnected) {
      // The server restarts: the answer waits for the new socket, and fails
      // when it does not come (#2324)
      final open =
          await _client._waitForSocket(SipClient.dialogWaitsForSocket);
      if (_ended) {
        return;
      }
      if (!open) {
        throw SipClient._notOpen;
      }
    }
    _answered = true;
    final frame = _client._responseFrame(
      invite,
      200,
      'OK',
      localTag: _localTag,
      includeContact: true,
      includeAllow: true,
      contentType: 'application/sdp',
      body: localSdpAnswer,
    );
    _answerFrame = frame;
    _client._sendRaw(frame);
    _resendAnswerAfter(const Duration(milliseconds: 500));
  }

  /// Sends the 200 OK again until the ACK comes, every T1 doubling up to
  /// T2, and gives up after 64*T1 with a BYE (RFC 3261 13.3.1.4, #2324).
  void _resendAnswerAfter(Duration wait) {
    _answerTimer?.cancel();
    _answerTimer = Timer(wait, () {
      if (_ended || _confirmed) return;
      _answerWaited += wait;
      const giveUp = Duration(seconds: 32);
      if (_answerWaited >= giveUp) {
        _finish(
          const SipSessionEnd(
            originator: SipEndOriginator.system,
            cause: 'connection_error',
          ),
        );
        unawaited(_sendBye());
        _client.onDelivery?.call(_callId, SipDelivery.answerUnconfirmed);
        return;
      }
      if (_client.isConnected) _client._sendRaw(_answerFrame!);
      const t2 = Duration(seconds: 4);
      var next = wait * 2 > t2 ? t2 : wait * 2;
      final left = giveUp - _answerWaited;
      if (next > left) next = left;
      _resendAnswerAfter(next);
    });
  }

  /// Placed from here, not answered, not ended: it rings there.
  bool get _ringingOut =>
      !_ended && direction == CallDirection.outgoing && !_answered;

  /// Rings here, not answered, not ended.
  bool get _ringingIn =>
      !_ended && direction == CallDirection.incoming && !_answered;

  Timer? _ringingWatch;

  /// How long a ringing call whose socket the client replaced waits for any
  /// answer before it gives up (#2370).
  static const Duration ringingAfterReplaceLimit = Duration(minutes: 3);

  /// Watches a ringing call after its socket was replaced: each response
  /// starts the time again.
  void _watchRinging() {
    _ringingWatch?.cancel();
    _ringingWatch = Timer(ringingAfterReplaceLimit, () {
      _ringingWatch = null;
      _giveUpRinging();
    });
  }

  /// A ringing outgoing call whose server does not answer or did not come
  /// back: it ends as a failure, and its CANCEL goes out now or waits for the
  /// next socket. True when it was one.
  bool _giveUpRinging() {
    if (_ended || direction != CallDirection.outgoing || _answered) {
      return false;
    }
    _cancelPending = true;
    _client._keepInvite(_activeInitialInvite?.topViaBranch);
    _sendCancel();
    _finish(
      const SipSessionEnd(
        originator: SipEndOriginator.system,
        cause: 'connection_error',
      ),
    );
    return true;
  }

  @override
  Future<void> hangup({
    int rejectStatusCode = 603,
    String? rejectReason,
  }) async {
    if (_ended) {
      return;
    }

    if (direction == CallDirection.incoming && !_answered) {
      final invite = _initialInvite;
      if (invite != null) {
        _client._sendHangupFrame(
          _callId,
          _client._responseFrame(
            invite,
            rejectStatusCode,
            rejectReason ??
                (rejectStatusCode == 603 ? 'Decline' : 'Busy Here'),
            localTag: _localTag,
          ),
        );
      }
      _finish(
        SipSessionEnd(
          originator: SipEndOriginator.local,
          statusCode: rejectStatusCode,
          cause: rejectStatusCode == 603 ? 'declined' : 'terminated',
        ),
      );
      return;
    }

    if (direction == CallDirection.outgoing && !_answered) {
      _cancelPending = true;
      // An answer that crosses the CANCEL, however late, gets its ACK and BYE
      _client._keepInvite(_activeInitialInvite?.topViaBranch);
      if (_provisionalSeen) {
        _sendCancel();
      } else {
        Timer(const Duration(milliseconds: 200), () {
          if (_cancelPending && !_cancelSent && !_answered) {
            _sendCancel();
          }
        });
      }
      _finish(
        const SipSessionEnd(
          originator: SipEndOriginator.local,
          cause: 'canceled',
        ),
      );
      return;
    }

    _finish(
      const SipSessionEnd(
        originator: SipEndOriginator.local,
        cause: 'terminated',
      ),
    );
    // Without a socket the call has ended here at once, and its BYE waits
    // for the next one (#2324)
    final bye = _sendBye();
    if (_client.isConnected) {
      await bye;
    } else {
      unawaited(bye);
    }
  }

  /// Sends the BYE until an answer comes: on the next socket when none is
  /// open or the socket closes under it. Never dropped while the client
  /// runs (#2324).
  Future<void> _sendBye() async {
    if (_remoteTag == null || _remoteTag!.isEmpty) {
      return;
    }
    var sent = false;
    try {
      while (await _client._socketForHangup(_callId, bye: true)) {
        try {
          await _sendInDialogRequest(method: 'BYE');
          sent = true;
          return;
        } on SipTransactionException catch (e) {
          if (!e.connectionLost) {
            // A refusal or a timeout: it reached the server or never will
            sent = e.statusCode != 0;
            return;
          }
        }
      }
    } catch (_) {
      // Best effort from here
    } finally {
      _client._hangupDone(_callId, sent: sent);
    }
  }

  @override
  Future<String> sendReInvite(String localSdpOffer) async {
    if (_ended) {
      throw const SipTransactionException('Session already ended');
    }
    for (final lost in _unansweredReInvites) {
      if (!identical(lost.socket, _client._socket)) {
        // Asterisk's answer went to a socket that is gone. Until it has the
        // ACK for it, it refuses every other offer (500 Another INVITE
        // transaction). Should it not have answered yet, the ACK does nothing
        _sendAck(lost.cseq);
      }
    }
    ({int cseq, SipSocket? socket})? offered;
    final response = await _sendInDialogRequest(
      method: 'INVITE',
      contentType: 'application/sdp',
      body: localSdpOffer,
      sendAckOnFailure: true,
      onSent: (request) {
        // Challenged, it goes out again with another number: the last counts
        _unansweredReInvites.remove(offered);
        final now = (cseq: request.cseq!.sequence, socket: _client._socket);
        _unansweredReInvites.add(now);
        offered = now;
      },
    );
    final answered = offered!.cseq;
    if (response.isSuccess) {
      // It took this one, so none before it is open any more
      _unansweredReInvites.removeWhere((r) => r.cseq <= answered);
    } else {
      _unansweredReInvites.remove(offered);
    }
    if (!response.isSuccess) {
      throw SipTransactionException(
        're-INVITE rejected',
        statusCode: response.statusCode,
        reasonPhrase: response.reasonPhrase,
      );
    }
    _updateDialogFromResponse(response);
    // The answer to an offer given up can come after that to a newer one
    _last2xxCSeq =
        max(_last2xxCSeq ?? 0, response.cseq?.sequence ?? answered);
    _send2xxAck(response);
    return response.body;
  }

  @override
  Future<void> sendDtmfInfo(String tone, {int durationMs = 100}) async {
    if (_ended) {
      return;
    }
    var expired = false;
    final response = await _sendInDialogRequest(
      method: 'INFO',
      contentType: 'application/dtmf-relay',
      body: 'Signal=$tone\r\nDuration=$durationMs\r\n',
      stillWanted: () => !expired,
    ).timeout(SipCallSession.dtmfTimeout, onTimeout: () {
      // The socket may still open or an authentication challenge arrive.
      expired = true;
      throw const SipTransactionException('DTMF key expired');
    });
    if (!response.isSuccess) {
      throw SipTransactionException(
        'SIP INFO DTMF rejected',
        statusCode: response.statusCode,
        reasonPhrase: response.reasonPhrase,
      );
    }
  }

  @override
  Future<void> refer(String target, {SipReplacesTarget? replaces}) async {
    if (_ended) {
      throw const SipTransactionException('Session already ended');
    }
    if (target.isEmpty ||
        RegExp(r'[\x00-\x20\x7f<>";?]').hasMatch(target)) {
      throw ArgumentError.value(target, 'target', 'Invalid SIP REFER target');
    }
    final targetUri = target.startsWith('sip:') || target.startsWith('sips:')
        ? target
        : 'sip:$target@${_client._config.domain}';
    final referTo = replaces != null
        ? '<$targetUri?Replaces=${Uri.encodeComponent(replaces.toHeaderValue())}>'
        : '<$targetUri>';
    final referredBy = '<${_client._localAor}>';

    try {
      final response = await _sendInDialogRequest(
        method: 'REFER',
        extraHeaders: <SipHeader>[
          SipHeader('Refer-To', referTo),
          SipHeader('Referred-By', referredBy),
        ],
      );
      if (!response.isSuccess) {
        onTransferResult?.call(false, response.statusCode);
      }
    } catch (_) {
      onTransferResult?.call(false, null);
    }
  }

  Future<SipResponse> _sendInDialogRequest({
    required String method,
    List<SipHeader> extraHeaders = const <SipHeader>[],
    String? contentType,
    String body = '',
    bool sendAckOnFailure = false,
    bool Function()? stillWanted,
    void Function(SipRequest request)? onSent,
  }) {
    return _client._sendRequestWithAuth(
      onSent: onSent,
      method: method,
      requestUri: _remoteTarget,
      sendAckOnFailure: sendAckOnFailure,
      // Only a BYE goes out for a call that ended while its request waited
      stillWanted: method == 'BYE'
          ? null
          : () => !_ended && (stillWanted?.call() ?? true),
      buildRequest:
          (String branch, String? authHeaderName, String? authValue) {
        _cseq++;
        return SipRequest(
          method: method,
          requestUri: _remoteTarget,
          headers: <SipHeader>[
            SipHeader(
              'Via',
              'SIP/2.0/${_client._viaTransport} ${_client._instanceHost};'
                  'branch=$branch;rport',
            ),
            const SipHeader('Max-Forwards', '70'),
            for (final route in _routeSet) SipHeader('Route', route),
            SipHeader('To', _remoteToFormatted),
            SipHeader('From', _localFrom),
            SipHeader('Call-ID', _callId),
            SipHeader('CSeq', '$_cseq $method'),
            SipHeader('Contact', '<${_client._contactUri}>'),
            const SipHeader('Allow', _allowMethods),
            const SipHeader('Supported', 'replaces'),
            SipHeader('User-Agent', _client._config.userAgent),
            ...extraHeaders,
            if (contentType != null) SipHeader('Content-Type', contentType),
            if (authHeaderName != null && authValue != null)
              SipHeader(authHeaderName, authValue),
          ],
          body: body,
        );
      },
    );
  }

  void _handleIncomingAck(SipRequest request) {
    if (_ended) {
      return;
    }
    if (!_confirmed && _answered) {
      _confirmed = true;
      onConfirmed?.call();
    }
    if (_awaitingAckAnswer) {
      _awaitingAckAnswer = false;
      if (request.body.isNotEmpty) {
        final handler = onRemoteAckAnswer;
        if (handler != null) {
          final result = handler(request.body);
          if (result is Future<void>) {
            unawaited(result);
          }
        }
      }
    }
  }

  void _handleIncomingCancel(SipRequest cancelRequest) {
    if (_ended || _answered || direction != CallDirection.incoming) {
      return;
    }
    final invite = _initialInvite;
    if (invite != null) {
      _client._replyToRequest(
        invite,
        487,
        'Request Terminated',
        localTag: _localTag,
      );
    }
    final elsewhere =
        isAnsweredElsewhereReason(cancelRequest.header('Reason'));
    _finish(
      SipSessionEnd(
        originator: SipEndOriginator.remote,
        statusCode: 487,
        cause: elsewhere ? 'answered_elsewhere' : 'canceled',
        answeredElsewhere: elsewhere,
      ),
    );
  }

  void _handleIncomingBye(SipRequest request) {
    if (_ended) {
      return;
    }
    final elsewhere = isAnsweredElsewhereReason(request.header('Reason'));
    _finish(
      SipSessionEnd(
        originator: SipEndOriginator.remote,
        cause: elsewhere ? 'answered_elsewhere' : 'bye',
        answeredElsewhere: elsewhere,
      ),
    );
  }

  Future<void> _handleIncomingReInvite(SipRequest request) async {
    if (_ended) {
      _client._replyToRequest(request, 481, 'Call/Transaction Does Not Exist');
      return;
    }
    final contactUri = request.contact?.uri.toUriString();
    if (contactUri != null && contactUri.isNotEmpty) {
      _remoteTarget = contactUri;
    }
    CallParty? updatedParty;
    final pai = request.pAssertedIdentity;
    if (pai != null && (pai.uri.user ?? '').isNotEmpty) {
      final nextParty = CallParty(
        number: pai.uri.user!,
        displayName: pai.displayName,
      );
      if (nextParty != _remote) {
        _remote = nextParty;
        updatedParty = nextParty;
      }
    }

    final handler = onRemoteReInvite;
    if (handler == null) {
      _client._replyToRequest(request, 488, 'Not Acceptable Here');
      return;
    }
    try {
      final remoteSdp = request.body.isEmpty ? null : request.body;
      final answerSdp = await handler(remoteSdp, updatedParty);
      if (_ended) {
        return;
      }
      _awaitingAckAnswer = remoteSdp == null;
      _client._replyToRequest(
        request,
        200,
        'OK',
        localTag: _localTag,
        includeContact: true,
        contentType: 'application/sdp',
        body: answerSdp,
      );
    } catch (_) {
      _awaitingAckAnswer = false;
      _client._replyToRequest(request, 500, 'Server Internal Error');
    }
  }

  Future<void> _handleIncomingUpdate(SipRequest request) async {
    if (_ended) {
      _client._replyToRequest(request, 481, 'Call/Transaction Does Not Exist');
      return;
    }
    final pai = request.pAssertedIdentity;
    if (pai != null && (pai.uri.user ?? '').isNotEmpty) {
      final nextParty = CallParty(
        number: pai.uri.user!,
        displayName: pai.displayName,
      );
      if (nextParty != _remote) {
        _remote = nextParty;
        onRemoteIdentityUpdate?.call(nextParty);
      }
    }
    if (request.body.isEmpty) {
      _client._replyToRequest(
        request,
        200,
        'OK',
        localTag: _localTag,
        includeContact: true,
      );
      return;
    }
    final handler = onRemoteReInvite;
    if (handler == null) {
      _client._replyToRequest(request, 488, 'Not Acceptable Here');
      return;
    }
    try {
      final answerSdp = await handler(request.body, null);
      if (_ended) {
        return;
      }
      _client._replyToRequest(
        request,
        200,
        'OK',
        localTag: _localTag,
        includeContact: true,
        contentType: 'application/sdp',
        body: answerSdp,
      );
    } catch (_) {
      _client._replyToRequest(request, 500, 'Server Internal Error');
    }
  }

  void _handleIncomingNotify(SipRequest request) {
    final event = (request.header('Event') ?? '').toLowerCase();
    if (!event.startsWith('refer')) {
      return;
    }
    final status = parseSipFragStatus(request.body);
    if (status == null || status < 200) {
      return;
    }
    onTransferResult?.call(status >= 200 && status < 300, status);
  }

  void _finish(SipSessionEnd end) {
    if (_ended) {
      return;
    }
    _ended = true;
    _answerTimer?.cancel();
    _ringingWatch?.cancel();
    _client._removeSession(_callId);
    onEnded?.call(end);
  }

  static String _causeFromStatus(int status) {
    return switch (status) {
      486 || 600 => 'busy',
      603 => 'rejected',
      404 || 484 || 604 => 'not_found',
      408 || 487 => 'no_answer',
      410 || 480 || 503 => 'unavailable',
      _ => 'sip_failure_code',
    };
  }
}
