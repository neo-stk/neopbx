import 'dart:io';
import 'dart:typed_data';

import 'package:file_selector/file_selector.dart' as fs;
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/platform/desktop_platform.dart';
import '../chat/chat_platform.dart';
import '../chat/chat_providers.dart';
import 'fax_models.dart';

/// Files in and out of the fax feature: PDFs and pictures to send, the PDF
/// of a fax to share or keep. On a phone through the app's own file and
/// photo pickers (the chat's platform channel), on a computer through the
/// system's file dialogs.
abstract interface class FaxFilePlatform {
  /// PDFs and pictures from the files; empty when the person cancels.
  Future<List<FaxDocument>> pickFiles();

  /// A picture from the photos (phone only).
  Future<List<FaxDocument>> pickPhotos();

  /// Hands the PDF to the system's share sheet.
  Future<bool> sharePdf(String name, Uint8List bytes);

  /// Saves the PDF where the person chooses.
  Future<bool> savePdf(String name, Uint8List bytes);

  /// Removes the copies the app made to hand a PDF on (at sign-out).
  Future<void> clear();
}

final faxFilePlatformProvider = Provider<FaxFilePlatform>(
  (ref) => isDesktopPlatform ? const DesktopFaxFiles() : PhoneFaxFiles(ref.watch(chatPlatformProvider)),
);

/// The types the server reads (docs/fax.md, "Sending").
const faxFileExtensions = ['pdf', 'png', 'jpg', 'jpeg', 'gif', 'webp', 'bmp', 'tif', 'tiff'];

String faxMediaType(String name) {
  final ext = name.split('.').last.toLowerCase();
  return switch (ext) {
    'pdf' => 'application/pdf',
    'png' => 'image/png',
    'jpg' || 'jpeg' => 'image/jpeg',
    'gif' => 'image/gif',
    'webp' => 'image/webp',
    'bmp' => 'image/bmp',
    'tif' || 'tiff' => 'image/tiff',
    _ => 'application/octet-stream',
  };
}

class PhoneFaxFiles implements FaxFilePlatform {
  const PhoneFaxFiles(this._chat);

  final ChatPlatform _chat;

  Future<FaxDocument?> _read(String path, String name, String mediaType) async {
    if (path.isEmpty) return null;
    try {
      final bytes = await File(path).readAsBytes();
      return FaxDocument(name: name, bytes: bytes, mediaType: mediaType);
    } finally {
      await _chat.deleteTemporaryFile(path);
    }
  }

  @override
  Future<List<FaxDocument>> pickFiles() async {
    final picked = await _chat.pickFiles(allowedExtensions: faxFileExtensions);
    return [
      for (final p in picked) ?await _read(p.path, p.name, p.mimeType.isEmpty ? faxMediaType(p.name) : p.mimeType),
    ];
  }

  @override
  Future<List<FaxDocument>> pickPhotos() async {
    final p = await _chat.pickPhoto();
    if (p == null) return const [];
    return [?await _read(p.path, p.name, p.mimeType)];
  }

  Future<Directory?> _dir() async {
    final root = await _chat.cacheRoot();
    return root == null ? null : Directory('${root.path}/fax');
  }

  /// The PDF in the app's own cache, for the share sheet or the save
  /// dialog. Only the latest stays: the one before goes first.
  Future<String?> _temp(String name, Uint8List bytes) async {
    final dir = await _dir();
    if (dir == null) return null;
    await clear();
    await dir.create(recursive: true);
    final file = File('${dir.path}/$name');
    await file.writeAsBytes(bytes, flush: true);
    return file.path;
  }

  @override
  Future<bool> sharePdf(String name, Uint8List bytes) async {
    final path = await _temp(name, bytes);
    if (path == null) return false;
    return _chat.shareFile(path, mimeType: 'application/pdf', fileName: name);
  }

  @override
  Future<bool> savePdf(String name, Uint8List bytes) async {
    final path = await _temp(name, bytes);
    if (path == null) return false;
    return _chat.saveFile(path, mimeType: 'application/pdf', fileName: name);
  }

  @override
  Future<void> clear() async {
    final dir = await _dir();
    if (dir == null) return;
    try {
      await dir.delete(recursive: true);
    } on FileSystemException {
      // Not there.
    }
  }
}

class DesktopFaxFiles implements FaxFilePlatform {
  const DesktopFaxFiles();

  static const _group = fs.XTypeGroup(label: 'PDF', extensions: faxFileExtensions);

  @override
  Future<List<FaxDocument>> pickFiles() async {
    final files = await fs.openFiles(acceptedTypeGroups: const [_group]);
    return [
      for (final f in files) FaxDocument(name: f.name, bytes: await f.readAsBytes(), mediaType: faxMediaType(f.name)),
    ];
  }

  @override
  Future<List<FaxDocument>> pickPhotos() => pickFiles();

  @override
  Future<bool> sharePdf(String name, Uint8List bytes) => savePdf(name, bytes);

  @override
  Future<bool> savePdf(String name, Uint8List bytes) async {
    final where = await fs.getSaveLocation(
      suggestedName: name,
      acceptedTypeGroups: const [
        fs.XTypeGroup(label: 'PDF', extensions: ['pdf']),
      ],
    );
    if (where == null) return false;
    await File(where.path).writeAsBytes(bytes, flush: true);
    return true;
  }

  @override
  Future<void> clear() async {}
}

/// Files for tests: what the next pick answers, what was shared or saved.
class FakeFaxFiles implements FaxFilePlatform {
  List<FaxDocument> nextFiles = const [];
  List<FaxDocument> nextPhotos = const [];
  final shared = <String>[];
  final saved = <String>[];
  int cleared = 0;

  @override
  Future<List<FaxDocument>> pickFiles() async => nextFiles;

  @override
  Future<List<FaxDocument>> pickPhotos() async => nextPhotos;

  @override
  Future<bool> sharePdf(String name, Uint8List bytes) async {
    shared.add(name);
    return true;
  }

  @override
  Future<bool> savePdf(String name, Uint8List bytes) async {
    saved.add(name);
    return true;
  }

  @override
  Future<void> clear() async => cleared++;
}
