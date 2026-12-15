import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';

import '../../../design/design.dart';
import '../../../l10n/l10n.dart';
import '../../fax/fax_widgets.dart';
import '../desktop_providers.dart';
import '../policy.dart';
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
      'ready' => l10n.desktopFaxStateReady(name),
      'needs-admin' || 'cancelled' => l10n.desktopFaxStateNeedsAdmin,
      'set-up-again' => l10n.desktopFaxStateSetUpAgain,
      'no-spooler' when !windows => l10n.desktopFaxStateNoSpooler,
      'offline' => l10n.errorNetwork,
      'off' || 'kept' => l10n.desktopFaxStateSignedOut,
      _ => l10n.desktopFaxUnavailable,
    };
    final admin =
        view.status.supportsAdmin &&
        (const {'needs-admin', 'cancelled', 'stuck', 'set-up-again'}.contains(state) ||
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
        if (!view.busy && admin)
          NeoButton(
            key: const ValueKey('desktop-fax-setup'),
            label: state == 'stuck' ? l10n.desktopFaxRemove : l10n.desktopFaxSetup,
            onPressed: () => unawaited(controller.setup()),
          )
        else if (!view.busy && retry)
          NeoButton(label: l10n.retry, onPressed: controller.refresh),
      ],
    );
  }
}
