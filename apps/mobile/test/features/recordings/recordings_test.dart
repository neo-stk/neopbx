import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:neopbx/core/api/api_caller.dart';
import 'package:neopbx/features/recent/recent_providers.dart';
import 'package:neopbx/features/recent/recent_repository.dart';
import 'package:neopbx/features/recent/widgets/recording_player.dart';
import 'package:neopbx/features/recordings/recordings_providers.dart';
import 'package:neopbx/features/recordings/recordings_repository.dart';

import '../../support/harness.dart';

final _now = DateTime(2026, 12, 7, 10);

RecordingEntry _entry(String id, {String state = 'ready', bool mayDelete = true, bool own = true}) => RecordingEntry(
  id: id,
  state: state,
  startedAt: _now.subtract(const Duration(hours: 1)),
  duration: const Duration(minutes: 3, seconds: 12),
  from: RecordingSide(name: 'Praxis $id', number: '03023125234'),
  to: RecordingSide(name: 'Clara Fernhill', number: '200', own: own),
  mayDelete: mayDelete,
);

class _Recordings implements RecordingsRepository {
  _Recordings(this.items);

  List<RecordingEntry> items;
  ApiException? refusal;

  @override
  Future<({List<RecordingEntry> items, int total})> list({required int limit, int offset = 0}) async =>
      (items: items.skip(offset).take(limit).toList(), total: items.length);

  @override
  Future<void> delete(String id) async {
    if (refusal != null) throw refusal!;
    items = [
      for (final r in items)
        if (r.id != id) r,
    ];
  }
}

Future<void> _openRecent(WidgetTester tester, RecordingsRepository repository) async {
  await pumpApp(
    tester,
    overrides: [
      recentRepositoryProvider.overrideWithValue(FakeRecentRepository.sample(now: _now)),
      recentNowProvider.overrideWithValue(() => _now),
      recordingsRepositoryProvider.overrideWithValue(repository),
    ],
  );
  await tester.tap(find.text('Recent'));
  await tester.pumpAndSettle();
}

const _button = ValueKey('recent-recordings');

void main() {
  testWidgets('Recent leads to the recordings only when there is one', (tester) async {
    await _openRecent(tester, _Recordings([]));
    expect(find.byKey(_button), findsNothing);
  });

  testWidgets('a recording plays in the list; Delete shows where the server allows it', (tester) async {
    await _openRecent(tester, _Recordings([_entry('A'), _entry('B', mayDelete: false), _entry('C', own: false)]));
    await tester.tap(find.byKey(_button));
    await tester.pumpAndSettle();
    expect(find.text('Praxis A'), findsOneWidget);
    expect(find.text('Praxis C to Clara Fernhill'), findsOneWidget, reason: "someone else's call names both sides");

    await tester.tap(find.text('Praxis B'));
    await tester.pumpAndSettle();
    expect(find.byType(RecordingPlayerCard), findsOneWidget);
    expect(find.text('Delete'), findsNothing);
    await tester.tap(find.text('Praxis A'));
    await tester.pumpAndSettle();
    expect(find.byKey(const ValueKey('recording-delete-A')), findsOneWidget);
  });

  testWidgets('a recording the server keeps stays in the list with its reason, one it deletes goes', (tester) async {
    final recordings = _Recordings([_entry('A'), _entry('B')])
      ..refusal = const ApiException(
        ApiFailure.refused,
        status: 502,
        code: 'recording_archive_copy_failed',
        message: 'Its copy in the archive could not be removed.',
      );
    await _openRecent(tester, recordings);
    await tester.tap(find.byKey(_button));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Praxis A'));
    await tester.pumpAndSettle();
    Future<void> delete() async {
      await tester.tap(find.byKey(const ValueKey('recording-delete-A')));
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(const ValueKey('recording-delete-confirm')));
      await tester.pumpAndSettle();
    }

    await delete();
    expect(find.text('Its copy in the archive could not be removed.'), findsOneWidget);
    expect(find.text('Praxis A'), findsOneWidget);

    recordings.refusal = null;
    await delete();
    expect(find.text('Praxis A'), findsNothing);
    expect(find.text('Praxis B'), findsOneWidget);
  });
}
