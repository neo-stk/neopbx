// Stateful chat and presence routes for FakeNeoPbx (tool/src/fake_server.dart),
// matching the NeoPBX HTTP API and live event shapes so ServerChatRepository
// and the emulator test stack run against a real local server.
import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:typed_data';

class FakeChatHandler {
  FakeChatHandler({required this.push}) {
    _seed();
  }

  final void Function(Map<String, Object?> event) push;

  final _conversations = <String, Map<String, Object?>>{};
  final _messages = <String, List<Map<String, Object?>>>{};
  final _members = <String, List<Map<String, Object?>>>{};
  final _files = <String, ({String name, String mediaType, Uint8List bytes})>{};
  final _clientIndex = <String, Map<String, Object?>>{};
  int _nextConvId = 200;
  int _nextMsgId = 500;
  int _nextFileId = 300;
  int maxFileBytes = 25 * 1024 * 1024;

  static const _people = [
    {
      'id': '1',
      'username': 'e2e_owner',
      'name': 'Clara Fernhill',
      'extension': '200',
      'departments': 'Management',
      'online': true,
    },
    {
      'id': '2',
      'username': 'e2e_system_admin',
      'name': 'Jonas Weber',
      'extension': '201',
      'departments': 'IT',
      'online': true,
    },
    {
      'id': '3',
      'username': 'e2e_manager',
      'name': 'Mira Novak',
      'extension': '202',
      'departments': 'Sales',
      'online': false,
    },
    {
      'id': '4',
      'username': 'e2e_receptionist',
      'name': 'Lea Brandt',
      'extension': '203',
      'departments': 'Reception',
      'online': true,
    },
  ];

  static const _presence = [
    {
      'extension_id': '10',
      'number': '200',
      'name': 'Clara Fernhill',
      'department_id': '1',
      'department_name': '',
      'numbers': <Object?>[],
      'status': 'available',
      'status_message': '',
      'line': 'idle',
      'ringing': false,
      'devices_online': 1,
      'changed_at': '2026-12-06T09:00:00Z',
    },
    {
      'extension_id': '11',
      'number': '201',
      'name': 'Jonas Weber',
      'department_id': '2',
      'department_name': '',
      'numbers': <Object?>[],
      'status': 'available',
      'status_message': '',
      'line': 'idle',
      'ringing': false,
      'devices_online': 1,
      'changed_at': '2026-12-06T09:00:00Z',
    },
    {
      'extension_id': '12',
      'number': '202',
      'name': 'Mira Novak',
      'department_id': '3',
      'department_name': '',
      'numbers': <Object?>[],
      'status': 'away',
      'status_message': '',
      'line': 'idle',
      'ringing': false,
      'devices_online': 0,
      'changed_at': '2026-12-06T09:00:00Z',
    },
  ];

  static const _smsNumbers = [
    {
      'id': '1',
      'did_id': '10',
      'number': '+493023125000',
      'did_name': 'Main desk',
      'department_id': '1',
      'destination': null,
      'destination_name': 'Reception',
      'enabled': true,
      'supervisor_notice_minutes': 0,
      'schedule_id': '',
      'closed_destination': null,
      'closed_reply': '',
      'created_at': '2026-12-01T08:00:00Z',
      'updated_at': '2026-12-01T08:00:00Z',
    },
  ];

  static const _quickReplies = [
    {
      'id': '1',
      'department_id': null,
      'category': 'General',
      'language': 'en',
      'title': 'Opening hours',
      'body': 'We are open Monday to Friday, 08:00 to 18:00.',
      'can_edit': true,
      'created_at': '2026-12-01T08:00:00Z',
      'updated_at': '2026-12-01T08:00:00Z',
    },
  ];

