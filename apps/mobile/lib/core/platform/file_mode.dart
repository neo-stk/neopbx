// A file's mode through the C library's chmod, without starting a program:
// on a busy system a program can fail to start, and the app log then
// switched itself off for the rest of the run (#1674). Plain Dart, no
// Flutter (the app log's writer isolate uses it).
import 'dart:convert';
import 'dart:ffi';
import 'dart:io';

/// Sets the mode of [path] to [mode] (`int.parse('600', radix: 8)`); false
/// when the system refuses it, and always on Windows.
bool setFileMode(String path, int mode) {
  if (Platform.isWindows) return false;
  try {
    final libc = DynamicLibrary.process();
    final malloc = libc.lookupFunction<Pointer<Uint8> Function(IntPtr), Pointer<Uint8> Function(int)>('malloc');
    final free = libc.lookupFunction<Void Function(Pointer<Uint8>), void Function(Pointer<Uint8>)>('free');
    final bytes = utf8.encode(path);
    final name = malloc(bytes.length + 1);
    if (name.address == 0) return false;
    try {
      name.asTypedList(bytes.length + 1)
        ..setAll(0, bytes)
        ..[bytes.length] = 0;
      // mode_t is 16 bits on macOS and 32 on Linux
      final result = Platform.isMacOS
          ? libc.lookupFunction<Int32 Function(Pointer<Uint8>, Uint16), int Function(Pointer<Uint8>, int)>('chmod')(
              name,
              mode,
            )
          : libc.lookupFunction<Int32 Function(Pointer<Uint8>, Uint32), int Function(Pointer<Uint8>, int)>('chmod')(
              name,
              mode,
            );
      return result == 0;
    } finally {
      free(name);
    }
  } on Object {
    return false;
  }
}
