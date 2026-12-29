import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../app/providers.dart';
import '../../core/events/live_events.dart';
import 'recent_models.dart';
import 'recent_repository.dart';

/// Clock used for "Today" and "Yesterday" grouping; overridden in tests.
final Provider<DateTime Function()> recentNowProvider = Provider<DateTime Function()>((ref) => DateTime.now);

/// Repository providing recent calls, details, recordings and transcripts.
final Provider<RecentRepository> recentRepositoryProvider = Provider<RecentRepository>((ref) {
  final system = ref.watch(activeSystemProvider);
  final connection = (system == null || !system.signedIn) ? null : ref.watch(connectionProvider(system.id)).value;
  return ServerRecentRepository(connection: connection, ownExtensionNumber: system?.extension);
});

/// Loaded state of the Recent calls list.
@immutable
class RecentListState {
  const RecentListState({
    required this.items,
    required this.total,
    this.filter = RecentFilter.all,
    this.loadingMore = false,
    this.noExtension = false,
    this.selectedId,
  });

  final List<RecentCallItem> items;
  final int total;
  final RecentFilter filter;
  final bool loadingMore;
  final bool noExtension;
  final String? selectedId;

  bool get hasMore => items.length < total;

  List<RecentCallItem> get filteredItems => switch (filter) {
    RecentFilter.all => items,
    RecentFilter.missed => [
      for (final c in items)
        if (c.kind == RecentCallKind.missed) c,
    ],
    RecentFilter.incoming => [
      for (final c in items)
        if (c.kind == RecentCallKind.incoming) c,
    ],
    RecentFilter.outgoing => [
      for (final c in items)
        if (c.kind == RecentCallKind.outgoing) c,
    ],
  };

  RecentListState copyWith({
    List<RecentCallItem>? items,
    int? total,
    RecentFilter? filter,
    bool? loadingMore,
    bool? noExtension,
    String? selectedId,
    bool clearSelected = false,
  }) => RecentListState(
    items: items ?? this.items,
    total: total ?? this.total,
    filter: filter ?? this.filter,
    loadingMore: loadingMore ?? this.loadingMore,
    noExtension: noExtension ?? this.noExtension,
    selectedId: clearSelected ? null : (selectedId ?? this.selectedId),
  );
}

final AsyncNotifierProvider<RecentListController, RecentListState> recentListProvider =
    AsyncNotifierProvider<RecentListController, RecentListState>(RecentListController.new);

class RecentListController extends AsyncNotifier<RecentListState> {
  static const pageSize = 30;

  @override
  Future<RecentListState> build() async {
    final repo = ref.watch(recentRepositoryProvider);
    ref.watch(activeSystemProvider.select((s) => s?.id));

    ref.listen(liveEventMessagesProvider, (prev, next) {
      final msg = next.value;
      if (msg == null) return;
      if (msg.type == 'call.ended' || msg.type == LiveMessage.resync) {
        unawaited(refresh());
      } else if (msg.type == 'pbx.link' && msg.member('link')?['connected'] == true) {
        unawaited(refresh());
      }
    });

    final page = await repo.listCalls(limit: pageSize);
    return RecentListState(items: _dedup(page.items), total: page.total, noExtension: page.noExtension);
  }

  static List<RecentCallItem> _dedup(List<RecentCallItem> items) {
    final seen = <String>{};
    return [
      for (final item in items)
        if (seen.add(item.id)) item,
    ];
  }

  /// Switches the active filter chip, loading up to two more pages if needed
  /// so matching calls further down are surfaced.
  Future<void> setFilter(RecentFilter filter) async {
    final current = state.value;
    if (current == null || current.filter == filter) return;
    final next = current.copyWith(filter: filter);
    // The open call goes with its row: Call back is for a call in the list
    final open = next.filteredItems.any((c) => c.id == next.selectedId);
    state = AsyncData(open ? next : next.copyWith(clearSelected: true));
    var attempts = 0;
    while (attempts < 2) {
      final now = state.value;
      if (now == null || !now.hasMore || now.filteredItems.isNotEmpty) break;
      await loadMore();
      attempts++;
    }
  }

