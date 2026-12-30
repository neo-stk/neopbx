import 'dart:async';

import 'package:flutter/foundation.dart' show visibleForTesting;
import 'package:flutter/services.dart';
import 'package:flutter_webrtc/flutter_webrtc.dart' as rtc;

import '../models/errors.dart';
import '../models/ice_server.dart';
import 'call_devices.dart';
import 'media_engine.dart';
import 'quality_stats.dart';
import 'sdp.dart';

/// Sets `track.enabled` inside a guarded zone so `flutter_webrtc`'s unawaited
/// `mediaStreamTrackSetEnable` channel call cannot surface an uncaught async
/// [PlatformException] when native WebRTC disposes a track wrapper during a
/// Unified Plan direction change (such as hold/resume) or teardown.
void _setTrackEnabled(rtc.MediaStreamTrack? track, bool enabled) {
  if (track == null) {
    return;
  }
  runZonedGuarded(
    () {
      track.enabled = enabled;
    },
    (Object error, StackTrace stackTrace) {
      // Ignore native track-disposed races on the fire-and-forget setter.
    },
  );
}

/// [LocalAudioTrack] backed by a `flutter_webrtc` audio stream and track.
class FlutterWebRtcLocalAudioTrack implements LocalAudioTrack {
  FlutterWebRtcLocalAudioTrack({
    required this.nativeStream,
    required this.nativeTrack,
    this.devices,
  }) : _enabled = nativeTrack.enabled;

  final rtc.MediaStream nativeStream;
  final rtc.MediaStreamTrack nativeTrack;

  /// The computer has one microphone in use, whichever track hears it.
  final CallDevices? devices;
  bool _enabled;
  bool _disposed = false;

  @override
  String get id => nativeTrack.id ?? '';

  @override
  String? get deviceId {
    if (devices?.microphoneInUse case final id?) {
      return id;
    }
    try {
      final id = nativeTrack.getSettings()['deviceId'];
      return id is String && id.isNotEmpty ? id : null;
    } catch (_) {
      return null;
    }
  }

  @override
  bool get enabled => _enabled;

  @override
  set enabled(bool value) {
    if (_disposed) {
      return;
    }
    _enabled = value;
    _setTrackEnabled(nativeTrack, value);
    if (value) {
      final waiting = _waiting.toList();
      _waiting.clear();
      for (final pc in waiting) {
        unawaited(
          FlutterWebRtcPeerConnection._betweenChanges(
            () => pc._attachUnmuted(this),
          ),
        );
      }
    }
  }

  /// Connections that take this track once it is unmuted.
  final Set<FlutterWebRtcPeerConnection> _waiting =
      <FlutterWebRtcPeerConnection>{};

  @override
  Future<void> dispose() async {
    if (_disposed) {
      return;
    }
    _disposed = true;
    _waiting.clear();
    try {
      await nativeTrack.stop();
    } catch (_) {
      // Ignore stop failures on already-stopped tracks.
    }
    try {
      await nativeStream.dispose();
    } catch (_) {
      // Ignore stream disposal failures during teardown.
    }
  }
}

/// [CallPeerConnection] backed by `flutter_webrtc` (`RTCPeerConnection`).
class FlutterWebRtcPeerConnection implements CallPeerConnection {
  FlutterWebRtcPeerConnection._({
    required rtc.RTCPeerConnection peerConnection,
    required bool hasIceServers,
    required Duration iceGatheringTimeout,
  }) : _pc = peerConnection,
       _hasIceServers = hasIceServers,
       _iceGatheringTimeout = iceGatheringTimeout {
    _open.add(this);
    _pc.onIceConnectionState = (rtc.RTCIceConnectionState state) {
      _iceState = _mapIceState(state);
      if (!_iceStateChanges.isClosed) {
        _iceStateChanges.add(_iceState);
      }
    };
    _pc.onTrack = (rtc.RTCTrackEvent event) {
      if (_closed) {
        return;
      }
      if (event.track.kind == 'audio') {
        _remoteAudioTracks.removeWhere((t) => t.id == event.track.id);
        _remoteAudioTracks.add(event.track);
        _setTrackEnabled(event.track, _remoteAudioEnabled);
      }
    };
  }

