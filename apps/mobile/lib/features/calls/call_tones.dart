import 'dart:async';
import 'dart:io';
import 'dart:math' as math;
import 'dart:typed_data';

import 'package:just_audio/just_audio.dart';
import 'package:telecom/telecom.dart' as tc;

import '../settings/call_audio_service.dart';
import 'call_devices.dart';

/// Synthesizes PCM16 WAV tones for ringback, ringtones and speaker test without
/// shipping binary audio assets.
class CallToneGenerator {
  const CallToneGenerator._();

  static const int sampleRate = 16000;

  /// German standard ringback tone: 425 Hz, 1.0 s on, 4.0 s off (loops cleanly).
  static Uint8List ringbackWav() {
    const totalMs = 5000;
    return _buildWav(totalMs, (t) {
      if (t >= 1.0) return 0.0;
      final env = _edgeEnvelope(t, 1.0, fade: 0.015);
      return 0.28 * env * math.sin(2 * math.pi * 425.0 * t);
    });
  }

  /// German call-waiting tone, quiet under the call: 425 Hz, 0.2 s on,
  /// 0.2 s off, 0.2 s on, then 5 s off (loops cleanly).
  static Uint8List callWaitingWav() {
    const totalMs = 5600;
    return _buildWav(totalMs, (t) {
      final second = t - 0.4;
      final double local;
      if (t < 0.2) {
        local = t;
      } else if (second >= 0 && second < 0.2) {
        local = second;
      } else {
        return 0.0;
      }
      return 0.12 * _edgeEnvelope(local, 0.2, fade: 0.01) * math.sin(2 * math.pi * 425.0 * local);
    });
  }

  /// Speaker test tone: pleasant two-note chime (523.25 Hz -> 659.25 Hz).
  static Uint8List testToneWav() {
    const totalMs = 900;
    return _buildWav(totalMs, (t) {
      if (t < 0.35) {
        final env = _edgeEnvelope(t, 0.35, fade: 0.02);
        return 0.32 * env * math.sin(2 * math.pi * 523.25 * t);
      }
      if (t >= 0.40 && t < 0.85) {
        final local = t - 0.40;
        final env = _edgeEnvelope(local, 0.45, fade: 0.02);
        return 0.32 * env * math.sin(2 * math.pi * 659.25 * local);
      }
      return 0.0;
    });
  }

  /// The [wav] of this class at [volume], 0 to 1.
  static Uint8List atVolume(Uint8List wav, double volume) {
    if (volume >= 1) return wav;
    final out = Uint8List.fromList(wav);
    final samples = ByteData.sublistView(out, 44);
    for (var i = 0; i < samples.lengthInBytes; i += 2) {
      samples.setInt16(i, (samples.getInt16(i, Endian.little) * volume).round(), Endian.little);
    }
    return out;
  }

  /// Synthesizes one of NeoPBX's ring tones (`chord`, `classic`, `bright`, `soft`,
  /// or a gentle fallback for `system`).
  static Uint8List ringToneWav(RingToneChoice choice) => switch (choice) {
    RingToneChoice.chord => _buildWav(2600, (t) {
      if (t >= 1.1) return 0.0;
      final env = _edgeEnvelope(t, 1.1, fade: 0.03) * math.exp(-t * 1.4);
      final s =
          math.sin(2 * math.pi * 523.25 * t) +
          0.7 * math.sin(2 * math.pi * 659.25 * t) +
          0.6 * math.sin(2 * math.pi * 783.99 * t);
      return 0.18 * env * s;
    }),
    RingToneChoice.classic => _buildWav(3000, (t) {
      final inFirst = t < 0.4;
      final inSecond = t >= 0.6 && t < 1.0;
      if (!inFirst && !inSecond) return 0.0;
      final local = inFirst ? t : t - 0.6;
      final env = _edgeEnvelope(local, 0.4, fade: 0.01);
      final mod = 0.5 + 0.5 * math.sin(2 * math.pi * 20.0 * local);
      return 0.28 * env * mod * (math.sin(2 * math.pi * 440.0 * t) + math.sin(2 * math.pi * 480.0 * t)) * 0.5;
    }),
    RingToneChoice.bright => _buildWav(2400, (t) {
      const notes = [659.25, 783.99, 987.77, 1318.51];
      const step = 0.16;
      final idx = (t / step).floor();
      if (idx >= notes.length) return 0.0;
      final local = t - idx * step;
      final env = _edgeEnvelope(local, step, fade: 0.015) * math.exp(-local * 4.0);
      return 0.28 * env * math.sin(2 * math.pi * notes[idx] * local);
    }),
    RingToneChoice.soft => _buildWav(3000, (t) {
      if (t >= 1.2) return 0.0;
      final env = _edgeEnvelope(t, 1.2, fade: 0.08);
      final s = math.sin(2 * math.pi * 392.0 * t) + 0.5 * math.sin(2 * math.pi * 587.33 * t);
      return 0.18 * env * s;
    }),
    RingToneChoice.system => ringToneWav(RingToneChoice.chord),
  };

