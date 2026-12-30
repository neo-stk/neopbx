import 'dart:async';
import 'dart:math' as math;

import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../calls/call_devices.dart';
import '../calls/call_providers.dart';
import '../calls/telecom_call_audio_service.dart';

/// Ring tones offered in Settings: the phone's own tone plus NeoPBX's four
/// product tones (`web-ui/src/lib/softphone/media.ts`).
enum RingToneChoice { system, chord, classic, bright, soft }

/// Default audio output routes for calls; the telecom package maps these to
/// the platform audio session.
enum AudioRouteChoice { earpiece, speaker, bluetooth }

/// Audio routing, ring tone playback, speaker test tone and microphone level
/// metering. The telecom package supplies the platform implementation; until
/// then [FakeCallAudioService] backs Settings and the first run.
abstract interface class CallAudioService {
  Future<List<AudioRouteChoice>> availableRoutes();
  Future<void> playRingTone(RingToneChoice tone);
  Future<void> stopRingTone();

  /// The test tone on the speaker for calls [on], null for the default.
  Future<void> playTestTone({CallDevice? on});
  Future<void> stopTestTone();

  /// Normalized input level (`0.0` to `1.0`) of the microphone [on], null for
  /// the default, while the test runs.
  Stream<double> microphoneLevel({CallDevice? on});
  void dispose();
}

/// Deterministic [CallAudioService] fake for offline use and tests.
class FakeCallAudioService implements CallAudioService {
  FakeCallAudioService({
    this.routes = const [AudioRouteChoice.earpiece, AudioRouteChoice.speaker, AudioRouteChoice.bluetooth],
    this.levelInterval = const Duration(milliseconds: 120),
  });

  final List<AudioRouteChoice> routes;
  final Duration levelInterval;

  RingToneChoice? playingRingTone;
  bool playingTestTone = false;
  bool micTestActive = false;
  CallDevice? testedMicrophone;
  CallDevice? testedSpeaker;
  int playToneCalls = 0;
  int stopToneCalls = 0;
  final List<RingToneChoice> previewedRingTones = [];

  StreamController<double>? _levelController;
  Timer? _timer;
  int _tick = 0;

  @override
  Future<List<AudioRouteChoice>> availableRoutes() async => routes;

  @override
  Future<void> playRingTone(RingToneChoice tone) async {
    playingRingTone = tone;
    previewedRingTones.add(tone);
  }

  @override
  Future<void> stopRingTone() async {
    playingRingTone = null;
  }

  @override
  Future<void> playTestTone({CallDevice? on}) async {
    testedSpeaker = on;
    playingTestTone = true;
    playToneCalls++;
  }

  @override
  Future<void> stopTestTone() async {
    playingTestTone = false;
    stopToneCalls++;
  }

  /// Pushes an explicit microphone level (`0.0` to `1.0`) in tests.
  void emitLevel(double level) {
    final c = _levelController;
    if (c != null && !c.isClosed) c.add(level.clamp(0.0, 1.0));
  }

  @override
  Stream<double> microphoneLevel({CallDevice? on}) {
    testedMicrophone = on;
    _stopMicStream();
    _levelController = StreamController<double>.broadcast(
      onListen: () {
        micTestActive = true;
        _tick = 0;
        _timer?.cancel();
        _timer = Timer.periodic(levelInterval, (_) {
          _tick++;
          final level = 0.25 + 0.55 * (0.5 + 0.5 * math.sin(_tick * 0.8));
          final c = _levelController;
          if (c != null && !c.isClosed) c.add(level);
        });
      },
      onCancel: () {
        micTestActive = false;
        _timer?.cancel();
        _timer = null;
      },
    );
    return _levelController!.stream;
  }

  void _stopMicStream() {
    micTestActive = false;
    _timer?.cancel();
    _timer = null;
    unawaited(_levelController?.close());
    _levelController = null;
  }

  @override
  void dispose() {
    _stopMicStream();
  }
}

final callAudioServiceProvider = Provider<CallAudioService>((ref) {
  final service = TelecomCallAudioService(
    telecom: ref.watch(telecomProvider),
    tonePlayer: ref.watch(callTonePlayerProvider),
  );
  ref.onDispose(service.dispose);
  return service;
});
