import 'dart:async';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:intl/intl.dart' as intl;
import 'package:material_ui/material_ui.dart';

import '../../core/api/api_caller.dart';
import '../../design/design.dart';
import '../../l10n/l10n.dart';
import '../dialpad/number_format.dart';
import '../recent/recent_models.dart';
import '../recent/recent_providers.dart';
import '../recent/widgets/recording_player.dart';
import 'recordings_providers.dart';
import 'recordings_repository.dart';

/// The person's call recordings (`/recent/recordings`), newest first by day:
/// a tap opens the player under the row, with Delete where the server allows
/// it (#417).
class RecordingsScreen extends ConsumerStatefulWidget {
  const RecordingsScreen({super.key});

  @override
  ConsumerState<RecordingsScreen> createState() => _RecordingsScreenState();
}

class _RecordingsScreenState extends ConsumerState<RecordingsScreen> {
  String? _open;

  /// Why the recording with this id was not deleted, in the server's words.
  ({String id, String text})? _kept;
  String? _deleting;

  Future<void> _delete(RecordingEntry entry) async {
    final l10n = context.l10n;
    final yes = await showNeoSheet<bool>(
      context: context,
      builder: (sheetContext, bottom) => NeoSheet(
        title: l10n.recordingsDeleteTitle,
        bottom: bottom,
        body: Text(l10n.recordingsDeleteConfirm, style: NeoText.body.copyWith(color: sheetContext.neo.ink2)),
        actions: [
          NeoButton(label: l10n.cancel, onPressed: () => Navigator.of(sheetContext).pop(false)),
          NeoButton(
            key: const ValueKey('recording-delete-confirm'),
            label: l10n.recordingsDelete,
            kind: NeoButtonKind.primary,
            onPressed: () => Navigator.of(sheetContext).pop(true),
          ),
        ],
      ),
    );
    if (yes != true || !mounted) return;
    setState(() {
      _deleting = entry.id;
      _kept = null;
    });
    String? problem;
    try {
      await ref.read(recordingsProvider.notifier).delete(entry);
    } on ApiException catch (e) {
      problem = e.message.trim().isNotEmpty && e.failure == ApiFailure.refused
          ? e.message.trim()
          : l10n.recordingsActionFailed;
    } on Object {
      problem = l10n.recordingsActionFailed;
    }
    if (!mounted) return;
    setState(() {
      _deleting = null;
      if (problem != null) _kept = (id: entry.id, text: problem);
    });
  }

  @override
  Widget build(BuildContext context) {
    final l10n = context.l10n;
    final list = ref.watch(recordingsProvider);
    return ColoredBox(
      color: context.neo.bg,
      child: NotificationListener<ScrollNotification>(
        onNotification: (n) {
          if (n.metrics.pixels >= n.metrics.maxScrollExtent - 200) {
            unawaited(ref.read(recordingsProvider.notifier).loadMore());
          }
          return false;
        },
        child: RefreshIndicator(
          color: context.neo.ink,
          backgroundColor: context.neo.raised,
          onRefresh: () => ref.read(recordingsProvider.notifier).refresh(),
          child: ListView(
            physics: const AlwaysScrollableScrollPhysics(),
            padding: const EdgeInsetsDirectional.fromSTEB(NeoSpace.s5, 0, NeoSpace.s5, NeoSpace.s7),
            children: [
              PageBar(backLabel: l10n.commonBack, onBack: () => context.pop()),
              PageTitle(l10n.recordingsTitle),
              ...list.when(
                loading: () => const [
                  Padding(
                    padding: EdgeInsets.only(top: NeoSpace.s7),
                    child: Center(child: CircularProgressIndicator(strokeWidth: 2)),
                  ),
                ],
                error: (e, _) => [
                  EmptyState(
                    icon: NeoIcons.problem,
                    title: l10n.recordingsLoadFailed,
                    text: e is ApiException && e.failure == ApiFailure.refused ? e.message.trim() : '',
                    action: NeoButton(label: l10n.commonRetry, onPressed: () => ref.invalidate(recordingsProvider)),
                  ),
                ],
                data: (data) => data.items.isEmpty
                    ? [EmptyState(icon: NeoIcons.recordings, title: l10n.recordingsEmpty, text: '')]
                    : _rows(data),
              ),
            ],
          ),
        ),
      ),
    );
  }

