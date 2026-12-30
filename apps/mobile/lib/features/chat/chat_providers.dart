import 'dart:async';
import 'dart:typed_data';
import 'dart:ui' show PlatformDispatcher;

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';

import '../../app/providers.dart';
import '../../app/router.dart';
import '../../core/api/api_caller.dart';
import '../../core/api/generated/neopbx_api.g.dart' hide Provider;
import '../../core/events/live_events.dart';
import '../../core/phone_systems/connection.dart';
import '../../core/phone_systems/phone_system.dart';
import '../../core/platform/desktop_platform.dart';
import '../../l10n/l10n.dart';
import '../desktop/message_notifications.dart' show desktopChatNotifierProvider, screenLockProvider;
import '../desktop/strip/strip_state.dart' show StripSection, stripProvider;
import '../settings/settings_providers.dart' show localeProvider, notificationSettingsProvider;
import 'chat_cache.dart';
import 'chat_logic.dart';
import 'chat_models.dart';
import 'chat_notifications.dart';
import 'chat_platform.dart';
import 'chat_repository.dart';
import 'desktop_chat_platform.dart';

/// Platform bridge for links, file/photo pickers, camera, open/save and cache directory.
final chatPlatformProvider = Provider<ChatPlatform>(
  (ref) => isDesktopPlatform ? DesktopChatPlatform() : const PlatformChatPlatform(),
);

/// Clock used for relative day labels, timestamps and edit windows (overridable in tests/goldens).
final chatClockProvider = Provider<DateTime Function()>((ref) => DateTime.now);

/// Native local notification bridge for background messages and push wakes.
final chatLocalNotifierProvider = Provider<ChatLocalNotifier>((ref) {
  if (isDesktopPlatform) return ref.watch(desktopChatNotifierProvider);
  final notifier = PlatformChatLocalNotifier();
  ref.onDispose(() => unawaited(notifier.dispose()));
  return notifier;
});

/// Per-phone-system local cache for conversations, last messages, drafts, outbox and files.
final chatCacheStoreProvider = Provider<ChatCacheStore>(
  (ref) => FileChatCacheStore(
    () => ref.read(chatPlatformProvider).cacheRoot(),
    persistentRootProvider: () => ref.read(chatPlatformProvider).persistentRoot(),
  ),
);

/// Builds a [ChatRepository] for one signed-in [ServerConnection].
final chatRepositoryFactoryProvider = Provider<ChatRepository Function(ServerConnection)>(
  (ref) => ServerChatRepository.new,
);

/// The [ChatRepository] for one phone system id, or null when that system is signed out.
/// Tests override this provider to supply [FakeChatRepository] per phone system.
final chatSystemRepositoryProvider = FutureProvider.family<ChatRepository?, String>((ref, systemId) async {
  final conn = await ref.watch(connectionProvider(systemId).future);
  if (conn == null) return null;
  final repo = ref.watch(chatRepositoryFactoryProvider)(conn);
  ref.onDispose(() => unawaited(repo.dispose()));
  return repo;
});

/// Whether the person has the app in front of them: what arrives is read there, and needs
/// no notification. False also while it runs without a screen, as after a restart of the
/// phone, and on a computer while another program is in front, which may cover it.
final chatForegroundProvider = NotifierProvider<ChatForegroundNotifier, bool>(ChatForegroundNotifier.new);

class ChatForegroundNotifier extends Notifier<bool> with WidgetsBindingObserver {
  @override
  bool build() {
    WidgetsBinding.instance.addObserver(this);
    ref.onDispose(() => WidgetsBinding.instance.removeObserver(this));
    return WidgetsBinding.instance.lifecycleState == AppLifecycleState.resumed;
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) => this.state = state == AppLifecycleState.resumed;
}

/// Whether the person sees the app now: in front, on a screen that is not locked.
Future<bool> appSeen(Ref ref) async => ref.read(chatForegroundProvider) && !await ref.read(screenLockProvider).locked();

/// The `(systemId, conversationId)` currently open on screen, or null.
final chatOpenConversationProvider = NotifierProvider<ChatOpenConversationNotifier, (String, String)?>(
  ChatOpenConversationNotifier.new,
);

class ChatOpenConversationNotifier extends Notifier<(String, String)?> {
  @override
  (String, String)? build() => null;

  void setOpen((String, String)? value) {
    if (state != value) state = value;
  }

  void clearIf(String conversationId) {
    if (!ref.mounted) return;
    if (state?.$2 == conversationId) state = null;
  }
}

/// Localized labels used for OS notifications (updated from the active locale).
@immutable
class ChatNotificationStrings {
  ChatNotificationStrings(AppLocalizations l10n)
    : replyLabel = l10n.chatNotificationReply,
      replyHint = l10n.chatNotificationReplyHint,
      channelName = l10n.chatNotificationChannel,
      newMessageFallback = l10n.chatNewMessage,
      sendFailed = l10n.chatSendFailed,
      readLabel = l10n.chatNotificationMarkRead;

  final String replyLabel;
  final String replyHint;
  final String channelName;
  final String newMessageFallback;
  final String sendFailed;
  final String readLabel;
}

final chatNotificationStringsProvider = NotifierProvider<ChatNotificationStringsNotifier, ChatNotificationStrings>(
  ChatNotificationStringsNotifier.new,
);

ChatNotificationStrings _resolveNotificationStringsForLocale(Locale? chosen) {
  Locale candidate = chosen ?? const Locale('en');
  if (chosen == null) {
    try {
      candidate = WidgetsBinding.instance.platformDispatcher.locale;
    } on Object {
      candidate = PlatformDispatcher.instance.locale;
    }
  }
  final matched =
      AppLocalizations.supportedLocales.where((l) {
        return l.languageCode == candidate.languageCode &&
            (candidate.countryCode == null || l.countryCode == candidate.countryCode);
      }).firstOrNull ??
      AppLocalizations.supportedLocales.where((l) => l.languageCode == candidate.languageCode).firstOrNull ??
      const Locale('en');
  return ChatNotificationStrings(lookupAppLocalizations(matched));
}

class ChatNotificationStringsNotifier extends Notifier<ChatNotificationStrings> {
  @override
  ChatNotificationStrings build() {
    final chosen = ref.watch(localeProvider).value;
    return _resolveNotificationStringsForLocale(chosen);
  }

  void update(ChatNotificationStrings next) {
    if (state.replyLabel == next.replyLabel &&
        state.replyHint == next.replyHint &&
        state.channelName == next.channelName &&
        state.newMessageFallback == next.newMessageFallback &&
        state.sendFailed == next.sendFailed &&
        state.readLabel == next.readLabel) {
      return;
    }
    state = next;
  }
}

/// The push-integration entry point (`mobile-push` calls this on an incoming wake).
final chatNotificationHandlerProvider = Provider<ChatNotificationHandler>((ref) {
  final notifier = ref.watch(chatLocalNotifierProvider);
  final cache = ref.watch(chatCacheStoreProvider);
  final strings = ref.watch(chatNotificationStringsProvider);
  return DefaultChatNotificationHandler(
    notifier: notifier,
    cache: cache,
    replyLabel: strings.replyLabel,
    replyHint: strings.replyHint,
    channelName: strings.channelName,
    newMessageFallback: strings.newMessageFallback,
    sendFailed: strings.sendFailed,
    readLabel: strings.readLabel,
    resolveReadLabel: () async {
      final chosen = ref.read(localeProvider).value;
      return chosen != null
          ? _resolveNotificationStringsForLocale(chosen).readLabel
          : ref.read(chatNotificationStringsProvider).readLabel;
    },
    resolveRepository: (systemId) async {
      var systems = ref.read(phoneSystemsProvider).value;
      if (systems == null) {
        try {
          systems = await ref.read(phoneSystemsProvider.future);
        } on Object {
          return null;
        }
      }
      final system = systems?.byId(systemId);
      if (system == null || !system.signedIn) return null;
      return ref.read(chatSystemRepositoryProvider(systemId).future);
    },
    openConversation: (systemId, conversationId) async {
      PhoneSystems? systems = ref.read(phoneSystemsProvider).value;
      if (systems == null) {
        try {
          systems = await ref.read(phoneSystemsProvider.future);
        } on Object {
          systems = null;
        }
      }
      if (systems != null && systems.activeId != systemId && systems.byId(systemId) != null) {
        await ref.read(phoneSystemsProvider.notifier).setActive(systemId);
      }
      final (path, section) = switch (conversationId) {
        voicemailNotificationConversation => ('/voicemail', StripSection.voicemail),
        faxNotificationConversation || faxEndNotificationConversation => ('/fax', StripSection.fax),
        missedCallNotificationConversation => ('/recent', StripSection.recent),
        _ => ('/chat/${Uri.encodeComponent(conversationId)}', StripSection.chat),
      };
      if (section == StripSection.chat) ref.read(chatControllerProvider.notifier).selectConversation(conversationId);
      // A computer's strip keeps which section is open, the address what is open in it
      if (isDesktopPlatform) ref.read(stripProvider.notifier).open(section);
      ref.read(routerProvider).go(path);
    },
    isVisibleInForeground: (systemId, conversationId) async =>
        ref.read(chatOpenConversationProvider) == (systemId, conversationId) && await appSeen(ref),
    messagesEnabled: () async {
      try {
        final current = ref.read(notificationSettingsProvider).value;
        if (current != null) return current.messages;
        return (await ref.read(notificationSettingsProvider.future)).messages;
      } on Object {
        return true;
      }
    },
    shouldHidePreview: () async {
      try {
        final current = ref.read(notificationSettingsProvider).value;
        if (current != null) return current.hideMessagePreview;
        return (await ref.read(notificationSettingsProvider.future)).hideMessagePreview;
      } on Object {
        // Fail closed so a storage error on cold start never leaks message text.
        return true;
      }
    },
    resolveStrings: () async {
      var chosen = ref.read(localeProvider).value;
      if (chosen == null && ref.read(localeProvider).isLoading) {
        try {
          chosen = await ref.read(localeProvider.future);
        } on Object {
          chosen = null;
        }
      }
      final resolved = chosen != null
          ? _resolveNotificationStringsForLocale(chosen)
          : ref.read(chatNotificationStringsProvider);
      return (
        replyLabel: resolved.replyLabel,
        replyHint: resolved.replyHint,
        channelName: resolved.channelName,
        newMessageFallback: resolved.newMessageFallback,
        sendFailed: resolved.sendFailed,
      );
    },
  );
});

