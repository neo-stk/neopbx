import 'dart:async';
import 'dart:convert';

import 'package:flutter/foundation.dart';

import '../api/app_session.dart';
import '../api/cookie_jar.dart';
import '../storage/stores.dart';
import 'phone_system.dart';

/// Where the phone systems live: the list and the active one in the
/// preferences, each session in the secret store.
class PhoneSystemsRepository {
  PhoneSystemsRepository({
    required this.preferences,
    required this.secrets,
    this.allowPlainHttp = false,
    this.deleteRetry = const Duration(seconds: 30),
    this.storeDeadline = const Duration(minutes: 3),
    this.onEndedDeleted,
  });

  /// Called when a delete of an ended session's pair that the store refused
  /// went through on a later try, with the session's id.
  final Future<void> Function(String systemId, String sessionId)? onEndedDeleted;

  /// The preference that holds the list.
  static const key = 'phone_systems';

  final PreferencesStore preferences;
  final SecretStore secrets;
  final bool allowPlainHttp;

  Future<PhoneSystems> load() async {
    final raw = await preferences.getString(key);
    if (raw == null || raw.isEmpty) return PhoneSystems.empty;
    try {
      final json = jsonDecode(raw) as Map<String, Object?>;
      final list = <PhoneSystem>[];
      for (final item in (json['systems'] as List<Object?>?) ?? const []) {
        if (item is! Map<String, Object?>) continue;
        final system = PhoneSystem.fromJson(item, allowPlainHttp: allowPlainHttp);
        if (system != null) list.add(system);
      }
      return PhoneSystems(List.unmodifiable(list), json['active'] as String?);
    } on Object {
      return PhoneSystems.empty;
    }
  }

  Future<void> save(PhoneSystems value) => preferences.setString(
    key,
    jsonEncode({
      'systems': [for (final s in value.systems) s.toJson()],
      'active': value.activeId,
    }),
  );

  /// Per account (a phone system's session item): the session it belongs
  /// to, what the store has not taken yet, and its one queue of writes and
  /// deletes (#1191).
  final _accounts = <String, _Account>{};

  _Account _account(String key) => _accounts.putIfAbsent(key, _Account.new);

  /// How long one call to the secret store may take (an unlock prompt
  /// nobody answers ends after two minutes); one that takes longer counts
  /// as refused, and the queue goes on.
  final Duration storeDeadline;

  /// The newest pair of [system]. A pair the secret store has not taken yet
  /// (a locked keyring, a write that waits for its unlock prompt) comes
  /// first: the server has spent the refresh token of the stored pair, so
  /// every reader in this process (a new connection, the sign-out) gets this
  /// one instead. A session that ended here is never handed out again,
  /// whether or not its item is still in the store (also after a new
  /// start). While a new sign-in's pair is being stored, the one before is
  /// still the one readers get ([stageAppSession]).
  Future<AppSessionCredentials?> appSession(PhoneSystem system) => _read(system.sessionKey);

  Future<AppSessionCredentials?> _read(String key) async {
    final account = _accounts[key];
    final pending = account?.pending;
    if (pending is AppSessionCredentials) return pending;
    if (pending is _Gone) return null;
    if (account != null && account.staged != null) return account.before;
    final stored = AppSessionCredentials.decode(await _withDeadline(() => secrets.read(key)));
    if (stored == null) return null;
    final ended = (await _endedSessions())[key];
    if (ended == null) return stored;
    // A sign-in committed here after the sign-out (its record goes next).
    final now = _accounts[key];
    if (now != null && now.known && now.sessionId != null && now.sessionId == stored.sessionId) return stored;
    return ended.isEmpty || stored.sessionId == ended ? null : stored;
  }

  /// [call] to the secret store within [storeDeadline]; past it, as if the
  /// store refused.
  Future<T> _withDeadline<T>(Future<T> Function() call) {
    // A store that may wait for the person gets at least its longest wait: two prompts answered in time
    // are no refusal (#1833)
    final store = secrets;
    final longest = store is SecretStoreWaits ? store.longestWait : Duration.zero;
    final deadline = longest > storeDeadline ? longest : storeDeadline;
    return call().timeout(deadline, onTimeout: () => throw TimeoutException('secret store', deadline));
  }

  Future<bool> hasLegacyCookieSession(PhoneSystem system) async =>
      AppSessionCredentials.isLegacyCookieSession(await _withDeadline(() => secrets.read(system.sessionKey)));

