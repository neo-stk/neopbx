import 'dart:async';

import 'package:flutter/services.dart';
import 'package:material_ui/material_ui.dart';

import '../../core/api/api_caller.dart';
import '../../core/api/generated/neopbx_api.g.dart';
import 'chat_cache.dart';
import 'chat_logic.dart';
import 'chat_models.dart';
import 'chat_repository.dart';

/// The conversation id of a voicemail notification: tapping it opens the
/// Voicemail tab instead of a chat (a push wake for a new voicemail).
const voicemailNotificationConversation = 'neopbx-voicemail';

/// The notification "conversation" of faxes: a tap opens Fax.
const faxNotificationConversation = 'neopbx-fax';

/// The notification that shows how far a fax sent from here is.
const faxProgressNotificationConversation = 'neopbx-fax-progress';

/// The start of the conversation id of a notification that somebody waits to
/// be let into a meeting; the meeting's id follows. A tap shows who waits.
const knockNotificationConversation = 'neopbx-knock-';

/// The conversation id of a notification about a call that ended while the
/// phone was offline (#870): tapping it opens Recent.
const missedCallNotificationConversation = 'neopbx-missed-call';

/// Content of a local notification shown for an incoming chat message.
@immutable
class ChatLocalNotification {
  const ChatLocalNotification({
    required this.systemId,
    required this.conversationId,
    required this.title,
    required this.body,
    this.senderName = '',
    this.messageId = '',
    this.replyLabel = 'Reply',
    this.replyHint = 'Write a reply',
    this.readLabel = '',
    this.channelName = 'Chat messages',
    this.publicBody = 'New message',
    this.hidePreview = false,
    this.canReply = true,
  });

  final String systemId;
  final String conversationId;
  final String title;
  final String body;
  final String senderName;
  final String messageId;
  final String replyLabel;
  final String replyHint;

  /// The mark-as-read action Android Auto needs to read messages aloud;
  /// empty leaves it out.
  final String readLabel;
  final String channelName;
  final String publicBody;
  final bool hidePreview;

  /// Not a chat message when false: no reply and no mark-as-read.
  final bool canReply;

  Map<String, Object?> toMap() => {
    'systemId': systemId,
    'conversationId': conversationId,
    'title': title,
    'body': body,
    'senderName': senderName,
    'messageId': messageId,
    'replyLabel': replyLabel,
    'replyHint': replyHint,
    'readLabel': readLabel,
    'channelName': channelName,
    'publicBody': publicBody,
    'hidePreview': hidePreview,
    'canReply': canReply,
  };
}

/// What the person did from a chat notification.
enum ChatNotificationActionKind { open, reply, read }

/// An interaction delivered back from the OS notification shade.
@immutable
class ChatNotificationAction {
  const ChatNotificationAction.open({required this.systemId, required this.conversationId})
    : kind = ChatNotificationActionKind.open,
      replyText = '',
      keptId = '';

  const ChatNotificationAction.reply({
    required this.systemId,
    required this.conversationId,
    required this.replyText,
    this.keptId = '',
  }) : kind = ChatNotificationActionKind.reply;

  /// Marked as read from the notification (Android Auto does it when it reads
  /// the message aloud).
  const ChatNotificationAction.read({required this.systemId, required this.conversationId, this.keptId = ''})
    : kind = ChatNotificationActionKind.read,
      replyText = '';

  final ChatNotificationActionKind kind;
  final String systemId;
  final String conversationId;
  final String replyText;

  /// Android keeps a reply and a read mark under this id until
  /// [ChatLocalNotifier.actionDone]; empty elsewhere.
  final String keptId;
}

/// Shows and cancels local OS notifications with inline reply support.
abstract interface class ChatLocalNotifier {
  Stream<ChatNotificationAction> get actions;

  Future<void> initialize({required String channelName, required String replyLabel, required String replyHint});

  Future<void> showMessage(ChatLocalNotification notification);

  Future<void> cancelConversation({required String systemId, required String conversationId});

  Future<void> cancelSystem(String systemId);

  /// [action] is dealt with: the phone need not keep it any longer.
  Future<void> actionDone(ChatNotificationAction action);

