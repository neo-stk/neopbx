import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';

import '../../core/platform/desktop_window.dart';
import '../../design/design.dart';
import '../../l10n/l10n.dart';
import '../calls/call_providers.dart';
import '../fax/fax_providers.dart';
import '../settings/setting_target.dart';
import 'desktop_providers.dart';
import 'policy.dart';
import 'strip/strip_state.dart';
import 'tray/tray_providers.dart';
import 'updates/desktop_updater.dart';
import 'updates/update_providers.dart';
import 'window/window_layout.dart';

/// Settings of the computer: start at sign-in, docking to a screen edge and
/// phone links. Shown on Windows, macOS and Linux only.
class DesktopSettingsSection extends ConsumerWidget {
  const DesktopSettingsSection({required this.target, super.key});

  final SettingTarget target;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = context.l10n;
    final settings = ref.watch(desktopSettingsProvider).value;
    if (settings == null) return const SizedBox.shrink();
    final controller = ref.read(desktopSettingsProvider.notifier);
    final mode = ref.watch(dockCapabilitiesProvider).value?.mode;
    final policy = ref.watch(desktopPolicyProvider).value ?? DesktopPolicy.none;
    // The administrator's server only: a flag of the start is not theirs.
    final preset = ref.watch(presetServerProvider).value;
    final presetHost = preset?.source == PresetSource.policy ? serverHostText(preset!.server) : null;
    final updates = ref.watch(updatesProvider);
    final update = updates.ready;
    // Never during a call or while a fax is being sent (P155)
    final busy = ref.watch(currentCallProvider).value != null || ref.watch(faxUploadsProvider) > 0;
    // One sentence where the system does not give the strip all it wants.
    final note = switch (mode) {
      DockMode.window => l10n.desktopStripNoDock,
      DockMode.floating => l10n.desktopStripMacCovers,
      _ => null,
    };
    final docks = ref.watch(dockCapabilitiesProvider).value?.docks ?? false;
    final docked = settings.dockToEdge && docks;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: <Widget>[
        if (policy.refusedReason case final reason?)
          Padding(
            key: const ValueKey('desktop-policy-refused'),
            padding: const EdgeInsets.symmetric(vertical: NeoSpace.s2),
            child: Text(
              switch (policy.unread) {
                UnreadPolicy.closed => l10n.desktopPolicyClosed,
                UnreadPolicy.lastKnown => l10n.desktopPolicyLastKnown,
                null => l10n.desktopPolicyRefused,
              }(switch (reason) {
                'file_owner' => l10n.desktopPolicyReasonOwner,
                'file_writable' || 'file_access_list' => l10n.desktopPolicyReasonWritable,
                'file_link' => l10n.desktopPolicyReasonLink,
                'file_too_large' => l10n.desktopPolicyReasonSize,
                'file_unchecked' => l10n.desktopPolicyReasonUnchecked,
                'not_json' || 'not_object' || 'file_not_utf8' => l10n.desktopPolicyReasonJson,
                _ => l10n.desktopPolicyReasonOther,
              }),
              style: NeoText.caption.copyWith(color: context.neo.ink2),
            ),
          ),
        if (presetHost != null)
          Padding(
            key: const ValueKey('desktop-preset-server'),
            padding: const EdgeInsets.symmetric(vertical: NeoSpace.s2),
            child: Text(l10n.signInPresetServer(presetHost), style: NeoText.caption.copyWith(color: context.neo.ink2)),
          ),
        if (update?.update.version ?? updates.inPlace case final version? when updates.failed == null)
          LineRow(
            key: const ValueKey('desktop-update-install'),
            icon: NeoIcons.desktop,
            label: updates.inPlace != null ? l10n.desktopUpdateRestart : l10n.desktopUpdateInstall('$version'),
            opens: false,
            onPressed: busy ? null : () => unawaited(ref.read(updatesProvider.notifier).installNow()),
          ),
        if (switch (updates) {
              UpdateState(othersOpen: true) => l10n.desktopUpdateOthersOpen,
              UpdateState(failed: _?, failedReason: 'others_open') => l10n.desktopUpdateOthersOpen,
              UpdateState(failed: _?, failedReason: 'locked') => l10n.desktopUpdateLocked,
              UpdateState(failed: _?, failedReason: 'waiting') => l10n.desktopUpdateWaiting,
              UpdateState(failed: _?, failedReason: 'interrupted') => l10n.desktopUpdateInterrupted,
              UpdateState(failed: _?, failedReason: 'no_space') => l10n.desktopUpdateNoSpace,
              UpdateState(failed: final v?) => l10n.desktopUpdateFailed('$v'),
              UpdateState(byAdministrator: final v?) => l10n.desktopUpdateByAdmin('$v'),
              UpdateState(cannotReplace: true) =>
                defaultTargetPlatform == TargetPlatform.macOS
                    ? l10n.desktopUpdateMoveApp
                    : l10n.desktopUpdateNotWritable,
              UpdateState(problem: UpdateProblem.badSignature) => l10n.desktopUpdateBadSignature,
              UpdateState(
                problem: UpdateProblem.badManifest || UpdateProblem.badDownload || UpdateProblem.unreachable,
              ) =>
                l10n.desktopUpdateCheckFailed,
              _ => null,
            }
            case final note?)
          Padding(
            key: const ValueKey('desktop-update-note'),
            padding: const EdgeInsets.symmetric(vertical: NeoSpace.s2),
            child: Text(note, style: NeoText.caption.copyWith(color: context.neo.ink2)),
          ),
        if (policy.updates != false && selfInstalling.contains(ref.watch(updaterProvider)?.kind))
          LineRow(
            key: const ValueKey('desktop-updates-install'),
            icon: NeoIcons.restart,
            label: l10n.desktopUpdateByItself,
            subtitle: policy.updatesInstall != null ? l10n.desktopPolicySet : null,
            switchValue: settings.updatesInstall,
            onPressed: policy.updatesInstall != null
                ? null
                : () => unawaited(controller.setUpdatesInstall(!settings.updatesInstall)),
          ),
        LineRow(
          key: const ValueKey('desktop-start-at-sign-in'),
          icon: NeoIcons.desktop,
          label: l10n.desktopStartup,
          subtitle: policy.startAtSignIn != null ? l10n.desktopPolicySet : null,
          switchValue: settings.startAtSignIn,
          onPressed: policy.startAtSignIn != null
              ? null
              : () => unawaited(controller.setStartAtSignIn(!settings.startAtSignIn)),
        ),
        // Only while the system shows the tray: without it, closing quits.
        if (ref.watch(trayShownProvider))
          LineRow(
            key: const ValueKey('desktop-keep-in-tray'),
            icon: NeoIcons.keepRunning,
            label: l10n.desktopCloseToTray,
            switchValue: settings.keepInTray,
            onPressed: () => unawaited(controller.setKeepInTray(!settings.keepInTray)),
          ),
        LineRow(
          key: const ValueKey('desktop-open-links'),
          icon: NeoIcons.call,
          label: l10n.desktopPhoneLinks,
          subtitle: policy.openPhoneLinks != null ? l10n.desktopPolicySet : null,
          switchValue: settings.openPhoneLinks,
          onPressed: policy.openPhoneLinks != null
              ? null
              : () => unawaited(controller.setOpenPhoneLinks(!settings.openPhoneLinks)),
        ),
        // Docking only where the system can do it right (P87: off by default).
        if (docks) ...[
          const SizedBox(height: NeoSpace.s3),
          LineRow(
            key: const ValueKey('desktop-dock'),
            icon: NeoIcons.dock,
            label: l10n.desktopDockToEdge,
            switchValue: docked,
            onPressed: () => unawaited(
              docked
                  ? controller.setDock(false)
                  : turnOnDocking(context, window: ref.read(desktopWindowProvider), controller: controller),
            ),
          ),
          if (docked) ...[
            for (final edge in DockEdge.values)
              OptionRow(
                key: ValueKey('desktop-edge-${edge.name}'),
                title: edge == DockEdge.left ? l10n.desktopStripEdgeLeft : l10n.desktopStripEdgeRight,
                selected: settings.edge == edge,
                onPressed: () => unawaited(controller.setEdge(edge)),
              ),
            LineRow(
              key: const ValueKey('desktop-ask-before-call'),
              icon: NeoIcons.call,
              label: l10n.desktopStripAskBeforeCall,
              switchValue: settings.askBeforeStripCall,
              onPressed: () => unawaited(controller.setAskBeforeStripCall(!settings.askBeforeStripCall)),
            ),
            if (note != null)
              Padding(
                key: const ValueKey('desktop-dock-note'),
                padding: const EdgeInsets.symmetric(vertical: NeoSpace.s2),
                child: Text(note, style: NeoText.caption.copyWith(color: context.neo.ink2)),
              ),
          ],
        ],
      ].map(target.mark).toList(),
    );
  }
}

