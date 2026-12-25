import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:typed_data';

import '../platform/managed_authorities.dart';
import 'api_caller.dart';
import 'certificate_problem.dart';
import 'cookie_jar.dart';
import 'server_address.dart';

/// The app's version, sent in the User-Agent and shown in Settings: the
/// release's, which its packages are built with
/// (`--dart-define=NEOPBX_VERSION=X.Y.Z`, tool/package_linux.sh); 0.0.1 for
/// a build without it.
const appVersion = String.fromEnvironment('NEOPBX_VERSION', defaultValue: '0.0.1');

/// The HTTP client for connections to a NeoPBX server, its WebSockets
/// included, and to nothing else: only valid certificates (the platform's trust
/// store decides, on Android together with the authorities its device
/// management gave the app; there is no switch to accept others), no redirects.
HttpClient secureHttpClient() {
  final client = HttpClient()
    ..connectionTimeout = const Duration(seconds: 15)
    ..idleTimeout = const Duration(seconds: 30)
    ..userAgent = 'NeoPBX-App/$appVersion';
  final refuse = refuseCertificate(client);
  if (managedAuthorities.supported) {
    // Asked for at every connection, so a change by the management counts from
    // the next one on
    client.connectionFactory = (uri, proxyHost, proxyPort) async {
      if (proxyHost != null) return Socket.startConnect(proxyHost, proxyPort!);
      if (!uri.isScheme('https')) return Socket.startConnect(uri.host, uri.port);
      return SecureSocket.startConnect(
        uri.host,
        uri.port,
        context: await managedAuthorities.context(),
        onBadCertificate: (certificate) => refuse(certificate, uri.host, uri.port),
      );
    };
  }
  return client..badCertificateCallback = refuse;
}

/// The [ApiFailure.certificate] for a handshake of [client] with [host] that
/// failed.
ApiException certificateException(TlsException e, HttpClient client, String host, {bool maybeArrived = true}) =>
    ApiException(
      ApiFailure.certificate,
      message: e.message,
      maybeArrived: maybeArrived,
      certificate: certificateProblem(e, client, host),
    );

/// [ApiCaller] over HTTP for one phone system, signed in with the session
/// cookie as the web caller is: the server's cookies live in [cookies], the
/// CSRF token comes from `GET /api/auth/state` and goes with every write,
/// and every request names the server's own origin.
class HttpApiCaller implements ApiCaller {
  HttpApiCaller({
    required this.address,
    required this.cookies,
    HttpClient? client,
    this.onCookiesChanged,
    this.onSignedOut,
    this.language,
    this.timeout = const Duration(seconds: 20),
    this.maxJsonBytes = defaultMaxJsonBytes,
    this.maxRawBytes = defaultMaxRawBytes,
  }) : _client = client ?? secureHttpClient();

  /// Upper bound on JSON API bodies so a hostile or broken server cannot
  /// exhaust memory with an unbounded stream or a compressed bomb.
  static const defaultMaxJsonBytes = 8 * 1024 * 1024;

  /// Upper bound on raw file or audio bodies.
  static const defaultMaxRawBytes = 64 * 1024 * 1024;

  final ServerAddress address;
  final CookieJar cookies;
  final HttpClient _client;

  /// Called after the server set or removed the session cookie, so it can
  /// be stored or forgotten.
  final void Function()? onCookiesChanged;

  /// Called when an answer says the session ended.
  final void Function(ApiException error)? onSignedOut;

  /// The person's language for the server's sentences ("de").
  String? language;
  final Duration timeout;
  final int maxJsonBytes;
  final int maxRawBytes;
  String? _csrfToken;

  /// The CSRF token for the current session, null before the first read.
  String? get csrfToken => _csrfToken;

  static bool _isWrite(String method) => method != 'GET' && method != 'HEAD' && method != 'OPTIONS';

  @override
  Future<Object?> json(
    String method,
    String path, {
    Map<String, String>? query,
    Object? body,
    bool raw = false,
    Map<String, String> headers = const {},
  }) async {
    final payload = body == null ? null : (raw ? body as ApiBody : ApiBody.json(body));
    if (_isWrite(method) && _csrfToken == null) await refreshCsrf();
    var response = await _send(method, path, query, payload, maxBytes: maxJsonBytes, extra: headers);
    if (response.status == 403 && _isWrite(method) && _codeOf(response) == 'csrf_invalid') {
      await refreshCsrf();
      response = await _send(method, path, query, payload, maxBytes: maxJsonBytes, extra: headers);
    }
    return _envelope(response);
  }

  @override
  Future<ApiResponse> raw(String method, String path, {Map<String, String>? query, ApiBody? body}) async {
    if (_isWrite(method) && _csrfToken == null) await refreshCsrf();
    var response = await _send(method, path, query, body, maxBytes: maxRawBytes);
    if (response.status == 403 && _isWrite(method) && _codeOf(response) == 'csrf_invalid') {
      await refreshCsrf();
      response = await _send(method, path, query, body, maxBytes: maxRawBytes);
    }
    if (!response.ok) {
      final error = readEnvelope(response);
      if (error != null && error.signedOut) onSignedOut?.call(error);
    }
    return response;
  }

