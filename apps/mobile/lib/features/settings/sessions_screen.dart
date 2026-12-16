import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:material_ui/material_ui.dart';

import '../../core/api/api_caller.dart';
import '../../core/api/generated/neopbx_api.g.dart' hide Provider;
import '../../core/display_time.dart';
import '../../core/platform/desktop_platform.dart';
import '../../design/design.dart';
import '../../l10n/l10n.dart';
import '../sign_in/app_step_up.dart';
import 'account_security_repository.dart';
import 'phone_app_setup.dart';
import 'setting_target.dart';

/// Shows the person's active app sessions, browser sessions, and registered
/// devices as the server lists them, marking this phone and allowing each
/// session (including this phone's) to be ended. Ending another sign-in asks
/// for the app's step-up when the server wants it (#1026).
class SessionsScreen extends ConsumerStatefulWidget {
  const SessionsScreen({super.key, this.reveal});

  final String? reveal;

  @override
  ConsumerState<SessionsScreen> createState() => _SessionsScreenState();
}

class _SessionsScreenState extends ConsumerState<SessionsScreen> {
  late final _target = SettingTarget(widget.reveal);
  String? _actionError;
  bool _busy = false;

  Future<void> _endAppSession(AppSession session, {required bool isCurrent}) async {
    final l10n = context.l10n;
    final bodyText = isCurrent
        ? '${session.name}\n\n${isDesktopPlatform ? l10n.desktopSessionsEndThisComputer : l10n.sessionsEndThisPhone}'
        : session.name;
    final yes = await showNeoSheet<bool>(
      context: context,
      builder: (context, bottom) => NeoSheet(
        title: l10n.sessionsEnd,
        bottom: bottom,
        body: Text(bodyText, style: NeoText.body.copyWith(color: context.neo.ink)),
        actions: [
          NeoButton(label: l10n.cancel, height: bottom ? 48 : 44, onPressed: () => Navigator.of(context).pop(false)),
          NeoButton(
            label: l10n.sessionsEnd,
            kind: NeoButtonKind.primary,
            height: bottom ? 48 : 44,
            onPressed: () => Navigator.of(context).pop(true),
          ),
        ],
      ),
    );
    if (!(yes ?? false) || !mounted) return;
    setState(() {
      _busy = true;
      _actionError = null;
    });
    try {
      final signedOutThisPhone = await withAppStepUp(
        context,
        ref,
        () => ref.read(sessionsAndDevicesProvider.notifier).endAppSession(session.id),
      );
      if (!mounted) return;
      setState(() => _busy = false);
      if (signedOutThisPhone && context.mounted) {
        context.pop();
      }
    } on ApiException catch (e) {
      if (!mounted) return;
      setState(() {
        _busy = false;
        _actionError = e.message.isNotEmpty ? e.message : l10n.sessionsEndFailed;
      });
    } on Object {
      if (!mounted) return;
      setState(() {
        _busy = false;
        _actionError = l10n.sessionsEndFailed;
      });
    }
  }

  Future<void> _endSession(Session session) async {
    final l10n = context.l10n;
    final label = session.userAgent.isEmpty ? l10n.sessionsUnknownDevice : session.userAgent;
    final yes = await showNeoSheet<bool>(
      context: context,
      builder: (context, bottom) => NeoSheet(
        title: l10n.sessionsEnd,
        bottom: bottom,
        body: Text(label, style: NeoText.body.copyWith(color: context.neo.ink)),
        actions: [
          NeoButton(label: l10n.cancel, height: bottom ? 48 : 44, onPressed: () => Navigator.of(context).pop(false)),
          NeoButton(
            label: l10n.sessionsEnd,
            kind: NeoButtonKind.primary,
            height: bottom ? 48 : 44,
            onPressed: () => Navigator.of(context).pop(true),
          ),
        ],
      ),
    );
    if (!(yes ?? false) || !mounted) return;
    setState(() {
      _busy = true;
      _actionError = null;
    });
    try {
      await withAppStepUp(context, ref, () => ref.read(sessionsAndDevicesProvider.notifier).endSession(session.id));
      if (mounted) setState(() => _busy = false);
    } on ApiException catch (e) {
      if (!mounted) return;
      setState(() {
        _busy = false;
        _actionError = e.message.isNotEmpty ? e.message : l10n.sessionsEndFailed;
      });
    } on Object {
      if (!mounted) return;
      setState(() {
        _busy = false;
        _actionError = l10n.sessionsEndFailed;
      });
    }
  }

