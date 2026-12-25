import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/app/providers.dart';
import 'package:neopbx/core/api/api_caller.dart';
import 'package:neopbx/core/api/cookie_jar.dart';
import 'package:neopbx/core/api/generated/neopbx_api.g.dart' as api;
import 'package:neopbx/core/api/server_address.dart';
import 'package:neopbx/core/phone_systems/connection.dart';
import 'package:neopbx/features/calls/call_providers.dart';
import 'package:neopbx/features/calls/call_reply.dart';
import 'package:neopbx/features/calls/call_state.dart';

import '../../support/harness.dart';

Map<String, Object?> _ringing({String extensionId = '', String extension = '', String number = '202'}) => {
  'id': 'call-1',
  'state': 'ringing',
  'direction': extensionId.isEmpty ? 'in' : 'internal',
  'device_id': '',
  'device_name': '',
  'ringing_device_ids': <Object?>['dev-1'],
  'remote': <String, Object?>{
    'extension_id': extensionId,
    'extension': extension,
    'name': '',
    'device_id': '',
    'number': number,
    'trunk_id': extensionId.isEmpty ? 'trunk-1' : '',
  },
  'on_hold': false,
  'emergency': false,
  'help_line': false,
  'movable': false,
  'started_at': '2026-12-07T09:00:00Z',
};

Map<String, Object?> _person(String id, String username, String extension, String extensionId) => {
  'id': id,
  'username': username,
  'name': username,
  'online': true,
  'extension': extension,
  'extension_id': extensionId,
  'departments': 'Support',
};

class _Server implements ApiCaller {
  List<Map<String, Object?>> ringing = const [];
  List<Map<String, Object?>> people = const [];

  /// Account id and text of every message that went out.
  final sent = <(String, String)>[];

  @override
  Future<Object?> json(
    String method,
    String path, {
    Map<String, String>? query,
    Object? body,
    bool raw = false,
    Map<String, String> headers = const {},
  }) async {
    final offset = int.parse(query?['offset'] ?? '0');
    final fields = body is Map<String, Object?> ? body : const <String, Object?>{};
    switch ((method, path)) {
      case ('GET', '/api/me/calls'):
        return {'items': ringing, 'total': ringing.length, 'limit': 20, 'offset': 0};
      case ('GET', '/api/chat/people'):
        return {
          'items': people.skip(offset).take(int.parse(query!['limit']!)).toList(),
          'total': people.length,
          'limit': 100,
          'offset': offset,
        };
      case ('POST', '/api/chat/conversations'):
        return _direct('chat-${fields['account_id']}');
      // The first direct chat here is with somebody whose username holds the number
      case ('GET', '/api/chat/conversations'):
        return {
          'items': [_direct('chat-acc-other')],
          'total': 1,
          'limit': 5,
          'offset': 0,
        };
    }
    final chat = RegExp(r'^/api/chat/conversations/chat-(.+)/messages$').firstMatch(path);
    if (method == 'POST' && chat != null) {
      sent.add((chat[1]!, '${fields['body']}'));
      return {
        'id': '1',
        'conversation_id': 'chat-${chat[1]}',
        'author': {'kind': 'account', 'id': 'acc-me', 'account_id': 'acc-me', 'name': 'Clara', 'username': 'clara'},
        'body': fields['body'],
        'attachments': <Object?>[],
        'mentions': <Object?>[],
        'client_id': '',
        'direction': '',
        'delivery': '',
        'delivery_error': '',
        'created_at': '2026-12-07T09:00:00Z',
        'deleted': false,
      };
    }
    throw const ApiException(ApiFailure.refused, status: 404);
  }

  static Map<String, Object?> _direct(String id) => {
    'id': id,
    'kind': 'direct',
    'title': id,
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
      for (final c in ['write', 'manage', 'take', 'decline', 'transfer', 'close', 'reopen', 'delete', 'leave'])
        c: false,
    },
    'created_at': '2026-12-07T09:00:00Z',
    'updated_at': '2026-12-07T09:00:00Z',
  };

  @override
  Future<ApiResponse> raw(String method, String path, {Map<String, String>? query, ApiBody? body}) =>
      throw const ApiException(ApiFailure.network);
}

void main() {
  const party = CallParty(name: 'Jonas Weber', number: '202');

  test('a reply goes to the account behind the calling extension, past others the search finds', () async {
    final server = _Server()
      ..ringing = [_ringing(extensionId: '7', extension: '202')]
      ..people = [
        for (var i = 0; i < 120; i++) _person('acc-$i', 'desk202-$i', '${3000 + i}', '${100 + i}'),
        _person('acc-jonas', 'jonas', '202', '7'),
      ];
    expect(await sendReplyToCaller(api.NeoPbxApi(server), party, 'Back at 3.'), isTrue);
    expect(server.sent, [('acc-jonas', 'Back at 3.')]);
  });

  test('a reply goes to nobody when the caller is no colleague the person may chat with', () async {
    final colleagues = [_person('acc-other', 'clara202', '301', '9'), _person('acc-jonas', 'jonas', '202', '7')];
    // An outside caller whose number reads like the extension
    final outside = _Server()
      ..ringing = [_ringing()]
      ..people = colleagues;
    expect(await sendReplyToCaller(api.NeoPbxApi(outside), party, 'Hi'), isFalse);
    expect(outside.sent, isEmpty);

    // Two calls ring and it cannot be told which one is meant
    final both = _Server()
      ..ringing = [_ringing(), _ringing(extensionId: '7', extension: '202')]
      ..people = colleagues;
    expect(await sendReplyToCaller(api.NeoPbxApi(both), party, 'Hi'), isFalse);
    expect(both.sent, isEmpty);

    // The caller's account is not among the people
    final hidden = _Server()
      ..ringing = [_ringing(extensionId: '7', extension: '202')]
      ..people = [colleagues.first];
    expect(await sendReplyToCaller(api.NeoPbxApi(hidden), party, 'Hi'), isFalse);
    expect(hidden.sent, isEmpty);
  });

  testWidgets('the app says so when the reply was not sent', (tester) async {
    final server = _Server();
    final container = await pumpApp(
      tester,
      overrides: [
        callStateSourceProvider.overrideWith((ref) => ref.watch(mobileCallServiceProvider)),
        connectionProvider.overrideWith(
          (ref, id) async => ServerConnection(
            address: ServerAddress.parse('pbx.fernhill.example').$1!,
            cookies: CookieJar(),
            caller: server,
            openLive: () => throw UnimplementedError(),
          ),
        ),
      ],
    );
    const notSent = 'The message could not be sent.';
    expect(find.text(notSent), findsNothing);
    final reply = container.read(mobileCallServiceProvider).onReplyMessage!;
    expect(await reply('fernhill', party, 'Hi'), isFalse);
    await tester.pumpAndSettle();
    expect(find.text(notSent), findsOneWidget);
  });
}
