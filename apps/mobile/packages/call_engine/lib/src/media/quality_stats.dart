import 'dart:math';

import 'package:meta/meta.dart';

import '../models/call_statistics.dart';

/// Platform-independent representation of one W3C WebRTC `RTCStats` report.
@immutable
class RtcStatEntry {
  RtcStatEntry({
    required this.id,
    required this.type,
    required Map<String, Object?> values,
  }) : values = Map<String, Object?>.unmodifiable(values);

  final String id;
  final String type;
  final Map<String, Object?> values;
}

/// Parses audio quality metrics from a WebRTC stats snapshot.
///
/// Mirrors `web-ui/src/lib/softphone/quality.ts`: reads round-trip time from
/// the nominated/selected candidate pair (with fallback to
/// `remote-inbound-rtp`), jitter and packet loss percentage from audio
/// `inbound-rtp`, and the lowercase receive codec name from `codec.mimeType`.
CallStatistics parseCallStatistics(
  Iterable<RtcStatEntry> reports, {
  required DateTime sampledAt,
}) {
  final list = reports.toList(growable: false);
  final byId = <String, RtcStatEntry>{
    for (final entry in list) entry.id: entry,
  };

  RtcStatEntry? inbound;
  RtcStatEntry? nominatedPair;
  RtcStatEntry? selectedPair;
  RtcStatEntry? remoteInbound;

  for (final s in list) {
    final kind = s.values['kind'] ?? s.values['mediaType'];
    if (s.type == 'inbound-rtp' && kind == 'audio') {
      inbound ??= s;
    } else if (s.type == 'remote-inbound-rtp' && kind == 'audio') {
      remoteInbound ??= s;
    } else if (s.type == 'candidate-pair') {
      if (s.values['nominated'] == true && s.values['state'] == 'succeeded') {
        nominatedPair ??= s;
      }
      if (s.values['selected'] == true) {
        selectedPair ??= s;
      }
    }
  }

  final pair = nominatedPair ?? selectedPair;
  var rttSeconds = _asDouble(pair?.values['currentRoundTripTime']);
  rttSeconds ??= _asDouble(remoteInbound?.values['roundTripTime']);

  final jitterSeconds = _asDouble(inbound?.values['jitter']);
  final packetsLost = _asInt(inbound?.values['packetsLost']);
  final packetsReceived = _asInt(inbound?.values['packetsReceived']);
  final concealedSamples = _asInt(inbound?.values['concealedSamples']);
  final totalSamplesReceived = _asInt(inbound?.values['totalSamplesReceived']);
  final bytesReceived = _asInt(inbound?.values['bytesReceived']);

  bool? relayed;
  if (pair != null) {
    final localId = pair.values['localCandidateId']?.toString();
    final remoteId = pair.values['remoteCandidateId']?.toString();
    final localType = localId == null
        ? null
        : byId[localId]?.values['candidateType']?.toString().toLowerCase();
    final remoteType = remoteId == null
        ? null
        : byId[remoteId]?.values['candidateType']?.toString().toLowerCase();
    if (localType != null || remoteType != null) {
      relayed = localType == 'relay' || remoteType == 'relay';
    }
  }

  double? lossPercent;
  if (packetsLost != null &&
      packetsReceived != null &&
      packetsLost + packetsReceived > 0) {
    final clampedLost = max(packetsLost, 0);
    lossPercent =
        ((clampedLost / (packetsLost + packetsReceived)) * 1000).round() / 10.0;
  }

  String? codec;
  final codecId = inbound?.values['codecId'];
  if (codecId != null) {
    final codecEntry = byId[codecId.toString()];
    final mime = codecEntry?.values['mimeType'];
    if (mime is String && mime.isNotEmpty) {
      final parts = mime.split('/');
      codec = (parts.length > 1 ? parts[1] : mime).toLowerCase();
    }
  }

  return CallStatistics(
    sampledAt: sampledAt,
    rttMs: rttSeconds == null ? null : (rttSeconds * 1000).round(),
    jitterMs: jitterSeconds == null ? null : (jitterSeconds * 1000).round(),
    packetsLostPercent: lossPercent,
    codec: codec,
    packetsReceived: packetsReceived,
    packetsLost: packetsLost,
    concealedSamples: concealedSamples,
    totalSamplesReceived: totalSamplesReceived,
    bytesReceived: bytesReceived,
    relayed: relayed,
  );
}

/// Seconds of audio captured so far from the local track [trackId], from
/// its `media-source` report; null when the report does not say.
///
/// It stops growing when the microphone stops delivering sound (unplugged,
/// taken by another program, switched off in the system's privacy
/// settings), also while the track is attached and the call goes on.
double? capturedAudioSeconds(Iterable<RtcStatEntry> reports, String trackId) {
  for (final s in reports) {
    if (s.type != 'media-source' || s.values['kind'] != 'audio') continue;
    final track = s.values['trackIdentifier'];
    if (track != null && track.toString() != trackId) continue;
    final seconds = _asDouble(s.values['totalSamplesDuration']);
    if (seconds != null) return seconds;
  }
  return null;
}

double? _asDouble(Object? value) {
  if (value is num && value.isFinite) {
    return value.toDouble();
  }
  if (value is String) {
    final parsed = double.tryParse(value);
    if (parsed != null && parsed.isFinite) {
      return parsed;
    }
  }
  return null;
}

int? _asInt(Object? value) {
  if (value is int) {
    return value;
  }
  if (value is double && value.isFinite) {
    return value.round();
  }
  if (value is String) {
    return int.tryParse(value);
  }
  return null;
}
