import 'dart:async';
import 'dart:ui' as ui;

import 'package:flutter/foundation.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../../app/providers.dart';
import '../../../core/phone_systems/phone_system.dart';
import '../../../core/platform/desktop_platform.dart';
import '../../calls/call_providers.dart';
import '../../chat/chat_providers.dart';
import '../../push/push_providers.dart';
import '../../recent/recent_providers.dart';
import '../../settings/settings_providers.dart';
import '../../status/status_repository.dart';
import '../../voicemail/voicemail_providers.dart';
import '../desktop_providers.dart';
import '../shortcuts/global_shortcuts.dart';
import '../strip/strip_state.dart';
import '../system_do_not_disturb.dart';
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
/// shape; Windows' taskbar is light or dark by the person's setting; Linux
/// panels are dark on GNOME and KDE Plasma by default.
final trayMarkToneProvider = FutureProvider<TrayMarkTone>((ref) async {
  switch (defaultTargetPlatform) {
    case TargetPlatform.macOS:
      return TrayMarkTone.onLight;
    case TargetPlatform.windows:
      try {
        final r = await runProgram('reg', [
          'query',
          r'HKCU\Software\Microsoft\Windows\CurrentVersion\Themes\Personalize',
          '/v',
          'SystemUsesLightTheme',
        ]);
        return SystemDoNotDisturb.regDword(r.stdout, 'SystemUsesLightTheme') == 1
            ? TrayMarkTone.onLight
            : TrayMarkTone.onDark;
      } on Object {
        return TrayMarkTone.onDark;
      }
    default:
      return TrayMarkTone.onDark;
  }
});

/// The keys of the shortcut that shows NeoPBX, for the tray menu; empty
/// while there is none, or the desktop gives apps no shortcuts.
final showShortcutLabelProvider = Provider<String>(
  (ref) => ref.watch(globalShortcutsSupportedProvider).value ?? false
      ? showShortcutLabel(ref.watch(hotkeySettingsProvider).value)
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
    showKeys: ref.watch(showShortcutLabelProvider),
  );
});

int _unread(Ref ref) {
  final int missed = ref.watch(missedCallsCountProvider);
  final int voicemail = ref.watch(voicemailUnreadCountProvider);
  final int chat = ref.watch(chatUnreadCountProvider);
  return missed + voicemail + chat;
}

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
  var disposed = false;
  Future<void> pending = Future.value();
  Timer? blink;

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
    if (ok == shown) return;
    shown = ok;
    ref.read(trayShownProvider.notifier).set(ok);
    await window.setCloseToTray(ok);
    if (ok && !startChecked) {
      startChecked = true;
      if (await ref.read(desktopLinksProvider).startedHidden()) await window.hide();
    }
  }

  void schedule() {
    if (disposed) return;
    pending = pending.then((_) => push()).catchError((Object _) {});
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

  final clicks = tray.clicks.listen((id) {
    final strip = ref.read(stripProvider.notifier);
    if (id == SystemTray.activate || id == TrayAction.show) {
      unawaited(window.show());
      strip.dial();
    } else if (id == TrayAction.settings) {
      unawaited(window.show());
      strip.show(StripSection.settings);
    } else if (id == TrayAction.quit) {
      // A waiting update installs as the app quits (never during a call).
      unawaited(ref.read(updatesProvider.notifier).installNow().whenComplete(window.quit));
    } else if (id.startsWith(TrayAction.systemPrefix)) {
      unawaited(ref.read(phoneSystemsProvider.notifier).setActive(id.substring(TrayAction.systemPrefix.length)));
    } else if (id.startsWith(TrayAction.statusPrefix)) {
      unawaited(ref.read(myStatusProvider.notifier).set(id.substring(TrayAction.statusPrefix.length)));
    } else if (id.startsWith(TrayAction.callPrefix)) {
      unawaited(ref.read(callStarterProvider).call(id.substring(TrayAction.callPrefix.length)));
    }
  });

  ref.onDispose(() {
    disposed = true;
    blink?.cancel();
    unawaited(clicks.cancel());
    mark?.dispose();
    unawaited(tray.remove());
  });
});
