import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:isolate';
import 'dart:math';

import 'package:crypto/crypto.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/core/api/api_caller.dart';
import 'package:neopbx/core/api/app_api_caller.dart';
import 'package:neopbx/core/api/app_session.dart';
import 'package:neopbx/core/api/dpop.dart';
import 'package:neopbx/core/api/server_address.dart';
import 'package:neopbx/core/events/live_events.dart';
import 'package:neopbx/core/phone_systems/connection.dart';

import '../../../tool/src/dpop_verifier.dart';
import '../../support/memory_install_key.dart';

/// Local test server implementing the exact DPoP verification and refresh
/// grace-window / reuse-revocation state machine of `neopbx-server`.
class _AppSessionServer {
  _AppSessionServer._(this._server, this.serverClock);

  final HttpServer _server;
  DateTime Function() serverClock;
  late final DpopVerifier verifier = DpopVerifier(clock: serverClock);

  String? boundThumbprint;
  String sessionId = 'app-sess-1';
  String currentAccess = 'npa_${'1' * 64}';
  String currentRefresh = 'npr_${'a' * 64}';
  bool accessUsed = false;
  bool revoked = false;
  DateTime accessExpiresAt = DateTime.utc(2026, 12, 7, 15, 10);
  DateTime refreshExpiresAt = DateTime.utc(2027, 3, 7, 15, 0);

  // The token before the current one, answered again while its pair is unused.
  String? previousRefresh;
  final Set<String> ancientRefreshes = {};

  int refreshHits = 0;
  int dropNextRefreshResponses = 0;
  int apiHits = 0;
  int stepUpHits = 0;
  int socketUpgrades = 0;
  bool sawCookie = false;
  bool sawCsrf = false;
  bool sawOriginOnHttp = false;
  bool sawOriginOnWs = false;
  String? lastSipProtocol;
  String? lastSipDeviceQuery;
  void Function(HttpRequest r, DateTime now)? refreshOverride;
  void Function(HttpRequest r, DateTime now)? meOverride;
  int? wsRefuseStatus;
  final List<WebSocket> sockets = [];
  final List<String> accessTokensSeen = [];
  int _seq = 1;

  static Future<_AppSessionServer> start(DateTime Function() serverClock) async {
    final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
    final harness = _AppSessionServer._(server, serverClock);
    unawaited(harness._serve());
    return harness;
  }

  ServerAddress get address => ServerAddress.parse('http://127.0.0.1:${_server.port}', allowPlainHttp: true).$1!;

  AppSessionCredentials initialCredentials({String keyId = 'key-1'}) => AppSessionCredentials(
    sessionId: sessionId,
    keyId: keyId,
    accessToken: currentAccess,
    refreshToken: currentRefresh,
    accessExpiresAt: accessExpiresAt,
    refreshExpiresAt: refreshExpiresAt,
  );

  Future<void> _serve() async {
    await for (final r in _server) {
      unawaited(_handle(r));
    }
  }

  Future<void> _handle(HttpRequest r) async {
    final path = r.uri.path;
    final now = serverClock().toUtc();
    if (r.headers.value(HttpHeaders.cookieHeader) != null) sawCookie = true;
    if (r.headers.value('X-CSRF-Token') != null) sawCsrf = true;

    if (path == '/ws/console-events' || path == '/ws/sip') {
      if (r.headers.value('Origin') != null) sawOriginOnWs = true;
      if (wsRefuseStatus != null) {
        r.response.statusCode = wsRefuseStatus!;
        r.response.headers.set(HttpHeaders.dateHeader, HttpDate.format(now));
        return r.response.close();
      }
      final auth = r.headers.value(HttpHeaders.authorizationHeader) ?? '';
      if (!auth.startsWith('DPoP ')) {
        r.response.statusCode = 401;
        r.response.headers.set(HttpHeaders.dateHeader, HttpDate.format(now));
        return r.response.close();
      }
      final token = auth.substring(5).trim();
      final tp = verifier.verify(
        jwt: r.headers.value('DPoP'),
        method: 'GET',
        target: canonicalDpopTarget(address, path),
        token: token,
      );
      if (revoked || tp == null || token != currentAccess || !now.isBefore(accessExpiresAt)) {
        r.response.statusCode = 401;
        r.response.headers.set(HttpHeaders.dateHeader, HttpDate.format(now));
        return r.response.close();
      }
      if (boundThumbprint != null && tp != boundThumbprint) {
        r.response.statusCode = 401;
        return r.response.close();
      }
      boundThumbprint ??= tp;
      accessUsed = true;
      socketUpgrades++;
      if (path == '/ws/sip') {
        lastSipProtocol = r.headers.value('Sec-WebSocket-Protocol');
        lastSipDeviceQuery = r.uri.queryParameters['device'];
      }
      final ws = await WebSocketTransformer.upgrade(
        r,
        protocolSelector: path == '/ws/sip' ? (protos) => protos.contains('sip') ? 'sip' : null : null,
      );
      sockets.add(ws);
      ws.listen((_) {}, onDone: () => sockets.remove(ws));
      return;
    }

    if (r.headers.value('Origin') != null) sawOriginOnHttp = true;

    if (r.method == 'POST' && path == '/api/app/refresh') {
      refreshHits++;
      final override = refreshOverride;
      if (override != null) {
        await r.drain<void>();
        override(r, now);
        return;
      }
      final text = await utf8.decoder.bind(r).join();
      final body = jsonDecode(text) as Map<String, Object?>;
      final token = body['refresh_token'] as String? ?? '';
      final version = r.headers.value('X-NeoPBX-App-Version');
      if (version != '1') {
        return _reply(r, 400, {'success': false, 'code': 'app_update_required', 'error': 'Update the app.'}, now);
      }
      final tp = verifier.verify(
        jwt: r.headers.value('DPoP'),
        method: 'POST',
        target: canonicalDpopTarget(address, '/api/app/refresh'),
        token: token,
      );
      if (tp == null) {
        return _reply(r, 401, {'success': false, 'code': 'token_invalid', 'error': 'Invalid proof.'}, now);
      }
      if (boundThumbprint != null && tp != boundThumbprint) {
        return _reply(r, 401, {'success': false, 'code': 'token_invalid', 'error': 'Wrong install key.'}, now);
      }
      boundThumbprint ??= tp;

      if (revoked || !now.isBefore(refreshExpiresAt)) {
        return _reply(r, 401, {'success': false, 'code': 'token_invalid', 'error': 'Session ended.'}, now);
      }

      if (token == currentRefresh) {
        // First spend of currentRefresh.
        if (previousRefresh != null) ancientRefreshes.add(previousRefresh!);
        previousRefresh = currentRefresh;
        _issueNextPair(now);
      } else if (token == previousRefresh && !accessUsed) {
        // A retry while the pair after it is unused: a new pair replaces it (#1832).
        _issueNextPair(now);
      } else if (token == previousRefresh || ancientRefreshes.contains(token)) {
        // Reuse after the pair was used, or an older token -> revoke whole session!
        revoked = true;
        return _reply(r, 401, {'success': false, 'code': 'refresh_reused', 'error': 'Refresh reuse detected.'}, now);
      } else {
        return _reply(r, 401, {'success': false, 'code': 'token_invalid', 'error': 'Unknown token.'}, now);
      }

      if (dropNextRefreshResponses > 0) {
        dropNextRefreshResponses--;
        final socket = await r.response.detachSocket(writeHeaders: false);
        socket.destroy();
        return;
      }

      return _reply(r, 200, {
        'success': true,
        'data': {
          'session_id': sessionId,
          'token_type': 'DPoP',
          'access_token': currentAccess,
          'refresh_token': currentRefresh,
          'access_expires_at': accessExpiresAt.toIso8601String(),
          'refresh_expires_at': refreshExpiresAt.toIso8601String(),
        },
      }, now);
    }

    if (r.method == 'GET' && path == '/api/me') {
      await r.drain<void>();
      apiHits++;
      final override = meOverride;
      if (override != null) {
        override(r, now);
        return;
      }
      final auth = r.headers.value(HttpHeaders.authorizationHeader) ?? '';
      if (!auth.startsWith('DPoP ')) {
        return _reply(r, 401, {'success': false, 'code': 'token_invalid', 'error': 'Missing DPoP.'}, now);
      }
      final token = auth.substring(5).trim();
      final tp = verifier.verify(
        jwt: r.headers.value('DPoP'),
        method: 'GET',
        target: canonicalDpopTarget(address, '/api/me'),
        token: token,
      );
      if (revoked || tp == null || token != currentAccess || !now.isBefore(accessExpiresAt)) {
        return _reply(r, 401, {'success': false, 'code': 'token_invalid', 'error': 'Unauthorized.'}, now);
      }
      if (boundThumbprint != null && tp != boundThumbprint) {
        return _reply(r, 401, {'success': false, 'code': 'token_invalid', 'error': 'Wrong key.'}, now);
      }
      boundThumbprint ??= tp;
      accessUsed = true;
      accessTokensSeen.add(token);
      return _reply(r, 200, {
        'success': true,
        'data': {'id': '1', 'username': 'e2e_owner'},
      }, now);
    }

    if (r.method == 'POST' && path == '/api/app/step-up') {
      await r.drain<void>();
      stepUpHits++;
      return _reply(r, 401, {'success': false, 'code': 'invalid_credentials', 'error': 'Wrong password.'}, now);
    }

    await r.drain<void>();
    _reply(r, 404, {'success': false, 'code': 'not_found', 'error': 'Not found.'}, now);
  }

