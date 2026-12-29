import 'dart:async';

import 'package:flutter/widgets.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/app/providers.dart';
import 'package:neopbx/core/api/server_address.dart';
import 'package:neopbx/core/events/live_events.dart';
import 'package:neopbx/core/phone_systems/phone_system.dart';
import 'package:neopbx/core/storage/stores.dart';
import 'package:neopbx/features/chat/chat_cache.dart';
import 'package:neopbx/features/chat/chat_notifications.dart';
import 'package:neopbx/features/chat/chat_providers.dart';
import 'package:neopbx/features/chat/chat_repository.dart';
import 'package:neopbx/features/fax/fax_models.dart';
import 'package:neopbx/features/fax/fax_providers.dart';
import 'package:neopbx/features/fax/fax_repository.dart';
import 'package:neopbx/features/push/live_alerts.dart';
import 'package:neopbx/features/push/push_providers.dart';
import 'package:neopbx/features/push/push_service.dart';
import 'package:neopbx/features/settings/settings_providers.dart';
import 'package:neopbx/features/voicemail/voicemail_models.dart';
import 'package:neopbx/features/voicemail/voicemail_providers.dart';
import 'package:neopbx/features/voicemail/voicemail_repository.dart';

import '../../support/harness.dart';
import '../fax/fax_samples.dart';

// ignore_for_file: close_sinks
final _branch = PhoneSystem(
  id: 'branch',
  address: ServerAddress.parse('branch.fernhill.example').$1!,
  name: 'Fernhill branch',
  username: 'clara',
  signedIn: true,
  installKeyId: 'key-branch',
);

class _Push extends Fake implements PushService {
  final reached = <String>{};
  final changes = StreamController<void>.broadcast();
  @override
  Stream<void> get reachChanges => changes.stream;
  @override
  Future<bool> isOutOfReach(String systemId) async => !reached.contains(systemId);
}

class _Box extends Fake implements VoicemailBox {
  _Box(this.id, this.newMessages);
  @override
  final String id;
  @override
  final int newMessages;
}

class _Entry extends Fake implements VoicemailEntry {
  _Entry(this.id);
  @override
  final String id;
}

class _Voicemail extends Fake implements VoicemailRepository {
  /// How often it was asked for the boxes.
  int asked = 0;

  /// The ids nobody heard yet, by box: the person's own and a shared one.
  final waiting = <String, List<int>>{'1': [], '2': []};

  @override
  Future<List<VoicemailBox>> listMyBoxes() async {
    asked++;
    return [for (final MapEntry(:key, :value) in waiting.entries) _Box(key, value.length)];
  }

  @override
  Future<VoicemailMessageList> listMessages(
    String boxId, {
    VoicemailFilter filter = VoicemailFilter.all,
    int limit = 50,
    int offset = 0,
  }) async {
    expect(filter, VoicemailFilter.newOnly);
    final ids = [...waiting[boxId]!]..sort((a, b) => b - a);
    return VoicemailMessageList(
      items: [for (final id in ids.take(limit)) _Entry('$id')],
      total: ids.length,
      limit: limit,
      offset: offset,
    );
  }
}

