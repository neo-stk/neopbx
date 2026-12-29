import 'dart:async';

import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';

import '../../core/api/api_caller.dart';
import '../../core/api/generated/neopbx_api.g.dart' hide Provider;
import '../../design/design.dart';
import '../../l10n/l10n.dart';
import '../calls/call_providers.dart';
import '../dialpad/number_format.dart';
import '../team/pictures.dart';
import 'chat_logic.dart';
import 'chat_models.dart';
import 'chat_providers.dart';

/// Starts a direct conversation, a group conversation or an external SMS thread.
/// Returns the created conversation's id, or null if dismissed.
Future<String?> showNewConversationSheet(BuildContext context, WidgetRef ref, {BuildContext? anchor}) =>
    showNeoSheet<String>(
      context: context,
      anchor: anchor,
      builder: (sheetContext, bottom) => _NewConversationSheet(bottom: bottom),
    );

enum _NewKind { direct, group, sms }

class _NewConversationSheet extends ConsumerStatefulWidget {
  const _NewConversationSheet({required this.bottom});

  final bool bottom;

  @override
  ConsumerState<_NewConversationSheet> createState() => _NewConversationSheetState();
}

class _NewConversationSheetState extends ConsumerState<_NewConversationSheet> {
  _NewKind _kind = _NewKind.direct;
  final _searchCtrl = TextEditingController();
  final _groupTitleCtrl = TextEditingController();
  final _smsToCtrl = TextEditingController();
  final _smsBodyCtrl = TextEditingController();

  List<ChatPersonResult> _people = const [];
  List<ChatSMSNumber> _smsNumbers = const [];
  final _selectedIds = <String>{};
  String? _selectedSmsNumberId;
  bool _loadingPeople = true;
  bool _loadingNumbers = false;
  bool _submitting = false;
  String? _error;
  int _searchGen = 0;

  @override
  void initState() {
    super.initState();
    _loadPeople();
    if (ref.read(chatControllerProvider).viewer.canViewExternal) {
      _loadSmsNumbers();
    }
  }

  @override
  void dispose() {
    _searchCtrl.dispose();
    _groupTitleCtrl.dispose();
    _smsToCtrl.dispose();
    _smsBodyCtrl.dispose();
    super.dispose();
  }

  Future<void> _loadPeople([String? query]) async {
    final gen = ++_searchGen;
    setState(() {
      _loadingPeople = true;
      _error = null;
    });
    final list = await ref.read(chatControllerProvider.notifier).listPeople(search: query);
    if (!mounted || gen != _searchGen) return;
    final myId = ref.read(chatControllerProvider).viewer.accountId;
    setState(() {
      _people = list.where((p) => p.id != myId).toList();
      _loadingPeople = false;
    });
  }

  Future<void> _loadSmsNumbers() async {
    setState(() => _loadingNumbers = true);
    final list = await ref.read(chatControllerProvider.notifier).listSmsNumbers();
    if (!mounted) return;
    setState(() {
      _smsNumbers = list.where((n) => n.enabled).toList();
      _selectedSmsNumberId ??= _smsNumbers.firstOrNull?.id;
      _loadingNumbers = false;
    });
  }

  Future<void> _startDirect(ChatPersonResult person) async {
    if (_submitting) return;
    setState(() {
      _submitting = true;
      _error = null;
    });
    try {
      final conv = await ref.read(chatControllerProvider.notifier).startDirect(person.id);
      if (mounted) Navigator.of(context).pop(conv.id);
    } on ApiException catch (e) {
      if (!mounted) return;
      setState(() {
        _submitting = false;
        _error = e.message.isNotEmpty ? e.message : context.l10n.chatStartFailed;
      });
    }
  }

  Future<void> _startGroup() async {
    if (_submitting) return;
    final title = _groupTitleCtrl.text.trim();
    if (title.isEmpty || _selectedIds.isEmpty) return;
    setState(() {
      _submitting = true;
      _error = null;
    });
    try {
      final conv = await ref
          .read(chatControllerProvider.notifier)
          .startGroup(title: title, accountIds: _selectedIds.toList());
      if (mounted) Navigator.of(context).pop(conv.id);
    } on ApiException catch (e) {
      if (!mounted) return;
      setState(() {
        _submitting = false;
        _error = e.message.isNotEmpty ? e.message : context.l10n.chatStartFailed;
      });
    }
  }

  Future<void> _startSms() async {
    if (_submitting) return;
    final numberId = _selectedSmsNumberId;
    final to = _smsToCtrl.text.trim();
    if (numberId == null || to.isEmpty) return;
    setState(() {
      _submitting = true;
      _error = null;
    });
    try {
      final body = _smsBodyCtrl.text.trim();
      final conv = await ref
          .read(chatControllerProvider.notifier)
          .startSms(numberId: numberId, to: to, body: body.isEmpty ? null : body);
      if (mounted) Navigator.of(context).pop(conv.id);
    } on ApiException catch (e) {
      if (!mounted) return;
      setState(() {
        _submitting = false;
        _error = e.message.isNotEmpty ? e.message : context.l10n.chatStartFailed;
      });
    }
  }

