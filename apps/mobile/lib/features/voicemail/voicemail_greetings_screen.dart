import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';

import '../../core/api/api_caller.dart';
import '../../core/platform/desktop_platform.dart';
import '../../design/design.dart';
import '../../l10n/l10n.dart';
import 'voicemail_models.dart';
import 'voicemail_player.dart';
import 'voicemail_player_bar.dart';
import 'voicemail_providers.dart';
import 'voicemail_recorder.dart';
import 'wav_encoder.dart';

/// Greetings screen for a voicemail box: shows which greeting is active,
/// switches the temporary greeting on and off, plays recorded greetings,
/// records a new greeting on the phone (microphone permission, live level
/// meter, listen before saving), uploads WAV, and deletes greetings.
class VoicemailGreetingsScreen extends ConsumerStatefulWidget {
  const VoicemailGreetingsScreen({required this.boxId, super.key});

  final String boxId;

  @override
  ConsumerState<VoicemailGreetingsScreen> createState() => _VoicemailGreetingsScreenState();
}

class _VoicemailGreetingsScreenState extends ConsumerState<VoicemailGreetingsScreen> {
  String? _notice;
  bool _savingTemp = false;
  late final VoicemailAudioPlayer _player;

  @override
  void initState() {
    super.initState();
    _player = ref.read(voicemailPlayerProvider);
  }

  @override
  void dispose() {
    final key = _player.current.sourceKey;
    if (key != null && key.startsWith('greeting:${widget.boxId}:')) {
      unawaited(_player.stop());
    }
    super.dispose();
  }

  String _greetingTitle(AppLocalizations l10n, VoicemailGreetingKind kind) => switch (kind) {
    VoicemailGreetingKind.unavailable => l10n.voicemailGreetingUnavailable,
    VoicemailGreetingKind.busy => l10n.voicemailGreetingBusy,
    VoicemailGreetingKind.temporary => l10n.voicemailGreetingTemporary,
    VoicemailGreetingKind.name => l10n.voicemailGreetingName,
  };

  String _greetingHint(AppLocalizations l10n, VoicemailGreetingKind kind) => switch (kind) {
    VoicemailGreetingKind.unavailable => l10n.voicemailGreetingUnavailableHint,
    VoicemailGreetingKind.busy => l10n.voicemailGreetingBusyHint,
    VoicemailGreetingKind.temporary => l10n.voicemailGreetingTemporaryHint,
    VoicemailGreetingKind.name => l10n.voicemailGreetingNameHint,
  };

  String _activeSummary(AppLocalizations l10n, VoicemailBox box, DateTime now) {
    if (box.isTemporaryActive(now)) {
      return l10n.voicemailGreetingTemporary;
    }
    final active = <String>[
      if (box.hasGreeting(VoicemailGreetingKind.unavailable)) l10n.voicemailGreetingUnavailable,
      if (box.hasGreeting(VoicemailGreetingKind.busy)) l10n.voicemailGreetingBusy,
    ];
    if (active.isEmpty) return l10n.voicemailGreetingDefault;
    return active.join(', ');
  }

  bool _isKindActive(VoicemailBox box, VoicemailGreetingKind kind, DateTime now) {
    if (box.isTemporaryActive(now)) {
      return kind == VoicemailGreetingKind.temporary;
    }
    if (kind == VoicemailGreetingKind.unavailable) return box.hasGreeting(VoicemailGreetingKind.unavailable);
    if (kind == VoicemailGreetingKind.busy) return box.hasGreeting(VoicemailGreetingKind.busy);
    return false;
  }

  Future<void> _toggleTemporary(VoicemailBox box) async {
    if (_savingTemp) return;
    setState(() {
      _savingTemp = true;
      _notice = null;
    });
    try {
      await ref
          .read(voicemailControllerProvider.notifier)
          .setTemporaryGreeting(box.id, enabled: !box.temporaryGreeting);
    } on ApiException catch (e) {
      if (mounted) {
        setState(() => _notice = e.message.isNotEmpty ? e.message : context.l10n.voicemailActionFailed);
      }
    } on Object {
      if (mounted) {
        setState(() => _notice = context.l10n.voicemailActionFailed);
      }
    } finally {
      if (mounted) setState(() => _savingTemp = false);
    }
  }

