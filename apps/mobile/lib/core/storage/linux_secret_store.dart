import 'dart:async';
import 'dart:convert';

import 'package:dbus/dbus.dart';

import 'stores.dart';

/// Why the computer's keyring could not keep a secret.
enum SecretStoreFailure {
  /// No secret service answers on the session bus (no GNOME Keyring, no
  /// KWallet, or a session without D-Bus).
  noKeyring,

  /// The keyring is locked and the person did not unlock it.
  locked,
}

class SecretStoreException implements Exception {
  const SecretStoreException(this.failure, [this.detail = '']);

  final SecretStoreFailure failure;
  final String detail;

  @override
  String toString() => 'SecretStoreException($failure${detail.isEmpty ? '' : ': $detail'})';
}

/// [SecretStore] in the freedesktop Secret Service (GNOME Keyring, KWallet,
/// KeePassXC) over the session D-Bus, for Linux.
///
/// It talks to the service itself instead of through libsecret: a refused or
/// missing keyring is an error the app can say in a sentence, where
/// libsecret's C++ wrapper ends the whole process. Each secret is one item
/// in the default collection with the attributes `application` and `key`.
class LinuxSecretStore implements SecretStoreLock, SecretStoreWaits {
  LinuxSecretStore({
    DBusClient Function()? client,
    this.application = 'org.neopbx.app',
    this.promptTimeout = const Duration(minutes: 2),
    this.callDeadline = const Duration(seconds: 20),
  }) : _newClient = client ?? DBusClient.session;

  final DBusClient Function() _newClient;
  final String application;

  /// How long an unlock prompt may wait for the person. Past it the prompt
  /// is dismissed and the keyring counts as locked, so nothing that waits
  /// for a secret (a token refresh holds its lock) waits without end.
  final Duration promptTimeout;

  /// How long one call to the secret service may take, apart from the
  /// person's answer to a prompt. A service that does not answer in time
  /// counts as a refusal, so a queue of secret writes goes on.
  final Duration callDeadline;

  /// A write on a keyring without a default collection: its password, the unlock, the item's own
  /// prompt, and the calls around them (#1833).
  @override
  Duration get longestWait => promptTimeout * 3 + callDeadline * 10;

  Future<T> _call<T>(Future<T> call) => call.timeout(
    callDeadline,
    onTimeout: () {
      _session = null;
      throw const SecretStoreException(SecretStoreFailure.locked, 'no answer from the secret service');
    },
  );

  static const _serviceName = 'org.freedesktop.secrets';
  static const _serviceIface = 'org.freedesktop.Secret.Service';
  static const _itemIface = 'org.freedesktop.Secret.Item';
  static const _collectionIface = 'org.freedesktop.Secret.Collection';
  static const _promptIface = 'org.freedesktop.Secret.Prompt';
  static final _none = DBusObjectPath('/');

  DBusClient? _client;
  DBusObjectPath? _session;

  DBusClient get _bus => _client ??= _newClient();

  DBusRemoteObject _object(DBusObjectPath path) => DBusRemoteObject(_bus, name: _serviceName, path: path);

  DBusRemoteObject get _service => _object(DBusObjectPath('/org/freedesktop/secrets'));

  /// Runs [action], turning the bus's errors into [SecretStoreException]. A
  /// service that restarted no longer knows the session: [action] runs once
  /// more with a new one.
  Future<T> _guard<T>(Future<T> Function() action, {bool again = true}) async {
    try {
      return await action();
    } on SecretStoreException {
      rethrow;
    } on DBusServiceUnknownException catch (e) {
      _session = null;
      throw SecretStoreException(SecretStoreFailure.noKeyring, '$e');
    } on DBusMethodResponseException catch (e) {
      if (e.errorName == 'org.freedesktop.Secret.Error.IsLocked') {
        throw SecretStoreException(SecretStoreFailure.locked, '$e');
      }
      _session = null;
      if (again && e.errorName == 'org.freedesktop.Secret.Error.NoSession') return _guard(action, again: false);
      throw SecretStoreException(SecretStoreFailure.noKeyring, '$e');
    } on Object catch (e) {
      // No session bus, a closed connection, a broken answer.
      _session = null;
      throw SecretStoreException(SecretStoreFailure.noKeyring, '$e');
    }
  }

  Future<DBusObjectPath> _openSession() async {
    final existing = _session;
    if (existing != null) return existing;
    // "plain": the secret travels over the person's own session bus, which
    // only their processes reach.
    final r = await _call(
      _service.callMethod(_serviceIface, 'OpenSession', [
        const DBusString('plain'),
        const DBusVariant(DBusString('')),
      ], replySignature: DBusSignature('vo')),
    );
    return _session = r.returnValues[1].asObjectPath();
  }

  DBusDict _attributes(String key) => DBusDict(DBusSignature('s'), DBusSignature('s'), {
    const DBusString('application'): DBusString(application),
    const DBusString('key'): DBusString(key),
  });

