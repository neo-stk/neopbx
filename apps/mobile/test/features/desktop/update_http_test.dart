import 'dart:convert';
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/features/desktop/updates/update_providers.dart';

/// The updater's HTTP side against a real server on this computer (a widget
/// test's binding would answer every request itself, so this file has none).
void main() {
  group('the HTTP side', () {
    late HttpServer server;
    late Uri base;

    setUp(() async {
      server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      base = Uri.parse('http://127.0.0.1:${server.port}');
      server.listen((req) async {
        switch (req.uri.path) {
          case '/ok':
            req.response.write('fine');
          case '/hop':
            req.response
              ..statusCode = 302
              ..headers.set('location', '/ok');
          case '/elsewhere/x':
            // Answers fine: only the check keeps the updater from it.
            req.response.write('fine');
          case '/away':
            req.response
              ..statusCode = 302
              ..headers.set('location', '/elsewhere/x');
          case '/big':
            req.response.add(List.filled(4096, 1));
          case '/slow':
            req.response.write('a');
            await req.response.flush();
            await Future<void>.delayed(const Duration(seconds: 2));
          default:
            req.response.statusCode = 404;
        }
        await req.response.close();
      });
    });
    tearDown(() => server.close(force: true));

    // The test binding answers every HttpClient with 400; this one is real.
    UpdateHttp http({Duration deadline = const Duration(seconds: 5)}) => HttpOverrides.runWithHttpOverrides(
      () => UpdateHttp(
        // Stands in for https and GitHub's hosts: this server, outside /elsewhere.
        allowed: (u) => u.host == '127.0.0.1' && !u.path.startsWith('/elsewhere'),
        bodyDeadline: deadline,
      ),
      _RealHttp(),
    );

    test('every redirect is checked; answers are capped and timed', () async {
      final h = http();
      addTearDown(() => h.client.close(force: true));
      expect(utf8.decode(await h.get(base.resolve('/hop'), 100)), 'fine');
      expect(utf8.decode(await h.get(base.resolve('/elsewhere/x').replace(path: '/ok'), 100)), 'fine');
      await expectLater(
        h.get(base.resolve('/away'), 100),
        throwsA(isA<HttpException>().having((e) => e.message, 'message', contains('not fetched'))),
      );
      await expectLater(h.get(base.resolve('/big'), 100), throwsA(isA<HttpException>()));
      await expectLater(h.get(base.resolve('/nope'), 100), throwsA(isA<HttpException>()));
      final slow = http(deadline: const Duration(milliseconds: 300));
      addTearDown(() => slow.client.close(force: true));
      await expectLater(slow.get(base.resolve('/slow'), 100), throwsA(isA<HttpException>()));
    });
  });
}

class _RealHttp extends HttpOverrides {}
