import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';

import '../../app/providers.dart';
import '../../core/api/api_caller.dart';
import '../../core/api/generated/neopbx_api.g.dart';
import '../../core/display_time.dart';
import '../../design/design.dart';
import '../../l10n/l10n.dart';
import '../calls/call_providers.dart';
import '../calls/call_service.dart';
import '../calls/phone_watch.dart';
import '../dialpad/number_format.dart' show formatNumber;
import '../shell/home_shell.dart' show phoneSystemReachabilityText;
import 'status_repository.dart';

/// The status's name in the person's language, preferring server or extension
/// custom names for `custom_1` and `custom_2`.
String statusLabel(AppLocalizations l10n, String id, {StatusNames? names}) => switch (id) {
  'available' => l10n.statusAvailable,
  'away' => l10n.statusAway,
  'dnd' => l10n.statusDnd,
  'custom_1' => names != null && names.custom1.trim().isNotEmpty ? names.custom1.trim() : l10n.forwardingStatusCustom1,
  'custom_2' => names != null && names.custom2.trim().isNotEmpty ? names.custom2.trim() : l10n.forwardingStatusCustom2,
  _ => id,
};

/// Plain sentence saying what a status does to incoming calls.
String? statusDetail(AppLocalizations l10n, StatusChoice choice) {
  if (choice.id == 'dnd') return l10n.statusDndDetail;
  final profile = choice.profile;
  if (profile != null && !profile.ringDevices) return l10n.statusNoRingDetail;
  return switch (choice.id) {
    'available' => l10n.statusAvailableDetail,
    'away' => l10n.statusAwayDetail,
    'custom_1' || 'custom_2' => l10n.statusAvailableDetail,
    _ => null,
  };
}

/// Formats a temporary status's end time in the phone's 12/24-hour format.
String formatStatusTime(BuildContext context, DateTime until) {
  final local = toDisplayTime(until);
  return MaterialLocalizations.of(context).formatTimeOfDay(
    TimeOfDay(hour: local.hour, minute: local.minute),
    alwaysUse24HourFormat: MediaQuery.alwaysUse24HourFormatOf(context),
  );
}

/// Compact summary of the person's status for Settings and semantics.
String statusSummaryLine(BuildContext context, AppLocalizations l10n, MyStatusSnapshot snapshot) {
  final parts = <String>[
    statusLabel(l10n, snapshot.status, names: snapshot.names),
    if (snapshot.until != null) l10n.statusUntilShort(formatStatusTime(context, snapshot.until!)),
    if (snapshot.message.isNotEmpty) snapshot.message,
  ];
  return parts.join(', ');
}

