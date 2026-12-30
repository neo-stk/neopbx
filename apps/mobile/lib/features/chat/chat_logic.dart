import 'package:flutter/foundation.dart' show defaultTargetPlatform;
import 'package:intl/intl.dart';
import 'package:material_ui/material_ui.dart';

import '../../core/api/generated/neopbx_api.g.dart';
import '../../core/display_time.dart';
import '../../design/widgets/avatar.dart';
import '../../l10n/l10n.dart';
import '../dialpad/number_format.dart';
import 'chat_models.dart';

/// Maximum characters allowed by the server for a team message.
const int maxTeamMessageChars = 4000;

/// Maximum characters allowed by the server for an SMS message (10 parts).
const int maxSmsMessageChars = 1530;

/// Maximum attachments per message (`chat.MaxAttachments` on the server).
const int maxChatAttachments = 10;

/// Default maximum upload size before preferences load (25 MB).
const int defaultMaxFileBytes = 25 * 1024 * 1024;

/// Hard ceiling on attachment download size (`chat.MaxFileBytesLimit` on the server: 100 MB).
const int maxDownloadFileBytes = 100 * 1024 * 1024;

final _multilineControlAndBidi = RegExp(r'[\u0000-\u0008\u000B-\u001F\u007F-\u009F\u202A-\u202E\u2066-\u2069]');
final _singleLineControlAndBidi = RegExp(r'[\u0000-\u001F\u007F-\u009F\u202A-\u202E\u2066-\u2069]');

/// Strips C0/C1 control characters (keeping `\n` and `\t`) and Unicode Bidi
/// override/isolate codepoints from untrusted multi-line message content.
String sanitizeChatText(String input) {
  if (input.isEmpty) return '';
  return input.replaceAll('\r\n', '\n').replaceAll('\r', '\n').replaceAll(_multilineControlAndBidi, '');
}

/// Strips all control characters (replacing newlines/tabs with spaces) and
/// Unicode Bidi override/isolate codepoints from untrusted titles, names,
/// previews and received attachment filenames.
String sanitizeChatSingleLine(String input) {
  if (input.isEmpty) return '';
  return input
      .replaceAll('\r\n', ' ')
      .replaceAll('\r', ' ')
      .replaceAll('\n', ' ')
      .replaceAll('\t', ' ')
      .replaceAll('\u2028', ' ')
      .replaceAll('\u2029', ' ')
      .replaceAll(_singleLineControlAndBidi, '');
}

/// How long a typing indicator stays visible after the last `chat.typing` event.
const Duration typingDisplayDuration = Duration(seconds: 6);

/// Minimum pause between outgoing `POST .../typing` requests.
const Duration typingSendInterval = Duration(seconds: 3);

/// Number of messages requested per page.
const int chatMessagePageSize = 50;

/// Ids are digits as text; a higher id is newer.
int compareChatIds(String a, String b) {
  if (a.length != b.length) return a.length.compareTo(b.length);
  return a.compareTo(b);
}

/// Inserts or replaces [message] in [list] (oldest first) without duplicates.
/// The answer to sending may come after the live event that says the message
/// went out: a copy that still waits does not replace one that went out.
List<ChatMessage> upsertChatMessage(List<ChatMessage> list, ChatMessage message) {
  if (message.delivery == 'queued' &&
      list.any((m) => m.id == message.id && (m.delivery == 'sent' || m.delivery == 'delivered'))) {
    return list;
  }
  final out = <ChatMessage>[
    for (final item in list)
      if (item.id != message.id) item,
  ];
  var index = out.length;
  while (index > 0 && compareChatIds(out[index - 1].id, message.id) > 0) {
    index--;
  }
  out.insert(index, message);
  return List.unmodifiable(out);
}

/// Prepends an older page of messages in front of [list], deduplicated and ordered.
List<ChatMessage> prependChatPage(List<ChatMessage> list, List<ChatMessage> older) {
  var out = list;
  for (final message in older) {
    out = upsertChatMessage(out, message);
  }
  return out;
}

