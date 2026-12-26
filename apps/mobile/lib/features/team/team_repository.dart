import 'dart:async';
import 'dart:convert';

import '../../app/providers.dart';
import '../../core/api/api_caller.dart';
import '../../core/api/generated/neopbx_api.g.dart';
import '../../core/phone_systems/connection.dart';
import '../../core/storage/stores.dart';
import '../dialpad/number_format.dart';
import 'team_models.dart';

/// The presence of every colleague, page by page, at most 2000.
Future<List<PresenceEntry>> loadAllPresence(NeoPbxApi api, {int pageSize = 200}) async {
  final out = <PresenceEntry>[];
  final seen = <String>{};
  var offset = 0;
  while (out.length < 2000) {
    final page = await api.listPresence(limit: pageSize, offset: offset);
    if (page.items.isEmpty) break;
    for (final item in page.items) {
      if (seen.add(item.extensionId)) out.add(item);
    }
    offset += page.items.length;
    if (offset >= page.total) break;
  }
  return out;
}

/// Loads colleagues, visible departments, favourites and the person's queues.
abstract interface class TeamRepository {
  Future<TeamSnapshot> load();

  Future<Set<String>> setFavourite(TeamColleague person, {required bool favourite});

  Future<AgentQueuesStatus> loadQueues();

  Future<AgentQueuesStatus> setQueueLogin(String queueId, {required bool loggedIn});

  Future<AgentQueuesStatus> setAgentState({bool? onBreak, bool? loggedIn});
}

/// Server-backed [TeamRepository].
class ServerTeamRepository implements TeamRepository {
  ServerTeamRepository({
    required this.connection,
    required this.preferences,
    required this.systemId,
    this.country,
    this.pageSize = 200,
  });

  final ServerConnection? connection;
  final PreferencesStore preferences;
  final String systemId;

  /// The phone system's country, null while it is not known.
  final Future<String?> Function()? country;
  final int pageSize;

  String? _webDeviceId;
  DeviceKeys? _cachedKeys;
  AgentQueuesStatus _queues = const AgentQueuesStatus();

  String get _prefsKey => 'favourites:$systemId';

  @override
  Future<TeamSnapshot> load() async {
    final conn = connection;
    if (conn == null) {
      return const TeamSnapshot(
        colleagues: [],
        departments: [],
        favouriteIds: {},
        favouritesStorage: FavouritesStorage.device,
      );
    }
    final api = conn.api;

    // Presence is required: if it fails, let the screen show error + retry.
    final presence = await loadAllPresence(api, pageSize: pageSize);

    // Auxiliary data loads independently so 403s on restricted routes never
    // block the directory.
    final statusNamesFuture = _loadStatusNames(api);
    final deptNamesFuture = _loadDepartmentNames(api, presence);
    final favouritesFuture = _loadFavourites(api);
    final countryFuture = this.country?.call();
    final phonebookFuture = _loadPhonebookNumbers(api, countryFuture);
    // Without an answer the queues stay as they were.
    final queuesFuture = loadQueues().catchError((Object _) => _queues);

    final statusNames = await statusNamesFuture;
    final deptNames = await deptNamesFuture;
    final (favouriteIds, storage) = await favouritesFuture;
    final phonebookByName = await phonebookFuture;
    final country = await countryFuture;
    final queues = await queuesFuture;

    // Only keep departments that actually belong to visible colleagues.
    final visibleDeptIds = <String>{
      for (final p in presence)
        if (p.departmentId.isNotEmpty) p.departmentId,
    };
    final departments = <TeamDepartment>[
      for (final id in visibleDeptIds)
        if ((deptNames[id] ?? '').isNotEmpty) TeamDepartment(id: id, name: deptNames[id]!),
    ]..sort((a, b) => a.name.toLowerCase().compareTo(b.name.toLowerCase()));

    final colleagues = <TeamColleague>[
      for (final p in presence)
        () {
          final displayName = p.name.trim().isNotEmpty ? p.name.trim() : p.number;
          final extra = _extraNumbersFor(displayName, p.number, phonebookByName, country);
          return TeamColleague(
            extensionId: p.extensionId,
            number: p.number,
            name: displayName,
            departmentId: p.departmentId,
            departmentName: deptNames[p.departmentId] ?? '',
            status: p.status,
            statusMessage: p.statusMessage.trim(),
            line: p.line,
            ringing: p.ringing,
            devicesOnline: p.devicesOnline,
            extraNumbers: extra,
          );
        }(),
    ]..sort((a, b) => a.name.toLowerCase().compareTo(b.name.toLowerCase()));

    return TeamSnapshot(
      colleagues: colleagues,
      departments: departments,
      favouriteIds: favouriteIds,
      favouritesStorage: storage,
      statusNames: statusNames,
      queues: queues,
      country: country,
    );
  }

