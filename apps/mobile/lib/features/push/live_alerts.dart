import 'dart:async';
import 'dart:convert';

import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../app/providers.dart';
import '../../core/events/live_events.dart';
import '../chat/chat_logic.dart' show compareChatIds;
import '../chat/chat_notifications.dart';
import '../chat/chat_providers.dart';
import '../fax/fax_notifications.dart';
import '../fax/fax_providers.dart';
import '../voicemail/voicemail_models.dart';
import '../voicemail/voicemail_providers.dart';
import 'push_providers.dart';

/// Says a new voicemail, a received fax and the end of one the person sent, while the app
/// is on no screen and no push reaches it from the phone system (docs/mobile.md, "Without
/// push"). `main()` listens to it, since a restart of the phone starts the app without a
/// screen.
final liveAlertsProvider = Provider<LiveAlerts>((ref) {
  final alerts = LiveAlerts._(ref);
  ref
    ..listen(liveEventMessagesProvider, (_, next) {
      // While it loads for another phone system, it still has the last message
      if (next.value case final message? when !next.isLoading) alerts._onMessage(message);
    })
    ..listen(faxRepositoryProvider, (_, repo) {
      if (repo != null) alerts._catchUp();
    }, fireImmediately: true);
  return alerts;
});

enum _Kind {
  voicemail(voicemailNotificationConversation),
  fax(faxNotificationConversation);

  const _Kind(this.notification);

  final String notification;
}

class LiveAlerts {
  LiveAlerts._(this._ref);

  static const _key = 'live_alerts';

  final Ref _ref;

  /// Per phone system and kind the newest one the app knows of, kept over its end: after
  /// a time without a connection, only what came since then is new.
  Map<String, Object?>? _known;

  /// The kinds whose notification may stand, as `system|kind`.
  final _shown = <String>{};

  Future<void> _turn = Future.value();

  /// The faxes of the person whose end was said, until they are sent again.
  final _ended = <String>{};

  /// Whether nobody said yet that this fax of the person went out or failed. Its
  /// notification takes the place of "New fax".
  bool takeFaxEnd(String systemId, String faxId) {
    _shown.remove('$systemId|${_Kind.fax.name}');
    return _ended.add('$systemId|$faxId');
  }

  void _onMessage(LiveMessage message) {
    switch (message.type) {
      case LiveMessage.resync:
        _catchUp();
      case 'voicemail.message_created':
        final m = message.member('voicemail');
        if (m == null || m['heard'] == true) return;
        _then((system) => _arrived(system, _Kind.voicemail, '${m['message_id']}', '${m['box_id']}'));
      case 'voicemail.message_updated' || 'voicemail.message_deleted' || 'voicemail.box_updated':
        _then((system) => _takeBack(system, _Kind.voicemail));
      case 'fax.changed':
        final m = message.member('fax');
        if (m == null) return;
        final sent = m['direction'] == 'out';
        switch (m['event']) {
          case 'sent' || 'failed' when sent:
            _then((system) => _faxEnded(system, '${m['id']}'));
          case _ when sent:
            _then((system) async => _ended.remove('$system|${m['id']}'));
          case 'received':
            _then((system) => _arrived(system, _Kind.fax, '${m['id']}', '${m['box_id']}'));
          case 'read' || 'deleted':
            _then((system) => _takeBack(system, _Kind.fax));
        }
    }
  }

  /// One after the other, and only for the phone system they began with.
  void _then(Future<void> Function(String systemId) step) {
    final systemId = _ref.read(activeSystemProvider)?.id;
    if (systemId == null) return;
    _turn = _turn
        .then((_) async {
          if (!_ref.mounted || _ref.read(activeSystemProvider)?.id != systemId) return;
          await step(systemId);
        })
        .catchError((Object _) {
          // No answer: the next connection looks again
        });
  }

  Future<bool> _wanted(String systemId) async =>
      !_ref.read(chatForegroundProvider) && await _ref.read(pushServiceProvider).isOutOfReach(systemId);

  Future<void> _arrived(String systemId, _Kind kind, String id, String boxId) async {
    final wanted = await _wanted(systemId);
    // The server also sends those of boxes the person may only look into
    if (wanted && !(await _boxes(kind)).contains(boxId)) return;
    if (wanted) await _show(systemId, kind, id);
    await _remember(systemId, kind, id);
  }

