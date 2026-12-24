import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:math';

import '../net/websocket.dart';

/// One message of the live event socket (docs/live-events.md): `type`,
/// `at`, and one member named after what it is about.
class LiveMessage {
  const LiveMessage(this.type, this.at, this.raw);

  /// The frame that says messages were left out: load the state again.
  static const resync = 'resync';

  /// The server's country, and so its emergency numbers, changed (#1362).
  static const emergencyChanged = 'emergency.changed';

  /// "call.answered", "extension.presence", ..., or [resync].
  final String type;
  final DateTime? at;
  final Map<String, Object?> raw;

  /// The member with the thing the message is about ("call", "extension").
  Map<String, Object?>? member(String name) =>
      raw[name] is Map<String, Object?> ? raw[name]! as Map<String, Object?> : null;

  @override
  String toString() => 'LiveMessage($type)';
}

/// Where the socket is.
enum LiveStatus {
  /// Not started, or stopped.
  stopped,
  connecting,
  open,

  /// Lost; the next try is in [LiveConnection.retryIn].
  waiting,

  /// The session ended (401, or close 1008): sign in again. No more tries.
  signedOut,

  /// Refused for good (403: the allow list or the origin). No more tries.
  refused,
}

/// The socket's state, for the connection line on screen.
class LiveConnection {
  const LiveConnection(this.status, {this.retryIn, this.attempt = 0});

  final LiveStatus status;
  final Duration? retryIn;

  /// Failed tries in a row.
  final int attempt;
}

/// Opens the socket. The real one is [openServerSocket] on
/// `/ws/console-events`; tests open their own.
typedef LiveSocketOpener = Future<WebSocket> Function();

/// The pause before try [attempt] (1, 2, ...): 1, 2, 4, 8, 16, then 30 s,
/// each 20 % shorter or longer at random so phones do not come back at once.
Duration liveBackoff(int attempt, {Random? random}) {
  final base = min(30, pow(2, max(0, attempt - 1)).toInt());
  final jitter = 0.8 + (random ?? Random()).nextDouble() * 0.4;
  return Duration(milliseconds: (base * 1000 * jitter).round());
}

/// The pause before trying again after the server closed the socket as replaced
/// (close code 4000): 30, 60, 120, 240, then 300 s, each 20 % shorter or longer
/// at random so displaced clients do not evict each other in a loop.
Duration liveReplacedBackoff(int attempt, {Random? random}) {
  final base = min(300, 30 * pow(2, max(0, attempt - 1)).toInt());
  final jitter = 0.8 + (random ?? Random()).nextDouble() * 0.4;
  return Duration(milliseconds: (base * 1000 * jitter).round());
}

/// The live event socket of one phone system: opens it, splits batches,
/// passes resync on (and emits a synthetic `resync` when it opens and
/// something was missed: a reconnect, failed attempts before the first open,
/// or a read the server did not answer, see [unanswered]), and reconnects
/// with a growing pause until the session ends or [stop] is called.
class LiveEventSocket {
  LiveEventSocket(
    this._open, {
    Duration Function(int attempt)? backoff,
    Duration Function(int attempt)? replacedBackoff,
    DateTime Function()? now,
    this._onSessionRejected,
  }) : _backoff = backoff ?? liveBackoff,
       _replacedBackoff = replacedBackoff ?? liveReplacedBackoff,
       _now = now ?? DateTime.now;

  /// The close code the server sends when a newer socket of the same account
  /// replaced this one (per-account socket cap exceeded).
  static const closeReplaced = 4000;

  static const _replacedStableWindow = Duration(seconds: 60);

  final LiveSocketOpener _open;
  final Duration Function(int attempt) _backoff;
  final Duration Function(int attempt) _replacedBackoff;
  final DateTime Function() _now;
  final Future<bool> Function()? _onSessionRejected;
  final _messages = StreamController<LiveMessage>.broadcast();
  final _states = StreamController<LiveConnection>.broadcast();
  WebSocket? _socket;
  StreamSubscription<Object?>? _subscription;
  Timer? _retry;
  bool _running = false;
  bool _behind = false;
  int _opens = 0;
  Timer? _again;
  DateTime? _openedAt;
  int _generation = 0;
  int _attempt = 0;
  int _replacedAttempt = 0;
  LiveConnection _state = const LiveConnection(LiveStatus.stopped);

  /// Every message, a batch's one by one in their order.
  Stream<LiveMessage> get messages => _messages.stream;

  /// Every change of [state].
  Stream<LiveConnection> get states => _states.stream;

  LiveConnection get state => _state;

  /// How often the socket has opened: what a read notes at its start for
  /// [unanswered].
  int get opens => _opens;

  /// A read that began when the socket had opened [opensAtStart] times got no
  /// answer: whoever asked asks again once the socket is open. A read that
  /// began while this socket was open is the asker's own to repeat.
  void unanswered(int opensAtStart) {
    if (_state.status != LiveStatus.open) {
      _behind = true;
    } else if (opensAtStart != _opens) {
      // Asked before the socket opened and given up only now (a slow server). Reads end together: one
      // resync for them all
      _again ??= Timer(const Duration(milliseconds: 500), () {
        _again = null;
        if (_state.status == LiveStatus.open) {
          _resync();
        } else {
          _behind = true;
        }
      });
    }
  }

  void _resync() {
    if (_messages.isClosed) return;
    _messages.add(LiveMessage(LiveMessage.resync, _now().toUtc(), const {'type': LiveMessage.resync}));
  }

