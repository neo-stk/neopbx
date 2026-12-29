import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/core/api/api_caller.dart';
import 'package:neopbx/core/api/cookie_jar.dart';
import 'package:neopbx/core/api/server_address.dart';
import 'package:neopbx/core/phone_systems/connection.dart';
import 'package:neopbx/core/storage/stores.dart';
import 'package:neopbx/features/team/team_models.dart';
import 'package:neopbx/features/team/team_repository.dart';

class _FakeTeamServer {
  late HttpServer _server;
  bool departmentsForbidden = false;
  bool hasWebDevice = true;
  bool queueNoExtension = false;
  bool queuesFail = false;
  int maxKeys = 12;
  List<Map<String, Object?>> deviceKeys = [
    {
      'position': 1,
      'kind': 'speed_dial',
      'label': 'Reception',
      'extension_id': null,
      'number': '100',
      'name': '',
      'value': '100',
      'line': 1,
    },
    {
      'position': 2,
      'kind': 'blf',
      'label': 'Jonas Weber',
      'extension_id': 'ext-201',
      'number': '201',
      'name': 'Jonas Weber',
      'value': '',
      'line': 1,
    },
  ];
  bool supportLoggedIn = true;
  bool onBreak = false;

  Future<ServerConnection> start() async {
    _server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
    _server.listen(_handle);
    final address = ServerAddress.parse('http://127.0.0.1:${_server.port}', allowPlainHttp: true).$1!;
    return HttpConnectionFactory().connect(address, CookieJar({'neopbx.sid': 's' * 64}));
  }

  Future<void> close() => _server.close(force: true);

  void _json(HttpRequest r, int status, Object body) {
    r.response.statusCode = status;
    r.response.headers.contentType = ContentType.json;
    r.response.write(jsonEncode(body));
    unawaited(r.response.close());
  }

