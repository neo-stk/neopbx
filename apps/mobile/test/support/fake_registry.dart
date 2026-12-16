import 'package:neopbx/core/platform/windows_registry.dart';

/// A registry in memory, case-insensitive as Windows' is. [failing] makes
/// every call fail as a registry that does not answer.
class FakeRegistry implements WindowsRegistry {
  final values = <String, Object>{};
  bool failing = false;

  /// Reads of the 64-bit view, by key.
  final view64 = <String>[];

  static String path(RegistryHive hive, String key, [String? name]) =>
      '${hive == RegistryHive.currentUser ? 'HKCU' : 'HKLM'}\\$key\\${name ?? ''}'.toLowerCase();

  void _check() {
    if (failing) throw const RegistryException(5, 'fake');
  }

  /// Sets a value as a test's starting point.
  void set(RegistryHive hive, String key, String? name, Object value) => values[path(hive, key, name)] = value;

  Object? get(RegistryHive hive, String key, [String? name]) => values[path(hive, key, name)];

  /// A value of another type throws, as Windows answers ERROR_UNSUPPORTED_TYPE; a NUL inside a string
  /// throws as the advapi32 layer does.
  @override
  String? readString(RegistryHive hive, String key, String? name, {bool view64 = false}) {
    _check();
    if (view64) this.view64.add(key);
    final v = values[path(hive, key, name)];
    if (v == null) return null;
    if (v is! String) throw const RegistryException(1630, 'fake: not a string');
    if (v.replaceFirst(RegExp(r'\x00+$'), '').contains('\x00')) {
      throw const RegistryException(registryInvalidData, 'fake: a NUL inside');
    }
    return v;
  }

  @override
  int? readDword(RegistryHive hive, String key, String name) {
    _check();
    final v = values[path(hive, key, name)];
    if (v == null) return null;
    if (v is! int) throw const RegistryException(1630, 'fake: not a DWORD');
    return v;
  }

  @override
  int? valueType(RegistryHive hive, String key, String? name) {
    _check();
    return switch (values[path(hive, key, name)]) {
      null => null,
      String() => 1,
      _ => 4,
    };
  }

  @override
  void writeString(RegistryHive hive, String key, String? name, String value) {
    _check();
    values[path(hive, key, name)] = value;
  }

  @override
  void deleteValue(RegistryHive hive, String key, String name) {
    _check();
    values.remove(path(hive, key, name));
  }

  @override
  void deleteKey(RegistryHive hive, String key) {
    _check();
    final prefix = path(hive, key);
    values.removeWhere((k, _) => k.startsWith(prefix));
  }
}
