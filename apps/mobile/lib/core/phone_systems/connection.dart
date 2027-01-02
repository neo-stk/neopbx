import 'dart:async';
import 'dart:io';
import 'dart:math';

import '../api/api_caller.dart';
import '../api/app_api_caller.dart';
import '../api/app_session.dart';
import '../api/cookie_jar.dart';
import '../api/dpop.dart';
import '../api/generated/neopbx_api.g.dart';
import '../api/http_api_caller.dart';
import '../api/server_address.dart';
import '../events/live_events.dart';
import '../net/websocket.dart';
import '../platform/install_key.dart';

/// A reference-counted lease on a [ServerConnection]'s shared [LiveEventSocket].
///
/// Releasing the last active lease stops the socket without closing its streams;
/// [ServerConnection.close] disposes the socket permanently.
class LiveEventLease {
  LiveEventLease._(this.socket, Future<void> Function() onRelease) : _onRelease = onRelease;

  final LiveEventSocket socket;
  final Future<void> Function() _onRelease;
  bool _released = false;

  Future<void> release() async {
    if (_released) return;
    _released = true;
    await _onRelease();
  }
}

/// An [ApiCaller] that tells [_unanswered] about each GET that got no answer:
/// no connection, a timeout, or a proxy whose server is away.
class _WatchedCaller implements ApiCaller {
  _WatchedCaller(this._caller, this._opens, this._unanswered);

  final ApiCaller _caller;
  final int Function() _opens;
  final void Function(int opens) _unanswered;

  static const _away = {502, 503, 504};

  @override
  Future<Object?> json(
    String method,
    String path, {
    Map<String, String>? query,
    Object? body,
    bool raw = false,
    Map<String, String> headers = const {},
  }) => _watch(
    method,
    () => _caller.json(method, path, query: query, body: body, raw: raw, headers: headers),
    (_) => false,
  );

  @override
  Future<ApiResponse> raw(String method, String path, {Map<String, String>? query, ApiBody? body}) => _watch(
    method,
    () => _caller.raw(method, path, query: query, body: body),
    (response) => _away.contains(response.status),
  );

  Future<T> _watch<T>(String method, Future<T> Function() send, bool Function(T) away) async {
    if (method != 'GET') return send();
    final opens = _opens();
    try {
      final answer = await send();
      if (away(answer)) _unanswered(opens);
      return answer;
    } on ApiException catch (error) {
      if (error.failure == ApiFailure.network || _away.contains(error.status)) _unanswered(opens);
      rethrow;
    }
  }
}

/// An [ApiCaller] that asks once for what several parts of the app want at the
/// same time: a GET joins an equal one that is still on its way (#3486).
///
/// It never joins one that may be older than what the asker knows:
/// [changed] (a live event, another network) and every write end the
/// sharing, and so does [joinFor], since a request from before the device
/// slept may never be answered.
class SharedReadsCaller implements ApiCaller {
  SharedReadsCaller(this._caller, {DateTime Function()? clock}) : _clock = clock ?? DateTime.now;

  final ApiCaller _caller;
  final DateTime Function() _clock;
  final _reads = <String, ({DateTime until, Future<Object?> answer})>{};

  /// How long after it was sent a request takes others along.
  static const joinFor = Duration(seconds: 5);

  /// How long the answer to one of [_kept] counts.
  static const keptFor = Duration(seconds: 2);

  /// What several pages load for themselves, one after the other, as the app
  /// starts or comes back: who the person is, the colleagues, the phone book.
  static const _kept = {
    '/api/webcaller/me',
    '/api/console/bootstrap',
    '/api/emergency/numbers',
    '/api/presence',
    '/api/phonebook',
  };

  /// The calls that run: they change over SIP too, which [changed] does not
  /// hear of.
  static const _calls = '/api/me/calls';

  /// Asks for the phone's sign-in data and changes nothing a page reads.
  static const _signIn = '/api/app/sip-credentials';