  final rtc.RTCPeerConnection _pc;
  final bool _hasIceServers;
  final Duration _iceGatheringTimeout;

  final StreamController<PeerIceState> _iceStateChanges =
      StreamController<PeerIceState>.broadcast();
  final List<rtc.MediaStreamTrack> _remoteAudioTracks =
      <rtc.MediaStreamTrack>[];

  bool _hasAudioTransceiver = false;
  bool _receivingRemoteAudio = true;
  String _lastRemoteSdp = '';
  PeerIceState _iceState = PeerIceState.newState;
  bool _remoteAudioEnabled = false;
  bool _closed = false;

  /// Creates and configures a Unified Plan, DTLS-SRTP peer connection.
  static Future<FlutterWebRtcPeerConnection> create({
    required List<IceServer> iceServers,
    Duration iceGatheringTimeout = const Duration(seconds: 3),
  }) async {
    final config = <String, Object?>{
      'iceServers': iceServers.map((s) => s.toRtcMap()).toList(),
      'sdpSemantics': 'unified-plan',
      'rtcpMuxPolicy': 'require',
      'bundlePolicy': 'max-bundle',
      // Asterisk's audio uses UDP. Listening on TCP ports would make Windows
      // Firewall ask during a call. A TURN server is still reached over TCP.
      'tcpCandidatePolicy': 'disabled',
    };
    final pc = await rtc.createPeerConnection(config);
    return FlutterWebRtcPeerConnection._(
      peerConnection: pc,
      hasIceServers: iceServers.isNotEmpty,
      iceGatheringTimeout: iceGatheringTimeout,
    );
  }

  @override
  PeerIceState get iceState => _iceState;

  @override
  Stream<PeerIceState> get iceStateChanges => _iceStateChanges.stream;

  @override
  Future<void> addAudioTransceiver() async {
    if (_hasAudioTransceiver) {
      return;
    }
    final transceiver = await _pc.addTransceiver(
      kind: rtc.RTCRtpMediaType.RTCRtpMediaTypeAudio,
      init: rtc.RTCRtpTransceiverInit(
        direction: rtc.TransceiverDirection.SendRecv,
      ),
    );
    _hasAudioTransceiver = true;
    _receivingRemoteAudio = true;
    _setTrackEnabled(transceiver.receiver.track, _remoteAudioEnabled);
  }

  @override
  Future<void> attachLocalTrack(LocalAudioTrack? track) async {
    if (_closed) {
      return;
    }
    final native = track is FlutterWebRtcLocalAudioTrack ? track : null;
    _local?._waiting.remove(this);
    _local = native;
    _again?.cancel();
    if (native != null && !native.enabled) {
      // WebRTC records for every connection that sends, also one with a
      // silent track or none: the system would show the microphone in use
      // while it is muted (#3291)
      native._waiting.add(this);
      final sender = await _findAudioSender();
      if (sender?.track != null) {
        await sender!.replaceTrack(null);
      }
      await _betweenChanges(_keepSilent);
      return;
    }
    if (native == null) {
      await _send(null);
      return;
    }
    await _betweenChanges(() async {
      // Muted, or on hold, while it waited
      if (_closed || !identical(_local, native)) {
        return;
      }
      if (!native.enabled) {
        await _keepSilent();
      } else if (!await _send(native)) {
        _tryAgain(native);
      }
    });
  }

  /// Set while a change of device waits or runs, until it is over.
  static Future<void>? _changing;

  /// What begins to send or is about to.
  static final Set<Future<void>> _beginning = <Future<void>>{};
  static int _waitingToBegin = 0;
  static bool labOff = false;

  /// How long a call waits for a change of device at the longest.
  static const Duration _changePatience = Duration(seconds: 5);

