import 'dart:io';

import 'package:file_selector/file_selector.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/platform/diagnostics_exporter.dart';
import 'policy.dart';
import 'shortcuts/global_shortcuts.dart';
import 'strip/strip_state.dart';
import 'system_do_not_disturb.dart';
import 'tray/tray_providers.dart';
import 'updates/update_providers.dart';

/// A computer saves the diagnostics where the person says, in the system's
/// save dialog. A closed dialog saves nothing and is no error: the answer
/// is then empty.
class DesktopDiagnosticsExporter implements DiagnosticsExporter {
  DesktopDiagnosticsExporter({Future<String?> Function(String suggestedName)? ask})
    : _ask = ask ?? ((name) async => (await getSaveLocation(suggestedName: name))?.path);

  final Future<String?> Function(String suggestedName) _ask;

  @override
  Future<String> export({required String filename, required String content}) async {
    final path = await _ask(filename);
    if (path == null || path.isEmpty) return '';
    await File(path).writeAsString(content);
    return path;
  }
}

String _updates(Ref ref) {
  final updater = ref.read(updaterProvider);
  if (updater == null) return 'Updates: off (${ref.read(updaterOffProvider) ?? 'unknown'})';
  final s = ref.read(updatesProvider);
  return 'Updates: kind=${updater.kind}, version=${updater.current}, '
      'ready=${s.ready?.update.version ?? 'none'}, ${s.inPlace == null ? '' : 'in_place=${s.inPlace}, '}problem=${s.problem?.name ?? 'none'}, '
      'checked=${s.checkedAt?.toUtc().toIso8601String() ?? 'not yet'}';
}

/// What a computer adds to the diagnostics: how the window sits, the tray,
/// the shortcuts, the policy file and do not disturb. Nothing that names a
/// person or a server.
final desktopDiagnosticsProvider = Provider<Future<List<String>> Function()>((ref) {
  return () async {
    final caps = await ref.read(dockCapabilitiesProvider.future);
    final policy = await ref.read(desktopPolicyProvider.future);
    final machine = await ref.read(machineServerProvider.future);
    final keys = ref.read(hotkeySettingsProvider).value ?? const {};
    final taken = ref.read(shortcutConflictsProvider);
    final shortcutsSupported = await ref.read(globalShortcutsSupportedProvider.future);
    var dnd = 'unknown';
    try {
      dnd = '${await SystemDoNotDisturb().active()}';
    } on Object {
      // Left unknown.
    }
    return [
      'Window: ${caps.mode.name}, edge_reserved=${caps.reservesEdge}',
      'Tray: shown=${ref.read(trayShownProvider)}',
      'Shortcuts: supported=$shortcutsSupported, set=${keys.keys.map((a) => a.name).join('+')}, '
          'taken=${taken.map((a) => a.name).join('+')}',
      ...policyDiagnosticLines(policy),
      if (Platform.isWindows) machineServerDiagnosticLine(machine),
      'System do not disturb: $dnd',
      _updates(ref),
    ];
  };
});

/// The MSI's server in the diagnostics, without the server: whether there is
/// one, and whether it was refused (plain http, a malformed address), which
/// the app otherwise does not say.
String machineServerDiagnosticLine(MachineServer machine) =>
    'MSI server: ${machine.server != null
        ? 'set'
        : machine.refused
        ? 'refused, not an https address'
        : 'none'}';

/// The policy file's lines of the diagnostics: what it sets, without the
/// server, and its problems as codes, at most [maxProblems] of them. A
/// problem that is not a code shows as `?`.
List<String> policyDiagnosticLines(DesktopPolicy policy, {int maxProblems = 20}) {
  final code = RegExp(r'^[a-z_]{1,40}(:[A-Za-z0-9_.?]{1,48})?$');
  return [
    'Policy file: server=${policy.server != null}, start_at_sign_in=${policy.startAtSignIn}, '
        'open_phone_links=${policy.openPhoneLinks}, shortcuts=${policy.shortcuts.length}, '
        'updates=${policy.updates}, update_channel=${policy.updateChannel}, update_install=${policy.updatesInstall}, '
        'problems=${policy.problems.length}',
    for (final p in policy.problems.take(maxProblems)) 'Policy file problem: ${code.hasMatch(p) ? p : '?'}',
  ];
}
