// A fake NeoPBX server for the app's tests and for running the app without
// a real server. It answers the routes the app uses with the answers the
// real server gave in its contract tests
// (neopbx-server/console/contract/testdata/golden/cases), and keeps just
// enough state for sign-in: DPoP app sessions, legacy cookie sessions,
// second-factor challenges bound to the install key, and the live event
// socket.
//
// It is plain Dart (dart:io), so it runs in `flutter test` and alone:
//   dart run tool/fake_server.dart --port 3399
import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:math';

import 'package:crypto/crypto.dart';

import 'dpop_verifier.dart';
import 'fake_chat.dart';

/// An account of the sample company Fernhill IT, as the test stack seeds it.
class FakeAccount {
  const FakeAccount(this.username, this.displayName, this.role, {this.secondFactor = false, this.mustEnrol = false});

  final String username;
  final String displayName;

  /// The role whose recorded answers it gets: owner, user, receptionist, ...
  final String role;

  /// Signs in with a TOTP code after the password.
  final bool secondFactor;

  /// Account must set up a second factor in the web console first.
  final bool mustEnrol;
}

class _AppChallenge {
  _AppChallenge({required this.account, required this.binding});

  final FakeAccount account;
  final String binding;
}

class _ProviderFlow {
  _ProviderFlow({
    required this.providerId,
    required this.returnUrl,
    required this.state,
    required this.codeChallenge,
    required this.thumbprint,
    required this.installName,
    required this.installKind,
  });

  final String providerId;
  final String returnUrl;
  final String state;
  final String codeChallenge;
  final String thumbprint;
  final String installName;
  final String installKind;
}

class _PasskeyCeremony {
  _PasskeyCeremony({required this.binding, required this.challenge});

  final String binding;
  final String challenge;
}

class _EnrolmentGrant {
  _EnrolmentGrant({required this.account, required this.expiresAt, this.name = ''});

  final FakeAccount account;
  final DateTime expiresAt;
  final String name;
}

class _InvitationGrant {
  _InvitationGrant({required this.account, required this.expiresAt});

  final FakeAccount account;
  final DateTime expiresAt;
}

/// The routes a session an invitation made may use before the person has
/// their own sign-in (docs/app-sign-in.md, Invitation).
bool _isSetupRoute(String method, String path) =>
    (method == 'GET' && path == '/api/app/setup') ||
    (method == 'POST' &&
        (path == '/api/app/setup/password' ||
            path == '/api/app/setup/passkey/options' ||
            path == '/api/app/setup/passkey')) ||
    (method == 'DELETE' && path.startsWith('/api/me/app-sessions/'));

class _FakeAppSession {
  _FakeAppSession({
    required this.id,
    required this.account,
    required this.thumbprint,
    required this.name,
    required this.kind,
    required this.accessToken,
    required this.refreshToken,
    required this.createdAt,
    required this.lastUsedAt,
    required this.accessExpiresAt,
    required this.refreshExpiresAt,
  });

  final String id;
  final FakeAccount account;
  final String thumbprint;
  final String name;
  final String kind;
  String accessToken;
  String refreshToken;

  /// The token before [refreshToken]: answered again while [accessToken]
  /// is unused (#1832).
  String? previousRefreshToken;
  bool accessUsed = false;
  DateTime createdAt;
  DateTime lastUsedAt;
  DateTime accessExpiresAt;
  DateTime refreshExpiresAt;

  /// Made by an invitation and waiting for the person's own sign-in.
  bool setupRequired = false;

  Map<String, Object?> toPairJson() => {
    'session_id': id,
    'token_type': 'DPoP',
    'access_token': accessToken,
    'refresh_token': refreshToken,
    'access_expires_at': accessExpiresAt.toUtc().toIso8601String(),
    'refresh_expires_at': refreshExpiresAt.toUtc().toIso8601String(),
  };

  Map<String, Object?> toSummaryJson() => {
    'id': id,
    'name': name,
    'kind': kind,
    'created_at': createdAt.toUtc().toIso8601String(),
    'last_used_at': lastUsedAt.toUtc().toIso8601String(),
    'expires_at': refreshExpiresAt.toUtc().toIso8601String(),
  };
}

class FakeNeoPbx {
  FakeNeoPbx({
    required this.goldenDir,
    this.password = 'fernhill-test-password',
    this.totpCode = '123456',
    this.recoveryCode = 'fern-hill-code',
    this.appSignIn = false,
    this.version = '0.0.0-fake',
    this.oldServer = false,
    this.minimumAppVersion = 1,
    this.passwordSignIn = true,
    this.passkeySignIn = false,
    this.passkeyPlatforms = const [],
    this.providers = const [
      {'id': '1', 'name': 'Fernhill Login', 'icon_url': ''},
    ],
    this.returnUrls = const ['org.neopbx.app:/sign-in'],
    this.sipSocket,
    DateTime Function()? clock,
  }) : _clock = clock ?? DateTime.now,
       _dpop = DpopVerifier(clock: clock);

  /// The folder of the contract goldens' cases.
  final String goldenDir;

  /// Where the app's SIP socket (`/ws/sip`) goes: the stand-in for the phone
  /// system of the calling harness. Null: nothing answers there.
  final Uri? sipSocket;

  /// The one password every account has.
  final String password;

  /// The TOTP code and the recovery code the second-factor account takes.
  final String totpCode;
  final String recoveryCode;

  /// Legacy flag kept for `tool/fake_server.dart --app-sign-in`.
  bool appSignIn;
  final String version;

  /// When true, `/api/app/discovery` answers 404 to emulate an old NeoPBX.
  bool oldServer;

  /// Minimum `X-NeoPBX-App-Version` required by app sign-in routes.
  int minimumAppVersion;

  /// Whether `/api/app/discovery` offers password sign-in.
  bool passwordSignIn;

  /// Whether `/api/app/discovery` offers passkey sign-in and for which platforms.
  bool passkeySignIn;
  List<String> passkeyPlatforms;

  /// Identity providers advertised by `/api/app/discovery`.
  List<Map<String, String>> providers;

  /// Return URLs advertised by `/api/app/discovery`.
  List<String> returnUrls;

  /// When non-null, `/api/app/sign-in/provider/browser` returns `#error=<val>&state=...`.
  String? providerBrowserError;

  /// When non-null, `/api/app/step-up/provider/browser` returns
  /// `#error=<val>&state=...`: one of the server's step-up answers.
  String? stepUpBrowserError;

  /// The app sessions a confirmation at the provider stepped up.
  final steppedUpAppSessions = <String>[];

  /// Optional override for `browser_url` returned by `/api/app/sign-in/provider/start`.
  String? providerBrowserUrlOverride;

  /// Most recent `install.name` received on `/api/app/sign-in/provider/start`.
  String? lastProviderInstallName;

  /// When true, `/api/app/sign-in/passkey` rejects the assertion with 401.
  bool rejectPasskeyAssertion = false;

  /// Optional override for `rpId` in `/api/app/sign-in/passkey/options` (to
  /// simulate a hostile server attempting cross-origin passkey relay).
  String? passkeyRpIdOverride;

