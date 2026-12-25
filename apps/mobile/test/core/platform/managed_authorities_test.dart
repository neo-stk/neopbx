import 'dart:async';
import 'dart:io';

import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/core/api/api_caller.dart';
import 'package:neopbx/core/api/certificate_problem.dart';
import 'package:neopbx/core/api/cookie_jar.dart';
import 'package:neopbx/core/api/http_api_caller.dart';
import 'package:neopbx/core/api/server_address.dart';
import 'package:neopbx/core/net/websocket.dart';
import 'package:neopbx/core/platform/managed_authorities.dart';

const _channel = ManagedAuthorities.defaultChannel;

/// A server at 127.0.0.1 with one of the certificates of
/// packages/sip_core/native/test/trust-ca.sh.
Future<ServerAddress> _server(String pem) async {
  final server = await HttpServer.bindSecure(
    InternetAddress.loopbackIPv4,
    0,
    SecurityContext()
      ..useCertificateChain(pem)
      ..usePrivateKey(pem),
  );
  server.listen((r) async {
    if (WebSocketTransformer.isUpgradeRequest(r)) {
      await (await WebSocketTransformer.upgrade(r)).close();
      return;
    }
    // One connection a request, so each request is a new handshake
    r.response.headers.persistentConnection = false;
    r.response.headers.contentType = ContentType.json;
    r.response.write('{"success":true,"data":{}}');
    await r.response.close();
  });
  addTearDown(() => server.close(force: true));
  return ServerAddress.parse('https://127.0.0.1:${server.port}').$1!;
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  // The binding answers every request with 400 otherwise
  HttpOverrides.global = null;
  final messenger = TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
  late Directory dir;
  late String root;
  var entered = <String>[];
  Completer<void>? held;

  setUpAll(() async {
    dir = Directory.systemTemp.createTempSync('neopbx-managed');
    final made = await Process.run('bash', ['packages/sip_core/native/test/trust-ca.sh', dir.path]);
    expect(made.exitCode, 0, reason: '${made.stderr}');
    root = File('${dir.path}/ca.pem').readAsStringSync();
  });
  tearDownAll(() => dir.deleteSync(recursive: true));

  setUp(() {
    entered = [];
    held = null;
    managedAuthorities = ManagedAuthorities(supported: true);
    messenger.setMockMethodCallHandler(_channel, (call) async {
      await held?.future;
      return {
        'pem': entered,
        'notes': [for (final (i, _) in entered.indexed) 'certificate ${i + 1} trusted'],
      };
    });
  });
  tearDown(() {
    managedAuthorities = ManagedAuthorities();
    messenger.setMockMethodCallHandler(_channel, null);
  });

  Future<void> change(List<String> pem) async {
    entered = pem;
    await messenger.handlePlatformMessage(
      _channel.name,
      _channel.codec.encodeMethodCall(const MethodCall('changed')),
      (_) {},
    );
  }

  Matcher refusedFor(CertificateProblem problem) =>
      throwsA(isA<ApiException>().having((e) => e.certificate, 'certificate', problem));

  test('an authority of the management counts from the next connection on, and no more once it is gone', () async {
    final address = await _server('${dir.path}/server.pem');
    // The one client of a signed-in phone system
    final caller = HttpApiCaller(address: address, cookies: CookieJar());
    Future<void> socket() async => (await openServerSocket(address, '/ws/sip', cookies: CookieJar())).close();

    await expectLater(caller.json('GET', '/api/health'), refusedFor(CertificateProblem.authority));
    await expectLater(socket(), throwsA(isA<TlsException>()));
    await change([root]);
    await caller.json('GET', '/api/health');
    await socket();
    expect(managedAuthorities.notes, ['certificate 1 trusted']);
    await change([]);
    await expectLater(caller.json('GET', '/api/health'), refusedFor(CertificateProblem.authority));
    await expectLater(socket(), throwsA(isA<TlsException>()));
  });

  test('its certificates for another name and from another time stay refused', () async {
    entered = [root];
    for (final (pem, problem) in [('wrong-name', CertificateProblem.name), ('expired', CertificateProblem.expired)]) {
      final caller = HttpApiCaller(address: await _server('${dir.path}/$pem.pem'), cookies: CookieJar());
      await expectLater(caller.json('GET', '/api/health'), refusedFor(problem), reason: pem);
    }
  });

  test('a certificate the TLS library refuses takes nothing from the others', () async {
    entered = ['-----BEGIN CERTIFICATE-----\nAAAA\n-----END CERTIFICATE-----\n', root];
    final caller = HttpApiCaller(address: await _server('${dir.path}/server.pem'), cookies: CookieJar());
    await caller.json('GET', '/api/health');
    expect(managedAuthorities.notes.last, contains('ignored'));
  });

  test('only the first connection waits for it, and not long', () async {
    held = Completer<void>();
    final wait = Stopwatch()..start();
    expect(await managedAuthorities.context(), isNull);
    expect(wait.elapsed, lessThan(ManagedAuthorities.firstLook * 3));
    // The next ones do not wait for the same look again
    wait.reset();
    for (var i = 0; i < 5; i++) {
      expect(await managedAuthorities.context(), isNull);
    }
    expect(wait.elapsed, lessThan(const Duration(milliseconds: 200)));
    entered = [root];
    held!.complete();
    await pumpEventQueue();
    expect(await managedAuthorities.context(), isNotNull);
    // A look that hangs later holds nobody up
    held = Completer<void>();
    await change([]).timeout(const Duration(milliseconds: 200), onTimeout: () {});
    wait.reset();
    expect(await managedAuthorities.context(), isNotNull);
    expect(wait.elapsed, lessThan(const Duration(milliseconds: 200)));
    held!.complete();
  });

  test('other systems keep to their own store', () async {
    managedAuthorities = ManagedAuthorities(supported: false);
    entered = [root];
    final caller = HttpApiCaller(address: await _server('${dir.path}/server.pem'), cookies: CookieJar());
    await expectLater(caller.json('GET', '/api/health'), refusedFor(CertificateProblem.authority));
  });
}
