// Writes lib/core/api/generated/neopbx_api.g.dart from the server's
// openapi.json. flutter test does it on its own (hook/build.dart); run this
// before flutter run, build, drive and analyze after a fresh clone or a
// change of openapi.json:
//
//   dart run tool/gen_api.dart
import 'dart:io';

import 'src/api_gen.dart';
import 'src/paths.dart';

void main() {
  final source = File(openApiPath).readAsStringSync();
  File(apiDartPath)
    ..parent.createSync(recursive: true)
    ..writeAsStringSync(generateApi(source, File(olderServersPath).readAsStringSync()));
  stdout.writeln('wrote $apiDartPath');
}
