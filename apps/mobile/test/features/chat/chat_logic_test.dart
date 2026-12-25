import 'package:flutter/foundation.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/core/api/generated/neopbx_api.g.dart';
import 'package:neopbx/design/widgets/avatar.dart';
import 'package:neopbx/features/chat/chat_logic.dart';
import 'package:neopbx/features/chat/chat_models.dart';
import 'package:neopbx/l10n/gen/app_localizations_en.dart';

ChatMessage _msg({
  required String id,
  String conversationId = '1',
  String authorKind = 'account',
  String authorId = '1',
  String authorName = 'Clara Fernhill',
  String body = 'Hello',
  String createdAt = '2026-12-07T09:00:00.000Z',
  String direction = '',
  String delivery = '',
  bool deleted = false,
  String? editableUntil,
  ChatSystemLine? system,
  List<ChatMention> mentions = const [],
}) => ChatMessage(
  id: id,
  conversationId: conversationId,
  author: ChatParty(kind: authorKind, id: authorId, name: authorName),
  body: body,
  attachments: const [],
  mentions: mentions,
  system: system,
  clientId: '',
  direction: direction,
  delivery: delivery,
  deliveryError: '',
  createdAt: createdAt,
  deleted: deleted,
  editableUntil: editableUntil,
);

ChatConversation _conv({
  required String id,
  String kind = 'direct',
  String title = 'Jonas Weber',
  String state = 'open',
  String channel = '',
  String channelAddress = '',
  ChatContact? contact,
  ChatPerson? peer,
  ChatPerson? assignee,
  String? lastMessageAt,
  String createdAt = '2026-12-07T08:00:00.000Z',
  String role = '',
  bool canDelete = false,
}) => ChatConversation(
  id: id,
  kind: kind,
  title: title,
  state: state,
  channel: channel,
  channelAddress: channelAddress,
  contact: contact,
  peer: peer,
  assignee: assignee,
  destinationName: '',
  offeredToMe: false,
  memberCount: 2,
  role: role,
  muted: false,
  lastMessageAt: lastMessageAt,
  unreadCount: 0,
  lastReadId: '0',
  can: ChatAbilities(
    write: true,
    manage: false,
    take: false,
    decline: false,
    transfer: false,
    close: false,
    reopen: false,
    delete: canDelete,
    leave: false,
  ),
  createdAt: createdAt,
  updatedAt: createdAt,
);

