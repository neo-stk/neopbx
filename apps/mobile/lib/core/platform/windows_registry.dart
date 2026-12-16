import 'dart:ffi';
import 'dart:io';

import 'package:ffi/ffi.dart';

/// The two parts of the Windows registry the app reads and writes.
enum RegistryHive { currentUser, localMachine }

/// Why a registry call failed: Windows' own error code.
class RegistryException implements Exception {
  const RegistryException(this.code, this.what);

  final int code;
  final String what;

  @override
  String toString() => 'RegistryException($what: $code)';
}

/// Windows' registry through its own API (advapi32), not reg.exe: the app
/// depends on no program on disk and no environment variable for it.
///
/// A value or key that is not there reads as null; any other failure throws
/// [RegistryException], so "not set" and "not known" stay apart.
abstract class WindowsRegistry {
  /// A string value (REG_SZ or REG_EXPAND_SZ, not expanded); [name] null is
  /// the key's default value. [view64] reads the 64-bit view, where the 64-bit
  /// MSI writes.
  String? readString(RegistryHive hive, String key, String? name, {bool view64 = false});

  /// A REG_DWORD value.
  int? readDword(RegistryHive hive, String key, String name);

  /// The type Windows keeps a value as (REG_SZ is 1, REG_DWORD 4), or null
  /// when it is not there.
  int? valueType(RegistryHive hive, String key, String? name);

  /// Writes a REG_SZ value, making the key when it is not there.
  void writeString(RegistryHive hive, String key, String? name, String value);

  /// Removes a value; one that is not there is fine.
  void deleteValue(RegistryHive hive, String key, String name);

  /// Removes a key with everything under it; one that is not there is fine.
  void deleteKey(RegistryHive hive, String key);
}

/// The registry of the computer the app runs on.
final WindowsRegistry windowsRegistry = Platform.isWindows ? _Advapi32Registry() : const _NoRegistry();

class _NoRegistry implements WindowsRegistry {
  const _NoRegistry();

  Never _fail() => throw const RegistryException(-1, 'not Windows');

  @override
  String? readString(RegistryHive hive, String key, String? name, {bool view64 = false}) => _fail();
  @override
  int? readDword(RegistryHive hive, String key, String name) => _fail();
  @override
  int? valueType(RegistryHive hive, String key, String? name) => _fail();
  @override
  void writeString(RegistryHive hive, String key, String? name, String value) => _fail();
  @override
  void deleteValue(RegistryHive hive, String key, String name) => _fail();
  @override
  void deleteKey(RegistryHive hive, String key) => _fail();
}

const _errorSuccess = 0;
const _errorFileNotFound = 2;
const _errorMoreData = 234;

/// ERROR_INVALID_DATA: a string with a NUL inside it, read as refused, not
/// cut short at the NUL.
const registryInvalidData = 13;
const _rrfRtAny = 0x0000ffff;
const _rrfRtRegSz = 0x00000002;
const _rrfRtRegExpandSz = 0x00000004;
const _rrfRtRegDword = 0x00000010;
const _rrfNoExpand = 0x10000000;
const _rrfSubkeyWow6464Key = 0x00010000;
const _regSz = 1;

typedef _RegGetValueC = Int32 Function(
  Pointer<Void> hkey,
  Pointer<Utf16> subKey,
  Pointer<Utf16> value,
  Uint32 flags,
  Pointer<Uint32> type,
  Pointer<Void> data,
  Pointer<Uint32> size,
);
typedef _RegGetValueDart = int Function(
  Pointer<Void> hkey,
  Pointer<Utf16> subKey,
  Pointer<Utf16> value,
  int flags,
  Pointer<Uint32> type,
  Pointer<Void> data,
  Pointer<Uint32> size,
);
typedef _RegSetKeyValueC = Int32 Function(
  Pointer<Void> hkey,
  Pointer<Utf16> subKey,
  Pointer<Utf16> value,
  Uint32 type,
  Pointer<Void> data,
  Uint32 size,
);
typedef _RegSetKeyValueDart = int Function(
  Pointer<Void> hkey,
  Pointer<Utf16> subKey,
  Pointer<Utf16> value,
  int type,
  Pointer<Void> data,
  int size,
);
typedef _RegDeleteKeyValueC = Int32 Function(Pointer<Void> hkey, Pointer<Utf16> subKey, Pointer<Utf16> value);
typedef _RegDeleteKeyValueDart = int Function(Pointer<Void> hkey, Pointer<Utf16> subKey, Pointer<Utf16> value);
typedef _RegDeleteTreeC = Int32 Function(Pointer<Void> hkey, Pointer<Utf16> subKey);
typedef _RegDeleteTreeDart = int Function(Pointer<Void> hkey, Pointer<Utf16> subKey);