  Future<CustomStatusNames> _loadStatusNames(NeoPbxApi api) async {
    try {
      final s = await api.getStatusSettings();
      return CustomStatusNames(custom1: s.custom1.trim(), custom2: s.custom2.trim());
    } on Object {
      return const CustomStatusNames();
    }
  }

  /// Resolves names ONLY for departments present on visible colleagues.
  /// Tries `/api/departments` first (for roles with `department.view`), then
  /// falls back to `/api/chat/people` (accessible to every signed-in user).
  Future<Map<String, String>> _loadDepartmentNames(NeoPbxApi api, List<PresenceEntry> presence) async {
    final visibleIds = {
      for (final p in presence)
        if (p.departmentId.isNotEmpty) p.departmentId,
    };
    if (visibleIds.isEmpty) return const {};

    final names = <String, String>{};
    try {
      final page = await api.listDepartments(limit: 200);
      for (final d in page.items) {
        if (visibleIds.contains(d.id) && d.name.trim().isNotEmpty) {
          names[d.id] = d.name.trim();
        }
      }
      if (names.length == visibleIds.length) return names;
    } on Object {
      // Plain users get 403 on /api/departments; fall back to /api/chat/people.
    }

    try {
      final byExt = {for (final p in presence) p.number: p.departmentId};
      final chatPeople = await api.listChatPeople(limit: 200);
      for (final person in chatPeople.items) {
        final deptId = byExt[person.extension];
        if (deptId == null || deptId.isEmpty || names.containsKey(deptId)) continue;
        final deptLabel = person.departments.split(',').first.trim();
        if (deptLabel.isNotEmpty) names[deptId] = deptLabel;
      }
    } on Object {
      // Best-effort department name resolution.
    }
    return names;
  }

  Future<(Set<String>, FavouritesStorage)> _loadFavourites(NeoPbxApi api) async {
    try {
      final profile = await api.getWebCallerProfile();
      _webDeviceId = profile.webDeviceId;
      if (_webDeviceId != null && _webDeviceId!.isNotEmpty) {
        final keys = await api.getDeviceKeys(id: _webDeviceId!);
        if (keys.canEdit) {
          _cachedKeys = keys;
          final ids = {
            for (final k in keys.keys)
              if (k.kind == 'blf' && k.extensionId != null && k.extensionId!.isNotEmpty) k.extensionId!,
          };
          return (ids, FavouritesStorage.server);
        }
      }
    } on Object {
      // Fall back to device storage when the account has no editable web device.
    }
    _cachedKeys = null;
    final local = await _readLocalFavourites();
    return (local, FavouritesStorage.device);
  }

  Future<Set<String>> _readLocalFavourites() async {
    final raw = await preferences.getString(_prefsKey);
    if (raw == null || raw.isEmpty) return {};
    try {
      final decoded = jsonDecode(raw);
      if (decoded is List) {
        return {
          for (final item in decoded)
            if (item is String && item.isNotEmpty) item,
        };
      }
    } on FormatException {
      // Ignore corrupt preference.
    }
    return {};
  }

  Future<void> _writeLocalFavourites(Set<String> ids) async {
    await preferences.setString(_prefsKey, jsonEncode(ids.toList()..sort()));
    await PhoneSystemsController.registerSystemKey(preferences, systemId, _prefsKey);
  }

