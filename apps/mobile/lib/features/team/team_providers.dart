import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../app/providers.dart';
import '../../core/events/live_events.dart';
import '../calls/call_providers.dart';
import '../dialpad/number_format.dart';
import 'team_models.dart';
import 'team_repository.dart';

/// Starts a video call to [target]. Defaults to delegating to
/// [callStarterProvider] so the video workstream can plug in without editing
/// the Team screens.
abstract interface class VideoCallStarter {
  Future<void> startVideo(String target);
}

class _DefaultVideoCallStarter implements VideoCallStarter {
  const _DefaultVideoCallStarter(this._calls);

  final CallStarter _calls;

  @override
  Future<void> startVideo(String target) => _calls.call(target);
}

final Provider<VideoCallStarter> videoCallStarterProvider = Provider<VideoCallStarter>(
  (ref) => _DefaultVideoCallStarter(ref.watch(callStarterProvider)),
);

/// Repository loading colleagues, departments, favourites and agent queues.
final Provider<TeamRepository> teamRepositoryProvider = Provider<TeamRepository>((ref) {
  final system = ref.watch(activeSystemProvider);
  final connection = (system == null || !system.signedIn) ? null : ref.watch(connectionProvider(system.id)).value;
  final prefs = ref.watch(preferencesProvider);
  final systemId = system?.id ?? 'default';
  return ServerTeamRepository(
    connection: connection,
    preferences: prefs,
    systemId: systemId,
    country: () => ref.read(systemCountryProvider.future),
  );
});

/// UI state of the Team tab.
@immutable
class TeamState {
  const TeamState({
    required this.snapshot,
    this.query = '',
    this.selectedDepartmentId,
    this.favouritesOnly = false,
    this.selectedExtensionId,
    this.queueBusy = false,
    this.notice,
  });

  final TeamSnapshot snapshot;
  final String query;
  final String? selectedDepartmentId;
  final bool favouritesOnly;
  final String? selectedExtensionId;
  final bool queueBusy;
  final String? notice;

  List<TeamColleague> get filteredColleagues {
    final q = query.trim().toLowerCase();
    final qDigits = canonicalNumber(q, country: snapshot.country);
    return [
      for (final c in snapshot.colleagues)
        if ((!favouritesOnly || snapshot.favouriteIds.contains(c.extensionId)) &&
            (selectedDepartmentId == null || c.departmentId == selectedDepartmentId) &&
            (q.isEmpty || _matches(c, q, qDigits, snapshot.country)))
          c,
    ];
  }

  List<TeamColleague> get favourites => [
    for (final c in filteredColleagues)
      if (snapshot.favouriteIds.contains(c.extensionId)) c,
  ];

  List<TeamColleague> get others => [
    for (final c in filteredColleagues)
      if (!snapshot.favouriteIds.contains(c.extensionId)) c,
  ];

  TeamColleague? byId(String id) => snapshot.colleagues.where((c) => c.extensionId == id).firstOrNull;

  static bool _matches(TeamColleague c, String lower, String digits, String? country) {
    if (c.name.toLowerCase().contains(lower)) return true;
    if (c.departmentName.toLowerCase().contains(lower)) return true;
    if (c.number.toLowerCase().contains(lower)) return true;
    if (digits.isNotEmpty && canonicalNumber(c.number, country: country).contains(digits)) return true;
    for (final n in c.extraNumbers) {
      if (n.number.toLowerCase().contains(lower)) return true;
      if (digits.isNotEmpty && canonicalNumber(n.number, country: country).contains(digits)) return true;
    }
    return false;
  }