/// The status button on the dial pad; it opens the status sheet.
class StatusPickerButton extends ConsumerWidget {
  const StatusPickerButton({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = context.l10n;
    final asyncStatus = ref.watch(myStatusProvider);
    if (asyncStatus.isLoading && !asyncStatus.hasValue) {
      return const SizedBox(height: NeoSize.touch);
    }
    final snapshot = asyncStatus.value;
    if (snapshot == null) {
      return Builder(
        builder: (anchor) => StatusButton(
          kind: PresenceKind.offline,
          label: l10n.statusTitle,
          semanticLabel: l10n.statusChange(l10n.statusTitle),
          onPressed: () => showStatusSheet(context, ref, anchor: anchor),
        ),
      );
    }
    if (!snapshot.hasExtension) {
      return ConstrainedBox(
        constraints: const BoxConstraints(minHeight: NeoSize.touch),
        child: Align(
          alignment: AlignmentDirectional.centerStart,
          widthFactor: 1,
          child: Padding(
            padding: const EdgeInsetsDirectional.only(start: NeoSpace.s2),
            child: Text(l10n.callErrorNoExtension, style: NeoText.caption.copyWith(color: context.neo.ink2)),
          ),
        ),
      );
    }
    final baseLabel = statusLabel(l10n, snapshot.status, names: snapshot.names);
    final buttonLabel = snapshot.until == null
        ? baseLabel
        : '$baseLabel, ${l10n.statusUntilShort(formatStatusTime(context, snapshot.until!))}';
    final semanticSummary = statusSummaryLine(context, l10n, snapshot);
    return Builder(
      builder: (anchor) => StatusButton(
        kind: snapshot.currentKind,
        label: buttonLabel,
        semanticLabel: l10n.statusChange(semanticSummary),
        onPressed: () => showStatusSheet(context, ref, anchor: anchor),
      ),
    );
  }
}

/// Says that this app takes no calls and why, once its phone has been missing for a while; the app
/// goes on trying, and Try again does so at once. Nothing while the phone is registered.
class PhoneProblemRow extends ConsumerWidget {
  const PhoneProblemRow({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = context.l10n;
    final system = ref.watch(activeSystemProvider);
    final problem = ref.watch(phoneProblemsProvider.select((p) => p[system?.id]));
    if (system == null || !system.signedIn || problem == null) return const SizedBox.shrink();
    // What the server or its certificate said is closer than "cannot be reached"
    final block = ref.watch(activeReachabilityBlockProvider);
    final reason = block != null && problem == PhoneProblem.network
        ? phoneSystemReachabilityText(l10n, block)
        : phoneProblemText(l10n, problem);
    return Padding(
      key: const ValueKey('phone-problem'),
      padding: const EdgeInsetsDirectional.fromSTEB(NeoSpace.s4, NeoSpace.s1, NeoSpace.s4, NeoSpace.s1),
      child: Row(
        children: [
          Expanded(
            child: NoticeBox(text: '${l10n.phoneNoCalls} $reason', icon: NeoIcons.problem),
          ),
          const SizedBox(width: NeoSpace.s2),
          NeoButton(
            label: l10n.commonRetry,
            onPressed: () {
              final source = ref.read(callStateSourceProvider);
              if (source is MobileCallService) source.connectPhone(system.id);
            },
          ),
        ],
      ),
    );
  }
}

/// The call forwards that are on, each with where the calls go and the button that switches it off.
/// Nothing while there is none.
class ForwardRows extends ConsumerStatefulWidget {
  const ForwardRows({super.key});

  @override
  ConsumerState<ForwardRows> createState() => _ForwardRowsState();
}

class _ForwardRowsState extends ConsumerState<ForwardRows> {
  bool _busy = false;
  String? _error;

  Future<void> _turnOff(String forwardCase) async {
    final l10n = context.l10n;
    setState(() {
      _busy = true;
      _error = null;
    });
    String? error;
    try {
      await ref.read(myStatusProvider.notifier).turnOffForward(forwardCase);
    } on ApiException catch (e) {
      error = e.message.trim().isNotEmpty ? e.message.trim() : l10n.errorTryAgain;
    } on Object {
      error = l10n.errorTryAgain;
    }
    if (mounted) {
      setState(() {
        _busy = false;
        _error = error;
      });
    }
  }

  @override
  Widget build(BuildContext context) {
    final l10n = context.l10n;
    final forwards = ref.watch(myStatusProvider.select((s) => s.value?.forwards)) ?? const [];
    if (forwards.isEmpty) return const SizedBox.shrink();
    return Padding(
      key: const ValueKey('call-forwards'),
      padding: const EdgeInsetsDirectional.symmetric(horizontal: NeoSpace.s4, vertical: NeoSpace.s1),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          for (final f in forwards)
            Row(
              children: [
                Expanded(
                  child: NoticeBox(text: forwardText(l10n, f), icon: NeoIcons.transfer),
                ),
                const SizedBox(width: NeoSpace.s2),
                NeoButton(label: l10n.forwardTurnOff, onPressed: _busy ? null : () => _turnOff(f.forwardCase)),
              ],
            ),
          if (_error != null) NoticeBox(text: _error!, icon: NeoIcons.problem),
        ],
      ),
    );
  }
}

