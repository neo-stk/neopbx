import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:ui' show Locale;

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/app/providers.dart';
import 'package:neopbx/core/api/api_caller.dart';
import 'package:neopbx/core/api/app_session.dart';
import 'package:neopbx/core/api/cookie_jar.dart';
import 'package:neopbx/core/api/http_api_caller.dart';
import 'package:neopbx/core/api/server_address.dart';
import 'package:neopbx/core/phone_systems/connection.dart';
import 'package:neopbx/core/phone_systems/phone_system.dart';
import 'package:neopbx/core/storage/stores.dart';
import 'package:neopbx/features/settings/account_security_repository.dart';
import 'package:neopbx/features/settings/settings_providers.dart';

import '../../support/harness.dart';
import '../../support/memory_install_key.dart';

class _LocalSecurityServer {
  _LocalSecurityServer._(this._server);

  final HttpServer _server;
  int myDevicesStatus = 200;
  int browserSessionsStatus = 200;
  int logoutEverywhereStatus = 200;
  int myDevicesCalls = 0;
  int legacyDevicesCalls = 0;
  final List<String> endedSessions = [];
  final List<String> removedAppSessions = [];
  int logoutCalls = 0;
  int logoutEverywhereCalls = 0;
  String? lastAcceptLanguage;

  static Future<_LocalSecurityServer> start() async {
    final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
    final harness = _LocalSecurityServer._(server);
    unawaited(harness._serve());
    return harness;
  }

  ServerAddress get address => ServerAddress.parse('http://127.0.0.1:${_server.port}', allowPlainHttp: true).$1!;

  ServerConnection connection({String? appSessionId}) {
    final cookies = CookieJar({'neopbx.sid': 'x' * 64});
    final http = HttpClient();
    return ServerConnection(
      address: address,
      cookies: cookies,
      caller: HttpApiCaller(address: address, cookies: cookies, client: http),
      appSessionId: appSessionId,
      openLive: () => WebSocket.connect('ws://127.0.0.1:${_server.port}/ws/console-events'),
    );
  }

