// End-to-end calling test of the desktop app (Linux in CI) against a real
// NeoPBX server, Asterisk 24 and the phone farm, with PulseAudio's virtual
// microphone and speaker (tool/ci_desktop_calling.sh).
//
// Verifies:
//   - Sign-in with the system's own stores: the install key in the secret
//     service (Linux) or the system key store (Windows, macOS), the session
//     in the secret store; the install is a desktop calling device
//   - SIP registration of that device
//   - Outgoing call to farm phone B (201): ring-back heard while it rings,
//     then two-way audio checked by
//     frequency, hold (music on hold to B, silence here) and resume, DTMF
//     from the in-call keypad, hang up
//   - Incoming call from phone B: rings in the app, answered, two-way audio,
//     hang up
//   - 112 goes to the phone system, journalled as an emergency call (#1098),
//     and out over the emergency route's line to the carrier simulator's
//     emergency sink with the device's caller ID (#1177)
import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:call_engine/call_engine.dart' as ce;
import 'package:dbus/dbus.dart';
import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:integration_test/integration_test.dart';
import 'package:neopbx/app/app.dart';
import 'package:neopbx/app/providers.dart';
import 'package:neopbx/core/api/generated/neopbx_api.g.dart' as api;
import 'package:neopbx/core/storage/stores.dart';
import 'package:neopbx/features/calls/call_providers.dart';
import 'package:neopbx/features/calls/call_screens.dart';
import 'package:neopbx/features/calls/call_sheets.dart';
import 'package:neopbx/features/calls/call_state.dart';
import 'package:neopbx/features/desktop/call_notifications.dart';
import 'package:neopbx/features/desktop/desktop_providers.dart';
import 'package:neopbx/features/desktop/strip/strip_state.dart';

const _serverUrl = String.fromEnvironment('NEOPBX_TEST_URL');
const _password = String.fromEnvironment('NEOPBX_TEST_PASSWORD');
const _controlUrl = String.fromEnvironment('NEOPBX_CONTROL_URL');

class _ControlApi {
  _ControlApi(this._base);

  final Uri _base;
  final HttpClient _http = HttpClient();

  Future<Map<String, Object?>> post(String path, [Map<String, Object?> body = const <String, Object?>{}]) async {
    final req = await _http.postUrl(_base.resolve(path));
    req.headers.contentType = ContentType.json;
    req.write(jsonEncode(body));
    final resp = await req.close();
    final raw = await utf8.decodeStream(resp);
    if (resp.statusCode < 200 || resp.statusCode >= 300) {
      throw StateError('Control API POST $path failed (${resp.statusCode}): $raw');
    }
    if (raw.trim().isEmpty) return const <String, Object?>{};
    return (jsonDecode(raw) as Map<String, Object?>?) ?? const <String, Object?>{};
  }

  Future<Map<String, Object?>> get(String path) async {
    final req = await _http.getUrl(_base.resolve(path));
    final resp = await req.close();
    final raw = await utf8.decodeStream(resp);
    if (resp.statusCode != 200) throw StateError('Control API GET $path failed (${resp.statusCode}): $raw');
    return jsonDecode(raw) as Map<String, Object?>;
  }

  /// What the carrier simulator's emergency sink saw of the call to
  /// [number], or null when the harness runs without the simulator.
  Future<Map<String, Object?>?> carrierEmergency(String number) async {
    final req = await _http.postUrl(_base.resolve('/step/carrier-emergency'));
    req.headers.contentType = ContentType.json;
    req.write(jsonEncode({'number': number}));
    final resp = await req.close();
    final raw = await utf8.decodeStream(resp);
    if (resp.statusCode == HttpStatus.notFound) return null;
    if (resp.statusCode < 200 || resp.statusCode >= 300) {
      throw StateError('Control API carrier-emergency failed (${resp.statusCode}): $raw');
    }
    return jsonDecode(raw) as Map<String, Object?>;
  }

  void close() => _http.close(force: true);
}