  /// Runs [change], one at a time, while no call begins to send: macOS leaves
  /// the microphone without sound when WebRTC starts to record in the middle.
  static Future<void> changeDevice(Future<void> Function() change) async {
    // A call that waited has its turn before the next change
    while (_changing != null || _waitingToBegin > 0) {
      await (_changing ?? Future<void>.delayed(Duration.zero));
    }
    final over = Completer<void>();
    _changing = over.future;
    try {
      await Future.wait(_beginning.toList())
          .timeout(_changePatience, onTimeout: () => const <void>[]);
      await change();
    } finally {
      _changing = null;
      over.complete();
    }
  }

  /// Runs what can make WebRTC record, after a change of device under way.
  static Future<T> _betweenChanges<T>(Future<T> Function() begin) async {
    if (_changing != null && !labOff) {
      final waited = Stopwatch()..start();
      _waitingToBegin++;
      try {
        while (_changing != null && waited.elapsed < _changePatience) {
          await _changing!.timeout(
            _changePatience - waited.elapsed,
            onTimeout: () {},
          );
        }
      } finally {
        _waitingToBegin--;
      }
    }
    final begun = begin();
    final settled = begun.then<void>((_) {}, onError: (Object _) {});
    _beginning.add(settled);
    try {
      return await begun;
    } finally {
      _beginning.remove(settled);
    }
  }

  /// Sends nothing while the microphone waits to be unmuted. Before the two
  /// sides agreed on the media the sender has no encoding to switch off, so
  /// this comes again once they have. That includes a new agreement in a call
  /// muted while it was up, whose track is attached.
  Future<void> _keepSilent() async {
    final local = _local;
    if (_closed || local == null || local.enabled) {
      return;
    }
    local._waiting.add(this);
    final sender = await _findAudioSender();
    if (_closed || !identical(_local, local)) {
      return;
    }
    await _setActive(sender, false);
    // An unmute can empty the waiting set before a second mute. Wait again
    // if the track is muted now.
    await _attachUnmuted(local);
  }

  FlutterWebRtcLocalAudioTrack? _local;

  bool _active = true;

  /// How long a microphone WebRTC did not switch on waits for the next try.
  @visibleForTesting
  static Duration tryAgainAfter = const Duration(seconds: 1);

  /// Lets the connection send, or not. The media stays as agreed. False when
  /// it could not be switched on.
  ///
  /// Not switched off, the call goes on as it is, with the microphone open.
  /// Switched on again it has to be, or the other side hears nothing: tried
  /// twice, with the sender's parameters as they are then.
  Future<bool> _setActive(rtc.RTCRtpSender? sender, bool active) async {
    if (sender == null || _active == active) {
      return true;
    }
    var at = sender;
    for (var tries = active ? 2 : 1; tries > 0; tries--) {
      try {
        final encodings = at.parameters.encodings ?? <rtc.RTCRtpEncoding>[];
        if (encodings.isEmpty && !active) {
          return true;
        }
        // Only this goes back: the desktop's plugin reads a limit that is not
        // set as 0, and written back that would be the limit
        final change = rtc.RTCRtpParameters(
          encodings: <rtc.RTCRtpEncoding>[
            for (final _ in encodings)
              rtc.RTCRtpEncoding(
                active: active,
                numTemporalLayers: null,
                scaleResolutionDownBy: null,
              ),
          ],
        );
        if (await at.setParameters(change)) {
          _active = active;
          return true;
        }
      } catch (_) {
        // The plugin throws when WebRTC refuses the parameters.
      }
      if (tries > 1) {
        at = await _findAudioSender() ?? at;
      }
    }
    return !active;
  }

  /// False when the connection has the track and does not send it.
  Future<bool> _send(FlutterWebRtcLocalAudioTrack? native) async {
    final sender = await _findAudioSender();
    if (sender != null) {
      await sender.replaceTrack(native?.nativeTrack);
      return native == null || await _setActive(sender, true);
    }
    if (native != null) {
      await _pc.addTrack(native.nativeTrack, native.nativeStream);
    }
    return true;
  }

