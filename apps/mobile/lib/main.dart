import 'dart:async';
import 'dart:io' show Platform, exit;

import 'package:flutter/widgets.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import 'app/app.dart';
import 'app/providers.dart';
import 'app/session_end.dart';
import 'core/api/http_api_caller.dart' show appVersion;
import 'core/licences.dart';
import 'core/logging/app_log.dart';
import 'core/platform/desktop_platform.dart';
import 'core/storage/stores.dart';
import 'features/car/car_wiring.dart';
import 'features/chat/chat_providers.dart';
import 'features/desktop/desktop_providers.dart';
import 'features/desktop/fax_printer/fax_popup_session.dart';
import 'features/desktop/fax_printer/fax_process.dart';
import 'features/desktop/strip/strip_state.dart';
import 'features/desktop/window/window_place.dart';
import 'features/meetings/meeting_knocks.dart';
import 'features/push/push_providers.dart';
import 'features/shell/app_icon_badge.dart';
import 'features/updates/app_updates.dart';
import 'features/updates/stay_connected.dart';

Future<void> main([List<String> args = const []]) async {
  if (isDesktopPlatform && isFaxWindowProcess(args)) return runFaxWindowProcess(args);
  WidgetsFlutterBinding.ensureInitialized();
  registerFontLicences();
  final container = createAppContainer();
  // Linux ends a session's programs with a signal: the app goes without its question and says why in its
  // log (#1819). Watched before the start line, so a session that ends right after it finds the watch there
  if (Platform.isLinux) {
    watchSessionEnd(
      signals: sessionEndSignals(),
      onEnd: (source) async {
        appLog?.log('session_ending', {'source': source});
        await appLog?.close();
      },
      exit: exit,
    );
  }
  // On a computer the window opens in its place before its first frame, so
  // it does not jump (P87).
  if (isDesktopPlatform) {
    final window = container.read(desktopWindowProvider);
    await logStart(window, version: appVersion);
    await placeWindowAtStart(window, container.read(preferencesProvider));
    // Window or docked strip is known before the first frame: no switch.
    await Future.wait<Object?>([
      container.read(dockCapabilitiesProvider.future),
      container.read(desktopSettingsProvider.future),
    ]).timeout(const Duration(seconds: 3)).catchError((Object _) => <Object?>[]);
  }
  runApp(UncontrolledProviderScope(container: container, child: const NeoPbxApp()));
  // The fax window's process starts with the app and waits hidden, so a print shows at once. A print
  // that started the app needs it now (#2391); on Windows the runner started it already, before this
  // engine (#2401), and this finds it. A normal start leaves the main window's first frames three
  // seconds without a second engine starting beside it.
  if (isDesktopPlatform) {
    final printStart = args.any((a) => a.toLowerCase().startsWith('neopbx-fax://printouts'));
    unawaited(
      Future<void>.delayed(
        printStart ? Duration.zero : const Duration(seconds: 3),
        () => container.read(faxWindowProcessProvider).start(receiving: printStart),
      ),
    );
  }
  if (isDesktopPlatform) {
    // From the value there is already: the systems can load before this.
    container.listen(phoneSystemsProvider, (_, next) {
      final systems = next.value?.systems;
      if (systems == null) return;
      appLog?.log('phone_systems', {'count': systems.length, 'signed_in': systems.where((s) => s.signedIn).length});
    }, fireImmediately: true);
    // What the fax window shows before its engine has drawn, in the app's language and theme (#2401)
    container.listen(faxWindowLookProvider, (_, look) => unawaited(writeFaxWindowLook(look)), fireImmediately: true);
  }
}

/// The app's providers with the platform's stores. A push may start the app
/// with no screen (a call on a locked phone), so push and calls start here,
/// with the app, not with a screen.
ProviderContainer createAppContainer() {
  final container = ProviderContainer(
    // Riverpod tries a failed provider again by itself; the app shows the
    // failure instead and lets the person try again.
    retry: (retryCount, error) => null,
    overrides: [
      secretStoreProvider.overrideWithValue(platformSecretStore()),
      preferencesProvider.overrideWithValue(PlatformPreferencesStore()),
    ],
  );
  container.read(pushServiceProvider);
  if (!isDesktopPlatform) keepChatWithoutScreen(container);
  // Listened, not read: a provider nobody listens to is paused, and the car
  // must follow the app all the time.
  container.listen(carServiceProvider, (_, _) {});
  container.listen(phoneIconBadgeKeeperProvider, (_, _) {});
  container.listen(meetingKnocksProvider, (_, _) {});
  // The Android package from GitHub: its updates, and the service that keeps
  // it connected, also when a restart or an update started the app
  container
    ..listen(stayConnectedProvider, (_, _) {})
    ..listen(appUpdatesProvider, (_, _) {});
  // The log first, so that it has what desktop integration does.
  if (isDesktopPlatform) startAppLog(desktopAppDirectory());
  startDesktopIntegration(container);
  return container;
}
