import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/core/api/api_caller.dart';
import 'package:neopbx/core/api/cookie_jar.dart';
import 'package:neopbx/core/api/http_api_caller.dart';
import 'package:neopbx/core/api/server_address.dart';
import 'package:neopbx/core/phone_systems/connection.dart';
import 'package:neopbx/design/design.dart';
import 'package:neopbx/features/status/status_repository.dart';

class _LocalStatusServer {
  _LocalStatusServer._(this._server);

  final HttpServer _server;
  final List<WebSocket> sockets = [];
  final List<Map<String, Object?>> putBodies = [];

  int statusReads = 0;
  int statusGetStatus = 200;
  String? statusGetErrorCode;
  int forwardingGetStatus = 200;

  /// Answers forwarding as 1.0.0 does, which knows no office hours there.
  bool olderForwarding = false;
  Map<String, Object?> forwards = {
    'all': {'enabled': false, 'number': '', 'kind': ''},
    'no_answer': {'enabled': false, 'number': '', 'kind': ''},
    'busy': {'enabled': false, 'number': '', 'kind': ''},
  };
  int statusPutStatus = 200;
  String? statusPutErrorCode;
  String? statusPutErrorMessage;

  Map<String, Object?> statusData = {
    'extension_id': '200',
    'number': '200',
    'name': 'Clara Fernhill',
    'department_id': '1',
    'status': 'available',
    'message': '',
    'until': null,
    'revert_to': '',
    'on_call': false,
    'names': {'custom_1': 'Lunch', 'custom_2': 'Home office'},
    'changed_at': '2026-12-07T08:00:00.000Z',
  };

  List<Map<String, Object?>> profiles = [for (final p in FakeStatusRepository.defaultProfiles()) p.toJson()];

  static Future<_LocalStatusServer> start() async {
    final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
    final harness = _LocalStatusServer._(server);
    unawaited(harness._serve());
    return harness;
  }

  ServerAddress get address => ServerAddress.parse('http://127.0.0.1:${_server.port}', allowPlainHttp: true).$1!;

  ServerConnection connection({Duration Function(int attempt)? liveBackoff}) {
    final cookies = CookieJar({'neopbx.sid': 'x' * 64, 'neopbx.csrf': 'csrf-token'});
    final http = HttpClient();
    return ServerConnection(
      address: address,
      cookies: cookies,
      caller: HttpApiCaller(address: address, cookies: cookies, client: http),
      openLive: () => WebSocket.connect('ws://127.0.0.1:${_server.port}/ws/console-events'),
      liveBackoff: liveBackoff,
    );
  }

  void sendLive(Map<String, Object?> message) {
    final frame = jsonEncode(message);
    for (final ws in List<WebSocket>.from(sockets)) {
      if (ws.readyState == WebSocket.open) ws.add(frame);
    }
  }