  /// Every connection that is open: the computer records once for all.
  static final Set<FlutterWebRtcPeerConnection> _open =
      <FlutterWebRtcPeerConnection>{};

  /// Runs [change] while no connection sends, so WebRTC records nothing.
  /// macOS needs that for another microphone: changed while it records, it
  /// delivers no sound any more, not even after changing back. A call on hold
  /// counts too: WebRTC records for it, though it sends no track.
  static Future<void> whileNoneSends(Future<void> Function() change) async {
    final sending = <FlutterWebRtcPeerConnection>[
      for (final pc in _open)
        if (pc._active) pc,
    ];
    for (final pc in sending) {
      pc._again?.cancel();
      try {
        await pc._stopSending();
      } catch (_) {
        // A closing connection.
      }
    }
    try {
      await change();
    } finally {
      for (final pc in sending) {
        await pc._sendAsBefore(active: true);
      }
    }
  }

  /// Runs [change] while WebRTC records, also when every call is muted or on
  /// hold: they send silence meanwhile.
  static Future<void> whileOneSends(Future<void> Function() change) async {
    final calls = _open.toList();
    if (calls.any((pc) => pc._local?.enabled ?? false)) {
      return change();
    }
    final active = <FlutterWebRtcPeerConnection, bool>{
      for (final pc in calls) pc: pc._active,
    };
    _silence = true;
    try {
      for (final pc in calls) {
        try {
          await pc._stopSending();
          await pc._setActive(await pc._findAudioSender(), true);
        } catch (_) {
          // A closing connection.
        }
      }
      await change();
    } finally {
      _silence = false;
      for (final MapEntry(key: pc, value: was) in active.entries) {
        await pc._sendAsBefore(active: was);
      }
    }
  }

  static bool _silence = false;

  Future<void> _stopSending() async {
    final sender = await _findAudioSender();
    // Without a track nothing of the microphone reaches the other side
    await sender?.replaceTrack(null);
    await _setActive(sender, false);
  }

  /// The microphone again, which can be muted, unmuted or gone meanwhile.
  /// Without one the call sends silence if it did, [active].
  Future<void> _sendAsBefore({required bool active}) async {
    if (_closed) {
      return;
    }
    try {
      final local = _local;
      if (local != null && local.enabled) {
        await _attachUnmuted(local);
      } else if (local != null && !_silence) {
        await _keepSilent();
      } else {
        await _setActive(await _findAudioSender(), active);
      }
    } catch (_) {
      // A closing connection.
    }
  }

  Timer? _again;

  Future<void> _attachUnmuted(FlutterWebRtcLocalAudioTrack track) async {
    if (_closed || !identical(_local, track)) {
      return;
    }
    if (!track.enabled) {
      // Muted again meanwhile
      track._waiting.add(this);
      return;
    }
    var sends = false;
    try {
      sends = await _send(track);
    } catch (_) {
      // Tried again below, unless the connection closes.
    }
    if (!sends) {
      _tryAgain(track);
    }
  }

  /// An unmuted call the other side does not hear tries on until it does, is
  /// muted or ends.
  void _tryAgain(FlutterWebRtcLocalAudioTrack track) {
    _again?.cancel();
    if (!_closed) {
      _again = Timer(
        tryAgainAfter,
        () => unawaited(_betweenChanges(() => _attachUnmuted(track))),
      );
    }
  }

  @override
  Future<String> createOffer({
    bool iceRestart = false,
    Future<void>? until,
  }) {
    return _createOfferWithDirection(iceRestart: iceRestart, until: until);
  }