  @override
  Widget build(BuildContext context) {
    final l10n = context.l10n;
    final c = context.neo;
    final canSms = ref.watch(chatControllerProvider).viewer.canViewExternal;
    final kinds = <_NewKind>[_NewKind.direct, _NewKind.group, if (canSms) _NewKind.sms];

    final actions = <Widget>[
      if (_kind == _NewKind.group)
        NeoButton(
          label: l10n.chatStart,
          kind: NeoButtonKind.primary,
          onPressed: (!_submitting && _groupTitleCtrl.text.trim().isNotEmpty && _selectedIds.isNotEmpty)
              ? _startGroup
              : null,
        ),
      if (_kind == _NewKind.sms)
        NeoButton(
          label: l10n.chatStart,
          kind: NeoButtonKind.primary,
          onPressed: (!_submitting && _selectedSmsNumberId != null && _smsToCtrl.text.trim().isNotEmpty)
              ? _startSms
              : null,
        ),
    ];

    return NeoSheet(
      title: l10n.chatNewTitle,
      bottom: widget.bottom,
      actions: actions,
      body: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        mainAxisSize: MainAxisSize.min,
        children: [
          FilterChips<_NewKind>(
            values: kinds,
            selected: _kind,
            labelOf: (k) => switch (k) {
              _NewKind.direct => l10n.chatNewDirect,
              _NewKind.group => l10n.chatNewGroup,
              _NewKind.sms => l10n.chatNewSms,
            },
            onChanged: (next) {
              setState(() {
                _kind = next;
                _error = null;
              });
              if (next == _NewKind.sms && _smsNumbers.isEmpty && !_loadingNumbers) {
                _loadSmsNumbers();
              }
            },
          ),
          if (_error != null) ...[
            const SizedBox(height: NeoSpace.s2),
            NoticeBox(text: _error!, icon: NeoIcons.problem),
          ],
          const SizedBox(height: NeoSpace.s3),
          if (_kind == _NewKind.direct || _kind == _NewKind.group) ...[
            if (_kind == _NewKind.group) ...[
              NeoTextField(label: l10n.chatGroupTitle, controller: _groupTitleCtrl, onChanged: (_) => setState(() {})),
              const SizedBox(height: NeoSpace.s3),
            ],
            NeoTextField(
              label: _kind == _NewKind.direct ? l10n.chatChoosePerson : l10n.chatChooseMembers,
              hint: l10n.chatSearchPeople,
              icon: NeoIcons.search,
              controller: _searchCtrl,
              onChanged: (q) => _loadPeople(q.trim()),
            ),
            const SizedBox(height: NeoSpace.s2),
            if (_loadingPeople)
              Padding(
                padding: const EdgeInsets.symmetric(vertical: NeoSpace.s4),
                child: Text(l10n.chatLoadingPeople, style: NeoText.body.copyWith(color: c.ink2)),
              )
            else if (_people.isEmpty)
              Padding(
                padding: const EdgeInsets.symmetric(vertical: NeoSpace.s4),
                child: Text(
                  _searchCtrl.text.trim().isEmpty ? l10n.chatNoPeople : l10n.chatNoPeopleFound,
                  style: NeoText.body.copyWith(color: c.ink2),
                ),
              )
            else
              for (final person in _people)
                if (_kind == _NewKind.direct)
                  NeoRow(
                    title: person.name,
                    subtitle: [
                      if (person.extension.isNotEmpty) l10n.dialExtension(person.extension),
                      if (person.departments.isNotEmpty) person.departments,
                    ].join(', '),
                    leading: PersonAvatar(name: person.name, accountId: person.id, size: AvatarSize.small),
                    trailing: PresenceMark(kind: person.online ? PresenceKind.available : PresenceKind.offline),
                    onPressed: _submitting ? null : () => _startDirect(person),
                  )
                else
                  OptionRow(
                    title: person.name,
                    subtitle: person.extension.isNotEmpty ? l10n.dialExtension(person.extension) : person.username,
                    leading: PersonAvatar(name: person.name, accountId: person.id, size: AvatarSize.small),
                    selected: _selectedIds.contains(person.id),
                    onPressed: () => setState(() {
                      if (!_selectedIds.remove(person.id)) _selectedIds.add(person.id);
                    }),
                  ),
          ] else ...[
            if (_loadingNumbers)
              Padding(
                padding: const EdgeInsets.symmetric(vertical: NeoSpace.s4),
                child: Text(l10n.chatLoadingPeople, style: NeoText.body.copyWith(color: c.ink2)),
              )
            else if (_smsNumbers.isEmpty)
              NoticeBox(text: l10n.chatNoSmsNumbers, icon: NeoIcons.sms)
            else ...[
              Text(l10n.chatSmsFrom, style: NeoText.bodyStrong.copyWith(color: c.ink)),
              const SizedBox(height: NeoSpace.s1),
              for (final num in _smsNumbers)
                OptionRow(
                  title: num.didName.isNotEmpty ? num.didName : formatNumber(num.number),
                  subtitle: formatNumber(num.number),
                  selected: _selectedSmsNumberId == num.id,
                  onPressed: () => setState(() => _selectedSmsNumberId = num.id),
                ),
              const SizedBox(height: NeoSpace.s3),
              NeoTextField(
                label: l10n.chatSmsTo,
                hint: l10n.chatSmsToHint,
                controller: _smsToCtrl,
                keyboardType: TextInputType.phone,
                textDirection: TextDirection.ltr,
                onChanged: (_) => setState(() {}),
              ),
              const SizedBox(height: NeoSpace.s3),
              NeoTextField(
                label: l10n.chatSmsFirstMessage,
                controller: _smsBodyCtrl,
                onChanged: (_) => setState(() {}),
              ),
            ],
          ],
        ],
      ),
    );
  }
}

