// Drives the native engine from Dart, as the apps will: the build hook
// builds and bundles it, and two accounts of one engine call each other over
// the loopback, each playing its own tone and measuring what it hears
// (native/src/testaudio.c). The engine is started by an isolate that ends
// right after, as in a hot restart, and taken over by this one.
@TestOn('vm')
library;

import 'dart:async';
import 'dart:convert';
import 'dart:isolate';
import 'dart:math';

import 'package:sip_core/sip_core.dart';
import 'package:test/test.dart';

const toneA = 1700;
const toneB = 1900;

void main() {
  final core = SipCore.instance;
  final seen = <SipEvent>[];
  final changed = StreamController<void>.broadcast();
  late int port;

  late bool takenOver;
  late SipEngineConfig config;

  setUpAll(() async {
    core.events.listen((e) {
      seen.add(e);
      changed.add(null);
    });
    port = 20000 + Random().nextInt(20000);
    config = SipEngineConfig(listen: '127.0.0.1:$port', loopback: true, verifyServer: false);
    // Started by an isolate that is gone when Isolate.run returns: its
    // events port with it.
    await Isolate.run(_startIn(config));
    takenOver = !core.running;
    // Events while no isolate listens: the engine posts them to the ended
    // isolate's port, which drops them (a callback of that isolate would
    // abort the process here), and keeps them for the next one.
    await core.addAccount('gone', SipAccountConfig(aor: 'sip:gone@127.0.0.1:$port', registerSeconds: 60));
    await Future<void>.delayed(const Duration(milliseconds: 300));
    await core.start(config);
    await core.removeAccount('gone');
    // Steady test tones are not speech.
    await core.audioProcessing(echoCancel: false, noiseSuppress: false);
  });

  tearDownAll(() async {
    await core.stop();
    await changed.close();
  });

  Future<SipEvent> waitFor(int from, bool Function(SipEvent) match, String what) async {
    final deadline = DateTime.now().add(const Duration(seconds: 10));
    var i = from;
    for (;;) {
      for (; i < seen.length; i++) {
        if (match(seen[i])) return seen[i];
      }
      final left = deadline.difference(DateTime.now());
      if (left.isNegative) fail('no $what; events: $seen');
      await changed.stream.first.timeout(left, onTimeout: () {});
    }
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
    final deadline = DateTime.now().add(const Duration(seconds: 10));
    var last = '';
    while (DateTime.now().isBefore(deadline)) {
      last = await core.testHears();
      final r = jsonDecode(last) as Map<String, Object?>;
      if (hearsOnly(r, 'a', toneB) && hearsOnly(r, 'b', toneA)) return;
      await Future<void>.delayed(const Duration(milliseconds: 100));
    }
    fail('a and b do not hear each other: $last');
  }

  test('an engine started by an isolate that ended is taken over', () {
    expect(takenOver, isTrue);
    expect(core.running, isTrue);
    // What happened before the take-over came after it.
    expect(seen.where((e) => e.account == 'gone' && e.type == SipEventType.registering), isNotEmpty);
  });

  test('a call into a stuck engine leaves this isolate running', () async {
    var ticks = 0;
    final timer = Timer.periodic(const Duration(milliseconds: 10), (_) => ticks++);
    await core.testStall(600);
    timer.cancel();
    // About 60 ticks; none when the call blocks this isolate.
    expect(ticks, greaterThan(20));
  });

  test('calls keep their order', () async {
    final done = <int>[];
    await Future.wait([for (var i = 0; i < 8; i++) core.testStall(i.isEven ? 40 : 1).then((_) => done.add(i))]);
    expect(done, [for (var i = 0; i < 8; i++) i]);
  });

  test('the engine lists its audio drivers', () async {
    final inputs = await core.audioDevices(SipAudioRole.input);
    final outputs = await core.audioDevices(SipAudioRole.output);
    // The test driver is left out; a build has its system's drivers.
    expect(inputs.where((d) => d.driver == 'sctest'), isEmpty);
    expect(outputs.where((d) => d.driver == 'sctest'), isEmpty);
    await expectLater(core.selectAudio(SipAudioRole.input, 'no-such-driver'), throwsA(isA<SipCoreException>()));
  });

  test('two accounts call each other with audio both ways, SRTP, hold and keys', () async {
    expect(core.version, startsWith('sipcore '));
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
    await expectLater(
      core.addAccount('a', const SipAccountConfig(aor: 'sip:a@127.0.0.1')),
      throwsA(isA<SipCoreException>()),
    );

    var m = seen.length;
    final call = await core.dial('a', 'sip:b@127.0.0.1:$port');
    expect(call, startsWith('a:'));
    final incoming = await waitFor(m, (e) => e.type == SipEventType.callIncoming && e.account == 'b', 'incoming call');
    await core.answer(incoming.call);
    await waitFor(m, (e) => e.type == SipEventType.callEstablished && e.account == 'a', 'a talks');
    await waitFor(m, (e) => e.type == SipEventType.callEstablished && e.account == 'b', 'b talks');
    await bothHear();

    final info = await core.callInfo(call);
    expect(info.codec, 'opus');
    expect(info.secure, isTrue);
    expect(info.outgoing, isTrue);
    expect((await core.calls()).map((c) => c.account).toSet(), {'a', 'b'});

    m = seen.length;
    await core.hold(call);
    await waitFor(m, (e) => e.type == SipEventType.callHeldRemote && e.account == 'b', 'b sees the hold');
    await waitFor(
      m,
      (e) => e.type == SipEventType.callMediaUpdated && e.account == 'a' && e.text == 'answer',
      'the hold answered',
    );
    expect((await core.callInfo(call)).onHold, isTrue);
    m = seen.length;
    await core.hold(call, on: false);
    await waitFor(m, (e) => e.type == SipEventType.callResumedRemote && e.account == 'b', 'b sees the resume');
    await bothHear();

    m = seen.length;
    await core.dtmf(call, '42');
    await waitFor(m, (e) => e.type == SipEventType.callDtmf && e.key == '4', 'key 4');
    await waitFor(m, (e) => e.type == SipEventType.callDtmf && e.key == '2', 'key 2');

    m = seen.length;
    await core.hangup(call);
    await waitFor(m, (e) => e.type == SipEventType.callClosed && e.account == 'b', 'b hung up');
    await expectLater(core.answer(call), throwsA(isA<SipCoreException>()));
    await core.removeAccount('a');
    await core.removeAccount('b');
    expect(await core.calls(), isEmpty);
  }, timeout: const Timeout(Duration(seconds: 60)));

  test('starts made at once start the engine once', () async {
    await core.stop();
    expect(core.running, isFalse);
    await Future.wait([core.start(config), core.start(config), core.start(config)]);
    expect(core.running, isTrue);
  });
}

/// Made here, not in a test's closure, so that it carries only [config] to
/// the other isolate.
Future<void> Function() _startIn(SipEngineConfig config) =>
    () => SipCore.instance.start(config);
