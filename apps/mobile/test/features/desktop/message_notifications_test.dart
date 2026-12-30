// ignore_for_file: close_sinks
import 'dart:async';
import 'dart:io';

import 'package:dbus/dbus.dart';
import 'package:flutter/services.dart';
import 'package:flutter/widgets.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_riverpod/misc.dart' show Override;
import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/app/providers.dart';
import 'package:neopbx/core/api/generated/neopbx_api.g.dart' show ChatMessage, ChatParty;
import 'package:neopbx/core/api/server_address.dart';
import 'package:neopbx/core/events/live_events.dart';
import 'package:neopbx/core/phone_systems/phone_system.dart';
import 'package:neopbx/core/platform/desktop_links.dart';
import 'package:neopbx/core/platform/desktop_window.dart';
import 'package:neopbx/core/platform/windows_registry.dart';
import 'package:neopbx/core/storage/stores.dart';
import 'package:neopbx/features/chat/chat_notifications.dart';
import 'package:neopbx/features/chat/chat_providers.dart';
import 'package:neopbx/features/chat/chat_repository.dart';
import 'package:neopbx/features/desktop/desktop_integration.dart';
import 'package:neopbx/features/desktop/desktop_link.dart';
import 'package:neopbx/features/desktop/desktop_providers.dart';
import 'package:neopbx/features/desktop/message_notifications.dart';
import 'package:neopbx/features/desktop/strip/strip_state.dart';
import 'package:neopbx/features/fax/fax_providers.dart';
import 'package:neopbx/features/push/live_alerts.dart';
import 'package:neopbx/features/push/push_providers.dart';
import 'package:neopbx/features/push/push_service.dart';
import 'package:neopbx/features/voicemail/voicemail_providers.dart';

import '../../support/fake_registry.dart';
import '../../support/harness.dart';

/// A notification service that also says whether the screen is locked.
class _Daemon extends DBusObject {
  _Daemon(super.path);

  final notified = <List<DBusValue>>[];
  final closed = <int>[];
  bool locked = false;
  int _next = 7;

  @override
  Future<DBusMethodResponse> handleMethodCall(DBusMethodCall call) async {
    switch (call.name) {
      case 'GetCapabilities':
        return DBusMethodSuccessResponse([
          DBusArray.string(['actions', 'body', 'body-markup']),
        ]);
      case 'Notify':
        notified.add(call.values);
        final replaces = call.values[1].asUint32();
        return DBusMethodSuccessResponse([DBusUint32(replaces == 0 ? _next++ : replaces)]);
      case 'CloseNotification':
        closed.add(call.values[0].asUint32());
        return DBusMethodSuccessResponse();
      case 'GetActive':
        return DBusMethodSuccessResponse([DBusBoolean(locked)]);
    }
    return DBusMethodErrorResponse.unknownMethod();
  }

  void say(String signal, List<DBusValue> values) =>
      unawaited(emitSignal('org.freedesktop.Notifications', signal, values));
}

class _Links implements DesktopLinks {
  final incoming = StreamController<String>.broadcast();
  @override
  Stream<String> get links => incoming.stream;
  @override
  Future<List<String>> takeInitialLinks() async => const [];
  @override
  Future<bool> startedHidden() async => false;
  @override
  Future<String?> startServer() async => null;
}

class _NoPush extends Fake implements PushService {
  @override
  Stream<void> get reachChanges => const Stream.empty();
  @override
  Future<bool> isOutOfReach(String systemId) async => true;
}

class _Screen extends ScreenLock {
  Completer<void>? _until;

  void lock() => _until = Completer<void>();
  void unlock() {
    _until?.complete();
    _until = null;
  }

  @override
  Future<bool> locked() async => _until != null;
  @override
  Future<void> unlocked() async => _until?.future;
}

final _branch = PhoneSystem(
  id: 'branch',
  address: ServerAddress.parse('branch.fernhill.example').$1!,
  name: 'Fernhill branch',
  username: 'clara',
  signedIn: true,
  installKeyId: 'key-branch',
);

