@Tags(['shots'])
library;

import 'dart:async';
import 'dart:io';
import 'dart:typed_data';
import 'dart:ui' as ui;

import 'package:flutter_riverpod/misc.dart' show Override;
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:neopbx/core/display_time.dart';
import 'package:neopbx/core/platform/desktop_window.dart';
import 'package:neopbx/features/calls/call_providers.dart';
import 'package:neopbx/features/calls/call_state.dart';
import 'package:neopbx/features/desktop/desktop_integration.dart';
import 'package:neopbx/features/desktop/desktop_providers.dart';
import 'package:neopbx/features/desktop/strip/strip_state.dart';
import 'package:neopbx/features/fax/fax_files.dart';
import 'package:neopbx/features/fax/fax_image.dart';
import 'package:neopbx/features/fax/fax_models.dart';
import 'package:neopbx/features/fax/fax_providers.dart';
import 'package:neopbx/features/fax/fax_repository.dart';
import 'package:neopbx/features/fax/fax_scan.dart';

import '../../support/harness.dart';
import 'fax_samples.dart';

/// Pictures of the fax screens for the pull request, drawn by the app's own
/// widgets with the sample faxes, at twice the size. Only when
/// NEOPBX_FAX_SHOTS names a folder:
///
///   NEOPBX_FAX_SHOTS=/tmp/shots flutter test --tags shots test/features/fax/fax_shots_test.dart
void main() {
  final out = Platform.environment['NEOPBX_FAX_SHOTS'] ?? '';
  setUp(() => setDisplayTimeConverter(toUtcDisplayTime));
  tearDown(() => setDisplayTimeConverter(toLocalDisplayTime));

  Future<void> shoot(WidgetTester tester, String name) async {
    await tester.pumpAndSettle();
    await settleImages(tester);
    final element = find.byType(MaterialApp).evaluate().first;
    await tester.runAsync(() async {
      final image = await captureImage(element);
      final data = await image.toByteData(format: ui.ImageByteFormat.png);
      File('$out/$name.png').writeAsBytesSync(data!.buffer.asUint8List());
    });
  }

  Future<FakeFaxRepository> pump(
    WidgetTester tester, {
    required bool dark,
    Size size = const Size(390, 844),
    List<Override> overrides = const [],
    FakeFaxFiles? files,
  }) async {
    final repo = await sampleRepository(tester);
    await pumpApp(
      tester,
      size: size,
      pixelRatio: 2,
      dark: dark,
      faxRepository: repo,
      faxScanner: FakeFaxScanner(),
      faxFiles: files,
      overrides: [faxClockProvider.overrideWithValue(() => faxNow), ...overrides],
    );
    return repo;
  }

  Future<void> openFax(WidgetTester tester) async {
    await tester.tap(
      find.byKey(const Key('voicemail_tab_badge')).hitTestable().evaluate().isEmpty
          ? find.bySemanticsLabel(RegExp('^Voicemail')).last
          : find.byKey(const Key('voicemail_tab_badge')),
    );
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const ValueKey('messages-switch-fax')));
    await tester.pumpAndSettle();
  }

  for (final dark in [false, true]) {
    final look = dark ? 'dark' : 'light';

    testWidgets('phone list $look', (tester) async {
      await pump(tester, dark: dark);
      await openFax(tester);
      await shoot(tester, 'phone-list-$look');
    }, skip: out.isEmpty);

    testWidgets('phone reader $look', (tester) async {
      await pump(tester, dark: dark);
      await openFax(tester);
      await tester.tap(find.byKey(const ValueKey('fax-row-40')));
      await shoot(tester, 'phone-reader-$look');
    }, skip: out.isEmpty);

    testWidgets('phone progress $look', (tester) async {
      await pump(tester, dark: dark);
      await openFax(tester);
      await tester.tap(find.byKey(const ValueKey('fax-row-41')));
      await shoot(tester, 'phone-progress-$look');
    }, skip: out.isEmpty);

    testWidgets('phone sender $look', (tester) async {
      final files = FakeFaxFiles();
      final repo = await pump(tester, dark: dark, files: files);
      files.nextFiles = [
        FaxDocument(name: 'Bestellung 1042.pdf', bytes: repo.pagePng, mediaType: 'application/pdf'),
        FaxDocument(name: 'Scan 1.png', bytes: repo.pagePng, mediaType: 'image/png'),
      ];
      await openFax(tester);
      await tester.tap(find.byKey(const ValueKey('fax-new')));
      await tester.pumpAndSettle();
      await tester.enterText(find.byKey(const ValueKey('fax-to')), '030 23125950');
      await tester.tap(find.byKey(const ValueKey('fax-add-files')));
      await tester.pump(const Duration(milliseconds: 500));
      await tester.pumpAndSettle();
      FocusManager.instance.primaryFocus?.unfocus();
      await shoot(tester, 'phone-sender-$look');
    }, skip: out.isEmpty);
  }

  for (final dark in [false, true]) {
    final look = dark ? 'dark' : 'light';

    testWidgets('phone fax call $look', (tester) async {
      await pump(
        tester,
        dark: dark,
        overrides: [
          callStateSourceProvider.overrideWithValue(
            _FixedCall(
              const CallViewState(
                party: CallParty(name: 'Nordlicht Bäckerei', number: '+49 30 23125 417'),
                phase: CallPhase.active,
                elapsed: Duration(seconds: 48),
                fax: CallFax(incoming: true, boxName: 'Clara Fernhill', stage: 'connected', page: 2, pagesDone: 1),
              ),
            ),
          ),
        ],
      );
      await shoot(tester, 'phone-call-$look');
    }, skip: out.isEmpty);

    testWidgets('phone take as fax $look', (tester) async {
      await pump(
        tester,
        dark: dark,
        overrides: [
          callStateSourceProvider.overrideWithValue(
            _FixedCall(
              const CallViewState(
                party: CallParty(name: '+49 30 23125 417'),
                phase: CallPhase.active,
                elapsed: Duration(seconds: 6),
                takeFaxAllowed: true,
              ),
            ),
          ),
        ],
      );
      await shoot(tester, 'phone-takefax-$look');
    }, skip: out.isEmpty);

    testWidgets('phone scan $look', (tester) async {
      await pump(tester, dark: dark);
      final photo = (await tester.runAsync(_deskPhoto))!;
      final gray = (await tester.runAsync(() => decodeGray(photo)))!;
      final corners = findPageCorners(gray);
      final nav = Navigator.of(tester.element(find.byType(Scaffold).first));
      unawaited(
        nav.push(
          MaterialPageRoute<void>(
            builder: (_) => FaxCropScreen(photo: photo, corners: corners),
          ),
        ),
      );
      await tester.pumpAndSettle();
      await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 300)));
      await tester.pumpAndSettle();
      await shoot(tester, 'phone-scan-$look');
    }, skip: out.isEmpty);
  }

  testWidgets(
    'desktop window',
    (tester) async {
      await pump(
        tester,
        dark: false,
        size: const Size(900, 760),
        overrides: [
          desktopWindowProvider.overrideWithValue(FixedDesktopWindow(const DockCapabilities(DockMode.appBar))),
          desktopIntegrationProvider.overrideWithValue(
            DesktopIntegration(platform: TargetPlatform.android, environment: const {}),
          ),
        ],
      );
      await tester.pump(const Duration(seconds: 1));
      await tester.tap(find.byKey(const ValueKey('strip-fax')));
      await shoot(tester, 'desktop-fax-light');
    },
    skip: out.isEmpty,
    variant: const TargetPlatformVariant({TargetPlatform.linux}),
  );

  // Light and dark side by side, as the pull request shows them. Runs last.
  testWidgets('pairs', (tester) async {
    await tester.runAsync(() async {
      for (final scene in ['list', 'reader', 'progress', 'sender', 'call', 'takefax', 'scan']) {
        final light = File('$out/phone-$scene-light.png');
        final dark = File('$out/phone-$scene-dark.png');
        if (!light.existsSync() || !dark.existsSync()) continue;
        Future<ui.Image> decode(File f) async =>
            (await (await ui.instantiateImageCodec(f.readAsBytesSync())).getNextFrame()).image;
        final a = await decode(light);
        final b = await decode(dark);
        const gap = 48;
        final recorder = ui.PictureRecorder();
        ui.Canvas(recorder)
          ..drawRect(
            ui.Rect.fromLTWH(0, 0, (a.width + gap + b.width).toDouble(), a.height.toDouble()),
            ui.Paint()..color = const ui.Color(0xFF8A8F8C),
          )
          ..drawImage(a, ui.Offset.zero, ui.Paint())
          ..drawImage(b, ui.Offset((a.width + gap).toDouble(), 0), ui.Paint());
        final image = await recorder.endRecording().toImage(a.width + gap + b.width, a.height);
        final data = await image.toByteData(format: ui.ImageByteFormat.png);
        File('$out/phone-$scene.png').writeAsBytesSync(data!.buffer.asUint8List());
      }
    });
  }, skip: out.isEmpty);

  test('the strip sections', () => expect(StripSection.values, contains(StripSection.fax)));
}

