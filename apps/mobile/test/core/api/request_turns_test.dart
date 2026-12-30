import 'dart:async';

import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/core/api/app_api_caller.dart';

void main() {
  test('one request more than run at once waits for a turn, and goes at once when the network changed', () async {
    final turns = RequestTurns(atOnce: 2);
    final sent = <int>[];
    final answers = [for (var i = 0; i < 5; i++) Completer<int>()];
    final all = [
      for (var i = 0; i < 5; i++)
        turns.run(() {
          sent.add(i);
          return answers[i].future;
        }),
    ];
    await pumpEventQueue();
    expect(sent, [0, 1]);
    answers[1].completeError(StateError('refused'));
    await expectLater(all[1], throwsStateError);
    await pumpEventQueue();
    expect(sent, [0, 1, 2], reason: 'a refused one gives its turn back too');
    turns.letGo();
    await pumpEventQueue();
    expect(sent, [0, 1, 2, 3, 4]);
    for (final i in [0, 2, 3, 4]) {
      answers[i].complete(i);
    }
    expect(await Future.wait([all[0], all[2], all[3], all[4]]), [0, 2, 3, 4]);
  });

  test('requests without an answer hold up no other for longer than the wait', () async {
    final turns = RequestTurns(atOnce: 1, wait: const Duration(milliseconds: 20));
    unawaited(turns.run(() => Completer<void>().future));
    expect(await turns.run(() async => 'sent'), 'sent');
  });
}
