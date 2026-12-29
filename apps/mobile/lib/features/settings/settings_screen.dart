import 'dart:async';

import 'package:flutter/foundation.dart' show TargetPlatform, defaultTargetPlatform;
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:material_ui/material_ui.dart';

import '../../app/providers.dart';
import '../../core/api/api_caller.dart';
import '../../core/api/app_session.dart';
import '../../core/api/http_api_caller.dart';
import '../../core/logging/app_log.dart';
import '../../core/phone_systems/phone_system.dart';
import '../../core/platform/app_permissions.dart';
import '../../core/platform/app_security.dart';
import '../../core/platform/desktop_platform.dart';
import '../../core/platform/diagnostics_exporter.dart';
import '../../core/platform/managed_authorities.dart';
import '../../design/design.dart';
import '../../l10n/l10n.dart';
import '../calls/call_providers.dart';
import '../desktop/desktop_diagnostics.dart';
import '../desktop/desktop_providers.dart';
import '../desktop/desktop_tone_player.dart';
import '../desktop/policy.dart';
import '../desktop/shortcuts/global_shortcuts.dart';
import '../desktop/strip/strip_state.dart';
import '../desktop/tray/tray_providers.dart';
import '../fax/fax_providers.dart';
import '../fax/fax_sender.dart';
import '../fax/fax_widgets.dart';
import '../push/push_providers.dart';
import '../shell/home_shell.dart';
import '../status/status_repository.dart';
import '../status/status_view.dart';
import '../updates/stay_connected.dart';
import '../updates/update_widgets.dart';
import 'account_security_repository.dart';
import 'audio_test_panel.dart';
import 'call_audio_service.dart';
import 'desktop_settings.dart';
import 'diagnostics_builder.dart';
import 'setting_target.dart';
import 'settings_providers.dart';

class SettingsScreen extends ConsumerStatefulWidget {
  const SettingsScreen({super.key, this.onClose});

  /// Closes the page where it is not a route of its own (the desktop's
  /// column); null pops the route.
  final VoidCallback? onClose;

  @override
  ConsumerState<SettingsScreen> createState() => _SettingsScreenState();
}

class _SettingsScreenState extends ConsumerState<SettingsScreen> {
  String? _securityNotice;
  String? _diagnosticsNotice;
  bool _diagnosticsIsError = false;
  bool _exportingDiagnostics = false;

  Future<void> _toggleAppLock(bool enable) async {
    final l10n = context.l10n;
    final bio = ref.read(biometricAuthenticatorProvider);
    final supported = await bio.isSupported();
    if (!mounted) return;
    if (!enable) {
      if (supported) {
        final ok = await ref
            .read(appLockSettingsProvider.notifier)
            .authenticateForToggle(localizedReason: l10n.settingsAppLockedReason);
        if (!mounted || !ok) return;
      }
      setState(() => _securityNotice = null);
      await ref.read(appLockSettingsProvider.notifier).setEnabled(false);
      return;
    }
    if (!supported) {
      setState(
        () => _securityNotice = isDesktopPlatform ? l10n.desktopAppLockUnavailable : l10n.settingsAppLockUnavailable,
      );
      return;
    }
    final ok = await ref
        .read(appLockSettingsProvider.notifier)
        .authenticateForToggle(localizedReason: l10n.settingsAppLockedReason);
    if (!mounted || !ok) return;
    setState(() => _securityNotice = null);
    await ref.read(appLockSettingsProvider.notifier).setEnabled(true);
  }

