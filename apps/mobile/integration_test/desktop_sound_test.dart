import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:math' as math;
import 'dart:typed_data';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:integration_test/integration_test.dart';
import 'package:neopbx/core/platform/app_permissions.dart';
import 'package:neopbx/features/calls/call_providers.dart';
import 'package:neopbx/features/desktop/backed_sound_player.dart';
import 'package:neopbx/features/desktop/desktop_tone_player.dart';

/// The ring on a chosen output on a Mac (#1502), heard: tool/ci_desktop_sound_macos.sh installs
/// two virtual outputs (BlackHole 2ch, chosen; BlackHole 16ch, the default), records both from their
/// input side while this test plays, and measures each case of [_timeline] in the recordings.
const _timeline = String.fromEnvironment('NEOPBX_SOUND_TIMELINE');

/// A program that makes an output over BlackHole 2ch and removes it on SIGTERM
/// (tool/macos_sound_aggregate.swift): an output unplugged during a ring.
const _aggregateTool = String.fromEnvironment('NEOPBX_SOUND_AGGREGATE');

/// A folder the test and the script meet in: `quiet-done` from the test, `recording` from the script.
const _sync = String.fromEnvironment('NEOPBX_SOUND_SYNC');

/// A short tone, so a ring of a few seconds plays its buffer over and over.
Uint8List _sine({double seconds = 0.4, double hz = 440, int rate = 16000}) {
  final samples = (seconds * rate).round();
  final data = ByteData(44 + samples * 2);
  void ascii(int at, String s) {
    for (var i = 0; i < s.length; i++) {
      data.setUint8(at + i, s.codeUnitAt(i));
    }
  }

  ascii(0, 'RIFF');
  data.setUint32(4, 36 + samples * 2, Endian.little);
  ascii(8, 'WAVE');
  ascii(12, 'fmt ');
  data.setUint32(16, 16, Endian.little);
  data.setUint16(20, 1, Endian.little);
  data.setUint16(22, 1, Endian.little);
  data.setUint32(24, rate, Endian.little);
  data.setUint32(28, rate * 2, Endian.little);
  data.setUint16(32, 2, Endian.little);
  data.setUint16(34, 16, Endian.little);
  ascii(36, 'data');
  data.setUint32(40, samples * 2, Endian.little);
  for (var i = 0; i < samples; i++) {
    data.setInt16(44 + i * 2, (math.sin(2 * math.pi * hz * i / rate) * 16000).round(), Endian.little);
  }
  return data.buffer.asUint8List();
}

