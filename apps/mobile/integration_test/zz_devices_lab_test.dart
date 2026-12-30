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
      final other = l.speakers.first.id;
      final micId = l.microphones.first.id;
      Future<void> quiet(Future<void> Function() f) => FlutterWebRtcPeerConnection.whileNoneSends(f);
      Future<void> revive() async {
        devices.choose(microphone: l.microphones.first, speaker: null);
        await wait(3000);
        devices.choose(microphone: null, speaker: null);
        await wait(3000);
        await lost('revived', () async {}, 1000);
      }

      final ways = <String, Future<void> Function(String id)>{
        'paused': (id) => quiet(() => rtc.Helper.selectAudioOutput(id)),
        'paused, then the microphone again': (id) => quiet(() async {
          await rtc.Helper.selectAudioOutput(id);
          await rtc.Helper.selectAudioInput('default');
        }),
        'plain, then the microphone paused': (id) async {
          await rtc.Helper.selectAudioOutput(id);
          await quiet(() => rtc.Helper.selectAudioInput('default'));
        },
        'paused and deaf': (id) => quiet(() async {
          await b.setRemoteAudioEnabled(enabled: false);
          await rtc.Helper.selectAudioOutput(id);
          await b.setRemoteAudioEnabled(enabled: true);
        }),
      };
      for (final w in ways.entries) {
        for (final id in [other, 'default', other, 'default']) {
          await lost('${w.key}: speaker $id', () => w.value(id));
          await lost('nothing', () async {}, 1000);
        }
        await revive();
      }
      // With the other microphone in use
      devices.choose(microphone: l.microphones.first, speaker: null);
      await wait(3000);
      for (final id in [other, 'default']) {
        await lost('paused, on $micId: speaker $id', () => quiet(() => rtc.Helper.selectAudioOutput(id)));
        await lost('nothing', () async {}, 1000);
      }
      await a.close();
      await b.close();
      await mic.dispose();
      say('END');
    });
  }, timeout: const Timeout(Duration(minutes: 8)));
}
