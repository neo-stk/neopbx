import 'dart:async';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:material_ui/material_ui.dart';

import '../../app/providers.dart';
import '../../core/api/generated/neopbx_api.g.dart' hide Provider;
import '../../core/platform/desktop_platform.dart';
import '../../design/design.dart';
import '../../l10n/l10n.dart';
import '../recent/recent_screen.dart';
import '../team/pictures.dart';
import 'chat_conversation_view.dart';
import 'chat_logic.dart';
import 'chat_models.dart';
import 'chat_providers.dart';
import 'chat_sheets.dart';

/// Minimum content width inside the Chat tab for showing the conversation list
/// and the open conversation side by side (e.g. tablet landscape: 799 px).
const double chatSplitWidth = 600;

/// Keeps [chatForegroundProvider] in sync with the OS app lifecycle so live
/// chat messages arriving while backgrounded show local notifications.
class ChatLifecycleObserver extends ConsumerStatefulWidget {
  const ChatLifecycleObserver({required this.child, super.key});

  final Widget child;

  @override
  ConsumerState<ChatLifecycleObserver> createState() => _ChatLifecycleObserverState();
}

class _ChatLifecycleObserverState extends ConsumerState<ChatLifecycleObserver> with WidgetsBindingObserver {
  bool _wasBackgrounded = false;

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
  }

  @override
  void dispose() {
    WidgetsBinding.instance.removeObserver(this);
    super.dispose();
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    final resumed = state == AppLifecycleState.resumed;
    ref.read(chatForegroundProvider.notifier).setForeground(appOnScreen(state));
    if (state == AppLifecycleState.paused || state == AppLifecycleState.hidden) {
      _wasBackgrounded = true;
    } else if (resumed && _wasBackgrounded) {
      _wasBackgrounded = false;
      ref.read(activeConnectionProvider).value?.liveEvents().reconnectNow();
    }
  }

  @override
  Widget build(BuildContext context) {
    final l10n = context.l10n;
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!mounted) return;
      ref
          .read(chatNotificationStringsProvider.notifier)
          .update(
            ChatNotificationStrings(
              replyLabel: l10n.chatNotificationReply,
              replyHint: l10n.chatNotificationReplyHint,
              channelName: l10n.chatNotificationChannel,
              newMessageFallback: l10n.chatNewMessage,
            ),
          );
    });
    return widget.child;
  }
}

/// The Chat tab: conversation list, live unread counts, search, filters,
/// and side-by-side conversation view when wide enough.
class ChatScreen extends ConsumerStatefulWidget {
  const ChatScreen({super.key, this.initialSelectedId});

  final String? initialSelectedId;

  @override
  ConsumerState<ChatScreen> createState() => _ChatScreenState();
}

class _ChatScreenState extends ConsumerState<ChatScreen> {
  final _searchCtrl = TextEditingController();