  List<Widget> _rows(RecordingsState data) {
    final now = ref.watch(recentNowProvider)();
    String? day;
    return [
      for (final r in data.items) ...[
        if (_day(r.startedAt, now) != day) ...[GroupLabel(day = _day(r.startedAt, now)), const Hairline()],
        _row(r),
        if (_open == r.id) _detail(r),
      ],
      if (data.hasMore)
        Padding(
          padding: const EdgeInsets.only(top: NeoSpace.s4),
          child: Center(
            child: data.loadingMore
                ? const SizedBox(width: 24, height: 24, child: CircularProgressIndicator(strokeWidth: 2))
                : NeoButton(
                    label: context.l10n.recentLoadMore,
                    onPressed: () => unawaited(ref.read(recordingsProvider.notifier).loadMore()),
                  ),
          ),
        ),
    ];
  }

  String _day(DateTime at, DateTime now) {
    final l10n = context.l10n;
    final tag = Localizations.localeOf(context).toLanguageTag();
    final days = DateTime.utc(now.year, now.month, now.day).difference(DateTime.utc(at.year, at.month, at.day)).inDays;
    if (days == 0) return l10n.commonToday;
    if (days == 1) return l10n.commonYesterday;
    return (at.year == now.year ? intl.DateFormat.MMMd(tag) : intl.DateFormat.yMMMd(tag)).format(at);
  }

  String _label(RecordingSide side) => side.name.isNotEmpty
      ? side.name
      : side.number.isNotEmpty
      ? formatNumber(side.number)
      : context.l10n.recentHiddenNumber;

  Widget _row(RecordingEntry r) {
    final l10n = context.l10n;
    final time = intl.DateFormat.Hm(Localizations.localeOf(context).toLanguageTag()).format(r.startedAt);
    // The other side of the person's own call; both sides of someone else's.
    final other = r.from.own ? r.to : (r.to.own ? r.from : null);
    final title = other == null ? l10n.recordingsBetween(_label(r.from), _label(r.to)) : _label(other);
    final number = other != null && other.name.isNotEmpty && other.number.isNotEmpty ? formatNumber(other.number) : '';
    final after = switch (r.state) {
      'recording' || 'processing' => l10n.recentRecordingProcessing,
      'failed' => l10n.recordingsNotPlayable,
      _ => _length(r.duration),
    };
    return NeoRow(
      key: ValueKey('recording-${r.id}'),
      leading: Icon(
        r.from.own
            ? NeoIcons.outgoing
            : r.to.own
            ? NeoIcons.incoming
            : NeoIcons.recordings,
      ),
      title: title,
      // Both names of someone else's call, and why one does not play, whole.
      wrap: other == null || r.state != 'ready',
      subtitleWidget: number.isEmpty ? null : NumberLine(number: number, after: after),
      subtitle: number.isEmpty ? after : null,
      trailing: Text(time, textDirection: TextDirection.ltr),
      selected: _open == r.id,
      semanticLabel: [
        title,
        if (r.from.own) l10n.recentOutgoing else if (r.to.own) l10n.recentIncoming,
        if (number.isNotEmpty) number,
        after,
        time,
      ].join(', '),
      onPressed: () => setState(() {
        _open = _open == r.id ? null : r.id;
        _kept = null;
      }),
    );
  }

  Widget _detail(RecordingEntry r) {
    final l10n = context.l10n;
    final kept = _kept;
    return Padding(
      padding: const EdgeInsets.symmetric(vertical: NeoSpace.s3),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          if (r.state == 'ready')
            RecordingPlayerCard(
              recording: CallRecordingItem(id: r.id, state: r.state, duration: r.duration, missing: r.missing),
            ),
          if (kept != null && kept.id == r.id) NoticeBox(icon: NeoIcons.problem, text: kept.text),
          if (r.mayDelete && r.state != 'recording')
            Align(
              alignment: AlignmentDirectional.centerStart,
              child: NeoButton(
                key: ValueKey('recording-delete-${r.id}'),
                label: l10n.recordingsDelete,
                icon: NeoIcons.remove,
                onPressed: _deleting == null ? () => unawaited(_delete(r)) : null,
              ),
            ),
        ],
      ),
    );
  }

  static String _length(Duration d) {
    String two(int n) => n.toString().padLeft(2, '0');
    final minutes = d.inMinutes.remainder(60);
    final seconds = d.inSeconds.remainder(60);
    return d.inHours > 0 ? '${d.inHours}:${two(minutes)}:${two(seconds)}' : '${two(minutes)}:${two(seconds)}';
  }
}