  Future<void> _serve() async {
    await for (final req in _server) {
      if (req.uri.path == '/ws/console-events') {
        final ws = await WebSocketTransformer.upgrade(req);
        sockets.add(ws);
        ws.listen(null, onDone: () => sockets.remove(ws));
        continue;
      }
      if (req.method == 'GET' && req.uri.path == '/api/auth/state') {
        req.response.headers.add(HttpHeaders.setCookieHeader, 'neopbx_csrf=csrf-token.mac; Path=/; HttpOnly');
        _reply(req, 200, {
          'success': true,
          'data': {'csrf_token': 'csrf-token', 'signed_in': true},
        });
        continue;
      }
      if (req.method == 'GET' && req.uri.path == '/api/me/status') {
        statusReads++;
        if (statusGetStatus != 200) {
          _reply(req, statusGetStatus, {'success': false, 'code': statusGetErrorCode ?? 'error', 'error': 'Failed.'});
          continue;
        }
        _reply(req, 200, {'success': true, 'data': statusData});
        continue;
      }
      if (req.method == 'GET' && req.uri.path == '/api/extensions/200/forwarding') {
        if (forwardingGetStatus != 200) {
          _reply(req, forwardingGetStatus, {'success': false, 'code': 'permission_denied', 'error': 'Denied.'});
          continue;
        }
        _reply(req, 200, {
          'success': true,
          'data': {
            'extension_id': '200',
            'mobile_number': '',
            'mobile_confirm': false,
            'custom_1_name': 'Lunch',
            'custom_2_name': 'Home office',
            'profiles': profiles,
            if (!olderForwarding)
              'office_hours': {'enabled': false, 'open': 'available', 'closed': 'dnd', 'break': 'away'},
            if (!olderForwarding) 'has_office_hours': false,
            if (!olderForwarding) 'forwards': forwards,
            'updated_at': '2026-12-01T08:00:00.000Z',
          },
        });
        continue;
      }
      if (req.method == 'PUT' && req.uri.path == '/api/extensions/200/forwarding/calls/all') {
        putBodies.add(jsonDecode(await utf8.decoder.bind(req).join()) as Map<String, Object?>);
        forwards = {
          ...forwards,
          'all': {'enabled': false, 'number': '+4917139200001', 'kind': 'external_number'},
        };
        _reply(req, 200, {
          'success': true,
          'data': {
            'extension_id': '200',
            'mobile_number': '',
            'mobile_confirm': false,
            'custom_1_name': '',
            'custom_2_name': '',
            'profiles': profiles,
            'office_hours': {'enabled': false, 'open': 'available', 'closed': 'dnd', 'break': 'away'},
            'has_office_hours': false,
            'forwards': forwards,
            'updated_at': '2026-12-01T08:00:00.000Z',
          },
        });
        continue;
      }
      if (req.method == 'PUT' && req.uri.path == '/api/extensions/200/status') {
        final raw = await utf8.decoder.bind(req).join();
        final body = jsonDecode(raw) as Map<String, Object?>;
        putBodies.add(body);
        if (statusPutStatus != 200) {
          _reply(req, statusPutStatus, {
            'success': false,
            'code': statusPutErrorCode ?? 'error',
            'error': statusPutErrorMessage ?? 'Invalid status.',
          });
          continue;
        }
        statusData = {
          ...statusData,
          'status': body['status'],
          'message': body['message'] ?? '',
          'until':
              body['until'] ??
              (body['duration_seconds'] != null
                  ? DateTime.now()
                        .toUtc()
                        .add(Duration(seconds: (body['duration_seconds']! as num).toInt()))
                        .toIso8601String()
                  : null),
          'revert_to': body['revert_to'] ?? '',
        };
        _reply(req, 200, {'success': true, 'data': statusData});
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

  Future<void> close() async {
    for (final ws in List<WebSocket>.from(sockets)) {
      await ws.close();
    }
    await _server.close(force: true);
  }
}

void main() {
  setUp(() {
    HttpOverrides.global = null;
  });

  test('a status the server did not answer at the start is there once the live connection is', () async {
    final server = await _LocalStatusServer.start();
    addTearDown(server.close);
    final conn = server.connection();
    addTearDown(conn.close);
    final repo = ServerStatusRepository(getConnection: () async => conn);
    addTearDown(repo.dispose);
    server.statusGetStatus = 503;
    await expectLater(repo.load(), throwsA(isA<ApiException>()));
    server.statusGetStatus = 200;
    expect((await repo.watch().first.timeout(const Duration(seconds: 5))).hasExtension, isTrue);
  });

  test('loads status, custom names and profiles from the server', () async {
    final server = await _LocalStatusServer.start();
    addTearDown(server.close);
    final conn = server.connection();
    final repo = ServerStatusRepository(getConnection: () async => conn);
    addTearDown(repo.dispose);

    final snapshot = await repo.load();
    expect(snapshot.hasExtension, isTrue);
    expect(snapshot.extensionId, '200');
    expect(snapshot.status, 'available');
    expect(snapshot.names.custom1, 'Lunch');
    expect(snapshot.names.custom2, 'Home office');
    expect(snapshot.choices.map((c) => c.id), ['available', 'away', 'dnd', 'custom_1', 'custom_2']);
    expect(snapshot.choiceOf('custom_1')!.kind, PresenceKind.doNotDisturb);
    expect(snapshot.choiceOf('custom_2')!.kind, PresenceKind.away);
  });

  test('a forward set by dial code shows on the live message and is switched off', () async {
    final server = await _LocalStatusServer.start();
    addTearDown(server.close);
    final conn = server.connection();
    addTearDown(conn.close);
    final repo = ServerStatusRepository(getConnection: () async => conn);
    addTearDown(repo.dispose);
    expect((await repo.load()).forwards, isEmpty);
    final updates = StreamIterator(repo.watch());
    addTearDown(updates.cancel);
    for (var i = 0; i < 40 && server.sockets.isEmpty; i++) {
      await Future<void>.delayed(const Duration(milliseconds: 25));
    }
    server.forwards = {
      ...server.forwards,
      'all': {'enabled': true, 'number': '+4917139200001', 'kind': 'external_number'},
    };
    server.sendLive({
      'type': 'extension.forwarding',
      'at': '2026-12-01T08:00:00.000Z',
      'forwarding': {'extension_id': '200'},
    });
    while (await updates.moveNext().timeout(const Duration(seconds: 5))) {
      if (updates.current.forwards.isNotEmpty) break;
    }
    expect(updates.current.forwards, [(forwardCase: 'all', number: '+4917139200001')]);

    expect((await repo.turnOffForward('all')).forwards, isEmpty);
    expect(server.putBodies.single, {'enabled': false});
  });

  test('sets timed status with duration_seconds, explicit until, and clears status', () async {
    final server = await _LocalStatusServer.start();
    addTearDown(server.close);
    final conn = server.connection();
    final repo = ServerStatusRepository(getConnection: () async => conn);
    addTearDown(repo.dispose);

    await repo.load();
    final timed = await repo.setStatus(
      const StatusUpdateRequest(status: 'dnd', message: 'In a workshop', durationSeconds: 3600, revertTo: 'away'),
    );
    expect(timed.status, 'dnd');
    expect(timed.message, 'In a workshop');
    expect(timed.until, isNotNull);
    expect(timed.revertTo, 'away');
    expect(server.putBodies.last, {
      'status': 'dnd',
      'message': 'In a workshop',
      'duration_seconds': 3600,
      'revert_to': 'away',
    });
    expect(server.putBodies.last.containsKey('until'), isFalse);

    final targetUntil = DateTime.utc(2026, 12, 7, 15, 30);
    await repo.setStatus(StatusUpdateRequest(status: 'away', message: 'Lunch', until: targetUntil));
    expect(server.putBodies.last['until'], '2026-12-07T15:30:00.000Z');
    expect(server.putBodies.last.containsKey('duration_seconds'), isFalse);

    final cleared = await repo.clearStatus();
    expect(cleared.status, 'available');
    expect(cleared.message, isEmpty);
    expect(cleared.until, isNull);
    expect(server.putBodies.last, {'status': 'available', 'message': ''});
  });

  test('handles 404 no_extension and 403 on forwarding profiles', () async {
    final server = await _LocalStatusServer.start();
    addTearDown(server.close);
    final conn = server.connection();
    final repo = ServerStatusRepository(getConnection: () async => conn);
    addTearDown(repo.dispose);

    server
      ..statusGetStatus = 404
      ..statusGetErrorCode = 'no_extension';
    final none = await repo.load();
    expect(none.hasExtension, isFalse);

    server
      ..statusGetStatus = 200
      ..statusGetErrorCode = null
      ..forwardingGetStatus = 403;
    final loaded = await repo.load();
    expect(loaded.hasExtension, isTrue);
    expect(loaded.choices.length, 5);
  });

  test('a forwarding answer of an older server leaves the status readable (#3059)', () async {
    final server = await _LocalStatusServer.start();
    addTearDown(server.close);
    server.olderForwarding = true;
    final conn = server.connection();
    final repo = ServerStatusRepository(getConnection: () async => conn);
    addTearDown(repo.dispose);
    expect((await repo.load()).status, 'available');
  });

  test('reloads live when the server pushes extension.status or resync, and on expiry', () async {
    final server = await _LocalStatusServer.start();
    addTearDown(server.close);
    final conn = server.connection();
    final repo = ServerStatusRepository(getConnection: () async => conn);
    addTearDown(repo.dispose);

    await repo.load();
    final updates = <MyStatusSnapshot>[];
    final sub = repo.watch().listen(updates.add);
    addTearDown(sub.cancel);

    for (var i = 0; i < 40 && server.sockets.isEmpty; i++) {
      await Future<void>.delayed(const Duration(milliseconds: 25));
    }
    expect(server.sockets, isNotEmpty);

    // A colleague's status is none of ours, one's own is
    server.statusData = {...server.statusData, 'status': 'dnd', 'message': 'Changed on desk phone'};
    final reads = server.statusReads;
    server.sendLive({
      'type': 'extension.status',
      'status': {'extension_id': '201', 'extension': '201', 'status': 'away', 'message': '', 'until': null},
    });
    server.sendLive({
      'type': 'extension.status',
      'status': {'extension_id': '200', 'extension': '200', 'status': 'dnd', 'message': '', 'until': null},
    });
    for (var i = 0; i < 40 && updates.isEmpty; i++) {
      await Future<void>.delayed(const Duration(milliseconds: 25));
    }
    expect(updates, isNotEmpty);
    expect(updates.last.status, 'dnd');
    expect(updates.last.message, 'Changed on desk phone');
    expect(server.statusReads, reads + 1);

    server.statusData = {
      ...server.statusData,
      'status': 'away',
      'until': DateTime.now().toUtc().add(const Duration(milliseconds: 120)).toIso8601String(),
      'revert_to': 'available',
    };
    server.sendLive({'type': 'resync'});
    for (var i = 0; i < 40 && updates.last.status != 'away'; i++) {
      await Future<void>.delayed(const Duration(milliseconds: 25));
    }
    expect(updates.last.status, 'away');

    server.statusData = {...server.statusData, 'status': 'available', 'until': null, 'revert_to': ''};
    for (var i = 0; i < 40 && updates.last.status != 'available'; i++) {
      await Future<void>.delayed(const Duration(milliseconds: 40));
    }
    expect(updates.last.status, 'available');

    server.statusData = {...server.statusData, 'status': 'custom_1', 'message': 'Focus block'};
    server.sendLive({
      'type': 'extension_status_changed',
      'data': {'extension_id': '200'},
    });
    for (var i = 0; i < 40 && updates.last.status != 'custom_1'; i++) {
      await Future<void>.delayed(const Duration(milliseconds: 25));
    }
    expect(updates.last.status, 'custom_1');
  });

  test('surfaces server validation errors on setStatus', () async {
    final server = await _LocalStatusServer.start();
    addTearDown(server.close);
    final conn = server.connection();
    final repo = ServerStatusRepository(getConnection: () async => conn);
    addTearDown(repo.dispose);

    await repo.load();
    server
      ..statusPutStatus = 400
      ..statusPutErrorCode = 'status_message_invalid'
      ..statusPutErrorMessage = 'Too long for a status note.';
    await expectLater(
      repo.setStatus(const StatusUpdateRequest(status: 'away', message: 'Long')),
      throwsA(
        isA<ApiException>()
            .having((e) => e.code, 'code', 'status_message_invalid')
            .having((e) => e.message, 'message', 'Too long for a status note.'),
      ),
    );
  });

  test('reloads status after reconnect and notifies signedOut on close 1008', () async {
    final server = await _LocalStatusServer.start();
    addTearDown(server.close);
    final conn = server.connection(liveBackoff: (_) => const Duration(milliseconds: 20));
    addTearDown(conn.close);
    var signedOutCalls = 0;
    final repo = ServerStatusRepository(getConnection: () async => conn, onSignedOut: (_) => signedOutCalls++);
    addTearDown(repo.dispose);

    await repo.load();
    final updates = <MyStatusSnapshot>[];
    final sub = repo.watch().listen(updates.add);
    addTearDown(sub.cancel);

    for (var i = 0; i < 60 && server.sockets.isEmpty; i++) {
      await Future<void>.delayed(const Duration(milliseconds: 20));
    }
    expect(server.sockets, hasLength(1));

    // Change server status while disconnected and drop socket with 1011.
    server.statusData = {...server.statusData, 'status': 'away', 'message': 'After reconnect'};
    await server.sockets.first.close(1011);
    for (var i = 0; i < 100 && updates.isEmpty; i++) {
      await Future<void>.delayed(const Duration(milliseconds: 20));
    }
    expect(updates, isNotEmpty);
    expect(updates.last.status, 'away');
    expect(updates.last.message, 'After reconnect');
    expect(signedOutCalls, 0);

    // Close with 1008 marks signed out.
    await server.sockets.last.close(1008, 'session ended');
    for (var i = 0; i < 60 && signedOutCalls == 0; i++) {
      await Future<void>.delayed(const Duration(milliseconds: 20));
    }
    expect(signedOutCalls, 1);
  });
}
