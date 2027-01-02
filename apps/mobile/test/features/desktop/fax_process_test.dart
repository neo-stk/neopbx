@TestOn('linux || mac-os')
library;

import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/features/desktop/fax_printer/fax_process.dart';

void main() {
  test('the fax window connects over a socket only this account may open, and lines go both ways', () async {
    final window = Completer<Socket>();
    late String socketPath;
    Process? child;
    final process = FaxWindowProcess(
      launch: (path) async {
        socketPath = path;
        final folder = Directory(File(path).parent.path);
        expect(folder.statSync().modeString(), 'rwx------');
        expect(FileSystemEntity.typeSync(path), FileSystemEntityType.unixDomainSock);
        // The window's process connects as the app's own child would
        window.complete(Socket.connect(InternetAddress(path, type: InternetAddressType.unix), 0));
        return child = await Process.start('sleep', ['30']);
      },
    );
    addTearDown(() => child?.kill());
    expect(await process.start(), isTrue);
    expect(await process.start(), isTrue, reason: 'a second start uses the window that runs');
    final socket = await window.future;
    // Nothing else can connect after the window did
    expect(FileSystemEntity.typeSync(socketPath), FileSystemEntityType.notFound);

    // The lines come over a real socket, whenever the system brings them
    final both = utf8.decoder
        .bind(socket.asBroadcastStream())
        .transform(const LineSplitter())
        .map((line) => jsonDecode(line) as Map<String, Object?>)
        .take(2)
        .toList();
    await process.state({'page': 1, 'pages': 3});
    await process.show();
    final lines = await both;
    expect(lines.map((line) => line['type']), ['state', 'show']);
    expect(lines.first['data'], {'page': 1, 'pages': 3});

    final action = process.actions.first;
    socket.writeln(
      jsonEncode({
        'type': 'action',
        'data': {'action': 'send', 'number': '+493023125400'},
      }),
    );
    expect(await action.timeout(const Duration(seconds: 5)), {'action': 'send', 'number': '+493023125400'});

    // A window that ends hands the printout back: the app hears it failed
    final failed = process.actions.first;
    await socket.close();
    expect(await failed.timeout(const Duration(seconds: 5)), {'action': 'failed'});
  });

  test('a window that does not connect is given up and its process ended', () async {
    Process? child;
    final process = FaxWindowProcess(launch: (path) async => child = await Process.start('sleep', ['30']));
    addTearDown(() => child?.kill());
    // The wait is 20 seconds: a process that never connects fails the start, and ends
    expect(await process.start().timeout(const Duration(seconds: 30)), isFalse);
    expect(await child!.exitCode.timeout(const Duration(seconds: 5)), isNot(0));
  }, timeout: const Timeout(Duration(seconds: 40)));
}