  @override
  void initState() {
    super.initState();
    final initial = widget.initialSelectedId;
    if (initial != null && initial.isNotEmpty) {
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (mounted) {
          ref.read(chatControllerProvider.notifier).selectConversation(initial);
        }
      });
    }
  }

  @override
  void didUpdateWidget(covariant ChatScreen oldWidget) {
    super.didUpdateWidget(oldWidget);
    final next = widget.initialSelectedId;
    if (next != null && next != oldWidget.initialSelectedId) {
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (mounted) {
          ref.read(chatControllerProvider.notifier).selectConversation(next);
        }
      });
    }
  }

  @override
  void dispose() {
    _searchCtrl.dispose();
    super.dispose();
  }

  void _syncNotificationStrings(AppLocalizations l10n) {
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!mounted) return;
      ref
          .read(chatNotificationStringsProvider.notifier)
          .update(
            ChatNotificationStrings(
              replyLabel: l10n.chatNotificationReply,
              replyHint: l10n.chatNotificationReplyHint,
              channelName: l10n.chatNotificationChannel,
              newMessageFallback: l10n.chatNewMessage,
            ),
          );
    });
  }

  Future<void> _startNewConversation({required bool split, BuildContext? anchor}) async {
    final createdId = await showNewConversationSheet(context, ref, anchor: anchor);
    if (!mounted || createdId == null) return;
    _openConversation(createdId, split: split);
  }

  void _openConversation(String id, {required bool split}) {
    if (split) {
      ref.read(chatControllerProvider.notifier).selectConversation(id);
    } else {
      context.push('/chat/${Uri.encodeComponent(id)}');
    }
  }

  @override
  Widget build(BuildContext context) {
    final l10n = context.l10n;
    final c = context.neo;
    _syncNotificationStrings(l10n);

    final state = ref.watch(chatControllerProvider);
    final activeSystem = ref.watch(activeSystemProvider);

    if (state.signedOut) {
      return TabPage(
        child: EmptyState(
          icon: NeoIcons.lock,
          title: l10n.systemsSignedOut,
          text: l10n.chatSignedOut,
          action: activeSystem == null
              ? null
              : NeoButton(
                  label: l10n.signIn,
                  kind: NeoButtonKind.primary,
                  onPressed: () => context.push('/add?system=${Uri.encodeComponent(activeSystem.id)}'),
                ),
        ),
      );
    }

    if (state.forbidden) {
      final detail = (state.error != null && state.error!.isNotEmpty && state.error != 'Forbidden')
          ? state.error!
          : l10n.chatNoPermission;
      return TabPage(
        child: EmptyState(icon: NeoIcons.lock, title: l10n.chatForbidden, text: detail),
      );
    }

    if (state.loading && state.conversations.isEmpty && state.search.isEmpty) {
      return Center(
        child: Text(l10n.chatLoadingConversations, style: NeoText.body.copyWith(color: c.ink2)),
      );
    }

    if (state.error != null && state.conversations.isEmpty && state.search.isEmpty) {
      return TabPage(
        child: EmptyState(
          icon: NeoIcons.problem,
          title: l10n.chatLoadFailed,
          text: state.error!,
          action: NeoButton(
            label: l10n.chatRetry,
            onPressed: () => unawaited(ref.read(chatControllerProvider.notifier).refresh()),
          ),
        ),
      );
    }

    final completelyEmpty =
        state.conversations.isEmpty &&
        state.search.trim().isEmpty &&
        state.show == ChatShowFilter.all &&
        !state.searchLoading;

    return LayoutBuilder(
      builder: (context, constraints) {
        final split = constraints.maxWidth >= chatSplitWidth;
        if (completelyEmpty) {
          return TabPage(
            child: EmptyState(
              icon: NeoIcons.chat,
              title: l10n.chatEmptyTitle,
              text: l10n.chatEmptyText,
              action: Builder(
                builder: (anchor) => NeoButton(
                  label: l10n.chatNew,
                  icon: NeoIcons.plus,
                  onPressed: () => unawaited(_startNewConversation(split: split, anchor: anchor)),
                ),
              ),
            ),
          );
        }

        final selectedId =
            state.selectedId ?? (split && state.conversations.isNotEmpty ? state.conversations.first.id : null);

        final listPane = _ConversationListPane(
          state: state,
          searchController: _searchCtrl,
          selectedId: split ? selectedId : null,
          onSelect: (id) => _openConversation(id, split: split),
          onNew: (anchor) => unawaited(_startNewConversation(split: split, anchor: anchor)),
        );

        if (!split) return listPane;

        return Row(
          children: [
            SizedBox(width: 280, child: listPane),
            VerticalDivider(width: 1, thickness: 1, color: c.line),
            Expanded(
              child: selectedId != null
                  ? ChatConversationView(key: ValueKey('${state.systemId}:$selectedId'), conversationId: selectedId)
                  : Center(
                      child: EmptyState(icon: NeoIcons.chat, title: l10n.chatNoConversation, text: l10n.chatPick),
                    ),
            ),
          ],
        );
      },
    );
  }
}

/// Standalone route for `/chat/:id`. Collapses into the split view when the
/// viewport is wide enough, and shows a full-screen conversation on phones.
class ChatConversationScreen extends StatelessWidget {
  const ChatConversationScreen({required this.conversationId, super.key});

  final String conversationId;

  @override
  Widget build(BuildContext context) => LayoutBuilder(
    builder: (context, constraints) {
      if (constraints.maxWidth >= chatSplitWidth) {
        return ChatScreen(initialSelectedId: conversationId);
      }
      return ChatConversationView(
        conversationId: conversationId,
        showBack: true,
        onBack: () {
          if (context.canPop()) {
            context.pop();
          } else {
            context.go('/chat');
          }
        },
      );
    },
  );
}

class _ConversationListPane extends ConsumerWidget {
  const _ConversationListPane({
    required this.state,
    required this.searchController,
    required this.selectedId,
    required this.onSelect,
    required this.onNew,
  });

