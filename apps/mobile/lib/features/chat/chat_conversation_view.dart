import 'dart:async';

import 'package:flutter/gestures.dart';
import 'package:flutter/semantics.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';

import '../../app/providers.dart';
import '../../core/api/api_caller.dart';
import '../../core/api/generated/neopbx_api.g.dart' hide Provider;
import '../../core/platform/desktop_platform.dart';
import '../../design/design.dart';
import '../../l10n/l10n.dart';
import '../calls/call_providers.dart';
import '../settings/settings_providers.dart';
import 'chat_logic.dart';
import 'chat_models.dart';
import 'chat_providers.dart';
import 'chat_sheets.dart';

/// Displays one conversation thread: header with Call and Person's sheet,
/// paged message list in Quiet monochrome style, typing indicator, offline
/// outbox items with cancel/retry, and composer with persisted drafts and uploads.
class ChatConversationView extends ConsumerStatefulWidget {
  const ChatConversationView({required this.conversationId, super.key, this.showBack = false, this.onBack});

  final String conversationId;
  final bool showBack;
  final VoidCallback? onBack;

  @override
  ConsumerState<ChatConversationView> createState() => _ChatConversationViewState();
}

class _ChatConversationViewState extends ConsumerState<ChatConversationView> {
  final _scrollCtrl = ScrollController();
  final _inputCtrl = TextEditingController();
  final _inputFocus = FocusNode();
  late final ChatOpenConversationNotifier _openNotifier;
  String? _bannerNotice;

  /// The camera is off for NeoPBX: the banner offers the phone's settings
  bool _bannerCameraOff = false;
  bool _bannerIsError = false;
  Timer? _noticeTimer;

  @override
  void initState() {
    super.initState();
    _openNotifier = ref.read(chatOpenConversationProvider.notifier);
    _scrollCtrl.addListener(_onScroll);
    _restoreDraft(widget.conversationId);
  }