  /// When true, `DELETE /api/me/app-sessions/<id>` answers 503, as a server that is down.
  bool appSessionDeletesDown = false;

  /// Records whether any `/api/app/*` or DPoP request ever carried a Cookie header.
  bool sawCookieOnAppRequest = false;

  /// Records whether any DPoP WebSocket upgrade ever carried an Origin header.
  bool sawOriginOnAppSocket = false;

  static const accounts = [
    FakeAccount('e2e_owner', 'Clara Fernhill', 'owner'),
    FakeAccount('e2e_system_admin', 'Jonas Weber', 'system_admin'),
    FakeAccount('e2e_manager', 'Mira Novak', 'manager'),
    FakeAccount('e2e_receptionist', 'Lea Brandt', 'receptionist'),
    FakeAccount('e2e_user', 'Ben Schulz', 'user'),
    FakeAccount('e2e_second_factor', 'Ada Kim', 'user', secondFactor: true),
    FakeAccount('e2e_must_enrol', 'Nora Beck', 'user', mustEnrol: true),
  ];

  final DateTime Function() _clock;
  final DpopVerifier _dpop;
  late HttpServer _server;
  final _random = Random.secure();
  final _sessions = <String, FakeAccount>{};
  final _appSessions = <String, _FakeAppSession>{};
  final _challenges = <String, FakeAccount>{};
  final _appChallenges = <String, _AppChallenge>{};
  final _providerTickets = <String, _ProviderFlow>{};
  final _providerCodes = <String, _ProviderFlow>{};
  final _stepUpTickets = <String, ({String session, String returnUrl, String state, String challenge})>{};
  final _stepUpCodes = <String, ({String session, String returnUrl, String state, String challenge})>{};
  final _passkeyCeremonies = <String, _PasskeyCeremony>{};
  final _enrolments = <String, _EnrolmentGrant>{};
  final _invitations = <String, _InvitationGrant>{};

  /// The account invitations are for: never signed in, no password.
  static const newcomer = FakeAccount('e2e_newcomer', 'Nora Lindqvist', 'user');

  /// Whether an invited person may choose a password in the app (false while
  /// the server requires a second factor).
  bool invitationPassword = true;

  /// The platforms on which an invited person can make a passkey.
  List<String> invitationPasskeyPlatforms = const ['desktop'];

  /// The passwords invited people chose, by username.
  final chosenPasswords = <String, String>{};

  /// The passkeys invited people made, by username.
  final chosenPasskeys = <String, Map<String, Object?>>{};
  final _appCodes = <String, String>{};
  final _sockets = <WebSocket>[];
  final _cases = <String, Map<String, Object?>>{};
  late final chat = FakeChatHandler(push: push);

  /// "METHOD /path" of every request, in order.
  final requests = <String>[];

  /// Requests that wait before they are answered, by "METHOD /path" prefix:
  /// the request is answered once its future completes.
  final holds = <String, Future<void>>{};

  late Uri address;

  Future<Uri> start({int port = 0, InternetAddress? host}) async {
    _server = await HttpServer.bind(host ?? InternetAddress.loopbackIPv4, port);
    address = Uri(scheme: 'http', host: _server.address.address, port: _server.port);
    _server.listen((r) => unawaited(_handle(r)));
    return address;
  }

  Future<void> close() async {
    for (final s in List.of(_sockets)) {
      await s.close();
    }
    _sockets.clear();
    await _server.close(force: true);
  }

  /// Sends a live event message to every open socket.
  void push(Map<String, Object?> message) {
    for (final s in _sockets) {
      s.add(jsonEncode(message));
    }
  }

  /// Ends every session; open sockets close with 1008 "session ended".
  Future<void> endSessions() async {
    _sessions.clear();
    _appSessions.clear();
    for (final s in List.of(_sockets)) {
      await s.close(1008, 'session ended');
    }
    _sockets.clear();
  }

  /// Active app session IDs for tests to inspect.
  List<String> get activeAppSessionIds => _appSessions.keys.toList();

  /// The calling device kind of each app session (`mobile`, `desktop`).
  List<String> get appSessionKinds => [for (final s in _appSessions.values) s.kind];

  /// Mints a one-time `neopbx://enrol#...` setup link for [account] (default
  /// owner) valid for [lifetime] (or already expired when [expired] is true).
  String mintEnrolmentLink({
    FakeAccount? account,
    Duration lifetime = const Duration(minutes: 5),
    bool expired = false,
    String? accountParam,
    String name = '',
  }) {
    final secret = _token(24);
    final now = _clock().toUtc();
    _enrolments[secret] = _EnrolmentGrant(
      account: account ?? accounts.first,
      expiresAt: expired ? now.subtract(const Duration(seconds: 1)) : now.add(lifetime),
      name: name,
    );
    final parts = [
      'v=1',
      'server=${Uri.encodeQueryComponent(address.origin)}',
      'secret=${Uri.encodeQueryComponent(secret)}',
      if (accountParam != null && accountParam.isNotEmpty) 'account=${Uri.encodeQueryComponent(accountParam)}',
    ];
    return 'neopbx://enrol#${parts.join('&')}';
  }

  /// Mints a one-time invitation link `<server>/invite#v=1&secret=...` for
  /// [account] (default [newcomer]) valid for [lifetime] (or already
  /// expired when [expired] is true).
  String mintInvitationLink({
    FakeAccount? account,
    Duration lifetime = const Duration(hours: 24),
    bool expired = false,
  }) {
    final secret = _token();
    final now = _clock().toUtc();
    _invitations[secret] = _InvitationGrant(
      account: account ?? newcomer,
      expiresAt: expired ? now.subtract(const Duration(seconds: 1)) : now.add(lifetime),
    );
    return '${address.origin}/invite#v=1&secret=$secret';
  }

  _InvitationGrant? _liveInvitation(Object? secret) {
    if (secret is! String) return null;
    final grant = _invitations[secret];
    if (grant == null || !_clock().toUtc().isBefore(grant.expiresAt)) return null;
    return grant;
  }

  String _token([int bytes = 32]) =>
      List<int>.generate(bytes, (_) => _random.nextInt(256)).map((b) => b.toRadixString(16).padLeft(2, '0')).join();

  Map<String, Object?> _case(String name) => _cases.putIfAbsent(name, () {
    final file = File('$goldenDir/$name.json');
    return jsonDecode(file.readAsStringSync()) as Map<String, Object?>;
  });

  /// The recorded body of [name] for [role], with its placeholders filled.
  (int, Object?) _answer(String name, String role, {Map<String, String> fill = const {}}) {
    final (status, body) = _recorded(name, role);
    return (status, _fill(body, fill));
  }

  /// The recorded body of [name] for [role], placeholders and all.
  (int, Object?) _recorded(String name, String role) {
    final answers = (_case(name)['answers']! as List<Object?>).cast<Map<String, Object?>>();
    final answer = answers.firstWhere(
      (a) => (a['roles']! as List<Object?>).contains(role),
      orElse: () => answers.first,
    );
    return (answer['status']! as int, (answer['body']! as Map<String, Object?>)['json']);
  }

