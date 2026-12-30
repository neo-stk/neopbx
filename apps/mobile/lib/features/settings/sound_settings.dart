import 'dart:async';

import 'package:flutter/foundation.dart' show defaultTargetPlatform;
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';

import '../../core/platform/app_permissions.dart';
import '../../core/platform/desktop_platform.dart';
import '../../design/design.dart';
import '../../l10n/l10n.dart';
import '../calls/call_devices.dart';
import '../calls/call_providers.dart';
import '../calls/device_options.dart';
import '../desktop/desktop_tone_player.dart';
import 'call_audio_service.dart';
import 'setting_target.dart';
import 'settings_providers.dart';

/// The name of a ring tone.
String ringToneLabel(AppLocalizations l10n, RingToneChoice tone) => switch (tone) {
  RingToneChoice.system => isDesktopPlatform ? l10n.desktopRingToneSystem : l10n.settingsRingToneSystem,
  RingToneChoice.chord => l10n.settingsToneChord,
  RingToneChoice.classic => l10n.settingsToneClassic,
  RingToneChoice.bright => l10n.settingsToneBright,
  RingToneChoice.soft => l10n.settingsToneSoft,
};

/// Settings, Sound on a computer, as in the web caller: the microphone with
/// its level, the speaker for calls, where it rings, with which tone and how
/// loud, each with a button that tries it, and the noise suppression.
class SoundSettings extends ConsumerStatefulWidget {
  const SoundSettings({required this.target, super.key});

  final SettingTarget target;

  @override
  ConsumerState<SoundSettings> createState() => _SoundSettingsState();
}

enum _Tone { test, ring }

class _SoundSettingsState extends ConsumerState<SoundSettings> {
  // Kept for dispose, where ref no longer answers.
  CallAudioService? _audio;
  StreamSubscription<double>? _micSub;
  double? _level;
  _Tone? _playing;
  Timer? _over;

  @override
  void dispose() {
    unawaited(_micSub?.cancel());
    _over?.cancel();
    if (_playing != null) unawaited(_stop(_playing!));
    super.dispose();
  }

  void _set(CallSettings Function(CallSettings s) change) =>
      unawaited(ref.read(callSettingsProvider.notifier).updateSettings(change));

  void _listen(CallDevice? microphone) {
    unawaited(_micSub?.cancel());
    setState(() => _level = 0);
    _micSub = ref.read(callAudioServiceProvider).microphoneLevel(on: microphone).listen((value) {
      if (mounted) setState(() => _level = value.clamp(0.0, 1.0));
    });
  }

  void _stopListening() {
    unawaited(_micSub?.cancel());
    _micSub = null;
    setState(() => _level = null);
  }

  Future<void> _stop(_Tone tone) async =>
      tone == _Tone.test ? await _audio?.stopTestTone() : await _audio?.stopRingTone();

  Future<void> _stopTone() async {
    final tone = _playing;
    _over?.cancel();
    if (tone == null) return;
    setState(() => _playing = null);
    await _stop(tone);
  }

  Future<void> _play(_Tone tone, {CallDevice? speaker, RingToneChoice ringTone = RingToneChoice.chord}) async {
    final audio = ref.read(callAudioServiceProvider);
    _audio = audio;
    await _stopTone();
    if (!mounted) return;
    setState(() => _playing = tone);
    _over = Timer(Duration(seconds: tone == _Tone.ring ? 3 : 2), () => unawaited(_stopTone()));
    tone == _Tone.test ? await audio.playTestTone(on: speaker) : await audio.playRingTone(ringTone);
  }

