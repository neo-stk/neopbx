import 'dart:async';
import 'dart:math' as math;
import 'dart:ui' as ui;

import 'package:flutter/foundation.dart';

/// A picture as one byte of grey per pixel, row by row.
@immutable
class GrayImage {
  const GrayImage(this.width, this.height, this.pixels);

  final int width;
  final int height;
  final Uint8List pixels;

  int at(int x, int y) => pixels[y * width + x];
}

/// A point of a picture, 0 to 1 across and down.
typedef Corner = ({double x, double y});

/// The four corners of a page: top left, top right, bottom right, bottom
/// left.
typedef PageCorners = List<Corner>;

/// Corners a little inside the picture, where finding the page failed.
const PageCorners defaultCorners = [(x: 0.06, y: 0.06), (x: 0.94, y: 0.06), (x: 0.94, y: 0.94), (x: 0.06, y: 0.94)];

/// The grey of RGBA bytes (Rec. 601 weights).
GrayImage grayOf(int width, int height, Uint8List rgba) {
  final out = Uint8List(width * height);
  for (var i = 0, p = 0; i < out.length; i++, p += 4) {
    out[i] = (rgba[p] * 299 + rgba[p + 1] * 587 + rgba[p + 2] * 114) ~/ 1000;
  }
  return GrayImage(width, height, out);
}

/// A smaller copy, at most [maxSide] pixels on its longer side, by
/// averaging.
GrayImage shrink(GrayImage g, int maxSide) {
  final scale = math.max(g.width, g.height) / maxSide;
  if (scale <= 1) return g;
  final w = math.max(1, (g.width / scale).floor());
  final h = math.max(1, (g.height / scale).floor());
  final out = Uint8List(w * h);
  for (var y = 0; y < h; y++) {
    final y0 = (y * scale).floor();
    final y1 = math.min(g.height, ((y + 1) * scale).floor().clamp(y0 + 1, g.height));
    for (var x = 0; x < w; x++) {
      final x0 = (x * scale).floor();
      final x1 = math.min(g.width, ((x + 1) * scale).floor().clamp(x0 + 1, g.width));
      var sum = 0;
      for (var yy = y0; yy < y1; yy++) {
        for (var xx = x0; xx < x1; xx++) {
          sum += g.pixels[yy * g.width + xx];
        }
      }
      out[y * w + x] = sum ~/ ((y1 - y0) * (x1 - x0));
    }
  }
  return GrayImage(w, h, out);
}

/// Otsu's threshold of a picture's greys.
int otsu(GrayImage g) {
  final hist = List<int>.filled(256, 0);
  for (final p in g.pixels) {
    hist[p]++;
  }
  final total = g.pixels.length;
  var sum = 0.0;
  for (var i = 0; i < 256; i++) {
    sum += i * hist[i];
  }
  var sumB = 0.0;
  var wB = 0;
  var best = 0.0;
  var threshold = 127;
  for (var t = 0; t < 256; t++) {
    wB += hist[t];
    if (wB == 0) continue;
    final wF = total - wB;
    if (wF == 0) break;
    sumB += t * hist[t];
    final mB = sumB / wB;
    final mF = (sum - sumB) / wF;
    final between = wB * wF * (mB - mF) * (mB - mF);
    if (between > best) {
      best = between;
      threshold = t;
    }
  }
  return threshold;
}

