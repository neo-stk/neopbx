import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:material_ui/material_ui.dart';

import '../../design/design.dart';
import '../../l10n/l10n.dart';
import 'fax_models.dart';
import 'fax_progress.dart';
import 'fax_providers.dart';
import 'fax_widgets.dart';

export 'fax_widgets.dart' show MessagesSwitch;

/// The side of the Voicemail tab's switch the person used last on a phone:
/// true for Fax.
final messagesSideProvider = NotifierProvider<MessagesSide, bool>(MessagesSide.new);

class MessagesSide extends Notifier<bool> {
  @override
  bool build() => false;

  void set(bool fax) => state = fax;
}

/// The address of an opened fax.
String faxLocation(FaxItem fax) => '/fax/${Uri.encodeComponent(fax.id)}';

/// A fax the person sent and that still runs, as one line above the page,
/// the way a call in progress shows: who, where it stands, and a tap opens
/// it. Nothing when no fax of theirs runs.
class FaxSendingStrip extends ConsumerWidget {
  const FaxSendingStrip({super.key, this.onOpen});

  /// Opens the fax where the shell keeps its own sections (the desktop's
  /// strip); null goes to its address.
  final void Function(FaxItem fax)? onOpen;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final fax = ref.watch(faxSendingProvider);
    if (fax == null) return const SizedBox.shrink();
    final l10n = context.l10n;
    final c = context.neo;
    final name = faxPartyName(l10n, fax);
    final progress = faxPageText(l10n, fax);
    return NeoPressable(
      key: const ValueKey('fax-sending-strip'),
      semanticLabel: '${l10n.tabsFax}, $name, $progress',
      onPressed: () => onOpen == null ? context.go(faxLocation(fax)) : onOpen!(fax),
      builder: (context, state) => Container(
        constraints: const BoxConstraints(minHeight: 48),
        padding: const EdgeInsetsDirectional.fromSTEB(NeoSpace.s5, NeoSpace.s2, NeoSpace.s3, NeoSpace.s2),
        decoration: BoxDecoration(
          color: state.pressed ? c.pressed : null,
          border: Border(bottom: BorderSide(color: c.line)),
        ),
        child: Row(
          children: [
            Icon(FaxIcons.fax, size: 20, color: c.ink2),
            const SizedBox(width: NeoSpace.s3),
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.stretch,
                mainAxisSize: MainAxisSize.min,
                children: [
                  Text(
                    name,
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: NeoText.bodyStrong.copyWith(color: c.ink),
                  ),
                  const SizedBox(height: 2),
                  FaxProgressLine(fax: fax),
                ],
              ),
            ),
            Icon(NeoIcons.next, color: c.ink2),
          ],
        ),
      ),
    );
  }
}
