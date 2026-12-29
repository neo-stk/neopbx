import 'dart:convert';

import 'package:audio_session/audio_session.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/features/car/car_wiring.dart' show carVoicemailAudio;
import 'package:neopbx/features/voicemail/voicemail_audio_platform.dart';
import 'package:neopbx/features/voicemail/voicemail_player.dart';
import 'package:neopbx/features/voicemail/wav_encoder.dart';

/// The app's native player on `org.neopbx.app/voicemail_audio`, recording
/// what it was asked and answering like the Android and iOS players.
class _NativePlayerFake {
  _NativePlayerFake() {
    final messenger = TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
    messenger.setMockMethodCallHandler(_audioSessionChannel, (call) async => null);
    messenger.setMockMethodCallHandler(NativeVoicemailPlayer.defaultChannel, (call) async {
      calls.add(call);
      final args = (call.arguments as Map<Object?, Object?>?) ?? const {};
      switch (call.method) {
        case 'load':
          loaded = Uint8List.fromList(args['bytes']! as Uint8List);
          return <String, Object?>{'durationMs': 2500};
        case 'play':
          playing = true;
          return null;
        case 'pause':
          playing = false;
          return null;
        case 'stop':
          playing = false;
          loaded = null;
          return null;
        case 'position':
          return <String, Object?>{'positionMs': positionMs, 'durationMs': 2500, 'playing': playing};
        default:
          return null;
      }
    });
  }

  static const _audioSessionChannel = MethodChannel('com.ryanheise.audio_session');

  final calls = <MethodCall>[];
  Uint8List? loaded;
  bool playing = false;
  int positionMs = 0;

  Iterable<Object?> argsOf(String method, String key) =>
      calls.where((c) => c.method == method).map((c) => (c.arguments as Map<Object?, Object?>)[key]);

  void dispose() {
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
      ..setMockMethodCallHandler(NativeVoicemailPlayer.defaultChannel, null)
      ..setMockMethodCallHandler(_audioSessionChannel, null);
  }
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  test('NativeVoicemailPlayer hands the WAV bytes to the native player and starts no local server', () async {
    final justAudio = <MethodCall>[];
    final messenger = TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
    const justAudioChannel = MethodChannel('com.ryanheise.just_audio.methods');
    messenger.setMockMethodCallHandler(justAudioChannel, (call) async {
      justAudio.add(call);
      return <String, Object?>{};
    });
    final native = _NativePlayerFake();
    final platform = FakeVoicemailAudioPlatform();
    final player = NativeVoicemailPlayer(platform);
    addTearDown(() async {
      await player.dispose();
      await platform.dispose();
      native.dispose();
      messenger.setMockMethodCallHandler(justAudioChannel, null);
    });

    final pcm = Uint8List.fromList(List<int>.generate(4000, (i) => (i % 251) + 1));
    final wav = encodePcm16Wav(pcm);
    await player.loadBytes('msg:v1', wav);

    expect(native.loaded, wav);
    expect(ascii.decode(native.loaded!.sublist(0, 4)), 'RIFF');
    expect(native.argsOf('load', 'speaker').single, isFalse);
    // Media, as just_audio played it while nothing set the session.
    expect(native.argsOf('load', 'usage').single, AndroidAudioUsage.media.value);
    expect(native.argsOf('load', 'contentType').single, AndroidAudioContentType.unknown.index);
    expect(player.current.status, VoicemailPlaybackStatus.paused);
    expect(player.current.duration, const Duration(milliseconds: 2500));
    expect(justAudio, isEmpty);

    await player.stop();
    expect(native.loaded, isNull);
    expect(player.current.sourceKey, isNull);
    expect(justAudio, isEmpty);
  });