  /// The output a computer rings on (#1291): the system's own, or one of
  /// the outputs the system names.
  Future<void> _pickRingDevice(BuildContext anchor, CallSettings current, List<SoundDevice> known) async {
    final l10n = context.l10n;
    // The outputs as they are now: a speaker plugged in since Settings opened.
    ref.invalidate(soundDevicesProvider);
    final devices = await ref.read(soundDevicesProvider.future).catchError((Object _) => known);
    if (!mounted || !anchor.mounted) return;
    var selected = current.ringDevice;
    void pick(String? id) =>
        unawaited(ref.read(callSettingsProvider.notifier).updateSettings((s) => s.copyWith(ringDevice: () => id)));
    await showNeoSheet<void>(
      context: context,
      anchor: anchor,
      builder: (context, bottom) => StatefulBuilder(
        builder: (context, setSheetState) => NeoSheet(
          key: const ValueKey('ring-device-sheet'),
          title: l10n.desktopRingDevice,
          bottom: bottom,
          body: Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              const Hairline(),
              OptionRow(
                title: l10n.desktopSameAsComputer,
                selected: selected == null,
                onPressed: () {
                  setSheetState(() => selected = null);
                  pick(null);
                },
              ),
              for (final d in devices)
                OptionRow(
                  title: d.name,
                  selected: selected == d.id,
                  onPressed: () {
                    setSheetState(() => selected = d.id);
                    pick(d.id);
                  },
                ),
            ],
          ),
        ),
      ),
    );
  }

  Future<void> _pickRingTone(BuildContext anchor, CallSettings current) async {
    final l10n = context.l10n;
    final audio = ref.read(callAudioServiceProvider);
    var previewing = false;
    var selected = current.ringTone;
    await showNeoSheet<void>(
      context: context,
      anchor: anchor,
      builder: (context, bottom) => StatefulBuilder(
        builder: (context, setSheetState) => NeoSheet(
          title: l10n.settingsRingTone,
          bottom: bottom,
          body: Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              const Hairline(),
              for (final tone in RingToneChoice.values)
                OptionRow(
                  title: _ringToneLabel(l10n, tone),
                  selected: tone == selected,
                  onPressed: () {
                    setSheetState(() => selected = tone);
                    unawaited(
                      ref.read(callSettingsProvider.notifier).updateSettings((s) => s.copyWith(ringTone: tone)),
                    );
                  },
                ),
            ],
          ),
          actions: [
            NeoButton(
              label: previewing ? l10n.settingsStopTest : l10n.settingsPlayTone,
              icon: NeoIcons.audio,
              height: bottom ? 48 : 44,
              onPressed: () async {
                if (previewing) {
                  await audio.stopRingTone();
                  setSheetState(() => previewing = false);
                } else {
                  await audio.playRingTone(selected);
                  setSheetState(() => previewing = true);
                }
              },
            ),
            NeoButton(
              label: l10n.commonDone,
              kind: NeoButtonKind.primary,
              height: bottom ? 48 : 44,
              onPressed: () => Navigator.of(context).maybePop(),
            ),
          ],
        ),
      ),
    );
    if (previewing) await audio.stopRingTone();
  }

  Future<void> _pickDefaultRoute(BuildContext anchor, CallSettings current) async {
    final l10n = context.l10n;
    final routes = await ref.read(callAudioServiceProvider).availableRoutes();
    if (!mounted || !anchor.mounted) return;
    await showNeoSheet<void>(
      context: context,
      anchor: anchor,
      builder: (context, bottom) => Consumer(
        builder: (context, ref, _) {
          final route = ref.watch(callSettingsProvider).value?.defaultRoute ?? current.defaultRoute;
          return NeoSheet(
            title: l10n.settingsDefaultRoute,
            bottom: bottom,
            body: Column(
              children: [
                const Hairline(),
                for (final r in routes)
                  OptionRow(
                    title: _routeLabel(l10n, r),
                    selected: r == route,
                    onPressed: () => unawaited(
                      ref.read(callSettingsProvider.notifier).updateSettings((s) => s.copyWith(defaultRoute: r)),
                    ),
                  ),
              ],
            ),
            actions: [
              NeoButton(
                label: l10n.commonDone,
                kind: NeoButtonKind.primary,
                height: bottom ? 48 : 44,
                onPressed: () => Navigator.of(context).maybePop(),
              ),
            ],
          );
        },
      ),
    );
  }

  Future<void> _pickLanguage(BuildContext anchor) async {
    final l10n = context.l10n;
    await showNeoSheet<void>(
      context: context,
      anchor: anchor,
      builder: (context, bottom) => Consumer(
        builder: (context, ref, _) {
          final locale = ref.watch(localeProvider).value;
          return NeoSheet(
            title: l10n.settingsLanguage,
            bottom: bottom,
            body: Column(
              children: [
                const Hairline(),
                OptionRow(
                  title: isDesktopPlatform ? l10n.desktopSameAsComputer : l10n.settingsSameAsPhone,
                  selected: locale == null,
                  onPressed: () => unawaited(ref.read(localeProvider.notifier).set(null)),
                ),
                for (final l in appLocales)
                  OptionRow(
                    title: localeNames[localeTag(l)] ?? localeTag(l),
                    selected: locale != null && localeTag(locale) == localeTag(l),
                    onPressed: () => unawaited(ref.read(localeProvider.notifier).set(l)),
                  ),
              ],
            ),
            actions: [
              NeoButton(
                label: l10n.commonDone,
                kind: NeoButtonKind.primary,
                height: bottom ? 48 : 44,
                onPressed: () => Navigator.of(context).maybePop(),
              ),
            ],
          );
        },
      ),
    );
  }

  Future<void> _pickLockTimeout(BuildContext anchor, AppLockSettings current) async {
    final l10n = context.l10n;
    await showNeoSheet<void>(
      context: context,
      anchor: anchor,
      builder: (context, bottom) => Consumer(
        builder: (context, ref, _) {
          final timeout = ref.watch(appLockSettingsProvider).value?.timeoutSeconds ?? current.timeoutSeconds;
          return NeoSheet(
            title: l10n.settingsAppLockAfter,
            bottom: bottom,
            body: Column(
              children: [
                const Hairline(),
                for (final seconds in appLockTimeouts)
                  OptionRow(
                    title: _lockTimeoutLabel(l10n, seconds),
                    selected: seconds == timeout,
                    onPressed: () => unawaited(ref.read(appLockSettingsProvider.notifier).setTimeoutSeconds(seconds)),
                  ),
              ],
            ),
            actions: [
              NeoButton(
                label: l10n.commonDone,
                kind: NeoButtonKind.primary,
                height: bottom ? 48 : 44,
                onPressed: () => Navigator.of(context).maybePop(),
              ),
            ],
          );
        },
      ),
    );
  }

  Future<void> _confirmSignOutPhone() async {
    final l10n = context.l10n;
    final activeName = ref.read(activeSystemProvider)?.name ?? 'NeoPBX';
    final systems = ref.read(phoneSystemsProvider).value?.systems ?? const <PhoneSystem>[];
    final signedInNames = systems.where((system) => system.signedIn).map((system) => system.name);
    final yes = await showNeoSheet<bool>(
      context: context,
      builder: (context, bottom) => NeoSheet(
        title: isDesktopPlatform ? l10n.desktopSignOutComputer : l10n.settingsSignOutPhone,
        bottom: bottom,
        body: Text(
          isDesktopPlatform
              ? l10n.desktopSignOutComputerConfirm(signedInNames.join(', '))
              : l10n.settingsSignOutPhoneConfirm(activeName),
          style: NeoText.body.copyWith(color: context.neo.ink),
        ),
        actions: [
          NeoButton(label: l10n.cancel, height: bottom ? 48 : 44, onPressed: () => Navigator.of(context).pop(false)),
          NeoButton(
            label: l10n.signOut,
            kind: NeoButtonKind.primary,
            height: bottom ? 48 : 44,
            onPressed: () => Navigator.of(context).pop(true),
          ),
        ],
      ),
    );
    if (!(yes ?? false) || !mounted) return;
    final controller = ref.read(phoneSystemsProvider.notifier);
    // All at once: a keyring that waits at its unlock prompt for one does not hold the others (#1833)
    await Future.wait([
      for (final s in systems)
        if (s.signedIn) controller.signOut(s.id),
    ]);
  }

  /// What happened to the last calls: why one had no sound or ended.
  Future<List<String>> _callDiagnostics() async {
    try {
      return await ref.read(callDiagnosticsLinesProvider)().timeout(const Duration(seconds: 3));
    } on Object {
      return const <String>[];
    }
  }

  Future<List<String>> _desktopDiagnostics() async {
    try {
      return await ref.read(desktopDiagnosticsProvider)();
    } on Object catch (e) {
      return ['desktop details unavailable: ${e.runtimeType}'];
    }
  }

  Future<void> _saveDiagnostics() async {
    final l10n = context.l10n;
    setState(() {
      _exportingDiagnostics = true;
      _diagnosticsNotice = null;
      _diagnosticsIsError = false;
    });
    final now = ref.read(settingsClockProvider)();
    final content = buildRedactedDiagnostics(
      timestamp: now,
      systems: ref.read(phoneSystemsProvider).value ?? PhoneSystems.empty,
      serverVersions: ref.read(serverVersionsProvider).value ?? const {},
      themeMode: ref.read(themeModeProvider).value ?? ThemeMode.system,
      locale: ref.read(localeProvider).value,
      callSettings: ref.read(callSettingsProvider).value ?? const CallSettings(),
      notificationSettings: ref.read(notificationSettingsProvider).value ?? const NotificationSettings(),
      appLockSettings: ref.read(appLockSettingsProvider).value ?? const AppLockSettings(),
      permissions: ref.read(permissionsProvider).value,
      recentEvents: await _callDiagnostics(),
      desktop: isDesktopPlatform ? await _desktopDiagnostics() : const [],
      authorities: managedAuthorities.notes,
      sessionNotes: ref.read(spentTokenNotesProvider)?.problem,
    );
    final stamp = now.toUtc().toIso8601String().replaceAll(':', '-').split('.').first;
    try {
      final savedPath = await ref
          .read(diagnosticsExporterProvider)
          .export(filename: 'neopbx-diagnostics-$stamp.txt', content: content);
      if (!mounted) return;
      setState(() {
        _exportingDiagnostics = false;
        // A closed save dialog (a computer) saved nothing and says nothing.
        _diagnosticsNotice = savedPath.isEmpty ? null : l10n.settingsDiagnosticsSaved(savedPath);
        _diagnosticsIsError = false;
      });
    } on Object {
      if (!mounted) return;
      setState(() {
        _exportingDiagnostics = false;
        _diagnosticsNotice = l10n.settingsDiagnosticsFailed;
        _diagnosticsIsError = true;
      });
    }
  }

  @override
  Widget build(BuildContext context) {
    final l10n = context.l10n;
    final c = context.neo;
    final isTablet = NeoLayout.of(context).isTablet;
    final systems = ref.watch(phoneSystemsProvider).value ?? PhoneSystems.empty;
    final mode = ref.watch(themeModeProvider).value ?? ThemeMode.system;
    final locale = ref.watch(localeProvider).value;
    final callSettings = ref.watch(callSettingsProvider).value ?? const CallSettings();
    final ringDevices = ref.watch(soundDevicesProvider).value ?? const <SoundDevice>[];
    final ringFellBack = ref.watch(soundFellBackProvider);
    final notifySettings = ref.watch(notificationSettingsProvider).value ?? const NotificationSettings();
    final appLock = ref.watch(appLockSettingsProvider).value ?? const AppLockSettings();
    final permissions = ref.watch(permissionsProvider).value;
    final status = ref.watch(myStatusProvider).value;
    final versions = ref.watch(serverVersionsProvider).value ?? const <String, String>{};
    final config = ref.watch(appConfigProvider);

    Widget choice({
      required IconData icon,
      required String title,
      required VoidCallback onPressed,
      String? subtitle,
      Key? key,
    }) {
      if (isDesktopPlatform) {
        return LineRow(key: key, icon: icon, label: title, subtitle: subtitle, onPressed: onPressed);
      }
      return NeoRow(
        key: key,
        wrap: true,
        leading: Icon(icon),
        title: title,
        subtitle: subtitle,
        trailing: const Icon(NeoIcons.next),
        onPressed: onPressed,
      );
    }

    List<Widget> phoneSystemsItems([SettingTarget? target]) => <Widget>[
      if (!isDesktopPlatform) ...[GroupLabel(l10n.systemsHeading), const Hairline()],
      for (var i = 0; i < systems.systems.length; i++)
        _SystemRow(
          system: systems.systems[i],
          active: systems.systems[i].id == systems.active?.id,
          index: i,
          total: systems.systems.length,
          target: target,
        ),
      if (isDesktopPlatform)
        choice(icon: NeoIcons.plus, title: l10n.systemsAdd, onPressed: () => context.push('/add'))
      else
        Padding(
          padding: const EdgeInsets.only(top: NeoSpace.s3),
          child: Align(
            alignment: AlignmentDirectional.centerStart,
            child: NeoButton(label: l10n.systemsAdd, icon: NeoIcons.plus, onPressed: () => context.push('/add')),
          ),
        ),
    ];

    final appearanceItems = <Widget>[
      if (!isDesktopPlatform) ...[GroupLabel(l10n.settingsAppearance), const Hairline()],
      for (final (m, label) in [
        (ThemeMode.system, (isDesktopPlatform ? l10n.desktopSameAsComputer : l10n.settingsSameAsPhone)),
        (ThemeMode.light, l10n.themeLight),
        (ThemeMode.dark, l10n.themeDark),
      ])
        OptionRow(title: label, selected: m == mode, onPressed: () => ref.read(themeModeProvider.notifier).set(m)),
      Builder(
        key: ValueKey(l10n.settingsLanguage),
        builder: (anchor) => NeoRow(
          wrap: true,
          leading: isDesktopPlatform ? null : const Icon(NeoIcons.language),
          title: l10n.settingsLanguage,
          subtitle: locale == null
              ? (isDesktopPlatform ? l10n.desktopSameAsComputer : l10n.settingsSameAsPhone)
              : (localeNames[localeTag(locale)] ?? localeTag(locale)),
          trailing: const Icon(NeoIcons.next),
          onPressed: () => _pickLanguage(anchor),
        ),
      ),
    ];

    void openForwarding() => context.push('/settings/forwarding');
    final statusForwardingItems = <Widget>[
      if (!isDesktopPlatform) ...[GroupLabel(l10n.settingsForwardingTitle), const Hairline()],
      Builder(
        key: ValueKey(l10n.statusTitle),
        builder: (anchor) {
          final value = status == null
              ? l10n.commonLoading
              : (!status.hasExtension ? l10n.forwardingNoExtension : statusSummaryLine(context, l10n, status));
          void change() => showStatusSheet(context, ref, anchor: anchor);
          if (isDesktopPlatform) {
            return LineRow(icon: NeoIcons.person, label: l10n.statusTitle, subtitle: value, onPressed: change);
          }
          return NeoRow(
            wrap: true,
            leading: PresenceMark(kind: status?.currentKind ?? PresenceKind.offline),
            title: l10n.statusTitle,
            subtitle: value,
            trailing: const Icon(NeoIcons.next),
            onPressed: change,
          );
        },
      ),
      choice(icon: NeoIcons.transfer, title: l10n.settingsForwarding, onPressed: openForwarding),
    ];

    final ringing = <Widget>[
      Builder(
        key: ValueKey(l10n.settingsRingTone),
        builder: (anchor) => choice(
          icon: NeoIcons.audio,
          title: l10n.settingsRingTone,
          subtitle: _ringToneLabel(l10n, callSettings.ringTone),
          onPressed: () => _pickRingTone(anchor, callSettings),
        ),
      ),
      // A computer can ring on another output than the call talks on
      // (#1291), where the system names its outputs.
      if (ringDevices.isNotEmpty)
        Builder(
          key: ValueKey(l10n.desktopRingDevice),
          builder: (anchor) => choice(
            key: const ValueKey('ring-device'),
            icon: NeoIcons.headset,
            title: l10n.desktopRingDevice,
            subtitle: switch (callSettings.ringDevice) {
              null => l10n.desktopSameAsComputer,
              // Chosen, but not there or not playing: the computer's own rings.
              final id when ringFellBack || !ringDevices.any((d) => d.id == id) => l10n.desktopRingDeviceGone,
              final id => ringDevices.firstWhere((d) => d.id == id).name,
            },
            onPressed: () => _pickRingDevice(anchor, callSettings, ringDevices),
          ),
        ),
      // A headset rings only with the microphone permission (macOS, P160): the one action that gets it
      if (ringNeedsMicrophone(
        platform: defaultTargetPlatform,
        chosen: callSettings.ringDevice,
        devices: ringDevices,
        microphone: permissions?.microphone,
      ))
        LineRow(
          key: const ValueKey('ring-needs-microphone'),
          icon: NeoIcons.mic,
          label: permissions?.microphone == PermissionState.denied
              ? l10n.desktopOpenSystemSettings
              : l10n.setupMicAllow,
          subtitle: l10n.desktopRingNeedsMicrophone,
          onPressed: () {
            final controller = ref.read(permissionsProvider.notifier);
            if (permissions?.microphone == PermissionState.denied) {
              unawaited(controller.openAppSettings());
            } else {
              unawaited(controller.requestMicrophone());
            }
          },
        ),
    ];
    final callOptions = <Widget>[
      // A computer neither vibrates nor has an earpiece.
      if (!isDesktopPlatform)
        LineRow(
          icon: NeoIcons.mobile,
          label: l10n.settingsVibration,
          switchValue: callSettings.vibration,
          onPressed: () => unawaited(
            ref.read(callSettingsProvider.notifier).updateSettings((s) => s.copyWith(vibration: !s.vibration)),
          ),
        ),
      if (!isDesktopPlatform)
        Builder(
          builder: (anchor) => NeoRow(
            wrap: true,
            leading: const Icon(NeoIcons.audio),
            title: l10n.settingsDefaultRoute,
            subtitle: _routeLabel(l10n, callSettings.defaultRoute),
            trailing: const Icon(NeoIcons.next),
            onPressed: () => _pickDefaultRoute(anchor, callSettings),
          ),
        ),
      LineRow(
        icon: NeoIcons.call,
        label: l10n.settingsCallWaiting,
        switchValue: callSettings.callWaiting,
        onPressed: () => unawaited(
          ref.read(callSettingsProvider.notifier).updateSettings((s) => s.copyWith(callWaiting: !s.callWaiting)),
        ),
      ),
      // A computer has no call list of its own.
      if (!isDesktopPlatform)
        LineRow(
          icon: NeoIcons.recent,
          label: l10n.settingsPhoneCallList,
          switchValue: callSettings.showInPhoneCallList,
          onPressed: () => unawaited(
            ref
                .read(callSettingsProvider.notifier)
                .updateSettings((s) => s.copyWith(showInPhoneCallList: !s.showInPhoneCallList)),
          ),
        ),
    ];
    final noise = LineRow(
      icon: NeoIcons.noise,
      label: l10n.settingsNoiseDefault,
      switchValue: callSettings.noiseSuppressionDefault,
      onPressed: () => unawaited(
        ref
            .read(callSettingsProvider.notifier)
            .updateSettings((s) => s.copyWith(noiseSuppressionDefault: !s.noiseSuppressionDefault)),
      ),
    );
    final echo = <Widget>[
      LineRow(
        icon: NeoIcons.echo,
        label: l10n.settingsEcho,
        subtitle: isDesktopPlatform ? l10n.settingsEchoHint : null,
        switchValue: callSettings.echoCancellation,
        onPressed: () => unawaited(
          ref
              .read(callSettingsProvider.notifier)
              .updateSettings((s) => s.copyWith(echoCancellation: !s.echoCancellation)),
        ),
      ),
      if (!isDesktopPlatform)
        Padding(
          padding: const EdgeInsets.only(top: NeoSpace.s1, bottom: NeoSpace.s1),
          child: Text(l10n.settingsEchoHint, style: NeoText.caption.copyWith(color: c.ink2)),
        ),
    ];
    final paste = <Widget>[
      LineRow(
        icon: NeoIcons.paste,
        label: l10n.settingsSmartPaste,
        subtitle: isDesktopPlatform ? l10n.settingsSmartPasteHint : null,
        switchValue: callSettings.smartPaste,
        onPressed: () => unawaited(
          ref.read(callSettingsProvider.notifier).updateSettings((s) => s.copyWith(smartPaste: !s.smartPaste)),
        ),
      ),
      if (!isDesktopPlatform)
        Padding(
          padding: const EdgeInsets.only(top: NeoSpace.s1, bottom: NeoSpace.s1),
          child: Text(l10n.settingsSmartPasteHint, style: NeoText.caption.copyWith(color: c.ink2)),
        ),
    ];
    final setup = choice(
      icon: NeoIcons.settings,
      title: l10n.settingsRunSetup,
      onPressed: () => context.push('/setup'),
    );
    final callsItems = <Widget>[
      GroupLabel(l10n.settingsCalls),
      const Hairline(),
      ...ringing,
      ...callOptions,
      noise,
      ...echo,
      ...paste,
      // A computer has no push: the app in the tray takes its calls (#1194).
      if (!isDesktopPlatform)
        NeoRow(
          wrap: true,
          leading: const Icon(NeoIcons.call),
          title: l10n.pushChecksTitle,
          trailing: const Icon(NeoIcons.next),
          onPressed: () => context.push('/settings/calls-closed'),
        ),
      const SizedBox(height: NeoSpace.s2),
      const AudioTestPanel(),
      const SizedBox(height: NeoSpace.s2),
      const Hairline(),
      setup,
    ];

    final notifyPermission = permissions?.notifications ?? PermissionState.notDetermined;
    final permission = <Widget>[
      if (isDesktopPlatform && notifyPermission != PermissionState.granted)
        LineRow(
          icon: NeoIcons.notifications,
          label: notifyPermission == PermissionState.denied
              ? l10n.desktopOpenSystemSettings
              : l10n.settingsAllowNotifications,
          subtitle: _permissionLabel(l10n, notifyPermission),
          onPressed: () {
            final controller = ref.read(permissionsProvider.notifier);
            if (notifyPermission == PermissionState.denied) {
              unawaited(controller.openAppSettings());
            } else {
              unawaited(controller.requestNotifications());
            }
          },
        )
      else if (!isDesktopPlatform)
        NeoRow(
          wrap: true,
          leading: const Icon(NeoIcons.notifications),
          title: l10n.settingsNotifications,
          subtitle: _permissionLabel(l10n, notifyPermission),
          trailing: notifyPermission == PermissionState.granted
              ? Icon(NeoIcons.check, color: c.ink)
              : NeoTextButton(
                  label: notifyPermission == PermissionState.denied
                      ? l10n.settingsOpenPhoneSettings
                      : l10n.settingsAllowNotifications,
                  onPressed: () {
                    if (notifyPermission == PermissionState.denied) {
                      unawaited(ref.read(permissionsProvider.notifier).openAppSettings());
                    } else {
                      unawaited(ref.read(permissionsProvider.notifier).requestNotifications());
                    }
                  },
                ),
        ),
      // A build without push (Android without Firebase) is not woken for calls.
      if (!isDesktopPlatform &&
          ref.watch(pushAvailableProvider).value == false &&
          ref.watch(stayConnectedProvider).value != true)
        Padding(
          padding: const EdgeInsets.only(top: NeoSpace.s1, bottom: NeoSpace.s2),
          child: NoticeBox(icon: NeoIcons.call, text: l10n.pushOnlyWhileOpen),
        ),
    ];
    final messages = <Widget>[
      LineRow(
        icon: NeoIcons.chat,
        label: l10n.settingsNotifyMessages,
        switchValue: notifySettings.messages,
        onPressed: () => unawaited(
          ref.read(notificationSettingsProvider.notifier).updateSettings((s) => s.copyWith(messages: !s.messages)),
        ),
      ),
      LineRow(
        icon: NeoIcons.lock,
        label: l10n.settingsNotifyHidePreview,
        switchValue: notifySettings.hideMessagePreview,
        onPressed: () => unawaited(
          ref
              .read(notificationSettingsProvider.notifier)
              .updateSettings((s) => s.copyWith(hideMessagePreview: !s.hideMessagePreview)),
        ),
      ),
      if (!isDesktopPlatform || notifySettings.hideMessagePreview)
        Padding(
          padding: const EdgeInsets.only(top: NeoSpace.s1, bottom: NeoSpace.s1),
          child: Text(l10n.settingsNotifyHidePreviewHint, style: NeoText.caption.copyWith(color: c.ink2)),
        ),
    ];
    final voicemail = LineRow(
      icon: NeoIcons.voicemail,
      label: l10n.settingsNotifyVoicemail,
      switchValue: notifySettings.voicemail,
      onPressed: () => unawaited(
        ref.read(notificationSettingsProvider.notifier).updateSettings((s) => s.copyWith(voicemail: !s.voicemail)),
      ),
    );
    final hasFax = ref.watch(faxAvailableProvider);
    // Who may send is asked each time Settings opens: the menu does not wait for it, the printer goes
    // only when the server says no.
    final sendable = isDesktopPlatform && hasFax ? ref.watch(faxSendableBoxesProvider) : null;
    final hasPrinter =
        sendable != null &&
        switch (sendable.error) {
          ApiException(status: 401 || 403) => false,
          _ => sendable.value?.isEmpty != true,
        };
    final faxAlert = LineRow(
      key: const ValueKey('settings-notify-fax'),
      icon: isDesktopPlatform ? NeoIcons.notifications : FaxIcons.fax,
      label: isDesktopPlatform ? l10n.settingsNotifications : l10n.settingsNotifyFax,
      switchValue: notifySettings.fax,
      onPressed: () =>
          unawaited(ref.read(notificationSettingsProvider.notifier).updateSettings((s) => s.copyWith(fax: !s.fax))),
    );
    final missed = LineRow(
      icon: NeoIcons.missed,
      label: l10n.settingsNotifyMissed,
      switchValue: notifySettings.missedCalls,
      onPressed: () => unawaited(
        ref.read(notificationSettingsProvider.notifier).updateSettings((s) => s.copyWith(missedCalls: !s.missedCalls)),
      ),
    );
    final notificationsItems = <Widget>[
      if (!isDesktopPlatform) ...[GroupLabel(l10n.settingsNotifications), const Hairline()],
      ...permission,
      ...messages,
      voicemail,
      if (hasFax && !isDesktopPlatform) faxAlert,
      missed,
    ];

    final hasSessions = systems.active?.signedIn == true;
    final securityItems = <Widget>[
      if (!isDesktopPlatform) ...[GroupLabel(l10n.settingsSecurity), const Hairline()],
      // Linux has no system lock (Windows Hello, Touch ID, a phone's) for it.
      if (defaultTargetPlatform != TargetPlatform.linux) ...[
        LineRow(
          icon: NeoIcons.lock,
          label: l10n.settingsAppLock,
          switchValue: appLock.enabled,
          onPressed: () => unawaited(_toggleAppLock(!appLock.enabled)),
        ),
        Padding(
          padding: const EdgeInsets.only(top: NeoSpace.s1, bottom: NeoSpace.s1),
          child: Text(
            isDesktopPlatform ? l10n.desktopAppLockHint : l10n.settingsAppLockHint,
            style: NeoText.caption.copyWith(color: c.ink2),
          ),
        ),
        if (_securityNotice != null)
          Padding(
            padding: const EdgeInsets.only(bottom: NeoSpace.s2),
            child: NoticeBox(icon: NeoIcons.problem, text: _securityNotice!),
          ),
        if (appLock.enabled)
          Builder(
            key: ValueKey(l10n.settingsAppLockAfter),
            builder: (anchor) => choice(
              icon: isDesktopPlatform ? NeoIcons.clock : NeoIcons.lock,
              title: l10n.settingsAppLockAfter,
              subtitle: _lockTimeoutLabel(l10n, appLock.timeoutSeconds),
              onPressed: () => _pickLockTimeout(anchor, appLock),
            ),
          ),
      ],
      if (!isDesktopPlatform || hasSessions)
        choice(
          icon: NeoIcons.move,
          title: l10n.settingsSessionsAndDevices,
          onPressed: () => context.push('/settings/sessions'),
        ),
      if (!isDesktopPlatform)
        Padding(
          padding: const EdgeInsets.only(top: NeoSpace.s3),
          child: Align(
            alignment: AlignmentDirectional.centerStart,
            child: NeoButton(
              label: l10n.settingsSignOutPhone,
              icon: NeoIcons.signOut,
              onPressed: systems.systems.any((s) => s.signedIn) ? _confirmSignOutPhone : null,
            ),
          ),
        ),
    ];

    final aboutItems = <Widget>[
      if (!isDesktopPlatform) ...[const UpdatesSection(), GroupLabel(l10n.settingsAbout), const Hairline()],
      if (isDesktopPlatform) ...[
        LineRow(icon: NeoIcons.about, label: 'NeoPBX', subtitle: l10n.settingsVersion(appVersion), opens: false),
        for (final system in systems.systems)
          LineRow(
            icon: NeoIcons.system,
            label: system.name,
            subtitle: (versions[system.id] ?? system.version).isEmpty
                ? l10n.settingsServerVersionUnknown(system.name)
                : l10n.settingsVersion(versions[system.id] ?? system.version),
            opens: false,
          ),
        choice(icon: NeoIcons.file, title: l10n.settingsLicences, onPressed: () => context.push('/settings/licences')),
        LineRow(
          icon: NeoIcons.download,
          label: l10n.settingsDiagnostics,
          subtitle: l10n.settingsDiagnosticsHint,
          opens: false,
          onPressed: _exportingDiagnostics ? null : _saveDiagnostics,
        ),
      ] else ...[
        NeoRow(leading: const Icon(NeoIcons.about), title: 'NeoPBX', subtitle: l10n.settingsVersion(appVersion)),
        for (final s in systems.systems)
          NeoRow(
            wrap: true,
            leading: const Icon(NeoIcons.system),
            title: s.name,
            subtitle: _serverVersionLine(l10n, s.name, versions[s.id] ?? s.version),
          ),
        NeoRow(
          wrap: true,
          leading: const Icon(NeoIcons.about),
          title: l10n.settingsLicences,
          trailing: const Icon(NeoIcons.next),
          onPressed: () => context.push('/settings/licences'),
        ),
        NeoRow(
          wrap: true,
          leading: const Icon(NeoIcons.send),
          title: l10n.settingsDiagnostics,
          subtitle: '${l10n.settingsDiagnosticsHint} ${l10n.settingsDiagnosticsSend}',
          trailing: const Icon(NeoIcons.next),
          onPressed: _exportingDiagnostics ? null : _saveDiagnostics,
        ),
      ],
      if (_diagnosticsNotice != null)
        Padding(
          padding: const EdgeInsets.only(top: NeoSpace.s2),
          child: NoticeBox(icon: _diagnosticsIsError ? NeoIcons.problem : NeoIcons.check, text: _diagnosticsNotice!),
        ),
      if (isDesktopPlatform && appLog != null)
        choice(
          key: const ValueKey('open-log-folder'),
          icon: NeoIcons.folder,
          title: l10n.desktopOpenLogFolder,
          subtitle: switch (appLog!.problem) {
            null => null,
            'write' || 'writer_stalled' || 'writer_not_started' || 'folder_not_made' => l10n.desktopLogNotWritten,
            _ => l10n.desktopLogNotPrivate,
          },
          onPressed: () => unawaited(openFolder(appLog!.directory)),
        ),
      if (config.showGallery && isDesktopPlatform)
        choice(icon: NeoIcons.appearance, title: l10n.settingsGallery, onPressed: () => context.push('/gallery'))
      else if (config.showGallery)
        NeoRow(
          wrap: true,
          title: l10n.settingsGallery,
          trailing: const Icon(NeoIcons.next),
          onPressed: () => context.push('/gallery'),
        ),
    ];

    if (isDesktopPlatform) {
      return DesktopSettingsMenu(
        onClose: widget.onClose ?? () => context.pop(),
        rows: (
          systems: phoneSystemsItems,
          systemNames: [for (final system in systems.systems) system.name],
          ringOutputs: [for (final device in ringDevices) device.name],
          showGallery: config.showGallery,
          hasLogs: appLog != null,
          openRoute: (route, label) => context.push(route, extra: label),
          signedOut: systems.systems.any((system) => !system.signedIn),
          signedIn: systems.systems.any((system) => system.signedIn),
          hasLockTimeout: appLock.enabled,
          hasSessions: hasSessions,
          microphone: permissions?.microphone ?? PermissionState.notDetermined,
          hasKeyboard: ref.watch(globalShortcutsSupportedProvider).value == true,
          hasStatus: status?.hasExtension == true,
          docked: ref.watch(desktopSettingsProvider).value?.dockToEdge == true,
          tray: ref.watch(trayShownProvider),
          docks: (ref.watch(dockCapabilitiesProvider).value?.docks ?? false),
          appearance: appearanceItems,
          status: status?.hasExtension == true ? statusForwardingItems : [],
          ringing: ringing,
          calls: callOptions,
          noise: noise,
          echo: echo,
          paste: paste,
          setup: setup,
          notifications: notificationsItems,
          permission: permission,
          printerManaged: hasPrinter && ref.watch(desktopPolicyProvider).value?.faxPrinter == true,
          faxAlert: hasFax ? faxAlert : null,
          hasPrinter: hasPrinter,
          security: securityItems,
          signOut: LineRow(
            icon: NeoIcons.signOut,
            label: l10n.desktopSignOutComputer,
            opens: false,
            onPressed: systems.systems.any((system) => system.signedIn) ? _confirmSignOutPhone : null,
          ),
          about: aboutItems,
        ),
      );
    }

    return Scaffold(
      backgroundColor: c.bg,
      body: SafeArea(
        child: Center(
          child: ConstrainedBox(
            constraints: BoxConstraints(maxWidth: isTablet ? 980 : 640),
            child: ListView(
              padding: const EdgeInsetsDirectional.fromSTEB(NeoSpace.s5, 0, NeoSpace.s5, NeoSpace.s7),
              children: [
                PageBar(backLabel: l10n.settingsClose, onBack: widget.onClose ?? () => context.pop()),
                PageTitle(l10n.settingsTitle),
                if (isTablet)
                  Row(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Expanded(
                        child: Column(
                          crossAxisAlignment: CrossAxisAlignment.stretch,
                          children: [...phoneSystemsItems(), ...statusForwardingItems, ...callsItems],
                        ),
                      ),
                      const SizedBox(width: NeoSpace.s6),
                      Expanded(
                        child: Column(
                          crossAxisAlignment: CrossAxisAlignment.stretch,
                          children: [...appearanceItems, ...notificationsItems, ...securityItems, ...aboutItems],
                        ),
                      ),
                    ],
                  )
                else ...[
                  ...phoneSystemsItems(),
                  ...appearanceItems,
                  ...statusForwardingItems,
                  ...callsItems,
                  ...notificationsItems,
                  ...securityItems,
                  ...aboutItems,
                ],
              ],
            ),
          ),
        ),
      ),
    );
  }
}

