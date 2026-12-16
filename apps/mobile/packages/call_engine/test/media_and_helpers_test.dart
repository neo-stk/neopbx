import 'package:call_engine/call_engine.dart';
import 'package:flutter_test/flutter_test.dart';

import 'fakes.dart';

void main() {
  group('SDP codec order and hold helpers', () {
    test('places Opus first, then G.711 (PCMA, PCMU), then G.722 and DTMF', () {
      const sdp = 'v=0\r\n'
          'o=- 1 1 IN IP4 192.0.2.1\r\n'
          's=-\r\n'
          't=0 0\r\n'
          'm=audio 9 UDP/TLS/RTP/SAVPF 9 0 8 111 126 105\r\n'
          'a=rtpmap:9 G722/8000\r\n'
          'a=rtpmap:0 PCMU/8000\r\n'
          'a=rtpmap:8 PCMA/8000\r\n'
          'a=rtpmap:111 opus/48000/2\r\n'
          'a=rtpmap:126 telephone-event/8000\r\n'
          'a=rtpmap:105 CN/8000\r\n';

      final reordered = prioritizeAudioCodecs(sdp);
      expect(
        reordered,
        contains('m=audio 9 UDP/TLS/RTP/SAVPF 111 8 0 9 126 105\r\n'),
      );
      expect(prioritizeAudioCodecs(reordered), reordered);
    });

    test('reads and replaces audio direction and detects remote hold', () {
      final sendrecv = buildTestSdp(direction: SdpDirection.sendrecv);
      expect(readAudioDirection(sendrecv), SdpDirection.sendrecv);
      expect(isRemoteHoldSdp(sendrecv), isFalse);
      expect(hasDtlsSrtp(sendrecv), isTrue);

      final sendonly = setAudioDirection(sendrecv, SdpDirection.sendonly);
      expect(readAudioDirection(sendonly), SdpDirection.sendonly);
      expect(isRemoteHoldSdp(sendonly), isTrue);

      final inactive = setAudioDirection(sendrecv, SdpDirection.inactive);
      expect(readAudioDirection(inactive), SdpDirection.inactive);
      expect(isRemoteHoldSdp(inactive), isTrue);

      final recvonly = setAudioDirection(sendrecv, SdpDirection.recvonly);
      expect(readAudioDirection(recvonly), SdpDirection.recvonly);
      expect(isRemoteHoldSdp(recvonly), isFalse);

      final zeroIp = buildTestSdp(connectionIp: '0.0.0.0');
      expect(isRemoteHoldSdp(zeroIp), isTrue);
    });
  });

  group('Audio statistics parser', () {
    test('extracts RTT, jitter, packet loss percentage and codec', () {
      final now = DateTime.utc(2026, 12, 7, 10, 0);
      final stats = parseCallStatistics(
        <RtcStatEntry>[
          RtcStatEntry(
            id: 'codec-1',
            type: 'codec',
            values: <String, Object?>{'mimeType': 'audio/opus'},
          ),
          RtcStatEntry(
            id: 'in-1',
            type: 'inbound-rtp',
            values: <String, Object?>{
              'kind': 'audio',
              'codecId': 'codec-1',
              'jitter': 0.0125,
              'packetsReceived': 195,
              'packetsLost': 5,
            },
          ),
          RtcStatEntry(
            id: 'cp-1',
            type: 'candidate-pair',
            values: <String, Object?>{
              'state': 'succeeded',
              'nominated': true,
              'currentRoundTripTime': 0.042,
            },
          ),
        ],
        sampledAt: now,
      );

      expect(stats.sampledAt, now);
      expect(stats.rttMs, 42);
      expect(stats.jitterMs, 13);
      expect(stats.packetsLostPercent, closeTo(2.5, 0.001));
      expect(stats.codec, 'opus');
    });

    test('falls back to remote-inbound-rtp RTT and tolerates missing fields', () {
      final now = DateTime.utc(2026, 12, 7, 10, 0);
      final stats = parseCallStatistics(
        <RtcStatEntry>[
          RtcStatEntry(
            id: 'rin-1',
            type: 'remote-inbound-rtp',
            values: <String, Object?>{
              'kind': 'audio',
              'roundTripTime': 0.085,
            },
          ),
        ],
        sampledAt: now,
      );

      expect(stats.rttMs, closeTo(85.0, 0.001));
      expect(stats.jitterMs, isNull);
      expect(stats.packetsLostPercent, isNull);
      expect(stats.codec, isNull);
    });

    test('reads the seconds captured from the local track, and only from it', () {
      RtcStatEntry source(String track, Object? seconds) => RtcStatEntry(
            id: 'source-$track',
            type: 'media-source',
            values: <String, Object?>{
              'kind': 'audio',
              'trackIdentifier': track,
              'totalSamplesDuration': seconds,
            },
          );
      final video = RtcStatEntry(
        id: 'video',
        type: 'media-source',
        values: const <String, Object?>{'kind': 'video', 'totalSamplesDuration': 9.0},
      );
      expect(capturedAudioSeconds([video, source('mic-2', 3.5)], 'mic-2'), 3.5);
      expect(capturedAudioSeconds([source('mic-1', 3.5)], 'mic-2'), isNull, reason: 'another track');
      expect(capturedAudioSeconds([source('mic-2', '1.25')], 'mic-2'), 1.25);
      expect(capturedAudioSeconds([video], 'mic-2'), isNull);
      expect(capturedAudioSeconds(const <RtcStatEntry>[], 'mic-2'), isNull);
    });
  });

  group('dialTarget, normalizeDtmfTones, mapSessionEndReason, matchEngineCall',
      () {
    test('cleans dial targets and rejects non-dialable strings', () {
      expect(dialTarget('+49 (30) 23125-100'), '+493023125100');
      expect(dialTarget(' 201 '), '201');
      expect(dialTarget('*97#'), '*97#');
      expect(dialTarget(''), isNull);
      expect(dialTarget('alice@example.com'), isNull);
      expect(dialTarget('123456789012345678901234567890123'), isNull);
    });

    test('normalizes DTMF keys and rejects invalid characters', () {
      expect(normalizeDtmfTones('159#a*d'), '159#A*D');
      expect(normalizeDtmfTones(''), isNull);
      expect(normalizeDtmfTones('12E'), isNull);
    });

    test('maps every SIP session end cause to the fixed CallEndReason', () {
      expect(
        mapSessionEndReason(
          const SipSessionEnd(originator: SipEndOriginator.remote),
          transferredOk: true,
        ),
        CallEndReason.transferred,
      );
      expect(
        mapSessionEndReason(
          const SipSessionEnd(
            originator: SipEndOriginator.remote,
            statusCode: 487,
            answeredElsewhere: true,
          ),
          transferredOk: false,
        ),
        CallEndReason.answeredElsewhere,
      );
      expect(
        mapSessionEndReason(
          const SipSessionEnd(
            originator: SipEndOriginator.remote,
            statusCode: 486,
          ),
          transferredOk: false,
        ),
        CallEndReason.busy,
      );
      expect(
        mapSessionEndReason(
          const SipSessionEnd(
            originator: SipEndOriginator.remote,
            statusCode: 603,
          ),
          transferredOk: false,
        ),
        CallEndReason.declined,
      );
      expect(
        mapSessionEndReason(
          const SipSessionEnd(
            originator: SipEndOriginator.remote,
            statusCode: 404,
          ),
          transferredOk: false,
        ),
        CallEndReason.notFound,
      );
      expect(
        mapSessionEndReason(
          const SipSessionEnd(
            originator: SipEndOriginator.remote,
            statusCode: 408,
          ),
          transferredOk: false,
        ),
        CallEndReason.noAnswer,
      );
      expect(
        mapSessionEndReason(
          const SipSessionEnd(
            originator: SipEndOriginator.remote,
            statusCode: 480,
          ),
          transferredOk: false,
        ),
        CallEndReason.unavailable,
      );
      expect(
        mapSessionEndReason(
          const SipSessionEnd(
            originator: SipEndOriginator.system,
            cause: 'connection_error',
          ),
          transferredOk: false,
        ),
        CallEndReason.lostNetwork,
      );
      expect(
        mapSessionEndReason(
          const SipSessionEnd(
            originator: SipEndOriginator.remote,
            cause: 'bye',
          ),
          transferredOk: false,
        ),
        CallEndReason.remoteHangup,
      );
      expect(
        mapSessionEndReason(
          const SipSessionEnd(
            originator: SipEndOriginator.local,
            cause: 'terminated',
          ),
          transferredOk: false,
        ),
        CallEndReason.localHangup,
      );
      expect(
        mapSessionEndReason(
          const SipSessionEnd(
            originator: SipEndOriginator.remote,
            statusCode: 500,
          ),
          transferredOk: false,
        ),
        CallEndReason.failed,
      );
    });

    test('matches engine calls against server live calls for three-way merge',
        () {
      final now = DateTime.utc(2026, 12, 7, 10, 0);
      final snap = CallSnapshot(
        id: 'call-1',
        direction: CallDirection.outgoing,
        state: CallState.answered,
        remote: const CallParty(number: '00493023125100'),
        createdAt: now,
      );

      final live = <ServerLiveCall>[
        ServerLiveCall(
          id: 'srv-ended',
          state: 'ended',
          from: const ServerLiveParty(deviceId: 'dev-1', extension: '200'),
          to: const ServerLiveParty(number: '+493023125100'),
        ),
        ServerLiveCall(
          id: 'srv-other-device',
          state: 'answered',
          from: const ServerLiveParty(deviceId: 'dev-9', extension: '202'),
          to: const ServerLiveParty(number: '+493023125100'),
        ),
        ServerLiveCall(
          id: 'srv-match',
          state: 'answered',
          from: const ServerLiveParty(deviceId: 'dev-1', extension: '200'),
          to: const ServerLiveParty(number: '+493023125100'),
        ),
      ];

      expect(matchEngineCall(snap, live, 'dev-1'), 'srv-match');

      // Ambiguous duplicate live calls return null.
      final duplicate = <ServerLiveCall>[
        ...live,
        ServerLiveCall(
          id: 'srv-match-2',
          state: 'answered',
          from: const ServerLiveParty(deviceId: 'dev-1', extension: '200'),
          to: const ServerLiveParty(number: '03023125100'),
        ),
      ];
      expect(matchEngineCall(snap, duplicate, 'dev-1'), isNull);
      // The INVITE named the call (X-NeoPBX-Call): that one, even when two
      // calls come from the same number (#761).
      expect(
          matchEngineCall(
              snap.copyWith(serverCallId: 'srv-match-2'), duplicate, 'dev-1'),
          'srv-match-2');
    });
  });
}