  static double _edgeEnvelope(double t, double duration, {double fade = 0.01}) {
    if (t < 0 || t > duration) return 0.0;
    if (t < fade) return t / fade;
    if (t > duration - fade) return (duration - t) / fade;
    return 1.0;
  }

  static Uint8List _buildWav(int durationMs, double Function(double seconds) sampleAt) {
    final frames = (sampleRate * durationMs) ~/ 1000;
    final dataBytes = frames * 2;
    final bytes = ByteData(44 + dataBytes);

    void writeAscii(int offset, String s) {
      for (var i = 0; i < s.length; i++) {
        bytes.setUint8(offset + i, s.codeUnitAt(i));
      }
    }

    writeAscii(0, 'RIFF');
    bytes.setUint32(4, 36 + dataBytes, Endian.little);
    writeAscii(8, 'WAVE');
    writeAscii(12, 'fmt ');
    bytes.setUint32(16, 16, Endian.little);
    bytes.setUint16(20, 1, Endian.little); // PCM
    bytes.setUint16(22, 1, Endian.little); // mono
    bytes.setUint32(24, sampleRate, Endian.little);
    bytes.setUint32(28, sampleRate * 2, Endian.little);
    bytes.setUint16(32, 2, Endian.little);
    bytes.setUint16(34, 16, Endian.little);
    writeAscii(36, 'data');
    bytes.setUint32(40, dataBytes, Endian.little);

    for (var i = 0; i < frames; i++) {
      final v = sampleAt(i / sampleRate).clamp(-1.0, 1.0);
      bytes.setInt16(44 + i * 2, (v * 32767).round(), Endian.little);
    }
    return bytes.buffer.asUint8List();
  }
}

/// How a call ended, as a tone: the far side was busy, or the call ended.
enum EndTone { busy, ended }

/// Writes [choice] as a WAV file the phone's ringer can play and returns its
/// path.
/// The file of [choice] in the iPhone app's bundle, which CallKit rings
/// with (`ios/Runner/neopbx_ring_*.wav`, written from [CallToneGenerator]
/// by `test/features/calls/ring_tone_files_test.dart`), or null for the
/// phone's own ring tone (#796).
String? ringToneSoundFile(RingToneChoice choice) =>
    choice == RingToneChoice.system ? null : 'neopbx_ring_${choice.name}.wav';

typedef RingToneFileWriter = Future<String> Function(RingToneChoice choice);

/// Writes the synthesized ring tone to the app's temporary folder. Only Android
/// uses it (written again whenever the setting is applied, so a cleared cache
/// does no harm).
Future<String> writeRingToneFile(RingToneChoice choice) async {
  final dir = Directory('${Directory.systemTemp.path}/neopbx-ring');
  await dir.create(recursive: true);
  final file = File('${dir.path}/${choice.name}.wav');
  await file.writeAsBytes(CallToneGenerator.ringToneWav(choice), flush: true);
  return file.path;
}

/// Plays ringback, in-app ringtone and speaker test tones.
abstract interface class CallTonePlayer {
  Future<void> playRingback();
  Future<void> stopRingback();

  /// Plays the busy or call-ended tone in the call's audio.
  Future<void> playEndTone(EndTone tone);
  Future<void> stopEndTone();
  Future<void> playRingtone(RingToneChoice tone, {bool loop = true});
  Future<void> stopRingtone();