  void _set(LiveConnection state) {
    _state = state;
    if (!_states.isClosed) _states.add(state);
  }

  /// Opens the socket and keeps it open.
  void start() {
    if (_running) return;
    _running = true;
    _generation++;
    _attempt = 0;
    _replacedAttempt = 0;
    unawaited(_connect(_generation));
  }

  /// Tries again now, such as when the phone's network came back.
  void reconnectNow() {
    if (!_running || _state.status == LiveStatus.open || _state.status == LiveStatus.connecting) return;
    _retry?.cancel();
    _retry = null;
    unawaited(_connect(_generation));
  }

  Future<void> _connect(int gen) async {
    if (!_running || gen != _generation) return;
    _set(LiveConnection(LiveStatus.connecting, attempt: _attempt));
    try {
      final socket = await _open();
      if (!_running || gen != _generation) {
        socket.pingInterval = null;
        await socket.close();
        return;
      }
      final behind = _behind || _opens > 0;
      _behind = false;
      _opens++;
      _openedAt = _now();
      _socket = socket;
      _attempt = 0;
      _set(const LiveConnection(LiveStatus.open));
      if (behind) _resync();
      _subscription = socket.listen(
        (data) {
          if (_running && gen == _generation) _frame(data);
        },
        onDone: () {
          if (gen == _generation) _lost(socket.closeCode);
        },
        onError: (Object _) {
          if (gen == _generation) _lost(null);
        },
        cancelOnError: true,
      );
    } on SocketRefused catch (e) {
      if (gen != _generation) return;
      if (e.status == 401) {
        await _handleSessionRejected(gen);
        return;
      }
      if (e.status == 403) return _end(LiveStatus.refused);
      _scheduleRetry(gen);
    } on Object {
      if (gen != _generation) return;
      _scheduleRetry(gen);
    }
  }

  Future<void> _handleSessionRejected(int gen) async {
    final recover = _onSessionRejected;
    if (recover == null) {
      _end(LiveStatus.signedOut);
      return;
    }
    try {
      final recovered = await recover();
      if (!_running || gen != _generation) return;
      if (recovered) {
        _attempt = 0;
        unawaited(_connect(gen));
      } else {
        _end(LiveStatus.signedOut);
      }
    } on Object {
      if (!_running || gen != _generation) return;
      // Transient failure (network offline or app lock active): keep retrying.
      _scheduleRetry(gen);
    }
  }

  void _frame(Object? data) {
    if (data is! String) return;
    final Object? decoded;
    try {
      decoded = jsonDecode(data);
    } on FormatException {
      return;
    }
    if (decoded is! Map<String, Object?>) return;
    final type = decoded['type'];
    if (type == 'batch' && decoded['events'] is List) {
      for (final event in decoded['events']! as List<Object?>) {
        if (event is Map<String, Object?>) _emit(event);
      }
    } else if (type is String) {
      _emit(decoded);
    }
  }

  void _emit(Map<String, Object?> message) {
    final type = message['type'];
    if (type is! String) return;
    final at = message['at'] is String ? DateTime.tryParse(message['at']! as String) : null;
    if (!_messages.isClosed) _messages.add(LiveMessage(type, at, message));
  }

  void _lost(int? closeCode) {
    _socket = null;
    unawaited(_subscription?.cancel());
    _subscription = null;
    if (!_running) return;
    // 1008 "session ended": either the access token expired or the session
    // was revoked. Let app sessions refresh before declaring signed out.
    if (closeCode == 1008) {
      unawaited(_handleSessionRejected(_generation));
      return;
    }
    _scheduleRetry(_generation, replaced: closeCode == closeReplaced);
  }

  void _scheduleRetry(int gen, {bool replaced = false}) {
    if (!_running || gen != _generation) return;
    _behind = true;
    final Duration wait;
    final int reportedAttempt;
    if (replaced) {
      if (_openedAt != null && _now().difference(_openedAt!) >= _replacedStableWindow) {
        _replacedAttempt = 0;
      }
      _attempt = 0;
      _replacedAttempt++;
      reportedAttempt = _replacedAttempt;
      wait = _replacedBackoff(_replacedAttempt);
    } else {
      _replacedAttempt = 0;
      _attempt++;
      reportedAttempt = _attempt;
      wait = _backoff(_attempt);
    }
    _set(LiveConnection(LiveStatus.waiting, retryIn: wait, attempt: reportedAttempt));
    _retry?.cancel();
    _retry = Timer(wait, () => unawaited(_connect(gen)));
  }

  void _end(LiveStatus status) {
    _running = false;
    _retry?.cancel();
    _retry = null;
    _set(LiveConnection(status));
  }

  /// Closes the socket and stops trying. Preserves [opens] so restarting
  /// a shared socket emits a synthetic `resync` frame to existing listeners.
  Future<void> stop() async {
    _running = false;
    _generation++;
    _openedAt = null;
    _attempt = 0;
    _replacedAttempt = 0;
    _retry?.cancel();
    _retry = null;
    if (_again case final again?) {
      again.cancel();
      _again = null;
      _behind = true;
    }
    final sub = _subscription;
    _subscription = null;
    final sock = _socket;
    _socket = null;
    _set(const LiveConnection(LiveStatus.stopped));
    sock?.pingInterval = null;
    await sock?.close(WebSocketStatus.normalClosure);
    await sub?.cancel();
  }

  /// Stops and closes the streams.
  Future<void> dispose() async {
    await stop();
    await _messages.close();
    await _states.close();
  }
}
