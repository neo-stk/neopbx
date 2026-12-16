import 'dart:async';
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/app/session_end.dart';
import 'package:neopbx/core/logging/app_log.dart';

void main() {
  // The session's end on Linux (#1819): the app leaves without its
  // question and logs why first.
  for (final (signal, source) in [(ProcessSignal.sigterm, 'sigterm'), (ProcessSignal.sighup, 'sighup')]) {
    test('$source ends the app after it logged the session end', () async {
      final signals = StreamController<ProcessSignal>();
      final steps = <String>[];
      final exited = Completer<int>();
      final sub = watchSessionEnd(
        signals: signals.stream,
        onEnd: (s) async => steps.add('log $s'),
        exit: (code) {
          steps.add('exit $code');
          exited.complete(code);
        },
      );
      addTearDown(sub.cancel);
      signals
        ..add(signal)
        ..add(signal);
      expect(await exited.future, 0);
      await Future<void>.delayed(Duration.zero);
      expect(steps, ['log $source', 'exit 0'], reason: 'once, the log first');
      await signals.close();
    });
  }

  test('a log that hangs does not keep the app from ending', () async {
    final signals = StreamController<ProcessSignal>();
    final exited = Completer<int>();
    final sub = watchSessionEnd(signals: signals.stream, onEnd: (_) => Completer<void>().future, exit: exited.complete);
    addTearDown(sub.cancel);
    signals.add(ProcessSignal.sigterm);
    expect(await exited.future.timeout(const Duration(seconds: 5)), 0);
    await signals.close();
  });

  test('the log takes the session end with its source', () {
    final line = logLine(DateTime.utc(2026, 12, 16), 'session_ending', {'source': 'sigterm'});
    expect(line, contains('"event":"session_ending"'));
    expect(line, contains('"source":"sigterm"'));
  });
}
