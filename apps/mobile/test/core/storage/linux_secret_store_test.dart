import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:dbus/dbus.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/core/api/api_caller.dart';
import 'package:neopbx/core/api/app_session.dart';
import 'package:neopbx/core/api/server_address.dart';
import 'package:neopbx/core/phone_systems/phone_systems_repository.dart';
import 'package:neopbx/core/storage/linux_secret_store.dart';
import 'package:neopbx/core/storage/stores.dart';

import '../../support/harness.dart';
import '../../support/memory_install_key.dart';
import '../../support/refresh_server.dart';

const _service = 'org.freedesktop.secrets';

Map<String, String> _strings(DBusValue v) => {for (final e in v.asDict().entries) e.key.asString(): e.value.asString()};

/// A Secret Service as GNOME Keyring answers, on a private bus: one default
/// collection, items found by their attributes, a prompt for locked items
/// that the person accepts or dismisses.
class _FakeSecretService {
  _FakeSecretService(this.client);

  final DBusClient client;
  final items = <String, _Item>{};
  bool lockedItems = false;
  bool dismissPrompts = false;

  /// Nobody answers the prompt: no Completed until it is dismissed.
  bool silentPrompts = false;
  int dismissed = 0;

  /// Unlock prompts the person was shown.
  int prompts = 0;

  /// How long the person takes to answer a prompt.
  Duration answerAfter = const Duration(milliseconds: 10);

  /// The service answers the Prompt call itself only once the person answered (KWallet, KeePassXC).
  bool blockingPrompts = false;

  /// No default collection yet: the first write asks for a new keyring's password (CreateCollection).
  bool noDefault = false;

  /// Method calls by name that the service takes and never answers.
  final silentCalls = <String>{};

  Future<void> hang(DBusMethodCall call) async {
    if (silentCalls.contains(call.name)) await Completer<void>().future;
  }

  /// The keyring locks between the search and the read: the search still
  /// names the item unlocked.
  bool lockedAfterSearch = false;
  var _next = 0;
  final sessions = <String>[];

  /// The service started again: it knows none of the sessions it gave out.
  void restart() => sessions.clear();

  DBusMethodErrorResponse? noSession(DBusValue session) => sessions.contains(session.asObjectPath().value)
      ? null
      : DBusMethodErrorResponse('org.freedesktop.Secret.Error.NoSession');

  Future<void> start() async {
    await client.requestName(_service);
    await client.registerObject(_ServiceObject(this));
    await client.registerObject(_CollectionObject(this));
  }

  Future<DBusObjectPath> promptPath({DBusValue result = const DBusString('')}) async {
    final prompt = _PromptObject(this, DBusObjectPath('/org/freedesktop/secrets/prompt/p${_next++}'), result);
    await client.registerObject(prompt);
    return prompt.path;
  }

  Future<DBusObjectPath> addItem(Map<String, String> attributes, List<int> secret) async {
    final existing = items.values.where((i) => _same(i.attributes, attributes)).firstOrNull;
    if (existing != null) {
      existing.secret = secret;
      return existing.path;
    }
    final item = _Item(
      this,
      DBusObjectPath('/org/freedesktop/secrets/collection/login/i${_next++}'),
      attributes,
      secret,
    );
    items[item.path.value] = item;
    await client.registerObject(item);
    return item.path;
  }

  static bool _same(Map<String, String> a, Map<String, String> b) =>
      a.length == b.length && a.entries.every((e) => b[e.key] == e.value);
}

class _Item extends DBusObject {
  _Item(this.fake, super.path, this.attributes, this.secret);

  final _FakeSecretService fake;
  final Map<String, String> attributes;
  List<int> secret;

