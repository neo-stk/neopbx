import 'dart:ui';

import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/core/platform/desktop_window.dart';
import 'package:neopbx/features/desktop/strip/strip_state.dart';
import 'package:neopbx/features/desktop/window/desktop_window_chrome.dart';
import 'package:neopbx/features/desktop/window/window_layout.dart';

/// A screen in Windows' virtual-screen pixels with a 48 logical px taskbar
/// at the bottom.
ScreenInfo screen(double left, double top, double width, double height, double scale, {bool primary = false}) =>
    ScreenInfo(
      bounds: Rect.fromLTWH(left, top, width, height),
      work: Rect.fromLTWH(left, top, width, height - 48 * scale),
      scale: scale,
      primary: primary,
    );

void main() {
  // The owner's PC (10 December): three monitors in a row, tops aligned;
  // the primary in the middle at 125 %.
  final left = screen(-1920, 0, 1920, 1080, 1);
  final primary = screen(0, 0, 2560, 1440, 1.25, primary: true);
  final right = screen(2560, 0, 1920, 1080, 1);
  final owner = [left, primary, right];

  group('the first place', () {
    test('opens on the screen the pointer is on, fully inside its work area, at the first size', () {
      final f = firstFrame(owner, const Offset(1200, 700));
      expect(primary.work.contains(f.topLeft) && primary.work.contains(f.bottomRight - const Offset(1, 1)), isTrue);
      expect(f.size, const Size(416 * 1.25, 720 * 1.25));

      final r = firstFrame(owner, const Offset(3000, 100));
      expect(right.work.contains(r.topLeft), isTrue);
      expect(r.right, lessThanOrEqualTo(right.work.right));
      expect(r.size, const Size(416, 720));

      final l = firstFrame(owner, const Offset(-10, 1000));
      expect(left.work.contains(l.topLeft), isTrue);
      expect(l.right, lessThanOrEqualTo(left.work.right));
    });

    test('a pointer between screens takes the nearest; a small screen gets a smaller window', () {
      final f = firstFrame(owner, const Offset(4000, 1300));
      expect(right.work.contains(f.center), isTrue);
      final small = [screen(0, 0, 1024, 600, 1, primary: true)];
      final s = firstFrame(small, const Offset(10, 10));
      expect(s.height, lessThanOrEqualTo(small.single.work.height));
      expect(small.single.work.contains(s.topLeft), isTrue);
    });
  });

  group('the remembered place', () {
    test('a place on a screen stays; one that hangs off the edge is pulled inside', () {
      final kept = Rect.fromLTWH(100, 100, 520, 900);
      expect(bringOnScreen(kept, owner), kept);

      final off = Rect.fromLTWH(2300, 900, 520, 900);
      final back = bringOnScreen(off, owner)!;
      expect(back.right, lessThanOrEqualTo(primary.work.right));
      expect(back.bottom, lessThanOrEqualTo(primary.work.bottom));
    });

    test('on a monitor that is gone, the window opens as the first time', () {
      final onRight = Rect.fromLTWH(3000, 100, 416, 720);
      expect(bringOnScreen(onRight, [left, primary]), isNull);
      // A title bar above every screen cannot be grabbed either.
      expect(bringOnScreen(Rect.fromLTWH(100, -300, 520, 200), owner), isNull);
    });

    test('a place is kept per layout: other screens or scalings, another key', () {
      expect(layoutKey(owner), layoutKey([right, left, primary]));
      expect(layoutKey(owner), isNot(layoutKey([left, primary])));
      expect(layoutKey(owner), isNot(layoutKey([left, screen(0, 0, 2560, 1440, 1.5, primary: true), right])));
    });
  });

  group('the dock edge', () {
    test("the owner's primary borders a monitor at both sides: nothing docks by itself", () {
      expect(edgeBordersScreen(owner, primary, DockEdge.right), isTrue);
      expect(edgeBordersScreen(owner, primary, DockEdge.left), isTrue);
      expect(outerEdge(owner, primary), isNull);
    });

    test('the outer monitors dock at their outer edge', () {
      expect(outerEdge(owner, left), DockEdge.left);
      expect(outerEdge(owner, right), DockEdge.right);
    });

    test('one screen docks right; with a monitor on its right, the main one docks left', () {
      expect(outerEdge([primary], primary), DockEdge.right);
      expect(outerEdge([primary, right], primary), DockEdge.left);
      expect(outerEdge([left, primary], primary), DockEdge.right);
    });

    test('a monitor above or below does not take a side edge; one that only touches a corner does not either', () {
      final above = screen(0, -1080, 1920, 1080, 1);
      expect(outerEdge([primary, above], primary), DockEdge.right);
      final corner = screen(2560, 1440, 1920, 1080, 1);
      expect(edgeBordersScreen([primary, corner], primary, DockEdge.right), isFalse);
      // Different heights still border where they overlap.
      final tall = screen(2560, -200, 1080, 1920, 1.5);
      expect(edgeBordersScreen([primary, tall], primary, DockEdge.right), isTrue);
    });
  });

  group('integrated frame dimensions', () {
    test('minimum and first window sizes fit the left sidebar, content column, and top drag strip', () {
      expect(windowMinimumSize.width, StripSize.strip + StripSize.column);
      expect(windowFirstSize.width, greaterThanOrEqualTo(StripSize.strip + stripColumnMinimum));
      // The grab band checked by bringOnScreen covers the integrated top drag strip.
      expect(desktopWindowBarHeight, lessThanOrEqualTo(40));
      expect(desktopMacTrafficLightHeight, lessThanOrEqualTo(40));
      // A window whose top drag strip sits at the top of the work area stays on screen.
      final atTop = Rect.fromLTWH(
        100,
        0,
        windowFirstSize.width * primary.scale,
        windowFirstSize.height * primary.scale,
      );
      expect(bringOnScreen(atTop, owner), atTop);
    });
  });
}