  final ChatListState state;
  final TextEditingController searchController;
  final String? selectedId;
  final ValueChanged<String> onSelect;
  final void Function(BuildContext anchor) onNew;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = context.l10n;
    final c = context.neo;
    final ctrl = ref.read(chatControllerProvider.notifier);
    final now = ref.watch(chatClockProvider)();
    final localeName = Localizations.localeOf(context).toLanguageTag();

    if (searchController.text != state.search) {
      searchController.value = TextEditingValue(
        text: state.search,
        selection: TextSelection.collapsed(offset: state.search.length),
      );
    }

    return ColoredBox(
      color: c.bg,
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Padding(
            padding: const EdgeInsetsDirectional.fromSTEB(NeoSpace.s4, NeoSpace.s3, NeoSpace.s3, NeoSpace.s2),
            child: Row(
              children: [
                Expanded(
                  child: TextField(
                    controller: searchController,
                    onChanged: ctrl.setSearchQuery,
                    textInputAction: TextInputAction.search,
                    style: NeoText.body.copyWith(color: c.ink),
                    cursorColor: c.ink,
                    decoration: InputDecoration(
                      hintText: l10n.chatSearchConversations,
                      hintStyle: NeoText.body.copyWith(color: c.ink3),
                      isDense: true,
                      filled: true,
                      fillColor: c.bg,
                      prefixIcon: Icon(NeoIcons.search, size: 20, color: c.ink2),
                      suffixIcon: state.search.isEmpty
                          ? null
                          : NeoIconButton(
                              icon: NeoIcons.close,
                              label: l10n.close,
                              onPressed: () {
                                searchController.clear();
                                ctrl.setSearchQuery('');
                              },
                            ),
                      contentPadding: const EdgeInsets.symmetric(horizontal: NeoSpace.s3, vertical: 10),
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
                const SizedBox(width: NeoSpace.s2),
                Builder(
                  builder: (anchor) =>
                      NeoIconButton(icon: NeoIcons.plus, label: l10n.chatNew, onPressed: () => onNew(anchor)),
                ),
              ],
            ),
          ),
          if (state.offline)
            Padding(
              padding: const EdgeInsets.fromLTRB(NeoSpace.s4, 0, NeoSpace.s4, NeoSpace.s2),
              child: NoticeBox(text: l10n.chatOffline, icon: NeoIcons.offline),
            ),
          if (state.showExternalFilters)
            Padding(
              padding: const EdgeInsets.symmetric(horizontal: NeoSpace.s4),
              child: FilterChips<ChatShowFilter>(
                values: ChatShowFilter.values,
                selected: state.show,
                labelOf: (f) => switch (f) {
                  ChatShowFilter.all => l10n.chatShowAll,
                  ChatShowFilter.team => l10n.chatShowTeam,
                  ChatShowFilter.external => l10n.chatShowExternal,
                  ChatShowFilter.waiting => l10n.chatShowWaiting,
                  ChatShowFilter.mine => l10n.chatShowMine,
                  ChatShowFilter.closed => l10n.chatShowClosed,
                },
                onChanged: (next) => unawaited(ctrl.setShowFilter(next)),
              ),
            ),
          const Hairline(),
          Expanded(
            child: Semantics(
              label: l10n.chatConversations,
              child: RefreshIndicator(
                color: c.ink,
                backgroundColor: c.raised,
                onRefresh: ctrl.refresh,
                child: state.conversations.isEmpty && state.searchResults.isEmpty
                    ? ListView(
                        physics: const AlwaysScrollableScrollPhysics(),
                        children: [
                          EmptyState(
                            icon: NeoIcons.chat,
                            title: l10n.chatNoConversationsFiltered,
                            text: state.search.trim().isNotEmpty ? l10n.commonNobodyMatches : l10n.chatEmptyText,
                          ),
                        ],
                      )
                    : ListView(
                        physics: const AlwaysScrollableScrollPhysics(),
                        padding: const EdgeInsets.symmetric(horizontal: NeoSpace.s3),
                        children: [
                          for (final conv in state.conversations)
                            _ConversationListRow(
                              conversation: conv,
                              peerInfo: peerInfoFor(conv, state.people, state.presenceByExtension),
                              draft: state.drafts[conv.id],
                              myDisplayName: state.viewer.displayName,
                              selected: conv.id == selectedId,
                              now: now,
                              localeName: localeName,
                              onPressed: () => onSelect(conv.id),
                            ),
                          if (state.search.trim().isNotEmpty && state.searchResults.isNotEmpty) ...[
                            GroupLabel(l10n.chatMessagesMatching),
                            for (final hit in state.searchResults)
                              NeoRow(
                                title: sanitizeChatSingleLine(hit.conversationTitle),
                                subtitle: sanitizeChatSingleLine(hit.message.body),
                                trailing: Text(
                                  formatConversationTime(hit.message.createdAt, now, l10n, localeName),
                                  style: NeoText.caption.copyWith(color: c.ink2),
                                ),
                                onPressed: () => onSelect(hit.message.conversationId),
                              ),
                          ],
                        ],
                      ),
              ),
            ),
          ),
        ],
      ),
    );
  }
}

