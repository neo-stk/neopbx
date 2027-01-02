import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/core/api/cookie_jar.dart';
import 'package:neopbx/core/api/server_address.dart';
import 'package:neopbx/core/phone_systems/connection.dart';
import 'package:neopbx/features/recent/recent_models.dart';
import 'package:neopbx/features/recent/recent_repository.dart';

class _FakeRecentServer {
  late HttpServer _server;
  bool noExtension = false;
  bool profileFail = false;
  bool recordingsForbidden = false;
  bool helpLineOnly = false;

  /// Presence is refused, and only then do the filters answer.
  bool presenceForbidden = false;
  final _presenceAnswered = Completer<void>();
  final requests = <({String method, String path, Map<String, String> query})>[];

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
    await r.drain<void>();
    requests.add((method: r.method, path: r.uri.path, query: r.uri.queryParameters));
    final path = r.uri.path;

    if (path == '/api/auth/state') {
      return _json(r, 200, {
        'success': true,
        'data': {'csrf_token': 'csrf-1', 'signed_in': true},
      });
    }

    if (path == '/api/webcaller/me') {
      if (profileFail) {
        return _json(r, 503, {'success': false, 'error': 'Unavailable.', 'code': 'unavailable'});
      }
      return _json(r, 200, {
        'success': true,
        'data': {
          'extension': noExtension
              ? null
              : {
                  'id': 'ext-200',
                  'number': '200',
                  'name': 'Clara Fernhill',
                  'department_id': 'dept-1',
                  'enabled': true,
                },
          'web_device_id': 'dev-web',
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

    if (path == '/api/calls/filters') {
      if (presenceForbidden) await _presenceAnswered.future;
      return _json(r, 200, {
        'success': true,
        'data': {
          'departments': <Object>[],
          'extensions': [
            {'id': 'ext-202', 'name': 'Lea Brandt', 'number': '202'},
          ],
          'trunks': [
            {'id': 'trunk-main', 'name': 'Main line', 'number': ''},
          ],
          'queues': <Object>[],
        },
      });
    }

    if (path == '/api/overview') {
      return _json(r, 200, {
        'success': true,
        'data': {
          'asterisk': 'connected',
          'calls_now': 0,
          'devices_registered': 1,
          'devices_on': 1,
          'devices': [
            {
              'id': 'dev-phone',
              'name': 'Clara Phone',
              'kind': 'sip',
              'enabled': true,
              'extension_id': 'ext-200',
              'extension': '200',
              'extension_name': 'Clara Fernhill',
              'registered': true,
            },
          ],
          'trunks': <Object>[],
        },
      });
    }

    if (path == '/api/me/queues') {
      return _json(r, 200, {
        'success': true,
        'data': {
          'items': [
            {
              'queue_id': 'q-support',
              'number': '600',
              'name': 'Support',
              'skill': 1,
              'logged_in': true,
              'state': 'available',
              'waiting': 0,
            },
          ],
          'total': 1,
          'limit': 200,
          'offset': 0,
        },
      });
    }

    if (path == '/api/presence') {
      if (presenceForbidden) {
        _json(r, 403, {'success': false, 'error': 'Forbidden.', 'code': 'forbidden'});
        return r.response.done.then((_) => _presenceAnswered.complete());
      }
      return _json(r, 200, {
        'success': true,
        'data': {'items': <Object>[], 'total': 0, 'limit': 200, 'offset': 0},
      });
    }

    if (path == '/api/calls') {
      final offset = int.tryParse(r.uri.queryParameters['offset'] ?? '0') ?? 0;
      final limit = int.tryParse(r.uri.queryParameters['limit'] ?? '30') ?? 30;
      final all = helpLineOnly
          ? [
              _callJson(
                id: 'call-help',
                direction: 'outbound',
                fromNumber: '200',
                fromExtensionId: 'ext-200',
                fromDeviceId: 'dev-phone',
                trunkId: 'trunk-main',
                answeredAt: '2026-12-07T10:00:02Z',
                talkMs: 600000,
                helpLine: true,
              ),
            ]
          : [
              _callJson(
                id: 'call-in',
                direction: 'inbound',
                fromNumber: '+493023125417',
                fromName: '',
                toNumber: '200',
                toExtensionId: 'ext-200',
                answeredExtensionId: 'ext-200',
                answeredDeviceId: 'dev-phone',
                trunkId: 'trunk-main',
                did: '+493023125000',
                answeredAt: '2026-12-07T09:15:05Z',
                talkMs: 125000,
                outcome: 'answered',
              ),
              _callJson(
                id: 'call-missed',
                direction: 'inbound',
                fromNumber: '03023125234',
                fromName: 'Praxis Dr. Albrecht',
                toNumber: '200',
                toExtensionId: 'ext-200',
                outcome: 'missed',
              ),
              _callJson(
                id: 'call-out',
                direction: 'internal',
                fromNumber: '201',
                // The extension Clara had then
                fromExtensionId: 'ext-201',
                ownExtensionId: 'ext-201',
                fromDeviceId: 'dev-phone',
                toNumber: '',
                toName: 'Lea Brandt',
                toExtensionId: 'ext-202',
                answeredExtensionId: 'ext-202',
                answeredAt: '2026-12-07T08:00:02Z',
                talkMs: 45000,
                outcome: 'answered',
              ),
            ];
      final slice = all.skip(offset).take(limit).toList();
      return _json(r, 200, {
        'success': true,
        'data': {'items': slice, 'total': all.length, 'limit': limit, 'offset': offset},
      });
    }

    if (path == '/api/calls/call-in') {
      return _json(r, 200, {
        'success': true,
        'data': {
          ..._callJson(
            id: 'call-in',
            direction: 'inbound',
            fromNumber: '+493023125417',
            fromName: '',
            toNumber: '200',
            toExtensionId: 'ext-200',
            answeredExtensionId: 'ext-200',
            answeredDeviceId: 'dev-phone',
            trunkId: 'trunk-main',
            did: '+493023125000',
            answeredAt: '2026-12-07T09:15:05Z',
            talkMs: 125000,
            outcome: 'answered',
          ),
          'legs': [
            {
              'channel_id': 'ch-1',
              'role': 'callee',
              'extension_id': 'ext-200',
              'device_id': 'dev-phone',
              'trunk_id': '',
              'number': '200',
              'started_at': '2026-12-07T09:15:00Z',
              'ringing_at': '2026-12-07T09:15:01Z',
              'answered_at': '2026-12-07T09:15:05Z',
              'ended_at': '2026-12-07T09:17:10Z',
              'result': 'answered',
              'cause': 16,
              'quality': {
                'device_id': 'dev-phone',
                'reported_at': '2026-12-07T09:17:10.000Z',
                'duration_ms': 125000,
                'samples': 62,
                'level': 'fair',
                'mos': 3.7,
                'reason': 'jitter',
                'codec': 'opus',
                'average': {'packets_lost_percent': 1.2, 'jitter_ms': 24.5, 'rtt_ms': 68.0},
                'worst': {
                  'offset_ms': 30000,
                  'duration_ms': 10000,
                  'mos': 3.2,
                  'reason': 'jitter',
                  'packets_lost_percent': 2.0,
                  'jitter_ms': 38.0,
                  'rtt_ms': 85.0,
                },
                'levels_percent': {'good': 60.0, 'fair': 30.0, 'poor': 10.0},
                'recoveries': 0,
                'relayed': false,
              },
            },
          ],
          'segments': [
            {
              'kind': 'queue',
              'extension_id': '',
              'device_id': '',
              'trunk_id': '',
              'target_kind': 'queue',
              'target_id': 'q-support',
              'started_at': '2026-12-07T09:15:00Z',
              'ended_at': '2026-12-07T09:15:05Z',
              'duration_ms': 5000,
              'result': 'answered',
              'detail': 'Support',
              'recording_id': 'rec-1',
            },
          ],
        },
      });
    }

    if (path == '/api/phonebook/lookup') {
      return _json(r, 200, {
        'success': true,
        'data': {
          'number': '+493023125417',
          'source': 'company',
          'name': 'Nordlicht Bäckerei',
          'company': 'Nordlicht Bäckerei',
          'kind': 'work',
          'entry_id': 'pb-1',
          'extension_id': null,
        },
      });
    }

    if (path == '/api/recordings') {
      if (recordingsForbidden) {
        return _json(r, 403, {'success': false, 'error': 'Forbidden.', 'code': 'forbidden'});
      }
      return _json(r, 200, {
        'success': true,
        'data': {
          'items': [
            {
              'id': 'rec-1',
              'call_id': 'call-in',
              'department_id': 'dept-1',
              'direction': 'inbound',
              'emergency': false,
              'from': {'number': '+493023125417', 'name': 'Nordlicht Bäckerei', 'extension_id': ''},
              'to': {'number': '200', 'name': 'Clara Fernhill', 'extension_id': 'ext-200'},
              'trunk_id': 'trunk-main',
              'reason': 'rule',
              'rule_id': 'rule-1',
              'started_by_extension_id': '',
              'started_at': '2026-12-07T09:15:05Z',
              'ended_at': '2026-12-07T09:17:10Z',
              'duration_ms': 125000,
              'paused_ms': 0,
              'pauses': <Object>[],
              'state': 'ready',
              'error': '',
              'channels': 2,
              'stereo': true,
              'encrypted': false,
              'size_bytes': 4096,
              'sha256': 'abc',
              'location': 'local',
              'archived_at': null,
              'keep_until': null,
              'missing_sides': [
                {'side': 'to', 'from_ms': 0, 'to_ms': 5000},
              ],
              'delete_failed_at': null,
              'conference_room_id': '',
              'transcript_state': 'done',
              'extension_ids': ['ext-200'],
            },
          ],
          'total': 1,
          'limit': 20,
          'offset': 0,
        },
      });
    }

    if (path == '/api/recordings/rec-1/audio') {
      r.response.statusCode = 200;
      r.response.headers.set(HttpHeaders.contentTypeHeader, 'audio/wav');
      r.response.add([82, 73, 70, 70, 1, 2, 3, 4]);
      return r.response.close();
    }

    if (path == '/api/speech/recordings/rec-1') {
      return _json(r, 200, {
        'success': true,
        'data': {
          'source': 'recording',
          'source_id': 'rec-1',
          'transcript_state': 'done',
          'text': 'Hello from Nordlicht.',
          'language': 'en',
          'segments': [
            {'channel': 0, 'start_ms': 500, 'end_ms': 3200, 'text': 'Hello from Nordlicht.', 'words': <Object>[]},
          ],
          'speakers': [
            {'channel': 0, 'name': 'Nordlicht Bäckerei', 'number': '+493023125417'},
          ],
          'engine': 'whisper',
          'model': 'small',
          'error': '',
          'transcribed_at': '2026-12-07T09:18:00Z',
          'processing_ms': 800,
          'audio_ms': 125000,
          'summary': 'Short greeting.',
          'summary_state': 'done',
          'summary_engine': 'llm',
          'summary_model': 'local',
          'summary_error': '',
          'summarized_at': '2026-12-07T09:18:05Z',
          'department_id': 'dept-1',
          'summary_available': true,
          'sentiment_score': null,
          'sentiment_state': 'none',
          'sentiment_error': '',
        },
      });
    }

    if (path == '/api/speech/recordings/rec-1/transcribe') {
      return _json(r, 200, {
        'success': true,
        'data': {
          'source': 'recording',
          'source_id': 'rec-1',
          'transcript_state': 'pending',
          'text': '',
          'language': '',
          'segments': <Object>[],
          'speakers': <Object>[],
          'engine': '',
          'model': '',
          'error': '',
          'transcribed_at': null,
          'processing_ms': 0,
          'audio_ms': 125000,
          'summary': '',
          'summary_state': 'none',
          'summary_engine': '',
          'summary_model': '',
          'summary_error': '',
          'summarized_at': null,
          'department_id': 'dept-1',
          'summary_available': false,
          'sentiment_score': null,
          'sentiment_state': 'none',
          'sentiment_error': '',
        },
      });
    }

    _json(r, 404, {'success': false, 'error': 'Not found.', 'code': 'not_found'});
  }

  static Map<String, Object?> _callJson({
    required String id,
    required String direction,
    String fromNumber = '',
    String fromName = '',
    String fromExtensionId = '',
    String fromDeviceId = '',
    String toNumber = '',
    String toName = '',
    String toExtensionId = '',
    String answeredExtensionId = '',
    String answeredDeviceId = '',
    String trunkId = '',
    String did = '',
    String? answeredAt,
    int talkMs = 0,
    String outcome = 'answered',
    bool helpLine = false,
    String? ownExtensionId,
  }) => {
    'id': id,
    'own_extension_id': ?ownExtensionId,
    'department_id': 'dept-1',
    'direction': direction,
    'from_number': fromNumber,
    'from_name': fromName,
    'from_extension_id': fromExtensionId,
    'from_device_id': fromDeviceId,
    'to_number': toNumber,
    'to_name': toName,
    'to_extension_id': toExtensionId,
    'answered_extension_id': answeredExtensionId,
    'answered_device_id': answeredDeviceId,
    'trunk_id': trunkId,
    'did': did,
    'outbound_rule_id': '',
    'inbound_rule_id': '',
    'caller_id_received': fromNumber,
    'caller_id_presented': fromNumber,
    'anonymous': false,
    'emergency': false,
    'help_line': helpLine,
    'missed_as_fax': false,
    'started_at': '2026-12-07T09:15:00Z',
    'answered_at': answeredAt,
    'ended_at': '2026-12-07T09:17:10Z',
    'ring_ms': 5000,
    'talk_ms': talkMs,
    'outcome': outcome,
    'ended_by': 'caller',
    'cause': 16,
  };
}

void main() {
  setUp(() => HttpOverrides.global = null);

  test('a call to a help line shows as one, with no number and no call back', () async {
    final server = _FakeRecentServer()..helpLineOnly = true;
    final conn = await server.start();
    addTearDown(server.close);

    final page = await ServerRecentRepository(connection: conn).listCalls(limit: 10, offset: 0);
    final call = page.items.single;
    expect(call.helpLine, isTrue);
    expect(call.kind, RecentCallKind.outgoing);
    expect(call.name, isEmpty);
    expect(call.number, isEmpty);
    expect(call.canCallBack, isFalse);
    expect(call.talkDuration, const Duration(minutes: 10));
  });

  test('paginates own calls, classifies kinds and resolves detail, quality, recording and transcript', () async {
    final server = _FakeRecentServer();
    final conn = await server.start();
    addTearDown(server.close);

    final repo = ServerRecentRepository(connection: conn);
    final page1 = await repo.listCalls(limit: 2, offset: 0);
    expect(page1.total, 3);
    expect(page1.hasMore, isTrue);
    expect(page1.items.map((c) => c.kind), [RecentCallKind.incoming, RecentCallKind.missed]);
    // Verify extension_id was passed so users with call.view still see only their own calls.
    final callReq = server.requests.lastWhere((r) => r.path == '/api/calls');
    expect(callReq.query['extension_id'], 'ext-200');
    expect(callReq.query['own'], 'true');

    final page2 = await repo.listCalls(limit: 2, offset: 2);
    expect(page2.hasMore, isFalse);
    expect(page2.items.single.kind, RecentCallKind.outgoing);
    // Internal extension number resolved from /api/calls/filters when to_number is empty.
    expect(page2.items.single.number, '202');

    // Detail resolves phonebook name, trunk, queue, device, quality, recording and transcript.
    final detail = await repo.getCallDetail('call-in');
    expect(detail.call.name, 'Nordlicht Bäckerei');
    expect(detail.call.lineName, 'Main line');
    expect(detail.call.queueName, 'Support');
    expect(detail.call.deviceName, 'Clara Phone');
    expect(detail.quality?.level, 'fair');
    expect(detail.quality?.mos, 3.7);
    expect(detail.quality?.reason, 'jitter');
    expect(detail.quality?.rttMs, 68.0);
    expect(detail.recordings, hasLength(1));
    expect(detail.recordings.single.transcript?.summary, 'Short greeting.');
    expect(detail.recordings.single.transcript?.turns.single.speakerName, 'Nordlicht Bäckerei');

    // Audio download hits /api/recordings/{id}/audio.
    final audio = await repo.fetchRecordingAudio('rec-1');
    expect(audio.mimeType, 'audio/wav');
    expect(audio.bytes, hasLength(8));

    // On-demand transcription hits POST /api/speech/recordings/{id}/transcribe.
    final pending = await repo.requestTranscription('rec-1');
    expect(pending.state, 'pending');
  });

  test('names lines and extensions also when presence is refused before the filters answer', () async {
    final server = _FakeRecentServer()..presenceForbidden = true;
    final conn = await server.start();
    addTearDown(server.close);
    final repo = ServerRecentRepository(connection: conn);
    expect((await repo.listCalls(limit: 2)).items.map((c) => c.lineName), contains('Main line'));
    expect((await repo.listCalls(limit: 2, offset: 2)).items.single.number, '202');
  });

  test('marks recordingsForbidden on 403 when call has a recording segment', () async {
    final server = _FakeRecentServer()..recordingsForbidden = true;
    final conn = await server.start();
    addTearDown(server.close);

    final repo = ServerRecentRepository(connection: conn);
    final detail = await repo.getCallDetail('call-in');
    expect(detail.recordings, isEmpty);
    expect(detail.recordingsForbidden, isTrue);
  });

  test(
    'reports noExtension when /api/webcaller/me returns no extension and retries after transient profile error',
    () async {
      final server = _FakeRecentServer()
        ..noExtension = true
        ..profileFail = true;
      final conn = await server.start();
      addTearDown(server.close);

      // Even if a stored extension number exists, listCalls must not query /api/calls without extension_id.
      final repo = ServerRecentRepository(connection: conn, ownExtensionNumber: '200');
      await expectLater(repo.listCalls(), throwsA(isA<Object>()));

      server.profileFail = false;
      final page = await repo.listCalls();
      expect(page.noExtension, isTrue);
      expect(page.items, isEmpty);
      expect(server.requests.where((r) => r.path == '/api/calls'), isEmpty);

      server.noExtension = false;
      conn.reads.changed();
      final recovered = ServerRecentRepository(connection: conn);
      expect((await recovered.listCalls()).items, isNotEmpty);
    },
  );
}
