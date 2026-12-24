import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:crypto/crypto.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/core/storage/stores.dart';
import 'package:neopbx/features/desktop/desktop_integration.dart';
import 'package:neopbx/features/desktop/desktop_link.dart';
import 'package:neopbx/features/desktop/fax_printer/printer_link.dart';

class _Commands implements BackgroundCommands {
  _Commands(this.result, {this.known = 'b2'});

  final BackgroundStart result;
  final String? known;
  final hashed = Completer<String>();
  final calls = <String>[];

  @override
  void enter() => calls.add('enter');

  @override
  String elsewhereHost = 'pc-2';

  @override
  Future<BackgroundStart> on() async {
    calls.add('on');
    return result;
  }

  @override
  Future<bool> off() async {
    calls.add('off');
    return true;
  }

  @override
  Future<String> version() => known != null ? Future.value(known) : hashed.future;

  @override
  String? knownVersion() => known;
}

class _Link implements PrinterLink {
  _Link({this.background = true, this.holds = false});

  @override
  final bool background;
  final bool holds;
  int quits = 0;

  @override
  String version = '';
  @override
  bool backgroundElevated = false;

  @override
  Future<bool> quitAgent() async {
    quits++;
    return !holds;
  }

  final modes = <bool>[];
  @override
  Future<void> setMode({required bool openApp}) async => modes.add(openApp);

  final previewReady = <bool>[];

  @override
  Future<void> setPreviewReady(bool ready) async => previewReady.add(ready);

  @override
  dynamic noSuchMethod(Invocation invocation) => super.noSuchMethod(invocation);
}

class _MemoryStore implements SecretStore {
  final values = <String, String>{};

  @override
  Future<String?> read(String key) async => values[key];

  @override
  Future<void> write(String key, String value) async => values[key] = value;

  @override
  Future<void> delete(String key) async => values.remove(key);

  @override
  dynamic noSuchMethod(Invocation invocation) => super.noSuchMethod(invocation);
}

