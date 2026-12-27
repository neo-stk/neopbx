import 'dart:async';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:material_ui/material_ui.dart';

import '../../app/providers.dart';
import '../../core/api/app_session.dart';
import '../../core/api/certificate_problem.dart';
import '../../core/phone_systems/phone_system.dart';
import '../../core/platform/managed_authorities.dart';
import '../../design/design.dart';
import '../../l10n/l10n.dart';
import '../calls/call_overlay.dart';
import '../calls/call_providers.dart';
import '../calls/call_screens.dart';
import '../calls/call_service.dart';
import '../chat/chat_providers.dart';
import '../chat/chat_screen.dart';
import '../dialpad/dial_screen.dart';
import '../fax/fax_notifications.dart';
import '../fax/fax_providers.dart';
import '../fax/fax_shell.dart';
import '../recent/recent_providers.dart';
import '../status/status_view.dart';
import '../updates/update_widgets.dart';
import '../voicemail/voicemail_providers.dart';

/// The tabs in their order; the router's branches follow it.
enum HomeTab {
  team('/team'),
  contacts('/contacts'),
  dial('/dial'),
  recent('/recent'),
  chat('/chat'),
  voicemail('/voicemail'),

  /// Fax: on a phone behind the Voicemail tab's switch (the bar keeps the
  /// six tabs of P67), elsewhere an entry of its own.
  fax('/fax');

  const HomeTab(this.path);

  final String path;
}

const _tabletTabs = [HomeTab.team, HomeTab.contacts, HomeTab.recent, HomeTab.chat, HomeTab.voicemail];

/// The tablet's list tabs: Fax next to Voicemail when the account has fax.
List<HomeTab> tabletTabs({required bool fax}) => [..._tabletTabs, if (fax) HomeTab.fax];

/// While a call is up the person can look at the tabs; the call then sits
/// in the "Back to the call" strip.
final callBrowsingProvider = NotifierProvider<CallBrowsing, bool>(CallBrowsing.new);

class CallBrowsing extends Notifier<bool> {
  @override
  bool build() {
    // A new call always comes to the front.
    ref.listen(currentCallProvider.select((c) => c.value == null), (_, noCall) {
      if (noCall) state = false;
    });
    return false;
  }

  void set(bool browsing) => state = browsing;
}

/// The app's frame: the top bar, the current tab or the call, and the tab
/// bar. On a tablet two columns: the dial pad on the start side and the
/// tabs on the end side; a call takes the end column.
class HomeShell extends ConsumerWidget {
  const HomeShell({required this.shell, super.key});

  final StatefulNavigationShell shell;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = context.l10n;
    final layout = NeoLayout.of(context);
    final call = ref.watch(currentCallProvider).value;
    final elsewhere = ref.watch(elsewhereCallProvider).value;
    final browsing = ref.watch(callBrowsingProvider);
    final source = ref.watch(callStateSourceProvider);
    final showCall = call != null && !browsing;
    final chatUnread = ref.watch(chatUnreadCountProvider);
    final chatSemantic = chatUnread > 0 ? l10n.chatTabUnread('$chatUnread', l10n.tabsChat) : l10n.tabsChat;
    final missedCount = ref.watch(missedCallsCountProvider);
    final recentSemantic = missedCount > 0 ? l10n.tabsRecentCount('$missedCount') : l10n.tabsRecent;
    final voicemailUnread = ref.watch(voicemailUnreadCountProvider);
    final hasFax = ref.watch(faxAvailableProvider);
    ref.watch(faxEndNotifierProvider);
    ref.watch(faxProgressNotifierProvider);
    final faxUnread = hasFax ? ref.watch(faxUnreadCountProvider) : 0;
    final voicemailSemantic = voicemailUnread > 0 ? l10n.voicemailTabNewLabel('$voicemailUnread') : l10n.tabsVoicemail;
    // On a phone the Voicemail tab holds both, with one count.
    final messagesUnread = voicemailUnread + faxUnread;
    final messagesSemantic = !hasFax
        ? voicemailSemantic
        : (messagesUnread > 0 ? l10n.faxTabNew('$messagesUnread') : '${l10n.tabsVoicemail}, ${l10n.tabsFax}');
    final onMessages =
        shell.currentIndex == HomeTab.voicemail.index || (hasFax && shell.currentIndex == HomeTab.fax.index);

