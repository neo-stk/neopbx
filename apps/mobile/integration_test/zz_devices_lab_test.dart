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
      var i = 0;
      Future<void> speaker() async {
        devices.choose(microphone: null, speaker: (i++).isEven ? other : null);
        await devices.followSpeaker();
      }

      Future<void> agree(SdpDirection d) async {
        await b.setRemoteOffer(await a.createReInviteOffer(direction: d));
        await a.setRemoteAnswer(await b.createAnswer());
      }

      Future<void> several(String what, int times) async {
        for (var n = 0; n < times; n++) {
          await lost('$what, speaker $n', speaker, 1500);
          await lost('  after', () async {}, 1000);
        }
      }

      if (only == 0) {
        await several('talking', 3);
        mic.enabled = false;
        await several('muted', 3);
        mic.enabled = true;
      } else if (only == 1) {
        await a.attachLocalTrack(null);
        await several('no microphone', 4);
        await a.attachLocalTrack(mic);
      } else if (only == 2) {
        for (final d in [SdpDirection.sendonly, SdpDirection.inactive]) {
          await a.attachLocalTrack(null);
          await agree(d);
          await several('held $d', 3);
          await agree(SdpDirection.sendrecv);
          await a.attachLocalTrack(mic);
          await wait(2500);
          await lost('resumed from $d', () async {}, 2000);
        }
      } else {
        final c = await media.createPeerConnection(iceServers: const []);
        final d = await media.createPeerConnection(iceServers: const []);
        await c.addAudioTransceiver();
        await c.attachLocalTrack(mic);
        await d.setRemoteOffer(await c.createOffer());
        await c.setRemoteAnswer(await d.createAnswer());
        await c.attachLocalTrack(null);
        await wait(1500);
        await several('another call on hold', 4);
        for (final m in [l.microphones.first, null, l.microphones.first, null]) {
          await lost('another call on hold, microphone', () async {
            devices.choose(microphone: m, speaker: null);
          }, 4500);
        }
      }
      await wait(2500);
      await lost('at the end', () async {}, 2000);
      await a.close();
      await b.close();
      await mic.dispose();
      say('END');
    });
  }, timeout: const Timeout(Duration(minutes: 8)));
}
