// Writes the typed API client, lib/core/api/generated/neopbx_api.g.dart,
// from the server's openapi.json. The client is not in git, so two pull
// requests that change the API never conflict in it.
//
// `flutter test` runs hooks before it compiles, so tests always get a
// current client. `flutter run`, `build` and `drive` compile the app while
// the hooks run, so they need `dart run tool/gen_api.dart` first; a run
// that found no client still gets one from here, and the next run works.
// `flutter analyze` and editors run no hook (docs/mobile.md).
//
// Flutter runs this hook again when openapi.json, the client file or the
// generator's Dart code changed since its last run.
import 'dart:io';

import 'package:hooks/hooks.dart';

import '../tool/src/api_gen.dart';
import '../tool/src/paths.dart';

void main(List<String> args) async {
  await build(args, (input, output) async {
    final source = File.fromUri(input.packageRoot.resolve(openApiPath));
    final target = File.fromUri(input.packageRoot.resolve(apiDartPath));
    final older = File.fromUri(input.packageRoot.resolve(olderServersPath));
    final text = generateApi(source.readAsStringSync(), older.readAsStringSync());
    if (!target.existsSync() || target.readAsStringSync() != text) {
      // Android runs the hook once per architecture, at times at the same
      // time: each writes a file of its own and renames it into place.
      target.parent.createSync(recursive: true);
      final part = File('${target.path}.$pid.part')..writeAsStringSync(text);
      part.renameSync(target.path);
    }
    output.dependencies
      ..add(source.uri)
      ..add(older.uri)
      ..add(target.uri);
  });
}