/// The chat messages the app dealt with, so that of two that listen only one says it.
class SaidChats {
  final _ids = <String>{};

  /// Whether nobody took this message yet.
  bool take(String systemId, String messageId) {
    if (_ids.length > 500) _ids.remove(_ids.first);
    return _ids.add('$systemId|$messageId');
  }
}

final saidChatsProvider = Provider<SaidChats>((ref) => SaidChats());

/// Internal event fanned out from [ChatController] to open [ChatThreadController]s.
sealed class _ThreadEvent {
  const _ThreadEvent(this.systemId);
  final String systemId;
}

class _ThreadMessageEvent extends _ThreadEvent {
  const _ThreadMessageEvent(super.systemId, this.message);
  final ChatMessage message;
}

class _ThreadReadEvent extends _ThreadEvent {
  const _ThreadReadEvent(super.systemId, this.conversationId, this.accountId, this.lastReadId);
  final String conversationId;
  final String accountId;
  final String lastReadId;
}

class _ThreadTypingEvent extends _ThreadEvent {
  const _ThreadTypingEvent(super.systemId, this.conversationId, this.accountId, this.name);
  final String conversationId;
  final String accountId;
  final String name;
}

class _ThreadConversationEvent extends _ThreadEvent {
  const _ThreadConversationEvent(super.systemId, this.conversationId, {required this.gone, this.conversation});
  final String conversationId;
  final bool gone;
  final ChatConversation? conversation;
}

class _ThreadResyncEvent extends _ThreadEvent {
  const _ThreadResyncEvent(super.systemId);
}

/// A person's first app or browser came online, or their last went (`chat.online`).
class _ThreadOnlineEvent extends _ThreadEvent {
  const _ThreadOnlineEvent(super.systemId, this.accountId, {required this.online});
  final String accountId;
  final bool online;
}

/// Container-scoped coordinator that fans out thread events and wipes cached
/// data whenever any phone system signs out, switches accounts or is removed.
final _chatCoordinatorProvider = Provider<_ChatCoordinator>((ref) {
  final coordinator = _ChatCoordinator(
    cache: ref.watch(chatCacheStoreProvider),
    notifier: ref.watch(chatLocalNotifierProvider),
    platform: ref.watch(chatPlatformProvider),
  );
  ref.listen<AsyncValue<PhoneSystems>>(phoneSystemsProvider, (_, next) {
    final systems = next.value;
    if (systems != null) {
      unawaited(coordinator.reconcile(systems));
    }
  }, fireImmediately: true);
  final actions = coordinator.notifier.actions.listen((action) => _onNotificationAction(ref, coordinator, action));
  ref.onDispose(() {
    unawaited(actions.cancel());
    unawaited(coordinator.dispose());
  });
  return coordinator;
});

/// Keeps what chat does with no screen: a push or a reply in a notification
/// may start the app without one.
void keepChatWithoutScreen(ProviderContainer container) => container.listen(_chatCoordinatorProvider, (_, _) {});

void _onNotificationAction(Ref ref, _ChatCoordinator coordinator, ChatNotificationAction action) {
  switch (action.kind) {
    case ChatNotificationActionKind.open:
      if (ref.read(chatControllerProvider.exists)) {
        unawaited(_openFromNotification(ref, action));
      } else {
        coordinator.toOpen = action;
      }
    case ChatNotificationActionKind.reply:
      // One after the other, so they arrive as they were written
      coordinator.replies = coordinator.replies.then((_) => _replyFromNotification(ref, action)).catchError((Object _) {
        // Android keeps it for the next start of the app
      });
    case ChatNotificationActionKind.read:
      unawaited(_readFromNotification(ref, action));
  }
}

Future<void> _openFromNotification(Ref ref, ChatNotificationAction action) => ref
    .read(chatNotificationHandlerProvider)
    .handleNotificationOpen(systemId: action.systemId, conversationId: action.conversationId);

Future<void> _replyFromNotification(Ref ref, ChatNotificationAction action) async {
  await ref
      .read(chatNotificationHandlerProvider)
      .handleNotificationReply(
        systemId: action.systemId,
        conversationId: action.conversationId,
        replyText: action.replyText,
        clientId: action.keptId.isEmpty ? null : action.keptId,
      );
  await ref.read(chatLocalNotifierProvider).actionDone(action);
  if (ref.read(chatControllerProvider.exists)) {
    await ref.read(chatControllerProvider.notifier)._onNotificationReply(action);
  }
}

Future<void> _readFromNotification(Ref ref, ChatNotificationAction action) async {
  try {
    final repo = await ref.read(chatSystemRepositoryProvider(action.systemId).future);
    await repo?.markRead(action.conversationId);
  } on Object {
    // The next open of the conversation marks it read anyway.
  }
  await ref.read(chatLocalNotifierProvider).actionDone(action);
}

class _ChatCoordinator {
  _ChatCoordinator({required this.cache, required this.notifier, required this.platform});

  final ChatCacheStore cache;
  final ChatLocalNotifier notifier;
  final ChatPlatform platform;
  final events = StreamController<_ThreadEvent>.broadcast();

  /// The replies from notifications on their way.
  Future<void> replies = Future.value();

  /// A notification tapped before the chat was there to open it.
  ChatNotificationAction? toOpen;

  bool _reconciled = false;
  Map<String, (bool, String)> _knownSystems = const {};

  Future<void> reconcile(PhoneSystems systems) async {
    final current = {for (final s in systems.systems) s.id: (s.signedIn, s.username)};
    for (final entry in _knownSystems.entries) {
      final prev = entry.value;
      final now = current[entry.key];
      final signedOutOrRemoved = now == null || (prev.$1 && !now.$1);
      final switchedAccount = now != null && prev.$2.isNotEmpty && now.$2.isNotEmpty && prev.$2 != now.$2;
      if (signedOutOrRemoved || switchedAccount) {
        await cache.clearSystem(entry.key);
        await notifier.cancelSystem(entry.key);
        await platform.clearTemporaryFiles();
      }
    }
    _knownSystems = current;

    if (!_reconciled) {
      _reconciled = true;
      final cachedIds = await cache.cachedSystemIds();
      // Also one signed out as the app ended: its notifications outlive the app, with or without chats
      for (final id in {...cachedIds, ...current.keys}) {
        final now = current[id];
        if (now == null || !now.$1) {
          await cache.clearSystem(id);
          await notifier.cancelSystem(id);
        }
      }
    }
  }

  Future<void> dispose() => events.close();
}

/// Sentinel stored in [PendingUpload.error] when photo metadata removal refuses
/// an unsupported or corrupt image container before upload.
const photoUnsupportedUploadError = 'photo_unsupported';

/// Active phone system's conversation list, unread counts, search, drafts, outbox and live events.
final chatControllerProvider = NotifierProvider<ChatController, ChatListState>(ChatController.new);

/// Total unread chat messages on the active phone system, for the Chat tab.
final chatUnreadCountProvider = Provider<int>((ref) {
  final state = ref.watch(chatControllerProvider);
  if (state.signedOut || state.forbidden) return 0;
  return state.unread.messages;
});

/// The open chats, each telling whether a file waits in it that is not sent
/// yet: it would be gone with the app.
final openChatFilesProvider = Provider((ref) => <bool Function()>{});

/// Controller for one open conversation thread, scoped to the active phone system.
final chatThreadProvider = NotifierProvider.autoDispose.family<ChatThreadController, ChatThreadState, String>(
  ChatThreadController.new,
);

/// Manages the active phone system's chat state, local cache isolation, live socket and outbox.
class ChatController extends Notifier<ChatListState> {
  StreamSubscription<LiveMessage>? _liveMessagesSub;
  StreamSubscription<LiveConnection>? _liveStatesSub;
  Timer? _searchTimer;

  int _epoch = 0;
  int _clientSeq = 0;
  bool _flushingOutbox = false;
  bool _pendingServerDedupe = false;
  bool _needsResyncOnOpen = false;
  bool _resyncScheduled = false;
  ChatRepository? _activeRepo;
  LiveStatus _liveStatus = LiveStatus.stopped;

  StreamController<_ThreadEvent> get _threadEvents => ref.read(_chatCoordinatorProvider).events;

  Stream<_ThreadEvent> get _events => _threadEvents.stream;

  ChatCacheStore get _cache => ref.read(chatCacheStoreProvider);

  @override
  ChatListState build() {
    // Keep coordinator alive so sign-out / removal cache wipes and notification actions always run.
    final coordinator = ref.watch(_chatCoordinatorProvider);
    final toOpen = coordinator.toOpen;
    coordinator.toOpen = null;
    if (toOpen != null) unawaited(Future.microtask(() => _openFromNotification(ref, toOpen)));

    ref.onDispose(() {
      _epoch++;
      _searchTimer?.cancel();
      unawaited(_cancelLive());
    });

    // Rebuild cleanly whenever the active phone system, its signed-in state or its account changes.
    final active = ref.watch(activeSystemProvider.select((s) => s == null ? null : (s.id, s.signedIn, s.username)));
    if (active == null) {
      return const ChatListState(signedOut: true);
    }
    if (!active.$2) {
      unawaited(_activate(active.$1, signedIn: false, username: active.$3));
      return ChatListState(systemId: active.$1, signedOut: true);
    }
    unawaited(_activate(active.$1, signedIn: true, username: active.$3));
    return ChatListState(systemId: active.$1, loading: true);
  }

  Future<void> _cancelLive() async {
    final repo = _activeRepo;
    _activeRepo = null;
    _liveStatus = LiveStatus.stopped;
    _needsResyncOnOpen = false;
    _resyncScheduled = false;
    final msgCancel = _liveMessagesSub?.cancel();
    _liveMessagesSub = null;
    final stateCancel = _liveStatesSub?.cancel();
    _liveStatesSub = null;
    final stopFuture = repo?.stopLive();
    await msgCancel;
    await stateCancel;
    await stopFuture;
  }