  void _seed() {
    _conversations['101'] = {
      'id': '101',
      'kind': 'direct',
      'title': 'Jonas Weber',
      'department_id': null,
      'state': 'open',
      'channel': '',
      'channel_address': '',
      'contact': null,
      'peer': {'id': '2', 'username': 'e2e_system_admin', 'name': 'Jonas Weber'},
      'assignee': null,
      'offered_to': null,
      'offered_to_me': false,
      'destination': null,
      'destination_name': '',
      'member_count': 2,
      'role': 'member',
      'muted': false,
      'last_message': {
        'id': '1002',
        'author_name': 'Jonas Weber',
        'text': 'See https://example.org/status for details.',
        'system': null,
        'files': 0,
        'deleted': false,
        'created_at': '2026-12-06T10:02:00Z',
      },
      'last_message_at': '2026-12-06T10:02:00Z',
      'unread_count': 1,
      'last_read_id': '1001',
      'closed_at': null,
      'can': {
        'write': true,
        'manage': false,
        'leave': false,
        'delete': false,
        'take': false,
        'decline': false,
        'transfer': false,
        'close': false,
        'reopen': false,
      },
      'created_at': '2026-12-05T08:00:00Z',
      'updated_at': '2026-12-06T10:02:00Z',
    };
    _messages['101'] = [
      {
        'id': '1001',
        'conversation_id': '101',
        'author': {'kind': 'account', 'id': '1', 'name': 'Clara Fernhill'},
        'body': 'Morning Jonas, is the gateway up?',
        'system': null,
        'reply_to': null,
        'mentions': <Object?>[],
        'attachments': <Object?>[],
        'client_id': '',
        'direction': 'out',
        'delivery': '',
        'delivery_error': '',
        'edited_at': null,
        'deleted': false,
        'editable_until': null,
        'created_at': '2026-12-05T09:00:00Z',
      },
      {
        'id': '1002',
        'conversation_id': '101',
        'author': {'kind': 'account', 'id': '2', 'name': 'Jonas Weber'},
        'body': 'See https://example.org/status for details.',
        'system': null,
        'reply_to': null,
        'mentions': <Object?>[],
        'attachments': <Object?>[],
        'client_id': '',
        'direction': 'in',
        'delivery': '',
        'delivery_error': '',
        'edited_at': null,
        'deleted': false,
        'editable_until': null,
        'created_at': '2026-12-06T10:02:00Z',
      },
    ];
    _members['101'] = [
      {
        'id': '1',
        'username': 'e2e_owner',
        'name': 'Clara Fernhill',
        'role': 'member',
        'online': true,
        'last_read_id': '1001',
        'joined_at': '2026-12-05T08:00:00Z',
      },
      {
        'id': '2',
        'username': 'e2e_system_admin',
        'name': 'Jonas Weber',
        'role': 'member',
        'online': true,
        'last_read_id': '1001',
        'joined_at': '2026-12-05T08:00:00Z',
      },
    ];

    _conversations['104'] = {
      'id': '104',
      'kind': 'external',
      'title': '+49 30 23125 401',
      'department_id': '1',
      'state': 'waiting',
      'channel': 'sms',
      'channel_address': '+493023125000',
      'contact': {
        'id': '9',
        'department_id': '1',
        'channel': 'sms',
        'address': '+493023125401',
        'name': '',
        'opted_out': false,
        'opted_out_at': null,
        'created_at': '2026-12-06T10:05:00Z',
        'updated_at': '2026-12-06T10:05:00Z',
      },
      'peer': null,
      'assignee': null,
      'offered_to': null,
      'offered_to_me': true,
      'destination': null,
      'destination_name': 'Reception',
      'member_count': 0,
      'role': '',
      'muted': false,
      'last_message': {
        'id': '1010',
        'author_name': '+49 30 23125 401',
        'text': 'Hello, can we move our appointment?',
        'system': null,
        'files': 0,
        'deleted': false,
        'created_at': '2026-12-06T10:05:00Z',
      },
      'last_message_at': '2026-12-06T10:05:00Z',
      'unread_count': 1,
      'last_read_id': '',
      'closed_at': null,
      'can': {
        'write': false,
        'manage': true,
        'leave': false,
        'delete': true,
        'take': true,
        'decline': true,
        'transfer': true,
        'close': true,
        'reopen': false,
      },
      'created_at': '2026-12-06T10:05:00Z',
      'updated_at': '2026-12-06T10:05:00Z',
    };
    _messages['104'] = [
      {
        'id': '1010',
        'conversation_id': '104',
        'author': {'kind': 'contact', 'id': '', 'name': '+49 30 23125 401'},
        'body': 'Hello, can we move our appointment?',
        'system': null,
        'reply_to': null,
        'mentions': <Object?>[],
        'attachments': <Object?>[],
        'client_id': '',
        'direction': 'in',
        'delivery': 'delivered',
        'delivery_error': '',
        'edited_at': null,
        'deleted': false,
        'editable_until': null,
        'created_at': '2026-12-06T10:05:00Z',
      },
    ];
  }

