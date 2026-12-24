import 'package:intl/intl.dart' as intl;
import 'package:material_ui/material_ui.dart';

import '../../core/display_time.dart';
import '../../design/design.dart';
import '../../l10n/l10n.dart';
import 'fax_models.dart';
import 'fax_progress.dart';

/// The fax's icons: the outlined Material icons of the design's one pack.
abstract final class FaxIcons {
  static const fax = Icons.fax_outlined;
  static const scan = Icons.document_scanner_outlined;
  static const up = Icons.arrow_upward;
  static const downward = Icons.arrow_downward;
  static const share = Icons.ios_share;
  static const print = Icons.print_outlined;
  static const pages = Icons.view_agenda_outlined;
}

/// "14:05" today, "12 Dec" this year, "12 Dec 2025" before.
String faxTimeLabel(AppLocalizations l10n, DateTime at, {DateTime? now}) {
  final t = toDisplayTime(at);
  final n = toDisplayTime(now ?? DateTime.now());
  if (t.year == n.year && t.month == n.month && t.day == n.day) return intl.DateFormat.Hm(l10n.localeName).format(t);
  if (t.year == n.year) return intl.DateFormat.MMMd(l10n.localeName).format(t);
  return intl.DateFormat.yMMMd(l10n.localeName).format(t);
}

/// Where a live fax stands, and its thin meter under the words. Failure in
/// the words alone; nothing for a fax that is simply there.
class FaxProgressLine extends StatelessWidget {
  const FaxProgressLine({required this.fax, super.key, this.large = false});

  final FaxItem fax;

  /// The opened fax: body text and a longer meter.
  final bool large;

  @override
  Widget build(BuildContext context) {
    final c = context.neo;
    final l10n = context.l10n;
    final text = faxProgressText(l10n, fax);
    if (text.isEmpty) return const SizedBox.shrink();
    final share = faxShare(fax);
    final failed = fax.stage == FaxStage.failed;
    return Semantics(
      liveRegion: fax.live,
      label: text,
      excludeSemantics: true,
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        mainAxisSize: MainAxisSize.min,
        children: [
          Text(
            text,
            key: ValueKey('fax-progress-${fax.id}'),
            style: (large ? NeoText.body : NeoText.body).copyWith(color: failed ? c.ink : c.ink2),
            maxLines: large ? 4 : 2,
            overflow: TextOverflow.ellipsis,
          ),
          if (fax.live && share != null)
            Padding(
              padding: const EdgeInsets.only(top: NeoSpace.s1 + 2),
              child: _Meter(share: share),
            ),
        ],
      ),
    );
  }
}

/// A 2 px line: how far the call and its pages are. None while nothing
/// moves (waiting, a retry).
class _Meter extends StatelessWidget {
  const _Meter({required this.share});

  final double? share;

  @override
  Widget build(BuildContext context) {
    final c = context.neo;
    return SizedBox(
      height: 2,
      child: LayoutBuilder(
        builder: (context, box) => Stack(
          children: [
            Positioned.fill(child: ColoredBox(color: c.line)),
            if (share != null)
              AnimatedPositionedDirectional(
                duration: context.reduceMotion ? Duration.zero : const Duration(milliseconds: 400),
                start: 0,
                top: 0,
                bottom: 0,
                width: box.maxWidth * share!.clamp(0.0, 1.0),
                child: ColoredBox(color: c.ink),
              ),
          ],
        ),
      ),
    );
  }
}

/// One fax in the list: who, the pages or where it stands, and when.
class FaxRow extends StatelessWidget {
  const FaxRow({required this.fax, required this.onPressed, super.key, this.selected = false, this.now});

  final FaxItem fax;
  final VoidCallback onPressed;
  final bool selected;
  final DateTime? now;

