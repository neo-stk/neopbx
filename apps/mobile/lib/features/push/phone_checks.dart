import 'dart:async';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';
import 'package:telecom/telecom.dart' as tc;

import '../../app/providers.dart';
import '../../core/api/api_caller.dart';
import '../../core/platform/app_permissions.dart';
import '../../design/design.dart';
import '../../l10n/l10n.dart';
import '../calls/call_providers.dart';
import '../updates/app_updates.dart' show directBuildProvider;
import '../updates/stay_connected.dart';
import '../updates/update_widgets.dart';
import 'push_providers.dart';
import 'push_service.dart';

/// Something on the phone that keeps calls from ringing (#799).
enum PhoneCheck { microphone, notifications, fullScreen, battery, doNotDisturb }

/// A [PhoneCheck] that fails now, and whether the app may still ask for it
/// itself (microphone and notifications the system has not asked about).
typedef PhoneProblem = ({PhoneCheck check, bool canAsk});

/// Reads what on the phone keeps calls from ringing, and opens the system's
/// page for each.
class PhoneChecks {
  const PhoneChecks(this._permissions, this._telecom, [this._keeper]);

  final AppPermissions _permissions;
  final tc.Telecom _telecom;

  /// Asks for the battery exemption by name, in the build that may.
  final ConnectionKeeper? _keeper;

  Future<List<PhoneProblem>> problems() async {
    tc.TelecomPermissionsStatus? status;
    try {
      status = await _telecom.getPermissionsStatus();
    } on Object {
      status = null;
    }
    final mic = await _permissions.microphoneStatus();
    final notifications = await _permissions.notificationsStatus();
    return [
      if (mic != PermissionState.granted) (check: PhoneCheck.microphone, canAsk: mic == PermissionState.notDetermined),
      if (notifications != PermissionState.granted || (status != null && !status.notificationsGranted))
        (check: PhoneCheck.notifications, canAsk: notifications == PermissionState.notDetermined),
      if (status != null && !status.fullScreenIntentGranted) (check: PhoneCheck.fullScreen, canAsk: false),
      if (status != null && status.batteryOptimizationRestricted) (check: PhoneCheck.battery, canAsk: false),
      if (await _permissions.callsHeldByDoNotDisturb()) (check: PhoneCheck.doNotDisturb, canAsk: false),
    ];
  }

  Future<bool> _askBattery() async {
    try {
      return await _keeper?.askBattery() ?? false;
    } on Object {
      return false;
    }
  }

  /// Asks for the permission, or opens the system's page for [problem].
  Future<void> fix(PhoneProblem problem) async {
    switch (problem.check) {
      case PhoneCheck.microphone when problem.canAsk:
        await _permissions.requestMicrophone();
      case PhoneCheck.notifications when problem.canAsk:
        await _permissions.requestNotifications();
      case PhoneCheck.microphone || PhoneCheck.notifications:
        await _permissions.openAppSettings();
      case PhoneCheck.fullScreen:
        await _telecom.openFullScreenIntentSettings();
      case PhoneCheck.battery:
        if (await _askBattery()) return;
        await _telecom.openBatteryOptimizationSettings();
      case PhoneCheck.doNotDisturb:
        await _permissions.openDoNotDisturbSettings();
    }
  }
}

final phoneChecksProvider = Provider<PhoneChecks>(
  (ref) => PhoneChecks(
    ref.watch(appPermissionsProvider),
    ref.watch(telecomProvider),
    ref.watch(directBuildProvider) ? ref.watch(connectionKeeperProvider) : null,
  ),
);

/// What keeps calls from ringing now. Read again when the app comes back
/// from the system's settings.
final phoneProblemsProvider = FutureProvider.autoDispose<List<PhoneProblem>>(
  (ref) => ref.watch(phoneChecksProvider).problems(),
);

/// What became of the last test call this phone asked for.
final testCallOutcomeProvider = FutureProvider.autoDispose<TestCallOutcome?>(
  (ref) => ref.watch(pushServiceProvider).testCallOutcome(),
);

