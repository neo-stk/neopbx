import 'dart:ffi';
import 'dart:io';
import 'dart:isolate';

import 'package:ffi/ffi.dart';

/// Opens a link or a file with the program Windows has for it, through
/// Windows' own call (ShellExecuteW) and without starting another program
/// for it. False when nothing opened it. Off the app's thread: Windows may
/// take a moment.
Future<bool> windowsOpen(String target) async {
  if (!Platform.isWindows) return false;
  return Isolate.run(() => _shellExecute(target));
}

bool _shellExecute(String target) => using((arena) {
  final ole = DynamicLibrary.open('ole32.dll');
  final initialize = ole.lookupFunction<Int32 Function(Pointer<Void>, Uint32), int Function(Pointer<Void>, int)>(
    'CoInitializeEx',
  );
  final uninitialize = ole.lookupFunction<Void Function(), void Function()>('CoUninitialize');
  final open = DynamicLibrary.open('shell32.dll')
      .lookupFunction<
        IntPtr Function(IntPtr, Pointer<Utf16>, Pointer<Utf16>, Pointer<Utf16>, Pointer<Utf16>, Int32),
        int Function(int, Pointer<Utf16>, Pointer<Utf16>, Pointer<Utf16>, Pointer<Utf16>, int)
      >('ShellExecuteW');
  // Some programs are opened through COM: apartment-threaded, without OLE1
  final ready = initialize(nullptr, 0x2 | 0x4) >= 0;
  try {
    const show = 1;
    final verb = 'open'.toNativeUtf16(allocator: arena);
    // Above 32 says it worked
    return open(0, verb, target.toNativeUtf16(allocator: arena), nullptr, nullptr, show) > 32;
  } finally {
    if (ready) uninitialize();
  }
});
