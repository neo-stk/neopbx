import 'dart:io';

import 'package:file_selector/file_selector.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/features/chat/desktop_chat_platform.dart';

void main() {
  late Directory dir;
  late List<List<String>> ran;
  int answer = 0;

  setUp(() {
    dir = Directory.systemTemp.createTempSync('neopbx-chat-desktop');
    ran = [];
    answer = 0;
  });
  tearDown(() => dir.deleteSync(recursive: true));

  Future<({int exitCode, String stdout})> run(String exe, List<String> args) async {
    ran.add([exe, ...args]);
    return (exitCode: exe == 'xattr' ? answer : 0, stdout: '');
  }

  Future<bool> openOnWindows(String target) async {
    ran.add(['Windows', target]);
    return true;
  }

  File received(String name) => File('${dir.path}/$name')..writeAsStringSync('the file');

  test('Windows: a received file carries the internet zone before the system opens it', () async {
    final chat = DesktopChatPlatform(
      run: run,
      platform: TargetPlatform.windows,
      directory: dir.path,
      openOnWindows: openOnWindows,
    );
    final file = received('invoice.pdf');
    expect(await chat.openFile(file.path, mimeType: 'application/pdf', fileName: 'invoice.pdf'), isTrue);
    // On Windows this is the file's Zone.Identifier stream; elsewhere a file of that name
    final zone = File('${file.path}:Zone.Identifier');
    expect(zone.readAsStringSync(), '[ZoneTransfer]\r\nZoneId=3\r\n');
    expect(ran, [
      ['Windows', file.path],
    ]);
  });

  test('macOS: the file carries the quarantine mark before the system opens it', () async {
    final chat = DesktopChatPlatform(run: run, platform: TargetPlatform.macOS, directory: dir.path);
    final file = received('invoice.pdf');
    expect(await chat.openFile(file.path, mimeType: 'application/pdf', fileName: 'invoice.pdf'), isTrue);
    expect(ran, hasLength(2));
    expect(ran[0].take(3), ['xattr', '-w', 'com.apple.quarantine']);
    expect(ran[0][3], matches(RegExp(r'^0081;[0-9a-f]{8};NeoPBX;$')));
    expect(ran[0][4], file.path);
    expect(ran[1], ['open', file.path]);
  });

  test('a file whose mark could not be set is not opened', () async {
    answer = 1;
    final chat = DesktopChatPlatform(run: run, platform: TargetPlatform.macOS, directory: dir.path);
    final file = received('invoice.pdf');
    expect(await chat.openFile(file.path, mimeType: 'application/pdf', fileName: 'invoice.pdf'), isFalse);
    expect(ran.map((r) => r.first), ['xattr']);
  });

  test('Linux has no mark; the system opens the file', () async {
    final chat = DesktopChatPlatform(run: run, platform: TargetPlatform.linux, directory: dir.path);
    final file = received('notes.txt');
    expect(await chat.openFile(file.path, mimeType: 'text/plain', fileName: 'notes.txt'), isTrue);
    expect(ran, [
      ['xdg-open', file.path],
    ]);
  });

  test('a program is never opened, and links open only over the web', () async {
    final chat = DesktopChatPlatform(
      run: run,
      platform: TargetPlatform.windows,
      directory: dir.path,
      openOnWindows: openOnWindows,
    );
    final file = received('setup.exe');
    expect(
      await chat.openFile(file.path, mimeType: 'application/vnd.microsoft.portable-executable', fileName: 'setup.exe'),
      isFalse,
    );
    expect(await chat.openUrl(Uri.parse('file:///C:/Windows/notepad.exe')), isFalse);
    expect(ran, isEmpty);
    expect(await chat.openUrl(Uri.parse('https://fernhill.example/offer')), isTrue);
    expect(ran.single, ['Windows', 'https://fernhill.example/offer']);
  });

  test('only a stored file that ends as its name does is opened, and only a document or picture', () async {
    for (final platform in [TargetPlatform.windows, TargetPlatform.macOS, TargetPlatform.linux]) {
      final chat = DesktopChatPlatform(run: run, platform: platform, directory: dir.path, openOnWindows: openOnWindows);
      Future<bool> opens(String stored, String name) =>
          chat.openFile(received(stored).path, mimeType: 'text/plain', fileName: name);
      expect(await opens('7_notes.log', 'notes.txt'), isFalse, reason: '$platform');
      expect(await opens('7_notes.zip', 'notes.zip'), isFalse, reason: '$platform');
      expect(ran, isEmpty, reason: '$platform');
      expect(await opens('7_Notes.TXT', 'Notes.TXT'), isTrue, reason: '$platform');
      ran.clear();
    }
  });

  test('the cache and drafts live in the app\'s own folder', () async {
    final chat = DesktopChatPlatform(run: run, platform: TargetPlatform.linux, directory: dir.path);
    expect((await chat.cacheRoot())!.path, '${dir.path}${Platform.pathSeparator}chat-cache');
    expect((await chat.persistentRoot())!.path, '${dir.path}${Platform.pathSeparator}chat-data');
    expect(Directory('${dir.path}/chat-cache').existsSync(), isTrue);
  });

  test('picked files keep their place: sent, they are not deleted', () async {
    List<String>? asked;
    final mine = received('offer.docx');
    final skipped = received('photo.png');
    final chat = DesktopChatPlatform(
      run: run,
      platform: TargetPlatform.windows,
      directory: dir.path,
      pickFiles: (extensions) async {
        asked = extensions;
        return [XFile(mine.path), XFile(skipped.path)];
      },
    );
    final picked = await chat.pickFiles(allowedExtensions: const ['.docx', '.PDF']);
    expect(asked, ['docx', 'pdf']);
    expect(picked.single.path, mine.path);
    expect(picked.single.name, 'offer.docx');
    expect(picked.single.mimeType, 'application/vnd.openxmlformats-officedocument.wordprocessingml.document');
    expect(picked.single.sizeBytes, 8);
    await chat.deleteTemporaryFile(mine.path);
    await chat.clearTemporaryFiles();
    expect(mine.existsSync(), isTrue);
    await expectLater(chat.takePhoto(), throwsA(isA<PlatformException>()));
  });

  test('a saved file is copied where the person picks and marked as downloaded', () async {
    final target = '${dir.path}/saved.pdf';
    final chat = DesktopChatPlatform(
      run: run,
      platform: TargetPlatform.windows,
      directory: dir.path,
      saveLocation: (name) async => name == 'invoice.pdf' ? target : null,
    );
    final file = received('cached.pdf');
    expect(await chat.saveFile(file.path, mimeType: 'application/pdf', fileName: 'invoice.pdf'), isTrue);
    expect(File(target).readAsStringSync(), 'the file');
    expect(File('$target:Zone.Identifier').existsSync(), isTrue);
  });
}
