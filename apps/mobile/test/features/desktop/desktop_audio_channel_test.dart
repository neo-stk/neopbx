import 'dart:async';
import 'dart:io';
import 'dart:typed_data';

import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/core/platform/recording_audio.dart';
import 'package:neopbx/features/desktop/desktop_audio_channel.dart';

/// Two seconds of stereo at 8 kHz; every frame holds its own number.
Uint8List _wav() {
  const frames = 16000;
  final b = BytesBuilder();
  void u32(int n) => b.add(Uint8List(4)..buffer.asByteData().setUint32(0, n, Endian.little));
  void u16(int n) => b.add(Uint8List(2)..buffer.asByteData().setUint16(0, n, Endian.little));
  b.add('RIFF'.codeUnits);
  u32(36 + frames * 4);
  b.add('WAVEfmt '.codeUnits);
  u32(16);
  u16(1);
  u16(2);
  u32(8000);
  u32(32000);
  u16(4);
  u16(16);
  b.add('data'.codeUnits);
  u32(frames * 4);
  for (var i = 0; i < frames; i++) {
    u16(i);
    u16(i);
  }
  return b.takeBytes();
}

class _Output implements PcmOutput {
  final played = <({int firstFrame, int bytes, int rate, int channels})>[];
  int stops = 0;

  @override
  Future<void> start(Uint8List pcm, {required int sampleRate, required int channels}) async => played.add((
    firstFrame: ByteData.sublistView(pcm).getUint16(0, Endian.little),
    bytes: pcm.length,
    rate: sampleRate,
    channels: channels,
  ));

  @override
  Future<void> stop() async => stops++;
}

/// An output that takes its time to start.
class _SlowOutput implements PcmOutput {
  final started = Completer<void>();
  int starts = 0, stops = 0;

  @override
  Future<void> start(Uint8List pcm, {required int sampleRate, required int channels}) {
    starts++;
    return started.future;
  }

  @override
  Future<void> stop() async => stops++;
}

/// A player program that ends with [code] at once, or plays on (null).
class _Program extends Fake implements Process {
  _Program(int? code) {
    if (code != null) _exit.complete(code);
    _input.stream.listen(heard.addAll);
  }

  final heard = <int>[];
  final _exit = Completer<int>();
  // The fake program lives as long as the test.
  // ignore: close_sinks
  final _input = StreamController<List<int>>();
  bool killed = false;

  @override
  // ignore: close_sinks
  late final IOSink stdin = IOSink(_input);
  @override
  Stream<List<int>> get stdout => const Stream.empty();
  @override
  Stream<List<int>> get stderr => const Stream.empty();
  @override
  Future<int> get exitCode => _exit.future;
  @override
  bool kill([ProcessSignal signal = ProcessSignal.sigterm]) => killed = true;
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  test('a computer plays a recording from memory, jumps in it, goes on after a pause and forgets it', () async {
    final output = _Output();
    var now = DateTime(2026, 12, 23);
    final player = PlatformRecordingAudioPlayer(
      channel: DesktopAudioChannel('test', output: output, now: () => now),
      pollInterval: const Duration(milliseconds: 1),
    );
    addTearDown(player.dispose);
    Future<void> after(Duration time) async {
      now = now.add(time);
      await Future<void>.delayed(const Duration(milliseconds: 20));
    }

    final download = _wav();
    await player.load('r1', download);
    expect((player.state.duration, player.state.error), (const Duration(seconds: 2), null));
    await player.play();
    expect(output.played.single, (firstFrame: 0, bytes: 64000, rate: 8000, channels: 2));
    download.fillRange(0, download.length, 0);
    await after(const Duration(milliseconds: 500));
    expect(player.state.position, const Duration(milliseconds: 500));
    await player.pause();
    await after(const Duration(seconds: 5));
    await player.play();
    expect(output.played.last.firstFrame, 4000, reason: 'where the pause began');
    await player.seek(const Duration(milliseconds: 1500));
    expect(output.played.last.firstFrame, 12000);
    await after(const Duration(seconds: 1));
    expect(player.state.isPlaying, isFalse, reason: 'it ended');

    await player.stop();
    expect(player.state.recordingId, isNull);
    final played = output.played.length;
    await player.play();
    expect(output.played, hasLength(played), reason: 'nothing is left to play');
  });