  Future<String> _createOfferWithDirection({
    SdpDirection? direction,
    bool iceRestart = false,
    Future<void>? until,
  }) async {
    if (iceRestart) {
      await _pc.restartIce();
    }
    final receiveAudio =
        direction == null ||
        direction == SdpDirection.sendrecv ||
        direction == SdpDirection.recvonly;
    final offer = await _pc.createOffer(<String, Object?>{
      'iceRestart': iceRestart,
      'offerToReceiveAudio': receiveAudio,
      'offerToReceiveVideo': false,
    });
    final preferred = prioritizeAudioCodecs(offer.sdp ?? '');
    return _setLocalAndGatherIce(
      rtc.RTCSessionDescription(preferred, offer.type),
      anew: iceRestart,
      until: until,
    );
  }

  @override
  Future<void> setRemoteOffer(String sdp) async {
    _lastRemoteSdp = sdp;
    await _pc.setRemoteDescription(rtc.RTCSessionDescription(sdp, 'offer'));
    await _reconcileRemoteTracksAfterRemoteSdp(sdp);
  }

  @override
  Future<void> setRemoteAnswer(String sdp, {bool provisional = false}) async {
    _lastRemoteSdp = sdp;
    // From here on the call sends
    await _betweenChanges(() async {
      await _pc.setRemoteDescription(
        rtc.RTCSessionDescription(sdp, provisional ? 'pranswer' : 'answer'),
      );
      await _keepSilent();
    });
    await _reconcileRemoteTracksAfterRemoteSdp(sdp);
  }

  Future<void> _reconcileRemoteTracksAfterRemoteSdp(String sdp) async {
    if (_closed) {
      return;
    }
    final remoteDir = readAudioDirection(sdp);
    final remoteSends =
        remoteDir == SdpDirection.sendrecv ||
        remoteDir == SdpDirection.sendonly;
    if (!remoteSends) {
      // Unified Plan removes and disposes the remote receiver track when the
      // far side stops sending audio (e.g. answers a hold offer with recvonly).
      _remoteAudioTracks.clear();
      return;
    }
    if (_receivingRemoteAudio && _remoteAudioTracks.isEmpty) {
      await setRemoteAudioEnabled(enabled: _remoteAudioEnabled);
    }
  }

  @override
  Future<String> createAnswer({SdpDirection? direction}) async {
    if (direction != null) {
      await _setAudioTransceiverDirection(direction);
    }
    final receiveAudio =
        direction == null ||
        direction == SdpDirection.sendrecv ||
        direction == SdpDirection.recvonly;
    final answer = await _pc.createAnswer(<String, Object?>{
      'offerToReceiveAudio': receiveAudio,
      'offerToReceiveVideo': false,
    });
    final preferred = prioritizeAudioCodecs(answer.sdp ?? '');
    return _setLocalAndGatherIce(
      rtc.RTCSessionDescription(preferred, answer.type),
    );
  }

  @override
  Future<String> createReInviteOffer({
    required SdpDirection direction,
    bool iceRestart = false,
  }) async {
    await _setAudioTransceiverDirection(direction);
    return _createOfferWithDirection(
      direction: direction,
      iceRestart: iceRestart,
    );
  }

  @override
  Future<void> withdrawOffer() async {
    if (_closed ||
        _lastRemoteSdp.isEmpty ||
        _pc.signalingState !=
            rtc.RTCSignalingState.RTCSignalingStateHaveLocalOffer) {
      return;
    }
    // WebRTC has no way back that also receives again: the far side's last
    // description, agreed once more here alone, brings both back
    await _setAudioTransceiverDirection(SdpDirection.sendrecv);
    final offer = await _pc.createOffer(<String, Object?>{
      'offerToReceiveAudio': true,
      'offerToReceiveVideo': false,
    });
    await _pc.setLocalDescription(offer);
    // As an answer: the side that offered both roles took the passive one
    await setRemoteAnswer(
      _lastRemoteSdp.replaceAll('a=setup:actpass', 'a=setup:passive'),
    );
  }

