import 'package:flutter/rendering.dart' show RenderParagraph;
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:neopbx/design/design.dart';

/// A phone number in a list's second line is whole or not there; the words
/// beside it may be cut at their end (the owner's rule after the third
/// desktop preview: "Eingehend, +49 30 2312…" was useless).
void main() {
  Future<void> pumpLine(WidgetTester tester, double width, NumberLine line) => tester.pumpWidget(
    MaterialApp(
      theme: neoTheme(neoLight),
      home: Scaffold(
        body: Center(
          child: SizedBox(width: width, child: line),
        ),
      ),
    ),
  );

  bool cut(WidgetTester tester, String text) => tester.renderObject<RenderParagraph>(find.text(text)).didExceedMaxLines;

  testWidgets('a long company is cut at its end, the number stays whole', (tester) async {
    await pumpLine(
      tester,
      240,
      const NumberLine(before: 'Hausverwaltung Kranich und Söhne GmbH', number: '+49 30 23125 995'),
    );
    expect(find.text('+49 30 23125 995'), findsOneWidget);
    expect(cut(tester, '+49 30 23125 995'), isFalse);
    expect(cut(tester, 'Hausverwaltung Kranich und Söhne GmbH, '), isTrue);
  });

  testWidgets('a line after the number is cut, never the number', (tester) async {
    await pumpLine(tester, 200, const NumberLine(number: '+49 30 23125 995', after: 'Sales and customer service'));
    expect(cut(tester, '+49 30 23125 995'), isFalse);
    expect(cut(tester, ', Sales and customer service'), isTrue);
  });

  testWidgets('where the number does not fit, it is left out rather than cut', (tester) async {
    await pumpLine(tester, 60, const NumberLine(number: '+49 30 23125 995', before: 'Acme'));
    expect(find.text('+49 30 23125 995'), findsNothing);
    expect(find.text('Acme'), findsOneWidget);
    expect(tester.takeException(), isNull);
  });

  testWidgets('where only the number fits, the word beside it goes instead of leaving a gap', (tester) async {
    // Room for the number and two or three letters more: no stub of the company.
    await pumpLine(tester, 150, const NumberLine(before: 'Sophie Albers GmbH', number: '+49 30 23125 230'));
    expect(find.text('+49 30 23125 230'), findsOneWidget);
    expect(find.textContaining('Sophie'), findsNothing);
    final number = tester.getRect(find.text('+49 30 23125 230'));
    final line = tester.getRect(find.byType(NumberLine));
    expect(number.left, line.left, reason: 'the number starts the line');
  });
}