  Future<void> _openRecorder(VoicemailGreetingKind kind) async {
    final l10n = context.l10n;
    final greetingName = _greetingTitle(l10n, kind);
    final saved = await showNeoSheet<bool>(
      context: context,
      builder: (sheetContext, bottom) => _GreetingRecorderSheet(
        boxId: widget.boxId,
        kind: kind,
        greetingName: greetingName,
        greetingHint: _greetingHint(sheetContext.l10n, kind),
        bottom: bottom,
      ),
    );
    if (saved == true && mounted) {
      setState(() => _notice = l10n.voicemailGreetingUploaded(greetingName));
    }
  }

  Future<void> _confirmDelete(VoicemailGreetingKind kind) async {
    final l10n = context.l10n;
    final greetingName = _greetingTitle(l10n, kind);
    final confirmed = await showNeoSheet<bool>(
      context: context,
      builder: (sheetContext, bottom) => NeoSheet(
        title: sheetContext.l10n.voicemailGreetingDeleteTitle,
        bottom: bottom,
        actions: [
          NeoButton(label: sheetContext.l10n.cancel, onPressed: () => Navigator.of(sheetContext).pop(false)),
          NeoButton(
            key: Key('voicemail_confirm_delete_greeting_${kind.wire}'),
            label: sheetContext.l10n.voicemailGreetingDelete,
            kind: NeoButtonKind.primary,
            onPressed: () => Navigator.of(sheetContext).pop(true),
          ),
        ],
        body: Text(
          sheetContext.l10n.voicemailGreetingDeleteConfirm(greetingName),
          style: NeoText.body.copyWith(color: sheetContext.neo.ink),
        ),
      ),
    );
    if (confirmed != true || !mounted) return;
    try {
      await ref.read(voicemailGreetingsProvider(widget.boxId).notifier).delete(kind);
      if (mounted) setState(() => _notice = l10n.voicemailGreetingDeleted(greetingName));
    } on ApiException catch (e) {
      if (mounted) setState(() => _notice = e.message.isNotEmpty ? e.message : l10n.voicemailActionFailed);
    } on Object {
      if (mounted) setState(() => _notice = l10n.voicemailActionFailed);
    }
  }

