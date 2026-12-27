import 'dart:async';
import 'dart:io';

import 'package:call_engine/call_engine.dart' as ce;
import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/core/api/cookie_jar.dart';
import 'package:neopbx/core/api/server_address.dart';
import 'package:neopbx/core/net/websocket.dart';

/// A server that takes the connection and never answers the handshake. Once the app has given up, it
/// must have closed the connection: a server that wakes up would else keep it as the device's newest.
void main() {
  // flutter_test answers every request itself otherwise.
  setUp(() => HttpOverrides.global = null);

  const limit = Duration(milliseconds: 300);
  final ways = <String, Future<Object> Function(Uri)>{
    'an app socket': (uri) => openAppSocket(
      ServerAddress.parse('$uri', allowPlainHttp: true).$1!,
      '/ws/sip',
      authHeaders: (_, _) async => const {},
      client: HttpClient(),
      timeout: limit,
    ),
    'a browser session socket': (uri) => openServerSocket(
      ServerAddress.parse('$uri', allowPlainHttp: true).$1!,
      '/ws/sip',
      cookies: CookieJar(),
      client: HttpClient(),
      timeout: limit,
    ),
  };
  for (final MapEntry(key: name, value: open) in ways.entries) {
    test('$name without an answer in time is closed', () async {
      final server = await ServerSocket.bind(InternetAddress.loopbackIPv4, 0);
      addTearDown(server.close);
      final asked = Completer<void>();
      final closed = Completer<void>();
      server.listen((socket) {
        socket.listen(
          (_) => asked.isCompleted ? null : asked.complete(),
          onDone: closed.complete,
          onError: (Object _) => closed.complete(),
        );
      });
      await expectLater(open(Uri.parse('http://127.0.0.1:${server.port}')), throwsA(isA<TimeoutException>()));
      expect(asked.isCompleted, isTrue);
      await closed.future.timeout(const Duration(seconds: 2));
    });
  }

  test('a handshake of the call engine that opens after its time is closed', () async {
    final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
    addTearDown(() => server.close(force: true));
    final closed = Completer<int?>();
    server.listen((request) async {
      await Future<void>.delayed(limit * 2);
      // ignore: close_sinks
      final socket = await WebSocketTransformer.upgrade(request, protocolSelector: (_) => 'sip');
      socket.listen(null, onDone: () => closed.complete(socket.closeCode));
    });
    await expectLater(
      ce.IoSipSocket.connect(Uri.parse('ws://127.0.0.1:${server.port}/ws/sip'), connectTimeout: limit),
      throwsA(isA<ce.SipSocketConnectException>().having((e) => e.timedOut, 'timedOut', isTrue)),
    );
    expect(await closed.future.timeout(const Duration(seconds: 3)), 1000);
  });
}