  /// Something may be different now: what is asked from here on is asked anew.
  void changed() => _reads.clear();

  @override
  Future<Object?> json(
    String method,
    String path, {
    Map<String, String>? query,
    Object? body,
    bool raw = false,
    Map<String, String> headers = const {},
  }) {
    Future<Object?> send() => _caller.json(method, path, query: query, body: body, raw: raw, headers: headers);
    if (path == _signIn) return send();
    if (method != 'GET') return _write(send);
    if (body != null || headers.isNotEmpty || path == _calls) return send();
    final key = Uri(path: path, queryParameters: query).toString();
    final now = _clock();
    final running = _reads[key];
    if (running != null) {
      final left = running.until.difference(now);
      // More than ever was given: the device's clock went back
      if (left > Duration.zero && left <= joinFor) return running.answer;
    }
    final answer = send();
    _reads[key] = (until: now.add(joinFor), answer: answer);
    void over({required bool answered}) {
      if (!identical(_reads[key]?.answer, answer)) return;
      if (answered && _kept.contains(path)) {
        _reads[key] = (until: _clock().add(keptFor), answer: answer);
      } else {
        _reads.remove(key);
      }
    }

    unawaited(answer.then((_) => over(answered: true), onError: (Object _) => over(answered: false)));
    return answer;
  }

  @override
  Future<ApiResponse> raw(String method, String path, {Map<String, String>? query, ApiBody? body}) {
    Future<ApiResponse> send() => _caller.raw(method, path, query: query, body: body);
    return method == 'GET' ? send() : _write(send);
  }

  /// A read from before or during a write may show what was before it.
  Future<T> _write<T>(Future<T> Function() send) async {
    changed();
    try {
      return await send();
    } finally {
      changed();
    }
  }
}

/// Everything the app says to one phone system: the API with its session, and
/// one shared live event socket.
class ServerConnection {
  ServerConnection({
    required this.address,
    required this.cookies,
    required this.caller,
    required this.openLive,
    this.onClose,
    this.onSignedOut,
    this.onLiveRefused,
    this.onLiveOpened,
    this.liveBackoff,
    this.liveReplacedBackoff,
    this.appSessionId,
    this.onLiveSessionRejected,
    this._openSip,
    this._authHeaders,
    this._onNetworkChanged,
  });

  final ServerAddress address;
  final CookieJar cookies;
  final ApiCaller caller;

  /// [caller], and the live event socket hears of every read the server did
  /// not answer, so that it is asked again when the socket is open. Equal
  /// reads at the same time go out once.
  late final SharedReadsCaller reads = SharedReadsCaller(
    _WatchedCaller(caller, () => _liveSocket?.opens ?? 0, (opens) {
      if (!_closed) liveEvents().unanswered(opens);
    }),
  );
  late final NeoPbxApi api = NeoPbxApi(reads);
  final void Function({bool force})? onClose;
  final void Function(ApiException error)? onSignedOut;
  final void Function()? onLiveRefused;
  final void Function()? onLiveOpened;
  final Duration Function(int attempt)? liveBackoff;
  final Duration Function(int attempt)? liveReplacedBackoff;

  /// The server's app session ID for this install, or null when not an app
  /// session.
  final String? appSessionId;

  /// Called by [liveEvents] when a DPoP socket receives 401 or close 1008 so
  /// an expired access token can rotate before declaring the session ended.
  final Future<bool> Function()? onLiveSessionRejected;

  final Future<WebSocket> Function({required String deviceId, String path})? _openSip;
  final Future<Map<String, String>> Function(String method, String path)? _authHeaders;
  final void Function()? _onNetworkChanged;

  /// Opens `/ws/console-events` with this connection's session.
  final LiveSocketOpener openLive;

  LiveEventSocket? _liveSocket;
  StreamSubscription<LiveConnection>? _liveStateSub;
  StreamSubscription<LiveMessage>? _liveChangesSub;
  int _liveConsumers = 0;
  bool _closed = false;

