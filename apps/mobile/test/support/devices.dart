import 'dart:async';

import 'package:call_engine/call_engine.dart' as ce;

/// A computer's devices in tests; [plug] changes them.
class FakeSystemDevices implements ce.SystemDevices {
  FakeSystemDevices([this.now = sample]);

  static const sample = ce.CallDeviceList(
    microphones: [ce.CallDevice('mic-jabra', 'Jabra Evolve2 65'), ce.CallDevice('mic-own', 'Built-in microphone')],
    speakers: [ce.CallDevice('out-jabra', 'Jabra Evolve2 65'), ce.CallDevice('out-own', 'Built-in speakers')],
  );

  ce.CallDeviceList now;
  final used = <String>[];
  final _changes = StreamController<void>.broadcast();

  void plug(ce.CallDeviceList devices) {
    now = devices;
    _changes.add(null);
  }

  @override
  Future<ce.CallDeviceList> list() async => now;

  @override
  Future<({String? microphone, String? speaker})> defaults() async => (microphone: 'mic-own', speaker: 'out-own');

  @override
  Stream<void> get changes => _changes.stream;

  @override
  Future<void> useMicrophone(String id) async => used.add(id);

  @override
  Future<void> useSpeaker(String id) async => used.add(id);
}
