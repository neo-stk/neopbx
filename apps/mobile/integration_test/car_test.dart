// End-to-end test of the car on an Android emulator against a real NeoPBX
// server, Asterisk 24 and the phone farm (tool/ci_android_car.sh).
//
// The car is the app's Android Auto side: the model the car package holds in
// native code and the action ids its rows send, driven through the debug-only
// test host (packages/car, CarTestHost.kt). The Desktop Head Unit cannot run
// in CI because it needs the Android Auto app from Google Play signed in to a
// Google account (docs/mobile-car.md); the Car App Library templates that draw
// the same model are tested with the library's own test host.
//
// Verifies, each from the car's screen:
//   - a colleague (farm phone B, 201) is called and audio flows both ways
//   - the call is controlled and hung up from the car
//   - an incoming call from phone B shows who calls and is answered from the
//     car, with audio both ways
//   - a conference room is joined (the server lists the phone in it)
//   - a voicemail is played from the car and heard on the emulator's speaker
import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:math' as math;

import 'package:audio_session/audio_session.dart';
import 'package:call_engine/call_engine.dart' as ce;
import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:integration_test/integration_test.dart';
import 'package:just_audio/just_audio.dart' as ja;
import 'package:neopbx/app/app.dart';
import 'package:neopbx/app/providers.dart';
import 'package:neopbx/core/platform/install_key.dart';
import 'package:neopbx/core/storage/stores.dart';
import 'package:neopbx/features/calls/call_providers.dart';
import 'package:neopbx/features/calls/call_state.dart';
import 'package:neopbx/features/car/car_wiring.dart';
import 'package:neopbx/features/dialpad/dial_screen.dart';
import 'package:neopbx/features/voicemail/voicemail_player.dart';
import 'package:neopbx/features/voicemail/voicemail_providers.dart';
import 'package:neopbx/features/voicemail/wav_encoder.dart';

const _serverUrl = String.fromEnvironment('NEOPBX_TEST_URL');
const _password = String.fromEnvironment('NEOPBX_TEST_PASSWORD');
const _controlUrl = String.fromEnvironment('NEOPBX_CONTROL_URL');

class _Control {
  _Control(this._base);

  final Uri _base;
  final HttpClient _http = HttpClient();

  Future<void> post(String path, [Map<String, Object?> body = const {}]) async {
    final req = await _http.postUrl(_base.resolve(path));
    req.headers.contentType = ContentType.json;
    req.write(jsonEncode(body));
    final resp = await req.close();
    final raw = await utf8.decodeStream(resp);
    if (resp.statusCode < 200 || resp.statusCode >= 300) {
      throw StateError('Control API POST $path failed (${resp.statusCode}): $raw');
    }
  }

  void close() => _http.close(force: true);
}

/// The car: the model native code holds and taps on it.
class _Car {
  static const _channel = MethodChannel('org.neopbx.car/test_host');

  Future<void> connect() => _channel.invokeMethod<void>('connect', {'maxListItems': 12});

  Future<Map<String, Object?>> model() async =>
      jsonDecode((await _channel.invokeMethod<String>('model'))!) as Map<String, Object?>;

  Future<Map<String, Object?>?> screen(String id) async {
    final screens = ((await model())['screens'] as List).cast<Map<String, Object?>>();
    return screens.where((s) => s['id'] == id).firstOrNull;
  }

  Future<String> tap(String screenId, String itemId) async =>
      (await _channel.invokeMethod<String>('tap', {'screenId': screenId, 'itemId': itemId}))!;
}

List<Map<String, Object?>> _items(Map<String, Object?>? screen) =>
    ((screen?['items'] as List?) ?? const []).cast<Map<String, Object?>>();