/// Shows the Person's sheet from a conversation header: presence, extension,
/// department, Call button (`callStarterProvider`), Mute and conversation actions.
Future<void> showPersonSheet({
  required BuildContext context,
  required WidgetRef ref,
  required ChatConversation conversation,
  required ChatPeerInfo? peerInfo,
  BuildContext? anchor,
  VoidCallback? onDeletedOrLeft,
}) => showNeoSheet<void>(
  context: context,
  anchor: anchor,
  builder: (sheetContext, bottom) => Consumer(
    builder: (sheetContext, sheetRef, _) {
      final l10n = sheetContext.l10n;
      final c = sheetContext.neo;
      final thread = sheetRef.watch(chatThreadProvider(conversation.id));
      final conv = thread.conversation ?? conversation;
      final cleanTitle = sanitizeChatSingleLine(conv.title);
      final target = callableTargetOf(conv, peerInfo);
      final callActive = sheetRef.watch(currentCallProvider).value != null;
      final threadCtrl = sheetRef.read(chatThreadProvider(conv.id).notifier);
      final callStarter = sheetRef.read(callStarterProvider);

      return NeoSheet(
        title: cleanTitle,
        bottom: bottom,
        actions: [
          if (target != null)
            NeoButton(
              label: l10n.call,
              icon: NeoIcons.call,
              // Lime only on a phone bottom sheet over scrim; tablet already has the dial pad's lime button.
              kind: bottom ? NeoButtonKind.lime : NeoButtonKind.text,
              onPressed: callActive
                  ? null
                  : () {
                      Navigator.of(sheetContext).pop();
                      callStarter.call(target);
                    },
            ),
        ],
        body: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          mainAxisSize: MainAxisSize.min,
          children: [
            Padding(
              padding: const EdgeInsets.only(bottom: NeoSpace.s3),
              child: Row(
                children: [
                  Avatar(name: cleanTitle, size: AvatarSize.medium),
                  const SizedBox(width: NeoSpace.s3),
                  Expanded(
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        if (peerInfo != null)
                          PresenceLabel(kind: peerInfo.presenceKind, label: presenceLabelFor(peerInfo, l10n))
                        else
                          Text(
                            conversationHeaderSubtitle(conv, peerInfo, l10n),
                            style: NeoText.body.copyWith(color: c.ink2),
                          ),
                        if (peerInfo != null && peerInfo.extension.isNotEmpty)
                          Text(l10n.dialExtension(peerInfo.extension), style: NeoText.caption.copyWith(color: c.ink2)),
                        if (peerInfo != null && peerInfo.departments.isNotEmpty)
                          Text(peerInfo.departments, style: NeoText.caption.copyWith(color: c.ink2)),
                        if (conv.kind == 'external' && (conv.contact?.address.isNotEmpty ?? false))
                          Directionality(
                            textDirection: TextDirection.ltr,
                            child: Text(
                              formatNumber(conv.contact!.address),
                              style: NeoText.caption.copyWith(color: c.ink2),
                            ),
                          ),
                      ],
                    ),
                  ),
                ],
              ),
            ),
            const Hairline(),
            LineRow(
              icon: conv.muted ? NeoIcons.muted : NeoIcons.notifications,
              label: conv.muted ? l10n.chatUnmute : l10n.chatMute,
              opens: false,
              switchValue: conv.muted,
              onPressed: () => unawaited(threadCtrl.toggleMute()),
            ),
            if (conv.can.take)
              LineRow(
                icon: NeoIcons.check,
                label: l10n.chatTake,
                opens: false,
                onPressed: () async {
                  Navigator.of(sheetContext).pop();
                  await threadCtrl.take();
                },
              ),
            if (conv.can.decline)
              LineRow(
                icon: NeoIcons.close,
                label: l10n.chatDecline,
                opens: false,
                onPressed: () async {
                  Navigator.of(sheetContext).pop();
                  if (await threadCtrl.decline()) onDeletedOrLeft?.call();
                },
              ),
            if (conv.can.transfer)
              LineRow(
                icon: NeoIcons.transfer,
                label: l10n.chatTransfer,
                onPressed: () {
                  Navigator.of(sheetContext).pop();
                  showTransferSheet(context, ref, conv);
                },
              ),
            if (conv.can.close)
              LineRow(
                icon: NeoIcons.close,
                label: l10n.chatClose,
                opens: false,
                onPressed: () {
                  Navigator.of(sheetContext).pop();
                  showCloseConversationSheet(context, ref, conv);
                },
              ),
            if (conv.can.reopen)
              LineRow(
                icon: NeoIcons.redial,
                label: l10n.chatReopen,
                opens: false,
                onPressed: () async {
                  Navigator.of(sheetContext).pop();
                  await threadCtrl.reopen();
                },
              ),
            if (conv.can.delete)
              LineRow(
                icon: NeoIcons.remove,
                label: l10n.chatDelete,
                opens: false,
                onPressed: () async {
                  Navigator.of(sheetContext).pop();
                  final ok = await _confirmAction(
                    context,
                    title: l10n.chatDeleteTitle(cleanTitle),
                    text: l10n.chatDeleteText,
                    confirmLabel: l10n.chatDelete,
                  );
                  if (ok && await threadCtrl.deleteConversation()) {
                    onDeletedOrLeft?.call();
                  }
                },
              ),
          ],
        ),
      );
    },
  ),
);