  Future<void> _serve() async {
    await for (final req in _server) {
      final path = req.uri.path;
      lastAcceptLanguage = req.headers.value(HttpHeaders.acceptLanguageHeader);
      if (req.method == 'GET' && path == '/api/auth/state') {
        req.response.headers.add(HttpHeaders.setCookieHeader, 'neopbx_csrf=csrf.mac; Path=/; HttpOnly');
        _reply(req, 200, {
          'success': true,
          'data': {'csrf_token': 'csrf', 'signed_in': true},
        });
        continue;
      }
      if (req.method == 'GET' && path == '/api/health') {
        _reply(req, 200, {
          'success': true,
          'data': {'status': 'ok', 'product': 'NeoPBX', 'version': '0.1.5', 'store_reachable': true, 'asterisk': 'up'},
        });
        continue;
      }
      if (req.method == 'GET' && path == '/api/me/app-sessions') {
        _reply(req, 200, {
          'success': true,
          'data': {
            'items': [
              {
                'id': 'app-this',
                'name': 'NeoPBX on Pixel 9',
                'kind': 'mobile',
                'created_at': '2026-12-01T08:00:00.000Z',
                'last_used_at': '2026-12-07T08:00:00.000Z',
                'expires_at': '2027-03-01T08:00:00.000Z',
              },
              {
                'id': 'app-laptop',
                'name': 'NeoPBX on ThinkPad',
                'kind': 'desktop',
                'created_at': '2026-12-02T08:00:00.000Z',
                'last_used_at': '2026-12-06T08:00:00.000Z',
                'expires_at': '2027-03-02T08:00:00.000Z',
              },
            ],
            'total': 2,
            'limit': 100,
            'offset': 0,
          },
        });
        continue;
      }
      if (req.method == 'GET' && path == '/api/me/sessions') {
        if (browserSessionsStatus != 200) {
          _reply(req, browserSessionsStatus, {
            'success': false,
            'code': 'token_not_allowed',
            'error': 'Browser session required.',
          });
          continue;
        }
        _reply(req, 200, {
          'success': true,
          'data': {
            'items': [
              {
                'id': 's1',
                'created_at': '2026-12-01T08:00:00.000Z',
                'last_seen_at': '2026-12-07T08:00:00.000Z',
                'expires_at': '2026-12-31T08:00:00.000Z',
                'remember': true,
                'ip': '198.51.100.1',
                'user_agent': 'NeoPBX Mobile',
                'current': true,
              },
              {
                'id': 's2',
                'created_at': '2026-12-02T08:00:00.000Z',
                'last_seen_at': '2026-12-06T08:00:00.000Z',
                'expires_at': '2026-12-31T08:00:00.000Z',
                'remember': false,
                'ip': '198.51.100.2',
                'user_agent': 'Desktop browser',
                'current': false,
              },
            ],
            'total': 2,
            'limit': 100,
            'offset': 0,
          },
        });
        continue;
      }
      if (req.method == 'DELETE' && path.startsWith('/api/me/app-sessions/')) {
        removedAppSessions.add(path.split('/').last);
        _reply(req, 200, {'success': true, 'data': null});
        continue;
      }
      if (req.method == 'DELETE' && path.startsWith('/api/me/sessions/')) {
        endedSessions.add(path.split('/').last);
        _reply(req, 200, {'success': true, 'data': null});
        continue;
      }
      if (req.method == 'POST' && path == '/api/auth/logout') {
        logoutCalls++;
        _reply(req, 200, {'success': true, 'data': null});
        continue;
      }
      if (req.method == 'POST' && path == '/api/auth/logout-everywhere') {
        logoutEverywhereCalls++;
        if (logoutEverywhereStatus != 200) {
          _reply(req, logoutEverywhereStatus, {
            'success': false,
            'code': 'token_not_allowed',
            'error': 'Browser session required.',
          });
          continue;
        }
        _reply(req, 200, {
          'success': true,
          'data': {'ended': 2},
        });
        continue;
      }
      if (req.method == 'GET' && path == '/api/me/devices') {
        myDevicesCalls++;
        if (myDevicesStatus == 409) {
          _reply(req, 409, {'success': false, 'code': 'no_extension', 'error': 'No extension.'});
          continue;
        }
        if (myDevicesStatus == 500) {
          _reply(req, 500, {'success': false, 'code': 'internal', 'error': 'Something went wrong.'});
          continue;
        }
        if (myDevicesStatus != 200) {
          _reply(req, myDevicesStatus, {'success': false, 'code': 'permission_denied', 'error': 'No access.'});
          continue;
        }
        _reply(req, 200, {
          'success': true,
          'data': {
            'items': [
              {
                'id': 'd1',
                'name': 'Desk phone',
                'kind': 'desk_phone',
                'client_kind': '',
                'own': false,
                'enabled': true,
                'registered': true,
                'last_seen_at': '2026-12-07T08:00:00.000Z',
                'created_at': '2026-12-01T00:00:00.000Z',
              },
              {
                'id': 'd2',
                'name': 'Phone app on Pixel 8',
                'kind': 'app',
                'client_kind': 'mobile',
                'own': true,
                'enabled': true,
                'registered': false,
                'last_seen_at': null,
                'created_at': '2026-12-05T00:00:00.000Z',
              },
            ],
            'total': 2,
            'limit': 100,
            'offset': 0,
          },
        });
        continue;
      }
      if (req.method == 'GET' && path == '/api/devices') {
        legacyDevicesCalls++;
        _reply(req, 403, {'success': false, 'code': 'permission_denied', 'error': 'No access.'});
        continue;
      }
      if (req.method == 'GET' && path == '/api/me/status') {
        _reply(req, 200, {
          'success': true,
          'data': {
            'extension_id': '200',
            'number': '200',
            'name': 'Clara Fernhill',
            'department_id': '1',
            'status': 'available',
            'message': '',
            'until': null,
            'revert_to': '',
            'on_call': false,
            'names': {'custom_1': '', 'custom_2': ''},
            'changed_at': null,
          },
        });
        continue;
      }
      _reply(req, 404, {'success': false, 'code': 'not_found', 'error': 'Not found.'});
    }
  }

  void _reply(HttpRequest req, int status, Map<String, Object?> body) {
    req.response
      ..statusCode = status
      ..headers.contentType = ContentType.json
      ..write(jsonEncode(body));
    unawaited(req.response.close());
  }

  Future<void> close() => _server.close(force: true);
}

