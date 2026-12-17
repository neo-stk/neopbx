import 'dart:async';

import 'package:flutter/foundation.dart' show mapEquals;
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:material_ui/material_ui.dart';

import '../../design/design.dart';
import '../../l10n/l10n.dart';
import 'call_providers.dart';
import 'call_service.dart';
import 'call_state.dart';

/// Strip shown above the tabs when the person is in a call on another device
/// ("In a call on your Desktop app" + "Take it here").
class ElsewhereCallStrip extends StatelessWidget {
  const ElsewhereCallStrip({required this.call, required this.onTake, super.key});

  final ElsewhereCall call;
  final VoidCallback? onTake;

  @override
  Widget build(BuildContext context) {
    final l10n = context.l10n;
    final c = context.neo;
    final label = call.taking ? l10n.callElsewhereTaking : l10n.callElsewhereTakeHere;
    return NeoPressable(
      onPressed: call.taking ? null : onTake,
      builder: (context, state) => Container(
        constraints: const BoxConstraints(minHeight: 48),
        padding: const EdgeInsetsDirectional.fromSTEB(NeoSpace.s5, 0, NeoSpace.s3, 0),
        // A plain row with a hairline under it, as the web caller's strip:
        // no tint and no coloured edge ("Flat").
        decoration: BoxDecoration(
          color: state.pressed ? c.pressed : null,
          border: Border(bottom: BorderSide(color: c.line)),
        ),
        child: Row(
          children: [
            Expanded(
              child: Text(
                l10n.callElsewhereOnDevice(call.deviceName),
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
                style: NeoText.bodyStrong.copyWith(color: c.ink),
              ),
            ),
            const SizedBox(width: NeoSpace.s3),
            Text(label, style: NeoText.bodyStrong.copyWith(color: c.ink)),
            Icon(NeoIcons.next, color: c.ink2),
          ],
        ),
      ),
    );
  }
}

/// Hosts call-level sheets and notices (emergency dialer handoff, one-sentence
/// permission rationale prompts, microphone blocked routing and move/error
/// feedback) without coupling [MobileCallService] to [BuildContext].
class CallSessionHost extends ConsumerStatefulWidget {
  const CallSessionHost({required this.child, super.key});

  final Widget child;

  @override
  ConsumerState<CallSessionHost> createState() => _CallSessionHostState();
}

class _CallSessionHostState extends ConsumerState<CallSessionHost> {
  // The emergency notice on screen: it stays until closed, and other notices
  // wait behind it (#2324)
  ScaffoldFeatureController<SnackBar, SnackBarClosedReason>? _emergencyBar;
  CallNoticeKind? _emergencyKind;
  MobileCallService? _boundService;
  Map<String, String>? _sentLabels;

