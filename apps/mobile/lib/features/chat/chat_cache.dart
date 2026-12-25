import 'dart:convert';
import 'dart:io';
import 'dart:math';
import 'dart:typed_data';

import '../../core/api/generated/neopbx_api.g.dart';
import 'chat_models.dart';

/// Maximum recent messages retained per conversation in the local cache.
const int maxCachedMessagesPerConversation = 100;

/// Per-phone-system local cache for conversations, recent messages, drafts,
/// offline outbox items and downloaded attachments.
///
/// Every method scopes its data to [systemId] so two phone systems can never
/// mix conversations, messages, drafts or files, and sign-out deletes one
/// phone system's cache completely without affecting any other.
abstract interface class ChatCacheStore {
  Future<ChatSystemSnapshot?> readSnapshot(String systemId);
  Future<void> writeSnapshot(String systemId, ChatSystemSnapshot snapshot);

  Future<List<ChatMessage>> readMessages(String systemId, String conversationId);
  Future<void> writeMessages(String systemId, String conversationId, List<ChatMessage> messages);
  Future<void> deleteMessages(String systemId, String conversationId);
  Future<Map<String, List<ChatMessage>>> readAllMessages(String systemId);

  Future<Map<String, String>> readDrafts(String systemId);
  Future<void> writeDraft(String systemId, String conversationId, String text);

  Future<List<OutboxMessage>> readOutbox(String systemId);
  Future<void> writeOutbox(String systemId, List<OutboxMessage> items);

  Future<String?> cachedFilePath(String systemId, String fileId, String fileName);
  Future<Uint8List?> readFile(String systemId, String fileId, String fileName);
  Future<String> writeFile(String systemId, String fileId, String fileName, Uint8List bytes);

  /// Deletes every cached file, draft, outbox item and message of [systemId].
  Future<void> clearSystem(String systemId);

  /// All system ids that currently have cached data stored.
  Future<List<String>> cachedSystemIds();
}

/// File-backed [ChatCacheStore]: atomic JSON files inside one folder per phone
/// system (`<cacheRoot>/<encodedSystemId>/` for re-downloadable snapshots,
/// cached threads and downloaded files, and `<persistentRoot>/<encodedSystemId>/`
/// in non-evictable backup-excluded storage for unsent drafts and outbox items).
///
/// Why files instead of an embedded database:
/// - Zero extra native dependencies (uses `dart:io` directly, AGPL-3.0 clean).
/// - Each phone system owns one directory per root, so sign-out removes all of
///   its cached messages, drafts, outbox items and downloaded files in recursive
///   deletes with no leftover SQLite pages.
/// - Atomic write-to-temp-then-rename keeps snapshots and outbox queues intact
///   if the app is terminated mid-write.
class FileChatCacheStore implements ChatCacheStore {
  FileChatCacheStore(this._rootProvider, {this.persistentRootProvider});

  /// Resolves the OS cache root directory on demand (null when unavailable).
  final Future<Directory?> Function() _rootProvider;

  /// Resolves the non-evictable, backup-excluded root for drafts and outbox.
  final Future<Directory?> Function()? persistentRootProvider;

  Directory? _cachedRoot;
  Directory? _persistentRoot;

  Future<Directory?> _root() async => _cachedRoot ??= await _rootProvider();

  Future<Directory?> _durableRoot() async {
    final existing = _persistentRoot;
    if (existing != null) return existing;
    final resolved = persistentRootProvider != null ? await persistentRootProvider!() : null;
    if (resolved != null) return _persistentRoot = resolved;
    return _root();
  }

  static String encodeSystemDir(String systemId) => base64Url.encode(utf8.encode(systemId)).replaceAll('=', '');

  static String? decodeSystemDir(String folderName) {
    try {
      final padded = folderName.padRight((folderName.length + 3) ~/ 4 * 4, '=');
      return utf8.decode(base64Url.decode(padded));
    } on FormatException {
      return null;
    }
  }

  static String _safeToken(String value) {
    final cleaned = value.replaceAll(RegExp(r'[^A-Za-z0-9._-]'), '_');
    if (cleaned.isEmpty || cleaned == '.' || cleaned == '..') return '_';
    return cleaned.length > 120 ? cleaned.substring(0, 120) : cleaned;
  }

  /// The name of a received file on disk: a long one is shortened in front of
  /// its ending, which stays.
  static String _fileToken(String fileName) {
    final cleaned = fileName.replaceAll(RegExp(r'[^A-Za-z0-9._-]'), '_');
    final dot = cleaned.lastIndexOf('.');
    if (cleaned.length <= 120 || dot < 0) return _safeToken(cleaned);
    final ending = cleaned.substring(dot, min(cleaned.length, dot + 20));
    return cleaned.substring(0, min(dot, 120 - ending.length)) + ending;
  }

