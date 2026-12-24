import 'dart:async';
import 'dart:io';

import 'package:flutter/foundation.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_riverpod/misc.dart' show Override;
import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/app/providers.dart';
import 'package:neopbx/core/api/app_session.dart';
import 'package:neopbx/core/api/server_address.dart';
import 'package:neopbx/core/phone_systems/connection.dart';
import 'package:neopbx/core/phone_systems/phone_system.dart';
import 'package:neopbx/core/phone_systems/phone_systems_repository.dart';
import 'package:neopbx/core/storage/stores.dart';
import 'package:neopbx/features/settings/account_security_repository.dart';
import 'package:neopbx/features/status/status_repository.dart';

import '../support/harness.dart';
import '../support/memory_install_key.dart';

/// A keyring that holds writes and deletes while [holding], and refuses
/// reads while [refuseReads].
class _Keyring extends MemorySecretStore {
  _Keyring(super.values);

  bool holding = false;
  bool refuseReads = false;

  /// Reads wait for [readsHeld] to complete: an unlock prompt nobody has answered yet.
  Completer<void>? readsHeld;
  final holds = <Completer<void>>[];
  final log = <String>[];

  Future<void> _hold() async {
    if (!holding) return;
    final hold = Completer<void>();
    holds.add(hold);
    await hold.future;
  }

  @override
  Future<String?> read(String key) async {
    if (refuseReads) throw StateError('keyring locked');
    await readsHeld?.future;
    return super.read(key);
  }

  @override
  Future<void> write(String key, String value) async {
    await _hold();
    log.add('write ${AppSessionCredentials.decode(value)?.sessionId}');
    await super.write(key, value);
  }

  @override
  Future<void> delete(String key) async {
    await _hold();
    log.add('delete $key');
    await super.delete(key);
  }
}

/// A phone system's server whose answer to the removal of an app session
/// waits for [answer].
class _HeldServer {
  late HttpServer _server;
  var answer = Completer<void>();
  final removed = <String>[];

  Future<void> start() async {
    _server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
    _server.listen((request) async {
      if (request.method == 'DELETE' && request.uri.path.startsWith('/api/me/app-sessions/')) {
        removed.add(request.uri.pathSegments.last);
        await answer.future;
        request.response.statusCode = HttpStatus.noContent;
      } else {
        request.response.statusCode = HttpStatus.notFound;
      }
      await request.response.close();
    });
  }

  String get origin => 'http://127.0.0.1:${_server.port}';

  Future<void> close() => _server.close(force: true);
}

/// Sessions and Devices whose server answer to ending an app session
/// waits for [answer].
class _HeldSecurity extends FakeAccountSecurityRepository {
  _HeldSecurity({super.initial});

  final answer = Completer<void>();
  var asked = Completer<void>();

  @override
  Future<void> endAppSession(String sessionId) async {
    asked.complete();
    await answer.future;
    await super.endAppSession(sessionId);
  }
}

PhoneSystem _oakridge() => PhoneSystem(
  id: 'oakridge',
  address: ServerAddress.parse('pbx.oakridge.example').$1!,
  name: 'Oakridge Dental',
  username: 'e2e_owner',
  signedIn: true,
  installKeyId: 'key-oakridge',
);

Future<void> _settle() async {
  for (var i = 0; i < 20; i++) {
    await Future<void>.delayed(Duration.zero);
  }
}

void main() {
  // The same on the phones and on a computer.
  for (final platform in [TargetPlatform.android, TargetPlatform.iOS, TargetPlatform.linux]) {
    group(platform.name, () {
      setUp(() => debugDefaultTargetPlatformOverride = platform);
      tearDown(() => debugDefaultTargetPlatformOverride = null);
      _tests();
    });
  }
}