/// The newest server message id in [list], or `''` when empty.
String newestServerMessageId(List<ChatMessage> list) {
  if (list.isEmpty) return '';
  return list.last.id;
}

/// Sorts conversations newest first, matching the server's order.
List<ChatConversation> sortChatConversations(List<ChatConversation> list) {
  int stampOf(ChatConversation c) => DateTime.tryParse(c.lastMessageAt ?? c.createdAt)?.millisecondsSinceEpoch ?? 0;

  final sorted = [...list]
    ..sort((a, b) {
      final diff = stampOf(b).compareTo(stampOf(a));
      if (diff != 0) return diff;
      return compareChatIds(b.id, a.id);
    });
  return List.unmodifiable(sorted);
}

/// Whether [conversation] belongs in the list for [show] and [search].
bool conversationFitsFilter(ChatConversation conversation, ChatShowFilter show, String me, {String search = ''}) {
  if (search.trim().isNotEmpty) {
    final q = search.trim().toLowerCase();
    final hit =
        conversation.title.toLowerCase().contains(q) ||
        (conversation.contact?.address.toLowerCase().contains(q) ?? false) ||
        (conversation.peer?.username.toLowerCase().contains(q) ?? false) ||
        (conversation.lastMessage?.text.toLowerCase().contains(q) ?? false);
    if (!hit) return false;
  }
  return switch (show) {
    ChatShowFilter.team => conversation.kind != 'external',
    ChatShowFilter.external => conversation.kind == 'external' && conversation.state != 'closed',
    ChatShowFilter.waiting =>
      conversation.kind == 'external' && conversation.state == 'waiting' && conversation.assignee == null,
    ChatShowFilter.mine =>
      conversation.kind == 'external' && conversation.state != 'closed' && conversation.assignee?.id == me,
    ChatShowFilter.closed => conversation.kind == 'external' && conversation.state == 'closed',
    ChatShowFilter.all => conversation.kind != 'external' || conversation.state != 'closed',
  };
}

/// Whether the signed-in account may moderate (delete any message in) [conversation].
bool isConversationModerator(ChatConversation? conversation) {
  if (conversation == null) return false;
  if (conversation.kind == 'group') {
    return conversation.role == 'owner' || conversation.role == 'admin';
  }
  if (conversation.kind == 'external') {
    return conversation.can.delete;
  }
  return false;
}

/// Whether [message] is the reader's own and still within the server's edit window.
bool canEditMessage(ChatMessage message, String me, DateTime now) {
  if (message.deleted || message.system != null) return false;
  if (message.author.kind != 'account' || message.author.id != me) return false;
  final until = message.editableUntil == null ? null : DateTime.tryParse(message.editableUntil!);
  return until != null && until.isAfter(now);
}

/// Whether the reader may delete [message].
bool canDeleteMessage(ChatMessage message, String me, {required bool moderator}) {
  if (message.deleted || message.author.kind == 'system' || message.system != null) return false;
  if (moderator) return true;
  if (message.author.kind != 'account' || message.author.id != me) return false;
  // An SMS the channel already handed out cannot be called back.
  return message.direction.isEmpty || message.delivery == 'queued';
}

/// Whether [message] mentions [me].
bool mentionsMe(ChatMessage message, String me) => me.isNotEmpty && message.mentions.any((m) => m.accountId == me);

/// Local calendar day key (`YYYY-MM-DD`) of an RFC 3339 timestamp.
String localDayKey(String iso) {
  final parsed = DateTime.tryParse(iso);
  if (parsed == null) return '';
  final dt = toDisplayTime(parsed);
  final y = dt.year.toString().padLeft(4, '0');
  final m = dt.month.toString().padLeft(2, '0');
  final d = dt.day.toString().padLeft(2, '0');
  return '$y-$m-$d';
}

