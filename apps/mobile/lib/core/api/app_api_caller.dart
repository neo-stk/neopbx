import 'dart:async';
import 'dart:collection';
import 'dart:convert';
import 'dart:io';
import 'dart:typed_data';

import 'api_caller.dart';
import 'app_session.dart';
import 'dpop.dart';
import 'http_api_caller.dart';
import 'server_address.dart';

/// Lets [atOnce] requests run at the same time; one more waits for its turn,
/// but never longer than [wait]: requests that get no answer hold up no other.
class RequestTurns {
  RequestTurns({this.atOnce = 6, this.wait = const Duration(seconds: 3)});

  final int atOnce;
  final Duration wait;
  final _waiting = Queue<Completer<void>>();
  int _running = 0;

  Future<T> run<T>(Future<T> Function() send) async {
    if (_running >= atOnce) {
      final turn = Completer<void>();
      _waiting.add(turn);
      await turn.future.timeout(wait, onTimeout: () => _waiting.remove(turn));
    }
    _running++;
    try {
      return await send();
    } finally {
      _running--;
      if (_running < atOnce && _waiting.isNotEmpty) _waiting.removeFirst().complete();
    }
  }

  /// All that wait go now.
  void letGo() {
    while (_waiting.isNotEmpty) {
      _waiting.removeFirst().complete();
    }
  }
}

/// [ApiCaller] over HTTPS (or loopback HTTP in debug builds) using DPoP
/// access tokens and rotating refresh tokens, never cookies or CSRF tokens.
class AppApiCaller implements ApiCaller {
  AppApiCaller({
    required this.address,
    required this.sessionManager,
    HttpClient? client,
    this.language,
    this.timeout = const Duration(seconds: 20),
    this.maxJsonBytes = HttpApiCaller.defaultMaxJsonBytes,
    this.maxRawBytes = HttpApiCaller.defaultMaxRawBytes,
  }) : _client = client ?? secureHttpClient();

  final ServerAddress address;
  final AppSessionManager sessionManager;
  HttpClient _client;

  /// The person's language for the server's sentences ("de").
  String? language;
  final Duration timeout;
  final int maxJsonBytes;
  final int maxRawBytes;

  /// The turns of what the pages read. Each request at the same time opens a
  /// connection of its own, and at the app's start their handshakes alone
  /// filled a slow line for seconds, with the phone's own among them (#3486).
  final _pages = RequestTurns();

