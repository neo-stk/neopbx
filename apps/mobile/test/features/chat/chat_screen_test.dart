import 'dart:async';

import 'package:flutter/gestures.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:neopbx/app/providers.dart';
import 'package:neopbx/core/api/api_caller.dart';
import 'package:neopbx/core/api/cookie_jar.dart';
import 'package:neopbx/core/api/generated/neopbx_api.g.dart' hide Provider;
import 'package:neopbx/core/api/server_address.dart';
import 'package:neopbx/core/events/live_events.dart';
import 'package:neopbx/core/phone_systems/phone_system.dart';
import 'package:neopbx/core/platform/app_permissions.dart';
import 'package:neopbx/design/design.dart';
import 'package:neopbx/features/calls/call_providers.dart';
import 'package:neopbx/features/calls/call_state.dart';
import 'package:neopbx/features/chat/chat_cache.dart';
import 'package:neopbx/features/chat/chat_models.dart';
import 'package:neopbx/features/chat/chat_notifications.dart';
import 'package:neopbx/features/chat/chat_platform.dart';
import 'package:neopbx/features/chat/chat_providers.dart';
import 'package:neopbx/features/chat/chat_repository.dart';
import 'package:neopbx/features/chat/chat_sheets.dart';
import 'package:neopbx/features/shell/home_shell.dart';

import '../../support/harness.dart';

class _RecordingCallStarter implements CallStarter {
  final targets = <String>[];

  @override
  Future<void> call(String target) async => targets.add(target);
}

class _FixedCallSource implements CallStateSource {
  const _FixedCallSource(this._state);

  final CallViewState? _state;

  @override
  CallViewState? get current => _state;

  @override
  Stream<CallViewState?> get changes => const Stream.empty();

  @override
  bool get microphoneAllowed => true;

  @override
  CallActions get actions => CallActions.none;
}

