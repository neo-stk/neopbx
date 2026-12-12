// Fax in the desktop app on Linux against a seeded NeoPBX server whose
// Asterisk is simulated, which plays a sent fax page by page, two seconds to
// negotiate and four seconds a page (docs/fax.md, "A slow fax for
// screenshots and browser tests"); tool/ci_desktop_fax.sh starts it:
//
//   - the Fax entry of the strip lists the seeded faxes of the boxes the
//     person reads, with the box filter (Clara reads three boxes)
//   - the sender takes six pictures (the file picker is the only part
//     replaced: a person picks files in the system's dialog), shows the
//     pages from the server's preview and sends them
//   - the fax goes out live: the list and the opened fax say "Sending page
//     2 of 6" from the server's fax.changed messages, without a reload
//   - Stop ends it mid-page ("Cancelled"), Send again sends it whole, and it
//     ends sent
import 'dart:typed_data';
import 'dart:ui' as ui;

import 'package:flutter/widgets.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:integration_test/integration_test.dart';
import 'package:neopbx/app/app.dart';
import 'package:neopbx/app/providers.dart';
import 'package:neopbx/core/storage/stores.dart';
import 'package:neopbx/features/fax/fax_files.dart';
import 'package:neopbx/features/fax/fax_models.dart';

const _serverUrl = String.fromEnvironment('NEOPBX_TEST_URL');
const _password = String.fromEnvironment('NEOPBX_TEST_PASSWORD');

/// The system's file dialog, the one part a test cannot click: it answers
/// [pages] pictures of fax pages.
class _PickedPages implements FaxFilePlatform {
  _PickedPages(this.pages);

  final List<FaxDocument> pages;

  @override
  Future<List<FaxDocument>> pickFiles() async => pages;

  @override
  Future<List<FaxDocument>> pickPhotos() async => pages;

  @override
  Future<bool> savePdf(String name, Uint8List bytes) async => true;

  @override
  Future<bool> sharePdf(String name, Uint8List bytes) async => true;

  @override
  Future<void> clear() async {}
}

Future<Uint8List> _page(int n) async {
  const w = 620, h = 877;
  final recorder = ui.PictureRecorder();
  final canvas = ui.Canvas(recorder)
    ..drawRect(const ui.Rect.fromLTWH(0, 0, 620, 877), ui.Paint()..color = const ui.Color(0xFFFFFFFF));
  final ink = ui.Paint()..color = const ui.Color(0xFF000000);
  for (var i = 0; i < 18; i++) {
    canvas.drawRect(ui.Rect.fromLTWH(48, 80.0 + i * 40, i.isEven ? 520 : 380 - n * 10, 8), ink);
  }
  final image = await recorder.endRecording().toImage(w, h);
  final data = await image.toByteData(format: ui.ImageByteFormat.png);
  return data!.buffer.asUint8List();
}

