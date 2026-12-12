import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart';

import '../calls/call_tones.dart';
import '../settings/call_audio_service.dart';

/// An output the system can play a sound on: [id] is what its player
/// takes, [name] what a person reads.
@immutable
class SoundDevice {
  const SoundDevice(this.id, this.name);

  final String id;
  final String name;

  @override
  bool operator ==(Object other) => other is SoundDevice && other.id == id && other.name == name;

  @override
  int get hashCode => Object.hash(id, name);

  @override
  String toString() => '$id ($name)';
}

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
}

/// Windows: `PlaySound` in the runner (`windows/runner/desktop_sound.cpp`).
class WindowsSoundPlayer implements SoundPlayer {
  const WindowsSoundPlayer([MethodChannel? channel]) : _channel = channel ?? defaultChannel;

  static const defaultChannel = MethodChannel('org.neopbx.app/desktop_sound');
  final MethodChannel _channel;

  @override
  Future<void> play(String path, {required bool loop, String? device}) async {
    try {
      await _channel.invokeMethod<void>('play', {'path': path, 'loop': loop, 'device': ?device});
    } on MissingPluginException {
      // A host without the runner: silent.
    }
  }

  /// The outputs `waveOut` knows, by name (an index changes when a device
  /// comes or goes; the runner finds the name again when it plays).
  @override
  Future<List<SoundDevice>> devices() async {
    try {
      final names = await _channel.invokeListMethod<String>('devices') ?? const [];
      return [for (final n in names) SoundDevice(n, n)];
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

  /// The player's own way of naming the output: PulseAudio's sink name for
  /// paplay and pw-play; aplay speaks ALSA, so it plays on the default.
  static List<String> deviceArguments(String player, String? device) => device == null
      ? const []
      : switch (player) {
          'paplay' => ['--device=$device'],
          'pw-play' => ['--target=$device'],
          _ => const [],
        };

  Future<Process?> _launch(String path, String? device) async {
    final known = _found;
    for (final p in known != null ? [known] : players) {
      try {
        final process = await _start(p, [...deviceArguments(p, device), path]);
        _found = p;
        return process;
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
    Future<void> once() async {
      final process = await _launch(path, on);
      if (process == null || generation != _generation) {
        process?.kill();
        return;
      }
      _process = process;
      unawaited(process.stdout.drain<void>());
      unawaited(process.stderr.drain<void>());
      final code = await process.exitCode;
      if (generation != _generation) return;
      if (code != 0 && on != null) {
        // The device is gone (unplugged, renamed): the system's own output.
        on = null;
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
  DesktopTonePlayer(this._player, {Future<Directory> Function()? folder, String? Function()? ringDevice})
    : _folder = folder ?? (() => Directory.systemTemp.createTemp('neopbx-tones-')),
      _ringDevice = ringDevice ?? (() => null);

  final SoundPlayer _player;

  /// The output the ringer and the test tone play on (#1291); ring-back and
  /// the call-waiting tone belong to the call and play where it plays.
  final String? Function() _ringDevice;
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

  Future<void> _play(String key, Uint8List Function() build, {required bool loop, String? device}) async {
    _playing = key;
    final generation = ++_generation;
    final path = await _file(key, build);
    if (generation != _generation) return;
    await _player.play(path, loop: loop, device: device);
  }

  Future<void> _stop(bool Function(String key) which) async {
    final playing = _playing;
    if (playing == null || !which(playing)) return;
    _playing = null;
    _generation++;
    await _player.stop();
  }

  @visibleForTesting
  String? get playing => _playing;

  @override
  Future<void> playRingback() => _play('ringback', CallToneGenerator.ringbackWav, loop: true);

  @override
  Future<void> stopRingback() => _stop((k) => k == 'ringback');

  // The phones' system plays the busy and ended tones; the call engine's
  // audio carries what the phone system sends meanwhile.
  @override
  Future<void> playEndTone(EndTone tone) async {}

  @override
  Future<void> stopEndTone() async {}

  @override
  Future<void> playRingtone(RingToneChoice tone, {bool loop = true}) =>
      _play('ring_${tone.name}', () => CallToneGenerator.ringToneWav(tone), loop: loop, device: _ringDevice());

  @override
  Future<void> stopRingtone() => _stop((k) => k.startsWith('ring_'));

  @override
  Future<void> playCallWaiting() => _play('call_waiting', CallToneGenerator.callWaitingWav, loop: true);

  @override
  Future<void> stopCallWaiting() => _stop((k) => k == 'call_waiting');

  @override
  Future<void> playTestTone() => _play('test_tone', CallToneGenerator.testToneWav, loop: false, device: _ringDevice());

  @override
  Future<void> stopTestTone() => _stop((k) => k == 'test_tone');

  @override
  Future<void> dispose() async {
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
