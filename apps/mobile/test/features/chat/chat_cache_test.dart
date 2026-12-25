import 'dart:io';

import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/core/api/generated/neopbx_api.g.dart';
import 'package:neopbx/features/chat/chat_cache.dart';
import 'package:neopbx/features/chat/chat_models.dart';
import 'package:neopbx/features/chat/chat_platform.dart';

ChatConversation _sampleConversation(String id, String title) => ChatConversation(
  id: id,
  kind: 'direct',
  title: title,
  state: 'open',
  channel: '',
  channelAddress: '',
  destinationName: '',
  offeredToMe: false,
  memberCount: 2,
  role: '',
  muted: false,
  unreadCount: 2,
  lastReadId: '1',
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
  createdAt: '2026-12-07T08:00:00.000Z',
  updatedAt: '2026-12-07T09:00:00.000Z',
);

ChatMessage _sampleMessage(String id, String body) => ChatMessage(
  id: id,
  conversationId: '1',
  author: const ChatParty(kind: 'account', id: '2', name: 'Jonas Weber'),
  body: body,
  attachments: const [],
  mentions: const [],
  clientId: '',
  direction: '',
  delivery: '',
  deliveryError: '',
  createdAt: '2026-12-07T09:00:00.000Z',
  deleted: false,
);