  /// Whether a write to the secret store would go through without asking
  /// the person (#1190); a store that never asks always would.
  Future<bool> secretsUnlocked() async {
    final store = secrets;
    return store is SecretStoreLock ? store.isUnlocked() : true;
  }

  /// Runs [op] after every write and delete queued before it for [key], so
  /// a write that waits for the keyring's unlock prompt can't land after a
  /// sign-out, nor a sign-out's delete after the next sign-in. Each waits at
  /// most [storeDeadline]. [value] is what readers get until the store has
  /// it: a pair, or [_Gone]; null leaves what they get as it is.
  Future<void> _queue(String key, Object? value, Future<void> Function() op) {
    final account = _account(key);
    final n = ++account.queued;
    if (value != null) account.pending = value;
    return account.serial.run(() async {
      await _withDeadline(op);
      // The store holds the newest state; a newer op keeps its own.
      if (account.queued == n) account.pending = null;
    });
  }

  /// The account of [system], with the session it is signed in with read
  /// from the store the first time in this process.
  Future<_Account> _bound(String key) async {
    final account = _account(key);
    if (!account.known) {
      AppSessionCredentials? stored;
      try {
        stored = await _read(key);
      } on Object {
        stored = null;
      }
      if (!account.known) {
        account
          ..known = true
          ..sessionId = stored?.sessionId
          ..keyId = stored?.keyId;
      }
    }
    return account;
  }

  /// Stores the pair of a new sign-in without handing it out yet: readers
  /// and the session this account belongs to stay as they are until
  /// [commitAppSession], so a connection still open keeps its pair and its
  /// install key. A write the store refuses leaves everything as it was.
  Future<void> stageAppSession(PhoneSystem system, AppSessionCredentials session) async {
    final key = system.sessionKey;
    final account = _account(key);
    AppSessionCredentials? before;
    try {
      before = await _read(key);
    } on Object {
      before = null;
    }
    account
      ..staged = session
      ..before = before;
    try {
      await _queue(key, null, () => secrets.write(key, session.encode()));
    } on Object {
      if (identical(account.staged, session)) {
        final renewed = account.before;
        account
          ..staged = null
          ..before = null;
        // The session before renewed while this write waited: readers keep
        // getting its pair, and its renewal, which still holds it as not
        // stored, writes it again.
        if (renewed != null && !identical(renewed, before) && account.sessionId == renewed.sessionId) {
          account.pending = renewed;
        }
      }
      rethrow;
    }
  }

  /// The staged pair of [system] becomes its session: readers get it, and
  /// saves and sign-outs for another session pass it by. The ended session
  /// before it is no longer remembered once its item is replaced.
  Future<void> commitAppSession(PhoneSystem system, AppSessionCredentials session) async {
    final account = _account(system.sessionKey);
    if (identical(account.staged, session)) {
      account
        ..staged = null
        ..before = null;
    }
    account
      ..known = true
      ..sessionId = session.sessionId
      ..keyId = session.keyId
      ..pending = null;
    _setFailed(system.id, false);
    try {
      await _editPending((pending) => pending.remove(system.sessionKey) != null);
    } on Object {
      // Read past all the same: the committed session is known here.
    }
  }

  /// Lets go of the staged pair of a sign-in that failed after [stageAppSession]: readers keep the
  /// session before, its renewals are stored again, and the store gets that pair back (or none) (#1833).
  Future<void> dropStaged(PhoneSystem system, AppSessionCredentials session) async {
    final key = system.sessionKey;
    final account = _account(key);
    if (!identical(account.staged, session)) return;
    final before = account.before;
    account
      ..staged = null
      ..before = null;
    await _queue(
      key,
      before ?? const _Gone(),
      () => before == null ? secrets.delete(key) : secrets.write(key, before.encode()),
    );
  }

  /// The session [system] is signed in with as this process knows it, without asking the store: null
  /// when it has not read it yet (#1833).
  ({String sessionId, String keyId})? knownSession(PhoneSystem system) {
    final account = _accounts[system.sessionKey];
    if (account == null || !account.known) return null;
    return (sessionId: account.sessionId ?? '', keyId: account.keyId ?? system.installKeyId);
  }

