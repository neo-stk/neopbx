import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../app/providers.dart';
import '../../core/api/api_caller.dart';
import '../../core/api/generated/neopbx_api.g.dart' hide Provider;
import '../../core/events/live_events.dart';
import '../../core/phone_systems/connection.dart';
import '../../design/widgets/avatar.dart';

/// The five server-defined status ids in server order (docs/forwarding.md).
const statusIds = ['available', 'away', 'dnd', 'custom_1', 'custom_2'];

/// Maximum length accepted by the server for a status message.
const statusMessageMaxLength = 120;

/// Injectable clock for timed status calculations and tests.
final statusClockProvider = Provider<DateTime Function()>((ref) => DateTime.now);

/// A status the person can set, as the server defines it.
@immutable
class StatusChoice {
  const StatusChoice({required this.id, required this.kind, this.customName, this.profile});

  /// One of `available`, `away`, `dnd`, `custom_1`, `custom_2`.
  final String id;
  final PresenceKind kind;

  /// Custom name configured for `custom_1` or `custom_2`, when non-empty.
  final String? customName;

  /// What this status does to incoming calls, when loaded from forwarding.
  final StatusProfile? profile;

  @override
  bool operator ==(Object other) =>
      other is StatusChoice && other.id == id && other.kind == kind && other.customName == customName;

  @override
  int get hashCode => Object.hash(id, kind, customName);
}

/// A call forward that is on: which calls (`all`, `no_answer`, `busy`) and the number they go to.
typedef ActiveForward = ({String forwardCase, String number});

List<ActiveForward> _activeForwards(CallForwards? f) => [
  if (f != null)
    for (final (name, x) in [('all', f.all), ('no_answer', f.noAnswer), ('busy', f.busy)])
      if (x.enabled) (forwardCase: name, number: x.number),
];

/// The person's current status and the server's status definitions.
@immutable
class MyStatusSnapshot {
  const MyStatusSnapshot({
    required this.extensionId,
    required this.number,
    required this.name,
    required this.status,
    required this.message,
    required this.until,
    required this.revertTo,
    required this.onCall,
    required this.names,
    required this.choices,
    this.forwards = const [],
    this.hasExtension = true,
  });

  /// Snapshot when the signed-in account has no extension or no active system.
  const MyStatusSnapshot.noExtension()
    : extensionId = '',
      number = '',
      name = '',
      status = 'available',
      message = '',
      until = null,
      revertTo = '',
      onCall = false,
      names = const StatusNames(custom1: '', custom2: ''),
      choices = const [],
      forwards = const [],
      hasExtension = false;

  factory MyStatusSnapshot.fromApi(
    ExtensionStatus ext, {
    List<StatusProfile> profiles = const [],
    List<ActiveForward> forwards = const [],
  }) {
    final byId = {for (final p in profiles) p.status: p};
    final choices = [
      for (final id in statusIds)
        StatusChoice(
          id: id,
          kind: _presenceKindFor(id, byId[id]),
          customName: switch (id) {
            'custom_1' when ext.names.custom1.trim().isNotEmpty => ext.names.custom1.trim(),
            'custom_2' when ext.names.custom2.trim().isNotEmpty => ext.names.custom2.trim(),
            _ => null,
          },
          profile: byId[id],
        ),
    ];
    return MyStatusSnapshot(
      extensionId: ext.extensionId,
      number: ext.number,
      name: ext.name,
      status: ext.status,
      message: ext.message,
      until: ext.until == null || ext.until!.isEmpty ? null : DateTime.tryParse(ext.until!),
      revertTo: ext.revertTo,
      onCall: ext.onCall,
      names: ext.names,
      choices: List.unmodifiable(choices),
      forwards: forwards,
    );
  }

  final String extensionId;
  final String number;
  final String name;
  final String status;
  final String message;
  final DateTime? until;
  final String revertTo;
  final bool onCall;
  final StatusNames names;
  final List<StatusChoice> choices;

  /// The call forwards that are on, whatever the status is.
  final List<ActiveForward> forwards;
  final bool hasExtension;

  bool get isTemporary => until != null;

  bool get isDefault => status == 'available' && message.isEmpty && until == null;

  StatusChoice? choiceOf(String id) => choices.where((c) => c.id == id).firstOrNull;

