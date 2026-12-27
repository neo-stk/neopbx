import 'dart:async';
import 'dart:convert';

import 'package:flutter/foundation.dart';
import 'package:flutter/painting.dart' show Rect;
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../app/providers.dart';
import '../../core/platform/desktop_links.dart';
import '../../core/platform/desktop_platform.dart';
import '../../core/platform/desktop_window.dart';
import 'badge.dart';
import 'call_notifications.dart';
import 'call_page.dart';
import 'desktop_browser_sign_in.dart';
import 'desktop_integration.dart';
import 'headset/headset_buttons.dart';
import 'keep_awake.dart';
import 'policy.dart';
import 'shortcuts/global_shortcuts.dart';
import 'strip/strip_state.dart';
import 'tray/tray_providers.dart';
import 'updates/update_providers.dart';
import 'window/start_in_tray.dart';
import 'window/window_place.dart';

/// Starting with the computer and taking links, per system.
final desktopIntegrationProvider = Provider<DesktopIntegration>((ref) => DesktopIntegration());

/// The links the system hands the app; none on a phone.
final desktopLinksProvider = Provider<DesktopLinks>((ref) {
  if (!isDesktopPlatform) return const NoDesktopLinks();
  final links = PlatformDesktopLinks();
  ref.onDispose(links.dispose);
  return links;
});

/// The identity provider's sign-in in the default browser; its way back
/// comes through [desktopLinksProvider].
final desktopBrowserSignInProvider = Provider<DesktopBrowserSignIn>((ref) => DesktopBrowserSignIn());

/// The desktop's own settings.
@immutable
class DesktopSettings {
  const DesktopSettings({
    this.openPhoneLinks = true,
    this.faxPrinter = true,
    this.faxBackground = true,
    this.faxAtSignIn = true,
    this.faxPreviewReady = true,
    this.paperPrinters = const {},
    this.startAtSignIn = false,
    this.edge = DockEdge.right,
    this.askBeforeStripCall = false,
    this.columnWidth = StripSize.column,
    this.dockToEdge = false,
    this.dockScreen,
    this.keepInTray = true,
    this.updatesInstall = true,
  });

  /// tel:, callto: and sip: links from other programs come to NeoPBX.
  final bool openPhoneLinks;
  final bool faxPrinter;

  /// The fax printer runs from the computer's sign-in and opens the app
  /// when something is printed while it is closed (P94: on by default).
  final bool faxBackground;

  /// Whether the person uses the fax printer: switched it on themselves,
  /// printed to it, or their administrator set it. On Windows the program
  /// starts at sign-in only then, never by itself after a first sign-in to a
  /// phone system; elsewhere always true.
  final bool faxAtSignIn;

  /// Whether the fax printer program runs from the computer's sign-in.
  bool get faxRunsAtSignIn => faxBackground && faxAtSignIn;

  /// Windows: the fax printer keeps a PDF renderer loaded for the next print, so its first page shows sooner;
  /// it holds about 100 MB while the printer runs (on by default).
  final bool faxPreviewReady;

  /// The phone systems, each with the account there (PaperServer.key), whose faxes this computer's printers
  /// print. Another one, or another person who signs in, offers nothing until they turn it on themselves.
  final Set<String> paperPrinters;

  /// The app starts hidden when the person signs in to the computer.
  final bool startAtSignIn;

  /// The screen edge the strip sits on.
  final DockEdge edge;

  /// A click on a favourite in the strip asks before it calls.
  final bool askBeforeStripCall;

  /// The open column's width; wider than [StripSize.split] it splits.
  final int columnWidth;

  /// The strip docks to a screen edge instead of being a window (P87: off
  /// by default).
  final bool dockToEdge;

  /// The screen it docks on, by its bounds; null: the window's screen.
  final Rect? dockScreen;

  /// Closing the window keeps the app running in the tray, so calls still
  /// ring (P87: on by default). Off, closing the window quits.
  final bool keepInTray;

  /// A waiting update installs by itself while nobody uses the app (#3228:
  /// on by default). Off, it installs when the person quits.
  final bool updatesInstall;

