import 'dart:ffi';
import 'dart:io';

import 'package:ffi/ffi.dart';

/// The app's helper program on Windows, next to the app: the fax printer
/// program, which also does what needs Windows' own calls
/// (neopbx-server/winfiles).
String windowsHelper() => '${File(Platform.resolvedExecutable).parent.path}\\neopbx-fax-printer.exe';

/// Windows' folder for programs' data (`C:\ProgramData`), as Windows says it
/// (SHGetKnownFolderPath); null elsewhere or when it does not answer.
String? windowsProgramData() {
  if (!Platform.isWindows) return null;
  try {
    return using((arena) {
      final getFolder = DynamicLibrary.open('shell32.dll')
          .lookupFunction<
            Int32 Function(Pointer<Uint8>, Uint32, IntPtr, Pointer<Pointer<Utf16>>),
            int Function(Pointer<Uint8>, int, int, Pointer<Pointer<Utf16>>)
          >('SHGetKnownFolderPath');
      final free = DynamicLibrary.open('ole32.dll')
          .lookupFunction<Void Function(Pointer<Void>), void Function(Pointer<Void>)>('CoTaskMemFree');
      // FOLDERID_ProgramData, {62AB5D82-FDC1-4DC3-A9DD-070D1D495D97}
      const bytes = [
        0x82, 0x5D, 0xAB, 0x62, 0xC1, 0xFD, 0xC3, 0x4D, //
        0xA9, 0xDD, 0x07, 0x0D, 0x1D, 0x49, 0x5D, 0x97,
      ];
      final id = arena<Uint8>(16)..asTypedList(16).setAll(0, bytes);
      final out = arena<Pointer<Utf16>>();
      final failed = getFolder(id, 0, 0, out) != 0;
      try {
        return failed || out.value == nullptr ? null : out.value.toDartString();
      } finally {
        free(out.value.cast());
      }
    });
  } on Object {
    return null;
  }
}
