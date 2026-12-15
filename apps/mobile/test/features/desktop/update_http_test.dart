import 'dart:convert';
import 'dart:io';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/features/desktop/updates/update_providers.dart';

/// The updater's HTTP side against a real server on this computer (a widget
/// test's binding would answer every request itself, so this file has none).
void main() {
  group('the HTTP side', () {
    late HttpServer server;
    late Uri base;
    late List<String?> listAsked;

    setUp(() async {
      listAsked = [];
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
          case '/list':
            listAsked.add(req.headers.value('if-none-match'));
            if (req.headers.value('if-none-match') == '"v1"') {
              req.response.statusCode = 304;
            } else {
              req.response
                ..headers.set('etag', '"v1"')
                ..write('releases');
            }
          case '/endless-error':
            // An error whose body never ends: the updater reads a little of it and goes
            req.response.statusCode = 500;
            for (var i = 0; i < 400; i++) {
              req.response.add(List.filled(1024, 1));
              await req.response.flush();
              await Future<void>.delayed(const Duration(milliseconds: 20));
            }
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

    // P155a (8): the list is asked again with the ETag of its last answer, and a 304 gives that answer
    test('the release list is asked with its saved ETag, and a 304 answers with the saved list', () async {
      final h = http();
      addTearDown(() => h.client.close(force: true));
      expect(utf8.decode(await h.get(base.resolve('/list'), 100)), 'releases');
      expect(utf8.decode(await h.get(base.resolve('/list'), 100)), 'releases');
      expect(listAsked, [null, '"v1"']);
    });

    // F7: an error's body is read with a cap and a deadline, so a server that never ends one cannot hold
    // the check (and every later one) open
    test('an error whose body never ends gives up within seconds', () async {
      final h = http();
      addTearDown(() => h.client.close(force: true));
      final watch = Stopwatch()..start();
      await expectLater(h.get(base.resolve('/endless-error'), 100), throwsA(isA<HttpException>()));
      expect(watch.elapsed, lessThan(const Duration(seconds: 5)));
    });
  });

  test("macOS' proxy for https from scutil", () {
    const on = """<dictionary> {
  HTTPEnable : 0
  HTTPSEnable : 1
  HTTPSPort : 3128
  HTTPSProxy : proxy.example
}""";
    expect(macProxy(on), 'proxy.example:3128');
    expect(macProxy(on.replaceAll('HTTPSEnable : 1', 'HTTPSEnable : 0')), isNull);
    expect(macProxy(on.replaceAll('proxy.example', '2001:db8::1')), '[2001:db8::1]:3128');
    expect(macProxy(on.replaceAll('proxy.example', 'proxy.example;rm')), isNull);
    expect(macProxy('<dictionary> {\n}'), isNull);
  });

  test('the checks are spread over the time given, never beyond it', () {
    final c = ProviderContainer();
    addTearDown(c.dispose);
    final spread = c.read(updateSpreadProvider);
    final waits = [for (var i = 0; i < 200; i++) spread(const Duration(minutes: 30))];
    expect(waits.every((w) => w >= Duration.zero && w <= const Duration(minutes: 30)), isTrue);
    expect(waits.toSet().length, greaterThan(100), reason: 'spread, not all the same');
  });
}

class _RealHttp extends HttpOverrides {}
