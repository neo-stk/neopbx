import 'dart:async';
import 'dart:io';

import 'dart:ui' as ui;

import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';

import '../../core/platform/desktop_platform.dart';
import '../../design/design.dart';
import '../../l10n/l10n.dart';
import '../chat/chat_models.dart';
import '../chat/chat_platform.dart';
import '../chat/chat_providers.dart';
import 'fax_image.dart';
import 'fax_models.dart';

/// Why a scan could not start.
/// Why a scan could not start: no camera, the camera turned off for NeoPBX
/// (Android's permission, refused once or for good), or anything else.
enum FaxScanProblem { noCamera, cameraOff, failed }

FaxScanProblem _problemOf(PlatformException e) => switch (e.code) {
  'camera_unavailable' => FaxScanProblem.noCamera,
  'camera_denied' => FaxScanProblem.cameraOff,
  _ => FaxScanProblem.failed,
};

class FaxScanException implements Exception {
  const FaxScanException(this.problem);

  final FaxScanProblem problem;
}

/// Scans paper into fax pages with the phone's camera: several pages in one
/// go, the edges found and straightened, black and white that stays
/// readable. Each page is a PNG [FaxDocument].
abstract interface class FaxScanner {
  /// A scan can be offered here (a phone, not a computer).
  bool get offered;

  /// The pages scanned, first first; empty when the person cancelled.
  /// [firstNumber] numbers the pages' names ("Scan 3").
  Future<List<FaxDocument>> scan(BuildContext context, {required int firstNumber});
}

final faxScannerProvider = Provider<FaxScanner>(
  (ref) => PlatformFaxScanner(camera: CameraFaxScanner(ref.watch(chatPlatformProvider))),
);

/// The system's document scanner where the platform has one the licence
/// rules allow (VisionKit's document camera on iOS), else [camera].
///
/// Android's own document scanner (ML Kit) is part of Google Play services,
/// under Google's terms and not open source: it does not fit the app's
/// licence rules, so Android uses [camera].
class PlatformFaxScanner implements FaxScanner {
  PlatformFaxScanner({required this.camera, MethodChannel? channel})
    : _channel = channel ?? const MethodChannel('org.neopbx.app/fax_scanner');

  final FaxScanner camera;
  final MethodChannel _channel;
  bool? _system;

  @override
  bool get offered => !isDesktopPlatform;

  Future<bool> _hasSystemScanner() async {
    if (_system != null) return _system!;
    if (!Platform.isIOS) return _system = false;
    try {
      return _system = await _channel.invokeMethod<bool>('isSupported') ?? false;
    } on MissingPluginException {
      return _system = false;
    } on PlatformException {
      return _system = false;
    }
  }

  @override
  Future<List<FaxDocument>> scan(BuildContext context, {required int firstNumber}) async {
    if (!await _hasSystemScanner()) {
      if (!context.mounted) return const [];
      return camera.scan(context, firstNumber: firstNumber);
    }
    final List<Object?> paths;
    try {
      paths = await _channel.invokeListMethod<Object?>('scan') ?? const [];
    } on PlatformException catch (e) {
      throw FaxScanException(_problemOf(e));
    }
    final files = [for (final p in paths.whereType<String>()) File(p)];
    try {
      if (!context.mounted) return const [];
      final l10n = context.l10n;
      final out = <FaxDocument>[];
      var n = firstNumber;
      for (final file in files) {
        // The document camera straightened the page already.
        final png = await faxPageFromPhoto(await file.readAsBytes());
        out.add(FaxDocument(name: '${l10n.faxScanName('${n++}')}.png', bytes: png, mediaType: 'image/png'));
      }
      return out;
    } finally {
      // No page stays on the phone, also when the sender closed meanwhile.
      for (final file in files) {
        if (file.existsSync()) await file.delete();
      }
    }
  }
}

/// The plain camera with a crop: a photo, the page's corners found and
/// shown to be moved, then straightened. After each page the camera opens
/// for the next; closing it ends the scan.
class CameraFaxScanner implements FaxScanner {
  const CameraFaxScanner(this._chat);

  final ChatPlatform _chat;

  @override
  bool get offered => !isDesktopPlatform;

  @override
  Future<List<FaxDocument>> scan(BuildContext context, {required int firstNumber}) async {
    final out = <FaxDocument>[];
    var n = firstNumber;
    while (context.mounted) {
      final ChatPickedFile? photo;
      try {
        photo = await _chat.takePhoto();
      } on PlatformException catch (e) {
        // Also after the first page: the pages so far are not the whole scan
        throw FaxScanException(_problemOf(e));
      }
      if (photo == null || !context.mounted) break;
      final Uint8List bytes;
      try {
        bytes = await File(photo.path).readAsBytes();
      } finally {
        await _chat.deleteTemporaryFile(photo.path);
      }
      final gray = await decodeGray(bytes, maxSide: 1600);
      final found = findPageCorners(gray);
      if (!context.mounted) break;
      final result = await Navigator.of(context).push<FaxCropResult>(
        MaterialPageRoute(
          builder: (_) => FaxCropScreen(photo: bytes, corners: found),
        ),
      );
      if (result == null) break;
      if (result.again) continue;
      if (!context.mounted) break;
      final png = await faxPageFromPhoto(bytes, corners: result.corners);
      if (!context.mounted) break;
      out.add(FaxDocument(name: '${context.l10n.faxScanName('${n++}')}.png', bytes: png, mediaType: 'image/png'));
    }
    return out;
  }
}

/// What the crop screen answers: the corners, or take the photo again.
class FaxCropResult {
  const FaxCropResult.use(this.corners) : again = false;
  const FaxCropResult.retake() : corners = null, again = true;

