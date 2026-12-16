import 'package:flutter/foundation.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/features/settings/licences_screen.dart';

import '../../support/golden_frame.dart';

void main() {
  // The licence page lists only what ships on this device (#1179, #1193):
  // a desktop plugin's parts on a computer, a phone plugin's on a phone.
  Future<void> pumpOn(WidgetTester tester, TargetPlatform platform) async {
    debugDefaultTargetPlatformOverride = platform;
    await pumpLook(tester, const LicencesScreen(), look: Look.light, height: 2400);
    await tester.pump();
  }

  tearDown(() => debugDefaultTargetPlatformOverride = null);

  testWidgets('a computer lists its desktop packages and not the phone ones', (tester) async {
    await pumpOn(tester, TargetPlatform.linux);
    expect(find.text('file_selector_windows', skipOffstage: false), findsOneWidget);
    expect(find.text('local_auth_android', skipOffstage: false), findsNothing);
    debugDefaultTargetPlatformOverride = null;
  });

  testWidgets('a phone lists its phone packages and not the desktop ones', (tester) async {
    await pumpOn(tester, TargetPlatform.android);
    expect(find.text('local_auth_android', skipOffstage: false), findsOneWidget);
    expect(find.text('file_selector_windows', skipOffstage: false), findsNothing);
    debugDefaultTargetPlatformOverride = null;
  });
}
