import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart';

import '../../core/logging/app_log.dart';
import '../../core/platform/app_permissions.dart';
import '../calls/call_devices.dart';
import '../calls/call_tones.dart';
import '../settings/call_audio_service.dart';

/// An output the system can play a sound on: [id] is what its player
/// takes, [name] what a person reads; [input] when it also takes sound in
/// (a headset), which macOS says.
@immutable
class SoundDevice {
  const SoundDevice(this.id, this.name, {this.input = false});

  final String id;
  final String name;
  final bool input;

  @override
  bool operator ==(Object other) =>
      other is SoundDevice && other.id == id && other.name == name && other.input == input;

  @override
  int get hashCode => Object.hash(id, name, input);

  @override
  String toString() => '$id ($name)';
}

/// Whether Settings says that ringing on the chosen output needs the
/// microphone permission (P160): on macOS, for an output that also takes
/// sound in, while the app does not have the permission (not asked, or
/// denied). Until then a ring there plays on the computer's own output.
bool ringNeedsMicrophone({
  required TargetPlatform platform,
  required String? chosen,
  required List<SoundDevice> devices,
  required PermissionState? microphone,
}) =>
    platform == TargetPlatform.macOS &&
    microphone != PermissionState.granted &&
    devices.any((d) => d.id == chosen && d.input);

/// Plays a WAV file through the system's own player: no audio engine of
/// the app's (the call's audio is the call engine's).
abstract interface class SoundPlayer {
  /// Plays [path], over and over with [loop], until [stop], on [device]
  /// (a [SoundDevice.id]); null, or a device that is gone, is the system's
  /// own output, so a call never rings silently.
  Future<void> play(String path, {required bool loop, String? device});

  Future<void> stop();

  /// The outputs a sound can be played on; empty where the system does not
  /// say.
  Future<List<SoundDevice>> devices();

  /// True while the last sound played on the system's own output because
  /// the chosen one was not there or would not play.
  ValueListenable<bool> get fellBack;
}

/// Windows: `PlaySound` in the runner (`windows/runner/desktop_sound.cpp`).
/// macOS: an AVAudioEngine on the chosen output (`DesktopSoundPlugin` in
/// `macos/Runner/AppDelegate.swift`, #1502). Both on one channel.
class ChannelSoundPlayer implements SoundPlayer {
  /// [quietWithoutRunner]: a host without the runner's player plays nothing
  /// and says nothing (Windows); otherwise [play] throws, for a backup to
  /// take over (macOS, [BackedSoundPlayer]).
  ChannelSoundPlayer([MethodChannel? channel, this.quietWithoutRunner = true]) : _channel = channel ?? defaultChannel {
    // The runner says when a ring on the chosen output went over to the
    // system's own (unplugged during the ring), or could not go on at all.
    _channel.setMethodCallHandler((call) async {
      switch (call.method) {
        case 'fellBack':
          _fellBack.value = true;
        case 'failed':
          _ringFailed(call.arguments);
          await onFailed?.call(call.arguments is int ? call.arguments as int : -1);
      }
    });
  }

  final bool quietWithoutRunner;

  /// Told when a ring stopped and the runner could not play it on again.
  Future<void> Function(int code)? onFailed;

  /// Whether the app has the microphone permission (macOS): without it a
  /// ring on an output that also takes sound in plays on the default, so
  /// macOS never asks at a ring (P160). Unset: allowed.
  Future<bool> Function()? microphoneAllowed;

  /// A ring that does not sound goes into the log with the system's code.
  static void _ringFailed(Object? code) => appLog?.log('ring_failed', {'error': code is int ? code : -1});

  static const defaultChannel = MethodChannel('org.neopbx.app/desktop_sound');
  final MethodChannel _channel;
  final _fellBack = ValueNotifier(false);

  @override
  ValueListenable<bool> get fellBack => _fellBack;

  @override
  Future<void> play(String path, {required bool loop, String? device}) async {
    try {
      final microphone = device == null ? true : await (microphoneAllowed?.call() ?? Future.value(true));
      final answer = await _channel.invokeMethod<Object?>('play', {
        'path': path,
        'loop': loop,
        'device': ?device,
        'microphone': microphone,
      });
      _fellBack.value = answer is Map && answer['fallback'] == true;
    } on MissingPluginException {
      // A host without the runner: silent, or the backup's turn.
      if (!quietWithoutRunner) rethrow;
    } on PlatformException catch (e) {
      // The system's own output refused it too: logged, then said.
      _ringFailed(e.details);
      rethrow;
    }
  }

