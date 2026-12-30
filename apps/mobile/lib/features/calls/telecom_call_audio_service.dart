import 'dart:async';
import 'dart:typed_data';

import 'package:record/record.dart';
import 'package:telecom/telecom.dart' as tc;

import '../settings/call_audio_service.dart';
import '../voicemail/wav_encoder.dart';
import 'call_devices.dart';
import 'call_tones.dart';

/// Opens a live 16 kHz mono PCM16 microphone stream for level metering.
/// [on] is the chosen microphone, null for the system's default.
typedef MicPcmStreamOpener = Future<({Stream<Uint8List> stream, Future<void> Function() stop})> Function(
  CallDevice? on,
);

/// Production [CallAudioService] backed by [tc.Telecom] audio routes,
/// [CallTonePlayer] WAV tone synthesis and real microphone PCM level metering
/// via `record` (#730).
class TelecomCallAudioService implements CallAudioService {
  TelecomCallAudioService({required this._telecom, required this._tonePlayer, MicPcmStreamOpener? openMicStream})
    : _openMicStream = openMicStream ?? _defaultOpenMicStream;

  final tc.Telecom _telecom;
  final CallTonePlayer _tonePlayer;
  final MicPcmStreamOpener _openMicStream;

  StreamController<double>? _levelController;
  StreamSubscription<Uint8List>? _pcmSub;
  Future<void> Function()? _stopMic;

  // Counts every start and stop, so a microphone that opens after it was stopped is closed.
  int _micRun = 0;
  bool _disposed = false;

  static Future<({Stream<Uint8List> stream, Future<void> Function() stop})> _defaultOpenMicStream(
    CallDevice? on,
  ) async {
    final recorder = AudioRecorder();
    final inputs = on == null ? const <InputDevice>[] : await recorder.listInputDevices();
    // The call engine and the recorder can name a microphone differently
    final found = findDevice(forCalls([for (final d in inputs) CallDevice(d.id, d.label)]), on);
    final config = RecordConfig(
      encoder: AudioEncoder.pcm16bits,
      sampleRate: greetingSampleRate,
      numChannels: 1,
      device: inputs.where((d) => d.id == found?.id).firstOrNull,
    );
    final stream = await recorder.startStream(config);
    return (
      stream: stream,
      stop: () async {
        try {
          await recorder.stop();
        } on Object {
          // Ignore stop errors on PCM stream.
        }
        try {
          await recorder.dispose();
        } on Object {
          // Ignore dispose errors.
        }
      },
    );
  }

  @override
  Future<List<AudioRouteChoice>> availableRoutes() async {
    try {
      final routes = await _telecom.getAudioRoutes();
      final mapped = <AudioRouteChoice>{};
      for (final r in routes) {
        switch (r.type) {
          case tc.TelecomAudioRouteType.earpiece:
            mapped.add(AudioRouteChoice.earpiece);
          case tc.TelecomAudioRouteType.speaker:
            mapped.add(AudioRouteChoice.speaker);
          case tc.TelecomAudioRouteType.bluetooth || tc.TelecomAudioRouteType.car:
            mapped.add(AudioRouteChoice.bluetooth);
          case tc.TelecomAudioRouteType.wired || tc.TelecomAudioRouteType.unknown:
            mapped.add(AudioRouteChoice.earpiece);
        }
      }
      if (mapped.isNotEmpty) {
        return [
          if (mapped.contains(AudioRouteChoice.earpiece)) AudioRouteChoice.earpiece,
          if (mapped.contains(AudioRouteChoice.speaker)) AudioRouteChoice.speaker,
          if (mapped.contains(AudioRouteChoice.bluetooth)) AudioRouteChoice.bluetooth,
        ];
      }
    } on Object {
      // Fall back to standard phone routes when telecom is unavailable.
    }
    return const [AudioRouteChoice.earpiece, AudioRouteChoice.speaker, AudioRouteChoice.bluetooth];
  }

  @override
  Future<void> playRingTone(RingToneChoice tone) async {
    if (_disposed) return;
    await _tonePlayer.playRingtonePreview(tone);
  }

  @override
  Future<void> stopRingTone() => _tonePlayer.stopRingtonePreview();

  @override
  Future<void> playTestTone({CallDevice? on}) async {
    if (_disposed) return;
    await _tonePlayer.playTestTone(on: on);
  }

  @override
  Future<void> stopTestTone() => _tonePlayer.stopTestTone();

  @override
  Stream<double> microphoneLevel({CallDevice? on}) {
    unawaited(_stopMicStream());
    final previous = _levelController;
    _levelController = null;
    if (previous != null && !previous.isClosed) {
      unawaited(previous.close());
    }
    _levelController = StreamController<double>.broadcast(
      onListen: () => unawaited(_startMicStream(on)),
      onCancel: () => unawaited(_stopMicStream()),
    );
    return _levelController!.stream;
  }

  Future<void> _startMicStream(CallDevice? on) async {
    if (_disposed) return;
    final run = ++_micRun;
    try {
      final opened = await _openMicStream(on);
      if (run != _micRun || _levelController == null || _levelController!.isClosed) {
        await opened.stop();
        return;
      }
      _stopMic = opened.stop;
      _pcmSub = opened.stream.listen(
        (chunk) {
          final c = _levelController;
          if (c != null && !c.isClosed) {
            c.add(pcm16Level(chunk));
          }
        },
        onError: (Object _) {
          final c = _levelController;
          if (c != null && !c.isClosed) c.add(0);
        },
      );
    } on Object {
      final c = _levelController;
      if (c != null && !c.isClosed) c.add(0);
    }
  }

  Future<void> _stopMicStream() async {
    _micRun++;
    final cancelled = _pcmSub?.cancel();
    final stop = _stopMic;
    _pcmSub = null;
    _stopMic = null;
    await cancelled;
    if (stop != null) {
      await stop();
    }
  }

  @override
  void dispose() {
    if (_disposed) return;
    _disposed = true;
    unawaited(_stopMicStream());
    unawaited(_levelController?.close());
    _levelController = null;
    // Only what Settings played: a call's ringing is the call's.
    unawaited(_tonePlayer.stopRingtonePreview());
    unawaited(_tonePlayer.stopTestTone());
  }
}