class _FixedCall implements CallStateSource {
  _FixedCall(this.current);

  @override
  final CallViewState? current;

  @override
  Stream<CallViewState?> get changes => const Stream.empty();

  @override
  CallActions get actions => CallActions.none;

  @override
  bool get microphoneAllowed => true;
}

/// A sheet of paper photographed at an angle on a dark desk.
Future<Uint8List> _deskPhoto() async {
  const w = 900, h = 1200;
  final recorder = ui.PictureRecorder();
  final canvas = ui.Canvas(recorder)
    ..drawRect(const ui.Rect.fromLTWH(0, 0, 900, 1200), ui.Paint()..color = const ui.Color(0xFF4A4540));
  final sheet = ui.Path()
    ..moveTo(170, 140)
    ..lineTo(760, 200)
    ..lineTo(820, 1080)
    ..lineTo(90, 1010)
    ..close();
  canvas.drawPath(sheet, ui.Paint()..color = const ui.Color(0xFFEDEAE2));
  final ink = ui.Paint()
    ..color = const ui.Color(0xFF26231F)
    ..strokeWidth = 6;
  for (var i = 0; i < 16; i++) {
    final y = 260.0 + i * 44;
    canvas.drawLine(ui.Offset(200 - i * 4.0, y), ui.Offset(i.isEven ? 700 : 560, y + 18), ink);
  }
  final image = await recorder.endRecording().toImage(w, h);
  final data = await image.toByteData(format: ui.ImageByteFormat.png);
  return data!.buffer.asUint8List();
}
