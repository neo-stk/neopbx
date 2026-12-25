import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:typed_data';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:neopbx/app/providers.dart';
import 'package:neopbx/core/api/api_caller.dart';
import 'package:neopbx/core/api/app_api_caller.dart';
import 'package:neopbx/core/api/app_session.dart';
import 'package:neopbx/core/api/server_address.dart';
import 'package:neopbx/core/events/live_events.dart';
import 'package:neopbx/core/phone_systems/connection.dart';
import 'package:neopbx/core/phone_systems/phone_system.dart';
import 'package:neopbx/core/phone_systems/phone_systems_repository.dart';
import 'package:neopbx/core/platform/recording_audio.dart';
import 'package:neopbx/core/storage/stores.dart';
import 'package:neopbx/features/chat/chat_cache.dart';
import 'package:neopbx/features/chat/chat_models.dart';
import 'package:neopbx/features/chat/chat_notifications.dart';
import 'package:neopbx/features/chat/chat_platform.dart';
import 'package:neopbx/features/chat/chat_providers.dart';
import 'package:neopbx/features/chat/chat_repository.dart';
import 'package:neopbx/features/shell/home_shell.dart';
import 'package:neopbx/features/voicemail/voicemail_audio_platform.dart';
import 'package:neopbx/features/voicemail/voicemail_player.dart';
import 'package:neopbx/features/voicemail/voicemail_providers.dart';

import '../support/harness.dart';
import '../support/memory_install_key.dart';
import '../support/refresh_server.dart';

class _SlowChatCleanup extends FakeChatPlatform {
  final started = Completer<void>();
  final resume = Completer<void>();

  @override
  Future<void> clearTemporaryFiles() async {
    await super.clearTemporaryFiles();
    if (clearedTempFilesCount == 2) {
      started.complete();
      await resume.future;
    }
  }
}

/// Preferences that refuse to write the keys [refuse] names (a full disk, a damaged file).
class _RefusingPreferences extends MemoryPreferencesStore {
  _RefusingPreferences(super.values, this.refuse);

  bool Function(String key) refuse;

  @override
  Future<void> setString(String key, String value) async {
    if (refuse(key)) throw StateError('preferences refused $key');
    await super.setString(key, value);
  }

  @override
  Future<void> remove(String key) async {
    if (refuse(key)) throw StateError('preferences refused $key');
    await super.remove(key);
  }
}

