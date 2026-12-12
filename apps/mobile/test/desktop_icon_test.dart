import 'dart:io';
import 'dart:typed_data';
import 'dart:ui' as ui;

import 'package:flutter_test/flutter_test.dart';

/// The desktop app's icon on Windows is the mark alone on a transparent
/// ground, with no tile behind it (P88): `desktop-icon.ico` from
/// neodeskapp/branding (neopbx/png), unchanged. macOS 26 puts its own tile
/// behind an icon like that in the Dock, so the Mac keeps the dark tile until
/// the owner decides.
void main() {
  Future<void> expectMarkAlone(WidgetTester tester, Uint8List bytes, int size, String what) async {
    final pixels = await tester.runAsync(() async {
      final frame = await (await ui.instantiateImageCodec(bytes)).getNextFrame();
      expect(frame.image.width, size, reason: what);
      return (await frame.image.toByteData())!;
    });
    int alpha(double x, double y) => pixels!.getUint8(((y * size).floor() * size + (x * size).floor()) * 4 + 3);
    // A tile is filled at its top left; the mark has nothing there.
    expect(alpha(0, 0), 0, reason: '$what corner');
    expect(alpha(0.12, 0.12), 0, reason: '$what top left');
    // The mark's square is at the bottom left, its circle at the top right.
    expect(alpha(0.12, 0.88), 255, reason: '$what bottom left');
    expect(alpha(0.75, 0.25), 255, reason: '$what top right');
  }

  testWidgets('the Windows icon holds 16 to 256 px, each the mark alone', (tester) async {
    final ico = File('windows/runner/resources/app_icon.ico').readAsBytesSync();
    final head = ByteData.sublistView(ico);
    final count = head.getUint16(4, Endian.little);
    final sizes = <int>[];
    for (var i = 0; i < count; i++) {
      final at = 6 + i * 16;
      final size = ico[at] == 0 ? 256 : ico[at];
      sizes.add(size);
      final length = head.getUint32(at + 8, Endian.little);
      final offset = head.getUint32(at + 12, Endian.little);
      if (size >= 32) await expectMarkAlone(tester, ico.sublist(offset, offset + length), size, 'ico $size');
    }
    expect(sizes..sort(), [16, 24, 32, 48, 64, 128, 256]);
  });
}