/// A phone system with what can be done with it: choose for dial pad, rename,
/// reorder, sign out or in again, and remove with confirmation.
class _SystemRow extends ConsumerWidget {
  const _SystemRow({required this.system, required this.active, required this.index, required this.total, this.target});

  final PhoneSystem system;
  final bool active;
  final int index;
  final int total;
  final SettingTarget? target;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = context.l10n;
    final controller = ref.read(phoneSystemsProvider.notifier);
    final detail = phoneSystemDetail(l10n, system);
    // The person signed out during a call: it waits for the call's end, and they can take it back (#1834)
    final signOutAfterCall = system.signedIn && (ref.watch(pendingSignOutsProvider)[system.id]?.byPerson ?? false);
    final signedOutReason = !system.signedIn && system.signedOutReason != AppSignOutReason.none
        ? phoneSystemSignedOutReason(l10n, system.signedOutReason)
        : null;
    final subtitleLines = [
      detail,
      system.address.display,
      if (!isDesktopPlatform && active) l10n.settingsPhoneSystemActive,
    ];
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: <Widget>[
        OptionRow(
          title: system.name,
          subtitle: subtitleLines.join('\n'),
          selected: active,
          onPressed: () => controller.setActive(system.id),
        ),
        if (signedOutReason != null)
          Padding(
            padding: const EdgeInsets.only(top: NeoSpace.s2),
            child: NoticeBox(text: signedOutReason, icon: NeoIcons.problem),
          ),
        // Signed out, but the keyring refused to delete the sign-in: the app
        // tries again.
        if (!system.signedIn && ref.watch(sessionDeleteFailuresProvider).contains(system.id))
          Padding(
            key: const ValueKey('sign-out-not-deleted'),
            padding: const EdgeInsets.only(top: NeoSpace.s2),
            child: NoticeBox(text: l10n.settingsSignOutNotDeleted, icon: NeoIcons.problem),
          ),
        if (signOutAfterCall)
          Padding(
            key: const ValueKey('sign-out-after-call'),
            padding: const EdgeInsets.only(top: NeoSpace.s2),
            child: NoticeBox(text: l10n.settingsSignOutAfterCall, icon: NeoIcons.signOut),
          ),
        if (isDesktopPlatform) ...[
          if (!system.signedIn)
            LineRow(
              icon: NeoIcons.signIn,
              label: l10n.settingsSignInAgain,
              onPressed: () => context.push('/add?system=${Uri.encodeComponent(system.id)}'),
            ),
          LineRow(icon: NeoIcons.edit, label: l10n.settingsPhoneSystemRename, onPressed: () => _rename(context, ref)),
          if (index > 0)
            LineRow(
              icon: NeoIcons.up,
              label: l10n.settingsMoveUp,
              opens: false,
              onPressed: () => controller.reorder(index, index - 1),
            ),
          if (index < total - 1)
            LineRow(
              icon: NeoIcons.downArrow,
              label: l10n.settingsMoveDown,
              opens: false,
              onPressed: () => controller.reorder(index, index + 1),
            ),
          if (signOutAfterCall)
            LineRow(
              key: const ValueKey('stay-signed-in'),
              icon: NeoIcons.signOut,
              label: l10n.settingsStaySignedIn,
              opens: false,
              onPressed: () => controller.keepSignedIn(system.id),
            )
          else if (system.signedIn)
            LineRow(
              icon: NeoIcons.signOut,
              label: l10n.desktopSignOutSystem,
              opens: false,
              onPressed: () => controller.signOut(system.id),
            ),
          LineRow(
            icon: NeoIcons.remove,
            label: l10n.desktopRemoveFromComputer,
            onPressed: () => _confirmRemove(context, ref),
          ),
          const SizedBox(height: NeoSpace.s3),
        ] else ...[
          Padding(
            padding: const EdgeInsets.symmetric(vertical: NeoSpace.s2),
            child: Wrap(
              spacing: NeoSpace.s2,
              runSpacing: NeoSpace.s2,
              children: [
                if (signOutAfterCall)
                  NeoButton(
                    key: const ValueKey('stay-signed-in'),
                    label: l10n.settingsStaySignedIn,
                    onPressed: () => controller.keepSignedIn(system.id),
                  )
                else if (system.signedIn)
                  NeoButton(label: l10n.signOut, icon: NeoIcons.signOut, onPressed: () => controller.signOut(system.id))
                else
                  NeoButton(
                    label: l10n.settingsSignInAgain,
                    onPressed: () => context.push('/add?system=${Uri.encodeComponent(system.id)}'),
                  ),
                NeoButton(label: l10n.settingsPhoneSystemRename, onPressed: () => _rename(context, ref)),
                if (total > 1 && index > 0)
                  NeoTextButton(label: l10n.settingsMoveUp, onPressed: () => controller.reorder(index, index - 1)),
                if (total > 1 && index < total - 1)
                  NeoTextButton(label: l10n.settingsMoveDown, onPressed: () => controller.reorder(index, index + 1)),
                NeoButton(
                  label: l10n.settingsRemove,
                  icon: NeoIcons.remove,
                  onPressed: () => _confirmRemove(context, ref),
                ),
              ],
            ),
          ),
          const Hairline(),
        ],
      ].map((row) => target?.mark(row) ?? row).toList(),
    );
  }

  Future<void> _rename(BuildContext context, WidgetRef ref) async {
    final saved = await showNeoSheet<String>(
      context: context,
      builder: (context, bottom) => _RenameSystemSheet(bottom: bottom, initialName: system.name),
    );
    if (saved != null && saved.trim().isNotEmpty) {
      await ref.read(phoneSystemsProvider.notifier).rename(system.id, saved);
    }
  }

  /// Without the phone system the app has no screen for its call: during an
  /// emergency call it stays (#2598).
  Future<bool> _staysForEmergency(BuildContext context, WidgetRef ref) async {
    if (!ref.read(emergencyUpProvider)(system.id)) return false;
    await showNeoSheet<void>(
      context: context,
      builder: (context, bottom) => NeoSheet(
        title: system.name,
        bottom: bottom,
        body: Text(context.l10n.settingsRemoveEmergency, style: NeoText.body.copyWith(color: context.neo.ink)),
        actions: [
          NeoButton(label: context.l10n.close, height: bottom ? 48 : 44, onPressed: () => Navigator.of(context).pop()),
        ],
      ),
    );
    return true;
  }

  Future<void> _confirmRemove(BuildContext context, WidgetRef ref) async {
    if (await _staysForEmergency(context, ref) || !context.mounted) return;
    final l10n = context.l10n;
    final yes = await showNeoSheet<bool>(
      context: context,
      builder: (context, bottom) => NeoSheet(
        title: l10n.settingsRemoveTitle(system.name),
        bottom: bottom,
        body: Text(l10n.settingsRemoveText, style: NeoText.body.copyWith(color: context.neo.ink)),
        actions: [
          NeoButton(label: l10n.cancel, height: bottom ? 48 : 44, onPressed: () => Navigator.of(context).pop(false)),
          NeoButton(
            label: isDesktopPlatform ? l10n.desktopRemoveFromComputer : l10n.settingsRemove,
            kind: NeoButtonKind.primary,
            height: bottom ? 48 : 44,
            onPressed: () => Navigator.of(context).pop(true),
          ),
        ],
      ),
    );
    // One may have started while the question was open
    if (!(yes ?? false) || !context.mounted || await _staysForEmergency(context, ref)) return;
    await ref.read(phoneSystemsProvider.notifier).remove(system.id);
  }
}

