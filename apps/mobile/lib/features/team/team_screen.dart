import 'dart:async';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:intl/intl.dart' as intl;
import 'package:material_ui/material_ui.dart';

import '../../core/api/api_caller.dart';
import '../../core/platform/desktop_platform.dart';
import '../../design/design.dart';
import '../../l10n/l10n.dart';
import '../dialpad/number_format.dart';
import '../recent/recent_screen.dart';
import 'person_detail_screen.dart';
import 'pictures.dart';
import 'team_models.dart';
import 'team_providers.dart';

/// Team directory: colleagues with live presence and status text, search by
/// name/number/department, visible department filters, favourites, a person's
/// sheet, and the queues the signed-in person is an agent of.
class TeamScreen extends ConsumerStatefulWidget {
  const TeamScreen({super.key});

  @override
  ConsumerState<TeamScreen> createState() => _TeamScreenState();
}

class _TeamScreenState extends ConsumerState<TeamScreen> {
  final _searchController = TextEditingController();

  @override
  void dispose() {
    _searchController.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final l10n = context.l10n;
    final teamAsync = ref.watch(teamProvider);

    return teamAsync.when(
      loading: () => const Center(child: CircularProgressIndicator(strokeWidth: 2)),
      error: (err, _) {
        final forbidden = err is ApiException && err.status == 403;
        final detail = err is ApiException && err.message.trim().isNotEmpty ? err.message.trim() : null;
        return TabPage(
          child: EmptyState(
            icon: forbidden ? NeoIcons.lock : NeoIcons.problem,
            title: l10n.teamLoadFailed,
            text: forbidden ? (detail ?? '') : (detail ?? l10n.signInErrorUnknown),
            action: forbidden
                ? null
                : NeoButton(label: l10n.commonRetry, onPressed: () => ref.invalidate(teamProvider)),
          ),
        );
      },
      data: (team) {
        if (team.snapshot.colleagues.isEmpty && team.snapshot.queues.isEmpty) {
          return TabPage(
            child: EmptyState(icon: NeoIcons.team, title: l10n.teamEmptyTitle, text: l10n.teamEmptyText),
          );
        }
        return LayoutBuilder(
          builder: (context, constraints) {
            final split = constraints.maxWidth >= 600;
            final list = _TeamListPane(
              team: team,
              searchController: _searchController,
              split: split,
              onSelect: (person, anchor) {
                if (split) {
                  ref.read(teamProvider.notifier).selectColleague(person.extensionId);
                } else {
                  unawaited(showPersonSheet(context, extensionId: person.extensionId, anchor: anchor));
                }
              },
            );
            if (!split) return list;
            final selectedId = team.selectedExtensionId ?? team.filteredColleagues.firstOrNull?.extensionId;
            final selected = selectedId == null ? null : team.byId(selectedId);
            return Row(
              children: [
                Expanded(flex: 5, child: list),
                VerticalDivider(width: 1, thickness: 1, color: context.neo.line),
                Expanded(
                  flex: 6,
                  child: selected == null
                      ? const SizedBox.shrink()
                      : PersonDetailPane(
                          person: selected,
                          statusNames: team.snapshot.statusNames,
                          isFavourite: team.snapshot.favouriteIds.contains(selected.extensionId),
                          embedded: true,
                          onClose: () => ref.read(teamProvider.notifier).selectColleague(null),
                        ),
                ),
              ],
            );
          },
        );
      },
    );
  }
}

class _TeamListPane extends ConsumerWidget {
  const _TeamListPane({
    required this.team,
    required this.searchController,
    required this.split,
    required this.onSelect,
  });

  final TeamState team;
  final TextEditingController searchController;
  final bool split;
  final void Function(TeamColleague person, BuildContext anchor) onSelect;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final c = context.neo;
    final l10n = context.l10n;
    final notifier = ref.read(teamProvider.notifier);
    final favourites = team.favourites;
    final others = team.others;
    final selectedId = split ? (team.selectedExtensionId ?? team.filteredColleagues.firstOrNull?.extensionId) : null;
    final departments = team.snapshot.departments;

