// The desktop app on Windows and macOS runners, which have no Docker for the
// test stack's Asterisk (tool/ci_desktop_smoke.sh):
//
//   - Sign-in with a password against the fake NeoPBX (tool/fake_server.dart,
//     a separate process), which checks every DPoP proof the app signs: the
//     install key is made in the system's key store (CNG on Windows, the
//     keychain on macOS) and signs proofs the server accepts; the session is
//     kept in the system's secret store
//   - A second start of the app with a tel: link hands it to the running
//     one and ends; the running one asks before it calls
//   - The app's WebRTC (libwebrtc of flutter_webrtc) opens the microphone and
//     carries its audio from one peer connection to another over ICE and
//     DTLS-SRTP, as in a call. A runner without an audio input device says
//     so; with NEOPBX_TEST_AUDIO=required that fails the test.
import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:call_engine/call_engine.dart' as ce;
import 'package:call_engine/flutter_webrtc.dart';
import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:integration_test/integration_test.dart';
import 'package:neopbx/app/app.dart';
import 'package:neopbx/app/providers.dart';
import 'package:neopbx/core/platform/desktop_window.dart';
import 'package:neopbx/core/storage/stores.dart';
import 'package:neopbx/features/desktop/shortcuts/global_shortcuts.dart';
import 'package:neopbx/features/desktop/strip/strip_state.dart';
import 'package:neopbx/features/desktop/tray/tray_providers.dart';

import '../tool/src/ecdsa_p256.dart';

