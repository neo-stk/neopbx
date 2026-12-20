import 'dart:async';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:material_ui/material_ui.dart';

import '../../app/providers.dart';
import '../../core/phone_systems/phone_system.dart';
import '../../core/platform/app_permissions.dart';
import '../../core/platform/desktop_platform.dart';
import '../../design/design.dart';
import '../../l10n/l10n.dart';
import '../desktop/strip/strip_state.dart';
import '../desktop/window/desktop_window_chrome.dart';
import '../push/phone_checks.dart';
import '../shell/home_shell.dart';
import 'audio_test_panel.dart';
import 'no_microphone_view.dart';
import 'settings_providers.dart';

/// The first run after sign-in: the phone system to call from (only when
/// there are several), microphone permission, notification permission,
/// audio test, and what on the phone keeps calls from ringing with a test
/// call. Skippable on any step and reachable again from Settings.
class FirstRunScreen extends ConsumerStatefulWidget {
  const FirstRunScreen({super.key, this.initialStep = 0});

  /// Zero-based step index (`0..4`), used by tests and goldens.
  final int initialStep;

  @override
  ConsumerState<FirstRunScreen> createState() => _FirstRunScreenState();
}

class _FirstRunScreenState extends ConsumerState<FirstRunScreen> {
  static const _totalSteps = 5;
  late int _step = widget.initialStep.clamp(0, _totalSteps - 1);

  /// The steps this phone goes through: choosing a phone system only when
  /// there are several to choose from. A computer has no push, so the
  /// check that calls reach the app while it is closed is left out (#1194).
  List<int> _steps(PhoneSystems systems) => [if (systems.systems.length > 1) 0, 1, 2, 3, if (!isDesktopPlatform) 4];

  /// The step shown: [_step], or the first one when [_step] is left out.
  int _current(List<int> steps) => steps.contains(_step) ? _step : steps.first;

  Future<void> _finish() async {
    await ref.read(firstRunProvider.notifier).finish();
    if (mounted) context.go(HomeTab.dial.path);
  }

  void _next(List<int> steps) {
    final at = steps.indexOf(_current(steps));
    if (at < steps.length - 1) {
      setState(() => _step = steps[at + 1]);
    } else {
      unawaited(_finish());
    }
  }

  void _back(List<int> steps) {
    final at = steps.indexOf(_current(steps));
    if (at > 0) setState(() => _step = steps[at - 1]);
  }