  @override
  Future<Set<String>> setFavourite(TeamColleague person, {required bool favourite}) async {
    final conn = connection;
    final webId = _webDeviceId;
    if (conn != null && webId != null && webId.isNotEmpty && (_cachedKeys?.canEdit ?? false)) {
      // Read anew: the list is written whole, and the keys may have changed in
      // the console since.
      final current = await conn.api.getDeviceKeys(id: webId);
      final kept = <SetDeviceKeysBodyKeysItem>[
        for (final k in current.keys)
          if (!(k.kind == 'blf' && k.extensionId == person.extensionId))
            SetDeviceKeysBodyKeysItem(
              kind: k.kind,
              label: k.label,
              extensionId: k.extensionId,
              value: k.value,
              line: k.line,
            ),
      ];
      if (favourite) {
        if (current.maxKeys > 0 && kept.length >= current.maxKeys) {
          throw const ApiException(ApiFailure.refused, status: 422, code: 'device_keys_full');
        }
        kept.add(
          SetDeviceKeysBodyKeysItem(
            kind: 'blf',
            label: person.name,
            extensionId: person.extensionId,
            value: '',
            line: 1,
          ),
        );
      }
      final updated = await conn.api.setDeviceKeys(
        id: webId,
        body: SetDeviceKeysBody(keys: kept),
      );
      _cachedKeys = updated;
      return {
        for (final k in updated.keys)
          if (k.kind == 'blf' && k.extensionId != null && k.extensionId!.isNotEmpty) k.extensionId!,
      };
    }

    final local = await _readLocalFavourites();
    if (favourite) {
      local.add(person.extensionId);
    } else {
      local.remove(person.extensionId);
    }
    await _writeLocalFavourites(local);
    return local;
  }

  Future<Map<String, List<TeamNumber>>> _loadPhonebookNumbers(NeoPbxApi api, Future<String?>? countryFuture) async {
    final country = await countryFuture;
    final byName = <String, List<TeamNumber>>{};
    for (final scope in const ['company', 'personal']) {
      try {
        var offset = 0;
        while (offset < 2000) {
          final page = await api.listPhonebook(scope: scope, limit: pageSize, offset: offset);
          for (final entry in page.items) {
            final full = '${entry.firstName} ${entry.lastName}'.trim();
            final name = entry.displayName.trim().isNotEmpty ? entry.displayName.trim() : full;
            final key = name.toLowerCase();
            if (key.isEmpty || entry.numbers.isEmpty) continue;
            final list = byName.putIfAbsent(key, () => []);
            for (final n in entry.numbers) {
              if (n.kind == 'fax') continue;
              final dialable = normalizePastedNumber(n.number);
              if (dialable.isEmpty) continue;
              if (!list.any((existing) => sameNumber(existing.number, dialable, country: country))) {
                list.add(TeamNumber(number: dialable, label: n.kind));
              }
            }
          }
          offset += page.items.length;
          if (page.items.isEmpty || offset >= page.total) break;
        }
      } on Object {
        // Ignore 403 or missing phonebook access.
      }
    }
    return byName;
  }

  static List<TeamNumber> _extraNumbersFor(
    String name,
    String extension,
    Map<String, List<TeamNumber>> phonebookByName,
    String? country,
  ) {
    final matches = phonebookByName[name.trim().toLowerCase()];
    if (matches == null || matches.isEmpty) return const [];
    return [
      for (final m in matches)
        if (!sameNumber(m.number, extension, country: country)) m,
    ];
  }

  /// The person's queues, none without an extension or the right to them.
  /// Throws when the server gives no answer.
  @override
  Future<AgentQueuesStatus> loadQueues() async => _queues = await _readQueues();

  Future<AgentQueuesStatus> _readQueues() async {
    final conn = connection;
    if (conn == null) return const AgentQueuesStatus();
    final api = conn.api;
    try {
      final list = await api.listMyQueues(limit: 100);
      final agent = await api.getMyAgent();
      return AgentQueuesStatus(
        queues: [
          for (final q in list.items)
            AgentQueueItem(
              queueId: q.queueId,
              number: q.number,
              name: q.name,
              loggedIn: q.loggedIn,
              state: q.state,
              waiting: q.waiting,
            ),
        ],
        onBreak: agent.onBreak,
        breakStartedAt: agent.breakStartedAt == null ? null : DateTime.tryParse(agent.breakStartedAt!)?.toLocal(),
        loggedInQueues: agent.loggedInQueues,
        totalQueues: agent.queues,
      );
    } on ApiException catch (e) {
      if (e.code == 'queue_no_extension' || e.status == 403 || e.status == 404) {
        return const AgentQueuesStatus();
      }
      rethrow;
    }
  }

