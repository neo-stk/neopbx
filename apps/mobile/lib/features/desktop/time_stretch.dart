import 'dart:math';
import 'dart:typed_data';

/// Makes 16-bit PCM shorter or longer by [speed] and keeps its pitch
/// (WSOLA): the sound is put together again from overlapping pieces of the
/// original, each taken where it fits best to the one before.
Uint8List stretchPcm(Uint8List pcm, {required int sampleRate, required int channels, required double speed}) {
  final frames = pcm.length ~/ (channels * 2);
  // A copy, because the bytes may start at an odd address in the file.
  final source = Int16List.sublistView(Uint8List.fromList(Uint8List.sublistView(pcm, 0, frames * channels * 2)));
  final hop = sampleRate * 15 ~/ 1000;
  final reach = sampleRate * 8 ~/ 1000;
  if (speed == 1 || hop < 8 || frames < 4 * hop) return Uint8List.sublistView(source);

  // One value per frame to compare pieces with.
  final mono = Int32List(frames);
  for (var i = 0, at = 0; i < frames; i++) {
    var sum = 0;
    for (var c = 0; c < channels; c++) {
      sum += source[at++];
    }
    mono[i] = sum;
  }
  final fade = Float64List(hop);
  for (var i = 0; i < hop; i++) {
    fade[i] = 0.5 - 0.5 * cos(pi * (i + 0.5) / hop);
  }

  final length = (frames / speed).floor();
  final out = Int16List(length * channels);
  // The sound that would follow the last piece: the next one fades in over it.
  var tail = 0;
  for (var at = 0; at < length; at += hop) {
    var piece = (at * speed).round();
    if (at > 0) piece = _bestFit(mono, tail, piece, hop, reach);
    for (var i = 0; i < hop && at + i < length; i++) {
      for (var c = 0; c < channels; c++) {
        final now = _at(source, (piece + i) * channels + c);
        final before = at == 0 ? now : _at(source, (tail + i) * channels + c);
        out[(at + i) * channels + c] = (before + (now - before) * fade[i]).round();
      }
    }
    tail = piece + hop;
  }
  return Uint8List.sublistView(out);
}

int _at(Int16List samples, int i) => i < samples.length ? samples[i] : 0;

/// Where, at most [reach] frames around [wanted], the sound is most like the
/// one at [tail]: every other place first, compared at every fourth frame,
/// then the places beside the best one.
int _bestFit(Int32List mono, int tail, int wanted, int hop, int reach) {
  final last = mono.length - hop;
  if (tail >= last || wanted >= last) return wanted;
  double likeness(int at, int step) {
    var product = 0.0, energy = 1.0;
    for (var i = 0; i < hop; i += step) {
      final a = mono[at + i].toDouble();
      product += a * mono[tail + i];
      energy += a * a;
    }
    return product / sqrt(energy);
  }

  int best(Iterable<int> places, int step) {
    var found = wanted, most = double.negativeInfinity;
    for (final at in places) {
      if (at < 0 || at > last) continue;
      final here = likeness(at, step);
      if (here > most) (found, most) = (at, here);
    }
    return found;
  }

  final near = best([for (var d = -reach; d <= reach; d += 2) wanted + d], 4);
  return best([near - 1, near, near + 1], 1);
}
