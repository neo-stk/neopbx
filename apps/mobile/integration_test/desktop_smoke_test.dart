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
//   - A call offers UDP ports only, so that Windows Firewall has nothing to
//     ask about
//   - The app's WebRTC (libwebrtc of flutter_webrtc) opens the microphone and
//     carries its audio from one peer connection to another over ICE and
//     DTLS-SRTP, as in a call. A runner without an audio input device says
//     so; with NEOPBX_TEST_AUDIO=required that fails the test.
import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:call_engine/call_engine.dart' as ce;
import 'package:call_engine/flutter_webrtc.dart';
import 'package:dbus/dbus.dart';
import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart';
import 'package:flutter/widgets.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:integration_test/integration_test.dart';
import 'package:neopbx/app/app.dart';
import 'package:neopbx/app/providers.dart';
import 'package:neopbx/core/logging/app_log.dart';
import 'package:neopbx/core/platform/desktop_window.dart';
import 'package:neopbx/core/storage/stores.dart';
import 'package:neopbx/features/calls/call_providers.dart';
import 'package:neopbx/features/chat/chat_notifications.dart';
import 'package:neopbx/features/chat/chat_providers.dart';
import 'package:neopbx/features/desktop/desktop_providers.dart';
import 'package:neopbx/features/desktop/headset/headset_buttons.dart';
import 'package:neopbx/features/desktop/message_notifications.dart';
import 'package:neopbx/features/desktop/policy.dart';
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

  // Taps what a person could click: a screen that is still sliding in has its
  // widgets in the tree but beside the window, and a tap there hits nothing.
  Future<void> tapWhenReachable(WidgetTester tester, Finder finder) async {
    await waitForFinder(tester, finder.hitTestable());
    await tester.tap(finder);
  }

  Future<T> pumpWhileWaiting<T>(WidgetTester tester, Future<T> future) async {
    var done = false;
    unawaited(future.whenComplete(() => done = true));
    while (!done) {
      await tester.pump(const Duration(milliseconds: 100));
    }
    return future;
  }

  // The app takes the policy file the smoke test made: phone links off and
  // fixed by the administrator.
  Future<void> expectApplied(WidgetTester tester, ProviderContainer container) async {
    container.invalidate(desktopPolicyProvider);
    final policy = await pumpWhileWaiting(tester, container.read(desktopPolicyProvider.future));
    expect(policy.openPhoneLinks, isFalse, reason: 'problems: ${policy.problems}');
    final settings = await pumpWhileWaiting(tester, container.read(desktopSettingsProvider.future));
    expect(settings.openPhoneLinks, isFalse);
    debugPrint('desktop smoke: the app applied the policy file');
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
    // The app stops before the test ends: unmounting it disposes the call
    // service and its engine, so no credential refresh is still connecting
    // to the fake server when the test and the server end (#1352)
    addTearDown(() async {
      await tester.pumpWidget(const SizedBox.shrink());
      await tester.pump(const Duration(seconds: 1));
    });
    await tester.pump(const Duration(milliseconds: 500));
    // What the window and the screen are before docking is turned on.
    const windowChannel = MethodChannel('org.neopbx.app/desktop_window');
    Future<Map<Object?, Object?>?> windowState() async {
      try {
        return await windowChannel.invokeMapMethod<Object?, Object?>('state');
      } on MissingPluginException {
        return null;
      }
    }

    final before = await pumpWhileWaiting(tester, windowState());

    // The log on this system: its folder is the account's alone (on
    // Windows an access list with one entry), and lines reach the file.
    final logDir = Directory.systemTemp.createTempSync('neopbx-smoke-log');
    addTearDown(() => logDir.deleteSync(recursive: true));
    final log = AppLog('${logDir.path}${Platform.pathSeparator}logs');
    log.log('lifecycle', {'state': 'resumed'});
    await pumpWhileWaiting(tester, log.flush());
    expect(log.on, isTrue, reason: 'the log made its folder the account\'s alone: ${log.problem}');
    expect(File(log.path).readAsStringSync(), contains('"event":"lifecycle"'));
    if (defaultTargetPlatform == TargetPlatform.windows) {
      // Protected, owned by the account, the account's full control its only
      // entry; the file takes the folder's.
      final acl = await pumpWhileWaiting(
        tester,
        Process.run(
          'powershell',
          [
            '-NoProfile',
            '-Command',
            r'$me = [System.Security.Principal.WindowsIdentity]::GetCurrent().User.Value; '
                r'$sid = [System.Security.Principal.SecurityIdentifier]; '
                r'foreach ($p in @($env:LOG_DIR, $env:LOG_FILE)) { $a = Get-Acl -LiteralPath $p; '
                r'"$($a.AreAccessRulesProtected) $($a.GetOwner($sid).Value -eq $me) '
                r'$(@($a.GetAccessRules($true, $true, $sid) | Where-Object { $_.IdentityReference.Value -ne $me }).Count) '
                r'$(@($a.GetAccessRules($true, $true, $sid)).Count)" }',
          ],
          environment: {'LOG_DIR': log.directory, 'LOG_FILE': log.path},
        ),
      );
      debugPrint('desktop smoke: the log\'s access lists: ${acl.stdout}');
      expect('${acl.stdout}'.trim().split(RegExp(r'\s*\n\s*')), ['True True 0 1', 'False True 0 1']);
    } else {
      expect(FileStat.statSync(log.directory).mode & 0x1ff, 0x1c0);
      expect(FileStat.statSync(log.path).mode & 0x1ff, 0x180);
    }
    await pumpWhileWaiting(tester, log.close());

    // 1. Sign in through the screens.
    await waitForFinder(tester, find.byKey(const ValueKey('address')));
    await tester.enterText(find.byKey(const ValueKey('address')), _serverUrl);
    await tester.pump(const Duration(milliseconds: 200));
    await tapWhenReachable(tester, find.text('Continue'));
    await waitForFinder(tester, find.byKey(const ValueKey('password')));
    await tester.enterText(find.byKey(const ValueKey('username')), 'e2e_owner');
    await tester.enterText(find.byKey(const ValueKey('password')), _password);
    await tester.pump(const Duration(milliseconds: 200));
    await tapWhenReachable(tester, find.text('Sign in'));
    await tapWhenReachable(tester, find.text('Skip'));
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

    // 3. The app opens as a normal window (P87). Docking to the screen edge
    // is a setting: turned on, the window docks at the right edge as the
    // strip, folded: 76 px wide where the system lets an app dock, and on
    // X11 the edge is kept free.
    final caps = await pumpWhileWaiting(tester, container.read(dockCapabilitiesProvider.future));
    debugPrint('desktop smoke: docking ${caps.mode.name}');
    double width() => tester.view.physicalSize.width / tester.view.devicePixelRatio;
    final windowWidth = width();
    expect(windowWidth, greaterThan(300), reason: 'the app opens as a window, not as the folded strip');
    if (before != null && caps.mode == DockMode.appBar) expect(before['appBar'], isFalse);
    if (caps.docks) {
      await pumpWhileWaiting(tester, container.read(desktopSettingsProvider.notifier).setDock(true));
      final end = DateTime.now().add(const Duration(seconds: 10));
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
    // icon. The Linux runner's session has no panel, so the test is one.
    if (defaultTargetPlatform == TargetPlatform.linux) {
      final bus = DBusClient.session();
      addTearDown(bus.close);
      await pumpWhileWaiting(tester, bus.requestName('org.kde.StatusNotifierWatcher'));
      await pumpWhileWaiting(tester, bus.registerObject(_Panel()));
    }
    container.listen(trayProvider, (_, _) {});
    final trayEnd = DateTime.now().add(const Duration(seconds: 10));
    while (!container.read(trayShownProvider) && DateTime.now().isBefore(trayEnd)) {
      await tester.pump(const Duration(milliseconds: 200));
    }
    final trayShown = container.read(trayShownProvider);
    expect(trayShown, isTrue, reason: 'the system takes the tray icon');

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
    await tapWhenReachable(tester, find.text('Put in dial pad'));
    await tester.pump(const Duration(milliseconds: 500));
    expect(container.read(stripProvider).query, '+493023125417', reason: 'the number waits in the strip\'s field');
    debugPrint('desktop smoke: a second start handed its tel: link to the running app');

    // Docking turned off gives the window back, and the shell its edge.
    if (caps.docks) {
      await pumpWhileWaiting(tester, container.read(desktopSettingsProvider.notifier).setDock(false));
      final end = DateTime.now().add(const Duration(seconds: 10));
      // Open, the docked column is 416 px too: wait for the window's own
      // width, not for any as wide.
      while ((width() - windowWidth).abs() > 1 && DateTime.now().isBefore(end)) {
        await tester.pump(const Duration(milliseconds: 200));
      }
      expect(width(), closeTo(windowWidth, 2), reason: 'undocked, the window is as wide as before');
      final undocked = await pumpWhileWaiting(tester, windowState());
      debugPrint('desktop smoke: undocked $undocked');
      if (caps.mode == DockMode.appBar) {
        expect(undocked!['appBar'], isFalse);
        expect(undocked['workArea'], before!['workArea'], reason: 'the shell has its edge back');
      }
    }

    // The app's messages in the system's own notifications (#3442). Windows takes them at once; macOS asks the
    // person first, and nobody answers on a runner unless the script does.
    if (defaultTargetPlatform != TargetPlatform.linux) {
      const messages = RunnerSystemMessages.defaultChannel;
      Future<int?> standing() => messages.invokeMethod<int>('standing');
      Future<void> stand(int count) async {
        final end = DateTime.now().add(const Duration(seconds: 15));
        while (await pumpWhileWaiting(tester, standing()) != count && DateTime.now().isBefore(end)) {
          await tester.pump(const Duration(milliseconds: 200));
        }
        expect(await pumpWhileWaiting(tester, standing()), count, reason: 'the notifications that stand');
      }

      final notifier = container.read(chatLocalNotifierProvider);
      ChatLocalNotification message(String conversationId) => ChatLocalNotification(
        systemId: system.id,
        conversationId: conversationId,
        title: 'Jonas Weber',
        body: 'Are you <still> at your desk & free?',
      );
      expect(await pumpWhileWaiting(tester, messages.invokeMethod<bool>('locked')), isFalse);
      if (defaultTargetPlatform == TargetPlatform.macOS) {
        unawaited(notifier.showMessage(message('1')));
        await tester.pump(const Duration(seconds: 8));
      } else {
        await pumpWhileWaiting(tester, notifier.showMessage(message('1')));
      }
      if (defaultTargetPlatform == TargetPlatform.windows || await pumpWhileWaiting(tester, standing()) == 1) {
        await stand(1);
        await pumpWhileWaiting(tester, notifier.showMessage(message('1')));
        await pumpWhileWaiting(tester, notifier.showMessage(message('2')));
        await stand(2);
        await pumpWhileWaiting(tester, notifier.cancelConversation(systemId: system.id, conversationId: '1'));
        await stand(1);
        await pumpWhileWaiting(tester, notifier.cancelSystem(system.id));
        await stand(0);
        debugPrint('desktop smoke: messages show as notifications and go again');
      } else {
        debugPrint('desktop smoke: macOS shows no notification before the person allows it');
      }
      // What a click on a toast opens on Windows: the app's own link, by a second start
      final open = messageLink(
        system.id,
        voicemailNotificationConversation,
        await pumpWhileWaiting(tester, container.read(messageLinkKeyProvider.future)),
      );
      if (defaultTargetPlatform == TargetPlatform.windows) {
        final click = await pumpWhileWaiting(tester, Process.run(exe, [open]).timeout(const Duration(seconds: 30)));
        expect(click.exitCode, 0, reason: '${click.stderr}');
        final end = DateTime.now().add(const Duration(seconds: 10));
        while (container.read(stripProvider).section != StripSection.voicemail && DateTime.now().isBefore(end)) {
          await tester.pump(const Duration(milliseconds: 200));
        }
        expect(container.read(stripProvider).section, StripSection.voicemail);
        debugPrint('desktop smoke: a click on a notification opened Voicemail');
      }
    }

    // Closing the window (a window again) with the tray there: Windows
    // sends WM_CLOSE, the runner hands it to the app (onClose), and the
    // first close asks once whether NeoPBX keeps running. Keep running
    // hides the window.
    if (defaultTargetPlatform == TargetPlatform.windows) {
      final close = await pumpWhileWaiting(
        tester,
        Process.run('powershell', [
          '-NoProfile',
          '-Command',
          r'$t = Add-Type -PassThru -Name W -Namespace N -MemberDefinition '
              "'[DllImport(\"user32.dll\")] public static extern bool PostMessage(IntPtr h, uint m, IntPtr w, IntPtr l);'; "
              r'[void]$t::PostMessage((Get-Process -Id '
              '$pid'
              r').MainWindowHandle, 0x10, [IntPtr]::Zero, [IntPtr]::Zero)',
        ]),
      );
      expect(close.exitCode, 0, reason: '${close.stderr}');
      await waitForFinder(tester, find.byKey(const ValueKey('tray-close')), timeout: const Duration(seconds: 10));
      await tapWhenReachable(tester, find.byKey(const ValueKey('tray-close-keep')));
      await tester.pump(const Duration(milliseconds: 500));
      expect(container.read(desktopSettingsProvider).value?.keepInTray, isTrue);
      await pumpWhileWaiting(tester, container.read(desktopWindowProvider).show());
    }

    // The same on Linux with the window's own close button, which sends the
    // close a window manager sends (#3212): the app asks once, stays in the
    // tray, and the next close asks nothing.
    if (defaultTargetPlatform == TargetPlatform.linux) {
      final window = container.read(desktopWindowProvider);
      Future<void> close() => tapWhenReachable(tester, find.byKey(const ValueKey('window-close')));
      Future<void> hidden() async {
        final end = DateTime.now().add(const Duration(seconds: 10));
        while (await window.visible()) {
          if (DateTime.now().isAfter(end)) fail('the closed window is still there');
          await Future<void>.delayed(const Duration(milliseconds: 100));
        }
      }

      await close();
      await waitForFinder(tester, find.byKey(const ValueKey('tray-close')), timeout: const Duration(seconds: 10));
      await tapWhenReachable(tester, find.byKey(const ValueKey('tray-close-keep')));
      // A hidden window draws no frames: real time from here, not pump
      await tester.runAsync(hidden);
      expect(container.read(desktopSettingsProvider).value?.keepInTray, isTrue);
      await tester.runAsync(window.show);
      await tester.pump(const Duration(milliseconds: 500));
      await close();
      await tester.runAsync(hidden);
      await tester.runAsync(window.show);
      await tester.pump(const Duration(milliseconds: 500));
      expect(find.byKey(const ValueKey('tray-close')), findsNothing);
      debugPrint('desktop smoke: closing the window keeps the app in the tray');
    }

    // The policy file on a real Windows (#1476): made by hand as the
    // runner's administrator with the access ProgramData gives, it is read;
    // then one change at a time that would let a standard user change or
    // replace it, and each is refused.
    if (defaultTargetPlatform == TargetPlatform.windows) {
      final programData = Platform.environment['ProgramData'] ?? r'C:\ProgramData';
      final folder = Directory('$programData\\NeoPBX');
      expect(folder.existsSync(), isFalse, reason: 'the runner has no policy of its own');
      // No file: the check starts no PowerShell, as at every start without one.
      final started = <String>[];
      final none = await pumpWhileWaiting(
        tester,
        readPolicyFile(
          '${folder.path}\\policy.json',
          platform: TargetPlatform.windows,
          run: (exe, args) async {
            started.add(exe);
            return (exitCode: 0, stdout: 'NONE', stderr: '');
          },
        ),
      );
      expect(none, same(PolicyFile.none));
      expect(started, isEmpty);
      debugPrint('desktop smoke: no policy file, no PowerShell started');
      folder.createSync();
      final file = File('${folder.path}\\policy.json')..writeAsStringSync('{"open_phone_links": false}');
      addTearDown(() {
        if (Link(folder.path).existsSync()) Link(folder.path).deleteSync();
        for (final d in [folder, Directory('${folder.path}-real')]) {
          if (d.existsSync()) d.deleteSync(recursive: true);
        }
      });
      Future<PolicyFile> readIt() => pumpWhileWaiting(
        tester,
        readPolicyFile(file.path, platform: TargetPlatform.windows, deadline: const Duration(seconds: 60)),
      );
      Future<void> run(String program, List<String> args) async {
        final r = await pumpWhileWaiting(tester, Process.run(program, args));
        expect(r.exitCode, 0, reason: '$program ${args.join(' ')}: ${r.stdout} ${r.stderr}');
      }

      final made = await readIt();
      debugPrint('desktop smoke: the policy file made by hand: ${made.problem ?? 'read'}');
      expect(made.problem, isNull);
      expect(made.text, '{"open_phone_links": false}');
      await expectApplied(tester, container);

      // Every user may change the file.
      await run('icacls', [file.path, '/grant', '*S-1-5-32-545:(M)']);
      expect((await readIt()).problem, 'file_writable');
      await run('icacls', [file.path, '/remove:g', '*S-1-5-32-545']);
      expect((await readIt()).problem, isNull);

      // Every user may delete what is in the folder.
      await run('icacls', [folder.path, '/grant', '*S-1-5-32-545:(DC)']);
      expect((await readIt()).problem, 'file_writable');
      await run('icacls', [folder.path, '/remove:g', '*S-1-5-32-545']);
      expect((await readIt()).problem, isNull);

      // A standard user's file.
      final user = 'neopbxsmoke';
      // 14 characters at most, or net user stops to ask.
      final stamp = DateTime.now().microsecondsSinceEpoch.toRadixString(36);
      final password = 'Np7!${stamp.substring(stamp.length - 8)}xQ';
      final added = await pumpWhileWaiting(tester, Process.run('net', ['user', user, password, '/add', '/y']));
      if (added.exitCode == 0) {
        addTearDown(() => Process.runSync('net', ['user', user, '/delete']));
        await run('icacls', [file.path, '/setowner', user]);
        expect((await readIt()).problem, 'file_owner');
        await run('icacls', [file.path, '/setowner', '*S-1-5-32-544']);
        expect((await readIt()).problem, isNull);
      } else {
        debugPrint('desktop smoke: no standard user on this runner: ${added.stdout} ${added.stderr}');
      }

      // The folder is a junction to another one.
      folder.renameSync('${folder.path}-real');
      await run('cmd', ['/c', 'mklink', '/J', folder.path, '${folder.path}-real']);
      expect((await readIt()).problem, 'file_link');
      debugPrint('desktop smoke: the policy file is read as made, and refused for each change');
    }

    // Linux and macOS: root's file in root's folder, made through sudo where
    // the runner allows it, is read; on macOS an access list that lets
    // another account write it is refused.
    if (defaultTargetPlatform == TargetPlatform.linux || defaultTargetPlatform == TargetPlatform.macOS) {
      final mac = defaultTargetPlatform == TargetPlatform.macOS;
      final path = policyFilePath(defaultTargetPlatform)!;
      final folder = path.substring(0, path.lastIndexOf('/'));
      Future<ProcessResult> sudo(List<String> args) => pumpWhileWaiting(tester, Process.run('sudo', ['-n', ...args]));
      final exists = await pumpWhileWaiting(tester, Process.run('test', ['-e', folder]));
      final made = exists.exitCode != 0 && (await sudo(['mkdir', '-p', '-m', '755', folder])).exitCode == 0;
      if (made) {
        addTearDown(() => Process.runSync('sudo', ['-n', 'rm', '-rf', folder]));
        final tmp = File('${Directory.systemTemp.path}/neopbx-policy-${DateTime.now().microsecondsSinceEpoch}.json')
          ..writeAsStringSync('{"open_phone_links": false}');
        expect((await sudo(['install', '-m', '644', '-o', 'root', tmp.path, path])).exitCode, 0);
        tmp.deleteSync();
        Future<PolicyFile> readIt() => pumpWhileWaiting(tester, readPolicyFile(path, platform: defaultTargetPlatform));
        final read = await readIt();
        debugPrint('desktop smoke: root\'s policy file: ${read.problem ?? 'read'}');
        expect(read.text, '{"open_phone_links": false}');
        await expectApplied(tester, container);
        if (mac) {
          final user = Platform.environment['USER'] ?? 'runner';
          expect((await sudo(['chmod', '+a', 'user:$user allow write', path])).exitCode, 0);
          expect((await readIt()).problem, 'file_access_list');
          expect((await sudo(['chmod', '-N', path])).exitCode, 0);
          expect((await sudo(['chmod', '+a', 'group:everyone deny delete', path])).exitCode, 0);
          expect((await readIt()).problem, isNull, reason: 'a deny entry is fine');
        }
      } else {
        debugPrint('desktop smoke: no root\'s policy file made on this runner');
        expect(
          const String.fromEnvironment('NEOPBX_TEST_ROOT_POLICY'),
          isNot('required'),
          reason: 'this runner allows sudo: root\'s policy file must be made and read',
        );
      }
    }

    // A headset's buttons (#1482): Windows sends them as WM_APPCOMMAND to
    // the window in front. The app takes them only while a call rings or
    // runs; posted before, they are not the app's.
    if (defaultTargetPlatform == TargetPlatform.windows) {
      final buttons = container.read(headsetButtonsProvider);
      final pressed = <HeadsetButton>[];
      final sub = buttons.pressed.listen(pressed.add);
      Future<void> appCommand(int command) async {
        final posted = await pumpWhileWaiting(
          tester,
          Process.run('powershell', [
            '-NoProfile',
            '-Command',
            r'$t = Add-Type -PassThru -Name A -Namespace N -MemberDefinition '
                "'[DllImport(\"user32.dll\")] public static extern bool PostMessage(IntPtr h, uint m, IntPtr w, IntPtr l);'; "
                r'[void]$t::PostMessage((Get-Process -Id '
                '$pid'
                r').MainWindowHandle, 0x319, [IntPtr]::Zero, [IntPtr]'
                '${command << 16})',
          ]),
        );
        expect(posted.exitCode, 0, reason: '${posted.stderr}');
        for (var i = 0; i < 10; i++) {
          await tester.pump(const Duration(milliseconds: 100));
        }
      }

      // APPCOMMAND_MEDIA_PLAY_PAUSE (14), APPCOMMAND_MIC_ON_OFF_TOGGLE (44),
      // APPCOMMAND_MEDIA_STOP (13).
      await appCommand(14);
      expect(pressed, isEmpty, reason: 'no call: the buttons are not the app\'s');
      await pumpWhileWaiting(tester, buttons.setActive(true));
      await appCommand(14);
      await appCommand(44);
      await appCommand(13);
      await pumpWhileWaiting(tester, buttons.setActive(false));
      await appCommand(14);
      await sub.cancel();
      expect(pressed, [HeadsetButton.call, HeadsetButton.mute, HeadsetButton.hangUp]);
      debugPrint('desktop smoke: a headset\'s play/pause, microphone and stop reached the app as app commands');
    }

    // The rest needs no phone system: stop the call service now, so that a
    // registration ending in the app's teardown cannot ask the test server,
    // stopped by then, for new credentials (#1352).
    await pumpWhileWaiting(tester, container.read(mobileCallServiceProvider).dispose());

    const engine = FlutterWebRtcMediaEngine();

    // 5. A call opens UDP ports only: listening on TCP makes Windows Firewall
    // ask in the middle of it (#3111). Linux asks nobody and offers both.
    if (!Platform.isLinux) {
      final pc = await pumpWhileWaiting(tester, engine.createPeerConnection(iceServers: const []));
      await pumpWhileWaiting(tester, pc.addAudioTransceiver());
      final sdp = await pumpWhileWaiting(tester, pc.createOffer());
      final offered = RegExp(r'^a=candidate:\S+ \d+ (\w+) .*$', multiLine: true).allMatches(sdp);
      await pc.close();
      expect(offered.map((c) => c[1]!.toLowerCase()).toSet(), {'udp'});
    }

    // 6. Microphone audio from one peer connection to another.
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

/// A panel with a tray, as the app looks for one on the session bus.
class _Panel extends DBusObject {
  _Panel() : super(DBusObjectPath('/StatusNotifierWatcher'));

  static const _name = 'org.kde.StatusNotifierWatcher';

  @override
  Future<DBusMethodResponse> getProperty(String interface, String name) async =>
      interface == _name && name == 'IsStatusNotifierHostRegistered'
      ? DBusGetPropertyResponse(const DBusBoolean(true))
      : DBusMethodErrorResponse.unknownProperty();

  @override
  Future<DBusMethodResponse> handleMethodCall(DBusMethodCall call) async =>
      call.interface == _name && call.name == 'RegisterStatusNotifierItem'
      ? DBusMethodSuccessResponse()
      : DBusMethodErrorResponse.unknownMethod();
}
