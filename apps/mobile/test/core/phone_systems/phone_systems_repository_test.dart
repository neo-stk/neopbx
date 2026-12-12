import 'dart:async';

import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/core/api/app_session.dart';
import 'package:neopbx/core/api/server_address.dart';
import 'package:neopbx/core/phone_systems/phone_system.dart';
import 'package:neopbx/core/phone_systems/phone_systems_repository.dart';
import 'package:neopbx/core/storage/stores.dart';

/// A keyring that refuses writes while [locked], or holds them on [hold].
class _Keyring extends MemorySecretStore {
  bool locked = false;
  Completer<void>? hold;

  @override
  Future<void> write(String key, String value) async {
    await hold?.future;
    if (locked) throw StateError('keyring locked');
    await super.write(key, value);
  }
}

AppSessionCredentials _pair(int n) => AppSessionCredentials(
  sessionId: 'app-sess-1',
  keyId: 'key-1',
  accessToken: 'npa_$n',
  refreshToken: 'npr_$n',
  accessExpiresAt: DateTime.utc(2026, 12, 10, 9, 10),
  refreshExpiresAt: DateTime.utc(2027, 3, 10),
);

void main() {
  final system = PhoneSystem(
    id: 'sys-1',
    address: ServerAddress.stored('https://pbx.fernhill.example')!,
    name: 'Fernhill IT',
    signedIn: true,
  );
  late _Keyring keyring;
  late PhoneSystemsRepository repo;

  setUp(() async {
    keyring = _Keyring();
    repo = PhoneSystemsRepository(preferences: MemoryPreferencesStore(), secrets: keyring);
    await repo.saveAppSession(system, _pair(1));
  });

  test('a pair the keyring refused is what every reader gets, not the spent stored one (#1157)', () async {
    keyring.locked = true;
    await expectLater(repo.saveAppSession(system, _pair(2)), throwsStateError);
    // The sign-out and a new connection read the session here; the stored
    // pair's refresh token is spent on the server.
    expect((await repo.appSession(system))!.refreshToken, 'npr_2');

    keyring.locked = false;
    await repo.saveAppSession(system, _pair(3));
    expect((await repo.appSession(system))!.refreshToken, 'npr_3');
    expect(AppSessionCredentials.decode(keyring.values[system.sessionKey])!.refreshToken, 'npr_3');
  });

  test('a write still waiting for the keyring is read as the newest pair, and a sign-out drops it', () async {
    keyring.hold = Completer<void>();
    final writing = repo.saveAppSession(system, _pair(2));
    expect((await repo.appSession(system))!.refreshToken, 'npr_2');

    await repo.forgetSession(system);
    expect(await repo.appSession(system), isNull);
    keyring
      ..locked = true
      ..hold!.complete();
    await expectLater(writing, throwsStateError);
    expect(await repo.appSession(system), isNull, reason: 'the refused pair of a signed-out system is gone');
  });

  test('a write that waited for the keyring and lands after the sign-out leaves no item behind (#1191)', () async {
    keyring.hold = Completer<void>();
    final writing = repo.saveAppSession(system, _pair(2));
    await repo.forgetSession(system);
    keyring.hold!.complete();
    await writing;
    expect(keyring.values.containsKey(system.sessionKey), isFalse, reason: 'the keyring opened after the sign-out');
    expect(await repo.appSession(system), isNull);
  });

  test('a sign-in after the sign-out keeps its pair, also when the older write lands last', () async {
    keyring.hold = Completer<void>();
    final old = repo.saveAppSession(system, _pair(2));
    await repo.forgetSession(system);
    final hold = keyring.hold!;
    keyring.hold = null;
    await repo.saveAppSession(system, _pair(3)); // signed in again
    hold.complete();
    await old;
    // The older write landed last: the new sign-in's pair stays the stored
    // one, not the signed-out session's.
    expect(AppSessionCredentials.decode(keyring.values[system.sessionKey])!.refreshToken, 'npr_3');
    expect((await repo.appSession(system))!.refreshToken, 'npr_3');
  });
}