  /// Another tab or section in front keeps this one, unseen: its tickers rest then.
  bool _shown = false;

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    final shown = TickerMode.valuesOf(context).enabled;
    if (shown == _shown) return;
    _shown = shown;
    WidgetsBinding.instance.addPostFrameCallback((_) => _setOpenConversation(widget.conversationId));
  }

  @override
  void didUpdateWidget(covariant ChatConversationView oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.conversationId != widget.conversationId) {
      _restoreDraft(widget.conversationId);
      WidgetsBinding.instance.addPostFrameCallback((_) => _setOpenConversation(widget.conversationId));
    }
  }

  @override
  void dispose() {
    _noticeTimer?.cancel();
    _scrollCtrl
      ..removeListener(_onScroll)
      ..dispose();
    _inputCtrl.dispose();
    _inputFocus.dispose();
    // Clear open conversation marker on next microtask using the saved notifier (ref is unsafe in dispose).
    final currentId = widget.conversationId;
    Future<void>.microtask(() => _openNotifier.clearIf(currentId));
    super.dispose();
  }

  void _setOpenConversation(String conversationId) {
    if (!mounted) return;
    if (!_shown) return _openNotifier.clearIf(conversationId);
    final systemId = ref.read(activeSystemProvider)?.id;
    if (systemId != null) {
      ref.read(chatOpenConversationProvider.notifier).setOpen((systemId, conversationId));
    }
  }

  void _restoreDraft(String conversationId) {
    final draft = ref.read(chatControllerProvider).drafts[conversationId] ?? '';
    _inputCtrl
      ..text = draft
      ..selection = TextSelection.collapsed(offset: draft.length);
  }

  void _onScroll() {
    if (!_scrollCtrl.hasClients) return;
    final pos = _scrollCtrl.position;
    if (pos.pixels >= pos.maxScrollExtent - 160) {
      unawaited(ref.read(chatThreadProvider(widget.conversationId).notifier).loadOlder());
    }
  }

  void _showNotice(String text, {bool isError = false, bool cameraOff = false}) {
    _noticeTimer?.cancel();
    setState(() {
      _bannerNotice = text;
      _bannerIsError = isError;
      _bannerCameraOff = cameraOff;
    });
    if (!isError) {
      _noticeTimer = Timer(const Duration(seconds: 3), () {
        if (mounted) setState(() => _bannerNotice = null);
      });
    }
  }

  Future<void> _handlePickFile() async {
    final l10n = context.l10n;
    final prefs = ref.read(chatControllerProvider).preferences;
    final files = await ref.read(chatPlatformProvider).pickFiles(allowedExtensions: prefs?.fileTypes ?? const []);
    if (!mounted || files.isEmpty) return;
    _stageFiles(files, l10n);
  }

  /// Declines the queue's offer; the chat leaves the list, so the thread closes.
  Future<void> _decline() async {
    final left = await ref.read(chatThreadProvider(widget.conversationId).notifier).decline();
    if (left && mounted) widget.onBack?.call();
  }

  Future<void> _handlePickPhoto() async {
    final l10n = context.l10n;
    try {
      final file = await ref.read(chatPlatformProvider).pickPhoto();
      if (!mounted || file == null) return;
      _stageFiles([file.copyWith(stripMetadata: true)], l10n);
    } on PlatformException catch (e) {
      if (!mounted) return;
      final text = e.code == 'photo_unsupported'
          ? l10n.chatPhotoUnsupported(l10n.chatChooseFile)
          : l10n.chatUploadFailed;
      _showNotice(text, isError: true);
    }
  }

  Future<void> _handleTakePhoto() async {
    final l10n = context.l10n;
    try {
      final file = await ref.read(chatPlatformProvider).takePhoto();
      if (!mounted || file == null) return;
      _stageFiles([file.copyWith(stripMetadata: true)], l10n);
    } on PlatformException catch (e) {
      if (!mounted) return;
      final text = switch (e.code) {
        'photo_unsupported' => l10n.chatPhotoUnsupported(l10n.chatChooseFile),
        // Android's camera permission, refused once or for good
        'camera_denied' => l10n.chatCameraOff,
        _ => l10n.chatCameraUnavailable,
      };
      _showNotice(text, isError: true, cameraOff: e.code == 'camera_denied');
    }
  }

  void _stageFiles(List<ChatPickedFile> files, AppLocalizations l10n) {
    final prefs = ref.read(chatControllerProvider).preferences;
    final problem = ref.read(chatThreadProvider(widget.conversationId).notifier).stageFiles(files);
    if (problem == null) return;
    final msg = switch (problem) {
      AttachmentProblem.tooMany => l10n.chatFilesLimit(maxChatAttachments.toString()),
      AttachmentProblem.tooLarge => l10n.chatFileTooLarge(formatFileSize(prefs?.maxFileBytes ?? 25 * 1024 * 1024)),
      AttachmentProblem.typeNotAllowed => l10n.chatFileTypeNotAllowed,
    };
    _showNotice(msg, isError: true);
  }

  Future<void> _openUrl(Uri uri) async {
    final ok = await ref.read(chatPlatformProvider).openUrl(uri);
    if (!ok && mounted) {
      _showNotice(context.l10n.chatLinkOpenFailed, isError: true);
    }
  }

  Future<void> _openFile(ChatFile file) async {
    if (!isSafeToOpenAttachment(fileName: file.name, mimeType: file.mediaType)) {
      if (mounted) _showNotice(context.l10n.chatFileOpenFailed, isError: true);
      return;
    }
    try {
      final (path, _) = await ref.read(chatThreadProvider(widget.conversationId).notifier).loadAttachment(file);
      final ok = await ref.read(chatPlatformProvider).openFile(path, mimeType: file.mediaType, fileName: file.name);
      if (!ok && mounted) {
        _showNotice(context.l10n.chatFileOpenFailed, isError: true);
      }
    } on ApiException {
      if (mounted) _showNotice(context.l10n.chatFileOpenFailed, isError: true);
    }
  }

  Future<void> _saveFile(ChatFile file) async {
    try {
      final (path, _) = await ref.read(chatThreadProvider(widget.conversationId).notifier).loadAttachment(file);
      final ok = await ref.read(chatPlatformProvider).saveFile(path, mimeType: file.mediaType, fileName: file.name);
      if (!ok && mounted) {
        _showNotice(context.l10n.chatFileOpenFailed, isError: true);
      }
    } on ApiException {
      if (mounted) _showNotice(context.l10n.chatFileOpenFailed, isError: true);
    }
  }

  Future<void> _openImage(ChatFile file) async {
    try {
      final (path, bytes) = await ref.read(chatThreadProvider(widget.conversationId).notifier).loadAttachment(file);
      if (!mounted) return;
      final canOpen = isSafeToOpenAttachment(fileName: file.name, mimeType: file.mediaType);
      await showImageViewer(
        context: context,
        title: sanitizeChatSingleLine(file.name),
        bytes: bytes,
        canOpen: canOpen,
        onOpen: () =>
            unawaited(ref.read(chatPlatformProvider).openFile(path, mimeType: file.mediaType, fileName: file.name)),
        onSave: () =>
            unawaited(ref.read(chatPlatformProvider).saveFile(path, mimeType: file.mediaType, fileName: file.name)),
      );
    } on ApiException {
      if (mounted) _showNotice(context.l10n.chatFileOpenFailed, isError: true);
    }
  }

  Future<void> _submit() async {
    final text = _inputCtrl.text;
    final id = widget.conversationId;
    final done = await ref.read(chatThreadProvider(id).notifier).submitText(text);
    if (done && mounted && widget.conversationId == id) _inputCtrl.clear();
  }

  @override
  Widget build(BuildContext context) {
    final l10n = context.l10n;
    final c = context.neo;
    final listState = ref.watch(chatControllerProvider);
    final thread = ref.watch(chatThreadProvider(widget.conversationId));
    final conv = thread.conversation;
    final myId = listState.viewer.accountId;
    final peerInfo = conv == null ? null : peerInfoFor(conv, listState.people, listState.presenceByExtension);
    final callableTarget = conv == null ? null : callableTargetOf(conv, peerInfo);
    final callActive = ref.watch(currentCallProvider).value != null;

    final outboxForConv = [
      for (final m in listState.outbox)
        if (m.conversationId == widget.conversationId) m,
    ];

    if (thread.gone) {
      return Column(
        children: [
          if (widget.showBack) _SimpleBackBar(onBack: widget.onBack),
          Expanded(
            child: Center(
              child: EmptyState(
                icon: NeoIcons.chat,
                title: l10n.chatNoConversation,
                text: conv != null ? l10n.chatLost(sanitizeChatSingleLine(conv.title)) : l10n.chatPick,
                action: widget.showBack ? NeoButton(label: l10n.chatBackToList, onPressed: widget.onBack) : null,
              ),
            ),
          ),
        ],
      );
    }

    if (thread.forbidden) {
      final detail = (thread.error != null && thread.error!.isNotEmpty && thread.error != 'Forbidden')
          ? thread.error!
          : l10n.chatNoPermission;
      return Column(
        children: [
          if (widget.showBack) _SimpleBackBar(onBack: widget.onBack),
          Expanded(
            child: Center(
              child: EmptyState(icon: NeoIcons.lock, title: l10n.chatForbidden, text: detail),
            ),
          ),
        ],
      );
    }

    if (thread.loading && conv == null && thread.messages.isEmpty) {
      return Column(
        children: [
          if (widget.showBack) _SimpleBackBar(onBack: widget.onBack),
          Expanded(child: _LoadingMessages(text: l10n.chatLoadingMessages)),
        ],
      );
    }

    final loadFailed = Center(
      child: EmptyState(
        icon: NeoIcons.problem,
        title: l10n.chatLoadFailed,
        text: thread.error ?? '',
        action: NeoButton(
          label: l10n.chatRetry,
          onPressed: () => ref.read(chatThreadProvider(widget.conversationId).notifier).reload(),
        ),
      ),
    );
    if (thread.error != null && thread.messages.isEmpty && conv == null) {
      return Column(
        children: [
          if (widget.showBack) _SimpleBackBar(onBack: widget.onBack),
          Expanded(child: loadFailed),
        ],
      );
    }

    final now = ref.watch(chatClockProvider)();
    final breaks = dayBreakIds(thread.messages);
    final seenId = seenMessageId(conv, thread.messages, thread.readMarks, myId);
    final typingText = typingIndicatorText(thread.typing, now, l10n);
    final localeName = Localizations.localeOf(context).toLanguageTag();

    // Reversed visual order: index 0 is the newest item at the bottom.
    final totalEntries = outboxForConv.length + thread.messages.length + (thread.hasMore ? 1 : 0);
    final showTakeBanner = conv != null && conv.kind == 'external' && conv.state == 'waiting' && conv.can.take;

    return ColoredBox(
      color: c.bg,
      child: Column(
        children: [
          if (conv != null)
            _ConversationHeader(
              conversation: conv,
              peerInfo: peerInfo,
              teamArchived: ref.watch(chatControllerProvider).preferences?.teamChatsArchived ?? false,
              showBack: widget.showBack,
              onBack: widget.onBack,
              callableTarget: callableTarget,
              callDisabled: callActive,
              onCall: callableTarget == null ? null : () => ref.read(callStarterProvider).call(callableTarget),
              onTapTitle: (anchor) {
                if (conv.kind == 'group' || conv.kind == 'department') {
                  showMembersSheet(context, ref, conv);
                } else {
                  showPersonSheet(
                    context: context,
                    ref: ref,
                    conversation: conv,
                    peerInfo: peerInfo,
                    anchor: anchor,
                    onDeletedOrLeft: widget.onBack,
                  );
                }
              },
              onMore: (anchor) => showConversationActionsSheet(
                context: context,
                ref: ref,
                conversation: conv,
                anchor: anchor,
                onDeletedOrLeft: widget.onBack,
              ),
            ),
          if (showTakeBanner)
            _StatusActionBanner(
              text: l10n.chatReadOnlyNotice,
              actionLabel: l10n.chatTake,
              onAction: () => ref.read(chatThreadProvider(widget.conversationId).notifier).take(),
              secondLabel: conv.can.decline ? l10n.chatDecline : null,
              onSecond: conv.can.decline ? _decline : null,
            ),
          if (conv != null && conv.state == 'closed')
            _StatusActionBanner(
              text: l10n.chatClosedNotice,
              actionLabel: conv.can.reopen ? l10n.chatReopen : null,
              onAction: conv.can.reopen
                  ? () => ref.read(chatThreadProvider(widget.conversationId).notifier).reopen()
                  : null,
            ),
          if (conv != null && (conv.contact?.optedOut ?? false))
            Padding(
              padding: const EdgeInsets.fromLTRB(NeoSpace.s4, NeoSpace.s2, NeoSpace.s4, 0),
              child: NoticeBox(text: l10n.chatContactOptedOut, icon: NeoIcons.problem),
            ),
          if (_bannerNotice != null || thread.actionError != null)
            Padding(
              padding: const EdgeInsets.fromLTRB(NeoSpace.s4, NeoSpace.s2, NeoSpace.s4, 0),
              child: _InlineBanner(
                text: _bannerNotice ?? (thread.actionError!.isEmpty ? l10n.chatActionFailed : thread.actionError!),
                isError: _bannerNotice != null ? _bannerIsError : true,
                onOpenSettings: _bannerNotice != null && _bannerCameraOff
                    ? () => unawaited(ref.read(permissionsProvider.notifier).openAppSettings())
                    : null,
                onDismiss: () {
                  setState(() => _bannerNotice = null);
                  ref.read(chatThreadProvider(widget.conversationId).notifier).clearActionError();
                },
              ),
            ),
          Expanded(
            child: Semantics(
              label: conv != null ? l10n.chatMessagesLabel(conv.title) : l10n.tabsChat,
              // "No messages yet" only once the server said so (#3057)
              child: totalEntries == 0 && thread.loading
                  ? _LoadingMessages(text: l10n.chatLoadingMessages)
                  : totalEntries == 0 && thread.error != null
                  ? loadFailed
                  : totalEntries == 0
                  ? Center(
                      child: Padding(
                        padding: const EdgeInsets.all(NeoSpace.s5),
                        child: Text(l10n.chatNoMessages, style: NeoText.body.copyWith(color: c.ink2)),
                      ),
                    )
                  : ListView.builder(
                      controller: _scrollCtrl,
                      reverse: true,
                      padding: const EdgeInsets.symmetric(horizontal: NeoSpace.s4, vertical: NeoSpace.s3),
                      itemCount: totalEntries,
                      itemBuilder: (context, visualIndex) {
                        if (visualIndex < outboxForConv.length) {
                          // Outbox messages sit newest-at-bottom.
                          final outboxIdx = outboxForConv.length - 1 - visualIndex;
                          final item = outboxForConv[outboxIdx];
                          return _OutboxMessageTile(
                            key: ValueKey('outbox:${item.clientId}'),
                            message: item,
                            onCancel: () => ref.read(chatControllerProvider.notifier).cancelOutbox(item.clientId),
                            onRetry: () => ref.read(chatControllerProvider.notifier).retryOutbox(item.clientId),
                          );
                        }
                        final msgOffset = visualIndex - outboxForConv.length;
                        if (msgOffset == thread.messages.length) {
                          // Top-of-thread Load older control.
                          return Padding(
                            padding: const EdgeInsets.only(bottom: NeoSpace.s3),
                            child: Center(
                              child: NeoTextButton(
                                label: thread.loadingOlder ? l10n.chatLoadingMessages : l10n.chatLoadOlder,
                                onPressed: thread.loadingOlder
                                    ? null
                                    : () => ref.read(chatThreadProvider(widget.conversationId).notifier).loadOlder(),
                              ),
                            ),
                          );
                        }
                        final index = thread.messages.length - 1 - msgOffset;
                        final message = thread.messages[index];
                        final previous = index > 0 ? thread.messages[index - 1] : null;
                        final showDayBreak = breaks.contains(message.id);
                        final showAuthor =
                            conv != null &&
                            conv.kind != 'direct' &&
                            startsAuthorGroup(previous, message) &&
                            !(message.author.kind == 'account' && message.author.id == myId);
                        final isMine = message.author.kind == 'account' && myId.isNotEmpty && message.author.id == myId;

                        return Column(
                          key: ValueKey('msg:${message.id}'),
                          crossAxisAlignment: CrossAxisAlignment.stretch,
                          mainAxisSize: MainAxisSize.min,
                          children: [
                            if (showDayBreak)
                              GroupLabel(formatDayLabel(message.createdAt, now, l10n, localeName), center: true),
                            if (message.system != null)
                              Padding(
                                padding: const EdgeInsets.symmetric(vertical: NeoSpace.s2),
                                child: Text(
                                  systemLineText(message.system!, l10n),
                                  textAlign: TextAlign.center,
                                  style: NeoText.caption.copyWith(color: c.ink2),
                                ),
                              )
                            else
                              _MessageTile(
                                message: message,
                                isMine: isMine,
                                showAuthor: showAuthor,
                                isSeen: isMine && message.id == seenId,
                                onLongPress: conv == null
                                    ? null
                                    : () => showMessageActionsSheet(
                                        context: context,
                                        message: message,
                                        conversation: conv,
                                        myAccountId: myId,
                                        now: ref.read(chatClockProvider)(),
                                        onCopied: () => _showNotice(l10n.chatCopied),
                                        onReply: () {
                                          ref
                                              .read(chatThreadProvider(widget.conversationId).notifier)
                                              .startReply(message);
                                          _inputFocus.requestFocus();
                                        },
                                        onEdit: () {
                                          ref
                                              .read(chatThreadProvider(widget.conversationId).notifier)
                                              .startEdit(message);
                                          _inputCtrl
                                            ..text = message.body
                                            ..selection = TextSelection.collapsed(offset: message.body.length);
                                          _inputFocus.requestFocus();
                                        },
                                        onDelete: () => ref
                                            .read(chatThreadProvider(widget.conversationId).notifier)
                                            .deleteMessage(message.id),
                                      ),
                                onOpenUrl: _openUrl,
                                loadAttachment: (file) =>
                                    ref.read(chatThreadProvider(widget.conversationId).notifier).loadAttachment(file),
                                onTapImage: _openImage,
                                onOpenFile: _openFile,
                                onSaveFile: _saveFile,
                              ),
                          ],
                        );
                      },
                    ),
            ),
          ),
          if (typingText.isNotEmpty)
            Semantics(
              liveRegion: true,
              child: Container(
                width: double.infinity,
                padding: const EdgeInsetsDirectional.fromSTEB(NeoSpace.s4, NeoSpace.s1, NeoSpace.s4, NeoSpace.s1),
                child: Text(typingText, style: NeoText.caption.copyWith(color: c.ink2)),
              ),
            ),
          if (conv != null && conv.can.write)
            _Composer(
              controller: _inputCtrl,
              focusNode: _inputFocus,
              conversation: conv,
              replyTo: thread.replyTo,
              editing: thread.editing,
              pendingUploads: thread.pendingUploads,
              quickReplies: conv.kind == 'external' ? listState.quickReplies : const [],
              onChanged: (value) {
                if (thread.editing == null) {
                  ref.read(chatControllerProvider.notifier).setDraft(widget.conversationId, value);
                }
                if (value.trim().isNotEmpty) {
                  ref.read(chatThreadProvider(widget.conversationId).notifier).notifyTyping();
                }
                setState(() {});
              },
              onCancelReply: () => ref.read(chatThreadProvider(widget.conversationId).notifier).clearReply(),
              onCancelEdit: () {
                ref.read(chatThreadProvider(widget.conversationId).notifier).clearEdit();
                _restoreDraft(widget.conversationId);
                setState(() {});
              },
              onRetryUpload: (localId) =>
                  ref.read(chatThreadProvider(widget.conversationId).notifier).retryUpload(localId),
              onRemoveUpload: (localId) =>
                  ref.read(chatThreadProvider(widget.conversationId).notifier).removeUpload(localId),
              // A computer has no camera or photo picker here: its file dialog opens at once
              onAttach: (anchor) => isDesktopPlatform
                  ? _handlePickFile()
                  : showAttachmentPickerSheet(
                      context: context,
                      anchor: anchor,
                      onTakePhoto: _handleTakePhoto,
                      onChoosePhoto: _handlePickPhoto,
                      onChooseFile: _handlePickFile,
                    ),
              onQuickReply: (anchor) async {
                final picked = await showQuickRepliesSheet(context, listState.quickReplies, anchor: anchor);
                if (picked != null && mounted) {
                  final next = _inputCtrl.text.isEmpty ? picked : '${_inputCtrl.text}\n$picked';
                  _inputCtrl
                    ..text = next
                    ..selection = TextSelection.collapsed(offset: next.length);
                  ref.read(chatControllerProvider.notifier).setDraft(widget.conversationId, next);
                  setState(() {});
                }
              },
              onSubmit: _submit,
            )
          else if (conv != null && conv.state != 'closed' && !showTakeBanner)
            Container(
              width: double.infinity,
              padding: const EdgeInsets.all(NeoSpace.s3),
              decoration: BoxDecoration(
                border: Border(top: BorderSide(color: c.line)),
              ),
              child: Text(
                l10n.chatReadOnlyNotice,
                textAlign: TextAlign.center,
                style: NeoText.caption.copyWith(color: c.ink2),
              ),
            ),
        ],
      ),
    );
  }
}

