import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:ui' show AppExitResponse;

import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_riverpod/misc.dart' show Override;
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:neopbx/app/providers.dart';
import 'package:neopbx/app/router.dart';
import 'package:neopbx/core/api/api_caller.dart';
import 'package:neopbx/core/events/live_events.dart';
import 'package:neopbx/core/logging/app_log.dart';
import 'package:neopbx/core/platform/desktop_links.dart';
import 'package:neopbx/core/platform/desktop_window.dart';
import 'package:neopbx/core/storage/stores.dart';
import 'package:neopbx/design/design.dart';
import 'package:neopbx/features/calls/call_providers.dart';
import 'package:neopbx/features/calls/call_samples.dart';
import 'package:neopbx/features/calls/call_state.dart';
import 'package:neopbx/features/contacts/contacts_models.dart';
import 'package:neopbx/features/contacts/contacts_providers.dart';
import 'package:neopbx/features/contacts/contacts_repository.dart';
import 'package:neopbx/features/desktop/desktop_integration.dart';
import 'package:neopbx/features/desktop/desktop_providers.dart';
import 'package:neopbx/features/desktop/fax_printer/fax_popup.dart';
import 'package:neopbx/features/desktop/fax_printer/fax_popup_session.dart';
import 'package:neopbx/features/desktop/fax_printer/printer_controller.dart';
import 'package:neopbx/features/desktop/fax_printer/printer_link.dart';
import 'package:neopbx/features/desktop/fax_printer/printout_queue.dart';
import 'package:neopbx/features/desktop/policy.dart';
import 'package:neopbx/features/desktop/strip/strip_state.dart';
import 'package:neopbx/features/desktop/tray/tray_providers.dart';
import 'package:neopbx/features/desktop/window/start_in_tray.dart';
import 'package:neopbx/features/fax/fax_models.dart';
import 'package:neopbx/features/fax/fax_providers.dart';
import 'package:neopbx/features/fax/fax_repository.dart';
import 'package:neopbx/features/fax/fax_sender.dart';
import 'package:neopbx/features/settings/app_lock_guard.dart';
import 'package:neopbx/features/settings/settings_providers.dart';
import 'package:neopbx/features/settings/settings_screen.dart';
import 'package:neopbx/l10n/gen/app_localizations_en.dart';

import '../../support/harness.dart';
import '../../support/settings.dart';
import '../fax/fax_samples.dart';

class _Keyring extends MemorySecretStore {
  bool locked = false;

  @override
  Future<void> write(String key, String value) async {
    if (locked) throw StateError('sensitive detail');
    await super.write(key, value);
  }
}

class _Loopback extends HttpOverrides {}

class _Boxes extends FakeFaxRepository {
  bool allowed = true;

  @override
  Future<List<FaxBoxInfo>> sendableBoxes() async => allowed ? [...boxes] : [];
}

class _Unreachable extends FakeFaxRepository {
  bool down = false;

  @override
  Future<List<FaxBoxInfo>> sendableBoxes() async {
    if (down) throw const SocketException('no route to the phone system');
    return [...boxes];
  }
}

/// A printer whose printouts each have a page of their own.
class _PagesOfTheirOwn extends _Printer {
  final _pages = <String, Uint8List>{};

  Uint8List pageOf(String id) => _pages.putIfAbsent(id, () => Uint8List.fromList([...utf8.encode(id), _pages.length]));

  @override
  Future<Uint8List> preview(String id, int page) async {
    previews.add((id, page));
    return pageOf(id);
  }
}

/// Answers the app's access check at once and the fax window only when [gate] opens.
class _SlowLines extends FakeFaxRepository {
  _SlowLines()
    : super(
        boxes: const [
          FaxBoxInfo(id: '1', name: 'Clara Fernhill', faxNumber: '+493023125400'),
          FaxBoxInfo(id: '2', name: 'Head office', faxNumber: '+493023125000'),
        ],
      );

  final gate = Completer<void>();
  int asked = 0;

  @override
  Future<List<FaxBoxInfo>> sendableBoxes() async {
    if (asked++ > 0) await gate.future;
    return [...boxes];
  }
}

class _DelayedSend extends FakeFaxRepository {
  final reply = Completer<void>();

  @override
  Future<FaxItem> send(FaxDraft draft) async {
    final fax = await super.send(draft);
    await reply.future;
    return fax;
  }
}

class _Popup extends FaxPopupWindow {
  _Popup({this.more = false}) : super(FixedDesktopWindow());

  final bool more;
  int opened = 0;
  bool visible = false;
  late void Function(PopupMessage) act;
  final data = ValueNotifier<PopupMessage>({});

  @override
  Future<void> open(void Function(PopupMessage) action) async {
    opened++;
    visible = true;
    act = action;
  }

  @override
  void update(PopupMessage state) {
    data.value = state;
    if (more && state['ready'] == true) scheduleMicrotask(() => act({'action': 'more'}));
  }

  @override
  void close() {
    visible = false;
    data.value = {};
  }

  int handedOver = 0;

  @override
  void handOver() => handedOver++;

  void mount(WidgetTester tester) {
    final navigator = tester.state<NavigatorState>(find.byType(Navigator).first);
    final entry = OverlayEntry(
      builder: (_) => ValueListenableBuilder(
        valueListenable: data,
        builder: (context, state, _) => state.isEmpty ? const SizedBox.shrink() : FaxPopupApp(data: state, send: act),
      ),
    );
    navigator.overlay!.insert(entry);
  }
}

class _Printer implements PrinterLink {
  _Printer({this.registered = false, this.waiting, this.lost = 0});

  @override
  final bool registered;
  @override
  final PrinterWaiting? waiting;
  @override
  final int lost;
  @override
  bool background = false;
  @override
  bool backgroundElevated = false;
  @override
  String version = '';
  int agentQuits = 0;
  bool agentHolds = false;
  @override
  Future<bool> quitAgent() async {
    agentQuits++;
    return !agentHolds;
  }

  final modes = <bool>[];
  @override
  Future<void> setMode({required bool openApp}) async => modes.add(openApp);

  final previewReady = <bool>[];

  @override
  Future<void> setPreviewReady(bool ready) async => previewReady.add(ready);

  @override
  Future<bool> proven() async => true;

  PrinterWaiting? resuming;
  final changes = StreamController<PrinterEvent>.broadcast();
  final items = <Printout>[];
  final removed = <String>[];
  final applied = <({bool want, bool admin, bool keep})>[];
  final joined = <(String, int)>[];
  String result = 'ready';
  bool move = false;
  String? message;
  String removal = 'off';
  String onSignOut = 'kept';
  bool failListing = false;
  bool missingOnDelete = false;
  PrinterStatus? previous;
  bool stopped = false;
  Completer<void>? listing;
  int? pending;
  PrinterQuit? failQuit;
  final decisions = <String>[];

  @override
  Future<int?> quit(PrinterQuit action) async {
    final converting = pending;
    if (converting == null) return null;
    decisions.add(action.name);
    if (failQuit == action) {
      failQuit = null;
      throw const PrinterFailure();
    }
    return items.length + converting;
  }

  final previews = <(String, int)>[];
  final boundary = <PrinterJob>[];
  Completer<void>? boundaryRead;
  int boundaryReads = 0;

  @override
  Future<List<PrinterJob>> jobs() async {
    boundaryReads++;
    if (boundaryRead case final pending?) await pending.future;
    return boundary.toList();
  }

  @override
  Future<Uint8List> preview(String id, int page) async {
    previews.add((id, page));
    return base64Decode('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=');
  }

  @override
  Stream<PrinterEvent> get events => changes.stream;

  void printPage(String id, {DateTime? received}) {
    items.add(Printout(id, '$id.tif', 1, received ?? DateTime.now()));
    changes.add(const PrinterEvent('printouts'));
  }

  @override
  Future<PrinterStatus> apply({required bool want, required bool admin, required bool keep}) async {
    applied.add((want: want, admin: admin, keep: keep));
    stopped = false;
    return previous = want
        ? PrinterStatus(result, name: 'NeoPBX Fax', message: message, waiting: resuming, pending: pending, move: move)
        : PrinterStatus(keep ? onSignOut : removal, pending: pending);
  }

  @override
  Future<PrinterStatus> status() async => previous ?? const PrinterStatus('off');

  @override
  Future<PrintoutList> printouts() async {
    if (failListing) {
      failListing = false;
      throw const PrinterFailure();
    }
    final read = listing;
    listing = null;
    if (read != null) await read.future;
    return (items: items.toList(), pending: pending);
  }

  @override
  Future<Uint8List> pages(String id) async =>
      Uint8List.fromList([73, 73, items.firstWhere((item) => item.id == id).pages]);

  @override
  Future<void> join(String id, int maxPages) async {
    joined.add((id, maxPages));
    final index = items.indexWhere((item) => item.id == id);
    final item = items[index];
    final next = items.removeAt(index + 1);
    items[index] = Printout(id, item.name, item.pages + next.pages, item.received);
    changes.add(const PrinterEvent('printouts'));
  }

  @override
  Future<void> delete(String id) async {
    removed.add(id);
    if (missingOnDelete || !items.any((item) => item.id == id)) throw const PrinterFailure();
    items.removeWhere((item) => item.id == id);
    changes.add(const PrinterEvent('printouts'));
  }

  @override
  void cancelPending() {}

  @override
  Future<void> stop() async {
    decisions.add('eof');
    stopped = true;
  }
}

Future<ProviderContainer> _desktop(
  WidgetTester tester,
  _Printer printer,
  FakeFaxRepository repo, {
  Future<PolicyFile> Function()? policy,
  Stream<CallViewState?>? calls,
  _Popup? popup,
  ContactsRepository? contacts,
  Map<String, String> extraPrefs = const {},
  BackgroundCommands? background,
  StartPrinter? start,
  List<Override> extra = const [],
}) async {
  addTearDown(() async {
    if (!printer.changes.isClosed) await printer.changes.close();
  });
  return pumpApp(
    tester,
    size: const Size(416, 800),
    faxRepository: repo,
    extraPrefs: extraPrefs,
    overrides: [
      desktopWindowProvider.overrideWithValue(FixedDesktopWindow()),
      faxPopupFactoryProvider.overrideWithValue(() => popup ?? _Popup(more: true)),
      if (contacts != null) contactsRepositoryProvider.overrideWithValue(contacts),
      if (popup != null) emergencyNumberProvider.overrideWithValue((number) async => number == '112' ? number : null),
      desktopIntegrationProvider.overrideWithValue(
        DesktopIntegration(platform: TargetPlatform.android, environment: const {}),
      ),
      startPrinterProvider.overrideWithValue(start ?? ({required wanted}) async => printer),
      backgroundPrinterProvider.overrideWithValue(() => background),
      if (policy != null) policyReaderProvider.overrideWithValue(policy),
      if (calls != null) currentCallProvider.overrideWith((ref) => calls),
      ...extra,
    ],
  );
}

/// A phone system out of reach until the test says otherwise.
class _AwayBoxes extends FakeFaxRepository {
  bool away = true;

  @override
  Future<List<FaxBoxInfo>> sendableBoxes() =>
      away ? Future.error(const ApiException(ApiFailure.network)) : super.sendableBoxes();
}

Future<void> _settle(WidgetTester tester) async {
  await tester.pump();
  await tester.pump(const Duration(milliseconds: 500));
  await tester.pumpAndSettle();
}

Future<void> _sendFirst(WidgetTester tester, _Printer printer, _DelayedSend repo, {bool second = false}) async {
  printer.printPage('outgoing');
  await _settle(tester);
  if (second) {
    printer.printPage('next');
    await _settle(tester);
  }
  await tester.enterText(find.byKey(const ValueKey('fax-to')), '030 23125950');
  await _settle(tester);
  await tester.tap(find.byKey(const ValueKey('fax-send')));
  await tester.pump();
  expect(repo.sent.single.documents.single.bytes.last, 1);
}

Future<void> _signInAgain(WidgetTester tester, ProviderContainer container) async {
  final systems = container.read(phoneSystemsProvider.notifier);
  await systems.markSignedOut('fernhill');
  await _settle(tester);
  await systems.addAppSession(fernhill(), testAppSession(sessionId: 'session-next'));
  await _settle(tester);
}

Future<void> _reopen(WidgetTester tester, ProviderContainer container) async {
  await _signInAgain(tester, container);
  await tester.tap(find.byKey(const ValueKey('fax-printouts-open')));
  await _settle(tester);
  expect(find.text('outgoing.tif'), findsOneWidget);
}

