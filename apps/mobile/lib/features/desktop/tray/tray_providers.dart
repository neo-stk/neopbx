import 'dart:async';
import 'dart:io' show Platform;
import 'dart:ui' as ui;

import 'package:dbus/dbus.dart';
import 'package:flutter/foundation.dart' show defaultTargetPlatform;
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';

import '../../../app/providers.dart';
import '../../../app/router.dart';
import '../../../core/logging/app_log.dart';
import '../../../core/phone_systems/phone_system.dart';
import '../../../core/platform/desktop_platform.dart';
import '../../../core/platform/desktop_window.dart';
import '../../../core/platform/windows_registry.dart';
import '../../../design/design.dart';
import '../../../l10n/gen/app_localizations.dart';
import '../../calls/call_providers.dart';
import '../../chat/chat_providers.dart';
import '../../fax/fax_providers.dart';
import '../../push/push_providers.dart';
import '../../recent/recent_providers.dart';
import '../../settings/settings_providers.dart';
import '../../status/status_repository.dart';
import '../../voicemail/voicemail_providers.dart';
import '../desktop_providers.dart';
import '../desktop_settings_section.dart';
import '../fax_printer/printer_controller.dart';
import '../shortcuts/global_shortcuts.dart';
import '../shortcuts/hotkey.dart';
import '../strip/strip_state.dart';
import '../updates/update_providers.dart';
import 'system_tray.dart';
import 'tray_icon.dart';
import 'tray_model.dart';

final systemTrayProvider = Provider<SystemTray>((ref) {
  switch (defaultTargetPlatform) {
    case TargetPlatform.linux:
      final tray = LinuxSystemTray();
      ref.onDispose(() => unawaited(tray.remove()));
      return tray;
    case TargetPlatform.windows:
      return PlatformSystemTray();
    case TargetPlatform.macOS:
      return PlatformSystemTray(template: true);
    default:
      return const NoSystemTray();
  }
});

/// The mark that fits the tray: macOS draws its menu bar icon from the
/// shape; Windows' taskbar is light or dark by the person's setting; on
/// Linux see [linuxTrayTone].
final trayMarkToneProvider = FutureProvider<TrayMarkTone>((ref) async {
  switch (defaultTargetPlatform) {
    case TargetPlatform.macOS:
      return TrayMarkTone.onLight;
    case TargetPlatform.windows:
      try {
        final light = windowsRegistry.readDword(
          RegistryHive.currentUser,
          r'Software\Microsoft\Windows\CurrentVersion\Themes\Personalize',
          'SystemUsesLightTheme',
        );
        return light == 1 ? TrayMarkTone.onLight : TrayMarkTone.onDark;
      } on Object {
        return TrayMarkTone.onDark;
      }
    case TargetPlatform.linux:
      return linuxTrayTone(
        desktop: Platform.environment['XDG_CURRENT_DESKTOP'] ?? '',
        colorScheme: await _portalColorScheme(),
        gtkTheme: await _gtkTheme(),
      );
    default:
      return TrayMarkTone.onDark;
  }
});

/// The Linux panel's tone, as far as the desktop says: GNOME's top bar is
/// dark in light and dark mode alike; elsewhere the panel follows the
/// desktop's colour scheme (the settings portal's color-scheme: 1 dark,
/// 2 light) or, without one, a GTK theme whose name says dark. Light when
/// nothing says otherwise: the default of Xfce, KDE Plasma, Cinnamon and
/// MATE.
TrayMarkTone linuxTrayTone({required String desktop, int? colorScheme, String? gtkTheme}) {
  final names = desktop.toLowerCase().split(':');
  if (names.contains('gnome') || names.contains('unity')) return TrayMarkTone.onDark;
  if (colorScheme == 1) return TrayMarkTone.onDark;
  if (colorScheme == 2) return TrayMarkTone.onLight;
  if (gtkTheme != null && gtkTheme.toLowerCase().contains('dark')) return TrayMarkTone.onDark;
  return TrayMarkTone.onLight;
}

/// The settings portal's color-scheme; null where there is no portal.
Future<int?> _portalColorScheme() async {
  final client = DBusClient.session();
  try {
    final r = await client
        .callMethod(
          destination: 'org.freedesktop.portal.Desktop',
          path: DBusObjectPath('/org/freedesktop/portal/desktop'),
          interface: 'org.freedesktop.portal.Settings',
          name: 'ReadOne',
          values: const [DBusString('org.freedesktop.appearance'), DBusString('color-scheme')],
        )
        .timeout(const Duration(seconds: 2));
    var v = r.values.first;
    while (v is DBusVariant) {
      v = v.value;
    }
    return v is DBusUint32 ? v.value : null;
  } on Object {
    return null;
  } finally {
    await client.close();
  }
}