  @override
  Future<DBusMethodResponse> handleMethodCall(DBusMethodCall call) async {
    await fake.hang(call);
    if (call.interface != 'org.freedesktop.Secret.Item') return DBusMethodErrorResponse.unknownInterface();
    switch (call.name) {
      case 'GetSecret':
        if (fake.lockedItems) return DBusMethodErrorResponse('org.freedesktop.Secret.Error.IsLocked');
        if (fake.noSession(call.values[0]) case final refused?) return refused;
        return DBusMethodSuccessResponse([
          DBusStruct([
            call.values[0],
            DBusArray.byte(const []),
            DBusArray.byte(secret),
            const DBusString('text/plain'),
          ]),
        ]);
      case 'Delete':
        fake.items.remove(path.value);
        return DBusMethodSuccessResponse([DBusObjectPath('/')]);
    }
    return DBusMethodErrorResponse.unknownMethod();
  }
}

class _ServiceObject extends DBusObject {
  _ServiceObject(this.fake) : super(DBusObjectPath('/org/freedesktop/secrets'));

  final _FakeSecretService fake;

  @override
  Future<DBusMethodResponse> handleMethodCall(DBusMethodCall call) async {
    await fake.hang(call);
    switch (call.name) {
      case 'OpenSession':
        if (call.values[0].asString() != 'plain') return DBusMethodErrorResponse.notSupported();
        final session = '/org/freedesktop/secrets/session/s${fake._next++}';
        fake.sessions.add(session);
        return DBusMethodSuccessResponse([const DBusVariant(DBusString('')), DBusObjectPath(session)]);
      case 'SearchItems':
        final want = _strings(call.values[0]);
        final found = [
          for (final i in fake.items.values)
            if (_FakeSecretService._same(i.attributes, want)) i.path,
        ];
        return DBusMethodSuccessResponse([
          DBusArray.objectPath(fake.lockedItems && !fake.lockedAfterSearch ? const [] : found),
          DBusArray.objectPath(fake.lockedItems && !fake.lockedAfterSearch ? found : const []),
        ]);
      case 'Unlock':
        return DBusMethodSuccessResponse([DBusArray.objectPath(const []), await fake.promptPath()]);
      case 'ReadAlias':
        return DBusMethodSuccessResponse([
          DBusObjectPath(fake.noDefault ? '/' : '/org/freedesktop/secrets/collection/login'),
        ]);
      case 'CreateCollection':
        // The new keyring's password: the collection comes with the prompt's answer
        return DBusMethodSuccessResponse([
          DBusObjectPath('/'),
          await fake.promptPath(result: DBusObjectPath('/org/freedesktop/secrets/collection/login')),
        ]);
    }
    return DBusMethodErrorResponse.unknownMethod();
  }
}

class _CollectionObject extends DBusObject {
  _CollectionObject(this.fake) : super(DBusObjectPath('/org/freedesktop/secrets/collection/login'));

  final _FakeSecretService fake;

  @override
  Future<DBusMethodResponse> getProperty(String interface, String name) async {
    if (name == 'Locked') return DBusGetPropertyResponse(DBusBoolean(fake.lockedItems));
    return DBusMethodErrorResponse.unknownProperty();
  }

  @override
  Future<DBusMethodResponse> handleMethodCall(DBusMethodCall call) async {
    if (call.name != 'CreateItem') return DBusMethodErrorResponse.unknownMethod();
    final props = call.values[0].asStringVariantDict();
    final attributes = _strings(props['org.freedesktop.Secret.Item.Attributes']!);
    if (fake.noSession(call.values[1].asStruct()[0]) case final refused?) return refused;
    final secret = call.values[1].asStruct()[2].asByteArray().toList();
    final item = await fake.addItem(attributes, secret);
    return DBusMethodSuccessResponse([item, DBusObjectPath('/')]);
  }
}

class _PromptObject extends DBusObject {
  _PromptObject(this.fake, super.path, this.result);

  final _FakeSecretService fake;
  final DBusValue result;

