import 'dart:io';

import 'package:flutter/services.dart';

import 'chat_logic.dart';
import 'chat_models.dart';

/// Platform capabilities chat needs: opening links in the system browser,
/// picking files and photos, taking a photo, opening or saving received files
/// and locating the app's private cache folder.
///
/// Production code uses [PlatformChatPlatform] over
/// `org.neopbx.app/chat_platform`; tests override `chatPlatformProvider` with
/// [FakeChatPlatform].
abstract interface class ChatPlatform {
  /// Opens [url] (`http` or `https` only) in the system browser.
  Future<bool> openUrl(Uri url);

  /// Lets the person choose one or more files from the phone.
  Future<List<ChatPickedFile>> pickFiles({List<String> allowedExtensions = const []});

  /// Lets the person choose one photo from the phone; throws [PlatformException]
  /// with code `photo_unsupported` when metadata cannot be removed safely.
  Future<ChatPickedFile?> pickPhoto();

  /// Takes a photo with the phone's camera; throws [PlatformException] with
  /// code `camera_unavailable` when no camera exists or `photo_unsupported`
  /// when metadata cannot be removed safely.
  Future<ChatPickedFile?> takePhoto();

  /// Opens a downloaded file through the system viewer / share sheet.
  Future<bool> openFile(String localPath, {required String mimeType, required String fileName});

  /// Saves a downloaded file through the system (document creator on Android,
  /// share/Files sheet on iOS).
  Future<bool> saveFile(String localPath, {required String mimeType, required String fileName});

  /// Hands a file in the app's cache to the system's share sheet: the apps
  /// that send it on (mail, messengers, files), not a viewer.
  Future<bool> shareFile(String localPath, {required String mimeType, required String fileName});

  /// Removes one temporary picked or captured file once uploaded or discarded.
  Future<void> deleteTemporaryFile(String localPath);

  /// Removes all temporary picked or captured files (for example on sign-out).
  Future<void> clearTemporaryFiles();

  /// Returns the private directory where re-downloadable per-system chat caches live.
  Future<Directory?> cacheRoot();

  /// Returns non-evictable private storage excluded from device backups for
  /// unsent chat drafts and outbox messages.
  Future<Directory?> persistentRoot();
}

/// [ChatPlatform] backed by the native channel `org.neopbx.app/chat_platform`
/// (`ios/Runner/AppDelegate.swift`, `android/.../ChatPlatform.kt`).
class PlatformChatPlatform implements ChatPlatform {
  const PlatformChatPlatform();

  static const channel = MethodChannel('org.neopbx.app/chat_platform');

  @override
  Future<bool> openUrl(Uri url) async {
    if (!isAllowedExternalUrl(url)) return false;
    try {
      final ok = await channel.invokeMethod<bool>('openUrl', {'url': url.toString()});
      return ok ?? false;
    } on MissingPluginException {
      return false;
    } on PlatformException {
      return false;
    }
  }

  @override
  Future<List<ChatPickedFile>> pickFiles({List<String> allowedExtensions = const []}) async {
    try {
      final raw = await channel.invokeListMethod<Object?>('pickFiles', {'extensions': allowedExtensions});
      if (raw == null) return const [];
      return [
        for (final entry in raw)
          if (entry is Map) _parseFile(entry),
      ];
    } on MissingPluginException {
      return const [];
    }
  }

  @override
  Future<ChatPickedFile?> pickPhoto() async {
    try {
      final raw = await channel.invokeMapMethod<Object?, Object?>('pickPhoto');
      return raw == null ? null : _parseFile(raw, stripMetadata: true);
    } on MissingPluginException {
      return null;
    }
  }

  @override
  Future<ChatPickedFile?> takePhoto() async {
    try {
      final raw = await channel.invokeMapMethod<Object?, Object?>('takePhoto');
      return raw == null ? null : _parseFile(raw, stripMetadata: true);
    } on MissingPluginException {
      throw PlatformException(code: 'camera_unavailable');
    }
  }

  @override
  Future<bool> openFile(String localPath, {required String mimeType, required String fileName}) async {
    if (!isSafeToOpenAttachment(fileName: fileName, mimeType: mimeType, path: localPath)) return false;
    try {
      final ok = await channel.invokeMethod<bool>('openFile', {
        'path': localPath,
        'mimeType': mimeType,
        'fileName': fileName,
      });
      return ok ?? false;
    } on MissingPluginException {
      return false;
    } on PlatformException {
      return false;
    }
  }

  @override
  Future<void> deleteTemporaryFile(String localPath) async {
    if (localPath.isEmpty) return;
    try {
      await channel.invokeMethod<void>('deleteTempFile', {'path': localPath});
    } on MissingPluginException {
      // No native side.
    } on PlatformException {
      // Best-effort cleanup.
    }
  }

  @override
  Future<void> clearTemporaryFiles() async {
    try {
      await channel.invokeMethod<void>('clearTempFiles');
    } on MissingPluginException {
      // No native side.
    } on PlatformException {
      // Best-effort cleanup.
    }
  }