  /// The ring tone of Settings, once, as a preview: never over or in place
  /// of a call's ringing, and stopping it stops only the preview.
  Future<void> playRingtonePreview(RingToneChoice tone);
  Future<void> stopRingtonePreview();

  /// The call-waiting tone while a second call rings during a call, where
  /// no call system plays one (a computer). [once]: a single time, as beside
  /// an emergency call.
  Future<void> playCallWaiting({bool once = false});
  Future<void> stopCallWaiting();

  /// The test tone, on the speaker [on]; null is the system's default.
  Future<void> playTestTone({CallDevice? on});
  Future<void> stopTestTone();
  Future<void> dispose();
}

/// Plays the tones of a call through the phone's call system where it can:
/// on Android on the call's own voice stream, so the tone comes out where the
/// call's audio does, at the call's volume. A player on the media stream is
/// silent there once Telecom holds the call's audio focus. Elsewhere (iOS)
/// it falls back to [fallback].
class TelecomCallTonePlayer implements CallTonePlayer {
  TelecomCallTonePlayer({required this._telecom, required this._fallback, this.systemPlaysCallWaiting = true});

  /// Whether the phone's call system plays the call-waiting tone; a
  /// computer has none, and [_fallback] plays it there (#1289).
  final bool systemPlaysCallWaiting;

  final tc.Telecom _telecom;
  final CallTonePlayer _fallback;
  tc.CallTone? _playing;
  int _seq = 0;

  Future<bool> _play(tc.CallTone tone) async {
    final token = ++_seq;
    _playing = tone;
    try {
      final played = await _telecom.playCallTone(tone);
      if (token != _seq || _playing != tone) {
        if (played) {
          try {
            await _telecom.stopCallTone();
          } on Object {
            // Hosts without the telecom plugin.
          }
        }
        return true;
      }
      if (!played) {
        _playing = null;
      }
      return played;
    } on Object {
      if (token == _seq && _playing == tone) {
        _playing = null;
      }
      return false;
    }
  }

  Future<void> _stop(Set<tc.CallTone> tones) async {
    final playing = _playing;
    if (playing == null || !tones.contains(playing)) return;
    ++_seq;
    _playing = null;
    try {
      await _telecom.stopCallTone();
    } on Object {
      // Hosts without the telecom plugin.
    }
  }

  @override
  Future<void> playRingback() async {
    if (_playing == tc.CallTone.ringback) return;
    if (!await _play(tc.CallTone.ringback)) await _fallback.playRingback();
  }

  @override
  Future<void> stopRingback() async {
    await _stop({tc.CallTone.ringback});
    await _fallback.stopRingback();
  }

  @override
  Future<void> playEndTone(EndTone tone) async {
    final native = switch (tone) {
      EndTone.busy => tc.CallTone.busy,
      EndTone.ended => tc.CallTone.ended,
    };
    if (!await _play(native)) await _fallback.playEndTone(tone);
  }

  @override
  Future<void> stopEndTone() async {
    await _stop({tc.CallTone.busy, tc.CallTone.ended});
    await _fallback.stopEndTone();
  }

  @override
  Future<void> playRingtone(RingToneChoice tone, {bool loop = true}) => _fallback.playRingtone(tone, loop: loop);

  @override
  Future<void> stopRingtone() => _fallback.stopRingtone();

  @override
  Future<void> playRingtonePreview(RingToneChoice tone) => _fallback.playRingtonePreview(tone);

  @override
  Future<void> stopRingtonePreview() => _fallback.stopRingtonePreview();

  // A phone's call system plays the call-waiting tone itself; a computer's
  // player does.
  @override
  Future<void> playCallWaiting({bool once = false}) async {
    if (!systemPlaysCallWaiting) await _fallback.playCallWaiting(once: once);
  }

  @override
  Future<void> stopCallWaiting() async {
    if (!systemPlaysCallWaiting) await _fallback.stopCallWaiting();
  }

  @override
  Future<void> playTestTone({CallDevice? on}) => _fallback.playTestTone(on: on);