  DesktopSettings copyWith({
    bool? openPhoneLinks,
    bool? faxPrinter,
    bool? faxBackground,
    bool? faxAtSignIn,
    bool? faxPreviewReady,
    Set<String>? paperPrinters,
    bool? startAtSignIn,
    DockEdge? edge,
    bool? askBeforeStripCall,
    int? columnWidth,
    bool? dockToEdge,
    Rect? dockScreen,
    bool? keepInTray,
    bool? updatesInstall,
  }) => DesktopSettings(
    openPhoneLinks: openPhoneLinks ?? this.openPhoneLinks,
    faxPrinter: faxPrinter ?? this.faxPrinter,
    faxBackground: faxBackground ?? this.faxBackground,
    faxAtSignIn: faxAtSignIn ?? this.faxAtSignIn,
    faxPreviewReady: faxPreviewReady ?? this.faxPreviewReady,
    paperPrinters: paperPrinters ?? this.paperPrinters,
    startAtSignIn: startAtSignIn ?? this.startAtSignIn,
    edge: edge ?? this.edge,
    askBeforeStripCall: askBeforeStripCall ?? this.askBeforeStripCall,
    columnWidth: columnWidth ?? this.columnWidth,
    dockToEdge: dockToEdge ?? this.dockToEdge,
    dockScreen: dockScreen ?? this.dockScreen,
    keepInTray: keepInTray ?? this.keepInTray,
    updatesInstall: updatesInstall ?? this.updatesInstall,
  );
}

const _openLinksKey = 'desktop.open_phone_links';
const _faxPrinterKey = 'desktop.fax_printer';
const _faxBackgroundKey = 'desktop.fax_background';
const _faxUsedKey = 'desktop.fax_used';
const _faxPreviewReadyKey = 'desktop.fax_preview_ready';
const _paperPrintersKey = 'desktop.paper_printers';
const _edgeKey = 'desktop.strip_edge';
const _askKey = 'desktop.strip_ask_before_call';
const _widthKey = 'desktop.column_width';
const _dockKey = 'desktop.dock';
const _dockScreenKey = 'desktop.dock_screen';
const _keepInTrayKey = 'desktop.keep_in_tray';
const _updatesInstallKey = 'desktop.updates_install';

/// The person's own start at sign-in from before a policy fixed it, put
/// back when the policy goes.
const autostartBeforePolicyKey = 'desktop.autostart_before_policy';

/// Set once the person was told at their first close that the app keeps
/// running in the tray.
const trayCloseToldKey = 'desktop.tray_close_told';

String _rectText(Rect r) => '${r.left.round()},${r.top.round()},${r.right.round()},${r.bottom.round()}';

Rect? _rectFrom(String? text) {
  final v = text?.split(',').map(double.tryParse).toList();
  if (v == null || v.length != 4 || v.contains(null)) return null;
  return Rect.fromLTRB(v[0]!, v[1]!, v[2]!, v[3]!);
}

final desktopSettingsProvider = AsyncNotifierProvider<DesktopSettingsController, DesktopSettings>(
  DesktopSettingsController.new,
);

