// End-to-end calling integration test on an Android emulator against a real
// NeoPBX server, Asterisk 24 and phonefarm.
//
// Verifies:
//   - Sign-in and SIP registration as a mobile app device (#666)
//   - Outgoing call to farm phone B (201): ring-back heard while B rings, then
//     two-way audio checked by frequency
//   - Each route Telecom offers, chosen in the app: the device Android routes
//     the call to (dumpsys audio) and the route the app shows agree
//   - Hold (music on hold to B, silence at app speaker) and resume
//   - In-call keypad DTMF tones (159#) received by phone B
//   - The call keeps two-way audio after the home button, with another app in
//     front, with the screen off, for a minute in the background and with the
//     app's activity destroyed, and holds a wake lock meanwhile
//   - Hang up
//   - Incoming call from farm phone B (201 -> 200), answer, two-way audio, hang up
//   - Incoming call while another app is in front: rings out loud, answered and
//     hung up from the notification
//   - Incoming call on a locked phone with the screen off: rings, turns the
//     screen on, answered over the lock screen
import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:call_engine/call_engine.dart' as ce;
import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:integration_test/integration_test.dart';
import 'package:neopbx/app/app.dart';
import 'package:neopbx/app/providers.dart';
import 'package:neopbx/core/platform/install_key.dart';
import 'package:neopbx/core/storage/stores.dart';
import 'package:neopbx/features/calls/call_providers.dart';
import 'package:neopbx/features/calls/call_screens.dart';
import 'package:neopbx/features/calls/call_sheets.dart';
import 'package:neopbx/features/calls/call_state.dart';
import 'package:neopbx/features/dialpad/dial_screen.dart';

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

  void close() => _http.close(force: true);
}