void main() {
  const linux = TargetPlatformVariant(<TargetPlatform>{TargetPlatform.linux});

  testWidgets('popup says it receives the printout from its first frame and fills only the matching accepted job', (
    tester,
  ) async {
    final printer = _Printer();
    final popup = _Popup();
    final container = await _desktop(tester, printer, FakeFaxRepository(), popup: popup);
    popup.mount(tester);
    await container.read(desktopWindowProvider).hide();
    const pending = PrinterJob('new', 'pending', offerOnly: false);
    const older = PrinterJob('old', 'pending', offerOnly: true);
    printer.changes.add(const PrinterEvent('printouts', jobs: [older, PrinterJob('new', 'receiving')]));
    await _settle(tester);
    expect(popup.opened, 0);
    printer.changes.add(const PrinterEvent('printouts', jobs: [pending, older]));
    await tester.pump();
    await tester.pump();
    expect(popup.visible, isTrue);
    expect(find.text('Receiving the printout'), findsOneWidget);
    expect(await container.read(desktopWindowProvider).visible(), isFalse);
    printer.items.add(Printout('old', 'old.tif', 1, DateTime.now(), offerOnly: true));
    printer.items.add(Printout('new', 'new.tif', 2, DateTime.now(), offerOnly: false));
    printer.changes.add(const PrinterEvent('printouts', jobs: [PrinterJob('old', 'listed'), pending]));
    await _settle(tester);
    expect(printer.previews, isEmpty);
    expect(container.read(faxPrinterProvider).waiting.single.id, 'old');
    printer.changes.add(
      const PrinterEvent('printouts', jobs: [PrinterJob('new', 'listed'), PrinterJob('old', 'listed')]),
    );
    await _settle(tester);
    expect(popup.opened, 1);
    expect(printer.previews, [('new', 1)]);
    expect(find.text('Receiving the printout'), findsNothing);
    expect(find.text('Page 1 of 2'), findsOneWidget);
    await tester.tap(find.byIcon(NeoIcons.next).last);
    await _settle(tester);
    expect(printer.previews.last, ('new', 2));
    expect(find.text('Page 2 of 2'), findsOneWidget);
  }, variant: linux);

  testWidgets('a printer that keeps failing brings the window up once, not at every check (#3214)', (tester) async {
    var starts = 0;
    final container = await _desktop(
      tester,
      _Printer(),
      FakeFaxRepository(),
      start: ({required wanted}) async {
        starts++;
        throw const FileSystemException('no program');
      },
    );
    final window = container.read(desktopWindowProvider) as FixedDesktopWindow;
    await _settle(tester);
    expect(window.events, ['show']);
    await window.hide();
    final before = starts;
    container.read(faxPrinterProvider.notifier).refresh();
    await _settle(tester);
    expect(starts, greaterThan(before), reason: 'the check tried again');
    expect(window.events, ['show', 'hide']);
  }, variant: linux);

  for (final passed in [false, true]) {
    testWidgets(
      'started in the tray, the window says that the printer fails once a person opens it (#3226), passed by then: $passed',
      (tester) async {
        final failing = _Printer()..result = 'failed';
        final started = Completer<PrinterLink?>();
        final container = await _desktop(
          tester,
          failing,
          FakeFaxRepository(),
          start: ({required wanted}) => started.future,
          extra: [desktopLinksProvider.overrideWithValue(_WakeLinks(const Stream.empty(), hidden: true))],
        );
        final window = container.read(desktopWindowProvider) as FixedDesktopWindow;
        final l10n = AppLocalizationsEn();
        Future<void> shown(bool on) async {
          window.shown = on;
          for (final state
              in on
                  ? [AppLifecycleState.inactive, AppLifecycleState.resumed]
                  : [AppLifecycleState.inactive, AppLifecycleState.hidden]) {
            tester.binding.handleAppLifecycleStateChanged(state);
          }
          await tester.pump(const Duration(seconds: 1));
          await tester.pump(const Duration(milliseconds: 300));
        }

        // The app asks at its start how it was started (startDesktopIntegration)
        container.listen(unopenedInTrayProvider, (_, _) {});
        await _settle(tester);
        started.complete(failing);
        // It shows for a moment until the tray takes it
        await tester.pump(const Duration(seconds: 1));
        await shown(false);
        expect(window.events, isEmpty);

        // A call rings in the small window, and nobody takes it
        container.read(stripProvider.notifier).setPopup(true);
        await shown(true);
        container.read(stripProvider.notifier).setPopup(false);
        await shown(false);
        expect(find.text(l10n.desktopFaxUnavailable), findsNothing);

        if (passed) {
          failing.result = 'ready';
          container.read(faxPrinterProvider.notifier).refresh();
          await tester.pump(const Duration(seconds: 1));
          expect(container.read(faxPrinterProvider).status.state, 'ready');
        }
        await shown(true);
        expect(find.text(l10n.desktopFaxUnavailable), passed ? findsNothing : findsOneWidget);
      },
      variant: linux,
    );
  }

  testWidgets('the periodic access check keeps the fax window open and later prints shown while the system is away', (
    tester,
  ) async {
    final printer = _Printer();
    final popup = _Popup();
    final repo = _Unreachable();
    final container = await _desktop(tester, printer, repo, popup: popup);
    popup.mount(tester);
    printer.printPage('first');
    await _settle(tester);
    expect(popup.opened, 1);
    expect(popup.visible, isTrue);
    // The phone system does not answer when the app checks again: nothing about the printer changed
    repo.down = true;
    container.read(faxPrinterProvider.notifier).refresh();
    await _settle(tester);
    expect(popup.visible, isTrue, reason: 'the check closed the window the person was filling in');
    popup.act({'action': 'close'});
    await _settle(tester);
    expect(popup.visible, isFalse);
    printer.printPage('second');
    await _settle(tester);
    expect(popup.opened, 2, reason: 'a print after the check did not open the window');
    expect(popup.visible, isTrue);
  }, variant: linux);

  testWidgets('the fax window names the document while its pages come in', (tester) async {
    final printer = _Printer();
    final popup = _Popup();
    await _desktop(tester, printer, FakeFaxRepository(), popup: popup);
    popup.mount(tester);
    printer.changes.add(
      const PrinterEvent(
        'printouts',
        jobs: [PrinterJob('new', 'pending', offerOnly: false, name: 'letter.txt - Notepad')],
      ),
    );
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 300));
    expect(popup.visible, isTrue);
    expect(find.text('Receiving the printout'), findsOneWidget);
    expect(find.byKey(const ValueKey('fax-popup-name')), findsOneWidget);
    expect(find.text('letter.txt'), findsOneWidget);
  }, variant: linux);

  testWidgets('a second print never shows the first print\'s page, also when it comes right after it', (tester) async {
    final printer = _PagesOfTheirOwn();
    final popup = _Popup();
    await _desktop(tester, printer, FakeFaxRepository(), popup: popup);
    popup.mount(tester);
    printer.changes.add(
      const PrinterEvent('printouts', jobs: [PrinterJob('first', 'pending', offerOnly: false, preview: true)]),
    );
    await _settle(tester);
    expect(popup.data.value['image'], printer.pageOf('first'));
    printer.items.add(Printout('first', 'first.tif', 1, DateTime.now(), offerOnly: false));
    printer.changes.add(const PrinterEvent('printouts', jobs: [PrinterJob('first', 'listed', offerOnly: false)]));
    await _settle(tester);
    popup.act({'action': 'discard'});
    await _settle(tester);
    expect(popup.visible, isFalse);
    // The next print: its window has no page until its own is drawn
    printer.changes.add(const PrinterEvent('printouts', jobs: [PrinterJob('second', 'pending', offerOnly: false)]));
    await tester.pump();
    await tester.pump();
    expect(popup.visible, isTrue);
    expect(popup.data.value['image'], isNull);
    expect(find.text('Receiving the printout'), findsOneWidget);
    printer.changes.add(
      const PrinterEvent('printouts', jobs: [PrinterJob('second', 'pending', offerOnly: false, preview: true)]),
    );
    await _settle(tester);
    expect(popup.data.value['image'], printer.pageOf('second'));
    expect(printer.previews.where((p) => p.$1 == 'second').map((p) => p.$2), [1]);
  }, variant: linux);

  testWidgets('the fax window opens at its final layout: the To field never moves when lines and pages come', (
    tester,
  ) async {
    final printer = _Printer();
    final popup = _Popup();
    final repo = _SlowLines();
    await _desktop(tester, printer, repo, popup: popup);
    popup.mount(tester);
    printer.changes.add(const PrinterEvent('printouts', jobs: [PrinterJob('new', 'pending', offerOnly: false)]));
    await tester.pump();
    await tester.pump();
    expect(popup.visible, isTrue);
    // The first frame: no page yet, the lines still being asked for, From already filled from the last answer
    final to = find.byKey(const ValueKey('fax-popup-to'));
    final first = tester.getRect(to);
    // The page area ends where the name starts: it has its final size before the page comes
    final name = find.byKey(const ValueKey('fax-popup-name'));
    final area = tester.getRect(name);
    expect(find.byKey(const ValueKey('fax-popup-from')), findsOneWidget);
    expect(find.textContaining('Clara Fernhill', findRichText: true), findsOneWidget);
    expect(popup.data.value['image'], isNull);
    // The first page, then the lines, then all three pages
    printer.changes.add(
      const PrinterEvent('printouts', jobs: [PrinterJob('new', 'pending', offerOnly: false, preview: true)]),
    );
    await tester.pump();
    await tester.pump();
    expect(popup.data.value['image'], isNotNull);
    expect(tester.getRect(to), first, reason: 'the To field moved when the first page came');
    repo.gate.complete();
    printer.items.add(Printout('new', 'new.tif', 3, DateTime.now(), offerOnly: false));
    printer.changes.add(const PrinterEvent('printouts', jobs: [PrinterJob('new', 'listed', offerOnly: false)]));
    await _settle(tester);
    expect(find.text('Page 1 of 3'), findsOneWidget);
    expect(popup.data.value['ready'], isTrue);
    expect(tester.getRect(to), first, reason: 'the To field moved when the lines or the pages came');
    expect(tester.getRect(name), area, reason: 'the page area changed its size when the pages came');
  }, variant: linux);

  testWidgets('a name Windows made up never shows; the fax window says Printout, and never the .tif file', (
    tester,
  ) async {
    final printer = _Printer();
    final popup = _Popup();
    await _desktop(tester, printer, FakeFaxRepository(), popup: popup);
    popup.mount(tester);
    printer.changes.add(
      const PrinterEvent(
        'printouts',
        jobs: [PrinterJob('new', 'pending', offerOnly: false, name: 'Local Downlevel Document')],
      ),
    );
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 300));
    expect(find.text('Printout'), findsOneWidget);
    printer.items.add(Printout('new', 'Local Downlevel Document.tif', 2, DateTime.now(), offerOnly: false));
    printer.changes.add(const PrinterEvent('printouts', jobs: [PrinterJob('new', 'listed', offerOnly: false)]));
    await _settle(tester);
    expect(find.text('Printout'), findsOneWidget);
    expect(find.textContaining('Downlevel'), findsNothing);
    expect(find.textContaining('.tif'), findsNothing);
  }, variant: linux);

  test('printout names: the document without its program, the app\'s word for the names Windows makes up', () {
    for (final generic in [
      null,
      '',
      '  ',
      'Local Downlevel Document',
      'Local Downlevel Document.tif',
      'Remote Downlevel Document',
      'Print Document',
      'print document',
      'Document',
      'Untitled',
      'No Document Name',
      'Printing',
      'Print job',
    ]) {
      expect(printoutTitle(generic, 'Printout'), 'Printout', reason: '"$generic"');
    }
    expect(printoutTitle('letter.txt - Notepad', 'Printout'), 'letter.txt');
    expect(printoutTitle('letter.txt - Notepad.tif', 'Printout'), 'letter.txt');
    expect(printoutTitle('Microsoft Word - Offer 2026.docx', 'Printout'), 'Offer 2026.docx');
    expect(printoutTitle('Invoice 4711.pdf - Adobe Acrobat Reader (64-bit)', 'Printout'), 'Invoice 4711.pdf');
    expect(printoutTitle('invoice.pdf.TIFF', 'Printout'), 'invoice.pdf');
    expect(printoutTitle('Quarterly report', 'Printout'), 'Quarterly report');
    expect(printoutTitle('Smith - Jones contract', 'Printout'), 'Smith - Jones contract');
  });

  testWidgets("the first page's preview reaches the fax window while the printer's queue is busy", (tester) async {
    final printer = _Printer();
    final popup = _Popup();
    await _desktop(tester, printer, FakeFaxRepository(), popup: popup);
    popup.mount(tester);
    printer.changes.add(const PrinterEvent('printouts', jobs: [PrinterJob('long', 'pending', offerOnly: false)]));
    await _settle(tester);
    expect(popup.visible, isTrue);
    // Something else holds the queue: a list read that does not come back yet (#2401)
    final held = printer.listing = Completer<void>();
    printer.items.add(Printout('other', 'other.tif', 1, DateTime.now(), offerOnly: true));
    printer.changes.add(
      const PrinterEvent(
        'printouts',
        jobs: [PrinterJob('long', 'pending', offerOnly: false), PrinterJob('other', 'listed', offerOnly: true)],
      ),
    );
    await tester.pump();
    expect(printer.listing, isNull, reason: 'the list read holds the queue');
    printer.changes.add(
      const PrinterEvent(
        'printouts',
        jobs: [
          PrinterJob('long', 'pending', offerOnly: false, preview: true),
          PrinterJob('other', 'listed', offerOnly: true),
        ],
      ),
    );
    await tester.pump();
    await tester.pump();
    expect(printer.previews, [('long', 1)]);
    held.complete();
    await _settle(tester);
    expect(printer.previews, [('long', 1)], reason: 'asked once');
  }, variant: linux);

  testWidgets('a long printout shows its first page while the rest is drawn, and sends only with all pages', (
    tester,
  ) async {
    final printer = _Printer();
    final popup = _Popup();
    await _desktop(tester, printer, FakeFaxRepository(), popup: popup);
    popup.mount(tester);
    printer.changes.add(const PrinterEvent('printouts', jobs: [PrinterJob('long', 'pending', offerOnly: false)]));
    await _settle(tester);
    expect(popup.visible, isTrue);
    expect(printer.previews, isEmpty);
    // Where to send it from is there before the pages
    expect(popup.data.value['boxes'], isNotEmpty);
    // The program has drawn the first page; the others are still on their way
    printer.changes.add(
      const PrinterEvent('printouts', jobs: [PrinterJob('long', 'pending', offerOnly: false, preview: true)]),
    );
    await _settle(tester);
    expect(printer.previews, [('long', 1)]);
    expect(popup.data.value['image'], isNotNull);
    expect(popup.data.value['ready'], isFalse);
    expect(popup.data.value['pages'], 0);
    // Asked once, also when the program says it again
    printer.changes.add(
      const PrinterEvent('printouts', jobs: [PrinterJob('long', 'pending', offerOnly: false, preview: true)]),
    );
    await _settle(tester);
    expect(printer.previews, [('long', 1)]);
    printer.items.add(Printout('long', 'long.tif', 72, DateTime.now(), offerOnly: false));
    printer.changes.add(const PrinterEvent('printouts', jobs: [PrinterJob('long', 'listed', offerOnly: false)]));
    await _settle(tester);
    expect(popup.data.value['pages'], 72);
    expect(popup.data.value['ready'], isTrue);
  }, variant: linux);

  testWidgets('popup ignores replay, unknown freshness, waiting jobs and their listing', (tester) async {
    final printer = _Printer();
    final popup = _Popup();
    final container = await _desktop(tester, printer, FakeFaxRepository(), popup: popup);
    printer.changes.add(
      PrinterEvent.fromJson(
        jsonDecode('{"type":"printouts","replay":true,"jobs":[{"id":"prior","state":"pending","offer_only":false}]}')
            as Map<String, Object?>,
      ),
    );
    printer.changes.add(
      const PrinterEvent(
        'printouts',
        jobs: [
          PrinterJob('waiting', 'pending', offerOnly: true),
          PrinterJob('unknown', 'pending'),
          PrinterJob('prior', 'pending', offerOnly: false),
        ],
      ),
    );
    await _settle(tester);
    expect(popup.opened, 0);
    final queued = DateTime(2026, 12, 12);
    printer.items.add(Printout('prior', 'prior.tif', 1, DateTime.now(), queued: queued, offerOnly: false));
    printer.changes.add(const PrinterEvent('printouts', jobs: [PrinterJob('prior', 'listed')]));
    await _settle(tester);
    expect(popup.opened, 0);
    expect(container.read(faxPrinterProvider).since, queued);
    await container.read(faxPrinterProvider.notifier).take();
    await _settle(tester);
    expect(popup.opened, 1);
  }, variant: linux);

  testWidgets('popup buffers a sign-in snapshot and offers the earlier receiving ID even after clock rollback', (
    tester,
  ) async {
    final printer = _Printer();
    final popup = _Popup();
    final container = await _desktop(tester, printer, FakeFaxRepository(), popup: popup);
    printer.changes.add(const PrinterEvent('printouts', jobs: [], replay: true));
    await _settle(tester);
    await container.read(phoneSystemsProvider.notifier).markSignedOut('fernhill');
    await _settle(tester);
    printer.boundary.add(const PrinterJob('before', 'receiving'));
    final boundary = printer.boundaryRead = Completer<void>();
    await container.read(phoneSystemsProvider.notifier).addAppSession(fernhill(), testAppSession(sessionId: 'again'));
    await _settle(tester);
    printer.changes.add(const PrinterEvent('printouts', jobs: [PrinterJob('before', 'pending', offerOnly: false)]));
    await _settle(tester);
    expect(popup.opened, 0);
    boundary.complete();
    await _settle(tester);
    printer.items.add(
      Printout('before', 'old.tif', 1, DateTime.now().add(const Duration(minutes: 8)), offerOnly: false),
    );
    printer.changes.add(const PrinterEvent('printouts', jobs: [PrinterJob('before', 'listed')]));
    await _settle(tester);
    expect(popup.opened, 0);
    expect(container.read(faxPrinterProvider).waiting.single.id, 'before');
    printer.changes.add(const PrinterEvent('printouts', jobs: [PrinterJob('after', 'pending', offerOnly: false)]));
    await _settle(tester);
    expect(popup.opened, 1);
  }, variant: linux);

  testWidgets('popup explains a refusal in place and closes when an accepted print is cancelled', (tester) async {
    final printer = _Printer();
    final popup = _Popup();
    await _desktop(tester, printer, FakeFaxRepository(), popup: popup);
    popup.mount(tester);
    printer.changes.add(const PrinterEvent('printouts', jobs: [PrinterJob('one', 'pending', offerOnly: false)]));
    await _settle(tester);
    printer.changes.add(const PrinterEvent('refused', id: 'one', jobs: [], reason: 'too_many_pages', max: 12));
    await _settle(tester);
    expect(popup.visible, isTrue);
    expect(find.textContaining('at most 12 pages'), findsOneWidget);
    expect(find.text('Receiving the printout'), findsNothing);
    popup.act({'action': 'close'});
    printer.changes.add(const PrinterEvent('printouts', jobs: [PrinterJob('two', 'pending', offerOnly: false)]));
    await _settle(tester);
    expect(popup.opened, 2);
    printer.changes.add(const PrinterEvent('printouts', jobs: []));
    await _settle(tester);
    expect(popup.visible, isFalse);
    expect(find.text('The print was cancelled.'), findsOneWidget);
  }, variant: linux);

  testWidgets('popup retries an unreadable job boundary and never opens a job from an uncertain sign-in', (
    tester,
  ) async {
    final printer = _Printer();
    final popup = _Popup();
    final container = await _desktop(tester, printer, FakeFaxRepository(), popup: popup);
    printer.changes.add(const PrinterEvent('printouts', jobs: [], replay: true));
    await _settle(tester);
    final boundary = printer.boundaryRead = Completer<void>();
    await _signInAgain(tester, container);
    printer.boundaryRead = null;
    boundary.completeError(const PrinterFailure());
    await tester.pump();
    printer.changes.add(const PrinterEvent('printouts', jobs: [PrinterJob('previous', 'pending', offerOnly: false)]));
    await tester.pump(const Duration(seconds: 2));
    await _settle(tester);
    expect(printer.boundaryReads, 2);
    expect(container.read(faxPrinterProvider).status.state, 'ready');
    expect(popup.opened, 0);
  }, variant: linux);

  testWidgets('popup closed while getting pages never reopens itself when they arrive', (tester) async {
    final printer = _Printer();
    final popup = _Popup();
    final container = await _desktop(tester, printer, FakeFaxRepository(), popup: popup);
    const pending = PrinterEvent('printouts', jobs: [PrinterJob('letter', 'pending', offerOnly: false)]);
    printer.changes.add(pending);
    await _settle(tester);
    expect(popup.visible, isTrue);
    popup.act({'action': 'close'});
    printer.changes.add(pending);
    printer.items.add(Printout('letter', 'letter.tif', 1, DateTime.now(), offerOnly: false));
    printer.changes.add(const PrinterEvent('printouts', jobs: [PrinterJob('letter', 'listed', offerOnly: false)]));
    await _settle(tester);
    expect(popup.opened, 1);
    expect(popup.visible, isFalse);
    expect(container.read(faxPrinterProvider).waiting.single.id, 'letter');
  }, variant: linux);

  testWidgets('popup Escape keeps pages in Fax and only Discard removes them', (tester) async {
    final printer = _Printer();
    final popup = _Popup();
    final container = await _desktop(tester, printer, FakeFaxRepository(), popup: popup);
    popup.mount(tester);
    printer.printPage('invoice');
    await _settle(tester);
    expect(find.text('Receiving the printout'), findsNothing);
    // One line to send from: named, with nothing to choose
    expect(find.text('From'), findsOneWidget);
    expect(find.byType(DropdownButton<String>), findsNothing);
    expect(tester.widget<EditableText>(find.byType(EditableText).last).focusNode.hasFocus, isTrue);
    await tester.sendKeyEvent(LogicalKeyboardKey.escape);
    await _settle(tester);
    expect(popup.visible, isFalse);
    expect(container.read(faxPrinterProvider).waiting.single.id, 'invoice');
    expect(printer.removed, isEmpty);
    await container.read(faxPrinterProvider.notifier).take();
    await _settle(tester);
    await tester.tap(find.text('Discard').last);
    await _settle(tester);
    expect(printer.removed, ['invoice']);
    expect(container.read(faxPrinterProvider).count, 0);
  }, variant: linux);

  testWidgets('popup validates Enter, keeps refusals and releases only after the send is queued', (tester) async {
    final printer = _Printer();
    final popup = _Popup();
    final repo = _DelayedSend();
    await _desktop(tester, printer, repo, popup: popup);
    popup.mount(tester);
    printer.printPage('letter');
    await _settle(tester);
    Future<void> enter(String number) async {
      await tester.enterText(find.byKey(const ValueKey('fax-popup-to')), number);
      await tester.testTextInput.receiveAction(TextInputAction.done);
      await _settle(tester);
    }

    await enter('');
    expect(find.textContaining('Type a fax number'), findsOneWidget);
    await enter('letter');
    expect(find.textContaining('not a fax number'), findsOneWidget);
    await enter('112');
    expect(find.textContaining('emergency numbers'), findsOneWidget);
    expect(repo.sent, isEmpty);
    repo.refusal = const ApiException(ApiFailure.refused, code: 'fax_recipient_invalid');
    await enter('030 23125999');
    expect(find.textContaining('not a fax number'), findsOneWidget);
    expect(popup.visible, isTrue);
    repo.refusal = null;
    await enter('030 23125999');
    expect(find.text('Sending'), findsOneWidget);
    expect(printer.removed, isEmpty);
    expect(repo.sent.last.documents.single.name, 'letter.tif');
    repo.reply.complete();
    await _settle(tester);
    // The printout is gone; the window stays and shows how far the fax is
    expect(printer.removed, ['letter']);
    expect(popup.visible, isTrue);
    expect(find.byKey(const ValueKey('fax-popup-sent')), findsOneWidget);
    expect(find.text('Waiting to be sent'), findsWidgets);
    expect(find.byKey(const ValueKey('fax-popup-to')), findsNothing);
    popup.act({'action': 'close'});
    await _settle(tester);
    expect(popup.visible, isFalse);
  }, variant: linux);

  testWidgets('the fax window follows the fax it sent until it is out, failed or stopped', (tester) async {
    final printer = _Printer();
    final popup = _Popup();
    final repo = FakeFaxRepository();
    final container = await _desktop(tester, printer, repo, popup: popup);
    popup.mount(tester);
    printer.printPage('letter');
    await _settle(tester);
    popup.act({'action': 'send', 'number': '030 23125999'});
    await _settle(tester);
    final sending = container.read(faxSendingProvider.notifier);
    FaxItem fax() => container.read(faxSendingProvider)!;
    // The strip beside it shows the same fax: only the window counts here
    Finder window(Finder f) => find.descendant(of: find.byKey(const ValueKey('fax-popup-sent')), matching: f);

    sending.follow(fax().merge({'status': 'sending', 'stage': 'sending', 'page': 1, 'pages': 2, 'rate_bps': 14400}));
    await _settle(tester);
    expect(window(find.text('Sending page 1 of 2, 14.4 kbit/s')), findsOneWidget);
    // It waits for its next try: the window says when, and Stop is still there
    sending.follow(
      fax().merge({
        'status': 'queued',
        'stage': 'retry_wait',
        'error': 'busy',
        'attempts': 1,
        'max_attempts': 3,
        'next_attempt_at': '2026-12-14T14:05:00.000Z',
      }),
    );
    await _settle(tester);
    expect(window(find.textContaining('Busy, trying again at')), findsOneWidget);
    expect(find.byKey(const ValueKey('fax-popup-stop')), findsOneWidget);
    // Given up: why, and Send again
    final last = fax();
    sending.follow(last.merge({'status': 'failed', 'stage': 'failed', 'attempts': 3, 'next_attempt_at': null}));
    await _settle(tester);
    expect(window(find.text('Not sent. The line was busy.')), findsOneWidget);
    await tester.tap(find.byKey(const ValueKey('fax-popup-again')));
    await _settle(tester);
    expect(repo.calls, contains('retry ${last.id}'));
    expect(window(find.text('Waiting to be sent')), findsOneWidget);
    // Stopped from the window
    await tester.tap(find.byKey(const ValueKey('fax-popup-stop')));
    await _settle(tester);
    expect(repo.calls, contains('cancel ${last.id}'));
    // Out: said for a moment, then the window goes
    sending.follow(last.merge({'status': 'sending', 'stage': 'sending', 'error': ''}));
    sending.follow(last.merge({'status': 'sent', 'stage': 'done', 'error': '', 'page': 0}));
    await _settle(tester);
    expect(find.textContaining('went out'), findsOneWidget);
    expect(popup.visible, isTrue);
    await tester.pump(const Duration(seconds: 5));
    expect(popup.visible, isFalse);
  }, variant: linux);

  testWidgets('the next print takes the window from the fax sent before, which goes on', (tester) async {
    final printer = _Printer();
    final popup = _Popup();
    final repo = FakeFaxRepository();
    final container = await _desktop(tester, printer, repo, popup: popup);
    popup.mount(tester);
    printer.printPage('letter');
    await _settle(tester);
    popup.act({'action': 'send', 'number': '030 23125999'});
    await _settle(tester);
    expect(find.byKey(const ValueKey('fax-popup-sent')), findsOneWidget);
    printer.printPage('second');
    await _settle(tester);
    expect(find.byKey(const ValueKey('fax-popup-sent')), findsNothing);
    expect(find.byKey(const ValueKey('fax-popup-to')), findsOneWidget);
    expect(popup.handedOver, 1);
    expect(container.read(faxSendingProvider), isNotNull);
    expect(repo.calls.where((c) => c.startsWith('cancel')), isEmpty);
  }, variant: linux);

  testWidgets('popup closed while sending keeps the printout until the send ends', (tester) async {
    final printer = _Printer();
    final popup = _Popup();
    final repo = _DelayedSend();
    final container = await _desktop(tester, printer, repo, popup: popup);
    popup.mount(tester);
    printer.printPage('letter');
    await _settle(tester);
    popup.act({'action': 'send', 'number': '030 23125999'});
    await _settle(tester);
    expect(find.text('Sending'), findsOneWidget);
    popup.act({'action': 'close'});
    await _settle(tester);
    expect(popup.visible, isFalse);
    expect(container.read(faxPrinterProvider).waiting, isEmpty);
    await container.read(faxPrinterProvider.notifier).take();
    await _settle(tester);
    expect(popup.opened, 1);
    repo.reply.complete();
    await _settle(tester);
    expect(printer.removed, ['letter']);
    expect(container.read(faxPrinterProvider).count, 0);
  }, variant: linux);

  testWidgets('popup closed while sending gives the printout back when the send fails', (tester) async {
    final printer = _Printer();
    final popup = _Popup();
    final repo = _DelayedSend();
    final container = await _desktop(tester, printer, repo, popup: popup);
    popup.mount(tester);
    printer.printPage('letter');
    await _settle(tester);
    popup.act({'action': 'send', 'number': '030 23125999'});
    await _settle(tester);
    popup.act({'action': 'close'});
    await _settle(tester);
    expect(container.read(faxPrinterProvider).waiting, isEmpty);
    repo.reply.completeError(const ApiException(ApiFailure.network));
    await _settle(tester);
    expect(printer.removed, isEmpty);
    expect(container.read(faxPrinterProvider).waiting.single.id, 'letter');
    await container.read(faxPrinterProvider.notifier).take();
    await _settle(tester);
    expect(popup.opened, 2);
  }, variant: linux);

  testWidgets('popup More options, then closing New fax, keeps the printout in Fax', (tester) async {
    final printer = _Printer();
    final popup = _Popup(more: true);
    final repo = FakeFaxRepository();
    final container = await _desktop(tester, printer, repo, popup: popup);
    printer.printPage('invoice');
    await _settle(tester);
    expect(repo.previews.last.documents.single.name, 'invoice.tif');
    expect(popup.visible, isFalse);
    await tester.tap(find.byKey(const ValueKey('fax-sender-close')));
    await _settle(tester);
    expect(printer.removed, isEmpty);
    expect(container.read(faxPrinterProvider).waiting.single.id, 'invoice');
    await container.read(faxPrinterProvider.notifier).take();
    await _settle(tester);
    expect(popup.opened, 2);
  }, variant: linux);

  testWidgets('popup leaves a second print waiting unless Add pages is chosen', (tester) async {
    final printer = _Printer();
    final popup = _Popup();
    final repo = FakeFaxRepository();
    final container = await _desktop(tester, printer, repo, popup: popup);
    popup.mount(tester);
    printer.printPage('invoice');
    await _settle(tester);
    printer.printPage('terms');
    await _settle(tester);
    expect(find.text('Another printout arrived'), findsOneWidget);
    expect(printer.joined, isEmpty);
    await tester.tap(find.text('Add pages'));
    await _settle(tester);
    expect(printer.joined, [('invoice', 50)]);
    expect(find.text('Page 1 of 2'), findsOneWidget);
    printer.printPage('letter');
    await _settle(tester);
    popup.act({'action': 'send', 'number': '030 23125999'});
    await _settle(tester);
    expect(repo.sent.single.documents.single.bytes.last, 2);
    expect(popup.opened, 1);
    expect(container.read(faxPrinterProvider).waiting.single.id, 'letter');
  }, variant: linux);

  testWidgets('popup says too many pages for Add pages only when they are, not when the second print was cancelled', (
    tester,
  ) async {
    final printer = _Printer();
    final popup = _Popup();
    final limits = Completer<FaxUploadLimits>();
    await _desktop(
      tester,
      printer,
      FakeFaxRepository(),
      popup: popup,
      extra: [faxLimitsProvider.overrideWith((ref) => limits.future)],
    );
    popup.mount(tester);
    printer.printPage('invoice');
    await _settle(tester);
    printer.printPage('terms');
    await _settle(tester);
    await tester.tap(find.text('Add pages'));
    await tester.pump();
    printer.items.removeLast();
    printer.changes.add(const PrinterEvent('printouts'));
    await tester.pump(const Duration(milliseconds: 500));
    limits.complete(const FaxUploadLimits(maxPages: 1));
    await _settle(tester);
    expect(popup.visible, isTrue);
    expect(find.textContaining('at most 1 page'), findsNothing);
    printer.printPage('letter');
    await _settle(tester);
    await tester.tap(find.text('Add pages'));
    await _settle(tester);
    expect(find.textContaining('at most 1 page'), findsOneWidget);
    expect(printer.joined, isEmpty);
  }, variant: linux);

  testWidgets('popup stays on the first print when the program accepts a second one', (tester) async {
    final printer = _Printer();
    final popup = _Popup();
    final container = await _desktop(tester, printer, FakeFaxRepository(), popup: popup);
    popup.mount(tester);
    printer.changes.add(const PrinterEvent('printouts', jobs: [PrinterJob('invoice', 'pending', offerOnly: false)]));
    await _settle(tester);
    printer.items.add(Printout('invoice', 'invoice.tif', 1, DateTime.now(), offerOnly: false));
    printer.changes.add(
      const PrinterEvent(
        'printouts',
        jobs: [PrinterJob('invoice', 'listed'), PrinterJob('terms', 'pending', offerOnly: false)],
      ),
    );
    await _settle(tester);
    expect(popup.opened, 1);
    expect(container.read(faxPrinterProvider).held, 'invoice');
    printer.items.add(Printout('terms', 'terms.tif', 1, DateTime.now(), offerOnly: false));
    printer.changes.add(
      const PrinterEvent('printouts', jobs: [PrinterJob('invoice', 'listed'), PrinterJob('terms', 'listed')]),
    );
    await _settle(tester);
    expect(popup.opened, 1);
    expect(popup.visible, isTrue);
    expect(container.read(faxPrinterProvider).held, 'invoice');
    expect(container.read(faxPrinterProvider).waiting.single.id, 'terms');
    expect(find.text('Another printout arrived'), findsOneWidget);
  }, variant: linux);

  testWidgets('popup suggests only fax contacts and recent recipients and passes the chosen line to More options', (
    tester,
  ) async {
    final printer = _Printer();
    final popup = _Popup();
    final repo = FakeFaxRepository(
      boxes: const [
        FaxBoxInfo(id: '1', name: 'Clara'),
        FaxBoxInfo(id: '2', name: 'Office'),
      ],
      faxes: [
        sampleFax('1', direction: FaxDirection.outgoing, name: 'Fernhill IT'),
        sampleFax('2', name: 'Fernhill incoming', number: '03023125222'),
      ],
    );
    final contacts = FakeContactsRepository(
      snapshot: const PhonebookSnapshot(
        company: [
          ContactRecord(
            id: 'contact',
            name: 'Fernhill Bakery',
            origin: ContactOrigin.company,
            numbers: [
              ContactNumber(number: '030 23125345', kind: 'fax'),
              ContactNumber(number: '030 23125999', kind: 'mobile'),
            ],
          ),
        ],
        personal: [],
      ),
    );
    await _desktop(tester, printer, repo, popup: popup, contacts: contacts);
    popup.mount(tester);
    printer.printPage('invoice');
    await _settle(tester);
    await tester.enterText(find.byKey(const ValueKey('fax-popup-to')), 'Fernhill');
    await _settle(tester);
    expect(find.text('Fernhill IT'), findsOneWidget);
    expect(find.text('Fernhill incoming'), findsNothing);
    expect(find.text('Fernhill Bakery'), findsOneWidget);
    await tester.tap(find.text('Fernhill Bakery'));
    await _settle(tester);
    await tester.tap(find.byType(DropdownButton<String>));
    await _settle(tester);
    await tester.tap(find.text('Office').last);
    await _settle(tester);
    await tester.tap(find.text('More options'));
    await _settle(tester);
    expect(repo.previews.last.boxId, '2');
    expect(repo.previews.last.number, '030 23125345');
    expect(repo.previews.last.recipientName, 'Fernhill Bakery');
    expect(repo.previews.last.documents.single.name, 'invoice.tif');
    expect(popup.visible, isFalse);
    expect(printer.removed, isEmpty);
  }, variant: linux);

  testWidgets('a fax box enables an older printer, but only Windows may ask for its setup', (tester) async {
    final printer = _Printer()..result = 'needs-admin';
    final container = await _desktop(tester, printer, FakeFaxRepository());
    expect(printer.applied.last, (want: true, admin: false, keep: false));
    container.read(stripProvider.notifier).show(StripSection.settings);
    await _settle(tester);
    await openSettingsTopic(tester, 'fax');
    final row = find.byKey(const ValueKey('desktop-fax-printer'));
    await tester.dragUntilVisible(row, find.byType(SettingsScreen), const Offset(0, -200));
    await _settle(tester);
    expect(tester.widget<LineRow>(row).switchValue, isTrue);
    expect(find.byType(GroupLabel), findsNothing);
    expect(find.byKey(const ValueKey('settings-notify-fax')), findsOneWidget);
    final explanation = find.descendant(of: row, matching: find.textContaining('Your account may not add printers'));
    final label = find.descendant(of: row, matching: find.text('Fax printer'));
    expect(tester.getTopLeft(explanation).dx, tester.getTopLeft(label).dx);
    expect(tester.getTopLeft(explanation).dy, greaterThanOrEqualTo(tester.getBottomLeft(label).dy));
    final setup = find.byKey(const ValueKey('desktop-fax-setup'));
    if (defaultTargetPlatform == TargetPlatform.windows) {
      expect(setup, findsOneWidget);
      await Scrollable.ensureVisible(tester.element(setup), alignment: 0.5);
      await _settle(tester);
      printer.result = 'ready';
      await tester.tap(setup);
      await _settle(tester);
      expect(printer.applied.last, (want: true, admin: true, keep: false));
      expect(find.textContaining('NeoPBX Fax is ready'), findsOneWidget);
    } else {
      expect(setup, findsNothing);
      await container.read(faxPrinterProvider.notifier).setup();
      expect(printer.applied.last.admin, isFalse);
    }
    await Scrollable.ensureVisible(tester.element(row), alignment: 0.5);
    await _settle(tester);
    printer.removal = 'stuck';
    await tester.tap(row);
    await _settle(tester);
    expect(printer.applied.last, (want: false, admin: false, keep: false));
    expect(await container.read(preferencesProvider).getString('desktop.fax_printer'), 'false');
    expect(
      find.descendant(of: row, matching: find.textContaining('Ask an administrator to remove it')),
      findsOneWidget,
    );
    expect(setup, defaultTargetPlatform == TargetPlatform.windows ? findsOneWidget : findsNothing);
  }, variant: const TargetPlatformVariant({TargetPlatform.linux, TargetPlatform.macOS, TargetPlatform.windows}));

  testWidgets(
    'a Windows printer from before that waits for the administrator\'s move is said once and offered in Settings',
    (tester) async {
      final printer = _Printer()..move = true;
      final container = await _desktop(tester, printer, FakeFaxRepository());
      const words = 'NeoPBX Fax works as before. An administrator sets it up once more to finish an update.';
      // Said once, at the first start after the update
      expect(find.text(words), findsOneWidget);
      expect(await container.read(preferencesProvider).getString('desktop.fax_printer.move_asked'), '1');
      await tester.pump(const Duration(seconds: 6));
      await _settle(tester);
      // In Settings with its action, which asks for the administrator's step
      container.read(stripProvider.notifier).show(StripSection.settings);
      await _settle(tester);
      await openSettingsTopic(tester, 'fax');
      final row = find.byKey(const ValueKey('desktop-fax-printer'));
      await tester.dragUntilVisible(row, find.byType(SettingsScreen), const Offset(0, -200));
      await _settle(tester);
      expect(find.descendant(of: row, matching: find.text(words)), findsOneWidget);
      final setup = find.byKey(const ValueKey('desktop-fax-setup'));
      expect(setup, findsOneWidget);
      await Scrollable.ensureVisible(tester.element(setup), alignment: 0.5);
      await _settle(tester);
      printer.move = false;
      await tester.tap(setup);
      await _settle(tester);
      expect(printer.applied.last, (want: true, admin: true, keep: false));
      expect(find.textContaining('NeoPBX Fax is ready'), findsOneWidget);
      expect(setup, findsNothing);
    },
    variant: const TargetPlatformVariant({TargetPlatform.windows}),
  );

  testWidgets('the administrator\'s move is not said again at a later start', (tester) async {
    final printer = _Printer()..move = true;
    await _desktop(tester, printer, FakeFaxRepository(), extraPrefs: const {'desktop.fax_printer.move_asked': '1'});
    expect(
      find.text('NeoPBX Fax works as before. An administrator sets it up once more to finish an update.'),
      findsNothing,
    );
  }, variant: const TargetPlatformVariant({TargetPlatform.windows}));

  testWidgets('CUPS setup and removal ask an administrator only on the explicit Settings actions', (tester) async {
    final printer = _Printer()
      ..result = 'needs-admin'
      ..pending = 0;
    final container = await _desktop(tester, printer, FakeFaxRepository());
    expect(printer.applied.last, (want: true, admin: false, keep: false));
    container.read(stripProvider.notifier).show(StripSection.settings);
    await _settle(tester);
    await openSettingsTopic(tester, 'fax');
    final action = find.byKey(const ValueKey('desktop-fax-setup'));
    final row = find.byKey(const ValueKey('desktop-fax-printer'));
    await tester.dragUntilVisible(row, find.byType(SettingsScreen), const Offset(0, -200));
    await _settle(tester);
    Future<void> press(Finder button) async {
      await Scrollable.ensureVisible(tester.element(button), alignment: 0.5);
      await _settle(tester);
      await tester.tap(button);
      await _settle(tester);
    }

    expect(find.descendant(of: action, matching: find.text('Set up the printer')), findsOneWidget);
    printer.result = 'cancelled';
    await press(action);
    expect(printer.applied.last, (want: true, admin: true, keep: false));
    printer.result = 'ready';
    await press(action);
    expect(action, findsNothing);
    printer.removal = 'stuck';
    await press(row);
    expect(printer.applied.last, (want: false, admin: false, keep: false));
    expect(find.descendant(of: action, matching: find.text('Remove the printer')), findsOneWidget);
    printer.removal = 'off';
    await press(action);
    expect(printer.applied.last, (want: false, admin: true, keep: false));
    expect(printer.stopped, isTrue);
    expect(action, findsNothing);
  }, variant: const TargetPlatformVariant({TargetPlatform.linux, TargetPlatform.macOS}));

  testWidgets('printer settings explain a failed registration and let the person try again', (tester) async {
    final printer = _Printer()
      ..result = 'failed'
      ..message = 'registration_not_saved';
    final container = await _desktop(tester, printer, FakeFaxRepository());
    container.read(stripProvider.notifier).show(StripSection.settings);
    await _settle(tester);
    await openSettingsTopic(tester, 'fax');
    final row = find.byKey(const ValueKey('desktop-fax-printer'));
    await tester.dragUntilVisible(row, find.byType(SettingsScreen), const Offset(0, -200));
    await _settle(tester);
    expect(find.descendant(of: row, matching: find.textContaining('Set up the printer again.')), findsOneWidget);
    expect(find.textContaining('registration_not_saved'), findsNothing);
    final retry = find.text('Retry').last;
    await Scrollable.ensureVisible(tester.element(retry), alignment: 0.5);
    await _settle(tester);
    printer.result = 'ready';
    await tester.tap(retry);
    await _settle(tester);
    expect(find.descendant(of: row, matching: find.textContaining('NeoPBX Fax is ready')), findsOneWidget);
  }, variant: linux);

  testWidgets('printer settings say the data folder is unusable instead of the raw code, with no retry', (
    tester,
  ) async {
    final printer = _Printer()
      ..result = 'failed'
      ..message = 'profile_mismatch';
    final container = await _desktop(tester, printer, FakeFaxRepository());
    container.read(stripProvider.notifier).show(StripSection.settings);
    await _settle(tester);
    await openSettingsTopic(tester, 'fax');
    final row = find.byKey(const ValueKey('desktop-fax-printer'));
    await tester.dragUntilVisible(row, find.byType(SettingsScreen), const Offset(0, -200));
    await _settle(tester);
    expect(
      find.descendant(of: row, matching: find.textContaining('cannot use the folder where NeoPBX keeps its data')),
      findsOneWidget,
    );
    expect(find.textContaining('profile_mismatch'), findsNothing);
    expect(find.text('Retry'), findsNothing);
  }, variant: linux);

  // P146b (3): a failed set-up step is said in the person's words, never in the step's own
  for (final (message, words) in [
    ('name_taken', 'Another printer on this computer already has the fax printer'),
    ('step', 'The fax printer is unavailable.'),
    ('The RPC server is unavailable.', 'The fax printer is unavailable.'),
  ]) {
    testWidgets('printer settings say a failed step "$message" in the person\'s words', (tester) async {
      final printer = _Printer()
        ..result = 'failed'
        ..message = message;
      final container = await _desktop(tester, printer, FakeFaxRepository());
      container.read(stripProvider.notifier).show(StripSection.settings);
      await _settle(tester);
      await openSettingsTopic(tester, 'fax');
      final row = find.byKey(const ValueKey('desktop-fax-printer'));
      await tester.dragUntilVisible(row, find.byType(SettingsScreen), const Offset(0, -200));
      await _settle(tester);
      expect(find.descendant(of: row, matching: find.textContaining(words)), findsOneWidget);
      if (message != 'step') expect(find.textContaining(message), findsNothing);
      expect(find.textContaining('RPC'), findsNothing);
    }, variant: linux);
  }

  // P146b (2): a printer others may print to needs an administrator's step: said once when it comes up,
  // in Settings with the step while it lasts, said again only after it was ready in between
  testWidgets('a printer others may print to says once that it needs setting up again, with the step', (tester) async {
    final printer = _Printer()..result = 'set-up-again';
    final container = await _desktop(tester, printer, FakeFaxRepository());
    await _settle(tester);
    const words = 'The fax printer needs setting up again by an administrator.';
    expect(find.text(words), findsOneWidget);
    void clear() => ScaffoldMessenger.of(tester.element(find.byType(Scaffold).first)).clearSnackBars();
    clear();
    await _settle(tester);
    container.read(faxPrinterProvider.notifier).refresh();
    await _settle(tester);
    expect(find.text(words), findsNothing, reason: 'said once while it lasts');
    container.read(stripProvider.notifier).show(StripSection.settings);
    await _settle(tester);
    await openSettingsTopic(tester, 'fax');
    final row = find.byKey(const ValueKey('desktop-fax-printer'));
    await tester.dragUntilVisible(row, find.byType(SettingsScreen), const Offset(0, -200));
    await _settle(tester);
    expect(find.descendant(of: row, matching: find.text(words)), findsOneWidget);
    expect(find.text('Set up the printer'), findsOneWidget);
    // Ready in between, then again: said again
    clear();
    printer.result = 'ready';
    container.read(faxPrinterProvider.notifier).refresh();
    await _settle(tester);
    printer.result = 'set-up-again';
    container.read(faxPrinterProvider.notifier).refresh();
    await _settle(tester);
    expect(find.text(words), findsNWidgets(2), reason: 'the row and the notice');
  }, variant: const TargetPlatformVariant(<TargetPlatform>{TargetPlatform.windows}));

  testWidgets('a program that ended with printouts held says once how many were lost', (tester) async {
    final printer = _Printer(lost: 2);
    await _desktop(tester, printer, FakeFaxRepository());
    await _settle(tester);
    expect(find.text('2 printouts were lost when NeoPBX closed. Print them again.'), findsOneWidget);
    await tester.pump(const Duration(seconds: 10));
    await _settle(tester);
    expect(find.textContaining('were lost when NeoPBX closed'), findsNothing);
  }, variant: linux);

  test('the first line counts lost printouts only as a positive number', () {
    expect(printerLost(2), 2);
    expect(printerLost(0), 0);
    expect(printerLost(-1), 0);
    expect(printerLost('2'), 0);
    expect(printerLost(null), 0);
  });

  testWidgets('wait for policy and keep a fixed printer off without overwriting the personal choice', (tester) async {
    final file = Completer<PolicyFile>();
    final printer = _Printer();
    final container = await _desktop(tester, printer, FakeFaxRepository(), policy: () => file.future);
    expect(printer.applied, isEmpty);
    file.complete(const PolicyFile.text('{"fax_printer":false}'));
    await _settle(tester);
    container.read(stripProvider.notifier).show(StripSection.settings);
    await _settle(tester);
    await openSettingsTopic(tester, 'fax');
    final toggle = find.byKey(const ValueKey('desktop-fax-printer'));
    await tester.dragUntilVisible(toggle, find.byType(SettingsScreen), const Offset(0, -200));
    final row = tester.widget<LineRow>(toggle);
    expect(row.onPressed, isNull);
    expect(row.switchValue, isFalse);
    expect(find.text('Your administrator turned the fax printer off.'), findsOneWidget);
    await container.read(desktopSettingsProvider.notifier).setFaxPrinter(true);
    expect(await container.read(preferencesProvider).getString('desktop.fax_printer'), isNull);
    expect(printer.applied, isNotEmpty);
    expect(printer.applied.every((request) => !request.want), isTrue);
    expect(DesktopPolicy.parse('{"fax_printer":true}').faxPrinter, isTrue);
    expect(DesktopPolicy.parse('{"fax_printer":1}').problems, ['not_true_or_false:fax_printer']);
  }, variant: linux);

  testWidgets('without a sendable fax box there is no printer', (tester) async {
    final printer = _Printer();
    final container = await _desktop(tester, printer, FakeFaxRepository(boxes: []));
    container.read(stripProvider.notifier).show(StripSection.settings);
    await _settle(tester);
    await openSettingsTopic(tester, 'fax');
    expect(find.byKey(const ValueKey('desktop-fax-printer')), findsNothing);
    expect(find.byKey(const ValueKey('settings-notify-fax')), findsOneWidget);
    expect(printer.applied.single.want, isFalse);
    expect(printer.stopped, isFalse);
  }, variant: linux);

  testWidgets('a printout never replaces a draft the person is editing', (tester) async {
    final printer = _Printer();
    final repo = FakeFaxRepository();
    await _desktop(tester, printer, repo);
    await tester.tap(find.byKey(const ValueKey('strip-fax')));
    await _settle(tester);
    await tester.tap(find.byKey(const ValueKey('fax-new')));
    await _settle(tester);
    await tester.enterText(find.byKey(const ValueKey('fax-to')), '030 23125950');
    printer.printPage('unexpected');
    await _settle(tester);
    expect(find.text('030 23125950'), findsOneWidget);
    expect(find.text('unexpected.tif'), findsNothing);
    await tester.tap(find.byKey(const ValueKey('fax-sender-close')));
    await _settle(tester);
    expect(find.byKey(const ValueKey('fax-printouts-open')), findsOneWidget);
    expect(printer.removed, isEmpty);
  }, variant: linux);

  testWidgets('a call and Settings keep the printed draft, and closing it keeps the printout in Fax', (tester) async {
    final calls = StreamController<CallViewState?>.broadcast();
    addTearDown(calls.close);
    final printer = _Printer();
    final container = await _desktop(tester, printer, FakeFaxRepository(), calls: calls.stream);
    printer.printPage('invoice');
    await _settle(tester);
    await tester.enterText(find.byKey(const ValueKey('fax-to')), '030 23125950');
    calls.add(CallSamples.incoming);
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 600));
    expect(find.text('Answer'), findsWidgets);
    expect(printer.removed, isEmpty);
    calls.add(null);
    await _settle(tester);
    final strip = container.read(stripProvider.notifier);
    strip.show(StripSection.settings);
    await _settle(tester);
    expect(find.byType(SettingsScreen), findsOneWidget);
    strip.show(StripSection.fax);
    await _settle(tester);
    expect(find.text('030 23125950'), findsOneWidget);
    expect(find.text('invoice.tif'), findsOneWidget);
    expect(printer.removed, isEmpty);
    await tester.tap(find.byKey(const ValueKey('fax-sender-close')));
    await _settle(tester);
    expect(printer.removed, isEmpty);
    expect(container.read(faxPrinterProvider).waiting.single.id, 'invoice');
  }, variant: linux);

  testWidgets('a printout preserves a draft on a different tab', (tester) async {
    final printer = _Printer();
    final repo = FakeFaxRepository();
    final container = await _desktop(tester, printer, repo);
    final strip = container.read(stripProvider.notifier);
    strip.show(StripSection.fax);
    await _settle(tester);
    await tester.tap(find.byKey(const ValueKey('fax-new')));
    await _settle(tester);
    await tester.enterText(find.byKey(const ValueKey('fax-to')), '030 23125950');
    strip.show(StripSection.recent);
    await _settle(tester);
    expect(find.text('030 23125950', skipOffstage: false), findsOneWidget);
    printer.printPage('invoice');
    await _settle(tester);
    expect(container.read(stripProvider).section, StripSection.recent);
    expect(repo.previews, isEmpty);
    strip.show(StripSection.fax);
    await _settle(tester);
    expect(find.text('030 23125950'), findsOneWidget);
    await tester.tap(find.byKey(const ValueKey('fax-sender-close')));
    await _settle(tester);
    expect(find.byKey(const ValueKey('fax-printouts-open')), findsOneWidget);
  }, variant: linux);

  test('a list spanning a system or sign-in change is offer-only', () async {
    final printer = _Printer();
    addTearDown(printer.changes.close);
    String? system = 'first';
    final opened = <String>[];
    final container = ProviderContainer(
      overrides: [
        startPrinterProvider.overrideWithValue(({required wanted}) async => printer),
        printerAccessProvider.overrideWith((ref) async => (want: true, keep: false, active: system)),
        canPresentPrintoutProvider.overrideWithValue(() => true),
        faxPopupFactoryProvider.overrideWithValue(() => _Popup(more: true)),
        faxRepositoryProvider.overrideWithValue(FakeFaxRepository()),
        openPrintoutProvider.overrideWithValue((account, id, document, done) => opened.add('$account:$id')),
      ],
    );
    addTearDown(container.dispose);
    final controller = container.read(faxPrinterProvider.notifier);
    await container.read(printerAccessProvider.future);
    await controller.checkStatus();
    for (final changes in [
      ['second'],
      [null, 'second'],
    ]) {
      final pending = printer.listing = Completer<void>();
      printer.printPage('for-$system');
      await Future<void>.delayed(Duration.zero);
      expect(printer.listing, isNull);
      for (final next in changes) {
        system = next;
        controller.refresh();
        await container.read(printerAccessProvider.future);
      }
      pending.complete();
      await controller.checkStatus();
      expect(opened, isEmpty);
    }
    expect(container.read(faxPrinterProvider).waitingCount, 2);
    await controller.take();
    await Future<void>.delayed(Duration.zero);
    expect(opened, ['second:for-first']);
  });

  test('a conversion started on another system and an undated printout are only offered', () async {
    final printer = _Printer();
    addTearDown(printer.changes.close);
    var system = 'first';
    final opened = <String>[];
    final container = ProviderContainer(
      overrides: [
        startPrinterProvider.overrideWithValue(({required wanted}) async => printer),
        printerAccessProvider.overrideWith((ref) async => (want: true, keep: false, active: system)),
        canPresentPrintoutProvider.overrideWithValue(() => true),
        faxPopupFactoryProvider.overrideWithValue(() => _Popup(more: true)),
        faxRepositoryProvider.overrideWithValue(FakeFaxRepository()),
        openPrintoutProvider.overrideWithValue((account, id, document, done) => opened.add('$account:$id')),
      ],
    );
    addTearDown(container.dispose);
    final controller = container.read(faxPrinterProvider.notifier);
    await container.read(printerAccessProvider.future);
    await controller.checkStatus();
    final received = DateTime.now();
    system = 'second';
    controller.refresh();
    await container.read(printerAccessProvider.future);
    await controller.checkStatus();
    printer.printPage('for-first', received: received);
    await Future<void>.delayed(Duration.zero);
    expect(opened, isEmpty);
    printer.items.add(Printout.fromJson({'id': '0000000000000001', 'pages': 1, 'name': 'undated'}));
    printer.changes.add(const PrinterEvent('printouts'));
    await Future<void>.delayed(Duration.zero);
    expect(opened, isEmpty);
    expect(container.read(faxPrinterProvider).waitingCount, 2);
    printer.printPage('for-second');
    await Future<void>.delayed(Duration.zero);
    expect(opened, ['second:for-second']);
  });

  test('a conversion accepted before a change of system is only offered, also when the clock moved back', () async {
    final printer = _Printer();
    addTearDown(printer.changes.close);
    var system = 'first';
    final opened = <String>[];
    final popup = _Popup();
    final container = ProviderContainer(
      overrides: [
        startPrinterProvider.overrideWithValue(({required wanted}) async => printer),
        printerAccessProvider.overrideWith((ref) async => (want: true, keep: false, active: system)),
        canPresentPrintoutProvider.overrideWithValue(() => true),
        faxPopupFactoryProvider.overrideWithValue(() => popup),
        faxRepositoryProvider.overrideWithValue(FakeFaxRepository()),
        openPrintoutProvider.overrideWithValue((account, id, document, done) => opened.add('$account:$id')),
      ],
    );
    addTearDown(container.dispose);
    final controller = container.read(faxPrinterProvider.notifier);
    await container.read(printerAccessProvider.future);
    await controller.checkStatus();
    // The program accepted the print and converts it while the person changes system
    const converting = PrinterJob('for-first', 'receiving', offerOnly: false);
    printer.boundary.add(converting);
    printer.changes.add(const PrinterEvent('printouts', jobs: [converting]));
    await Future<void>.delayed(Duration.zero);
    system = 'second';
    controller.refresh();
    await container.read(printerAccessProvider.future);
    await controller.checkStatus();
    // The clock was five minutes ahead before the change: the printout looks newer than the change
    // The conversion finishes after the change
    printer.boundary.clear();
    printer.changes.add(const PrinterEvent('printouts', jobs: [PrinterJob('for-first', 'pending', offerOnly: false)]));
    await Future<void>.delayed(const Duration(milliseconds: 500));
    printer.items.add(
      Printout('for-first', 'for-first.tif', 1, DateTime.now().add(const Duration(minutes: 5)), offerOnly: false),
    );
    printer.changes.add(const PrinterEvent('printouts', jobs: [PrinterJob('for-first', 'listed', offerOnly: false)]));
    await Future<void>.delayed(const Duration(milliseconds: 500));
    await controller.checkStatus();
    expect(opened, isEmpty);
    expect(popup.opened, 0);
    expect(container.read(faxPrinterProvider).waitingCount, 1);
    printer.changes.add(
      const PrinterEvent(
        'printouts',
        jobs: [
          PrinterJob('for-first', 'listed', offerOnly: false),
          PrinterJob('for-second', 'pending', offerOnly: false),
        ],
      ),
    );
    // A print made after the change opens the popup
    await Future<void>.delayed(const Duration(milliseconds: 500));
    expect(popup.opened, 1);
  });

  for (final reply in ['off', 'kept']) {
    testWidgets('a conversion spanning sign-out and sign-in is only offered after $reply', (tester) async {
      final printer = _Printer()..onSignOut = reply;
      final repo = FakeFaxRepository();
      final container = await _desktop(tester, printer, repo);
      final received = DateTime.now();
      final rendered = Completer<void>();
      final conversion = rendered.future.then((_) => printer.printPage('old-login', received: received));
      final systems = container.read(phoneSystemsProvider.notifier);
      await systems.markSignedOut('fernhill');
      await _settle(tester);
      expect(container.read(faxPrinterProvider).status.state, reply);
      printer.resuming = (count: 0, since: null);
      await systems.addAppSession(fernhill(), testAppSession(sessionId: 'session-next'));
      await _settle(tester);
      expect(container.read(faxPrinterProvider).status.state, 'ready');
      rendered.complete();
      await conversion;
      await _settle(tester);
      expect(repo.previews, isEmpty);
      expect(container.read(faxPrinterProvider).waiting.single.id, 'old-login');
      printer.printPage('new-login');
      await _settle(tester);
      expect(repo.previews.single.documents.single.name, 'new-login.tif');
    }, variant: linux);
  }

  testWidgets('losing and regaining the last fax box cannot leave a sent copy waiting', (tester) async {
    final printer = _Printer();
    final repo = _Boxes();
    final container = await _desktop(tester, printer, repo);
    printer.printPage('invoice');
    await _settle(tester);
    for (final allowed in [false, true]) {
      repo.allowed = allowed;
      container.read(faxPrinterProvider.notifier).refresh();
      await _settle(tester);
      final view = container.read(faxPrinterProvider);
      expect(view.canOpen, allowed);
      expect(view.held, 'invoice');
      expect(view.waiting, isEmpty);
      expect(find.text('invoice.tif'), findsOneWidget);
    }
    await tester.pump(const Duration(seconds: 6));
    await _settle(tester);
    await tester.enterText(find.byKey(const ValueKey('fax-to')), '030 23125950');
    await _settle(tester);
    ScaffoldMessenger.of(tester.element(find.byKey(const ValueKey('fax-send')))).clearSnackBars();
    await _settle(tester);
    await tester.tap(find.byKey(const ValueKey('fax-send')));
    await _settle(tester);
    expect(repo.sent, hasLength(1));
    expect(printer.removed, ['invoice']);
    expect(container.read(faxPrinterProvider).count, 0);
  }, variant: linux);

  testWidgets('the printer at sign-in keeps its printouts when the app quits, so nothing is asked', (tester) async {
    final printer = _Printer()..background = true;
    await _desktop(tester, printer, FakeFaxRepository());
    printer.printPage('invoice');
    await _settle(tester);
    final quit = tester.binding.handleRequestAppExit();
    await _settle(tester);
    expect(find.text('Quit and discard'), findsNothing);
    expect(await quit, AppExitResponse.exit);
    expect(printer.removed, isEmpty);
    expect(printer.stopped, isTrue);
  }, variant: linux);

  // #3228: a call that comes while an update is handed over leaves the app its printer
  testWidgets('an install that is cancelled keeps the printer at sign-in, one that starts lets it go', (tester) async {
    final printer = _Printer()..background = true;
    final container = await _desktop(tester, printer, FakeFaxRepository());
    final controller = container.read(faxPrinterProvider.notifier);
    expect(await controller.confirmQuit((_) async => false, stop: false), isTrue, reason: 'nothing to ask');
    await controller.cancelQuit();
    expect(printer.stopped, isFalse);
    printer.printPage('invoice');
    await _settle(tester);
    expect(container.read(faxPrinterProvider).count, 1);

    expect(await controller.confirmQuit((_) async => false, stop: false), isTrue);
    await controller.finishQuit();
    expect(printer.stopped, isTrue);
  }, variant: linux);

  // #3228, P155 (2): the last step fails, or a call begins, after the program was stopped for the update
  for (final background in [true, false]) {
    testWidgets('an install that fails at the last step brings the printer back (at sign-in: $background)', (
      tester,
    ) async {
      final printer = _Printer()
        ..background = background
        ..pending = 0;
      var starts = 0;
      final container = await _desktop(
        tester,
        printer,
        FakeFaxRepository(),
        start: ({required wanted}) async {
          starts++;
          return printer;
        },
      );
      await _settle(tester);
      expect(starts, 1);
      final controller = container.read(faxPrinterProvider.notifier);
      for (var round = 2; round <= 4; round++) {
        // The last one as Quit does it, for a call dialled while the app was closing
        final stop = round == 4;
        printer.applied.clear();
        expect(await controller.confirmQuit((_) async => false, stop: stop), isTrue);
        if (!stop) await controller.finishQuit();
        expect(printer.stopped, isTrue);
        container.invalidate(printerAccessProvider);
        await _settle(tester);
        expect(starts, round - 1, reason: 'it stays stopped while the app ends');
        await controller.cancelQuit();
        await _settle(tester);
        expect(starts, round);
        expect(printer.applied.last.want, isTrue);
        expect(printer.stopped, isFalse);
        expect(container.read(faxPrinterProvider).status.state, 'ready');
      }
      printer.printPage('invoice');
      await _settle(tester);
      expect(container.read(faxPrinterProvider).count, 1, reason: 'it takes printouts again');
    }, variant: linux);
  }

  testWidgets('an install that fails at the last step goes on fetching what a kept printer still holds', (
    tester,
  ) async {
    final printer = _Printer()
      ..background = true
      ..pending = 1;
    var starts = 0;
    final container = await _desktop(
      tester,
      printer,
      FakeFaxRepository(),
      start: ({required wanted}) async {
        starts++;
        return printer;
      },
    );
    await _settle(tester);
    // Signed out while a printout is still being made: it is fetched before the program goes
    await container.read(phoneSystemsProvider.notifier).markSignedOut('fernhill');
    await _settle(tester);
    expect(container.read(faxPrinterProvider).status.state, 'kept');
    expect(printer.stopped, isFalse, reason: 'something is still in it');
    final controller = container.read(faxPrinterProvider.notifier);
    expect(await controller.confirmQuit((_) async => false, stop: false), isTrue);
    await controller.finishQuit();
    expect(printer.stopped, isTrue);
    await controller.cancelQuit();
    await _settle(tester);
    expect(starts, 2);
    expect(printer.stopped, isFalse);
    expect(printer.applied.last, (want: false, admin: false, keep: true));
    printer.pending = 0;
    printer.changes.add(const PrinterEvent('printouts'));
    await _settle(tester);
    expect(printer.stopped, isTrue, reason: 'fetched to the end, then let go');
    expect(container.read(faxPrinterProvider).status.state, 'kept');
  }, variant: linux);

  testWidgets('signing out of every system takes the start at sign-in away with the printer', (tester) async {
    final printer = _Printer()
      ..background = true
      ..pending = 0
      ..onSignOut = 'off';
    final background = _Background();
    final container = await _desktop(tester, printer, FakeFaxRepository(), background: background);
    await _settle(tester);
    expect(background.calls, isEmpty);
    await container.read(phoneSystemsProvider.notifier).markSignedOut('fernhill');
    await _settle(tester);
    expect(background.calls, ['off']);
  }, variant: linux);

  testWidgets('Settings offer printing while the app is closed, and an elevated app says why it cannot', (
    tester,
  ) async {
    final printer = _Printer()..backgroundElevated = true;
    final container = await _desktop(tester, printer, FakeFaxRepository());
    container.read(stripProvider.notifier).show(StripSection.settings);
    await _settle(tester);
    await openSettingsTopic(tester, 'fax');
    final row = find.byKey(const ValueKey('desktop-fax-printer'));
    await tester.dragUntilVisible(row, find.byType(SettingsScreen), const Offset(0, -200));
    await _settle(tester);
    expect(
      find.descendant(of: row, matching: find.textContaining('restart NeoPBX without administrator rights')),
      findsOneWidget,
    );
    final background = find.byKey(const ValueKey('desktop-fax-background'));
    expect(
      find.descendant(of: background, matching: find.text('Open NeoPBX when something is printed')),
      findsOneWidget,
    );
    expect(container.read(desktopSettingsProvider).value?.faxBackground, isTrue);
    await tester.tap(background);
    await _settle(tester);
    expect(container.read(desktopSettingsProvider).value?.faxBackground, isFalse);
  }, variant: linux);

  testWidgets('Windows: "Keep the fax preview ready" reaches the printer at its start and when it changes', (
    tester,
  ) async {
    final printer = _Printer();
    final container = await _desktop(tester, printer, FakeFaxRepository());
    await _settle(tester);
    // Each printer the app follows hears the setting: on by default
    expect(printer.previewReady, [true]);
    container.read(stripProvider.notifier).show(StripSection.settings);
    await _settle(tester);
    await openSettingsTopic(tester, 'fax');
    final ready = find.byKey(const ValueKey('desktop-fax-preview-ready'));
    await tester.dragUntilVisible(ready, find.byType(SettingsScreen), const Offset(0, -200));
    await _settle(tester);
    expect(find.descendant(of: ready, matching: find.text('Keep the fax preview ready')), findsOneWidget);
    await tester.tap(ready);
    await _settle(tester);
    expect(container.read(desktopSettingsProvider).value?.faxPreviewReady, isFalse);
    expect(printer.previewReady, [true, false]);
    expect(
      find.descendant(of: ready, matching: find.text('Printouts take about a second longer to show.')),
      findsOneWidget,
    );
    await tester.tap(ready);
    await _settle(tester);
    expect(printer.previewReady, [true, false, true]);
  }, variant: TargetPlatformVariant.only(TargetPlatform.windows));

  testWidgets('elsewhere no renderer waits, so the preview setting is not offered', (tester) async {
    final printer = _Printer();
    final container = await _desktop(tester, printer, FakeFaxRepository());
    container.read(stripProvider.notifier).show(StripSection.settings);
    await _settle(tester);
    await openSettingsTopic(tester, 'fax');
    await tester.dragUntilVisible(
      find.byKey(const ValueKey('desktop-fax-printer')),
      find.byType(SettingsScreen),
      const Offset(0, -200),
    );
    await _settle(tester);
    expect(find.byKey(const ValueKey('desktop-fax-preview-ready')), findsNothing);
  }, variant: linux);

  testWidgets('with the printer at sign-in Settings no longer say printouts wait while the app is closed', (
    tester,
  ) async {
    final printer = _Printer()..background = true;
    final container = await _desktop(tester, printer, FakeFaxRepository());
    container.read(stripProvider.notifier).show(StripSection.settings);
    await _settle(tester);
    await openSettingsTopic(tester, 'fax');
    final row = find.byKey(const ValueKey('desktop-fax-printer'));
    await tester.dragUntilVisible(row, find.byType(SettingsScreen), const Offset(0, -200));
    await _settle(tester);
    expect(find.descendant(of: row, matching: find.text('NeoPBX Fax is ready.')), findsOneWidget);
    expect(find.textContaining('wait in the print queue'), findsNothing);
  }, variant: linux);

  testWidgets('on Linux and macOS the switch only stops NeoPBX opening for a print, and says so; the program stays', (
    tester,
  ) async {
    final printer = _Printer()..background = true;
    final container = await _desktop(tester, printer, FakeFaxRepository());
    container.read(stripProvider.notifier).show(StripSection.settings);
    await _settle(tester);
    await openSettingsTopic(tester, 'fax');
    final background = find.byKey(const ValueKey('desktop-fax-background'));
    await tester.dragUntilVisible(background, find.byType(SettingsScreen), const Offset(0, -200));
    await _settle(tester);
    const off = 'Printouts wait in the print queue until you open NeoPBX.';
    expect(find.text(off), findsNothing);
    await tester.tap(background);
    await _settle(tester);
    expect(printer.modes, [false]);
    expect(printer.agentQuits, 0);
    expect(find.descendant(of: background, matching: find.text(off)), findsOneWidget);
    await tester.tap(background);
    await _settle(tester);
    expect(printer.modes, [false, true]);
  }, variant: linux);

  testWidgets(
    'signing out with prints kept in the queue leaves the program at sign-in on its port on Linux and macOS',
    (tester) async {
      for (final keepsPort in [true, false]) {
        final printer = _Printer()
          ..background = true
          ..pending = 0
          ..onSignOut = 'kept';
        final background = _Background();
        final container = await _desktop(
          tester,
          printer,
          FakeFaxRepository(),
          background: background,
          extra: [faxKeepsPortProvider.overrideWithValue(keepsPort)],
        );
        await _settle(tester);
        await container.read(phoneSystemsProvider.notifier).markSignedOut('fernhill');
        await _settle(tester);
        expect(background.calls, keepsPort ? isEmpty : ['off'], reason: 'keepsPort $keepsPort');
        await tester.pumpWidget(const SizedBox.shrink());
        await _settle(tester);
      }
    },
    variant: linux,
  );

  testWidgets('a program at sign-in that stopped proving itself is found again without a failure', (tester) async {
    final first = _Printer()..background = true;
    final second = _Printer()..background = true;
    var starts = 0;
    final container = await _desktop(
      tester,
      first,
      FakeFaxRepository(),
      start: ({required wanted}) async => ++starts == 1 ? first : second,
    );
    await _settle(tester);
    expect(starts, 1);
    first.changes.add(const PrinterEvent('ended'));
    await first.changes.close();
    for (var i = 0; i < 20 && starts < 2; i++) {
      await tester.pump(const Duration(milliseconds: 200));
    }
    await tester.pump(const Duration(seconds: 1));
    expect(starts, 2);
    expect(second.applied.last.want, isTrue);
    expect(container.read(faxPrinterProvider).status.state, 'ready');
    expect(find.textContaining('The fax printer is unavailable'), findsNothing);
  }, variant: linux);

  testWidgets('another program on the port is said, with Set up the printer', (tester) async {
    final printer = _Printer()
      ..background = true
      ..pending = 0
      ..result = 'port-taken';
    final container = await _desktop(tester, printer, FakeFaxRepository());
    container.read(stripProvider.notifier).show(StripSection.settings);
    await _settle(tester);
    await openSettingsTopic(tester, 'fax');
    final row = find.byKey(const ValueKey('desktop-fax-printer'));
    await tester.dragUntilVisible(row, find.byType(SettingsScreen), const Offset(0, -200));
    await _settle(tester);
    expect(
      find.descendant(of: row, matching: find.textContaining("Another program uses the fax printer's port.")),
      findsOneWidget,
    );
    await tester.tap(find.byKey(const ValueKey('desktop-fax-setup')));
    await _settle(tester);
    expect(printer.applied.last, (want: true, admin: true, keep: false));
  }, variant: linux);

  for (final printed in [true, false]) {
    testWidgets(
      'the wake link has the printer look for what waits and keeps the main window away while the fax window shows '
      'the print (printed: $printed)',
      (tester) async {
        final printer = _Printer(registered: true, waiting: (count: 3, since: DateTime.now()))..background = true;
        // The printer comes up after the app started in the tray, with three printouts that waited
        final started = Completer<void>();
        final popup = _Popup();
        final links = StreamController<String>.broadcast();
        addTearDown(links.close);
        final container = await _desktop(
          tester,
          printer,
          FakeFaxRepository(),
          popup: popup,
          start: ({required wanted}) async {
            await started.future;
            return printer;
          },
          extra: [desktopLinksProvider.overrideWithValue(_WakeLinks(links.stream))],
        );
        // Started by the print: the main window is in the tray before the printer is ready
        final window = container.read(desktopWindowProvider);
        await window.hide();
        popup.mount(tester);
        links.add('neopbx-fax://printouts');
        await _settle(tester);
        // The fax window is up before the printer link: receiving the printout (#2391)
        expect(popup.opened, 1);
        expect(popup.visible, isTrue);
        expect(find.text('Printout'), findsOneWidget);
        started.complete();
        await _settle(tester);
        expect(printer.applied, isNotEmpty);
        expect(container.read(faxPrinterProvider).waitingCount, greaterThan(0));
        if (printed) {
          // The print that opened the app: the program hands it over to be opened, apart from those that waited
          printer.items.add(Printout('wake', 'wake.tif', 1, DateTime.now(), offerOnly: false));
          printer.changes.add(const PrinterEvent('printouts'));
        }
        await _settle(tester);
        expect(await window.visible(), isFalse, reason: 'the main window came up with the fax window');
        await tester.pump(const Duration(seconds: 21));
        await _settle(tester);
        // Without a print the fax window could show, the main window comes up: nothing waits without a word
        expect(await window.visible(), !printed);
        // With the print, its session takes the waiting window over; without one it goes with the main window
        expect(popup.opened, printed ? 2 : 1);
        expect(popup.handedOver, printed ? 1 : 0);
        expect(popup.visible, printed);
      },
      variant: linux,
    );
  }

  testWidgets("the phone system's yes coming while a print that started the app waits in the queue still opens it", (
    tester,
  ) async {
    final printer = _Printer();
    final popup = _Popup();
    final answer = Completer<PrinterAccess>();
    final links = StreamController<String>.broadcast();
    addTearDown(links.close);
    final container = await _desktop(
      tester,
      printer,
      FakeFaxRepository(),
      popup: popup,
      extraPrefs: {lastFaxAccessKey: 'fernhill'},
      extra: [
        desktopLinksProvider.overrideWithValue(_WakeLinks(links.stream)),
        printerAccessProvider.overrideWith((ref) => answer.future),
      ],
    );
    await container.read(desktopWindowProvider).hide();
    popup.mount(tester);
    links.add('neopbx-fax://printouts');
    await _settle(tester);
    expect(printer.applied, [(want: true, admin: false, keep: false)]);
    // Something holds the printer's queue: a list read that does not come back yet
    final held = printer.listing = Completer<void>();
    printer.items.add(Printout('other', 'other.tif', 1, DateTime.now(), offerOnly: true));
    printer.changes.add(const PrinterEvent('printouts', jobs: [PrinterJob('other', 'listed', offerOnly: true)]));
    await tester.pump();
    // The print that started the app comes, and waits behind it
    printer.changes.add(
      const PrinterEvent(
        'printouts',
        jobs: [PrinterJob('other', 'listed', offerOnly: true), PrinterJob('letter', 'pending', offerOnly: false)],
      ),
    );
    await tester.pump();
    // Meanwhile the phone system confirms the last known yes: the same system, nothing changed (#2401)
    answer.complete((want: true, keep: false, active: 'fernhill'));
    await tester.pump();
    held.complete();
    await _settle(tester);
    expect(popup.handedOver, 1, reason: 'the printout was only offered, not opened');
    expect(popup.visible, isTrue);
  }, variant: linux);

  testWidgets(
    'a print that starts the app works from the last known yes, and a no after the window is up sends nothing',
    (tester) async {
      final printer = _Printer();
      final popup = _Popup();
      final repo = _DelayedSend();
      final answer = Completer<PrinterAccess>();
      final links = StreamController<String>.broadcast();
      addTearDown(links.close);
      final container = await _desktop(
        tester,
        printer,
        repo,
        popup: popup,
        extraPrefs: {lastFaxAccessKey: 'fernhill'},
        extra: [
          desktopLinksProvider.overrideWithValue(_WakeLinks(links.stream)),
          printerAccessProvider.overrideWith((ref) => answer.future),
        ],
      );
      await container.read(desktopWindowProvider).hide();
      popup.mount(tester);
      links.add('neopbx-fax://printouts');
      await _settle(tester);
      // The window and the printer are up before the phone system answers
      expect(popup.visible, isTrue);
      expect(find.text('Printout'), findsOneWidget);
      expect(find.text('Waiting for the phone system.'), findsNothing);
      expect(printer.applied, [(want: true, admin: false, keep: false)]);
      printer.printPage('letter');
      await _settle(tester);
      expect(popup.handedOver, 1);
      expect(find.text('letter'), findsOneWidget);
      await tester.enterText(find.byKey(const ValueKey('fax-popup-to')), '030 23125999');
      await _settle(tester);
      // Send stays off on the old yes, and a send that comes anyway goes nowhere
      expect(tester.widget<NeoButton>(find.byKey(const ValueKey('fax-popup-send'))).onPressed, isNull);
      popup.act({'action': 'send', 'number': '030 23125999'});
      await _settle(tester);
      expect(repo.sent, isEmpty);
      // The phone system says no: the permission was taken away
      answer.complete((want: false, keep: false, active: null));
      await _settle(tester);
      expect(popup.visible, isTrue);
      expect(find.text('This account may not send faxes. Nothing was sent.'), findsOneWidget);
      // A refused printout has no Send at all
      expect(find.byKey(const ValueKey('fax-popup-send')), findsNothing);
      popup.act({'action': 'send', 'number': '030 23125999'});
      await _settle(tester);
      expect(repo.sent, isEmpty);
      expect(await container.read(preferencesProvider).getString(lastFaxAccessKey), isNull);
    },
    variant: linux,
  );

  testWidgets('the yes from the phone system turns Send on in the window that came up on the last known yes', (
    tester,
  ) async {
    final printer = _Printer();
    final popup = _Popup();
    final repo = _DelayedSend();
    final answer = Completer<PrinterAccess>();
    final links = StreamController<String>.broadcast();
    addTearDown(links.close);
    final container = await _desktop(
      tester,
      printer,
      repo,
      popup: popup,
      extraPrefs: {lastFaxAccessKey: 'fernhill'},
      extra: [
        desktopLinksProvider.overrideWithValue(_WakeLinks(links.stream)),
        printerAccessProvider.overrideWith((ref) => answer.future),
      ],
    );
    await container.read(desktopWindowProvider).hide();
    popup.mount(tester);
    links.add('neopbx-fax://printouts');
    await _settle(tester);
    printer.printPage('letter');
    await _settle(tester);
    await tester.enterText(find.byKey(const ValueKey('fax-popup-to')), '030 23125999');
    await _settle(tester);
    expect(tester.widget<NeoButton>(find.byKey(const ValueKey('fax-popup-send'))).onPressed, isNull);
    answer.complete((want: true, keep: false, active: 'fernhill'));
    await _settle(tester);
    expect(tester.widget<NeoButton>(find.byKey(const ValueKey('fax-popup-send'))).onPressed, isNotNull);
    await tester.tap(find.byKey(const ValueKey('fax-popup-send')));
    await tester.pump();
    expect(repo.sent.single.documents.single.name, 'letter.tif');
    repo.reply.complete();
    await _settle(tester);
  }, variant: linux);

  testWidgets('Send says what it waits for while the phone system does not answer, and comes on when it does', (
    tester,
  ) async {
    final printer = _Printer();
    final popup = _Popup();
    final repo = _AwayBoxes();
    var asked = 0;
    final live = StreamController<LiveMessage>.broadcast();
    addTearDown(live.close);
    final links = StreamController<String>.broadcast();
    addTearDown(links.close);
    final container = await _desktop(
      tester,
      printer,
      repo,
      popup: popup,
      extraPrefs: {lastFaxAccessKey: 'fernhill'},
      extra: [
        desktopLinksProvider.overrideWithValue(_WakeLinks(links.stream)),
        liveEventMessagesProvider.overrideWith((ref) => live.stream),
        printerAccessProvider.overrideWith((ref) async {
          asked++;
          return (want: repo.away ? null : true, keep: false, active: 'fernhill');
        }),
      ],
    );
    await container.read(desktopWindowProvider).hide();
    popup.mount(tester);
    links.add('neopbx-fax://printouts');
    await _settle(tester);
    printer.printPage('letter');
    await _settle(tester);
    await tester.enterText(find.byKey(const ValueKey('fax-popup-to')), '030 23125999');
    await _settle(tester);
    NeoButton send() => tester.widget<NeoButton>(find.byKey(const ValueKey('fax-popup-send')));
    expect(send().onPressed, isNull);
    expect(find.text('Waiting for the phone system.'), findsOneWidget);

    repo.away = false;
    final before = asked;
    live.add(LiveMessage(LiveMessage.resync, null, const {'type': LiveMessage.resync}));
    await _settle(tester);
    expect(asked, before + 1);
    expect(send().onPressed, isNotNull);
    expect(find.text('Waiting for the phone system.'), findsNothing);
    // Answered: nothing asks again by itself
    await tester.pump(const Duration(minutes: 2));
    expect(asked, before + 1);
  }, variant: linux);

  for (final signedIn in [true, false]) {
    testWidgets('a print that starts the app with no known yes shows the window and says what it waits for '
        '(signed in: $signedIn)', (tester) async {
      final printer = _Printer();
      final popup = _Popup();
      final answer = Completer<PrinterAccess>();
      final links = StreamController<String>.broadcast();
      addTearDown(links.close);
      final container = await _desktop(
        tester,
        printer,
        FakeFaxRepository(),
        popup: popup,
        extra: [
          desktopLinksProvider.overrideWithValue(_WakeLinks(links.stream)),
          printerAccessProvider.overrideWith((ref) => answer.future),
        ],
      );
      await container.read(desktopWindowProvider).hide();
      popup.mount(tester);
      links.add('neopbx-fax://printouts');
      await _settle(tester);
      expect(popup.visible, isTrue);
      expect(find.text('Printout'), findsOneWidget);
      expect(find.text('Waiting for the phone system.'), findsOneWidget);
      expect(printer.applied, isEmpty);
      answer.complete(
        signedIn ? (want: true, keep: false, active: 'fernhill') : (want: false, keep: true, active: null),
      );
      await _settle(tester);
      expect(find.text('Waiting for the phone system.'), findsNothing);
      if (signedIn) {
        expect(printer.applied.first.want, isTrue);
        // What the phone system said yes for is what the next start works from
        expect(await container.read(preferencesProvider).getString(lastFaxAccessKey), 'fernhill');
      } else {
        expect(
          find.text('The printer appears once you are signed in to a phone system where you may send faxes.'),
          findsOneWidget,
        );
        expect(await container.read(preferencesProvider).getString(lastFaxAccessKey), isNull);
      }
      // No print came: the window goes and the main window comes up
      await tester.pump(const Duration(seconds: 21));
      await _settle(tester);
      expect(popup.visible, isFalse);
      expect(await container.read(desktopWindowProvider).visible(), isTrue);
    }, variant: linux);
  }

  testWidgets("the fax window's look before its engine follows the app's language and theme", (tester) async {
    final container = await pumpApp(tester, extraPrefs: {'appearance': 'dark', 'language': 'de'});
    await container.read(themeModeProvider.future);
    await container.read(localeProvider.future);
    expect(container.read(faxWindowLookProvider).split('\n'), [
      'Ausdruck wird empfangen',
      '${ThemeMode.dark.index}',
      'FFFFFFFF',
      'FF59615D',
      'FF141616',
      'FFA3ABAA',
    ]);
  }, variant: linux);

  for (final locked in [true, false]) {
    testWidgets(
      'a print that would open the popup ${locked ? 'only waits while the app is locked' : 'opens it while the app is not locked'}',
      (tester) async {
        final printer = _Printer();
        final popup = _Popup();
        final container = await _desktop(
          tester,
          printer,
          FakeFaxRepository(),
          popup: popup,
          extra: [if (locked) appLockGuardProvider.overrideWith(_Locked.new)],
        );
        popup.mount(tester);
        printer.changes.add(const PrinterEvent('printouts', jobs: [PrinterJob('new', 'pending', offerOnly: false)]));
        await tester.pump();
        await tester.pump();
        expect(popup.opened, locked ? 0 : 1);
        if (locked) {
          printer.items.add(Printout('new', 'new.tif', 1, DateTime.now(), offerOnly: false));
          printer.changes.add(const PrinterEvent('printouts', jobs: [PrinterJob('new', 'listed', offerOnly: false)]));
          await _settle(tester);
          expect(popup.opened, 0);
          expect(printer.previews, isEmpty);
          expect(container.read(faxPrinterProvider).waiting.single.id, 'new');
        }
      },
      variant: linux,
    );
  }

  testWidgets('native quit can be cancelled with a printout in the sender', (tester) async {
    final printer = _Printer();
    await _desktop(tester, printer, FakeFaxRepository());
    printer.printPage('invoice');
    await _settle(tester);
    final quit = tester.binding.handleRequestAppExit();
    await _settle(tester);
    expect(find.text('Quit and discard'), findsOneWidget);
    await tester.tap(find.text('Go back'));
    await _settle(tester);
    expect(await quit, AppExitResponse.cancel);
    expect(find.text('invoice.tif'), findsOneWidget);
    expect(printer.removed, isEmpty);
    final again = tester.binding.handleRequestAppExit();
    await _settle(tester);
    await tester.tap(find.text('Quit and discard'));
    await _settle(tester);
    expect(await again, AppExitResponse.exit);
  }, variant: linux);

  testWidgets('Quit after sign-out counts conversions and discards retained pages before closing stdin', (
    tester,
  ) async {
    final printer = _Printer()
      ..pending = 1
      ..onSignOut = 'off';
    final container = await _desktop(tester, printer, FakeFaxRepository());
    printer.printPage('invoice');
    await _settle(tester);
    await container.read(phoneSystemsProvider.notifier).markSignedOut('fernhill');
    await _settle(tester);
    expect(printer.applied.last, (want: false, admin: false, keep: true));
    expect(printer.decisions, isEmpty);
    final quit = tester.binding.handleRequestAppExit();
    await _settle(tester);
    expect(find.text('2 printouts are waiting and will be discarded.'), findsOneWidget);
    expect(printer.decisions, ['pause']);
    await tester.tap(find.text('Quit and discard'));
    await _settle(tester);
    expect(await quit, AppExitResponse.exit);
    expect(printer.decisions, ['pause', 'discard', 'eof']);
  }, variant: linux);

  testWidgets('Go back retries resume and does not report ready until it succeeds', (tester) async {
    final printer = _Printer()
      ..pending = 1
      ..failQuit = PrinterQuit.resume;
    final container = await _desktop(tester, printer, FakeFaxRepository());
    final quit = tester.binding.handleRequestAppExit();
    await _settle(tester);
    await tester.tap(find.text('Go back'));
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 400));
    await tester.pump();
    expect(await quit, AppExitResponse.cancel);
    expect(printer.decisions, ['pause', 'resume']);
    expect(container.read(faxPrinterProvider).status.state, 'failed');
    await tester.pump(const Duration(seconds: 1));
    await _settle(tester);
    expect(printer.decisions, ['pause', 'resume', 'resume']);
    expect(container.read(faxPrinterProvider).status.state, 'ready');
    printer.printPage('next');
    await _settle(tester);
    expect(find.text('next.tif'), findsOneWidget);
  }, variant: linux);

  testWidgets('Quit needs an acknowledged pause but no discard when the printer is empty', (tester) async {
    final printer = _Printer()
      ..pending = 0
      ..failQuit = PrinterQuit.pause;
    await _desktop(tester, printer, FakeFaxRepository());
    final failed = tester.binding.handleRequestAppExit();
    await _settle(tester);
    expect(await failed, AppExitResponse.cancel);
    expect(printer.decisions, ['pause', 'resume']);
    final quit = tester.binding.handleRequestAppExit();
    await _settle(tester);
    expect(await quit, AppExitResponse.exit);
    expect(printer.decisions, ['pause', 'resume', 'pause', 'eof']);
  }, variant: linux);

  for (final state in ['needs-admin', 'failed', 'no-spooler']) {
    for (final pages in [0, 1]) {
      testWidgets('Quit checks the initial list with $pages printouts while $state', (tester) async {
        final printer = _Printer()..result = state;
        final repo = FakeFaxRepository();
        final container = await _desktop(tester, printer, repo);
        if (pages == 1) printer.items.add(Printout('incoming', 'incoming.tif', 1, DateTime.now()));
        printer.changes.add(const PrinterEvent('printouts'));
        await _settle(tester);
        final quit = tester.binding.handleRequestAppExit();
        await _settle(tester);
        expect(container.read(faxPrinterProvider).unlisted, isFalse);
        expect(container.read(faxPrinterProvider).count, pages);
        if (pages == 0) {
          expect(find.text('Quit and discard'), findsNothing);
          expect(await quit, AppExitResponse.exit);
        } else {
          expect(find.text('1 printout is waiting and will be discarded.'), findsOneWidget);
          await tester.tap(find.text('Go back'));
          await _settle(tester);
          expect(await quit, AppExitResponse.cancel);
        }
        expect(printer.removed, isEmpty);
        expect(repo.previews, isEmpty);
      }, variant: linux);
    }
  }

  // A hang-up that has not reached its server: Quit gives it a few seconds,
  // then says the other side may still be connected (#2324 review 96 B1)
  for (final keep in [true, false]) {
    testWidgets('Quit with a hang-up still waiting asks first, and ${keep ? 'Keep running' : 'Quit'} decides', (
      tester,
    ) async {
      final hangups = _Hangups(goOut: false);
      await _desktop(
        tester,
        _Printer(),
        FakeFaxRepository(),
        extra: [waitingHangupsProvider.overrideWithValue(hangups)],
      );
      final quit = tester.binding.handleRequestAppExit();
      await _settle(tester);
      expect(hangups.waited, const Duration(seconds: 5));
      expect(find.textContaining('the other side may still be connected'), findsOneWidget);
      await tester.tap(find.widgetWithText(NeoButton, keep ? 'Keep running' : 'Quit'));
      await _settle(tester);
      expect(await quit, keep ? AppExitResponse.cancel : AppExitResponse.exit);
    }, variant: linux);
  }

  testWidgets('Quit with a hang-up that goes out in time quits without asking', (tester) async {
    final hangups = _Hangups(goOut: true);
    await _desktop(tester, _Printer(), FakeFaxRepository(), extra: [waitingHangupsProvider.overrideWithValue(hangups)]);
    final quit = tester.binding.handleRequestAppExit();
    await _settle(tester);
    expect(hangups.waited, const Duration(seconds: 5));
    expect(find.textContaining('the other side may still be connected'), findsNothing);
    expect(await quit, AppExitResponse.exit);
  }, variant: linux);

  testWidgets('Quit waits briefly for an empty initial list without asking to discard', (tester) async {
    final printer = _Printer()..result = 'needs-admin';
    await _desktop(tester, printer, FakeFaxRepository());
    final pending = printer.listing = Completer<void>();
    printer.changes.add(const PrinterEvent('printouts'));
    await tester.pump();
    final quit = tester.binding.handleRequestAppExit();
    await tester.pump(const Duration(milliseconds: 100));
    pending.complete();
    await _settle(tester);
    expect(find.text('Quit and discard'), findsNothing);
    expect(await quit, AppExitResponse.exit);
  }, variant: linux);

  for (final state in ['ready', 'needs-admin']) {
    testWidgets('Quit asks about an unlisted printout while the printer is $state', (tester) async {
      final printer = _Printer()..result = state;
      final repo = FakeFaxRepository();
      final container = await _desktop(tester, printer, repo);
      final pending = printer.listing = Completer<void>();
      printer.printPage('incoming');
      await _settle(tester);
      expect(container.read(faxPrinterProvider).waiting, isEmpty);
      final quit = tester.binding.handleRequestAppExit();
      final again = container.read(desktopQuitProvider)();
      await tester.pump();
      expect(find.text('Quit and discard'), findsNothing);
      await tester.pump(const Duration(seconds: 1));
      await _settle(tester);
      expect(find.textContaining('Printouts may be waiting'), findsOneWidget);
      expect(find.text('Quit and discard'), findsOneWidget);
      await tester.tap(find.text('Go back'));
      await _settle(tester);
      expect(await quit, AppExitResponse.cancel);
      expect(await again, isFalse);
      pending.complete();
      await _settle(tester);
      if (state != 'ready') {
        expect(repo.previews, isEmpty);
        printer.result = 'ready';
        container.read(faxPrinterProvider.notifier).refresh();
        await _settle(tester);
      }
      expect(container.read(faxPrinterProvider).count, 1);
      expect(printer.removed, isEmpty);
    }, variant: linux);
  }

  testWidgets(
    'a failed list and a reconnect make the printer ready again without a status call, and offer the missed printout',
    (tester) async {
      final printer = _Printer();
      final repo = FakeFaxRepository();
      final container = await _desktop(tester, printer, repo);
      printer.failListing = true;
      printer.printPage('missed');
      await _settle(tester);
      expect(container.read(faxPrinterProvider).status.state, 'failed');
      // The event stream drops and comes back with the program's printouts; nothing asks for the status
      printer.changes.add(const PrinterEvent('disconnected'));
      await _settle(tester);
      printer.changes.add(const PrinterEvent('printouts', replay: true));
      await _settle(tester);
      final view = container.read(faxPrinterProvider);
      expect(view.status.state, 'ready');
      expect(view.waiting.map((item) => item.id), ['missed']);
      expect(repo.previews, isEmpty);
      // The next print opens the sender again
      printer.printPage('new');
      await _settle(tester);
      expect(repo.previews.single.documents.single.name, 'new.tif');
    },
    variant: linux,
  );

  for (final recovery in ['Retry', 'status', 'reconnect']) {
    testWidgets('a missed printout is offered on $recovery without another print', (tester) async {
      final printer = _Printer();
      final repo = FakeFaxRepository();
      final container = await _desktop(tester, printer, repo);
      final controller = container.read(faxPrinterProvider.notifier);
      if (recovery == 'Retry') {
        container.read(stripProvider.notifier).show(StripSection.settings);
        await _settle(tester);
        await openSettingsTopic(tester, 'fax');
        final row = find.byKey(const ValueKey('desktop-fax-printer'));
        await tester.dragUntilVisible(row, find.byType(SettingsScreen), const Offset(0, -200));
        await _settle(tester);
      }
      if (recovery == 'reconnect') {
        printer.changes.add(const PrinterEvent('disconnected'));
        await _settle(tester);
        await controller.checkStatus();
        printer.printPage('missed');
      } else {
        printer.failListing = true;
        printer.printPage('missed');
        await _settle(tester);
        expect(container.read(faxPrinterProvider).status.state, 'failed');
        if (recovery == 'Retry') {
          final retry = find.descendant(of: find.byType(SettingsScreen), matching: find.text('Retry'));
          await Scrollable.ensureVisible(tester.element(retry), alignment: 0.5);
          await _settle(tester);
          await tester.tap(retry);
        } else {
          await controller.checkStatus();
        }
      }
      await _settle(tester);
      final view = container.read(faxPrinterProvider);
      expect(view.status.state, 'ready');
      expect(view.waiting.map((item) => item.id), ['missed']);
      expect(repo.previews, isEmpty);
      expect(repo.sent, isEmpty);
    }, variant: linux);
  }

  testWidgets('a successful send behind Settings releases its pages once before Quit', (tester) async {
    final printer = _Printer();
    final repo = _DelayedSend();
    final container = await _desktop(tester, printer, repo);
    printer.printPage('outgoing');
    await _settle(tester);
    await tester.enterText(find.byKey(const ValueKey('fax-to')), '030 23125950');
    await _settle(tester);
    await tester.tap(find.byKey(const ValueKey('fax-send')));
    await tester.pump();
    expect(repo.sent, hasLength(1));
    final strip = container.read(stripProvider.notifier);
    strip.show(StripSection.settings);
    await _settle(tester);
    expect(find.byType(SettingsScreen), findsOneWidget);
    expect(printer.removed, isEmpty);
    repo.reply.complete();
    await _settle(tester);
    expect(printer.removed, ['outgoing']);
    expect(container.read(faxPrinterProvider).held, isNull);
    final quit = tester.binding.handleRequestAppExit();
    await _settle(tester);
    expect(find.text('Quit and discard'), findsNothing);
    expect(await quit, AppExitResponse.exit);
    strip.show(StripSection.fax);
    await _settle(tester);
    expect(printer.removed, ['outgoing']);
  }, variant: linux);

  for (final behindSettings in [false, true]) {
    testWidgets('sending opens the next printout in a new draft (Settings: $behindSettings)', (tester) async {
      final printer = _Printer();
      final repo = _DelayedSend();
      final container = await _desktop(tester, printer, repo);
      await _sendFirst(tester, printer, repo, second: true);
      final strip = container.read(stripProvider.notifier);
      if (behindSettings) {
        strip.show(StripSection.settings);
        await _settle(tester);
      }
      repo.reply.complete();
      await _settle(tester);
      expect(printer.removed, ['outgoing']);
      if (behindSettings) {
        expect(container.read(faxPrinterProvider).waiting.map((item) => item.id), ['next']);
        strip.show(StripSection.fax);
        await _settle(tester);
      }
      expect(find.text('next.tif'), findsOneWidget);
      expect(container.read(faxPrinterProvider).held, 'next');
      expect(container.read(faxSenderSeedProvider), isNull);
      expect(container.read(openFaxDraftsProvider), hasLength(1));
      expect(repo.previews.last.documents.single.name, 'next.tif');
      expect(repo.sent, hasLength(1));
    }, variant: linux);
  }

  testWidgets('an interrupted handoff leaves the next printout available to open', (tester) async {
    final printer = _Printer();
    final repo = _DelayedSend();
    final container = await _desktop(tester, printer, repo);
    await _sendFirst(tester, printer, repo, second: true);
    final redirect = container.listen(faxSenderSeedProvider, (_, seed) {
      if (seed?.printoutId == 'next') scheduleMicrotask(() => container.read(routerProvider).go('/fax'));
    });
    repo.reply.complete();
    await _settle(tester);
    redirect.close();
    expect(container.read(faxSenderSeedProvider), isNull);
    expect(container.read(faxPrinterProvider).held, isNull);
    expect(container.read(faxPrinterProvider).waiting.single.id, 'next');
    await tester.tap(find.byKey(const ValueKey('fax-printouts-open')));
    await _settle(tester);
    expect(find.text('next.tif'), findsOneWidget);
  }, variant: linux);

  for (final reply in ['off', 'kept']) {
    testWidgets('a late send cannot delete pages joined after reopening ($reply)', (tester) async {
      final printer = _Printer()..onSignOut = reply;
      final repo = _DelayedSend();
      final container = await _desktop(tester, printer, repo);
      await _sendFirst(tester, printer, repo);
      await _reopen(tester, container);
      printer.printPage('extra');
      await _settle(tester);
      await tester.tap(find.byKey(const ValueKey('fax-printout-join')));
      await _settle(tester);
      expect(repo.previews.last.documents.single.bytes.last, 2);
      repo.reply.complete();
      await _settle(tester);
      expect(printer.removed, isEmpty);
      expect(printer.items.single.pages, 2);
      expect(container.read(faxPrinterProvider).held, 'outgoing');
      expect(find.text('outgoing.tif'), findsOneWidget);
      final quit = tester.binding.handleRequestAppExit();
      await _settle(tester);
      await tester.tap(find.text('Go back'));
      await _settle(tester);
      expect(await quit, AppExitResponse.cancel);
    }, variant: linux);
  }

  testWidgets('a late send removes its printout closed back into Fax but never a different draft', (tester) async {
    final printer = _Printer()..onSignOut = 'off';
    final repo = _DelayedSend();
    final container = await _desktop(tester, printer, repo);
    await _sendFirst(tester, printer, repo);
    await _reopen(tester, container);
    await tester.tap(find.byKey(const ValueKey('fax-sender-close')));
    await _settle(tester);
    expect(printer.removed, isEmpty);
    expect(container.read(faxPrinterProvider).waiting.single.id, 'outgoing');
    printer.printPage('other');
    await _settle(tester);
    expect(container.read(faxPrinterProvider).held, 'other');
    repo.reply.complete();
    await _settle(tester);
    expect(printer.removed, ['outgoing']);
    expect(container.read(faxPrinterProvider).held, 'other');
    expect(container.read(faxPrinterProvider).status.state, 'ready');
    expect(find.text('other.tif'), findsOneWidget);
  }, variant: linux);

  testWidgets('a missing printout on late delete cannot release the current draft', (tester) async {
    final printer = _Printer()..onSignOut = 'off';
    final repo = _DelayedSend();
    final container = await _desktop(tester, printer, repo);
    await _sendFirst(tester, printer, repo);
    await _signInAgain(tester, container);
    printer.printPage('other');
    await _settle(tester);
    expect(container.read(faxPrinterProvider).held, 'other');
    printer.missingOnDelete = true;
    repo.reply.complete();
    await _settle(tester);
    expect(printer.removed, ['outgoing']);
    expect(container.read(faxPrinterProvider).held, 'other');
    expect(find.text('other.tif'), findsOneWidget);
  }, variant: linux);

  testWidgets('a late send leaves a changed waiting printout intact', (tester) async {
    final printer = _Printer()..onSignOut = 'off';
    final repo = _DelayedSend();
    final container = await _desktop(tester, printer, repo);
    await _sendFirst(tester, printer, repo);
    await _signInAgain(tester, container);
    final original = printer.items.single;
    printer.items[0] = Printout(original.id, original.name, 2, original.received);
    repo.reply.complete();
    await _settle(tester);
    expect(printer.removed, isEmpty);
    expect(container.read(faxPrinterProvider).waiting.single.pages, 2);
  }, variant: linux);

  testWidgets('a conversion finishing after sign-out is held for the next sign-in', (tester) async {
    final printer = _Printer();
    final repo = FakeFaxRepository();
    final container = await _desktop(tester, printer, repo);
    final systems = container.read(phoneSystemsProvider.notifier);
    final rendered = Completer<void>();
    final conversion = rendered.future.then((_) {
      if (!printer.stopped) printer.printPage('rendered');
    });
    await systems.markSignedOut('fernhill');
    await _settle(tester);
    expect(printer.applied.last, (want: false, admin: false, keep: true));
    rendered.complete();
    await conversion;
    await _settle(tester);
    await systems.addAppSession(fernhill(), testAppSession(sessionId: 'session-next'));
    await _settle(tester);
    expect(container.read(faxPrinterProvider).waiting.single.id, 'rendered');
    expect(repo.previews, isEmpty);
    expect(repo.sent, isEmpty);
  }, variant: linux);

  for (final reply in ['off', 'kept']) {
    testWidgets('sign-out waits for an empty list with zero pending after $reply', (tester) async {
      final printer = _Printer()
        ..onSignOut = reply
        ..pending = 1;
      final container = await _desktop(tester, printer, FakeFaxRepository());
      await container.read(phoneSystemsProvider.notifier).markSignedOut('fernhill');
      await _settle(tester);
      expect(printer.stopped, isFalse);
      printer.pending = 0;
      printer.printPage('late');
      await _settle(tester);
      expect(printer.stopped, isFalse);
      expect(container.read(faxPrinterProvider).waiting.single.id, 'late');
      printer.items.clear();
      printer.changes.add(const PrinterEvent('printouts', jobs: []));
      await _settle(tester);
      expect(printer.decisions, ['eof']);
      expect(container.read(faxPrinterProvider).status.state, reply);
    }, variant: linux);
  }

  testWidgets('an unreadable list after sign-out retries even offline before closing input', (tester) async {
    final printer = _Printer()..pending = 0;
    PrinterAccess access = (want: true, keep: false, active: 'first');
    final container = ProviderContainer(
      overrides: [
        startPrinterProvider.overrideWithValue(({required wanted}) async => printer),
        printerAccessProvider.overrideWith((ref) async => access),
      ],
    );
    addTearDown(printer.changes.close);
    addTearDown(container.dispose);
    final controller = container.read(faxPrinterProvider.notifier);
    await tester.pump();
    printer.failListing = true;
    access = (want: false, keep: true, active: null);
    controller.refresh();
    await container.read(printerAccessProvider.future);
    await tester.pump();
    expect(container.read(faxPrinterProvider).status.state, 'failed');
    access = (want: null, keep: false, active: null);
    controller.refresh();
    await container.read(printerAccessProvider.future);
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 999));
    expect(printer.stopped, isFalse);
    await tester.pump(const Duration(milliseconds: 1));
    expect(printer.decisions, ['eof']);
    expect(container.read(faxPrinterProvider).status.state, 'kept');
  }, variant: linux);

  testWidgets(
    'refused printouts explain the page limit, full queue, unreadable document and another account\'s print',
    (tester) async {
      final printer = _Printer();
      await _desktop(tester, printer, FakeFaxRepository());
      for (final (reason, words) in [
        ('too_many_pages', 'at most 17 pages'),
        ('full', 'too many pages are waiting'),
        ('unreadable', 'Print it again'),
        ('foreign', 'NeoPBX Fax takes prints from your account only.'),
      ]) {
        printer.changes.add(PrinterEvent('refused', reason: reason, max: 17));
        await _settle(tester);
        expect(find.textContaining(words), findsOneWidget);
        await tester.pump(const Duration(seconds: 6));
        await _settle(tester);
      }
    },
    variant: linux,
  );

  test('Windows uses the Roaming spool the administrator step checks, never Local', () {
    expect(
      printerDirectory(
        platform: TargetPlatform.windows,
        environment: const {'LOCALAPPDATA': 'local', 'APPDATA': 'roaming'},
      ),
      r'roaming\NeoPBX\fax-printer',
    );
  });

  test('the handshake flushes one line and only an explicit change updates the protected store', () async {
    final keyring = _Keyring();
    final handshake = PrinterHandshake(keyring);
    Future<String> firstLine() async {
      final output = StreamController<List<int>>();
      addTearDown(output.close);
      final sink = IOSink(output);
      final text = StringBuffer();
      output.stream.transform(utf8.decoder).listen(text.write);
      await handshake.start(sink);
      await Future<void>.delayed(Duration.zero);
      final line = text.toString();
      await sink.close();
      return line;
    }

    expect(await firstLine(), '{"secret":""}\n');
    await handshake.accept({'secret_changed': true, 'secret': 'sample'});
    await handshake.accept({'secret': 'ignored'});
    expect(await firstLine(), '{"secret":"sample"}\n');
    for (final deletion in [
      {'secret_changed': true},
      {'secret_changed': true, 'secret': ''},
    ]) {
      await handshake.accept({'secret_changed': true, 'secret': 'sample'});
      await handshake.accept(deletion);
      expect(keyring.values, isEmpty);
    }
    keyring.locked = true;
    await expectLater(
      handshake.accept({'secret_changed': true, 'secret': 'retry'}),
      throwsA(isA<PrinterStoreFailure>()),
    );
    keyring.locked = false;
    expect(await firstLine(), '{"secret":"retry"}\n');
  });

  Future<(Directory, HttpServer, String)> localHelper() async {
    final folder = await Directory.systemTemp.createTemp('fax-link-');
    addTearDown(() => folder.delete(recursive: true));
    final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
    addTearDown(() => server.close(force: true));
    final sample = 'example' * 6;
    final program = File('${folder.path}/neopbx-fax-printer');
    final hello = jsonEncode({
      'port': server.port,
      'token': sample,
      'registered': true,
      'waiting': {'count': 0},
    });
    await program.writeAsString('''#!/bin/sh
IFS= read -r line || exit 1
[ "\$line" = '{"secret":""}' ] || exit 1
echo '$hello'
cat >/dev/null
''');
    expect((await Process.run('chmod', ['700', program.path])).exitCode, 0);
    return (folder, server, sample);
  }

  test('a stalled response body is cancelled by sign-out without waiting for its deadline', () async {
    final (folder, server, _) = await localHelper();
    final stalled = Completer<void>();
    final signedOut = Completer<void>();
    server.listen((request) async {
      final response = request.response;
      if (request.method == 'POST') {
        final body = jsonDecode(await utf8.decoder.bind(request).join()) as Map<String, Object?>;
        if (body['want'] == false && body['keep'] == true) signedOut.complete();
        response.write(jsonEncode({'state': body['want'] == true ? 'ready' : 'kept'}));
        await response.close();
      } else if (request.uri.path == '/app/printer') {
        response.write('{');
        await response.flush();
        if (!stalled.isCompleted) stalled.complete();
      } else if (request.uri.path == '/app/events') {
        response.write(': ping\n\n');
        await response.flush();
      } else {
        response.write('[]');
        await response.close();
      }
    });
    await HttpOverrides.runWithHttpOverrides(() async {
      final link = await LocalPrinter.start(
        folder: folder.path,
        directory: folder.path,
        country: 'US',
        handshake: PrinterHandshake(MemorySecretStore()),
      );
      var signedIn = true;
      final container = ProviderContainer(
        overrides: [
          startPrinterProvider.overrideWithValue(({required wanted}) async => link),
          printerAccessProvider.overrideWith((ref) async => (want: signedIn, keep: !signedIn, active: null)),
        ],
      );
      try {
        container.listen(faxPrinterProvider, (_, _) {});
        final controller = container.read(faxPrinterProvider.notifier);
        await container.read(printerAccessProvider.future);
        final check = controller.checkStatus();
        await stalled.future.timeout(const Duration(seconds: 5));
        final queued = controller.checkStatus();
        signedIn = false;
        controller.refresh();
        expect((await container.read(printerAccessProvider.future)).keep, isTrue);
        await signedOut.future.timeout(const Duration(seconds: 3));
        await check;
        await queued;
      } finally {
        container.dispose();
        await link.stop();
      }
    }, _Loopback());
  }, skip: Platform.isWindows);

  test('the response deadline covers partial TIFFs, error drains and a missing event heartbeat', () async {
    final (folder, server, _) = await localHelper();
    final finish = Completer<void>();
    addTearDown(finish.complete);
    server.listen((request) async {
      final response = request.response;
      if (request.method == 'DELETE') response.statusCode = 500;
      response.write(request.uri.path.endsWith('events') ? ': hello\n\n' : 'x');
      await response.flush();
      await finish.future;
      await response.close();
    });
    await HttpOverrides.runWithHttpOverrides(() async {
      final link = await LocalPrinter.start(
        folder: folder.path,
        directory: folder.path,
        country: 'US',
        handshake: PrinterHandshake(MemorySecretStore()),
        timeout: const Duration(milliseconds: 350),
      );
      try {
        await expectLater(link.pages('invoice'), throwsA(isA<TimeoutException>())).timeout(const Duration(seconds: 4));
        await expectLater(link.delete('invoice'), throwsA(isA<TimeoutException>())).timeout(const Duration(seconds: 4));
        expect((await link.events.first.timeout(const Duration(seconds: 4))).type, 'disconnected');
      } finally {
        await link.stop();
      }
    }, _Loopback());
  }, skip: Platform.isWindows);

  test('the list takes pending from its own response and rejects a missing count on a new printer', () async {
    final (folder, server, sample) = await localHelper();
    var listed = false;
    server.listen((request) async {
      final response = request.response;
      if (request.headers.value(HttpHeaders.authorizationHeader) != 'Bearer $sample') {
        response.statusCode = 401;
      } else if (request.uri.path == '/app/printer') {
        response.write('{"state":"off","pending":0}');
      } else if (request.uri.path == '/app/printouts') {
        if (!listed) response.headers.set('X-NeoPBX-Pending', '2');
        listed = true;
        response.write('[]');
      } else {
        response.statusCode = 404;
      }
      await response.close();
    });
    await HttpOverrides.runWithHttpOverrides(() async {
      final link = await LocalPrinter.start(
        folder: folder.path,
        directory: folder.path,
        country: 'US',
        handshake: PrinterHandshake(MemorySecretStore()),
      );
      try {
        await link.status();
        expect((await link.printouts()).pending, 2);
        await expectLater(link.printouts(), throwsA(isA<PrinterFailure>()));
      } finally {
        await link.stop();
      }
    }, _Loopback());
  }, skip: Platform.isWindows);

  test('the local Quit channel sends each decision and counts listed and pending together', () async {
    final (folder, server, sample) = await localHelper();
    final decisions = <Object?>[];
    server.listen((request) async {
      final response = request.response;
      if (request.headers.value(HttpHeaders.authorizationHeader) != 'Bearer $sample') {
        response.statusCode = 401;
      } else if (request.uri.path == '/app/printer') {
        response.write('{"state":"off","pending":0}');
      } else if (request.uri.path == '/app/quit' && request.method == 'POST') {
        decisions.add(jsonDecode(await utf8.decoder.bind(request).join()));
        response.write('{"listed":1,"pending":2}');
      } else {
        response.statusCode = 404;
      }
      await response.close();
    });
    await HttpOverrides.runWithHttpOverrides(() async {
      final link = await LocalPrinter.start(
        folder: folder.path,
        directory: folder.path,
        country: 'US',
        handshake: PrinterHandshake(MemorySecretStore()),
      );
      try {
        await link.apply(want: false, keep: true, admin: false);
        expect(await link.quit(PrinterQuit.pause), 3);
        await link.quit(PrinterQuit.resume);
        await link.quit(PrinterQuit.pause);
        await link.quit(PrinterQuit.discard);
        expect(decisions, [
          {'action': 'pause'},
          {'action': 'resume'},
          {'action': 'pause'},
          {'action': 'discard'},
        ]);
      } finally {
        await link.stop();
      }
    }, _Loopback());
  }, skip: Platform.isWindows);

  test('the local channel authenticates, applies keep and saves the reply before returning', () async {
    final (folder, server, sample) = await localHelper();
    final requests = <Object?>[];
    server.listen((request) async {
      final response = request.response;
      if (request.headers.value(HttpHeaders.authorizationHeader) != 'Bearer $sample' ||
          request.uri.path != '/app/printer') {
        response.statusCode = 401;
      } else if (request.method == 'GET') {
        response.write(jsonEncode({'state': 'failed', 'message': 'diagnostic: $sample'}));
      } else {
        requests.add(jsonDecode(await utf8.decoder.bind(request).join()));
        response.write(jsonEncode({'state': 'kept', 'secret_changed': true, 'secret': 'updated'}));
      }
      await response.close();
    });
    final store = MemorySecretStore();
    await HttpOverrides.runWithHttpOverrides(() async {
      final link = await LocalPrinter.start(
        folder: folder.path,
        directory: folder.path,
        country: 'US',
        handshake: PrinterHandshake(store),
      );
      try {
        expect(link.registered, isTrue);
        expect(link.waiting?.count, 0);
        expect((await link.status()).message, 'diagnostic: …');
        expect((await link.apply(want: false, admin: false, keep: true)).state, 'kept');
        expect(await link.quit(PrinterQuit.pause), isNull);
        expect(requests, [
          {'want': false, 'admin': false, 'keep': true},
        ]);
        expect(store.values.values.single, 'updated');
      } finally {
        await link.stop();
      }
    }, _Loopback());
  }, skip: Platform.isWindows);

  test('known waiting jobs never expire and an unknown spool is offer-only', () {
    final start = DateTime(2026, 12, 12, 8);
    final waiting = printerWaiting({'count': 2, 'since': start.toUtc().toIso8601String()});
    final queue = PrintoutQueue(registered: true, waiting: waiting);
    Printout after(int seconds) => Printout('$seconds', 'letter', 1, start.add(Duration(seconds: seconds)));
    expect(queue.outstanding, 2);
    expect(queue.since, start);
    queue.update([after(46), after(3600)], canOpen: true);
    expect(queue.since, start);
    expect(queue.take(asked: false), isNull);
    queue.update([...queue.waiting, after(3601)], canOpen: true);
    expect(queue.take(asked: false)?.id, '3601');
    queue.leave();
    expect(queue.take(asked: true)?.id, '46');
    final unknown = PrintoutQueue(registered: true);
    unknown.update([after(7200)], canOpen: true);
    expect(unknown.take(asked: false), isNull);
    final empty = PrintoutQueue(registered: true, waiting: printerWaiting({'count': 0}));
    empty.update([after(1)], canOpen: true);
    expect(empty.take(asked: false)?.id, '1');
  });

  test('the print that opened the app is counted once', () {
    final start = DateTime(2026, 12, 16, 18, 49);
    // The program counts the print that opened the app among the waiting ones, then hands it over to be opened
    final queue = PrintoutQueue(
      registered: true,
      waiting: printerWaiting({'count': 1, 'since': start.toIso8601String()}),
    );
    expect(queue.outstanding, 1);
    queue.update([Printout('a1', 'letter', 3, start.add(const Duration(seconds: 2)), offerOnly: false)], canOpen: true);
    expect(queue.take(asked: false)?.id, 'a1');
    expect(queue.outstanding, 0);
    expect(queue.waiting, isEmpty);
  });

  testWidgets('activation replaces the startup count and late offer-only jobs stay in Fax', (tester) async {
    final snapshot = (count: 1, since: DateTime(2026, 12, 12, 8));
    final printer = _Printer(registered: true, waiting: (count: 2, since: snapshot.since))
      ..result = 'needs-admin'
      ..resuming = snapshot;
    final repo = FakeFaxRepository();
    final container = await _desktop(tester, printer, repo);
    printer.printPage('old');
    await _settle(tester);
    expect(container.read(faxPrinterProvider).waiting, isEmpty);
    printer.result = 'ready';
    container.read(faxPrinterProvider.notifier).refresh();
    await _settle(tester);
    expect(container.read(faxPrinterProvider).waitingCount, 1);
    expect(container.read(faxPrinterProvider).waiting.single.id, 'old');
    printer.items.add(
      Printout.fromJson({
        'id': '0000000000000001',
        'pages': 1,
        'name': 'late',
        'received_at': DateTime.now().toUtc().toIso8601String(),
        'offer_only': true,
      }),
    );
    printer.changes.add(const PrinterEvent('printouts'));
    await _settle(tester);
    expect(container.read(faxPrinterProvider).waitingCount, 2);
    expect(repo.previews, isEmpty);
    printer.printPage('fresh');
    await _settle(tester);
    expect(repo.previews.single.documents.single.name, 'fresh.tif');
  }, variant: linux);

  testWidgets('a new TIFF opens Fax, joins only on request, and close keeps both printouts waiting', (tester) async {
    final printer = _Printer();
    final repo = FakeFaxRepository();
    final container = await _desktop(tester, printer, repo);
    printer.printPage('invoice');
    await _settle(tester);
    expect(find.text('invoice.tif'), findsOneWidget);
    expect(repo.previews.last.documents.single.mediaType, 'image/tiff');
    printer.printPage('details');
    await _settle(tester);
    expect(printer.joined, isEmpty);
    await tester.tap(find.byKey(const ValueKey('fax-printout-join')));
    await _settle(tester);
    expect(printer.joined, [('invoice', 50)]);
    expect(repo.previews.last.documents.single.bytes.last, 2);
    printer.printPage('letter');
    await _settle(tester);
    await tester.tap(find.byKey(const ValueKey('fax-sender-close')));
    await _settle(tester);
    expect(printer.removed, isEmpty);
    expect([for (final item in container.read(faxPrinterProvider).waiting) item.id], ['invoice', 'letter']);
    expect(repo.sent, isEmpty);
  }, variant: TargetPlatformVariant.only(TargetPlatform.linux));

  testWidgets('backlog is only offered and Open does not fold the Fax column', (tester) async {
    final printer = _Printer(registered: true, waiting: (count: 1, since: DateTime.now()));
    final repo = FakeFaxRepository();
    final container = await _desktop(tester, printer, repo);
    expect(container.read(trayViewProvider).menu.any((item) => item.label == '1 printout waiting'), isTrue);
    printer.printPage('backlog');
    await _settle(tester);
    expect(repo.previews, isEmpty);
    expect(container.read(trayViewProvider).menu.any((item) => item.label == '1 printout waiting'), isTrue);
    await tester.tap(find.byKey(const ValueKey('strip-fax')));
    await _settle(tester);
    expect(find.textContaining('1 printout waiting since'), findsWidgets);
    await tester.tap(find.byKey(const ValueKey('fax-printouts-open')));
    await _settle(tester);
    expect(container.read(stripProvider).expanded, isTrue);
    expect(find.text('backlog.tif'), findsOneWidget);
    expect(repo.sent, isEmpty);
  }, variant: TargetPlatformVariant.only(TargetPlatform.linux));

  testWidgets('the waiting notice counts printouts that arrive while it shows', (tester) async {
    final printer = _Printer(registered: true, waiting: (count: 1, since: DateTime.now()));
    await _desktop(tester, printer, FakeFaxRepository());
    printer.printPage('first');
    await _settle(tester);
    Finder notice(String text) => find.descendant(of: find.byType(SnackBar), matching: find.textContaining(text));
    expect(notice('1 printout waiting since'), findsOneWidget);
    printer.items.add(
      Printout.fromJson({
        'id': '0000000000000002',
        'pages': 1,
        'name': 'second',
        'received_at': DateTime.now().toUtc().toIso8601String(),
        'offer_only': true,
      }),
    );
    printer.changes.add(const PrinterEvent('printouts'));
    await _settle(tester);
    expect(notice('2 printouts waiting since'), findsOneWidget);
    // Both went: the notice goes with them instead of counting to nothing
    printer.items.clear();
    printer.changes.add(const PrinterEvent('printouts'));
    await _settle(tester);
    expect(find.byType(SnackBar), findsNothing);
  }, variant: linux);

  testWidgets('the last printout leaves another notice alone and takes the waiting one behind it away', (tester) async {
    final printer = _Printer(registered: true, waiting: (count: 0, since: null));
    await _desktop(tester, printer, FakeFaxRepository());
    ScaffoldMessenger.of(tester.element(find.byType(Scaffold).first))
        .showSnackBar(const SnackBar(content: Text('Another notice'), duration: Duration(seconds: 20)));
    await _settle(tester);
    printer.items.add(
      Printout.fromJson({
        'id': '0000000000000001',
        'pages': 1,
        'name': 'first',
        'received_at': DateTime.now().toUtc().toIso8601String(),
        'offer_only': true,
      }),
    );
    printer.changes.add(const PrinterEvent('printouts'));
    await _settle(tester);
    printer.items.clear();
    printer.changes.add(const PrinterEvent('printouts'));
    await _settle(tester);
    expect(find.text('Another notice'), findsOneWidget);
    // Its time is over: the notice behind it has nothing left to say
    await tester.pump(const Duration(seconds: 21));
    await _settle(tester);
    expect(find.byType(SnackBar), findsNothing);
  }, variant: linux);

  testWidgets('signing out of the same system closes the sender but keeps its pages for the next sign-in', (
    tester,
  ) async {
    final printer = _Printer();
    final repo = FakeFaxRepository();
    final container = await _desktop(tester, printer, repo);
    printer.printPage('account');
    await _settle(tester);
    expect(find.text('account.tif'), findsOneWidget);
    final systems = container.read(phoneSystemsProvider.notifier);
    await systems.markSignedOut('fernhill');
    await _settle(tester);
    expect(find.text('account.tif'), findsNothing);
    expect(printer.removed, isEmpty);
    expect(printer.stopped, isFalse);
    expect(printer.applied.last, (want: false, admin: false, keep: true));
    await systems.addAppSession(fernhill(), testAppSession(sessionId: 'session-next'));
    await _settle(tester);
    expect(find.text('account.tif'), findsNothing);
    expect(container.read(faxPrinterProvider).waiting.single.id, 'account');
    expect(find.textContaining('1 printout waiting since'), findsWidgets);
    expect(repo.sent, isEmpty);
  }, variant: linux);

  test('a print that started the app counts as shown only when the fax window shows it', () async {
    for (final canPresent in [true, false]) {
      final printer = _Printer();
      addTearDown(printer.changes.close);
      final container = ProviderContainer(
        overrides: [
          startPrinterProvider.overrideWithValue(({required wanted}) async => printer),
          printerAccessProvider.overrideWith((ref) async => (want: true, keep: false, active: 'first')),
          canPresentPrintoutProvider.overrideWithValue(() => canPresent),
          faxPopupFactoryProvider.overrideWithValue(() => _Popup(more: true)),
          faxRepositoryProvider.overrideWithValue(FakeFaxRepository()),
          openPrintoutProvider.overrideWithValue((account, id, draft, done) {}),
        ],
      );
      addTearDown(container.dispose);
      final controller = container.read(faxPrinterProvider.notifier);
      final presented = controller.presentedAfterWake();
      controller.woken();
      await container.read(printerAccessProvider.future);
      await controller.checkStatus();
      printer.printPage('wake');
      await Future<void>.delayed(Duration.zero);
      await controller.checkStatus();
      expect(await presented.timeout(const Duration(seconds: 5)), canPresent, reason: 'can present: $canPresent');
    }
  });

  test('the fax window logs how long it came after the print, from the system queue\'s time', () async {
    final dir = Directory.systemTemp.createTempSync('neopbx-fax-log');
    final log = appLog = AppLog(dir.path);
    addTearDown(() {
      appLog = null;
      dir.deleteSync(recursive: true);
    });
    final printer = _Printer();
    addTearDown(printer.changes.close);
    final container = ProviderContainer(
      overrides: [
        startPrinterProvider.overrideWithValue(({required wanted}) async => printer),
        printerAccessProvider.overrideWith((ref) async => (want: true, keep: false, active: 'first')),
        canPresentPrintoutProvider.overrideWithValue(() => true),
        faxPopupFactoryProvider.overrideWithValue(() => _Popup(more: true)),
        faxRepositoryProvider.overrideWithValue(FakeFaxRepository()),
        openPrintoutProvider.overrideWithValue((account, id, draft, done) {}),
      ],
    );
    addTearDown(container.dispose);
    final controller = container.read(faxPrinterProvider.notifier);
    await container.read(printerAccessProvider.future);
    await controller.checkStatus();
    final queued = DateTime.now().subtract(const Duration(milliseconds: 2500));
    printer.changes.add(
      PrinterEvent('printouts', jobs: [PrinterJob('j1', 'pending', offerOnly: false, queued: queued)]),
    );
    for (var i = 0; i < 10; i++) {
      await Future<void>.delayed(Duration.zero);
    }
    await log.flush(limit: const Duration(minutes: 2));
    final records = [for (final l in File(log.path).readAsLinesSync()) jsonDecode(l) as Map<String, Object?>];
    final shown = records.where((r) => r['event'] == 'fax_printer' && r['kind'] == 'shown').single;
    expect(shown['ms'], allOf(greaterThanOrEqualTo(2500), lessThan(10000)));
    await log.close();
  });

  test('a program at sign-in of another build is replaced once it holds no printout', () async {
    final printer = _Printer(registered: true)
      ..background = true
      ..version = 'old-build';
    addTearDown(printer.changes.close);
    final container = ProviderContainer(
      overrides: [
        startPrinterProvider.overrideWithValue(({required wanted}) async => printer),
        backgroundPrinterProvider.overrideWithValue(() => _Background(build: 'new-build')),
        printerAccessProvider.overrideWith((ref) async => (want: true, keep: false, active: 'fernhill')),
        canPresentPrintoutProvider.overrideWithValue(() => false),
        faxRepositoryProvider.overrideWithValue(FakeFaxRepository()),
        openPrintoutProvider.overrideWithValue((account, id, draft, done) {}),
      ],
    );
    addTearDown(container.dispose);
    final controller = container.read(faxPrinterProvider.notifier);
    await container.read(printerAccessProvider.future);
    await controller.checkStatus();
    // A printout waits in the old program: it stays, and so does the program
    printer.printPage('waiting');
    await Future<void>.delayed(const Duration(milliseconds: 50));
    await controller.checkStatus();
    expect(container.read(faxPrinterProvider).waitingCount, 1);
    expect(printer.agentQuits, 0);
    // Once nothing waits, the old program quits for the app's own build
    await controller.discard(container.read(faxPrinterProvider).waiting);
    expect(printer.agentQuits, 1);
  });

  test('sign-out retains waiting printouts and sign-in never opens them', () async {
    final printer = _Printer(registered: true, waiting: (count: 1, since: DateTime.now()));
    addTearDown(printer.changes.close);
    var signedIn = true;
    final opened = <String>[];
    final container = ProviderContainer(
      overrides: [
        startPrinterProvider.overrideWithValue(({required wanted}) async => printer),
        printerAccessProvider.overrideWith(
          (ref) async => (want: signedIn, keep: !signedIn, active: signedIn ? 'fernhill' : null),
        ),
        canPresentPrintoutProvider.overrideWithValue(() => true),
        faxPopupFactoryProvider.overrideWithValue(() => _Popup(more: true)),
        faxRepositoryProvider.overrideWithValue(FakeFaxRepository()),
        openPrintoutProvider.overrideWithValue((account, id, document, done) => opened.add(id)),
      ],
    );
    addTearDown(container.dispose);
    final controller = container.read(faxPrinterProvider.notifier);
    await container.read(printerAccessProvider.future);
    await controller.checkStatus();
    printer.printPage('waiting');
    await Future<void>.delayed(Duration.zero);
    signedIn = false;
    controller.refresh();
    await container.read(printerAccessProvider.future);
    await controller.checkStatus();
    expect(printer.applied.last, (want: false, admin: false, keep: true));
    expect(printer.stopped, isFalse);
    printer.resuming = (count: 1, since: DateTime.now());
    signedIn = true;
    controller.refresh();
    await container.read(printerAccessProvider.future);
    await controller.checkStatus();
    printer.printPage('late delivery');
    await Future<void>.delayed(Duration.zero);
    expect(opened, isEmpty);
    expect(container.read(faxPrinterProvider).waitingCount, 2);
    await controller.take();
    await Future<void>.delayed(Duration.zero);
    expect(opened, ['waiting']);
  });

  test('an offline check preserves kept until an explicit switch-off with or without held pages', () async {
    for (final held in [false, true]) {
      final printer = _Printer();
      PrinterAccess access = (want: true, keep: false, active: 'fernhill');
      final container = ProviderContainer(
        overrides: [
          startPrinterProvider.overrideWithValue(({required wanted}) async => printer),
          printerAccessProvider.overrideWith((ref) async => access),
          canPresentPrintoutProvider.overrideWithValue(() => false),
        ],
      );
      addTearDown(printer.changes.close);
      addTearDown(container.dispose);
      final controller = container.read(faxPrinterProvider.notifier);
      Future<void> change(bool? want, {bool keep = false}) async {
        access = (want: want, keep: keep, active: null);
        controller.refresh();
        await container.read(printerAccessProvider.future);
        await controller.checkStatus();
      }

      await container.read(printerAccessProvider.future);
      await controller.checkStatus();
      if (held) printer.printPage('waiting');
      await change(false, keep: true);
      expect(printer.stopped, isFalse);
      final calls = printer.applied.length;
      await change(null);
      expect(container.read(faxPrinterProvider).status.state, 'kept');
      expect(printer.applied.length, calls);
      await change(false);
      expect(printer.applied.last, (want: false, keep: false, admin: false));
      expect(container.read(faxPrinterProvider).status.state, 'off');
    }
  });
}

