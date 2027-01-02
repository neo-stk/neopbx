import 'dart:async';
import 'dart:typed_data';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:neopbx/app/providers.dart';
import 'package:neopbx/core/api/api_caller.dart';
import 'package:neopbx/core/platform/recording_audio.dart';
import 'package:neopbx/design/design.dart';
import 'package:neopbx/features/calls/call_providers.dart';
import 'package:neopbx/features/calls/call_state.dart';
import 'package:neopbx/features/recent/recent_models.dart';
import 'package:neopbx/features/recent/recent_providers.dart';
import 'package:neopbx/features/recent/recent_repository.dart';
import 'package:neopbx/features/recent/widgets/recording_player.dart';
import 'package:neopbx/features/recordings/recordings_providers.dart';
import 'package:neopbx/features/recordings/recordings_repository.dart';

import '../../support/harness.dart';

final _now = DateTime(2026, 12, 7, 10);

RecordingEntry _entry(
  String id, {
  String state = 'ready',
  bool mayDelete = true,
  bool own = true,
  List<MissingSide> missing = const [],
}) => RecordingEntry(
  id: id,
  state: state,
  startedAt: _now.subtract(const Duration(hours: 1)),
  duration: const Duration(minutes: 3, seconds: 12),
  from: RecordingSide(name: 'Praxis $id', number: '03023125234'),
  to: RecordingSide(name: 'Clara Fernhill', number: '200', own: own),
  mayDelete: mayDelete,
  missing: missing,
);

class _Recordings implements RecordingsRepository {
  _Recordings(this.items);

  List<RecordingEntry> items;
  ApiException? refusal;

  /// The list waits for it.
  Completer<void>? hold;

  @override
  Future<({List<RecordingEntry> items, int total})> list({required int limit, int offset = 0}) async {
    final page = (items: items.skip(offset).take(limit).toList(), total: items.length);
    await hold?.future;
    return page;
  }

  @override
  Future<void> delete(String id) async {
    if (refusal != null) throw refusal!;
    items = [
      for (final r in items)
        if (r.id != id) r,
    ];
  }
}

class _Calls implements CallStateSource {
  final _changes = StreamController<CallViewState?>.broadcast();

  @override
  CallViewState? current;

  void set(CallViewState? call) {
    current = call;
    _changes.add(call);
  }

  @override
  Stream<CallViewState?> get changes => _changes.stream;

  @override
  CallActions get actions => CallActions.none;

  @override
  bool get microphoneAllowed => true;
}

const _ringing = CallViewState(
  party: CallParty(name: 'Jonas Weber', number: '201'),
  phase: CallPhase.incoming,
);

/// Hands the audio over when the test says so.
class _SlowAudio extends FakeRecentRepository {
  _SlowAudio() : super(items: FakeRecentRepository.sample(now: _now).items);

  final audio = Completer<RecordingAudioData>();

  @override
  Future<RecordingAudioData> fetchRecordingAudio(String recordingId) => audio.future;
}