  Future<void> _activate(String? systemId, {required bool signedIn, String username = ''}) async {
    final epoch = ++_epoch;
    _searchTimer?.cancel();
    await _cancelLive();
    if (epoch != _epoch || !ref.mounted) return;

    if (systemId == null || !signedIn) {
      if (systemId != null) {
        await _cache.clearSystem(systemId);
        await ref.read(chatLocalNotifierProvider).cancelSystem(systemId);
        await ref.read(chatPlatformProvider).clearTemporaryFiles();
      }
      if (epoch != _epoch || !ref.mounted) return;
      state = ChatListState(systemId: systemId, signedOut: true);
      return;
    }

    // 1. Show cached list, drafts and outbox for this phone system immediately.
    final cached = await Future.wait<Object?>([
      _cache.readSnapshot(systemId),
      _cache.readDrafts(systemId),
      _cache.readOutbox(systemId),
    ]);
    if (epoch != _epoch || !ref.mounted) return;
    var snapshot = cached[0] as ChatSystemSnapshot?;
    var drafts = cached[1]! as Map<String, String>;
    var outbox = cached[2]! as List<OutboxMessage>;

    if (snapshot != null &&
        username.isNotEmpty &&
        snapshot.viewer.username.isNotEmpty &&
        snapshot.viewer.username != username) {
      await _cache.clearSystem(systemId);
      await ref.read(chatLocalNotifierProvider).cancelSystem(systemId);
      if (epoch != _epoch || !ref.mounted) return;
      snapshot = null;
      drafts = const {};
      outbox = const [];
    }
    _pendingServerDedupe = outbox.isNotEmpty;

    if (snapshot != null) {
      state = ChatListState(
        systemId: systemId,
        conversations: sortChatConversations(snapshot.conversations),
        total: snapshot.conversations.length,
        unread: snapshot.unread,
        viewer: snapshot.viewer,
        preferences: snapshot.preferences,
        people: {for (final p in snapshot.people) p.id: p},
        presenceByExtension: {for (final e in snapshot.presence) e.number: e},
        drafts: drafts,
        outbox: outbox,
      );
    } else {
      state = ChatListState(systemId: systemId, loading: true, drafts: drafts, outbox: outbox);
    }

    // 2. Connect to this phone system's repository and start live events.
    ChatRepository? repo;
    try {
      repo = await ref.read(chatSystemRepositoryProvider(systemId).future);
    } on Object {
      repo = null;
    }
    if (epoch != _epoch || !ref.mounted) return;
    if (repo == null) {
      state = state.copyWith(loading: false, signedOut: true);
      return;
    }
    _activeRepo = repo;
    // The session the repository's own connection is signed in with: a
    // sign-out its live events report ends only that one. The connection
    // provider may already hold a newer sign-in's (#1834).
    final sessionId = repo.appSessionId;

    _liveMessagesSub = repo.liveMessages.listen((msg) => _onLiveMessage(epoch, systemId, msg));
    _liveStatesSub = repo.liveStates.listen((conn) => _onLiveState(epoch, systemId, conn, sessionId));
    repo.startLive();

    await _loadFromServer(epoch, systemId, repo);
    if (epoch == _epoch) {
      unawaited(_flushOutbox());
    }
  }

  Future<void> _loadFromServer(int epoch, String systemId, ChatRepository repo) async {
    try {
      final viewer = await repo.viewer();
      if (epoch != _epoch || !ref.mounted) return;
      if (state.viewer.accountId.isNotEmpty && state.viewer.accountId != viewer.accountId) {
        await _cache.clearSystem(systemId);
        await ref.read(chatLocalNotifierProvider).cancelSystem(systemId);
        if (epoch != _epoch || !ref.mounted) return;
        state = state.copyWith(drafts: const {}, outbox: const []);
      }

      final show = state.show;
      final search = state.search.trim();
      final results = await Future.wait<Object?>([
        repo.listConversations(show: show, search: search.isEmpty ? null : search),
        repo.getUnread(),
        _tryOrNull(repo.getPreferences),
        _tryOrEmpty(() => repo.listPeople(limit: 100)),
        _tryOrEmpty(repo.listPresence),
        viewer.canViewExternal ? _tryOrEmpty(repo.listQuickReplies) : Future<List<ChatQuickReply>>.value(const []),
      ]);
      if (epoch != _epoch || !ref.mounted) return;

      final page = results[0]! as ChatConversationPage;
      final unread = results[1]! as ChatUnread;
      final prefs = results[2] as ChatPreferences?;
      final people = results[3]! as List<ChatPersonResult>;
      final presence = results[4]! as List<PresenceEntry>;
      final quickReplies = results[5]! as List<ChatQuickReply>;

      final sorted = sortChatConversations(page.items);
      state = state.copyWith(
        systemId: systemId,
        signedOut: false,
        conversations: sorted,
        total: page.total,
        loading: false,
        clearError: true,
        forbidden: false,
        offline: false,
        unread: unread,
        viewer: viewer,
        preferences: prefs ?? state.preferences,
        people: {for (final p in people) p.id: p},
        presenceByExtension: {for (final e in presence) e.number: e},
        quickReplies: quickReplies,
      );

      // Persist the unfiltered all-conversations snapshot for instant startup and offline display.
      if (show == ChatShowFilter.all && search.isEmpty) {
        await _persistSnapshot(systemId);
      }
    } on ApiException catch (e) {
      if (epoch != _epoch) return;
      if (e.signedOut) {
        state = state.copyWith(loading: false, signedOut: true, clearError: true);
        return;
      }
      if (e.status == 403) {
        state = state.copyWith(
          loading: false,
          forbidden: true,
          error: e.message.isNotEmpty ? e.message : null,
          clearError: e.message.isEmpty,
          conversations: const [],
        );
        return;
      }
      if (e.failure == ApiFailure.network) {
        _needsResyncOnOpen = true;
      }
      state = state.copyWith(
        loading: false,
        offline: e.failure == ApiFailure.network,
        error: e.message.isNotEmpty ? e.message : e.failure.name,
      );
    } on Object catch (e) {
      if (epoch != _epoch) return;
      _needsResyncOnOpen = true;
      state = state.copyWith(loading: false, offline: true, error: e.toString());
    }
  }

  Future<T?> _tryOrNull<T>(Future<T> Function() fn) async {
    try {
      return await fn();
    } on ApiException {
      return null;
    }
  }

  Future<List<T>> _tryOrEmpty<T>(Future<List<T>> Function() fn) async {
    try {
      return await fn();
    } on ApiException {
      return <T>[];
    }
  }

  Future<void> _persistSnapshot(String systemId) async {
    if (state.systemId != systemId || state.signedOut || state.forbidden) return;
    await _cache.writeSnapshot(
      systemId,
      ChatSystemSnapshot(
        conversations: state.conversations,
        unread: state.unread,
        viewer: state.viewer,
        preferences: state.preferences,
        people: state.people.values.toList(),
        presence: state.presenceByExtension.values.toList(),
        cachedAt: DateTime.now().toUtc().toIso8601String(),
      ),
    );
  }

  /// Pull-to-refresh or retry after error.
  Future<void> refresh() async {
    final systemId = state.systemId;
    final repo = _activeRepo;
    if (systemId == null || state.signedOut) return;
    if (repo == null) {
      final active = ref.read(activeSystemProvider);
      if (active != null && active.signedIn) {
        await _activate(active.id, signedIn: true, username: active.username);
      }
      return;
    }
    repo.reconnectLive();
    await _loadFromServer(_epoch, systemId, repo);
    await _flushOutbox();
  }

  /// Switches the filter chip (`all`, `team`, `external`, `waiting`, `mine`, `closed`).
  Future<void> setShowFilter(ChatShowFilter show) async {
    if (state.show == show) return;
    state = state.copyWith(show: show, loading: state.conversations.isEmpty);
    final systemId = state.systemId;
    final repo = _activeRepo;
    if (systemId == null || repo == null) return;
    await _loadFromServer(_epoch, systemId, repo);
  }

  /// Updates the search query (debounced against server, with offline cache fallback).
  void setSearchQuery(String query) {
    if (state.search == query) return;
    state = state.copyWith(search: query);
    _searchTimer?.cancel();
    final trimmed = query.trim();
    if (trimmed.isEmpty) {
      state = state.copyWith(searchResults: const [], searchLoading: false);
      final systemId = state.systemId;
      final repo = _activeRepo;
      if (systemId != null && repo != null) {
        unawaited(_loadFromServer(_epoch, systemId, repo));
      }
      return;
    }
    state = state.copyWith(searchLoading: true);
    _searchTimer = Timer(const Duration(milliseconds: 220), () {
      unawaited(_runSearch(_epoch, trimmed));
    });
  }

  Future<void> _runSearch(int epoch, String query) async {
    final systemId = state.systemId;
    final repo = _activeRepo;
    if (systemId == null || repo == null || epoch != _epoch) return;
    try {
      final results = await Future.wait<Object?>([
        repo.listConversations(show: state.show, search: query),
        repo.searchMessages(query, limit: 25),
      ]);
      if (epoch != _epoch || state.search.trim() != query) return;
      final convPage = results[0]! as ChatConversationPage;
      final msgPage = results[1]! as ChatSearchResultPage;
      state = state.copyWith(
        conversations: sortChatConversations(convPage.items),
        total: convPage.total,
        searchResults: msgPage.items,
        searchLoading: false,
        offline: false,
      );
    } on ApiException catch (e) {
      if (epoch != _epoch || state.search.trim() != query) return;
      if (e.failure == ApiFailure.network) {
        // Offline search fallback against the local per-system cache.
        final snapshot = await _cache.readSnapshot(systemId);
        final allConvs = snapshot?.conversations ?? state.conversations;
        final filtered = filterCachedConversations(allConvs, state.show, query, state.viewer.accountId);
        final cachedMessages = await _cache.readAllMessages(systemId);
        if (epoch != _epoch || state.search.trim() != query) return;
        state = state.copyWith(
          conversations: filtered,
          total: filtered.length,
          searchResults: searchCachedMessages(cachedMessages, allConvs, query),
          searchLoading: false,
          offline: true,
        );
      } else {
        state = state.copyWith(searchLoading: false);
      }
    }
  }

  /// Selects a conversation for the tablet split view.
  void selectConversation(String? id) {
    if (id == null) {
      state = state.copyWith(clearSelectedId: true);
    } else {
      state = state.copyWith(selectedId: id);
    }
  }