  void _issueNextPair(DateTime now) {
    _seq++;
    final tag = _seq.toString().padLeft(4, '0');
    currentAccess = 'npa_${'1' * 60}$tag';
    currentRefresh = 'npr_${'a' * 60}$tag';
    accessUsed = false;
    accessExpiresAt = now.add(const Duration(minutes: 10));
    refreshExpiresAt = now.add(const Duration(days: 90));
  }

  void _reply(HttpRequest r, int status, Map<String, Object?> body, DateTime now) {
    r.response
      ..statusCode = status
      ..headers.contentType = ContentType.json
      ..headers.set(HttpHeaders.dateHeader, HttpDate.format(now))
      ..write(jsonEncode(body));
    unawaited(r.response.close());
  }

  Future<void> close() async {
    for (final s in List.of(sockets)) {
      await s.close();
    }
    await _server.close(force: true);
  }
}

/// A process that stops right after it saw the lock file's state, before it
/// writes anything because of it, until [resume] completes.
final class _StopsAfterLooking extends IOOverrides {
  _StopsAfterLooking(this.resume);

  final Future<void> resume;
  final stopped = Completer<void>();
  var _looked = false;

  @override
  File createFile(String path) => _StoppingFile(super.createFile(path), this);

  Future<void> _beforeWrite() async {
    if (!_looked) return;
    if (!stopped.isCompleted) stopped.complete();
    await resume;
  }
}

class _StoppingFile implements File {
  _StoppingFile(this._file, this._process);

  final File _file;
  final _StopsAfterLooking _process;

  @override
  String get path => _file.path;

  @override
  FileStat statSync() {
    _process._looked = true;
    return _file.statSync();
  }

  @override
  Future<File> create({bool recursive = false, bool exclusive = false}) async {
    await _process._beforeWrite();
    await _file.create(recursive: recursive, exclusive: exclusive);
    return this;
  }

  @override
  Future<FileSystemEntity> delete({bool recursive = false}) async {
    await _process._beforeWrite();
    return _file.delete(recursive: recursive);
  }

  @override
  void deleteSync({bool recursive = false}) => _file.deleteSync(recursive: recursive);

  @override
  File renameSync(String newPath) => _file.renameSync(newPath);

  @override
  bool existsSync() => _file.existsSync();

  @override
  void setLastModifiedSync(DateTime time) => _file.setLastModifiedSync(time);

  @override
  RandomAccessFile openSync({FileMode mode = FileMode.read}) => _file.openSync(mode: mode);

  @override
  String readAsStringSync({Encoding encoding = utf8}) => _file.readAsStringSync(encoding: encoding);

  @override
  void writeAsStringSync(
    String contents, {
    FileMode mode = FileMode.write,
    Encoding encoding = utf8,
    bool flush = false,
  }) => _file.writeAsStringSync(contents, mode: mode, encoding: encoding, flush: flush);

  @override
  Future<String> readAsString({Encoding encoding = utf8}) => _file.readAsString(encoding: encoding);

  @override
  Future<File> writeAsString(
    String contents, {
    FileMode mode = FileMode.write,
    Encoding encoding = utf8,
    bool flush = false,
  }) => _file.writeAsString(contents, mode: mode, encoding: encoding, flush: flush);

  @override
  dynamic noSuchMethod(Invocation invocation) => super.noSuchMethod(invocation);
}

/// The time of a waiter at the refresh lock: it passes only in the pauses between two looks.
class _LockTime {
  Duration now = Duration.zero;
  void Function()? passed;

  Future<void> pause(Duration time) async {
    now += time;
    passed?.call();
    await Future<void>.delayed(Duration.zero);
  }
}

/// Worker entry point for the real cross-isolate [FileSessionRefreshLock] test.
Future<void> _isolateLockWorker(Map<String, Object?> args) async {
  final sendPort = args['port']! as SendPort;
  final lockDir = args['lockDir']! as String;
  final logFile = File(args['logFile']! as String);
  final workerId = args['workerId']! as String;

  final lock = FileSessionRefreshLock(() async => lockDir, pollInterval: const Duration(milliseconds: 5));
  await lock.runExclusive('sys-shared', () async {
    logFile.writeAsStringSync('enter:$workerId\n', mode: FileMode.append, flush: true);
    await Future<void>.delayed(const Duration(milliseconds: 60));
    logFile.writeAsStringSync('exit:$workerId\n', mode: FileMode.append, flush: true);
  });
  sendPort.send(workerId);
}