Future<void> _openRecent(
  WidgetTester tester,
  RecordingsRepository repository, {
  RecentRepository? recent,
  RecordingAudioPlayer? player,
  CallStateSource? calls,
}) async {
  await pumpApp(
    tester,
    overrides: [
      recentRepositoryProvider.overrideWithValue(recent ?? FakeRecentRepository.sample(now: _now)),
      if (player != null) recordingAudioPlayerProvider.overrideWithValue(player),
      if (calls != null) callStateSourceProvider.overrideWithValue(calls),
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

  testWidgets('someone without calls of their own still reaches the recordings they may hear', (tester) async {
    await _openRecent(tester, _Recordings([_entry('C', own: false)]), recent: FakeRecentRepository.empty());
    await tester.tap(find.byKey(_button));
    await tester.pumpAndSettle();
    expect(find.text('Praxis C to Clara Fernhill'), findsOneWidget);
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

  testWidgets('a recording says which side is missing, and from when until when', (tester) async {
    const praxis = RecordingSide(name: 'Praxis A', number: '03023125234');
    const five = Duration(seconds: 5);
    await _openRecent(
      tester,
      _Recordings([
        _entry(
          'A',
          missing: const [
            MissingSide(side: praxis, from: Duration.zero, to: five),
            MissingSide(side: praxis, from: five, to: Duration(seconds: 9)),
            MissingSide(side: praxis, from: five),
            MissingSide(side: praxis, from: Duration.zero),
          ],
        ),
      ]),
    );
    await tester.tap(find.byKey(_button));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Praxis A'));
    await tester.pumpAndSettle();
    for (final text in ['', ' until 00:05', ' from 00:05 to 00:09', ' from 00:05 on']) {
      expect(find.text('Praxis A: not recorded$text'), findsOneWidget);
    }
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

  testWidgets('audio that arrives after the recording was closed does not play', (tester) async {
    final recent = _SlowAudio(), player = FakeRecordingAudioPlayer();
    await _openRecent(tester, _Recordings([_entry('A')]), recent: recent, player: player);
    await tester.tap(find.byKey(_button));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Praxis A'));
    await tester.pumpAndSettle();
    await tester.tap(find.byIcon(NeoIcons.resume));
    await tester.pump();
    await tester.tap(find.text('Praxis A'));
    await tester.pumpAndSettle();
    recent.audio.complete(RecordingAudioData(bytes: Uint8List(4), mimeType: 'audio/wav'));
    await tester.pumpAndSettle();
    expect(player.loadedIds, isEmpty);
    expect(player.state.isPlaying, isFalse);
  });

  testWidgets('a call that rings pauses the recording, also one that comes while the audio loads', (tester) async {
    final recent = _SlowAudio(), player = FakeRecordingAudioPlayer(), calls = _Calls();
    await _openRecent(tester, _Recordings([_entry('A')]), recent: recent, player: player, calls: calls);
    await tester.tap(find.byKey(_button));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Praxis A'));
    await tester.pumpAndSettle();
    await tester.tap(find.byIcon(NeoIcons.resume));
    await tester.pump();
    calls.set(_ringing);
    await tester.pump();
    recent.audio.complete(RecordingAudioData(bytes: Uint8List(4), mimeType: 'audio/wav'));
    await tester.pump();
    await tester.pump();
    expect(player.state.isPlaying, isFalse, reason: 'the call came first');

    calls.set(null);
    await tester.pumpAndSettle();
    if (find.byIcon(NeoIcons.resume).evaluate().isEmpty) {
      await tester.tap(find.text('Praxis A'));
      await tester.pumpAndSettle();
    }
    await tester.tap(find.byIcon(NeoIcons.resume));
    await tester.pumpAndSettle();
    expect(player.state.isPlaying, isTrue);
    calls.set(_ringing);
    await tester.pump();
    await tester.pump();
    expect(player.state.isPlaying, isFalse);
  });

  test('a list from before another phone system was chosen is dropped, and a deleted recording stays away', () async {
    final a = _Recordings([for (var i = 0; i < 60; i++) _entry('A$i')]), b = _Recordings([_entry('B')]);
    final c = ProviderContainer(
      overrides: [
        recordingsRepositoryProvider.overrideWithValue(a),
        liveEventMessagesProvider.overrideWith((ref) => const Stream.empty()),
        recordingAudioPlayerProvider.overrideWithValue(FakeRecordingAudioPlayer()),
      ],
    );
    addTearDown(c.dispose);
    c.listen(recordingsProvider, (_, _) {});
    await c.read(recordingsProvider.future);
    final controller = c.read(recordingsProvider.notifier);
    Iterable<String> shown() => c.read(recordingsProvider).requireValue.items.map((r) => r.id);

    a.hold = Completer<void>();
    final more = controller.loadMore();
    await controller.delete(a.items.first);
    a.hold!.complete();
    await more;
    expect(shown(), isNot(contains('A0')));
    expect(shown(), contains('A59'));

    a.hold = Completer<void>();
    final refresh = controller.refresh();
    c.updateOverrides([
      recordingsRepositoryProvider.overrideWithValue(b),
      liveEventMessagesProvider.overrideWith((ref) => const Stream.empty()),
      recordingAudioPlayerProvider.overrideWithValue(FakeRecordingAudioPlayer()),
    ]);
    await c.read(recordingsProvider.future);
    a.hold!.complete();
    await refresh;
    expect(shown(), ['B']);
  });

  test('without a connection a delete fails instead of taking the recording off the list', () async {
    await expectLater(ServerRecordingsRepository(null).delete('A'), throwsA(isA<ApiException>()));
  });
}