String phoneCheckText(AppLocalizations l10n, PhoneCheck check) => switch (check) {
  PhoneCheck.microphone => l10n.pushCheckMicrophone,
  PhoneCheck.notifications => l10n.pushCheckNotifications,
  PhoneCheck.fullScreen => l10n.pushCheckFullScreen,
  PhoneCheck.battery => l10n.pushCheckBattery,
  PhoneCheck.doNotDisturb => l10n.pushCheckDoNotDisturb,
};

IconData _phoneCheckIcon(PhoneCheck check) => switch (check) {
  PhoneCheck.microphone => NeoIcons.micOff,
  PhoneCheck.notifications => NeoIcons.notifications,
  PhoneCheck.fullScreen => NeoIcons.lock,
  PhoneCheck.battery => NeoIcons.mobile,
  PhoneCheck.doNotDisturb => NeoIcons.notifications,
};

String? testCallOutcomeText(AppLocalizations l10n, TestCallOutcome? outcome) => switch (outcome) {
  null => null,
  TestCallOutcome.rang => l10n.pushTestRang,
  TestCallOutcome.waiting => l10n.pushTestWaiting,
  TestCallOutcome.refused => l10n.pushTestRefused,
  TestCallOutcome.lost => l10n.pushTestLost,
  TestCallOutcome.unknown => l10n.pushTestUnknown,
};

/// "Calls when the app is closed" (#799, #859): each thing on the phone that
/// keeps calls from ringing, with the button to its page, and "Send a test
/// call to this phone" with what became of the last one.
class PhoneChecksPanel extends ConsumerStatefulWidget {
  const PhoneChecksPanel({super.key, this.showTitle = true});

  /// The group label above the panel (Settings); the first run has its own.
  final bool showTitle;

  @override
  ConsumerState<PhoneChecksPanel> createState() => _PhoneChecksPanelState();
}

class _PhoneChecksPanelState extends ConsumerState<PhoneChecksPanel> with WidgetsBindingObserver {
  String? _sendNotice;
  bool _sending = false;

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
  }

  @override
  void dispose() {
    WidgetsBinding.instance.removeObserver(this);
    super.dispose();
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    // Back from the system's settings, or from a test call.
    if (state == AppLifecycleState.resumed) {
      ref
        ..invalidate(phoneProblemsProvider)
        ..invalidate(testCallOutcomeProvider);
      if (mounted) setState(() => _sendNotice = null);
    }
  }

  Future<void> _fix(PhoneProblem problem) async {
    await ref.read(phoneChecksProvider).fix(problem);
    ref.invalidate(phoneProblemsProvider);
  }

  Future<void> _sendTestCall() async {
    final systemId = ref.read(activeSystemProvider)?.id;
    if (systemId == null || _sending) return;
    final l10n = context.l10n;
    setState(() {
      _sending = true;
      _sendNotice = null;
    });
    String notice;
    try {
      await ref.read(pushServiceProvider).sendTestCall(systemId);
      notice = l10n.pushTestSent;
    } on ApiException catch (e) {
      notice = e.message.isNotEmpty ? e.message : l10n.pushTestUnknown;
    }
    if (!mounted) return;
    setState(() {
      _sending = false;
      _sendNotice = notice;
    });
  }

  @override
  Widget build(BuildContext context) {
    final l10n = context.l10n;
    final c = context.neo;
    final problems = ref.watch(phoneProblemsProvider).value;
    final pushAvailable = ref.watch(pushAvailableProvider).value;
    final outcome = testCallOutcomeText(l10n, ref.watch(testCallOutcomeProvider).value);
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        if (widget.showTitle) ...[GroupLabel(l10n.pushChecksTitle), const Hairline()],
        if (problems != null && problems.isEmpty)
          Padding(
            padding: const EdgeInsets.symmetric(vertical: NeoSpace.s3),
            child: NoticeBox(icon: NeoIcons.check, text: l10n.pushChecksOk),
          ),
        for (final problem in problems ?? const <PhoneProblem>[])
          _CheckRow(
            icon: _phoneCheckIcon(problem.check),
            text: phoneCheckText(l10n, problem.check),
            action: problem.canAsk
                ? (problem.check == PhoneCheck.microphone ? l10n.setupMicAllow : l10n.settingsAllowNotifications)
                : problem.check == PhoneCheck.battery && ref.watch(directBuildProvider)
                ? l10n.updateAllowButton
                : l10n.settingsOpenPhoneSettings,
            onPressed: () => unawaited(_fix(problem)),
          ),
        // Without push: the switch that keeps the app connected, or, where
        // there is none, that calls come only while it is open.
        if (pushAvailable == false && ref.watch(stayConnectedProvider).value != null)
          const StayConnectedRow()
        else if (pushAvailable == false)
          Padding(
            padding: const EdgeInsets.symmetric(vertical: NeoSpace.s2),
            child: NoticeBox(icon: NeoIcons.call, text: l10n.pushOnlyWhileOpen),
          )
        else ...[
          const SizedBox(height: NeoSpace.s3),
          Align(
            alignment: AlignmentDirectional.centerStart,
            child: NeoButton(
              label: l10n.pushTestButton,
              icon: NeoIcons.call,
              onPressed: _sending || ref.watch(activeSystemProvider) == null ? null : () => unawaited(_sendTestCall()),
            ),
          ),
          if (_sendNotice ?? outcome case final text?)
            Padding(
              padding: const EdgeInsets.only(top: NeoSpace.s2),
              child: Semantics(
                liveRegion: true,
                child: Text(text, style: NeoText.body.copyWith(color: c.ink2)),
              ),
            ),
        ],
      ],
    );
  }
}