  /// The queues after a change the server took: read again, else as they were
  /// with the change.
  Future<AgentQueuesStatus> _queuesAfter({
    required AgentQueueItem Function(AgentQueueItem q) change,
    MyAgent? agent,
  }) async {
    try {
      return await loadQueues();
    } on Object {
      final queues = [for (final q in _queues.queues) change(q)];
      final since = agent == null ? _queues.breakStartedAt : DateTime.tryParse(agent.breakStartedAt ?? '')?.toLocal();
      return _queues = AgentQueuesStatus(
        queues: queues,
        onBreak: agent?.onBreak ?? _queues.onBreak,
        breakStartedAt: since,
        loggedInQueues: queues.where((q) => q.loggedIn).length,
        totalQueues: _queues.totalQueues,
      );
    }
  }

  @override
  Future<AgentQueuesStatus> setQueueLogin(String queueId, {required bool loggedIn}) async {
    final conn = connection;
    if (conn == null) throw const ApiException(ApiFailure.network, message: 'Not connected.');
    final saved = await conn.api.setMyQueue(
      id: queueId,
      body: SetMyQueueBody(loggedIn: loggedIn),
    );
    return _queuesAfter(
      change: (q) => q.queueId == queueId ? q.copyWith(loggedIn: saved.loggedIn, state: saved.state) : q,
    );
  }

  @override
  Future<AgentQueuesStatus> setAgentState({bool? onBreak, bool? loggedIn}) async {
    final conn = connection;
    if (conn == null) throw const ApiException(ApiFailure.network, message: 'Not connected.');
    final saved = await conn.api.setMyAgent(
      body: SetMyAgentBody(onBreak: onBreak, loggedIn: loggedIn),
    );
    return _queuesAfter(
      agent: saved,
      change: (q) {
        final inQueue = loggedIn ?? q.loggedIn;
        return q.copyWith(
          loggedIn: inQueue,
          state: !inQueue ? 'logged_out' : (saved.onBreak ? 'on_break' : 'available'),
        );
      },
    );
  }
}

/// Fake [TeamRepository] for tests and golden captures.
class FakeTeamRepository implements TeamRepository {
  FakeTeamRepository({required this.snapshot, this.loadError, this.favouriteError, this.queueError});

  factory FakeTeamRepository.empty() => FakeTeamRepository(
    snapshot: const TeamSnapshot(
      colleagues: [],
      departments: [],
      favouriteIds: {},
      favouritesStorage: FavouritesStorage.device,
    ),
  );

