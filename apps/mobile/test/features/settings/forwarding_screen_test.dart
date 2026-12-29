import 'dart:async';

import 'package:flutter/rendering.dart';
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

  // Office hours, rebound and places of an exception, as the console has them (#2681)
  ForwardException exception(
    String name, {
    ForwardHours hours = const ForwardHours(days: [], from: '', to: '', when: '', skipHolidays: false),
    ForwardTarget destination = const ForwardTarget(kind: 'my_mobile', id: ''),
    bool rebound = false,
  }) => ForwardException(
    id: '10',
    extensionId: '200',
    position: 1,
    name: name,
    callerPattern: '',
    did: '',
    hours: hours,
    destination: destination,
    rebound: rebound,
    createdAt: '',
    updatedAt: '',
  );
  const places = [
    PlaceChoice(kind: 'queue', id: '3', number: '603', name: 'Support'),
    PlaceChoice(kind: 'queue', id: '4', number: '604', name: 'Sales'),
    PlaceChoice(kind: 'fax', id: '5', number: '', name: 'Invoices'),
  ];
  FakeForwardingRepository withExceptions(List<ForwardException> exceptions, {bool hasOfficeHours = true}) =>
      FakeForwardingRepository(
        initial: FakeForwardingRepository.defaultSnapshot(
          exceptions: exceptions,
          places: places,
          hasOfficeHours: hasOfficeHours,
        ),
      );
  Future<void> tap(WidgetTester tester, Finder what) async {
    await tester.ensureVisible(what);
    await tester.pumpAndSettle();
    await tester.tap(what);
    await tester.pumpAndSettle();
  }

  testWidgets('an exception says its office hours, its place and that it rings here again', (tester) async {
    final repo = withExceptions([
      exception(
        'Closed',
        hours: const ForwardHours(days: [], from: '', to: '', when: 'out_of_office', skipHolidays: false),
        destination: const ForwardTarget(kind: 'queue', id: '3'),
        rebound: true,
      ),
      exception(
        'Weekend',
        hours: const ForwardHours(days: [6, 7], from: '', to: '', when: '', skipHolidays: true),
        destination: const ForwardTarget(kind: 'fax', id: '5'),
      ),
      exception(
        'Hidden',
        destination: const ForwardTarget(kind: 'ivr_menu', id: '9'),
      ),
      exception(
        'Later',
        destination: const ForwardTarget(kind: 'conference_room', id: '9'),
      ),
    ]);
    await _openForwarding(tester, repo: repo);
    for (final line in [
      'All callers, Outside office hours, Queue 603 Support, Ring here again when nobody answers there',
      'All callers, Weekend, Not on holidays, Fax box Invoices',
      'All callers, Menu',
      'All callers, A destination you cannot see',
    ]) {
      expect(find.text(line), findsOneWidget);
      expect(tester.renderObject<RenderParagraph>(find.text(line)).didExceedMaxLines, isFalse, reason: 'cut off');
    }
  });

  testWidgets('saving an exception keeps its office hours, its place and the ringing here again', (tester) async {
    // The department's office hours are gone, and the place is one the person cannot see
    final repo = withExceptions([
      exception(
        'Closed',
        hours: const ForwardHours(days: [], from: '', to: '', when: 'holiday', skipHolidays: false),
        destination: const ForwardTarget(kind: 'conference_room', id: '9'),
        rebound: true,
      ),
    ], hasOfficeHours: false);
    await _openForwarding(tester, repo: repo);
    await tap(tester, find.text('Closed'));
    // Looked at and left as it is
    await tap(tester, find.text('Send the calls to').last);
    await tap(tester, find.text('Done'));
    await tap(tester, find.text('Save exception'));
    final sent = repo.recordedExceptionUpdates.single.$2;
    expect(sent.hours!.toJson(), {'days': <int>[], 'from': '', 'to': '', 'when': 'holiday'});
    expect(sent.destination!.toJson(), {'kind': 'conference_room', 'id': '9'});
    expect(sent.rebound, isTrue);
  });

  testWidgets('an exception follows the office hours, goes to a queue and rings here again', (tester) async {
    final repo = withExceptions([exception('Calls')]);
    await _openForwarding(tester, repo: repo);
    await tap(tester, find.text('Calls'));
    expect(find.byKey(const Key('exception-from-field')), findsOneWidget);
    expect(tester.getCenter(find.text('Tuesday')).dy, tester.getCenter(find.text('Monday')).dy);
    await tap(tester, find.text('During office hours'));
    expect(find.byKey(const Key('exception-from-field')), findsNothing);
    await tap(tester, find.text('Send the calls to').last);
    expect(find.text('Ring group'), findsNothing, reason: 'there is none');
    await tap(tester, find.text('Queue'));
    await tap(tester, find.text('Done'));
    expect(find.text('Pick a destination'), findsOneWidget, reason: 'no queue picked yet');
    await tap(tester, find.text('Sales'));
    await tap(tester, find.text('Done'));
    expect(find.text('Queue 604 Sales'), findsOneWidget);
    await tap(tester, find.byKey(const Key('exception-rebound')));
    await tap(tester, find.text('Save exception'));
    var sent = repo.recordedExceptionUpdates.last.$2;
    expect(sent.hours!.toJson(), {'days': <int>[], 'from': '', 'to': '', 'when': 'office_hours'});
    expect(sent.destination!.toJson(), {'kind': 'queue', 'id': '4'});
    expect(sent.rebound, isTrue);

    // And back to days and times
    await tap(tester, find.text('Calls'));
    await tap(tester, find.text('On days and at times'));
    await tap(tester, find.byKey(const Key('exception-skip-holidays')));
    await tap(tester, find.byKey(const Key('exception-rebound')));
    await tap(tester, find.text('Save exception'));
    sent = repo.recordedExceptionUpdates.last.$2;
    expect(sent.hours!.toJson(), {'days': <int>[], 'from': '', 'to': '', 'when': '', 'skip_holidays': true});
    expect(sent.rebound, isFalse);
  });

  testWidgets('the status follows the office hours where the department has some', (tester) async {
    await _openForwarding(tester);
    expect(find.text('Change the status with the office hours'), findsNothing);

    final repo = withExceptions(const []);
    await _openForwarding(tester, repo: repo);
    await tap(tester, find.text('Change the status with the office hours'));
    await tap(
      tester,
      find.descendant(of: find.byKey(const ValueKey('office-hours-Outside office hours')), matching: find.text('Away')),
    );
    await tap(tester, find.text('Save forwarding'));
    expect(repo.recordedUpdates.single.officeHours!.toJson(), {
      'enabled': true,
      'open': 'available',
      'closed': 'away',
      'break': 'away',
    });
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