  TeamState copyWith({
    TeamSnapshot? snapshot,
    String? query,
    String? selectedDepartmentId,
    bool clearDepartment = false,
    bool? favouritesOnly,
    String? selectedExtensionId,
    bool clearSelected = false,
    bool? queueBusy,
    String? notice,
    bool clearNotice = false,
  }) => TeamState(
    snapshot: snapshot ?? this.snapshot,
    query: query ?? this.query,
    selectedDepartmentId: clearDepartment ? null : (selectedDepartmentId ?? this.selectedDepartmentId),
    favouritesOnly: favouritesOnly ?? this.favouritesOnly,
    selectedExtensionId: clearSelected ? null : (selectedExtensionId ?? this.selectedExtensionId),
    queueBusy: queueBusy ?? this.queueBusy,
    notice: clearNotice ? null : (notice ?? this.notice),
  );
}

final AsyncNotifierProvider<TeamController, TeamState> teamProvider = AsyncNotifierProvider<TeamController, TeamState>(
  TeamController.new,
);

class TeamController extends AsyncNotifier<TeamState> {
  /// Extensions with events that a reload did not list (hidden in the
  /// phonebook): their next events load nothing again.
  final Set<String> _unlisted = {};

  @override
  Future<TeamState> build() async {
    final repo = ref.watch(teamRepositoryProvider);
    ref.watch(activeSystemProvider.select((s) => s?.id));

    ref.listen(liveEventMessagesProvider, (prev, next) {
      final msg = next.value;
      if (msg == null) return;
      _onLiveMessage(msg);
    });

    _unlisted.clear();
    final snapshot = await repo.load();
    return TeamState(snapshot: snapshot);
  }

  void _onLiveMessage(LiveMessage msg) {
    if (msg.type == 'extension.presence') {
      final ext = msg.member('extension');
      final id = ext?['id'];
      final liveState = ext?['state'];
      final reg = ext?['registered_devices'];
      if (id is String && liveState is String) {
        final status = ext?['status'];
        final message = ext?['status_message'];
        _applyLivePresence(
          extensionId: id,
          liveState: liveState,
          devicesOnline: reg is int ? reg : null,
          status: status is String && status.isNotEmpty ? status : null,
          statusMessage: message is String ? message : null,
        );
      }
      return;
    }
    if (msg.type == 'queue.changed') {
      unawaited(_refreshQueues());
      return;
    }
    if (msg.type == LiveMessage.resync) _unlisted.clear();
    if (msg.type == LiveMessage.resync || (msg.type == 'pbx.link' && msg.member('link')?['connected'] == true)) {
      unawaited(refresh());
    }
  }

  void _applyLivePresence({
    required String extensionId,
    required String liveState,
    int? devicesOnline,
    String? status,
    String? statusMessage,
  }) {
    final current = state.value;
    if (current == null) return;
    final line = liveState == 'on_call' ? 'in_call' : liveState;
    final ringing = liveState == 'ringing';
    var matched = false;
    final updated = [
      for (final c in current.snapshot.colleagues)
        if (c.extensionId == extensionId)
          () {
            matched = true;
            return c.copyWith(
              line: line,
              ringing: ringing,
              devicesOnline: devicesOnline ?? c.devicesOnline,
              status: status ?? c.status,
              statusMessage: statusMessage ?? c.statusMessage,
            );
          }()
        else
          c,
    ];
    if (!matched) {
      if (_unlisted.add(extensionId)) unawaited(refresh());
      return;
    }
    state = AsyncData(current.copyWith(snapshot: current.snapshot.copyWith(colleagues: updated)));
  }

  Future<void> _refreshQueues() async {
    final current = state.value;
    if (current == null) return;
    try {
      final queues = await ref.read(teamRepositoryProvider).loadQueues();
      final latest = state.value ?? current;
      state = AsyncData(latest.copyWith(snapshot: latest.snapshot.copyWith(queues: queues)));
    } on Object {
      // Keep existing queue display if background refresh fails.
    }
  }