    void goTab(int index) {
      if (call != null) ref.read(callBrowsingProvider.notifier).set(true);
      if (index == HomeTab.recent.index) {
        unawaited(ref.read(missedCallsSeenProvider.notifier).markSeen());
      }
      // The Voicemail tab of a phone opens the side of its switch the person
      // used last; tapped again it goes back to that side's list.
      if (!layout.isTablet && hasFax && index == HomeTab.voicemail.index) {
        final last = ref.read(messagesSideProvider) ? HomeTab.fax.index : HomeTab.voicemail.index;
        shell.goBranch(last, initialLocation: onMessages);
        return;
      }
      shell.goBranch(index, initialLocation: index == shell.currentIndex);
    }

    Widget? strip;
    if (call != null && browsing) {
      strip = ReturnToCallStrip(
        name: call.party.name,
        time: formatClock(call.elapsed),
        label: l10n.backToCall,
        onPressed: () => ref.read(callBrowsingProvider.notifier).set(false),
      );
    } else if (call == null && elsewhere != null) {
      strip = ElsewhereCallStrip(
        call: elsewhere,
        onTake: source is MobileCallService ? () => unawaited(source.takeElsewhereCall(elsewhere)) : null,
      );
    } else if (call == null && hasFax && shell.currentIndex != HomeTab.fax.index) {
      // A fax being sent stays in sight outside the Fax view.
      strip = const FaxSendingStrip();
    }
    final callView = call == null ? null : CallView(state: call, actions: source.actions);

    final Widget body;
    if (layout.isTablet) {
      if (shell.currentIndex == HomeTab.dial.index) {
        // The dial pad is always on the start side; the end side shows a list.
        WidgetsBinding.instance.addPostFrameCallback((_) => shell.goBranch(HomeTab.recent.index));
      }
      final tabs = tabletTabs(fax: hasFax);
      final currentTab = HomeTab.values[shell.currentIndex];
      final currentIdx = tabs.indexOf(currentTab);
      final current = currentIdx >= 0 ? currentIdx : tabs.indexOf(HomeTab.recent);
      body = Row(
        children: [
          const SizedBox(width: NeoLayout.dialColumnWidth, child: DialScreen()),
          VerticalDivider(width: 1, thickness: 1, color: context.neo.line),
          Expanded(
            child: callView != null && !browsing
                ? _LiveColumn(child: callView)
                : Column(
                    children: [
                      ?strip,
                      NeoListTabs(
                        tabs: [
                          l10n.tabsTeam,
                          l10n.tabsContacts,
                          l10n.tabsRecent,
                          l10n.tabsChat,
                          l10n.tabsVoicemail,
                          if (hasFax) l10n.tabsFax,
                        ],
                        badges: [0, 0, missedCount, chatUnread, voicemailUnread, if (hasFax) faxUnread],
                        badgeKeys: [
                          null,
                          null,
                          const Key('recent_tab_badge'),
                          const Key('chat_tab_badge'),
                          const Key('voicemail_tab_badge'),
                          if (hasFax) const Key('fax_tab_badge'),
                        ],
                        semanticLabels: [
                          l10n.tabsTeam,
                          l10n.tabsContacts,
                          recentSemantic,
                          chatSemantic,
                          voicemailSemantic,
                          if (hasFax) faxUnread > 0 ? '${l10n.tabsFax}, $faxUnread' : l10n.tabsFax,
                        ],
                        current: current,
                        onSelected: (i) => goTab(tabs[i].index),
                      ),
                      Expanded(child: shell),
                    ],
                  ),
          ),
        ],
      );
    } else {
      body = showCall
          ? callView!
          : Column(
              children: [
                ?strip,
                if (hasFax && onMessages)
                  MessagesSwitch(
                    fax: shell.currentIndex == HomeTab.fax.index,
                    voicemailCount: voicemailUnread,
                    faxCount: faxUnread,
                    onChanged: (fax) {
                      ref.read(messagesSideProvider.notifier).set(fax);
                      shell.goBranch(fax ? HomeTab.fax.index : HomeTab.voicemail.index);
                    },
                  ),
                Expanded(child: shell),
              ],
            );
    }

