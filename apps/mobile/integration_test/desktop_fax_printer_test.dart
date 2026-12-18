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

/// The fax window as the app drives it, a process of its own (#1969): what the
/// app shows in it is recorded, no window is made.
class _RecordedFaxWindow extends FaxPopupWindow {
  _RecordedFaxWindow(super.window);

  PopupMessage state = const {};
  bool shown = false;
  void Function(PopupMessage)? _act;

  void act(PopupMessage message) => _act?.call(message);

  @override
  Future<void> open(void Function(PopupMessage) action) async {
    _act = action;
    shown = true;
  }

  @override
  void update(PopupMessage data) => state = data;

  @override
  void close() => shown = false;
}

void main() {
  IntegrationTestWidgetsFlutterBinding.ensureInitialized();

  // A printout shows in the fax window, a process of its own (#1969), and the main window stays in the tray
  // (#2023)
  testWidgets('a system print shows its pages in the fax window from the tray, and comes back from Fax', (
    tester,
  ) async {
    const folder = String.fromEnvironment('NEOPBX_TEST_PRINTER');
    expect(folder, isNotEmpty);
    final directory = printerDirectory()!;
    expect(File('$directory${Platform.pathSeparator}state.json').existsSync(), isFalse, reason: 'Use a fresh account');
    final repo = FakeFaxRepository();
    final faxWindows = <_RecordedFaxWindow>[];
    final container = await pumpApp(
      tester,
      size: const Size(540, 800),
      faxRepository: repo,
      overrides: [
        connectionProvider('fernhill').overrideWith((ref) async => null),
        faxPopupFactoryProvider.overrideWith((ref) {
          final window = ref.watch(desktopWindowProvider);
          return () => (faxWindows..add(_RecordedFaxWindow(window))).last;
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
    // How long from the print command until its first page is in the fax window, said in the log beside
    // the lab's numbers (#2401). Out-Printer returns only once the spooler has printed the job.
    final printing = DateTime.now();
    await _print();
    final printed = DateTime.now().difference(printing).inMilliseconds;
    await waitFor('the first page', () => faxWindows.lastOrNull?.state['image'] != null, hidden: true);
    debugPrint(
      'desktop fax: ${Platform.operatingSystem} first page in the fax window '
      '${DateTime.now().difference(printing).inMilliseconds} ms after the print command '
      '(the command took $printed ms)',
    );
    // The fax window shows the printout's first page, ready to send; the main window stays in the tray
    bool ready() => faxWindows.lastOrNull?.shown == true && faxWindows.last.state['ready'] == true;
    await waitFor('the fax window with its pages', ready, hidden: true);
    expect(await window.visible(), isFalse, reason: 'the main window came up with the fax window');
    final id = printer().held;
    expect(id, isNotNull);
    expect(faxWindows.last.state['pages'], greaterThan(0));
    expect(faxWindows.last.state['image'], isNotNull);
    // Closing it keeps the printout in Fax, and Open shows it in the fax window again
    faxWindows.last.act({'action': 'close'});
    await waitFor('the printout back in Fax', () => printer().waiting.singleOrNull?.id == id, hidden: true);
    final opened = faxWindows.length;
    await container.read(faxPrinterProvider.notifier).take();
    await waitFor('the fax window again', () => faxWindows.length > opened && ready(), hidden: true);
    expect(printer().held, id);
    faxWindows.last.act({'action': 'close'});
    await waitFor('the printout back in Fax again', () => printer().waiting.singleOrNull?.id == id, hidden: true);
    debugPrint(
      'desktop fax: ${Platform.operatingSystem} showed the printout in the fax window ${faxWindows.length} times',
    );
    // The main window back on screen: a hidden window draws no frames on Linux, and the steps below pump them
    await window.show();
    await container.read(faxPrinterProvider.notifier).discard(printer().waiting);
    await waitFor('the empty queue', () => printer().count == 0);
    expect(repo.sent, isEmpty);
    await container.read(desktopSettingsProvider.notifier).setFaxPrinter(false);
    await waitFor('printer removal', () => printer().status.state == 'off' && !printer().busy);
    await tester.pumpWidget(const SizedBox.shrink());
  });

  // #1720: the same program at sign-in as the Electron app. Linux runs it from the sign-in; the Mac
  // test program is not in Applications (foreground, no entry); the Windows runner is elevated.
  testWidgets('with "Open NeoPBX when something is printed" the printer runs from sign-in and outlives the app', (
    tester,
  ) async {
    const folder = String.fromEnvironment('NEOPBX_TEST_PRINTER');
    final directory = printerDirectory()!;
    final store = MemorySecretStore();
    final handshake = PrinterHandshake(store);
    final program = '$folder${Platform.pathSeparator}neopbx-fax-printer${Platform.isWindows ? '.exe' : ''}';
    final commands = BackgroundPrinter(program: program, directory: directory, handshake: handshake);
    Future<({PrinterLink link, String version})?> attach() async {
      final link = await LocalPrinter.attach(directory: directory, handshake: handshake);
      return link == null ? null : (link: link as PrinterLink, version: link.version);
    }

    final container = await pumpApp(
      tester,
      size: const Size(540, 800),
      faxRepository: FakeFaxRepository(),
      overrides: [
        connectionProvider('fernhill').overrideWith((ref) async => null),
        backgroundPrinterProvider.overrideWithValue(() => commands),
        startPrinterProvider.overrideWithValue(
          ({required wanted}) => choosePrinter(
            wanted: wanted,
            backgroundOn: true,
            keepsPort: !Platform.isWindows,
            hasState: File('$directory${Platform.pathSeparator}state.json').existsSync(),
            background: commands,
            attach: attach,
            start: ({required elevated}) async =>
                (await LocalPrinter.start(folder: folder, directory: directory, country: 'US', handshake: handshake))
                  ..backgroundElevated = elevated,
          ),
        ),
      ],
    );
    PrinterView printer() => container.read(faxPrinterProvider);
    Future<void> waitFor(String what, bool Function() ready) async {
      final end = DateTime.now().add(const Duration(seconds: 100));
      while (!ready()) {
        if (DateTime.now().isAfter(end)) fail('Waiting for $what: printer ${printer().status.state}');
        await tester.pump(const Duration(milliseconds: 200));
      }
    }

    await container.read(desktopSettingsProvider.notifier).setFaxPrinter(true);
    await waitFor('printer setup', () => printer().status.state == 'ready' && !printer().busy);
    final agent = File('$directory${Platform.pathSeparator}agent.json');
    debugPrint(
      'desktop fax: ${Platform.operatingSystem} background=${printer().background} elevated=${printer().backgroundElevated}',
    );
    if (Platform.isMacOS) {
      expect(printer().background, isFalse, reason: 'a program outside Applications gets no sign-in entry');
      expect(printer().backgroundElevated, isFalse);
    } else if (Platform.isWindows) {
      expect(printer().background || printer().backgroundElevated, isTrue);
    } else {
      expect(printer().background, isTrue);
      expect(agent.existsSync(), isTrue);
      final entry = File(
        '${Platform.environment['XDG_CONFIG_HOME'] ?? '${Platform.environment['HOME']}/.config'}/autostart/org.neopbx.fax-printer.desktop',
      );
      expect(entry.existsSync(), isTrue);
      // Quitting the app asks nothing and leaves the program at sign-in running
      expect(await container.read(faxPrinterProvider.notifier).confirmQuit((_) async => false), isTrue);
      final again = await LocalPrinter.attach(directory: directory, handshake: handshake);
      expect(again, isNotNull, reason: 'the program at sign-in ended with the app');
      await again!.stop();
    }
    if (printer().background || Platform.isLinux) {
      // Turning the printer off takes the program at sign-in and its entry away
      await tester.pumpWidget(const SizedBox.shrink());
      expect(await commands.off(), isTrue);
      expect(agent.existsSync(), isFalse);
    }
    await tester.pumpWidget(const SizedBox.shrink());
    // The printer goes too, as for the next test run on this runner
    final removed = await Process.run(program, ['remove', '--discard', '--dir', directory]);
    debugPrint('desktop fax: remove ${removed.exitCode} ${removed.stdout}');
  });
}
