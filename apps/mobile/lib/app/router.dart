import 'dart:async';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:material_ui/material_ui.dart';

import '../core/platform/desktop_platform.dart';
import '../core/storage/linux_secret_store.dart';
import '../design/design.dart';
import '../features/chat/chat_screen.dart';
import '../features/contacts/contact_detail_screen.dart';
import '../features/contacts/contacts_screen.dart';
import '../features/desktop/strip/strip_shell.dart';
import '../features/desktop/window/desktop_window_chrome.dart';
import '../features/dialpad/dial_screen.dart';
import '../features/fax/fax_reader.dart';
import '../features/fax/fax_screen.dart';
import '../features/fax/fax_sender.dart';
import '../features/gallery/gallery_screen.dart';
import '../features/meetings/meeting_knocks.dart';
import '../features/meetings/meeting_knocks_screen.dart';
import '../features/push/phone_checks.dart';
import '../features/recent/recent_detail_screen.dart';
import '../features/recent/recent_screen.dart';
import '../features/recordings/recordings_screen.dart';
import '../features/settings/first_run_screen.dart';
import '../features/settings/forwarding_screen.dart';
import '../features/settings/licences_screen.dart';
import '../features/settings/no_microphone_view.dart';
import '../features/settings/sessions_screen.dart';
import '../features/settings/settings_providers.dart';
import '../features/settings/settings_screen.dart';
import '../features/shell/home_shell.dart';
import '../features/sign_in/sign_in_screen.dart';
import '../features/team/person_detail_screen.dart';
import '../features/team/team_screen.dart';
import '../features/voicemail/voicemail_box_settings_screen.dart';
import '../features/voicemail/voicemail_greetings_screen.dart';
import '../features/voicemail/voicemail_screen.dart';
import '../l10n/l10n.dart';
import 'providers.dart';

/// Every route of the app (docs/mobile.md, "How to add a screen").
///
/// - `/` waits while the phone systems load, then goes on.
/// - `/add` adds a phone system and signs in; `/add?system=<id>` signs in
///   again. Without any phone system the app shows only this.
/// - `/team`, `/contacts`, `/dial`, `/recent`, `/chat`, `/voicemail`: the tabs,
///   each a branch that keeps its own stack. `/fax` is a branch too: on a
///   phone behind the Voicemail tab's switch, elsewhere an entry of its own.
/// - `/settings`, and `/gallery` in debug builds.
final routerProvider = Provider<GoRouter>((ref) {
  final refresh = ValueNotifier(0);
  ref
    ..listen(phoneSystemsProvider, (_, _) => refresh.value++)
    ..listen(firstRunProvider, (_, _) => refresh.value++)
    ..onDispose(refresh.dispose);
  final config = ref.read(appConfigProvider);
  final router = GoRouter(
    navigatorKey: _rootNavigator,
    initialLocation: '/',
    refreshListenable: refresh,
    redirect: (context, state) {
      final systems = ref.read(phoneSystemsProvider);
      final path = state.uri.path;
      if (!systems.hasValue) return path == '/' ? null : '/';
      final none = systems.value!.systems.isEmpty;
      if (none && path != '/add') return '/add';
      final firstRunPending = ref.read(firstRunProvider).value?.pending ?? false;
      if (!none && firstRunPending && path != '/setup') return '/setup';
      if (path == '/') return HomeTab.dial.path;
      if (path == '/gallery' && !config.showGallery) return HomeTab.dial.path;
      return null;
    },
    routes: [
      GoRoute(
        path: '/',
        builder: (context, state) => const DesktopWindowPage(forceChrome: true, child: _Waiting()),
      ),
      GoRoute(
        path: '/add',
        builder: (context, state) => SignInScreen(systemId: state.uri.queryParameters['system']),
      ),
      GoRoute(path: '/setup', builder: (context, state) => const FirstRunScreen()),
      GoRoute(
        path: '/no-microphone',
        builder: (context, state) => DesktopWindowPage(
          child: Scaffold(
            backgroundColor: context.neo.bg,
            body: SafeArea(
              child: NoMicrophonePermissionView(
                onOpenSettings: () => unawaited(ref.read(permissionsProvider.notifier).openAppSettings()),
              ),
            ),
          ),
        ),
      ),
      GoRoute(
        path: '/settings',
        builder: (context, state) => const DesktopWindowPage(child: SettingsScreen()),
      ),
      GoRoute(
        path: '/settings/forwarding',
        builder: (context, state) => DesktopWindowPage(child: ForwardingScreen(reveal: state.extra as String?)),
      ),
      GoRoute(
        path: '/settings/sessions',
        builder: (context, state) => DesktopWindowPage(child: SessionsScreen(reveal: state.extra as String?)),
      ),
      GoRoute(
        path: '/settings/licences',
        builder: (context, state) => const DesktopWindowPage(child: LicencesScreen()),
      ),
      GoRoute(path: '/settings/calls-closed', builder: (context, state) => const PhoneChecksScreen()),
      GoRoute(path: meetingKnocksPath, builder: (context, state) => const MeetingKnocksScreen()),
      GoRoute(
        path: '/gallery',
        builder: (context, state) => const DesktopWindowPage(child: GalleryScreen()),
      ),
      StatefulShellRoute.indexedStack(
        builder: (context, state, shell) => isDesktopPlatform ? StripShell(shell: shell) : HomeShell(shell: shell),
        branches: [
          for (final tab in HomeTab.values)
            StatefulShellBranch(
              routes: [
                GoRoute(path: tab.path, builder: (context, state) => _tabScreen(tab), routes: _tabSubRoutes(tab)),
              ],
            ),
        ],
      ),
    ],
  );
  ref.onDispose(router.dispose);
  return router;
});

