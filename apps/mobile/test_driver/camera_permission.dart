// The app side of the camera and share test on an Android emulator
// (test_driver/camera_permission_test.dart): the app's own activity and
// channels, and driver commands that take a photo (chat photos and fax
// scans) and share a fax's PDF through the real
// org.neopbx.app/chat_platform channel, and answer how it ended. The host
// sets the permission with adb in between and reads the screen.
import 'package:flutter/services.dart';
import 'package:flutter_driver/driver_extension.dart';
import 'package:material_ui/material_ui.dart';
import 'package:neopbx/features/chat/chat_platform.dart';
import 'package:neopbx/features/fax/fax_files.dart';

void main() {
  enableFlutterDriverExtension(
    handler: (message) async {
      if (message == 'sharePdf') {
        // Share PDF of a fax, through the same files and channel as the reader
        final ok = await PhoneFaxFiles(const PlatformChatPlatform())
            .sharePdf('Fax Fernhill IT.pdf', Uint8List.fromList('%PDF-1.4\n%%EOF\n'.codeUnits));
        return ok ? 'shared' : 'not_shared';
      }
      if (message != 'takePhoto') return 'unknown';
      try {
        final photo = await const PlatformChatPlatform().takePhoto();
        return photo == null ? 'no_photo' : 'photo';
      } on PlatformException catch (e) {
        return '${e.code}:${e.details ?? ''}';
      }
    },
  );
  runApp(
    const MaterialApp(
      home: Scaffold(body: Center(child: Text('Camera permission test'))),
    ),
  );
}
