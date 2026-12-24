import 'dart:async';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';

import '../../../app/providers.dart';
import '../../../core/api/api_caller.dart';
import '../../../core/platform/desktop_platform.dart';
import '../../../core/platform/recording_audio.dart';
import '../../../design/design.dart';
import '../../../l10n/l10n.dart';
import '../../calls/call_providers.dart';
import '../../dialpad/number_format.dart';
import '../../recordings/recordings_repository.dart' show MissingSide;
import '../recent_models.dart';
import '../recent_providers.dart';

/// Quiet-styled audio player for one call recording: play/pause, scrub bar,
/// tabular elapsed and total times, and earpiece/speaker output switch.
class RecordingPlayerCard extends ConsumerStatefulWidget {
  const RecordingPlayerCard({required this.recording, super.key});

  final CallRecordingItem recording;

  @override
  ConsumerState<RecordingPlayerCard> createState() => _RecordingPlayerCardState();
}

class _RecordingPlayerCardState extends ConsumerState<RecordingPlayerCard> {
  late final RecordingAudioPlayer _player;
  StreamSubscription<RecordingPlaybackState>? _sub;
  RecordingPlaybackState _playback = const RecordingPlaybackState();
  bool _loading = false;
  bool _failed = false;
  bool _forbidden = false;
  String? _forbiddenMessage;
  double? _scrubMs;

