import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';

import '../../../design/design.dart';
import '../../../l10n/l10n.dart';
import '../../fax/fax_widgets.dart';
import '../desktop_providers.dart';
import '../policy.dart';
import 'paper_printers.dart';
import 'printer_controller.dart';

class PrinterSettings extends ConsumerStatefulWidget {
  const PrinterSettings({super.key});

  @override
  ConsumerState<PrinterSettings> createState() => _PrinterSettingsState();
}

class _PrinterSettingsState extends ConsumerState<PrinterSettings> {
  @override
  void initState() {
    super.initState();
    unawaited(ref.read(faxPrinterProvider.notifier).checkStatus());
  }

  @override
  Widget build(BuildContext context) {
    final l10n = context.l10n;
    final policy = ref.watch(desktopPolicyProvider);
    final fixed = policy.value?.faxPrinter;
    final enabled = ref.watch(desktopSettingsProvider).value?.faxPrinter ?? false;
    final background = ref.watch(desktopSettingsProvider).value?.faxBackground ?? true;
    final previewReady = ref.watch(desktopSettingsProvider).value?.faxPreviewReady ?? true;
    final paper = ref.watch(paperPrintersProvider);
    final view = ref.watch(faxPrinterProvider);
    final controller = ref.read(faxPrinterProvider.notifier);
    final state = view.status.state;
    final name = view.status.name ?? 'NeoPBX Fax';
    final windows = defaultTargetPlatform == TargetPlatform.windows;
    final text = switch (state) {
      'stuck' => l10n.desktopFaxStateStuck(name),
      'storage' => l10n.desktopFaxStorage,
      'failed' when view.status.registrationNotSaved => l10n.desktopFaxNotSaved,
      'failed' when view.status.profileMismatch => l10n.desktopFaxStateProfileMismatch,
      // The step's own words stay in the log: the person reads what to do (P146b (3))
      'failed' when view.status.message == 'name_taken' => l10n.desktopFaxStateNameTaken,
      'failed' => l10n.desktopFaxUnavailable,
      _ when fixed == false => l10n.desktopFaxStatePolicyOff,
      _ when !enabled => null,
      _ when view.busy => l10n.desktopFaxStateBusy,
      'ready' when view.status.move => l10n.desktopFaxStateMove(name),
      'ready' when view.backgroundElevated && background => l10n.desktopFaxStateBackgroundElevated,
      'ready' when view.background => l10n.desktopFaxStateBackgroundReady(name),
      'ready' => l10n.desktopFaxStateReady(name),
      'needs-admin' || 'cancelled' => l10n.desktopFaxStateNeedsAdmin,
      'port-taken' => l10n.desktopFaxStatePortTaken,
      // A printer that needs the set-up step again: a queue from before the hold default, a Windows printer
      // others may print to (P146b)
      'set-up-again' => l10n.desktopFaxStateSetUpAgain,
      'elsewhere' => l10n.desktopFaxStateElsewhere(view.status.name ?? ''),
      'no-spooler' when !windows => l10n.desktopFaxStateNoSpooler,
      'offline' => l10n.errorNetwork,
      'off' || 'kept' => l10n.desktopFaxStateSignedOut,
      _ => l10n.desktopFaxUnavailable,
    };
    final admin =
        view.status.supportsAdmin &&
        (const {'needs-admin', 'cancelled', 'stuck', 'port-taken', 'set-up-again'}.contains(state) ||
            state == 'ready' && view.status.move);
    // Trying again cannot help while the app's folder is not the one the printer may write to
    final retry =
        const {'missing', 'failed', 'offline', 'no-spooler', 'storage'}.contains(state) && !view.status.profileMismatch;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        LineRow(
          key: const ValueKey('desktop-fax-printer'),
          icon: FaxIcons.fax,
          label: l10n.desktopFaxSettingsTitle,
          subtitle: text,
          switchValue: enabled,
          onPressed: fixed != null || !policy.hasValue || view.busy
              ? null
              : () async {
                  try {
                    await ref.read(desktopSettingsProvider.notifier).setFaxPrinter(!enabled);
                  } on Object {
                    if (context.mounted) {
                      ScaffoldMessenger.of(context).showSnackBar(SnackBar(content: Text(l10n.desktopFaxUnavailable)));
                    }
                  }
                },
        ),
        // Printing while the app is closed (#1720): the program runs from the computer's sign-in
        if (enabled && fixed != false)
          LineRow(
            key: const ValueKey('desktop-fax-background'),
            icon: NeoIcons.signIn,
            label: l10n.desktopFaxBackgroundSwitch,
            // Off, NeoPBX does not open for a print; what is printed waits for it
            subtitle: background ? null : l10n.desktopFaxBackgroundOff,
            switchValue: background,
            onPressed: view.busy
                ? null
                : () async {
                    await ref.read(desktopSettingsProvider.notifier).setFaxBackground(!background);
                    await controller.backgroundChanged();
                  },
          ),
        // Windows draws each print with a renderer that waits loaded for it, at about 100 MB (#2168)
        if (enabled && fixed != false && defaultTargetPlatform == TargetPlatform.windows)
          LineRow(
            key: const ValueKey('desktop-fax-preview-ready'),
            icon: NeoIcons.clock,
            label: l10n.desktopFaxPreviewReadySwitch,
            subtitle: previewReady ? null : l10n.desktopFaxPreviewReadyOff,
            switchValue: previewReady,
            onPressed: () async {
              await ref.read(desktopSettingsProvider.notifier).setFaxPreviewReady(!previewReady);
              await controller.previewReadyChanged();
            },
          ),
        if (!view.busy && admin)
          NeoButton(
            key: const ValueKey('desktop-fax-setup'),
            label: state == 'stuck' ? l10n.desktopFaxRemove : l10n.desktopFaxSetup,
            onPressed: () => unawaited(controller.setup()),
          )
        else if (!view.busy && retry)
          NeoButton(label: l10n.retry, onPressed: controller.refresh),
        // Only for who may offer printers: everybody else never sees it
        if (paper != null || (ref.watch(paperAllowedProvider).value ?? false))
          LineRow(
            key: const ValueKey('desktop-paper-printers'),
            icon: FaxIcons.print,
            label: l10n.desktopPaperSwitch,
            subtitle: switch (paper) {
              PaperView(readable: false) => l10n.desktopPaperFailed,
              PaperView(:final problem) when problem.isNotEmpty => problem,
              PaperView(:final refused) when refused.isNotEmpty => l10n.desktopPaperRefused(refused.join(', ')),
              _ => null,
            },
            switchValue: paper != null,
            onPressed: () => unawaited(ref.read(paperPrintersProvider.notifier).turn(on: paper == null)),
          ),
      ],
    );
  }
}