class _Advapi32Registry implements WindowsRegistry {
  _Advapi32Registry() {
    final lib = DynamicLibrary.open('advapi32.dll');
    _get = lib.lookupFunction<_RegGetValueC, _RegGetValueDart>('RegGetValueW');
    _set = lib.lookupFunction<_RegSetKeyValueC, _RegSetKeyValueDart>('RegSetKeyValueW');
    _deleteValue = lib.lookupFunction<_RegDeleteKeyValueC, _RegDeleteKeyValueDart>('RegDeleteKeyValueW');
    _deleteTree = lib.lookupFunction<_RegDeleteTreeC, _RegDeleteTreeDart>('RegDeleteTreeW');
  }

  late final _RegGetValueDart _get;
  late final _RegSetKeyValueDart _set;
  late final _RegDeleteKeyValueDart _deleteValue;
  late final _RegDeleteTreeDart _deleteTree;

  /// HKEY_CURRENT_USER and HKEY_LOCAL_MACHINE: 0x80000001 and 0x80000002
  /// as a LONG, widened to a pointer with their sign.
  static Pointer<Void> _root(RegistryHive hive) =>
      Pointer.fromAddress(hive == RegistryHive.currentUser ? -0x7FFFFFFF : -0x7FFFFFFE);

  /// [read] with the key and value names as Windows takes them.
  T _named<T>(String key, String? name, T Function(Pointer<Utf16> key, Pointer<Utf16> name) read) {
    final k = key.toNativeUtf16();
    final n = name == null ? nullptr : name.toNativeUtf16();
    try {
      return read(k, n);
    } finally {
      calloc.free(k);
      if (n != nullptr) calloc.free(n);
    }
  }

  @override
  String? readString(RegistryHive hive, String key, String? name, {bool view64 = false}) {
    final flags = _rrfRtRegSz | _rrfRtRegExpandSz | _rrfNoExpand | (view64 ? _rrfSubkeyWow6464Key : 0);
    return _named(key, name, (k, n) {
      final size = calloc<Uint32>();
      try {
        var r = _get(_root(hive), k, n, flags, nullptr, nullptr, size);
        if (r == _errorFileNotFound) return null;
        if (r != _errorSuccess) throw RegistryException(r, 'read $key');
        // A value can grow between the two calls: read again with the size Windows asks for
        for (var i = 0; i < 3; i++) {
          final data = calloc<Uint8>(size.value + 2);
          try {
            r = _get(_root(hive), k, n, flags, nullptr, data.cast(), size);
            if (r == _errorMoreData) continue;
            if (r == _errorFileNotFound) return null;
            if (r != _errorSuccess) throw RegistryException(r, 'read $key');
            final units = size.value ~/ 2;
            final text = data.cast<Uint16>().asTypedList(units);
            var end = text.length;
            while (end > 0 && text[end - 1] == 0) {
              end--;
            }
            if (text.sublist(0, end).contains(0)) {
              throw RegistryException(registryInvalidData, 'read $key: a NUL inside');
            }
            return String.fromCharCodes(text.sublist(0, end));
          } finally {
            calloc.free(data);
          }
        }
        throw RegistryException(_errorMoreData, 'read $key');
      } finally {
        calloc.free(size);
      }
    });
  }

  @override
  int? readDword(RegistryHive hive, String key, String name) => _named(key, name, (k, n) {
    final data = calloc<Uint32>();
    final size = calloc<Uint32>()..value = 4;
    try {
      final r = _get(_root(hive), k, n, _rrfRtRegDword, nullptr, data.cast(), size);
      if (r == _errorFileNotFound) return null;
      if (r != _errorSuccess) throw RegistryException(r, 'read $key');
      return data.value;
    } finally {
      calloc
        ..free(data)
        ..free(size);
    }
  });

  @override
  int? valueType(RegistryHive hive, String key, String? name) => _named(key, name, (k, n) {
    final type = calloc<Uint32>();
    try {
      final r = _get(_root(hive), k, n, _rrfRtAny, type, nullptr, nullptr);
      if (r == _errorFileNotFound) return null;
      if (r != _errorSuccess) throw RegistryException(r, 'read $key');
      return type.value;
    } finally {
      calloc.free(type);
    }
  });

  @override
  void writeString(RegistryHive hive, String key, String? name, String value) => _named(key, name, (k, n) {
    final data = value.toNativeUtf16();
    try {
      final r = _set(_root(hive), k, n, _regSz, data.cast(), (value.length + 1) * 2);
      if (r != _errorSuccess) throw RegistryException(r, 'write $key');
    } finally {
      calloc.free(data);
    }
  });

  @override
  void deleteValue(RegistryHive hive, String key, String name) => _named(key, name, (k, n) {
    final r = _deleteValue(_root(hive), k, n);
    if (r != _errorSuccess && r != _errorFileNotFound) throw RegistryException(r, 'delete $key');
  });

  @override
  void deleteKey(RegistryHive hive, String key) => _named(key, null, (k, _) {
    final r = _deleteTree(_root(hive), k);
    if (r != _errorSuccess && r != _errorFileNotFound) throw RegistryException(r, 'delete $key');
  });
}
