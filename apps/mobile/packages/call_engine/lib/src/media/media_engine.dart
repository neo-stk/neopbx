import 'package:meta/meta.dart';

import '../models/ice_server.dart';
import 'quality_stats.dart';
import 'sdp.dart';

/// ICE connection state reported by a [CallPeerConnection].
enum PeerIceState {
  newState,
  checking,
  connected,
  completed,
  disconnected,
  failed,
  closed,
}

/// Capture options passed when opening the local microphone.
@immutable
class AudioCaptureConfig {
  const AudioCaptureConfig({
    this.echoCancellation = true,
    this.noiseSuppression = true,
    this.autoGainControl = true,
  });

  final bool echoCancellation;
  final bool noiseSuppression;
  final bool autoGainControl;

  @override
  bool operator ==(Object other) {
    if (identical(this, other)) {
      return true;
    }
    return other is AudioCaptureConfig &&
        other.echoCancellation == echoCancellation &&
        other.noiseSuppression == noiseSuppression &&
        other.autoGainControl == autoGainControl;
  }

  @override
  int get hashCode =>
      Object.hash(echoCancellation, noiseSuppression, autoGainControl);
}

/// Abstraction of a local microphone audio track.
abstract interface class LocalAudioTrack {
  String get id;

  /// The microphone the track captures from, as [MicrophoneWatch.microphones]
  /// names it; null where the platform does not say.
  String? get deviceId;
  bool get enabled;
  set enabled(bool value);
  Future<void> dispose();
}

/// The system's microphones, where the engine can watch them (computers,
/// where a headset is unplugged during a call).
abstract interface class MicrophoneWatch {
  /// Fires when the system's audio devices change.
  Stream<void> get changes;

  /// The microphones the system lists now, by device ID.
  Future<List<String>> microphones();

  /// The name the system gives the microphone [deviceId], null when it has
  /// none.
  Future<String?> nameOf(String deviceId);

  /// The microphone calls should use now, null when there is none to name.
  Future<String?> wantedMicrophone();

  /// Moves the running calls to another microphone, with the same track.
  /// Throws when it cannot be taken.
  Future<void> use(String deviceId);

  /// A call rings: looks the microphone and the speaker up, so that they are
  /// known when it is answered.
  Future<void> prepare();

  /// No call rings any more, and none was answered.
  void unprepare();

  /// [deviceId] delivers nothing: [wantedMicrophone] names another one.
  void failed(String deviceId);

  /// Another call: every microphone may work by now.
  void retry();
}

/// Abstraction of a WebRTC peer connection for one call.
///
/// Unit tests provide an in-memory fake implementing this interface while
/// production uses `FlutterWebRtcPeerConnection`.
abstract interface class CallPeerConnection {
  PeerIceState get iceState;
  Stream<PeerIceState> get iceStateChanges;

  /// Adds an audio transceiver before microphone capture starts (for outgoing offers).
  Future<void> addAudioTransceiver();

  /// Attaches or replaces the outgoing local audio track without renegotiation.
  Future<void> attachLocalTrack(LocalAudioTrack? track);

  /// Creates an SDP offer with Opus first, then G.711, sets it locally and
  /// waits for non-trickle ICE candidate gathering, [until] at the longest.
  Future<String> createOffer({
    bool iceRestart = false,
    Future<void>? until,
  });

  /// Applies a remote SDP offer to this peer connection.
  Future<void> setRemoteOffer(String sdp);

  /// Applies a remote SDP answer to this peer connection.
  ///
  /// Set [provisional] to true for SIP `183 Session Progress` early media
  /// (`pranswer`), so the subsequent `200 OK` final `answer` transitions
  /// cleanly to `stable`.
  Future<void> setRemoteAnswer(String sdp, {bool provisional = false});

  /// Creates an SDP answer with Opus first, then G.711, optionally setting
  /// [direction] (for example `recvonly` or `inactive` on hold), sets it locally
  /// and waits for non-trickle ICE candidate gathering.
  Future<String> createAnswer({SdpDirection? direction});

  /// Updates the audio transceiver direction and creates a re-INVITE SDP offer.
  Future<String> createReInviteOffer({
    required SdpDirection direction,
    bool iceRestart = false,
  });

  /// Goes back to what both sides agreed before an offer the far side did not
  /// take. Until then the offer decides what is received here, so a hold
  /// nobody took would leave the call silent.
  Future<void> withdrawOffer();

  /// Enables or disables playback of received remote audio tracks.
  Future<void> setRemoteAudioEnabled({required bool enabled});

  /// Sends RFC 4733 DTMF tones via the audio sender.
  ///
  /// Returns true when the peer connection sent them over RTP, or false when
  /// RFC 4733 is unavailable so the engine falls back to SIP INFO.
  Future<bool> sendDtmf(
    String tones, {
    int durationMs = 100,
    int interToneGapMs = 70,
  });

  /// Reads current WebRTC statistics reports.
  Future<List<RtcStatEntry>> getStats();

  /// Closes the peer connection and releases its resources.
  Future<void> close();
}

/// Factory for microphone tracks and WebRTC peer connections.
abstract interface class MediaEngine {
  /// Opens the local microphone with [config].
  ///
  /// Throws [CallEngineException] with `microphoneDenied` or
  /// `microphoneUnavailable` when capture fails.
  Future<LocalAudioTrack> openMicrophone(AudioCaptureConfig config);

  /// Watches the microphones; null where they are not watched (phones).
  MicrophoneWatch? get microphoneWatch;

  /// Creates a new peer connection configured with [iceServers] and DTLS-SRTP.
  Future<CallPeerConnection> createPeerConnection({
    required List<IceServer> iceServers,
    Duration? iceGatheringTimeout,
  });
}
