import 'dart:math';
import 'dart:typed_data';

import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/features/desktop/time_stretch.dart';

const _rate = 16000;

Uint8List _tone(double hz, {int seconds = 2, int channels = 1}) {
  final pcm = Int16List(_rate * seconds * channels);
  for (var i = 0; i < pcm.length; i++) {
    pcm[i] = (8000 * sin(2 * pi * hz * (i ~/ channels) / _rate)).round();
  }
  return Uint8List.sublistView(pcm);
}

/// How often per second the first channel crosses zero upwards.
double _pitch(Uint8List pcm, int channels) {
  final samples = Int16List.sublistView(pcm);
  final frames = samples.length ~/ channels;
  var crossings = 0;
  for (var i = 1; i < frames; i++) {
    if (samples[(i - 1) * channels] < 0 && samples[i * channels] >= 0) crossings++;
  }
  return crossings * _rate / frames;
}

void main() {
  test('a faster or slower voice keeps its pitch and its loudness', () {
    for (final (speed, channels) in [(1.5, 1), (2.0, 1), (0.75, 1), (1.5, 2)]) {
      for (final hz in [110.0, 440.0]) {
        final out = stretchPcm(
          _tone(hz, channels: channels),
          sampleRate: _rate,
          channels: channels,
          speed: speed,
        );
        final why = '$speed x, $hz Hz, $channels channels';
        expect(out.length / (channels * 2) / _rate, closeTo(2 / speed, 0.01), reason: why);
        expect(_pitch(out, channels), closeTo(hz, hz * 0.02), reason: why);
        final loudest = Int16List.sublistView(out).map((s) => s.abs()).reduce(max);
        expect(loudest, inInclusiveRange(7500, 8100), reason: why);
      }
    }
  });

  test('five minutes are ready in a moment, a few samples stay as they are', () {
    final clock = Stopwatch()..start();
    stretchPcm(_tone(200, seconds: 300), sampleRate: _rate, channels: 1, speed: 1.5);
    expect(clock.elapsed, lessThan(const Duration(seconds: 10)));
    printOnFailure('${clock.elapsed}');
    final few = Uint8List.fromList([1, 0, 2, 0]);
    expect(stretchPcm(few, sampleRate: _rate, channels: 1, speed: 2), few);
    // The bytes of a file may start at an odd place.
    final odd = Uint8List.sublistView(Uint8List.fromList([9, ..._tone(200, seconds: 1)]), 1);
    expect(stretchPcm(odd, sampleRate: _rate, channels: 1, speed: 2).length, closeTo(_rate, 2));
  });
}
