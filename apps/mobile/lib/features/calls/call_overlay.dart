import 'dart:async';

import 'package:flutter/foundation.dart' show mapEquals;
import 'package:flutter/services.dart';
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
  // The notice on screen and those that wait for it: an emergency notice
  // goes first, a notice that stays waits until it is closed (#2324)
  _ShownNotice? _shown;
  final List<CallNotice> _waiting = <CallNotice>[];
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
    _unbind();
    super.dispose();
  }

  void _unbind() {
    final service = _boundService;
    if (service?.onRequestPermission == _showPermissionReason) service?.onRequestPermission = null;
    if (service?.onAskBesideEmergency == _askBesideEmergency) service?.onAskBesideEmergency = null;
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

  /// Whether to take another call during an emergency call: only the button
  /// says yes, and the question closes once there is nothing to ask.
  Future<bool> _askBesideEmergency(Future<void> over) async {
    if (!mounted) return false;
    final l10n = context.l10n;
    var open = true;
    final answer = showNeoSheet<bool>(
      context: context,
      builder: (sheetContext, bottom) {
        unawaited(
          over.then((_) {
            if (open && sheetContext.mounted) Navigator.of(sheetContext).pop(false);
          }),
        );
        void stay() => Navigator.of(sheetContext).pop(false);
        final sheet = NeoSheet(
          title: l10n.callEmergencyTitle,
          bottom: bottom,
          stacked: true,
          body: Text(l10n.callEmergencyOtherText, style: NeoText.body.copyWith(color: sheetContext.neo.ink)),
          actions: [
            NeoButton(
              key: const ValueKey('emergency-other-take'),
              label: l10n.callEmergencyOtherTake,
              kind: NeoButtonKind.fill,
              height: bottom ? 48 : 44,
              onPressed: () => Navigator.of(sheetContext).pop(true),
            ),
            NeoButton(
              key: const ValueKey('emergency-other-stay'),
              label: l10n.callEmergencyOtherStay,
              kind: NeoButtonKind.primary,
              height: bottom ? 48 : 44,
              onPressed: stay,
            ),
          ],
        );
        return CallbackShortcuts(
          bindings: {
            const SingleActivator(LogicalKeyboardKey.enter): stay,
            const SingleActivator(LogicalKeyboardKey.numpadEnter): stay,
            const SingleActivator(LogicalKeyboardKey.escape): stay,
          },
          child: Focus(autofocus: true, child: sheet),
        );
      },
    );
    final yes = await answer ?? false;
    open = false;
    return yes;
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

    _queueNotice(notice);
  }

  static bool _isEmergency(CallNoticeKind kind) =>
      kind == CallNoticeKind.emergencyNotPlaced || kind == CallNoticeKind.emergencyMayNotBeOut;

  /// What did not reach the server, an emergency call above all, stays until
  /// the person closes it, also while the app is off the screen (#2324).
  static bool _stays(CallNoticeKind kind) => switch (kind) {
    CallNoticeKind.hangupNotSent ||
    CallNoticeKind.hangupDropped ||
    CallNoticeKind.actionNotSent ||
    CallNoticeKind.keyUnconfirmed ||
    CallNoticeKind.replyNotSent ||
    CallNoticeKind.emergencyNotPlaced ||
    CallNoticeKind.emergencyMayNotBeOut => true,
    _ => false,
  };

  void _queueNotice(CallNotice notice) {
    final shown = _shown?.notice;
    // When several keys expire together, one warning covers the sequence.
    if (notice.kind == CallNoticeKind.keyUnconfirmed &&
        (shown?.kind == notice.kind || _waiting.any((n) => n.kind == notice.kind))) {
      return;
    }
    // The socket is back: the emergency call that may not have gone out goes
    // on, and so does its notice
    if (notice.kind == CallNoticeKind.emergencyBack) {
      _waiting.removeWhere((n) => n.kind == CallNoticeKind.emergencyMayNotBeOut);
      if (shown?.kind == CallNoticeKind.emergencyMayNotBeOut) {
        _closeShown(comesBack: false);
        // What stepped aside for it or waited behind it comes now
        _next();
      }
      return;
    }
    // An emergency notice never waits. It replaces an earlier one ("did not
    // go out" replaces "may not have gone out"); a notice that stays steps
    // aside for it and comes back after it
    if (_isEmergency(notice.kind)) {
      _waiting.removeWhere((n) => _isEmergency(n.kind));
      if (shown != null) _closeShown(comesBack: !_isEmergency(shown.kind) && _stays(shown.kind));
      _show(notice);
      return;
    }
    // Anything else waits behind a notice that stays, and replaces a short one
    if (shown != null && _stays(shown.kind)) {
      _waiting.add(notice);
      return;
    }
    if (shown != null) _closeShown(comesBack: false);
    _show(notice);
  }

  void _closeShown({required bool comesBack}) {
    final shown = _shown;
    if (shown == null) return;
    _shown = null;
    if (comesBack) _waiting.insert(0, shown.notice);
    shown.bar.close();
  }

  void _show(CallNotice notice) {
    if (!mounted) return;
    final text = _noticeText(context.l10n, notice);
    final messenger = ScaffoldMessenger.maybeOf(context);
    if (text == null || text.isEmpty || messenger == null) {
      _next();
      return;
    }
    final stays = _stays(notice.kind);
    final bar = messenger.showSnackBar(
      SnackBar(
        content: Text(text),
        duration: stays ? const Duration(days: 1) : const Duration(milliseconds: 4000),
        showCloseIcon: stays,
      ),
    );
    final entry = _ShownNotice(notice, bar);
    _shown = entry;
    unawaited(
      bar.closed.then((_) {
        // Closed by the person or its time, not stepped aside: the next one
        if (identical(_shown, entry)) {
          _shown = null;
          _next();
        }
      }),
    );
  }

  /// The next waiting notice, an emergency one first.
  void _next() {
    if (_waiting.isEmpty || !mounted) return;
    final emergency = _waiting.indexWhere((n) => _isEmergency(n.kind));
    _show(_waiting.removeAt(emergency < 0 ? 0 : emergency));
  }

  static String? _noticeText(AppLocalizations l10n, CallNotice notice) => switch (notice.kind) {
    CallNoticeKind.noExtension => l10n.callErrorNoExtension,
    CallNoticeKind.deviceDisabled => l10n.phoneDeviceDisabled,
    CallNoticeKind.deviceLimit => l10n.callErrorDeviceLimit,
    CallNoticeKind.signedOut => l10n.callErrorSignedOut,
    CallNoticeKind.registrationRefused => l10n.callErrorRegistrationRefused,
    CallNoticeKind.network => l10n.callErrorNetwork,
    CallNoticeKind.moveRinging => l10n.callMoveRinging(notice.deviceName ?? ''),
    CallNoticeKind.moveFailed => notice.detail ?? l10n.callMoveFailed,
    CallNoticeKind.moveBusy => l10n.callMoveFailedBusy(notice.deviceName ?? ''),
    CallNoticeKind.moveDeclined => l10n.callMoveFailedDeclined(notice.deviceName ?? ''),
    CallNoticeKind.moveNoAnswer => l10n.callMoveFailedNoAnswer(notice.deviceName ?? ''),
    CallNoticeKind.moveNotConfirmed => l10n.callMoveFailedNotConfirmed(notice.deviceName ?? ''),
    CallNoticeKind.moveUnavailable => l10n.callMoveFailedUnavailable(notice.deviceName ?? ''),
    CallNoticeKind.takeFailed => l10n.callElsewhereTakeFailed(notice.deviceName ?? ''),
    CallNoticeKind.recordingRefused => notice.detail ?? l10n.errorNoPermission,
    CallNoticeKind.faxTaken => l10n.callFaxTaken,
    CallNoticeKind.doorNotOpened => notice.detail ?? l10n.callDoorNotOpened,
    CallNoticeKind.emergencyThroughPhoneSystem => l10n.callEmergencyThroughPbx,
    CallNoticeKind.emergencyNotPlaced => l10n.callEmergencyNotPlaced,
    CallNoticeKind.faxTakeFailed => notice.detail ?? l10n.faxActionFailed,
    CallNoticeKind.addRinging => l10n.callAddRinging(notice.targetName ?? ''),
    CallNoticeKind.addNoAnswer => l10n.callAddNoAnswer(notice.targetName ?? ''),
    CallNoticeKind.addBusy => l10n.callAddBusy(notice.targetName ?? ''),
    CallNoticeKind.addDeclined => l10n.callAddDeclined(notice.targetName ?? ''),
    CallNoticeKind.addFailed => notice.detail ?? l10n.callAddUnavailable(notice.targetName ?? ''),
    CallNoticeKind.hangupNotSent => l10n.callHangupNotSent,
    CallNoticeKind.actionNotSent => l10n.callActionNotSent,
    CallNoticeKind.keyUnconfirmed => l10n.callKeyUnconfirmed,
    CallNoticeKind.replyNotSent => l10n.chatSendFailed,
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
      _unbind();
      _boundService = source;
      source
        ..onRequestPermission = _showPermissionReason
        ..onAskBesideEmergency = _askBesideEmergency;
    }
    if (source is MobileCallService) source.mobileName = context.l10n.callMoveMobile;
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

class _ShownNotice {
  _ShownNotice(this.notice, this.bar);

  final CallNotice notice;
  final ScaffoldFeatureController<SnackBar, SnackBarClosedReason> bar;
}
