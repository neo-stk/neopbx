import 'dart:async';

import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/core/api/app_session.dart';
import 'package:neopbx/core/api/server_address.dart';
import 'package:neopbx/core/phone_systems/phone_system.dart';
import 'package:neopbx/core/phone_systems/phone_systems_repository.dart';
import 'package:neopbx/core/storage/stores.dart';

import '../../support/memory_install_key.dart';
import '../../support/refresh_server.dart';

/// A keyring that refuses writes while [locked] and deletes while
/// [refuseDeletes], and holds each write or delete while [holds] has one.
class _Keyring extends MemorySecretStore implements SecretStoreLock {
  bool locked = false;
  bool refuseDeletes = false;

  /// How many of the next writes the keyring refuses.
  int refuseWrites = 0;

  /// The keyring refuses every write of the pair with this refresh token.
  String? refuseToken;

  /// Held writes and deletes, in the order they came; each waits for its
  /// own completer.
  final holds = <Completer<void>>[];
  bool holding = false;

  /// What reached the store, in order: `write npr_2`, `delete`.
  final log = <String>[];

  Future<void> _hold() async {
    if (!holding) return;
    final hold = Completer<void>();
    holds.add(hold);
    await hold.future;
  }

  @override
  Future<void> write(String key, String value) async {
    await _hold();
    if (locked) throw StateError('keyring locked');
    if (refuseToken != null && AppSessionCredentials.decode(value)?.refreshToken == refuseToken) {
      throw StateError('unlock prompt dismissed');
    }
    if (refuseWrites > 0) {
      refuseWrites--;
      throw StateError('unlock prompt dismissed');
    }
    log.add('write ${AppSessionCredentials.decode(value)?.refreshToken}');
    await super.write(key, value);
  }

  @override
  Future<void> delete(String key) async {
    await _hold();
    if (refuseDeletes) throw StateError('unlock prompt dismissed');
    log.add('delete');
    await super.delete(key);
  }

  @override
  Future<bool> isUnlocked() async => !locked && !refuseDeletes;
}

AppSessionCredentials _pair(int n, {String session = 'app-sess-1', String key = 'key-1'}) => AppSessionCredentials(
  sessionId: session,
  keyId: key,
  accessToken: 'npa_$n',
  refreshToken: 'npr_$n',
  accessExpiresAt: DateTime.utc(2026, 12, 10, 9, 10),
  refreshExpiresAt: DateTime.utc(2027, 3, 10),
);

/// Lets every queued write and delete that can run, run.
Future<void> _settle() => pumpEventQueue();