  Future<void> _handle(HttpRequest r) async {
    final rawBody = await utf8.decoder.bind(r).join();
    final path = r.uri.path;

    if (path == '/api/auth/state') {
      return _json(r, 200, {
        'success': true,
        'data': {'csrf_token': 'csrf-1', 'signed_in': true},
      });
    }

    if (path == '/api/presence') {
      return _json(r, 200, {
        'success': true,
        'data': {
          'items': [
            {
              'extension_id': 'ext-201',
              'number': '201',
              'name': 'Jonas Weber',
              'department_id': 'dept-support',
              'department_name': '',
              'numbers': <Object?>[],
              'status': 'available',
              'status_message': '',
              'line': 'idle',
              'ringing': false,
              'devices_online': 1,
              'changed_at': '2026-12-07T08:00:00Z',
            },
            {
              'extension_id': 'ext-300',
              'number': '300',
              'name': 'Mira Novak',
              'department_id': 'dept-sales',
              'department_name': '',
              'numbers': <Object?>[],
              'status': 'custom_1',
              'status_message': 'Back at 13:00',
              'line': 'idle',
              'ringing': false,
              'devices_online': 1,
              'changed_at': '2026-12-07T08:00:00Z',
            },
          ],
          'total': 2,
          'limit': 200,
          'offset': 0,
        },
      });
    }

    if (path == '/api/status-settings') {
      return _json(r, 200, {
        'success': true,
        'data': {'custom_1': 'Lunch', 'custom_2': 'Travel'},
      });
    }

    if (path == '/api/departments') {
      if (departmentsForbidden) {
        return _json(r, 403, {'success': false, 'error': 'Forbidden.', 'code': 'forbidden'});
      }
      return _json(r, 200, {
        'success': true,
        'data': {
          'items': [
            _deptJson('dept-support', 'Support'),
            _deptJson('dept-sales', 'Sales'),
            // Department with no visible colleagues must not appear in Team.
            _deptJson('dept-hidden', 'Secret Board'),
          ],
          'total': 3,
          'limit': 200,
          'offset': 0,
        },
      });
    }

    if (path == '/api/chat/people') {
      return _json(r, 200, {
        'success': true,
        'data': {
          'items': [
            {
              'id': 'u1',
              'username': 'jonas',
              'name': 'Jonas Weber',
              'online': true,
              'extension': '201',
              'departments': 'Support',
            },
            {
              'id': 'u2',
              'username': 'mira',
              'name': 'Mira Novak',
              'online': true,
              'extension': '300',
              'departments': 'Sales',
            },
          ],
          'total': 2,
          'limit': 200,
          'offset': 0,
        },
      });
    }

    if (path == '/api/webcaller/me') {
      return _json(r, 200, {
        'success': true,
        'data': {
          'extension': {
            'id': 'ext-200',
            'number': '200',
            'name': 'Clara Fernhill',
            'department_id': 'dept-support',
            'enabled': true,
          },
          'web_device_id': hasWebDevice ? 'dev-web' : null,
          'features': {
            'status': true,
            'record': true,
            'merge': true,
            'transfer': true,
            'move': true,
            'voicemail': true,
            'reply': true,
            'pickup_code': '*8',
          },
          'push': {'enabled': false, 'public_key': '', 'show_caller': false},
        },
      });
    }

    if (path == '/api/devices/dev-web/keys' && r.method == 'GET') {
      return _json(r, 200, {
        'success': true,
        'data': {
          'device_id': 'dev-web',
          'device_name': 'Web caller',
          'device_kind': 'webrtc',
          'extension_id': 'ext-200',
          'extension_number': '200',
          'extension_name': 'Clara Fernhill',
          'can_edit': true,
          'max_keys': maxKeys,
          'keys': deviceKeys,
        },
      });
    }

    if (path == '/api/devices/dev-web/keys' && r.method == 'PUT') {
      final body = jsonDecode(rawBody) as Map<String, Object?>;
      final incoming = (body['keys']! as List).cast<Map<String, Object?>>();
      deviceKeys = [
        for (var i = 0; i < incoming.length; i++)
          {
            'position': i + 1,
            'kind': incoming[i]['kind'] ?? '',
            'label': incoming[i]['label'] ?? '',
            'extension_id': incoming[i]['extension_id'],
            'number': '',
            'name': incoming[i]['label'] ?? '',
            'value': incoming[i]['value'] ?? '',
            'line': incoming[i]['line'] ?? 1,
          },
      ];
      return _json(r, 200, {
        'success': true,
        'data': {
          'device_id': 'dev-web',
          'device_name': 'Web caller',
          'device_kind': 'webrtc',
          'extension_id': 'ext-200',
          'extension_number': '200',
          'extension_name': 'Clara Fernhill',
          'can_edit': true,
          'max_keys': maxKeys,
          'keys': deviceKeys,
        },
      });
    }

    if (path == '/api/phonebook') {
      return _json(r, 200, {
        'success': true,
        'data': {
          'items': r.uri.queryParameters['scope'] == 'company'
              ? [
                  {
                    'id': 'pb-jonas',
                    'scope': 'company',
                    'first_name': 'Jonas',
                    'last_name': 'Weber',
                    'company': 'Fernhill IT',
                    'email': '',
                    'numbers': [
                      {'kind': 'mobile', 'number': '+49 30 23125 201'},
                      {'kind': 'fax', 'number': '+49 30 23125 209'},
                    ],
                    'display_name': '',
                    'can_edit': false,
                    'created_at': '2026-12-01T00:00:00Z',
                    'updated_at': '2026-12-01T00:00:00Z',
                  },
                ]
              : <Object>[],
          'total': r.uri.queryParameters['scope'] == 'company' ? 1 : 0,
          'limit': 200,
          'offset': 0,
        },
      });
    }

    if (path == '/api/me/queues') {
      if (queuesFail) return _json(r, 500, {'success': false, 'error': 'Failed.', 'code': 'internal'});
      if (queueNoExtension) {
        return _json(r, 409, {'success': false, 'error': 'No extension.', 'code': 'queue_no_extension'});
      }
      return _json(r, 200, {
        'success': true,
        'data': {
          'items': [
            {
              'queue_id': 'q-support',
              'number': '600',
              'name': 'Support',
              'skill': 1,
              'logged_in': supportLoggedIn,
              'state': !supportLoggedIn ? 'logged_out' : (onBreak ? 'on_break' : 'available'),
              'waiting': 3,
            },
          ],
          'total': 1,
          'limit': 100,
          'offset': 0,
        },
      });
    }

    if (path == '/api/me/queues/q-support' && r.method == 'PATCH') {
      final body = jsonDecode(rawBody) as Map<String, Object?>;
      supportLoggedIn = body['logged_in']! as bool;
      return _json(r, 200, {
        'success': true,
        'data': {
          'queue_id': 'q-support',
          'number': '600',
          'name': 'Support',
          'skill': 1,
          'logged_in': supportLoggedIn,
          'state': supportLoggedIn ? 'available' : 'logged_out',
          'waiting': 3,
        },
      });
    }

    if (path == '/api/me/agent' && r.method == 'GET') {
      if (queueNoExtension) {
        return _json(r, 409, {'success': false, 'error': 'No extension.', 'code': 'queue_no_extension'});
      }
      return _json(r, 200, {
        'success': true,
        'data': {
          'extension_id': 'ext-200',
          'queues': 1,
          'logged_in_queues': supportLoggedIn ? 1 : 0,
          'on_break': onBreak,
          'break_started_at': onBreak ? '2026-12-07T09:30:00Z' : null,
        },
      });
    }

    if (path == '/api/me/agent' && r.method == 'PATCH') {
      final body = jsonDecode(rawBody) as Map<String, Object?>;
      if (body.containsKey('on_break')) onBreak = body['on_break']! as bool;
      if (body.containsKey('logged_in')) supportLoggedIn = body['logged_in']! as bool;
      return _json(r, 200, {
        'success': true,
        'data': {
          'extension_id': 'ext-200',
          'queues': 1,
          'logged_in_queues': supportLoggedIn ? 1 : 0,
          'on_break': onBreak,
          'break_started_at': onBreak ? '2026-12-07T09:30:00Z' : null,
        },
      });
    }

    _json(r, 404, {'success': false, 'error': 'Not found.', 'code': 'not_found'});
  }