void main() {
  IntegrationTestWidgetsFlutterBinding.ensureInitialized();

  Future<void> waitForFinder(
    WidgetTester tester,
    Finder finder, {
    Duration timeout = const Duration(seconds: 30),
  }) async {
    final end = DateTime.now().add(timeout);
    while (finder.evaluate().isEmpty) {
      if (DateTime.now().isAfter(end)) fail('Timed out after ${timeout.inSeconds}s waiting for $finder');
      await tester.pump(const Duration(milliseconds: 200));
    }
  }

  Future<void> waitUntil(
    WidgetTester tester,
    bool Function() predicate, {
    required String label,
    Duration timeout = const Duration(seconds: 30),
  }) async {
    final end = DateTime.now().add(timeout);
    while (!predicate()) {
      if (DateTime.now().isAfter(end)) fail('Timed out after ${timeout.inSeconds}s waiting for $label');
      await tester.pump(const Duration(milliseconds: 200));
    }
  }

  Future<T> pumpWhileWaiting<T>(WidgetTester tester, Future<T> future) async {
    var done = false;
    unawaited(future.whenComplete(() => done = true));
    while (!done) {
      await tester.pump(const Duration(milliseconds: 100));
    }
    return future;
  }

  testWidgets('desktop: sign in, outgoing and incoming calls with two-way audio, hold, DTMF and hang-up', (
    tester,
  ) async {
    expect(_serverUrl, isNotEmpty, reason: 'NEOPBX_TEST_URL is required');
    expect(_password, isNotEmpty, reason: 'NEOPBX_TEST_PASSWORD is required');
    expect(_controlUrl, isNotEmpty, reason: 'NEOPBX_CONTROL_URL is required');
    expect(
      defaultTargetPlatform,
      anyOf(TargetPlatform.linux, TargetPlatform.windows, TargetPlatform.macOS),
      reason: 'this test is for the desktop app',
    );

    final control = _ControlApi(Uri.parse(_controlUrl));
    addTearDown(control.close);
    Future<void> shot(String name) async {
      await tester.pump(const Duration(milliseconds: 300));
      await control.post('/step/desktop-shot', <String, Object?>{'name': name});
    }

    // Whether the app counts as in front; step 8c puts it in the background.
    var inFront = true;

    // The system's stores, and the install key the platform gives: nothing
    // faked.
    await tester.pumpWidget(
      ProviderScope(
        retry: (_, _) => null,
        overrides: [
          secretStoreProvider.overrideWithValue(platformSecretStore()),
          preferencesProvider.overrideWithValue(PlatformPreferencesStore()),
          appInFrontProvider.overrideWithValue(() => inFront),
        ],
        child: const NeoPbxApp(),
      ),
    );
    await tester.pump(const Duration(milliseconds: 500));

    // 1. Sign in as e2e_owner (extension 200).
    await waitForFinder(tester, find.byKey(const ValueKey('address')));
    await shot('desktop-sign-in');
    await tester.enterText(find.byKey(const ValueKey('address')), _serverUrl);
    await tester.pump(const Duration(milliseconds: 200));
    await tester.tap(find.text('Continue'));

    await waitForFinder(tester, find.byKey(const ValueKey('password')));
    await tester.enterText(find.byKey(const ValueKey('username')), 'e2e_owner');
    await tester.enterText(find.byKey(const ValueKey('password')), _password);
    await tester.pump(const Duration(milliseconds: 200));
    await tester.tap(find.text('Sign in'));

    await waitForFinder(tester, find.text('Skip'));
    await skipFirstRun(tester);
    await waitForFinder(tester, find.byKey(const ValueKey('strip')));

    // 2. The desktop calling device registers.
    final container = ProviderScope.containerOf(tester.element(find.byKey(const ValueKey('strip'))));
    // What main() starts beside the app: the call notifications.
    startDesktopIntegration(container);
    final callService = container.read(mobileCallServiceProvider);
    final systemId = container.read(activeSystemProvider)!.id;
    await waitUntil(
      tester,
      () =>
          callService.registrationStateOf(systemId) == ce.RegistrationState.registered &&
          (callService.deviceIdOf(systemId)?.isNotEmpty ?? false),
      label: 'SIP registration',
      timeout: const Duration(seconds: 35),
    );
    final deviceId = callService.deviceIdOf(systemId)!;
    final conn = await container.read(activeConnectionProvider.future);
    final own = await conn!.api.listMyDevices();
    final device = own.items.where((d) => d.id == deviceId).firstOrNull;
    expect(device, isNotNull);
    // The server keeps a desktop install's calling device as it keeps a
    // browser's (calling.Client.DeviceKind); what marks it is the client.
    expect(device!.clientKind, 'desktop');
    await control.post('/verify/registered', <String, Object?>{'device_id': deviceId});
    await shot('desktop-dial');

    // 3. Outgoing call to phone B (201), the keyboard way: Call opens the
    // column with its field, type the number, Enter.
    Future<void> typeAndCall(String number) async {
      await tester.tap(find.byKey(const ValueKey('strip-call')));
      await waitForFinder(tester, find.byKey(const ValueKey('strip-field')));
      await tester.enterText(find.byKey(const ValueKey('strip-field')), number);
      await tester.pump(const Duration(milliseconds: 300));
      await tester.testTextInput.receiveAction(TextInputAction.go);
    }

    // Phone B rings first: the harness hears the app's ring-back (425 Hz) at
    // the speaker before it answers.
    final answered = control.post('/step/ring-answer-b');
    await typeAndCall('201');
    await pumpWhileWaiting(tester, answered);
    await waitUntil(tester, () => callService.current?.phase == CallPhase.active, label: 'outgoing call active');
    await waitForFinder(tester, find.byType(ActiveCallScreen));

    // 4. Two-way audio by frequency through PulseAudio's virtual devices.
    await pumpWhileWaiting(tester, control.post('/step/verify-two-way'));
    await shot('desktop-call');

    // 4b. Another microphone and speaker from the list, at once and with no
    // hold; the microphone goes and comes back. The second pair stands on the
    // first one's sound, so the harness hears both ways on either.
    if (Platform.isLinux) {
      Future<String> pactl(List<String> args) async {
        final r = await Process.run('pactl', args);
        if (r.exitCode != 0) fail('pactl $args: ${r.stderr}');
        return '${r.stdout}'.trim();
      }

      Future<String> secondMic() => pactl([
        'load-module',
        'module-remap-source',
        'master=mic_sink.monitor',
        'source_name=second_mic',
        'source_properties=device.description=SecondMic',
      ]);
      // The names of the devices this app's sound is on
      Future<bool> onDevice(String list, String of, String name) async {
        final devices = {
          for (final l in const LineSplitter().convert(await pactl(['list', 'short', list])))
            l.split('\t').first: l.split('\t')[1],
        };
        return const LineSplitter()
            .convert(await pactl(['list', 'short', of]))
            .any((l) => devices[l.split('\t')[1]] == name);
      }

      Future<void> until(String what, Future<bool> Function() there) async {
        for (var i = 0; !await there(); i++) {
          if (i > 100) fail('$what never came');
          await tester.pump(const Duration(milliseconds: 100));
        }
      }

      var microphone = await secondMic();
      await pactl([
        'load-module',
        'module-null-sink',
        'sink_name=spk_two',
        'sink_properties=device.description=SecondSpeaker',
      ]);
      await pactl(['load-module', 'module-loopback', 'source=spk_two.monitor', 'sink=spk_sink', 'latency_msec=50']);
      final list = find.byType(CallDevicesSheet);
      await tester.tap(find.bySemanticsLabel('Audio'));
      await waitForFinder(tester, find.descendant(of: list, matching: find.text('SecondMic')));
      await tester.tap(find.descendant(of: list, matching: find.text('SecondMic')));
      await tester.tap(find.descendant(of: list, matching: find.text('SecondSpeaker')));
      await until('the second microphone', () => onDevice('sources', 'source-outputs', 'second_mic'));
      await until('the second speaker', () => onDevice('sinks', 'sink-inputs', 'spk_two'));
      await pumpWhileWaiting(tester, control.post('/step/verify-two-way'));
      await pactl(['unload-module', microphone]);
      await waitForFinder(tester, find.textContaining('SecondMic is gone'));
      expect(callService.current?.phase, CallPhase.active);
      await pumpWhileWaiting(tester, control.post('/step/verify-two-way'));
      microphone = await secondMic();
      await until('the second microphone again', () => onDevice('sources', 'source-outputs', 'second_mic'));
      await pumpWhileWaiting(tester, control.post('/step/verify-two-way'));
      final systems = find.descendant(of: list, matching: find.text('The system\'s default'));
      await tester.tap(systems.first);
      await tester.tap(systems.last);
      await until('the default microphone', () => onDevice('sources', 'source-outputs', 'virt_mic'));
      await tester.sendKeyEvent(LogicalKeyboardKey.escape);
      await tester.pump(const Duration(milliseconds: 300));
      expect(list, findsNothing);
      await pactl(['unload-module', microphone]);
    }

    // 5. Hold and resume.
    await tester.tap(find.text('Hold'));
    await waitUntil(tester, () => callService.current?.phase == CallPhase.held, label: 'call held');
    await pumpWhileWaiting(tester, control.post('/step/verify-held'));
    await tester.tap(find.text('Resume'));
    await waitUntil(tester, () => callService.current?.phase == CallPhase.active, label: 'call resumed');
    await pumpWhileWaiting(tester, control.post('/step/verify-two-way'));

    // 6. DTMF 159# from the in-call keypad.
    await tester.tap(find.text('Keypad'));
    await waitForFinder(tester, find.byType(KeypadSheet));
    await tester.pump(const Duration(milliseconds: 400));
    final dtmf = control.post('/step/verify-dtmf', const <String, Object?>{'keys': '159#'});
    final sheet = find.byType(KeypadSheet);
    for (final label in const ['1', '5', '9', 'Hash']) {
      await tester.tap(find.descendant(of: sheet, matching: find.bySemanticsLabel(label)));
      await tester.pump(const Duration(milliseconds: 250));
    }
    await pumpWhileWaiting(tester, dtmf);
    await tester.tap(find.descendant(of: sheet, matching: find.text('Done')));
    await tester.pump(const Duration(milliseconds: 300));

    // 6b. A key pressed while muted arrives too, and before the microphone is on again (#3298).
    await tester.tap(find.bySemanticsLabel('Mute'));
    await waitUntil(tester, () => callService.current?.muted ?? false, label: 'muted');
    // The last sound is out
    await tester.pump(const Duration(seconds: 1));
    await tester.tap(find.text('Keypad'));
    await waitForFinder(tester, find.byType(KeypadSheet));
    await tester.pump(const Duration(milliseconds: 400));
    await tester.tap(find.descendant(of: find.byType(KeypadSheet), matching: find.bySemanticsLabel('7')));
    await pumpWhileWaiting(
      tester,
      control.post('/step/verify-dtmf', const <String, Object?>{'keys': '159#7', 'muted': true}),
    );
    await tester.tap(find.descendant(of: find.byType(KeypadSheet), matching: find.text('Done')));
    await tester.pump(const Duration(milliseconds: 300));
    await tester.tap(find.bySemanticsLabel('Mute'));
    await waitUntil(tester, () => !(callService.current?.muted ?? true), label: 'unmuted');
    await pumpWhileWaiting(tester, control.post('/step/verify-two-way'));

    // 7. Hang up.
    // Muted: the next call starts that way (#3291)
    await tester.tap(find.bySemanticsLabel('Mute'));
    await waitUntil(tester, () => callService.current?.muted ?? false, label: 'muted before the hang-up');
    await tester.tap(find.text('Hang up'));
    await waitUntil(tester, () => callService.current == null, label: 'outgoing call ended');
    await pumpWhileWaiting(tester, control.post('/step/verify-b-ended'));
    await waitForFinder(tester, find.byKey(const ValueKey('strip-call')), timeout: const Duration(seconds: 10));

    // 8. Incoming call from phone B: answer, two-way audio, hang up.
    await control.post('/step/call-from-b', const <String, Object?>{'target': '200'});
    await waitUntil(tester, () => callService.current?.phase == CallPhase.incoming, label: 'incoming call ringing');
    await waitForFinder(tester, find.byType(IncomingCallScreen));
    await shot('desktop-incoming');
    await tester.tap(find.text('Answer'));
    await waitUntil(tester, () => callService.current?.phase == CallPhase.active, label: 'incoming call answered');
    await pumpWhileWaiting(tester, control.post('/step/wait-b-answered'));
    // It started muted: the microphone opens now, and the other side hears it
    expect(callService.current?.muted, isTrue);
    await waitForFinder(tester, find.byType(ActiveCallScreen));
    await tester.tap(find.bySemanticsLabel('Mute'));
    await waitUntil(tester, () => !(callService.current?.muted ?? true), label: 'incoming call unmuted');
    await pumpWhileWaiting(tester, control.post('/step/verify-two-way'));
    await tester.tap(find.text('Hang up'));
    await waitUntil(tester, () => callService.current == null, label: 'incoming call ended');
    await pumpWhileWaiting(tester, control.post('/step/verify-b-ended'));

    // 8c. Not in front: the call rings in the system's notification with
    // Answer and Decline, over the session bus as a desktop's notification
    // service gets it (the runner has none, so the test is the service), and
    // Answer there answers the call.
    final bus = DBusClient.session();
    final notifications = _Notifications();
    await pumpWhileWaiting(tester, bus.requestName('org.freedesktop.Notifications'));
    await pumpWhileWaiting(tester, bus.registerObject(notifications));
    inFront = false;
    await control.post('/step/call-from-b', const <String, Object?>{'target': '200'});
    await waitUntil(tester, () => callService.current?.phase == CallPhase.incoming, label: 'ringing in the background');
    await waitUntil(tester, () => notifications.posted.isNotEmpty, label: 'the call notification is posted');
    final posted = notifications.posted.single;
    expect(posted.actions, ['answer', 'Answer', 'decline', 'Decline']);
    expect(posted.urgency, 2, reason: 'critical: it stays until the call is answered or ends');
    debugPrint('desktop calling: notification "${posted.title}" with ${posted.actions}');
    // The app learns the notification's id from the service's answer; nobody
    // clicks before that.
    await pumpWhileWaiting(tester, Future<void>.delayed(const Duration(milliseconds: 500)));
    await pumpWhileWaiting(
      tester,
      notifications.emitSignal('org.freedesktop.Notifications', 'ActionInvoked', [
        DBusUint32(posted.id),
        const DBusString('answer'),
      ]),
    );
    await waitUntil(
      tester,
      () => callService.current?.phase == CallPhase.active,
      label: 'answered from the notification',
    );
    await pumpWhileWaiting(tester, control.post('/step/wait-b-answered'));
    await waitUntil(tester, () => notifications.closed.contains(posted.id), label: 'the notification is closed');
    callService.hangUp();
    await waitUntil(tester, () => callService.current == null, label: 'notification call ended');
    await pumpWhileWaiting(tester, control.post('/step/verify-b-ended'));
    inFront = true;
    await pumpWhileWaiting(tester, bus.close());

    // 8d. In the tray: a ringing call brings up the small incoming-call window (#1483), 360 by 104, over
    // other programs; Answer in it answers, and the app is back with the call. A hidden window draws no
    // frames, so everything from the hiding on waits in real time (runAsync), never on pump: a pump waits
    // for a frame that something else brings, minutes later, with the window (#3214).
    final window = container.read(desktopWindowProvider);
    inFront = false;
    var frame = '';
    final watched = <String>[];
    void note(String what) {
      if (watched.isEmpty || !watched.last.endsWith(what)) {
        watched.add('${DateTime.now().toIso8601String().substring(11, 23)} $what');
      }
    }

    await tester.runAsync(() async {
      await window.hide();
      await control.post('/step/call-from-b', const <String, Object?>{'target': '200'});
      final end = DateTime.now().add(const Duration(seconds: 30));
      while (DateTime.now().isBefore(end)) {
        frame = '${(await Process.run('xwininfo', ['-name', 'NeoPBX'])).stdout}';
        note(
          'call ${callService.current?.phase.name}, call window ${container.read(stripProvider).popup}, '
          'window shown ${await window.visible()}',
        );
        if (container.read(stripProvider).popup && frame.contains('Width: 360') && frame.contains('Height: 104')) {
          return;
        }
        await Future<void>.delayed(const Duration(milliseconds: 200));
      }
    });
    expect(
      container.read(stripProvider).popup,
      isTrue,
      reason: 'no incoming-call window for the call in the tray:\n${watched.join('\n')}\n$frame',
    );
    expect(frame, allOf(contains('Width: 360'), contains('Height: 104')), reason: frame);
    await waitForFinder(tester, find.text('Answer'));
    await shot('desktop-call-window');
    await tester.tap(find.text('Answer'));
    await waitUntil(tester, () => callService.current?.phase == CallPhase.active, label: 'answered in the call window');
    await pumpWhileWaiting(tester, control.post('/step/wait-b-answered'));
    await waitUntil(tester, () => !container.read(stripProvider).popup, label: 'the call window gave way');
    expect(await pumpWhileWaiting(tester, window.visible()), isTrue, reason: 'the app is back with the call');
    expect(container.read(stripProvider).section, StripSection.call);
    callService.hangUp();
    await waitUntil(tester, () => callService.current == null, label: 'call window call ended');
    await pumpWhileWaiting(tester, control.post('/step/verify-b-ended'));
    inFront = true;

    // 8e runs nightly and in runs started by hand: ci.yml sets the restart
    // command there only
    final restartable = (await control.get('/step/restart-server'))['available'] == true;
    if (!restartable) {
      debugPrint('desktop calling: 8e skipped, the server restart cases run nightly');
    } else {
      // 8e. The server restarts as an update does it (#2311). The SIP keeper
      // holds Asterisk's side of the app's connection, so a call goes on with
      // its audio and the phone shows as ready all along; a call that rings
      // through the restart is answered after it, and one placed the moment the
      // server is back rings. While the server is down, Asterisk's failsafe
      // refuses calls between devices: nothing can ring then.
      await waitForFinder(tester, find.byKey(const ValueKey('strip-call')), timeout: const Duration(seconds: 10));
      final notReady = <ce.RegistrationState>{};
      Future<void> watchFor(Duration time) async {
        final end = DateTime.now().add(time);
        while (DateTime.now().isBefore(end)) {
          final state = callService.registrationStateOf(systemId);
          if (state != ce.RegistrationState.registered) notReady.add(state ?? ce.RegistrationState.off);
          await tester.pump(const Duration(milliseconds: 100));
        }
      }

      Future<void> restart({String? callFromBWhenBack, int? asteriskLate, bool checkedWhileDown = false}) async {
        final restarted = control.post('/step/restart-server', <String, Object?>{
          'down_seconds': checkedWhileDown ? 5 : (asteriskLate == null ? 2 : 3),
          'check_app_while_down': ?(checkedWhileDown ? deviceId : null),
          'call_from_b_when_back': ?callFromBWhenBack,
          'pause_asterisk_seconds': ?asteriskLate,
        });
        var done = false;
        unawaited(restarted.whenComplete(() => done = true));
        while (!done) {
          final state = callService.registrationStateOf(systemId);
          if (state != ce.RegistrationState.registered) notReady.add(state ?? ce.RegistrationState.off);
          await tester.pump(const Duration(milliseconds: 100));
        }
        final answer = await restarted;
        debugPrint('desktop calling: server restart $answer');
        final held = answer['keeper_held']! as int;
        if (held >= 0) expect(held, greaterThanOrEqualTo(1), reason: 'the SIP keeper held the app\'s connection');
      }

      // A call in progress
      final answeredAcross = control.post('/step/ring-answer-b');
      await typeAndCall('201');
      await pumpWhileWaiting(tester, answeredAcross);
      await waitUntil(tester, () => callService.current?.phase == CallPhase.active, label: 'call before the restart');
      await pumpWhileWaiting(tester, control.post('/step/verify-two-way'));
      await restart();
      await watchFor(const Duration(seconds: 5));
      expect(notReady, isEmpty, reason: 'the phone showed as not ready during the restart');
      expect(callService.current?.phase, CallPhase.active, reason: 'the call ended with the restart');
      await pumpWhileWaiting(tester, control.post('/step/verify-two-way'));
      await shot('desktop-call-after-restart');
      // The hang-up goes through the new server to the same Asterisk connection
      await tester.tap(find.text('Hang up'));
      await waitUntil(tester, () => callService.current == null, label: 'call after the restart ended');
      await pumpWhileWaiting(tester, control.post('/step/verify-b-ended'));

      // A call that rings through the restart
      await control.post('/step/call-from-b', const <String, Object?>{'target': '200'});
      await waitUntil(
        tester,
        () => callService.current?.phase == CallPhase.incoming,
        label: 'ringing before the restart',
      );
      await restart();
      await watchFor(const Duration(seconds: 2));
      expect(callService.current?.phase, CallPhase.incoming, reason: 'the ringing call ended with the restart');
      await tester.tap(find.text('Answer'));
      await waitUntil(
        tester,
        () => callService.current?.phase == CallPhase.active,
        label: 'answered after the restart',
      );
      await pumpWhileWaiting(tester, control.post('/step/wait-b-answered'));
      await pumpWhileWaiting(tester, control.post('/step/verify-two-way'));
      await tester.tap(find.text('Hang up'));
      await waitUntil(tester, () => callService.current == null, label: 'ringing-through call ended');
      await pumpWhileWaiting(tester, control.post('/step/verify-b-ended'));

      // A call the moment the server is back, before the app's socket is,
      // after Asterisk's check of the app, once a minute, fell into the time
      // the server was down and Asterisk calls the app unreachable (#3247)
      await restart(callFromBWhenBack: '200', checkedWhileDown: true);
      await waitUntil(
        tester,
        () => callService.current?.phase == CallPhase.incoming,
        label: 'ringing right after the restart',
      );
      await tester.tap(find.text('Answer'));
      await waitUntil(tester, () => callService.current?.phase == CallPhase.active, label: 'answered right after');
      await pumpWhileWaiting(tester, control.post('/step/wait-b-answered'));
      await pumpWhileWaiting(tester, control.post('/step/verify-two-way'));
      await tester.tap(find.text('Hang up'));
      await waitUntil(tester, () => callService.current == null, label: 'call right after the restart ended');
      await pumpWhileWaiting(tester, control.post('/step/verify-b-ended'));
      expect(notReady, isEmpty, reason: 'the phone showed as not ready during a restart');

      // A call that is up while Asterisk answers the new socket's REGISTER
      // late (#2311 review B3): the socket with the call's dialog on it is
      // never given up, and the call goes on
      int stalls() => callService.diagnostics.lines.where((l) => l.contains('step=registerStalled')).length;
      final stalledBefore = stalls();
      final answeredLate = control.post('/step/ring-answer-b');
      await typeAndCall('201');
      await pumpWhileWaiting(tester, answeredLate);
      await waitUntil(
        tester,
        () => callService.current?.phase == CallPhase.active,
        label: 'call before a late Asterisk',
      );
      await restart(asteriskLate: 16);
      // The server answers about 9 s in (its start waits for Asterisk), Asterisk
      // the new socket's REGISTER only at 16 s: past the 6 s rule
      await watchFor(const Duration(seconds: 20));
      expect(stalls(), stalledBefore, reason: 'the socket with the call on it was given up');
      expect(callService.current?.phase, CallPhase.active, reason: 'the call ended while Asterisk answered late');
      await waitUntil(
        tester,
        () => callService.registrationStateOf(systemId) == ce.RegistrationState.registered,
        label: 'registered once Asterisk answers',
      );
      await pumpWhileWaiting(tester, control.post('/step/verify-two-way'));
      await tester.tap(find.text('Hang up'));
      await waitUntil(tester, () => callService.current == null, label: 'late-Asterisk call ended');
      await pumpWhileWaiting(tester, control.post('/step/verify-b-ended'));
      expect(notReady, isEmpty, reason: 'the phone showed as not ready with a call up');

      // A hang-up while the server is down ends the call here at once, and
      // its BYE goes out on the new socket: B is hung up within seconds of
      // the socket being back, not by Asterisk's 45 s media timeout, and the
      // app says nothing about it (#2324)
      int steps(String step) => callService.diagnostics.lines.where((l) => l.contains('step=$step')).length;
      final notices = <CallNoticeKind>[];
      final noticeSub = callService.notices.listen((n) => notices.add(n.kind));
      addTearDown(noticeSub.cancel);
      Future<Future<Map<String, Object?>>> restartWhenDown() async {
        final restartsBefore = steps('serverRestart');
        final opensBefore = steps('socketOpen');
        final restarting = control.post('/step/restart-server', const <String, Object?>{'down_seconds': 3});
        await waitUntil(tester, () => steps('serverRestart') > restartsBefore, label: 'the server stopping');
        expect(steps('socketOpen'), opensBefore, reason: 'the socket was back before the tap');
        return restarting;
      }

      Future<void> hangUpNow(String label) async {
        await tester.tap(find.text('Hang up'));
        await waitUntil(tester, () => callService.current == null, label: label, timeout: const Duration(seconds: 2));
      }

      final answeredBeforeDown = control.post('/step/ring-answer-b');
      await typeAndCall('201');
      await pumpWhileWaiting(tester, answeredBeforeDown);
      await waitUntil(
        tester,
        () => callService.current?.phase == CallPhase.active,
        label: 'call before the server stops',
      );
      var restarting = await restartWhenDown();
      await hangUpNow('hung up while the server is down');
      debugPrint('desktop calling: server restart ${await pumpWhileWaiting(tester, restarting)}');
      var back = DateTime.now();
      await pumpWhileWaiting(tester, control.post('/step/verify-b-ended'));
      expect(
        DateTime.now().difference(back),
        lessThan(const Duration(seconds: 8)),
        reason: 'B was not hung up by the BYE',
      );
      expect(notices, isNot(contains(CallNoticeKind.hangupNotSent)));

      // A call that rings there through the restart: B answers after it and
      // they talk (#2324 review 96 B3)
      final ringingThere = control.post('/step/ring-b');
      await typeAndCall('201');
      await pumpWhileWaiting(tester, ringingThere);
      expect(callService.current?.phase, CallPhase.outgoing);
      await restart();
      expect(callService.current?.phase, CallPhase.outgoing, reason: 'the restart ended the ringing call');
      await pumpWhileWaiting(tester, control.post('/step/answer-ringing-b'));
      await waitUntil(
        tester,
        () => callService.current?.phase == CallPhase.active,
        label: 'answered there after the restart',
      );
      await pumpWhileWaiting(tester, control.post('/step/verify-two-way'));
      await hangUpNow('call answered after the restart ended');
      await pumpWhileWaiting(tester, control.post('/step/verify-b-ended'));

      // The same call cancelled while the server is down: B stops ringing
      // within seconds of A's socket being back, not at a timeout
      final ringingAgain = control.post('/step/ring-b');
      await typeAndCall('201');
      await pumpWhileWaiting(tester, ringingAgain);
      restarting = await restartWhenDown();
      await hangUpNow('cancelled while the server is down');
      debugPrint('desktop calling: server restart ${await pumpWhileWaiting(tester, restarting)}');
      back = DateTime.now();
      debugPrint(
        'desktop calling: B stopped ringing ${await pumpWhileWaiting(tester, control.post('/step/verify-b-stopped-ringing'))}',
      );
      expect(
        DateTime.now().difference(back),
        lessThan(const Duration(seconds: 8)),
        reason: 'B rang on until a timeout',
      );

      // Without a call the stalled socket is given up after 6 s and the next
      // one registers once Asterisk answers; the keeper kept the device's
      // connection, so a call rings as before
      await restart(asteriskLate: 16);
      await waitUntil(
        tester,
        () => stalls() > stalledBefore,
        label: 'the stalled socket given up',
        timeout: const Duration(seconds: 30),
      );
      await waitUntil(
        tester,
        () => callService.registrationStateOf(systemId) == ce.RegistrationState.registered,
        label: 'registered after the stall',
        timeout: const Duration(seconds: 40),
      );
      // The app shows as registered through the whole restart; B calls once
      // Asterisk itself has the device online again, or Asterisk, just back
      // from its pause, answers B with 503
      await pumpWhileWaiting(tester, control.post('/verify/registered', <String, Object?>{'device_id': deviceId}));
      await control.post('/step/call-from-b', const <String, Object?>{'target': '200'});
      await waitUntil(tester, () => callService.current?.phase == CallPhase.incoming, label: 'ringing after the stall');
      await tester.tap(find.text('Answer'));
      await waitUntil(tester, () => callService.current?.phase == CallPhase.active, label: 'answered after the stall');
      await pumpWhileWaiting(tester, control.post('/step/wait-b-answered'));
      await pumpWhileWaiting(tester, control.post('/step/verify-two-way'));
      await tester.tap(find.text('Hang up'));
      await waitUntil(tester, () => callService.current == null, label: 'call after the stall ended');
      await pumpWhileWaiting(tester, control.post('/step/verify-b-ended'));

      // 8f. An update (#2319): a newer SIP keeper starts beside the old one,
      // the old one drains, and the server restarts. The app's call stays on
      // the old keeper; once the call is over, the server moves the idle app
      // to the newer keeper. The app takes the move's close (4013) as a lost
      // connection and comes back; a call from B half a second after the
      // close waits in the phone system until the app registered there, and
      // rings here. The old keeper ends once the app's parked connection on
      // it ran out, and a call after that rings too: the new contact
      // replaced the old one and did not go with the old connection.
      if ((await control.get('/step/update-server'))['available'] == true) {
        final answeredThrough = control.post('/step/ring-answer-b');
        await typeAndCall('201');
        await pumpWhileWaiting(tester, answeredThrough);
        await waitUntil(tester, () => callService.current?.phase == CallPhase.active, label: 'call before the update');
        debugPrint('desktop calling: update ${await pumpWhileWaiting(tester, control.post('/step/update-server'))}');
        // On this stack the server moves nothing for 20 s after its start
        // (NEOPBX_TEST_KEEPER_MOVE_CALM, an hour on a real server), then
        // looks every 10 s
        await watchFor(const Duration(seconds: 40));
        expect(callService.current?.phase, CallPhase.active, reason: 'the update ended the call');
        expect(notReady, isEmpty, reason: 'the phone showed as not ready with a call up during the update');
        await pumpWhileWaiting(tester, control.post('/step/verify-not-moved'));
        await pumpWhileWaiting(tester, control.post('/step/verify-two-way'));
        await tester.tap(find.text('Hang up'));
        await waitUntil(tester, () => callService.current == null, label: 'call through the update ended');
        await pumpWhileWaiting(tester, control.post('/step/verify-b-ended'));
        final opensBefore = steps('socketOpen');
        final moved = control.post('/step/call-b-after-move', const <String, Object?>{
          'target': '200',
          'after_ms': 500,
        });
        debugPrint('desktop calling: moved ${await pumpWhileWaiting(tester, moved)}');
        final movedAt = DateTime.now();
        await waitUntil(
          tester,
          () => callService.current?.phase == CallPhase.incoming,
          label: 'ringing right after the move',
          timeout: const Duration(seconds: 20),
        );
        expect(steps('socketOpen'), greaterThan(opensBefore), reason: 'the app rang on its old socket');
        await tester.tap(find.text('Answer'));
        await waitUntil(tester, () => callService.current?.phase == CallPhase.active, label: 'answered after the move');
        await pumpWhileWaiting(tester, control.post('/step/wait-b-answered'));
        await pumpWhileWaiting(tester, control.post('/step/verify-two-way'));
        await tester.tap(find.text('Hang up'));
        await waitUntil(tester, () => callService.current == null, label: 'call after the move ended');
        await pumpWhileWaiting(tester, control.post('/step/verify-b-ended'));
        final ended = control.post('/step/verify-old-keeper-ended');
        debugPrint('desktop calling: old keeper ${await pumpWhileWaiting(tester, ended)}');
        final left = movedAt.add(const Duration(seconds: 35)).difference(DateTime.now());
        if (left > Duration.zero) await watchFor(left);
        await control.post('/step/call-from-b', const <String, Object?>{'target': '200'});
        await waitUntil(
          tester,
          () => callService.current?.phase == CallPhase.incoming,
          label: 'ringing after the old keeper ended',
        );
        await tester.tap(find.text('Answer'));
        await waitUntil(
          tester,
          () => callService.current?.phase == CallPhase.active,
          label: 'answered after the old keeper ended',
        );
        await pumpWhileWaiting(tester, control.post('/step/wait-b-answered'));
        await pumpWhileWaiting(tester, control.post('/step/verify-two-way'));
        await tester.tap(find.text('Hang up'));
        await waitUntil(tester, () => callService.current == null, label: 'call after the old keeper ended');
        await pumpWhileWaiting(tester, control.post('/step/verify-b-ended'));
      }
    }

    // 9. On a computer an emergency number goes through the phone system, as
    // in the web caller (#1098), and no phone dialer is offered. The
    // emergency route's line goes to the carrier simulator on an internal
    // network (#1177), whose emergency sink answers; nothing leaves the
    // runner. Without the simulator (a run outside CI) the stack's lines are
    // off and the call ends at the phone system.
    await waitForFinder(tester, find.byKey(const ValueKey('strip-call')), timeout: const Duration(seconds: 10));
    final before = DateTime.now().toUtc();
    await typeAndCall('112');
    await tester.pump(const Duration(seconds: 1));
    expect(find.text('Open phone dialer'), findsNothing);
    final sink = await pumpWhileWaiting(tester, control.carrierEmergency('112'));
    if (sink == null) {
      debugPrint('desktop_calling_test: no carrier simulator, the emergency sink is not checked');
    } else {
      callService.hangUp();
    }
    await waitUntil(
      tester,
      () => callService.current == null,
      label: 'the emergency call ended',
      timeout: const Duration(seconds: 60),
    );
    // The phone system writes the journal when the call has ended.
    Iterable<api.Call> emergency = const [];
    var seen = '';
    for (var i = 0; i < 20 && emergency.isEmpty; i++) {
      final journal = await pumpWhileWaiting(tester, conn.api.listCalls(number: '112', limit: 10));
      seen = journal.items.map((c) => '${c.direction} ${c.toNumber} ${c.emergency} ${c.outcome}').join('; ');
      emergency = journal.items.where(
        (c) => c.emergency && DateTime.parse(c.startedAt).isAfter(before.subtract(const Duration(minutes: 1))),
      );
      if (emergency.isEmpty) await tester.pump(const Duration(seconds: 1));
    }
    expect(
      emergency,
      isNotEmpty,
      reason: 'the phone system journals the desktop app\'s 112 as an emergency call; seen: $seen',
    );
    expect(emergency.first.fromDeviceId, deviceId);
    if (sink != null) {
      // The sink took 112 from the emergency route's line, with the caller
      // ID the phone system presented for this device, in P-Asserted-Identity
      final presented = emergency.first.callerIdPresented;
      expect(sink['sink'], isTrue, reason: 'the carrier simulator\'s emergency sink took the call: $sink');
      expect(sink['trunk'], 'address', reason: 'the call came over the line to the simulator: $sink');
      expect(presented, isNotEmpty, reason: 'the journal names the caller ID the emergency call presented');
      expect(sink['caller_number'], presented, reason: 'the sink saw the device\'s emergency caller ID: $sink');
      expect(sink['pai'].toString(), contains(presented));
    }
  });
}