  @override
  Future<void> setRemoteAudioEnabled({required bool enabled}) async {
    _remoteAudioEnabled = enabled;
    if (_closed) {
      return;
    }
    for (final track in List<rtc.MediaStreamTrack>.of(_remoteAudioTracks)) {
      _setTrackEnabled(track, enabled);
    }
    if (_remoteAudioTracks.isNotEmpty || !_receivingRemoteAudio) {
      return;
    }
    final receivers = await _pc.getReceivers();
    for (final receiver in receivers) {
      final track = receiver.track;
      if (track != null && track.kind == 'audio') {
        _setTrackEnabled(track, enabled);
      }
    }
  }

  @override
  Future<bool> sendDtmf(
    String tones, {
    int durationMs = 100,
    int interToneGapMs = 70,
  }) async {
    if (_closed || !_active) {
      // Just unmuted, the call can take a moment until it sends. WebRTC takes
      // the keys all the same, and nobody gets them
      return false;
    }
    final sender = await _findAudioSender();
    if (sender == null || sender.track == null) {
      return false;
    }
    var remoteSdp = _lastRemoteSdp;
    if (remoteSdp.isEmpty) {
      try {
        remoteSdp = (await _pc.getRemoteDescription())?.sdp ?? '';
      } catch (_) {
        remoteSdp = '';
      }
    }
    if (remoteSdp.isNotEmpty &&
        !remoteSdp.toLowerCase().contains('telephone-event')) {
      return false;
    }
    try {
      try {
        final canInsert = await sender.dtmfSender.canInsertDtmf();
        if (!canInsert) {
          return false;
        }
      } on MissingPluginException {
        // flutter_webrtc on Android and iOS implements sendDtmf (insertDTMF)
        // without implementing canInsertDtmf.
      }
      await sender.dtmfSender.insertDTMF(
        tones,
        duration: durationMs,
        interToneGap: interToneGapMs,
      );
      return true;
    } catch (_) {
      return false;
    }
  }

  @override
  Future<List<RtcStatEntry>> getStats() async {
    if (_closed) {
      return const <RtcStatEntry>[];
    }
    final List<rtc.StatsReport> reports;
    try {
      reports = await _pc.getStats();
    } catch (_) {
      return const <RtcStatEntry>[];
    }
    return <RtcStatEntry>[
      for (final report in reports)
        RtcStatEntry(
          id: report.id,
          type: report.type,
          values: <String, Object?>{
            for (final entry in report.values.entries)
              entry.key.toString(): entry.value,
          },
        ),
    ];
  }

  @override
  Future<void> close() async {
    if (_closed) {
      return;
    }
    _closed = true;
    _open.remove(this);
    _again?.cancel();
    _local?._waiting.remove(this);
    _remoteAudioTracks.clear();
    _iceState = PeerIceState.closed;
    _pc.onIceCandidate = null;
    _pc.onIceGatheringState = null;
    _pc.onIceConnectionState = null;
    _pc.onTrack = null;
    try {
      await _pc.close();
    } catch (_) {
      // Ignore errors when closing an already-closed peer connection.
    }
    try {
      await _pc.dispose();
    } catch (_) {
      // Ignore errors when disposing an already-disposed peer connection.
    }
    if (!_iceStateChanges.isClosed) {
      await _iceStateChanges.close();
    }
  }

  Future<rtc.RTCRtpSender?> _findAudioSender() async {
    final senders = await _pc.getSenders();
    for (final sender in senders) {
      if (sender.track?.kind == 'audio') {
        return sender;
      }
    }
    final transceivers = await _pc.getTransceivers();
    for (final transceiver in transceivers) {
      final kind =
          transceiver.sender.track?.kind ?? transceiver.receiver.track?.kind;
      if (kind == 'audio') {
        return transceiver.sender;
      }
    }
    return senders.isNotEmpty ? senders.first : null;
  }