  static Map<String, Object?> _deptJson(String id, String name) => {
    'id': id,
    'name': name,
    'is_default': false,
    'language': 'en',
    'time_zone': 'Europe/Berlin',
    'published': true,
    'number_range_start': '',
    'number_range_end': '',
    'members': 1,
    'created_at': '2026-12-01T00:00:00Z',
    'updated_at': '2026-12-01T00:00:00Z',
  };
}

void main() {
  setUp(() => HttpOverrides.global = null);

  test('loads visible colleagues and departments, preserves non-BLF server favourites and updates queues', () async {
    final server = _FakeTeamServer();
    final conn = await server.start();
    addTearDown(server.close);

    final repo = ServerTeamRepository(connection: conn, preferences: MemoryPreferencesStore(), systemId: 'fernhill');
    final snap = await repo.load();

    // Only departments with visible colleagues are included ("Secret Board" is filtered out).
    expect(snap.departments.map((d) => d.name), ['Sales', 'Support']);
    expect(snap.statusNames.custom1, 'Lunch');
    expect(snap.favouritesStorage, FavouritesStorage.server);
    expect(snap.favouriteIds, {'ext-201'});

    // Colleague extra mobile number merged from phonebook.
    final jonas = snap.colleagues.firstWhere((c) => c.extensionId == 'ext-201');
    expect(jonas.extraNumbers.single.number, '+493023125201');

    // Adding Mira as a favourite writes PUT /api/devices/dev-web/keys and keeps the speed_dial keys,
    // also one added in the console since the load.
    server.deviceKeys = [
      ...server.deviceKeys,
      {...server.deviceKeys.first, 'position': 3, 'label': 'Door', 'number': '102', 'value': '102'},
    ];
    final mira = snap.colleagues.firstWhere((c) => c.extensionId == 'ext-300');
    final nextFavs = await repo.setFavourite(mira, favourite: true);
    expect(nextFavs, {'ext-201', 'ext-300'});
    expect(server.deviceKeys.where((k) => k['kind'] == 'speed_dial'), hasLength(2));

    // Queue login and agent break mutate server state and return refreshed queues.
    expect(snap.queues.queues.single.waiting, 3);
    final afterLogout = await repo.setQueueLogin('q-support', loggedIn: false);
    expect(afterLogout.queues.single.loggedIn, isFalse);
    final afterBreak = await repo.setAgentState(onBreak: true, loggedIn: true);
    expect(afterBreak.onBreak, isTrue);
    expect(afterBreak.queues.single.state, 'on_break');
  });

  test("the queues stay, with the change made, when they can't be read again", () async {
    final server = _FakeTeamServer();
    final conn = await server.start();
    addTearDown(server.close);
    final repo = ServerTeamRepository(connection: conn, preferences: MemoryPreferencesStore(), systemId: 'fernhill');
    await repo.load();
    server.queuesFail = true;
    await expectLater(repo.loadQueues(), throwsA(isA<ApiException>()));
    final afterLogout = await repo.setQueueLogin('q-support', loggedIn: false);
    expect(afterLogout.queues.single.loggedIn, isFalse);
    expect((await repo.load()).queues.queues.single.loggedIn, isFalse);
  });

  test(
    'falls back to /api/chat/people when /api/departments returns 403 and to device favourites without web device',
    () async {
      final server = _FakeTeamServer()
        ..departmentsForbidden = true
        ..hasWebDevice = false
        ..queueNoExtension = true;
      final conn = await server.start();
      addTearDown(server.close);

      final prefs = MemoryPreferencesStore();
      final repo = ServerTeamRepository(connection: conn, preferences: prefs, systemId: 'fernhill');
      final snap = await repo.load();

      expect(snap.departments.map((d) => d.name), ['Sales', 'Support']);
      expect(snap.favouritesStorage, FavouritesStorage.device);
      expect(snap.queues.isEmpty, isTrue);

      final jonas = snap.colleagues.firstWhere((c) => c.extensionId == 'ext-201');
      final saved = await repo.setFavourite(jonas, favourite: true);
      expect(saved, {'ext-201'});

      // A fresh repository instance reads the stored device favourite back.
      final reloaded = await ServerTeamRepository(connection: conn, preferences: prefs, systemId: 'fernhill').load();
      expect(reloaded.favouriteIds, {'ext-201'});
      // Another phone system has its own isolated favourites key.
      final otherSystem = await ServerTeamRepository(connection: conn, preferences: prefs, systemId: 'other').load();
      expect(otherSystem.favouriteIds, isEmpty);
    },
  );

  test('refuses adding a server favourite when max_keys is already reached', () async {
    final server = _FakeTeamServer()..maxKeys = 2;
    final conn = await server.start();
    addTearDown(server.close);

    final repo = ServerTeamRepository(connection: conn, preferences: MemoryPreferencesStore(), systemId: 'fernhill');
    final snap = await repo.load();
    final mira = snap.colleagues.firstWhere((c) => c.extensionId == 'ext-300');
    await expectLater(repo.setFavourite(mira, favourite: true), throwsA(isA<ApiException>()));
  });
}
