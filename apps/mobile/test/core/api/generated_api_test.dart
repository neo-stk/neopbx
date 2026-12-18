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
    expect(file, generateApi(source), reason: 'run `dart run tool/gen_api.dart` in apps/mobile');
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
