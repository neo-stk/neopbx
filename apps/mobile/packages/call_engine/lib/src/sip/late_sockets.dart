import 'dart:async';

/// The WebSocket handshakes a call engine left behind: one it stopped
/// waiting for (stuck, or its client was stopped), and one that got no
/// answer in time. When such a handshake still opens, the server keeps the
/// device's newest socket and closes the engine's current one as replaced
/// (4000), which is not another app taking the device over (#1295). An
/// engine's clients share one record, so a new client knows what an earlier
/// one left.
class LateSockets {
  LateSockets({
    this.settleWindow = const Duration(seconds: 5),
    this.lostWindow = const Duration(minutes: 2),
  });

  /// How long a left handshake still counts after it opened or failed: the
  /// server's 4000 for the current socket may arrive just after.
  final Duration settleWindow;

  /// How long a handshake without an answer counts: a line that stood still
  /// hands it to the server once it moves again.
  final Duration lostWindow;

  /// The most 4000s taken within [lostWindow]: another copy of the app ends
  /// this one after that, whatever the line did before.
  static const mostTaken = 3;

  // Left handshakes that are open, or settled within their window
  final Set<LateSocketAttempt> _counting = <LateSocketAttempt>{};

  /// The 4000s taken within the last [lostWindow].
  int get taken => _taken;
  int _taken = 0;

  /// Takes a 4000 as caused by a left handshake: true when one is open or
  /// settled within its window. Each left handshake explains one 4000 at
  /// most, and [mostTaken] of them in a row, so a server or another app that
  /// keeps replacing this one cannot make it connect again without end.
  bool take() {
    if (_counting.isEmpty || _taken >= mostTaken) return false;
    final settled = _counting.where((a) => a._settled);
    _counting.remove(settled.isNotEmpty ? settled.first : _counting.first);
    _taken++;
    _after(lostWindow, () => _taken--);
    return true;
  }

  final Set<Timer> _timers = <Timer>{};
  bool _disposed = false;

  void _forgetAfter(Duration window, LateSocketAttempt attempt) =>
      _after(window, () => _counting.remove(attempt));

  void _after(Duration window, void Function() then) {
    if (_disposed) return;
    late final Timer timer;
    timer = Timer(window, () {
      _timers.remove(timer);
      then();
    });
    _timers.add(timer);
  }

  /// The engine is over: nothing counts down any more.
  void dispose() {
    _disposed = true;
    for (final timer in _timers) {
      timer.cancel();
    }
    _timers.clear();
  }
}

/// One handshake of a SIP client.
class LateSocketAttempt {
  bool _left = false;
  bool _settled = false;

  /// The client no longer waits for this handshake.
  void leave(LateSockets late) {
    if (_left || _settled) return;
    _left = true;
    late._counting.add(this);
  }

  /// The handshake opened or failed; [timedOut] when no answer came, so that
  /// the server may still open it.
  void settle(LateSockets late, {bool timedOut = false}) {
    if (_settled) return;
    _settled = true;
    if (timedOut) {
      late._counting.add(this);
      late._forgetAfter(late.lostWindow, this);
    } else if (_left) {
      late._forgetAfter(late.settleWindow, this);
    }
  }
}