  @override
  Future<bool> saveFile(String localPath, {required String mimeType, required String fileName}) async {
    try {
      final ok = await channel.invokeMethod<bool>('saveFile', {
        'path': localPath,
        'mimeType': mimeType,
        'fileName': fileName,
      });
      return ok ?? false;
    } on MissingPluginException {
      return false;
    } on PlatformException {
      return false;
    }
  }

  @override
  Future<bool> shareFile(String localPath, {required String mimeType, required String fileName}) async {
    try {
      final ok = await channel.invokeMethod<bool>('shareFile', {
        'path': localPath,
        'mimeType': mimeType,
        'fileName': fileName,
      });
      return ok ?? false;
    } on MissingPluginException {
      return false;
    } on PlatformException {
      return false;
    }
  }

  @override
  Future<Directory?> cacheRoot() async {
    try {
      final path = await channel.invokeMethod<String>('cacheDir');
      if (path == null || path.isEmpty) return null;
      return Directory(path);
    } on MissingPluginException {
      return null;
    } on PlatformException {
      return null;
    }
  }

  @override
  Future<Directory?> persistentRoot() async {
    try {
      final path = await channel.invokeMethod<String>('persistentDir');
      if (path == null || path.isEmpty) return null;
      return Directory(path);
    } on MissingPluginException {
      return null;
    } on PlatformException {
      return null;
    }
  }

  static ChatPickedFile _parseFile(Map<Object?, Object?> map, {bool stripMetadata = false}) => ChatPickedFile(
    path: map['path'] as String? ?? '',
    name: map['name'] as String? ?? 'file',
    mimeType: map['mimeType'] as String? ?? 'application/octet-stream',
    sizeBytes: (map['sizeBytes'] as num?)?.toInt() ?? 0,
    stripMetadata: stripMetadata,
  );
}

/// Configurable fake [ChatPlatform] for widget and unit tests.
class FakeChatPlatform implements ChatPlatform {
  FakeChatPlatform({
    this.nextPickedFiles = const [],
    this.nextPhoto,
    this.nextCameraPhoto,
    this.cameraUnavailable = false,
    this.cameraDenied,
    this.photoUnsupported = false,
    this.openUrlResult = true,
    this.openFileResult = true,
    this.saveFileResult = true,
    this.directory,
    this.persistentDirectory,
  });

  List<ChatPickedFile> nextPickedFiles;
  ChatPickedFile? nextPhoto;
  ChatPickedFile? nextCameraPhoto;
  bool cameraUnavailable;

  /// Android's camera permission refused: 'once' or 'for_good'
  String? cameraDenied;
  bool photoUnsupported;
  bool openUrlResult;
  bool openFileResult;
  bool saveFileResult;
  Directory? directory;
  Directory? persistentDirectory;

  final openedUrls = <Uri>[];
  final openedFiles = <(String, String, String)>[];
  final savedFiles = <(String, String, String)>[];
  final sharedFiles = <(String, String, String)>[];
  final deletedTempPaths = <String>[];
  int clearedTempFilesCount = 0;

  @override
  Future<bool> openUrl(Uri url) async {
    if (!isAllowedExternalUrl(url)) return false;
    openedUrls.add(url);
    return openUrlResult;
  }

  @override
  Future<List<ChatPickedFile>> pickFiles({List<String> allowedExtensions = const []}) async => nextPickedFiles;

  @override
  Future<ChatPickedFile?> pickPhoto() async {
    if (photoUnsupported) {
      throw PlatformException(code: 'photo_unsupported');
    }
    return nextPhoto;
  }

  @override
  Future<ChatPickedFile?> takePhoto() async {
    if (cameraUnavailable) {
      throw PlatformException(code: 'camera_unavailable');
    }
    if (cameraDenied != null) {
      throw PlatformException(code: 'camera_denied', details: cameraDenied);
    }
    if (photoUnsupported) {
      throw PlatformException(code: 'photo_unsupported');
    }
    return nextCameraPhoto;
  }

  @override
  Future<bool> openFile(String localPath, {required String mimeType, required String fileName}) async {
    if (!isSafeToOpenAttachment(fileName: fileName, mimeType: mimeType, path: localPath)) return false;
    openedFiles.add((localPath, mimeType, fileName));
    return openFileResult;
  }

  @override
  Future<bool> saveFile(String localPath, {required String mimeType, required String fileName}) async {
    savedFiles.add((localPath, mimeType, fileName));
    return saveFileResult;
  }

  @override
  Future<bool> shareFile(String localPath, {required String mimeType, required String fileName}) async {
    sharedFiles.add((localPath, mimeType, fileName));
    return openFileResult;
  }

  @override
  Future<void> deleteTemporaryFile(String localPath) async {
    if (localPath.isNotEmpty) deletedTempPaths.add(localPath);
  }

  @override
  Future<void> clearTemporaryFiles() async {
    clearedTempFilesCount++;
  }

  @override
  Future<Directory?> cacheRoot() async => directory;

  @override
  Future<Directory?> persistentRoot() async => persistentDirectory ?? directory;
}