  Future<void> _setAudioTransceiverDirection(SdpDirection direction) async {
    _receivingRemoteAudio =
        direction == SdpDirection.sendrecv ||
        direction == SdpDirection.recvonly;
    if (!_receivingRemoteAudio) {
      _remoteAudioTracks.clear();
    }
    final transceivers = await _pc.getTransceivers();
    rtc.RTCRtpTransceiver? transceiver;
    for (final item in transceivers) {
      final kind = item.sender.track?.kind ?? item.receiver.track?.kind;
      if (kind == 'audio') {
        transceiver = item;
        break;
      }
    }
    transceiver ??= transceivers.isNotEmpty ? transceivers.first : null;
    if (transceiver == null) {
      return;
    }
    final rtcDir = switch (direction) {
      SdpDirection.sendrecv => rtc.TransceiverDirection.SendRecv,
      SdpDirection.sendonly => rtc.TransceiverDirection.SendOnly,
      SdpDirection.recvonly => rtc.TransceiverDirection.RecvOnly,
      SdpDirection.inactive => rtc.TransceiverDirection.Inactive,
    };
    await transceiver.setDirection(rtcDir);
  }

  /// Sets the description and waits for the addresses that belong to it.
  ///
  /// With [anew] they are looked for once more, and the state can still be the
  /// end of the last time: only an end after a beginning counts. Without that
  /// an offer went out with no address, and the next try threw away the ones
  /// that had just come.
  Future<String> _setLocalAndGatherIce(
    rtc.RTCSessionDescription description, {
    bool anew = false,
    Future<void>? until,
  }) async {
    var begun = !anew;
    final completer = Completer<void>();
    Timer? hardTimer;
    Timer? settleTimer;

    void finish() {
      if (completer.isCompleted) {
        // The handlers belong to a later search by now
        return;
      }
      hardTimer?.cancel();
      settleTimer?.cancel();
      _pc.onIceCandidate = null;
      _pc.onIceGatheringState = null;
      completer.complete();
    }

    _pc.onIceGatheringState = (rtc.RTCIceGatheringState state) {
      if (state == rtc.RTCIceGatheringState.RTCIceGatheringStateGathering) {
        begun = true;
      } else if (begun &&
          state == rtc.RTCIceGatheringState.RTCIceGatheringStateComplete) {
        finish();
      }
    };

    final settleAfterFirst = _hasIceServers
        ? const Duration(milliseconds: 1500)
        : const Duration(milliseconds: 500);

    _pc.onIceCandidate = (rtc.RTCIceCandidate candidate) {
      if (candidate.candidate == null || candidate.candidate!.isEmpty) {
        finish();
        return;
      }
      settleTimer ??= Timer(settleAfterFirst, finish);
    };

    hardTimer = Timer(_iceGatheringTimeout, finish);
    unawaited(until?.then((_) => finish()));

    Future<void> set() async {
      await _pc.setLocalDescription(description);
      await _keepSilent();
    }

    // From an answer on the call sends
    await (description.type == 'answer' ? _betweenChanges(set) : set());
    if (begun &&
        _pc.iceGatheringState ==
            rtc.RTCIceGatheringState.RTCIceGatheringStateComplete) {
      finish();
    } else {
      await completer.future;
    }

    final gathered = await _pc.getLocalDescription();
    final raw = gathered?.sdp ?? description.sdp ?? '';
    return prioritizeAudioCodecs(raw);
  }

  static PeerIceState _mapIceState(rtc.RTCIceConnectionState state) {
    return switch (state) {
      rtc.RTCIceConnectionState.RTCIceConnectionStateNew =>
        PeerIceState.newState,
      rtc.RTCIceConnectionState.RTCIceConnectionStateChecking =>
        PeerIceState.checking,
      rtc.RTCIceConnectionState.RTCIceConnectionStateConnected =>
        PeerIceState.connected,
      rtc.RTCIceConnectionState.RTCIceConnectionStateCompleted =>
        PeerIceState.completed,
      rtc.RTCIceConnectionState.RTCIceConnectionStateDisconnected =>
        PeerIceState.disconnected,
      rtc.RTCIceConnectionState.RTCIceConnectionStateFailed =>
        PeerIceState.failed,
      rtc.RTCIceConnectionState.RTCIceConnectionStateClosed =>
        PeerIceState.closed,
      rtc.RTCIceConnectionState.RTCIceConnectionStateCount =>
        PeerIceState.newState,
    };
  }
}