  @override
  Widget build(BuildContext context) {
    final c = context.neo;
    final l10n = context.l10n;
    final now = ref.watch(voicemailClockProvider)();
    final vmAsync = ref.watch(voicemailControllerProvider);
    final vmState = vmAsync.isLoading || vmAsync.hasError ? null : vmAsync.value;
    final box = vmState?.boxes.where((b) => b.id == widget.boxId).firstOrNull;
    final canEdit = box != null && (vmState?.access.canChangeBox(box) ?? false);
    final greetingsAsync = ref.watch(voicemailGreetingsProvider(widget.boxId));
    final playback = ref.watch(voicemailPlaybackProvider).value ?? ref.watch(voicemailPlayerProvider).current;

    return Material(
      color: c.bg,
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Padding(
            padding: const EdgeInsetsDirectional.symmetric(horizontal: NeoSpace.s5),
            child: PageBar(backLabel: l10n.commonBack),
          ),
          if (_notice != null)
            Padding(
              padding: const EdgeInsetsDirectional.fromSTEB(NeoSpace.s5, 0, NeoSpace.s5, NeoSpace.s2),
              child: NoticeBox(text: _notice!),
            ),
          Expanded(
            child: vmAsync.isLoading
                ? Center(
                    child: SizedBox(
                      width: 24,
                      height: 24,
                      child: CircularProgressIndicator(strokeWidth: 2, color: c.ink2),
                    ),
                  )
                : vmAsync.hasError
                ? Center(
                    child: EmptyState(
                      icon: vmAsync.error is ApiException && (vmAsync.error! as ApiException).status == 403
                          ? NeoIcons.lock
                          : NeoIcons.problem,
                      title: l10n.voicemailTabGreetings,
                      text: vmAsync.error is ApiException && (vmAsync.error! as ApiException).status == 403
                          ? l10n.voicemailAccessDenied
                          : l10n.voicemailLoadFailed,
                      action: NeoButton(
                        label: l10n.retry,
                        onPressed: () => ref.invalidate(voicemailControllerProvider),
                      ),
                    ),
                  )
                : box == null
                ? Center(
                    child: EmptyState(
                      icon: NeoIcons.voicemail,
                      title: l10n.voicemailTabGreetings,
                      text: l10n.voicemailNoBox,
                    ),
                  )
                : RefreshIndicator(
                    color: c.ink,
                    backgroundColor: c.raised,
                    onRefresh: () => ref.read(voicemailGreetingsProvider(widget.boxId).notifier).refresh(),
                    child: ListView(
                      physics: const AlwaysScrollableScrollPhysics(),
                      padding: const EdgeInsetsDirectional.fromSTEB(NeoSpace.s5, NeoSpace.s2, NeoSpace.s5, NeoSpace.s6),
                      children: [
                        PageTitle(l10n.voicemailTabGreetings, subtitle: Text(box.displayLabel)),
                        const SizedBox(height: NeoSpace.s4),
                        if (!canEdit) ...[
                          NoticeBox(icon: NeoIcons.lock, text: l10n.readOnlyPage),
                          const SizedBox(height: NeoSpace.s3),
                        ],
                        GroupLabel(l10n.voicemailActiveGreeting),
                        // Which greeting callers hear now, as plain text.
                        KeyedSubtree(
                          key: const Key('voicemail_active_greeting_summary'),
                          child: Text(_activeSummary(l10n, box, now), style: NeoText.rowTitle.copyWith(color: c.ink)),
                        ),
                        const SizedBox(height: NeoSpace.s3),
                        LineRow(
                          key: const Key('voicemail_temporary_toggle'),
                          icon: NeoIcons.voicemail,
                          label: l10n.voicemailSetTemporary,
                          switchValue: box.temporaryGreeting,
                          onPressed: canEdit && !_savingTemp && box.hasGreeting(VoicemailGreetingKind.temporary)
                              ? () => unawaited(_toggleTemporary(box))
                              : null,
                        ),
                        Padding(
                          padding: const EdgeInsets.only(top: NeoSpace.s1, bottom: NeoSpace.s3),
                          child: Text(
                            box.hasGreeting(VoicemailGreetingKind.temporary)
                                ? l10n.voicemailSetTemporaryHelp
                                : l10n.voicemailSetTemporaryMissing,
                            style: NeoText.caption.copyWith(color: c.ink2),
                          ),
                        ),
                        if (greetingsAsync.isLoading)
                          Padding(
                            padding: const EdgeInsets.symmetric(vertical: NeoSpace.s6),
                            child: Center(
                              child: SizedBox(
                                width: 24,
                                height: 24,
                                child: CircularProgressIndicator(strokeWidth: 2, color: c.ink2),
                              ),
                            ),
                          )
                        else if (greetingsAsync.hasError)
                          EmptyState(
                            icon:
                                greetingsAsync.error is ApiException &&
                                    (greetingsAsync.error! as ApiException).status == 403
                                ? NeoIcons.lock
                                : NeoIcons.problem,
                            title: l10n.voicemailTabGreetings,
                            text:
                                greetingsAsync.error is ApiException &&
                                    (greetingsAsync.error! as ApiException).status == 403
                                ? l10n.voicemailAccessDenied
                                : l10n.voicemailGreetingsFailed,
                            action: NeoButton(
                              label: l10n.retry,
                              onPressed: () =>
                                  unawaited(ref.read(voicemailGreetingsProvider(widget.boxId).notifier).refresh()),
                            ),
                          )
                        else ...[
                          for (final kind in VoicemailGreetingKind.values)
                            _GreetingSlotCard(
                              kind: kind,
                              title: _greetingTitle(l10n, kind),
                              hint: _greetingHint(l10n, kind),
                              item: (greetingsAsync.value ?? const []).where((g) => g.kind == kind).firstOrNull,
                              active: _isKindActive(box, kind, now),
                              canEdit: canEdit,
                              sourceKey: greetingSourceKey(widget.boxId, kind),
                              isSelectedInPlayer: playback.sourceKey == greetingSourceKey(widget.boxId, kind),
                              onTogglePlay: (duration) async {
                                try {
                                  await ref
                                      .read(voicemailGreetingsProvider(widget.boxId).notifier)
                                      .togglePlay(kind, fallbackDuration: duration);
                                } on ApiException catch (e) {
                                  if (mounted) {
                                    setState(
                                      () => _notice = e.message.isNotEmpty ? e.message : l10n.voicemailAudioFailed,
                                    );
                                  }
                                } on Object {
                                  if (mounted) setState(() => _notice = l10n.voicemailAudioFailed);
                                }
                              },
                              onRecord: () => unawaited(_openRecorder(kind)),
                              onDelete: () => unawaited(_confirmDelete(kind)),
                            ),
                        ],
                      ],
                    ),
                  ),
          ),
        ],
      ),
    );
  }
}