  @override
  Widget build(BuildContext context) {
    final l10n = context.l10n;
    final c = context.neo;
    final settings = ref.watch(callSettingsProvider).value ?? const CallSettings();
    final devices = ref.watch(callDeviceListProvider).value ?? const CallDeviceList();
    final ringOutputs = ref.watch(soundDevicesProvider).value ?? const <SoundDevice>[];
    final permission = ref.watch(permissionsProvider).value?.microphone;
    final microphone = findDevice(devices.microphones, settings.microphone);
    final speaker = findDevice(devices.speakers, settings.speaker);
    final ringDevice = ringOutputs.where((d) => d.id == settings.ringDevice).firstOrNull;

    Widget row(String label, Widget Function(BuildContext anchor) build) =>
        widget.target.mark(Builder(key: ValueKey(label), builder: build));

    Widget tries(_Tone tone, String label, VoidCallback play) => NeoIconButton(
      icon: _playing == tone ? NeoIcons.hold : NeoIcons.resume,
      label: _playing == tone ? l10n.settingsStopTest : label,
      onPressed: () => _playing == tone ? unawaited(_stopTone()) : play(),
    );

    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        if (permission != null && permission != PermissionState.granted)
          LineRow(
            key: widget.target.keyFor(l10n.setupMicAllow),
            icon: NeoIcons.mic,
            label: l10n.setupMicAllow,
            subtitle: permission == PermissionState.denied ? l10n.desktopMicText : l10n.setupMicText,
            onPressed: () => _allowMicrophone(permission),
          )
        else
          row(
            l10n.microphone,
            (_) => SoundRow(
              label: l10n.microphone,
              value: microphone?.name ?? l10n.deviceDefault,
              level: _level,
              levelLabel: l10n.settingsInputLevel,
              trying: NeoIconButton(
                icon: _level == null ? NeoIcons.resume : NeoIcons.hold,
                label: _level == null ? l10n.settingsTestMic : l10n.settingsStopTest,
                onPressed: () => _level == null ? _listen(microphone) : _stopListening(),
              ),
              onPressed: (anchor) => _pick(
                anchor,
                title: l10n.microphone,
                chosen: (settings, devices, _) => findDevice(devices.microphones, settings.microphone)?.id,
                options: (devices, _) => devices.microphones,
                picked: (device) {
                  _set((s) => s.copyWith(microphone: () => device));
                  if (_level != null) _listen(device);
                },
              ),
            ),
          ),
        row(
          l10n.speaker,
          (_) => SoundRow(
            label: l10n.speaker,
            value: speaker?.name ?? l10n.deviceDefault,
            trying: tries(_Tone.test, l10n.settingsTestSpeaker, () => unawaited(_play(_Tone.test, speaker: speaker))),
            onPressed: (anchor) => _pick(
              anchor,
              title: l10n.speaker,
              chosen: (settings, devices, _) => findDevice(devices.speakers, settings.speaker)?.id,
              options: (devices, _) => devices.speakers,
              picked: (device) {
                _set((s) => s.copyWith(speaker: () => device));
                if (_playing == _Tone.test) unawaited(_play(_Tone.test, speaker: device));
              },
            ),
          ),
        ),
        if (ringOutputs.isNotEmpty)
          row(
            l10n.ringDevice,
            (_) => SoundRow(
              key: const ValueKey('ring-device'),
              label: l10n.ringDevice,
              value: ringDevice?.name ?? l10n.deviceDefault,
              // Chosen, but not there or not playing: the computer's own rings.
              note: settings.ringDevice != null && (ringDevice == null || ref.watch(soundFellBackProvider))
                  ? l10n.desktopRingDeviceGone
                  : null,
              onPressed: (anchor) {
                // The outputs as they are now: a speaker plugged in since Settings opened.
                ref.invalidate(soundDevicesProvider);
                _pick(
                  anchor,
                  title: l10n.ringDevice,
                  chosen: (settings, _, _) => settings.ringDevice,
                  options: (_, outputs) => [for (final d in outputs) CallDevice(d.id, d.name)],
                  picked: (device) => _set((s) => s.copyWith(ringDevice: () => device?.id)),
                );
              },
            ),
          ),
        // A headset rings only with the microphone permission (macOS, P160): the one action that gets it
        if (ringNeedsMicrophone(
          platform: defaultTargetPlatform,
          chosen: settings.ringDevice,
          devices: ringOutputs,
          microphone: permission,
        ))
          LineRow(
            key: const ValueKey('ring-needs-microphone'),
            icon: NeoIcons.mic,
            label: permission == PermissionState.denied ? l10n.desktopOpenSystemSettings : l10n.setupMicAllow,
            subtitle: l10n.desktopRingNeedsMicrophone,
            onPressed: () => _allowMicrophone(permission),
          ),
        row(
          l10n.settingsRingTone,
          (_) => SoundRow(
            label: l10n.settingsRingTone,
            value: ringToneLabel(l10n, settings.ringTone),
            trying: tries(
              _Tone.ring,
              l10n.settingsPlayTone,
              () => unawaited(_play(_Tone.ring, ringTone: settings.ringTone)),
            ),
            onPressed: (anchor) => unawaited(_pickRingTone(anchor)),
          ),
        ),
        row(
          l10n.ringVolume,
          (_) => SoundRow(
            label: l10n.ringVolume,
            end: Semantics(
              label: l10n.ringVolume,
              child: SliderTheme(
                data: SliderThemeData(
                  activeTrackColor: c.ink,
                  inactiveTrackColor: c.lineStrong,
                  thumbColor: c.ink,
                  overlayColor: c.pressed,
                  trackHeight: 4,
                  thumbShape: const RoundSliderThumbShape(enabledThumbRadius: 9),
                  overlayShape: const RoundSliderOverlayShape(overlayRadius: 18),
                ),
                child: ConstrainedBox(
                  constraints: const BoxConstraints(maxWidth: 220),
                  child: Slider(
                    value: settings.ringVolume,
                    onChanged: (v) => _set((s) => s.copyWith(ringVolume: (v * 20).round() / 20)),
                    onChangeEnd: (_) => unawaited(_play(_Tone.ring, ringTone: settings.ringTone)),
                  ),
                ),
              ),
            ),
          ),
        ),
        LineRow(
          key: widget.target.keyFor(l10n.callNoise),
          label: l10n.callNoise,
          switchValue: settings.noiseSuppressionDefault,
          onPressed: () => _set((s) => s.copyWith(noiseSuppressionDefault: !s.noiseSuppressionDefault)),
        ),
      ],
    );
  }

  void _allowMicrophone(PermissionState? now) {
    final controller = ref.read(permissionsProvider.notifier);
    unawaited(now == PermissionState.denied ? controller.openAppSettings() : controller.requestMicrophone());
  }

  /// The list beside its row; it follows what is plugged in while it is open.
  void _pick(
    BuildContext anchor, {
    required String title,
    required String? Function(CallSettings settings, CallDeviceList devices, List<SoundDevice> outputs) chosen,
    required List<CallDevice> Function(CallDeviceList devices, List<SoundDevice> outputs) options,
    required void Function(CallDevice? device) picked,
  }) => unawaited(
    showNeoSheet<void>(
      context: context,
      anchor: anchor,
      below: true,
      builder: (context, bottom) => Consumer(
        builder: (context, ref, _) {
          final settings = ref.watch(callSettingsProvider).value ?? const CallSettings();
          final devices = ref.watch(callDeviceListProvider).value ?? const CallDeviceList();
          final outputs = ref.watch(soundDevicesProvider).value ?? const <SoundDevice>[];
          return NeoSheet(
            title: title,
            bottom: bottom,
            flat: true,
            body: DeviceOptions(
              devices: options(devices, outputs),
              selected: chosen(settings, devices, outputs),
              onPicked: (device) {
                picked(device);
                unawaited(Navigator.of(context).maybePop());
              },
            ),
          );
        },
      ),
    ),
  );

  Future<void> _pickRingTone(BuildContext anchor) => showNeoSheet<void>(
    context: context,
    anchor: anchor,
    below: true,
    builder: (context, bottom) => Consumer(
      builder: (context, ref, _) => NeoSheet(
        title: context.l10n.settingsRingTone,
        bottom: bottom,
        flat: true,
        body: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            const Hairline(),
            for (final tone in RingToneChoice.values)
              OptionRow(
                title: ringToneLabel(context.l10n, tone),
                selected: tone == ref.watch(callSettingsProvider).value?.ringTone,
                onPressed: () {
                  _set((s) => s.copyWith(ringTone: tone));
                  if (_playing == _Tone.ring) unawaited(_play(_Tone.ring, ringTone: tone));
                  unawaited(Navigator.of(context).maybePop());
                },
              ),
          ],
        ),
      ),
    ),
  );
}

