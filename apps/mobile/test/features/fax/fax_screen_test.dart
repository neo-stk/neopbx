import 'dart:async';
import 'dart:io';
import 'dart:typed_data';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_riverpod/misc.dart' show Override;
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:neopbx/app/providers.dart';
import 'package:neopbx/core/api/api_caller.dart';
import 'package:neopbx/core/api/cookie_jar.dart';
import 'package:neopbx/core/api/server_address.dart';
import 'package:neopbx/core/display_time.dart';
import 'package:neopbx/core/events/live_events.dart';
import 'package:neopbx/core/phone_systems/connection.dart';
import 'package:neopbx/core/phone_systems/phone_system.dart';
import 'package:neopbx/core/platform/app_permissions.dart';
import 'package:neopbx/design/design.dart';
import 'package:neopbx/features/calls/call_providers.dart';
import 'package:neopbx/features/chat/chat_models.dart';
import 'package:neopbx/features/chat/chat_platform.dart';
import 'package:neopbx/features/fax/fax_files.dart';
import 'package:neopbx/features/fax/fax_image.dart';
import 'package:neopbx/features/fax/fax_models.dart';
import 'package:neopbx/features/fax/fax_providers.dart';
import 'package:neopbx/features/fax/fax_repository.dart';
import 'package:neopbx/features/fax/fax_scan.dart';
import 'package:neopbx/features/fax/fax_sender.dart';
import 'package:neopbx/features/voicemail/voicemail_providers.dart';
import 'package:neopbx/l10n/l10n.dart';

import '../../support/harness.dart';
import 'fax_samples.dart';

/// A camera whose first photo is there and whose second cannot be read.
class _SecondPhotoFails extends FakeChatPlatform {
  _SecondPhotoFails(String path)
    : super(
        nextCameraPhoto: ChatPickedFile(path: path, name: 'page.png', mimeType: 'image/png', sizeBytes: 1),
      );

  @override
  Future<ChatPickedFile?> takePhoto() async {
    final photo = await super.takePhoto();
    photoUnsupported = true;
    return photo;
  }
}

/// A number the tests' emergency list knows.
const _emergency = '112';

