import 'dart:io';

import 'package:file_selector/file_selector.dart';
import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart';

import '../../core/platform/desktop_platform.dart';
import '../../core/platform/windows_open.dart';
import 'chat_logic.dart';
import 'chat_models.dart';
import 'chat_platform.dart';

/// [ChatPlatform] on a computer. The phone app's channel has no desktop side,
/// so chat's files go through the computer's own dialogs and programs:
///
/// - Its cache and drafts are folders in the app's own data folder.
/// - A received file is marked as downloaded from the internet before the
///   system's program opens it (#2172), as a browser marks what it downloads:
///   Windows' Zone.Identifier stream (zone 3, the internet) and macOS'
///   quarantine attribute. Linux has no such mark. Documents and pictures
///   open, everything else can only be saved ([isSafeToOpenAttachment]).
/// - Files to send are picked with the system's file dialog and stay where
///   they are: nothing deletes the person's own file after it was sent.
/// - There is no camera and no photo picker that removes a photo's details;
///   a photo goes as a file.
class DesktopChatPlatform implements ChatPlatform {
  DesktopChatPlatform({
    ProgramRunner? run,
    this.platform,
    this.directory,
    Future<List<XFile>> Function(List<String> extensions)? pickFiles,
    Future<String?> Function(String suggestedName)? saveLocation,
    this.openOnWindows = windowsOpen,
  }) : _run = run ?? runProgram,
       _pick = pickFiles ?? _openFiles,
       _saveLocation = saveLocation ?? ((name) async => (await getSaveLocation(suggestedName: name))?.path);

  /// The computer's system; the running one when null.
  final TargetPlatform? platform;

  /// The app's data folder; the computer's when null.
  final String? directory;
  final ProgramRunner _run;

  /// Opens a link or a file on Windows.
  final TargetOpener openOnWindows;
  final Future<List<XFile>> Function(List<String> extensions) _pick;

  /// The system's file dialog, showing the types the phone system takes.
  static Future<List<XFile>> _openFiles(List<String> extensions) => openFiles(
    acceptedTypeGroups: [if (extensions.isNotEmpty) XTypeGroup(label: 'NeoPBX', extensions: extensions)],
  );
  final Future<String?> Function(String suggestedName) _saveLocation;

  TargetPlatform get _system => platform ?? defaultTargetPlatform;

  Directory? _folder(String name) {
    final base = directory ?? desktopAppDirectory(platform: platform);
    if (base == null) return null;
    final dir = Directory('$base${Platform.pathSeparator}$name');
    dir.createSync(recursive: true);
    return dir;
  }

  @override
  Future<Directory?> cacheRoot() async => _folder('chat-cache');

  @override
  Future<Directory?> persistentRoot() async => _folder('chat-data');

  @override
  Future<bool> openUrl(Uri url) async {
    if (!isAllowedExternalUrl(url)) return false;
    return openInSystemBrowser(url, run: _run, platform: platform, openOnWindows: openOnWindows);
  }

  @override
  Future<bool> openFile(String localPath, {required String mimeType, required String fileName}) async {
    if (!isSafeToOpenAttachment(fileName: fileName, mimeType: mimeType, path: localPath, platform: _system)) {
      return false;
    }
    if (!File(localPath).existsSync()) return false;
    // Opened only once it carries the mark: the system's program then treats it as a download
    if (!await markDownloaded(localPath)) return false;
    try {
      if (_system == TargetPlatform.windows) return await openOnWindows(localPath);
      final r = switch (_system) {
        TargetPlatform.macOS => await _run('open', [localPath]),
        TargetPlatform.linux => await _run('xdg-open', [localPath]),
        _ => (exitCode: 1, stdout: ''),
      };
      return r.exitCode == 0;
    } on Object {
      return false;
    }
  }