/// Overflow conversation menu (members, rename, mute, take/transfer/close/reopen, leave, delete).
Future<void> showConversationActionsSheet({
  required BuildContext context,
  required WidgetRef ref,
  required ChatConversation conversation,
  BuildContext? anchor,
  VoidCallback? onDeletedOrLeft,
}) => showNeoSheet<void>(
  context: context,
  anchor: anchor,
  builder: (sheetContext, bottom) => Consumer(
    builder: (sheetContext, sheetRef, _) {
      final l10n = sheetContext.l10n;
      final conv = sheetRef.watch(chatThreadProvider(conversation.id)).conversation ?? conversation;
      final cleanTitle = sanitizeChatSingleLine(conv.title);
      final threadCtrl = sheetRef.read(chatThreadProvider(conv.id).notifier);
      return NeoSheet(
        title: l10n.chatConversationActions,
        bottom: bottom,
        body: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            if (conv.kind == 'group' || conv.kind == 'department')
              LineRow(
                icon: NeoIcons.team,
                label: l10n.chatMembers,
                onPressed: () {
                  Navigator.of(sheetContext).pop();
                  showMembersSheet(context, ref, conv);
                },
              ),
            if (conv.kind == 'group' && conv.can.manage)
              LineRow(
                icon: NeoIcons.edit,
                label: l10n.chatRename,
                onPressed: () {
                  Navigator.of(sheetContext).pop();
                  showRenameConversationSheet(context, ref, conv);
                },
              ),
            LineRow(
              icon: conv.muted ? NeoIcons.muted : NeoIcons.notifications,
              label: conv.muted ? l10n.chatUnmute : l10n.chatMute,
              opens: false,
              switchValue: conv.muted,
              onPressed: () => unawaited(threadCtrl.toggleMute()),
            ),
            if (conv.can.take)
              LineRow(
                icon: NeoIcons.check,
                label: l10n.chatTake,
                opens: false,
                onPressed: () async {
                  Navigator.of(sheetContext).pop();
                  await threadCtrl.take();
                },
              ),
            if (conv.can.decline)
              LineRow(
                icon: NeoIcons.close,
                label: l10n.chatDecline,
                opens: false,
                onPressed: () async {
                  Navigator.of(sheetContext).pop();
                  if (await threadCtrl.decline()) onDeletedOrLeft?.call();
                },
              ),
            if (conv.can.transfer)
              LineRow(
                icon: NeoIcons.transfer,
                label: l10n.chatTransfer,
                onPressed: () {
                  Navigator.of(sheetContext).pop();
                  showTransferSheet(context, ref, conv);
                },
              ),
            if (conv.can.close)
              LineRow(
                icon: NeoIcons.close,
                label: l10n.chatClose,
                opens: false,
                onPressed: () {
                  Navigator.of(sheetContext).pop();
                  showCloseConversationSheet(context, ref, conv);
                },
              ),
            if (conv.can.reopen)
              LineRow(
                icon: NeoIcons.redial,
                label: l10n.chatReopen,
                opens: false,
                onPressed: () async {
                  Navigator.of(sheetContext).pop();
                  await threadCtrl.reopen();
                },
              ),
            if (conv.can.leave)
              LineRow(
                icon: NeoIcons.signOut,
                label: l10n.chatLeave,
                opens: false,
                onPressed: () async {
                  Navigator.of(sheetContext).pop();
                  final ok = await _confirmAction(
                    context,
                    title: l10n.chatLeaveTitle(cleanTitle),
                    text: l10n.chatLeaveText,
                    confirmLabel: l10n.chatLeave,
                  );
                  if (ok && await threadCtrl.leave()) {
                    onDeletedOrLeft?.call();
                  }
                },
              ),
            if (conv.can.delete)
              LineRow(
                icon: NeoIcons.remove,
                label: l10n.chatDelete,
                opens: false,
                onPressed: () async {
                  Navigator.of(sheetContext).pop();
                  final ok = await _confirmAction(
                    context,
                    title: l10n.chatDeleteTitle(cleanTitle),
                    text: l10n.chatDeleteText,
                    confirmLabel: l10n.chatDelete,
                  );
                  if (ok && await threadCtrl.deleteConversation()) {
                    onDeletedOrLeft?.call();
                  }
                },
              ),
          ],
        ),
      );
    },
  ),
);