class _CheckRow extends StatelessWidget {
  const _CheckRow({required this.icon, required this.text, required this.action, required this.onPressed});

  final IconData icon;
  final String text;
  final String action;
  final VoidCallback onPressed;

  @override
  Widget build(BuildContext context) {
    final c = context.neo;
    return Container(
      padding: const EdgeInsets.symmetric(vertical: NeoSpace.s3),
      decoration: BoxDecoration(
        border: Border(bottom: BorderSide(color: c.line)),
      ),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Padding(
            padding: const EdgeInsetsDirectional.only(start: NeoSpace.s1, end: NeoSpace.s3, top: 2),
            child: Icon(icon, size: 20, color: c.ink2),
          ),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(text, style: NeoText.body.copyWith(color: c.ink)),
                const SizedBox(height: NeoSpace.s1),
                NeoTextButton(label: action, onPressed: onPressed),
              ],
            ),
          ),
        ],
      ),
    );
  }
}

/// Settings, "Calls when the app is closed": [PhoneChecksPanel] on a page of
/// its own (`/settings/calls-closed`).
class PhoneChecksScreen extends StatelessWidget {
  const PhoneChecksScreen({super.key});

  @override
  Widget build(BuildContext context) {
    final l10n = context.l10n;
    final c = context.neo;
    return Scaffold(
      backgroundColor: c.bg,
      body: SafeArea(
        child: Center(
          child: ConstrainedBox(
            constraints: const BoxConstraints(maxWidth: 640),
            child: ListView(
              padding: const EdgeInsetsDirectional.fromSTEB(NeoSpace.s5, 0, NeoSpace.s5, NeoSpace.s6),
              children: [
                PageBar(backLabel: l10n.commonBack, onBack: () => Navigator.of(context).maybePop()),
                PageTitle(l10n.pushChecksTitle, subtitle: Text(l10n.pushChecksText)),
                const SizedBox(height: NeoSpace.s4),
                const Hairline(),
                const PhoneChecksPanel(showTitle: false),
              ],
            ),
          ),
        ),
      ),
    );
  }
}