  test('NativeVoicemailPlayer manages earpiece proximity, speed, the speaker and completion', () async {
    final native = _NativePlayerFake();
    final platform = FakeVoicemailAudioPlatform();
    final player = NativeVoicemailPlayer(platform, pollInterval: const Duration(milliseconds: 5));
    addTearDown(() async {
      await player.dispose();
      await platform.dispose();
      native.dispose();
    });
    await Future<void>.delayed(Duration.zero);

    expect(player.current.activeRoute.kind, VoicemailAudioRouteKind.earpiece);
    await player.loadBytes('msg:v1', encodePcm16Wav(Uint8List(16000)));
    expect(platform.proximityEnabled, isFalse);

    await player.play();
    expect(native.playing, isTrue);
    expect(player.current.isPlaying, isTrue);
    expect(platform.proximityEnabled, isTrue);
    expect(platform.keepAliveActive, isTrue);

    native.positionMs = 1200;
    await Future<void>.delayed(const Duration(milliseconds: 30));
    expect(player.current.position, const Duration(milliseconds: 1200));

    await player.setSpeed(1.5);
    expect(player.current.speed, 1.5);
    expect(native.argsOf('setSpeed', 'speed').last, 1.5);

    await player.setAudioRoute(VoicemailAudioRoute.speakerId);
    expect(player.current.activeRoute.kind, VoicemailAudioRouteKind.speaker);
    expect(native.argsOf('setRoute', 'speaker').last, isTrue);
    expect(platform.proximityEnabled, isFalse);
    expect(platform.keepAliveActive, isTrue);

    await player.setAudioRoute(VoicemailAudioRoute.earpieceId);
    expect(native.argsOf('setRoute', 'speaker').last, isFalse);
    expect(platform.proximityEnabled, isTrue);

    await player.pause();
    expect(native.playing, isFalse);
    expect(player.current.status, VoicemailPlaybackStatus.paused);
    await Future<void>.delayed(const Duration(milliseconds: 30));
    expect(player.current.status, VoicemailPlaybackStatus.paused);

    await player.play();
    native
      ..playing = false
      ..positionMs = 2500;
    await Future<void>.delayed(const Duration(milliseconds: 30));
    expect(player.current.status, VoicemailPlaybackStatus.completed);
    expect(platform.proximityEnabled, isFalse);
    expect(platform.keepAliveActive, isFalse);

    await player.play();
    expect(native.argsOf('seek', 'positionMs').last, 0);
    expect(player.current.position, Duration.zero);

    // Moved back from the end, it goes on from there.
    native.playing = false;
    await Future<void>.delayed(const Duration(milliseconds: 30));
    expect(player.current.status, VoicemailPlaybackStatus.completed);
    await player.seek(const Duration(milliseconds: 1000));
    await player.play();
    expect(native.argsOf('seek', 'positionMs').last, 1000);
    expect(player.current.position, const Duration(milliseconds: 1000));
  });

  test('a message played from the car plays as spoken media (#967)', () async {
    final native = _NativePlayerFake();
    final platform = FakeVoicemailAudioPlatform();
    final player = NativeVoicemailPlayer(platform);
    addTearDown(() async {
      await player.dispose();
      await platform.dispose();
      native.dispose();
    });
    await player.loadBytes('msg:v1', encodePcm16Wav(Uint8List(16000)));
    await carVoicemailAudio();
    await player.play();
    expect(native.argsOf('play', 'usage').single, AndroidAudioUsage.media.value);
    expect(native.argsOf('play', 'contentType').single, AndroidAudioContentType.speech.index);
  });

  test('defaults to earpiece and cycles speeds 1x, 1.5x, 2x', () async {
    final platform = FakeVoicemailAudioPlatform();
    final player = FakeVoicemailAudioPlayer(platform);
    addTearDown(() async {
      await player.dispose();
      await platform.dispose();
    });
    await Future<void>.delayed(Duration.zero);

    expect(player.current.activeRoute.kind, VoicemailAudioRouteKind.earpiece);
    expect(player.current.speed, 1.0);
    expect(formatVoicemailSpeed(1.0), '1×');

    await player.setSpeed(nextVoicemailSpeed(player.current.speed));
    expect(player.current.speed, 1.5);
    expect(formatVoicemailSpeed(player.current.speed), '1.5×');

    await player.setSpeed(nextVoicemailSpeed(player.current.speed));
    expect(player.current.speed, 2.0);
    expect(formatVoicemailSpeed(player.current.speed), '2×');

    await player.setSpeed(nextVoicemailSpeed(player.current.speed));
    expect(player.current.speed, 1.0);
  });

