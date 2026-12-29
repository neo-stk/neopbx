import 'dart:async';

import 'package:dbus/dbus.dart';
import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/platform/desktop_platform.dart';
import '../calls/call_providers.dart';

/// Keeps the computer from going to sleep while a call rings or runs, as
/// the Electron app's power save blocker did.
abstract interface class KeepAwake {
  Future<void> set({required bool on});
}

class NoKeepAwake implements KeepAwake {
  const NoKeepAwake();

  @override
  Future<void> set({required bool on}) async {}
}

/// Windows (`SetThreadExecutionState`) and macOS (an IOKit power
/// assertion): `keepAwake` on `org.neopbx.app/desktop_window`.
class PlatformKeepAwake implements KeepAwake {
  const PlatformKeepAwake([MethodChannel? channel])
    : _channel = channel ?? const MethodChannel('org.neopbx.app/desktop_window');

  final MethodChannel _channel;

  @override
  Future<void> set({required bool on}) async {
    try {
      await _channel.invokeMethod<void>('keepAwake', on);
    } on MissingPluginException {
      // A host without the runner.
    }
  }
}

/// Linux: systemd-logind's inhibitor for sleep and idle over the system
/// bus; closing the descriptor it hands out lets the computer sleep again.
class LinuxKeepAwake implements KeepAwake {
  LinuxKeepAwake({DBusClient Function()? client}) : _newClient = client ?? DBusClient.system;

  final DBusClient Function() _newClient;
  DBusClient? _client;
  DBusUnixFd? _lock;

  /// What was asked last: a call may end before logind has answered.
  bool _wanted = false;
  bool _asking = false;

  @visibleForTesting
  bool get held => _lock != null;

  void _release() {
    final lock = _lock;
    _lock = null;
    try {
      lock?.handle.toFile().closeSync();
    } on Object {
      // Gone with the bus.
    }
  }

  @override
  Future<void> set({required bool on}) async {
    _wanted = on;
    if (!on) return _release();
    if (_lock != null || _asking) return;
    _asking = true;
    try {
      final client = _client ??= _newClient();
      final r =
          await DBusRemoteObject(
            client,
            name: 'org.freedesktop.login1',
            path: DBusObjectPath('/org/freedesktop/login1'),
          ).callMethod('org.freedesktop.login1.Manager', 'Inhibit', const [
            DBusString('sleep:idle'),
            DBusString('NeoPBX'),
            DBusString('A call is running'),
            DBusString('block'),
          ], replySignature: DBusSignature('h'));
      _lock = r.returnValues[0] as DBusUnixFd;
      if (!_wanted) _release();
    } on Object {
      // No logind (a container, another init): the computer decides.
    } finally {
      _asking = false;
    }
  }

  Future<void> close() async {
    await set(on: false);
    final c = _client;
    _client = null;
    await c?.close();
  }
}

final keepAwakeProvider = Provider<KeepAwake>((ref) {
  switch (defaultTargetPlatform) {
    case TargetPlatform.linux:
      final k = LinuxKeepAwake();
      ref.onDispose(() => unawaited(k.close()));
      return k;
    case TargetPlatform.windows || TargetPlatform.macOS:
      return const PlatformKeepAwake();
    default:
      return const NoKeepAwake();
  }
});

/// On while a call rings or runs.
final keepAwakeWhileCallingProvider = Provider<void>((ref) {
  if (!isDesktopPlatform) return;
  final keep = ref.watch(keepAwakeProvider);
  ref.listen<bool>(currentCallProvider.select((c) => c.value != null), (prev, inCall) {
    unawaited(keep.set(on: inCall));
  }, fireImmediately: true);
  ref.onDispose(() => unawaited(keep.set(on: false)));
});