  /// Waits for a prompt the service asked the person (unlock, a new
  /// keyring's password). A dismissed prompt, or one nobody answers within
  /// [promptTimeout], is [SecretStoreFailure.locked].
  Future<DBusValue> _prompt(DBusObjectPath prompt) async {
    if (prompt == _none) return const DBusString('');
    final object = _object(prompt);
    final completed = DBusRemoteObjectSignalStream(
      object: object,
      interface: _promptIface,
      name: 'Completed',
      signature: DBusSignature('bv'),
    );
    final done = completed.first;
    // Some services (KWallet, KeePassXC) answer the Prompt call itself only once the person answered:
    // the call has the prompt's time, not a call's (#1833)
    final until = DateTime.now().add(promptTimeout);
    final DBusSignal signal;
    try {
      await object
          .callMethod(_promptIface, 'Prompt', [const DBusString('')], replySignature: DBusSignature(''))
          .timeout(promptTimeout);
      final left = until.difference(DateTime.now());
      signal = await done.timeout(left.isNegative ? Duration.zero : left);
    } on TimeoutException {
      unawaited(
        object
            .callMethod(_promptIface, 'Dismiss', const [], replySignature: DBusSignature(''))
            .then((_) {}, onError: (Object _) {}),
      );
      throw const SecretStoreException(SecretStoreFailure.locked, 'no answer to the unlock prompt');
    }
    if (signal.values[0].asBoolean()) throw const SecretStoreException(SecretStoreFailure.locked, 'dismissed');
    return signal.values[1].asVariant();
  }

  Future<void> _unlock(List<DBusObjectPath> paths) async {
    if (paths.isEmpty) return;
    final r = await _call(
      _service.callMethod(_serviceIface, 'Unlock', [DBusArray.objectPath(paths)], replySignature: DBusSignature('aoo')),
    );
    await _prompt(r.returnValues[1].asObjectPath());
  }

  /// The items that hold [key], unlocked.
  Future<List<DBusObjectPath>> _find(String key) async {
    final r = await _call(
      _service.callMethod(_serviceIface, 'SearchItems', [_attributes(key)], replySignature: DBusSignature('aoao')),
    );
    final unlocked = r.returnValues[0].asObjectPathArray().toList();
    final locked = r.returnValues[1].asObjectPathArray().toList();
    await _unlock(locked);
    return [...unlocked, ...locked];
  }

  /// Whether the default collection is there and unlocked, read from its
  /// `Locked` property: no prompt, so a timer may ask it (#1190).
  @override
  Future<bool> isUnlocked() async {
    try {
      final r = await _call(
        _service.callMethod(_serviceIface, 'ReadAlias', [
          const DBusString('default'),
        ], replySignature: DBusSignature('o')),
      );
      final collection = r.returnValues[0].asObjectPath();
      if (collection == _none) return false;
      final locked = await _call(
        _object(collection).getProperty(_collectionIface, 'Locked', signature: DBusSignature('b')),
      );
      return !locked.asBoolean();
    } on Object {
      return false;
    }
  }

  Future<DBusObjectPath> _defaultCollection() async {
    final r = await _call(
      _service.callMethod(_serviceIface, 'ReadAlias', [
        const DBusString('default'),
      ], replySignature: DBusSignature('o')),
    );
    var collection = r.returnValues[0].asObjectPath();
    if (collection == _none) {
      // A keyring without a default collection asks the person for one.
      final made = await _call(
        _service.callMethod(_serviceIface, 'CreateCollection', [
          DBusDict.stringVariant({'org.freedesktop.Secret.Collection.Label': const DBusString('Login')}),
          const DBusString('default'),
        ], replySignature: DBusSignature('oo')),
      );
      collection = made.returnValues[0].asObjectPath();
      if (collection == _none) {
        collection = (await _prompt(made.returnValues[1].asObjectPath())).asObjectPath();
      }
    }
    final locked = await _call(
      _object(collection).getProperty(_collectionIface, 'Locked', signature: DBusSignature('b')),
    );
    if (locked.asBoolean()) await _unlock([collection]);
    return collection;
  }

  @override
  Future<String?> read(String key) => _guard(() async {
    final items = await _find(key);
    if (items.isEmpty) return null;
    final session = await _openSession();
    final r = await _call(
      _object(items.first).callMethod(_itemIface, 'GetSecret', [session], replySignature: DBusSignature('(oayays)')),
    );
    final secret = r.returnValues[0].asStruct();
    return utf8.decode(secret[2].asByteArray().toList());
  });

  @override
  Future<void> write(String key, String value) => _guard(() async {
    final collection = await _defaultCollection();
    final session = await _openSession();
    final r = await _call(
      _object(collection).callMethod(_collectionIface, 'CreateItem', [
        DBusDict.stringVariant({
          'org.freedesktop.Secret.Item.Label': DBusString('NeoPBX $key'),
          'org.freedesktop.Secret.Item.Attributes': _attributes(key),
        }),
        DBusStruct([
          session,
          DBusArray.byte(const []),
          DBusArray.byte(utf8.encode(value)),
          const DBusString('text/plain; charset=utf8'),
        ]),
        const DBusBoolean(true),
      ], replySignature: DBusSignature('oo')),
    );
    await _prompt(r.returnValues[1].asObjectPath());
  });

  @override
  Future<void> delete(String key) => _guard(() async {
    for (final item in await _find(key)) {
      final r = await _call(
        _object(item).callMethod(_itemIface, 'Delete', const [], replySignature: DBusSignature('o')),
      );
      await _prompt(r.returnValues[0].asObjectPath());
    }
  });

  /// Closes the bus connection.
  Future<void> close() async {
    final client = _client;
    _client = null;
    _session = null;
    await client?.close();
  }
}
