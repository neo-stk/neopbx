import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:integration_test/integration_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:neopbx/app/providers.dart';
import 'package:neopbx/core/storage/stores.dart';
import 'package:neopbx/features/desktop/desktop_providers.dart';
import 'package:neopbx/features/desktop/fax_printer/fax_popup.dart';
import 'package:neopbx/features/desktop/fax_printer/fax_popup_session.dart';
import 'package:neopbx/features/desktop/fax_printer/printer_controller.dart';
import 'package:neopbx/features/desktop/fax_printer/printer_link.dart';
import 'package:neopbx/features/desktop/strip/strip_state.dart';
import 'package:neopbx/features/fax/fax_repository.dart';

import '../test/support/harness.dart';

Future<void> _print() async {
  final temp = await Directory.systemTemp.createTemp('neopbx-print-');
  final file = File('${temp.path}${Platform.pathSeparator}Fernhill.txt');
  await file.writeAsString('Fernhill IT\n\nInvoice 1043\n\nService: December\n');
  try {
    final result = Platform.isWindows
        ? await Process.run('powershell.exe', [
            '-NoProfile',
            '-NonInteractive',
            '-Command',
            "'Fernhill IT - Invoice 1043' | Out-Printer -Name 'NeoPBX Fax' -ErrorAction Stop",
          ])
        : await Process.run('lp', ['-d', 'NeoPBX_Fax', file.path]);
    expect(result.exitCode, 0, reason: 'The print command failed: ${result.stderr}');
  } finally {
    await temp.delete(recursive: true);
  }
}

class _ObservedPopup extends FaxPopupWindow {
  _ObservedPopup(super.window);

  bool displayed = false;
  bool ready = false;
  @override
  void update(PopupMessage data) {
    ready = data['ready'] == true;
    super.update(data);
  }

  late final void Function(PopupMessage) act;

  @override
  Future<void> open(void Function(PopupMessage) action) {
    act = action;
    return super.open((message) {
      if (message['action'] == 'displayed' && message['page'] == 1) displayed = true;
      action(message);
    });
  }
}

void main() {
  if (runFaxPopup()) return;
  IntegrationTestWidgetsFlutterBinding.ensureInitialized();

  testWidgets('a system print opens its own preview from the tray and More options hands the TIFF to Fax', (
    tester,
  ) async {
    const folder = String.fromEnvironment('NEOPBX_TEST_PRINTER');
    expect(folder, isNotEmpty);
    final directory = printerDirectory()!;
    expect(File('$directory${Platform.pathSeparator}state.json').existsSync(), isFalse, reason: 'Use a fresh account');
    final repo = FakeFaxRepository();
    _ObservedPopup? popup;
    bool? beforeConversion;
    final container = await pumpApp(
      tester,
      size: const Size(540, 800),
      faxRepository: repo,
      overrides: [
        connectionProvider('fernhill').overrideWith((ref) async => null),
        faxPopupFactoryProvider.overrideWith((ref) {
          final window = ref.watch(desktopWindowProvider);
          return () {
            beforeConversion ??= ref.read(faxPrinterProvider.notifier).heldPrintout == null;
            return popup = _ObservedPopup(window);
          };
        }),
        startPrinterProvider.overrideWithValue(
          ({required wanted}) => LocalPrinter.start(
            folder: folder,
            directory: directory,
            country: 'US',
            handshake: PrinterHandshake(MemorySecretStore()),
          ),
        ),
      ],
    );
    PrinterView printer() => container.read(faxPrinterProvider);
    Future<void> waitFor(String what, bool Function() ready, {bool hidden = false}) async {
      final end = DateTime.now().add(const Duration(seconds: 100));
      while (!ready()) {
        final state = printer().status.state;
        if (DateTime.now().isAfter(end) || ['failed', 'needs-admin', 'no-spooler'].contains(state)) {
          fail('Waiting for $what: printer $state, ${printer().count} printouts');
        }
        if (hidden) {
          await Future<void>.delayed(const Duration(milliseconds: 100));
        } else {
          await tester.pump(const Duration(milliseconds: 200));
        }
      }
    }

    await waitFor('printer setup', () => printer().status.state == 'ready');
    final window = container.read(desktopWindowProvider);
    await window.hide();
    final untilNextSecond = Duration.millisecondsPerSecond - DateTime.now().millisecond;
    await Future<void>.delayed(Duration(milliseconds: untilNextSecond));
    await _print();
    await waitFor('the first page in the fax popup', () => popup?.displayed == true && popup!.ready, hidden: true);
    debugPrint('desktop fax: popup opened before conversion: $beforeConversion');
    expect(await window.visible(), isFalse);
    expect(repo.previews, isEmpty);
    final id = printer().held;
    expect(id, isNotNull);
    final first = popup!;
    first.act({'action': 'close'});
    await waitFor('the waiting row', () => printer().waiting.singleOrNull?.id == id, hidden: true);
    expect(await window.visible(), isFalse);
    await container.read(faxPrinterProvider.notifier).take();
    await waitFor('the reopened preview', () => popup != first && popup!.displayed && popup!.ready, hidden: true);
    expect(printer().held, id);
    popup!.act({'action': 'more'});
    await waitFor('the sender', () => repo.previews.isNotEmpty);
    final document = repo.previews.last.documents.single;
    expect(document.mediaType, 'image/tiff');
    expect(document.bytes.take(4), anyOf(equals([73, 73, 42, 0]), equals([77, 77, 0, 42])));
    expect(find.text(document.name), findsOneWidget);
    expect(printer().held, isNotNull);
    final close = find.byKey(const ValueKey('fax-sender-close'));
    await waitFor('the close button', () => close.hitTestable().evaluate().isNotEmpty);
    await tester.tap(close);
    await waitFor('the printout back in Fax', () => printer().waiting.singleOrNull?.id == id);
    await container.read(faxPrinterProvider.notifier).discard(printer().waiting);
    await waitFor('the empty queue', () => printer().count == 0);
    expect(repo.sent, isEmpty);
    await container.read(desktopSettingsProvider.notifier).setFaxPrinter(false);
    await waitFor('printer removal', () => printer().status.state == 'off' && !printer().busy);
    debugPrint(
      'desktop fax: ${Platform.operatingSystem} displayed the popup, then ${document.bytes.length} TIFF bytes in the sender',
    );
    await tester.pumpWidget(const SizedBox.shrink());
  });
}