/// The app's navigator over the tabs: pages that take the whole phone.
final _rootNavigator = GlobalKey<NavigatorState>(debugLabel: 'root');

/// On a phone an opened fax and the sender take the whole screen (the page
/// as large as it can be); in the desktop column they stay in it.
GlobalKey<NavigatorState>? get _faxPages => isDesktopPlatform ? null : _rootNavigator;

Widget _tabScreen(HomeTab tab) => switch (tab) {
  HomeTab.team => const TeamScreen(),
  HomeTab.contacts => const ContactsScreen(),
  HomeTab.dial => const DialScreen(),
  HomeTab.recent => const RecentScreen(),
  HomeTab.chat => const ChatScreen(),
  HomeTab.voicemail => const VoicemailScreen(),
  HomeTab.fax => const FaxScreen(),
};

List<RouteBase> _tabSubRoutes(HomeTab tab) => switch (tab) {
  HomeTab.contacts => [
    GoRoute(
      path: ':id',
      builder: (context, state) => ContactDetailScreen(contactId: Uri.decodeComponent(state.pathParameters['id']!)),
    ),
  ],
  HomeTab.recent => [
    // Before :id, which would take it
    GoRoute(path: 'recordings', builder: (context, state) => const RecordingsScreen()),
    GoRoute(
      path: ':id',
      builder: (context, state) => RecentDetailScreen(callId: Uri.decodeComponent(state.pathParameters['id']!)),
    ),
  ],
  HomeTab.team => [
    GoRoute(
      path: ':id',
      builder: (context, state) => PersonDetailScreen(extensionId: Uri.decodeComponent(state.pathParameters['id']!)),
    ),
  ],
  HomeTab.chat => [
    GoRoute(
      path: ':id',
      builder: (context, state) =>
          ChatConversationScreen(conversationId: Uri.decodeComponent(state.pathParameters['id']!)),
    ),
  ],
  HomeTab.voicemail => [
    GoRoute(
      path: 'greetings',
      builder: (context, state) => VoicemailGreetingsScreen(boxId: state.uri.queryParameters['box'] ?? ''),
    ),
    GoRoute(
      path: 'settings',
      builder: (context, state) => VoicemailBoxSettingsScreen(boxId: state.uri.queryParameters['box'] ?? ''),
    ),
  ],
  HomeTab.fax => [
    GoRoute(
      path: 'new',
      parentNavigatorKey: _faxPages,
      builder: (context, state) =>
          FaxSenderScreen(number: state.uri.queryParameters['to'] ?? '', name: state.uri.queryParameters['name'] ?? ''),
    ),
    GoRoute(
      path: ':id',
      parentNavigatorKey: _faxPages,
      builder: (context, state) => FaxReader(faxId: Uri.decodeComponent(state.pathParameters['id']!)),
    ),
  ],
  _ => const [],
};

/// The empty page while the phone systems load from storage.
class _Waiting extends ConsumerWidget {
  const _Waiting();

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final c = context.neo;
    // The phone systems' sign-ins live in the computer's keyring (Linux):
    // one that is locked or missing at the start says so and can be tried
    // again, instead of a blank window.
    if (ref.watch(phoneSystemsProvider).error is! SecretStoreException) return ColoredBox(color: c.bg);
    return Scaffold(
      backgroundColor: c.bg,
      body: SafeArea(
        child: Center(
          child: Padding(
            padding: const EdgeInsets.all(NeoSpace.s5),
            child: Column(
              mainAxisSize: MainAxisSize.min,
              children: [
                Text(
                  context.l10n.signInNoKeyring,
                  textAlign: TextAlign.center,
                  style: NeoText.body.copyWith(color: c.ink),
                ),
                const SizedBox(height: NeoSpace.s4),
                NeoButton(
                  key: const ValueKey('keyring-retry'),
                  label: context.l10n.commonRetry,
                  kind: NeoButtonKind.primary,
                  height: 48,
                  onPressed: () => ref.invalidate(phoneSystemsProvider),
                ),
              ],
            ),
          ),
        ),
      ),
    );
  }
}