void main() {
  IntegrationTestWidgetsFlutterBinding.ensureInitialized();

  Future<void> waitFor(WidgetTester tester, Finder finder, {Duration timeout = const Duration(seconds: 40)}) async {
    final end = DateTime.now().add(timeout);
    while (finder.evaluate().isEmpty) {
      if (DateTime.now().isAfter(end)) {
        // What the screen says, to see where it stands
        final words = [for (final e in find.byType(Text).evaluate()) (e.widget as Text).data ?? '']
            .where((w) => w.trim().isNotEmpty)
            .take(60)
            .join(' | ');
        fail('Timed out after ${timeout.inSeconds}s waiting for $finder. On screen: $words');
      }
      await tester.pump(const Duration(milliseconds: 200));
    }
  }

  Future<void> tapWhenReachable(WidgetTester tester, Finder finder) async {
    await waitFor(tester, finder.hitTestable());
    await tester.tap(finder.hitTestable().first);
    await tester.pump(const Duration(milliseconds: 300));
  }

  testWidgets('desktop: reads faxes, sends one that goes out page by page, stops it and sends it again', (
    tester,
  ) async {
    expect(_serverUrl, isNotEmpty, reason: 'NEOPBX_TEST_URL is required');
    expect(_password, isNotEmpty, reason: 'NEOPBX_TEST_PASSWORD is required');
    final pages = [
      for (var i = 1; i <= 6; i++) FaxDocument(name: 'Seite $i.png', bytes: await _page(i), mediaType: 'image/png'),
    ];

    await tester.pumpWidget(
      ProviderScope(
        retry: (_, _) => null,
        overrides: [
          secretStoreProvider.overrideWithValue(platformSecretStore()),
          preferencesProvider.overrideWithValue(PlatformPreferencesStore()),
          faxFilePlatformProvider.overrideWithValue(_PickedPages(pages)),
        ],
        child: const NeoPbxApp(),
      ),
    );
    addTearDown(() async {
      await tester.pumpWidget(const SizedBox.shrink());
      await tester.pump(const Duration(seconds: 1));
    });
    await tester.pump(const Duration(milliseconds: 500));

    // Sign in as Clara Fernhill.
    await waitFor(tester, find.byKey(const ValueKey('address')));
    await tester.enterText(find.byKey(const ValueKey('address')), _serverUrl);
    await tester.pump(const Duration(milliseconds: 200));
    await tapWhenReachable(tester, find.text('Continue'));
    await waitFor(tester, find.byKey(const ValueKey('password')));
    await tester.enterText(find.byKey(const ValueKey('username')), 'e2e_owner');
    await tester.enterText(find.byKey(const ValueKey('password')), _password);
    await tester.pump(const Duration(milliseconds: 200));
    await tapWhenReachable(tester, find.text('Sign in'));
    await tapWhenReachable(tester, find.text('Skip'));
    await waitFor(tester, find.byKey(const ValueKey('strip')));

    // 1. Fax in the strip: the seeded faxes, and the filter of her boxes.
    await tapWhenReachable(tester, find.byKey(const ValueKey('strip-fax')));
    await waitFor(tester, find.byKey(const ValueKey('fax-list')));
    await waitFor(tester, find.byKey(const ValueKey('fax-box-filter')));
    expect(
      find.byWidgetPredicate(
        (w) => w.key is ValueKey<String> && (w.key! as ValueKey<String>).value.startsWith('fax-row-'),
      ),
      findsWidgets,
      reason: 'the seeded faxes',
    );

    // 2. The sender: six pages, the server's preview, Send.
    await tapWhenReachable(tester, find.byKey(const ValueKey('fax-new')));
    await waitFor(tester, find.byKey(const ValueKey('fax-to')));
    await tester.enterText(find.byKey(const ValueKey('fax-to')), '030 23125950');
    // In the narrow window the buttons are further down the sender.
    await tester.dragUntilVisible(
      find.byKey(const ValueKey('fax-add-files')),
      find.byType(ListView).last,
      const Offset(0, -200),
    );
    await tapWhenReachable(tester, find.byKey(const ValueKey('fax-add-files')));
    // The server's preview counted the six pages.
    await waitFor(tester, find.text('Send 6 pages'));
    await tapWhenReachable(tester, find.byKey(const ValueKey('fax-send')));

    // 3. Live: the page going out, from the server's messages.
    await waitFor(tester, find.textContaining(RegExp(r'^Sending page 2 of 6, ')), timeout: const Duration(seconds: 60));

    // 4. Open it and stop it mid-page.
    await tapWhenReachable(tester, find.textContaining(RegExp(r'^Sending page \d of 6, ')));
    await tapWhenReachable(tester, find.byKey(const ValueKey('fax-stop')));
    await tapWhenReachable(tester, find.byKey(const ValueKey('fax-cancel-confirm')));
    await waitFor(tester, find.text('Cancelled'));
    expect(find.byKey(const ValueKey('fax-stop')), findsNothing);

    // 5. Send it again, whole, and let it go out.
    await tapWhenReachable(tester, find.byKey(const ValueKey('fax-send-again')));
    await waitFor(tester, find.textContaining(RegExp(r'^Sending page 1 of 6, ')), timeout: const Duration(seconds: 60));
    await waitFor(tester, find.textContaining(RegExp(r'^Sending page 6 of 6, ')), timeout: const Duration(seconds: 60));
    final end = DateTime.now().add(const Duration(seconds: 60));
    while (find.textContaining(RegExp(r'^Sending page')).evaluate().isNotEmpty) {
      if (DateTime.now().isAfter(end)) fail('the fax never ended');
      await tester.pump(const Duration(milliseconds: 250));
    }
    expect(find.byKey(const ValueKey('fax-send-again')), findsNothing, reason: 'a fax that went out is sent');
    expect(find.byKey(const ValueKey('fax-pages')), findsOneWidget, reason: 'its pages are there to read');
  });
}
