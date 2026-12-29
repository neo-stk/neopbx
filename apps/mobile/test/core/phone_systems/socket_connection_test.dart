import 'dart:convert';
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/core/api/app_session.dart';
import 'package:neopbx/core/api/server_address.dart';
import 'package:neopbx/core/phone_systems/connection.dart';

import '../../support/memory_install_key.dart';

/// A connection kept from a request can lead nowhere after a change of the
/// network, and nothing tells before a time limit (#3336).
void main() {
  setUp(() => HttpOverrides.global = null);

  test('the sockets for calls and live events never take a connection kept from a request', () async {
    final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
    addTearDown(() => server.close(force: true));
    final requests = <int>[];
    final sockets = <int>[];
    server.listen((request) async {
      final from = request.connectionInfo!.remotePort;
      if (WebSocketTransformer.isUpgradeRequest(request)) {
        sockets.add(from);
        // ignore: close_sinks
        final socket = await WebSocketTransformer.upgrade(
          request,
          protocolSelector: request.headers['sec-websocket-protocol'] == null ? null : (_) => 'sip',
        );
        socket.listen((_) {});
        return;
      }
      requests.add(from);
      request.response
        ..headers.contentType = ContentType.json
        ..write(jsonEncode({'success': true, 'data': <String, Object?>{}}));
      await request.response.close();
    });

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
    final connection = HttpConnectionFactory().connectApp(
      systemId: 'fernhill',
      address: ServerAddress.parse('http://127.0.0.1:${server.port}', allowPlainHttp: true).$1!,
      session: session,
      keyStore: keys,
      readStored: () async => session,
      writeStored: (_) async => true,
      onRevoked: (_, _) async => fail('the sign-in stays'),
      lock: MemorySessionRefreshLock(),
    );
    addTearDown(() => connection.close(force: true));

    Future<void> ask() => connection.caller.json('GET', '/api/health');
    await ask();
    await ask();
    expect(requests.toSet(), hasLength(1), reason: 'requests share a connection, or this would prove nothing');
    // ignore: close_sinks
    final sip = await connection.openSipSocket(deviceId: '1');
    expect(sip.protocol, 'sip');
    expect(sockets.single, isNot(requests.first));
    // The kept connection is still there for the next request
    await ask();
    expect(requests.toSet(), hasLength(1));
    // And the socket stays open without the client that opened it
    await Future<void>.delayed(const Duration(milliseconds: 200));
    expect(sip.readyState, WebSocket.open);
  });
}
