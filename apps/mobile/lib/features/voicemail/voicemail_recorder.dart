import 'dart:async';
import 'dart:math' as math;
import 'dart:typed_data';

import 'package:record/record.dart';

import 'wav_encoder.dart';

/// Maximum greeting recording length (matches NeoPBX's `media.MaxUploadDuration`).
const maxGreetingRecordingDuration = Duration(minutes: 10);

/// Microphone permission state when recording a greeting on the phone.
enum GreetingMicPermission { granted, denied }

/// Records a greeting directly from the phone's microphone as 16 kHz mono
/// 16-bit PCM WAV bytes in memory, with live input level metering.
abstract interface class VoicemailGreetingRecorder {
  /// Checks permission without showing a prompt.
  Future<GreetingMicPermission> checkPermission();

  /// Requests microphone permission from the OS.
  Future<GreetingMicPermission> requestPermission();

  /// Normalized microphone input level (`0.0` to `1.0`) while recording.
  Stream<double> get levelStream;

  /// A greeting is being recorded.
  bool get recording;

  /// Starts recording into memory.
  Future<void> start();

  /// Stops recording and returns the encoded RIFF WAV bytes.
  Future<Uint8List> stop();

  /// Aborts recording and discards captured audio.
  Future<void> cancel();

  Future<void> dispose();
}

/// Real recorder backed by the `record` package (`BSD-3-Clause`).
///
/// Captures 16-bit PCM at 16 kHz mono over `startStream` so no unencrypted
/// temporary files are written to storage, computes the live level meter from
/// incoming samples, and wraps the PCM stream with a standard WAV header on
/// [stop].
class RecordVoicemailGreetingRecorder implements VoicemailGreetingRecorder {
  RecordVoicemailGreetingRecorder([AudioRecorder? recorder]) : _recorder = recorder ?? AudioRecorder();

  final AudioRecorder _recorder;
  final _levelController = StreamController<double>.broadcast();
  final _pcmChunks = BytesBuilder(copy: false);
  StreamSubscription<Uint8List>? _pcmSub;
  bool _recording = false;
  Future<void> _last = Future<void>.value();

  // One step after the other: what comes while a start waits for the microphone finds it open and
  // can close it.
  Future<T> _inTurn<T>(Future<T> Function() step) {
    final done = _last.then((_) => step());
    _last = done.then<void>((_) {}, onError: (Object _) {});
    return done;
  }

  @override
  Future<GreetingMicPermission> checkPermission() async {
    try {
      final allowed = await _recorder.hasPermission(request: false);
      return allowed ? GreetingMicPermission.granted : GreetingMicPermission.denied;
    } on Object {
      return GreetingMicPermission.denied;
    }
  }

  @override
  Future<GreetingMicPermission> requestPermission() async {
    try {
      final allowed = await _recorder.hasPermission();
      return allowed ? GreetingMicPermission.granted : GreetingMicPermission.denied;
    } on Object {
      return GreetingMicPermission.denied;
    }
  }

  @override
  Stream<double> get levelStream => _levelController.stream;

  @override
  bool get recording => _recording;

  @override
  Future<void> start() => _inTurn(_start);

  Future<void> _start() async {
    if (_recording) return;
    _pcmChunks.clear();
    const config = RecordConfig(encoder: AudioEncoder.pcm16bits, sampleRate: greetingSampleRate, numChannels: 1);
    final stream = await _recorder.startStream(config);
    _recording = true;
    const maxPcmBytes = greetingSampleRate * 2 * 600; // 10 minutes
    _pcmSub = stream.listen((chunk) {
      if (_pcmChunks.length < maxPcmBytes) {
        _pcmChunks.add(chunk);
      }
      if (!_levelController.isClosed) {
        _levelController.add(pcm16Level(chunk));
      }
    });
  }

  @override
  Future<Uint8List> stop() => _inTurn(_stop);

  Future<Uint8List> _stop() async {
    if (!_recording) return Uint8List(0);
    _recording = false;
    await _pcmSub?.cancel();
    _pcmSub = null;
    try {
      await _recorder.stop();
    } on Object {
      // Stop may report no file path when streaming PCM; ignore.
    }
    if (!_levelController.isClosed) _levelController.add(0);
    final pcm = _pcmChunks.takeBytes();
    return encodePcm16Wav(pcm, sampleRate: greetingSampleRate, channels: 1);
  }

  @override
  Future<void> cancel() => _inTurn(_cancel);

  Future<void> _cancel() async {
    _recording = false;
    await _pcmSub?.cancel();
    _pcmSub = null;
    _pcmChunks.clear();
    try {
      await _recorder.cancel();
    } on Object {
      // Ignore if already stopped.
    }
    if (!_levelController.isClosed) _levelController.add(0);
  }

  @override
  Future<void> dispose() async {
    await cancel();
    await _recorder.dispose();
    await _levelController.close();
  }
}

/// Controllable fake recorder for widget and unit tests.
class FakeVoicemailGreetingRecorder implements VoicemailGreetingRecorder {
  FakeVoicemailGreetingRecorder({
    this.permission = GreetingMicPermission.granted,
    this.permissionAfterRequest,
    Uint8List? recordedWav,
  }) : _recordedWav = recordedWav ?? _sampleToneWav();

  GreetingMicPermission permission;
  GreetingMicPermission? permissionAfterRequest;
  final Uint8List _recordedWav;
  final _levelController = StreamController<double>.broadcast();

  bool isRecording = false;
  int startCount = 0;
  int stopCount = 0;
  int cancelCount = 0;

  static Uint8List _sampleToneWav() {
    // 1 second of 440 Hz tone at 16 kHz mono so NeoPBX's silence trimmer accepts it.
    const samples = greetingSampleRate;
    final pcm = Uint8List(samples * 2);
    final view = ByteData.sublistView(pcm);
    for (var i = 0; i < samples; i++) {
      final sample = (math.sin(2 * math.pi * 440 * i / greetingSampleRate) * 12000).round();
      view.setInt16(i * 2, sample, Endian.little);
    }
    return encodePcm16Wav(pcm, sampleRate: greetingSampleRate, channels: 1);
  }

  void emitLevel(double level) {
    if (!_levelController.isClosed) _levelController.add(level.clamp(0.0, 1.0));
  }

  @override
  Future<GreetingMicPermission> checkPermission() async => permission;

  @override
  Future<GreetingMicPermission> requestPermission() async {
    if (permissionAfterRequest != null) permission = permissionAfterRequest!;
    return permission;
  }

  @override
  Stream<double> get levelStream => _levelController.stream;

  @override
  bool get recording => isRecording;

  @override
  Future<void> start() async {
    if (permission != GreetingMicPermission.granted) {
      throw StateError('microphone permission denied');
    }
    isRecording = true;
    startCount++;
    emitLevel(0.45);
  }

  @override
  Future<Uint8List> stop() async {
    isRecording = false;
    stopCount++;
    emitLevel(0);
    return Uint8List.fromList(_recordedWav);
  }

  @override
  Future<void> cancel() async {
    isRecording = false;
    cancelCount++;
    emitLevel(0);
  }

  @override
  Future<void> dispose() => _levelController.close();
}
