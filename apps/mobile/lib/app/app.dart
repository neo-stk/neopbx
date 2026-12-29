import 'dart:async';
import 'dart:ui' show AppExitResponse;

import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';

import '../core/logging/app_log.dart';
import '../core/platform/desktop_platform.dart';
import '../design/design.dart';
import '../features/calls/call_over_pages.dart';
import '../features/desktop/desktop_link.dart';
import '../features/desktop/desktop_providers.dart';
import '../features/desktop/fax_printer/paper_printers.dart';
import '../features/desktop/fax_printer/printer_controller.dart';
import '../features/desktop/message_notifications.dart';
import '../features/desktop/phone_link_sheet.dart';
import '../features/desktop/policy.dart';
import '../features/desktop/strip/strip_state.dart';
import '../features/desktop/tray/tray_providers.dart';
import '../features/settings/app_lock_gate.dart';
import '../features/settings/settings_providers.dart';
import '../l10n/l10n.dart';
import 'providers.dart';
import 'router.dart';

/// The app: the theme in light and dark, the 26 languages, the router.
class NeoPbxApp extends ConsumerStatefulWidget {
  const NeoPbxApp({super.key});

  @override
  ConsumerState<NeoPbxApp> createState() => _NeoPbxAppState();
}

class _NeoPbxAppState extends ConsumerState<NeoPbxApp> {
  StreamSubscription<String>? _enrolLinks;
  StreamSubscription<String>? _desktopLinks;
  AppLifecycleListener? _desktopLifecycle;

  @override
  void initState() {
    super.initState();
    Future.microtask(_listenForEnrolmentLinks);
    if (isDesktopPlatform) {
      Future.microtask(_listenForDesktopLinks);
      _desktopLifecycle = AppLifecycleListener(
        onStateChange: (state) => appLog?.log('lifecycle', {'state': state.name}),
        onExitRequested: () async {
          if (!await ref.read(desktopQuitProvider)()) return AppExitResponse.cancel;
          await appLog?.close();
          return AppExitResponse.exit;
        },
      );
    }
  }

  /// Links other programs hand the desktop app: setup links, the identity
  /// provider's way back and phone links.
  Future<void> _listenForDesktopLinks() async {
    if (!mounted) return;
    final links = ref.read(desktopLinksProvider);
    _desktopLinks = links.links.listen((l) => unawaited(_handleDesktopLink(l)));
    for (final link in await links.takeInitialLinks()) {
      await _handleDesktopLink(link);
    }
  }

  Future<void> _handleDesktopLink(String raw) async {
    if (!mounted) return;
    switch (classifyDesktopLink(raw)) {
      case SetupLink(:final raw):
        _handleEnrolmentLink(raw);
      case SignInReturnLink(:final uri):
        ref.read(desktopBrowserSignInProvider).complete(uri);
      case FaxWakeLink():
        // Something was printed while the app was closed: the printouts come
        // over from the program at sign-in. The print that opened the app opens the popup when the app may
        // show it (signed in, not locked); the rest are offered, and nothing is sent by itself (P149)
        final printer = ref.read(faxPrinterProvider.notifier);
        final window = ref.read(desktopWindowProvider);
        // The fax window shows the print (#2023): the main window stays in the tray, and comes up only when
        // the printout cannot be shown there, so a locked or signed-out app is not silent
        unawaited(
          printer.presentedAfterWake().then((presented) {
            if (!presented && mounted) unawaited(window.show());
          }),
        );
        printer.woken();
      case MessageLink(:final systemId, :final conversationId, :final key):
        // Elsewhere a click comes without a link, and one the app did not make opens nothing. The runner
        // leaves it to this to bring the window forward
        if (defaultTargetPlatform != TargetPlatform.windows) return;
        if (!isMessageLinkKey(key, await ref.read(messageLinkKeyProvider.future))) return;
        final systems = await ref.read(phoneSystemsProvider.future);
        if (!mounted || !(systems.byId(systemId)?.signedIn ?? false)) return;
        await ref.read(desktopWindowProvider).show();
        ref.read(desktopChatNotifierProvider).open(systemId, conversationId);
      case QuitRequest():
        unawaited(ref.read(quitForUninstallProvider)());
      case final PhoneLink link:
        // Phone links off (the person's choice or the administrator's): a
        // link the system still hands over is not taken.
        // The policy file first: the settings may not have it yet.
        final fixedLinks = (await ref.read(desktopPolicyProvider.future)).openPhoneLinks;
        if (!(fixedLinks ?? (await ref.read(desktopSettingsProvider.future)).openPhoneLinks)) return;
        // The phone systems load first, so a link that started the app
        // finds the one that is signed in.
        await ref.read(phoneSystemsProvider.future);
        // A folded strip opens its column first: the sheet needs the room.
        if (isDesktopPlatform && !ref.read(stripProvider).expanded) {
          ref.read(stripProvider.notifier).dial();
          final view = WidgetsBinding.instance.platformDispatcher.views.first;
          for (var i = 0; i < 20 && view.physicalSize.width / view.devicePixelRatio < 300; i++) {
            await Future<void>.delayed(const Duration(milliseconds: 100));
          }
        }
        final context = ref.read(routerProvider).routerDelegate.navigatorKey.currentContext;
        if (!mounted || context == null || !context.mounted) return;
        await showPhoneLinkSheet(context, link);
      case null:
        break;
    }
  }

