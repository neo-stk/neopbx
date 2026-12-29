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

  Future<void> refresh() async {
    try {
      final shown = state.value?.items.length ?? 0;
      final page = await ref.read(recordingsRepositoryProvider).list(limit: shown.clamp(pageSize, 500));
      if (ref.mounted) state = AsyncData(RecordingsState(items: page.items, total: page.total));
    } on Object catch (e, stack) {
      if (ref.mounted && !state.hasValue) state = AsyncError(e, stack);
    }
  }

  Future<void> loadMore() async {
    final now = state.value;
    if (now == null || now.loadingMore || !now.hasMore) return;
    final repo = ref.read(recordingsRepositoryProvider);
    state = AsyncData(RecordingsState(items: now.items, total: now.total, loadingMore: true));
    var items = now.items;
    var total = now.total;
    try {
      final page = await repo.list(limit: pageSize, offset: now.items.length);
      final known = {for (final r in now.items) r.id};
      items = [...now.items, ...page.items.where((r) => known.add(r.id))];
      total = page.items.isEmpty ? items.length : page.total;
    } on Object {
      // The next scroll or tap asks again.
    }
    // Another phone system since: its list has begun anew
    if (!ref.mounted || !identical(repo, ref.read(recordingsRepositoryProvider))) return;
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
