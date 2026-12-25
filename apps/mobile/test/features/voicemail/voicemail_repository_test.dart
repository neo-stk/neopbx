import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:typed_data';

import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/core/api/api_caller.dart';
import 'package:neopbx/core/api/cookie_jar.dart';
import 'package:neopbx/core/api/server_address.dart';
import 'package:neopbx/core/phone_systems/connection.dart';
import 'package:neopbx/features/voicemail/voicemail_models.dart';
import 'package:neopbx/features/voicemail/voicemail_repository.dart';
import 'package:neopbx/features/voicemail/wav_encoder.dart';

/// Fake NeoPBX HTTP + WebSocket server exercising every route the voicemail
/// repository calls, enforcing session cookies and CSRF tokens on writes.
class _FakeVoicemailServer {
  late HttpServer server;
  late ServerAddress address;
  final requests = <String>[];
  final sockets = <WebSocket>[];

  String csrf = 'vm-csrf-token';
  bool allowAllBoxes = true;
  bool speechNotFound = false;
  Uint8List? uploadedGreetingBytes;
  String? uploadedGreetingContentType;
  bool? uploadedGreetingRecorded;
  Map<String, Object?>? lastPatchBoxBody;
  String? lastSavedPin;
  String? lastForwardBoxId;

  /// GET /api/chat/people also lists a colleague of the same name, or leaves the caller out.
  bool otherJonas = false;
  bool jonasHidden = false;

  /// The one search that list has an answer for; null answers every search.
  String? peopleFoundBy;
  String? lastChatAccountId;
  bool unlocked = false;

  final Uint8List sampleWav = encodePcm16Wav(Uint8List(16000));

  Future<void> start() async {
    server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
    address = ServerAddress.parse('http://127.0.0.1:${server.port}', allowPlainHttp: true).$1!;
    server.listen(_handle);
  }

  Future<void> close() async {
    for (final s in sockets) {
      await s.close();
    }
    await server.close(force: true);
  }

  void _json(HttpRequest r, int status, Object body, {List<String> cookies = const []}) {
    r.response.statusCode = status;
    r.response.headers.contentType = ContentType.json;
    for (final c in cookies) {
      r.response.headers.add(HttpHeaders.setCookieHeader, c);
    }
    r.response.write(jsonEncode(body));
    unawaited(r.response.close());
  }

  bool _requireWriteAuth(HttpRequest r) {
    final cookie = r.headers.value(HttpHeaders.cookieHeader) ?? '';
    if (!cookie.contains('neopbx.sid=')) {
      _json(r, 401, {'success': false, 'error': 'Session missing.', 'code': 'session_idle'});
      return false;
    }
    if (r.headers.value('X-CSRF-Token') != csrf || r.headers.value('Origin') != address.origin) {
      _json(r, 403, {'success': false, 'error': 'The security token is missing.', 'code': 'csrf_invalid'});
      return false;
    }
    return true;
  }

  Future<Uint8List> _readBytes(HttpRequest r) async {
    final builder = BytesBuilder(copy: false);
    await for (final chunk in r) {
      builder.add(chunk);
    }
    return builder.takeBytes();
  }

  Map<String, Object?> _boxJson({
    required String id,
    required String kind,
    required String number,
    required String name,
    bool? own,
    int newMessages = 1,
    int totalMessages = 2,
    bool pinSet = true,
    bool temporaryGreeting = false,
    String delivery = 'notify',
    String mailAddress = '',
    String? lockedUntil,
    List<String> greetings = const ['unavailable'],
  }) => {
    'id': id,
    'kind': kind,
    'department_id': '1',
    if (kind == 'extension') 'extension_id': '1',
    'number': number,
    'name': name,
    'own': ?own,
    'enabled': true,
    'take_unanswered': true,
    'pin_set': pinSet,
    'locked_until': ?lockedUntil,
    'skip_pin_own_device': true,
    'play_caller_id': true,
    'play_received_at': true,
    'language': 'en',
    'temporary_greeting': temporaryGreeting,
    'delivery': delivery,
    'mail_address': mailAddress,
    'operator': {'kind': '', 'id': ''},
    'max_messages': 50,
    'dial_out': false,
    'transcripts': 'server',
    'members': <String>[],
    'new_messages': newMessages,
    'total_messages': totalMessages,
    'size_bytes': 120000,
    'greetings': greetings,
    'created_at': '2026-12-01T08:00:00Z',
    'updated_at': '2026-12-07T08:00:00Z',
  };