/// Finds a sheet of paper on a darker ground: the largest bright region,
/// and its four extreme points as the corners. Answers [defaultCorners]
/// when no region looks like a page (too small, or the whole picture).
PageCorners findPageCorners(GrayImage image) {
  final g = shrink(image, 240);
  final t = otsu(g);
  final w = g.width;
  final h = g.height;
  final label = Int32List(w * h);
  var bestLabel = 0;
  var bestSize = 0;
  var next = 0;
  final queue = Int32List(w * h);
  for (var start = 0; start < w * h; start++) {
    if (label[start] != 0 || g.pixels[start] <= t) continue;
    next++;
    var head = 0;
    var tail = 0;
    queue[tail++] = start;
    label[start] = next;
    while (head < tail) {
      final i = queue[head++];
      final x = i % w;
      final y = i ~/ w;
      void visit(int j) {
        if (label[j] == 0 && g.pixels[j] > t) {
          label[j] = next;
          queue[tail++] = j;
        }
      }

      if (x > 0) visit(i - 1);
      if (x < w - 1) visit(i + 1);
      if (y > 0) visit(i - w);
      if (y < h - 1) visit(i + w);
    }
    if (tail > bestSize) {
      bestSize = tail;
      bestLabel = next;
    }
  }
  final share = bestSize / (w * h);
  if (bestLabel == 0 || share < 0.15 || share > 0.97) return defaultCorners;
  var tl = (0, 0, 1 << 30);
  var br = (0, 0, -(1 << 30));
  var tr = (0, 0, -(1 << 30));
  var bl = (0, 0, 1 << 30);
  for (var i = 0; i < w * h; i++) {
    if (label[i] != bestLabel) continue;
    final x = i % w;
    final y = i ~/ w;
    if (x + y < tl.$3) tl = (x, y, x + y);
    if (x + y > br.$3) br = (x, y, x + y);
    if (x - y > tr.$3) tr = (x, y, x - y);
    if (x - y < bl.$3) bl = (x, y, x - y);
  }
  Corner c((int, int, int) p) => (x: (p.$1 + 0.5) / w, y: (p.$2 + 0.5) / h);
  return [c(tl), c(tr), c(br), c(bl)];
}

double _dist(Corner a, Corner b, int w, int h) =>
    math.sqrt(math.pow((a.x - b.x) * w, 2) + math.pow((a.y - b.y) * h, 2));

/// The page between [corners] drawn as an upright rectangle: the
/// perspective of the photo taken out (a homography of the unit square to
/// the four corners, sampled bilinearly). At most [maxWidth] pixels wide,
/// the fax's own width.
GrayImage straighten(GrayImage g, PageCorners corners, {int maxWidth = 1728}) {
  final w = g.width;
  final h = g.height;
  final top = _dist(corners[0], corners[1], w, h);
  final bottom = _dist(corners[3], corners[2], w, h);
  final left = _dist(corners[0], corners[3], w, h);
  final right = _dist(corners[1], corners[2], w, h);
  var outW = math.max(top, bottom);
  var outH = math.max(left, right);
  if (outW < 8 || outH < 8) return g;
  final scale = outW > maxWidth ? maxWidth / outW : 1.0;
  outW *= scale;
  outH *= scale;
  final ow = outW.round();
  final oh = outH.round();
  // Heckbert's square to quadrilateral.
  final x0 = corners[0].x * w, y0 = corners[0].y * h;
  final x1 = corners[1].x * w, y1 = corners[1].y * h;
  final x2 = corners[2].x * w, y2 = corners[2].y * h;
  final x3 = corners[3].x * w, y3 = corners[3].y * h;
  final dx1 = x1 - x2, dx2 = x3 - x2, dx3 = x0 - x1 + x2 - x3;
  final dy1 = y1 - y2, dy2 = y3 - y2, dy3 = y0 - y1 + y2 - y3;
  double a, b, c, d, e, f, gg, hh;
  if (dx3.abs() < 1e-9 && dy3.abs() < 1e-9) {
    a = x1 - x0;
    b = x3 - x0;
    c = x0;
    d = y1 - y0;
    e = y3 - y0;
    f = y0;
    gg = 0;
    hh = 0;
  } else {
    final det = dx1 * dy2 - dx2 * dy1;
    // Corners on one another or in a line hold no page
    if (det.abs() < 1e-9) return g;
    gg = (dx3 * dy2 - dx2 * dy3) / det;
    hh = (dx1 * dy3 - dx3 * dy1) / det;
    a = x1 - x0 + gg * x1;
    b = x3 - x0 + hh * x3;
    c = x0;
    d = y1 - y0 + gg * y1;
    e = y3 - y0 + hh * y3;
    f = y0;
  }
  final out = Uint8List(ow * oh);
  for (var oy = 0; oy < oh; oy++) {
    final v = (oy + 0.5) / oh;
    for (var ox = 0; ox < ow; ox++) {
      final u = (ox + 0.5) / ow;
      final z = gg * u + hh * v + 1;
      if (z == 0) continue;
      final sx = (a * u + b * v + c) / z - 0.5;
      final sy = (d * u + e * v + f) / z - 0.5;
      final ix = sx.floor().clamp(0, w - 1);
      final iy = sy.floor().clamp(0, h - 1);
      final jx = math.min(ix + 1, w - 1);
      final jy = math.min(iy + 1, h - 1);
      final fx = (sx - ix).clamp(0.0, 1.0);
      final fy = (sy - iy).clamp(0.0, 1.0);
      final p00 = g.pixels[iy * w + ix];
      final p10 = g.pixels[iy * w + jx];
      final p01 = g.pixels[jy * w + ix];
      final p11 = g.pixels[jy * w + jx];
      final top = p00 + (p10 - p00) * fx;
      final bot = p01 + (p11 - p01) * fx;
      out[oy * ow + ox] = (top + (bot - top) * fy).round();
    }
  }
  return GrayImage(ow, oh, out);
}