  /// The outputs `waveOut` knows, by their endpoint ID (an index changes
  /// when a device comes or goes, and two outputs can share a name; the
  /// runner finds the endpoint again when it plays).
  @override
  Future<List<SoundDevice>> devices() async {
    try {
      final list = await _channel.invokeListMethod<Object?>('devices') ?? const [];
      return [
        for (final d in list)
          if (d is Map && d['id'] is String && d['name'] is String)
            SoundDevice(d['id']! as String, d['name']! as String, input: d['input'] == true),
      ];
    } on MissingPluginException {
      return const [];
    } on PlatformException {
      return const [];
    }
  }

  @override
  Future<void> stop() async {
    try {
      await _channel.invokeMethod<void>('stop');
    } on MissingPluginException {
      // As above.
    }
  }
}

/// Starts a program.
typedef ProcessStarter = Future<Process> Function(String executable, List<String> arguments);

/// Runs a program to its end.
typedef ProcessRunner = Future<ProcessResult> Function(String executable, List<String> arguments);

/// Linux: PulseAudio's or PipeWire's player (`paplay`, `pw-play`), else
/// ALSA's (`aplay`), the first one there is.
class LinuxSoundPlayer implements SoundPlayer {
  LinuxSoundPlayer({ProcessStarter? start, ProcessRunner? run, this.players = const ['paplay', 'pw-play', 'aplay']})
    : _start = start ?? Process.start,
      _run = run ?? Process.run;

  final ProcessStarter _start;
  final ProcessRunner _run;
  final List<String> players;
  Process? _process;
  int _generation = 0;
  String? _found;

  final _fellBack = ValueNotifier(false);

  @override
  ValueListenable<bool> get fellBack => _fellBack;

  /// Players that started but could not play on the system's own output:
  /// the next one is tried, so a call never rings silently while one works.
  final Set<String> _broken = {};

  /// The player's own way of naming the output: PulseAudio's sink name for
  /// paplay and pw-play; aplay speaks ALSA, so it plays on the default.
  static List<String> deviceArguments(String player, String? device) => device == null
      ? const []
      : switch (player) {
          'paplay' => ['--device=$device'],
          'pw-play' => ['--target=$device'],
          _ => const [],
        };

  Future<(Process, String)?> _launch(String path, String? device) async {
    final known = _found;
    for (final p in known != null ? [known] : players.where((p) => !_broken.contains(p))) {
      try {
        final process = await _start(p, [...deviceArguments(p, device), path]);
        _found = p;
        return (process, p);
      } on ProcessException {
        // Not installed: the next one.
      }
    }
    return null;
  }

  @override
  Future<void> play(String path, {required bool loop, String? device}) async {
    await stop();
    final generation = ++_generation;
    var on = device;
    _fellBack.value = false;
    // A player that failed at an earlier ring is tried again: the sound
    // service may be back.
    _broken.clear();
    Future<void> once() async {
      final launched = await _launch(path, on);
      if (launched == null || generation != _generation) {
        launched?.$1.kill();
        return;
      }
      final (process, player) = launched;
      _process = process;
      // A player that cannot name the output plays on the system's own.
      if (on != null && deviceArguments(player, on).isEmpty) _fellBack.value = true;
      unawaited(process.stdout.drain<void>());
      unawaited(process.stderr.drain<void>());
      final code = await process.exitCode;
      if (generation != _generation) return;
      if (code != 0 && on != null) {
        // The device is gone (unplugged, renamed): the system's own output.
        on = null;
        _fellBack.value = true;
        await once();
        return;
      }
      if (code != 0) {
        // This player cannot play here at all: the next one there is.
        _broken.add(player);
        _found = null;
        await once();
        return;
      }
      if (loop) await once();
    }

    unawaited(once());
  }

