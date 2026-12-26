import 'dart:async';

import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:material_ui/material_ui.dart';

import '../../core/api/api_caller.dart';
import '../../design/design.dart';
import '../../l10n/l10n.dart';
import '../calls/call_providers.dart';
import '../dialpad/number_format.dart';
import '../shell/home_shell.dart';
import 'pictures.dart';
import 'team_models.dart';
import 'team_providers.dart';

/// Human-readable presence text for one colleague, honouring custom status
/// names configured on the server.
String presenceLabelText(AppLocalizations l10n, TeamColleague person, CustomStatusNames names) {
  if (person.ringing || person.line == 'ringing') return l10n.teamPresenceRinging;
  switch (person.line) {
    case 'in_call':
    case 'calling':
      return l10n.teamPresenceOnCall;
    case 'on_hold':
      return l10n.teamPresenceOnHold;
    case 'offline':
      return l10n.teamPresenceOffline;
  }
  return switch (person.status) {
    'dnd' => l10n.statusDnd,
    'away' => l10n.statusAway,
    'custom_1' => names.custom1.isNotEmpty ? names.custom1 : l10n.teamStatusCustom1,
    'custom_2' => names.custom2.isNotEmpty ? names.custom2 : l10n.teamStatusCustom2,
    _ => l10n.statusAvailable,
  };
}

/// Opens a colleague's sheet (`showNeoSheet`: bottom sheet on phone, popover
/// beside [anchor] on tablet).
Future<void> showPersonSheet(BuildContext context, {required String extensionId, BuildContext? anchor}) =>
    showNeoSheet<void>(
      context: context,
      anchor: anchor,
      builder: (sheetContext, bottom) => Consumer(
        builder: (sheetContext, ref, _) {
          final team = ref.watch(teamProvider).value;
          final person = team?.byId(extensionId);
          if (person == null) return const SizedBox.shrink();
          return NeoSheet(
            title: person.name,
            bottom: bottom,
            body: PersonDetailBody(
              person: person,
              statusNames: team!.snapshot.statusNames,
              isFavourite: team.snapshot.favouriteIds.contains(person.extensionId),
              showTitle: false,
              onCloseAfterAction: () => Navigator.of(sheetContext).pop(),
              onOpenChat: () {
                Navigator.of(sheetContext).pop();
                if (context.mounted) context.go(HomeTab.chat.path);
              },
            ),
          );
        },
      ),
    );

/// Deep-link detail route for one colleague (`/team/:id`), shown inside the
/// shell's Team branch.
class PersonDetailScreen extends ConsumerWidget {
  const PersonDetailScreen({required this.extensionId, super.key});

  final String extensionId;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final teamAsync = ref.watch(teamProvider);
    final l10n = context.l10n;
    return ColoredBox(
      color: context.neo.bg,
      child: teamAsync.when(
        loading: () => const Center(child: CircularProgressIndicator(strokeWidth: 2)),
        error: (err, _) {
          final forbidden = err is ApiException && err.status == 403;
          final detail = err is ApiException && err.message.trim().isNotEmpty ? err.message.trim() : null;
          return EmptyState(
            icon: forbidden ? NeoIcons.lock : NeoIcons.problem,
            title: l10n.teamLoadFailed,
            text: forbidden ? (detail ?? '') : (detail ?? l10n.signInErrorUnknown),
            action: forbidden
                ? null
                : NeoButton(label: l10n.commonRetry, onPressed: () => ref.invalidate(teamProvider)),
          );
        },
        data: (team) {
          final person = team.byId(extensionId);
          if (person == null) {
            return ListView(
              padding: const EdgeInsetsDirectional.symmetric(horizontal: NeoSpace.s5),
              children: [
                PageBar(backLabel: l10n.commonBack, onBack: () => context.pop()),
                EmptyState(icon: NeoIcons.team, title: l10n.teamNobodyMatches, text: l10n.teamEmptyText),
              ],
            );
          }
          return PersonDetailPane(
            person: person,
            statusNames: team.snapshot.statusNames,
            isFavourite: team.snapshot.favouriteIds.contains(person.extensionId),
            embedded: false,
            onBack: () => context.pop(),
          );
        },
      ),
    );
  }
}

/// Full scrollable person detail view used both in wide tablet split-view and
/// on the `/team/:id` route.
class PersonDetailPane extends StatelessWidget {
  const PersonDetailPane({
    required this.person,
    required this.statusNames,
    required this.isFavourite,
    required this.embedded,
    super.key,
    this.onBack,
    this.onClose,
  });