void main() {
  group('whether a request may have reached the server (#1189)', () {
    Future<ApiException> failure(ServerAddress address) async {
      try {
        await sendHttpRequest(
          client: HttpClient(),
          address: address,
          method: 'POST',
          path: '/api/app/refresh',
          body: ApiBody.json({'refresh_token': 'npr_x'}),
          timeout: const Duration(seconds: 5),
        );
      } on ApiException catch (e) {
        return e;
      }
      fail('the request went through');
    }

    test('a connection refused never left', () async {
      final closed = await ServerSocket.bind(InternetAddress.loopbackIPv4, 0);
      final port = closed.port;
      await closed.close();
      final e = await failure(ServerAddress.stored('http://127.0.0.1:$port', allowPlainHttp: true)!);
      expect(e.failure, ApiFailure.network);
      expect(e.maybeArrived, isFalse);
    });

    test('a TLS handshake that fails never left', () async {
      // Answers the handshake with bytes that are no TLS.
      final plain = await ServerSocket.bind(InternetAddress.loopbackIPv4, 0);
      addTearDown(plain.close);
      plain.listen((socket) {
        socket.add(utf8.encode('HTTP/1.1 400 Bad Request\r\n\r\n'));
        unawaited(socket.close());
      });
      final e = await failure(ServerAddress.stored('https://127.0.0.1:${plain.port}')!);
      expect(e.failure, isNot(ApiFailure.badAnswer));
      expect(e.maybeArrived, isFalse);
    });

    test('an answer lost after the request was sent may have arrived', () async {
      final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      addTearDown(() => server.close(force: true));
      server.listen((r) async {
        await r.drain<void>();
        (await r.response.detachSocket(writeHeaders: false)).destroy();
      });
      final e = await failure(ServerAddress.stored('http://127.0.0.1:${server.port}', allowPlainHttp: true)!);
      expect(e.failure, ApiFailure.network);
      expect(e.maybeArrived, isTrue);
    });

    test('a failure the transport does not describe counts as may have arrived', () {
      expect(const ApiException(ApiFailure.network).maybeArrived, isTrue);
    });
  });

  setUp(() {
    HttpOverrides.global = null;
  });

  test('proactive refresh persists new pair BEFORE using it and sends no cookies, CSRF or Origin', () async {
    var now = DateTime.utc(2026, 12, 7, 15, 0);
    final server = await _AppSessionServer.start(() => now);
    addTearDown(server.close);

    final keys = MemoryInstallKeyStore();
    await keys.ensureKey('key-1');
    var stored = server.initialCredentials();
    final events = <String>[];

    final factory = HttpConnectionFactory(client: HttpClient.new);
    final conn = factory.connectApp(
      systemId: 'sys-1',
      address: server.address,
      session: stored,
      keyStore: keys,
      readStored: () async => stored,
      writeStored: (next) async {
        events.add('stored:${next.accessToken}');
        stored = next;
        return true;
      },
      onRevoked: (_, _) async => events.add('revoked'),
      lock: MemorySessionRefreshLock(),
      clock: () => now,
    );
    addTearDown(() => conn.close(force: true));

    // Advance within the 60 s proactive refresh window (9m 15s into 10m access).
    now = now.add(const Duration(minutes: 9, seconds: 15));
    final data = await conn.caller.json('GET', '/api/me');
    expect(data, {'id': '1', 'username': 'e2e_owner'});

    expect(server.refreshHits, 1);
    expect(server.sawCookie, isFalse);
    expect(server.sawCsrf, isFalse);
    expect(server.sawOriginOnHttp, isFalse);
    expect(events, ['stored:${server.currentAccess}']);
    // The stored token must already match the access token sent to /api/me.
    expect(server.accessTokensSeen.single, stored.accessToken);
  });

  test('renews ahead only when the access token ends within the time asked for (#3425)', () async {
    var now = DateTime.utc(2026, 12, 7, 15, 0);
    final server = await _AppSessionServer.start(() => now);
    addTearDown(server.close);
    final keys = MemoryInstallKeyStore();
    await keys.ensureKey('key-1');
    var stored = server.initialCredentials();
    final conn = HttpConnectionFactory(client: HttpClient.new).connectApp(
      systemId: 'sys-1',
      address: server.address,
      session: stored,
      keyStore: keys,
      readStored: () async => stored,
      writeStored: (next) async {
        stored = next;
        return true;
      },
      onRevoked: (_, _) async {},
      lock: MemorySessionRefreshLock(),
      clock: () => now,
    );
    addTearDown(() => conn.close(force: true));
    const ahead = Duration(seconds: 150);
    now = now.add(const Duration(minutes: 7, seconds: 29));
    await conn.renewAccess(ahead);
    expect(server.refreshHits, 0);
    now = now.add(const Duration(seconds: 1));
    await conn.renewAccess(ahead);
    await conn.renewAccess(ahead);
    expect(server.refreshHits, 1);
    expect(stored.accessToken, server.currentAccess);
  });

  test('a store that refuses the new pair keeps it in memory: no refresh sends the spent token (#1157)', () async {
    var now = DateTime.utc(2026, 12, 7, 15, 0);
    final server = await _AppSessionServer.start(() => now);
    addTearDown(server.close);

    final keys = MemoryInstallKeyStore();
    await keys.ensureKey('key-1');
    var stored = server.initialCredentials();
    final firstRefresh = stored.refreshToken;
    var refusals = 2;
    var revoked = false;

    final factory = HttpConnectionFactory(client: HttpClient.new);
    final conn = factory.connectApp(
      systemId: 'sys-1',
      address: server.address,
      session: stored,
      keyStore: keys,
      readStored: () async => stored,
      writeStored: (next) async {
        // The keyring is locked, and the person dismissed the unlock prompt.
        if (refusals > 0) {
          refusals--;
          throw StateError('keyring locked');
        }
        stored = next;
        return true;
      },
      onRevoked: (_, _) async => revoked = true,
      lock: MemorySessionRefreshLock(),
      clock: () => now,
    );
    addTearDown(() => conn.close(force: true));

    // The access token runs out: the refresh rotates, the store refuses.
    now = now.add(const Duration(minutes: 11));
    expect(await conn.caller.json('GET', '/api/me'), {'id': '1', 'username': 'e2e_owner'});
    expect(stored.refreshToken, firstRefresh, reason: 'the store has not taken the new pair');

    // Later the next refresh must send the new token,
    // not the spent stored one (that would end the session as reuse). The
    // store still refuses once before it, then takes the newest pair.
    now = now.add(const Duration(minutes: 11));
    expect(await conn.caller.json('GET', '/api/me'), {'id': '1', 'username': 'e2e_owner'});
    expect(server.refreshHits, 2);
    expect(server.revoked, isFalse);
    expect(revoked, isFalse);
    now = now.add(const Duration(minutes: 11));
    expect(await conn.caller.json('GET', '/api/me'), {'id': '1', 'username': 'e2e_owner'});
    expect(server.revoked, isFalse);
    expect(stored.refreshToken, server.currentRefresh, reason: 'stored once the store took it');
  });

  test('lost answer during refresh: the old refresh token goes out again once its proof is stale', () async {
    var now = DateTime.utc(2026, 12, 7, 15, 0);
    final server = await _AppSessionServer.start(() => now);
    addTearDown(server.close);
    server.dropNextRefreshResponses = 1;

    final keys = MemoryInstallKeyStore();
    await keys.ensureKey('key-1');
    var stored = server.initialCredentials();
    final oldRefresh = stored.refreshToken;
    var revoked = false;

    final factory = HttpConnectionFactory(client: HttpClient.new);
    final conn = factory.connectApp(
      systemId: 'sys-1',
      address: server.address,
      session: stored,
      keyStore: keys,
      readStored: () async => stored,
      writeStored: (next) async {
        stored = next;
        return true;
      },
      onRevoked: (_, _) async => revoked = true,
      lock: MemorySessionRefreshLock(),
      clock: () => now,
      spentNotes: MemorySpentTokenNotes(),
    );
    addTearDown(() => conn.close(force: true));

    // Expire access token to trigger refresh; first response drops on the wire.
    now = now.add(const Duration(minutes: 11));
    await expectLater(conn.caller.json('GET', '/api/me'), throwsA(isA<ApiException>()));
    expect(server.refreshHits, 1, reason: 'no retry at once (#1832)');
    // A request at once waits too; after the proof window it renews.
    await expectLater(conn.caller.json('GET', '/api/me'), throwsA(isA<ApiException>()));
    expect(server.refreshHits, 1);
    now = now.add(const Duration(seconds: 71));
    final data = await conn.caller.json('GET', '/api/me');
    expect(data, {'id': '1', 'username': 'e2e_owner'});
    expect(server.refreshHits, 2);
    expect(revoked, isFalse);
    expect(stored.refreshToken, isNot(oldRefresh));
    expect(stored.refreshToken, server.currentRefresh);
  });

  test(
    'notes that can\'t be written: a lost answer over HTTP is not sent again at once and signs nobody out',
    () async {
      var now = DateTime.utc(2026, 12, 7, 15, 0);
      final server = await _AppSessionServer.start(() => now);
      addTearDown(server.close);
      server.dropNextRefreshResponses = 5;

      final keys = MemoryInstallKeyStore();
      await keys.ensureKey('key-1');
      var stored = server.initialCredentials();
      var revoked = false;

      final factory = HttpConnectionFactory(client: HttpClient.new);
      final conn = factory.connectApp(
        systemId: 'sys-1',
        address: server.address,
        session: stored,
        keyStore: keys,
        readStored: () async => stored,
        writeStored: (next) async {
          stored = next;
          return true;
        },
        onRevoked: (_, _) async => revoked = true,
        lock: MemorySessionRefreshLock(),
        clock: () => now,
        spentNotes: MemorySpentTokenNotes()..refuseWrites = true,
      );
      addTearDown(() => conn.close(force: true));

      now = now.add(const Duration(minutes: 11));
      await expectLater(
        conn.caller.json('GET', '/api/me'),
        throwsA(isA<ApiException>().having((e) => e.failure, 'failure', ApiFailure.network)),
      );
      expect(server.refreshHits, 1, reason: 'no retry at once, also without notes (#1832)');
      expect(revoked, isFalse, reason: 'notes that can\'t be written sign nobody out');
    },
  );

  test('concurrent API calls trigger only a single serialized refresh', () async {
    var now = DateTime.utc(2026, 12, 7, 15, 0);
    final server = await _AppSessionServer.start(() => now);
    addTearDown(server.close);

    final keys = MemoryInstallKeyStore();
    await keys.ensureKey('key-1');
    var stored = server.initialCredentials();
    var writeCount = 0;

    final factory = HttpConnectionFactory(client: HttpClient.new);
    final conn = factory.connectApp(
      systemId: 'sys-1',
      address: server.address,
      session: stored,
      keyStore: keys,
      readStored: () async => stored,
      writeStored: (next) async {
        writeCount++;
        stored = next;
        return true;
      },
      onRevoked: (_, _) async {},
      lock: MemorySessionRefreshLock(),
      clock: () => now,
    );
    addTearDown(() => conn.close(force: true));

    now = now.add(const Duration(minutes: 11));
    final results = await Future.wait([for (var i = 0; i < 6; i++) conn.caller.json('GET', '/api/me')]);
    expect(results, hasLength(6));
    expect(server.refreshHits, 1, reason: 'six concurrent calls must coalesce into one refresh');
    expect(writeCount, 1);
  });

  test('FileSessionRefreshLock serializes across real Dart isolates and reuses rotated tokens', () async {
    final tempDir = await Directory.systemTemp.createTemp('neopbx_iso_lock_');
    addTearDown(() async {
      if (tempDir.existsSync()) await tempDir.delete(recursive: true);
    });
    final logFile = File('${tempDir.path}/trace.log');
    final port = ReceivePort();
    addTearDown(port.close);
    // It hung once in 280 runs under load (#2349): a run still going after
    // 25 s says what it waits for, the lock files and the trace. A worker
    // that waits too long for the lock sends that as its error
    final hangReport = Timer(const Duration(seconds: 25), () {
      stderr.writeln('isolate lock test still running after 25 s; its folder:');
      for (final f in tempDir.listSync()) {
        final content = f is File ? f.readAsStringSync() : '';
        stderr.writeln('  ${f.path} (modified ${f.statSync().modified.toIso8601String()}): $content');
      }
    });
    addTearDown(hangReport.cancel);

    await Future.wait([
      Isolate.spawn(_isolateLockWorker, {
        'port': port.sendPort,
        'lockDir': tempDir.path,
        'logFile': logFile.path,
        'workerId': 'A',
      }, onError: port.sendPort),
      Isolate.spawn(_isolateLockWorker, {
        'port': port.sendPort,
        'lockDir': tempDir.path,
        'logFile': logFile.path,
        'workerId': 'B',
      }, onError: port.sendPort),
      Isolate.spawn(_isolateLockWorker, {
        'port': port.sendPort,
        'lockDir': tempDir.path,
        'logFile': logFile.path,
        'workerId': 'C',
      }, onError: port.sendPort),
    ]);

    final done = <String>[];
    await for (final msg in port) {
      // A worker that throws sends its error and stack instead of its name
      if (msg is! String) fail('a worker ended early: $msg');
      done.add(msg);
      if (done.length == 3) break;
    }

    final lines = logFile.readAsLinesSync();
    expect(lines, hasLength(6));
    // Strict mutual exclusion: enter X must be immediately followed by exit X.
    for (var i = 0; i < 6; i += 2) {
      final entered = lines[i].split(':');
      final exited = lines[i + 1].split(':');
      expect(entered[0], 'enter');
      expect(exited[0], 'exit');
      expect(exited[1], entered[1], reason: 'isolates must never interleave inside the lock: $lines');
    }

    // Also verify two AppSessionManagers sharing storage reuse the first rotation.
    var now = DateTime.utc(2026, 12, 7, 15, 0);
    final server = await _AppSessionServer.start(() => now);
    addTearDown(server.close);
    final keys = MemoryInstallKeyStore();
    await keys.ensureKey('key-1');
    var sharedStore = server.initialCredentials();
    final lock = FileSessionRefreshLock(() async => tempDir.path, pollInterval: const Duration(milliseconds: 5));
    final factory = HttpConnectionFactory(client: HttpClient.new);

    ServerConnection makeConn() => factory.connectApp(
      systemId: 'sys-1',
      address: server.address,
      session: sharedStore,
      keyStore: keys,
      readStored: () async => sharedStore,
      writeStored: (next) async {
        sharedStore = next;
        return true;
      },
      onRevoked: (_, _) async {},
      lock: lock,
      clock: () => now,
    );

    final c1 = makeConn();
    final c2 = makeConn();
    addTearDown(() {
      c1.close(force: true);
      c2.close(force: true);
    });

    now = now.add(const Duration(minutes: 11));
    await Future.wait([c1.caller.json('GET', '/api/me'), c2.caller.json('GET', '/api/me')]);
    expect(server.refreshHits, 1, reason: 'second manager must read rotated tokens from storage under lock');
  }, timeout: const Timeout(Duration(minutes: 3)));

  test('a reused refresh token triggers sign-out callback with refreshReused reason', () async {
    var now = DateTime.utc(2026, 12, 7, 15, 0);
    final server = await _AppSessionServer.start(() => now);
    addTearDown(server.close);

    final keys = MemoryInstallKeyStore();
    await keys.ensureKey('key-1');
    final initial = server.initialCredentials();
    var stored = initial;
    AppSignOutReason? revokedReason;

    final factory = HttpConnectionFactory(client: HttpClient.new);
    final conn = factory.connectApp(
      systemId: 'sys-1',
      address: server.address,
      session: stored,
      keyStore: keys,
      readStored: () async => stored,
      writeStored: (next) async {
        stored = next;
        return true;
      },
      onRevoked: (reason, _) async => revokedReason = reason,
      lock: MemorySessionRefreshLock(),
      clock: () => now,
    );
    addTearDown(() => conn.close(force: true));

    // Rotate once and use the new pair, then simulate presenting the old spent refresh token.
    now = now.add(const Duration(minutes: 11));
    await conn.caller.json('GET', '/api/me');
    expect(server.accessUsed, isTrue);

    // Rewind stored state to the spent refresh token (simulating divergence / reuse).
    stored = initial;
    now = now.add(const Duration(minutes: 11));
    await expectLater(
      conn.caller.json('GET', '/api/me'),
      throwsA(isA<ApiException>().having((e) => e.status, 'status', 401)),
    );
    expect(server.revoked, isTrue);
    expect(revokedReason, AppSignOutReason.refreshReused);
  });

  test('clock skew (fast or slow phone clock) calibrates from Date header on both API calls and refresh', () async {
    for (final skew in [const Duration(minutes: 10), const Duration(minutes: -10)]) {
      var serverNow = DateTime.utc(2026, 12, 7, 15, 0);
      final server = await _AppSessionServer.start(() => serverNow);
      addTearDown(server.close);

      final keys = MemoryInstallKeyStore();
      await keys.ensureKey('key-1');
      var stored = server.initialCredentials();
      var revoked = false;

      final factory = HttpConnectionFactory(client: HttpClient.new);
      final conn = factory.connectApp(
        systemId: 'sys-1',
        address: server.address,
        session: stored,
        keyStore: keys,
        readStored: () async => stored,
        writeStored: (next) async {
          stored = next;
          return true;
        },
        onRevoked: (_, _) async => revoked = true,
        lock: MemorySessionRefreshLock(),
        // Phone clock is skewed by +/- 10 minutes relative to the server.
        clock: () => serverNow.add(skew),
      );
      addTearDown(() => conn.close(force: true));

      final data = await conn.caller.json('GET', '/api/me');
      expect(data, {'id': '1', 'username': 'e2e_owner'});
      expect(revoked, isFalse);

      // Now expire the access token and verify refresh also succeeds under skew.
      serverNow = serverNow.add(const Duration(minutes: 11));
      final again = await conn.caller.json('GET', '/api/me');
      expect(again, {'id': '1', 'username': 'e2e_owner'});
      expect(revoked, isFalse);
      expect(server.refreshHits, greaterThanOrEqualTo(1));
    }
  });

  test('shared live event socket omits Origin, shares one DPoP socket across leases, refreshes on 1008 expiry with resync, and stops when revoked', () async {
    var now = DateTime.utc(2026, 12, 7, 15, 0);
    final server = await _AppSessionServer.start(() => now);
    addTearDown(server.close);

    final keys = MemoryInstallKeyStore();
    await keys.ensureKey('key-1');
    var stored = server.initialCredentials();
    var revoked = false;

    final factory = HttpConnectionFactory(client: HttpClient.new);
    final conn = factory.connectApp(
      systemId: 'sys-1',
      address: server.address,
      session: stored,
      keyStore: keys,
      readStored: () async => stored,
      writeStored: (next) async {
        stored = next;
        return true;
      },
      onRevoked: (_, _) async => revoked = true,
      lock: MemorySessionRefreshLock(),
      clock: () => now,
    );
    addTearDown(() => conn.close(force: true));

    final leaseA = conn.acquireLiveEvents();
    final leaseB = conn.acquireLiveEvents();
    addTearDown(() async {
      await leaseA.release();
      await leaseB.release();
    });
    expect(identical(leaseA.socket, leaseB.socket), isTrue, reason: 'both leases must share one DPoP socket');

    final resyncsA = <String>[];
    final resyncsB = <String>[];
    final subA = leaseA.socket.messages.listen((m) {
      if (m.type == LiveMessage.resync) resyncsA.add(m.type);
    });
    final subB = leaseB.socket.messages.listen((m) {
      if (m.type == LiveMessage.resync) resyncsB.add(m.type);
    });
    addTearDown(() async {
      await subA.cancel();
      await subB.cancel();
    });

    if (leaseA.socket.state.status != LiveStatus.open) {
      await leaseA.socket.states.firstWhere((s) => s.status == LiveStatus.open);
    }
    expect(server.sawOriginOnWs, isFalse, reason: 'native websocket handshake must omit Origin');
    expect(server.socketUpgrades, 1, reason: 'two leases must open only one /ws/console-events socket');

    // Server closes socket with 1008 when access token expires -> shared socket refreshes, reconnects, and emits resync to both listeners!
    now = now.add(const Duration(minutes: 11));
    await server.sockets.first.close(1008, 'access expired');
    await leaseA.socket.states.firstWhere((s) => s.status == LiveStatus.open && server.socketUpgrades >= 2);
    await Future<void>.delayed(Duration.zero);
    expect(server.refreshHits, 1);
    expect(revoked, isFalse);
    expect(resyncsA, [LiveMessage.resync]);
    expect(resyncsB, [LiveMessage.resync]);

    // Now revoke the session on the server and close socket with 1008 -> shared socket must stop with signedOut!
    server.revoked = true;
    await server.sockets.first.close(1008, 'session revoked');
    await leaseA.socket.states.firstWhere((s) => s.status == LiveStatus.signedOut);
    expect(revoked, isTrue);
  });

  test(
    'openSipSocket offers subprotocol sip, omits Origin, strips ?device= from DPoP htu and refreshes on 401',
    () async {
      final now = DateTime.utc(2026, 12, 7, 15, 0);
      final server = await _AppSessionServer.start(() => now);
      addTearDown(server.close);

      final keys = MemoryInstallKeyStore();
      await keys.ensureKey('key-1');
      var stored = server.initialCredentials();
      var revoked = false;

      final factory = HttpConnectionFactory(client: HttpClient.new);
      final conn = factory.connectApp(
        systemId: 'sys-1',
        address: server.address,
        session: stored,
        keyStore: keys,
        readStored: () async => stored,
        writeStored: (next) async {
          stored = next;
          return true;
        },
        onRevoked: (_, _) async => revoked = true,
        lock: MemorySessionRefreshLock(),
        clock: () => now,
      );
      addTearDown(() => conn.close(force: true));

      // Fresh per-call DPoP headers for custom socket dialers.
      final h1 = await conn.appAuthHeaders('GET', '/ws/sip');
      final h2 = await conn.appAuthHeaders('GET', '/ws/sip');
      expect(h1[HttpHeaders.authorizationHeader], startsWith('DPoP '));
      expect(h1['DPoP'], isNot(equals(h2['DPoP'])), reason: 'each call must mint a fresh DPoP proof');

      final ws = await conn.openSipSocket(deviceId: 'dev-42');
      addTearDown(ws.close);
      expect(ws.protocol, 'sip');
      expect(server.lastSipProtocol, 'sip');
      expect(server.lastSipDeviceQuery, 'dev-42');
      expect(server.sawOriginOnWs, isFalse);

      // Expire the access token on the server while keeping the client's local expiry ahead
      // so openSipSocket hits 401 on the first upgrade attempt and recovers via refresh.
      server.accessExpiresAt = now.subtract(const Duration(seconds: 5));
      final ws2 = await conn.openSipSocket(deviceId: 'dev-42');
      addTearDown(ws2.close);
      expect(ws2.protocol, 'sip');
      expect(server.refreshHits, 1, reason: 'openSipSocket must refresh once after 401 upgrade refusal');
      expect(revoked, isFalse);

      // refreshAppSession returns false when the session has been revoked on the server.
      server.revoked = true;
      expect(await conn.refreshAppSession(), isFalse);
      expect(revoked, isTrue);
    },
  );

  test('refresh gate blocks refresh token use without wiping session when app lock refuses', () async {
    var now = DateTime.utc(2026, 12, 7, 15, 0);
    final server = await _AppSessionServer.start(() => now);
    addTearDown(server.close);

    final keys = MemoryInstallKeyStore();
    await keys.ensureKey('key-1');
    var stored = server.initialCredentials();
    var revoked = false;
    var allowRefresh = false;

    final factory = HttpConnectionFactory(client: HttpClient.new);
    final conn = factory.connectApp(
      systemId: 'sys-1',
      address: server.address,
      session: stored,
      keyStore: keys,
      readStored: () async => stored,
      writeStored: (next) async {
        stored = next;
        return true;
      },
      onRevoked: (_, _) async => revoked = true,
      lock: MemorySessionRefreshLock(),
      refreshGate: () async => allowRefresh,
      clock: () => now,
    );
    addTearDown(() => conn.close(force: true));

    now = now.add(const Duration(minutes: 11));
    await expectLater(conn.caller.json('GET', '/api/me'), throwsA(isA<AppLockRequiredException>()));
    expect(server.refreshHits, 0, reason: 'refresh token must not be sent while app lock blocks it');
    expect(revoked, isFalse);

    // Once unlocked, refresh proceeds cleanly.
    allowRefresh = true;
    final data = await conn.caller.json('GET', '/api/me');
    expect(data, {'id': '1', 'username': 'e2e_owner'});
    expect(server.refreshHits, 1);
  });

  test('AppSessionCredentials toString never leaks access or refresh tokens', () {
    final creds = AppSessionCredentials(
      sessionId: 'sess-99',
      keyId: 'key-99',
      accessToken: 'npa_super_secret_access_token_value',
      refreshToken: 'npr_super_secret_refresh_token_value',
      accessExpiresAt: DateTime.utc(2026, 12, 7, 15, 10),
      refreshExpiresAt: DateTime.utc(2027, 3, 7, 15, 0),
    );
    final text = creds.toString();
    expect(text, isNot(contains('npa_super_secret')));
    expect(text, isNot(contains('npr_super_secret')));
  });

  test('403 address_not_allowed, 403 address_blocked, 429 rate limits and 5xx server errors on refresh keep key and tokens intact and report reachability', () async {
    var now = DateTime.utc(2026, 12, 7, 15, 0);
    final server = await _AppSessionServer.start(() => now);
    addTearDown(server.close);

    final keys = MemoryInstallKeyStore();
    await keys.ensureKey('key-1');
    var stored = server.initialCredentials();
    final initialRefresh = stored.refreshToken;
    var revoked = false;
    AppReachabilityBlock? currentBlock;

    final factory = HttpConnectionFactory(client: HttpClient.new, liveBackoff: (_) => const Duration(milliseconds: 20));
    final conn = factory.connectApp(
      systemId: 'sys-1',
      address: server.address,
      session: stored,
      keyStore: keys,
      readStored: () async => stored,
      writeStored: (next) async {
        stored = next;
        return true;
      },
      onRevoked: (_, _) async => revoked = true,
      onReachabilityChanged: (block) => currentBlock = block,
      lock: MemorySessionRefreshLock(),
      clock: () => now,
    );
    addTearDown(() => conn.close(force: true));

    // Expire the access token so every attempt hits POST /api/app/refresh.
    now = now.add(const Duration(minutes: 11));

    // 1. 403 address_not_allowed (outside the console's IP allow list).
    server.refreshOverride = (r, at) => server._reply(r, 403, {
      'success': false,
      'code': 'address_not_allowed',
      'error': 'The console does not take requests from your address.',
    }, at);
    await expectLater(
      conn.caller.json('GET', '/api/me'),
      throwsA(isA<ApiException>().having((e) => e.code, 'code', 'address_not_allowed')),
    );
    expect(revoked, isFalse, reason: '403 address_not_allowed must not wipe session');
    expect(await keys.hasKey('key-1'), isTrue);
    expect(stored.refreshToken, initialRefresh);
    expect(currentBlock?.kind, AppReachabilityKind.addressNotAllowed);

    // Live socket 1008 refresh during 403 address_not_allowed also retries without signing out!
    final lease = conn.acquireLiveEvents();
    addTearDown(lease.release);
    server.wsRefuseStatus = 401;
    await lease.socket.states.firstWhere((s) => s.status == LiveStatus.waiting);
    expect(lease.socket.state.status, isNot(LiveStatus.signedOut));
    expect(revoked, isFalse);
    await lease.release();
    await lease.socket.stop();
    server.wsRefuseStatus = null;

    // 2. 403 address_blocked.
    server.refreshOverride = (r, at) => server._reply(r, 403, {
      'success': false,
      'code': 'address_blocked',
      'error': 'Requests from your address are blocked.',
    }, at);
    await expectLater(
      conn.caller.json('GET', '/api/me'),
      throwsA(isA<ApiException>().having((e) => e.code, 'code', 'address_blocked')),
    );
    expect(revoked, isFalse);
    expect(await keys.hasKey('key-1'), isTrue);
    expect(stored.refreshToken, initialRefresh);
    expect(currentBlock?.kind, AppReachabilityKind.addressBlocked);

    // 3. 429 rate_limited.
    server.refreshOverride = (r, at) {
      r.response.headers.set('Retry-After', '60');
      server._reply(r, 429, {
        'success': false,
        'code': 'rate_limited',
        'error': 'Too many requests. Wait a moment and try again.',
      }, at);
    };
    await expectLater(
      conn.caller.json('GET', '/api/me'),
      throwsA(isA<ApiException>().having((e) => e.status, 'status', 429)),
    );
    expect(revoked, isFalse);
    expect(await keys.hasKey('key-1'), isTrue);
    expect(stored.refreshToken, initialRefresh);
    expect(currentBlock?.kind, AppReachabilityKind.rateLimited);
    expect(currentBlock?.retryAfter, const Duration(seconds: 60));

    // 4. 503 internal server error (JSON envelope).
    server.refreshOverride = (r, at) => server._reply(r, 503, {
      'success': false,
      'code': 'internal',
      'error': 'Something went wrong on the server. Try again.',
    }, at);
    await expectLater(
      conn.caller.json('GET', '/api/me'),
      throwsA(isA<ApiException>().having((e) => e.status, 'status', 503)),
    );
    expect(revoked, isFalse);
    expect(await keys.hasKey('key-1'), isTrue);
    expect(stored.refreshToken, initialRefresh);
    expect(currentBlock?.kind, AppReachabilityKind.serverError);

    // 5. 502 HTML gateway error with a wildly skewed proxy Date header:
    // must keep credentials, classify as serverError, and NOT poison clockOffset!
    final manager = (conn.caller as AppApiCaller).sessionManager;
    expect(manager.clockOffset, Duration.zero);
    server.refreshOverride = (r, _) {
      r.response
        ..statusCode = 502
        ..headers.contentType = ContentType.html
        ..headers.set(HttpHeaders.dateHeader, HttpDate.format(now.add(const Duration(hours: 6))))
        ..write('<html><body>502 Bad Gateway</body></html>');
      unawaited(r.response.close());
    };
    await expectLater(
      conn.caller.json('GET', '/api/me'),
      throwsA(isA<ApiException>().having((e) => e.status, 'status', 502)),
    );
    expect(revoked, isFalse);
    expect(manager.clockOffset, Duration.zero, reason: 'non-JSON proxy HTML error must not poison clock offset');
    expect(currentBlock?.kind, AppReachabilityKind.serverError);

    // 6. Non-token 401 (e.g. proxy or impersonation_ended) does NOT wipe credentials.
    server.refreshOverride = (r, at) =>
        server._reply(r, 401, {'success': false, 'code': 'impersonation_ended', 'error': 'Viewing ended.'}, at);
    await expectLater(
      conn.caller.json('GET', '/api/me'),
      throwsA(isA<ApiException>().having((e) => e.code, 'code', 'impersonation_ended')),
    );
    expect(revoked, isFalse);
    expect(await keys.hasKey('key-1'), isTrue);
    expect(stored.refreshToken, initialRefresh);

    // 7. Returning to an allowed network succeeds with the preserved refresh token and clears reachabilityBlock!
    server.refreshOverride = null;
    final data = await conn.caller.json('GET', '/api/me');
    expect(data, {'id': '1', 'username': 'e2e_owner'});
    expect(revoked, isFalse);
    expect(currentBlock, isNull, reason: 'successful refresh clears reachability block');
    expect(stored.refreshToken, isNot(initialRefresh));
    expect(stored.refreshToken, server.currentRefresh);
  });

  test('400 app_update_required on refresh revokes with updateRequired reason', () async {
    var now = DateTime.utc(2026, 12, 7, 15, 0);
    final server = await _AppSessionServer.start(() => now);
    addTearDown(server.close);

    final keys = MemoryInstallKeyStore();
    await keys.ensureKey('key-1');
    var stored = server.initialCredentials();
    AppSignOutReason? revokedReason;

    final factory = HttpConnectionFactory(client: HttpClient.new);
    final conn = factory.connectApp(
      systemId: 'sys-1',
      address: server.address,
      session: stored,
      keyStore: keys,
      readStored: () async => stored,
      writeStored: (next) async {
        stored = next;
        return true;
      },
      onRevoked: (reason, _) async => revokedReason = reason,
      lock: MemorySessionRefreshLock(),
      clock: () => now,
    );
    addTearDown(() => conn.close(force: true));

    now = now.add(const Duration(minutes: 11));
    server.refreshOverride = (r, at) =>
        server._reply(r, 400, {'success': false, 'code': 'app_update_required', 'error': 'Update the app.'}, at);

    await expectLater(
      conn.caller.json('GET', '/api/me'),
      throwsA(isA<ApiException>().having((e) => e.code, 'code', 'app_update_required')),
    );
    expect(revokedReason, AppSignOutReason.updateRequired);
  });

  test('application-level 401 invalid_credentials on step-up does not trigger token refresh or retry', () async {
    final now = DateTime.utc(2026, 12, 7, 15, 0);
    final server = await _AppSessionServer.start(() => now);
    addTearDown(server.close);

    final keys = MemoryInstallKeyStore();
    await keys.ensureKey('key-1');
    var stored = server.initialCredentials();
    var revoked = false;

    final factory = HttpConnectionFactory(client: HttpClient.new);
    final conn = factory.connectApp(
      systemId: 'sys-1',
      address: server.address,
      session: stored,
      keyStore: keys,
      readStored: () async => stored,
      writeStored: (next) async {
        stored = next;
        return true;
      },
      onRevoked: (_, _) async => revoked = true,
      lock: MemorySessionRefreshLock(),
      clock: () => now,
    );
    addTearDown(() => conn.close(force: true));

    await expectLater(
      conn.caller.json('POST', '/api/app/step-up', body: {'password': 'wrong'}),
      throwsA(isA<ApiException>().having((e) => e.code, 'code', 'invalid_credentials')),
    );
    expect(server.stepUpHits, 1, reason: 'wrong step-up password must not be retried');
    expect(server.refreshHits, 0, reason: 'invalid_credentials must not trigger refresh');
    expect(revoked, isFalse);
  });

  test('a refresh that ends while its lease is renewed leaves no lock behind (#2349)', () async {
    final tempDir = await Directory.systemTemp.createTemp('neopbx_renewed_lock_');
    addTearDown(() => tempDir.delete(recursive: true));
    // The lease is renewed every 50 ms and each run ends right about then:
    // one run in seven left its lock file behind.
    await Future.wait([
      for (var i = 0; i < 100; i++)
        () async {
          final dir = await tempDir.createTemp();
          final lock = FileSessionRefreshLock(() async => dir.path, leaseDuration: const Duration(milliseconds: 150));
          await lock.runExclusive('sys-1', () => Future<void>.delayed(Duration(microseconds: 50000 + (i % 20) * 100)));
        }(),
    ]);
    await Future<void>.delayed(const Duration(milliseconds: 100));
    // Only the mark that the last holder ended
    expect(tempDir.listSync(recursive: true).whereType<File>().map((f) => f.path), everyElement(endsWith('.1.free')));
  });

  group('two processes never hold the refresh lock at once (#2634)', () {
    late Directory dir;
    setUp(() async => dir = await Directory.systemTemp.createTemp('neopbx_two_holders_'));
    tearDown(() => dir.delete(recursive: true));

    var running = 0;
    var most = 0;
    setUp(() => running = most = 0);
    Future<void> hold(Duration time) async {
      most = max(most, ++running);
      await Future<void>.delayed(time);
      running--;
    }

    // Each lock is an owner of its own, as each process has one
    FileSessionRefreshLock owner({
      Duration lease = const Duration(milliseconds: 500),
      Duration ahead = Duration.zero,
    }) => FileSessionRefreshLock(
      () async => dir.path,
      leaseDuration: lease,
      pollInterval: const Duration(milliseconds: 1),
      clock: () => DateTime.now().add(ahead),
    );

    test('when several take over from one that died', () async {
      for (var round = 0; round < 10; round++) {
        final system = 'sys-$round';
        final hash = sha256.convert(utf8.encode(system)).toString().substring(0, 24);
        File('${dir.path}${Platform.pathSeparator}refresh_$hash.1.lock')
          ..createSync()
          ..setLastModifiedSync(DateTime.now().subtract(const Duration(minutes: 5)));
        await Future.wait([
          for (var i = 0; i < 6; i++)
            owner(lease: const Duration(milliseconds: 200))
                .runExclusive(system, () => hold(const Duration(milliseconds: 10))),
        ]);
      }
      expect(most, 1);
    });

    // Two see the lock of one that died; the slower one acts on what it saw
    // only after others took the lock over
    for (final (what, turns) in [('holds it', 1), ('held it and a third one holds it', 2)]) {
      test('when one is slow to take over and another $what', () async {
        final hash = sha256.convert(utf8.encode('sys-1')).toString().substring(0, 24);
        File('${dir.path}${Platform.pathSeparator}refresh_$hash.1.lock')
          ..createSync()
          ..setLastModifiedSync(DateTime.now().subtract(const Duration(minutes: 5)));
        final resume = Completer<void>();
        final process = _StopsAfterLooking(resume.future);
        final slow = IOOverrides.runWithIOOverrides(
          () => owner().runExclusive('sys-1', () => hold(Duration.zero)),
          process,
        );
        await process.stopped.future;
        for (var turn = 1; turn < turns; turn++) {
          await owner().runExclusive('sys-1', () => hold(Duration.zero));
        }
        final entered = Completer<void>();
        final other = owner().runExclusive('sys-1', () {
          entered.complete();
          return hold(const Duration(milliseconds: 400));
        });
        await entered.future;
        resume.complete();
        await Future.wait([slow, other]);
        expect(most, 1);
      });
    }

    test('when one that was suspended wakes up after another took over', () async {
      // Its next renewal is minutes away, as that of a suspended one
      final wake = Completer<void>();
      final suspended = owner(lease: const Duration(hours: 1)).runExclusive('sys-1', () => wake.future);
      await Future<void>.delayed(const Duration(milliseconds: 50));
      final entered = Completer<void>();
      final next = owner(ahead: const Duration(minutes: 5)).runExclusive('sys-1', () {
        entered.complete();
        return hold(const Duration(milliseconds: 400));
      });
      await entered.future;
      wake.complete();
      await suspended;
      await owner().runExclusive('sys-1', () => hold(Duration.zero));
      await next;
      expect(most, 1);
    });

    // Another process, as the system sees it: it holds the lock's files as
    // the app does and renews nothing, as a suspended one, or says whether
    // it could take them
    Future<Process> otherProcess(String system, int number, String mode) async {
      final script = File('${dir.path}${Platform.pathSeparator}other.dart')
        ..writeAsStringSync("""
import 'dart:io';
void main(List<String> args) {
  final alive = File('\${args[0]}.alive').openSync(mode: FileMode.append);
  try {
    alive.lockSync(FileLock.exclusive);
  } on FileSystemException {
    print('held');
    return;
  }
  if (args[1] == 'hold') {
    File('\${args[0]}.lock').writeAsStringSync('\$pid');
    print('holds');
    stdin.readLineSync();
  } else {
    print('free');
  }
}
""");
      final hash = sha256.convert(utf8.encode(system)).toString().substring(0, 24);
      final bin =
          '${Platform.environment['FLUTTER_ROOT']}/bin/cache/dart-sdk/bin/dart${Platform.isWindows ? '.exe' : ''}';
      return Process.start(bin, [script.path, '${dir.path}${Platform.pathSeparator}refresh_$hash.$number', mode]);
    }

    Future<String> said(Process p) => p.stdout.transform(utf8.decoder).transform(const LineSplitter()).first;

    // Its files stay open until it has ended, and Windows removes no open file.
    // It ends by itself: on Windows dart runs the script in a process of its
    // own, which a kill does not reach
    Future<void> end(Process p) async {
      p.stdin.done.ignore();
      p.stdin.writeln();
      await p.exitCode.timeout(
        const Duration(seconds: 20),
        onTimeout: () {
          p.kill(ProcessSignal.sigkill);
          return p.exitCode;
        },
      );
    }

    test('when the other process is suspended, and takes over at once when it is gone (#2660)', () async {
      final other = await otherProcess('sys-1', 1, 'hold');
      addTearDown(() => end(other));
      expect(await said(other), 'holds');
      final time = _LockTime();
      final waiting = FileSessionRefreshLock(
        () async => dir.path,
        leaseDuration: const Duration(milliseconds: 100),
        acquireTimeout: const Duration(seconds: 1),
        elapsed: () => time.now,
        pause: time.pause,
        clock: () => DateTime.now().add(const Duration(minutes: 5)),
        oneProcess: false,
      );
      await expectLater(waiting.runExclusive('sys-1', () async {}), throwsA(isA<ApiException>()));

      await end(other);
      // The lease alone would say an hour
      final next = FileSessionRefreshLock(
        () async => dir.path,
        leaseDuration: const Duration(hours: 1),
        acquireTimeout: const Duration(seconds: 10),
        oneProcess: false,
      );
      expect(await next.runExclusive('sys-1', () async => 'taken over'), 'taken over');
    });

    test('when the other process is suspended, and does not wait long for it (#2660)', () async {
      final other = await otherProcess('sys-1', 1, 'hold');
      addTearDown(() => end(other));
      expect(await said(other), 'holds');
      Future<Duration> giveUp({void Function(Duration now)? passed}) async {
        final time = _LockTime();
        time.passed = () => passed?.call(time.now);
        final waiting = FileSessionRefreshLock(
          () async => dir.path,
          leaseDuration: const Duration(seconds: 2),
          acquireTimeout: const Duration(seconds: 3),
          elapsed: () => time.now,
          pause: time.pause,
          clock: () => DateTime.now().add(const Duration(minutes: 5)),
          oneProcess: false,
        );
        await expectLater(waiting.runExclusive('sys-1', () async {}), throwsA(isA<ApiException>()));
        return time.now;
      }

      // A fifth of the lease
      expect((await giveUp()).inMilliseconds, inInclusiveRange(400, 500));

      // One that runs renews its lease, also when the clock jumped ahead
      final held = dir.listSync().whereType<File>().firstWhere((f) => f.path.endsWith('.1.lock'));
      final from = held.lastModifiedSync();
      var renewals = 0;
      final waited = await giveUp(
        passed: (now) {
          if (now.inMilliseconds ~/ 100 > renewals) held.setLastModifiedSync(from.add(Duration(seconds: ++renewals)));
        },
      );
      expect(waited, greaterThan(const Duration(seconds: 3)));
    });

    test('and takes over in half the lease from an isolate of its own process that ended (#2660)', () async {
      final hash = sha256.convert(utf8.encode('sys-1')).toString().substring(0, 24);
      final held = File('${dir.path}${Platform.pathSeparator}refresh_$hash.1.lock')..writeAsStringSync('$pid');
      final renewed = held.lastModifiedSync();
      final time = _LockTime();
      final lock = FileSessionRefreshLock(
        () async => dir.path,
        leaseDuration: const Duration(seconds: 2),
        elapsed: () => time.now,
        pause: time.pause,
        clock: () => renewed,
      );
      await lock.runExclusive('sys-1', () async {});
      expect(time.now.inMilliseconds, inInclusiveRange(1000, 1100));
    });

    test('as another process sees while this one holds it (#2660)', () async {
      late final Future<void> second;
      await owner().runExclusive('sys-1', () async {
        // A second holder in this process looks too, and gives nothing up
        second = owner(lease: const Duration(hours: 1)).runExclusive('sys-1', () async {});
        await Future<void>.delayed(const Duration(milliseconds: 100));
        final other = await otherProcess('sys-1', 1, 'try');
        expect(await said(other), 'held');
        await end(other);
      });
      await second;
      await owner().runExclusive('sys-1', () async {});
      expect(dir.listSync().where((f) => f.path.endsWith('.alive')), isEmpty);
    });

    test('and on iOS another process is gone (#2660)', () async {
      final hash = sha256.convert(utf8.encode('sys-1')).toString().substring(0, 24);
      File('${dir.path}${Platform.pathSeparator}refresh_$hash.1.lock').writeAsStringSync('${pid + 1}');
      final lock = FileSessionRefreshLock(
        () async => dir.path,
        leaseDuration: const Duration(hours: 1),
        acquireTimeout: const Duration(seconds: 1),
        oneProcess: true,
      );
      expect(await lock.runExclusive('sys-1', () async => 'taken over'), 'taken over');
    });

    test('when the clock jumps ahead', () async {
      final first = owner().runExclusive('sys-1', () => hold(const Duration(seconds: 1)));
      await Future<void>.delayed(const Duration(milliseconds: 50));
      await owner(ahead: const Duration(hours: 1)).runExclusive('sys-1', () => hold(Duration.zero));
      await first;
      expect(most, 1);
    });
  });

  test('FileSessionRefreshLock recovers from corrupt lock file and suspended lease expiry adopts rotated tokens without deleting new lock or replaying spent token', () async {
    final tempDir = await Directory.systemTemp.createTemp('neopbx_stale_lock_');
    addTearDown(() async {
      if (tempDir.existsSync()) await tempDir.delete(recursive: true);
    });

    var now = DateTime.utc(2026, 12, 7, 15, 0);
    final hash = sha256.convert(utf8.encode('sys-corrupt')).toString().substring(0, 24);
    final corruptFile = File('${tempDir.path}${Platform.pathSeparator}refresh_$hash.1.lock');
    corruptFile.writeAsStringSync('{"owner":"crashed-mid-write', flush: true);

    // Advance clock past the 30s lease so the corrupt file's mtime is stale.
    now = corruptFile.statSync().modified.toUtc().add(const Duration(seconds: 35));
    final lock = FileSessionRefreshLock(
      () async => tempDir.path,
      leaseDuration: const Duration(milliseconds: 500),
      acquireTimeout: const Duration(seconds: 2),
      pollInterval: const Duration(milliseconds: 5),
      clock: () => now,
    );
    final ran = await lock.runExclusive('sys-corrupt', () async => 'recovered');
    expect(ran, 'recovered');
    expect(corruptFile.existsSync(), isFalse);

    // Simulate Isolate A suspending inside refreshGate across lease expiry while
    // Isolate B acquires the expired lock, rotates the session, and uses the new access token.
    final server = await _AppSessionServer.start(() => now);
    addTearDown(server.close);
    final keys = MemoryInstallKeyStore();
    await keys.ensureKey('key-1');
    var sharedStore = server.initialCredentials();
    var revokedA = false;
    var revokedB = false;

    final gateEnteredA = Completer<void>();
    final resumeGateA = Completer<bool>();

    final lockA = FileSessionRefreshLock(
      () async => tempDir.path,
      leaseDuration: const Duration(seconds: 30),
      acquireTimeout: const Duration(seconds: 5),
      pollInterval: const Duration(milliseconds: 5),
      clock: () => now,
    );
    final lockB = FileSessionRefreshLock(
      () async => tempDir.path,
      leaseDuration: const Duration(milliseconds: 500),
      acquireTimeout: const Duration(seconds: 5),
      pollInterval: const Duration(milliseconds: 5),
      clock: () => now,
    );

    final factory = HttpConnectionFactory(client: HttpClient.new);
    final connA = factory.connectApp(
      systemId: 'sys-suspend',
      address: server.address,
      session: sharedStore,
      keyStore: keys,
      readStored: () async => sharedStore,
      writeStored: (next) async {
        sharedStore = next;
        return true;
      },
      onRevoked: (_, _) async => revokedA = true,
      lock: lockA,
      refreshGate: () {
        gateEnteredA.complete();
        return resumeGateA.future;
      },
      clock: () => now,
    );
    final connB = factory.connectApp(
      systemId: 'sys-suspend',
      address: server.address,
      session: sharedStore,
      keyStore: keys,
      readStored: () async => sharedStore,
      writeStored: (next) async {
        sharedStore = next;
        return true;
      },
      onRevoked: (_, _) async => revokedB = true,
      lock: lockB,
      clock: () => now,
    );
    addTearDown(() {
      connA.close(force: true);
      connB.close(force: true);
    });

    now = now.add(const Duration(minutes: 11));
    final callA = connA.caller.json('GET', '/api/me');
    await gateEnteredA.future;

    // OS suspends Isolate A for 40 seconds (> 30s leaseDuration). Isolate B wakes up,
    // steals the expired lock, rotates the token pair, and uses the new access token!
    now = now.add(const Duration(seconds: 40));
    final resB = await connB.caller.json('GET', '/api/me');
    expect(resB, {'id': '1', 'username': 'e2e_owner'});
    expect(server.refreshHits, 1);
    expect(server.accessUsed, isTrue);

    // Isolate A now resumes from suspend: it must adopt sharedStore instead of
    // replaying its stale oldRefreshToken (which would trigger reuse revocation!).
    resumeGateA.complete(true);
    final resA = await callA;
    expect(resA, {'id': '1', 'username': 'e2e_owner'});
    expect(server.refreshHits, 1, reason: 'resumed isolate must adopt rotated storage instead of replaying old token');
    expect(server.revoked, isFalse);
    expect(revokedA, isFalse);
    expect(revokedB, isFalse);
  });

  // Suspended between the look at the stored pair and the request while
  // another one renews: the token it read is spent (#2660)
  test('a renewal suspended after its look at the store looks again', () async {
    var now = DateTime.utc(2026, 12, 7, 15, 0);
    final server = await _AppSessionServer.start(() => now);
    addTearDown(server.close);
    final keys = MemoryInstallKeyStore();
    await keys.ensureKey('key-1');
    var shared = server.initialCredentials();
    AppSignOutReason? signedOut;
    final factory = HttpConnectionFactory(client: HttpClient.new);
    ServerConnection connect(Future<AppSessionCredentials?> Function() read) => factory.connectApp(
      systemId: 'sys-1',
      address: server.address,
      session: shared,
      keyStore: keys,
      readStored: read,
      writeStored: (next) async {
        shared = next;
        return true;
      },
      onRevoked: (reason, _) async => signedOut = reason,
      lock: MemorySessionRefreshLock(),
      clock: () => now,
    );
    final other = connect(() async => shared);
    var looks = 0;
    final suspended = connect(() async {
      final read = shared;
      if (++looks == 3) {
        now = now.add(const Duration(seconds: 40));
        await other.caller.json('GET', '/api/me');
      }
      return read;
    });
    addTearDown(() {
      other.close(force: true);
      suspended.close(force: true);
    });
    now = now.add(const Duration(minutes: 11));
    expect(await suspended.caller.json('GET', '/api/me'), {'id': '1', 'username': 'e2e_owner'});
    expect(looks, greaterThan(3));
    expect(server.refreshHits, 1);
    expect(server.revoked, isFalse);
    expect(signedOut, isNull);
  });

  test('permanent OS install key loss (key_not_found) triggers clean session revocation', () async {
    final now = DateTime.utc(2026, 12, 7, 15, 0);
    final server = await _AppSessionServer.start(() => now);
    addTearDown(server.close);

    final keys = MemoryInstallKeyStore();
    await keys.ensureKey('key-1');
    var stored = server.initialCredentials();
    AppSignOutReason? revokedReason;

    final factory = HttpConnectionFactory(client: HttpClient.new);
    final conn = factory.connectApp(
      systemId: 'sys-1',
      address: server.address,
      session: stored,
      keyStore: keys,
      readStored: () async => stored,
      writeStored: (next) async {
        stored = next;
        return true;
      },
      onRevoked: (reason, _) async => revokedReason = reason,
      lock: MemorySessionRefreshLock(),
      clock: () => now,
    );
    addTearDown(() => conn.close(force: true));

    // Prime cached public key, then simulate OS keystore invalidating/deleting the key.
    await conn.caller.json('GET', '/api/me');
    await keys.deleteKey('key-1');

    await expectLater(
      conn.caller.json('GET', '/api/me'),
      throwsA(isA<ApiException>().having((e) => e.code, 'code', 'token_invalid')),
    );
    expect(revokedReason, AppSignOutReason.refreshRefused);
  });
}