void _tests() {
  late _Keyring keyring;
  late MemoryPreferencesStore prefs;
  late MemoryInstallKeyStore keys;

  /// [serverAnswers]: each sign-out reaches the server, which ends the session.
  ProviderContainer containerWith(
    List<PhoneSystem> systems, {
    List<Override> more = const [],
    bool serverAnswers = true,
  }) {
    final (p, s) = storesWith(systems);
    prefs = p;
    keyring = _Keyring(s.values);
    keys = MemoryInstallKeyStore();
    final c = ProviderContainer(
      overrides: [
        appConfigProvider.overrideWithValue(const AppConfig(allowPlainHttp: true)),
        preferencesProvider.overrideWithValue(prefs),
        secretStoreProvider.overrideWithValue(keyring),
        installKeyStoreProvider.overrideWithValue(keys),
        sessionRefreshLockProvider.overrideWithValue(MemorySessionRefreshLock()),
        if (serverAnswers) sessionRevokerProvider.overrideWithValue((_, _, _) async => true),
        ...more,
      ],
    );
    addTearDown(c.dispose);
    return c;
  }

  // Asked for in the same moment, as the call service does; with a page that holds it, and with none
  for (final held in [true, false]) {
    for (final signOut in [true, false]) {
      test('the connection right after signing in again is the new session\'s (${held ? 'held' : 'not held'}, '
          '${signOut ? 'signed out before' : 'signed in before'}) (#3059)', () async {
        final c = containerWith([fernhill()]);
        await keys.ensureKey('key-fernhill');
        await keys.ensureKey('key-new');
        if (held) c.listen(connectionProvider('fernhill'), (_, _) {});
        expect((await c.read(connectionProvider('fernhill').future))!.appSessionId, 'sess-1');
        final systems = c.read(phoneSystemsProvider.notifier);
        if (signOut) await systems.signOut('fernhill');
        await _settle();

        Future<ServerConnection?>? asked;
        c.listen(phoneSystemsProvider, (_, _) {
          asked ??= Future.microtask(() => c.read(connectionProvider('fernhill').future));
        });
        await systems.addAppSession(
          fernhill().copyWith(installKeyId: 'key-new'),
          testAppSession(sessionId: 'sess-new', keyId: 'key-new'),
        );
        expect((await asked)?.appSessionId, 'sess-new');
      });
    }
  }

  test(
    'a sign-out is signed out in the list before anything is deleted, and does not wait for a renewal at the keyring',
    () async {
      final c = containerWith([fernhill()]);
      await keys.ensureKey('key-fernhill');
      await c.read(phoneSystemsProvider.future);
      final repo = c.read(phoneSystemsRepositoryProvider);

      // A renewal's write waits for the keyring's unlock prompt.
      keyring.holding = true;
      final renewing = repo.saveAppSession(fernhill(), testAppSession(refreshToken: 'npr_${'c' * 64}'));
      await _settle();
      expect(keyring.holds, hasLength(1));

      final signingOut = c.read(phoneSystemsProvider.notifier).signOut('fernhill');
      await _settle();
      expect(c.read(phoneSystemsProvider).value!.byId('fernhill')!.signedIn, isFalse);
      expect(await repo.appSession(fernhill()), isNull);
      expect(await keys.hasKey('key-fernhill'), isTrue, reason: 'nothing deleted while the keyring holds the write');
      final saved = PhoneSystemsRepository(preferences: prefs, secrets: MemorySecretStore());
      addTearDown(saved.dispose);
      expect((await saved.load()).byId('fernhill')!.signedIn, isFalse, reason: 'the signed-out list is saved first');

      keyring.holding = false;
      keyring.holds.removeAt(0).complete();
      await renewing;
      await signingOut;
      expect(keyring.log, ['write sess-1', 'delete ${fernhill().sessionKey}']);
      expect(await keys.hasKey('key-fernhill'), isFalse);
    },
  );

  test('a sign-out the status\' live events report for an older sign-in leaves the newer one', () async {
    final c = containerWith([fernhill()]);
    await keys.ensureKey('key-fernhill');
    await keys.ensureKey('key-new');
    final systems = c.read(phoneSystemsProvider.notifier);
    await c.read(phoneSystemsProvider.future);
    final status = c.read(statusRepositoryProvider) as ServerStatusRepository;
    await systems.addAppSession(fernhill(), testAppSession(sessionId: 'sess-new', keyId: 'key-new'));
    status.onSignedOut!('sess-1');
    await _settle();
    expect(c.read(phoneSystemsProvider).value!.byId('fernhill')!.signedIn, isTrue);
    status.onSignedOut!('sess-new');
    for (var i = 0; i < 50 && c.read(phoneSystemsProvider).value!.byId('fernhill')!.signedIn; i++) {
      await _settle();
    }
    expect(c.read(phoneSystemsProvider).value!.byId('fernhill')!.signedIn, isFalse);
  });

  // #1833: the list shows the system signed out while the keyring still waits at its unlock prompt;
  // the server's sign-out and the keyring's delete come after
  test('a sign-out while the keyring waits at its unlock prompt is signed out in the list at once', () async {
    final c = containerWith([fernhill()]);
    await keys.ensureKey('key-fernhill');
    await c.read(phoneSystemsProvider.future);
    final prompt = keyring.readsHeld = Completer<void>();
    final out = c.read(phoneSystemsProvider.notifier).signOut('fernhill');
    await _settle();
    expect(c.read(phoneSystemsProvider).value!.byId('fernhill')!.signedIn, isFalse);
    prompt.complete();
    await out;
    expect(keyring.values.containsKey(fernhill().sessionKey), isFalse);
    expect(await keys.hasKey('key-fernhill'), isFalse);
  });

  // #1833: a sign-in that fails after its pair was staged lets go of it; the session before renews as
  // before instead of being held for a commit that never comes
  test('a sign-in that fails after staging its pair leaves the session before renewing', () async {
    final c = containerWith(
      [fernhill()],
      more: [
        systemDataCleanersProvider.overrideWithValue([(_) async => throw StateError('cleaner failed')]),
      ],
    );
    await keys.ensureKey('key-fernhill');
    await c.read(phoneSystemsProvider.future);
    final repo = c.read(phoneSystemsRepositoryProvider);
    final before = (await repo.appSession(fernhill()))!;
    // Another person signs in at the same address: their data is wiped first, and that fails
    await expectLater(
      c
          .read(phoneSystemsProvider.notifier)
          .addAppSession(fernhill().copyWith(username: 'someone_else'), testAppSession(sessionId: 'sess-2')),
      throwsStateError,
    );
    expect((await repo.appSession(fernhill()))?.sessionId, before.sessionId);
    final renewed = testAppSession(refreshToken: 'npr_${'c' * 64}');
    expect(await repo.saveAppSession(fernhill(), renewed), isTrue, reason: 'held for a sign-in that failed');
    expect(AppSessionCredentials.decode(keyring.values[fernhill().sessionKey])?.refreshToken, renewed.refreshToken);
  });

  // #1833: the pair the server's sign-out needs stays, never handed out, until the server had it
  test('a sign-out whose keyring read fails ends signed out all the same, and owes the server its sign-out', () async {
    final c = containerWith([fernhill()]);
    await keys.ensureKey('key-fernhill');
    await c.read(phoneSystemsProvider.future);
    await c.read(phoneSystemsRepositoryProvider).isSession(fernhill(), 'sess-1');
    keyring.refuseReads = true;
    await c.read(phoneSystemsProvider.notifier).signOut('fernhill');
    expect(c.read(phoneSystemsProvider).value!.byId('fernhill')!.signedIn, isFalse);
    keyring.refuseReads = false;
    final repo = c.read(phoneSystemsRepositoryProvider);
    expect(await repo.appSession(fernhill()), isNull);
    expect((await repo.revokesOwed()).single.system.id, 'fernhill');
    expect(await keys.hasKey('key-fernhill'), isTrue, reason: 'it signs the sign-out still owed');
  });

  test('Remove, while the server answers, of a system the person signs in to again at the same address: the new sign-in stays', () async {
    final overrides = HttpOverrides.current;
    HttpOverrides.global = null;
    addTearDown(() => HttpOverrides.global = overrides);
    final server = _HeldServer();
    await server.start();
    addTearDown(server.close);
    final system = PhoneSystem(
      id: 'fernhill',
      address: ServerAddress.stored(server.origin, allowPlainHttp: true)!,
      name: 'Fernhill IT',
      username: 'e2e_owner',
      signedIn: true,
      installKeyId: 'key-fernhill',
    );
    final c = containerWith(
      [system],
      more: [connectionFactoryProvider.overrideWithValue(HttpConnectionFactory(client: HttpClient.new))],
      serverAnswers: false,
    );
    await keys.ensureKey('key-fernhill');
    await keys.ensureKey('key-new');
    final systems = c.read(phoneSystemsProvider.notifier);
    await c.read(phoneSystemsProvider.future);

    final removing = systems.remove('fernhill');
    while (server.removed.isEmpty) {
      await Future<void>.delayed(const Duration(milliseconds: 5));
    }
    await systems.addAppSession(system, testAppSession(sessionId: 'sess-new', keyId: 'key-new'));
    server.answer.complete();
    await removing;

    final now = c.read(phoneSystemsProvider).value!.byId('fernhill');
    expect(now, isNotNull, reason: 'the system the person signed in to again stays');
    expect(now!.signedIn, isTrue);
    expect(now.installKeyId, 'key-new');
    expect((await c.read(phoneSystemsRepositoryProvider).appSession(now))!.sessionId, 'sess-new');
    expect(await keys.hasKey('key-new'), isTrue);
    expect(await keys.hasKey('key-fernhill'), isFalse);
  });

  test(
    'ending this phone\'s app session in Sessions and Devices signs out the system it was for, also after a switch',
    () async {
      final security = _HeldSecurity(
        initial: FakeAccountSecurityRepository.defaultSnapshot(currentAppSessionId: 'sess-1'),
      );
      final c = containerWith(
        [fernhill(), _oakridge()],
        more: [accountSecurityRepositoryProvider.overrideWithValue(security)],
      );
      await keys.ensureKey('key-fernhill');
      await keys.ensureKey('key-oakridge');
      await c.read(phoneSystemsProvider.future);
      await c.read(sessionsAndDevicesProvider.future);

      final ending = c.read(sessionsAndDevicesProvider.notifier).endAppSession('sess-1');
      await security.asked.future;
      await c.read(phoneSystemsProvider.notifier).setActive('oakridge');
      security.answer.complete();
      expect(await ending, isTrue);

      final list = c.read(phoneSystemsProvider).value!;
      expect(list.byId('fernhill')!.signedIn, isFalse);
      expect(list.byId('oakridge')!.signedIn, isTrue, reason: 'the system switched to stays signed in');
      expect(await keys.hasKey('key-oakridge'), isTrue);
      expect(await keys.hasKey('key-fernhill'), isFalse);
    },
  );
}