  /// The phone shows some call screens itself (Android: the screen over the
  /// lock screen, the call notifications): they get the app's texts in the
  /// person's language.
  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    final labels = telecomLabels(context.l10n);
    if (mapEquals(labels, _sentLabels)) return;
    _sentLabels = labels;
    unawaited(ref.read(telecomProvider).setLabels(labels).catchError((Object _) {}));
  }

  @override
  void dispose() {
    if (_boundService?.onRequestPermission == _showPermissionReason) {
      _boundService?.onRequestPermission = null;
    }
    super.dispose();
  }

  Future<bool> _showPermissionReason(CallPermissionKind kind) async {
    if (!mounted) return true;
    final l10n = context.l10n;
    final (title, reason) = switch (kind) {
      CallPermissionKind.microphone => (l10n.microphone, l10n.callPermMicReason),
      CallPermissionKind.bluetooth => (l10n.settingsRouteBluetooth, l10n.callPermBluetoothReason),
      CallPermissionKind.notifications => (l10n.settingsNotifications, l10n.callPermNotificationsReason),
    };
    final allowed = await showNeoSheet<bool>(
      context: context,
      builder: (sheetContext, bottom) => NeoSheet(
        title: title,
        bottom: bottom,
        body: Text(reason, style: NeoText.body.copyWith(color: sheetContext.neo.ink)),
        actions: [
          NeoButton(
            label: l10n.cancel,
            height: bottom ? 48 : 44,
            onPressed: () => Navigator.of(sheetContext).pop(false),
          ),
          NeoButton(
            label: l10n.callPermAllow,
            kind: NeoButtonKind.primary,
            height: bottom ? 48 : 44,
            onPressed: () => Navigator.of(sheetContext).pop(true),
          ),
        ],
      ),
    );
    return allowed ?? false;
  }

  void _handleNotice(CallNotice notice) {
    if (!mounted) return;
    final l10n = context.l10n;
    if (notice.kind == CallNoticeKind.emergencyHandedToDialer) {
      final number = notice.number ?? '';
      unawaited(
        showNeoSheet<void>(
          context: context,
          builder: (sheetContext, bottom) => NeoSheet(
            title: l10n.callEmergencyTitle,
            bottom: bottom,
            body: Text(l10n.callEmergencyText, style: NeoText.body.copyWith(color: sheetContext.neo.ink)),
            actions: [
              NeoButton(label: l10n.close, height: bottom ? 48 : 44, onPressed: () => Navigator.of(sheetContext).pop()),
              if (number.isNotEmpty)
                NeoButton(
                  label: l10n.callEmergencyOpen,
                  kind: NeoButtonKind.primary,
                  height: bottom ? 48 : 44,
                  onPressed: () {
                    Navigator.of(sheetContext).pop();
                    unawaited(ref.read(phoneDialerProvider).openDialer(number));
                  },
                ),
            ],
          ),
        ),
      );
      return;
    }

    if (notice.kind == CallNoticeKind.microphoneDenied) {
      final router = GoRouter.maybeOf(context);
      if (router != null && router.state.uri.path != '/dial' && router.state.uri.path != '/no-microphone') {
        unawaited(router.push('/no-microphone'));
      }
      return;
    }

    // The socket is back: the emergency call that may not have gone out
    // goes on, and so does its notice
    if (notice.kind == CallNoticeKind.emergencyBack) {
      if (_emergencyKind == CallNoticeKind.emergencyMayNotBeOut) _emergencyBar?.close();
      return;
    }
    final text = _noticeText(l10n, notice);
    if (text == null || text.isEmpty) return;
    final messenger = ScaffoldMessenger.maybeOf(context);
    final emergency =
        notice.kind == CallNoticeKind.emergencyNotPlaced || notice.kind == CallNoticeKind.emergencyMayNotBeOut;
    // An emergency notice is never replaced by another kind: that one waits
    // behind it until it is closed
    if (emergency || _emergencyBar == null) messenger?.hideCurrentSnackBar();
    // What did not reach the server stays until the person closes it, also
    // while the app is off the screen (#2324)
    final stays = switch (notice.kind) {
      CallNoticeKind.hangupNotSent ||
      CallNoticeKind.hangupDropped ||
      CallNoticeKind.actionNotSent ||
      CallNoticeKind.emergencyNotPlaced ||
      CallNoticeKind.emergencyMayNotBeOut => true,
      _ => false,
    };
    final bar = messenger?.showSnackBar(
      SnackBar(
        content: Text(text),
        duration: stays ? const Duration(days: 1) : const Duration(milliseconds: 4000),
        showCloseIcon: stays,
      ),
    );
    if (emergency && bar != null) {
      _emergencyBar = bar;
      _emergencyKind = notice.kind;
      unawaited(
        bar.closed.then((_) {
          if (identical(_emergencyBar, bar)) {
            _emergencyBar = null;
            _emergencyKind = null;
          }
        }),
      );
    }
  }

  static String? _noticeText(AppLocalizations l10n, CallNotice notice) => switch (notice.kind) {
    CallNoticeKind.noExtension => l10n.callErrorNoExtension,
    CallNoticeKind.deviceDisabled => l10n.callErrorDeviceDisabled,
    CallNoticeKind.deviceLimit => l10n.callErrorDeviceLimit,
    CallNoticeKind.signedOut => l10n.callErrorSignedOut,
    CallNoticeKind.registrationRefused => l10n.callErrorRegistrationRefused,
    CallNoticeKind.network => l10n.callErrorNetwork,
    CallNoticeKind.moveRinging => l10n.callMoveRinging(notice.deviceName ?? ''),
    CallNoticeKind.moveDone => l10n.callMoveDone(notice.deviceName ?? ''),
    CallNoticeKind.moveFailed => notice.detail ?? l10n.callMoveFailed,
    CallNoticeKind.moveBusy => l10n.callMoveFailedBusy(notice.deviceName ?? ''),
    CallNoticeKind.moveDeclined => l10n.callMoveFailedDeclined(notice.deviceName ?? ''),
    CallNoticeKind.moveNoAnswer => l10n.callMoveFailedNoAnswer(notice.deviceName ?? ''),
    CallNoticeKind.moveNotConfirmed => l10n.callMoveFailedNotConfirmed(notice.deviceName ?? ''),
    CallNoticeKind.moveUnavailable => l10n.callMoveFailedUnavailable(notice.deviceName ?? ''),
    CallNoticeKind.takeFailed => l10n.callElsewhereTakeFailed(notice.deviceName ?? ''),
    CallNoticeKind.recordingRefused => notice.detail ?? l10n.errorNoPermission,
    CallNoticeKind.faxTaken => l10n.callFaxTaken,
    CallNoticeKind.emergencyThroughPhoneSystem => l10n.callEmergencyThroughPbx,
    CallNoticeKind.emergencyNotPlaced => l10n.callEmergencyNotPlaced,
    CallNoticeKind.faxTakeFailed => notice.detail ?? l10n.faxActionFailed,
    CallNoticeKind.hangupNotSent => l10n.callHangupNotSent,
    CallNoticeKind.actionNotSent => l10n.callActionNotSent,
    CallNoticeKind.hangupSent => l10n.callHangupSent,
    CallNoticeKind.hangupDropped => l10n.callHangupDropped,
    CallNoticeKind.emergencyMayNotBeOut => l10n.callEmergencyMayNotBeOut,
    CallNoticeKind.emergencyBack => null,
    CallNoticeKind.transferSent ||
    CallNoticeKind.transferDone ||
    CallNoticeKind.emergencyHandedToDialer ||
    CallNoticeKind.microphoneDenied ||
    CallNoticeKind.callEnded => null,
  };

  @override
  Widget build(BuildContext context) {
    final source = ref.watch(callStateSourceProvider);
    if (source is MobileCallService && !identical(_boundService, source)) {
      if (_boundService?.onRequestPermission == _showPermissionReason) {
        _boundService?.onRequestPermission = null;
      }
      _boundService = source;
      source.onRequestPermission = _showPermissionReason;
    }
    ref.listen(callNoticesProvider, (_, next) {
      final notice = next.value;
      if (notice != null) _handleNotice(notice);
    });
    return widget.child;
  }
}

/// The texts of the phone's own call screens and notifications.
Map<String, String> telecomLabels(AppLocalizations l10n) => <String, String>{
  'answer': l10n.answer,
  'decline': l10n.decline,
  'incomingCall': l10n.callSystemIncoming,
  'incomingVideoCall': l10n.callSystemIncomingVideo,
  'inCall': l10n.callSystemInCall,
  'onHold': l10n.callSystemOnHold,
  'muted': l10n.callSystemMuted,
  'onHoldMuted': l10n.callSystemOnHoldMuted,
  'channelIncoming': l10n.settingsNotifyCalls,
  'channelOngoing': l10n.settingsNotifyOngoing,
};
