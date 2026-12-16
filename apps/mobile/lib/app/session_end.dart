import 'dart:async';
import 'dart:io';

/// The end of the computer's session on Linux (#1819): the session manager
/// sends SIGTERM, a closed terminal SIGHUP. The app leaves at once, without
/// its quit question, and says why in its log first, so a support log tells
/// a session's end from a crash.
///
/// [signals] are the signals the app watches; [onEnd] logs and closes the
/// log; [exit] ends the process.
StreamSubscription<ProcessSignal> watchSessionEnd({
  required Stream<ProcessSignal> signals,
  required Future<void> Function(String source) onEnd,
  required void Function(int code) exit,
}) {
  var ending = false;
  return signals.listen((signal) async {
    if (ending) return;
    ending = true;
    try {
      await onEnd(signal == ProcessSignal.sighup ? 'sighup' : 'sigterm').timeout(const Duration(seconds: 2));
    } on Object {
      // The app ends all the same.
    }
    exit(0);
  });
}

/// SIGTERM and SIGHUP of this process.
Stream<ProcessSignal> sessionEndSignals() {
  // Closed with the listener: onCancel cancels what feeds it.
  // ignore: close_sinks
  final out = StreamController<ProcessSignal>();
  final subs = <StreamSubscription<ProcessSignal>>[];
  out
    ..onListen = () {
      for (final s in [ProcessSignal.sigterm, ProcessSignal.sighup]) {
        subs.add(s.watch().listen(out.add));
      }
    }
    ..onCancel = () async {
      for (final sub in subs) {
        await sub.cancel();
      }
    };
  return out.stream;
}
