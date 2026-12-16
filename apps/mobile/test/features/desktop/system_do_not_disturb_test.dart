import 'package:flutter/foundation.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/core/platform/windows_registry.dart';
import 'package:neopbx/features/desktop/system_do_not_disturb.dart';

import '../../support/fake_registry.dart';

void main() {
  Future<({int exitCode, String stdout})> Function(String, List<String>) answers(Map<String, String> byExe) =>
      (exe, args) async {
        final out = byExe[exe];
        if (out == null) throw Exception('$exe not installed');
        return (exitCode: 0, stdout: out);
      };

  test('Windows: notifications or their sounds off is do not disturb; no answer is off', () async {
    const key = r'Software\Microsoft\Windows\CurrentVersion\Notifications\Settings';
    for (final (name, value, want) in [
      ('NOC_GLOBAL_SETTING_TOASTS_ENABLED', 0, true),
      ('NOC_GLOBAL_SETTING_ALLOW_NOTIFICATION_SOUND', 0, true),
      ('NOC_GLOBAL_SETTING_TOASTS_ENABLED', 1, false),
    ]) {
      final registry = FakeRegistry()..set(RegistryHive.currentUser, key, name, value);
      final d = SystemDoNotDisturb(platform: TargetPlatform.windows, registry: registry);
      expect(await d.active(), want, reason: '$name $value');
    }
    expect(await SystemDoNotDisturb(platform: TargetPlatform.windows, registry: FakeRegistry()).active(), isFalse);
    expect(
      await SystemDoNotDisturb(platform: TargetPlatform.windows, registry: FakeRegistry()..failing = true).active(),
      isFalse,
    );
  });

  test('Linux: GNOME banners off, or KDE do not disturb until later', () async {
    final now = DateTime.utc(2026, 12, 10, 9);
    expect(
      await SystemDoNotDisturb(platform: TargetPlatform.linux, run: answers({'gsettings': 'false\n'})).active(),
      isTrue,
    );
    expect(
      await SystemDoNotDisturb(platform: TargetPlatform.linux, run: answers({'gsettings': 'true\n'})).active(),
      isFalse,
    );
    expect(
      await SystemDoNotDisturb(
        platform: TargetPlatform.linux,
        clock: () => now,
        run: answers({'kreadconfig6': '2026-12-10T10:00:00Z\n'}),
      ).active(),
      isTrue,
    );
    expect(
      await SystemDoNotDisturb(
        platform: TargetPlatform.linux,
        clock: () => now,
        run: answers({'kreadconfig6': '2026-12-10T08:00:00Z\n'}),
      ).active(),
      isFalse,
      reason: 'over already',
    );
    expect(await SystemDoNotDisturb(platform: TargetPlatform.linux, run: answers({})).active(), isFalse);
  });

  test('macOS: an active Focus; unreadable means off', () async {
    const focus = '{"data":[{"storeAssertionRecords":[{"assertionDetails":{}}]}]}';
    expect(
      await SystemDoNotDisturb(
        platform: TargetPlatform.macOS,
        environment: const {'HOME': '/Users/clara'},
        readFile: (_) async => focus,
      ).active(),
      isTrue,
    );
    expect(SystemDoNotDisturb.macFocusActive('{"data":[{"storeAssertionRecords":[]}]}'), isFalse);
    expect(
      await SystemDoNotDisturb(
        platform: TargetPlatform.macOS,
        environment: const {'HOME': '/Users/clara'},
        readFile: (_) async => throw Exception('no access'),
      ).active(),
      isFalse,
    );
  });
}
