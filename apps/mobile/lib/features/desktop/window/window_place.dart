import 'dart:async';
import 'dart:io';

import 'package:flutter/foundation.dart';
import 'package:flutter/painting.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../../app/providers.dart';
import '../../../core/logging/app_log.dart';
import '../../../core/platform/desktop_platform.dart';
import '../../../core/platform/desktop_window.dart';
import '../../../core/storage/stores.dart';
import '../strip/strip_state.dart';
import 'window_layout.dart';

/// Where the window's place is kept: one per screen layout, so a laptop on
/// and off its monitors finds its window where it left it on each.
String windowPlaceKey(List<ScreenInfo> screens) => 'desktop.window.${layoutKey(screens)}';

String rectText(Rect r) => '${r.left.round()},${r.top.round()},${r.right.round()},${r.bottom.round()}';

Rect? rectFrom(String? text) {
  final v = text?.split(',').map(double.tryParse).toList();
  if (v == null || v.length != 4 || v.contains(null)) return null;
  return Rect.fromLTRB(v[0]!, v[1]!, v[2]!, v[3]!);
}

/// The window's place on these screens: the remembered one brought into
/// view, else the first place on the pointer's screen. Null where the
/// system says nothing of its screens (Wayland): the window stays as the
/// system put it.
Future<Rect?> windowPlace(DesktopWindow window, PreferencesStore prefs) async {
  final screens = await window.screens();
  if (screens.isEmpty) return null;
  final saved = rectFrom(await prefs.getString(windowPlaceKey(screens)));
  final kept = saved == null ? null : bringOnScreen(saved, screens);
  if (kept != null) return kept;
  final primary = screens.firstWhere((s) => s.primary, orElse: () => screens.first);
  return firstFrame(screens, await window.pointer() ?? primary.work.center);
}

/// Before the first frame: the window opens where [windowPlace] says,
/// unless it docks (the strip then places itself).
Future<void> placeWindowAtStart(DesktopWindow window, PreferencesStore prefs) async {
  final caps = await window.capabilities();
  // The saved dock is applied as the strip starts (stripWindowProvider),
  // and the log says so there.
  if (caps.docks && await prefs.getString('desktop.dock') == 'true') return;
  final place = await windowPlace(window, prefs);
  if (place != null) await window.setFrame(place);
  appLog?.log('window', {'placed': place != null, if (place != null) 'frame': rectText(place)});
}

/// How often the window's place is written down while it is a window.
const windowPlaceEvery = Duration(seconds: 3);

/// Keeps the window's place per screen layout while it is a window, and
/// gives a window that was docked its place back.
final windowKeeperProvider = Provider<void>((ref) {
  if (!isDesktopPlatform) return;
  final window = ref.watch(desktopWindowProvider);
  final prefs = ref.watch(preferencesProvider);
  Rect? last;
  Future<void> keep() async {
    // The small incoming-call window is not the window's place (#3213), and
    // the app may end while the system answers
    bool elsewhere() => !ref.mounted || ref.read(stripDockedProvider) || ref.read(stripProvider).popup;
    // Hidden, the system may still answer with where the small window was
    if (elsewhere() || !await window.visible()) return;
    final frame = await window.frame();
    if (elsewhere() || frame == null || frame == last || frame.width <= 0) return;
    final screens = await window.screens();
    if (screens.isEmpty) return;
    last = frame;
    await prefs.setString(windowPlaceKey(screens), rectText(frame));
  }

  final timer = Timer.periodic(windowPlaceEvery, (_) => unawaited(keep()));
  ref.onDispose(timer.cancel);
  ref.listen<bool>(stripDockedProvider, (was, docked) {
    if (was == true && !docked) {
      unawaited(() async {
        await window.undock();
        final place = await windowPlace(window, prefs);
        if (place != null) await window.setFrame(place);
      }());
    }
  });
});

/// Writes the start into the log: the version, the system's version numbers
/// and the screens.
Future<void> logStart(
  DesktopWindow window, {
  required String version,
  String? osVersion,
  String? os,
  TargetPlatform? platform,
}) async {
  final log = appLog;
  if (log == null) return;
  final screens = await window.screens();
  log.log('start', {
    'version': version,
    'os': os ?? Platform.operatingSystem,
    ...osVersionFields(osVersion ?? Platform.operatingSystemVersion, platform ?? defaultTargetPlatform),
    'screens': [
      for (final s in screens)
        '${s.bounds.left.round()},${s.bounds.top.round()},${s.bounds.width.round()}x${s.bounds.height.round()}'
            '@${s.scale}${s.primary ? '*' : ''}',
    ].join(' '),
  });
}