/// Members sheet for a group or department conversation.
Future<void> showMembersSheet(BuildContext context, WidgetRef ref, ChatConversation conversation) => showNeoSheet<void>(
  context: context,
  builder: (sheetContext, bottom) => _MembersSheet(conversationId: conversation.id, bottom: bottom),
);

class _MembersSheet extends ConsumerStatefulWidget {
  const _MembersSheet({required this.conversationId, required this.bottom});

  final String conversationId;
  final bool bottom;

  @override
  ConsumerState<_MembersSheet> createState() => _MembersSheetState();
}

class _MembersSheetState extends ConsumerState<_MembersSheet> {
  bool _adding = false;
  List<ChatPersonResult> _people = const [];

  Future<void> _openAdd() async {
    final list = await ref.read(chatControllerProvider.notifier).listPeople();
    if (!mounted) return;
    setState(() {
      _people = list;
      _adding = true;
    });
  }

  @override
  Widget build(BuildContext context) {
    final l10n = context.l10n;
    final c = context.neo;
    final thread = ref.watch(chatThreadProvider(widget.conversationId));
    final conv = thread.conversation;
    final myId = ref.watch(chatControllerProvider).viewer.accountId;
    final memberIds = {for (final m in thread.members) m.id};

    String roleLabel(String role) => switch (role) {
      'owner' => l10n.chatRoleOwner,
      'admin' => l10n.chatRoleAdmin,
      _ => l10n.chatRoleMember,
    };

    return NeoSheet(
      title: l10n.chatMembersTitle(sanitizeChatSingleLine(conv?.title ?? '')),
      bottom: widget.bottom,
      actions: [
        if (conv != null && conv.kind == 'group' && conv.can.manage && !_adding)
          NeoButton(label: l10n.chatAddPeople, icon: NeoIcons.addPerson, onPressed: _openAdd),
      ],
      body: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        mainAxisSize: MainAxisSize.min,
        children: [
          if (_adding) ...[
            for (final p in _people.where((p) => !memberIds.contains(p.id)))
              NeoRow(
                title: p.name,
                subtitle: p.extension.isNotEmpty ? l10n.dialExtension(p.extension) : p.username,
                leading: PersonAvatar(name: p.name, accountId: p.id, size: AvatarSize.small),
                trailing: Text(l10n.chatAddMember, style: NeoText.bodyStrong.copyWith(color: c.ink)),
                onPressed: () async {
                  await ref.read(chatThreadProvider(widget.conversationId).notifier).addMember(p.id);
                  if (mounted) setState(() => _adding = false);
                },
              ),
            const SizedBox(height: NeoSpace.s2),
            NeoTextButton(label: l10n.cancel, onPressed: () => setState(() => _adding = false)),
          ] else if (!thread.membersLoaded)
            Padding(
              padding: const EdgeInsets.symmetric(vertical: NeoSpace.s4),
              child: Text(l10n.chatLoadingMembers, style: NeoText.body.copyWith(color: c.ink2)),
            )
          else if (thread.members.isEmpty)
            Padding(
              padding: const EdgeInsets.symmetric(vertical: NeoSpace.s4),
              child: Text(l10n.chatNoMembers, style: NeoText.body.copyWith(color: c.ink2)),
            )
          else
            for (final member in thread.members)
              NeoRow(
                title: member.id == myId ? l10n.chatYouNamed(member.name) : member.name,
                subtitle: roleLabel(member.role),
                leading: PersonAvatar(name: member.name, accountId: member.id, size: AvatarSize.small),
                trailing: PresenceMark(kind: member.online ? PresenceKind.available : PresenceKind.offline),
                onPressed: (conv != null && conv.kind == 'group' && conv.can.manage && member.id != myId)
                    ? () => _showMemberActions(context, ref, conv.id, member)
                    : null,
              ),
        ],
      ),
    );
  }

  Future<void> _showMemberActions(BuildContext context, WidgetRef ref, String convId, ChatMember member) =>
      showNeoSheet<void>(
        context: context,
        builder: (ctx, bottom) {
          final l10n = ctx.l10n;
          final ctrl = ref.read(chatThreadProvider(convId).notifier);
          return NeoSheet(
            title: l10n.chatMemberActions(member.name),
            bottom: bottom,
            body: Column(
              mainAxisSize: MainAxisSize.min,
              children: [
                if (member.role != 'owner')
                  LineRow(
                    icon: NeoIcons.person,
                    label: l10n.chatMakeOwner,
                    opens: false,
                    onPressed: () async {
                      Navigator.of(ctx).pop();
                      await ctrl.setMemberRole(member.id, 'owner');
                    },
                  ),
                if (member.role != 'admin')
                  LineRow(
                    icon: NeoIcons.person,
                    label: l10n.chatMakeAdmin,
                    opens: false,
                    onPressed: () async {
                      Navigator.of(ctx).pop();
                      await ctrl.setMemberRole(member.id, 'admin');
                    },
                  ),
                if (member.role != 'member')
                  LineRow(
                    icon: NeoIcons.person,
                    label: l10n.chatMakeMember,
                    opens: false,
                    onPressed: () async {
                      Navigator.of(ctx).pop();
                      await ctrl.setMemberRole(member.id, 'member');
                    },
                  ),
                LineRow(
                  icon: NeoIcons.remove,
                  label: l10n.chatRemoveMember,
                  opens: false,
                  onPressed: () async {
                    Navigator.of(ctx).pop();
                    final ok = await _confirmAction(
                      context,
                      title: l10n.chatRemoveMemberTitle(member.name),
                      text: l10n.chatRemoveMemberText,
                      confirmLabel: l10n.chatRemoveMember,
                    );
                    if (ok) await ctrl.removeMember(member.id);
                  },
                ),
              ],
            ),
          );
        },
      );
}