/// The GTK theme's name from GSettings; null where there is none.
Future<String?> _gtkTheme() async {
  try {
    final r = await runProgram('gsettings', ['get', 'org.gnome.desktop.interface', 'gtk-theme']);
    return r.exitCode == 0 ? r.stdout.trim() : null;
  } on Object {
    return null;
  }
}

/// The keys of the shortcut that shows NeoPBX, for the tray menu; empty
/// while there is none, or the desktop gives apps no shortcuts.
final showShortcutLabelProvider = Provider<String>(
  (ref) => ref.watch(globalShortcutsSupportedProvider).value ?? false
      ? showShortcutLabel(
          ref.watch(hotkeySettingsProvider).value,
          HotkeyWords.of(pushL10n(ref.watch(localeProvider).value)),
        )
      : '',
);

/// Whether the system took the tray icon.
final trayShownProvider = NotifierProvider<TrayShown, bool>(TrayShown.new);

class TrayShown extends Notifier<bool> {
  @override
  bool build() => false;

  // ignore: use_setters_to_change_properties
  void set(bool shown) => state = shown;
}

/// What the tray shows now.
final trayViewProvider = Provider<TrayView>((ref) {
  final l10n = pushL10n(ref.watch(localeProvider).value);
  final systems = ref.watch(phoneSystemsProvider).value;
  final signedIn = systems?.active?.signedIn ?? false;
  return trayView(
    l10n: l10n,
    call: ref.watch(currentCallProvider).value,
    systems: systems ?? PhoneSystems.empty,
    status: signedIn ? ref.watch(myStatusProvider).value : null,
    recent: signedIn ? ref.watch(recentListProvider).value?.items ?? const [] : const [],
    count: signedIn ? _unread(ref) : 0,
    printouts: ref.watch(faxPrinterProvider.select((view) => view.waitingCount)),
    sending: signedIn ? ref.watch(faxSendingProvider) : null,
    showKeys: ref.watch(showShortcutLabelProvider),
    docked: (ref.watch(dockCapabilitiesProvider).value?.docks ?? false)
        ? ref.watch(desktopSettingsProvider).value?.dockToEdge ?? false
        : null,
  );
});

/// Where the tray opens a sheet (the first close, a dock place to pick):
/// the router's navigator.
final trayDialogContextProvider = Provider<BuildContext? Function()>(
  (ref) =>
      () => ref.read(routerProvider).routerDelegate.navigatorKey.currentContext,
);

/// What the first close of the window chose.
enum TrayCloseChoice { keepRunning, quit }

/// The first close: the question, Keep running or Quit. Null when the
/// person dismissed it: the window stays open.
Future<TrayCloseChoice?> showTrayCloseSheet(BuildContext context) {
  final l10n = AppLocalizations.of(context);
  return showNeoSheet<TrayCloseChoice>(
    context: context,
    builder: (sheetContext, bottom) => NeoSheet(
      key: const ValueKey('tray-close'),
      title: l10n.desktopKeepInTray,
      bottom: bottom,
      // The heading says it all: Keep running or Quit.
      body: const SizedBox.shrink(),
      actions: [
        NeoButton(
          key: const ValueKey('tray-close-keep'),
          label: l10n.desktopTrayKeepRunning,
          kind: NeoButtonKind.primary,
          onPressed: () => Navigator.of(sheetContext).pop(TrayCloseChoice.keepRunning),
        ),
        NeoButton(
          key: const ValueKey('tray-close-quit'),
          label: l10n.desktopTrayQuit,
          onPressed: () => Navigator.of(sheetContext).pop(TrayCloseChoice.quit),
        ),
      ],
    ),
  );
}

/// Whether an emergency call is up: Quit then shows it instead, and the
/// person hangs up first.
Future<bool> _staysForEmergency(Ref ref, DesktopWindow window) async {
  final up = ref.read(emergencyUpProvider);
  if (!(ref.read(phoneSystemsProvider).value?.systems.any((s) => up(s.id)) ?? false)) return false;
  await window.show();
  return true;
}

