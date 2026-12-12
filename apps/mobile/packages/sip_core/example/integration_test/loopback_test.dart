// The engine in a Flutter app on each system (Android, iOS, macOS, Windows,
// Linux): the build hook built and bundled it, and two accounts of one engine
// call each other over the loopback with the audio checked by frequency both
// ways, SRTP, hold and keys (native/src/testaudio.c is the audio).
import 'dart:convert';
import 'dart:math';

import 'package:flutter_test/flutter_test.dart';
import 'package:integration_test/integration_test.dart';
import 'package:sip_core/sip_core.dart';

const toneA = 1700;
const toneB = 1900;

void main() {
  IntegrationTestWidgetsFlutterBinding.ensureInitialized();

  testWidgets('two accounts of the engine call each other', (tester) async {
    final core = SipCore.instance;
    final seen = <SipEvent>[];
    final sub = core.events.listen((e) {
      seen.add(e);
      // ignore: avoid_print
      print('event: $e');
    });
    final port = 20000 + Random().nextInt(20000);
    await core.start(SipEngineConfig(listen: '127.0.0.1:$port', loopback: true, verifyServer: false));
    await core.audioProcessing(echoCancel: false, noiseSuppress: false);
    // ignore: avoid_print
    print(
      'engine: ${core.version}; inputs: ${await core.audioDevices(SipAudioRole.input)}; '
      'outputs: ${await core.audioDevices(SipAudioRole.output)}',
    );

    Future<SipEvent> waitFor(int from, bool Function(SipEvent) match, String what) async {
      for (var i = 0; i < 200; i++) {
        for (var k = from; k < seen.length; k++) {
          if (match(seen[k])) return seen[k];
        }
        await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 50)));
      }
      fail('no $what; events: $seen');
    }

    bool hearsOnly(Map<String, Object?> report, String device, int hz) {
      for (final p in (report['players'] as List).cast<Map<String, Object?>>()) {
        if (p['device'] != device) continue;
        if ((p['blocks'] as num) < 8 || (p['age_ms'] as num) > 100) return false;
        final tones = (p['tones'] as Map).cast<String, num>();
        final max = (p['max'] as Map).cast<String, num>();
        if (tones['$hz']! < 0.8) return false;
        return max.entries.every((t) => t.key == '$hz' || t.value <= 0.05);
      }
      return false;
    }

    Future<void> bothHear() async {
      var last = '';
      for (var i = 0; i < 100; i++) {
        last = await core.testHears();
        final r = jsonDecode(last) as Map<String, Object?>;
        if (hearsOnly(r, 'a', toneB) && hearsOnly(r, 'b', toneA)) return;
        await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 100)));
      }
      fail('a and b do not hear each other: $last');
    }

    for (final (id, hz) in [('a', toneA), ('b', toneB)]) {
      await core.addAccount(
        id,
        SipAccountConfig(
          aor: 'sip:$id@127.0.0.1',
          registerSeconds: 0,
          codecs: 'opus',
          mediaEncryption: SipMediaEncryption.sdes,
          audioSource: 'sctest,$hz',
          audioPlayer: 'sctest,$id',
        ),
      );
    }

    var m = seen.length;
    final call = await core.dial('a', 'sip:b@127.0.0.1:$port');
    final incoming = await waitFor(m, (e) => e.type == SipEventType.callIncoming && e.account == 'b', 'incoming');
    await core.answer(incoming.call);
    await waitFor(m, (e) => e.type == SipEventType.callEstablished && e.account == 'a', 'a talks');
    await bothHear();
    final info = await core.callInfo(call);
    expect(info.codec, 'opus');
    expect(info.secure, isTrue);

    m = seen.length;
    await core.hold(call);
    await waitFor(m, (e) => e.type == SipEventType.callHeldRemote && e.account == 'b', 'held');
    await waitFor(
      m,
      (e) => e.type == SipEventType.callMediaUpdated && e.account == 'a' && e.text == 'answer',
      'answer',
    );
    m = seen.length;
    await core.hold(call, on: false);
    await waitFor(m, (e) => e.type == SipEventType.callResumedRemote && e.account == 'b', 'resumed');
    await bothHear();

    m = seen.length;
    await core.dtmf(call, '7');
    await waitFor(m, (e) => e.type == SipEventType.callDtmf && e.key == '7', 'key 7');

    m = seen.length;
    await core.hangup(call);
    await waitFor(m, (e) => e.type == SipEventType.callClosed && e.account == 'b', 'closed');
    await core.stop();
    await sub.cancel();
  }, timeout: const Timeout(Duration(minutes: 3)));
}
