import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/core/api/api_caller.dart';
import 'package:neopbx/core/api/app_session.dart';
import 'package:neopbx/core/api/certificate_problem.dart';
import 'package:neopbx/core/api/http_api_caller.dart';
import 'package:neopbx/core/api/server_address.dart';
import 'package:neopbx/core/net/websocket.dart';
import 'package:neopbx/core/phone_systems/connection.dart';

import '../../support/memory_install_key.dart';

/// A server whose certificate, for [names], comes from an authority nobody
/// knows. It fails the test when a request reaches it.
Future<ServerAddress> _server(String names) async {
  final dir = Directory.systemTemp.createTempSync('neopbx-certificate');
  addTearDown(() => dir.deleteSync(recursive: true));
  final made = await Process.run('openssl', [
    'req', '-x509', '-newkey', 'rsa:2048', '-nodes', '-days', '2', '-subj', '/CN=test', //
    '-addext', 'subjectAltName=$names', '-keyout', '${dir.path}/key.pem', '-out', '${dir.path}/cert.pem',
  ]);
  expect(made.exitCode, 0, reason: 'openssl makes the test certificate: ${made.stderr}');
  final server = await HttpServer.bindSecure(
    InternetAddress.loopbackIPv4,
    0,
    SecurityContext()
      ..useCertificateChain('${dir.path}/cert.pem')
      ..usePrivateKey('${dir.path}/key.pem'),
  );
  var requests = 0;
  server.listen((r) {
    requests++;
    r.response.close();
  });
  addTearDown(() async {
    await server.close(force: true);
    expect(requests, 0, reason: 'no request, and so no token, reaches the server');
  });
  return ServerAddress.parse('https://127.0.0.1:${server.port}').$1!;
}

/// Why the app's secure WebSocket was refused by a server for [names].
Future<CertificateProblem?> _refusal(String names, {DateTime? now}) async {
  final client = secureHttpClient();
  addTearDown(() => client.close(force: true));
  try {
    await openAppSocket(await _server(names), '/ws/sip', authHeaders: (_, _) async => const {}, client: client);
  } on TlsException catch (e) {
    return certificateProblem(e, client, '127.0.0.1', now: now);
  }
  fail('the socket opened');
}

void main() {
  final skip = _hasOpenssl() ? false : 'needs openssl';
  // flutter_test answers every request itself otherwise.
  setUp(() => HttpOverrides.global = null);

  test('a certificate of an unknown authority is refused as such', skip: skip, () async {
    expect(await _refusal('IP:127.0.0.1,DNS:pbx.example.com'), CertificateProblem.authority);
  });

  test('a certificate of another server is refused as such', skip: skip, () async {
    expect(await _refusal('IP:127.0.0.2,DNS:other.example.com'), CertificateProblem.name);
  });

  test('a certificate that ran out or is not valid yet is refused as such', skip: skip, () async {
    final now = DateTime.now();
    expect(await _refusal('IP:127.0.0.1', now: now.add(const Duration(days: 3))), CertificateProblem.expired);
    expect(await _refusal('IP:127.0.0.1', now: now.subtract(const Duration(days: 1))), CertificateProblem.expired);
  });

  test('calls and live events say why the certificate was refused', skip: skip, () async {
    final now = DateTime.now().toUtc();
    final keys = MemoryInstallKeyStore();
    await keys.ensureKey('key-1');
    final session = AppSessionCredentials(
      sessionId: 'session-1',
      keyId: 'key-1',
      accessToken: 'access-1',
      refreshToken: 'refresh-1',
      accessExpiresAt: now.add(const Duration(minutes: 10)),
      refreshExpiresAt: now.add(const Duration(days: 30)),
    );
    final blocks = <AppReachabilityBlock?>[];
    final connection = HttpConnectionFactory().connectApp(
      systemId: 'fernhill',
      address: await _server('IP:127.0.0.1'),
      session: session,
      keyStore: keys,
      readStored: () async => session,
      writeStored: (_) async => true,
      onRevoked: (_, _) async => fail('the sign-in stays'),
      onReachabilityChanged: blocks.add,
      lock: MemorySessionRefreshLock(),
    );
    addTearDown(() => connection.close(force: true));
    await expectLater(
      connection.openSipSocket(deviceId: '1'),
      throwsA(isA<ApiException>().having((e) => e.certificate, 'certificate', CertificateProblem.authority)),
    );
    expect(blocks, [const AppReachabilityBlock.certificateRefused(CertificateProblem.authority)]);
  });

  test('a handshake that fails without a certificate names none', () async {
    final client = secureHttpClient();
    addTearDown(client.close);
    expect(
      certificateProblem(const HandshakeException('Connection terminated during handshake'), client, 'x.example.com'),
      isNull,
    );
  });
}

bool _hasOpenssl() {
  try {
    return Process.runSync('openssl', ['version']).exitCode == 0;
  } on ProcessException {
    return false;
  }
}
