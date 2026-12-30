import 'dart:io';

import 'package:call_engine/call_engine.dart';
import 'package:call_engine/flutter_webrtc.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:flutter_webrtc/flutter_webrtc.dart' as rtc;
import 'package:integration_test/integration_test.dart';

final _w = Stopwatch()..start();
// ignore: avoid_print
void say(String s) => print('LAB ${_w.elapsedMilliseconds} $s');
Future<void> wait(int ms) => Future<void>.delayed(Duration(milliseconds: ms));
Future<({String? microphone, String? speaker})> defaults() async {
  final ids = await const MethodChannel('org.neopbx.app/desktop_sound').invokeMapMethod<String, String?>('defaults');
  return (microphone: ids?['microphone'], speaker: ids?['speaker']);
}

void main() {
  IntegrationTestWidgetsFlutterBinding.ensureInitialized();
  testWidgets('devices', (tester) async {
    await tester.runAsync(() async {
      say('system defaults ${await defaults()}');
      final devices = CallDevices(FlutterWebRtcSystemDevices(defaults: defaults));
      final media = FlutterWebRtcMediaEngine(devices: devices);
      devices.changes.listen((_) async {
        final id = await devices.wantedMicrophone();
        final w = Stopwatch()..start();
        if (id != null) await devices.use(id);
        say('  wants $id, using it took ${w.elapsedMilliseconds}');
      });
      final l = await devices.list();
      say('${l.microphones} | ${l.speakers}');
      final a = await media.createPeerConnection(iceServers: const []);
      final b = await media.createPeerConnection(iceServers: const []);
      await a.addAudioTransceiver();
      final mic = await media.openMicrophone(
        const AudioCaptureConfig(echoCancellation: false, noiseSuppression: false, autoGainControl: false),
      );
      say('opened ${mic.deviceId}');
      await a.attachLocalTrack(mic);
      await b.setRemoteOffer(await a.createOffer());
      await a.setRemoteAnswer(await b.createAnswer());
      await b.setRemoteAudioEnabled(enabled: true);
      await wait(3000);
      Future<(double, double)> heard() async {
        var out = 0.0, got = 0.0;
        for (final s in await a.getStats()) {
          if (s.type == 'media-source') out = (s.values['totalSamplesDuration'] as num? ?? 0).toDouble();
        }
        for (final s in await b.getStats()) {
          if (s.type == 'inbound-rtp') got = (s.values['totalSamplesDuration'] as num? ?? 0).toDouble();
        }
        return (out, got);
      }

      Future<void> lost(String name, Future<void> Function() act, [int ms = 3000]) async {
        final w = Stopwatch()..start();
        final (m0, s0) = await heard();
        await act();
        await wait(ms);
        final t = w.elapsedMilliseconds;
        final (m1, s1) = await heard();
        say('LOST $name: microphone ${(t - (m1 - m0) * 1000).round()}, speaker ${(t - (s1 - s0) * 1000).round()} of $t ms, on ${mic.deviceId}');
      }

      await lost('nothing', () async {});
      for (var i = 0; i < 2; i++) {
        for (final m in [...l.microphones, null]) {
          await lost('to ${m?.name}', () async => devices.choose(microphone: m, speaker: null));
          await lost('nothing', () async {}, 1000);
        }
      }
      for (var i = 0; i < 2; i++) {
        for (final s in [...l.speakers, null]) {
          await lost('to speaker ${s?.name}', () async => devices.choose(microphone: null, speaker: s));
          await lost('nothing', () async {}, 1000);
        }
      }
      mic.enabled = false;
      await a.attachLocalTrack(mic);
      await lost('muted, to ${l.microphones.last.name}', () async => devices.choose(microphone: l.microphones.last, speaker: null));
      await lost('unmuted', () async => mic.enabled = true);
      await lost('nothing', () async {});
      if (Platform.isMacOS) {
        devices.choose(microphone: null, speaker: null);
        await wait(3000);
        for (final kind in ['input', 'output']) {
          await lost('the system default $kind 2ch', () => Process.run('SwitchAudioSource', ['-t', kind, '-s', 'BlackHole 2ch']));
          await lost('nothing', () async {}, 1000);
        }
      }
      if (Platform.isWindows) {
        for (final m in l.microphones) {
          devices.choose(microphone: m, speaker: null);
          await wait(1500);
          for (final s in await a.getStats()) {
            if (s.type == 'media-source') say('level on ${m.name}: ${s.values}');
          }
        }
        for (final d in await rtc.navigator.mediaDevices.enumerateDevices()) {
          say('${d.kind} ${d.label}');
        }
      }
      await a.close();
      await b.close();
      await mic.dispose();
      say('END');
    });
  }, timeout: const Timeout(Duration(minutes: 8)));
}
