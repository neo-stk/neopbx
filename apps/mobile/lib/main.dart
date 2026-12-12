import 'dart:async';
import 'dart:ui' show AppExitResponse;

import 'package:flutter/widgets.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import 'app/app.dart';
import 'app/providers.dart';
import 'core/api/http_api_caller.dart' show appVersion;
import 'core/licences.dart';
import 'core/logging/app_log.dart';
import 'core/platform/desktop_platform.dart';
import 'core/storage/stores.dart';
import 'features/car/car_wiring.dart';
import 'features/desktop/desktop_providers.dart';
import 'features/desktop/strip/strip_state.dart';
import 'features/desktop/window/window_place.dart';
import 'features/push/push_providers.dart';

Future<void> main() async {
  WidgetsFlutterBinding.ensureInitialized();
  registerFontLicences();
  final container = createAppContainer();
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
  if (isDesktopPlatform) {
    AppLifecycleListener(
      onStateChange: (state) => appLog?.log('lifecycle', {'state': state.name}),
      // Quitting from the system (macOS Cmd-Q, the last window closed): what
      // the log still holds goes to its file first.
      onExitRequested: () async {
        await appLog?.close();
        return AppExitResponse.exit;
      },
    );
    // From the value there is already: the systems can load before this.
    container.listen(phoneSystemsProvider, (_, next) {
      final systems = next.value?.systems;
      if (systems == null) return;
      appLog?.log('phone_systems', {'count': systems.length, 'signed_in': systems.where((s) => s.signedIn).length});
    }, fireImmediately: true);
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
  // Listened, not read: a provider nobody listens to is paused, and the car
  // must follow the app all the time.
  container.listen(carServiceProvider, (_, _) {});
  // The log first, so that it has what desktop integration does.
  if (isDesktopPlatform) startAppLog(desktopAppDirectory());
  startDesktopIntegration(container);
  return container;
}
