import 'package:flutter/foundation.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../app/providers.dart';
import '../../core/api/api_caller.dart';
import '../../core/api/generated/neopbx_api.g.dart' hide Provider;
import '../../core/phone_systems/connection.dart';
import '../../core/phone_systems/phone_system.dart';

/// A registered phone or app returned by the server for the person's extension.
@immutable
class RegisteredDeviceInfo {
  const RegisteredDeviceInfo({
    required this.id,
    required this.name,
    required this.deviceType,
    required this.registered,
    this.address = '',
  });

  final String id;
  final String name;
  final String deviceType;
  final bool registered;
  final String address;
}

/// Active app sessions, browser sessions, and registered devices as far as the
/// server's routes show them for the signed-in account.
@immutable
class SessionsAndDevicesSnapshot {
  const SessionsAndDevicesSnapshot({
    this.appSessions = const [],
    this.currentAppSessionId,
    required this.sessions,
    this.browserSessionsUnavailable = false,
    required this.devices,
    this.devicesPermissionDenied = false,
  });

  /// Native app sessions from `GET /api/me/app-sessions`.
  final List<AppSession> appSessions;

  /// The server's app session ID for this phone, when signed in with an app
  /// session.
  final String? currentAppSessionId;

  /// Browser sessions from `GET /api/me/sessions`.
  final List<Session> sessions;

  /// True when the server refuses `GET /api/me/sessions` to app sessions
  /// (`403 token_not_allowed`).
  final bool browserSessionsUnavailable;

  final List<RegisteredDeviceInfo> devices;
  final bool devicesPermissionDenied;
}

/// Reads and ends the person's own app and browser sessions, lists visible
/// registered devices, and reads server versions per phone system.
abstract interface class AccountSecurityRepository {
  Future<SessionsAndDevicesSnapshot> loadSessionsAndDevices();
  Future<void> endAppSession(String sessionId);
  Future<void> endSession(String sessionId);
  Future<void> signOutEverywhere();
  Future<Map<String, String>> loadServerVersions(List<PhoneSystem> systems);
}

/// Server-backed [AccountSecurityRepository].
class ServerAccountSecurityRepository implements AccountSecurityRepository {
  const ServerAccountSecurityRepository({required this.getActiveConnection, required this.getConnectionForSystem});

  final Future<ServerConnection?> Function() getActiveConnection;
  final Future<ServerConnection?> Function(String systemId) getConnectionForSystem;

  @override
  Future<SessionsAndDevicesSnapshot> loadSessionsAndDevices() async {
    final conn = await getActiveConnection();
    if (conn == null) {
      return const SessionsAndDevicesSnapshot(sessions: [], devices: []);
    }
    final appSessions = await _loadAppSessions(conn);
    final (browserSessions, browserUnavailable) = await _loadBrowserSessions(conn);
    final (devices, denied) = await _loadDevices(conn);
    return SessionsAndDevicesSnapshot(
      appSessions: List.unmodifiable(appSessions),
      currentAppSessionId: conn.appSessionId,
      sessions: List.unmodifiable(browserSessions),
      browserSessionsUnavailable: browserUnavailable,
      devices: List.unmodifiable(devices),
      devicesPermissionDenied: denied,
    );
  }

  Future<List<AppSession>> _loadAppSessions(ServerConnection conn) async {
    try {
      final list = <AppSession>[];
      var offset = 0;
      const limit = 100;
      while (true) {
        final page = await conn.api.listMyAppSessions(limit: limit, offset: offset);
        list.addAll(page.items);
        offset += page.items.length;
        if (page.items.isEmpty || offset >= page.total) break;
      }
      return list;
    } on ApiException catch (e) {
      if (e.status == 404 || e.status == 405 || e.status == 501) {
        return const <AppSession>[];
      }
      rethrow;
    }
  }

  Future<(List<Session>, bool)> _loadBrowserSessions(ServerConnection conn) async {
    try {
      final page = await conn.api.listMySessions();
      return (page.items, false);
    } on ApiException catch (e) {
      if (e.status == 403 && (e.code == 'token_not_allowed' || e.code == 'permission_denied')) {
        return (const <Session>[], true);
      }
      rethrow;
    }
  }