  Future<void> refresh() async {
    final previous = state.value;
    try {
      final snapshot = await ref.read(teamRepositoryProvider).load();
      state = AsyncData(
        TeamState(
          snapshot: snapshot,
          query: previous?.query ?? '',
          selectedDepartmentId: previous?.selectedDepartmentId,
          favouritesOnly: previous?.favouritesOnly ?? false,
          selectedExtensionId: previous?.selectedExtensionId,
        ),
      );
    } on Object catch (err, stack) {
      if (previous == null) state = AsyncError(err, stack);
    }
  }

  void setQuery(String query) {
    final current = state.value;
    if (current == null) return;
    state = AsyncData(current.copyWith(query: query, clearNotice: true));
  }

  void setDepartment(String? departmentId) {
    final current = state.value;
    if (current == null) return;
    state = AsyncData(
      departmentId == null
          ? current.copyWith(clearDepartment: true, clearNotice: true)
          : current.copyWith(selectedDepartmentId: departmentId, clearNotice: true),
    );
  }

  void toggleFavouritesOnly() {
    final current = state.value;
    if (current == null) return;
    state = AsyncData(current.copyWith(favouritesOnly: !current.favouritesOnly, clearNotice: true));
  }

  void selectColleague(String? extensionId) {
    final current = state.value;
    if (current == null) return;
    state = AsyncData(
      extensionId == null ? current.copyWith(clearSelected: true) : current.copyWith(selectedExtensionId: extensionId),
    );
  }

  /// Toggles favourite state on the server (or device fallback) with optimistic
  /// UI and rollback on error. Returns true on success.
  Future<bool> toggleFavourite(TeamColleague person, {required String errorMessage}) async {
    final current = state.value;
    if (current == null) return false;
    final wasFav = current.snapshot.favouriteIds.contains(person.extensionId);
    final optimistic = {...current.snapshot.favouriteIds};
    if (wasFav) {
      optimistic.remove(person.extensionId);
    } else {
      optimistic.add(person.extensionId);
    }
    state = AsyncData(
      current.copyWith(snapshot: current.snapshot.copyWith(favouriteIds: optimistic), clearNotice: true),
    );
    try {
      final saved = await ref.read(teamRepositoryProvider).setFavourite(person, favourite: !wasFav);
      final latest = state.value ?? current;
      state = AsyncData(latest.copyWith(snapshot: latest.snapshot.copyWith(favouriteIds: saved)));
      return true;
    } on Object {
      final latest = state.value ?? current;
      state = AsyncData(
        latest.copyWith(
          snapshot: latest.snapshot.copyWith(favouriteIds: current.snapshot.favouriteIds),
          notice: errorMessage,
        ),
      );
      return false;
    }
  }

  Future<void> setQueueLogin(String queueId, {required bool loggedIn, required String errorMessage}) async {
    final current = state.value;
    if (current == null || current.queueBusy) return;
    state = AsyncData(current.copyWith(queueBusy: true, clearNotice: true));
    try {
      final queues = await ref.read(teamRepositoryProvider).setQueueLogin(queueId, loggedIn: loggedIn);
      final latest = state.value ?? current;
      state = AsyncData(latest.copyWith(snapshot: latest.snapshot.copyWith(queues: queues), queueBusy: false));
    } on Object {
      final latest = state.value ?? current;
      state = AsyncData(latest.copyWith(queueBusy: false, notice: errorMessage));
    }
  }

  Future<void> setAgentState({bool? onBreak, bool? loggedIn, required String errorMessage}) async {
    final current = state.value;
    if (current == null || current.queueBusy) return;
    state = AsyncData(current.copyWith(queueBusy: true, clearNotice: true));
    try {
      final queues = await ref.read(teamRepositoryProvider).setAgentState(onBreak: onBreak, loggedIn: loggedIn);
      final latest = state.value ?? current;
      state = AsyncData(latest.copyWith(snapshot: latest.snapshot.copyWith(queues: queues), queueBusy: false));
    } on Object {
      final latest = state.value ?? current;
      state = AsyncData(latest.copyWith(queueBusy: false, notice: errorMessage));
    }
  }
}