void main() {
  group('choosePrinter', () {
    Future<({PrinterLink? link, List<String> calls, bool? elevated})> choose({
      required BackgroundStart result,
      bool wanted = true,
      bool backgroundOn = true,
      bool hasState = true,
      bool keepsPort = false,
      ({PrinterLink link, String version})? running,
      PrinterLink? afterStart,
    }) async {
      final commands = _Commands(result);
      var attaches = 0;
      bool? elevated;
      final link = await choosePrinter(
        wanted: wanted,
        backgroundOn: backgroundOn,
        hasState: hasState,
        keepsPort: keepsPort,
        background: commands,
        attach: () async {
          attaches++;
          if (attaches == 1) return running;
          return afterStart == null ? null : (link: afterStart, version: 'b2');
        },
        start: ({required elevated}) async {
          commands.calls.add('start');
          return _Link(background: false)..backgroundElevated = elevated;
        },
      );
      elevated = link?.backgroundElevated;
      return (link: link, calls: commands.calls, elevated: elevated);
    }

    test("follows a running program of another build at once while this build's version is not known yet", () async {
      final commands = _Commands(BackgroundStart.started, known: null);
      final running = _Link()..version = 'old-build';
      // The hash of this build's copy never comes during the start: the start does not wait for it (#2401)
      final link = await choosePrinter(
        wanted: true,
        backgroundOn: true,
        hasState: true,
        background: commands,
        attach: () async => (link: running, version: 'old-build'),
        start: ({required elevated}) async => fail('started its own'),
      );
      expect(link, same(running));
      expect(running.quits, 0);
      expect(commands.calls, isEmpty);
    });

    test('starts the printer at sign-in and follows it', () async {
      final agent = _Link();
      final r = await choose(result: BackgroundStart.started, afterStart: agent);
      expect(r.link, same(agent));
      expect(r.calls, ['on']);
    });

    test('follows a program at sign-in of this build without starting another', () async {
      final agent = _Link();
      final r = await choose(result: BackgroundStart.started, running: (link: agent, version: 'b2'));
      expect(r.link, same(agent));
      expect(r.calls, isEmpty);
      expect(agent.quits, 0);
    });

    test('replaces an idle program of another build, and keeps one that holds printouts', () async {
      final idle = _Link();
      final fresh = _Link();
      final r = await choose(result: BackgroundStart.started, running: (link: idle, version: 'b1'), afterStart: fresh);
      expect(idle.quits, 1);
      expect(r.link, same(fresh));
      final holding = _Link(holds: true);
      final kept = await choose(result: BackgroundStart.started, running: (link: holding, version: 'b1'));
      expect(kept.link, same(holding));
      expect(kept.calls, isEmpty);
    });

    test('an elevated app keeps the printer that ends with it and says why', () async {
      final r = await choose(result: BackgroundStart.elevated);
      expect(r.calls, ['on', 'start']);
      expect(r.elevated, isTrue);
    });

    test('a Mac app outside Applications prints in the foreground and adds no entry', () async {
      final r = await choose(result: BackgroundStart.notInstalled);
      expect(r.calls, ['on', 'start']);
      expect(r.elevated, isFalse);
    });

    test('a failed start turns the entry off again and prints in the foreground', () async {
      final r = await choose(result: BackgroundStart.failed);
      expect(r.calls, ['on', 'off', 'start']);
    });

    test('with the setting off an idle program at sign-in goes with its entry', () async {
      final agent = _Link();
      final r = await choose(
        result: BackgroundStart.started,
        backgroundOn: false,
        running: (link: agent, version: 'b2'),
      );
      expect(agent.quits, 1);
      expect(r.calls, ['off', 'start']);
      expect(r.link?.background, isFalse);
    });

    test('on Linux and macOS the setting off keeps the program at sign-in and only stops it opening the app', () async {
      final agent = _Link();
      final r = await choose(
        result: BackgroundStart.started,
        backgroundOn: false,
        keepsPort: true,
        running: (link: agent, version: 'b2'),
      );
      expect(r.link, same(agent));
      expect(agent.quits, 0);
      expect(r.calls, isEmpty);
      expect(agent.modes, [false]);
      // None running: it is started all the same
      final fresh = _Link();
      final started = await choose(
        result: BackgroundStart.started,
        backgroundOn: false,
        keepsPort: true,
        afterStart: fresh,
      );
      expect(started.link, same(fresh));
      expect(started.calls, ['on']);
      expect(fresh.modes, [false]);
    });

    test('a program at sign-in that runs but does not prove itself is said, and stays on', () async {
      await expectLater(choose(result: BackgroundStart.started), throwsA(isA<PrinterPortTaken>()));
      final commands = _Commands(BackgroundStart.started);
      await expectLater(
        choosePrinter(
          wanted: true,
          backgroundOn: true,
          hasState: true,
          background: commands,
          attach: () async => null,
          start: ({required elevated}) async => _Link(background: false),
        ),
        throwsA(isA<PrinterPortTaken>()),
      );
      expect(commands.calls, ['on']);
    });

    test('another computer running the printer is named, and nothing is turned off', () async {
      final commands = _Commands(BackgroundStart.elsewhere);
      await expectLater(
        choosePrinter(
          wanted: true,
          backgroundOn: true,
          hasState: true,
          background: commands,
          attach: () async => null,
          start: ({required elevated}) async => _Link(background: false),
        ),
        throwsA(isA<PrinterElsewhere>().having((e) => e.host, 'host', 'pc-2')),
      );
      expect(commands.calls, ['on']);
    });

    test(
      'the program at sign-in that exits with code 6 is another computer, one that exits with 1 a failure',
      () async {
        final dir = Directory.systemTemp.createTempSync('fax-code6-');
        addTearDown(() => dir.deleteSync(recursive: true));
        Future<(BackgroundStart, String)> run(String script) async {
          final program = File('${dir.path}/program')..writeAsStringSync('#!/bin/sh\ncat >/dev/null\n$script\n');
          await Process.run('chmod', ['755', program.path]);
          final commands = BackgroundPrinter(
            program: program.path,
            directory: dir.path,
            handshake: PrinterHandshake(_MemoryStore()),
          );
          return (await commands.on(), commands.elsewhereHost);
        }

        expect(await run('echo \'{"background":"elsewhere","host":"pc-2"}\'; exit 6'), (
          BackgroundStart.elsewhere,
          'pc-2',
        ));
        expect((await run('echo not the program; exit 6')).$1, BackgroundStart.failed);
        expect((await run('exit 1')).$1, BackgroundStart.failed);
        expect((await run('exit 0')).$1, BackgroundStart.started);
      },
      testOn: '!windows',
    );

    test("code 6's answer names the other computer, and nothing else does", () {
      expect(BackgroundPrinter.elsewhere('{"background":"elsewhere","host":"pc-2"}\n'), 'pc-2');
      expect(BackgroundPrinter.elsewhere('not the program\n'), isNull);
      expect(BackgroundPrinter.elsewhere('{"background":"elsewhere","host":""}\n'), isNull);
      expect(BackgroundPrinter.elsewhere('{"background":"off"}\n'), isNull);
    });

    test('signed out with no printer and nothing running: no program', () async {
      final r = await choose(result: BackgroundStart.started, wanted: false, hasState: false);
      expect(r.link, isNull);
      expect(r.calls, isEmpty);
    });
  });

  group('attach', () {
    late Directory dir;
    setUp(() {
      // Real loopback connections: the binding's stand-in answers 400 to everything
      HttpOverrides.global = null;
      dir = Directory.systemTemp.createTempSync('fax-agent-');
    });
    tearDown(() => dir.deleteSync(recursive: true));

    Future<(HttpServer, List<String>)> serve(
      bool knows, {
      String wrong = '00',
      int port = 0,
      String token = 'tok',
    }) async {
      final seen = <String>[];
      final server = await HttpServer.bind(InternetAddress.loopbackIPv4, port);
      server.listen((request) async {
        seen.add('${request.method} ${request.uri} ${request.headers.value('authorization') ?? ''}');
        final nonce = request.uri.queryParameters['nonce'] ?? '';
        final body = switch (request.uri.path) {
          '/app/proof' => jsonEncode({
            'proof': knows
                ? Hmac(sha256, utf8.encode(token)).convert(utf8.encode('neopbx-fax-printer proof\n$nonce')).toString()
                : wrong,
          }),
          '/app/printer' => '{"state":"ready","lost":2}',
          '/app/printouts' => '[]',
          _ => '{}',
        };
        request.response
          ..headers.contentType = ContentType.json
          ..write(body);
        await request.response.close();
      });
      File('${dir.path}/agent.json')
          .writeAsStringSync(jsonEncode({'pid': 1, 'port': server.port, 'token': token, 'version': 'b2'}));
      return (server, seen);
    }

    test('a proof of the right length that is wrong is refused', () async {
      final (server, seen) = await serve(false, wrong: '0' * 64);
      addTearDown(server.close);
      expect(await LocalPrinter.attach(directory: dir.path, handshake: PrinterHandshake(_MemoryStore())), isNull);
      expect(seen.where((line) => line.contains('tok')), isEmpty);
    });

    test('proves the program at sign-in before every use, and follows nothing else on its port', () async {
      final (server, _) = await serve(true);
      final link = await LocalPrinter.attach(directory: dir.path, handshake: PrinterHandshake(_MemoryStore()));
      expect(link, isNotNull);
      final port = server.port;
      // The program ends (a crash, a kill); another program takes its port and answers everything
      await server.close(force: true);
      final (other, seen) = await serve(false, wrong: '0' * 64, port: port);
      addTearDown(other.close);
      await expectLater(link!.printouts(), throwsA(isA<PrinterFailure>()));
      await expectLater(link.apply(want: true, admin: false, keep: false), throwsA(isA<PrinterFailure>()));
      expect(await link.events.toList(), [isA<PrinterEvent>().having((e) => e.type, 'type', 'ended')]);
      expect(seen.where((line) => !line.startsWith('GET /app/proof?nonce=')), isEmpty);
      expect(await link.proven(), isFalse);
    });

    test(
      'after its event stream ends, the program proves itself again before anything else is asked of its port',
      () async {
        // The program answers its events for a moment; after that, what answers on the port does not know the token
        var knows = true;
        final seen = <String>[];
        final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
        addTearDown(() => server.close(force: true));
        server.listen((request) async {
          seen.add('${request.method} ${request.uri.path} ${request.headers.value('authorization') ?? ''}');
          final nonce = request.uri.queryParameters['nonce'] ?? '';
          if (request.uri.path == '/app/events') {
            request.response.headers.contentType = ContentType('text', 'event-stream');
            request.response.write('data: {"type":"printouts"}\n\n');
            await request.response.flush();
            await Future<void>.delayed(const Duration(milliseconds: 200));
            knows = false;
            await request.response.close();
            return;
          }
          request.response
            ..headers.contentType = ContentType.json
            ..write(switch (request.uri.path) {
              '/app/proof' => jsonEncode({
                'proof': knows
                    ? Hmac(
                        sha256,
                        utf8.encode('tok'),
                      ).convert(utf8.encode('neopbx-fax-printer proof\n$nonce')).toString()
                    : '0' * 64,
              }),
              '/app/printer' => '{"state":"ready"}',
              _ => '[]',
            });
          await request.response.close();
        });
        File('${dir.path}/agent.json')
            .writeAsStringSync(jsonEncode({'pid': 1, 'port': server.port, 'token': 'tok', 'version': 'b2'}));
        final link = await LocalPrinter.attach(directory: dir.path, handshake: PrinterHandshake(_MemoryStore()));
        expect(link, isNotNull);
        final events = await link!.events.map((e) => e.type).toList().timeout(const Duration(seconds: 10));
        expect(events, ['printouts', 'disconnected', 'ended']);
        // Nothing went out with the token after the stream ended: one events request, then proofs only
        final after = seen.skipWhile((line) => !line.startsWith('GET /app/events')).skip(1);
        expect(after.where((line) => !line.startsWith('GET /app/proof')), isEmpty);
        await expectLater(link.printouts(), throwsA(isA<PrinterFailure>()));
        expect(seen.where((line) => line.startsWith('GET /app/printouts')), isEmpty);
      },
    );

    test('a program restarted with a new token is let go, and the new one is followed', () async {
      final (server, _) = await serve(true);
      final link = await LocalPrinter.attach(directory: dir.path, handshake: PrinterHandshake(_MemoryStore()));
      final port = server.port;
      await server.close(force: true);
      final (again, _) = await serve(true, port: port, token: 'tok2');
      addTearDown(again.close);
      expect(await link!.proven(), isFalse);
      final next = await LocalPrinter.attach(directory: dir.path, handshake: PrinterHandshake(_MemoryStore()));
      expect(next, isNotNull);
      expect(await next!.proven(), isTrue);
      await next.stop();
    });

    test('sends the token from an agent.json to nothing that cannot prove it knows it', () async {
      final (server, seen) = await serve(false);
      addTearDown(server.close);
      expect(await LocalPrinter.attach(directory: dir.path, handshake: PrinterHandshake(_MemoryStore())), isNull);
      expect(seen, isNotEmpty);
      expect(seen.where((line) => line.contains('tok')), isEmpty);
    });

    test('follows a program that proved itself, and takes its count of lost printouts once', () async {
      final (server, seen) = await serve(true);
      addTearDown(server.close);
      final link = await LocalPrinter.attach(directory: dir.path, handshake: PrinterHandshake(_MemoryStore()));
      expect(link, isNotNull);
      expect(link!.background, isTrue);
      expect(link.version, 'b2');
      expect(link.lost, 2);
      expect(seen.where((line) => line.startsWith('POST /app/lost')), hasLength(1));
      await link.stop();
    });
  });

  test("the fax printer's link is its own, carries nothing, and the app always takes it", () {
    expect(classifyDesktopLink('neopbx-fax://printouts'), isA<FaxWakeLink>());
    expect(classifyDesktopLink('NEOPBX-FAX://printouts/'), isA<FaxWakeLink>());
    expect(classifyDesktopLink('neopbx-fax://printouts?file=x'), isNull);
    expect(classifyDesktopLink('neopbx-fax://other'), isNull);
    expect(appLinkSchemes, contains('neopbx-fax'));
  });
}
