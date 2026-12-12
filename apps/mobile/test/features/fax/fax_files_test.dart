import 'dart:io';

import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/features/chat/chat_platform.dart';
import 'package:neopbx/features/fax/fax_files.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  late Directory dir;
  setUp(() => dir = Directory.systemTemp.createTempSync('neopbx-fax-files-'));
  tearDown(() => dir.deleteSync(recursive: true));

  test("Share PDF hands the fax to the system's share sheet, not to a viewer (#1525)", () async {
    final chat = FakeChatPlatform(directory: dir);
    final files = PhoneFaxFiles(chat);
    expect(await files.sharePdf('Fax Hotel am See.pdf', Uint8List.fromList('%PDF-1.4'.codeUnits)), isTrue);
    expect(chat.sharedFiles, hasLength(1));
    final (path, mime, name) = chat.sharedFiles.single;
    expect((mime, name), ('application/pdf', 'Fax Hotel am See.pdf'));
    expect(File(path).readAsStringSync(), '%PDF-1.4');
    expect(chat.openedFiles, isEmpty);
  });

  test('the channel asks the phone to share, with the file, its type and its name', () async {
    final calls = <MethodCall>[];
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(
      PlatformChatPlatform.channel,
      (call) async {
        calls.add(call);
        return true;
      },
    );
    addTearDown(
      () => TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(
        PlatformChatPlatform.channel,
        null,
      ),
    );
    final ok = await const PlatformChatPlatform().shareFile(
      '/cache/neopbx_chat/fax/a.pdf',
      mimeType: 'application/pdf',
      fileName: 'a.pdf',
    );
    expect(ok, isTrue);
    expect(calls.single.method, 'shareFile');
    expect(calls.single.arguments, {
      'path': '/cache/neopbx_chat/fax/a.pdf',
      'mimeType': 'application/pdf',
      'fileName': 'a.pdf',
    });
  });
}
