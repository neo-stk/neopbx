import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart';
import 'package:just_audio/just_audio.dart';

import '../../core/logging/app_log.dart';
import 'desktop_tone_player.dart';

/// A [SoundPlayer] on `just_audio`, which plays on the system's own output
/// only: what macOS rang with before it could pick an output, kept as the
/// backup of [BackedSoundPlayer].
class JustAudioSoundPlayer implements SoundPlayer {
  JustAudioSoundPlayer({AudioPlayer Function()? createPlayer}) : _createPlayer = createPlayer ?? AudioPlayer.new;

  final AudioPlayer Function() _createPlayer;
  AudioPlayer? _player;
  final _fellBack = ValueNotifier(false);

  @override
  ValueListenable<bool> get fellBack => _fellBack;

  @override
  Future<void> play(String path, {required bool loop, String? device}) async {
    final player = _player ??= _createPlayer();
    await player.stop();
    await player.setFilePath(path);
    await player.setLoopMode(loop ? LoopMode.one : LoopMode.off);
    // play() ends with the sound; the ring goes on meanwhile
    unawaited(player.play());
  }

  @override
  Future<void> stop() async => _player?.stop();

  @override
  Future<List<SoundDevice>> devices() async => const [];
}

/// macOS: the ring on the chosen output ([primary], the runner's
/// AVAudioEngine), and when that cannot play at all (an error, a runner
/// without the player, a ring that stops and cannot go on) the same sound
/// through [backup] on the system's own output, logged (`ring_fallback`)
/// and said in Settings like an output that is not there: a call never
/// rings silently.
class BackedSoundPlayer implements SoundPlayer {
  BackedSoundPlayer({required this._primary, required this._backup}) {
    _primary.onFailed = _takeOver;
    _primary.fellBack.addListener(_follow);
  }

  final ChannelSoundPlayer _primary;
  final SoundPlayer _backup;
  final _fellBack = ValueNotifier(false);

  /// The sound asked for last, while it is wanted.
  ({String path, bool loop})? _wanted;
  bool _onBackup = false;

  @override
  ValueListenable<bool> get fellBack => _fellBack;

  void _follow() => _fellBack.value = _onBackup || _primary.fellBack.value;

  @override
  Future<void> play(String path, {required bool loop, String? device}) async {
    _wanted = (path: path, loop: loop);
    if (_onBackup) {
      _onBackup = false;
      await _backup.stop();
    }
    try {
      await _primary.play(path, loop: loop, device: device);
      _follow();
    } on Object catch (e) {
      await _takeOver(e is PlatformException ? int.tryParse('${e.details}') ?? -1 : -1);
    }
  }

  /// The primary player cannot play the wanted sound: the backup does.
  Future<void> _takeOver(int code) async {
    final wanted = _wanted;
    if (wanted == null) return;
    appLog?.log('ring_fallback', {'error': code});
    _onBackup = true;
    _follow();
    await _backup.play(wanted.path, loop: wanted.loop);
  }

  @override
  Future<void> stop() async {
    _wanted = null;
    try {
      await _primary.stop();
    } on Object {
      // Nothing of the primary's plays then.
    }
    if (_onBackup) {
      _onBackup = false;
      await _backup.stop();
    }
  }

  @override
  Future<List<SoundDevice>> devices() => _primary.devices();
}