class _GreetingSlotCard extends StatelessWidget {
  const _GreetingSlotCard({
    required this.kind,
    required this.title,
    required this.hint,
    required this.item,
    required this.active,
    required this.canEdit,
    required this.sourceKey,
    required this.isSelectedInPlayer,
    required this.onTogglePlay,
    required this.onRecord,
    required this.onDelete,
  });

  final VoicemailGreetingKind kind;
  final String title;
  final String hint;
  final VoicemailGreetingItem? item;
  final bool active;
  final bool canEdit;
  final String sourceKey;
  final bool isSelectedInPlayer;
  final Future<void> Function(Duration duration) onTogglePlay;
  final VoidCallback onRecord;
  final VoidCallback onDelete;

  @override
  Widget build(BuildContext context) {
    final c = context.neo;
    final l10n = context.l10n;
    final recorded = item != null;
    final source = switch (item?.source) {
      'phone' => l10n.voicemailGreetingByPhone,
      'microphone' => l10n.voicemailGreetingRecordedState,
      _ => l10n.voicemailGreetingUploadedState,
    };
    final stateLine = recorded ? '$source, ${formatVoicemailDuration(item!.duration)}' : l10n.voicemailGreetingDefault;

    return Container(
      key: Key('voicemail_greeting_slot_${kind.wire}'),
      padding: const EdgeInsets.symmetric(vertical: NeoSpace.s4),
      decoration: BoxDecoration(
        border: Border(bottom: BorderSide(color: c.line)),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Row(
            children: [
              Expanded(
                child: Text(
                  title,
                  style: NeoText.rowTitle.copyWith(color: c.ink, fontWeight: FontWeight.w600),
                ),
              ),
              if (active)
                // A check and the word, no badge.
                Row(
                  key: Key('voicemail_greeting_active_${kind.wire}'),
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    Icon(NeoIcons.check, size: 18, color: c.ink),
                    const SizedBox(width: NeoSpace.s1),
                    Text(l10n.statusActive, style: NeoText.body.copyWith(color: c.ink)),
                  ],
                ),
            ],
          ),
          const SizedBox(height: NeoSpace.s1),
          Text(hint, style: NeoText.body.copyWith(color: c.ink2)),
          const SizedBox(height: NeoSpace.s1),
          Text(stateLine, style: NeoText.caption.copyWith(color: c.ink2)),
          if (recorded && isSelectedInPlayer) ...[
            const SizedBox(height: NeoSpace.s3),
            VoicemailPlayerBar(
              sourceKey: sourceKey,
              fallbackDuration: item!.duration,
              onTogglePlay: () => onTogglePlay(item!.duration),
            ),
          ],
          const SizedBox(height: NeoSpace.s3),
          Wrap(
            spacing: NeoSpace.s2,
            runSpacing: NeoSpace.s2,
            children: [
              if (recorded)
                NeoButton(
                  key: Key('voicemail_greeting_listen_${kind.wire}'),
                  label: l10n.voicemailListen,
                  icon: NeoIcons.resume,
                  onPressed: () => unawaited(onTogglePlay(item!.duration)),
                ),
              if (canEdit)
                NeoButton(
                  key: Key('voicemail_greeting_record_${kind.wire}'),
                  label: l10n.record,
                  icon: NeoIcons.mic,
                  onPressed: onRecord,
                ),
              if (canEdit && recorded)
                NeoButton(
                  key: Key('voicemail_greeting_delete_${kind.wire}'),
                  label: l10n.deleteLabel,
                  icon: NeoIcons.remove,
                  onPressed: onDelete,
                ),
            ],
          ),
        ],
      ),
    );
  }
}