/// Which calls go where, in one sentence.
String forwardText(AppLocalizations l10n, ActiveForward f) {
  final number = formatNumber(f.number);
  return switch (f.forwardCase) {
    'no_answer' => l10n.forwardActiveNoAnswer(number),
    'busy' => l10n.forwardActiveBusy(number),
    _ => l10n.forwardActiveAll(number),
  };
}

/// Why no phone is registered, in one sentence.
String phoneProblemText(AppLocalizations l10n, PhoneProblem problem) => switch (problem) {
  PhoneProblem.network => l10n.callErrorNetwork,
  PhoneProblem.server => l10n.phoneServerRefused,
  PhoneProblem.signInUnreadable => l10n.phoneSignInUnreadable,
  PhoneProblem.deviceDisabled => l10n.phoneDeviceDisabled,
  PhoneProblem.deviceRemoved => l10n.phoneDeviceRemoved,
  PhoneProblem.deviceLimit => l10n.callErrorDeviceLimit,
  PhoneProblem.replaced => l10n.phoneReplaced,
  PhoneProblem.refused => l10n.callErrorRegistrationRefused,
  PhoneProblem.signedOut => l10n.callErrorSignedOut,
};

/// Opens the status sheet.
Future<void> showStatusSheet(BuildContext context, WidgetRef ref, {BuildContext? anchor}) => showNeoSheet<void>(
  context: context,
  anchor: anchor,
  builder: (context, bottom) => _StatusSheet(bottom: bottom),
);

enum _DurationPreset {
  forever(null),
  m30(1800),
  h1(3600),
  h2(7200),
  h4(14400),
  h8(28800),
  custom(null);

  const _DurationPreset(this.seconds);

  final int? seconds;
}

class _StatusSheet extends ConsumerStatefulWidget {
  const _StatusSheet({required this.bottom});

  final bool bottom;

  @override
  ConsumerState<_StatusSheet> createState() => _StatusSheetState();
}

class _StatusSheetState extends ConsumerState<_StatusSheet> {
  final _messageController = TextEditingController();
  bool _initialised = false;
  bool _saving = false;
  String _selected = 'available';
  _DurationPreset _duration = _DurationPreset.forever;
  DateTime? _customUntil;
  String _revertTo = 'available';
  String? _messageError;
  String? _untilError;
  String? _formError;

  @override
  void dispose() {
    _messageController.dispose();
    super.dispose();
  }

  void _seedFrom(MyStatusSnapshot snapshot) {
    if (_initialised) return;
    _initialised = true;
    _selected = snapshot.status;
    _messageController.text = snapshot.message;
    if (snapshot.until != null) {
      _duration = _DurationPreset.custom;
      _customUntil = snapshot.until;
      _revertTo = snapshot.revertTo.isEmpty ? 'available' : snapshot.revertTo;
    } else {
      _duration = _DurationPreset.forever;
      _customUntil = null;
      _revertTo = 'available';
    }
  }

  Future<void> _pickCustomTime() async {
    final now = ref.read(statusClockProvider)();
    final initial = _customUntil?.toLocal() ?? now.add(const Duration(hours: 1));
    final picked = await showTimePicker(
      context: context,
      initialTime: TimeOfDay(hour: initial.hour, minute: initial.minute),
    );
    if (picked == null || !mounted) return;
    var candidate = DateTime(now.year, now.month, now.day, picked.hour, picked.minute);
    if (!candidate.isAfter(now)) {
      candidate = DateTime(now.year, now.month, now.day + 1, picked.hour, picked.minute);
    }
    setState(() {
      _duration = _DurationPreset.custom;
      _customUntil = candidate;
      _untilError = null;
      _formError = null;
    });
  }

