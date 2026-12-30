import 'package:meta/meta.dart';

import 'call_state.dart';
import 'call_statistics.dart';

/// Remote party identity reported by SIP headers (`From`, `To`, `P-Asserted-Identity`).
@immutable
class CallParty {
  const CallParty({
    required this.number,
    this.displayName = '',
  });

  final String number;
  final String displayName;

  CallParty copyWith({
    String? number,
    String? displayName,
  }) {
    return CallParty(
      number: number ?? this.number,
      displayName: displayName ?? this.displayName,
    );
  }

  @override
  bool operator ==(Object other) {
    if (identical(this, other)) {
      return true;
    }
    return other is CallParty &&
        other.number == number &&
        other.displayName == displayName;
  }

  @override
  int get hashCode => Object.hash(number, displayName);

  @override
  String toString() => 'CallParty(number: $number, displayName: $displayName)';
}

/// Immutable snapshot of one call managed by the call engine.
@immutable
class CallSnapshot {
  const CallSnapshot({
    required this.id,
    required this.direction,
    required this.state,
    required this.remote,
    required this.createdAt,
    this.answeredAt,
    this.endedAt,
    this.endReason,
    this.sipStatusCode,
    this.sipReasonPhrase,
    this.localHold = false,
    this.remoteHold = false,
    this.transferring = false,
    this.merged = false,
    this.takeCallId,
    this.serverCallId,
    this.statistics,
    this.muted = false,
    this.microphoneMissing = false,
    this.microphoneChangedTo,
  });

  final String id;
  final CallDirection direction;
  final CallState state;
  final CallParty remote;
  final DateTime createdAt;
  final DateTime? answeredAt;
  final DateTime? endedAt;
  final CallEndReason? endReason;

  /// SIP status code when the call ended from a SIP failure (for example 486, 500).
  final int? sipStatusCode;

  /// SIP reason phrase accompanying [sipStatusCode], when present.
  final String? sipReasonPhrase;

  final bool localHold;
  final bool remoteHold;
  final bool transferring;

  /// True after two calls were merged into a three-way conference on this call.
  final bool merged;

  /// Value of `X-NeoPBX-Take` on an incoming INVITE, when present.
  final String? takeCallId;

  /// The server's id of this call from the incoming INVITE (`X-NeoPBX-Call`),
  /// when the server sent it.
  final String? serverCallId;

  final CallStatistics? statistics;

  /// True while a call placed with the microphone optional (an emergency
  /// number) runs without one: the other side hears nothing from here.
  final bool microphoneMissing;

  /// The other side hears nothing: the person muted the microphone, or only
  /// this call.
  final bool muted;

  /// The name of the microphone the call took when its own went away (''
  /// without a name); null while it has its first.
  final String? microphoneChangedTo;

  bool get isEnded => state == CallState.ended;

  bool get isLive => state != CallState.ended;

  bool get isRinging =>
      state == CallState.ringingIn ||
      state == CallState.ringingOut ||
      state == CallState.earlyMedia;

  bool get isEstablished =>
      state == CallState.answered ||
      state == CallState.heldByMe ||
      state == CallState.heldByRemote ||
      state == CallState.reconnecting;

  CallSnapshot copyWith({
    String? id,
    CallDirection? direction,
    CallState? state,
    CallParty? remote,
    DateTime? createdAt,
    DateTime? answeredAt,
    DateTime? endedAt,
    CallEndReason? endReason,
    int? sipStatusCode,
    String? sipReasonPhrase,
    bool? localHold,
    bool? remoteHold,
    bool? transferring,
    bool? merged,
    String? takeCallId,
    String? serverCallId,
    CallStatistics? statistics,
    bool clearStatistics = false,
    bool? muted,
    bool? microphoneMissing,
    String? Function()? microphoneChangedTo,
  }) {
    return CallSnapshot(
      id: id ?? this.id,
      direction: direction ?? this.direction,
      state: state ?? this.state,
      remote: remote ?? this.remote,
      createdAt: createdAt ?? this.createdAt,
      answeredAt: answeredAt ?? this.answeredAt,
      endedAt: endedAt ?? this.endedAt,
      endReason: endReason ?? this.endReason,
      sipStatusCode: sipStatusCode ?? this.sipStatusCode,
      sipReasonPhrase: sipReasonPhrase ?? this.sipReasonPhrase,
      localHold: localHold ?? this.localHold,
      remoteHold: remoteHold ?? this.remoteHold,
      transferring: transferring ?? this.transferring,
      merged: merged ?? this.merged,
      takeCallId: takeCallId ?? this.takeCallId,
      serverCallId: serverCallId ?? this.serverCallId,
      statistics: clearStatistics ? null : (statistics ?? this.statistics),
      muted: muted ?? this.muted,
      microphoneMissing: microphoneMissing ?? this.microphoneMissing,
      microphoneChangedTo: microphoneChangedTo == null ? this.microphoneChangedTo : microphoneChangedTo(),
    );
  }

  @override
  bool operator ==(Object other) {
    if (identical(this, other)) {
      return true;
    }
    return other is CallSnapshot &&
        other.id == id &&
        other.direction == direction &&
        other.state == state &&
        other.remote == remote &&
        other.createdAt == createdAt &&
        other.answeredAt == answeredAt &&
        other.endedAt == endedAt &&
        other.endReason == endReason &&
        other.sipStatusCode == sipStatusCode &&
        other.sipReasonPhrase == sipReasonPhrase &&
        other.localHold == localHold &&
        other.remoteHold == remoteHold &&
        other.transferring == transferring &&
        other.merged == merged &&
        other.takeCallId == takeCallId &&
        other.serverCallId == serverCallId &&
        other.statistics == statistics &&
        other.muted == muted &&
        other.microphoneMissing == microphoneMissing &&
        other.microphoneChangedTo == microphoneChangedTo;
  }

  @override
  int get hashCode => Object.hash(
        id,
        direction,
        state,
        remote,
        createdAt,
        answeredAt,
        endedAt,
        endReason,
        sipStatusCode,
        sipReasonPhrase,
        localHold,
        remoteHold,
        transferring,
        merged,
        takeCallId,
        serverCallId,
        statistics,
        muted,
        microphoneMissing,
        microphoneChangedTo,
      );

  @override
  String toString() =>
      'CallSnapshot(id: $id, direction: $direction, state: $state, '
      'remote: ${remote.number}, endReason: $endReason, '
      'sipStatusCode: $sipStatusCode)';
}