/// Says that the messages are loading, but only when that takes a moment, so
/// opening a conversation on a quick server shows no text that is gone again.
class _LoadingMessages extends StatefulWidget {
  const _LoadingMessages({required this.text});

  final String text;

  @override
  State<_LoadingMessages> createState() => _LoadingMessagesState();
}

class _LoadingMessagesState extends State<_LoadingMessages> {
  bool _slow = false;
  Timer? _timer;

  @override
  void initState() {
    super.initState();
    _timer = Timer(const Duration(milliseconds: 300), () => setState(() => _slow = true));
  }

  @override
  void dispose() {
    _timer?.cancel();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => _slow
      ? Center(
          child: Text(widget.text, style: NeoText.body.copyWith(color: context.neo.ink2)),
        )
      : const SizedBox.expand();
}

class _SimpleBackBar extends StatelessWidget {
  const _SimpleBackBar({this.onBack});

  final VoidCallback? onBack;

  @override
  Widget build(BuildContext context) => Container(
    height: NeoSize.row,
    padding: const EdgeInsetsDirectional.symmetric(horizontal: NeoSpace.s2),
    decoration: BoxDecoration(
      border: Border(bottom: BorderSide(color: context.neo.line)),
    ),
    child: Row(
      children: [NeoIconButton(icon: NeoIcons.back, label: context.l10n.commonBack, onPressed: onBack)],
    ),
  );
}

class _ConversationHeader extends StatelessWidget {
  const _ConversationHeader({
    required this.conversation,
    required this.peerInfo,
    required this.showBack,
    required this.callableTarget,
    required this.callDisabled,
    required this.onTapTitle,
    required this.onMore,
    this.onBack,
    this.onCall,
    this.teamArchived = false,
  });

