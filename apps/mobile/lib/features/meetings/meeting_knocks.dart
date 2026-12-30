import 'dart:async';

import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../app/providers.dart';
import '../../core/api/api_caller.dart';
import '../../core/api/generated/neopbx_api.g.dart' hide Provider;
import '../../core/events/live_events.dart';
import '../../l10n/l10n.dart';
import '../chat/chat_notifications.dart';
import '../chat/chat_providers.dart';
import '../push/push_providers.dart';
import '../settings/settings_providers.dart';

/// The page that shows who waits (meeting_knocks_screen.dart).
const meetingKnocksPath = '/meetings/waiting';

/// How often one meeting may ring the phone, as the server's push does it.
const _noticeEvery = Duration(minutes: 1);

/// The clock of [MeetingKnocks]; tests set their own.
final meetingKnocksClockProvider = Provider<DateTime Function()>((ref) => DateTime.now);

/// The person's meetings on the phone system in use where somebody waits to
/// be let in while nobody who runs the meeting is there (docs/meetings.md,
/// "Who knocks"), by meeting id. It follows the live events, and shows and
/// takes back the notification, which a push asks for on any phone system.
final meetingKnocksProvider = NotifierProvider<MeetingKnocks, Map<String, MeetingKnock>>(MeetingKnocks.new);

/// The title of a meeting; a personal room has none of its own.
String knockMeetingTitle(AppLocalizations l10n, MeetingKnock meeting) =>
    meeting.kind == 'personal' || meeting.title.isEmpty ? l10n.knockPersonal : meeting.title;

class MeetingKnocks extends Notifier<Map<String, MeetingKnock>> {
  /// Who the notification of a meeting told of, and when it last came.
  final _told = <(String, String), ({Set<String> waiting, int count, DateTime at})>{};
  int _pages = 0;

  @override
  Map<String, MeetingKnock> build() {
    final system = ref.watch(activeSystemProvider.select((s) => s != null && s.signedIn ? s.id : null));
    if (system == null) return const {};
    ref.listen(liveEventMessagesProvider, (_, next) {
      final message = next.value;
      if (message == null) return;
      if (message.type == LiveMessage.resync) unawaited(_lookQuietly(system));
      if (message.type != 'meeting.knock') return;
      final knock = message.member('knock');
      if (knock == null) return;
      final MeetingKnock meeting;
      try {
        meeting = MeetingKnock.fromJson(knock);
      } on TypeError {
        return;
      }
      _put(system, meeting);
    });
    return const {};
  }

  /// A push said that who waits for [meetingId] on [systemId] changed.
  Future<void> wake(String systemId, String meetingId) async {
    final waiting = await _lookQuietly(systemId);
    if (waiting != null && !waiting.contains(meetingId)) await _takeBack(systemId, meetingId);
  }

  /// Asks the server who waits.
  Future<Set<String>> look(String systemId) async {
    final connection = await ref.read(connectionProvider(systemId).future);
    if (connection == null) return const {};
    final list = (await connection.api.listMeetingKnocks()).items;
    if (!ref.mounted) return const {};
    if (ref.read(activeSystemProvider)?.id == systemId) state = {for (final m in list) m.meetingId: m};
    final ids = {for (final m in list) m.meetingId};
    for (final m in list) {
      await _tell(systemId, m);
    }
    for (final (system, meeting) in _told.keys.toList()) {
      if (system == systemId && !ids.contains(meeting)) await _takeBack(system, meeting);
    }
    return ids;
  }

  /// null when the server did not say: a notification stays as it is then.
  Future<Set<String>?> _lookQuietly(String systemId) async {
    try {
      return await look(systemId);
    } on ApiException {
      return null;
    }
  }

  /// Lets one who waits in, or turns them away. The server asks for the same
  /// right as in the console.
  Future<void> answer(String systemId, MeetingKnock meeting, String participantId, {required bool admit}) async {
    final connection = await ref.read(connectionProvider(systemId).future);
    if (connection == null) throw const ApiException(ApiFailure.network);
    try {
      await connection.api.actOnMeetingParticipant(
        id: meeting.meetingId,
        pid: participantId,
        body: MeetingParticipantAction(action: admit ? 'admit' : 'deny'),
      );
    } finally {
      await _lookQuietly(systemId);
    }
  }

  /// The page that shows them is open: no notification for what is on it.
  void pageOpened(String systemId) {
    _pages++;
    for (final (system, meeting) in _told.keys.toList()) {
      if (system == systemId) unawaited(_takeBack(system, meeting));
    }
  }

  void pageClosed() => _pages--;

  void _put(String systemId, MeetingKnock meeting) {
    if (meeting.count == 0) {
      state = {...state}..remove(meeting.meetingId);
      unawaited(_takeBack(systemId, meeting.meetingId));
    } else {
      state = {...state, meeting.meetingId: meeting};
      unawaited(_tell(systemId, meeting));
    }
  }

  Future<void> _takeBack(String systemId, String meetingId) async {
    final told = _told[(systemId, meetingId)];
    // Kept for its time: a guest who comes and goes does not ring each time
    if (told != null) _told[(systemId, meetingId)] = (waiting: const {}, count: 0, at: told.at);
    await ref
        .read(chatLocalNotifierProvider)
        .cancelConversation(systemId: systemId, conversationId: '$knockNotificationConversation$meetingId');
  }

  Future<void> _tell(String systemId, MeetingKnock meeting) async {
    final settings = await ref.read(notificationSettingsProvider.future);
    if (!settings.meetings || _pages > 0) return;
    final key = (systemId, meeting.meetingId);
    final now = ref.read(meetingKnocksClockProvider)();
    final told = _told[key];
    final waiting = {for (final w in meeting.waiting) w.id};
    // The server names only the first who wait
    final nobodyNew = told != null && meeting.count <= told.count && told.waiting.containsAll(waiting);
    if (nobodyNew || (told != null && now.difference(told.at) < _noticeEvery)) return;
    _told[key] = (waiting: waiting, count: meeting.count, at: now);
    final l10n = pushL10n(ref.read(localeProvider).value);
    final strings = ref.read(chatNotificationStringsProvider);
    final notifier = ref.read(chatLocalNotifierProvider);
    await notifier.initialize(
      channelName: strings.channelName,
      replyLabel: strings.replyLabel,
      replyHint: strings.replyHint,
    );
    // Never who waits; the meeting's title only where the phone may show content
    await notifier.showMessage(
      ChatLocalNotification(
        systemId: systemId,
        conversationId: '$knockNotificationConversation${meeting.meetingId}',
        title: knockMeetingTitle(l10n, meeting),
        body: meeting.count > 1 ? l10n.knockCount('${meeting.count}') : l10n.knockNotice,
        messageId: 'knock-${meeting.meetingId}',
        channelName: strings.channelName,
        publicBody: l10n.knockNotice,
        hidePreview: settings.hideMessagePreview,
        canReply: false,
      ),
    );
  }
}