/// Taps Skip on the first run until it has gone: a tap while the page still
/// slides in does not reach the button (a macOS run timed out on that).
Future<void> skipFirstRun(WidgetTester tester) async {
  for (var i = 0; i < 20 && find.text('Skip').evaluate().isNotEmpty; i++) {
    await tester.tap(find.text('Skip'), warnIfMissed: false);
    for (var j = 0; j < 5; j++) {
      await tester.pump(const Duration(milliseconds: 100));
    }
  }
  expect(find.text('Skip'), findsNothing, reason: 'the first run did not take the tap on Skip');
}

/// A desktop's notification service (org.freedesktop.Notifications), as
/// much of it as the app uses: Notify and CloseNotification.
class _Notifications extends DBusObject {
  _Notifications() : super(DBusObjectPath('/org/freedesktop/Notifications'));

  final posted = <({int id, String title, List<String> actions, int urgency})>[];
  final closed = <int>[];

  @override
  Future<DBusMethodResponse> handleMethodCall(DBusMethodCall call) async {
    if (call.interface != 'org.freedesktop.Notifications') return DBusMethodErrorResponse.unknownInterface();
    switch (call.name) {
      case 'Notify':
        final hints = call.values[6].asStringVariantDict();
        final id = 41 + posted.length;
        posted.add((
          id: id,
          title: call.values[3].asString(),
          actions: call.values[5].asStringArray().toList(),
          urgency: hints['urgency']?.asByte() ?? 1,
        ));
        return DBusMethodSuccessResponse([DBusUint32(id)]);
      case 'CloseNotification':
        closed.add(call.values[0].asUint32());
        return DBusMethodSuccessResponse();
      case 'GetCapabilities':
        return DBusMethodSuccessResponse([
          DBusArray.string(['actions', 'body']),
        ]);
      default:
        return DBusMethodErrorResponse.unknownMethod();
    }
  }
}