ChatLocalNotification _message(String conversationId, String body, {String title = 'Jonas Weber', bool hide = false}) =>
    ChatLocalNotification(
      systemId: 'fernhill',
      conversationId: conversationId,
      title: title,
      body: body,
      hidePreview: hide,
    );

void main() {
  group('Linux', () {
    late Directory dir;
    late DBusServer server;
    late DBusClient daemonClient;
    late _Daemon daemon;
    late _Daemon screen;
    late DesktopChatNotifier notifier;
    final raised = <String?>[];

    setUp(() async {
      raised.clear();
      dir = await Directory.systemTemp.createTemp('neopbx-messages');
      server = DBusServer();
      final address = await server.listenAddress(DBusAddress.unix(path: '${dir.path}/bus'));
      daemonClient = DBusClient(address);
      await daemonClient.requestName('org.freedesktop.Notifications');
      await daemonClient.requestName('org.freedesktop.ScreenSaver');
      await daemonClient.registerObject(daemon = _Daemon(DBusObjectPath('/org/freedesktop/Notifications')));
      await daemonClient.registerObject(screen = _Daemon(DBusObjectPath('/org/freedesktop/ScreenSaver')));
      notifier = DesktopChatNotifier(
        LinuxSystemMessages(session: () => DBusClient(address), system: () => DBusClient(address)),
        bringForward: (activation) async => raised.add(activation),
      );
    });

    tearDown(() async {
      await notifier.dispose();
      await daemonClient.close();
      await server.close();
      await dir.delete(recursive: true);
    });

    test('one notification for each conversation, its text as it was written, and gone once read', () async {
      await notifier.showMessage(_message('1', 'Is <b>5 > 3</b> & true?'));
      await notifier.showMessage(_message('2', 'Hello'));
      await notifier.showMessage(_message('1', 'Still there?'));
      expect([for (final n in daemon.notified) n[1].asUint32()], [0, 0, 7]);
      expect(daemon.notified.first[3].asString(), 'Jonas Weber');
      expect(daemon.notified.first[4].asString(), 'Is &lt;b&gt;5 &gt; 3&lt;/b&gt; &amp; true?');
      expect(daemon.notified.first[6].asStringVariantDict()['desktop-entry']!.asString(), 'org.neopbx.app');
      await notifier.cancelConversation(systemId: 'fernhill', conversationId: '1');
      await notifier.cancelConversation(systemId: 'fernhill', conversationId: '3');
      expect(daemon.closed, [7]);
      await notifier.cancelSystem('fernhill');
      expect(daemon.closed, [7, 8]);
    });

    test('a click brings the window forward and opens its conversation', () async {
      final opened = <(String, String)>[];
      notifier.actions.listen((a) => opened.add((a.systemId, a.conversationId)));
      await notifier.showMessage(_message('1', 'Hello'));
      daemon
        ..say('ActivationToken', [const DBusUint32(7), const DBusString('token-1')])
        ..say('ActionInvoked', [const DBusUint32(99), const DBusString('default')])
        ..say('ActionInvoked', [const DBusUint32(7), const DBusString('default')]);
      for (var i = 0; i < 50 && opened.isEmpty; i++) {
        await Future<void>.delayed(const Duration(milliseconds: 10));
      }
      expect(opened, [('fernhill', '1')]);
      expect(raised, ['token-1']);
    });

    test('a locked screen and hidden previews show neither sender nor text', () async {
      await notifier.showMessage(_message('1', 'Secret', hide: true));
      screen.locked = true;
      await notifier.showMessage(_message('2', 'Secret'));
      for (final n in daemon.notified) {
        expect((n[3].asString(), n[4].asString()), ('New message', ''));
      }
      screen.locked = false;
      await notifier.showMessage(_message('neopbx-voicemail', 'New voicemail', title: 'NeoPBX'));
      expect((daemon.notified.last[3].asString(), daemon.notified.last[4].asString()), ('New voicemail', ''));
    });
  });

  test('a toast of Windows opens its conversation by a link, and names the app once', () async {
    TestWidgetsFlutterBinding.ensureInitialized();
    const channel = RunnerSystemMessages.defaultChannel;
    final messenger = TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
    final calls = <MethodCall>[];
    messenger.setMockMethodCallHandler(channel, (call) async {
      calls.add(call);
      return null;
    });
    addTearDown(() => messenger.setMockMethodCallHandler(channel, null));
    final registry = FakeRegistry();
    final messages = WindowsSystemMessages(
      linkKey: () async => 'k1',
      registry: registry,
      icon: r'C:\NeoPBX\data\neopbx.ico',
    );
    await messages.show(
      systemId: 'a&b',
      conversationId: '1/2',
      title: 'Weber & "Söhne"',
      body: 'a\u0001<b>',
      discreet: '',
    );
    final sent = (calls.last.arguments as Map).cast<String, String>();
    expect(sent['xml'], contains('<text>Weber &amp; &quot;Söhne&quot;</text><text>a&lt;b&gt;</text>'));
    final link = RegExp('launch="([^"]*)"').firstMatch(sent['xml']!)!.group(1)!.replaceAll('&amp;', '&');
    final opened = classifyDesktopLink(link)! as MessageLink;
    expect((opened.systemId, opened.conversationId, opened.key), ('a&b', '1/2', 'k1'));
    const key = r'Software\Classes\AppUserModelId\org.neopbx.app';
    expect(registry.readString(RegistryHive.currentUser, key, 'DisplayName'), 'NeoPBX');
    expect(registry.readString(RegistryHive.currentUser, key, 'IconUri'), r'C:\NeoPBX\data\neopbx.ico');
    expect(classifyDesktopLink('neopbx://message?system=x&conversation=1'), isNull);
  });

  test('a click that started the app on macOS opens its conversation', () async {
    TestWidgetsFlutterBinding.ensureInitialized();
    const channel = RunnerSystemMessages.defaultChannel;
    final messenger = TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
    messenger.setMockMethodCallHandler(
      channel,
      (call) async => call.method == 'takeClick' ? {'systemId': 'fernhill', 'conversationId': '4'} : null,
    );
    addTearDown(() => messenger.setMockMethodCallHandler(channel, null));
    final notifier = DesktopChatNotifier(RunnerSystemMessages(), bringForward: (_) async {});
    expect((await notifier.actions.first).conversationId, '4');
  });

  group('in the app', () {
    const desktop = TargetPlatformVariant(<TargetPlatform>{TargetPlatform.linux});
    late FakeChatRepository chat;
    late FakeChatLocalNotifier shown;
    late _Screen screen;
    late _Links links;
    late FixedDesktopWindow window;

    Future<ProviderContainer> start(
      WidgetTester tester, {
      List<PhoneSystem>? systems,
      ChatLocalNotifier? notifier,
      List<Override> overrides = const [],
    }) async {
      chat = FakeChatRepository.fernhill();
      shown = FakeChatLocalNotifier();
      screen = _Screen();
      links = _Links();
      window = FixedDesktopWindow();
      final container = await pumpApp(
        tester,
        size: const Size(1100, 720),
        systems: systems,
        chatNotifier: notifier ?? shown,
        chatRepositoryFor: (id) => id == 'branch' ? FakeChatRepository.fernhill() : chat,
        extraPrefs: const {'desktop.dock': 'false'},
        overrides: [
          desktopWindowProvider.overrideWithValue(window),
          desktopLinksProvider.overrideWithValue(links),
          screenLockProvider.overrideWithValue(screen),
          ...overrides,
          desktopIntegrationProvider.overrideWithValue(
            DesktopIntegration(platform: TargetPlatform.android, environment: const {}),
          ),
        ],
      );
      addTearDown(() => tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed));
      await tester.pumpAndSettle();
      return container;
    }

    Future<void> says(
      WidgetTester tester,
      String id, {
      String conversation = '1',
      StreamController<LiveMessage>? through,
    }) async {
      (through?.add ?? chat.emitLive)(
        LiveMessage('chat.message', null, {
          'type': 'chat.message',
          'chat': {
            'conversation_id': conversation,
            'message_id': id,
            'message': ChatMessage(
              id: id,
              conversationId: conversation,
              author: const ChatParty(kind: 'account', id: '2', name: 'Jonas Weber'),
              body: 'Message $id',
              attachments: const [],
              mentions: const [],
              clientId: '',
              direction: '',
              delivery: '',
              deliveryError: '',
              createdAt: '2026-12-29T12:00:00.000Z',
              deleted: false,
            ).toJson(),
          },
        }),
      );
      if (through == null) await tester.pumpAndSettle();
    }

    testWidgets('a click opens the conversation; read in front, notified behind another window', (tester) async {
      final container = await start(tester);
      expect(container.read(stripProvider).section, isNot(StripSection.chat));
      shown.simulateAction(const ChatNotificationAction.open(systemId: 'fernhill', conversationId: '1'));
      await tester.pumpAndSettle();
      expect(container.read(stripProvider).section, StripSection.chat);
      expect(container.read(chatOpenConversationProvider), ('fernhill', '1'));

      await says(tester, '9001');
      expect(shown.shown, isEmpty);
      expect(chat.readMarksSent.last, ('1', '9001'));

      // Another program is in front: the window may be covered
      tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.inactive);
      await says(tester, '9002');
      expect(shown.shown.single.body, 'Message 9002');
      expect(chat.readMarksSent.last, ('1', '9001'));

      tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
      await tester.pumpAndSettle();
      expect(chat.readMarksSent.last, ('1', '9002'));
      expect(shown.cancelledConversations.last, ('fernhill', '1'));
    }, variant: desktop);

    testWidgets('below a locked screen the open conversation is not read, once it is unlocked it is', (tester) async {
      await start(tester);
      shown.simulateAction(const ChatNotificationAction.open(systemId: 'fernhill', conversationId: '1'));
      await tester.pumpAndSettle();
      screen.lock();
      await says(tester, '9001');
      await says(tester, '9002');
      expect([for (final n in shown.shown) n.messageId], ['9001', '9002']);
      expect(chat.readMarksSent.where((m) => m.$2 == '9001' || m.$2 == '9002'), isEmpty);
      screen.unlock();
      await tester.pumpAndSettle();
      expect([for (final m in chat.readMarksSent) m.$2].where((id) => id != null && id.startsWith('900')), ['9002']);

      screen.lock();
      await says(tester, '9003');
      tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.inactive);
      screen.unlock();
      await tester.pumpAndSettle();
      expect(chat.readMarksSent.last.$2, '9002', reason: 'another program is in front now');
    }, variant: desktop);

    group('a link', () {
      const windows = TargetPlatformVariant(<TargetPlatform>{TargetPlatform.windows});
      final away = PhoneSystem(
        id: 'branch',
        address: ServerAddress.parse('branch.fernhill.example').$1!,
        name: 'Fernhill branch',
      );

      Future<(ProviderContainer, String)> open(WidgetTester tester) async {
        final messenger = tester.binding.defaultBinaryMessenger
          ..setMockMethodCallHandler(RunnerSystemMessages.defaultChannel, (_) async => null);
        addTearDown(() => messenger.setMockMethodCallHandler(RunnerSystemMessages.defaultChannel, null));
        final system = RunnerSystemMessages();
        final notifier = DesktopChatNotifier(system, bringForward: (_) async {});
        final container = await start(
          tester,
          systems: [fernhill(), away],
          notifier: notifier,
          overrides: [desktopChatNotifierProvider.overrideWithValue(notifier)],
        );
        addTearDown(notifier.dispose);
        return (container, await container.read(messageLinkKeyProvider.future));
      }

      Future<void> comes(WidgetTester tester, String link) async {
        window.events.clear();
        links.incoming.add(link);
        await tester.pumpAndSettle();
      }

      testWidgets('of a notification opens its place, of anything else nothing', (tester) async {
        final (container, key) = await open(tester);
        final before = container.read(stripProvider).section;
        for (final link in [
          'neopbx://message?system=fernhill&conversation=neopbx-voicemail',
          messageLink('fernhill', voicemailNotificationConversation, 'f' * 32),
          messageLink('branch', voicemailNotificationConversation, key),
          messageLink('elsewhere', voicemailNotificationConversation, key),
        ]) {
          await comes(tester, link);
          expect(container.read(stripProvider).section, before, reason: link);
          expect(container.read(activeSystemProvider)?.id, 'fernhill', reason: link);
          expect(window.events, isEmpty, reason: link);
        }
        await comes(tester, messageLink('fernhill', voicemailNotificationConversation, key));
        expect(container.read(stripProvider).section, StripSection.voicemail);
        expect(window.events, ['show']);
      }, variant: windows);

      testWidgets('opens nothing where a click needs none', (tester) async {
        final (container, key) = await open(tester);
        final before = container.read(stripProvider).section;
        await comes(tester, messageLink('fernhill', voicemailNotificationConversation, key));
        expect(container.read(stripProvider).section, before);
      }, variant: desktop);
    });

    test('the key of the links is kept, and another install has another', () async {
      final preferences = MemoryPreferencesStore();
      Future<String> read(PreferencesStore store) async {
        final container = ProviderContainer(overrides: [preferencesProvider.overrideWithValue(store)]);
        addTearDown(container.dispose);
        return container.read(messageLinkKeyProvider.future);
      }

      final key = await read(preferences);
      expect(key, matches(RegExp(r'^[0-9a-f]{32}$')));
      expect(await read(preferences), key);
      expect(await read(MemoryPreferencesStore()), isNot(key));
    });

    testWidgets('a message in the moment of a switch to another phone system is said once', (tester) async {
      final live = StreamController<LiveMessage>.broadcast();
      final container = await start(
        tester,
        systems: [fernhill(), _branch],
        overrides: [
          pushServiceProvider.overrideWithValue(_NoPush()),
          systemLiveMessagesProvider.overrideWith((ref, id) => id == 'fernhill' ? live.stream : const Stream.empty()),
          systemVoicemailRepositoryProvider.overrideWith((ref, id) => null),
          systemFaxRepositoryProvider.overrideWith((ref, id) => null),
        ],
      );
      container.listen(liveAlertsProvider, (_, _) {});
      await tester.pumpAndSettle();
      tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.inactive);
      Future<List<String>> comes(String id, {String? switchTo}) async {
        shown.shown.clear();
        // The chat and the notifier hear it over the same connection
        final sub = live.stream.listen(chat.emitLive);
        final message = says(tester, id, through: live);
        if (switchTo != null) unawaited(container.read(phoneSystemsProvider.notifier).setActive(switchTo));
        await message;
        // The other phone system has no server here: its pages load for ever
        for (var i = 0; i < 20; i++) {
          await tester.pump(const Duration(milliseconds: 100));
        }
        unawaited(sub.cancel());
        return [for (final n in shown.shown) n.systemId];
      }

      expect(await comes('9001'), ['fernhill']);
      expect(await comes('9002', switchTo: 'branch'), ['fernhill']);
      expect(await comes('9003', switchTo: 'fernhill'), ['fernhill']);
      container.read(saidChatsProvider).take('fernhill', '9004');
      expect(await comes('9004'), isEmpty, reason: 'the notifier was faster than the chat');
    }, variant: desktop);

    testWidgets('a conversation left open behind another section is not read by itself', (tester) async {
      final container = await start(tester);
      shown.simulateAction(const ChatNotificationAction.open(systemId: 'fernhill', conversationId: '1'));
      await tester.pumpAndSettle();
      container.read(stripProvider.notifier).open(StripSection.team);
      await tester.pumpAndSettle();
      final before = container.read(chatUnreadCountProvider);
      await says(tester, '9003');
      expect(chat.readMarksSent.where((m) => m.$2 == '9003'), isEmpty);
      expect(container.read(chatUnreadCountProvider), before + 1);
    }, variant: desktop);

    testWidgets('read on another device, its notification goes', (tester) async {
      await start(tester);
      shown.cancelledConversations.clear();
      chat.emitLive(
        const LiveMessage('chat.read', null, {
          'type': 'chat.read',
          'chat': {'conversation_id': '3', 'account_id': '1', 'last_read_id': '999'},
        }),
      );
      await tester.pumpAndSettle();
      expect(shown.cancelledConversations, [('fernhill', '3')]);
    }, variant: desktop);
  });
}
