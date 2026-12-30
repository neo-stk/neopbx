import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:flutter_webrtc/flutter_webrtc.dart' as rtc;

import 'call_devices.dart';
import 'flutter_webrtc_media_engine.dart';

/// [SystemDevices] of a computer, over `flutter_webrtc`.
class FlutterWebRtcSystemDevices implements SystemDevices {
  FlutterWebRtcSystemDevices({Future<({String? microphone, String? speaker})> Function()? defaults, bool? macOS})
      : _defaults = defaults,
        _macOS = macOS ?? Platform.isMacOS;

  final bool _macOS;

  /// The system's default devices by their id, which WebRTC does not say on
  /// Windows: the app asks the system there.
  final Future<({String? microphone, String? speaker})> Function()? _defaults;

  /// WebRTC's own entry for the default: `default: ` and its name on Linux,
  /// `default` on macOS, none on Windows. The sound on it moves along when the
  /// default changes.
  bool _isDefault(rtc.MediaDeviceInfo d) =>
      Platform.isLinux && d.deviceId.startsWith('default: ') || _macOS && d.deviceId == 'default';

  static Future<List<rtc.MediaDeviceInfo>> _all() => rtc.navigator.mediaDevices.enumerateDevices();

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
    if (!Platform.isWindows) {
      return (microphone: SystemDevices.followed, speaker: SystemDevices.followed);
    }
    return await _defaults?.call() ?? (microphone: null, speaker: null);
  }

  @override
  bool get microphoneIsSelected => _macOS;

  @override
  Future<String?> followedMicrophone() async {
    final d = _of(await _all(), 'audioinput').where(_isDefault).firstOrNull;
    return d?.label.replaceFirst('default: ', '');
  }

  @override
  Future<void> useMicrophone(String id) => _oneByOne(() => _useMicrophone(id));

  Future<void> _useMicrophone(String id) async {
    Future<void> select() => _use(id, 'audioinput', rtc.Helper.selectAudioInput);
    await (_macOS ? FlutterWebRtcPeerConnection.whileNoneSends(select) : select());
    _microphone = id;
  }

  @override
  Future<void> useSpeaker(String id) => _oneByOne(() => _macOS ? _useMacSpeaker(id) : _useSpeaker(id));

  Future<void> _useSpeaker(String id) => _use(id, 'audiooutput', rtc.Helper.selectAudioOutput);

  /// Another speaker stops both directions of a call on macOS until the
  /// microphone is taken again while WebRTC records.
  Future<void> _useMacSpeaker(String id) => FlutterWebRtcPeerConnection.whileOneSends(() async {
        await _useSpeaker(id);
        try {
          await _useMicrophone(_microphone);
        } on Object {
          await _useMicrophone(SystemDevices.followed);
        }
      });

  /// The microphone taken last.
  String _microphone = SystemDevices.followed;

  /// A headset that goes changes both: macOS takes no other speaker while the
  /// microphone changes, and no call may begin to send meanwhile.
  Future<void> _oneByOne(Future<void> Function() change) =>
      _macOS ? FlutterWebRtcPeerConnection.changeDevice(change) : change();

  Future<void> _use(String id, String kind, Future<void> Function(String id) select) async {
    if (id != SystemDevices.followed) return select(id);
    Future<String> now() async => _of(await _all(), kind).firstWhere(_isDefault).deviceId;
    try {
      await select(await now());
    } on Exception {
      // Its name carries the device behind it, which can change in between
      await select(await now());
    }
  }

  /// How often the devices are looked at where the system does not tell.
  static const _every = Duration(seconds: 2);

  @override
  Stream<void> get changes {
    Process? pactl;
    Timer? timer;
    Timer? settle;
    String? before;
    // Closed with its last listener, below
    // ignore: close_sinks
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
        unawaited(
          process.exitCode.then((_) {
            if (identical(pactl, process)) poll();
          }),
        );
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