  final ChatConversation conversation;
  final ChatPeerInfo? peerInfo;
  final bool teamArchived;
  final bool showBack;
  final VoidCallback? onBack;
  final String? callableTarget;
  final bool callDisabled;
  final VoidCallback? onCall;
  final void Function(BuildContext anchor) onTapTitle;
  final void Function(BuildContext anchor) onMore;

  @override
  Widget build(BuildContext context) {
    final l10n = context.l10n;
    final c = context.neo;
    final subtitle = sanitizeChatSingleLine(
      conversationHeaderSubtitle(conversation, peerInfo, l10n, teamArchived: teamArchived),
    );
    final cleanTitle = sanitizeChatSingleLine(conversation.title);

    return Container(
      constraints: const BoxConstraints(minHeight: NeoSize.row),
      padding: const EdgeInsetsDirectional.fromSTEB(NeoSpace.s2, NeoSpace.s2, NeoSpace.s2, NeoSpace.s2),
      decoration: BoxDecoration(
        color: c.bg,
        border: Border(bottom: BorderSide(color: c.line)),
      ),
      child: Row(
        children: [
          if (showBack) NeoIconButton(icon: NeoIcons.back, label: l10n.commonBack, onPressed: onBack),
          Expanded(
            child: Builder(
              builder: (anchor) => NeoPressable(
                onPressed: () => onTapTitle(anchor),
                semanticLabel: l10n.chatPersonInfo(cleanTitle),
                builder: (context, state) => Container(
                  padding: const EdgeInsetsDirectional.symmetric(horizontal: NeoSpace.s2, vertical: NeoSpace.s1),
                  decoration: BoxDecoration(
                    color: state.pressed ? c.pressed : null,
                    borderRadius: BorderRadius.circular(NeoRadius.s),
                    border: focusRing(context, state),
                  ),
                  child: Row(
                    children: [
                      Avatar(name: cleanTitle, size: AvatarSize.small),
                      const SizedBox(width: NeoSpace.s2),
                      Expanded(
                        child: Column(
                          crossAxisAlignment: CrossAxisAlignment.start,
                          mainAxisSize: MainAxisSize.min,
                          children: [
                            Text(
                              cleanTitle,
                              maxLines: 1,
                              overflow: TextOverflow.ellipsis,
                              style: NeoText.rowTitle.copyWith(color: c.ink, fontWeight: FontWeight.w600),
                            ),
                            if (subtitle.isNotEmpty)
                              if (peerInfo != null)
                                PresenceLabel(
                                  kind: peerInfo!.presenceKind,
                                  label: subtitle,
                                  style: NeoText.caption.copyWith(color: c.ink2),
                                )
                              else
                                Text(
                                  subtitle,
                                  maxLines: 1,
                                  overflow: TextOverflow.ellipsis,
                                  style: NeoText.caption.copyWith(color: c.ink2),
                                ),
                          ],
                        ),
                      ),
                    ],
                  ),
                ),
              ),
            ),
          ),
          if (callableTarget != null) ...[
            const SizedBox(width: NeoSpace.s1),
            NeoIconButton(
              icon: NeoIcons.call,
              disc: true,
              label: l10n.dialCallTarget(cleanTitle),
              onPressed: callDisabled ? null : onCall,
            ),
          ],
          Builder(
            builder: (anchor) => NeoIconButton(
              icon: NeoIcons.more,
              label: l10n.chatConversationActions,
              onPressed: () => onMore(anchor),
            ),
          ),
        ],
      ),
    );
  }
}

class _StatusActionBanner extends StatelessWidget {
  const _StatusActionBanner({required this.text, this.actionLabel, this.onAction, this.secondLabel, this.onSecond});