  Future<void> _save() async {
    final l10n = context.l10n;
    setState(() {
      _saving = true;
      _messageError = null;
      _untilError = null;
      _formError = null;
    });
    final request = StatusUpdateRequest(
      status: _selected,
      message: _messageController.text.trim(),
      durationSeconds: _duration.seconds,
      until: _duration == _DurationPreset.custom ? _customUntil : null,
      revertTo: _duration == _DurationPreset.forever ? null : _revertTo,
    );
    try {
      await ref.read(myStatusProvider.notifier).setStatus(request);
      if (mounted) Navigator.of(context).pop();
    } on ApiException catch (e) {
      if (!mounted) return;
      _applyError(e, l10n);
    } on Object {
      if (!mounted) return;
      setState(() {
        _saving = false;
        _formError = l10n.errorTryAgain;
      });
    }
  }

  Future<void> _clear() async {
    final l10n = context.l10n;
    setState(() {
      _saving = true;
      _messageError = null;
      _untilError = null;
      _formError = null;
    });
    try {
      await ref.read(myStatusProvider.notifier).clearStatus();
      if (mounted) Navigator.of(context).pop();
    } on ApiException catch (e) {
      if (!mounted) return;
      _applyError(e, l10n);
    } on Object {
      if (!mounted) return;
      setState(() {
        _saving = false;
        _formError = l10n.errorTryAgain;
      });
    }
  }

  void _applyError(ApiException e, AppLocalizations l10n) {
    final text = _messageForError(e, l10n);
    setState(() {
      _saving = false;
      switch (e.code) {
        case 'status_message_invalid':
          _messageError = text;
        case 'status_until_invalid':
          _untilError = text;
        default:
          _formError = text;
      }
    });
  }

  String _messageForError(ApiException e, AppLocalizations l10n) {
    if (e.message.trim().isNotEmpty) return e.message.trim();
    if (e.status == 403 || e.code == 'permission_denied') return l10n.errorNoPermission;
    if (e.code == 'no_extension') return l10n.forwardingNoExtension;
    if (e.failure == ApiFailure.network) return l10n.errorNetwork;
    return l10n.errorTryAgain;
  }

  String _presetLabel(BuildContext context, AppLocalizations l10n, _DurationPreset preset) => switch (preset) {
    _DurationPreset.forever => l10n.forwardingDurationNone,
    _DurationPreset.m30 => l10n.statusDuration30m,
    _DurationPreset.h1 => l10n.statusDuration1h,
    _DurationPreset.h2 => l10n.statusDuration2h,
    _DurationPreset.h4 => l10n.statusDuration4h,
    _DurationPreset.h8 => l10n.statusDuration8h,
    _DurationPreset.custom =>
      _customUntil == null ? l10n.statusCustomTime : l10n.statusUntilShort(formatStatusTime(context, _customUntil!)),
  };

