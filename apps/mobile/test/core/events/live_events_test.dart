import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/core/api/api_caller.dart';
import 'package:neopbx/core/api/cookie_jar.dart';
import 'package:neopbx/core/api/http_api_caller.dart';
import 'package:neopbx/core/api/server_address.dart';
import 'package:neopbx/core/events/live_events.dart';
import 'package:neopbx/core/net/websocket.dart';
import 'package:neopbx/core/phone_systems/connection.dart';
import 'package:neopbx/features/chat/chat_repository.dart';

/// A server for /ws/console-events whose answer each test sets.
class _Sockets {
  late HttpServer server;
  late ServerAddress address;
  final opened = <WebSocket>[];
  final cookies = <String?>[];
  final origins = <String?>[];
  int refuseWith = 0;

  Future<void> start() async {
    server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
    address = ServerAddress.parse('http://127.0.0.1:${server.port}', allowPlainHttp: true).$1!;
    server.listen((r) async {
      cookies.add(r.headers.value(HttpHeaders.cookieHeader));
      origins.add(r.headers.value('Origin'));
      if (refuseWith != 0) {
        r.response.statusCode = refuseWith;
        await r.response.close();
        return;
      }
      opened.add(await WebSocketTransformer.upgrade(r));
    });
  }

  LiveSocketOpener opener(CookieJar jar) =>
      () => openServerSocket(address, '/ws/console-events', cookies: jar);
}

/// Holds every request until the test ends it.
class _LostCaller implements ApiCaller {
  final asked = <Completer<Object?>>[];

  @override
  Future<Object?> json(
    String method,
    String path, {
    Map<String, String>? query,
    Object? body,
    bool raw = false,
    Map<String, String> headers = const {},
  }) {
    asked.add(Completer());
    return asked.last.future;
  }

  @override
  Future<ApiResponse> raw(String method, String path, {Map<String, String>? query, ApiBody? body}) =>
      throw UnimplementedError();
}