/// Ids of messages that begin a new local calendar day.
Set<String> dayBreakIds(List<ChatMessage> messages, [String Function(String iso) dayOf = localDayKey]) {
  final out = <String>{};
  var lastDay = '';
  for (final m in messages) {
    final day = dayOf(m.createdAt);
    if (day != lastDay) {
      out.add(m.id);
      lastDay = day;
    }
  }
  return out;
}

/// Consecutive messages from the same author within five minutes share one group.
bool startsAuthorGroup(ChatMessage? prev, ChatMessage current) {
  if (prev == null || prev.system != null || current.system != null) return true;
  if (prev.author.kind != current.author.kind ||
      prev.author.id != current.author.id ||
      prev.author.name != current.author.name) {
    return true;
  }
  final prevAt = DateTime.tryParse(prev.createdAt);
  final curAt = DateTime.tryParse(current.createdAt);
  if (prevAt == null || curAt == null) return true;
  return curAt.difference(prevAt) > const Duration(minutes: 5);
}

/// The newest of my server-confirmed messages in a direct conversation that the peer read.
String? seenMessageId(
  ChatConversation? conversation,
  List<ChatMessage> messages,
  Map<String, String> readMarks,
  String me,
) {
  if (conversation == null || conversation.kind != 'direct' || me.isEmpty) return null;
  var best = '';
  for (final entry in readMarks.entries) {
    if (entry.key == me || entry.value.isEmpty || entry.value == '0') continue;
    if (best.isEmpty || compareChatIds(entry.value, best) > 0) best = entry.value;
  }
  if (best.isEmpty) return null;
  String? mine;
  for (final m in messages) {
    if (m.author.kind == 'account' && m.author.id == me && compareChatIds(m.id, best) <= 0) {
      mine = m.id;
    }
  }
  return mine;
}

/// Whether [mediaType] is an inline picture type the server allows.
bool isImageMediaType(String mediaType) =>
    RegExp(r'^image/(png|jpeg|gif|webp)$', caseSensitive: false).hasMatch(mediaType.trim());

/// Validation problem when staging an attachment before upload.
enum AttachmentProblem { tooMany, tooLarge, typeNotAllowed }

/// Validates one attachment against server limits (`GET /api/chat/preferences`).
AttachmentProblem? validateAttachment({
  required String fileName,
  required int sizeBytes,
  required int maxFileBytes,
  required List<String> allowedExtensions,
  required int currentCount,
}) {
  if (currentCount >= maxChatAttachments) return AttachmentProblem.tooMany;
  if (sizeBytes > maxFileBytes) return AttachmentProblem.tooLarge;
  final cleanName = sanitizeChatSingleLine(fileName).trim();
  final dot = cleanName.lastIndexOf('.');
  final ext = dot >= 0 ? cleanName.substring(dot).toLowerCase() : '';
  if (ext == '.svg' || ext == '.svgz' || ext == '.html' || ext == '.htm' || ext == '.xhtml') {
    return AttachmentProblem.typeNotAllowed;
  }
  if (allowedExtensions.isNotEmpty) {
    final allowed = {for (final e in allowedExtensions) e.toLowerCase()};
    if (ext.isEmpty || !allowed.contains(ext)) {
      return AttachmentProblem.typeNotAllowed;
    }
  }
  return null;
}

const _blockedOpenExtensions = {
  '.apk',
  '.aab',
  '.dex',
  '.jar',
  '.html',
  '.htm',
  '.xhtml',
  '.svg',
  '.svgz',
  '.mobileconfig',
  '.exe',
  '.msi',
  '.bat',
  '.cmd',
  '.com',
  '.scr',
  '.ps1',
  '.vbs',
  '.js',
  '.mjs',
  '.sh',
  '.command',
  '.app',
  '.pkg',
  '.dmg',
};