  /// What calls need waits for no page: the running calls are read after the
  /// devices, and the phone book says who rings.
  static bool _forCalls(String path) =>
      path.startsWith('/api/app/') ||
      path.startsWith('/api/media/') ||
      path.startsWith('/api/emergency/') ||
      path.startsWith('/api/me/calls') ||
      path == '/api/me/devices' ||
      path == '/api/phonebook/lookup' ||
      path.startsWith('/api/calls/') ||
      path.contains('/push');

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
    Future<ApiResponse> send() =>
        _sendAuthenticated(method, path, query, payload, maxBytes: maxJsonBytes, extra: headers);
    final response = await (method == 'GET' && !_forCalls(path) ? _pages.run(send) : send());
    final error = readEnvelope(response);
    if (error != null) throw error;
    final decoded = response.body.isEmpty ? null : jsonDecode(response.text);
    return decoded is Map<String, Object?> ? decoded['data'] : null;
  }

  @override
  Future<ApiResponse> raw(String method, String path, {Map<String, String>? query, ApiBody? body}) =>
      _sendAuthenticated(method, path, query, body, maxBytes: maxRawBytes);

  /// [json] with request headers a route needs besides the session, such as
  /// `X-Neopbx-Sip-Password` on the push routes. They never replace the
  /// session's own headers.
  Future<Object?> jsonWithHeaders(
    String method,
    String path, {
    Object? body,
    required Map<String, String> headers,
  }) async {
    final payload = body == null ? null : ApiBody.json(body);
    final response = await _sendAuthenticated(method, path, null, payload, maxBytes: maxJsonBytes, extra: headers);
    final error = readEnvelope(response);
    if (error != null) throw error;
    final decoded = response.body.isEmpty ? null : jsonDecode(response.text);
    return decoded is Map<String, Object?> ? decoded['data'] : null;
  }

  Future<ApiResponse> _sendAuthenticated(
    String method,
    String path,
    Map<String, String>? query,
    ApiBody? body, {
    required int maxBytes,
    Map<String, String> extra = const {},
  }) async {
    final includeVersion = path.startsWith('/api/app/');
    final (authHeaders, creds, sentAt) = await sessionManager.buildAuthHeaders(
      method,
      path,
      includeAppVersion: includeVersion,
    );
    var response = await _sendOnce(method, path, query, body, headers: {...extra, ...authHeaders}, maxBytes: maxBytes);
    var env = readEnvelope(response);

    if (response.status == 401 && _isTokenAuth401(env)) {
      // First check whether a skewed phone clock made the server reject `iat`.
      if (sessionManager.adjustClockIfSkewed(response.headers['date'], sentAt)) {
        final (retryHeaders, _, _) = await sessionManager.buildAuthHeadersFor(
          method,
          path,
          creds,
          includeAppVersion: includeVersion,
        );
        response = await _sendOnce(method, path, query, body, headers: {...extra, ...retryHeaders}, maxBytes: maxBytes);
        env = readEnvelope(response);
      }
      if (response.status == 401 && _isTokenAuth401(env)) {
        final refreshed = await sessionManager.refresh(failedAccessToken: creds.accessToken);
        final (retryHeaders, _, _) = await sessionManager.buildAuthHeadersFor(
          method,
          path,
          refreshed,
          includeAppVersion: includeVersion,
        );
        response = await _sendOnce(method, path, query, body, headers: {...extra, ...retryHeaders}, maxBytes: maxBytes);
        env = readEnvelope(response);
      }
    }

    if (response.ok || env?.failure == ApiFailure.refused) {
      sessionManager.observeServerDate(response.headers['date']);
    }
    if (response.ok && env == null) {
      sessionManager.clearReachabilityBlock();
    } else if (env != null) {
      final block = AppReachabilityBlock.fromAuthError(env);
      if (block != null) {
        sessionManager.recordReachabilityBlock(block);
      }
    }
    return response;
  }

  static bool _isTokenAuth401(ApiException? env) {
    if (env == null || env.failure != ApiFailure.refused) return false;
    final code = env.code;
    return code == 'token_invalid' ||
        code == 'sign_in_required' ||
        code == 'signed_out' ||
        code == 'unauthorized' ||
        code.startsWith('session_');
  }

  /// Sends one unauthenticated/custom-header HTTP request (used by
  /// [AppSessionManager] for `POST /api/app/refresh`).
  Future<ApiResponse> sendRaw(
    String method,
    String path, {
    Map<String, String>? headers,
    ApiBody? body,
    Duration? timeout,
  }) => _sendOnce(method, path, null, body, headers: headers ?? const {}, maxBytes: maxJsonBytes, timeout: timeout);

  Future<ApiResponse> _sendOnce(
    String method,
    String path,
    Map<String, String>? query,
    ApiBody? body, {
    required Map<String, String> headers,
    required int maxBytes,
    Duration? timeout,
  }) => sendHttpRequest(
    client: _client,
    address: address,
    method: method,
    path: path,
    query: query,
    body: body,
    headers: headers,
    language: language,
    timeout: timeout ?? this.timeout,
    maxBytes: maxBytes,
  );

  /// Sends over [client] from now on. What is on its way ends as it began; the
  /// connections kept for later go.
  void useClient(HttpClient client) {
    final before = _client;
    _client = client;
    before.close();
    _pages.letGo();
  }

  void close({bool force = false}) {
    sessionManager.dispose();
    _client.close(force: force);
  }
}

/// [ApiCaller] for public app discovery and sign-in routes before a session
/// exists. Never sends cookies, CSRF tokens or `Origin`; sends
/// `X-NeoPBX-App-Version: 1` and a fresh DPoP proof (without `ath`) on
/// `/api/app/sign-in/*` routes.
class PublicAppApiCaller implements ApiCaller {
  PublicAppApiCaller({
    required this.address,
    this.proofBuilder,
    HttpClient? client,
    this.language,
    DateTime Function()? clock,
    this.timeout = const Duration(seconds: 20),
    this.maxJsonBytes = HttpApiCaller.defaultMaxJsonBytes,
    this.maxRawBytes = HttpApiCaller.defaultMaxRawBytes,
  }) : _client = client ?? secureHttpClient(),
       _clock = clock ?? DateTime.now;

  final ServerAddress address;
  DpopProofBuilder? proofBuilder;
  final HttpClient _client;
  final DateTime Function() _clock;
  String? language;
  final Duration timeout;
  final int maxJsonBytes;
  final int maxRawBytes;
  Duration _clockOffset = Duration.zero;

  DateTime get _serverNow => _clock().toUtc().add(_clockOffset);