class _ConversationListRow extends StatelessWidget {
  const _ConversationListRow({
    required this.conversation,
    required this.peerInfo,
    required this.draft,
    required this.myDisplayName,
    required this.selected,
    required this.now,
    required this.localeName,
    required this.onPressed,
  });

  final ChatConversation conversation;
  final ChatPeerInfo? peerInfo;
  final String? draft;
  final String myDisplayName;
  final bool selected;
  final DateTime now;
  final String localeName;
  final VoidCallback onPressed;

  @override
  Widget build(BuildContext context) {
    final l10n = context.l10n;
    final c = context.neo;
    final preview = conversationPreviewText(conversation, l10n, draft: draft, myDisplayName: myDisplayName);
    final time = formatConversationTime(conversation.lastMessageAt ?? conversation.updatedAt, now, l10n, localeName);
    final unread = conversation.unreadCount;
    final externalTag = conversation.kind == 'external' ? conversationStateLabel(conversation.state, l10n) : '';
    final cleanTitle = sanitizeChatSingleLine(conversation.title);

    final leading = switch (conversation.kind) {
      'external' => Container(
        width: NeoSize.avatarRow,
        height: NeoSize.avatarRow,
        decoration: BoxDecoration(
          shape: BoxShape.circle,
          border: Border.all(color: c.lineStrong),
        ),
        child: Icon(NeoIcons.sms, size: 18, color: c.ink2),
      ),
      'department' => Container(
        width: NeoSize.avatarRow,
        height: NeoSize.avatarRow,
        decoration: BoxDecoration(
          shape: BoxShape.circle,
          border: Border.all(color: c.lineStrong),
        ),
        child: Icon(NeoIcons.team, size: 18, color: c.ink2),
      ),
      _ => PersonAvatar(name: cleanTitle, accountId: conversation.kind == 'direct' ? conversation.peer?.id : null),
    };

    return NeoRow(
      title: cleanTitle,
      leading: leading,
      selected: selected,
      emphasized: unread > 0,
      subtitleWidget: Row(
        children: [
          if (peerInfo != null) ...[PresenceMark(kind: peerInfo!.presenceKind), const SizedBox(width: 6)],
          if (externalTag.isNotEmpty) ...[
            Text(
              '$externalTag, ',
              style: NeoText.caption.copyWith(color: c.ink2, fontWeight: FontWeight.w500),
            ),
          ],
          Expanded(
            child: Text(
              preview,
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              style: NeoText.body.copyWith(color: unread > 0 ? c.ink : c.ink2),
            ),
          ),
          if (conversation.muted) ...[const SizedBox(width: 4), Icon(NeoIcons.muted, size: 14, color: c.ink3)],
        ],
      ),
      trailing: Column(
        mainAxisSize: MainAxisSize.min,
        crossAxisAlignment: CrossAxisAlignment.end,
        children: [
          if (time.isNotEmpty) Text(time, style: NeoText.caption.copyWith(color: c.ink2)),
          if (unread > 0) ...[
            const SizedBox(height: 4),
            Container(
              constraints: const BoxConstraints(minWidth: 22, minHeight: 22),
              padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 3),
              alignment: Alignment.center,
              decoration: BoxDecoration(color: c.ink, borderRadius: BorderRadius.circular(NeoRadius.round)),
              child: Text(
                unread > 99 ? '99+' : unread.toString(),
                textScaler: MediaQuery.textScalerOf(context).clamp(maxScaleFactor: 1.5),
                style: NeoText.caption.copyWith(color: c.inverse, fontWeight: FontWeight.w600, height: 1),
              ),
            ),
          ],
        ],
      ),
      onPressed: onPressed,
    );
  }
}