  static String _fileKey(String fileId, String fileName) => '${_safeToken(fileId)}_${_fileToken(fileName)}';

  Future<Directory?> _systemDir(String systemId, {bool create = false}) async {
    final root = await _root();
    if (root == null || systemId.isEmpty) return null;
    final dir = Directory('${root.path}${Platform.pathSeparator}${encodeSystemDir(systemId)}');
    if (create) await dir.create(recursive: true);
    return dir;
  }

  Future<Directory?> _durableSystemDir(String systemId, {bool create = false}) async {
    final root = await _durableRoot();
    if (root == null || systemId.isEmpty) return null;
    final dir = Directory('${root.path}${Platform.pathSeparator}${encodeSystemDir(systemId)}');
    if (create) await dir.create(recursive: true);
    return dir;
  }

  Future<void> _deleteLegacyCacheFile(String systemId, String fileName) async {
    final cacheDir = await _systemDir(systemId);
    final durableDir = await _durableSystemDir(systemId);
    if (cacheDir == null || durableDir == null || cacheDir.path == durableDir.path) return;
    try {
      await File('${cacheDir.path}${Platform.pathSeparator}$fileName').delete();
    } on FileSystemException {
      // Legacy file absent.
    }
  }

  Future<Object?> _readJson(File file) async {
    try {
      final raw = await file.readAsString();
      if (raw.isEmpty) return null;
      return jsonDecode(raw);
    } on FileSystemException {
      return null;
    } on FormatException {
      return null;
    }
  }

  Future<void> _writeJsonAtomic(File target, Object? data) async {
    await target.parent.create(recursive: true);
    final tmp = File('${target.path}.${DateTime.now().microsecondsSinceEpoch}.tmp');
    await tmp.writeAsString(jsonEncode(data), flush: true);
    try {
      await tmp.rename(target.path);
    } on FileSystemException {
      // Windows refuses rename over an existing target when a handle lingers.
      await target.writeAsString(jsonEncode(data), flush: true);
      try {
        await tmp.delete();
      } on FileSystemException {
        // Best-effort cleanup of temp file.
      }
    }
  }

  @override
  Future<ChatSystemSnapshot?> readSnapshot(String systemId) async {
    final dir = await _systemDir(systemId);
    if (dir == null) return null;
    final raw = await _readJson(File('${dir.path}${Platform.pathSeparator}snapshot.json'));
    if (raw is! Map<String, Object?>) return null;
    try {
      return ChatSystemSnapshot.fromJson(raw);
    } on Object {
      return null;
    }
  }

  @override
  Future<void> writeSnapshot(String systemId, ChatSystemSnapshot snapshot) async {
    final dir = await _systemDir(systemId, create: true);
    if (dir == null) return;
    await _writeJsonAtomic(File('${dir.path}${Platform.pathSeparator}snapshot.json'), snapshot.toJson());
  }

  @override
  Future<List<ChatMessage>> readMessages(String systemId, String conversationId) async {
    final dir = await _systemDir(systemId);
    if (dir == null) return const [];
    final file = File(
      '${dir.path}${Platform.pathSeparator}threads${Platform.pathSeparator}${_safeToken(conversationId)}.json',
    );
    final raw = await _readJson(file);
    if (raw is! List<Object?>) return const [];
    try {
      return [
        for (final item in raw)
          if (item is Map<String, Object?>) ChatMessage.fromJson(item),
      ];
    } on Object {
      return const [];
    }
  }

  @override
  Future<void> writeMessages(String systemId, String conversationId, List<ChatMessage> messages) async {
    final dir = await _systemDir(systemId, create: true);
    if (dir == null) return;
    final trimmed = messages.length > maxCachedMessagesPerConversation
        ? messages.sublist(messages.length - maxCachedMessagesPerConversation)
        : messages;
    final file = File(
      '${dir.path}${Platform.pathSeparator}threads${Platform.pathSeparator}${_safeToken(conversationId)}.json',
    );
    await _writeJsonAtomic(file, [for (final m in trimmed) m.toJson()]);
  }

  @override
  Future<Map<String, List<ChatMessage>>> readAllMessages(String systemId) async {
    final dir = await _systemDir(systemId);
    if (dir == null) return const {};
    final threadsDir = Directory('${dir.path}${Platform.pathSeparator}threads');
    final out = <String, List<ChatMessage>>{};
    try {
      await for (final entity in threadsDir.list()) {
        if (entity is! File || !entity.path.endsWith('.json')) continue;
        final name = entity.uri.pathSegments.last;
        final convId = name.substring(0, name.length - 5);
        final raw = await _readJson(entity);
        if (raw is List<Object?>) {
          try {
            final parsed = [
              for (final item in raw)
                if (item is Map<String, Object?>) ChatMessage.fromJson(item),
            ];
            final key = (parsed.isNotEmpty && parsed.first.conversationId.isNotEmpty)
                ? parsed.first.conversationId
                : convId;
            out[key] = parsed;
          } on Object {
            // Skip malformed cached thread.
          }
        }
      }
    } on FileSystemException {
      return const {};
    }
    return out;
  }