  Future<void> _signOutEverywhere() async {
    final l10n = context.l10n;
    final yes = await showNeoSheet<bool>(
      context: context,
      builder: (context, bottom) => NeoSheet(
        title: l10n.sessionsSignOutEverywhere,
        bottom: bottom,
        body: Text(l10n.sessionsSignOutEverywhereConfirm, style: NeoText.body.copyWith(color: context.neo.ink)),
        actions: [
          NeoButton(label: l10n.cancel, height: bottom ? 48 : 44, onPressed: () => Navigator.of(context).pop(false)),
          NeoButton(
            label: l10n.sessionsSignOutEverywhere,
            kind: NeoButtonKind.primary,
            height: bottom ? 48 : 44,
            onPressed: () => Navigator.of(context).pop(true),
          ),
        ],
      ),
    );
    if (!(yes ?? false) || !mounted) return;
    setState(() {
      _busy = true;
      _actionError = null;
    });
    try {
      await withAppStepUp(context, ref, () => ref.read(sessionsAndDevicesProvider.notifier).signOutEverywhere());
      if (!mounted) return;
      setState(() => _busy = false);
      if (context.mounted) context.pop();
    } on ApiException catch (e) {
      if (!mounted) return;
      setState(() {
        _busy = false;
        _actionError = e.message.isNotEmpty ? e.message : l10n.errorTryAgain;
      });
    } on Object {
      if (!mounted) return;
      setState(() {
        _busy = false;
        _actionError = l10n.errorTryAgain;
      });
    }
  }