  /// The lists the app shows beside the strip (calls, voicemail, contacts,
  /// queues, departments), answered with the contract goldens of the
  /// person's role, so a walkthrough against this server shows them filled
  /// (#1323). Several goldens of one list are joined into one page.
  Future<bool> _lists(HttpRequest r, String path, FakeAccount? who) async {
    final cases = switch (path) {
      '/api/calls' => const ['calling/calls', 'calllog/calls-missed', 'calllog/calls-recorded', 'calllog/calls-by-end'],
      '/api/calls/filters' => const ['calllog/filters'],
      '/api/overview' => const ['calllog/overview'],
      '/api/me/queues' => const ['queues/my-queues'],
      '/api/voicemail/my-boxes' => const ['voicemail/mine'],
      '/api/phonebook' => const ['phonebook/list'],
      '/api/departments' => const ['departments/list'],
      _ when RegExp(r'^/api/voicemail/boxes/[^/]+/messages$').hasMatch(path) => const ['voicemail/owner-messages'],
      _ => const <String>[],
    };
    if (cases.isEmpty) return false;
    await r.drain<void>();
    if (who == null) {
      _fail(r, 401, 'unauthorized', 'Sign in first.');
      return true;
    }
    Object? first;
    var status = 200;
    final items = <Object?>[];
    final seen = <String>{};
    for (final name in cases) {
      final (s, body) = _recorded(name, who.role);
      if (s != 200) continue;
      final filled = _uniqueIds(body);
      first ??= filled;
      status = s;
      final data = filled is Map<String, Object?> ? filled['data'] : null;
      if (data is Map<String, Object?> && data['items'] is List<Object?>) {
        for (final item in data['items']! as List<Object?>) {
          // The same call recorded in two goldens shows once.
          final key = jsonEncode(item is Map<String, Object?> ? ({...item}..remove('id')) : item);
          if (seen.add(key)) items.add(item);
        }
      }
    }
    if (first == null) {
      _fail(r, 403, 'forbidden', 'Not for this role.');
      return true;
    }
    final data = first is Map<String, Object?> ? first['data'] : null;
    if (data is Map<String, Object?> && data['items'] is List<Object?>) {
      data['items'] = items;
      data['total'] = items.length;
      data['offset'] = 0;
    }
    _send(r, status, first);
    return true;
  }

  // Placeholders of the goldens' ids: each `<id>` a new id, so list items
  // differ; each named one (`{ownerbox}`) the same id every time, so a box
  // and its messages match.
  final _namedIds = <String, String>{};
  int _nextId = 1000;

  Object? _uniqueIds(Object? value) {
    if (value is Map<String, Object?>) return value.map((k, v) => MapEntry(k, _uniqueIds(v)));
    if (value is List<Object?>) return value.map(_uniqueIds).toList();
    if (value == '<id>') return '${_nextId++}';
    if (value is String && RegExp(r'^\{[a-z0-9_]+\}$').hasMatch(value)) {
      return _namedIds.putIfAbsent(value, () => '${_nextId++}');
    }
    return _fill(value, const {});
  }

  Object? _fill(Object? value, Map<String, String> fill) {
    if (value is Map<String, Object?>) return value.map((k, v) => MapEntry(k, _fill(v, fill)));
    if (value is List<Object?>) return value.map((v) => _fill(v, fill)).toList();
    if (value is String) {
      if (fill.containsKey(value)) return fill[value];
      if (RegExp(r'^<id>$|^\{ext\d+\}$').hasMatch(value)) return '1';
      if (value == '<version>') return version;
      if (value == '<time>') return _clock().toUtc().toIso8601String();
      if (RegExp(r'^<[a-z_]+>$').hasMatch(value)) return 'fake';
    }
    return value;
  }

  void _send(HttpRequest r, int status, Object? body, {List<String> cookies = const []}) {
    r.response.statusCode = status;
    r.response.headers.contentType = ContentType.json;
    r.response.headers.set(HttpHeaders.cacheControlHeader, 'no-store');
    r.response.headers.set(HttpHeaders.dateHeader, HttpDate.format(_clock().toUtc()));
    for (final c in cookies) {
      r.response.headers.add(HttpHeaders.setCookieHeader, c);
    }
    r.response.write(jsonEncode(body));
    unawaited(r.response.close());
  }

  void _fail(HttpRequest r, int status, String code, String error) =>
      _send(r, status, {'success': false, 'error': error, 'code': code});

  String? _cookie(HttpRequest r, String name) {
    for (final c in r.cookies) {
      if (c.name == name) return c.value;
    }
    return null;
  }

  String _targetUrl(HttpRequest r) {
    final host = r.headers.value(HttpHeaders.hostHeader) ?? '${address.host}:${address.port}';
    return '${address.scheme}://$host${r.uri.path}';
  }

  bool _isDpopAuth(HttpRequest r) {
    final auth = r.headers.value(HttpHeaders.authorizationHeader) ?? '';
    return auth.startsWith('DPoP ');
  }

  bool _checkAppVersion(HttpRequest r) {
    final raw = r.headers.value('X-NeoPBX-App-Version');
    final parsed = raw == null ? null : int.tryParse(raw);
    if (parsed == null || parsed < minimumAppVersion) {
      _fail(r, 400, 'app_update_required', 'This app is too old for the server.');
      return false;
    }
    return true;
  }

  String? _verifyPublicProof(HttpRequest r, {String token = ''}) {
    final thumbprint = _dpop.verify(
      jwt: r.headers.value('DPoP'),
      method: r.method,
      target: _targetUrl(r),
      token: token,
    );
    if (thumbprint == null) {
      _fail(r, 401, 'token_invalid', 'Invalid proof.');
      return null;
    }
    return thumbprint;
  }

  _FakeAppSession? _authenticateApp(HttpRequest r) {
    final auth = r.headers.value(HttpHeaders.authorizationHeader) ?? '';
    if (!auth.startsWith('DPoP ')) return null;
    final accessToken = auth.substring(5).trim();
    if (accessToken.isEmpty) return null;
    final thumbprint = _dpop.verify(
      jwt: r.headers.value('DPoP'),
      method: r.method,
      target: _targetUrl(r),
      token: accessToken,
    );
    if (thumbprint == null) return null;
    final now = _clock().toUtc();
    for (final session in _appSessions.values) {
      if (session.accessToken == accessToken &&
          session.thumbprint == thumbprint &&
          now.isBefore(session.accessExpiresAt)) {
        session
          ..lastUsedAt = now
          ..accessUsed = true;
        return session;
      }
    }
    return null;
  }

  (String, String)? _parseInstall(Object? raw) {
    if (raw is! Map<String, Object?>) return null;
    final kind = raw['kind'];
    if (kind != 'mobile' && kind != 'desktop') return null;
    final name = raw['name'];
    final cleaned = name is String && name.trim().isNotEmpty ? name.trim() : 'NeoPBX';
    if (cleaned.length > 64) return null;
    return (cleaned, kind as String);
  }