class DesktopSettingsController extends AsyncNotifier<DesktopSettings> {
  @override
  Future<DesktopSettings> build() async {
    final prefs = ref.watch(preferencesProvider);
    final integration = ref.watch(desktopIntegrationProvider);
    final open = await prefs.getString(_openLinksKey) != 'false';
    final faxPrinter = await prefs.getString(_faxPrinterKey) != 'false';
    final faxBackground = await prefs.getString(_faxBackgroundKey) != 'false';
    final faxPreviewReady = await prefs.getString(_faxPreviewReadyKey) != 'false';
    final paperPrinters = {...LineSplitter.split(await prefs.getString(_paperPrintersKey) ?? '')}..remove('');
    // Somebody who comes from 1.0.0 has the entry already and keeps it
    final faxUsed =
        defaultTargetPlatform != TargetPlatform.windows ||
        await prefs.getString(_faxUsedKey) == 'true' ||
        integration.faxAutostartEnabled();
    final edge = await prefs.getString(_edgeKey) == 'left' ? DockEdge.left : DockEdge.right;
    final ask = await prefs.getString(_askKey) == 'true';
    final dock = await prefs.getString(_dockKey) == 'true';
    final dockScreen = _rectFrom(await prefs.getString(_dockScreenKey));
    final keepInTray = await prefs.getString(_keepInTrayKey) != 'false';
    final updatesInstall = await prefs.getString(_updatesInstallKey) != 'false';
    final width = (int.tryParse(await prefs.getString(_widthKey) ?? '') ?? StripSize.column).clamp(
      StripSize.column,
      1600,
    );
    var start = false;
    var known = true;
    try {
      start = await integration.autostartEnabled();
    } on Object {
      // The system did not answer: shown as off, and not taken for a choice.
      known = false;
    }
    // What the administrator fixed wins, and the system follows it. The
    // person's own choice is kept and comes back with the policy gone. The
    // settings do not wait for the policy file (the window draws first):
    // they are built again when it has been looked at, and nothing is put
    // back before that.
    final looked = ref.watch(desktopPolicyProvider);
    final policy = looked.value ?? DesktopPolicy.none;
    final fixedStart = policy.startAtSignIn;
    final before = looked.hasValue ? await prefs.getString(autostartBeforePolicyKey) : null;
    if (!looked.hasValue) {
      // Not looked at yet.
    } else if (fixedStart != null) {
      if (before == null) await prefs.setString(autostartBeforePolicyKey, known ? '$start' : 'unknown');
      if (fixedStart != start) {
        try {
          await integration.setAutostart(fixedStart);
          start = fixedStart;
        } on Object {
          // Shown as the system has it.
        }
      }
    } else if (before == 'unknown') {
      await prefs.remove(autostartBeforePolicyKey);
    } else if (before != null) {
      final wanted = before == 'true';
      try {
        if (wanted != start) await integration.setAutostart(wanted);
        start = await integration.autostartEnabled();
        // Kept until the system says it is back: tried again at the next
        // start otherwise.
        if (start == wanted) await prefs.remove(autostartBeforePolicyKey);
      } on Object {
        // Kept: tried again at the next start.
      }
    }
    return DesktopSettings(
      openPhoneLinks: policy.openPhoneLinks ?? open,
      faxPrinter: policy.faxPrinter ?? faxPrinter,
      faxBackground: faxBackground,
      faxAtSignIn: faxUsed || policy.faxPrinter == true,
      faxPreviewReady: faxPreviewReady,
      paperPrinters: paperPrinters,
      startAtSignIn: start,
      edge: edge,
      askBeforeStripCall: ask,
      columnWidth: width,
      dockToEdge: dock,
      dockScreen: dockScreen,
      keepInTray: keepInTray,
      updatesInstall: policy.updatesInstall ?? updatesInstall,
    );
  }

  /// Docks the strip to [edge] of [screen] (bounds), or gives the window
  /// back where it was.
  Future<void> setDock(bool on, {DockEdge? edge, Rect? screen}) async {
    final current = await future;
    final prefs = ref.read(preferencesProvider);
    if (on && !current.dockToEdge) {
      // The window's place to come back to, before the strip moves it.
      final window = ref.read(desktopWindowProvider);
      final frame = await window.frame();
      final screens = await window.screens();
      if (frame != null && screens.isNotEmpty) await prefs.setString(windowPlaceKey(screens), rectText(frame));
    }
    await prefs.setString(_dockKey, on ? 'true' : 'false');
    if (edge != null) await prefs.setString(_edgeKey, edge.name);
    if (screen != null) await prefs.setString(_dockScreenKey, _rectText(screen));
    // The strip's window writes the dock into the log as it happens
    // (stripWindowProvider): one record, not one from here as well.
    state = AsyncData(current.copyWith(dockToEdge: on, edge: edge, dockScreen: screen));
  }

  /// Takes the app's links, and phone links as the setting says. The app
  /// does it at every start of a release build, so a moved or updated app
  /// keeps its links.
  Future<void> registerLinks() async {
    final s = await future;
    await ref.read(desktopIntegrationProvider).registerLinks(phoneLinks: s.openPhoneLinks);
  }

  Future<void> setOpenPhoneLinks(bool on) async {
    if ((await ref.read(desktopPolicyProvider.future)).openPhoneLinks != null) return;
    final current = await future;
    await ref.read(preferencesProvider).setString(_openLinksKey, on ? 'true' : 'false');
    state = AsyncData(current.copyWith(openPhoneLinks: on));
    try {
      await ref.read(desktopIntegrationProvider).registerLinks(phoneLinks: on);
    } on Object {
      // Kept as set; the next start tries again.
    }
  }

  Future<void> setUpdatesInstall(bool on) async {
    if ((await ref.read(desktopPolicyProvider.future)).updatesInstall != null) return;
    final current = await future;
    await ref.read(preferencesProvider).setString(_updatesInstallKey, '$on');
    state = AsyncData(current.copyWith(updatesInstall: on));
  }