  /// Saves or clears the unsent draft text for one conversation on the active phone system.
  void setDraft(String conversationId, String text) {
    final systemId = state.systemId;
    if (systemId == null || state.signedOut) return;
    final next = Map<String, String>.of(state.drafts);
    if (text.isEmpty) {
      if (!next.containsKey(conversationId)) return;
      next.remove(conversationId);
    } else {
      if (next[conversationId] == text) return;
      next[conversationId] = text;
    }
    state = state.copyWith(drafts: Map.unmodifiable(next));
    unawaited(_cache.writeDraft(systemId, conversationId, text));
  }

  /// Adds a message to the ordered local outbox and sends it as soon as the server is reachable.
  Future<void> enqueueMessage({
    required String conversationId,
    required String body,
    ChatReplyRef? replyTo,
    List<ChatFile> attachments = const [],
  }) async {
    final systemId = state.systemId;
    if (systemId == null || state.signedOut) return;
    final item = OutboxMessage(
      clientId: 'm-${DateTime.now().millisecondsSinceEpoch}-${++_clientSeq}',
      conversationId: conversationId,
      body: body,
      createdAt: DateTime.now().toUtc().toIso8601String(),
      replyTo: replyTo,
      fileIds: [for (final a in attachments) a.id],
      attachments: attachments,
      status: OutboxStatus.queued,
    );
    final next = [...state.outbox, item];
    state = state.copyWith(outbox: List.unmodifiable(next));
    await _cache.writeOutbox(systemId, next);
    unawaited(_flushOutbox());
  }

  /// Cancels a queued or failed message in the local outbox so it is never sent.
  Future<void> cancelOutbox(String clientId) async {
    final systemId = state.systemId;
    if (systemId == null) return;
    final next = state.outbox.where((m) => m.clientId != clientId).toList();
    state = state.copyWith(outbox: List.unmodifiable(next));
    await _cache.writeOutbox(systemId, next);
  }

  /// Re-queues a failed outbox message and triggers an immediate send pass.
  Future<void> retryOutbox(String clientId) async {
    final systemId = state.systemId;
    if (systemId == null) return;
    final next = [
      for (final m in state.outbox)
        if (m.clientId == clientId) m.copyWith(status: OutboxStatus.queued, clearError: true) else m,
    ];
    state = state.copyWith(outbox: List.unmodifiable(next));
    await _cache.writeOutbox(systemId, next);
    unawaited(_flushOutbox());
  }

  Future<void> _flushOutbox() async {
    if (_flushingOutbox) return;
    final systemId = state.systemId;
    final repo = _activeRepo;
    final epoch = _epoch;
    if (systemId == null || repo == null || state.signedOut) return;
    _flushingOutbox = true;
    try {
      final checkedConvs = <String, List<ChatMessage>>{};
      while (epoch == _epoch && state.systemId == systemId) {
        final nextItem = state.outbox.where((m) => m.status == OutboxStatus.queued).firstOrNull;
        if (nextItem == null) {
          _pendingServerDedupe = false;
          break;
        }

        _updateOutboxItem(nextItem.clientId, (m) => m.copyWith(status: OutboxStatus.sending, clearError: true));
        try {
          if (_pendingServerDedupe && nextItem.clientId.isNotEmpty) {
            final existing = await _findExistingByClientId(
              systemId: systemId,
              repo: repo,
              conversationId: nextItem.conversationId,
              clientId: nextItem.clientId,
              cacheByConv: checkedConvs,
            );
            if (epoch != _epoch) return;
            if (existing != null) {
              final remaining = state.outbox.where((m) => m.clientId != nextItem.clientId).toList();
              state = state.copyWith(outbox: List.unmodifiable(remaining), offline: false);
              await _cache.writeOutbox(systemId, remaining);
              await _recordIncomingMessage(systemId, existing, fromSelfSend: true);
              continue;
            }
          }

          final sent = await repo.sendMessage(
            nextItem.conversationId,
            body: nextItem.body,
            replyToId: nextItem.replyTo?.id,
            fileIds: nextItem.fileIds.isEmpty ? null : nextItem.fileIds,
            clientId: nextItem.clientId,
          );
          if (epoch != _epoch) return;
          // Remove from outbox only if still present (user may have cancelled while in flight).
          final remaining = state.outbox.where((m) => m.clientId != nextItem.clientId).toList();
          state = state.copyWith(outbox: List.unmodifiable(remaining), offline: false);
          await _cache.writeOutbox(systemId, remaining);

          await _recordIncomingMessage(systemId, sent, fromSelfSend: true);
        } on ApiException catch (e) {
          if (epoch != _epoch) return;
          if (e.failure == ApiFailure.network) {
            // Leave queued in exact FIFO order until the connection returns.
            _pendingServerDedupe = true;
            _needsResyncOnOpen = true;
            _updateOutboxItem(nextItem.clientId, (m) => m.copyWith(status: OutboxStatus.queued));
            state = state.copyWith(offline: true);
            await _cache.writeOutbox(systemId, state.outbox);
            break;
          }
          _updateOutboxItem(
            nextItem.clientId,
            (m) => m.copyWith(status: OutboxStatus.failed, error: e.message.isNotEmpty ? e.message : e.failure.name),
          );
          await _cache.writeOutbox(systemId, state.outbox);
        } on Object {
          if (epoch != _epoch) return;
          _pendingServerDedupe = true;
          _needsResyncOnOpen = true;
          _updateOutboxItem(nextItem.clientId, (m) => m.copyWith(status: OutboxStatus.queued));
          state = state.copyWith(offline: true);
          await _cache.writeOutbox(systemId, state.outbox);
          break;
        }
      }
    } finally {
      _flushingOutbox = false;
      // The phone system was switched meanwhile: its own messages waited for this
      if (epoch != _epoch && ref.mounted) unawaited(_flushOutbox());
    }
  }

  Future<ChatMessage?> _findExistingByClientId({
    required String systemId,
    required ChatRepository repo,
    required String conversationId,
    required String clientId,
    required Map<String, List<ChatMessage>> cacheByConv,
  }) async {
    final local = await _cache.readMessages(systemId, conversationId);
    for (final m in local) {
      if (m.clientId == clientId) return m;
    }
    var serverRecent = cacheByConv[conversationId];
    if (serverRecent == null) {
      final page = await repo.listMessages(conversationId, limit: chatMessagePageSize);
      serverRecent = page.items;
      cacheByConv[conversationId] = serverRecent;
    }
    for (final m in serverRecent) {
      if (m.clientId == clientId) return m;
    }
    return null;
  }

  void _updateOutboxItem(String clientId, OutboxMessage Function(OutboxMessage) update) {
    final next = [for (final m in state.outbox) m.clientId == clientId ? update(m) : m];
    state = state.copyWith(outbox: List.unmodifiable(next));
  }

  void _scheduleResync(int epoch, String systemId) {
    if (_resyncScheduled) return;
    _resyncScheduled = true;
    scheduleMicrotask(() {
      _resyncScheduled = false;
      if (epoch != _epoch || !ref.mounted || state.systemId != systemId) return;
      final repo = _activeRepo;
      if (repo != null) {
        unawaited(_loadFromServer(epoch, systemId, repo));
      }
      _threadEvents.add(_ThreadResyncEvent(systemId));
    });
  }

  void _onLiveState(int epoch, String systemId, LiveConnection conn, String? sessionId) {
    if (epoch != _epoch || state.systemId != systemId) return;
    final previous = _liveStatus;
    _liveStatus = conn.status;
    if (conn.status == LiveStatus.open) {
      final shouldResync = _needsResyncOnOpen || previous == LiveStatus.waiting;
      _needsResyncOnOpen = false;
      state = state.copyWith(offline: false);
      unawaited(_flushOutbox());
      if (shouldResync) {
        _scheduleResync(epoch, systemId);
      }
    } else if (conn.status == LiveStatus.waiting) {
      _needsResyncOnOpen = true;
      state = state.copyWith(offline: true);
    } else if (conn.status == LiveStatus.signedOut) {
      state = state.copyWith(signedOut: true);
      unawaited(
        ref
            .read(phoneSystemsProvider.notifier)
            .markSignedOut(systemId, session: sessionId == null ? null : (sessionId: sessionId, keyId: '')),
      );
    }
  }

  void _onLiveMessage(int epoch, String systemId, LiveMessage msg) {
    if (epoch != _epoch || state.systemId != systemId) return;
    switch (msg.type) {
      case 'chat.message':
        final chat = msg.member('chat');
        final raw = chat?['message'];
        if (raw is! Map<String, Object?>) return;
        final message = ChatMessage.fromJson(raw);
        unawaited(_recordIncomingMessage(systemId, message));
      case 'chat.conversation':
        final chat = msg.member('chat');
        if (chat == null) return;
        final id = chat['conversation_id'] as String? ?? '';
        if (id.isEmpty) return;
        final gone = chat['gone'] as bool? ?? false;
        if (gone) {
          _removeConversationLocally(systemId, id);
          _threadEvents.add(_ThreadConversationEvent(systemId, id, gone: true));
        } else {
          unawaited(_reloadOneConversation(epoch, systemId, id));
        }
      case 'chat.read':
        final chat = msg.member('chat');
        if (chat == null) return;
        final convId = chat['conversation_id'] as String? ?? '';
        final accountId = chat['account_id'] as String? ?? '';
        final lastReadId = chat['last_read_id'] as String? ?? '';
        if (convId.isEmpty || accountId.isEmpty) return;
        if (accountId == state.viewer.accountId) {
          _applyReadLocally(systemId, convId, lastReadId);
          // Read on another device: nothing is new any longer
          unawaited(ref.read(chatLocalNotifierProvider).cancelConversation(systemId: systemId, conversationId: convId));
        }
        _threadEvents.add(_ThreadReadEvent(systemId, convId, accountId, lastReadId));
      case 'chat.typing':
        final chat = msg.member('chat');
        if (chat == null) return;
        final convId = chat['conversation_id'] as String? ?? '';
        final accountId = chat['account_id'] as String? ?? '';
        final name = chat['name'] as String? ?? '';
        if (convId.isEmpty || accountId.isEmpty || accountId == state.viewer.accountId) return;
        _threadEvents.add(_ThreadTypingEvent(systemId, convId, accountId, name));
      case 'chat.online':
        // The members list and the people picker show it at once (#524)
        final chat = msg.member('chat');
        final accountId = chat?['account_id'] as String? ?? '';
        final online = chat?['online'];
        if (accountId.isEmpty || online is! bool) return;
        final person = state.people[accountId];
        if (person != null && person.online != online) {
          state = state.copyWith(
            people: {
              ...state.people,
              accountId: personOnline(person, online: online),
            },
          );
        }
        _threadEvents.add(_ThreadOnlineEvent(systemId, accountId, online: online));
      case 'extension.presence':
        final raw = msg.member('extension');
        if (raw == null) return;
        final number = raw['extension'] as String? ?? raw['number'] as String? ?? '';
        if (number.isEmpty) return;
        final prev = state.presenceByExtension[number];
        final line = raw['state'] as String? ?? raw['line'] as String? ?? prev?.line ?? 'idle';
        final devices =
            (raw['registered_devices'] as num?)?.toInt() ??
            (raw['devices_online'] as num?)?.toInt() ??
            prev?.devicesOnline ??
            0;
        final entry = PresenceEntry(
          extensionId: raw['id'] as String? ?? raw['extension_id'] as String? ?? prev?.extensionId ?? '',
          number: number,
          name: raw['name'] as String? ?? prev?.name ?? '',
          departmentId: raw['department_id'] as String? ?? prev?.departmentId ?? '',
          departmentName: raw['department_name'] as String? ?? prev?.departmentName ?? '',
          numbers: prev?.numbers ?? const [],
          status: raw['status'] as String? ?? prev?.status ?? (devices > 0 ? 'available' : 'offline'),
          statusMessage: raw['status_message'] as String? ?? prev?.statusMessage ?? '',
          line: line,
          ringing: line == 'ringing',
          devicesOnline: devices,
          changedAt: msg.at?.toUtc().toIso8601String() ?? prev?.changedAt ?? '',
        );
        final next = Map<String, PresenceEntry>.of(state.presenceByExtension)..[number] = entry;
        state = state.copyWith(presenceByExtension: Map.unmodifiable(next));
      case LiveMessage.resync:
        _needsResyncOnOpen = false;
        _scheduleResync(epoch, systemId);
    }
  }