    return RefreshIndicator(
      color: c.ink,
      backgroundColor: c.raised,
      onRefresh: notifier.refresh,
      child: ListView(
        physics: const AlwaysScrollableScrollPhysics(),
        padding: const EdgeInsetsDirectional.fromSTEB(NeoSpace.s5, NeoSpace.s3, NeoSpace.s5, NeoSpace.s7),
        children: [
          if (team.snapshot.colleagues.isNotEmpty) ...[
            Row(
              crossAxisAlignment: CrossAxisAlignment.end,
              children: [
                // On a computer the field at the top of the column searches
                // the team: one search field per screen.
                if (!isDesktopPlatform) ...[
                  Expanded(
                    child: NeoTextField(
                      label: l10n.teamSearch,
                      controller: searchController,
                      icon: NeoIcons.search,
                      onChanged: notifier.setQuery,
                    ),
                  ),
                  const SizedBox(width: NeoSpace.s2),
                ] else
                  const Spacer(),
                NeoIconButton(
                  icon: team.favouritesOnly ? NeoIcons.starFilled : NeoIcons.star,
                  label: l10n.teamFavouritesOnly,
                  on: team.favouritesOnly,
                  onPressed: notifier.toggleFavouritesOnly,
                ),
              ],
            ),
            if (departments.length > 1)
              FilterChips<String?>(
                values: [null, for (final d in departments) d.id],
                selected: team.selectedDepartmentId,
                labelOf: (id) => id == null ? l10n.teamAllDepartments : departments.firstWhere((d) => d.id == id).name,
                onChanged: notifier.setDepartment,
              ),
          ],
          if (team.notice != null) ...[
            const SizedBox(height: NeoSpace.s3),
            NoticeBox(icon: NeoIcons.problem, text: team.notice!),
          ],
          if (!team.snapshot.queues.isEmpty && team.query.trim().isEmpty)
            _MyQueuesSection(queues: team.snapshot.queues, busy: team.queueBusy),
          if (team.snapshot.colleagues.isNotEmpty) ...[
            if (favourites.isEmpty && others.isEmpty)
              Padding(
                padding: const EdgeInsets.symmetric(vertical: NeoSpace.s6),
                child: Text(
                  l10n.teamNobodyMatches,
                  textAlign: TextAlign.center,
                  style: NeoText.body.copyWith(color: c.ink2),
                ),
              )
            else ...[
              if (favourites.isNotEmpty) ...[
                GroupLabel(l10n.teamFavourites),
                const Hairline(),
                for (final person in favourites)
                  _TeamRow(
                    person: person,
                    statusNames: team.snapshot.statusNames,
                    selected: person.extensionId == selectedId,
                    onSelect: onSelect,
                  ),
              ],
              if (others.isNotEmpty) ...[
                GroupLabel(l10n.teamEveryone),
                const Hairline(),
                for (final person in others)
                  _TeamRow(
                    person: person,
                    statusNames: team.snapshot.statusNames,
                    selected: person.extensionId == selectedId,
                    onSelect: onSelect,
                  ),
              ],
            ],
          ],
        ],
      ),
    );
  }
}

class _TeamRow extends StatelessWidget {
  const _TeamRow({required this.person, required this.statusNames, required this.selected, required this.onSelect});

  final TeamColleague person;
  final CustomStatusNames statusNames;
  final bool selected;
  final void Function(TeamColleague person, BuildContext anchor) onSelect;

  @override
  Widget build(BuildContext context) {
    final l10n = context.l10n;
    final presenceText = presenceLabelText(l10n, person, statusNames);
    final extFormatted = formatNumber(person.number);
    final subtitle = person.statusMessage.isNotEmpty
        ? person.statusMessage
        // "Support, 201": the number is the extension.
        : [if (person.departmentName.isNotEmpty) person.departmentName, extFormatted].join(', ');

    return Builder(
      builder: (rowContext) => NeoRow(
        leading: PersonAvatar(name: person.name, number: person.number, ringing: person.ringing),
        title: person.name,
        subtitle: subtitle,
        trailing: PresenceLabel(kind: person.presenceKind, label: presenceText),
        selected: selected,
        semanticLabel: '${person.name}, $subtitle, $presenceText',
        onPressed: () => onSelect(person, rowContext),
      ),
    );
  }
}

class _MyQueuesSection extends ConsumerWidget {
  const _MyQueuesSection({required this.queues, required this.busy});