/// Transfers an external SMS conversation to a colleague.
Future<void> showTransferSheet(BuildContext context, WidgetRef ref, ChatConversation conversation) =>
    showNeoSheet<void>(
      context: context,
      builder: (sheetContext, bottom) => _TransferSheet(conversation: conversation, bottom: bottom),
    );

class _TransferSheet extends ConsumerStatefulWidget {
  const _TransferSheet({required this.conversation, required this.bottom});

  final ChatConversation conversation;
  final bool bottom;

  @override
  ConsumerState<_TransferSheet> createState() => _TransferSheetState();
}

class _TransferSheetState extends ConsumerState<_TransferSheet> {
  final _searchCtrl = TextEditingController();
  List<ChatPersonResult> _people = const [];
  bool _loading = true;
  int _searchGen = 0;

  @override
  void initState() {
    super.initState();
    _load();
  }

  @override
  void dispose() {
    _searchCtrl.dispose();
    super.dispose();
  }

  Future<void> _load([String? q]) async {
    final gen = ++_searchGen;
    setState(() => _loading = true);
    final list = await ref.read(chatControllerProvider.notifier).listPeople(search: q);
    if (!mounted || gen != _searchGen) return;
    setState(() {
      _people = list;
      _loading = false;
    });
  }

  @override
  Widget build(BuildContext context) {
    final l10n = context.l10n;
    final c = context.neo;
    return NeoSheet(
      title: l10n.chatTransferTitle(sanitizeChatSingleLine(widget.conversation.title)),
      bottom: widget.bottom,
      body: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        mainAxisSize: MainAxisSize.min,
        children: [
          NeoTextField(
            label: l10n.chatChoosePerson,
            hint: l10n.chatSearchPeople,
            icon: NeoIcons.search,
            controller: _searchCtrl,
            onChanged: (q) => _load(q.trim()),
          ),
          const SizedBox(height: NeoSpace.s2),
          if (_loading)
            Padding(
              padding: const EdgeInsets.symmetric(vertical: NeoSpace.s4),
              child: Text(l10n.chatLoadingPeople, style: NeoText.body.copyWith(color: c.ink2)),
            )
          else if (_people.isEmpty)
            Padding(
              padding: const EdgeInsets.symmetric(vertical: NeoSpace.s4),
              child: Text(l10n.chatNoPeopleFound, style: NeoText.body.copyWith(color: c.ink2)),
            )
          else
            for (final p in _people)
              NeoRow(
                title: p.name,
                subtitle: p.extension.isNotEmpty ? l10n.dialExtension(p.extension) : p.username,
                leading: PersonAvatar(name: p.name, accountId: p.id, size: AvatarSize.small),
                onPressed: () async {
                  await ref.read(chatThreadProvider(widget.conversation.id).notifier).transfer(accountId: p.id);
                  if (context.mounted) Navigator.of(context).pop();
                },
              ),
        ],
      ),
    );
  }
}

/// A sheet with one text field, whose controller lives until the sheet is off
/// the screen, not only until it is closed.
class _TextSheet extends StatefulWidget {
  const _TextSheet({required this.builder, this.text = ''});

  final String text;
  final Widget Function(BuildContext context, TextEditingController controller) builder;

  @override
  State<_TextSheet> createState() => _TextSheetState();
}

class _TextSheetState extends State<_TextSheet> {
  late final _controller = TextEditingController(text: widget.text);

