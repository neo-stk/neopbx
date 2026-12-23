import 'dart:convert';
import 'dart:typed_data';

import 'certificate_problem.dart';

/// Sends one request of the API and reads the answer envelope. The generated
/// client ([NeoPbxApi]) calls only this, so tests give it a fake.
abstract interface class ApiCaller {
  /// Sends a request and answers the `data` of the JSON envelope (null when
  /// the answer has none). Throws [ApiException] for an error answer, a
  /// network failure or an answer that is not the envelope.
  ///
  /// [body] is JSON (a map or a list) unless [raw] is set; then it is an
  /// [ApiBody]. [headers] are the route's own (If-Match); they never replace
  /// the caller's session headers.
  Future<Object?> json(
    String method,
    String path, {
    Map<String, String>? query,
    Object? body,
    bool raw = false,
    Map<String, String> headers = const {},
  });

  /// Sends a request and answers the raw response: audio, files, texts.
  /// Throws [ApiException] only for network failures.
  Future<ApiResponse> raw(String method, String path, {Map<String, String>? query, ApiBody? body});
}

/// A request body that is not JSON: an upload, a text.
class ApiBody {
  const ApiBody(this.bytes, this.contentType);

  ApiBody.text(String text, {String contentType = 'text/plain; charset=utf-8'})
    : this(Uint8List.fromList(utf8.encode(text)), contentType);

  /// [value] as a JSON body.
  ApiBody.json(Object? value) : this(Uint8List.fromList(utf8.encode(jsonEncode(value))), 'application/json');

  final Uint8List bytes;
  final String contentType;
}

/// A response as it came.
class ApiResponse {
  const ApiResponse({required this.status, required this.headers, required this.body});

  final int status;

  /// Header names in lower case.
  final Map<String, String> headers;
  final Uint8List body;

  String get text => utf8.decode(body, allowMalformed: true);

  bool get ok => status >= 200 && status < 300;
}

/// Why a request failed.
enum ApiFailure {
  /// The server answered with the error envelope; [ApiException.code] says why.
  refused,

  /// The server could not be reached, or did not answer in time.
  network,

  /// The platform refused the server's certificate, which the app never
  /// accepts; [ApiException.certificate] says why.
  certificate,

  /// The answer was not what the API describes (not JSON, no envelope).
  badAnswer,

  /// The address uses plain http, which only a development build allows.
  plainHttp,
}

/// A failed request.
class ApiException implements Exception {
  const ApiException(
    this.failure, {
    this.status = 0,
    this.code = '',
    this.message = '',
    this.retryAfter,
    this.maybeArrived = true,
    this.certificate,
  });

  final ApiFailure failure;

  /// The HTTP status, 0 without an answer.
  final int status;

  /// The envelope's `code`: a stable word such as `invalid_credentials`.
  final String code;

  /// The envelope's `error`: a sentence for people in the request language.
  final String message;

  /// From a 429's Retry-After.
  final Duration? retryAfter;

  /// Whether the request may have reached the server: true unless the
  /// transport knows it never left (no connection, the name not found, the
  /// connection or its TLS handshake refused). The server may have acted on
  /// one that may have reached it.
  final bool maybeArrived;

  /// Why the certificate was refused; null when the handshake failed for
  /// another reason, or for another failure.
  final CertificateProblem? certificate;

  /// The session ended or is missing: sign in again.
  bool get signedOut =>
      status == 401 && (code.startsWith('session_') || code == 'signed_out' || code == 'token_invalid' || code.isEmpty);

  @override
  String toString() => 'ApiException(${failure.name}, $status, $code, $message)';
}
