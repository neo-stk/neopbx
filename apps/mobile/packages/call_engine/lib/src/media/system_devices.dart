import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:flutter_webrtc/flutter_webrtc.dart' as rtc;

import 'call_devices.dart';

/// [SystemDevices] of a computer, over `flutter_webrtc`.
class FlutterWebRtcSystemDevices implements SystemDevices {
  FlutterWebRtcSystemDevices({Future<({String? microphone, String? speaker})> Function()? defaults})
      : _defaults = defaults;

  /// The system's default devices by their id. WebRTC names them on Linux
  /// only; elsewhere the app asks the system.
  final Future<({String? microphone, String? speaker})> Function()? _defaults;

  /// PulseAudio's default stands first in WebRTC's list as "default: <its
  /// name>": the sound on it moves along when the default changes.
  static bool _isDefault(rtc.MediaDeviceInfo d) => Platform.isLinux && d.deviceId.startsWith('default: ');

  Future<List<rtc.MediaDeviceInfo>> _all() => rtc.navigator.mediaDevices.enumerateDevices();

  static Iterable<rtc.MediaDeviceInfo> _of(List<rtc.MediaDeviceInfo> all, String kind) =>
      all.where((d) => d.kind == kind && d.deviceId.isNotEmpty);

  @override
  Future<CallDeviceList> list() async {
    final all = await _all();
    List<CallDevice> of(String kind) => [
          for (final d in _of(all, kind))
            if (!_isDefault(d)) CallDevice(d.deviceId, d.label),
        ];
    return CallDeviceList(microphones: of('audioinput'), speakers: of('audiooutput'));
  }

  @override
  Future<({String? microphone, String? speaker})> defaults() async {
    if (Platform.isLinux) {
      return (microphone: SystemDevices.followed, speaker: SystemDevices.followed);
    }
    return await _defaults?.call() ?? (microphone: null, speaker: null);
  }

  @override
  Future<void> useMicrophone(String id) async => rtc.Helper.selectAudioInput(await _real(id, 'audioinput'));

  @override
  Future<void> useSpeaker(String id) async => rtc.Helper.selectAudioOutput(await _real(id, 'audiooutput'));

  Future<String> _real(String id, String kind) async =>
      id == SystemDevices.followed ? _of(await _all(), kind).firstWhere(_isDefault).deviceId : id;

  /// How often the devices are looked at where the system does not tell.
  static const _every = Duration(seconds: 2);

  @override
  Stream<void> get changes {
    Process? pactl;
    Timer? timer;
    Timer? settle;
    String? before;
    late final StreamController<void> out;

    Future<void> look() async {
      try {
        final d = await defaults();
        final now = '${(await list()).all} ${d.microphone} ${d.speaker}';
        if (before != null && before != now && !out.isClosed) out.add(null);
        before = now;
      } on Object {
        // Looked at again.
      }
    }

    void poll() {
      if (out.isClosed || !out.hasListener) return;
      timer ??= Timer.periodic(_every, (_) => unawaited(look()));
      unawaited(look());
    }

    Future<void> listen() async {
      if (!Platform.isLinux) return poll();
      try {
        // WebRTC says nothing on Linux; PulseAudio and PipeWire do
        final process = await Process.start('pactl', ['subscribe'], environment: {'LC_ALL': 'C'});
        if (!out.hasListener) {
          process.kill();
          return;
        }
        pactl = process;
        unawaited(process.stderr.drain<void>());
        process.stdout.transform(utf8.decoder).transform(const LineSplitter()).listen((line) {
          if (!RegExp("'(new|remove)' on (sink|source) #|'change' on server").hasMatch(line)) return;
          // One headset brings several lines
          settle?.cancel();
          settle = Timer(const Duration(milliseconds: 150), () {
            if (!out.isClosed) out.add(null);
          });
        }, onError: (Object _) {});
        // Ended by itself: no pactl server, or a restart of the sound service
        unawaited(process.exitCode.then((_) {
          if (identical(pactl, process)) poll();
        }));
      } on ProcessException {
        poll();
      }
    }

    out = StreamController<void>(
      onListen: () => unawaited(listen()),
      onCancel: () {
        timer?.cancel();
        settle?.cancel();
        final p = pactl;
        pactl = null;
        p?.kill();
      },
    );
    return out.stream;
  }
}
