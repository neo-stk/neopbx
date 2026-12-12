import 'dart:ui' as ui;

import 'package:flutter/foundation.dart';
import 'package:flutter/painting.dart';
import 'package:flutter/services.dart';

import 'tray_model.dart';

/// The tray icon as the systems take it: PNG (Windows, macOS) and raw RGBA
/// (Linux's StatusNotifierItem).
@immutable
class TrayIconImage {
  const TrayIconImage({required this.size, required this.png, required this.rgba});

  final int size;
  final Uint8List png;
  final Uint8List rgba;
}

/// Which mark fits the tray's background.
enum TrayMarkTone {
  /// The dark mark, for a light taskbar.
  onLight,

  /// The light mark, for a dark taskbar or panel.
  onDark,
}

/// The call lamp's colours (the design's lime and red).
const _inCall = Color(0xFF4D8F06);
const _ringing = Color(0xFFC0272D);

/// Loads the mono mark (`assets/logo/mark-mono-on-*-64.png`, from the
/// branding repository unchanged).
Future<ui.Image> loadTrayMark(TrayMarkTone tone, {AssetBundle? bundle}) async {
  final name = tone == TrayMarkTone.onLight ? 'mark-mono-on-light-64.png' : 'mark-mono-on-dark-64.png';
  final data = await (bundle ?? rootBundle).load('assets/logo/$name');
  final codec = await ui.instantiateImageCodec(data.buffer.asUint8List());
  return (await codec.getNextFrame()).image;
}

/// Draws the mark with the call lamp at its lower corner (lime in a call,
/// red while a call rings, off on [lampOn] false for the blink) and the
/// count at its upper corner. The mark itself stays as it is. [shapeOnly]
/// is for macOS's menu bar, which draws an icon from its shape alone.
Future<TrayIconImage> renderTrayIcon({
  required ui.Image mark,
  required TrayLook look,
  required int count,
  bool lampOn = true,
  Color countColor = const Color(0xFFC0272D),
  bool shapeOnly = false,
  int size = 64,
}) async {
  final recorder = ui.PictureRecorder();
  final canvas = Canvas(recorder);
  final s = size.toDouble();
  canvas.saveLayer(Rect.fromLTWH(0, 0, s, s), Paint());
  canvas.drawImageRect(
    mark,
    Rect.fromLTWH(0, 0, mark.width.toDouble(), mark.height.toDouble()),
    Rect.fromLTWH(0, 0, s, s),
    Paint()..filterQuality = FilterQuality.medium,
  );

  void badge(Offset centre, double radius, Color color) {
    // A clear ring keeps the badge apart from the mark under it.
    canvas.drawCircle(centre, radius + s * 0.06, Paint()..blendMode = BlendMode.clear);
    canvas.drawCircle(centre, radius, Paint()..color = color);
  }

  if (look != TrayLook.ready && lampOn) {
    badge(Offset(s * 0.78, s * 0.78), s * 0.2, look == TrayLook.ringing ? _ringing : _inCall);
  }
  if (count > 0) {
    final label = count > 9 ? '9+' : '$count';
    final radius = s * 0.24;
    final centre = Offset(s - radius, radius);
    badge(centre, radius, countColor);
    final builder =
        ui.ParagraphBuilder(
            ui.ParagraphStyle(
              textAlign: TextAlign.center,
              fontFamily: 'IBM Plex Sans',
              fontWeight: FontWeight.w600,
              fontSize: radius * (label.length > 1 ? 1.05 : 1.35),
              height: 1,
            ),
          )
          // A shape-only icon (macOS's menu bar) keeps the number as a hole.
          ..pushStyle(
            ui.TextStyle(
              foreground: Paint()
                ..color = const Color(0xFFFFFFFF)
                ..blendMode = shapeOnly ? BlendMode.clear : BlendMode.srcOver,
            ),
          )
          ..addText(label);
    final paragraph = builder.build()..layout(ui.ParagraphConstraints(width: radius * 2));
    canvas.drawParagraph(paragraph, Offset(centre.dx - radius, centre.dy - paragraph.height / 2));
  }
  canvas.restore();

  final image = await recorder.endRecording().toImage(size, size);
  try {
    final png = await image.toByteData(format: ui.ImageByteFormat.png);
    final rgba = await image.toByteData(format: ui.ImageByteFormat.rawStraightRgba);
    return TrayIconImage(size: size, png: png!.buffer.asUint8List(), rgba: rgba!.buffer.asUint8List());
  } finally {
    image.dispose();
  }
}

/// RGBA to the ARGB32 in network byte order of StatusNotifierItem's
/// `IconPixmap`.
Uint8List rgbaToArgb(Uint8List rgba) {
  final out = Uint8List(rgba.length);
  for (var i = 0; i + 3 < rgba.length; i += 4) {
    out[i] = rgba[i + 3];
    out[i + 1] = rgba[i];
    out[i + 2] = rgba[i + 1];
    out[i + 3] = rgba[i + 2];
  }
  return out;
}
