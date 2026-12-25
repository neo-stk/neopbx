import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:neopbx/core/api/api_caller.dart';
import 'package:neopbx/core/api/generated/neopbx_api.g.dart' hide Provider;
import 'package:neopbx/design/design.dart';
import 'package:neopbx/features/status/status_repository.dart';

import '../../support/harness.dart';

void main() {
  testWidgets('sets status with message and duration, updates top button, and clears', (tester) async {
    final fixedNow = DateTime(2026, 12, 7, 13, 0);
    final repo = FakeStatusRepository(
      initial: FakeStatusRepository.defaultSnapshot(
        names: const StatusNames(custom1: 'Lunch break', custom2: ''),
      ),
      now: () => fixedNow,
    );
    addTearDown(repo.dispose);
    await pumpApp(tester, statusRepository: repo, overrides: [statusClockProvider.overrideWithValue(() => fixedNow)]);

    expect(find.text('Available'), findsOneWidget);
    await tester.tap(find.text('Available'));
    await tester.pumpAndSettle();

    expect(find.text('Your status'), findsOneWidget);
    expect(find.text('Do not disturb'), findsOneWidget);
    expect(find.text('Lunch break'), findsOneWidget);
    expect(find.text('Business trip'), findsOneWidget);
    expect(find.text('Calls do not ring on your devices'), findsOneWidget);
    expect(find.text('Clear status'), findsNothing);

    await tester.tap(find.text('Do not disturb'));
    await tester.pumpAndSettle();

    await tester.enterText(find.byKey(const Key('status-message-field')), 'Back soon');
    await tester.ensureVisible(find.text('1 hour'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('1 hour'));
    await tester.pumpAndSettle();

    expect(find.text('Then switch back to'), findsOneWidget);
    await tester.tap(find.text('Save'));
    await tester.pumpAndSettle();

    expect(repo.recordedSets.last.status, 'dnd');
    expect(repo.recordedSets.last.message, 'Back soon');
    expect(repo.recordedSets.last.durationSeconds, 3600);
    expect(repo.recordedSets.last.revertTo, 'available');
    expect(find.textContaining('Do not disturb'), findsOneWidget);
    expect(find.textContaining('until'), findsOneWidget);

    await tester.tap(find.textContaining('Do not disturb'));
    await tester.pumpAndSettle();
    expect(find.text('Clear status'), findsOneWidget);
    await tester.tap(find.text('Clear status'));
    await tester.pumpAndSettle();

    expect(find.text('Available'), findsOneWidget);
    expect(repo.snapshot.isDefault, isTrue);
  });

  testWidgets('a call forward shows on every page with its number and one tap switches it off', (tester) async {
    final repo = FakeStatusRepository(
      initial: FakeStatusRepository.defaultSnapshot().copyWith(
        forwards: [(forwardCase: 'all', number: '202'), (forwardCase: 'busy', number: '203')],
      ),
    );
    addTearDown(repo.dispose);
    await pumpApp(tester, statusRepository: repo);
    expect(find.text('All calls go to 202'), findsOneWidget);
    expect(find.text('Calls while busy go to 203'), findsOneWidget);
    await tester.tap(find.text('Switch off').first);
    await tester.pumpAndSettle();
    expect(find.text('All calls go to 202'), findsNothing);
    expect(find.text('Calls while busy go to 203'), findsOneWidget);
  });

  testWidgets('shows server validation messages at the matching field', (tester) async {
    final repo = FakeStatusRepository()
      ..saveError = const ApiException(
        ApiFailure.refused,
        status: 400,
        code: 'status_message_invalid',
        message: 'Status text cannot exceed 120 characters.',
      );
    addTearDown(repo.dispose);
    await pumpApp(tester, statusRepository: repo);

    await tester.tap(find.text('Available'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Save'));
    await tester.pumpAndSettle();

    expect(find.text('Status text cannot exceed 120 characters.'), findsOneWidget);
    expect(find.text('Your status'), findsOneWidget);

    repo.saveError = const ApiException(
      ApiFailure.refused,
      status: 403,
      code: 'permission_denied',
      message: 'You cannot change this status.',
    );
    await tester.tap(find.text('Save'));
    await tester.pumpAndSettle();
    expect(find.text('You cannot change this status.'), findsOneWidget);
  });

  testWidgets('updates live when status changes elsewhere', (tester) async {
    final repo = FakeStatusRepository();
    addTearDown(repo.dispose);
    await pumpApp(tester, statusRepository: repo);

    expect(find.text('Available'), findsOneWidget);
    repo.emitExternalChange(FakeStatusRepository.defaultSnapshot(status: 'away', message: 'At dentist'));
    await tester.pumpAndSettle();
    expect(find.text('Away'), findsOneWidget);
  });

  testWidgets('handles load failure with retry and hides button when no extension', (tester) async {
    final repo = FakeStatusRepository()..loadError = const ApiException(ApiFailure.network);
    addTearDown(repo.dispose);
    await pumpApp(tester, statusRepository: repo);

    await tester.tap(find.text('Your status'));
    await tester.pumpAndSettle();
    expect(find.text('Try again'), findsOneWidget);

    repo.loadError = null;
    await tester.tap(find.text('Try again'));
    await tester.pumpAndSettle();
    expect(find.text('Do not disturb'), findsOneWidget);

    final noExtRepo = FakeStatusRepository(initial: const MyStatusSnapshot.noExtension());
    addTearDown(noExtRepo.dispose);
    await pumpApp(tester, statusRepository: noExtRepo);
    expect(find.byType(StatusButton), findsNothing);
  });

  testWidgets('status sheet works in Arabic RTL, 200% text scale and on tablet popover', (tester) async {
    for (final config in [
      (size: const Size(390, 844), scale: 2.0, locale: const Locale('ar')),
      (size: const Size(1024, 768), scale: 1.0, locale: const Locale('en')),
    ]) {
      final repo = FakeStatusRepository();
      addTearDown(repo.dispose);
      await pumpApp(tester, size: config.size, textScale: config.scale, locale: config.locale, statusRepository: repo);
      await tester.tap(find.byType(StatusButton));
      await tester.pumpAndSettle();
      expect(find.byType(NeoSheet), findsOneWidget);
      expect(tester.takeException(), isNull);
    }
  });
}
