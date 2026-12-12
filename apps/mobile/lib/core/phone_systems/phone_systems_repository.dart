import 'dart:convert';

import '../api/app_session.dart';
import '../api/cookie_jar.dart';
import '../storage/stores.dart';
import 'phone_system.dart';

/// Where the phone systems live: the list and the active one in the
/// preferences, each session in the secret store.
class PhoneSystemsRepository {
  PhoneSystemsRepository({required this.preferences, required this.secrets, this.allowPlainHttp = false});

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

  /// Token pairs the secret store has not taken yet (a locked keyring). The
  /// server has spent the refresh token of the stored pair, so every reader
  /// in this process (a new connection, the sign-out) gets this one instead.
  final _unsaved = <String, AppSessionCredentials>{};

  Future<AppSessionCredentials?> appSession(PhoneSystem system) async =>
      _unsaved[system.sessionKey] ?? AppSessionCredentials.decode(await secrets.read(system.sessionKey));

  Future<bool> hasLegacyCookieSession(PhoneSystem system) async =>
      AppSessionCredentials.isLegacyCookieSession(await secrets.read(system.sessionKey));

  /// Whether a write to the secret store would go through without asking
  /// the person (#1190); a store that never asks always would.
  Future<bool> secretsUnlocked() async {
    final store = secrets;
    return store is SecretStoreLock ? store.isUnlocked() : true;
  }

  /// Counts saves and sign-outs, so a write that waited for the keyring
  /// knows whether a sign-out of the same system came after it.
  int _step = 0;
  final _lastSave = <String, int>{};
  final _lastForget = <String, int>{};
  final _newest = <String, AppSessionCredentials>{};

  Future<void> saveAppSession(PhoneSystem system, AppSessionCredentials session) async {
    final key = system.sessionKey;
    final step = _lastSave[key] = ++_step;
    _unsaved[key] = session;
    _newest[key] = session;
    await secrets.write(key, session.encode());
    if (identical(_unsaved[key], session)) _unsaved.remove(key);
    // A write that waited for the keyring's unlock prompt can land after
    // newer things happened to this system (#1191):
    final forgot = _lastForget[key] ?? 0;
    final last = _lastSave[key] ?? 0;
    if (forgot > step && last < forgot) {
      // the person signed out, and the server has ended that session: its
      // pair goes again;
      await secrets.delete(key);
    } else if (last > step) {
      // a newer pair was saved (a refresh, a sign-in after a sign-out): it
      // stays the stored one, not this older pair.
      final newest = _newest[key];
      if (newest != null) await secrets.write(key, newest.encode());
    }
  }

  Future<CookieJar> session(PhoneSystem system) async => CookieJar.decode(await secrets.read(system.sessionKey));

  Future<void> saveSession(PhoneSystem system, CookieJar cookies) async {
    _unsaved.remove(system.sessionKey);
    if (cookies.hasSession) {
      await secrets.write(system.sessionKey, cookies.encode());
    } else {
      await secrets.delete(system.sessionKey);
    }
  }

  Future<void> forgetSession(PhoneSystem system) {
    _unsaved.remove(system.sessionKey);
    _lastForget[system.sessionKey] = ++_step;
    _newest.remove(system.sessionKey);
    return secrets.delete(system.sessionKey);
  }
}
