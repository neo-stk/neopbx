import 'dart:async';

import 'package:meta/meta.dart';

import 'media_engine.dart';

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

  List<CallDevice> get all => [...microphones, ...speakers];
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

/// The computer's sound devices as its call audio names and takes them.
abstract interface class SystemDevices {
  /// The id that stands for the system's default where the system moves the
  /// sound along by itself (Linux).
  static const followed = 'default';

  /// Every device, without entries that stand for the default.
  Future<CallDeviceList> list();

  /// The system's default: a device's id, [followed], or null when unknown.
  Future<({String? microphone, String? speaker})> defaults();

  /// The name of the microphone behind [followed], null when unknown.
  Future<String?> followedMicrophone();

  /// Fires when a device comes or goes, or the default changes.
  Stream<void> get changes;

  /// Whether a microphone is selected for all calls before one opens it,
  /// because opening it by its id has no effect (macOS).
  bool get microphoneIsSelected;

  /// Moves the sound of every call; throws when the device is not there.
  Future<void> useMicrophone(String id);
  Future<void> useSpeaker(String id);
}

/// The microphone and the speaker of the app's calls: what the person chose
/// while it is there and works, else the system's default, else any other
/// one. The computer has one of each for all calls.
class CallDevices implements MicrophoneWatch {
  CallDevices(this._system);

  final SystemDevices _system;

  /// How long the system may take to list its devices before a call goes on
  /// with the one it has: less than an emergency call would notice.
  static const _patience = Duration(milliseconds: 700);

  CallDevice? _microphone;
  CallDevice? _speaker;

  /// Microphones that delivered nothing or could not be taken: left alone
  /// until they were away, are chosen, or the next call.
  final Set<String> _failed = {};

  /// Untouched, WebRTC plays on the system's default.
  String? _speakerInUse = SystemDevices.followed;

  /// The microphone the calls use now, once there was one.
  String? get microphoneInUse => _inUse;
  set microphoneInUse(String? id) {
    if (_inUse == id && _opening == null) return;
    _inUse = id;
    _inUseChosen = id != null && id == _chosenId;
    _opening = null;
    _tell();
  }

  String? _inUse;

  /// The one the calls are being moved to, until they have it.
  String? get microphoneOpening => _opening;
  String? _opening;

  /// The id of the chosen microphone when it was looked for last.
  String? _chosenId;
  bool _inUseChosen = false;

  /// For a list whose first entry, null here, is the system's default: what
  /// the calls have, and whether and to what they are being moved.
  ({String? inUse, bool moving, String? to}) get microphoneShown => (
        inUse: _inUseChosen ? _inUse : null,
        moving: _opening != null,
        to: _opening == _chosenId ? _chosenId : null,
      );

  /// Fires when [microphoneInUse] or [microphoneOpening] changes.
  Stream<void> get inUseChanges => _inUseChanges.stream;
  final StreamController<void> _inUseChanges = StreamController<void>.broadcast();
  void _tell() => _inUseChanges.add(null);

  StreamSubscription<void>? _sub;
  late final StreamController<void> _changes = StreamController<void>.broadcast(
    onListen: () => _sub = _system.changes.listen((_) {
      _changes.add(null);
      unawaited(followSpeaker());
    }),
    onCancel: () {
      unawaited(_sub?.cancel());
      _sub = null;
    },
  );

  @override
  Stream<void> get changes => _changes.stream;

  Future<CallDeviceList> list() async {
    final all = await _system.list();
    return CallDeviceList(microphones: forCalls(all.microphones), speakers: forCalls(all.speakers));
  }

  /// What the person chose, null for the system's default. A running call
  /// takes it at once.
  void choose({required CallDevice? microphone, required CallDevice? speaker}) {
    if (microphone == _microphone && speaker == _speaker) return;
    _failed.remove(microphone?.id);
    _microphone = microphone;
    _speaker = speaker;
    if (_changes.hasListener) {
      _changes.add(null);
      unawaited(followSpeaker());
    }
  }

  @override
  Future<List<String>> microphones() async {
    final all = await _system.list();
    return [
      for (final d in all.microphones) d.id,
      if (all.microphones.isNotEmpty) SystemDevices.followed,
    ];
  }

  @override
  Future<String?> nameOf(String deviceId) async {
    final name = (await list()).microphones.where((d) => d.id == deviceId).firstOrNull?.name;
    return name == null || name.isEmpty ? null : name;
  }

  @override
  Future<String?> wantedMicrophone() async {
    try {
      final (devices, defaults) = await (list(), _system.defaults()).wait.timeout(_patience);
      final found = findDevice(devices.microphones, _microphone);
      _chosenId = found?.id;
      final ids = {?found?.id, ?defaults.microphone, for (final d in devices.microphones) d.id};
      if (devices.microphones.isEmpty) return null;
      _failed.removeWhere((id) => !ids.contains(id));
      if (ids.contains(SystemDevices.followed) && !_failed.contains(SystemDevices.followed)) {
        // The default can be the very microphone that failed
        final name = await _system.followedMicrophone().timeout(_patience);
        if (devices.microphones.any((d) => d.name == name && _failed.contains(d.id))) {
          _failed.add(SystemDevices.followed);
        }
      }
      if (_failed.containsAll(ids)) _failed.clear();
      return ids.firstWhere((id) => !_failed.contains(id));
    } on Object {
      // The system does not answer: the call goes on with what it has
      return microphoneInUse;
    }
  }

  Future<String?>? _ready;
  StreamSubscription<void>? _whileReady;

  @override
  Future<void> prepare() async {
    final first = _whileReady == null;
    _whileReady ??= changes.listen((_) => unawaited(prepare()));
    await (_ready = _lookUp());
    // After a change the speaker follows by itself
    if (first) await followSpeaker();
  }

  @override
  void unprepare() {
    _ready = null;
    unawaited(_whileReady?.cancel());
    _whileReady = null;
  }

  /// The microphone to open now: what [prepare] found, or looked up now.
  Future<String?> readyMicrophone() async {
    final ready = _ready;
    unprepare();
    return (ready ?? _lookUp()).timeout(_patience, onTimeout: () => microphoneInUse);
  }

  Future<String?> _lookUp() async {
    final id = await wantedMicrophone();
    if (id != null && _system.microphoneIsSelected) {
      try {
        await use(id).timeout(_patience);
      } on Object {
        // Gone meanwhile: the calls hear of it as of an unplugged one
      }
    }
    return id;
  }

  @override
  Future<void> use(String deviceId) async {
    if (_inUse == deviceId) return;
    _opening = deviceId;
    _tell();
    try {
      await _system.useMicrophone(deviceId);
      microphoneInUse = deviceId;
    } finally {
      if (_opening == deviceId) {
        _opening = null;
        _tell();
      }
    }
  }

  @override
  void failed(String deviceId) => _failed.add(deviceId);

  @override
  void retry() => _failed.clear();

  /// Plays the calls on the chosen speaker, or on the system's default while
  /// it is away.
  Future<void> followSpeaker() async {
    try {
      final (devices, defaults) = await (list(), _system.defaults()).wait;
      final chosen = findDevice(devices.speakers, _speaker)?.id;
      for (final id in {?chosen, ?defaults.speaker, for (final d in devices.speakers) d.id}) {
        if (id == _speakerInUse) return;
        try {
          await _system.useSpeaker(id);
          _speakerInUse = id;
          return;
        } on Object {
          // Gone meanwhile: the next one
        }
      }
    } on Object {
      // No list: the calls play where they do.
    }
  }
}
