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
  if (updater == null) {
    return isPreviewVersion(ref.read(appVersionProvider))
        ? 'Updates: off (a preview build takes no updates)'
        : 'Updates: off (not installed from a package)';
  }
  final s = ref.read(updatesProvider);
  return 'Updates: kind=${updater.kind}, version=${updater.current}, '
      'ready=${s.ready?.update.version ?? 'none'}, problem=${s.problem?.name ?? 'none'}, '
      'checked=${s.checkedAt?.toUtc().toIso8601String() ?? 'not yet'}';
}

/// What a computer adds to the diagnostics: how the window sits, the tray,
/// the shortcuts, the policy file and do not disturb. Nothing that names a
/// person or a server.
final desktopDiagnosticsProvider = Provider<Future<List<String>> Function()>((ref) {
  return () async {
    final caps = await ref.read(dockCapabilitiesProvider.future);
    final policy = await ref.read(desktopPolicyProvider.future);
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
      'Policy file: server=${policy.server != null}, start_at_sign_in=${policy.startAtSignIn}, '
          'open_phone_links=${policy.openPhoneLinks}, shortcuts=${policy.shortcuts.length}, '
          'problems=${policy.problems.length}',
      for (final p in policy.problems) 'Policy file problem: $p',
      'System do not disturb: $dnd',
      _updates(ref),
    ];
  };
});