  Future<(List<RegisteredDeviceInfo>, bool)> _loadDevices(ServerConnection conn) async {
    try {
      final list = <RegisteredDeviceInfo>[];
      var offset = 0;
      const limit = 100;
      while (true) {
        final page = await conn.api.listMyDevices(limit: limit, offset: offset);
        for (final d in page.items) {
          list.add(
            RegisteredDeviceInfo(
              id: d.id,
              name: d.name,
              deviceType: d.clientKind.isNotEmpty ? d.clientKind : d.kind,
              registered: d.registered ?? false,
            ),
          );
        }
        offset += page.items.length;
        if (page.items.isEmpty || offset >= page.total) break;
      }
      return (list, false);
    } on ApiException catch (e) {
      if (e.status == 403 || e.code == 'permission_denied') {
        return (const <RegisteredDeviceInfo>[], true);
      }
      // A person without an extension has none, nor does a server without the list.
      if (e.code == 'no_extension' || e.status == 404 || e.status == 405 || e.status == 501) {
        return (const <RegisteredDeviceInfo>[], false);
      }
      rethrow;
    }
  }

  @override
  Future<void> endAppSession(String sessionId) async {
    final conn = await getActiveConnection();
    if (conn == null) throw const ApiException(ApiFailure.network);
    await conn.api.removeMyAppSession(sessionId: sessionId);
  }

  @override
  Future<void> endSession(String sessionId) async {
    final conn = await getActiveConnection();
    if (conn == null) throw const ApiException(ApiFailure.network);
    await conn.api.endMySession(id: sessionId);
  }

  @override
  Future<void> signOutEverywhere() async {
    final conn = await getActiveConnection();
    if (conn == null) throw const ApiException(ApiFailure.network);
    try {
      await conn.api.signOutEverywhere();
      return;
    } on ApiException catch (e) {
      if (e.status != 403 || e.code != 'token_not_allowed') rethrow;
    }
    // Today's server restricts /api/auth/logout-everywhere to browser sessions:
    // end every other app session first, then end this phone's session last.
    final appSessions = await _loadAppSessions(conn);
    final currentId = conn.appSessionId;
    for (final s in appSessions) {
      if (s.id == currentId) continue;
      await conn.api.removeMyAppSession(sessionId: s.id);
    }
    if (currentId != null && currentId.isNotEmpty) {
      await conn.api.removeMyAppSession(sessionId: currentId);
    }
  }

  @override
  Future<Map<String, String>> loadServerVersions(List<PhoneSystem> systems) async {
    final versions = <String, String>{};
    for (final system in systems) {
      if (system.version.isNotEmpty) versions[system.id] = system.version;
      if (!system.signedIn) continue;
      try {
        final conn = await getConnectionForSystem(system.id);
        if (conn == null) continue;
        final health = await conn.api.getHealth();
        if (health.version.isNotEmpty) versions[system.id] = health.version;
      } on Object {
        // Keep the stored version when offline.
      }
    }
    return versions;
  }
}

/// In-memory fake [AccountSecurityRepository] for tests.
class FakeAccountSecurityRepository implements AccountSecurityRepository {
  FakeAccountSecurityRepository({
    SessionsAndDevicesSnapshot? initial,
    Map<String, String>? serverVersions,
    this.loadError,
    this.endError,
    this.signOutEverywhereError,
  }) : _snapshot = initial ?? defaultSnapshot(),
       _serverVersions = {...?serverVersions};

