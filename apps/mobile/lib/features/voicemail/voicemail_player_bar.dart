import 'dart:async';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';

import '../../core/platform/desktop_platform.dart';
import '../../design/design.dart';
import '../../l10n/l10n.dart';
import 'voicemail_audio_platform.dart';
import 'voicemail_models.dart';
import 'voicemail_player.dart';
import 'voicemail_providers.dart';

/// Compact Quiet-styled audio player bar for a voicemail message or greeting.
///
/// Includes play/pause, elapsed and total tabular times, scrub slider,
/// playback speed control (1×, 1.5×, 2×), and on a phone audio output routing
/// (earpiece by default, speaker, and connected Bluetooth/wired devices).
class VoicemailPlayerBar extends ConsumerStatefulWidget {
  const VoicemailPlayerBar({
    required this.sourceKey,
    required this.fallbackDuration,
    required this.onTogglePlay,
    super.key,
    this.showSpeedAndRoute = true,
  });

  final String sourceKey;
  final Duration fallbackDuration;
  final Future<void> Function() onTogglePlay;
  final bool showSpeedAndRoute;

  @override
  ConsumerState<VoicemailPlayerBar> createState() => _VoicemailPlayerBarState();
}

class _VoicemailPlayerBarState extends ConsumerState<VoicemailPlayerBar> {
  double? _scrubMs;

  String _routeLabel(AppLocalizations l10n, VoicemailAudioRoute route) {
    if (route.name.trim().isNotEmpty) return route.name.trim();
    return switch (route.kind) {
      VoicemailAudioRouteKind.earpiece => l10n.voicemailEarpiece,
      VoicemailAudioRouteKind.speaker => l10n.speaker,
      VoicemailAudioRouteKind.bluetooth => l10n.voicemailBluetooth,
      VoicemailAudioRouteKind.wired => l10n.voicemailHeadphones,
    };
  }

  IconData _routeIcon(VoicemailAudioRouteKind kind) => switch (kind) {
    VoicemailAudioRouteKind.earpiece => NeoIcons.deskPhone,
    VoicemailAudioRouteKind.speaker => NeoIcons.audio,
    VoicemailAudioRouteKind.bluetooth => NeoIcons.move,
    VoicemailAudioRouteKind.wired => NeoIcons.audio,
  };

  Future<void> _onRoutePressed(BuildContext context, VoicemailPlaybackState playback, BuildContext anchor) async {
    final player = ref.read(voicemailPlayerProvider);
    final routes = playback.routes;
    if (routes.length <= 2) {
      final next = playback.activeRoute.kind == VoicemailAudioRouteKind.speaker
          ? VoicemailAudioRoute.earpieceId
          : VoicemailAudioRoute.speakerId;
      await player.setAudioRoute(next);
      return;
    }
    await showNeoSheet<void>(
      context: context,
      anchor: anchor,
      builder: (sheetContext, bottom) {
        final l10n = sheetContext.l10n;
        return NeoSheet(
          title: l10n.voicemailAudioOutput,
          bottom: bottom,
          body: Column(
            mainAxisSize: MainAxisSize.min,
            children: [
              for (final route in routes)
                OptionRow(
                  title: _routeLabel(l10n, route),
                  leading: Icon(_routeIcon(route.kind)),
                  selected: route.active,
                  onPressed: () {
                    unawaited(player.setAudioRoute(route.id));
                    Navigator.of(sheetContext).pop();
                  },
                ),
            ],
          ),
        );
      },
    );
  }