  @override
  Future<Map<String, String>> readDrafts(String systemId) async {
    final dir = await _durableSystemDir(systemId);
    Object? raw = dir == null ? null : await _readJson(File('${dir.path}${Platform.pathSeparator}drafts.json'));
    if (raw == null) {
      final legacyDir = await _systemDir(systemId);
      if (legacyDir != null && legacyDir.path != dir?.path) {
        raw = await _readJson(File('${legacyDir.path}${Platform.pathSeparator}drafts.json'));
      }
    }
    if (raw is! Map<String, Object?>) return const {};
    return {
      for (final e in raw.entries)
        if (e.value is String && (e.value! as String).isNotEmpty) e.key: e.value! as String,
    };
  }

  @override
  Future<void> writeDraft(String systemId, String conversationId, String text) async {
    final dir = await _durableSystemDir(systemId, create: true);
    if (dir == null) return;
    final drafts = Map<String, String>.of(await readDrafts(systemId));
    if (text.isEmpty) {
      drafts.remove(conversationId);
    } else {
      drafts[conversationId] = text;
    }
    await _writeJsonAtomic(File('${dir.path}${Platform.pathSeparator}drafts.json'), drafts);
    await _deleteLegacyCacheFile(systemId, 'drafts.json');
  }

  @override
  Future<List<OutboxMessage>> readOutbox(String systemId) async {
    final dir = await _durableSystemDir(systemId);
    Object? raw = dir == null ? null : await _readJson(File('${dir.path}${Platform.pathSeparator}outbox.json'));
    if (raw == null) {
      final legacyDir = await _systemDir(systemId);
      if (legacyDir != null && legacyDir.path != dir?.path) {
        raw = await _readJson(File('${legacyDir.path}${Platform.pathSeparator}outbox.json'));
      }
    }
    if (raw is! List<Object?>) return const [];
    try {
      return [
        for (final item in raw)
          if (item is Map<String, Object?>) OutboxMessage.fromJson(item),
      ];
    } on Object {
      return const [];
    }
  }

  @override
  Future<void> writeOutbox(String systemId, List<OutboxMessage> items) async {
    final dir = await _durableSystemDir(systemId, create: true);
    if (dir == null) return;
    await _writeJsonAtomic(File('${dir.path}${Platform.pathSeparator}outbox.json'), [
      for (final i in items) i.toJson(),
    ]);
    await _deleteLegacyCacheFile(systemId, 'outbox.json');
  }

  @override
  Future<void> deleteMessages(String systemId, String conversationId) async {
    final dir = await _systemDir(systemId);
    if (dir == null) return;
    final file = File(
      '${dir.path}${Platform.pathSeparator}threads${Platform.pathSeparator}${_safeToken(conversationId)}.json',
    );
    try {
      await file.delete();
    } on FileSystemException {
      // Already absent.
    }
  }

  @override
  Future<String?> cachedFilePath(String systemId, String fileId, String fileName) async {
    final dir = await _systemDir(systemId);
    if (dir == null) return null;
    final path = '${dir.path}${Platform.pathSeparator}files${Platform.pathSeparator}${_fileKey(fileId, fileName)}';
    try {
      final length = await File(path).length();
      return length >= 0 ? path : null;
    } on FileSystemException {
      return null;
    }
  }

  @override
  Future<Uint8List?> readFile(String systemId, String fileId, String fileName) async {
    final path = await cachedFilePath(systemId, fileId, fileName);
    if (path == null) return null;
    try {
      return await File(path).readAsBytes();
    } on FileSystemException {
      return null;
    }
  }

  @override
  Future<String> writeFile(String systemId, String fileId, String fileName, Uint8List bytes) async {
    final dir = await _systemDir(systemId, create: true);
    if (dir == null) {
      throw const FileSystemException('Chat cache directory unavailable');
    }
    final file = File(
      '${dir.path}${Platform.pathSeparator}files${Platform.pathSeparator}${_fileKey(fileId, fileName)}',
    );
    await file.parent.create(recursive: true);
    await file.writeAsBytes(bytes, flush: true);
    return file.path;
  }