enum _RecorderPhase { checking, denied, ready, recording, preview, uploading }

class _GreetingRecorderSheet extends ConsumerStatefulWidget {
  const _GreetingRecorderSheet({
    required this.boxId,
    required this.kind,
    required this.greetingName,
    required this.greetingHint,
    required this.bottom,
  });

  final String boxId;
  final VoicemailGreetingKind kind;
  final String greetingName;
  final String greetingHint;
  final bool bottom;

  @override
  ConsumerState<_GreetingRecorderSheet> createState() => _GreetingRecorderSheetState();
}

class _GreetingRecorderSheetState extends ConsumerState<_GreetingRecorderSheet> {
  static const _previewKey = 'voicemail_greeting_preview';
  static const _barCount = 20;

  _RecorderPhase _phase = _RecorderPhase.checking;
  bool _starting = false;
  final List<double> _levels = List<double>.filled(_barCount, 0.08);
  StreamSubscription<double>? _levelSub;
  Timer? _elapsedTimer;
  Duration _elapsed = Duration.zero;
  Uint8List? _recordedWav;
  String? _error;
  late final VoicemailGreetingRecorder _recorder;
  late final VoicemailAudioPlayer _player;

  @override
  void initState() {
    super.initState();
    _recorder = ref.read(voicemailRecorderProvider);
    _player = ref.read(voicemailPlayerProvider);
    unawaited(_requestPermission());
  }

  Future<void> _requestPermission() async {
    setState(() {
      _phase = _RecorderPhase.checking;
      _error = null;
    });
    final perm = await _recorder.requestPermission();
    if (!mounted) return;
    setState(() {
      _phase = perm == GreetingMicPermission.granted ? _RecorderPhase.ready : _RecorderPhase.denied;
    });
  }

  Future<void> _startRecording() async {
    if (_starting) return;
    _starting = true;
    try {
      await _record();
    } finally {
      _starting = false;
    }
  }

  Future<void> _record() async {
    setState(() {
      _error = null;
      _elapsed = Duration.zero;
      for (var i = 0; i < _levels.length; i++) {
        _levels[i] = 0.08;
      }
    });
    await _player.stop();
    if (!mounted) return;
    try {
      await _recorder.start();
      if (!mounted) return;
      unawaited(_levelSub?.cancel());
      _levelSub = _recorder.levelStream.listen((level) {
        if (!mounted) return;
        setState(() {
          for (var i = 0; i < _levels.length - 1; i++) {
            _levels[i] = _levels[i + 1];
          }
          _levels[_levels.length - 1] = level.clamp(0.08, 1.0);
        });
      });
      _elapsedTimer?.cancel();
      _elapsedTimer = Timer.periodic(const Duration(seconds: 1), (_) {
        if (!mounted) return;
        final next = _elapsed + const Duration(seconds: 1);
        setState(() => _elapsed = next);
        if (next >= maxGreetingRecordingDuration) {
          unawaited(_stopRecording());
        }
      });
      setState(() => _phase = _RecorderPhase.recording);
    } on Object {
      if (!mounted) return;
      setState(() {
        _phase = _RecorderPhase.denied;
      });
    }
  }

