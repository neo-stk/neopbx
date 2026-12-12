import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/core/api/app_session.dart';

void main() {
  late Directory dir;
  setUp(() => dir = Directory.systemTemp.createTempSync('neopbx-notes'));
  tearDown(() => dir.deleteSync(recursive: true));

  test('a note on disk holds the hash of the token, never the token, one per phone system (#1189)', () async {
    final notes = FileSpentTokenNotes('${dir.path}/session-notes');
    const token = 'npr_this-is-a-refresh-token-value';
    await notes.write('sys-1', spentTokenHash(token));
    expect(await notes.read('sys-1'), spentTokenHash(token));
    expect(await notes.read('sys-2'), isNull);
    final files = Directory('${dir.path}/session-notes').listSync().whereType<File>().toList();
    expect(files, hasLength(1));
    expect(files.single.readAsStringSync(), isNot(contains(token)));
    expect(files.single.path, isNot(contains('sys-1')), reason: 'no phone system id in the name either');

    // A new run of the app reads what the last one left.
    expect(await FileSpentTokenNotes('${dir.path}/session-notes').read('sys-1'), spentTokenHash(token));
    await notes.clear('sys-1');
    expect(await notes.read('sys-1'), isNull);
  });
}