void main() {
  final binding = IntegrationTestWidgetsFlutterBinding.ensureInitialized();

  var surfaceConverted = false;
  Future<void> shot(WidgetTester tester, String name) async {
    if (defaultTargetPlatform == TargetPlatform.android && !surfaceConverted) {
      await binding.convertFlutterSurfaceToImage();
      surfaceConverted = true;
    }
    await tester.pump(const Duration(milliseconds: 300));
    await binding.takeScreenshot(name);
  }

  Future<void> waitForFinder(
    WidgetTester tester,
    Finder finder, {
    Duration timeout = const Duration(seconds: 30),
  }) async {
    final end = DateTime.now().add(timeout);
    while (finder.evaluate().isEmpty) {
      if (DateTime.now().isAfter(end)) {
        fail('Timed out after ${timeout.inSeconds}s waiting for $finder');
      }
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
      if (DateTime.now().isAfter(end)) {
        fail('Timed out after ${timeout.inSeconds}s waiting for $label');
      }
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

  // The route the app shows on the call screen's Audio sheet.
  CallAudioRouteKind? shownRoute(CallViewState? state) =>
      state?.audioRouteItems.where((r) => r.active).firstOrNull?.kind;

  testWidgets('outgoing and incoming calls with two-way audio, hold, resume, DTMF and hangup', (tester) async {
    expect(_serverUrl, isNotEmpty, reason: 'NEOPBX_TEST_URL is required');
    expect(_password, isNotEmpty, reason: 'NEOPBX_TEST_PASSWORD is required');
    expect(_controlUrl, isNotEmpty, reason: 'NEOPBX_CONTROL_URL is required');

    final control = _ControlApi(Uri.parse(_controlUrl));
    addTearDown(control.close);

    await tester.pumpWidget(
      ProviderScope(
        retry: (_, _) => null,
        overrides: [
          secretStoreProvider.overrideWithValue(PlatformSecretStore()),
          preferencesProvider.overrideWithValue(PlatformPreferencesStore()),
          installKeyStoreProvider.overrideWithValue(const PlatformInstallKeyStore()),
        ],
        child: const NeoPbxApp(),
      ),
    );
    await tester.pump(const Duration(milliseconds: 500));

    // 1. Sign in as e2e_owner (extension 200).
    await waitForFinder(tester, find.byKey(const ValueKey('address')));
    await tester.enterText(find.byKey(const ValueKey('address')), _serverUrl);
    await tester.pump(const Duration(milliseconds: 200));
    await tester.tap(find.text('Continue'));

    await waitForFinder(tester, find.byKey(const ValueKey('password')));
    await tester.enterText(find.byKey(const ValueKey('username')), 'e2e_owner');
    await tester.enterText(find.byKey(const ValueKey('password')), _password);
    await tester.pump(const Duration(milliseconds: 200));
    await tester.tap(find.text('Sign in'));

    await waitForFinder(tester, find.text('Skip'));
    await tester.tap(find.text('Skip'));
    await waitForFinder(tester, find.byType(DialScreen));
    await waitForFinder(tester, find.text('Extension 200'));

    // 2. Wait for mobile app device registration and verify online on Asterisk.
    final container = ProviderScope.containerOf(tester.element(find.byType(DialScreen)));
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
    final activeConn = await container.read(activeConnectionProvider.future);
    expect(activeConn, isNotNull);
    expect(activeConn!.appSessionId, isNotNull);
    expect(activeConn.appSessionId, isNotEmpty);
    final ownDevices = await activeConn.api.listMyDevices();
    final appDevice = ownDevices.items.where((d) => d.id == deviceId).firstOrNull;
    expect(appDevice, isNotNull);
    expect(appDevice!.kind, 'app');
    expect(appDevice.clientKind, 'mobile');
    await control.post('/verify/registered', <String, Object?>{'device_id': deviceId});

    // 3. Place outgoing call to farm phone B (201) via dial pad. Phone B rings
    // first: the app must play ring-back (425 Hz) until it answers.
    for (final d in const ['2', '0', '1']) {
      await tester.tap(find.bySemanticsLabel(d));
      await tester.pump(const Duration(milliseconds: 100));
    }
    final answerFuture = control.post('/step/ring-answer-b');
    await tester.tap(find.text('Call'));
    await pumpWhileWaiting(tester, answerFuture);

    await waitUntil(
      tester,
      () => callService.current?.phase == CallPhase.active,
      label: 'outgoing call active',
      timeout: const Duration(seconds: 30),
    );
    await waitForFinder(tester, find.byType(ActiveCallScreen));

    // 4. Real two-way audio by frequency (2200 Hz mic -> B, 1550 Hz B ->
    // speaker). The route the app shows is the device Android routes the call
    // to (dumpsys audio), at the start and after each switch from the app to a
    // route Telecom offers. The emulator offers only its speaker; a phone also
    // has the earpiece and headsets (docs/mobile.md, "Testing calls on a phone").
    await waitUntil(
      tester,
      () => shownRoute(callService.current) != null,
      label: 'the app shows a route',
      timeout: const Duration(seconds: 10),
    );
    final startRoute = shownRoute(callService.current)!;
    await pumpWhileWaiting(tester, control.post('/step/verify-route', <String, Object?>{'want': startRoute.name}));
    await pumpWhileWaiting(tester, control.post('/step/verify-two-way'));
    await shot(tester, 'calling-active-android');

    final offered = {
      for (final r in callService.current!.audioRouteItems)
        if (r.kind == CallAudioRouteKind.speaker ||
            r.kind == CallAudioRouteKind.earpiece ||
            r.kind == CallAudioRouteKind.wired)
          r.kind,
    };
    for (final want in [...offered, startRoute]) {
      callService.setAudioRoute(want.name);
      await pumpWhileWaiting(tester, control.post('/step/verify-route', <String, Object?>{'want': want.name}));
      await waitUntil(
        tester,
        () => shownRoute(callService.current) == want,
        label: 'the app shows ${want.name}',
        timeout: const Duration(seconds: 10),
      );
    }
    // A route Telecom does not offer: Android keeps the route and so does the app.
    if (!offered.contains(CallAudioRouteKind.earpiece)) {
      callService.setAudioRoute(CallAudioRouteKind.earpiece.name);
      await tester.pump(const Duration(seconds: 1));
      expect(shownRoute(callService.current), startRoute);
      await pumpWhileWaiting(tester, control.post('/step/verify-route', <String, Object?>{'want': startRoute.name}));
    }
    await pumpWhileWaiting(tester, control.post('/step/verify-two-way'));

    // 5. Hold (phone B hears MOH, app speaker hears silence) and resume.
    await tester.tap(find.text('Hold'));
    await waitUntil(
      tester,
      () => callService.current?.phase == CallPhase.held,
      label: 'call held',
      timeout: const Duration(seconds: 15),
    );
    await waitForFinder(tester, find.text('Resume'));
    await control.post('/step/verify-held');

    await tester.tap(find.text('Resume'));
    await waitUntil(
      tester,
      () => callService.current?.phase == CallPhase.active,
      label: 'call resumed',
      timeout: const Duration(seconds: 15),
    );
    await control.post('/step/verify-two-way');

    // 6. Send DTMF 159# through the in-call keypad and confirm phone B receives it.
    await tester.tap(find.text('Keypad'));
    await waitForFinder(tester, find.byType(KeypadSheet));
    await tester.pump(const Duration(milliseconds: 400));
    final dtmfWait = control.post('/step/verify-dtmf', const <String, Object?>{'keys': '159#'});
    final sheet = find.byType(KeypadSheet);
    for (final label in const ['1', '5', '9', 'Hash']) {
      await tester.tap(find.descendant(of: sheet, matching: find.bySemanticsLabel(label)));
      await tester.pump(const Duration(milliseconds: 250));
    }
    await pumpWhileWaiting(tester, dtmfWait);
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

    // 7. Leave the app during the call in every way a person does. The host
    // drives the emulator; the app is in the background meanwhile, so the
    // test draws no frames until the host brings it back.
    // The activity is destroyed and made again on the way: its screenshot
    // surface goes back to normal first, and the new activity's is converted
    // after (the binding only converts once per test).
    const screenshots = MethodChannel('plugins.flutter.io/integration_test');
    if (surfaceConverted) await screenshots.invokeMethod<void>('revertFlutterImage');
    await control.post('/step/background', const <String, Object?>{'seconds': 60});
    if (surfaceConverted) await screenshots.invokeMethod<void>('convertFlutterSurfaceToImage');
    await waitUntil(
      tester,
      () => callService.current?.phase == CallPhase.active,
      label: 'call still active after the background',
      timeout: const Duration(seconds: 15),
    );
    await waitForFinder(tester, find.byType(ActiveCallScreen));

    // 8. Hang up and confirm phone B sees call ended.
    // Muted: the next call starts that way (#3291)
    await tester.tap(find.bySemanticsLabel('Mute'));
    await waitUntil(tester, () => callService.current?.muted ?? false, label: 'muted before the hang-up');
    await tester.tap(find.text('Hang up'));
    await waitUntil(tester, () => callService.current == null, label: 'outgoing call ended');
    await control.post('/step/verify-b-ended');
    await waitForFinder(tester, find.byType(DialScreen));

    // 9. Incoming call from farm phone B (201 -> 200): answer, check two-way audio, hang up.
    await control.post('/step/call-from-b', const <String, Object?>{'target': '200'});
    await waitUntil(
      tester,
      () => callService.current?.phase == CallPhase.incoming,
      label: 'incoming call ringing',
      timeout: const Duration(seconds: 30),
    );
    await waitForFinder(tester, find.byType(IncomingCallScreen));
    await shot(tester, 'calling-incoming-android');

    await tester.tap(find.text('Answer'));
    await waitUntil(
      tester,
      () => callService.current?.phase == CallPhase.active,
      label: 'incoming call answered',
      timeout: const Duration(seconds: 30),
    );
    await control.post('/step/wait-b-answered');
    // It started muted: the microphone opens now, and the other side hears it
    expect(callService.current?.muted, isTrue);
    await waitForFinder(tester, find.byType(ActiveCallScreen));
    await tester.tap(find.bySemanticsLabel('Mute'));
    await waitUntil(tester, () => !(callService.current?.muted ?? true), label: 'incoming call unmuted');
    await pumpWhileWaiting(tester, control.post('/step/verify-two-way'));

    await tester.tap(find.text('Hang up'));
    await waitUntil(tester, () => callService.current == null, label: 'incoming call ended');
    await control.post('/step/verify-b-ended');

    // 10. Incoming call while another app is in front: it rings out loud and
    // is answered from the notification, then hung up from it.
    await tester.pump(const Duration(seconds: 1));
    await control.post('/step/incoming-in-background', const <String, Object?>{'where': 'other-app'});
    await waitUntil(
      tester,
      () => callService.current?.phase == CallPhase.active,
      label: 'call answered from the notification',
      timeout: const Duration(seconds: 15),
    );
    await control.post('/step/hangup-from-notification');
    await waitUntil(tester, () => callService.current == null, label: 'call hung up from the notification');

    // 11. Incoming call on a locked phone with the screen off: it rings, turns
    // the screen on and is answered over the lock screen.
    await tester.pump(const Duration(seconds: 1));
    await control.post('/step/incoming-in-background', const <String, Object?>{'where': 'locked'});
    await waitUntil(
      tester,
      () => callService.current?.phase == CallPhase.active,
      label: 'call answered over the lock screen',
      timeout: const Duration(seconds: 15),
    );
    await waitForFinder(tester, find.byType(ActiveCallScreen));
    await tester.tap(find.text('Hang up'));
    await waitUntil(tester, () => callService.current == null, label: 'locked-phone call ended');
    await control.post('/step/verify-b-ended');
  });
}
