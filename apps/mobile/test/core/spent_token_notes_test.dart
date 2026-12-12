import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/core/api/app_session.dart';

void main() {
  late Directory dir;
  setUp(() => dir = Directory.systemTemp.createTempSync('neopbx-notes'));
  tearDown(() => dir.deleteSync(recursive: true));

  final at = DateTime.utc(2026, 12, 12, 9, 0, 5);
  final a = spentTokenHash('npr_first');
  final b = spentTokenHash('npr_second');

  test('notes on disk: hash, when it went out, its retry and its rotation, kept across a new start (#1189)', () async {
    final notes = FileSpentTokenNotes('${dir.path}/session-notes');
    await notes.put('sys-1', a, SpentNote(at, rotated: true));
    await notes.put('sys-1', b, SpentNote(at, retried: true));
    expect(await notes.read('sys-1'), {a: SpentNote(at, rotated: true), b: SpentNote(at, retried: true)});
    expect(await notes.read('sys-2'), isEmpty);
    final files = Directory('${dir.path}/session-notes').listSync().whereType<File>().toList();
    expect(files, hasLength(1));
    expect(files.single.path, isNot(contains('sys-1')), reason: 'no phone system id in the name either');
    final ms = at.millisecondsSinceEpoch;
    expect(files.single.readAsStringSync(), '${(['$a $ms -s', '$b $ms r-']..sort()).join('\n')}\n');

    // A new run of the app reads what the last one left.
    final again = FileSpentTokenNotes('${dir.path}/session-notes');
    expect((await again.read('sys-1')).keys, unorderedEquals([a, b]));
    await again.retain('sys-1', {b});
    expect((await notes.read('sys-1')).keys, [b]);
    await again.retain('sys-1', const {});
    expect(await notes.read('sys-1'), isEmpty);
    expect(Directory('${dir.path}/session-notes').listSync(), isEmpty, reason: 'no file without notes');
  });

  test('a line it cannot read stands for a token it may not send again', () async {
    final notes = FileSpentTokenNotes('${dir.path}/session-notes');
    await notes.put('sys-1', a, SpentNote(at));
    final file = Directory('${dir.path}/session-notes').listSync().whereType<File>().single;
    file.writeAsStringSync('$b garbled\n', mode: FileMode.append);
    final read = await notes.read('sys-1');
    expect(read[a], SpentNote(at));
    expect(read[b]!.retried && read[b]!.rotated, isTrue);
  });

  test('on a phone the notes are a preference of the app', () async {
    final prefs = <String, String>{};
    final notes = PreferencesSpentTokenNotes(
      get: (k) async => prefs[k],
      set: (k, v) async => v == null ? prefs.remove(k) : prefs[k] = v,
    );
    await notes.put('sys-1', a, SpentNote(at));
    expect(prefs.keys.single, startsWith('spent_notes.'));
    expect(prefs.values.single, isNot(contains('npr_')));
    expect(await notes.read('sys-1'), {a: SpentNote(at)});
    await notes.retain('sys-1', const {});
    expect(prefs, isEmpty);
  });

  test('a note that can not be written says so', () async {
    final blocked = File('${dir.path}/session-notes')..writeAsStringSync('a file where the folder goes');
    final notes = FileSpentTokenNotes(blocked.path);
    await expectLater(notes.put('sys-1', a, SpentNote(at)), throwsA(isA<FileSystemException>()));
  });
}
