import 'dart:convert';
import 'dart:io';

import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/core/logging/app_log.dart';
import 'package:neopbx/features/calls/call_providers.dart';
import 'package:neopbx/features/desktop/backed_sound_player.dart';
import 'package:neopbx/features/desktop/desktop_tone_player.dart';

/// macOS never rings silently: what the runner's player on the chosen output
/// cannot play goes through just_audio on the system's own output, logged
/// (#1502).

/// just_audio's place, recording what it was asked.
class _Backup implements SoundPlayer {
  final plays = <({String path, bool loop})>[];
  int stops = 0;

  @override
  final fellBack = ValueNotifier(false);

  @override
  Future<void> play(String path, {required bool loop, String? device}) async => plays.add((path: path, loop: loop));

  @override
  Future<void> stop() async => stops++;

  @override
  Future<List<SoundDevice>> devices() async => const [];
}

const _channel = MethodChannel('neopbx.test/backed_sound');

void _runner(Future<Object?> Function(MethodCall call)? handler) {
  TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(_channel, handler);
}

/// The runner telling the app something, as `invokeMethod` from Swift.
Future<void> _runnerSays(String method, [Object? arguments]) async {
  await TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.handlePlatformMessage(
    _channel.name,
    const StandardMethodCodec().encodeMethodCall(MethodCall(method, arguments)),
    (_) {},
  );
}

Future<List<Map<String, Object?>>> _records(AppLog log) async {
  await log.flush(limit: const Duration(minutes: 2));
  final file = File(log.path);
  if (!file.existsSync()) return const [];
  return [for (final l in file.readAsLinesSync()) jsonDecode(l) as Map<String, Object?>];
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  late Directory dir;
  late AppLog log;

  setUp(() {
    dir = Directory.systemTemp.createTempSync('neopbx-backed-sound');
    log = appLog = AppLog(dir.path);
  });

  tearDown(() async {
    _runner(null);
    appLog = null;
    await log.close();
    dir.deleteSync(recursive: true);
  });

  test('a ring the runner refuses plays through just_audio, logged and said', () async {
    _runner(
      (call) async => call.method == 'play' ? throw PlatformException(code: 'play_failed', details: -10851) : null,
    );
    final backup = _Backup();
    final player = BackedSoundPlayer(primary: ChannelSoundPlayer(_channel, false), backup: backup);
    await player.play('ring.wav', loop: true, device: 'BlackHole2ch_UID');
    expect(backup.plays, [(path: 'ring.wav', loop: true)]);
    expect(player.fellBack.value, isTrue);
    final records = await _records(log);
    expect(records.where((r) => r['event'] == 'ring_fallback').single['error'], -10851);
    await player.stop();
    expect(backup.stops, 1);
  });

  test('a runner without the player rings through just_audio', () async {
    // No handler: MissingPluginException, as on a host whose runner lacks the plugin
    final backup = _Backup();
    final player = BackedSoundPlayer(primary: ChannelSoundPlayer(_channel, false), backup: backup);
    await player.play('test.wav', loop: false);
    expect(backup.plays, [(path: 'test.wav', loop: false)]);
    expect((await _records(log)).where((r) => r['event'] == 'ring_fallback'), hasLength(1));
  });

  test('a ring the runner plays leaves just_audio alone, and says an output that was not there', () async {
    var fallback = false;
    _runner((call) async => call.method == 'play' ? {'fallback': fallback} : null);
    final backup = _Backup();
    final player = BackedSoundPlayer(primary: ChannelSoundPlayer(_channel, false), backup: backup);
    await player.play('ring.wav', loop: true, device: 'BlackHole2ch_UID');
    expect(backup.plays, isEmpty);
    expect(player.fellBack.value, isFalse);
    fallback = true;
    await player.play('ring.wav', loop: true, device: 'gone');
    expect(backup.plays, isEmpty);
    expect(player.fellBack.value, isTrue);
    expect((await _records(log)).where((r) => r['event'] == 'ring_fallback'), isEmpty);
  });

  test('a ring that stops and cannot go on in the runner goes on through just_audio', () async {
    _runner((call) async => call.method == 'play' ? {'fallback': false} : null);
    final backup = _Backup();
    final player = BackedSoundPlayer(primary: ChannelSoundPlayer(_channel, false), backup: backup);
    await player.play('ring.wav', loop: true, device: 'BlackHole2ch_UID');
    await _runnerSays('failed', -1);
    expect(backup.plays, [(path: 'ring.wav', loop: true)]);
    expect(player.fellBack.value, isTrue);
    // A stopped ring that fails after its stop does not start again
    await player.stop();
    await _runnerSays('failed', -1);
    expect(backup.plays, hasLength(1));
    // The next ring is the runner's again
    await player.play('ring.wav', loop: true, device: 'BlackHole2ch_UID');
    expect(backup.plays, hasLength(1));
    expect(player.fellBack.value, isFalse);
  });

  test('the test tone of Settings takes the same way: on just_audio when the runner refuses it', () async {
    _runner((call) async => call.method == 'play' ? throw PlatformException(code: 'play_failed', details: -50) : null);
    final backup = _Backup();
    final folder = Directory.systemTemp.createTempSync('neopbx-backed-tones');
    addTearDown(() => folder.existsSync() ? folder.deleteSync(recursive: true) : null);
    final tones = DesktopTonePlayer(
      BackedSoundPlayer(primary: ChannelSoundPlayer(_channel, false), backup: backup),
      folder: () async => folder,
      ringDevice: () => 'BlackHole2ch_UID',
    );
    await tones.playTestTone();
    expect(backup.plays.single.path, endsWith('test_tone.wav'));
    expect(backup.plays.single.loop, isFalse);
    await tones.stopTestTone();
    expect(backup.stops, 1);
  });

  test('on macOS the sound player is the backed one', () async {
    debugDefaultTargetPlatformOverride = TargetPlatform.macOS;
    addTearDown(() => debugDefaultTargetPlatformOverride = null);
    final container = ProviderContainer();
    addTearDown(container.dispose);
    expect(container.read(soundPlayerProvider), isA<BackedSoundPlayer>());
  });

  test('Windows keeps its quiet runner player', () async {
    debugDefaultTargetPlatformOverride = TargetPlatform.windows;
    addTearDown(() => debugDefaultTargetPlatformOverride = null);
    final container = ProviderContainer();
    addTearDown(container.dispose);
    final player = container.read(soundPlayerProvider);
    expect(player, isA<ChannelSoundPlayer>());
    expect((player! as ChannelSoundPlayer).quietWithoutRunner, isTrue);
  });
}