  /// The shared `/ws/console-events` socket of this connection, created on
  /// demand and disposed in [close]. Never call [LiveEventSocket.dispose] on it
  /// directly; use [acquireLiveEvents] to tie a feature's lifetime to it.
  LiveEventSocket liveEvents() {
    final existing = _liveSocket;
    if (existing != null) return existing;
    final socket = LiveEventSocket(
      openLive,
      backoff: liveBackoff,
      replacedBackoff: liveReplacedBackoff,
      onSessionRejected: onLiveSessionRejected,
    );
    if (!_closed) {
      // The first to hear of a change, before anyone asks again because of it
      _liveChangesSub = socket.messages.listen((_) => reads.changed());
      _liveStateSub = socket.states.listen((conn) {
        if (conn.status == LiveStatus.signedOut) {
          onSignedOut?.call(const ApiException(ApiFailure.refused, status: 401, code: 'session_ended'));
        } else if (conn.status == LiveStatus.refused) {
          onLiveRefused?.call();
        } else if (conn.status == LiveStatus.open) {
          onLiveOpened?.call();
        }
      });
      _liveSocket = socket;
    } else {
      unawaited(socket.dispose());
    }
    return socket;
  }

  /// Starts the shared live event socket on demand and keeps it running while
  /// at least one lease is active.
  LiveEventLease acquireLiveEvents() {
    final socket = liveEvents();
    _liveConsumers++;
    final terminal = socket.state.status == LiveStatus.signedOut || socket.state.status == LiveStatus.refused;
    if (!_closed && !terminal) {
      socket.start();
    }
    return LiveEventLease._(socket, () async {
      _liveConsumers = max(0, _liveConsumers - 1);
      if (_liveConsumers == 0 && !_closed && identical(_liveSocket, socket)) {
        final ended = socket.state.status == LiveStatus.signedOut || socket.state.status == LiveStatus.refused;
        if (!ended) {
          await socket.stop();
        }
      }
    });
  }

  /// Opens `/ws/sip?device=<deviceId>` with subprotocol `sip` and DPoP
  /// authentication (omitting `Origin`).
  Future<WebSocket> openSipSocket({required String deviceId, String path = '/ws/sip'}) {
    final opener = _openSip;
    if (opener == null) {
      throw StateError('this connection does not support app SIP sockets');
    }
    return opener(deviceId: deviceId, path: path);
  }

  /// Generates fresh `Authorization: DPoP` and `DPoP` headers for [method] and
  /// [path] (for example when a calling stack dials `/ws/sip` directly).
  Future<Map<String, String>> appAuthHeaders(String method, String path) {
    final provider = _authHeaders;
    if (provider == null) {
      throw StateError('this connection does not hold an app session');
    }
    return provider(method, path);
  }

  /// Attempts to rotate the app session after a socket receives HTTP 401 or
  /// close 1008. Returns true when a fresh access token is ready and false when
  /// the session ended.
  Future<bool> refreshAppSession() async {
    final handler = onLiveSessionRejected;
    if (handler == null) return false;
    return handler();
  }

  /// Refreshes session state when needed (CSRF for legacy callers; no-op for
  /// stateless DPoP app sessions).
  Future<void> refreshSession() async {
    final c = caller;
    if (c is HttpApiCaller) {
      c.resetCsrf();
      await c.refreshCsrf();
    }
  }

  /// The device is on another network: the next request opens a connection of
  /// its own. One kept from the network before leads nowhere, and only a time
  /// limit would tell (#3336).
  void networkChanged() {
    if (_closed) return;
    reads.changed();
    _onNetworkChanged?.call();
  }