  static SessionsAndDevicesSnapshot defaultSnapshot({
    bool devicesPermissionDenied = false,
    List<AppSession> appSessions = const [],
    String? currentAppSessionId,
    bool browserSessionsUnavailable = false,
  }) => SessionsAndDevicesSnapshot(
    appSessions: appSessions,
    currentAppSessionId: currentAppSessionId,
    sessions: browserSessionsUnavailable
        ? const []
        : const [
            Session(
              id: 'sess-current',
              createdAt: '2026-12-01T08:00:00.000Z',
              lastSeenAt: '2026-12-07T09:15:00.000Z',
              expiresAt: '2026-12-31T08:00:00.000Z',
              remember: true,
              ip: '198.51.100.12',
              userAgent: 'NeoPBX Mobile (Android)',
              current: true,
            ),
            Session(
              id: 'sess-desktop',
              createdAt: '2026-12-03T10:00:00.000Z',
              lastSeenAt: '2026-12-06T17:40:00.000Z',
              expiresAt: '2026-12-30T10:00:00.000Z',
              remember: true,
              ip: '198.51.100.25',
              userAgent: 'Firefox on Linux',
              current: false,
            ),
          ],
    browserSessionsUnavailable: browserSessionsUnavailable,
    devices: devicesPermissionDenied
        ? const []
        : const [
            RegisteredDeviceInfo(id: 'dev-1', name: 'Desk phone 200', deviceType: 'desk_phone', registered: true),
            RegisteredDeviceInfo(id: 'dev-2', name: 'Web caller', deviceType: 'web', registered: false),
          ],
    devicesPermissionDenied: devicesPermissionDenied,
  );

  SessionsAndDevicesSnapshot _snapshot;
  final Map<String, String> _serverVersions;
  ApiException? loadError;
  ApiException? endError;
  ApiException? signOutEverywhereError;

  final List<String> endedAppSessionIds = [];
  final List<String> endedSessionIds = [];
  int signOutEverywhereCount = 0;

  @override
  Future<SessionsAndDevicesSnapshot> loadSessionsAndDevices() async {
    if (loadError != null) throw loadError!;
    return _snapshot;
  }

  @override
  Future<void> endAppSession(String sessionId) async {
    if (endError != null) throw endError!;
    endedAppSessionIds.add(sessionId);
    _snapshot = SessionsAndDevicesSnapshot(
      appSessions: List.unmodifiable(_snapshot.appSessions.where((s) => s.id != sessionId)),
      currentAppSessionId: _snapshot.currentAppSessionId == sessionId ? null : _snapshot.currentAppSessionId,
      sessions: _snapshot.sessions,
      browserSessionsUnavailable: _snapshot.browserSessionsUnavailable,
      devices: _snapshot.devices,
      devicesPermissionDenied: _snapshot.devicesPermissionDenied,
    );
  }

  @override
  Future<void> endSession(String sessionId) async {
    if (endError != null) throw endError!;
    endedSessionIds.add(sessionId);
    _snapshot = SessionsAndDevicesSnapshot(
      appSessions: _snapshot.appSessions,
      currentAppSessionId: _snapshot.currentAppSessionId,
      sessions: List.unmodifiable(_snapshot.sessions.where((s) => s.id != sessionId)),
      browserSessionsUnavailable: _snapshot.browserSessionsUnavailable,
      devices: _snapshot.devices,
      devicesPermissionDenied: _snapshot.devicesPermissionDenied,
    );
  }

  @override
  Future<void> signOutEverywhere() async {
    if (signOutEverywhereError != null) throw signOutEverywhereError!;
    signOutEverywhereCount++;
    _snapshot = SessionsAndDevicesSnapshot(
      appSessions: const [],
      sessions: const [],
      browserSessionsUnavailable: _snapshot.browserSessionsUnavailable,
      devices: _snapshot.devices,
      devicesPermissionDenied: _snapshot.devicesPermissionDenied,
    );
  }

  @override
  Future<Map<String, String>> loadServerVersions(List<PhoneSystem> systems) async {
    final out = <String, String>{};
    for (final s in systems) {
      final v = _serverVersions[s.id] ?? s.version;
      if (v.isNotEmpty) out[s.id] = v;
    }
    return out;
  }
}

final accountSecurityRepositoryProvider = Provider<AccountSecurityRepository>((ref) {
  ref.watch(activeSystemProvider.select((s) => (s?.id, s?.signedIn)));
  return ServerAccountSecurityRepository(
    getActiveConnection: () => ref.read(activeConnectionProvider.future),
    getConnectionForSystem: (id) => ref.read(connectionProvider(id).future),
  );
});

final sessionsAndDevicesProvider = AsyncNotifierProvider<SessionsAndDevicesController, SessionsAndDevicesSnapshot>(
  SessionsAndDevicesController.new,
);

