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
    this.revokeOnServer,
    this.onRevokePaid,
  });

  /// Ends [pair]'s session at the server of [system]: true once the server answered that it ended or
  /// was no longer valid, false when it could not be asked (unreachable, no answer). For the revokes
  /// owed ([oweRevoke]).
  final Future<bool> Function(PhoneSystem system, AppSessionCredentials pair)? revokeOnServer;

  /// Called when an owed revoke is through or can no longer be made: its install key may go.
  final Future<void> Function(OwedRevoke revoke)? onRevokePaid;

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
      await _queue(key, null, () async {
        // A sign-out still owed to the server keeps its pair before this sign-in's replaces it
        try {
          await _keepOwedPair(key);
        } on Object {
          // The sign-in goes on; that sign-out ends with its refresh token
        }
        await secrets.write(key, session.encode());
      });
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
  /// out (#1833). Null when the store has none of [sessionId] (`''`: any but the session signed in
  /// here now or on its way to the store). The store is read in the account's queue, so no later
  /// sign-in's pair is read in place of the ended one.
  Future<AppSessionCredentials?> pairToEnd(
    PhoneSystem system, {
    required String sessionId,
    AppSessionCredentials? held,
  }) async {
    if (held != null && (sessionId.isEmpty || held.sessionId == sessionId)) return held;
    final account = _account(system.sessionKey);
    final read = account.toEnd ?? _readQueued(system.sessionKey);
    account.toEnd = null;
    final stored = await read;
    if (stored == null) return null;
    if (sessionId.isNotEmpty) return stored.sessionId == sessionId ? stored : null;
    if (stored.sessionId == account.sessionId || stored.sessionId == account.staged?.sessionId) return null;
    return stored;
  }

  /// The pair in the store under [key], read after every write and delete queued before.
  Future<AppSessionCredentials?> _readQueued(String key) {
    final result = Completer<AppSessionCredentials?>();
    unawaited(
      _account(key).serial.run(() async {
        try {
          result.complete(AppSessionCredentials.decode(await _withDeadline(() => secrets.read(key))));
        } on Object catch (error, stack) {
          result.completeError(error, stack);
        }
      }),
    );
    // Not every sign-out gets to ask for it (the app ends first)
    unawaited(result.future.then((_) {}, onError: (Object _) {}));
    return result.future;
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
  ///
  /// With [readPairToEnd], the stored pair is read for the server's sign-out ([pairToEnd]) in the
  /// account's queue in the same step: a sign-in that comes after the sign-out writes its pair only after
  /// that read (#1833).
  Future<bool> endSession(
    PhoneSystem system, {
    String? sessionId,
    bool askStore = true,
    bool readPairToEnd = false,
  }) async {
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
    if (readPairToEnd) account.toEnd = _readQueued(system.sessionKey);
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
          await _keepOwedPair(system.sessionKey);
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
  Future<bool> deleteSecret(String systemId, String key) => _secretDeletes.run(() async {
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
  });

  /// The deletes of [deleteSecret] and their retries, one after the other, so [keepSecret] comes
  /// before or after one, never during it.
  final _secretDeletes = _Serial();

  /// Whether the store still owes the delete of [key]: what it holds is of a sign-in that ended.
  Future<bool> deleteOwed(String key) async => (await _readMap(pendingSecretsKey)).containsKey(key);

  /// A new sign-in is about to write [key]: a delete still owed for it was for the sign-in before.
  Future<void> keepSecret(String key) => _secretDeletes.run(() async {
    String? id;
    await _editSecrets((p) => (id = p.remove(key)) != null);
    if (id case final id?) await _settled(id);
  });

  /// Settings no longer says that something of [id] is left behind, once nothing is.
  Future<void> _settled(String id) async {
    if ((await _endedSessions()).containsKey('session.$id')) return;
    if ((await _readMap(pendingSecretsKey)).containsValue(id)) return;
    _setFailed(id, false);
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

  /// Tries the deletes and the revokes owed again later ([retryDeletes]).
  void retryLater() => _scheduleRetry();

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
    final owed = await revokesOwed();
    if (ended.isEmpty && secretsLeft.isEmpty && owed.isEmpty) return;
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
            if (account.sessionId != null || account.staged != null) return;
            await _keepOwedPair(key);
            await secrets.delete(key);
          });
          await _editPending((p) => p.remove(key) != null);
          if (sessionId.isNotEmpty) await onEndedDeleted?.call(id, sessionId);
        }
        await _settled(id);
      } on Object {
        failed = true;
      }
    }
    for (final MapEntry(key: key, value: id) in secretsLeft.entries) {
      try {
        await _secretDeletes.run(() async {
          // Kept by a new sign-in since ([keepSecret])
          if (!await deleteOwed(key)) return;
          await _withDeadline(() => secrets.delete(key));
          await _editSecrets((p) => p.remove(key) != null);
        });
        await _settled(id);
      } on Object {
        failed = true;
      }
    }
    if (!await payRevokes()) failed = true;
    if (failed) {
      _scheduleRetry();
    } else {
      _retries = 0;
    }
  }

  /// The preference that holds the revokes owed: sign-outs whose session the server has not ended
  /// yet ([OwedRevoke]). The pair to end each with stays in the secret store, never here: in the
  /// session's item until it is deleted, then in an item of its own ([revokeItem]).
  static const revokesOwedKey = 'phone_systems.revokes_owed';

  /// The secret store item that keeps the pair of an owed revoke once the session's item is deleted.
  static String revokeItem(String systemId, String sessionId) => 'revoke.$systemId.$sessionId';

  /// The revokes owed as this process knows them while the preferences refuse to take them: a sign-out
  /// goes to the server, and is sent again, also without its note (#2479).
  List<OwedRevoke>? _owedNotSaved;

  /// The revokes owed, oldest first.
  Future<List<OwedRevoke>> revokesOwed() async {
    final notSaved = _owedNotSaved;
    if (notSaved != null) return notSaved;
    try {
      final raw = await preferences.getString(revokesOwedKey);
      if (raw == null || raw.isEmpty) return const [];
      return [
        for (final item in jsonDecode(raw) as List<Object?>) ?OwedRevoke.fromJson(item, allowPlainHttp: allowPlainHttp),
      ];
    } on Object {
      return const [];
    }
  }

  /// Changes the revokes owed. A write the preferences refuse leaves the change in this process, and the
  /// next change writes it with its own; with [mustSave] it throws and changes nothing.
  Future<void> _editOwed(List<OwedRevoke> Function(List<OwedRevoke> owed) edit, {bool mustSave = false}) =>
      _pendingEdits.run(() async {
        final next = edit([...await revokesOwed()]);
        try {
          if (next.isEmpty) {
            await preferences.remove(revokesOwedKey);
          } else {
            await preferences.setString(revokesOwedKey, jsonEncode([for (final r in next) r.toJson()]));
          }
          _owedNotSaved = null;
        } on Object {
          if (mustSave) rethrow;
          _owedNotSaved = List.unmodifiable(next);
        }
      });

  /// Records that the sign-out of [system]'s session [sessionId] (`''`: the one in its item) still has
  /// to be sent to the server, before the pair for it is read: whatever comes between (a dismissed
  /// unlock prompt, no server, the app ending), it is sent at the next start or retry until the server
  /// answered ([payRevokes]).
  Future<void> oweRevoke(PhoneSystem system, {required String sessionId, required String keyId}) => _editOwed(
    (owed) => [
      ...owed.where((r) => !(r.system.id == system.id && r.sessionId == sessionId)),
      OwedRevoke(system: system, sessionId: sessionId, keyId: keyId),
    ],
  );

  /// Keeps [pair] for its owed revoke in an item of its own, so the session's item can go.
  Future<void> keepToRevoke(PhoneSystem system, AppSessionCredentials pair) async {
    await _withDeadline(() => secrets.write(revokeItem(system.id, pair.sessionId), pair.encode()));
    await _editOwed(
      (owed) => [
        ...owed.where((r) => !(r.system.id == system.id && (r.sessionId.isEmpty || r.sessionId == pair.sessionId))),
        OwedRevoke(system: system, sessionId: pair.sessionId, keyId: pair.keyId, kept: true),
      ],
    );
  }

  /// The owed revoke of [system]'s session [sessionId] is through, or there is no pair left to make it
  /// with: its record and kept pair go. [also] drops the record of a sign-out that had no session id
  /// yet. [quiet]: the caller deletes the install key itself, after the session's item.
  Future<void> revokePaid(PhoneSystem system, String sessionId, {bool also = false, bool quiet = false}) async {
    final done = (await revokesOwed()).where(
      (r) => r.system.id == system.id && (r.sessionId == sessionId || also && r.sessionId.isEmpty),
    );
    for (final r in done.toList()) {
      if (r.kept) {
        try {
          await _withDeadline(() => secrets.delete(revokeItem(system.id, r.sessionId)));
        } on Object {
          // Unreadable for the app all the same; the record goes so it is not sent again
        }
      }
    }
    await _editOwed(
      (owed) => owed
          .where((r) => !(r.system.id == system.id && (r.sessionId == sessionId || also && r.sessionId.isEmpty)))
          .toList(),
    );
    if (quiet) return;
    for (final r in done) {
      await onRevokePaid?.call(r);
    }
  }

  /// Before the item [key] of an ended session is deleted: the pair of a revoke owed for it moves to
  /// an item of its own. A read or write the store refuses keeps the item (the delete is tried again);
  /// a record whose pair is not in the item has nothing left to end its session with and goes.
  Future<void> _keepOwedPair(String key) async {
    final id = key.startsWith('session.') ? key.substring('session.'.length) : key;
    final waiting = (await revokesOwed()).where((r) => r.system.id == id && !r.kept).toList();
    if (waiting.isEmpty) return;
    // Only the item of an ended session: never the pair of the session signed in now
    if ((await _endedSessions())[key] == null) return;
    final stored = AppSessionCredentials.decode(await secrets.read(key));
    if (stored != null && stored.sessionId == _accounts[key]?.sessionId) return;
    final match = stored == null
        ? null
        : waiting.where((r) => r.sessionId.isEmpty || r.sessionId == stored.sessionId).firstOrNull;
    if (stored != null && match != null) {
      await secrets.write(revokeItem(id, stored.sessionId), stored.encode());
    }
    await _editOwed(
      (owed) => [
        for (final r in owed)
          if (r.system.id != id || r.kept && r.sessionId != stored?.sessionId) r,
        if (stored != null && match != null)
          OwedRevoke(system: match.system, sessionId: stored.sessionId, keyId: stored.keyId, kept: true),
      ],
      // The item goes next: a note that still names it would find no pair after a restart
      mustSave: true,
    );
    for (final r in waiting) {
      if (!identical(r, match)) await onRevokePaid?.call(r);
    }
  }

  /// Sends the revokes owed whose pair the store gives without asking the person: true when none is
  /// left.
  ///
  /// One run at a time: the start, the retries and new connections share it, and a sign-out's own
  /// call waits for it ([revokeNow]), since two renewals of one refresh token read as its theft.
  Future<bool> payRevokes() => _paying ??= _revokes.run(_payRevokes).whenComplete(() => _paying = null);

  final _revokes = _Serial();
  Future<bool>? _paying;

  Future<bool> _payRevokes() async {
    final send = revokeOnServer;
    final owed = await revokesOwed();
    if (owed.isEmpty) return true;
    if (send == null) return false;
    var left = false;
    for (final r in owed) {
      try {
        if (!await secretsUnlocked()) return false;
        final pair = await _owedPair(r);
        // Nothing left to end it with, or ended by the server by now
        if (pair == null || _expired(pair)) {
          await revokePaid(r.system, r.sessionId, also: pair != null);
          continue;
        }
        if (await send(r.system, pair)) {
          await revokePaid(r.system, pair.sessionId, also: true);
        } else {
          left = true;
        }
      } on Object {
        left = true;
      }
    }
    return !left;
  }

  /// Sends the sign-out of [pair]'s session now, after any run of [payRevokes]: true when it stays
  /// owed, with [pair] kept for it. One such a run sent meanwhile is not sent again.
  Future<bool> revokeNow(PhoneSystem system, AppSessionCredentials pair) => _revokes.run(() async {
    final send = revokeOnServer;
    final owed = (await revokesOwed()).any(
      (r) => r.system.id == system.id && (r.sessionId.isEmpty || r.sessionId == pair.sessionId),
    );
    if (!owed) return false;
    if (_expired(pair) || send != null && await send(system, pair)) {
      await revokePaid(system, pair.sessionId, also: true, quiet: true);
      return false;
    }
    try {
      // The pair a renewal on the way kept is newer: it stays
      if (!(await revokesOwed()).any((r) => r.system.id == system.id && r.sessionId == pair.sessionId && r.kept)) {
        await keepToRevoke(system, pair);
      }
    } on Object {
      // The record stays: the pair is kept from the session's item before that is deleted
    }
    return true;
  });

  /// Whether the server has ended [pair]'s session by itself: its refresh token ran out.
  static bool _expired(AppSessionCredentials pair) => !pair.refreshExpiresAt.isAfter(DateTime.now());

  /// The pair to end [r]'s session with: its own item, or the ended session's item it is still in;
  /// null when neither has it (nothing to end it with).
  Future<AppSessionCredentials?> _owedPair(OwedRevoke r) async {
    if (r.kept) {
      return AppSessionCredentials.decode(
        await _withDeadline(() => secrets.read(revokeItem(r.system.id, r.sessionId))),
      );
    }
    final key = r.system.sessionKey;
    // The item is no longer the ended session's: deleted, or a new sign-in's
    if ((await _endedSessions())[key] == null) return null;
    final stored = await _readQueued(key);
    if (stored == null || r.sessionId.isNotEmpty && stored.sessionId != r.sessionId) return null;
    final account = _accounts[key];
    if (account != null && (stored.sessionId == account.sessionId || stored.sessionId == account.staged?.sessionId)) {
      return null;
    }
    return stored;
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

/// A sign-out whose session the server has not ended yet: the phone system as it was then, the
/// session (`''` until its pair was read) and its install key. The pair to end it with is in the
/// secret store; [kept] says it is in an item of its own.
@immutable
class OwedRevoke {
  const OwedRevoke({required this.system, required this.sessionId, required this.keyId, this.kept = false});

  final PhoneSystem system;
  final String sessionId;
  final String keyId;
  final bool kept;

  Map<String, Object?> toJson() => {'system': system.toJson(), 'session_id': sessionId, 'key_id': keyId, 'kept': kept};

  static OwedRevoke? fromJson(Object? raw, {bool allowPlainHttp = false}) {
    if (raw is! Map<String, Object?>) return null;
    final system = raw['system'];
    final parsed = system is Map<String, Object?> ? PhoneSystem.fromJson(system, allowPlainHttp: allowPlainHttp) : null;
    final sessionId = raw['session_id'];
    final keyId = raw['key_id'];
    if (parsed == null || sessionId is! String || keyId is! String) return null;
    return OwedRevoke(system: parsed, sessionId: sessionId, keyId: keyId, kept: raw['kept'] == true);
  }
}

class _Account {
  /// Whether [sessionId] and [keyId] are known in this process.
  bool known = false;

  /// The sign-out's read of the stored pair, queued when the session ended ([PhoneSystemsRepository.pairToEnd]).
  Future<AppSessionCredentials?>? toEnd;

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

  Future<T> run<T>(Future<T> Function() op) {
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