  Future<void> _recordIncomingMessage(String systemId, ChatMessage message, {bool fromSelfSend = false}) async {
    final seen = await appSeen(ref);
    // 1. Update per-system message cache immediately.
    final cached = await _cache.readMessages(systemId, message.conversationId);
    final updatedMessages = upsertChatMessage(cached, message);
    await _cache.writeMessages(systemId, message.conversationId, updatedMessages);
    // Another phone system is active by now: liveAlertsProvider says it
    if (state.systemId != systemId) return;
    final first = ref.read(saidChatsProvider).take(systemId, message.id);
    final me = state.viewer.accountId;

    if (!fromSelfSend && message.clientId.isNotEmpty && state.outbox.any((m) => m.clientId == message.clientId)) {
      final remaining = state.outbox.where((m) => m.clientId != message.clientId).toList();
      state = state.copyWith(outbox: List.unmodifiable(remaining));
      await _cache.writeOutbox(systemId, remaining);
    }

    // 2. Notify open thread controller.
    _threadEvents.add(_ThreadMessageEvent(systemId, message));

    // 3. Patch conversation row in the list (or fetch it if new to this view).
    final idx = state.conversations.indexWhere((c) => c.id == message.conversationId);
    final isOwn =
        fromSelfSend ||
        (message.author.kind == 'account' &&
            state.viewer.accountId.isNotEmpty &&
            message.author.id == state.viewer.accountId);
    final isOpenInForeground = seen && ref.read(chatOpenConversationProvider) == (systemId, message.conversationId);
    final isFreshNewMessage = !message.deleted && message.editedAt == null && !cached.any((m) => m.id == message.id);

    ChatConversation? matched;
    if (idx >= 0) {
      final conv = state.conversations[idx];
      final shouldReplaceLast = conv.lastMessage == null || compareChatIds(message.id, conv.lastMessage!.id) >= 0;
      final incrementUnread = !isOwn && !isOpenInForeground && isFreshNewMessage && message.author.kind != 'system';
      final patched = _copyConversation(
        conv,
        lastMessage: shouldReplaceLast ? _previewOf(message) : conv.lastMessage,
        lastMessageAt: shouldReplaceLast ? message.createdAt : conv.lastMessageAt,
        unreadCount: isOwn ? 0 : (conv.unreadCount + (incrementUnread ? 1 : 0)),
        lastReadId: isOwn ? message.id : conv.lastReadId,
      );
      matched = patched;
      final nextList = List<ChatConversation>.of(state.conversations)..[idx] = patched;
      final nextUnread = incrementUnread
          ? ChatUnread(
              conversations: conv.unreadCount == 0 ? state.unread.conversations + 1 : state.unread.conversations,
              messages: state.unread.messages + 1,
              waiting: state.unread.waiting,
            )
          : state.unread;
      state = state.copyWith(conversations: sortChatConversations(nextList), unread: nextUnread);
      if (state.show == ChatShowFilter.all && state.search.trim().isEmpty) {
        unawaited(_persistSnapshot(systemId));
      }
    } else if (_activeRepo != null) {
      matched = await _reloadOneConversation(_epoch, systemId, message.conversationId);
    }

    // 4. Show a local notification when a message arrives while the app is in the background.
    if (!fromSelfSend && isFreshNewMessage && !seen && first) {
      await ref
          .read(chatNotificationHandlerProvider)
          .handleBackgroundLiveMessage(systemId: systemId, message: message, conversation: matched, myAccountId: me);
    }
  }

  Future<ChatConversation?> _reloadOneConversation(int epoch, String systemId, String id) async {
    final repo = _activeRepo;
    if (repo == null || epoch != _epoch) return null;
    try {
      final results = await Future.wait<Object?>([repo.getConversation(id), repo.getUnread()]);
      if (epoch != _epoch || state.systemId != systemId) return null;
      final conv = results[0]! as ChatConversation;
      final unread = results[1]! as ChatUnread;
      _upsertConversationLocally(systemId, conv, unread: unread);
      _threadEvents.add(_ThreadConversationEvent(systemId, id, gone: false, conversation: conv));
      return conv;
    } on ApiException {
      return null;
    }
  }

  void _upsertConversationLocally(String systemId, ChatConversation conv, {ChatUnread? unread}) {
    if (state.systemId != systemId) return;
    final fits = conversationFitsFilter(conv, state.show, state.viewer.accountId);
    final list = List<ChatConversation>.of(state.conversations);
    final idx = list.indexWhere((c) => c.id == conv.id);
    if (!fits) {
      if (idx >= 0) list.removeAt(idx);
    } else if (idx >= 0) {
      list[idx] = conv;
    } else {
      list.add(conv);
    }
    state = state.copyWith(
      conversations: sortChatConversations(list),
      total: list.length,
      unread: unread ?? state.unread,
    );
    if (state.show == ChatShowFilter.all && state.search.trim().isEmpty) {
      unawaited(_persistSnapshot(systemId));
    }
  }

  void _removeConversationLocally(String systemId, String id) {
    if (state.systemId != systemId) return;
    final removed = state.conversations.where((c) => c.id == id).firstOrNull;
    final list = state.conversations.where((c) => c.id != id).toList();
    final nextUnread = removed != null && removed.unreadCount > 0
        ? ChatUnread(
            conversations: (state.unread.conversations - 1).clamp(0, 1 << 20),
            messages: (state.unread.messages - removed.unreadCount).clamp(0, 1 << 20),
            waiting: state.unread.waiting,
          )
        : state.unread;
    state = state.copyWith(
      conversations: list,
      total: list.length,
      unread: nextUnread,
      clearSelectedId: state.selectedId == id,
    );
    unawaited(_cache.deleteMessages(systemId, id));
    if (state.show == ChatShowFilter.all && state.search.trim().isEmpty) {
      unawaited(_persistSnapshot(systemId));
    }
  }

  void _applyReadLocally(String systemId, String conversationId, String lastReadId) {
    if (state.systemId != systemId) return;
    final idx = state.conversations.indexWhere((c) => c.id == conversationId);
    if (idx < 0) return;
    final conv = state.conversations[idx];
    final dropped = conv.unreadCount;
    if (dropped == 0 && conv.lastReadId == lastReadId) return;
    final patched = _copyConversation(
      conv,
      unreadCount: 0,
      lastReadId: lastReadId.isNotEmpty ? lastReadId : conv.lastReadId,
    );
    final nextList = List<ChatConversation>.of(state.conversations)..[idx] = patched;
    final nextUnread = dropped > 0
        ? ChatUnread(
            conversations: (state.unread.conversations - 1).clamp(0, 1 << 20),
            messages: (state.unread.messages - dropped).clamp(0, 1 << 20),
            waiting: state.unread.waiting,
          )
        : state.unread;
    state = state.copyWith(conversations: nextList, unread: nextUnread);
    if (state.show == ChatShowFilter.all && state.search.trim().isEmpty) {
      unawaited(_persistSnapshot(systemId));
    }
  }

  /// A reply from a notification went out or into the outbox on disk: the list and the outbox show it.
  Future<void> _onNotificationReply(ChatNotificationAction action) async {
    if (action.systemId != state.systemId) return;
    final diskOutbox = await _cache.readOutbox(action.systemId);
    if (action.systemId != state.systemId) return;
    final knownIds = {for (final m in state.outbox) m.clientId};
    final mergedOutbox = [
      ...state.outbox,
      for (final m in diskOutbox)
        if (!knownIds.contains(m.clientId)) m,
    ];
    if (mergedOutbox.length != state.outbox.length) {
      state = state.copyWith(outbox: List.unmodifiable(mergedOutbox));
    }
    await _reloadOneConversation(_epoch, action.systemId, action.conversationId);
  }

  /// Starts or opens a direct conversation with a colleague.
  Future<ChatConversation> startDirect(String accountId) async {
    final repo = _requireRepo();
    final conv = await repo.startDirect(accountId);
    _upsertConversationLocally(state.systemId!, conv);
    return conv;
  }

  /// Starts a group conversation with colleagues.
  Future<ChatConversation> startGroup({required String title, required List<String> accountIds}) async {
    final repo = _requireRepo();
    final conv = await repo.startGroup(title: title, accountIds: accountIds);
    _upsertConversationLocally(state.systemId!, conv);
    return conv;
  }