void main() {
  /// Runs what is due until [done] or nothing more happens.
  Future<void> until(bool Function() done) async {
    for (var i = 0; i < 200 && !done(); i++) {
      await Future<void>.delayed(Duration.zero);
    }
  }

  // #2479: the sign-out goes to the server without the note of it, and is sent again in this run while
  // the server did not answer
  for (final (what, refuse) in <(String, bool Function(String))>[
    ('the note of it', (key) => key == PhoneSystemsRepository.revokesOwedKey),
    ('anything', (_) => true),
  ]) {
    test('a sign-out reaches the server when the preferences refuse $what', () async {
      final (stored, secrets) = storesWith([fernhill()]);
      final sent = <String>[];
      final cleaned = <String>[];
      var answers = false;
      final c = ProviderContainer(
        overrides: [
          preferencesProvider.overrideWithValue(_RefusingPreferences(stored.values, refuse)),
          secretStoreProvider.overrideWithValue(secrets),
          installKeyStoreProvider.overrideWithValue(MemoryInstallKeyStore()),
          sessionRefreshLockProvider.overrideWithValue(MemorySessionRefreshLock()),
          sessionRevokerProvider.overrideWithValue((_, _, pair) async {
            sent.add(pair.sessionId);
            return answers;
          }),
          systemDataCleanersProvider.overrideWithValue([(id) async => cleaned.add(id)]),
        ],
      );
      addTearDown(c.dispose);
      await c.read(phoneSystemsProvider.future);
      await c.read(phoneSystemsProvider.notifier).signOut('fernhill');
      expect(sent, ['sess-1']);
      expect(c.read(phoneSystemsProvider).value!.byId('fernhill')!.signedIn, isFalse);
      expect(cleaned, ['fernhill'], reason: 'nothing of the person stays cached');
      final repo = c.read(phoneSystemsRepositoryProvider);
      expect(await repo.appSession(fernhill()), isNull);
      // The server did not answer: sent again, once
      answers = true;
      expect(await repo.payRevokes(), isTrue);
      expect(sent, ['sess-1', 'sess-1']);
      expect(await repo.payRevokes(), isTrue);
      expect(sent, hasLength(2));
    });
  }

  test('a sign-out held for a call goes when the call ends, also when its note could not be written', () async {
    final (stored, secrets) = storesWith([fernhill()]);
    final sent = <String>[];
    final c = ProviderContainer(
      overrides: [
        preferencesProvider.overrideWithValue(_RefusingPreferences(stored.values, (key) => key == PendingSignOuts.key)),
        secretStoreProvider.overrideWithValue(secrets),
        installKeyStoreProvider.overrideWithValue(MemoryInstallKeyStore()),
        sessionRefreshLockProvider.overrideWithValue(MemorySessionRefreshLock()),
        sessionRevokerProvider.overrideWithValue((_, _, pair) async {
          sent.add(pair.sessionId);
          return true;
        }),
      ],
    );
    addTearDown(c.dispose);
    await c.read(phoneSystemsProvider.future);
    c.read(systemsInCallProvider.notifier).set({'fernhill'});
    await c.read(phoneSystemsProvider.notifier).signOut('fernhill');
    expect(sent, isEmpty);
    c.read(systemsInCallProvider.notifier).set({});
    await until(() => sent.isNotEmpty && c.read(pendingSignOutsProvider).isEmpty);
    expect(sent, ['sess-1']);
    expect(c.read(phoneSystemsProvider).value!.byId('fernhill')!.signedIn, isFalse);
  });

  (ProviderContainer, MemoryInstallKeyStore) containerWith(List<PhoneSystem> systems) {
    final (prefs, secrets) = storesWith(systems);
    final keys = MemoryInstallKeyStore();
    final c = ProviderContainer(
      overrides: [
        preferencesProvider.overrideWithValue(prefs),
        secretStoreProvider.overrideWithValue(secrets),
        installKeyStoreProvider.overrideWithValue(keys),
        sessionRefreshLockProvider.overrideWithValue(MemorySessionRefreshLock()),
        // Each sign-out reaches the server, which ends the session
        sessionRevokerProvider.overrideWithValue((_, _, _) async => true),
      ],
    );
    addTearDown(c.dispose);
    return (c, keys);
  }

  // #2598: the person signs out during their emergency call. The app shows them signed out at once; the
  // session lives until the call is over, so its phone can connect again and the hang-up arrives
  test('a sign-out during an emergency call goes out of sight at once and reaches the server after the call', () async {
    final (stored, secrets) = storesWith([fernhill()]);
    final sent = <String>[];
    ProviderContainer container() => ProviderContainer(
      overrides: [
        preferencesProvider.overrideWithValue(stored),
        secretStoreProvider.overrideWithValue(secrets),
        installKeyStoreProvider.overrideWithValue(MemoryInstallKeyStore()),
        sessionRefreshLockProvider.overrideWithValue(MemorySessionRefreshLock()),
        sessionRevokerProvider.overrideWithValue((_, _, pair) async {
          sent.add(pair.sessionId);
          return true;
        }),
      ],
    );
    final c = container();
    await c.read(phoneSystemsProvider.future);
    final connection = (await c.read(connectionProvider('fernhill').future))!;
    c.read(systemsInEmergencyProvider.notifier).set({'fernhill'});
    await c.read(phoneSystemsProvider.notifier).signOut('fernhill');
    bool signedIn() => c.read(phoneSystemsProvider).value!.byId('fernhill')!.signedIn;
    expect(signedIn(), isFalse);
    expect(await c.read(connectionProvider('fernhill').future), isNull, reason: 'nothing else gets it any more');
    expect(await connection.appAuthHeaders('GET', '/ws/sip'), isNotEmpty, reason: 'the call still has the session');

    // A call of another phone system ends: it is not this one's
    c.read(systemsInCallProvider.notifier).set({'kanzlei'});
    c.read(systemsInCallProvider.notifier).set({});
    await Future<void>.delayed(const Duration(milliseconds: 20));
    expect(sent, isEmpty);

    // The app ends meanwhile: the next start signs out, and says so to the server
    final next = container();
    addTearDown(next.dispose);
    expect((await next.read(phoneSystemsProvider.future)).byId('fernhill')!.signedIn, isFalse);
    await until(() => sent.isNotEmpty && stored.values[PendingSignOuts.key] == null);
    expect(sent, ['sess-1']);
    c.dispose();
  });

  test('signing in again during the call takes the sign-out back and lets go of the old connection', () async {
    final (c, keys) = containerWith([fernhill()]);
    await c.read(phoneSystemsProvider.future);
    final systems = c.read(phoneSystemsProvider.notifier);
    await c.read(connectionProvider('fernhill').future);
    c.read(systemsInEmergencyProvider.notifier).set({'fernhill'});
    await systems.signOut('fernhill');
    expect(c.read(heldConnectionsProvider).holds('fernhill'), isTrue);
    await keys.ensureKey('key-new');
    await systems.addAppSession(fernhill(), testAppSession(sessionId: 'sess-new', keyId: 'key-new'));
    expect(c.read(pendingSignOutsProvider), isEmpty);
    expect(c.read(phoneSystemsProvider).value!.byId('fernhill')!.signedIn, isTrue);
    expect(c.read(heldConnectionsProvider).holds('fernhill'), isFalse);
  });

  test('a sign-out during an emergency call ends the session once the call is over', () async {
    final (c, _) = containerWith([fernhill()]);
    await c.read(phoneSystemsProvider.future);
    c.read(systemsInEmergencyProvider.notifier).set({'fernhill'});
    await c.read(phoneSystemsProvider.notifier).signOut('fernhill');
    expect(c.read(pendingSignOutsProvider), isNotEmpty);
    c.read(systemsInEmergencyProvider.notifier).set({});
    await until(() => c.read(pendingSignOutsProvider).isEmpty);
    final repo = c.read(phoneSystemsRepositoryProvider);
    expect(await repo.appSession(fernhill()), isNull);
    expect((await repo.load()).byId('fernhill')!.signedIn, isFalse, reason: 'saved now');
  });

  test('a signed-in phone system has a DPoP app connection with its stored session', () async {
    final (c, _) = containerWith([fernhill()]);
    final connection = await c.read(connectionProvider('fernhill').future);
    expect(connection, isNotNull);
    expect(connection!.address.origin, 'https://pbx.fernhill.example');
    expect(connection.caller, isA<AppApiCaller>());
    expect(connection.appSessionId, 'sess-1');
    expect(await c.read(activeConnectionProvider.future), isNotNull);
  });

  test('a signed-out, legacy-cookie or unknown phone system has no connection', () async {
    final (c, _) = containerWith([fernhill(signedIn: false)]);
    expect(await c.read(connectionProvider('fernhill').future), isNull);
    expect(await c.read(connectionProvider('nobody').future), isNull);

    // Legacy cookie session is not accepted (no fallback to cookies).
    final (prefs, secrets) = storesWith([fernhill()]);
    await secrets.write(fernhill().sessionKey, '{"neopbx.sid":"legacy-cookie"}');
    final legacy = ProviderContainer(
      overrides: [
        preferencesProvider.overrideWithValue(prefs),
        secretStoreProvider.overrideWithValue(secrets),
        installKeyStoreProvider.overrideWithValue(MemoryInstallKeyStore()),
        sessionRefreshLockProvider.overrideWithValue(MemorySessionRefreshLock()),
      ],
    );
    addTearDown(legacy.dispose);
    expect(await legacy.read(connectionProvider('fernhill').future), isNull);
    final migrated = (await legacy.read(phoneSystemsProvider.future)).byId('fernhill')!;
    expect(migrated.signedIn, isFalse);
    expect(migrated.signedOutReason, AppSignOutReason.sessionMigrated);
    expect(await secrets.read(fernhill().sessionKey), isNull);
  });

  test('the list and the active one survive a new start and sign-out deletes the install key', () async {
    final (c, keys) = containerWith([fernhill()]);
    await keys.ensureKey('key-fernhill');
    expect(await keys.hasKey('key-fernhill'), isTrue);
    final systems = await c.read(phoneSystemsProvider.future);
    expect(systems.active!.name, 'Fernhill IT');
    await c.read(phoneSystemsProvider.notifier).markSignedOut('fernhill', reason: AppSignOutReason.refreshRefused);
    expect(await keys.hasKey('key-fernhill'), isFalse);
    final again = ProviderContainer(
      overrides: [
        preferencesProvider.overrideWithValue(c.read(preferencesProvider)),
        secretStoreProvider.overrideWithValue(c.read(secretStoreProvider)),
        installKeyStoreProvider.overrideWithValue(keys),
        sessionRefreshLockProvider.overrideWithValue(MemorySessionRefreshLock()),
      ],
    );
    addTearDown(again.dispose);
    final reloaded = await again.read(phoneSystemsProvider.future);
    expect(reloaded.active!.signedIn, isFalse);
    expect(reloaded.active!.signedOutReason, AppSignOutReason.refreshRefused);
    expect(await again.read(secretStoreProvider).read(fernhill().sessionKey), isNull);
  });

  // #1834: a sign-out the server asked for during a call is saved; a restart starts signed out
  test('a sign-out held for a call survives a restart: the app starts with the system signed out', () async {
    final (c, keys) = containerWith([fernhill()]);
    await keys.ensureKey('key-fernhill');
    await c.read(phoneSystemsProvider.future);
    c.read(systemsInCallProvider.notifier).set({'fernhill'});
    await c
        .read(phoneSystemsProvider.notifier)
        .markSignedOut(
          'fernhill',
          reason: AppSignOutReason.refreshRefused,
          session: (sessionId: 'sess-1', keyId: 'key-fernhill'),
        );
    expect(c.read(phoneSystemsProvider).value!.byId('fernhill')!.signedIn, isTrue, reason: 'the call goes on');
    // The app ends during the call and starts again
    final again = ProviderContainer(
      overrides: [
        preferencesProvider.overrideWithValue(c.read(preferencesProvider)),
        secretStoreProvider.overrideWithValue(c.read(secretStoreProvider)),
        installKeyStoreProvider.overrideWithValue(keys),
        sessionRefreshLockProvider.overrideWithValue(MemorySessionRefreshLock()),
      ],
    );
    addTearDown(again.dispose);
    final started = await again.read(phoneSystemsProvider.future);
    expect(started.byId('fernhill')!.signedIn, isFalse);
    expect(started.byId('fernhill')!.signedOutReason, AppSignOutReason.refreshRefused);
    for (var i = 0; i < 20; i++) {
      await Future<void>.delayed(Duration.zero);
    }
    expect(await again.read(secretStoreProvider).read(fernhill().sessionKey), isNull);
    expect(await keys.hasKey('key-fernhill'), isFalse);
  });

  // #1834: the person's own sign-out during a call waits for its end, and can be taken back until then
  test("the person's sign-out during a call waits for its end and can be taken back", () async {
    final (c, keys) = containerWith([fernhill()]);
    await keys.ensureKey('key-fernhill');
    final systems = c.read(phoneSystemsProvider.notifier);
    await c.read(phoneSystemsProvider.future);
    c.read(systemsInCallProvider.notifier).set({'fernhill'});
    await systems.signOut('fernhill');
    expect(c.read(phoneSystemsProvider).value!.byId('fernhill')!.signedIn, isTrue);
    expect(c.read(pendingSignOutsProvider)['fernhill']?.byPerson, isTrue);
    await systems.keepSignedIn('fernhill');
    expect(c.read(pendingSignOutsProvider), isEmpty);
    c.read(systemsInCallProvider.notifier).set({});
    for (var i = 0; i < 20; i++) {
      await Future<void>.delayed(Duration.zero);
    }
    expect(c.read(phoneSystemsProvider).value!.byId('fernhill')!.signedIn, isTrue, reason: 'taken back');
    // Asked again and not taken back: it goes when the call ends
    c.read(systemsInCallProvider.notifier).set({'fernhill'});
    await systems.signOut('fernhill');
    c.read(systemsInCallProvider.notifier).set({});
    for (
      var i = 0;
      i < 60 &&
          (c.read(phoneSystemsProvider).value!.byId('fernhill')!.signedIn ||
              c.read(pendingSignOutsProvider).isNotEmpty);
      i++
    ) {
      await Future<void>.delayed(Duration.zero);
    }
    expect(c.read(phoneSystemsProvider).value!.byId('fernhill')!.signedIn, isFalse);
    expect(c.read(pendingSignOutsProvider), isEmpty);
  });

  // #1834: two sessions of the system ending during one call: the newer one is the one carried out
  test('of two sign-outs held during one call the newer one wins', () async {
    final (c, _) = containerWith([fernhill()]);
    await c.read(phoneSystemsProvider.future);
    c.read(systemsInCallProvider.notifier).set({'fernhill'});
    final systems = c.read(phoneSystemsProvider.notifier);
    await systems.markSignedOut(
      'fernhill',
      reason: AppSignOutReason.renewalNotSaved,
      session: (sessionId: 'sess-0', keyId: 'k'),
    );
    await systems.markSignedOut(
      'fernhill',
      reason: AppSignOutReason.refreshRefused,
      session: (sessionId: 'sess-1', keyId: 'key-fernhill'),
    );
    final pending = c.read(pendingSignOutsProvider)['fernhill']!;
    expect(pending.reason, AppSignOutReason.refreshRefused);
    expect(pending.session?.sessionId, 'sess-1');
  });

  // #1834: the sign-out was for the session before; the newer one is not lost with it
  test('a sign-out left by a restart ends only the session it was for', () async {
    final (prefs, secrets) = storesWith([fernhill()]);
    prefs.values[PendingSignOuts.key] = jsonEncode({
      'fernhill': const PendingSignOut(
        reason: AppSignOutReason.refreshRefused,
        session: (sessionId: 'sess-0', keyId: 'key-old'),
      ).toJson(),
    });
    final c = ProviderContainer(
      overrides: [
        preferencesProvider.overrideWithValue(prefs),
        secretStoreProvider.overrideWithValue(secrets),
        installKeyStoreProvider.overrideWithValue(MemoryInstallKeyStore()),
        sessionRefreshLockProvider.overrideWithValue(MemorySessionRefreshLock()),
      ],
    );
    addTearDown(c.dispose);
    expect((await c.read(phoneSystemsProvider.future)).byId('fernhill')!.signedIn, isTrue);
    await until(() => !prefs.values.containsKey(PendingSignOuts.key));
    expect(prefs.values.containsKey(PendingSignOuts.key), isFalse);
    expect((await c.read(connectionProvider('fernhill').future))?.appSessionId, 'sess-1');
  });

  test('signing in again during the call takes back the sign-out that waits for its end', () async {
    final (c, keys) = containerWith([fernhill()]);
    await keys.ensureKey('key-new');
    final systems = c.read(phoneSystemsProvider.notifier);
    await c.read(phoneSystemsProvider.future);
    c.read(systemsInCallProvider.notifier).set({'fernhill'});
    await systems.signOut('fernhill');
    await systems.addAppSession(fernhill(), testAppSession(sessionId: 'sess-new', keyId: 'key-new'));
    c.read(systemsInCallProvider.notifier).set({});
    for (var i = 0; i < 40; i++) {
      await Future<void>.delayed(Duration.zero);
    }
    expect(c.read(phoneSystemsProvider).value!.byId('fernhill')!.signedIn, isTrue);
  });

  // #1834: chat's live events end the session its repository is signed in with, whatever the
  // connection provider holds by then
  test("a sign-out chat's older connection reports leaves the newer sign-in", () async {
    final (prefs, secrets) = storesWith([fernhill()]);
    final notifier = FakeChatLocalNotifier();
    addTearDown(notifier.dispose);
    final repo = FakeChatRepository(appSessionId: 'sess-0');
    addTearDown(repo.dispose);
    final c = ProviderContainer(
      overrides: [
        preferencesProvider.overrideWithValue(prefs),
        secretStoreProvider.overrideWithValue(secrets),
        installKeyStoreProvider.overrideWithValue(MemoryInstallKeyStore()),
        sessionRefreshLockProvider.overrideWithValue(MemorySessionRefreshLock()),
        chatCacheStoreProvider.overrideWithValue(MemoryChatCacheStore()),
        chatLocalNotifierProvider.overrideWithValue(notifier),
        chatPlatformProvider.overrideWithValue(FakeChatPlatform()),
        chatSystemRepositoryProvider.overrideWith((ref, id) async => repo),
      ],
    );
    addTearDown(c.dispose);
    await c.read(phoneSystemsProvider.future);
    // The provider holds the connection of the session signed in now
    expect((await c.read(connectionProvider('fernhill').future))?.appSessionId, 'sess-1');
    c.listen(chatControllerProvider, (_, _) {});
    await until(() => repo.liveRunning);
    expect(repo.liveRunning, isTrue);
    repo.emitConnection(const LiveConnection(LiveStatus.signedOut));
    for (var i = 0; i < 40; i++) {
      await Future<void>.delayed(Duration.zero);
    }
    expect(c.read(phoneSystemsProvider).value!.byId('fernhill')!.signedIn, isTrue);
  });

  test('a sign-out held for a call, of a session a new sign-in replaced, leaves the new sign-in and no line after the call', () async {
    final (c, keys) = containerWith([fernhill()]);
    await keys.ensureKey('key-fernhill');
    await keys.ensureKey('key-new');
    final systems = c.read(phoneSystemsProvider.notifier);
    await c.read(phoneSystemsProvider.future);
    await systems.addAppSession(fernhill(), testAppSession(sessionId: 'sess-new', keyId: 'key-new'));
    // During a call, the old connection reports its session ended.
    c.read(systemsInCallProvider.notifier).set({'fernhill'});
    await systems.markSignedOut(
      'fernhill',
      reason: AppSignOutReason.renewalNotSaved,
      session: (sessionId: 'sess-1', keyId: 'key-fernhill'),
    );
    expect(c.read(systemReachabilityProvider)['fernhill']?.kind, AppReachabilityKind.signInAfterCall);
    // The call ends: the held sign-out finds its session replaced.
    c.read(systemsInCallProvider.notifier).set({});
    for (var i = 0; i < 20; i++) {
      await Future<void>.delayed(Duration.zero);
    }
    final now = c.read(phoneSystemsProvider).value!.byId('fernhill')!;
    expect(now.signedIn, isTrue);
    expect(now.installKeyId, 'key-new');
    expect(c.read(systemReachabilityProvider)['fernhill'], isNull, reason: 'no line from the session before');
  });

  test('a revocation for the session before leaves the sign-in that replaced it', () async {
    final (c, keys) = containerWith([fernhill()]);
    await keys.ensureKey('key-fernhill');
    await keys.ensureKey('key-new');
    final systems = c.read(phoneSystemsProvider.notifier);
    await c.read(phoneSystemsProvider.future);
    await systems.addAppSession(fernhill(), testAppSession(sessionId: 'sess-new', keyId: 'key-new'));

    // The old connection's refused refresh arrives late.
    await systems.markSignedOut(
      'fernhill',
      reason: AppSignOutReason.refreshRefused,
      session: (sessionId: 'sess-1', keyId: 'key-fernhill'),
    );
    final now = c.read(phoneSystemsProvider).value!.byId('fernhill')!;
    expect(now.signedIn, isTrue);
    expect(now.installKeyId, 'key-new');
    expect(await keys.hasKey('key-new'), isTrue);
    expect(await keys.hasKey('key-fernhill'), isFalse);
    final stored = await c.read(phoneSystemsRepositoryProvider).appSession(now);
    expect(stored!.sessionId, 'sess-new');
  });

  test('signing in as another account on the same server reloads connectionProvider and removes the old key', () async {
    final (c, keys) = containerWith([fernhill()]);
    await keys.ensureKey('key-fernhill');
    final first = await c.read(connectionProvider('fernhill').future);
    expect(first, isNotNull);
    expect(first!.appSessionId, 'sess-1');

    // Keep connectionProvider alive while the user signs in as a second account
    // on the same server address without signing out first.
    final sub = c.listen(connectionProvider('fernhill'), (_, _) {});
    addTearDown(sub.close);

    final secondSystem = fernhill().copyWith(username: 'ada');
    await keys.ensureKey('key-ada');
    await c
        .read(phoneSystemsProvider.notifier)
        .addAppSession(secondSystem, testAppSession(systemId: 'fernhill', sessionId: 'sess-ada', keyId: 'key-ada'));

    final second = await c.read(connectionProvider('fernhill').future);
    expect(second, isNotNull);
    expect(second, isNot(same(first)));
    expect(second!.appSessionId, 'sess-ada');
    expect(await keys.hasKey('key-fernhill'), isFalse);
    expect(await keys.hasKey('key-ada'), isTrue);
  });

  test('late chat cleanup leaves the new account connected on the same phone system', () async {
    final (prefs, secrets) = storesWith([fernhill()]);
    final keys = MemoryInstallKeyStore();
    await keys.ensureKey('key-fernhill');
    await keys.ensureKey('key-ada');
    final cleanup = _SlowChatCleanup();
    final notifier = FakeChatLocalNotifier();
    addTearDown(notifier.dispose);
    final container = ProviderContainer(
      overrides: [
        preferencesProvider.overrideWithValue(prefs),
        secretStoreProvider.overrideWithValue(secrets),
        installKeyStoreProvider.overrideWithValue(keys),
        sessionRefreshLockProvider.overrideWithValue(MemorySessionRefreshLock()),
        chatCacheStoreProvider.overrideWithValue(MemoryChatCacheStore()),
        chatLocalNotifierProvider.overrideWithValue(notifier),
        chatPlatformProvider.overrideWithValue(cleanup),
        chatSystemRepositoryProvider.overrideWith((ref, id) async => null),
      ],
    );
    addTearDown(container.dispose);
    await container.read(phoneSystemsProvider.future);
    final first = await container.read(activeConnectionProvider.future);
    expect(first!.appSessionId, 'sess-1');
    container.listen(chatControllerProvider, (_, _) {});
    await container
        .read(phoneSystemsProvider.notifier)
        .addAppSession(
          fernhill().copyWith(username: 'ada'),
          testAppSession(systemId: 'fernhill', sessionId: 'sess-ada', keyId: 'key-ada'),
        );
    await cleanup.started.future;
    final next = await container.read(activeConnectionProvider.future);
    expect(next!.appSessionId, 'sess-ada');
    cleanup.resume.complete();
    await container.pump();
    expect(await container.read(activeConnectionProvider.future), same(next));
  });

  test('removing a phone system wipes chat cache, drafts, outbox, notifications, voicemail playback and prefs without touching other systems', () async {
    final kanzlei = PhoneSystem(
      id: 'kanzlei',
      address: ServerAddress.parse('pbx.kanzlei.example').$1!,
      name: 'Kanzlei',
      version: '0.1.5',
      username: 'clara',
      signedIn: true,
      installKeyId: 'key-kanzlei',
    );
    final (prefs, secrets) = storesWith([kanzlei, fernhill()]);
    final keys = MemoryInstallKeyStore();
    await keys.ensureKey('key-kanzlei');
    await keys.ensureKey('key-fernhill');
    final cacheRoot = await Directory.systemTemp.createTemp('neopbx_remove_test_');
    addTearDown(() async {
      if (cacheRoot.existsSync()) await cacheRoot.delete(recursive: true);
    });
    final cache = FileChatCacheStore(() async => cacheRoot);
    final notifier = FakeChatLocalNotifier();
    final chatPlatform = FakeChatPlatform();
    final audioPlatform = FakeVoicemailAudioPlatform();
    final voicemailPlayer = FakeVoicemailAudioPlayer(audioPlatform);
    final recordingPlayer = FakeRecordingAudioPlayer();
    addTearDown(() async {
      await notifier.dispose();
      await voicemailPlayer.dispose();
      await audioPlatform.dispose();
      recordingPlayer.dispose();
    });

    final c = ProviderContainer(
      overrides: [
        preferencesProvider.overrideWithValue(prefs),
        secretStoreProvider.overrideWithValue(secrets),
        installKeyStoreProvider.overrideWithValue(keys),
        sessionRefreshLockProvider.overrideWithValue(MemorySessionRefreshLock()),
        chatCacheStoreProvider.overrideWithValue(cache),
        chatLocalNotifierProvider.overrideWithValue(notifier),
        chatPlatformProvider.overrideWithValue(chatPlatform),
        voicemailAudioPlatformProvider.overrideWithValue(audioPlatform),
        voicemailPlayerProvider.overrideWithValue(voicemailPlayer),
        recordingAudioPlayerProvider.overrideWithValue(recordingPlayer),
        sessionRevokerProvider.overrideWithValue((_, _, _) async => true),
      ],
    );
    addTearDown(c.dispose);

    // Seed per-system chat cache files, drafts, outbox and notifications for both systems.
    for (final id in ['kanzlei', 'fernhill']) {
      await cache.writeDraft(id, 'conv-1', 'Draft for $id');
      await cache.writeOutbox(id, [
        OutboxMessage(
          clientId: 'cid-$id',
          conversationId: 'conv-1',
          body: 'Queued for $id',
          createdAt: '2026-12-07T09:00:00.000Z',
        ),
      ]);
      await cache.writeFile(id, 'file-1', 'note.pdf', Uint8List.fromList([1, 2, 3, 4]));
      await notifier.showMessage(
        ChatLocalNotification(systemId: id, conversationId: 'conv-1', title: 'Jonas', body: 'Hello $id'),
      );
      await prefs.setString('recent_seen:$id', '2026-12-07T09:00:00Z');
      await prefs.setString('favourites:$id', '["201"]');
      await secrets.write('sip.$id', 'secret-for-$id');
      await PhoneSystemsController.registerSystemSecretKey(prefs, id, 'sip.$id');
    }

    // Load active voicemail audio into memory.
    await voicemailPlayer.loadBytes(
      'msg:v1',
      Uint8List.fromList([0, 1, 2, 3]),
      fallbackDuration: const Duration(seconds: 5),
    );
    await voicemailPlayer.play();
    expect(voicemailPlayer.current.status, VoicemailPlaybackStatus.playing);

    final kanzleiDir = Directory('${cacheRoot.path}/${FileChatCacheStore.encodeSystemDir('kanzlei')}');
    final fernhillDir = Directory('${cacheRoot.path}/${FileChatCacheStore.encodeSystemDir('fernhill')}');
    expect(kanzleiDir.existsSync(), isTrue);
    expect(fernhillDir.existsSync(), isTrue);

    await c.read(phoneSystemsProvider.notifier).remove('kanzlei');

    // Removed system's chat folder, drafts, outbox, files, notifications, install key and prefs are gone.
    expect(await keys.hasKey('key-kanzlei'), isFalse);
    expect(await keys.hasKey('key-fernhill'), isTrue);
    expect(kanzleiDir.existsSync(), isFalse);
    expect(await cache.readDrafts('kanzlei'), isEmpty);
    expect(await cache.readOutbox('kanzlei'), isEmpty);
    expect(await cache.readFile('kanzlei', 'file-1', 'note.pdf'), isNull);
    expect(notifier.cancelledSystems, ['kanzlei']);
    expect(await prefs.getString('recent_seen:kanzlei'), isNull);
    expect(await prefs.getString('favourites:kanzlei'), isNull);
    expect(await secrets.read('sip.kanzlei'), isNull);
    expect(await prefs.getString('system_secret_keys.kanzlei'), isNull);
    expect(voicemailPlayer.current.status, VoicemailPlaybackStatus.idle);
    expect(voicemailPlayer.current.sourceKey, isNull);

    // Other phone system stays intact.
    expect(fernhillDir.existsSync(), isTrue);
    expect(await cache.readDrafts('fernhill'), {'conv-1': 'Draft for fernhill'});
    expect(await cache.readOutbox('fernhill'), hasLength(1));
    expect(await cache.readFile('fernhill', 'file-1', 'note.pdf'), isNotNull);
    expect(notifier.cancelledSystems, isNot(contains('fernhill')));
    expect(await prefs.getString('recent_seen:fernhill'), '2026-12-07T09:00:00Z');
    expect(await prefs.getString('favourites:fernhill'), '["201"]');
    expect(await secrets.read('sip.fernhill'), 'secret-for-fernhill');
  });

  test('signing out or switching to a different account on the same server wipes previous account caches and secrets', () async {
    final (prefs, secrets) = storesWith([fernhill()]);
    final keys = MemoryInstallKeyStore();
    await keys.ensureKey('key-fernhill');
    final cacheRoot = await Directory.systemTemp.createTemp('neopbx_switch_test_');
    addTearDown(() async {
      if (cacheRoot.existsSync()) await cacheRoot.delete(recursive: true);
    });
    final cache = FileChatCacheStore(() async => cacheRoot);
    final notifier = FakeChatLocalNotifier();
    final chatPlatform = FakeChatPlatform();
    final audioPlatform = FakeVoicemailAudioPlatform();
    final voicemailPlayer = FakeVoicemailAudioPlayer(audioPlatform);
    final recordingPlayer = FakeRecordingAudioPlayer();
    addTearDown(() async {
      await notifier.dispose();
      await voicemailPlayer.dispose();
      await audioPlatform.dispose();
      recordingPlayer.dispose();
    });

    final c = ProviderContainer(
      overrides: [
        preferencesProvider.overrideWithValue(prefs),
        secretStoreProvider.overrideWithValue(secrets),
        installKeyStoreProvider.overrideWithValue(keys),
        sessionRefreshLockProvider.overrideWithValue(MemorySessionRefreshLock()),
        chatCacheStoreProvider.overrideWithValue(cache),
        chatLocalNotifierProvider.overrideWithValue(notifier),
        chatPlatformProvider.overrideWithValue(chatPlatform),
        voicemailAudioPlatformProvider.overrideWithValue(audioPlatform),
        voicemailPlayerProvider.overrideWithValue(voicemailPlayer),
        recordingAudioPlayerProvider.overrideWithValue(recordingPlayer),
      ],
    );
    addTearDown(c.dispose);

    // 1. markSignedOut wipes chat cache, notifications and active voicemail audio even without HomeShell mounted.
    await cache.writeDraft('fernhill', 'conv-1', 'Clara draft');
    await notifier.showMessage(
      const ChatLocalNotification(systemId: 'fernhill', conversationId: 'conv-1', title: 'Jonas', body: 'Hi'),
    );
    await voicemailPlayer.loadBytes(
      'msg:v1',
      Uint8List.fromList([0, 1, 2, 3]),
      fallbackDuration: const Duration(seconds: 5),
    );
    await voicemailPlayer.play();
    await c.read(phoneSystemsProvider.notifier).markSignedOut('fernhill');
    expect(await cache.readDrafts('fernhill'), isEmpty);
    expect(notifier.cancelledSystems, contains('fernhill'));
    expect(voicemailPlayer.current.status, VoicemailPlaybackStatus.idle);

    // 2. Signing back in as Clara, seeding per-user data, then signing in as Ada on the same server wipes Clara's data.
    await keys.ensureKey('key-clara');
    await c
        .read(phoneSystemsProvider.notifier)
        .addAppSession(fernhill(), testAppSession(systemId: 'fernhill', sessionId: 'sess-clara', keyId: 'key-clara'));
    final claraConn = await c.read(connectionProvider('fernhill').future);
    expect(claraConn!.appSessionId, 'sess-clara');
    final sub = c.listen(connectionProvider('fernhill'), (_, _) {});
    addTearDown(sub.close);

    await cache.writeDraft('fernhill', 'conv-1', 'Clara private draft');
    await prefs.setString('recent_seen:fernhill', '2026-12-07T09:00:00Z');
    await prefs.setString('favourites:fernhill', '["201"]');
    await secrets.write('sip.fernhill', 'clara-sip-secret');
    await PhoneSystemsController.registerSystemSecretKey(prefs, 'fernhill', 'sip.fernhill');

    await keys.ensureKey('key-ada');
    await c
        .read(phoneSystemsProvider.notifier)
        .addAppSession(
          fernhill().copyWith(username: 'ada'),
          testAppSession(systemId: 'fernhill', sessionId: 'sess-ada', keyId: 'key-ada'),
        );
    final adaConn = await c.read(connectionProvider('fernhill').future);

    expect(adaConn!.appSessionId, 'sess-ada');
    expect(await keys.hasKey('key-clara'), isFalse);
    expect(await keys.hasKey('key-ada'), isTrue);
    expect(await cache.readDrafts('fernhill'), isEmpty);
    expect(await prefs.getString('recent_seen:fernhill'), isNull);
    expect(await prefs.getString('favourites:fernhill'), isNull);
    expect(await secrets.read('sip.fernhill'), isNull);
  });

  test('preferences restored without device-only secret store entry mark the system signed out cleanly', () async {
    final (prefs, secrets) = storesWith([fernhill()]);
    await secrets.delete(fernhill().sessionKey);
    final keys = MemoryInstallKeyStore();
    await keys.ensureKey('key-fernhill');

    final c = ProviderContainer(
      overrides: [
        preferencesProvider.overrideWithValue(prefs),
        secretStoreProvider.overrideWithValue(secrets),
        installKeyStoreProvider.overrideWithValue(keys),
        sessionRefreshLockProvider.overrideWithValue(MemorySessionRefreshLock()),
      ],
    );
    addTearDown(c.dispose);

    final loaded = (await c.read(phoneSystemsProvider.future)).byId('fernhill')!;
    expect(loaded.signedIn, isFalse);
    expect(loaded.signedOutReason, AppSignOutReason.refreshRefused);
    expect(await keys.hasKey('key-fernhill'), isFalse);
    expect(await c.read(connectionProvider('fernhill').future), isNull);
  });

  test('403 address_not_allowed, 429 and 5xx set activeReachabilityBlockProvider without wiping, while 401 token_invalid wipes only the refused phone system', () async {
    HttpOverrides.global = null;
    var refreshStatus = 403;
    var refreshCode = 'address_not_allowed';
    var refreshMessage = 'The console does not take requests from your address.';

    final httpServer = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
    addTearDown(() => httpServer.close(force: true));
    unawaited(
      httpServer.forEach((req) async {
        await req.drain<void>();
        if (req.uri.path == '/api/app/refresh') {
          if (refreshStatus == 200) {
            req.response
              ..statusCode = 200
              ..headers.contentType = ContentType.json
              ..write(
                jsonEncode({
                  'success': true,
                  'data': {
                    'session_id': 'sess-kanzlei',
                    'token_type': 'DPoP',
                    'access_token': 'npa_fresh_kanzlei',
                    'refresh_token': 'npr_fresh_kanzlei',
                    'access_expires_at': DateTime.now().toUtc().add(const Duration(minutes: 10)).toIso8601String(),
                    'refresh_expires_at': DateTime.now().toUtc().add(const Duration(days: 90)).toIso8601String(),
                  },
                }),
              );
          } else {
            req.response
              ..statusCode = refreshStatus
              ..headers.contentType = ContentType.json
              ..write(jsonEncode({'success': false, 'code': refreshCode, 'error': refreshMessage}));
          }
        } else {
          req.response
            ..statusCode = 200
            ..headers.contentType = ContentType.json
            ..write(jsonEncode({'success': true, 'data': <String, Object?>{}}));
        }
        await req.response.close();
      }),
    );

    final kanzleiAddr = ServerAddress.parse('http://127.0.0.1:${httpServer.port}', allowPlainHttp: true).$1!;
    final kanzlei = PhoneSystem(
      id: 'kanzlei',
      address: kanzleiAddr,
      name: 'Kanzlei',
      version: '0.1.5',
      username: 'clara',
      signedIn: true,
      installKeyId: 'key-kanzlei',
    );
    final (prefs, secrets) = storesWith([kanzlei, fernhill()]);
    await secrets.write(
      kanzlei.sessionKey,
      AppSessionCredentials(
        sessionId: 'sess-kanzlei',
        keyId: 'key-kanzlei',
        accessToken: 'npa_expired_kanzlei',
        refreshToken: 'npr_valid_kanzlei',
        accessExpiresAt: DateTime.now().toUtc().subtract(const Duration(minutes: 2)),
        refreshExpiresAt: DateTime.now().toUtc().add(const Duration(days: 90)),
      ).encode(),
    );

    final keys = MemoryInstallKeyStore();
    await keys.ensureKey('key-kanzlei');
    await keys.ensureKey('key-fernhill');
    final cache = MemoryChatCacheStore();
    await cache.writeDraft('kanzlei', 'c1', 'Kanzlei draft');
    await cache.writeDraft('fernhill', 'c1', 'Fernhill draft');

    final container = ProviderContainer(
      overrides: [
        appConfigProvider.overrideWithValue(const AppConfig(allowPlainHttp: true)),
        preferencesProvider.overrideWithValue(prefs),
        secretStoreProvider.overrideWithValue(secrets),
        installKeyStoreProvider.overrideWithValue(keys),
        sessionRefreshLockProvider.overrideWithValue(MemorySessionRefreshLock()),
        chatCacheStoreProvider.overrideWithValue(cache),
        connectionFactoryProvider.overrideWithValue(HttpConnectionFactory(client: HttpClient.new)),
      ],
    );
    addTearDown(container.dispose);

    await container.read(phoneSystemsProvider.future);
    final conn = (await container.read(connectionProvider('kanzlei').future))!;

    // 1. 403 address_not_allowed records reachability block without wiping key, tokens or drafts.
    await expectLater(
      conn.caller.json('GET', '/api/me'),
      throwsA(isA<ApiException>().having((e) => e.code, 'code', 'address_not_allowed')),
    );
    expect(container.read(activeReachabilityBlockProvider)?.kind, AppReachabilityKind.addressNotAllowed);
    expect(container.read(phoneSystemsProvider).value!.byId('kanzlei')!.signedIn, isTrue);
    expect(await keys.hasKey('key-kanzlei'), isTrue);
    expect(await secrets.read(kanzlei.sessionKey), isNotNull);
    expect(await cache.readDrafts('kanzlei'), {'c1': 'Kanzlei draft'});

    // 2. 429 rate limit records rateLimited block and keeps key & tokens.
    refreshStatus = 429;
    refreshCode = 'rate_limited';
    refreshMessage = 'Too many requests.';
    await expectLater(
      conn.caller.json('GET', '/api/me'),
      throwsA(isA<ApiException>().having((e) => e.status, 'status', 429)),
    );
    expect(container.read(activeReachabilityBlockProvider)?.kind, AppReachabilityKind.rateLimited);
    expect(await keys.hasKey('key-kanzlei'), isTrue);

    // 3. 503 server error records serverError block and keeps key & tokens.
    refreshStatus = 503;
    refreshCode = 'internal';
    refreshMessage = 'Internal error.';
    await expectLater(
      conn.caller.json('GET', '/api/me'),
      throwsA(isA<ApiException>().having((e) => e.status, 'status', 503)),
    );
    expect(container.read(activeReachabilityBlockProvider)?.kind, AppReachabilityKind.serverError);
    expect(await keys.hasKey('key-kanzlei'), isTrue);
    // A 503 (the server restarting behind its proxy) did not arrive: no note.
    bool noted() => prefs.values.keys.any((k) => k.startsWith('spent_notes.'));
    expect(noted(), isFalse);

    // A gateway that timed out waiting for the server (504) may have lost a
    // renewal: on a phone the token's note is in the app's preferences
    // (#1189).
    refreshStatus = 504;
    refreshCode = 'gateway_timeout';
    refreshMessage = 'Gateway timeout.';
    await expectLater(
      conn.caller.json('GET', '/api/me'),
      throwsA(isA<ApiException>().having((e) => e.status, 'status', 504)),
    );
    expect(noted(), isTrue);

    // 4. Two minutes later (#1832), returning to 200 rotates tokens and
    // clears activeReachabilityBlockProvider.
    for (final key in prefs.values.keys.where((k) => k.startsWith('spent_notes.')).toList()) {
      prefs.values[key] = ageSpentNoteLines(prefs.values[key]!, const Duration(minutes: 2));
    }
    refreshStatus = 200;
    await conn.caller.json('GET', '/api/me');
    expect(container.read(activeReachabilityBlockProvider), isNull);
    expect(noted(), isFalse, reason: 'the renewed pair is stored');

    // 5. 401 token_invalid wipes ONLY kanzlei and leaves fernhill's key, tokens and drafts intact!
    await secrets.write(
      kanzlei.sessionKey,
      AppSessionCredentials(
        sessionId: 'sess-kanzlei',
        keyId: 'key-kanzlei',
        accessToken: 'npa_expired_2',
        refreshToken: 'npr_revoked_2',
        accessExpiresAt: DateTime.now().toUtc().subtract(const Duration(minutes: 2)),
        refreshExpiresAt: DateTime.now().toUtc().add(const Duration(days: 90)),
      ).encode(),
    );
    container.invalidate(connectionProvider('kanzlei'));
    final conn2 = (await container.read(connectionProvider('kanzlei').future))!;
    refreshStatus = 401;
    refreshCode = 'token_invalid';
    refreshMessage = 'The API token is unknown, revoked or expired.';
    await expectLater(
      conn2.caller.json('GET', '/api/me'),
      throwsA(isA<ApiException>().having((e) => e.code, 'code', 'token_invalid')),
    );

    final kanzleiAfter = (await container.read(phoneSystemsProvider.future)).byId('kanzlei')!;
    expect(kanzleiAfter.signedIn, isFalse);
    expect(kanzleiAfter.signedOutReason, AppSignOutReason.signInUnknown);
    expect(container.read(activeReachabilityBlockProvider), isNull);
    expect(await keys.hasKey('key-kanzlei'), isFalse);
    expect(await secrets.read(kanzlei.sessionKey), isNull);
    expect(await cache.readDrafts('kanzlei'), isEmpty);

    // Second phone system (fernhill) is completely untouched.
    expect(container.read(phoneSystemsProvider).value!.byId('fernhill')!.signedIn, isTrue);
    expect(await keys.hasKey('key-fernhill'), isTrue);
    expect(await secrets.read(fernhill().sessionKey), isNotNull);
    expect(await cache.readDrafts('fernhill'), {'c1': 'Fernhill draft'});
  });

  testWidgets(
    'HomeShell renders reachability sentences without Sign in again and shows signed-out banner when revoked',
    (tester) async {
      await pumpApp(tester);
      final container = ProviderScope.containerOf(tester.element(find.byType(HomeShell)));

      container
          .read(systemReachabilityProvider.notifier)
          .setBlock('fernhill', const AppReachabilityBlock(kind: AppReachabilityKind.addressNotAllowed, status: 403));
      await tester.pump();
      expect(find.text('This phone system cannot be reached from your address.'), findsOneWidget);
      expect(find.text('Sign in again'), findsNothing);

      container
          .read(systemReachabilityProvider.notifier)
          .setBlock('fernhill', const AppReachabilityBlock(kind: AppReachabilityKind.addressBlocked, status: 403));
      await tester.pump();
      expect(find.text('Requests from your address are blocked.'), findsOneWidget);

      container
          .read(systemReachabilityProvider.notifier)
          .setBlock('fernhill', const AppReachabilityBlock(kind: AppReachabilityKind.rateLimited, status: 429));
      await tester.pump();
      expect(find.text('Too many requests. Wait a moment and try again.'), findsOneWidget);

      container
          .read(systemReachabilityProvider.notifier)
          .setBlock('fernhill', const AppReachabilityBlock(kind: AppReachabilityKind.serverError, status: 503));
      await tester.pump();
      expect(find.text('Something went wrong on the server. Try again.'), findsOneWidget);
      expect(find.text('Sign in again'), findsNothing);

      container.read(systemReachabilityProvider.notifier).setBlock('fernhill', null);
      await tester.pump();
      expect(find.text('Something went wrong on the server. Try again.'), findsNothing);

      await container
          .read(phoneSystemsProvider.notifier)
          .markSignedOut('fernhill', reason: AppSignOutReason.refreshRefused);
      await tester.pump();
      expect(find.text('Your session ended on the server, so you need to sign in again.'), findsOneWidget);
      expect(find.text('Sign in again'), findsOneWidget);

      await tester.pumpWidget(const SizedBox.shrink());
      await tester.pump();
    },
  );
}
