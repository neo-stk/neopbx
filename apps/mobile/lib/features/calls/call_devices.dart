import 'dart:async';

import 'package:call_engine/call_engine.dart' as ce;
import 'package:call_engine/flutter_webrtc.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/platform/desktop_platform.dart';
import '../settings/settings_providers.dart';

export 'package:call_engine/call_engine.dart' show CallDevice, CallDeviceList, findDevice, forCalls;

/// The system's default microphone and speaker for calls, which the runner
/// reads on Windows: the call audio does not say there.
Future<({String? microphone, String? speaker})> _systemDefaults() async {
  try {
    final ids = await const MethodChannel('org.neopbx.app/desktop_sound').invokeMapMethod<String, String?>('defaults');
    return (microphone: ids?['microphone'], speaker: ids?['speaker']);
  } on MissingPluginException {
    return (microphone: null, speaker: null);
  }
}

/// The computer's microphones and speakers for calls; null on a phone, whose
/// calls have routes instead.
final callDevicesProvider = Provider<ce.CallDevices?>(
  (ref) => isDesktopPlatform ? callDevicesOver(ref, FlutterWebRtcSystemDevices(defaults: _systemDefaults)) : null,
);

/// The devices of [system] with the person's choice from the settings.
ce.CallDevices callDevicesOver(Ref ref, ce.SystemDevices system) {
  final devices = ce.CallDevices(system);
  ref.listen(callSettingsProvider, (_, settings) {
    if (settings.value case final s?) devices.choose(microphone: s.microphone, speaker: s.speaker);
  }, fireImmediately: true);
  return devices;
}

/// The devices as they are now, for as long as a list of them is in sight.
final callDeviceListProvider = StreamProvider.autoDispose<ce.CallDeviceList>((ref) async* {
  final devices = ref.watch(callDevicesProvider);
  if (devices == null) return;
  // Listening first: one that comes while the list is read is not lost
  final changes = StreamController<void>();
  final sub = devices.changes.listen(changes.add);
  ref.onDispose(() {
    unawaited(sub.cancel());
    unawaited(changes.close());
  });
  yield await devices.list();
  await for (final _ in changes.stream) {
    yield await devices.list();
  }
});

/// A chosen microphone or speaker that is not there: the call goes on with
/// the system's default.
final goneDeviceProvider = Provider.autoDispose<ce.CallDevice?>((ref) {
  if (!isDesktopPlatform) return null;
  final settings = ref.watch(callSettingsProvider).value;
  final devices = ref.watch(callDeviceListProvider).value;
  if (settings == null || devices == null) return null;
  bool gone(ce.CallDevice? chosen, List<ce.CallDevice> there) => chosen != null && ce.findDevice(there, chosen) == null;
  if (gone(settings.microphone, devices.microphones)) return settings.microphone;
  return gone(settings.speaker, devices.speakers) ? settings.speaker : null;
});

/// The microphone the running calls have and the one they are being moved to,
/// null being the system's default; null as a whole before the first call.
final microphoneShownProvider = StreamProvider.autoDispose<({String? inUse, bool moving, String? to})?>((ref) async* {
  final devices = ref.watch(callDevicesProvider);
  if (devices == null) return;
  yield devices.microphoneInUse == null ? null : devices.microphoneShown;
  yield* devices.inUseChanges.map((_) => devices.microphoneShown);
});
