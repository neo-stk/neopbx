import 'package:flutter/foundation.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../app/providers.dart';
import '../../core/api/api_caller.dart';
import '../../core/api/generated/neopbx_api.g.dart' hide Provider;
import '../../core/phone_systems/connection.dart';
import '../status/status_repository.dart';

/// A colleague extension the person can forward calls to.
@immutable
class ColleagueChoice {
  const ColleagueChoice({required this.id, required this.number, required this.name});

  final String id;
  final String number;
  final String name;
}

/// A voicemail box the person can forward calls to.
@immutable
class VoicemailBoxChoice {
  const VoicemailBoxChoice({required this.id, required this.number, required this.name});

  final String id;
  final String number;
  final String name;
}

/// A queue, a ring group or another place of the phone system the person can
/// forward calls to.
@immutable
class PlaceChoice {
  const PlaceChoice({required this.kind, required this.id, required this.number, required this.name});

  final String kind;
  final String id;
  final String number;
  final String name;
}

/// Everything the forwarding screen needs for the signed-in person's own
/// extension.
@immutable
class ForwardingSnapshot {
  const ForwardingSnapshot({
    required this.extensionId,
    required this.forwarding,
    required this.exceptions,
    required this.serverNames,
    required this.colleagues,
    required this.voicemailBoxes,
    this.places = const [],
    this.hasExtension = true,
    this.permissionDenied = false,
  });

  const ForwardingSnapshot.noExtension()
    : extensionId = '',
      forwarding = null,
      exceptions = const [],
      serverNames = const StatusNames(custom1: '', custom2: ''),
      colleagues = const [],
      voicemailBoxes = const [],
      places = const [],
      hasExtension = false,
      permissionDenied = false;

  const ForwardingSnapshot.denied()
    : extensionId = '',
      forwarding = null,
      exceptions = const [],
      serverNames = const StatusNames(custom1: '', custom2: ''),
      colleagues = const [],
      voicemailBoxes = const [],
      places = const [],
      hasExtension = true,
      permissionDenied = true;

  final String extensionId;
  final Forwarding? forwarding;
  final List<ForwardException> exceptions;
  final StatusNames serverNames;
  final List<ColleagueChoice> colleagues;
  final List<VoicemailBoxChoice> voicemailBoxes;
  final List<PlaceChoice> places;
  final bool hasExtension;
  final bool permissionDenied;

  StatusNames effectiveNames({String? custom1, String? custom2}) {
    final c1 = (custom1 ?? forwarding?.custom1Name ?? '').trim();
    final c2 = (custom2 ?? forwarding?.custom2Name ?? '').trim();
    return StatusNames(
      custom1: c1.isNotEmpty ? c1 : serverNames.custom1,
      custom2: c2.isNotEmpty ? c2 : serverNames.custom2,
    );
  }

  ForwardingSnapshot copyWith({Forwarding? forwarding, List<ForwardException>? exceptions}) => ForwardingSnapshot(
    extensionId: extensionId,
    forwarding: forwarding ?? this.forwarding,
    exceptions: exceptions ?? this.exceptions,
    serverNames: serverNames,
    colleagues: colleagues,
    voicemailBoxes: voicemailBoxes,
    places: places,
    hasExtension: hasExtension,
    permissionDenied: permissionDenied,
  );
}

/// Reads and updates the signed-in person's own forwarding rules and
/// exceptions.
abstract interface class ForwardingRepository {
  Future<ForwardingSnapshot> load();

  /// Saves [body] on the settings as they were at [version] (their
  /// `updated_at` when loaded). When someone saved them since, the server
  /// refuses it with 412 `changed_meanwhile`.
  Future<Forwarding> updateForwarding(String extensionId, UpdateForwardingBody body, {String? version});
  Future<ForwardException> createException(String extensionId, CreateForwardExceptionBody body);
  Future<ForwardException> updateException(String extensionId, String exceptionId, UpdateForwardExceptionBody body);
  Future<void> deleteException(String extensionId, String exceptionId);
}

/// Server-backed [ForwardingRepository] using the own-extension routes from
/// `docs/forwarding.md`.
class ServerForwardingRepository implements ForwardingRepository {
  const ServerForwardingRepository({required this.getConnection});

  final Future<ServerConnection?> Function() getConnection;