  final AgentQueuesStatus queues;
  final bool busy;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final c = context.neo;
    final l10n = context.l10n;
    final notifier = ref.read(teamProvider.notifier);
    final tag = Localizations.localeOf(context).toLanguageTag();
    final breakSince = queues.onBreak && queues.breakStartedAt != null
        ? ' ${l10n.queuesOnBreakSince} ${intl.DateFormat.Hm(tag).format(queues.breakStartedAt!)}'
        : '';

    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        GroupLabel(l10n.queuesTitle),
        // The rows say which queues are on; only a break needs a line.
        if (breakSince.isNotEmpty)
          Padding(
            padding: const EdgeInsets.only(bottom: NeoSpace.s2),
            child: Text(breakSince.trim(), style: NeoText.body.copyWith(color: c.ink2)),
          ),
        const Hairline(),
        for (final q in queues.queues)
          _QueueRow(
            queue: q,
            busy: busy,
            onToggle: () => unawaited(
              notifier.setQueueLogin(q.queueId, loggedIn: !q.loggedIn, errorMessage: l10n.queuesActionFailed),
            ),
          ),
        const SizedBox(height: NeoSpace.s3),
        Wrap(
          spacing: NeoSpace.s2,
          runSpacing: NeoSpace.s2,
          children: [
            NeoButton(
              label: queues.onBreak ? l10n.queuesEndBreak : l10n.queuesTakeBreak,
              kind: queues.onBreak ? NeoButtonKind.primary : NeoButtonKind.text,
              onPressed: busy
                  ? null
                  : () => unawaited(
                      notifier.setAgentState(onBreak: !queues.onBreak, errorMessage: l10n.queuesActionFailed),
                    ),
            ),
            // Only what does something: Log in to all while one is out, Log
            // out of all while one is in.
            if (queues.queues.length > 1 && queues.queues.any((q) => !q.loggedIn))
              NeoButton(
                label: l10n.queuesLogInAll,
                onPressed: busy
                    ? null
                    : () => unawaited(notifier.setAgentState(loggedIn: true, errorMessage: l10n.queuesActionFailed)),
              ),
            if (queues.queues.length > 1 && queues.queues.any((q) => q.loggedIn))
              NeoButton(
                label: l10n.queuesLogOutAll,
                onPressed: busy
                    ? null
                    : () => unawaited(notifier.setAgentState(loggedIn: false, errorMessage: l10n.queuesActionFailed)),
              ),
          ],
        ),
      ],
    );
  }
}

class _QueueRow extends StatelessWidget {
  const _QueueRow({required this.queue, required this.busy, required this.onToggle});

  final AgentQueueItem queue;
  final bool busy;
  final VoidCallback onToggle;

  @override
  Widget build(BuildContext context) {
    final c = context.neo;
    final l10n = context.l10n;
    final stateText = _queueStateText(l10n, queue);
    final subtitle = switch (queue.waiting) {
      null => stateText,
      0 => l10n.teamQueueNoneWaiting(stateText),
      final count => l10n.teamQueueWaiting('$count', stateText),
    };
    final title = queue.number.isNotEmpty ? '${queue.name}, ${formatNumber(queue.number)}' : queue.name;

    return NeoPressable(
      onPressed: busy ? null : onToggle,
      toggled: queue.loggedIn,
      semanticLabel: '${l10n.queuesLoggedInTo(queue.name)}, $subtitle',
      builder: (context, state) => Opacity(
        opacity: busy ? 0.5 : 1,
        child: Container(
          constraints: const BoxConstraints(minHeight: NeoSize.row),
          padding: const EdgeInsetsDirectional.fromSTEB(NeoSpace.s1, NeoSpace.s2, NeoSpace.s2, NeoSpace.s2),
          decoration: BoxDecoration(
            color: state.pressed ? c.pressed : null,
            border: state.focused ? Border.all(color: c.focus, width: 2) : Border(bottom: BorderSide(color: c.line)),
          ),
          child: Row(
            children: [
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    Text(
                      title,
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: NeoText.rowTitle.copyWith(color: c.ink),
                    ),
                    Text(
                      subtitle,
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: NeoText.body.copyWith(color: c.ink2),
                    ),
                  ],
                ),
              ),
              const SizedBox(width: NeoSpace.s3),
              NeoSwitch(value: queue.loggedIn),
            ],
          ),
        ),
      ),
    );
  }

  static String _queueStateText(AppLocalizations l10n, AgentQueueItem q) => switch (q.state) {
    'available' => l10n.queuesStateAvailable,
    'ringing' => l10n.queuesStateRinging,
    'busy' => l10n.queuesStateBusy,
    'wrap_up' => l10n.queuesStateWrapUp,
    'on_break' => l10n.queuesStateOnBreak,
    'logged_out' => l10n.queuesStateLoggedOut,
    _ => q.loggedIn ? l10n.queuesLoggedIn : l10n.queuesStateLoggedOut,
  };
}