  final String text;
  final String? actionLabel;
  final VoidCallback? onAction;

  /// A second action after the primary one, as a plain button (Decline).
  final String? secondLabel;
  final VoidCallback? onSecond;

  @override
  Widget build(BuildContext context) {
    final c = context.neo;
    return Container(
      padding: const EdgeInsetsDirectional.fromSTEB(NeoSpace.s4, NeoSpace.s2, NeoSpace.s3, NeoSpace.s2),
      decoration: BoxDecoration(
        border: Border(bottom: BorderSide(color: c.line)),
      ),
      child: Row(
        children: [
          Expanded(
            child: Text(text, style: NeoText.body.copyWith(color: c.ink)),
          ),
          if (actionLabel != null && onAction != null) ...[
            const SizedBox(width: NeoSpace.s2),
            NeoButton(label: actionLabel!, kind: NeoButtonKind.primary, onPressed: onAction),
          ],
          if (secondLabel != null && onSecond != null) ...[
            const SizedBox(width: NeoSpace.s2),
            NeoButton(label: secondLabel!, kind: NeoButtonKind.fill, onPressed: onSecond),
          ],
        ],
      ),
    );
  }
}

class _InlineBanner extends StatelessWidget {
  const _InlineBanner({required this.text, required this.isError, required this.onDismiss, this.onOpenSettings});

  final String text;
  final bool isError;
  final VoidCallback onDismiss;

  /// The phone's settings, for a permission that is off
  final VoidCallback? onOpenSettings;

  @override
  Widget build(BuildContext context) {
    final c = context.neo;
    return Semantics(
      liveRegion: true,
      // A plain row: the sentence (red when something failed) and Close.
      child: Padding(
        padding: const EdgeInsetsDirectional.fromSTEB(0, NeoSpace.s1, 0, NeoSpace.s1),
        child: Row(
          children: [
            Expanded(
              child: Text(text, style: NeoText.body.copyWith(color: isError ? c.red : c.ink)),
            ),
            if (onOpenSettings != null)
              NeoButton(
                key: const ValueKey('chat-camera-settings'),
                label: context.l10n.settingsOpenPhoneSettings,
                kind: NeoButtonKind.text,
                onPressed: onOpenSettings,
              ),
            NeoIconButton(icon: NeoIcons.close, label: context.l10n.close, onPressed: onDismiss),
          ],
        ),
      ),
    );
  }
}

/// One confirmed message rendered in Quiet monochrome style (no coloured bubbles).
class _MessageTile extends StatelessWidget {
  const _MessageTile({
    required this.message,
    required this.isMine,
    required this.showAuthor,
    required this.isSeen,
    required this.onOpenUrl,
    required this.loadAttachment,
    required this.onTapImage,
    required this.onOpenFile,
    required this.onSaveFile,
    this.onLongPress,
  });

  final ChatMessage message;
  final bool isMine;
  final bool showAuthor;
  final bool isSeen;
  final VoidCallback? onLongPress;
  final ValueChanged<Uri> onOpenUrl;
  final Future<(String, Uint8List)> Function(ChatFile) loadAttachment;
  final ValueChanged<ChatFile> onTapImage;
  final ValueChanged<ChatFile> onOpenFile;
  final ValueChanged<ChatFile> onSaveFile;

  @override
  Widget build(BuildContext context) {
    final l10n = context.l10n;
    final c = context.neo;
    final time = formatTimeOfDay(message.createdAt);
    final delivery = isMine ? deliveryLabel(message.delivery, l10n) : '';
    final deliveryFailed = isMine && message.delivery == 'failed';

    return Padding(
      padding: EdgeInsets.only(top: showAuthor ? NeoSpace.s3 : NeoSpace.s2),
      child: LayoutBuilder(
        builder: (context, constraints) {
          final maxWidth = (constraints.maxWidth * 0.82).clamp(180.0, 520.0);
          return Align(
            alignment: isMine ? AlignmentDirectional.centerEnd : AlignmentDirectional.centerStart,
            child: ConstrainedBox(
              constraints: BoxConstraints(maxWidth: maxWidth),
              child: Semantics(
                customSemanticsActions: onLongPress == null
                    ? null
                    : {CustomSemanticsAction(label: l10n.chatMessageActions): onLongPress!},
                child: GestureDetector(
                  onLongPress: onLongPress,
                  child: Container(
                    padding: const EdgeInsets.symmetric(horizontal: NeoSpace.s3, vertical: NeoSpace.s2),
                    decoration: BoxDecoration(
                      // Filled shapes without a frame ("Flat"); one's own a shade
                      // darker than the others'.
                      color: isMine ? Color.alphaBlend(c.ink.withValues(alpha: 0.08), c.bg) : c.fill,
                      borderRadius: BorderRadius.circular(NeoRadius.m),
                    ),
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      mainAxisSize: MainAxisSize.min,
                      children: [
                        if (showAuthor && message.author.name.isNotEmpty)
                          Padding(
                            padding: const EdgeInsets.only(bottom: NeoSpace.s1),
                            child: Text(
                              sanitizeChatSingleLine(message.author.name),
                              style: NeoText.caption.copyWith(color: c.ink2, fontWeight: FontWeight.w500),
                            ),
                          ),
                        if (message.replyTo != null) _ReplyQuote(replyTo: message.replyTo!),
                        if (message.deleted)
                          Text(
                            l10n.chatMessageDeleted,
                            style: NeoText.body.copyWith(color: c.ink2, fontStyle: FontStyle.italic),
                          )
                        else if (message.body.isNotEmpty)
                          _RichMessageBody(body: message.body, mentions: message.mentions, onOpenUrl: onOpenUrl),
                        if (!message.deleted && message.attachments.isNotEmpty) ...[
                          if (message.body.isNotEmpty) const SizedBox(height: NeoSpace.s2),
                          for (final file in message.attachments)
                            Padding(
                              padding: const EdgeInsets.only(bottom: NeoSpace.s1),
                              child: isImageMediaType(file.mediaType)
                                  ? _ImageAttachment(
                                      file: file,
                                      loadAttachment: loadAttachment,
                                      onTap: () => onTapImage(file),
                                    )
                                  : _FileAttachment(
                                      file: file,
                                      onOpen: () => onOpenFile(file),
                                      onSave: () => onSaveFile(file),
                                    ),
                            ),
                        ],
                        const SizedBox(height: NeoSpace.s1),
                        Wrap(
                          spacing: NeoSpace.s2,
                          runSpacing: 2,
                          children: [
                            if (time.isNotEmpty) Text(time, style: NeoText.caption.copyWith(color: c.ink2)),
                            if (message.editedAt != null && !message.deleted)
                              Text(l10n.chatEdited, style: NeoText.caption.copyWith(color: c.ink2)),
                            if (delivery.isNotEmpty)
                              Text(
                                deliveryFailed && message.deliveryError.isNotEmpty
                                    ? '$delivery, ${message.deliveryError}'
                                    : delivery,
                                style: NeoText.caption.copyWith(color: deliveryFailed ? c.red : c.ink2),
                              )
                            else if (isSeen)
                              Text(l10n.chatSeen, style: NeoText.caption.copyWith(color: c.ink2)),
                          ],
                        ),
                      ],
                    ),
                  ),
                ),
              ),
            ),
          );
        },
      ),
    );
  }
}