class SessionsAndDevicesController extends AsyncNotifier<SessionsAndDevicesSnapshot> {
  @override
  Future<SessionsAndDevicesSnapshot> build() => ref.watch(accountSecurityRepositoryProvider).loadSessionsAndDevices();

  Future<void> refresh() async {
    final repo = ref.read(accountSecurityRepositoryProvider);
    state = await AsyncValue.guard(repo.loadSessionsAndDevices);
  }

  /// Ends one app session. Returns true when it ended this phone's own session
  /// and signed this phone system out locally.
  ///
  /// Bound to the phone system active when it starts: when the person
  /// switches systems while the server answers, the sign-out still goes to
  /// that one, and the list here is left to the newly active system.
  Future<bool> endAppSession(String sessionId) async {
    final before = state.value;
    final isCurrent = before?.currentAppSessionId == sessionId;
    final system = ref.read(activeSystemProvider);
    final systemId = system?.id;
    final keyId = system == null
        ? ''
        : ref.read(phoneSystemsRepositoryProvider).boundKeyId(system) ?? system.installKeyId;
    await ref.read(accountSecurityRepositoryProvider).endAppSession(sessionId);
    if (isCurrent) {
      if (systemId != null) {
        await ref
            .read(phoneSystemsProvider.notifier)
            .markSignedOut(systemId, session: (sessionId: sessionId, keyId: keyId), byPerson: true);
      }
      if (_stillFor(systemId)) state = const AsyncData(SessionsAndDevicesSnapshot(sessions: [], devices: []));
      return true;
    }
    if (!_stillFor(systemId)) return false;
    final current = state.value;
    if (current != null) {
      state = AsyncData(
        SessionsAndDevicesSnapshot(
          appSessions: List.unmodifiable(current.appSessions.where((s) => s.id != sessionId)),
          currentAppSessionId: current.currentAppSessionId,
          sessions: current.sessions,
          browserSessionsUnavailable: current.browserSessionsUnavailable,
          devices: current.devices,
          devicesPermissionDenied: current.devicesPermissionDenied,
        ),
      );
    }
    return false;
  }

  Future<void> endSession(String sessionId) async {
    final systemId = ref.read(activeSystemProvider)?.id;
    await ref.read(accountSecurityRepositoryProvider).endSession(sessionId);
    if (!_stillFor(systemId)) return;
    final current = state.value;
    if (current != null) {
      state = AsyncData(
        SessionsAndDevicesSnapshot(
          appSessions: current.appSessions,
          currentAppSessionId: current.currentAppSessionId,
          sessions: List.unmodifiable(current.sessions.where((s) => s.id != sessionId)),
          browserSessionsUnavailable: current.browserSessionsUnavailable,
          devices: current.devices,
          devicesPermissionDenied: current.devicesPermissionDenied,
        ),
      );
    }
  }

  Future<void> signOutEverywhere() async {
    final system = ref.read(activeSystemProvider);
    final repo = ref.read(phoneSystemsRepositoryProvider);
    String? sessionId;
    if (system != null) {
      try {
        sessionId = await repo.sessionIdOf(system);
      } on Object {
        sessionId = null;
      }
    }
    final keyId = system == null ? '' : repo.boundKeyId(system) ?? system.installKeyId;
    await ref.read(accountSecurityRepositoryProvider).signOutEverywhere();
    if (system != null) {
      await ref
          .read(phoneSystemsProvider.notifier)
          .markSignedOut(system.id, session: (sessionId: sessionId ?? '', keyId: keyId), byPerson: true);
    }
    if (_stillFor(system?.id)) state = const AsyncData(SessionsAndDevicesSnapshot(sessions: [], devices: []));
  }

  /// Whether this list still belongs to the phone system [systemId].
  bool _stillFor(String? systemId) => ref.mounted && ref.read(activeSystemProvider)?.id == systemId;
}

final serverVersionsProvider = FutureProvider<Map<String, String>>((ref) async {
  final systems = ref.watch(phoneSystemsProvider).value?.systems ?? const [];
  if (systems.isEmpty) return const {};
  return ref.watch(accountSecurityRepositoryProvider).loadServerVersions(systems);
});
