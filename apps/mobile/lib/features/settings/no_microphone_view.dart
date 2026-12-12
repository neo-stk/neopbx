import 'package:material_ui/material_ui.dart';

import '../../core/platform/desktop_platform.dart';
import '../../design/design.dart';
import '../../l10n/l10n.dart';

/// Quiet "Allow the microphone" state matching the mock-up: one clear message
/// and one primary button that leads to the phone's settings.
class NoMicrophonePermissionView extends StatelessWidget {
  const NoMicrophonePermissionView({required this.onOpenSettings, super.key, this.compact = false});

  final VoidCallback onOpenSettings;
  final bool compact;

  @override
  Widget build(BuildContext context) {
    final l10n = context.l10n;
    final c = context.neo;
    final body = Column(
      mainAxisSize: MainAxisSize.min,
      children: [
        const StateMark(icon: NeoIcons.micOff),
        const SizedBox(height: NeoSpace.s4),
        Semantics(
          header: true,
          child: Text(
            l10n.callMicTitle,
            textAlign: TextAlign.center,
            style: NeoText.pageTitle.copyWith(color: c.ink),
          ),
        ),
        const SizedBox(height: NeoSpace.s3),
        ConstrainedBox(
          constraints: const BoxConstraints(maxWidth: 300),
          child: Text(
            isDesktopPlatform ? l10n.desktopMicText : l10n.callMicText,
            textAlign: TextAlign.center,
            style: NeoText.body.copyWith(color: c.ink2),
          ),
        ),
        const SizedBox(height: NeoSpace.s5),
        NeoButton(label: l10n.callMicOpen, kind: NeoButtonKind.primary, onPressed: onOpenSettings),
      ],
    );

    if (compact) {
      return Padding(
        padding: const EdgeInsets.symmetric(vertical: NeoSpace.s4),
        child: Center(child: body),
      );
    }

    return Center(
      child: SingleChildScrollView(
        padding: const EdgeInsets.symmetric(horizontal: NeoSpace.s5, vertical: NeoSpace.s6),
        child: body,
      ),
    );
  }
}