class _ReplyQuote extends StatelessWidget {
  const _ReplyQuote({required this.replyTo});

  final ChatReplyRef replyTo;

  @override
  Widget build(BuildContext context) {
    final c = context.neo;
    final l10n = context.l10n;
    return Container(
      // The quoted message in ink 2 above the reply, without a bar.
      margin: const EdgeInsets.only(bottom: NeoSpace.s2),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        mainAxisSize: MainAxisSize.min,
        children: [
          if (replyTo.authorName.isNotEmpty)
            Row(
              mainAxisSize: MainAxisSize.min,
              children: [
                Icon(NeoIcons.reply, size: 14, color: c.ink2),
                const SizedBox(width: NeoSpace.s1),
                Flexible(
                  child: Text(
                    sanitizeChatSingleLine(replyTo.authorName),
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: NeoText.caption.copyWith(color: c.ink2, fontWeight: FontWeight.w500),
                  ),
                ),
              ],
            ),
          Text(
            replyTo.deleted ? l10n.chatMessageDeleted : sanitizeChatSingleLine(replyTo.preview),
            maxLines: 2,
            overflow: TextOverflow.ellipsis,
            style: NeoText.caption.copyWith(color: c.ink2),
          ),
        ],
      ),
    );
  }
}

/// Renders plain text, `@mentions` (weight 600) and tappable links (underlined, system browser).
class _RichMessageBody extends StatefulWidget {
  const _RichMessageBody({required this.body, required this.mentions, required this.onOpenUrl});

  final String body;
  final List<ChatMention> mentions;
  final ValueChanged<Uri> onOpenUrl;

  @override
  State<_RichMessageBody> createState() => _RichMessageBodyState();
}

class _RichMessageBodyState extends State<_RichMessageBody> {
  final _recognizers = <TapGestureRecognizer>[];

  @override
  void dispose() {
    _clearRecognizers();
    super.dispose();
  }

  void _clearRecognizers() {
    for (final r in _recognizers) {
      r.dispose();
    }
    _recognizers.clear();
  }

  @override
  Widget build(BuildContext context) {
    _clearRecognizers();
    final c = context.neo;
    final baseStyle = NeoText.body.copyWith(color: c.ink);
    final segments = extractTextSegments(widget.body, widget.mentions);

    final spans = <InlineSpan>[];
    for (final seg in segments) {
      if (seg.link != null) {
        final recognizer = TapGestureRecognizer()..onTap = () => widget.onOpenUrl(seg.link!);
        _recognizers.add(recognizer);
        spans.add(
          TextSpan(
            text: seg.text,
            style: baseStyle.copyWith(decoration: TextDecoration.underline, decorationColor: c.ink),
            recognizer: recognizer,
          ),
        );
      } else if (seg.isMention) {
        spans.add(
          TextSpan(
            text: seg.text,
            style: baseStyle.copyWith(fontWeight: FontWeight.w600),
          ),
        );
      } else {
        spans.add(TextSpan(text: seg.text, style: baseStyle));
      }
    }

    return Text.rich(TextSpan(children: spans));
  }
}

class _ImageAttachment extends StatefulWidget {
  const _ImageAttachment({required this.file, required this.loadAttachment, required this.onTap});

  final ChatFile file;
  final Future<(String, Uint8List)> Function(ChatFile) loadAttachment;
  final VoidCallback onTap;

  @override
  State<_ImageAttachment> createState() => _ImageAttachmentState();
}

class _ImageAttachmentState extends State<_ImageAttachment> {
  Uint8List? _bytes;
  bool _failed = false;

  @override
  void initState() {
    super.initState();
    if (widget.file.sizeBytes <= defaultMaxFileBytes) {
      _load();
    }
  }

  @override
  void didUpdateWidget(covariant _ImageAttachment oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (widget.file.id != oldWidget.file.id) {
      _bytes = null;
      _failed = false;
      if (widget.file.sizeBytes <= defaultMaxFileBytes) {
        _load();
      }
    }
  }

  Future<void> _load() async {
    final targetId = widget.file.id;
    try {
      final (_, bytes) = await widget.loadAttachment(widget.file);
      if (mounted && widget.file.id == targetId) setState(() => _bytes = bytes);
    } on Object {
      if (mounted && widget.file.id == targetId) setState(() => _failed = true);
    }
  }

  @override
  Widget build(BuildContext context) {
    final c = context.neo;
    final bytes = _bytes;
    final cleanName = sanitizeChatSingleLine(widget.file.name);
    return NeoPressable(
      onPressed: widget.onTap,
      semanticLabel: cleanName,
      builder: (context, state) => Container(
        constraints: const BoxConstraints(maxWidth: 220, maxHeight: 180, minWidth: 120, minHeight: 80),
        decoration: BoxDecoration(
          color: c.bg,
          borderRadius: BorderRadius.circular(NeoRadius.s),
          border: Border.all(color: state.focused ? c.focus : c.line, width: state.focused ? 2 : 1),
        ),
        clipBehavior: Clip.antiAlias,
        child: bytes != null
            ? Image.memory(
                bytes,
                fit: BoxFit.cover,
                cacheWidth: 660,
                errorBuilder: (_, _, _) => _imageFallback(c, cleanName),
              )
            : _imageFallback(c, cleanName),
      ),
    );
  }

  Widget _imageFallback(NeoColors c, String cleanName) => Padding(
    padding: const EdgeInsets.all(NeoSpace.s3),
    child: Row(
      mainAxisSize: MainAxisSize.min,
      children: [
        Icon(_failed ? NeoIcons.problem : NeoIcons.photo, size: 20, color: c.ink2),
        const SizedBox(width: NeoSpace.s2),
        Flexible(
          child: Text(
            cleanName,
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
            style: NeoText.caption.copyWith(color: c.ink2),
          ),
        ),
      ],
    ),
  );
}

