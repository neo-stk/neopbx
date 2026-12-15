import 'package:flutter/rendering.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:neopbx/design/design.dart';

void main() {
  testWidgets('FilterChips at the smallest window with large text: every filter whole, none past the edge (#1454)', (
    tester,
  ) async {
    await tester.pumpWidget(
      MaterialApp(
        theme: neoTheme(neoLight),
        home: MediaQuery(
          data: const MediaQueryData(textScaler: TextScaler.linear(1.5)),
          child: Scaffold(
            body: Align(
              alignment: Alignment.topLeft,
              child: SizedBox(
                width: 416 - 76,
                child: FilterChips<String>(
                  values: const ['all', 'missed', 'incoming', 'outgoing'],
                  selected: 'all',
                  labelOf: (v) => switch (v) {
                    'all' => 'Alle',
                    'missed' => 'Verpasst',
                    'incoming' => 'Eingehend',
                    _ => 'Ausgehend',
                  },
                  onChanged: (_) {},
                ),
              ),
            ),
          ),
        ),
      ),
    );
    await tester.pumpAndSettle();
    for (final word in ['Alle', 'Verpasst', 'Eingehend', 'Ausgehend']) {
      final r = tester.getRect(find.text(word));
      expect(r.right, lessThanOrEqualTo(416 - 76), reason: '$word reaches past the edge');
      final painter = TextPainter(
        text: TextSpan(text: word, style: tester.widget<Text>(find.text(word)).style),
        textDirection: TextDirection.ltr,
        textScaler: const TextScaler.linear(1.5),
      )..layout();
      expect(r.width, greaterThanOrEqualTo(painter.width - 0.5), reason: '$word is cut');
    }
    expect(tester.takeException(), isNull);
  });

  testWidgets('FilterChips lays chips side by side inside a bounded Column and meets tap target guidelines', (
    tester,
  ) async {
    final semantics = tester.ensureSemantics();
    try {
      String? picked;
      await tester.pumpWidget(
        MaterialApp(
          theme: neoTheme(neoLight),
          home: Scaffold(
            body: SizedBox(
              width: 390,
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: [
                  FilterChips<String>(
                    values: const ['all', 'missed', 'incoming', 'outgoing'],
                    selected: 'all',
                    labelOf: (v) => switch (v) {
                      'all' => 'All',
                      'missed' => 'Missed',
                      'incoming' => 'Incoming',
                      _ => 'Outgoing',
                    },
                    onChanged: (v) => picked = v,
                  ),
                ],
              ),
            ),
          ),
        ),
      );
      await tester.pumpAndSettle();

      final allRect = tester.getRect(find.text('All'));
      final missedRect = tester.getRect(find.text('Missed'));
      final incomingRect = tester.getRect(find.text('Incoming'));
      expect(allRect.top, closeTo(missedRect.top, 2), reason: 'All and Missed must sit on the same row');
      expect(missedRect.top, closeTo(incomingRect.top, 2), reason: 'Missed and Incoming must sit on the same row');
      expect(allRect.right, lessThan(missedRect.left));

      final allChip = tester.getRect(find.bySemanticsLabel('All'));
      expect(allChip.width, lessThan(120), reason: 'chip must not stretch to full column width');

      await expectLater(tester, meetsGuideline(labeledTapTargetGuideline));
      await expectLater(tester, meetsGuideline(iOSTapTargetGuideline));

      await tester.tap(find.bySemanticsLabel('Missed'));
      expect(picked, 'missed');
    } finally {
      semantics.dispose();
    }
  });

  testWidgets('NeoTextField disables keyboard suggestions for visiblePassword fields such as recovery codes', (
    tester,
  ) async {
    await tester.pumpWidget(
      MaterialApp(
        theme: neoTheme(neoLight),
        home: const Scaffold(
          body: NeoTextField(label: 'Recovery code', keyboardType: TextInputType.visiblePassword),
        ),
      ),
    );
    final textField = tester.widget<TextField>(find.byType(TextField));
    expect(textField.enableSuggestions, isFalse);
    expect(textField.autocorrect, isFalse);
  });

  testWidgets('NeoTopBar gives the phone system picker full available width without truncating Fernhill IT', (
    tester,
  ) async {
    await tester.pumpWidget(
      MaterialApp(
        theme: neoTheme(neoLight),
        home: Scaffold(
          body: SizedBox(
            width: 390,
            child: NeoTopBar(
              logoLabel: 'NeoPBX',
              system: PickerButton(
                label: 'Fernhill IT',
                semanticLabel: 'Phone system: Fernhill IT. Switch',
                onPressed: () {},
              ),
              settings: NeoIconButton(icon: NeoIcons.settings, label: 'Settings', onPressed: () {}),
            ),
          ),
        ),
      ),
    );
    await tester.runAsync(
      () => precacheImage(const AssetImage('assets/logo/logo-on-light-128h.png'), tester.element(find.byType(NeoLogo))),
    );
    await tester.pumpAndSettle();

    expect(tester.getSize(find.byType(NeoLogo)).width, greaterThan(80));
    final paragraph = tester.renderObject<RenderParagraph>(find.text('Fernhill IT'));
    expect(
      paragraph.didExceedMaxLines,
      isFalse,
      reason: 'Fernhill IT fits inside the 390 px top bar and must not truncate to Fernhill...',
    );
    // Still aligned to the end next to the settings icon.
    final pickerRect = tester.getRect(find.byType(PickerButton));
    final settingsRect = tester.getRect(find.byType(NeoIconButton));
    expect(settingsRect.left - pickerRect.right, closeTo(NeoSpace.s2, 1));
  });
}
