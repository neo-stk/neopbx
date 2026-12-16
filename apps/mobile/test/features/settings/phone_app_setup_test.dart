import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:neopbx/core/api/generated/neopbx_api.g.dart' hide Provider;
import 'package:neopbx/design/design.dart';
import 'package:neopbx/features/settings/phone_app_setup.dart';
import 'package:neopbx/l10n/gen/app_localizations.dart';

class _Links implements PhoneSetupLinks {
  int created = 0;
  int cancelled = 0;
  Duration lifetime = const Duration(minutes: 5);

  @override
  Future<AppEnrolment> create() async {
    created++;
    return AppEnrolment(
      link: 'https://pbx.fernhill.example/enrol#v=1&secret=$created${'ab' * 31}',
      expiresAt: DateTime.now().add(lifetime).toUtc().toIso8601String(),
    );
  }

  @override
  Future<void> cancel() async => cancelled++;
}

void main() {
  late _Links links;

  Future<void> pump(WidgetTester tester) async {
    await tester.pumpWidget(
      ProviderScope(
        overrides: [phoneSetupLinksProvider.overrideWithValue(links)],
        child: MaterialApp(
          theme: neoTheme(neoLight),
          localizationsDelegates: AppLocalizations.localizationsDelegates,
          supportedLocales: AppLocalizations.supportedLocales,
          home: const Scaffold(body: SingleChildScrollView(child: PhoneAppSetup())),
        ),
      ),
    );
  }

  setUp(() => links = _Links());

  testWidgets('the computer shows a QR code that sets up the phone app (#530)', (tester) async {
    await pump(tester);
    expect(find.text('Set up the phone app'), findsOneWidget);
    expect(find.byType(QrPicture), findsNothing);

    await tester.tap(find.byKey(const ValueKey('phone-setup-show')));
    await tester.pump();
    expect(links.created, 1);
    expect(find.byType(QrPicture), findsOneWidget);
    expect(find.bySemanticsLabel('Phone app setup QR code'), findsOneWidget);
    expect(find.textContaining('https://pbx.fernhill.example/enrol#v=1'), findsOneWidget);

    await tester.tap(find.byKey(const ValueKey('phone-setup-copy')));
    await tester.pump();

    await tester.tap(find.byKey(const ValueKey('phone-setup-replace')));
    await tester.pump();
    expect(links.created, 2);
    expect(find.textContaining('secret=2'), findsOneWidget);

    await tester.tap(find.byKey(const ValueKey('phone-setup-hide')));
    await tester.pump();
    expect(links.cancelled, 1);
    expect(find.byType(QrPicture), findsNothing);
  });

  testWidgets('an expired code goes and says so', (tester) async {
    links.lifetime = const Duration(seconds: 3);
    await pump(tester);
    await tester.tap(find.byKey(const ValueKey('phone-setup-show')));
    await tester.pump();
    expect(find.byType(QrPicture), findsOneWidget);
    await tester.pump(const Duration(seconds: 4));
    expect(find.byType(QrPicture), findsNothing);
    expect(find.text('The setup link has expired.'), findsOneWidget);
  });
}
