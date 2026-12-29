import 'dart:typed_data';

import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/features/fax/fax_image.dart';

/// A photo of a sheet: a dark desk, and a white sheet between four corners
/// (pixels), with a black bar across the sheet's top third.
GrayImage _photo(int w, int h, List<(double, double)> sheet, {int desk = 60, int paper = 230}) {
  final px = Uint8List(w * h);
  bool inside(double x, double y) {
    var sign = 0;
    for (var i = 0; i < 4; i++) {
      final (ax, ay) = sheet[i];
      final (bx, by) = sheet[(i + 1) % 4];
      final cross = (bx - ax) * (y - ay) - (by - ay) * (x - ax);
      final s = cross > 0 ? 1 : (cross < 0 ? -1 : 0);
      if (s == 0) continue;
      if (sign == 0) sign = s;
      if (s != sign) return false;
    }
    return true;
  }

  for (var y = 0; y < h; y++) {
    for (var x = 0; x < w; x++) {
      px[y * w + x] = inside(x + 0.5, y + 0.5) ? paper : desk;
    }
  }
  return GrayImage(w, h, px);
}

void main() {
  test('finds the corners of a sheet on a darker desk', () {
    const sheet = [(60.0, 40.0), (330.0, 70.0), (310.0, 420.0), (40.0, 390.0)];
    final corners = findPageCorners(_photo(400, 480, sheet));
    for (var i = 0; i < 4; i++) {
      expect(corners[i].x * 400, closeTo(sheet[i].$1, 8), reason: 'corner $i across');
      expect(corners[i].y * 480, closeTo(sheet[i].$2, 8), reason: 'corner $i down');
    }
  });

  test('a picture without a sheet keeps the corners inside the picture', () {
    final flat = GrayImage(200, 300, Uint8List(200 * 300)..fillRange(0, 200 * 300, 128));
    expect(findPageCorners(flat), defaultCorners);
  });

  test('straightens a sheet photographed at an angle into an upright page', () {
    // A sheet whose top edge is shorter than its bottom: taken from below.
    const sheet = [(120.0, 40.0), (280.0, 40.0), (360.0, 440.0), (40.0, 440.0)];
    final photo = _photo(400, 480, sheet, desk: 0, paper: 255);
    final corners = [for (final (x, y) in sheet) (x: x / 400, y: y / 480)];
    final page = straighten(photo, corners);
    expect(page.width, closeTo(320, 2), reason: 'as wide as the longer edge');
    // The sheet fills the page: no desk at the edges of the result.
    var dark = 0;
    for (var x = 2; x < page.width - 2; x++) {
      if (page.at(x, 2) < 128) dark++;
      if (page.at(x, page.height - 3) < 128) dark++;
    }
    for (var y = 2; y < page.height - 2; y++) {
      if (page.at(2, y) < 128) dark++;
      if (page.at(page.width - 3, y) < 128) dark++;
    }
    expect(dark, lessThan(8), reason: 'desk left in the straightened page');
  });

  test('two corners dragged onto one another keep the photo', () {
    final photo = _photo(40, 48, const [(4, 4), (36, 4), (36, 44), (4, 44)]);
    final page = straighten(photo, const [(x: 0.1, y: 0.1), (x: 1, y: 1), (x: 1, y: 1), (x: 0.1, y: 0.9)]);
    expect((page.width, page.height), (40, 48));
  });

  test('a mark near the bottom right of the sheet lands at the bottom right of the page', () {
    const sheet = [(120.0, 40.0), (280.0, 40.0), (360.0, 440.0), (40.0, 440.0)];
    final photo = _photo(400, 480, sheet, desk: 0, paper: 255);
    for (var y = 420; y < 432; y++) {
      for (var x = 322; x < 334; x++) {
        photo.pixels[y * 400 + x] = 0;
      }
    }
    final corners = [for (final (x, y) in sheet) (x: x / 400, y: y / 480)];
    final page = straighten(photo, corners);
    var found = false;
    for (var y = (page.height * 0.9).floor(); y < page.height; y++) {
      for (var x = (page.width * 0.8).floor(); x < page.width; x++) {
        found = found || page.at(x, y) < 64;
      }
    }
    expect(found, isTrue, reason: 'the perspective was not taken out');
  });

  test('a scanned page is straightened, then black and white', () {
    const sheet = [(60.0, 40.0), (330.0, 70.0), (310.0, 420.0), (40.0, 390.0)];
    final photo = _photo(400, 480, sheet);
    final corners = [for (final (x, y) in sheet) (x: x / 400, y: y / 480)];
    final page = cleanPage((photo, corners));
    expect(page.width, isNot(400), reason: 'not straightened');
    expect(page.pixels.every((v) => v == 0 || v == 255), isTrue);
    expect(
      page.pixels.where((v) => v == 255).length / page.pixels.length,
      greaterThan(0.95),
      reason: 'the paper is white',
    );
  });

  test('black and white keeps strokes and drops the shadow across the page', () {
    // A page lit from the left: 240 at the left edge, 120 at the right,
    // with dark strokes 60 below the paper around them.
    const w = 320, h = 200;
    final px = Uint8List(w * h);
    for (var y = 0; y < h; y++) {
      for (var x = 0; x < w; x++) {
        final paper = 240 - (120 * x ~/ w);
        final stroke = (y % 40) < 4 && x % 80 > 10;
        px[y * w + x] = stroke ? paper - 60 : paper;
      }
    }
    final bw = blackAndWhite(GrayImage(w, h, px));
    var paperBlack = 0, strokeWhite = 0, strokes = 0;
    for (var y = 0; y < h; y++) {
      for (var x = 0; x < w; x++) {
        final stroke = (y % 40) < 4 && x % 80 > 10;
        final v = bw.at(x, y);
        expect(v == 0 || v == 255, isTrue);
        if (stroke) {
          strokes++;
          if (v == 255) strokeWhite++;
        } else if (v == 0) {
          paperBlack++;
        }
      }
    }
    expect(strokeWhite / strokes, lessThan(0.05), reason: 'strokes lost');
    // A plain threshold at the middle grey would turn the right half black.
    expect(paperBlack / (w * h), lessThan(0.01), reason: 'the shadow turned black');
  });
}