  /// The newest pair of [system] that this process holds, or the one in the store, also when its
  /// session already ended here: for the sign-out's call to the server after the list shows it signed
  /// out (#1833). Null when the store has none of [sessionId] (`''`: any).
  Future<AppSessionCredentials?> pairToEnd(
    PhoneSystem system, {
    required String sessionId,
    AppSessionCredentials? held,
  }) async {
    if (held != null && (sessionId.isEmpty || held.sessionId == sessionId)) return held;
    final stored = AppSessionCredentials.decode(await _withDeadline(() => secrets.read(system.sessionKey)));
    if (stored == null || sessionId.isNotEmpty && stored.sessionId != sessionId) return null;
    return stored;
  }

  /// The pair this process holds for [system] and has not stored yet, without asking the store.
  AppSessionCredentials? heldPair(PhoneSystem system) {
    final account = _accounts[system.sessionKey];
    final pending = account?.pending;
    if (pending is AppSessionCredentials) return pending;
    return account?.staged == null ? null : account?.before;
  }

  /// [stageAppSession] and [commitAppSession] in one: for a phone system
  /// nobody else reads yet.
  Future<void> signInAppSession(PhoneSystem system, AppSessionCredentials session) async {
    await stageAppSession(system, session);
    await commitAppSession(system, session);
  }

  /// Stores a renewed pair of the session [system] is signed in with. A pair
  /// of a session that ended here (signed out, or replaced by a new sign-in)
  /// is not stored: false. While a new sign-in's pair is on its way to the
  /// store, readers get this one but it is not stored: [SessionPairHeld].
  Future<bool> saveAppSession(PhoneSystem system, AppSessionCredentials session) async {
    final account = await _bound(system.sessionKey);
    if (account.sessionId != session.sessionId || account.keyId != session.keyId) return false;
    if (account.staged != null) {
      // A new sign-in's pair is on its way to the store: this one stays
      // with readers until that is committed. It is not stored, so the
      // caller keeps it and writes it again; once the new sign-in failed,
      // that write goes through.
      account.before = session;
      throw const SessionPairHeld();
    }
    await _queue(system.sessionKey, session, () => secrets.write(system.sessionKey, session.encode()));
    return true;
  }

  /// The install key of the session [system] is signed in with here, null
  /// when signed out or not read yet.
  String? boundKeyId(PhoneSystem system) => _accounts[system.sessionKey]?.keyId;

  /// The session [system] is signed in with here, read from the store the
  /// first time; null when signed out or the store can't be read.
  Future<String?> sessionIdOf(PhoneSystem system) async => (await _bound(system.sessionKey)).sessionId;

  /// Whether a session is signed in with [system] here now.
  bool isBound(PhoneSystem system) => _accounts[system.sessionKey]?.sessionId != null;

  /// Whether [sessionId] is still the session [system] is signed in with.
  Future<bool> isSession(PhoneSystem system, String sessionId) async =>
      (await _bound(system.sessionKey)).sessionId == sessionId;

  Future<CookieJar> session(PhoneSystem system) async =>
      CookieJar.decode(await _withDeadline(() => secrets.read(system.sessionKey)));

  Future<void> saveSession(PhoneSystem system, CookieJar cookies) {
    _account(system.sessionKey)
      ..known = true
      ..sessionId = null
      ..keyId = null;
    return _queue(
      system.sessionKey,
      const _Gone(),
      () => cookies.hasSession ? secrets.write(system.sessionKey, cookies.encode()) : secrets.delete(system.sessionKey),
    );
  }

  /// Ends the session of [system] here: from now on, also after a new
  /// start, nothing hands its pair out again. With [sessionId], only that
  /// session: when a newer sign-in replaced it, the account is left alone
  /// and the answer is false; `''` stands for a sign-out that found no
  /// pair. Remembered before anything is deleted ([deleteEnded] deletes).
  Future<bool> endSession(PhoneSystem system, {String? sessionId, bool askStore = true}) async {
    // Without the store: a session this process has not read yet is the one signed in here, since a
    // sign-in in this process would have made it known (#1833)
    final account = askStore ? await _bound(system.sessionKey) : _account(system.sessionKey);
    if (!account.known) account.known = true;
    final ended = account.sessionId;
    if (sessionId != null && ended != null && ended != sessionId) return false;
    // A new sign-in on its way to the store stays; until it is committed,
    // readers get nothing.
    account
      ..sessionId = null
      ..keyId = null
      ..before = null
      ..pending = const _Gone();
    try {
      await _editPending((pending) {
        pending[system.sessionKey] = ended ?? sessionId ?? '';
        return true;
      });
    } on Object {
      // Readers in this process get nothing all the same (pending).
    }
    return true;
  }