  Map<String, Object?> _messageJson({required String id, required bool heard}) => {
    'id': id,
    'box_id': 'box-200',
    'call_id': 'call-1',
    'caller_number': '201',
    'caller_name': 'Jonas Weber',
    'caller_extension_id': '2',
    'received_at': '2026-12-07T08:19:00Z',
    'duration_ms': 24000,
    'size_bytes': 16044,
    'heard': heard,
    if (heard) 'heard_at': '2026-12-07T08:30:00Z',
    'transcript': 'Hi Clara, please call back.',
    'transcript_status': 'done',
  };

  Future<void> _handle(HttpRequest r) async {
    requests.add('${r.method} ${r.uri.path}${r.uri.hasQuery ? '?${r.uri.query}' : ''}');

    if (r.uri.path == '/ws/console-events') {
      final ws = await WebSocketTransformer.upgrade(r);
      sockets.add(ws);
      return;
    }

    final bodyBytes = await _readBytes(r);
    final path = r.uri.path;

    if (r.method == 'GET' && path == '/api/auth/state') {
      return _json(
        r,
        200,
        {
          'success': true,
          'data': {'csrf_token': csrf, 'signed_in': true},
        },
        cookies: ['neopbx_csrf=$csrf.sig; Path=/; HttpOnly'],
      );
    }

    if (r.method == 'GET' && path == '/api/console/bootstrap') {
      return _json(r, 200, {
        'success': true,
        'data': {
          'user': {
            'id': '1',
            'username': 'clara',
            'display_name': 'Clara Fernhill',
            'role': 'user',
            'role_label': 'User',
            'time_zone': 'Europe/Berlin',
            'formats': 'en-GB',
            'clock': '24h',
            'theme': '',
          },
          'permissions': ['voicemail.view'],
          'grants': {'everywhere': <Object?>[], 'departments': <Object?>[]},
          'is_owner': false,
          'nav': <Object?>[],
          'lang': {'code': 'en', 'dir': 'ltr', 'strings_url': '/lang/en.json', 'available': <Object?>[]},
          'branding': {
            'app_name': 'Fernhill IT',
            'app_description': '',
            'theme_mode': 'system',
            'logo_url': '',
            'logo_dark_url': '',
            'footer_text': '',
            'revision': '1',
          },
          'palettes': <String, Object?>{},
          'session_policy': {'idle_timeout_ms': 1800000, 'warn_before_ms': 60000, 'max_age_ms': 0},
          'csrf_token': csrf,
          'app_version': '0.0.92',
          'server_time_zone': 'Europe/Berlin',
          'formats_locales': ['en-GB', 'de-DE'],
          'server_name': 'Fernhill IT',
          'default_formats': 'en-GB',
          'default_clock': '24h',
        },
      });
    }

    if (r.method == 'GET' && path == '/api/voicemail/my-boxes') {
      return _json(r, 200, {
        'success': true,
        'data': {
          'items': [
            _boxJson(id: 'box-700', kind: 'shared', number: '700', name: 'Support', own: false, newMessages: 1),
            _boxJson(
              id: 'box-200',
              kind: 'extension',
              number: '200',
              name: 'Clara Fernhill',
              own: true,
              newMessages: 2,
            ),
          ],
          'total': 2,
          'limit': 200,
          'offset': 0,
        },
      });
    }

    // The forwarding directory of a mailbox: any signed-in person, with or
    // without an extension or voicemail.view; the source itself is left out
    if (r.method == 'GET' && path == '/api/voicemail/forward-targets') {
      final source = r.uri.queryParameters['source_box_id'];
      final offset = int.parse(r.uri.queryParameters['offset'] ?? '0');
      final all = [
        {'id': 'box-200', 'kind': 'extension', 'number': '200', 'name': 'Clara Fernhill'},
        {'id': 'box-201', 'kind': 'extension', 'number': '201', 'name': 'Jonas Weber'},
        {'id': 'box-700', 'kind': 'shared', 'number': '700', 'name': 'Support'},
      ].where((t) => t['id'] != source).toList();
      // Two pages, as a directory larger than one page answers
      final page = all.skip(offset).take(1).toList();
      return _json(r, 200, {
        'success': true,
        'data': {'items': page, 'total': all.length, 'limit': 500, 'offset': offset},
      });
    }
    if (r.method == 'GET' && path == '/api/voicemail/boxes') {
      if (!allowAllBoxes) {
        return _json(r, 403, {'success': false, 'error': 'Forbidden.', 'code': 'forbidden'});
      }
      return _json(r, 200, {
        'success': true,
        'data': {
          'items': [
            _boxJson(id: 'box-200', kind: 'extension', number: '200', name: 'Clara Fernhill'),
            _boxJson(id: 'box-201', kind: 'extension', number: '201', name: 'Jonas Weber'),
          ],
          'total': 2,
          'limit': 500,
          'offset': 0,
        },
      });
    }

    if (r.method == 'GET' && path == '/api/voicemail/boxes/box-200/messages') {
      final heardFilter = r.uri.queryParameters['heard'];
      final items = [
        if (heardFilter != 'heard') _messageJson(id: 'v1', heard: false),
        if (heardFilter != 'new') _messageJson(id: 'v2', heard: true),
      ];
      return _json(r, 200, {
        'success': true,
        'data': {'items': items, 'total': items.length, 'limit': 50, 'offset': 0},
      });
    }

    if (r.method == 'PATCH' && path == '/api/voicemail/messages/v1') {
      if (!_requireWriteAuth(r)) return;
      final body = jsonDecode(utf8.decode(bodyBytes)) as Map<String, Object?>;
      return _json(r, 200, {'success': true, 'data': _messageJson(id: 'v1', heard: body['heard'] == true)});
    }

    if (r.method == 'DELETE' && path == '/api/voicemail/messages/v1') {
      if (!_requireWriteAuth(r)) return;
      return _json(r, 200, {'success': true});
    }

    if (r.method == 'POST' && path == '/api/voicemail/messages/v1/forward') {
      if (!_requireWriteAuth(r)) return;
      final body = jsonDecode(utf8.decode(bodyBytes)) as Map<String, Object?>;
      lastForwardBoxId = body['box_id'] as String?;
      return _json(r, 200, {'success': true, 'data': _messageJson(id: 'v1-copy', heard: false)});
    }

    if (r.method == 'GET' && path == '/api/voicemail/messages/v1/audio') {
      final cookie = r.headers.value(HttpHeaders.cookieHeader) ?? '';
      if (!cookie.contains('neopbx.sid=')) {
        return _json(r, 401, {'success': false, 'error': 'Session missing.', 'code': 'session_idle'});
      }
      r.response.statusCode = 200;
      r.response.headers.set(HttpHeaders.contentTypeHeader, 'audio/wav');
      r.response.headers.set(HttpHeaders.cacheControlHeader, 'private, no-store');
      r.response.add(sampleWav);
      await r.response.close();
      return;
    }

    if (r.method == 'GET' && path == '/api/voicemail/messages/missing/audio') {
      return _json(r, 404, {'success': false, 'error': 'Message not found.', 'code': 'voicemail_message_not_found'});
    }

    if (r.method == 'GET' && path == '/api/speech/voicemail/v1') {
      if (speechNotFound) {
        return _json(r, 404, {'success': false, 'error': 'Not found.', 'code': 'not_found'});
      }
      return _json(r, 200, {
        'success': true,
        'data': {
          'source': 'voicemail',
          'source_id': 'v1',
          'transcript_state': 'done',
          'text': 'Hi Clara, please call back about the Support line.',
          'language': 'en',
          'segments': <Object?>[],
          'speakers': <Object?>[],
          'engine': 'local',
          'model': 'small',
          'error': '',
          'processing_ms': 1200,
          'audio_ms': 24000,
          'summary_state': 'done',
          'summary': 'Jonas asked for a callback about the Support line.',
          'summary_engine': 'local',
          'summary_model': 'llama',
          'summary_error': '',
          'department_id': '1',
          'summary_available': true,
          'sentiment_score': null,
          'sentiment_state': 'none',
          'sentiment_error': '',
        },
      });
    }

    if (r.method == 'GET' && path == '/api/chat/people') {
      if (peopleFoundBy != null && r.uri.queryParameters['search'] != peopleFoundBy) {
        return _json(r, 200, {
          'success': true,
          'data': {'items': const <Object>[], 'total': 0, 'limit': 25, 'offset': 0},
        });
      }
      return _json(r, 200, {
        'success': true,
        'data': {
          'items': [
            // Another colleague of the same name comes first
            if (otherJonas)
              {
                'id': 'acc-301',
                'username': 'jonas.weber201',
                'name': 'Jonas Weber',
                'online': true,
                'extension': '301',
                'extension_id': '9',
                'departments': 'Sales',
              },
            if (!jonasHidden)
              {
                'id': 'acc-201',
                'username': 'jonas',
                'name': 'Jonas Weber',
                'online': true,
                'extension': '201',
                'extension_id': '2',
                'departments': 'Support',
              },
          ],
          'total': (otherJonas ? 1 : 0) + (jonasHidden ? 0 : 1),
          'limit': 25,
          'offset': 0,
        },
      });
    }

    if (r.method == 'POST' && path == '/api/chat/conversations') {
      if (!_requireWriteAuth(r)) return;
      lastChatAccountId = (jsonDecode(utf8.decode(bodyBytes)) as Map<String, Object?>)['account_id'] as String?;
      return _json(r, 200, {
        'success': true,
        'data': {
          'id': 'conv-jonas',
          'kind': 'direct',
          'title': 'Jonas Weber',
          'state': 'open',
          'channel': '',
          'channel_address': '',
          'offered_to_me': false,
          'destination_name': '',
          'member_count': 2,
          'role': 'member',
          'muted': false,
          'unread_count': 0,
          'last_read_id': '',
          'can': {
            'write': true,
            'manage': false,
            'take': false,
            'decline': false,
            'transfer': false,
            'close': false,
            'reopen': false,
            'delete': false,
            'leave': false,
          },
          'created_at': '2026-12-07T09:00:00Z',
          'updated_at': '2026-12-07T09:00:00Z',
        },
      });
    }

    if (r.method == 'GET' && path == '/api/voicemail/boxes/box-200/greetings') {
      return _json(r, 200, {
        'success': true,
        'data': {
          'items': [
            {
              'box_id': 'box-200',
              'kind': 'unavailable',
              'source': 'upload',
              'duration_ms': 9000,
              'created_at': '2026-12-06T12:00:00Z',
            },
          ],
          'total': 1,
          'limit': 50,
          'offset': 0,
        },
      });
    }

    if (r.method == 'PUT' && path == '/api/voicemail/boxes/box-200/greetings/temporary') {
      if (!_requireWriteAuth(r)) return;
      uploadedGreetingBytes = bodyBytes;
      uploadedGreetingRecorded = r.uri.queryParameters['recorded'] == 'true';
      uploadedGreetingContentType = r.headers.value(HttpHeaders.contentTypeHeader);
      return _json(r, 200, {
        'success': true,
        'data': {
          'box_id': 'box-200',
          'kind': 'temporary',
          'source': 'upload',
          'duration_ms': 1000,
          'created_at': '2026-12-07T09:00:00Z',
        },
      });
    }

    if (r.method == 'GET' && path == '/api/voicemail/boxes/box-200/greetings/unavailable/audio') {
      r.response.statusCode = 200;
      r.response.headers.set(HttpHeaders.contentTypeHeader, 'audio/wav');
      r.response.add(sampleWav);
      await r.response.close();
      return;
    }

    if (r.method == 'DELETE' && path == '/api/voicemail/boxes/box-200/greetings/temporary') {
      if (!_requireWriteAuth(r)) return;
      return _json(r, 200, {'success': true});
    }

    if (r.method == 'PATCH' && path == '/api/voicemail/boxes/box-200') {
      if (!_requireWriteAuth(r)) return;
      lastPatchBoxBody = jsonDecode(utf8.decode(bodyBytes)) as Map<String, Object?>;
      return _json(r, 200, {
        'success': true,
        'data': _boxJson(
          id: 'box-200',
          kind: 'extension',
          number: '200',
          name: 'Clara Fernhill',
          temporaryGreeting: lastPatchBoxBody?['temporary_greeting'] == true,
          delivery: (lastPatchBoxBody?['delivery'] as String?) ?? 'notify',
          mailAddress: (lastPatchBoxBody?['mail_address'] as String?) ?? '',
        ),
      });
    }

    if (r.method == 'PUT' && path == '/api/voicemail/boxes/box-200/pin') {
      if (!_requireWriteAuth(r)) return;
      final body = jsonDecode(utf8.decode(bodyBytes)) as Map<String, Object?>;
      lastSavedPin = body['pin'] as String?;
      return _json(r, 200, {
        'success': true,
        'data': _boxJson(id: 'box-200', kind: 'extension', number: '200', name: 'Clara Fernhill', pinSet: true),
      });
    }

    if (r.method == 'POST' && path == '/api/voicemail/boxes/box-200/unlock') {
      if (!_requireWriteAuth(r)) return;
      unlocked = true;
      return _json(r, 200, {
        'success': true,
        'data': _boxJson(id: 'box-200', kind: 'extension', number: '200', name: 'Clara Fernhill'),
      });
    }

    _json(r, 404, {'success': false, 'error': 'Unknown route $path', 'code': 'not_found'});
  }
}

