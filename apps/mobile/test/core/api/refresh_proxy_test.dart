import 'dart:io';
import 'dart:typed_data';

import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/core/api/api_caller.dart';
import 'package:neopbx/core/api/app_api_caller.dart';
import 'package:neopbx/core/api/app_session.dart';
import 'package:neopbx/core/api/server_address.dart';

import '../../support/memory_install_key.dart';
import '../../support/refresh_server.dart';

/// What a proxy in front of a server that is down answers: its status,
/// content type and body, as Caddy, nginx and Traefik write them.
typedef _Page = ({int status, String type, String body});

/// The renewal behind a real proxy, through the app's own HTTP client
/// (`sendHttpRequest`): while the server restarts (an update), the proxy
/// answers with its own page; the server's rule is [RefreshServer]'s.
void main() {
  late DateTime serverNow;
  late RefreshServer server;
  late MemorySpentTokenNotes notes;
  late MemoryInstallKeyStore keys;
  late AppSessionCredentials stored;
  late List<AppSignOutReason> reasons;
  late HttpServer proxy;
  _Page? down;
  var proxied = 0;

  setUp(() async {
    // The real HTTP client, not flutter_test's stand-in.
    HttpOverrides.global = null;
    serverNow = DateTime.utc(2026, 12, 12, 9);
    server = RefreshServer(() => serverNow);
    notes = MemorySpentTokenNotes();
    keys = MemoryInstallKeyStore();
    await keys.ensureKey('key-1');
    stored = server.pair();
    reasons = [];
    down = null;
    proxied = 0;
    proxy = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
    proxy.listen((request) async {
      final body = await request.fold<List<int>>([], (all, chunk) => all..addAll(chunk));
      final page = down;
      if (page != null) {
        proxied++;
        request.response
          ..statusCode = page.status
          ..headers.contentType = ContentType.parse(page.type)
          ..write(page.body);
      } else {
        final answer = await server.send(
          request.method,
          request.uri.path,
          body: ApiBody(Uint8List.fromList(body), 'application/json'),
        );
        request.response.statusCode = answer.status;
        answer.headers.forEach(request.response.headers.set);
        request.response.add(answer.body);
      }
      await request.response.close();
    });
  });
  tearDown(() => proxy.close(force: true));

  void pass(Duration d) => serverNow = serverNow.add(d);

  AppSessionManager start() {
    final address = ServerAddress.stored('http://127.0.0.1:${proxy.port}', allowPlainHttp: true)!;
    final client = HttpClient();
    addTearDown(() => client.close(force: true));
    final m = AppSessionManager(
      systemId: 'sys-1',
      address: address,
      initialSession: stored,
      keyStore: keys,
      readStored: () async => stored,
      writeStored: (next) async {
        stored = next;
        return true;
      },
      onRevoked: (reason, _) async => reasons.add(reason),
      sendRaw: (method, path, {headers, body, timeout}) => sendHttpRequest(
        client: client,
        address: address,
        method: method,
        path: path,
        headers: headers ?? const {},
        body: body,
        timeout: timeout ?? const Duration(seconds: 8),
      ),
      clock: () => serverNow,
      spentNotes: notes,
    );
    addTearDown(m.dispose);
    return m;
  }

  /// The server restarts for 60 s; the app tries to renew every 10 s.
  Future<void> restartFor60s(AppSessionManager app, _Page page) async {
    pass(const Duration(minutes: 11));
    down = page;
    for (var i = 0; i < 6; i++) {
      await expectLater(app.refresh(), throwsA(isA<ApiException>().having((e) => e.status, 'status', page.status)));
      pass(const Duration(seconds: 10));
    }
    down = null;
  }

  const nginx502 = (
    status: 502,
    type: 'text/html',
    body:
        '<html>\r\n<head><title>502 Bad Gateway</title></head>\r\n<body>\r\n'
        '<center><h1>502 Bad Gateway</h1></center>\r\n<hr><center>nginx</center>\r\n</body>\r\n</html>\r\n',
  );
  const caddy502 = (status: 502, type: 'text/plain', body: '');
  const traefik503 = (status: 503, type: 'text/plain; charset=utf-8', body: 'Service Unavailable');
  const html504 = (
    status: 504,
    type: 'text/html',
    body: '<html><head><title>504 Gateway Time-out</title></head><body>504 Gateway Time-out</body></html>',
  );

  for (final (name, page) in [
    ('Caddy\'s empty 502', caddy502),
    ('nginx\'s HTML 502', nginx502),
    ('Traefik\'s text 503', traefik503),
  ]) {
    test(
      '$name while the server restarts for 60 s: nothing reached it, the same token renews after, nobody signs in',
      () async {
        final app = start();
        final token = stored.refreshToken;
        await restartFor60s(app, page);
        expect(proxied, 6, reason: 'one request each time, no retry at once');
        expect(server.refreshes, 0);
        expect(notes.notes, isEmpty, reason: 'not arrived: no note left behind');
        final renewed = await app.refresh();
        expect(server.refreshes, 1);
        expect(renewed.refreshToken, isNot(token));
        expect(renewed.refreshToken, server.current);
        expect(reasons, isEmpty);
        expect(server.reuse, isFalse);
      },
    );
  }

  test(
    'an HTML 504 for 60 s may have reached the server: nobody signs out, the token renews once it is back (#1832)',
    () async {
      final app = start();
      pass(const Duration(minutes: 11));
      down = html504;
      await expectLater(app.refresh(), throwsA(isA<ApiException>().having((e) => e.status, 'status', 504)));
      expect(proxied, 1, reason: 'no retry at once');
      expect(notes.notes, isNotEmpty, reason: 'the note stays');
      // The proxy keeps answering 504 for the rest of the minute; nothing
      // goes out while the first request's proof may still be taken.
      for (var i = 0; i < 5; i++) {
        pass(const Duration(seconds: 10));
        await expectLater(app.refresh(), throwsA(isA<ApiException>()));
      }
      expect(proxied, 1);
      down = null;
      pass(const Duration(seconds: 30));
      final renewed = await app.refresh();
      expect(renewed.refreshToken, server.current);
      expect(stored.refreshToken, server.current);
      expect(reasons, isEmpty);
      expect(server.reuse, isFalse);
      expect(notes.notes, isEmpty);
    },
  );
}
