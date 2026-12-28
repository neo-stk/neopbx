import 'dart:async';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:intl/intl.dart' as intl;
import 'package:material_ui/material_ui.dart';

import '../../core/display_time.dart';
import '../../design/design.dart';
import '../../l10n/l10n.dart';
import '../desktop/updates/desktop_updater.dart';
import 'app_updates.dart';
import 'stay_connected.dart';

/// Why an update did not go in, in one sentence.
String updateFailedText(AppLocalizations l10n, String reason, String version) => switch (reason) {
  'permission' => l10n.updateAllow,
  'busy' => l10n.updateBusy,
  'developer_verification' => l10n.updateDeveloper(version),
  'verification_network' => l10n.updateNetwork,
  'blocked' => l10n.updateBlocked,
  'no_space' => l10n.updateNoSpace,
  _ => l10n.desktopUpdateFailed(version),
};

/// The one notice of an update, above the app's pages: a version is ready,
/// and the button that installs it.
class UpdateReadyRow extends ConsumerWidget {
  const UpdateReadyRow({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = context.l10n;
    final updates = ref.watch(appUpdatesProvider);
    final ready = updates?.ready;
    if (updates == null || ready == null) return const SizedBox.shrink();
    final version = '${ready.update.version}';
    final failed = updates.failed;
    return Padding(
      key: const ValueKey('update-ready'),
      padding: const EdgeInsetsDirectional.fromSTEB(NeoSpace.s4, NeoSpace.s1, NeoSpace.s4, NeoSpace.s1),
      child: Row(
        children: [
          Expanded(
            child: NoticeBox(
              text: failed == null ? l10n.updateReady(version) : updateFailedText(l10n, failed, version),
              icon: NeoIcons.download,
            ),
          ),
          const SizedBox(width: NeoSpace.s2),
          NeoButton(
            label: failed == 'permission' ? l10n.updateAllowButton : l10n.updateInstall,
            onPressed: updates.installing ? null : () => unawaited(ref.read(appUpdatesProvider.notifier).install()),
          ),
        ],
      ),
    );
  }
}

/// The line above the app's pages after the app was stopped: since when
/// nothing rang. It stays until the person closes it.
class MissedSinceRow extends ConsumerWidget {
  const MissedSinceRow({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final since = ref.watch(missedSinceProvider);
    if (since == null) return const SizedBox.shrink();
    final l10n = context.l10n;
    final at = toDisplayTime(since);
    final now = toDisplayTime(DateTime.now());
    final today = at.year == now.year && at.month == now.month && at.day == now.day;
    final time = (today ? intl.DateFormat.Hm(l10n.localeName) : intl.DateFormat.MMMd(l10n.localeName).add_Hm()).format(
      at,
    );
    return Padding(
      key: const ValueKey('missed-since'),
      padding: const EdgeInsetsDirectional.fromSTEB(NeoSpace.s4, NeoSpace.s1, NeoSpace.s4, NeoSpace.s1),
      child: Row(
        children: [
          Expanded(
            child: NoticeBox(text: l10n.stayMissed(time), icon: NeoIcons.problem),
          ),
          NeoIconButton(
            icon: NeoIcons.close,
            label: l10n.close,
            onPressed: () => ref.read(missedSinceProvider.notifier).say(null),
          ),
        ],
      ),
    );
  }
}

/// Settings, "Updates": the version that waits, or when the app looks
/// again, and whether it downloads over Wi-Fi alone. Nothing in a build
/// that does not update itself.
class UpdatesSection extends ConsumerWidget {
  const UpdatesSection({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = context.l10n;
    final updates = ref.watch(appUpdatesProvider);
    if (updates == null) return const SizedBox.shrink();
    final controller = ref.read(appUpdatesProvider.notifier);
    final ready = updates.ready;
    final off = switch (updates.off) {
      UpdatesOff.otherApp => l10n.updateOtherApp,
      UpdatesOff.administrator => l10n.updateByAdmin,
      UpdatesOff.ownBuild => l10n.updateOwnBuild,
      null => null,
    };
    Widget note(String text) => Padding(
      key: const ValueKey('update-note'),
      padding: const EdgeInsets.symmetric(vertical: NeoSpace.s2),
      child: Text(text, style: NeoText.caption.copyWith(color: context.neo.ink2)),
    );
    final version = '${ready?.update.version ?? ''}';
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        GroupLabel(l10n.updateTitle),
        const Hairline(),
        if (off != null)
          note(off)
        else ...[
          if (ready != null)
            LineRow(
              key: const ValueKey('update-install'),
              icon: NeoIcons.download,
              label: l10n.desktopUpdateInstall(version),
              subtitle: updates.failed == null
                  ? l10n.updateInstallText
                  : updateFailedText(l10n, updates.failed!, version),
              opens: false,
              onPressed: updates.installing ? null : () => unawaited(controller.install()),
            )
          else
            LineRow(
              key: const ValueKey('update-look'),
              icon: NeoIcons.download,
              label: updates.looking ? l10n.updateLooking : l10n.updateLook,
              subtitle: switch (updates) {
                AppUpdatesState(looking: true) => null,
                AppUpdatesState(problem: UpdateProblem.badSignature) => l10n.desktopUpdateBadSignature,
                AppUpdatesState(problem: UpdateProblem.noPackage) => l10n.updateNoPackage,
                AppUpdatesState(problem: != null) => l10n.desktopUpdateCheckFailed,
                AppUpdatesState(waitsForWifi: final v?) => l10n.updateWaitsWifi('$v'),
                AppUpdatesState(checkedAt: != null) => l10n.updateUpToDate,
                _ => null,
              },
              opens: false,
              onPressed: updates.looking ? null : () => unawaited(controller.check(asked: true)),
            ),
          LineRow(
            key: const ValueKey('update-wifi-only'),
            icon: NeoIcons.wifi,
            label: l10n.updateWifiOnly,
            switchValue: updates.wifiOnly,
            onPressed: () => unawaited(controller.setWifiOnly(!updates.wifiOnly)),
          ),
        ],
      ],
    );
  }
}

/// The switch "Stay connected for calls". Null-safe to place anywhere: it
/// shows only where the app can stay connected.
class StayConnectedRow extends ConsumerWidget {
  const StayConnectedRow({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = context.l10n;
    final on = ref.watch(stayConnectedProvider).value;
    if (on == null) return const SizedBox.shrink();
    return LineRow(
      key: const ValueKey('stay-connected'),
      icon: NeoIcons.keepRunning,
      label: l10n.staySetting,
      subtitle: on ? l10n.staySettingText : l10n.pushOnlyWhileOpen,
      switchValue: on,
      onPressed: () => unawaited(ref.read(stayConnectedProvider.notifier).set(!on)),
    );
  }
}