const _serverUrl = String.fromEnvironment('NEOPBX_TEST_URL');
const _password = String.fromEnvironment('NEOPBX_TEST_PASSWORD');
const _audio = String.fromEnvironment('NEOPBX_TEST_AUDIO', defaultValue: 'optional');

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

  Future<T> pumpWhileWaiting<T>(WidgetTester tester, Future<T> future) async {
    var done = false;
    unawaited(future.whenComplete(() => done = true));
    while (!done) {
      await tester.pump(const Duration(milliseconds: 100));
    }
    return future;
  }

  testWidgets('desktop: signs in with the system key store, takes a second start\'s link, carries audio over WebRTC', (
    tester,
  ) async {
    expect(_serverUrl, isNotEmpty, reason: 'NEOPBX_TEST_URL is required');
    expect(_password, isNotEmpty, reason: 'NEOPBX_TEST_PASSWORD is required');

    await tester.pumpWidget(
      ProviderScope(
        retry: (_, _) => null,
        overrides: [
          secretStoreProvider.overrideWithValue(platformSecretStore()),
          preferencesProvider.overrideWithValue(PlatformPreferencesStore()),
        ],
        child: const NeoPbxApp(),
      ),
    );
    await tester.pump(const Duration(milliseconds: 500));
    // What the window and the screen are before the strip docks.
    const windowChannel = MethodChannel('org.neopbx.app/desktop_window');
    Future<Map<Object?, Object?>?> windowState() async {
      try {
        return await windowChannel.invokeMapMethod<Object?, Object?>('state');
      } on MissingPluginException {
        return null;
      }
    }

    final before = await pumpWhileWaiting(tester, windowState());

    // 1. Sign in through the screens.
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
    await skipFirstRun(tester);
    await waitForFinder(tester, find.byKey(const ValueKey('strip')));

    // 2. The key and the session are in the system's stores.
    final container = ProviderScope.containerOf(tester.element(find.byKey(const ValueKey('strip'))));
    final system = container.read(activeSystemProvider)!;
    expect(system.signedIn, isTrue);
    final keys = container.read(installKeyStoreProvider);
    expect(await pumpWhileWaiting(tester, keys.hasKey(system.installKeyId)), isTrue);
    final pub = await pumpWhileWaiting(tester, keys.ensureKey(system.installKeyId));
    final message = Uint8List.fromList(utf8.encode('desktop smoke'));
    final sig = await pumpWhileWaiting(tester, keys.sign(system.installKeyId, message));
    expect(verifyP256Raw64(x: pub.x, y: pub.y, message: message, sig64: sig), isTrue);
    final session = await pumpWhileWaiting(tester, platformSecretStore().read(system.sessionKey));
    expect(session, isNotNull);
    debugPrint(
      'desktop smoke: $defaultTargetPlatform install key in the system store, hardware: ${pub.hardwareBacked}',
    );

    // 3. The window docks at the right edge as the strip, folded: 76 px wide
    // where the system lets an app dock, and on X11 the edge is kept free.
    final caps = await pumpWhileWaiting(tester, container.read(dockCapabilitiesProvider.future));
    debugPrint('desktop smoke: docking ${caps.mode.name}');
    if (caps.docks) {
      final end = DateTime.now().add(const Duration(seconds: 10));
      double width() => tester.view.physicalSize.width / tester.view.devicePixelRatio;
      while ((width() - 76).abs() > 1 && DateTime.now().isBefore(end)) {
        await tester.pump(const Duration(milliseconds: 200));
      }
      expect(width(), closeTo(76, 1), reason: 'the folded strip is the whole window');
    }
    final after = await pumpWhileWaiting(tester, windowState());
    debugPrint('desktop smoke: window before $before, docked $after');
    if (caps.mode == DockMode.appBar) {
      // Windows: the shell keeps the strip's edge, so the screen's work
      // area ends at least 76 px (scaled) further left, and it is on top.
      final was = (before!['workArea']! as List)[2]! as int;
      final now = (after!['workArea']! as List)[2]! as int;
      expect(after['appBar'], isTrue);
      expect(after['topmost'], isTrue);
      expect(was - now, greaterThanOrEqualTo(70), reason: 'the work area makes room for the strip: $was to $now');
    }
    if (caps.mode == DockMode.floating) {
      // macOS keeps no edge for an app: a borderless window over others on
      // every Space.
      expect(after!['borderless'], isTrue);
      expect(after['floating'], isTrue);
      expect(after['allSpaces'], isTrue);
    }
    if (caps.mode == DockMode.x11Dock) {
      final strut = await pumpWhileWaiting(tester, Process.run('xprop', ['-name', 'NeoPBX', '_NET_WM_STRUT_PARTIAL']));
      debugPrint('desktop smoke: ${'${strut.stdout}'.trim()}');
      // left, right, top, bottom, ...: the right edge keeps at least the strip.
      final values = RegExp(r'= (.*)').firstMatch('${strut.stdout}')?.group(1)?.split(', ').map(int.parse).toList();
      expect(values, isNotNull, reason: 'the dock window keeps its edge: ${strut.stdout} ${strut.stderr}');
      expect(values![1], greaterThanOrEqualTo(76));
    }

    // The tray: Windows' notification area and macOS's menu bar take the
    // icon; the Linux runner's session has no StatusNotifier host.
    container.listen(trayProvider, (_, _) {});
    final trayEnd = DateTime.now().add(const Duration(seconds: 10));
    while (!container.read(trayShownProvider) && DateTime.now().isBefore(trayEnd)) {
      await tester.pump(const Duration(milliseconds: 200));
    }
    final trayShown = container.read(trayShownProvider);
    debugPrint('desktop smoke: tray icon ${trayShown ? 'shown' : 'not shown (no tray on this desktop)'}');
    if (defaultTargetPlatform != TargetPlatform.linux) {
      expect(trayShown, isTrue, reason: 'the system takes the tray icon');
    }

    // The shortcut Show NeoPBX opens the column from wherever the person
    // is: pressed for real through the X server (Linux) or SendInput
    // (Windows). macOS sends keys to apps only with accessibility rights.
    container.listen(shortcutsProvider, (_, _) {});
    final canPress =
        defaultTargetPlatform == TargetPlatform.windows ||
        (defaultTargetPlatform == TargetPlatform.linux && caps.mode == DockMode.x11Dock);
    if (canPress) {
      expect(await pumpWhileWaiting(tester, container.read(globalShortcutsSupportedProvider.future)), isTrue);
      await tester.pump(const Duration(milliseconds: 500));
      container.read(stripProvider.notifier).fold();
      await tester.pump(const Duration(milliseconds: 500));
      expect(container.read(stripProvider).expanded, isFalse);
      final press = defaultTargetPlatform == TargetPlatform.linux
          ? Process.run('xdotool', ['key', 'ctrl+shift+space'])
          : Process.run('powershell', [
              '-NoProfile',
              '-Command',
              r"Add-Type -AssemblyName System.Windows.Forms; [System.Windows.Forms.SendKeys]::SendWait('^+ ')",
            ]);
      final pressed = await pumpWhileWaiting(tester, press);
      expect(pressed.exitCode, 0, reason: '${pressed.stderr}');
      final shortcutEnd = DateTime.now().add(const Duration(seconds: 10));
      while (!container.read(stripProvider).expanded && DateTime.now().isBefore(shortcutEnd)) {
        await tester.pump(const Duration(milliseconds: 200));
      }
      expect(container.read(stripProvider).expanded, isTrue, reason: 'Ctrl+Shift+Space opens the column');
      debugPrint('desktop smoke: the global shortcut Ctrl+Shift+Space opened the column');
    }

    // 4. A second start hands its link to this app, which asks before it
    // calls: one NeoPBX per session.
    final exe = Platform.resolvedExecutable;
    const link = 'tel:+49%2030%2023125%20417';
    if (defaultTargetPlatform == TargetPlatform.macOS) {
      final bundle = exe.substring(0, exe.indexOf('.app/') + 4);
      await pumpWhileWaiting(tester, Process.run('open', ['-a', bundle, link]));
    } else {
      final second = await pumpWhileWaiting(tester, Process.run(exe, [link]).timeout(const Duration(seconds: 30)));
      expect(second.exitCode, 0, reason: 'the second start hands over and ends: ${second.stderr}');
    }
    await waitForFinder(tester, find.byKey(const ValueKey('phone-link-sheet')));
    // The sheet slides in; tap it once it is there.
    for (var i = 0; i < 10; i++) {
      await tester.pump(const Duration(milliseconds: 100));
    }
    expect(find.text('+49 30 23125 417'), findsOneWidget);
    await tester.tap(find.text('Put in dial pad'));
    await tester.pump(const Duration(milliseconds: 500));
    expect(container.read(stripProvider).query, '+493023125417', reason: 'the number waits in the strip\'s field');
    debugPrint('desktop smoke: a second start handed its tel: link to the running app');

    // 5. Microphone audio from one peer connection to another.
    const engine = FlutterWebRtcMediaEngine();
    ce.LocalAudioTrack mic;
    try {
      mic = await pumpWhileWaiting(tester, engine.openMicrophone(const ce.AudioCaptureConfig()));
    } on Object catch (e) {
      if (_audio == 'required') fail('no microphone on this machine: $e');
      debugPrint('desktop smoke: no audio input device on this runner, audio not checked ($e)');
      return;
    }
    final a = await pumpWhileWaiting(tester, engine.createPeerConnection(iceServers: const []));
    final b = await pumpWhileWaiting(tester, engine.createPeerConnection(iceServers: const []));
    addTearDown(() async {
      await a.close();
      await b.close();
      await mic.dispose();
    });
    await pumpWhileWaiting(tester, a.addAudioTransceiver());
    await pumpWhileWaiting(tester, a.attachLocalTrack(mic));
    await pumpWhileWaiting(tester, b.addAudioTransceiver());
    final offer = await pumpWhileWaiting(tester, a.createOffer());
    await pumpWhileWaiting(tester, b.setRemoteOffer(offer));
    final answer = await pumpWhileWaiting(tester, b.createAnswer());
    await pumpWhileWaiting(tester, a.setRemoteAnswer(answer));

    bool connected(ce.CallPeerConnection pc) =>
        pc.iceState == ce.PeerIceState.connected || pc.iceState == ce.PeerIceState.completed;
    final end = DateTime.now().add(const Duration(seconds: 20));
    while (!(connected(a) && connected(b))) {
      if (DateTime.now().isAfter(end)) fail('ICE did not connect: ${a.iceState} ${b.iceState}');
      await tester.pump(const Duration(milliseconds: 200));
    }
    await tester.pump(const Duration(seconds: 3));
    num stat(List<ce.RtcStatEntry> stats, String type, String key) =>
        stats.where((s) => s.type == type).map((s) => s.values[key]).whereType<num>().fold<num>(0, (sum, v) => sum + v);
    final sent = stat(await pumpWhileWaiting(tester, a.getStats()), 'outbound-rtp', 'bytesSent');
    final received = stat(await pumpWhileWaiting(tester, b.getStats()), 'inbound-rtp', 'bytesReceived');
    debugPrint('desktop smoke: ICE and DTLS-SRTP connected, $sent bytes sent, $received bytes received');
    if (sent == 0 && _audio != 'required') {
      // Windows runners have no sound device: the capture gives nothing.
      debugPrint('desktop smoke: no audio from the microphone on this runner, audio not checked');
      return;
    }
    expect(sent, greaterThan(0));
    expect(received, greaterThan(0));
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
