import 'dart:convert';
import 'dart:typed_data';

import 'package:neopbx/core/api/api_caller.dart';
import 'package:neopbx/core/api/app_session.dart';

/// The server's side of `POST /api/app/refresh`, as `appsession.Refresh` in
/// neopbx-server/console/appsession/session.go decides it:
/// - the current refresh token renews once: it is spent, and the pair after
///   it is given;
/// - a spent token is taken again only inside its grace window of 20
///   seconds from when it was spent, while the access token of the pair
///   after it is unused and the refresh token after it is unspent; it gets
///   a new pair then;
/// - any other spent token is reuse: the session ends, every later refresh
///   is refused.
class RefreshServer {
  RefreshServer(this.clock, {this.sessionId = 'app-sess-1', this.keyId = 'key-1'});

  /// The server's clock.
  final DateTime Function() clock;
  final String sessionId;
  final String keyId;

  static const graceWindow = Duration(seconds: 20);

  var _n = 0;
  String current = '';

  /// Spent tokens: when they were spent and the token that replaced them.
  final _spent = <String, (DateTime, String)>{};

  /// Whether the access token of the newest pair was used for a request.
  bool accessUsed = false;

  /// Reuse ended the session.
  bool ended = false;
  bool get reuse => ended;

  /// How long a request takes to reach the server: it is handled at the
  /// server's clock plus this.
  Duration arrival = Duration.zero;

  /// Runs as the server answers a refresh (the keyring locks meanwhile).
  void Function()? onRefresh;

  /// Runs as a request is sent, before it reaches the server.
  void Function()? onSend;

  /// How many of the next answers are lost on the way back (the server
  /// acted all the same).
  int loseAnswers = 0;

  /// How many of the next answers are a gateway's 504 after the server
  /// acted (it timed out waiting for the server's answer).
  int gatewayAnswers = 0;

  /// The server is down behind its proxy, which answers each request with
  /// this status (502, 503) and nothing reaches the server.
  int? downStatus;

  /// The request fails before it leaves, as this.
  ApiException? failBeforeSending;

  /// Refresh requests that reached the server.
  int refreshes = 0;

  /// Refresh requests the proxy answered while the server was down.
  int proxied = 0;

  AppSessionCredentials pair() {
    _n++;
    current = 'npr_${'$_n' * 64}'.substring(0, 68);
    accessUsed = false;
    final now = clock().toUtc();
    return AppSessionCredentials(
      sessionId: sessionId,
      keyId: keyId,
      accessToken: 'npa_${'$_n' * 64}'.substring(0, 68),
      refreshToken: current,
      accessExpiresAt: now.add(const Duration(minutes: 10)),
      refreshExpiresAt: now.add(const Duration(days: 90)),
    );
  }

  Future<ApiResponse> send(
    String method,
    String path, {
    Map<String, String>? headers,
    ApiBody? body,
    Duration? timeout,
  }) async {
    onSend?.call();
    final before = failBeforeSending;
    if (before != null) throw before;
    final down = downStatus;
    if (down != null) {
      proxied++;
      return _json(down, {'success': false, 'code': 'unavailable', 'error': 'Service unavailable.'});
    }
    if (timeout != null && arrival >= timeout) {
      // Gave up before it arrived.
      throw const ApiException(ApiFailure.network, message: 'timeout');
    }
    refreshes++;
    final at = clock().toUtc().add(arrival);
    final token = (jsonDecode(utf8.decode(body!.bytes)) as Map<String, Object?>)['refresh_token'] as String;
    if (ended) return _refused();
    AppSessionCredentials next;
    if (token == current) {
      next = pair();
      _spent[token] = (at, current);
    } else {
      final spent = _spent[token];
      if (spent == null) return _refused();
      final (spentAt, child) = spent;
      final grace = at.isBefore(spentAt.add(graceWindow)) && !accessUsed && child == current;
      if (!grace) {
        ended = true;
        return _refused();
      }
      next = pair();
      _spent[token] = (spentAt, current);
      _spent.remove(child);
    }
    onRefresh?.call();
    if (loseAnswers > 0) {
      loseAnswers--;
      throw const ApiException(ApiFailure.network, message: 'timeout');
    }
    if (gatewayAnswers > 0) {
      gatewayAnswers--;
      return _json(504, {'success': false, 'code': 'unavailable', 'error': 'Gateway timeout.'});
    }
    return _json(200, {
      'success': true,
      'data': {
        'session_id': next.sessionId,
        'token_type': 'DPoP',
        'access_token': next.accessToken,
        'refresh_token': next.refreshToken,
        'access_expires_at': next.accessExpiresAt.toIso8601String(),
        'refresh_expires_at': next.refreshExpiresAt.toIso8601String(),
      },
    });
  }

  static ApiResponse _refused() =>
      _json(401, {'success': false, 'code': 'token_invalid', 'error': 'Refresh token is not valid.'});

  static ApiResponse _json(int status, Object body) => ApiResponse(
    status: status,
    headers: const {'content-type': 'application/json'},
    body: Uint8List.fromList(utf8.encode(jsonEncode(body))),
  );
}
