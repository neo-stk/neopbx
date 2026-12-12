import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/core/api/app_session.dart';

void main() {
  late Directory dir;
  setUp(() => dir = Directory.systemTemp.createTempSync('neopbx-notes'));
  tearDown(() => dir.deleteSync(recursive: true));

  test('notes on disk: every noted hash, one file per phone system, kept across a new start (#1189)', () async {
    final notes = FileSpentTokenNotes('${dir.path}/session-notes');
    final a = spentTokenHash('npr_first');
    final b = spentTokenHash('npr_second');
    await notes.add('sys-1', a);
    await notes.add('sys-1', b);
    expect(await notes.read('sys-1'), {a, b});
    expect(await notes.read('sys-2'), isEmpty);
    final files = Directory('${dir.path}/session-notes').listSync().whereType<File>().toList();
    expect(files, hasLength(1));
    expect(files.single.path, isNot(contains('sys-1')), reason: 'no phone system id in the name either');
    expect(files.single.readAsStringSync(), '${([a, b]..sort()).join('\n')}\n');

    // A new run of the app reads what the last one left.
    final again = FileSpentTokenNotes('${dir.path}/session-notes');
    expect(await again.read('sys-1'), {a, b});
    await again.retain('sys-1', {b});
    expect(await notes.read('sys-1'), {b});
    await again.retain('sys-1', const {});
    expect(await notes.read('sys-1'), isEmpty);
    expect(Directory('${dir.path}/session-notes').listSync(), isEmpty, reason: 'no file without notes');
  });

  test('a note that can not be written says so', () async {
    final blocked = File('${dir.path}/session-notes')..writeAsStringSync('a file where the folder goes');
    final notes = FileSpentTokenNotes(blocked.path);
    await expectLater(notes.add('sys-1', spentTokenHash('npr_x')), throwsA(isA<FileSystemException>()));
  });
}