  @override
  void dispose() {
    _controller.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => widget.builder(context, _controller);
}

/// Closes an external SMS conversation, with an optional transcript recipient email.
Future<void> showCloseConversationSheet(BuildContext context, WidgetRef ref, ChatConversation conversation) =>
    showNeoSheet<void>(
      context: context,
      builder: (_, bottom) => _TextSheet(
        builder: (sheetContext, ctrl) {
          final l10n = sheetContext.l10n;
          return NeoSheet(
            title: l10n.chatCloseTitle(sanitizeChatSingleLine(conversation.title)),
            bottom: bottom,
            actions: [
              NeoButton(label: l10n.cancel, onPressed: () => Navigator.of(sheetContext).pop()),
              NeoButton(
                label: l10n.chatClose,
                kind: NeoButtonKind.primary,
                onPressed: () async {
                  final email = ctrl.text.trim();
                  Navigator.of(sheetContext).pop();
                  await ref
                      .read(chatThreadProvider(conversation.id).notifier)
                      .close(transcriptTo: email.isEmpty ? null : email);
                },
              ),
            ],
            body: Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              mainAxisSize: MainAxisSize.min,
              children: [
                Text(l10n.chatCloseText, style: NeoText.body.copyWith(color: sheetContext.neo.ink2)),
                const SizedBox(height: NeoSpace.s3),
                NeoTextField(
                  label: l10n.chatTranscriptTo,
                  hint: l10n.chatTranscriptHint,
                  controller: ctrl,
                  keyboardType: TextInputType.emailAddress,
                  textDirection: TextDirection.ltr,
                ),
              ],
            ),
          );
        },
      ),
    );

/// Renames a group conversation.
Future<void> showRenameConversationSheet(BuildContext context, WidgetRef ref, ChatConversation conversation) =>
    showNeoSheet<void>(
      context: context,
      builder: (_, bottom) => _TextSheet(
        text: conversation.title,
        builder: (sheetContext, ctrl) {
          final l10n = sheetContext.l10n;
          return NeoSheet(
            title: l10n.chatRenameTitle,
            bottom: bottom,
            actions: [
              NeoButton(label: l10n.cancel, onPressed: () => Navigator.of(sheetContext).pop()),
              NeoButton(
                label: l10n.chatRename,
                kind: NeoButtonKind.primary,
                onPressed: () async {
                  final next = ctrl.text.trim();
                  if (next.isEmpty) return;
                  Navigator.of(sheetContext).pop();
                  await ref.read(chatThreadProvider(conversation.id).notifier).rename(next);
                },
              ),
            ],
            body: NeoTextField(label: l10n.chatGroupTitle, controller: ctrl, autofocus: true),
          );
        },
      ),
    );

/// Long-press / accessible actions for one confirmed message (only what the server allows).
Future<void> showMessageActionsSheet({
  required BuildContext context,
  required ChatMessage message,
  required ChatConversation conversation,
  required String myAccountId,
  required VoidCallback onCopied,
  required VoidCallback onReply,
  required VoidCallback onEdit,
  required VoidCallback onDelete,
  DateTime? now,
}) {
  final clockNow = now ?? DateTime.now();
  final allowCopy = !message.deleted && message.body.trim().isNotEmpty;
  final allowReply = conversation.can.write && !message.deleted;
  final allowEdit = conversation.can.write && canEditMessage(message, myAccountId, clockNow);
  final allowDelete = canDeleteMessage(message, myAccountId, moderator: isConversationModerator(conversation));
  if (!allowCopy && !allowReply && !allowEdit && !allowDelete) return Future<void>.value();

  return showNeoSheet<void>(
    context: context,
    builder: (sheetContext, bottom) {
      final l10n = sheetContext.l10n;
      return NeoSheet(
        title: l10n.chatMessageActions,
        bottom: bottom,
        body: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            if (allowCopy)
              LineRow(
                icon: NeoIcons.copy,
                label: l10n.chatCopy,
                opens: false,
                onPressed: () async {
                  Navigator.of(sheetContext).pop();
                  await Clipboard.setData(ClipboardData(text: message.body));
                  onCopied();
                },
              ),
            if (allowReply)
              LineRow(
                icon: NeoIcons.reply,
                label: l10n.chatReply,
                opens: false,
                onPressed: () {
                  Navigator.of(sheetContext).pop();
                  onReply();
                },
              ),
            if (allowEdit)
              LineRow(
                icon: NeoIcons.edit,
                label: l10n.chatEdit,
                opens: false,
                onPressed: () {
                  Navigator.of(sheetContext).pop();
                  onEdit();
                },
              ),
            if (allowDelete)
              LineRow(
                icon: NeoIcons.remove,
                label: l10n.chatDeleteMessage,
                opens: false,
                onPressed: () async {
                  Navigator.of(sheetContext).pop();
                  final ok = await _confirmAction(
                    context,
                    title: l10n.chatDeleteMessageTitle,
                    text: l10n.chatDeleteMessageText,
                    confirmLabel: l10n.chatDeleteMessage,
                  );
                  if (ok) onDelete();
                },
              ),
          ],
        ),
      );
    },
  );
}

