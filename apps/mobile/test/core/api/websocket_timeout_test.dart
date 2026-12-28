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

  test('a handshake of the call engine without an answer in time is closed', () async {
    final server = await ServerSocket.bind(InternetAddress.loopbackIPv4, 0);
    addTearDown(server.close);
    final closed = Completer<void>();
    server.listen((socket) => socket.listen(null, onDone: closed.complete, onError: (Object _) => closed.complete()));
    await expectLater(
      ce.IoSipSocket.connect(Uri.parse('ws://127.0.0.1:${server.port}/ws/sip'), connectTimeout: limit),
      throwsA(isA<ce.SipSocketConnectException>().having((e) => e.timedOut, 'timedOut', isTrue)),
    );
    await closed.future.timeout(const Duration(seconds: 2));
  });

  test('one that opened in time stays open', () async {
    final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
    addTearDown(() => server.close(force: true));
    server.listen((request) async {
      // ignore: close_sinks
      final socket = await WebSocketTransformer.upgrade(request, protocolSelector: (_) => 'sip');
      socket.listen(socket.add);
    });
    final socket = await ce.IoSipSocket.connect(
      Uri.parse('ws://127.0.0.1:${server.port}/ws/sip'),
      connectTimeout: const Duration(seconds: 5),
    );
    await Future<void>.delayed(limit);
    final answer = socket.messages.first;
    socket.send('still here');
    expect(await answer.timeout(const Duration(seconds: 2)), 'still here');
    await socket.close();
  });

  test('a server that takes a given-up handshake late loses it at once', () async {
    final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
    addTearDown(() => server.close(force: true));
    final over = Completer<void>();
    server.listen((request) async {
      await Future<void>.delayed(limit * 2);
      try {
        // ignore: close_sinks
        final socket = await WebSocketTransformer.upgrade(request, protocolSelector: (_) => 'sip');
        socket.listen(null, onDone: over.complete, onError: (Object _) {});
      } on Object {
        over.complete();
      }
    });
    await expectLater(
      openAppSocket(
        ServerAddress.parse('http://127.0.0.1:${server.port}', allowPlainHttp: true).$1!,
        '/ws/sip',
        protocols: const ['sip'],
        authHeaders: (_, _) async => const {},
        client: HttpClient(),
        timeout: limit,
      ),
      throwsA(isA<TimeoutException>()),
    );
    await over.future.timeout(const Duration(seconds: 3));
  });
}