  @override
  Future<void> stopTestTone() => _fallback.stopTestTone();

  @override
  Future<void> dispose() async {
    await _stop(tc.CallTone.values.toSet());
    await _fallback.dispose();
  }
}

/// Production [CallTonePlayer] backed by `just_audio` playing synthesized WAVs.
class JustAudioCallTonePlayer implements CallTonePlayer {
  JustAudioCallTonePlayer({AudioPlayer Function()? createPlayer, AudioPlayer Function()? createInCallPlayer})
    : _createPlayer = createPlayer ?? AudioPlayer.new,
      _createInCallPlayer =
          createInCallPlayer ??
          (() => AudioPlayer(
            handleAudioSessionActivation: false,
            handleInterruptions: false,
            androidApplyAudioAttributes: false,
          ));

  final AudioPlayer Function() _createPlayer;
  final AudioPlayer Function() _createInCallPlayer;
  AudioPlayer? _ringbackPlayer;
  AudioPlayer? _ringtonePlayer;
  AudioPlayer? _previewPlayer;
  bool _ringing = false;
  int _previewAsks = 0;
  AudioPlayer? _testPlayer;
  AudioPlayer? _waitingPlayer;
  final Map<String, File> _tempFiles = <String, File>{};
  bool _disposed = false;

  Future<File> _wavFile(String key, Uint8List Function() build) async {
    final existing = _tempFiles[key];
    if (existing != null && existing.existsSync()) return existing;
    final dir = await Directory.systemTemp.createTemp('neopbx-tone-');
    final file = File('${dir.path}/$key.wav');
    await file.writeAsBytes(build(), flush: true);
    _tempFiles[key] = file;
    return file;
  }

  @override
  Future<void> playRingback() async {
    if (_disposed) return;
    try {
      final player = _ringbackPlayer ??= _createInCallPlayer();
      final file = await _wavFile('ringback', CallToneGenerator.ringbackWav);
      await player.setFilePath(file.path);
      await player.setLoopMode(LoopMode.one);
      unawaited(player.play());
    } on Object {
      // Non-audio test hosts ignore playback errors.
    }
  }

  @override
  Future<void> stopRingback() async {
    try {
      await _ringbackPlayer?.stop();
    } on Object {
      // Ignore stop errors.
    }
  }

  // Busy and call-ended tones come from the phone's call system only.
  @override
  Future<void> playEndTone(EndTone tone) async {}

  @override
  Future<void> stopEndTone() async {}

  @override
  Future<void> playRingtone(RingToneChoice tone, {bool loop = true}) async {
    if (_disposed) return;
    _ringing = true;
    // A call rings: the preview gives way.
    await stopRingtonePreview();
    try {
      final player = _ringtonePlayer ??= _createPlayer();
      final file = await _wavFile('ring_${tone.name}', () => CallToneGenerator.ringToneWav(tone));
      await player.setFilePath(file.path);
      await player.setLoopMode(loop ? LoopMode.one : LoopMode.off);
      unawaited(player.play());
    } on Object {
      // Non-audio hosts ignore playback errors.
    }
  }

  @override
  Future<void> stopRingtone() async {
    _ringing = false;
    try {
      await _ringtonePlayer?.stop();
    } on Object {
      // Ignore stop errors.
    }
  }

  @override
  Future<void> playRingtonePreview(RingToneChoice tone) async {
    if (_disposed || _ringing) return;
    final ask = ++_previewAsks;
    try {
      final player = _previewPlayer ??= _createPlayer();
      final file = await _wavFile('ring_${tone.name}', () => CallToneGenerator.ringToneWav(tone));
      // A call that rang, or a stop, while the file was made wins.
      if (_disposed || _ringing || ask != _previewAsks) return;
      await player.setFilePath(file.path);
      if (_disposed || _ringing || ask != _previewAsks) return;
      await player.setLoopMode(LoopMode.off);
      unawaited(player.play());
    } on Object {
      // Non-audio hosts ignore playback errors.
    }
  }

  @override
  Future<void> stopRingtonePreview() async {
    _previewAsks++;
    try {
      await _previewPlayer?.stop();
    } on Object {
      // Ignore stop errors.
    }
  }