final desktopQuitProvider = Provider<Future<bool> Function()>((ref) {
  Future<bool>? decision;
  Future<bool> decide() async {
    final window = ref.read(desktopWindowProvider);
    // A new start waits for the app's end, but not for a question's answer: that one shows the window
    Future<bool> asking(Future<bool> Function() ask) async {
      await window.setClosing(false);
      final quit = await ask();
      await window.setClosing(true);
      return quit;
    }

    var confirmed = false;
    try {
      if (await _staysForEmergency(ref, window)) return false;
      await window.setClosing(true);
      // A hang-up that waits for the server gets a few seconds; when it
      // still waits, the person decides knowing the other side may still be
      // connected (#2324)
      final hangups = ref.read(waitingHangupsProvider);
      if (hangups.hasPendingHangups &&
          !await hangups.sendWaitingHangups(const Duration(seconds: 5)) &&
          !await asking(() => askAboutWaitingHangup(ref, window))) {
        return false;
      }
      confirmed = await ref
          .read(faxPrinterProvider.notifier)
          .confirmQuit((count) => asking(() => askAboutWaitingPrintouts(ref, window, count)));
      // One dialled while the app was closing. The log is written first: what follows takes no time
      if (confirmed) await appLog?.settle();
      if (confirmed && await _staysForEmergency(ref, window)) {
        confirmed = false;
        await ref.read(faxPrinterProvider.notifier).cancelQuit();
      }
      return confirmed;
    } finally {
      if (!confirmed) {
        decision = null;
        await window.setClosing(false);
      }
    }
  }

  return () => decision ??= decide();
});

/// The uninstaller asks the app to quit (`neopbx.exe --quit`, #2351): it
/// quits as Quit does, and asks nothing. During a call, while a fax is being
/// sent, or while a hang-up has not reached its server after a few seconds,
/// it stays: the uninstaller then removes nothing and says why. True when it
/// quit.
final quitForUninstallProvider = Provider<Future<bool> Function()>(
  (ref) => () async {
    if (ref.read(callStateSourceProvider).current != null || ref.read(faxUploadsProvider) > 0) return false;
    final hangups = ref.read(waitingHangupsProvider);
    if (hangups.hasPendingHangups && !await hangups.sendWaitingHangups(const Duration(seconds: 5))) return false;
    await appLog?.settle();
    if (ref.read(callStateSourceProvider).current != null) return false;
    await ref.read(desktopWindowProvider).quit();
    return true;
  },
);

/// Quit's question when a hang-up has not reached the server: true when the
/// person quits all the same (#2324).
Future<bool> askAboutWaitingHangup(Ref ref, DesktopWindow window) async {
  await window.show();
  final context = ref.read(trayDialogContextProvider)();
  if (context == null || !context.mounted) return true;
  final l10n = AppLocalizations.of(context);
  final quit = await showNeoSheet<bool>(
    context: context,
    builder: (context, bottom) => NeoSheet(
      title: l10n.desktopTrayQuit,
      bottom: bottom,
      body: Text(l10n.desktopQuitHangupWaiting),
      actions: [
        NeoButton(
          label: l10n.desktopTrayKeepRunning,
          kind: NeoButtonKind.primary,
          onPressed: () => Navigator.pop(context, false),
        ),
        NeoButton(label: l10n.desktopTrayQuit, onPressed: () => Navigator.pop(context, true)),
      ],
    ),
  );
  return quit == true;
}

/// Quit's question when printouts wait: true when the person lets them go.
/// Also asked before an update installs.
Future<bool> askAboutWaitingPrintouts(Ref ref, DesktopWindow window, int? count) async {
  if (count != 0) {
    await window.show();
    if (ref.read(stripDockedProvider) && !ref.read(stripProvider).expanded) {
      ref.read(stripProvider.notifier).dial();
      await Future<void>.delayed(const Duration(milliseconds: 400));
    }
    final context = ref.read(trayDialogContextProvider)();
    if (context == null || !context.mounted) return false;
    final l10n = AppLocalizations.of(context);
    final discard = await showNeoSheet<bool>(
      context: context,
      builder: (context, bottom) => NeoSheet(
        title: l10n.desktopTrayQuit,
        bottom: bottom,
        body: Text(switch (count) {
          null => l10n.desktopFaxQuitUnknown,
          1 => l10n.desktopFaxQuitWaitingOne,
          _ => l10n.desktopFaxQuitWaitingOther('$count'),
        }),
        actions: [
          NeoButton(
            label: l10n.desktopFaxQuitBack,
            kind: NeoButtonKind.primary,
            onPressed: () => Navigator.pop(context, false),
          ),
          NeoButton(label: l10n.desktopFaxQuitDiscard, onPressed: () => Navigator.pop(context, true)),
        ],
      ),
    );
    return discard == true;
  }
  return true;
}

