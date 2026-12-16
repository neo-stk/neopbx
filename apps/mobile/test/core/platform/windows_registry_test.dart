import 'dart:io';
import 'dart:math';

import 'package:flutter/foundation.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/core/platform/windows_registry.dart';
import 'package:neopbx/features/desktop/desktop_integration.dart';

/// Windows' registry through its own API, on a Windows computer (the
/// desktop app's Windows job runs it): what the app writes reads back the
/// same, a value or key that is not there reads as nothing, and the 64-bit
/// view the MSI writes to is read (#1900).
void main() {
  final skip = Platform.isWindows ? null : 'Windows only';
  final key = 'Software\\NeoPBX-test-${Random().nextInt(1 << 32).toRadixString(16)}';
  const hkcu = RegistryHive.currentUser;

  tearDown(() {
    if (Platform.isWindows) windowsRegistry.deleteKey(hkcu, key);
  });

  test('a string written reads back, also its default value and one with letters of any language', () {
    final r = windowsRegistry;
    expect(r.readString(hkcu, key, 'Server'), isNull, reason: 'no key yet');
    r.writeString(hkcu, key, 'Server', 'https://pbx.fernhill.example');
    r.writeString(hkcu, '$key\\shell\\open\\command', null, r'"C:\Program Files\NeoPBX\neopbx.exe" "%1"');
    r.writeString(hkcu, key, 'Words', 'Grüße, 電話, ☎');
    r.writeString(hkcu, key, 'Empty', '');
    expect(r.readString(hkcu, key, 'Server'), 'https://pbx.fernhill.example');
    expect(r.readString(hkcu, '$key\\shell\\open\\command', null), r'"C:\Program Files\NeoPBX\neopbx.exe" "%1"');
    expect(r.readString(hkcu, key, 'Words'), 'Grüße, 電話, ☎');
    expect(r.readString(hkcu, key, 'Empty'), '');
    expect(r.readString(hkcu, key, 'Missing'), isNull);
    // A long value: read with the size Windows asks for
    final long = List.filled(5000, 'x').join();
    r.writeString(hkcu, key, 'Long', long);
    expect(r.readString(hkcu, key, 'Long'), long);
  }, skip: skip);

  test('a value and a key go, and removing what is not there is fine', () {
    final r = windowsRegistry;
    r.writeString(hkcu, key, 'NeoPBX', 'x');
    r.writeString(hkcu, '$key\\sub', 'Other', 'y');
    r.deleteValue(hkcu, key, 'NeoPBX');
    expect(r.readString(hkcu, key, 'NeoPBX'), isNull);
    expect(r.readString(hkcu, '$key\\sub', 'Other'), 'y');
    r.deleteValue(hkcu, key, 'NeoPBX');
    r.deleteKey(hkcu, key);
    expect(r.readString(hkcu, '$key\\sub', 'Other'), isNull);
    r.deleteKey(hkcu, key);
  }, skip: skip);

  test("Windows' own values: a DWORD, the 64-bit view, and a string read as a DWORD is refused", () {
    final r = windowsRegistry;
    const current = r'SOFTWARE\Microsoft\Windows NT\CurrentVersion';
    expect(r.readDword(RegistryHive.localMachine, current, 'CurrentMajorVersionNumber'), greaterThanOrEqualTo(10));
    expect(r.readString(RegistryHive.localMachine, current, 'ProductName', view64: true), isNotEmpty);
    expect(() => r.readDword(RegistryHive.localMachine, current, 'ProductName'), throwsA(isA<RegistryException>()));
    expect(r.readDword(hkcu, key, 'Missing'), isNull);
  }, skip: skip);

  test('what the app writes is REG_SZ, a NUL inside a string is refused, and access denied is not "not there"', () {
    final r = windowsRegistry;
    r.writeString(hkcu, key, 'Plain', 'x');
    expect(r.valueType(hkcu, key, 'Plain'), 1, reason: 'REG_SZ, never REG_EXPAND_SZ');
    expect(r.valueType(hkcu, key, 'Missing'), isNull);
    r.writeString(hkcu, key, 'Nul', 'https://pbx.fernhill.example\x00https://elsewhere.example');
    expect(
      () => r.readString(hkcu, key, 'Nul'),
      throwsA(isA<RegistryException>().having((e) => e.code, 'code', registryInvalidData)),
    );
    // Only the system may read SAM: an error with its code, never null
    expect(
      () => r.readString(RegistryHive.localMachine, r'SAM\SAM', null),
      throwsA(isA<RegistryException>().having((e) => e.code, 'code', 5)),
    );
  }, skip: skip);

  test("the app's start at sign-in and link handlers land where Windows looks, as REG_SZ", () async {
    final r = windowsRegistry;
    const run = r'Software\Microsoft\Windows\CurrentVersion\Run';
    const exe = r'C:\NeoPBX-test\neopbx.exe';
    final before = {
      for (final s in [...appLinkSchemes, ...phoneLinkSchemes])
        s: r.readString(hkcu, 'Software\\Classes\\$s\\shell\\open\\command', null),
    };
    final runBefore = r.readString(hkcu, run, 'NeoPBX');
    final d = DesktopIntegration(platform: TargetPlatform.windows, environment: const {}, executable: exe);
    try {
      await d.setAutostart(true);
      expect(r.readString(hkcu, run, 'NeoPBX'), '"$exe" --hidden');
      expect(r.valueType(hkcu, run, 'NeoPBX'), 1);
      expect(await d.autostartEnabled(), isTrue);
      await d.setAutostart(false);
      expect(r.readString(hkcu, run, 'NeoPBX'), isNull);
      expect(await d.autostartEnabled(), isFalse);

      await d.registerLinks(phoneLinks: true);
      for (final s in [...appLinkSchemes, ...phoneLinkSchemes]) {
        expect(r.readString(hkcu, 'Software\\Classes\\$s\\shell\\open\\command', null), '"$exe" "%1"', reason: s);
        expect(r.valueType(hkcu, 'Software\\Classes\\$s\\shell\\open\\command', null), 1, reason: s);
        expect(r.readString(hkcu, 'Software\\Classes\\$s', 'URL Protocol'), '', reason: s);
      }
      await d.registerLinks(phoneLinks: false);
      expect(r.readString(hkcu, r'Software\Classes\tel\shell\open\command', null), isNull);
    } finally {
      // The runner as it was
      if (runBefore != null) r.writeString(hkcu, run, 'NeoPBX', runBefore);
      for (final e in before.entries) {
        if (e.value == null) {
          r.deleteKey(hkcu, 'Software\\Classes\\${e.key}');
        } else {
          r.writeString(hkcu, 'Software\\Classes\\${e.key}\\shell\\open\\command', null, e.value!);
        }
      }
    }
  }, skip: skip);
}