  PresenceKind get currentKind => choiceOf(status)?.kind ?? _presenceKindFor(status, null);

  MyStatusSnapshot copyWith({
    String? status,
    String? message,
    DateTime? until,
    bool clearUntil = false,
    String? revertTo,
    bool? onCall,
    StatusNames? names,
    List<StatusChoice>? choices,
    List<ActiveForward>? forwards,
  }) => MyStatusSnapshot(
    extensionId: extensionId,
    number: number,
    name: name,
    status: status ?? this.status,
    message: message ?? this.message,
    until: clearUntil ? null : (until ?? this.until),
    revertTo: revertTo ?? this.revertTo,
    onCall: onCall ?? this.onCall,
    names: names ?? this.names,
    choices: choices ?? this.choices,
    forwards: forwards ?? this.forwards,
    hasExtension: hasExtension,
  );
}

PresenceKind _presenceKindFor(String id, StatusProfile? profile) => switch (id) {
  'available' => PresenceKind.available,
  'dnd' => PresenceKind.doNotDisturb,
  'away' => PresenceKind.away,
  _ when profile != null && !profile.ringDevices => PresenceKind.doNotDisturb,
  _ => PresenceKind.away,
};

/// A status change sent to the server.
@immutable
class StatusUpdateRequest {
  const StatusUpdateRequest({required this.status, this.message = '', this.durationSeconds, this.until, this.revertTo})
    : assert(durationSeconds == null || until == null, 'Pass either durationSeconds or until, not both.');

  final String status;
  final String message;
  final int? durationSeconds;
  final DateTime? until;
  final String? revertTo;

  SetExtensionStatusBody toBody() {
    final timed = durationSeconds != null || until != null;
    return SetExtensionStatusBody(
      status: status,
      message: message.trim(),
      durationSeconds: durationSeconds,
      until: until?.toUtc().toIso8601String(),
      revertTo: timed && revertTo != null && revertTo!.isNotEmpty ? revertTo : null,
    );
  }
}

/// The person's status on the active phone system.
abstract interface class StatusRepository {
  Future<MyStatusSnapshot> load();
  Future<MyStatusSnapshot> setStatus(StatusUpdateRequest request);
  Future<MyStatusSnapshot> clearStatus();

  /// Switches off the call forward [forwardCase]; its number stays for the next time.
  Future<MyStatusSnapshot> turnOffForward(String forwardCase);
  Stream<MyStatusSnapshot> watch();
  void dispose();
}

/// Server-backed [StatusRepository] using `/api/me/status`,
/// `/api/extensions/{id}/forwarding`, `PUT /api/extensions/{id}/status` and
/// `/ws/console-events`.
class ServerStatusRepository implements StatusRepository {
  ServerStatusRepository({
    required this.getConnection,
    DateTime Function()? now,
    this.onSignedOut,
    this.signedIn = false,
  }) : _now = now ?? DateTime.now;

  final Future<ServerConnection?> Function() getConnection;
  final DateTime Function() _now;

  /// The phone system is signed in: without a connection it is out of reach, not without an extension.
  final bool signedIn;

  /// The live connection says the session ended: with that connection's
  /// session, so only it is signed out.
  final void Function(String? sessionId)? onSignedOut;
  String? _liveSessionId;

  final _updates = StreamController<MyStatusSnapshot>.broadcast();
  LiveEventLease? _liveLease;
  StreamSubscription<LiveMessage>? _socketSub;
  StreamSubscription<LiveConnection>? _stateSub;
  Timer? _expiryTimer;
  String? _extensionId;
  List<StatusProfile> _profiles = const [];
  List<ActiveForward> _forwards = const [];
  bool _watching = false;
  bool _disposed = false;

  @override
  Future<MyStatusSnapshot> load() async {
    final conn = await getConnection();
    if (conn == null && signedIn) throw const ApiException(ApiFailure.network);
    if (conn == null) {
      _extensionId = null;
      _profiles = const [];
      _forwards = const [];
      _cancelExpiry();
      return const MyStatusSnapshot.noExtension();
    }
    final ExtensionStatus ext;
    try {
      ext = await conn.api.getMyStatus();
    } on ApiException catch (e) {
      if (e.status == 404 && e.code == 'no_extension') {
        _extensionId = null;
        _profiles = const [];
        _forwards = const [];
        _cancelExpiry();
        return const MyStatusSnapshot.noExtension();
      }
      rethrow;
    }
    _extensionId = ext.extensionId;
    _profiles = await _loadProfiles(conn, ext.extensionId);
    final snapshot = MyStatusSnapshot.fromApi(ext, profiles: _profiles, forwards: _forwards);
    _scheduleExpiry(snapshot.until);
    return snapshot;
  }