  @override
  Future<ForwardingSnapshot> load() async {
    final conn = await getConnection();
    if (conn == null) return const ForwardingSnapshot.noExtension();

    final ExtensionStatus me;
    try {
      me = await conn.api.getMyStatus();
    } on ApiException catch (e) {
      if (e.status == 404 && e.code == 'no_extension') return const ForwardingSnapshot.noExtension();
      if (e.status == 403 || e.code == 'permission_denied') return const ForwardingSnapshot.denied();
      rethrow;
    }

    final Forwarding forwarding;
    try {
      forwarding = await conn.api.getForwarding(id: me.extensionId);
    } on ApiException catch (e) {
      if (e.status == 403 || e.code == 'permission_denied') return const ForwardingSnapshot.denied();
      rethrow;
    }

    final exceptions = await _loadExceptions(conn, me.extensionId);
    final serverNames = await _loadServerNames(conn);
    final colleagues = await _loadColleagues(conn, me.extensionId);
    final boxes = await _loadVoicemailBoxes(conn);
    final places = await _loadPlaces(conn, me.extensionId);

    return ForwardingSnapshot(
      extensionId: me.extensionId,
      forwarding: forwarding,
      exceptions: List.unmodifiable(exceptions),
      serverNames: serverNames,
      colleagues: List.unmodifiable(colleagues),
      voicemailBoxes: List.unmodifiable(boxes),
      places: List.unmodifiable(places),
    );
  }

  Future<List<ForwardException>> _loadExceptions(ServerConnection conn, String extensionId) async {
    final page = await conn.api.listForwardExceptions(id: extensionId);
    return [...page.items]..sort((a, b) => a.position.compareTo(b.position));
  }

  Future<StatusNames> _loadServerNames(ServerConnection conn) async {
    try {
      return await conn.api.getStatusSettings();
    } on ApiException {
      return const StatusNames(custom1: '', custom2: '');
    }
  }

  Future<List<ColleagueChoice>> _loadColleagues(ServerConnection conn, String ownExtensionId) async {
    try {
      final page = await conn.api.listStatuses(limit: 500, offset: 0);
      return [
        for (final item in page.items)
          if (item.extensionId != ownExtensionId)
            ColleagueChoice(id: item.extensionId, number: item.number, name: item.name),
      ];
    } on ApiException {
      return const [];
    }
  }

  Future<List<VoicemailBoxChoice>> _loadVoicemailBoxes(ServerConnection conn) async {
    try {
      final page = await conn.api.listMyVoicemailBoxes(limit: 100, offset: 0);
      return [
        for (final box in page.items)
          if (box.enabled) VoicemailBoxChoice(id: box.id, number: box.number, name: box.name),
      ];
    } on ApiException {
      return const [];
    }
  }

  Future<List<PlaceChoice>> _loadPlaces(ServerConnection conn, String extensionId) async {
    final places = <PlaceChoice>[];
    try {
      for (;;) {
        final page = await conn.api.listForwardTargets(id: extensionId, limit: 500, offset: places.length);
        places.addAll([
          for (final p in page.items) PlaceChoice(kind: p.kind, id: p.id, number: p.number, name: p.name),
        ]);
        if (page.items.isEmpty || places.length >= page.total) return places;
      }
    } on ApiException {
      // A server of before this list
      return places;
    }
  }

  @override
  Future<Forwarding> updateForwarding(String extensionId, UpdateForwardingBody body, {String? version}) async {
    final conn = await getConnection();
    if (conn == null) throw const ApiException(ApiFailure.network);
    return conn.api.updateForwarding(
      id: extensionId,
      ifMatch: version == null || version.isEmpty ? null : '"$version"',
      body: body,
    );
  }

  @override
  Future<ForwardException> createException(String extensionId, CreateForwardExceptionBody body) async {
    final conn = await getConnection();
    if (conn == null) throw const ApiException(ApiFailure.network);
    return conn.api.createForwardException(id: extensionId, body: body);
  }

  @override
  Future<ForwardException> updateException(
    String extensionId,
    String exceptionId,
    UpdateForwardExceptionBody body,
  ) async {
    final conn = await getConnection();
    if (conn == null) throw const ApiException(ApiFailure.network);
    return conn.api.updateForwardException(id: extensionId, exceptionId: exceptionId, body: body);
  }

  @override
  Future<void> deleteException(String extensionId, String exceptionId) async {
    final conn = await getConnection();
    if (conn == null) throw const ApiException(ApiFailure.network);
    await conn.api.deleteForwardException(id: extensionId, exceptionId: exceptionId);
  }
}

/// In-memory fake [ForwardingRepository] for tests.
class FakeForwardingRepository implements ForwardingRepository {
  FakeForwardingRepository({
    ForwardingSnapshot? initial,
    this.loadError,
    this.saveError,
    this.exceptionSaveError,
    this.deleteError,
  }) : _snapshot = initial ?? defaultSnapshot();

