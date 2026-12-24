import 'dart:async';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';

import '../../../design/design.dart';
import '../../../l10n/l10n.dart';
import '../../fax/fax_widgets.dart';
import '../strip/strip_state.dart';
import 'printer_controller.dart';

String waitingText(AppLocalizations l10n, PrinterView printer) {
  final count = printer.waitingCount;
  final oldest = printer.since;
  if (oldest == null) {
    return count == 1 ? l10n.desktopFaxPrintoutsWaitingOne : l10n.desktopFaxPrintoutsWaitingOther('$count');
  }
  final since = faxTimeLabel(l10n, oldest);
  return count == 1 ? l10n.faxPrintoutsWaitingOne('1', since) : l10n.faxPrintoutsWaitingOther('$count', since);
}

class PrinterHost extends ConsumerStatefulWidget {
  const PrinterHost({required this.child, super.key});

  final Widget child;

  @override
  ConsumerState<PrinterHost> createState() => _PrinterHostState();
}

class _PrinterHostState extends ConsumerState<PrinterHost> {
  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) ref.listenManual(faxPrinterProvider, _changed, fireImmediately: true);
    });
  }

  /// The notice that counts waiting printouts, while it shows.
  ScaffoldFeatureController<SnackBar, SnackBarClosedReason>? _waiting;

  void _changed(PrinterView? previous, PrinterView next) {
    // The last one went (opened from Fax, sent, discarded): nothing waits any more
    if (next.waitingCount == 0) {
      _waiting?.close();
      _waiting = null;
    }
    final l10n = context.l10n;
    final notice = next.notice;
    final waiting =
        next.canOpen &&
        next.waitingCount > 0 &&
        next.held == null &&
        (previous?.canOpen != true || previous!.waitingCount == 0 || previous.held != null);
    if (notice == null && !waiting) return;
    final words = switch (notice?.reason) {
      'too_many_pages' => l10n.faxRefuseTooManyPages('${notice?.max ?? 200}'),
      'full' => l10n.desktopFaxRefusedFull,
      'foreign' => l10n.desktopFaxRefusedForeign,
      'unreadable' => l10n.desktopFaxUnreadable,
      'cancelled' => l10n.desktopFaxPopupCancelled,
      'needs-admin' => l10n.desktopFaxStateNeedsAdmin,
      'set-up-again' => l10n.desktopFaxStateSetUpAgain,
      'move' => l10n.desktopFaxStateMove(next.status.name ?? 'NeoPBX Fax'),
      'no-spooler' => l10n.desktopFaxStateNoSpooler,
      'port-taken' => l10n.desktopFaxStatePortTaken,
      'stuck' => l10n.desktopFaxStateStuck(next.status.name ?? 'NeoPBX Fax'),
      'storage' => l10n.desktopFaxStorage,
      'lost' when notice?.max == 1 => l10n.desktopFaxPrintoutsLostOne,
      'lost' => l10n.desktopFaxPrintoutsLostOther('${notice?.max ?? 0}'),
      'failed' when next.status.registrationNotSaved => l10n.desktopFaxNotSaved,
      'failed' when next.status.profileMismatch => l10n.desktopFaxStateProfileMismatch,
      'failed' when next.status.message == 'name_taken' => l10n.desktopFaxStateNameTaken,
      null => waitingText(l10n, next),
      _ => l10n.desktopFaxUnavailable,
    };
    if (notice != null) ref.read(faxPrinterProvider.notifier).dismiss();
    final strip = ref.read(stripProvider);
    if (!strip.expanded && ref.read(stripDockedProvider)) ref.read(stripProvider.notifier).dial();
    // Printouts that wait do not raise the main window: the fax window shows a new one, the notice waits in
    // the main window and the tray says the count (#2023)
    if (notice != null) unawaited(ref.read(desktopWindowProvider).show());
    final shown = ScaffoldMessenger.of(context).showSnackBar(
      SnackBar(
        // The count follows the printouts while the notice shows: one the fax window lets go is counted again
        content: notice == null
            ? Consumer(builder: (context, ref, _) => Text(waitingText(context.l10n, ref.watch(faxPrinterProvider))))
            : Text(words),
        action: waiting
            ? SnackBarAction(
                label: l10n.tabsFax,
                onPressed: () {
                  if (!mounted) return;
                  final current = ref.read(stripProvider);
                  if (!current.expanded || current.section != StripSection.fax) {
                    ref.read(stripProvider.notifier).show(StripSection.fax);
                  }
                },
              )
            : notice?.reason == 'needs-admin' || notice?.reason == 'set-up-again'
            ? SnackBarAction(
                label: l10n.desktopTraySettings,
                onPressed: () {
                  if (!mounted) return;
                  final current = ref.read(stripProvider);
                  if (!current.expanded || current.section != StripSection.settings) {
                    ref.read(stripProvider.notifier).show(StripSection.settings);
                  }
                },
              )
            : null,
      ),
    );
    if (notice != null) return;
    _waiting = shown;
    unawaited(
      shown.closed.then((_) {
        if (identical(_waiting, shown)) _waiting = null;
      }),
    );
  }

  @override
  Widget build(BuildContext context) => widget.child;
}

class WaitingPrintouts extends ConsumerWidget {
  const WaitingPrintouts({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final printer = ref.watch(faxPrinterProvider);
    final items = printer.waiting;
    if (!printer.canOpen || printer.waitingCount == 0 || printer.held != null) return const SizedBox.shrink();
    final l10n = context.l10n;
    final controller = ref.read(faxPrinterProvider.notifier);
    return Column(
      key: const ValueKey('fax-printouts-waiting'),
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Text(waitingText(l10n, printer), style: NeoText.body.copyWith(color: context.neo.ink)),
        if (items.isNotEmpty)
          Wrap(
            children: [
              NeoButton(
                key: const ValueKey('fax-printouts-open'),
                label: l10n.faxPrintoutsOpen,
                onPressed: () => unawaited(controller.take()),
              ),
              NeoButton(
                key: const ValueKey('fax-printouts-discard'),
                label: l10n.faxPrintoutsDiscard,
                onPressed: () async {
                  final yes = await showNeoSheet<bool>(
                    context: context,
                    builder: (context, bottom) => NeoSheet(
                      title: items.length == 1
                          ? l10n.faxPrintoutsDiscardTitleOne
                          : l10n.faxPrintoutsDiscardTitleOther('${items.length}'),
                      bottom: bottom,
                      body: Text(
                        l10n.faxPrintoutsDiscardMessage,
                        style: NeoText.body.copyWith(color: context.neo.ink2),
                      ),
                      actions: [
                        NeoButton(label: l10n.cancel, onPressed: () => Navigator.pop(context, false)),
                        NeoButton(
                          label: l10n.faxPrintoutsDiscard,
                          kind: NeoButtonKind.primary,
                          onPressed: () => Navigator.pop(context, true),
                        ),
                      ],
                    ),
                  );
                  if (yes == true) await controller.discard(items);
                },
              ),
            ],
          ),
      ],
    );
  }
}
