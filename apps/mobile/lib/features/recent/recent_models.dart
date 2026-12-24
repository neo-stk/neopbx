import 'package:flutter/foundation.dart';

import '../recordings/recordings_repository.dart' show MissingSide;

/// Filter chips at the top of Recent calls.
enum RecentFilter { all, missed, incoming, outgoing }

/// A call's kind seen from the person's own extension.
enum RecentCallKind { incoming, outgoing, missed }

/// Call quality summary attached to a leg by the server when available
/// (matching the server's `legs[].quality` payload).
@immutable
class CallQualityInfo {
  const CallQualityInfo({
    required this.level,
    this.mos,
    this.reason = '',
    this.packetsLostPercent,
    this.jitterMs,
    this.rttMs,
    this.codec = '',
  });

  /// Parses `legs[].quality` when the server provides it; null otherwise.
  static CallQualityInfo? tryParse(Object? raw) {
    if (raw is! Map<String, Object?>) return null;
    final level = raw['level'] is String ? raw['level']! as String : '';
    final mosRaw = raw['mos'];
    final mos = mosRaw is num ? mosRaw.toDouble() : null;
    if (level.isEmpty && mos == null) return null;
    final avg = raw['average'] is Map<String, Object?> ? raw['average']! as Map<String, Object?> : null;
    double? numField(String k) {
      final v = avg?[k];
      return v is num ? v.toDouble() : null;
    }

    return CallQualityInfo(
      level: level,
      mos: mos,
      reason: raw['reason'] is String ? raw['reason']! as String : '',
      packetsLostPercent: numField('packets_lost_percent'),
      jitterMs: numField('jitter_ms'),
      rttMs: numField('rtt_ms'),
      codec: raw['codec'] is String ? raw['codec']! as String : '',
    );
  }

  /// "good", "fair" or "poor".
  final String level;
  final double? mos;

  /// "packet_loss", "latency", "jitter", "no_audio" or empty.
  final String reason;
  final double? packetsLostPercent;
  final double? jitterMs;
  final double? rttMs;
  final String codec;

  bool get isWeak => level == 'poor' || level == 'fair';
}

/// One row of the Recent calls list.
@immutable
class RecentCallItem {
  const RecentCallItem({
    required this.id,
    required this.kind,
    required this.name,
    required this.number,
    required this.callbackNumber,
    required this.startedAt,
    required this.talkDuration,
    this.elsewhere = false,
    this.lineName = '',
    this.queueName = '',
    this.deviceName = '',
    this.anonymous = false,
    this.hasRecording = false,
    this.helpLine = false,
    this.fax = false,
    this.missedAsFax = false,
  });

  final String id;
  final RecentCallKind kind;

  /// The call was a fax (`kind: fax`): its own icon and the word Fax.
  final bool fax;

  /// A missed call that was diverted as a fax and delivered no page
  /// (`missed_as_fax`): "Missed call, sounded like a fax machine".

  /// The other side's name; empty when unknown.
  final String name;

  /// Raw number or extension; empty when hidden.
  final String number;

  /// Number to pass to `callStarterProvider`; empty when hidden.
  final String callbackNumber;
  final DateTime startedAt;
  final Duration talkDuration;

  /// Another extension answered this incoming call (pickup or ring group).
  final bool elsewhere;

  /// Trunk or DID line the call came in or went out on, if known.
  final String lineName;

  /// Queue name if the call passed through a queue, if known.
  final String queueName;

  /// Which of the person's own devices handled the call, if known.
  final String deviceName;
  final bool anonymous;
  final bool hasRecording;

  /// A call to a help line: the server keeps no number of it (decision
  /// P86), the list shows "Help line" and offers no call back.
  final bool helpLine;

  final bool missedAsFax;

  bool get canCallBack => callbackNumber.isNotEmpty;
}

/// One page of Recent calls from the server.
@immutable
class RecentCallsPage {
  const RecentCallsPage({required this.items, required this.total, required this.offset, this.noExtension = false});

  final List<RecentCallItem> items;
  final int total;
  final int offset;
  final bool noExtension;

  bool get hasMore => offset + items.length < total;
}

/// One speaker turn in a recording transcript.
@immutable
class TranscriptTurn {
  const TranscriptTurn({
    required this.channel,
    required this.speakerName,
    required this.startMs,
    required this.endMs,
    required this.text,
  });

  final int channel;
  final String speakerName;
  final int startMs;
  final int endMs;
  final String text;
}

/// Transcript and summary for one recording.
@immutable
class RecordingTranscript {
  const RecordingTranscript({
    required this.state,
    this.text = '',
    this.turns = const [],
    this.summary = '',
    this.summaryState = 'none',
    this.error = '',
  });

  /// "none", "pending", "done", "silent" or "failed".
  final String state;
  final String text;
  final List<TranscriptTurn> turns;
  final String summary;
  final String summaryState;
  final String error;
}

/// One recording attached to a call.
@immutable
class CallRecordingItem {
  const CallRecordingItem({
    required this.id,
    required this.state,
    required this.duration,
    this.missing = const [],
    this.transcript,
    this.transcriptForbidden = false,
  });

  final String id;

  /// "recording", "processing", "ready", "failed".
  final String state;
  final Duration duration;
  final List<MissingSide> missing;
  final RecordingTranscript? transcript;
  final bool transcriptForbidden;

  CallRecordingItem copyWith({RecordingTranscript? transcript, bool? transcriptForbidden}) => CallRecordingItem(
    id: id,
    state: state,
    duration: duration,
    missing: missing,
    transcript: transcript ?? this.transcript,
    transcriptForbidden: transcriptForbidden ?? this.transcriptForbidden,
  );
}

/// Full detail of one call.
@immutable
class RecentCallDetail {
  const RecentCallDetail({
    required this.call,
    this.quality,
    this.recordings = const [],
    this.recordingsForbidden = false,
  });

  final RecentCallItem call;
  final CallQualityInfo? quality;
  final List<CallRecordingItem> recordings;
  final bool recordingsForbidden;

  RecentCallDetail copyWith({
    RecentCallItem? call,
    CallQualityInfo? quality,
    List<CallRecordingItem>? recordings,
    bool? recordingsForbidden,
  }) => RecentCallDetail(
    call: call ?? this.call,
    quality: quality ?? this.quality,
    recordings: recordings ?? this.recordings,
    recordingsForbidden: recordingsForbidden ?? this.recordingsForbidden,
  );
}

/// Downloaded recording audio bytes with content type.
@immutable
class RecordingAudioData {
  const RecordingAudioData({required this.bytes, required this.mimeType});

  final Uint8List bytes;
  final String mimeType;
}