  /// Reads a new CSRF token. Needed after the session changed, because the
  /// token is bound to it.
  Future<String> refreshCsrf() async {
    final data = _envelope(await _send('GET', '/api/auth/state', null, null, maxBytes: maxJsonBytes));
    final token = data is Map<String, Object?> ? data['csrf_token'] : null;
    if (token is! String || token.isEmpty) {
      throw const ApiException(ApiFailure.badAnswer, message: 'no CSRF token');
    }
    return _csrfToken = token;
  }

  /// Forgets the CSRF token, such as after a sign-in or sign-out.
  void resetCsrf() => _csrfToken = null;

  /// Closes the underlying HTTP client and any idle keep-alive sockets.
  void close({bool force = false}) => _client.close(force: force);

  Future<ApiResponse> _send(
    String method,
    String path,
    Map<String, String>? query,
    ApiBody? body, {
    required int maxBytes,
    Map<String, String> extra = const {},
  }) async {
    final uri = address.resolve(path, query);
    try {
      final request = await _client.openUrl(method, uri).timeout(timeout);
      request
        ..followRedirects = false
        ..persistentConnection = true;
      // The route's own first, so the session's below always win
      extra.forEach(request.headers.set);
      final headers = request.headers
        ..set(HttpHeaders.acceptHeader, 'application/json')
        ..set('Origin', address.origin);
      if (language != null) headers.set(HttpHeaders.acceptLanguageHeader, language!);
      final cookie = cookies.header;
      if (cookie != null) headers.set(HttpHeaders.cookieHeader, cookie);
      if (_isWrite(method) && _csrfToken != null) headers.set('X-CSRF-Token', _csrfToken!);
      if (body != null) {
        headers.set(HttpHeaders.contentTypeHeader, body.contentType);
        request.contentLength = body.bytes.length;
        request.add(body.bytes);
      }
      final response = await request.close().timeout(timeout);
      final bytes = await _collect(response, maxBytes).timeout(timeout);
      final setCookies = response.headers[HttpHeaders.setCookieHeader] ?? const <String>[];
      if (setCookies.isNotEmpty && cookies.takeSetCookies(setCookies)) {
        _csrfToken = null;
        onCookiesChanged?.call();
      }
      final map = <String, String>{};
      response.headers.forEach((name, values) => map[name.toLowerCase()] = values.join(', '));
      return ApiResponse(status: response.statusCode, headers: map, body: bytes);
    } on TlsException catch (e) {
      throw certificateException(e, _client, uri.host);
    } on TimeoutException {
      throw const ApiException(ApiFailure.network, message: 'timeout');
    } on SocketException catch (e) {
      throw ApiException(ApiFailure.network, message: e.message);
    } on HttpException catch (e) {
      throw ApiException(ApiFailure.network, message: e.message);
    }
  }

  static Future<Uint8List> _collect(HttpClientResponse response, int maxBytes) async {
    final builder = BytesBuilder(copy: false);
    await for (final chunk in response) {
      if (builder.length + chunk.length > maxBytes) {
        throw ApiException(ApiFailure.badAnswer, status: response.statusCode, message: 'answer too large');
      }
      builder.add(chunk);
    }
    return builder.takeBytes();
  }

  static String _codeOf(ApiResponse response) {
    try {
      final body = jsonDecode(response.text);
      if (body is Map<String, Object?> && body['code'] is String) return body['code']! as String;
    } on FormatException {
      // not JSON
    }
    return '';
  }

  Object? _envelope(ApiResponse response) {
    final error = readEnvelope(response);
    if (error == null) {
      final body = response.body.isEmpty ? null : jsonDecode(response.text);
      return body is Map<String, Object?> ? body['data'] : null;
    }
    if (error.signedOut) onSignedOut?.call(error);
    throw error;
  }
}

/// The error an answer carries, or null for a success envelope. An answer
/// that is not the envelope is a [ApiFailure.badAnswer].
ApiException? readEnvelope(ApiResponse response) {
  Object? body;
  if (response.body.isNotEmpty) {
    try {
      body = jsonDecode(response.text);
    } on FormatException {
      return ApiException(ApiFailure.badAnswer, status: response.status, message: 'not JSON');
    }
  }
  if (response.ok && response.body.isEmpty) return null;
  if (body is! Map<String, Object?> || body['success'] is! bool) {
    return ApiException(ApiFailure.badAnswer, status: response.status, message: 'no envelope');
  }
  if (body['success'] == true && response.ok) return null;
  final retry = int.tryParse(response.headers['retry-after'] ?? '');
  return ApiException(
    ApiFailure.refused,
    status: response.status,
    code: body['code'] is String ? body['code']! as String : '',
    message: body['error'] is String ? body['error']! as String : '',
    retryAfter: retry == null ? null : Duration(seconds: retry),
  );
}