  _FakeAppSession _createAppSession(FakeAccount account, String thumbprint, String name, String kind) {
    final now = _clock().toUtc();
    final session = _FakeAppSession(
      id: 'as_${_token(8)}',
      account: account,
      thumbprint: thumbprint,
      name: name,
      kind: kind,
      accessToken: 'at_${_token(24)}',
      refreshToken: 'rt_${_token(24)}',
      createdAt: now,
      lastUsedAt: now,
      accessExpiresAt: now.add(const Duration(minutes: 10)),
      refreshExpiresAt: now.add(const Duration(days: 90)),
    );
    _appSessions[session.id] = session;
    return session;
  }

  /// Every access token of the app ends now: the next request has to refresh.
  void endAppAccess() {
    for (final session in _appSessions.values) {
      session.accessExpiresAt = _clock().toUtc();
    }
  }

  /// Every session of the app ends now, as when an admin signs them out.
  void endAppSessions() => _appSessions.clear();

  static String _installBinding(String thumbprint, String name, String kind) => '$thumbprint|$kind|$name';

  FakeAccount? _whoCookie(HttpRequest r) => _sessions[_cookie(r, 'neopbx.sid')];

  /// The CSRF cookie's token, made when missing.
  (String, String?) _csrf(HttpRequest r) {
    final have = _cookie(r, 'neopbx_csrf');
    if (have != null && have.endsWith('.fake')) return (have.substring(0, have.length - 5), null);
    final token = _token();
    return (token, 'neopbx_csrf=$token.fake; Path=/; HttpOnly; SameSite=Lax');
  }

  bool _csrfOk(HttpRequest r) {
    final have = _cookie(r, 'neopbx_csrf');
    return have != null && r.headers.value('X-CSRF-Token') == have.replaceFirst('.fake', '');
  }

  String _startSession(FakeAccount account) {
    final sid = _token();
    _sessions[sid] = account;
    return 'neopbx.sid=$sid; Path=/; HttpOnly; SameSite=Lax; Max-Age=2592000';
  }

  Future<Object?> _jsonBody(HttpRequest r) async {
    final text = await utf8.decoder.bind(r).join();
    if (text.isEmpty) return null;
    try {
      return jsonDecode(text);
    } on FormatException {
      return null;
    }
  }