  /// PulseAudio's sinks (also PipeWire's, through its PulseAudio side), by
  /// name and description.
  @override
  Future<List<SoundDevice>> devices() async {
    try {
      final r = await _run('pactl', ['-f', 'json', 'list', 'sinks']);
      if (r.exitCode != 0) return const [];
      return parsePactlSinks('${r.stdout}');
    } on Object {
      return const [];
    }
  }

  @override
  Future<void> stop() async {
    _generation++;
    _process?.kill();
    _process = null;
  }
}

/// The sinks in `pactl -f json list sinks`.
List<SoundDevice> parsePactlSinks(String json) {
  final out = <SoundDevice>[];
  try {
    final list = jsonDecode(json);
    if (list is! List) return out;
    for (final sink in list) {
      if (sink is! Map) continue;
      final name = sink['name'];
      final description = sink['description'];
      if (name is String && name.isNotEmpty) {
        out.add(SoundDevice(name, description is String && description.isNotEmpty ? description : name));
      }
    }
  } on FormatException {
    // Not JSON (an old pactl): no list.
  }
  return out;
}

/// [CallTonePlayer] on Windows and Linux: ring-back while the other side
/// rings, the ring tone of Settings for an incoming call, the test tone.
/// The tones are the phone app's (`CallToneGenerator`), written once to the
/// app's temporary folder.
class DesktopTonePlayer implements CallTonePlayer {
  DesktopTonePlayer(
    this._player, {
    Future<Directory> Function()? folder,
    FutureOr<String?> Function()? ringDevice,
    double Function()? ringVolume,
    CallDevice? Function()? speaker,
  }) : _folder = folder ?? (() => Directory.systemTemp.createTemp('neopbx-tones-')),
       _ringDevice = ringDevice ?? (() => null),
       _ringVolume = ringVolume ?? (() => 1),
       _speaker = speaker ?? (() => null);

  final SoundPlayer _player;

  /// The output it rings on (#1291).
  final FutureOr<String?> Function() _ringDevice;

  /// The speaker for calls: ring-back and the call-waiting tone play where the
  /// call does.
  final CallDevice? Function() _speaker;

  /// How loud it rings, 0 to 1. Read once [_ringDevice] answered.
  final double Function() _ringVolume;

  _Wanted _ringTone(RingToneChoice tone, String? device, {required bool loop}) {
    final volume = _ringVolume();
    return _Wanted(
      volume >= 1 ? 'ring_${tone.name}' : 'ring_${tone.name}_${(volume * 100).round()}',
      // Loudness is heard as a power of the signal: half the way sounds half as loud
      () => CallToneGenerator.atVolume(CallToneGenerator.ringToneWav(tone), volume * volume),
      loop: loop,
      device: device,
    );
  }

  /// Counts the asks for the ringer, the preview and the test tone, each on
  /// its own: one stopped while its output was looked up does not start
  /// after.
  final Map<String, int> _asks = {};

  /// The id of the speaker [on] for the system's player, which can name it
  /// otherwise than the call engine; null is the default.
  Future<String?> _speakerId(CallDevice? on) async => on == null
      ? null
      : findDevice(forCalls([for (final d in await _player.devices()) CallDevice(d.id, d.name)]), on)?.id;

  /// [kind] with [tone] on the output [on], once it is known.
  Future<void> _wantOn(String kind, FutureOr<String?> on, _Wanted Function(String? device) tone) async {
    final ask = _asks[kind] = (_asks[kind] ?? 0) + 1;
    final device = await on;
    if (ask != _asks[kind]) return;
    await _want(kind, tone(device));
  }

  Future<void> _stopOn(String kind) {
    _asks[kind] = (_asks[kind] ?? 0) + 1;
    return _unwant(kind);
  }

  final Future<Directory> Function() _folder;
  Directory? _dir;
  final Map<String, String> _files = {};
  String? _playing;

  Future<String> _file(String key, Uint8List Function() build) async {
    final known = _files[key];
    if (known != null && File(known).existsSync()) return known;
    final dir = _dir ??= await _folder();
    final file = File('${dir.path}${Platform.pathSeparator}$key.wav');
    await file.writeAsBytes(build(), flush: true);
    return _files[key] = file.path;
  }

  // Counts plays and stops, so a stop that comes while the tone's file is
  // still being written wins over the play it overtook.
  int _generation = 0;

