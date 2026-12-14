import 'dart:async';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';

import '../../core/platform/app_permissions.dart';
import '../../design/design.dart';
import '../../l10n/l10n.dart';
import 'call_audio_service.dart';
import 'no_microphone_view.dart';
import 'setting_target.dart';
import 'settings_providers.dart';

/// Shared microphone level meter and speaker test tone widget used by Settings
/// and the first run.
class AudioTestPanel extends ConsumerStatefulWidget {
  const AudioTestPanel({super.key, this.compactBlocked = true, this.target});

  final bool compactBlocked;
  final SettingTarget? target;

  @override
  ConsumerState<AudioTestPanel> createState() => _AudioTestPanelState();
}

class _AudioTestPanelState extends ConsumerState<AudioTestPanel> {
  CallAudioService? _audio;
  StreamSubscription<double>? _micSub;
  bool _testingMic = false;
  bool _playingTone = false;
  double _level = 0;

  @override
  void dispose() {
    unawaited(_micSub?.cancel());
    _micSub = null;
    if (_playingTone) {
      unawaited(_audio?.stopTestTone());
    }
    super.dispose();
  }

  Future<void> _toggleMic() async {
    if (_testingMic) {
      final sub = _micSub;
      _micSub = null;
      setState(() {
        _testingMic = false;
        _level = 0;
      });
      await sub?.cancel();
      return;
    }
    final perms = ref.read(permissionsProvider).value;
    if (perms != null && perms.microphone != PermissionState.granted) return;
    final stream = ref.read(callAudioServiceProvider).microphoneLevel();
    setState(() {
      _testingMic = true;
      _level = 0.05;
    });
    _micSub = stream.listen((value) {
      if (mounted) setState(() => _level = value.clamp(0.0, 1.0));
    });
  }

  Future<void> _toggleTone() async {
    final audio = ref.read(callAudioServiceProvider);
    _audio = audio;
    if (_playingTone) {
      await audio.stopTestTone();
      if (mounted) setState(() => _playingTone = false);
      return;
    }
    await audio.playTestTone();
    if (mounted) setState(() => _playingTone = true);
  }

  @override
  Widget build(BuildContext context) {
    final l10n = context.l10n;
    final c = context.neo;
    final perms = ref.watch(permissionsProvider).value;

    if (widget.target == null && perms?.microphone == PermissionState.denied) {
      return NoMicrophonePermissionView(
        compact: widget.compactBlocked,
        onOpenSettings: () => unawaited(ref.read(permissionsProvider.notifier).openAppSettings()),
      );
    }

    if (widget.target == null && perms?.microphone == PermissionState.notDetermined) {
      return Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          NoticeBox(icon: NeoIcons.mic, text: l10n.setupMicText),
          const SizedBox(height: NeoSpace.s3),
          Align(
            alignment: AlignmentDirectional.centerStart,
            child: NeoButton(
              label: l10n.setupMicAllow,
              icon: NeoIcons.mic,
              onPressed: () => unawaited(ref.read(permissionsProvider.notifier).requestMicrophone()),
            ),
          ),
        ],
      );
    }

    final percent = (_level * 100).round();
    final micLabel = _testingMic ? l10n.settingsStopTest : l10n.settingsTestMic;
    final toneLabel = _playingTone ? l10n.settingsStopTest : l10n.setupPlayTestSound;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        if (widget.target case final target?) ...[
          if (perms?.microphone != PermissionState.granted)
            LineRow(
              key: target.keyFor(l10n.setupMicAllow),
              icon: NeoIcons.mic,
              label: l10n.setupMicAllow,
              subtitle: perms?.microphone == PermissionState.denied ? l10n.desktopMicText : l10n.setupMicText,
              onPressed: () {
                final controller = ref.read(permissionsProvider.notifier);
                if (perms?.microphone == PermissionState.denied) {
                  unawaited(controller.openAppSettings());
                } else {
                  unawaited(controller.requestMicrophone());
                }
              },
            )
          else
            LineRow(
              key: target.keyFor(micLabel),
              icon: NeoIcons.mic,
              label: micLabel,
              opens: false,
              onPressed: _toggleMic,
            ),
          LineRow(
            key: target.keyFor(toneLabel),
            icon: _playingTone ? NeoIcons.audio : NeoIcons.resume,
            label: toneLabel,
            opens: false,
            onPressed: _toggleTone,
          ),
        ],
        if (widget.target == null || _testingMic)
          Padding(
            padding: const EdgeInsets.only(top: NeoSpace.s2, bottom: NeoSpace.s2),
            child: Row(
              children: [
                Icon(NeoIcons.mic, size: 20, color: c.ink2),
                const SizedBox(width: NeoSpace.s2),
                Expanded(
                  child: Semantics(
                    label: l10n.settingsInputLevel,
                    value: '$percent%',
                    child: ClipRRect(
                      borderRadius: BorderRadius.circular(NeoRadius.round),
                      child: Container(
                        key: const Key('audio-level-meter'),
                        height: 10,
                        color: c.fill,
                        alignment: AlignmentDirectional.centerStart,
                        child: FractionallySizedBox(
                          widthFactor: _testingMic ? _level.clamp(0.04, 1.0) : 0,
                          child: Container(color: c.ink),
                        ),
                      ),
                    ),
                  ),
                ),
              ],
            ),
          ),
        if (widget.target == null)
          Wrap(
            spacing: NeoSpace.s2,
            runSpacing: NeoSpace.s2,
            children: [
              NeoButton(label: micLabel, icon: NeoIcons.mic, onPressed: _toggleMic),
              NeoButton(label: toneLabel, icon: NeoIcons.audio, onPressed: _toggleTone),
            ],
          ),
      ],
    );
  }
}