/// A row of the sound settings: what it is, a button that tries it, and the
/// choice at the end, which opens the list of them. The microphone's level
/// runs along the line under its row while it is tried.
class SoundRow extends StatelessWidget {
  const SoundRow({
    required this.label,
    super.key,
    this.value,
    this.note,
    this.trying,
    this.end,
    this.level,
    this.levelLabel,
    this.onPressed,
  });

  final String label;
  final String? value;

  /// Under the row: why it is not as chosen.
  final String? note;

  /// The button that tries it.
  final Widget? trying;

  /// In the place of the choice: the volume.
  final Widget? end;

  /// How loud the microphone is, 0 to 1, null while nobody tries it.
  final double? level;
  final String? levelLabel;

  /// Gets the choice's own context, for the list under it.
  final void Function(BuildContext anchor)? onPressed;

  @override
  Widget build(BuildContext context) {
    final c = context.neo;
    final level = this.level;
    final choice = value == null
        ? end
        : Builder(
            builder: (anchor) => NeoPressable(
              onPressed: onPressed == null ? null : () => onPressed!(anchor),
              semanticLabel: '$label, $value',
              builder: (context, state) => Container(
                constraints: const BoxConstraints(minHeight: NeoSize.touch),
                padding: const EdgeInsetsDirectional.only(start: NeoSpace.s2, end: NeoSpace.s1),
                decoration: BoxDecoration(
                  color: state.pressed ? c.pressed : null,
                  border: state.focused ? Border.all(color: c.focus, width: 2) : null,
                ),
                child: Row(
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    Flexible(
                      child: Text(
                        value!,
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: NeoText.body.copyWith(color: c.ink, fontWeight: FontWeight.w500),
                      ),
                    ),
                    const SizedBox(width: NeoSpace.s1),
                    Icon(NeoIcons.down, size: 20, color: c.ink2),
                  ],
                ),
              ),
            ),
          );
    return Stack(
      children: [
        Container(
          constraints: const BoxConstraints(minHeight: NeoSize.row),
          padding: const EdgeInsetsDirectional.only(start: NeoSpace.s1),
          decoration: BoxDecoration(
            border: Border(bottom: BorderSide(color: c.line)),
          ),
          child: Column(
            mainAxisAlignment: MainAxisAlignment.center,
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Row(
                children: [
                  Text(label, style: NeoText.body.copyWith(color: c.ink)),
                  const SizedBox(width: NeoSpace.s3),
                  // A long name of a device leaves its label room
                  Expanded(
                    child: Row(
                      mainAxisAlignment: MainAxisAlignment.end,
                      children: [
                        ?trying,
                        if (choice != null) Flexible(child: choice),
                      ],
                    ),
                  ),
                ],
              ),
              if (note case final note?)
                Padding(
                  padding: const EdgeInsets.only(bottom: NeoSpace.s2),
                  child: Text(note, style: NeoText.body.copyWith(color: c.ink2)),
                ),
            ],
          ),
        ),
        if (level != null)
          PositionedDirectional(
            start: 0,
            end: 0,
            bottom: 0,
            child: Semantics(
              label: levelLabel,
              value: '${(level * 100).round()}%',
              child: Container(
                key: const Key('audio-level-meter'),
                height: 3,
                alignment: AlignmentDirectional.centerStart,
                child: FractionallySizedBox(
                  widthFactor: level.clamp(0.0, 1.0),
                  child: ColoredBox(color: c.ink, child: const SizedBox.expand()),
                ),
              ),
            ),
          ),
      ],
    );
  }
}
