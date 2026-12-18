import 'package:flutter/foundation.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'linux_secret_store.dart';

/// Secrets: the session cookies of each phone system. On iOS the keychain
/// (this device only, after the first unlock, so an incoming call can read
/// it on a locked phone); on Android values encrypted with a key in the
/// Android keystore. On a computer: the login keychain on macOS, the
/// Credential Manager's DPAPI on Windows, the secret service on Linux.
abstract interface class SecretStore {
  Future<String?> read(String key);
  Future<void> write(String key, String value);
  Future<void> delete(String key);
}

/// A [SecretStore] that can say, without asking the person anything,
/// whether a write would go through now (a keyring that is unlocked).
abstract interface class SecretStoreLock implements SecretStore {
  Future<bool> isUnlocked();
}

/// A [SecretStore] whose calls may wait for the person (an unlock prompt, a new keyring's password):
/// [longestWait] is the most one call takes when every prompt it may bring up is answered at the last
/// moment. Whoever puts a deadline on the store's calls gives it at least that (#1833).
abstract interface class SecretStoreWaits implements SecretStore {
  Duration get longestWait;
}

/// The system's [SecretStore]: on Linux the Secret Service over D-Bus
/// ([LinuxSecretStore]), elsewhere [PlatformSecretStore].
SecretStore platformSecretStore() =>
    defaultTargetPlatform == TargetPlatform.linux ? LinuxSecretStore() : PlatformSecretStore();

/// [SecretStore] in the system's secure storage.
class PlatformSecretStore implements SecretStore {
  PlatformSecretStore()
    : _storage = const FlutterSecureStorage(
        iOptions: IOSOptions(accessibility: KeychainAccessibility.first_unlock_this_device),
        aOptions: AndroidOptions(),
        // The data protection keychain needs a signed app with a team
        // (P60: the desktop app is unsigned); the login keychain does not.
        mOptions: MacOsOptions(usesDataProtectionKeychain: false),
      );

  final FlutterSecureStorage _storage;

  @override
  Future<String?> read(String key) => _storage.read(key: key);

  @override
  Future<void> write(String key, String value) => _storage.write(key: key, value: value);

  @override
  Future<void> delete(String key) => _storage.delete(key: key);
}

/// [SecretStore] in memory, for tests and the gallery.
class MemorySecretStore implements SecretStore {
  MemorySecretStore([Map<String, String>? values]) : values = {...?values};

  final Map<String, String> values;

  @override
  Future<String?> read(String key) async => values[key];

  @override
  Future<void> write(String key, String value) async => values[key] = value;

  @override
  Future<void> delete(String key) async => values.remove(key);
}

/// Settings that are no secret: the list of phone systems, the theme, the
/// language.
abstract interface class PreferencesStore {
  Future<String?> getString(String key);
  Future<void> setString(String key, String value);
  Future<void> remove(String key);
}

/// [PreferencesStore] in the platform's preferences.
class PlatformPreferencesStore implements PreferencesStore {
  final _prefs = SharedPreferencesAsync();

  @override
  Future<String?> getString(String key) => _prefs.getString(key);

  @override
  Future<void> setString(String key, String value) => _prefs.setString(key, value);

  @override
  Future<void> remove(String key) => _prefs.remove(key);
}

/// [PreferencesStore] in memory, for tests and the gallery.
class MemoryPreferencesStore implements PreferencesStore {
  MemoryPreferencesStore([Map<String, String>? values]) : values = {...?values};

  final Map<String, String> values;

  @override
  Future<String?> getString(String key) async => values[key];

  @override
  Future<void> setString(String key, String value) async => values[key] = value;

  @override
  Future<void> remove(String key) async => values.remove(key);
}