  @override
  Future<void> clearSystem(String systemId) async {
    final dirs = <String, Directory>{};
    final cacheDir = await _systemDir(systemId);
    if (cacheDir != null) dirs[cacheDir.path] = cacheDir;
    final durableDir = await _durableSystemDir(systemId);
    if (durableDir != null) dirs[durableDir.path] = durableDir;
    for (final dir in dirs.values) {
      try {
        await dir.delete(recursive: true);
      } on FileSystemException {
        // Directory already absent.
      }
    }
  }

  @override
  Future<List<String>> cachedSystemIds() async {
    final roots = <String, Directory>{};
    final cacheRoot = await _root();
    if (cacheRoot != null) roots[cacheRoot.path] = cacheRoot;
    final durableRoot = await _durableRoot();
    if (durableRoot != null) roots[durableRoot.path] = durableRoot;
    final ids = <String>{};
    for (final root in roots.values) {
      try {
        await for (final entity in root.list()) {
          if (entity is! Directory) continue;
          final name = entity.uri.pathSegments.where((s) => s.isNotEmpty).last;
          final decoded = decodeSystemDir(name);
          if (decoded != null && decoded.isNotEmpty) ids.add(decoded);
        }
      } on FileSystemException {
        // Root absent or unreadable; continue checking the other root.
      }
    }
    return ids.toList();
  }
}

/// In-memory [ChatCacheStore] for widget tests and isolated unit tests.
class MemoryChatCacheStore implements ChatCacheStore {
  final _snapshots = <String, ChatSystemSnapshot>{};
  final _messages = <String, Map<String, List<ChatMessage>>>{};
  final _drafts = <String, Map<String, String>>{};
  final _outbox = <String, List<OutboxMessage>>{};
  final _files = <String, Map<String, String>>{};
  final _fileBytes = <String, Map<String, Uint8List>>{};

  @override
  Future<ChatSystemSnapshot?> readSnapshot(String systemId) async => _snapshots[systemId];

  @override
  Future<void> writeSnapshot(String systemId, ChatSystemSnapshot snapshot) async {
    _snapshots[systemId] = snapshot;
  }

  @override
  Future<List<ChatMessage>> readMessages(String systemId, String conversationId) async =>
      List.unmodifiable(_messages[systemId]?[conversationId] ?? const []);

  @override
  Future<void> writeMessages(String systemId, String conversationId, List<ChatMessage> messages) async {
    final trimmed = messages.length > maxCachedMessagesPerConversation
        ? messages.sublist(messages.length - maxCachedMessagesPerConversation)
        : messages;
    (_messages[systemId] ??= {})[conversationId] = List.unmodifiable(trimmed);
  }

  @override
  Future<void> deleteMessages(String systemId, String conversationId) async {
    _messages[systemId]?.remove(conversationId);
  }

  @override
  Future<Map<String, List<ChatMessage>>> readAllMessages(String systemId) async =>
      Map.unmodifiable(_messages[systemId] ?? const {});

  @override
  Future<Map<String, String>> readDrafts(String systemId) async => Map.unmodifiable(_drafts[systemId] ?? const {});

  @override
  Future<void> writeDraft(String systemId, String conversationId, String text) async {
    final map = _drafts[systemId] ??= {};
    if (text.isEmpty) {
      map.remove(conversationId);
    } else {
      map[conversationId] = text;
    }
  }

  @override
  Future<List<OutboxMessage>> readOutbox(String systemId) async => List.unmodifiable(_outbox[systemId] ?? const []);

  @override
  Future<void> writeOutbox(String systemId, List<OutboxMessage> items) async {
    _outbox[systemId] = List.unmodifiable(items);
  }

  @override
  Future<String?> cachedFilePath(String systemId, String fileId, String fileName) async =>
      _files[systemId]?['$fileId/$fileName'];

  @override
  Future<Uint8List?> readFile(String systemId, String fileId, String fileName) async =>
      _fileBytes[systemId]?['$fileId/$fileName'];

  @override
  Future<String> writeFile(String systemId, String fileId, String fileName, Uint8List bytes) async {
    final path = 'memory://$systemId/$fileId/$fileName';
    (_files[systemId] ??= {})['$fileId/$fileName'] = path;
    (_fileBytes[systemId] ??= {})['$fileId/$fileName'] = Uint8List.fromList(bytes);
    return path;
  }

  @override
  Future<void> clearSystem(String systemId) async {
    _snapshots.remove(systemId);
    _messages.remove(systemId);
    _drafts.remove(systemId);
    _outbox.remove(systemId);
    _files.remove(systemId);
    _fileBytes.remove(systemId);
  }

  @override
  Future<List<String>> cachedSystemIds() async =>
      {..._snapshots.keys, ..._messages.keys, ..._drafts.keys, ..._outbox.keys, ..._files.keys}.toList();
}