  Future<List<StatusProfile>> _loadProfiles(ServerConnection conn, String extensionId) async {
    try {
      final forwarding = await conn.api.getForwarding(id: extensionId);
      _forwards = _activeForwards(forwarding.forwards);
      return forwarding.profiles;
    } on Object {
      // The status stays usable when the profiles cannot be read: refused, or an answer of an older
      // server without what this app expects.
      return _profiles;
    }
  }

  @override
  Future<MyStatusSnapshot> setStatus(StatusUpdateRequest request) async {
    final conn = await getConnection();
    if (conn == null) throw const ApiException(ApiFailure.network);
    var id = _extensionId;
    if (id == null || id.isEmpty) {
      final loaded = await load();
      if (!loaded.hasExtension) {
        throw const ApiException(ApiFailure.refused, status: 404, code: 'no_extension');
      }
      id = loaded.extensionId;
    }
    final updated = await conn.api.setExtensionStatus(id: id, body: request.toBody());
    final snapshot = MyStatusSnapshot.fromApi(updated, profiles: _profiles, forwards: _forwards);
    _scheduleExpiry(snapshot.until);
    if (!_updates.isClosed) _updates.add(snapshot);
    return snapshot;
  }

  @override
  Future<MyStatusSnapshot> clearStatus() => setStatus(const StatusUpdateRequest(status: 'available'));

  @override
  Future<MyStatusSnapshot> turnOffForward(String forwardCase) async {
    final conn = await getConnection();
    final id = _extensionId;
    if (conn == null || id == null) throw const ApiException(ApiFailure.network);
    await conn.api.setCallForward(id: id, caseValue: forwardCase, body: const SetCallForwardBody(enabled: false));
    final snapshot = await load();
    if (!_updates.isClosed) _updates.add(snapshot);
    return snapshot;
  }

  @override
  Stream<MyStatusSnapshot> watch() {
    if (!_watching && !_disposed) {
      _watching = true;
      unawaited(_startSocket());
    }
    return _updates.stream;
  }

  Future<void> _startSocket() async {
    final ServerConnection? conn;
    try {
      conn = await getConnection();
    } on Object {
      return;
    }
    if (conn == null || _disposed) return;
    final socket = conn.liveEvents();
    _socketSub = socket.messages.listen(_onLiveMessage);
    _stateSub = socket.states.listen(_onLiveState);
    _liveLease = conn.acquireLiveEvents();
    _liveSessionId = conn.appSessionId;
    _onLiveState(socket.state);
  }

  void _onLiveState(LiveConnection state) {
    if (_disposed || state.status != LiveStatus.signedOut) return;
    _cancelExpiry();
    _extensionId = null;
    onSignedOut?.call(_liveSessionId);
  }

  void _onLiveMessage(LiveMessage message) {
    if (_disposed) return;
    if (message.type == LiveMessage.resync) {
      unawaited(_reloadQuietly());
      return;
    }
    if (message.type == 'extension.status' ||
        message.type == 'extension.forwarding' ||
        message.type == 'extension.presence' ||
        message.type == 'extension_status_changed' ||
        message.type == 'extension.status_changed') {
      final ext =
          message.member('status') ??
          message.member('extension') ??
          message.member('forwarding') ??
          message.member('data');
      final id = ext?['id']?.toString() ?? ext?['extension_id']?.toString() ?? message.raw['extension_id']?.toString();
      if (id == null || _extensionId == null || id == _extensionId) {
        unawaited(_reloadQuietly());
      }
    }
  }

  void _scheduleExpiry(DateTime? until) {
    _cancelExpiry();
    if (until == null || _disposed) return;
    final wait = until.difference(_now()) + const Duration(milliseconds: 250);
    final delay = wait.isNegative ? const Duration(milliseconds: 100) : wait;
    _expiryTimer = Timer(delay, () => unawaited(_reloadQuietly()));
  }