  test('enables proximity and keep-alive only while playing on earpiece', () async {
    final platform = FakeVoicemailAudioPlatform();
    final player = FakeVoicemailAudioPlayer(platform);
    addTearDown(() async {
      await player.dispose();
      await platform.dispose();
    });
    await Future<void>.delayed(Duration.zero);

    final wav = encodePcm16Wav(Uint8List(32000));
    await player.loadBytes('msg:v1', wav, fallbackDuration: const Duration(seconds: 24));
    expect(platform.proximityEnabled, isFalse);
    expect(platform.keepAliveActive, isFalse);

    await player.play();
    expect(platform.proximityEnabled, isTrue);
    expect(platform.keepAliveActive, isTrue);

    // Switching to speaker disables proximity while keeping background playback alive.
    await player.setAudioRoute(VoicemailAudioRoute.speakerId);
    expect(player.current.activeRoute.kind, VoicemailAudioRouteKind.speaker);
    expect(platform.proximityEnabled, isFalse);
    expect(platform.keepAliveActive, isTrue);

    // Switching back to earpiece re-enables proximity.
    await player.setAudioRoute(VoicemailAudioRoute.earpieceId);
    expect(platform.proximityEnabled, isTrue);

    // Holding near the ear updates state; pausing turns off proximity and keep-alive.
    platform.setProximityNear(true);
    await Future<void>.delayed(Duration.zero);
    expect(player.current.proximityNear, isTrue);

    await player.pause();
    expect(platform.proximityEnabled, isFalse);
    expect(platform.keepAliveActive, isFalse);

    // Completing playback also releases proximity and keep-alive.
    await player.play();
    expect(platform.proximityEnabled, isTrue);
    await player.completePlayback();
    expect(platform.proximityEnabled, isFalse);
    expect(platform.keepAliveActive, isFalse);
  });

  test('routes to Bluetooth when connected and falls back to earpiece on disconnect', () async {
    final platform = FakeVoicemailAudioPlatform();
    final player = FakeVoicemailAudioPlayer(platform);
    addTearDown(() async {
      await player.dispose();
      await platform.dispose();
    });
    await Future<void>.delayed(Duration.zero);

    expect(player.current.hasBluetooth, isFalse);
    platform.setBluetoothConnected(true, name: 'Jabra Evolve2');
    await Future<void>.delayed(Duration.zero);
    expect(player.current.hasBluetooth, isTrue);

    final bt = player.current.routes.firstWhere((r) => r.kind == VoicemailAudioRouteKind.bluetooth);
    expect(bt.name, 'Jabra Evolve2');

    await player.loadBytes('msg:v1', encodePcm16Wav(Uint8List(16000)));
    await player.play();
    expect(platform.proximityEnabled, isTrue);

    await player.setAudioRoute(bt.id);
    expect(player.current.activeRoute.kind, VoicemailAudioRouteKind.bluetooth);
    expect(platform.proximityEnabled, isFalse);

    // Disconnecting Bluetooth falls back to earpiece and re-enables proximity while playing.
    platform.setBluetoothConnected(false);
    await Future<void>.delayed(Duration.zero);
    expect(player.current.hasBluetooth, isFalse);
    expect(player.current.activeRoute.kind, VoicemailAudioRouteKind.earpiece);
    expect(platform.proximityEnabled, isTrue);
  });

  test('wipes private voicemail audio from RAM on stop and dispose', () async {
    final platform = FakeVoicemailAudioPlatform();
    final player = FakeVoicemailAudioPlayer(platform);
    addTearDown(() async {
      await platform.dispose();
    });

    final wav = encodePcm16Wav(Uint8List(32000));
    await player.loadBytes('msg:v1', wav);
    expect(player.hasBytesInMemory, isTrue);

    await player.stop();
    expect(player.hasBytesInMemory, isFalse);
    expect(player.current.sourceKey, isNull);

    await player.loadBytes('msg:v2', wav);
    expect(player.hasBytesInMemory, isTrue);

    await player.dispose();
    expect(player.hasBytesInMemory, isFalse);
  });
}
