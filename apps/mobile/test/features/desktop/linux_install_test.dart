@TestOn('linux')
library;

import 'dart:convert';
import 'dart:io';
import 'dart:typed_data';

import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/features/desktop/updates/linux_install.dart';
import 'package:neopbx/features/desktop/updates/windows_install.dart';

void main() {
  late Directory dir;
  late File package;
  setUp(() async {
    dir = await Directory.systemTemp.createTemp('neopbx-linux-install');
    package = File('${dir.path}/p.deb')..writeAsBytesSync(List.filled(300000, 7));
    File('${dir.path}/manifest.json').writeAsStringSync('the list');
    File('${dir.path}/manifest.json.sig').writeAsStringSync('its signature');
  });
  tearDown(() => dir.delete(recursive: true));

  final sent = (ByteData(4)..setUint32(0, 8)).buffer.asUint8List() + utf8.encode('the list');
  final signature = (ByteData(4)..setUint32(0, 13)).buffer.asUint8List() + utf8.encode('its signature');
  final length = sent.length + signature.length + 300000;

  // A step that keeps what it was sent, and its last word
  Future<LinuxHandOver> step(String after) => LinuxHandOver.start(
    package,
    command: ['/bin/sh', '-c', 'head -c $length >"${dir.path}/sent"; $after'],
    wait: const Duration(seconds: 20),
  );

  test('the list, its signature and the package go through stdin, then the app\'s "go"', () async {
    final under = await step('echo ready; read word; echo "\$word" >"${dir.path}/word"; echo going abc');
    expect(File('${dir.path}/sent').readAsBytesSync(), [...sent, ...signature, ...List.filled(300000, 7)]);
    expect(File('${dir.path}/word').existsSync(), isFalse, reason: 'nothing before the app says so');
    expect(await under.go(), 'abc');
    expect(File('${dir.path}/word').readAsStringSync(), 'go\n');
  });

  test('taken back, the step sees a closed stdin', () async {
    final under = await step('echo ready; read word || echo none >"${dir.path}/word"');
    await under.cancel();
    for (var i = 0; i < 100 && !File('${dir.path}/word').existsSync(); i++) {
      await Future<void>.delayed(const Duration(milliseconds: 50));
    }
    expect(File('${dir.path}/word').readAsStringSync(), 'none\n');
  });

  for (final (command, reason) in [
    ('exit 126', 'cancelled'),
    ('exit 127', 'failed'),
    ('echo locked; exit 1', 'locked'),
  ]) {
    test('a step that says "$command" is $reason', () async {
      await expectLater(
        LinuxHandOver.start(package, command: ['/bin/sh', '-c', command]),
        throwsA(isA<UpdateInstallRefused>().having((e) => e.reason, 'reason', reason)),
      );
    });
  }

  test('a step that ends after its "ready" does not take the app with it', () async {
    final under = await step('echo ready; read word; echo cancelled');
    await expectLater(under.go(), throwsA(isA<UpdateInstallRefused>()));
  });

  group('the app starts again', () {
    late File started;
    late File result;
    // What systemctl says about the install's unit; nothing without the file
    late File unit;
    late (String, List<String>) command;
    late Directory download;
    late Process app;
    setUp(() async {
      started = File('${dir.path}/started');
      unit = File('${dir.path}/unit')..writeAsStringSync('active');
      result = File('${dir.path}/result')..writeAsStringSync('other 1.1.0 installed\n');
      final program = File('${dir.path}/neopbx')..writeAsStringSync('#!/bin/sh\necho "x\$@" >"${started.path}"\n');
      final systemctl = File('${dir.path}/systemctl')
        ..writeAsStringSync('#!/bin/sh\n[ "\$*" = "is-active neopbx-desktop-update" ] && cat "${unit.path}"\n');
      await Process.run('chmod', ['755', program.path, systemctl.path]);
      download = Directory('${dir.path}/neopbx-update-1 2')..createSync();
      File('${download.path}/p.deb').writeAsStringSync('the package');
      app = await Process.start('sleep', ['30']);
      command = linuxRestart(
        app.pid,
        'abc',
        download: download.path,
        hidden: true,
        behind: true,
        result: result.path,
        systemctl: systemctl.path,
        program: program.path,
      );
    });
    Future<Process> waiting() async {
      final waiter = await Process.start(command.$1, command.$2);
      addTearDown(waiter.kill);
      app.kill();
      await app.exitCode;
      return waiter;
    }

    test('once root\'s result is there, not before', () async {
      final waiter = await waiting();
      await Future<void>.delayed(const Duration(milliseconds: 700));
      expect(started.existsSync(), isFalse, reason: 'the result is another one\'s');
      result.writeAsStringSync('abc 1.1.0 failed\n');
      expect(await waiter.exitCode, 0);
      expect(started.readAsStringSync(), 'x--hidden --behind\n');
      expect(linuxFailure('1.1.0', path: result.path), 'failed');
      expect(linuxFailure('1.2.0', path: result.path), isNull);
      result.writeAsStringSync('abc 1.1.0 installed\n');
      expect(linuxFailure('1.1.0', path: result.path), isNull);
    });

    for (final (reason, stays) in [('installed', false), ('locked', true)]) {
      test('$reason: the downloaded package ${stays ? 'stays' : 'goes'}', () async {
        final waiter = await waiting();
        expect(download.existsSync(), isTrue);
        result.writeAsStringSync('abc 1.1.0 $reason\n');
        expect(await waiter.exitCode, 0);
        expect(download.existsSync(), stays);
        expect(started.existsSync(), isTrue);
      });
    }

    test('without a result once the install\'s unit has ended, never while it runs', () async {
      final waiter = await waiting();
      for (final state in ['active', 'deactivating', 'activating']) {
        unit.writeAsStringSync(state);
        // Longer than the shell gives a unit that has ended
        await Future<void>.delayed(const Duration(milliseconds: 2700));
        expect(started.existsSync(), isFalse, reason: state);
      }
      unit.writeAsStringSync('inactive');
      expect(await waiter.exitCode, 0);
      expect(started.existsSync(), isTrue);
      expect(download.existsSync(), isTrue);
    });
  });
}
