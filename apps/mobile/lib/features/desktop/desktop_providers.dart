import 'dart:async';

import 'package:flutter/foundation.dart';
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
import 'keep_awake.dart';
import 'policy.dart';
import 'shortcuts/global_shortcuts.dart';
import 'strip/strip_state.dart';
import 'tray/tray_providers.dart';
import 'updates/update_providers.dart';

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
    this.startAtSignIn = false,
    this.edge = DockEdge.right,
    this.askBeforeStripCall = false,
    this.columnWidth = StripSize.column,
  });

  /// tel:, callto: and sip: links from other programs come to NeoPBX.
  final bool openPhoneLinks;

  /// The app starts hidden when the person signs in to the computer.
  final bool startAtSignIn;

  /// The screen edge the strip sits on.
  final DockEdge edge;

  /// A click on a favourite in the strip asks before it calls.
  final bool askBeforeStripCall;

  /// The open column's width; wider than [StripSize.split] it splits.
  final int columnWidth;

  DesktopSettings copyWith({
    bool? openPhoneLinks,
    bool? startAtSignIn,
    DockEdge? edge,
    bool? askBeforeStripCall,
    int? columnWidth,
  }) => DesktopSettings(
    openPhoneLinks: openPhoneLinks ?? this.openPhoneLinks,
    startAtSignIn: startAtSignIn ?? this.startAtSignIn,
    edge: edge ?? this.edge,
    askBeforeStripCall: askBeforeStripCall ?? this.askBeforeStripCall,
    columnWidth: columnWidth ?? this.columnWidth,
  );
}

const _openLinksKey = 'desktop.open_phone_links';
const _edgeKey = 'desktop.strip_edge';
const _askKey = 'desktop.strip_ask_before_call';
const _widthKey = 'desktop.column_width';

final desktopSettingsProvider = AsyncNotifierProvider<DesktopSettingsController, DesktopSettings>(
  DesktopSettingsController.new,
);

class DesktopSettingsController extends AsyncNotifier<DesktopSettings> {
  @override
  Future<DesktopSettings> build() async {
    final prefs = ref.watch(preferencesProvider);
    final integration = ref.watch(desktopIntegrationProvider);
    final open = await prefs.getString(_openLinksKey) != 'false';
    final edge = await prefs.getString(_edgeKey) == 'left' ? DockEdge.left : DockEdge.right;
    final ask = await prefs.getString(_askKey) == 'true';
    final width = (int.tryParse(await prefs.getString(_widthKey) ?? '') ?? StripSize.column).clamp(
      StripSize.column,
      1600,
    );
    var start = false;
    try {
      start = await integration.autostartEnabled();
    } on Object {
      // The system did not answer: shown as off.
    }
    // What the administrator fixed wins, and the system follows it.
    final policy = await ref.watch(desktopPolicyProvider.future);
    final fixedStart = policy.startAtSignIn;
    if (fixedStart != null && fixedStart != start) {
      try {
        await integration.setAutostart(fixedStart);
        start = fixedStart;
      } on Object {
        // Shown as the system has it.
      }
    }
    return DesktopSettings(
      openPhoneLinks: policy.openPhoneLinks ?? open,
      startAtSignIn: start,
      edge: edge,
      askBeforeStripCall: ask,
      columnWidth: width,
    );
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

  Future<void> setEdge(DockEdge edge) async {
    final current = await future;
    await ref.read(preferencesProvider).setString(_edgeKey, edge.name);
    state = AsyncData(current.copyWith(edge: edge));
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
  container.listen(trayProvider, (_, _) {});
  container.listen(shortcutsProvider, (_, _) {});
  container.listen(badgeProvider, (_, _) {});
  container.listen(incomingPopupProvider, (_, _) {});
  container.listen(updatesProvider, (_, _) {});
  container.listen(callPageProvider, (_, _) {});
  container.listen(keepAwakeWhileCallingProvider, (_, _) {});
  if (!kReleaseMode) return;
  unawaited(container.read(desktopSettingsProvider.notifier).registerLinks().catchError((Object _) {}));
}