  /// Handles `/api/chat/*` and `/api/presence`. Returns true if handled.
  Future<bool> handle(
    HttpRequest r, {
    required bool signedIn,
    required String username,
    required String displayName,
    required void Function(HttpRequest, int, Object?) send,
    required void Function(HttpRequest, int, String, String) fail,
    required Future<Object?> Function(HttpRequest) jsonBody,
  }) async {
    final path = r.uri.path;
    if (!path.startsWith('/api/chat') && path != '/api/presence') return false;

    if (!signedIn) {
      await r.drain<void>();
      fail(r, 401, 'session_required', 'Sign in to continue.');
      return true;
    }

    if (r.method == 'GET' && path == '/api/presence') {
      send(r, 200, {
        'success': true,
        'data': {'items': _presence, 'total': _presence.length, 'limit': 100, 'offset': 0},
      });
      return true;
    }

    if (r.method == 'GET' && path == '/api/chat/unread') {
      var convs = 0;
      var msgs = 0;
      var waiting = 0;
      for (final c in _conversations.values) {
        final u = c['unread_count']! as int;
        if (u > 0) {
          convs++;
          msgs += u;
        }
        if (c['kind'] == 'external' && c['state'] == 'waiting') waiting++;
      }
      send(r, 200, {
        'success': true,
        'data': {'conversations': convs, 'messages': msgs, 'waiting': waiting},
      });
      return true;
    }

    if (r.method == 'GET' && path == '/api/chat/preferences') {
      send(r, 200, {
        'success': true,
        'data': {
          'digest_mail': false,
          'digest_minutes': 15,
          'file_types': ['.png', '.jpg', '.jpeg', '.pdf', '.txt'],
          'max_file_bytes': maxFileBytes,
          'team_chats_archived': false,
        },
      });
      return true;
    }

    if (r.method == 'GET' && path == '/api/chat/people') {
      final q = (r.uri.queryParameters['search'] ?? '').trim().toLowerCase();
      final items = q.isEmpty
          ? _people
          : _people
                .where(
                  (p) =>
                      (p['name']! as String).toLowerCase().contains(q) ||
                      (p['username']! as String).toLowerCase().contains(q),
                )
                .toList();
      final limit = int.tryParse(r.uri.queryParameters['limit'] ?? '') ?? 100;
      final offset = int.tryParse(r.uri.queryParameters['offset'] ?? '') ?? 0;
      send(r, 200, {
        'success': true,
        'data': {'items': items, 'total': items.length, 'limit': limit, 'offset': offset},
      });
      return true;
    }

    if (r.method == 'GET' && path == '/api/chat/quick-replies') {
      send(r, 200, {
        'success': true,
        'data': {'items': _quickReplies, 'total': _quickReplies.length, 'limit': 100, 'offset': 0},
      });
      return true;
    }

    if (r.method == 'GET' && path == '/api/chat/sms/numbers') {
      send(r, 200, {
        'success': true,
        'data': {'items': _smsNumbers, 'total': _smsNumbers.length, 'limit': 100, 'offset': 0},
      });
      return true;
    }

    if (r.method == 'GET' && path == '/api/chat/search') {
      final q = (r.uri.queryParameters['q'] ?? '').trim().toLowerCase();
      if (q.length < 2) {
        fail(r, 400, 'invalid_query', 'Enter at least two characters.');
        return true;
      }
      final hits = <Map<String, Object?>>[];
      for (final entry in _messages.entries) {
        final conv = _conversations[entry.key];
        if (conv == null) continue;
        for (final m in entry.value) {
          final body = m['body']! as String;
          if (!(m['deleted']! as bool) && body.toLowerCase().contains(q)) {
            hits.add({
              'conversation_id': entry.key,
              'conversation_title': conv['title'],
              'conversation_kind': conv['kind'],
              'message': m,
            });
          }
        }
      }
      final limit = int.tryParse(r.uri.queryParameters['limit'] ?? '') ?? 20;
      final offset = int.tryParse(r.uri.queryParameters['offset'] ?? '') ?? 0;
      send(r, 200, {
        'success': true,
        'data': {'items': hits, 'total': hits.length, 'limit': limit, 'offset': offset},
      });
      return true;
    }

    if (r.method == 'POST' && path == '/api/chat/files') {
      await _handleUpload(r, send: send, fail: fail);
      return true;
    }

    final fileMatch = RegExp(r'^/api/chat/files/([^/]+)$').firstMatch(path);
    if (r.method == 'GET' && fileMatch != null) {
      final entry = _files[fileMatch.group(1)!];
      if (entry == null) {
        fail(r, 404, 'not_found', 'File not found.');
        return true;
      }
      r.response.statusCode = 200;
      r.response.headers.set(HttpHeaders.contentTypeHeader, entry.mediaType);
      r.response.headers.set('content-disposition', 'inline; filename="${entry.name}"');
      r.response.add(entry.bytes);
      await r.response.close();
      return true;
    }

    if (r.method == 'GET' && path == '/api/chat/conversations') {
      final show = r.uri.queryParameters['show'] ?? '';
      final q = (r.uri.queryParameters['search'] ?? '').trim().toLowerCase();
      final items = _conversations.values.where((c) {
        if (show == 'team' && c['kind'] == 'external') return false;
        if (show == 'external' && c['kind'] != 'external') return false;
        if (show == 'waiting' && !(c['kind'] == 'external' && c['state'] == 'waiting')) return false;
        if (show == 'closed' && c['state'] != 'closed') return false;
        if (q.isNotEmpty && !(c['title']! as String).toLowerCase().contains(q)) return false;
        return true;
      }).toList();
      final limit = int.tryParse(r.uri.queryParameters['limit'] ?? '') ?? 50;
      final offset = int.tryParse(r.uri.queryParameters['offset'] ?? '') ?? 0;
      send(r, 200, {
        'success': true,
        'data': {'items': items, 'total': items.length, 'limit': limit, 'offset': offset},
      });
      return true;
    }

    if (r.method == 'POST' && path == '/api/chat/conversations') {
      final body = await jsonBody(r);
      if (body is! Map<String, Object?>) {
        fail(r, 400, 'invalid_body', 'Invalid body.');
        return true;
      }
      final kind = body['kind'] as String? ?? 'direct';
      final id = '${++_nextConvId}';
      final now = DateTime.now().toUtc().toIso8601String();
      final conv = <String, Object?>{
        'id': id,
        'kind': kind,
        'title': body['title'] as String? ?? (kind == 'external' ? (body['to'] as String? ?? '') : 'Conversation $id'),
        'department_id': null,
        'state': kind == 'external' ? 'active' : 'open',
        'channel': kind == 'external' ? 'sms' : '',
        'channel_address': kind == 'external' ? '+493023125000' : '',
        'contact': kind == 'external'
            ? {
                'id': id,
                'department_id': '1',
                'channel': 'sms',
                'address': body['to'] ?? '',
                'name': '',
                'opted_out': false,
                'opted_out_at': null,
                'created_at': now,
                'updated_at': now,
              }
            : null,
        'peer': null,
        'assignee': kind == 'external' ? {'id': '1', 'username': username, 'name': displayName} : null,
        'offered_to': null,
        'offered_to_me': false,
        'destination': null,
        'destination_name': '',
        'member_count': kind == 'group' ? ((body['account_ids'] as List<Object?>?)?.length ?? 1) + 1 : 2,
        'role': kind == 'group' ? 'owner' : 'member',
        'muted': false,
        'last_message': null,
        'last_message_at': null,
        'unread_count': 0,
        'last_read_id': '',
        'closed_at': null,
        'can': {
          'write': true,
          'manage': kind == 'group' || kind == 'external',
          'leave': kind == 'group',
          'delete': true,
          'take': false,
          'decline': false,
          'transfer': kind == 'external',
          'close': kind == 'external',
          'reopen': false,
        },
        'created_at': now,
        'updated_at': now,
      };
      _conversations[id] = conv;
      _messages[id] = [];
      _members[id] = [
        {
          'id': '1',
          'username': username,
          'name': displayName,
          'role': 'owner',
          'online': true,
          'last_read_id': '',
          'joined_at': now,
        },
      ];
      send(r, 201, {'success': true, 'data': conv});
      return true;
    }

    final convMatch = RegExp(r'^/api/chat/conversations/([^/]+)$').firstMatch(path);
    if (convMatch != null) {
      final id = convMatch.group(1)!;
      final conv = _conversations[id];
      if (conv == null) {
        await r.drain<void>();
        fail(r, 404, 'not_found', 'Conversation not found.');
        return true;
      }
      if (r.method == 'GET') {
        send(r, 200, {'success': true, 'data': conv});
        return true;
      }
      if (r.method == 'PATCH') {
        final body = await jsonBody(r);
        if (body is Map<String, Object?>) {
          if (body['title'] is String) conv['title'] = body['title'];
          if (body['muted'] is bool) conv['muted'] = body['muted'];
        }
        send(r, 200, {'success': true, 'data': conv});
        return true;
      }
      if (r.method == 'DELETE') {
        await r.drain<void>();
        _conversations.remove(id);
        _messages.remove(id);
        send(r, 200, {
          'success': true,
          'data': {'deleted': true},
        });
        return true;
      }
    }

    final msgListMatch = RegExp(r'^/api/chat/conversations/([^/]+)/messages$').firstMatch(path);
    if (msgListMatch != null) {
      final id = msgListMatch.group(1)!;
      final conv = _conversations[id];
      if (conv == null) {
        await r.drain<void>();
        fail(r, 404, 'not_found', 'Conversation not found.');
        return true;
      }
      if (r.method == 'GET') {
        final all = _messages[id] ?? const [];
        final afterId = r.uri.queryParameters['after_id'];
        final limit = int.tryParse(r.uri.queryParameters['limit'] ?? '') ?? 50;
        final offset = int.tryParse(r.uri.queryParameters['offset'] ?? '') ?? 0;
        if (afterId != null && afterId.isNotEmpty) {
          final newer = all.where((m) => _compareMsgIds(m['id']! as String, afterId) > 0).toList();
          send(r, 200, {
            'success': true,
            'data': {'items': newer, 'total': newer.length, 'limit': limit, 'offset': 0, 'has_more': false},
          });
          return true;
        }
        final newestFirst = all.reversed.toList();
        final slice = offset >= newestFirst.length
            ? <Map<String, Object?>>[]
            : newestFirst.sublist(offset, (offset + limit).clamp(0, newestFirst.length));
        send(r, 200, {
          'success': true,
          'data': {
            'items': slice.reversed.toList(),
            'total': all.length,
            'limit': limit,
            'offset': offset,
            'has_more': offset + slice.length < newestFirst.length,
          },
        });
        return true;
      }
      if (r.method == 'POST') {
        final body = await jsonBody(r);
        if (body is! Map<String, Object?>) {
          fail(r, 400, 'invalid_body', 'Invalid body.');
          return true;
        }
        final clientId = body['client_id'] as String?;
        if (clientId != null && clientId.isNotEmpty && _clientIndex.containsKey('$id:$clientId')) {
          send(r, 201, {'success': true, 'data': _clientIndex['$id:$clientId']});
          return true;
        }
        final fileIds = (body['file_ids'] as List<Object?>? ?? const []).whereType<String>().toList();
        final attachments = <Map<String, Object?>>[];
        for (final fid in fileIds) {
          final f = _files[fid];
          if (f != null) {
            attachments.add({
              'id': fid,
              'name': f.name,
              'media_type': f.mediaType,
              'size_bytes': f.bytes.length,
              'url': '/api/chat/files/$fid',
              'width': null,
              'height': null,
            });
          }
        }
        final now = DateTime.now().toUtc().toIso8601String();
        final msgId = '${++_nextMsgId}';
        final msg = <String, Object?>{
          'id': msgId,
          'conversation_id': id,
          'author': {'kind': 'account', 'id': '1', 'name': displayName},
          'body': body['body'] as String? ?? '',
          'system': null,
          'reply_to': null,
          'mentions': <Object?>[],
          'attachments': attachments,
          'client_id': clientId ?? '',
          'direction': 'out',
          'delivery': conv['kind'] == 'external' ? 'sent' : '',
          'delivery_error': '',
          'edited_at': null,
          'deleted': false,
          'editable_until': null,
          'created_at': now,
        };
        (_messages[id] ??= []).add(msg);
        if (clientId != null && clientId.isNotEmpty) _clientIndex['$id:$clientId'] = msg;
        conv['last_message'] = {
          'id': msgId,
          'author_name': displayName,
          'text': msg['body'],
          'system': null,
          'files': attachments.length,
          'deleted': false,
          'created_at': now,
        };
        conv['last_message_at'] = now;
        conv['unread_count'] = 0;
        conv['last_read_id'] = msgId;
        push({
          'type': 'chat.message',
          'at': now,
          'chat': {'conversation_id': id, 'message_id': msgId, 'message': msg},
        });
        send(r, 201, {'success': true, 'data': msg});
        return true;
      }
    }

    final actionMatch = RegExp(
      r'^/api/chat/conversations/([^/]+)/(read|typing|members|take|decline|transfer|close|reopen)$',
    ).firstMatch(path);
    if (actionMatch != null) {
      final id = actionMatch.group(1)!;
      final action = actionMatch.group(2)!;
      final conv = _conversations[id];
      if (conv == null) {
        await r.drain<void>();
        fail(r, 404, 'not_found', 'Conversation not found.');
        return true;
      }
      if (action == 'members' && r.method == 'GET') {
        send(r, 200, {
          'success': true,
          'data': {'items': _members[id] ?? const <Object?>[]},
        });
        return true;
      }
      final body = await jsonBody(r);
      final now = DateTime.now().toUtc().toIso8601String();
      switch (action) {
        case 'read':
          final mark = (body is Map<String, Object?> ? body['last_read_id'] as String? : null) ?? '';
          conv['unread_count'] = 0;
          if (mark.isNotEmpty) conv['last_read_id'] = mark;
          send(r, 200, {
            'success': true,
            'data': {'last_read_id': conv['last_read_id']},
          });
          return true;
        case 'typing':
          send(r, 200, {
            'success': true,
            'data': {'ok': true},
          });
          return true;
        case 'take':
          conv['state'] = 'active';
          conv['assignee'] = {'id': '1', 'username': username, 'name': displayName};
          (conv['can']! as Map<String, Object?>)['write'] = true;
          (conv['can']! as Map<String, Object?>)['take'] = false;
          send(r, 200, {'success': true, 'data': conv});
          return true;
        case 'decline':
          final can = conv['can']! as Map<String, Object?>;
          if (can['decline'] != true) {
            fail(r, 409, 'chat_not_offered', 'This chat is not offered to you.');
            return true;
          }
          // The chat moves on to the next agent and leaves this one's list
          can['write'] = false;
          can['take'] = false;
          can['decline'] = false;
          conv['offered_to_me'] = false;
          _conversations.remove(id);
          send(r, 200, {'success': true, 'data': conv});
          return true;
        case 'transfer':
          send(r, 200, {'success': true, 'data': conv});
          return true;
        case 'close':
          conv['state'] = 'closed';
          conv['closed_at'] = now;
          (conv['can']! as Map<String, Object?>)['write'] = false;
          (conv['can']! as Map<String, Object?>)['close'] = false;
          (conv['can']! as Map<String, Object?>)['reopen'] = true;
          send(r, 200, {
            'success': true,
            'data': {...conv, 'transcript_queued': false},
          });
          return true;
        case 'reopen':
          conv['state'] = 'active';
          conv['closed_at'] = null;
          (conv['can']! as Map<String, Object?>)['write'] = true;
          (conv['can']! as Map<String, Object?>)['close'] = true;
          (conv['can']! as Map<String, Object?>)['reopen'] = false;
          send(r, 200, {'success': true, 'data': conv});
          return true;
      }
    }

    final singleMsgMatch = RegExp(r'^/api/chat/messages/([^/]+)$').firstMatch(path);
    if (singleMsgMatch != null) {
      final msgId = singleMsgMatch.group(1)!;
      Map<String, Object?>? found;
      for (final list in _messages.values) {
        for (final m in list) {
          if (m['id'] == msgId) {
            found = m;
            break;
          }
        }
      }
      if (found == null) {
        await r.drain<void>();
        fail(r, 404, 'not_found', 'Message not found.');
        return true;
      }
      if (r.method == 'PATCH') {
        final body = await jsonBody(r);
        if (body is Map<String, Object?> && body['body'] is String) {
          found['body'] = body['body'];
          found['edited_at'] = DateTime.now().toUtc().toIso8601String();
        }
        send(r, 200, {'success': true, 'data': found});
        return true;
      }
      if (r.method == 'DELETE') {
        await r.drain<void>();
        found['deleted'] = true;
        found['body'] = '';
        send(r, 200, {'success': true, 'data': found});
        return true;
      }
    }

    return false;
  }