void main() {
  final fixedNow = DateTime.utc(2026, 12, 7, 9, 45);

  PhoneSystem northBranch({bool signedIn = true}) => PhoneSystem(
    id: 'north',
    address: ServerAddress.parse('north.fernhill.example').$1!,
    name: 'North branch',
    version: '0.0.92',
    username: 'e2e_owner',
    displayName: 'Clara Fernhill',
    extension: '400',
    signedIn: signedIn,
  );

  testWidgets('the sheets of a conversation name it on one line, in the order it is read', (tester) async {
    final sample = FakeChatRepository.fernhill(referenceNow: fixedNow);
    addTearDown(sample.dispose);
    final first = (await sample.listConversations()).items.first;
    final named = ChatConversation.fromJson({
      ...first.toJson(),
      'title': 'Nord\u202Elicht\u2028Bäckerei\u2029Ost\nWest',
    });
    final repo = FakeChatRepository(conversations: [named]);
    addTearDown(repo.dispose);
    final container = await pumpApp(tester, chatRepositoryFor: (_) => repo);
    container.listen(chatThreadProvider(named.id), (_, _) {});
    await tester.pumpAndSettle();
    final shell = tester.element(find.byType(HomeShell));
    final ref = shell as WidgetRef;

    for (final (open, heading) in [
      (showMembersSheet, 'Members of Nordlicht Bäckerei Ost West'),
      (showTransferSheet, 'Hand on Nordlicht Bäckerei Ost West'),
      (showCloseConversationSheet, 'Mark Nordlicht Bäckerei Ost West dealt with?'),
    ]) {
      unawaited(open(shell, ref, named));
      await tester.pumpAndSettle();
      expect(find.text(heading), findsOneWidget);
      Navigator.of(shell, rootNavigator: true).pop();
      await tester.pumpAndSettle();
    }
  });

  testWidgets('lists all conversation kinds, shows tab unread total and updates live via event socket', (tester) async {
    final repo = FakeChatRepository.fernhill(referenceNow: fixedNow);
    addTearDown(repo.dispose);

    await pumpApp(
      tester,
      chatRepositoryFor: (_) => repo,
      overrides: [chatClockProvider.overrideWithValue(() => fixedNow)],
    );

    // Tab bar badge shows the total unread count (1 + 2 + 1 = 4).
    expect(find.descendant(of: find.byKey(const Key('chat_tab_badge')), matching: find.text('4')), findsOneWidget);

    await tester.tap(find.text('Chat'));
    await tester.pumpAndSettle();

    // Direct, group, department and external SMS conversations are all visible.
    expect(find.text('Jonas Weber'), findsOneWidget);
    expect(find.text('Support team'), findsOneWidget);
    expect(find.text('Fernhill IT'), findsWidgets);
    expect(find.text('Nordlicht Bäckerei'), findsOneWidget);

    // Incoming live message bumps conversation preview, row unread count and tab total.
    repo.emitLive(
      LiveMessage('chat.message', fixedNow, {
        'type': 'chat.message',
        'chat': {
          'conversation_id': '3',
          'message_id': '999',
          'message': ChatMessage(
            id: '999',
            conversationId: '3',
            author: const ChatParty(kind: 'account', id: '4', name: 'Lea Brandt'),
            body: 'Deliveries arrived at the front door.',
            attachments: const [],
            mentions: const [],
            clientId: '',
            direction: '',
            delivery: '',
            deliveryError: '',
            createdAt: fixedNow.add(const Duration(minutes: 1)).toIso8601String(),
            deleted: false,
          ).toJson(),
        },
      }),
    );
    await tester.pumpAndSettle();

    expect(find.descendant(of: find.byKey(const Key('chat_tab_badge')), matching: find.text('5')), findsOneWidget);
    expect(find.textContaining('Deliveries arrived at the front door.'), findsOneWidget);
  });

  testWidgets('filters conversations and searches both conversations and messages', (tester) async {
    final repo = FakeChatRepository.fernhill(referenceNow: fixedNow);
    addTearDown(repo.dispose);

    await pumpApp(
      tester,
      chatRepositoryFor: (_) => repo,
      overrides: [chatClockProvider.overrideWithValue(() => fixedNow)],
    );

    await tester.tap(find.text('Chat'));
    await tester.pumpAndSettle();

    // Filter to Waiting shows only the waiting external SMS conversation.
    await tester.tap(find.text('Waiting'));
    await tester.pumpAndSettle();
    expect(find.text('Nordlicht Bäckerei'), findsOneWidget);
    expect(find.text('Jonas Weber'), findsNothing);

    await tester.tap(find.text('All'));
    await tester.pumpAndSettle();

    // Search matches both conversation titles and message bodies.
    await tester.enterText(find.byType(TextField).first, 'handover');
    await tester.pump(const Duration(milliseconds: 300));
    await tester.pumpAndSettle();

    expect(find.text('Messages'), findsOneWidget);
    expect(find.textContaining('uploaded the handover sheet'), findsWidgets);
  });

  testWidgets('starts a direct conversation and a group conversation from the New sheet', (tester) async {
    final repo = FakeChatRepository.empty();
    addTearDown(repo.dispose);

    await pumpApp(tester, chatRepositoryFor: (_) => repo);
    await tester.tap(find.text('Chat'));
    await tester.pumpAndSettle();

    // Empty state offers Start conversation.
    await tester.tap(find.text('New conversation'));
    await tester.pumpAndSettle();

    // Start a group conversation.
    await tester.tap(find.text('A group'));
    await tester.pumpAndSettle();
    await tester.enterText(find.byType(TextField).first, 'Night shift');
    await tester.tap(find.text('Jonas Weber'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Start'));
    await tester.pumpAndSettle();

    expect(find.text('Night shift'), findsOneWidget);
  });

  testWidgets(
    'conversation shows Quiet monochrome messages, day separators, Seen, paging upwards and clickable links',
    (tester) async {
      final platform = FakeChatPlatform();
      final older = List.generate(
        55,
        (i) => ChatMessage(
          id: '${10 + i}',
          conversationId: '1',
          author: const ChatParty(kind: 'account', id: '2', name: 'Jonas Weber'),
          body: 'Older history item $i',
          attachments: const [],
          mentions: const [],
          clientId: '',
          direction: '',
          delivery: '',
          deliveryError: '',
          createdAt: fixedNow.subtract(Duration(days: 2, minutes: 60 - i)).toIso8601String(),
          deleted: false,
        ),
      );
      final base = FakeChatRepository.fernhill(referenceNow: fixedNow);
      final page = await base.listMessages('1', limit: 50);
      final repo = FakeChatRepository(
        conversations: (await base.listConversations()).items,
        messages: {
          '1': [...older, ...page.items.reversed],
        },
        members: {'1': await base.listMembers('1')},
        people: await base.listPeople(),
        presence: await base.listPresence(),
      );
      await base.dispose();
      addTearDown(repo.dispose);

      final container = await pumpApp(
        tester,
        chatRepositoryFor: (_) => repo,
        chatPlatform: platform,
        overrides: [chatClockProvider.overrideWithValue(() => fixedNow)],
      );

      await tester.tap(find.text('Chat'));
      await tester.pumpAndSettle();
      await tester.tap(find.text('Jonas Weber'));
      await tester.pumpAndSettle();

      // Own message has Seen state (from Jonas's lastReadId = 102) and day separators are shown.
      expect(find.text('Seen'), findsOneWidget);
      expect(find.text('Today'), findsOneWidget);

      // Quiet rule: NO message container uses lime or red fills.
      final neo = tester.element(find.byType(Scaffold).first).neo;
      final containers = tester.widgetList<Container>(find.byType(Container));
      for (final box in containers) {
        final dec = box.decoration;
        if (dec is BoxDecoration && dec.color != null) {
          expect(dec.color, isNot(neo.lime));
          expect(dec.color, isNot(neo.red));
        }
      }

      // Tapping a link inside a message opens it in the system browser via ChatPlatform.openUrl.
      final linkSpan = tester.widgetList<Text>(find.byType(Text)).where((t) => t.textSpan != null);
      GestureRecognizer? linkTap;
      for (final t in linkSpan) {
        t.textSpan!.visitChildren((span) {
          if (span is TextSpan && span.text == 'https://example.org/shift-plan') {
            linkTap = span.recognizer;
            return false;
          }
          return true;
        });
      }
      expect(linkTap, isA<TapGestureRecognizer>());
      (linkTap! as TapGestureRecognizer).onTap?.call();
      await tester.pumpAndSettle();
      expect(platform.openedUrls, [Uri.parse('https://example.org/shift-plan')]);

      // Load older page upwards without shifting the anchored newest message on screen.
      final anchorBefore = tester.getTopLeft(find.text('Great, I uploaded the handover sheet.')).dy;
      await container.read(chatThreadProvider('1').notifier).loadOlder();
      await tester.pumpAndSettle();
      final anchorAfter = tester.getTopLeft(find.text('Great, I uploaded the handover sheet.')).dy;
      expect(anchorAfter, closeTo(anchorBefore, 0.01));

      await tester.drag(find.byType(ListView), const Offset(0, 6000));
      await tester.pumpAndSettle();
      await tester.drag(find.byType(ListView), const Offset(0, 6000));
      await tester.pumpAndSettle();
      expect(find.text('Older history item 0'), findsOneWidget);
    },
  );

  testWidgets('long-press supports Copy, Reply, Edit and Delete without reactions', (tester) async {
    String? copiedText;
    tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(SystemChannels.platform, (call) async {
      if (call.method == 'Clipboard.setData') {
        copiedText = (call.arguments as Map)['text'] as String?;
      }
      return null;
    });
    addTearDown(() => tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(SystemChannels.platform, null));

    final repo = FakeChatRepository.fernhill(referenceNow: fixedNow);
    addTearDown(repo.dispose);

    await pumpApp(
      tester,
      chatRepositoryFor: (_) => repo,
      overrides: [chatClockProvider.overrideWithValue(() => fixedNow)],
    );

    await tester.tap(find.text('Chat'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Jonas Weber'));
    await tester.pumpAndSettle();

    // Long press peer's message -> Copy and Reply (no Edit, no React).
    await tester.longPress(find.text('Great, I uploaded the handover sheet.'));
    await tester.pumpAndSettle();
    expect(find.text('Copy'), findsOneWidget);
    expect(find.text('Reply'), findsOneWidget);
    expect(find.text('Edit'), findsNothing);

    await tester.tap(find.text('Copy'));
    await tester.pumpAndSettle();
    expect(copiedText, 'Great, I uploaded the handover sheet.');

    // Long press own editable message -> Edit works.
    await tester.longPress(find.textContaining('Notes are at https://example.org/shift-plan'));
    await tester.pumpAndSettle();
    expect(find.text('Edit'), findsOneWidget);
    expect(find.text('Delete message'), findsOneWidget);

    await tester.tap(find.text('Edit'));
    await tester.pumpAndSettle();
    await tester.enterText(find.byType(TextField).last, 'Updated shift plan');
    await tester.pump();

    // An edit the server does not take keeps its text and says so, once "Copied" is gone.
    await tester.pump(const Duration(seconds: 3));
    repo.failEdit = const ApiException(ApiFailure.network);
    await tester.tap(find.bySemanticsLabel('Save'));
    await tester.pumpAndSettle();
    expect(tester.widget<TextField>(find.byType(TextField).last).controller?.text, 'Updated shift plan');
    expect(find.text('That did not work. Try again.'), findsOneWidget);
    repo.failEdit = null;

    await tester.tap(find.bySemanticsLabel('Save'));
    await tester.pumpAndSettle();

    expect(find.text('Updated shift plan'), findsOneWidget);
    expect(find.text('changed'), findsOneWidget);

    // Long press own message -> Delete marks it deleted.
    await tester.longPress(find.text('Updated shift plan'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Delete message'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Delete message').last);
    await tester.pumpAndSettle();

    expect(find.text('This message was deleted.'), findsOneWidget);
  });

  testWidgets('attachments enforce server size limit, show retry on upload failure, and open/save received files', (
    tester,
  ) async {
    final platform = FakeChatPlatform(
      nextPickedFiles: const [
        ChatPickedFile(
          path: '/tmp/huge.pdf',
          name: 'huge.pdf',
          mimeType: 'application/pdf',
          sizeBytes: 50 * 1024 * 1024,
        ),
      ],
      cameraUnavailable: true,
    );
    final permissions = FakeAppPermissions();
    final repo = FakeChatRepository.fernhill(referenceNow: fixedNow);
    addTearDown(repo.dispose);

    await pumpApp(
      tester,
      chatRepositoryFor: (_) => repo,
      chatPlatform: platform,
      appPermissions: permissions,
      overrides: [chatClockProvider.overrideWithValue(() => fixedNow)],
    );

    await tester.tap(find.text('Chat'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Jonas Weber'));
    await tester.pumpAndSettle();

    // Open and save existing received file attachment (handover.pdf).
    await tester.tap(find.bySemanticsLabel('Open file'));
    await tester.pumpAndSettle();
    expect(platform.openedFiles.single.$3, 'handover.pdf');

    await tester.tap(find.bySemanticsLabel('Save file'));
    await tester.pumpAndSettle();
    expect(platform.savedFiles.single.$3, 'handover.pdf');

    // Pick an oversized file -> refused with size limit notice and temporary copy removed.
    await tester.tap(find.bySemanticsLabel('Attach files'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Choose a file'));
    await tester.pumpAndSettle();
    expect(find.textContaining('25.0 MB'), findsOneWidget);
    expect(platform.deletedTempPaths, contains('/tmp/huge.pdf'));

    // Take photo when camera unavailable -> clear notice.
    await tester.tap(find.bySemanticsLabel('Attach files'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Take a photo'));
    await tester.pumpAndSettle();
    expect(find.text('No camera is available on this device.'), findsOneWidget);
    expect(find.byKey(const ValueKey('chat-camera-settings')), findsNothing);

    // The camera turned off for NeoPBX (Android's permission, refused once or for good):
    // said as such, with the phone's settings one tap away
    platform.cameraUnavailable = false;
    for (final refusal in ['once', 'for_good']) {
      platform.cameraDenied = refusal;
      await tester.tap(find.bySemanticsLabel('Attach files'));
      await tester.pumpAndSettle();
      await tester.tap(find.text('Take a photo'));
      await tester.pumpAndSettle();
      expect(
        find.text("The camera is off for NeoPBX. Turn on Camera for NeoPBX in the phone's settings, then try again."),
        findsOneWidget,
      );
      expect(find.text('No camera is available on this device.'), findsNothing);
    }
    await tester.tap(find.byKey(const ValueKey('chat-camera-settings')));
    await tester.pumpAndSettle();
    expect(permissions.openedSettingsCount, 1);
    platform.cameraDenied = null;

    // Allowed file fails first upload, then retries and sends.
    platform.nextPickedFiles = const [
      ChatPickedFile(path: '/tmp/notes.pdf', name: 'notes.pdf', mimeType: 'application/pdf', sizeBytes: 4096),
    ];
    repo.failUpload = const ApiException(ApiFailure.network, message: 'No network');

    await tester.tap(find.bySemanticsLabel('Attach files'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Choose a file'));
    await tester.pumpAndSettle();
    expect(find.text('notes.pdf'), findsOneWidget);
    expect(find.text('Try again'), findsOneWidget);

    repo.failUpload = null;
    await tester.tap(find.text('Try again'));
    await tester.pumpAndSettle();
    expect(platform.deletedTempPaths, contains('/tmp/notes.pdf'));
    await tester.tap(find.bySemanticsLabel('Send'));
    await tester.pumpAndSettle();

    expect(find.text('notes.pdf'), findsOneWidget);
  });

  testWidgets('starts a call from the conversation header and Person sheet, disabled during an active call', (
    tester,
  ) async {
    final repo = FakeChatRepository.fernhill(referenceNow: fixedNow);
    final callStarter = _RecordingCallStarter();
    addTearDown(repo.dispose);

    await pumpApp(
      tester,
      chatRepositoryFor: (_) => repo,
      overrides: [
        callStarterProvider.overrideWithValue(callStarter),
        chatClockProvider.overrideWithValue(() => fixedNow),
      ],
    );

    await tester.tap(find.text('Chat'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Jonas Weber'));
    await tester.pumpAndSettle();

    // Header call button dials Jonas's extension (201).
    await tester.tap(find.bySemanticsLabel('Call Jonas Weber'));
    await tester.pumpAndSettle();
    expect(callStarter.targets, ['201']);

    // Header title opens Person's sheet with presence, extension, Mute and Call button.
    await tester.tap(find.bySemanticsLabel('Details for Jonas Weber'));
    await tester.pumpAndSettle();
    expect(find.text('Extension 201'), findsOneWidget);
    expect(find.text('Mute'), findsOneWidget);
    await tester.tap(find.text('Call'));
    await tester.pumpAndSettle();
    expect(callStarter.targets, ['201', '201']);
  });

  testWidgets('disables conversation Call button while another call is active', (tester) async {
    final repo = FakeChatRepository.fernhill(referenceNow: fixedNow);
    final callStarter = _RecordingCallStarter();
    const activeCall = CallViewState(
      phase: CallPhase.active,
      party: CallParty(name: 'Mira Novak', number: '300'),
      elapsed: Duration(seconds: 12),
    );
    addTearDown(repo.dispose);

    final container = await pumpApp(
      tester,
      chatRepositoryFor: (_) => repo,
      overrides: [
        callStarterProvider.overrideWithValue(callStarter),
        callStateSourceProvider.overrideWithValue(const _FixedCallSource(activeCall)),
        chatClockProvider.overrideWithValue(() => fixedNow),
      ],
    );
    // Browse tabs while call is active.
    container.read(callBrowsingProvider.notifier).set(true);
    await tester.pumpAndSettle();

    await tester.tap(find.text('Chat'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Jonas Weber'));
    await tester.pumpAndSettle();

    await tester.tap(find.bySemanticsLabel('Call Jonas Weber'));
    await tester.pumpAndSettle();
    expect(callStarter.targets, isEmpty);
  });

  testWidgets('keeps drafts per conversation, queues offline messages in order with Cancel and flushes on reconnect', (
    tester,
  ) async {
    final repo = FakeChatRepository.fernhill(referenceNow: fixedNow);
    addTearDown(repo.dispose);

    await pumpApp(
      tester,
      chatRepositoryFor: (_) => repo,
      overrides: [chatClockProvider.overrideWithValue(() => fixedNow)],
    );

    await tester.tap(find.text('Chat'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Jonas Weber'));
    await tester.pumpAndSettle();

    // Type a draft in Jonas's conversation.
    await tester.enterText(find.byType(TextField).last, 'Draft for Jonas');
    await tester.pump();

    // Go back and open Support team -> composer is empty; list shows Draft prefix for Jonas.
    await tester.tap(find.bySemanticsLabel('Back'));
    await tester.pumpAndSettle();
    expect(find.text('Draft: Draft for Jonas'), findsOneWidget);

    await tester.tap(find.text('Support team'));
    await tester.pumpAndSettle();
    expect(tester.widget<TextField>(find.byType(TextField).last).controller?.text, isEmpty);

    // Return to Jonas -> draft is restored.
    await tester.tap(find.bySemanticsLabel('Back'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Jonas Weber'));
    await tester.pumpAndSettle();
    expect(tester.widget<TextField>(find.byType(TextField).last).controller?.text, 'Draft for Jonas');

    // Go offline and send three messages in order.
    repo.failSend = const ApiException(ApiFailure.network, message: 'Offline');
    await tester.tap(find.bySemanticsLabel('Send'));
    await tester.pumpAndSettle();

    await tester.enterText(find.byType(TextField).last, 'Second queued');
    await tester.pump();
    await tester.tap(find.bySemanticsLabel('Send'));
    await tester.pumpAndSettle();

    await tester.enterText(find.byType(TextField).last, 'Third queued');
    await tester.pump();
    await tester.tap(find.bySemanticsLabel('Send'));
    await tester.pumpAndSettle();

    expect(find.text('Waiting for connection'), findsNWidgets(3));

    // Cancel the second queued message (middle item in reversed list: index 1 of Cancel buttons).
    await tester.tap(find.text('Cancel').at(1));
    await tester.pumpAndSettle();
    expect(find.text('Second queued'), findsNothing);
    expect(find.text('Waiting for connection'), findsNWidgets(2));

    // Reconnect: remaining two messages send in exact FIFO order.
    repo.failSend = null;
    repo.emitConnection(const LiveConnection(LiveStatus.waiting));
    await tester.pump();
    repo.emitConnection(const LiveConnection(LiveStatus.open));
    await tester.pumpAndSettle();

    expect(find.text('Waiting for connection'), findsNothing);
    expect(repo.sentBodies, ['Draft for Jonas', 'Third queued']);
  });

  testWidgets('isolates cache between two phone systems and clears cache on sign-out', (tester) async {
    final cache = MemoryChatCacheStore();
    final repoA = FakeChatRepository.fernhill(referenceNow: fixedNow);
    final repoB = FakeChatRepository(
      conversations: [
        ChatConversation(
          id: '50',
          kind: 'direct',
          title: 'Hannah Vogt',
          state: 'open',
          channel: '',
          channelAddress: '',
          peer: const ChatPerson(id: '9', username: 'hannah', name: 'Hannah Vogt'),
          destinationName: '',
          offeredToMe: false,
          memberCount: 2,
          role: '',
          muted: false,
          unreadCount: 0,
          lastReadId: '0',
          can: const ChatAbilities(
            write: true,
            manage: false,
            take: false,
            decline: false,
            transfer: false,
            close: false,
            reopen: false,
            delete: false,
            leave: false,
          ),
          createdAt: fixedNow.toIso8601String(),
          updatedAt: fixedNow.toIso8601String(),
        ),
      ],
    );
    addTearDown(repoA.dispose);
    addTearDown(repoB.dispose);

    final container = await pumpApp(
      tester,
      systems: [fernhill(), northBranch()],
      chatCache: cache,
      chatRepositoryFor: (id) => id == 'fernhill' ? repoA : repoB,
      overrides: [chatClockProvider.overrideWithValue(() => fixedNow)],
    );

    await tester.tap(find.text('Chat'));
    await tester.pumpAndSettle();
    expect(find.text('Jonas Weber'), findsOneWidget);
    expect(find.text('Hannah Vogt'), findsNothing);
    expect(await cache.readSnapshot('fernhill'), isNotNull);

    // Switch to North branch -> shows only Hannah Vogt, stops Fernhill live socket and never mixes Fernhill IT.
    expect(repoA.liveRunning, isTrue);
    await container.read(phoneSystemsProvider.notifier).setActive('north');
    await tester.pump();
    await tester.pumpAndSettle();
    expect(repoA.liveRunning, isFalse);
    expect(repoB.liveRunning, isTrue);
    final afterSwitch = container.read(chatControllerProvider);
    expect(
      (afterSwitch.systemId, afterSwitch.loading, afterSwitch.signedOut, afterSwitch.error),
      ('north', false, false, null),
    );
    expect(afterSwitch.conversations.map((c) => c.title).toList(), ['Hannah Vogt']);
    expect(find.text('Hannah Vogt'), findsOneWidget);
    expect(find.text('Jonas Weber'), findsNothing);
    expect(await cache.readSnapshot('north'), isNotNull);

    // Sign out of Fernhill IT -> Fernhill IT's cache is completely wiped, North branch stays intact.
    await container.read(phoneSystemsProvider.notifier).markSignedOut('fernhill');
    await tester.pumpAndSettle();
    expect(await cache.readSnapshot('fernhill'), isNull);
    expect(await cache.readSnapshot('north'), isNotNull);
  });

  testWidgets("the members list shows a colleague's app or browser coming online without a reload (#524)", (
    tester,
  ) async {
    final repo = FakeChatRepository.fernhill(referenceNow: fixedNow);
    addTearDown(repo.dispose);
    await pumpApp(
      tester,
      chatRepositoryFor: (_) => repo,
      overrides: [chatClockProvider.overrideWithValue(() => fixedNow)],
    );
    await tester.tap(find.text('Chat'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Support team'));
    await tester.pumpAndSettle();
    // The group's title opens its members
    await tester.tap(find.text('Support team').last);
    await tester.pumpAndSettle();

    PresenceKind benMark() => tester
        .widget<PresenceMark>(
          find.descendant(of: find.widgetWithText(NeoRow, 'Ben Schulz'), matching: find.byType(PresenceMark)),
        )
        .kind;
    expect(benMark(), PresenceKind.offline);

    repo.emitLive(
      LiveMessage('chat.online', fixedNow, {
        'type': 'chat.online',
        'chat': {'account_id': '5', 'online': true},
      }),
    );
    await tester.pump();
    await tester.pump();
    expect(benMark(), PresenceKind.available);

    repo.emitLive(
      LiveMessage('chat.online', fixedNow, {
        'type': 'chat.online',
        'chat': {'account_id': '5', 'online': false},
      }),
    );
    await tester.pump();
    await tester.pump();
    expect(benMark(), PresenceKind.offline);
  });

  testWidgets('shows local notification when a live message arrives in background and handles typing indicator', (
    tester,
  ) async {
    final repo = FakeChatRepository.fernhill(referenceNow: fixedNow);
    final notifier = FakeChatLocalNotifier();
    addTearDown(repo.dispose);
    addTearDown(notifier.dispose);

    await pumpApp(
      tester,
      chatRepositoryFor: (_) => repo,
      chatNotifier: notifier,
      overrides: [chatClockProvider.overrideWithValue(() => fixedNow)],
    );

    await tester.tap(find.text('Chat'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Jonas Weber'));
    await tester.pumpAndSettle();

    // Live typing indicator appears.
    repo.emitLive(
      LiveMessage('chat.typing', fixedNow, {
        'type': 'chat.typing',
        'chat': {'conversation_id': '1', 'account_id': '2', 'name': 'Jonas Weber'},
      }),
    );
    await tester.pump();
    await tester.pump();
    expect(find.text('Jonas Weber is typing.'), findsOneWidget);

    // Put app into background through valid OS lifecycle transitions; a live message arrives.
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.inactive);
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.hidden);
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.paused);
    await tester.pump();

    repo.emitLive(
      LiveMessage('chat.message', fixedNow, {
        'type': 'chat.message',
        'chat': {
          'conversation_id': '1',
          'message_id': '104',
          'message': ChatMessage(
            id: '104',
            conversationId: '1',
            author: const ChatParty(kind: 'account', id: '2', name: 'Jonas Weber'),
            body: 'Are you still at your desk?',
            attachments: const [],
            mentions: const [],
            clientId: '',
            direction: '',
            delivery: '',
            deliveryError: '',
            createdAt: fixedNow.add(const Duration(minutes: 2)).toIso8601String(),
            deleted: false,
          ).toJson(),
        },
      }),
    );
    await tester.pumpAndSettle();

    expect(notifier.shown.length, 1);
    expect(notifier.shown.single.body, 'Are you still at your desk?');

    // Inline reply delivered back from the OS notification sends the reply to the server.
    notifier.simulateAction(
      const ChatNotificationAction.reply(systemId: 'fernhill', conversationId: '1', replyText: 'Yes, calling now'),
    );
    await tester.pumpAndSettle();
    expect(repo.sentBodies, contains('Yes, calling now'));

    // Restore foreground before test ends so typing timers clear cleanly.
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.hidden);
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.inactive);
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
    await tester.pump(const Duration(seconds: 7));
  });

  testWidgets('a conversation has no messages only once the server said so (#3057)', (tester) async {
    final repo = FakeChatRepository.fernhill(referenceNow: fixedNow);
    addTearDown(repo.dispose);
    const none = 'No messages yet. Write the first one.';
    const loading = 'Loading messages.';

    await pumpApp(
      tester,
      chatRepositoryFor: (_) => repo,
      overrides: [chatClockProvider.overrideWithValue(() => fixedNow)],
    );
    await tester.tap(find.text('Chat'));
    await tester.pumpAndSettle();

    // Opened from the list, the conversation is known before its messages
    repo.delay = const Duration(seconds: 3);
    await tester.tap(find.text('Jonas Weber'));
    await tester.pump();
    for (var i = 0; i < 28; i++) {
      await tester.pump(const Duration(milliseconds: 100));
      expect(find.text(none), findsNothing);
      // A quick server shows no text that is gone again
      if (i < 2) expect(find.text(loading), findsNothing);
      if (i > 4) expect(find.text(loading), findsOneWidget);
    }
    await tester.pumpAndSettle(const Duration(seconds: 1));
    expect(find.text(loading), findsNothing);
    expect(find.textContaining('Morning Clara.'), findsOneWidget);
    await tester.tap(find.bySemanticsLabel('Back').first);
    await tester.pumpAndSettle(const Duration(seconds: 1));

    // An answer that never came is no empty conversation either
    repo
      ..delay = Duration.zero
      ..failMessages = const ApiException(ApiFailure.network, message: 'Server unreachable.');
    await tester.tap(find.text('Support team'));
    await tester.pumpAndSettle();
    expect(find.text(none), findsNothing);
    expect(find.text('Server unreachable.'), findsOneWidget);
    repo.failMessages = null;
    await tester.tap(find.text('Try again'));
    await tester.pumpAndSettle();
    expect(find.text('Server unreachable.'), findsNothing);
    expect(find.text(none), findsNothing);
  });

  testWidgets('shows error state with Retry and 403 forbidden state', (tester) async {
    final repo = FakeChatRepository.fernhill(referenceNow: fixedNow)
      ..failList = const ApiException(ApiFailure.network, message: 'Server unreachable.');
    addTearDown(repo.dispose);

    await pumpApp(tester, chatRepositoryFor: (_) => repo);
    await tester.tap(find.text('Chat'));
    await tester.pumpAndSettle();

    expect(find.text('Server unreachable.'), findsOneWidget);
    expect(find.text('Try again'), findsOneWidget);

    // Retry recovers.
    repo.failList = null;
    await tester.tap(find.text('Try again'));
    await tester.pumpAndSettle();
    expect(find.text('Jonas Weber'), findsOneWidget);

    // 403 forbidden shows clear access message, never the SMS take prompt.
    final forbiddenRepo = FakeChatRepository.fernhill(referenceNow: fixedNow)
      ..failList = const ApiException(ApiFailure.refused, status: 403, message: 'Forbidden');
    addTearDown(forbiddenRepo.dispose);

    await pumpApp(tester, chatRepositoryFor: (_) => forbiddenRepo);
    await tester.tap(find.text('Chat'));
    await tester.pumpAndSettle();
    expect(find.text('You do not have permission for this.'), findsOneWidget);
    expect(find.text("You don't have permission to do this. Ask an administrator."), findsOneWidget);
    expect(find.text('Take the conversation to answer.'), findsNothing);

    // Signed-out phone system shows signed-out notice and Sign in button.
    await pumpApp(tester, systems: [fernhill(signedIn: false)]);
    await tester.tap(find.text('Chat'));
    await tester.pumpAndSettle();
    expect(find.text('Signed out'), findsOneWidget);
    expect(find.text('Sign in'), findsOneWidget);
  });

  testWidgets('renders tablet split view side by side, Arabic RTL and 200 % text without overflow', (tester) async {
    final repo = FakeChatRepository.fernhill(referenceNow: fixedNow);
    addTearDown(repo.dispose);

    // Tablet landscape: dial pad + list + conversation side by side.
    await pumpApp(
      tester,
      size: const Size(1180, 820),
      pixelRatio: 1,
      chatRepositoryFor: (_) => repo,
      overrides: [chatClockProvider.overrideWithValue(() => fixedNow)],
    );

    await tester.tap(find.text('Chat'));
    await tester.pumpAndSettle();

    // Both the conversation list and the open conversation's messages are visible simultaneously.
    expect(find.text('Support team'), findsOneWidget);
    // In the list's preview (the title names its writer) and in the open conversation.
    expect(find.text('Hello, can we schedule the phone handover for tomorrow at 10:00?'), findsNWidgets(2));
    expect(tester.takeException(), isNull);

    // Arabic RTL at 200 % text scale on a phone renders cleanly.
    await pumpApp(
      tester,
      size: const Size(390, 844),
      pixelRatio: 1,
      locale: const Locale('ar'),
      textScale: 2.0,
      chatRepositoryFor: (_) => repo,
      overrides: [chatClockProvider.overrideWithValue(() => fixedNow)],
    );
    expect(Directionality.of(tester.element(find.byType(Scaffold).first)), TextDirection.rtl);
    expect(tester.takeException(), isNull);
  });

  testWidgets('resyncs across waiting -> connecting -> open reconnect and deduplicates outbox by clientId', (
    tester,
  ) async {
    final repo = FakeChatRepository.fernhill(referenceNow: fixedNow);
    addTearDown(repo.dispose);

    final container = await pumpApp(
      tester,
      chatRepositoryFor: (_) => repo,
      overrides: [chatClockProvider.overrideWithValue(() => fixedNow)],
    );

    await tester.tap(find.text('Chat'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Jonas Weber'));
    await tester.pumpAndSettle();

    // Queue a message while offline.
    repo.failSend = const ApiException(ApiFailure.network, message: 'Socket lost');
    await tester.enterText(find.byType(TextField).last, 'Already delivered before drop');
    await tester.pump();
    await tester.tap(find.bySemanticsLabel('Send'));
    await tester.pumpAndSettle();

    final queuedClientId = container.read(chatControllerProvider).outbox.single.clientId;

    // Simulate the server having actually committed that POST plus a peer message while the socket was down.
    repo.failSend = null;
    await repo.sendMessage('1', body: 'Already delivered before drop', clientId: queuedClientId);
    repo.sentBodies.clear();
    await repo.sendMessage('1', body: 'Message during disconnect');
    repo.sentBodies.clear();

    // Real LiveEventSocket transitions waiting -> connecting -> open.
    repo.emitConnection(const LiveConnection(LiveStatus.waiting));
    await tester.pump();
    repo.emitConnection(const LiveConnection(LiveStatus.connecting));
    await tester.pump();
    repo.emitConnection(const LiveConnection(LiveStatus.open));
    await tester.pumpAndSettle();

    // Outbox item was deduplicated without re-posting, and missed message was caught up.
    expect(repo.sentBodies, isEmpty);
    expect(container.read(chatControllerProvider).outbox, isEmpty);
    expect(find.text('Already delivered before drop'), findsOneWidget);
    expect(find.text('Message during disconnect'), findsOneWidget);
  });

  testWidgets('a text message that went out before the answer to sending came keeps saying so', (tester) async {
    final repo = FakeChatRepository.fernhill(referenceNow: fixedNow);
    addTearDown(repo.dispose);
    await pumpApp(
      tester,
      chatRepositoryFor: (_) => repo,
      overrides: [chatClockProvider.overrideWithValue(() => fixedNow)],
    );
    await tester.tap(find.text('Chat'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Nordlicht Bäckerei'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Take'));
    await tester.pumpAndSettle();
    // The provider takes it, and the live event says so, while the answer is under way
    repo.answerSend = (sent) {
      repo.emitLive(
        LiveMessage('chat.message', fixedNow, {
          'type': 'chat.message',
          'chat': {'conversation_id': sent.conversationId, 'message_id': sent.id, 'message': sent.toJson()},
        }),
      );
      return ChatMessage.fromJson({...sent.toJson(), 'delivery': 'queued'});
    };
    await tester.enterText(find.byType(TextField).last, 'It is ready');
    await tester.pump();
    await tester.tap(find.bySemanticsLabel('Send'));
    await tester.pumpAndSettle();
    expect(find.text('It is ready'), findsOneWidget);
    expect(find.textContaining('Waiting to go out'), findsNothing);
  });

  testWidgets('catches up on every message missed, also on more than the server gives at once', (tester) async {
    final repo = FakeChatRepository.fernhill(referenceNow: fixedNow);
    addTearDown(repo.dispose);
    final container = await pumpApp(
      tester,
      chatRepositoryFor: (_) => repo,
      overrides: [chatClockProvider.overrideWithValue(() => fixedNow)],
    );
    await tester.tap(find.text('Chat'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Jonas Weber'));
    await tester.pumpAndSettle();

    repo.emitConnection(const LiveConnection(LiveStatus.waiting));
    await tester.pump();
    for (var i = 1; i <= 201; i++) {
      await repo.sendMessage('1', body: 'Missed $i');
    }
    repo.emitConnection(const LiveConnection(LiveStatus.open));
    await tester.pumpAndSettle();

    final shown = container.read(chatThreadProvider('1')).messages.map((m) => m.body);
    expect(shown.where((b) => b.startsWith('Missed')), [for (var i = 1; i <= 201; i++) 'Missed $i']);
  });

  testWidgets('a server that gives the same messages again is not asked forever', (tester) async {
    final repo = FakeChatRepository.fernhill(referenceNow: fixedNow);
    addTearDown(repo.dispose);
    await pumpApp(
      tester,
      chatRepositoryFor: (_) => repo,
      overrides: [chatClockProvider.overrideWithValue(() => fixedNow)],
    );
    await tester.tap(find.text('Chat'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Jonas Weber'));
    await tester.pumpAndSettle();
    repo.emitConnection(const LiveConnection(LiveStatus.waiting));
    await tester.pump();
    for (var i = 1; i <= 100; i++) {
      await repo.sendMessage('1', body: 'Missed $i');
    }
    repo.repeatsMessages = true;
    repo.emitConnection(const LiveConnection(LiveStatus.open));
    await tester.pumpAndSettle();
    expect(repo.newerReads, 2);
  });

  testWidgets('messages waiting on another phone system go out once a send on the one before ends', (tester) async {
    final cache = MemoryChatCacheStore();
    final repoA = FakeChatRepository.fernhill(referenceNow: fixedNow);
    final repoB = FakeChatRepository.fernhill(referenceNow: fixedNow);
    addTearDown(repoA.dispose);
    addTearDown(repoB.dispose);
    await cache.writeOutbox('north', const [
      OutboxMessage(clientId: 'm-1', conversationId: '1', body: 'For north', createdAt: '2026-12-07T09:00:00Z'),
    ]);
    final container = await pumpApp(
      tester,
      systems: [fernhill(), northBranch()],
      chatCache: cache,
      chatRepositoryFor: (id) => id == 'fernhill' ? repoA : repoB,
      overrides: [chatClockProvider.overrideWithValue(() => fixedNow)],
    );
    await tester.tap(find.text('Chat'));
    await tester.pumpAndSettle();
    final hanging = Completer<void>();
    repoA.holdSend = hanging.future;
    await container.read(chatControllerProvider.notifier).enqueueMessage(conversationId: '1', body: 'For fernhill');
    await tester.pump();

    await container.read(phoneSystemsProvider.notifier).setActive('north');
    await tester.pumpAndSettle();
    hanging.complete();
    await tester.pumpAndSettle();
    expect(repoB.sentBodies, ['For north']);
  });

  testWidgets('a people search shows what was typed last, whichever answer comes last', (tester) async {
    final repo = FakeChatRepository.fernhill(referenceNow: fixedNow);
    addTearDown(repo.dispose);
    await pumpApp(tester, chatRepositoryFor: (_) => repo);
    await tester.tap(find.text('Chat'));
    await tester.pumpAndSettle();
    await tester.tap(find.bySemanticsLabel('New conversation'));
    await tester.pumpAndSettle();
    final late = Completer<void>();
    repo.holdPeople['j'] = late.future;
    final search = find.descendant(of: find.byType(NeoSheet), matching: find.byType(TextField));
    await tester.enterText(search, 'j');
    await tester.pump();
    await tester.enterText(search, 'nobody by this name');
    await tester.pumpAndSettle();
    late.complete();
    await tester.pumpAndSettle();
    expect(find.descendant(of: find.byType(NeoSheet), matching: find.text('Jonas Weber')), findsNothing);
  });

  testWidgets('handles permanent outbox failure, Person sheet delete confirmation and SMS attach hiding', (
    tester,
  ) async {
    final repo = FakeChatRepository.fernhill(referenceNow: fixedNow);
    addTearDown(repo.dispose);

    await pumpApp(
      tester,
      chatRepositoryFor: (_) => repo,
      overrides: [chatClockProvider.overrideWithValue(() => fixedNow)],
    );

    await tester.tap(find.text('Chat'));
    await tester.pumpAndSettle();

    // Take external SMS thread -> composer shows quick replies and hides Attach files.
    await tester.tap(find.text('Nordlicht Bäckerei'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Take'));
    await tester.pumpAndSettle();
    expect(find.bySemanticsLabel('Attach files'), findsNothing);
    expect(find.bySemanticsLabel('Quick replies'), findsOneWidget);

    // Permanent 400 send failure transitions outbox item to failed with Retry and Cancel.
    repo.failSend = const ApiException(ApiFailure.refused, status: 400, message: 'SMS gateway rejected number.');
    await tester.enterText(find.byType(TextField).last, 'Bad outbound SMS');
    await tester.pump();
    await tester.tap(find.bySemanticsLabel('Send'));
    await tester.pumpAndSettle();

    expect(find.textContaining('SMS gateway rejected number.'), findsOneWidget);
    expect(find.text('Try again'), findsOneWidget);
    await tester.tap(find.text('Cancel'));
    await tester.pumpAndSettle();
    expect(find.text('Bad outbound SMS'), findsNothing);

    // Deleting a conversation from Person sheet succeeds after confirmation dialog pops the sheet.
    await tester.tap(find.bySemanticsLabel('Details for Nordlicht Bäckerei'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Delete'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Delete').last);
    await tester.pumpAndSettle();
    expect(tester.takeException(), isNull);
    expect(find.text('Nordlicht Bäckerei'), findsNothing);
  });

  testWidgets('wipes cache, drafts and outbox when a second account signs in on the same phone system id', (
    tester,
  ) async {
    final cache = MemoryChatCacheStore();
    final repoAlice = FakeChatRepository.fernhill(referenceNow: fixedNow);
    final repoBob = FakeChatRepository(
      viewer: const ChatViewer(accountId: '99', username: 'bob', displayName: 'Bob Keller'),
      conversations: [
        ChatConversation(
          id: '77',
          kind: 'direct',
          title: 'Mira Novak',
          state: 'open',
          channel: '',
          channelAddress: '',
          peer: const ChatPerson(id: '3', username: 'mira', name: 'Mira Novak'),
          destinationName: '',
          offeredToMe: false,
          memberCount: 2,
          role: '',
          muted: false,
          unreadCount: 0,
          lastReadId: '0',
          can: const ChatAbilities(
            write: true,
            manage: false,
            take: false,
            decline: false,
            transfer: false,
            close: false,
            reopen: false,
            delete: false,
            leave: false,
          ),
          createdAt: fixedNow.toIso8601String(),
          updatedAt: fixedNow.toIso8601String(),
        ),
      ],
    );
    addTearDown(repoAlice.dispose);
    addTearDown(repoBob.dispose);

    var currentUsername = 'e2e_owner';
    final container = await pumpApp(
      tester,
      systems: [fernhill()],
      chatCache: cache,
      chatRepositoryFor: (_) => currentUsername == 'e2e_owner' ? repoAlice : repoBob,
      overrides: [chatClockProvider.overrideWithValue(() => fixedNow)],
    );

    await tester.tap(find.text('Chat'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Jonas Weber'));
    await tester.pumpAndSettle();

    // Alice saves a draft and queues an offline message.
    repoAlice.failSend = const ApiException(ApiFailure.network, message: 'Offline');
    await tester.enterText(find.byType(TextField).last, 'Alice private message');
    await tester.pump();
    await tester.tap(find.bySemanticsLabel('Send'));
    await tester.pumpAndSettle();
    await tester.enterText(find.byType(TextField).last, 'Alice secret draft');
    await tester.pump();
    await tester.tap(find.bySemanticsLabel('Back'));
    await tester.pumpAndSettle();
    expect(container.read(chatControllerProvider).outbox, hasLength(1));
    expect(container.read(chatControllerProvider).drafts, isNotEmpty);

    // Bob signs in to the exact same phone system address (reusing id 'fernhill' without Alice signing out first).
    currentUsername = 'bob';
    await container
        .read(phoneSystemsProvider.notifier)
        .add(
          PhoneSystem(
            id: 'fernhill',
            address: ServerAddress.parse('pbx.fernhill.example').$1!,
            name: 'Fernhill IT',
            version: '0.0.92',
            username: 'bob',
            displayName: 'Bob Keller',
            extension: '205',
            signedIn: true,
          ),
          CookieJar(),
        );
    await tester.pumpAndSettle();

    // Alice's conversations, drafts and offline outbox were wiped and never sent as Bob.
    expect(repoBob.sentBodies, isEmpty);
    expect(container.read(chatControllerProvider).outbox, isEmpty);
    expect(container.read(chatControllerProvider).drafts, isEmpty);
    expect(await cache.readOutbox('fernhill'), isEmpty);
    expect(await cache.readDrafts('fernhill'), isEmpty);
    expect(find.text('Mira Novak'), findsOneWidget);
    expect(find.text('Jonas Weber'), findsNothing);
  });

  testWidgets('waiting SMS Take banner shows read-only notice once without repeating header subtitle', (tester) async {
    final repo = FakeChatRepository.fernhill(referenceNow: fixedNow);
    addTearDown(repo.dispose);

    await pumpApp(
      tester,
      chatRepositoryFor: (_) => repo,
      overrides: [chatClockProvider.overrideWithValue(() => fixedNow)],
    );

    await tester.tap(find.text('Chat'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Nordlicht Bäckerei'));
    await tester.pumpAndSettle();

    // Header subtitle is shown once in the header, not repeated in the Take banner.
    expect(find.text('Waiting, SMS to +49 30 23125 005, Support line'), findsOneWidget);

    // Read-only notice appears once inside the top Take banner, not duplicated in a bottom footer.
    final notice = find.text('Take the conversation to answer.');
    final takeButton = find.text('Take');
    expect(notice, findsOneWidget);
    expect(takeButton, findsOneWidget);
    expect((tester.getCenter(notice).dy - tester.getCenter(takeButton).dy).abs(), lessThan(24));
  });

  testWidgets('a waiting chat the queue does not offer the viewer shows Take without Decline (#523)', (tester) async {
    final plain = FakeChatRepository.fernhill(referenceNow: fixedNow);
    addTearDown(plain.dispose);
    await pumpApp(
      tester,
      chatRepositoryFor: (_) => plain,
      overrides: [chatClockProvider.overrideWithValue(() => fixedNow)],
    );
    await tester.tap(find.text('Chat'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Nordlicht Bäckerei'));
    await tester.pumpAndSettle();
    expect(find.text('Take'), findsOneWidget);
    expect(find.text('Decline'), findsNothing);
    await tester.tap(find.bySemanticsLabel('Conversation actions').first);
    await tester.pumpAndSettle();
    expect(find.text('Decline'), findsNothing);
  });

  testWidgets('a text message that may have gone out does not say "Not delivered"', (tester) async {
    final repo = FakeChatRepository.fernhill(referenceNow: fixedNow);
    addTearDown(repo.dispose);
    await pumpApp(
      tester,
      chatRepositoryFor: (_) => repo,
      overrides: [chatClockProvider.overrideWithValue(() => fixedNow)],
    );
    await tester.tap(find.text('Chat'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Nordlicht Bäckerei'));
    await tester.pumpAndSettle();
    repo.emitLive(
      LiveMessage('chat.message', fixedNow, {
        'type': 'chat.message',
        'chat': {
          'conversation_id': '4',
          'message_id': '499',
          'message': ChatMessage(
            id: '499',
            conversationId: '4',
            author: const ChatParty(kind: 'account', id: '1', name: 'Clara Fernhill'),
            body: 'It is ready',
            attachments: const [],
            mentions: const [],
            clientId: '',
            direction: 'out',
            delivery: 'failed',
            deliveryError: 'outcome_unknown',
            createdAt: fixedNow.toIso8601String(),
            deleted: false,
          ).toJson(),
        },
      }),
    );
    await tester.pumpAndSettle();
    expect(find.text('Not known whether it went out'), findsOneWidget);
    expect(find.textContaining('Not delivered'), findsNothing);
  });

  testWidgets('Decline on an offered chat calls the route and the chat leaves the list (#523)', (tester) async {
    final repo = FakeChatRepository.fernhill(referenceNow: fixedNow, offered: true);
    addTearDown(repo.dispose);
    await pumpApp(
      tester,
      chatRepositoryFor: (_) => repo,
      overrides: [chatClockProvider.overrideWithValue(() => fixedNow)],
    );
    await tester.tap(find.text('Chat'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Nordlicht Bäckerei'));
    await tester.pumpAndSettle();
    expect(find.text('Waiting, SMS to +49 30 23125 005, Support line, offered to you'), findsOneWidget);
    expect(find.text('Take'), findsOneWidget);
    final decline = find.text('Decline');
    expect(decline, findsOneWidget);
    expect((tester.getCenter(decline).dy - tester.getCenter(find.text('Take')).dy).abs(), lessThan(24));

    await tester.tap(decline);
    await tester.pumpAndSettle();
    expect(repo.declineCalls, ['4']);
    // Back on the list, without the chat.
    expect(find.text('Nordlicht Bäckerei'), findsNothing);
    expect(find.text('Jonas Weber'), findsOneWidget);
  });
}