  Future<void> setFaxPrinter(bool on) async {
    if ((await ref.read(desktopPolicyProvider.future)).faxPrinter != null) return;
    final current = await future;
    await ref.read(preferencesProvider).setString(_faxPrinterKey, '$on');
    if (on) await ref.read(preferencesProvider).setString(_faxUsedKey, 'true');
    state = AsyncData(current.copyWith(faxPrinter: on, faxAtSignIn: on ? true : null));
  }

  /// The person printed to the fax printer: from now on it is there from
  /// their sign-in, also while the app is closed. True the first time.
  Future<bool> faxPrinterUsed() async {
    final current = await future;
    if (current.faxAtSignIn) return false;
    await ref.read(preferencesProvider).setString(_faxUsedKey, 'true');
    state = AsyncData((state.value ?? current).copyWith(faxAtSignIn: true));
    return true;
  }

  Future<void> setFaxBackground(bool on) async {
    final current = await future;
    await ref.read(preferencesProvider).setString(_faxBackgroundKey, '$on');
    if (on) await ref.read(preferencesProvider).setString(_faxUsedKey, 'true');
    state = AsyncData(current.copyWith(faxBackground: on, faxAtSignIn: on ? true : null));
  }

  Future<void> setFaxPreviewReady(bool on) async {
    final current = await future;
    await ref.read(preferencesProvider).setString(_faxPreviewReadyKey, '$on');
    state = AsyncData(current.copyWith(faxPreviewReady: on));
  }

  Future<void> setPaperPrinters(String key, {required bool on}) async {
    final current = await future;
    final next = {...current.paperPrinters}..remove(key);
    if (on) next.add(key);
    await ref.read(preferencesProvider).setString(_paperPrintersKey, next.join('\n'));
    state = AsyncData(current.copyWith(paperPrinters: next));
  }

  Future<void> setEdge(DockEdge edge) async {
    final current = await future;
    await ref.read(preferencesProvider).setString(_edgeKey, edge.name);
    state = AsyncData(current.copyWith(edge: edge));
  }

  Future<void> setKeepInTray(bool on) async {
    final current = await future;
    await ref.read(preferencesProvider).setString(_keepInTrayKey, on ? 'true' : 'false');
    state = AsyncData(current.copyWith(keepInTray: on));
  }

  Future<void> setAskBeforeStripCall(bool on) async {
    final current = await future;
    await ref.read(preferencesProvider).setString(_askKey, on ? 'true' : 'false');
    state = AsyncData(current.copyWith(askBeforeStripCall: on));
  }

  /// The column's width after the person dragged its edge.
  Future<void> setColumnWidth(int width) async {
    final current = await future;
    final w = width.clamp(StripSize.column, 1600);
    await ref.read(preferencesProvider).setString(_widthKey, '$w');
    state = AsyncData(current.copyWith(columnWidth: w));
  }

  Future<void> setStartAtSignIn(bool on) async {
    if ((await ref.read(desktopPolicyProvider.future)).startAtSignIn != null) return;
    final current = await future;
    try {
      await ref.read(desktopIntegrationProvider).setAutostart(on);
      state = AsyncData(current.copyWith(startAtSignIn: on));
    } on Object {
      state = AsyncData(current.copyWith(startAtSignIn: await ref.read(desktopIntegrationProvider).autostartEnabled()));
    }
  }
}

/// Starts the desktop's links at the app's start: in a release build the
/// app takes its schemes. Debug builds leave the system's handlers alone.
void startDesktopIntegration(ProviderContainer container) {
  if (!isDesktopPlatform) return;
  // Listened, not read: the notifications follow every call.
  container.listen(callNotificationsProvider, (_, _) {});
  // Listened, not read: the window's place is kept while the app runs.
  container.listen(windowKeeperProvider, (_, _) {});
  container.listen(unopenedInTrayProvider, (_, _) {});
  container.listen(trayProvider, (_, _) {});
  container.listen(shortcutsProvider, (_, _) {});
  container.listen(headsetProvider, (_, _) {});
  container.listen(incomingPopupProvider, (_, _) {});
  container.listen(badgeProvider, (_, _) {});
  container.listen(callPageProvider, (_, _) {});
  container.listen(keepAwakeWhileCallingProvider, (_, _) {});
  container.listen(updatesProvider, (_, _) {});
  if (!kReleaseMode) return;
  unawaited(container.read(desktopSettingsProvider.notifier).registerLinks().catchError((Object _) {}));
}