class _RenameSystemSheet extends StatefulWidget {
  const _RenameSystemSheet({required this.bottom, required this.initialName});

  final bool bottom;
  final String initialName;

  @override
  State<_RenameSystemSheet> createState() => _RenameSystemSheetState();
}

class _RenameSystemSheetState extends State<_RenameSystemSheet> {
  late final TextEditingController _controller = TextEditingController(text: widget.initialName);

  @override
  void dispose() {
    _controller.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final l10n = context.l10n;
    return NeoSheet(
      title: l10n.settingsPhoneSystemRenameTitle,
      bottom: widget.bottom,
      body: Padding(
        padding: const EdgeInsets.only(top: NeoSpace.s2),
        child: NeoTextField(
          fieldKey: const Key('rename-system-field'),
          label: isDesktopPlatform ? l10n.desktopNameOnComputer : l10n.settingsPhoneSystemName,
          controller: _controller,
          autofocus: true,
          textInputAction: TextInputAction.done,
          onSubmitted: (value) => Navigator.of(context).pop(value),
        ),
      ),
      actions: [
        NeoButton(
          label: l10n.cancel,
          height: widget.bottom ? 48 : 44,
          onPressed: () => Navigator.of(context).maybePop(),
        ),
        NeoButton(
          label: l10n.statusSave,
          kind: NeoButtonKind.primary,
          height: widget.bottom ? 48 : 44,
          onPressed: () => Navigator.of(context).pop(_controller.text),
        ),
      ],
    );
  }
}