class _FileAttachment extends StatelessWidget {
  const _FileAttachment({required this.file, required this.onOpen, required this.onSave});

  final ChatFile file;
  final VoidCallback onOpen;
  final VoidCallback onSave;

  @override
  Widget build(BuildContext context) {
    final l10n = context.l10n;
    final c = context.neo;
    final cleanName = sanitizeChatSingleLine(file.name);
    final canOpen = isSafeToOpenAttachment(fileName: file.name, mimeType: file.mediaType);
    // The file as a row inside its message, without a box of its own.
    return Padding(
      padding: const EdgeInsetsDirectional.symmetric(vertical: NeoSpace.s1),
      child: Row(
        mainAxisSize: MainAxisSize.min,
        children: [
          Icon(NeoIcons.file, size: 20, color: c.ink2),
          const SizedBox(width: NeoSpace.s2),
          Flexible(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              mainAxisSize: MainAxisSize.min,
              children: [
                Text(
                  cleanName,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: NeoText.bodyStrong.copyWith(color: c.ink),
                ),
                Text(formatFileSize(file.sizeBytes), style: NeoText.caption.copyWith(color: c.ink2)),
              ],
            ),
          ),
          if (canOpen) NeoIconButton(icon: NeoIcons.openOutside, label: l10n.chatOpenFile, onPressed: onOpen),
          NeoIconButton(icon: NeoIcons.download, label: l10n.chatSaveFile, onPressed: onSave),
        ],
      ),
    );
  }
}

/// Queued / sending / failed local outbox message with visible state, Cancel and Retry.
class _OutboxMessageTile extends StatelessWidget {
  const _OutboxMessageTile({required this.message, required this.onCancel, required this.onRetry, super.key});

  final OutboxMessage message;
  final VoidCallback onCancel;
  final VoidCallback onRetry;

  @override
  Widget build(BuildContext context) {
    final l10n = context.l10n;
    final c = context.neo;
    final isFailed = message.status == OutboxStatus.failed;
    final statusLabel = switch (message.status) {
      OutboxStatus.queued => l10n.chatOfflineQueued,
      OutboxStatus.sending => l10n.chatSending,
      OutboxStatus.failed =>
        message.error?.isNotEmpty == true ? '${l10n.chatSendFailed}, ${message.error}' : l10n.chatSendFailed,
    };

    return Padding(
      padding: const EdgeInsets.only(top: NeoSpace.s2),
      child: LayoutBuilder(
        builder: (context, constraints) {
          final maxWidth = (constraints.maxWidth * 0.82).clamp(180.0, 520.0);
          return Align(
            alignment: AlignmentDirectional.centerEnd,
            child: ConstrainedBox(
              constraints: BoxConstraints(maxWidth: maxWidth),
              child: Container(
                padding: const EdgeInsets.symmetric(horizontal: NeoSpace.s3, vertical: NeoSpace.s2),
                decoration: BoxDecoration(
                  color: c.fill,
                  border: isFailed ? Border.all(color: c.red) : null,
                  borderRadius: BorderRadius.circular(NeoRadius.m),
                ),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    if (message.replyTo != null) _ReplyQuote(replyTo: message.replyTo!),
                    if (message.body.isNotEmpty)
                      Text(sanitizeChatText(message.body), style: NeoText.body.copyWith(color: c.ink)),
                    if (message.attachments.isNotEmpty)
                      Padding(
                        padding: const EdgeInsets.only(top: NeoSpace.s1),
                        child: Text(
                          l10n.chatFilesCount(message.attachments.length.toString()),
                          style: NeoText.caption.copyWith(color: c.ink2),
                        ),
                      ),
                    const SizedBox(height: NeoSpace.s1),
                    Row(
                      mainAxisSize: MainAxisSize.min,
                      children: [
                        Icon(isFailed ? NeoIcons.problem : NeoIcons.clock, size: 14, color: isFailed ? c.red : c.ink2),
                        const SizedBox(width: 4),
                        Flexible(
                          child: Text(statusLabel, style: NeoText.caption.copyWith(color: isFailed ? c.red : c.ink2)),
                        ),
                      ],
                    ),
                    if (message.status != OutboxStatus.sending)
                      Padding(
                        padding: const EdgeInsets.only(top: NeoSpace.s1),
                        child: Wrap(
                          spacing: NeoSpace.s2,
                          children: [
                            NeoTextButton(label: l10n.cancel, onPressed: onCancel),
                            NeoTextButton(label: l10n.chatRetry, onPressed: onRetry),
                          ],
                        ),
                      ),
                  ],
                ),
              ),
            ),
          );
        },
      ),
    );
  }
}

class _Composer extends StatelessWidget {
  const _Composer({
    required this.controller,
    required this.focusNode,
    required this.conversation,
    required this.replyTo,
    required this.editing,
    required this.pendingUploads,
    required this.quickReplies,
    required this.onChanged,
    required this.onCancelReply,
    required this.onCancelEdit,
    required this.onRetryUpload,
    required this.onRemoveUpload,
    required this.onAttach,
    required this.onQuickReply,
    required this.onSubmit,
  });

  final TextEditingController controller;
  final FocusNode focusNode;
  final ChatConversation conversation;
  final ChatMessage? replyTo;
  final ChatMessage? editing;
  final List<PendingUpload> pendingUploads;
  final List<ChatQuickReply> quickReplies;
  final ValueChanged<String> onChanged;
  final VoidCallback onCancelReply;
  final VoidCallback onCancelEdit;
  final ValueChanged<String> onRetryUpload;
  final ValueChanged<String> onRemoveUpload;
  final void Function(BuildContext anchor) onAttach;
  final void Function(BuildContext anchor) onQuickReply;
  final VoidCallback onSubmit;

