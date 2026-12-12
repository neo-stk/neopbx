// Windows' own folders as Windows names them, not as the environment says:
// SystemRoot and windir are a person's to set for their own programs, and a
// helper the app starts from there could be any program. Plain Dart, no
// Flutter (policy_file.dart's probe uses it too).
import 'dart:ffi';
import 'dart:io';

/// Windows' system folder (`C:\Windows\System32`), as Windows says it
/// (`GetSystemDirectoryW`); null elsewhere or when it does not answer.
String? windowsSystemDirectory() => _kernelFolder('GetSystemDirectoryW');

/// Windows' own folder (`C:\Windows`), as Windows says it
/// (`GetSystemWindowsDirectoryW`); null elsewhere or when it does not answer.
String? windowsDirectory() => _kernelFolder('GetSystemWindowsDirectoryW');

/// PowerShell in Windows' system folder ([systemDirectory] for tests); null
/// when Windows does not name the folder.
String? windowsPowerShell({String? systemDirectory}) {
  final system = systemDirectory ?? windowsSystemDirectory();
  return system == null ? null : '$system\\WindowsPowerShell\\v1.0\\powershell.exe';
}

/// SystemRoot and windir for a helper the app starts, from Windows' own
/// folder; empty when Windows does not name it.
Map<String, String> windowsHelperEnvironment() {
  final windows = windowsDirectory();
  return windows == null ? const {} : {'SystemRoot': windows, 'windir': windows};
}

String? _kernelFolder(String function) {
  if (!Platform.isWindows) return null;
  try {
    final kernel = DynamicLibrary.open('kernel32.dll');
    final getFolder = kernel
        .lookupFunction<Uint32 Function(Pointer<Uint16>, Uint32), int Function(Pointer<Uint16>, int)>(function);
    final alloc = kernel.lookupFunction<Pointer<Uint16> Function(Uint32, IntPtr), Pointer<Uint16> Function(int, int)>(
      'LocalAlloc',
    );
    final free = kernel.lookupFunction<IntPtr Function(Pointer<Uint16>), int Function(Pointer<Uint16>)>('LocalFree');
    const size = 520;
    final buffer = alloc(0x40, size * 2); // LPTR: fixed, zeroed
    if (buffer.address == 0) return null;
    try {
      final length = getFolder(buffer, size);
      if (length == 0 || length >= size) return null;
      return String.fromCharCodes(buffer.asTypedList(length));
    } finally {
      free(buffer);
    }
  } on Object {
    return null;
  }
}
