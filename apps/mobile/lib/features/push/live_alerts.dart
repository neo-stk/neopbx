import 'dart:async';
import 'dart:convert';

import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../app/providers.dart';
import '../../core/events/live_events.dart';
import '../../core/phone_systems/phone_system.dart';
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
/// push"). A phone system that is not the active one shows nothing on any screen, so its
/// chat messages are said here too (#3444). `main()` listens to it, since a restart of the
/// phone starts the app without a screen.
final liveAlertsProvider = Provider<LiveAlerts>((ref) {
  final alerts = LiveAlerts._(ref);
  final reach = ref.watch(pushServiceProvider).reachChanges.listen((_) => alerts._follow());
  ref
    ..listen(phoneSystemsProvider, (_, _) => alerts._follow(), fireImmediately: true)
    ..onDispose(() {
      unawaited(reach.cancel());
      alerts._followed.clear();
      for (final timer in alerts._later.values) {
        timer.cancel();
      }
    });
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

  /// The phone systems it listens to, with what ends that.
  final _followed = <String, void Function()>{};

  /// What runs for each, one after the other.
  final _turns = <String, Future<void>>{};

  /// The person's account on each.
  final _accounts = <String, String>{};

  /// The faxes of the person whose end was said, until they are sent again.
  final _ended = <String>{};

  /// Whether nobody said yet that this fax of the person went out or failed.
  bool takeFaxEnd(String systemId, String faxId) => _ended.add('$systemId|$faxId');

  bool _isActive(String systemId) => _ref.read(activeSystemProvider)?.id == systemId;

  bool _signedIn(String systemId) => _ref.read(phoneSystemsProvider).value?.byId(systemId)?.signedIn ?? false;

  /// The active phone system's connection is open anyway; another one's only where
  /// nothing else says its messages.
  Future<void> _follow() => _following = _following.then((_) => _followNow()).catchError((Object _) {});
  Future<void> _following = Future.value();

  Future<void> _followNow() async {
    if (!_ref.mounted) return;
    final systems = _ref.read(phoneSystemsProvider).value?.systems ?? const <PhoneSystem>[];
    final wanted = <String>{};
    for (final s in systems) {
      if (!s.signedIn) continue;
      if (_isActive(s.id) || await _ref.read(pushServiceProvider).isOutOfReach(s.id)) wanted.add(s.id);
      if (!_ref.mounted) return;
    }
    for (final id in _followed.keys.where((id) => !wanted.contains(id) || !_signedIn(id)).toList()) {
      _followed.remove(id)!();
      _accounts.remove(id);
    }
    for (final id in wanted.where((id) => !_followed.containsKey(id) && _signedIn(id))) {
      final messages = _ref.listen(systemLiveMessagesProvider(id), (_, next) {
        // While it loads anew, it still has the last message
        if (next.value case final message? when !next.isLoading) _onMessage(id, message);
      });
      final voicemail = _ref.listen(systemVoicemailRepositoryProvider(id), (_, _) {});
      final faxes = _ref.listen(systemFaxRepositoryProvider(id), (_, repo) {
        if (repo != null) _catchUp(id);
      }, fireImmediately: true);
      _followed[id] = () {
        messages.close();
        voicemail.close();
        faxes.close();
      };
    }
  }

  void _onMessage(String system, LiveMessage message) {
    switch (message.type) {
      case LiveMessage.resync:
        _catchUp(system);
      case 'chat.message' || 'chat.read':
        final chat = message.member('chat');
        if (chat == null) return;
        if (!_isActive(system)) {
          _then(system, () => _chat(system, message.type, chat));
        } else if (message.type == 'chat.message') {
          // The chat says it. In the moment of a switch it may listen to neither phone system
          final key = Object();
          _later[key] = Timer(chatHasTime, () {
            _later.remove(key);
            _then(system, () => _chat(system, message.type, chat));
          });
        }
      case 'voicemail.message_created':
        final m = message.member('voicemail');
        if (m == null || m['heard'] == true) return;
        _then(system, () => _arrived(system, _Kind.voicemail, '${m['message_id']}', '${m['box_id']}'));
      case 'voicemail.message_updated' || 'voicemail.message_deleted' || 'voicemail.box_updated':
        _takeBackSoon(system, _Kind.voicemail);
      case 'fax.changed':
        final m = message.member('fax');
        if (m == null) return;
        final sent = m['direction'] == 'out';
        switch (m['event']) {
          case 'sent' || 'failed' when sent:
            _then(system, () => _faxEnded(system, '${m['id']}'));
          case _ when sent:
            _then(system, () async => _ended.remove('$system|${m['id']}'));
          case 'received':
            _then(system, () => _arrived(system, _Kind.fax, '${m['id']}', '${m['box_id']}'));
          case 'read' || 'deleted':
            _takeBackSoon(system, _Kind.fax);
        }
    }
  }

  /// One after the other, and only while the person is signed in there.
  void _then(String systemId, Future<void> Function() step) {
    _turns[systemId] = (_turns[systemId] ?? Future.value())
        .then((_) async {
          if (_ref.mounted && _signedIn(systemId)) await step();
        })
        .catchError((Object _) {
          // No answer: the next connection looks again
        });
  }

  /// Not while the person has the phone system in front of them.
  Future<bool> _wanted(String systemId) async =>
      !(_isActive(systemId) && await appSeen(_ref)) && await _ref.read(pushServiceProvider).isOutOfReach(systemId);

  /// How long the chat of the active phone system has to say a message itself.
  static const chatHasTime = Duration(seconds: 1);

  /// Events that come within this time are one question to the server.
  static const together = Duration(milliseconds: 500);

  final _later = <Object, Timer>{};

  void _takeBackSoon(String systemId, _Kind kind) => _later[(systemId, kind)] ??= Timer(together, () {
    _later.remove((systemId, kind));
    _then(systemId, () => _takeBack(systemId, kind));
  });

  /// A chat that no other part of the app says, as a push says it.
  Future<void> _chat(String systemId, String type, Map<String, Object?> chat) async {
    final conversationId = '${chat['conversation_id']}';
    if (type == 'chat.read') {
      if (chat['account_id'] != await _me(systemId)) return;
      return _ref
          .read(chatLocalNotifierProvider)
          .cancelConversation(systemId: systemId, conversationId: conversationId);
    }
    final author = switch (chat['message']) {
      {'author': {'kind': 'account', 'id': final String id}} => id,
      _ => null,
    };
    if (author != null && author == await _me(systemId)) return;
    if (!await _wanted(systemId) || !_signedIn(systemId)) return;
    if (!_ref.read(saidChatsProvider).take(systemId, '${chat['message_id']}')) return;
    await _ref
        .read(chatNotificationHandlerProvider)
        .handleIncomingWake(systemId: systemId, conversationId: conversationId, messageId: '${chat['message_id']}');
  }

  Future<String> _me(String systemId) async => _accounts[systemId] ??= (await (await _ref.read(
    chatSystemRepositoryProvider(systemId).future,
  ))!.viewer()).accountId;

  Future<void> _arrived(String systemId, _Kind kind, String id, String boxId) async {
    final wanted = await _wanted(systemId);
    // The server also sends those of boxes the person may only look into
    if (wanted && !await _reads(systemId, kind, boxId)) return;
    if (wanted) await _show(systemId, kind, id);
    await _remember(systemId, kind, id);
  }

  /// Also of a fax sent from the browser, as with push. Those sent from here are
  /// followed besides, and end only once (faxEndNotifierProvider).
  Future<void> _faxEnded(String systemId, String id) async {
    if (!await _wanted(systemId)) return;
    final fax = await _ref.read(systemFaxRepositoryProvider(systemId))!.get(id);
    if (fax.sentBy != await _me(systemId) || !takeFaxEnd(systemId, id)) return;
    if (!(await alertSettings(_ref)).fax) return;
    await showFaxNotification(_ref, systemId: systemId, faxId: id, fax: fax, l10n: await alertL10n(_ref));
  }

  /// The connection is new: what came while there was none, and whether what a
  /// notification stands for was heard or read meanwhile.
  void _catchUp(String systemId) => _then(systemId, () async {
    for (final kind in _Kind.values) {
      final newest = await _newest(systemId, kind);
      final known = await _knownOf(systemId, kind);
      if (newest != null && (known == null || compareChatIds(newest, known) > 0)) {
        if (known != null && await _wanted(systemId)) await _show(systemId, kind, newest);
      }
      await _remember(systemId, kind, newest ?? '0');
      if (newest == null) await _cancel(systemId, kind);
    }
  });

  /// Heard or opened, here or elsewhere: with the last one its notification goes, also one
  /// that stands since before a restart of the app or came by push.
  Future<void> _takeBack(String systemId, _Kind kind) async {
    if (await _newest(systemId, kind) == null) await _cancel(systemId, kind);
  }

  Future<void> _show(String systemId, _Kind kind, String id) async {
    if (!_signedIn(systemId)) return;
    final alerts = _ref.read(pushAlertSinkProvider);
    await switch (kind) {
      _Kind.voicemail => alerts.voicemail(systemId: systemId, messageId: id),
      _Kind.fax => alerts.fax(systemId: systemId, faxId: id),
    };
  }

  Future<void> _cancel(String systemId, _Kind kind) =>
      _ref.read(chatLocalNotifierProvider).cancelConversation(systemId: systemId, conversationId: kind.notification);

  final _boxesAsked = <(String, _Kind), ({Set<String> boxes, DateTime at})>{};

  /// Whether the person reads the box. Asked once for events that come together, and again
  /// for a box the last answer did not have.
  Future<bool> _reads(String systemId, _Kind kind, String boxId) async {
    final last = _boxesAsked[(systemId, kind)];
    if (last != null && DateTime.now().difference(last.at) < together && last.boxes.contains(boxId)) return true;
    final boxes = await _boxes(systemId, kind);
    _boxesAsked[(systemId, kind)] = (boxes: boxes, at: DateTime.now());
    return boxes.contains(boxId);
  }

  Future<Set<String>> _boxes(String systemId, _Kind kind) async => switch (kind) {
    _Kind.voicemail => {
      for (final b in await _ref.read(systemVoicemailRepositoryProvider(systemId))!.listMyBoxes()) b.id,
    },
    _Kind.fax => {for (final b in await _ref.read(systemFaxRepositoryProvider(systemId))!.myBoxes()) b.id},
  };

  /// The newest one nobody heard or opened yet, of the person's boxes.
  Future<String?> _newest(String systemId, _Kind kind) async {
    if (kind == _Kind.fax) return _ref.read(systemFaxRepositoryProvider(systemId))!.newestUnread();
    final repo = _ref.read(systemVoicemailRepositoryProvider(systemId))!;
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