void main() {
  final binding = IntegrationTestWidgetsFlutterBinding.ensureInitialized();

  var converted = false;
  Future<void> shot(WidgetTester tester, String name) async {
    if (defaultTargetPlatform == TargetPlatform.android && !converted) {
      await binding.convertFlutterSurfaceToImage();
      converted = true;
    }
    await tester.pump(const Duration(milliseconds: 300));
    await binding.takeScreenshot(name);
  }

  Future<void> waitFor(WidgetTester tester, Future<bool> Function() check, String label, {int seconds = 30}) async {
    final end = DateTime.now().add(Duration(seconds: seconds));
    while (!await check()) {
      if (DateTime.now().isAfter(end)) fail('Timed out after ${seconds}s waiting for $label');
      await tester.pump(const Duration(milliseconds: 250));
    }
  }

  // Taps a row or button once the car shows it, as a driver does.
  Future<String> tapShown(WidgetTester tester, _Car car, String screen, String item) async {
    await waitFor(tester, () async {
      final s = await car.screen(screen);
      return _items(s).any((i) => i['id'] == item) ||
          ((s?['buttons'] as List?) ?? const []).any((b) => (b as Map)['action'] == item);
    }, '$item on the car screen $screen');
    return car.tap(screen, item);
  }

  Future<T> pumping<T>(WidgetTester tester, Future<T> future) async {
    var done = false;
    unawaited(future.whenComplete(() => done = true));
    while (!done) {
      await tester.pump(const Duration(milliseconds: 100));
    }
    return future;
  }

  testWidgets('the car calls, answers, joins a conference room and plays a voicemail', (tester) async {
    expect(_serverUrl, isNotEmpty, reason: 'NEOPBX_TEST_URL is required');
    final control = _Control(Uri.parse(_controlUrl));
    addTearDown(control.close);
    final car = _Car();

    final container = ProviderContainer(
      retry: (_, _) => null,
      overrides: [
        secretStoreProvider.overrideWithValue(PlatformSecretStore()),
        preferencesProvider.overrideWithValue(PlatformPreferencesStore()),
        installKeyStoreProvider.overrideWithValue(const PlatformInstallKeyStore()),
      ],
    );
    addTearDown(container.dispose);
    // As main.dart does: the car follows the app from the start.
    container.listen(carServiceProvider, (_, _) {});
    await tester.pumpWidget(UncontrolledProviderScope(container: container, child: const NeoPbxApp()));
    await tester.pump(const Duration(milliseconds: 500));

    // 1. Signed out, the car says what to do when parked.
    await car.connect();
    await waitFor(tester, () async => (await car.model())['root'] == 'notice', 'the signed-out sentence');
    expect((await car.screen('notice'))!['message'], 'Sign in to NeoPBX when you are parked.');

    // 2. Sign in as e2e_owner (extension 200) on the phone.
    await waitForFinder(tester, find.byKey(const ValueKey('address')));
    await tester.enterText(find.byKey(const ValueKey('address')), _serverUrl);
    await tester.tap(find.text('Continue'));
    await waitForFinder(tester, find.byKey(const ValueKey('password')));
    await tester.enterText(find.byKey(const ValueKey('username')), 'e2e_owner');
    await tester.enterText(find.byKey(const ValueKey('password')), _password);
    await tester.tap(find.text('Sign in'));
    await waitForFinder(tester, find.text('Skip'));
    await tester.tap(find.text('Skip'));
    await waitForFinder(tester, find.byType(DialScreen));

    final calls = container.read(mobileCallServiceProvider);
    final systemId = container.read(activeSystemProvider)!.id;
    await waitFor(
      tester,
      () async => calls.registrationStateOf(systemId) == ce.RegistrationState.registered,
      'SIP registration',
      seconds: 35,
    );

    // 3. The car has its tabs and the team.
    await waitFor(tester, () async => ((await car.model())['tabs'] as List).length == 4, 'the car tabs');
    await waitFor(
      tester,
      () async => _items(await car.screen('team')).any((i) => i['title'] == 'Jonas Weber'),
      'Jonas Weber in the car team list',
    );

    // 4. Call Jonas Weber (farm phone B) from the car: ring-back, two-way audio.
    final jonas = _items(await car.screen('team')).firstWhere((i) => i['title'] == 'Jonas Weber');
    final answered = control.post('/step/ring-answer-b');
    expect(await car.tap('team', jonas['id']! as String), 'action');
    await pumping(tester, answered);
    await waitFor(tester, () async => calls.current?.phase == CallPhase.active, 'the call from the car is active');
    await pumping(tester, control.post('/step/verify-two-way'));
    await shot(tester, 'car-call-active-android');

    // 5. The car shows the call and controls it: mute and unmute, hang up.
    await waitFor(tester, () async => (await car.screen('call')) != null, 'the call screen on the car');
    expect(await tapShown(tester, car, 'call', 'mute'), 'action');
    await waitFor(tester, () async => calls.current?.muted ?? false, 'muted from the car');
    // The car's screen follows: the row now says Unmute and does that.
    await waitFor(
      tester,
      () async => _items(await car.screen('call')).any((i) => i['id'] == 'mute' && i['title'] == 'Unmute'),
      'Unmute on the car',
    );
    expect(await tapShown(tester, car, 'call', 'mute'), 'action');
    await waitFor(tester, () async => !(calls.current?.muted ?? true), 'unmuted from the car');
    expect(await tapShown(tester, car, 'call', 'hangup'), 'action');
    await waitFor(tester, () async => calls.current == null, 'hung up from the car');
    await pumping(tester, control.post('/step/verify-b-ended'));

    // 6. Phone B calls: the car shows who calls and answers.
    await control.post('/step/call-from-b', const {'target': '200'});
    await waitFor(tester, () async => (await car.screen('incoming')) != null, 'the incoming call on the car');
    final incoming = (await car.screen('incoming'))!;
    expect(incoming['message'] as String, contains('Jonas Weber'));
    expect(await tapShown(tester, car, 'incoming', 'call.answer'), 'action');
    await waitFor(tester, () async => calls.current?.phase == CallPhase.active, 'answered from the car');
    await pumping(tester, control.post('/step/wait-b-answered'));
    await pumping(tester, control.post('/step/verify-two-way'));
    expect(await tapShown(tester, car, 'call', 'hangup'), 'action');
    await waitFor(tester, () async => calls.current == null, 'the answered call ended');
    await pumping(tester, control.post('/step/verify-b-ended'));

    // 7. Join the conference room 851 from the car; the server lists the
    // phone in it. Room 850 asks for a PIN, which this account does not
    // need as its moderator.
    await waitFor(
      tester,
      () async =>
          _items(await car.screen('meetings')).any((i) => (i['texts'] as List).first.toString().startsWith('851')),
      'the conference rooms on the car',
    );
    final rooms = _items(await car.screen('meetings'));
    final weekly = rooms.firstWhere((i) => (i['texts'] as List).first.toString().startsWith('850'));
    expect(weekly['action'], isNotEmpty, reason: 'the moderator joins room 850 without a PIN');
    final standUp = rooms.firstWhere((i) => (i['texts'] as List).first.toString().startsWith('851'));
    expect(await car.tap('meetings', standUp['id']! as String), 'action');
    await waitFor(tester, () async => calls.current?.phase == CallPhase.active, 'in the conference room');
    final connection = await container.read(activeConnectionProvider.future);
    final roomId = (standUp['id']! as String).substring('room:'.length);
    await waitFor(
      tester,
      () async =>
          (await connection!.api.listConferenceParticipants(id: roomId)).participants.any((p) => p.extension == '200'),
      'the phone in room 851',
    );
    await shot(tester, 'car-conference-android');
    expect(await tapShown(tester, car, 'call', 'hangup'), 'action');
    await waitFor(tester, () async => calls.current == null, 'left the room');

    // A loud 1 kHz tone through the same media player, for the log only: it
    // tells the emulator's media output apart from the voicemail's playback.
    {
      final pcm = ByteData(8000 * 2 * 4);
      for (var i = 0; i < 8000 * 4; i++) {
        pcm.setInt16(i * 2, (16000 * math.sin(2 * math.pi * 1000 * i / 8000)).round(), Endian.little);
      }
      final toneFile = File('${Directory.systemTemp.path}/car-test-tone.wav')
        ..writeAsBytesSync(encodePcm16Wav(pcm.buffer.asUint8List(), sampleRate: 8000));
      final tone = ja.AudioPlayer();
      await tone.setFilePath(toneFile.path);
      String? toneHeard;
      var toneAsked = false;
      unawaited(
        control
            .post('/step/verify-speaker-audio')
            .then((_) => toneHeard = 'heard', onError: (Object e) => toneHeard = 'not heard: $e')
            .whenComplete(() => toneAsked = true),
      );
      unawaited(tone.play());
      while (!toneAsked) {
        await tester.pump(const Duration(milliseconds: 100));
      }
      await tone.dispose();
      toneFile.deleteSync();
      debugPrint('car voicemail: a 1 kHz tone through just_audio was $toneHeard');
    }

    // 8. Play the newest voicemail from the car: it is heard on the phone's
    // speaker, where media goes without a car (#967). The emulator starts
    // with media below full; a driver turns the car up.
    final audio = AndroidAudioManager();
    final maxMedia = await audio.getStreamMaxVolume(AndroidStreamType.music);
    await audio.setStreamVolume(AndroidStreamType.music, maxMedia, const AndroidAudioVolumeFlags(0));
    await waitFor(tester, () async => _items(await car.screen('voicemail')).isNotEmpty, 'voicemail on the car');
    final message = _items(await car.screen('voicemail')).first;
    final detail = message['screen']! as String;
    expect(await car.tap('voicemail', message['id']! as String), 'open:$detail');
    final heard = control.post('/step/verify-speaker-audio');
    expect(await tapShown(tester, car, detail, 'play'), 'action');
    await waitFor(
      tester,
      () async => container.read(voicemailPlayerProvider).current.status == VoicemailPlaybackStatus.playing,
      'the voicemail playing',
    );
    debugPrint(
      'car voicemail: mode ${switch (await audio.getMode()) {
        AndroidAudioHardwareMode.normal => 'normal',
        AndroidAudioHardwareMode.inCommunication => 'in communication',
        AndroidAudioHardwareMode.inCall => 'in call',
        _ => 'other',
      }}, media '
      '${await audio.getStreamVolume(AndroidStreamType.music)} of $maxMedia, call '
      '${await audio.getStreamVolume(AndroidStreamType.voiceCall)} of '
      '${await audio.getStreamMaxVolume(AndroidStreamType.voiceCall)}',
    );
    await pumping(tester, heard);
    await waitFor(tester, () async => _items(await car.screen(detail)).first['title'] == 'Stop', 'Stop on the car');
    expect(await tapShown(tester, car, detail, 'play'), 'action');
    await waitFor(
      tester,
      () async => container.read(voicemailPlayerProvider).current.status != VoicemailPlaybackStatus.playing,
      'the voicemail stopped from the car',
    );
  });
}

Future<void> waitForFinder(WidgetTester tester, Finder finder, {int seconds = 30}) async {
  final end = DateTime.now().add(Duration(seconds: seconds));
  while (finder.evaluate().isEmpty) {
    if (DateTime.now().isAfter(end)) fail('Timed out after ${seconds}s waiting for $finder');
    await tester.pump(const Duration(milliseconds: 200));
  }
}
