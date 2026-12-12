import 'dart:async';

import 'package:flutter/rendering.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:neopbx/app/providers.dart';
import 'package:neopbx/app/router.dart';
import 'package:neopbx/core/platform/desktop_window.dart';
import 'package:neopbx/features/chat/chat_repository.dart';
import 'package:neopbx/features/contacts/contacts_providers.dart';
import 'package:neopbx/features/contacts/contacts_repository.dart';
import 'package:neopbx/features/desktop/desktop_integration.dart';
import 'package:neopbx/features/desktop/desktop_providers.dart';
import 'package:neopbx/features/desktop/strip/strip_state.dart';
import 'package:neopbx/features/dialpad/dial_controller.dart';
import 'package:neopbx/features/dialpad/dial_screen.dart';
import 'package:neopbx/features/recent/recent_providers.dart';
import 'package:neopbx/features/recent/recent_repository.dart';
import 'package:neopbx/features/shell/home_shell.dart';
import 'package:neopbx/features/status/status_view.dart';
import 'package:neopbx/features/team/team_providers.dart';
import 'package:neopbx/features/team/team_repository.dart';
import 'package:neopbx/features/voicemail/voicemail_providers.dart';
import 'package:neopbx/features/voicemail/voicemail_repository.dart';
import 'package:neopbx/l10n/gen/app_localizations.dart';

import '../../support/harness.dart';

/// Every list of the desktop app, and its dial pad, at the window's smallest width
/// (`windowMinimumSize`), in every
/// language: no row runs over, and a phone number is whole or not there.
/// After the third preview the German Recent list at 125 % showed
/// "Eingehend, +49 30 2312…", a number nobody can call back.

/// The window at its smallest width, tall enough to hold every sample row.
const _size = Size(416, 1000);

const _desktop = TargetPlatformVariant(<TargetPlatform>{TargetPlatform.linux});

/// Six digits or more with single spaces between them: a phone number as
/// the app writes one ("030 23125 234", "+49 30 23125 000").
final _number = RegExp(r'\+?\d(?: ?\d){5,}');

Future<void> _settle(WidgetTester tester) async {
  for (var i = 0; i < 10; i++) {
    await tester.pump(const Duration(milliseconds: 100));
  }
}

/// What is wrong with the numbers on screen, and words squeezed to nothing;
/// empty when all is well.
/// Counts the numbers it saw into [seen].
List<String> _cutNumbers(WidgetTester tester, Rect view, List<String> seen) {
  final faults = <String>[];
  for (final element in find.byType(RichText).evaluate()) {
    final paragraph = element.renderObject;
    if (paragraph is! RenderParagraph || !paragraph.attached || !paragraph.hasSize) continue;
    final text = paragraph.text.toPlainText();
    final box = MatrixUtils.transformRect(paragraph.getTransformTo(null), Offset.zero & paragraph.size);
    // Off screen in a scrolled list.
    if (box.top >= view.bottom || box.bottom <= view.top) continue;
    // Words squeezed until no letter is left: an empty gap in the row.
    final em = paragraph.text.style?.fontSize ?? 14;
    if (paragraph.didExceedMaxLines && paragraph.size.width < 2 * em) {
      faults.add('"$text" is squeezed to ${paragraph.size.width.toStringAsFixed(1)} px');
    }
    final match = _number.firstMatch(text);
    if (match == null) continue;
    seen.add(match.group(0)!);
    if (paragraph.didExceedMaxLines) faults.add('"$text" is cut off with an ellipsis');
    final needed = paragraph.getMaxIntrinsicWidth(double.infinity);
    if (paragraph.maxLines == 1 && needed > paragraph.size.width + 0.5) {
      faults.add('"$text" needs ${needed.toStringAsFixed(1)} px and has ${paragraph.size.width.toStringAsFixed(1)}');
    }
    if (box.right > view.right + 0.5 || box.left < view.left - 0.5) faults.add('"$text" runs past the window: $box');
  }
  return faults;
}

