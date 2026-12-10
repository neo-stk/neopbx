import 'dart:async';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';

import '../../core/platform/desktop_window.dart';
import '../../design/design.dart';
import '../../l10n/l10n.dart';
import '../calls/call_providers.dart';
import 'call_page_settings.dart';
import 'desktop_providers.dart';
import 'policy.dart';
import 'shortcuts/shortcut_settings.dart';
import 'strip/strip_state.dart';
import 'updates/update_providers.dart';

/// Settings of the computer: start at sign-in and phone links. Shown on
/// Windows, macOS and Linux only.
class DesktopSettingsSection extends ConsumerWidget {
  const DesktopSettingsSection({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = context.l10n;
    final settings = ref.watch(desktopSettingsProvider).value;
    if (settings == null) return const SizedBox.shrink();
    final controller = ref.read(desktopSettingsProvider.notifier);
    final mode = ref.watch(dockCapabilitiesProvider).value?.mode;
    final policy = ref.watch(desktopPolicyProvider).value ?? DesktopPolicy.none;
    final update = ref.watch(updatesProvider).ready;
    final inCall = ref.watch(currentCallProvider).value != null;
    // One sentence where the system does not give the strip all it wants.
    final note = switch (mode) {
      DockMode.window => l10n.desktopStripNoDock,
      DockMode.floating => l10n.desktopStripMacCovers,
      _ => null,
    };
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        if (policy.locksSomething)
          Padding(
            key: const ValueKey('desktop-policy-note'),
            padding: const EdgeInsets.symmetric(vertical: NeoSpace.s2),
            child: Text(l10n.desktopPolicyNote, style: NeoText.caption.copyWith(color: context.neo.ink2)),
          ),
        if (update != null)
          LineRow(
            key: const ValueKey('desktop-update-install'),
            icon: NeoIcons.desktop,
            label: l10n.desktopUpdateInstall('${update.update.version}'),
            opens: false,
            // Never during a call.
            onPressed: inCall ? null : () => unawaited(ref.read(updatesProvider.notifier).installNow()),
          ),
        GroupLabel(l10n.desktopStartTitle),
        const Hairline(),
        LineRow(
          key: const ValueKey('desktop-start-at-sign-in'),
          icon: NeoIcons.desktop,
          label: l10n.desktopStartAtSignIn,
          switchValue: settings.startAtSignIn,
          onPressed: policy.startAtSignIn != null
              ? null
              : () => unawaited(controller.setStartAtSignIn(!settings.startAtSignIn)),
        ),
        GroupLabel(l10n.desktopStripEdge),
        const Hairline(),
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
        const ShortcutSettings(),
        const CallPageSettingsView(),
        LineRow(
          key: const ValueKey('desktop-open-links'),
          icon: NeoIcons.call,
          label: l10n.desktopOpenLinks,
          switchValue: settings.openPhoneLinks,
          onPressed: policy.openPhoneLinks != null
              ? null
              : () => unawaited(controller.setOpenPhoneLinks(!settings.openPhoneLinks)),
        ),
      ],
    );
  }
}