const _blockedOpenMimeTypes = {
  'application/vnd.android.package-archive',
  'text/html',
  'application/xhtml+xml',
  'image/svg+xml',
  'application/x-apple-aspen-config',
  'text/javascript',
  'application/javascript',
  'application/x-msdownload',
  'application/x-sh',
};

/// What a computer opens: the documents and pictures the team chat takes
/// (`chat.TeamFiles` on the server). The app's own list.
const _desktopOpenExtensions = {
  '.pdf',
  '.png',
  '.jpg',
  '.jpeg',
  '.gif',
  '.webp',
  '.txt',
  '.log',
  '.csv',
  '.docx',
  '.xlsx',
  '.pptx',
  '.odt',
  '.ods',
  '.odp',
  '.doc',
  '.xls',
  '.ppt',
};

/// The ending of [name] with its dot, in lower case and in the characters a
/// stored file's name has; '' without one.
String _attachmentExtension(String name) =>
    _storedExtension(sanitizeChatSingleLine(name).trim().replaceAll(RegExp(r'[.\s]+$'), ''));

/// The ending of a stored file, taken from its name as it is on disk.
String _storedExtension(String name) {
  final dot = name.lastIndexOf('.');
  if (dot < 0) return '';
  return '.${name.substring(dot + 1).toLowerCase().replaceAll(RegExp('[^a-z0-9-]+'), '_')}';
}

/// Whether a received attachment is handed to the system's viewer.
///
/// A computer opens documents and pictures; anything else can be saved. A
/// phone (`ACTION_VIEW` / preview) opens everything but installer packages,
/// configuration profiles, scripts and active HTML/SVG documents. [path] is
/// the stored file that would be opened: it ends as [fileName] does.
bool isSafeToOpenAttachment({
  required String fileName,
  required String mimeType,
  String? path,
  TargetPlatform? platform,
}) {
  final ext = _attachmentExtension(fileName);
  if (path != null && _storedExtension(path.split(RegExp(r'[/\\]')).last) != ext) return false;
  if (_blockedOpenExtensions.contains(ext)) return false;
  final onComputer = switch (platform ?? defaultTargetPlatform) {
    TargetPlatform.windows || TargetPlatform.macOS || TargetPlatform.linux => true,
    _ => false,
  };
  if (onComputer && !_desktopOpenExtensions.contains(ext)) return false;
  final cleanMime = mimeType.split(';').first.trim().toLowerCase();
  if (_blockedOpenMimeTypes.contains(cleanMime)) return false;
  return true;
}

/// Whether [uri] is an `http` or `https` link with a non-empty host allowed to open in the system browser.
bool isAllowedExternalUrl(Uri uri) => (uri.isScheme('http') || uri.isScheme('https')) && uri.host.isNotEmpty;

/// One piece of rendered message text: plain text, a clickable link or a `@mention`.
@immutable
class ChatTextSegment {
  const ChatTextSegment.plain(this.text) : link = null, isMention = false;
  const ChatTextSegment.link(this.text, this.link) : isMention = false;
  const ChatTextSegment.mention(this.text) : link = null, isMention = true;

  final String text;
  final Uri? link;
  final bool isMention;

  bool get isLink => link != null;
}

final _urlPattern = RegExp(r'https?://[^\s<>]+', caseSensitive: false);
final _mentionPattern = RegExp(r'@([A-Za-z0-9][A-Za-z0-9._-]{0,63})');

