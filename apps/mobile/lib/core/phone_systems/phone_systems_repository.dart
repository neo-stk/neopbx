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
  });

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

  /// The newest pair of [system]. A pair the secret store has not taken yet
  /// (a locked keyring, a write that waits for its unlock prompt) comes
  /// first: the server has spent the refresh token of the stored pair, so
  /// every reader in this process (a new connection, the sign-out) gets this
  /// one instead. After a sign-out whose delete has not gone through yet,
  /// there is none.
  Future<AppSessionCredentials?> appSession(PhoneSystem system) => _read(system.sessionKey);

  Future<AppSessionCredentials?> _read(String key) async {
    final pending = _accounts[key]?.pending;
    if (pending is AppSessionCredentials) return pending;
    if (pending is _Gone) return null;
    return AppSessionCredentials.decode(await secrets.read(key));
  }

  Future<bool> hasLegacyCookieSession(PhoneSystem system) async =>
      AppSessionCredentials.isLegacyCookieSession(await secrets.read(system.sessionKey));

  /// Whether a write to the secret store would go through without asking
  /// the person (#1190); a store that never asks always would.
  Future<bool> secretsUnlocked() async {
    final store = secrets;
    return store is SecretStoreLock ? store.isUnlocked() : true;
  }

  /// Runs [op] after every write and delete queued before it for [key], so
  /// a write that waits for the keyring's unlock prompt can't land after a
  /// sign-out, nor a sign-out's delete after the next sign-in. [value] is
  /// what readers get until the store has it: a pair, or [_Gone].
  Future<void> _queue(String key, Object value, Future<void> Function() op) {
    final account = _account(key);
    final n = ++account.queued;
    account.pending = value;
    final run = account.tail.then((_) async {
      await op();
      // The store holds the newest state; a newer op keeps its own.
      if (account.queued == n) account.pending = null;
    });
    account.tail = run.then((_) {}, onError: (_) {});
    return run;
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

  /// Stores the pair of a new sign-in: from now on this account belongs to
  /// its session, and saves and sign-outs for another session pass it by.
  Future<void> signInAppSession(PhoneSystem system, AppSessionCredentials session) {
    _account(system.sessionKey)
      ..known = true
      ..sessionId = session.sessionId
      ..keyId = session.keyId;
    _dropPendingDelete(system);
    return _queue(system.sessionKey, session, () => secrets.write(system.sessionKey, session.encode()));
  }

  /// Stores a renewed pair of the session [system] is signed in with. A pair
  /// of a session that ended here (signed out, or replaced by a new sign-in)
  /// is not stored: false.
  Future<bool> saveAppSession(PhoneSystem system, AppSessionCredentials session) async {
    final account = await _bound(system.sessionKey);
    if (account.sessionId != session.sessionId || account.keyId != session.keyId) return false;
    await _queue(system.sessionKey, session, () => secrets.write(system.sessionKey, session.encode()));
    return true;
  }

  /// The install key of the session [system] is signed in with here, null
  /// when signed out or not read yet.
  String? boundKeyId(PhoneSystem system) => _accounts[system.sessionKey]?.keyId;

  /// Whether a session is signed in with [system] here now.
  bool isBound(PhoneSystem system) => _accounts[system.sessionKey]?.sessionId != null;

  Future<CookieJar> session(PhoneSystem system) async => CookieJar.decode(await secrets.read(system.sessionKey));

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

  /// Ends the session of [system] here and deletes its pair. With
  /// [sessionId], only that session's: when a newer sign-in replaced it, the
  /// account is left alone and the answer is false; `''` stands for a sign-out
  /// that found no pair. Completes when the delete went through. A delete the
  /// store refuses throws [SessionDeleteFailed]; the session has ended all the
  /// same, readers get no pair, and the delete is tried again
  /// ([retryDeletes]).
  Future<bool> forgetSession(PhoneSystem system, {String? sessionId}) async {
    final account = await _bound(system.sessionKey);
    final ended = account.sessionId;
    if (sessionId != null && ended != null && ended != sessionId) return false;
    account
      ..sessionId = null
      ..keyId = null;
    try {
      await _queue(system.sessionKey, const _Gone(), () => secrets.delete(system.sessionKey));
    } on Object catch (error) {
      await _addPendingDelete(system, ended ?? sessionId ?? '');
      throw SessionDeleteFailed(error);
    }
    _dropPendingDelete(system);
    return true;
  }

  /// The phone systems whose ended session is still in the store, by id.
  final ValueNotifier<Set<String>> deleteFailures = ValueNotifier(const {});

  /// The preference that remembers deletes the store refused, so the next
  /// start tries them again: `{session key: ended session id}`.
  static const pendingDeletesKey = 'phone_systems.pending_deletes';

  Future<Map<String, String>> _pendingDeletes() async {
    try {
      final raw = await preferences.getString(pendingDeletesKey);
      if (raw == null || raw.isEmpty) return {};
      return (jsonDecode(raw) as Map<String, Object?>).map((k, v) => MapEntry(k, v is String ? v : ''));
    } on Object {
      return {};
    }
  }

  /// Changes the remembered deletes one after the other.
  Future<void> _pendingEdits = Future.value();

  Future<void> _editPending(bool Function(Map<String, String> pending) edit) {
    final run = _pendingEdits.then((_) async {
      final pending = await _pendingDeletes();
      if (edit(pending)) await preferences.setString(pendingDeletesKey, jsonEncode(pending));
    });
    _pendingEdits = run.then((_) {}, onError: (_) {});
    return run;
  }

  void _setFailed(String id, bool failed) {
    final now = deleteFailures.value;
    if (now.contains(id) == failed) return;
    deleteFailures.value = failed ? {...now, id} : ({...now}..remove(id));
  }

  Future<void> _addPendingDelete(PhoneSystem system, String sessionId) async {
    _setFailed(system.id, true);
    try {
      await _editPending((pending) {
        pending[system.sessionKey] = sessionId;
        return true;
      });
    } on Object {
      // Tried again in this process all the same.
    }
    _scheduleRetry();
  }

  void _dropPendingDelete(PhoneSystem system) {
    _setFailed(system.id, false);
    unawaited(_editPending((pending) => pending.remove(system.sessionKey) != null).catchError((Object _) {}));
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
  /// stored its own since.
  Future<void> retryDeletes() async {
    final pending = await _pendingDeletes();
    if (pending.isEmpty) return;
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
    for (final MapEntry(key: key, value: ended) in pending.entries) {
      final id = key.startsWith('session.') ? key.substring('session.'.length) : key;
      try {
        final account = await _bound(key);
        final now = account.sessionId;
        if (now == null || now == ended) {
          // Signed out here (also when the store still holds the ended
          // session's pair, read at this start): the pair goes.
          account
            ..sessionId = null
            ..keyId = null;
          await _queue(key, const _Gone(), () async {
            if (account.sessionId == null) await secrets.delete(key);
          });
        }
        await _editPending((p) => p.remove(key) != null);
        _setFailed(id, false);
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

/// A delete the secret store refused: the session has ended here all the
/// same, and the delete is tried again.
class SessionDeleteFailed implements Exception {
  const SessionDeleteFailed(this.error);

  final Object error;

  @override
  String toString() => 'SessionDeleteFailed: $error';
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
  Future<void> tail = Future.value();
}
