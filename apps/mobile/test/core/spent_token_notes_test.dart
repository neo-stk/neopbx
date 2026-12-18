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
  String folder() => '${dir.path}/session-notes';
  List<File> files() => Directory(folder()).listSync().whereType<File>().toList();

  test(
    'notes on disk: hash, the last request and its count, the rotation, kept across a new start (#1189, #1832)',
    () async {
      final notes = FileSpentTokenNotes(folder());
      await notes.put('sys-1', 'sess-1', a, SpentNote(at, rotated: true));
      await notes.put('sys-1', 'sess-1', b, SpentNote(at, sends: 3));
      expect(await notes.read('sys-1', 'sess-1'), {a: SpentNote(at, rotated: true), b: SpentNote(at, sends: 3)});
      expect(await notes.read('sys-2', 'sess-1'), isEmpty);
      expect(files(), hasLength(1));
      expect(files().single.path, isNot(contains('sys-1')), reason: 'no phone system id in the name either');
      expect(files().single.path, isNot(contains('sess-1')), reason: 'nor the session id');
      final ms = at.millisecondsSinceEpoch;
      expect(files().single.readAsStringSync(), '${(['$a $ms 1 s', '$b $ms 3 -']..sort()).join('\n')}\n');

      // A line written before #1832 reads as one request.
      expect(SpentNote.parse('$a $ms r-'), (a, SpentNote(at)));
      expect(SpentNote.parse('$a $ms -s'), (a, SpentNote(at, rotated: true)));

      // A new run of the app reads what the last one left.
      final again = FileSpentTokenNotes(folder());
      expect((await again.read('sys-1', 'sess-1')).keys, unorderedEquals([a, b]));
      await again.remove('sys-1', 'sess-1', a);
      expect((await notes.read('sys-1', 'sess-1')).keys, [b]);
      await again.drop('sys-1', 'sess-1');
      expect(await notes.read('sys-1', 'sess-1'), isEmpty);
      expect(files(), isEmpty, reason: 'no file without notes');
    },
  );

  test('each session has notes of its own: dropping one leaves the other\'s', () async {
    final notes = FileSpentTokenNotes(folder());
    await notes.put('sys-1', 'sess-old', a, SpentNote(at));
    await notes.put('sys-1', 'sess-new', b, SpentNote(at));
    await notes.drop('sys-1', 'sess-old');
    expect(await notes.read('sys-1', 'sess-old'), isEmpty);
    expect(await notes.read('sys-1', 'sess-new'), {b: SpentNote(at)});
  });

  for (final (name, damage) in [
    ('bytes that are no text', (File f) => f.writeAsBytesSync([0xff, 0xfe, 0x00, 0xc3])),
    ('a line it cannot read', (File f) => f.writeAsStringSync('$b garbled\n', mode: FileMode.append)),
  ]) {
    test('damaged notes ($name) are put aside, said, and the session starts anew', () async {
      final problems = <SpentNotesProblem>[];
      final notes = FileSpentTokenNotes(folder(), report: (p, _) => problems.add(p));
      await notes.put('sys-1', 'sess-1', a, SpentNote(at));
      damage(files().single);

      expect(await notes.read('sys-1', 'sess-1'), isEmpty);
      expect(problems, [SpentNotesProblem.damaged]);
      expect(notes.problem, SpentNotesProblem.damaged.words);
      expect(files().map((f) => f.path), [contains('.damaged-')], reason: 'kept for a look, out of the way');

      // A new note starts a new file.
      await notes.put('sys-1', 'sess-1', b, SpentNote(at));
      expect(await notes.read('sys-1', 'sess-1'), {b: SpentNote(at)});
      expect(notes.problem, isNull);
    });
  }

  test('a damaged file goes with the session, read or not', () async {
    final notes = FileSpentTokenNotes(folder());
    await notes.put('sys-1', 'sess-1', a, SpentNote(at));
    files().single.writeAsBytesSync([0xff, 0xfe]);
    await notes.drop('sys-1', 'sess-1');
    expect(files(), isEmpty);
  });

  test('on Linux the folder is the account\'s alone (700) and each file too (600)', () async {
    final notes = FileSpentTokenNotes(folder());
    await notes.put('sys-1', 'sess-1', a, SpentNote(at));
    expect(FileStat.statSync(folder()).mode & 0x1ff, 0x1c0);
    expect(files().single.statSync().mode & 0x1ff, 0x180);
  }, skip: Platform.isWindows ? 'Windows keeps them in the account\'s own folder' : false);

  test('on a phone the notes are a preference of the app, one per session', () async {
    final prefs = <String, String>{};
    final notes = PreferencesSpentTokenNotes(
      get: (k) async => prefs[k],
      set: (k, v) async => v == null ? prefs.remove(k) : prefs[k] = v,
    );
    await notes.put('sys-1', 'sess-1', a, SpentNote(at));
    await notes.put('sys-1', 'sess-2', b, SpentNote(at));
    expect(prefs.keys, everyElement(startsWith('spent_notes.')));
    expect(prefs, hasLength(2));
    expect(prefs.values.join(), isNot(contains('npr_')));
    expect(await notes.read('sys-1', 'sess-1'), {a: SpentNote(at)});
    await notes.drop('sys-1', 'sess-1');
    expect(prefs, hasLength(1));
    expect(await notes.read('sys-1', 'sess-2'), {b: SpentNote(at)});
  });

  test('a note that can not be written says so, in words', () async {
    final blocked = File(folder())..writeAsStringSync('a file where the folder goes');
    final problems = <SpentNotesProblem>[];
    final notes = FileSpentTokenNotes(blocked.path, report: (p, _) => problems.add(p));
    await expectLater(notes.put('sys-1', 'sess-1', a, SpentNote(at)), throwsA(isA<FileSystemException>()));
    expect(problems, [SpentNotesProblem.unwritable]);
    expect(notes.problem, contains('could not be written'));
  });
}
