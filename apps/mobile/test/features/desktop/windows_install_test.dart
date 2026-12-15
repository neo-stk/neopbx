import 'dart:convert';
import 'dart:io';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/app/providers.dart';
import 'package:neopbx/core/storage/stores.dart';
import 'package:neopbx/features/desktop/updates/desktop_updater.dart';
import 'package:neopbx/features/desktop/updates/update_providers.dart';
import 'package:neopbx/features/desktop/updates/windows_install.dart';

void main() {
  test('Windows programs by their full path, never by a bare name', () {
    expect(
      windowsProgram(r'System32\whoami.exe', environment: const {'SystemRoot': r'D:\Win'}),
      r'D:\Win\System32\whoami.exe',
    );
    expect(windowsProgram(r'System32\whoami.exe', environment: const {}), r'C:\Windows\System32\whoami.exe');
    expect(
      windowsUpdateResult(environment: const {'LOCALAPPDATA': r'C:\Users\clara\AppData\Local'}),
      r'C:\Users\clara\AppData\Local\NeoPBX\update-result',
    );
  });

  test('the install helper waits for the app and the fax printer programs, installs, and starts the app again', () {
    String script({bool hidden = false}) => windowsInstallScript(
      app: 4242,
      dir: r"C:\Users\o'brien\AppData\Local\Programs\NeoPBX",
      package: r'C:\Users\clara\AppData\Local\Temp\neopbx-update-1\neopbx-desktop-1.1.0-windows-x64.exe',
      version: '1.1.0',
      result: r'C:\Users\clara\AppData\Local\NeoPBX\update-result',
      hidden: hidden,
    );
    final s = script();
    final wait = s.indexOf(r'Get-Process -Id 4242');
    final fax = s.indexOf("Get-Process -Name 'neopbx-fax-printer'");
    final install = s.indexOf(r"Start-Process -FilePath $package -ArgumentList '/S' -Wait");
    final again = s.lastIndexOf('Start-App');
    expect([wait, fax, install, again].every((i) => i > 0), isTrue, reason: s);
    // In this order: nothing it replaces is in use, and the app comes back after the install
    expect(wait < fax && fax < install && install < again, isTrue, reason: s);
    // Quoted for PowerShell: a name with an apostrophe stays one string
    expect(s, contains(r"$dir = 'C:\Users\o''brien\AppData\Local\Programs\NeoPBX'"));
    // The result for the next start, also when the app or a fax printer program does not end
    expect(s, contains(r'Done ("failed app_running " + $version)'));
    expect(s, contains(r'Done ("failed fax_printer " + $version)'));
    expect(s, contains(r'Done ("ok " + $version)'));
    // In the tray when it was there
    expect(s, isNot(contains('--hidden')));
    expect(script(hidden: true), contains("-ArgumentList '--hidden'"));
    // What PowerShell runs is the script, as UTF-16 in base64
    final args = powershellArgs(s);
    final encoded = base64.decode(args.last);
    expect(String.fromCharCodes([for (var i = 0; i < encoded.length; i += 2) encoded[i] | encoded[i + 1] << 8]), s);
    expect(args, containsAllInOrder(['-WindowStyle', 'Hidden', '-EncodedCommand']));
  });

  test('a failed install the helper left is said at the next start, and that version is not offered again', () async {
    final dir = await Directory.systemTemp.createTemp('neopbx-update-result');
    addTearDown(() => dir.delete(recursive: true));
    final file = File('${dir.path}/update-result')..writeAsStringSync('failed fax_printer 1.1.0\r\n');
    final c = ProviderContainer(
      overrides: [
        preferencesProvider.overrideWithValue(MemoryPreferencesStore()),
        secretStoreProvider.overrideWithValue(MemorySecretStore()),
        updaterProvider.overrideWithValue(null),
        updateResultFileProvider.overrideWithValue(file.path),
      ],
    );
    addTearDown(c.dispose);
    expect(c.read(updatesProvider).failed, AppVersion.parse('1.1.0'));
    expect(file.existsSync(), isFalse, reason: 'read once');
    file.writeAsStringSync('ok 1.1.0');
    expect(takeWindowsUpdateResult(file.path), isNull, reason: 'a done install is nothing to say');
    expect(takeWindowsUpdateResult(file.path), isNull, reason: 'gone');
  });
}
