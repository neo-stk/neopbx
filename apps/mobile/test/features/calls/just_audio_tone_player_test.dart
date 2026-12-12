import 'package:flutter_test/flutter_test.dart';
import 'package:just_audio/just_audio.dart';
import 'package:neopbx/features/calls/call_tones.dart';
import 'package:neopbx/features/settings/call_audio_service.dart';

/// One just_audio player: what it was given and whether it plays now.
class _Player implements AudioPlayer {
  String? file;
  bool on = false;

  @override
  Future<Duration?> setFilePath(String filePath, {Duration? initialPosition, bool preload = true, dynamic tag}) async {
    file = filePath;
    return null;
  }

  @override
  Future<void> setLoopMode(LoopMode mode) async {}

  @override
  Future<void> play() async => on = true;

  @override
  Future<void> stop() async => on = false;

  @override
  Future<void> dispose() async => on = false;

  @override
  dynamic noSuchMethod(Invocation invocation) => super.noSuchMethod(invocation);
}

void main() {
  // The tone player of a Mac and the phones (#1291).
  late List<_Player> made;
  late JustAudioCallTonePlayer tones;

  setUp(() {
    made = [];
    AudioPlayer create() {
      final player = _Player();
      made.add(player);
      return player;
    }

    tones = JustAudioCallTonePlayer(createPlayer: create, createInCallPlayer: create);
  });

  tearDown(() => tones.dispose());

  List<_Player> playing() => made.where((p) => p.on).toList();

  test('a ring tone preview in Settings does not silence a call that rings', () async {
    await tones.playRingtone(RingToneChoice.chord);
    await tones.playRingtonePreview(RingToneChoice.bright);
    expect(playing().map((p) => p.file), [endsWith('ring_chord.wav')]);
    await tones.stopRingtonePreview();
    expect(playing().map((p) => p.file), [endsWith('ring_chord.wav')]);
  });

  test('a preview still being made when a call rings does not start after it', () async {
    final previewing = tones.playRingtonePreview(RingToneChoice.bright); // its file is written meanwhile
    await tones.playRingtone(RingToneChoice.chord);
    await previewing;
    expect(playing().map((p) => p.file), [endsWith('ring_chord.wav')]);
  });

  test('a call that rings ends the preview', () async {
    await tones.playRingtonePreview(RingToneChoice.bright);
    expect(playing().map((p) => p.file), [endsWith('ring_bright.wav')]);
    await tones.playRingtone(RingToneChoice.chord);
    expect(playing().map((p) => p.file), [endsWith('ring_chord.wav')]);
    await tones.stopRingtone();
    expect(playing(), isEmpty);

    // With the call gone, a preview plays again.
    await tones.playRingtonePreview(RingToneChoice.soft);
    expect(playing().map((p) => p.file), [endsWith('ring_soft.wav')]);
  });

  test('ring-back does not end the call-waiting tone', () async {
    await tones.playCallWaiting();
    await tones.playRingback();
    expect(playing().map((p) => p.file), unorderedEquals([endsWith('call_waiting.wav'), endsWith('ringback.wav')]));
  });
}