void main() {
  IntegrationTestWidgetsFlutterBinding.ensureInitialized();

  testWidgets('a Mac rings on the chosen output, on its default otherwise, and never silently', (tester) async {
    final cases = <Map<String, Object?>>[];
    final dir = Directory.systemTemp.createTempSync('neopbx-sound-');
    await tester.runAsync(() async {
      final tone = File('${dir.path}/tone.wav')..writeAsBytesSync(_sine());
      final now = DateTime.now;
      // [once]: a sound that ends by itself after that time, somewhere in [length]
      Future<void> heard(
        String name,
        Duration length, {
        required bool chosen,
        required bool byDefault,
        Duration? once,
      }) async {
        final from = now().millisecondsSinceEpoch;
        await Future<void>.delayed(length);
        cases.add({
          'case': name,
          'from': from,
          'to': now().millisecondsSinceEpoch,
          'BlackHole 2ch': chosen,
          'BlackHole 16ch': byDefault,
          'once': ?once?.inMilliseconds,
        });
      }

      // The runner's player straight, without the app's backup: what it cannot do fails here
      final player = ChannelSoundPlayer(null, false);
      final outputs = await player.devices();
      // ignore: avoid_print
      print('outputs: $outputs');
      final chosen = outputs.where((d) => d.name == 'BlackHole 2ch').single;
      expect(chosen.id, isNotEmpty, reason: 'the output by its UID');
      expect(chosen.input, isTrue, reason: 'BlackHole takes sound in too, as a headset does');
      expect(outputs.where((d) => d.name == 'BlackHole 16ch'), hasLength(1));

      // First a ring, the default output and the test tone while nothing records: the script reads TCC's
      // log for this time, where any microphone request is the app's (a ring must start no input)
      if (_sync.isNotEmpty) {
        // Each part on its own, with a pause between: the script counts TCC's microphone requests in each.
        // just_audio, macOS' player before #1502, plays on the same output for comparison: the virtual
        // outputs here have an input side too, as a headset has
        Future<void> quiet(String name, Future<void> Function() play, Future<void> Function() stop) async {
          final from = now().millisecondsSinceEpoch;
          await play();
          await Future<void>.delayed(const Duration(seconds: 2));
          await stop();
          cases.add({'case': name, 'from': from, 'to': now().millisecondsSinceEpoch, 'quiet': true});
          await Future<void>.delayed(const Duration(seconds: 3));
        }

        // just_audio first, then ours, then just_audio again: whether macOS checks the first players of a
        // process, whichever they are, or ours
        final before = JustAudioSoundPlayer();
        await quiet('just_audio on the default, first', () => before.play(tone.path, loop: true), before.stop);
        await quiet('our player on the default, BlackHole 16ch', () => player.play(tone.path, loop: true), player.stop);
        // Without the microphone permission (P160): BlackHole has an input side, so the ring goes to the default
        player.microphoneAllowed = () async => false;
        await quiet(
          'our player on the chosen output without the permission, BlackHole 2ch',
          () => player.play(tone.path, loop: true, device: chosen.id),
          player.stop,
        );
        player.microphoneAllowed = null;
        await quiet('just_audio on the default, last', () => before.play(tone.path, loop: true), before.stop);
        // Settings' list of outputs alone, no sound: whether reading the devices makes macOS ask
        await quiet('the outputs listed, no sound', () async => player.devices(), () async {});
        File('$_sync/quiet-done').writeAsStringSync('');
        final recording = File('$_sync/recording');
        for (var i = 0; i < 120 && !recording.existsSync(); i++) {
          await Future<void>.delayed(const Duration(milliseconds: 500));
        }
        expect(recording.existsSync(), isTrue, reason: 'the recorders did not start');
        await Future<void>.delayed(const Duration(seconds: 2));
      }

      // With the microphone permission (unset: allowed) the chosen output rings
      await player.play(tone.path, loop: true, device: chosen.id);
      expect(player.fellBack.value, isFalse, reason: 'played on the chosen output');
      await heard(
        'the chosen output, its short buffer over and over',
        const Duration(seconds: 4),
        chosen: true,
        byDefault: false,
      );

      await player.stop();
      await heard('stopped', const Duration(seconds: 2), chosen: false, byDefault: false);

      // Without it, an output with an input side is not rung on: the default rings, and it is not "gone"
      player.microphoneAllowed = () async => false;
      await player.play(tone.path, loop: true, device: chosen.id);
      expect(player.fellBack.value, isFalse, reason: 'held for the permission, not unplugged');
      await heard(
        'a chosen output with an input side, without the microphone permission: the default',
        const Duration(seconds: 3),
        chosen: false,
        byDefault: true,
      );
      await player.stop();
      player.microphoneAllowed = null;

      await player.play(tone.path, loop: true);
      expect(player.fellBack.value, isFalse);
      await heard('no output chosen: the default', const Duration(seconds: 3), chosen: false, byDefault: true);

      await player.play(tone.path, loop: true, device: 'not-there');
      expect(player.fellBack.value, isTrue, reason: 'an output that is not there is said');
      await heard(
        'an output that is not there: the default',
        const Duration(seconds: 3),
        chosen: false,
        byDefault: true,
      );
      await player.stop();
      await heard('stopped again', const Duration(seconds: 2), chosen: false, byDefault: false);

      if (_aggregateTool.isNotEmpty) {
        final tool = await Process.start(_aggregateTool, ['create', chosen.id]);
        final lines = tool.stdout.transform(utf8.decoder).transform(const LineSplitter()).asBroadcastStream();
        await lines.firstWhere((l) => l.startsWith('created')).timeout(const Duration(seconds: 30));
        final aggregate = (await player.devices()).where((d) => d.id == 'neopbx-test-output').single;
        await player.play(tone.path, loop: true, device: aggregate.id);
        expect(player.fellBack.value, isFalse);
        await heard('an output over BlackHole 2ch, chosen', const Duration(seconds: 3), chosen: true, byDefault: false);
        final fellBack = Completer<void>();
        void said() {
          if (player.fellBack.value && !fellBack.isCompleted) fellBack.complete();
        }

        player.fellBack.addListener(said);
        tool.kill(ProcessSignal.sigterm);
        await lines.firstWhere((l) => l.startsWith('destroyed')).timeout(const Duration(seconds: 30));
        await fellBack.future.timeout(
          const Duration(seconds: 10),
          onTimeout: () => fail('no fellBack after the output went'),
        );
        player.fellBack.removeListener(said);
        await Future<void>.delayed(const Duration(milliseconds: 500));
        await heard(
          'that output unplugged during the ring: the default',
          const Duration(seconds: 3),
          chosen: false,
          byDefault: true,
        );
        await player.stop();
      }

      // Settings' test tone, through the app's own player as Settings has it (the backed one)
      final container = ProviderContainer(
        overrides: [appPermissionsProvider.overrideWithValue(FakeAppPermissions(microphone: PermissionState.granted))],
      );
      final app = container.read(soundPlayerProvider)!;
      expect(app, isA<BackedSoundPlayer>());
      final tones = DesktopTonePlayer(app, folder: () async => dir, ringDevice: () => chosen.id);
      await tones.playTestTone();
      expect(app.fellBack.value, isFalse, reason: 'the test tone played on the chosen output, not on the backup');
      await heard(
        'the test tone of Settings on the chosen output',
        const Duration(seconds: 2),
        chosen: true,
        byDefault: false,
        once: const Duration(milliseconds: 850),
      );
      await tones.stopTestTone();
      await tones.dispose();
      container.dispose();
    });
    if (_timeline.isNotEmpty) File(_timeline).writeAsStringSync(cases.map(jsonEncode).join('\n'));
    // The tone player removes its folder (this one) when it ends
    if (dir.existsSync()) dir.deleteSync(recursive: true);
  });
}
