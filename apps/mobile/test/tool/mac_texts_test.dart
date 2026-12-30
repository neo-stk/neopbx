import 'dart:io';

import 'package:flutter_test/flutter_test.dart';

import '../../tool/src/mac_texts.dart';
import '../../tool/src/paths.dart';

void main() {
  final languages = {
    for (final f in Directory(productLangDir).listSync().whereType<File>().where((f) => f.path.endsWith('.json')))
      f.uri.pathSegments.last.replaceAll('.json', ''): f.readAsStringSync(),
  };

  test('macOS asks in every language of the product, and Info.plist has the English words', () {
    final files = macTexts(languages);
    expect(files, hasLength(languages.length));
    expect(
      files.keys,
      containsAll(['de.lproj/InfoPlist.strings', 'zh-Hans.lproj/InfoPlist.strings', 'zh-Hant.lproj/InfoPlist.strings']),
    );
    final plist = File('macos/Runner/Info.plist').readAsStringSync();
    for (final line in files['en.lproj/InfoPlist.strings']!.trim().split('\n')) {
      final m = RegExp(r'^"(\w+)" = "(.+)";$').firstMatch(line)!;
      expect(plist, contains(RegExp('<key>${m[1]}</key>\\s*<string>${RegExp.escape(m[2]!)}</string>')));
    }
  });

  test('a quote in a text does not end it, a missing text is said', () {
    const texts = r'{"mobile": {"desktop": {"mac_microphone": "Say \"hi\"", "mac_network": "a\\b"}}}';
    expect(macTexts({'fr': texts}).values.single, contains(r'"Say \"hi\"";'));
    expect(macTexts({'fr': texts}).values.single, contains(r'"a\\b";'));
    expect(() => macTexts({'fr': '{"mobile": {"desktop": {}}}'}), throwsFormatException);
  });
}