String _ringToneLabel(AppLocalizations l10n, RingToneChoice tone) => switch (tone) {
  RingToneChoice.system => isDesktopPlatform ? l10n.desktopRingToneSystem : l10n.settingsRingToneSystem,
  RingToneChoice.chord => l10n.settingsToneChord,
  RingToneChoice.classic => l10n.settingsToneClassic,
  RingToneChoice.bright => l10n.settingsToneBright,
  RingToneChoice.soft => l10n.settingsToneSoft,
};

String _routeLabel(AppLocalizations l10n, AudioRouteChoice route) => switch (route) {
  AudioRouteChoice.earpiece => l10n.settingsRouteEarpiece,
  AudioRouteChoice.speaker => l10n.settingsRouteSpeaker,
  AudioRouteChoice.bluetooth => l10n.settingsRouteBluetooth,
};

String _permissionLabel(AppLocalizations l10n, PermissionState state) => switch (state) {
  PermissionState.granted => l10n.settingsPermissionGranted,
  PermissionState.denied => l10n.settingsPermissionDenied,
  PermissionState.notDetermined => l10n.settingsPermissionDefault,
};

String _lockTimeoutLabel(AppLocalizations l10n, int seconds) => switch (seconds) {
  0 => l10n.settingsAppLockImmediately,
  60 => l10n.settingsAppLock1m,
  300 => l10n.settingsAppLock5m,
  900 => l10n.settingsAppLock15m,
  1800 => l10n.settingsAppLock30m,
  _ => l10n.settingsAppLock1m,
};

String _serverVersionLine(AppLocalizations l10n, String name, String version) =>
    version.isEmpty ? l10n.settingsServerVersionUnknown(name) : l10n.settingsServerVersion(name, version);