  final TeamColleague person;
  final CustomStatusNames statusNames;
  final bool isFavourite;
  final bool embedded;
  final VoidCallback? onBack;
  final VoidCallback? onClose;

  @override
  Widget build(BuildContext context) => ListView(
    padding: const EdgeInsetsDirectional.fromSTEB(NeoSpace.s5, 0, NeoSpace.s5, NeoSpace.s7),
    children: [
      if (!embedded)
        PageBar(backLabel: context.l10n.commonBack, onBack: onBack)
      else
        SizedBox(
          height: 48,
          child: Align(
            alignment: AlignmentDirectional.centerEnd,
            child: onClose == null
                ? const SizedBox.shrink()
                : NeoIconButton(
                    icon: NeoIcons.close,
                    label: context.l10n.close,
                    color: context.neo.ink2,
                    onPressed: onClose,
                  ),
          ),
        ),
      PersonDetailBody(
        person: person,
        statusNames: statusNames,
        isFavourite: isFavourite,
        showTitle: true,
        onOpenChat: () => context.go(HomeTab.chat.path),
      ),
    ],
  );
}

/// Core content of a colleague's sheet or detail pane: presence, status text,
/// call / chat actions, numbers, department and favourite toggle.
class PersonDetailBody extends ConsumerStatefulWidget {
  const PersonDetailBody({
    required this.person,
    required this.statusNames,
    required this.isFavourite,
    required this.showTitle,
    required this.onOpenChat,
    super.key,
    this.onCloseAfterAction,
  });

  final TeamColleague person;
  final CustomStatusNames statusNames;
  final bool isFavourite;
  final bool showTitle;
  final VoidCallback onOpenChat;
  final VoidCallback? onCloseAfterAction;

  @override
  ConsumerState<PersonDetailBody> createState() => _PersonDetailBodyState();
}

class _PersonDetailBodyState extends ConsumerState<PersonDetailBody> {
  String? _notice;

