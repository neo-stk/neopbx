import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:call_engine/call_engine.dart' as ce;
import 'package:crypto/crypto.dart';
import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart';
import 'package:flutter/widgets.dart' show Locale;
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/app/providers.dart';
import 'package:neopbx/core/api/api_caller.dart';
import 'package:neopbx/core/api/app_api_caller.dart';
import 'package:neopbx/core/api/app_session.dart';
import 'package:neopbx/core/api/cookie_jar.dart';
import 'package:neopbx/core/api/server_address.dart';
import 'package:neopbx/core/events/live_events.dart';
import 'package:neopbx/core/phone_systems/connection.dart';
import 'package:neopbx/core/phone_systems/phone_system.dart';
import 'package:neopbx/core/phone_systems/phone_systems_repository.dart';
import 'package:neopbx/core/platform/app_permissions.dart';
import 'package:neopbx/core/platform/desktop_window.dart';
import 'package:neopbx/core/platform/phone_platform.dart';
import 'package:neopbx/core/storage/stores.dart';
import 'package:neopbx/features/calls/call_providers.dart';
import 'package:neopbx/features/calls/call_quality.dart';
import 'package:neopbx/features/calls/call_screens.dart';
import 'package:neopbx/features/calls/call_service.dart';
import 'package:neopbx/features/calls/call_state.dart';
import 'package:neopbx/features/calls/call_tones.dart';
import 'package:neopbx/features/calls/emergency_numbers.dart';
import 'package:neopbx/features/calls/phone_watch.dart';
import 'package:neopbx/features/desktop/desktop_integration.dart';
import 'package:neopbx/features/desktop/desktop_providers.dart';
import 'package:neopbx/features/desktop/desktop_tone_player.dart';
import 'package:neopbx/features/desktop/strip/strip_state.dart';
import 'package:neopbx/features/push/push_api.dart';
import 'package:neopbx/features/push/push_service.dart';
import 'package:neopbx/features/settings/call_audio_service.dart';
import 'package:neopbx/features/settings/settings_providers.dart';
import 'package:neopbx/features/status/status_repository.dart';
import 'package:telecom/telecom.dart' as tc;

import '../../support/harness.dart';
import '../../support/memory_install_key.dart';

// ---------------------------------------------------------------------------
// Lightweight fakes for SipUserAgent, MediaEngine, Connectivity, ApiCaller
// ---------------------------------------------------------------------------

class _FakeMediaTrack implements ce.LocalAudioTrack {
  _FakeMediaTrack([this.deviceId]);

  bool _enabled = true;
  bool disposed = false;

  @override
  String get id => 'fake-track-1';

  @override
  final String? deviceId;

  @override
  bool get enabled => _enabled;

  @override
  set enabled(bool value) => _enabled = value;

  @override
  Future<void> dispose() async {
    disposed = true;
  }
}

class _FakePeerConnection implements ce.CallPeerConnection {
  final _iceController = StreamController<ce.PeerIceState>.broadcast();
  final ce.PeerIceState _iceState = ce.PeerIceState.connected;
  bool remoteAudioEnabled = true;
  bool closed = false;
  final List<String> sentDtmf = <String>[];
  List<ce.RtcStatEntry> nextStats = const <ce.RtcStatEntry>[];

  @override
  ce.PeerIceState get iceState => _iceState;

  @override
  Stream<ce.PeerIceState> get iceStateChanges => _iceController.stream;

  @override
  Future<void> addAudioTransceiver() async {}

  @override
  Future<void> withdrawOffer() async {}

  /// The microphone the call sends; null for silence.
  ce.LocalAudioTrack? microphone;

  @override
  Future<void> attachLocalTrack(ce.LocalAudioTrack? track) async => microphone = track;

  @override
  Future<String> createOffer({bool iceRestart = false, Future<void>? until}) async =>
      'v=0\r\nm=audio 9 UDP/TLS/RTP/SAVPF 111\r\n';

  @override
  Future<String> createReInviteOffer({required ce.SdpDirection direction, bool iceRestart = false}) async =>
      'v=0\r\nm=audio 9 UDP/TLS/RTP/SAVPF 111\r\na=${direction.name}\r\n'
      'a=candidate:1 1 udp 1 192.0.2.1 50000 typ host\r\n';

  @override
  Future<void> setRemoteOffer(String sdp) async {}

  @override
  Future<void> setRemoteAnswer(String sdp, {bool provisional = false}) async {}

  @override
  Future<String> createAnswer({ce.SdpDirection? direction}) async =>
      'v=0\r\nm=audio 9 UDP/TLS/RTP/SAVPF 111\r\na=${(direction ?? ce.SdpDirection.sendrecv).name}\r\n';

  @override
  Future<void> setRemoteAudioEnabled({required bool enabled}) async {
    remoteAudioEnabled = enabled;
  }

  @override
  Future<bool> sendDtmf(String tones, {int durationMs = 100, int interToneGapMs = 70}) async {
    sentDtmf.add(tones);
    return true;
  }

  @override
  Future<List<ce.RtcStatEntry>> getStats() async => nextStats;

  @override
  Future<void> close() async {
    closed = true;
    await _iceController.close();
  }
}

class _FakeMicWatch implements ce.MicrophoneWatch {
  _FakeMicWatch(this.inputs, this.names);

  List<String> inputs;
  final Map<String, String> names;
  final _changes = StreamController<void>.broadcast();

  @override
  Stream<void> get changes => _changes.stream;

  @override
  Future<List<String>> microphones() async => List.of(inputs);

  @override
  Future<String?> nameOf(String deviceId) async => names[deviceId];

  void set(List<String> next) {
    inputs = next;
    _changes.add(null);
  }
}

class _FakeMediaEngine implements ce.MediaEngine {
  final List<_FakePeerConnection> peerConnections = <_FakePeerConnection>[];
  final List<ce.AudioCaptureConfig> openedConfigs = <ce.AudioCaptureConfig>[];
  ce.CallEngineErrorCode? failMicWith;

  /// A peer connection the system's WebRTC cannot make (a raw error, not
  /// the engine's).
  bool failPeerConnection = false;

  /// The next peer connection waits for it.
  Completer<void>? holdNextPeerConnection;

  /// Runs while a peer connection is made (the socket can drop meanwhile).
  void Function()? whileMakingPeerConnection;

  /// The system's microphones, as on a computer; null: none watched.
  _FakeMicWatch? watch;

  @override
  ce.MicrophoneWatch? get microphoneWatch => watch;

  @override
  Future<ce.LocalAudioTrack> openMicrophone(ce.AudioCaptureConfig config) async {
    openedConfigs.add(config);
    if (failMicWith != null) throw ce.CallEngineException(failMicWith!, 'mic error');
    final inputs = watch?.inputs;
    return _FakeMediaTrack(inputs == null || inputs.isEmpty ? null : inputs.first);
  }

  @override
  Future<ce.CallPeerConnection> createPeerConnection({
    required List<ce.IceServer> iceServers,
    Duration? iceGatheringTimeout,
  }) async {
    if (failPeerConnection) throw StateError('WebRTC could not make a peer connection');
    whileMakingPeerConnection?.call();
    final hold = holdNextPeerConnection;
    holdNextPeerConnection = null;
    await hold?.future;
    final pc = _FakePeerConnection();
    peerConnections.add(pc);
    return pc;
  }
}

class _FakeSipSession implements ce.SipCallSession {
  _FakeSipSession({
    required this.id,
    required this.direction,
    required this.remote,
    this.takeCallId,
    this.serverCallId,
  });

  @override
  final String id;
  @override
  final ce.CallDirection direction;
  @override
  final ce.CallParty remote;
  @override
  String? get initialRemoteSdp => 'v=0\r\nm=audio 9 UDP/TLS/RTP/SAVPF 111\r\n';
  @override
  final String? takeCallId;
  @override
  final String? serverCallId;

  @override
  ce.SipReplacesTarget? get replacesTarget => ce.SipReplacesTarget(callId: id, remoteTag: 'rtag', localTag: 'ltag');

  @override
  void Function(int statusCode, String? remoteSdp)? onProgress;
  @override
  FutureOr<void> Function(String remoteSdp)? onAccepted;
  @override
  void Function()? onConfirmed;
  @override
  void Function(ce.SipSessionEnd end)? onEnded;
  @override
  Future<String> Function(String? remoteSdp, ce.CallParty? updatedParty)? onRemoteReInvite;
  @override
  FutureOr<void> Function(String remoteSdp)? onRemoteAckAnswer;

  @override
  Future<String> Function()? onNewOffer;
  @override
  void Function(ce.CallParty party)? onRemoteIdentityUpdate;
  @override
  void Function(bool ok, int? statusCode)? onTransferResult;

  bool answered = false;
  bool hungUp = false;
  int? lastRejectStatus;
  String? lastReferTarget;
  ce.SipReplacesTarget? lastReferReplaces;
  final List<String> sentReInvites = <String>[];
  final List<String> sentDtmfInfo = <String>[];

  // What answer and sendReInvite throw, as the SIP client does when the
  // socket is down (#2324)
  Object? answerError;
  Object? reInviteError;
  Object? dtmfError;

  /// The server never answers a re-INVITE.
  bool ignoresReInvites = false;

  @override
  Future<void> answer(String localSdpAnswer) async {
    if (answerError != null) throw answerError!;
    answered = true;
    onConfirmed?.call();
  }

  @override
  Future<void> hangup({int rejectStatusCode = 603, String? rejectReason}) async {
    hungUp = true;
    lastRejectStatus = rejectStatusCode;
  }

  @override
  Future<String> sendReInvite(String localSdpOffer) async {
    if (ignoresReInvites) await Completer<void>().future;
    if (reInviteError != null) throw reInviteError!;
    sentReInvites.add(localSdpOffer);
    return 'v=0\r\nm=audio 9 UDP/TLS/RTP/SAVPF 111\r\na=sendrecv\r\n';
  }

  @override
  Future<void> sendDtmfInfo(String tone, {int durationMs = 100}) async {
    sentDtmfInfo.add(tone);
    if (dtmfError != null) throw dtmfError!;
  }

  @override
  Future<void> refer(String target, {ce.SipReplacesTarget? replaces}) async {
    lastReferTarget = target;
    lastReferReplaces = replaces;
    onTransferResult?.call(true, 200);
  }

  void simulateProgress(int code, {String? sdp}) => onProgress?.call(code, sdp);

  Future<void> simulateRemoteAnswer() async {
    await onAccepted?.call('v=0\r\nm=audio 9 UDP/TLS/RTP/SAVPF 111\r\n');
    onConfirmed?.call();
  }

  void simulateRemoteEnd({int statusCode = 200, String cause = 'terminated', bool answeredElsewhere = false}) {
    onEnded?.call(
      ce.SipSessionEnd(
        originator: ce.SipEndOriginator.remote,
        statusCode: statusCode,
        cause: cause,
        answeredElsewhere: answeredElsewhere,
      ),
    );
  }
}

class _FakeSipUa implements ce.SipUserAgent {
  _FakeSipUa(this.config);

  final ce.SipUaConfig config;
  bool started = false;
  bool stopped = false;
  bool stopHangs = false;
  int reconnectCalls = 0;
  int _seq = 0;
  final List<_FakeSipSession> sessions = <_FakeSipSession>[];
  final List<String> dialedTargets = <String>[];

  @override
  void Function()? onConnected;
  @override
  void Function(int code, String reason)? onDisconnected;
  @override
  void Function()? onRegistered;
  @override
  void Function()? onUnregistered;
  @override
  void Function(int statusCode)? onRegistrationFailed;
  @override
  void Function(ce.SipCallSession session)? onIncomingCall;
  @override
  void Function(ce.SipStep step, int ms, int? status)? onStep;
  @override
  void Function(String callId, ce.SipDelivery what)? onDelivery;

  // Hang-ups this fake holds back, as the SIP client does without a socket
  // (#2324): sent when [sendHangups] runs
  int _heldHangups = 0;
  int get heldHangups => _heldHangups;
  set heldHangups(int count) {
    _heldHangups = count;
    onPendingHangups?.call(count);
  }

  @override
  void Function(int count)? onPendingHangups;
  final List<Completer<void>> _hangupsGone = <Completer<void>>[];
  @override
  int get pendingHangups => heldHangups;
  @override
  Future<bool> sendPendingHangups(Duration limit) {
    if (heldHangups == 0) return Future<bool>.value(true);
    final gone = Completer<void>();
    _hangupsGone.add(gone);
    return gone.future.then((_) => true).timeout(limit, onTimeout: () => heldHangups == 0);
  }

  void sendHangups() {
    heldHangups = 0;
    for (final gone in _hangupsGone) {
      if (!gone.isCompleted) gone.complete();
    }
    _hangupsGone.clear();
  }

  bool connected = true;
  @override
  bool get isConnected => connected;

  @override
  void start() {
    started = true;
    Future<void>.microtask(() {
      if (stopped) return;
      onConnected?.call();
      if (refuses) {
        onRegistrationFailed?.call(403);
      } else if (registers) {
        onRegistered?.call();
      }
    });
  }

  /// Whether Asterisk refuses the password of each REGISTER.
  bool refuses = false;

  /// Whether the phone system answers REGISTER (false: down, unreachable).
  bool registers = true;

  @override
  void detach() {}

  @override
  Future<void> stop() async {
    stopped = true;
    if (stopHangs) await Completer<void>().future;
    // As the SIP client: a stop gives up the hang-ups that wait, and says so
    if (heldHangups > 0) {
      heldHangups = 0;
      onDelivery?.call('held', ce.SipDelivery.hangupDropped);
    }
    onUnregistered?.call();
  }

  @override
  void register() {
    if (!stopped && registers) onRegistered?.call();
  }

  @override
  void updateCredentials({required String password, Map<String, String>? socketHeaders}) {}

  @override
  void reconnectIfStuck() {}

  // A half-open socket: the check finds no answer and the engine connects
  // again, which then registers
  bool alive = true;
  int aliveChecks = 0;
  void Function()? whenRegisteredAgain;

  @override
  Future<bool> checkAlive(Duration timeout) async {
    aliveChecks++;
    if (stopped) return false;
    if (alive) return true;
    alive = true;
    onUnregistered?.call();
    onDisconnected?.call(1006, 'half-open');
    Future<void>.delayed(const Duration(milliseconds: 5), () {
      if (stopped) return;
      whenRegisteredAgain?.call();
      onConnected?.call();
      if (registers) onRegistered?.call();
    });
    return false;
  }

  @override
  void reconnectNow() {
    reconnectCalls++;
    if (!stopped) {
      onConnected?.call();
      if (registers) onRegistered?.call();
    }
  }

  @override
  Future<ce.SipCallSession> invite(
    String target,
    String localSdpOffer, {
    void Function(ce.SipCallSession session)? onCreated,
  }) async {
    if (throwOnInvite) throw const ce.SipTransactionException('SIP WebSocket is not connected');
    dialedTargets.add(target);
    final session = _FakeSipSession(
      id: 'out-${++_seq}',
      direction: ce.CallDirection.outgoing,
      remote: ce.CallParty(number: target),
    );
    sessions.add(session);
    onCreated?.call(session);
    if (answersInvites) scheduleMicrotask(() => onDelivery?.call(session.id, ce.SipDelivery.inviteAnswered));
    await inviteSent?.future;
    return session;
  }

  /// Whether the server says at once that it has a call (100 Trying).
  bool answersInvites = true;

  /// Holds an INVITE whose call the engine knows already, when set.
  Completer<void>? inviteSent;

  _FakeSipSession simulateIncoming({
    required String number,
    String displayName = '',
    String? id,
    String? takeCallId,
    String? serverCallId,
  }) {
    final session = _FakeSipSession(
      id: id ?? 'in-${++_seq}',
      direction: ce.CallDirection.incoming,
      remote: ce.CallParty(number: number, displayName: displayName),
      takeCallId: takeCallId,
      serverCallId: serverCallId ?? takeCallId,
    );
    sessions.add(session);
    onIncomingCall?.call(session);
    return session;
  }

  void simulateSocketDrop({int code = 1006, String reason = 'dropped'}) {
    onUnregistered?.call();
    onDisconnected?.call(code, reason);
  }

  /// The server restarts and the SIP keeper holds the device (4012): the
  /// socket is down while the phone stays registered (#2311).
  void simulateServerRestart() {
    connected = false;
    onStep?.call(ce.SipStep.serverRestart, 0, null);
    onDisconnected?.call(ce.sipCloseRestartHeld, 'the server restarts');
  }

  /// The socket is open again after the restart; the registration still
  /// waits in the keeper.
  void simulateSocketBack() {
    connected = true;
    onStep?.call(ce.SipStep.socketOpen, 0, null);
    onConnected?.call();
  }

  /// An INVITE that fails in the SIP client itself.
  bool throwOnInvite = false;
}

class _MutableConnectivity implements ce.ConnectivityMonitor {
  ce.NetworkStatus _current = const ce.NetworkStatus.online(ce.NetworkType.wifi);
  final _changes = StreamController<ce.NetworkStatus>.broadcast();

  @override
  ce.NetworkStatus get current => _current;

  @override
  Stream<ce.NetworkStatus> get changes => _changes.stream;

  void emit(ce.NetworkStatus next) {
    _current = next;
    if (!_changes.isClosed) _changes.add(next);
  }

  Future<void> dispose() => _changes.close();
}

class _RecordedRequest {
  _RecordedRequest(this.method, this.path, this.body);
  final String method;
  final String path;
  final Object? body;
}

class _FakeApiCaller implements ApiCaller {
  final List<_RecordedRequest> requests = <_RecordedRequest>[];

  String deviceId = 'dev-app-1';
  String sipPassword = 'super-secret-sip-password-xyz';
  ApiException? credentialsError;
  ApiException? answerPendingError;
  ApiException? recordingError;
  int qualityFailuresRemaining = 0;

  bool featureRecord = true;
  bool featureMerge = true;
  bool featureTransfer = true;
  bool featureMove = true;
  String mobileNumber = '+493023125900';
  List<String> emergencyNumbers = const ['110', '112'];
  String emergencyCountry = 'DE';

  /// GET /api/emergency/numbers fails, as when the server cannot be reached.
  bool emergencyUnreachable = false;

  /// The forms GET /api/emergency/numbers lists; null for the numbers alone.
  Map<String, Object?>? emergencyForms;

  List<Map<String, Object?>> ownDevices = <Map<String, Object?>>[];
  List<Map<String, Object?>> ownCalls = <Map<String, Object?>>[];

  /// Holds the answers with [ownCalls], when set.
  Completer<void>? ownCallsGate;

  /// How many times [ownCalls] was asked for.
  int get ownCallReads => requests.where((r) => r.method == 'GET' && r.path == '/api/me/calls').length;

  /// How many of the next reads of [ownCalls] find none.
  int missOwnCalls = 0;

  /// How many of the next reads of [ownCalls] fail.
  int failOwnCalls = 0;

  /// The person's fax boxes by id, for a fax call's screen.
  Map<String, String> faxBoxes = <String, String>{};
  ApiException? takeFaxError;
  ApiException? openDoorError;
  List<Map<String, Object?>> liveCalls = <Map<String, Object?>>[];
  Map<String, String> phonebookNames = <String, String>{};

  /// What the phonebook's answers wait for.
  Completer<void>? phonebookHold;

  /// What POST /api/emergency/check says, by dialled string; null fails it.
  Map<String, String?>? emergencyCheck = <String, String?>{};

  /// What it calls an extension; null for a server that does not say.
  Set<String>? extensions = <String>{};

  /// Holds POST /api/emergency/check this long, as a slow server does.
  Duration emergencyCheckDelay = Duration.zero;

  @override
  Future<Object?> json(
    String method,
    String path, {
    Map<String, String>? query,
    Object? body,
    bool raw = false,
    Map<String, String> headers = const {},
  }) async {
    requests.add(_RecordedRequest(method, path, body));

    if (method == 'POST' && path == '/api/emergency/check') {
      await Future<void>.delayed(emergencyCheckDelay);
      final check = emergencyCheck;
      if (check == null) throw const ApiException(ApiFailure.network, message: 'down');
      final n = check[(body! as Map<String, Object?>)['number']];
      return <String, Object?>{
        'emergency': n != null,
        'number': n,
        // Left out by a server before #2692
        if (extensions case final known?) 'extension': known.contains((body as Map<String, Object?>)['number']),
      };
    }

    if (method == 'POST' && path == '/api/webcaller/credentials') {
      throw const ApiException(
        ApiFailure.refused,
        status: 403,
        code: 'token_not_allowed',
        message: 'App sessions must use POST /api/app/sip-credentials',
      );
    }
    if (method == 'POST' && path == '/api/app/sip-credentials') {
      if (credentialsError != null) throw credentialsError!;
      return <String, Object?>{
        'device_id': deviceId,
        'device_name': 'NeoPBX on Pixel 8',
        'client_kind': 'mobile',
        'username': 'dev-$deviceId',
        'password': sipPassword,
        'extension': '200',
        'display_name': 'Clara Fernhill',
        'domain': 'pbx.fernhill.example',
        'socket_path': '/ws/sip',
        'expires_at': DateTime.now().toUtc().add(const Duration(hours: 12)).toIso8601String(),
      };
    }
    if (method == 'GET' && path == '/api/media/ice-servers') {
      return <String, Object?>{
        'ice_servers': [
          <String, Object?>{
            'urls': ['stun:stun.fernhill.example:3478'],
          },
        ],
      };
    }
    if (method == 'GET' && path == '/api/webcaller/me') {
      return <String, Object?>{
        'extension': <String, Object?>{
          'id': 'ext-200',
          'number': '200',
          'name': 'Clara Fernhill',
          'department_id': 'dep-1',
          'enabled': true,
        },
        'features': <String, Object?>{
          'status': true,
          'record': featureRecord,
          'merge': featureMerge,
          'transfer': featureTransfer,
          'move': featureMove,
          'voicemail': true,
          'reply': true,
          'pickup_code': '*20*',
        },
        'push': <String, Object?>{'enabled': false, 'public_key': '', 'show_caller': true},
      };
    }
    if (method == 'GET' && path.startsWith('/api/forwarding/')) {
      return <String, Object?>{
        'extension_id': 'ext-200',
        'mobile_number': mobileNumber,
        'mobile_confirm': false,
        'custom_1_name': '',
        'custom_2_name': '',
        'profiles': <Object?>[],
        'office_hours': {'enabled': false, 'open': 'available', 'closed': 'dnd', 'break': 'away'},
        'has_office_hours': false,
        'updated_at': '2026-12-01T08:00:00.000Z',
      };
    }
    if (method == 'GET' && path == '/api/emergency/numbers') {
      if (emergencyUnreachable) {
        throw const ApiException(ApiFailure.network, message: 'Not reachable');
      }
      return <String, Object?>{
        'country': emergencyCountry,
        'numbers': emergencyNumbers,
        'forms': emergencyForms ?? <String, Object?>{for (final n in emergencyNumbers) n: n},
      };
    }
    if (method == 'GET' && path == '/api/me/devices') {
      return <String, Object?>{'items': ownDevices, 'total': ownDevices.length, 'limit': 50, 'offset': 0};
    }
    if (method == 'GET' && path == '/api/me/calls') {
      await ownCallsGate?.future;
      if (failOwnCalls > 0 && failOwnCalls-- > 0) throw const ApiException(ApiFailure.network);
      final items = missOwnCalls > 0 && missOwnCalls-- > 0 ? const <Object?>[] : ownCalls;
      return <String, Object?>{'items': items, 'total': items.length, 'limit': 20, 'offset': 0};
    }
    if (method == 'POST' && path.startsWith('/api/calls/') && path.endsWith('/fax')) {
      if (takeFaxError != null) throw takeFaxError!;
      return null;
    }
    if (method == 'POST' && path.startsWith('/api/calls/') && path.endsWith('/door/open')) {
      if (openDoorError != null) throw openDoorError!;
      return null;
    }
    if (method == 'POST' && path.startsWith('/api/calls/') && path.endsWith('/add')) return null;
    if (method == 'GET' && path == '/api/fax/boxes') {
      return <String, Object?>{
        'items': [
          for (final e in faxBoxes.entries)
            <String, Object?>{
              'id': e.key,
              'department_id': '1',
              'name': e.value,
              'kind': 'user',
              'extension_id': null,
              'number': '',
              'fax_number': '',
              'station_id': '',
              'header': '',
              'mail_to': <Object?>[],
              'mail_members': false,
              'member_ids': <Object?>[],
              'automatic': true,
              'user_id': null,
              'unread': 0,
              'created_at': '2026-12-01T00:00:00.000Z',
              'updated_at': '2026-12-01T00:00:00.000Z',
            },
        ],
        'total': faxBoxes.length,
        'limit': 200,
        'offset': 0,
      };
    }
    if (method == 'GET' && path == '/api/calls/live') {
      return <String, Object?>{'items': liveCalls, 'total': liveCalls.length, 'limit': 50, 'offset': 0};
    }
    if (method == 'GET' && path == '/api/phonebook/lookup') {
      await phonebookHold?.future;
      final num = query?['number'] ?? '';
      return <String, Object?>{
        'number': num,
        'source': phonebookNames.containsKey(num) ? 'phonebook' : '',
        'name': phonebookNames[num] ?? '',
        'company': '',
        'kind': '',
      };
    }
    if (method == 'POST' && path.endsWith('/answer') && path.startsWith('/api/me/calls/')) {
      if (answerPendingError != null) throw answerPendingError!;
      final id = path.split('/')[4];
      return <String, Object?>{
        'call_id': id,
        'device_id': deviceId,
        'state': 'ringing',
        'started_at': DateTime.now().toUtc().toIso8601String(),
      };
    }
    if (method == 'POST' && path.endsWith('/voicemail') && path.startsWith('/api/me/calls/')) {
      return null;
    }
    if (method == 'POST' && path.endsWith('/reply') && path.startsWith('/api/me/calls/')) {
      return <String, Object?>{'channel': 'chat', 'conversation_id': 'conv-1'};
    }
    if (method == 'POST' && (path.endsWith('/move') || path.endsWith('/take')) && path.startsWith('/api/me/calls/')) {
      final id = path.split('/')[4];
      final isTake = path.endsWith('/take');
      final reqMap = body as Map<String, Object?>? ?? const {};
      final toDev = (reqMap['device_id'] as String?) ?? '';
      return <String, Object?>{
        'call_id': id,
        'extension_id': 'ext-200',
        'from_device_id': isTake ? 'dev-desk-2' : deviceId,
        'to_device_id': isTake ? deviceId : toDev,
        'to_mobile': reqMap['to'] == 'mobile',
        'take': isTake,
        'state': 'ringing',
        'reason': '',
        'started_at': DateTime.now().toUtc().toIso8601String(),
      };
    }
    if (method == 'POST' && path.endsWith('/recording') && path.startsWith('/api/calls/')) {
      if (recordingError != null) throw recordingError!;
      final map = body as Map<String, Object?>? ?? const {};
      final starting = map['action'] == 'start';
      return <String, Object?>{
        'recording': starting,
        'paused': false,
        'recording_id': starting ? 'rec-1' : '',
        'announcing': false,
        'objected': false,
        'may_control': true,
        'announcement': '',
      };
    }
    if (method == 'POST' && (path.endsWith('/merge') || path.endsWith('/transfer') || path.endsWith('/divert'))) {
      return null;
    }
    if (method == 'POST' && path == '/api/webcaller/quality') {
      final map = body as Map<String, Object?>? ?? const {};
      final dir = map['direction'];
      if (dir != 'incoming' && dir != 'outgoing') {
        throw ApiException(
          ApiFailure.refused,
          status: 400,
          code: 'call_quality_invalid',
          message: 'Invalid direction: $dir',
        );
      }
      if (qualityFailuresRemaining > 0) {
        qualityFailuresRemaining--;
        throw const ApiException(ApiFailure.refused, status: 404, code: 'call_quality_no_call', message: 'Not written');
      }
      return <String, Object?>{
        'mos': 4.3,
        'level': 'good',
        'samples': 2,
        'duration_ms': 4000,
        'average': <String, Object?>{},
        'worst': <String, Object?>{'offset_ms': 0, 'duration_ms': 4000, 'mos': 4.3},
        'levels_percent': <String, Object?>{'good': 100.0, 'fair': 0.0, 'poor': 0.0},
        'recoveries': 0,
        'relayed': false,
      };
    }
    return <String, Object?>{};
  }

  @override
  Future<ApiResponse> raw(String method, String path, {Map<String, String>? query, ApiBody? body}) async =>
      ApiResponse(status: 200, headers: const <String, String>{}, body: Uint8List(0));
}

/// One of the person's own calls, as `GET /api/me/calls` lists it.
Map<String, Object?> ownCall({
  required String id,
  String extension = '',
  String trunk = 'tr-1',
  String number = '+493023125417',
  Map<String, Object?>? fax,
  String? sipCallId,
}) => <String, Object?>{
  'id': id,
  'state': 'talking',
  'direction': 'outbound',
  'device_id': 'dev-app-1',
  'device_name': 'Phone app on Pixel 8',
  'sip_call_id': ?sipCallId,
  'ringing_device_ids': <Object?>[],
  'remote': <String, Object?>{
    'extension_id': '',
    'extension': extension,
    'name': 'Nordlicht Bäckerei',
    'device_id': '',
    'number': number,
    'trunk_id': trunk,
  },
  'on_hold': false,
  'emergency': false,
  'help_line': false,
  'movable': false,
  'started_at': DateTime.utc(2026, 12, 6, 12).toIso8601String(),
  'kind': fax == null ? 'voice' : 'fax',
  'fax': fax,
};

/// The push routes of one phone system, as the server answers them.
class _FakePushApi implements PushServerApi {
  final List<({String deviceId, String sipPassword, PushRegistration registration})> registered = [];
  final List<({String deviceId, String credential, String? handle})> pendingReads = [];

  /// What `GET .../push/pending?handle=` answers, by handle.
  final Map<String, List<PushItem>> items = <String, List<PushItem>>{};
  String serverId = 'srv-fernhill';
  bool wakesFailing = false;
  Future<void> Function()? beforeReply;

  @override
  Future<PushRegistrationAnswer> register({
    required String deviceId,
    required String sipPassword,
    required PushRegistration registration,
  }) async {
    registered.add((deviceId: deviceId, sipPassword: sipPassword, registration: registration));
    return PushRegistrationAnswer(serverId: serverId, wakesFailing: wakesFailing);
  }

  @override
  Future<void> remove({required String deviceId, required String sipPassword}) async {}

  final List<PushRegistration> accountRegistered = [];

  @override
  Future<String> registerAccount({required PushRegistration registration}) async {
    accountRegistered.add(registration);
    return serverId;
  }

  final List<({String deviceId, String credential, String handle})> declined = [];
  final List<({String deviceId, String sipPassword, int delaySeconds})> testCalls = [];

  @override
  Future<void> decline({required String deviceId, required String deviceCredential, required String handle}) async =>
      declined.add((deviceId: deviceId, credential: deviceCredential, handle: handle));

  @override
  Future<String> testCall({required String deviceId, required String sipPassword, required int delaySeconds}) async {
    testCalls.add((deviceId: deviceId, sipPassword: sipPassword, delaySeconds: delaySeconds));
    return 'h-test';
  }

  @override
  Future<List<PushItem>> pending({required String deviceId, required String deviceCredential, String? handle}) async {
    pendingReads.add((deviceId: deviceId, credential: deviceCredential, handle: handle));
    if (beforeReply != null) await beforeReply!();
    return items[handle] ?? const [];
  }
}

/// A phone's secure storage; the states of the [locked] phone systems can't be
/// read, as before the phone was unlocked, nor written unless [writable].
class _PushSecretStore extends MemorySecretStore {
  Set<String> locked = const {};
  bool writable = false;
  bool refuseDeletes = false;

  bool _isLocked(String key) => locked.any((id) => key == PushService.stateKey(id));

  @override
  Future<String?> read(String key) async => _isLocked(key) ? throw StateError('locked') : super.read(key);

  @override
  Future<void> write(String key, String value) async =>
      _isLocked(key) && !writable ? throw StateError('locked') : super.write(key, value);

  @override
  Future<void> delete(String key) async =>
      refuseDeletes ? throw StateError('unlock prompt dismissed') : super.delete(key);
}

class _FakePushAlerts implements PushAlertSink {
  final List<(String, String)> messages = [];
  final List<(String, String)> voicemails = [];

  @override
  Future<void> message({required String systemId, required String conversationId}) async =>
      messages.add((systemId, conversationId));

  @override
  Future<void> voicemail({required String systemId, required String messageId}) async =>
      voicemails.add((systemId, messageId));

  final List<String> endedOffline = [];
  final List<(String, String)> faxes = [];

  @override
  Future<void> fax({required String systemId, required String faxId}) async => faxes.add((systemId, faxId));

  @override
  Future<void> callEndedOffline({required String systemId}) async => endedOffline.add(systemId);
}

PushItem _ringing(
  String handle,
  String callId, {
  String name = 'Nordlicht Bäckerei',
  String number = '+493023125417',
}) => PushItem(
  handle: handle,
  kind: 'incoming_call',
  itemId: callId,
  state: 'ringing',
  fromName: name,
  fromNumber: number,
);

PhoneSystem _system(String id, {String host = 'pbx.fernhill.example', String ext = '200', bool signedIn = true}) =>
    PhoneSystem(
      id: id,
      address: ServerAddress.parse(host).$1!,
      name: id == 'fernhill' ? 'Fernhill IT' : 'Second PBX',
      version: '0.0.109',
      username: 'e2e_owner',
      displayName: 'Clara Fernhill',
      extension: ext,
      signedIn: signedIn,
    );

ServerConnection _conn(PhoneSystem system, _FakeApiCaller caller) => ServerConnection(
  address: system.address,
  cookies: CookieJar({'neopbx.sid': 'session-cookie-secret'}),
  caller: caller,
  openLive: () => Completer<WebSocket>().future,
);

Future<void> _pumpMicrotasks([int rounds = 6]) async {
  for (var i = 0; i < rounds; i++) {
    await Future<void>.delayed(Duration.zero);
  }
}

void main() {
  group('EmergencyNumbers', () {
    test('detects universal, country-specific, international, prefixed, URI and paused emergency numbers', () {
      expect(EmergencyNumbers.match('112'), '112');
      expect(EmergencyNumbers.match('110'), '110');
      expect(EmergencyNumbers.match('911'), '911');
      expect(EmergencyNumbers.match(' 1 1 2 '), '112');
      expect(EmergencyNumbers.match('\u202A+49 112\u202C', countryIso: 'DE'), '112');
      expect(EmergencyNumbers.match('+49 112', countryIso: 'DE'), '112');
      expect(EmergencyNumbers.match('+49 (0) 112', countryIso: 'DE'), '112');
      expect(EmergencyNumbers.match('0049 112', countryIso: 'DE'), '112');
      expect(EmergencyNumbers.match('011 49 112', countryIso: 'US'), '112');
      expect(EmergencyNumbers.match('0112', countryIso: 'DE'), '112');
      expect(EmergencyNumbers.match('0110', countryIso: 'DE'), '110');
      expect(EmergencyNumbers.match('999', countryIso: 'GB'), '999');
      expect(EmergencyNumbers.match('0999', countryIso: 'GB'), '999');
      expect(EmergencyNumbers.match('+44 999', countryIso: 'DE'), '999');
      expect(EmergencyNumbers.match('+1 911', countryIso: 'DE'), '911');
      expect(EmergencyNumbers.isEmergency('999', countryIso: 'DE'), isFalse);
      expect(EmergencyNumbers.match('144', countryIso: 'CH'), '144');
      for (final n in ['128', '140', '141', '147']) {
        expect(EmergencyNumbers.match(n, countryIso: 'AT'), n);
      }
      for (final n in ['142', '143', '145', '147', '1414', '1415', '01415']) {
        expect(EmergencyNumbers.match(n, countryIso: 'CH'), n.replaceFirst(RegExp('^0'), ''));
      }
      for (final n in ['15', '17', '18', '114', '115', '119', '191', '196', '197', '116000', '116117']) {
        expect(EmergencyNumbers.match(n, countryIso: 'FR'), n);
      }
      for (final n in ['113', '114', '115', '118', '1530']) {
        expect(EmergencyNumbers.match(n, countryIso: 'IT'), n);
      }
      for (final n in [
        '365115',
        '3651 17',
        '3651 0 18',
        '#31#3651112',
        '3651#31#17',
        '3651 0033 15',
        '+15',
        '0015',
        '0033 0 116117',
      ]) {
        expect(EmergencyNumbers.match(n, countryIso: 'FR'), isNotNull, reason: n);
      }
      for (final n in ['36510', '3651', '3651 0199001234', '3651 116111', '150', '+33 150', '0015 5']) {
        expect(EmergencyNumbers.match(n, countryIso: 'FR'), isNull, reason: n);
      }
      expect(EmergencyNumbers.match('365115', countryIso: 'DE'), isNull);
      for (final n in ['3651 +33 15', '3651+33112', '3651 +33 0 116117']) {
        expect(EmergencyNumbers.match(n, countryIso: 'FR'), isNotNull, reason: n);
        expect(EmergencyNumbers.match(n, countries: EmergencyNumbers.serverCountries), isNotNull, reason: n);
        expect(EmergencyNumbers.match(n, countryIso: 'DE'), isNull, reason: n);
      }
      expect(EmergencyNumbers.normalize('3651 +33 15'), '3651+3315');
      expect(EmergencyNumbers.normalize('3652 +33 15'), '36523315');
      expect(EmergencyNumbers.match('3651 17', countries: EmergencyNumbers.serverCountries), '17');
      expect(EmergencyNumbers.match('3651 17', countries: const ['DE', 'AT', 'CH']), isNull);
      expect(EmergencyNumbers.match('113', countries: EmergencyNumbers.serverCountries), '113');
      expect(EmergencyNumbers.match('113', countryIso: 'LU'), '113');
      expect(EmergencyNumbers.match('+352 113', countryIso: 'DE'), '113');
      expect(EmergencyNumbers.isEmergency('113', countryIso: 'DE'), isFalse);
      expect(EmergencyNumbers.match('000', countryIso: 'AU'), '000');
      expect(EmergencyNumbers.match('tel:112'), '112');
      expect(EmergencyNumbers.match('tel:112;phone-context=+49'), '112');
      expect(EmergencyNumbers.match('tel:%2B49%20112'), '112');
      expect(EmergencyNumbers.match('sip:112@pbx.fernhill.example'), '112');
      expect(EmergencyNumbers.match('sips:+49112@pbx.fernhill.example;user=phone'), '112');
      expect(EmergencyNumbers.match('callto://112'), '112');
      expect(EmergencyNumbers.match('112,1'), '112');
      expect(EmergencyNumbers.match('112;9'), '112');
      // The number ends at a phone's pause or wait and at "ext", as for the
      // server (P158).
      expect(EmergencyNumbers.match('112p4'), '112');
      expect(EmergencyNumbers.match('112w4'), '112');
      expect(EmergencyNumbers.match('112 ext 5'), '112');
      expect(EmergencyNumbers.match('112EXT5'), '112');
      expect(EmergencyNumbers.match('112#'), '112');
      expect(EmergencyNumbers.match('112##'), '112');
      expect(EmergencyNumbers.match('#31#112#'), '112');
      expect(EmergencyNumbers.match('112:1'), '112');
      // Any number of codes that hide or show the number (P158)
      expect(EmergencyNumbers.match('#31#*31#112'), '112');
      expect(EmergencyNumbers.match('*31#*31#*31#112#'), '112');
      expect(EmergencyNumbers.match('#31#112'), '112');
      expect(EmergencyNumbers.match('#31#+49 112'), '112');
      expect(EmergencyNumbers.match('*31#0112'), '112');
      expect(EmergencyNumbers.match('*67 911', countryIso: 'US'), '911');
      // *67 before an emergency number on every phone, as before; *82 only
      // in North America, elsewhere it is the barge code (P158c (2))
      expect(EmergencyNumbers.match('*67 911', countryIso: 'DE'), '911');
      expect(EmergencyNumbers.match('*67 112', countryIso: 'DE'), '112');
      expect(EmergencyNumbers.match('#31#*67112', countryIso: 'FR'), '112');
      expect(EmergencyNumbers.match('*82 911', countryIso: 'US'), '911');
      expect(EmergencyNumbers.match('*82110', countryIso: 'DE'), isNull);
      // A phone whose country is not known counts as outside North America
      // (P158d (5))
      expect(EmergencyNumbers.match('*82 911'), isNull);
      expect(EmergencyNumbers.match('*82112'), isNull);
      // A ? before the number is read, as before (P158d (5))
      expect(EmergencyNumbers.match('?112', countryIso: 'DE'), '112');
      expect(EmergencyNumbers.match(' ? 110', countryIso: 'DE'), '110');
      expect(EmergencyNumbers.readForms('*67112', const {'112': '112'}, 'DE'), '112');
      expect(EmergencyNumbers.readForms('*82112', const {'112': '112'}, 'DE'), isNull);
      expect(EmergencyNumbers.readForms('*82112', const {'112': '112'}, 'DE', phoneIso: 'CA'), '112');
      // What the app read before it still reads (P158c (2)): a plus at
      // the end, a question mark, typographic dashes and spaces, a tel link
      // with a host
      for (final s in [
        '112+',
        '+112+',
        '1+12',
        '112\uff03',
        '\u2795112',
        '112?',
        '1–1–2',
        '1‑12',
        '−112',
        '1­12',
        '1 12',
        '1 12',
        'tel:112@pbx.example.com',
      ]) {
        expect(EmergencyNumbers.match(s, countryIso: 'DE'), '112', reason: s);
      }
      expect(EmergencyNumbers.match('18+', countryIso: 'FR'), '18');
      // The named faults of the old reading stay refused
      for (final s in ['112a', 'x112', 'sip:peter112@pbx.example.com', '11:5', '+39 0112']) {
        expect(EmergencyNumbers.match(s, countryIso: s.startsWith('+39') ? 'IT' : 'DE'), isNull, reason: s);
      }
      expect(EmergencyNumbers.match('091:1', countryIso: 'ES'), '091');
      // 110west and "112 Polizei": the number ends at the w and the p (P158c (3))
      expect(EmergencyNumbers.match('110west', countryIso: 'DE'), '110');
      expect(EmergencyNumbers.match('112 Polizei', countryIso: 'DE'), '112');
      // A link of any length is read without a recursion, a broken one is
      // refused without an exception (P158c (5))
      final long = '${'#31#' * 8000}112';
      expect(EmergencyNumbers.match(long, countryIso: 'DE'), '112');
      expect(EmergencyNumbers.readForms(long, const {'112': '112'}, 'DE'), '112');
      expect(EmergencyNumbers.match('${'#31#' * 8000}1120', countryIso: 'DE'), isNull);
      for (final s in ['tel:%FF', 'tel:%E0%A4', 'sip:%C3@h', 'callto:%80', 'tel:11%2']) {
        expect(EmergencyNumbers.serverKey(s), isNull, reason: s);
        expect(EmergencyNumbers.match(s, countryIso: 'DE'), isNull, reason: s);
        expect(EmergencyNumbers.normalize(s), '', reason: s);
      }
      expect(EmergencyNumbers.match('19222', countryIso: 'DE', extraNumbers: const ['19222']), '19222');
      expect(EmergencyNumbers.isEmergency('+49 30 23125 201', countryIso: 'DE'), isFalse);
      expect(EmergencyNumbers.isEmergency('+49 30 112000', countryIso: 'DE'), isFalse);
      expect(EmergencyNumbers.isEmergency('030 112456', countryIso: 'DE'), isFalse);
      expect(EmergencyNumbers.isEmergency('1120', countryIso: 'DE'), isFalse);
      expect(EmergencyNumbers.isEmergency('201', countryIso: 'DE'), isFalse);
    });
  });

  group('CallQualityTracker', () {
    test('computes ITU-T G.107 E-model MOS, weak reasons and summary report', () {
      final good = scoreQualityStretch(
        packetsLostPercent: 0,
        concealedPercent: 0,
        jitterMs: 5,
        rttMs: 40,
        noAudio: false,
      );
      expect(good.mos, closeTo(4.39, 0.03));
      expect(good.level, QualityLevel.good);
      expect(good.reason, isNull);

      final lossPoor = scoreQualityStretch(
        packetsLostPercent: 10,
        concealedPercent: 0,
        jitterMs: 5,
        rttMs: 40,
        noAudio: false,
      );
      expect(lossPoor.mos, closeTo(3.46, 0.05));
      expect(lossPoor.level, QualityLevel.poor);
      expect(lossPoor.reason, QualityReason.packetLoss);

      final latencyFair = scoreQualityStretch(
        packetsLostPercent: 0,
        concealedPercent: 0,
        jitterMs: 5,
        rttMs: 600,
        noAudio: false,
      );
      expect(latencyFair.mos, closeTo(3.74, 0.05));
      expect(latencyFair.level, QualityLevel.fair);
      expect(latencyFair.reason, QualityReason.latency);

      final jitterWeak = scoreQualityStretch(
        packetsLostPercent: 0,
        concealedPercent: 0,
        jitterMs: 160,
        rttMs: 20,
        noAudio: false,
      );
      expect(jitterWeak.level, isNot(QualityLevel.good));
      expect(jitterWeak.reason, QualityReason.jitter);

      final noAudio = scoreQualityStretch(
        packetsLostPercent: null,
        concealedPercent: null,
        jitterMs: null,
        rttMs: null,
        noAudio: true,
      );
      expect(noAudio.level, QualityLevel.poor);
      expect(noAudio.reason, QualityReason.noAudio);

      final start = DateTime.utc(2026, 12, 7, 12);
      final tracker = CallQualityTracker(startedAt: start);
      expect(
        tracker.addReading(
          ce.CallStatistics(
            sampledAt: start,
            rttMs: 40,
            jitterMs: 4,
            packetsReceived: 100,
            packetsLost: 0,
            bytesReceived: 16000,
            codec: 'opus',
            relayed: false,
          ),
        ),
        isNull,
      );
      final s1 = tracker.addReading(
        ce.CallStatistics(
          sampledAt: start.add(const Duration(seconds: 2)),
          rttMs: 40,
          jitterMs: 5,
          packetsReceived: 200,
          packetsLost: 0,
          bytesReceived: 32000,
          codec: 'opus',
          relayed: true,
        ),
      );
      expect(s1?.level, QualityLevel.good);
      final s2 = tracker.addReading(
        ce.CallStatistics(
          sampledAt: start.add(const Duration(seconds: 4)),
          rttMs: 50,
          jitterMs: 6,
          packetsReceived: 280,
          packetsLost: 20,
          bytesReceived: 44000,
          codec: 'opus',
          relayed: true,
        ),
      );
      expect(s2?.level, QualityLevel.poor);
      expect(s2?.reason, QualityReason.packetLoss);
      tracker.recordRecovery();

      final summary = tracker.buildSummary(
        deviceId: 'dev-1',
        direction: ce.CallDirection.outgoing,
        endedAt: start.add(const Duration(seconds: 6)),
      );
      expect(summary, isNotNull);
      expect(summary!.deviceId, 'dev-1');
      expect(summary.direction, 'outgoing');
      expect(summary.samples, 2);
      expect(summary.codec, 'opus');
      expect(summary.relayed, isTrue);
      expect(summary.recoveries, 1);
      expect(summary.worst.mos, lessThan(4.0));

      final incomingSummary = tracker.buildSummary(
        deviceId: 'dev-1',
        direction: ce.CallDirection.incoming,
        endedAt: start.add(const Duration(seconds: 6)),
      );
      expect(incomingSummary?.direction, 'incoming');
    });
  });

  group('MobileCallService state machine & integrations', () {
    late tc.FakeTelecom telecom;
    late FakeAppPermissions permissions;
    late FakePhoneDialer dialer;
    late _MutableConnectivity connectivity;
    late FakeCallTonePlayer tones;
    late _FakeMediaEngine media;
    late Map<String, _FakeSipUa> uas;
    // Phone systems that answer no REGISTER, also after a reconnect
    late Set<String> down;
    late Map<String, _FakeApiCaller> callers;
    late DateTime now;
    late List<(String, CallParty)> missedCalls;
    late List<String> signedOutSystems;
    late int vibrateCount;
    late Map<String, Uint8List> pictures;
    late List<CallNotice> notices;
    // Phone systems whose Asterisk refuses the password, and the SIP connections made
    late Set<String> refusing;
    late int uaStarts;
    late MobileCallService service;
    late MobileCallService Function({
      Duration phoneMissingAfter,
      Duration phoneRetryAfter,
      Duration removeLimit,
      Duration ownCallsAgain,
    })
    build;
    // Phone systems with a sign-out that waits for their last call
    late Set<String> signingOut;
    late Duration statisticsEvery;
    StreamSubscription<CallNotice>? noticeSub;

    Future<void> sync(List<PhoneSystem> systems, {String? activeId}) async {
      await service.syncSystems(
        systems,
        activeSystemId: activeId ?? systems.firstOrNull?.id,
        connectionFor: (id) async {
          final sys = systems.where((s) => s.id == id).firstOrNull;
          if (sys == null) return null;
          return _conn(sys, callers.putIfAbsent(id, _FakeApiCaller.new));
        },
      );
      await _pumpMicrotasks();
    }

    setUp(() {
      telecom = tc.FakeTelecom();
      permissions = FakeAppPermissions();
      dialer = FakePhoneDialer(countryIsoValue: 'DE', modelName: 'Pixel 8');
      connectivity = _MutableConnectivity();
      tones = FakeCallTonePlayer();
      media = _FakeMediaEngine();
      uas = <String, _FakeSipUa>{};
      down = <String>{};
      refusing = <String>{};
      uaStarts = 0;
      callers = <String, _FakeApiCaller>{};
      now = DateTime.utc(2026, 12, 7, 14, 0, 0);
      missedCalls = <(String, CallParty)>[];
      signedOutSystems = <String>[];
      vibrateCount = 0;
      pictures = {};
      notices = <CallNotice>[];
      signingOut = <String>{};
      statisticsEvery = const Duration(hours: 1);

      build =
          ({
            phoneMissingAfter = const Duration(seconds: 15),
            phoneRetryAfter = const Duration(seconds: 5),
            removeLimit = const Duration(seconds: 10),
            ownCallsAgain = const Duration(seconds: 10),
          }) => MobileCallService(
            telecom: telecom,
            permissions: permissions,
            phoneDialer: dialer,
            connectivity: connectivity,
            tonePlayer: tones,
            clock: () => now,
            phoneMissingAfter: phoneMissingAfter,
            phoneRetryAfter: phoneRetryAfter,
            removeLimit: removeLimit,
            qualityRetryDelay: Duration.zero,
            ringLookAgain: const Duration(milliseconds: 5),
            ownCallsAgain: ownCallsAgain,
            tickInterval: const Duration(hours: 1),
            wakeRegistrationTimeout: const Duration(seconds: 2),
            idleUnregisterAfter: const Duration(milliseconds: 40),
            hangupWaitWhileIdle: const Duration(milliseconds: 400),
            hangupWaitOnSignOut: const Duration(milliseconds: 300),
            emergencyRestartNoticeAfter: const Duration(milliseconds: 150),
            emergencyRegistrationWait: const Duration(milliseconds: 300),
            emergencyCheckWait: const Duration(milliseconds: 200),
            onMissedCall: (sysId, party) async => missedCalls.add((sysId, party)),
            onSignedOut: (sysId, _) async => signedOutSystems.add(sysId),
            onVibrate: () async => vibrateCount++,
            signOutPending: (id) => signingOut.contains(id),
            callerPicture: (sysId, number) async => pictures['$sysId/$number'],
            engineBuilder: (systemId, config) => ce.CallEngine(
              ce.CallEngineConfig(
                socketBase: config.socketBase,
                credentialProvider: config.credentialProvider,
                iceServerProvider: config.iceServerProvider,
                connectivityMonitor: config.connectivityMonitor,
                audioRouteController: config.audioRouteController,
                noiseSuppressionController: config.noiseSuppressionController,
                mergeDelegate: config.mergeDelegate,
                mayComeBack: config.mayComeBack,
                mediaEngine: media,
                userAgentFactory: (uaCfg) {
                  uaStarts++;
                  final ua = _FakeSipUa(uaCfg)
                    ..registers = !down.contains(systemId)
                    ..refuses = refusing.contains(systemId);
                  uas[systemId] = ua;
                  return ua;
                },
                clock: config.clock,
                statisticsInterval: statisticsEvery,
              ),
            ),
          );
      service = build();
      noticeSub = service.notices.listen(notices.add);
    });

    tearDown(() async {
      await noticeSub?.cancel();
      await service.dispose();
      await connectivity.dispose();
      await telecom.dispose();
      await tones.dispose();
    });

    // #1834: a held sign-out waits for a call as long as the call may be one; each look is a minute
    for (final (what, number, looks) in const [
      ('whose sound stopped', '203', 15),
      ('that is heard', '203', 0),
      ('on hold', '203', 120),
      ('without counted packets', '203', 120),
      ('that never stops ringing', '203', 15),
    ]) {
      test('a call $what holds a sign-out back ${looks == 0 ? 'until it ends' : 'for $looks quiet minutes'}', () async {
        statisticsEvery = const Duration(milliseconds: 1);
        callers['fernhill'] = _FakeApiCaller()..deviceId = 'dev-1';
        await sync([_system('fernhill')]);
        await service.call(number);
        await _pumpMicrotasks();
        final session = uas['fernhill']!.sessions.single;
        if (what != 'that never stops ringing') {
          await session.simulateRemoteAnswer();
          await _pumpMicrotasks();
          expect(service.current?.phase, CallPhase.active);
        }
        if (what == 'on hold') {
          service.setHeld(true);
          await _pumpMicrotasks();
          expect(service.current?.phase, CallPhase.held);
        }
        var packets = 100;
        Future<void> heard() async {
          if (what != 'without counted packets') {
            media.peerConnections.last.nextStats = [
              ce.RtcStatEntry(id: 'in', type: 'inbound-rtp', values: {'kind': 'audio', 'packetsReceived': packets}),
            ];
          }
          await Future<void>.delayed(const Duration(milliseconds: 10));
        }

        await heard();
        signingOut.add('fernhill');
        // The first look only sees where the call is
        service.lookForStuckCalls();
        for (var i = 1; i < (looks == 0 ? 130 : looks); i++) {
          if (looks == 0) {
            packets += 50;
            await heard();
          }
          service.lookForStuckCalls();
          expect(service.systemsInCall, {'fernhill'}, reason: 'after $i quiet minutes');
        }
        if (looks > 0) {
          service.lookForStuckCalls();
          expect(service.systemsInCall, isEmpty);
        }
      });
    }

    test(
      'a sign-out during an emergency call goes at once, and that call alone goes on until the hang-up (#2598)',
      () async {
        callers['fernhill'] = _FakeApiCaller()..deviceId = 'dev-1';
        dialer.canDialResult = false;
        await sync([_system('fernhill')]);
        final ua = uas['fernhill']!;
        await service.call('203');
        await _pumpMicrotasks();
        final other = ua.sessions.last;
        await other.simulateRemoteAnswer();
        await _pumpMicrotasks();
        expect(service.systemsInCall, {'fernhill'});
        await service.call('112');
        await _pumpMicrotasks();
        final emergency = ua.sessions.last;
        await emergency.simulateRemoteAnswer();
        await _pumpMicrotasks();
        final ringing = ua.simulateIncoming(number: '201', displayName: 'Anna Weber');
        await _pumpMicrotasks();
        expect(service.systemsInCall, isEmpty, reason: 'an emergency call holds no sign-out back');

        await sync([_system('fernhill', signedIn: false)]);
        expect(emergency.hungUp, isFalse);
        expect(service.emergencyUpOn('fernhill'), isTrue);
        expect(service.emergencyUp, isTrue, reason: 'Quit must not end it');
        expect(ua.stopped, isFalse);
        expect(other.hungUp, isTrue);
        expect(ringing.lastRejectStatus, 480, reason: 'it goes on ringing on the other devices');
        final view = service.current!;
        expect(view.phase, CallPhase.active);
        expect(view.party.number, '112');
        expect(view.signInAfterCall, isTrue);
        expect((view.transferAllowed, view.moveAllowed, view.recordAllowed), (false, false, false));

        // Nothing new on its phone, in or out
        callers['fernhill']!.ownCalls = [ownCall(id: 'late-1', number: '202')];
        final late = ua.simulateIncoming(number: '202', displayName: 'Ben Karsten', serverCallId: 'late-1');
        await _pumpMicrotasks(12);
        expect(late.lastRejectStatus, 480);
        final dialled = ua.sessions.length;
        for (final number in ['204', '110']) {
          final dial = service.call(number);
          await _pumpMicrotasks();
          service.answerBesideEmergency(take: true);
          await dial;
        }
        expect(ua.sessions, hasLength(dialled));
        expect(service.current?.party.number, '112');

        // Signed in again meanwhile: the new session's phone starts after the call
        await sync([_system('fernhill')]);
        expect(uas['fernhill'], same(ua));
        service.hangUp();
        await _pumpMicrotasks();
        await Future<void>.delayed(const Duration(milliseconds: 50));
        expect(emergency.hungUp, isTrue);
        expect(ua.stopped, isTrue);
        expect(service.current, isNull);
        expect(service.emergencyUpOn('fernhill'), isFalse);
        expect(uas['fernhill'], isNot(same(ua)));
      },
    );

    for (final (what, rings) in [
      ('that may be a call back', true),
      ('the server knows nothing of', true),
      ('while the session is over', true),
      ('that is an ordinary one', false),
    ]) {
      test(
        'signed out during an emergency call, a new call $what ${rings ? 'rings' : 'is turned away'} (#2598)',
        () async {
          callers['fernhill'] = _FakeApiCaller()..deviceId = 'dev-1';
          dialer.canDialResult = false;
          await sync([_system('fernhill')]);
          final ua = uas['fernhill']!;
          await service.call('112');
          await _pumpMicrotasks(12);
          final emergency = ua.sessions.last;
          await emergency.simulateRemoteAnswer();
          await _pumpMicrotasks(12);
          await sync([_system('fernhill', signedIn: false)]);
          final mayBe = what == 'that may be a call back';
          callers['fernhill']!.ownCalls = [
            if (mayBe || !rings)
              {...ownCall(id: 'new-1', number: '030'), 'may_be_callback': mayBe, 'outlives_session': mayBe},
          ];
          if (what == 'while the session is over') {
            final refused = Completer<void>()
              ..future.ignore()
              ..completeError(StateError('401'));
            callers['fernhill']!.ownCallsGate = refused;
          }
          final call = ua.simulateIncoming(number: '030', serverCallId: 'new-1');
          await _pumpMicrotasks(20);
          expect(call.lastRejectStatus, rings ? isNull : 480);
          expect(service.current?.waiting?.number, rings ? '030' : null);
          if (!rings) return;

          // The emergency call drops: the phone stays for the one that rings, until somebody hangs up
          emergency.simulateRemoteEnd();
          await _pumpMicrotasks(20);
          expect((ua.stopped, call.lastRejectStatus), (false, null));
          service.answer();
          await _pumpMicrotasks(20);
          expect((call.answered, service.current?.party.number), (true, '030'));
          service.hangUp();
          await _pumpMicrotasks();
          await Future<void>.delayed(const Duration(milliseconds: 50));
          expect((ua.stopped, service.current), (true, null));
        },
      );
    }

    test(
      'a sign-out that waits for a call goes on waiting when an emergency call joins it, and leaves that one (#2598)',
      () async {
        callers['fernhill'] = _FakeApiCaller()..deviceId = 'dev-1';
        dialer.canDialResult = false;
        await sync([_system('fernhill')]);
        final ua = uas['fernhill']!;
        await service.call('203');
        await _pumpMicrotasks();
        final other = ua.sessions.last;
        await other.simulateRemoteAnswer();
        await _pumpMicrotasks();
        signingOut.add('fernhill');
        await service.call('112');
        await _pumpMicrotasks();
        final emergency = ua.sessions.last;
        await emergency.simulateRemoteAnswer();
        await _pumpMicrotasks();
        expect(service.systemsInCall, {'fernhill'});
        expect(other.hungUp, isFalse);

        other.simulateRemoteEnd();
        await _pumpMicrotasks();
        expect(service.systemsInCall, isEmpty);
        expect(emergency.hungUp, isFalse);
        expect(ua.stopped, isFalse);
        service.hangUp();
        await _pumpMicrotasks();
        expect(ua.stopped, isTrue);
      },
    );

    test("the call system's notification gets the colleague's picture after the call rings (#1101)", () async {
      callers['fernhill'] = _FakeApiCaller()..deviceId = 'dev-1';
      await sync([_system('fernhill')]);
      final picture = Uint8List.fromList([0x89, 0x50, 0x4E, 0x47, 1, 2, 3]);
      pictures['fernhill/201'] = picture;

      uas['fernhill']!.simulateIncoming(number: '201', displayName: 'Anna Weber');
      await _pumpMicrotasks();
      expect(telecom.activeCalls.single.displayName, 'Anna Weber');
      expect(telecom.activeCalls.single.picture, same(picture));

      // A caller without a picture keeps the initials: nothing is sent.
      uas['fernhill']!.simulateIncoming(number: '+493023125417', displayName: 'Nordlicht Bäckerei');
      await _pumpMicrotasks();
      final outside = telecom.activeCalls.firstWhere((c) => c.handle == '+493023125417');
      expect(outside.picture, isNull);
    });

    test('registers all signed-in systems as mobile app devices, dials active, takes incoming on non-active, and unregisters on sign-out', () async {
      final s1 = _system('fernhill', host: 'pbx1.fernhill.example', ext: '200');
      final s2 = _system('branch', host: 'pbx2.fernhill.example', ext: '300');
      callers['fernhill'] = _FakeApiCaller()..deviceId = 'dev-1';
      callers['branch'] = _FakeApiCaller()..deviceId = 'dev-2';

      await sync([s1, s2], activeId: 'fernhill');

      expect(service.registrationStateOf('fernhill'), ce.RegistrationState.registered);
      expect(service.registrationStateOf('branch'), ce.RegistrationState.registered);
      // App sessions fetch SIP credentials from POST /api/app/sip-credentials with no body or cookies.
      final credReq = callers['fernhill']!.requests.firstWhere((r) => r.path == '/api/app/sip-credentials');
      expect(credReq.method, 'POST');
      expect(credReq.body, isNull);
      expect(callers['fernhill']!.requests.any((r) => r.path == '/api/webcaller/credentials'), isFalse);

      // Incoming call on non-active system ('branch') still rings and reports to Telecom without leaking secrets!
      uas['branch']!.simulateIncoming(number: '305', displayName: 'Branch Reception');
      await _pumpMicrotasks();
      expect(service.current?.phase, CallPhase.incoming);
      expect(service.current?.party.name, 'Branch Reception');
      expect(telecom.activeCalls.length, 1);
      expect(telecom.activeCalls.single.displayName, 'Branch Reception');
      expect(telecom.activeCalls.single.handle, isNot(contains(callers['branch']!.sipPassword)));
      expect(vibrateCount, 1);

      // Answer from system CallKit / ConnectionService UI (locked phone flow).
      telecom.simulateSystemAnswer(telecom.activeCalls.single.callId);
      await _pumpMicrotasks();
      expect(service.current?.phase, CallPhase.active);
      expect(telecom.isProximityEnabled, isTrue);

      // Sign out of branch -> unregisters and ends its call cleanly.
      await sync([s1, s2.copyWith(signedIn: false)], activeId: 'fernhill');
      expect(uas['branch']!.stopped, isTrue);
      expect(service.registrationStateOf('branch'), isNull);
      expect(service.current, isNull);
      expect(service.registrationStateOf('fernhill'), ce.RegistrationState.registered);
    });

    test('the look at the connections finds a dead socket, and a server that is gone holds up no other', () async {
      callers['fernhill'] = _FakeApiCaller()..deviceId = 'dev-1';
      callers['branch'] = _FakeApiCaller()..deviceId = 'dev-2';
      await sync([_system('fernhill'), _system('branch', host: 'pbx2.fernhill.example')], activeId: 'fernhill');
      final changes = <Set<String>>[];
      final sub = service.registrationChanges.listen((_) => changes.add(service.registeredSystems));
      addTearDown(sub.cancel);
      expect(service.registeredSystems, {'fernhill', 'branch'});

      // Both sockets died while the phone slept; the branch server is down
      uas['fernhill']!.alive = false;
      uas['branch']!
        ..alive = false
        ..registers = false;
      final watch = Stopwatch()..start();
      await service.confirmConnections(limit: const Duration(milliseconds: 300));
      expect(watch.elapsedMilliseconds, inInclusiveRange(250, 2000));
      expect(service.registeredSystems, {'fernhill'});
      expect(changes, isNotEmpty);

      // The next look connects the one that is away again
      uas['branch']!.registers = true;
      await service.confirmConnections(limit: const Duration(milliseconds: 300));
      expect(service.registeredSystems, {'fernhill', 'branch'});

      // On a slow line an answer that comes late would cost a call its socket: not asked while one rings
      final asked = (uas['fernhill']!.aliveChecks, uas['branch']!.aliveChecks);
      final ringing = uas['fernhill']!.simulateIncoming(number: '201', displayName: 'Anna Weber');
      await _pumpMicrotasks();
      await service.confirmConnections(limit: const Duration(milliseconds: 300));
      expect((uas['fernhill']!.aliveChecks, uas['branch']!.aliveChecks), (asked.$1, asked.$2 + 1));
      ringing.simulateRemoteEnd();
      await _pumpMicrotasks();
      await service.confirmConnections(limit: const Duration(milliseconds: 300));
      expect(uas['fernhill']!.aliveChecks, asked.$1 + 1);
    });

    // Handed to the phone's dialer before the app looks at its phone
    // systems: also signed out, with the send key pressed twice (P157b).
    test('112## goes to the phone dialer while signed out', () async {
      await service.call('112##');
      await _pumpMicrotasks();
      expect(dialer.openedNumbers, ['112']);
      expect(notices.where((n) => n.kind == CallNoticeKind.signedOut), isEmpty);
    });

    // A device without a dialer of its own (a tablet, an iPad without a
    // linked iPhone) loses no emergency call: whether there is one is asked
    // first, and then the call goes through the phone system as the bare
    // number, microphone optional, listed with the phone's call system as
    // a SIP call (P158c (1), P158d (1), (2)).
    // A number only the server knows as an emergency number (an outside
    // line's 9112) goes out without the microphone when the server's check
    // says so; without its answer in time the call is refused as before
    // (#1916).
    test('the server\'s check lets a number its list does not know go out without the microphone', () async {
      final s1 = _system('fernhill');
      final caller = callers['fernhill'] = _FakeApiCaller()..emergencyNumbers = const ['110', '112'];
      caller.emergencyCheck = {'9112': '112'};
      await sync([s1]);
      permissions.microphone = PermissionState.denied;
      permissions.requestMicrophoneResult = PermissionState.denied;
      media.failMicWith = ce.CallEngineErrorCode.microphoneDenied;
      await service.call('9112');
      await _pumpMicrotasks();
      expect(uas['fernhill']!.dialedTargets, ['112']);
      expect(dialer.openedNumbers, isEmpty);
      expect(notices.map((x) => x.kind), isNot(contains(CallNoticeKind.microphoneDenied)));
      final sent = caller.requests.where((r) => r.path == '/api/emergency/check').single.body! as Map<String, Object?>;
      expect(sent['number'], '9112');
      expect(sent['device_id'], isNotNull);
      uas['fernhill']!.sessions.last.simulateRemoteEnd();
      await _pumpMicrotasks();
      notices.clear();
      // An ordinary number: refused for the microphone, as before
      await service.call('202');
      await _pumpMicrotasks();
      expect(uas['fernhill']!.dialedTargets, ['112']);
      expect(notices.map((x) => x.kind), [CallNoticeKind.microphoneDenied]);
      notices.clear();
      // No answer in time, or an error: refused as before
      caller.emergencyCheckDelay = const Duration(seconds: 5);
      final slow = service.call('9112');
      await Future<void>.delayed(const Duration(milliseconds: 400));
      await slow;
      caller
        ..emergencyCheckDelay = Duration.zero
        ..emergencyCheck = null;
      await service.call('9112');
      await _pumpMicrotasks();
      expect(uas['fernhill']!.dialedTargets, ['112']);
      expect(notices.map((x) => x.kind), [CallNoticeKind.microphoneDenied, CallNoticeKind.microphoneDenied]);
      // With the microphone allowed the server is not asked
      final asked = caller.requests.where((r) => r.path == '/api/emergency/check').length;
      permissions.microphone = PermissionState.granted;
      await service.call('202');
      await _pumpMicrotasks();
      expect(caller.requests.where((r) => r.path == '/api/emergency/check'), hasLength(asked));
    });

    test('a device without a dialer places an emergency number through the phone system', () async {
      final s1 = _system('fernhill');
      callers['fernhill'] = _FakeApiCaller()..emergencyNumbers = const ['110', '112'];
      await sync([s1]);
      dialer.canDialResult = false;
      permissions.microphone = PermissionState.denied;
      permissions.requestMicrophoneResult = PermissionState.denied;
      media.failMicWith = ce.CallEngineErrorCode.microphoneDenied;
      for (final n in ['112', '112#', '112##', '#31#*31#112', '112p4']) {
        final before = uas['fernhill']!.dialedTargets.length;
        await service.call(n);
        await _pumpMicrotasks();
        expect(dialer.openedNumbers, isEmpty, reason: '$n: the dialer is never offered');
        expect(uas['fernhill']!.dialedTargets, hasLength(before + 1), reason: n);
        expect(uas['fernhill']!.dialedTargets.last, '112', reason: n);
        expect(telecom.calls.values.last.handleType, tc.TelecomHandleType.generic, reason: n);
        expect(notices.map((x) => x.kind), [CallNoticeKind.emergencyThroughPhoneSystem], reason: n);
        notices.clear();
        uas['fernhill']!.sessions.last.simulateRemoteEnd();
        await _pumpMicrotasks();
      }
    });

    // Once the phone's own dialer was offered the number, the app places
    // nothing more: on iOS a no may be the person cancelling "Call 112?"
    // (P158d (1)).
    test('a dialer that was offered the number gets the call alone, also when it says no', () async {
      final s1 = _system('fernhill');
      callers['fernhill'] = _FakeApiCaller()..emergencyNumbers = const ['110', '112'];
      await sync([s1]);
      dialer.openResult = false;
      await service.call('112#');
      await _pumpMicrotasks();
      expect(dialer.openedNumbers, ['112']);
      expect(uas['fernhill']!.dialedTargets, isEmpty);
      expect(notices.map((x) => x.kind), [CallNoticeKind.emergencyHandedToDialer]);
    });

    // Android lets only the dialer place an emergency call in its call
    // system: when it refuses to list the app's call, the call goes on
    // (P158d (2)).
    test('an emergency call goes on when the phone\'s call system refuses to list it', () async {
      final s1 = _system('fernhill');
      callers['fernhill'] = _FakeApiCaller()..emergencyNumbers = const ['110', '112'];
      await sync([s1]);
      dialer.canDialResult = false;
      await service.call('112');
      await _pumpMicrotasks();
      final session = uas['fernhill']!.sessions.single;
      telecom.simulateSystemEnd(telecom.calls.keys.last, reason: tc.TelecomEndReason.failed);
      await _pumpMicrotasks();
      expect(session.hungUp, isFalse);
      await session.simulateRemoteAnswer();
      await _pumpMicrotasks();
      expect(service.current?.phase, CallPhase.active);
      // An ordinary call is still ended with it
      session.simulateRemoteEnd();
      await _pumpMicrotasks();
      await service.call('202');
      await _pumpMicrotasks();
      final ordinary = uas['fernhill']!.sessions.last;
      expect(telecom.calls.values.last.handleType, tc.TelecomHandleType.phoneNumber);
      telecom.simulateSystemEnd(telecom.calls.keys.last, reason: tc.TelecomEndReason.failed);
      await _pumpMicrotasks();
      expect(ordinary.hungUp, isTrue);
    });

    // A fallback that cannot place the call says so, and only that, after
    // it tried every signed-in phone system that is registered (P158d (3)).
    test('an emergency call that no phone system can place says so: signed out', () async {
      dialer.canDialResult = false;
      await service.call('112');
      await _pumpMicrotasks();
      expect(notices.map((x) => x.kind), [CallNoticeKind.emergencyNotPlaced]);
    });

    test('an emergency call that no phone system can place says so: not registered', () async {
      final s1 = _system('fernhill');
      callers['fernhill'] = _FakeApiCaller()..emergencyNumbers = const ['110', '112'];
      await sync([s1]);
      down.add('fernhill');
      uas['fernhill']!
        ..registers = false
        ..simulateSocketDrop();
      await _pumpMicrotasks();
      dialer.canDialResult = false;
      final placed = service.call('112');
      await Future<void>.delayed(const Duration(milliseconds: 500));
      await placed;
      await _pumpMicrotasks();
      expect(uas['fernhill']!.dialedTargets, isEmpty);
      expect(notices.map((x) => x.kind), [CallNoticeKind.emergencyNotPlaced]);
    });

    // While the server restarts the phone shows as ready, but its socket is
    // down: an emergency number goes as when it is not registered, at once,
    // never waiting for the reconnect (#2311 review B1).
    test('in a server restart a phone hands an emergency number to its dialer at once', () async {
      final s1 = _system('fernhill');
      callers['fernhill'] = _FakeApiCaller()..emergencyNumbers = const ['110', '112'];
      await sync([s1]);
      uas['fernhill']!.simulateServerRestart();
      await _pumpMicrotasks();
      final start = DateTime.now();
      await service.call('112');
      await _pumpMicrotasks();
      expect(DateTime.now().difference(start), lessThan(const Duration(seconds: 2)));
      expect(dialer.openedNumbers, ['112']);
      expect(uas['fernhill']!.dialedTargets, isEmpty);
    });

    // A hang-up, answer or hold that could not reach the server says so, and
    // the call shows what it was before (#2324)
    test('a hang-up that could not reach the server says the other side may still be connected', () async {
      await sync([_system('fernhill')]);
      uas['fernhill']!.onDelivery?.call('out-1', ce.SipDelivery.hangupWaiting);
      await _pumpMicrotasks();
      expect(notices.map((x) => x.kind), [CallNoticeKind.hangupNotSent]);
    });

    test('an answer that could not reach the server ends the call and says it did not go through', () async {
      await sync([_system('fernhill')]);
      final incoming = uas['fernhill']!.simulateIncoming(number: '201', displayName: 'Jonas')
        ..answerError = const ce.SipTransactionException('SIP WebSocket is not open', connectionLost: true);
      await _pumpMicrotasks();
      service.answer();
      await _pumpMicrotasks();
      expect(incoming.answered, isFalse);
      expect(service.current, isNull, reason: 'the call still shows: ${service.current?.phase}');
      expect(notices.map((x) => x.kind), [CallNoticeKind.actionNotSent]);
    });

    for (final phone in [false, true]) {
      test(
        'a failed muted key on the ${phone ? 'phone' : 'app'} keypad gives a warning without repeating it',
        () async {
          await sync([_system('fernhill')]);
          final incoming = uas['fernhill']!.simulateIncoming(number: '201', displayName: 'Jonas');
          await _pumpMicrotasks();
          service.answer();
          await _pumpMicrotasks();
          service.setMuted(true);
          await _pumpMicrotasks();
          if (phone) {
            incoming.dtmfError = const ce.SipTransactionException('Socket closed', connectionLost: true);
            telecom.simulateSystemDtmf(telecom.activeCalls.single.callId, '5');
          } else {
            incoming.dtmfError = const ce.SipTransactionException('INFO rejected', statusCode: 405);
            service.sendTone('5');
          }
          await _pumpMicrotasks();
          expect(incoming.sentDtmfInfo, ['5']);
          expect(notices.map((x) => x.kind), [CallNoticeKind.keyUnconfirmed]);
        },
      );
    }

    test('a resume that could not reach the server stays on hold and says it did not go through', () async {
      await sync([_system('fernhill')]);
      final incoming = uas['fernhill']!.simulateIncoming(number: '201', displayName: 'Jonas');
      await _pumpMicrotasks();
      service.answer();
      await _pumpMicrotasks();
      service.setHeld(true);
      await _pumpMicrotasks();
      expect(service.current?.phase, CallPhase.held);
      incoming.reInviteError = const ce.SipTransactionException('SIP WebSocket is not open', connectionLost: true);
      service.setHeld(false);
      await _pumpMicrotasks();
      expect(service.current?.phase, CallPhase.held);
      expect(notices.map((x) => x.kind), [CallNoticeKind.actionNotSent]);
    });

    test('a hang-up told as waiting, then sent, and one given up each say so', () async {
      await sync([_system('fernhill')]);
      final ua = uas['fernhill']!;
      ua.onDelivery?.call('out-1', ce.SipDelivery.hangupSent);
      ua.onDelivery?.call('out-2', ce.SipDelivery.hangupDropped);
      ua.onDelivery?.call('in-3', ce.SipDelivery.answerUnconfirmed);
      await _pumpMicrotasks();
      expect(notices.map((x) => x.kind), [
        CallNoticeKind.hangupSent,
        CallNoticeKind.hangupDropped,
        CallNoticeKind.actionNotSent,
      ]);
    });

    test('a sign-out gives a waiting hang-up a moment, then says it was given up (review 96 B1)', () async {
      await sync([_system('fernhill')]);
      final ua = uas['fernhill']!..heldHangups = 1;
      final removed = sync([]);
      await Future<void>.delayed(const Duration(milliseconds: 100));
      expect(ua.stopped, isFalse, reason: 'the sign-out did not wait for the hang-up');
      await removed;
      expect(ua.stopped, isTrue);
      expect(notices.map((x) => x.kind), contains(CallNoticeKind.hangupDropped));
    });

    test('a sign-out whose waiting hang-up goes out in time says nothing about it', () async {
      await sync([_system('fernhill')]);
      final ua = uas['fernhill']!..heldHangups = 1;
      final removed = sync([]);
      await Future<void>.delayed(const Duration(milliseconds: 100));
      ua.sendHangups();
      await removed;
      expect(ua.stopped, isTrue);
      expect(notices.map((x) => x.kind), isNot(contains(CallNoticeKind.hangupDropped)));
    });

    // An emergency call that rings while its server restarts: after a few
    // seconds without a socket the person is told it may not have gone out;
    // the notice goes when the socket is back, and the "not placed" one
    // replaces it when the restart ends without one (#2324 review 99)
    Future<void> ringingEmergencyInRestart() async {
      callers['fernhill'] = _FakeApiCaller()..emergencyNumbers = const ['110', '112'];
      await sync([_system('fernhill')]);
      dialer.canDialResult = false;
      await service.call('112');
      await _pumpMicrotasks();
      expect(uas['fernhill']!.dialedTargets, ['112']);
      // What placing it said ("through the phone system") is not this test's
      expect(notices.map((x) => x.kind), [CallNoticeKind.emergencyThroughPhoneSystem]);
      notices.clear();
      uas['fernhill']!.simulateServerRestart();
      await _pumpMicrotasks();
    }

    test('an emergency call the server says nothing to may not have gone out, until it answers (#3219)', () async {
      callers['fernhill'] = _FakeApiCaller()..emergencyNumbers = const ['112'];
      await sync([_system('fernhill')]);
      dialer.canDialResult = false;
      final ua = uas['fernhill']!..answersInvites = false;
      await service.call('203');
      await service.call('112');
      // The answer to the ordinary call dialled just before is no answer to it
      ua.onDelivery?.call(ua.sessions.first.id, ce.SipDelivery.inviteAnswered);
      await _pumpMicrotasks();
      notices.clear();
      await Future<void>.delayed(const Duration(milliseconds: 80));
      expect(notices, isEmpty, reason: 'told before the few seconds were over');
      await Future<void>.delayed(const Duration(milliseconds: 150));
      expect(notices.map((x) => x.kind), [CallNoticeKind.emergencyMayNotBeOut]);
      ua.onDelivery?.call(ua.sessions.last.id, ce.SipDelivery.inviteAnswered);
      await _pumpMicrotasks();
      expect(notices.last.kind, CallNoticeKind.emergencyBack);
      service.hangUp();
      await _pumpMicrotasks();
      notices.clear();

      ua.answersInvites = true;
      await service.call('112');
      await Future<void>.delayed(const Duration(milliseconds: 250));
      expect(notices.map((x) => x.kind), [CallNoticeKind.emergencyThroughPhoneSystem]);
    });

    // While no phone system can place it, an emergency call is on the call
    // screen all the same (#3219)
    group('an emergency call that waits for the connection', () {
      late Future<void> placed;

      Future<_FakeSipUa> dial({String? fromTheCar}) async {
        callers['fernhill'] = _FakeApiCaller()..emergencyNumbers = const ['112'];
        await sync([_system('fernhill')]);
        dialer.canDialResult = false;
        final ua = uas['fernhill']!..simulateServerRestart();
        await _pumpMicrotasks();
        if (fromTheCar != null) {
          telecom.simulateSystemOutgoingCall(callId: fromTheCar, handle: '112');
          placed = Future<void>.value();
        } else {
          placed = service.call('112');
        }
        await _pumpMicrotasks();
        return ua;
      }

      test('is shown at once with the time left, and is the call itself once it is out', () async {
        final ua = await dial();
        final waiting = service.current!;
        expect((waiting.party.number, waiting.phase, waiting.waitsForConnection), ('112', CallPhase.outgoing, true));
        expect(waiting.emergencyWait!.left, const Duration(milliseconds: 300));
        expect(service.emergencyUp, isTrue, reason: 'Quit must not end it');
        expect(service.emergencyUpOn('fernhill'), isTrue, reason: 'Quit stays for it');
        expect(ua.dialedTargets, isEmpty);
        ua.simulateSocketBack();
        await placed;
        await _pumpMicrotasks();
        expect(ua.dialedTargets, ['112']);
        expect(service.current?.party.number, '112');
        expect(service.current?.waitsForConnection, isFalse);
        expect(service.current?.emergencyWait, isNull);
      });

      test('goes with the notice that it was not placed', () async {
        await dial();
        await placed;
        await _pumpMicrotasks();
        expect(service.current, isNull);
        expect(service.emergencyUpOn('fernhill'), isFalse);
        expect(notices.map((x) => x.kind), [CallNoticeKind.emergencyNotPlaced]);
      });

      for (final (how, reason) in const [
        ('hung up here', null),
        ('hung up in the car', tc.TelecomEndReason.localEnded),
        ('refused by the phone', tc.TelecomEndReason.failed),
      ]) {
        final goesOut = reason == tc.TelecomEndReason.failed;
        test('$how, it ${goesOut ? 'goes out all the same' : 'does not go out any more'}', () async {
          final ua = await dial(fromTheCar: 'car-1');
          reason == null ? service.hangUp() : telecom.simulateSystemEnd('car-1', reason: reason);
          await _pumpMicrotasks();
          expect(service.current?.waitsForConnection ?? false, goesOut);
          ua.simulateSocketBack();
          await Future<void>.delayed(const Duration(milliseconds: 50));
          expect(ua.dialedTargets, goesOut ? ['112'] : isEmpty);
          // Ended by the phone, for a cellular call as from the car, the person is told
          final told = notices.map((x) => x.kind).contains(CallNoticeKind.emergencyNotPlaced);
          expect(told, reason == tc.TelecomEndReason.localEnded);
          expect(telecom.activeCalls, isEmpty);
        });
      }

      test('keeps the connection awake for it when the person leaves the app', () async {
        service.pushReachable = (_) => true;
        final ua = await dial();
        service.setScreenShown(false);
        await Future<void>.delayed(const Duration(milliseconds: 120));
        expect(ua.stopped, isFalse);
        ua.simulateSocketBack();
        await placed;
        await _pumpMicrotasks();
        expect(ua.dialedTargets, ['112']);
      });

      test('hung up in the moment the connection is back, it does not go out', () async {
        final ua = await dial();
        ua.simulateSocketBack();
        service.hangUp();
        await placed;
        await _pumpMicrotasks();
        expect(ua.dialedTargets, isEmpty);
        expect(service.current, isNull);
      });

      test('hung up as it is being placed, it ends', () async {
        final ua = await dial();
        // The engine knows no call yet
        media.whileMakingPeerConnection = service.hangUp;
        ua.simulateSocketBack();
        await placed;
        await _pumpMicrotasks();
        expect(ua.sessions.every((s) => s.hungUp), isTrue);
        expect(service.current, isNull);
      });

      test('is a line on the screen of a call that is up', () async {
        callers['fernhill'] = _FakeApiCaller()..emergencyNumbers = const ['112'];
        await sync([_system('fernhill')]);
        await service.call('203');
        await _pumpMicrotasks();
        await uas['fernhill']!.sessions.single.simulateRemoteAnswer();
        await dial();
        expect(service.current?.party.number, '203');
        expect(service.current?.emergencyWait?.number, '112');
        expect(service.current?.waitsForConnection, isFalse);
        // Its Hang up is that call's
        service.hangUp();
        await _pumpMicrotasks();
        expect(uas['fernhill']!.sessions.single.hungUp, isTrue);
        expect(service.current?.waitsForConnection, isTrue);
      });
    });

    test('an emergency call ringing in a restart says after a few seconds that it may not have gone out', () async {
      await ringingEmergencyInRestart();
      await Future<void>.delayed(const Duration(milliseconds: 80));
      expect(notices, isEmpty, reason: 'told before the few seconds were over');
      await Future<void>.delayed(const Duration(milliseconds: 150));
      expect(notices.map((x) => x.kind), [CallNoticeKind.emergencyMayNotBeOut]);
      expect(notices.single.number, '112');
    });

    test('the notice that an emergency call may not have gone out goes when the socket is back', () async {
      await ringingEmergencyInRestart();
      await Future<void>.delayed(const Duration(milliseconds: 250));
      uas['fernhill']!.simulateSocketBack();
      await _pumpMicrotasks();
      expect(notices.map((x) => x.kind), [CallNoticeKind.emergencyMayNotBeOut, CallNoticeKind.emergencyBack]);
    });

    test('the notice that an emergency call may not have gone out goes when the person hangs up', () async {
      await ringingEmergencyInRestart();
      await Future<void>.delayed(const Duration(milliseconds: 250));
      expect(notices.map((x) => x.kind), [CallNoticeKind.emergencyMayNotBeOut]);
      service.hangUp();
      await _pumpMicrotasks(12);
      expect(notices.map((x) => x.kind), [CallNoticeKind.emergencyMayNotBeOut, CallNoticeKind.emergencyBack]);
      uas['fernhill']!.simulateSocketBack();
      await _pumpMicrotasks(12);
      expect(notices, hasLength(2));
    });

    test('a socket back within the few seconds says nothing about the emergency call', () async {
      await ringingEmergencyInRestart();
      uas['fernhill']!.simulateSocketBack();
      await _pumpMicrotasks();
      await Future<void>.delayed(const Duration(milliseconds: 250));
      expect(notices, isEmpty);
    });

    test(
      'an emergency call whose restart ends without a socket says it was not placed after the first notice',
      () async {
        await ringingEmergencyInRestart();
        await Future<void>.delayed(const Duration(milliseconds: 250));
        uas['fernhill']!.sessions.last.simulateRemoteEnd(statusCode: 0, cause: 'connection_error');
        await _pumpMicrotasks();
        uas['fernhill']!.simulateSocketBack();
        await _pumpMicrotasks();
        expect(notices.map((x) => x.kind), [CallNoticeKind.emergencyMayNotBeOut, CallNoticeKind.emergencyNotPlaced]);
      },
    );

    test(
      'an emergency call the phone system lost before it was answered says it was not placed (review 96 B3)',
      () async {
        final s1 = _system('fernhill');
        callers['fernhill'] = _FakeApiCaller()..emergencyNumbers = const ['110', '112'];
        await sync([s1]);
        dialer.canDialResult = false;
        await service.call('112');
        await _pumpMicrotasks();
        expect(uas['fernhill']!.dialedTargets, ['112']);
        uas['fernhill']!.sessions.last.simulateRemoteEnd(statusCode: 0, cause: 'connection_error');
        await _pumpMicrotasks();
        expect(notices.map((x) => x.kind), contains(CallNoticeKind.emergencyNotPlaced));
        expect(notices.where((x) => x.kind == CallNoticeKind.emergencyNotPlaced).single.number, '112');
      },
    );

    test('a hold that could not reach the server goes back to the call and says it did not go through', () async {
      await sync([_system('fernhill')]);
      final incoming = uas['fernhill']!.simulateIncoming(number: '201', displayName: 'Jonas');
      await _pumpMicrotasks();
      service.answer();
      await _pumpMicrotasks();
      expect(service.current?.phase, CallPhase.active);
      incoming.reInviteError = const ce.SipTransactionException('re-INVITE rejected', statusCode: 488);
      service.setHeld(true);
      await _pumpMicrotasks();
      expect(service.current?.phase, CallPhase.active);
      expect(notices, isEmpty, reason: 'a refusal from the server is no lost connection');
      incoming.reInviteError = const ce.SipTransactionException('SIP WebSocket is not open', connectionLost: true);
      service.setHeld(true);
      await _pumpMicrotasks();
      expect(service.current?.phase, CallPhase.active);
      expect(notices.map((x) => x.kind), [CallNoticeKind.actionNotSent]);
    });

    for (final where in ['in the app', 'on a computer', "on the phone's call screen"]) {
      final onPhone = where.startsWith('on the phone');
      for (final ignored in [false, true]) {
        test('an emergency number dialled $where during a call of '
            'another phone system goes out at once, its hold ${ignored ? 'never answered' : 'refused'}', () async {
          callers['fernhill'] = _FakeApiCaller()
            ..deviceId = 'dev-1'
            ..emergencyNumbers = const ['112'];
          callers['branch'] = _FakeApiCaller()..deviceId = 'dev-2';
          await sync([
            _system('fernhill', host: 'pbx1.fernhill.example', ext: '200'),
            _system('branch', host: 'pbx2.fernhill.example', ext: '300'),
          ], activeId: 'fernhill');
          final first = uas['branch']!.simulateIncoming(number: '305', displayName: 'Branch Reception');
          await _pumpMicrotasks();
          service.answer();
          await _pumpMicrotasks();
          expect(service.current?.phase, CallPhase.active);
          first
            ..ignoresReInvites = ignored
            ..reInviteError = const ce.SipTransactionException('re-INVITE rejected', statusCode: 488);
          final id = telecom.activeCalls.single.callId;

          dialer.canDialResult = false;
          telecom.holdsOthers = where != 'on a computer';
          if (onPhone) {
            telecom
              ..simulateSystemHold(id, held: true)
              ..simulateSystemOutgoingCall(callId: 'car-112', handle: '112');
          } else {
            unawaited(service.call('112'));
          }
          await _pumpMicrotasks(12);
          expect(uas['fernhill']!.dialedTargets, ['112']);
          await uas['fernhill']!.sessions.last.simulateRemoteAnswer();
          await _pumpMicrotasks(12);
          expect(service.current?.party.number, '112');
          expect(service.current?.phase, CallPhase.active);
          expect(service.current?.onHoldCall?.number, '305');
          expect(media.peerConnections.map((pc) => pc.microphone != null), [false, true]);
          if (onPhone) expect(telecom.calls[id]?.state, tc.FakeCallState.held);
        });
      }
    }

    test('an emergency number goes out at once during a call whose hold is never answered', () async {
      callers['fernhill'] = _FakeApiCaller()..emergencyNumbers = const ['112'];
      await sync([_system('fernhill')]);
      await service.call('201');
      await _pumpMicrotasks();
      final first = uas['fernhill']!.sessions.last;
      await first.simulateRemoteAnswer();
      await _pumpMicrotasks();
      first.ignoresReInvites = true;
      dialer.canDialResult = false;
      unawaited(service.call('112'));
      await _pumpMicrotasks(12);
      expect(uas['fernhill']!.dialedTargets, ['201', '112']);
      await uas['fernhill']!.sessions.last.simulateRemoteAnswer();
      await _pumpMicrotasks();
      expect(service.current?.party.number, '112');
      expect(service.current?.onHoldCall?.number, '201');
      expect(media.peerConnections.map((pc) => pc.microphone != null), [false, true]);
    });

    for (final number in ['112', '203']) {
      test('$number dialled while a first dial still rings is the call on the screen and the one End ends', () async {
        callers['fernhill'] = _FakeApiCaller()..emergencyNumbers = const ['112'];
        await sync([_system('fernhill')]);
        await service.call('201');
        await _pumpMicrotasks();
        final first = uas['fernhill']!.sessions.last;
        dialer.canDialResult = false;
        unawaited(service.call(number));
        await _pumpMicrotasks(12);
        expect(uas['fernhill']!.dialedTargets, ['201', number]);
        expect(service.current?.party.number, number);
        final second = uas['fernhill']!.sessions.last;
        await second.simulateRemoteAnswer();
        await _pumpMicrotasks();
        expect(service.current?.party.number, number);
        expect(service.current?.phase, CallPhase.active);
        service.hangUp();
        await _pumpMicrotasks();
        expect(second.hungUp, isTrue);
        expect(first.hungUp, isFalse);
        expect(service.current?.party.number, '201');
      });
    }

    for (final fails in [false, true]) {
      test('a call placed on another phone system holds the conversation'
          '${fails ? ' only when it goes out' : ''}', () async {
        callers['fernhill'] = _FakeApiCaller()..deviceId = 'dev-1';
        callers['branch'] = _FakeApiCaller()..deviceId = 'dev-2';
        await sync([
          _system('fernhill', host: 'pbx1.fernhill.example', ext: '200'),
          _system('branch', host: 'pbx2.fernhill.example', ext: '300'),
        ], activeId: 'branch');
        // On a computer nothing but the app holds a call
        telecom.holdsOthers = false;
        final first = uas['fernhill']!.simulateIncoming(number: '201', displayName: 'Jonas');
        await _pumpMicrotasks();
        service.answer();
        await _pumpMicrotasks();
        final pc = media.peerConnections.single;

        uas['branch']!.throwOnInvite = fails;
        await service.call('305');
        await _pumpMicrotasks();
        if (fails) {
          expect(service.current?.party.number, '201');
          expect(service.current?.phase, CallPhase.active);
          expect((pc.microphone != null, pc.remoteAudioEnabled), (true, true));
          return;
        }
        expect((pc.microphone != null, pc.remoteAudioEnabled), (false, false));
        final second = uas['branch']!.sessions.last;
        await second.simulateRemoteAnswer();
        await _pumpMicrotasks();
        expect(service.current?.party.number, '305');
        expect(service.current?.onHoldCall?.number, '201');
        expect(media.peerConnections.map((pc) => pc.microphone != null), [false, true]);
        service.hangUp();
        await _pumpMicrotasks();
        expect((first.hungUp, second.hungUp), (false, true));
      });
    }

    group('two phone systems on a computer', () {
      setUp(() async {
        callers['fernhill'] = _FakeApiCaller()..deviceId = 'dev-1';
        callers['branch'] = _FakeApiCaller()..deviceId = 'dev-2';
        telecom.holdsOthers = false;
      });
      Future<void> active(String id) => sync([
        _system('fernhill', host: 'pbx1.fernhill.example', ext: '200'),
        _system('branch', host: 'pbx2.fernhill.example', ext: '300'),
      ], activeId: id);

      test('a call answered while one on the other is being set up keeps the microphone', () async {
        await active('branch');
        final setUp = media.holdNextPeerConnection = Completer<void>();
        final placed = service.call('305');
        await _pumpMicrotasks();
        uas['fernhill']!.simulateIncoming(number: '201', displayName: 'Jonas');
        await _pumpMicrotasks();
        service.answer();
        await _pumpMicrotasks();
        final pc = media.peerConnections.single;
        setUp.complete();
        await placed;
        await _pumpMicrotasks();
        expect(uas['branch']!.dialedTargets, ['305']);
        await uas['branch']!.sessions.last.simulateRemoteAnswer();
        await _pumpMicrotasks();
        expect(service.current?.party.number, '201');
        expect(service.current?.onHoldCall?.number, '305');
        expect((pc.microphone != null, pc.remoteAudioEnabled), (true, true));
        expect(media.peerConnections.last.microphone, isNull);
      });

      test('a call that reconnects goes aside for one placed on the other', () async {
        await active('branch');
        uas['fernhill']!.simulateIncoming(number: '201', displayName: 'Jonas');
        await _pumpMicrotasks();
        service.answer();
        await _pumpMicrotasks();
        uas['fernhill']!.simulateSocketDrop();
        await _pumpMicrotasks();
        await service.call('305');
        await _pumpMicrotasks();
        final pc = media.peerConnections.first;
        expect((pc.microphone != null, pc.remoteAudioEnabled), (false, false));
      });

      for (final (what, back) in [('is busy', true), ('is given up', true), ('was answered', false)]) {
        test(
          'the conversation ${back ? 'goes on' : 'stays on hold'} when the call placed on the other $what',
          () async {
            await active('branch');
            uas['fernhill']!.simulateIncoming(number: '201', displayName: 'Jonas');
            await _pumpMicrotasks();
            service.answer();
            await _pumpMicrotasks();
            final pc = media.peerConnections.single;
            await service.call('305');
            await _pumpMicrotasks();
            expect((pc.microphone != null, pc.remoteAudioEnabled), (false, false));
            final second = uas['branch']!.sessions.last;
            if (what == 'is busy') {
              second.simulateRemoteEnd(statusCode: 486);
            } else {
              if (what == 'was answered') await second.simulateRemoteAnswer();
              await _pumpMicrotasks();
              service.hangUp();
            }
            await _pumpMicrotasks(12);
            expect(service.current?.party.number, '201');
            expect((pc.microphone != null, pc.remoteAudioEnabled), (back, back));
            expect(service.current?.phase, back ? CallPhase.active : CallPhase.held);
          },
        );
      }

      // A held call goes on by itself only when the person is in no other call
      (bool, bool) sound(_FakePeerConnection pc) => (pc.microphone != null, pc.remoteAudioEnabled);
      const on = (true, true), off = (false, false);

      Future<_FakePeerConnection> talk(String id, String number) async {
        uas[id]!.simulateIncoming(number: number, displayName: number);
        await _pumpMicrotasks();
        service.answer();
        await _pumpMicrotasks(12);
        return media.peerConnections.last;
      }

      /// Talks to 201 on fernhill and dials 202 there, which the engine has not placed yet. Completing the
      /// answer lets it fail.
      Future<(_FakePeerConnection, Completer<void>, Future<void>)> dialThatWillFail() async {
        await active('fernhill');
        final first = await talk('fernhill', '201');
        final setUp = media.holdNextPeerConnection = Completer<void>();
        uas['fernhill']!.throwOnInvite = true;
        final dial = service.call('202');
        await _pumpMicrotasks();
        return (first, setUp, dial);
      }

      test('a held call stays on hold when the dial beside it fails while the person talks on the other', () async {
        final (first, setUp, dial) = await dialThatWillFail();
        final other = await talk('branch', '301');
        expect(sound(other), on);
        setUp.complete();
        await dial;
        await _pumpMicrotasks(12);
        expect((sound(first), sound(other)), (off, on));
        expect(service.current?.party.number, '301');

        // The other one over, it still waits for the person: that was the last call they were in
        uas['branch']!.sessions.last.simulateRemoteEnd();
        await _pumpMicrotasks(12);
        expect(sound(first), off);
        service.setHeld(false);
        await _pumpMicrotasks(12);
        expect(sound(first), on);
      });

      for (final answerFirst in [true, false]) {
        test('only one call has the microphone when the dial fails as the other one is answered '
            '(${answerFirst ? 'answered' : 'failed'} first)', () async {
          final (first, setUp, dial) = await dialThatWillFail();
          uas['branch']!.simulateIncoming(number: '301', displayName: 'Clara');
          await _pumpMicrotasks();
          if (answerFirst) service.answer();
          setUp.complete();
          if (!answerFirst) service.answer();
          await dial;
          await _pumpMicrotasks(20);
          expect((sound(first), sound(media.peerConnections.last)), (off, on));
        });
      }

      test('a held call stays on hold when the call after the dial was over before it failed', () async {
        final (first, setUp, dial) = await dialThatWillFail();
        await talk('branch', '301');
        uas['branch']!.sessions.last.simulateRemoteEnd();
        await _pumpMicrotasks(12);
        setUp.complete();
        await dial;
        await _pumpMicrotasks(12);
        expect(sound(first), off);
      });

      test('a held call stays on hold beside an emergency call, which goes on', () async {
        dialer.canDialResult = false;
        final (first, setUp, dial) = await dialThatWillFail();
        await active('branch');
        await service.call('112');
        await _pumpMicrotasks(12);
        await uas['branch']!.sessions.last.simulateRemoteAnswer();
        await _pumpMicrotasks(12);
        final emergency = media.peerConnections.last;
        setUp.complete();
        await dial;
        await _pumpMicrotasks(12);
        expect((sound(first), sound(emergency)), (off, on));
        expect(service.current?.party.number, '112');
      });

      test('a held call stays on hold when the dial is busy while another one is being placed', () async {
        await active('fernhill');
        final first = await talk('fernhill', '201');
        await service.call('202');
        await _pumpMicrotasks();
        final busy = uas['fernhill']!.sessions.last;
        await active('branch');
        final setUp = media.holdNextPeerConnection = Completer<void>();
        final next = service.call('305');
        await _pumpMicrotasks();
        busy.simulateRemoteEnd(statusCode: 486);
        await _pumpMicrotasks(12);
        expect(sound(first), off);
        setUp.complete();
        await next;
        await _pumpMicrotasks(12);
        await uas['branch']!.sessions.last.simulateRemoteAnswer();
        await _pumpMicrotasks(12);
        expect((sound(first), sound(media.peerConnections.last)), (off, on));
      });

      test('with three phone systems never two calls have the microphone after a dial nobody took', () async {
        callers['harbour'] = _FakeApiCaller()..deviceId = 'dev-3';
        Future<void> three(String id) => sync([
          _system('fernhill', host: 'pbx1.fernhill.example', ext: '200'),
          _system('branch', host: 'pbx2.fernhill.example', ext: '300'),
          _system('harbour', host: 'pbx3.fernhill.example', ext: '400'),
        ], activeId: id);
        await three('fernhill');
        await service.call('201');
        await _pumpMicrotasks();
        final rings = uas['fernhill']!.sessions.last;
        final pcRings = media.peerConnections.last;
        final talks = await talk('branch', '301');
        await three('harbour');
        await service.call('401');
        await _pumpMicrotasks();
        uas['harbour']!.sessions.last.simulateRemoteEnd(statusCode: 486);
        await _pumpMicrotasks(12);
        await rings.simulateRemoteAnswer();
        await _pumpMicrotasks(12);
        expect([talks, pcRings].where((pc) => pc.microphone != null), hasLength(1));
      });

      test('of two calls that ring out on two phone systems, both left for a third, the last one goes on', () async {
        callers['harbour'] = _FakeApiCaller()..deviceId = 'dev-3';
        Future<void> dial(String id, String number) async {
          await sync([
            _system('fernhill', host: 'pbx1.fernhill.example', ext: '200'),
            _system('branch', host: 'pbx2.fernhill.example', ext: '300'),
            _system('harbour', host: 'pbx3.fernhill.example', ext: '400'),
          ], activeId: id);
          await service.call(number);
          await _pumpMicrotasks();
        }

        for (final order in [
          ['fernhill', 'branch'],
          ['branch', 'fernhill'],
        ]) {
          final before = media.peerConnections.length;
          for (final id in [...order, 'harbour']) {
            await dial(id, '201');
          }
          uas['harbour']!.sessions.last.simulateRemoteEnd(statusCode: 486);
          await _pumpMicrotasks(12);
          for (final id in order) {
            await uas[id]!.sessions.last.simulateRemoteAnswer();
            await _pumpMicrotasks(12);
          }
          final [first, last, _] = media.peerConnections.skip(before).toList();
          expect((sound(first), sound(last)), (off, on), reason: '$order');
          for (final id in order) {
            uas[id]!.sessions.last.simulateRemoteEnd();
            await _pumpMicrotasks(12);
          }
        }
      });

      for (final sameSystem in [true, false]) {
        test('the conversation stays on hold when the dial on ${sameSystem ? 'its' : 'another'} system is busy '
            'while an answer waits for the microphone', () async {
          await active('fernhill');
          final first = await talk('fernhill', '201');
          final id = sameSystem ? 'fernhill' : 'branch';
          await active(id);
          await service.call('305');
          await _pumpMicrotasks();
          final busy = uas[id]!.sessions.last;
          expect(sound(first), off);
          final allowed = Completer<bool>();
          permissions.microphone = PermissionState.notDetermined;
          service.onRequestPermission = (_) => allowed.future;
          uas['branch']!.simulateIncoming(number: '301', displayName: 'Clara');
          await _pumpMicrotasks();
          service.answer();
          await _pumpMicrotasks();
          busy.simulateRemoteEnd(statusCode: 486);
          await _pumpMicrotasks(12);
          expect(sound(first), off);
          allowed.complete(true);
          await _pumpMicrotasks(12);
          expect((sound(first), sound(media.peerConnections.last)), (off, on));
        });
      }

      for (final slowFirst in [true, false]) {
        test('of two calls answered at almost the same moment only the one answered last has the microphone '
            '(${slowFirst ? 'the first waits for the microphone' : 'at any step of the first answer'})', () async {
          await active('fernhill');
          for (var steps = 0; steps < (slowFirst ? 1 : 40); steps++) {
            uas['fernhill']!.simulateIncoming(number: '201', displayName: 'Jonas');
            await _pumpMicrotasks(12);
            uas['branch']!.simulateIncoming(number: '301', displayName: 'Clara');
            await _pumpMicrotasks(12);
            final second = telecom.activeCalls.last.callId;
            final before = media.peerConnections.length;
            final allowed = Completer<bool>();
            if (slowFirst) {
              permissions.microphone = PermissionState.notDetermined;
              service.onRequestPermission = (_) => allowed.future;
            }
            expect(service.current?.party.number, '201');
            service.answer();
            await _pumpMicrotasks(steps);
            permissions.microphone = PermissionState.granted;
            telecom.simulateSystemAnswer(second);
            await _pumpMicrotasks(20);
            allowed.complete(true);
            await _pumpMicrotasks(20);
            final pcs = media.peerConnections.skip(before).toList();
            expect(service.current?.party.number, '301', reason: 'after $steps steps');
            expect(pcs.where((pc) => sound(pc) == on), hasLength(1), reason: 'after $steps steps');
            expect(pcs.where((pc) => sound(pc) == off), hasLength(1), reason: 'after $steps steps');
            for (final id in ['fernhill', 'branch']) {
              uas[id]!.sessions.last.simulateRemoteEnd();
            }
            await _pumpMicrotasks(12);
          }
        });
      }

      test('Resume on the phone\'s call screen puts the calls of the other phone system on hold', () async {
        await active('fernhill');
        final first = await talk('fernhill', '201');
        final firstId = telecom.activeCalls.single.callId;
        final second = await talk('branch', '301');
        expect((sound(first), sound(second)), (off, on));
        telecom.simulateSystemHold(firstId, held: false);
        await _pumpMicrotasks(12);
        expect((sound(first), sound(second)), (on, off));
      });

      test(
        'Resume in the app while a call of the other phone system is answered: only one has the microphone',
        () async {
          await active('fernhill');
          final first = await talk('fernhill', '201');
          service.setHeld(true);
          await _pumpMicrotasks(12);
          for (var steps = 0; steps < 40; steps++) {
            uas['branch']!.simulateIncoming(number: '301', displayName: 'Clara');
            await _pumpMicrotasks(12);
            final before = media.peerConnections.length;
            telecom.simulateSystemAnswer(telecom.activeCalls.last.callId);
            await _pumpMicrotasks(steps);
            service.setHeld(false);
            await _pumpMicrotasks(30);
            final all = [first, ...media.peerConnections.skip(before)];
            expect(all.where((pc) => pc.microphone != null), hasLength(1), reason: 'after $steps steps');
            uas['branch']!.sessions.last.simulateRemoteEnd();
            await _pumpMicrotasks(12);
            if (sound(first) == on) {
              service.setHeld(true);
              await _pumpMicrotasks(12);
            }
          }
        },
      );

      test('the conversation stays on hold while a call answered on the lock screen has not come yet', () async {
        await active('fernhill');
        final first = await talk('fernhill', '201');
        const push = 'push-1';
        await telecom.reportIncomingCall(
          const tc.IncomingCallRequest(callId: push, handle: 'NeoPBX', displayName: 'NeoPBX', serverId: 'srv-fernhill'),
        );
        service.trackPushCall(systemId: 'fernhill', provisionalTelecomId: push);
        await active('branch');
        await service.call('305');
        await _pumpMicrotasks();
        expect(sound(first), off);
        telecom.simulateSystemAnswer(push);
        await _pumpMicrotasks();
        uas['branch']!.sessions.last.simulateRemoteEnd(statusCode: 486);
        await _pumpMicrotasks(12);
        expect(sound(first), off);
      });

      test('the conversation stays on hold while a call is taken over from another device', () async {
        await active('fernhill');
        final first = await talk('fernhill', '201');
        await active('branch');
        await service.call('305');
        await _pumpMicrotasks();
        await service.takeElsewhereCall(
          const ElsewhereCall(id: 'call-9', systemId: 'fernhill', deviceName: 'Desk phone', remoteName: 'Mira Novak'),
        );
        uas['branch']!.sessions.last.simulateRemoteEnd(statusCode: 486);
        await _pumpMicrotasks(12);
        expect(sound(first), off);
      });

      for (final sameSystem in [true, false]) {
        test(
          'a dial that came back from one on ${sameSystem ? 'its own' : 'a third'} system and is not taken gives way '
          'to the one before it',
          () async {
            callers['harbour'] = _FakeApiCaller()..deviceId = 'dev-3';
            Future<void> dial(String id, String number) async {
              await sync([
                _system('fernhill', host: 'pbx1.fernhill.example', ext: '200'),
                _system('branch', host: 'pbx2.fernhill.example', ext: '300'),
                _system('harbour', host: 'pbx3.fernhill.example', ext: '400'),
              ], activeId: id);
              await service.call(number);
              await _pumpMicrotasks();
            }

            final third = sameSystem ? 'branch' : 'harbour';
            await dial('fernhill', '201');
            final first = media.peerConnections.single;
            await dial('branch', '301');
            final second = uas['branch']!.sessions.single;
            await dial(third, '302');
            uas[third]!.sessions.last.simulateRemoteEnd(statusCode: 486);
            await _pumpMicrotasks(12);
            expect(first.remoteAudioEnabled, isFalse);
            second.simulateRemoteEnd(statusCode: 486);
            await _pumpMicrotasks(12);
            await uas['fernhill']!.sessions.single.simulateRemoteAnswer();
            await _pumpMicrotasks(12);
            expect(sound(first), on);
          },
        );
      }

      group('beside an emergency call', () {
        late _FakePeerConnection emergency;
        bool asks() => service.current?.asksBesideEmergency ?? false;

        Future<void> reply({required bool take}) async {
          expect(asks(), isTrue);
          service.answerBesideEmergency(take: take);
          await _pumpMicrotasks(20);
        }

        /// The server's own list says of the call [id] whether it [mayBe] the emergency service calling back.
        void lists(String system, String id, {bool mayBe = false}) => callers[system]!.ownCalls = [
          {...ownCall(id: id, number: '301'), 'may_be_callback': mayBe, 'outlives_session': mayBe},
        ];

        /// An emergency call on fernhill, after a call from 301 on [other] when it [talked] before.
        Future<_FakePeerConnection?> emergencyBeside(String other, {bool talked = false}) async {
          dialer.canDialResult = false;
          await active('fernhill');
          final before = talked ? await talk(other, '301') : null;
          await service.call('112');
          await _pumpMicrotasks(12);
          await uas['fernhill']!.sessions.last.simulateRemoteAnswer();
          await _pumpMicrotasks(12);
          emergency = media.peerConnections.last;
          expect(sound(emergency), on);
          if (before != null) expect(sound(before), off);
          return before;
        }

        for (final other in ['fernhill', 'branch']) {
          for (final yes in [true, false]) {
            final where = other == 'fernhill' ? 'the same' : 'another';
            final then = yes ? 'has the microphone too after the yes' : 'stays as it is';
            test('a call that rings on $where system $then', () async {
              await emergencyBeside(other);
              final call = uas[other]!.simulateIncoming(number: '301', displayName: 'Clara');
              await _pumpMicrotasks();
              service.holdAndAnswer();
              await _pumpMicrotasks(12);
              expect((call.answered, sound(emergency)), (false, on));
              expect(service.current?.party.number, '112');
              await reply(take: yes);
              expect((call.answered, call.lastRejectStatus), (yes, null));
              expect(sound(emergency), on);
              if (yes) expect(sound(media.peerConnections.last), on);
              expect(service.current?.party.number, '112');
              expect(service.current?.otherTalks, yes);
            });

            test('a held call on $where system $then', () async {
              final held = await emergencyBeside(other, talked: true);
              service.swap();
              await _pumpMicrotasks(12);
              expect((sound(held!), sound(emergency)), (off, on));
              await reply(take: yes);
              expect((sound(held), sound(emergency)), (yes ? on : off, on));
              if (!yes) return;
              // And back on hold, and again, which needs no question
              for (final talks in [off, on, off]) {
                service.swap();
                await _pumpMicrotasks(12);
                expect((asks(), sound(held), sound(emergency)), (false, talks, on));
              }
            });

            test(
              'a number dialled on $where system ${yes ? 'goes out after the yes, and both are heard' : 'does not go out'}',
              () async {
                await emergencyBeside(other);
                await active(other);
                final dialled = uas[other]!.dialedTargets.length;
                unawaited(service.call('305'));
                await _pumpMicrotasks(12);
                expect(uas[other]!.dialedTargets, hasLength(dialled));
                await reply(take: yes);
                expect(uas[other]!.dialedTargets.skip(dialled), yes ? ['305'] : isEmpty);
                if (yes) {
                  await uas[other]!.sessions.last.simulateRemoteAnswer();
                  await _pumpMicrotasks(12);
                  expect(sound(media.peerConnections.last), on);
                }
                expect(sound(emergency), on);
              },
            );
          }
        }

        test('an emergency call that still rings makes it ask too', () async {
          dialer.canDialResult = false;
          await active('fernhill');
          final held = await talk('branch', '301');
          await service.call('112');
          await _pumpMicrotasks(12);
          final call = uas['branch']!.simulateIncoming(number: '302', displayName: 'Mira');
          await _pumpMicrotasks();
          for (final turn in [service.holdAndAnswer, service.swap, () => unawaited(service.call('305'))]) {
            turn();
            await _pumpMicrotasks(12);
            await reply(take: false);
          }
          expect((call.answered, sound(held)), (false, off));
          expect(uas['fernhill']!.dialedTargets, ['112']);
        });

        test('a call back from the service is a call like any other', () async {
          await emergencyBeside('branch');
          callers['branch']!.ownCalls = [
            {...ownCall(id: 'back-1', number: '030'), 'may_be_callback': true, 'outlives_session': true},
          ];
          final back = uas['branch']!.simulateIncoming(number: '030', serverCallId: 'back-1');
          await _pumpMicrotasks();
          service.handleLiveMessage('branch', LiveMessage('call.updated', now, const {'type': 'call.updated'}));
          await Future<void>.delayed(const Duration(milliseconds: 20));
          service.holdAndAnswer();
          await _pumpMicrotasks(20);
          expect(back.answered, isFalse);
          await reply(take: true);
          expect((back.answered, sound(emergency)), (true, on));
        });

        test('the same call comes back without a question, another call and a new emergency call ask again', () async {
          final held = (await emergencyBeside('fernhill', talked: true))!;
          // From the phone's call screen, too
          final id = telecom.calls.entries.firstWhere((c) => c.value.displayName == '301').key;
          telecom.simulateSystemHold(id, held: false);
          await _pumpMicrotasks(12);
          await reply(take: true);
          expect(sound(held), on);
          telecom
            ..simulateSystemHold(id, held: true)
            ..simulateSystemHold(id, held: false);
          await _pumpMicrotasks(20);
          expect((asks(), sound(held)), (false, on));

          final other = uas['branch']!.simulateIncoming(number: '302', displayName: 'Mira');
          await _pumpMicrotasks();
          service.holdAndAnswer();
          await _pumpMicrotasks(12);
          expect((asks(), other.answered), (true, false));
          await reply(take: false);
          other.simulateRemoteEnd();
          await _pumpMicrotasks(12);

          // The next emergency call is another one, and the same call waits for it
          uas['fernhill']!.sessions.last.simulateRemoteEnd();
          await _pumpMicrotasks(12);
          await service.call('112');
          await _pumpMicrotasks(12);
          await uas['fernhill']!.sessions.last.simulateRemoteAnswer();
          await _pumpMicrotasks(12);
          expect(sound(held), off);
          service.swap();
          await _pumpMicrotasks(12);
          expect((asks(), sound(held)), (true, off));
        });

        test('a held call asks while an emergency call is being placed', () async {
          dialer.canDialResult = false;
          await active('fernhill');
          final held = await talk('fernhill', '301');
          service.setHeld(true);
          await _pumpMicrotasks(12);
          expect(sound(held), off);
          final placing = media.holdNextPeerConnection = Completer<void>();
          final placed = service.call('112');
          await _pumpMicrotasks(12);
          service.setHeld(false);
          await _pumpMicrotasks(12);
          expect((asks(), sound(held)), (true, off));
          placing.complete();
          await placed;
          await uas['fernhill']!.sessions.last.simulateRemoteAnswer();
          await _pumpMicrotasks(12);
          await reply(take: false);
          expect((sound(held), sound(media.peerConnections.last)), (off, on));
        });

        for (final answered in [true, false]) {
          test(
            'another emergency number ${answered ? 'asks once the first one is answered' : 'goes out at once '
                      'while the first one rings'}, and neither goes on hold',
            () async {
              dialer.canDialResult = false;
              await active('fernhill');
              await service.call('112');
              await _pumpMicrotasks(12);
              final first = media.peerConnections.single;
              if (answered) await uas['fernhill']!.sessions.last.simulateRemoteAnswer();
              await _pumpMicrotasks(12);
              unawaited(service.call('110'));
              await _pumpMicrotasks(12);
              expect(asks(), answered);
              expect(uas['fernhill']!.dialedTargets, answered ? ['112'] : ['112', '110']);
              if (answered) await reply(take: true);
              await _pumpMicrotasks(20);
              for (final session in uas['fernhill']!.sessions) {
                if (!answered || session != uas['fernhill']!.sessions.first) await session.simulateRemoteAnswer();
                await _pumpMicrotasks(12);
              }
              expect(uas['fernhill']!.dialedTargets, ['112', '110']);
              expect([first, media.peerConnections.last].map(sound), everyElement(on));
            },
          );
        }

        for (final what in ['the emergency call', 'the caller']) {
          test(
            'the question goes when $what is gone, and ${what == 'the caller' ? 'nothing happens' : 'the call the '
                      'person answered is answered'}',
            () async {
              await emergencyBeside('branch');
              final call = uas['branch']!.simulateIncoming(number: '301', displayName: 'Clara');
              await _pumpMicrotasks();
              service.holdAndAnswer();
              await _pumpMicrotasks(12);
              expect((asks(), call.answered), (true, false));
              (what == 'the caller' ? call : uas['fernhill']!.sessions.last).simulateRemoteEnd();
              await _pumpMicrotasks(12);
              expect((asks(), call.answered), (false, what != 'the caller'));
              // A yes that comes too late does nothing
              service.answerBesideEmergency(take: true);
              await _pumpMicrotasks(12);
              expect(call.answered, what != 'the caller');
            },
          );
        }

        for (final yes in [true, false]) {
          test("answered on the phone's call screen it ${yes ? 'is heard after the yes' : 'goes to the mailbox'}, "
              'and the emergency call goes on', () async {
            telecom.holdsOthers = true;
            await emergencyBeside('branch');
            final id = telecom.activeCalls.single.callId;
            lists('branch', 'call-1');
            final call = uas['branch']!.simulateIncoming(number: '301', displayName: 'Clara', serverCallId: 'call-1');
            await _pumpMicrotasks();
            telecom.simulateSystemAnswer(telecom.activeCalls.last.callId);
            await _pumpMicrotasks(12);
            expect((call.answered, sound(emergency)), (false, on));
            await reply(take: yes);
            expect((call.answered, call.lastRejectStatus), yes ? (true, null) : (false, 480));
            expect(sound(emergency), on);
            if (yes) call.simulateRemoteEnd();
            await _pumpMicrotasks(12);
            expect(telecom.calls[id]?.state, tc.FakeCallState.active, reason: 'or the phone gives it no sound');
          });
        }

        for (final yes in [true, false]) {
          test(
            "Resume of a held one on the phone's call screen ${yes ? 'waits for the yes' : 'is taken back'}",
            () async {
              telecom.holdsOthers = true;
              final held = await emergencyBeside('branch', talked: true);
              final id = telecom.calls.entries.firstWhere((c) => c.value.displayName == '301').key;
              telecom.simulateSystemHold(id, held: false);
              await _pumpMicrotasks(12);
              expect((sound(held!), sound(emergency)), (off, on));
              await reply(take: yes);
              expect((sound(held), sound(emergency)), (yes ? on : off, on));
              if (!yes) expect(telecom.calls[id]?.state, tc.FakeCallState.held);
            },
          );
        }

        test('a call taken over from another device asks once', () async {
          await emergencyBeside('branch');
          const there = ElsewhereCall(id: 'call-9', systemId: 'branch', deviceName: 'Desk phone', remoteName: 'Mira');
          bool taken() => callers['branch']!.requests.any((r) => r.path == '/api/me/calls/call-9/take');
          unawaited(service.takeElsewhereCall(there));
          await _pumpMicrotasks(12);
          expect(taken(), isFalse);
          await reply(take: true);
          expect(taken(), isTrue);
          final call = uas['branch']!.simulateIncoming(number: '300', takeCallId: 'call-9');
          await _pumpMicrotasks(20);
          expect((call.answered, asks()), (true, false));
        });

        for (final known in [true, false]) {
          test(
            "a call back answered on the phone's call screen rings on when the person stays, "
            "${known ? 'and is answered once the emergency call is over' : 'also before the server says that it is one'}",
            () async {
              await emergencyBeside('branch');
              if (known) lists('branch', 'back-1', mayBe: true);
              final back = uas['branch']!.simulateIncoming(number: '030', serverCallId: 'back-1');
              await _pumpMicrotasks();
              final id = telecom.activeCalls.last.callId;
              telecom.simulateSystemAnswer(id);
              await _pumpMicrotasks(12);
              await reply(take: false);
              expect((back.answered, back.lastRejectStatus), (false, null));
              if (!known) return;
              telecom.simulateSystemAnswer(id);
              await _pumpMicrotasks(12);
              expect(asks(), isTrue);
              uas['fernhill']!.sessions.last.simulateRemoteEnd();
              await _pumpMicrotasks(20);
              expect((back.answered, back.lastRejectStatus, asks()), (true, null, false));
            },
          );
        }

        test('Answer pressed again in the app shares the question that is open for the same call', () async {
          await emergencyBeside('branch');
          lists('branch', 'call-1');
          final call = uas['branch']!.simulateIncoming(number: '301', displayName: 'Clara', serverCallId: 'call-1');
          await _pumpMicrotasks();
          telecom.simulateSystemAnswer(telecom.activeCalls.last.callId);
          await _pumpMicrotasks(12);
          service.holdAndAnswer();
          await _pumpMicrotasks(12);
          await reply(take: false);
          // Answered on the phone's call screen, where it no longer rings: it goes on as unavailable
          expect((asks(), call.answered, call.lastRejectStatus), (false, false, 480));
        });

        test('with call waiting off a call beside an emergency call is not sent away as busy', () async {
          await service.applySettings(const CallSettings(callWaiting: false));
          await emergencyBeside('branch');
          final back = uas['branch']!.simulateIncoming(number: '030', serverCallId: 'back-1');
          await _pumpMicrotasks(12);
          expect(back.lastRejectStatus, isNull);
          expect(service.current?.waiting?.number, '030');
        });

        test('another emergency number takes the place of an open question, and keeps it', () async {
          await emergencyBeside('branch', talked: true);
          final call = uas['branch']!.simulateIncoming(number: '302', displayName: 'Mira');
          await _pumpMicrotasks();
          service.holdAndAnswer();
          await _pumpMicrotasks(12);
          unawaited(service.call('110'));
          await _pumpMicrotasks(12);
          // Turning to yet another call waits behind it
          service.swap();
          await _pumpMicrotasks(12);
          await reply(take: true);
          expect(uas['fernhill']!.dialedTargets, ['112', '110']);
          expect((call.answered, call.lastRejectStatus), (false, null));
          await reply(take: false);
          expect(asks(), isFalse);
        });

        for (final (what, after, goes) in [
          ('a dialled number', const Duration(seconds: 59), true),
          ('a dialled number', const Duration(minutes: 1), false),
          ('Resume', const Duration(seconds: 59), true),
          ('Resume', const Duration(minutes: 1), false),
          ('an emergency number', const Duration(minutes: 5), true),
          ('an answered call', const Duration(minutes: 5), true),
        ]) {
          test('the emergency call ends ${after.inSeconds} s after the question about $what: '
              '${goes ? 'it goes on' : 'nothing happens'}', () async {
            final held = await emergencyBeside('branch', talked: true);
            final call = uas['branch']!.simulateIncoming(number: '302', displayName: 'Mira');
            await _pumpMicrotasks();
            await active('branch');
            final dialled = [for (final ua in uas.values) ...ua.dialedTargets].length;
            switch (what) {
              case 'Resume':
                service.swap();
              case 'an answered call':
                service.holdAndAnswer();
              default:
                unawaited(service.call(what == 'an emergency number' ? '110' : '305'));
            }
            await _pumpMicrotasks(12);
            expect(asks(), isTrue);
            now = now.add(after);
            uas['fernhill']!.sessions.last.simulateRemoteEnd();
            await _pumpMicrotasks(20);
            expect(asks(), isFalse);
            expect(switch (what) {
              'Resume' => sound(held!) == on,
              'an answered call' => call.answered,
              _ => [for (final ua in uas.values) ...ua.dialedTargets].length > dialled,
            }, goes);
          });
        }

        test('an emergency number dialled while asking goes out when the first emergency call ends', () async {
          await emergencyBeside('branch');
          unawaited(service.call('110'));
          await _pumpMicrotasks(12);
          expect(uas['fernhill']!.dialedTargets, ['112']);
          uas['fernhill']!.sessions.last.simulateRemoteEnd();
          await _pumpMicrotasks(20);
          expect(uas['fernhill']!.dialedTargets, ['112', '110']);
        });

        test('a call the server marks as an emergency call is kept up by the engine', () async {
          await active('fernhill');
          await service.call('9112');
          await _pumpMicrotasks(12);
          final dial = uas['fernhill']!.sessions.last;
          callers['fernhill']!.ownCalls = [
            {...ownCall(id: 'call-9', number: '9112', sipCallId: dial.id), 'emergency': true},
          ];
          await service.refreshOwnState();
          await _pumpMicrotasks(12);
          await dial.simulateRemoteAnswer();
          await _pumpMicrotasks(12);
          final call = uas['fernhill']!.simulateIncoming(number: '301', displayName: 'Clara');
          await _pumpMicrotasks();
          service.holdAndAnswer();
          await _pumpMicrotasks(12);
          await reply(take: true);
          expect(call.answered, isTrue);
          expect(media.peerConnections.map(sound), everyElement(on));
        });

        group('mute counts for one call:', () {
          late _FakePeerConnection other;
          bool speaks(_FakePeerConnection pc) => pc.microphone?.enabled ?? false;
          (bool, bool) heard() => (speaks(emergency), speaks(other));

          Future<void> both(String system) async {
            telecom.holdsOthers = false;
            other = (await emergencyBeside(system, talked: true))!;
            service.swap();
            await _pumpMicrotasks(12);
            await reply(take: true);
            expect(heard(), (true, true));
          }

          String onPhone(String number) =>
              telecom.calls.entries.firstWhere((c) => c.value.displayName == number || c.value.handle == number).key;

          for (final system in ['fernhill', 'branch']) {
            test('one from the phone for the other call leaves the emergency call its microphone, $system', () async {
              await both(system);
              // Android has one switch for all of them
              telecom.calls[onPhone('112')]!.muted = true;
              telecom.simulateSystemMute(onPhone('301'), muted: true);
              await _pumpMicrotasks(12);
              expect((heard(), service.current?.muted, service.current?.otherMuted), ((true, false), false, true));
              expect(telecom.calls[onPhone('112')]!.muted, isFalse, reason: 'the switch is open again');
              // The next press of the headset's key comes as a mute again
              debugDefaultTargetPlatformOverride = TargetPlatform.android;
              addTearDown(() => debugDefaultTargetPlatformOverride = null);
              telecom.simulateSystemMute(onPhone('301'), muted: true);
              await _pumpMicrotasks(12);
              expect(heard(), (true, true));
              // And the app's own way back
              telecom.simulateSystemMute(onPhone('301'), muted: true);
              await _pumpMicrotasks(12);
              expect(heard(), (true, false));
              service.unmuteOther();
              await _pumpMicrotasks(12);
              expect((heard(), service.current?.otherMuted), ((true, true), false));
            });
          }

          test('one from the phone leaves a call that waits on hold as it was', () async {
            other = (await emergencyBeside('fernhill', talked: true))!;
            for (final number in ['112', '301']) {
              telecom.simulateSystemMute(onPhone(number), muted: true);
            }
            await _pumpMicrotasks(12);
            expect(speaks(emergency), isTrue);
            service.swap();
            await _pumpMicrotasks(12);
            await reply(take: true);
            expect((heard(), service.current?.otherMuted), ((true, true), false));
          });

          test('one from the phone for the emergency call itself counts only while it is alone', () async {
            await both('fernhill');
            telecom.simulateSystemMute(onPhone('112'), muted: true);
            await _pumpMicrotasks(12);
            expect((heard(), service.current?.muted), ((true, true), false));
            uas['fernhill']!.sessions.first.simulateRemoteEnd();
            await _pumpMicrotasks(12);
            telecom.simulateSystemMute(onPhone('112'), muted: true);
            await _pumpMicrotasks(12);
            expect((speaks(emergency), service.current?.muted), (false, true));
          });

          test("the person's own mute of the emergency call is theirs, and the other call is still heard", () async {
            debugDefaultTargetPlatformOverride = TargetPlatform.android;
            addTearDown(() => debugDefaultTargetPlatformOverride = null);
            await both('fernhill');
            service.setMuted(true);
            await _pumpMicrotasks(12);
            expect((heard(), service.current?.muted), ((false, true), true));
            // Android tells both calls of a press on the headset: it is for the other one
            for (final number in ['112', '301']) {
              telecom.simulateSystemMute(onPhone(number), muted: true);
            }
            await _pumpMicrotasks(12);
            expect((heard(), service.current?.muted), ((false, false), true));
            for (final number in ['112', '301']) {
              telecom.simulateSystemMute(onPhone(number), muted: true);
            }
            await _pumpMicrotasks(12);
            expect((heard(), service.current?.muted), ((false, true), true));
            service.setMuted(false);
            await _pumpMicrotasks(12);
            expect((heard(), service.current?.muted), ((true, true), false));
          });

          test("alone, the headset's key mutes the emergency call and opens it again", () async {
            debugDefaultTargetPlatformOverride = TargetPlatform.android;
            addTearDown(() => debugDefaultTargetPlatformOverride = null);
            await emergencyBeside('branch');
            for (final muted in [true, false, true, false]) {
              telecom.simulateSystemMute(onPhone('112'), muted: muted);
              await _pumpMicrotasks(12);
              expect((speaks(emergency), service.current?.muted), (!muted, muted));
            }
          });

          for (final byPerson in [true, false]) {
            test('with another call up the key never touches the emergency call, '
                '${byPerson ? 'muted' : 'not muted'}', () async {
              debugDefaultTargetPlatformOverride = TargetPlatform.android;
              addTearDown(() => debugDefaultTargetPlatformOverride = null);
              await both('fernhill');
              if (byPerson) service.setMuted(true);
              await _pumpMicrotasks(12);
              for (final muted in [true, true, false, true]) {
                for (final number in ['112', '301']) {
                  telecom.simulateSystemMute(onPhone(number), muted: muted);
                }
                await _pumpMicrotasks(12);
                expect((speaks(emergency), service.current?.muted), (!byPerson, byPerson));
              }
            });
          }

          test('an emergency call begins heard, whatever was muted before', () async {
            await active('fernhill');
            await talk('fernhill', '301');
            telecom.simulateSystemMute(onPhone('301'), muted: true);
            await _pumpMicrotasks(12);
            expect(service.current?.muted, isTrue);
            dialer.canDialResult = false;
            await service.call('112');
            await _pumpMicrotasks(12);
            await uas['fernhill']!.sessions.last.simulateRemoteAnswer();
            await _pumpMicrotasks(12);
            expect((speaks(media.peerConnections.last), service.current?.muted), (true, false));
            // And the phone's own switch is opened for it
            expect(telecom.mutesFromApp.last, (callId: onPhone('112'), muted: false));
          });
        });
      });

      test('nothing comes off hold beside an emergency call the person put on hold', () async {
        dialer.canDialResult = false;
        await active('fernhill');
        await service.call('201');
        await _pumpMicrotasks();
        final rings = media.peerConnections.single;
        await active('branch');
        await service.call('112');
        await _pumpMicrotasks(12);
        await uas['branch']!.sessions.last.simulateRemoteAnswer();
        await _pumpMicrotasks(12);
        service.setHeld(true);
        await _pumpMicrotasks(12);
        await active('fernhill');
        unawaited(service.call('202'));
        await _pumpMicrotasks(12);
        service.answerBesideEmergency(take: true);
        await _pumpMicrotasks(20);
        expect(uas['fernhill']!.dialedTargets, ['201', '202']);
        uas['fernhill']!.sessions.last.simulateRemoteEnd(statusCode: 486);
        await _pumpMicrotasks(12);
        expect(sound(rings), off);
      });

      for (final answering in [true, false]) {
        test('the conversation stays on hold when the dial is busy while another call '
            '${answering ? 'is being answered' : 'is prepared'}', () async {
          await active('fernhill');
          final first = await talk('fernhill', '201');
          final allowed = Completer<bool>();
          service.onRequestPermission = (_) => allowed.future;
          if (answering) {
            // The answer waits for the microphone while the person dials
            permissions.microphone = PermissionState.notDetermined;
            uas['branch']!.simulateIncoming(number: '301', displayName: 'Clara');
            await _pumpMicrotasks();
            service.answer();
            await _pumpMicrotasks();
            permissions.microphone = PermissionState.granted;
          }
          await service.call('202');
          await _pumpMicrotasks();
          final busy = uas['fernhill']!.sessions.last;
          expect(sound(first), off);
          if (!answering) {
            permissions.microphone = PermissionState.notDetermined;
            await active('branch');
            unawaited(service.call('305'));
            await _pumpMicrotasks();
            expect(uas['branch']!.sessions, isEmpty);
          }
          busy.simulateRemoteEnd(statusCode: 486);
          await _pumpMicrotasks(12);
          expect(sound(first), off);
          allowed.complete(true);
          await _pumpMicrotasks(12);
          expect(sound(first), off);
        });
      }

      for (final sameSystem in [true, false]) {
        test('the phone\'s call system takes the conversation off hold when an unanswered dial on '
            '${sameSystem ? 'the same' : 'another'} system ends', () async {
          await active(sameSystem ? 'fernhill' : 'branch');
          telecom.holdsOthers = true;
          uas['fernhill']!.simulateIncoming(number: '201', displayName: 'Jonas');
          await _pumpMicrotasks();
          service.answer();
          await _pumpMicrotasks();
          final firstTid = telecom.activeCalls.single.callId;
          expect(telecom.calls[firstTid]?.state, tc.FakeCallState.active);

          await service.call('305');
          await _pumpMicrotasks();
          expect(telecom.calls[firstTid]?.state, tc.FakeCallState.held);

          final second = uas[sameSystem ? 'fernhill' : 'branch']!.sessions.last;
          second.simulateRemoteEnd(statusCode: 486);
          await _pumpMicrotasks(12);

          expect(service.current?.phase, CallPhase.active);
          expect(
            telecom.calls[firstTid]?.state,
            tc.FakeCallState.active,
            reason: 'CallKit/Telecom must leave hold so the resumed call is heard',
          );
        });
      }
      for (final busy in [false, true]) {
        test(
          'a dial that rings ${busy ? 'goes on when the one placed after it on the other is busy' : 'goes aside for '
                    'one placed on the other'}',
          () async {
            await active('fernhill');
            await service.call('201');
            await _pumpMicrotasks();
            await active('branch');
            await service.call('305');
            await _pumpMicrotasks();
            final (first, second) = (uas['fernhill']!.sessions.last, uas['branch']!.sessions.last);
            if (busy) {
              second.simulateRemoteEnd(statusCode: 486);
            } else {
              await second.simulateRemoteAnswer();
            }
            await _pumpMicrotasks();
            await first.simulateRemoteAnswer();
            await _pumpMicrotasks();
            expect(service.current?.party.number, busy ? '201' : '305');
            expect(service.current?.phase, CallPhase.active);
            expect(media.peerConnections.map((pc) => pc.microphone != null), [busy, !busy]);
            expect(media.peerConnections.first.remoteAudioEnabled, busy);
          },
        );
      }
    });

    test('the same extension has its own name on each phone system', () async {
      callers['fernhill'] = _FakeApiCaller()..phonebookNames = {'201': 'Lea Brandt'};
      callers['branch'] = _FakeApiCaller()..phonebookNames = {'201': 'Jonas Weber'};
      await sync([
        _system('fernhill', host: 'pbx1.fernhill.example'),
        _system('branch', host: 'pbx2.fernhill.example'),
      ], activeId: 'fernhill');
      final first = uas['fernhill']!.simulateIncoming(number: '201');
      await _pumpMicrotasks();
      expect(service.current?.party.name, 'Lea Brandt');
      first.simulateRemoteEnd();
      await _pumpMicrotasks();
      uas['branch']!.simulateIncoming(number: '201');
      await _pumpMicrotasks();
      expect(service.current?.party.name, 'Jonas Weber');
      expect(telecom.activeCalls.single.displayName, 'Jonas Weber');
    });

    test('a late phonebook answer names nobody else after a transfer, and a number typed with spaces', () async {
      final hold = Completer<void>();
      callers['fernhill'] = _FakeApiCaller()
        ..phonebookNames = {'201': 'Lea Brandt', '030 23125 417': 'Nordlicht'}
        ..phonebookHold = hold;
      await sync([_system('fernhill')]);
      final call = uas['fernhill']!.simulateIncoming(number: '201');
      await _pumpMicrotasks();
      call.onRemoteIdentityUpdate!(const ce.CallParty(number: '202', displayName: 'Jonas Weber'));
      await _pumpMicrotasks();
      hold.complete();
      await _pumpMicrotasks();
      expect(service.current?.party.name, 'Jonas Weber');
      expect(telecom.activeCalls.single.displayName, 'Jonas Weber');
      call.simulateRemoteEnd();
      await _pumpMicrotasks();
      await service.call('030 23125 417');
      await _pumpMicrotasks();
      expect(service.current?.party.name, 'Nordlicht');
    });

    test('a call answered on another phone system comes before a dial that rings', () async {
      callers['fernhill'] = _FakeApiCaller()..deviceId = 'dev-1';
      callers['branch'] = _FakeApiCaller()..deviceId = 'dev-2';
      await sync([
        _system('fernhill', host: 'pbx1.fernhill.example', ext: '200'),
        _system('branch', host: 'pbx2.fernhill.example', ext: '300'),
      ], activeId: 'fernhill');
      await service.call('201');
      await _pumpMicrotasks();
      final dial = uas['fernhill']!.sessions.last;
      final other = uas['branch']!.simulateIncoming(number: '305', displayName: 'Branch Reception');
      await _pumpMicrotasks();
      service.holdAndAnswer();
      await _pumpMicrotasks(12);
      expect(service.current?.party.number, '305');
      await dial.simulateRemoteAnswer();
      await _pumpMicrotasks();
      expect(service.current?.party.number, '305');
      expect(service.current?.onHoldCall?.number, '201');
      expect(media.peerConnections.map((pc) => pc.microphone != null), [false, true]);
      service.hangUp();
      await _pumpMicrotasks();
      expect(other.hungUp, isTrue);
      expect(dial.hungUp, isFalse);
    });

    test('of two emergency calls that are up the one dialled last is on the screen', () async {
      callers['fernhill'] = _FakeApiCaller()..emergencyNumbers = const ['110', '112'];
      await sync([_system('fernhill')]);
      dialer.canDialResult = false;
      unawaited(service.call('112'));
      await _pumpMicrotasks(12);
      final first = uas['fernhill']!.sessions.last;
      await first.simulateRemoteAnswer();
      await _pumpMicrotasks();
      unawaited(service.call('110'));
      await _pumpMicrotasks(12);
      service.answerBesideEmergency(take: true);
      await _pumpMicrotasks(12);
      await uas['fernhill']!.sessions.last.simulateRemoteAnswer();
      await _pumpMicrotasks();
      expect(service.current?.party.number, '110');
    });

    test('a hold from the phone while a second call only rings goes back when the server refuses', () async {
      await sync([_system('fernhill')]);
      await service.call('201');
      await _pumpMicrotasks();
      final first = uas['fernhill']!.sessions.last;
      await first.simulateRemoteAnswer();
      await _pumpMicrotasks();
      uas['fernhill']!.simulateIncoming(number: '203', displayName: 'Mara');
      await _pumpMicrotasks();
      first.reInviteError = const ce.SipTransactionException('SIP WebSocket is not open', connectionLost: true);
      final id = telecom.activeCalls.firstWhere((c) => c.handle == '201').callId;
      telecom.simulateSystemHold(id, held: true);
      await _pumpMicrotasks();
      expect(notices.map((x) => x.kind), [CallNoticeKind.actionNotSent]);
      expect(telecom.calls[id]?.state, tc.FakeCallState.active);
    });

    for (final fromTheSystem in [false, true]) {
      test('a call of another phone system answered ${fromTheSystem ? 'on the lock screen' : 'in the app'} '
          'keeps the first one on hold when its server refuses', () async {
        final s1 = _system('fernhill', host: 'pbx1.fernhill.example', ext: '200');
        final s2 = _system('branch', host: 'pbx2.fernhill.example', ext: '300');
        callers['fernhill'] = _FakeApiCaller()..deviceId = 'dev-1';
        callers['branch'] = _FakeApiCaller()..deviceId = 'dev-2';
        await sync([s1, s2], activeId: 'fernhill');
        await service.call('201');
        await _pumpMicrotasks();
        final first = uas['fernhill']!.sessions.last;
        await first.simulateRemoteAnswer();
        await _pumpMicrotasks();
        first.reInviteError = const ce.SipTransactionException('re-INVITE rejected', statusCode: 491);
        uas['branch']!.simulateIncoming(number: '305', displayName: 'Branch Reception');
        await _pumpMicrotasks();

        if (fromTheSystem) {
          telecom.simulateSystemHold(telecom.activeCalls.firstWhere((c) => c.handle == '201').callId, held: true);
          telecom.simulateSystemAnswer(telecom.activeCalls.firstWhere((c) => c.handle != '201').callId);
        } else {
          service.holdAndAnswer();
        }
        await _pumpMicrotasks();
        expect(service.current?.party.number, '305');
        expect(service.current?.onHoldCall?.number, '201');
        expect(telecom.activeCalls.firstWhere((c) => c.handle == '201').state, tc.FakeCallState.held);
      });
    }

    // A system in a server's restart stays in the emergency call's wait and
    // takes the call the moment its socket is back (#2311 review 93).
    test(
      'in a server restart without a dialer, as on a computer, an emergency number goes out once the socket is back',
      () async {
        final s1 = _system('fernhill');
        callers['fernhill'] = _FakeApiCaller()..emergencyNumbers = const ['110', '112'];
        await sync([s1]);
        dialer.canDialResult = false;
        uas['fernhill']!.simulateServerRestart();
        await _pumpMicrotasks();
        final placed = service.call('112');
        await Future<void>.delayed(const Duration(milliseconds: 200));
        expect(uas['fernhill']!.dialedTargets, isEmpty, reason: 'placed while the socket was down');
        uas['fernhill']!.simulateSocketBack();
        await placed;
        await _pumpMicrotasks();
        expect(uas['fernhill']!.dialedTargets, ['112']);
        expect(notices.map((x) => x.kind), isNot(contains(CallNoticeKind.emergencyNotPlaced)));
      },
    );

    test(
      'in a server restart whose socket does not come back, an emergency number says it was not placed after the wait',
      () async {
        final s1 = _system('fernhill');
        callers['fernhill'] = _FakeApiCaller()..emergencyNumbers = const ['110', '112'];
        await sync([s1]);
        dialer.canDialResult = false;
        uas['fernhill']!.simulateServerRestart();
        await _pumpMicrotasks();
        final start = DateTime.now();
        await service.call('112');
        await _pumpMicrotasks();
        expect(
          DateTime.now().difference(start),
          greaterThanOrEqualTo(const Duration(milliseconds: 250)),
          reason: 'it did not wait for the socket',
        );
        expect(uas['fernhill']!.dialedTargets, isEmpty);
        expect(notices.map((x) => x.kind), [CallNoticeKind.emergencyNotPlaced]);
        expect(telecom.activeCalls, isEmpty, reason: 'a system call was left open');
      },
    );

    // The socket drops between choosing the system and the INVITE: the
    // emergency call does not wait in the SIP client, the person is told at
    // once (#2311 review 93).
    test('an emergency call whose socket drops before its INVITE says it was not placed', () async {
      final s1 = _system('fernhill');
      callers['fernhill'] = _FakeApiCaller()..emergencyNumbers = const ['110', '112'];
      await sync([s1]);
      dialer.canDialResult = false;
      media.whileMakingPeerConnection = () => uas['fernhill']!.simulateServerRestart();
      await service.call('112');
      await _pumpMicrotasks();
      expect(uas['fernhill']!.dialedTargets, isEmpty);
      expect(notices.map((x) => x.kind), [CallNoticeKind.emergencyNotPlaced]);
      expect(telecom.activeCalls, isEmpty);
    });

    test(
      'two systems in trouble: the one in a server restart takes the emergency call when its socket is back first',
      () async {
        final s1 = _system('fernhill', host: 'pbx1.fernhill.example', ext: '200');
        final s2 = _system('branch', host: 'pbx2.fernhill.example', ext: '300');
        callers['fernhill'] = _FakeApiCaller()..emergencyNumbers = const ['110', '112'];
        callers['branch'] = _FakeApiCaller()..emergencyNumbers = const ['110', '112'];
        await sync([s1, s2], activeId: 'fernhill');
        down.add('branch');
        uas['branch']!
          ..registers = false
          ..simulateSocketDrop();
        uas['fernhill']!.simulateServerRestart();
        await _pumpMicrotasks();
        dialer.canDialResult = false;
        final placed = service.call('112');
        await Future<void>.delayed(const Duration(milliseconds: 100));
        uas['fernhill']!.simulateSocketBack();
        await placed;
        await _pumpMicrotasks();
        expect(uas['fernhill']!.dialedTargets, ['112']);
        expect(uas['branch']!.dialedTargets, isEmpty);
      },
    );

    test('a system in a server restart leaves the emergency call to a registered one at once', () async {
      final s1 = _system('fernhill', host: 'pbx1.fernhill.example', ext: '200');
      final s2 = _system('branch', host: 'pbx2.fernhill.example', ext: '300');
      callers['fernhill'] = _FakeApiCaller()..emergencyNumbers = const ['110', '112'];
      callers['branch'] = _FakeApiCaller()..emergencyNumbers = const ['110', '112'];
      await sync([s1, s2], activeId: 'fernhill');
      uas['fernhill']!.simulateServerRestart();
      await _pumpMicrotasks();
      dialer.canDialResult = false;
      await service.call('112');
      await _pumpMicrotasks();
      expect(uas['branch']!.dialedTargets, ['112']);
      expect(uas['fernhill']!.dialedTargets, isEmpty);
    });

    // Nothing the SIP client throws escapes the call path: every failure to
    // place a call ends in "not placed", the emergency notice included
    // (#2311 review B1).
    test('a call the SIP client cannot send ends as not placed, never as an exception', () async {
      final s1 = _system('fernhill');
      callers['fernhill'] = _FakeApiCaller()..emergencyNumbers = const ['110', '112'];
      await sync([s1]);
      uas['fernhill']!.throwOnInvite = true;
      await service.call('202');
      await _pumpMicrotasks();
      expect(notices, isNotEmpty, reason: 'nothing said the call was not placed');
      expect(service.current, isNull);
      notices.clear();
      // An error of the system's WebRTC before the INVITE
      uas['fernhill']!.throwOnInvite = false;
      media.failPeerConnection = true;
      await service.call('203');
      await _pumpMicrotasks();
      expect(notices, isNotEmpty, reason: 'nothing said the call was not placed');
      expect(service.current, isNull);
      notices.clear();
      dialer.canDialResult = false;
      await service.call('112');
      await _pumpMicrotasks();
      expect(notices.map((x) => x.kind), [CallNoticeKind.emergencyNotPlaced]);
      expect(telecom.activeCalls, isEmpty, reason: 'a system call was left open');
    });

    test(
      'an emergency call goes out on another signed-in phone system when the one on screen is not registered',
      () async {
        final s1 = _system('fernhill', host: 'pbx1.fernhill.example', ext: '200');
        final s2 = _system('branch', host: 'pbx2.fernhill.example', ext: '300');
        callers['fernhill'] = _FakeApiCaller()..emergencyNumbers = const ['110', '112'];
        callers['branch'] = _FakeApiCaller()..emergencyNumbers = const ['110', '112'];
        await sync([s1, s2], activeId: 'fernhill');
        down.add('fernhill');
        uas['fernhill']!
          ..registers = false
          ..simulateSocketDrop();
        await _pumpMicrotasks();
        dialer.canDialResult = false;
        await service.call('112');
        await _pumpMicrotasks();
        expect(uas['fernhill']!.dialedTargets, isEmpty);
        expect(uas['branch']!.dialedTargets, ['112']);
        expect(notices.map((x) => x.kind), [CallNoticeKind.emergencyThroughPhoneSystem]);
      },
    );

    // What the phone's dialer gets is the bare emergency number, whatever
    // was dialled around it: codes, tones, a run of #, separators, a link.
    test('the phone\'s dialer gets the bare emergency number for every form the server reads', () async {
      final s1 = _system('fernhill');
      callers['fernhill'] = _FakeApiCaller()..emergencyNumbers = const ['110', '112'];
      await sync([s1]);
      final readings =
          (jsonDecode(File('../../neopbx-server/numbering/testdata/emergency_readings.json').readAsStringSync())
                  as Map<String, Object?>)['DE']!
              as Map<String, Object?>;
      final wrong = <String>[];
      var handed = 0;
      for (final MapEntry(key: dialled, value: want) in readings.entries) {
        if (want == '' || !EmergencyNumbers.isOwnNumberOf('DE', want! as String)) continue;
        final before = dialer.openedNumbers.length;
        await service.call(dialled);
        await _pumpMicrotasks();
        if (dialer.openedNumbers.length != before + 1 || dialer.openedNumbers.last != want) {
          wrong.add('"$dialled": ${dialer.openedNumbers.skip(before).toList()}, want $want');
        }
        handed++;
      }
      expect(wrong, isEmpty);
      expect(handed, greaterThan(500));
      expect(uas['fernhill']!.dialedTargets, isEmpty);
    });

    test('an emergency number goes to the phone\'s dialer for a call or a car intent, and to the phone system for a transfer or an added person', () async {
      final s1 = _system('fernhill');
      callers['fernhill'] = _FakeApiCaller()..emergencyNumbers = const ['110', '112'];
      await sync([s1]);

      await service.call('112');
      await service.call('+49 112');
      await service.call('0112');
      await service.call('tel:112;phone-context=+49');
      await service.call('112,1');
      await service.call('sip:110@pbx.fernhill.example');
      await service.call('#31#+49 112');
      // A phone's send key, also pressed more than once (P157b)
      await service.call('112#');
      await service.call('112##');
      await service.call('#31#110###');
      // Codes, a pause, an extension written down (P158)
      await service.call('#31#*31#110p1');
      await service.call('112 ext 5');
      await _pumpMicrotasks();

      expect(dialer.openedNumbers, [
        '112',
        '112',
        '112',
        '112',
        '112',
        '110',
        '112',
        '112',
        '112',
        '110',
        '110',
        '112',
      ]);
      expect(uas['fernhill']!.dialedTargets, isEmpty);
      expect(telecom.activeCalls, isEmpty);
      expect(notices.where((n) => n.kind == CallNoticeKind.emergencyHandedToDialer).length, 12);

      // Car / CallKit system-initiated outgoing emergency call also hands off and ends the system call cleanly.
      telecom.simulateSystemOutgoingCall(callId: 'car-emg-1', handle: '+49 112');
      await _pumpMicrotasks();
      expect(dialer.openedNumbers.last, '112');
      expect(uas['fernhill']!.dialedTargets, isEmpty);
      expect(telecom.calls['car-emg-1']?.state, tc.FakeCallState.ended);

      // Now place a real call to 201 and test blind transfer, attended transfer and addPerson to emergency numbers.
      await service.call('201');
      await _pumpMicrotasks();
      final activeSession = uas['fernhill']!.sessions.single;
      await activeSession.simulateRemoteAnswer();
      await _pumpMicrotasks();
      expect(service.current?.phase, CallPhase.active);

      // A transfer or an added person moves the phone system's own call:
      // the target goes to the phone system as the bare number, never to
      // the phone's dialer (P158d (4))
      final beforeCount = dialer.openedNumbers.length;
      service.transfer('112p4', askFirst: false);
      await _pumpMicrotasks();
      expect(activeSession.lastReferTarget, '112');
      activeSession.simulateRemoteEnd();
      await _pumpMicrotasks();
      Future<void> talking(String n) async {
        await service.call(n);
        await _pumpMicrotasks();
        await uas['fernhill']!.sessions.last.simulateRemoteAnswer();
        await _pumpMicrotasks();
      }

      await talking('202');
      service.transfer('#31#0112##', askFirst: true);
      await _pumpMicrotasks();
      expect(uas['fernhill']!.dialedTargets.last, '112');
      for (final x in uas['fernhill']!.sessions.reversed.take(2)) {
        x.simulateRemoteEnd();
      }
      await _pumpMicrotasks();
      await talking('203');
      service.addPerson('tel:112;phone-context=+49');
      await _pumpMicrotasks();
      expect(uas['fernhill']!.dialedTargets, ['201', '202', '112', '203', '112']);
      expect(dialer.openedNumbers.sublist(beforeCount), isEmpty);
    });

    test('on a computer emergency numbers go through the phone system, with no dialer (#1098)', () async {
      final localTelecom = tc.FakeTelecom();
      final localUas = <String, _FakeSipUa>{};
      final localNotices = <CallNotice>[];
      var told = 0;
      final desktop = MobileCallService(
        onEmergencyCall: () => told++,
        telecom: localTelecom,
        permissions: permissions,
        phoneDialer: dialer,
        connectivity: connectivity,
        tonePlayer: tones,
        emergencyToPhoneDialer: false,
        engineBuilder: (systemId, config) => ce.CallEngine(
          ce.CallEngineConfig(
            socketBase: config.socketBase,
            credentialProvider: config.credentialProvider,
            iceServerProvider: config.iceServerProvider,
            connectivityMonitor: config.connectivityMonitor,
            audioRouteController: config.audioRouteController,
            noiseSuppressionController: config.noiseSuppressionController,
            mergeDelegate: config.mergeDelegate,
            mayComeBack: config.mayComeBack,
            mediaEngine: media,
            userAgentFactory: (uaCfg) {
              final ua = _FakeSipUa(uaCfg);
              localUas[systemId] = ua;
              return ua;
            },
            clock: config.clock,
            statisticsInterval: const Duration(hours: 1),
          ),
        ),
      );
      final sub = desktop.notices.listen(localNotices.add);
      addTearDown(() async {
        await sub.cancel();
        await desktop.dispose();
        await localTelecom.dispose();
      });
      final s1 = _system('fernhill');
      await desktop.syncSystems(
        [s1],
        activeSystemId: 'fernhill',
        connectionFor: (_) async => _conn(s1, _FakeApiCaller()..emergencyNumbers = const ['110', '112']),
      );
      await _pumpMicrotasks();

      await desktop.call('112');
      await _pumpMicrotasks();
      expect(localUas['fernhill']!.dialedTargets, ['112']);
      expect(told, greaterThan(0), reason: 'no update installs by itself after it (#3228)');
      expect(dialer.openedNumbers, isEmpty);
      expect(localNotices.where((n) => n.kind == CallNoticeKind.emergencyHandedToDialer), isEmpty);

      // A transfer to an emergency number goes to the phone system too.
      final session = localUas['fernhill']!.sessions.single;
      await session.simulateRemoteAnswer();
      await _pumpMicrotasks();
      desktop.transfer('110', askFirst: false);
      await _pumpMicrotasks();
      expect(session.lastReferTarget, contains('110'));
      expect(dialer.openedNumbers, isEmpty);

      await desktop.call('112');
      await _pumpMicrotasks();
      final second = localUas['fernhill']!.sessions.last;
      expect(second, isNot(same(session)));
      await second.simulateRemoteAnswer();
      await _pumpMicrotasks();
      final before = told;
      second.simulateRemoteEnd();
      await _pumpMicrotasks();
      expect(told, greaterThan(before), reason: 'the time for a call back counts from the end');
    });

    // The phone's country is its time zone's on an iPhone (P95, #1336),
    // read at every call: the platform channel answers as iOS does (no
    // telephony country), the region setting stays at home.
    test('an iPhone hands the emergency numbers of the country its time zone is in to its dialer, read at every call (P95)', () async {
      TestWidgetsFlutterBinding.ensureInitialized();
      const channel = MethodChannel('org.neopbx.app/phone_time_zone_test');
      final messenger = TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
      var zone = 'Europe/Paris';
      var region = 'DE';
      final opened = <String>[];
      messenger.setMockMethodCallHandler(channel, (call) async {
        switch (call.method) {
          case 'timeZone':
            return zone;
          case 'region':
            return region;
          case 'openDialer':
            opened.add((call.arguments as Map)['number'] as String);
            return true;
          case 'canDial':
            return true;
        }
        return null;
      });
      addTearDown(() => messenger.setMockMethodCallHandler(channel, null));
      final localTelecom = tc.FakeTelecom();
      final localUas = <String, _FakeSipUa>{};
      final phone = MobileCallService(
        telecom: localTelecom,
        permissions: permissions,
        phoneDialer: const PlatformPhoneDialer(channel),
        connectivity: connectivity,
        tonePlayer: tones,
        engineBuilder: (systemId, config) => ce.CallEngine(
          ce.CallEngineConfig(
            socketBase: config.socketBase,
            credentialProvider: config.credentialProvider,
            iceServerProvider: config.iceServerProvider,
            connectivityMonitor: config.connectivityMonitor,
            audioRouteController: config.audioRouteController,
            noiseSuppressionController: config.noiseSuppressionController,
            mergeDelegate: config.mergeDelegate,
            mayComeBack: config.mayComeBack,
            mediaEngine: media,
            userAgentFactory: (uaCfg) {
              final ua = _FakeSipUa(uaCfg);
              localUas[systemId] = ua;
              return ua;
            },
            clock: config.clock,
            statisticsInterval: const Duration(hours: 1),
          ),
        ),
      );
      addTearDown(() async {
        await phone.dispose();
        await localTelecom.dispose();
      });
      final s1 = _system('fernhill');
      await phone.syncSystems(
        [s1],
        activeSystemId: 'fernhill',
        connectionFor: (_) async => _conn(s1, _FakeApiCaller()..emergencyNumbers = const ['110', '112']),
      );
      await _pumpMicrotasks();

      // A German iPhone in France: 15 and 18 reach the French network.
      await phone.call('15');
      await phone.call('18');
      await _pumpMicrotasks();
      expect(opened, ['15', '18']);
      expect(localUas['fernhill']!.dialedTargets, isEmpty);

      // Back in Germany while the app runs: 15 is no German emergency number
      // and goes to the phone system.
      zone = 'Europe/Berlin';
      await phone.call('15');
      await _pumpMicrotasks();
      expect(opened, ['15', '18']);
      expect(localUas['fernhill']!.dialedTargets, ['15']);

      // A French iPhone in Germany: 115 is the German public-service line,
      // so it goes to the phone system, not to the phone's dialer.
      region = 'FR';
      await phone.call('115');
      await _pumpMicrotasks();
      expect(opened, ['15', '18']);

      // A zone without a country: the region decides, France's 115.
      zone = 'Etc/UTC';
      await phone.call('115');
      await _pumpMicrotasks();
      expect(opened, ['15', '18', '115']);
    });

    // The call system of the phone [phoneIn] made last
    late tc.FakeTelecom abroadTelecom;

    /// A phone in [iso] with a dialer, signed in to the systems of [servers].
    Future<(MobileCallService, FakePhoneDialer, Map<String, _FakeSipUa>, List<CallNotice>)> phoneIn(
      String? iso,
      Map<String, _FakeApiCaller> servers, {
      bool android = true,
      List<Duration> readAgain = const [Duration(seconds: 5)],
    }) async {
      final localTelecom = abroadTelecom = tc.FakeTelecom();
      final localUas = <String, _FakeSipUa>{};
      final localNotices = <CallNotice>[];
      final localDialer = FakePhoneDialer(countryIsoValue: iso);
      final phone = MobileCallService(
        telecom: localTelecom,
        permissions: permissions,
        phoneDialer: localDialer,
        connectivity: connectivity,
        tonePlayer: tones,
        refusesEmergencyNumbers: android,
        emergencyReadAgain: readAgain,
        engineBuilder: (systemId, config) => ce.CallEngine(
          ce.CallEngineConfig(
            socketBase: config.socketBase,
            credentialProvider: config.credentialProvider,
            iceServerProvider: config.iceServerProvider,
            connectivityMonitor: config.connectivityMonitor,
            audioRouteController: config.audioRouteController,
            noiseSuppressionController: config.noiseSuppressionController,
            mergeDelegate: config.mergeDelegate,
            mayComeBack: config.mayComeBack,
            mediaEngine: media,
            userAgentFactory: (uaCfg) {
              final ua = _FakeSipUa(uaCfg);
              localUas[systemId] = ua;
              return ua;
            },
            clock: config.clock,
            statisticsInterval: const Duration(hours: 1),
          ),
        ),
      );
      final sub = phone.notices.listen(localNotices.add);
      addTearDown(() async {
        await sub.cancel();
        await phone.dispose();
        await localTelecom.dispose();
      });
      final systems = [for (final id in servers.keys) _system(id, host: '$id.example.net')];
      await phone.syncSystems(
        systems,
        activeSystemId: servers.keys.first,
        connectionFor: (system) async => _conn(systems.firstWhere((s) => s.id == system), servers[system]!),
      );
      await _pumpMicrotasks();
      return (phone, localDialer, localUas, localNotices);
    }

    // A phone hands only its own country's emergency numbers to its dialer;
    // another country's go to the phone system, which routes them by its
    // own plan. Without the server's list every country's count (P90), so
    // the call is placed with the microphone off instead of refused.
    const frenchServer = ['112', '15', '17', '18', '114', '115', '119', '191', '196', '197', '116000', '116117'];
    for (final (label, phoneIso, serverList, number, outcome) in [
      ('a German phone on a French server, 115', 'DE', frenchServer, '115', 'placed'),
      ('a German phone on a French server, 3651 17', 'DE', frenchServer, '3651 17', 'placed'),
      ('a German phone on a French server, 112', 'DE', frenchServer, '112', 'dialer'),
      ('a French phone on a German server, 115', 'FR', const ['110', '112'], '115', 'dialer'),
      ('a French phone on a German server, 201', 'FR', const ['110', '112'], '201', 'refused'),
      ('a German phone on a German server, extension 17', 'DE', const ['110', '112'], '17', 'refused'),
      ('a German phone without the server\'s list, 17', 'DE', null, '17', 'placed'),
      ('a German phone without the server\'s list, 0039 1530', 'DE', null, '0039 1530', 'placed'),
      ('a phone without a country or the server\'s list, 144', null, null, '144', 'placed'),
      // A run of # is the send key, as the server reads it (P157b)
      ('a German phone on a German server, 112##', 'DE', const ['110', '112'], '112##', 'dialer'),
      ('a French phone on a German server, 115#', 'FR', const ['110', '112'], '115#', 'dialer'),
      ('a German phone on a French server, 17##', 'DE', frenchServer, '17##', 'placed'),
      ('a German phone without the server\'s list, 0039 1530#', 'DE', null, '0039 1530#', 'placed'),
      ('a German phone on a German server, 11##2', 'DE', const ['110', '112'], '11##2', 'refused'),
    ]) {
      test('emergency numbers on a phone abroad: $label is $outcome (P83, P90)', () async {
        final (phone, localDialer, localUas, localNotices) = await phoneIn(phoneIso, {
          'fernhill': _FakeApiCaller()
            ..emergencyNumbers = serverList ?? const []
            ..emergencyCountry = identical(serverList, frenchServer) ? 'FR' : 'DE'
            ..emergencyUnreachable = serverList == null,
        });
        permissions.microphone = PermissionState.denied;
        permissions.requestMicrophoneResult = PermissionState.denied;
        media.failMicWith = ce.CallEngineErrorCode.microphoneDenied;

        await phone.call(number);
        await _pumpMicrotasks();

        switch (outcome) {
          case 'dialer':
            expect(localDialer.openedNumbers, [EmergencyNumbers.match(number, countryIso: phoneIso)]);
            expect(localUas['fernhill']!.dialedTargets, isEmpty);
          case 'placed':
            expect(localDialer.openedNumbers, isEmpty);
            expect(localUas['fernhill']!.dialedTargets, hasLength(1));
            expect(localNotices.where((n) => n.kind == CallNoticeKind.microphoneDenied), isEmpty);
          case 'refused':
            expect(localDialer.openedNumbers, isEmpty);
            expect(localUas['fernhill']!.dialedTargets, isEmpty);
            expect(localNotices.where((n) => n.kind == CallNoticeKind.microphoneDenied), isNotEmpty);
        }
      });
    }

    // The digits of an extension that are only a help line where the phone is
    // call the extension (#2692), when its server says it is one. In every
    // doubt the phone's dialer gets them.
    const inAustria = <String>['112', '133', '142'];
    for (final (label, dialled, server, second, called) in [
      (
        'an extension',
        '142',
        _FakeApiCaller()
          ..extensions = {'142'}
          ..phonebookNames = {'142': 'Workshop'},
        null,
        true,
      ),
      ('no extension', '142', _FakeApiCaller(), null, false),
      ('a server that does not know the question', '142', _FakeApiCaller()..extensions = null, null, false),
      ('a server that does not answer', '142', _FakeApiCaller()..emergencyCheck = null, null, false),
      (
        'an emergency number at the server',
        '142',
        _FakeApiCaller()
          ..extensions = {'142'}
          ..emergencyCheck = {'142': '142'},
        null,
        false,
      ),
      (
        'an emergency number on the server\'s list',
        '142',
        _FakeApiCaller()
          ..extensions = {'142'}
          ..emergencyNumbers = inAustria,
        null,
        false,
      ),
      (
        'an emergency number at another system of the person',
        '142',
        _FakeApiCaller()..extensions = {'142'},
        _FakeApiCaller()..emergencyNumbers = inAustria,
        false,
      ),
      ('the ambulance', '144', _FakeApiCaller()..extensions = {'144'}, null, false),
      ('the send key after it', '142#', _FakeApiCaller()..extensions = {'142', '142#'}, null, false),
      ('an outside line before it', '0142', _FakeApiCaller()..extensions = {'142', '0142'}, null, false),
    ]) {
      test('a phone in Austria dials $dialled, $label: ${called ? 'the extension' : 'the phone\'s dialer'}', () async {
        final (phone, localDialer, localUas, localNotices) = await phoneIn('AT', {
          'fernhill': server,
          'branch': ?second,
        });
        await phone.call(dialled);
        await _pumpMicrotasks();
        expect(localUas['fernhill']!.dialedTargets, called ? [dialled] : isEmpty);
        expect(localDialer.openedNumbers, called ? isEmpty : [dialled.replaceAll(RegExp(r'^0|#$'), '')]);
        if (!called) return;
        // Android may count the digits as an emergency number where the phone
        // is: its call system gets an address, which stays once the extension
        // has a name and after the answer
        final session = localUas['fernhill']!.sessions.last;
        final listed = abroadTelecom.calls.values.last;
        for (final step in [() async {}, session.simulateRemoteAnswer]) {
          await step();
          await _pumpMicrotasks();
          expect(listed.displayName, 'Workshop');
          expect(listed.handle, '142@fernhill.example.net');
          expect(listed.handleType, tc.TelecomHandleType.generic);
        }
        expect(phone.current?.phase, CallPhase.active);
        session.simulateRemoteEnd();
        await _pumpMicrotasks();
        // One it refuses all the same goes on
        await phone.call(dialled);
        await _pumpMicrotasks();
        final refused = localUas['fernhill']!.sessions.last;
        abroadTelecom.simulateSystemEnd(abroadTelecom.calls.keys.last, reason: tc.TelecomEndReason.failed);
        await _pumpMicrotasks();
        expect(refused.hungUp, isFalse);
        await refused.simulateRemoteAnswer();
        await _pumpMicrotasks();
        expect(phone.current?.phase, CallPhase.active);
        refused.simulateRemoteEnd();
        await _pumpMicrotasks();
        // Else it is an ordinary call: refused without the microphone
        permissions.microphone = PermissionState.denied;
        permissions.requestMicrophoneResult = PermissionState.denied;
        await phone.call(dialled);
        await _pumpMicrotasks();
        expect(localUas['fernhill']!.dialedTargets, [dialled, dialled]);
        expect(localNotices.map((n) => n.kind), [CallNoticeKind.microphoneDenied]);
      });
    }

    // Police, fire, ambulance and rescue of every country a server can be in,
    // and 110, 112 and 911 everywhere: the dialer gets them in their country,
    // whatever the server calls an extension, and on a phone abroad whose
    // server gave no list they stay emergency numbers (#2692, P90).
    test('no extension comes before a number that calls out help, at home or abroad', () async {
      final all = <String>{};
      for (final iso in EmergencyNumbers.serverCountries) {
        final help = EmergencyNumbers.byCountry[iso]!.difference(EmergencyNumbers.helpLines[iso] ?? const {})
          ..addAll(EmergencyNumbers.universal);
        all.addAll(help);
        final (phone, localDialer, localUas, _) = await phoneIn(iso, {'fernhill': _FakeApiCaller()..extensions = help});
        for (final n in help) {
          await phone.call(n);
        }
        await _pumpMicrotasks();
        expect(localDialer.openedNumbers, help.toList(), reason: iso);
        expect(localUas['fernhill']!.dialedTargets, isEmpty, reason: iso);
      }
      for (final iso in <String?>[null, 'DE', 'JP', ...EmergencyNumbers.serverCountries]) {
        final (phone, _, _, _) = await phoneIn(iso, {
          'fernhill': _FakeApiCaller()
            ..extensions = all
            ..emergencyUnreachable = true,
        });
        for (final n in all) {
          expect(await phone.emergencyNumberOf(n), n, reason: 'a phone in $iso');
        }
      }
    });

    // The app places an emergency call itself where the phone has no dialer
    // for it (another country's number, a tablet): Android's call system gets
    // an address, for the whole call, and is told that the call goes on when
    // it refuses it (#3162). An iPhone gets the number.
    for (final android in [true, false]) {
      test('an emergency call is listed as ${android ? 'an address on Android' : 'a number on an iPhone'}', () async {
        final (phone, localDialer, localUas, _) = await phoneIn('DE', {
          'fernhill': _FakeApiCaller()
            ..emergencyNumbers = frenchServer
            ..emergencyCountry = 'FR'
            ..phonebookNames = {'115': 'Samu', '3651 17': 'Police'},
        }, android: android);
        for (final (dialled, number) in [('115', '115'), ('3651 17', '365117'), ('17##', '17')]) {
          await phone.call(dialled);
          await _pumpMicrotasks();
          final session = localUas['fernhill']!.sessions.last;
          final listed = abroadTelecom.calls.values.last;
          for (final step in [() async {}, session.simulateRemoteAnswer]) {
            await step();
            await _pumpMicrotasks();
            expect(listed.handle, android ? '$number@fernhill.example.net' : dialled);
            expect(listed.handleType, tc.TelecomHandleType.generic);
            expect(listed.goesOnWhenRefused, android);
          }
          expect(phone.current?.phase, CallPhase.active);
          session.simulateRemoteEnd();
          await _pumpMicrotasks();
        }
        expect(localDialer.openedNumbers, isEmpty);
        await phone.call('202');
        await _pumpMicrotasks();
        expect(abroadTelecom.calls.values.last.handle, '202');
        expect(abroadTelecom.calls.values.last.goesOnWhenRefused, isFalse);
        localUas['fernhill']!.sessions.last.simulateRemoteEnd();
        await _pumpMicrotasks();
        // The same for a call that a car or a watch started
        for (final (handle, goesOn) in [('115', true), ('203', false)]) {
          abroadTelecom.simulateSystemOutgoingCall(callId: 'car-$handle', handle: handle);
          await _pumpMicrotasks();
          expect(localUas['fernhill']!.dialedTargets.last, handle);
          expect(abroadTelecom.calls['car-$handle']!.goesOnWhenRefused, goesOn && android);
          localUas['fernhill']!.sessions.last.simulateRemoteEnd();
          await _pumpMicrotasks();
        }
      });
    }

    // The wait for a phone system may take 20 seconds of the two minutes a
    // call has that nobody answers: the mark comes before it (#3162)
    test('an emergency call from a car is marked before a phone system can take it', () async {
      final (_, _, localUas, _) = await phoneIn('DE', {
        'fernhill': _FakeApiCaller()
          ..emergencyNumbers = frenchServer
          ..emergencyCountry = 'FR',
      });
      localUas['fernhill']!.simulateServerRestart();
      await _pumpMicrotasks();
      abroadTelecom.simulateSystemOutgoingCall(callId: 'car', handle: '115');
      await _pumpMicrotasks();
      expect(localUas['fernhill']!.dialedTargets, isEmpty);
      expect(abroadTelecom.calls['car']!.goesOnWhenRefused, isTrue);
    });

    // Android alone refuses an emergency number from an app
    test('a call to such an extension is a number for the call system of an iPhone', () async {
      final (phone, _, _, _) = await phoneIn('AT', {
        'fernhill': _FakeApiCaller()..extensions = {'142'},
      }, android: false);
      await phone.call('142');
      await _pumpMicrotasks();
      expect(abroadTelecom.calls.values.last.handle, '142');
      expect(abroadTelecom.calls.values.last.handleType, tc.TelecomHandleType.phoneNumber);
    });

    test('an address from the phone\'s call list is its number, on the phone system it names', () async {
      final (phone, localDialer, localUas, _) = await phoneIn('AT', {
        'fernhill': _FakeApiCaller()..extensions = {'142'},
        'branch': _FakeApiCaller()..extensions = {'143'},
      });
      Future<void> again(String id, String handle) async {
        abroadTelecom.simulateSystemOutgoingCall(callId: id, handle: handle);
        await _pumpMicrotasks();
      }

      await again('c1', '143@branch.example.net');
      expect(localUas['branch']!.dialedTargets, ['143']);
      expect(localUas['fernhill']!.dialedTargets, isEmpty);
      localUas['branch']!.sessions.last.simulateRemoteEnd();
      await _pumpMicrotasks();
      // A phone system that is gone: the number, as if it was dialled now
      await again('c2', '142@old.example');
      expect(localUas['fernhill']!.dialedTargets, ['142']);
      localUas['fernhill']!.sessions.last.simulateRemoteEnd();
      await _pumpMicrotasks();
      // An emergency number goes to the phone's dialer, whichever system the
      // address names, and the call system's own call ends (#3162)
      for (final (n, handle) in ['144@old.example', '112@fernhill.example.net', '+43144@branch.example.net'].indexed) {
        await again('e$n', handle);
        expect(abroadTelecom.calls['e$n']?.state, tc.FakeCallState.ended);
      }
      expect(localDialer.openedNumbers, ['144', '112', '144']);
      expect(localUas['fernhill']!.dialedTargets, ['142']);
      expect(localUas['branch']!.dialedTargets, ['143']);
    });

    // The phone may be wrong about its country, so an extension wins over no
    // number that calls out help in any country the app knows (#2692): Belgium's
    // help line 104 is an ambulance elsewhere.
    test('an extension wins over these help lines only, in every country', () async {
      final won = <String>{};
      for (final MapEntry(key: iso, value: numbers) in EmergencyNumbers.byCountry.entries) {
        final (phone, localDialer, localUas, _) = await phoneIn(iso, {
          'fernhill': _FakeApiCaller()..extensions = numbers,
        });
        for (final n in numbers) {
          final before = localDialer.openedNumbers.length;
          await phone.call(n);
          await _pumpMicrotasks();
          if (localDialer.openedNumbers.length > before) {
            expect(localDialer.openedNumbers.last, n, reason: iso);
            continue;
          }
          expect(localUas['fernhill']!.dialedTargets.last, n, reason: iso);
          won.add(n);
          localUas['fernhill']!.sessions.last.simulateRemoteEnd();
          await _pumpMicrotasks();
        }
      }
      expect(won, {'141', '142', '143', '145', '147', '106', '1712', '1813', '116000', '116117', '988'});
    });

    // Without the server's list, an office's extensions are no emergency calls
    // because Belgium has a help line there; in Belgium they are.
    test('a help line of another country is no emergency number without the server\'s list', () async {
      for (final (iso, emergency) in [('DE', false), (null, false), ('BE', true)]) {
        final (phone, _, _, _) = await phoneIn(iso, {'fernhill': _FakeApiCaller()..emergencyUnreachable = true});
        for (final n in ['102', '103', '104', '106', '107', '108']) {
          expect(await phone.emergencyNumberOf(n), emergency ? n : isNull, reason: 'a phone in $iso');
        }
        // Belgium's ambulance and police, and Germany's
        for (final n in ['100', '101', '110']) {
          expect(await phone.emergencyNumberOf(n), n, reason: 'a phone in $iso');
        }
        // In any other form it is none of the office's extensions
        expect(await phone.emergencyNumberOf('+32 104'), '104', reason: 'a phone in $iso');
      }
    });

    // Two phone systems, the list of one refused (403): the other's list
    // says nothing about the country of the first, so every country's
    // numbers count (P90).
    test('a phone on two systems, one without its list, places that country\'s emergency number with the microphone off (P84, P90)', () async {
      final s1 = _system('fernhill', host: 'pbx1.fernhill.example', ext: '200');
      final s2 = _system('branch', host: 'pbx2.fernhill.example', ext: '300');
      callers['fernhill'] = _FakeApiCaller()..emergencyUnreachable = true;
      callers['branch'] = _FakeApiCaller()..emergencyNumbers = const ['110', '112'];
      await sync([s1, s2], activeId: 'fernhill');
      permissions.microphone = PermissionState.denied;
      permissions.requestMicrophoneResult = PermissionState.denied;
      media.failMicWith = ce.CallEngineErrorCode.microphoneDenied;

      // Austria's police on a German phone: not the phone's own, so placed
      // through the phone system, never refused.
      await service.call('133');
      await _pumpMicrotasks();

      expect(dialer.openedNumbers, isEmpty);
      expect(uas['fernhill']!.dialedTargets, hasLength(1));
      expect(notices.where((n) => n.kind == CallNoticeKind.microphoneDenied), isEmpty);
    });

    // A computer (no country of its own) whose phone systems say which
    // numbers are their emergency numbers (#1258): [prefs] keeps the lists.
    Future<(MobileCallService, Map<String, _FakeSipUa>, List<CallNotice>)> computerOn(
      _FakeApiCaller caller, {
      required PreferencesStore prefs,
    }) async {
      final localTelecom = tc.FakeTelecom();
      final localUas = <String, _FakeSipUa>{};
      final localNotices = <CallNotice>[];
      final desktop = MobileCallService(
        telecom: localTelecom,
        permissions: permissions,
        phoneDialer: FakePhoneDialer(countryIsoValue: null),
        connectivity: connectivity,
        tonePlayer: tones,
        emergencyToPhoneDialer: false,
        preferences: prefs,
        engineBuilder: (systemId, config) => ce.CallEngine(
          ce.CallEngineConfig(
            socketBase: config.socketBase,
            credentialProvider: config.credentialProvider,
            iceServerProvider: config.iceServerProvider,
            connectivityMonitor: config.connectivityMonitor,
            audioRouteController: config.audioRouteController,
            noiseSuppressionController: config.noiseSuppressionController,
            mergeDelegate: config.mergeDelegate,
            mayComeBack: config.mayComeBack,
            mediaEngine: media,
            userAgentFactory: (uaCfg) {
              final ua = _FakeSipUa(uaCfg);
              localUas[systemId] = ua;
              return ua;
            },
            clock: config.clock,
            statisticsInterval: const Duration(hours: 1),
          ),
        ),
      );
      final sub = desktop.notices.listen(localNotices.add);
      addTearDown(() async {
        await sub.cancel();
        await desktop.dispose();
        await localTelecom.dispose();
      });
      final s1 = _system('fernhill');
      await desktop.syncSystems([s1], activeSystemId: 'fernhill', connectionFor: (_) async => _conn(s1, caller));
      await _pumpMicrotasks();
      permissions.microphone = PermissionState.denied;
      permissions.requestMicrophoneResult = PermissionState.denied;
      media.failMicWith = ce.CallEngineErrorCode.microphoneDenied;
      return (desktop, localUas, localNotices);
    }

    // Whether a call to [number] went out with the microphone off (an
    // emergency call) or was refused for the microphone (any other).
    Future<bool> placedWithoutMicrophone(
      (MobileCallService, Map<String, _FakeSipUa>, List<CallNotice>) c,
      String number,
    ) async {
      final (desktop, localUas, localNotices) = c;
      final before = localUas['fernhill']!.dialedTargets.length;
      localNotices.clear();
      await desktop.call(number);
      await _pumpMicrotasks();
      final placed = localUas['fernhill']!.dialedTargets.length > before;
      expect(placed, localNotices.every((n) => n.kind != CallNoticeKind.microphoneDenied), reason: number);
      // Beside an emergency call the next number would be asked about first
      desktop.hangUp();
      await _pumpMicrotasks();
      return placed;
    }

    test(
      'every signed-in person learns the server\'s numbers: on a German server 15, 17 and 18 are extensions (#1258)',
      () async {
        final c = await computerOn(_FakeApiCaller(), prefs: MemoryPreferencesStore());
        for (final n in ['15', '17', '18', '144']) {
          expect(await placedWithoutMicrophone(c, n), isFalse, reason: n);
        }
        expect(await placedWithoutMicrophone(c, '0049 112'), isTrue);
      },
    );

    test('the server\'s list is kept for when it cannot be reached, and P90 holds without one (#1258)', () async {
      final prefs = MemoryPreferencesStore();
      await computerOn(_FakeApiCaller(), prefs: prefs);
      expect(prefs.values.keys, contains(contains('fernhill')));

      final kept = await computerOn(_FakeApiCaller()..emergencyUnreachable = true, prefs: prefs);
      expect(await placedWithoutMicrophone(kept, '17'), isFalse);
      expect(await placedWithoutMicrophone(kept, '112'), isTrue);

      final none = await computerOn(_FakeApiCaller()..emergencyUnreachable = true, prefs: MemoryPreferencesStore());
      expect(await placedWithoutMicrophone(none, '17'), isTrue);
    });

    for (final type in ['emergency.changed', 'resync']) {
      test(
        'the server turns French: on $type the app reads the list again and 17 is an emergency number (#1362)',
        () async {
          final caller = _FakeApiCaller();
          final c = await computerOn(caller, prefs: MemoryPreferencesStore());
          expect(await placedWithoutMicrophone(c, '17'), isFalse);
          caller
            ..emergencyCountry = 'FR'
            ..emergencyNumbers = const ['112', '15', '17', '18'];
          c.$1.handleLiveMessage('fernhill', LiveMessage(type, DateTime.utc(2026, 12, 11), const <String, Object?>{}));
          await _pumpMicrotasks();
          expect(await placedWithoutMicrophone(c, '17'), isTrue);
        },
      );
    }

    test('a list over the limits counts as none and is not kept (#1363)', () async {
      final prefs = MemoryPreferencesStore();
      final c = await computerOn(
        _FakeApiCaller()..emergencyForms = {for (var i = 0; i < 5001; i++) '0$i': '112'},
        prefs: prefs,
      );
      // Every country's numbers count (P90): France's 17 goes out with the
      // microphone off.
      expect(await placedWithoutMicrophone(c, '17'), isTrue);
      expect(prefs.values.keys.where((k) => k.contains('fernhill')), isEmpty);
    });

    test('every form the server lists counts, also of a country the app does not know (#1258)', () async {
      final c = await computerOn(
        _FakeApiCaller()
          ..emergencyCountry = 'XX'
          ..emergencyNumbers = const ['555']
          ..emergencyForms = const {'555': '555', '0555': '555', '+99555': '555'},
        prefs: MemoryPreferencesStore(),
      );
      expect(await placedWithoutMicrophone(c, '+99 555'), isTrue);
      expect(await placedWithoutMicrophone(c, '17'), isFalse);
    });

    test('on a computer, the microphone in use goes and the call takes the system\'s: the call says which', () async {
      final localTelecom = tc.FakeTelecom();
      final localUas = <String, _FakeSipUa>{};
      media.watch = _FakeMicWatch(['headset', 'webcam'], {'headset': 'Jabra Evolve2 65', 'webcam': 'Logitech C920'});
      final desktop = MobileCallService(
        telecom: localTelecom,
        permissions: permissions,
        phoneDialer: dialer,
        connectivity: connectivity,
        tonePlayer: tones,
        emergencyToPhoneDialer: false,
        engineBuilder: (systemId, config) => ce.CallEngine(
          ce.CallEngineConfig(
            socketBase: config.socketBase,
            credentialProvider: config.credentialProvider,
            iceServerProvider: config.iceServerProvider,
            connectivityMonitor: config.connectivityMonitor,
            audioRouteController: config.audioRouteController,
            noiseSuppressionController: config.noiseSuppressionController,
            mergeDelegate: config.mergeDelegate,
            mayComeBack: config.mayComeBack,
            mediaEngine: media,
            userAgentFactory: (uaCfg) {
              final ua = _FakeSipUa(uaCfg);
              localUas[systemId] = ua;
              return ua;
            },
            clock: config.clock,
            statisticsInterval: const Duration(hours: 1),
          ),
        ),
      );
      addTearDown(() async {
        await desktop.dispose();
        await localTelecom.dispose();
      });
      final s1 = _system('fernhill');
      await desktop.syncSystems(
        [s1],
        activeSystemId: 'fernhill',
        connectionFor: (_) async => _conn(s1, _FakeApiCaller()),
      );
      await _pumpMicrotasks();
      await desktop.call('201');
      await _pumpMicrotasks();
      await localUas['fernhill']!.sessions.single.simulateRemoteAnswer();
      await _pumpMicrotasks();
      expect(desktop.current?.microphoneChangedTo, isNull);

      media.watch!.set(['webcam']);
      await _pumpMicrotasks(12);
      expect(desktop.current?.microphoneChangedTo, 'Logitech C920');
      expect(desktop.current?.microphoneMissing, isFalse);
    });

    // The server's list readable, and a computer as it is: no country of
    // its own, and the list refused (403) to a person without route.view.
    for (final (label, readable, number) in [
      ('with the server\'s list', true, '112'),
      ('without the server\'s list or a country', false, '144'),
      ('without the server\'s list or a country, in another form', false, '00043 133'),
    ]) {
      test(
        'on a computer an emergency call is placed with the microphone off, says so and takes it later (P84, #1185) $label',
        () async {
          final localTelecom = tc.FakeTelecom();
          final localUas = <String, _FakeSipUa>{};
          final localNotices = <CallNotice>[];
          final desktop = MobileCallService(
            telecom: localTelecom,
            permissions: permissions,
            phoneDialer: readable ? dialer : FakePhoneDialer(countryIsoValue: null),
            connectivity: connectivity,
            tonePlayer: tones,
            emergencyToPhoneDialer: false,
            engineBuilder: (systemId, config) => ce.CallEngine(
              ce.CallEngineConfig(
                socketBase: config.socketBase,
                credentialProvider: config.credentialProvider,
                iceServerProvider: config.iceServerProvider,
                connectivityMonitor: config.connectivityMonitor,
                audioRouteController: config.audioRouteController,
                noiseSuppressionController: config.noiseSuppressionController,
                mergeDelegate: config.mergeDelegate,
                mayComeBack: config.mayComeBack,
                mediaEngine: media,
                userAgentFactory: (uaCfg) {
                  final ua = _FakeSipUa(uaCfg);
                  localUas[systemId] = ua;
                  return ua;
                },
                clock: config.clock,
                statisticsInterval: const Duration(hours: 1),
              ),
            ),
          );
          final sub = desktop.notices.listen(localNotices.add);
          addTearDown(() async {
            await sub.cancel();
            await desktop.dispose();
            await localTelecom.dispose();
          });
          final s1 = _system('fernhill');
          await desktop.syncSystems(
            [s1],
            activeSystemId: 'fernhill',
            connectionFor: (_) async => _conn(
              s1,
              _FakeApiCaller()
                ..emergencyNumbers = const ['110', '112']
                ..emergencyUnreachable = !readable,
            ),
          );
          await _pumpMicrotasks();

          // The microphone is off on this computer.
          permissions.microphone = PermissionState.denied;
          permissions.requestMicrophoneResult = PermissionState.denied;
          media.failMicWith = ce.CallEngineErrorCode.microphoneDenied;

          // Any other number is refused as before.
          await desktop.call('201');
          await _pumpMicrotasks();
          expect(localUas['fernhill']!.dialedTargets, isEmpty);
          expect(localNotices.where((n) => n.kind == CallNoticeKind.microphoneDenied), isNotEmpty);

          // The emergency number is placed, and stays up after the answer
          // without a microphone.
          localNotices.clear();
          await desktop.call(number);
          await _pumpMicrotasks();
          expect(localUas['fernhill']!.dialedTargets, hasLength(1));
          expect(localNotices.where((n) => n.kind == CallNoticeKind.microphoneDenied), isEmpty);
          final session = localUas['fernhill']!.sessions.single;
          await session.simulateRemoteAnswer();
          await _pumpMicrotasks();
          expect(desktop.current?.phase, CallPhase.active);
          expect(desktop.current?.microphoneMissing, isTrue);

          // The person turns it on: the call takes it.
          permissions.microphone = PermissionState.granted;
          media.failMicWith = null;
          desktop.openMicrophoneSettings();
          await _pumpMicrotasks();
          expect(desktop.current?.microphoneMissing, isFalse);
          expect(desktop.current?.phase, CallPhase.active);
        },
      );
    }

    test('on a computer the app rings itself while a call rings and nothing else runs', () async {
      final localTelecom = tc.FakeTelecom();
      final localUas = <String, _FakeSipUa>{};
      final localTones = FakeCallTonePlayer();
      var doNotDisturb = false;
      final desktop = MobileCallService(
        telecom: localTelecom,
        permissions: permissions,
        phoneDialer: dialer,
        connectivity: connectivity,
        tonePlayer: localTones,
        ringsItself: true,
        mayRing: () async => !doNotDisturb,
        engineBuilder: (systemId, config) => ce.CallEngine(
          ce.CallEngineConfig(
            socketBase: config.socketBase,
            credentialProvider: config.credentialProvider,
            iceServerProvider: config.iceServerProvider,
            connectivityMonitor: config.connectivityMonitor,
            audioRouteController: config.audioRouteController,
            noiseSuppressionController: config.noiseSuppressionController,
            mergeDelegate: config.mergeDelegate,
            mayComeBack: config.mayComeBack,
            mediaEngine: media,
            userAgentFactory: (uaCfg) {
              final ua = _FakeSipUa(uaCfg);
              localUas[systemId] = ua;
              return ua;
            },
            clock: config.clock,
            statisticsInterval: const Duration(hours: 1),
          ),
        ),
      );
      addTearDown(() async {
        await desktop.dispose();
        await localTelecom.dispose();
      });
      final s1 = _system('fernhill');
      await desktop.syncSystems(
        [s1],
        activeSystemId: 'fernhill',
        connectionFor: (_) async => _conn(s1, _FakeApiCaller()),
      );
      await _pumpMicrotasks();

      final first = localUas['fernhill']!.simulateIncoming(number: '202', displayName: 'Lea');
      await _pumpMicrotasks();
      expect(localTones.ringtonePlaying, isNotNull, reason: 'a computer has no call system that rings');
      first.simulateRemoteEnd(statusCode: 487, cause: 'cancelled');
      await _pumpMicrotasks();
      expect(localTones.ringtonePlaying, isNull, reason: 'the caller gave up');

      localUas['fernhill']!.simulateIncoming(number: '203', displayName: 'Lukas');
      await _pumpMicrotasks();
      expect(localTones.ringtonePlaying, isNotNull);
      desktop.answer();
      await _pumpMicrotasks();
      expect(localTones.ringtonePlaying, isNull, reason: 'answered');

      // A second call while talking does not ring over the call; the
      // call-waiting tone says it is there (#1289), until its caller gives up.
      final starts = localTones.ringtoneStarts;
      final second = localUas['fernhill']!.simulateIncoming(number: '202', displayName: 'Lea');
      await _pumpMicrotasks();
      expect(localTones.ringtoneStarts, starts);
      expect(localTones.callWaitingPlaying, isTrue, reason: 'a computer has no call system that plays it');
      second.simulateRemoteEnd(statusCode: 487, cause: 'cancelled');
      await _pumpMicrotasks();
      expect(localTones.callWaitingPlaying, isFalse, reason: 'the second caller gave up');
      expect(localTones.callWaitingOnce, isFalse);

      // Declined, it stops too.
      localUas['fernhill']!.simulateIncoming(number: '205', displayName: 'Jonas');
      await _pumpMicrotasks();
      expect(localTones.callWaitingPlaying, isTrue);
      desktop.decline();
      await _pumpMicrotasks();
      expect(localTones.callWaitingPlaying, isFalse, reason: 'declined');

      // Beside an emergency call it says so once and never rings, also while that one is still on its way out.
      desktop.hangUp();
      dialer.canDialResult = false;
      final rung = localTones.ringtoneStarts;
      final out = media.holdNextPeerConnection = Completer<void>();
      final emergency = desktop.call('112');
      await _pumpMicrotasks();
      expect(localUas['fernhill']!.dialedTargets, isEmpty);
      localUas['fernhill']!.simulateIncoming(number: '205', displayName: 'Jonas');
      await _pumpMicrotasks();
      expect((localTones.callWaitingPlaying, localTones.callWaitingOnce), (true, true));
      out.complete();
      await emergency;
      await _pumpMicrotasks();
      expect((localTones.callWaitingPlaying, localTones.callWaitingOnce), (true, true));
      expect(localTones.ringtoneStarts, rung);
      desktop.decline();
      await _pumpMicrotasks();

      // Under do not disturb the second call shows, silently.
      doNotDisturb = true;
      final third = localUas['fernhill']!.simulateIncoming(number: '206', displayName: 'Mira');
      await _pumpMicrotasks();
      expect(localTones.callWaitingPlaying, isFalse);
      doNotDisturb = false;
      desktop.hangUp();
      third.simulateRemoteEnd(statusCode: 487, cause: 'cancelled');
      await _pumpMicrotasks();

      // Do not disturb: the call shows, silently.
      doNotDisturb = true;
      localUas['fernhill']!.simulateIncoming(number: '204', displayName: 'Aylin');
      await _pumpMicrotasks();
      expect(desktop.current?.phase, CallPhase.incoming);
      expect(localTones.ringtonePlaying, isNull);
    });

    test('a computer plays the call-waiting tone through the app\'s own tone player (#1289)', () async {
      debugDefaultTargetPlatformOverride = TargetPlatform.linux;
      addTearDown(() => debugDefaultTargetPlatformOverride = null);
      final sound = _RecordedSound();
      final localTelecom = tc.FakeTelecom();
      final container = ProviderContainer(
        overrides: [
          soundPlayerProvider.overrideWithValue(sound),
          telecomProvider.overrideWithValue(localTelecom),
          preferencesProvider.overrideWithValue(MemoryPreferencesStore()),
        ],
      );
      addTearDown(container.dispose);
      // The tone player the app uses on a computer, as the app makes it.
      final productionTones = container.read(callTonePlayerProvider);
      final localUas = <String, _FakeSipUa>{};
      final desktop = MobileCallService(
        telecom: localTelecom,
        permissions: permissions,
        phoneDialer: dialer,
        connectivity: connectivity,
        tonePlayer: productionTones,
        ringsItself: true,
        engineBuilder: (systemId, config) => ce.CallEngine(
          ce.CallEngineConfig(
            socketBase: config.socketBase,
            credentialProvider: config.credentialProvider,
            iceServerProvider: config.iceServerProvider,
            connectivityMonitor: config.connectivityMonitor,
            audioRouteController: config.audioRouteController,
            noiseSuppressionController: config.noiseSuppressionController,
            mergeDelegate: config.mergeDelegate,
            mayComeBack: config.mayComeBack,
            mediaEngine: media,
            userAgentFactory: (uaCfg) {
              final ua = _FakeSipUa(uaCfg);
              localUas[systemId] = ua;
              return ua;
            },
            clock: config.clock,
            statisticsInterval: const Duration(hours: 1),
          ),
        ),
      );
      addTearDown(desktop.dispose);
      final s1 = _system('fernhill');
      await desktop.syncSystems(
        [s1],
        activeSystemId: 'fernhill',
        connectionFor: (_) async => _conn(s1, _FakeApiCaller()),
      );
      await _pumpMicrotasks();

      localUas['fernhill']!.simulateIncoming(number: '203', displayName: 'Lukas');
      await _pumpUntil(() => sound.played.isNotEmpty);
      desktop.answer();
      await _pumpMicrotasks();
      sound.played.clear();

      // A second call during the call: the call-waiting tone sounds.
      localUas['fernhill']!.simulateIncoming(number: '202', displayName: 'Lea');
      bool waiting() => sound.played.any((p) => p.endsWith('call_waiting.wav'));
      await _pumpUntil(waiting);
      expect(sound.played, contains(endsWith('call_waiting.wav')));
    });

    test('on a phone the call system rings, not the app', () async {
      final s1 = _system('fernhill');
      callers['fernhill'] = _FakeApiCaller();
      await sync([s1]);
      uas['fernhill']!.simulateIncoming(number: '202', displayName: 'Lea');
      await _pumpMicrotasks();
      expect(tones.ringtoneStarts, 0);
    });

    test('cold-start countryIso is awaited before emergency check and car outgoing call binds existing callId', () async {
      final isoCompleter = Completer<String?>();
      final delayedDialer = _DelayedCountryPhoneDialer(isoCompleter.future);
      final localTelecom = tc.FakeTelecom();
      final localUas = <String, _FakeSipUa>{};
      final localService = MobileCallService(
        telecom: localTelecom,
        permissions: permissions,
        phoneDialer: delayedDialer,
        connectivity: connectivity,
        tonePlayer: tones,
        engineBuilder: (systemId, config) => ce.CallEngine(
          ce.CallEngineConfig(
            socketBase: config.socketBase,
            credentialProvider: config.credentialProvider,
            iceServerProvider: config.iceServerProvider,
            connectivityMonitor: config.connectivityMonitor,
            audioRouteController: config.audioRouteController,
            noiseSuppressionController: config.noiseSuppressionController,
            mergeDelegate: config.mergeDelegate,
            mayComeBack: config.mayComeBack,
            mediaEngine: media,
            userAgentFactory: (uaCfg) {
              final ua = _FakeSipUa(uaCfg);
              localUas[systemId] = ua;
              return ua;
            },
            clock: config.clock,
            statisticsInterval: const Duration(hours: 1),
          ),
        ),
      );
      addTearDown(() async {
        await localService.dispose();
        await localTelecom.dispose();
      });

      final s1 = _system('fernhill');
      await localService.syncSystems(
        [s1],
        activeSystemId: 'fernhill',
        connectionFor: (_) async => _conn(s1, _FakeApiCaller()),
      );
      final callFuture = localService.call('999');
      await Future<void>.delayed(Duration.zero);
      expect(localUas['fernhill']?.dialedTargets ?? const <String>[], isEmpty);
      isoCompleter.complete('GB');
      await callFuture;
      expect(delayedDialer.openedNumbers, ['999']);
      expect(localUas['fernhill']?.dialedTargets ?? const <String>[], isEmpty);

      // Normal car / CallKit OutgoingCallStartedEvent reuses existing callId rather than opening a second Telecom call.
      await _pumpMicrotasks();
      localTelecom.simulateSystemOutgoingCall(callId: 'car-out-205', handle: '205');
      await _pumpMicrotasks();
      expect(localUas['fernhill']!.dialedTargets, ['205']);
      expect(localTelecom.activeCalls.map((c) => c.callId).toList(), ['car-out-205']);
    });

    test('permission denied blocks call cleanly without crashing or placing SIP INVITE', () async {
      final s1 = _system('fernhill');
      await sync([s1]);

      permissions.microphone = PermissionState.notDetermined;
      permissions.requestMicrophoneResult = PermissionState.denied;
      final prompted = <CallPermissionKind>[];
      service.onRequestPermission = (kind) async {
        prompted.add(kind);
        return true;
      };

      await service.call('201');
      await _pumpMicrotasks();

      expect(prompted, [CallPermissionKind.microphone]);
      expect(permissions.requestedMicrophoneCount, 1);
      expect(service.microphoneAllowed, isFalse);
      expect(uas['fernhill']!.dialedTargets, isEmpty);
      expect(notices.any((n) => n.kind == CallNoticeKind.microphoneDenied), isTrue);
    });

    test('outgoing call end to end: ringback, early media, proximity, audio routes, controls, quality report with 404 retry', () async {
      final s1 = _system('fernhill');
      final api = _FakeApiCaller()
        ..deviceId = 'dev-app-1'
        ..qualityFailuresRemaining = 2
        ..liveCalls = [
          <String, Object?>{
            'id': 'srv-call-1',
            'state': 'talking',
            'direction': 'internal',
            'department_id': '',
            'trunk_id': '',
            'emergency': false,
            'help_line': false,
            'from': <String, Object?>{
              'extension_id': 'ext-200',
              'extension': '200',
              'name': 'Clara',
              'device_id': 'dev-app-1',
              'number': '200',
              'trunk_id': '',
            },
            'to': <String, Object?>{
              'extension_id': 'ext-201',
              'extension': '201',
              'name': 'Jonas',
              'device_id': 'dev-201',
              'number': '201',
              'trunk_id': '',
            },
            'ringing_device_ids': <Object?>[],
            'started_at': now.toIso8601String(),
            'answered_at': now.toIso8601String(),
            'parties': <Object?>[],
            'on_hold': false,
            'trunk_name': '',
            'outcome': '',
            'ended_by': '',
          },
        ];
      callers['fernhill'] = api;
      await sync([s1]);

      await service.call('201');
      await _pumpMicrotasks();
      expect(service.current?.phase, CallPhase.outgoing);
      expect(telecom.activeCalls.length, 1);

      final session = uas['fernhill']!.sessions.single;
      session.simulateProgress(180);
      await _pumpMicrotasks();
      expect(tones.ringbackPlaying, isTrue);
      expect(service.current?.ringingOut, isTrue);

      // 183 early media stops local ringback.
      session.simulateProgress(183, sdp: 'v=0\r\nm=audio 9 UDP/TLS/RTP/SAVPF 111\r\n');
      await _pumpMicrotasks();
      expect(tones.ringbackPlaying, isFalse);

      // Answer -> connected, proximity enabled on earpiece.
      await session.simulateRemoteAnswer();
      await _pumpMicrotasks();
      expect(service.current?.phase, CallPhase.active);
      expect(telecom.activeCalls.single.state, tc.FakeCallState.active);
      expect(telecom.isProximityEnabled, isTrue);

      // Switch to speaker -> proximity turns OFF; back to earpiece -> ON; add Bluetooth/wired/car routes.
      telecom.simulateAudioRoutes(const [
        tc.AudioRoute(id: 'earpiece', name: 'Earpiece', type: tc.TelecomAudioRouteType.earpiece, isCurrent: true),
        tc.AudioRoute(id: 'speaker', name: 'Speaker', type: tc.TelecomAudioRouteType.speaker, isCurrent: false),
        tc.AudioRoute(id: 'bt-1', name: 'AirPods', type: tc.TelecomAudioRouteType.bluetooth, isCurrent: false),
        tc.AudioRoute(id: 'wired-1', name: 'USB-C', type: tc.TelecomAudioRouteType.wired, isCurrent: false),
        tc.AudioRoute(id: 'car-1', name: 'CarPlay', type: tc.TelecomAudioRouteType.car, isCurrent: false),
      ]);
      await _pumpMicrotasks();
      expect(service.current?.audioRouteItems.map((r) => r.kind), [
        CallAudioRouteKind.earpiece,
        CallAudioRouteKind.speaker,
        CallAudioRouteKind.bluetooth,
        CallAudioRouteKind.wired,
        CallAudioRouteKind.car,
      ]);
      service.setAudioRoute('speaker');
      await _pumpMicrotasks();
      expect(telecom.isProximityEnabled, isFalse);
      service.setAudioRoute('earpiece');
      await _pumpMicrotasks();
      expect(telecom.isProximityEnabled, isTrue);

      // Mute, DTMF, Hold, Resume, Noise suppression, Recording.
      service.setMuted(true);
      await _pumpMicrotasks();
      expect(service.current?.muted, isTrue);
      expect(telecom.activeCalls.single.muted, isTrue);

      // Muted, no sound goes out that could carry the keys: they go as SIP INFO (#3298)
      service.sendTone('5#');
      await _pumpUntil(() => session.sentDtmfInfo.length == 2);
      expect(session.sentDtmfInfo, ['5', '#']);
      expect(media.peerConnections.last.sentDtmf, isEmpty);
      expect(service.current?.muted, isTrue);
      service.setMuted(false);
      await _pumpMicrotasks();
      service.sendTone('7');
      await _pumpUntil(() => media.peerConnections.last.sentDtmf.isNotEmpty);
      expect(media.peerConnections.last.sentDtmf, ['7']);
      expect(session.sentDtmfInfo, hasLength(2));
      expect(telecom.dtmfTones, ['5#', '7'], reason: 'the person hears the keys');

      service.setHeld(true);
      await _pumpMicrotasks();
      expect(service.current?.phase, CallPhase.held);
      service.setHeld(false);
      await _pumpMicrotasks();
      expect(service.current?.phase, CallPhase.active);

      service.setNoiseSuppression(false);
      await _pumpMicrotasks();
      expect(service.current?.noiseSuppression, isFalse);
      expect(media.openedConfigs.last.noiseSuppression, isFalse);

      service.setRecording(true);
      await _pumpMicrotasks();
      expect(service.current?.recording, isTrue);

      // Hang up cleans up telecom & proximity.
      service.hangUp();
      await _pumpMicrotasks();
      expect(service.current, isNull);
      expect(telecom.activeCalls, isEmpty);
      expect(telecom.isProximityEnabled, isFalse);
    });

    test('busy and ended tones: busy far side, far side hangs up; none when the person hangs up', () async {
      final s1 = _system('fernhill');
      callers['fernhill'] = _FakeApiCaller()..deviceId = 'dev-app-1';
      await sync([s1]);

      // The far side is busy: the busy tone plays, ring-back stops.
      await service.call('201');
      await _pumpMicrotasks();
      final busy = uas['fernhill']!.sessions.last;
      busy.simulateProgress(180);
      await _pumpMicrotasks();
      expect(tones.ringbackPlaying, isTrue);
      busy.simulateRemoteEnd(statusCode: 486, cause: 'busy');
      await _pumpMicrotasks();
      expect(tones.ringbackPlaying, isFalse);
      expect(tones.endTones, [EndTone.busy]);

      // The far side hangs up a talking call: the call-ended tone plays.
      await service.call('202');
      await _pumpMicrotasks();
      final talk = uas['fernhill']!.sessions.last;
      await talk.simulateRemoteAnswer();
      await _pumpMicrotasks();
      talk.simulateRemoteEnd();
      await _pumpMicrotasks();
      expect(tones.endTones, [EndTone.busy, EndTone.ended]);

      // The person hangs up: no tone.
      await service.call('203');
      await _pumpMicrotasks();
      await uas['fernhill']!.sessions.last.simulateRemoteAnswer();
      await _pumpMicrotasks();
      service.hangUp();
      await _pumpMicrotasks();
      expect(tones.endTones, [EndTone.busy, EndTone.ended]);
    });

    test('ring preferences: the chosen ring tone as a file and the vibration setting reach the ringer', () async {
      // Its own telecom: the group's service writes its default ring tone to
      // the shared one whenever its file write finishes.
      final telecom = tc.FakeTelecom();
      final written = <RingToneChoice>[];
      final local = MobileCallService(
        telecom: telecom,
        permissions: permissions,
        phoneDialer: dialer,
        connectivity: connectivity,
        tonePlayer: tones,
        ringToneFile: (choice) async {
          written.add(choice);
          return '/tmp/neopbx-ring/${choice.name}.wav';
        },
      );
      addTearDown(local.dispose);
      await local.applySettings(const CallSettings(ringTone: RingToneChoice.classic, vibration: false));
      await _pumpMicrotasks();
      expect(written, contains(RingToneChoice.classic));
      expect(telecom.ringPreferences, (soundPath: '/tmp/neopbx-ring/classic.wav', vibrate: false));

      await local.applySettings(const CallSettings(ringTone: RingToneChoice.classic, vibration: true));
      await _pumpMicrotasks();
      expect(telecom.ringPreferences?.vibrate, isTrue);

      await local.applySettings(const CallSettings(ringTone: RingToneChoice.system, vibration: true));
      await _pumpMicrotasks();
      expect(telecom.ringPreferences, (soundPath: null, vibrate: true), reason: "the phone's own ring tone");
    });

    for (final platform in [TargetPlatform.linux, TargetPlatform.windows, TargetPlatform.macOS, TargetPlatform.iOS]) {
      test('ring preferences: no ring tone file is written on ${platform.name}, only Android plays one', () async {
        debugDefaultTargetPlatformOverride = platform;
        addTearDown(() => debugDefaultTargetPlatformOverride = null);
        final telecom = tc.FakeTelecom();
        final written = <RingToneChoice>[];
        final local = MobileCallService(
          telecom: telecom,
          permissions: permissions,
          phoneDialer: dialer,
          connectivity: connectivity,
          tonePlayer: tones,
          ringToneFile: (choice) async {
            written.add(choice);
            return '${choice.name}.wav';
          },
        );
        addTearDown(local.dispose);
        await local.applySettings(const CallSettings(ringTone: RingToneChoice.classic, vibration: false));
        await _pumpMicrotasks();
        expect(written, isEmpty);
        expect(telecom.ringPreferences, (soundPath: null, vibrate: false));
      });
    }

    test('ring preferences: a ring tone file still being written does not replace newer settings', () async {
      final telecom = tc.FakeTelecom();
      final pending = <RingToneChoice, Completer<String>>{};
      final local = MobileCallService(
        telecom: telecom,
        permissions: permissions,
        phoneDialer: dialer,
        connectivity: connectivity,
        tonePlayer: tones,
        ringToneFile: (choice) => (pending[choice] = Completer<String>()).future,
      );
      addTearDown(local.dispose);
      await _pumpMicrotasks();
      pending.values.where((c) => !c.isCompleted).forEach((c) => c.complete('/tmp/neopbx-ring/start.wav'));
      pending.clear();
      await _pumpMicrotasks();

      // The settings provider applies every change without waiting.
      final classic = local.applySettings(const CallSettings(ringTone: RingToneChoice.classic, vibration: false));
      await _pumpMicrotasks();
      expect(pending.keys, contains(RingToneChoice.classic));
      await local.applySettings(const CallSettings(ringTone: RingToneChoice.system, vibration: true));
      expect(telecom.ringPreferences, (soundPath: null, vibrate: true));

      pending[RingToneChoice.classic]!.complete('/tmp/neopbx-ring/classic.wav');
      await classic;
      expect(telecom.ringPreferences, (soundPath: null, vibrate: true), reason: 'the older write came in last');
    });

    test('incoming call failures: remote hangup records missed call; answeredElsewhere & decline do not; callWaiting=false rejects with 486', () async {
      final s1 = _system('fernhill');
      await sync([s1]);

      // 1. Remote hangup while ringing -> missed call + TelecomEndReason.unanswered.
      final miss = uas['fernhill']!.simulateIncoming(number: '202', displayName: 'Lea');
      await _pumpMicrotasks();
      final missTid = telecom.activeCalls.single.callId;
      miss.simulateRemoteEnd(statusCode: 487, cause: 'terminated');
      await _pumpMicrotasks();
      expect(missedCalls.length, 1);
      expect(missedCalls.single.$2.name, 'Lea');
      expect(telecom.calls[missTid]?.endReason, tc.TelecomEndReason.unanswered);

      // 2. Answered elsewhere -> NO missed call + TelecomEndReason.answeredElsewhere.
      final elsewhere = uas['fernhill']!.simulateIncoming(number: '203', displayName: 'Lukas');
      await _pumpMicrotasks();
      final elseTid = telecom.activeCalls.single.callId;
      elsewhere.simulateRemoteEnd(statusCode: 487, cause: 'canceled', answeredElsewhere: true);
      await _pumpMicrotasks();
      expect(missedCalls.length, 1);
      expect(telecom.calls[elseTid]?.endReason, tc.TelecomEndReason.answeredElsewhere);

      // 3. Call settings applied: showInPhoneCallList=false, callWaiting=false, vibration=false.
      await service.applySettings(const CallSettings(showInPhoneCallList: false, callWaiting: false, vibration: false));
      expect(telecom.config.includesCallsInRecents, isFalse);

      // First incoming answered -> second incoming rejected with 486 Busy Here (NOT 603).
      final vibBefore = vibrateCount;
      final first = uas['fernhill']!.simulateIncoming(number: '201', displayName: 'Jonas');
      await _pumpMicrotasks();
      expect(vibrateCount, vibBefore); // vibration off!
      service.answer();
      await _pumpMicrotasks();
      expect(service.current?.phase, CallPhase.active);

      final second = uas['fernhill']!.simulateIncoming(number: '204', displayName: 'Mira');
      await _pumpMicrotasks();
      expect(second.hungUp, isTrue);
      expect(second.lastRejectStatus, 486);
      expect(service.current?.party.number, '201');
      expect(first.hungUp, isFalse);
    });

    test('Record and Move follow what the server can do, and a device that registers mid-call brings Move', () async {
      Map<String, Object?> device(String id, String name, String kind, {required bool registered}) => <String, Object?>{
        'id': id,
        'name': name,
        'kind': kind,
        'client_kind': kind == 'app' ? 'mobile' : 'desktop',
        'own': true,
        'enabled': true,
        'registered': registered,
        'created_at': now.toIso8601String(),
      };
      final api = _FakeApiCaller()
        ..deviceId = 'dev-app-1'
        ..featureRecord = true
        ..featureMove = true
        ..ownDevices = [
          device('dev-app-1', 'Phone app on Pixel 8', 'app', registered: true),
          device('dev-desk-2', 'Desktop app', 'web', registered: false),
        ];
      callers['fernhill'] = api;
      await sync([_system('fernhill')]);

      // Ringing out: the server records and moves calls, so both keys are
      // there (the screen dims them until the call is answered).
      await service.call('201');
      await _pumpMicrotasks();
      expect(service.current?.phase, CallPhase.outgoing);
      expect(service.current?.recordAllowed, isTrue);
      expect(service.current?.moveAllowed, isTrue);
      expect(service.current?.devices.any((d) => !d.current), isFalse);

      // The desktop app registers during the call: Move this call has a place to go.
      await uas['fernhill']!.sessions.last.simulateRemoteAnswer();
      await _pumpMicrotasks();
      expect(service.current?.devices.any((d) => !d.current), isFalse);
      api.ownDevices = [
        device('dev-app-1', 'Phone app on Pixel 8', 'app', registered: true),
        device('dev-desk-2', 'Desktop app', 'web', registered: true),
      ];
      service.handleLiveMessage(
        'fernhill',
        LiveMessage('device.registration', now, const {'type': 'device.registration'}),
      );
      await _pumpMicrotasks();
      expect(service.current?.devices.where((d) => !d.current).map((d) => d.id), ['dev-desk-2']);
    });

    test('a server that does not record or move calls gets neither key', () async {
      final api = _FakeApiCaller()
        ..deviceId = 'dev-app-1'
        ..featureRecord = false
        ..featureMove = false;
      callers['fernhill'] = api;
      await sync([_system('fernhill')]);
      await service.call('201');
      await _pumpMicrotasks();
      await uas['fernhill']!.sessions.last.simulateRemoteAnswer();
      await _pumpMicrotasks();
      expect(service.current?.phase, CallPhase.active);
      expect(service.current?.recordAllowed, isFalse);
      expect(service.current?.moveAllowed, isFalse);
    });

    test('Take as fax: offered on an answered call from outside, and asks the server for it', () async {
      final api = _FakeApiCaller()
        ..deviceId = 'dev-app-1'
        ..ownCalls = [ownCall(id: 'srv-fax-1', number: '201')];
      callers['fernhill'] = api;
      await sync([_system('fernhill')]);
      await service.call('201');
      await _pumpMicrotasks();
      await uas['fernhill']!.sessions.last.simulateRemoteAnswer();
      service.handleLiveMessage('fernhill', LiveMessage('call.answered', now, const {'type': 'call.answered'}));
      await _pumpMicrotasks();
      expect(service.current?.phase, CallPhase.active);
      expect(service.current?.takeFaxAllowed, isTrue);
      expect(service.current?.fax, isNull);
      // A second press while the first request runs asks nothing more.
      service.takeAsFax();
      service.takeAsFax();
      await _pumpMicrotasks();
      expect(api.requests.where((r) => r.method == 'POST' && r.path == '/api/calls/srv-fax-1/fax'), hasLength(1));
    });

    group('a call that rings while the phone changes its network (#3346)', () {
      late _FakeApiCaller api;
      late _FakeSipSession ring;

      Future<void> rings({bool listed = true}) async {
        api = _FakeApiCaller()
          ..deviceId = 'dev-app-1'
          ..ownCalls = [if (listed) ownCall(id: 'srv-1', number: '201')];
        callers['fernhill'] = api;
        await sync([_system('fernhill')]);
        ring = uas['fernhill']!.simulateIncoming(number: '201', serverCallId: 'srv-1');
        await _pumpMicrotasks();
        expect(service.current?.phase, CallPhase.incoming);
        uas['fernhill']!.simulateSocketDrop();
        await _pumpMicrotasks();
      }

      Future<void> back({required bool rings, bool again = true}) async {
        if (again) uas['fernhill']!.onRegistered?.call();
        // Longer than all looks take, and as long as a busy machine needs
        for (var i = 0; i < (rings ? 5 : 200) && service.current != null; i++) {
          await Future<void>.delayed(const Duration(milliseconds: 20));
        }
        expect(ring.hungUp, !rings);
        expect(service.current?.phase, rings ? CallPhase.incoming : null);
      }

      test('ends when the server no longer has it, as a missed one', () async {
        await rings();
        api.ownCalls = [];
        await back(rings: false);
        // Never as a refusal, which would end it on the person's other devices
        expect(ring.lastRejectStatus, 480);
        expect(telecom.calls.values.single.endReason, tc.TelecomEndReason.unanswered);
      });

      test('ends too when the first looks fail', () async {
        await rings();
        api
          ..ownCalls = []
          ..failOwnCalls = 3;
        await back(rings: false);
      });

      test('rings on while the server has it, also when one look misses it', () async {
        await rings();
        await back(rings: true);
        uas['fernhill']!.simulateSocketDrop();
        await _pumpMicrotasks();
        // The read at the registration, and the first look
        api.missOwnCalls = 2;
        await back(rings: true);
        expect(api.missOwnCalls, 0);
      });

      test('ends also when the caller gives up later and nothing says so', () async {
        await rings();
        await back(rings: true);
        api.ownCalls = [];
        await back(rings: false, again: false);
      });

      test('rings on when the server never listed it', () async {
        await rings(listed: false);
        await back(rings: true);
      });

      test('ends at once when the server lists others and not this one', () async {
        await rings();
        api.ownCalls = [ownCall(id: 'srv-2', number: '202')];
        final watch = Stopwatch()..start();
        await back(rings: false);
        expect(ring.lastRejectStatus, 480);
        expect(api.ownCallReads, lessThan(15), reason: '${watch.elapsed}');
      });

      test('rings on while a server that just started lists no calls', () async {
        await rings();
        // The registration's read, a few looks, then the call again
        api.missOwnCalls = 6;
        await back(rings: true);
        expect(api.missOwnCalls, 0);
      });

      for (final (after, event) in [
        ('a failed look', () => api.failOwnCalls = 1),
        ('another connection', () => uas['fernhill']!.onStep?.call(ce.SipStep.socketOpen, 1, null)),
      ]) {
        test('an empty list counts anew after $after', () async {
          await rings();
          api.ownCalls = [];
          uas['fernhill']!.onRegistered?.call();
          // Each time before the list was empty for long enough (75 ms)
          for (var i = 0; i < 12; i++) {
            await Future<void>.delayed(const Duration(milliseconds: 25));
            event();
          }
          expect(ring.hungUp, isFalse);
          await back(rings: false, again: false);
        });
      }

      test('nothing is looked at while the server restarts', () async {
        await rings();
        await back(rings: true);
        uas['fernhill']!.simulateServerRestart();
        await Future<void>.delayed(const Duration(milliseconds: 40));
        final reads = api.ownCallReads;
        api.ownCalls = [];
        await Future<void>.delayed(const Duration(milliseconds: 200));
        expect(api.ownCallReads, reads);
        expect(ring.hungUp, isFalse);
        uas['fernhill']!.onStep?.call(ce.SipStep.registerAnswer, 1, 200);
        await back(rings: false, again: false);
      });

      test('what may be the emergency service calling back rings on', () async {
        api = _FakeApiCaller()
          ..deviceId = 'dev-app-1'
          ..ownCalls = [
            {...ownCall(id: 'srv-1', number: '201'), 'may_be_callback': true},
          ];
        callers['fernhill'] = api;
        await sync([_system('fernhill')]);
        ring = uas['fernhill']!.simulateIncoming(number: '201', serverCallId: 'srv-1');
        await _pumpMicrotasks();
        uas['fernhill']!.simulateSocketDrop();
        api.ownCalls = [ownCall(id: 'srv-2', number: '202')];
        await back(rings: true);
      });

      test('two registrations in a row look once', () async {
        await rings();
        final gate = api.ownCallsGate = Completer<void>();
        final reads = api.ownCallReads;
        uas['fernhill']!.onRegistered?.call();
        await _pumpMicrotasks();
        uas['fernhill']!.simulateSocketDrop();
        await _pumpMicrotasks();
        uas['fernhill']!.onRegistered?.call();
        await Future<void>.delayed(const Duration(milliseconds: 60));
        // Two reads at the registrations, and one look that waits for its answer
        expect(api.ownCallReads - reads, 3);
        gate.complete();
        await back(rings: true, again: false);
      });
    });

    test('calls the server could not list are asked for again, so none stays that ended meanwhile (#3346)', () async {
      await service.dispose();
      service = build(ownCallsAgain: const Duration(milliseconds: 5));
      final api = _FakeApiCaller()
        ..deviceId = 'dev-app-1'
        ..ownCalls = [ownCall(id: 'srv-1', number: '201')];
      callers['fernhill'] = api;
      await sync([_system('fernhill')]);
      api
        ..ownCalls = []
        ..failOwnCalls = 3;
      final reads = api.ownCallReads;
      service.handleLiveMessage('fernhill', LiveMessage('call.ended', now, const {'type': 'call.ended'}));
      for (var i = 0; i < 200 && api.ownCallReads < reads + 4; i++) {
        await Future<void>.delayed(const Duration(milliseconds: 5));
      }
      await Future<void>.delayed(const Duration(milliseconds: 60));
      expect(api.ownCallReads, reads + 4);
    });

    Map<String, Object?> called(String number, String name) => {
      'extension_id': '',
      'extension': number,
      'name': name,
      'device_id': '',
      'number': number,
      'trunk_id': '',
    };

    test('a waiting call says the line of its own phone system, and calls of two cannot be joined', () async {
      callers['fernhill'] = _FakeApiCaller()
        ..deviceId = 'dev-app-1'
        ..ownCalls = [
          {...ownCall(id: 'srv-1', number: '201'), 'called': called('700', 'Sales')},
        ];
      callers['branch'] = _FakeApiCaller()
        ..deviceId = 'dev-app-2'
        ..ownCalls = [
          {...ownCall(id: 'srv-2', number: '305'), 'state': 'ringing', 'called': called('800', 'Support')},
        ];
      await sync([
        _system('fernhill', host: 'pbx1.fernhill.example'),
        _system('branch', host: 'pbx2.fernhill.example'),
      ], activeId: 'fernhill');
      uas['fernhill']!.simulateIncoming(number: '201', serverCallId: 'srv-1');
      await _pumpMicrotasks();
      service.answer();
      await _pumpMicrotasks();
      uas['branch']!.simulateIncoming(number: '305', serverCallId: 'srv-2');
      await _pumpMicrotasks();
      expect(service.current?.line, 'Sales');
      expect(service.current?.waitingLine, 'Support');
      service.holdAndAnswer();
      await _pumpMicrotasks();
      expect(service.current?.onHoldCall?.number, '201');
      expect(service.current?.joinAllowed, isFalse);
    });

    test('a ringing call says which queue or which former extension it came in on (#2881)', () async {
      callers['fernhill'] = _FakeApiCaller()
        ..deviceId = 'dev-app-1'
        ..ownCalls = [
          {...ownCall(id: 'srv-1'), 'state': 'ringing', 'device_id': '', 'called': called('201', '')},
          {...ownCall(id: 'srv-2'), 'state': 'ringing', 'device_id': '', 'called': called('800', 'Support')},
          {...ownCall(id: 'srv-3'), 'state': 'ringing', 'device_id': '', 'called': null},
        ];
      await sync([_system('fernhill')]);
      for (final (id, line) in [('srv-1', '201'), ('srv-2', 'Support'), ('srv-3', null)]) {
        uas['fernhill']!.simulateIncoming(number: '+493023125417', serverCallId: id);
        await _pumpMicrotasks();
        expect(service.current?.line, line);
        service.decline();
        await _pumpMicrotasks();
      }
    });

    test('a door on the call opens once per press, and a refusal is said (#1197)', () async {
      final door = {'extension_id': '21', 'name': 'Front door', 'can_open': true, 'camera': true};
      final api = _FakeApiCaller()
        ..deviceId = 'dev-app-1'
        ..ownCalls = [
          {...ownCall(id: 'srv-door-1', number: '211'), 'door': door},
        ];
      callers['fernhill'] = api;
      await sync([_system('fernhill')]);
      await service.call('211');
      await _pumpMicrotasks();
      await uas['fernhill']!.sessions.last.simulateRemoteAnswer();
      service.handleLiveMessage('fernhill', LiveMessage('call.answered', now, const {'type': 'call.answered'}));
      await _pumpMicrotasks();
      expect(service.current?.door?.name, 'Front door');
      expect(service.current?.door?.state, CallDoorState.shut);
      service.openDoor();
      service.openDoor();
      await _pumpMicrotasks();
      final opened = api.requests.where((r) => r.method == 'POST' && r.path == '/api/calls/srv-door-1/door/open');
      expect(opened, hasLength(1));
      expect(service.current?.door?.state, CallDoorState.opened);
    });

    test('a door that does not open says why (#1197)', () async {
      final api = _FakeApiCaller()
        ..deviceId = 'dev-app-1'
        ..openDoorError = const ApiException(ApiFailure.refused, status: 409, message: 'No code is set for this door.')
        ..ownCalls = [
          {
            ...ownCall(id: 'srv-door-2', number: '211'),
            'door': {'extension_id': '21', 'name': 'Front door', 'can_open': true, 'camera': false},
          },
        ];
      callers['fernhill'] = api;
      final said = <CallNotice>[];
      final sub = service.notices.listen(said.add);
      await sync([_system('fernhill')]);
      await service.call('211');
      await _pumpMicrotasks();
      await uas['fernhill']!.sessions.last.simulateRemoteAnswer();
      service.handleLiveMessage('fernhill', LiveMessage('call.answered', now, const {'type': 'call.answered'}));
      await _pumpMicrotasks();
      service.openDoor();
      await _pumpMicrotasks();
      expect(service.current?.door?.state, CallDoorState.shut);
      expect(said.where((n) => n.kind == CallNoticeKind.doorNotOpened).single.detail, 'No code is set for this door.');
      await sub.cancel();
    });

    for (final kept in [true, false]) {
      test(
        kept
            ? 'a call back of the emergency service goes on past the end of the session, alone, until the hang-up (#3183)'
            : 'an answered call the server does not keep ends with the session (#3183)',
        () async {
          callers['fernhill'] = _FakeApiCaller()
            ..deviceId = 'dev-app-1'
            ..ownCalls = [
              {
                ...ownCall(id: 'srv-back-9', number: '+4930112'),
                'direction': 'inbound',
                'may_be_callback': true,
                if (kept) 'outlives_session': true,
              },
            ];
          dialer.canDialResult = false;
          await sync([_system('fernhill')]);
          final ua = uas['fernhill']!;
          final back = ua.simulateIncoming(number: '+4930112', serverCallId: 'srv-back-9');
          await _pumpMicrotasks();
          service.answer();
          await _pumpMicrotasks();
          service.handleLiveMessage('fernhill', LiveMessage('call.answered', now, const {'type': 'call.answered'}));
          await _pumpMicrotasks();
          expect(service.current?.phase, CallPhase.active);
          expect(service.emergencyUpOn('fernhill'), kept);
          expect(service.systemsInCall, kept ? isEmpty : {'fernhill'});
          final ringing = ua.simulateIncoming(number: '201', displayName: 'Anna Weber', serverCallId: 'srv-10');
          await _pumpMicrotasks();

          await sync([_system('fernhill', signedIn: false)]);
          await _pumpMicrotasks();
          expect(ua.stopped, !kept);
          if (!kept) return;
          expect(back.hungUp, isFalse);
          expect(ringing.lastRejectStatus, 480);
          expect(service.current?.signInAfterCall, isTrue);

          service.hangUp();
          await _pumpMicrotasks();
          await Future<void>.delayed(const Duration(milliseconds: 50));
          expect(back.hungUp, isTrue);
          expect(ua.stopped, isTrue);
          expect(service.emergencyUpOn('fernhill'), isFalse);
        },
      );
    }

    test('a colleague in do not disturb is added to a possible call-back by the phone system (#2690)', () async {
      final api = _FakeApiCaller()
        ..deviceId = 'dev-app-1'
        ..ownCalls = [
          {...ownCall(id: 'srv-back-1', number: '201'), 'may_be_callback': true},
        ];
      callers['fernhill'] = api;
      await sync([_system('fernhill')]);
      await service.call('201');
      await _pumpMicrotasks();
      await uas['fernhill']!.sessions.last.simulateRemoteAnswer();
      service.handleLiveMessage('fernhill', LiveMessage('call.answered', now, const {'type': 'call.answered'}));
      await _pumpMicrotasks();
      expect(service.current?.mayBeCallBack, isTrue);

      final told = <CallNotice>[];
      final sub = service.notices.listen(told.add);
      addTearDown(sub.cancel);
      final calls = uas['fernhill']!.sessions.length;
      service.addPerson('203', name: 'Lukas Meyer', quiet: true);
      await _pumpMicrotasks();
      expect(api.requests.where((r) => r.method == 'POST' && r.path == '/api/calls/srv-back-1/add'), hasLength(1));
      expect(uas['fernhill']!.sessions, hasLength(calls), reason: 'no call from here: it would not ring them');
      LiveMessage change(String state, String reason) => LiveMessage('call.changed', now, {
        'type': 'call.changed',
        'call': <String, Object?>{
          'id': 'srv-back-1',
          'adding': <String, Object?>{'state': state, 'reason': reason},
        },
      });
      service.handleLiveMessage('fernhill', change('ringing', ''));
      service.handleLiveMessage('fernhill', change('failed', 'no_answer'));
      service.handleLiveMessage('fernhill', change('failed', 'no_answer'));
      await _pumpMicrotasks();
      expect(told.map((n) => (n.kind, n.targetName)), [
        (CallNoticeKind.addRinging, 'Lukas Meyer'),
        (CallNoticeKind.addNoAnswer, 'Lukas Meyer'),
      ]);
    });

    test('two calls from this phone to one number: the Call-ID of its INVITE tells which (#761)', () async {
      final api = _FakeApiCaller()..deviceId = 'dev-app-1';
      callers['fernhill'] = api;
      await sync([_system('fernhill')]);
      await service.call('201');
      await _pumpMicrotasks();
      final session = uas['fernhill']!.sessions.last;
      // The other call to 201 comes first, as the older one would.
      api.ownCalls = [
        ownCall(id: 'srv-other', number: '201', sipCallId: 'other-invite@pixel'),
        ownCall(id: 'srv-mine', number: '201', sipCallId: session.id),
      ];
      await session.simulateRemoteAnswer();
      service.handleLiveMessage('fernhill', LiveMessage('call.answered', now, const {'type': 'call.answered'}));
      await _pumpMicrotasks();
      expect(service.current?.takeFaxAllowed, isTrue);
      service.takeAsFax();
      await _pumpMicrotasks();
      expect(api.requests.where((r) => r.method == 'POST' && r.path.endsWith('/fax')).map((r) => r.path), [
        '/api/calls/srv-mine/fax',
      ]);
    });

    // A number only the server knows as an emergency number, such as 9112 with
    // an outside line: the server says it on the person's own call, and the
    // two minutes Android gives a call that nobody answers do not end it (#3167).
    for (final event in [true, false]) {
      test(
        'the server says that a call is an emergency call, ${event ? 'with an event' : 'read as it rings'}',
        () async {
          final api = _FakeApiCaller()..emergencyNumbers = const ['110', '112'];
          final (phone, localDialer, localUas, _) = await phoneIn('DE', {'fernhill': api});
          void changed(String type) =>
              phone.handleLiveMessage('fernhill', LiveMessage(type, now, <String, Object?>{'type': type}));

          await phone.call('9112');
          await _pumpMicrotasks();
          final session = localUas['fernhill']!.sessions.last;
          final listed = abroadTelecom.calls.values.last;
          // Another call of the person is one, this phone's is not
          api.ownCalls = [
            {...ownCall(id: 'srv-other', number: '112', sipCallId: 'other-invite@pixel'), 'emergency': true},
            {...ownCall(id: 'srv-mine', number: '9112', sipCallId: session.id), 'state': 'routing'},
          ];
          changed('call.started');
          await _pumpMicrotasks();
          expect(listed.goesOnWhenRefused, isFalse);

          api.ownCalls = [
            {...ownCall(id: 'srv-mine', number: '9112', sipCallId: session.id), 'state': 'ringing', 'emergency': true},
          ];
          if (event) {
            changed('call.ringing');
          } else {
            session.simulateRemoteEnd();
            await _pumpMicrotasks();
            api.ownCalls = [];
            await phone.call('9112');
            await _pumpMicrotasks();
            final next = localUas['fernhill']!.sessions.last;
            api.ownCalls = [
              {...ownCall(id: 'srv-next', number: '9112', sipCallId: next.id), 'state': 'ringing', 'emergency': true},
            ];
            next.simulateProgress(180);
          }
          await _pumpMicrotasks();
          final (last, call) = (localUas['fernhill']!.sessions.last, abroadTelecom.calls.values.last);
          expect(call.goesOnWhenRefused, isTrue);
          expect(localDialer.openedNumbers, isEmpty);
          abroadTelecom.simulateSystemEnd(call.callId, reason: tc.TelecomEndReason.failed);
          await _pumpMicrotasks();
          expect(last.hungUp, isFalse);
        },
      );
    }

    const looks = [Duration(milliseconds: 20), Duration(milliseconds: 20), Duration(milliseconds: 20)];

    test('a call that never rings is looked up again after a failed read, until the server knows it (#3167)', () async {
      final api = _FakeApiCaller()..emergencyNumbers = const ['110', '112'];
      final (phone, _, localUas, _) = await phoneIn('DE', {'fernhill': api}, readAgain: looks);
      int reads() => api.requests.where((r) => r.path == '/api/me/calls').length;

      // Never known: a few looks, and the call goes on as it is
      final before = reads();
      await phone.call('9112');
      await _pumpUntil(() => reads() >= before + looks.length);
      await Future<void>.delayed(const Duration(milliseconds: 150));
      expect(reads(), before + looks.length);
      expect(abroadTelecom.calls.values.last.goesOnWhenRefused, isFalse);
      expect(localUas['fernhill']!.sessions.last.hungUp, isFalse);
      localUas['fernhill']!.sessions.last.simulateRemoteEnd();
      await _pumpMicrotasks();

      // The first look fails, the second finds it, and there is no third
      final then = reads();
      await phone.call('9112');
      final call = abroadTelecom.calls.values.last;
      api
        ..failOwnCalls = 1
        ..ownCalls = [
          {
            ...ownCall(id: 'srv-mine', number: '9112', sipCallId: localUas['fernhill']!.sessions.last.id),
            'state': 'ringing',
            'emergency': true,
          },
        ];
      await _pumpUntil(() => call.goesOnWhenRefused);
      await Future<void>.delayed(const Duration(milliseconds: 150));
      expect(call.goesOnWhenRefused, isTrue);
      expect(reads(), then + 2);
    });

    test('the server says it while a call from a car is still being placed (#3167)', () async {
      final api = _FakeApiCaller()..emergencyNumbers = const ['110', '112'];
      final (phone, _, localUas, _) = await phoneIn('DE', {'fernhill': api}, readAgain: const []);
      final ua = localUas['fernhill']!..inviteSent = Completer<void>();
      abroadTelecom.simulateSystemOutgoingCall(callId: 'car', handle: '9112');
      await _pumpUntil(() => ua.sessions.isNotEmpty);
      api.ownCalls = [
        {
          ...ownCall(id: 'srv-car', number: '9112', sipCallId: ua.sessions.last.id),
          'state': 'ringing',
          'emergency': true,
        },
      ];
      phone.handleLiveMessage('fernhill', LiveMessage('call.ringing', now, const {'type': 'call.ringing'}));
      await _pumpMicrotasks();
      expect(abroadTelecom.calls['car']!.goesOnWhenRefused, isFalse);
      ua.inviteSent!.complete();
      await _pumpMicrotasks();
      expect(abroadTelecom.calls['car']!.goesOnWhenRefused, isTrue);
    });

    test('without the Call-ID, as from an older server, the app does not guess which call is one', () async {
      final api = _FakeApiCaller()..emergencyNumbers = const ['110', '112'];
      final (phone, _, localUas, _) = await phoneIn('DE', {'fernhill': api});
      await phone.call('9112');
      await _pumpMicrotasks();
      final session = localUas['fernhill']!.sessions.last;
      api.ownCalls = [
        {...ownCall(id: 'srv-old', number: '9112'), 'emergency': true},
      ];
      session.simulateProgress(180);
      await _pumpMicrotasks();
      expect(abroadTelecom.calls.values.last.goesOnWhenRefused, isFalse);
      await session.simulateRemoteAnswer();
      await _pumpMicrotasks();
      expect(phone.current?.phase, CallPhase.active);
    });

    test('Take as fax is not offered on a call on hold', () async {
      final api = _FakeApiCaller()
        ..deviceId = 'dev-app-1'
        ..ownCalls = [ownCall(id: 'srv-fax-4', number: '201')];
      callers['fernhill'] = api;
      await sync([_system('fernhill')]);
      await service.call('201');
      await _pumpMicrotasks();
      await uas['fernhill']!.sessions.last.simulateRemoteAnswer();
      service.handleLiveMessage('fernhill', LiveMessage('call.answered', now, const {'type': 'call.answered'}));
      await _pumpMicrotasks();
      expect(service.current?.takeFaxAllowed, isTrue);
      service.setHeld(true);
      await _pumpMicrotasks();
      expect(service.current?.phase, CallPhase.held);
      expect(service.current?.takeFaxAllowed, isFalse);
    });

    test('Take as fax is not offered for a colleague', () async {
      final api = _FakeApiCaller()
        ..deviceId = 'dev-app-1'
        ..ownCalls = [ownCall(id: 'srv-fax-2', extension: '201', trunk: '', number: '201')];
      callers['fernhill'] = api;
      await sync([_system('fernhill')]);
      await service.call('201');
      await _pumpMicrotasks();
      await uas['fernhill']!.sessions.last.simulateRemoteAnswer();
      service.handleLiveMessage('fernhill', LiveMessage('call.answered', now, const {'type': 'call.answered'}));
      await _pumpMicrotasks();
      expect(service.current?.phase, CallPhase.active);
      expect(service.current?.takeFaxAllowed, isFalse);
    });

    test('a call that became a fax shows as one, with its box and page', () async {
      final api = _FakeApiCaller()
        ..deviceId = 'dev-app-1'
        ..faxBoxes = {'7': 'Clara Fernhill'}
        ..ownCalls = [ownCall(id: 'srv-fax-3', number: '201')];
      callers['fernhill'] = api;
      await sync([_system('fernhill')]);
      await service.call('201');
      await _pumpMicrotasks();
      await uas['fernhill']!.sessions.last.simulateRemoteAnswer();
      await _pumpMicrotasks();
      api.ownCalls = [
        ownCall(
          id: 'srv-fax-3',
          number: '201',
          fax: <String, Object?>{
            'box_id': '7',
            'direction': 'in',
            'stage': 'connected',
            'page': 2,
            'pages_done': 1,
            'page_count': 0,
            'rate_bps': 9600,
            't38': true,
          },
        ),
      ];
      service.handleLiveMessage('fernhill', LiveMessage('call.fax', now, const {'type': 'call.fax'}));
      // The box's name comes with a request of its own.
      for (var i = 0; i < 50 && (service.current?.fax?.boxName ?? '').isEmpty; i++) {
        await _pumpMicrotasks();
      }
      final fax = service.current?.fax;
      expect(fax, isNotNull);
      expect(fax!.incoming, isTrue);
      expect(fax.page, 2);
      expect(fax.boxName, 'Clara Fernhill');
      expect(service.current?.takeFaxAllowed, isFalse, reason: 'a fax is a fax already');
    });

    test('second call swap, join, ask-first transfer, move call, take call, and hangup while reconnecting', () async {
      final s1 = _system('fernhill');
      final api = _FakeApiCaller()
        ..deviceId = 'dev-app-1'
        ..ownDevices = [
          <String, Object?>{
            'id': 'dev-app-1',
            'name': 'Phone app on Pixel 8',
            'kind': 'app',
            'client_kind': 'mobile',
            'own': true,
            'enabled': true,
            'registered': true,
            'created_at': now.toIso8601String(),
          },
          <String, Object?>{
            'id': 'dev-desk-2',
            'name': 'Desktop app',
            'kind': 'web',
            'client_kind': 'desktop',
            'own': true,
            'enabled': true,
            'registered': true,
            'created_at': now.toIso8601String(),
          },
        ];
      callers['fernhill'] = api;
      await sync([s1]);

      // Start first call and answer.
      await service.call('201');
      await _pumpMicrotasks();
      final sA = uas['fernhill']!.sessions.last;
      await sA.simulateRemoteAnswer();
      await _pumpMicrotasks();

      // Transfer -> Ask first places consult call to 203 while 201 waits on hold.
      service.transfer('203', askFirst: true);
      await _pumpMicrotasks();
      final sB = uas['fernhill']!.sessions.last;
      await sB.simulateRemoteAnswer();
      await _pumpMicrotasks();

      expect(service.current?.consulting, isTrue);
      expect(service.current?.onHoldCall?.number, '201');
      expect(service.current?.party.number, '203');
      final second = service.current?.id;

      // Swap switches active and held calls (and does not feedback-loop through Telecom).
      service.swap();
      await _pumpMicrotasks();
      expect(service.current?.party.number, '201');
      expect(service.current?.onHoldCall?.number, '203');
      // Each call has an id of its own, by which its sheets know it (#3345)
      expect(service.current?.id, isNotEmpty);
      expect(service.current?.id, isNot(second));

      // System-originated swap (from CallKit / Android Telecom) also swaps cleanly back.
      final tid201 = telecom.activeCalls.firstWhere((c) => c.handle == '201').callId;
      final tid203 = telecom.activeCalls.firstWhere((c) => c.handle == '203').callId;
      telecom.simulateSystemSwap(activeCallId: tid201, heldCallId: tid203);
      await _pumpMicrotasks();
      expect(service.current?.party.number, '203');
      expect(service.current?.onHoldCall?.number, '201');
      expect(service.current?.id, second);

      // Swap back to 201 active before joining.
      service.swap();
      await _pumpMicrotasks();
      expect(service.current?.party.number, '201');

      // Join invokes POST /api/calls/{id}/merge.
      api.liveCalls = [
        <String, Object?>{
          'id': 'srv-201',
          'state': 'talking',
          'direction': 'internal',
          'department_id': '',
          'trunk_id': '',
          'emergency': false,
          'help_line': false,
          'from': <String, Object?>{
            'extension_id': 'ext-200',
            'extension': '200',
            'name': 'Clara',
            'device_id': 'dev-app-1',
            'number': '200',
            'trunk_id': '',
          },
          'to': <String, Object?>{
            'extension_id': 'ext-201',
            'extension': '201',
            'name': 'Jonas',
            'device_id': 'dev-201',
            'number': '201',
            'trunk_id': '',
          },
          'ringing_device_ids': <Object?>[],
          'started_at': now.toIso8601String(),
          'answered_at': now.toIso8601String(),
          'parties': <Object?>[],
          'on_hold': false,
          'trunk_name': '',
          'outcome': '',
          'ended_by': '',
        },
        <String, Object?>{
          'id': 'srv-203',
          'state': 'talking',
          'direction': 'internal',
          'department_id': '',
          'trunk_id': '',
          'emergency': false,
          'help_line': false,
          'from': <String, Object?>{
            'extension_id': 'ext-200',
            'extension': '200',
            'name': 'Clara',
            'device_id': 'dev-app-1',
            'number': '200',
            'trunk_id': '',
          },
          'to': <String, Object?>{
            'extension_id': 'ext-203',
            'extension': '203',
            'name': 'Lukas',
            'device_id': 'dev-203',
            'number': '203',
            'trunk_id': '',
          },
          'ringing_device_ids': <Object?>[],
          'started_at': now.toIso8601String(),
          'answered_at': now.toIso8601String(),
          'parties': <Object?>[],
          'on_hold': true,
          'trunk_name': '',
          'outcome': '',
          'ended_by': '',
        },
      ];
      service.join();
      await _pumpMicrotasks();
      expect(api.requests.any((r) => r.method == 'POST' && r.path.endsWith('/merge')), isTrue);

      // The joined call is named by everyone in it, read from the engine's call of three.
      Map<String, Object?> party(String ext, String name, String device) => <String, Object?>{
        'extension_id': 'ext-$ext',
        'extension': ext,
        'name': name,
        'device_id': device,
        'number': ext,
        'trunk_id': '',
      };
      Map<String, Object?> conference(List<Map<String, Object?>> parties) => <String, Object?>{
        ...api.liveCalls.first,
        'parties': parties,
      };
      api.liveCalls = [
        conference([
          party('200', 'Clara', 'dev-app-1'),
          party('201', 'Jonas', 'dev-201'),
          party('203', 'Lukas', 'dev-203'),
        ]),
      ];
      service.handleLiveMessage('fernhill', LiveMessage('call.updated', now, const {'type': 'call.updated'}));
      await _pumpMicrotasks();
      expect(service.current?.others, ['Jonas', 'Lukas']);

      // Lukas leaves: one name again.
      api.liveCalls = [
        conference([party('200', 'Clara', 'dev-app-1'), party('201', 'Jonas', 'dev-201')]),
      ];
      service.handleLiveMessage('fernhill', LiveMessage('call.updated', now, const {'type': 'call.updated'}));
      await _pumpMicrotasks();
      expect(service.current?.others, isEmpty);
      expect(service.current?.party.name, 'Jonas');

      // End second call, then move active call to Desktop app.
      sB.simulateRemoteEnd();
      await _pumpMicrotasks();
      api.ownCalls = [
        <String, Object?>{
          'id': 'srv-201',
          'state': 'talking',
          'direction': 'internal',
          'device_id': 'dev-app-1',
          'device_name': 'Phone app on Pixel 8',
          'ringing_device_ids': <Object?>[],
          'remote': <String, Object?>{
            'extension_id': 'ext-201',
            'extension': '201',
            'name': 'Jonas',
            'device_id': 'dev-201',
            'number': '201',
            'trunk_id': '',
          },
          'on_hold': false,
          'emergency': false,
          'help_line': false,
          'movable': true,
          'started_at': now.toIso8601String(),
        },
      ];
      service.moveTo('dev-desk-2');
      await _pumpMicrotasks();
      expect(api.requests.any((r) => r.method == 'POST' && r.path == '/api/me/calls/srv-201/move'), isTrue);

      // Old leg ends -> UI shows CallPhase.moved ("Now on Desktop app").
      sA.simulateRemoteEnd();
      await _pumpMicrotasks();
      expect(service.current?.phase, CallPhase.moved);
      expect(service.current?.movedTo, 'Desktop app');
      service.mobileName = 'Mein Handy';
      for (final to in [
        {'to_device_id': 'dev-desk-2', 'to_mobile': false},
        {'to_device_id': '', 'to_mobile': true},
      ]) {
        service.handleLiveMessage(
          'fernhill',
          LiveMessage('call.move', now, {
            'type': 'call.move',
            'move': {'call_id': 'srv-201', 'state': 'failed', 'reason': 'busy', 'take': false, ...to},
          }),
        );
      }
      await _pumpMicrotasks();
      expect(notices.where((n) => n.kind == CallNoticeKind.moveBusy).map((n) => n.deviceName), [
        'Desktop app',
        'Mein Handy',
      ]);

      // Move back to this phone -> POST /api/me/calls/srv-201/take -> auto-answers X-NeoPBX-Take INVITE!
      service.moveBack();
      await _pumpMicrotasks();
      expect(api.requests.any((r) => r.method == 'POST' && r.path == '/api/me/calls/srv-201/take'), isTrue);

      final taken = uas['fernhill']!.simulateIncoming(number: '201', displayName: 'Jonas', takeCallId: 'srv-201');
      await _pumpMicrotasks();
      expect(taken.answered, isTrue);
      expect(service.current?.phase, CallPhase.active);

      // Network drop puts call in reconnecting, and Hang up ALWAYS works while reconnecting!
      uas['fernhill']!.simulateSocketDrop();
      await _pumpMicrotasks();
      expect(service.current?.phase, CallPhase.reconnecting);
      service.hangUp();
      await _pumpMicrotasks();
      expect(service.current, isNull);
    });

    test(
      'push wake seam (#654): wakes registration, calls POST /api/me/calls/{id}/answer and auto-answers exact call',
      () async {
        final s1 = _system('fernhill');
        final api = _FakeApiCaller()..deviceId = 'dev-app-1';
        callers['fernhill'] = api;
        await sync([s1]);

        // Report provisional CallKit call as PushKit would on iOS.
        await telecom.reportIncomingCall(
          const tc.IncomingCallRequest(
            callId: 'wake-provisional-1',
            handle: 'Incoming call',
            displayName: 'Incoming call',
          ),
        );

        final result = await service.handleWake(
          callId: 'pending-77',
          systemId: 'fernhill',
          fromName: 'Nordlicht Bäckerei',
          fromNumber: '+493023125417',
          provisionalCallId: 'wake-provisional-1',
        );
        expect(result.accepted, isTrue);
        expect(api.requests.any((r) => r.method == 'POST' && r.path == '/api/me/calls/pending-77/answer'), isTrue);
        expect(telecom.calls['wake-provisional-1']?.displayName, 'Nordlicht Bäckerei');

        // An unrelated call with a different takeCallId must NOT auto-answer.
        final wrong = uas['fernhill']!.simulateIncoming(number: '209', displayName: 'Other', takeCallId: 'pending-99');
        await _pumpMicrotasks();
        expect(wrong.answered, isFalse);

        // The exact call with X-NeoPBX-Take: pending-77 auto-answers and binds to wake-provisional-1!
        final exact = uas['fernhill']!.simulateIncoming(
          number: '+493023125417',
          displayName: 'Nordlicht Bäckerei',
          takeCallId: 'pending-77',
        );
        await _pumpMicrotasks();
        expect(exact.answered, isTrue);
        expect(telecom.calls['wake-provisional-1']?.state, tc.FakeCallState.active);
      },
    );

    test('a wake over a half-open socket asks to answer only after the app registered again (#1296)', () async {
      final s1 = _system('fernhill');
      final api = _FakeApiCaller()..deviceId = 'dev-app-1';
      callers['fernhill'] = api;
      await sync([s1]);
      final ua = uas['fernhill']!;
      ua.alive = false;
      int? requestsWhenRegistered;
      ua.whenRegisteredAgain = () => requestsWhenRegistered = api.requests.length;

      await telecom.reportIncomingCall(const tc.IncomingCallRequest(callId: 'wake-half', handle: 'Incoming call'));
      final result = await service.handleWake(
        callId: 'pending-half',
        systemId: 'fernhill',
        provisionalCallId: 'wake-half',
      );
      expect(result.accepted, isTrue);
      expect(ua.aliveChecks, 1);
      final answer = api.requests.indexWhere(
        (r) => r.method == 'POST' && r.path == '/api/me/calls/pending-half/answer',
      );
      expect(requestsWhenRegistered, isNotNull);
      expect(answer, greaterThanOrEqualTo(requestsWhenRegistered!));
      // The engine reconnects by itself; the wake asks for no second socket
      expect(ua.reconnectCalls, 0);
    });

    test('push wake seam handles 409 call_not_ringing by dismissing provisional call cleanly', () async {
      final s1 = _system('fernhill');
      callers['fernhill'] = _FakeApiCaller()
        ..deviceId = 'dev-app-1'
        ..answerPendingError = const ApiException(
          ApiFailure.refused,
          status: 409,
          code: 'call_not_ringing',
          message: 'No longer ringing',
        );
      await sync([s1]);

      await telecom.reportIncomingCall(const tc.IncomingCallRequest(callId: 'wake-gone', handle: 'Incoming call'));
      final result = await service.handleWake(
        callId: 'pending-gone',
        systemId: 'fernhill',
        provisionalCallId: 'wake-gone',
      );
      expect(result.accepted, isFalse);
      expect(result.errorCode, 'call_not_ringing');
      expect(telecom.calls['wake-gone']?.endReason, tc.TelecomEndReason.answeredElsewhere);
    });

    group('push (docs/mobile.md, "Push")', () {
      late _FakePushApi pushApi;
      late _FakePushAlerts alerts;
      late _PushSecretStore secrets;
      late PhoneSystemsRepository repo;
      late List<(String, String)> recordedKeys;
      late PushService push;

      Future<void> startPush({
        Set<String> signedIn = const {'fernhill'},
        Duration ringPoll = const Duration(milliseconds: 20),
        DateTime Function()? clock,
        bool connected = true,
        PreferencesStore? preferences,
      }) async {
        push = PushService(
          telecom: telecom,
          calls: service,
          secrets: secrets,
          apiFor: (id) async => connected && signedIn.contains(id) ? pushApi : null,
          recordSecretKey: (id, key) async {
            recordedKeys.add((id, key));
            await repo.keepSecret(key);
          },
          deleteOwed: repo.deleteOwed,
          alerts: alerts,
          ringPoll: ringPoll,
          clock: clock,
          preferences: preferences,
        );
        push.syncSystems(signedIn);
        await push.start();
        await _pumpMicrotasks(12);
      }

      Future<String> wake(String handle, {String serverId = 'srv-fernhill'}) async {
        await telecom.simulatePush(
          tc.PushWakePayload(handle: handle, serverId: serverId, kind: tc.PushWakeKind.incomingCall),
        );
        await _pumpMicrotasks(12);
        return telecom.emittedEvents.whereType<tc.PushWakeReceivedEvent>().last.provisionalCallId!;
      }

      setUp(() {
        pushApi = _FakePushApi();
        alerts = _FakePushAlerts();
        secrets = _PushSecretStore();
        repo = PhoneSystemsRepository(preferences: MemoryPreferencesStore(), secrets: secrets);
        addTearDown(repo.dispose);
        recordedKeys = [];
      });

      tearDown(() async => push.dispose());

      test('registers both iOS tokens with one credential and the SIP password, and again for a new token', () async {
        await sync([_system('fernhill')]);
        await startPush();

        expect(pushApi.registered.map((r) => r.registration.platform), ['ios_voip', 'ios_alert']);
        expect(pushApi.registered.map((r) => r.registration.kind), ['voip', 'alert']);
        final credential = pushApi.registered.first.registration.deviceCredential;
        expect(credential, hasLength(44));
        expect(pushApi.registered.every((r) => r.registration.deviceCredential == credential), isTrue);
        expect(pushApi.registered.every((r) => r.deviceId == 'dev-app-1'), isTrue);
        expect(pushApi.registered.every((r) => r.sipPassword == 'super-secret-sip-password-xyz'), isTrue);
        expect(recordedKeys.toSet(), {('fernhill', 'push.fernhill')}, reason: 'sign-out must delete the push state');
        expect(secrets.values['push.fernhill'], contains('srv-fernhill'));

        telecom.simulatePushTokens(
          const tc.PushTokens(voipToken: 'new-voip-token', alertToken: 'fake-alert-token', pushCompiledIn: true),
        );
        await _pumpMicrotasks(12);
        expect(pushApi.registered.map((r) => r.registration.token).skip(2), ['new-voip-token']);
        expect(pushApi.registered.last.registration.deviceCredential, credential);
      });

      test(
        'the registration names the alerts the notification settings turned off, and a change registers again (#1527)',
        () async {
          await sync([_system('fernhill')]);
          await startPush();
          expect(pushApi.registered, hasLength(2));
          expect(
            pushApi.registered.every((r) => !r.registration.toJson().containsKey('alerts_off')),
            isTrue,
            reason: 'every alert on: the body is the one every server takes',
          );

          push.setAlertsOff(['fax', 'message']);
          await _pumpMicrotasks(12);
          expect(pushApi.registered, hasLength(4));
          expect(pushApi.registered.skip(2).map((r) => r.registration.toJson()['alerts_off']), [
            ['fax', 'message'],
            ['fax', 'message'],
          ]);

          push.setAlertsOff(['message', 'fax']);
          await _pumpMicrotasks(12);
          expect(pushApi.registered, hasLength(4), reason: 'the same switches register nothing again');

          push.setAlertsOff([]);
          await _pumpMicrotasks(12);
          expect(pushApi.registered, hasLength(6));
          expect(pushApi.registered.last.registration.toJson().containsKey('alerts_off'), isFalse);
        },
      );

      test(
        'a call push rings as the localized NeoPBX call, then names the caller, and Answer takes that call',
        () async {
          await service.setProvisionalCallerName('NeoPBX-Anruf');
          final api = _FakeApiCaller();
          callers['fernhill'] = api;
          await sync([_system('fernhill')]);
          expect(telecom.config.provisionalCallerName, 'NeoPBX-Anruf');
          await startPush();
          pushApi.items['h-1'] = [_ringing('h-1', 'pending-77')];

          final provisional = await wake('h-1');
          expect(pushApi.pendingReads.single.handle, 'h-1');
          expect(pushApi.pendingReads.single.credential, hasLength(44));
          expect(telecom.calls[provisional]?.displayName, 'Nordlicht Bäckerei');
          expect(api.requests.where((r) => r.path.endsWith('/answer')), isEmpty, reason: 'rings until answered');

          telecom.simulateSystemAnswer(provisional);
          await _pumpMicrotasks(12);
          expect(
            api.requests.where((r) => r.method == 'POST' && r.path == '/api/me/calls/pending-77/answer'),
            hasLength(1),
          );
          final exact = uas['fernhill']!.simulateIncoming(number: '+493023125417', takeCallId: 'pending-77');
          await _pumpMicrotasks();
          expect(exact.answered, isTrue);
          expect(telecom.calls[provisional]?.state, tc.FakeCallState.active);
          expect(telecom.activeCalls, hasLength(1));
        },
      );

      test('an app a push woke unregisters once the woken call ended and no screen is open, and registers for a screen (#868)', () async {
        final api = _FakeApiCaller();
        callers['fernhill'] = api;
        await sync([_system('fernhill')]);
        await startPush();
        service.pushReachable = push.isRegistered;

        // A screen is open: the app stays registered with nothing going on.
        await Future<void>.delayed(const Duration(milliseconds: 120));
        expect(service.registrationStateOf('fernhill'), ce.RegistrationState.registered);

        service.setScreenShown(false);
        pushApi.items['h-1'] = [_ringing('h-1', 'pending-77')];
        final provisional = await wake('h-1');
        telecom.simulateSystemAnswer(provisional);
        await _pumpMicrotasks(12);
        final call = uas['fernhill']!.simulateIncoming(number: '+493023125417', takeCallId: 'pending-77');
        await _pumpMicrotasks();
        expect(call.answered, isTrue);

        // In the call the app stays registered, however long it lasts.
        await Future<void>.delayed(const Duration(milliseconds: 120));
        expect(service.registrationStateOf('fernhill'), ce.RegistrationState.registered);

        call.simulateRemoteEnd();
        await _pumpMicrotasks(12);
        await Future<void>.delayed(const Duration(milliseconds: 120));
        expect(uas['fernhill']!.stopped, isTrue, reason: 'a frozen app must not stay registered');
        expect(service.registrationStateOf('fernhill'), ce.RegistrationState.off);

        // The next call comes by push and registers for its answer.
        pushApi.items['h-2'] = [_ringing('h-2', 'pending-78')];
        final second = await wake('h-2');
        telecom.simulateSystemAnswer(second);
        await _pumpMicrotasks(12);
        expect(service.registrationStateOf('fernhill'), ce.RegistrationState.registered);
        expect(api.requests.where((r) => r.path == '/api/me/calls/pending-78/answer'), hasLength(1));
        final again = uas['fernhill']!.simulateIncoming(
          number: '+493023125417',
          id: 'in-again',
          takeCallId: 'pending-78',
        );
        await _pumpMicrotasks();
        expect(again.answered, isTrue);
        again.simulateRemoteEnd();
        await _pumpMicrotasks(12);
        await Future<void>.delayed(const Duration(milliseconds: 120));
        expect(service.registrationStateOf('fernhill'), ce.RegistrationState.off);

        // Opening the app registers again.
        service.setScreenShown(true);
        await _pumpMicrotasks(12);
        expect(service.registrationStateOf('fernhill'), ce.RegistrationState.registered);
      });

      test(
        'a hang-up that waits keeps the phone system awake off the screen until it went out (review 96 B1)',
        () async {
          await sync([_system('fernhill')]);
          await startPush();
          service.pushReachable = push.isRegistered;
          final ua = uas['fernhill']!..heldHangups = 1;
          service.setScreenShown(false);
          await Future<void>.delayed(const Duration(milliseconds: 150));
          expect(ua.stopped, isFalse, reason: 'slept with a hang-up waiting');
          ua.sendHangups();
          await _pumpMicrotasks(12);
          await Future<void>.delayed(const Duration(milliseconds: 20));
          expect(ua.stopped, isTrue);
          expect(notices.map((x) => x.kind), isNot(contains(CallNoticeKind.hangupDropped)));
        },
      );

      test('a hang-up that waits too long off the screen is given up, and the app says so (review 96 B1)', () async {
        await sync([_system('fernhill')]);
        await startPush();
        service.pushReachable = push.isRegistered;
        final ua = uas['fernhill']!..heldHangups = 1;
        service.setScreenShown(false);
        await Future<void>.delayed(const Duration(milliseconds: 150));
        expect(ua.stopped, isFalse);
        await Future<void>.delayed(const Duration(milliseconds: 400));
        expect(ua.stopped, isTrue);
        expect(notices.map((x) => x.kind), contains(CallNoticeKind.hangupDropped));
      });

      test('without push the app stays registered with no screen open (#868)', () async {
        await sync([_system('fernhill')]);
        await startPush();
        service.pushReachable = (_) => false;
        service.setScreenShown(false);
        await Future<void>.delayed(const Duration(milliseconds: 120));
        expect(service.registrationStateOf('fernhill'), ce.RegistrationState.registered);
      });

      test('a phone system that turned push off keeps the app registered, after an earlier relay id (#868)', () async {
        await sync([_system('fernhill')]);
        await startPush();
        expect(push.isRegistered('fernhill'), isTrue);

        // The admin turns push off; the app starts again and registers anew.
        await push.dispose();
        pushApi.serverId = '';
        await startPush();
        service.pushReachable = push.isRegistered;
        expect(push.isRegistered('fernhill'), isFalse);
        expect(telecom.config.pushServerIds, isEmpty);
        service.setScreenShown(false);
        await Future<void>.delayed(const Duration(milliseconds: 120));
        expect(service.registrationStateOf('fernhill'), ce.RegistrationState.registered);
      });

      test('an app whose wakes stopped going out stays registered off the screen (#903)', () async {
        await sync([_system('fernhill')]);
        await startPush();
        service
          ..pushReachable = push.isRegistered
          ..confirmPushReach = push.confirmReach;
        expect(push.isRegistered('fernhill'), isTrue);

        // The relay starts refusing this phone's wakes while the app runs.
        pushApi.wakesFailing = true;
        final before = pushApi.registered.length;
        service.setScreenShown(false);
        await _pumpUntil(() => !push.isRegistered('fernhill'));
        await Future<void>.delayed(const Duration(milliseconds: 120));
        expect(pushApi.registered.length, greaterThan(before), reason: 'asked again before leaving SIP');
        expect(push.isRegistered('fernhill'), isFalse);
        expect(service.registrationStateOf('fernhill'), ce.RegistrationState.registered);

        // Wakes go out again: the next time it leaves the screen it sleeps.
        pushApi.wakesFailing = false;
        service.setScreenShown(true);
        service.setScreenShown(false);
        await _pumpUntil(() => service.registrationStateOf('fernhill') == ce.RegistrationState.off);
        expect(service.registrationStateOf('fernhill'), ce.RegistrationState.off);
      });

      test('push turned off while the app runs keeps it registered off the screen (#903)', () async {
        await sync([_system('fernhill')]);
        await startPush();
        service
          ..pushReachable = push.isRegistered
          ..confirmPushReach = push.confirmReach;
        pushApi.serverId = '';
        service.setScreenShown(false);
        await Future<void>.delayed(const Duration(milliseconds: 120));
        expect(service.registrationStateOf('fernhill'), ce.RegistrationState.registered);
      });

      test('a socket replaced before the INVITE of a woken call came asks the server once more (#1435)', () async {
        final api = _FakeApiCaller();
        callers['fernhill'] = api;
        await sync([_system('fernhill')]);
        await startPush();
        pushApi.items['h-9'] = [_ringing('h-9', 'pending-90')];
        final provisional = await wake('h-9');
        telecom.simulateSystemAnswer(provisional);
        await _pumpMicrotasks(12);
        List<_RecordedRequest> answers() =>
            api.requests.where((r) => r.path == '/api/me/calls/pending-90/answer').toList();
        expect(answers(), hasLength(1));

        // The socket the INVITE went over closes (the server kept the app's
        // own late handshake, #1295); the app registers again.
        final ua = uas['fernhill']!;
        ua.simulateSocketDrop();
        await _pumpMicrotasks(12);
        ua.reconnectNow();
        await _pumpMicrotasks(12);
        expect(answers(), hasLength(2), reason: 'asked once more after registering again');

        ua.simulateSocketDrop();
        await _pumpMicrotasks(12);
        ua.reconnectNow();
        await _pumpMicrotasks(12);
        expect(answers(), hasLength(2), reason: 'only once');

        final call = ua.simulateIncoming(number: '+493023125417', takeCallId: 'pending-90');
        await _pumpMicrotasks();
        expect(call.answered, isTrue);
      });

      test('a push call the server also rings over SIP shows once and Answer takes the SIP call (#868)', () async {
        final api = _FakeApiCaller();
        callers['fernhill'] = api;
        await sync([_system('fernhill')]);
        await startPush();

        // The INVITE reaches the thawed app before the wake is read.
        final sip = uas['fernhill']!.simulateIncoming(number: '+493023125417');
        await _pumpMicrotasks();
        pushApi.items['h-3'] = [_ringing('h-3', 'pending-79')];
        final provisional = await wake('h-3');
        expect(telecom.calls[provisional]?.state, tc.FakeCallState.ended);
        expect(telecom.activeCalls, hasLength(1));
        telecom.simulateSystemAnswer(telecom.activeCalls.single.callId);
        await _pumpMicrotasks();
        expect(sip.answered, isTrue);
        expect(api.requests.where((r) => r.path.endsWith('/answer')), isEmpty);
      });

      test('a withheld caller rung by push and over SIP shows once, paired by the call id (#902)', () async {
        final api = _FakeApiCaller();
        callers['fernhill'] = api;
        await sync([_system('fernhill')]);
        await startPush();

        final sip = uas['fernhill']!.simulateIncoming(number: '', serverCallId: 'pending-81');
        await _pumpMicrotasks();
        pushApi.items['h-5'] = [_ringing('h-5', 'pending-81', name: '', number: '')];
        final provisional = await wake('h-5');
        expect(telecom.calls[provisional]?.state, tc.FakeCallState.ended);
        expect(telecom.activeCalls, hasLength(1));
        telecom.simulateSystemAnswer(telecom.activeCalls.single.callId);
        await _pumpMicrotasks();
        expect(sip.answered, isTrue);
      });

      test('two calls from one number pair with their own push call by the call id (#902)', () async {
        final api = _FakeApiCaller()
          ..answerPendingError = const ApiException(ApiFailure.refused, status: 409, code: 'answer_in_progress');
        callers['fernhill'] = api;
        await sync([_system('fernhill')]);
        await startPush();

        // The company's main number calls twice; the push is for the second.
        final first = uas['fernhill']!.simulateIncoming(number: '+493023125417', serverCallId: 'pending-82');
        await _pumpMicrotasks();
        pushApi.items['h-6'] = [_ringing('h-6', 'pending-83')];
        final provisional = await wake('h-6');
        expect(telecom.calls[provisional]?.state, isNot(tc.FakeCallState.ended), reason: 'not the first call');
        telecom.simulateSystemAnswer(provisional);
        await _pumpMicrotasks(12);
        expect(first.answered, isFalse);

        final second = uas['fernhill']!.simulateIncoming(number: '+493023125417', serverCallId: 'pending-83');
        await _pumpMicrotasks();
        expect(second.answered, isTrue);
        expect(first.answered, isFalse);
      });

      test('Answer on a push call the server rings over SIP already waits for that INVITE (#868)', () async {
        final api = _FakeApiCaller()
          ..answerPendingError = const ApiException(ApiFailure.refused, status: 409, code: 'answer_in_progress');
        callers['fernhill'] = api;
        await sync([_system('fernhill')]);
        await startPush();
        pushApi.items['h-4'] = [_ringing('h-4', 'pending-80')];
        final provisional = await wake('h-4');
        telecom.simulateSystemAnswer(provisional);
        await _pumpMicrotasks(12);
        expect(telecom.calls[provisional]?.state, isNot(tc.FakeCallState.ended));

        final sip = uas['fernhill']!.simulateIncoming(number: '+493023125417');
        await _pumpMicrotasks();
        expect(sip.answered, isTrue);
        expect(telecom.activeCalls, hasLength(1));
      });

      test('declining a push call declines it on the server for this phone only (#860)', () async {
        await sync([_system('fernhill')]);
        await startPush();
        final credential = pushApi.registered.first.registration.deviceCredential;

        pushApi.items['h-1'] = [_ringing('h-1', 'pending-77')];
        final provisional = await wake('h-1');
        telecom.simulateSystemEnd(provisional, reason: tc.TelecomEndReason.declined);
        await _pumpMicrotasks(12);
        expect(pushApi.declined, [(deviceId: 'dev-app-1', credential: credential, handle: 'h-1')]);

        // Answered elsewhere is no decline.
        pushApi.items['h-2'] = [_ringing('h-2', 'pending-78')];
        final second = await wake('h-2');
        telecom.simulateSystemEnd(second, reason: tc.TelecomEndReason.answeredElsewhere);
        await _pumpMicrotasks(12);
        expect(pushApi.declined, hasLength(1));

        // Declined on the call screen before the app read the wake.
        pushApi.items['h-3'] = [_ringing('h-3', 'pending-79')];
        await telecom.simulatePush(
          const tc.PushWakePayload(handle: 'h-3', serverId: 'srv-fernhill', kind: tc.PushWakeKind.incomingCall),
        );
        final early = telecom.emittedEvents.whereType<tc.PushWakeReceivedEvent>().last.provisionalCallId!;
        telecom.simulateSystemEnd(early, reason: tc.TelecomEndReason.declined);
        await _pumpMicrotasks(12);
        expect(pushApi.declined.map((d) => d.handle), ['h-1', 'h-3']);
      });

      test('a test call rings as the test, Answer only ends it, and the app knows it came (#859)', () async {
        final api = _FakeApiCaller();
        callers['fernhill'] = api;
        await sync([_system('fernhill')]);
        final prefs = MemoryPreferencesStore();
        var clock = DateTime.utc(2026, 12, 8, 10);
        push = PushService(
          telecom: telecom,
          calls: service,
          secrets: secrets,
          apiFor: (id) async => pushApi,
          recordSecretKey: (id, key) async {},
          deleteOwed: (key) async => false,
          alerts: alerts,
          preferences: prefs,
          clock: () => clock,
          ringPoll: const Duration(milliseconds: 20),
        )..testCallName = 'NeoPBX-Testanruf';
        push.syncSystems({'fernhill'});
        await push.start();
        await _pumpMicrotasks(12);

        expect(await push.testCallOutcome(), isNull);
        await push.sendTestCall('fernhill');
        expect(pushApi.testCalls, [
          (deviceId: 'dev-app-1', sipPassword: 'super-secret-sip-password-xyz', delaySeconds: 10),
        ]);
        expect(await push.testCallOutcome(), TestCallOutcome.waiting);

        pushApi.items['h-test'] = [
          const PushItem(handle: 'h-test', kind: 'incoming_call', itemId: 'test', state: 'test_sent'),
        ];
        final provisional = await wake('h-test');
        expect(telecom.calls[provisional]?.displayName, 'NeoPBX-Testanruf');
        expect(telecom.calls[provisional]?.state, tc.FakeCallState.ringing);
        expect(await push.testCallOutcome(), TestCallOutcome.rang);

        telecom.simulateSystemAnswer(provisional);
        await _pumpMicrotasks(12);
        expect(telecom.calls[provisional]?.state, tc.FakeCallState.ended);
        expect(api.requests.where((r) => r.path.endsWith('/answer')), isEmpty, reason: 'a test call is no call');
        expect(missedCalls, isEmpty);

        // A later test call that never came says why, once it is overdue.
        await push.sendTestCall('fernhill');
        pushApi.items['h-test'] = [
          const PushItem(handle: 'h-test', kind: 'incoming_call', itemId: 'test', state: 'test_failed'),
        ];
        clock = clock.add(const Duration(minutes: 1));
        expect(await push.testCallOutcome(), TestCallOutcome.refused);
        pushApi.items['h-test'] = [
          const PushItem(handle: 'h-test', kind: 'incoming_call', itemId: 'test', state: 'test_sent'),
        ];
        expect(await push.testCallOutcome(), TestCallOutcome.lost);
      });

      test('the phone knows which phone systems may ring it, and a push of another rings nothing (#869)', () async {
        await sync([_system('fernhill')]);
        await startPush();
        expect(telecom.config.pushServerIds, ['srv-fernhill']);

        await telecom.simulatePush(
          const tc.PushWakePayload(handle: 'h-left', serverId: 'srv-left', kind: tc.PushWakeKind.incomingCall),
        );
        await _pumpMicrotasks(12);
        expect(telecom.droppedPushes.map((p) => p.serverId), ['srv-left']);
        expect(telecom.calls, isEmpty);

        // Signed out of the phone system: none may ring the phone any more.
        push.syncSystems(const <String>{});
        await _pumpMicrotasks(12);
        expect(telecom.config.pushServerIds, isEmpty);
      });

      // The state of a phone system as an earlier run stored it.
      void stored(String id, String serverId) => secrets.values[PushService.stateKey(id)] = jsonEncode(
        PushSystemState(deviceId: 'dev-app-1', credential: 'c-$id', serverId: serverId).toJson(),
      );

      test('before the phone was unlocked the app hands over no list, and the whole one after it', () async {
        stored('fernhill', 'srv-fernhill');
        stored('harbour', 'srv-harbour');
        secrets.locked = {'fernhill', 'harbour'};
        await telecom.configure(const tc.TelecomConfig(pushServerIds: ['srv-fernhill', 'srv-harbour']));
        await service.setPushServerIds(const ['srv-fernhill', 'srv-harbour']);

        // Its list of phone systems reads as empty then, and their states not at all
        await startPush(signedIn: const {}, connected: false);
        expect(telecom.config.pushServerIds, ['srv-fernhill', 'srv-harbour']);
        push.syncSystems(const {'fernhill', 'harbour'});
        await _pumpMicrotasks(12);
        expect(telecom.config.pushServerIds, ['srv-fernhill', 'srv-harbour']);

        secrets.locked = {};
        push.syncSystems(const {'harbour'});
        await _pumpMicrotasks(12);
        expect(telecom.config.pushServerIds, ['srv-harbour']);
        push.syncSystems(const {});
        await _pumpMicrotasks(12);
        expect(telecom.config.pushServerIds, isEmpty, reason: 'signed out of the last one in this run');
      });

      test('a phone system whose state cannot be read still rings, and so do the others', () async {
        stored('fernhill', 'srv-fernhill');
        stored('harbour', 'srv-harbour');
        final preferences = MemoryPreferencesStore();
        await startPush(signedIn: const {'fernhill'}, connected: false, preferences: preferences);
        expect(telecom.config.pushServerIds, ['srv-fernhill']);
        await push.dispose();

        secrets.locked = {'fernhill'};
        await startPush(signedIn: const {'fernhill', 'harbour'}, connected: false, preferences: preferences);
        expect(telecom.config.pushServerIds, ['srv-fernhill', 'srv-harbour']);

        // The next push reads it again
        secrets.locked = {};
        stored('fernhill', 'srv-fernhill-2');
        await telecom.simulatePush(
          const tc.PushWakePayload(handle: 'h-1', serverId: 'srv-harbour', kind: tc.PushWakeKind.incomingCall),
        );
        await _pumpMicrotasks(12);
        expect(telecom.config.pushServerIds, ['srv-fernhill-2', 'srv-harbour']);
      });

      test('at the first start after an update the list stays while one phone system can\'t be read', () async {
        stored('fernhill', 'srv-fernhill');
        stored('harbour', 'srv-harbour');
        await service.setPushServerIds(const ['srv-fernhill', 'srv-harbour']);
        secrets.locked = {'fernhill'};
        await startPush(signedIn: const {'fernhill', 'harbour'}, connected: false);
        expect(telecom.config.pushServerIds, ['srv-fernhill', 'srv-harbour']);
        secrets.locked = {};
        push.syncSystems(const {'fernhill', 'harbour'});
        await _pumpMicrotasks(12);
        expect(telecom.config.pushServerIds, ['srv-fernhill', 'srv-harbour']);
        // Written down now: another one that can't be read holds nothing back
        secrets.locked = {'branch'};
        stored('dock', 'srv-dock');
        push.syncSystems(const {'fernhill', 'harbour', 'branch', 'dock'});
        await _pumpMicrotasks(12);
        expect(telecom.config.pushServerIds, ['srv-dock', 'srv-fernhill', 'srv-harbour']);
      });

      test('a state that stays unreadable is replaced by a new registration', () async {
        secrets
          ..locked = {'fernhill'}
          ..writable = true;
        await sync([_system('fernhill')]);
        await startPush();
        expect(push.isRegistered('fernhill'), isTrue);
        expect(telecom.config.pushServerIds, ['srv-fernhill']);
      });

      test('a call push of an unknown id asks the phone systems for theirs, once in ten minutes', () async {
        var now = DateTime.utc(2026, 12, 7, 10);
        await sync([_system('fernhill')]);
        await startPush(clock: () => now);
        final before = pushApi.registered.length;
        pushApi.serverId = 'srv-new';
        // As the iPhone tells it: nothing rings
        Future<void> unknown(String handle) async {
          telecom.simulateUnknownPush(
            tc.PushWakePayload(handle: handle, serverId: 'srv-unknown', kind: tc.PushWakeKind.incomingCall),
          );
          await _pumpMicrotasks(12);
        }

        await unknown('h-1');
        expect(pushApi.registered.length, greaterThan(before));
        expect(telecom.config.pushServerIds, ['srv-new']);
        expect(telecom.calls, isEmpty);

        pushApi.serverId = 'srv-newer';
        final asked = pushApi.registered.length;
        await push.confirmReach('fernhill');
        await _pumpMicrotasks(12);
        final confirmed = pushApi.registered.length;
        expect(confirmed, greaterThan(asked));
        await unknown('h-2');
        expect(pushApi.registered.length, confirmed);
        now = now.add(const Duration(minutes: 10));
        await unknown('h-3');
        expect(pushApi.registered.length, greaterThan(confirmed));
      });

      Future<void> Function({required bool offline, ApiException? error}) controlReplies() {
        final requests = StreamController<Completer<void>>();
        final pending = StreamIterator(requests.stream);
        addTearDown(() async {
          pushApi.beforeReply = null;
          await pending.cancel();
          await requests.close();
        });
        pushApi.beforeReply = () {
          final reply = Completer<void>();
          requests.add(reply);
          return reply.future;
        };
        return ({required bool offline, ApiException? error}) async {
          expect(await pending.moveNext(), isTrue);
          if (offline) {
            pending.current.completeError(error ?? const ApiException(ApiFailure.network));
          } else {
            pending.current.complete();
          }
          await _pumpMicrotasks();
        };
      }

      test('a pushed call stops ringing after 20 seconds without contact and says so (#870, #904)', () async {
        var now = DateTime.utc(2026, 12, 16, 9);
        await sync([_system('fernhill')]);
        await startPush(clock: () => now);
        pushApi.items['h-1'] = [_ringing('h-1', 'pending-77')];
        final provisional = await wake('h-1');
        expect(telecom.calls[provisional]?.state, tc.FakeCallState.ringing);

        // The phone moves from Wi-Fi to mobile data: 15 seconds of failed
        // reads keep it ringing.
        final reply = controlReplies();
        for (var i = 0; i < 4; i++) {
          now = now.add(const Duration(seconds: 4));
          await reply(offline: true);
        }
        expect(telecom.calls[provisional]?.state, tc.FakeCallState.ringing);
        expect(alerts.endedOffline, isEmpty);

        now = now.add(const Duration(seconds: 5));
        await reply(offline: true);
        expect(telecom.calls[provisional]?.state, tc.FakeCallState.ended);
        expect(telecom.calls[provisional]?.endReason, tc.TelecomEndReason.unanswered);
        expect(alerts.endedOffline, ['fernhill']);
        expect(missedCalls, isEmpty, reason: 'the server lists the missed call');
      });

      test('a read that comes through again starts the time anew (#870)', () async {
        var now = DateTime.utc(2026, 12, 16, 9);
        await sync([_system('fernhill')]);
        await startPush(clock: () => now);
        pushApi.items['h-2'] = [_ringing('h-2', 'pending-78')];
        final provisional = await wake('h-2');
        final reply = controlReplies();
        for (var round = 0; round < 3; round++) {
          now = now.add(const Duration(seconds: 15));
          await reply(offline: true);
          await reply(offline: false);
        }
        expect(telecom.calls[provisional]?.state, tc.FakeCallState.ringing);
        expect(alerts.endedOffline, isEmpty);
      });

      test('a phone system that answers with an error is not taken for no network (#904)', () async {
        var now = DateTime.utc(2026, 12, 16, 9);
        await sync([_system('fernhill')]);
        await startPush(clock: () => now);
        pushApi.items['h-3'] = [_ringing('h-3', 'pending-79')];
        final provisional = await wake('h-3');
        final reply = controlReplies();
        for (var i = 0; i < 4; i++) {
          now = now.add(const Duration(seconds: 10));
          await reply(offline: true, error: const ApiException(ApiFailure.badAnswer, status: 503));
        }
        expect(telecom.calls[provisional]?.state, tc.FakeCallState.ringing);
        expect(alerts.endedOffline, isEmpty);
      });

      test('a pushed call the person tapped Answer on does not end as offline (#904)', () async {
        var now = DateTime.utc(2026, 12, 16, 9);
        await sync([_system('fernhill')]);
        await startPush(clock: () => now);
        pushApi.items['h-4'] = [_ringing('h-4', 'pending-80')];
        // The first read of the call hangs on a network change; the person
        // taps Answer meanwhile.
        final reply = controlReplies();
        final provisional = await wake('h-4');
        telecom.simulateSystemAnswer(provisional);
        await _pumpMicrotasks(12);
        now = now.add(const Duration(seconds: 30));
        await reply(offline: true);
        now = now.add(const Duration(seconds: 4));
        await reply(offline: true);
        expect(alerts.endedOffline, isEmpty);
        expect(telecom.calls[provisional]?.state, isNot(tc.FakeCallState.ended));
      });

      test('a call that ended, was answered elsewhere or was missed never rings on', () async {
        await sync([_system('fernhill')]);
        await startPush();

        final gone = await wake('h-gone');
        expect(telecom.calls[gone]?.state, tc.FakeCallState.ended);
        expect(telecom.calls[gone]?.endReason, tc.TelecomEndReason.answeredElsewhere);

        pushApi.items['h-missed'] = [
          const PushItem(
            handle: 'h-missed',
            kind: 'incoming_call',
            itemId: 'pending-80',
            state: 'missed',
            fromName: 'Jonas Weber',
            fromNumber: '+493023125418',
          ),
        ];
        final missed = await wake('h-missed');
        expect(telecom.calls[missed]?.displayName, 'Jonas Weber');
        expect(telecom.calls[missed]?.endReason, tc.TelecomEndReason.unanswered);
        expect(missedCalls.map((m) => m.$2.name), ['Jonas Weber']);
      });

      // A call fax detection took from the ringing phones (#1488, #1493): the
      // server closes the woken call when the fax brought a page and makes
      // it missed when it brought none.
      for (final (state, reason, missed) in [
        ('closed', tc.TelecomEndReason.answeredElsewhere, 0),
        ('missed', tc.TelecomEndReason.unanswered, 1),
      ]) {
        test('a woken call taken as a fax ends $state', () async {
          await sync([_system('fernhill')]);
          await startPush();
          pushApi.items['h-fax'] = [_ringing('h-fax', 'pending-fax')];
          final provisional = await wake('h-fax');
          expect(telecom.calls[provisional]?.state, tc.FakeCallState.ringing);

          pushApi.items['h-fax'] = [
            PushItem(
              handle: 'h-fax',
              kind: 'incoming_call',
              itemId: 'pending-fax',
              state: state,
              fromName: 'Nordlicht Bäckerei',
              fromNumber: '+493023125417',
            ),
          ];
          await Future<void>.delayed(const Duration(milliseconds: 60));
          await _pumpMicrotasks();
          expect(telecom.calls[provisional]?.state, tc.FakeCallState.ended);
          expect(telecom.calls[provisional]?.endReason, reason);
          expect(missedCalls, hasLength(missed), reason: 'a fax with a page is no missed call');
        });
      }

      test('a call that stops ringing while the phone shows it leaves the screen', () async {
        await sync([_system('fernhill')]);
        await startPush();
        pushApi.items['h-late'] = [_ringing('h-late', 'pending-81')];
        final provisional = await wake('h-late');
        expect(telecom.calls[provisional]?.state, tc.FakeCallState.ringing);

        // Answered on the desk phone; the ended push got lost.
        pushApi.items.remove('h-late');
        await Future<void>.delayed(const Duration(milliseconds: 60));
        await _pumpMicrotasks();
        expect(telecom.calls[provisional]?.state, tc.FakeCallState.ended);
        expect(telecom.calls[provisional]?.endReason, tc.TelecomEndReason.answeredElsewhere);
      });

      test('two pushes for one call ring once', () async {
        await sync([_system('fernhill')]);
        await startPush();
        pushApi.items['h-a'] = [_ringing('h-a', 'pending-90')];
        pushApi.items['h-b'] = [_ringing('h-b', 'pending-90')];
        final first = await wake('h-a');
        final second = await wake('h-b');
        expect(first, isNot(second));
        expect(telecom.calls[first]?.state, tc.FakeCallState.ringing);
        expect(telecom.calls[second]?.state, tc.FakeCallState.ended);
        expect(missedCalls, isEmpty);
      });

      test('a push for a phone system signed out meanwhile, or unknown, does not ring', () async {
        await sync([_system('fernhill')]);
        await startPush();
        push.syncSystems(const <String>[]);
        await _pumpMicrotasks(12);
        // Android: the native side knows the phone left it and rings nothing (#869).
        await telecom.simulatePush(
          const tc.PushWakePayload(handle: 'h-gone', serverId: 'srv-fernhill', kind: tc.PushWakeKind.incomingCall),
        );
        expect(telecom.droppedPushes.map((p) => p.handle), ['h-gone']);

        // iOS rings every VoIP push: Dart ends the call as soon as it reads it.
        telecom.config = const tc.TelecomConfig();
        final afterSignOut = await wake('h-out');
        expect(telecom.calls[afterSignOut]?.state, tc.FakeCallState.ended);
        expect(pushApi.pendingReads, isEmpty, reason: 'nothing is asked of a server the phone left');

        push.syncSystems(const ['fernhill']);
        await _pumpMicrotasks(12);
        telecom.config = const tc.TelecomConfig();
        final stranger = await wake('h-x', serverId: 'srv-someone-else');
        expect(telecom.calls[stranger]?.state, tc.FakeCallState.ended);
      });

      test('a SIP call that rings while the push call shows is the same call on the screen', () async {
        final api = _FakeApiCaller();
        callers['fernhill'] = api;
        await sync([_system('fernhill')]);
        await startPush();
        pushApi.items['h-race'] = [_ringing('h-race', 'pending-95')];
        final provisional = await wake('h-race');

        final sip = uas['fernhill']!.simulateIncoming(number: '+49 30 23125417', displayName: 'Nordlicht Bäckerei');
        await _pumpMicrotasks();
        expect(telecom.activeCalls, hasLength(1), reason: 'no second ringing call');

        telecom.simulateSystemAnswer(provisional);
        await _pumpMicrotasks(12);
        expect(sip.answered, isTrue);
        expect(api.requests.where((r) => r.path.endsWith('/answer')), isEmpty);
      });

      test('a wake that reached the platform before Dart listened is taken when the service starts', () async {
        await sync([_system('fernhill')]);
        pushApi.items['h-cold'] = [_ringing('h-cold', 'pending-97')];
        // The app is not running: the call rings, the event reaches no one.
        await telecom.simulatePush(
          const tc.PushWakePayload(handle: 'h-cold', serverId: 'srv-fernhill', kind: tc.PushWakeKind.incomingCall),
        );
        final missedEvent = telecom.emittedEvents.whereType<tc.PushWakeReceivedEvent>().last;
        telecom.recentWakes = [missedEvent];
        // Registered before the process ended.
        secrets.values['push.fernhill'] = jsonEncode({
          'device_id': 'dev-app-1',
          'credential': 'A' * 44,
          'server_id': 'srv-fernhill',
        });

        // No ring poll in between: it reads the ringing call again on its
        // own, which is not what this counts.
        await startPush(ringPoll: const Duration(hours: 1));
        expect(pushApi.pendingReads.where((r) => r.handle == 'h-cold'), hasLength(1));
        expect(telecom.calls[missedEvent.provisionalCallId]?.displayName, 'Nordlicht Bäckerei');

        // The same wake coming by the event too is handled once.
        await telecom.simulatePush(
          const tc.PushWakePayload(handle: 'h-cold', serverId: 'srv-fernhill', kind: tc.PushWakeKind.incomingCall),
        );
        await _pumpMicrotasks(12);
        expect(pushApi.pendingReads.where((r) => r.handle == 'h-cold'), hasLength(1));
      });

      test('Answer or Decline before the push service knows the call still counts', () async {
        final api = _FakeApiCaller();
        callers['fernhill'] = api;
        await sync([_system('fernhill')]);
        pushApi.items['h-early'] = [_ringing('h-early', 'pending-98')];
        pushApi.items['h-declined'] = [_ringing('h-declined', 'pending-99')];
        secrets.values['push.fernhill'] = jsonEncode({
          'device_id': 'dev-app-1',
          'credential': 'A' * 44,
          'server_id': 'srv-fernhill',
        });
        // The app's process starts with the push: the person answers one call
        // and declines another on the call screen before Dart handles the wakes.
        await telecom.simulatePush(
          const tc.PushWakePayload(handle: 'h-early', serverId: 'srv-fernhill', kind: tc.PushWakeKind.incomingCall),
        );
        final answered = telecom.emittedEvents.whereType<tc.PushWakeReceivedEvent>().last;
        telecom.simulateSystemAnswer(answered.provisionalCallId!);
        await _pumpMicrotasks(12);
        await telecom.simulatePush(
          const tc.PushWakePayload(handle: 'h-declined', serverId: 'srv-fernhill', kind: tc.PushWakeKind.incomingCall),
        );
        final declined = telecom.emittedEvents.whereType<tc.PushWakeReceivedEvent>().last;
        telecom.simulateSystemEnd(declined.provisionalCallId!);
        await _pumpMicrotasks(12);
        telecom.recentWakes = [answered, declined];

        await startPush();
        expect(
          api.requests.where((r) => r.method == 'POST' && r.path == '/api/me/calls/pending-98/answer'),
          hasLength(1),
          reason: 'the Answer tapped before the app knew the call takes it',
        );
        expect(service.pushCallsOf('fernhill'), isEmpty, reason: 'the declined call is not followed');
      });

      test('a sign-in without a calling device registers only the alert token for the account, and its wakes read the account\'s items (#1614)', () async {
        // A person without an extension: the server gives no SIP credentials
        callers['fernhill'] = _FakeApiCaller()
          ..credentialsError = const ApiException(ApiFailure.refused, status: 409, code: 'no_extension');
        await sync([_system('fernhill')]);
        await startPush();
        expect(pushApi.registered, isEmpty, reason: 'no calling device');
        expect(pushApi.accountRegistered.map((r) => r.platform), [
          'ios_alert',
        ], reason: 'calls never wake an account registration');
        expect(pushApi.accountRegistered.single.deviceCredential, hasLength(44));
        pushApi.items['h-v'] = [const PushItem(handle: 'h-v', kind: 'voicemail', itemId: 'vm-9', state: 'new')];
        await telecom.simulatePush(
          tc.PushWakePayload(handle: 'h-v', serverId: 'srv-fernhill', kind: tc.PushWakeKind.alert),
        );
        await _pumpMicrotasks(12);
        expect(pushApi.pendingReads.last.deviceId, isEmpty, reason: 'the account route, not a device');
        expect(pushApi.pendingReads.last.credential, pushApi.accountRegistered.single.deviceCredential);
        expect(alerts.voicemails, [('fernhill', 'vm-9')]);
      });

      test(
        'a sign-in without an extension keeps its push state when the delete of the one before comes late',
        () async {
          final old = jsonEncode({'device_id': '', 'credential': 'A' * 44, 'server_id': 'srv-fernhill'});
          secrets.values['push.fernhill'] = old;
          secrets.refuseDeletes = true;
          expect(await repo.deleteSecret('fernhill', 'push.fernhill'), isFalse);
          secrets.refuseDeletes = false;

          callers['fernhill'] = _FakeApiCaller()
            ..credentialsError = const ApiException(ApiFailure.refused, status: 409, code: 'no_extension');
          await sync([_system('fernhill')]);
          await startPush();
          await _pumpUntil(() => pushApi.accountRegistered.isNotEmpty);
          await repo.retryDeletes();
          expect(secrets.values['push.fernhill'], contains(pushApi.accountRegistered.single.deviceCredential));
          expect(secrets.values['push.fernhill'], isNot(old));
        },
      );

      test(
        'a person who gets an extension moves the phone to the calling device when the app comes back (#1614)',
        () async {
          final caller = _FakeApiCaller()
            ..credentialsError = const ApiException(ApiFailure.refused, status: 409, code: 'no_extension');
          callers['fernhill'] = caller;
          await sync([_system('fernhill')]);
          await startPush();
          final account = pushApi.accountRegistered.single;
          expect(pushApi.registered, isEmpty);

          // Still without an extension: one notice, however often the app comes back
          await service.onAppResumed();
          await _pumpMicrotasks(12);
          await service.onAppResumed();
          await _pumpMicrotasks(12);
          expect(notices.where((n) => n.kind == CallNoticeKind.noExtension), hasLength(1));
          expect(pushApi.registered, isEmpty);

          // The administrator gives the person an extension
          caller.credentialsError = null;
          await service.onAppResumed();
          await _pumpUntil(() => pushApi.registered.length == 2);
          expect(pushApi.registered.map((r) => r.registration.platform), ['ios_voip', 'ios_alert']);
          expect(pushApi.registered.every((r) => r.deviceId == 'dev-app-1'), isTrue);
          final alert = pushApi.registered.last.registration;
          expect(alert.token, account.token, reason: 'the calling device takes the phone\'s alert token over');
          expect(alert.deviceCredential, isNot(account.deviceCredential), reason: 'a new credential for the device');

          pushApi.items['h-m'] = [const PushItem(handle: 'h-m', kind: 'message', itemId: 'c-3', state: 'new')];
          await telecom.simulatePush(
            tc.PushWakePayload(handle: 'h-m', serverId: 'srv-fernhill', kind: tc.PushWakeKind.alert),
          );
          await _pumpMicrotasks(12);
          expect(pushApi.pendingReads.last.deviceId, 'dev-app-1', reason: 'the device route now');
        },
      );

      test('a cold start before the SIP credentials keeps the calling device\'s registration and registers nothing for the account (#1614)', () async {
        // A person with an extension and a registered calling device. A
        // wake starts the app; the call engine has no SIP credentials yet,
        // the push service starts first.
        pushApi.items['h-cold'] = [_ringing('h-cold', 'pending-97')];
        await telecom.simulatePush(
          const tc.PushWakePayload(handle: 'h-cold', serverId: 'srv-fernhill', kind: tc.PushWakeKind.incomingCall),
        );
        telecom.recentWakes = [telecom.emittedEvents.whereType<tc.PushWakeReceivedEvent>().last];
        final stored = jsonEncode({'device_id': 'dev-app-1', 'credential': 'A' * 44, 'server_id': 'srv-fernhill'});
        secrets.values['push.fernhill'] = stored;
        await startPush(ringPoll: const Duration(hours: 1));
        await _pumpMicrotasks(24);
        expect(pushApi.accountRegistered, isEmpty, reason: 'a device not known yet is no "no extension"');
        expect(secrets.values['push.fernhill'], stored, reason: 'the calling device\'s state stays');
        // The engine gets its SIP credentials: the device registers again, never the account
        await sync([_system('fernhill')]);
        await _pumpUntil(() => pushApi.registered.isNotEmpty);
        expect(pushApi.registered.every((r) => r.deviceId == 'dev-app-1'), isTrue);
        expect(pushApi.accountRegistered, isEmpty);
      });

      test(
        'a person whose extension is taken away while the app runs moves to the account\'s notices, and back (#1614)',
        () async {
          final caller = _FakeApiCaller();
          callers['fernhill'] = caller;
          await sync([_system('fernhill')]);
          await startPush();
          await _pumpUntil(() => pushApi.registered.length == 2);
          expect(pushApi.accountRegistered, isEmpty);
          expect(service.noExtensionOf('fernhill'), isFalse);

          // The administrator takes the extension away: the registrar refuses
          // the device, the server says "no extension"
          caller.credentialsError = const ApiException(ApiFailure.refused, status: 409, code: 'no_extension');
          uas['fernhill']!.onRegistrationFailed?.call(403);
          await _pumpUntil(() => pushApi.accountRegistered.isNotEmpty);
          expect(service.noExtensionOf('fernhill'), isTrue);
          expect(service.appDeviceOf('fernhill'), isNull, reason: 'the dead calling device is dropped');
          expect(pushApi.accountRegistered.map((r) => r.platform), ['ios_alert']);
          pushApi.items['h-f'] = [const PushItem(handle: 'h-f', kind: 'fax', itemId: 'fx-4', state: 'new')];
          await telecom.simulatePush(
            tc.PushWakePayload(handle: 'h-f', serverId: 'srv-fernhill', kind: tc.PushWakeKind.alert),
          );
          await _pumpMicrotasks(12);
          expect(pushApi.pendingReads.last.deviceId, isEmpty, reason: 'the account route');

          // The extension comes back: the next return to the app moves the phone to the device
          caller.credentialsError = null;
          final before = pushApi.registered.length;
          await service.onAppResumed();
          await _pumpUntil(() => pushApi.registered.length >= before + 2);
          expect(service.noExtensionOf('fernhill'), isFalse);
          expect(pushApi.registered.last.deviceId, 'dev-app-1');
        },
      );

      test('message and voicemail wakes become notifications of the right phone system', () async {
        await sync([_system('fernhill')]);
        await startPush();
        pushApi.items['h-m'] = [const PushItem(handle: 'h-m', kind: 'message', itemId: 'conv-12', state: 'new')];
        pushApi.items['h-v'] = [const PushItem(handle: 'h-v', kind: 'voicemail', itemId: 'vm-3', state: 'new')];
        for (final handle in ['h-m', 'h-v']) {
          await telecom.simulatePush(
            tc.PushWakePayload(handle: handle, serverId: 'srv-fernhill', kind: tc.PushWakeKind.alert),
          );
        }
        await _pumpMicrotasks(12);
        expect(alerts.messages, [('fernhill', 'conv-12')]);
        expect(alerts.voicemails, [('fernhill', 'vm-3')]);
        expect(telecom.activeCalls, isEmpty);
      });
    });

    test('registration refusal surfaces typed CallNotice and notifies sign-out on 401', () async {
      final s1 = _system('fernhill');
      callers['fernhill'] = _FakeApiCaller()
        ..credentialsError = const ApiException(
          ApiFailure.refused,
          status: 401,
          code: 'session_required',
          message: 'Signed out',
        );
      await sync([s1]);
      await _pumpMicrotasks();

      expect(service.registrationStateOf('fernhill'), ce.RegistrationState.failed);
      expect(signedOutSystems, ['fernhill']);
      expect(notices.any((n) => n.kind == CallNoticeKind.signedOut), isTrue);

      // Also verify device_limit stops with deviceLimit notice.
      final s2 = _system('branch', host: 'pbx2.fernhill.example');
      callers['branch'] = _FakeApiCaller()
        ..credentialsError = const ApiException(
          ApiFailure.refused,
          status: 409,
          code: 'device_limit',
          message: 'Too many devices',
        );
      await sync([s2], activeId: 'branch');
      await _pumpMicrotasks();
      expect(service.registrationStateOf('branch'), ce.RegistrationState.failed);
      expect(notices.any((n) => n.kind == CallNoticeKind.deviceLimit), isTrue);
    });

    test('a phone that is missing is told with its reason, and comes back by itself (#3059)', () async {
      await noticeSub?.cancel();
      await service.dispose();
      const step = Duration(milliseconds: 10);
      service = build(phoneMissingAfter: step, phoneRetryAfter: step);
      noticeSub = service.notices.listen(notices.add);
      final api = callers['fernhill'] = _FakeApiCaller();
      Map<String, PhoneProblem> told() => service.phoneWatch.told.value;
      final sys = _system('fernhill');
      Future<void> until(bool Function() done) async {
        await _pumpUntil(done);
        expect(done(), isTrue, reason: 'told ${told()}, ${service.registrationStateOf('fernhill')}');
      }

      // Its sign-in cannot be read: no connection, so no engine either
      var readable = false;
      await service.syncSystems(
        [sys],
        activeSystemId: sys.id,
        connectionFor: (_) async => readable ? _conn(sys, api) : null,
      );
      await until(() => told()['fernhill'] == PhoneProblem.signInUnreadable);

      // Then the server refuses the device, for a while
      api.credentialsError = const ApiException(ApiFailure.refused, status: 409, code: 'device_limit');
      readable = true;
      await until(() => told()['fernhill'] == PhoneProblem.deviceLimit);
      final asked = api.requests.length;
      await until(() => api.requests.length > asked + 2);
      expect(notices.where((n) => n.kind == CallNoticeKind.deviceLimit), hasLength(1), reason: 'said once');

      api.credentialsError = null;
      await until(() => service.registrationStateOf('fernhill') == ce.RegistrationState.registered);
      expect(told(), isEmpty);

      // Somebody removed the device: it comes back only when the person asks
      final removed = uas['fernhill']!;
      removed.onDisconnected!(4404, 'device removed');
      await until(() => told()['fernhill'] == PhoneProblem.deviceRemoved);
      await Future<void>.delayed(step * 5);
      expect(uas['fernhill'], same(removed));
      service.connectPhone('fernhill');
      await until(() => told().isEmpty);
      expect(uas['fernhill'], isNot(same(removed)));
    });

    test('the connection hears of another network before its phone does, and not of none (#3336)', () async {
      final system = _system('fernhill');
      final told = <int>[];
      final connection = ServerConnection(
        address: system.address,
        cookies: CookieJar({'neopbx.sid': 'session-cookie-secret'}),
        caller: _FakeApiCaller(),
        openLive: () => Completer<WebSocket>().future,
        onNetworkChanged: () => told.add(uas['fernhill']!.reconnectCalls),
      );
      addTearDown(connection.close);
      await service.syncSystems([system], activeSystemId: system.id, connectionFor: (_) async => connection);
      await _pumpMicrotasks();
      final before = uas['fernhill']!.reconnectCalls;
      connectivity.emit(const ce.NetworkStatus.online(ce.NetworkType.mobile));
      await _pumpMicrotasks();
      expect(told, [before]);
      expect(uas['fernhill']!.reconnectCalls, before + 1);
      connectivity.emit(const ce.NetworkStatus.offline());
      await _pumpMicrotasks();
      expect(told, hasLength(1));
    });

    test('a phone another copy took tries once when the app opens and once on a new network', () async {
      await sync([_system('fernhill')]);
      Future<void> taken() async {
        uas['fernhill']!.onDisconnected!(4000, 'replaced');
        await _pumpMicrotasks();
        expect(service.registrationStateOf('fernhill'), ce.RegistrationState.failed);
      }

      await taken();
      final starts = uaStarts;
      await service.onAppResumed();
      await _pumpMicrotasks();
      expect(service.registrationStateOf('fernhill'), ce.RegistrationState.registered);

      await taken();
      connectivity.emit(const ce.NetworkStatus.online(ce.NetworkType.mobile));
      await _pumpMicrotasks();
      expect(service.registrationStateOf('fernhill'), ce.RegistrationState.registered);
      expect(uaStarts, starts + 2);

      await taken();
      connectivity.emit(const ce.NetworkStatus.offline());
      await _pumpMicrotasks();
      expect(service.registrationStateOf('fernhill'), ce.RegistrationState.failed);
      connectivity.emit(const ce.NetworkStatus.online(ce.NetworkType.mobile));
      await _pumpMicrotasks();
      expect(service.registrationStateOf('fernhill'), ce.RegistrationState.registered);
      expect(uaStarts, starts + 3);
    });

    // A refused password counts towards the block of the address, which an office shares (docs/security.md)
    for (final (reason, code, passwords) in const [
      (PhoneProblem.refused, '', 1),
      (PhoneProblem.deviceLimit, 'device_limit', 0),
      (PhoneProblem.deviceDisabled, 'device_disabled', 0),
      (PhoneProblem.signedOut, 'token_invalid', 0),
    ]) {
      testWidgets('ten minutes of ${reason.name} send $passwords passwords to Asterisk (#3059)', (tester) async {
        unawaited(service.dispose());
        await tester.pump();
        final api = callers['fernhill'] = _FakeApiCaller();
        if (code.isNotEmpty) {
          api.credentialsError = ApiException(
            ApiFailure.refused,
            status: reason == PhoneProblem.signedOut ? 401 : 409,
            code: code,
          );
        }
        refusing.add('fernhill');
        service = build();
        final sys = _system('fernhill');
        unawaited(service.syncSystems([sys], activeSystemId: sys.id, connectionFor: (_) async => _conn(sys, api)));
        for (var second = 0; second < 600; second++) {
          await tester.pump(const Duration(seconds: 1));
        }
        expect(service.phoneWatch.told.value, {'fernhill': reason});
        expect(uaStarts, passwords);
        final asked = api.requests.where((r) => r.path.endsWith('credentials')).length;
        expect(
          asked,
          reason == PhoneProblem.refused ? 2 : greaterThan(5),
          reason: 'the others go on asking the server',
        );

        // The person's own try goes out at once
        api.credentialsError = null;
        refusing.clear();
        service.connectPhone('fernhill');
        await tester.pump(const Duration(seconds: 1));
        expect(service.registrationStateOf('fernhill'), ce.RegistrationState.registered);
        unawaited(service.dispose());
        await tester.pump(const Duration(seconds: 1));
      }, timeout: const Timeout(Duration(seconds: 25)));
    }

    test('a sign-out that never ends is said, and does not keep the next sign-in from its phone (#3059)', () async {
      await noticeSub?.cancel();
      await service.dispose();
      service = build(
        phoneMissingAfter: const Duration(milliseconds: 10),
        removeLimit: const Duration(milliseconds: 300),
      );
      noticeSub = service.notices.listen(notices.add);
      final sys = _system('fernhill');
      await sync([sys]);
      final before = uas['fernhill']!..stopHangs = true;

      final signingOut = sync([sys.copyWith(signedIn: false)]);
      await _pumpMicrotasks();
      final signingIn = sync([sys]);
      await _pumpUntil(() => service.phoneWatch.told.value.isNotEmpty);
      expect(service.phoneWatch.told.value.keys, ['fernhill']);
      expect(uas['fernhill'], same(before), reason: 'told while the sign-out still holds the sync up');

      await Future.wait([signingOut, signingIn]);
      expect(uas['fernhill'], isNot(same(before)));
      expect(service.registrationStateOf('fernhill'), ce.RegistrationState.registered);
      expect(service.phoneWatch.told.value, isEmpty);
    }, timeout: const Timeout(Duration(seconds: 20)));

    testWidgets('the wait for a sign-out that hangs ends with the service', (tester) async {
      final api = callers['fernhill'] = _FakeApiCaller();
      final sys = _system('fernhill');
      unawaited(service.dispose());
      await tester.pump();
      service = build();
      Future<void> sync(PhoneSystem s) =>
          service.syncSystems([s], activeSystemId: s.id, connectionFor: (_) async => _conn(s, api));
      unawaited(sync(sys));
      await tester.pump(const Duration(seconds: 1));
      uas['fernhill']!.stopHangs = true;
      var ended = false;
      unawaited(sync(sys.copyWith(signedIn: false)).whenComplete(() => ended = true));
      await tester.pump(const Duration(seconds: 1));
      expect(ended, isFalse);
      unawaited(service.dispose());
      await tester.pump();
      await tester.pump();
      // A timer that is left fails the test at its end
      expect(ended, isTrue);
    }, timeout: const Timeout(Duration(seconds: 25)));

    test('elsewhere call strip populates from live event + GET /api/me/calls and takes call here', () async {
      final s1 = _system('fernhill');
      final api = _FakeApiCaller()
        ..deviceId = 'dev-app-1'
        ..ownCalls = [
          <String, Object?>{
            'id': 'call-desk-9',
            'state': 'talking',
            'direction': 'outbound',
            'device_id': 'dev-desk-other',
            'device_name': 'Desktop app',
            'ringing_device_ids': <Object?>[],
            'remote': <String, Object?>{
              'extension_id': '',
              'extension': '',
              'name': 'Nordlicht Bäckerei',
              'device_id': '',
              'number': '+493023125417',
              'trunk_id': 'tr-1',
            },
            'on_hold': false,
            'emergency': false,
            'help_line': false,
            'movable': true,
            'started_at': now.toIso8601String(),
          },
        ];
      callers['fernhill'] = api;
      await sync([s1]);

      service.handleLiveMessage('fernhill', LiveMessage('call.answered', now, const {'type': 'call.answered'}));
      await _pumpMicrotasks();
      expect(service.elsewhereCall?.id, 'call-desk-9');
      expect(service.elsewhereCall?.deviceName, 'Desktop app');

      await service.takeElsewhereCall(service.elsewhereCall!);
      await _pumpMicrotasks();
      expect(api.requests.any((r) => r.method == 'POST' && r.path == '/api/me/calls/call-desk-9/take'), isTrue);
    });

    test('posts call quality summary on hangup and retries 404 up to 3 times', () async {
      final s1 = _system('fernhill');
      final api = _FakeApiCaller()
        ..deviceId = 'dev-app-1'
        ..qualityFailuresRemaining = 2;
      final qMedia = _FakeMediaEngine();
      final qUas = <String, _FakeSipUa>{};
      final qService = MobileCallService(
        telecom: telecom,
        permissions: permissions,
        phoneDialer: dialer,
        connectivity: connectivity,
        tonePlayer: tones,
        clock: () => now,
        qualityRetryDelay: Duration.zero,
        tickInterval: const Duration(hours: 1),
        engineBuilder: (systemId, config) => ce.CallEngine(
          ce.CallEngineConfig(
            socketBase: config.socketBase,
            credentialProvider: config.credentialProvider,
            iceServerProvider: config.iceServerProvider,
            connectivityMonitor: config.connectivityMonitor,
            audioRouteController: config.audioRouteController,
            noiseSuppressionController: config.noiseSuppressionController,
            mergeDelegate: config.mergeDelegate,
            mayComeBack: config.mayComeBack,
            mediaEngine: qMedia,
            userAgentFactory: (uaCfg) {
              final ua = _FakeSipUa(uaCfg);
              qUas[systemId] = ua;
              return ua;
            },
            clock: config.clock,
            statisticsInterval: const Duration(milliseconds: 20),
          ),
        ),
      );
      addTearDown(qService.dispose);

      await qService.syncSystems([s1], activeSystemId: 'fernhill', connectionFor: (_) async => _conn(s1, api));
      await _pumpMicrotasks();

      await qService.call('201');
      await _pumpMicrotasks();
      final pc = qMedia.peerConnections.last;
      pc.nextStats = [
        ce.RtcStatEntry(type: 'codec', id: 'c1', values: {'mimeType': 'audio/opus'}),
        ce.RtcStatEntry(
          type: 'inbound-rtp',
          id: 'in1',
          values: {
            'kind': 'audio',
            'codecId': 'c1',
            'packetsReceived': 100,
            'packetsLost': 0,
            'jitter': 0.004,
            'bytesReceived': 20000,
            'totalSamplesReceived': 48000,
            'concealedSamples': 0,
          },
        ),
        ce.RtcStatEntry(
          type: 'candidate-pair',
          id: 'cp1',
          values: {'state': 'succeeded', 'nominated': true, 'currentRoundTripTime': 0.03},
        ),
      ];
      await qUas['fernhill']!.sessions.single.simulateRemoteAnswer();
      await Future<void>.delayed(const Duration(milliseconds: 35));
      now = now.add(const Duration(seconds: 2));
      pc.nextStats = [
        ce.RtcStatEntry(type: 'codec', id: 'c1', values: {'mimeType': 'audio/opus'}),
        ce.RtcStatEntry(
          type: 'inbound-rtp',
          id: 'in1',
          values: {
            'kind': 'audio',
            'codecId': 'c1',
            'packetsReceived': 200,
            'packetsLost': 15,
            'jitter': 0.06,
            'bytesReceived': 40000,
            'totalSamplesReceived': 96000,
            'concealedSamples': 1500,
          },
        ),
        ce.RtcStatEntry(
          type: 'candidate-pair',
          id: 'cp1',
          values: {'state': 'succeeded', 'nominated': true, 'currentRoundTripTime': 0.05},
        ),
      ];
      await Future<void>.delayed(const Duration(milliseconds: 35));

      expect(qService.current?.quality, CallQuality.weak);
      expect(qService.current?.qualityReason, QualityReason.packetLoss);

      qService.hangUp();
      await _pumpMicrotasks(12);
      final qualityPosts = api.requests.where((r) => r.method == 'POST' && r.path == '/api/webcaller/quality').toList();
      expect(qualityPosts.length, 3);
      expect(api.qualityFailuresRemaining, 0);
    });

    test('async CallsSwappedEvent after CallHeldEvents, mute echo guard, Bluetooth permission gate, concurrent syncSystems and multi-wake timeout/signout', () async {
      final s1 = _system('fernhill');
      final api = _FakeApiCaller()..deviceId = 'dev-app-1';
      callers['fernhill'] = api;

      // 1. Concurrent syncSystems calls must not create duplicate CallEngines.
      var uaCreations = 0;
      final raceTelecom = tc.FakeTelecom();
      final raceUas = <String, _FakeSipUa>{};
      final raceService = MobileCallService(
        telecom: raceTelecom,
        permissions: permissions,
        phoneDialer: dialer,
        connectivity: connectivity,
        tonePlayer: tones,
        wakeRegistrationTimeout: const Duration(milliseconds: 200),
        expectedTakeTimeout: const Duration(milliseconds: 60),
        engineBuilder: (systemId, config) => ce.CallEngine(
          ce.CallEngineConfig(
            socketBase: config.socketBase,
            credentialProvider: config.credentialProvider,
            iceServerProvider: config.iceServerProvider,
            connectivityMonitor: config.connectivityMonitor,
            audioRouteController: config.audioRouteController,
            noiseSuppressionController: config.noiseSuppressionController,
            mergeDelegate: config.mergeDelegate,
            mayComeBack: config.mayComeBack,
            mediaEngine: media,
            userAgentFactory: (uaCfg) {
              uaCreations++;
              final ua = _FakeSipUa(uaCfg);
              raceUas[systemId] = ua;
              return ua;
            },
            clock: config.clock,
            statisticsInterval: const Duration(hours: 1),
          ),
        ),
      );
      addTearDown(() async {
        await raceService.dispose();
        await raceTelecom.dispose();
      });

      await Future.wait([
        raceService.syncSystems(
          [s1],
          activeSystemId: 'fernhill',
          connectionFor: (_) async {
            await Future<void>.delayed(const Duration(milliseconds: 10));
            return _conn(s1, api);
          },
        ),
        raceService.syncSystems(
          [s1],
          activeSystemId: 'fernhill',
          connectionFor: (_) async {
            await Future<void>.delayed(const Duration(milliseconds: 5));
            return _conn(s1, api);
          },
        ),
      ]);
      await _pumpMicrotasks();
      expect(uaCreations, 1);

      // 2. Two concurrent push wakes + wake timeout cleanup.
      await raceTelecom.reportIncomingCall(const tc.IncomingCallRequest(callId: 'prov-a', handle: 'Incoming call'));
      await raceTelecom.reportIncomingCall(const tc.IncomingCallRequest(callId: 'prov-b', handle: 'Incoming call'));
      final wakeResults = await Future.wait([
        raceService.handleWake(callId: 'wake-a', systemId: 'fernhill', provisionalCallId: 'prov-a'),
        raceService.handleWake(callId: 'wake-b', systemId: 'fernhill', provisionalCallId: 'prov-b'),
      ]);
      expect(wakeResults.every((r) => r.accepted), isTrue);

      // Arrive wake-a immediately; let wake-b time out and verify prov-b is dismissed in Telecom!
      final wakeASession = raceUas['fernhill']!.simulateIncoming(number: '201', takeCallId: 'wake-a');
      await _pumpMicrotasks();
      expect(wakeASession.answered, isTrue);
      expect(raceTelecom.calls['prov-a']?.state, tc.FakeCallState.active);

      await Future<void>.delayed(const Duration(milliseconds: 90));
      await _pumpMicrotasks();
      expect(raceTelecom.calls['prov-b']?.state, tc.FakeCallState.ended);
      expect(raceTelecom.calls['prov-b']?.endReason, tc.TelecomEndReason.failed);

      // 3. Asynchronous CallsSwappedEvent arriving AFTER CallHeldEvents settled (real iOS/Android IPC order).
      raceService.addPerson('203');
      await _pumpMicrotasks();
      final sB = raceUas['fernhill']!.sessions.last;
      await sB.simulateRemoteAnswer();
      await _pumpMicrotasks();
      expect(raceService.current?.party.number, '203');
      expect(raceService.current?.onHoldCall?.number, '201');

      final tid203 = raceTelecom.activeCalls.firstWhere((c) => c.handle == '203').callId;
      raceTelecom.simulateSystemHold(tid203, held: true);
      await _pumpMicrotasks();
      raceTelecom.simulateSystemHold('prov-a', held: false);
      await _pumpMicrotasks();
      expect(raceService.current?.party.number, '201');
      // Now emit CallsSwappedEvent on a later turn as native CallKit does: must NOT swap back to 203!
      final reInvitesBefore = wakeASession.sentReInvites.length + sB.sentReInvites.length;
      raceTelecom.simulateSystemSwap(activeCallId: tid203, heldCallId: 'prov-a');
      await _pumpMicrotasks();
      expect(raceService.current?.party.number, '201');
      expect(raceService.current?.onHoldCall?.number, '203');
      expect(wakeASession.sentReInvites.length + sB.sentReInvites.length, reInvitesBefore);

      // 4. Rapid setMuted(true) -> setMuted(false) does not get stuck muted by echoed CallMutedEvent(true).
      raceService.setMuted(true);
      raceService.setMuted(false);
      await _pumpMicrotasks();
      expect(raceService.current?.muted, isFalse);

      // 5. Bluetooth route selection gates on BLUETOOTH_CONNECT only (not notifications) and aborts if denied.
      raceTelecom.simulateAudioRoutes(const [
        tc.AudioRoute(id: 'earpiece', name: 'Earpiece', type: tc.TelecomAudioRouteType.earpiece, isCurrent: true),
        tc.AudioRoute(id: 'bt-1', name: 'Headset', type: tc.TelecomAudioRouteType.bluetooth, isCurrent: false),
      ]);
      await _pumpMicrotasks();
      permissions.bluetooth = PermissionState.notDetermined;
      permissions.requestBluetoothResult = PermissionState.denied;
      final askedKinds = <CallPermissionKind>[];
      raceService.onRequestPermission = (kind) async {
        askedKinds.add(kind);
        return true;
      };
      raceService.setAudioRoute('bt-1');
      await _pumpMicrotasks();
      expect(askedKinds, [CallPermissionKind.bluetooth]);
      expect(permissions.requestedBluetoothCount, 1);
      expect(permissions.requestedNotificationsCount, 0);
      expect(raceService.audioBridge.currentTelecomRoute?.id, 'earpiece');
    });

    test('shares ServerConnection.acquireLiveEvents lease without opening a second socket', () async {
      var liveSocketsOpened = 0;
      WebSocket? serverSocket;
      final wsServer = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      addTearDown(() async {
        await serverSocket?.close();
        await wsServer.close(force: true);
      });
      wsServer.listen((req) async {
        if (req.uri.path == '/ws/console-events') {
          liveSocketsOpened++;
          serverSocket = await WebSocketTransformer.upgrade(req);
        } else {
          req.response.statusCode = 404;
          await req.response.close();
        }
      });

      final sys = _system('fernhill');
      final apiCaller = _FakeApiCaller();
      int ownCallsCount() => apiCaller.requests.where((r) => r.method == 'GET' && r.path == '/api/me/calls').length;
      final conn = ServerConnection(
        address: sys.address,
        cookies: CookieJar({'neopbx.sid': 'session-cookie-secret'}),
        caller: apiCaller,
        openLive: () => WebSocket.connect('ws://127.0.0.1:${wsServer.port}/ws/console-events'),
      );
      addTearDown(conn.close);

      // Acquire one lease (simulating chat/dialpad) and sync MobileCallService on the same ServerConnection.
      final otherLease = conn.acquireLiveEvents();
      await service.syncSystems([sys], activeSystemId: sys.id, connectionFor: (_) async => conn);
      for (var i = 0; i < 40 && conn.liveEvents().state.status != LiveStatus.open; i++) {
        await Future<void>.delayed(const Duration(milliseconds: 15));
      }
      expect(conn.liveEvents().state.status, LiveStatus.open);
      expect(liveSocketsOpened, 1);

      // Push a call.answered frame over the single shared socket and confirm MobileCallService refreshes own calls.
      final beforeOwnCalls = ownCallsCount();
      serverSocket!.add(jsonEncode({'type': 'call.answered', 'at': '2026-12-07T18:00:00Z'}));
      for (var i = 0; i < 40 && ownCallsCount() == beforeOwnCalls; i++) {
        await Future<void>.delayed(const Duration(milliseconds: 15));
      }
      expect(ownCallsCount(), greaterThan(beforeOwnCalls));

      // Signing out in MobileCallService releases its lease while keeping the socket open for otherLease.
      await service.syncSystems(
        [sys.copyWith(signedIn: false)],
        activeSystemId: sys.id,
        connectionFor: (_) async => conn,
      );
      await _pumpMicrotasks();
      expect(conn.liveEvents().state.status, LiveStatus.open);

      // Releasing the final lease stops the shared socket cleanly.
      await otherLease.release();
      expect(conn.liveEvents().state.status, LiveStatus.stopped);
      expect(liveSocketsOpened, 1);
    });

    test('sendToVoicemail and reply use POST /api/me/calls/{id}/voicemail and /reply', () async {
      final sys = _system('fernhill');
      final api = _FakeApiCaller()..deviceId = 'dev-app-1';
      callers['fernhill'] = api;

      await sync([sys], activeId: 'fernhill');
      await _pumpMicrotasks();

      api.ownCalls = [
        <String, Object?>{
          'id': 'ring-42',
          'state': 'ringing',
          'direction': 'internal',
          'device_id': '',
          'device_name': '',
          'ringing_device_ids': <Object?>['dev-app-1'],
          'remote': <String, Object?>{
            'extension_id': 'ext-201',
            'extension': '201',
            'name': 'Jonas',
            'device_id': 'dev-201',
            'number': '201',
            'trunk_id': '',
          },
          'on_hold': false,
          'emergency': false,
          'help_line': false,
          'movable': false,
          'started_at': now.toIso8601String(),
        },
      ];
      final inc1 = uas['fernhill']!.simulateIncoming(number: '201', displayName: 'Jonas');
      await _pumpMicrotasks();
      expect(service.current?.phase, CallPhase.incoming);

      service.sendToVoicemail();
      await _pumpMicrotasks();
      expect(api.requests.any((r) => r.method == 'POST' && r.path == '/api/me/calls/ring-42/voicemail'), isTrue);
      expect(inc1.hungUp, isFalse);
      inc1.simulateRemoteEnd();
      await _pumpMicrotasks();

      api.ownCalls = [
        <String, Object?>{
          'id': 'ring-43',
          'state': 'ringing',
          'direction': 'internal',
          'device_id': '',
          'device_name': '',
          'ringing_device_ids': <Object?>['dev-app-1'],
          'remote': <String, Object?>{
            'extension_id': 'ext-201',
            'extension': '201',
            'name': 'Jonas',
            'device_id': 'dev-201',
            'number': '201',
            'trunk_id': '',
          },
          'on_hold': false,
          'emergency': false,
          'help_line': false,
          'movable': false,
          'started_at': now.toIso8601String(),
        },
      ];
      final inc2 = uas['fernhill']!.simulateIncoming(number: '201', displayName: 'Jonas');
      await _pumpMicrotasks();
      service.reply('In a meeting, back at 3.');
      await _pumpMicrotasks();
      expect(api.requests.any((r) => r.method == 'POST' && r.path == '/api/me/calls/ring-43/reply'), isTrue);
      expect(inc2.hungUp, isFalse);
      inc2.simulateRemoteEnd();
      await _pumpMicrotasks();
    });
  });

  group('MobileCallService over real DPoP app sessions (#760)', () {
    // Real sockets here; the tests after this group get flutter_test's
    // stand-in back, so their connections never reach the network.
    HttpOverrides? before;
    setUp(() {
      before = HttpOverrides.current;
      HttpOverrides.global = null;
    });
    tearDown(() => HttpOverrides.global = before);

    test('registers via POST /api/app/sip-credentials and DPoP /ws/sip without Origin or cookies, and rotates expired access token on reconnect', () async {
      final server = _RealDpopSipServer();
      await server.start();
      addTearDown(server.close);

      final keys = MemoryInstallKeyStore();
      await keys.ensureKey('key-fernhill');
      AppSessionCredentials? stored = AppSessionCredentials(
        sessionId: 'sess-app-1',
        keyId: 'key-fernhill',
        accessToken: server.currentAccessToken,
        refreshToken: server.currentRefreshToken,
        accessExpiresAt: DateTime.now().toUtc().add(const Duration(minutes: 10)),
        refreshExpiresAt: DateTime.now().toUtc().add(const Duration(days: 90)),
      );
      final revokedReasons = <AppSignOutReason>[];
      final reachabilityBlocks = <AppReachabilityBlock?>[];

      final factory = HttpConnectionFactory(client: HttpClient.new);
      final conn = factory.connectApp(
        systemId: 'fernhill',
        address: server.address,
        session: stored,
        keyStore: keys,
        readStored: () async => stored,
        writeStored: (next) async {
          stored = next;
          return true;
        },
        onRevoked: (reason, _) async => revokedReasons.add(reason),
        onReachabilityChanged: reachabilityBlocks.add,
        lock: MemorySessionRefreshLock(),
      );
      addTearDown(conn.close);

      final telecom = tc.FakeTelecom();
      final tones = FakeCallTonePlayer();
      final media = _FakeMediaEngine();
      final signedOutSystems = <String>[];
      final service = MobileCallService(
        telecom: telecom,
        permissions: FakeAppPermissions(),
        phoneDialer: FakePhoneDialer(countryIsoValue: 'DE', modelName: 'Pixel 9'),
        connectivity: const ce.StaticConnectivityMonitor(),
        tonePlayer: tones,
        tickInterval: const Duration(hours: 1),
        onSignedOut: (id, _) async => signedOutSystems.add(id),
        engineBuilder: (_, config) => ce.CallEngine(
          ce.CallEngineConfig(
            socketBase: config.socketBase,
            credentialProvider: config.credentialProvider,
            socketConnector: config.socketConnector,
            iceServerProvider: config.iceServerProvider,
            connectivityMonitor: config.connectivityMonitor,
            audioRouteController: config.audioRouteController,
            noiseSuppressionController: config.noiseSuppressionController,
            mergeDelegate: config.mergeDelegate,
            mayComeBack: config.mayComeBack,
            mediaEngine: media,
            reconnectMin: const Duration(milliseconds: 20),
            reconnectMax: const Duration(milliseconds: 60),
            keepAliveInterval: Duration.zero,
            statisticsInterval: const Duration(hours: 1),
          ),
        ),
      );
      addTearDown(() async {
        await service.dispose();
        await telecom.dispose();
        await tones.dispose();
      });

      final sys = PhoneSystem(
        id: 'fernhill',
        address: server.address,
        name: 'Fernhill IT',
        version: '0.0.116',
        username: 'e2e_owner',
        displayName: 'Clara Fernhill',
        extension: '200',
        signedIn: true,
        installKeyId: 'key-fernhill',
      );

      await service.syncSystems([sys], activeSystemId: 'fernhill', connectionFor: (_) async => conn);
      await server.waitUntil(() => service.registrationStateOf('fernhill') == ce.RegistrationState.registered);

      expect(service.deviceIdOf('fernhill'), 'dev-dpop-1');
      expect(server.sawLegacyWebcallerCreds, isFalse);
      expect(server.sawCookieOrOrigin, isFalse);
      expect(server.sipCredentialCalls, 1);
      expect(server.sipUpgrades, 1);
      expect(server.registerCount, 1);

      // Expire the 10-minute access token on the server and drop /ws/sip (1011):
      // reconnect hits 401 on /ws/sip, refreshes via POST /api/app/refresh,
      // persists rotated tokens, dials /ws/sip with a fresh jti and re-registers.
      server.expireCurrentAccessToken();
      await server.dropActiveSipSockets(1011, 'network blip');
      await server.waitUntil(
        () =>
            server.refreshCalls >= 1 &&
            server.registerCount >= 2 &&
            service.registrationStateOf('fernhill') == ce.RegistrationState.registered,
        describe: () =>
            'refresh=${server.refreshCalls} regCount=${server.registerCount} upgrades=${server.sipUpgrades} state=${service.registrationStateOf("fernhill")} revoked=$revokedReasons signedOut=$signedOutSystems',
      );

      expect(stored?.accessToken, server.currentAccessToken);
      expect(stored?.refreshToken, server.currentRefreshToken);
      expect(server.sawCookieOrOrigin, isFalse);
      expect(revokedReasons, isEmpty);
      expect(signedOutSystems, isEmpty);
    });

    test('a session ended that the call service reports for an older sign-in leaves the newer one signed in', () async {
      final server = _RealDpopSipServer();
      await server.start();
      addTearDown(server.close);
      final sys = PhoneSystem(
        id: 'fernhill',
        address: server.address,
        name: 'Fernhill IT',
        username: 'e2e_owner',
        extension: '200',
        signedIn: true,
        installKeyId: 'key-fernhill',
      );
      final (prefs, secrets) = storesWith([sys]);
      await secrets.write(
        sys.sessionKey,
        AppSessionCredentials(
          sessionId: 'sess-app-1',
          keyId: 'key-fernhill',
          accessToken: server.currentAccessToken,
          refreshToken: server.currentRefreshToken,
          accessExpiresAt: DateTime.now().toUtc().add(const Duration(minutes: 10)),
          refreshExpiresAt: DateTime.now().toUtc().add(const Duration(days: 90)),
        ).encode(),
      );
      final keys = MemoryInstallKeyStore();
      await keys.ensureKey('key-fernhill');
      await keys.ensureKey('key-new');
      final telecom = tc.FakeTelecom();
      final container = ProviderContainer(
        retry: (_, _) => null,
        overrides: [
          appConfigProvider.overrideWithValue(const AppConfig(allowPlainHttp: true)),
          preferencesProvider.overrideWithValue(prefs),
          secretStoreProvider.overrideWithValue(secrets),
          installKeyStoreProvider.overrideWithValue(keys),
          sessionRefreshLockProvider.overrideWithValue(MemorySessionRefreshLock()),
          connectionFactoryProvider.overrideWithValue(HttpConnectionFactory(client: HttpClient.new)),
          telecomProvider.overrideWithValue(telecom),
          appPermissionsProvider.overrideWithValue(FakeAppPermissions()),
          phoneDialerProvider.overrideWithValue(FakePhoneDialer(countryIsoValue: 'DE')),
          connectivityMonitorProvider.overrideWithValue(const ce.StaticConnectivityMonitor()),
          callTonePlayerProvider.overrideWithValue(FakeCallTonePlayer()),
          callAudioServiceProvider.overrideWithValue(FakeCallAudioService()),
          callEngineBuilderProvider.overrideWithValue(
            (_, config) => ce.CallEngine(
              ce.CallEngineConfig(
                socketBase: config.socketBase,
                credentialProvider: config.credentialProvider,
                iceServerProvider: config.iceServerProvider,
                connectivityMonitor: config.connectivityMonitor,
                audioRouteController: config.audioRouteController,
                noiseSuppressionController: config.noiseSuppressionController,
                mergeDelegate: config.mergeDelegate,
                mayComeBack: config.mayComeBack,
                mediaEngine: _FakeMediaEngine(),
                userAgentFactory: _FakeSipUa.new,
                clock: config.clock,
                statisticsInterval: const Duration(hours: 1),
              ),
            ),
          ),
        ],
      );
      addTearDown(() async {
        container.dispose();
        await telecom.dispose();
      });
      await container.read(phoneSystemsProvider.future);
      final service = container.read(mobileCallServiceProvider);
      await server.waitUntil(() => service.registrationStateOf('fernhill') == ce.RegistrationState.registered);

      // The person signs in again; the call service then reports the old
      // session ended (its connection's register refused).
      await container
          .read(phoneSystemsProvider.notifier)
          .addAppSession(
            sys,
            AppSessionCredentials(
              sessionId: 'sess-app-new',
              keyId: 'key-new',
              accessToken: server.currentAccessToken,
              refreshToken: server.currentRefreshToken,
              accessExpiresAt: DateTime.now().toUtc().add(const Duration(minutes: 10)),
              refreshExpiresAt: DateTime.now().toUtc().add(const Duration(days: 90)),
            ),
          );
      await service.onSignedOut!('fernhill', 'sess-app-1');
      final now = container.read(phoneSystemsProvider).value!.byId('fernhill')!;
      expect(now.signedIn, isTrue, reason: 'the newer sign-in stays');
      expect(now.installKeyId, 'key-new');

      // Its own session reported ended signs it out.
      await service.onSignedOut!('fernhill', 'sess-app-new');
      expect(container.read(phoneSystemsProvider).value!.byId('fernhill')!.signedIn, isFalse);
    });

    /// The app's own providers with [systems] signed in at [server], calls through fake user agents.
    Future<ProviderContainer> signedInApp(_RealDpopSipServer server, List<PhoneSystem> systems) async {
      final (prefs, secrets) = storesWith(systems);
      final keys = MemoryInstallKeyStore();
      for (final s in systems) {
        await keys.ensureKey(s.installKeyId);
        await secrets.write(s.sessionKey, server.session('sess-${s.id}', s.installKeyId).encode());
      }
      await keys.ensureKey('key-new');
      final telecom = tc.FakeTelecom();
      final container = ProviderContainer(
        retry: (_, _) => null,
        overrides: [
          appConfigProvider.overrideWithValue(const AppConfig(allowPlainHttp: true)),
          preferencesProvider.overrideWithValue(prefs),
          secretStoreProvider.overrideWithValue(secrets),
          installKeyStoreProvider.overrideWithValue(keys),
          sessionRefreshLockProvider.overrideWithValue(MemorySessionRefreshLock()),
          connectionFactoryProvider.overrideWithValue(HttpConnectionFactory(client: HttpClient.new)),
          spentTokenNotesProvider.overrideWithValue(MemorySpentTokenNotes()),
          telecomProvider.overrideWithValue(telecom),
          appPermissionsProvider.overrideWithValue(FakeAppPermissions()),
          phoneDialerProvider.overrideWithValue(FakePhoneDialer(countryIsoValue: 'DE')),
          connectivityMonitorProvider.overrideWithValue(const ce.StaticConnectivityMonitor()),
          callTonePlayerProvider.overrideWithValue(FakeCallTonePlayer()),
          callAudioServiceProvider.overrideWithValue(FakeCallAudioService()),
          callEngineBuilderProvider.overrideWithValue(
            (_, config) => ce.CallEngine(
              ce.CallEngineConfig(
                socketBase: config.socketBase,
                credentialProvider: config.credentialProvider,
                iceServerProvider: config.iceServerProvider,
                connectivityMonitor: config.connectivityMonitor,
                audioRouteController: config.audioRouteController,
                noiseSuppressionController: config.noiseSuppressionController,
                mergeDelegate: config.mergeDelegate,
                mayComeBack: config.mayComeBack,
                mediaEngine: _FakeMediaEngine(),
                userAgentFactory: _FakeSipUa.new,
                clock: config.clock,
                statisticsInterval: const Duration(hours: 1),
              ),
            ),
          ),
        ],
      );
      addTearDown(() async {
        container.dispose();
        await telecom.dispose();
      });
      await container.read(phoneSystemsProvider.future);
      container.listen(mobileCallServiceProvider, (_, _) {});
      return container;
    }

    PhoneSystem at(_RealDpopSipServer server, String id, {String username = 'e2e_owner', String? key}) => PhoneSystem(
      id: id,
      address: server.address,
      name: id,
      username: username,
      extension: '200',
      signedIn: true,
      installKeyId: key ?? 'key-$id',
    );

    // How the person got out, and as whom they come back (#3059)
    final waysBackIn = <String, (Future<void> Function(PhoneSystemsController), String)>{
      'a sign-out': ((c) => c.signOut('fernhill'), 'e2e_owner'),
      'a sign-out, as somebody else': ((c) => c.signOut('fernhill'), 'e2e_receptionist'),
      'a session the server ended': (
        (c) => c.markSignedOut('fernhill', reason: AppSignOutReason.refreshRefused),
        'e2e_owner',
      ),
    };
    for (final MapEntry(key: way, value: (leave, username)) in waysBackIn.entries) {
      test('signing in again after $way registers the phone and reads the status, with no restart (#3059)', () async {
        final server = _RealDpopSipServer();
        final other = _RealDpopSipServer();
        await server.start();
        await other.start();
        addTearDown(server.close);
        addTearDown(other.close);
        final container = await signedInApp(server, [at(server, 'fernhill')]);
        final systems = container.read(phoneSystemsProvider.notifier);
        // A second phone system stays signed in all the while
        await container.read(installKeyStoreProvider).ensureKey('key-branch');
        await systems.addAppSession(at(other, 'branch'), other.session('sess-branch', 'key-branch'));
        await systems.setActive('fernhill');
        final service = container.read(mobileCallServiceProvider);
        ce.RegistrationState? phone(String id) => service.registrationStateOf(id);
        await server.waitUntil(
          () =>
              phone('fernhill') == ce.RegistrationState.registered &&
              phone('branch') == ce.RegistrationState.registered,
        );
        // What the app's pages hold while they are open
        container.listen(connectionProvider('fernhill'), (_, _) {});
        final status = container.listen(myStatusProvider, (_, _) {});
        await container.read(myStatusProvider.future);
        final before = server.sipCredentialCalls;

        await leave(systems);
        await systems.addAppSession(
          at(server, 'fernhill', username: username, key: 'key-new'),
          server.session('sess-new', 'key-new'),
        );

        await server.waitUntil(
          () => server.sipCredentialCalls > before && phone('fernhill') == ce.RegistrationState.registered,
          describe: () => 'credentials=${server.sipCredentialCalls} before=$before state=${phone('fernhill')}',
        );
        await server.waitUntil(() => status.read().value?.number == '200');
        expect(phone('branch'), ce.RegistrationState.registered, reason: 'the other phone system keeps its phone');
      });
    }

    for (final own in [false, true]) {
      test(
        own
            ? 'a sign-out during an emergency call on a computer leaves its phone the session until the hang-up (#2598)'
            : 'an emergency call on a computer outlives a renewal the server refused: the session ends at once and the call goes on until the hang-up (#1189, #2598)',
        () async {
          debugDefaultTargetPlatformOverride = TargetPlatform.linux;
          addTearDown(() => debugDefaultTargetPlatformOverride = null);
          final server = _RealDpopSipServer();
          await server.start();
          addTearDown(server.close);

          final sys = PhoneSystem(
            id: 'fernhill',
            address: server.address,
            name: 'Fernhill IT',
            username: 'e2e_owner',
            extension: '200',
            signedIn: true,
            installKeyId: 'key-fernhill',
          );
          final (prefs, secrets) = storesWith([sys]);
          await secrets.write(
            sys.sessionKey,
            AppSessionCredentials(
              sessionId: 'sess-app-1',
              keyId: 'key-fernhill',
              accessToken: server.currentAccessToken,
              refreshToken: server.currentRefreshToken,
              accessExpiresAt: DateTime.now().toUtc().add(const Duration(minutes: 10)),
              refreshExpiresAt: DateTime.now().toUtc().add(const Duration(days: 90)),
            ).encode(),
          );
          final keys = MemoryInstallKeyStore();
          await keys.ensureKey('key-fernhill');
          final telecom = tc.FakeTelecom();
          final uas = <_FakeSipUa>[];
          final container = ProviderContainer(
            retry: (_, _) => null,
            overrides: [
              appConfigProvider.overrideWithValue(const AppConfig(allowPlainHttp: true)),
              preferencesProvider.overrideWithValue(prefs),
              secretStoreProvider.overrideWithValue(secrets),
              installKeyStoreProvider.overrideWithValue(keys),
              sessionRefreshLockProvider.overrideWithValue(MemorySessionRefreshLock()),
              connectionFactoryProvider.overrideWithValue(HttpConnectionFactory(client: HttpClient.new)),
              spentTokenNotesProvider.overrideWithValue(MemorySpentTokenNotes()),
              telecomProvider.overrideWithValue(telecom),
              appPermissionsProvider.overrideWithValue(FakeAppPermissions()),
              phoneDialerProvider.overrideWithValue(FakePhoneDialer(countryIsoValue: 'DE')),
              connectivityMonitorProvider.overrideWithValue(const ce.StaticConnectivityMonitor()),
              callTonePlayerProvider.overrideWithValue(FakeCallTonePlayer()),
              callAudioServiceProvider.overrideWithValue(FakeCallAudioService()),
              callEngineBuilderProvider.overrideWithValue(
                (_, config) => ce.CallEngine(
                  ce.CallEngineConfig(
                    socketBase: config.socketBase,
                    credentialProvider: config.credentialProvider,
                    iceServerProvider: config.iceServerProvider,
                    connectivityMonitor: config.connectivityMonitor,
                    audioRouteController: config.audioRouteController,
                    noiseSuppressionController: config.noiseSuppressionController,
                    mergeDelegate: config.mergeDelegate,
                    mayComeBack: config.mayComeBack,
                    mediaEngine: _FakeMediaEngine(),
                    userAgentFactory: (uaCfg) {
                      final ua = _FakeSipUa(uaCfg);
                      uas.add(ua);
                      return ua;
                    },
                    clock: config.clock,
                    statisticsInterval: const Duration(hours: 1),
                  ),
                ),
              ),
            ],
          );
          addTearDown(() async {
            container.dispose();
            await telecom.dispose();
          });

          await container.read(phoneSystemsProvider.future);
          final service = container.read(mobileCallServiceProvider);
          await server.waitUntil(() => service.registrationStateOf('fernhill') == ce.RegistrationState.registered);

          // The emergency call goes through the phone system on a computer.
          await service.call('112');
          await server.waitUntil(() => uas.isNotEmpty && uas.last.sessions.isNotEmpty);
          expect(uas.last.dialedTargets.single, contains('112'));
          await uas.last.sessions.single.simulateRemoteAnswer();
          await server.waitUntil(() => service.current?.phase == CallPhase.active);

          if (own) {
            final conn = (await container.read(connectionProvider('fernhill').future))!;
            await container.read(phoneSystemsProvider.notifier).signOut('fernhill');
            bool signedIn() => container.read(phoneSystemsProvider).value!.byId('fernhill')!.signedIn;
            expect(signedIn(), isFalse);
            await Future<void>.delayed(const Duration(milliseconds: 100));
            expect(service.current?.phase, CallPhase.active);
            // From Wi-Fi to mobile data: the phone gets a socket again, on this session
            final again = await conn.openSipSocket(deviceId: 'dev-dpop-1');
            await again.close();
            service.hangUp();
            await server.waitUntil(() => uas.last.stopped && container.read(pendingSignOutsProvider).isEmpty);
            expect(uas.last.sessions.single.hungUp, isTrue);
            expect(signedIn(), isFalse);
            return;
          }

          // The server ends the session: this device stored none of its
          // renewed pairs (#1832).
          server.refreshFailure = (401, 'session_not_kept', 'Sign in again.');
          final conn = (await container.read(connectionProvider('fernhill').future))!;
          await expectLater((conn.caller as AppApiCaller).sessionManager.refresh(), throwsA(isA<ApiException>()));
          expect(server.refreshCalls, 1);
          await server.waitUntil(() => !container.read(phoneSystemsProvider).value!.byId('fernhill')!.signedIn);
          expect(
            container.read(phoneSystemsProvider).value!.byId('fernhill')!.signedOutReason,
            AppSignOutReason.renewalNotSaved,
          );
          await Future<void>.delayed(const Duration(milliseconds: 200));

          // The call is up, on the same engine, and the screen says what comes after it
          expect(service.current?.phase, CallPhase.active);
          expect(service.current?.signInAfterCall, isTrue);
          expect(uas.last.sessions.single.hungUp, isFalse);
          expect(uas.last.stopped, isFalse);
          expect(telecom.activeCalls, hasLength(1), reason: 'the system\'s call is not ended');

          // Hung up: its phone goes in the same step
          service.hangUp();
          await server.waitUntil(() => uas.last.stopped);
          expect(uas.last.sessions.single.hungUp, isTrue);
          expect(service.current, isNull);
        },
      );
    }

    test('4401 on /ws/sip keeps install key and tokens on 403 address_not_allowed, recovers on resume, and signs out on 401 token_invalid', () async {
      final server = _RealDpopSipServer();
      await server.start();
      addTearDown(server.close);

      final keys = MemoryInstallKeyStore();
      await keys.ensureKey('key-fernhill');
      AppSessionCredentials? stored = AppSessionCredentials(
        sessionId: 'sess-app-2',
        keyId: 'key-fernhill',
        accessToken: server.currentAccessToken,
        refreshToken: server.currentRefreshToken,
        accessExpiresAt: DateTime.now().toUtc().add(const Duration(minutes: 10)),
        refreshExpiresAt: DateTime.now().toUtc().add(const Duration(days: 90)),
      );
      final revokedReasons = <AppSignOutReason>[];
      final reachabilityBlocks = <AppReachabilityBlock?>[];

      final factory = HttpConnectionFactory(client: HttpClient.new);
      final conn = factory.connectApp(
        systemId: 'fernhill',
        address: server.address,
        session: stored,
        keyStore: keys,
        readStored: () async => stored,
        writeStored: (next) async {
          stored = next;
          return true;
        },
        onRevoked: (reason, _) async => revokedReasons.add(reason),
        onReachabilityChanged: reachabilityBlocks.add,
        lock: MemorySessionRefreshLock(),
      );
      addTearDown(conn.close);

      final telecom = tc.FakeTelecom();
      final tones = FakeCallTonePlayer();
      final media = _FakeMediaEngine();
      final signedOutSystems = <String>[];
      final service = MobileCallService(
        telecom: telecom,
        permissions: FakeAppPermissions(),
        phoneDialer: FakePhoneDialer(countryIsoValue: 'DE', modelName: 'Pixel 9'),
        connectivity: const ce.StaticConnectivityMonitor(),
        tonePlayer: tones,
        tickInterval: const Duration(hours: 1),
        onSignedOut: (id, _) async => signedOutSystems.add(id),
        engineBuilder: (_, config) => ce.CallEngine(
          ce.CallEngineConfig(
            socketBase: config.socketBase,
            credentialProvider: config.credentialProvider,
            socketConnector: config.socketConnector,
            iceServerProvider: config.iceServerProvider,
            connectivityMonitor: config.connectivityMonitor,
            audioRouteController: config.audioRouteController,
            noiseSuppressionController: config.noiseSuppressionController,
            mergeDelegate: config.mergeDelegate,
            mayComeBack: config.mayComeBack,
            mediaEngine: media,
            reconnectMin: const Duration(milliseconds: 20),
            reconnectMax: const Duration(milliseconds: 60),
            keepAliveInterval: Duration.zero,
            statisticsInterval: const Duration(hours: 1),
          ),
        ),
      );
      addTearDown(() async {
        await service.dispose();
        await telecom.dispose();
        await tones.dispose();
      });

      final sys = PhoneSystem(
        id: 'fernhill',
        address: server.address,
        name: 'Fernhill IT',
        version: '0.0.116',
        username: 'e2e_owner',
        displayName: 'Clara Fernhill',
        extension: '200',
        signedIn: true,
        installKeyId: 'key-fernhill',
      );

      await service.syncSystems([sys], activeSystemId: 'fernhill', connectionFor: (_) async => conn);
      await server.waitUntil(() => service.registrationStateOf('fernhill') == ce.RegistrationState.registered);

      // 1. Server allow-list blocks this IP and closes /ws/sip with 4401:
      // refresh returns 403 address_not_allowed -> tokens and install key MUST survive.
      server.ipBlocked = true;
      await server.dropActiveSipSockets(4401, 'address not allowed');
      await server.waitUntil(
        () =>
            server.refreshCalls >= 1 &&
            service.registrationStateOf('fernhill') == ce.RegistrationState.failed &&
            reachabilityBlocks.isNotEmpty &&
            reachabilityBlocks.last?.kind == AppReachabilityKind.addressNotAllowed,
        describe: () =>
            'refresh=${server.refreshCalls} state=${service.registrationStateOf("fernhill")} blocks=$reachabilityBlocks',
      );

      expect(signedOutSystems, isEmpty);
      expect(revokedReasons, isEmpty);
      expect(await keys.hasKey('key-fernhill'), isTrue);
      expect(stored?.refreshToken, server.currentRefreshToken);
      expect(reachabilityBlocks.last?.kind, AppReachabilityKind.addressNotAllowed);

      // 2. Allow-list block lifts and app resumes -> SIP registration comes right back up.
      server.ipBlocked = false;
      await service.onAppResumed();
      await server.waitUntil(() => service.registrationStateOf('fernhill') == ce.RegistrationState.registered);
      expect(reachabilityBlocks.last, isNull);

      // 3. Genuine session revocation: server closes /ws/sip with 4401 and refresh returns 401 token_invalid.
      server.refreshFailure = (401, 'token_invalid', 'Session ended.');
      await server.dropActiveSipSockets(4401, 'session revoked');
      await server.waitUntil(() => signedOutSystems.contains('fernhill'));

      expect(revokedReasons, [AppSignOutReason.signInUnknown]);
      expect(service.registrationStateOf('fernhill'), ce.RegistrationState.failed);
    });
  });

  group('a session that ends during a call: the screen says to sign in again after it (#1189)', () {
    const sentence = 'Your session ended. Sign in again after this call.';

    Future<(ProviderContainer, List<_FakeSipUa>)> pumpWithCalls(
      WidgetTester tester, {
      required bool desktop,
      Locale? locale,
      _FakeMediaEngine? media,
    }) async {
      final uas = <_FakeSipUa>[];
      final container = await pumpApp(
        tester,
        size: desktop ? const Size(416, 720) : const Size(390, 844),
        locale: locale,
        extraPrefs: desktop ? const {'desktop.dock': 'true'} : const {},
        overrides: [
          callEngineBuilderProvider.overrideWithValue(
            (_, config) => ce.CallEngine(
              ce.CallEngineConfig(
                socketBase: config.socketBase,
                credentialProvider: const _StaticSipCredentials(),
                iceServerProvider: ce.CallbackIceServerProvider(() async => const []),
                connectivityMonitor: config.connectivityMonitor,
                audioRouteController: config.audioRouteController,
                noiseSuppressionController: config.noiseSuppressionController,
                mergeDelegate: config.mergeDelegate,
                mayComeBack: config.mayComeBack,
                mediaEngine: media ?? _FakeMediaEngine(),
                userAgentFactory: (uaConfig) {
                  final ua = _FakeSipUa(uaConfig);
                  uas.add(ua);
                  return ua;
                },
                clock: config.clock,
                statisticsInterval: media == null ? const Duration(hours: 1) : const Duration(seconds: 30),
              ),
            ),
          ),
          callStateSourceProvider.overrideWith((ref) => ref.watch(mobileCallServiceProvider)),
          callStarterProvider.overrideWith((ref) => ref.watch(mobileCallServiceProvider)),
          if (desktop) ...[
            desktopWindowProvider.overrideWithValue(FixedDesktopWindow(const DockCapabilities(DockMode.appBar))),
            desktopIntegrationProvider.overrideWithValue(
              DesktopIntegration(platform: TargetPlatform.android, environment: const {}),
            ),
          ],
        ],
      );
      final service = container.read(mobileCallServiceProvider);
      for (var i = 0; i < 100 && service.registrationStateOf('fernhill') != ce.RegistrationState.registered; i++) {
        await tester.pump(const Duration(milliseconds: 50));
      }
      expect(service.registrationStateOf('fernhill'), ce.RegistrationState.registered);
      return (container, uas);
    }

    Future<void> settle(WidgetTester tester) async {
      for (var i = 0; i < 20; i++) {
        await tester.pump(const Duration(milliseconds: 100));
      }
    }

    /// A call up on fernhill, then its session found ended by the app.
    Future<MobileCallService> callThenSessionEnds(
      WidgetTester tester,
      ProviderContainer container,
      List<_FakeSipUa> uas,
      String number,
    ) async {
      final service = container.read(mobileCallServiceProvider);
      unawaited(service.call(number));
      await settle(tester);
      await uas.last.sessions.single.simulateRemoteAnswer();
      await settle(tester);
      expect(service.current?.phase, CallPhase.active);
      unawaited(
        container
            .read(phoneSystemsProvider.notifier)
            .markSignedOut(
              'fernhill',
              reason: AppSignOutReason.renewalNotSaved,
              session: (sessionId: 'sess-1', keyId: 'key-fernhill'),
            ),
      );
      await settle(tester);
      return service;
    }

    testWidgets(
      'on a computer: the system signs out at once during an emergency call, and the strip and the call window say so (#2598)',
      (tester) async {
        final (container, uas) = await pumpWithCalls(tester, desktop: true);
        final service = await callThenSessionEnds(tester, container, uas, '112');

        // The strip, folded: the call's time and a short line under it.
        expect(find.byKey(const ValueKey('strip-sign-in-after-call')), findsOneWidget);
        // The call window: the whole sentence.
        await tester.tap(find.byKey(const ValueKey('strip-live')));
        await settle(tester);
        expect(find.descendant(of: find.byType(ActiveCallScreen), matching: find.text(sentence)), findsOneWidget);
        expect(container.read(phoneSystemsProvider).value!.byId('fernhill')!.signedIn, isFalse);
        expect(uas.last.sessions.single.hungUp, isFalse);

        service.hangUp();
        await settle(tester);
        expect(find.text(sentence), findsNothing);
        expect(find.byKey(const ValueKey('strip-sign-in-after-call')), findsNothing);
        expect(uas.last.stopped, isTrue);
      },
      variant: const TargetPlatformVariant(<TargetPlatform>{TargetPlatform.linux}),
    );

    testWidgets('on a phone: the call screen says it for the call\'s phone system', (tester) async {
      final (container, uas) = await pumpWithCalls(tester, desktop: false);
      final service = await callThenSessionEnds(tester, container, uas, '203');
      expect(find.descendant(of: find.byType(ActiveCallScreen), matching: find.text(sentence)), findsOneWidget);
      expect(find.text(sentence), findsOneWidget, reason: 'said once, on the call screen');
      service.hangUp();
      await settle(tester);
      expect(find.text(sentence), findsNothing);
      expect(container.read(phoneSystemsProvider).value!.byId('fernhill')!.signedIn, isFalse);
    }, variant: const TargetPlatformVariant(<TargetPlatform>{TargetPlatform.android, TargetPlatform.iOS}));

    for (final (lang, short, whole) in [
      ('en', 'Sign in again', 'Your session ended. Sign in again after this call.'),
      ('de', 'Erneut anmelden', 'Deine Sitzung ist beendet. Melde dich nach diesem Anruf wieder an.'),
    ]) {
      testWidgets('$lang, on a computer: the strip shows "$short" under the call time, the call window the sentence', (
        tester,
      ) async {
        final (container, uas) = await pumpWithCalls(tester, desktop: true, locale: Locale(lang));
        final service = await callThenSessionEnds(tester, container, uas, '112');
        final strip = find.byKey(const ValueKey('strip-live'));
        final line = find.descendant(of: strip, matching: find.text(short));
        expect(line, findsOneWidget);
        final time = find.descendant(of: strip, matching: find.textContaining(RegExp(r'^\d\d:\d\d$')));
        expect(time, findsOneWidget);
        expect(tester.getTopLeft(line).dy, greaterThan(tester.getTopLeft(time).dy), reason: 'under the time');
        await tester.tap(strip);
        await settle(tester);
        expect(find.descendant(of: find.byType(ActiveCallScreen), matching: find.text(whole)), findsOneWidget);
        service.hangUp();
        await settle(tester);
        expect(find.text(whole), findsNothing);
        expect(find.text(short), findsNothing);
      }, variant: const TargetPlatformVariant(<TargetPlatform>{TargetPlatform.linux}));

      testWidgets('$lang, on a phone: the call screen says the sentence', (tester) async {
        final (container, uas) = await pumpWithCalls(tester, desktop: false, locale: Locale(lang));
        final service = await callThenSessionEnds(tester, container, uas, '203');
        expect(find.descendant(of: find.byType(ActiveCallScreen), matching: find.text(whole)), findsOneWidget);
        service.hangUp();
        await settle(tester);
      }, variant: const TargetPlatformVariant(<TargetPlatform>{TargetPlatform.android}));
    }

    testWidgets('the line comes at once when the session ends, not with the call clock\'s next second', (tester) async {
      final (container, uas) = await pumpWithCalls(tester, desktop: false);
      final service = container.read(mobileCallServiceProvider);
      unawaited(service.call('203'));
      await settle(tester);
      await uas.last.sessions.single.simulateRemoteAnswer();
      await settle(tester);
      unawaited(
        container
            .read(phoneSystemsProvider.notifier)
            .markSignedOut(
              'fernhill',
              reason: AppSignOutReason.renewalNotSaved,
              session: (sessionId: 'sess-1', keyId: 'key-fernhill'),
            ),
      );
      // No time passes: the call's clock does not tick in between.
      await tester.pump();
      await tester.pump();
      expect(find.text(sentence), findsOneWidget);
      service.hangUp();
      await settle(tester);
    }, variant: const TargetPlatformVariant(<TargetPlatform>{TargetPlatform.android}));

    testWidgets('another system\'s deferred sign-out puts no line on this call', (tester) async {
      final (container, uas) = await pumpWithCalls(tester, desktop: false);
      final service = container.read(mobileCallServiceProvider);
      unawaited(service.call('203'));
      await settle(tester);
      await uas.last.sessions.single.simulateRemoteAnswer();
      await settle(tester);
      container
          .read(systemReachabilityProvider.notifier)
          .setBlock('nordlicht', const AppReachabilityBlock(kind: AppReachabilityKind.signInAfterCall));
      await settle(tester);
      expect(find.text('Your session ended. Sign in again after this call.'), findsNothing);
      // The same block for the call's own system does show.
      container
          .read(systemReachabilityProvider.notifier)
          .setBlock('fernhill', const AppReachabilityBlock(kind: AppReachabilityKind.signInAfterCall));
      await settle(tester);
      expect(find.text('Your session ended. Sign in again after this call.'), findsOneWidget);
      service.hangUp();
      await settle(tester);
      // Timers the ended call leaves (its end tone, its clean-up) run out.
      await tester.pump(const Duration(seconds: 11));
    }, variant: const TargetPlatformVariant(<TargetPlatform>{TargetPlatform.android}));

    // #1834: a call whose state never ends does not hold the sign-out for good
    testWidgets('a held sign-out goes after 16 minutes when the call shows no sign of life', (tester) async {
      final media = _FakeMediaEngine();
      final (container, uas) = await pumpWithCalls(tester, desktop: true, media: media);
      final service = container.read(mobileCallServiceProvider);
      unawaited(service.call('203'));
      await settle(tester);
      await uas.last.sessions.single.simulateRemoteAnswer();
      await settle(tester);
      expect(service.current?.phase, CallPhase.active);
      // The sound came, and no more of it comes
      media.peerConnections.last.nextStats = [
        ce.RtcStatEntry(id: 'in', type: 'inbound-rtp', values: const {'kind': 'audio', 'packetsReceived': 100}),
      ];
      await tester.pump(const Duration(seconds: 30));
      unawaited(
        container
            .read(phoneSystemsProvider.notifier)
            .markSignedOut(
              'fernhill',
              reason: AppSignOutReason.refreshRefused,
              session: (sessionId: 'sess-1', keyId: 'key-fernhill'),
            ),
      );
      PhoneSystem system() => container.read(phoneSystemsProvider).value!.byId('fernhill')!;
      for (var minute = 1; minute <= 15; minute++) {
        await tester.pump(const Duration(minutes: 1));
        expect(system().signedIn, isTrue, reason: 'after $minute minutes');
      }
      await tester.pump(const Duration(minutes: 1));
      await settle(tester);
      expect(system().signedIn, isFalse);
      expect(system().signedOutReason, AppSignOutReason.refreshRefused);
      expect(container.read(pendingSignOutsProvider), isEmpty);
      await tester.pump(const Duration(seconds: 11));
    }, variant: const TargetPlatformVariant(<TargetPlatform>{TargetPlatform.linux}));

    testWidgets('a sign-out the person asks for during a call shows no line and waits for the hang-up', (tester) async {
      final (container, uas) = await pumpWithCalls(tester, desktop: false);
      final service = container.read(mobileCallServiceProvider);
      unawaited(service.call('203'));
      await settle(tester);
      await uas.last.sessions.single.simulateRemoteAnswer();
      await settle(tester);
      unawaited(container.read(phoneSystemsProvider.notifier).signOut('fernhill'));
      await settle(tester);
      expect(find.text('Your session ended. Sign in again after this call.'), findsNothing);
      expect(container.read(systemReachabilityProvider)['fernhill'], isNull);
      // The call goes on; the sign-out waits for its end (#1834)
      expect(container.read(phoneSystemsProvider).value!.byId('fernhill')!.signedIn, isTrue);
      expect(container.read(pendingSignOutsProvider)['fernhill']?.byPerson, isTrue);
      expect(uas.last.sessions.single.hungUp, isFalse);
      service.hangUp();
      await settle(tester);
      expect(container.read(phoneSystemsProvider).value!.byId('fernhill')!.signedIn, isFalse);
      // The server's answer to the sign-out has a deadline of its own.
      await tester.pump(const Duration(seconds: 11));
    }, variant: const TargetPlatformVariant(<TargetPlatform>{TargetPlatform.android}));
  });
}

class _RealDpopSipServer {
  late HttpServer _server;
  late ServerAddress address;
  final Set<String> _seenJti = <String>{};
  final List<WebSocket> _sipSockets = <WebSocket>[];
  final List<WebSocket> _liveSockets = <WebSocket>[];

  int _tokenSeq = 1;
  late String currentAccessToken = 'npa_${'1' * 64}';
  late String currentRefreshToken = 'npr_${'a' * 64}';
  bool _accessExpired = false;
  bool ipBlocked = false;
  (int, String, String)? refreshFailure;

  int sipCredentialCalls = 0;
  int sipUpgrades = 0;
  int registerCount = 0;
  int refreshCalls = 0;
  bool sawLegacyWebcallerCreds = false;
  bool sawCookieOrOrigin = false;

  Future<void> start() async {
    _server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
    address = ServerAddress.parse('http://127.0.0.1:${_server.port}', allowPlainHttp: true).$1!;
    _server.listen(_handle);
  }

  /// The pair of an app session here, valid now.
  AppSessionCredentials session(String id, String keyId) => AppSessionCredentials(
    sessionId: id,
    keyId: keyId,
    accessToken: currentAccessToken,
    refreshToken: currentRefreshToken,
    accessExpiresAt: DateTime.now().toUtc().add(const Duration(minutes: 10)),
    refreshExpiresAt: DateTime.now().toUtc().add(const Duration(days: 90)),
  );

  void expireCurrentAccessToken() {
    _accessExpired = true;
  }

  Future<void> dropActiveSipSockets(int code, String reason) async {
    final active = List<WebSocket>.from(_sipSockets);
    _sipSockets.clear();
    for (final ws in active) {
      await ws.close(code, reason);
    }
  }

  Future<void> waitUntil(
    bool Function() predicate, {
    Duration timeout = const Duration(seconds: 5),
    String Function()? describe,
  }) async {
    final deadline = DateTime.now().add(timeout);
    while (!predicate()) {
      if (DateTime.now().isAfter(deadline)) {
        fail('Timed out waiting for DPoP SIP server condition${describe == null ? '' : ': ${describe()}'}');
      }
      await Future<void>.delayed(const Duration(milliseconds: 15));
    }
  }

  Future<void> close() async {
    for (final ws in [..._sipSockets, ..._liveSockets]) {
      await ws.close();
    }
    await _server.close(force: true);
  }

  bool _verifyDpop(HttpRequest req, {required bool requireAccessToken}) {
    if (req.headers.value(HttpHeaders.cookieHeader) != null || req.headers.value('Origin') != null) {
      sawCookieOrOrigin = true;
      return false;
    }
    final dpop = req.headers.value('DPoP') ?? '';
    final parts = dpop.split('.');
    if (parts.length != 3) return false;
    final header = _decodeJwtPart(parts[0]);
    final payload = _decodeJwtPart(parts[1]);
    if (header['typ'] != 'dpop+jwt' || header['alg'] != 'ES256') return false;
    if (payload['htm'] != req.method) return false;
    final expectedHtu = 'http://127.0.0.1:${_server.port}${req.uri.path}';
    if (payload['htu'] != expectedHtu) return false;
    final jti = payload['jti'] as String? ?? '';
    if (jti.isEmpty || !_seenJti.add(jti)) return false;

    if (requireAccessToken) {
      final auth = req.headers.value(HttpHeaders.authorizationHeader) ?? '';
      if (!auth.startsWith('DPoP ')) return false;
      final token = auth.substring(5).trim();
      if (_accessExpired || token != currentAccessToken) return false;
      final expectedAth = base64Url.encode(sha256.convert(utf8.encode(token)).bytes).replaceAll('=', '');
      if (payload['ath'] != expectedAth) return false;
    }
    return true;
  }

  Map<String, Object?> _decodeJwtPart(String b64) {
    final padded = b64.padRight(b64.length + ((4 - b64.length % 4) % 4), '=');
    return jsonDecode(utf8.decode(base64Url.decode(padded))) as Map<String, Object?>;
  }

  Future<void> _handle(HttpRequest req) async {
    final path = req.uri.path;
    if (ipBlocked) {
      await req.drain<void>();
      if (path.startsWith('/ws/')) {
        req.response.statusCode = 403;
        await req.response.close();
        return;
      }
      if (req.method == 'POST' && path == '/api/app/refresh') {
        refreshCalls++;
      }
      return _error(req, 403, 'address_not_allowed', 'Not allowed from this network.');
    }
    if (path == '/api/webcaller/credentials') {
      sawLegacyWebcallerCreds = true;
      await req.drain<void>();
      return _error(req, 403, 'token_not_allowed', 'Forbidden');
    }

    if (path == '/ws/console-events') {
      if (!_verifyDpop(req, requireAccessToken: true)) {
        return _error(req, 401, 'token_invalid', 'Unauthorized');
      }
      final ws = await WebSocketTransformer.upgrade(req);
      _liveSockets.add(ws);
      ws.listen(null, onDone: () => _liveSockets.remove(ws));
      return;
    }

    if (path == '/ws/sip') {
      if (!_verifyDpop(req, requireAccessToken: true)) {
        req.response.statusCode = 401;
        await req.response.close();
        return;
      }
      if (req.uri.queryParameters['device'] != 'dev-dpop-1') {
        req.response.statusCode = 404;
        await req.response.close();
        return;
      }
      final offered =
          req.headers['Sec-WebSocket-Protocol']?.expand((v) => v.split(',')).map((s) => s.trim()).toList() ?? const [];
      if (!offered.contains('sip')) {
        req.response.statusCode = 400;
        await req.response.close();
        return;
      }
      sipUpgrades++;
      final ws = await WebSocketTransformer.upgrade(
        req,
        protocolSelector: (protocols) => protocols.contains('sip') ? 'sip' : null,
      );
      _sipSockets.add(ws);
      ws.listen((dynamic data) {
        final text = data is String ? data : utf8.decode(data as List<int>);
        if (text.trim().isEmpty) return;
        final parsed = ce.SipMessage.tryParse(text);
        if (parsed is ce.SipRequest && parsed.method == 'REGISTER') {
          registerCount++;
          final ok = ce.SipResponse(
            statusCode: 200,
            reasonPhrase: 'OK',
            headers: [
              if (parsed.header('Via') != null) ce.SipHeader('Via', parsed.header('Via')!),
              if (parsed.header('From') != null) ce.SipHeader('From', parsed.header('From')!),
              if (parsed.header('To') != null) ce.SipHeader('To', '${parsed.header('To')!};tag=srv'),
              if (parsed.header('Call-ID') != null) ce.SipHeader('Call-ID', parsed.header('Call-ID')!),
              if (parsed.header('CSeq') != null) ce.SipHeader('CSeq', parsed.header('CSeq')!),
              if (parsed.header('Contact') != null) ce.SipHeader('Contact', parsed.header('Contact')!),
              const ce.SipHeader('Expires', '300'),
            ],
          );
          ws.add(ok.serialize());
        }
      }, onDone: () => _sipSockets.remove(ws));
      return;
    }

    final rawBody = await utf8.decodeStream(req);
    if (req.method == 'POST' && path == '/api/app/refresh') {
      refreshCalls++;
      if (!_verifyDpop(req, requireAccessToken: false) || req.headers.value('X-NeoPBX-App-Version') != '1') {
        return _error(req, 401, 'token_invalid', 'Bad proof');
      }
      if (refreshFailure != null) {
        final (status, code, msg) = refreshFailure!;
        return _error(req, status, code, msg);
      }
      final body = jsonDecode(rawBody) as Map<String, Object?>;
      if (body['refresh_token'] != currentRefreshToken) {
        return _error(req, 401, 'token_invalid', 'Wrong refresh token');
      }
      _tokenSeq++;
      _accessExpired = false;
      currentAccessToken = 'npa_${'$_tokenSeq'.padLeft(64, '0')}';
      currentRefreshToken = 'npr_${'$_tokenSeq'.padLeft(64, 'r')}';
      final now = DateTime.now().toUtc();
      return _ok(req, {
        'session_id': 'sess-app-1',
        'token_type': 'DPoP',
        'access_token': currentAccessToken,
        'access_expires_at': now.add(const Duration(minutes: 10)).toIso8601String(),
        'refresh_token': currentRefreshToken,
        'refresh_expires_at': now.add(const Duration(days: 90)).toIso8601String(),
      });
    }

    if (!_verifyDpop(req, requireAccessToken: true)) {
      return _error(req, 401, 'token_invalid', 'Unauthorized');
    }

    if (req.method == 'POST' && path == '/api/app/sip-credentials') {
      if (req.headers.value('X-NeoPBX-App-Version') != '1' || rawBody.isNotEmpty) {
        return _error(req, 400, 'bad_request', 'Unexpected body or missing version');
      }
      sipCredentialCalls++;
      return _ok(req, {
        'device_id': 'dev-dpop-1',
        'device_name': 'NeoPBX on Pixel 9',
        'client_kind': 'mobile',
        'username': 'dev-dpop-1',
        'password': 'sip-secret-password',
        'extension': '200',
        'display_name': 'Clara Fernhill',
        'domain': '127.0.0.1',
        'socket_path': '/ws/sip',
        'expires_at': DateTime.now().toUtc().add(const Duration(hours: 12)).toIso8601String(),
      });
    }

    if (req.method == 'GET' && path == '/api/media/ice-servers') {
      return _ok(req, {'ice_servers': <Object?>[]});
    }
    if (req.method == 'GET' && path == '/api/webcaller/me') {
      return _ok(req, {
        'extension': {
          'id': 'ext-200',
          'number': '200',
          'name': 'Clara Fernhill',
          'department_id': '1',
          'enabled': true,
        },
        'features': {
          'status': true,
          'record': true,
          'merge': true,
          'transfer': true,
          'move': true,
          'voicemail': true,
          'reply': true,
          'pickup_code': '*8',
        },
        'push': {'enabled': false, 'public_key': '', 'show_caller': false},
      });
    }
    if (req.method == 'GET' && path.startsWith('/api/extensions/')) {
      return _ok(req, {
        'extension_id': 'ext-200',
        'mobile_number': '',
        'mobile_confirm': false,
        'custom_1_name': '',
        'custom_2_name': '',
        'profiles': <Object?>[],
        'office_hours': {'enabled': false, 'open': 'available', 'closed': 'dnd', 'break': 'away'},
        'has_office_hours': false,
        'updated_at': '2026-12-01T08:00:00.000Z',
      });
    }
    if (req.method == 'GET' && path == '/api/me/status') {
      return _ok(req, {
        'extension_id': 'ext-200',
        'number': '200',
        'name': 'Clara Fernhill',
        'department_id': '1',
        'status': 'available',
        'message': '',
        'until': null,
        'revert_to': '',
        'on_call': false,
        'names': {'custom_1': '', 'custom_2': ''},
      });
    }
    if (req.method == 'GET' && path == '/api/emergency/numbers') {
      return _ok(req, {
        'country': 'DE',
        'numbers': ['110', '112'],
        'forms': {'110': '110', '112': '112', '0110': '110', '0112': '112'},
      });
    }
    if (req.method == 'GET' && (path == '/api/me/devices' || path == '/api/me/calls')) {
      return _ok(req, {'items': <Object?>[], 'total': 0, 'limit': 50, 'offset': 0});
    }
    return _error(req, 404, 'not_found', 'Not found');
  }

  void _ok(HttpRequest req, Map<String, Object?> data) {
    req.response
      ..statusCode = 200
      ..headers.contentType = ContentType.json
      ..write(jsonEncode({'success': true, 'data': data}));
    unawaited(req.response.close());
  }

  void _error(HttpRequest req, int status, String code, String message) {
    req.response
      ..statusCode = status
      ..headers.contentType = ContentType.json
      ..write(jsonEncode({'success': false, 'code': code, 'error': message}));
    unawaited(req.response.close());
  }
}

class _DelayedCountryPhoneDialer implements PhoneDialer {
  _DelayedCountryPhoneDialer(this._isoFuture);

  final Future<String?> _isoFuture;
  final List<String> openedNumbers = <String>[];

  @override
  Future<bool> openDialer(String number) async {
    openedNumbers.add(number);
    return true;
  }

  @override
  Future<bool> canDial() async => true;

  @override
  Future<String?> countryIso() => _isoFuture;

  @override
  Future<String> deviceModel() async => 'iPhone';
}

/// The system's sound player as the app's tone player drives it.
class _RecordedSound implements SoundPlayer {
  final played = <String>[];

  @override
  ValueListenable<bool> get fellBack => ValueNotifier(false);

  @override
  Future<List<SoundDevice>> devices() async => const [];

  @override
  Future<void> play(String path, {required bool loop, String? device}) async => played.add(path);

  @override
  Future<void> stop() async {}
}

/// Lets real file writes and microtasks run until [done], half a minute at
/// most (a busy machine writes the tone files slowly).
Future<void> _pumpUntil(bool Function() done) async {
  final waited = Stopwatch()..start();
  while (!done() && waited.elapsed < const Duration(seconds: 30)) {
    await Future<void>.delayed(const Duration(milliseconds: 10));
  }
}

/// SIP credentials without a server, for a call through the app's own
/// providers in a widget test.
class _StaticSipCredentials implements ce.CredentialProvider {
  const _StaticSipCredentials();

  @override
  Future<ce.SipCredentials> fetchCredentials() async => ce.SipCredentials(
    deviceId: 'dev-1',
    username: 'dev-dev-1',
    password: 'p',
    extension: '200',
    displayName: 'Clara Fernhill',
    domain: 'pbx.fernhill.example',
    expiresAt: DateTime.now().toUtc().add(const Duration(hours: 12)),
  );
}
