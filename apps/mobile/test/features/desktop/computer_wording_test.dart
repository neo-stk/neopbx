import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:neopbx/design/design.dart';
import 'package:neopbx/features/settings/no_microphone_view.dart';
import 'package:neopbx/l10n/gen/app_localizations.dart';
import 'package:neopbx/l10n/gen/app_localizations_de.dart';
import 'package:neopbx/l10n/gen/app_localizations_en.dart';

/// The desktop app speaks of the computer where a phone's text would speak
/// of the phone (#1194).

Future<void> _pump(WidgetTester tester, Widget child, {Locale locale = const Locale('en')}) => tester.pumpWidget(
  MaterialApp(
    theme: neoTheme(neoLight),
    locale: locale,
    localizationsDelegates: AppLocalizations.localizationsDelegates,
    supportedLocales: AppLocalizations.supportedLocales,
    home: Scaffold(body: child),
  ),
);

void main() {
  testWidgets('a blocked microphone points to the computer\'s settings on a computer', (tester) async {
    await _pump(tester, NoMicrophonePermissionView(onOpenSettings: () {}));
    expect(find.textContaining("computer's settings"), findsOneWidget);
    expect(find.textContaining('phone’s settings'), findsNothing);
  }, variant: TargetPlatformVariant.only(TargetPlatform.linux));

  testWidgets('and on a phone it stays the phone\'s', (tester) async {
    await _pump(tester, NoMicrophonePermissionView(onOpenSettings: () {}));
    expect(find.textContaining('phone’s settings'), findsOneWidget);
  }, variant: TargetPlatformVariant.only(TargetPlatform.android));

  test('no computer sentence speaks of a phone, in English and German', () {
    for (final l10n in [AppLocalizationsEn(), AppLocalizationsDe()]) {
      final texts = [
        l10n.desktopMicText,
        l10n.desktopMoveBack,
        l10n.desktopVoicemailMicDenied,
        l10n.desktopEnrolAccountNote,
        l10n.desktopEnrolReplaceNote('Clara Fernhill'),
        l10n.desktopPasskeyNone,
        l10n.desktopRecoveryText,
        l10n.desktopSetupPasskey,
      ];
      for (final t in texts) {
        // "this phone system" is the PBX and stays; the device is the computer.
        final device = RegExp(r"this phone(?! system)|phone's|phone’s|dies(es|em) telefon\b|des telefons");
        expect(device.hasMatch(t.toLowerCase()), isFalse, reason: t);
        expect(t, anyOf(contains('computer'), contains('Computer')));
      }
    }
  });
}