  /// The tones wanted now, by kind; one plays at a time, the one first in
  /// [_order]. A call's ringing goes over everything, the call-waiting tone
  /// over ring-back, and Settings' preview and test tone only when no call
  /// tone is wanted; a call tone that comes ends them.
  final Map<String, _Wanted> _wanted = {};
  static const _order = ['ring', 'call_waiting', 'ringback', 'preview', 'test'];

  Future<void> _want(String kind, _Wanted tone) async {
    if (kind == 'ring' || kind == 'call_waiting' || kind == 'ringback') {
      _wanted.remove('preview');
      _wanted.remove('test');
    } else if (_wanted.keys.any((k) => _order.indexOf(k) < _order.indexOf('preview'))) {
      // A call's tone plays: no preview over it.
      return;
    } else {
      // One sound of Settings at a time: one that played out stays wanted until it is stopped
      _wanted.remove('preview');
      _wanted.remove('test');
    }
    _wanted[kind] = tone;
    // A tone played once starts again when asked again.
    if (!tone.loop) _playing = null;
    await _apply();
  }

  Future<void> _unwant(String kind) async {
    if (_wanted.remove(kind) == null) return;
    await _apply();
  }

  Future<void> _apply() async {
    final kind = _order.where(_wanted.containsKey).firstOrNull;
    final tone = kind == null ? null : _wanted[kind];
    if (tone == null) {
      if (_playing == null) return;
      _playing = null;
      _generation++;
      await _player.stop();
      return;
    }
    // The kind too: the preview and a call's ringing can be the same tone.
    final what = '$kind:${tone.key}';
    if (_playing == what) return;
    _playing = what;
    final generation = ++_generation;
    final path = await _file(tone.key, tone.build);
    if (generation != _generation) return;
    await _player.play(path, loop: tone.loop, device: tone.device);
  }

  /// What plays now, as `kind:key` (`ring:ring_chord`).
  @visibleForTesting
  String? get playing => _playing;

  @override
  Future<void> playRingback() => _wantOn(
    'ringback',
    _speakerId(_speaker()),
    (device) => _Wanted('ringback', CallToneGenerator.ringbackWav, loop: true, device: device),
  );

  @override
  Future<void> stopRingback() => _stopOn('ringback');

  // The phones' system plays the busy and ended tones; the call engine's
  // audio carries what the phone system sends meanwhile.
  @override
  Future<void> playEndTone(EndTone tone) async {}

  @override
  Future<void> stopEndTone() async {}

  @override
  Future<void> playRingtone(RingToneChoice tone, {bool loop = true}) =>
      _wantOn('ring', _ringDevice(), (device) => _ringTone(tone, device, loop: loop));

  @override
  Future<void> stopRingtone() => _stopOn('ring');

  @override
  Future<void> playRingtonePreview(RingToneChoice tone) =>
      _wantOn('preview', _ringDevice(), (device) => _ringTone(tone, device, loop: false));

  @override
  Future<void> stopRingtonePreview() => _stopOn('preview');

  @override
  Future<void> playCallWaiting({bool once = false}) => _wantOn(
    'call_waiting',
    _speakerId(_speaker()),
    (device) => _Wanted('call_waiting', CallToneGenerator.callWaitingWav, loop: !once, device: device),
  );

  @override
  Future<void> stopCallWaiting() => _stopOn('call_waiting');

  @override
  Future<void> playTestTone({CallDevice? on}) => _wantOn(
    'test',
    _speakerId(on),
    (device) => _Wanted('test_tone', CallToneGenerator.testToneWav, loop: false, device: device),
  );

  @override
  Future<void> stopTestTone() => _stopOn('test');

  @override
  Future<void> dispose() async {
    _wanted.clear();
    _playing = null;
    _generation++;
    await _player.stop();
    try {
      await _dir?.delete(recursive: true);
    } on FileSystemException {
      // Left for the system to clear.
    }
  }
}

/// A tone to play: its file's key and content, looped or once, on which
/// output (null: the system's own).
class _Wanted {
  const _Wanted(this.key, this.build, {required this.loop, this.device});

  final String key;
  final Uint8List Function() build;
  final bool loop;
  final String? device;
}