  /// Loads the next page from the server.
  Future<void> loadMore() async {
    final current = state.value;
    if (current == null || current.loadingMore || !current.hasMore) return;
    final repo = ref.read(recentRepositoryProvider);
    // Another phone system since: its list has begun anew
    bool stale() => !ref.mounted || !identical(repo, ref.read(recentRepositoryProvider));
    state = AsyncData(current.copyWith(loadingMore: true));
    try {
      final page = await repo.listCalls(limit: pageSize, offset: current.items.length);
      if (stale()) return;
      final latest = state.value ?? current;
      final seenIds = {for (final i in latest.items) i.id};
      final merged = [
        ...latest.items,
        for (final i in page.items)
          if (seenIds.add(i.id)) i,
      ];
      state = AsyncData(
        latest.copyWith(items: merged, total: page.total, loadingMore: false, noExtension: page.noExtension),
      );
    } on Object {
      if (stale()) return;
      final latest = state.value;
      if (latest != null) state = AsyncData(latest.copyWith(loadingMore: false));
    }
  }

  /// Reloads from the newest call while keeping current filter and selection.
  Future<void> refresh() async {
    final previous = state.value;
    try {
      final repo = ref.read(recentRepositoryProvider);
      final targetLimit = previous == null ? pageSize : previous.items.length.clamp(pageSize, 100);
      final page = await repo.listCalls(limit: targetLimit);
      if (!ref.mounted || !identical(repo, ref.read(recentRepositoryProvider))) return;
      // Another filter or call chosen meanwhile stays
      final latest = state.value;
      state = AsyncData(
        RecentListState(
          items: _dedup(page.items),
          total: page.total,
          filter: latest?.filter ?? RecentFilter.all,
          noExtension: page.noExtension,
          selectedId: latest?.selectedId,
        ),
      );
    } on Object catch (err, stack) {
      if (ref.mounted && state.value == null) {
        state = AsyncError(err, stack);
      }
    }
  }

  /// Selects a call for the split-view detail column on wide screens.
  void selectCall(String? id) {
    final current = state.value;
    if (current == null) return;
    state = AsyncData(id == null ? current.copyWith(clearSelected: true) : current.copyWith(selectedId: id));
  }
}

/// Tracks the timestamp of the newest missed call the person has seen on this
/// phone system, stored in [PreferencesStore].
final AsyncNotifierProvider<MissedCallsSeenController, DateTime?> missedCallsSeenProvider =
    AsyncNotifierProvider<MissedCallsSeenController, DateTime?>(MissedCallsSeenController.new);

class MissedCallsSeenController extends AsyncNotifier<DateTime?> {
  String get _prefKey {
    final sysId = ref.read(activeSystemProvider)?.id ?? 'default';
    return 'recent_seen:$sysId';
  }

  @override
  Future<DateTime?> build() async {
    final sysId = ref.watch(activeSystemProvider.select((s) => s?.id)) ?? 'default';
    final raw = await ref.watch(preferencesProvider).getString('recent_seen:$sysId');
    return raw == null ? null : DateTime.tryParse(raw)?.toLocal();
  }

  /// Marks all currently loaded missed calls as seen.
  Future<void> markSeen() async {
    final items = ref.read(recentListProvider).value?.items ?? const <RecentCallItem>[];
    DateTime? newestMissed;
    for (final item in items) {
      if (item.kind == RecentCallKind.missed) {
        if (newestMissed == null || item.startedAt.isAfter(newestMissed)) {
          newestMissed = item.startedAt;
        }
      }
    }
    if (newestMissed == null) return;
    final current = state.value;
    if (current != null && !newestMissed.isAfter(current)) return;
    final sysId = ref.read(activeSystemProvider)?.id ?? 'default';
    final prefs = ref.read(preferencesProvider);
    state = AsyncData(newestMissed);
    await prefs.setString(_prefKey, newestMissed.toUtc().toIso8601String());
    await PhoneSystemsController.registerSystemKey(prefs, sysId, _prefKey);
  }
}

/// Number of unseen missed calls shown on the Recent tab.
final Provider<int> missedCallsCountProvider = Provider<int>((ref) {
  final list = ref.watch(recentListProvider).value;
  if (list == null) return 0;
  final seenAsync = ref.watch(missedCallsSeenProvider);
  if (!seenAsync.hasValue) return 0;
  final seenAt = seenAsync.value;
  var count = 0;
  for (final item in list.items) {
    if (item.kind != RecentCallKind.missed) continue;
    if (seenAt == null || item.startedAt.isAfter(seenAt)) count++;
  }
  return count;
});

/// Full detail for one call id.
final recentDetailProvider = FutureProvider.family<RecentCallDetail, String>(
  (ref, callId) => ref.watch(recentRepositoryProvider).getCallDetail(callId),
);