  /// Closes the connection's HTTP client, disposes the shared live event
  /// socket, and forgets any cached state.
  void close({bool force = false}) {
    _closed = true;
    _liveConsumers = 0;
    unawaited(_liveStateSub?.cancel());
    _liveStateSub = null;
    unawaited(_liveChangesSub?.cancel());
    _liveChangesSub = null;
    reads.changed();
    final live = _liveSocket;
    _liveSocket = null;
    if (live != null) {
      unawaited(live.dispose());
    }
    final c = caller;
    if (c is HttpApiCaller) c.resetCsrf();
    if (c is AppApiCaller) c.sessionManager.dispose();
    if (c is PublicAppApiCaller) c.proofBuilder?.clearCache();
    onClose?.call(force: force);
  }
}

/// Makes [ServerConnection]s. The app uses [HttpConnectionFactory]; tests
/// give their own, such as one aimed at the fake server.
abstract interface class ConnectionFactory {
  ServerConnection connect(
    ServerAddress address,
    CookieJar cookies, {
    void Function()? onCookiesChanged,
    void Function(ApiException error)? onSignedOut,
  });
}

/// [ConnectionFactory] over HTTPS (or plain http to the test stack in a
/// development build). Supports both DPoP app sessions ([connectApp],
/// [connectPublic]) and legacy cookie connections ([connect]) for existing
/// feature tests.
class HttpConnectionFactory implements ConnectionFactory {
  HttpConnectionFactory({this.language, HttpClient Function()? client, this.liveBackoff, this.liveReplacedBackoff})
    : _client = client ?? secureHttpClient;

  /// The person's language for the server's sentences.
  String? language;
  final HttpClient Function() _client;
  final Duration Function(int attempt)? liveBackoff;
  final Duration Function(int attempt)? liveReplacedBackoff;

  @override
  ServerConnection connect(
    ServerAddress address,
    CookieJar cookies, {
    void Function()? onCookiesChanged,
    void Function(ApiException error)? onSignedOut,
  }) {
    final http = _client();
    return ServerConnection(
      address: address,
      cookies: cookies,
      caller: HttpApiCaller(
        address: address,
        cookies: cookies,
        client: http,
        language: language,
        onCookiesChanged: onCookiesChanged,
        onSignedOut: onSignedOut,
      ),
      openLive: () => openServerSocket(address, '/ws/console-events', cookies: cookies, client: http),
      onClose: http.close,
      onSignedOut: onSignedOut,
      liveBackoff: liveBackoff,
      liveReplacedBackoff: liveReplacedBackoff,
    );
  }