/// Splits [body] into plain text, clickable `http`/`https` links and highlighted `@mentions`,
/// stripping control characters and Bidi overrides.
List<ChatTextSegment> extractTextSegments(String body, List<ChatMention> mentions) {
  final cleanBody = sanitizeChatText(body);
  if (cleanBody.isEmpty) return const [];
  final mentionNames = {for (final m in mentions) m.username.toLowerCase()};
  final out = <ChatTextSegment>[];

  void emitNonLinks(String chunk) {
    if (chunk.isEmpty) return;
    if (mentionNames.isEmpty) {
      out.add(ChatTextSegment.plain(chunk));
      return;
    }
    var last = 0;
    for (final hit in _mentionPattern.allMatches(chunk)) {
      final rawName = (hit.group(1) ?? '').replaceAll(RegExp(r'\.+$'), '');
      if (!mentionNames.contains(rawName.toLowerCase())) continue;
      if (hit.start > last) out.add(ChatTextSegment.plain(chunk.substring(last, hit.start)));
      out.add(ChatTextSegment.mention('@$rawName'));
      last = hit.start + 1 + rawName.length;
    }
    if (last < chunk.length) out.add(ChatTextSegment.plain(chunk.substring(last)));
  }

  var cursor = 0;
  for (final hit in _urlPattern.allMatches(cleanBody)) {
    var raw = hit.group(0)!;
    while (raw.isNotEmpty && _isTrailingUrlPunctuation(raw)) {
      raw = raw.substring(0, raw.length - 1);
    }
    final uri = Uri.tryParse(raw);
    if (uri == null || !isAllowedExternalUrl(uri)) {
      continue;
    }
    if (hit.start > cursor) emitNonLinks(cleanBody.substring(cursor, hit.start));
    out.add(ChatTextSegment.link(raw, uri));
    cursor = hit.start + raw.length;
  }
  if (cursor < cleanBody.length) emitNonLinks(cleanBody.substring(cursor));
  return out;
}

bool _isTrailingUrlPunctuation(String raw) {
  final last = raw[raw.length - 1];
  if (last == '.' || last == ',' || last == ';' || last == ':' || last == '!' || last == '?') return true;
  if (last == ')') {
    final opens = '('.allMatches(raw).length;
    final closes = ')'.allMatches(raw).length;
    return closes > opens;
  }
  if (last == ']') {
    final opens = '['.allMatches(raw).length;
    final closes = ']'.allMatches(raw).length;
    return closes > opens;
  }
  return false;
}

/// Resolves the callable extension or outside number for [conversation], or null if not callable.
String? callableTargetOf(ChatConversation conversation, ChatPeerInfo? peerInfo) {
  if (conversation.kind == 'direct') {
    final ext = peerInfo?.extension.trim() ?? '';
    return ext.isEmpty ? null : ext;
  }
  if (conversation.kind == 'external') {
    final addr = conversation.contact?.address.trim() ?? '';
    if (addr.isEmpty) return null;
    // Alphanumeric SMS senders cannot be dialled.
    if (!RegExp(r'^\+?[0-9][0-9\s\-()]{2,}$').hasMatch(addr)) return null;
    return dialDigits(addr);
  }
  return null;
}

/// [member] with the online flag a `chat.online` event gave (#524).
ChatMember memberOnline(ChatMember member, {required bool online}) => ChatMember(
  id: member.id,
  username: member.username,
  name: member.name,
  extension: member.extension,
  extensionId: member.extensionId,
  role: member.role,
  online: online,
  lastReadId: member.lastReadId,
  joinedAt: member.joinedAt,
);

/// [person] with the online flag a `chat.online` event gave (#524).
ChatPersonResult personOnline(ChatPersonResult person, {required bool online}) => ChatPersonResult(
  id: person.id,
  username: person.username,
  name: person.name,
  online: online,
  extension: person.extension,
  extensionId: person.extensionId,
  departments: person.departments,
);

/// Resolves [ChatPeerInfo] for a direct conversation from loaded people and presence maps.
ChatPeerInfo? peerInfoFor(
  ChatConversation conversation,
  Map<String, ChatPersonResult> people,
  Map<String, PresenceEntry> presenceByExtension,
) {
  final peer = conversation.peer;
  if (peer == null) return null;
  final person = people[peer.id];
  final ext = person?.extension ?? '';
  final entry = ext.isNotEmpty ? presenceByExtension[ext] : null;
  final online = person?.online ?? false;
  return ChatPeerInfo(
    accountId: peer.id,
    username: peer.username,
    name: peer.name,
    extension: ext,
    departments: person?.departments ?? '',
    online: online,
    presenceKind: entry != null
        ? presenceKindFromEntry(entry)
        : (online ? PresenceKind.available : PresenceKind.offline),
    presenceStatus: entry?.status ?? '',
    presenceLine: entry?.line ?? '',
  );
}

