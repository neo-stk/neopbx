import 'dart:io';
import 'dart:typed_data';
import 'dart:ui' as ui;

import 'package:flutter/rendering.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:neopbx/features/recent/recent_models.dart';
import 'package:neopbx/features/recent/recent_providers.dart';
import 'package:neopbx/features/recent/recent_repository.dart';
import 'package:neopbx/features/recent/recent_screen.dart';
import 'package:neopbx/features/team/pictures.dart';
import 'package:neopbx/design/design.dart';

import '../support/harness.dart';

/// An abstract portrait: a head and shoulders in one colour on another. No
/// real person's face.
Future<Uint8List> portrait(Color bg, Color fg) async {
  final recorder = ui.PictureRecorder();
  final canvas = Canvas(recorder);
  const s = 96.0;
  canvas.drawRect(const Rect.fromLTWH(0, 0, s, s), Paint()..color = bg);
  final p = Paint()..color = fg;
  canvas.drawCircle(const Offset(s / 2, s * 0.40), s * 0.20, p);
  canvas.drawOval(Rect.fromCenter(center: const Offset(s / 2, s * 0.98), width: s * 0.78, height: s * 0.62), p);
  final image = await recorder.endRecording().toImage(96, 96);
  return (await image.toByteData(format: ui.ImageByteFormat.png))!.buffer.asUint8List();
}

void main() {
  final now = DateTime(2026, 12, 16, 12, 0);
  final today = DateTime(2026, 12, 16);
  RecentCallItem item(String id, RecentCallKind kind, String name, String number, int h, int m) => RecentCallItem(
    id: id,
    kind: kind,
    name: name,
    number: number,
    callbackNumber: number,
    startedAt: today.add(Duration(hours: h, minutes: m)),
    talkDuration: kind == RecentCallKind.missed ? Duration.zero : const Duration(minutes: 3),
  );
  final items = [
    item('c1', RecentCallKind.missed, 'Lea Brandt', '202', 11, 42),
    item('c2', RecentCallKind.incoming, 'Jonas Weber', '203', 11, 15),
    item('c3', RecentCallKind.outgoing, 'Mara Köhler', '205', 10, 58),
    item('c4', RecentCallKind.missed, 'Nordlicht Bäckerei', '+493023125417', 10, 21),
    item('c5', RecentCallKind.incoming, 'Lea Brandt', '202', 9, 30),
  ];

  for (final concept in ['a', 'b']) {
    testWidgets('recent concept $concept', (tester) async {
      debugRecentPictureConcept = concept == 'b';
      addTearDown(() => debugRecentPictureConcept = false);
      late Map<String, Uint8List> pictures;
      await tester.runAsync(() async {
        pictures = {
          '1': await portrait(const Color(0xFFDCE8D2), const Color(0xFF5E7F4A)),
          '3': await portrait(const Color(0xFFD6E0EE), const Color(0xFF4C6A93)),
        };
      });
      const dir = PictureDirectory(
        systemId: 'fernhill',
        versions: {'1': 'v1', '3': 'v1'},
        byNumber: {'202': '1', '205': '3'},
      );
      final shots = <ui.Image>[];
      for (final dark in [false, true]) {
        await pumpApp(
          tester,
          pixelRatio: 2,
          dark: dark,
          size: const Size(390, 520),
          overrides: [
            recentRepositoryProvider.overrideWithValue(FakeRecentRepository(items: items)),
            recentNowProvider.overrideWithValue(() => now),
            pictureDirectoryProvider.overrideWith((ref) async => dir),
            pictureBytesProvider.overrideWith((ref, r) async => pictures[r.accountId]),
          ],
        );
        await tester.tap(find.text('Recent'));
        await tester.pumpAndSettle();
        await tester.runAsync(() async {
          for (final img in tester.widgetList<Image>(find.byType(Image))) {
            await precacheImage(img.image, tester.element(find.byType(RecentScreen)));
          }
        });
        await tester.pumpAndSettle();
        await tester.runAsync(() async {
          final boundary = tester.renderObject<RenderRepaintBoundary>(
            find.ancestor(of: find.byType(RecentScreen), matching: find.byType(RepaintBoundary)).first,
          );
          shots.add(await boundary.toImage(pixelRatio: 2));
        });
      }
      await tester.runAsync(() async {
        final w = shots[0].width, h = shots[0].height;
        final recorder = ui.PictureRecorder();
        final canvas = Canvas(recorder)
          ..drawRect(Rect.fromLTWH(0, 0, w.toDouble(), h.toDouble()), Paint()..color = neoLight.bg)
          ..drawRect(Rect.fromLTWH(w.toDouble(), 0, w.toDouble(), h.toDouble()), Paint()..color = neoDark.bg)
          ..drawImage(shots[0], Offset.zero, Paint())
          ..drawImage(shots[1], Offset(w.toDouble(), 0), Paint());
        final both = await recorder.endRecording().toImage(w * 2, h);
        final png = await both.toByteData(format: ui.ImageByteFormat.png);
        File('${Directory.systemTemp.path}/recent-concept-$concept.png').writeAsBytesSync(png!.buffer.asUint8List());
      });
    });
  }
}