  @override
  Widget build(BuildContext context) {
    final l10n = context.l10n;
    final c = context.neo;
    final asyncData = ref.watch(sessionsAndDevicesProvider);
    final isTablet = NeoLayout.of(context).isTablet;

    return Scaffold(
      backgroundColor: c.bg,
      body: SafeArea(
        child: asyncData.when(
          loading: () => _CenteredPage(
            title: l10n.settingsSessionsAndDevices,
            child: Padding(
              padding: const EdgeInsets.symmetric(vertical: NeoSpace.s7),
              child: Center(
                child: Semantics(
                  label: l10n.commonLoading,
                  child: CircularProgressIndicator(color: c.ink, strokeWidth: 2),
                ),
              ),
            ),
          ),
          error: (err, _) => _CenteredPage(
            title: l10n.settingsSessionsAndDevices,
            child: EmptyState(
              icon: NeoIcons.problem,
              title: l10n.sessionsLoadFailed,
              text: err is ApiException && err.message.isNotEmpty ? err.message : l10n.errorNetwork,
              action: NeoButton(
                label: l10n.commonRetry,
                kind: NeoButtonKind.primary,
                onPressed: () => ref.read(sessionsAndDevicesProvider.notifier).refresh(),
              ),
            ),
          ),
          data: (snapshot) {
            final hasAppSection = snapshot.appSessions.isNotEmpty || snapshot.currentAppSessionId != null;
            final anySessions = snapshot.appSessions.isNotEmpty || snapshot.sessions.isNotEmpty;
            final sessionsCol = Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                // The computer sets up the phone app with a QR code (#530).
                if (isDesktopPlatform) ...[const PhoneAppSetup(), const SizedBox(height: NeoSpace.s5)],
                if (hasAppSection) ...[
                  GroupLabel(l10n.sessionsAppHeading),
                  Text(l10n.sessionsOwnNote, style: NeoText.body.copyWith(color: c.ink2)),
                  const SizedBox(height: NeoSpace.s2),
                  if (_actionError != null) ...[
                    NoticeBox(icon: NeoIcons.problem, text: _actionError!),
                    const SizedBox(height: NeoSpace.s3),
                  ],
                  if (snapshot.appSessions.isEmpty)
                    Padding(
                      padding: const EdgeInsets.symmetric(vertical: NeoSpace.s3),
                      child: Text(l10n.sessionsEmpty, style: NeoText.body.copyWith(color: c.ink2)),
                    )
                  else ...[
                    const Hairline(),
                    for (final s in snapshot.appSessions)
                      NeoRow(
                        leading: Icon(s.kind == 'mobile' ? NeoIcons.mobile : NeoIcons.desktop),
                        title: s.name,
                        subtitle: _appSessionSubtitle(l10n, s, isCurrent: s.id == snapshot.currentAppSessionId),
                        trailing: NeoTextButton(
                          key: ValueKey('end-app-session-${s.id}'),
                          label: l10n.sessionsEnd,
                          onPressed: _busy
                              ? null
                              : () => _endAppSession(s, isCurrent: s.id == snapshot.currentAppSessionId),
                        ),
                      ),
                  ],
                  const SizedBox(height: NeoSpace.s4),
                  GroupLabel(l10n.sessionsBrowserHeading, key: _target.keyFor(l10n.sessionsBrowserHeading)),
                ] else ...[
                  GroupLabel(l10n.sessionsTitle),
                  Text(l10n.sessionsOwnNote, style: NeoText.body.copyWith(color: c.ink2)),
                  const SizedBox(height: NeoSpace.s2),
                  if (_actionError != null) ...[
                    NoticeBox(icon: NeoIcons.problem, text: _actionError!),
                    const SizedBox(height: NeoSpace.s3),
                  ],
                ],
                if (snapshot.browserSessionsUnavailable)
                  NoticeBox(icon: NeoIcons.about, text: l10n.sessionsBrowserWebOnly)
                else if (snapshot.sessions.isEmpty)
                  Padding(
                    padding: const EdgeInsets.symmetric(vertical: NeoSpace.s3),
                    child: Text(l10n.sessionsEmpty, style: NeoText.body.copyWith(color: c.ink2)),
                  )
                else ...[
                  const Hairline(),
                  for (final s in snapshot.sessions)
                    NeoRow(
                      leading: Icon(s.current ? NeoIcons.mobile : NeoIcons.desktop),
                      title: s.userAgent.isEmpty ? l10n.sessionsUnknownDevice : s.userAgent,
                      subtitle: _sessionSubtitle(l10n, s),
                      trailing: s.current && snapshot.currentAppSessionId == null
                          ? Text(
                              (isDesktopPlatform ? l10n.desktopSessionsThisComputer : l10n.settingsSessionsThisPhone),
                              style: NeoText.caption.copyWith(color: c.ink2),
                            )
                          : NeoTextButton(
                              key: ValueKey('end-browser-session-${s.id}'),
                              label: l10n.sessionsEnd,
                              onPressed: _busy ? null : () => _endSession(s),
                            ),
                    ),
                ],
                if (anySessions)
                  Padding(
                    padding: const EdgeInsets.only(top: NeoSpace.s3),
                    child: Align(
                      alignment: AlignmentDirectional.centerStart,
                      child: NeoButton(
                        key: _target.keyFor(l10n.sessionsSignOutEverywhere),
                        label: l10n.sessionsSignOutEverywhere,
                        icon: NeoIcons.signOut,
                        onPressed: _busy ? null : _signOutEverywhere,
                      ),
                    ),
                  ),
              ],
            );

            final devicesCol = Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                GroupLabel(l10n.settingsDevicesHeading, key: _target.keyFor(l10n.settingsDevicesHeading)),
                if (snapshot.devicesPermissionDenied)
                  NoticeBox(icon: NeoIcons.about, text: l10n.settingsDevicesNoPermission)
                else if (snapshot.devices.isEmpty)
                  Padding(
                    padding: const EdgeInsets.symmetric(vertical: NeoSpace.s3),
                    child: Text(l10n.settingsDevicesEmpty, style: NeoText.body.copyWith(color: c.ink2)),
                  )
                else ...[
                  const Hairline(),
                  for (final d in snapshot.devices)
                    NeoRow(
                      leading: Icon(_deviceIcon(d.deviceType)),
                      title: d.name,
                      subtitle: d.registered ? l10n.settingsDeviceOnline : l10n.settingsDeviceOffline,
                    ),
                ],
              ],
            );

            return RefreshIndicator(
              color: c.ink,
              onRefresh: () => ref.read(sessionsAndDevicesProvider.notifier).refresh(),
              child: SingleChildScrollView(
                physics: const AlwaysScrollableScrollPhysics(),
                padding: const EdgeInsetsDirectional.fromSTEB(NeoSpace.s5, 0, NeoSpace.s5, NeoSpace.s7),
                child: Center(
                  child: ConstrainedBox(
                    constraints: BoxConstraints(maxWidth: isTablet ? 980 : 640),
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.stretch,
                      children: [
                        PageBar(backLabel: l10n.commonBack, onBack: () => context.pop()),
                        PageTitle(l10n.settingsSessionsAndDevices),
                        const SizedBox(height: NeoSpace.s2),
                        if (isTablet)
                          Row(
                            crossAxisAlignment: CrossAxisAlignment.start,
                            children: [
                              Expanded(child: sessionsCol),
                              const SizedBox(width: NeoSpace.s6),
                              Expanded(child: devicesCol),
                            ],
                          )
                        else ...[
                          sessionsCol,
                          const SizedBox(height: NeoSpace.s4),
                          devicesCol,
                        ],
                      ],
                    ),
                  ),
                ),
              ),
            );
          },
        ),
      ),
    );
  }
}