/// Black and white that stays readable: each pixel against the mean of its
/// neighbourhood (Bradley's adaptive threshold), so shadows and uneven
/// light across a photographed page turn white and only the strokes stay
/// black. A dithered grey background, as a plain threshold of a photo
/// gives, is what makes faxes of photos hard to read.
GrayImage blackAndWhite(GrayImage g, {double darker = 0.15}) {
  final w = g.width;
  final h = g.height;
  final integral = Float64List((w + 1) * (h + 1));
  for (var y = 0; y < h; y++) {
    var row = 0.0;
    for (var x = 0; x < w; x++) {
      row += g.pixels[y * w + x];
      integral[(y + 1) * (w + 1) + x + 1] = integral[y * (w + 1) + x + 1] + row;
    }
  }
  final r = math.max(8, w ~/ 32);
  final out = Uint8List(w * h);
  for (var y = 0; y < h; y++) {
    final ya = math.max(0, y - r);
    final yb = math.min(h, y + r + 1);
    for (var x = 0; x < w; x++) {
      final xa = math.max(0, x - r);
      final xb = math.min(w, x + r + 1);
      final count = (yb - ya) * (xb - xa);
      final sum =
          integral[yb * (w + 1) + xb] -
          integral[ya * (w + 1) + xb] -
          integral[yb * (w + 1) + xa] +
          integral[ya * (w + 1) + xa];
      out[y * w + x] = g.pixels[y * w + x] * count < sum * (1 - darker) ? 0 : 255;
    }
  }
  return GrayImage(w, h, out);
}

/// What a scanned page goes through in the background: straightened when
/// corners are given, then black and white.
GrayImage cleanPage((GrayImage, PageCorners?) job) {
  final (g, corners) = job;
  final upright = corners == null ? g : straighten(g, corners);
  return blackAndWhite(upright);
}

/// Decodes a JPEG or PNG into grey.
Future<GrayImage> decodeGray(Uint8List bytes, {int? maxSide}) async {
  final codec = await ui.instantiateImageCodec(bytes);
  final frame = await codec.getNextFrame();
  var image = frame.image;
  if (maxSide != null && math.max(image.width, image.height) > maxSide) {
    final scale = maxSide / math.max(image.width, image.height);
    final small = await ui.instantiateImageCodec(
      bytes,
      targetWidth: (image.width * scale).round(),
      targetHeight: (image.height * scale).round(),
    );
    image.dispose();
    image = (await small.getNextFrame()).image;
  }
  final data = await image.toByteData();
  final w = image.width;
  final h = image.height;
  image.dispose();
  return grayOf(w, h, data!.buffer.asUint8List());
}

/// A grey picture as PNG.
Future<Uint8List> encodePng(GrayImage g) async {
  final rgba = Uint8List(g.width * g.height * 4);
  for (var i = 0, p = 0; i < g.pixels.length; i++, p += 4) {
    final v = g.pixels[i];
    rgba[p] = v;
    rgba[p + 1] = v;
    rgba[p + 2] = v;
    rgba[p + 3] = 255;
  }
  final done = Completer<ui.Image>();
  ui.decodeImageFromPixels(rgba, g.width, g.height, ui.PixelFormat.rgba8888, done.complete);
  final image = await done.future;
  final png = await image.toByteData(format: ui.ImageByteFormat.png);
  image.dispose();
  return png!.buffer.asUint8List();
}

/// A photo or a scanned page as a clean fax page in PNG: decoded at most
/// 3000 pixels on a side, straightened between [corners] when given, black
/// and white.
Future<Uint8List> faxPageFromPhoto(Uint8List photo, {PageCorners? corners}) async {
  final gray = await decodeGray(photo, maxSide: 3000);
  final clean = await compute(cleanPage, (gray, corners));
  return encodePng(clean);
}