  void _cancelExpiry() {
    _expiryTimer?.cancel();
    _expiryTimer = null;
  }

  Future<void> _reloadQuietly() async {
    if (_disposed) return;
    try {
      final snapshot = await load();
      if (!_disposed && !_updates.isClosed) _updates.add(snapshot);
    } on Object {
      // Next live event or manual refresh will catch up.
    }
  }

  @override
  void dispose() {
    _disposed = true;
    _cancelExpiry();
    unawaited(_socketSub?.cancel());
    _socketSub = null;
    unawaited(_stateSub?.cancel());
    _stateSub = null;
    unawaited(_liveLease?.release());
    _liveLease = null;
    unawaited(_updates.close());
  }
}

/// In-memory fake [StatusRepository] for widget tests and offline demos.
class FakeStatusRepository implements StatusRepository {
  FakeStatusRepository({MyStatusSnapshot? initial, DateTime Function()? now, this.loadError, this.saveError})
    : _now = now ?? DateTime.now,
      _current = initial ?? defaultSnapshot();

  static const _emptyRule = ForwardRule();
  static const _emptyRules = ForwardRules(noAnswer: _emptyRule, busy: _emptyRule, unregistered: _emptyRule);

  static List<StatusProfile> defaultProfiles() => const [
    StatusProfile(
      status: 'available',
      noAnswerSeconds: 25,
      ringDevices: true,
      ringMobile: false,
      acceptMultipleCalls: true,
      push: true,
      ignoreRingGroupCalls: false,
      queues: 'keep',
      forward: _emptyRules,
    ),
    StatusProfile(
      status: 'away',
      noAnswerSeconds: 15,
      ringDevices: true,
      ringMobile: true,
      acceptMultipleCalls: true,
      push: true,
      ignoreRingGroupCalls: false,
      queues: 'keep',
      forward: _emptyRules,
    ),
    StatusProfile(
      status: 'dnd',
      noAnswerSeconds: 0,
      ringDevices: false,
      ringMobile: false,
      acceptMultipleCalls: false,
      push: false,
      ignoreRingGroupCalls: true,
      queues: 'log_out',
      forward: _emptyRules,
    ),
    StatusProfile(
      status: 'custom_1',
      noAnswerSeconds: 0,
      ringDevices: false,
      ringMobile: false,
      acceptMultipleCalls: false,
      push: false,
      ignoreRingGroupCalls: true,
      queues: 'keep',
      forward: _emptyRules,
    ),
    StatusProfile(
      status: 'custom_2',
      noAnswerSeconds: 20,
      ringDevices: true,
      ringMobile: true,
      acceptMultipleCalls: true,
      push: true,
      ignoreRingGroupCalls: false,
      queues: 'keep',
      forward: _emptyRules,
    ),
  ];

  static MyStatusSnapshot defaultSnapshot({
    String status = 'available',
    String message = '',
    DateTime? until,
    String revertTo = '',
    StatusNames names = const StatusNames(custom1: '', custom2: ''),
    bool hasExtension = true,
  }) {
    if (!hasExtension) return const MyStatusSnapshot.noExtension();
    return MyStatusSnapshot.fromApi(
      ExtensionStatus(
        extensionId: '200',
        number: '200',
        name: 'Clara Fernhill',
        departmentId: '1',
        status: status,
        message: message,
        until: until?.toUtc().toIso8601String(),
        revertTo: revertTo,
        onCall: false,
        names: names,
      ),
      profiles: defaultProfiles(),
    );
  }

  final DateTime Function() _now;
  final _updates = StreamController<MyStatusSnapshot>.broadcast();
  MyStatusSnapshot _current;

  ApiException? loadError;
  ApiException? saveError;
  final List<StatusUpdateRequest> recordedSets = [];

  MyStatusSnapshot get snapshot => _current;

  @override
  Future<MyStatusSnapshot> load() async {
    if (loadError != null) throw loadError!;
    return _current;
  }