class _CenteredPage extends StatelessWidget {
  const _CenteredPage({required this.title, required this.child});

  final String title;
  final Widget child;

  @override
  Widget build(BuildContext context) => Center(
    child: ConstrainedBox(
      constraints: const BoxConstraints(maxWidth: 640),
      child: ListView(
        padding: const EdgeInsetsDirectional.fromSTEB(NeoSpace.s5, 0, NeoSpace.s5, NeoSpace.s6),
        children: [
          PageBar(backLabel: context.l10n.commonBack, onBack: () => context.pop()),
          PageTitle(title),
          child,
        ],
      ),
    ),
  );
}

IconData _deviceIcon(String type) => switch (type) {
  'desk_phone' => NeoIcons.deskPhone,
  'mobile' => NeoIcons.mobile,
  _ => NeoIcons.desktop,
};

String _appSessionSubtitle(AppLocalizations l10n, AppSession s, {required bool isCurrent}) {
  final parts = <String>[
    if (isCurrent) (isDesktopPlatform ? l10n.desktopSessionsThisComputer : l10n.settingsSessionsThisPhone),
    if (s.createdAt.isNotEmpty) l10n.sessionsStartedAt(_shortStamp(s.createdAt)),
    if (s.lastUsedAt.isNotEmpty) l10n.sessionsLastSeen(_shortStamp(s.lastUsedAt)),
  ];
  return parts.join(', ');
}

String _sessionSubtitle(AppLocalizations l10n, Session s) {
  final parts = <String>[
    if (s.ip.isNotEmpty) l10n.sessionsStartedFrom(_shortStamp(s.createdAt), s.ip),
    if (s.lastSeenAt.isNotEmpty) l10n.sessionsLastSeen(_shortStamp(s.lastSeenAt)),
  ];
  return parts.join(', ');
}

String _shortStamp(String iso) {
  final parsed = DateTime.tryParse(iso);
  if (parsed == null) return iso;
  final dt = toDisplayTime(parsed);
  final y = dt.year.toString().padLeft(4, '0');
  final m = dt.month.toString().padLeft(2, '0');
  final d = dt.day.toString().padLeft(2, '0');
  final hh = dt.hour.toString().padLeft(2, '0');
  final mm = dt.minute.toString().padLeft(2, '0');
  return '$y-$m-$d $hh:$mm';
}