    final activeSystem = ref.watch(activeSystemProvider);
    final reachabilityBlock = ref.watch(activeReachabilityBlockProvider);
    // A session that ended during a call is said on the call's own screen.
    final reachabilityBannerText =
        activeSystem != null &&
            activeSystem.signedIn &&
            reachabilityBlock != null &&
            reachabilityBlock.kind != AppReachabilityKind.signInAfterCall
        ? phoneSystemReachabilityText(l10n, reachabilityBlock)
        : null;
    final signedOutBannerText =
        activeSystem != null && !activeSystem.signedIn && activeSystem.signedOutReason != AppSignOutReason.none
        ? phoneSystemSignedOutReason(l10n, activeSystem.signedOutReason)
        : null;

    return CallSessionHost(
      child: ChatLifecycleObserver(
        child: Scaffold(
          backgroundColor: context.neo.bg,
          body: SafeArea(
            bottom: layout.isTablet,
            child: Column(
              children: [
                const AppTopBar(),
                if (reachabilityBannerText != null)
                  Padding(
                    padding: const EdgeInsets.fromLTRB(NeoSpace.s4, NeoSpace.s2, NeoSpace.s4, NeoSpace.s2),
                    child: NoticeBox(text: reachabilityBannerText, icon: NeoIcons.problem),
                  ),
                if (reachabilityBannerText == null) const PhoneProblemRow(),
                const ForwardRows(),
                const MissedSinceRow(),
                const UpdateReadyRow(),
                if (signedOutBannerText != null && activeSystem != null)
                  Padding(
                    padding: const EdgeInsets.fromLTRB(NeoSpace.s4, NeoSpace.s2, NeoSpace.s4, NeoSpace.s2),
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.stretch,
                      children: [
                        NoticeBox(text: signedOutBannerText, icon: NeoIcons.problem),
                        const SizedBox(height: NeoSpace.s2),
                        Align(
                          alignment: AlignmentDirectional.centerStart,
                          child: NeoButton(
                            label: l10n.settingsSignInAgain,
                            onPressed: () => context.push('/add?system=${Uri.encodeComponent(activeSystem.id)}'),
                          ),
                        ),
                      ],
                    ),
                  ),
                Expanded(
                  child: MediaQuery.removePadding(context: context, removeBottom: !layout.isTablet, child: body),
                ),
                if (!layout.isTablet)
                  NeoTabBar(
                    current: showCall ? null : (onMessages ? HomeTab.voicemail.index : shell.currentIndex),
                    onSelected: goTab,
                    tabs: [
                      NeoTab(icon: NeoIcons.team, label: l10n.tabsTeam),
                      NeoTab(icon: NeoIcons.contacts, label: l10n.tabsContacts),
                      NeoTab(icon: NeoIcons.dialPad, label: l10n.dialPad),
                      NeoTab(
                        icon: NeoIcons.recent,
                        label: l10n.tabsRecent,
                        badgeCount: missedCount,
                        badgeKey: const Key('recent_tab_badge'),
                        semanticLabel: recentSemantic,
                      ),
                      NeoTab(
                        icon: NeoIcons.chat,
                        label: l10n.tabsChat,
                        badgeCount: chatUnread,
                        badgeKey: const Key('chat_tab_badge'),
                        semanticLabel: chatSemantic,
                      ),
                      NeoTab(
                        icon: NeoIcons.voicemail,
                        label: l10n.tabsVoicemail,
                        badgeCount: messagesUnread,
                        badgeKey: const Key('voicemail_tab_badge'),
                        semanticLabel: messagesSemantic,
                      ),
                    ],
                  ),
              ],
            ),
          ),
        ),
      ),
    );
  }
}

/// The end column during a call on a tablet: the tint and a 2 px lime rule.
class _LiveColumn extends StatelessWidget {
  const _LiveColumn({required this.child});

  final Widget child;

  @override
  Widget build(BuildContext context) => DecoratedBox(
    decoration: BoxDecoration(
      color: context.neo.tint,
      border: Border(top: BorderSide(color: context.neo.lime, width: 2)),
    ),
    child: child,
  );
}

