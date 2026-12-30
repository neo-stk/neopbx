// Writes the sentences macOS shows when it asks for the microphone and the
// local network into a built app, in every language of the product:
// <Resources>/<language>.lproj/InfoPlist.strings. tool/package_macos.sh runs it
// before the app is signed; Info.plist has the English ones.
//
//   dart run tool/mac_texts.dart build/macos/.../NeoPBX.app/Contents/Resources
import 'dart:io';

import 'src/mac_texts.dart';
import 'src/paths.dart';

void main(List<String> args) {
  if (args.length != 1 || !Directory(args.single).existsSync()) {
    stderr.writeln('mac_texts.dart: the Resources folder of a built app');
    exitCode = 2;
    return;
  }
  final languages = {
    for (final f in Directory(productLangDir).listSync().whereType<File>().where((f) => f.path.endsWith('.json')))
      f.uri.pathSegments.last.replaceAll('.json', ''): f.readAsStringSync(),
  };
  final files = macTexts(languages);
  for (final e in files.entries) {
    File('${args.single}/${e.key}')
      ..parent.createSync(recursive: true)
      ..writeAsStringSync(e.value);
  }
  stdout.writeln('wrote what macOS asks in ${files.length} languages');
}
