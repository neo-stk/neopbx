import 'dart:math' as math;

import 'package:flutter/painting.dart';

import '../../../core/platform/desktop_window.dart';

/// The window's size at the first start, in logical pixels: concept C's
/// strip and column, tall and narrow.
const windowFirstSize = Size(416, 720);

/// The smallest the window may be made, in logical pixels.
const windowMinimumSize = Size(416, 480);

/// The screen [point] is on; the nearest screen when it is on none, the
/// primary one when there are no points to go by.
ScreenInfo screenAt(List<ScreenInfo> screens, Offset point) {
  for (final s in screens) {
    if (s.bounds.contains(point)) return s;
  }
  double distance(ScreenInfo s) {
    final dx = math.max(0.0, math.max(s.bounds.left - point.dx, point.dx - s.bounds.right));
    final dy = math.max(0.0, math.max(s.bounds.top - point.dy, point.dy - s.bounds.bottom));
    return dx * dx + dy * dy;
  }

  return screens.reduce((a, b) => distance(b) < distance(a) ? b : a);
}

/// Where the window opens the first time: on the screen the pointer is on,
/// [size] logical pixels (smaller when the screen is), fully inside that
/// screen's work area, near its right side and in the middle of its height.
Rect firstFrame(List<ScreenInfo> screens, Offset pointer, {Size size = windowFirstSize}) {
  final s = screenAt(screens, pointer);
  final w = math.min(size.width * s.scale, s.work.width);
  final h = math.min(size.height * s.scale, s.work.height);
  final margin = 24 * s.scale;
  final left = math.max(s.work.left, s.work.right - w - margin);
  final top = s.work.top + (s.work.height - h) / 2;
  return Rect.fromLTWH(left, top, w, h);
}

/// The key a remembered window place is kept under: the same screens in the
/// same places and scalings give the same key.
String layoutKey(List<ScreenInfo> screens) {
  final sorted = [...screens]
    ..sort(
      (a, b) => a.bounds.left != b.bounds.left
          ? a.bounds.left.compareTo(b.bounds.left)
          : a.bounds.top.compareTo(b.bounds.top),
    );
  String n(double v) => v.round().toString();
  return sorted
      .map((s) => '${n(s.bounds.left)},${n(s.bounds.top)},${n(s.bounds.width)}x${n(s.bounds.height)}@${s.scale}')
      .join('|');
}

/// A remembered [frame] brought into view: kept where it was when its title
/// bar is on a screen's work area, moved and made smaller as needed to sit
/// fully inside that work area; null when it is on no screen any more (a
/// monitor gone), and the window opens as the first time.
Rect? bringOnScreen(Rect frame, List<ScreenInfo> screens, {Size minimum = windowMinimumSize}) {
  // The band the title bar is in: what the person needs to grab the window.
  final grab = Rect.fromLTWH(frame.left, frame.top, frame.width, math.min(40, frame.height));
  ScreenInfo? best;
  var bestOverlap = 0.0;
  for (final s in screens) {
    final o = grab.intersect(s.work);
    final area = o.width > 0 && o.height > 0 ? o.width * o.height : 0.0;
    if (area > bestOverlap) {
      best = s;
      bestOverlap = area;
    }
  }
  if (best == null) return null;
  final overlap = grab.intersect(best.work);
  if (overlap.width < math.min(120, frame.width / 2)) return null;
  final work = best.work;
  final w = frame.width.clamp(math.min(minimum.width * best.scale, work.width), work.width).toDouble();
  final h = frame.height.clamp(math.min(minimum.height * best.scale, work.height), work.height).toDouble();
  final left = frame.left.clamp(work.left, work.right - w).toDouble();
  final top = frame.top.clamp(work.top, work.bottom - h).toDouble();
  return Rect.fromLTWH(left, top, w, h);
}

/// Whether another screen begins at [edge] of [screen]: then the strip would
/// sit between two monitors there.
bool edgeBordersScreen(List<ScreenInfo> screens, ScreenInfo screen, DockEdge edge) {
  const touch = 2.0;
  for (final o in screens) {
    if (identical(o, screen) || o == screen) continue;
    final overlapsVertically = o.bounds.top < screen.bounds.bottom && o.bounds.bottom > screen.bounds.top;
    if (!overlapsVertically) continue;
    final at = switch (edge) {
      DockEdge.right => (o.bounds.left - screen.bounds.right).abs() <= touch,
      DockEdge.left => (o.bounds.right - screen.bounds.left).abs() <= touch,
    };
    if (at) return true;
  }
  return false;
}

/// The edge the strip docks to by itself on [screen]: an outer edge, the
/// right one when both are free. Null when another monitor begins at both
/// edges: the person picks screen and edge, and nothing docks before.
DockEdge? outerEdge(List<ScreenInfo> screens, ScreenInfo screen) {
  for (final edge in const [DockEdge.right, DockEdge.left]) {
    if (!edgeBordersScreen(screens, screen, edge)) return edge;
  }
  return null;
}
