import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/app/providers.dart';
import 'package:neopbx/core/api/api_caller.dart';
import 'package:neopbx/core/api/generated/neopbx_api.g.dart' hide Provider;
import 'package:neopbx/core/storage/stores.dart';
import 'package:neopbx/features/chat/chat_cache.dart';
import 'package:neopbx/features/chat/chat_models.dart';
import 'package:neopbx/features/chat/chat_notifications.dart';
import 'package:neopbx/features/chat/chat_providers.dart';
import 'package:neopbx/features/chat/chat_repository.dart';

import '../../support/harness.dart';

void main() {
  late FakeChatLocalNotifier notifier;
  late MemoryChatCacheStore cache;
  late FakeChatRepository repo;
  late List<(String, String)> opened;
  var visibleInForeground = false;

  DefaultChatNotificationHandler makeHandler({ChatRepository? overrideRepo}) => DefaultChatNotificationHandler(
    notifier: notifier,
    cache: cache,
    resolveRepository: (systemId) async => systemId == 'fernhill' ? (overrideRepo ?? repo) : null,
    openConversation: (systemId, conversationId) async => opened.add((systemId, conversationId)),
    isVisibleInForeground: (systemId, conversationId) => visibleInForeground,
  );

  setUp(() {
    notifier = FakeChatLocalNotifier();
    cache = MemoryChatCacheStore();
    repo = FakeChatRepository.fernhill();
    opened = [];
    visibleInForeground = false;
  });

  tearDown(() async {
    await notifier.dispose();
    await repo.dispose();
  });

  test('incoming push wake fetches, caches and shows a notification with reply action', () async {
    final handler = makeHandler();
    final shown = await handler.handleIncomingWake(systemId: 'fernhill', conversationId: '1');
    expect(shown, isTrue);
    expect(notifier.shown.length, 1);
    expect(notifier.shown.single.conversationId, '1');
    expect(notifier.shown.single.title, 'Jonas Weber');

    final cached = await cache.readMessages('fernhill', '1');
    expect(cached, isNotEmpty);
  });

  test('suppresses notification when that exact conversation is visible in the foreground', () async {
    visibleInForeground = true;
    final handler = makeHandler();
    final shown = await handler.handleIncomingWake(systemId: 'fernhill', conversationId: '1');
    expect(shown, isFalse);
    expect(notifier.shown, isEmpty);
  });

  test('respects muted conversation unless the viewer is mentioned', () async {
    final handler = makeHandler();
    final conv = await repo.updateConversation('2', muted: true);
    const plain = ChatMessage(
      id: '9001',
      conversationId: '2',
      author: ChatParty(kind: 'account', id: '2', name: 'Jonas Weber'),
      body: 'Quiet update',
      mentions: [],
      attachments: [],
      clientId: '',
      direction: 'in',
      delivery: '',
      deliveryError: '',
      deleted: false,
      createdAt: '2026-12-06T12:00:00Z',
    );
    expect(
      await handler.handleBackgroundLiveMessage(
        systemId: 'fernhill',
        message: plain,
        conversation: conv,
        myAccountId: '1',
      ),
      isFalse,
    );

    const mentioned = ChatMessage(
      id: '9002',
      conversationId: '2',
      author: ChatParty(kind: 'account', id: '2', name: 'Jonas Weber'),
      body: '@e2e_owner please look',
      mentions: [ChatMention(accountId: '1', username: 'e2e_owner')],
      attachments: [],
      clientId: '',
      direction: 'in',
      delivery: '',
      deliveryError: '',
      deleted: false,
      createdAt: '2026-12-06T12:01:00Z',
    );
    expect(
      await handler.handleBackgroundLiveMessage(
        systemId: 'fernhill',
        message: mentioned,
        conversation: conv,
        myAccountId: '1',
      ),
      isTrue,
    );
    expect(notifier.shown.single.body, contains('Jonas Weber'));
  });

  test('inline reply sends online, updates cache and cancels notification', () async {
    final handler = makeHandler();
    await handler.handleNotificationReply(systemId: 'fernhill', conversationId: '1', replyText: 'On my way');
    final page = await repo.listMessages('1');
    expect(page.items.any((m) => m.body == 'On my way'), isTrue);
    final cached = await cache.readMessages('fernhill', '1');
    expect(cached.any((m) => m.body == 'On my way'), isTrue);
    expect(notifier.cancelledConversations, [('fernhill', '1')]);
  });

  test('inline reply queues in that system outbox when offline', () async {
    repo.failSend = const ApiException(ApiFailure.network, message: 'Offline');
    final handler = makeHandler();
    await handler.handleNotificationReply(systemId: 'fernhill', conversationId: '1', replyText: 'Queued reply');
    final outbox = await cache.readOutbox('fernhill');
    expect(outbox.single.body, 'Queued reply');
    expect(outbox.single.status, OutboxStatus.queued);
  });

  test('a reply the server refuses stays in the chat as not sent, and a notification says so', () async {
    repo.failSend = const ApiException(ApiFailure.refused, status: 429, message: 'Too many requests.');
    final handler = makeHandler();
    await handler.handleNotificationReply(systemId: 'fernhill', conversationId: '1', replyText: 'On my way');
    final kept = (await cache.readOutbox('fernhill')).single;
    expect((kept.body, kept.status, kept.error), ('On my way', OutboxStatus.failed, 'Too many requests.'));
    expect(notifier.shown.single.conversationId, '1');
    expect(notifier.shown.single.body, 'The message could not be sent.');
  });

  test('notification tap cancels notification and opens the conversation', () async {
    final handler = makeHandler();
    await handler.handleNotificationOpen(systemId: 'fernhill', conversationId: '4');
    expect(notifier.cancelledConversations, [('fernhill', '4')]);
    expect(opened, [('fernhill', '4')]);
  });

  test('a reply typed while the app was closed goes out at its start, with no screen, and once', () async {
    final messenger = TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
    final done = <Object?>[];
    messenger.setMockMethodCallHandler(PlatformChatLocalNotifier.channel, (call) async {
      if (call.method == 'keptActions') {
        return [
          {
            'id': 'nr-1',
            'method': 'onNotificationReply',
            'systemId': 'fernhill',
            'conversationId': '1',
            'replyText': 'On my way',
          },
        ];
      }
      if (call.method == 'actionDone') done.add((call.arguments as Map)['id']);
      return null;
    });
    addTearDown(() => messenger.setMockMethodCallHandler(PlatformChatLocalNotifier.channel, null));
    final (prefs, secrets) = storesWith([fernhill()]);
    final container = ProviderContainer(
      retry: (_, _) => null,
      overrides: [
        preferencesProvider.overrideWithValue(prefs),
        secretStoreProvider.overrideWithValue(secrets),
        chatCacheStoreProvider.overrideWithValue(cache),
        chatSystemRepositoryProvider.overrideWith((ref, id) async => id == 'fernhill' ? repo : null),
      ],
    );
    addTearDown(container.dispose);
    keepChatWithoutScreen(container);
    await pumpEventQueue();
    expect(repo.sentBodies, ['On my way']);
    expect((await repo.listMessages('1')).items.last.clientId, 'nr-1');
    expect(done, ['nr-1']);
    expect(container.read(chatControllerProvider.exists), isFalse);

    // Said again by the phone, as after a reply still on its way
    await messenger.handlePlatformMessage(
      PlatformChatLocalNotifier.channel.name,
      const StandardMethodCodec().encodeMethodCall(const MethodCall('onActionKept')),
      (_) {},
    );
    await pumpEventQueue();
    expect(repo.sentBodies, hasLength(1));
  });

  test('a start takes away what stands of a phone system signed out as the app ended', () async {
    final (prefs, secrets) = storesWith([fernhill(signedIn: false)]);
    final container = ProviderContainer(
      retry: (_, _) => null,
      overrides: [
        preferencesProvider.overrideWithValue(prefs),
        secretStoreProvider.overrideWithValue(secrets),
        chatCacheStoreProvider.overrideWithValue(cache),
        chatLocalNotifierProvider.overrideWithValue(notifier),
      ],
    );
    addTearDown(container.dispose);
    keepChatWithoutScreen(container);
    await pumpEventQueue();
    expect(notifier.cancelledSystems, ['fernhill']);
  });

  test('populates redacted publicBody for lock screen fallback and strips control characters', () async {
    final handler = DefaultChatNotificationHandler(
      notifier: notifier,
      cache: cache,
      resolveRepository: (_) async => repo,
      openConversation: (_, _) async {},
      newMessageFallback: 'Neue Nachricht',
    );
    const untrusted = ChatMessage(
      id: '9100',
      conversationId: '1',
      author: ChatParty(kind: 'account', id: '2', name: 'Jonas\u202E\u0007'),
      body: 'Secret\u0000 pin 1234',
      mentions: [],
      attachments: [],
      clientId: '',
      direction: 'in',
      delivery: '',
      deliveryError: '',
      deleted: false,
      createdAt: '2026-12-06T12:05:00Z',
    );
    final ok = await handler.handleBackgroundLiveMessage(
      systemId: 'fernhill',
      message: untrusted,
      conversation: null,
      myAccountId: '1',
    );
    expect(ok, isTrue);
    expect(notifier.shown.single.title, 'Jonas');
    expect(notifier.shown.single.body, 'Secret pin 1234');
    expect(notifier.shown.single.publicBody, 'Neue Nachricht');
    expect(notifier.shown.single.toMap()['publicBody'], 'Neue Nachricht');
    expect(notifier.shown.single.hidePreview, isFalse);
    expect(notifier.shown.single.toMap()['hidePreview'], isFalse);
  });

  test('hides sender, message text and inline reply flag when preview privacy is enabled', () async {
    var hide = true;
    final handler = DefaultChatNotificationHandler(
      notifier: notifier,
      cache: cache,
      resolveRepository: (_) async => repo,
      openConversation: (_, _) async {},
      shouldHidePreview: () async => hide,
      newMessageFallback: 'Neue Nachricht',
    );

    final wakeShown = await handler.handleIncomingWake(systemId: 'fernhill', conversationId: '1');
    expect(wakeShown, isTrue);
    expect(notifier.shown.length, 1);
    final wakeNotif = notifier.shown.single;
    expect(wakeNotif.title, 'NeoPBX');
    expect(wakeNotif.body, 'Neue Nachricht');
    expect(wakeNotif.senderName, isEmpty);
    expect(wakeNotif.publicBody, 'Neue Nachricht');
    expect(wakeNotif.hidePreview, isTrue);
    expect(wakeNotif.toMap()['hidePreview'], isTrue);

    const liveMsg = ChatMessage(
      id: '9200',
      conversationId: '1',
      author: ChatParty(kind: 'account', id: '2', name: 'Jonas Weber'),
      body: 'Confidential server code 9911',
      mentions: [],
      attachments: [],
      clientId: '',
      direction: 'in',
      delivery: '',
      deliveryError: '',
      deleted: false,
      createdAt: '2026-12-06T12:10:00Z',
    );
    final liveShown = await handler.handleBackgroundLiveMessage(
      systemId: 'fernhill',
      message: liveMsg,
      conversation: null,
      myAccountId: '1',
    );
    expect(liveShown, isTrue);
    expect(notifier.shown.length, 2);
    final liveNotif = notifier.shown.last;
    expect(liveNotif.title, 'NeoPBX');
    expect(liveNotif.body, 'Neue Nachricht');
    expect(liveNotif.senderName, isEmpty);
    expect(liveNotif.hidePreview, isTrue);

    // Turning the setting off restores sender and message text immediately.
    hide = false;
    final restored = await handler.handleBackgroundLiveMessage(
      systemId: 'fernhill',
      message: liveMsg,
      conversation: null,
      myAccountId: '1',
    );
    expect(restored, isTrue);
    expect(notifier.shown.last.title, 'Jonas Weber');
    expect(notifier.shown.last.body, 'Confidential server code 9911');
    expect(notifier.shown.last.hidePreview, isFalse);
  });

  test("the iPhone's reply action asks for the unlock on a locked phone", () {
    final swift = File('ios/Runner/AppDelegate.swift').readAsStringSync();
    final action = RegExp(r'UNTextInputNotificationAction\([^)]*\)').allMatches(swift).single.group(0);
    expect(action, contains('options: [.authenticationRequired]'));
  });

  test('PlatformChatLocalNotifier forwards hidePreview over the method channel', () async {
    TestWidgetsFlutterBinding.ensureInitialized();
    final calls = <MethodCall>[];
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(
      PlatformChatLocalNotifier.channel,
      (call) async {
        if (call.method != 'keptActions') calls.add(call);
        return null;
      },
    );
    addTearDown(
      () => TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(
        PlatformChatLocalNotifier.channel,
        null,
      ),
    );

    final platformNotifier = PlatformChatLocalNotifier();
    addTearDown(platformNotifier.dispose);
    await platformNotifier.showMessage(
      const ChatLocalNotification(
        systemId: 'fernhill',
        conversationId: '1',
        title: 'NeoPBX',
        body: 'New message',
        hidePreview: true,
      ),
    );

    expect(calls.single.method, 'showMessage');
    final args = (calls.single.arguments! as Map).cast<String, Object?>();
    expect(args['title'], 'NeoPBX');
    expect(args['body'], 'New message');
    expect(args['senderName'], '');
    expect(args['hidePreview'], isTrue);
  });

  test(
    'chatNotificationHandlerProvider reads hideMessagePreview and locale before first cold-start notification',
    () async {
      final gate = Completer<void>();
      final (basePrefs, baseSecrets) = storesWith([fernhill()]);
      basePrefs.values['notification_settings'] = jsonEncode({'hide_message_preview': true});
      basePrefs.values['language'] = 'de';
      final delayedPrefs = _GatedPreferencesStore(basePrefs, gate.future);
      final localNotifier = FakeChatLocalNotifier();
      addTearDown(localNotifier.dispose);
      final localRepo = FakeChatRepository.fernhill();
      addTearDown(localRepo.dispose);

      final container = ProviderContainer(
        retry: (_, _) => null,
        overrides: [
          preferencesProvider.overrideWithValue(delayedPrefs),
          secretStoreProvider.overrideWithValue(baseSecrets),
          chatLocalNotifierProvider.overrideWithValue(localNotifier),
          chatCacheStoreProvider.overrideWithValue(MemoryChatCacheStore()),
          chatSystemRepositoryProvider.overrideWith((ref, id) async => id == 'fernhill' ? localRepo : null),
        ],
      );
      addTearDown(container.dispose);

      // Trigger incoming wake before any widget tree mounts and while PreferencesStore is still loading.
      final wakeFuture = container
          .read(chatNotificationHandlerProvider)
          .handleIncomingWake(systemId: 'fernhill', conversationId: '1');
      expect(localNotifier.shown, isEmpty);

      gate.complete();
      final shown = await wakeFuture;
      expect(shown, isTrue);
      expect(localNotifier.shown, hasLength(1));
      final first = localNotifier.shown.single;
      expect(first.hidePreview, isTrue);
      expect(first.title, 'NeoPBX');
      expect(first.body, 'Neue Nachricht');
      expect(first.senderName, isEmpty);
    },
  );

  test(
    'Messages off in the notification settings: wakes and live messages update the cache but show nothing (#762)',
    () async {
      final (prefs, secrets) = storesWith([fernhill()]);
      await prefs.setString('notification_settings', jsonEncode({'messages': false}));
      final localNotifier = FakeChatLocalNotifier();
      addTearDown(localNotifier.dispose);
      final localRepo = FakeChatRepository.fernhill();
      addTearDown(localRepo.dispose);
      final localCache = MemoryChatCacheStore();
      final container = ProviderContainer(
        retry: (_, _) => null,
        overrides: [
          preferencesProvider.overrideWithValue(prefs),
          secretStoreProvider.overrideWithValue(secrets),
          chatLocalNotifierProvider.overrideWithValue(localNotifier),
          chatCacheStoreProvider.overrideWithValue(localCache),
          chatSystemRepositoryProvider.overrideWith((ref, id) async => id == 'fernhill' ? localRepo : null),
        ],
      );
      addTearDown(container.dispose);
      final handler = container.read(chatNotificationHandlerProvider);

      expect(await handler.handleIncomingWake(systemId: 'fernhill', conversationId: '1'), isFalse);
      expect(await localCache.readMessages('fernhill', '1'), isNotEmpty, reason: 'the cache still follows');
      final live = await handler.handleBackgroundLiveMessage(
        systemId: 'fernhill',
        message: const ChatMessage(
          id: '9300',
          conversationId: '1',
          author: ChatParty(kind: 'account', id: '2', name: 'Jonas Weber'),
          body: 'Lunch at noon?',
          mentions: [],
          attachments: [],
          clientId: '',
          direction: 'in',
          delivery: '',
          deliveryError: '',
          deleted: false,
          createdAt: '2026-12-06T12:10:00Z',
        ),
        conversation: null,
        myAccountId: '1',
      );
      expect(live, isFalse);
      expect(localNotifier.shown, isEmpty);
    },
  );

  test('chatNotificationHandlerProvider fails closed when reading notification preferences throws', () async {
    final (basePrefs, baseSecrets) = storesWith([fernhill()]);
    final brokenPrefs = _GatedPreferencesStore(basePrefs, Future<void>.value(), failKey: 'notification_settings');
    final localNotifier = FakeChatLocalNotifier();
    addTearDown(localNotifier.dispose);
    final localRepo = FakeChatRepository.fernhill();
    addTearDown(localRepo.dispose);

    final container = ProviderContainer(
      retry: (_, _) => null,
      overrides: [
        preferencesProvider.overrideWithValue(brokenPrefs),
        secretStoreProvider.overrideWithValue(baseSecrets),
        chatLocalNotifierProvider.overrideWithValue(localNotifier),
        chatCacheStoreProvider.overrideWithValue(MemoryChatCacheStore()),
        chatSystemRepositoryProvider.overrideWith((ref, id) async => id == 'fernhill' ? localRepo : null),
      ],
    );
    addTearDown(container.dispose);

    final shown = await container
        .read(chatNotificationHandlerProvider)
        .handleIncomingWake(systemId: 'fernhill', conversationId: '1');
    expect(shown, isTrue);
    expect(localNotifier.shown.single.hidePreview, isTrue);
    expect(localNotifier.shown.single.title, 'NeoPBX');
    expect(localNotifier.shown.single.senderName, isEmpty);
  });
}

class _GatedPreferencesStore implements PreferencesStore {
  _GatedPreferencesStore(this._inner, this._gate, {this.failKey});

  final PreferencesStore _inner;
  final Future<void> _gate;
  final String? failKey;

  @override
  Future<String?> getString(String key) async {
    await _gate;
    if (key == failKey) throw StateError('storage unavailable');
    return _inner.getString(key);
  }

  @override
  Future<void> setString(String key, String value) => _inner.setString(key, value);

  @override
  Future<void> remove(String key) => _inner.remove(key);
}
