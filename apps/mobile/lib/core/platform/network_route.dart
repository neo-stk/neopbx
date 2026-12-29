import 'dart:ffi';
import 'dart:io';
import 'dart:typed_data';

import 'package:ffi/ffi.dart';

/// Which of its addresses the computer sends from to reach another one.
abstract class NetworkRoute {
  /// Null when there is no way to [to].
  String? sourceFor(InternetAddress to);
}

/// The system's own answer: a UDP socket "connected" to the address, which
/// sends nothing, and then the address the system gave it. The same three calls
/// on Linux, macOS and Windows.
class SystemNetworkRoute implements NetworkRoute {
  SystemNetworkRoute() {
    final DynamicLibrary lib;
    if (Platform.isWindows) {
      lib = DynamicLibrary.open('ws2_32.dll');
      final data = calloc<Uint8>(_wsaDataSize);
      try {
        lib.lookupFunction<Int32 Function(Uint16, Pointer<Uint8>), int Function(int, Pointer<Uint8>)>('WSAStartup')(
          0x0202,
          data,
        );
      } finally {
        calloc.free(data);
      }
    } else {
      lib = DynamicLibrary.process();
    }
    _socket = lib.lookupFunction<IntPtr Function(Int32, Int32, Int32), int Function(int, int, int)>('socket');
    _connect = lib.lookupFunction<_AddressCall, int Function(int, Pointer<Uint8>, int)>('connect');
    _getsockname = lib
        .lookupFunction<
          Int32 Function(IntPtr, Pointer<Uint8>, Pointer<Int32>),
          int Function(int, Pointer<Uint8>, Pointer<Int32>)
        >('getsockname');
    _close = lib.lookupFunction<Int32 Function(IntPtr), int Function(int)>(
      Platform.isWindows ? 'closesocket' : 'close',
    );
  }

  static const _wsaDataSize = 512;
  // sockaddr_in6 is 28 bytes, sockaddr_in 16
  static const _v6Size = 28;
  static const _v4Size = 16;
  static const _afInet = 2;
  static final int _afInet6 = Platform.isWindows
      ? 23
      : Platform.isMacOS
      ? 30
      : 10;
  static const _datagram = 2;
  // Not handed on to a program the app starts in that moment (Linux)
  static final int _closeOnExec = Platform.isLinux ? 0x80000 : 0;

  late final int Function(int, int, int) _socket;
  late final int Function(int, Pointer<Uint8>, int) _connect;
  late final int Function(int, Pointer<Uint8>, Pointer<Int32>) _getsockname;
  late final int Function(int) _close;

  @override
  String? sourceFor(InternetAddress to) {
    final v6 = to.type == InternetAddressType.IPv6;
    final family = v6 ? _afInet6 : _afInet;
    final size = v6 ? _v6Size : _v4Size;
    final fd = _socket(family, _datagram | _closeOnExec, 0);
    if (fd == -1) return null;
    final name = calloc<Uint8>(_v6Size);
    final length = calloc<Int32>()..value = size;
    try {
      final bytes = name.asTypedList(_v6Size);
      // macOS keeps the size in the first byte and the family in the second
      if (Platform.isMacOS) {
        bytes[0] = size;
        bytes[1] = family;
      } else {
        ByteData.sublistView(bytes).setUint16(0, family, Endian.host);
      }
      bytes[3] = 9; // any port, "discard"
      final at = v6 ? 8 : 4;
      final raw = to.rawAddress;
      bytes.setRange(at, at + raw.length, raw);
      if (_connect(fd, name, size) != 0 || _getsockname(fd, name, length) != 0) return null;
      return InternetAddress.fromRawAddress(Uint8List.fromList(bytes.sublist(at, at + raw.length))).address;
    } finally {
      _close(fd);
      calloc
        ..free(name)
        ..free(length);
    }
  }
}

typedef _AddressCall = Int32 Function(IntPtr, Pointer<Uint8>, Int32);
