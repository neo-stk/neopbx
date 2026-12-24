import 'package:flutter/foundation.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/app/providers.dart';
import 'package:neopbx/core/platform/windows_registry.dart';
import 'package:neopbx/core/storage/stores.dart';
import 'package:neopbx/features/desktop/desktop_integration.dart';
import 'package:neopbx/features/desktop/desktop_providers.dart';
import 'package:neopbx/features/desktop/policy.dart';

import '../../support/fake_registry.dart';

const _run = r'Software\Microsoft\Windows\CurrentVersion\Run';
const _program = r'C:\Users\clara\AppData\Local\Programs\NeoPBX\neopbx-fax-printer.exe';
const _old =
    r'"C:\Users\clara\AppData\Roaming\NeoPBX\fax-printer\agent\neopbx-fax-printer.exe" run --background '
    r'--dir C:\Users\clara\AppData\Roaming\NeoPBX\fax-printer';

// The fax printer's start at the person's sign-in on Windows (#3060): the app makes it, for the
// installed program, and only for somebody who uses the fax printer.
void main() {
  late FakeRegistry registry;
  late PreferencesStore prefs;
  late DesktopPolicy policy;
  setUp(() {
    registry = FakeRegistry();
    prefs = MemoryPreferencesStore();
    policy = DesktopPolicy.none;
    debugDefaultTargetPlatformOverride = TargetPlatform.windows;
  });
  tearDown(() => debugDefaultTargetPlatformOverride = null);

  ProviderContainer app() {
    final c = ProviderContainer(
      overrides: [
        preferencesProvider.overrideWithValue(prefs),
        desktopPolicyProvider.overrideWith((ref) async => policy),
        desktopIntegrationProvider.overrideWithValue(
          DesktopIntegration(platform: TargetPlatform.windows, registry: registry, environment: const {}),
        ),
      ],
    );
    addTearDown(c.dispose);
    return c;
  }

  Future<bool> runs(ProviderContainer c) async {
    await c.read(desktopPolicyProvider.future);
    return (await c.read(desktopSettingsProvider.future)).faxRunsAtSignIn;
  }

  test('a new install starts nothing at sign-in by itself, though the fax printer is there', () async {
    final c = app();
    expect(await runs(c), isFalse);
    expect((await c.read(desktopSettingsProvider.future)).faxPrinter, isTrue);
  });

  test('the first printout switches it on, once and for the next start too', () async {
    final c = app();
    expect(await c.read(desktopSettingsProvider.notifier).faxPrinterUsed(), isTrue);
    expect(await runs(c), isTrue);
    expect(await c.read(desktopSettingsProvider.notifier).faxPrinterUsed(), isFalse);
    expect(await runs(app()), isTrue);
  });

  test('so does the person in Settings, and an administrator', () async {
    final c = app();
    await c.read(desktopSettingsProvider.notifier).setFaxPrinter(false);
    expect(await runs(c), isFalse);
    await c.read(desktopSettingsProvider.notifier).setFaxPrinter(true);
    expect(await runs(c), isTrue);
    await c.read(desktopSettingsProvider.notifier).setFaxBackground(false);
    expect(await runs(c), isFalse, reason: 'switched off by the person');

    prefs = MemoryPreferencesStore();
    policy = const DesktopPolicy(faxPrinter: true);
    expect(await runs(app()), isTrue);
  });

  test('somebody from 1.0.0 keeps it, and it names the installed program from then on', () async {
    registry.set(RegistryHive.currentUser, _run, 'NeoPBX Fax', _old);
    final c = app();
    expect(await runs(c), isTrue);
    c.read(desktopIntegrationProvider).setFaxAutostart([
      _program,
      'run',
      '--background',
      '--dir',
      r'C:\Users\Clara Fernhill\AppData\Roaming\NeoPBX\fax-printer',
      '--media=letter',
    ]);
    expect(
      registry.get(RegistryHive.currentUser, _run, 'NeoPBX Fax'),
      '"$_program" run --background '
      r'--dir "C:\Users\Clara Fernhill\AppData\Roaming\NeoPBX\fax-printer" --media=letter',
    );
    c.read(desktopIntegrationProvider).setFaxAutostart(null);
    expect(registry.get(RegistryHive.currentUser, _run, 'NeoPBX Fax'), isNull);
  });
}