  /// Starts an SMS conversation to an external phone number.
  Future<ChatConversation> startSms({required String numberId, required String to, String? body}) async {
    final repo = _requireRepo();
    final conv = await repo.startSms(numberId: numberId, to: to, body: body);
    _upsertConversationLocally(state.systemId!, conv);
    return conv;
  }

  /// Lists people reachable for starting a conversation or adding to a group.
  Future<List<ChatPersonResult>> listPeople({String? search}) async {
    final repo = _activeRepo;
    if (repo == null) return state.people.values.toList();
    try {
      final people = await repo.listPeople(search: search, limit: 100);
      if (search == null || search.isEmpty) {
        state = state.copyWith(people: {for (final p in people) p.id: p});
      }
      return people;
    } on ApiException {
      return state.people.values.toList();
    }
  }

  /// Lists phone numbers that can send SMS.
  Future<List<ChatSMSNumber>> listSmsNumbers() async {
    final repo = _activeRepo;
    if (repo == null) return const [];
    try {
      return await repo.listSmsNumbers();
    } on ApiException {
      return const [];
    }
  }

  /// Updates a conversation in the list after a mutation in [ChatThreadController].
  void _onThreadConversationUpdated(String systemId, ChatConversation conv) {
    _upsertConversationLocally(systemId, conv);
  }

  void _onThreadConversationRemoved(String systemId, String conversationId) {
    _removeConversationLocally(systemId, conversationId);
  }

  void _onThreadReadMarked(String systemId, String conversationId, String lastReadId) {
    _applyReadLocally(systemId, conversationId, lastReadId);
  }

  ChatRepository _requireRepo() {
    final repo = _activeRepo;
    if (repo == null || state.systemId == null) {
      throw const ApiException(ApiFailure.network, message: 'Not connected');
    }
    return repo;
  }
}

/// Manages one open conversation: paging upwards, uploads, typing, read state and actions.
class ChatThreadController extends Notifier<ChatThreadState> {
  ChatThreadController(this.conversationId);

  final String conversationId;

  StreamSubscription<_ThreadEvent>? _eventSub;
  final Map<String, Timer> _typingTimers = {};
  final Set<String> _failedTempUploadPaths = {};
  DateTime? _lastTypingSent;
  int _uploadSeq = 0;
  int _epoch = 0;

  @override
  ChatThreadState build() {
    final platform = ref.read(chatPlatformProvider);
    final openFiles = ref.read(openChatFilesProvider);
    bool fileWaits() => state.pendingUploads.isNotEmpty;
    openFiles.add(fileWaits);
    ref.onDispose(() {
      openFiles.remove(fileWaits);
      _epoch++;
      unawaited(_eventSub?.cancel());
      for (final timer in _typingTimers.values) {
        timer.cancel();
      }
      _typingTimers.clear();
      for (final path in _failedTempUploadPaths) {
        unawaited(platform.deleteTemporaryFile(path));
      }
      _failedTempUploadPaths.clear();
    });

    final active = ref.watch(activeSystemProvider.select((s) => s == null ? null : (s.id, s.signedIn, s.username)));
    final listCtrl = ref.read(chatControllerProvider.notifier);
    final initialConv = ref.read(chatControllerProvider).conversations.where((c) => c.id == conversationId).firstOrNull;

    unawaited(_eventSub?.cancel());
    _eventSub = listCtrl._events.listen(_onThreadEvent);
    // Seen again: what came while another program or section was in front is read now
    void seen() {
      if (!state.loading) unawaited(_markSeen());
    }

    ref
      ..listen(chatForegroundProvider, (_, _) => seen())
      ..listen(chatOpenConversationProvider, (_, _) => seen());

    if (active != null && active.$2) {
      unawaited(_load(active.$1));
    }

    return ChatThreadState(
      conversationId: conversationId,
      conversation: initialConv,
      loading: active != null && active.$2,
    );
  }

  String? get _systemId => ref.read(activeSystemProvider)?.id;

  /// Whether this conversation is in front, also below a locked screen.
  bool get _inFront =>
      ref.read(chatForegroundProvider) && ref.read(chatOpenConversationProvider) == (_systemId, conversationId);

  bool _awaitsUnlock = false;

  /// Marks it read up to [lastReadId] if the person has it in front of them: on a locked
  /// screen once that is unlocked and it still is.
  Future<void> _markSeen([String? lastReadId]) async {
    if (!_inFront || _awaitsUnlock) return;
    final lock = ref.read(screenLockProvider);
    if (await lock.locked()) {
      _awaitsUnlock = true;
      final unlocked = await lock.unlocked(() => ref.mounted && _inFront);
      if (!ref.mounted) return;
      _awaitsUnlock = false;
      return unlocked ? _markSeen() : null;
    }
    if (ref.mounted && _inFront) await markRead(lastReadId);
  }

  ChatCacheStore get _cache => ref.read(chatCacheStoreProvider);

  Future<ChatRepository?> _repo() async {
    final id = _systemId;
    if (id == null) return null;
    final system = ref.read(activeSystemProvider);
    if (system == null || !system.signedIn) return null;
    return ref.read(chatSystemRepositoryProvider(id).future);
  }

  Future<void> _load(String systemId) async {
    final epoch = ++_epoch;

    // 1. Show cached messages immediately on open / offline.
    final cached = await _cache.readMessages(systemId, conversationId);
    if (epoch != _epoch) return;
    if (cached.isNotEmpty) {
      state = state.copyWith(messages: cached, loading: false);
    }

    final repo = await _repo();
    if (epoch != _epoch) return;
    if (repo == null) {
      state = state.copyWith(loading: false);
      return;
    }

    try {
      final results = await Future.wait<Object?>([
        repo.getConversation(conversationId),
        repo.listMessages(conversationId, limit: chatMessagePageSize),
        _loadMembersBestEffort(repo),
      ]);
      if (epoch != _epoch) return;

      final conv = results[0]! as ChatConversation;
      final page = results[1]! as ChatMessagePage;
      final members = results[2]! as List<ChatMember>;
      final myId = ref.read(chatControllerProvider).viewer.accountId;

      final readMarks = Map<String, String>.of(state.readMarks);
      for (final m in members) {
        if (m.id != myId && m.lastReadId.isNotEmpty) {
          readMarks[m.id] = m.lastReadId;
        }
      }

      // Merge fetched page (newest first on server -> oldest first here) cleanly.
      final ordered = prependChatPage(const [], page.items);
      state = state.copyWith(
        conversation: conv,
        messages: ordered,
        hasMore: page.hasMore,
        loading: false,
        clearError: true,
        forbidden: false,
        members: members,
        membersLoaded: true,
        readMarks: Map.unmodifiable(readMarks),
      );
      ref.read(chatControllerProvider.notifier)._onThreadConversationUpdated(systemId, conv);
      await _cache.writeMessages(systemId, conversationId, ordered);

      if (ordered.isNotEmpty) unawaited(_markSeen(ordered.last.id));
    } on ApiException catch (e) {
      if (epoch != _epoch) return;
      if (e.status == 403) {
        state = state.copyWith(
          loading: false,
          forbidden: true,
          error: e.message.isNotEmpty ? e.message : null,
          clearError: e.message.isEmpty,
        );
        return;
      }
      if (e.status == 404) {
        state = state.copyWith(loading: false, gone: true, clearError: true);
        return;
      }
      state = state.copyWith(loading: false, error: e.message.isNotEmpty ? e.message : e.failure.name);
    } on Object catch (e) {
      if (epoch != _epoch) return;
      state = state.copyWith(loading: false, error: e.toString());
    }
  }

  Future<List<ChatMember>> _loadMembersBestEffort(ChatRepository repo) async {
    try {
      return await repo.listMembers(conversationId);
    } on ApiException {
      return const [];
    }
  }

  /// Retries loading the conversation after an error.
  Future<void> reload() async {
    final id = _systemId;
    if (id == null) return;
    state = state.copyWith(loading: state.messages.isEmpty, clearError: true);
    await _load(id);
  }

  /// Loads the next older page of messages upwards (`offset = messages.length`).
  Future<void> loadOlder() async {
    if (state.loadingOlder || !state.hasMore) return;
    final systemId = _systemId;
    final repo = await _repo();
    if (systemId == null || repo == null) return;
    state = state.copyWith(loadingOlder: true, clearActionError: true);
    final epoch = _epoch;
    try {
      final page = await repo.listMessages(conversationId, limit: chatMessagePageSize, offset: state.messages.length);
      if (epoch != _epoch) return;
      final merged = prependChatPage(state.messages, page.items);
      state = state.copyWith(messages: merged, hasMore: page.hasMore, loadingOlder: false);
      await _cache.writeMessages(systemId, conversationId, merged);
    } on ApiException catch (e) {
      if (epoch != _epoch) return;
      state = state.copyWith(loadingOlder: false, actionError: e.message);
    }
  }

  /// Catches up on messages created after the newest confirmed message (after reconnect/resync).
  Future<void> catchUp() async {
    final systemId = _systemId;
    final repo = await _repo();
    if (systemId == null || repo == null) return;
    final epoch = _epoch;
    var afterId = state.messages.isEmpty ? null : state.messages.last.id;
    try {
      const limit = 100;
      List<ChatMessage> merged;
      while (true) {
        final page = await repo.listMessages(conversationId, afterId: afterId, limit: limit);
        if (epoch != _epoch) return;
        merged = state.messages;
        for (final m in page.items) {
          merged = upsertChatMessage(merged, m);
        }
        state = state.copyWith(messages: merged);
        // After an id the server answers the oldest first, and never says that there are more
        if (afterId == null || page.items.length < limit || page.items.last.id == afterId) break;
        afterId = page.items.last.id;
      }
      await _cache.writeMessages(systemId, conversationId, merged);
      if (merged.isNotEmpty) {
        unawaited(_markSeen(merged.last.id));
      }
    } on ApiException {
      // Next reconnect will try again.
    }
  }