/// Sheet to pick how to attach a photo or file to a message.
Future<void> showAttachmentPickerSheet({
  required BuildContext context,
  required VoidCallback onTakePhoto,
  required VoidCallback onChoosePhoto,
  required VoidCallback onChooseFile,
  BuildContext? anchor,
}) => showNeoSheet<void>(
  context: context,
  anchor: anchor,
  builder: (sheetContext, bottom) {
    final l10n = sheetContext.l10n;
    return NeoSheet(
      title: l10n.chatAttach,
      bottom: bottom,
      body: Column(
        mainAxisSize: MainAxisSize.min,
        children: [
          LineRow(
            icon: NeoIcons.camera,
            label: l10n.chatTakePhoto,
            opens: false,
            onPressed: () {
              Navigator.of(sheetContext).pop();
              onTakePhoto();
            },
          ),
          LineRow(
            icon: NeoIcons.photo,
            label: l10n.chatChoosePhoto,
            opens: false,
            onPressed: () {
              Navigator.of(sheetContext).pop();
              onChoosePhoto();
            },
          ),
          LineRow(
            icon: NeoIcons.file,
            label: l10n.chatChooseFile,
            opens: false,
            onPressed: () {
              Navigator.of(sheetContext).pop();
              onChooseFile();
            },
          ),
        ],
      ),
    );
  },
);

/// Sheet to insert a quick reply into an external SMS conversation.
Future<String?> showQuickRepliesSheet(BuildContext context, List<ChatQuickReply> replies, {BuildContext? anchor}) =>
    showNeoSheet<String>(
      context: context,
      anchor: anchor,
      builder: (sheetContext, bottom) {
        final l10n = sheetContext.l10n;
        return NeoSheet(
          title: l10n.chatQuickReplies,
          bottom: bottom,
          body: Column(
            mainAxisSize: MainAxisSize.min,
            children: [
              for (final r in replies)
                NeoRow(title: r.title, subtitle: r.body, onPressed: () => Navigator.of(sheetContext).pop(r.body)),
            ],
          ),
        );
      },
    );

/// Full-screen zoomable viewer for a received image attachment, with Open and Save actions.
Future<void> showImageViewer({
  required BuildContext context,
  required String title,
  required Uint8List bytes,
  required VoidCallback onOpen,
  required VoidCallback onSave,
  bool canOpen = true,
}) => showGeneralDialog<void>(
  context: context,
  barrierDismissible: true,
  barrierLabel: MaterialLocalizations.of(context).modalBarrierDismissLabel,
  barrierColor: context.neo.scrim,
  pageBuilder: (dialogContext, _, _) {
    final l10n = dialogContext.l10n;
    final c = dialogContext.neo;
    final cleanTitle = sanitizeChatSingleLine(title);
    return Scaffold(
      backgroundColor: c.bg,
      body: SafeArea(
        child: Column(
          children: [
            Container(
              height: NeoSize.row,
              padding: const EdgeInsetsDirectional.symmetric(horizontal: NeoSpace.s3),
              decoration: BoxDecoration(
                border: Border(bottom: BorderSide(color: c.line)),
              ),
              child: Row(
                children: [
                  NeoIconButton(
                    icon: NeoIcons.close,
                    label: l10n.close,
                    onPressed: () => Navigator.of(dialogContext).pop(),
                  ),
                  const SizedBox(width: NeoSpace.s2),
                  Expanded(
                    child: Text(
                      cleanTitle,
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: NeoText.rowTitle.copyWith(color: c.ink),
                    ),
                  ),
                  if (canOpen) NeoIconButton(icon: NeoIcons.openOutside, label: l10n.chatOpenFile, onPressed: onOpen),
                  NeoIconButton(icon: NeoIcons.download, label: l10n.chatSaveFile, onPressed: onSave),
                ],
              ),
            ),
            Expanded(
              child: InteractiveViewer(
                minScale: 0.5,
                maxScale: 4,
                child: Center(child: Image.memory(bytes, fit: BoxFit.contain, cacheWidth: 2048)),
              ),
            ),
          ],
        ),
      ),
    );
  },
);

Future<bool> _confirmAction(
  BuildContext context, {
  required String title,
  required String text,
  required String confirmLabel,
}) async {
  final result = await showNeoSheet<bool>(
    context: context,
    builder: (sheetContext, bottom) {
      final l10n = sheetContext.l10n;
      return NeoSheet(
        title: title,
        bottom: bottom,
        actions: [
          NeoButton(label: l10n.cancel, onPressed: () => Navigator.of(sheetContext).pop(false)),
          NeoButton(
            label: confirmLabel,
            kind: NeoButtonKind.primary,
            onPressed: () => Navigator.of(sheetContext).pop(true),
          ),
        ],
        body: Text(text, style: NeoText.body.copyWith(color: sheetContext.neo.ink2)),
      );
    },
  );
  return result ?? false;
}
