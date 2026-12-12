import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:neopbx/core/phone_systems/phone_system.dart';
import 'package:neopbx/features/desktop/desktop_diagnostics.dart';
import 'package:neopbx/features/desktop/policy.dart';
import 'package:neopbx/features/settings/diagnostics_builder.dart';
import 'package:neopbx/features/settings/settings_providers.dart';

void main() {
  test('saved where the person says; a closed dialog saves nothing and is no error', () async {
    final dir = await Directory.systemTemp.createTemp('neopbx-diag');
    addTearDown(() => dir.delete(recursive: true));
    final asked = <String>[];
    final save = DesktopDiagnosticsExporter(
      ask: (name) async {
        asked.add(name);
        return '${dir.path}/$name';
      },
    );
    final path = await save.export(filename: 'neopbx-diagnostics.txt', content: 'NeoPBX diagnostics');
    expect(asked, ['neopbx-diagnostics.txt']);
    expect(File(path).readAsStringSync(), 'NeoPBX diagnostics');

    final closed = DesktopDiagnosticsExporter(ask: (_) async => null);
    expect(await closed.export(filename: 'x.txt', content: 'x'), '');
  });

  test('the desktop lines go in, without servers or addresses', () {
    final text = buildRedactedDiagnostics(
      timestamp: DateTime.utc(2026, 12, 10, 9),
      systems: PhoneSystems.empty,
      serverVersions: const {},
      themeMode: ThemeMode.system,
      locale: null,
      callSettings: const CallSettings(),
      notificationSettings: const NotificationSettings(),
      appLockSettings: const AppLockSettings(),
      permissions: null,
      desktop: const [
        'Window: x11Dock, edge_reserved=true',
        'Policy file problem: not JSON: pbx.example.com https://pbx.example.com',
      ],
    );
    expect(text, contains('Desktop:\n  - Window: x11Dock, edge_reserved=true'));
    expect(text, isNot(contains('https://pbx.example.com')));
  });

  test('the policy file\'s problems show as codes, a few of them, never the file\'s text', () {
    final policy = DesktopPolicy.parse(
      '{"server": "https://pbx.fernhill-it.de", "colour": 1, "Greta Hansen +49 30 23125 417": 2, '
      '"shortcuts": {"answer": "Ctrl+Shift+A", "hang_up": "Ctrl+Shift+A"}}',
    );
    final lines = policyDiagnosticLines(policy);
    expect(lines.first, contains('server=true'));
    expect(
      lines.skip(1),
      unorderedEquals([
        'Policy file problem: unknown_key:colour',
        'Policy file problem: unknown_key:?',
        'Policy file problem: shortcut_twice:answer',
        'Policy file problem: shortcut_twice:hang_up',
      ]),
    );
    final text = lines.join('\n');
    for (final s in ['fernhill', 'Greta', '23125']) {
      expect(text, isNot(contains(s)));
    }
    // A policy file that is there and not used: its reason's code.
    for (final code in ['file_owner', 'file_writable', 'file_link', 'file_unchecked', 'not_json']) {
      expect(policyDiagnosticLines(DesktopPolicy(problems: [code])), contains('Policy file problem: $code'));
    }
    // A problem that is not a code, and many of them.
    final odd = policyDiagnosticLines(
      DesktopPolicy(problems: ['not JSON: https://pbx.fernhill-it.de', ...List.filled(40, 'not_json')]),
    );
    expect(odd[1], 'Policy file problem: ?');
    expect(odd, hasLength(21));
  });
}