  @override
  Future<DBusMethodResponse> handleMethodCall(DBusMethodCall call) async {
    if (call.name == 'Dismiss') {
      fake.dismissed++;
      return DBusMethodSuccessResponse();
    }
    if (call.name != 'Prompt') return DBusMethodErrorResponse.unknownMethod();
    fake.prompts++;
    if (fake.silentPrompts) return DBusMethodSuccessResponse();
    Future<void> answer() async {
      if (!fake.dismissPrompts) {
        // A new keyring's password makes the collection; an unlock prompt unlocks
        if (result is DBusObjectPath) {
          fake.noDefault = false;
        } else {
          fake.lockedItems = false;
        }
      }
      await emitSignal('org.freedesktop.Secret.Prompt', 'Completed', [
        DBusBoolean(fake.dismissPrompts),
        DBusVariant(result),
      ]);
    }

    if (fake.blockingPrompts) {
      await Future<void>.delayed(fake.answerAfter);
      await answer();
      return DBusMethodSuccessResponse();
    }
    Future<void>.delayed(fake.answerAfter, answer);
    return DBusMethodSuccessResponse();
  }
}

void main() {
  late Directory dir;
  late DBusServer server;
  late DBusAddress address;
  late DBusClient serviceClient;
  late _FakeSecretService fake;
  late LinuxSecretStore store;

  setUp(() async {
    dir = await Directory.systemTemp.createTemp('neopbx-dbus');
    server = DBusServer();
    address = await server.listenAddress(DBusAddress.unix(path: '${dir.path}/bus'));
    serviceClient = DBusClient(address);
    fake = _FakeSecretService(serviceClient);
    await fake.start();
    store = LinuxSecretStore(client: () => DBusClient(address));
  });

  tearDown(() async {
    await store.close();
    await serviceClient.close();
    await server.close();
    await dir.delete(recursive: true);
  });

  test('keeps, replaces and deletes a secret by its key', () async {
    expect(await store.read('session.a'), isNull);
    await store.write('session.a', 'first');
    await store.write('session.b', 'other');
    expect(await store.read('session.a'), 'first');
    await store.write('session.a', 'second ü');
    expect(await store.read('session.a'), 'second ü');
    expect(fake.items, hasLength(2), reason: 'a write replaces the item of its key');
    expect(fake.items.values.first.attributes, {'application': 'org.neopbx.app', 'key': 'session.a'});
    expect(utf8.decode(fake.items.values.first.secret), 'second ü');

    await store.delete('session.a');
    expect(await store.read('session.a'), isNull);
    expect(await store.read('session.b'), 'other');
  });

  test('a secret service that restarted is asked with a new session', () async {
    await store.write('session.a', 'first');
    fake.restart();
    expect(await store.read('session.a'), 'first');
    fake.restart();
    await store.write('session.a', 'second');
    expect(await store.read('session.a'), 'second');
  });

  test('a locked item is unlocked through the prompt; a dismissed prompt is an error', () async {
    await store.write('session.a', 'secret');
    fake.lockedItems = true;
    expect(await store.read('session.a'), 'secret');

    fake
      ..lockedItems = true
      ..dismissPrompts = true;
    await expectLater(
      store.read('session.a'),
      throwsA(isA<SecretStoreException>().having((e) => e.failure, 'failure', SecretStoreFailure.locked)),
    );
  });

  test('a keyring left locked keeps a new secret out', () async {
    fake
      ..lockedItems = true
      ..dismissPrompts = true;
    await expectLater(
      store.write('session.a', 'secret'),
      throwsA(isA<SecretStoreException>().having((e) => e.failure, 'failure', SecretStoreFailure.locked)),
    );
    expect(fake.items, isEmpty);
  });

  test('a keyring that locks during a read says it is locked', () async {
    await store.write('session.a', 'secret');
    fake
      ..lockedItems = true
      ..lockedAfterSearch = true;
    await expectLater(
      store.read('session.a'),
      throwsA(isA<SecretStoreException>().having((e) => e.failure, 'failure', SecretStoreFailure.locked)),
    );
  });

  test('without a keyring on the bus it says so instead of ending the app', () async {
    final empty = LinuxSecretStore(client: () => DBusClient(address), application: 'org.neopbx.app');
    await serviceClient.releaseName(_service);
    addTearDown(empty.close);
    await expectLater(
      empty.write('session.a', 'x'),
      throwsA(isA<SecretStoreException>().having((e) => e.failure, 'failure', SecretStoreFailure.noKeyring)),
    );
    await expectLater(empty.read('session.a'), throwsA(isA<SecretStoreException>()));
  });

  test('without a session bus at all it says there is no keyring', () async {
    final none = LinuxSecretStore(client: () => DBusClient(DBusAddress.unix(path: '${dir.path}/nothing')));
    addTearDown(none.close);
    await expectLater(
      none.read('session.a'),
      throwsA(isA<SecretStoreException>().having((e) => e.failure, 'failure', SecretStoreFailure.noKeyring)),
    );
  });

  // #1833: a first sign-in on a keyring without a default collection asks for its password and then
  // for the unlock; both answered in time, the pair is stored, whatever the repository's own deadline
  test('a first write that waits for two prompts answered in time is stored, past the store deadline', () async {
    final slow = LinuxSecretStore(
      client: () => DBusClient(address),
      promptTimeout: const Duration(seconds: 1),
      callDeadline: const Duration(milliseconds: 500),
    );
    addTearDown(slow.close);
    final repo = PhoneSystemsRepository(
      preferences: MemoryPreferencesStore(),
      secrets: slow,
      storeDeadline: const Duration(milliseconds: 300),
    );
    fake
      ..noDefault = true
      ..lockedItems = true
      ..answerAfter = const Duration(milliseconds: 250);
    final system = fernhill();
    final pair = RefreshServer(DateTime.now).pair();
    await repo.signInAppSession(system, pair);
    expect(fake.prompts, 2, reason: "the new keyring's password and the unlock");
    expect((await repo.appSession(system))?.refreshToken, pair.refreshToken);
    expect(AppSessionCredentials.decode(await slow.read(system.sessionKey))?.refreshToken, pair.refreshToken);
  });

  // #1833: KWallet and KeePassXC answer the Prompt call itself only once the person answered
  test('a prompt whose call returns only with the answer gets the prompt time, not a call deadline', () async {
    final blocking = LinuxSecretStore(
      client: () => DBusClient(address),
      promptTimeout: const Duration(seconds: 2),
      callDeadline: const Duration(milliseconds: 200),
    );
    addTearDown(blocking.close);
    await store.write('session.a', 'kept');
    fake
      ..lockedItems = true
      ..blockingPrompts = true
      ..answerAfter = const Duration(milliseconds: 500);
    expect(await blocking.read('session.a'), 'kept');
    expect(fake.prompts, 1);
  });

  test('an unlock prompt nobody answers ends after its time limit and is dismissed', () async {
    final quick = LinuxSecretStore(client: () => DBusClient(address), promptTimeout: const Duration(milliseconds: 200));
    addTearDown(quick.close);
    fake
      ..lockedItems = true
      ..silentPrompts = true;
    final started = DateTime.now();
    await expectLater(
      quick.write('session.a', 'x'),
      throwsA(isA<SecretStoreException>().having((e) => e.failure, 'failure', SecretStoreFailure.locked)),
    );
    expect(DateTime.now().difference(started), lessThan(const Duration(seconds: 2)));
    await Future<void>.delayed(const Duration(milliseconds: 50));
    expect(fake.dismissed, 1);
  });

  test('a call the secret service takes and never answers ends at its deadline as refused', () async {
    final quick = LinuxSecretStore(client: () => DBusClient(address), callDeadline: const Duration(milliseconds: 200));
    addTearDown(quick.close);
    await quick.write('session.a', 'x');
    final refused = throwsA(isA<SecretStoreException>().having((e) => e.failure, 'failure', SecretStoreFailure.locked));
    for (final (name, op) in [
      ('SearchItems', () => quick.read('session.a')),
      ('GetSecret', () => quick.read('session.a')),
      ('ReadAlias', () => quick.write('session.a', 'y')),
      ('Delete', () => quick.delete('session.a')),
    ]) {
      fake.silentCalls
        ..clear()
        ..add(name);
      final started = DateTime.now();
      await expectLater(op(), refused, reason: name);
      expect(DateTime.now().difference(started), lessThan(const Duration(seconds: 2)), reason: name);
    }
    fake.silentCalls.clear();
    expect(await quick.read('session.a'), 'x', reason: 'the next call goes through');
  });

  group('a token refresh while the keyring locks (#1157)', () {
    late RefreshServer server;
    late AppSessionManager manager;
    var revoked = false;
    var now = DateTime.utc(2026, 12, 10, 9);

    setUp(() async {
      server = RefreshServer(() => now);
      final keys = MemoryInstallKeyStore();
      await keys.ensureKey('key-1');
      revoked = false;
      final first = server.pair();
      await store.write('session.sys-1', first.encode());
      manager = AppSessionManager(
        systemId: 'sys-1',
        address: ServerAddress.stored('https://pbx.example.com')!,
        initialSession: first,
        keyStore: keys,
        readStored: () async => AppSessionCredentials.decode(await store.read('session.sys-1')),
        writeStored: (next) async {
          await store.write('session.sys-1', next.encode());
          return true;
        },
        onRevoked: (_, _) async => revoked = true,
        sendRaw: server.send,
        clock: () => now,
        storeWait: const Duration(milliseconds: 300),
      );
    });

    tearDown(() => manager.dispose());

    test('a dismissed unlock prompt loses no token; it is stored once the keyring opens', () async {
      now = now.add(const Duration(minutes: 11));
      // The screen locks while the refresh is on its way, and the person
      // dismisses the unlock prompt.
      server.onRefresh = () => fake
        ..lockedItems = true
        ..dismissPrompts = true;
      final second = await manager.refresh();
      expect(second.refreshToken, server.current);
      expect(manager.hasUnsavedSession, isTrue);

      // Later, still locked: the refresh sends the token the server gave last.
      now = now.add(const Duration(minutes: 11));
      final third = await manager.refresh();
      expect(server.reuse, isFalse);
      expect(revoked, isFalse);

      // The person unlocks: the next refresh stores first, then rotates.
      server.onRefresh = null;
      fake.dismissPrompts = false;
      now = now.add(const Duration(minutes: 11));
      final fourth = await manager.refresh();
      expect(fourth.refreshToken, isNot(third.refreshToken));
      expect(server.reuse, isFalse);
      expect(manager.hasUnsavedSession, isFalse);
      expect(AppSessionCredentials.decode(await store.read('session.sys-1'))!.refreshToken, server.current);
    });

    test('after a dismissed prompt the retries on the timer ask nothing; the pair is stored once the keyring opens (#1190)', () async {
      final keys = MemoryInstallKeyStore();
      await keys.ensureKey('key-1');
      final first = server.pair();
      await store.write('session.sys-3', first.encode());
      final quiet = AppSessionManager(
        systemId: 'sys-3',
        address: ServerAddress.stored('https://pbx.example.com')!,
        initialSession: first,
        keyStore: keys,
        readStored: () async => AppSessionCredentials.decode(await store.read('session.sys-3')),
        writeStored: (next) async {
          await store.write('session.sys-3', next.encode());
          return true;
        },
        storeUnlocked: store.isUnlocked,
        onRevoked: (_, _) async {},
        sendRaw: server.send,
        clock: () => now,
        storeWait: const Duration(seconds: 2),
        storeRetry: const Duration(milliseconds: 20),
      );
      addTearDown(quiet.dispose);

      now = now.add(const Duration(minutes: 11));
      server.onRefresh = () => fake
        ..lockedItems = true
        ..dismissPrompts = true;
      await quiet.refresh();
      expect(quiet.hasUnsavedSession, isTrue);
      final shown = fake.prompts;
      expect(shown, greaterThan(0), reason: 'the refresh asked once');

      // Three retries on the timer (20, 40, 80 ms): no prompt comes up.
      await Future<void>.delayed(const Duration(milliseconds: 250));
      expect(fake.prompts, shown, reason: 'the timer brought the unlock prompt up again');
      expect(quiet.hasUnsavedSession, isTrue);

      // The person unlocks the keyring elsewhere: the next retry stores it.
      server.onRefresh = null;
      fake
        ..lockedItems = false
        ..dismissPrompts = false;
      for (var i = 0; i < 40 && quiet.hasUnsavedSession; i++) {
        await Future<void>.delayed(const Duration(milliseconds: 50));
      }
      expect(quiet.hasUnsavedSession, isFalse);
      expect(fake.prompts, shown);
      expect(AppSessionCredentials.decode(await store.read('session.sys-3'))!.refreshToken, server.current);
    });

    test('a prompt nobody answers holds the refresh no longer than the store wait', () async {
      now = now.add(const Duration(minutes: 11));
      server.onRefresh = () => fake
        ..lockedItems = true
        ..silentPrompts = true;
      final started = DateTime.now();
      final next = await manager.refresh().timeout(const Duration(seconds: 5));
      expect(DateTime.now().difference(started), lessThan(const Duration(seconds: 2)));
      expect(next.refreshToken, server.current);
      expect(revoked, isFalse);
    });

    test('the next refresh while the prompt still waits holds no longer than the store wait either', () async {
      now = now.add(const Duration(minutes: 11));
      server.onRefresh = () => fake
        ..lockedItems = true
        ..silentPrompts = true;
      await manager.refresh();

      // Every wait for the store in one refresh (before it sends, after the
      // answer) together stays within the store wait of 300 ms.
      now = now.add(const Duration(minutes: 11));
      final started = DateTime.now();
      final next = await manager.refresh();
      expect(DateTime.now().difference(started), lessThan(const Duration(milliseconds: 900)));
      expect(next.refreshToken, server.current);
      expect(server.reuse, isFalse);
    });

    test('after a sign-out no pair that waited for the keyring is written', () async {
      final keys = MemoryInstallKeyStore();
      await keys.ensureKey('key-1');
      final hold = Completer<void>();
      final writes = <String>[];
      final first = server.pair();
      final signOut = AppSessionManager(
        systemId: 'sys-2',
        address: ServerAddress.stored('https://pbx.example.com')!,
        initialSession: first,
        keyStore: keys,
        readStored: () async => first,
        writeStored: (next) async {
          await hold.future;
          writes.add(next.refreshToken);
          return true;
        },
        onRevoked: (_, _) async {},
        sendRaw: server.send,
        clock: () => now,
        storeWait: const Duration(milliseconds: 100),
      );
      now = now.add(const Duration(minutes: 11));
      final second = await signOut.refresh();

      // While its write waits, the next refresh goes on with that pair and
      // sends nothing: the lock stays with the write.
      final sent = server.refreshes;
      now = now.add(const Duration(minutes: 11));
      final again = await signOut.refresh();
      expect(again.refreshToken, second.refreshToken);
      expect(server.refreshes, sent);

      // The person signs out, then unlocks: the write that was already
      // running lands (the repository's queue deletes it after), nothing
      // after it.
      signOut.dispose();
      hold.complete();
      await Future<void>.delayed(const Duration(milliseconds: 50));
      expect(writes, [second.refreshToken]);
    });

    group('notes of spent tokens (#1189)', () {
      late MemorySpentTokenNotes notes;
      late List<AppSignOutReason> reasons;
      late MemoryInstallKeyStore keys;

      setUp(() async {
        manager.dispose();
        notes = MemorySpentTokenNotes();
        reasons = [];
        keys = MemoryInstallKeyStore();
        await keys.ensureKey('key-1');
      });

      /// The app as it starts: the pair the keyring holds.
      Future<AppSessionManager> start() async {
        final m = AppSessionManager(
          systemId: 'sys-1',
          address: ServerAddress.stored('https://pbx.example.com')!,
          initialSession: AppSessionCredentials.decode(await store.read('session.sys-1'))!,
          keyStore: keys,
          readStored: () async => AppSessionCredentials.decode(await store.read('session.sys-1')),
          writeStored: (next) async {
            await store.write('session.sys-1', next.encode());
            return true;
          },
          onRevoked: (reason, _) async => reasons.add(reason),
          sendRaw: server.send,
          clock: () => now,
          storeWait: const Duration(seconds: 2),
          spentNotes: notes,
        );
        addTearDown(m.dispose);
        return m;
      }

      test(
        'two renewals while the keyring is locked, then the app ends: the session ends, and the app names the keyring',
        () async {
          final onDisk = AppSessionCredentials.decode(await store.read('session.sys-1'))!;
          final first = await start();
          server.onRefresh = () => fake
            ..lockedItems = true
            ..dismissPrompts = true;
          now = now.add(const Duration(minutes: 11));
          final second = await first.refresh();
          // The next one within seconds.
          now = now.add(const Duration(seconds: 2));
          await first.refresh();
          expect(first.hasUnsavedSession, isTrue);
          // Both tokens before the newest are spent, and both are noted so.
          final noted = notes.notes[('sys-1', 'app-sess-1')]!;
          expect(
            noted.keys,
            unorderedEquals([spentTokenHash(onDisk.refreshToken), spentTokenHash(second.refreshToken)]),
          );
          expect(noted.values.every((n) => n.rotated), isTrue);
          first.dispose(); // the app quits before the keyring opens
          // A write already on its way when it quit is refused too.
          await Future<void>.delayed(const Duration(milliseconds: 100));

          server.onRefresh = null;
          fake
            ..lockedItems = false
            ..dismissPrompts = false;
          final sent = server.refreshes;
          // Two minutes later, once the proof sent with it is stale.
          now = now.add(const Duration(minutes: 2));
          // The server renewed twice and answers again only the token before
          // the newest: the stored one is older and ends the session. The
          // note says the server had answered it, so the device lost the
          // pair (#1832).
          final next = await start();
          await expectLater(next.refresh(), throwsA(isA<ApiException>()));
          expect(server.refreshes, sent + 1);
          expect(server.endedWith, 'refresh_reused');
          expect(reasons, [AppSignOutReason.renewalNotSaved]);
          expect(
            notes.notes[('sys-1', 'app-sess-1')],
            isNotEmpty,
            reason: 'the note stays until the sign-out cleaned up',
          );
        },
      );

      test('a renewed pair the keyring took leaves no note, and the next start renews as usual', () async {
        final first = await start();
        now = now.add(const Duration(minutes: 11));
        await first.refresh();
        expect(first.hasUnsavedSession, isFalse);
        expect(notes.notes, isEmpty, reason: 'the keyring took the pair');
        first.dispose();

        final next = await start();
        now = now.add(const Duration(minutes: 11));
        await next.refresh();
        expect(reasons, isEmpty);
        expect(server.reuse, isFalse);
      });

      test('a lost answer: the token was noted before it went out, and goes again once its proof is stale', () async {
        final onDisk = AppSessionCredentials.decode(await store.read('session.sys-1'))!;
        final first = await start();
        server.loseAnswers = 1;
        server.onRefresh = () =>
            expect(notes.notes[('sys-1', 'app-sess-1')]!.keys, [spentTokenHash(onDisk.refreshToken)]);
        now = now.add(const Duration(minutes: 11));
        await expectLater(first.refresh(), throwsA(isA<ApiException>()));
        expect(server.refreshes, 1, reason: 'no retry at once');
        now = now.add(const Duration(minutes: 2));
        final renewed = await first.refresh();
        expect(server.refreshes, 2);
        expect(renewed.refreshToken, server.current);
        expect(server.reuse, isFalse);
        expect(reasons, isEmpty);
        expect(notes.notes, isEmpty, reason: 'the keyring took the pair');
      });

      test('two lost answers: the note keeps the count across a restart, nobody signs out, then it renews', () async {
        final first = await start();
        server.loseAnswers = 2;
        now = now.add(const Duration(minutes: 11));
        await expectLater(first.refresh(), throwsA(isA<ApiException>()));
        expect(server.refreshes, 1);
        now = now.add(const Duration(minutes: 2));
        await expectLater(first.refresh(), throwsA(isA<ApiException>()));
        expect(server.refreshes, 2);
        expect(reasons, isEmpty);
        expect(notes.notes[('sys-1', 'app-sess-1')]!.values.single.sends, 2);
        first.dispose();

        // A restart 90 s later: after two requests the wait is 2 minutes.
        now = now.add(const Duration(seconds: 90));
        final next = await start();
        await expectLater(next.refresh(), throwsA(isA<ApiException>()));
        expect(server.refreshes, 2, reason: 'the restart kept the wait');
        now = now.add(const Duration(seconds: 40));
        final renewed = await next.refresh();
        expect(server.refreshes, 3);
        expect(renewed.refreshToken, server.current);
        expect(reasons, isEmpty);
        expect(server.reuse, isFalse);
      });

      /// What a run that ended right after its request left behind: the
      /// server renewed, the answer never came back, the note says when.
      Future<void> endedAfterSending(Duration ago) async {
        final onDisk = AppSessionCredentials.decode(await store.read('session.sys-1'))!;
        server.loseAnswers = 1;
        await expectLater(
          server.send('POST', '/api/app/refresh', body: ApiBody.json({'refresh_token': onDisk.refreshToken})),
          throwsA(isA<ApiException>()),
        );
        await notes.put('sys-1', 'app-sess-1', spentTokenHash(onDisk.refreshToken), SpentNote(now.subtract(ago)));
      }

      test('a restart sends the noted token once more once its proof is stale, and renews', () async {
        await endedAfterSending(const Duration(seconds: 5));
        final sent = server.refreshes;
        final next = await start();
        await expectLater(next.refresh(), throwsA(isA<ApiException>()));
        expect(server.refreshes, sent, reason: 'the first request may still arrive');
        now = now.add(const Duration(minutes: 2));
        final renewed = await next.refresh();
        expect(server.refreshes, sent + 1);
        expect(renewed.refreshToken, server.current);
        expect(server.reuse, isFalse);
        expect(reasons, isEmpty);
      });

      test('a restart days after a lost answer still sends the token and renews (#1832)', () async {
        await endedAfterSending(const Duration(days: 3));
        final sent = server.refreshes;
        final next = await start();
        final renewed = await next.refresh();
        expect(server.refreshes, sent + 1);
        expect(renewed.refreshToken, server.current);
        expect(server.reuse, isFalse);
        expect(reasons, isEmpty);
      });

      test('a request that never left spends nothing: no note, and the next try renews', () async {
        final first = await start();
        server.failBeforeSending = const ApiException(ApiFailure.network, message: 'no route', maybeArrived: false);
        now = now.add(const Duration(minutes: 11));
        await expectLater(first.refresh(), throwsA(isA<ApiException>()));
        expect(notes.notes, isEmpty);
        expect(reasons, isEmpty);

        server.failBeforeSending = null;
        await first.refresh();
        expect(reasons, isEmpty);
        expect(server.reuse, isFalse);
      });

      test(
        'notes that can\'t be written sign nobody out: the renewal goes without them, a lost answer waits as well',
        () async {
          final first = await start();
          notes.refuseWrites = true;
          // Every ten minutes, as the app renews: no sign-out at any of them.
          for (var i = 0; i < 3; i++) {
            now = now.add(const Duration(minutes: 11));
            await first.refresh();
          }
          expect(reasons, isEmpty);
          expect(server.refreshes, 3);

          server.loseAnswers = 1;
          now = now.add(const Duration(minutes: 11));
          await expectLater(first.refresh(), throwsA(isA<ApiException>()));
          await expectLater(first.refresh(), throwsA(isA<ApiException>()));
          expect(server.refreshes, 4, reason: 'this run remembers the request');
          now = now.add(const Duration(minutes: 2));
          final renewed = await first.refresh();
          expect(server.refreshes, 5, reason: 'the server answers the token again (#1832)');
          expect(renewed.refreshToken, server.current);
          expect(reasons, isEmpty);
        },
      );

      test('notes that can\'t be read sign nobody out either', () async {
        final first = await start();
        notes.refuseReads = true;
        for (var i = 0; i < 3; i++) {
          now = now.add(const Duration(minutes: 11));
          await first.refresh();
        }
        expect(reasons, isEmpty);
        expect(server.reuse, isFalse);
      });
    });
  });
}