  @override
  Widget build(BuildContext context) {
    final l10n = context.l10n;
    final c = context.neo;
    final systems = ref.watch(phoneSystemsProvider).value ?? PhoneSystems.empty;
    final permissions = ref.watch(permissionsProvider).value;
    final mic = permissions?.microphone ?? PermissionState.notDetermined;
    final notifications = permissions?.notifications ?? PermissionState.notDetermined;
    final steps = _steps(systems);
    final step = _current(steps);
    final firstRunPending = ref.watch(firstRunProvider).value?.pending ?? false;
    final showChrome = isDesktopPlatform && (firstRunPending || !ref.watch(stripDockedProvider));

    return DesktopWindowFrame(
      enabled: showChrome,
      child: Scaffold(
        backgroundColor: c.bg,
        body: SafeArea(
          child: Column(
            children: [
              if (showChrome) const DesktopWindowBar(),
              const NeoTopBar(logoLabel: 'NeoPBX'),
              Expanded(
                child: Center(
                  child: ConstrainedBox(
                    constraints: const BoxConstraints(maxWidth: 520),
                    child: SingleChildScrollView(
                      padding: const EdgeInsetsDirectional.fromSTEB(NeoSpace.s5, NeoSpace.s5, NeoSpace.s5, NeoSpace.s6),
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.stretch,
                        children: [
                          Row(
                            children: [
                              Expanded(
                                child: Text(
                                  l10n.setupStep('${steps.indexOf(step) + 1}', '${steps.length}'),
                                  style: NeoText.caption.copyWith(color: c.ink2, fontWeight: FontWeight.w500),
                                ),
                              ),
                              NeoTextButton(label: l10n.setupSkip, onPressed: () => unawaited(_finish())),
                            ],
                          ),
                          const SizedBox(height: NeoSpace.s2),
                          switch (step) {
                            0 => _buildSystemStep(context, l10n, systems),
                            1 => _buildMicrophoneStep(context, l10n, mic),
                            2 => _buildNotificationStep(context, l10n, notifications),
                            3 => _buildAudioStep(context, l10n),
                            _ => _buildCallsStep(context, l10n),
                          },
                          const SizedBox(height: NeoSpace.s6),
                          _buildFooter(context, l10n, steps, mic, notifications),
                        ],
                      ),
                    ),
                  ),
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }

  Widget _buildSystemStep(BuildContext context, AppLocalizations l10n, PhoneSystems systems) => Column(
    crossAxisAlignment: CrossAxisAlignment.stretch,
    children: [
      PageTitle(l10n.setupSystemTitle, subtitle: Text(l10n.setupSystemText)),
      const SizedBox(height: NeoSpace.s4),
      const Hairline(),
      for (final s in systems.systems)
        OptionRow(
          title: s.name,
          subtitle: phoneSystemDetail(l10n, s),
          selected: s.id == systems.active?.id,
          onPressed: () => unawaited(ref.read(phoneSystemsProvider.notifier).setActive(s.id)),
        ),
    ],
  );

  Widget _buildMicrophoneStep(BuildContext context, AppLocalizations l10n, PermissionState mic) {
    if (mic == PermissionState.denied) {
      return NoMicrophonePermissionView(
        compact: true,
        onOpenSettings: () => unawaited(ref.read(permissionsProvider.notifier).openAppSettings()),
      );
    }
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        const Align(
          alignment: AlignmentDirectional.centerStart,
          child: StateMark(icon: NeoIcons.mic),
        ),
        const SizedBox(height: NeoSpace.s4),
        PageTitle(l10n.callMicTitle, subtitle: Text(l10n.setupMicText)),
        const SizedBox(height: NeoSpace.s4),
        if (mic == PermissionState.granted)
          NoticeBox(icon: NeoIcons.check, text: l10n.setupMicAllowed)
        else
          Align(
            alignment: AlignmentDirectional.centerStart,
            child: NeoButton(
              label: l10n.setupMicAllow,
              icon: NeoIcons.mic,
              kind: NeoButtonKind.primary,
              onPressed: () => unawaited(ref.read(permissionsProvider.notifier).requestMicrophone()),
            ),
          ),
      ],
    );
  }

  Widget _buildNotificationStep(BuildContext context, AppLocalizations l10n, PermissionState notifications) => Column(
    crossAxisAlignment: CrossAxisAlignment.stretch,
    children: [
      const Align(
        alignment: AlignmentDirectional.centerStart,
        child: StateMark(icon: NeoIcons.notifications),
      ),
      const SizedBox(height: NeoSpace.s4),
      PageTitle(l10n.settingsNotifications, subtitle: Text(l10n.setupNotificationsText)),
      const SizedBox(height: NeoSpace.s4),
      if (notifications == PermissionState.granted)
        NoticeBox(icon: NeoIcons.check, text: l10n.setupNotificationsAllowed)
      else if (notifications == PermissionState.denied) ...[
        NoticeBox(
          icon: NeoIcons.notifications,
          text: isDesktopPlatform ? l10n.desktopNotifyPermissionOff : l10n.settingsNotifyPermissionOff,
        ),
        const SizedBox(height: NeoSpace.s3),
        Align(
          alignment: AlignmentDirectional.centerStart,
          child: NeoButton(
            label: isDesktopPlatform ? l10n.desktopOpenSystemSettings : l10n.settingsOpenPhoneSettings,
            kind: NeoButtonKind.primary,
            onPressed: () => unawaited(ref.read(permissionsProvider.notifier).openAppSettings()),
          ),
        ),
      ] else
        Align(
          alignment: AlignmentDirectional.centerStart,
          child: NeoButton(
            label: l10n.settingsAllowNotifications,
            icon: NeoIcons.notifications,
            kind: NeoButtonKind.primary,
            onPressed: () => unawaited(ref.read(permissionsProvider.notifier).requestNotifications()),
          ),
        ),
    ],
  );

  Widget _buildAudioStep(BuildContext context, AppLocalizations l10n) => Column(
    crossAxisAlignment: CrossAxisAlignment.stretch,
    children: [
      PageTitle(l10n.setupAudioTitle, subtitle: Text(l10n.setupAudioText)),
      const SizedBox(height: NeoSpace.s4),
      const AudioTestPanel(compactBlocked: true),
    ],
  );

  Widget _buildCallsStep(BuildContext context, AppLocalizations l10n) => Column(
    crossAxisAlignment: CrossAxisAlignment.stretch,
    children: [
      PageTitle(l10n.pushChecksTitle, subtitle: Text(l10n.pushChecksText)),
      const SizedBox(height: NeoSpace.s4),
      const Hairline(),
      const PhoneChecksPanel(showTitle: false),
    ],
  );

  Widget _buildFooter(
    BuildContext context,
    AppLocalizations l10n,
    List<int> steps,
    PermissionState mic,
    PermissionState notifications,
  ) {
    final step = _current(steps);
    final isLast = step == steps.last;
    // Continue is the filled action unless the step has its own (Allow).
    final nextIsPrimary =
        !(step == 1 && mic != PermissionState.granted) && !(step == 2 && notifications != PermissionState.granted);
    return Row(
      children: [
        if (step != steps.first) ...[
          Expanded(
            child: NeoButton(label: l10n.commonBack, onPressed: () => _back(steps)),
          ),
          const SizedBox(width: NeoSpace.s3),
        ],
        Expanded(
          child: NeoButton(
            label: isLast ? l10n.setupStart : l10n.commonContinue,
            kind: nextIsPrimary ? NeoButtonKind.primary : NeoButtonKind.text,
            onPressed: () => _next(steps),
          ),
        ),
      ],
    );
  }
}