  Future<void> _listenForEnrolmentLinks() async {
    if (!mounted) return;
    final platform = ref.read(enrolmentPlatformProvider);
    _enrolLinks = platform.incomingLinks.listen(_handleEnrolmentLink);
    final initial = await platform.takeInitialLink();
    if (mounted && initial != null && initial.isNotEmpty) {
      _handleEnrolmentLink(initial);
    }
  }

  void _handleEnrolmentLink(String raw) {
    if (!mounted) return;
    ref.read(pendingEnrolmentLinkProvider.notifier).offer(raw);
    final router = ref.read(routerProvider);
    if (router.routerDelegate.currentConfiguration.uri.path != '/add') {
      final hasSystems = (ref.read(phoneSystemsProvider).value?.systems ?? const []).isNotEmpty;
      if (hasSystems) {
        unawaited(router.push('/add'));
      } else {
        router.go('/add');
      }
    }
  }

  @override
  void dispose() {
    unawaited(_enrolLinks?.cancel());
    unawaited(_desktopLinks?.cancel());
    _desktopLifecycle?.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    if (isDesktopPlatform) ref.watch(faxPrinterProvider.notifier);
    // This computer's printers print the phone system's faxes while the app runs
    if (isDesktopPlatform) ref.watch(paperPrintersProvider.notifier);
    final mode = ref.watch(themeModeProvider).value ?? ThemeMode.system;
    final locale = ref.watch(localeProvider).value;
    return MaterialApp.router(
      title: 'NeoPBX',
      debugShowCheckedModeBanner: false,
      theme: neoTheme(neoLight),
      darkTheme: neoTheme(neoDark),
      themeMode: mode,
      locale: locale,
      supportedLocales: AppLocalizations.supportedLocales,
      localeListResolutionCallback: resolveAppLocale,
      localizationsDelegates: AppLocalizations.localizationsDelegates,
      routerConfig: ref.watch(routerProvider),
      // The system bars take the page's background and readable icons.
      builder: (context, child) {
        final c = context.neo;
        final dark = c.brightness == Brightness.dark;
        return AnnotatedRegion<SystemUiOverlayStyle>(
          value: (dark ? SystemUiOverlayStyle.light : SystemUiOverlayStyle.dark).copyWith(
            statusBarColor: c.bg,
            systemNavigationBarColor: c.bg,
            // Both of Flutter's styles have light buttons here
            systemNavigationBarIconBrightness: dark ? Brightness.light : Brightness.dark,
            systemNavigationBarDividerColor: c.line,
            // Android 15 lays a bar of its own over the app's edge, in the
            // colours the app was started with
            systemNavigationBarContrastEnforced: false,
          ),
          child: AppLockGate(child: CallOverPages(child: child ?? const SizedBox.shrink())),
        );
      },
    );
  }
}