void main() {
  late _Sockets sockets;
  setUp(() async {
    HttpOverrides.global = null;
    sockets = _Sockets();
    await sockets.start();
  });
  tearDown(() => sockets.server.close(force: true));

  test('opens with the session cookie and the server origin, and splits batches', () async {
    final live = LiveEventSocket(sockets.opener(CookieJar({'neopbx.sid': 'abc'})));
    final got = <String>[];
    live.messages.listen((m) => got.add(m.type));
    live.start();
    await _until(() => sockets.opened.length == 1 && live.state.status == LiveStatus.open);
    expect(sockets.cookies.single, 'neopbx.sid=abc');
    expect(sockets.origins.single, sockets.address.origin);
    sockets.opened.single
      ..add(
        jsonEncode({
          'type': 'call.ringing',
          'at': '2026-12-05T09:14:03.120Z',
          'call': {'id': '1'},
        }),
      )
      ..add(
        jsonEncode({
          'type': 'batch',
          'events': [
            {
              'type': 'extension.presence',
              'extension': {'id': '6'},
            },
            {
              'type': 'call.ended',
              'call': {'id': '1'},
            },
          ],
        }),
      )
      ..add(jsonEncode({'type': 'resync'}))
      ..add('not json');
    await _until(() => got.length >= 4);
    expect(got, ['call.ringing', 'extension.presence', 'call.ended', LiveMessage.resync]);
    expect(live.state.status, LiveStatus.open);
    await live.dispose();
  });

  test('a lost socket is opened again after the pause', () async {
    final attempts = <int>[];
    final live = LiveEventSocket(
      sockets.opener(CookieJar()),
      backoff: (n) {
        attempts.add(n);
        return const Duration(milliseconds: 20);
      },
    );
    live.start();
    await _until(() => sockets.opened.length == 1 && live.state.status == LiveStatus.open);
    await sockets.opened.first.close(1011);
    await _until(() => sockets.opened.length == 2 && live.state.status == LiveStatus.open);
    expect(attempts, [1]);
    expect(live.state.status, LiveStatus.open);
    await live.dispose();
  });

  test('reconnect finishes transition to open even when client handshake resolves after server accept', () async {
    final baseOpener = sockets.opener(CookieJar());
    var opens = 0;
    final live = LiveEventSocket(() async {
      final ws = await baseOpener();
      if (++opens == 2) {
        // Delay client-side resolution so sockets.opened.length == 2 is visible
        // while LiveEventSocket is still in LiveStatus.connecting.
        await Future<void>.delayed(const Duration(milliseconds: 30));
      }
      return ws;
    }, backoff: (_) => const Duration(milliseconds: 10));
    live.start();
    await _until(() => sockets.opened.length == 1 && live.state.status == LiveStatus.open);
    await sockets.opened.first.close(1011);
    await _until(() => sockets.opened.length == 2 && live.state.status == LiveStatus.open);
    expect(live.state.status, LiveStatus.open);
    await live.dispose();
  });

  test('a close with 1008 means the session ended: no more tries', () async {
    final live = LiveEventSocket(sockets.opener(CookieJar()), backoff: (_) => const Duration(milliseconds: 10));
    live.start();
    await _until(() => sockets.opened.length == 1 && live.state.status == LiveStatus.open);
    await sockets.opened.first.close(1008, 'session ended');
    await _until(() => live.state.status == LiveStatus.signedOut);
    await Future<void>.delayed(const Duration(milliseconds: 100));
    expect(sockets.opened, hasLength(1));
    await live.dispose();
  });

  test('401 at the handshake is signed out, 503 is tried again', () async {
    sockets.refuseWith = 401;
    final out = LiveEventSocket(sockets.opener(CookieJar()), backoff: (_) => const Duration(milliseconds: 10));
    out.start();
    await _until(() => out.state.status == LiveStatus.signedOut);
    await out.dispose();

    sockets.refuseWith = 503;
    final later = LiveEventSocket(sockets.opener(CookieJar()), backoff: (_) => const Duration(milliseconds: 10));
    later.start();
    await _until(() => later.state.status == LiveStatus.waiting);
    sockets.refuseWith = 0;
    await _until(() => sockets.opened.length == 1 && later.state.status == LiveStatus.open);
    await later.dispose();
  });

  test('emits a resync on the first open after a failed attempt', () async {
    sockets.refuseWith = 502;
    final live = LiveEventSocket(sockets.opener(CookieJar()), backoff: (_) => const Duration(milliseconds: 20));
    addTearDown(live.dispose);
    final got = <String>[];
    live.messages.listen((m) => got.add(m.type));
    live.start();
    await _until(() => live.state.status == LiveStatus.waiting);
    sockets.refuseWith = 0;
    await _until(() => got.isNotEmpty);
    expect(got, [LiveMessage.resync]);
  });

  group('an app that rests (#3235)', () {
    late DateTime now;
    late LiveEventSocket live;
    late List<List<bool>> said;
    setUp(() {
      now = DateTime.utc(2026, 12, 29, 23);
      said = [];
      live = LiveEventSocket(
        () async {
          final socket = await sockets.opener(CookieJar())();
          await _until(() => sockets.opened.length > said.length);
          final heard = <bool>[];
          said.add(heard);
          sockets.opened.last.listen((data) {
            final said = jsonDecode(data as String) as Map<String, Object?>;
            if (said['type'] == 'rest') heard.add(said['on']! as bool);
          });
          return socket;
        },
        backoff: (_) => const Duration(milliseconds: 5),
        now: () => now,
      );
      addTearDown(live.dispose);
      live.start();
    });
    Future<void> cutAfter(Duration quiet, [int? code]) async {
      now = now.add(quiet);
      final before = said.length;
      await sockets.opened.last.close(code);
      await _until(() => said.length > before && live.state.status == LiveStatus.open);
      await Future<void>.delayed(const Duration(milliseconds: 30));
    }

    test('tells the server, also on the next socket, and when it no longer does', () async {
      await _until(() => live.state.status == LiveStatus.open);
      live
        ..rest(true)
        ..rest(true);
      await _until(() => said.single.isNotEmpty);
      await cutAfter(const Duration(hours: 1));
      live.rest(false);
      await _until(() => said.last.length == 2);
      expect(said, [
        [true],
        [true, false],
      ]);
    });

    test('loads what the server held back once somebody opens the app, a call alone does not', () async {
      final got = <String>[];
      live.messages.listen((m) => got.add(m.type));
      await _until(() => live.state.status == LiveStatus.open);
      live
        ..shown = false
        ..rest(true);
      const held = '{"type":"batch","events":[{"type":"resync","held":true},{"type":"chat.message"}]}';
      live.rest(false);
      sockets.opened.last.add(held);
      await _until(() => got.isNotEmpty);
      expect(got, ['chat.message'], reason: 'a call ended the rest, nobody sees the lists');
      live.shown = true;
      await _until(() => got.length == 2);
      expect(got.last, LiveMessage.resync);
      live.shown = false;
      live.shown = true;
      sockets.opened.last.add(held);
      await _until(() => got.length == 4);
      expect(got.sublist(2), [LiveMessage.resync, 'chat.message']);
      live.shown = false;
      sockets.opened.last.add('{"type":"resync"}');
      await _until(() => got.length == 5);
    });

    test('that no longer does while its socket is made anew says so on the new one', () async {
      await _until(() => live.state.status == LiveStatus.open);
      live.rest(true);
      await _until(() => said.single.isNotEmpty);
      await sockets.opened.last.close();
      await _until(() => live.state.status == LiveStatus.waiting);
      live.rest(false);
      await _until(() => said.length == 2 && said.last.isNotEmpty);
      expect(said.last, [false]);
    });

    test('whose quiet SIP connection is cut twice keeps the usual pings too', () async {
      final rests = <bool>[];
      live.onRest = rests.add;
      await _until(() => live.state.status == LiveStatus.open);
      live.rest(true);
      Future<void> sip(int code) async {
        now = now.add(const Duration(minutes: 1));
        live
          ..sipLost(code)
          ..sipOpened();
        await Future<void>.delayed(const Duration(milliseconds: 30));
      }

      await sip(1006);
      // The server's own close, and one after hours, start the count anew
      await sip(4012);
      await sip(1006);
      now = now.add(const Duration(hours: 2));
      await sip(1006);
      await sip(1006);
      expect(said.single, [true]);
      expect(rests, [true]);
      await sip(1006);
      expect(said.single, [true, false]);
      expect(rests, [true, false], reason: 'the engine keeps its connection alive itself again');
    });

    test('whose quiet sockets are cut twice keeps the usual pings until its next rest', () async {
      await _until(() => live.state.status == LiveStatus.open);
      live.rest(true);
      await _until(() => said.single.isNotEmpty);
      await cutAfter(const Duration(minutes: 1));
      // The server's own close, as when the access token ran out, is no cut
      await cutAfter(const Duration(minutes: 1), 1001);
      await cutAfter(const Duration(minutes: 1));
      await cutAfter(const Duration(minutes: 1));
      expect(said, [
        [true],
        [true],
        [true],
        [true],
        [false],
      ]);
      live
        ..rest(false)
        ..rest(true);
      await _until(() => said.last.length == 2);
      expect(said.last, [false, true]);
    });
  });

  group('a read the server did not answer', () {
    late _LostCaller caller;
    late ServerConnection conn;
    late List<String> got;
    setUp(() {
      caller = _LostCaller();
      conn = ServerConnection(
        address: sockets.address,
        cookies: CookieJar(),
        caller: caller,
        openLive: sockets.opener(CookieJar()),
      );
      addTearDown(conn.close);
      got = [];
      conn.liveEvents().messages.listen((m) => got.add(m.type));
    });
    Future<void> open() async {
      conn.acquireLiveEvents();
      await _until(() => conn.liveEvents().state.status == LiveStatus.open);
      await Future<void>.delayed(const Duration(milliseconds: 30));
    }

    final lost = throwsA(isA<ApiException>());

    test('before the socket opened is asked again when it opens', () async {
      final read = expectLater(conn.api.getMyStatus(), lost);
      caller.asked.single.completeError(const ApiException(ApiFailure.network));
      await read;
      await open();
      expect(got, [LiveMessage.resync]);
    });

    test('brings one resync when it is given up after the socket opened, and none when it began later', () async {
      final early = [expectLater(conn.api.getMyStatus(), lost), expectLater(conn.api.getMyStatus(), lost)];
      await open();
      expect(got, isEmpty);
      for (final read in caller.asked) {
        read.completeError(const ApiException(ApiFailure.network, message: 'timeout'));
      }
      await Future.wait(early);
      await _until(() => got.isNotEmpty);
      final late = expectLater(conn.api.getMyStatus(), lost);
      caller.asked.last.completeError(const ApiException(ApiFailure.network));
      await late;
      await Future<void>.delayed(const Duration(milliseconds: 700));
      expect(got, [LiveMessage.resync]);
    });

    test('is not one the server refused', () async {
      final read = expectLater(conn.api.getMyStatus(), lost);
      caller.asked.single.completeError(const ApiException(ApiFailure.refused, status: 404, code: 'no_extension'));
      await read;
      await open();
      expect(got, isEmpty);
    });
  });

  test('emits a synthetic resync after reconnecting, not on the first open', () async {
    final got = <String>[];
    final live = LiveEventSocket(sockets.opener(CookieJar()), backoff: (_) => const Duration(milliseconds: 20));
    final sub = live.messages.listen((m) => got.add(m.type));
    addTearDown(sub.cancel);
    live.start();
    await _until(() => sockets.opened.length == 1 && live.state.status == LiveStatus.open);
    await Future<void>.delayed(const Duration(milliseconds: 30));
    expect(got, isEmpty);

    await sockets.opened.first.close(1011);
    await _until(() => sockets.opened.length == 2 && live.state.status == LiveStatus.open);
    await _until(() => got.length == 1);
    expect(got, [LiveMessage.resync]);
    await live.dispose();
  });

  test('close code 4000 backs off longer and grows on rapid replacement', () async {
    expect(liveReplacedBackoff(1).inMilliseconds, inInclusiveRange(24000, 36000));
    expect(liveReplacedBackoff(2).inMilliseconds, inInclusiveRange(48000, 72000));
    expect(liveReplacedBackoff(10).inMilliseconds, inInclusiveRange(240000, 360000));
    expect(liveReplacedBackoff(60).inMilliseconds, inInclusiveRange(240000, 360000));
    expect(liveReplacedBackoff(100).inMilliseconds, inInclusiveRange(240000, 360000));

    // Default replaced backoff produces a >= 24 s retry wait instead of ~1 s.
    final liveDefault = LiveEventSocket(sockets.opener(CookieJar()));
    addTearDown(liveDefault.dispose);
    liveDefault.start();
    await _until(() => sockets.opened.length == 1 && liveDefault.state.status == LiveStatus.open);
    await sockets.opened.first.close(LiveEventSocket.closeReplaced, 'replaced');
    await _until(() => liveDefault.state.status == LiveStatus.waiting);
    expect(liveDefault.state.retryIn, isNotNull);
    expect(liveDefault.state.retryIn!.inSeconds, greaterThanOrEqualTo(24));
    await liveDefault.dispose();

    // Rapid repeated 4000 closures escalate the replaced attempt counter; after a
    // stable open window (> 60 s) it resets to 1.
    var clock = DateTime.utc(2026, 12, 7, 10);
    final replacedAttempts = <int>[];
    final normalAttempts = <int>[];
    final live = LiveEventSocket(
      sockets.opener(CookieJar()),
      backoff: (n) {
        normalAttempts.add(n);
        return const Duration(milliseconds: 10);
      },
      replacedBackoff: (n) {
        replacedAttempts.add(n);
        return const Duration(milliseconds: 20);
      },
      now: () => clock,
    );
    addTearDown(live.dispose);
    live.start();
    await _until(() => sockets.opened.length == 2 && live.state.status == LiveStatus.open);
    clock = clock.add(const Duration(seconds: 5));
    await sockets.opened[1].close(LiveEventSocket.closeReplaced);
    await _until(() => sockets.opened.length == 3 && live.state.status == LiveStatus.open);
    clock = clock.add(const Duration(seconds: 5));
    await sockets.opened[2].close(LiveEventSocket.closeReplaced);
    await _until(() => sockets.opened.length == 4 && live.state.status == LiveStatus.open);
    // Open for > 60 s resets the replaced attempt counter.
    clock = clock.add(const Duration(seconds: 90));
    await sockets.opened[3].close(LiveEventSocket.closeReplaced);
    await _until(() => sockets.opened.length == 5 && live.state.status == LiveStatus.open);
    expect(normalAttempts, isEmpty);
    expect(replacedAttempts, [1, 2, 1]);

    // An ordinary network drop right after rapid 4000 replacements starts the
    // normal backoff at attempt 1 (~1 s), not the escalated replaced counter.
    clock = clock.add(const Duration(seconds: 5));
    await sockets.opened[4].close(LiveEventSocket.closeReplaced);
    await _until(() => sockets.opened.length == 6 && live.state.status == LiveStatus.open);
    clock = clock.add(const Duration(seconds: 5));
    await sockets.opened[5].close(LiveEventSocket.closeReplaced);
    await _until(() => sockets.opened.length == 7 && live.state.status == LiveStatus.open);
    await sockets.opened[6].close(1011);
    await _until(() => sockets.opened.length == 8 && live.state.status == LiveStatus.open);
    expect(normalAttempts, [1]);
  });

  test(
    'acquireLiveEvents reference-counts leases, stops on last release, resyncs on restart, and honors terminal states',
    () async {
      final activeServerSockets = <WebSocket>[];
      final localServer = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      addTearDown(() => localServer.close(force: true));
      var statusToRefuse = 0;
      localServer.listen((r) async {
        if (statusToRefuse != 0) {
          r.response.statusCode = statusToRefuse;
          await r.response.close();
          return;
        }
        final ws = await WebSocketTransformer.upgrade(r);
        activeServerSockets.add(ws);
        ws.listen(null, onDone: () => activeServerSockets.remove(ws));
      });
      final addr = ServerAddress.parse('http://127.0.0.1:${localServer.port}', allowPlainHttp: true).$1!;
      final cookies = CookieJar({'neopbx.sid': 'abc'});
      final http = HttpClient();
      final conn = ServerConnection(
        address: addr,
        cookies: cookies,
        caller: HttpApiCaller(address: addr, cookies: cookies, client: http),
        openLive: () => openServerSocket(addr, '/ws/console-events', cookies: cookies, client: http),
        onClose: http.close,
        liveBackoff: (_) => const Duration(milliseconds: 15),
      );
      addTearDown(conn.close);

      final messages = <String>[];
      final sub = conn.liveEvents().messages.listen((m) => messages.add(m.type));
      addTearDown(sub.cancel);

      final lease1 = conn.acquireLiveEvents();
      final lease2 = conn.acquireLiveEvents();
      await _until(() => activeServerSockets.length == 1 && conn.liveEvents().state.status == LiveStatus.open);
      expect(messages, isEmpty);

      // Releasing lease1 twice is idempotent and leaves lease2 holding the socket open.
      await lease1.release();
      await lease1.release();
      await Future<void>.delayed(const Duration(milliseconds: 40));
      expect(activeServerSockets, hasLength(1));
      expect(conn.liveEvents().state.status, LiveStatus.open);

      // Releasing the last lease closes the socket cleanly.
      await lease2.release();
      await _until(() => activeServerSockets.isEmpty && conn.liveEvents().state.status == LiveStatus.stopped);

      // Acquiring a new lease reopens the socket and emits a synthetic resync so existing listeners catch up.
      final lease3 = conn.acquireLiveEvents();
      await _until(() => activeServerSockets.length == 1 && conn.liveEvents().state.status == LiveStatus.open);
      await _until(() => messages.contains(LiveMessage.resync));
      expect(messages, [LiveMessage.resync]);

      // When the session ends (1008), acquiring another lease does not restart the socket.
      await activeServerSockets.single.close(1008, 'session ended');
      await _until(() => conn.liveEvents().state.status == LiveStatus.signedOut);
      final lease4 = conn.acquireLiveEvents();
      await Future<void>.delayed(const Duration(milliseconds: 40));
      expect(conn.liveEvents().state.status, LiveStatus.signedOut);
      expect(activeServerSockets, isEmpty);
      await lease3.release();
      await lease4.release();
      expect(conn.liveEvents().state.status, LiveStatus.signedOut);

      // Likewise a 403 refused state stays terminal across lease acquisitions.
      statusToRefuse = 403;
      final http2 = HttpClient();
      final refusedConn = ServerConnection(
        address: addr,
        cookies: cookies,
        caller: HttpApiCaller(address: addr, cookies: cookies, client: http2),
        openLive: () => openServerSocket(addr, '/ws/console-events', cookies: cookies, client: http2),
        onClose: http2.close,
        liveBackoff: (_) => const Duration(milliseconds: 15),
      );
      addTearDown(refusedConn.close);
      final r1 = refusedConn.acquireLiveEvents();
      await _until(() => refusedConn.liveEvents().state.status == LiveStatus.refused);
      await r1.release();
      expect(refusedConn.liveEvents().state.status, LiveStatus.refused);
      final r2 = refusedConn.acquireLiveEvents();
      await Future<void>.delayed(const Duration(milliseconds: 40));
      expect(refusedConn.liveEvents().state.status, LiveStatus.refused);
      await r2.release();
    },
  );

  test('concurrent ServerChatRepository stopLive and startLive keeps the new lease alive', () async {
    final cookies = CookieJar({'neopbx.sid': 'abc'});
    final http = HttpClient();
    final conn = ServerConnection(
      address: sockets.address,
      cookies: cookies,
      caller: HttpApiCaller(address: sockets.address, cookies: cookies, client: http),
      openLive: sockets.opener(cookies),
      onClose: http.close,
      liveBackoff: (_) => const Duration(milliseconds: 15),
    );
    addTearDown(conn.close);
    final repo = ServerChatRepository(conn);
    addTearDown(repo.dispose);
    final states = <LiveStatus>[];
    final stateSub = repo.liveStates.listen((s) => states.add(s.status));
    addTearDown(stateSub.cancel);
    repo.startLive();
    await _until(() => sockets.opened.length == 1 && conn.liveEvents().state.status == LiveStatus.open);

    // Fire stopLive without awaiting and immediately startLive again (simulating rapid system switch back).
    states.clear();
    final stopping = repo.stopLive();
    repo.startLive();
    await stopping;
    await _until(() => conn.liveEvents().state.status == LiveStatus.open && states.contains(LiveStatus.open));
    await repo.stopLive();
    await _until(() => conn.liveEvents().state.status == LiveStatus.stopped);
  });

  test('the pause grows to 30 seconds with some spread', () {
    expect(liveBackoff(1).inMilliseconds, inInclusiveRange(800, 1200));
    expect(liveBackoff(3).inMilliseconds, inInclusiveRange(3200, 4800));
    expect(liveBackoff(20).inMilliseconds, inInclusiveRange(24000, 36000));
    // A night without the server: the pause stays.
    expect(liveBackoff(64).inMilliseconds, inInclusiveRange(24000, 36000));
    expect(liveBackoff(100).inMilliseconds, inInclusiveRange(24000, 36000));
  });

  test('a non-101 answer that never closes its body still fails promptly with SocketRefused', () async {
    final hanging = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
    addTearDown(() => hanging.close(force: true));
    hanging.listen((r) async {
      r.response.statusCode = 200;
      r.response.bufferOutput = false;
      r.response.write('streaming forever...');
      await r.response.flush();
      // Intentionally never close r.response.
    });
    final addr = ServerAddress.parse('http://127.0.0.1:${hanging.port}', allowPlainHttp: true).$1!;
    await expectLater(
      openServerSocket(
        addr,
        '/ws/console-events',
        cookies: CookieJar(),
        timeout: const Duration(milliseconds: 300),
      ).timeout(const Duration(seconds: 2)),
      throwsA(isA<SocketRefused>().having((e) => e.status, 'status', 200)),
    );
  });
}

Future<void> _until(bool Function() done, {Duration timeout = const Duration(seconds: 5)}) async {
  final end = DateTime.now().add(timeout);
  while (!done()) {
    if (DateTime.now().isAfter(end)) throw TimeoutException('condition not met');
    await Future<void>.delayed(const Duration(milliseconds: 5));
  }
}