/// What reaches a phone without push whose app is on no screen (#3433).
void main() {
  final binding = TestWidgetsFlutterBinding.ensureInitialized();
  late StreamController<LiveMessage> live;
  late StreamController<LiveMessage> second;
  late FakeChatRepository secondChat;
  late FakeChatLocalNotifier notifier;
  late _Push push;
  late _Voicemail voicemail;
  late FakeFaxRepository faxes;
  late MemoryPreferencesStore preferences;
  late MemorySecretStore secrets;

  void screen({required bool on}) {
    const away = [AppLifecycleState.inactive, AppLifecycleState.hidden, AppLifecycleState.paused];
    for (final state in on ? [...away.reversed.skip(1), AppLifecycleState.resumed] : away) {
      binding.handleAppLifecycleStateChanged(state);
    }
  }

  setUp(() {
    live = StreamController<LiveMessage>();
    second = StreamController<LiveMessage>();
    secondChat = FakeChatRepository.fernhill();
    notifier = FakeChatLocalNotifier();
    push = _Push();
    voicemail = _Voicemail();
    faxes = FakeFaxRepository(faxes: []);
    (preferences, secrets) = storesWith([fernhill()]);
    binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
    screen(on: false);
  });
  tearDown(() => binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed));

  Future<ProviderContainer> start() async {
    final container = ProviderContainer(
      retry: (_, _) => null,
      overrides: [
        preferencesProvider.overrideWithValue(preferences),
        secretStoreProvider.overrideWithValue(secrets),
        chatLocalNotifierProvider.overrideWithValue(notifier),
        chatCacheStoreProvider.overrideWithValue(MemoryChatCacheStore()),
        chatSystemRepositoryProvider.overrideWith((ref, id) async => secondChat),
        connectionProvider.overrideWith((ref, id) async => null),
        pushServiceProvider.overrideWithValue(push),
        systemVoicemailRepositoryProvider.overrideWith((ref, id) => voicemail),
        systemFaxRepositoryProvider.overrideWith((ref, id) => faxes),
        systemLiveMessagesProvider.overrideWith((ref, id) => id == 'fernhill' ? live.stream : second.stream),
      ],
    );
    addTearDown(container.dispose);
    await container.read(phoneSystemsProvider.future);
    container.listen(liveAlertsProvider, (_, _) {});
    await pumpEventQueue();
    return container;
  }

  Future<List<String>> after(String type, String member, Map<String, Object?> value) async {
    notifier.shown.clear();
    live.add(LiveMessage(type, null, {'type': type, member: value}));
    await pumpEventQueue();
    return [for (final n in notifier.shown) n.body];
  }

  Future<void> asksOnce() => Future<void>.delayed(LiveAlerts.together + const Duration(milliseconds: 100));

  Future<List<String>> recorded(int id, {String box = '1'}) {
    voicemail.waiting[box]?.add(id);
    return after('voicemail.message_created', 'voicemail', {'box_id': box, 'message_id': '$id', 'heard': false});
  }

  Future<List<String>> received(String id, {String box = '1'}) {
    faxes.faxes.add(sampleFax(id, boxId: box));
    return after('fax.changed', 'fax', {'id': id, 'box_id': box, 'direction': 'in', 'event': 'received'});
  }

  Future<List<String>> reconnected() => after(LiveMessage.resync, 'x', const {});

  test('a voicemail and a fax show a notification that names nobody', () async {
    await start();
    expect(await recorded(5), ['New voicemail']);
    expect(notifier.shown.single.conversationId, voicemailNotificationConversation);
    expect(notifier.shown.single.publicBody, 'New voicemail');
    expect(notifier.shown.single.hidePreview, isTrue);
    expect(await recorded(6, box: '2'), ['New voicemail']);
    expect(await received('7'), ['New fax']);
    expect(notifier.shown.single.conversationId, faxNotificationConversation);
    expect(notifier.shown.single.hidePreview, isTrue);
  });

  test('none for boxes the person may only look into, on the screen, with push, or switched off', () async {
    final container = await start();
    expect(await recorded(5, box: '9'), isEmpty);
    expect(await received('7', box: '9'), isEmpty);

    screen(on: true);
    expect(await recorded(6), isEmpty);
    screen(on: false);

    push.reached.add('fernhill');
    expect(await recorded(8), isEmpty);
    expect(await received('9'), isEmpty);
    push.reached.clear();

    await container.read(notificationSettingsProvider.notifier).updateSettings((s) => s.copyWith(voicemail: false));
    expect(await recorded(10), isEmpty);
    expect(await received('11'), ['New fax']);
  });

  test('speaks the chosen language when a restart of the phone started the app', () async {
    preferences.values['language'] = 'de';
    await start();
    expect(await recorded(5), ['Neue Mailbox-Nachricht']);
  });

  test('what came while there was no connection is said once, also after a restart', () async {
    voicemail.waiting['1'] = [3];
    var container = await start();
    expect(notifier.shown, isEmpty, reason: 'the first start knows of none before');
    expect(await reconnected(), isEmpty);

    voicemail.waiting['2'] = [4];
    faxes.faxes.add(sampleFax('8'));
    expect(await reconnected(), ['New voicemail', 'New fax']);
    expect(await reconnected(), isEmpty);

    container.dispose();
    live = StreamController<LiveMessage>();
    voicemail.waiting['1'] = [3, 5];
    container = await start();
    expect([for (final n in notifier.shown) n.body], ['New voicemail']);
  });

  test('goes away once everything was heard or opened elsewhere', () async {
    await start();
    await recorded(5);
    await recorded(6);
    await received('7');
    notifier.cancelledConversations.clear();
    voicemail.waiting['1'] = [6];
    await after('voicemail.message_updated', 'voicemail', {'box_id': '1', 'message_id': '5', 'heard': true});
    await asksOnce();
    expect(notifier.cancelledConversations, isEmpty);
    voicemail.waiting['1'] = [];
    await after('voicemail.message_updated', 'voicemail', {'box_id': '1', 'message_id': '6', 'heard': true});
    await asksOnce();
    expect(notifier.cancelledConversations, [('fernhill', voicemailNotificationConversation)]);
    faxes.faxes.clear();
    await after('fax.changed', 'fax', {'id': '7', 'box_id': '1', 'direction': 'in', 'event': 'read'});
    await asksOnce();
    expect(notifier.cancelledConversations.last, ('fernhill', faxNotificationConversation));
  });

  test('one that stands since before a restart goes too, once it was heard', () async {
    voicemail.waiting['1'] = [5];
    await start();
    expect(notifier.shown, isEmpty);
    notifier.cancelledConversations.clear();
    voicemail.waiting['1'] = [];
    await after('voicemail.message_updated', 'voicemail', {'box_id': '1', 'message_id': '5', 'heard': true});
    await asksOnce();
    expect(notifier.cancelledConversations, [('fernhill', voicemailNotificationConversation)]);
  });

  test('another phone system says its messages too, also in front, and none once push reaches it', () async {
    (preferences, secrets) = storesWith([fernhill(), _branch]);
    final container = await start();
    screen(on: true);
    Future<List<ChatLocalNotification>> chat(String type, Map<String, Object?> value) async {
      notifier.shown.clear();
      second.add(LiveMessage(type, null, {'type': type, 'chat': value}));
      await pumpEventQueue();
      return [...notifier.shown];
    }

    Map<String, Object?> from(String account) => {
      'conversation_id': '1',
      'message_id': '103',
      'message': {
        'author': {'kind': 'account', 'id': account},
      },
    };
    final shown = await chat('chat.message', from('2'));
    expect((shown.single.systemId, shown.single.title), ('branch', 'Jonas Weber'));
    expect(await chat('chat.message', from('1')), isEmpty, reason: 'the person wrote it elsewhere');
    await chat('chat.read', {'conversation_id': '1', 'account_id': '2'});
    expect(notifier.cancelledConversations, isNot(contains(('branch', '1'))));
    await chat('chat.read', {'conversation_id': '1', 'account_id': '1'});
    expect(notifier.cancelledConversations.last, ('branch', '1'));

    // Registered this moment, and the connection is still there: the push says it
    push.reached.add('branch');
    expect(await chat('chat.message', {...from('2'), 'message_id': '104'}), isEmpty);
    push.changes.add(null);
    await pumpEventQueue();
    expect(second.hasListener, isFalse, reason: 'its connection may rest');

    push
      ..reached.clear()
      ..changes.add(null);
    second = StreamController<LiveMessage>();
    await pumpEventQueue();
    expect(second.hasListener, isTrue);
    await container.read(phoneSystemsProvider.notifier).markSignedOut('branch');
    await pumpEventQueue();
    expect(second.hasListener, isFalse);
  });

  test('a chat message of the active phone system that no chat listens to is said once', () async {
    final container = await start();
    Future<int> says(String id) async {
      await after('chat.message', 'chat', {
        'conversation_id': '1',
        'message_id': id,
        'message': {
          'author': {'kind': 'account', 'id': '2'},
        },
      });
      await Future<void>.delayed(LiveAlerts.chatHasTime + const Duration(milliseconds: 200));
      return notifier.shown.length;
    }

    expect(await says('103'), 1);
    expect(await says('103'), 0);
    container.read(saidChatsProvider).take('fernhill', '104');
    expect(await says('104'), 0, reason: 'the chat said it');
  });

  test('events that come together are one question to the server', () async {
    await start();
    voicemail.asked = 0;
    for (var id = 5; id < 10; id++) {
      voicemail.waiting['1']!.add(id);
      await after('voicemail.message_created', 'voicemail', {'box_id': '1', 'message_id': '$id', 'heard': false});
      expect(notifier.shown, hasLength(1));
    }
    expect(voicemail.asked, 1);
    for (var id = 5; id < 10; id++) {
      await after('voicemail.message_updated', 'voicemail', {'box_id': '1', 'message_id': '$id', 'heard': true});
    }
    await asksOnce();
    expect(voicemail.asked, 2);
  });

  test('says how a fax the person sent elsewhere ended, not one of a colleague', () async {
    await start();
    Future<List<String>> says(String id, String event) =>
        after('fax.changed', 'fax', {'id': id, 'box_id': '9', 'direction': 'out', 'event': event});
    Future<List<String>> sent(String id, String by) {
      faxes.faxes.add(sampleFax(id, direction: FaxDirection.outgoing, status: 'sent', name: 'Nordlicht', sentBy: by));
      return says(id, 'sent');
    }

    expect(await sent('7', '1'), ['The fax to Nordlicht went out.']);
    expect(await says('7', 'sent'), isEmpty, reason: 'the app followed it too');
    expect(await says('7', 'queued'), isEmpty);
    expect(await says('7', 'sent'), hasLength(1), reason: 'sent again');
    expect(await sent('8', '2'), isEmpty);
  });
}