  static ForwardingSnapshot defaultSnapshot({
    List<ForwardException>? exceptions,
    List<PlaceChoice> places = const [],
    bool hasOfficeHours = false,
  }) => ForwardingSnapshot(
    extensionId: '200',
    forwarding: Forwarding(
      forwardedCaller: 'server',
      extensionId: '200',
      mobileNumber: '+49 30 23125 200',
      mobileConfirm: true,
      custom1Name: '',
      custom2Name: '',
      profiles: FakeStatusRepository.defaultProfiles(),
      officeHours: const HoursStatuses(enabled: false, open: 'available', closed: 'dnd', breakValue: 'away'),
      hasOfficeHours: hasOfficeHours,
      updatedAt: '2026-12-01T08:00:00.000Z',
    ),
    exceptions:
        exceptions ??
        const [
          ForwardException(
            id: '10',
            extensionId: '200',
            position: 1,
            name: 'After hours support',
            callerPattern: '+493023125*',
            did: '',
            hours: ForwardHours(days: [1, 2, 3, 4, 5], from: '18:00', to: '08:00', when: '', skipHolidays: false),
            destination: ForwardTarget(kind: 'voicemail', id: 'vm-200'),
            rebound: false,
            createdAt: '2026-12-01T08:00:00.000Z',
            updatedAt: '2026-12-01T08:00:00.000Z',
          ),
        ],
    serverNames: const StatusNames(custom1: 'Lunch', custom2: 'Business trip'),
    colleagues: const [
      ColleagueChoice(id: '201', number: '201', name: 'Jonas Weber'),
      ColleagueChoice(id: '202', number: '202', name: 'Lea Brandt'),
      ColleagueChoice(id: '300', number: '300', name: 'Mira Novak'),
    ],
    voicemailBoxes: const [
      VoicemailBoxChoice(id: 'vm-200', number: '200', name: 'Clara Fernhill'),
      VoicemailBoxChoice(id: 'vm-300', number: '300', name: 'Support'),
    ],
    places: places,
  );

  ForwardingSnapshot _snapshot;
  int _nextExceptionId = 100;

  ApiException? loadError;
  ApiException? saveError;
  ApiException? exceptionSaveError;
  ApiException? deleteError;

  final List<UpdateForwardingBody> recordedUpdates = [];
  final List<String?> recordedVersions = [];
  final List<CreateForwardExceptionBody> recordedCreates = [];
  final List<(String, UpdateForwardExceptionBody)> recordedExceptionUpdates = [];
  final List<String> recordedDeletes = [];

  ForwardingSnapshot get snapshot => _snapshot;

  /// Someone else saves the forwarding: a save on an older version is then
  /// refused like the server does.
  void changeElsewhere(Forwarding forwarding) => _snapshot = _snapshot.copyWith(forwarding: forwarding);

  @override
  Future<ForwardingSnapshot> load() async {
    if (loadError != null) throw loadError!;
    return _snapshot;
  }

  @override
  Future<Forwarding> updateForwarding(String extensionId, UpdateForwardingBody body, {String? version}) async {
    recordedUpdates.add(body);
    recordedVersions.add(version);
    if (saveError != null) throw saveError!;
    final current = _snapshot.forwarding!;
    if (version != null && version != current.updatedAt) {
      throw const ApiException(ApiFailure.refused, status: 412, code: 'changed_meanwhile');
    }
    final updated = Forwarding(
      forwardedCaller: current.forwardedCaller,
      extensionId: current.extensionId,
      mobileNumber: body.mobileNumber ?? current.mobileNumber,
      mobileConfirm: body.mobileConfirm ?? current.mobileConfirm,
      custom1Name: body.custom1Name ?? current.custom1Name,
      custom2Name: body.custom2Name ?? current.custom2Name,
      profiles: body.profiles ?? current.profiles,
      officeHours: body.officeHours ?? current.officeHours,
      hasOfficeHours: current.hasOfficeHours,
      updatedAt: DateTime.now().toUtc().toIso8601String(),
    );
    _snapshot = _snapshot.copyWith(forwarding: updated);
    return updated;
  }