void main() {
  final l10n = AppLocalizationsEn();

  test('compareChatIds orders numeric string ids numerically', () {
    expect(compareChatIds('9', '10'), lessThan(0));
    expect(compareChatIds('100', '99'), greaterThan(0));
    expect(compareChatIds('42', '42'), 0);
  });

  test('upsertChatMessage inserts in id order and replaces edits without duplicating', () {
    final m1 = _msg(id: '9', body: 'First');
    final m2 = _msg(id: '11', body: 'Third');
    final m3 = _msg(id: '10', body: 'Second');
    var list = upsertChatMessage(const [], m2);
    list = upsertChatMessage(list, m1);
    list = upsertChatMessage(list, m3);
    expect(list.map((m) => m.id).toList(), ['9', '10', '11']);

    final edited = _msg(id: '10', body: 'Second edited');
    list = upsertChatMessage(list, edited);
    expect(list.map((m) => m.id).toList(), ['9', '10', '11']);
    expect(list[1].body, 'Second edited');
  });

  test('prependChatPage merges older messages ahead without duplicates', () {
    final newer = [_msg(id: '10'), _msg(id: '11')];
    final older = [_msg(id: '8'), _msg(id: '9'), _msg(id: '10')];
    final combined = prependChatPage(newer, older);
    expect(combined.map((m) => m.id).toList(), ['8', '9', '10', '11']);
  });

  test('sortChatConversations puts newest activity first and tie-breaks by id', () {
    final a = _conv(id: '1', lastMessageAt: '2026-12-07T08:00:00.000Z');
    final b = _conv(id: '2', lastMessageAt: '2026-12-07T09:00:00.000Z');
    final c = _conv(id: '10', lastMessageAt: '2026-12-07T09:00:00.000Z');
    final sorted = sortChatConversations([a, b, c]);
    expect(sorted.map((x) => x.id).toList(), ['10', '2', '1']);
  });

  test('canEditMessage and canDeleteMessage obey ownership, edit window, SMS delivery and moderation', () {
    final now = DateTime.utc(2026, 12, 7, 10, 0);
    final editable = _msg(id: '1', authorId: '1', editableUntil: '2026-12-07T10:30:00.000Z');
    final expired = _msg(id: '2', authorId: '1', editableUntil: '2026-12-07T09:59:00.000Z');
    final others = _msg(id: '3', authorId: '2', editableUntil: '2026-12-07T10:30:00.000Z');
    final smsSent = _msg(id: '4', authorId: '1', direction: 'out', delivery: 'sent');
    final smsQueued = _msg(id: '5', authorId: '1', direction: 'out', delivery: 'queued');
    final sys = _msg(
      id: '6',
      authorKind: 'system',
      authorId: '',
      system: const ChatSystemLine(code: 'taken', vars: {'name': 'Ben'}),
    );

    expect(canEditMessage(editable, '1', now), isTrue);
    expect(canEditMessage(expired, '1', now), isFalse);
    expect(canEditMessage(others, '1', now), isFalse);

    expect(canDeleteMessage(editable, '1', moderator: false), isTrue);
    expect(canDeleteMessage(others, '1', moderator: false), isFalse);
    expect(canDeleteMessage(others, '1', moderator: true), isTrue);
    expect(canDeleteMessage(smsSent, '1', moderator: false), isFalse);
    expect(canDeleteMessage(smsQueued, '1', moderator: false), isTrue);
    expect(canDeleteMessage(sys, '1', moderator: true), isFalse);
  });

  test('dayBreakIds marks only the first message of each day', () {
    final list = [
      _msg(id: '1', createdAt: '2026-12-06T10:00:00.000Z'),
      _msg(id: '2', createdAt: '2026-12-06T12:00:00.000Z'),
      _msg(id: '3', createdAt: '2026-12-07T08:00:00.000Z'),
    ];
    final breaks = dayBreakIds(list, (iso) => iso.substring(0, 10));
    expect(breaks, {'1', '3'});
  });

  test('seenMessageId finds the newest own message at or before peer read mark', () {
    final c = _conv(id: '1', kind: 'direct');
    final msgs = [
      _msg(id: '10', authorId: '1'),
      _msg(id: '11', authorId: '2'),
      _msg(id: '12', authorId: '1'),
      _msg(id: '15', authorId: '1'),
    ];
    expect(seenMessageId(c, msgs, {'2': '13'}, '1'), '12');
    expect(seenMessageId(c, msgs, {'1': '15'}, '1'), isNull);
    expect(seenMessageId(_conv(id: '2', kind: 'group'), msgs, {'2': '15'}, '1'), isNull);
  });

  test('extractTextSegments splits links, mentions and strips trailing punctuation', () {
    final segments = extractTextSegments('Hi @jonas, check https://example.org/docs(1). Thanks!', const [
      ChatMention(accountId: '2', username: 'jonas'),
    ]);
    expect(segments.map((s) => (s.text, s.isLink, s.isMention)).toList(), [
      ('Hi ', false, false),
      ('@jonas', false, true),
      (', check ', false, false),
      ('https://example.org/docs(1)', true, false),
      ('. Thanks!', false, false),
    ]);
    expect(segments[3].link, Uri.parse('https://example.org/docs(1)'));

    final wrapped = extractTextSegments('(see https://example.org/path).', const []);
    expect(wrapped.map((s) => (s.text, s.isLink)).toList(), [
      ('(see ', false),
      ('https://example.org/path', true),
      (').', false),
    ]);

    // Only http and https with a host become clickable links; mailto, javascript, tel and control chars do not.
    final untrusted = extractTextSegments(
      'Mail mailto:alice@example.org or javascript:alert(1) or https://\u0000\u202E or HTTP://EXAMPLE.ORG/ok.',
      const [],
    );
    final links = untrusted.where((s) => s.isLink).map((s) => s.link.toString()).toList();
    expect(links, ['http://example.org/ok']);
    expect(untrusted.map((s) => s.text).join(), isNot(contains('\u0000')));
    expect(untrusted.map((s) => s.text).join(), isNot(contains('\u202E')));
  });

  test('sanitizeChatText, isAllowedExternalUrl and isSafeToOpenAttachment harden untrusted input', () {
    expect(sanitizeChatText('Hello\u0000\u0007\nWorld\t!\u202Eevil'), 'Hello\nWorld\t!evil');
    expect(sanitizeChatSingleLine('invoice_\u202Efdp.apk\nnext'), 'invoice_fdp.apk next');

    expect(isAllowedExternalUrl(Uri.parse('https://neopbx.example/docs')), isTrue);
    expect(isAllowedExternalUrl(Uri.parse('HTTP://neopbx.example')), isTrue);
    expect(isAllowedExternalUrl(Uri.parse('mailto:info@neopbx.example')), isFalse);
    expect(isAllowedExternalUrl(Uri.parse('javascript:alert(1)')), isFalse);
    expect(isAllowedExternalUrl(Uri.parse('file:///etc/passwd')), isFalse);
    expect(isAllowedExternalUrl(Uri.parse('https:///no-host')), isFalse);

    expect(isSafeToOpenAttachment(fileName: 'handover.pdf', mimeType: 'application/pdf'), isTrue);
    expect(isSafeToOpenAttachment(fileName: 'photo.jpg', mimeType: 'image/jpeg'), isTrue);
    expect(
      isSafeToOpenAttachment(fileName: 'update.apk', mimeType: 'application/vnd.android.package-archive'),
      isFalse,
    );
    expect(isSafeToOpenAttachment(fileName: 'invoice_\u202Efdp.apk', mimeType: 'application/pdf'), isFalse);
    expect(isSafeToOpenAttachment(fileName: 'page.html', mimeType: 'text/plain'), isFalse);
    expect(isSafeToOpenAttachment(fileName: 'harmless.txt', mimeType: 'text/html; charset=utf-8'), isFalse);
    expect(isSafeToOpenAttachment(fileName: 'icon.svg', mimeType: 'image/svg+xml'), isFalse);
    expect(isSafeToOpenAttachment(fileName: 'vpn.mobileconfig', mimeType: 'application/octet-stream'), isFalse);
  });

  test('a computer opens the documents and pictures of the chat and nothing else', () {
    bool opens(String name, TargetPlatform platform) =>
        isSafeToOpenAttachment(fileName: name, mimeType: 'application/octet-stream', platform: platform);
    for (final platform in [TargetPlatform.windows, TargetPlatform.macOS, TargetPlatform.linux]) {
      for (final ending in [
        'pdf', 'png', 'jpg', 'jpeg', 'gif', 'webp', 'txt', 'log', 'csv', //
        'docx', 'xlsx', 'pptx', 'odt', 'ods', 'odp', 'doc', 'xls', 'ppt',
      ]) {
        expect(opens('offer.$ending', platform), isTrue, reason: '$ending on $platform');
        expect(opens('OFFER.${ending.toUpperCase()}', platform), isTrue, reason: '$ending on $platform');
      }
      for (final ending in ['zip', 'mp3', 'json', 'exe', 'html']) {
        expect(opens('offer.$ending', platform), isFalse, reason: '$ending on $platform');
      }
      expect(opens('offer', platform), isFalse);
    }
    // A phone's viewer takes more
    expect(opens('offer.zip', TargetPlatform.android), isTrue);
    expect(opens('offer.zip', TargetPlatform.iOS), isTrue);
  });

  test('the stored file ends as the name of the attachment does', () {
    bool opens(String name, String path) =>
        isSafeToOpenAttachment(fileName: name, mimeType: 'application/pdf', path: path);
    expect(opens('Offer.PDF', '/data/files/7_Offer.PDF'), isTrue);
    expect(opens('Angebot für März.pdf', r'C:\Users\clara\files\7_Angebot_f_r_M_rz.pdf'), isTrue);
    expect(opens('offer.größe', '/data/files/7_offer.gr__e'), isTrue);
    expect(opens('offer.pdf', '/data/files/7_offer.doc'), isFalse);
    expect(opens('offer.pdf', '/data/files.pdf/7_offer'), isFalse);
    expect(opens('offer.pdf.', '/data/files/7_offer.pdf.'), isFalse);
    expect(opens('offer.pdf.', '/data/files/7_offer.pdf'), isTrue);
  });

  test('validateAttachment enforces count, size limit, svg/html block and extension allow list', () {
    expect(
      validateAttachment(
        fileName: 'photo.jpg',
        sizeBytes: 1024,
        maxFileBytes: 2048,
        allowedExtensions: const ['.jpg', '.pdf'],
        currentCount: 0,
      ),
      isNull,
    );
    expect(
      validateAttachment(
        fileName: 'big.pdf',
        sizeBytes: 3000,
        maxFileBytes: 2048,
        allowedExtensions: const ['.jpg', '.pdf'],
        currentCount: 0,
      ),
      AttachmentProblem.tooLarge,
    );
    expect(
      validateAttachment(
        fileName: 'vector.svg',
        sizeBytes: 100,
        maxFileBytes: 2048,
        allowedExtensions: const ['.svg', '.png'],
        currentCount: 0,
      ),
      AttachmentProblem.typeNotAllowed,
    );
    expect(
      validateAttachment(
        fileName: 'notes.pdf',
        sizeBytes: 100,
        maxFileBytes: 2048,
        allowedExtensions: const ['.pdf'],
        currentCount: maxChatAttachments,
      ),
      AttachmentProblem.tooMany,
    );
  });

  test('callableTargetOf resolves colleague extension and E.164 SMS number but skips alphanumeric sender', () {
    final direct = _conv(
      id: '1',
      kind: 'direct',
      peer: const ChatPerson(id: '2', username: 'jonas', name: 'Jonas'),
    );
    const peerWithExt = ChatPeerInfo(accountId: '2', username: 'jonas', name: 'Jonas', extension: '201');
    const peerNoExt = ChatPeerInfo(accountId: '2', username: 'jonas', name: 'Jonas');
    expect(callableTargetOf(direct, peerWithExt), '201');
    expect(callableTargetOf(direct, peerNoExt), isNull);

    final smsNumber = _conv(
      id: '2',
      kind: 'external',
      channel: 'sms',
      contact: const ChatContact(
        id: '9',
        departmentId: '1',
        channel: 'sms',
        address: '+49 30 23125 417',
        name: 'Nordlicht',
        optedOut: false,
        createdAt: '',
        updatedAt: '',
      ),
    );
    expect(callableTargetOf(smsNumber, null), '+493023125417');

    final smsAlpha = _conv(
      id: '3',
      kind: 'external',
      channel: 'sms',
      contact: const ChatContact(
        id: '10',
        departmentId: '1',
        channel: 'sms',
        address: 'FERNHILL',
        name: 'FERNHILL',
        optedOut: false,
        createdAt: '',
        updatedAt: '',
      ),
    );
    expect(callableTargetOf(smsAlpha, null), isNull);
  });

  test('presenceKindFromEntry maps line and status correctly', () {
    PresenceEntry entry({String status = 'available', String line = 'idle', int devices = 1}) => PresenceEntry(
      extensionId: '1',
      number: '201',
      name: 'Jonas Weber',
      departmentId: '1',
      departmentName: '',
      numbers: const [],
      status: status,
      statusMessage: '',
      line: line,
      ringing: false,
      devicesOnline: devices,
      changedAt: '',
    );

    expect(presenceKindFromEntry(entry()), PresenceKind.available);
    expect(presenceKindFromEntry(entry(line: 'on_call')), PresenceKind.onCall);
    expect(presenceKindFromEntry(entry(line: 'in_call')), PresenceKind.onCall);
    expect(presenceKindFromEntry(entry(status: 'away')), PresenceKind.away);
    expect(presenceKindFromEntry(entry(status: 'dnd')), PresenceKind.doNotDisturb);
    expect(presenceKindFromEntry(entry(line: 'offline', devices: 0)), PresenceKind.offline);
  });

  test('systemLineText formats all server system codes with placeholders', () {
    expect(
      systemLineText(const ChatSystemLine(code: 'member_added', vars: {'name': 'Clara', 'member': 'Jonas'}), l10n),
      'Clara added Jonas.',
    );
    expect(
      systemLineText(const ChatSystemLine(code: 'transferred_to_person', vars: {'name': 'Clara', 'to': 'Mira'}), l10n),
      'Clara handed the conversation to Mira.',
    );
    expect(
      systemLineText(const ChatSystemLine(code: 'closed_idle', vars: {'days': '7'}), l10n),
      'Closed after 7 days without a message.',
    );
    // A website visitor's conversation (the live chat's channel "web").
    expect(systemLineText(const ChatSystemLine(code: 'visitor_left', vars: {}), l10n), 'The visitor left the chat.');
    expect(
      systemLineText(const ChatSystemLine(code: 'visitor_offline_message', vars: {}), l10n),
      'The visitor left a message while nobody was available.',
    );
    expect(
      systemLineText(const ChatSystemLine(code: 'visitor_missed', vars: {}), l10n),
      'Nobody answered in time. The visitor was asked to leave a message.',
    );
  });

  test('a team conversation says in its line that the server archives it, a conversation with outside not', () {
    final group = _conv(id: '1', kind: 'group', title: 'Support team');
    expect(conversationHeaderSubtitle(group, null, l10n), 'Members: 2');
    expect(
      conversationHeaderSubtitle(group, null, l10n, teamArchived: true),
      'Members: 2, Archived to a backup target',
    );
    final direct = _conv(
      id: '2',
      peer: const ChatPerson(id: '7', username: 'jonas', name: 'Jonas Weber', extension: '', extensionId: ''),
    );
    expect(conversationHeaderSubtitle(direct, null, l10n, teamArchived: true), 'jonas, Archived to a backup target');
    final sms = _conv(id: '3', kind: 'external', channel: 'sms', channelAddress: '+493023125831');
    expect(conversationHeaderSubtitle(sms, null, l10n, teamArchived: true), isNot(contains('Archived')));
  });
}
