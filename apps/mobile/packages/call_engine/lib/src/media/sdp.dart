/// SDP media direction attribute for an `m=audio` section.
enum SdpDirection {
  sendrecv,
  sendonly,
  recvonly,
  inactive,
}

/// Default codec priority matching NeoPBX Asterisk WebRTC endpoints:
/// Opus first, then G.711 (A-law and u-law), then G.722.
const List<String> defaultAudioCodecOrder = <String>[
  'opus',
  'pcma',
  'pcmu',
  'g722',
];

/// Reorders payload types on the `m=audio` line so [preferred] codecs come first,
/// followed by `telephone-event` (RFC 4733 DTMF) and remaining payloads.
String prioritizeAudioCodecs(
  String sdp, {
  List<String> preferred = defaultAudioCodecOrder,
}) {
  final lineEnding = sdp.contains('\r\n') ? '\r\n' : '\n';
  final lines = sdp.split(RegExp(r'\r?\n'));

  var audioStart = -1;
  var audioEnd = lines.length;
  for (var i = 0; i < lines.length; i++) {
    if (lines[i].startsWith('m=audio ')) {
      audioStart = i;
      for (var j = i + 1; j < lines.length; j++) {
        if (lines[j].startsWith('m=')) {
          audioEnd = j;
          break;
        }
      }
      break;
    }
  }
  if (audioStart < 0) {
    return sdp;
  }

  final mParts = lines[audioStart].split(' ');
  if (mParts.length <= 4) {
    return sdp;
  }

  final headerPrefix = mParts.sublist(0, 3);
  final payloadTypes = mParts.sublist(3);

  // Map payload type -> lowercase codec name from a=rtpmap:<pt> <name>/...
  // Standard static payload types 0 (PCMU), 8 (PCMA), 9 (G722) work even
  // without an explicit rtpmap line.
  final ptToCodec = <String, String>{
    '0': 'pcmu',
    '8': 'pcma',
    '9': 'g722',
  };
  final rtpmapRegex = RegExp(r'^a=rtpmap:(\d+)\s+([^/\s]+)');
  for (var i = audioStart + 1; i < audioEnd; i++) {
    final match = rtpmapRegex.firstMatch(lines[i]);
    if (match != null) {
      ptToCodec[match.group(1)!] = match.group(2)!.toLowerCase();
    }
  }

  final normalizedPreferred = preferred.map((c) => c.toLowerCase()).toList();
  final ordered = <String>[];
  final placed = <String>{};

  for (final wanted in normalizedPreferred) {
    for (final pt in payloadTypes) {
      if (!placed.contains(pt) && ptToCodec[pt] == wanted) {
        ordered.add(pt);
        placed.add(pt);
      }
    }
  }

  // Keep RFC 4733 telephone-event payloads right after the preferred codecs.
  for (final pt in payloadTypes) {
    if (!placed.contains(pt) && ptToCodec[pt] == 'telephone-event') {
      ordered.add(pt);
      placed.add(pt);
    }
  }

  // Preserve remaining payload types in their original order.
  for (final pt in payloadTypes) {
    if (!placed.contains(pt)) {
      ordered.add(pt);
      placed.add(pt);
    }
  }

  lines[audioStart] = <String>[...headerPrefix, ...ordered].join(' ');
  return lines.join(lineEnding);
}

/// Reads the effective [SdpDirection] of the `m=audio` section in [sdp].
SdpDirection readAudioDirection(String sdp) {
  final lines = sdp.split(RegExp(r'\r?\n'));
  var sessionDirection = SdpDirection.sendrecv;
  var inAudio = false;
  SdpDirection? audioDirection;

  for (final raw in lines) {
    final line = raw.trim();
    if (line.startsWith('m=')) {
      inAudio = line.startsWith('m=audio ');
      continue;
    }
    final parsed = _parseDirectionLine(line);
    if (parsed == null) {
      continue;
    }
    if (inAudio) {
      audioDirection = parsed;
      break;
    } else if (audioDirection == null && !_seenAnyMedia(lines, raw)) {
      sessionDirection = parsed;
    }
  }
  return audioDirection ?? sessionDirection;
}

bool _seenAnyMedia(List<String> lines, String target) {
  for (final line in lines) {
    if (identical(line, target)) {
      return false;
    }
    if (line.startsWith('m=')) {
      return true;
    }
  }
  return false;
}

/// Returns true when the remote SDP puts the audio stream on hold.
bool isRemoteHoldSdp(String sdp) {
  final dir = readAudioDirection(sdp);
  if (dir == SdpDirection.sendonly || dir == SdpDirection.inactive) {
    return true;
  }
  // Legacy RFC 2543 hold uses connection address 0.0.0.0.
  return RegExp(r'^c=IN IP4 0\.0\.0\.0\r?$', multiLine: true).hasMatch(sdp);
}

/// Sets or replaces the direction attribute in the `m=audio` section of [sdp].
String setAudioDirection(String sdp, SdpDirection direction) {
  final lineEnding = sdp.contains('\r\n') ? '\r\n' : '\n';
  final lines = sdp.split(RegExp(r'\r?\n'));

  var audioStart = -1;
  var audioEnd = lines.length;
  for (var i = 0; i < lines.length; i++) {
    if (lines[i].startsWith('m=audio ')) {
      audioStart = i;
      for (var j = i + 1; j < lines.length; j++) {
        if (lines[j].startsWith('m=')) {
          audioEnd = j;
          break;
        }
      }
      break;
    }
  }
  if (audioStart < 0) {
    return sdp;
  }

  final attrLine = 'a=${direction.name}';
  for (var i = audioStart + 1; i < audioEnd; i++) {
    if (_parseDirectionLine(lines[i].trim()) != null) {
      lines[i] = attrLine;
      return lines.join(lineEnding);
    }
  }

  // Insert before trailing blank line if present.
  var insertAt = audioEnd;
  while (insertAt > audioStart + 1 && lines[insertAt - 1].isEmpty) {
    insertAt--;
  }
  lines.insert(insertAt, attrLine);
  return lines.join(lineEnding);
}

/// Checks whether [sdp] advertises DTLS-SRTP (`a=fingerprint` and `a=setup`).
bool hasDtlsSrtp(String sdp) {
  return sdp.contains('a=fingerprint:') && sdp.contains('a=setup:');
}

SdpDirection? _parseDirectionLine(String line) {
  return switch (line) {
    'a=sendrecv' => SdpDirection.sendrecv,
    'a=sendonly' => SdpDirection.sendonly,
    'a=recvonly' => SdpDirection.recvonly,
    'a=inactive' => SdpDirection.inactive,
    _ => null,
  };
}

/// Whether an offer says where the sound can go. One made without a network does
/// not, and once Asterisk has had it, no later offer brings the call any sound.
bool hasAddress(String sdp) => sdp.contains('a=candidate:');
