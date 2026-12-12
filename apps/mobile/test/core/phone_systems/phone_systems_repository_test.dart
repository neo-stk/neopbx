import 'dart:async';

import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/core/api/app_session.dart';
import 'package:neopbx/core/api/server_address.dart';
import 'package:neopbx/core/phone_systems/phone_system.dart';
import 'package:neopbx/core/phone_systems/phone_systems_repository.dart';
import 'package:neopbx/core/storage/stores.dart';

/// A keyring that refuses writes while [locked] and deletes while
/// [refuseDeletes], and holds each write or delete while [holds] has one.
class _Keyring extends MemorySecretStore implements SecretStoreLock {
  bool locked = false;
  bool refuseDeletes = false;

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
