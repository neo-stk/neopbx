import 'dart:async';
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/features/desktop/desktop_tone_player.dart';
import 'package:neopbx/features/settings/call_audio_service.dart';

class _Recorder implements SoundPlayer {
  final played = <(String, bool)>[];
  int stops = 0;

  @override
  Future<void> play(String path, {required bool loop}) async => played.add((path, loop));

  @override
  Future<void> stop() async => stops++;
}

/// A program that ends when told, as paplay ends after its file.
class _FakeProcess implements Process {
  final _exit = Completer<int>();
  bool killed = false;

  void finish() {
    if (!_exit.isCompleted) _exit.complete(0);
  }

  @override
  Future<int> get exitCode => _exit.future;

  @override
  bool kill([ProcessSignal signal = ProcessSignal.sigterm]) {
    killed = true;
    finish();
    return true;
  }

  @override
  Stream<List<int>> get stdout => const Stream.empty();

  @override
  Stream<List<int>> get stderr => const Stream.empty();

  @override
  dynamic noSuchMethod(Invocation invocation) => super.noSuchMethod(invocation);
}

/// Waits until [done] holds, at most two seconds: the machine may be busy.
Future<void> _until(bool Function() done) async {
  final end = DateTime.now().add(const Duration(seconds: 2));
  while (!done() && DateTime.now().isBefore(end)) {
    await Future<void>.delayed(const Duration(milliseconds: 5));
  }
}

void main() {
  late Directory dir;
  setUp(() async => dir = await Directory.systemTemp.createTemp('neopbx-tones-test'));
  tearDown(() async {
    if (dir.existsSync()) await dir.delete(recursive: true);
  });

  test('plays the phone app\'s tones as WAV files, looping ringing and ring-back', () async {
    final sound = _Recorder();
    final tones = DesktopTonePlayer(sound, folder: () async => dir);
    await tones.playRingback();
    expect(sound.played.single.$2, isTrue);
    final wav = File(sound.played.single.$1);
    expect(wav.existsSync(), isTrue);
    expect(String.fromCharCodes(wav.readAsBytesSync().take(4)), 'RIFF');

    // Stopping another tone leaves ring-back alone.
    await tones.stopRingtone();
    expect(sound.stops, 0);
    await tones.stopRingback();
    expect(sound.stops, 1);

    await tones.playRingtone(RingToneChoice.classic);
    expect(sound.played.last.$1, endsWith('ring_classic.wav'));
    expect(sound.played.last.$2, isTrue);
    await tones.playTestTone();
    expect(sound.played.last.$2, isFalse);

    await tones.dispose();
    expect(dir.existsSync(), isFalse, reason: 'the tone files go with the player');
  });

  test('Linux: the first player there is, again and again while it loops, until stopped', () async {
    final started = <String>[];
    final processes = <_FakeProcess>[];
    final player = LinuxSoundPlayer(
      start: (exe, args) async {
        started.add(exe);
        if (exe == 'paplay') throw const ProcessException('paplay', [], 'not found');
        final p = _FakeProcess();
        processes.add(p);
        return p;
      },
    );
    await player.play('/tmp/ring.wav', loop: true);
    await _until(() => started.length >= 2);
    expect(started, ['paplay', 'pw-play']);
    processes.single.finish();
    await _until(() => started.length >= 3);
    expect(started.last, 'pw-play', reason: 'it plays again, with the player it found');
    expect(processes, hasLength(2));

    await player.stop();
    expect(processes.last.killed, isTrue);
    await Future<void>.delayed(const Duration(milliseconds: 50));
    expect(processes, hasLength(2), reason: 'stopped means no next round');
  });
}