  Future<void> dispose();
}

/// Native [ChatLocalNotifier] over `org.neopbx.app/chat_notifications`.
class PlatformChatLocalNotifier implements ChatLocalNotifier {
  PlatformChatLocalNotifier() {
    channel.setMethodCallHandler(_onNativeCall);
    unawaited(_takeKept());
  }

  static const channel = MethodChannel('org.neopbx.app/chat_notifications');

  final _actions = StreamController<ChatNotificationAction>.broadcast();
  final _taken = <String>{};
  bool _initialized = false;

  @override
  Stream<ChatNotificationAction> get actions => _actions.stream;

  /// What the person did in a notification while the app was closed. Android
  /// keeps it until it is done, so it survives the end of the app.
  Future<void> _takeKept() async {
    final List<Object?> kept;
    try {
      kept = await channel.invokeListMethod<Object?>('keptActions') ?? const [];
    } on MissingPluginException {
      return; // Only Android keeps them.
    } on PlatformException {
      return;
    }
    for (final action in kept.whereType<Map<Object?, Object?>>()) {
      if (_taken.add('${action['id']}')) await _onNativeCall(MethodCall('${action['method']}', action));
    }
  }

  @override
  Future<void> actionDone(ChatNotificationAction action) async {
    if (action.keptId.isEmpty) return;
    try {
      await channel.invokeMethod<void>('actionDone', {'id': action.keptId});
    } on MissingPluginException {
      // No native side.
    } on PlatformException {
      // Done again at the next start: a reply keeps its id, so the server takes it once.
    }
  }

  Future<void> _onNativeCall(MethodCall call) async {
    if (call.method == 'onActionKept') return _takeKept();
    final args = call.arguments;
    if (args is! Map) return;
    final systemId = args['systemId'] as String? ?? '';
    final conversationId = args['conversationId'] as String? ?? '';
    final keptId = args['id'] as String? ?? '';
    if (systemId.isEmpty || conversationId.isEmpty) return;
    if (call.method == 'onNotificationOpen') {
      if (!_actions.isClosed) {
        _actions.add(ChatNotificationAction.open(systemId: systemId, conversationId: conversationId));
      }
    } else if (call.method == 'onNotificationRead') {
      if (!_actions.isClosed) {
        _actions.add(ChatNotificationAction.read(systemId: systemId, conversationId: conversationId, keptId: keptId));
      }
    } else if (call.method == 'onNotificationReply') {
      final text = (args['replyText'] as String? ?? '').trim();
      if (text.isNotEmpty && !_actions.isClosed) {
        _actions.add(
          ChatNotificationAction.reply(
            systemId: systemId,
            conversationId: conversationId,
            replyText: text,
            keptId: keptId,
          ),
        );
      }
    }
  }

  @override
  Future<void> initialize({required String channelName, required String replyLabel, required String replyHint}) async {
    if (_initialized) return;
    _initialized = true;
    try {
      await channel.invokeMethod<void>('initialize', {
        'channelName': channelName,
        'replyLabel': replyLabel,
        'replyHint': replyHint,
      });
    } on MissingPluginException {
      // No native side (for example widget tests).
    } on PlatformException {
      // Permission denied or platform unavailable.
    }
  }

  @override
  Future<void> showMessage(ChatLocalNotification notification) async {
    try {
      await channel.invokeMethod<void>('showMessage', notification.toMap());
    } on MissingPluginException {
      // No native side.
    } on PlatformException {
      // Notification blocked by the OS.
    }
  }

  @override
  Future<void> cancelConversation({required String systemId, required String conversationId}) async {
    try {
      await channel.invokeMethod<void>('cancelConversation', {'systemId': systemId, 'conversationId': conversationId});
    } on MissingPluginException {
      // No native side.
    } on PlatformException {
      // Best-effort cancel.
    }
  }

  @override
  Future<void> cancelSystem(String systemId) async {
    try {
      await channel.invokeMethod<void>('cancelSystem', {'systemId': systemId});
    } on MissingPluginException {
      // No native side.
    } on PlatformException {
      // Best-effort cancel.
    }
  }

