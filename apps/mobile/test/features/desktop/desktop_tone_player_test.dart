import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:math' as math;

import 'package:flutter/foundation.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/app/providers.dart';
import 'package:neopbx/core/storage/stores.dart';
import 'package:neopbx/features/calls/call_devices.dart';
import 'package:neopbx/features/calls/call_providers.dart';
import 'package:neopbx/features/calls/call_tones.dart';
import 'package:neopbx/features/desktop/desktop_tone_player.dart';
import 'package:neopbx/features/settings/call_audio_service.dart';
import 'package:neopbx/features/settings/settings_providers.dart';
import 'package:telecom/telecom.dart' as tc;

class _Recorder implements SoundPlayer {
  final played = <(String, bool)>[];
  final devicesUsed = <String?>[];
  int stops = 0;

  @override
  Future<void> play(String path, {required bool loop, String? device}) async {
    played.add((path, loop));
    devicesUsed.add(device);
  }

  @override
  ValueListenable<bool> get fellBack => fallback;
  final fallback = ValueNotifier(false);

  @override
  Future<void> stop() async => stops++;

  @override
  Future<List<SoundDevice>> devices() async => outputs;
  List<SoundDevice> outputs = const [];
}

/// A program that ends when told, as paplay ends after its file.
class _FakeProcess implements Process {
  final _exit = Completer<int>();
  bool killed = false;

  void finish([int code = 0]) {
    if (!_exit.isCompleted) _exit.complete(code);
  }

  @override
  Future<int> get exitCode => _exit.future;

  @override
  bool kill([ProcessSignal signal = ProcessSignal.sigterm]) {
    killed = true;
    finish();
    return true;
  }

  @override
  Stream<List<int>> get stdout => const Stream.empty();

  @override
  Stream<List<int>> get stderr => const Stream.empty();

  @override
  dynamic noSuchMethod(Invocation invocation) => super.noSuchMethod(invocation);
}

/// Waits until [done] holds, at most two seconds: the machine may be busy.
Future<void> _until(bool Function() done) async {
  final end = DateTime.now().add(const Duration(seconds: 2));
  while (!done() && DateTime.now().isBefore(end)) {
    await Future<void>.delayed(const Duration(milliseconds: 5));
  }
}