  /// Marks [path] as a file downloaded from the internet; false when the mark could not be set.
  @visibleForTesting
  Future<bool> markDownloaded(String path) async {
    try {
      switch (_system) {
        case TargetPlatform.windows:
          // The stream a browser writes: zone 3 is the internet
          File('$path:Zone.Identifier').writeAsStringSync('[ZoneTransfer]\r\nZoneId=3\r\n', flush: true);
          return true;
        case TargetPlatform.macOS:
          final now = (DateTime.now().millisecondsSinceEpoch ~/ 1000).toRadixString(16).padLeft(8, '0');
          final r = await _run('xattr', ['-w', 'com.apple.quarantine', '0081;$now;NeoPBX;', path]);
          return r.exitCode == 0;
        default:
          return true;
      }
    } on Object {
      return false;
    }
  }

  @override
  Future<bool> saveFile(String localPath, {required String mimeType, required String fileName}) async {
    try {
      final target = await _saveLocation(fileName);
      if (target == null) return false;
      await File(localPath).copy(target);
      return await markDownloaded(target);
    } on Object {
      return false;
    }
  }

  /// A computer has no share sheet: the file is saved where the person picks.
  @override
  Future<bool> shareFile(String localPath, {required String mimeType, required String fileName}) =>
      saveFile(localPath, mimeType: mimeType, fileName: fileName);

  @override
  Future<List<ChatPickedFile>> pickFiles({List<String> allowedExtensions = const []}) async {
    // The phone system names them with their dot (".pdf"); the dialog wants them without
    final extensions = [
      for (final e in allowedExtensions)
        if (e.replaceFirst(RegExp(r'^\.+'), '').toLowerCase() case final bare when bare.isNotEmpty) bare,
    ];
    final files = await _pick(extensions);
    final picked = <ChatPickedFile>[];
    for (final f in files) {
      final name = f.name;
      if (extensions.isNotEmpty && !extensions.any((e) => name.toLowerCase().endsWith('.$e'))) continue;
      picked.add(
        ChatPickedFile(path: f.path, name: name, mimeType: f.mimeType ?? _mimeOf(name), sizeBytes: await f.length()),
      );
    }
    return picked;
  }

  /// No picker here removes a photo's details: a photo is attached as a file.
  @override
  Future<ChatPickedFile?> pickPhoto() async => throw PlatformException(code: 'photo_unsupported');

  @override
  Future<ChatPickedFile?> takePhoto() async => throw PlatformException(code: 'camera_unavailable');

  /// Picked files are the person's own: never deleted.
  @override
  Future<void> deleteTemporaryFile(String localPath) async {}

  @override
  Future<void> clearTemporaryFiles() async {}
}

/// The usual files' types by their extension; the rest go as plain data.
String _mimeOf(String name) {
  final dot = name.lastIndexOf('.');
  final ext = dot < 0 ? '' : name.substring(dot + 1).toLowerCase();
  return const {
        'pdf': 'application/pdf',
        'png': 'image/png',
        'jpg': 'image/jpeg',
        'jpeg': 'image/jpeg',
        'gif': 'image/gif',
        'webp': 'image/webp',
        'heic': 'image/heic',
        'tif': 'image/tiff',
        'tiff': 'image/tiff',
        'txt': 'text/plain',
        'csv': 'text/csv',
        'mp3': 'audio/mpeg',
        'wav': 'audio/wav',
        'mp4': 'video/mp4',
        'zip': 'application/zip',
        'doc': 'application/msword',
        'docx': 'application/vnd.openxmlformats-officedocument.wordprocessingml.document',
        'xls': 'application/vnd.ms-excel',
        'xlsx': 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet',
        'ppt': 'application/vnd.ms-powerpoint',
        'pptx': 'application/vnd.openxmlformats-officedocument.presentationml.presentation',
        'odt': 'application/vnd.oasis.opendocument.text',
        'ods': 'application/vnd.oasis.opendocument.spreadsheet',
      }[ext] ??
      'application/octet-stream';
}