  @override
  Future<void> dispose() async {
    channel.setMethodCallHandler(null);
    await _actions.close();
  }
}

/// In-memory [ChatLocalNotifier] for tests.
class FakeChatLocalNotifier implements ChatLocalNotifier {
  final _actions = StreamController<ChatNotificationAction>.broadcast();
  final shown = <ChatLocalNotification>[];
  final cancelledConversations = <(String, String)>[];
  final cancelledSystems = <String>[];
  bool initialized = false;

  @override
  Stream<ChatNotificationAction> get actions => _actions.stream;

  void simulateAction(ChatNotificationAction action) {
    if (!_actions.isClosed) _actions.add(action);
  }

  @override
  Future<void> initialize({required String channelName, required String replyLabel, required String replyHint}) async {
    initialized = true;
  }

  @override
  Future<void> showMessage(ChatLocalNotification notification) async {
    shown.add(notification);
  }

  @override
  Future<void> cancelConversation({required String systemId, required String conversationId}) async {
    cancelledConversations.add((systemId, conversationId));
  }

  @override
  Future<void> cancelSystem(String systemId) async {
    cancelledSystems.add(systemId);
  }

  @override
  Future<void> actionDone(ChatNotificationAction action) async {}

  @override
  Future<void> dispose() async {
    await _actions.close();
  }
}

/// The push workstream's entry point into chat (`docs/mobile.md`, "Chat").
///
/// When the push relay wakes the phone for a chat message (with no message text
/// in the push payload), the push handler calls [handleIncomingWake]. Chat
/// fetches the conversation and newest message from the person's own server,
/// updates its per-system cache and shows a local notification with inline
/// reply.
abstract interface class ChatNotificationHandler {
  /// Fetches conversation [conversationId] on phone system [systemId] and shows
  /// a local notification when appropriate (skipping own messages, deleted
  /// messages and muted conversations without a mention).
  Future<bool> handleIncomingWake({required String systemId, required String conversationId, String? messageId});

  /// Shows a local notification for a live message that arrived while the app
  /// is in the background and still connected over `/ws/console-events`.
  Future<bool> handleBackgroundLiveMessage({
    required String systemId,
    required ChatMessage message,
    required ChatConversation? conversation,
    required String myAccountId,
  });

  /// Sends an inline reply typed inside a notification and clears the
  /// notification. Offline it waits in the phone system's outbox; one the
  /// server refused stays there as not sent, and a notification says so.
  /// A reply handled again under the same [clientId] goes out once.
  Future<void> handleNotificationReply({
    required String systemId,
    required String conversationId,
    required String replyText,
    String? clientId,
  });

  /// Opens [conversationId] on phone system [systemId] when the person taps a
  /// notification.
  Future<void> handleNotificationOpen({required String systemId, required String conversationId});
}

/// Callback that opens a [ChatRepository] for a given phone system id.
typedef ChatRepositoryResolver = Future<ChatRepository?> Function(String systemId);

/// Callback that switches to [systemId] and navigates to [conversationId].
typedef ChatConversationOpener = Future<void> Function(String systemId, String conversationId);

/// Callback returning whether [systemId]/[conversationId] is currently visible
/// in the foreground (so no redundant notification is shown).
typedef ChatForegroundChecker = bool Function(String systemId, String conversationId);

/// Callback returning whether chat notifications should hide sender names and
/// message text and omit the inline reply action.
typedef ChatHidePreviewChecker = FutureOr<bool> Function();

/// Callback returning whether the person wants notifications for messages
/// (Settings, Notifications, Messages).
typedef ChatMessagesEnabledChecker = FutureOr<bool> Function();

/// Callback returning localized notification labels, awaiting cold-start locale
/// storage when needed.
typedef ChatNotificationStringsResolver =
    FutureOr<({String replyLabel, String replyHint, String channelName, String newMessageFallback, String sendFailed})>
    Function();