  @override
  Widget build(BuildContext context) {
    final c = context.neo;
    final l10n = context.l10n;
    final player = ref.watch(voicemailPlayerProvider);
    final playback = ref.watch(voicemailPlaybackProvider).value ?? player.current;
    final isActive = playback.sourceKey == widget.sourceKey;
    final isPlaying = isActive && playback.isPlaying;
    final isLoading = isActive && playback.isLoading;
    final hasError = isActive && playback.status == VoicemailPlaybackStatus.error;

    final totalDuration = isActive && playback.duration > Duration.zero ? playback.duration : widget.fallbackDuration;
    final maxMs = totalDuration.inMilliseconds > 0 ? totalDuration.inMilliseconds.toDouble() : 1.0;
    final livePosition = isActive ? playback.position : Duration.zero;
    final currentMs = (_scrubMs ?? livePosition.inMilliseconds.toDouble()).clamp(0.0, maxMs);
    final shownPosition = Duration(milliseconds: currentMs.round());

    final speedText = formatVoicemailSpeed(playback.speed);
    final routeLabel = _routeLabel(l10n, playback.activeRoute);

    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      mainAxisSize: MainAxisSize.min,
      children: [
        Row(
          children: [
            NeoPressable(
              key: Key('voicemail_play_${widget.sourceKey}'),
              onPressed: isLoading ? null : () => unawaited(widget.onTogglePlay()),
              semanticLabel: isPlaying ? l10n.voicemailPause : l10n.voicemailPlay,
              pressScale: NeoMotion.pressScale,
              builder: (context, state) => AnimatedContainer(
                duration: context.reduceMotion ? Duration.zero : NeoMotion.fill,
                width: NeoSize.touch,
                height: NeoSize.touch,
                alignment: Alignment.center,
                decoration: BoxDecoration(
                  shape: BoxShape.circle,
                  // A filled disc without a frame, the face of the call keys.
                  color: isPlaying
                      ? c.ink
                      : Color.alphaBlend(c.ink.withValues(alpha: state.pressed ? 0.16 : 0.08), c.bg),
                ),
                foregroundDecoration: state.focused
                    ? BoxDecoration(
                        shape: BoxShape.circle,
                        border: Border.all(color: c.focus, width: 2),
                      )
                    : null,
                child: isLoading
                    ? SizedBox(width: 18, height: 18, child: CircularProgressIndicator(strokeWidth: 2, color: c.ink))
                    : Icon(isPlaying ? NeoIcons.hold : NeoIcons.resume, size: 24, color: isPlaying ? c.inverse : c.ink),
              ),
            ),
            const SizedBox(width: NeoSpace.s3),
            Text(formatVoicemailDuration(shownPosition), style: NeoText.caption.copyWith(color: c.ink2)),
            const SizedBox(width: NeoSpace.s1),
            Expanded(
              child: Semantics(
                label: l10n.voicemailScrubPosition,
                child: SliderTheme(
                  data: SliderThemeData(
                    activeTrackColor: c.ink,
                    inactiveTrackColor: c.lineStrong,
                    thumbColor: c.ink,
                    overlayColor: c.pressed,
                    trackHeight: 2,
                    thumbShape: const RoundSliderThumbShape(enabledThumbRadius: 6),
                    overlayShape: const RoundSliderOverlayShape(overlayRadius: 16),
                  ),
                  child: Slider(
                    key: Key('voicemail_scrub_${widget.sourceKey}'),
                    value: currentMs,
                    max: maxMs,
                    onChanged: isActive ? (v) => setState(() => _scrubMs = v) : null,
                    onChangeEnd: isActive
                        ? (v) {
                            setState(() => _scrubMs = null);
                            unawaited(player.seek(Duration(milliseconds: v.round())));
                          }
                        : null,
                  ),
                ),
              ),
            ),
            const SizedBox(width: NeoSpace.s1),
            Text(formatVoicemailDuration(totalDuration), style: NeoText.caption.copyWith(color: c.ink2)),
          ],
        ),
        if (widget.showSpeedAndRoute) ...[
          const SizedBox(height: NeoSpace.s2),
          Wrap(
            spacing: NeoSpace.s2,
            runSpacing: NeoSpace.s2,
            crossAxisAlignment: WrapCrossAlignment.center,
            children: [
              _PlayerChipButton(
                key: Key('voicemail_speed_${widget.sourceKey}'),
                label: speedText,
                semanticLabel: l10n.voicemailPlaybackSpeed(speedText),
                onPressed: () => unawaited(player.setSpeed(nextVoicemailSpeed(playback.speed))),
              ),
              // A computer plays on its own output: no earpiece to choose.
              if (!isDesktopPlatform)
                Builder(
                  builder: (anchor) => _PlayerChipButton(
                    key: Key('voicemail_route_${widget.sourceKey}'),
                    icon: _routeIcon(playback.activeRoute.kind),
                    label: routeLabel,
                    semanticLabel: l10n.voicemailAudioOutputCurrent(routeLabel),
                    active: playback.activeRoute.kind != VoicemailAudioRouteKind.earpiece,
                    onPressed: () => unawaited(_onRoutePressed(context, playback, anchor)),
                  ),
                ),
            ],
          ),
        ],
        if (hasError)
          Padding(
            padding: const EdgeInsets.only(top: NeoSpace.s2),
            child: Semantics(
              liveRegion: true,
              child: Text(l10n.voicemailAudioFailed, style: NeoText.caption.copyWith(color: c.ink2)),
            ),
          ),
      ],
    );
  }
}

class _PlayerChipButton extends StatelessWidget {
  const _PlayerChipButton({
    required this.label,
    required this.semanticLabel,
    required this.onPressed,
    super.key,
    this.icon,
    this.active = false,
  });

  final IconData? icon;
  final String label;
  final String semanticLabel;
  final VoidCallback onPressed;
  final bool active;

  @override
  Widget build(BuildContext context) {
    final c = context.neo;
    return NeoPressable(
      onPressed: onPressed,
      semanticLabel: semanticLabel,
      toggled: active ? true : null,
      builder: (context, state) => ConstrainedBox(
        constraints: const BoxConstraints(minHeight: NeoSize.touch, minWidth: NeoSize.touch),
        child: Center(
          widthFactor: 1,
          heightFactor: 1,
          child: Container(
            constraints: const BoxConstraints(minHeight: 34),
            padding: const EdgeInsetsDirectional.symmetric(horizontal: NeoSpace.s3),
            decoration: BoxDecoration(
              color: active ? c.ink : (state.pressed ? c.pressed : Colors.transparent),
              borderRadius: BorderRadius.circular(NeoRadius.round),
              // A word without a frame; filled with ink while it is on.
              border: state.focused ? Border.all(color: c.focus, width: 2) : null,
            ),
            child: Row(
              mainAxisSize: MainAxisSize.min,
              children: [
                if (icon != null) ...[
                  Icon(icon, size: 16, color: active ? c.inverse : c.ink2),
                  const SizedBox(width: NeoSpace.s1),
                ],
                Flexible(
                  child: Text(
                    label,
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: NeoText.caption.copyWith(color: active ? c.inverse : c.ink, fontWeight: FontWeight.w500),
                  ),
                ),
              ],
            ),
          ),
        ),
      ),
    );
  }
}