  /// Also of a fax sent from the browser, as with push. Those sent from here are
  /// followed besides, and end only once (faxEndNotifierProvider).
  Future<void> _faxEnded(String systemId, String id) async {
    if (!await _wanted(systemId)) return;
    final fax = await _ref.read(faxRepositoryProvider)!.get(id);
    final me = (await (await _ref.read(chatSystemRepositoryProvider(systemId).future))!.viewer()).accountId;
    if (fax.sentBy != me || !takeFaxEnd(systemId, id)) return;
    if (!(await alertSettings(_ref)).fax) return;
    await showFaxNotification(_ref, systemId: systemId, faxId: id, fax: fax, l10n: await alertL10n(_ref));
  }

  /// The connection is new: what came while there was none, and whether what a
  /// notification stands for was heard or read meanwhile.
  void _catchUp() => _then((systemId) async {
    for (final kind in _Kind.values) {
      final newest = await _newest(kind);
      final known = await _knownOf(systemId, kind);
      if (newest != null && (known == null || compareChatIds(newest, known) > 0)) {
        if (known != null && await _wanted(systemId)) await _show(systemId, kind, newest);
      }
      await _remember(systemId, kind, newest ?? '0');
      if (newest == null) await _cancel(systemId, kind);
    }
  });

  Future<void> _takeBack(String systemId, _Kind kind) async {
    if (_shown.contains('$systemId|${kind.name}') && await _newest(kind) == null) await _cancel(systemId, kind);
  }

  Future<void> _show(String systemId, _Kind kind, String id) async {
    _shown.add('$systemId|${kind.name}');
    final alerts = _ref.read(pushAlertSinkProvider);
    await switch (kind) {
      _Kind.voicemail => alerts.voicemail(systemId: systemId, messageId: id),
      _Kind.fax => alerts.fax(systemId: systemId, faxId: id),
    };
  }

  Future<void> _cancel(String systemId, _Kind kind) async {
    if (!_shown.remove('$systemId|${kind.name}')) return;
    await _ref
        .read(chatLocalNotifierProvider)
        .cancelConversation(systemId: systemId, conversationId: kind.notification);
  }

  Future<Set<String>> _boxes(_Kind kind) async => switch (kind) {
    _Kind.voicemail => {for (final b in await _ref.read(voicemailRepositoryProvider).listMyBoxes()) b.id},
    _Kind.fax => {for (final b in await _ref.read(faxRepositoryProvider)!.myBoxes()) b.id},
  };

  /// The newest one nobody heard or opened yet, of the person's boxes.
  Future<String?> _newest(_Kind kind) async {
    if (kind == _Kind.fax) return _ref.read(faxRepositoryProvider)!.newestUnread();
    final repo = _ref.read(voicemailRepositoryProvider);
    String? newest;
    for (final box in await repo.listMyBoxes()) {
      if (box.newMessages == 0) continue;
      final first = (await repo.listMessages(box.id, filter: VoicemailFilter.newOnly, limit: 1)).items.firstOrNull;
      if (first != null && (newest == null || compareChatIds(first.id, newest) > 0)) newest = first.id;
    }
    return newest;
  }

  Future<Map<String, Object?>> _read() async {
    if (_known case final known?) return known;
    final raw = await _ref.read(preferencesProvider).getString(_key);
    Object? kept;
    try {
      kept = jsonDecode(raw ?? '{}');
    } on FormatException {
      // Begins anew
    }
    return _known = kept is Map<String, Object?> ? kept : {};
  }

  Future<String?> _knownOf(String systemId, _Kind kind) async => switch ((await _read())['$systemId|${kind.name}']) {
    final String id => id,
    _ => null,
  };

  Future<void> _remember(String systemId, _Kind kind, String id) async {
    final before = await _knownOf(systemId, kind);
    if (before != null && compareChatIds(id, before) <= 0) return;
    final systems = {...?_ref.read(phoneSystemsProvider).value?.systems.map((s) => s.id)};
    final known = await _read()
      ..removeWhere((key, _) => !systems.contains(key.split('|').first))
      ..['$systemId|${kind.name}'] = id;
    await _ref.read(preferencesProvider).setString(_key, jsonEncode(known));
  }
}