/// Turns docking on: at an outer edge of the window's screen by itself, or,
/// where another monitor begins at both sides, after the person picked a
/// screen and an edge. Nothing docks before.
Future<void> turnOnDocking(
  BuildContext context, {
  required DesktopWindow window,
  required DesktopSettingsController controller,
}) async {
  final screens = await window.screens();
  final frame = await window.frame();
  if (screens.isEmpty) {
    await controller.setDock(true);
    return;
  }
  final here = screenAt(screens, frame?.center ?? screens.first.work.center);
  final edge = outerEdge(screens, here);
  if (edge != null) {
    await controller.setDock(true, edge: edge, screen: here.bounds);
    return;
  }
  if (!context.mounted) return;
  final pick = await pickDockPlace(context, screens);
  if (pick != null) await controller.setDock(true, edge: pick.edge, screen: pick.screen.bounds);
}

/// Asks for the screen and the edge to dock at.
Future<({ScreenInfo screen, DockEdge edge})?> pickDockPlace(BuildContext context, List<ScreenInfo> screens) {
  final l10n = context.l10n;
  final ordered = [...screens]..sort((a, b) => a.bounds.left.compareTo(b.bounds.left));
  // Nothing picked at first: one click on Dock must not dock between two
  // monitors. Picking a screen picks its outer edge with it.
  ScreenInfo? screen;
  DockEdge? edge;
  return showNeoSheet<({ScreenInfo screen, DockEdge edge})>(
    context: context,
    builder: (sheetContext, bottom) => StatefulBuilder(
      builder: (context, setState) => NeoSheet(
        key: const ValueKey('desktop-dock-pick'),
        title: l10n.desktopDockWhere,
        bottom: bottom,
        body: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          mainAxisSize: MainAxisSize.min,
          children: [
            Text(l10n.desktopDockWhereText, style: NeoText.body.copyWith(color: context.neo.ink2)),
            const SizedBox(height: NeoSpace.s3),
            for (final (i, s) in ordered.indexed)
              OptionRow(
                key: ValueKey('desktop-dock-screen-$i'),
                title: s.primary ? l10n.desktopDockMainScreen : l10n.desktopDockScreen('${i + 1}'),
                subtitle: '${(s.bounds.width / s.scale).round()} × ${(s.bounds.height / s.scale).round()}',
                selected: s == screen,
                onPressed: () => setState(() {
                  screen = s;
                  edge = outerEdge(screens, s) ?? edge;
                }),
              ),
            const SizedBox(height: NeoSpace.s3),
            for (final e in DockEdge.values)
              OptionRow(
                key: ValueKey('desktop-dock-edge-${e.name}'),
                title: e == DockEdge.left ? l10n.desktopStripEdgeLeft : l10n.desktopStripEdgeRight,
                selected: e == edge,
                onPressed: () => setState(() => edge = e),
              ),
          ],
        ),
        actions: [
          NeoButton(
            key: const ValueKey('desktop-dock-confirm'),
            label: l10n.desktopDock,
            kind: NeoButtonKind.lime,
            onPressed: screen == null || edge == null
                ? null
                : () => Navigator.of(sheetContext).pop((screen: screen!, edge: edge!)),
          ),
        ],
      ),
    ),
  );
}
