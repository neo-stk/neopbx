import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:meta/meta.dart';

import 'sip_socket.dart';

/// `dart:io` implementation of [SipSocket] for mobile, desktop and CLI targets.
class IoSipSocket implements SipSocket {
  /// Wraps an already-upgraded [WebSocket] (such as an app-session DPoP SIP
  /// socket opened by `ServerConnection.openSipSocket`).
  IoSipSocket.fromWebSocket(WebSocket socket) : this._(socket);

  IoSipSocket._(this._socket) {
    _subscription = _socket.listen(
      (dynamic event) {
        if (event is String) {
          _messages.add(event);
        } else if (event is List<int>) {
          _messages.add(utf8.decode(event, allowMalformed: true));
        }
      },
      onError: (Object _) {
        _completeDone(1006, 'socket error');
      },
      onDone: () {
        _completeDone(
          _socket.closeCode ?? 1006,
          _socket.closeReason ?? '',
        );
      },
      cancelOnError: false,
    );
  }

  final WebSocket _socket;
  final StreamController<String> _messages = StreamController<String>.broadcast();
  final Completer<SipSocketCloseEvent> _done = Completer<SipSocketCloseEvent>();
  late final StreamSubscription<dynamic> _subscription;
  bool _closed = false;

  /// Connects to [uri] with WebSocket subprotocol `sip` and optional [headers].
  static Future<IoSipSocket> connect(
    Uri uri, {
    Map<String, String> headers = const <String, String>{},
    HttpClient? customClient,
    Duration connectTimeout = const Duration(seconds: 15),
  }) async {
    // A client of its own goes with an attempt that got no answer
    final own = customClient == null
        ? (HttpClient()..connectionTimeout = connectTimeout)
        : null;
    try {
      final headerMap = <String, dynamic>{
        for (final entry in headers.entries) entry.key: entry.value,
      };
      final opening = WebSocket.connect(
        uri.toString(),
        protocols: const <String>['sip'],
        headers: headerMap.isEmpty ? null : headerMap,
        customClient: customClient ?? own,
      );
      // Ownership transfers to IoSipSocket, which closes it in close().
      // ignore: close_sinks
      final ws = await opening.timeout(connectTimeout, onTimeout: () {
        // One that opens after all is closed: nobody would read it
        opening.then((late) => late.close(1000, 'too late')).ignore();
        own?.close(force: true);
        throw TimeoutException('WebSocket connect', connectTimeout);
      });
      return IoSipSocket._(ws);
    } on WebSocketException catch (e) {
      throw SipSocketConnectException(
        e.message,
        httpStatus: extractHttpStatus(e.message),
      );
    } on SocketException catch (e) {
      throw SipSocketConnectException(e.message);
    } on TimeoutException {
      throw const SipSocketConnectException('WebSocket connect timed out', timedOut: true);
    } finally {
      own?.close();
    }
  }

  /// Creates a [SipSocketConnector] optionally using a custom [HttpClient] factory.
  static SipSocketConnector connector({
    HttpClient Function()? httpClientFactory,
    Duration connectTimeout = const Duration(seconds: 15),
  }) {
    return (Uri uri, {Map<String, String> headers = const <String, String>{}}) {
      return connect(
        uri,
        headers: headers,
        customClient: httpClientFactory?.call(),
        connectTimeout: connectTimeout,
      );
    };
  }

  @override
  Stream<String> get messages => _messages.stream;

  @override
  Future<SipSocketCloseEvent> get done => _done.future;

  @override
  bool get isOpen => !_closed && _socket.readyState == WebSocket.open;

  @override
  void send(String data) {
    if (!isOpen) {
      throw StateError('SipSocket is not open');
    }
    _socket.add(data);
  }

  @override
  Future<void> close([int code = 1000, String reason = '']) async {
    if (_closed) {
      return;
    }
    _closed = true;
    try {
      await _socket.close(code, reason);
    } catch (_) {
      // Ignore transport errors during close.
    }
    await _subscription.cancel();
    _completeDone(_socket.closeCode ?? code, _socket.closeReason ?? reason);
  }

  void _completeDone(int code, String reason) {
    _closed = true;
    if (!_done.isCompleted) {
      _done.complete(SipSocketCloseEvent(code: code, reason: reason));
    }
    if (!_messages.isClosed) {
      unawaited(_messages.close());
    }
  }

  @visibleForTesting
  static int? extractHttpStatus(String message) {
    final match = RegExp(
      r'status(?:\s+code)?[:\s]+([1-5]\d\d)\b',
      caseSensitive: false,
    ).firstMatch(message);
    return match == null ? null : int.tryParse(match.group(1)!);
  }
}