  Future<void> _handle(HttpRequest r) async {
    final path = r.uri.path;
    requests.add('${r.method} $path');
    for (final MapEntry(key: prefix, value: hold) in holds.entries) {
      if ('${r.method} $path'.startsWith(prefix)) await hold;
    }
    final isAppRoute = path.startsWith('/api/app/');
    final isDpop = _isDpopAuth(r);
    if ((isAppRoute || isDpop) && r.headers.value(HttpHeaders.cookieHeader) != null) {
      sawCookieOnAppRequest = true;
    }

    // Machine-call app routes and DPoP requests do not use CSRF cookies.
    final write = r.method != 'GET' && r.method != 'HEAD';
    if (write && !isAppRoute && !isDpop && !path.startsWith('/api/auth/app/') && !_csrfOk(r)) {
      await r.drain<void>();
      return _fail(r, 403, 'csrf_invalid', 'The security token is missing or expired. Reload the page and try again.');
    }

    final appSession = isDpop ? _authenticateApp(r) : null;
    if (isDpop && appSession == null && path != '/ws/console-events') {
      await r.drain<void>();
      return _fail(r, 401, 'token_invalid', 'Invalid session.');
    }
    if (appSession != null && appSession.setupRequired && !_isSetupRoute(r.method, path)) {
      await r.drain<void>();
      return _fail(r, 403, 'sign_in_setup_required', 'Choose your password or passkey first.');
    }
    final who = appSession?.account ?? _whoCookie(r);
    final role = who?.role ?? 'signed-out';

    switch ((r.method, path)) {
      case ('GET', '/api/app/discovery'):
        if (oldServer) return _fail(r, 404, 'not_found', 'Not found.');
        return _send(r, 200, {
          'success': true,
          'data': {
            'product': 'NeoPBX',
            'version': version,
            'minimum_app_version': minimumAppVersion,
            'password': passwordSignIn,
            'passkey': passkeySignIn,
            'passkey_platforms': passkeyPlatforms,
            'providers': returnUrls.isEmpty ? const <Object?>[] : providers,
            'return_urls': returnUrls,
          },
        });
      case ('POST', '/api/app/sign-in/password'):
        final body = await _jsonBody(r);
        if (!_checkAppVersion(r)) return;
        final thumbprint = _verifyPublicProof(r);
        if (thumbprint == null) return;
        if (body is! Map<String, Object?>) return _fail(r, 400, 'bad_request', 'Invalid request.');
        final install = _parseInstall(body['install']);
        if (install == null) return _fail(r, 400, 'app_install_invalid', 'Invalid install.');
        final username = body['username'];
        final account = accounts.where((a) => a.username == username).firstOrNull;
        if (account == null || body['password'] != password) {
          return _fail(r, 401, 'invalid_credentials', 'Wrong username or password.');
        }
        if (account.mustEnrol) {
          return _fail(r, 403, 'second_factor_enrolment_required', 'Set up a second factor first.');
        }
        if (account.secondFactor) {
          final challenge = _token(16);
          _appChallenges[challenge] = _AppChallenge(
            account: account,
            binding: _installBinding(thumbprint, install.$1, install.$2),
          );
          return _send(r, 200, {
            'success': true,
            'data': {
              'second_factor_required': true,
              'challenge': challenge,
              'methods': const ['totp', 'recovery_code'],
            },
          });
        }
        final created = _createAppSession(account, thumbprint, install.$1, install.$2);
        return _send(r, 200, {
          'success': true,
          'data': {
            'second_factor_required': false,
            'challenge': '',
            'methods': const <String>[],
            'session': created.toPairJson(),
          },
        });
      case ('POST', '/api/app/sign-in/second-factor'):
        final body = await _jsonBody(r);
        if (!_checkAppVersion(r)) return;
        final thumbprint = _verifyPublicProof(r);
        if (thumbprint == null) return;
        if (body is! Map<String, Object?>) return _fail(r, 400, 'bad_request', 'Invalid request.');
        final install = _parseInstall(body['install']);
        if (install == null) return _fail(r, 400, 'app_install_invalid', 'Invalid install.');
        final challenge = body['challenge'];
        final pending = challenge is String ? _appChallenges[challenge] : null;
        if (pending == null || pending.binding != _installBinding(thumbprint, install.$1, install.$2)) {
          return _fail(r, 401, 'challenge_ended', 'That sign-in has expired. Sign in again.');
        }
        final code = body['code'];
        if (code != totpCode && code != recoveryCode) {
          return _fail(r, 401, 'code_invalid', 'The code is wrong or was used already.');
        }
        _appChallenges.remove(challenge);
        final created = _createAppSession(pending.account, thumbprint, install.$1, install.$2);
        return _send(r, 200, {'success': true, 'data': created.toPairJson()});
      case ('POST', '/api/app/sign-in/provider/start'):
        final body = await _jsonBody(r);
        if (!_checkAppVersion(r)) return;
        final thumbprint = _verifyPublicProof(r);
        if (thumbprint == null) return;
        if (body is! Map<String, Object?>) return _fail(r, 400, 'bad_request', 'Invalid request.');
        final returnUrl = body['return_url'];
        if (returnUrl is! String || !returnUrls.contains(returnUrl)) {
          return _fail(r, 400, 'app_return_invalid', 'Invalid return URL.');
        }
        final install = _parseInstall(body['install']);
        if (install == null) return _fail(r, 400, 'app_install_invalid', 'Invalid install.');
        final providerId = body['provider_id'];
        final state = body['state'];
        final codeChallenge = body['code_challenge'];
        final hasProvider = providers.any((p) => p['id'] == providerId);
        if (!hasProvider) return _fail(r, 400, 'provider_unavailable', 'Provider unavailable.');
        if (state is! String ||
            state.length < 16 ||
            state.length > 128 ||
            codeChallenge is! String ||
            codeChallenge.isEmpty) {
          return _fail(r, 400, 'app_provider_invalid', 'Invalid provider request.');
        }
        final ticket = _token(16);
        lastProviderInstallName = install.$1;
        _providerTickets[ticket] = _ProviderFlow(
          providerId: providerId! as String,
          returnUrl: returnUrl,
          state: state,
          codeChallenge: codeChallenge,
          thumbprint: thumbprint,
          installName: install.$1,
          installKind: install.$2,
        );
        return _send(r, 200, {
          'success': true,
          'data': {
            'browser_url':
                providerBrowserUrlOverride ?? '${address.origin}/api/app/sign-in/provider/browser?ticket=$ticket',
          },
        });
      case ('GET', '/api/app/sign-in/provider/browser'):
        final ticket = r.uri.queryParameters['ticket'];
        final flow = ticket == null ? null : _providerTickets.remove(ticket);
        if (flow == null) {
          r.response
            ..statusCode = HttpStatus.found
            ..headers.set(HttpHeaders.locationHeader, '/login?error=provider_refused');
          return r.response.close();
        }
        final err = providerBrowserError;
        final String fragment;
        if (err != null) {
          fragment = 'error=${Uri.encodeQueryComponent(err)}&state=${Uri.encodeQueryComponent(flow.state)}';
        } else {
          final code = _token(16);
          _providerCodes[code] = flow;
          fragment = 'code=${Uri.encodeQueryComponent(code)}&state=${Uri.encodeQueryComponent(flow.state)}';
        }
        r.response
          ..statusCode = HttpStatus.found
          ..headers.set('Referrer-Policy', 'no-referrer')
          ..headers.set(HttpHeaders.locationHeader, '${flow.returnUrl}#$fragment');
        return r.response.close();
      case ('POST', '/api/app/sign-in/provider/exchange'):
        final body = await _jsonBody(r);
        if (!_checkAppVersion(r)) return;
        final thumbprint = _verifyPublicProof(r);
        if (thumbprint == null) return;
        if (body is! Map<String, Object?>) return _fail(r, 400, 'bad_request', 'Invalid request.');
        final code = body['code'];
        final verifier = body['code_verifier'];
        final state = body['state'];
        final returnUrl = body['return_url'];
        if (returnUrl is! String || !returnUrls.contains(returnUrl)) {
          return _fail(r, 400, 'app_return_invalid', 'Invalid return URL.');
        }
        final flow = code is String ? _providerCodes.remove(code) : null;
        if (flow == null ||
            verifier is! String ||
            state is! String ||
            flow.thumbprint != thumbprint ||
            flow.state != state ||
            flow.returnUrl != returnUrl ||
            _s256(verifier) != flow.codeChallenge) {
          return _fail(r, 401, 'invalid_credentials', 'Invalid provider exchange.');
        }
        final created = _createAppSession(accounts.first, thumbprint, flow.installName, flow.installKind);
        return _send(r, 200, {'success': true, 'data': created.toPairJson()});
      case ('POST', '/api/app/step-up/provider/start'):
        final body = await _jsonBody(r);
        if (!_checkAppVersion(r)) return;
        if (appSession == null) return _fail(r, 403, 'token_not_allowed', 'Only an app can do this.');
        if (body is! Map<String, Object?>) return _fail(r, 400, 'bad_request', 'Invalid request.');
        final returnUrl = body['return_url'];
        final state = body['state'];
        final challenge = body['code_challenge'];
        if (returnUrl is! String || !returnUrls.contains(returnUrl)) {
          return _fail(r, 400, 'app_return_invalid', 'Invalid return URL.');
        }
        if (state is! String || state.length < 16 || state.length > 128 || challenge is! String || challenge.isEmpty) {
          return _fail(r, 400, 'app_provider_invalid', 'Invalid provider request.');
        }
        final ticket = _token(16);
        _stepUpTickets[ticket] = (session: appSession.id, returnUrl: returnUrl, state: state, challenge: challenge);
        return _send(r, 200, {
          'success': true,
          'data': {'browser_url': '${address.origin}/api/app/step-up/provider/browser?ticket=$ticket'},
        });
      case ('GET', '/api/app/step-up/provider/browser'):
        final ticket = r.uri.queryParameters['ticket'];
        final flow = ticket == null ? null : _stepUpTickets.remove(ticket);
        if (flow == null) {
          r.response
            ..statusCode = HttpStatus.found
            ..headers.set(HttpHeaders.locationHeader, '/login?error=sign_in_ended');
          return r.response.close();
        }
        final String fragment;
        if (stepUpBrowserError case final err?) {
          fragment = 'error=${Uri.encodeQueryComponent(err)}&state=${Uri.encodeQueryComponent(flow.state)}';
        } else {
          final code = _token(16);
          _stepUpCodes[code] = flow;
          fragment = 'code=${Uri.encodeQueryComponent(code)}&state=${Uri.encodeQueryComponent(flow.state)}';
        }
        r.response
          ..statusCode = HttpStatus.found
          ..headers.set('Referrer-Policy', 'no-referrer')
          ..headers.set(HttpHeaders.locationHeader, '${flow.returnUrl}#$fragment');
        return r.response.close();
      case ('POST', '/api/app/step-up'):
        final body = await _jsonBody(r);
        if (!_checkAppVersion(r)) return;
        if (appSession == null) return _fail(r, 403, 'token_not_allowed', 'Only an app can do this.');
        final proof = body is Map<String, Object?> ? body['provider'] : null;
        if (proof is! Map<String, Object?>) return _fail(r, 403, 'step_up_failed', 'That did not confirm it is you.');
        final code = proof['code'];
        final verifier = proof['code_verifier'];
        final flow = code is String ? _stepUpCodes.remove(code) : null;
        if (flow == null ||
            verifier is! String ||
            flow.session != appSession.id ||
            flow.state != proof['state'] ||
            flow.returnUrl != proof['return_url'] ||
            _s256(verifier) != flow.challenge) {
          return _fail(r, 403, 'step_up_failed', 'That did not confirm it is you.');
        }
        steppedUpAppSessions.add(appSession.id);
        return _send(r, 200, {
          'success': true,
          'data': {'step_up_until': _clock().toUtc().add(const Duration(minutes: 5)).toIso8601String()},
        });
      case ('POST', '/api/app/sign-in/passkey/options'):
        final body = await _jsonBody(r);
        if (!_checkAppVersion(r)) return;
        final thumbprint = _verifyPublicProof(r);
        if (thumbprint == null) return;
        if (!passkeySignIn) return _fail(r, 403, 'passkey_sign_in_off', 'Passkey sign-in is off.');
        if (body is! Map<String, Object?>) return _fail(r, 400, 'bad_request', 'Invalid request.');
        final install = _parseInstall(body['install']);
        if (install == null) return _fail(r, 400, 'app_install_invalid', 'Invalid install.');
        final ceremony = _token(16);
        final challenge = base64Url.encode(List<int>.generate(32, (_) => _random.nextInt(256))).replaceAll('=', '');
        _passkeyCeremonies[ceremony] = _PasskeyCeremony(
          binding: _installBinding(thumbprint, install.$1, install.$2),
          challenge: challenge,
        );
        return _send(r, 200, {
          'success': true,
          'data': {
            'ceremony': ceremony,
            'options': {
              'publicKey': {
                'challenge': challenge,
                'rpId': passkeyRpIdOverride ?? address.host,
                'timeout': 300000,
                'userVerification': 'required',
              },
            },
          },
        });
      case ('POST', '/api/app/sign-in/passkey'):
        final body = await _jsonBody(r);
        if (!_checkAppVersion(r)) return;
        final thumbprint = _verifyPublicProof(r);
        if (thumbprint == null) return;
        if (!passkeySignIn) return _fail(r, 403, 'passkey_sign_in_off', 'Passkey sign-in is off.');
        if (body is! Map<String, Object?>) return _fail(r, 400, 'bad_request', 'Invalid request.');
        final install = _parseInstall(body['install']);
        if (install == null) return _fail(r, 400, 'app_install_invalid', 'Invalid install.');
        final ceremony = body['ceremony'];
        final credential = body['credential'];
        final pending = ceremony is String ? _passkeyCeremonies.remove(ceremony) : null;
        if (rejectPasskeyAssertion ||
            pending == null ||
            pending.binding != _installBinding(thumbprint, install.$1, install.$2) ||
            credential is! Map<String, Object?> ||
            credential['type'] != 'public-key' ||
            credential['id'] is! String) {
          return _fail(r, 401, 'invalid_credentials', 'The passkey was not accepted.');
        }
        final created = _createAppSession(accounts.first, thumbprint, install.$1, install.$2);
        return _send(r, 200, {'success': true, 'data': created.toPairJson()});
      case ('POST', '/api/me/app-enrolments'):
        final body = await _jsonBody(r);
        if (who == null) return _fail(r, 401, 'unauthorized', 'Sign in first.');
        final name = body is Map<String, Object?> && body['name'] is String ? (body['name']! as String).trim() : '';
        final expiresAt = _clock().toUtc().add(const Duration(minutes: 5));
        final link = mintEnrolmentLink(account: who, name: name);
        return _send(r, 201, {
          'success': true,
          'data': {'link': link, 'expires_at': expiresAt.toIso8601String()},
        });
      case ('POST', '/api/app/sign-in/enrolment'):
        final body = await _jsonBody(r);
        if (!_checkAppVersion(r)) return;
        final thumbprint = _verifyPublicProof(r);
        if (thumbprint == null) return;
        if (body is! Map<String, Object?>) return _fail(r, 400, 'bad_request', 'Invalid request.');
        final install = _parseInstall(body['install']);
        if (install == null) return _fail(r, 400, 'app_install_invalid', 'Invalid install.');
        final secret = body['secret'];
        final grant = secret is String ? _enrolments.remove(secret) : null;
        if (grant == null || !_clock().toUtc().isBefore(grant.expiresAt)) {
          return _fail(r, 401, 'invalid_credentials', 'The setup link is invalid or has expired.');
        }
        final created = _createAppSession(
          grant.account,
          thumbprint,
          grant.name.isNotEmpty ? grant.name : install.$1,
          install.$2,
        );
        return _send(r, 200, {'success': true, 'data': created.toPairJson()});
      case ('POST', '/api/app/enrolment'):
        final body = await _jsonBody(r);
        final secret = body is Map<String, Object?> ? body['secret'] : null;
        final grant = secret is String ? _enrolments[secret] : null;
        if (grant == null || !_clock().toUtc().isBefore(grant.expiresAt)) {
          return _fail(
            r,
            404,
            'enrolment_invalid',
            'This setup code does not work. Show a new one in your account and scan it again.',
          );
        }
        return _send(r, 200, {
          'success': true,
          'data': {
            'username': grant.account.username,
            'display_name': grant.account.displayName,
            'install_name': grant.name,
            'expires_at': grant.expiresAt.toIso8601String(),
          },
        });
      case ('POST', '/api/app/invitation'):
        final body = await _jsonBody(r);
        final grant = _liveInvitation(body is Map<String, Object?> ? body['secret'] : null);
        if (grant == null) {
          return _fail(
            r,
            404,
            'invitation_invalid',
            'This code does not work. Ask the person who gave it to you for a new one.',
          );
        }
        return _send(r, 200, {
          'success': true,
          'data': {
            'username': grant.account.username,
            'display_name': grant.account.displayName,
            'expires_at': grant.expiresAt.toIso8601String(),
            'password': invitationPassword,
            'passkey_platforms': invitationPasskeyPlatforms,
          },
        });
      case ('POST', '/api/app/sign-in/invitation'):
        final body = await _jsonBody(r);
        if (!_checkAppVersion(r)) return;
        final thumbprint = _verifyPublicProof(r);
        if (thumbprint == null) return;
        if (body is! Map<String, Object?>) return _fail(r, 400, 'bad_request', 'Invalid request.');
        final install = _parseInstall(body['install']);
        if (install == null) return _fail(r, 400, 'app_install_invalid', 'Invalid install.');
        final grant = _liveInvitation(body['secret']);
        if (grant == null) {
          return _fail(
            r,
            404,
            'invitation_invalid',
            'This code does not work. Ask the person who gave it to you for a new one.',
          );
        }
        _invitations.remove(body['secret']);
        final created = _createAppSession(grant.account, thumbprint, install.$1, install.$2)
          ..setupRequired = true
          ..refreshExpiresAt = _clock().toUtc().add(const Duration(hours: 1));
        return _send(r, 200, {'success': true, 'data': created.toPairJson()});
      case ('GET', '/api/app/setup'):
        if (appSession == null) return _fail(r, 401, 'unauthorized', 'Sign in first.');
        return _send(r, 200, {
          'success': true,
          'data': {
            'required': appSession.setupRequired,
            'username': appSession.account.username,
            'display_name': appSession.account.displayName,
            'password': invitationPassword,
            'passkey_platforms': invitationPasskeyPlatforms,
          },
        });
      case ('POST', '/api/app/setup/password'):
        final body = await _jsonBody(r);
        if (appSession == null) return _fail(r, 401, 'unauthorized', 'Sign in first.');
        if (!appSession.setupRequired) return _fail(r, 409, 'setup_not_required', 'This app is set up already.');
        if (!invitationPassword) {
          return _fail(r, 403, 'second_factor_enrolment_required', 'Set up a second factor first.');
        }
        final password = body is Map<String, Object?> ? body['password'] : null;
        if (password is! String || password.length < 12) {
          return _fail(r, 400, 'password_too_short', 'The password must have at least 12 characters.');
        }
        chosenPasswords[appSession.account.username] = password;
        appSession
          ..setupRequired = false
          ..refreshExpiresAt = _clock().toUtc().add(const Duration(days: 90));
        return _send(r, 200, {
          'success': true,
          'data': {'required': false, 'recovery_codes': <String>[]},
        });
      case ('POST', '/api/app/setup/passkey/options'):
        await r.drain<void>();
        if (appSession == null) return _fail(r, 401, 'unauthorized', 'Sign in first.');
        if (!appSession.setupRequired) return _fail(r, 409, 'setup_not_required', 'This app is set up already.');
        final ceremony = 'pc_${_token(16)}';
        final challenge = base64Url.encode(utf8.encode(_token(16))).replaceAll('=', '');
        _passkeyCeremonies[ceremony] = _PasskeyCeremony(binding: 'setup:${appSession.id}', challenge: challenge);
        return _send(r, 200, {
          'success': true,
          'data': {
            'ceremony': ceremony,
            'options': {
              'publicKey': {
                'rp': {'id': passkeyRpIdOverride ?? address.host, 'name': 'NeoPBX'},
                'user': {
                  'id': base64Url.encode(utf8.encode(appSession.account.username)).replaceAll('=', ''),
                  'name': appSession.account.username,
                  'displayName': appSession.account.displayName,
                },
                'challenge': challenge,
                'pubKeyCredParams': [
                  {'type': 'public-key', 'alg': -7},
                ],
                'authenticatorSelection': {'residentKey': 'required', 'userVerification': 'required'},
                'timeout': 300000,
              },
            },
          },
        });
      case ('POST', '/api/app/setup/passkey'):
        final body = await _jsonBody(r);
        if (appSession == null) return _fail(r, 401, 'unauthorized', 'Sign in first.');
        if (!appSession.setupRequired) return _fail(r, 409, 'setup_not_required', 'This app is set up already.');
        if (body is! Map<String, Object?>) return _fail(r, 400, 'bad_request', 'Invalid request.');
        final ceremony = body['ceremony'];
        final credential = body['credential'];
        final pending = ceremony is String ? _passkeyCeremonies.remove(ceremony) : null;
        if (pending == null ||
            pending.binding != 'setup:${appSession.id}' ||
            credential is! Map<String, Object?> ||
            credential['type'] != 'public-key') {
          return _fail(r, 400, 'passkey_not_accepted', 'The passkey was not accepted.');
        }
        chosenPasskeys[appSession.account.username] = credential;
        appSession
          ..setupRequired = false
          ..refreshExpiresAt = _clock().toUtc().add(const Duration(days: 90));
        return _send(r, 200, {
          'success': true,
          'data': {
            'required': false,
            'recovery_codes': ['QK4RA-7MZP2', 'TT9WX-3BHNE'],
          },
        });
      case ('POST', '/api/app/refresh'):
        final body = await _jsonBody(r);
        if (!_checkAppVersion(r)) return;
        final refreshToken = body is Map<String, Object?> ? body['refresh_token'] : null;
        if (refreshToken is! String || refreshToken.isEmpty) {
          return _fail(r, 401, 'token_invalid', 'Missing refresh token.');
        }
        final thumbprint = _verifyPublicProof(r, token: refreshToken);
        if (thumbprint == null) return;
        final now = _clock().toUtc();
        _FakeAppSession? matched;
        for (final s in _appSessions.values) {
          if (s.refreshToken == refreshToken || s.previousRefreshToken == refreshToken) {
            matched = s;
            break;
          }
        }
        if (matched == null || matched.thumbprint != thumbprint || !now.isBefore(matched.refreshExpiresAt)) {
          return _fail(r, 401, 'token_invalid', 'Invalid refresh token.');
        }
        if (matched.previousRefreshToken == refreshToken && matched.accessUsed) {
          _appSessions.remove(matched.id);
          return _fail(r, 401, 'refresh_reused', 'An older copy of this sign-in was used.');
        }
        if (matched.refreshToken == refreshToken) matched.previousRefreshToken = refreshToken;
        matched
          ..accessUsed = false
          ..accessToken = 'at_${_token(24)}'
          ..refreshToken = 'rt_${_token(24)}'
          ..lastUsedAt = now
          ..accessExpiresAt = now.add(const Duration(minutes: 10))
          ..refreshExpiresAt = now.add(const Duration(days: 90));
        return _send(r, 200, {'success': true, 'data': matched.toPairJson()});
      case ('GET', '/api/me/app-sessions'):
        if (who == null) return _fail(r, 401, 'unauthorized', 'Sign in first.');
        final mine = _appSessions.values
            .where((s) => s.account.username == who.username)
            .map((s) => s.toSummaryJson())
            .toList();
        return _send(r, 200, {
          'success': true,
          'data': {'items': mine, 'total': mine.length, 'limit': 50, 'offset': 0},
        });
      case ('POST', '/api/app/sip-credentials'):
        await r.drain<void>();
        if (appSession == null) return _fail(r, 403, 'token_not_allowed', 'App session required.');
        final deviceId = 'dev-${appSession.id}';
        return _send(r, 200, {
          'success': true,
          'data': {
            'device_id': deviceId,
            'device_name': appSession.name,
            'client_kind': appSession.kind,
            'username': 'dev-$deviceId',
            'password': 'sip-pass-${_token(8)}',
            'extension': '200',
            'display_name': appSession.account.displayName,
            'domain': address.host,
            'socket_path': '/ws/sip',
            'expires_at': DateTime.now().toUtc().add(const Duration(hours: 12)).toIso8601String(),
          },
        });
      case ('GET', '/api/health'):
        final (status, body) = _answer('system/health', 'signed-out');
        return _send(r, status, body);
      case ('GET', '/api/auth/state'):
        final (token, cookie) = _csrf(r);
        final (status, body) = _answer('auth/state', role, fill: {'<token>': token});
        final data = (body! as Map<String, Object?>)['data']! as Map<String, Object?>;
        data['signed_in'] = who != null;
        return _send(r, status, body, cookies: [if (!isDpop) ?cookie]);
      case ('GET', '/api/auth/sign-in-options'):
        final (status, body) = _answer('identity/options', 'signed-out', fill: {'<id>': '1'});
        if (appSignIn) ((body! as Map<String, Object?>)['data']! as Map<String, Object?>)['app_sign_in'] = true;
        return _send(r, status, body);
      case ('POST', '/api/auth/login'):
        final body = await _jsonBody(r);
        final username = body is Map<String, Object?> ? body['username'] : null;
        final account = accounts.where((a) => a.username == username).firstOrNull;
        if (account == null || body is! Map<String, Object?> || body['password'] != password) {
          final (status, answer) = _answer('auth/login-wrong-password', 'signed-out');
          return _send(r, status, answer);
        }
        if (account.secondFactor) {
          final challenge = _token(16);
          _challenges[challenge] = account;
          final (status, answer) = _answer(
            'auth/login-second-factor-asked',
            'signed-out',
            fill: {'{secret:challenge}': challenge},
          );
          return _send(r, status, answer);
        }
        return _signedIn(r, account);
      case ('POST', '/api/auth/login/second-factor'):
        final body = await _jsonBody(r);
        final challenge = body is Map<String, Object?> ? body['challenge'] : null;
        final account = _challenges[challenge];
        if (account == null) {
          final (status, answer) = _answer('auth/login-second-factor-unknown', 'signed-out');
          return _send(r, status, answer);
        }
        final code = (body! as Map<String, Object?>)['code'];
        if (code != totpCode && code != recoveryCode) {
          return _fail(r, 401, 'code_invalid', 'The code is wrong or was used already.');
        }
        _challenges.remove(challenge);
        return _signedIn(r, account);
      case ('POST', '/api/auth/logout'):
        await r.drain<void>();
        _sessions.remove(_cookie(r, 'neopbx.sid'));
        final (status, body) = _answer('auth/logout', 'owner');
        return _send(r, status, body, cookies: ['neopbx.sid=; Path=/; Max-Age=0']);
      case ('GET', '/api/console/bootstrap'):
        final (token, cookie) = _csrf(r);
        final (status, body) = _answer('console/bootstrap', role, fill: {'<token>': token});
        if (who != null && body is Map<String, Object?> && body['data'] is Map<String, Object?>) {
          final data = body['data']! as Map<String, Object?>;
          final user = data['user'];
          if (user is Map<String, Object?>) {
            user['username'] = who.username;
            user['display_name'] = who.displayName;
          }
        }
        return _send(r, status, body, cookies: [if (!isDpop) ?cookie]);
      case ('GET', '/api/webcaller/me'):
        final (status, body) = _answer('webcallerapp/me', role);
        return _send(r, status, body);
      case ('GET', '/api/me/status'):
        final (status, body) = _answer('statuses/mine', role);
        return _send(r, status, body);
      case ('POST', '/api/auth/app/exchange'):
        final body = await _jsonBody(r);
        if (!appSignIn || body is! Map<String, Object?>) return _fail(r, 404, 'not_found', 'Not found.');
        final challenge = _appCodes.remove(body['code']);
        final verifier = body['code_verifier'];
        if (challenge == null || verifier is! String || _s256(verifier) != challenge) {
          return _fail(r, 400, 'code_invalid', 'The code is wrong or was used already.');
        }
        return _send(r, 200, {'success': true}, cookies: [_startSession(accounts.first)]);
      case ('GET', '/ws/console-events'):
        return _socket(r, who, isDpop: isDpop, appSession: appSession);
      case ('GET', '/ws/sip') when sipSocket != null:
        return _sip(r);
    }

    final removeAppSession = RegExp(r'^/api/me/app-sessions/([^/]+)$').firstMatch(path);
    if (r.method == 'DELETE' && removeAppSession != null) {
      await r.drain<void>();
      if (appSessionDeletesDown) return _fail(r, 503, 'unavailable', 'Try again later.');
      if (who == null) return _fail(r, 401, 'unauthorized', 'Sign in first.');
      final sid = Uri.decodeComponent(removeAppSession.group(1)!);
      final target = _appSessions[sid];
      if (target == null || target.account.username != who.username) {
        return _fail(r, 404, 'not_found', 'Not found.');
      }
      _appSessions.remove(sid);
      return _send(r, 200, {'success': true, 'data': const <String, Object?>{}});
    }

    final start = RegExp(r'^/api/auth/oidc/([^/]+)/start$').firstMatch(path);
    if (r.method == 'GET' && start != null) {
      final q = r.uri.queryParameters;
      final redirect = q['app_redirect_uri'];
      if (!appSignIn || redirect == null) return _fail(r, 404, 'not_found', 'Not found.');
      final code = _token(16);
      _appCodes[code] = q['app_code_challenge'] ?? '';
      r.response
        ..statusCode = HttpStatus.found
        ..headers.set(
          HttpHeaders.locationHeader,
          Uri.parse(redirect).replace(queryParameters: {'app_state': q['app_state'] ?? '', 'code': code}).toString(),
        );
      return r.response.close();
    }
    if (r.method == 'GET' && await _lists(r, path, who)) return;
    if (await chat.handle(
      r,
      signedIn: who != null,
      username: who?.username ?? '',
      displayName: who?.displayName ?? '',
      send: _send,
      fail: _fail,
      jsonBody: _jsonBody,
    )) {
      return;
    }
    await r.drain<void>();
    _fail(r, 404, 'not_found', 'Not found.');
  }

