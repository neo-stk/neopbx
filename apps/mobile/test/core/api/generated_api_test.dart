import 'dart:convert';

import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/core/api/api_caller.dart';
import 'package:neopbx/core/api/generated/neopbx_api.g.dart';

import '../../../tool/src/api_gen.dart';
import '../../../tool/src/paths.dart';
import '../../support/files.dart';

/// Answers one canned `data` and records the request.
class _Recorder implements ApiCaller {
  _Recorder(this.data);

  final Object? data;
  final calls = <(String, String, Map<String, String>?, Object?)>[];

  @override
  Future<Object?> json(
    String method,
    String path, {
    Map<String, String>? query,
    Object? body,
    bool raw = false,
    Map<String, String> headers = const {},
  }) async {
    calls.add((method, path, query, body));
    return data;
  }

  @override
  Future<ApiResponse> raw(String method, String path, {Map<String, String>? query, ApiBody? body}) =>
      throw UnimplementedError();
}

void main() {
  final source = readText(openApiPath);
  final file = readText(apiDartPath);

  // hook/build.dart writes the client before every flutter test: a file that
  // differs is one the hook did not write.
  test('the client is exactly what the generator makes from the current openapi.json', () {
    expect(
      file,
      generateApi(source, readText(olderServersPath)),
      reason: 'run `dart run tool/gen_api.dart` in apps/mobile',
    );
  });

  // The answer as a 1.0.0 server gives it (#3068)
  test('an answer of an older server is read without the members it does not send', () async {
    final caller = _Recorder({
      'extension_id': '200',
      'mobile_number': '',
      'mobile_confirm': false,
      'custom_1_name': '',
      'custom_2_name': '',
      'profiles': <Object?>[],
      'updated_at': '2026-12-01T08:00:00.000Z',
    });
    final forwarding = await NeoPbxApi(caller).getForwarding(id: '200');
    expect(forwarding.extensionId, '200');
    expect(forwarding.hasOfficeHours, isFalse);
    expect(forwarding.officeHours, isNull);

    final contact = LookupContact.fromJson(const {
      'provider_id': '1',
      'provider_name': 'CRM',
      'id': '7',
      'name': 'Nordlicht',
      'company': 'Nordlicht Bäckerei',
      'email': '',
      'open_url': '',
      'fields': <Object?>[],
      'devices': <Object?>[],
    });
    expect(contact.numbers, isEmpty);
  });

  test('the check finds what an answer the app reads requires and the release does not send', () {
    String spec(Map<String, Object?> thing) => jsonEncode({
      'paths': {
        for (final id in ['getThing', 'getOther'])
          '/$id': {
            'get': {
              'operationId': id,
              'responses': {
                '200': {
                  'content': {
                    'application/json': {
                      'schema': {
                        'properties': {
                          'success': {'type': 'boolean'},
                          'data': {r'$ref': '#/components/schemas/${id == 'getThing' ? 'Thing' : 'Other'}'},
                        },
                      },
                    },
                  },
                },
              },
            },
          },
      },
      'components': {
        'schemas': {
          'Thing': thing,
          'Other': {...thing},
        },
      },
    });
    Map<String, Object?> object(Map<String, Object?> properties, List<String> required) => {
      'type': 'object',
      'properties': properties,
      'required': required,
    };
    const text = {'type': 'string'};
    final release = spec(
      object(
        {
          'id': text,
          'was_optional': text,
          'rows': {
            'type': 'array',
            'items': object({'id': text}, ['id']),
          },
        },
        ['id', 'rows'],
      ),
    );
    final now = spec(
      object(
        {
          'id': text,
          'was_optional': text,
          'mode': {
            'type': 'string',
            'enum': ['server', 'off'],
          },
          'may_be_null': {
            'type': ['string', 'null'],
          },
          'optional': text,
          'rows': {
            'type': 'array',
            'items': object(
              {
                'id': text,
                'count': {'type': 'integer'},
              },
              ['id', 'count'],
            ),
          },
        },
        ['id', 'was_optional', 'mode', 'may_be_null', 'rows'],
      ),
    );
    final lacked = membersOlderServersLack(now, release, (id) => id == 'getThing');
    expect(lacked, {'Thing.was_optional': '', 'Thing.mode': 'server', 'ThingRowsItem.count': 0});
    expect(membersOlderServersLack(now, now, (_) => true), isEmpty);

    // Listed, they are read; one that is not a member any more has to go
    String listed(Map<String, Object?> members) => jsonEncode({'members': members});
    expect(generateApi(now, listed(lacked)), contains("json['count'] == null ? 0 : "));
    expect(() => generateApi(now, listed({'Thing.gone': ''})), throwsStateError);
  });

  test('an operation reads its data into the typed class', () async {
    final caller = _Recorder({
      'setup_needed': false,
      'signed_in': true,
      'must_enrol': false,
      'csrf_token': 'abc',
      'password_reset': true,
      'passkey_sign_in': false,
      'setup_code_required': false,
    });
    final state = await NeoPbxApi(caller).getAuthState();
    expect(state.signedIn, isTrue);
    expect(state.csrfToken, 'abc');
    expect(caller.calls.single.$1, 'GET');
    expect(caller.calls.single.$2, '/api/auth/state');
  });

  test('path and query parameters and the body go where the description says', () async {
    final caller = _Recorder({
      'second_factor_required': true,
      'challenge': 'c1',
      'methods': ['totp', 'recovery_code'],
      'must_enrol': false,
      'user': null,
    });
    final result = await NeoPbxApi(caller).signIn(
      body: const SignInBody(username: 'e2e_owner', password: 'pw'),
    );
    expect(result.secondFactorRequired, isTrue);
    expect(result.user, isNull);
    expect(result.methods, ['totp', 'recovery_code']);
    expect(caller.calls.single.$4, {'username': 'e2e_owner', 'password': 'pw'});

    final pageCaller = _Recorder({'items': <Object?>[], 'total': 0, 'limit': 5, 'offset': 10});
    await NeoPbxApi(pageCaller).listPresence(search: '20', limit: 5, offset: 10);
    expect(pageCaller.calls.single.$3, {'search': '20', 'limit': '5', 'offset': '10'});
  });
}
