import 'dart:async';
import 'dart:io';
import 'dart:isolate';
import 'dart:typed_data';

import 'package:flutter/services.dart';

import 'time_stretch.dart';

/// Plays 16-bit PCM from memory on the computer's own output.
abstract interface class PcmOutput {
  /// Plays [pcm] once from its start; stops what played before.
  Future<void> start(Uint8List pcm, {required int sampleRate, required int channels});

  Future<void> stop();
}

/// Windows (`windows/runner/desktop_sound.cpp`, waveOut) and macOS
/// (`DesktopSoundPlugin` in `macos/Runner/AppDelegate.swift`), beside the
/// ring, which it neither stops nor replaces.
class ChannelPcmOutput implements PcmOutput {
  const ChannelPcmOutput([this._channel = const MethodChannel('org.neopbx.app/desktop_sound')]);

  final MethodChannel _channel;

  @override
  Future<void> start(Uint8List pcm, {required int sampleRate, required int channels}) =>
      _channel.invokeMethod<void>('playPcm', {'pcm': pcm, 'rate': sampleRate, 'channels': channels});

  @override
  Future<void> stop() => _channel.invokeMethod<void>('stopPcm');
}

/// Linux: PulseAudio's, PipeWire's or ALSA's player, the first that plays,
/// fed through its standard input, so no file holds the audio.
class LinuxPcmOutput implements PcmOutput {
  LinuxPcmOutput({this._start = Process.start, this.settle = const Duration(milliseconds: 200)});

  final Future<Process> Function(String executable, List<String> arguments) _start;

  /// How long a player may take to say that it cannot play here.
  final Duration settle;
  Process? _process;

  /// Counts every start and stop: a start that is still looking for its
  /// player when it is stopped plays nothing.
  int _turn = 0;

  static List<(String, List<String>)> players(int rate, int channels) => [
    ('paplay', ['--latency-msec=100', '--raw', '--format=s16le', '--rate=$rate', '--channels=$channels']),
    ('pw-cat', ['--playback', '--raw', '--format=s16', '--rate=$rate', '--channels=$channels', '-']),
    ('aplay', ['-q', '-t', 'raw', '-f', 'S16_LE', '-r', '$rate', '-c', '$channels', '-']),
  ];

  @override
  Future<void> start(Uint8List pcm, {required int sampleRate, required int channels}) async {
    await stop();
    final turn = _turn;
    for (final (program, arguments) in players(sampleRate, channels)) {
      final Process process;
      try {
        process = await _start(program, arguments);
      } on ProcessException {
        if (turn != _turn) return;
        continue; // Not installed.
      }
      unawaited(process.stdout.drain<void>());
      unawaited(process.stderr.drain<void>());
      // The player ends before it read everything when it is stopped.
      unawaited(process.stdin.done.catchError((Object _) {}));
      if (turn != _turn) {
        process.kill();
        return;
      }
      _process = process;
      process.stdin.add(pcm);
      unawaited(process.stdin.close().catchError((Object _) {}));
      final code = await process.exitCode.then<int?>((c) => c).timeout(settle, onTimeout: () => null);
      if (code == null || code == 0 || turn != _turn) return;
    }
    _process = null;
    throw PlatformException(code: 'audio_unavailable');
  }

  @override
  Future<void> stop() async {
    _turn++;
    _process?.kill();
    _process = null;
  }
}

/// The computers' side of the channels that play a call recording or a
/// voicemail, which Android (`RecordingAudio.kt`) and iOS
/// (`AppDelegate.swift`) answer natively: the same calls, answered here with
/// the audio kept in memory only and played through a [PcmOutput].
class DesktopAudioChannel extends MethodChannel {
  DesktopAudioChannel(super.name, {PcmOutput? output, DateTime Function()? now})
    : _output = output ?? (Platform.isLinux ? LinuxPcmOutput() : const ChannelPcmOutput()),
      _now = now ?? DateTime.now;

  final PcmOutput _output;
  final DateTime Function() _now;
  _Wav? _wav;
  Duration _at = Duration.zero;

  /// When the sound started at [_at]; null while nothing plays. Set before
  /// the output answers, so a stop meanwhile reaches it.
  DateTime? _since;
  double _speed = 1;

  Duration get _length => _wav?.length ?? Duration.zero;

  Duration get _position {
    final since = _since;
    if (since == null) return _at;
    final at = _at + _now().difference(since) * _speed;
    return at < _length ? at : _length;
  }

  @override
  Future<T?> invokeMethod<T>(String method, [dynamic arguments]) async {
    final args = arguments is Map ? arguments : const <Object?, Object?>{};
    return await _handle(method, args) as T?;
  }

