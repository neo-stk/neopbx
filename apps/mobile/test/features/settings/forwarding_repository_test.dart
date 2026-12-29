import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/core/api/api_caller.dart';
import 'package:neopbx/core/api/cookie_jar.dart';
import 'package:neopbx/core/api/generated/neopbx_api.g.dart' hide Provider;
import 'package:neopbx/core/api/http_api_caller.dart';
import 'package:neopbx/core/api/server_address.dart';
import 'package:neopbx/core/phone_systems/connection.dart';
import 'package:neopbx/features/settings/forwarding_repository.dart';
import 'package:neopbx/features/status/status_repository.dart';

class _LocalForwardingServer {
  _LocalForwardingServer._(this._server);

  final HttpServer _server;
  int meStatusCode = 200;
  String? meErrorCode;
  int forwardingGetStatus = 200;
  int forwardingPatchStatus = 200;
  String? patchErrorCode;
  String? patchErrorMessage;
  final List<Map<String, Object?>> patchBodies = [];
  final List<String?> patchIfMatch = [];
  final List<Map<String, Object?>> createdExceptions = [];
  final List<String> deletedExceptionIds = [];

  Map<String, Object?> forwardingData = {
    'extension_id': '200',
    'mobile_number': '+493023125200',
    'mobile_confirm': true,
    'custom_1_name': 'Lunch',
    'custom_2_name': '',
    'profiles': [for (final p in FakeStatusRepository.defaultProfiles()) p.toJson()],
    'office_hours': {'enabled': false, 'open': 'available', 'closed': 'dnd', 'break': 'away'},
    'has_office_hours': false,
    'updated_at': '2026-12-01T08:00:00.000Z',
  };

  /// Empty for a server of before this list.
  List<Map<String, Object?>> places = [];

  List<Map<String, Object?>> exceptions = [
    {
      'id': '10',
      'extension_id': '200',
      'position': 1,
      'name': 'VIP',
      'caller_pattern': '+493023125100',
      'did': '',
      'hours': {
        'days': [1, 2, 3, 4, 5],
        'from': '08:00',
        'to': '18:00',
        'when': '',
        'skip_holidays': false,
      },
      'destination': {'kind': 'my_mobile', 'id': ''},
      'rebound': false,
      'created_at': '2026-12-01T08:00:00.000Z',
      'updated_at': '2026-12-01T08:00:00.000Z',
    },
  ];

  static Future<_LocalForwardingServer> start() async {
    final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
    final harness = _LocalForwardingServer._(server);
    unawaited(harness._serve());
    return harness;
  }

  ServerAddress get address => ServerAddress.parse('http://127.0.0.1:${_server.port}', allowPlainHttp: true).$1!;

  ServerConnection connection() {
    final cookies = CookieJar({'neopbx.sid': 'x' * 64});
    final http = HttpClient();
    return ServerConnection(
      address: address,
      cookies: cookies,
      caller: HttpApiCaller(address: address, cookies: cookies, client: http),
      openLive: () => WebSocket.connect('ws://127.0.0.1:${_server.port}/ws/console-events'),
    );
  }

