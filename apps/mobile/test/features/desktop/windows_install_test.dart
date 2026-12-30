import 'dart:io';
import 'dart:math';

import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/features/desktop/updates/windows_install.dart';

/// The app's side of the Windows update steps (P155a): the arguments it
/// hands the fax printer program's `update helper`, the name of the raised
/// step's folder, the helper's answer and the reason kept for the next
/// start. The steps themselves are tested in Go
/// (neopbx-server/cmd/neopbx-fax-printer/update_test.go) and on the Windows
/// runner (tool/ci_desktop_packages.sh).
void main() {
  test('the helper gets the package, the app, the files it answers in and the way back to the tray', () {
    List<String> args({bool hidden = false, String kind = 'msi'}) => windowsHelperArgs(
      kind: kind,
      dir: r'C:\Program Files\NeoPBX',
      package: r'C:\Users\clara\AppData\Local\Temp\neopbx-update-1\neopbx-desktop-1.1.0-windows-x64.msi',
      version: '1.1.0',
      running: '1.0.3',
      result: r'C:\Users\clara\AppData\Local\NeoPBX\update-result',
      status: r'C:\Users\clara\AppData\Local\Temp\neopbx-update-1\status',
      cancel: r'C:\Users\clara\AppData\Local\Temp\neopbx-update-1\cancel',
      nonce: '0123456789abcdef0123456789abcdef',
      app: 4242,
      hidden: hidden,
    );
    final a = args();
    String after(String flag) => a[a.indexOf(flag) + 1];
    expect(a.take(2), ['update', 'helper']);
    expect(after('--kind'), 'msi');
    expect(after('--running'), '1.0.3');
    expect(after('--dir'), r'C:\Program Files\NeoPBX');
    expect(after('--app-pid'), '4242');
    expect(after('--nonce'), '0123456789abcdef0123456789abcdef');
    expect(after('--cancel'), endsWith(r'\cancel'));
    expect(after('--status'), endsWith(r'\status'));
    expect(a, isNot(contains('--hidden')));
    expect(args(hidden: true), contains('--hidden'));
    expect(args(kind: 'exe')[3], 'exe');
  });

  test('the raised step\'s folder gets a new name of 32 hex digits each time', () {
    final names = {for (var i = 0; i < 50; i++) updateNonce()};
    expect(names, hasLength(50));
    expect(names.every(RegExp(r'^[0-9a-f]{32}$').hasMatch), isTrue);
    expect(updateNonce(Random(1)), updateNonce(Random(1)));
  });

  test('the helper\'s answer: ready, a refusal with its reason, or failed when it says nothing in time', () async {
    final dir = Directory.systemTemp.createTempSync('neopbx-helper-');
    addTearDown(() => dir.deleteSync(recursive: true));
    final status = File('${dir.path}/status');
    const quick = Duration(milliseconds: 1);
    expect(await waitForHelper(status, const Duration(milliseconds: 50), every: quick), 'failed');
    status.writeAsStringSync('refused others_open\n');
    expect(await waitForHelper(status, const Duration(seconds: 1), every: quick), 'others_open');
    status.writeAsStringSync('ready\n');
    expect(await waitForHelper(status, const Duration(seconds: 1), every: quick), 'ready');
  });

  test(
    'a hand-over that does not get ready cancels the update, so a late yes at the prompt installs nothing',
    () async {
      final dir = Directory.systemTemp.createTempSync('neopbx-handover-');
      addTearDown(() => dir.deleteSync(recursive: true));
      final status = File('${dir.path}/status');
      final cancel = File('${dir.path}/cancel');
      const quick = Duration(milliseconds: 1);
      // The helper never answers (the prompt waits): the app gives up and leaves the cancel file
      expect(await handOver(status, cancel, const Duration(milliseconds: 50), every: quick), 'failed');
      expect(cancel.existsSync(), isTrue);
      cancel.deleteSync();
      // A refusal after the prompt: the same
      status.writeAsStringSync('refused others_open\n');
      expect(await handOver(status, cancel, const Duration(seconds: 1), every: quick), 'others_open');
      expect(cancel.existsSync(), isTrue);
      cancel.deleteSync();
      // Ready: the update goes on, nothing cancels it
      status.writeAsStringSync('ready\n');
      expect(await handOver(status, cancel, const Duration(seconds: 1), every: quick), 'ready');
      expect(cancel.existsSync(), isFalse);
    },
  );

  test('a reason kept for the next start is said there once', () {
    final dir = Directory.systemTemp.createTempSync('neopbx-result-');
    addTearDown(() => dir.deleteSync(recursive: true));
    final path = '${dir.path}/NeoPBX/update-result';
    keepWindowsUpdateResult(path, 'others_open', '1.1.0');
    expect(takeWindowsUpdateResult(path), (reason: 'others_open', version: '1.1.0'));
    expect(takeWindowsUpdateResult(path), isNull);
    File(path).writeAsStringSync('ok 1.1.0\n');
    expect(takeWindowsUpdateResult(path), isNull);
  });

  test('Windows\' own programs by their full path', () {
    expect(
      windowsProgram(r'System32\whoami.exe', environment: {'SystemRoot': r'D:\Win'}),
      r'D:\Win\System32\whoami.exe',
    );
    expect(windowsProgram(r'System32\whoami.exe', environment: {}), r'C:\Windows\System32\whoami.exe');
  });
}