/// The top bar with the phone system switcher and the gear.
class AppTopBar extends ConsumerWidget {
  const AppTopBar({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = context.l10n;
    final system = ref.watch(activeSystemProvider);
    return NeoTopBar(
      logoLabel: 'NeoPBX',
      system: system == null
          ? null
          : Builder(
              builder: (anchor) => PickerButton(
                label: system.name,
                semanticLabel: l10n.barSystem(system.name),
                onPressed: () => showPhoneSystemSheet(context, ref, anchor: anchor),
              ),
            ),
      settings: NeoIconButton(
        icon: NeoIcons.settings,
        label: l10n.barSettings,
        onPressed: () => context.push('/settings'),
      ),
    );
  }
}

/// One sentence explaining why a signed-in phone system temporarily cannot be
/// reached from here while keeping its install key and tokens intact.
String phoneSystemReachabilityText(AppLocalizations l10n, AppReachabilityBlock block) => switch (block.kind) {
  AppReachabilityKind.addressNotAllowed => l10n.signInAddressNotAllowed,
  AppReachabilityKind.addressBlocked => l10n.errorAddressBlocked,
  AppReachabilityKind.rateLimited => l10n.errorRateLimited,
  AppReachabilityKind.serverError => l10n.errorServer,
  AppReachabilityKind.certificate => certificateText(l10n, block.certificate),
  AppReachabilityKind.signInAfterCall => l10n.signInSessionAfterCall,
};

/// Why the app does not connect to a server whose certificate the platform
/// refused.
String certificateText(AppLocalizations l10n, CertificateProblem? problem) => switch (problem) {
  CertificateProblem.expired => l10n.errorCertificateExpired,
  CertificateProblem.name => l10n.errorCertificateName,
  CertificateProblem.authority =>
    managedAuthorities.supported
        ? '${l10n.errorCertificateAuthority} ${l10n.errorCertificateManaged}'
        : l10n.errorCertificateAuthority,
  null => l10n.addErrorCertificate,
};

/// One sentence explaining why a phone system was signed out, or null when
/// signed out deliberately by the person.
String? phoneSystemSignedOutReason(AppLocalizations l10n, AppSignOutReason reason) => switch (reason) {
  AppSignOutReason.none => null,
  AppSignOutReason.refreshRefused => l10n.signInSessionEnded,
  AppSignOutReason.signInUnknown => l10n.signInSessionUnknown,
  AppSignOutReason.refreshReused => l10n.signInSessionReused,
  AppSignOutReason.updateRequired => l10n.addErrorAppTooOld,
  AppSignOutReason.sessionMigrated => l10n.signInSessionMigrated,
  AppSignOutReason.renewalNotSaved => l10n.signInSessionNotSaved,
};

/// "Clara Fernhill, extension 200", or "Signed out".
String phoneSystemDetail(AppLocalizations l10n, PhoneSystem s) {
  if (!s.signedIn) return l10n.systemsSignedOut;
  if (s.extension.isEmpty) return s.displayName.isEmpty ? s.address.display : s.displayName;
  return l10n.systemsDetail(s.displayName.isEmpty ? s.username : s.displayName, s.extension);
}

/// The phone system sheet: switching is one tap.
Future<void> showPhoneSystemSheet(BuildContext context, WidgetRef ref, {BuildContext? anchor}) => showNeoSheet<void>(
  context: context,
  anchor: anchor,
  builder: (sheetContext, bottom) => Consumer(
    builder: (sheetContext, ref, _) {
      final l10n = sheetContext.l10n;
      final systems = ref.watch(phoneSystemsProvider).value ?? PhoneSystems.empty;
      return PhoneSystemPicker(
        bottom: bottom,
        title: l10n.systemsTitle,
        doneLabel: l10n.commonDone,
        addLabel: l10n.systemsAdd,
        selected: systems.active?.id,
        options: [
          for (final s in systems.systems)
            PhoneSystemOption(id: s.id, name: s.name, detail: phoneSystemDetail(l10n, s)),
        ],
        onSelected: (id) async {
          await ref.read(phoneSystemsProvider.notifier).setActive(id);
          final chosen = systems.byId(id);
          if (sheetContext.mounted && chosen != null && !chosen.signedIn) {
            Navigator.of(sheetContext).pop();
            if (context.mounted) await context.push('/add?system=${Uri.encodeComponent(id)}');
          }
        },
        onAdd: () {
          Navigator.of(sheetContext).pop();
          context.push('/add');
        },
      );
    },
  ),
);
