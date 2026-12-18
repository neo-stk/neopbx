import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/core/api/api_caller.dart';
import 'package:neopbx/core/api/cookie_jar.dart';
import 'package:neopbx/core/api/server_address.dart';
import 'package:neopbx/core/phone_systems/connection.dart';
import 'package:neopbx/features/contacts/contacts_models.dart';
import 'package:neopbx/features/contacts/contacts_repository.dart';

class _StubCaller implements ApiCaller {
  _StubCaller(this._handler);

  final Future<Object?> Function(String method, String path, Map<String, String>? query) _handler;
  final calls = <(String, String, Map<String, String>?)>[];

  @override
  Future<Object?> json(
    String method,
    String path, {
    Map<String, String>? query,
    Object? body,
    bool raw = false,
    Map<String, String> headers = const {},
  }) {
    calls.add((method, path, query));
    return _handler(method, path, query);
  }

  @override
  Future<ApiResponse> raw(String method, String path, {Map<String, String>? query, Object? body}) =>
      throw UnimplementedError();
}

ServerConnection _conn(_StubCaller caller) => ServerConnection(
  address: ServerAddress.parse('pbx.fernhill.example').$1!,
  cookies: CookieJar(),
  caller: caller,
  openLive: () => throw UnimplementedError(),
);

Map<String, Object?> _entryJson({
  required String id,
  required String scope,
  String firstName = '',
  String lastName = '',
  String company = '',
  String email = '',
  String displayName = '',
  List<Map<String, Object?>> numbers = const [],
}) => {
  'id': id,
  'scope': scope,
  'first_name': firstName,
  'last_name': lastName,
  'company': company,
  'email': email,
  'numbers': numbers,
  'display_name': displayName,
  'can_edit': false,
  'created_at': '2026-12-07T08:00:00.000Z',
  'updated_at': '2026-12-07T08:00:00.000Z',
};

void main() {
  test('ServerContactsRepository queries company and personal scopes on /api/phonebook', () async {
    final caller = _StubCaller((method, path, query) async {
      expect(method, 'GET');
      if (path == '/api/phonebook' && query?['scope'] == 'company') {
        return {
          'items': [
            _entryJson(
              id: '11',
              scope: 'company',
              company: 'Nordlicht Bäckerei',
              displayName: 'Nordlicht Bäckerei',
              email: 'post@nordlicht.example',
              numbers: [
                {'kind': 'work', 'number': '+493023125417'},
                {'kind': 'fax', 'number': '+493023125419'},
              ],
            ),
          ],
          'total': 1,
          'limit': 200,
          'offset': 0,
        };
      }
      if (path == '/api/phonebook' && query?['scope'] == 'personal') {
        return {
          'items': [
            _entryJson(
              id: '22',
              scope: 'personal',
              firstName: 'Greta',
              lastName: 'Hansen',
              displayName: 'Greta Hansen',
              numbers: [
                {'kind': 'mobile', 'number': '+493023125420'},
              ],
            ),
          ],
          'total': 1,
          'limit': 200,
          'offset': 0,
        };
      }
      fail('unexpected $method $path $query');
    });

    final repo = ServerContactsRepository(connection: _conn(caller));
    final snap = await repo.loadPhonebook(search: 'nord');
    expect(snap.company, hasLength(1));
    expect(snap.company.first.name, 'Nordlicht Bäckerei');
    expect(snap.company.first.origin, ContactOrigin.company);
    expect(snap.company.first.primaryCallableNumber?.number, '+493023125417');
    expect(snap.personal, hasLength(1));
    expect(snap.personal.first.name, 'Greta Hansen');
    expect(snap.personal.first.origin, ContactOrigin.personal);
    expect(caller.calls.where((c) => c.$2 == '/api/phonebook' && c.$3?['search'] == 'nord'), hasLength(2));
  });

  test('ServerContactsRepository still loads personal book when company book answers 403', () async {
    final caller = _StubCaller((method, path, query) async {
      if (query?['scope'] == 'company') {
        throw const ApiException(ApiFailure.refused, status: 403, code: 'forbidden', message: 'Not allowed.');
      }
      return {
        'items': [
          _entryJson(
            id: '22',
            scope: 'personal',
            displayName: 'Greta Hansen',
            numbers: [
              {'kind': 'mobile', 'number': '+493023125420'},
            ],
          ),
        ],
        'total': 1,
        'limit': 200,
        'offset': 0,
      };
    });

    final repo = ServerContactsRepository(connection: _conn(caller));
    final snap = await repo.loadPhonebook();
    expect(snap.company, isEmpty);
    expect(snap.personal, hasLength(1));
    expect(snap.personal.first.name, 'Greta Hansen');
  });

  test('ServerContactsRepository fetches one entry via GET /api/phonebook/{id} and maps 404 to null', () async {
    final caller = _StubCaller((method, path, query) async {
      if (path == '/api/phonebook/11') {
        return _entryJson(
          id: '11',
          scope: 'company',
          displayName: 'Nordlicht Bäckerei',
          numbers: [
            {'kind': 'work', 'number': '+493023125417'},
          ],
        );
      }
      throw const ApiException(ApiFailure.refused, status: 404, code: 'not_found', message: 'Not found.');
    });

    final repo = ServerContactsRepository(connection: _conn(caller));
    final found = await repo.getPhonebookEntry('pb:11');
    expect(found?.name, 'Nordlicht Bäckerei');
    expect(await repo.getPhonebookEntry('pb:999'), isNull);
  });
}