  Future<void> _stopRecording() async {
    _elapsedTimer?.cancel();
    _elapsedTimer = null;
    unawaited(_levelSub?.cancel());
    _levelSub = null;
    final wav = await _recorder.stop();
    if (!mounted) {
      if (wav.isNotEmpty) wav.fillRange(0, wav.length, 0);
      return;
    }
    _wipeLocalBytes();
    if (wav.length <= 44) {
      setState(() {
        _phase = _RecorderPhase.ready;
        _error = context.l10n.voicemailActionFailed;
      });
      return;
    }
    _recordedWav = wav;
    setState(() => _phase = _RecorderPhase.preview);
  }

  Future<void> _togglePreviewPlay() async {
    final wav = _recordedWav;
    if (wav == null) return;
    if (_player.current.sourceKey == _previewKey) {
      if (_player.current.isPlaying) {
        await _player.pause();
      } else {
        await _player.play();
      }
      return;
    }
    await _player.loadBytes(_previewKey, wav, fallbackDuration: wavDuration(wav));
    await _player.play();
  }

  Future<void> _recordAgain() async {
    await _player.stop();
    _wipeLocalBytes();
    await _startRecording();
  }

  Future<void> _upload() async {
    final wav = _recordedWav;
    if (wav == null) return;
    await _player.stop();
    setState(() {
      _phase = _RecorderPhase.uploading;
      _error = null;
    });
    try {
      await ref.read(voicemailGreetingsProvider(widget.boxId).notifier).upload(widget.kind, wav);
      _wipeLocalBytes();
      if (mounted) Navigator.of(context).pop(true);
    } on ApiException catch (e) {
      if (!mounted) return;
      setState(() {
        _phase = _RecorderPhase.preview;
        _error = e.message.isNotEmpty ? e.message : context.l10n.voicemailActionFailed;
      });
    } on Object {
      if (!mounted) return;
      setState(() {
        _phase = _RecorderPhase.preview;
        _error = context.l10n.voicemailActionFailed;
      });
    }
  }

  void _wipeLocalBytes() {
    final bytes = _recordedWav;
    if (bytes != null && bytes.isNotEmpty) {
      bytes.fillRange(0, bytes.length, 0);
    }
    _recordedWav = null;
  }

