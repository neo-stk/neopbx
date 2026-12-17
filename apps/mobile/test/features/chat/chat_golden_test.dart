@Tags(['golden'])
library;

import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:neopbx/core/display_time.dart';
import 'package:neopbx/features/chat/chat_providers.dart';
import 'package:neopbx/features/chat/chat_repository.dart';

import '../../support/harness.dart';

/// Golden tests for the Chat screens across light, dark, 200 % text, tablet split and Arabic RTL.
void main() {
  setUp(() => setDisplayTimeConverter(toUtcDisplayTime));
  tearDown(() => setDisplayTimeConverter(toLocalDisplayTime));

  final fixedNow = DateTime.utc(2026, 12, 7, 9, 45);

  final looks = {'light': (false, 1.0), 'dark': (true, 1.0), 'large': (false, 2.0)};

  for (final e in looks.entries) {
    testWidgets('chat list, ${e.key}', (tester) async {
      final repo = FakeChatRepository.fernhill(referenceNow: fixedNow);
      addTearDown(repo.dispose);
      await pumpApp(
        tester,
        pixelRatio: 1,
        dark: e.value.$1,
        textScale: e.value.$2,
        chatRepositoryFor: (_) => repo,
        overrides: [chatClockProvider.overrideWithValue(() => fixedNow)],
      );
      await tester.tap(find.text('Chat'));
      await tester.pumpAndSettle();
      await expectLater(find.byType(MaterialApp), matchesGoldenFile('goldens/chat-list-${e.key}.png'));
    });

    testWidgets('chat conversation, ${e.key}', (tester) async {
      final repo = FakeChatRepository.fernhill(referenceNow: fixedNow);
      addTearDown(repo.dispose);
      await pumpApp(
        tester,
        pixelRatio: 1,
        dark: e.value.$1,
        textScale: e.value.$2,
        chatRepositoryFor: (_) => repo,
        overrides: [chatClockProvider.overrideWithValue(() => fixedNow)],
      );
      await tester.tap(find.text('Chat'));
      await tester.pumpAndSettle();
      await tester.tap(find.text('Jonas Weber'));
      await tester.pumpAndSettle();
      await expectLater(find.byType(MaterialApp), matchesGoldenFile('goldens/chat-thread-${e.key}.png'));
    });
  }

  for (final dark in [false, true]) {
    testWidgets('chat tablet split, ${dark ? 'dark' : 'light'}', (tester) async {
      final repo = FakeChatRepository.fernhill(referenceNow: fixedNow);
      addTearDown(repo.dispose);
      await pumpApp(
        tester,
        size: const Size(1180, 820),
        pixelRatio: 1,
        dark: dark,
        chatRepositoryFor: (_) => repo,
        overrides: [chatClockProvider.overrideWithValue(() => fixedNow)],
      );
      await tester.tap(find.text('Chat'));
      await tester.pumpAndSettle();
      await expectLater(
        find.byType(MaterialApp),
        matchesGoldenFile('goldens/chat-tablet-split-${dark ? 'dark' : 'light'}.png'),
      );
    });
  }

  for (final dark in [false, true]) {
    testWidgets('chat offered by a queue, ${dark ? 'dark' : 'light'}', (tester) async {
      final repo = FakeChatRepository.fernhill(referenceNow: fixedNow, offered: true);
      addTearDown(repo.dispose);
      await pumpApp(
        tester,
        pixelRatio: 1,
        dark: dark,
        chatRepositoryFor: (_) => repo,
        overrides: [chatClockProvider.overrideWithValue(() => fixedNow)],
      );
      await tester.tap(find.text('Chat'));
      await tester.pumpAndSettle();
      await tester.tap(find.text('Nordlicht Bäckerei'));
      await tester.pumpAndSettle();
      await expectLater(
        find.byType(MaterialApp),
        matchesGoldenFile('goldens/chat-offered-${dark ? 'dark' : 'light'}.png'),
      );
    });
  }

  testWidgets('chat conversation right to left, Arabic', (tester) async {
    final repo = FakeChatRepository.fernhill(referenceNow: fixedNow);
    addTearDown(repo.dispose);
    await pumpApp(
      tester,
      pixelRatio: 1,
      locale: const Locale('ar'),
      chatRepositoryFor: (_) => repo,
      overrides: [chatClockProvider.overrideWithValue(() => fixedNow)],
    );
    await tester.tap(find.byIcon(Icons.chat_bubble_outline));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Jonas Weber'));
    await tester.pumpAndSettle();
    await expectLater(find.byType(MaterialApp), matchesGoldenFile('goldens/chat-thread-ar.png'));
  });
}
