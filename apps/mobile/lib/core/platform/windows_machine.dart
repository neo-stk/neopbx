import 'dart:ffi';
import 'dart:io';

import 'package:ffi/ffi.dart';

/// Whether this Windows computer has an ARM processor, also when this
/// program is the one for x64 and runs there in emulation (IsWow64Process2).
/// False elsewhere, and when Windows does not say.
bool windowsOnArm() {
  if (!Platform.isWindows) return false;
  try {
    return using((arena) {
      final kernel = DynamicLibrary.open('kernel32.dll');
      final self = kernel.lookupFunction<IntPtr Function(), int Function()>('GetCurrentProcess');
      final ask = kernel
          .lookupFunction<
            Int32 Function(IntPtr, Pointer<Uint16>, Pointer<Uint16>),
            int Function(int, Pointer<Uint16>, Pointer<Uint16>)
          >('IsWow64Process2');
      final program = arena<Uint16>(), computer = arena<Uint16>();
      return ask(self(), program, computer) != 0 && computer.value == 0xAA64;
    });
  } on Object {
    return false;
  }
}
