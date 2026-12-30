import 'dart:async';
import 'dart:math' as math;
import 'dart:typed_data';

import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/features/calls/call_tones.dart';
import 'package:neopbx/features/calls/telecom_call_audio_service.dart';
import 'package:neopbx/features/calls/telecom_voicemail_audio_platform.dart';
import 'package:neopbx/features/settings/call_audio_service.dart';
import 'package:neopbx/features/voicemail/voicemail_audio_platform.dart';
import 'package:telecom/telecom.dart' as tc;

Uint8List _sinePcm16(int samples, {double amplitude = 0.6}) {
  final bytes = ByteData(samples * 2);
  for (var i = 0; i < samples; i++) {
    final s = amplitude * math.sin(2 * math.pi * 440.0 * i / 16000.0);
    bytes.setInt16(i * 2, (s * 32767).round(), Endian.little);
  }
  return bytes.buffer.asUint8List();
}

void main() {
  group('CallToneGenerator', () {
    test('synthesizes valid RIFF WAVE files with non-zero energy for ringback, test and all ring tones', () {
      final samples = <Uint8List>[
        CallToneGenerator.ringbackWav(),
        CallToneGenerator.testToneWav(),
        for (final choice in RingToneChoice.values) CallToneGenerator.ringToneWav(choice),
      ];
      for (final wav in samples) {
        expect(wav.length, greaterThan(44));
        expect(String.fromCharCodes(wav.sublist(0, 4)), 'RIFF');
        expect(String.fromCharCodes(wav.sublist(8, 12)), 'WAVE');
        final data = ByteData.sublistView(wav, 44);
        var maxAbs = 0;
        for (var i = 0; i + 1 < data.lengthInBytes; i += 2) {
          final v = data.getInt16(i, Endian.little).abs();
          if (v > maxAbs) maxAbs = v;
        }
        expect(maxAbs, greaterThan(1000));
      }
    });
  });

  group('TelecomCallAudioService (#730)', () {
    late tc.FakeTelecom telecom;
    late FakeCallTonePlayer tonePlayer;

    setUp(() {
      telecom = tc.FakeTelecom();
      tonePlayer = FakeCallTonePlayer();
    });

    tearDown(() async {
      await telecom.dispose();
      await tonePlayer.dispose();
    });

    test('reads available routes from telecom including connected Bluetooth devices', () async {
      final service = TelecomCallAudioService(telecom: telecom, tonePlayer: tonePlayer);
      addTearDown(service.dispose);

      expect(await service.availableRoutes(), [AudioRouteChoice.earpiece, AudioRouteChoice.speaker]);

      telecom.simulateAudioRoutes(const [
        tc.AudioRoute(id: 'earpiece', name: 'Earpiece', type: tc.TelecomAudioRouteType.earpiece, isCurrent: false),
        tc.AudioRoute(id: 'speaker', name: 'Speaker', type: tc.TelecomAudioRouteType.speaker, isCurrent: false),
        tc.AudioRoute(id: 'bt-1', name: 'Office Headset', type: tc.TelecomAudioRouteType.bluetooth, isCurrent: true),
      ]);

      expect(await service.availableRoutes(), [
        AudioRouteChoice.earpiece,
        AudioRouteChoice.speaker,
        AudioRouteChoice.bluetooth,
      ]);
    });

    test('plays and stops ring tone previews and speaker test tone', () async {
      final service = TelecomCallAudioService(telecom: telecom, tonePlayer: tonePlayer);
      addTearDown(service.dispose);

      // A preview, not a call's ringing: a ring that comes goes over it.
      await service.playRingTone(RingToneChoice.bright);
      expect(tonePlayer.previewPlaying, RingToneChoice.bright);
      expect(tonePlayer.ringtonePlaying, isNull);
      await service.stopRingTone();
      expect(tonePlayer.previewPlaying, isNull);

      await service.playTestTone();
      expect(tonePlayer.testTonePlaying, isTrue);
      await service.stopTestTone();
      expect(tonePlayer.testTonePlaying, isFalse);
    });

    test('streams real PCM16 microphone amplitude levels and stops stream on cancel', () async {
      final pcmController = StreamController<Uint8List>();
      var stopCalls = 0;
      final service = TelecomCallAudioService(
        telecom: telecom,
        tonePlayer: tonePlayer,
        openMicStream: (_) async => (
          stream: pcmController.stream,
          stop: () async {
            stopCalls++;
          },
        ),
      );
      addTearDown(() async {
        service.dispose();
        await pcmController.close();
      });

      final levels = <double>[];
      final sub = service.microphoneLevel().listen(levels.add);
      await Future<void>.delayed(Duration.zero);

      pcmController.add(Uint8List(640)); // Silence -> 0.0
      pcmController.add(_sinePcm16(320, amplitude: 0.7)); // Loud tone -> > 0.6
      await Future<void>.delayed(const Duration(milliseconds: 10));

      expect(levels.length, 2);
      expect(levels[0], 0.0);
      expect(levels[1], greaterThan(0.6));

      await sub.cancel();
      await Future<void>.delayed(Duration.zero);
      expect(stopCalls, 1);
    });
  });

  test('a microphone that opens after the level meter is gone is closed again', () async {
    final telecom = tc.FakeTelecom();
    final opening = Completer<void>();
    final closed = Completer<void>();
    final service = TelecomCallAudioService(
      telecom: telecom,
      tonePlayer: FakeCallTonePlayer(),
      openMicStream: (_) async {
        await opening.future;
        return (stream: const Stream<Uint8List>.empty(), stop: () async => closed.complete());
      },
    );
    addTearDown(() async {
      service.dispose();
      await telecom.dispose();
    });
    final sub = service.microphoneLevel().listen((_) {});
    await sub.cancel();
    opening.complete();
    await pumpEventQueue();
    expect(closed.isCompleted, isTrue);
  });

  group('TelecomVoicemailAudioPlatform (#716)', () {
    late tc.FakeTelecom telecom;
    late TelecomVoicemailAudioPlatform platform;

    setUp(() {
      telecom = tc.FakeTelecom();
      platform = TelecomVoicemailAudioPlatform(telecom);
    });

    tearDown(() async {
      await platform.dispose();
      await telecom.dispose();
    });

    test('lists and switches audio routes through telecom and forwards hot-plugged headsets', () async {
      final initial = await platform.audioRoutes();
      expect(initial.map((r) => r.kind), [VoicemailAudioRouteKind.earpiece, VoicemailAudioRouteKind.speaker]);
      expect(initial.firstWhere((r) => r.active).kind, VoicemailAudioRouteKind.earpiece);

      final emitted = <List<VoicemailAudioRoute>>[];
      final sub = platform.audioRoutesChanged.listen(emitted.add);
      addTearDown(sub.cancel);

      await platform.setAudioRoute('speaker');
      expect((await telecom.getCurrentAudioRoute())?.id, 'speaker');
      expect(emitted.last.firstWhere((r) => r.active).kind, VoicemailAudioRouteKind.speaker);

      telecom.simulateAudioRoutes(const [
        tc.AudioRoute(id: 'earpiece', name: 'Earpiece', type: tc.TelecomAudioRouteType.earpiece, isCurrent: false),
        tc.AudioRoute(id: 'speaker', name: 'Speaker', type: tc.TelecomAudioRouteType.speaker, isCurrent: false),
        tc.AudioRoute(id: 'bt-airpods', name: 'AirPods Pro', type: tc.TelecomAudioRouteType.bluetooth, isCurrent: true),
        tc.AudioRoute(id: 'wired-1', name: 'USB-C Headset', type: tc.TelecomAudioRouteType.wired, isCurrent: false),
      ]);
      await Future<void>.delayed(Duration.zero);

      final bt = emitted.last.firstWhere((r) => r.kind == VoicemailAudioRouteKind.bluetooth);
      expect(bt.id, 'bt-airpods');
      expect(bt.name, 'AirPods Pro');
      expect(bt.active, isTrue);
      expect(emitted.last.any((r) => r.kind == VoicemailAudioRouteKind.wired && r.name == 'USB-C Headset'), isTrue);
    });

    test('toggles native telecom proximity sensor and forwards proximity events', () async {
      final nearEvents = <bool>[];
      final sub = platform.proximityNearChanged.listen(nearEvents.add);
      addTearDown(sub.cancel);

      await platform.setProximityEnabled(true);
      expect(telecom.isProximityEnabled, isTrue);

      telecom.simulateProximityNear(isNear: true);
      await Future<void>.delayed(Duration.zero);
      expect(nearEvents, [true]);

      await platform.setProximityEnabled(false);
      expect(telecom.isProximityEnabled, isFalse);
      await Future<void>.delayed(Duration.zero);
      expect(nearEvents, [true, false]);
    });
  });
}
