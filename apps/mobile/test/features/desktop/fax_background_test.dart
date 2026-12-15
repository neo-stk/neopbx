import 'dart:convert';
import 'dart:io';

import 'package:crypto/crypto.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/core/storage/stores.dart';
import 'package:neopbx/features/desktop/desktop_integration.dart';
import 'package:neopbx/features/desktop/desktop_link.dart';
import 'package:neopbx/features/desktop/fax_printer/printer_link.dart';

class _Commands implements BackgroundCommands {
  _Commands(this.result);

  final BackgroundStart result;
  final calls = <String>[];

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
  String version() => 'b2';
}

class _Link implements PrinterLink {
  _Link({this.background = true, this.holds = false});

  @override
  final bool background;
  final bool holds;
  int quits = 0;

  @override
  bool backgroundElevated = false;

  @override
  Future<bool> quitAgent() async {
    quits++;
    return !holds;
  }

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

    Future<(HttpServer, List<String>)> serve(bool knows) async {
      final seen = <String>[];
      final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      server.listen((request) async {
        seen.add('${request.method} ${request.uri} ${request.headers.value('authorization') ?? ''}');
        final nonce = request.uri.queryParameters['nonce'] ?? '';
        final body = switch (request.uri.path) {
          '/app/proof' => jsonEncode({
            'proof': knows
                ? Hmac(sha256, utf8.encode('tok')).convert(utf8.encode('neopbx-fax-printer proof\n$nonce')).toString()
                : '00',
          }),
          '/app/printer' => '{"state":"ready","lost":2}',
          _ => '{}',
        };
        request.response
          ..headers.contentType = ContentType.json
          ..write(body);
        await request.response.close();
      });
      File('${dir.path}/agent.json')
          .writeAsStringSync(jsonEncode({'pid': 1, 'port': server.port, 'token': 'tok', 'version': 'b2'}));
      return (server, seen);
    }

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