  Future<void> _handleUpload(
    HttpRequest r, {
    required void Function(HttpRequest, int, Object?) send,
    required void Function(HttpRequest, int, String, String) fail,
  }) async {
    final ct = r.headers.contentType;
    final boundary = ct?.parameters['boundary'];
    final builder = BytesBuilder(copy: false);
    await for (final chunk in r) {
      builder.add(chunk);
    }
    final raw = builder.takeBytes();
    if (boundary == null || boundary.isEmpty) {
      fail(r, 400, 'invalid_upload', 'Missing multipart boundary.');
      return;
    }

    // Locate the first part's headers and payload between boundary markers.
    final delim = utf8.encode('--$boundary');
    final start = _indexOf(raw, delim, 0);
    if (start < 0) {
      fail(r, 400, 'invalid_upload', 'Malformed multipart body.');
      return;
    }
    final headerEnd = _indexOf(raw, const [13, 10, 13, 10], start + delim.length);
    if (headerEnd < 0) {
      fail(r, 400, 'invalid_upload', 'Malformed part headers.');
      return;
    }
    final headerText = utf8.decode(raw.sublist(start + delim.length, headerEnd), allowMalformed: true);
    final bodyStart = headerEnd + 4;
    final nextBoundary = _indexOf(raw, delim, bodyStart);
    final bodyEnd = nextBoundary >= 2 ? nextBoundary - 2 : raw.length;
    final fileBytes = Uint8List.sublistView(raw, bodyStart, bodyEnd);

    if (fileBytes.length > maxFileBytes) {
      fail(r, 413, 'file_too_large', 'File is too large.');
      return;
    }
    final nameMatch = RegExp('filename="([^"]+)"').firstMatch(headerText);
    final typeMatch = RegExp(r'Content-Type:\s*([^\r\n]+)', caseSensitive: false).firstMatch(headerText);
    final fileName = nameMatch?.group(1) ?? 'upload.bin';
    final mediaType = typeMatch?.group(1)?.trim() ?? 'application/octet-stream';

    final id = '${++_nextFileId}';
    _files[id] = (name: fileName, mediaType: mediaType, bytes: Uint8List.fromList(fileBytes));
    send(r, 201, {
      'success': true,
      'data': {
        'id': id,
        'name': fileName,
        'media_type': mediaType,
        'size_bytes': fileBytes.length,
        'url': '/api/chat/files/$id',
        'width': null,
        'height': null,
      },
    });
  }

  static int _compareMsgIds(String a, String b) {
    if (a.length != b.length) return a.length.compareTo(b.length);
    return a.compareTo(b);
  }

  static int _indexOf(Uint8List haystack, List<int> needle, int start) {
    outer:
    for (var i = start; i <= haystack.length - needle.length; i++) {
      for (var j = 0; j < needle.length; j++) {
        if (haystack[i + j] != needle[j]) continue outer;
      }
      return i;
    }
    return -1;
  }
}
