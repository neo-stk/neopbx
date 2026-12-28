import 'package:meta/meta.dart';

/// Close notification emitted when a SIP WebSocket closes.
@immutable
class SipSocketCloseEvent {
  const SipSocketCloseEvent({
    required this.code,
    this.reason = '',
  });

  /// WebSocket close status code (for example 1000, 1006, 4000, 4401, 4403, 4404).
  final int code;
  final String reason;

  @override
  String toString() => 'SipSocketCloseEvent(code: $code, reason: $reason)';
}

/// Exception thrown when opening the SIP WebSocket fails during handshake.
class SipSocketConnectException implements Exception {
  const SipSocketConnectException(this.message, {this.httpStatus, this.timedOut = false});

  final String message;

  /// HTTP status code returned by the upgrade endpoint when known (401, 403, 404, 503).
  final int? httpStatus;

  /// No answer came in time: the server may still open this handshake.
  final bool timedOut;

  @override
  String toString() =>
      'SipSocketConnectException(status: $httpStatus): $message';
}

/// Minimal WebSocket transport abstraction for SIP over WebSocket (RFC 7118).
///
/// Unit tests replace [IoSipSocket] with an in-memory fake implementing this
/// interface so the full SIP signalling stack runs without a network.
abstract interface class SipSocket {
  /// Incoming SIP text messages and CRLF keep-alive frames.
  Stream<String> get messages;

  /// Emits one event when the socket closes, then completes.
  Future<SipSocketCloseEvent> get done;

  /// True while the socket is open and ready to send frames.
  bool get isOpen;

  /// Sends a single text frame (a SIP message or CRLF keep-alive).
  void send(String data);

  /// Closes the socket cleanly.
  Future<void> close([int code = 1000, String reason = '']);
}

/// Opens a new [SipSocket] to [uri] with RFC 7118 subprotocol `sip`.
typedef SipSocketConnector = Future<SipSocket> Function(
  Uri uri, {
  Map<String, String> headers,
});