  test('a faster voicemail is shorter and keeps its rate, also when it is stopped while it is made', () async {
    final output = _Output();
    final channel = DesktopAudioChannel('test', output: output);
    await channel.invokeMethod<Object?>('load', {'bytes': _wav()});
    await channel.invokeMethod<Object?>('setSpeed', {'speed': 2.0});
    await channel.invokeMethod<Object?>('play');
    expect((output.played.single.rate, output.played.single.bytes), (8000, 32000));
    await channel.invokeMethod<Object?>('pause');
    final playing = channel.invokeMethod<Object?>('play');
    await Future<void>(() {}); // It is being made now.
    await channel.invokeMethod<Object?>('stop');
    await playing;
    expect(output.played, hasLength(1), reason: 'it was stopped before it was ready');
  });

  test('a stop or a jump while the output still starts counts', () async {
    final output = _SlowOutput();
    final channel = DesktopAudioChannel('test', output: output);
    await channel.invokeMethod<Object?>('load', {'bytes': _wav()});
    Future<bool> playing() async =>
        (await channel.invokeMethod<Map<Object?, Object?>>('position'))!['playing']! as bool;
    unawaited(channel.invokeMethod<Object?>('play'));
    await pumpEventQueue();
    expect(await playing(), isTrue);
    unawaited(channel.invokeMethod<Object?>('seek', {'positionMs': 1000}));
    await pumpEventQueue();
    expect(output.starts, 2, reason: 'it plays on from there');
    expect(await playing(), isTrue);
    await channel.invokeMethod<Object?>('stop');
    expect(output.stops, 2);
    output.started.complete();
    await pumpEventQueue();
    expect(await playing(), isFalse);
  });

  test('audio that is no 16-bit WAV is an error, not silence', () async {
    final player = PlatformRecordingAudioPlayer(channel: DesktopAudioChannel('test', output: _Output()));
    addTearDown(player.dispose);
    await player.load('r1', Uint8List.fromList('ID3 something else'.codeUnits));
    expect(player.state.error, 'bad_audio');
  });

  test('Linux takes the first player that plays and gives it the audio, no file', () async {
    final started = <String>[];
    final broken = _Program(1), works = _Program(null);
    final output = LinuxPcmOutput(
      settle: const Duration(milliseconds: 20),
      start: (program, arguments) async {
        started.add(program);
        expect(arguments.where((a) => a.contains('/')), isEmpty);
        if (program == 'paplay') return broken;
        if (program == 'pw-cat') throw const ProcessException('pw-cat', []);
        return works;
      },
    );
    await output.start(Uint8List.fromList([1, 2, 3, 4]), sampleRate: 8000, channels: 1);
    expect(started, ['paplay', 'pw-cat', 'aplay']);
    expect(works.heard, [1, 2, 3, 4]);
    await output.stop();
    expect(works.killed, isTrue);

    // Stopped before the program runs: it plays nothing.
    final late = _Program(null), start = Completer<Process>();
    final slow = LinuxPcmOutput(start: (_, _) => start.future);
    final starting = slow.start(Uint8List.fromList([1, 2]), sampleRate: 8000, channels: 1);
    await pumpEventQueue();
    await slow.stop();
    start.complete(late);
    await starting;
    expect(late.killed, isTrue);
    expect(late.heard, isEmpty);

    final none = LinuxPcmOutput(start: (p, _) async => throw ProcessException(p, const []));
    await expectLater(none.start(Uint8List(2), sampleRate: 8000, channels: 1), throwsA(isA<PlatformException>()));
  });
}