  /// Marks this conversation read up to [lastReadId].
  Future<void> markRead([String? lastReadId]) async {
    final systemId = _systemId;
    final repo = await _repo();
    if (systemId == null || repo == null) return;
    final target = lastReadId ?? (state.messages.isEmpty ? null : state.messages.last.id);
    if (target == null || target.isEmpty) return;
    final conv = state.conversation;
    if (conv != null && conv.unreadCount == 0 && conv.lastReadId == target) {
      return ref.read(chatLocalNotifierProvider).cancelConversation(systemId: systemId, conversationId: conversationId);
    }
    try {
      final mark = await repo.markRead(conversationId, lastReadId: target);
      if (state.conversation != null) {
        state = state.copyWith(conversation: _copyConversation(state.conversation!, unreadCount: 0, lastReadId: mark));
      }
      ref.read(chatControllerProvider.notifier)._onThreadReadMarked(systemId, conversationId, mark);
      await ref.read(chatLocalNotifierProvider).cancelConversation(systemId: systemId, conversationId: conversationId);
    } on ApiException {
      // Best-effort while offline.
    }
  }

  /// Sends a new message (or saves an edit when [ChatThreadState.editing] is set).
  /// False when the edit was not saved: its text stays with the person.
  Future<bool> submitText(String rawText) async {
    final text = rawText.trim();
    final editing = state.editing;
    if (editing != null) return text.isNotEmpty && await saveEdit(editing.id, text);

    final uploaded = [
      for (final u in state.pendingUploads)
        if (u.status == AttachmentUploadStatus.uploaded && u.uploaded != null) u.uploaded!,
    ];
    if (text.isEmpty && uploaded.isEmpty) return false;

    final reply = state.replyTo;
    final replyRef = reply == null
        ? null
        : ChatReplyRef(
            id: reply.id,
            authorName: reply.author.name,
            preview: reply.deleted ? '' : (reply.body.length > 140 ? reply.body.substring(0, 140) : reply.body),
            deleted: reply.deleted,
          );

    state = state.copyWith(clearReplyTo: true, pendingUploads: const [], clearActionError: true);
    ref.read(chatControllerProvider.notifier).setDraft(conversationId, '');

    await ref
        .read(chatControllerProvider.notifier)
        .enqueueMessage(conversationId: conversationId, body: text, replyTo: replyRef, attachments: uploaded);
    return true;
  }

  void startReply(ChatMessage message) => state = state.copyWith(replyTo: message, clearEditing: true);

  void clearReply() => state = state.copyWith(clearReplyTo: true);

  void startEdit(ChatMessage message) => state = state.copyWith(editing: message, clearReplyTo: true);

  void clearEdit() => state = state.copyWith(clearEditing: true);

  Future<bool> saveEdit(String messageId, String body) async {
    final systemId = _systemId;
    final repo = await _repo();
    if (systemId == null || repo == null) {
      state = state.copyWith(actionError: '');
      return false;
    }
    try {
      final updated = await repo.editMessage(messageId, body);
      final next = upsertChatMessage(state.messages, updated);
      state = state.copyWith(messages: next, clearEditing: true, clearActionError: true);
      await _cache.writeMessages(systemId, conversationId, next);
      return true;
    } on ApiException catch (e) {
      state = state.copyWith(actionError: e.message);
      return false;
    }
  }

  Future<void> deleteMessage(String messageId) async {
    final systemId = _systemId;
    final repo = await _repo();
    if (systemId == null || repo == null) return;
    try {
      final updated = await repo.deleteMessage(messageId);
      final next = upsertChatMessage(state.messages, updated);
      state = state.copyWith(messages: next, clearActionError: true);
      await _cache.writeMessages(systemId, conversationId, next);
    } on ApiException catch (e) {
      state = state.copyWith(actionError: e.message);
    }
  }

  /// Sends a throttled typing indicator (at most once every 3 seconds).
  void notifyTyping() {
    final now = DateTime.now();
    if (_lastTypingSent != null && now.difference(_lastTypingSent!) < const Duration(seconds: 3)) {
      return;
    }
    _lastTypingSent = now;
    unawaited(_sendTypingNow());
  }

  Future<void> _sendTypingNow() async {
    final repo = await _repo();
    if (repo == null) return;
    try {
      await repo.sendTyping(conversationId);
    } on ApiException {
      // Typing is best-effort.
    }
  }

  /// Validates [files] against the server's limits and starts uploading them with progress.
  /// Returns a validation problem if one of the files cannot be attached, or null if accepted.
  AttachmentProblem? stageFiles(List<ChatPickedFile> files) {
    final prefs = ref.read(chatControllerProvider).preferences;
    final platform = ref.read(chatPlatformProvider);
    var count = state.pendingUploads.length;
    final accepted = <PendingUpload>[];

    for (final file in files) {
      final problem = validateAttachment(
        fileName: file.name,
        sizeBytes: file.sizeBytes,
        maxFileBytes: prefs?.maxFileBytes ?? 25 * 1024 * 1024,
        allowedExtensions: prefs?.fileTypes ?? const [],
        currentCount: count,
      );
      if (problem != null) {
        for (final f in files) {
          unawaited(platform.deleteTemporaryFile(f.path));
        }
        return problem;
      }
      count++;
      accepted.add(PendingUpload(localId: 'u-${DateTime.now().millisecondsSinceEpoch}-${++_uploadSeq}', file: file));
    }
    if (accepted.isEmpty) return null;

    state = state.copyWith(pendingUploads: [...state.pendingUploads, ...accepted], clearActionError: true);
    for (final item in accepted) {
      unawaited(_uploadOne(item.localId, item.file));
    }
    return null;
  }

  Future<void> _uploadOne(String localId, ChatPickedFile file) async {
    final epoch = _epoch;
    final platform = ref.read(chatPlatformProvider);
    final repo = await _repo();
    if (repo == null) {
      if (epoch != _epoch) {
        unawaited(platform.deleteTemporaryFile(file.path));
        return;
      }
      _failedTempUploadPaths.add(file.path);
      _patchUpload(localId, (u) => u.copyWith(status: AttachmentUploadStatus.failed, error: 'Offline'));
      return;
    }
    try {
      final uploaded = await repo.uploadFile(
        file,
        onProgress: (p) {
          if (epoch != _epoch) return;
          _patchUpload(localId, (u) => u.copyWith(progress: p));
        },
      );
      _failedTempUploadPaths.remove(file.path);
      unawaited(platform.deleteTemporaryFile(file.path));
      if (epoch != _epoch) return;
      _patchUpload(
        localId,
        (u) => u.copyWith(status: AttachmentUploadStatus.uploaded, progress: 1, uploaded: uploaded, clearError: true),
      );
    } on FormatException catch (e) {
      if (file.stripMetadata) {
        unawaited(platform.deleteTemporaryFile(file.path));
        if (epoch != _epoch) return;
        _patchUpload(
          localId,
          (u) => u.copyWith(status: AttachmentUploadStatus.failed, error: photoUnsupportedUploadError),
        );
        return;
      }
      if (epoch != _epoch) {
        unawaited(platform.deleteTemporaryFile(file.path));
        return;
      }
      _failedTempUploadPaths.add(file.path);
      _patchUpload(localId, (u) => u.copyWith(status: AttachmentUploadStatus.failed, error: e.toString()));
    } on ApiException catch (e) {
      if (epoch != _epoch) {
        unawaited(platform.deleteTemporaryFile(file.path));
        return;
      }
      _failedTempUploadPaths.add(file.path);
      _patchUpload(
        localId,
        (u) =>
            u.copyWith(status: AttachmentUploadStatus.failed, error: e.message.isNotEmpty ? e.message : e.failure.name),
      );
    } on Object catch (e) {
      if (epoch != _epoch) {
        unawaited(platform.deleteTemporaryFile(file.path));
        return;
      }
      _failedTempUploadPaths.add(file.path);
      _patchUpload(localId, (u) => u.copyWith(status: AttachmentUploadStatus.failed, error: e.toString()));
    }
  }

  /// Retries one failed attachment upload.
  void retryUpload(String localId) {
    final item = state.pendingUploads.where((u) => u.localId == localId).firstOrNull;
    if (item == null) return;
    _failedTempUploadPaths.remove(item.file.path);
    _patchUpload(localId, (u) => u.copyWith(status: AttachmentUploadStatus.uploading, progress: 0, clearError: true));
    unawaited(_uploadOne(localId, item.file));
  }

  /// Removes a staged or failed upload from the composer.
  void removeUpload(String localId) {
    final removed = state.pendingUploads.where((u) => u.localId == localId).firstOrNull;
    if (removed != null) {
      _failedTempUploadPaths.remove(removed.file.path);
      unawaited(ref.read(chatPlatformProvider).deleteTemporaryFile(removed.file.path));
    }
    state = state.copyWith(pendingUploads: state.pendingUploads.where((u) => u.localId != localId).toList());
  }

  void _patchUpload(String localId, PendingUpload Function(PendingUpload) update) {
    final next = [for (final u in state.pendingUploads) u.localId == localId ? update(u) : u];
    state = state.copyWith(pendingUploads: next);
  }

  /// Returns local bytes and cached path for a received file attachment, downloading once per phone system.
  Future<(String path, Uint8List bytes)> loadAttachment(ChatFile file) async {
    final systemId = _systemId;
    if (systemId == null) {
      throw const ApiException(ApiFailure.network, message: 'Signed out');
    }
    final cachedPath = await _cache.cachedFilePath(systemId, file.id, file.name);
    if (cachedPath != null) {
      final bytes = await _cache.readFile(systemId, file.id, file.name);
      if (bytes != null) return (cachedPath, bytes);
    }
    final repo = await _repo();
    if (repo == null) {
      throw const ApiException(ApiFailure.network, message: 'Offline');
    }
    final bytes = await repo.downloadFile(file);
    final savedPath = await _cache.writeFile(systemId, file.id, file.name, bytes);
    return (savedPath, bytes);
  }

  Future<bool> toggleMute() async {
    final conv = state.conversation;
    final systemId = _systemId;
    final repo = await _repo();
    if (conv == null || systemId == null || repo == null) return false;
    try {
      final updated = await repo.updateConversation(conversationId, muted: !conv.muted);
      state = state.copyWith(conversation: updated, clearActionError: true);
      ref.read(chatControllerProvider.notifier)._onThreadConversationUpdated(systemId, updated);
      return true;
    } on ApiException catch (e) {
      state = state.copyWith(actionError: e.message);
      return false;
    }
  }