  /// Opens a DPoP-authenticated [ServerConnection] for an active app session.
  ServerConnection connectApp({
    required String systemId,
    required ServerAddress address,
    required AppSessionCredentials session,
    required InstallKeyStore keyStore,
    required Future<AppSessionCredentials?> Function() readStored,
    required Future<bool> Function(AppSessionCredentials next) writeStored,
    required Future<void> Function(AppSignOutReason reason, ApiException? error) onRevoked,
    void Function(AppReachabilityBlock? block)? onReachabilityChanged,
    SessionRefreshLock? lock,
    RefreshGate? refreshGate,
    DateTime Function()? clock,
    Future<bool> Function()? storeUnlocked,
    SpentTokenNotes? spentNotes,
  }) {
    late final AppSessionManager manager;
    late final AppApiCaller caller;
    manager = AppSessionManager(
      systemId: systemId,
      address: address,
      initialSession: session,
      keyStore: keyStore,
      readStored: readStored,
      writeStored: writeStored,
      storeUnlocked: storeUnlocked,
      spentNotes: spentNotes,
      onRevoked: onRevoked,
      onReachabilityChanged: onReachabilityChanged,
      sendRaw: (method, path, {headers, body, timeout}) =>
          caller.sendRaw(method, path, headers: headers, body: body, timeout: timeout),
      lock: lock,
      refreshGate: refreshGate,
      clock: clock,
    );
    caller = AppApiCaller(address: address, sessionManager: manager, client: _client(), language: language);

    String? lastSocketAccessToken;

    Future<Map<String, String>> socketAuthHeaders(String method, String path) async {
      final (headers, creds, _) = await manager.buildAuthHeaders(method, path);
      lastSocketAccessToken = creds.accessToken;
      return headers;
    }

    Future<bool> handleSocketSessionRejected() async {
      try {
        await manager.refresh(failedAccessToken: lastSocketAccessToken);
        return true;
      } on AppLockRequiredException {
        rethrow;
      } on ApiException {
        if (manager.isRevoked) {
          return false;
        }
        rethrow;
      }
    }

    // A refused certificate shows its reason in the shell, for the live
    // events' socket and the calls' alike; the next one that opens clears it.
    Future<WebSocket> openSocket(String path, {Map<String, String>? query, List<String> protocols = const []}) async {
      // Never over a connection kept from a request: after a change of the
      // network that one leads nowhere, and only a time limit would tell (#3336)
      final own = _client();
      try {
        final socket = await openAppSocket(
          address,
          path,
          query: query,
          protocols: protocols,
          authHeaders: socketAuthHeaders,
          client: own,
        );
        own.close();
        if (manager.reachabilityBlock?.kind == AppReachabilityKind.certificate) manager.clearReachabilityBlock();
        return socket;
      } on TlsException catch (e) {
        final refused = certificateException(e, own, address.uri.host);
        own.close(force: true);
        if (refused.certificate != null) {
          manager.recordReachabilityBlock(AppReachabilityBlock.certificateRefused(refused.certificate!));
        }
        throw refused;
      } on Object {
        own.close(force: true);
        rethrow;
      }
    }

    Future<WebSocket> openSip({required String deviceId, String path = '/ws/sip'}) async {
      Future<WebSocket> dial() => openSocket(path, query: {'device': deviceId}, protocols: const ['sip']);
      try {
        return await dial();
      } on SocketRefused catch (e) {
        if (e.status != 401) rethrow;
        final recovered = await handleSocketSessionRejected();
        if (!recovered) rethrow;
        return dial();
      }
    }

    return ServerConnection(
      address: address,
      cookies: CookieJar(),
      caller: caller,
      appSessionId: session.sessionId,
      openLive: () => openSocket('/ws/console-events'),
      onLiveSessionRejected: handleSocketSessionRejected,
      onSignedOut: (error) {
        if (!manager.isRevoked) {
          unawaited(onRevoked(AppSignOutReason.refreshRefused, error));
        }
      },
      onLiveRefused: () {
        if (!manager.isRevoked && manager.reachabilityBlock == null) {
          manager.recordReachabilityBlock(
            const AppReachabilityBlock(
              kind: AppReachabilityKind.addressNotAllowed,
              status: 403,
              code: 'address_not_allowed',
            ),
          );
        }
      },
      onLiveOpened: manager.clearReachabilityBlock,
      liveBackoff: liveBackoff,
      liveReplacedBackoff: liveReplacedBackoff,
      openSip: openSip,
      authHeaders: socketAuthHeaders,
      onNetworkChanged: () => caller.useClient(_client()),
      onClose: caller.close,
    );
  }

  /// Opens an unauthenticated [ServerConnection] for `GET /api/app/discovery`
  /// and `/api/app/sign-in/*` routes (DPoP proof without `ath`, no cookies).
  ServerConnection connectPublic({
    required ServerAddress address,
    DpopProofBuilder? proofBuilder,
    DateTime Function()? clock,
  }) {
    final http = _client();
    final caller = PublicAppApiCaller(
      address: address,
      proofBuilder: proofBuilder,
      client: http,
      language: language,
      clock: clock,
    );
    return ServerConnection(
      address: address,
      cookies: CookieJar(),
      caller: caller,
      openLive: () => Future.error(StateError('cannot open live socket before sign-in')),
      onClose: caller.close,
    );
  }
}
