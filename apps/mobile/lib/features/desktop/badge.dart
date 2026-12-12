import 'dart:async';
import 'dart:ui' as ui;

import 'package:dbus/dbus.dart';
import 'package:flutter/foundation.dart';
import 'package:flutter/painting.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/platform/desktop_platform.dart';
import 'desktop_integration.dart';
import 'tray/tray_providers.dart';

/// The count of missed calls, unheard voicemail and unread chat on the
/// app's icon: the taskbar button's overlay on Windows, the dock icon's
/// badge on macOS, the launcher entry on Linux.
abstract interface class AppBadge {
  Future<void> set(int count, {String description = ''});
}

class NoAppBadge implements AppBadge {
  const NoAppBadge();

  @override
  Future<void> set(int count, {String description = ''}) async {}
}

/// What the badge says: up to 99, then "99+".
String badgeLabel(int count) => count <= 0 ? '' : (count > 99 ? '99+' : '$count');

/// Windows and macOS: `badge` on `org.neopbx.app/desktop_window`. Windows
/// takes a drawn overlay icon ([renderBadge]), macOS the label.
class PlatformAppBadge implements AppBadge {
  PlatformAppBadge({MethodChannel? channel, this.drawn = false})
    : _channel = channel ?? const MethodChannel('org.neopbx.app/desktop_window');

  final MethodChannel _channel;

  /// Windows: the overlay is a picture the app draws.
  final bool drawn;

  @override
  Future<void> set(int count, {String description = ''}) async {
    try {
      await _channel.invokeMethod<void>('badge', {
        'label': badgeLabel(count),
        'description': description,
        if (drawn && count > 0) 'png': await renderBadge(count),
      });
    } on MissingPluginException {
      // A host without the runner.
    }
  }
}

/// Linux: the `com.canonical.Unity.LauncherEntry` signal, which KDE
/// Plasma's task manager, Ubuntu's dock and Dash to Dock read.
class LinuxAppBadge implements AppBadge {
  LinuxAppBadge({DBusClient Function()? client}) : _newClient = client ?? DBusClient.session;

  final DBusClient Function() _newClient;
  DBusClient? _client;

  @override
  Future<void> set(int count, {String description = ''}) async {
    try {
      final client = _client ??= _newClient();
      await client.emitSignal(
        path: DBusObjectPath('/org/neopbx/app/badge'),
        interface: 'com.canonical.Unity.LauncherEntry',
        name: 'Update',
        values: [
          const DBusString('application://${DesktopIntegration.desktopId}.desktop'),
          DBusDict.stringVariant({'count': DBusInt64(count), 'count-visible': DBusBoolean(count > 0)}),
        ],
      );
    } on Object {
      // No session bus: no badge.
    }
  }

  Future<void> close() async {
    final c = _client;
    _client = null;
    await c?.close();
  }
}

/// A red disc with the count in white, 32 px, for Windows' overlay.
Future<Uint8List> renderBadge(int count, {int size = 32}) async {
  final recorder = ui.PictureRecorder();
  final canvas = Canvas(recorder);
  final s = size.toDouble();
  canvas.drawCircle(Offset(s / 2, s / 2), s / 2, Paint()..color = const Color(0xFFC0272D));
  final label = count > 9 ? '9+' : '$count';
  final paragraph =
      (ui.ParagraphBuilder(
              ui.ParagraphStyle(
                textAlign: TextAlign.center,
                fontFamily: 'IBM Plex Sans',
                fontWeight: FontWeight.w600,
                fontSize: s * (label.length > 1 ? 0.5 : 0.62),
                height: 1,
              ),
            )
            ..pushStyle(ui.TextStyle(color: const Color(0xFFFFFFFF)))
            ..addText(label))
          .build()
        ..layout(ui.ParagraphConstraints(width: s));
  canvas.drawParagraph(paragraph, Offset(0, (s - paragraph.height) / 2));
  final image = await recorder.endRecording().toImage(size, size);
  try {
    final png = await image.toByteData(format: ui.ImageByteFormat.png);
    return png!.buffer.asUint8List();
  } finally {
    image.dispose();
  }
}

final appBadgeProvider = Provider<AppBadge>((ref) {
  switch (defaultTargetPlatform) {
    case TargetPlatform.windows:
      return PlatformAppBadge(drawn: true);
    case TargetPlatform.macOS:
      return PlatformAppBadge();
    case TargetPlatform.linux:
      final badge = LinuxAppBadge();
      ref.onDispose(() => unawaited(badge.close()));
      return badge;
    default:
      return const NoAppBadge();
  }
});

/// Keeps the badge on the tray's count.
final badgeProvider = Provider<void>((ref) {
  if (!isDesktopPlatform) return;
  final badge = ref.watch(appBadgeProvider);
  ref.listen<(int, String)>(trayViewProvider.select((v) => (v.count, v.tooltip)), (prev, next) {
    if (prev?.$1 == next.$1) return;
    unawaited(badge.set(next.$1, description: next.$2).catchError((Object _) {}));
  }, fireImmediately: true);
});