  static String _s256(String verifier) =>
      base64Url.encode(sha256.convert(ascii.encode(verifier)).bytes).replaceAll('=', '');

  void _signedIn(HttpRequest r, FakeAccount account) {
    final (status, body) = _answer('auth/login-second-factor', 'signed-out');
    final data = (body! as Map<String, Object?>)['data']! as Map<String, Object?>;
    data['user'] = {'id': '1', 'username': account.username, 'display_name': account.displayName};
    _send(r, status, body, cookies: [_startSession(account), 'neopbx_csrf=; Path=/; Max-Age=0']);
  }

  Future<void> _sip(HttpRequest r) async {
    final there = await WebSocket.connect('$sipSocket', protocols: const ['sip']);
    final here = await WebSocketTransformer.upgrade(r, protocolSelector: (_) => 'sip');
    here.listen(there.add, onDone: there.close, onError: (_) => there.close());
    there.listen(here.add, onDone: here.close, onError: (_) => here.close());
  }

  Future<void> _socket(HttpRequest r, FakeAccount? who, {required bool isDpop, _FakeAppSession? appSession}) async {
    if (isDpop) {
      if (r.headers.value('Origin') != null) {
        sawOriginOnAppSocket = true;
      }
      if (appSession == null) {
        r.response.statusCode = 401;
        return r.response.close();
      }
    } else {
      if (who == null) {
        r.response.statusCode = 401;
        return r.response.close();
      }
      if (r.headers.value('Origin') != address.toString()) {
        r.response.statusCode = 403;
        return r.response.close();
      }
    }
    final socket = await WebSocketTransformer.upgrade(r);
    _sockets.add(socket);
    socket.listen((_) {}, onDone: () => _sockets.remove(socket));
  }
}