  /// Deletes the ended session's item of [system] ([endSession] first).
  /// Done when the store deleted it; one it refuses (or that takes longer
  /// than [storeDeadline]) throws [SessionDeleteFailed], Settings says so,
  /// and the delete is tried again ([retryDeletes]), also at the next
  /// start.
  Future<void> deleteEnded(PhoneSystem system) async {
    // Not deleted because a new sign-in's pair is on its way to the store:
    // the ended mark stays until that sign-in is committed (which clears
    // it), and the delete is tried again in case the sign-in fails.
    var heldBack = false;
    try {
      final account = _account(system.sessionKey);
      await _queue(system.sessionKey, const _Gone(), () async {
        // A new sign-in's pair stored meanwhile stays.
        if (account.sessionId == null && account.staged == null) {
          await secrets.delete(system.sessionKey);
        } else if (account.staged != null) {
          heldBack = true;
        }
      });
    } on Object catch (error) {
      _setFailed(system.id, true);
      _scheduleRetry();
      throw SessionDeleteFailed(
        error is TimeoutException ? SessionDeleteFailed.storeTimedOut : SessionDeleteFailed.storeRefused,
      );
    }
    if (heldBack) {
      _scheduleRetry();
      return;
    }
    // A sign-in after the sign-out keeps its own record out of the way.
    if (!isBound(system)) {
      await _editPending((pending) => pending.remove(system.sessionKey) != null).catchError((Object _) {});
    }
    _setFailed(system.id, false);
  }

  /// [endSession] and [deleteEnded] in one. A refused delete throws
  /// [SessionDeleteFailed]; the session has ended all the same.
  Future<bool> forgetSession(PhoneSystem system, {String? sessionId}) async {
    if (!await endSession(system, sessionId: sessionId)) return false;
    await deleteEnded(system);
    return true;
  }

  /// Deletes [key] of the phone system [systemId] in the secret store (its SIP sign-in and
  /// such): one the store refuses is tried again ([retryDeletes]), also at
  /// the next start, and Settings says so. False when it is not deleted yet.
  Future<bool> deleteSecret(String systemId, String key) async {
    try {
      await _withDeadline(() => secrets.delete(key));
      return true;
    } on Object {
      _setFailed(systemId, true);
      try {
        await _editSecrets((pending) {
          pending[key] = systemId;
          return true;
        });
      } on Object {
        // Tried again in this process all the same.
      }
      _scheduleRetry();
      return false;
    }
  }

  /// The phone systems with something of an ended session still in the
  /// store, by id.
  final ValueNotifier<Set<String>> deleteFailures = ValueNotifier(const {});

  /// The preference that remembers the sessions that ended here, until their
  /// item is deleted or replaced: `{session key: ended session id}` (`''`
  /// for one with no pair found). A read never hands out an ended pair.
  static const pendingDeletesKey = 'phone_systems.pending_deletes';

  /// The session of [system] that ended here and whose pair may still be
  /// in the store; `''` when the sign-out found none.
  Future<String?> endedSessionOf(PhoneSystem system) async => (await _endedSessions())[system.sessionKey];

  /// The other secrets of ended sessions the store would not delete yet:
  /// `{secret key: phone system id}`.
  static const pendingSecretsKey = 'phone_systems.pending_secret_deletes';

  Future<Map<String, String>> _endedSessions() => _readMap(pendingDeletesKey);

  Future<Map<String, String>> _readMap(String prefKey) async {
    try {
      final raw = await preferences.getString(prefKey);
      if (raw == null || raw.isEmpty) return {};
      return (jsonDecode(raw) as Map<String, Object?>).map((k, v) => MapEntry(k, v is String ? v : ''));
    } on Object {
      return {};
    }
  }

  /// Changes the remembered deletes one after the other.
  final _pendingEdits = _Serial();

  Future<void> _editMap(String prefKey, bool Function(Map<String, String> pending) edit) => _pendingEdits.run(() async {
    final pending = await _readMap(prefKey);
    if (edit(pending)) await preferences.setString(prefKey, jsonEncode(pending));
  });

  Future<void> _editPending(bool Function(Map<String, String> pending) edit) => _editMap(pendingDeletesKey, edit);

  Future<void> _editSecrets(bool Function(Map<String, String> pending) edit) => _editMap(pendingSecretsKey, edit);

  void _setFailed(String id, bool failed) {
    final now = deleteFailures.value;
    if (now.contains(id) == failed) return;
    deleteFailures.value = failed ? {...now, id} : ({...now}..remove(id));
  }