void main() {
  late _FakeVoicemailServer fake;
  late ServerConnection connection;
  late ServerVoicemailRepository repo;

  setUp(() async {
    HttpOverrides.global = null;
    fake = _FakeVoicemailServer();
    await fake.start();
    connection = HttpConnectionFactory().connect(
      fake.address,
      CookieJar({'neopbx.sid': 's' * 64}),
      onCookiesChanged: () {},
      onSignedOut: (_) {},
    );
    repo = ServerVoicemailRepository(connection);
  });

  tearDown(() async {
    await repo.dispose();
    await fake.close();
  });

  test('loads permissions, sorts own mailbox first, and filters messages', () async {
    final access = await repo.loadAccess();
    expect(access.canViewAllBoxes, isTrue);
    expect(access.canEditBoxes, isFalse);

    final boxes = await repo.listMyBoxes();
    expect(boxes.map((b) => b.id), ['box-200', 'box-700']);
    expect(boxes.first.own, isTrue);
    expect(boxes.first.newMessages, 2);

    final all = await repo.listMessages('box-200');
    expect(all.items.map((m) => m.id), ['v1', 'v2']);

    final onlyNew = await repo.listMessages('box-200', filter: VoicemailFilter.newOnly);
    expect(onlyNew.items.map((m) => m.id), ['v1']);
    expect(fake.requests, contains('GET /api/voicemail/boxes/box-200/messages?heard=new&limit=50&offset=0'));
  });

  test('marks heard, deletes, and forwards to the forwarding directory of the mailbox', () async {
    final boxes = await repo.listMyBoxes();
    final updated = await repo.markHeard('v1', heard: true);
    expect(updated.heard, isTrue);

    // The person's own mailboxes the directory lists come first, then the rest
    final allTargets = await repo.listForwardTargets('box-200', boxes);
    expect(allTargets.map((t) => t.id), ['box-700', 'box-201']);
    expect(fake.requests, contains('GET /api/voicemail/forward-targets?source_box_id=box-200&limit=500&offset=0'));

    // Without voicemail.view, and with no extension, the directory still answers (#1625)
    fake.allowAllBoxes = false;
    final restrictedTargets = await repo.listForwardTargets('box-200', boxes);
    expect(restrictedTargets.map((t) => t.id), ['box-700', 'box-201']);
    final noOwnBoxes = await repo.listForwardTargets('box-200', const []);
    expect(noOwnBoxes.map((t) => t.id), ['box-201', 'box-700']);

    await repo.forwardMessage('v1', 'box-700');
    expect(fake.lastForwardBoxId, 'box-700');

    await repo.deleteMessage('v1');
    expect(fake.requests, contains('DELETE /api/voicemail/messages/v1'));
  });

  test('downloads WAV audio with session cookie and surfaces envelope errors', () async {
    final bytes = await repo.downloadMessageAudio('v1');
    expect(bytes, fake.sampleWav);

    await expectLater(
      repo.downloadMessageAudio('missing'),
      throwsA(isA<ApiException>().having((e) => e.code, 'code', 'voicemail_message_not_found')),
    );
  });

  test('reads transcript and opens direct chat with a colleague caller', () async {
    final transcript = await repo.getTranscript('v1');
    expect(transcript?.state, 'done');
    expect(transcript?.text, contains('Support line'));
    expect(transcript?.summary, contains('Jonas'));

    fake.speechNotFound = true;
    expect(await repo.getTranscript('v1'), isNull);

    final messages = await repo.listMessages('box-200', filter: VoicemailFilter.newOnly);
    final convId = await repo.openColleagueChat(messages.items.single);
    expect(convId, 'conv-jonas');
    expect(fake.requests, contains('POST /api/chat/conversations'));
  });

  test("a colleague's chat opens for the account behind the caller's extension only", () async {
    final message = (await repo.listMessages('box-200', filter: VoicemailFilter.newOnly)).items.single;
    fake.otherJonas = true;
    expect(await repo.openColleagueChat(message), 'conv-jonas');
    expect(fake.lastChatAccountId, 'acc-201');

    fake
      ..jonasHidden = true
      ..lastChatAccountId = null;
    expect(await repo.openColleagueChat(message), isNull);
    expect(fake.lastChatAccountId, isNull);
  });

  test('a colleague with a new number is found by name, a namesake is not taken for them', () async {
    final message = (await repo.listMessages('box-200', filter: VoicemailFilter.newOnly)).items.single;
    fake
      ..otherJonas = true
      ..peopleFoundBy = message.callerName;
    expect(await repo.openColleagueChat(message), 'conv-jonas');
    expect(fake.lastChatAccountId, 'acc-201');

    fake
      ..jonasHidden = true
      ..lastChatAccountId = null;
    expect(await repo.openColleagueChat(message), isNull);
    expect(fake.lastChatAccountId, isNull);
  });

  test('lists, plays, uploads multipart WAV, deletes greetings and updates box settings and PIN', () async {
    final greetings = await repo.listGreetings('box-200');
    expect(greetings.single.kind, VoicemailGreetingKind.unavailable);

    final greetingAudio = await repo.downloadGreetingAudio('box-200', VoicemailGreetingKind.unavailable);
    expect(greetingAudio, fake.sampleWav);

    final uploaded = await repo.uploadGreeting('box-200', VoicemailGreetingKind.temporary, fake.sampleWav);
    expect(uploaded.kind, VoicemailGreetingKind.temporary);
    expect(fake.uploadedGreetingRecorded, isTrue, reason: 'the app only sends what it recorded (#2730)');
    expect(fake.uploadedGreetingContentType, startsWith('multipart/form-data; boundary='));
    expect(fake.uploadedGreetingBytes, containsAllInOrder(fake.sampleWav));

    await repo.deleteGreeting('box-200', VoicemailGreetingKind.temporary);

    final patched = await repo.updateBox(
      'box-200',
      const VoicemailBoxPatch(
        temporaryGreeting: true,
        delivery: VoicemailDelivery.attach,
        mailAddress: 'clara@fernhill.example',
      ),
    );
    expect(patched.temporaryGreeting, isTrue);
    expect(patched.delivery, VoicemailDelivery.attach);
    expect(patched.mailAddress, 'clara@fernhill.example');
    expect(fake.lastPatchBoxBody?['delivery'], 'attach');

    await repo.setPin('box-200', '7391');
    expect(fake.lastSavedPin, '7391');

    await repo.unlockBox('box-200');
    expect(fake.unlocked, isTrue);
  });

  test('emits live changes on voicemail call outcome, voicemail.* events, and resync', () async {
    var notifications = 0;
    final sub = repo.liveChanges().listen((_) => notifications++);
    addTearDown(sub.cancel);

    final deadline = DateTime.now().add(const Duration(seconds: 5));
    while (fake.sockets.isEmpty && DateTime.now().isBefore(deadline)) {
      await Future<void>.delayed(const Duration(milliseconds: 10));
    }
    expect(fake.sockets, hasLength(1));

    fake.sockets.single.add(
      jsonEncode({
        'type': 'call.ended',
        'call': {'id': 'c1', 'outcome': 'answered'},
      }),
    );
    await Future<void>.delayed(const Duration(milliseconds: 40));
    expect(notifications, 0);

    fake.sockets.single
      ..add(
        jsonEncode({
          'type': 'call.ended',
          'call': {'id': 'c2', 'outcome': 'voicemail'},
        }),
      )
      ..add(jsonEncode({'type': 'voicemail.message_created', 'box_id': 'box-200'}))
      ..add(jsonEncode({'type': 'resync'}));

    final waitEnd = DateTime.now().add(const Duration(seconds: 5));
    while (notifications < 3 && DateTime.now().isBefore(waitEnd)) {
      await Future<void>.delayed(const Duration(milliseconds: 10));
    }
    expect(notifications, 3);
  });

  test('resyncs after socket reconnect and notifies signedOut on close 1008', () async {
    var signedOutCalls = 0;
    final fastConn = HttpConnectionFactory(liveBackoff: (_) => const Duration(milliseconds: 20))
        .connect(fake.address, CookieJar({'neopbx.sid': 's' * 64}));
    addTearDown(fastConn.close);
    final fastRepo = ServerVoicemailRepository(fastConn, onSignedOut: () => signedOutCalls++);
    addTearDown(fastRepo.dispose);

    var notifications = 0;
    final sub = fastRepo.liveChanges().listen((_) => notifications++);
    addTearDown(sub.cancel);

    final openDeadline = DateTime.now().add(const Duration(seconds: 5));
    while (fake.sockets.isEmpty && DateTime.now().isBefore(openDeadline)) {
      await Future<void>.delayed(const Duration(milliseconds: 10));
    }
    expect(fake.sockets, hasLength(1));

    // Closing with 1011 triggers reconnect and a synthetic resync live change.
    await fake.sockets.first.close(1011);
    final resyncDeadline = DateTime.now().add(const Duration(seconds: 5));
    while ((fake.sockets.length < 2 || notifications < 1) && DateTime.now().isBefore(resyncDeadline)) {
      await Future<void>.delayed(const Duration(milliseconds: 10));
    }
    expect(fake.sockets.length, 2);
    expect(notifications, 1);
    expect(signedOutCalls, 0);

    // Closing with 1008 marks signed out and stops reconnecting.
    await fake.sockets[1].close(1008, 'session ended');
    final signOutDeadline = DateTime.now().add(const Duration(seconds: 5));
    while (signedOutCalls == 0 && DateTime.now().isBefore(signOutDeadline)) {
      await Future<void>.delayed(const Duration(milliseconds: 10));
    }
    expect(signedOutCalls, 1);
    await Future<void>.delayed(const Duration(milliseconds: 80));
    expect(fake.sockets.length, 2);
  });
}
