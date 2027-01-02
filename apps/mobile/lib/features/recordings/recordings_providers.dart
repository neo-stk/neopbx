import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../app/providers.dart';
import '../../core/api/api_caller.dart';
import '../../core/events/live_events.dart';
import '../recent/recent_providers.dart';
import 'recordings_repository.dart';

final recordingsRepositoryProvider = Provider<RecordingsRepository>((ref) {
  final system = ref.watch(activeSystemProvider);
  final signedIn = system != null && system.signedIn;
  return ServerRecordingsRepository(signedIn ? ref.watch(connectionProvider(system.id)).value : null);
});

/// Whether there is any recording to list, asked again with the recent
/// calls. Without one, Recent shows no way to an empty page.
final hasRecordingsProvider = FutureProvider.autoDispose<bool>((ref) async {
  ref.watch(recentListProvider.select((s) => s.value?.items.firstOrNull?.id));
  try {
    return (await ref.watch(recordingsRepositoryProvider).list(limit: 1)).total > 0;
  } on ApiException {
    return false;
  }
});

@immutable
class RecordingsState {
  const RecordingsState({required this.items, required this.total, this.loadingMore = false});

  final List<RecordingEntry> items;
  final int total;
  final bool loadingMore;

  bool get hasMore => items.length < total;
}

/// Nothing of it outlives the page or the sign-in: the list and the audio
/// are kept in memory only.
final recordingsProvider = AsyncNotifierProvider.autoDispose<RecordingsController, RecordingsState>(
  RecordingsController.new,
);

class RecordingsController extends AsyncNotifier<RecordingsState> {
  static const pageSize = 50;

  @override
  Future<RecordingsState> build() async {
    ref.listen(liveEventMessagesProvider, (_, next) {
      final type = next.value?.type;
      if (type == 'call.ended' || type == LiveMessage.resync) unawaited(refresh());
    });
    final page = await ref.watch(recordingsRepositoryProvider).list(limit: pageSize);
    return RecordingsState(items: page.items, total: page.total);
  }

  /// Another phone system since [repo] was asked: its list has begun anew.
  bool _stale(RecordingsRepository repo) => !ref.mounted || !identical(repo, ref.read(recordingsRepositoryProvider));

  Future<void> refresh() async {
    final repo = ref.read(recordingsRepositoryProvider);
    try {
      final shown = state.value?.items.length ?? 0;
      final page = await repo.list(limit: shown.clamp(pageSize, 500));
      if (!_stale(repo)) state = AsyncData(RecordingsState(items: page.items, total: page.total));
    } on Object catch (e, stack) {
      if (!_stale(repo) && !state.hasValue) state = AsyncError(e, stack);
    }
  }

  Future<void> loadMore() async {
    final now = state.value;
    if (now == null || now.loadingMore || !now.hasMore) return;
    final repo = ref.read(recordingsRepositoryProvider);
    state = AsyncData(RecordingsState(items: now.items, total: now.total, loadingMore: true));
    ({List<RecordingEntry> items, int total})? page;
    try {
      page = await repo.list(limit: pageSize, offset: now.items.length);
    } on Object {
      // The next scroll or tap asks again.
    }
    if (_stale(repo)) return;
    // Without a recording deleted meanwhile
    final latest = state.value ?? now;
    final known = {for (final r in latest.items) r.id};
    final items = [...latest.items, ...?page?.items.where((r) => known.add(r.id))];
    final total = page == null
        ? latest.total
        : page.items.isEmpty
        ? items.length
        : page.total;
    state = AsyncData(RecordingsState(items: items, total: total));
  }

  /// Deletes [entry]. It leaves the list only once the server says it is
  /// gone; an error is the server's answer and the list stays as it is.
  Future<void> delete(RecordingEntry entry) async {
    final player = ref.read(recordingAudioPlayerProvider);
    try {
      await ref.read(recordingsRepositoryProvider).delete(entry.id);
    } on ApiException catch (e) {
      if (e.code != 'call_recording_not_found') rethrow;
    }
    if (player.state.recordingId == entry.id) await player.stop();
    if (!ref.mounted) return;
    ref.invalidate(hasRecordingsProvider);
    final now = state.value;
    if (now == null) return;
    state = AsyncData(
      RecordingsState(
        items: [
          for (final r in now.items)
            if (r.id != entry.id) r,
        ],
        total: now.total - 1,
      ),
    );
  }
}
