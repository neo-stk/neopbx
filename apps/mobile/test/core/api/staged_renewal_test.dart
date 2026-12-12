// A renewal of the open session while a new sign-in's write waits at the
// keyring, then both writes refused, then a new start (#1189 with #1191's
// staged sign-in).
import 'dart:async';

import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/core/api/api_caller.dart';
import 'package:neopbx/core/api/app_session.dart';
import 'package:neopbx/core/api/server_address.dart';
import 'package:neopbx/core/phone_systems/phone_system.dart';
import 'package:neopbx/core/phone_systems/phone_systems_repository.dart';
import 'package:neopbx/core/storage/stores.dart';

import '../../support/memory_install_key.dart';
import '../../support/refresh_server.dart';

class _Keyring extends MemorySecretStore {
  int refuseWrites = 0;
  final holds = <Completer<void>>[];
  bool holding = false;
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
    final token = AppSessionCredentials.decode(value)?.refreshToken.substring(0, 6);
    if (refuseWrites > 0) {
      refuseWrites--;
      log.add('refused $token');
      throw StateError('unlock prompt dismissed');
    }
    log.add('write $token');
    await super.write(key, value);
  }
}

void main() {
  final system = PhoneSystem(
    id: 'sys-1',
    address: ServerAddress.stored('https://pbx.example.com')!,
    name: 'Fernhill IT',
    signedIn: true,
  );

  test('a renewal during a held new sign-in, both writes refused: the next start sends no spent token', () async {
    var serverNow = DateTime.utc(2026, 12, 12, 9);
    var mono = const Duration(hours: 1);
    final server = RefreshServer(() => serverNow);
    final keys = MemoryInstallKeyStore();
    await keys.ensureKey('key-1');
    final notes = MemorySpentTokenNotes();
    final keyring = _Keyring();
    final prefs = MemoryPreferencesStore();
    final reasons = <AppSignOutReason>[];

    final repo = PhoneSystemsRepository(preferences: prefs, secrets: keyring, deleteRetry: const Duration(hours: 1));
    addTearDown(repo.dispose);
    final first = server.pair();
    await repo.signInAppSession(system, first);

    AppSessionManager manager(PhoneSystemsRepository r) {
      final m = AppSessionManager(
        systemId: system.id,
        address: system.address,
        initialSession: first,
        keyStore: keys,
        readStored: () => r.appSession(system),
        writeStored: (next) => r.saveAppSession(system, next),
        onRevoked: (reason, _) async => reasons.add(reason),
        sendRaw: server.send,
        clock: () => serverNow,
        monotonic: () => mono,
        spentNotes: notes,
      );
      addTearDown(m.dispose);
      return m;
    }

    // A new sign-in at the same address: its write waits for the prompt.
    keyring.holding = true;
    final b = AppSessionCredentials(
      sessionId: 'app-sess-2',
      keyId: 'key-2',
      accessToken: 'npa_b',
      refreshToken: 'npr_${'b' * 64}',
      accessExpiresAt: serverNow.add(const Duration(minutes: 10)),
      refreshExpiresAt: serverNow.add(const Duration(days: 90)),
    );
    final staging = repo.stageAppSession(system, b);
    await pumpEventQueue();
    keyring.holding = false;

    // Meanwhile the open connection renews.
    final app = manager(repo);
    serverNow = serverNow.add(const Duration(minutes: 11));
    mono += const Duration(minutes: 11);
    await app.refresh();
    expect(app.hasUnsavedSession, isTrue, reason: 'held for readers, not stored');
    expect(notes.notes[(system.id, first.sessionId)], isNotEmpty, reason: 'its notes stay while it is not stored');

    // The person dismisses the prompt: the new sign-in's write is refused,
    // and so is the write of the renewed pair that follows it.
    keyring.refuseWrites = 2;
    keyring.holds.single.complete();
    await staging.catchError((Object _) {});
    await pumpEventQueue();
    expect(AppSessionCredentials.decode(await keyring.read(system.sessionKey))!.refreshToken, first.refreshToken);

    // A new start, 11 minutes later.
    serverNow = serverNow.add(const Duration(minutes: 11));
    mono += const Duration(minutes: 11);
    final again = PhoneSystemsRepository(preferences: prefs, secrets: keyring);
    addTearDown(again.dispose);
    final next = manager(again);
    final sent = server.refreshes;
    await expectLater(next.refresh(), throwsA(isA<ApiException>()));
    expect(server.refreshes, sent, reason: 'the spent token is not sent');
    expect(server.reuse, isFalse, reason: 'a spent token sent again ends the session as stolen');
    expect(reasons, [AppSignOutReason.renewalNotSaved]);
  });
}
