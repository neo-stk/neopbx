import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

/// A microphone or a speaker of the computer.
@immutable
class CallDevice {
  const CallDevice(this.id, this.name);

  final String id;

  /// What a person reads, and what finds a device again whose id changed.
  final String name;

  static CallDevice? fromJson(Object? json) => switch (json) {
    {'id': final String id, 'name': final String name} when id.isNotEmpty => CallDevice(id, name),
    _ => null,
  };

  Map<String, Object?> toJson() => {'id': id, 'name': name};

  @override
  bool operator ==(Object other) => other is CallDevice && other.id == id && other.name == name;

  @override
  int get hashCode => Object.hash(id, name);

  @override
  String toString() => '$id ($name)';
}

/// The microphones and speakers there are now, without the system's default.
@immutable
class CallDeviceList {
  const CallDeviceList({this.microphones = const [], this.speakers = const []});

  final List<CallDevice> microphones;
  final List<CallDevice> speakers;

  @override
  bool operator ==(Object other) =>
      other is CallDeviceList && listEquals(other.microphones, microphones) && listEquals(other.speakers, speakers);

  @override
  int get hashCode => Object.hash(Object.hashAll(microphones), Object.hashAll(speakers));
}

/// The [chosen] device among those there are: by its id, else by its name
/// when only one has it.
CallDevice? findDevice(List<CallDevice> devices, CallDevice? chosen) {
  if (chosen == null) return null;
  final byId = devices.where((d) => d.id == chosen.id).firstOrNull;
  if (byId != null || chosen.name.isEmpty) return byId;
  final named = devices.where((d) => d.name == chosen.name).toList();
  return named.length == 1 ? named.single : null;
}

/// "Headset (Jabra Evolve2 Hands-Free AG Audio)" and "Headphones (Jabra Evolve2 Stereo)"
final _twin = RegExp(r'^[^(]*\((.+?) (Stereo|Hands-Free(?: AG)?(?: Audio)?)\)', caseSensitive: false);

/// The devices for calls. Windows lists a Bluetooth headset twice: for music,
/// where its microphone is off, and for calls (Hands-Free). Only the one for
/// calls is left, under the headset's own name.
List<CallDevice> forCalls(List<CallDevice> devices) {
  ({String name, bool calls})? twin(CallDevice d) {
    final m = _twin.firstMatch(d.name);
    return m == null ? null : (name: m[1]!, calls: m[2]!.toLowerCase() != 'stereo');
  }

  final withCalls = {
    for (final d in devices)
      if (twin(d) case final t? when t.calls) t.name,
  };
  return [
    for (final d in devices)
      switch (twin(d)) {
        null => d,
        final t when t.calls || !withCalls.contains(t.name) => CallDevice(d.id, t.name),
        _ => null,
      },
  ].nonNulls.toList();
}

/// The computer's microphones and speakers.
abstract interface class CallDevices {
  Future<CallDeviceList> list();

  /// Fires when a device comes or goes, or the system's default changes.
  Stream<void> get changes;
}

/// Devices for tests and pictures; [set] plugs and unplugs.
class FakeCallDevices implements CallDevices {
  FakeCallDevices([this.now = sample]);

  static const sample = CallDeviceList(
    microphones: [CallDevice('mic-jabra', 'Jabra Evolve2 65'), CallDevice('mic-own', 'Built-in microphone')],
    speakers: [CallDevice('out-jabra', 'Jabra Evolve2 65'), CallDevice('out-own', 'Built-in speakers')],
  );

  CallDeviceList now;
  final _changes = StreamController<void>.broadcast();

  void set(CallDeviceList devices) {
    now = devices;
    _changes.add(null);
  }

  @override
  Future<CallDeviceList> list() async => now;

  @override
  Stream<void> get changes => _changes.stream;
}

final callDevicesProvider = Provider<CallDevices>((ref) => FakeCallDevices(const CallDeviceList()));

/// The devices as they are now, for as long as a list of them is in sight.
final callDeviceListProvider = StreamProvider.autoDispose<CallDeviceList>((ref) async* {
  final devices = ref.watch(callDevicesProvider);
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