  Future<void> _serve() async {
    await for (final req in _server) {
      final path = req.uri.path;
      if (req.method == 'GET' && path == '/api/auth/state') {
        req.response.headers.add(HttpHeaders.setCookieHeader, 'neopbx_csrf=csrf.mac; Path=/; HttpOnly');
        _reply(req, 200, {
          'success': true,
          'data': {'csrf_token': 'csrf', 'signed_in': true},
        });
        continue;
      }
      if (req.method == 'GET' && path == '/api/me/status') {
        if (meStatusCode != 200) {
          _reply(req, meStatusCode, {'success': false, 'code': meErrorCode ?? 'error', 'error': 'Error.'});
          continue;
        }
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
            'names': {'custom_1': 'Lunch', 'custom_2': ''},
            'changed_at': null,
          },
        });
        continue;
      }
      if (req.method == 'GET' && path == '/api/extensions/200/forwarding') {
        if (forwardingGetStatus != 200) {
          _reply(req, forwardingGetStatus, {'success': false, 'code': 'permission_denied', 'error': 'No access.'});
          continue;
        }
        _reply(req, 200, {'success': true, 'data': forwardingData});
        continue;
      }
      if (req.method == 'PATCH' && path == '/api/extensions/200/forwarding') {
        final body = jsonDecode(await utf8.decoder.bind(req).join()) as Map<String, Object?>;
        patchBodies.add(body);
        // Like the server: a change on an older version is refused (#2225)
        final ifMatch = req.headers.value('if-match');
        patchIfMatch.add(ifMatch);
        if (ifMatch != null && ifMatch != '"${forwardingData['updated_at']}"') {
          _reply(req, 412, {
            'success': false,
            'code': 'changed_meanwhile',
            'error': 'This changed after you loaded it.',
          });
          continue;
        }
        if (forwardingPatchStatus != 200) {
          _reply(req, forwardingPatchStatus, {
            'success': false,
            'code': patchErrorCode ?? 'error',
            'error': patchErrorMessage ?? 'Bad value.',
          });
          continue;
        }
        forwardingData = {...forwardingData, ...body, 'updated_at': '2026-12-07T08:00:00.000Z'};
        _reply(req, 200, {'success': true, 'data': forwardingData});
        continue;
      }
      if (req.method == 'GET' && path == '/api/extensions/200/forwarding/exceptions') {
        _reply(req, 200, {
          'success': true,
          'data': {'items': exceptions, 'total': exceptions.length, 'limit': 100, 'offset': 0},
        });
        continue;
      }
      if (req.method == 'POST' && path == '/api/extensions/200/forwarding/exceptions') {
        final body = jsonDecode(await utf8.decoder.bind(req).join()) as Map<String, Object?>;
        createdExceptions.add(body);
        final created = {
          'id': '11',
          'extension_id': '200',
          'position': exceptions.length + 1,
          'name': body['name'] ?? '',
          'caller_pattern': body['caller_pattern'] ?? '',
          'did': body['did'] ?? '',
          'hours': body['hours'] ?? {'days': <int>[], 'from': '', 'to': '', 'when': '', 'skip_holidays': false},
          'destination': body['destination'] ?? {'kind': 'my_mobile', 'id': ''},
          'rebound': body['rebound'] ?? false,
          'created_at': '2026-12-07T08:00:00.000Z',
          'updated_at': '2026-12-07T08:00:00.000Z',
        };
        exceptions.add(created);
        _reply(req, 201, {'success': true, 'data': created});
        continue;
      }
      if (req.method == 'PATCH' && path == '/api/extensions/200/forwarding/exceptions/10') {
        final body = jsonDecode(await utf8.decoder.bind(req).join()) as Map<String, Object?>;
        exceptions[0] = {...exceptions[0], ...body};
        _reply(req, 200, {'success': true, 'data': exceptions[0]});
        continue;
      }
      if (req.method == 'DELETE' && path == '/api/extensions/200/forwarding/exceptions/10') {
        deletedExceptionIds.add('10');
        exceptions.removeWhere((e) => e['id'] == '10');
        _reply(req, 200, {'success': true, 'data': null});
        continue;
      }
      if (req.method == 'GET' && path == '/api/status-settings') {
        _reply(req, 200, {
          'success': true,
          'data': {'custom_1': 'Server lunch', 'custom_2': 'Offsite'},
        });
        continue;
      }
      if (req.method == 'GET' && path == '/api/statuses') {
        _reply(req, 200, {
          'success': true,
          'data': {
            'items': [
              {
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
              {
                'extension_id': '201',
                'number': '201',
                'name': 'Jonas Weber',
                'department_id': '1',
                'status': 'available',
                'message': '',
                'until': null,
                'revert_to': '',
                'on_call': false,
                'names': {'custom_1': '', 'custom_2': ''},
                'changed_at': null,
              },
            ],
            'total': 2,
            'limit': 500,
            'offset': 0,
          },
        });
        continue;
      }
      if (req.method == 'GET' && path == '/api/extensions/200/forwarding/targets' && places.isNotEmpty) {
        // A page at a time, however many are asked for
        final offset = int.parse(req.uri.queryParameters['offset'] ?? '0');
        _reply(req, 200, {
          'success': true,
          'data': {'items': places.skip(offset).take(2).toList(), 'total': places.length, 'limit': 2, 'offset': offset},
        });
        continue;
      }
      if (req.method == 'GET' && path == '/api/voicemail/my-boxes') {
        _reply(req, 200, {
          'success': true,
          'data': {
            'items': [
              {
                'id': 'vm-200',
                'kind': 'personal',
                'department_id': '1',
                'extension_id': '200',
                'number': '200',
                'name': 'Clara Fernhill',
                'enabled': true,
                'take_unanswered': true,
                'pin_set': true,
                'locked_until': null,
                'skip_pin_own_device': true,
                'play_caller_id': true,
                'play_received_at': true,
                'language': 'en',
                'temporary_greeting': false,
                'temporary_until': null,
                'delivery': 'inbox',
                'mail_address': '',
                'operator': {'kind': 'none', 'id': ''},
                'max_messages': 100,
                'dial_out': false,
                'transcripts': 'server',
                'members': <String>[],
                'new_messages': 0,
                'total_messages': 0,
                'size_bytes': 0,
                'greetings': <Object>[],
                'created_at': '2026-12-01T08:00:00.000Z',
                'updated_at': '2026-12-01T08:00:00.000Z',
                'own': true,
              },
              {
                'id': 'vm-disabled',
                'kind': 'shared',
                'department_id': '1',
                'extension_id': null,
                'number': '999',
                'name': 'Disabled box',
                'enabled': false,
                'take_unanswered': false,
                'pin_set': false,
                'locked_until': null,
                'skip_pin_own_device': false,
                'play_caller_id': false,
                'play_received_at': false,
                'language': 'en',
                'temporary_greeting': false,
                'temporary_until': null,
                'delivery': 'inbox',
                'mail_address': '',
                'operator': {'kind': 'none', 'id': ''},
                'max_messages': 100,
                'dial_out': false,
                'transcripts': 'server',
                'members': <String>[],
                'new_messages': 0,
                'total_messages': 0,
                'size_bytes': 0,
                'greetings': <Object>[],
                'created_at': '2026-12-01T08:00:00.000Z',
                'updated_at': '2026-12-01T08:00:00.000Z',
                'own': false,
              },
            ],
            'total': 2,
            'limit': 100,
            'offset': 0,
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

  test('loads own forwarding, exceptions, server names, colleagues (excluding self) and enabled mailboxes', () async {
    final server = await _LocalForwardingServer.start();
    addTearDown(server.close);
    final conn = server.connection();
    final repo = ServerForwardingRepository(getConnection: () async => conn);

    final snapshot = await repo.load();
    expect(snapshot.hasExtension, isTrue);
    expect(snapshot.permissionDenied, isFalse);
    expect(snapshot.forwarding!.mobileNumber, '+493023125200');
    expect(snapshot.exceptions.length, 1);
    expect(snapshot.serverNames.custom2, 'Offsite');
    expect(snapshot.colleagues.map((c) => c.id), ['201']);
    expect(snapshot.voicemailBoxes.map((b) => b.id), ['vm-200']);
    expect(snapshot.places, isEmpty);
  });

  test('loads every place a forward can go to (#2681)', () async {
    final server = await _LocalForwardingServer.start();
    addTearDown(server.close);
    server.places = [
      for (final (kind, id) in const [('queue', '3'), ('ring_group', '4'), ('fax', '5')])
        {'kind': kind, 'id': id, 'number': '60$id', 'name': 'Place $id', 'department_id': ''},
    ];
    final conn = server.connection();
    final snapshot = await ServerForwardingRepository(getConnection: () async => conn).load();
    expect(snapshot.places.map((p) => (p.kind, p.id, p.number)), [
      ('queue', '3', '603'),
      ('ring_group', '4', '604'),
      ('fax', '5', '605'),
    ]);
  });

  test('updates forwarding, creates, edits and deletes exceptions, and surfaces server errors', () async {
    final server = await _LocalForwardingServer.start();
    addTearDown(server.close);
    final conn = server.connection();
    final repo = ServerForwardingRepository(getConnection: () async => conn);

    final saved = await repo.updateForwarding(
      '200',
      const UpdateForwardingBody(mobileNumber: '+493023125299', mobileConfirm: false),
    );
    expect(saved.mobileNumber, '+493023125299');
    expect(server.patchBodies.last['mobile_confirm'], isFalse);

    final created = await repo.createException(
      '200',
      const CreateForwardExceptionBody(
        name: 'Night',
        callerPattern: '*',
        hours: ForwardHoursInput(days: [6, 7], from: '', to: '', when: '', skipHolidays: false),
        destination: ForwardTarget(kind: 'voicemail', id: 'vm-200'),
      ),
    );
    expect(created.id, '11');
    expect(server.createdExceptions.length, 1);

    final edited = await repo.updateException(
      '200',
      '10',
      const UpdateForwardExceptionBody(name: 'VIP updated', position: 1),
    );
    expect(edited.name, 'VIP updated');

    await repo.deleteException('200', '10');
    expect(server.deletedExceptionIds, ['10']);

    server
      ..forwardingPatchStatus = 400
      ..patchErrorCode = 'phone_number_invalid'
      ..patchErrorMessage = 'That mobile number is not valid.';
    await expectLater(
      repo.updateForwarding('200', const UpdateForwardingBody(mobileNumber: 'abc')),
      throwsA(
        isA<ApiException>()
            .having((e) => e.code, 'code', 'phone_number_invalid')
            .having((e) => e.message, 'message', 'That mobile number is not valid.'),
      ),
    );
  });

  test("sends the loaded version, so a save doesn't overwrite another admin's change (#2235)", () async {
    final server = await _LocalForwardingServer.start();
    addTearDown(server.close);
    final conn = server.connection();
    final repo = ServerForwardingRepository(getConnection: () async => conn);
    final loaded = (await repo.load()).forwarding!.updatedAt;

    // Another admin saves the forwarding after the app loaded it
    server.forwardingData = {
      ...server.forwardingData,
      'mobile_number': '+493023125111',
      'updated_at': '2026-12-02T09:00:00.000Z',
    };
    await expectLater(
      repo.updateForwarding('200', const UpdateForwardingBody(mobileNumber: '+493023125299'), version: loaded),
      throwsA(
        isA<ApiException>().having((e) => e.status, 'status', 412).having((e) => e.code, 'code', 'changed_meanwhile'),
      ),
    );
    expect(server.patchIfMatch.last, '"2026-12-01T08:00:00.000Z"');
    expect(server.forwardingData['mobile_number'], '+493023125111');

    final reloaded = (await repo.load()).forwarding!.updatedAt;
    final saved = await repo.updateForwarding(
      '200',
      const UpdateForwardingBody(mobileNumber: '+493023125299'),
      version: reloaded,
    );
    expect(server.patchIfMatch.last, '"2026-12-02T09:00:00.000Z"');
    expect(saved.mobileNumber, '+493023125299');
  });

  test('maps 404 no_extension and 403 permission_denied to snapshot flags', () async {
    final server = await _LocalForwardingServer.start();
    addTearDown(server.close);
    final conn = server.connection();
    final repo = ServerForwardingRepository(getConnection: () async => conn);

    server
      ..meStatusCode = 404
      ..meErrorCode = 'no_extension';
    expect((await repo.load()).hasExtension, isFalse);

    server
      ..meStatusCode = 200
      ..meErrorCode = null
      ..forwardingGetStatus = 403;
    expect((await repo.load()).permissionDenied, isTrue);
  });
}