void main() {
  late Directory tempDir;
  late FileChatCacheStore cache;

  setUp(() {
    tempDir = Directory.systemTemp.createTempSync('neopbx-chat-cache-test-');
    cache = FileChatCacheStore(() async => tempDir);
  });

  tearDown(() {
    if (tempDir.existsSync()) tempDir.deleteSync(recursive: true);
  });

  test('persists snapshot, messages, drafts, outbox and files per phone system', () async {
    final snapshot = ChatSystemSnapshot(
      conversations: [_sampleConversation('1', 'Jonas Weber')],
      unread: const ChatUnread(conversations: 1, messages: 2, waiting: 0),
      viewer: const ChatViewer(accountId: '1', username: 'clara', displayName: 'Clara Fernhill'),
      cachedAt: '2026-12-07T09:05:00.000Z',
    );
    await cache.writeSnapshot('fernhill', snapshot);
    await cache.writeMessages('fernhill', '1', [_sampleMessage('10', 'Morning Clara')]);
    await cache.writeDraft('fernhill', '1', 'Almost ready');
    await cache.writeOutbox('fernhill', [
      const OutboxMessage(
        clientId: 'c-1',
        conversationId: '1',
        body: 'Queued text',
        createdAt: '2026-12-07T09:06:00.000Z',
        status: OutboxStatus.queued,
      ),
    ]);
    final savedFile = await cache.writeFile('fernhill', '55', 'invoice.pdf', Uint8List.fromList([1, 2, 3, 4]));

    // Reading through a brand new instance proves data actually persisted to disk.
    final fresh = FileChatCacheStore(() async => tempDir);
    final loadedSnap = await fresh.readSnapshot('fernhill');
    expect(loadedSnap?.conversations.single.title, 'Jonas Weber');
    expect(loadedSnap?.unread.messages, 2);
    expect((await fresh.readMessages('fernhill', '1')).single.body, 'Morning Clara');
    expect(await fresh.readDrafts('fernhill'), {'1': 'Almost ready'});
    expect((await fresh.readOutbox('fernhill')).single.clientId, 'c-1');
    expect(await fresh.cachedFilePath('fernhill', '55', 'invoice.pdf'), savedFile);
    expect(File(savedFile).readAsBytesSync(), [1, 2, 3, 4]);
  });

  test('two phone systems are strictly isolated and clearing one never affects the other', () async {
    await cache.writeSnapshot(
      'fernhill',
      ChatSystemSnapshot(
        conversations: [_sampleConversation('1', 'Jonas Weber')],
        unread: const ChatUnread(conversations: 1, messages: 1, waiting: 0),
        viewer: const ChatViewer(accountId: '1', username: 'clara', displayName: 'Clara'),
      ),
    );
    await cache.writeMessages('fernhill', '1', [_sampleMessage('1', 'From Fernhill')]);
    await cache.writeDraft('fernhill', '1', 'Fernhill draft');

    await cache.writeSnapshot(
      'kanzlei',
      ChatSystemSnapshot(
        conversations: [_sampleConversation('1', 'Henrik Voss')],
        unread: const ChatUnread(conversations: 1, messages: 3, waiting: 0),
        viewer: const ChatViewer(accountId: '9', username: 'clara_k', displayName: 'Clara'),
      ),
    );
    await cache.writeMessages('kanzlei', '1', [_sampleMessage('1', 'From Kanzlei')]);
    await cache.writeDraft('kanzlei', '1', 'Kanzlei draft');

    expect((await cache.readSnapshot('fernhill'))!.conversations.single.title, 'Jonas Weber');
    expect((await cache.readSnapshot('kanzlei'))!.conversations.single.title, 'Henrik Voss');
    expect((await cache.readMessages('fernhill', '1')).single.body, 'From Fernhill');
    expect((await cache.readMessages('kanzlei', '1')).single.body, 'From Kanzlei');
    expect((await cache.cachedSystemIds()).toSet(), {'fernhill', 'kanzlei'});

    // Sign out of fernhill: every file of fernhill disappears, kanzlei stays intact.
    await cache.clearSystem('fernhill');
    expect(await cache.readSnapshot('fernhill'), isNull);
    expect(await cache.readMessages('fernhill', '1'), isEmpty);
    expect(await cache.readDrafts('fernhill'), isEmpty);
    expect(await cache.readOutbox('fernhill'), isEmpty);
    expect(await cache.cachedSystemIds(), ['kanzlei']);

    expect((await cache.readSnapshot('kanzlei'))!.conversations.single.title, 'Henrik Voss');
    expect((await cache.readMessages('kanzlei', '1')).single.body, 'From Kanzlei');
    expect(await cache.readDrafts('kanzlei'), {'1': 'Kanzlei draft'});
  });

  test('caps cached messages per conversation to the newest 100', () async {
    final many = [for (var i = 1; i <= 140; i++) _sampleMessage('$i', 'Message $i')];
    await cache.writeMessages('fernhill', '1', many);
    final loaded = await cache.readMessages('fernhill', '1');
    expect(loaded, hasLength(maxCachedMessagesPerConversation));
    expect(loaded.first.id, '41');
    expect(loaded.last.id, '140');
  });

  test('clearing a draft removes its entry', () async {
    await cache.writeDraft('fernhill', '1', 'Hello');
    expect(await cache.readDrafts('fernhill'), {'1': 'Hello'});
    await cache.writeDraft('fernhill', '1', '');
    expect(await cache.readDrafts('fernhill'), isEmpty);
  });

  test('deleteMessages removes the cached thread file from disk', () async {
    await cache.writeMessages('fernhill', '1', [_sampleMessage('10', 'Sensitive note')]);
    expect(await cache.readMessages('fernhill', '1'), hasLength(1));
    expect(await cache.readAllMessages('fernhill'), contains('1'));

    await cache.deleteMessages('fernhill', '1');
    expect(await cache.readMessages('fernhill', '1'), isEmpty);
    expect(await cache.readAllMessages('fernhill'), isEmpty);
  });

  test('writeFile refuses to write to systemTemp when cache root is unavailable and sanitizes unsafe tokens', () async {
    final unavailable = FileChatCacheStore(() async => null);
    await expectLater(
      unavailable.writeFile('fernhill', '55', 'secret.pdf', Uint8List.fromList([1, 2, 3])),
      throwsA(isA<FileSystemException>()),
    );

    final traversalMsg = ChatMessage(
      id: '10',
      conversationId: '..',
      author: const ChatParty(kind: 'account', id: '2', name: 'Jonas'),
      body: 'Safe path',
      attachments: const [],
      mentions: const [],
      clientId: '',
      direction: '',
      delivery: '',
      deliveryError: '',
      createdAt: '2026-12-07T09:00:00.000Z',
      deleted: false,
    );
    await cache.writeMessages('fernhill', '..', [traversalMsg]);
    expect((await cache.readMessages('fernhill', '..')).single.body, 'Safe path');
    final all = await cache.readAllMessages('fernhill');
    expect(all['..']?.single.body, 'Safe path');
  });

  test('a file with a long name keeps its ending on disk', () async {
    final bytes = Uint8List.fromList([1, 2, 3]);
    String nameOf(String path) => File(path).uri.pathSegments.last;
    for (final stem in ['a' * 200, '\u{1F4C4}' * 100]) {
      final path = await cache.writeFile('fernhill', '55', '$stem.pdf', bytes);
      expect(nameOf(path), endsWith('.pdf'), reason: stem);
      expect(nameOf(path).length, '55_'.length + 120, reason: stem);
      expect(await cache.cachedFilePath('fernhill', '55', '$stem.pdf'), path);
      expect(await cache.readFile('fernhill', '55', '$stem.pdf'), bytes);
    }
    // An ending has its limit too, and a name that fits stays as it is
    expect(nameOf(await cache.writeFile('fernhill', '55', 'a.${'x' * 200}', bytes)), '55_a.${'x' * 19}');
    expect(nameOf(await cache.writeFile('fernhill', '55', '${'a' * 116}.pdf', bytes)), '55_${'a' * 116}.pdf');
  });

  test('drafts and outbox survive OS eviction of the cache folder and are still wiped on sign-out', () async {
    final cacheDir = Directory.systemTemp.createTempSync('neopbx-chat-evict-cache-');
    final persistentDir = Directory.systemTemp.createTempSync('neopbx-chat-evict-persist-');
    addTearDown(() {
      if (cacheDir.existsSync()) cacheDir.deleteSync(recursive: true);
      if (persistentDir.existsSync()) persistentDir.deleteSync(recursive: true);
    });

    final splitStore = FileChatCacheStore(() async => cacheDir, persistentRootProvider: () async => persistentDir);
    await splitStore.writeSnapshot(
      'fernhill',
      ChatSystemSnapshot(
        conversations: [_sampleConversation('1', 'Jonas Weber')],
        unread: const ChatUnread(conversations: 1, messages: 1, waiting: 0),
        viewer: const ChatViewer(accountId: '1', username: 'clara', displayName: 'Clara'),
      ),
    );
    await splitStore.writeMessages('fernhill', '1', [_sampleMessage('10', 'Cached thread message')]);
    await splitStore.writeFile('fernhill', '99', 'doc.pdf', Uint8List.fromList([7, 8, 9]));
    await splitStore.writeDraft('fernhill', '1', 'Unsent draft text');
    await splitStore.writeOutbox('fernhill', [
      const OutboxMessage(
        clientId: 'cid-offline',
        conversationId: '1',
        body: 'Queued while offline',
        createdAt: '2026-12-07T09:10:00.000Z',
        status: OutboxStatus.queued,
      ),
    ]);
    await splitStore.writeDraft('kanzlei', '2', 'Other system draft');

    // Simulate the OS purging the entire cache directory while the app is closed.
    cacheDir.deleteSync(recursive: true);
    cacheDir.createSync(recursive: true);

    final reloaded = FileChatCacheStore(() async => cacheDir, persistentRootProvider: () async => persistentDir);
    expect(await reloaded.readSnapshot('fernhill'), isNull);
    expect(await reloaded.readMessages('fernhill', '1'), isEmpty);
    expect(await reloaded.readFile('fernhill', '99', 'doc.pdf'), isNull);

    // Drafts and outbox survived in non-evictable storage.
    expect(await reloaded.readDrafts('fernhill'), {'1': 'Unsent draft text'});
    final outbox = await reloaded.readOutbox('fernhill');
    expect(outbox, hasLength(1));
    expect(outbox.single.body, 'Queued while offline');
    expect((await reloaded.cachedSystemIds()).toSet(), {'fernhill', 'kanzlei'});

    // Sign-out / removal wipes both cache and persistent storage for fernhill only.
    await reloaded.clearSystem('fernhill');
    expect(await reloaded.readDrafts('fernhill'), isEmpty);
    expect(await reloaded.readOutbox('fernhill'), isEmpty);
    expect(await reloaded.cachedSystemIds(), ['kanzlei']);
    expect(await reloaded.readDrafts('kanzlei'), {'2': 'Other system draft'});
  });

  test('PlatformChatPlatform.persistentRoot queries persistentDir on native channel', () async {
    TestWidgetsFlutterBinding.ensureInitialized();
    final methods = <String>[];
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(
      PlatformChatPlatform.channel,
      (call) async {
        methods.add(call.method);
        if (call.method == 'persistentDir') return '/private/no_backup/neopbx_chat';
        return null;
      },
    );
    addTearDown(
      () => TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(
        PlatformChatPlatform.channel,
        null,
      ),
    );
    final dir = await const PlatformChatPlatform().persistentRoot();
    expect(methods, ['persistentDir']);
    expect(dir?.path, '/private/no_backup/neopbx_chat');
  });
}
