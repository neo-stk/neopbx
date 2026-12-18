import 'dart:convert';
import 'dart:typed_data';

import 'package:neopbx/core/api/api_caller.dart';
import 'package:neopbx/core/api/app_session.dart';

/// The server's side of `POST /api/app/refresh`, as `appsession.Refresh` in
/// neopbx-server/console/appsession/session.go decides it (#1832):
/// - the current refresh token renews once: it is spent, and the pair after
///   it is given;
/// - the token before the current one gets a new pair again while the
///   access token of the pair after it is unused and its refresh token
///   unspent, at most [maxReissues] times; the replaced pair is superseded;
///   once more ends the session with `session_not_kept`;
/// - any other known token is reuse: the session ends with
///   `refresh_reused`, every later refresh gets `token_invalid`.
class RefreshServer {
  RefreshServer(this.clock, {this.sessionId = 'app-sess-1', this.keyId = 'key-1'});

  /// The server's clock.
  final DateTime Function() clock;
  final String sessionId;
  final String keyId;

  static const maxReissues = 10;

  var _n = 0;
  String current = '';

  /// Spent tokens: the token that replaced them, and how often they got a
  /// new pair again.
  final _spent = <String, (String, int)>{};

  /// Tokens of pairs that a new pair replaced before they were used.
  final _superseded = <String>{};

  /// How the session ended: `refresh_reused` or `session_not_kept`.
  String? endedWith;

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
    // Distinct for every pair: 'npr_' and 64 digits.
    current = 'npr_${'$_n'.padLeft(64, '0')}';
    accessUsed = false;
    final now = clock().toUtc();
    return AppSessionCredentials(
      sessionId: sessionId,
      keyId: keyId,
      accessToken: 'npa_${'$_n'.padLeft(64, '0')}',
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
    final token = (jsonDecode(utf8.decode(body!.bytes)) as Map<String, Object?>)['refresh_token'] as String;
    if (ended) return _refused('token_invalid');
    AppSessionCredentials next;
    if (token == current) {
      next = pair();
      _spent[token] = (current, 0);
    } else {
      final spent = _spent[token];
      if (spent == null && !_superseded.contains(token)) return _refused('token_invalid');
      final again = spent != null && !accessUsed && spent.$1 == current;
      if (!again || spent.$2 >= maxReissues) {
        ended = true;
        endedWith = again ? 'session_not_kept' : 'refresh_reused';
        return _refused(endedWith!);
      }
      _superseded.add(current);
      next = pair();
      _spent[token] = (current, spent.$2 + 1);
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

  static ApiResponse _refused(String code) =>
      _json(401, {'success': false, 'code': code, 'error': 'Refresh token is not valid.'});

  static ApiResponse _json(int status, Object body) => ApiResponse(
    status: status,
    headers: const {'content-type': 'application/json'},
    body: Uint8List.fromList(utf8.encode(jsonEncode(body))),
  );
}

/// Spent-token note lines ([SpentNote.line]) as if their last request went
/// out [by] earlier: a test with the real clock that lets that time pass.
String ageSpentNoteLines(String text, Duration by) => text
    .split('\n')
    .map((line) {
      final parsed = SpentNote.parse(line);
      if (parsed == null) return line;
      final (hash, note) = parsed;
      return note.copyWith(sentAt: note.sentAt.subtract(by)).line(hash);
    })
    .join('\n');