  @override
  Widget build(BuildContext context) {
    final l10n = context.l10n;
    final c = context.neo;
    final text = controller.text;
    final maxChars = conversation.kind == 'external' ? maxSmsMessageChars : maxTeamMessageChars;
    final tooLong = text.characters.length > maxChars;
    final uploading = pendingUploads.any((u) => u.status == AttachmentUploadStatus.uploading);
    final hasUploaded = pendingUploads.any((u) => u.status == AttachmentUploadStatus.uploaded);
    final canSend = !tooLong && !uploading && (text.trim().isNotEmpty || (editing == null && hasUploaded));

    return Container(
      padding: EdgeInsetsDirectional.fromSTEB(
        NeoSpace.s2,
        NeoSpace.s2,
        NeoSpace.s2,
        NeoSpace.s2 + MediaQuery.viewPaddingOf(context).bottom,
      ),
      decoration: BoxDecoration(
        color: c.bg,
        border: Border(top: BorderSide(color: c.line)),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        mainAxisSize: MainAxisSize.min,
        children: [
          if (replyTo != null)
            _ComposerBanner(
              title: l10n.chatReplyingTo(sanitizeChatSingleLine(replyTo!.author.name)),
              subtitle: sanitizeChatSingleLine(replyTo!.body),
              cancelLabel: l10n.chatCancelReply,
              onCancel: onCancelReply,
            ),
          if (editing != null)
            _ComposerBanner(
              title: l10n.chatEditing,
              subtitle: editing!.body,
              cancelLabel: l10n.chatCancelEdit,
              onCancel: onCancelEdit,
            ),
          if (pendingUploads.isNotEmpty)
            Padding(
              padding: const EdgeInsets.only(bottom: NeoSpace.s2),
              child: Column(
                mainAxisSize: MainAxisSize.min,
                children: [
                  for (final u in pendingUploads)
                    _UploadProgressChip(
                      upload: u,
                      onRetry: () => onRetryUpload(u.localId),
                      onRemove: () => onRemoveUpload(u.localId),
                    ),
                ],
              ),
            ),
          if (tooLong)
            Padding(
              padding: const EdgeInsetsDirectional.only(start: NeoSpace.s2, bottom: NeoSpace.s1),
              child: Text(l10n.chatTooLong(maxChars.toString()), style: NeoText.caption.copyWith(color: c.red)),
            ),
          Row(
            crossAxisAlignment: CrossAxisAlignment.end,
            children: [
              if (editing == null && conversation.kind != 'external')
                Builder(
                  builder: (anchor) =>
                      NeoIconButton(icon: NeoIcons.attach, label: l10n.chatAttach, onPressed: () => onAttach(anchor)),
                ),
              if (editing == null && quickReplies.isNotEmpty)
                Builder(
                  builder: (anchor) => NeoIconButton(
                    icon: NeoIcons.quickReply,
                    label: l10n.chatQuickReplies,
                    onPressed: () => onQuickReply(anchor),
                  ),
                ),
              Expanded(
                child: TextField(
                  controller: controller,
                  focusNode: focusNode,
                  minLines: 1,
                  maxLines: 5,
                  textInputAction: TextInputAction.newline,
                  onChanged: onChanged,
                  style: NeoText.body.copyWith(color: c.ink),
                  cursorColor: c.ink,
                  decoration: InputDecoration(
                    hintText: l10n.chatWriteMessage,
                    hintStyle: NeoText.body.copyWith(color: c.ink3),
                    isDense: true,
                    filled: true,
                    fillColor: c.bg,
                    contentPadding: const EdgeInsets.symmetric(horizontal: NeoSpace.s3, vertical: 11),
                    border: OutlineInputBorder(
                      borderRadius: BorderRadius.circular(NeoRadius.m),
                      borderSide: BorderSide(color: c.lineStrong),
                    ),
                    enabledBorder: OutlineInputBorder(
                      borderRadius: BorderRadius.circular(NeoRadius.m),
                      borderSide: BorderSide(color: c.lineStrong),
                    ),
                    focusedBorder: OutlineInputBorder(
                      borderRadius: BorderRadius.circular(NeoRadius.m),
                      borderSide: BorderSide(color: c.focus, width: 2),
                    ),
                  ),
                ),
              ),
              const SizedBox(width: NeoSpace.s1),
              NeoIconButton(
                icon: editing != null ? NeoIcons.check : NeoIcons.send,
                disc: true,
                label: editing != null ? l10n.chatSaveEdit : l10n.chatSend,
                onPressed: canSend ? onSubmit : null,
              ),
            ],
          ),
        ],
      ),
    );
  }
}

class _ComposerBanner extends StatelessWidget {
  const _ComposerBanner({
    required this.title,
    required this.subtitle,
    required this.cancelLabel,
    required this.onCancel,
  });

  final String title;
  final String subtitle;
  final String cancelLabel;
  final VoidCallback onCancel;

  @override
  Widget build(BuildContext context) {
    final c = context.neo;
    return Container(
      // What the reply answers: a plain row over the field, no bar.
      margin: const EdgeInsets.only(bottom: NeoSpace.s2),
      padding: const EdgeInsetsDirectional.only(start: NeoSpace.s1),
      child: Row(
        children: [
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              mainAxisSize: MainAxisSize.min,
              children: [
                Text(
                  title,
                  style: NeoText.caption.copyWith(color: c.ink, fontWeight: FontWeight.w500),
                ),
                if (subtitle.isNotEmpty)
                  Text(
                    subtitle,
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: NeoText.caption.copyWith(color: c.ink2),
                  ),
              ],
            ),
          ),
          NeoIconButton(icon: NeoIcons.close, label: cancelLabel, onPressed: onCancel),
        ],
      ),
    );
  }
}

class _UploadProgressChip extends StatelessWidget {
  const _UploadProgressChip({required this.upload, required this.onRetry, required this.onRemove});

  final PendingUpload upload;
  final VoidCallback onRetry;
  final VoidCallback onRemove;

  @override
  Widget build(BuildContext context) {
    final l10n = context.l10n;
    final c = context.neo;
    final failed = upload.status == AttachmentUploadStatus.failed;
    final uploading = upload.status == AttachmentUploadStatus.uploading;
    final percent = (upload.progress * 100).round().clamp(0, 100);

    return Container(
      margin: const EdgeInsets.only(bottom: NeoSpace.s1),
      padding: const EdgeInsetsDirectional.fromSTEB(NeoSpace.s1, 0, 0, 0),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        mainAxisSize: MainAxisSize.min,
        children: [
          Row(
            children: [
              Icon(failed ? NeoIcons.problem : NeoIcons.file, size: 18, color: failed ? c.red : c.ink2),
              const SizedBox(width: NeoSpace.s2),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    Text(
                      upload.file.name,
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: NeoText.caption.copyWith(color: c.ink, fontWeight: FontWeight.w500),
                    ),
                    Text(
                      failed
                          ? (upload.error == photoUnsupportedUploadError
                                ? l10n.chatPhotoUnsupported(l10n.chatChooseFile)
                                : (upload.error?.isNotEmpty == true ? upload.error! : l10n.chatUploadFailed))
                          : uploading
                          ? l10n.chatUploading(percent.toString())
                          : formatFileSize(upload.file.sizeBytes),
                      style: NeoText.caption.copyWith(color: failed ? c.red : c.ink2),
                    ),
                  ],
                ),
              ),
              if (failed && upload.error != photoUnsupportedUploadError)
                NeoTextButton(label: l10n.chatRetry, onPressed: onRetry),
              NeoIconButton(icon: NeoIcons.close, label: l10n.chatRemoveFile(upload.file.name), onPressed: onRemove),
            ],
          ),
          if (uploading)
            Padding(
              padding: const EdgeInsets.only(top: 4, bottom: 2, right: NeoSpace.s2),
              child: Container(
                height: 2,
                color: c.line,
                alignment: AlignmentDirectional.centerStart,
                child: FractionallySizedBox(
                  widthFactor: upload.progress.clamp(0.05, 1.0),
                  child: Container(height: 2, color: c.ink),
                ),
              ),
            ),
        ],
      ),
    );
  }
}