/// Default [ChatNotificationHandler] wiring server fetches, per-system cache,
/// offline outbox fallback and [ChatLocalNotifier].
class DefaultChatNotificationHandler implements ChatNotificationHandler {
  DefaultChatNotificationHandler({
    required this.notifier,
    required this.cache,
    required this.resolveRepository,
    required this.openConversation,
    this.isVisibleInForeground,
    this.shouldHidePreview,
    this.messagesEnabled,
    this.resolveStrings,
    this.replyLabel = 'Reply',
    this.replyHint = 'Write a reply',
    this.channelName = 'Chat messages',
    this.newMessageFallback = 'New message',
    this.sendFailed = 'The message could not be sent.',
    this.readLabel = 'Mark as read',
    this.resolveReadLabel,
  });

  final ChatLocalNotifier notifier;
  final ChatCacheStore cache;
  final ChatRepositoryResolver resolveRepository;
  final ChatConversationOpener openConversation;
  final ChatForegroundChecker? isVisibleInForeground;
  final ChatHidePreviewChecker? shouldHidePreview;
  final ChatMessagesEnabledChecker? messagesEnabled;
  final ChatNotificationStringsResolver? resolveStrings;
  final String replyLabel;
  final String replyHint;
  final String channelName;
  final String newMessageFallback;
  final String sendFailed;
  final String readLabel;

  /// The mark-as-read label in the person's language, read when a message
  /// arrives.
  final FutureOr<String> Function()? resolveReadLabel;

  int _replySeq = 0;

  @override
  Future<bool> handleIncomingWake({required String systemId, required String conversationId, String? messageId}) async {
    if (isVisibleInForeground?.call(systemId, conversationId) ?? false) {
      return false;
    }
    final repo = await resolveRepository(systemId);
    if (repo == null) return false;
    try {
      final results = await Future.wait<Object?>([
        repo.viewer(),
        repo.getConversation(conversationId),
        repo.listMessages(conversationId, limit: 10),
      ]);
      final viewer = results[0]! as ChatViewer;
      final conv = results[1]! as ChatConversation;
      final page = results[2]! as ChatMessagePage;

      // Update per-system message cache so tapping opens with fresh messages immediately.
      final existing = await cache.readMessages(systemId, conversationId);
      final merged = prependChatPage(existing, page.items);
      await cache.writeMessages(systemId, conversationId, merged);

      ChatMessage? target;
      if (messageId != null && messageId.isNotEmpty) {
        for (final m in page.items) {
          if (m.id == messageId) {
            target = m;
            break;
          }
        }
      }
      target ??= page.items.isEmpty ? null : page.items.last;
      if (target == null) return false;

      return await _maybeShow(systemId: systemId, message: target, conversation: conv, myAccountId: viewer.accountId);
    } on ApiException {
      return false;
    }
  }

  @override
  Future<bool> handleBackgroundLiveMessage({
    required String systemId,
    required ChatMessage message,
    required ChatConversation? conversation,
    required String myAccountId,
  }) => _maybeShow(systemId: systemId, message: message, conversation: conversation, myAccountId: myAccountId);

