import 'dart:async';

/// The WebSocket handshakes a call engine left behind: one it stopped
/// waiting for (stuck, or its client was stopped). When such a handshake
/// still opens, the server keeps the device's newest socket and closes the
/// engine's current one as replaced (4000), which is not another app taking
/// the device over (#1295). An engine's clients share one record, so a new
/// client knows what an earlier one left.
class LateSockets {
  LateSockets({this.settleWindow = const Duration(seconds: 5)});

  /// How long a left handshake still counts after it opened or failed: the
  /// server's 4000 for the current socket may arrive just after.
  final Duration settleWindow;

  // Left handshakes that are open or settled within [settleWindow]
  final Set<LateSocketAttempt> _counting = <LateSocketAttempt>{};

  /// Takes a 4000 as caused by a left handshake: true when one is open or
  /// settled within [settleWindow]. Each left handshake explains one 4000
  /// at most, so a server or another app that keeps replacing this one
  /// cannot make it connect again without end.
  bool take() {
    if (_counting.isEmpty) return false;
    final settled = _counting.where((a) => a._settled);
    _counting.remove(settled.isNotEmpty ? settled.first : _counting.first);
    return true;
  }

  void _left(LateSocketAttempt attempt) => _counting.add(attempt);

  void _settled(LateSocketAttempt attempt) {
    if (!_counting.contains(attempt)) return;
    Timer(settleWindow, () => _counting.remove(attempt));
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
    late._left(this);
  }

  /// The handshake opened or failed.
  void settle(LateSockets late) {
    if (_settled) return;
    _settled = true;
    if (_left) late._settled(this);
  }
}