  @override
  Widget build(BuildContext context) {
    final l10n = context.l10n;
    final c = context.neo;
    final name = faxPartyName(l10n, fax);
    final time = faxTimeLabel(l10n, fax.createdAt, now: now);
    final progress = faxProgressText(l10n, fax);
    final failed = fax.stage == FaxStage.failed;
    final pages = fax.pages > 0 ? faxPagesText(l10n, fax.pages) : '';
    final way = fax.incoming ? l10n.faxReceived : l10n.faxSent;
    final semantic = [
      name,
      if (fax.unread) l10n.faxUnread,
      way,
      if (progress.isNotEmpty) progress else pages,
      time,
    ].where((s) => s.isNotEmpty).join(', ');
    return NeoRow(
      key: ValueKey('fax-row-${fax.id}'),
      title: name,
      emphasized: fax.unread,
      selected: selected,
      semanticLabel: semantic,
      onPressed: onPressed,
      leading: SizedBox(
        width: 24,
        child: Icon(
          failed ? NeoIcons.problem : (fax.incoming ? NeoIcons.incoming : NeoIcons.outgoing),
          size: 20,
          color: failed ? c.ink : c.ink2,
        ),
      ),
      subtitleWidget: progress.isNotEmpty && (fax.live || failed)
          ? FaxProgressLine(fax: fax)
          : Text(
              [if (pages.isNotEmpty) pages, if (fax.subject.isNotEmpty) fax.subject].join(', '),
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              style: NeoText.body.copyWith(color: c.ink2),
            ),
      trailing: Row(
        mainAxisSize: MainAxisSize.min,
        children: [
          if (fax.unread)
            Padding(
              padding: const EdgeInsetsDirectional.only(end: NeoSpace.s2),
              child: Container(
                key: ValueKey('fax-unread-${fax.id}'),
                width: 8,
                height: 8,
                decoration: BoxDecoration(color: c.ink, shape: BoxShape.circle),
              ),
            ),
          Text(time, style: NeoText.body.copyWith(color: c.ink2)),
        ],
      ),
    );
  }
}

/// "Voicemail" and "Fax" at the top of the Voicemail tab on a phone: the
/// two words of the design's filters, each with its unread count.
class MessagesSwitch extends StatelessWidget {
  const MessagesSwitch({
    required this.fax,
    required this.voicemailCount,
    required this.faxCount,
    required this.onChanged,
    super.key,
  });

  /// Fax is the one shown.
  final bool fax;
  final int voicemailCount;
  final int faxCount;
  final ValueChanged<bool> onChanged;

  @override
  Widget build(BuildContext context) {
    final l10n = context.l10n;
    final c = context.neo;
    Widget word(bool isFax, String label, int count) {
      final on = isFax == fax;
      return NeoPressable(
        key: ValueKey(isFax ? 'messages-switch-fax' : 'messages-switch-voicemail'),
        onPressed: () => onChanged(isFax),
        selected: on,
        semanticLabel: count > 0 ? '$label, $count' : label,
        builder: (context, state) => Container(
          constraints: const BoxConstraints(minWidth: NeoSize.touch, minHeight: NeoSize.touch),
          padding: const EdgeInsetsDirectional.symmetric(horizontal: NeoSpace.s2, vertical: NeoSpace.s3),
          decoration: BoxDecoration(
            color: state.pressed ? c.pressed : null,
            borderRadius: BorderRadius.circular(NeoRadius.m),
            border: state.focused ? Border.all(color: c.focus, width: 2) : null,
          ),
          child: Row(
            mainAxisSize: MainAxisSize.min,
            children: [
              Text(
                label,
                style: NeoText.bodyStrong.copyWith(
                  color: on ? c.ink : c.ink2,
                  decoration: on ? TextDecoration.underline : null,
                  decorationColor: c.ink,
                  decorationThickness: 2,
                ),
              ),
              if (count > 0) ...[const SizedBox(width: NeoSpace.s2), NeoCountPill(count: count)],
            ],
          ),
        ),
      );
    }

    return Semantics(
      label: l10n.faxSwitch,
      container: true,
      child: Padding(
        padding: const EdgeInsetsDirectional.fromSTEB(NeoSpace.s3, NeoSpace.s1, NeoSpace.s3, 0),
        child: Row(
          children: [
            word(false, l10n.tabsVoicemail, voicemailCount),
            const SizedBox(width: NeoSpace.s2),
            word(true, l10n.tabsFax, faxCount),
          ],
        ),
      ),
    );
  }
}

/// Where the paper of a fax is, in words; empty for one that was never to be
/// printed.
String faxPrintText(AppLocalizations l10n, FaxPrintout? p) {
  if (p == null) return '';
  final state = switch (p.state) {
    'waiting' => l10n.faxPrintWaiting(p.printer),
    'sending' || 'printing' => l10n.faxPrintPrinting(p.printer),
    'printed' => l10n.faxPrintPrinted(p.printer),
    'failed' => l10n.faxPrintFailed(p.printer),
    'unsure' => l10n.faxPrintUnsure(p.printer),
    'cancelled' => l10n.faxPrintCancelled(p.printer),
    _ => '',
  };
  return [state, p.reason].where((s) => s.isNotEmpty).join(' ');
}