  bool _needsAppProof(String path) => path.startsWith('/api/app/sign-in/');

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
    final response = await _send(method, path, query, payload, maxBytes: maxJsonBytes, extra: headers);
    final error = readEnvelope(response);
    if (error != null) throw error;
    final decoded = response.body.isEmpty ? null : jsonDecode(response.text);
    return decoded is Map<String, Object?> ? decoded['data'] : null;
  }

  @override
  Future<ApiResponse> raw(String method, String path, {Map<String, String>? query, ApiBody? body}) =>
      _send(method, path, query, body, maxBytes: maxRawBytes);

  Future<ApiResponse> _send(
    String method,
    String path,
    Map<String, String>? query,
    ApiBody? body, {
    required int maxBytes,
    Map<String, String> extra = const {},
  }) async {
    final sign = _needsAppProof(path);
    var sentAt = _serverNow;
    var headers = {...extra, ...await _headersFor(method, path, sign: sign, now: sentAt)};
    var response = await sendHttpRequest(
      client: _client,
      address: address,
      method: method,
      path: path,
      query: query,
      body: body,
      headers: headers,
      language: language,
      timeout: timeout,
      maxBytes: maxBytes,
    );

    var env = readEnvelope(response);
    if (sign &&
        response.status == 401 &&
        env?.failure == ApiFailure.refused &&
        env?.code == 'token_invalid' &&
        _adjustClockIfSkewed(response.headers['date'], sentAt)) {
      sentAt = _serverNow;
      headers = {...extra, ...await _headersFor(method, path, sign: true, now: sentAt)};
      response = await sendHttpRequest(
        client: _client,
        address: address,
        method: method,
        path: path,
        query: query,
        body: body,
        headers: headers,
        language: language,
        timeout: timeout,
        maxBytes: maxBytes,
      );
      env = readEnvelope(response);
    }

    if (response.ok || env?.failure == ApiFailure.refused) {
      _observeDate(response.headers['date']);
    }
    return response;
  }

  Future<Map<String, String>> _headersFor(
    String method,
    String path, {
    required bool sign,
    required DateTime now,
  }) async {
    if (!sign) return const {};
    final builder = proofBuilder;
    if (builder == null) {
      throw StateError('PublicAppApiCaller needs a DpopProofBuilder for $path');
    }
    final proof = await builder.build(method: method, address: address, path: path, now: now);
    return {'DPoP': proof, 'X-NeoPBX-App-Version': '$appSignInProtocolVersion'};
  }

  void _observeDate(String? raw) {
    final parsed = _parseDate(raw);
    if (parsed == null) return;
    final diff = parsed.difference(_clock().toUtc());
    _clockOffset = diff.abs() > const Duration(seconds: 15) ? diff : Duration.zero;
  }

  bool _adjustClockIfSkewed(String? raw, DateTime sentAt) {
    final parsed = _parseDate(raw);
    if (parsed == null) return false;
    if (parsed.difference(sentAt.toUtc()).abs() <= const Duration(seconds: 30)) return false;
    _clockOffset = parsed.difference(_clock().toUtc());
    return true;
  }

  static DateTime? _parseDate(String? raw) {
    if (raw == null || raw.isEmpty) return null;
    try {
      return HttpDate.parse(raw).toUtc();
    } on Object {
      return null;
    }
  }

  void close({bool force = false}) {
    proofBuilder?.clearCache();
    _client.close(force: force);
  }
}

/// Low-level HTTP transport shared by [AppApiCaller] and [PublicAppApiCaller].
/// Never sends cookies or `Origin`, never follows redirects, enforces TLS
/// certificate verification and response size limits.
Future<ApiResponse> sendHttpRequest({
  required HttpClient client,
  required ServerAddress address,
  required String method,
  required String path,
  Map<String, String>? query,
  ApiBody? body,
  Map<String, String> headers = const {},
  String? language,
  Duration timeout = const Duration(seconds: 20),
  int maxBytes = HttpApiCaller.defaultMaxJsonBytes,
}) async {
  final uri = address.resolve(path, query);
  // Whether the request may have reached the server: from when the
  // connection stands (opening it connects and does the TLS handshake).
  var sent = false;
  try {
    final request = await client.openUrl(method, uri).timeout(timeout);
    request
      ..followRedirects = false
      ..persistentConnection = true;
    request.headers.set(HttpHeaders.acceptHeader, 'application/json');
    if (language != null) request.headers.set(HttpHeaders.acceptLanguageHeader, language);
    for (final entry in headers.entries) {
      request.headers.set(entry.key, entry.value);
    }
    if (body != null) {
      request.headers.set(HttpHeaders.contentTypeHeader, body.contentType);
      request.contentLength = body.bytes.length;
      request.add(body.bytes);
    }
    sent = true;
    final response = await request.close().timeout(timeout);
    final bytes = await _collectBytes(response, maxBytes).timeout(timeout);
    final map = <String, String>{};
    response.headers.forEach((name, values) => map[name.toLowerCase()] = values.join(', '));
    return ApiResponse(status: response.statusCode, headers: map, body: bytes);
  } on TlsException catch (e) {
    throw certificateException(e, client, uri.host, maybeArrived: sent);
  } on TimeoutException {
    throw ApiException(ApiFailure.network, message: 'timeout', maybeArrived: sent);
  } on SocketException catch (e) {
    throw ApiException(ApiFailure.network, message: e.message, maybeArrived: sent);
  } on HttpException catch (e) {
    throw ApiException(ApiFailure.network, message: e.message, maybeArrived: sent);
  }
}

Future<Uint8List> _collectBytes(HttpClientResponse response, int maxBytes) async {
  final builder = BytesBuilder(copy: false);
  await for (final chunk in response) {
    if (builder.length + chunk.length > maxBytes) {
      throw ApiException(ApiFailure.badAnswer, status: response.statusCode, message: 'answer too large');
    }
    builder.add(chunk);
  }
  return builder.takeBytes();
}
