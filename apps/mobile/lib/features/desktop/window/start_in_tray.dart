import 'dart:async';

import 'package:flutter/widgets.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../../core/platform/desktop_platform.dart';
import '../desktop_providers.dart';
import '../strip/strip_state.dart';

/// Whether the app started into the tray and its window has not been opened
/// since: what the person should read waits until then (#3226). The small
/// incoming-call window does not count. Listened to from the app's start on
/// ([startDesktopIntegration]), so it is known before anything has to wait.
final unopenedInTrayProvider = NotifierProvider<UnopenedInTray, bool>(UnopenedInTray.new);

class UnopenedInTray extends Notifier<bool> {
  /// The window was away: from the start until the tray takes it, it shows
  /// for a moment.
  bool _away = false;

  @override
  bool build() {
    if (!isDesktopPlatform) return false;
    unawaited(_start());
    final listener = AppLifecycleListener(
      onStateChange: (state) {
        if (state == AppLifecycleState.hidden) _away = true;
        if (state == AppLifecycleState.resumed) _look();
      },
    );
    ref
      ..onDispose(listener.dispose)
      // Answered in the small window, the app's own one takes its place
      ..listen(stripProvider.select((strip) => strip.popup), (_, _) => _look());
    return false;
  }

  Future<void> _start() async {
    try {
      final hidden = await ref.read(desktopLinksProvider).startedHidden();
      if (ref.mounted && hidden) state = true;
    } on Object {
      // Not known: as a start with its window
    }
  }

  /// A moment later: the small window comes and goes with the same signs.
  void _look() {
    if (!state || !_away) return;
    Timer(const Duration(milliseconds: 500), () async {
      if (!ref.mounted || !state || ref.read(stripProvider).popup) return;
      final visible = await ref.read(desktopWindowProvider).visible();
      if (ref.mounted && visible && !ref.read(stripProvider).popup) state = false;
    });
  }
}