void main() {
  setUp(() => setDisplayTimeConverter(toUtcDisplayTime));
  tearDown(() => setDisplayTimeConverter(toLocalDisplayTime));

  Future<(ProviderContainer, StreamController<LiveMessage>)> pump(
    WidgetTester tester, {
    FaxRepository? repo,
    FakeFaxFiles? files,
    FaxScanner? scanner,
    AppPermissions? permissions,
    List<PhoneSystem>? systems,
    List<Override> overrides = const [],
    Duration emergencyLookup = Duration.zero,
  }) async {
    final live = StreamController<LiveMessage>.broadcast();
    addTearDown(live.close);
    final container = await pumpApp(
      tester,
      systems: systems,
      faxRepository: repo,
      faxFiles: files,
      faxScanner: scanner,
      appPermissions: permissions,
      overrides: [
        faxClockProvider.overrideWithValue(() => faxNow),
        liveEventMessagesProvider.overrideWith((ref) => live.stream),
        emergencyNumberProvider.overrideWithValue((n) async {
          // The phone's country comes from the platform: a real wait.
          if (emergencyLookup > Duration.zero) await Future<void>.delayed(emergencyLookup);
          return n.trim() == _emergency ? _emergency : null;
        }),
        ...overrides,
      ],
    );
    return (container, live);
  }

  Future<void> openFax(WidgetTester tester) async {
    await tester.tap(find.text('Voicemail').last);
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const ValueKey('messages-switch-fax')));
    await tester.pumpAndSettle();
  }

  List<String> rowOrder(WidgetTester tester) => [
    for (final e
        in find
            .byWidgetPredicate(
              (w) => w.key is ValueKey<String> && (w.key! as ValueKey<String>).value.startsWith('fax-row-'),
            )
            .evaluate())
      (e.widget.key! as ValueKey<String>).value.substring('fax-row-'.length),
  ];

  group('a plain SIP account (P81)', () {
    testWidgets('has no fax: no switch, no Fax, no setting', (tester) async {
      await pump(tester);
      await tester.tap(find.text('Voicemail').last);
      await tester.pumpAndSettle();
      expect(find.byKey(const ValueKey('messages-switch-fax')), findsNothing);
      expect(find.text('Fax'), findsNothing);
      await tester.tap(find.bySemanticsLabel('Settings').first);
      await tester.pumpAndSettle();
      expect(find.byKey(const ValueKey('settings-notify-fax')), findsNothing);
    });

    testWidgets('a NeoPBX account gets the switch and the setting', (tester) async {
      await pump(tester, repo: await sampleRepository(tester));
      await tester.tap(find.text('Voicemail').last);
      await tester.pumpAndSettle();
      expect(find.byKey(const ValueKey('messages-switch-fax')), findsOneWidget);
      await tester.tap(find.bySemanticsLabel('Settings').first);
      await tester.pumpAndSettle();
      await tester.scrollUntilVisible(find.byKey(const ValueKey('settings-notify-fax')), 300);
      expect(find.byKey(const ValueKey('settings-notify-fax')), findsOneWidget);
    });
  });

  group('the list', () {
    testWidgets('another phone system whose connection fails shows no list of the one before', (tester) async {
      final repo = await sampleRepository(tester);
      final other = PhoneSystem(
        id: 'harbour',
        address: ServerAddress.parse('pbx.harbour.example').$1!,
        name: 'Harbour',
        version: '0.0.92',
        username: 'e2e_owner',
        displayName: 'Clara Fernhill',
        extension: '200',
        signedIn: true,
        installKeyId: 'key-harbour',
      );
      final late = Completer<ServerConnection?>();
      final (container, _) = await pump(
        tester,
        systems: [fernhill(), other],
        overrides: [
          connectionProvider.overrideWith(
            (ref, id) => id == 'harbour' ? late.future : Completer<ServerConnection?>().future,
          ),
          faxAvailableProvider.overrideWithValue(true),
          faxRepositoryProvider.overrideWith((ref) {
            final id = ref.watch(activeSystemProvider)?.id;
            ref.watch(connectionProvider('harbour'));
            return id == 'fernhill' ? repo : null;
          }),
        ],
      );
      await openFax(tester);
      expect(rowOrder(tester), isNotEmpty);

      await container.read(phoneSystemsProvider.notifier).setActive('harbour');
      await tester.pump();
      await tester.pump();
      expect(rowOrder(tester), isEmpty, reason: 'they are of the other system');
      late.complete(null);
      await tester.pumpAndSettle();
      expect(rowOrder(tester), isEmpty);
      expect(find.text('Try again'), findsOneWidget);
    });

    testWidgets('newest first, unread marked, one count on the tab for voicemail and fax', (tester) async {
      await pump(
        tester,
        repo: await sampleRepository(tester),
        overrides: [voicemailUnreadCountProvider.overrideWithValue(2)],
      );
      // 2 new voicemails and 1 unread fax: one count of 3 on the tab.
      expect(
        find.descendant(of: find.byKey(const Key('voicemail_tab_badge')), matching: find.text('3')),
        findsOneWidget,
      );
      await openFax(tester);
      expect(rowOrder(tester), ['41', '40', '39', '38', '37', '36']);
      expect(find.byKey(const ValueKey('fax-unread-40')), findsOneWidget);
      expect(find.byKey(const ValueKey('fax-unread-38')), findsNothing, reason: 'read already');
      expect(find.byKey(const ValueKey('fax-unread-36')), findsNothing, reason: 'a sent fax is never unread');
      expect(find.text('Sending page 3 of 7, 14.4 kbit/s'), findsOneWidget);
      expect(find.text('Busy, trying again at 13:05 (2 of 3)'), findsOneWidget);
      expect(find.text('Not sent. The number did not answer as a fax machine.'), findsOneWidget);
    });

    testWidgets('the search finds names and three or more digits of a number', (tester) async {
      await pump(tester, repo: await sampleRepository(tester));
      await openFax(tester);
      await tester.enterText(find.byKey(const ValueKey('fax-search')), 'nordlicht');
      await tester.pumpAndSettle();
      expect(rowOrder(tester), ['41', '36']);
      await tester.enterText(find.byKey(const ValueKey('fax-search')), '030 23125630');
      await tester.pumpAndSettle();
      expect(rowOrder(tester), ['39'], reason: 'the national form finds +49 30 23125 630');
      await tester.enterText(find.byKey(const ValueKey('fax-search')), '12');
      await tester.pumpAndSettle();
      expect(rowOrder(tester), isEmpty, reason: 'two digits are no number');
      expect(find.byKey(const ValueKey('fax-empty')), findsOneWidget);
    });

    testWidgets('the box filter shows only for someone who reads two boxes', (tester) async {
      await pump(tester, repo: await sampleRepository(tester, twoBoxes: false));
      await openFax(tester);
      expect(find.byKey(const ValueKey('fax-box-filter')), findsNothing);
    });

    testWidgets('with two boxes it filters by box', (tester) async {
      final repo = await sampleRepository(tester);
      repo.faxes.add(
        sampleFax('50', name: 'Kanzlei Weber', boxId: '2', boxName: 'Office', ago: const Duration(minutes: 1)),
      );
      final (container, _) = await pump(tester, repo: repo);
      await openFax(tester);
      expect(find.byKey(const ValueKey('fax-box-filter')), findsOneWidget);
      expect(rowOrder(tester).first, '50');
      await tester.tap(find.text('Office'));
      await tester.pumpAndSettle();
      expect(rowOrder(tester), ['50']);
      await tester.tap(find.text('Personal'));
      await tester.pumpAndSettle();
      expect(rowOrder(tester), isNot(contains('50')));

      // Without an answer the box shown stays chosen, and the person is told
      final shown = rowOrder(tester);
      repo.failWith = const ApiException(ApiFailure.network);
      await tester.tap(find.text('Office'));
      await tester.pumpAndSettle();
      expect(rowOrder(tester), shown);
      expect(container.read(faxControllerProvider).requireValue.boxId, '1');
      expect(find.text('The faxes could not be loaded.'), findsOneWidget);
    });

    testWidgets('a new fax shows at once and a running one moves page by page', (tester) async {
      final repo = await sampleRepository(tester);
      final (_, live) = await pump(tester, repo: repo);
      await openFax(tester);
      repo.faxes.add(sampleFax('60', name: 'Steuerbüro Haas', ago: Duration.zero));
      live.add(
        LiveMessage('fax.changed', faxNow, {
          'type': 'fax.changed',
          'fax': {'id': '60', 'event': 'received', 'status': 'received', 'stage': 'done', 'box_id': '1'},
        }),
      );
      await tester.pumpAndSettle();
      expect(rowOrder(tester).first, '60');
      live.add(
        LiveMessage('fax.changed', faxNow, {
          'type': 'fax.changed',
          'fax': {'id': '41', 'event': 'progress', 'status': 'sending', 'stage': 'sending', 'page': 4, 'pages_done': 3},
        }),
      );
      await tester.pumpAndSettle();
      expect(find.text('Sending page 4 of 7, 14.4 kbit/s'), findsOneWidget);
    });

    testWidgets('a fax that ended while the socket was away leaves the sending line', (tester) async {
      final repo = await sampleRepository(tester);
      final (container, live) = await pump(tester, repo: repo);
      await openFax(tester);
      final running = repo.faxes.firstWhere((f) => f.id == '41');
      container.read(faxSendingProvider.notifier).follow(running);
      await tester.pumpAndSettle();
      expect(container.read(faxSendingProvider)?.id, '41');
      // It went out while the app was in the background: no message came.
      repo.faxes[repo.faxes.indexOf(running)] = running.merge({'status': 'sent', 'stage': 'done', 'page': 0});
      live.add(LiveMessage(LiveMessage.resync, faxNow, const {'type': LiveMessage.resync}));
      await tester.pumpAndSettle();
      // Another one of theirs still waits for its next try: the line goes on to that
      expect(container.read(faxSendingProvider)?.id, '39');
    });

    testWidgets('a fax of a box the person does not read themselves stays out of the list', (tester) async {
      final repo = await sampleRepository(tester);
      final (_, live) = await pump(tester, repo: repo);
      await openFax(tester);
      // fax.view reaches the box, so the socket says so and the fax reads;
      // the list is of the person's own boxes (mine=true).
      repo.faxes.add(sampleFax('61', name: 'Kanzlei Vogt', ago: Duration.zero, boxId: '9', boxName: 'Front desk'));
      live.add(
        LiveMessage('fax.changed', faxNow, {
          'type': 'fax.changed',
          'fax': {'id': '61', 'event': 'received', 'status': 'received', 'stage': 'done', 'box_id': '9'},
        }),
      );
      await tester.pumpAndSettle();
      expect(rowOrder(tester), isNot(contains('61')));
      expect(find.text('Kanzlei Vogt'), findsNothing);
    });
  });

  group('the reader', () {
    testWidgets('opens with its pages, marks the fax read, and can mark it unread again', (tester) async {
      final repo = await sampleRepository(tester);
      await pump(tester, repo: repo);
      await openFax(tester);
      await tester.tap(find.byKey(const ValueKey('fax-row-40')));
      await tester.pumpAndSettle();
      expect(find.byKey(const ValueKey('fax-pages')), findsOneWidget);
      expect(find.text('Page 1 of 3'), findsOneWidget);
      expect(repo.calls, contains('read 40'));
      await tester.drag(find.byKey(const ValueKey('fax-pages')), const Offset(-400, 0));
      await tester.pumpAndSettle();
      expect(find.text('Page 2 of 3'), findsOneWidget);

      Future<void> markUnread() async {
        await tester.tap(find.byKey(const ValueKey('fax-more')));
        await tester.pumpAndSettle();
        await tester.tap(find.byKey(const ValueKey('fax-more-unread')));
        await tester.pumpAndSettle();
      }

      // Refused: the fax stays open and says so
      final fax = repo.faxes.firstWhere((f) => f.id == '40');
      repo.faxes.remove(fax);
      await markUnread();
      expect(find.byKey(const ValueKey('fax-pages')), findsOneWidget);
      expect(find.text('That did not work. Try again.'), findsOneWidget);
      repo.faxes.add(fax);
      await markUnread();
      expect(find.byKey(const ValueKey('fax-pages')), findsNothing);
      expect(repo.faxes.firstWhere((f) => f.id == '40').readAt, isNull);
    });

    testWidgets('Print is offered where the box has a printer, and not twice at once', (tester) async {
      for (final prints in [false, true]) {
        final repo = FakeFaxRepository(
          boxes: [FaxBoxInfo(id: '1', name: 'Office', prints: prints)],
          faxes: [
            FaxItem(
              id: '5',
              boxId: '1',
              direction: FaxDirection.incoming,
              status: 'received',
              stage: FaxStage.done,
              remoteNumber: '+493023125701',
              pages: 1,
              hasDocument: true,
              createdAt: faxNow,
            ),
          ],
        );
        await pump(tester, repo: repo);
        await openFax(tester);
        await tester.tap(find.byKey(const ValueKey('fax-row-5')));
        await tester.pumpAndSettle();
        expect(find.byKey(const ValueKey('fax-print')), prints ? findsOneWidget : findsNothing);
        if (!prints) continue;
        await tester.tap(find.byKey(const ValueKey('fax-print')));
        await tester.pumpAndSettle();
        expect(repo.calls, contains('print 5'));
        expect(find.text('Waits for Office.'), findsOneWidget);
        expect(find.byKey(const ValueKey('fax-print')), findsNothing);
      }
    });

    testWidgets('another printer is offered where the box has a choice, and says to look first', (tester) async {
      FaxItem fax(FaxPrintout? print) => FaxItem(
        id: '5',
        boxId: '1',
        direction: FaxDirection.incoming,
        status: 'received',
        stage: FaxStage.done,
        remoteNumber: '+493023125701',
        pages: 1,
        hasDocument: true,
        createdAt: faxNow,
        print: print,
      );
      const gone = FaxPrintout(state: 'printing', printer: 'Upstairs', elsewhere: true);
      for (final (picks, print, inMenu, button) in [
        (false, null, false, false),
        (true, null, true, false),
        (true, const FaxPrintout(state: 'waiting', printer: 'Office'), true, false),
        // What a printer has already stays with it
        (true, const FaxPrintout(state: 'printing', printer: 'Office'), false, false),
        // Its computer never came back
        (true, gone, false, true),
      ]) {
        final repo = FakeFaxRepository(
          boxes: [FaxBoxInfo(id: '1', name: 'Office', prints: true, picksPrinter: picks)],
          faxes: [fax(print)],
        )..printers = [(id: '7', name: 'Hall'), (id: '8', name: 'Workshop')];
        await pump(tester, repo: repo);
        await openFax(tester);
        await tester.tap(find.byKey(const ValueKey('fax-row-5')));
        await tester.pumpAndSettle();
        expect(find.byKey(const ValueKey('fax-print-elsewhere')), button ? findsOneWidget : findsNothing);
        if (button) {
          await tester.tap(find.byKey(const ValueKey('fax-print-elsewhere')));
        } else {
          await tester.tap(find.byKey(const ValueKey('fax-more')));
          await tester.pumpAndSettle();
          expect(find.byKey(const ValueKey('fax-more-printer')), inMenu ? findsOneWidget : findsNothing);
          if (!inMenu) continue;
          await tester.tap(find.byKey(const ValueKey('fax-more-printer')));
        }
        await tester.pumpAndSettle();
        expect(find.byKey(const ValueKey('fax-printer-look')), button ? findsOneWidget : findsNothing);
        await tester.tap(find.byKey(const ValueKey('fax-printer-8')));
        await tester.pumpAndSettle();
        await tester.tap(find.byKey(const ValueKey('fax-printer-print')));
        await tester.pumpAndSettle();
        expect(repo.calls, contains('print 5 on 8'));
        expect(find.text('Waits for Workshop.'), findsOneWidget);
      }
    });

    testWidgets('answer by fax opens the sender with the sender number', (tester) async {
      await pump(tester, repo: await sampleRepository(tester));
      await openFax(tester);
      await tester.tap(find.byKey(const ValueKey('fax-row-40')));
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(const ValueKey('fax-answer')));
      await tester.pumpAndSettle();
      expect(find.byKey(const ValueKey('fax-to')), findsOneWidget);
      expect(find.text('+49 30 23125 417'), findsOneWidget);
    });

    testWidgets('stop a fax that runs; send a failed one again', (tester) async {
      final repo = await sampleRepository(tester);
      await pump(tester, repo: repo);
      await openFax(tester);
      await tester.tap(find.byKey(const ValueKey('fax-row-41')));
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(const ValueKey('fax-stop')));
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(const ValueKey('fax-cancel-confirm')));
      await tester.pumpAndSettle();
      expect(repo.calls, contains('cancel 41'));
      expect(find.byKey(const ValueKey('fax-stop')), findsNothing, reason: 'a stopped fax cannot be stopped');
      expect(find.byKey(const ValueKey('fax-send-again')), findsOneWidget);
      await tester.tap(find.byKey(const ValueKey('fax-send-again')));
      await tester.pumpAndSettle();
      expect(repo.calls, contains('retry 41'));
    });

    testWidgets('a stop in the moment the fax starts leaves Stop offered, without an error (#1518)', (tester) async {
      final repo = await sampleRepository(tester)
        ..cancelRefusal = const ApiException(
          ApiFailure.refused,
          status: 409,
          code: 'fax_not_cancellable',
          message: 'Only a fax that waits in the queue can be cancelled.',
        );
      await pump(tester, repo: repo);
      await openFax(tester);
      await tester.tap(find.byKey(const ValueKey('fax-row-41')));
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(const ValueKey('fax-stop')));
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(const ValueKey('fax-cancel-confirm')));
      await tester.pumpAndSettle();
      expect(find.text('Only a fax that waits in the queue can be cancelled.'), findsNothing);
      expect(find.byKey(const ValueKey('fax-stop')), findsOneWidget, reason: 'Stop again');
      await tester.tap(find.byKey(const ValueKey('fax-stop')));
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(const ValueKey('fax-cancel-confirm')));
      await tester.pumpAndSettle();
      expect(repo.calls.where((c) => c == 'cancel 41'), hasLength(2));
      expect(find.byKey(const ValueKey('fax-stop')), findsNothing);
    });

    testWidgets('a fax that failed for good offers no Send again', (tester) async {
      await pump(tester, repo: await sampleRepository(tester));
      await openFax(tester);
      await tester.tap(find.byKey(const ValueKey('fax-row-37')));
      await tester.pumpAndSettle();
      expect(find.text('Not sent. The number did not answer as a fax machine.'), findsOneWidget);
      expect(find.byKey(const ValueKey('fax-send-again')), findsNothing);
    });

    Future<void> openForward(WidgetTester tester) async {
      await openFax(tester);
      await tester.tap(find.byKey(const ValueKey('fax-row-40')));
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(const ValueKey('fax-more')));
      await tester.pumpAndSettle();
    }

    testWidgets('forwarding off on the server: Forward is not offered (#1539)', (tester) async {
      final repo = await sampleRepository(tester, limits: const FaxUploadLimits(forward: FaxForwardMode.off));
      await pump(tester, repo: repo);
      await openForward(tester);
      expect(find.byKey(const ValueKey('fax-more-download')), findsOneWidget);
      expect(find.byKey(const ValueKey('fax-more-forward')), findsNothing);
    });

    testWidgets('forwarding to any address: Forward takes the addresses, with no domains named', (tester) async {
      final repo = await sampleRepository(tester);
      await pump(tester, repo: repo);
      await openForward(tester);
      await tester.tap(find.byKey(const ValueKey('fax-more-forward')));
      await tester.pumpAndSettle();
      expect(find.byKey(const ValueKey('fax-forward-domains')), findsNothing);
      await tester.enterText(find.byKey(const ValueKey('fax-forward-to')), 'buchhaltung@example.com');
      await tester.tap(find.byKey(const ValueKey('fax-forward-send')));
      await tester.pumpAndSettle();
      expect(repo.calls, contains('forward 40 buchhaltung@example.com'));
    });

    testWidgets("forwarding to listed domains: the sheet names them, and a refused address shows the server's words", (
      tester,
    ) async {
      final repo = await sampleRepository(
        tester,
        limits: const FaxUploadLimits(
          forward: FaxForwardMode.domains,
          forwardDomains: ['fernhill-it.de', 'example.org'],
        ),
      );
      repo.forwardRefusal = const ApiException(
        ApiFailure.refused,
        status: 422,
        code: 'fax_forward_domain',
        message: 'Faxes can only be forwarded to addresses at fernhill-it.de, example.org.',
      );
      await pump(tester, repo: repo);
      await openForward(tester);
      await tester.tap(find.byKey(const ValueKey('fax-more-forward')));
      await tester.pumpAndSettle();
      expect(find.text('Only addresses at fernhill-it.de, example.org.'), findsOneWidget);
      await tester.enterText(find.byKey(const ValueKey('fax-forward-to')), 'someone@gmail.example');
      await tester.tap(find.byKey(const ValueKey('fax-forward-send')));
      await tester.pumpAndSettle();
      expect(find.text('Faxes can only be forwarded to addresses at fernhill-it.de, example.org.'), findsOneWidget);
      expect(repo.calls.where((c) => c.startsWith('forward')), isEmpty);
    });

    testWidgets('delete asks first', (tester) async {
      final repo = await sampleRepository(tester);
      await pump(tester, repo: repo);
      await openFax(tester);
      await tester.tap(find.byKey(const ValueKey('fax-row-38')));
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(const ValueKey('fax-more')));
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(const ValueKey('fax-more-delete')));
      await tester.pumpAndSettle();
      expect(repo.calls, isNot(contains('delete 38')));
      await tester.tap(find.byKey(const ValueKey('fax-delete-confirm')));
      await tester.pumpAndSettle();
      expect(repo.calls, contains('delete 38'));
      expect(rowOrder(tester), isNot(contains('38')));
    });
  });

  group('the sender', () {
    FaxDocument doc(String name, FakeFaxRepository repo) => FaxDocument(
      name: name,
      bytes: repo.pagePng,
      mediaType: name.endsWith('.pdf') ? 'application/pdf' : 'image/png',
    );

    Future<void> openSender(WidgetTester tester) async {
      await openFax(tester);
      await tester.tap(find.byKey(const ValueKey('fax-new')));
      await tester.pumpAndSettle();
    }

    testWidgets('several files become one fax in the order the person sets', (tester) async {
      final repo = await sampleRepository(tester);
      final files = FakeFaxFiles();
      files.nextFiles = [doc('Angebot.pdf', repo), doc('Anlage.png', repo)];
      final scanner = FakeFaxScanner(pages: [doc('Scan 1.png', repo)]);
      await pump(tester, repo: repo, files: files, scanner: scanner);
      await openSender(tester);
      await tester.enterText(find.byKey(const ValueKey('fax-to')), '030 23125950');
      await tester.tap(find.byKey(const ValueKey('fax-add-files')));
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(const ValueKey('fax-add-scan')));
      await tester.pump(const Duration(milliseconds: 500));
      await tester.pumpAndSettle();
      expect(repo.previews.last.documents.map((d) => d.name), ['Angebot.pdf', 'Anlage.png', 'Scan 1.png']);
      // The scan up one place.
      await tester.tap(find.bySemanticsLabel('Move Scan 1.png up'));
      await tester.pump(const Duration(milliseconds: 500));
      await tester.pumpAndSettle();
      expect(repo.previews.last.documents.map((d) => d.name), ['Angebot.pdf', 'Scan 1.png', 'Anlage.png']);
      await tester.tap(find.bySemanticsLabel('Remove Angebot.pdf'));
      await tester.pump(const Duration(milliseconds: 500));
      await tester.pumpAndSettle();
      expect(find.byKey(const ValueKey('fax-preview-pages')), findsOneWidget);
      expect(find.text('Send 2 pages'), findsOneWidget);
      await tester.tap(find.byKey(const ValueKey('fax-send')));
      await tester.pumpAndSettle();
      expect(repo.sent, hasLength(1));
      expect(repo.sent.single.number, '030 23125950');
      expect(repo.sent.single.documents.map((d) => d.name), ['Scan 1.png', 'Anlage.png']);
      // Back in the list, where the fax waits to be sent.
      expect(find.text('Waiting to be sent'), findsWidgets);
    });

    for (final (name, limits, words) in [
      (
        'the server says 30 pages',
        const FaxUploadLimits(maxPages: 30),
        'A fax takes at most 30 pages. Leave some pages out or send two faxes.',
      ),
      ('the limits did not load', null, 'Too many pages: this server sends at most 40.'),
    ]) {
      testWidgets("a page limit in the app's words comes from the server's answer: $name", (tester) async {
        final repo = await sampleRepository(tester, limits: limits ?? const FaxUploadLimits())
          ..limitsError = limits == null ? Exception('offline') : null
          ..refusal = const ApiException(
            ApiFailure.refused,
            status: 422,
            code: 'fax_upload_too_many_pages',
            message: 'Too many pages: this server sends at most 40.',
          );
        final files = FakeFaxFiles()..nextFiles = [doc('Angebot.pdf', repo)];
        await pump(tester, repo: repo, files: files);
        await openSender(tester);
        await tester.enterText(find.byKey(const ValueKey('fax-to')), '030 23125950');
        await tester.tap(find.byKey(const ValueKey('fax-add-files')));
        await tester.pump(const Duration(milliseconds: 500));
        await tester.pumpAndSettle();
        expect(find.text(words), findsOneWidget);
        expect(find.textContaining('50 pages'), findsNothing);
      });
    }

    for (final (code, words) in [
      ('fax_upload_too_large', 'The files are larger than 20 MB. Leave some out or scan them at a lower resolution.'),
      ('fax_upload_too_many_pages', 'A fax takes at most 50 pages. Leave some pages out or send two faxes.'),
      (
        'fax_number_not_allowed',
        'Your extension may not call this number, so it cannot get a fax from you. Ask an administrator.',
      ),
      ('fax_recipient_help_line', 'Faxes never go to help lines. Call the number instead.'),
      ('fax_rate_limited', 'You sent 30 faxes in 10 minutes. Wait a moment.'),
    ]) {
      testWidgets('a refusal before dialling says why: $code', (tester) async {
        final repo = await sampleRepository(tester)
          ..refusal = ApiException(
            ApiFailure.refused,
            status: 422,
            code: code,
            message: 'You sent 30 faxes in 10 minutes. Wait a moment.',
          );
        final files = FakeFaxFiles()..nextFiles = [doc('Angebot.pdf', repo)];
        await pump(tester, repo: repo, files: files);
        await openSender(tester);
        await tester.enterText(find.byKey(const ValueKey('fax-to')), '030 23125950');
        await tester.tap(find.byKey(const ValueKey('fax-add-files')));
        await tester.pump(const Duration(milliseconds: 500));
        await tester.pumpAndSettle();
        expect(find.text(words), findsOneWidget);
        final send = tester.widget<NeoButton>(find.byKey(const ValueKey('fax-send')));
        expect(send.onPressed, isNull, reason: 'nothing is dialled while a refusal stands');
        expect(repo.sent, isEmpty);
      });
    }

    testWidgets('a double tap on Send sends one fax', (tester) async {
      final repo = await sampleRepository(tester);
      final files = FakeFaxFiles()..nextFiles = [doc('Angebot.pdf', repo)];
      await pump(tester, repo: repo, files: files, emergencyLookup: const Duration(milliseconds: 50));
      await openSender(tester);
      await tester.enterText(find.byKey(const ValueKey('fax-to')), '030 23125950');
      await tester.tap(find.byKey(const ValueKey('fax-add-files')));
      await tester.pump(const Duration(milliseconds: 500));
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(const ValueKey('fax-send')));
      await tester.tap(find.byKey(const ValueKey('fax-send')), warnIfMissed: false);
      await tester.pumpAndSettle();
      expect(repo.sent, hasLength(1));
    });

    testWidgets('an emergency number is refused here and never dialled', (tester) async {
      final repo = await sampleRepository(tester);
      final files = FakeFaxFiles();
      files.nextFiles = [doc('Angebot.pdf', repo)];
      await pump(tester, repo: repo, files: files);
      await openSender(tester);
      await tester.tap(find.byKey(const ValueKey('fax-add-files')));
      await tester.pump(const Duration(milliseconds: 500));
      final before = repo.previews.length;
      await tester.enterText(find.byKey(const ValueKey('fax-to')), _emergency);
      await tester.pump(const Duration(milliseconds: 500));
      await tester.pumpAndSettle();
      expect(find.text('Faxes never go to emergency numbers. Call the number instead.'), findsOneWidget);
      expect(repo.previews.length, before, reason: 'the number never left the phone');
      expect(repo.previews.map((d) => d.number), isNot(contains(_emergency)));
    });

    testWidgets('a printout opens the sender with its pages, and sending lets it go', (tester) async {
      final repo = await sampleRepository(tester);
      final (container, _) = await pump(tester, repo: repo);
      final done = <bool>[];
      openFaxSenderWithDocuments(container.read, [doc('Rechnung 1043.tif', repo)], onDone: done.add);
      await tester.pump(const Duration(milliseconds: 500));
      await tester.pumpAndSettle();
      expect(find.text('Rechnung 1043.tif'), findsOneWidget);
      await tester.enterText(find.byKey(const ValueKey('fax-to')), '030 23125950');
      await tester.pump(const Duration(milliseconds: 500));
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(const ValueKey('fax-send')));
      await tester.pumpAndSettle();
      expect(repo.sent.single.documents.map((d) => d.name), ['Rechnung 1043.tif']);
      expect(done, [true]);
    });

    testWidgets('a printout whose sender is closed is let go unsent', (tester) async {
      final repo = await sampleRepository(tester);
      final (container, _) = await pump(tester, repo: repo);
      final done = <bool>[];
      openFaxSenderWithDocuments(container.read, [doc('Rechnung 1043.tif', repo)], onDone: done.add);
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(const ValueKey('fax-sender-close')));
      await tester.pumpAndSettle();
      expect(done, [false]);
      expect(repo.sent, isEmpty);
    });

    testWidgets('no camera: the scan says so', (tester) async {
      final repo = await sampleRepository(tester);
      await pump(
        tester,
        repo: repo,
        scanner: FakeFaxScanner(problem: FaxScanProblem.noCamera),
      );
      await openSender(tester);
      await tester.tap(find.byKey(const ValueKey('fax-add-scan')));
      await tester.pumpAndSettle();
      expect(find.text('This device has no camera to scan with.'), findsOneWidget);
    });

    testWidgets('the camera off for NeoPBX: the scan says how to turn it on and opens the phone settings', (
      tester,
    ) async {
      final repo = await sampleRepository(tester);
      final permissions = FakeAppPermissions();
      // The plain camera path on Android, over the chat platform's photo
      final platform = FakeChatPlatform(cameraDenied: 'for_good');
      await pump(tester, repo: repo, scanner: CameraFaxScanner(platform), permissions: permissions);
      await openSender(tester);
      await tester.tap(find.byKey(const ValueKey('fax-add-scan')));
      await tester.pumpAndSettle();
      expect(
        find.text("The camera is off for NeoPBX. Turn on Camera for NeoPBX in the phone's settings, then try again."),
        findsOneWidget,
      );
      expect(find.text('This device has no camera to scan with.'), findsNothing);
      await tester.tap(find.byKey(const ValueKey('fax-camera-settings')));
      await tester.pumpAndSettle();
      expect(permissions.openedSettingsCount, 1);
    });

    testWidgets('the scan tells a refusal from a phone without a camera', (tester) async {
      late BuildContext ctx;
      await tester.pumpWidget(
        MaterialApp(
          home: Builder(
            builder: (c) {
              ctx = c;
              return const SizedBox();
            },
          ),
        ),
      );
      Future<FaxScanProblem?> problemOf(FakeChatPlatform p) async {
        try {
          await CameraFaxScanner(p).scan(ctx, firstNumber: 1);
          return null;
        } on FaxScanException catch (e) {
          return e.problem;
        }
      }

      expect(await problemOf(FakeChatPlatform(cameraDenied: 'once')), FaxScanProblem.cameraOff);
      expect(await problemOf(FakeChatPlatform(cameraDenied: 'for_good')), FaxScanProblem.cameraOff);
      expect(await problemOf(FakeChatPlatform(cameraUnavailable: true)), FaxScanProblem.noCamera);
      // Allowed: the camera app opens, and closing it without a photo ends the scan
      expect(await problemOf(FakeChatPlatform()), isNull);
    });

    testWidgets('a photo that fails after the first page fails the scan, never a fax with a page missing', (
      tester,
    ) async {
      late BuildContext ctx;
      await tester.pumpWidget(
        MaterialApp(
          theme: neoTheme(neoLight),
          localizationsDelegates: AppLocalizations.localizationsDelegates,
          supportedLocales: AppLocalizations.supportedLocales,
          home: Builder(
            builder: (c) {
              ctx = c;
              return const SizedBox();
            },
          ),
        ),
      );
      final dir = Directory.systemTemp.createTempSync('fax-scan');
      addTearDown(() => dir.deleteSync(recursive: true));
      final photo = File('${dir.path}/page.png');
      Object? outcome;
      await tester.runAsync(() async {
        photo.writeAsBytesSync(await encodePng(GrayImage(40, 60, Uint8List(40 * 60)..fillRange(0, 40 * 60, 230))));
      });
      final scan = CameraFaxScanner(_SecondPhotoFails(photo.path))
          .scan(ctx, firstNumber: 1)
          .then<void>((pages) => outcome = pages, onError: (Object e) => outcome = e);
      for (var i = 0; i < 500 && outcome == null; i++) {
        await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 10)));
        await tester.pump(const Duration(milliseconds: 500));
        final use = find.byKey(const ValueKey('crop-use')).hitTestable();
        if (use.evaluate().isNotEmpty) await tester.tap(use);
      }
      expect(outcome, isA<FaxScanException>().having((e) => e.problem, 'problem', FaxScanProblem.failed));
      await scan;
    });

    testWidgets('retrying a failed connection previews the same fax draft', (tester) async {
      final repo = await sampleRepository(tester);
      final attempts = <Completer<ServerConnection?>>[];
      final (container, _) = await pump(
        tester,
        overrides: [
          connectionProvider.overrideWith((ref, id) {
            attempts.add(Completer());
            return attempts.last.future;
          }),
          faxAvailableProvider.overrideWithValue(true),
          faxRepositoryProvider.overrideWith(
            (ref) => ref.watch(connectionProvider('fernhill')).value == null ? null : repo,
          ),
        ],
      );
      openFaxSenderWithDocuments(container.read, [
        doc('Angebot.pdf', repo),
      ], recipient: const FaxContact('Clara', '030 23125950'));
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 500));
      attempts.single.complete(null);
      await tester.pumpAndSettle();
      expect(find.text('Angebot.pdf'), findsOneWidget);
      expect(repo.previews, isEmpty);
      expect(find.text('Could not reach the server. Check your connection and try again.'), findsOneWidget);
      await tester.tap(find.text('Try again'));
      await tester.pump();
      expect(attempts, hasLength(2));
      attempts.last.complete(
        ServerConnection(
          address: fernhill().address,
          cookies: CookieJar(),
          caller: _UnusedCaller(),
          openLive: () => throw UnimplementedError(),
        ),
      );
      await tester.pumpAndSettle();
      expect(find.text('Try again'), findsNothing);
      expect(find.byKey(const ValueKey('fax-preview-pages')), findsOneWidget);
      await tester.tap(find.byKey(const ValueKey('fax-send')));
      await tester.pumpAndSettle();
      expect(repo.sent.single.number, '030 23125950');
      expect(repo.sent.single.documents.single.name, 'Angebot.pdf');
    });

    testWidgets('someone who may not send is told once, with no fields', (tester) async {
      final repo = NoSendRepository(await sampleRepository(tester));
      await pump(tester, repo: repo);
      await openSender(tester);
      expect(find.byKey(const ValueKey('fax-cannot-send')), findsOneWidget);
      expect(find.byKey(const ValueKey('fax-to')), findsNothing);
    });
  });
}

class _UnusedCaller extends Fake implements ApiCaller {}

/// A person without an extension: reads their box, may send from none.
class NoSendRepository extends FakeFaxRepository {
  NoSendRepository(FakeFaxRepository base) : super(boxes: base.boxes, faxes: base.faxes, pagePng: base.pagePng);

  @override
  Future<List<FaxBoxInfo>> sendableBoxes() async => const [];
}