  /// How long after a refused delete it is tried again; it doubles up to
  /// ten minutes.
  final Duration deleteRetry;
  Timer? _retryTimer;
  int _retries = 0;

  void _scheduleRetry() {
    if (_retryTimer?.isActive ?? false) return;
    final wait = deleteRetry * (1 << _retries.clamp(0, 5));
    _retryTimer = Timer(wait > const Duration(minutes: 10) ? const Duration(minutes: 10) : wait, () {
      _retries++;
      unawaited(retryDeletes());
    });
  }

  /// Tries the deletes the store refused again, when it takes them without
  /// asking the person: the ended session's pair goes, unless a new sign-in
  /// stored its own since, and the other secrets left behind.
  Future<void> retryDeletes() async {
    final ended = await _endedSessions();
    final secretsLeft = await _readMap(pendingSecretsKey);
    if (ended.isEmpty && secretsLeft.isEmpty) return;
    bool open;
    try {
      open = await secretsUnlocked();
    } on Object {
      open = false;
    }
    if (!open) {
      _scheduleRetry();
      return;
    }
    var failed = false;
    for (final MapEntry(key: key, value: sessionId) in ended.entries) {
      final id = key.startsWith('session.') ? key.substring('session.'.length) : key;
      try {
        final account = await _bound(key);
        final now = account.sessionId;
        if (account.staged != null) {
          // A new sign-in's write is under way: tried again after it.
          failed = true;
          continue;
        }
        if (now == null || now == sessionId) {
          account
            ..sessionId = null
            ..keyId = null;
          await _queue(key, const _Gone(), () async {
            if (account.sessionId == null && account.staged == null) await secrets.delete(key);
          });
          await _editPending((p) => p.remove(key) != null);
          if (sessionId.isNotEmpty) await onEndedDeleted?.call(id, sessionId);
        }
        if (!secretsLeft.containsValue(id)) _setFailed(id, false);
      } on Object {
        failed = true;
      }
    }
    for (final MapEntry(key: key, value: id) in secretsLeft.entries) {
      try {
        await _withDeadline(() => secrets.delete(key));
        await _editSecrets((p) => p.remove(key) != null);
        if (!ended.containsKey('session.$id')) _setFailed(id, false);
      } on Object {
        failed = true;
      }
    }
    if (failed) {
      _scheduleRetry();
    } else {
      _retries = 0;
    }
  }

  void dispose() {
    _retryTimer?.cancel();
    deleteFailures.dispose();
  }
}

/// A renewed pair [PhoneSystemsRepository.saveAppSession] holds for readers
/// but has not stored, because a new sign-in's pair is on its way to the
/// store: the caller keeps it and writes it again.
class SessionPairHeld implements Exception {
  const SessionPairHeld();

  @override
  String toString() => 'SessionPairHeld';
}

/// A delete the secret store refused: the session has ended here all the
/// same, and the delete is tried again. It carries a fixed reason, never
/// the store's own text.
class SessionDeleteFailed implements Exception {
  const SessionDeleteFailed(this.reason);

  /// The store refused the delete.
  static const storeRefused = 'store_refused';

  /// The store did not answer within the deadline.
  static const storeTimedOut = 'store_timed_out';

  final String reason;

  @override
  String toString() => 'SessionDeleteFailed: $reason';
}

/// What [PhoneSystemsRepository.appSession] reads for a deleted pair the
/// store may still hold.
class _Gone {
  const _Gone();
}

class _Account {
  /// Whether [sessionId] and [keyId] are known in this process.
  bool known = false;

  /// The session this account is signed in with here; null when signed out.
  String? sessionId;
  String? keyId;

  /// What readers get until the store has taken the newest write or delete.
  Object? pending;
  int queued = 0;
  final serial = _Serial();

  /// A new sign-in's pair on its way to the store, and the pair readers
  /// keep getting until it is committed.
  AppSessionCredentials? staged;
  AppSessionCredentials? before;
}

/// Runs operations one after the other. It holds no future while idle, so
/// the next operation starts in the caller's own zone.
class _Serial {
  Future<void>? _tail;

  Future<void> run(Future<void> Function() op) {
    final previous = _tail;
    final result = previous == null ? op() : previous.then((_) => op());
    late final Future<void> done;
    done = result.then((_) {}, onError: (Object _) {}).whenComplete(() {
      if (identical(_tail, done)) _tail = null;
    });
    _tail = done;
    return result;
  }
}
