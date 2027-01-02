import 'dart:convert';
import 'dart:io';
import 'dart:typed_data';
import 'dart:ui' as ui;

import 'package:flutter_test/flutter_test.dart';

/// The app's icon is a disc with the NeoPBX mark: an adaptive icon on Android
/// (the launcher cuts it to its shape), round files for launchers that take
/// none, and on iOS a full tile without an alpha channel. The files come
/// unchanged from neo-stk/branding (neopbx/android, neopbx/png).
void main() {
  const res = 'android/app/src/main/res';

  test('Android has an adaptive icon with a foreground, a background and a one-colour layer', () {
    final icon = File('$res/mipmap-anydpi-v26/ic_launcher.xml').readAsStringSync();
    expect(icon, contains('<adaptive-icon'));
    expect(icon, contains('<background android:drawable="@color/ic_launcher_background"'));
    expect(icon, contains('<foreground android:drawable="@drawable/ic_launcher_foreground"'));
    expect(icon, contains('<monochrome android:drawable="@drawable/ic_launcher_monochrome"'));
    expect(
      File('$res/values/ic_launcher_background.xml').readAsStringSync(),
      contains('name="ic_launcher_background"'),
    );
    for (final layer in ['ic_launcher_foreground', 'ic_launcher_monochrome']) {
      final vector = File('$res/drawable/$layer.xml').readAsStringSync();
      // The launcher shows the middle 72 of 108 dp
      expect(vector, contains('android:viewportWidth="108"'), reason: layer);
      expect(vector, contains('android:pathData='), reason: layer);
    }
  });

  testWidgets('the icon files for each screen density are discs', (tester) async {
    const sizes = {'mdpi': 48, 'hdpi': 72, 'xhdpi': 96, 'xxhdpi': 144, 'xxxhdpi': 192};
    for (final MapEntry(key: density, value: size) in sizes.entries) {
      final bytes = File('$res/mipmap-$density/ic_launcher.png').readAsBytesSync();
      final pixels = await tester.runAsync(() async {
        final frame = await (await ui.instantiateImageCodec(bytes)).getNextFrame();
        expect(frame.image.width, size, reason: density);
        expect(frame.image.height, size, reason: density);
        return (await frame.image.toByteData())!;
      });
      int alpha(int x, int y) => pixels!.getUint8((y * size + x) * 4 + 3);
      // Outside the disc in every corner, inside it at the middle of each side
      for (final (x, y) in [(0, 0), (size - 1, 0), (0, size - 1), (size - 1, size - 1)]) {
        expect(alpha(x, y), 0, reason: '$density corner $x,$y');
      }
      // A rounded tile is still filled this close to the corner; a disc is not
      final near = (size * 0.12).round();
      expect(alpha(near, near), 0, reason: '$density near the corner');
      final mid = size ~/ 2;
      for (final (x, y) in [(mid, 2), (mid, size - 3), (2, mid), (size - 3, mid), (mid, mid)]) {
        expect(alpha(x, y), 255, reason: '$density side $x,$y');
      }
    }
  });

  test('notifications have the one-colour mark as their small icon and the lime as accent (#886)', () {
    final icon = File('$res/drawable/ic_stat_neopbx.xml').readAsStringSync();
    expect(icon, contains('From neo-stk/branding, neopbx/make_logo.py'));
    expect(icon, contains('android:viewportWidth="24"'));
    expect(icon, contains('android:fillType="evenOdd"'));

    Iterable<File> kotlin(String dir) =>
        Directory(dir).listSync(recursive: true).whereType<File>().where((f) => f.path.endsWith('.kt'));
    final smallIcon = RegExp(r'\.setSmallIcon\(([^\n]*)\)');
    final appIcons = [
      for (final f in kotlin('android/app/src/main/kotlin')) ...smallIcon.allMatches(f.readAsStringSync()),
    ];
    expect(appIcons, isNotEmpty);
    for (final m in appIcons) {
      expect(m.group(1), 'R.drawable.ic_stat_neopbx', reason: 'Android draws a small icon from its alpha only');
    }
    final telecomIcons = [
      for (final f in kotlin('packages/telecom/android/src/main/kotlin')) ...smallIcon.allMatches(f.readAsStringSync()),
    ];
    expect(telecomIcons, hasLength(greaterThanOrEqualTo(3)));
    for (final m in telecomIcons) {
      expect(m.group(1), startsWith('TelecomRuntime.smallIcon('), reason: 'call notifications use the app\'s icon');
    }
    final application = File('android/app/src/main/kotlin/org/neopbx/app/NeoPbxApplication.kt').readAsStringSync();
    expect(application, contains('TelecomRuntime.notificationSmallIcon = R.drawable.ic_stat_neopbx'));
    expect(application, contains('TelecomRuntime.notificationAccentColor = R.color.neopbx_notification_accent'));

    final tokens = jsonDecode(File('../../design/quiet/tokens.json').readAsStringSync()) as Map<String, Object?>;
    final colors = tokens['color']! as Map<String, Object?>;
    for (final (folder, mode) in [('values', 'light'), ('values-night', 'dark')]) {
      final lime = (colors[mode]! as Map<String, Object?>)['lime']! as String;
      expect(
        File('$res/$folder/colors.xml').readAsStringSync(),
        contains('<color name="neopbx_notification_accent">$lime</color>'),
        reason: folder,
      );
    }
  });

  test('the iOS icon is a full tile without an alpha channel', () {
    final Uint8List png = File('ios/Runner/Assets.xcassets/AppIcon.appiconset/AppIcon-1024.png').readAsBytesSync();
    final header = ByteData.sublistView(png, 16, 26);
    expect(header.getUint32(0), 1024);
    expect(header.getUint32(4), 1024);
    // PNG colour type 2 is RGB; 6 would be RGB with alpha, which iOS refuses
    expect(header.getUint8(9), 2);
  });
}