void main() {
  setUp(() {
    HttpOverrides.global = null;
  });

  test(
    'loads sessions and own devices via GET /api/me/devices without device.view, ends sessions and reads versions',
    () async {
      final server = await _LocalSecurityServer.start();
      addTearDown(server.close);
      final conn = server.connection();
      final repo = ServerAccountSecurityRepository(
        getActiveConnection: () async => conn,
        getConnectionForSystem: (id) async => id == 'fernhill' ? conn : null,
      );

      final snapshot = await repo.loadSessionsAndDevices();
      expect(snapshot.sessions.map((s) => s.id), ['s1', 's2']);
      expect(snapshot.devicesPermissionDenied, isFalse);
      expect(server.myDevicesCalls, 1);
      expect(server.legacyDevicesCalls, 0);
      expect(snapshot.devices, hasLength(2));
      expect(snapshot.devices[0].name, 'Desk phone');
      expect(snapshot.devices[0].deviceType, 'desk_phone');
      expect(snapshot.devices[0].registered, isTrue);
      expect(snapshot.devices[1].name, 'Phone app on Pixel 8');
      expect(snapshot.devices[1].deviceType, 'mobile');
      expect(snapshot.devices[1].registered, isFalse);

      await repo.endSession('s2');
      expect(server.endedSessions, ['s2']);

      await repo.signOutEverywhere();
      expect(server.logoutEverywhereCalls, 1);

      final versions = await repo.loadServerVersions([
        PhoneSystem(
          id: 'fernhill',
          address: server.address,
          name: 'Fernhill IT',
          version: '0.0.92',
          username: 'clara',
          signedIn: true,
        ),
        PhoneSystem(
          id: 'offline',
          address: server.address,
          name: 'Offline',
          version: '0.0.90',
          username: 'clara',
          signedIn: false,
        ),
      ]);
      expect(versions['fernhill'], '0.1.5');
      expect(versions['offline'], '0.0.90');
    },
  );

  test('marks devicesPermissionDenied when GET /api/me/devices returns 403', () async {
    final server = await _LocalSecurityServer.start();
    addTearDown(server.close);
    server.myDevicesStatus = 403;
    final conn = server.connection();
    final repo = ServerAccountSecurityRepository(
      getActiveConnection: () async => conn,
      getConnectionForSystem: (_) async => conn,
    );

    final snapshot = await repo.loadSessionsAndDevices();
    expect(snapshot.sessions, hasLength(2));
    expect(snapshot.devices, isEmpty);
    expect(snapshot.devicesPermissionDenied, isTrue);
  });

  test('a device list the server could not give is an error, not an empty list', () async {
    final server = await _LocalSecurityServer.start();
    addTearDown(server.close);
    server.myDevicesStatus = 500;
    final conn = server.connection();
    final repo = ServerAccountSecurityRepository(
      getActiveConnection: () async => conn,
      getConnectionForSystem: (_) async => conn,
    );

    await expectLater(repo.loadSessionsAndDevices(), throwsA(isA<ApiException>()));
  });

  test('returns empty devices when GET /api/me/devices reports no_extension (409)', () async {
    final server = await _LocalSecurityServer.start();
    addTearDown(server.close);
    server.myDevicesStatus = 409;
    final conn = server.connection();
    final repo = ServerAccountSecurityRepository(
      getActiveConnection: () async => conn,
      getConnectionForSystem: (_) async => conn,
    );

    final snapshot = await repo.loadSessionsAndDevices();
    expect(snapshot.devices, isEmpty);
    expect(snapshot.devicesPermissionDenied, isFalse);
    expect(server.myDevicesCalls, 1);
  });

  test('loads app sessions alongside browser sessions, handles 403 on browser routes, and ends app sessions', () async {
    final server = await _LocalSecurityServer.start();
    addTearDown(server.close);
    final conn = server.connection(appSessionId: 'app-this');
    final repo = ServerAccountSecurityRepository(
      getActiveConnection: () async => conn,
      getConnectionForSystem: (_) async => conn,
    );

    final both = await repo.loadSessionsAndDevices();
    expect(both.appSessions.map((s) => s.id), ['app-this', 'app-laptop']);
    expect(both.currentAppSessionId, 'app-this');
    expect(both.sessions.map((s) => s.id), ['s1', 's2']);
    expect(both.browserSessionsUnavailable, isFalse);

    await repo.endAppSession('app-laptop');
    expect(server.removedAppSessions, ['app-laptop']);

    // Today's server returns 403 token_not_allowed for app sessions on /api/me/sessions
    // and /api/auth/logout-everywhere: screen still loads app sessions and falls back cleanly.
    server.browserSessionsStatus = 403;
    server.logoutEverywhereStatus = 403;
    server.removedAppSessions.clear();

    final appOnly = await repo.loadSessionsAndDevices();
    expect(appOnly.appSessions.map((s) => s.id), ['app-this', 'app-laptop']);
    expect(appOnly.sessions, isEmpty);
    expect(appOnly.browserSessionsUnavailable, isTrue);

    await repo.signOutEverywhere();
    expect(server.removedAppSessions, ['app-laptop', 'app-this'], reason: 'ends other app sessions before this phone');
  });

  test(
    'removing a phone system signs out on that server, wipes its session and keys, and keeps other systems',
    () async {
      final fernhillServer = await _LocalSecurityServer.start();
      final kanzleiServer = await _LocalSecurityServer.start();
      addTearDown(fernhillServer.close);
      addTearDown(kanzleiServer.close);

      final prefs = MemoryPreferencesStore();
      final secrets = MemorySecretStore();
      final keys = MemoryInstallKeyStore();
      await keys.ensureKey('key-fernhill');
      await keys.ensureKey('key-kanzlei');
      final container = ProviderContainer(
        overrides: [
          appConfigProvider.overrideWithValue(const AppConfig(allowPlainHttp: true)),
          preferencesProvider.overrideWithValue(prefs),
          secretStoreProvider.overrideWithValue(secrets),
          installKeyStoreProvider.overrideWithValue(keys),
          sessionRefreshLockProvider.overrideWithValue(MemorySessionRefreshLock()),
          connectionFactoryProvider.overrideWithValue(HttpConnectionFactory(client: HttpClient.new)),
        ],
      );
      addTearDown(container.dispose);

      final fernhill = PhoneSystem(
        id: 'fernhill',
        address: fernhillServer.address,
        name: 'Fernhill IT',
        version: '0.1.5',
        username: 'clara',
        signedIn: true,
      );
      final kanzlei = PhoneSystem(
        id: 'kanzlei',
        address: kanzleiServer.address,
        name: 'Kanzlei',
        version: '0.1.5',
        username: 'clara',
        signedIn: true,
      );

      await container
          .read(phoneSystemsProvider.notifier)
          .addAppSession(
            fernhill,
            testAppSession(systemId: 'fernhill', sessionId: 'app-fernhill', keyId: 'key-fernhill'),
          );
      await container
          .read(phoneSystemsProvider.notifier)
          .addAppSession(kanzlei, testAppSession(systemId: 'kanzlei', sessionId: 'app-kanzlei', keyId: 'key-kanzlei'));
      await prefs.setString('draft.fernhill', 'keep');
      await prefs.setString('draft.kanzlei', 'wipe');
      await PhoneSystemsController.registerSystemKey(prefs, 'fernhill', 'draft.fernhill');
      await PhoneSystemsController.registerSystemKey(prefs, 'kanzlei', 'draft.kanzlei');

      expect(await secrets.read(fernhill.sessionKey), isNotNull);
      expect(await secrets.read(kanzlei.sessionKey), isNotNull);

      await container.read(phoneSystemsProvider.notifier).remove('kanzlei');

      expect(kanzleiServer.removedAppSessions, ['app-kanzlei']);
      expect(fernhillServer.removedAppSessions, isEmpty);
      expect(await keys.hasKey('key-kanzlei'), isFalse);
      expect(await keys.hasKey('key-fernhill'), isTrue);
      expect(await secrets.read(kanzlei.sessionKey), isNull);
      expect(await prefs.getString('draft.kanzlei'), isNull);
      expect(await prefs.getString('system_keys.kanzlei'), isNull);
      expect(await container.read(connectionProvider('kanzlei').future), isNull);

      expect(await secrets.read(fernhill.sessionKey), isNotNull);
      expect(await prefs.getString('draft.fernhill'), 'keep');
      expect((await container.read(phoneSystemsProvider.future)).activeId, 'fernhill');
    },
  );

  test('localeProvider propagates Accept-Language to active and newly opened HTTP connections', () async {
    final server = await _LocalSecurityServer.start();
    addTearDown(server.close);

    final prefs = MemoryPreferencesStore();
    final secrets = MemorySecretStore();
    final keys = MemoryInstallKeyStore();
    await keys.ensureKey('key-fernhill');
    final container = ProviderContainer(
      overrides: [
        appConfigProvider.overrideWithValue(const AppConfig(allowPlainHttp: true)),
        preferencesProvider.overrideWithValue(prefs),
        secretStoreProvider.overrideWithValue(secrets),
        installKeyStoreProvider.overrideWithValue(keys),
        sessionRefreshLockProvider.overrideWithValue(MemorySessionRefreshLock()),
        connectionFactoryProvider.overrideWithValue(HttpConnectionFactory(client: HttpClient.new)),
      ],
    );
    addTearDown(container.dispose);

    await container
        .read(phoneSystemsProvider.notifier)
        .addAppSession(
          PhoneSystem(
            id: 'fernhill',
            address: server.address,
            name: 'Fernhill IT',
            version: '0.1.5',
            username: 'clara',
            signedIn: true,
          ),
          testAppSession(systemId: 'fernhill', sessionId: 'app-fernhill', keyId: 'key-fernhill'),
        );

    final active = await container.read(activeConnectionProvider.future);
    await container.read(localeProvider.future);
    await container.read(localeProvider.notifier).set(const Locale('de'));

    await active!.api.getHealth();
    expect(server.lastAcceptLanguage, 'de');
  });
}