  final PageCorners? corners;
  final bool again;
}

/// The photo with the page's four corners to drag to its edges.
class FaxCropScreen extends StatefulWidget {
  const FaxCropScreen({required this.photo, required this.corners, super.key});

  final Uint8List photo;
  final PageCorners corners;

  @override
  State<FaxCropScreen> createState() => _FaxCropScreenState();
}

class _FaxCropScreenState extends State<FaxCropScreen> {
  late final PageCorners _corners = [...widget.corners];
  Size? _imageSize;

  @override
  void initState() {
    super.initState();
    unawaited(_measure());
  }

  Future<void> _measure() async {
    final buffer = await ui.ImmutableBuffer.fromUint8List(widget.photo);
    final descriptor = await ui.ImageDescriptor.encoded(buffer);
    if (mounted) setState(() => _imageSize = Size(descriptor.width.toDouble(), descriptor.height.toDouble()));
    descriptor.dispose();
    buffer.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final l10n = context.l10n;
    final c = context.neo;
    final size = _imageSize;
    return Scaffold(
      backgroundColor: c.bg,
      body: SafeArea(
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Row(
              children: [
                NeoIconButton(icon: NeoIcons.close, label: l10n.cancel, onPressed: () => Navigator.of(context).pop()),
                Expanded(
                  child: Text(
                    l10n.faxScanCrop,
                    style: NeoText.body.copyWith(color: c.ink2),
                    maxLines: 2,
                    overflow: TextOverflow.ellipsis,
                  ),
                ),
                const SizedBox(width: NeoSpace.s4),
              ],
            ),
            Expanded(
              child: size == null
                  ? const SizedBox.shrink()
                  : Padding(
                      padding: const EdgeInsets.all(NeoSpace.s5),
                      child: Center(
                        child: AspectRatio(
                          aspectRatio: size.width / size.height,
                          child: LayoutBuilder(
                            builder: (context, box) => Stack(
                              clipBehavior: Clip.none,
                              children: [
                                Positioned.fill(
                                  child: Image.memory(widget.photo, fit: BoxFit.fill, gaplessPlayback: true),
                                ),
                                Positioned.fill(child: CustomPaint(painter: _QuadPainter(_corners, c.ink, c.bg))),
                                for (var i = 0; i < 4; i++)
                                  Positioned(
                                    left: _corners[i].x * box.maxWidth - NeoSize.touch / 2,
                                    top: _corners[i].y * box.maxHeight - NeoSize.touch / 2,
                                    child: Semantics(
                                      label: '${i + 1}',
                                      child: GestureDetector(
                                        key: ValueKey('crop-corner-$i'),
                                        behavior: HitTestBehavior.opaque,
                                        onPanUpdate: (d) => setState(() {
                                          final p = _corners[i];
                                          _corners[i] = (
                                            x: (p.x + d.delta.dx / box.maxWidth).clamp(0.0, 1.0),
                                            y: (p.y + d.delta.dy / box.maxHeight).clamp(0.0, 1.0),
                                          );
                                        }),
                                        child: SizedBox(
                                          width: NeoSize.touch,
                                          height: NeoSize.touch,
                                          child: Center(
                                            child: Container(
                                              width: 20,
                                              height: 20,
                                              decoration: BoxDecoration(
                                                color: c.bg,
                                                shape: BoxShape.circle,
                                                border: Border.all(color: c.ink, width: 2),
                                              ),
                                            ),
                                          ),
                                        ),
                                      ),
                                    ),
                                  ),
                              ],
                            ),
                          ),
                        ),
                      ),
                    ),
            ),
            Padding(
              padding: const EdgeInsets.fromLTRB(NeoSpace.s5, 0, NeoSpace.s5, NeoSpace.s4),
              child: Row(
                children: [
                  NeoButton(
                    key: const ValueKey('crop-again'),
                    label: l10n.faxScanAgain,
                    onPressed: () => Navigator.of(context).pop(const FaxCropResult.retake()),
                  ),
                  const Spacer(),
                  NeoButton(
                    key: const ValueKey('crop-use'),
                    label: l10n.faxScanUse,
                    kind: NeoButtonKind.primary,
                    height: 48,
                    onPressed: () => Navigator.of(context).pop(FaxCropResult.use([..._corners])),
                  ),
                ],
              ),
            ),
          ],
        ),
      ),
    );
  }
}

class _QuadPainter extends CustomPainter {
  _QuadPainter(this.corners, this.ink, this.halo);

  final PageCorners corners;
  final Color ink;
  final Color halo;

  @override
  void paint(Canvas canvas, Size size) {
    final path = Path()..moveTo(corners[0].x * size.width, corners[0].y * size.height);
    for (final p in corners.skip(1)) {
      path.lineTo(p.x * size.width, p.y * size.height);
    }
    path.close();
    canvas
      ..drawPath(
        path,
        Paint()
          ..color = halo
          ..style = PaintingStyle.stroke
          ..strokeWidth = 4,
      )
      ..drawPath(
        path,
        Paint()
          ..color = ink
          ..style = PaintingStyle.stroke
          ..strokeWidth = 2,
      );
  }

  @override
  bool shouldRepaint(_QuadPainter old) => old.corners != corners || old.ink != ink;
}

/// A scanner for tests: answers [pages], or throws [problem].
class FakeFaxScanner implements FaxScanner {
  FakeFaxScanner({this.pages = const [], this.problem, this.offered = true});

  List<FaxDocument> pages;
  FaxScanProblem? problem;
  int scans = 0;

  @override
  final bool offered;

  @override
  Future<List<FaxDocument>> scan(BuildContext context, {required int firstNumber}) async {
    scans++;
    if (problem != null) throw FaxScanException(problem!);
    return pages;
  }
}