  Future<bool> rename(String title) async {
    final systemId = _systemId;
    final repo = await _repo();
    if (systemId == null || repo == null) return false;
    try {
      final updated = await repo.updateConversation(conversationId, title: title.trim());
      state = state.copyWith(conversation: updated, clearActionError: true);
      ref.read(chatControllerProvider.notifier)._onThreadConversationUpdated(systemId, updated);
      return true;
    } on ApiException catch (e) {
      state = state.copyWith(actionError: e.message);
      return false;
    }
  }

  Future<bool> take() async {
    final systemId = _systemId;
    final repo = await _repo();
    if (systemId == null || repo == null) return false;
    try {
      final updated = await repo.takeConversation(conversationId);
      state = state.copyWith(conversation: updated, clearActionError: true);
      ref.read(chatControllerProvider.notifier)._onThreadConversationUpdated(systemId, updated);
      return true;
    } on ApiException catch (e) {
      state = state.copyWith(actionError: e.message);
      return false;
    }
  }

  /// Declines a chat the queue offers the viewer: the offer moves on and the
  /// chat leaves the viewer's list, as in the console. Answers true when it
  /// left, so the caller closes the thread.
  Future<bool> decline() async {
    final systemId = _systemId;
    final repo = await _repo();
    if (systemId == null || repo == null) return false;
    try {
      final updated = await repo.declineConversation(conversationId);
      if (updated.can.write) {
        state = state.copyWith(conversation: updated, clearActionError: true);
        ref.read(chatControllerProvider.notifier)._onThreadConversationUpdated(systemId, updated);
        return false;
      }
      state = state.copyWith(gone: true, clearActionError: true);
      ref.read(chatControllerProvider.notifier)._onThreadConversationRemoved(systemId, conversationId);
      return true;
    } on ApiException catch (e) {
      state = state.copyWith(actionError: e.message);
      return false;
    }
  }

  Future<bool> transfer({String? accountId, Destination? destination}) async {
    final systemId = _systemId;
    final repo = await _repo();
    if (systemId == null || repo == null) return false;
    try {
      final updated = await repo.transferConversation(conversationId, accountId: accountId, destination: destination);
      state = state.copyWith(conversation: updated, clearActionError: true);
      ref.read(chatControllerProvider.notifier)._onThreadConversationUpdated(systemId, updated);
      return true;
    } on ApiException catch (e) {
      state = state.copyWith(actionError: e.message);
      return false;
    }
  }

  Future<bool> close({String? transcriptTo}) async {
    final systemId = _systemId;
    final repo = await _repo();
    if (systemId == null || repo == null) return false;
    try {
      final closed = await repo.closeConversation(conversationId, transcriptTo: transcriptTo);
      final conv = _conversationFromClosed(closed);
      state = state.copyWith(conversation: conv, clearActionError: true);
      ref.read(chatControllerProvider.notifier)._onThreadConversationUpdated(systemId, conv);
      return true;
    } on ApiException catch (e) {
      state = state.copyWith(actionError: e.message);
      return false;
    }
  }

  Future<bool> reopen() async {
    final systemId = _systemId;
    final repo = await _repo();
    if (systemId == null || repo == null) return false;
    try {
      final updated = await repo.reopenConversation(conversationId);
      state = state.copyWith(conversation: updated, clearActionError: true);
      ref.read(chatControllerProvider.notifier)._onThreadConversationUpdated(systemId, updated);
      return true;
    } on ApiException catch (e) {
      state = state.copyWith(actionError: e.message);
      return false;
    }
  }

  Future<bool> leave() async {
    final systemId = _systemId;
    final myId = ref.read(chatControllerProvider).viewer.accountId;
    final repo = await _repo();
    if (systemId == null || myId.isEmpty || repo == null) return false;
    try {
      await repo.removeMember(conversationId, myId);
      state = state.copyWith(gone: true, clearActionError: true);
      ref.read(chatControllerProvider.notifier)._onThreadConversationRemoved(systemId, conversationId);
      return true;
    } on ApiException catch (e) {
      state = state.copyWith(actionError: e.message);
      return false;
    }
  }

  Future<bool> deleteConversation() async {
    final systemId = _systemId;
    final repo = await _repo();
    if (systemId == null || repo == null) return false;
    try {
      await repo.deleteConversation(conversationId);
      state = state.copyWith(gone: true, clearActionError: true);
      ref.read(chatControllerProvider.notifier)._onThreadConversationRemoved(systemId, conversationId);
      return true;
    } on ApiException catch (e) {
      state = state.copyWith(actionError: e.message);
      return false;
    }
  }

  Future<bool> addMember(String accountId) async {
    final repo = await _repo();
    if (repo == null) return false;
    try {
      final members = await repo.addMember(conversationId, accountId);
      state = state.copyWith(members: members, membersLoaded: true, clearActionError: true);
      return true;
    } on ApiException catch (e) {
      state = state.copyWith(actionError: e.message);
      return false;
    }
  }

  Future<bool> setMemberRole(String accountId, String role) async {
    final repo = await _repo();
    if (repo == null) return false;
    try {
      final members = await repo.setMemberRole(conversationId, accountId, role);
      state = state.copyWith(members: members, membersLoaded: true, clearActionError: true);
      return true;
    } on ApiException catch (e) {
      state = state.copyWith(actionError: e.message);
      return false;
    }
  }

  Future<bool> removeMember(String accountId) async {
    final repo = await _repo();
    if (repo == null) return false;
    try {
      await repo.removeMember(conversationId, accountId);
      state = state.copyWith(members: state.members.where((m) => m.id != accountId).toList(), clearActionError: true);
      return true;
    } on ApiException catch (e) {
      state = state.copyWith(actionError: e.message);
      return false;
    }
  }

  void clearActionError() => state = state.copyWith(clearActionError: true);

  void _onThreadEvent(_ThreadEvent event) {
    if (event.systemId != _systemId) return;
    switch (event) {
      case _ThreadMessageEvent(:final message):
        if (message.conversationId != conversationId) return;
        final next = upsertChatMessage(state.messages, message);
        // Clear typing for the sender once their message arrives.
        final typing = Map<String, TypingPerson>.of(state.typing);
        if (message.author.kind == 'account' && typing.remove(message.author.id) != null) {
          _typingTimers.remove(message.author.id)?.cancel();
        }
        state = state.copyWith(messages: next, typing: Map.unmodifiable(typing));
        unawaited(_markSeen(message.id));
      case _ThreadReadEvent(:final conversationId, :final accountId, :final lastReadId):
        if (conversationId != this.conversationId) return;
        final myId = ref.read(chatControllerProvider).viewer.accountId;
        if (accountId == myId || lastReadId.isEmpty) return;
        final next = Map<String, String>.of(state.readMarks)..[accountId] = lastReadId;
        state = state.copyWith(readMarks: Map.unmodifiable(next));
      case _ThreadTypingEvent(:final conversationId, :final accountId, :final name):
        if (conversationId != this.conversationId) return;
        final until = ref.read(chatClockProvider)().add(const Duration(seconds: 6));
        final next = Map<String, TypingPerson>.of(state.typing)
          ..[accountId] = TypingPerson(accountId: accountId, name: name, until: until);
        state = state.copyWith(typing: Map.unmodifiable(next));
        _typingTimers[accountId]?.cancel();
        _typingTimers[accountId] = Timer(const Duration(seconds: 6), () {
          _typingTimers.remove(accountId);
          final updated = Map<String, TypingPerson>.of(state.typing)..remove(accountId);
          state = state.copyWith(typing: Map.unmodifiable(updated));
        });
      case _ThreadConversationEvent(:final conversationId, :final gone, :final conversation):
        if (conversationId != this.conversationId) return;
        if (gone) {
          state = state.copyWith(gone: true);
        } else if (conversation != null) {
          state = state.copyWith(conversation: conversation);
        }
      case _ThreadResyncEvent():
        unawaited(catchUp());
      case _ThreadOnlineEvent(:final accountId, :final online):
        if (!state.members.any((m) => m.id == accountId && m.online != online)) return;
        state = state.copyWith(
          members: [for (final m in state.members) m.id == accountId ? memberOnline(m, online: online) : m],
        );
    }
  }
}

ChatPreview _previewOf(ChatMessage m) => ChatPreview(
  id: m.id,
  authorName: m.author.name,
  text: m.deleted ? '' : m.body,
  system: m.system,
  files: m.attachments.length,
  deleted: m.deleted,
  createdAt: m.createdAt,
);

ChatConversation _conversationFromClosed(ChatConversationClosed c) => ChatConversation(
  id: c.id,
  kind: c.kind,
  title: c.title,
  departmentId: c.departmentId,
  state: c.state,
  channel: c.channel,
  channelAddress: c.channelAddress,
  contact: c.contact,
  peer: c.peer,
  assignee: c.assignee,
  destination: c.destination,
  destinationName: c.destinationName,
  offeredTo: c.offeredTo,
  offeredToMe: c.offeredToMe,
  memberCount: c.memberCount,
  role: c.role,
  muted: c.muted,
  lastMessage: c.lastMessage,
  lastMessageAt: c.lastMessageAt,
  unreadCount: c.unreadCount,
  lastReadId: c.lastReadId,
  closedAt: c.closedAt,
  can: c.can,
  createdAt: c.createdAt,
  updatedAt: c.updatedAt,
);

ChatConversation _copyConversation(
  ChatConversation c, {
  ChatPreview? lastMessage,
  String? lastMessageAt,
  int? unreadCount,
  String? lastReadId,
}) => ChatConversation(
  id: c.id,
  kind: c.kind,
  title: c.title,
  departmentId: c.departmentId,
  state: c.state,
  channel: c.channel,
  channelAddress: c.channelAddress,
  contact: c.contact,
  peer: c.peer,
  assignee: c.assignee,
  destination: c.destination,
  destinationName: c.destinationName,
  offeredTo: c.offeredTo,
  offeredToMe: c.offeredToMe,
  memberCount: c.memberCount,
  role: c.role,
  muted: c.muted,
  lastMessage: lastMessage ?? c.lastMessage,
  lastMessageAt: lastMessageAt ?? c.lastMessageAt,
  unreadCount: unreadCount ?? c.unreadCount,
  lastReadId: lastReadId ?? c.lastReadId,
  closedAt: c.closedAt,
  can: c.can,
  createdAt: c.createdAt,
  updatedAt: c.updatedAt,
);
