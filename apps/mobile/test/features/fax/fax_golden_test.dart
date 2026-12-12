@Tags(['golden'])
library;

import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:neopbx/core/display_time.dart';
import 'package:neopbx/features/fax/fax_files.dart';
import 'package:neopbx/features/fax/fax_models.dart';
import 'package:neopbx/features/fax/fax_providers.dart';
import 'package:neopbx/features/fax/fax_scan.dart';

import '../../support/harness.dart';
import 'fax_samples.dart';

/// The Fax view, an opened fax, a fax going out and the sender on the
/// smallest phone and a large one, in light, dark and at 200 % text: they
/// fit without a box, a card or an overflow.
void main() {
  setUp(() => setDisplayTimeConverter(toUtcDisplayTime));
  tearDown(() => setDisplayTimeConverter(toLocalDisplayTime));

  const screens = {'small': Size(320, 568), 'large': Size(430, 932)};
  const looks = {'light': (false, 1.0), 'dark': (true, 1.0), 'text200': (false, 2.0)};
  const scenes = ['list', 'reader', 'progress', 'sender'];

  for (final scene in scenes) {
    for (final screen in screens.entries) {
      for (final look in looks.entries) {
        // Large text is drawn on the smallest phone, where it is tightest.
        if (look.key == 'text200' && screen.key != 'small') continue;
        final name = 'fax-$scene-${screen.key}-${look.key}';
        testWidgets(name, (tester) async {
          final repo = await sampleRepository(tester);
          final files = FakeFaxFiles()
            ..nextFiles = [FaxDocument(name: 'Bestellung 1042.pdf', bytes: repo.pagePng, mediaType: 'application/pdf')];
          await pumpApp(
            tester,
            size: screen.value,
            pixelRatio: 1,
            dark: look.value.$1,
            textScale: look.value.$2,
            faxRepository: repo,
            faxFiles: files,
            faxScanner: FakeFaxScanner(),
            overrides: [faxClockProvider.overrideWithValue(() => faxNow)],
          );
          await tester.tap(find.text('Voicemail').last);
          await tester.pumpAndSettle();
          await tester.tap(find.byKey(const ValueKey('messages-switch-fax')));
          await tester.pumpAndSettle();
          switch (scene) {
            case 'reader':
              await tester.tap(find.byKey(const ValueKey('fax-row-40')));
            case 'progress':
              await tester.tap(find.byKey(const ValueKey('fax-row-41')));
            case 'sender':
              await tester.tap(find.byKey(const ValueKey('fax-new')));
              await tester.pumpAndSettle();
              await tester.enterText(find.byKey(const ValueKey('fax-to')), '030 23125950');
              await tester.dragUntilVisible(
                find.byKey(const ValueKey('fax-add-files')),
                find.byType(ListView).last,
                const Offset(0, -200),
              );
              await tester.tap(find.byKey(const ValueKey('fax-add-files')));
              await tester.pump(const Duration(milliseconds: 500));
              FocusManager.instance.primaryFocus?.unfocus();
          }
          await tester.pumpAndSettle();
          await settleImages(tester);
          expect(tester.takeException(), isNull, reason: '$scene overflowed on ${screen.key}, ${look.key}');
          await expectLater(find.byType(MaterialApp), matchesGoldenFile('goldens/$name.png'));
        });
      }
    }
  }
}