class _Background implements BackgroundCommands {
  _Background({this.build = ''});

  final calls = <String>[];
  final String build;

  @override
  void enter() => calls.add('enter');

  @override
  String elsewhereHost = '';

  @override
  Future<BackgroundStart> on() async {
    calls.add('on');
    return BackgroundStart.started;
  }

  @override
  Future<bool> off() async {
    calls.add('off');
    return true;
  }

  @override
  Future<String> version() async => build;

  @override
  String? knownVersion() => build;
}

class _Locked extends AppLockGuard {
  _Locked(super.ref);

  @override
  bool get isLocked => true;
}

class _WakeLinks implements DesktopLinks {
  _WakeLinks(this.links, {this.hidden = false});

  @override
  final Stream<String> links;
  final bool hidden;

  @override
  Future<List<String>> takeInitialLinks() async => const [];

  @override
  Future<bool> startedHidden() async => hidden;

  @override
  Future<String?> startServer() async => null;
}

/// Hang-ups that wait for the server, for Quit (#2324).
class _Hangups implements WaitingHangups {
  _Hangups({required this.goOut});

  final bool goOut;
  Duration? waited;

  @override
  bool get hasPendingHangups => waited == null || !goOut;

  @override
  Stream<bool> get pendingChanges => const Stream.empty();

  @override
  Future<bool> sendWaitingHangups(Duration limit) async {
    waited = limit;
    return goOut;
  }
}