void main() {
  late Directory dir;
  setUp(() async => dir = await Directory.systemTemp.createTemp('neopbx-tones-test'));
  tearDown(() async {
    if (dir.existsSync()) await dir.delete(recursive: true);
  });

  test('plays the phone app\'s tones as WAV files, looping ringing and ring-back', () async {
    final sound = _Recorder();
    final tones = DesktopTonePlayer(sound, folder: () async => dir);
    await tones.playRingback();
    expect(sound.played.single.$2, isTrue);
    final wav = File(sound.played.single.$1);
    expect(wav.existsSync(), isTrue);
    expect(String.fromCharCodes(wav.readAsBytesSync().take(4)), 'RIFF');

    // Stopping another tone leaves ring-back alone.
    await tones.stopRingtone();
    expect(sound.stops, 0);
    await tones.stopRingback();
    expect(sound.stops, 1);

    await tones.playRingtone(RingToneChoice.classic);
    expect(sound.played.last.$1, endsWith('ring_classic.wav'));
    expect(sound.played.last.$2, isTrue);
    await tones.stopRingtone();
    await tones.playTestTone();
    expect(sound.played.last.$2, isFalse);

    await tones.dispose();
    expect(dir.existsSync(), isFalse, reason: 'the tone files go with the player');
  });

  test('the call-waiting tone loops quietly: 425 Hz twice 0.2 s, then 5 s of quiet (#1289)', () async {
    final sound = _Recorder();
    final tones = DesktopTonePlayer(sound, folder: () async => dir);
    await tones.playCallWaiting();
    expect(sound.played.single.$1, endsWith('call_waiting.wav'));
    expect(sound.played.single.$2, isTrue, reason: 'repeated while the second call rings');
    await tones.stopRingtone();
    expect(sound.stops, 0, reason: 'stopping another tone leaves it alone');
    await tones.stopCallWaiting();
    expect(sound.stops, 1);

    final wav = CallToneGenerator.callWaitingWav();
    final samples = ByteData.sublistView(wav, 44);
    double peak(double from, double to) {
      var p = 0;
      for (
        var i = (from * CallToneGenerator.sampleRate).round();
        i < (to * CallToneGenerator.sampleRate).round();
        i++
      ) {
        p = math.max(p, samples.getInt16(i * 2, Endian.little).abs());
      }
      return p / 32768;
    }

    expect(samples.lengthInBytes ~/ 2, 5600 * CallToneGenerator.sampleRate ~/ 1000);
    expect(peak(0.05, 0.15), inInclusiveRange(0.05, 0.15), reason: 'first beep, quiet under the call');
    expect(peak(0.22, 0.38), 0, reason: 'the gap');
    expect(peak(0.45, 0.55), greaterThan(0.05), reason: 'second beep');
    expect(peak(0.65, 5.6), 0, reason: 'then quiet');
    await tones.dispose();
  });

  test('a stop while the tone file is still being written keeps the ringer silent', () async {
    final sound = _Recorder();
    final folder = Completer<Directory>();
    final tones = DesktopTonePlayer(sound, folder: () => folder.future);
    // The call rings, and its caller gives up before the first ring's file
    // is on disk.
    final ringing = tones.playRingtone(RingToneChoice.classic);
    await tones.stopRingtone();
    folder.complete(dir);
    await ringing;
    expect(sound.played, isEmpty, reason: 'no ringer left playing after the call went');
    expect(tones.playing, isNull);
  });

  test('Linux: the first player there is, again and again while it loops, until stopped', () async {
    final started = <String>[];
    final processes = <_FakeProcess>[];
    final player = LinuxSoundPlayer(
      start: (exe, args) async {
        started.add(exe);
        if (exe == 'paplay') throw const ProcessException('paplay', [], 'not found');
        final p = _FakeProcess();
        processes.add(p);
        return p;
      },
    );
    await player.play('/tmp/ring.wav', loop: true);
    await _until(() => started.length >= 2);
    expect(started, ['paplay', 'pw-play']);
    processes.single.finish();
    await _until(() => started.length >= 3);
    expect(started.last, 'pw-play', reason: 'it plays again, with the player it found');
    expect(processes, hasLength(2));

    await player.stop();
    expect(processes.last.killed, isTrue);
    await Future<void>.delayed(const Duration(milliseconds: 50));
    expect(processes, hasLength(2), reason: 'stopped means no next round');
  });

  test(
    'it rings on the chosen output, and the test tone, ring-back and call waiting play on the speaker for calls',
    () async {
      final sound = _Recorder();
      String? device = 'alsa_output.usb-speaker';
      const speaker = CallDevice('the call engine\'s id', 'Headset');
      sound.outputs = const [SoundDevice('headset', 'Headset')];
      final tones = DesktopTonePlayer(sound, folder: () async => dir, ringDevice: () => device, speaker: () => speaker);
      await tones.playRingtone(RingToneChoice.chord);
      await tones.stopRingtone();
      await tones.playTestTone(on: speaker);
      await tones.stopTestTone();
      await tones.playRingback();
      await tones.stopRingback();
      await tones.playCallWaiting();
      await tones.stopCallWaiting();
      expect(sound.devicesUsed, ['alsa_output.usb-speaker', 'headset', 'headset', 'headset']);
      device = null;
      await tones.playRingtone(RingToneChoice.chord);
      expect(sound.devicesUsed.last, isNull, reason: 'the system\'s own output');
    },
  );

  test('the ringing volume is in the sound itself, and the other tones stay as loud as they are', () async {
    final sound = _Recorder();
    var volume = 0.5;
    final tones = DesktopTonePlayer(sound, folder: () async => dir, ringVolume: () => volume);
    int peak() {
      final data = ByteData.sublistView(File(sound.played.last.$1).readAsBytesSync(), 44);
      return [for (var i = 0; i < data.lengthInBytes; i += 2) data.getInt16(i, Endian.little).abs()].reduce(math.max);
    }

    await tones.playRingtone(RingToneChoice.chord);
    await tones.stopRingtone();
    final half = peak();
    volume = 1;
    await tones.playRingtone(RingToneChoice.chord);
    await tones.stopRingtone();
    expect(half / peak(), closeTo(0.25, 0.01));
    volume = 0;
    await tones.playTestTone();
    expect(peak(), greaterThan(1000));
  });

  test('Linux: each player names the output its own way; aplay plays on the default', () {
    expect(LinuxSoundPlayer.deviceArguments('paplay', 'sink-a'), ['--device=sink-a']);
    expect(LinuxSoundPlayer.deviceArguments('pw-play', 'sink-a'), ['--target=sink-a']);
    expect(LinuxSoundPlayer.deviceArguments('aplay', 'sink-a'), isEmpty);
    expect(LinuxSoundPlayer.deviceArguments('paplay', null), isEmpty);
  });

  test('Linux: an output that is gone rings on the system\'s own, never silent', () async {
    final started = <List<String>>[];
    final processes = <_FakeProcess>[];
    final player = LinuxSoundPlayer(
      start: (exe, args) async {
        started.add([exe, ...args]);
        final p = _FakeProcess();
        processes.add(p);
        return p;
      },
    );
    await player.play('/tmp/ring.wav', loop: true, device: 'unplugged');
    await _until(() => started.isNotEmpty);
    expect(started.first, ['paplay', '--device=unplugged', '/tmp/ring.wav']);
    processes.single.finish(1); // paplay: no such sink
    await _until(() => started.length >= 2);
    expect(started[1], ['paplay', '/tmp/ring.wav']);
    await player.stop();
  });

  test('a ring tone preview never silences a call that rings, and its stop stops only itself', () async {
    final sound = _Recorder();
    final tones = DesktopTonePlayer(sound, folder: () async => dir);
    await tones.playRingtonePreview(RingToneChoice.chord);
    expect(tones.playing, 'preview:ring_chord');
    expect(sound.played.last.$2, isFalse, reason: 'a preview plays once');

    // A call comes while the preview plays: its ringing, looped.
    await tones.playRingtone(RingToneChoice.chord);
    expect(tones.playing, 'ring:ring_chord');
    expect(sound.played.last.$2, isTrue);
    final plays = sound.played.length;
    final stops = sound.stops;

    // The person closes the sheet: the call goes on ringing.
    await tones.stopRingtonePreview();
    await tones.playRingtonePreview(RingToneChoice.classic);
    expect(tones.playing, 'ring:ring_chord');
    expect(sound.played, hasLength(plays));
    expect(sound.stops, stops);

    await tones.stopRingtone();
    expect(tones.playing, isNull);
    // A preview after the call plays again, also the same one twice.
    await tones.playRingtonePreview(RingToneChoice.classic);
    await tones.playRingtonePreview(RingToneChoice.classic);
    expect(sound.played.length, plays + 2);
  });

  test('a test tone that played out does not play again when a preview is closed', () async {
    final sound = _Recorder();
    final tones = DesktopTonePlayer(sound, folder: () async => dir);
    await tones.playTestTone();
    await tones.playRingtonePreview(RingToneChoice.chord);
    await tones.stopRingtonePreview();
    expect(tones.playing, isNull);
    expect(sound.played, hasLength(2));

    // The other way round: the test tone, not the preview before it.
    await tones.playRingtonePreview(RingToneChoice.chord);
    await tones.playTestTone();
    expect(tones.playing, 'test:test_tone');
  });

  test('ring-back that comes during the call-waiting tone waits for it', () async {
    final sound = _Recorder();
    final tones = DesktopTonePlayer(sound, folder: () async => dir);
    await tones.playCallWaiting();
    await tones.playRingback();
    expect(tones.playing, 'call_waiting:call_waiting');
    expect(sound.played, hasLength(1));
    await tones.stopCallWaiting();
    expect(tones.playing, 'ringback:ringback');
    await tones.stopRingback();
    expect(tones.playing, isNull);
    expect(sound.stops, greaterThan(0));
  });

  test('Linux: a player that cannot play on the default either: the next one, never silent', () async {
    final started = <List<String>>[];
    final processes = <_FakeProcess>[];
    final player = LinuxSoundPlayer(
      start: (exe, args) async {
        started.add([exe, ...args]);
        final p = _FakeProcess();
        processes.add(p);
        return p;
      },
    );
    await player.play('/tmp/ring.wav', loop: true, device: 'unplugged');
    await _until(() => started.isNotEmpty);
    processes.last.finish(1); // paplay: no such sink
    await _until(() => started.length >= 2);
    expect(started[1], ['paplay', '/tmp/ring.wav']);
    processes.last.finish(1); // paplay: no sound server at all
    await _until(() => started.length >= 3);
    expect(started[2], ['pw-play', '/tmp/ring.wav'], reason: 'the next player, not paplay again');
    processes.last.finish(); // played to its end
    await _until(() => started.length >= 4);
    expect(started[3], ['pw-play', '/tmp/ring.wav'], reason: 'it rings on with the one that works');

    // The next ring starts with the one that works.
    await player.play('/tmp/ring.wav', loop: false);
    await _until(() => started.length >= 5);
    expect(started[4].first, 'pw-play');
    await player.stop();
  });

  test('Linux: a player that failed at one ring is tried again at the next, not switched off for good', () async {
    final started = <List<String>>[];
    final processes = <_FakeProcess>[];
    final player = LinuxSoundPlayer(
      start: (exe, args) async {
        started.add([exe, ...args]);
        final p = _FakeProcess();
        processes.add(p);
        return p;
      },
    );
    await player.play('/tmp/ring.wav', loop: false);
    await _until(() => started.isNotEmpty);
    processes.last.finish(1); // paplay: no sound server right now
    await _until(() => started.length >= 2);
    expect(started[1].first, 'pw-play');
    processes.last.finish();

    // The next ring: pw-play fails now, and paplay is asked again (the
    // sound server is back), not left out until the app restarts.
    await player.play('/tmp/ring.wav', loop: false);
    await _until(() => started.length >= 3);
    expect(started[2].first, 'pw-play');
    processes.last.finish(1);
    await _until(() => started.length >= 4);
    expect(started[3].first, 'paplay');
    await player.stop();
  });

  test('Linux: a player that cannot name the output rings on the system\'s own and says so', () async {
    final player = LinuxSoundPlayer(players: const ['aplay'], start: (exe, args) async => _FakeProcess());
    await player.play('/tmp/ring.wav', loop: false, device: 'usb-speaker');
    await _until(() => player.fellBack.value);
    expect(player.fellBack.value, isTrue);
    await player.stop();
  });

  test('a call that rings before the saved settings are read rings on the saved output', () async {
    debugDefaultTargetPlatformOverride = TargetPlatform.linux;
    addTearDown(() => debugDefaultTargetPlatformOverride = null);
    final sound = _Recorder();
    // Settings that take a moment to read, as from the disk at the start.
    final slow = _SlowPrefs({
      CallSettingsController.key: jsonEncode(const CallSettings(ringDevice: 'usb-speaker').toJson()),
    });
    final container = ProviderContainer(
      overrides: [
        soundPlayerProvider.overrideWithValue(sound),
        telecomProvider.overrideWithValue(tc.FakeTelecom()),
        preferencesProvider.overrideWithValue(slow),
      ],
    );
    addTearDown(container.dispose);
    final tones = container.read(callTonePlayerProvider);
    await tones.playRingtone(RingToneChoice.chord);
    await _until(() => sound.devicesUsed.isNotEmpty);
    expect(sound.devicesUsed.single, 'usb-speaker');
    await tones.dispose();
  });

  test('Linux: the outputs are PulseAudio\'s sinks, by their description', () async {
    const json =
        '[{"index":0,"name":"alsa_output.pci-0000_00_1f.3.analog-stereo","description":"Built-in Audio Analog Stereo"},'
        '{"index":1,"name":"bluez_output.headset","description":""}]';
    final player = LinuxSoundPlayer(run: (exe, args) async => ProcessResult(1, 0, json, ''));
    expect(await player.devices(), const [
      SoundDevice('alsa_output.pci-0000_00_1f.3.analog-stereo', 'Built-in Audio Analog Stereo'),
      SoundDevice('bluez_output.headset', 'bluez_output.headset'),
    ]);
    final none = LinuxSoundPlayer(run: (exe, args) async => throw const ProcessException('pactl', [], 'not found'));
    expect(await none.devices(), isEmpty);
  });
}

/// Preferences that answer after a short while, as a disk at the start.
class _SlowPrefs extends MemoryPreferencesStore {
  _SlowPrefs(super.values);

  @override
  Future<String?> getString(String key) async {
    await Future<void>.delayed(const Duration(milliseconds: 50));
    return super.getString(key);
  }
}