  @override
  void didUpdateWidget(covariant PersonDetailBody oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.person.extensionId != widget.person.extensionId) {
      _notice = null;
    }
  }

  Future<void> _copy(String number) async {
    await Clipboard.setData(ClipboardData(text: formatNumber(number)));
    if (!mounted) return;
    setState(() => _notice = context.l10n.commonCopied);
  }

  Future<void> _startCall(String number) async {
    widget.onCloseAfterAction?.call();
    await ref.read(callStarterProvider).call(number);
  }

  @override
  Widget build(BuildContext context) {
    final c = context.neo;
    final l10n = context.l10n;
    final tablet = NeoLayout.of(context).isTablet;
    final person = widget.person;
    final presenceText = presenceLabelText(l10n, person, widget.statusNames);

    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      mainAxisSize: MainAxisSize.min,
      children: [
        if (widget.showTitle)
          Row(
            children: [
              PersonAvatar(name: person.name, number: person.number, size: AvatarSize.medium, ringing: person.ringing),
              const SizedBox(width: NeoSpace.s3),
              Expanded(
                child: PageTitle(
                  person.name,
                  subtitle: PresenceLabel(kind: person.presenceKind, label: presenceText),
                ),
              ),
            ],
          )
        else
          Padding(
            padding: const EdgeInsets.only(bottom: NeoSpace.s2),
            child: Row(
              children: [
                PersonAvatar(name: person.name, number: person.number, size: AvatarSize.small, ringing: person.ringing),
                const SizedBox(width: NeoSpace.s3),
                Expanded(
                  child: PresenceLabel(kind: person.presenceKind, label: presenceText),
                ),
              ],
            ),
          ),
        if (person.statusMessage.isNotEmpty)
          Padding(
            padding: const EdgeInsets.only(top: NeoSpace.s2),
            child: Text(person.statusMessage, style: NeoText.body.copyWith(color: c.ink2)),
          ),
        const SizedBox(height: NeoSpace.s4),
        Wrap(
          spacing: NeoSpace.s2,
          runSpacing: NeoSpace.s2,
          children: [
            NeoButton(
              label: l10n.call,
              icon: NeoIcons.call,
              // On a tablet the dial pad already holds the one lime fill.
              kind: tablet ? NeoButtonKind.fill : NeoButtonKind.lime,
              onPressed: person.number.isNotEmpty ? () => unawaited(_startCall(person.number)) : null,
            ),
            NeoButton(
              label: l10n.teamChatAction,
              icon: NeoIcons.chat,
              kind: NeoButtonKind.fill,
              onPressed: widget.onOpenChat,
            ),
          ],
        ),
        const SizedBox(height: NeoSpace.s4),
        GroupLabel(l10n.teamNumbers),
        const Hairline(),
        if (person.number.isNotEmpty)
          _NumberRow(
            displayNumber: formatNumber(person.number),
            subtitle: l10n.teamExtensionLine(formatNumber(person.number)),
            callLabel: l10n.dialCallTarget(formatNumber(person.number)),
            copyLabel: l10n.recentCopyNumber,
            onCall: () => unawaited(_startCall(person.number)),
            onCopy: () => unawaited(_copy(person.number)),
          ),
        for (final extra in person.extraNumbers)
          _NumberRow(
            displayNumber: formatNumber(extra.number),
            subtitle: _numberKindLabel(l10n, extra.label),
            callLabel: l10n.dialCallTarget(formatNumber(extra.number)),
            copyLabel: l10n.recentCopyNumber,
            onCall: () => unawaited(_startCall(extra.number)),
            onCopy: () => unawaited(_copy(extra.number)),
          ),
        if (_notice != null) ...[const SizedBox(height: NeoSpace.s2), NoticeBox(text: _notice!)],
        if (person.departmentName.isNotEmpty) ...[
          const SizedBox(height: NeoSpace.s3),
          Container(
            constraints: const BoxConstraints(minHeight: 44),
            padding: const EdgeInsets.symmetric(vertical: NeoSpace.s2),
            decoration: BoxDecoration(
              border: Border(bottom: BorderSide(color: c.line)),
            ),
            child: Row(
              children: [
                Expanded(
                  flex: 2,
                  child: Text(l10n.teamDepartment, style: NeoText.body.copyWith(color: c.ink2)),
                ),
                const SizedBox(width: NeoSpace.s3),
                Expanded(
                  flex: 3,
                  child: Text(
                    person.departmentName,
                    textAlign: TextAlign.end,
                    style: NeoText.body.copyWith(color: c.ink),
                  ),
                ),
              ],
            ),
          ),
        ],
        LineRow(
          icon: widget.isFavourite ? NeoIcons.starFilled : NeoIcons.star,
          label: l10n.teamFavourite,
          switchValue: widget.isFavourite,
          onPressed: () async {
            final ok = await ref
                .read(teamProvider.notifier)
                .toggleFavourite(person, errorMessage: l10n.teamFavouriteFailed);
            if (!ok && mounted) {
              setState(() => _notice = l10n.teamFavouriteFailed);
            }
          },
        ),
      ],
    );
  }

  static String _numberKindLabel(AppLocalizations l10n, String kind) => switch (kind.trim().toLowerCase()) {
    'mobile' => l10n.contactKindMobile,
    'work' => l10n.contactKindWork,
    'home' => l10n.contactKindHome,
    'fax' => l10n.contactKindFax,
    'other' => l10n.contactKindOther,
    _ => kind,
  };
}

class _NumberRow extends StatelessWidget {
  const _NumberRow({
    required this.displayNumber,
    required this.subtitle,
    required this.callLabel,
    required this.copyLabel,
    required this.onCall,
    required this.onCopy,
  });

  final String displayNumber;
  final String subtitle;
  final String callLabel;
  final String copyLabel;
  final VoidCallback onCall;
  final VoidCallback onCopy;

  @override
  Widget build(BuildContext context) {
    final c = context.neo;
    return Container(
      constraints: const BoxConstraints(minHeight: NeoSize.row),
      decoration: BoxDecoration(
        border: Border(bottom: BorderSide(color: c.line)),
      ),
      child: Row(
        children: [
          Expanded(
            child: NeoPressable(
              onPressed: onCall,
              semanticLabel: callLabel,
              builder: (context, state) => Container(
                constraints: const BoxConstraints(minHeight: NeoSize.row),
                padding: const EdgeInsetsDirectional.symmetric(horizontal: NeoSpace.s1, vertical: NeoSpace.s2),
                color: state.pressed ? c.pressed : null,
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  mainAxisAlignment: MainAxisAlignment.center,
                  children: [
                    Text(
                      displayNumber,
                      textDirection: TextDirection.ltr,
                      style: NeoText.rowTitle.copyWith(color: c.ink),
                    ),
                    if (subtitle.isNotEmpty)
                      Text(
                        subtitle,
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: NeoText.caption.copyWith(color: c.ink2),
                      ),
                  ],
                ),
              ),
            ),
          ),
          NeoIconButton(icon: NeoIcons.copy, label: copyLabel, color: c.ink2, onPressed: onCopy),
        ],
      ),
    );
  }
}