  @override
  void initState() {
    super.initState();
    _player = ref.read(recordingAudioPlayerProvider);
    _playback = _player.state;
    _sub = _player.states.listen((s) {
      if (!mounted) return;
      setState(() {
        _playback = s;
        if (s.recordingId == widget.recording.id && s.error != null) _failed = true;
      });
    });
  }

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    if (!TickerMode.valuesOf(context).enabled && _player.state.recordingId == widget.recording.id) {
      unawaited(_player.stop());
    }
  }

  @override
  void didUpdateWidget(covariant RecordingPlayerCard oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.recording.id != widget.recording.id) {
      if (_player.state.recordingId == oldWidget.recording.id) {
        unawaited(_player.stop());
      }
      _loading = false;
      _failed = false;
      _forbidden = false;
      _forbiddenMessage = null;
      _scrubMs = null;
    }
  }

  @override
  void dispose() {
    unawaited(_sub?.cancel());
    if (_player.state.recordingId == widget.recording.id) {
      unawaited(_player.stop());
    }
    super.dispose();
  }

  bool get _isActive => _playback.recordingId == widget.recording.id;

  Future<bool> _ensureLoaded() async {
    if (_forbidden) return false;
    if (_isActive && !_failed) return true;
    setState(() {
      _loading = true;
      _failed = false;
    });
    try {
      final repo = ref.read(recentRepositoryProvider);
      final data = await repo.fetchRecordingAudio(widget.recording.id);
      // Closed meanwhile, or signed out: nobody could stop it any more.
      if (!mounted) return false;
      await _player.load(widget.recording.id, data.bytes, knownDuration: widget.recording.duration);
      if (mounted) setState(() => _loading = false);
      return true;
    } on ApiException catch (e) {
      if (mounted) {
        setState(() {
          _loading = false;
          if (e.status == 403) {
            _forbidden = true;
            _forbiddenMessage = e.message.trim().isNotEmpty ? e.message.trim() : null;
          } else {
            _failed = true;
          }
        });
      }
      return false;
    } on Object {
      if (mounted) {
        setState(() {
          _loading = false;
          _failed = true;
        });
      }
      return false;
    }
  }

  Future<void> _togglePlay() async {
    if (_loading) return;
    final player = ref.read(recordingAudioPlayerProvider);
    if (_isActive && _playback.isPlaying) {
      await player.pause();
      return;
    }
    bool inCall() => ref.read(currentCallProvider).value != null;
    final before = inCall();
    final ok = await _ensureLoaded();
    // A call that came while the audio was on its way goes first.
    if (!ok || !mounted || (!before && inCall())) return;
    final totalMs = _effectiveDuration.inMilliseconds;
    if (totalMs > 0 && _playback.position.inMilliseconds >= totalMs) {
      await player.seek(Duration.zero);
    }
    await player.play();
    if (mounted && !before && inCall()) await player.pause();
  }

  Future<void> _toggleOutputRoute() async {
    final player = ref.read(recordingAudioPlayerProvider);
    final next = _playback.route == AudioOutputRoute.speaker ? AudioOutputRoute.earpiece : AudioOutputRoute.speaker;
    await player.setRoute(next);
  }

  Duration get _effectiveDuration {
    if (_isActive && _playback.duration > Duration.zero) return _playback.duration;
    return widget.recording.duration;
  }

  Duration get _effectivePosition {
    if (!_isActive) return Duration.zero;
    if (_scrubMs != null) return Duration(milliseconds: _scrubMs!.round());
    return _playback.position;
  }

  String _missing(MissingSide m) {
    final l10n = context.l10n;
    final s = m.side;
    final party = s.name.isNotEmpty
        ? s.name
        : s.number.isNotEmpty
        ? formatNumber(s.number)
        : l10n.recentHiddenNumber;
    final from = _formatClock(m.from);
    final to = m.to;
    if (to == null) {
      return m.from == Duration.zero ? l10n.recordingsMissingAll(party) : l10n.recordingsMissingFrom(from, party);
    }
    return m.from == Duration.zero
        ? l10n.recordingsMissingUntil(party, _formatClock(to))
        : l10n.recordingsMissingRange(from, party, _formatClock(to));
  }

  @override
  Widget build(BuildContext context) {
    final c = context.neo;
    final l10n = context.l10n;
    // A call pauses it, as it pauses voicemail.
    ref.listen(currentCallProvider.select((c) => c.value != null), (_, inCall) {
      if (inCall && _isActive && _playback.isPlaying) unawaited(_player.pause());
    });
    if (_forbidden) {
      return NoticeBox(icon: NeoIcons.lock, text: _forbiddenMessage ?? l10n.recentRecordingForbidden);
    }
    final playing = _isActive && _playback.isPlaying;
    final total = _effectiveDuration;
    final position = _effectivePosition;
    final maxMs = total.inMilliseconds > 0 ? total.inMilliseconds.toDouble() : 1.0;
    final sliderValue = position.inMilliseconds.toDouble().clamp(0.0, maxMs);
    final speakerOn = _playback.route == AudioOutputRoute.speaker;

    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        for (final m in widget.recording.missing) Text(_missing(m), style: NeoText.caption.copyWith(color: c.ink2)),
        Row(
          children: [
            NeoIconButton(
              icon: playing ? NeoIcons.hold : NeoIcons.resume,
              label: playing ? l10n.recentPause : l10n.recentPlay,
              disc: true,
              on: playing,
              onPressed: _loading ? null : _togglePlay,
            ),
            const SizedBox(width: NeoSpace.s3),
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: [
                  Semantics(
                    label: l10n.recentPosition,
                    child: SliderTheme(
                      data: SliderTheme.of(context).copyWith(
                        activeTrackColor: c.ink,
                        inactiveTrackColor: c.lineStrong,
                        thumbColor: c.ink,
                        overlayColor: c.pressed,
                        trackHeight: 3,
                        thumbShape: const RoundSliderThumbShape(enabledThumbRadius: 7),
                      ),
                      child: Slider(
                        value: sliderValue,
                        max: maxMs,
                        onChanged: total > Duration.zero ? (v) => setState(() => _scrubMs = v) : null,
                        onChangeEnd: total > Duration.zero
                            ? (v) async {
                                setState(() => _scrubMs = null);
                                final ok = await _ensureLoaded();
                                if (!ok) return;
                                await ref.read(recordingAudioPlayerProvider).seek(Duration(milliseconds: v.round()));
                              }
                            : null,
                      ),
                    ),
                  ),
                  Padding(
                    padding: const EdgeInsets.symmetric(horizontal: NeoSpace.s2),
                    child: Row(
                      mainAxisAlignment: MainAxisAlignment.spaceBetween,
                      children: [
                        Text(
                          _formatClock(position),
                          textDirection: TextDirection.ltr,
                          style: NeoText.caption.copyWith(color: c.ink2),
                        ),
                        Text(
                          _formatClock(total),
                          textDirection: TextDirection.ltr,
                          style: NeoText.caption.copyWith(color: c.ink2),
                        ),
                      ],
                    ),
                  ),
                ],
              ),
            ),
            // Where the sound goes, at the end of the same row: the ear or the
            // speaker (filled while it is on). A computer has no earpiece.
            if (!isDesktopPlatform)
              NeoIconButton(
                icon: speakerOn ? NeoIcons.speaker : NeoIcons.audio,
                label: speakerOn ? l10n.speaker : l10n.recentEarpiece,
                on: speakerOn,
                onPressed: _toggleOutputRoute,
              ),
          ],
        ),
        if (_failed)
          Padding(
            padding: const EdgeInsets.only(top: NeoSpace.s2),
            child: NoticeBox(icon: NeoIcons.problem, text: l10n.recentPlayerFailed),
          ),
      ],
    );
  }

  static String _formatClock(Duration d) {
    final totalSec = d.inSeconds.clamp(0, 86400);
    final h = totalSec ~/ 3600;
    final m = (totalSec % 3600) ~/ 60;
    final s = totalSec % 60;
    final mm = m.toString().padLeft(2, '0');
    final ss = s.toString().padLeft(2, '0');
    return h > 0 ? '$h:$mm:$ss' : '$mm:$ss';
  }
}