  @override
  Future<ForwardException> createException(String extensionId, CreateForwardExceptionBody body) async {
    recordedCreates.add(body);
    if (exceptionSaveError != null) throw exceptionSaveError!;
    final created = ForwardException(
      id: '${_nextExceptionId++}',
      extensionId: extensionId,
      position: _snapshot.exceptions.length + 1,
      name: body.name ?? '',
      callerPattern: body.callerPattern ?? '',
      did: body.did ?? '',
      hours: ForwardHours.fromJson({
        'when': '',
        'skip_holidays': false,
        'days': [],
        'from': '',
        'to': '',
        ...?body.hours?.toJson(),
      }),
      destination: body.destination ?? const ForwardTarget(kind: 'my_mobile', id: ''),
      rebound: body.rebound ?? false,
      createdAt: '2026-12-07T08:00:00.000Z',
      updatedAt: '2026-12-07T08:00:00.000Z',
    );
    _snapshot = _snapshot.copyWith(exceptions: List.unmodifiable([..._snapshot.exceptions, created]));
    return created;
  }

  @override
  Future<ForwardException> updateException(
    String extensionId,
    String exceptionId,
    UpdateForwardExceptionBody body,
  ) async {
    recordedExceptionUpdates.add((exceptionId, body));
    if (exceptionSaveError != null) throw exceptionSaveError!;
    final list = [
      for (final ex in _snapshot.exceptions)
        if (ex.id == exceptionId)
          ForwardException(
            id: ex.id,
            extensionId: ex.extensionId,
            position: body.position ?? ex.position,
            name: body.name ?? ex.name,
            callerPattern: body.callerPattern ?? ex.callerPattern,
            did: body.did ?? ex.did,
            hours: ForwardHours.fromJson({...ex.hours.toJson(), ...?body.hours?.toJson()}),
            destination: body.destination ?? ex.destination,
            rebound: body.rebound ?? ex.rebound,
            createdAt: ex.createdAt,
            updatedAt: '2026-12-07T08:05:00.000Z',
          )
        else
          ex,
    ];
    _snapshot = _snapshot.copyWith(exceptions: List.unmodifiable(list));
    return list.firstWhere((e) => e.id == exceptionId);
  }

  @override
  Future<void> deleteException(String extensionId, String exceptionId) async {
    recordedDeletes.add(exceptionId);
    if (deleteError != null) throw deleteError!;
    final list = _snapshot.exceptions.where((e) => e.id != exceptionId).toList();
    _snapshot = _snapshot.copyWith(exceptions: List.unmodifiable(list));
  }
}

final forwardingRepositoryProvider = Provider<ForwardingRepository>((ref) {
  ref.watch(activeSystemProvider.select((s) => (s?.id, s?.signedIn)));
  return ServerForwardingRepository(getConnection: () => ref.read(activeConnectionProvider.future));
});

final forwardingProvider = AsyncNotifierProvider<ForwardingController, ForwardingSnapshot>(ForwardingController.new);

class ForwardingController extends AsyncNotifier<ForwardingSnapshot> {
  @override
  Future<ForwardingSnapshot> build() => ref.watch(forwardingRepositoryProvider).load();

  Future<void> refresh() async {
    final repo = ref.read(forwardingRepositoryProvider);
    state = await AsyncValue.guard(repo.load);
  }

  /// Saves [body] on the settings at [version], the `updated_at` the form
  /// was filled from, so a change someone made since is not overwritten.
  Future<Forwarding> saveForwarding(UpdateForwardingBody body, {required String? version}) async {
    final current = state.value ?? await future;
    final saved = await ref
        .read(forwardingRepositoryProvider)
        .updateForwarding(current.extensionId, body, version: version);
    state = AsyncData(current.copyWith(forwarding: saved));
    // Custom status names and profile details show in the status picker too.
    ref.invalidate(myStatusProvider);
    return saved;
  }

  Future<ForwardException> createException(CreateForwardExceptionBody body) async {
    final current = state.value ?? await future;
    final created = await ref.read(forwardingRepositoryProvider).createException(current.extensionId, body);
    final updated = [...current.exceptions, created]..sort((a, b) => a.position.compareTo(b.position));
    state = AsyncData(current.copyWith(exceptions: List.unmodifiable(updated)));
    return created;
  }

  Future<ForwardException> updateException(String exceptionId, UpdateForwardExceptionBody body) async {
    final current = state.value ?? await future;
    final edited = await ref.read(forwardingRepositoryProvider).updateException(current.extensionId, exceptionId, body);
    final updated = [for (final e in current.exceptions) e.id == exceptionId ? edited : e];
    state = AsyncData(current.copyWith(exceptions: List.unmodifiable(updated)));
    return edited;
  }

  Future<void> deleteException(String exceptionId) async {
    final current = state.value ?? await future;
    await ref.read(forwardingRepositoryProvider).deleteException(current.extensionId, exceptionId);
    final updated = current.exceptions.where((e) => e.id != exceptionId).toList();
    state = AsyncData(current.copyWith(exceptions: List.unmodifiable(updated)));
  }
}
