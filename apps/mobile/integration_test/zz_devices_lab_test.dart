import 'dart:async';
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
      final l = await devices.list();
      say('${l.microphones} | ${l.speakers}');
      const only = int.fromEnvironment('WAY');
      const rounds = int.fromEnvironment('ROUNDS', defaultValue: 20);
      if (only == 4) FlutterWebRtcPeerConnection.labOff = true;
      const capture = AudioCaptureConfig(echoCancellation: false, noiseSuppression: false, autoGainControl: false);

      late CallPeerConnection a;
      late CallPeerConnection b;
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

      /// How many ms until both directions run, or -1.
      Future<int> sound(Stopwatch since) async {
        var last = await heard();
        var good = 0;
        while (since.elapsedMilliseconds < 9000) {
          await wait(100);
          final now = await heard();
          good = now.$1 > last.$1 && now.$2 > last.$2 ? good + 1 : 0;
          last = now;
          if (good == 5) return since.elapsedMilliseconds - 500;
        }
        return -1;
      }

      Future<String> ring() async {
        a = await media.createPeerConnection(iceServers: const []);
        b = await media.createPeerConnection(iceServers: const []);
        await a.addAudioTransceiver();
        await b.setRemoteOffer(await a.createOffer());
        return b.createAnswer();
      }

      var n = 0;
      // Another speaker, and in every third round another microphone with it
      Future<void> change() async {
        final other = n.isEven;
        devices.choose(
          microphone: n % 3 == 2 ? l.microphones.first : null,
          speaker: other ? l.speakers.first : null,
        );
        final id = await devices.wantedMicrophone();
        await Future.wait([devices.followSpeaker(), if (id != null) devices.use(id)]);
      }

      var dead = 0;
      Future<void> round(String what, Future<void> Function() begin) async {
        final delay = (n * 137) % 2000;
        final w = Stopwatch()..start();
        var over = -1;
        final changing = change().then((_) => over = w.elapsedMilliseconds);
        await wait(delay);
        final since = Stopwatch()..start();
        await begin();
        final took = since.elapsedMilliseconds;
        final ms = await sound(since);
        await changing;
        // Still there after the change
        final (m0, s0) = await heard();
        await wait(1000);
        final (m1, s1) = await heard();
        final alive = m1 - m0 > 0.7 && s1 - s0 > 0.7;
        if (!alive) dead++;
        say('ROUND $what $n: begun at $delay, change over at $over, begin took $took, sound after $ms, ${alive ? 'alive' : 'DEAD'}');
        n++;
      }

      if (only == 2 || only == 3) {
        for (var i = 0; i < rounds; i++) {
          final answer = await ring();
          if (only == 2) {
            await round('answered', () async {
              await a.setRemoteAnswer(answer);
              await b.setRemoteAudioEnabled(enabled: true);
              await a.attachLocalTrack(await media.openMicrophone(capture));
            });
          } else {
            // Looked up while it rings, answered after
            devices.choose(microphone: null, speaker: i.isEven ? l.speakers.first : null);
            unawaited(devices.prepare());
            await wait((i * 211) % 1500);
            final w = Stopwatch()..start();
            await a.setRemoteAnswer(answer);
            await b.setRemoteAudioEnabled(enabled: true);
            await a.attachLocalTrack(await media.openMicrophone(capture));
            final ms = await sound(w);
            final (m0, s0) = await heard();
            await wait(1000);
            final (m1, s1) = await heard();
            final alive = m1 - m0 > 0.7 && s1 - s0 > 0.7;
            if (!alive) dead++;
            say('ROUND ringing $i: answered at ${(i * 211) % 1500}, sound after $ms, ${alive ? 'alive' : 'DEAD'}');
          }
          await a.close();
          await b.close();
        }
      } else {
        final answer = await ring();
        await a.setRemoteAnswer(answer);
        await b.setRemoteAudioEnabled(enabled: true);
        final mic = await media.openMicrophone(capture);
        await a.attachLocalTrack(mic);
        await wait(3000);
        for (var i = 0; i < rounds; i++) {
          if (only == 1) {
            mic.enabled = false;
            await wait(400);
            await round('unmuted', () async => mic.enabled = true);
          } else {
            await a.attachLocalTrack(null);
            await wait(400);
            await round('resumed', () => a.attachLocalTrack(mic));
          }
        }
        await a.close();
        await b.close();
      }
      say('END $dead dead of $rounds');
    });
  }, timeout: const Timeout(Duration(minutes: 8)));
}
