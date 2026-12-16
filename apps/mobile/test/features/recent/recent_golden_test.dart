@Tags(['golden'])
library;

import 'dart:typed_data';
import 'dart:ui' as ui;

import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:neopbx/features/recent/recent_models.dart';
import 'package:neopbx/features/recent/recent_providers.dart';
import 'package:neopbx/features/recent/recent_repository.dart';
import 'package:neopbx/features/recent/recent_screen.dart';
import 'package:neopbx/features/team/pictures.dart';

import '../../support/harness.dart';

void main() {
  final fixedNow = DateTime(2026, 12, 7, 10, 0);
  final looks = {'light': (false, 1.0), 'dark': (true, 1.0), 'large': (false, 2.0)};

  for (final e in looks.entries) {
    testWidgets('recent calls list, ${e.key}', (tester) async {
      await pumpApp(
        tester,
        pixelRatio: 1,
        dark: e.value.$1,
        textScale: e.value.$2,
        overrides: [
          recentRepositoryProvider.overrideWithValue(FakeRecentRepository.sample(now: fixedNow)),
          recentNowProvider.overrideWithValue(() => fixedNow),
        ],
      );
      await tester.tap(find.text('Recent'));
      await tester.pumpAndSettle();
      await expectLater(find.byType(MaterialApp), matchesGoldenFile('goldens/recent-list-${e.key}.png'));
    });

    testWidgets('recent call detail, ${e.key}', (tester) async {
      await pumpApp(
        tester,
        pixelRatio: 1,
        dark: e.value.$1,
        textScale: e.value.$2,
        overrides: [
          recentRepositoryProvider.overrideWithValue(FakeRecentRepository.sample(now: fixedNow)),
          recentNowProvider.overrideWithValue(() => fixedNow),
        ],
      );
      await tester.tap(find.text('Recent'));
      await tester.pumpAndSettle();
      await tester.tap(find.text('Nordlicht Bäckerei'));
      await tester.pumpAndSettle();
      await expectLater(find.byType(MaterialApp), matchesGoldenFile('goldens/recent-detail-${e.key}.png'));
    });
  }

  for (final dark in [false, true]) {
    testWidgets('recent tablet split view, ${dark ? 'dark' : 'light'}', (tester) async {
      await pumpApp(
        tester,
        size: const Size(1180, 820),
        pixelRatio: 1,
        dark: dark,
        overrides: [
          recentRepositoryProvider.overrideWithValue(FakeRecentRepository.sample(now: fixedNow)),
          recentNowProvider.overrideWithValue(() => fixedNow),
        ],
      );
      await expectLater(
        find.byType(MaterialApp),
        matchesGoldenFile('goldens/recent-tablet-${dark ? 'dark' : 'light'}.png'),
      );
    });
  }

  // A colleague's picture with the call's arrow on its corner (#1102): a
  // light and a dark picture, missed, incoming and outgoing, and a number
  // from outside with the plain arrow.
  for (final dark in [false, true]) {
    testWidgets('recent calls with pictures, ${dark ? 'dark' : 'light'}', (tester) async {
      final today = DateTime(2026, 12, 7);
      RecentCallItem item(String id, RecentCallKind kind, String name, String number, int h) => RecentCallItem(
        id: id,
        kind: kind,
        name: name,
        number: number,
        callbackNumber: number,
        startedAt: today.add(Duration(hours: h)),
        talkDuration: kind == RecentCallKind.missed ? Duration.zero : const Duration(minutes: 3),
      );
      late Map<String, Uint8List> pictures;
      await tester.runAsync(() async {
        pictures = {
          '1': await portrait(const Color(0xFFDCE8D2), const Color(0xFF5E7F4A)),
          '3': await portrait(const Color(0xFF2E3440), const Color(0xFFA9B8CF)),
        };
      });
      await pumpApp(
        tester,
        pixelRatio: 2,
        dark: dark,
        size: const Size(390, 560),
        overrides: [
          recentRepositoryProvider.overrideWithValue(
            FakeRecentRepository(
              items: [
                item('c1', RecentCallKind.missed, 'Lea Brandt', '202', 9),
                item('c2', RecentCallKind.incoming, 'Lea Brandt', '202', 8),
                item('c3', RecentCallKind.outgoing, 'Mara Köhler', '205', 7),
                item('c4', RecentCallKind.missed, 'Mara Köhler', '205', 6),
                item('c5', RecentCallKind.incoming, 'Jonas Weber', '203', 5),
                item('c6', RecentCallKind.missed, 'Nordlicht Bäckerei', '+493023125417', 4),
              ],
            ),
          ),
          recentNowProvider.overrideWithValue(() => fixedNow),
          pictureDirectoryProvider.overrideWith(
            (ref) async => const PictureDirectory(
              systemId: 'fernhill',
              versions: {'1': 'v1', '3': 'v1'},
              byNumber: {'202': '1', '205': '3'},
            ),
          ),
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
      expect(find.byType(PictureWithMark), findsNWidgets(4));
      await expectLater(
        find.byType(MaterialApp),
        matchesGoldenFile('goldens/recent-list-pictures-${dark ? 'dark' : 'light'}.png'),
      );
    });
  }
}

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