  @override
  Future<MyStatusSnapshot> setStatus(StatusUpdateRequest request) async {
    recordedSets.add(request);
    if (saveError != null) throw saveError!;
    if (!_current.hasExtension) {
      throw const ApiException(ApiFailure.refused, status: 404, code: 'no_extension');
    }
    final trimmed = request.message.trim();
    if (trimmed.length > statusMessageMaxLength) {
      throw const ApiException(
        ApiFailure.refused,
        status: 400,
        code: 'status_message_invalid',
        message: 'Status text can have at most 120 characters.',
      );
    }
    final DateTime? until;
    if (request.until != null) {
      until = request.until;
    } else if (request.durationSeconds != null) {
      if (request.durationSeconds! < 60) {
        throw const ApiException(
          ApiFailure.refused,
          status: 400,
          code: 'status_until_invalid',
          message: 'End time must be in the future.',
        );
      }
      until = _now().add(Duration(seconds: request.durationSeconds!));
    } else {
      until = null;
    }
    _current = _current.copyWith(
      status: request.status,
      message: trimmed,
      until: until,
      clearUntil: until == null,
      revertTo: until == null ? '' : (request.revertTo ?? 'available'),
    );
    if (!_updates.isClosed) _updates.add(_current);
    return _current;
  }

  @override
  Future<MyStatusSnapshot> clearStatus() => setStatus(const StatusUpdateRequest(status: 'available'));

  @override
  Future<MyStatusSnapshot> turnOffForward(String forwardCase) async {
    if (saveError != null) throw saveError!;
    _current = _current.copyWith(forwards: [..._current.forwards.where((f) => f.forwardCase != forwardCase)]);
    if (!_updates.isClosed) _updates.add(_current);
    return _current;
  }

  /// Simulates a status change from another device, dial code or expiry.
  void emitExternalChange(MyStatusSnapshot next) {
    _current = next;
    if (!_updates.isClosed) _updates.add(next);
  }

  @override
  Stream<MyStatusSnapshot> watch() => _updates.stream;

  @override
  void dispose() {
    unawaited(_updates.close());
  }
}

final statusRepositoryProvider = Provider<StatusRepository>((ref) {
  // Rebuild when the active system or its sign-in state changes so live
  // sockets and caches stay bound to the current phone system.
  final active = ref.watch(activeSystemProvider.select((s) => (s?.id, s?.signedIn)));
  final systemId = (active.$1 != null && active.$2 == true) ? active.$1 : null;
  // Watched: another sign-in has another connection, and its live messages
  final connection = systemId == null
      ? Future<ServerConnection?>.value()
      : ref.watch(connectionProvider(systemId).future);
  final repo = ServerStatusRepository(
    getConnection: () => connection,
    signedIn: systemId != null,
    now: ref.watch(statusClockProvider),
    onSignedOut: systemId == null
        ? null
        : (sessionId) => unawaited(
            ref
                .read(phoneSystemsProvider.notifier)
                .markSignedOut(systemId, session: sessionId == null ? null : (sessionId: sessionId, keyId: '')),
          ),
  );
  ref.onDispose(repo.dispose);
  return repo;
});

/// The person's status, choices and live updates on the active phone system.
final myStatusProvider = AsyncNotifierProvider<MyStatusController, MyStatusSnapshot>(MyStatusController.new);

class MyStatusController extends AsyncNotifier<MyStatusSnapshot> {
  StreamSubscription<MyStatusSnapshot>? _subscription;

  @override
  Future<MyStatusSnapshot> build() async {
    final repo = ref.watch(statusRepositoryProvider);
    unawaited(_subscription?.cancel());
    _subscription = repo.watch().listen((next) {
      state = AsyncData(next);
    });
    ref.onDispose(() {
      unawaited(_subscription?.cancel());
      _subscription = null;
    });
    return repo.load();
  }

  Future<void> refresh() async {
    final repo = ref.read(statusRepositoryProvider);
    state = const AsyncLoading();
    state = await AsyncValue.guard(repo.load);
  }

  Future<MyStatusSnapshot> setStatus(StatusUpdateRequest request) async {
    final updated = await ref.read(statusRepositoryProvider).setStatus(request);
    state = AsyncData(updated);
    return updated;
  }

  Future<MyStatusSnapshot> clearStatus() async {
    final updated = await ref.read(statusRepositoryProvider).clearStatus();
    state = AsyncData(updated);
    return updated;
  }

  Future<void> turnOffForward(String forwardCase) async {
    state = AsyncData(await ref.read(statusRepositoryProvider).turnOffForward(forwardCase));
  }

  Future<void> set(String id) => setStatus(StatusUpdateRequest(status: id));
}