  @override
  void dispose() {
    _elapsedTimer?.cancel();
    unawaited(_levelSub?.cancel());
    if (_starting || _phase == _RecorderPhase.recording) {
      unawaited(_recorder.cancel());
    }
    if (_player.current.sourceKey == _previewKey) {
      unawaited(_player.stop());
    }
    _wipeLocalBytes();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final l10n = context.l10n;
    final c = context.neo;
    final reduceMotion = context.reduceMotion;

    final List<Widget> actions = switch (_phase) {
      _RecorderPhase.checking => [NeoButton(label: l10n.cancel, onPressed: () => Navigator.of(context).pop(false))],
      _RecorderPhase.denied => [
        NeoButton(label: l10n.close, onPressed: () => Navigator.of(context).pop(false)),
        NeoButton(
          key: const Key('voicemail_mic_retry'),
          label: l10n.retry,
          kind: NeoButtonKind.primary,
          onPressed: () => unawaited(_requestPermission()),
        ),
      ],
      _RecorderPhase.ready => [
        NeoButton(label: l10n.cancel, onPressed: () => Navigator.of(context).pop(false)),
        NeoButton(
          key: const Key('voicemail_record_start'),
          label: l10n.record,
          icon: NeoIcons.mic,
          kind: NeoButtonKind.primary,
          onPressed: () => unawaited(_startRecording()),
        ),
      ],
      _RecorderPhase.recording => [
        NeoButton(
          key: const Key('voicemail_record_stop'),
          label: l10n.stop,
          kind: NeoButtonKind.primary,
          onPressed: () => unawaited(_stopRecording()),
        ),
      ],
      _RecorderPhase.preview => [
        NeoButton(
          key: const Key('voicemail_record_again'),
          label: l10n.voicemailRecordAgain,
          icon: NeoIcons.redial,
          onPressed: () => unawaited(_recordAgain()),
        ),
        NeoButton(
          key: const Key('voicemail_record_save'),
          label: l10n.save,
          kind: NeoButtonKind.primary,
          onPressed: () => unawaited(_upload()),
        ),
      ],
      _RecorderPhase.uploading => [NeoButton(label: l10n.save, kind: NeoButtonKind.primary)],
    };

    final Widget body = switch (_phase) {
      _RecorderPhase.checking => Padding(
        padding: const EdgeInsets.symmetric(vertical: NeoSpace.s5),
        child: Center(
          child: SizedBox(width: 24, height: 24, child: CircularProgressIndicator(strokeWidth: 2, color: c.ink2)),
        ),
      ),
      _RecorderPhase.denied => Column(
        key: const Key('voicemail_mic_denied'),
        mainAxisSize: MainAxisSize.min,
        children: [
          const SizedBox(height: NeoSpace.s2),
          const StateMark(icon: NeoIcons.micOff),
          const SizedBox(height: NeoSpace.s4),
          Text(
            l10n.callMicTitle,
            textAlign: TextAlign.center,
            style: NeoText.rowTitle.copyWith(color: c.ink),
          ),
          const SizedBox(height: NeoSpace.s2),
          Text(
            isDesktopPlatform ? l10n.desktopVoicemailMicDenied : l10n.voicemailMicDeniedText,
            textAlign: TextAlign.center,
            style: NeoText.body.copyWith(color: c.ink2),
          ),
        ],
      ),
      _RecorderPhase.ready => Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        mainAxisSize: MainAxisSize.min,
        children: [
          Text(widget.greetingHint, style: NeoText.body.copyWith(color: c.ink2)),
          if (_error != null) ...[const SizedBox(height: NeoSpace.s3), NoticeBox(text: _error!)],
        ],
      ),
      _RecorderPhase.recording => Column(
        key: const Key('voicemail_recording_active'),
        crossAxisAlignment: CrossAxisAlignment.center,
        mainAxisSize: MainAxisSize.min,
        children: [
          Row(
            mainAxisAlignment: MainAxisAlignment.center,
            children: [
              // Red recording dot (one of Quiet's three permitted uses of red).
              Container(
                width: 10,
                height: 10,
                decoration: BoxDecoration(shape: BoxShape.circle, color: c.red),
              ),
              const SizedBox(width: NeoSpace.s2),
              Text(l10n.voicemailRecording, style: NeoText.bodyStrong.copyWith(color: c.ink)),
            ],
          ),
          const SizedBox(height: NeoSpace.s2),
          Text(formatVoicemailDuration(_elapsed), style: NeoText.timer.copyWith(color: c.ink)),
          const SizedBox(height: NeoSpace.s4),
          ExcludeSemantics(
            child: SizedBox(
              key: const Key('voicemail_level_meter'),
              height: 44,
              child: Row(
                mainAxisAlignment: MainAxisAlignment.center,
                crossAxisAlignment: CrossAxisAlignment.center,
                children: [
                  for (final level in _levels)
                    Padding(
                      padding: const EdgeInsets.symmetric(horizontal: 2),
                      child: AnimatedContainer(
                        duration: reduceMotion ? Duration.zero : const Duration(milliseconds: 90),
                        width: 4,
                        height: 6 + (level * 36),
                        decoration: BoxDecoration(
                          color: level > 0.14 ? c.ink : c.lineStrong,
                          borderRadius: BorderRadius.circular(2),
                        ),
                      ),
                    ),
                ],
              ),
            ),
          ),
        ],
      ),
      _RecorderPhase.preview || _RecorderPhase.uploading => Column(
        key: const Key('voicemail_recording_preview'),
        crossAxisAlignment: CrossAxisAlignment.stretch,
        mainAxisSize: MainAxisSize.min,
        children: [
          if (_error != null) ...[NoticeBox(text: _error!), const SizedBox(height: NeoSpace.s3)],
          VoicemailPlayerBar(
            sourceKey: _previewKey,
            fallbackDuration: _recordedWav == null ? _elapsed : wavDuration(_recordedWav!),
            onTogglePlay: _togglePreviewPlay,
            showSpeedAndRoute: false,
          ),
        ],
      ),
    };

    return NeoSheet(
      title: l10n.voicemailRecordGreeting(widget.greetingName),
      bottom: widget.bottom,
      actions: actions,
      body: body,
    );
  }
}