  /// Fernhill IT colleagues, two visible departments and two agent queues.
  factory FakeTeamRepository.sample({bool withQueues = true}) => FakeTeamRepository(
    snapshot: TeamSnapshot(
      colleagues: const [
        TeamColleague(
          extensionId: 'ext-201',
          number: '201',
          name: 'Jonas Weber',
          departmentId: 'dept-support',
          departmentName: 'Support',
          status: 'available',
          statusMessage: '',
          line: 'idle',
          ringing: false,
          devicesOnline: 1,
          extraNumbers: [TeamNumber(number: '+493023125201', label: 'mobile')],
        ),
        TeamColleague(
          extensionId: 'ext-202',
          number: '202',
          name: 'Lea Brandt',
          departmentId: 'dept-support',
          departmentName: 'Support',
          status: 'available',
          statusMessage: 'Back at 14:00',
          line: 'in_call',
          ringing: false,
          devicesOnline: 1,
        ),
        TeamColleague(
          extensionId: 'ext-300',
          number: '300',
          name: 'Mira Novak',
          departmentId: 'dept-sales',
          departmentName: 'Sales',
          status: 'available',
          statusMessage: '',
          line: 'idle',
          ringing: false,
          devicesOnline: 1,
        ),
        TeamColleague(
          extensionId: 'ext-301',
          number: '301',
          name: 'Ben Schulz',
          departmentId: 'dept-sales',
          departmentName: 'Sales',
          status: 'dnd',
          statusMessage: 'In a workshop',
          line: 'idle',
          ringing: false,
          devicesOnline: 1,
        ),
        TeamColleague(
          extensionId: 'ext-400',
          number: '400',
          name: 'Tomasz Zielinski',
          departmentId: 'dept-support',
          departmentName: 'Support',
          status: 'custom_1',
          statusMessage: '',
          line: 'idle',
          ringing: false,
          devicesOnline: 1,
        ),
      ],
      departments: const [
        TeamDepartment(id: 'dept-sales', name: 'Sales'),
        TeamDepartment(id: 'dept-support', name: 'Support'),
      ],
      favouriteIds: const {'ext-201', 'ext-202'},
      favouritesStorage: FavouritesStorage.server,
      statusNames: const CustomStatusNames(custom1: 'Lunch', custom2: 'Business trip'),
      queues: withQueues
          ? const AgentQueuesStatus(
              queues: [
                AgentQueueItem(
                  queueId: 'q-support',
                  number: '600',
                  name: 'Support',
                  loggedIn: true,
                  state: 'available',
                  waiting: 2,
                ),
                AgentQueueItem(
                  queueId: 'q-sales',
                  number: '610',
                  name: 'Sales',
                  loggedIn: false,
                  state: 'logged_out',
                  waiting: 0,
                ),
              ],
              onBreak: false,
              loggedInQueues: 1,
              totalQueues: 2,
            )
          : const AgentQueuesStatus(),
    ),
  );

  TeamSnapshot snapshot;
  Object? loadError;
  Object? favouriteError;
  Object? queueError;

  @override
  Future<TeamSnapshot> load() async {
    if (loadError != null) throw loadError!;
    return snapshot;
  }

  @override
  Future<Set<String>> setFavourite(TeamColleague person, {required bool favourite}) async {
    if (favouriteError != null) throw favouriteError!;
    final next = {...snapshot.favouriteIds};
    if (favourite) {
      next.add(person.extensionId);
    } else {
      next.remove(person.extensionId);
    }
    snapshot = snapshot.copyWith(favouriteIds: next);
    return next;
  }

  @override
  Future<AgentQueuesStatus> loadQueues() async => snapshot.queues;

  @override
  Future<AgentQueuesStatus> setQueueLogin(String queueId, {required bool loggedIn}) async {
    if (queueError != null) throw queueError!;
    final updated = [
      for (final q in snapshot.queues.queues)
        if (q.queueId == queueId)
          q.copyWith(
            loggedIn: loggedIn,
            state: loggedIn ? (snapshot.queues.onBreak ? 'on_break' : 'available') : 'logged_out',
          )
        else
          q,
    ];
    final next = AgentQueuesStatus(
      queues: updated,
      onBreak: snapshot.queues.onBreak,
      breakStartedAt: snapshot.queues.breakStartedAt,
      loggedInQueues: updated.where((q) => q.loggedIn).length,
      totalQueues: updated.length,
    );
    snapshot = snapshot.copyWith(queues: next);
    return next;
  }

  @override
  Future<AgentQueuesStatus> setAgentState({bool? onBreak, bool? loggedIn}) async {
    if (queueError != null) throw queueError!;
    final nextBreak = onBreak ?? snapshot.queues.onBreak;
    final updated = [
      for (final q in snapshot.queues.queues)
        () {
          final nextIn = loggedIn ?? q.loggedIn;
          final nextState = !nextIn ? 'logged_out' : (nextBreak ? 'on_break' : 'available');
          return q.copyWith(loggedIn: nextIn, state: nextState);
        }(),
    ];
    final next = AgentQueuesStatus(
      queues: updated,
      onBreak: nextBreak,
      breakStartedAt: nextBreak ? (snapshot.queues.breakStartedAt ?? DateTime(2026, 12, 7, 10, 0)) : null,
      loggedInQueues: updated.where((q) => q.loggedIn).length,
      totalQueues: updated.length,
    );
    snapshot = snapshot.copyWith(queues: next);
    return next;
  }
}