  Future<Object?> _handle(String method, Map<Object?, Object?> args) async {
    switch (method) {
      case 'load':
        await _clear();
        _wav = _Wav.parse(args['bytes']! as Uint8List);
        return <Object?, Object?>{'durationMs': _length.inMilliseconds};
      case 'play':
        final at = _position;
        await _halt();
        _at = at < _length ? at : Duration.zero;
        await _play();
      case 'pause':
        final at = _position;
        await _halt();
        _at = at;
      case 'seek':
        final playing = _since != null && _position < _length;
        await _halt();
        _at = Duration(milliseconds: (args['positionMs']! as num).toInt());
        if (playing) await _play();
      case 'setSpeed':
        final playing = _since != null && _position < _length;
        final at = _position;
        await _halt();
        _at = at;
        _speed = (args['speed']! as num).toDouble();
        if (playing) await _play();
      case 'position':
        final at = _position;
        return <Object?, Object?>{
          'positionMs': at.inMilliseconds,
          'durationMs': _length.inMilliseconds,
          'playing': _since != null && at < _length,
        };
      case 'stop':
        await _clear();
      // A computer has one output here: no earpiece to choose.
      case 'setRoute':
        break;
      default:
        throw MissingPluginException('$name has no $method');
    }
    return null;
  }

  Future<void> _play() async {
    final wav = _wav;
    if (wav == null) throw PlatformException(code: 'not_loaded');
    var since = _since = _now();
    try {
      final (rate, channels, speed) = (wav.sampleRate, wav.channels, _speed);
      var pcm = wav.from(_at);
      if (speed != 1) {
        // The system players know no speed: the samples get shorter and keep
        // their pitch. A long message takes a moment, so not in the window's
        // own isolate; the clock starts when it is done.
        pcm = await _stretched(pcm, rate, channels, speed);
        if (!identical(_since, since)) return;
        since = _since = _now();
      }
      await _output.start(pcm, sampleRate: rate, channels: channels);
    } on Object {
      if (identical(_since, since)) _since = null;
      rethrow;
    }
  }

  /// Static, so that nothing of the player goes to the other isolate.
  static Future<Uint8List> _stretched(Uint8List pcm, int rate, int channels, double speed) =>
      Isolate.run(() => stretchPcm(pcm, sampleRate: rate, channels: channels, speed: speed));

  Future<void> _clear() async {
    await _halt();
    final pcm = _wav?.pcm;
    if (pcm != null) pcm.fillRange(0, pcm.length, 0);
    _wav = null;
    _at = Duration.zero;
  }

  Future<void> _halt() async {
    if (_since == null) return;
    _since = null;
    await _output.stop();
  }
}

/// The samples of a 16-bit PCM WAV file, the only kind the server sends.
class _Wav {
  const _Wav(this.pcm, this.sampleRate, this.channels);

  factory _Wav.parse(Uint8List bytes) {
    final data = ByteData.sublistView(bytes);
    String tag(int at) => String.fromCharCodes(bytes, at, at + 4);
    int? rate;
    var channels = 0;
    if (bytes.length > 12 && tag(0) == 'RIFF' && tag(8) == 'WAVE') {
      for (var at = 12; at + 8 <= bytes.length;) {
        final body = at + 8;
        final size = data.getUint32(at + 4, Endian.little).clamp(0, bytes.length - body);
        if (tag(at) == 'fmt ' && size >= 16) {
          final pcm16 = data.getUint16(body, Endian.little) == 1 && data.getUint16(body + 14, Endian.little) == 16;
          channels = data.getUint16(body + 2, Endian.little);
          // More than any recording has would overflow the system players
          if (pcm16 && channels > 0 && channels <= 8) rate = data.getUint32(body + 4, Endian.little);
        } else if (tag(at) == 'data' && rate != null && rate > 0 && rate <= 192000) {
          // A copy: the voicemail wipes the bytes it handed over once they are loaded
          return _Wav(bytes.sublist(body, body + size), rate, channels);
        }
        at = body + size + (size & 1);
      }
    }
    throw PlatformException(code: 'bad_audio');
  }

  final Uint8List pcm;
  final int sampleRate;
  final int channels;

  int get _frame => channels * 2;

  Duration get length => Duration(microseconds: pcm.length ~/ _frame * Duration.microsecondsPerSecond ~/ sampleRate);

  Uint8List from(Duration at) {
    final frame = at.inMicroseconds * sampleRate ~/ Duration.microsecondsPerSecond;
    return Uint8List.sublistView(pcm, (frame * _frame).clamp(0, pcm.length));
  }
}