/// Production [MediaEngine] powered by `flutter_webrtc`.
class FlutterWebRtcMediaEngine implements MediaEngine {
  const FlutterWebRtcMediaEngine({
    this.defaultIceGatheringTimeout = const Duration(seconds: 3),
    this.disableHardwareAudioProcessing = false,
    this.devices,
  });

  /// The computer's microphones and speakers: they come and go during a call,
  /// and the person picks one. Null on a phone, whose microphone stays and
  /// whose routes have their own hooks.
  final CallDevices? devices;

  final Duration defaultIceGatheringTimeout;
  final bool disableHardwareAudioProcessing;

  @override
  MicrophoneWatch? get microphoneWatch => devices;

  Future<void> _ensureInitialized({required bool disableHardware}) async {
    if (!disableHardware || rtc.WebRTC.initialized) {
      return;
    }
    try {
      await rtc.WebRTC.initialize(
        options: <String, dynamic>{'androidUseHardwareAudioProcessing': false},
      );
    } catch (_) {
      // Safe fallback on platforms that do not expose initialize options.
    }
  }

  @override
  Future<LocalAudioTrack> openMicrophone(AudioCaptureConfig config) async {
    await _ensureInitialized(
      disableHardware:
          disableHardwareAudioProcessing ||
          (!config.echoCancellation &&
              !config.noiseSuppression &&
              !config.autoGainControl),
    );
    final device = await devices?.readyMicrophone();
    try {
      final stream = await rtc.navigator.mediaDevices.getUserMedia(<
        String,
        Object?
      >{
        'audio': <String, Object?>{
          'echoCancellation': config.echoCancellation,
          'noiseSuppression': config.noiseSuppression,
          'autoGainControl': config.autoGainControl,
          'optional': <Map<String, Object?>>[
            // Without an id: the first of the list, which is the default on Linux
            if (device != null && device != SystemDevices.followed)
              <String, Object?>{'sourceId': device},
            <String, Object?>{'echoCancellation': config.echoCancellation},
            <String, Object?>{'googEchoCancellation': config.echoCancellation},
            <String, Object?>{'noiseSuppression': config.noiseSuppression},
            <String, Object?>{'googNoiseSuppression': config.noiseSuppression},
            <String, Object?>{'autoGainControl': config.autoGainControl},
            <String, Object?>{'googAutoGainControl': config.autoGainControl},
          ],
        },
        'video': false,
      });
      final tracks = stream.getAudioTracks();
      if (tracks.isEmpty) {
        await stream.dispose();
        throw const CallEngineException(
          CallEngineErrorCode.microphoneUnavailable,
          'No audio track returned by microphone',
        );
      }
      if (device != null) {
        devices!.microphoneInUse = device;
        unawaited(devices!.followSpeaker());
      }
      return FlutterWebRtcLocalAudioTrack(
        nativeStream: stream,
        nativeTrack: tracks.first,
        devices: device == null ? null : devices,
      );
    } on CallEngineException {
      rethrow;
    } catch (e) {
      final msg = e.toString().toLowerCase();
      if (msg.contains('notallowed') ||
          msg.contains('permission') ||
          msg.contains('denied')) {
        throw CallEngineException(
          CallEngineErrorCode.microphoneDenied,
          e.toString(),
        );
      }
      throw CallEngineException(
        CallEngineErrorCode.microphoneUnavailable,
        e.toString(),
      );
    }
  }

  @override
  Future<CallPeerConnection> createPeerConnection({
    required List<IceServer> iceServers,
    Duration? iceGatheringTimeout,
  }) async {
    await _ensureInitialized(disableHardware: disableHardwareAudioProcessing);
    return FlutterWebRtcPeerConnection.create(
      iceServers: iceServers,
      iceGatheringTimeout: iceGatheringTimeout ?? defaultIceGatheringTimeout,
    );
  }
}
