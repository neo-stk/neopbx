import 'dart:ui';

import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/core/platform/desktop_window.dart';
import 'package:neopbx/core/storage/stores.dart';
import 'package:neopbx/features/desktop/window/window_layout.dart';
import 'package:neopbx/features/desktop/window/window_place.dart';

ScreenInfo screen(double l, double w, double h, double scale, {bool primary = false}) => ScreenInfo(
  bounds: Rect.fromLTWH(l, 0, w, h),
  work: Rect.fromLTWH(l, 0, w, h - 48 * scale),
  scale: scale,
  primary: primary,
);

void main() {
  // The owner's PC.
  final left = screen(-1920, 1920, 1080, 1);
  final primary = screen(0, 2560, 1440, 1.25, primary: true);
  final right = screen(2560, 1920, 1080, 1);
  final owner = [left, primary, right];

  test('the first start opens on the pointer\'s screen at the first size', () async {
    final window = FixedDesktopWindow(const DockCapabilities(DockMode.appBar), owner)
      ..pointerAt = const Offset(3000, 500);
    await placeWindowAtStart(window, MemoryPreferencesStore());
    expect(window.frames, hasLength(1));
    expect(right.work.contains(window.at!.topLeft), isTrue);
    expect(window.at!.size, windowFirstSize);
  });

  test('a later start opens where the window was on this layout', () async {
    final prefs = MemoryPreferencesStore();
    final place = Rect.fromLTWH(200, 100, 600, 1000);
    await prefs.setString(windowPlaceKey(owner), rectText(place));
    final window = FixedDesktopWindow(const DockCapabilities(DockMode.appBar), owner)
      ..pointerAt = const Offset(3000, 500);
    await placeWindowAtStart(window, prefs);
    expect(window.at, place);
  });

  test('with the right monitor gone, a window that was there opens anew on the screens there are', () async {
    final prefs = MemoryPreferencesStore();
    await prefs.setString(windowPlaceKey(owner), rectText(Rect.fromLTWH(3000, 100, 416, 720)));
    final window = FixedDesktopWindow(const DockCapabilities(DockMode.appBar), [left, primary])
      ..pointerAt = const Offset(100, 100);
    await placeWindowAtStart(window, prefs);
    expect(primary.work.contains(window.at!.topLeft), isTrue);
  });

  test('docked, or where the system names no screens, nothing is moved', () async {
    final prefs = MemoryPreferencesStore();
    await prefs.setString('desktop.dock', 'true');
    final docked = FixedDesktopWindow(const DockCapabilities(DockMode.appBar), owner);
    await placeWindowAtStart(docked, prefs);
    expect(docked.frames, isEmpty);

    final wayland = FixedDesktopWindow();
    await placeWindowAtStart(wayland, MemoryPreferencesStore());
    expect(wayland.frames, isEmpty);
  });
}