Future<void> _quit(Ref ref, DesktopWindow window) async {
  // A waiting update installs as the app quits (never during a call or a fax being sent), asks what
  // Quit asks, and then quits the app itself; one that did not start leaves Quit to quit (P155a (4))
  switch (await ref.read(updatesProvider.notifier).installOnQuit()) {
    case InstallOutcome.started || InstallOutcome.cancelled:
      return;
    case InstallOutcome.notStarted:
      // Quit's question was asked and the fax printer ended with the install's: quit, without asking again
      await appLog?.settle();
      if (await _staysForEmergency(ref, window)) return ref.read(faxPrinterProvider.notifier).cancelQuit();
      await window.quit();
      return;
    case InstallOutcome.notNow || InstallOutcome.refused || InstallOutcome.opened:
      break;
  }
  if (!await ref.read(desktopQuitProvider)()) return;
  await window.quit();
}

/// The window was closed while the tray is there. The first time the app
/// says in one sentence that it keeps running so calls still ring, and the
/// person's answer becomes the setting; after that the setting decides
/// (P87: keep running, on by default).
Future<void> _closeWindow(Ref ref, DesktopWindow window) async {
  // Without the tray a close quits: Quit's questions first, for waiting
  // printouts and for a hang-up that has not reached its server (#2324)
  if (!ref.read(trayShownProvider) &&
      (ref.read(faxPrinterProvider).mayHavePrintouts || ref.read(waitingHangupsProvider).hasPendingHangups)) {
    return _quit(ref, window);
  }
  final prefs = ref.read(preferencesProvider);
  final controller = ref.read(desktopSettingsProvider.notifier);
  if (await prefs.getString(trayCloseToldKey) != 'true') {
    // Closed from the panel while minimized: the question needs the window
    if (defaultTargetPlatform == TargetPlatform.linux && !await window.visible()) await window.show();
    // A docked strip (closed with Alt+F4 or the like) opens its column
    // first: the question needs the room.
    if (ref.read(stripDockedProvider) && !ref.read(stripProvider).expanded) {
      ref.read(stripProvider.notifier).dial();
      await Future<void>.delayed(const Duration(milliseconds: 400));
    }
    final context = ref.read(trayDialogContextProvider)();
    if (context == null || !context.mounted) {
      await window.hide();
      return;
    }
    final choice = await showTrayCloseSheet(context);
    if (choice == null) return;
    await prefs.setString(trayCloseToldKey, 'true');
    await controller.setKeepInTray(choice == TrayCloseChoice.keepRunning);
    // Linux draws no frames of a hidden window: the question slides out
    // first, or it would still be there when the window comes back
    if (defaultTargetPlatform == TargetPlatform.linux) await Future<void>.delayed(const Duration(milliseconds: 300));
  }
  final keep = (await ref.read(desktopSettingsProvider.future)).keepInTray;
  await (keep ? window.hide() : _quit(ref, window));
}

int _unread(Ref ref) {
  final int missed = ref.watch(missedCallsCountProvider);
  final int voicemail = ref.watch(voicemailUnreadCountProvider);
  final int chat = ref.watch(chatUnreadCountProvider);
  return missed + voicemail + chat;
}

/// When a tray icon Windows refused is tried again.
const trayAgain = Duration(seconds: 3);

/// So long after a start at sign-in the window still goes to the tray that was
/// not there before; later somebody may be working in it.
const _hideAtStart = Duration(seconds: 30);

