import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/features/calls/call_tones.dart';
import 'package:neopbx/features/settings/call_audio_service.dart';

/// CallKit rings with a sound file in the iPhone app's bundle (#796): the
/// files in ios/Runner are the app's own ring tones, byte for byte. To write
/// them again after a change of a tone:
///   NEOPBX_WRITE_RING_TONES=1 flutter test test/features/calls/ring_tone_files_test.dart
void main() {
  final write = Platform.environment['NEOPBX_WRITE_RING_TONES'] == '1';
  final project = File('ios/Runner.xcodeproj/project.pbxproj').readAsStringSync();

  for (final choice in RingToneChoice.values.where((c) => c != RingToneChoice.system)) {
    test('${choice.name} is in the iPhone bundle as the app plays it', () {
      final name = ringToneSoundFile(choice)!;
      final file = File('ios/Runner/$name');
      final wav = CallToneGenerator.ringToneWav(choice);
      if (write) file.writeAsBytesSync(wav);
      expect(file.existsSync(), isTrue, reason: 'ios/Runner/$name is missing');
      expect(file.readAsBytesSync(), wav, reason: 'ios/Runner/$name differs from the tone the app plays');
      // Copied into the bundle: a resource of the Runner target.
      expect(project, contains('/* $name in Resources */'));
    });
  }

  test("the phone's own ring tone needs no file", () {
    expect(ringToneSoundFile(RingToneChoice.system), isNull);
  });
}