/// Maps a server [PresenceEntry] to a Quiet [PresenceKind].
PresenceKind presenceKindFromEntry(PresenceEntry entry) {
  switch (entry.line) {
    case 'on_call' || 'in_call' || 'ringing' || 'calling' || 'on_hold':
      return PresenceKind.onCall;
    case 'offline':
      if (entry.devicesOnline == 0) return PresenceKind.offline;
  }
  switch (entry.status) {
    case 'dnd':
      return PresenceKind.doNotDisturb;
    case 'away':
      return PresenceKind.away;
    case 'available':
      return PresenceKind.available;
  }
  return entry.devicesOnline > 0 ? PresenceKind.available : PresenceKind.offline;
}

/// Human-readable presence label for a colleague in the header or person sheet.
String presenceLabelFor(ChatPeerInfo info, AppLocalizations l10n) => switch (info.presenceKind) {
  PresenceKind.available => l10n.statusAvailable,
  PresenceKind.onCall => l10n.chatOnline,
  PresenceKind.away => l10n.statusAway,
  PresenceKind.doNotDisturb => l10n.statusDnd,
  PresenceKind.offline => info.online ? l10n.chatOnline : l10n.chatOffline,
};

/// Formats a byte count cleanly ("840 B", "1.4 MB").
String formatFileSize(int bytes) {
  if (bytes < 1024) return '$bytes B';
  if (bytes < 1024 * 1024) return '${(bytes / 1024).toStringAsFixed(bytes < 10 * 1024 ? 1 : 0)} KB';
  return '${(bytes / (1024 * 1024)).toStringAsFixed(1)} MB';
}

/// Time of day as "09:42" (24-hour, tabular figures).
String formatTimeOfDay(String iso) {
  final parsed = DateTime.tryParse(iso);
  if (parsed == null) return '';
  final dt = toDisplayTime(parsed);
  return '${dt.hour.toString().padLeft(2, '0')}:${dt.minute.toString().padLeft(2, '0')}';
}

/// Day separator label: "Today", "Yesterday" or a localized date.
String formatDayLabel(String iso, DateTime now, AppLocalizations l10n, String localeName) {
  final parsed = DateTime.tryParse(iso);
  if (parsed == null) return '';
  final dt = toDisplayTime(parsed);
  final localNow = toDisplayTime(now);
  // In UTC every day has 24 hours, also around a clock change.
  final today = DateTime.utc(localNow.year, localNow.month, localNow.day);
  final day = DateTime.utc(dt.year, dt.month, dt.day);
  final diff = today.difference(day).inDays;
  if (diff == 0) return l10n.chatDayToday;
  if (diff == 1) return l10n.chatDayYesterday;
  return DateFormat.yMMMd(localeName).format(dt);
}

/// Compact timestamp for a conversation list row.
String formatConversationTime(String? iso, DateTime now, AppLocalizations l10n, String localeName) {
  if (iso == null || iso.isEmpty) return '';
  final parsed = DateTime.tryParse(iso);
  if (parsed == null) return '';
  final dt = toDisplayTime(parsed);
  final localNow = toDisplayTime(now);
  // In UTC every day has 24 hours, also around a clock change.
  final today = DateTime.utc(localNow.year, localNow.month, localNow.day);
  final day = DateTime.utc(dt.year, dt.month, dt.day);
  final diff = today.difference(day).inDays;
  if (diff == 0) return formatTimeOfDay(iso);
  if (diff == 1) return l10n.chatDayYesterday;
  if (dt.year == localNow.year) return DateFormat.MMMd(localeName).format(dt);
  return DateFormat.yMMMd(localeName).format(dt);
}

