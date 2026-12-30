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
        say(
          'LOST $name: microphone ${(t - (m1 - m0) * 1000).round()}, speaker ${(t - (s1 - s0) * 1000).round()} of $t ms, on ${mic.deviceId}',
        );
      }

      await lost('nothing', () async {});
      final other = l.speakers.first;
      const only = int.fromEnvironment('WAY');
      // 0 while talking, 1 muted for long, 2 muted a moment before, 3 microphone and speaker at once
      Future<void> speaker(int i) async {
        devices.choose(microphone: null, speaker: i.isEven ? other : null);
        await devices.followSpeaker();
      }

      if (only == 1) {
        mic.enabled = false;
        await wait(4000);
      }
      for (var i = 0; i < 20; i++) {
        say('change $i');
        if (only == 2) mic.enabled = false;
        await lost('way $only change $i', () async {
          if (only == 3) {
            final m = i.isEven ? l.microphones.first : null;
            devices.choose(microphone: m, speaker: i.isEven ? other : null);
          } else {
            await speaker(i);
          }
        }, only == 3 ? 5000 : 2000);
        if (only == 2) {
          mic.enabled = true;
          await wait(500);
        }
      }
      mic.enabled = true;
      await wait(3000);
      await lost('at the end', () async {}, 2000);
      await a.close();
      await b.close();
      await mic.dispose();
      say('END');
    });
  }, timeout: const Timeout(Duration(minutes: 8)));
}