  @override
  Future<void> playCallWaiting({bool once = false}) async {
    if (_disposed) return;
    try {
      final player = _waitingPlayer ??= _createInCallPlayer();
      final file = await _wavFile('call_waiting', CallToneGenerator.callWaitingWav);
      await player.setFilePath(file.path);
      await player.setLoopMode(once ? LoopMode.off : LoopMode.one);
      unawaited(player.play());
    } on Object {
      // Non-audio hosts ignore playback errors.
    }
  }

  @override
  Future<void> stopCallWaiting() async {
    try {
      await _waitingPlayer?.stop();
    } on Object {
      // Ignore stop errors.
    }
  }

  @override
  Future<void> playTestTone({CallDevice? on}) async {
    if (_disposed) return;
    try {
      final player = _testPlayer ??= _createPlayer();
      final file = await _wavFile('test_tone', CallToneGenerator.testToneWav);
      await player.setFilePath(file.path);
      await player.setLoopMode(LoopMode.off);
      unawaited(player.play());
    } on Object {
      // Non-audio hosts ignore playback errors.
    }
  }

  @override
  Future<void> stopTestTone() async {
    try {
      await _testPlayer?.stop();
    } on Object {
      // Ignore stop errors.
    }
  }

  @override
  Future<void> dispose() async {
    if (_disposed) return;
    _disposed = true;
    await _ringbackPlayer?.dispose();
    await _ringtonePlayer?.dispose();
    await _previewPlayer?.dispose();
    await _testPlayer?.dispose();
    await _waitingPlayer?.dispose();
    _waitingPlayer = null;
    _ringbackPlayer = null;
    _ringtonePlayer = null;
    _previewPlayer = null;
    _testPlayer = null;
    for (final f in _tempFiles.values) {
      try {
        final parent = f.parent;
        if (parent.existsSync()) await parent.delete(recursive: true);
      } on Object {
        // Best-effort temp cleanup.
      }
    }
    _tempFiles.clear();
  }
}

/// Deterministic [CallTonePlayer] fake for unit and widget tests.
class FakeCallTonePlayer implements CallTonePlayer {
  bool ringbackPlaying = false;
  EndTone? endTonePlaying;
  final List<EndTone> endTones = <EndTone>[];
  RingToneChoice? ringtonePlaying;
  bool testTonePlaying = false;
  bool callWaitingPlaying = false;
  bool callWaitingOnce = false;
  int callWaitingStarts = 0;
  int ringbackStarts = 0;
  int ringtoneStarts = 0;
  int testToneStarts = 0;

  @override
  Future<void> playRingback() async {
    ringbackPlaying = true;
    ringbackStarts++;
  }

  @override
  Future<void> stopRingback() async {
    ringbackPlaying = false;
  }

  @override
  Future<void> playEndTone(EndTone tone) async {
    endTonePlaying = tone;
    endTones.add(tone);
  }

  @override
  Future<void> stopEndTone() async {
    endTonePlaying = null;
  }

  @override
  Future<void> playRingtone(RingToneChoice tone, {bool loop = true}) async {
    ringtonePlaying = tone;
    ringtoneStarts++;
  }

  @override
  Future<void> stopRingtone() async {
    ringtonePlaying = null;
  }

  RingToneChoice? previewPlaying;

  @override
  Future<void> playRingtonePreview(RingToneChoice tone) async {
    previewPlaying = tone;
  }

  @override
  Future<void> stopRingtonePreview() async {
    previewPlaying = null;
  }

  @override
  Future<void> playCallWaiting({bool once = false}) async {
    callWaitingPlaying = true;
    callWaitingOnce = once;
    callWaitingStarts++;
  }

  @override
  Future<void> stopCallWaiting() async {
    callWaitingPlaying = false;
  }

  @override
  Future<void> playTestTone({CallDevice? on}) async {
    testTonePlaying = true;
    testToneStarts++;
  }

  @override
  Future<void> stopTestTone() async {
    testTonePlaying = false;
  }

  @override
  Future<void> dispose() async {
    ringbackPlaying = false;
    ringtonePlaying = null;
    testTonePlaying = false;
  }
}