/// Translates a server system line (`chat.system.<code>`) into the active language.
String systemLineText(ChatSystemLine line, AppLocalizations l10n) {
  String v(String key) => sanitizeChatSingleLine(line.vars[key]?.toString() ?? '');
  return switch (line.code) {
    'group_created' => l10n.chatSystemGroupCreated(v('name'), v('title')),
    'group_renamed' => l10n.chatSystemGroupRenamed(v('name'), v('title')),
    'member_added' => l10n.chatSystemMemberAdded(v('member'), v('name')),
    'member_removed' => l10n.chatSystemMemberRemoved(v('member'), v('name')),
    'member_left' => l10n.chatSystemMemberLeft(v('name')),
    'member_role_owner' => l10n.chatSystemMemberRoleOwner(v('member'), v('name')),
    'member_role_admin' => l10n.chatSystemMemberRoleAdmin(v('member'), v('name')),
    'member_role_member' => l10n.chatSystemMemberRoleMember(v('member'), v('name')),
    'taken' => l10n.chatSystemTaken(v('name')),
    'transferred_to_person' => l10n.chatSystemTransferredToPerson(v('name'), v('to')),
    'transferred_to_destination' => l10n.chatSystemTransferredToDestination(v('name'), v('to')),
    'closed' => l10n.chatSystemClosed(v('name')),
    'closed_idle' => l10n.chatSystemClosedIdle(v('days')),
    'reopened' => l10n.chatSystemReopened(v('name')),
    'contact_opted_out' => l10n.chatSystemContactOptedOut(v('name')),
    'contact_opted_in' => l10n.chatSystemContactOptedIn(v('name')),
    'visitor_left' => l10n.chatSystemVisitorLeft,
    'visitor_ended' => l10n.chatSystemVisitorEnded,
    'visitor_offline_message' => l10n.chatSystemVisitorOfflineMessage,
    'visitor_missed' => l10n.chatSystemVisitorMissed,
    _ => line.code,
  };
}

/// One-line preview for a conversation row.
String conversationPreviewText(
  ChatConversation conversation,
  AppLocalizations l10n, {
  String? draft,
  String? myDisplayName,
}) {
  final trimmedDraft = sanitizeChatSingleLine(draft ?? '').trim();
  if (trimmedDraft.isNotEmpty) return l10n.chatDraftPrefix(trimmedDraft);
  final m = conversation.lastMessage;
  if (m == null) return l10n.chatNoMessages;
  if (m.deleted) return l10n.chatMessageDeleted;
  if (m.system != null) return systemLineText(m.system!, l10n);
  final cleanText = sanitizeChatSingleLine(m.text);
  final text = cleanText.isNotEmpty ? cleanText : (m.files > 0 ? l10n.chatFilesCount(m.files.toString()) : '');
  if (text.isEmpty) return '';
  final authorName = sanitizeChatSingleLine(m.authorName);
  final isMine = myDisplayName != null && myDisplayName.isNotEmpty && m.authorName == myDisplayName;
  if (conversation.kind == 'direct') {
    return isMine ? l10n.chatPreviewBy(l10n.chatYou, text) : text;
  }
  // The title already names who wrote (an outside number's conversation).
  if (authorName.isEmpty || (!isMine && authorName == sanitizeChatSingleLine(conversation.title))) return text;
  return l10n.chatPreviewBy(isMine ? l10n.chatYou : authorName, text);
}

/// Subtitle under a conversation's title (header or external status).
///
/// While the server archives the chats of colleagues with each other
/// ([teamArchived]), a team conversation's line says so.
String conversationHeaderSubtitle(
  ChatConversation c,
  ChatPeerInfo? peerInfo,
  AppLocalizations l10n, {
  bool teamArchived = false,
}) {
  final line = _conversationLine(c, peerInfo, l10n);
  if (!teamArchived || c.kind == 'external') return line;
  return [line, l10n.chatTeamArchived].where((s) => s.isNotEmpty).join(', ');
}

