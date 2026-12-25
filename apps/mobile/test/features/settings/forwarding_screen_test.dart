import 'dart:async';

import 'package:flutter_test/flutter_test.dart';
import 'package:go_router/go_router.dart';
import 'package:material_ui/material_ui.dart';
import 'package:neopbx/core/api/api_caller.dart';
import 'package:neopbx/core/api/generated/neopbx_api.g.dart' hide Provider;
import 'package:neopbx/design/design.dart';
import 'package:neopbx/features/settings/forwarding_repository.dart';

import '../../support/harness.dart';

Future<void> _openForwarding(
  WidgetTester tester, {
  ForwardingRepository? repo,
  Size size = const Size(390, 844),
  double textScale = 1,
  Locale? locale,
}) async {
  await pumpApp(
    tester,
    size: size,
    textScale: textScale,
    locale: locale,
    forwardingRepository: repo ?? FakeForwardingRepository(),
  );
  final context = tester.element(find.byType(Scaffold).first);
  unawaited(GoRouter.of(context).push('/settings/forwarding'));
  await tester.pumpAndSettle();
}

void main() {
  testWidgets('edits forwarding rules by status, ring time, mobile number and saves', (tester) async {
    final repo = FakeForwardingRepository();
    await _openForwarding(tester, repo: repo);

    expect(find.text('Forwarding'), findsOneWidget);
    expect(find.text('Ring my devices'), findsOneWidget);

    await tester.tap(find.text('Ring my devices'));
    await tester.pumpAndSettle();
    await tester.enterText(find.byKey(const Key('forwarding-ring-seconds-field')), '30');

    await tester.ensureVisible(find.text('Send the calls to').first);
    await tester.pumpAndSettle();
    await tester.tap(find.text('Send the calls to').first);
    await tester.pumpAndSettle();
    await tester.tap(find.text('Another extension'));
    await tester.pumpAndSettle();
    await tester.ensureVisible(find.text('Jonas Weber'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Jonas Weber'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Done'));
    await tester.pumpAndSettle();
    expect(find.text('201 Jonas Weber'), findsOneWidget);

    await tester.ensureVisible(find.text('Do not disturb'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Do not disturb'));
    await tester.pumpAndSettle();
    expect(find.text('Ring my devices'), findsNothing);

    await tester.ensureVisible(find.byKey(const Key('forwarding-mobile-field')));
    await tester.pumpAndSettle();
    await tester.enterText(find.byKey(const Key('forwarding-mobile-field')), '+49 30 23125 250');
    await tester.ensureVisible(find.text('Save forwarding'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Save forwarding'));
    await tester.pumpAndSettle();

    expect(repo.recordedUpdates, hasLength(1));
    final sent = repo.recordedUpdates.single;
    expect(sent.mobileNumber, '+49 30 23125 250');
    final avail = sent.profiles!.firstWhere((p) => p.status == 'available');
    expect(avail.ringDevices, isFalse);
    expect(avail.noAnswerSeconds, 30);
    expect(avail.forward.noAnswer.internal?.kind, 'extension');
    expect(avail.forward.noAnswer.internal?.id, '201');
    expect(find.text('Forwarding saved.'), findsOneWidget);
  });

  testWidgets('a save on settings someone changed meanwhile reloads them and says so (#2235)', (tester) async {
    final repo = FakeForwardingRepository();
    await _openForwarding(tester, repo: repo);
    final loaded = repo.snapshot.forwarding!;
    repo.changeElsewhere(
      Forwarding(
        forwardedCaller: 'server',
        extensionId: loaded.extensionId,
        mobileNumber: '+49 30 23125 111',
        mobileConfirm: loaded.mobileConfirm,
        custom1Name: loaded.custom1Name,
        custom2Name: loaded.custom2Name,
        profiles: loaded.profiles,
        officeHours: loaded.officeHours,
        hasOfficeHours: loaded.hasOfficeHours,
        updatedAt: '2026-12-02T09:00:00.000Z',
      ),
    );

    await tester.ensureVisible(find.byKey(const Key('forwarding-mobile-field')));
    await tester.pumpAndSettle();
    await tester.enterText(find.byKey(const Key('forwarding-mobile-field')), '+49 30 23125 250');
    await tester.ensureVisible(find.text('Save forwarding'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Save forwarding'));
    await tester.pumpAndSettle();

    expect(repo.recordedVersions, ['2026-12-01T08:00:00.000Z']);
    expect(repo.snapshot.forwarding!.mobileNumber, '+49 30 23125 111');
    const message = 'The forwarding was changed meanwhile. The screen now shows what holds; make your change again.';
    expect(find.text(message), findsOneWidget);
    expect(find.text('+49 30 23125 111'), findsOneWidget);
    expect(find.text('Forwarding saved.'), findsNothing);

    await tester.enterText(find.byKey(const Key('forwarding-mobile-field')), '+49 30 23125 250');
    await tester.tap(find.text('Save forwarding'));
    await tester.pumpAndSettle();
    expect(repo.recordedVersions.last, '2026-12-02T09:00:00.000Z');
    expect(repo.snapshot.forwarding!.mobileNumber, '+49 30 23125 250');
    expect(find.text(message), findsNothing);
    expect(find.text('Forwarding saved.'), findsOneWidget);
  });

  testWidgets("a status's Queues choice says what Log out does to the queues (#2116)", (tester) async {
    await _openForwarding(tester);
    const hint =
        'What this status does to your queue logins. Log out takes you out of your queues and back in once you pick '
        'a status that does not log out.';
    await tester.ensureVisible(find.text(hint));
    await tester.pumpAndSettle();
    expect(find.text(hint), findsOneWidget);
  });

  testWidgets('shows server validation messages at the exact field', (tester) async {
    final repo = FakeForwardingRepository()
      ..saveError = const ApiException(
        ApiFailure.refused,
        status: 400,
        code: 'phone_number_invalid',
        message: 'Enter a valid mobile number.',
      );
    await _openForwarding(tester, repo: repo);

    await tester.ensureVisible(find.text('Save forwarding'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Save forwarding'));
    await tester.pumpAndSettle();
    expect(
      tester
          .widget<NeoTextField>(
            find.ancestor(of: find.byKey(const Key('forwarding-mobile-field')), matching: find.byType(NeoTextField)),
          )
          .errorText,
      'Enter a valid mobile number.',
    );
    expect(find.byType(NoticeBox), findsNothing);

    repo.saveError = const ApiException(
      ApiFailure.refused,
      status: 400,
      code: 'status_profile_invalid',
      message: 'Ring time must be between 5 and 600 seconds.',
    );
    await tester.tap(find.text('Save forwarding'));
    await tester.pumpAndSettle();
    expect(
      tester
          .widget<NeoTextField>(
            find.ancestor(
              of: find.byKey(const Key('forwarding-ring-seconds-field')),
              matching: find.byType(NeoTextField),
            ),
          )
          .errorText,
      'Ring time must be between 5 and 600 seconds.',
    );
    expect(find.byType(NoticeBox), findsNothing);

    await tester.ensureVisible(find.byKey(const Key('forwarding-custom2-field')));
    await tester.pumpAndSettle();
    await tester.enterText(find.byKey(const Key('forwarding-custom2-field')), 'x' * 41);
    repo.saveError = const ApiException(
      ApiFailure.refused,
      status: 400,
      code: 'status_profile_invalid',
      message: 'Status name is too long.',
    );
    await tester.ensureVisible(find.text('Save forwarding'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Save forwarding'));
    await tester.pumpAndSettle();
    expect(
      tester
          .widget<NeoTextField>(
            find.ancestor(of: find.byKey(const Key('forwarding-custom2-field')), matching: find.byType(NeoTextField)),
          )
          .errorText,
      'Status name is too long.',
    );
    expect(find.byType(NoticeBox), findsNothing);

    await tester.ensureVisible(find.byKey(const Key('forwarding-custom2-field')));
    await tester.pumpAndSettle();
    await tester.enterText(find.byKey(const Key('forwarding-custom2-field')), 'Deep work');
    FocusManager.instance.primaryFocus?.unfocus();
    await tester.pumpAndSettle();
    for (final s in tester.stateList<ScrollableState>(find.byType(Scrollable))) {
      if (s.position.axis == Axis.vertical) s.position.jumpTo(0);
    }
    await tester.pumpAndSettle();
    await tester.tap(find.text('Do not disturb'));
    await tester.pumpAndSettle();
    repo.saveError = const ApiException(
      ApiFailure.refused,
      status: 400,
      code: 'status_profile_invalid',
      message: 'Status profile could not be saved.',
    );
    await tester.ensureVisible(find.text('Save forwarding'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Save forwarding'));
    await tester.pumpAndSettle();
    expect(find.widgetWithText(NoticeBox, 'Status profile could not be saved.'), findsOneWidget);
  });

  testWidgets('adds, shows field errors on, and deletes forwarding exceptions', (tester) async {
    final repo = FakeForwardingRepository();
    await _openForwarding(tester, repo: repo);

    await tester.ensureVisible(find.text('Add exception'));
    await tester.pumpAndSettle();
    expect(find.text('After hours support'), findsOneWidget);

    repo.exceptionSaveError = const ApiException(
      ApiFailure.refused,
      status: 400,
      code: 'pattern_invalid',
      message: 'Caller pattern has an invalid wildcard.',
    );
    await tester.tap(find.text('Add exception'));
    await tester.pumpAndSettle();
    await tester.enterText(find.byKey(const Key('exception-name-field')), 'Weekend callers');
    await tester.enterText(find.byKey(const Key('exception-pattern-field')), '**bad**');
    await tester.tap(find.text('Save exception'));
    await tester.pumpAndSettle();
    expect(find.text('Caller pattern has an invalid wildcard.'), findsOneWidget);

    repo.exceptionSaveError = null;
    await tester.enterText(find.byKey(const Key('exception-pattern-field')), '+493023125*');
    await tester.tap(find.text('Save exception'));
    await tester.pumpAndSettle();
    expect(repo.recordedCreates, hasLength(2));
    expect(repo.recordedCreates.last.callerPattern, '+493023125*');
    // A server of before the office hours refuses the members it does not know (#3068)
    expect(repo.recordedCreates.last.hours!.toJson().keys, ['days', 'from', 'to']);
    expect(find.text('Weekend callers'), findsOneWidget);

    await tester.ensureVisible(find.bySemanticsLabel('Delete').first);
    await tester.pumpAndSettle();
    await tester.tap(find.bySemanticsLabel('Delete').first);
    await tester.pumpAndSettle();
    expect(find.text('Delete exception'), findsOneWidget);
    await tester.tap(find.text('Delete').last);
    await tester.pumpAndSettle();
    expect(repo.recordedDeletes, ['10']);
    expect(find.text('After hours support'), findsNothing);
  });

  testWidgets('handles load error with retry, no extension and permission denied states', (tester) async {
    final errorRepo = FakeForwardingRepository()..loadError = const ApiException(ApiFailure.network);
    await _openForwarding(tester, repo: errorRepo);
    expect(find.text('Try again'), findsOneWidget);
    errorRepo.loadError = null;
    await tester.tap(find.text('Try again'));
    await tester.pumpAndSettle();
    expect(find.text('Ring my devices'), findsOneWidget);

    await _openForwarding(tester, repo: FakeForwardingRepository(initial: const ForwardingSnapshot.noExtension()));
    expect(find.textContaining('extension'), findsWidgets);

    await _openForwarding(tester, repo: FakeForwardingRepository(initial: const ForwardingSnapshot.denied()));
    expect(find.text('Ring my devices'), findsNothing);
  });

  testWidgets('forwarding screen works on tablet two-column, Arabic RTL and 200% text scale', (tester) async {
    for (final cfg in [
      (size: const Size(1024, 768), scale: 1.0, locale: const Locale('en')),
      (size: const Size(390, 844), scale: 2.0, locale: const Locale('ar')),
    ]) {
      await _openForwarding(tester, size: cfg.size, textScale: cfg.scale, locale: cfg.locale);
      expect(tester.takeException(), isNull);
    }
  });
}
