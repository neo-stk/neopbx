import 'package:flutter/widgets.dart';
import 'package:flutter_test/flutter_test.dart';

import 'support/harness.dart';

void main() {
  testWidgets('the app opens on the dial pad of the active phone system', (tester) async {
    await pumpApp(tester);
    expect(find.text('Type a name or number'), findsOneWidget);
    expect(find.text('Fernhill IT'), findsOneWidget);
    expect(find.text('Extension 200'), findsOneWidget);
  });

  testWidgets('without a phone system the app asks for one', (tester) async {
    await pumpApp(tester, systems: []);
    expect(find.text('Add a phone system'), findsWidgets);
    expect(find.text('Type a name or number'), findsNothing);
  });

  testWidgets('a page change on Android draws no page into a picture (#3282)', (tester) async {
    await pumpApp(tester);
    await tester.tap(find.bySemanticsLabel('Settings'));
    var changing = 0;
    for (var i = 0; i < 40; i++) {
      await tester.pump(const Duration(milliseconds: 20));
      final pages = tester.widgetList<SnapshotWidget>(find.byType(SnapshotWidget, skipOffstage: false));
      changing += pages.length;
      expect(pages.where((p) => p.controller.allowSnapshotting), isEmpty);
    }
    expect(changing, isPositive, reason: 'pages changed');
  }, variant: TargetPlatformVariant.only(TargetPlatform.android));
}