  @override
  Widget build(BuildContext context) {
    final l10n = context.l10n;
    final c = context.neo;
    final asyncStatus = ref.watch(myStatusProvider);
    final buttonHeight = widget.bottom ? 48.0 : 44.0;

    if (asyncStatus.isLoading && !asyncStatus.hasValue) {
      return NeoSheet(
        title: l10n.statusTitle,
        bottom: widget.bottom,
        body: Padding(
          padding: const EdgeInsets.symmetric(vertical: NeoSpace.s6),
          child: Center(
            child: Semantics(
              label: l10n.commonLoading,
              child: CircularProgressIndicator(color: c.ink, strokeWidth: 2),
            ),
          ),
        ),
      );
    }

    if (asyncStatus.hasError && !asyncStatus.hasValue) {
      final err = asyncStatus.error;
      final text = err is ApiException ? _messageForError(err, l10n) : l10n.errorNetwork;
      return NeoSheet(
        title: l10n.statusTitle,
        bottom: widget.bottom,
        body: Padding(
          padding: const EdgeInsets.only(top: NeoSpace.s2),
          child: NoticeBox(icon: NeoIcons.problem, text: text),
        ),
        actions: [
          NeoButton(
            label: l10n.commonRetry,
            kind: NeoButtonKind.primary,
            height: buttonHeight,
            onPressed: () => ref.read(myStatusProvider.notifier).refresh(),
          ),
        ],
      );
    }

    final snapshot = asyncStatus.value!;
    if (!snapshot.hasExtension) {
      return NeoSheet(
        title: l10n.statusTitle,
        bottom: widget.bottom,
        body: Padding(
          padding: const EdgeInsets.only(top: NeoSpace.s2),
          child: NoticeBox(icon: NeoIcons.about, text: l10n.forwardingNoExtension),
        ),
        actions: [
          NeoButton(
            label: l10n.commonDone,
            kind: NeoButtonKind.primary,
            height: buttonHeight,
            onPressed: () => Navigator.of(context).maybePop(),
          ),
        ],
      );
    }

    _seedFrom(snapshot);
    final timed = _duration != _DurationPreset.forever && (_duration != _DurationPreset.custom || _customUntil != null);

    return NeoSheet(
      title: l10n.statusTitle,
      bottom: widget.bottom,
      body: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          if (_formError != null) ...[
            NoticeBox(icon: NeoIcons.problem, text: _formError!),
            const SizedBox(height: NeoSpace.s3),
          ],
          Semantics(
            container: true,
            label: l10n.statusTitle,
            child: Column(
              children: [
                const Hairline(),
                for (final choice in snapshot.choices)
                  OptionRow(
                    leading: PresenceMark(kind: choice.kind),
                    title: statusLabel(l10n, choice.id, names: snapshot.names),
                    subtitle: statusDetail(l10n, choice),
                    selected: choice.id == _selected,
                    onPressed: _saving
                        ? null
                        : () => setState(() {
                            _selected = choice.id;
                            _formError = null;
                          }),
                  ),
              ],
            ),
          ),
          const SizedBox(height: NeoSpace.s4),
          NeoTextField(
            fieldKey: const Key('status-message-field'),
            label: l10n.forwardingMessage,
            hint: l10n.forwardingMessageHint,
            controller: _messageController,
            enabled: !_saving,
            errorText: _messageError,
            textInputAction: TextInputAction.done,
            onChanged: (_) {
              if (_messageError != null || _formError != null) {
                setState(() {
                  _messageError = null;
                  _formError = null;
                });
              }
            },
          ),
          GroupLabel(l10n.forwardingDuration),
          FilterChips<_DurationPreset>(
            values: _DurationPreset.values,
            selected: _duration,
            labelOf: (p) => _presetLabel(context, l10n, p),
            onChanged: (preset) {
              if (_saving) return;
              if (preset == _DurationPreset.custom) {
                _pickCustomTime();
                return;
              }
              setState(() {
                _duration = preset;
                _untilError = null;
                _formError = null;
              });
            },
          ),
          if (_untilError != null)
            Padding(
              padding: const EdgeInsets.only(top: NeoSpace.s1),
              child: Semantics(
                liveRegion: true,
                child: Text(_untilError!, style: NeoText.body.copyWith(color: c.red)),
              ),
            ),
          if (timed) ...[
            GroupLabel(l10n.statusRevertTo),
            FilterChips<String>(
              values: [for (final choice in snapshot.choices) choice.id],
              selected: _revertTo,
              labelOf: (id) => statusLabel(l10n, id, names: snapshot.names),
              onChanged: (id) {
                if (_saving) return;
                setState(() => _revertTo = id);
              },
            ),
          ],
          const SizedBox(height: NeoSpace.s2),
        ],
      ),
      actions: [
        if (!snapshot.isDefault)
          NeoButton(label: l10n.statusClear, height: buttonHeight, onPressed: _saving ? null : _clear),
        NeoButton(
          label: l10n.statusSave,
          kind: NeoButtonKind.primary,
          height: buttonHeight,
          onPressed: _saving ? null : _save,
        ),
      ],
    );
  }
}
