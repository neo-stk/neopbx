import 'dart:async';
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
  late List<int> requests;
  late List<int> sockets;
  late List<String> paths;
  late List<WebSocket> open;
  late ServerConnection connection;

  /// Holds the answers to requests, when set.
  Completer<void>? hold;

  setUp(() async {
    HttpOverrides.global = null;
    hold = null;
    final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
    addTearDown(() => server.close(force: true));
    requests = [];
    sockets = [];
    paths = [];
    open = [];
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
        open.add(socket);
        return;
      }
      requests.add(from);
      paths.add(request.uri.path);
      await hold?.future;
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
    connection = HttpConnectionFactory().connectApp(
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
  });

  Future<void> ask() => connection.caller.json('GET', '/api/health');

  test('the sockets for calls and live events never take a connection kept from a request', () async {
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

  test('on another network a request never takes a connection of the one before', () async {
    await ask();
    connection.networkChanged();
    await ask();
    expect(requests, hasLength(2));
    expect(requests.last, isNot(requests.first));
    await ask();
    expect(requests.last, requests[1], reason: 'the new one is kept again');
  });

  test('a request on its way when the network changes still gets its answer', () async {
    hold = Completer<void>();
    final answer = ask();
    while (requests.isEmpty) {
      await Future<void>.delayed(const Duration(milliseconds: 5));
    }
    connection.networkChanged();
    hold!.complete();
    await answer;
  });

  Future<void> until(bool Function() there) async {
    final limit = DateTime.now().add(const Duration(seconds: 2));
    while (!there() && DateTime.now().isBefore(limit)) {
      await Future<void>.delayed(const Duration(milliseconds: 5));
    }
  }

  test('what calls need waits for no page, and on another network no page waits (#3486)', () async {
    hold = Completer<void>();
    final all = [for (var i = 0; i < 8; i++) connection.caller.json('GET', '/api/page/$i')];
    await until(() => paths.length == 6);
    const calls = ['/api/me/devices', '/api/me/calls', '/api/phonebook/lookup'];
    all.addAll([for (final path in calls) connection.caller.json('GET', path)]);
    await until(() => paths.length == 9);
    expect(paths.skip(6), unorderedEquals(calls));
    connection.networkChanged();
    await until(() => paths.length == 11);
    expect(paths.skip(9), unorderedEquals(['/api/page/6', '/api/page/7']));
    hold!.complete();
    await Future.wait(all);
  });

  test('a live event or another network ends the sharing of reads that run (#3486)', () async {
    hold = Completer<void>();
    final all = <Future<Object?>>[];
    Future<void> read(int sent) async {
      all.add(connection.reads.json('GET', '/api/presence'));
      await until(() => paths.where((p) => p == '/api/presence').length == sent);
      await Future<void>.delayed(const Duration(milliseconds: 30));
      expect(paths.where((p) => p == '/api/presence'), hasLength(sent));
    }

    final event = Completer<void>();
    final events = connection.liveEvents().messages.listen((_) => event.complete());
    addTearDown(events.cancel);
    connection.acquireLiveEvents();
    await until(() => open.isNotEmpty);
    await read(1);
    await read(1);
    open.single.add(jsonEncode({'type': 'presence.updated'}));
    await event.future;
    await read(2);
    await read(2);
    connection.networkChanged();
    await read(3);
    hold!.complete();
    await Future.wait(all);
  });

  test('a closed connection stays closed when the network changes', () async {
    connection
      ..close()
      ..networkChanged();
    await expectLater(ask(), throwsA(anything));
    expect(requests, isEmpty);
  });
}