  Future<bool> _maybeShow({
    required String systemId,
    required ChatMessage message,
    required ChatConversation? conversation,
    required String myAccountId,
  }) async {
    if (message.deleted || message.editedAt != null || message.author.kind == 'system') {
      return false;
    }
    if (message.author.kind == 'account' && myAccountId.isNotEmpty && message.author.id == myAccountId) {
      return false;
    }
    final muted = conversation?.muted ?? false;
    if (muted && !mentionsMe(message, myAccountId)) {
      return false;
    }
    if (!await (messagesEnabled?.call() ?? true)) {
      return false;
    }
    final hidePreview = await (shouldHidePreview?.call() ?? false);
    final resolved = await resolveStrings?.call();
    final activeReplyLabel = resolved?.replyLabel ?? replyLabel;
    final activeReplyHint = resolved?.replyHint ?? replyHint;
    final activeChannelName = resolved?.channelName ?? channelName;
    final activeFallback = resolved?.newMessageFallback ?? newMessageFallback;
    await notifier.initialize(channelName: activeChannelName, replyLabel: activeReplyLabel, replyHint: activeReplyHint);
    if (hidePreview) {
      await notifier.showMessage(
        ChatLocalNotification(
          systemId: systemId,
          conversationId: message.conversationId,
          title: 'NeoPBX',
          body: activeFallback,
          messageId: message.id,
          replyLabel: activeReplyLabel,
          replyHint: activeReplyHint,
          channelName: activeChannelName,
          publicBody: activeFallback,
          hidePreview: true,
        ),
      );
      return true;
    }
    final rawTitle = conversation?.title.isNotEmpty == true
        ? conversation!.title
        : (message.author.name.isNotEmpty ? message.author.name : activeFallback);
    final title = sanitizeChatSingleLine(rawTitle).trim();
    final cleanAuthor = sanitizeChatSingleLine(message.author.name).trim();
    final cleanMessageBody = sanitizeChatText(message.body).trim();
    final text = cleanMessageBody.isNotEmpty
        ? cleanMessageBody
        : (message.attachments.isNotEmpty
              ? sanitizeChatSingleLine(message.attachments.first.name).trim()
              : activeFallback);
    final body = (conversation != null && conversation.kind != 'direct' && cleanAuthor.isNotEmpty)
        ? '$cleanAuthor: $text'
        : text;
    await notifier.showMessage(
      ChatLocalNotification(
        systemId: systemId,
        conversationId: message.conversationId,
        title: title.isEmpty ? activeFallback : title,
        body: body.isEmpty ? activeFallback : body,
        senderName: cleanAuthor,
        messageId: message.id,
        replyLabel: activeReplyLabel,
        replyHint: activeReplyHint,
        readLabel: await resolveReadLabel?.call() ?? readLabel,
        channelName: activeChannelName,
        publicBody: activeFallback,
      ),
    );
    return true;
  }

  @override
  Future<void> handleNotificationReply({
    required String systemId,
    required String conversationId,
    required String replyText,
    String? clientId,
  }) async {
    final trimmed = replyText.trim();
    if (trimmed.isEmpty) return;
    clientId ??= 'nr-${DateTime.now().millisecondsSinceEpoch}-${++_replySeq}';
    final repo = await resolveRepository(systemId);
    ApiException? refused;
    if (repo != null) {
      try {
        final sent = await repo.sendMessage(conversationId, body: trimmed, clientId: clientId);
        final cached = await cache.readMessages(systemId, conversationId);
        await cache.writeMessages(systemId, conversationId, upsertChatMessage(cached, sent));
        try {
          await repo.markRead(conversationId, lastReadId: sent.id);
        } on ApiException {
          // Read mark best-effort.
        }
        await notifier.cancelConversation(systemId: systemId, conversationId: conversationId);
        return;
      } on ApiException catch (e) {
        if (e.failure != ApiFailure.network) refused = e;
      }
    }
    // Offline: persist reply in the phone system's ordered outbox so it sends on reconnect.
    final outbox = [
      for (final m in await cache.readOutbox(systemId))
        if (m.clientId != clientId) m,
      OutboxMessage(
        clientId: clientId,
        conversationId: conversationId,
        body: trimmed,
        createdAt: DateTime.now().toUtc().toIso8601String(),
        status: refused == null ? OutboxStatus.queued : OutboxStatus.failed,
        error: refused == null ? null : (refused.message.isNotEmpty ? refused.message : refused.failure.name),
      ),
    ];
    await cache.writeOutbox(systemId, outbox);
    await notifier.cancelConversation(systemId: systemId, conversationId: conversationId);
    if (refused == null) return;
    final strings = await resolveStrings?.call();
    final text = strings?.sendFailed ?? sendFailed;
    await notifier.initialize(
      channelName: strings?.channelName ?? channelName,
      replyLabel: strings?.replyLabel ?? replyLabel,
      replyHint: strings?.replyHint ?? replyHint,
    );
    await notifier.showMessage(
      ChatLocalNotification(
        systemId: systemId,
        conversationId: conversationId,
        title: 'NeoPBX',
        body: text,
        messageId: clientId,
        channelName: strings?.channelName ?? channelName,
        publicBody: text,
        hidePreview: true,
      ),
    );
  }

  @override
  Future<void> handleNotificationOpen({required String systemId, required String conversationId}) async {
    await notifier.cancelConversation(systemId: systemId, conversationId: conversationId);
    await openConversation(systemId, conversationId);
  }
}