void main() {
  final cases = <(Locale, double)>[
    for (final locale in AppLocalizations.supportedLocales) (locale, 1.0),
    // The longest words, and a large text size, in the narrowest window.
    for (final tag in const ['de', 'fi', 'hu', 'ru', 'uk', 'pl']) ...[
      if (AppLocalizations.supportedLocales.any((l) => l.languageCode == tag)) (Locale(tag), 1.5),
    ],
  ];

  for (final (locale, scale) in cases) {
    testWidgets('lists in ${locale.toLanguageTag()} at text ${scale}x keep their numbers whole', (tester) async {
      final container = await pumpApp(
        tester,
        size: _size,
        pixelRatio: 1.25,
        textScale: scale,
        locale: locale,
        extraPrefs: const {'desktop.dock': 'false'},
        includeVoicemailDefaults: false,
        chatRepositoryFor: (_) => FakeChatRepository.fernhill(referenceNow: DateTime(2026, 12, 7, 10)),
        overrides: [
          desktopWindowProvider.overrideWithValue(FixedDesktopWindow(const DockCapabilities(DockMode.appBar))),
          desktopIntegrationProvider.overrideWithValue(
            DesktopIntegration(platform: TargetPlatform.android, environment: const {}),
          ),
          recentRepositoryProvider.overrideWithValue(FakeRecentRepository.sample(now: DateTime(2026, 12, 7, 10))),
          contactsRepositoryProvider.overrideWithValue(FakeContactsRepository.sample()),
          teamRepositoryProvider.overrideWithValue(FakeTeamRepository.sample()),
          voicemailRepositoryProvider.overrideWith((ref) {
            final repo = FakeVoicemailRepository.fernhill();
            ref.onDispose(() => unawaited(repo.dispose()));
            return repo;
          }),
        ],
      );
      await _settle(tester);
      final view = Offset.zero & _size;
      final seen = <String, List<String>>{};
      for (final section in const [
        StripSection.recent,
        StripSection.team,
        StripSection.contacts,
        StripSection.voicemail,
        StripSection.chat,
      ]) {
        container.read(stripProvider.notifier).show(section);
        await _settle(tester);
        final numbers = seen[section.name] = [];
        final faults = _cutNumbers(tester, view, numbers);
        expect(faults, isEmpty, reason: '${section.name}: ${faults.join('; ')}');
        // A row that runs over its room is reported as an exception.
        expect(tester.takeException(), isNull, reason: '${section.name} runs over');
      }
      // The dial pad, the desktop's start page: one field on a computer (the
      // column's, no "Name or number" again under it), nothing cut off, and a
      // long number typed on the pad whole.
      container.read(stripProvider.notifier).show(StripSection.recent);
      await _settle(tester);
      container.read(routerProvider).go(HomeTab.dial.path);
      await _settle(tester);
      expect(find.byType(DialScreen), findsOneWidget);
      expect(find.text(lookupAppLocalizations(locale).dialPlaceholder), findsNothing);
      for (final d in '4930231259991234'.split('')) {
        container.read(dialProvider.notifier).key(d);
      }
      await _settle(tester);
      final dial = _cutNumbers(tester, view, seen['dial'] = []);
      for (final element in find.byType(RichText).evaluate()) {
        final p = element.renderObject;
        if (p is RenderParagraph && p.attached && p.hasSize && p.didExceedMaxLines) {
          dial.add('"${p.text.toPlainText()}" is cut off');
        }
      }
      expect(dial, isEmpty, reason: 'dial pad: ${dial.join('; ')}');
      expect(seen['dial'], isNotEmpty, reason: 'the typed number is on screen');
      expect(tester.takeException(), isNull, reason: 'the dial pad runs over');
      // The status at the left and the extension at the right, as on a
      // phone, where both fit on one line.
      final extension = container.read(activeSystemProvider)?.extension ?? '';
      expect(extension, isNotEmpty);
      final extText = find.text(lookupAppLocalizations(locale).dialExtension(extension));
      final row = find.ancestor(of: extText, matching: find.byType(Wrap)).first;
      final status = tester.getRect(find.byType(StatusPickerButton));
      final ext = tester.getRect(extText);
      final dialWidth = tester.getRect(find.byType(DialScreen)).width;
      expect(tester.getRect(row).width, greaterThan(dialWidth * 0.8), reason: 'the row is as wide as the pad');
      if ((ext.center.dy - status.center.dy).abs() < 4) {
        // At the end of the line: the right, or the left in a language
        // written from right to left.
        final rtl = Directionality.of(tester.element(extText)) == TextDirection.rtl;
        final rowRect = tester.getRect(row);
        expect(
          rtl ? ext.left : ext.right,
          closeTo(rtl ? rowRect.left : rowRect.right, 1),
          reason: 'the extension at the end',
        );
      }

      // The check saw numbers; a list that drops every number passes it
      // only at a large text size.
      if (scale == 1.0) {
        for (final section in const ['recent', 'contacts']) {
          expect(seen[section], isNotEmpty, reason: '$section shows no number in ${locale.toLanguageTag()}');
        }
      }
    }, variant: _desktop);
  }
}
