import 'dart:collection';

import 'package:call_engine/call_engine.dart' as ce;
import 'package:telecom/telecom.dart' as tc;

import '../../core/logging/app_log.dart';

/// A bounded log of what happened to calls in the app: registration and
/// call state changes with their reasons, audio routes, and the call's
/// statistics (round trip, jitter, loss, codec, relay). The diagnostics
/// export (Settings) merges it with the phone's own log of Telecom, audio
/// focus, the foreground service and the ringer (`Telecom.callDiagnostics`).
///
/// Lines hold no phone numbers, names, SIP logins or tokens: only states,
/// reasons, numbers of the media and short call ids made from the order of
/// the calls.
class CallDiagnosticsLog {
  CallDiagnosticsLog({DateTime Function()? clock, this.capacity = 600}) : _clock = clock ?? DateTime.now;

  final DateTime Function() _clock;
  final int capacity;
  final ListQueue<String> _lines = ListQueue<String>();
  final Map<String, int> _callNumbers = <String, int>{};
  DateTime? _lastStats;

  /// A short id for a call: "c1", "c2", ... in the order the log met them.
  String callRef(String key) => 'c${_callNumbers.putIfAbsent(key, () => _callNumbers.length + 1)}';

  /// Records [event] with [detail] for the diagnostics; on a computer the
  /// log file gets [fields], typed (`logEvents`), never the text.
  void record(String event, [String detail = '', Map<String, Object?> fields = const {}]) {
    final stamp = _stamp(_clock());
    _lines.addLast(detail.isEmpty ? '$stamp $event' : '$stamp $event $detail');
    appLog?.log(event, fields);
    while (_lines.length > capacity) {
      _lines.removeFirst();
    }
  }

  void registration(int system, ce.RegistrationState state, ce.CallEngineErrorCode? error) {
    record('sip_registration', 'system=$system state=${state.name}${error == null ? '' : ' error=${error.name}'}', {
      'system': system,
      'state': state.name,
      'error': ?error?.name,
    });
  }

  /// A step of a SIP socket's start: where a connect or a registration
  /// stalled, and the server's restarts (#2311).
  void sipStep(int system, ce.SipStep step, int ms, int? status) {
    record('sip_step', 'system=$system step=${step.name} ms=$ms${status == null ? '' : ' status=$status'}', {
      'system': system,
      'step': step.name,
      'ms': ms,
      'status': ?status,
    });
  }

  void callState(String key, ce.CallSnapshot snap) {
    final parts = <String>[
      'call=${callRef(key)}',
      'direction=${snap.direction.name}',
      'state=${snap.state.name}',
      if (snap.endReason != null) 'reason=${snap.endReason!.name}',
      if (snap.sipStatusCode != null) 'sip=${snap.sipStatusCode}',
    ];
    record('call_state', parts.join(' '), {
      'call': callRef(key),
      'direction': snap.direction.name,
      'state': snap.state.name,
      'reason': ?snap.endReason?.name,
      'sip': ?snap.sipStatusCode,
    });
  }

  /// The call's media statistics, at most every 10 seconds.
  void statistics(String key, ce.CallStatistics stats) {
    final last = _lastStats;
    if (last != null && stats.sampledAt.difference(last).inSeconds.abs() < 10) return;
    _lastStats = stats.sampledAt;
    final parts = <String>[
      'call=${callRef(key)}',
      if (stats.codec != null) 'codec=${stats.codec}',
      if (stats.rttMs != null) 'rtt_ms=${stats.rttMs}',
      if (stats.jitterMs != null) 'jitter_ms=${stats.jitterMs}',
      if (stats.packetsLostPercent != null) 'loss_percent=${stats.packetsLostPercent!.toStringAsFixed(1)}',
      if (stats.packetsReceived != null) 'packets_received=${stats.packetsReceived}',
      if (stats.bytesReceived != null) 'bytes_received=${stats.bytesReceived}',
      if (stats.relayed != null) 'relayed=${stats.relayed}',
    ];
    record('rtp_stats', parts.join(' '), {
      'call': callRef(key),
      'codec': ?stats.codec,
      'rtt_ms': ?stats.rttMs,
      'jitter_ms': ?stats.jitterMs,
      'loss_percent': ?stats.packetsLostPercent,
      'packets_received': ?stats.packetsReceived,
      'bytes_received': ?stats.bytesReceived,
      'relayed': ?stats.relayed,
    });
  }

  void route(tc.AudioRoute? current, int available) {
    record('audio_route', 'current=${current?.type.name ?? 'none'} available=$available', {
      'current': current?.type.name ?? 'none',
      'available': available,
    });
  }

  List<String> get lines => List<String>.unmodifiable(_lines);

  /// This log and the phone's, in time order.
  static List<String> merge(List<String> app, List<String> phone) {
    final all = <String>[...app, ...phone]..sort();
    return all;
  }

  static String _stamp(DateTime t) {
    final u = t.toUtc();
    String two(int v) => v.toString().padLeft(2, '0');
    final ms = u.millisecond.toString().padLeft(3, '0');
    return '${u.year}-${two(u.month)}-${two(u.day)}T${two(u.hour)}:${two(u.minute)}:${two(u.second)}.${ms}Z';
  }
}