/// Keeps the tray up to date, blinks the lamp while a call rings, and does
/// what the person picks in its menu. While the tray is there, closing the
/// window hides it; a start at sign-in goes straight to the tray.
final trayProvider = Provider<void>((ref) {
  if (!isDesktopPlatform) return;
  final tray = ref.watch(systemTrayProvider);
  final window = ref.watch(desktopWindowProvider);
  final icons = <(TrayLook, int, bool), TrayIconImage>{};
  ui.Image? mark;
  var lampOn = true;
  var shown = false;
  var startChecked = false;
  final started = Stopwatch()..start();
  var disposed = false;
  Future<void> pending = Future.value();
  Timer? blink;
  var refused = false;
  Timer? again;

  // Without the tray a close must go through Dart while printouts or a
  // hang-up wait: Quit asks about them (#2324)
  bool closeNeedsAsking() =>
      ref.read(faxPrinterProvider).mayHavePrintouts || ref.read(waitingHangupsProvider).hasPendingHangups;

  Future<void> push() async {
    final view = ref.read(trayViewProvider);
    mark ??= await loadTrayMark(await ref.read(trayMarkToneProvider.future));
    final key = (view.look, view.count, lampOn);
    final icon = icons[key] ??= await renderTrayIcon(
      mark: mark!,
      look: view.look,
      count: view.count,
      lampOn: lampOn,
      shapeOnly: defaultTargetPlatform == TargetPlatform.macOS,
    );
    if (disposed) return;
    final ok = await tray.set(icon: icon, tooltip: view.tooltip, menu: view.menu);
    refused = !ok;
    if (ok == shown) return;
    shown = ok;
    ref.read(trayShownProvider.notifier).set(ok);
    await window.setCloseToTray(ok || closeNeedsAsking());
    if (ok && !startChecked) {
      startChecked = true;
      if (started.elapsed < _hideAtStart && await ref.read(desktopLinksProvider).startedHidden()) await window.hide();
    }
  }

  void schedule() {
    if (disposed) return;
    pending = pending.then((_) => push()).catchError((Object _) {});
    // Windows refuses an icon while its taskbar is busy or not there yet, as after signing in
    pending = pending.then((_) {
      if (disposed || !refused || defaultTargetPlatform != TargetPlatform.windows) return;
      again ??= Timer(trayAgain, () {
        again = null;
        schedule();
      });
    });
  }

  void ringing(bool on) {
    if (on && blink == null) {
      blink = Timer.periodic(const Duration(milliseconds: 600), (_) {
        lampOn = !lampOn;
        schedule();
      });
    } else if (!on && blink != null) {
      blink!.cancel();
      blink = null;
      lampOn = true;
    }
  }

  ref.listen<TrayView>(trayViewProvider, (prev, next) {
    ringing(next.look == TrayLook.ringing);
    schedule();
  }, fireImmediately: true);

  ref.listen(faxPrinterProvider.select((view) => view.mayHavePrintouts), (_, pending) {
    if (!shown) unawaited(window.setCloseToTray(closeNeedsAsking()));
  });
  final hangups = ref.read(waitingHangupsProvider).pendingChanges.listen((_) {
    if (!shown) unawaited(window.setCloseToTray(closeNeedsAsking()));
  });

  final clicks = tray.clicks.listen((id) {
    final strip = ref.read(stripProvider.notifier);
    if (id == SystemTray.activate || id == TrayAction.show) {
      unawaited(window.show());
      strip.dial();
    } else if (id == TrayAction.settings) {
      unawaited(window.show());
      strip.show(StripSection.settings);
    } else if (id == TrayAction.quit) {
      unawaited(_quit(ref, window));
    } else if (id == TrayAction.dock) {
      unawaited(() async {
        final settings = ref.read(desktopSettingsProvider.notifier);
        if ((await ref.read(desktopSettingsProvider.future)).dockToEdge) {
          await settings.setDock(false);
          return;
        }
        // Where the window's screen has no free side edge, the sheet asks
        // for screen and edge; the window comes up for it.
        await window.show();
        final context = ref.read(trayDialogContextProvider)();
        if (context == null || !context.mounted) return;
        await turnOnDocking(context, window: window, controller: settings);
      }());
    } else if (id.startsWith(TrayAction.systemPrefix)) {
      unawaited(ref.read(phoneSystemsProvider.notifier).setActive(id.substring(TrayAction.systemPrefix.length)));
    } else if (id.startsWith(TrayAction.statusPrefix)) {
      unawaited(ref.read(myStatusProvider.notifier).set(id.substring(TrayAction.statusPrefix.length)));
    } else if (id.startsWith(TrayAction.faxPrefix)) {
      unawaited(window.show());
      strip.show(StripSection.fax);
      ref.read(routerProvider).go('/fax/${Uri.encodeComponent(id.substring(TrayAction.faxPrefix.length))}');
    } else if (id.startsWith(TrayAction.callPrefix)) {
      unawaited(ref.read(callStarterProvider).call(id.substring(TrayAction.callPrefix.length)));
    }
  });

  // One close at a time: another while the question is open asks nothing more
  var closing = false;
  final closes = window.closeRequests.listen((_) async {
    if (closing) return;
    closing = true;
    try {
      await _closeWindow(ref, window);
    } finally {
      closing = false;
    }
  });

  ref.onDispose(() {
    again?.cancel();
    disposed = true;
    blink?.cancel();
    unawaited(clicks.cancel());
    unawaited(closes.cancel());
    unawaited(hangups.cancel());
    mark?.dispose();
    unawaited(tray.remove());
  });
});