void main() {
  final system = PhoneSystem(
    id: 'sys-1',
    address: ServerAddress.stored('https://pbx.fernhill.example')!,
    name: 'Fernhill IT',
    signedIn: true,
  );
  late _Keyring keyring;
  late MemoryPreferencesStore prefs;
  late PhoneSystemsRepository repo;

  String? stored() => AppSessionCredentials.decode(keyring.values[system.sessionKey])?.refreshToken;

  setUp(() async {
    keyring = _Keyring();
    prefs = MemoryPreferencesStore();
    repo = PhoneSystemsRepository(preferences: prefs, secrets: keyring);
    addTearDown(repo.dispose);
    await repo.signInAppSession(system, _pair(1));
    keyring.log.clear();
  });

  test('a pair the keyring refused is what every reader gets, not the spent stored one (#1157)', () async {
    keyring.locked = true;
    expect(await repo.saveAppSession(system, _pair(2)).then((_) => 'stored', onError: (_) => 'refused'), 'refused');
    // The sign-out and a new connection read the session here; the stored
    // pair's refresh token is spent on the server.
    expect((await repo.appSession(system))!.refreshToken, 'npr_2');

    keyring.locked = false;
    expect(await repo.saveAppSession(system, _pair(3)), isTrue);
    expect((await repo.appSession(system))!.refreshToken, 'npr_3');
    expect(stored(), 'npr_3');
  });

  test('a sign-out waits for a write still at the keyring, and then deletes: done only after the delete', () async {
    keyring.holding = true;
    final writing = repo.saveAppSession(system, _pair(2));
    await _settle();
    expect((await repo.appSession(system))!.refreshToken, 'npr_2');

    var done = false;
    final signingOut = repo.forgetSession(system).whenComplete(() => done = true);
    await _settle();
    expect(await repo.appSession(system), isNull, reason: 'signed out for every reader at once');
    expect(done, isFalse, reason: 'the delete has not gone through yet');

    keyring.holding = false;
    keyring.holds.removeAt(0).complete();
    await writing;
    expect(await signingOut, isTrue);
    expect(keyring.log, ['write npr_2', 'delete']);
    expect(keyring.values.containsKey(system.sessionKey), isFalse);
    expect(await repo.appSession(system), isNull);
  });

  test('an older write and a newer one land in order, and a sign-out after them leaves nothing (#1191)', () async {
    keyring.holding = true;
    final first = repo.saveAppSession(system, _pair(2));
    final second = repo.saveAppSession(system, _pair(3));
    final signingOut = repo.forgetSession(system);
    await _settle();
    expect(keyring.holds, hasLength(1), reason: 'one write at the keyring at a time');

    // The keyring opens: each op goes in its turn.
    keyring.holding = false;
    keyring.holds.removeAt(0).complete();
    await Future.wait([first, second, signingOut]);
    await _settle();
    expect(keyring.log, ['write npr_2', 'write npr_3', 'delete']);
    expect(keyring.values.containsKey(system.sessionKey), isFalse);
  });

  test('a sign-in after the sign-out keeps its pair, also when the old delete lands late', () async {
    keyring.holding = true;
    final signingOut = repo.forgetSession(system);
    await _settle();
    keyring.holding = false;
    final signingIn = repo.signInAppSession(system, _pair(10, session: 'app-sess-2', key: 'key-2'));
    keyring.holds.removeAt(0).complete();
    await Future.wait([signingOut, signingIn]);
    expect(keyring.log, ['delete', 'write npr_10']);
    expect(stored(), 'npr_10');
  });

  test('a cleanup for the session before, started after the next sign-in, leaves the new one alone', () async {
    await repo.signInAppSession(system, _pair(10, session: 'app-sess-2', key: 'key-2'));
    expect(await repo.forgetSession(system, sessionId: 'app-sess-1'), isFalse);
    expect(stored(), 'npr_10');
    expect(repo.boundKeyId(system), 'key-2');
    expect(repo.isBound(system), isTrue);
  });

  test(
    'a renewal of a session that ended here is not stored: not after the sign-out, not over the next sign-in',
    () async {
      await repo.forgetSession(system, sessionId: 'app-sess-1');
      expect(await repo.saveAppSession(system, _pair(2)), isFalse);
      expect(keyring.values.containsKey(system.sessionKey), isFalse);
      expect(await repo.appSession(system), isNull);

      await repo.signInAppSession(system, _pair(10, session: 'app-sess-2', key: 'key-2'));
      expect(await repo.saveAppSession(system, _pair(3)), isFalse);
      expect(stored(), 'npr_10');
      expect(await repo.saveAppSession(system, _pair(11, session: 'app-sess-2', key: 'key-2')), isTrue);
      expect(stored(), 'npr_11');
    },
  );

  test('after a new start, renewals of the stored session are stored', () async {
    final again = PhoneSystemsRepository(preferences: prefs, secrets: keyring);
    addTearDown(again.dispose);
    expect(await again.saveAppSession(system, _pair(2)), isTrue);
    expect(stored(), 'npr_2');
    expect(await again.saveAppSession(system, _pair(3, session: 'app-sess-9')), isFalse);
    expect(stored(), 'npr_2');
  });

  test('a delete the keyring refuses: signed out all the same, tried again, also after a new start', () async {
    keyring.refuseDeletes = true;
    await expectLater(repo.forgetSession(system, sessionId: 'app-sess-1'), throwsA(isA<SessionDeleteFailed>()));
    expect(await repo.appSession(system), isNull, reason: 'the ended session is not read again');
    expect(repo.isBound(system), isFalse);
    expect(repo.deleteFailures.value, {'sys-1'});
    expect(stored(), 'npr_1', reason: 'still in the keyring');

    // Still refused: nothing changes, and no prompt while it is locked.
    await repo.retryDeletes();
    expect(stored(), 'npr_1');
    expect(keyring.log, isEmpty);

    // A new start, with the keyring open now.
    keyring.refuseDeletes = false;
    final again = PhoneSystemsRepository(preferences: prefs, secrets: keyring);
    addTearDown(again.dispose);
    await again.retryDeletes();
    expect(keyring.values.containsKey(system.sessionKey), isFalse);
    expect(await prefs.getString(PhoneSystemsRepository.pendingDeletesKey), '{}');
  });

  test('the retry of a refused delete leaves a newer sign-in\'s pair', () async {
    keyring.refuseDeletes = true;
    await expectLater(repo.forgetSession(system, sessionId: 'app-sess-1'), throwsA(isA<SessionDeleteFailed>()));
    keyring.refuseDeletes = false;
    await repo.signInAppSession(system, _pair(10, session: 'app-sess-2', key: 'key-2'));
    expect(repo.deleteFailures.value, isEmpty);
    await repo.retryDeletes();
    expect(stored(), 'npr_10');

    // The same with the record read at a new start, the new pair stored by
    // the run before.
    await prefs.setString(PhoneSystemsRepository.pendingDeletesKey, '{"session.sys-1":"app-sess-1"}');
    final again = PhoneSystemsRepository(preferences: prefs, secrets: keyring);
    addTearDown(again.dispose);
    await again.retryDeletes();
    expect(stored(), 'npr_10');
  });

  test('the retry of a refused delete leaves a secret the next sign-in wrote again', () async {
    await keyring.write('push.sys-1', 'old');
    keyring.refuseDeletes = true;
    expect(await repo.deleteSecret('sys-1', 'push.sys-1'), isFalse);
    expect(repo.deleteFailures.value, {'sys-1'});
    keyring.refuseDeletes = false;
    await repo.keepSecret('push.sys-1');
    expect(repo.deleteFailures.value, isEmpty, reason: 'nothing is left behind any more');
    await keyring.write('push.sys-1', 'new');
    await repo.retryDeletes();
    expect(keyring.values['push.sys-1'], 'new');
  });

  test('Settings says that something is left behind until all of it is gone', () async {
    keyring.refuseDeletes = true;
    await expectLater(repo.forgetSession(system, sessionId: 'app-sess-1'), throwsA(isA<SessionDeleteFailed>()));
    for (final key in ['push.sys-1', 'sip.sys-1']) {
      await keyring.write(key, 'old');
      expect(await repo.deleteSecret('sys-1', key), isFalse);
    }
    await repo.keepSecret('push.sys-1');
    expect(repo.deleteFailures.value, {'sys-1'});
    keyring.refuseDeletes = false;
    await repo.retryDeletes();
    expect(repo.deleteFailures.value, isEmpty);
  });

  test('a session ended here is never read again, also by a new start, while its item is still there', () async {
    keyring.refuseDeletes = true;
    await expectLater(repo.forgetSession(system), throwsA(isA<SessionDeleteFailed>()));
    expect(stored(), 'npr_1', reason: 'the keyring kept it');
    expect(await repo.appSession(system), isNull);
    final again = PhoneSystemsRepository(preferences: prefs, secrets: keyring);
    addTearDown(again.dispose);
    expect(await again.appSession(system), isNull, reason: 'a new start reads the ended session as gone');
    expect(await again.saveAppSession(system, _pair(2)), isFalse);
  });

  test('the session is marked ended before the first delete reaches the keyring', () async {
    keyring.holding = true;
    final signingOut = repo.forgetSession(system);
    await _settle();
    expect(keyring.holds, hasLength(1), reason: 'the delete waits at the keyring');
    expect(await prefs.getString(PhoneSystemsRepository.pendingDeletesKey), '{"session.sys-1":"app-sess-1"}');
    // The app ends here (a crash, a power cut) before the delete lands.
    final again = PhoneSystemsRepository(preferences: prefs, secrets: keyring);
    addTearDown(again.dispose);
    expect(await again.appSession(system), isNull);
    keyring.holding = false;
    keyring.holds.removeAt(0).complete();
    await signingOut;
  });

  test('the ended mark stays until a new sign-in\'s write has gone through', () async {
    keyring.refuseDeletes = true;
    await expectLater(repo.forgetSession(system), throwsA(isA<SessionDeleteFailed>()));
    keyring.locked = true;
    await expectLater(repo.signInAppSession(system, _pair(10, session: 'app-sess-2', key: 'key-2')), throwsStateError);
    expect(await prefs.getString(PhoneSystemsRepository.pendingDeletesKey), '{"session.sys-1":"app-sess-1"}');
    expect(await repo.appSession(system), isNull);
    keyring.locked = false;
    await repo.signInAppSession(system, _pair(10, session: 'app-sess-2', key: 'key-2'));
    expect(await prefs.getString(PhoneSystemsRepository.pendingDeletesKey), '{}');
    expect((await repo.appSession(system))!.refreshToken, 'npr_10');
  });

  test('a keyring call that does not answer counts as refused, and the queue goes on', () async {
    final timed = PhoneSystemsRepository(
      preferences: prefs,
      secrets: keyring,
      storeDeadline: const Duration(milliseconds: 50),
    );
    addTearDown(timed.dispose);
    keyring.holding = true;
    expect(
      await timed.saveAppSession(system, _pair(2)).then((_) => 'stored', onError: (Object e) => '$e'),
      contains('TimeoutException'),
    );
    keyring.holding = false;
    expect(await timed.saveAppSession(system, _pair(3)), isTrue, reason: 'the next write is not stuck behind it');
    expect(stored(), 'npr_3');
    keyring.holds.removeAt(0).complete();
  });

  test('a delete past the deadline fails with a fixed reason and is tried again', () async {
    final timed = PhoneSystemsRepository(
      preferences: prefs,
      secrets: keyring,
      storeDeadline: const Duration(milliseconds: 50),
    );
    addTearDown(timed.dispose);
    keyring.holding = true;
    final failure = await timed.forgetSession(system).then<Object?>((_) => null, onError: (Object e) => e);
    expect(failure, isA<SessionDeleteFailed>());
    expect((failure! as SessionDeleteFailed).reason, SessionDeleteFailed.storeTimedOut);
    expect('$failure', 'SessionDeleteFailed: store_timed_out');
    expect(timed.deleteFailures.value, {'sys-1'});
    keyring.holding = false;
    keyring.holds.removeAt(0).complete();
    keyring.refuseDeletes = true;
    final refused = await timed.forgetSession(system).then<Object?>((_) => null, onError: (Object e) => e);
    expect('$refused', 'SessionDeleteFailed: store_refused', reason: 'never the store\'s own text');
  });

  test('a new sign-in\'s pair is handed out only when it is committed; the one before stays until then', () async {
    keyring.holding = true;
    final next = _pair(10, session: 'app-sess-2', key: 'key-2');
    final staging = repo.stageAppSession(system, next);
    await _settle();
    expect((await repo.appSession(system))!.refreshToken, 'npr_1', reason: 'the open connection keeps its pair');
    expect(repo.boundKeyId(system), 'key-1');
    // The open connection renews meanwhile: readers get it, and it does not
    // land on the new pair in the store; it is not reported stored.
    await expectLater(repo.saveAppSession(system, _pair(2)), throwsA(isA<SessionPairHeld>()));
    expect((await repo.appSession(system))!.refreshToken, 'npr_2');
    keyring.holding = false;
    keyring.holds.removeAt(0).complete();
    await staging;
    expect(stored(), 'npr_10');
    expect((await repo.appSession(system))!.refreshToken, 'npr_2', reason: 'not committed yet');
    await repo.commitAppSession(system, next);
    expect((await repo.appSession(system))!.refreshToken, 'npr_10');
    expect(repo.boundKeyId(system), 'key-2');
    expect(await repo.saveAppSession(system, _pair(3)), isFalse);
  });

  test(
    'a new sign-in\'s write the keyring refuses leaves the session before complete, its renewal still to store',
    () async {
      expect(await repo.saveAppSession(system, _pair(2)), isTrue);
      keyring.holding = true;
      final staging = repo.stageAppSession(system, _pair(10, session: 'app-sess-2', key: 'key-2'));
      await _settle();
      await expectLater(repo.saveAppSession(system, _pair(3)), throwsA(isA<SessionPairHeld>()));
      keyring.refuseWrites = 1;
      keyring.holding = false;
      keyring.holds.removeAt(0).complete();
      await expectLater(staging, throwsStateError);
      expect((await repo.appSession(system))!.refreshToken, 'npr_3', reason: 'readers keep the renewed pair');
      expect(repo.boundKeyId(system), 'key-1');
      await _settle();
      expect(stored(), 'npr_2', reason: 'not stored behind the renewal\'s back');
      // The renewal writes it again, as it does with any pair not stored.
      expect(await repo.saveAppSession(system, _pair(3)), isTrue);
      expect(stored(), 'npr_3');
    },
  );

  test(
    'a sign-out while a new sign-in waits at the keyring, that sign-in refused: a new start reads nothing',
    () async {
      final retrying = PhoneSystemsRepository(
        preferences: prefs,
        secrets: keyring,
        deleteRetry: const Duration(milliseconds: 20),
      );
      addTearDown(retrying.dispose);
      await retrying.signInAppSession(system, _pair(1));
      // A renewal's write waits at the unlock prompt; the person signs out,
      // then signs in again at the same address.
      keyring.holding = true;
      final renewal = retrying.saveAppSession(system, _pair(2));
      await _settle();
      expect(await retrying.endSession(system, sessionId: 'app-sess-1'), isTrue);
      final deleting = retrying.deleteEnded(system);
      await _settle();
      final staging = retrying.stageAppSession(system, _pair(10, session: 'app-sess-2', key: 'key-2'));
      await _settle();
      // The renewal lands; the new sign-in's write waits at the prompt past
      // the delete's first retry, then is refused.
      keyring.holds.removeAt(0).complete();
      await renewal;
      await deleting;
      await _settle();
      expect(keyring.holds, hasLength(1), reason: 'the new sign-in\'s write waits');
      await Future<void>.delayed(const Duration(milliseconds: 100));
      keyring
        ..holding = false
        ..refuseToken = 'npr_10';
      keyring.holds.removeAt(0).complete();
      await expectLater(staging, throwsStateError);
      expect(stored(), 'npr_2', reason: 'the delete waited for the new sign-in');
      expect(
        await prefs.getString(PhoneSystemsRepository.pendingDeletesKey),
        '{"session.sys-1":"app-sess-1"}',
        reason: 'the ended mark stays',
      );
      final again = PhoneSystemsRepository(preferences: prefs, secrets: keyring);
      addTearDown(again.dispose);
      expect(await again.appSession(system), isNull, reason: 'an ended session is never handed out again');

      // The delete is tried again and goes through.
      for (var i = 0; i < 50 && keyring.values.containsKey(system.sessionKey); i++) {
        await Future<void>.delayed(const Duration(milliseconds: 10));
      }
      expect(keyring.values.containsKey(system.sessionKey), isFalse);
    },
  );

  test('a renewal during a new sign-in\'s held write, both writes refused: stored once the keyring takes it, and a new start sends no spent token', () async {
    var now = DateTime.utc(2026, 12, 12, 9);
    final server = RefreshServer(() => now);
    final keys = MemoryInstallKeyStore();
    await keys.ensureKey('key-1');
    final first = server.pair();
    final r = PhoneSystemsRepository(preferences: prefs, secrets: keyring);
    addTearDown(r.dispose);
    await r.signInAppSession(system, first);
    final reasons = <AppSignOutReason>[];
    AppSessionManager manager(PhoneSystemsRepository repo, AppSessionCredentials initial) {
      final m = AppSessionManager(
        systemId: system.id,
        address: system.address,
        initialSession: initial,
        keyStore: keys,
        readStored: () => repo.appSession(system),
        writeStored: (next) => repo.saveAppSession(system, next),
        onRevoked: (reason, _) async => reasons.add(reason),
        sendRaw: server.send,
        clock: () => now,
        storeWait: const Duration(milliseconds: 50),
        storeRetry: const Duration(milliseconds: 10),
        storeUnlocked: keyring.isUnlocked,
      );
      addTearDown(m.dispose);
      return m;
    }

    // A new sign-in at the same address waits at the prompt.
    keyring.holding = true;
    final staging = r.stageAppSession(system, _pair(10, session: 'app-sess-2', key: 'key-2'));
    await _settle();
    keyring.holding = false;
    // The open connection renews meanwhile: the server spends its token.
    final app = manager(r, first);
    now = now.add(const Duration(minutes: 11));
    final renewed = await app.refresh();
    expect(app.hasUnsavedSession, isTrue, reason: 'held, not stored');

    // The prompt is dismissed: the new sign-in's write and the renewal's next
    // write are refused; a later one goes through.
    keyring.refuseWrites = 2;
    keyring.holds.single.complete();
    await expectLater(staging, throwsStateError);
    for (var i = 0; i < 200 && stored() != renewed.refreshToken; i++) {
      await Future<void>.delayed(const Duration(milliseconds: 10));
    }
    expect(stored(), renewed.refreshToken);

    // A new start sends the token the server holds, not a spent one.
    now = now.add(const Duration(minutes: 11));
    final again = PhoneSystemsRepository(preferences: prefs, secrets: keyring);
    addTearDown(again.dispose);
    await manager(again, (await again.appSession(system))!).refresh();
    expect(server.reuse, isFalse);
    expect(reasons, isEmpty);
  });

  test('a sign-out of the session before, during a new sign-in\'s write, leaves the new pair', () async {
    keyring.holding = true;
    final next = _pair(10, session: 'app-sess-2', key: 'key-2');
    final staging = repo.stageAppSession(system, next);
    await _settle();
    final signingOut = repo.forgetSession(system, sessionId: 'app-sess-1');
    await _settle();
    expect(await repo.appSession(system), isNull);
    keyring.holding = false;
    keyring.holds.removeAt(0).complete();
    await staging;
    await signingOut;
    await repo.commitAppSession(system, next);
    expect(stored(), 'npr_10');
    expect((await repo.appSession(system))!.refreshToken, 'npr_10');
    await repo.retryDeletes();
    expect(stored(), 'npr_10');
  });

  test('the retry runs by itself once the keyring takes it', () async {
    final timed = PhoneSystemsRepository(
      preferences: prefs,
      secrets: keyring,
      deleteRetry: const Duration(milliseconds: 10),
    );
    addTearDown(timed.dispose);
    keyring.refuseDeletes = true;
    await expectLater(timed.forgetSession(system), throwsA(isA<SessionDeleteFailed>()));
    keyring.refuseDeletes = false;
    await Future<void>.delayed(const Duration(milliseconds: 60));
    expect(keyring.values.containsKey(system.sessionKey), isFalse);
    expect(timed.deleteFailures.value, isEmpty);
  });
}