String _conversationLine(ChatConversation c, ChatPeerInfo? peerInfo, AppLocalizations l10n) {
  switch (c.kind) {
    case 'direct':
      if (peerInfo != null) return presenceLabelFor(peerInfo, l10n);
      return c.peer?.username ?? '';
    case 'group':
      return l10n.chatMembersCount(c.memberCount.toString());
    case 'department':
      return l10n.chatDepartmentConversation;
    case 'external':
      final parts = <String>[];
      final state = conversationStateLabel(c.state, l10n);
      if (state.isNotEmpty) parts.add(state);
      if (c.channelAddress.isNotEmpty) {
        parts.add(l10n.chatSmsVia(formatNumber(c.channelAddress)));
      }
      if (c.state == 'waiting' && c.destinationName.isNotEmpty) {
        parts.add(c.destinationName);
      } else if (c.assignee != null) {
        parts.add(l10n.chatTakenBy(c.assignee!.name));
      }
      // The agent a queue offers the waiting chat to, as in the console.
      if (c.state == 'waiting') {
        if (c.offeredToMe) {
          parts.add(l10n.chatOfferedToYou);
        } else if (c.offeredTo != null) {
          parts.add(l10n.chatOfferedTo(c.offeredTo!.name));
        }
      }
      if (c.contact?.optedOut ?? false) {
        parts.add(l10n.chatContactOptedOut);
      }
      return parts.join(', ');
  }
  return '';
}

/// Localized label for an external conversation's state.
String conversationStateLabel(String state, AppLocalizations l10n) => switch (state) {
  'waiting' => l10n.chatStateWaiting,
  'active' => l10n.chatStateActive,
  'closed' => l10n.chatStateClosed,
  _ => '',
};

/// Localized delivery status of a message on an external channel.
String deliveryLabel(String delivery, AppLocalizations l10n) => switch (delivery) {
  'queued' => l10n.chatDeliveryQueued,
  'sent' => l10n.chatDeliverySent,
  'delivered' => l10n.chatDeliveryDelivered,
  'failed' => l10n.chatDeliveryFailed,
  _ => '',
};

/// Localized typing sentence, or empty string when nobody is typing.
String typingIndicatorText(Map<String, TypingPerson> typing, DateTime now, AppLocalizations l10n) {
  final names = [
    for (final entry in typing.values)
      if (entry.until.isAfter(now)) entry.name,
  ];
  if (names.isEmpty) return '';
  if (names.length == 1) return l10n.chatTypingOne(names.first);
  return l10n.chatTypingMany(names.length.toString());
}

/// Offline fallback: filters cached conversations by filter and query.
List<ChatConversation> filterCachedConversations(
  List<ChatConversation> all,
  ChatShowFilter show,
  String search,
  String me,
) => sortChatConversations([
  for (final c in all)
    if (conversationFitsFilter(c, show, me, search: search)) c,
]);

/// Offline fallback: searches locally cached messages across conversations.
List<ChatSearchResult> searchCachedMessages(
  Map<String, List<ChatMessage>> threads,
  List<ChatConversation> conversations,
  String query,
) {
  final q = query.trim().toLowerCase();
  if (q.characters.length < 2) return const [];
  final byId = {for (final c in conversations) c.id: c};
  final hits = <ChatSearchResult>[];
  for (final entry in threads.entries) {
    final conv = byId[entry.key];
    if (conv == null) continue;
    for (final m in entry.value.reversed) {
      if (!m.deleted && m.body.toLowerCase().contains(q)) {
        hits.add(ChatSearchResult(message: m, conversationTitle: conv.title, conversationKind: conv.kind));
      }
    }
  }
  return hits;
}
