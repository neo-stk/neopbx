import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:math' as math;
import 'dart:typed_data';

import 'package:call_engine/call_engine.dart' as ce;
import 'package:call_engine/flutter_webrtc.dart';
import 'package:flutter/foundation.dart'
    show TargetPlatform, defaultTargetPlatform, kDebugMode, setEquals, visibleForTesting;
import 'package:telecom/telecom.dart' as tc;

import '../../core/api/api_caller.dart';
import '../../core/api/app_session.dart';
import '../../core/api/generated/neopbx_api.g.dart' as api;
import '../../core/api/server_address.dart';
import '../../core/events/live_events.dart';
import '../../core/net/websocket.dart';
import '../../core/phone_systems/connection.dart';
import '../../core/phone_systems/phone_system.dart';
import '../../core/platform/app_permissions.dart';
import '../../core/platform/phone_platform.dart';
import '../../core/storage/stores.dart';
import '../settings/call_audio_service.dart';
import '../settings/settings_providers.dart';
import 'call_diagnostics.dart';
import 'call_providers.dart';
import 'call_quality.dart';
import 'call_state.dart';
import 'call_tones.dart';
import 'emergency_numbers.dart';
import 'phone_watch.dart';
import 'telecom_audio_bridge.dart';

typedef CallEngineBuilder = ce.CallEngine Function(String systemId, ce.CallEngineConfig config);

typedef PermissionPrompt = Future<bool> Function(CallPermissionKind kind);

/// What became of the question whether to take another call during an
/// emergency call: the person's answer, or why there was nothing left to
/// answer. [replaced]: they went on to yet another call meanwhile.
enum _Beside { take, stay, emergencyOver, callOver, replaced }

/// Permission requested lazily with a one-sentence reason before calling or
/// routing audio.
enum CallPermissionKind { microphone, bluetooth, notifications }

/// Result returned by [MobileCallService.handleWake] for push-woken calls.
class WakeAnswerResult {
  const WakeAnswerResult({required this.accepted, this.callId, this.errorCode});

  final bool accepted;
  final String? callId;
  final String? errorCode;
}

/// One cohesive service owning [ce.CallEngine] instances (one per signed-in
/// phone system) and the [tc.Telecom] bridge (CallKit / ConnectionService).
///
/// Implements [CallStateSource], [CallActions] and [CallStarter]. All added
/// signed-in phone systems remain registered for incoming calls; outgoing calls
/// use the active system.
class MobileCallService implements CallStateSource, CallActions, CallStarter, WaitingHangups {
  MobileCallService({
    required tc.Telecom telecom,
    required this._permissions,
    required this._phoneDialer,
    required this._connectivity,
    required this._tonePlayer,
    CallEngineBuilder? engineBuilder,
    DateTime Function()? clock,
    this.onMissedCall,
    this.onReplyMessage,
    this.onOpenMicrophoneSettings,
    this.onSignedOut,
    this.signInAfterCall,
    this.signOutPending,
    this.onRequestPermission,
    this.onVibrate,
    this.qualityRetryDelay = const Duration(seconds: 2),
    this.tickInterval = const Duration(seconds: 1),
    this.wakeRegistrationTimeout = const Duration(seconds: 10),
    this.expectedTakeTimeout = const Duration(seconds: 25),
    this.pushCallRingLimit = const Duration(seconds: 90),
    this.testCallRingLimit = const Duration(seconds: 30),
    this.idleUnregisterAfter = const Duration(seconds: 5),
    this.hangupWaitWhileIdle = const Duration(minutes: 2),
    this.hangupWaitOnSignOut = const Duration(seconds: 5),
    this.emergencyRestartNoticeAfter = const Duration(seconds: 5),
    this._screenShown = true,
    this.endToneHold = Duration.zero,
    this.emergencyToPhoneDialer = true,
    bool? refusesEmergencyNumbers,
    this.emergencyRegistrationWait = const Duration(seconds: 20),
    this.emergencyCheckWait = const Duration(seconds: 2),
    this.ringLookAgain = const Duration(seconds: 1),
    this.ownCallsAgain = const Duration(seconds: 10),
    this.emergencyReadAgain = const [Duration(seconds: 5), Duration(seconds: 10), Duration(seconds: 25)],
    this.ringsItself = false,
    this.onEmergencyCall,
    Duration phoneMissingAfter = const Duration(seconds: 15),
    this.phoneRetryAfter = const Duration(seconds: 5),
    this.removeLimit = const Duration(seconds: 10),
    this.mayRing,
    this.callerPicture,
    RingToneFileWriter? ringToneFile,
    CallDiagnosticsLog? diagnosticsLog,
    PreferencesStore? preferences,
  }) : refusesEmergencyNumbers = refusesEmergencyNumbers ?? Platform.isAndroid,
       phoneWatch = PhoneWatch(tellAfter: phoneMissingAfter),
       _telecom = telecom,
       _preferences = preferences ?? MemoryPreferencesStore(),
       diagnostics = diagnosticsLog ?? CallDiagnosticsLog(),
       _ringToneFile = ringToneFile ?? writeRingToneFile,
       _audioBridge = TelecomAudioRouteBridge(telecom),
       _engineBuilder = engineBuilder ?? _defaultEngineBuilder,
       _clock = clock ?? DateTime.now {
    _telecomSub = _telecom.events.listen(_onTelecomEvent);
    _routeSub = _audioBridge.telecomRoutesChanged.listen((routes) {
      diagnostics.route(_audioBridge.currentTelecomRoute, routes.length);
      _rebuildAndEmit();
    });
    _platformMetaReady = _initPlatformMeta();
    unawaited(_platformMetaReady.then((_) => _configureTelecom()));
  }

  /// Whether emergency numbers go to the phone's own dialer instead of the
  /// phone system: a phone has a dialer and a mobile network that knows
  /// where it is. A computer has neither, so the desktop app places them
  /// through the phone system as the web caller does (#1098).
  final bool emergencyToPhoneDialer;

  /// Whether the phone's call system refuses an app's call to a number it
  /// counts as an emergency number: Android's does, whether it is given as a
  /// number or as a SIP call. It takes one with a server after it.
  final bool refusesEmergencyNumbers;

  /// How long an emergency call waits for a phone system to register when
  /// none is: longer than an ordinary call, since a cold start from a link
  /// takes more than a few seconds (P158d (3)).
  final Duration emergencyRegistrationWait;

  /// How long the app waits for the server's emergency check before it
  /// refuses a call for the microphone (#1916).
  final Duration emergencyCheckWait;

  /// The waits before each further look whether a call placed from here is an
  /// emergency call by the server's word, while nobody answered it and the
  /// server's call is not known: well within the two minutes after which
  /// Android's side ends a call that is none (#3167).
  final List<Duration> emergencyReadAgain;

  /// Time between two looks whether a call still rings, once the phone is
  /// registered again ([_endRingsThatAreOver]).
  final Duration ringLookAgain;

  /// Time until the person's own calls are asked for again after a failure.
  final Duration ownCallsAgain;

  /// Whether the app rings for an incoming call itself. A phone's call
  /// system rings (CallKit, the Android ringer); a computer has none, so
  /// the desktop app plays the ring tone while a call rings and nothing
  /// else runs.
  final bool ringsItself;

  /// An emergency call is up, and once more when it has ended.
  final void Function()? onEmergencyCall;
  bool _emergencyWasUp = false;

  /// Asked before the app rings itself: false while the computer's do not
  /// disturb is on (the call still shows, silently).
  final Future<bool> Function()? mayRing;

  /// The picture of the colleague behind [number] on a phone system, null
  /// for none: the system's call notification shows it (#1101).
  final Future<Uint8List?> Function(String systemId, String number)? callerPicture;

  /// The calls on the call system whose caller's picture was looked up.
  final Set<String> _picturesAsked = {};
  bool _ringing = false;
  bool _waiting = false;

  void _syncOwnRinging() {
    if (!ringsItself) return;
    final live = _allLiveCalls();
    final ringing = live.any((c) => c.snapshot.state == ce.CallState.ringingIn);
    final talking = live.any((c) => c.snapshot.state != ce.CallState.ringingIn) || _emergencyBeside();
    final ring = ringing && !talking;
    if (ring != _ringing) {
      _ringing = ring;
      if (ring) {
        unawaited(
          () async {
            if (mayRing != null && !await mayRing!.call().catchError((Object _) => true)) return;
            if (_ringing && !_disposed) await _tonePlayer.playRingtone(_settings.ringTone);
          }().catchError((Object _) {}),
        );
      } else {
        unawaited(_tonePlayer.stopRingtone().catchError((Object _) {}));
      }
    }
    // A second call during a call: the call-waiting tone, which a phone's
    // call system plays and a computer has none of (#1289). Silent under do
    // not disturb, as the ringer is, and only once beside an emergency call.
    final waiting = ringing && talking;
    if (waiting != _waiting) {
      _waiting = waiting;
      if (waiting) {
        unawaited(
          () async {
            if (mayRing != null && !await mayRing!.call().catchError((Object _) => true)) return;
            if (_waiting && !_disposed) await _tonePlayer.playCallWaiting(once: _emergencyBeside());
          }().catchError((Object _) {}),
        );
      } else {
        unawaited(_tonePlayer.stopCallWaiting().catchError((Object _) {}));
      }
    }
  }

  /// How long the busy or call-ended tone plays before the call leaves the
  /// phone's call system (Telecom keeps the call's audio route meanwhile).
  final Duration endToneHold;

  final RingToneFileWriter _ringToneFile;

  /// Counts ring preference applications; see [_applyRingPreferences].
  int _ringPreferencesGeneration = 0;

  /// What happened to calls, for the diagnostics export.
  final CallDiagnosticsLog diagnostics;

  /// The app's call log and the phone's (Telecom, audio focus, foreground
  /// service, ringer) in time order, for the diagnostics export.
  Future<List<String>> callDiagnosticsLines() async {
    var phone = const <String>[];
    try {
      phone = await _telecom.callDiagnostics();
    } on Object {
      // Hosts without the telecom plugin.
    }
    return CallDiagnosticsLog.merge(diagnostics.lines, phone);
  }

  static const bool _testPureTones = kDebugMode && bool.fromEnvironment('NEOPBX_TEST_PURE_TONES');

  final tc.Telecom _telecom;

  /// Keeps each phone system's emergency numbers for when it cannot be
  /// reached (#1258).
  final PreferencesStore _preferences;
  final AppPermissions _permissions;
  final PhoneDialer _phoneDialer;
  final ce.ConnectivityMonitor _connectivity;
  final CallTonePlayer _tonePlayer;
  final TelecomAudioRouteBridge _audioBridge;
  final CallEngineBuilder _engineBuilder;
  final DateTime Function() _clock;
  final Duration qualityRetryDelay;
  final Duration tickInterval;
  final Duration wakeRegistrationTimeout;
  final Duration expectedTakeTimeout;

  /// The longest a call a push rang may ring when the server says nothing more.
  final Duration pushCallRingLimit;

  /// The longest a test call rings (#859).
  final Duration testCallRingLimit;

  /// How long the app stays registered over SIP while it is not on the
  /// screen and no call is up, before it unregisters every phone system that
  /// can wake it by push (#868). Android freezes an app soon after it leaves
  /// the screen; a frozen app keeps its socket open but answers nothing, so
  /// the server would ring it there and send no push.
  final Duration idleUnregisterAfter;

  /// How long a hang-up that waits for its server keeps the phone system
  /// awake off the screen before it is given up (#2324).
  final Duration hangupWaitWhileIdle;

  /// How long a hang-up that waits gets before a sign-out removes its phone
  /// system (#2324).
  final Duration hangupWaitOnSignOut;

  /// How long an emergency call rings with its server's socket down in a
  /// restart before the person is told it may not have gone out (#2324).
  final Duration emergencyRestartNoticeAfter;

  /// Whether a push can wake this phone for a phone system; the push service
  /// sets it. Without it the app stays registered, the only way calls arrive.
  bool Function(String systemId)? pushReachable;

  /// Asks the server again whether a wake reaches this phone on [systemId],
  /// right before the app leaves SIP (#903): push turned off or wakes that
  /// no longer go out keep it registered.
  Future<void> Function(String systemId)? confirmPushReach;

  // Whether the app is on the screen (resumed or inactive). A push that
  // starts the app runs it without a screen.
  bool _screenShown;
  Timer? _idleTimer;

  /// Invoked when an incoming call goes unanswered (never on answeredElsewhere or decline).
  final Future<void> Function(String systemId, CallParty party)? onMissedCall;

  /// Invoked when the user declines an incoming call with a reply message.
  final Future<bool> Function(String systemId, CallParty party, String text)? onReplyMessage;

  /// Invoked from "Open phone settings" on the blocked microphone screen.
  final Future<void> Function()? onOpenMicrophoneSettings;

  /// Invoked if SIP credentials or `/ws/sip` report the session ended.
  /// The session of a phone system ended: its id and the session the
  /// slot's connection was signed in with, so a newer sign-in stays.
  final Future<void> Function(String systemId, String? sessionId)? onSignedOut;

  /// Whether the phone system [systemId]'s session ended while a call is up
  /// on it, so the call screen says the person signs in again after it.
  final bool Function(String systemId)? signInAfterCall;

  /// Whether a sign-out of the system waits for its last call (#1834): when that call ends, the system's
  /// phone goes in the same step, so no call is answered or placed before the sign-out.
  final bool Function(String systemId)? signOutPending;

  // Systems whose phone went for a sign-out: not started again until [reopenAfterSignOut]
  final _closedForSignOut = <String>{};

  /// The sign-out of [systemId] is through or taken back: its phone may start again if it is still
  /// signed in.
  void reopenAfterSignOut(String systemId) => _closedForSignOut.remove(systemId);

  /// Draws the call again: what [signInAfterCall] answers has changed.
  void signInAfterCallChanged() => _rebuildAndEmit();

  /// Optional UI hook showing a one-sentence reason before requesting a system
  /// permission. Returns true to continue with the OS request.
  PermissionPrompt? onRequestPermission;

  /// Invoked on incoming calls when `CallSettings.vibration` is enabled.
  final Future<void> Function()? onVibrate;

  final StreamController<CallViewState?> _viewChanges = StreamController<CallViewState?>.broadcast();
  final StreamController<ElsewhereCall?> _elsewhereChanges = StreamController<ElsewhereCall?>.broadcast();
  final StreamController<CallNotice> _notices = StreamController<CallNotice>.broadcast();
  final StreamController<AppDevice> _appDevices = StreamController<AppDevice>.broadcast();

  // Calls a push rang before the server said which call it is, by the
  // provisional Telecom id the native side reported (docs/mobile.md, "Push").
  final Map<String, _PushCall> _pushCalls = <String, _PushCall>{};

  // Answer (true) or end (false) on the call screen for a call nobody here
  // tracks yet: a push that starts the app rings before Dart handles the wake,
  // and the person may answer or decline in between. trackPushCall takes them.
  final Map<String, bool> _untrackedCallActions = <String, bool>{};

  final Map<String, _SystemSlot> _slots = <String, _SystemSlot>{};
  final Map<String, _CallMeta> _callMeta = <String, _CallMeta>{};

  /// The calls that were joined into a call of three, by their keys, and the
  /// names of everyone else in it per phone system, read from the engine's
  /// live calls after Join and again on every call event while it lasts.
  final Set<String> _joinedKeys = <String>{};
  final Map<String, List<String>> _conferenceNames = <String, List<String>>{};
  final Map<String, String> _telecomToKey = <String, String>{};
  final Map<String, String> _keyToTelecom = <String, String>{};

  StreamSubscription<tc.TelecomEvent>? _telecomSub;
  StreamSubscription<List<tc.AudioRoute>>? _routeSub;
  Timer? _ticker;
  Timer? _movedClearTimer;
  Timer? _noticeTimer;
  late final Future<void> _platformMetaReady;
  Future<void> _syncChain = Future<void>.value();

  String? _activeSystemId;
  String? _countryIso;
  CallSettings _settings = const CallSettings();
  bool _telecomConfigured = false;
  List<String>? _pushServerIds;
  bool _microphoneAllowed = true;
  int _endToneSeq = 0;
  bool _disposed = false;

  CallViewState? _currentView;

  /// Emergency calls dialled while no phone system can place one.
  final _emergencyWaits = <_EmergencyWait>[];
  ElsewhereCall? _elsewhereCall;
  String? _inlineNotice;

  // Expected incoming X-NeoPBX-Take calls keyed by server callId (from Take it
  // here or concurrent push wakes).
  final Map<String, _PendingTake> _expectedTakes = <String, _PendingTake>{};

  // Retained briefly after moving a call to another device so the UI shows
  // "Now on <device>" and "Move back to this phone".
  _MovedCallState? _movedCall;

  // Consultation flag for "Ask first" transfer.
  bool _consulting = false;

  // Cached lookup names by phone system and normalized number: each phone
  // system has extensions of its own.
  final _resolvedParties = <(String, String), CallParty>{};

  // Counters suppressing echoed Telecom events triggered by our own calls to
  // Telecom (setHeld / setMuted / swapCalls / groupCalls), preventing feedback
  // loops, plus in-flight engine hold targets so rapid hold+swap events settle
  // idempotently.
  final Map<String, int> _pendingTelecomHolds = <String, int>{};
  final Map<String, int> _pendingTelecomMutes = <String, int>{};
  final Map<String, bool> _inFlightEngineHold = <String, bool>{};

  /// The call the person placed, answered or resumed last, on any phone system
  /// (its key, an object of its own while it is being placed); each engine
  /// knows it only of its own.
  Object? _turnedTo;

  /// The keys of the calls, the one the person was in last at the end.
  final _turns = <String>[];

  /// [byItself]: another call ended, and nobody pressed anything.
  void _turnTo(String key, {bool byItself = false}) {
    _turnedTo = key;
    // Beside an emergency call only after the person's yes
    if (!byItself) _callMeta[key]?.takenBeside = _emergenciesUp();
    _turns
      ..remove(key)
      ..add(key);
  }

  int _pendingTelecomSwaps = 0;
  int _pendingTelecomGroups = 0;

  static ce.CallEngine _defaultEngineBuilder(String _, ce.CallEngineConfig config) => ce.CallEngine(config);

  /// Stream of calls active on another of the person's devices ("Take it here").
  Stream<ElsewhereCall?> get elsewhereChanges => _elsewhereChanges.stream;

  /// Latest call on another device, or null.
  ElsewhereCall? get elsewhereCall => _elsewhereCall;

  /// What the person's mobile is called in the app's language, for a call that
  /// moves there; the app's screen sets it.
  String mobileName = '';

  /// Stream of transient notices (emergency handoff, errors, move outcomes).
  Stream<CallNotice> get notices => _notices.stream;

  /// Audio route controller backed by `telecom` (exposed for testing & inspection).
  TelecomAudioRouteBridge get audioBridge => _audioBridge;

  /// Registration state of a phone system's SIP engine, or null if not attached.
  ce.RegistrationState? registrationStateOf(String systemId) => _slots[systemId]?.engine.state.registration;

  /// Current app device id issued by the server for [systemId], if known.
  String? deviceIdOf(String systemId) => _slots[systemId]?.deviceId;

  /// This install's calling device on [systemId] with its SIP password, once
  /// the server issued them. The push registration needs both.
  AppDevice? appDeviceOf(String systemId) {
    final slot = _slots[systemId];
    final id = slot?.deviceId;
    final password = slot?.sipPassword;
    if (slot == null || id == null || id.isEmpty || password == null || password.isEmpty) return null;
    return AppDevice(systemId: systemId, deviceId: id, sipPassword: password);
  }

  /// Whether the server said this sign-in has no extension on [systemId]
  /// since its last SIP credentials. Only then does the app register for
  /// the account's notices; a device not known yet is no reason (#1614).
  bool noExtensionOf(String systemId) => _slots[systemId]?.noExtension ?? false;

  /// Every time the server issues SIP credentials for a phone system, and
  /// when it says the sign-in has no extension (then with an empty device
  /// id and password: [appDeviceOf] is null).
  Stream<AppDevice> get appDeviceChanges => _appDevices.stream;

  /// Whether a call a push rang still waits on the phone's call screen.
  bool hasPushCall(String provisionalTelecomId) => _pushCalls.containsKey(provisionalTelecomId);

  /// Whether the person tapped Answer on the push call [provisionalTelecomId].
  bool pushCallAnswerRequested(String provisionalTelecomId) =>
      _pushCalls[provisionalTelecomId]?.answerRequested ?? false;

  @override
  CallViewState? get current => _currentView;

  /// The phone systems with a call up here now. An automatic sign-out of
  /// one of them waits until its last call has ended (#1189). One on an
  /// emergency call is none of them: its session ends at once and that call
  /// goes on without it (#2598), unless a sign-out waited for another call
  /// before, which it still does.
  Set<String> get systemsInCall => _systemsInCall;
  Set<String> _systemsInCall = const {};
  final _systemsInCallChanges = StreamController<Set<String>>.broadcast();
  Stream<Set<String>> get systemsInCallChanges => _systemsInCallChanges.stream;

  /// The phone systems with an emergency call of the person up here, also one that outlived its
  /// session.
  Set<String> _systemsInEmergency = const {};
  final _systemsInEmergencyChanges = StreamController<Set<String>>.broadcast();
  Stream<Set<String>> get systemsInEmergencyChanges => _systemsInEmergencyChanges.stream;

  void _updateSystemsInCall() {
    final emergencies = {
      for (final slot in _slots.values)
        if (_emergencyUp(slot)) slot.system.id,
    };
    if (!setEquals(emergencies, _systemsInEmergency)) {
      _systemsInEmergency = Set.unmodifiable(emergencies);
      if (!_systemsInEmergencyChanges.isClosed) _systemsInEmergencyChanges.add(_systemsInEmergency);
    }
    if (emergencies.isNotEmpty || _emergencyWasUp) onEmergencyCall?.call();
    _emergencyWasUp = emergencies.isNotEmpty;
    final now = {
      for (final slot in _slots.values)
        if (!slot.parted && _holdsSignOut(slot)) slot.system.id,
    };
    // The emergency call that outlived its session ended: its phone goes too, and a sign-in since
    // gets one of its own
    for (final slot in _slots.values.where((s) => s.parted && !_emergencyUp(s)).toList(growable: false)) {
      unawaited(_removeSlot(slot.system.id).then((_) => _disposed ? null : _syncAgain?.call()));
    }
    if (setEquals(now, _systemsInCall)) return;
    // The last call of a system with a sign-out waiting ended: its phone goes now, before anything
    // else can ring or be dialled on it (#1834)
    for (final id in _systemsInCall.difference(now)) {
      if (signOutPending?.call(id) ?? false) {
        _closedForSignOut.add(id);
        unawaited(_endSlot(id));
      }
    }
    _systemsInCall = Set.unmodifiable(now);
    if (!_systemsInCallChanges.isClosed) _systemsInCallChanges.add(_systemsInCall);
    watchHeldSignOuts();
  }

  /// Whether a call on [slot] holds back a sign-out of its phone system.
  bool _holdsSignOut(_SystemSlot slot) {
    final live = slot.engine.state.calls.where((c) => !c.isEnded && !_isStuck(slot, c));
    if (!_emergencyUp(slot)) return live.isNotEmpty;
    return (signOutPending?.call(slot.system.id) ?? false) && live.any((c) => !_outlivesSession(slot, c));
  }

  /// Whether [call] goes on when the session of its phone system ends: an emergency call the person
  /// placed (#2598), or one that may be the emergency service calling this phone back (#3183).
  bool _outlivesSession(_SystemSlot slot, ce.CallSnapshot call) {
    final meta = _callMeta[_callKey(slot.system.id, call.id)];
    return meta != null && (meta.emergency || meta.callBack);
  }

  /// Whether an emergency call is up on [systemId]: one the person placed, or a call back. One that still
  /// waits for a connection counts on each, as any of them may take it.
  bool emergencyUpOn(String systemId) => switch (_slots[systemId]) {
    final slot? => _emergencyWaits.isNotEmpty || _emergencyUp(slot),
    null => false,
  };

  /// Whether one is up on any phone system, also on one signed out or removed during the call.
  bool get emergencyUp => _emergencyWaits.isNotEmpty || _slots.values.any(_emergencyUp);

  /// Whether an emergency call other than [key] is up, or on its way out.
  bool _emergencyBeside([String? key]) =>
      _emergencyWaits.isNotEmpty ||
      _slots.values.any((slot) => slot.placingEmergency > 0) ||
      _allLiveCalls().any((c) => c.key != key && _staysUp(c.key));

  /// Whether the person talks to the emergency service.
  bool get _emergencyAnswered => _allLiveCalls().any((c) => _staysUp(c.key) && c.snapshot.isEstablished);

  /// The question on the call screen, with the call it is about (null: a new
  /// one) and whether that is an emergency number.
  ({String? key, bool emergency, Completer<_Beside> answer})? _besideEmergency;

  /// Whether the person is asked before the call [key], or a new one (null),
  /// has the microphone: an emergency call keeps it alone until they say that
  /// they take another call too. A call back from the service is a call like
  /// any other here.
  bool _asksFirst(String? key) => !(key != null && (_staysUp(key) || _agreedBeside(key))) && _emergencyBeside(key);

  Set<String> _emergenciesUp() => {
    for (final c in _allLiveCalls())
      if (_staysUp(c.key)) c.key,
  };

  /// Whether the person took the call [key] beside the emergency calls that are
  /// up now: it comes back from hold without a question while they last.
  bool _agreedBeside(String key) =>
      _emergencyWaits.isEmpty &&
      !_slots.values.any((slot) => slot.placingEmergency > 0) &&
      (_callMeta[key]?.takenBeside.containsAll(_emergenciesUp()) ?? false);

  /// Shows the question. The call the person turned to last has it: one that
  /// is open for another call makes room, so that nothing is refused without a
  /// word. Only one about an emergency number stays until it is answered.
  Future<_Beside> _askBesideEmergency(String? key, {bool emergency = false}) async {
    while (true) {
      final open = _besideEmergency;
      if (open == null) break;
      if (key != null && open.key == key) return open.answer.future;
      if (!open.emergency) {
        _closeQuestion(_Beside.replaced);
      } else {
        await open.answer.future;
        if (_disposed || key != null && !_allLiveCalls().any((c) => c.key == key)) return _Beside.callOver;
        if (!_asksFirst(key)) return _Beside.emergencyOver;
      }
    }
    final question = _besideEmergency = (key: key, emergency: emergency, answer: Completer<_Beside>());
    _rebuildAndEmit();
    return question.answer.future;
  }

  /// How long what the person pressed still counts when the emergency call
  /// ends before they answered the question.
  static const besideCountsFor = Duration(minutes: 1);

  /// Whether the person goes on with a number they dialled or a call they
  /// resumed: they said yes, or the emergency call ended before they answered,
  /// soon enough that they still expect it. An emergency number always goes out.
  Future<bool> _goesOnBesideEmergency(String? key, {bool emergency = false}) async {
    final asked = _clock();
    final answer = await _askBesideEmergency(key, emergency: emergency);
    return answer == _Beside.take ||
        answer == _Beside.emergencyOver && (emergency || _clock().difference(asked) < besideCountsFor);
  }

  void _closeQuestion(_Beside answer) {
    final question = _besideEmergency;
    if (question == null) return;
    _besideEmergency = null;
    question.answer.complete(_disposed ? _Beside.callOver : answer);
    if (!_disposed) _rebuildAndEmit();
  }

  @override
  void answerBesideEmergency({required bool take}) => _closeQuestion(take ? _Beside.take : _Beside.stay);

  /// Closes the question when the emergency call or the call it is about is over.
  void _endQuestion() {
    final question = _besideEmergency;
    if (question == null) return;
    final key = question.key;
    if (key != null && !_allLiveCalls().any((c) => c.key == key)) {
      _closeQuestion(_Beside.callOver);
    } else if (!_emergencyBeside(key)) {
      _closeQuestion(_Beside.emergencyOver);
    }
  }

  /// Whether a call that outlives the session is up on [slot], or an emergency call on its way out.
  bool _emergencyUp(_SystemSlot slot) =>
      slot.placingEmergency > 0 || slot.engine.state.calls.any((c) => !c.isEnded && _outlivesSession(slot, c));

  /// How many minutes a call may show no sign of life before it no longer holds back a sign-out
  /// (#1834): its audio packets stopped coming, or it never left ringing or connecting. No call is cut
  /// while it is heard, and an emergency call never.
  static const stuckAfterMinutes = 15;

  /// The same for a call whose silence says little: on hold, one waiting with early sound, or one whose
  /// packets the system does not count.
  static const heldStuckAfterMinutes = 120;

  Timer? _signOutWatch;
  final _signOfLife = <String, (ce.CallState, int?)>{};
  final _quietMinutes = <String, int>{};

  /// Starts or stops the look at the calls that hold back a sign-out, once a minute while there are
  /// any. It counts looks, not the clock: a computer that slept adds one.
  void watchHeldSignOuts() {
    if (!_disposed && _systemsInCall.any((id) => signOutPending?.call(id) ?? false)) {
      _signOutWatch ??= Timer.periodic(const Duration(minutes: 1), (_) => lookForStuckCalls());
      return;
    }
    _signOutWatch?.cancel();
    _signOutWatch = null;
    _signOfLife.clear();
    _quietMinutes.clear();
  }

  /// One look at the calls that hold back a sign-out.
  @visibleForTesting
  void lookForStuckCalls() {
    for (final slot in _slots.values) {
      if (!(signOutPending?.call(slot.system.id) ?? false)) continue;
      for (final call in slot.engine.state.calls.where((c) => !c.isEnded)) {
        final key = _callKey(slot.system.id, call.id);
        final sign = (call.state, call.statistics?.packetsReceived);
        _quietMinutes[key] = _signOfLife[key] == sign ? (_quietMinutes[key] ?? 0) + 1 : 0;
        _signOfLife[key] = sign;
      }
    }
    _updateSystemsInCall();
  }

  bool _isStuck(_SystemSlot slot, ce.CallSnapshot call) {
    final key = _callKey(slot.system.id, call.id);
    final quiet = _quietMinutes[key] ?? 0;
    if (quiet < stuckAfterMinutes || (_callMeta[key]?.emergency ?? false)) return false;
    final silenceTells = switch (call.state) {
      ce.CallState.dialing || ce.CallState.ringingOut || ce.CallState.ringingIn || ce.CallState.connecting => true,
      ce.CallState.answered || ce.CallState.reconnecting => call.statistics?.packetsReceived != null,
      _ => false,
    };
    return silenceTells || quiet >= heldStuckAfterMinutes;
  }

  @override
  Stream<CallViewState?> get changes => _viewChanges.stream;

  @override
  CallActions get actions => this;

  @override
  bool get microphoneAllowed => _microphoneAllowed;

  Future<void> _initPlatformMeta() async {
    try {
      _countryIso = await _phoneDialer.countryIso();
      final mic = await _permissions.microphoneStatus();
      _microphoneAllowed = mic != PermissionState.denied;
    } on Object {
      // Safe fallback in bare unit tests.
    }
  }

  Future<void> _configureTelecom() async {
    if (_disposed) return;
    _telecomConfigured = true;
    try {
      await _telecom.configure(
        tc.TelecomConfig(
          appName: 'NeoPBX',
          maxCallGroups: 2,
          maxCallsPerCallGroup: 2,
          supportsVideo: false,
          includesCallsInRecents: _settings.showInPhoneCallList,
          ringtoneSound: ringToneSoundFile(_settings.ringTone),
          provisionalCallerName: _provisionalCallerName,
          pushServerIds: _pushServerIds,
        ),
      );
    } on Object {
      // Ignore on desktop or test hosts without telecom plugin.
    }
    await _applyRingPreferences();
  }

  /// Android rings in the app (Telecom does not ring for a self-managed
  /// call): the chosen ring tone as a file, or the phone's own, and whether
  /// the person lets the app vibrate. The phone's silent and vibrate mode and
  /// Do Not Disturb apply on top.
  ///
  /// Settings can change while a ring tone file is still being written (the
  /// settings provider applies every change without waiting): only the newest
  /// application reaches the ringer, so an older one never lands last.
  Future<void> _applyRingPreferences() async {
    final generation = ++_ringPreferencesGeneration;
    final settings = _settings;
    String? path;
    // Only Android's ringer plays a file
    if (settings.ringTone != RingToneChoice.system && defaultTargetPlatform == TargetPlatform.android) {
      try {
        path = await _ringToneFile(settings.ringTone);
      } on Object {
        path = null;
      }
      if (generation != _ringPreferencesGeneration) return;
    }
    try {
      await _telecom.setRingPreferences(soundPath: path, vibrate: settings.vibration);
    } on Object {
      // Hosts without the telecom plugin.
    }
  }

  String _provisionalCallerName = 'NeoPBX call';

  /// The name a call a push rang shows until the server names the caller
  /// ("NeoPBX call" in the person's language). The phone keeps it for the
  /// next push that starts the app.
  /// The relay's ids of the phone systems signed in here (#869): the phone
  /// rings for no call push of another id, a phone system it left.
  Future<void> setPushServerIds(Iterable<String> ids) async {
    final sorted = ids.toSet().toList()..sort();
    final previous = _pushServerIds;
    if (_disposed || (previous != null && previous.join('\n') == sorted.join('\n'))) return;
    _pushServerIds = List.unmodifiable(sorted);
    if (_telecomConfigured) await _configureTelecom();
  }

  Future<void> setProvisionalCallerName(String name) async {
    if (_disposed || name.isEmpty || name == _provisionalCallerName) return;
    _provisionalCallerName = name;
    if (_telecomConfigured) await _configureTelecom();
  }

  /// Applies updated call settings from [callSettingsProvider] to `telecom`
  /// and all live [ce.CallEngine] instances.
  Future<void> applySettings(CallSettings settings) async {
    if (_disposed) return;
    final previous = _settings;
    _settings = settings;
    if (!_telecomConfigured ||
        previous.showInPhoneCallList != settings.showInPhoneCallList ||
        previous.ringTone != settings.ringTone) {
      await _configureTelecom();
    } else if (previous.vibration != settings.vibration) {
      await _applyRingPreferences();
    }
    if (!_testPureTones && previous.noiseSuppressionDefault != settings.noiseSuppressionDefault) {
      for (final slot in _slots.values) {
        if (slot.engine.state.calls.every((c) => c.isEnded)) {
          try {
            await slot.engine.setNoiseSuppression(enabled: settings.noiseSuppressionDefault);
          } on Object {
            // Engine may not have started yet.
          }
        }
      }
    }
  }

  /// Synchronizes registered SIP engines with the phone's signed-in systems.
  ///
  /// Every signed-in phone system stays registered for incoming calls; signed-out
  /// or removed systems are unregistered and disposed cleanly.
  Future<void> syncSystems(
    List<PhoneSystem> systems, {
    required String? activeSystemId,
    required Future<ServerConnection?> Function(String systemId) connectionFor,
  }) {
    _syncAgain = () => syncSystems(systems, activeSystemId: activeSystemId, connectionFor: connectionFor);
    // Before the wait for the sync under way: a phone that waits behind it is missing too
    final wanted = {
      for (final s in systems)
        if (s.signedIn && !_closedForSignOut.contains(s.id)) s.id,
    };
    if (!_disposed) {
      phoneWatch.missingIds.where((id) => !wanted.contains(id)).toList(growable: false).forEach(phoneWatch.settled);
      wanted.where((id) => !_slots.containsKey(id)).forEach(phoneWatch.missing);
    }
    final run = _syncChain.then(
      (_) => _syncSystemsSerial(systems, activeSystemId: activeSystemId, connectionFor: connectionFor),
    );
    _syncChain = run.catchError((Object _) {});
    return run;
  }

  /// The phone systems whose phone is missing here, and why (#3059).
  final PhoneWatch phoneWatch;

  /// The first wait before the app tries by itself for a phone that is missing; each next one is
  /// twice as long, up to 12 times this one.
  final Duration phoneRetryAfter;

  /// How long the other phone systems wait for the end of one that was signed out; longer than
  /// [hangupWaitOnSignOut].
  final Duration removeLimit;

  /// The wait for the end of a phone system that was signed out, at most [removeLimit]; it ends
  /// with the service.
  Completer<void>? _removeWait;
  Timer? _removeTimer;

  /// The last sync, asked for again while a phone system has no connection.
  Future<void> Function()? _syncAgain;
  Timer? _phoneRetry;
  int _phoneRetries = 0;

  /// Registers [systemId]'s phone now, on the person's word.
  void connectPhone(String systemId) {
    if (_disposed) return;
    final slot = _slots[systemId];
    if (slot == null) {
      unawaited(_syncAgain?.call());
    } else {
      _connectSlot(slot);
    }
  }

  void _connectSlot(_SystemSlot slot) {
    final reg = slot.engine.state.registration;
    if (reg == ce.RegistrationState.failed || reg == ce.RegistrationState.off) {
      unawaited(slot.engine.start());
    } else {
      unawaited(slot.engine.reconnectNow());
    }
  }

  bool _waitsForRetry(String systemId) {
    final slot = _slots[systemId];
    if (slot == null) return true;
    final state = slot.engine.state;
    // An engine that is not failed tries by itself
    return state.registration == ce.RegistrationState.failed &&
        PhoneProblem.of(state.error ?? ce.CallEngineErrorCode.network).triesAgain;
  }

  /// Tries again for the phones nothing else brings back: one without a connection, and one whose
  /// engine gave up.
  void _armPhoneRetry() {
    if (_disposed || !phoneWatch.missingIds.any(_waitsForRetry)) {
      _phoneRetry?.cancel();
      _phoneRetry = null;
      if (phoneWatch.missingIds.isEmpty) _phoneRetries = 0;
      return;
    }
    _phoneRetry ??= Timer(phoneRetryAfter * math.min(1 << math.min(_phoneRetries, 4), 12), () {
      _phoneRetry = null;
      _phoneRetries++;
      final waiting = phoneWatch.missingIds.where(_waitsForRetry).toList(growable: false);
      if (waiting.any((id) => !_slots.containsKey(id))) unawaited(_syncAgain?.call());
      for (final id in waiting) {
        final slot = _slots[id];
        if (slot != null) _connectSlot(slot);
      }
      _armPhoneRetry();
    });
  }

  void _watchPhone(_SystemSlot slot, ce.CallEngineState state) {
    if (!identical(_slots[slot.system.id], slot)) return;
    if (state.registration == ce.RegistrationState.registered ||
        slot.sleeping ||
        state.error == ce.CallEngineErrorCode.noExtension) {
      phoneWatch.settled(slot.system.id);
    } else {
      final error = state.error;
      phoneWatch.missing(slot.system.id, error == null ? null : PhoneProblem.of(error));
    }
    _armPhoneRetry();
  }

  Future<void> _syncSystemsSerial(
    List<PhoneSystem> systems, {
    required String? activeSystemId,
    required Future<ServerConnection?> Function(String systemId) connectionFor,
  }) async {
    if (_disposed) return;
    _activeSystemId = activeSystemId;
    final wantedIds = <String>{
      for (final s in systems)
        if (s.signedIn) s.id,
    };

    // Unregister and tear down signed-out or removed systems.
    for (final existingId in _slots.keys.toList(growable: false)) {
      final sys = systems.where((s) => s.id == existingId).firstOrNull;
      final existing = _slots[existingId]!;
      final identityChanged =
          sys == null ||
          !sys.signedIn ||
          sys.address.origin != existing.system.address.origin ||
          sys.username != existing.system.username ||
          sys.installKeyId != existing.system.installKeyId;
      if (!wantedIds.contains(existingId) || identityChanged) {
        // The slot is out of the list at once; what is left of its end holds nobody else's phone up
        final limit = _removeWait = Completer<void>();
        final timer = _removeTimer = Timer(removeLimit, limit.complete);
        // A phone system taken out of the list has no screen for a call any more
        await Future.any([sys == null ? _removeSlot(existingId) : _endSlot(existingId), limit.future]);
        timer.cancel();
      }
    }

    // An older sync that ran meanwhile may have noted one that is signed out now
    for (final id in phoneWatch.missingIds.toList(growable: false)) {
      if (!wantedIds.contains(id) || _closedForSignOut.contains(id)) phoneWatch.settled(id);
    }

    // Start engines for all signed-in systems.
    for (final sys in systems) {
      if (!sys.signedIn || _closedForSignOut.contains(sys.id)) continue;
      if (_slots[sys.id] case final slot?) {
        // One whose emergency call outlived the session before keeps to that; the new one's phone
        // starts after it
        if (!slot.parted) slot.system = sys;
        continue;
      }
      phoneWatch.missing(sys.id);
      final conn = await connectionFor(sys.id);
      if (_disposed) return;
      if (_slots.containsKey(sys.id)) continue;
      if (conn == null) {
        phoneWatch.missing(sys.id, PhoneProblem.signInUnreadable);
        continue;
      }
      await _addSlot(sys, conn);
    }
    _armPhoneRetry();

    await _reconcileLiveLeases();
    await refreshOwnState();
    _rebuildAndEmit();
  }

  Future<void> _reconcileLiveLeases() async {
    if (_disposed) return;
    for (final slot in _slots.values.toList(growable: false)) {
      final needsLease =
          !slot.parted &&
          (slot.system.id == _activeSystemId ||
              slot.engine.state.calls.any((c) => !c.isEnded) ||
              _movedCall?.systemId == slot.system.id);
      if (needsLease) {
        slot.ensureLiveLease();
      } else {
        await slot.releaseLiveLease();
      }
    }
  }

  /// Whether the app is on the screen. Off the screen (in the background, a
  /// push started it, or the person swiped it away) the app unregisters once
  /// no call is up; back on the screen it registers again.
  void setScreenShown(bool shown) {
    if (_disposed || _screenShown == shown) return;
    _screenShown = shown;
    if (shown) {
      _idleTimer?.cancel();
      _idleTimer = null;
      _reachAsked = false;
      // A computer's app runs on behind other windows: what it said there still holds
      if (!ringsItself) phoneWatch.restart();
      for (final slot in _slots.values) {
        if (!slot.sleeping) continue;
        slot.sleeping = false;
        diagnostics.record('sip_awake', 'system=${_slots.keys.toList().indexOf(slot.system.id) + 1}', {
          'system': _slots.keys.toList().indexOf(slot.system.id) + 1,
        });
        unawaited(slot.engine.start());
      }
    } else {
      checkIdle();
    }
  }

  bool get _idle =>
      !_screenShown &&
      _pushCalls.isEmpty &&
      _expectedTakes.isEmpty &&
      _movedCall == null &&
      _emergencyWaits.isEmpty &&
      _slots.values.every((s) => s.engine.state.calls.every((c) => c.isEnded));

  bool _canSleep(_SystemSlot slot, {bool askReach = false}) {
    final reachable = pushReachable;
    final reg = slot.engine.state.registration;
    return reachable != null &&
        !slot.sleeping &&
        reg != ce.RegistrationState.off &&
        reg != ce.RegistrationState.failed &&
        (askReach || reachable(slot.system.id));
  }

  /// Whether the app asked the servers about push since it left the screen:
  /// once per time off the screen, so a phone whose wakes fail asks again
  /// the next time, not every few seconds (#903).
  bool _reachAsked = false;

  bool get _mayAskReach => confirmPushReach != null && !_reachAsked;

  /// Looks again whether the app may unregister (#868): no screen, no call,
  /// and a phone system a push can reach. The push service calls it once a
  /// registration reached the server.
  void checkIdle() {
    if (_disposed) return;
    if (!_idle || !_slots.values.any((s) => _canSleep(s, askReach: _mayAskReach))) {
      _idleTimer?.cancel();
      _idleTimer = null;
      return;
    }
    _idleTimer ??= Timer(idleUnregisterAfter, () {
      _idleTimer = null;
      unawaited(_sleepIdle());
    });
  }

  Future<void> _sleepIdle() async {
    if (_disposed || !_idle) return;
    final confirm = confirmPushReach;
    if (confirm != null && !_reachAsked) {
      _reachAsked = true;
      for (final slot in _slots.values.where((s) => _canSleep(s, askReach: true)).toList(growable: false)) {
        try {
          await confirm(slot.system.id);
        } on Object {
          // Unanswered: what the last registration said stands.
        }
      }
      if (_disposed || !_idle) return;
    }
    for (final slot in _slots.values.where(_canSleep).toList(growable: false)) {
      if (slot.engine.hasPendingHangups) {
        unawaited(_sleepAfterHangups(slot));
        continue;
      }
      _sleep(slot);
    }
  }

  void _sleep(_SystemSlot slot) {
    slot.sleeping = true;
    diagnostics.record('sip_asleep', 'system=${_slots.keys.toList().indexOf(slot.system.id) + 1}', {
      'system': _slots.keys.toList().indexOf(slot.system.id) + 1,
    });
    unawaited(slot.engine.stop());
  }

  /// A hang-up that waits for the server keeps its phone system awake, for
  /// [hangupWaitWhileIdle] at most; a stop after that says it was given up
  /// (#2324).
  Future<void> _sleepAfterHangups(_SystemSlot slot) async {
    if (slot.sleepAfterHangups) return;
    slot.sleepAfterHangups = true;
    try {
      await slot.engine.sendPendingHangups(hangupWaitWhileIdle);
    } finally {
      slot.sleepAfterHangups = false;
    }
    if (_disposed || !_idle || !identical(_slots[slot.system.id], slot) || !_canSleep(slot)) return;
    _sleep(slot);
  }

  /// An emergency call that rings while its server restarts goes on through
  /// the restart, but the person is not left waiting in silence: after a
  /// few seconds without a socket they are told it may not have gone out,
  /// until the socket is back or the call ends as not placed (#2324).
  ///
  /// The same holds for one the server says nothing to at all, as on a
  /// computer that has not noticed that its network is gone (#3219).
  void _emergencyThroughRestart(_SystemSlot slot, ce.SipStep step) {
    if (step == ce.SipStep.serverRestart) {
      final call = _ringingEmergency(slot);
      if (call != null) _doubtEmergency(slot, call.id);
    } else if (step == ce.SipStep.socketOpen) {
      _emergencyIsOut(slot);
    }
  }

  void _doubtEmergency(_SystemSlot slot, String callId) {
    slot.doubtedCall = callId;
    slot.emergencyRestartTimer?.cancel();
    slot.emergencyRestartTimer = Timer(emergencyRestartNoticeAfter, () {
      slot.emergencyRestartTimer = null;
      final call = _ringingEmergency(slot);
      if (_disposed || call == null) return;
      slot.emergencyRestartTold = true;
      _emitNotice(CallNotice(kind: CallNoticeKind.emergencyMayNotBeOut, number: call.remote.number));
    });
  }

  void _emergencyIsOut(_SystemSlot slot) {
    slot.emergencyRestartTimer?.cancel();
    slot.emergencyRestartTimer = null;
    if (slot.emergencyRestartTold) {
      slot.emergencyRestartTold = false;
      _emitNotice(const CallNotice(kind: CallNoticeKind.emergencyBack));
    }
  }

  /// The server has the call [callId]. The answer to another call says
  /// nothing about an emergency call.
  void _inviteAnswered(_SystemSlot slot, String callId) {
    slot.answeredInvites.add(callId);
    if (slot.doubtedCall == callId) _emergencyIsOut(slot);
  }

  /// An emergency call of [slot] that rings there, not answered yet.
  ce.CallSnapshot? _ringingEmergency(_SystemSlot slot) {
    for (final call in slot.engine.state.calls) {
      if (call.isEnded || call.direction != ce.CallDirection.outgoing) continue;
      if (call.state != ce.CallState.dialing &&
          call.state != ce.CallState.ringingOut &&
          call.state != ce.CallState.earlyMedia) {
        continue;
      }
      if (_callMeta[_callKey(slot.system.id, call.id)]?.emergency ?? false) return call;
    }
    return null;
  }

  final StreamController<bool> _pendingHangupChanges = StreamController<bool>.broadcast();

  @override
  Stream<bool> get pendingChanges => _pendingHangupChanges.stream;

  /// Whether a hang-up still waits for a phone system's server (#2324).
  @override
  bool get hasPendingHangups => _slots.values.any((s) => s.engine.hasPendingHangups);

  /// Waits at most [limit] for the waiting hang-ups to go out: true when
  /// none waits any more. Quit asks it first (#2324).
  @override
  Future<bool> sendWaitingHangups(Duration limit) async {
    final sent = await Future.wait([for (final s in _slots.values) s.engine.sendPendingHangups(limit)]);
    return sent.every((ok) => ok);
  }

  /// Notifies the call service of app lifecycle transitions (for example resume
  /// from background) so SIP sockets reconnect promptly if dropped while asleep.
  Future<void> onAppResumed() async {
    if (_disposed) return;
    for (final slot in _slots.values) {
      final reg = slot.engine.state.registration;
      if (reg != ce.RegistrationState.registered) {
        if ((reg == ce.RegistrationState.failed || reg == ce.RegistrationState.off) && slot.retryOnResume) {
          slot.retryOnResume = false;
          unawaited(slot.engine.start());
        } else {
          unawaited(slot.engine.reconnectNow());
        }
      }
    }
    await refreshOwnState();
  }

  /// Feeds a [LiveMessage] received from `ServerConnection` / `liveEventMessagesProvider`
  /// so own-device call state and move outcomes update in real time without
  /// opening any extra live event socket.
  void handleLiveMessage(String systemId, LiveMessage message) {
    if (_disposed) return;
    if (message.type == 'call.move') {
      _handleMoveEvent(systemId, message);
      return;
    }
    if (message.type == LiveMessage.resync || message.type.startsWith('call.') || message.type.startsWith('device.')) {
      _followAdd(message);
      unawaited(_refreshSlotOwnState(systemId));
      unawaited(_refreshConference(systemId));
    }
    // Another country, or a socket that was away while it changed: read the
    // emergency numbers again (#1362).
    if (message.type == LiveMessage.emergencyChanged || message.type == LiveMessage.resync) {
      final slot = _slots[systemId];
      if (slot != null) unawaited(_loadEmergencyNumbers(slot));
    }
  }

  /// Push-wake seam (#654): given a woken [callId] on [systemId], ensures SIP
  /// registration is up, sets expected `X-NeoPBX-Take`, and asks the server via
  /// `POST /api/me/calls/{id}/answer` to ring this exact device for that exact
  /// pending call.
  Future<WakeAnswerResult> handleWake({
    required String callId,
    required String systemId,
    String? handle,
    String? fromName,
    String? fromNumber,
    String? provisionalCallId,
  }) async {
    if (_disposed) {
      return const WakeAnswerResult(accepted: false, errorCode: 'disposed');
    }
    final slot = _slots[systemId];
    if (slot == null || slot.parted) {
      await _endProvisional(provisionalCallId, tc.TelecomEndReason.failed);
      return const WakeAnswerResult(accepted: false, errorCode: 'unknown_system');
    }

    if (fromNumber != null && fromNumber.isNotEmpty) {
      _resolvedParties[(systemId, EmergencyNumbers.normalize(fromNumber))] = CallParty(
        name: (fromName != null && fromName.isNotEmpty) ? fromName : fromNumber,
        number: fromNumber,
      );
    }

    if (provisionalCallId != null && (fromName != null || fromNumber != null)) {
      try {
        await _telecom.updateCall(
          tc.CallUpdate(
            callId: provisionalCallId,
            displayName: (fromName != null && fromName.isNotEmpty) ? fromName : fromNumber,
            handle: fromNumber,
          ),
        );
      } on Object {
        // Best-effort metadata update.
      }
    }

    // Bring up SIP registration if not already registered.
    final registered = await _waitForRegistration(slot, timeout: wakeRegistrationTimeout, confirm: true);
    if (_disposed || !identical(_slots[systemId], slot)) {
      await _endProvisional(provisionalCallId, tc.TelecomEndReason.failed);
      return const WakeAnswerResult(accepted: false, errorCode: 'signed_out');
    }
    if (!registered || slot.deviceId == null || slot.deviceId!.isEmpty) {
      await _endProvisional(provisionalCallId, tc.TelecomEndReason.failed);
      return const WakeAnswerResult(accepted: false, errorCode: 'not_registered');
    }

    // Arm expected X-NeoPBX-Take before calling POST /api/me/calls/{id}/answer
    // so a fast INVITE is auto-answered without ringing twice.
    _armExpectedTake(callId, systemId: systemId, provisionalTelecomId: provisionalCallId);
    try {
      Future<void> answer() => slot.connection.api.answerMyPendingCall(
        id: callId,
        body: api.AnswerMyPendingCallBody(deviceId: slot.deviceId!),
      );
      await answer();
      _expectedTakes[callId]?.askAgain = answer;
      return WakeAnswerResult(accepted: true, callId: callId);
    } on ApiException catch (e) {
      _clearExpectedTake(callId);
      if (e.code == 'answer_in_progress') {
        // The server rings this device over SIP for this call already (#868):
        // answer that one, now or as it arrives.
        final twin = _sipTwin(systemId, fromNumber ?? '', callId: callId);
        if (twin != null) {
          await _endProvisional(provisionalCallId, tc.TelecomEndReason.answeredElsewhere);
          await _answerEngineCall(twin.$1, twin.$2, _callKey(systemId, twin.$2));
          return WakeAnswerResult(accepted: true, callId: callId);
        }
        if (provisionalCallId != null && !_pushCalls.containsKey(provisionalCallId)) {
          final waiting = _PushCall(systemId: systemId, provisionalTelecomId: provisionalCallId)
            ..callId = callId
            ..party = (fromNumber != null && fromNumber.isNotEmpty)
                ? CallParty(name: (fromName ?? '').isNotEmpty ? fromName! : fromNumber, number: fromNumber)
                : null
            ..answerRequested = true;
          _pushCalls[provisionalCallId] = waiting;
          waiting.timer = Timer(wakeRegistrationTimeout, () {
            if (identical(_pushCalls[provisionalCallId], waiting)) {
              _pushCalls.remove(provisionalCallId);
              unawaited(_endProvisional(provisionalCallId, tc.TelecomEndReason.failed));
            }
          });
          return WakeAnswerResult(accepted: true, callId: callId);
        }
      }
      final reason = e.code == 'call_not_ringing' || e.status == 404
          ? tc.TelecomEndReason.answeredElsewhere
          : tc.TelecomEndReason.failed;
      await _endProvisional(provisionalCallId, reason);
      return WakeAnswerResult(accepted: false, errorCode: e.code.isNotEmpty ? e.code : 'http_${e.status}');
    } on Object {
      _clearExpectedTake(callId);
      await _endProvisional(provisionalCallId, tc.TelecomEndReason.failed);
      return const WakeAnswerResult(accepted: false, errorCode: 'network');
    }
  }

  // ---- Calls a push rang (docs/mobile.md, "Push") ----------------------------

  /// A push rang [provisionalTelecomId] on the phone's call screen for
  /// [systemId]; the server has not said yet which call it is. The phone shows
  /// "NeoPBX call" until [resolvePushCall] names the caller.
  void trackPushCall({required String systemId, required String provisionalTelecomId}) {
    if (_disposed || _pushCalls.containsKey(provisionalTelecomId)) return;
    if (_telecomToKey.containsKey(provisionalTelecomId)) return;
    final early = _untrackedCallActions.remove(provisionalTelecomId);
    // Declined or ended on the call screen before the app knew it.
    if (early == false) return;
    final pushCall = _PushCall(systemId: systemId, provisionalTelecomId: provisionalTelecomId)
      ..answerRequested = early ?? false;
    _pushCalls[provisionalTelecomId] = pushCall;
    // A call nobody hears about again must not ring for ever.
    pushCall.timer = Timer(pushCallRingLimit, () {
      if (identical(_pushCalls[provisionalTelecomId], pushCall)) {
        _pushCalls.remove(provisionalTelecomId);
        unawaited(_endProvisional(provisionalTelecomId, tc.TelecomEndReason.unanswered));
      }
    });
  }

  /// What the person's server says about a push call: [callId] still ringing
  /// ([state] `ringing`), missed (`missed`), or nothing ([callId] null: it was
  /// answered elsewhere or ended). Safe to call again while the call rings.
  Future<void> resolvePushCall(
    String provisionalTelecomId, {
    String? callId,
    String state = '',
    String fromName = '',
    String fromNumber = '',
  }) async {
    final pushCall = _pushCalls[provisionalTelecomId];
    if (_disposed || pushCall == null || pushCall.isTest) return;
    if (callId == null || callId.isEmpty) {
      _pushCalls.remove(provisionalTelecomId);
      pushCall.cancelTimer();
      await _endProvisional(provisionalTelecomId, tc.TelecomEndReason.answeredElsewhere);
      return;
    }
    // Two pushes for one call: the phone shows it once.
    final twin = _pushCalls.values
        .where((c) => c != pushCall && c.systemId == pushCall.systemId && c.callId == callId)
        .firstOrNull;
    if (twin != null) {
      _pushCalls.remove(provisionalTelecomId);
      pushCall.cancelTimer();
      if (pushCall.answerRequested) twin.answerRequested = true;
      await _endProvisional(provisionalTelecomId, tc.TelecomEndReason.answeredElsewhere);
      if (twin.answerRequested) _answerPushCall(twin);
      return;
    }
    final party = CallParty(name: fromName.isNotEmpty ? fromName : fromNumber, number: fromNumber);
    final named = party.name.isNotEmpty && party.name != pushCall.party?.name;
    pushCall
      ..callId = callId
      ..party = party;
    if (fromNumber.isNotEmpty) {
      _resolvedParties[(pushCall.systemId, EmergencyNumbers.normalize(fromNumber))] = party;
    }
    if (named) {
      try {
        await _telecom.updateCall(
          tc.CallUpdate(
            callId: provisionalTelecomId,
            displayName: party.name,
            handle: fromNumber.isNotEmpty ? fromNumber : null,
          ),
        );
      } on Object {
        // The call may have left the call screen meanwhile.
      }
    }
    unawaited(_sendCallerPicture(pushCall.systemId, provisionalTelecomId, fromNumber));
    if (state == 'missed') {
      _pushCalls.remove(provisionalTelecomId);
      pushCall.cancelTimer();
      await _endProvisional(provisionalTelecomId, tc.TelecomEndReason.unanswered);
      unawaited(onMissedCall?.call(pushCall.systemId, party));
      return;
    }
    if (state != 'ringing') {
      _pushCalls.remove(provisionalTelecomId);
      pushCall.cancelTimer();
      await _endProvisional(provisionalTelecomId, tc.TelecomEndReason.answeredElsewhere);
      return;
    }
    // The server rang this phone over SIP as well (its socket had been
    // silent, #868) and that call is on the call screen already: one call.
    if (_sipTwin(pushCall.systemId, fromNumber, callId: callId) case (final slot, final engineCallId)) {
      _pushCalls.remove(provisionalTelecomId);
      pushCall.cancelTimer();
      await _endProvisional(provisionalTelecomId, tc.TelecomEndReason.answeredElsewhere);
      if (pushCall.answerRequested) {
        unawaited(_answerEngineCall(slot, engineCallId, _callKey(slot.system.id, engineCallId)));
      }
      return;
    }
    if (pushCall.answerRequested) _answerPushCall(pushCall);
  }

  // The server's call [callId], from [number], ringing here over SIP on
  // [systemId]. A SIP call that carries the server's call id (X-NeoPBX-Call)
  // pairs by that id alone; the number counts only when one side has no id
  // (#902).
  (_SystemSlot, String)? _sipTwin(String systemId, String number, {String? callId}) {
    final slot = _slots[systemId];
    if (slot == null) return null;
    for (final snap in slot.engine.state.calls) {
      if (snap.direction == ce.CallDirection.incoming &&
          snap.state == ce.CallState.ringingIn &&
          _sameCall(snap.serverCallId, snap.remote.number, callId, number)) {
        return (slot, snap.id);
      }
    }
    return null;
  }

  /// Whether a SIP call ([sipCallId], [sipNumber]) and a push call
  /// ([pushCallId], [pushNumber]) are the same call: by the server's call id
  /// when both have it, else by the caller's number.
  static bool _sameCall(String? sipCallId, String sipNumber, String? pushCallId, String pushNumber) {
    if (sipCallId != null && sipCallId.isNotEmpty && pushCallId != null && pushCallId.isNotEmpty) {
      return sipCallId == pushCallId;
    }
    return sipNumber.isNotEmpty &&
        pushNumber.isNotEmpty &&
        EmergencyNumbers.normalize(sipNumber) == EmergencyNumbers.normalize(pushNumber);
  }

  /// A test call the person asked for (#859) rang [provisionalTelecomId]: it
  /// shows [name], rings at most [testCallRingLimit], and Answer or Decline
  /// only ends it. It is no missed call.
  Future<void> ringTestCall(String provisionalTelecomId, {required String name}) async {
    final pushCall = _pushCalls[provisionalTelecomId];
    if (_disposed || pushCall == null) return;
    pushCall
      ..isTest = true
      ..cancelTimer();
    if (pushCall.answerRequested) {
      _pushCalls.remove(provisionalTelecomId);
      await _endProvisional(provisionalTelecomId, tc.TelecomEndReason.localEnded);
      return;
    }
    try {
      await _telecom.updateCall(tc.CallUpdate(callId: provisionalTelecomId, displayName: name));
    } on Object {
      // The call may have left the call screen meanwhile.
    }
    pushCall.timer = Timer(testCallRingLimit, () {
      if (identical(_pushCalls[provisionalTelecomId], pushCall)) {
        _pushCalls.remove(provisionalTelecomId);
        unawaited(_endProvisional(provisionalTelecomId, tc.TelecomEndReason.localEnded));
      }
    });
  }

  /// The phone lost contact with the phone system while a push call rang
  /// (#870): it cannot be answered, so it ends as unanswered, which the
  /// phone's call list shows as missed. False when it no longer rang.
  Future<bool> endPushCallOffline(String provisionalTelecomId) async {
    final pushCall = _pushCalls.remove(provisionalTelecomId);
    if (pushCall == null) return false;
    pushCall.cancelTimer();
    await _endProvisional(provisionalTelecomId, tc.TelecomEndReason.unanswered);
    return true;
  }

  /// The push came for a phone system this phone no longer has, or the
  /// person signed out meanwhile: the call leaves the call screen.
  Future<void> dropPushCall(String provisionalTelecomId) async {
    final pushCall = _pushCalls.remove(provisionalTelecomId);
    pushCall?.cancelTimer();
    await _endProvisional(provisionalTelecomId, tc.TelecomEndReason.failed);
  }

  /// The ringing push calls of [systemId], by provisional Telecom id.
  Map<String, String?> pushCallsOf(String systemId) => {
    for (final c in _pushCalls.values)
      if (c.systemId == systemId) c.provisionalTelecomId: c.callId,
  };

  void _onPushCallAnswered(String telecomId) {
    final pushCall = _pushCalls[telecomId];
    if (pushCall == null) {
      _rememberUntrackedCallAction(telecomId, answered: true);
      return;
    }
    if (pushCall.isTest) {
      _pushCalls.remove(telecomId);
      pushCall.cancelTimer();
      unawaited(_endProvisional(telecomId, tc.TelecomEndReason.localEnded));
      return;
    }
    pushCall.answerRequested = true;
    if (pushCall.callId != null) _answerPushCall(pushCall);
  }

  void _answerPushCall(_PushCall pushCall) {
    if (!identical(_pushCalls.remove(pushCall.provisionalTelecomId), pushCall)) return;
    pushCall.cancelTimer();
    unawaited(
      handleWake(
        callId: pushCall.callId!,
        systemId: pushCall.systemId,
        fromName: pushCall.party?.name,
        fromNumber: pushCall.party?.number,
        provisionalCallId: pushCall.provisionalTelecomId,
      ),
    );
  }

  void _forgetPushCall(String telecomId) {
    final pushCall = _pushCalls.remove(telecomId);
    if (pushCall != null) {
      pushCall.cancelTimer();
    } else if (_lookupByTelecomId(telecomId) == null) {
      _rememberUntrackedCallAction(telecomId, answered: false);
    }
  }

  void _rememberUntrackedCallAction(String telecomId, {required bool answered}) {
    _untrackedCallActions
      ..remove(telecomId)
      ..[telecomId] = answered;
    while (_untrackedCallActions.length > 16) {
      _untrackedCallActions.remove(_untrackedCallActions.keys.first);
    }
  }

  _PushCall? _pushCallFor(String systemId, String number, {String? callId}) {
    for (final c in _pushCalls.values) {
      if (c.systemId == systemId && _sameCall(callId, number, c.callId, c.party?.number ?? '')) {
        return c;
      }
    }
    return null;
  }

  Future<void> _endProvisional(String? provisionalCallId, tc.TelecomEndReason reason) async {
    if (provisionalCallId == null) return;
    try {
      await _telecom.endCall(provisionalCallId, reason: reason);
    } on Object {
      // Ignore if CallKit already dismissed it.
    }
  }

  Future<bool> _waitForRegistration(_SystemSlot slot, {required Duration timeout, bool confirm = false}) async {
    var reconnecting = false;
    if (slot.engine.state.registration == ce.RegistrationState.registered && slot.deviceId != null) {
      // A wake must not trust a socket that may be half-open: the server
      // would send the call's INVITE where nobody reads it (#1296)
      if (!confirm || await slot.engine.confirmRegistered()) {
        return true;
      }
      // The engine opens a new socket by itself
      reconnecting = true;
    }
    final completer = Completer<bool>();
    late final StreamSubscription<ce.CallEngineState> sub;
    final timer = Timer(timeout, () {
      if (!completer.isCompleted) completer.complete(false);
    });
    sub = slot.engine.states.listen(
      (state) {
        if (state.registration == ce.RegistrationState.registered && slot.deviceId != null) {
          if (!completer.isCompleted) completer.complete(true);
        } else if (state.registration == ce.RegistrationState.failed) {
          if (!completer.isCompleted) completer.complete(false);
        }
      },
      onDone: () {
        if (!completer.isCompleted) completer.complete(false);
      },
    );
    slot.sleeping = false;
    if (slot.engine.state.registration == ce.RegistrationState.off ||
        slot.engine.state.registration == ce.RegistrationState.failed) {
      unawaited(slot.engine.start());
    } else if (!reconnecting) {
      unawaited(slot.engine.reconnectNow());
    }
    try {
      return await completer.future;
    } finally {
      timer.cancel();
      await sub.cancel();
    }
  }

  /// How long a registration holds. A phone that sleeps renews it late: the
  /// app that stays connected without push asks for more
  /// (lib/features/updates/stay_connected.dart).
  Duration registerExpires = const Duration(seconds: 300);

  final StreamController<void> _registrationChanges = StreamController<void>.broadcast();

  /// A phone system's registration came or went ([registeredSystems]).
  Stream<void> get registrationChanges => _registrationChanges.stream;

  /// The phone systems a call reaches this device on now.
  Set<String> get registeredSystems => {
    for (final slot in _slots.values)
      if (slot.engine.state.registration == ce.RegistrationState.registered) slot.system.id,
  };

  /// Asks every phone system whether it still knows this device, and
  /// connects anew where it does not: a phone that slept missed its timers,
  /// and its socket may be dead without a word. One that does not answer
  /// holds up no other. Done when each is registered again, or after
  /// [limit]. A phone system with a call up or ringing is left alone: the
  /// call's own signalling shows that its line lives, and on a slow line an
  /// answer that comes late would cost the call its socket.
  Future<void> confirmConnections({Duration limit = const Duration(seconds: 7)}) => Future.wait([
    for (final slot in _slots.values)
      if (!slot.sleeping && slot.engine.state.calls.every((c) => c.isEnded || _isStuck(slot, c)))
        _confirmConnection(slot, limit),
  ]);

  Future<void> _confirmConnection(_SystemSlot slot, Duration limit) async {
    final engine = slot.engine;
    try {
      await () async {
        if (engine.state.registration == ce.RegistrationState.registered) {
          if (await engine.confirmRegistered(timeout: const Duration(seconds: 3))) return;
        } else if (engine.state.registration != ce.RegistrationState.failed) {
          // Its own next try may be a sleep away
          unawaited(engine.reconnectNow());
        } else {
          return;
        }
        if (engine.state.registration == ce.RegistrationState.registered) return;
        await engine.states.firstWhere((s) => s.registration == ce.RegistrationState.registered);
      }().timeout(limit);
    } on Object {
      // Not this time: the engine tries on, and the next look is minutes away
    }
  }

  Future<void> _addSlot(PhoneSystem system, ServerConnection connection) async {
    _watchNetworkForConnections();
    final socketBase = _wsBase(system.address);
    late final _SystemSlot slot;

    final config = ce.CallEngineConfig(
      socketBase: socketBase,
      credentialProvider: ce.CallbackCredentialProvider(() => _fetchCredentials(slot)),
      socketConnector: connection.appSessionId == null
          ? null
          : (uri, {headers = const <String, String>{}}) => _connectAppSipSocket(slot, uri),
      iceServerProvider: ce.CallbackIceServerProvider(() => _fetchIceServers(slot)),
      connectivityMonitor: _connectivity,
      registerExpires: registerExpires,
      audioRouteController: _audioBridge,
      audioCaptureConfig: _testPureTones
          ? const ce.AudioCaptureConfig(echoCancellation: false, noiseSuppression: false, autoGainControl: false)
          : const ce.AudioCaptureConfig(),
      noiseSuppressionController: ce.DefaultNoiseSuppressionController(
        initialEnabled: _testPureTones ? false : _settings.noiseSuppressionDefault,
      ),
      mayComeBack: (id, {after}) => _mayComeBack(slot, id, after: after),
      mergeDelegate: ce.CallbackCallMergeDelegate(
        ({required first, required second, required deviceId}) => _mergeCallsOnServer(slot, first, second, deviceId),
      ),
      mediaEngine: const FlutterWebRtcMediaEngine(disableHardwareAudioProcessing: _testPureTones),
      clock: _clock,
    );

    final engine = _engineBuilder(system.id, config);
    slot = _SystemSlot(system: system, connection: connection, engine: engine);
    _slots[system.id] = slot;

    slot.attachSubscription(engine.states.listen((state) => _onEngineState(slot, state)));
    slot.attachStepSubscription(
      engine.sipSteps.listen((s) {
        slot
          ..sipSince = _uptime.elapsed
          ..serverRestarts =
              s.step == ce.SipStep.serverRestart || slot.serverRestarts && s.step != ce.SipStep.registerAnswer;
        diagnostics.sipStep(_slots.keys.toList().indexOf(slot.system.id) + 1, s.step, s.ms, s.status);
        _emergencyThroughRestart(slot, s.step);
      }),
    );
    // A hang-up or an answer that could not go out at once, and what became
    // of it (#2324)
    slot.attachPendingSubscription(
      engine.pendingHangupChanges.listen((_) {
        if (!_pendingHangupChanges.isClosed) _pendingHangupChanges.add(hasPendingHangups);
      }),
    );
    slot.attachDeliverySubscription(
      engine.deliveries.listen((d) {
        final kind = switch (d.what) {
          ce.SipDelivery.inviteAnswered => null,
          ce.SipDelivery.hangupWaiting => CallNoticeKind.hangupNotSent,
          ce.SipDelivery.hangupSent => CallNoticeKind.hangupSent,
          ce.SipDelivery.hangupDropped => CallNoticeKind.hangupDropped,
          ce.SipDelivery.answerUnconfirmed => CallNoticeKind.actionNotSent,
        };
        kind == null ? _inviteAnswered(slot, d.callId) : _emitNotice(CallNotice(kind: kind));
      }),
    );
    _onEngineState(slot, engine.state);
    slot.attachLiveSubscription(connection.liveEvents().messages.listen((msg) => handleLiveMessage(system.id, msg)));
    if (system.id == _activeSystemId) {
      slot.ensureLiveLease();
    }

    unawaited(_loadEmergencyNumbers(slot));
    unawaited(_loadProfile(slot));
    unawaited(engine.start());
  }

  /// Ends the phone of a system whose session ended. An emergency call on it, or
  /// a call back of the emergency service, goes on until somebody hangs up
  /// (#2598, #3183): the slot stays for that call
  /// alone, and everything else of the system ends now.
  Future<void> _endSlot(String systemId) async {
    final slot = _slots[systemId];
    if (slot == null || !_emergencyUp(slot)) return _removeSlot(systemId);
    if (slot.parted) return;
    slot.parted = true;
    phoneWatch.settled(systemId);
    for (final call in slot.engine.state.calls) {
      final meta = _callMeta[_callKey(systemId, call.id)];
      if (call.state == ce.CallState.ringingIn && (meta?.maybeCallBack ?? false)) meta!.callBack = true;
    }
    for (final call in slot.engine.state.calls.where((c) => !c.isEnded && !_outlivesSession(slot, c)).toList()) {
      // One that only rings here goes on ringing on the person's other devices
      unawaited(
        (call.state == ce.CallState.ringingIn
                ? slot.engine.decline(call.id, statusCode: 480, reasonPhrase: 'Temporarily Unavailable')
                : slot.engine.hangup(call.id))
            .catchError((Object _) {}),
      );
    }
    await slot.endLive();
    await _endWaitingCalls(systemId);
    _rebuildAndEmit();
  }

  Future<void> _removeSlot(String systemId) async {
    final slot = _slots.remove(systemId);
    if (slot == null) return;
    _resolvedParties.removeWhere((key, _) => key.$1 == systemId);
    // A hang-up that still waits gets a few seconds before the phone system
    // goes; a stop after that says it was given up (#2324)
    if (!_disposed && slot.engine.hasPendingHangups) {
      await slot.engine.sendPendingHangups(hangupWaitOnSignOut);
      await slot.engine.stop();
    }
    // Cancel all engine timers synchronously on entry before any await.
    final engineDispose = slot.engine.dispose().catchError((Object _) {});
    await slot.cancelSubscription();
    await _endWaitingCalls(systemId);
    for (final call in slot.engine.state.calls) {
      final key = _callKey(systemId, call.id);
      _inFlightEngineHold.remove(key);
      final telecomId = _keyToTelecom.remove(key);
      if (telecomId != null) {
        _telecomToKey.remove(telecomId);
        _clearPendingTelecomEcho(telecomId);
        try {
          await _telecom.endCall(telecomId, reason: tc.TelecomEndReason.localEnded);
        } on Object {
          // Best-effort cleanup.
        }
      }
      _callMeta.remove(key)?.emergencyRead?.cancel();
      _turns.remove(key);
      _joinedKeys.remove(key);
    }
    await engineDispose;
    if (_movedCall?.systemId == systemId) {
      _movedCall = null;
    }
  }

  /// Ends what waits on [systemId] without a call of its engine: calls a push rang, and takes.
  Future<void> _endWaitingCalls(String systemId) async {
    for (final pushCall in _pushCalls.values.where((c) => c.systemId == systemId).toList(growable: false)) {
      _pushCalls.remove(pushCall.provisionalTelecomId);
      pushCall.cancelTimer();
      await _endProvisional(pushCall.provisionalTelecomId, tc.TelecomEndReason.failed);
    }
    final cancelledTakes = _expectedTakes.values.where((t) => t.systemId == systemId).toList(growable: false);
    for (final entry in cancelledTakes) {
      _clearExpectedTake(entry.callId);
      if (entry.provisionalTelecomId != null) {
        await _endProvisional(entry.provisionalTelecomId, tc.TelecomEndReason.failed);
      }
    }
  }

  Future<ce.SipSocket> _connectAppSipSocket(_SystemSlot slot, Uri uri) async {
    final deviceId = uri.queryParameters['device'] ?? slot.deviceId ?? '';
    final path = uri.path.isEmpty ? '/ws/sip' : uri.path;
    try {
      // Ownership transfers to IoSipSocket, which closes it in close().
      // ignore: close_sinks
      final ws = await slot.connection.openSipSocket(deviceId: deviceId, path: path);
      return ce.IoSipSocket.fromWebSocket(ws);
    } on SocketRefused catch (e) {
      throw ce.SipSocketConnectException('HTTP ${e.status}', httpStatus: e.status);
    } on AppLockRequiredException {
      throw const ce.SipSocketConnectException('App locked');
    } on ApiException catch (e) {
      throw ce.SipSocketConnectException(e.message, httpStatus: e.status > 0 ? e.status : null);
    } on SocketException catch (e) {
      throw ce.SipSocketConnectException(e.message);
    } on HttpException catch (e) {
      throw ce.SipSocketConnectException(e.message);
    } on WebSocketException catch (e) {
      throw ce.SipSocketConnectException(e.message);
    } on TimeoutException {
      throw const ce.SipSocketConnectException('WebSocket connect timed out', timedOut: true);
    }
  }

  Future<ce.SipCredentials> _fetchCredentials(_SystemSlot slot) async {
    try {
      final res = await slot.connection.api.issueAppSIPCredentials();
      slot.deviceId = res.deviceId;
      slot.deviceName = res.deviceName;
      slot.sipPassword = res.password;
      slot.noExtension = false;
      if (!_appDevices.isClosed) {
        _appDevices.add(AppDevice(systemId: slot.system.id, deviceId: res.deviceId, sipPassword: res.password));
      }
      final expiresAt = DateTime.tryParse(res.expiresAt)?.toUtc() ?? _clock().toUtc().add(const Duration(hours: 12));
      return ce.SipCredentials(
        deviceId: res.deviceId,
        username: res.username,
        password: res.password,
        extension: res.extension,
        displayName: res.displayName,
        domain: res.domain,
        socketPath: res.socketPath,
        expiresAt: expiresAt,
      );
    } on AppLockRequiredException {
      throw const ce.CallEngineException(ce.CallEngineErrorCode.network, 'App locked');
    } on ApiException catch (e) {
      throw _mapCredentialError(e);
    } on Object {
      throw const ce.CallEngineException(ce.CallEngineErrorCode.network, 'Failed to fetch SIP credentials');
    }
  }

  ce.CallEngineException _mapCredentialError(ApiException e) {
    if (e.status == 401 || e.code == 'session_required' || e.code == 'token_invalid') {
      return const ce.CallEngineException(ce.CallEngineErrorCode.signedOut, 'Signed out');
    }
    return switch (e.code) {
      'no_extension' => const ce.CallEngineException(ce.CallEngineErrorCode.noExtension, 'No extension'),
      'device_disabled' ||
      'web_device_disabled' ||
      'extension_disabled' => const ce.CallEngineException(ce.CallEngineErrorCode.deviceDisabled, 'Device disabled'),
      'device_limit' => const ce.CallEngineException(ce.CallEngineErrorCode.deviceLimit, 'Device limit reached'),
      _ when e.status >= 400 && e.status < 500 => ce.CallEngineException(ce.CallEngineErrorCode.server, e.message),
      _ => ce.CallEngineException(ce.CallEngineErrorCode.network, e.message),
    };
  }

  Future<List<ce.IceServer>> _fetchIceServers(_SystemSlot slot) async {
    try {
      final res = await slot.connection.api.getICEServers();
      return [
        for (final item in res.iceServers)
          ce.IceServer(urls: item.urls, username: item.username, credential: item.credential),
      ];
    } on Object {
      return const <ce.IceServer>[];
    }
  }

  static String _emergencyKey(String systemId) => 'calls.emergency_numbers.$systemId';

  /// The phone system's emergency numbers (`GET /api/emergency/numbers`),
  /// which every signed-in person may read: first those kept from the last
  /// time, then the server's, which are kept for the next time it cannot be
  /// reached (#1258).
  Future<void> _loadEmergencyNumbers(_SystemSlot slot) async {
    final key = _emergencyKey(slot.system.id);
    try {
      final kept = await _preferences.getString(key);
      if (kept != null && slot.emergencyNumbers.isEmpty) {
        slot.setEmergency(api.EmergencyNumbers.fromJson(jsonDecode(kept) as Map<String, Object?>));
      }
    } on Object {
      // A broken entry is replaced by the server's answer below.
    }
    try {
      final answer = await slot.connection.api.getEmergencyNumbers();
      slot.setEmergency(answer);
      // A list over the limits counts as none and is not kept (#1363).
      if (slot.emergencyNumbers.isEmpty) {
        await _preferences.remove(key);
      } else {
        await _preferences.setString(key, jsonEncode(answer.toJson()));
      }
    } on Object {
      // Not reachable: the kept list, or every country's numbers (P90).
    }
  }

  Future<void> _loadProfile(_SystemSlot slot) async {
    try {
      final profile = await slot.connection.api.getWebCallerProfile();
      slot.features = profile.features;
      final extId = profile.extension?.id;
      if (extId != null && extId.isNotEmpty) {
        try {
          final forwarding = await slot.connection.api.getForwarding(id: extId);
          slot.mobileNumber = forwarding.mobileNumber.trim();
        } on Object {
          // Forwarding may not be enabled or readable; move to mobile simply won't list it.
        }
      }
    } on Object {
      // Defaults stay conservative until profile loads.
    }
    await _refreshSlotOwnState(slot.system.id);
    _rebuildAndEmit();
  }

  /// Refreshes own live calls (`GET /api/me/calls`) and own devices
  /// (`GET /api/me/devices`) for the active system.
  Future<void> refreshOwnState() async {
    final activeId = _activeSystemId;
    if (activeId == null) return;
    await _refreshSlotOwnState(activeId);
  }

  Future<void> _refreshSlotOwnState(String systemId) async {
    final slot = _slots[systemId];
    if (slot == null || slot.parted || _disposed) return;
    try {
      final devices = await slot.connection.api.listMyDevices(limit: 50);
      slot.devices = devices.items;
    } on Object {
      // Keep previous list on transient failure.
    }
    try {
      final calls = await slot.connection.api.listMyLiveCalls(limit: 20);
      slot.ownCalls = calls.items;
      slot.ownCallsAgain?.cancel();
      _markServerEmergencies(slot);
      _markCallBacks(slot);
    } on Object {
      // Keep previous list on transient failure. No event says that a call in
      // it ended while the server restarted
      if (slot.ownCalls.isNotEmpty) {
        slot.ownCallsAgain?.cancel();
        slot.ownCallsAgain = Timer(ownCallsAgain, () => unawaited(_refreshSlotOwnState(systemId)));
      }
    }
    _recomputeElsewhere();
    _rebuildAndEmit();
  }

  /// A call of this phone is an emergency call when the server says so, though
  /// the app did not know the number as one, such as 9112 with an outside line
  /// (#3167). Only the Call-ID of its INVITE tells which call it is; a server
  /// that does not give it changes nothing.
  void _markServerEmergencies(_SystemSlot slot) {
    for (final snap in slot.engine.state.calls) {
      if (snap.isEnded || !(_ownCallBySipCallId(slot, snap)?.emergency ?? false)) continue;
      final key = _callKey(slot.system.id, snap.id);
      final meta = _callMeta[key];
      final telecomId = _keyToTelecom[key];
      if (meta == null) continue;
      meta.emergency = true;
      slot.engine.keepUp(snap.id);
      if (telecomId == null || !meta.telecomReported || meta.goesOnToldToPhone) continue;
      meta.goesOnToldToPhone = true;
      unawaited(_goesOnWhenRefused(telecomId));
    }
  }

  /// Notes which answered calls may be the emergency service calling this phone back: the server keeps
  /// them past the end of the session (`outlives_session`). Only the call id of the INVITE tells which
  /// call it is.
  void _markCallBacks(_SystemSlot slot) {
    _noteListed(slot, slot.ownCalls);
    for (final own in slot.ownCalls) {
      for (final snap in slot.engine.state.calls) {
        if (snap.isEnded || snap.serverCallId != own.id) continue;
        _callMeta[_callKey(slot.system.id, snap.id)]?.callBack = own.outlivesSession ?? false;
      }
    }
    _updateSystemsInCall();
  }

  /// Ends what still rings here though the server no longer has the call: the
  /// caller gave up while the phone had no network, or the server keeps no
  /// connection for a phone that comes back (no SIP keeper), and the word of it
  /// went to one that was gone (#3346).
  ///
  /// Only a call the server listed before, and only when two looks in a row miss
  /// it: an end sent by mistake would take the call from the person. A server
  /// that just started may list no calls until it has taken them over from the
  /// phone system, up to 1.4.0 without a word. So an empty list counts only once
  /// it stayed empty for [_emptyFor], with the same connection for calls. What
  /// may be the emergency service calling back rings until the server ends it.
  Future<void> _endRingsThatAreOver(_SystemSlot slot) async {
    if (slot.looksAtRings) return;
    slot.looksAtRings = true;
    try {
      List<ce.CallSnapshot> ringing() => [
        for (final snap in slot.engine.state.calls)
          if (snap.state == ce.CallState.ringingIn &&
              (_callMeta[_callKey(slot.system.id, snap.id)]?.mayEndUnseen ?? false))
            snap,
      ];
      var missed = <String>{};
      Duration? emptySince;
      var wait = ringLookAgain;
      // A phone rings for two minutes at most
      final until = _uptime.elapsed + ringLookAgain * 125;
      while (ringing().isNotEmpty && _uptime.elapsed < until) {
        await Future<void>.delayed(wait);
        if (_disposed || !identical(_slots[slot.system.id], slot)) return;
        wait = ringLookAgain;
        final List<api.OwnCall> own;
        try {
          if (slot.serverRestarts) throw StateError('the server restarts');
          final page = await slot.connection.api.listMyLiveCalls(limit: 20);
          if (page.items.length < page.total) return;
          own = page.items;
        } on Object {
          missed = {};
          emptySince = null;
          continue;
        }
        _noteListed(slot, own);
        final there = {
          for (final c in own)
            if (c.state != 'ended') c.id,
        };
        final gone = {
          for (final snap in ringing())
            if (!there.contains(snap.serverCallId)) snap.id,
        };
        final now = _uptime.elapsed;
        emptySince = own.isEmpty ? emptySince ?? now : null;
        final counts = emptySince == null || now - emptySince >= _emptyFor && now - slot.sipSince >= _emptyFor;
        for (final id in counts ? gone.intersection(missed) : const <String>{}) {
          unawaited(
            slot.engine.decline(
              id,
              statusCode: 480,
              reasonPhrase: 'Temporarily Unavailable',
              endReason: ce.CallEndReason.remoteHangup,
            ),
          );
        }
        missed = gone;
        if (gone.isEmpty) wait = ringLookAgain * 4;
      }
    } finally {
      slot.looksAtRings = false;
    }
  }

  Duration get _emptyFor => ringLookAgain * 15;

  /// Time since the service began, whatever the clock does.
  final Stopwatch _uptime = Stopwatch()..start();

  /// Notes which calls the server lists, and which of them may be emergency
  /// calls back.
  void _noteListed(_SystemSlot slot, List<api.OwnCall> listed) {
    for (final snap in slot.engine.state.calls) {
      final own = listed.where((c) => c.id == snap.serverCallId).firstOrNull;
      if (own == null) continue;
      final meta = _callMeta[_callKey(slot.system.id, snap.id)];
      meta?.listed = true;
      if (own.emergency || (own.mayBeCallback ?? false) || (own.outlivesSession ?? false)) meta?.maybeCallBack = true;
    }
  }

  /// Whether the server's own call of [snap] is known, past the moment in
  /// which the server still finds out where it goes.
  bool _serverCallKnown(_SystemSlot slot, ce.CallSnapshot snap) {
    final own = _ownCallBySipCallId(slot, snap);
    return own != null && own.state != 'routing';
  }

  /// Looks again whether the call [key] is an emergency call: the read at its
  /// events may have failed, and it may never come to ring (#3167). A few
  /// looks at most, and nothing waits for them.
  void _readUntilKnown(_SystemSlot slot, String key, _CallMeta meta, [int look = 0]) {
    if (look >= emergencyReadAgain.length) return;
    meta.emergencyRead = Timer(emergencyReadAgain[look], () {
      final snap = slot.lastSnapshots[meta.engineCallId];
      if (_disposed || snap == null || snap.isEnded || !identical(_callMeta[key], meta)) return;
      if (meta.everAnswered || meta.goesOnToldToPhone || _serverCallKnown(slot, snap)) return;
      unawaited(_refreshSlotOwnState(slot.system.id));
      _readUntilKnown(slot, key, meta, look + 1);
    });
  }

  void _recomputeElsewhere() {
    final slot = _activeSystemId == null ? null : _slots[_activeSystemId!];
    if (slot == null || slot.parted) {
      _setElsewhere(null);
      return;
    }
    final myDeviceId = slot.deviceId;
    final other = slot.ownCalls.where((c) {
      if (c.state != 'talking' || !c.movable) return false;
      if (myDeviceId != null && c.deviceId == myDeviceId) return false;
      return c.deviceId.isNotEmpty;
    }).firstOrNull;
    if (other == null) {
      _setElsewhere(null);
      return;
    }
    final remoteName = other.remote.name.isNotEmpty ? other.remote.name : other.remote.number;
    _setElsewhere(
      ElsewhereCall(
        id: other.id,
        systemId: slot.system.id,
        deviceName: other.deviceName,
        remoteName: remoteName,
        remoteNumber: other.remote.number,
        taking: _expectedTakes.containsKey(other.id),
      ),
    );
  }

  void _setElsewhere(ElsewhereCall? next) {
    if (_elsewhereCall?.id == next?.id &&
        _elsewhereCall?.deviceName == next?.deviceName &&
        _elsewhereCall?.taking == next?.taking &&
        _elsewhereCall?.systemId == next?.systemId) {
      return;
    }
    _elsewhereCall = next;
    if (!_elsewhereChanges.isClosed) _elsewhereChanges.add(next);
  }

  // ---- CallStarter: placing outgoing calls ---------------------------------

  @override
  Future<void> call(String target) => _startCall(target);

  /// The emergency number [number] is, by the phone systems' lists
  /// (`GET /api/emergency`) and the country's numbers; null for any other.
  Future<String?> emergencyNumberOf(String number) => _matchEmergency(number);

  /// The emergency number [target] is, by the phone systems' lists and the
  /// country's numbers; null for any other number.
  Future<String?> _matchEmergency(String target, {_SystemSlot? slot}) async {
    final trimmed = target.trim();
    if (trimmed.isEmpty) return null;
    final countryIso = await _currentCountry();
    final checkSlot = slot ?? _activeSlot();
    // Every form the servers take, as they listed them.
    // Read as the servers read it (EmergencyNumbers.serverKey): a link,
    // tones after the number, a run of # as the send key and any number of
    // codes before it.
    final key = EmergencyNumbers.serverKey(trimmed);
    for (final s in {..._slots.values, ?checkSlot}) {
      final n = key == null
          ? null
          : EmergencyNumbers.readForms(key, s.emergencyForms, s.emergencyCountry, phoneIso: countryIso);
      if (n != null) return n;
    }
    final extraEmergency = <String>{
      for (final s in _slots.values) ...s.emergencyNumbers,
      if (checkSlot != null) ...checkSlot.emergencyNumbers,
    };
    // A phone system whose list the app has neither read nor kept: then
    // every country a server can be in, so no emergency call is held back
    // because the app was unsure (P84, P90). One phone system without its
    // list is enough: another system's list says nothing about its country.
    final unknown =
        extraEmergency.isEmpty ||
        _slots.values.any((s) => s.emergencyNumbers.isEmpty) ||
        (checkSlot != null && checkSlot.emergencyNumbers.isEmpty);
    final countries = unknown
        ? EmergencyNumbers.serverCountries
        : {for (final s in _slots.values) ?s.emergencyCountry, if (checkSlot != null) ?checkSlot.emergencyCountry};
    final matched = EmergencyNumbers.match(
      trimmed,
      countryIso: countryIso,
      countries: countries,
      extraNumbers: extraEmergency,
    );
    // Without a list, the digits of a help line of some country are an
    // extension like any other (100 to 110 in an office), unless the phone is
    // in that country (#2692)
    if (unknown &&
        matched == trimmed &&
        EmergencyNumbers.isHelpLineOnly(trimmed) &&
        !extraEmergency.contains(trimmed) &&
        !EmergencyNumbers.isOwnNumberOf(countryIso, trimmed)) {
      return null;
    }
    return matched;
  }

  /// Whether [target] calls the extension with these digits, though the
  /// country the phone is in has a help line with them (#2692). Only the
  /// digits alone, on the phone system the call goes out on, and only when
  /// its server says so ([_askServer]) and no signed-in phone system lists
  /// them as an emergency number: in every doubt the emergency number wins.
  Future<bool> _isExtensionBeforeHelpLine(String target, _SystemSlot? slot) async {
    if (slot == null || !EmergencyNumbers.isHelpLineIn(await _currentCountry(), target)) return false;
    if ({
      ..._slots.values,
      slot,
    }.any((s) => s.emergencyNumbers.contains(target) || s.emergencyForms.containsKey(target))) {
      return false;
    }
    final answer = await _askServer(target, slot);
    return answer != null && !answer.emergency && answer.extension;
  }

  /// The country the phone is in now (P95), read at every emergency check:
  /// the time zone changes when the person lands, while the app runs.
  Future<String?> _currentCountry() async {
    await _platformMetaReady;
    try {
      _countryIso = await _phoneDialer.countryIso();
    } on Object {
      // Keep the country read last.
    }
    return _countryIso;
  }

  /// Hands [target] to the phone's own dialer when it is an emergency number
  /// of the country the phone is in. Another country's emergency number (a
  /// German phone on a French server dialling 15, or "+33 15") goes to the
  /// phone system, which routes it by its own plan: the phone's network
  /// would take the short code for one of its own country.
  ///
  /// Whether there is a dialer is asked before (P158d (1)): only a device
  /// that has none (a tablet, an iPad without a linked iPhone) gets
  /// [fallback], and [target] is then the bare emergency number for the
  /// phone system (the call engine takes no pauses or tones, and an
  /// emergency call always shows the number). Once the dialer was offered
  /// the number, [handed] is true whatever it answered: on iOS a refusal may
  /// be the person cancelling "Call 112?", and the app then places nothing.
  Future<({bool handed, bool fallback, String target})> _handoffEmergencyIfMatched(String target) async {
    final notHanded = (handed: false, fallback: false, target: target);
    if (!emergencyToPhoneDialer) return notHanded;
    if (target.trim().isEmpty) return notHanded;
    final countryIso = await _currentCountry();
    final matched = EmergencyNumbers.match(target, countryIso: countryIso);
    if (matched == null || !EmergencyNumbers.isOwnNumberOf(countryIso, matched)) return notHanded;
    if (!await _phoneDialer.canDial()) return (handed: false, fallback: true, target: matched);
    await _phoneDialer.openDialer(matched);
    _emitNotice(CallNotice(kind: CallNoticeKind.emergencyHandedToDialer, number: matched));
    return (handed: true, fallback: false, target: target);
  }

  /// The phone system an emergency call goes out on: the one on screen
  /// when it is registered, else any other signed-in one that is, else the
  /// first of them to register within [emergencyRegistrationWait] (a cold
  /// start from a link takes longer than an ordinary call waits). Null when
  /// none can (P158d (3)), and when the person hangs up first: until then
  /// [wait] is what the call screen shows (#3219).
  Future<_SystemSlot?> _slotForEmergency(_EmergencyWait wait) async {
    final active = _activeSlot();
    final order = [?active, ..._slots.values.where((s) => !identical(s, active) && !s.parted)];
    for (final s in order) {
      if (s.engine.canPlaceCalls) return s;
    }
    if (order.isEmpty) return null;
    final found = wait.found;
    var left = order.length;
    for (final s in order) {
      // A system in a server's restart takes the call the moment its socket
      // is back; the others once they register (#2311)
      final held = s.engine.state.registration == ce.RegistrationState.registered;
      unawaited(
        (held
                ? s.engine.whenPlaceable(emergencyRegistrationWait)
                : _waitForRegistration(s, timeout: emergencyRegistrationWait))
            .then((ok) {
              left--;
              if (ok && !found.isCompleted) found.complete(s);
              if (left == 0 && !found.isCompleted) found.complete(null);
            }),
      );
    }
    _emergencyWaits.add(wait);
    _syncTicker();
    _rebuildAndEmit();
    return found.future;
  }

  /// [on]: the phone system the call goes out on, the one on screen when null.
  Future<void> _startCall(String target, {String? existingTelecomCallId, _SystemSlot? on}) async {
    final start = Object();
    _starting.add(start);
    try {
      await _prepareCall(target, existingTelecomCallId: existingTelecomCallId, on: on, start: start);
    } finally {
      _starting.remove(start);
    }
  }

  Future<void> _prepareCall(
    String target, {
    required String? existingTelecomCallId,
    required _SystemSlot? on,
    required Object start,
  }) async {
    if (_disposed) {
      if (existingTelecomCallId != null) {
        await _safeEndTelecom(existingTelecomCallId, tc.TelecomEndReason.failed);
      }
      return;
    }
    if (target.trim().isEmpty) {
      if (existingTelecomCallId != null) {
        await _safeEndTelecom(existingTelecomCallId, tc.TelecomEndReason.failed);
      }
      return;
    }

    // 1. On a phone emergency numbers never go through NeoPBX: the phone's
    // own dialer takes them. Without a dialer they go through the phone
    // system as the bare number.
    final activeSlot = on ?? _activeSlot();
    final extension = await _isExtensionBeforeHelpLine(target.trim(), activeSlot);
    final handoff = extension
        ? (handed: false, fallback: false, target: target.trim())
        : await _handoffEmergencyIfMatched(target.trim());
    if (handoff.handed) {
      if (existingTelecomCallId != null) {
        await _safeEndTelecom(existingTelecomCallId, tc.TelecomEndReason.failed);
      }
      return;
    }
    var trimmed = handoff.target;
    var emergency = handoff.fallback || (!extension && await _matchEmergency(trimmed, slot: activeSlot) != null);

    // Beside an emergency call the person is asked first. Another emergency
    // number, also one that only the server knows, goes out at once as long as
    // nobody has answered the first
    if (_emergencyBeside()) {
      if (!emergency) {
        final number = await _askServerEmergency(trimmed, activeSlot);
        if (number != null) {
          trimmed = number;
          emergency = true;
        }
      }
      if ((!emergency || _emergencyAnswered) && !await _goesOnBesideEmergency(null, emergency: emergency)) {
        if (existingTelecomCallId != null) {
          await _safeEndTelecom(existingTelecomCallId, tc.TelecomEndReason.localEnded);
        }
        return;
      }
    }

    // 2. Ensure microphone permission before starting an outgoing call. An
    // emergency call is never refused for the microphone (P84): it is
    // placed, the control centre gets the number and can call back, and the
    // call screen says the microphone is off. A number the app's list does
    // not know as one (an outside line's 9112, a site's own number) is
    // asked of the server before the call is refused (#1916).
    if (emergency) {
      _microphoneAllowed = await _permissions.microphoneStatus() != PermissionState.denied;
    } else if (!await _ensureMicrophonePermission(notify: false)) {
      final number = await _askServerEmergency(trimmed, activeSlot);
      if (number == null) {
        _emitNotice(const CallNotice(kind: CallNoticeKind.microphoneDenied));
        if (existingTelecomCallId != null) {
          await _safeEndTelecom(existingTelecomCallId, tc.TelecomEndReason.failed);
        }
        return;
      }
      trimmed = number;
      emergency = true;
    }

    // Started by a car, a watch or the phone's call list, it is as much a
    // full call as one started here, also while it waits for a phone system
    // below (#3162)
    if (existingTelecomCallId != null && (emergency || extension)) {
      unawaited(_goesOnWhenRefused(existingTelecomCallId));
    }

    // 3. An emergency call goes out on any signed-in phone system that is
    // registered, and when none can place it the person is told so, with
    // no other error in between (P158d (3)).
    if (emergency) {
      final wait = _EmergencyWait(trimmed, since: _clock(), telecomId: existingTelecomCallId);
      final _SystemSlot? slot;
      final String? placed;
      try {
        slot = await _slotForEmergency(wait);
        placed = slot == null
            ? null
            : await _placeCallOnSlot(
                slot,
                trimmed,
                existingTelecomCallId: existingTelecomCallId,
                emergencyCall: true,
                start: start,
              );
      } finally {
        // Until here the call itself is not there to be shown
        if (_emergencyWaits.remove(wait) && !_disposed) {
          _syncTicker();
          _rebuildAndEmit();
        }
      }
      if (wait.hungUp) {
        // A cellular call taken instead, the car, the watch: the person did
        // not end it on this screen, and it never went out
        if (wait.endedByPhone) _emitNotice(CallNotice(kind: CallNoticeKind.emergencyNotPlaced, number: trimmed));
        if (placed != null) {
          unawaited(slot!.engine.hangup(placed));
        } else if (existingTelecomCallId != null) {
          await _safeEndTelecom(existingTelecomCallId, tc.TelecomEndReason.localEnded);
        }
        return;
      }
      if (placed == null) {
        if (slot == null && existingTelecomCallId != null) {
          await _safeEndTelecom(existingTelecomCallId, tc.TelecomEndReason.failed);
        }
        _emitNotice(CallNotice(kind: CallNoticeKind.emergencyNotPlaced, number: trimmed));
        return;
      }
      if (handoff.fallback) {
        _emitNotice(CallNotice(kind: CallNoticeKind.emergencyThroughPhoneSystem, number: trimmed));
      }
      return;
    }

    // 4. Ensure active phone system is signed in and registered.
    if (activeSlot == null) {
      _emitNotice(const CallNotice(kind: CallNoticeKind.signedOut));
      if (existingTelecomCallId != null) {
        await _safeEndTelecom(existingTelecomCallId, tc.TelecomEndReason.failed);
      }
      return;
    }
    if (activeSlot.engine.state.registration != ce.RegistrationState.registered) {
      final ok = await _waitForRegistration(activeSlot, timeout: const Duration(seconds: 5));
      if (!ok) {
        _emitRegistrationError(activeSlot.engine.state.error);
        if (existingTelecomCallId != null) {
          await _safeEndTelecom(existingTelecomCallId, tc.TelecomEndReason.failed);
        }
        return;
      }
    }

    await _placeCallOnSlot(
      activeSlot,
      trimmed,
      existingTelecomCallId: existingTelecomCallId,
      extension: extension,
      start: start,
    );
  }

  /// Places [target] on [slot] through the phone system; the phone's dialer
  /// is the caller's matter (_startCall). [emergencyCall] says the caller
  /// tells the person itself when the call does not go out, [extension] that
  /// the target is one, whatever the number lists say.
  Future<String?> _placeCallOnSlot(
    _SystemSlot slot,
    String target, {
    String? existingTelecomCallId,
    bool emergencyCall = false,
    bool extension = false,
    Object? start,
  }) async {
    final placing = start ?? Object();
    _starting.add(placing);
    _clearMovedCall();
    final emergency = emergencyCall || (!extension && await _matchEmergency(target, slot: slot) != null);
    final before = _turnedTo;
    final turn = _turnedTo = Object();
    // A sign-out in the moment before the engine has the call leaves it its phone
    if (emergency) {
      slot.placingEmergency++;
      _updateSystemsInCall();
    }
    try {
      // An emergency call never waits for a socket that dropped: the person
      // is told at once (#2311)
      final engineCallId = await slot.engine.dial(target, microphoneOptional: emergency, waitForSocket: !emergency);
      // From here on it is one of the engine's calls
      _starting.remove(placing);
      final key = _callKey(slot.system.id, engineCallId);
      // The call the person answered or resumed while this one was being placed:
      // they talk there. An emergency call comes first all the same
      final talking = emergency ? null : _allLiveCalls().where((c) => c.key == _turnedTo).firstOrNull;
      final placed = slot.engine.state.callById(engineCallId);
      var left = const <String>[];
      if (emergency || (placed?.isLive ?? false)) {
        left = _putOthersAside(slot, except: talking);
        if (talking != null) _putAside(_LiveCallRef(slot: slot, snapshot: placed!, key: key));
      }
      if (emergency || identical(_turnedTo, turn)) _turnTo(key);
      final meta = _callMeta.putIfAbsent(key, () => _CallMeta(systemId: slot.system.id, engineCallId: engineCallId));
      meta
        ..emergency = meta.emergency || emergency
        ..leftForIt = left
        ..extensionBeforeHelpLine = extension;
      if (emergency && !slot.answeredInvites.contains(engineCallId)) _doubtEmergency(slot, engineCallId);
      final resolved = _resolvedParties[(slot.system.id, EmergencyNumbers.normalize(target))];
      if (resolved != null) meta.displayParty = resolved;
      final own = emergency || extension;
      final String telecomId;
      if (existingTelecomCallId != null) {
        telecomId = existingTelecomCallId;
        _bindTelecomId(key, telecomId);
        meta
          ..telecomReported = true
          ..goesOnToldToPhone = own;
        if (resolved != null) {
          unawaited(_safeUpdateTelecomCall(telecomId, resolved));
        }
      } else {
        telecomId = _ensureTelecomId(key);
        final asAddress = own && refusesEmergencyNumbers;
        try {
          await _telecom.startOutgoingCall(
            tc.OutgoingCallRequest(
              callId: telecomId,
              // An emergency number, or an extension with the digits of a help
              // line, which Android may count as one where the phone is
              // (#2692, #3162): with the server after it, it is no number
              handle: asAddress
                  ? '${EmergencyNumbers.serverKey(target) ?? target}@${slot.system.address.uri.host}'
                  : target,
              // An emergency call through the phone system is a SIP call
              // for the phone's call system: as tel: Android lets only the
              // default dialer place it (P158d (2))
              handleType: emergency || asAddress ? tc.TelecomHandleType.generic : tc.TelecomHandleType.phoneNumber,
              displayName: resolved?.name ?? target,
              hasVideo: false,
              serverId: slot.system.id,
              // Refused all the same, it stays a full call (#3162)
              goesOnWhenRefused: own && refusesEmergencyNumbers,
            ),
          );
          meta
            ..telecomReported = true
            ..goesOnToldToPhone = own;
        } on Object {
          // Telecom unavailable on desktop/test hosts; SIP call still runs.
        }
      }
      // The server may have said while it was placed that it is an emergency call
      _markServerEmergencies(slot);
      if (emergency) _openPhoneMicrophone();
      final latestSnap = slot.lastSnapshots[engineCallId];
      if ((latestSnap != null && latestSnap.isEnded) || !_callMeta.containsKey(key)) {
        _keyToTelecom.remove(key);
        _telecomToKey.remove(telecomId);
        _clearPendingTelecomEcho(telecomId);
        if (meta.telecomReported && !meta.endedFromTelecom) {
          await _safeEndTelecom(telecomId, _mapTelecomEndReason(latestSnap?.endReason, false));
        }
        return engineCallId;
      }
      if (refusesEmergencyNumbers && !meta.goesOnToldToPhone) _readUntilKnown(slot, key, meta);
      unawaited(_lookupAndRefreshParty(slot, key, target));
      return engineCallId;
    } on Object catch (error) {
      if (identical(_turnedTo, turn)) _turnedTo = before;
      // Every failure to place a call ends here, emergency calls' notice
      // included: none escapes the call path (#2311)
      final code = error is ce.CallEngineException ? error.code : ce.CallEngineErrorCode.network;
      if (existingTelecomCallId != null) {
        await _safeEndTelecom(existingTelecomCallId, tc.TelecomEndReason.failed);
      }
      if (emergencyCall) return null;
      if (code == ce.CallEngineErrorCode.microphoneDenied || code == ce.CallEngineErrorCode.microphoneUnavailable) {
        _microphoneAllowed = false;
        _emitNotice(const CallNotice(kind: CallNoticeKind.microphoneDenied));
      } else {
        _emitRegistrationError(code);
      }
      return null;
    } finally {
      _starting.remove(placing);
      if (emergency) {
        slot.placingEmergency--;
        _updateSystemsInCall();
      }
    }
  }

  /// Takes a live call currently on another of the user's devices ("Take it here").
  Future<void> takeElsewhereCall(ElsewhereCall call) async {
    if (_disposed) return;
    if (!await _ensureMicrophonePermission()) return;
    final slot = _slots[call.systemId];
    if (slot == null || slot.deviceId == null) {
      _emitNotice(CallNotice(kind: CallNoticeKind.takeFailed, deviceName: call.deviceName));
      return;
    }
    if (_asksFirst(null) && !await _goesOnBesideEmergency(null)) return;
    _armExpectedTake(call.id, systemId: call.systemId, asked: true);
    _recomputeElsewhere();
    try {
      await slot.connection.api.takeMyCall(
        id: call.id,
        body: api.TakeMyCallBody(deviceId: slot.deviceId!),
      );
    } on Object {
      _clearExpectedTake(call.id);
      _recomputeElsewhere();
      _emitNotice(CallNotice(kind: CallNoticeKind.takeFailed, deviceName: call.deviceName));
    }
  }

  /// [notify]: the refusal is said here; false when the caller says it
  /// itself, after it asked the server whether the call may go out anyway.
  Future<bool> _ensureMicrophonePermission({bool notify = true}) async {
    var status = await _permissions.microphoneStatus();
    if (status == PermissionState.notDetermined) {
      final prompt = onRequestPermission;
      if (prompt != null) {
        final proceed = await prompt(CallPermissionKind.microphone);
        if (!proceed) {
          _microphoneAllowed = false;
          if (notify) _emitNotice(const CallNotice(kind: CallNoticeKind.microphoneDenied));
          return false;
        }
      }
      status = await _permissions.requestMicrophone();
    }
    _microphoneAllowed = status == PermissionState.granted;
    if (!_microphoneAllowed) {
      if (notify) _emitNotice(const CallNotice(kind: CallNoticeKind.microphoneDenied));
      return false;
    }
    return true;
  }

  /// The emergency number [target] is for this person at this device, as
  /// the server reads it (`POST /api/emergency/check`: the outside lines of
  /// their department, the country of the device's site), or null: no
  /// phone system, no answer within [emergencyCheckWait], an error, or not
  /// one. Asked only before a call would be refused for the microphone
  /// (#1916, as the web caller does under P84a (3)).
  Future<String?> _askServerEmergency(String target, _SystemSlot? slot) async {
    final s = slot ?? _activeSlot();
    if (s == null) return null;
    final answer = await _askServer(target, s);
    return answer != null && answer.emergency ? answer.number : null;
  }

  /// What the server of [slot] reads [target] as; null without an answer
  /// within [emergencyCheckWait].
  Future<api.EmergencyCheck?> _askServer(String target, _SystemSlot slot) async {
    try {
      return await slot.connection.api
          .checkEmergencyNumber(
            body: api.CheckEmergencyNumberBody(number: target, deviceId: slot.deviceId),
          )
          .timeout(emergencyCheckWait);
    } on Object {
      return null;
    }
  }

  // ---- Engine state listener & Telecom sync --------------------------------

  void _onEngineState(_SystemSlot slot, ce.CallEngineState state) {
    if (_disposed) return;

    // Handle permanent registration errors (sign-out, disabled, limit, etc.).
    final prevReg = slot.lastRegistration;
    slot.lastRegistration = state.registration;
    if (prevReg != state.registration) {
      _registrationChanges.add(null);
      diagnostics.registration(_slots.keys.toList().indexOf(slot.system.id) + 1, state.registration, state.error);
    }
    if (state.registration == ce.RegistrationState.failed && prevReg != ce.RegistrationState.failed && !slot.parted) {
      if (state.error == ce.CallEngineErrorCode.signedOut && slot.connection.appSessionId != null) {
        slot.retryOnResume = true;
        unawaited(_confirmAppSessionSignedOut(slot));
      } else {
        // A person without an extension may get one later: resuming the app
        // asks again, and says "no extension" only once (#1614)
        final noExtension = state.error == ce.CallEngineErrorCode.noExtension;
        // Said once: the tries after it are the app's own
        if (state.error != slot.errorShown) _emitRegistrationError(state.error);
        slot.errorShown = state.error;
        if (noExtension) {
          slot.retryOnResume = true;
          // The calling device went with the extension: push moves to the
          // account's notices (#1614)
          slot.noExtension = true;
          slot.deviceId = null;
          slot.sipPassword = null;
          if (!_appDevices.isClosed) {
            _appDevices.add(AppDevice(systemId: slot.system.id, deviceId: '', sipPassword: ''));
          }
        }
        if (state.error == ce.CallEngineErrorCode.replaced) {
          slot.retryOnResume = true;
          _watchNetworkForReplaced();
        }
        if (state.error == ce.CallEngineErrorCode.signedOut) {
          unawaited(onSignedOut?.call(slot.system.id, slot.connection.appSessionId));
        }
      }
    }
    if (state.registration == ce.RegistrationState.registered && prevReg != ce.RegistrationState.registered) {
      slot.retryOnResume = false;
      slot.errorShown = null;
      unawaited(_refreshSlotOwnState(slot.system.id));
      _askTakesAgain(slot.system.id);
      unawaited(_endRingsThatAreOver(slot));
    }

    if (!slot.parted) _watchPhone(slot, state);

    for (final snap in state.calls) {
      _processCallSnapshot(slot, snap);
    }

    _syncRingbackTone();
    _syncTicker();
    _rebuildAndEmit();
  }

  StreamSubscription<ce.NetworkStatus>? _networkWatch;

  /// Tells each connection of a change of the network. Begun before an engine
  /// listens, so that what the engine asks for then goes over a new one (#3336).
  void _watchNetworkForConnections() {
    _networkWatch ??= _connectivity.changes.listen((next) {
      if (!next.connected) return;
      for (final slot in _slots.values) {
        slot.connection.networkChanged();
      }
    });
  }

  StreamSubscription<ce.NetworkStatus>? _replacedWatch;

  /// A phone another copy of the app took tries once more on each new network, as it does when the app
  /// comes to the front. It never does so by the clock: two copies would take it from each other.
  void _watchNetworkForReplaced() {
    if (_disposed || _replacedWatch != null) return;
    var last = _connectivity.current;
    _replacedWatch = _connectivity.changes.listen((next) {
      final moved = next.movedFrom(last);
      last = next;
      if (!moved) return;
      for (final slot in _slots.values) {
        final state = slot.engine.state;
        // A slot kept for an emergency call after its sign-out goes with that call
        if (!slot.parted &&
            state.registration == ce.RegistrationState.failed &&
            state.error == ce.CallEngineErrorCode.replaced) {
          unawaited(slot.engine.start());
        }
      }
    });
  }

  Future<void> _confirmAppSessionSignedOut(_SystemSlot slot) async {
    try {
      final recovered = await slot.connection.refreshAppSession();
      if (_disposed || !identical(_slots[slot.system.id], slot)) return;
      if (recovered) {
        slot.retryOnResume = false;
        unawaited(slot.engine.start());
        return;
      }
    } on Object {
      // Non-revoking failure (403 address_not_allowed, 429, 5xx, network, or
      // AppLockRequiredException): keep the install key and stored tokens intact.
      if (!_disposed &&
          identical(_slots[slot.system.id], slot) &&
          slot.engine.state.registration == ce.RegistrationState.failed) {
        slot.retryOnResume = true;
      }
      return;
    }
    slot.retryOnResume = false;
    if (slot.engine.state.registration != ce.RegistrationState.failed) {
      unawaited(slot.engine.stop());
    }
    _emitRegistrationError(ce.CallEngineErrorCode.signedOut);
    await onSignedOut?.call(slot.system.id, slot.connection.appSessionId);
  }

  void _processCallSnapshot(_SystemSlot slot, ce.CallSnapshot snap) {
    final key = _callKey(slot.system.id, snap.id);
    final prev = slot.lastSnapshots[snap.id];
    slot.lastSnapshots[snap.id] = snap;
    if (prev == null || prev.state != snap.state) {
      diagnostics.callState(_callKey(slot.system.id, snap.id), snap);
    }
    if (snap.statistics != null && snap.statistics != prev?.statistics) {
      diagnostics.statistics(_callKey(slot.system.id, snap.id), snap.statistics!);
    }

    final meta = _callMeta.putIfAbsent(key, () => _CallMeta(systemId: slot.system.id, engineCallId: snap.id));

    // Track remote identity changes (e.g. P-Asserted-Identity update).
    if (prev == null || prev.remote != snap.remote) {
      final num = snap.remote.number;
      final resolved = _resolvedParties[(slot.system.id, EmergencyNumbers.normalize(num))];
      if (resolved != null) {
        meta.displayParty = resolved;
      } else {
        meta.displayParty = CallParty(
          name: snap.remote.displayName.isNotEmpty ? snap.remote.displayName : num,
          number: num,
        );
        if (num.isNotEmpty) {
          unawaited(_lookupAndRefreshParty(slot, key, num));
        }
      }
      final telecomId = _keyToTelecom[key];
      if (telecomId != null && meta.telecomReported && !snap.isEnded) {
        unawaited(_safeUpdateTelecomCall(telecomId, meta.displayParty!));
      }
    }

    // 1. Newly arrived incoming call.
    if (prev == null && snap.direction == ce.CallDirection.incoming && snap.state == ce.CallState.ringingIn) {
      // Whether a door rings, whose camera shows before the answer.
      unawaited(_refreshSlotOwnState(slot.system.id));
      _handleIncomingSnapshot(slot, snap, key, meta);
    }

    // 2. Outgoing ringing / early media -> tell Telecom connecting.
    if (snap.direction == ce.CallDirection.outgoing &&
        (snap.state == ce.CallState.ringingOut || snap.state == ce.CallState.earlyMedia) &&
        !meta.telecomConnectingReported) {
      meta.telecomConnectingReported = true;
      final telecomId = _keyToTelecom[key];
      if (telecomId != null) {
        unawaited(_safeReportConnecting(telecomId));
      }
      // Whether it is an emergency call, when no event of it said so yet: the
      // phone ends any other call that rings for two minutes (#3167)
      if (refusesEmergencyNumbers && !meta.goesOnToldToPhone && !_serverCallKnown(slot, snap)) {
        unawaited(_refreshSlotOwnState(slot.system.id));
      }
    }

    // 3. Answered transition -> tell Telecom connected, apply default route, start quality tracker.
    if (snap.state == ce.CallState.answered && !meta.everAnswered) {
      meta.everAnswered = true;
      meta.answeredAt = snap.answeredAt ?? _clock().toUtc();
      meta.qualityTracker = CallQualityTracker(startedAt: meta.answeredAt!);
      final telecomId = _keyToTelecom[key];
      if (telecomId != null) {
        unawaited(_safeReportConnected(telecomId));
      }
      unawaited(_applyDefaultAudioRouteIfNeeded());
      unawaited(_refreshSlotOwnState(slot.system.id));
    }

    // 4. Local hold timing + quality baseline reset on hold/resume.
    if (snap.state == ce.CallState.heldByMe && prev?.state != ce.CallState.heldByMe) {
      meta.heldSince = _clock();
      meta.qualityTracker?.resetBaseline();
    } else if (snap.state != ce.CallState.heldByMe && prev?.state == ce.CallState.heldByMe) {
      final telecomId = _keyToTelecom[key];
      if (_comingBack.remove(key) && !snap.isEnded && telecomId != null) {
        unawaited(_safeSetTelecomHeld(telecomId, false));
      }
      meta.heldSince = null;
      meta.qualityTracker?.resetBaseline();
    }

    // 5. Reconnecting timing + recovery count.
    if (snap.state == ce.CallState.reconnecting && prev?.state != ce.CallState.reconnecting) {
      meta.reconnectingSince = _clock();
      meta.qualityTracker?.recordRecovery();
    } else if (snap.state != ce.CallState.reconnecting && prev?.state == ce.CallState.reconnecting) {
      meta.reconnectingSince = null;
      meta.qualityTracker?.resetBaseline();
    }

    // 6. Statistics -> E-model quality score (skip while held).
    if (snap.state == ce.CallState.answered &&
        snap.statistics != null &&
        snap.statistics != prev?.statistics &&
        meta.qualityTracker != null) {
      meta.qualityTracker!.addReading(snap.statistics!);
    }

    // 7. Call ended transition.
    if (snap.isEnded && (prev == null || !prev.isEnded)) {
      _handleEndedSnapshot(slot, snap, key, meta);
    }
  }

  void _handleIncomingSnapshot(_SystemSlot slot, ce.CallSnapshot snap, String key, _CallMeta meta) {
    // The system's phone went (a sign-out after its last call, #1834) while its engine still ends:
    // nothing rings on it
    if (!identical(_slots[slot.system.id], slot)) {
      unawaited(slot.engine.decline(snap.id, statusCode: 480, reasonPhrase: 'Temporarily Unavailable'));
      return;
    }
    // Signed out, it stays up for its emergency call alone, and for the service calling back
    if (slot.parted) {
      meta.callBack = true;
      unawaited(_ringsBackSignedOut(slot, snap, key, meta));
      return;
    }
    _ringIncoming(slot, snap, key, meta);
  }

  /// Rings for a new call of a system that is signed out, unless the server says
  /// that it is an ordinary one. Without an answer it may be a call back: servers
  /// ring no other call on a phone in an emergency call.
  Future<void> _ringsBackSignedOut(_SystemSlot slot, ce.CallSnapshot snap, String key, _CallMeta meta) async {
    try {
      final calls = await slot.connection.api.listMyLiveCalls(limit: 20).timeout(signedOutLook);
      _noteListed(slot, calls.items);
    } on Object {
      // The session may be over there already
    }
    if (_disposed || slot.engine.state.callById(snap.id)?.state != ce.CallState.ringingIn) return;
    if (meta.listed && !meta.maybeCallBack) {
      meta.callBack = false;
      await slot.engine.decline(snap.id, statusCode: 480, reasonPhrase: 'Temporarily Unavailable');
      _updateSystemsInCall();
      return;
    }
    _ringIncoming(slot, snap, key, meta);
  }

  /// How long a call on a signed-out system waits for the server's word.
  static const signedOutLook = Duration(seconds: 2);

  void _ringIncoming(_SystemSlot slot, ce.CallSnapshot snap, String key, _CallMeta meta) {
    // Auto-answer exact X-NeoPBX-Take call (from Take it here or push wake).
    final takeId = snap.takeCallId;
    final pendingTake = takeId == null ? null : _expectedTakes[takeId];
    if (pendingTake != null && pendingTake.systemId == slot.system.id) {
      final provisionalId = pendingTake.provisionalTelecomId;
      _clearExpectedTake(takeId!);
      meta.takenHere = true;
      if (provisionalId != null) {
        _bindTelecomId(key, provisionalId);
        meta.telecomReported = true;
      } else {
        final telecomId = _ensureTelecomId(key);
        meta.telecomReported = true;
        final party = meta.displayParty;
        unawaited(
          _safeReportIncoming(
            tc.IncomingCallRequest(
              callId: telecomId,
              handle: snap.remote.number,
              displayName: party?.name ?? snap.remote.displayName,
              hasVideo: false,
              serverId: slot.system.id,
            ),
          ).then((_) => _sendCallerPicture(slot.system.id, telecomId, snap.remote.number)),
        );
      }
      _clearMovedCall();
      unawaited(_answerEngineCall(slot, snap.id, key, asked: pendingTake.asked, onPhone: provisionalId != null));
      return;
    }

    // The same call may ring here by SIP while the phone shows it from a push
    // (the app registered between the wake and the server's decision): it is
    // one call on the phone's call screen.
    final pushCall = _pushCallFor(slot.system.id, snap.remote.number, callId: snap.serverCallId);
    if (pushCall != null) {
      _pushCalls.remove(pushCall.provisionalTelecomId);
      pushCall.cancelTimer();
      _bindTelecomId(key, pushCall.provisionalTelecomId);
      meta.telecomReported = true;
      if (pushCall.answerRequested) {
        unawaited(_answerEngineCall(slot, snap.id, key, onPhone: true));
      }
      return;
    }

    // Respect callWaiting setting: if disabled and already on a live call, reply 486 Busy Here
    // (NOT 603 Decline, so the user's other devices keep ringing). Beside an
    // emergency call it may be the service calling back.
    final hasOtherLiveCall = _allLiveCalls().any((c) => c.key != key);
    if (!_settings.callWaiting && hasOtherLiveCall && !emergencyUp) {
      meta.rejectedCallWaiting = true;
      unawaited(slot.engine.decline(snap.id, statusCode: 486, reasonPhrase: 'Busy Here'));
      return;
    }

    // Normal incoming call: report to CallKit / Android ConnectionService.
    final telecomId = _ensureTelecomId(key);
    final party = meta.displayParty;
    meta.telecomReported = true;
    if (_settings.vibration) {
      unawaited(onVibrate?.call());
    }
    unawaited(
      _safeReportIncoming(
        tc.IncomingCallRequest(
          callId: telecomId,
          handle: snap.remote.number.isNotEmpty ? snap.remote.number : 'Unknown',
          displayName: (party?.name.isNotEmpty ?? false) ? party!.name : snap.remote.number,
          hasVideo: false,
          serverId: slot.system.id,
        ),
      ).then((_) => _sendCallerPicture(slot.system.id, telecomId, snap.remote.number)),
    );
  }

  void _handleEndedSnapshot(_SystemSlot slot, ce.CallSnapshot snap, String key, _CallMeta meta) {
    slot.answeredInvites.remove(snap.id);
    final wasIncomingUnanswered = snap.direction == ce.CallDirection.incoming && !meta.everAnswered;
    final reason = snap.endReason;
    if (key == _turnedTo) {
      _backToDials(slot);
      if (!meta.everAnswered && !meta.emergency) _backToConversation(meta.leftForIt);
    }

    // The phone's call system may have held an emergency call for this one
    for (final c in _allLiveCalls()) {
      final telecomId = _keyToTelecom[c.key];
      if (telecomId != null && _staysUp(c.key) && c.snapshot.state != ce.CallState.heldByMe) {
        unawaited(_safeSetTelecomHeld(telecomId, false));
      }
    }

    // The person hung up: "Still trying" is no longer so
    if (slot.doubtedCall == snap.id && reason == ce.CallEndReason.localHangup) _emergencyIsOut(slot);

    // An emergency call whose phone system could not be reached before it
    // was answered, as when a server does not come back from a restart:
    // the person must use another phone (#2324)
    if (meta.emergency &&
        !meta.everAnswered &&
        snap.direction == ce.CallDirection.outgoing &&
        reason == ce.CallEndReason.lostNetwork) {
      // It replaces the "may not have gone out" notice
      slot.emergencyRestartTimer?.cancel();
      slot.emergencyRestartTimer = null;
      slot.emergencyRestartTold = false;
      _emitNotice(CallNotice(kind: CallNoticeKind.emergencyNotPlaced, number: snap.remote.number));
    }

    // The far side was busy or ended the call: say so with a tone in the
    // call's own audio, then report the end to Telecom.
    final endTone = _endToneFor(snap, meta);
    if (endTone != null) unawaited(_playEndTone(endTone));

    // Report end to Telecom.
    _inFlightEngineHold.remove(key);
    final telecomId = _keyToTelecom.remove(key);
    if (telecomId != null) {
      _telecomToKey.remove(telecomId);
      _clearPendingTelecomEcho(telecomId);
      if (meta.telecomReported && !meta.endedFromTelecom) {
        final telecomReason = _mapTelecomEndReason(reason, wasIncomingUnanswered);
        if (endTone != null && endToneHold > Duration.zero) {
          unawaited(Future<void>.delayed(endToneHold, () => _safeEndTelecom(telecomId, telecomReason)));
        } else {
          unawaited(_safeEndTelecom(telecomId, telecomReason));
        }
      }
    }

    // Handle call moved to another device: show "Now on <device>" screen.
    if (meta.movingToDeviceName != null) {
      final targetName = meta.movingToDeviceName!;
      final serverCallId = meta.movingServerCallId;
      _movedCall = _MovedCallState(
        systemId: slot.system.id,
        serverCallId: serverCallId,
        party: meta.displayParty ?? _partyFromSnapshot(snap),
        deviceName: targetName,
        elapsed: meta.answeredAt == null ? Duration.zero : _clock().toUtc().difference(meta.answeredAt!),
        outgoing: snap.direction == ce.CallDirection.outgoing,
      );
      _movedClearTimer?.cancel();
      _movedClearTimer = Timer(const Duration(seconds: 60), () {
        _movedCall = null;
        _rebuildAndEmit();
      });
    } else if (wasIncomingUnanswered &&
        !meta.rejectedCallWaiting &&
        (reason == ce.CallEndReason.remoteHangup || reason == ce.CallEndReason.noAnswer)) {
      // Missed call: notify app (never for answeredElsewhere or local decline).
      final party = meta.displayParty ?? _partyFromSnapshot(snap);
      unawaited(onMissedCall?.call(slot.system.id, party));
    }

    // Submit call quality summary to server (POST /api/webcaller/quality) if answered.
    if (meta.everAnswered && meta.qualityTracker != null && slot.deviceId != null) {
      final summary = meta.qualityTracker!.buildSummary(
        deviceId: slot.deviceId!,
        direction: snap.direction,
        endedAt: snap.endedAt ?? _clock().toUtc(),
      );
      if (summary != null) {
        unawaited(_submitQualitySummary(slot, summary));
      }
    }

    if (_allLiveCalls().length <= 1) {
      _consulting = false;
    }

    _callMeta.remove(key)?.emergencyRead?.cancel();
    _turns.remove(key);
    _joinedKeys.remove(key);
    unawaited(_refreshSlotOwnState(slot.system.id));
  }

  Future<void> _submitQualitySummary(_SystemSlot slot, api.CallQualityReport report) async {
    // Per docs/call-quality.md: retry up to 3 times (2s apart) on 404 while
    // the call journal finishes writing the ended leg.
    for (var attempt = 0; attempt < 4; attempt++) {
      if (_disposed) return;
      try {
        await slot.connection.api.reportCallQuality(body: report);
        return;
      } on ApiException catch (e) {
        if (e.status != 404 || attempt == 3) return;
      } on Object {
        return;
      }
      if (qualityRetryDelay > Duration.zero) {
        await Future<void>.delayed(qualityRetryDelay);
      }
    }
  }

  // ---- Telecom events -> CallEngine ----------------------------------------

  void _onTelecomEvent(tc.TelecomEvent event) {
    if (_disposed) return;
    switch (event) {
      case tc.CallAnsweredEvent(:final callId):
        final ref = _lookupByTelecomId(callId);
        if (ref != null) {
          unawaited(_answerEngineCall(ref.slot, ref.engineCallId, ref.key, onPhone: true));
        } else {
          _onPushCallAnswered(callId);
        }
      case tc.CallEndedEvent(:final callId, :final reason):
        _forgetPushCall(callId);
        final ref = _lookupByTelecomId(callId);
        // Hung up in the car or on the watch before the call went out; refused
        // by the phone's call system, it goes out all the same
        if (ref == null && reason != tc.TelecomEndReason.failed) {
          _emergencyWaits.where((w) => w.telecomId == callId).forEach((w) => w.hangUp(byPhone: true));
        }
        // The phone's call system refused to list an emergency call (Android
        // lets only the dialer place one): the call goes on without it, never
        // hung up for that (P158d (2)). Nor is one to an extension with the
        // digits of a help line (#2692)
        final refused = ref == null || reason != tc.TelecomEndReason.failed ? null : _callMeta[ref.key];
        if (ref != null && refused != null && (refused.emergency || refused.extensionBeforeHelpLine)) {
          refused.telecomReported = false;
          _keyToTelecom.remove(ref.key);
          _telecomToKey.remove(callId);
          return;
        }
        if (ref != null) {
          final meta = _callMeta[ref.key];
          if (meta != null) meta.endedFromTelecom = true;
          final snap = ref.slot.lastSnapshots[ref.engineCallId];
          if (snap != null && snap.state == ce.CallState.ringingIn) {
            unawaited(ref.slot.engine.decline(ref.engineCallId));
          } else {
            unawaited(ref.slot.engine.hangup(ref.engineCallId));
          }
        }
      case tc.CallHeldEvent(:final callId, :final held):
        if (_consumePendingTelecomHold(callId, held)) return;
        final ref = _lookupByTelecomId(callId);
        if (ref != null) {
          unawaited(_reconcileEngineHold(ref, held: held, revertTelecomIdOnFailure: callId));
        }
      case tc.CallMutedEvent(:final callId, :final muted):
        if (_consumePendingTelecomMute(callId, muted)) return;
        final ref = _lookupByTelecomId(callId);
        if (ref != null) _applyPhoneMute(ref.key, muted: muted);
      case tc.CallDtmfEvent(:final callId, :final digits):
        final ref = _lookupByTelecomId(callId);
        if (ref != null && digits.isNotEmpty) {
          unawaited(ref.slot.engine.sendDtmf(ref.engineCallId, digits).catchError(_noticeKeyUnconfirmed));
        }
      case tc.CallsSwappedEvent(:final activeCallId, :final heldCallId):
        if (_pendingTelecomSwaps > 0) {
          _pendingTelecomSwaps--;
          return;
        }
        final toHold = _lookupByTelecomId(heldCallId);
        final toResume = _lookupByTelecomId(activeCallId);
        if (toHold != null) {
          unawaited(_reconcileEngineHold(toHold, held: true, forAnotherCall: true));
        }
        if (toResume != null) {
          unawaited(_reconcileEngineHold(toResume, held: false));
        }
      case tc.CallsGroupedEvent():
        if (_pendingTelecomGroups > 0) {
          _pendingTelecomGroups--;
          return;
        }
        _joinEngineOnly();
      case tc.OutgoingCallStartedEvent(:final callId, :final handle):
        final (target, system) = _fromCallList(handle);
        // The phone put the others on hold for this one, or does so now
        _startingOnPhone++;
        _allLiveCalls().where((c) => _inFlightEngineHold[c.key] ?? false).forEach(_putAside);
        unawaited(_startCall(target, existingTelecomCallId: callId, on: system).whenComplete(() => _startingOnPhone--));
      case tc.AudioRoutesChangedEvent():
      case tc.AudioSessionStateEvent():
      case tc.ProximityChangedEvent():
      case tc.PushTokensChangedEvent():
      case tc.PushWakeReceivedEvent():
        break;
    }
  }

  /// What a handle from the phone's call list calls: a number without the host
  /// after it, which the app gives some numbers there (_placeCallOnSlot), also
  /// of a phone system that is gone, and the signed-in one with that host.
  (String, _SystemSlot?) _fromCallList(String handle) {
    final at = handle.lastIndexOf('@');
    if (at <= 0 || !_dialable.hasMatch(handle.substring(0, at))) return (handle, null);
    final host = handle.substring(at + 1).toLowerCase();
    final named = _slots.values.where((s) => !s.parted && s.system.address.uri.host.toLowerCase() == host).firstOrNull;
    return (handle.substring(0, at), named);
  }

  static final RegExp _dialable = RegExp(r'^[0-9*#+]+$');

  /// [asked]: the person said already that they take it beside an emergency
  /// call. [onPhone]: they answered on the phone's own call screen, where it
  /// no longer rings: it is answered once the emergency call is over, and goes
  /// on to the mailbox or the other devices when they stay in that one.
  Future<void> _answerEngineCall(
    _SystemSlot slot,
    String engineCallId,
    String key, {
    bool asked = false,
    bool onPhone = false,
  }) async {
    if (!asked && _asksFirst(key)) {
      final answer = await _askBesideEmergency(key);
      if (answer == _Beside.stay && onPhone) return _sendOnBesideEmergency(slot, engineCallId, key);
      if (answer != _Beside.take && answer != _Beside.emergencyOver) return;
    }
    final answer = Object();
    _answering.add(answer);
    try {
      await _answerOnEngine(slot, engineCallId, key);
    } finally {
      _answering.remove(answer);
    }
  }

  /// The person stays in the emergency call: the call goes on as unavailable
  /// here, unless it may be the emergency service calling back. That one rings
  /// on, and so does one the server has not said it of yet.
  Future<void> _sendOnBesideEmergency(_SystemSlot slot, String engineCallId, String key) async {
    if (!(_callMeta[key]?.listed ?? false)) await _refreshSlotOwnState(slot.system.id);
    final meta = _callMeta[key];
    if (meta == null || !meta.listed || meta.maybeCallBack || meta.callBack) return;
    if (slot.engine.state.callById(engineCallId)?.state != ce.CallState.ringingIn) return;
    await slot.engine.decline(engineCallId, statusCode: 480, reasonPhrase: 'Temporarily Unavailable');
  }

  Future<void> _answerOnEngine(_SystemSlot slot, String engineCallId, String key) async {
    _turnTo(key);
    if (!await _ensureMicrophonePermission()) {
      unawaited(slot.engine.decline(engineCallId, statusCode: 480, reasonPhrase: 'Temporarily Unavailable'));
      return;
    }
    if (_turnedTo == key && slot.engine.state.callById(engineCallId)?.state == ce.CallState.ringingIn) {
      _putOthersAside(slot);
    }
    try {
      await slot.engine.answer(engineCallId);
      // The person turned to a call of another phone system meanwhile: they talk there
      final talking = _allLiveCalls().where((c) => c.key == _turnedTo).firstOrNull;
      final call = _allLiveCalls().where((c) => c.key == key).firstOrNull;
      if (call != null && talking != null && !identical(talking.slot, slot)) {
        _putOthersAside(talking.slot);
      }
    } on ce.CallEngineException catch (e) {
      if (e.code == ce.CallEngineErrorCode.microphoneDenied || e.code == ce.CallEngineErrorCode.microphoneUnavailable) {
        _microphoneAllowed = false;
        _emitNotice(const CallNotice(kind: CallNoticeKind.microphoneDenied));
      }
      _noticeIfNotSent(e);
    }
  }

  /// An answer, hold or resume that could not reach the server: the call
  /// shows what it was before, and the person is told (#2324).
  void _noticeIfNotSent(Object e) {
    if (e is ce.CallEngineException && e.code == ce.CallEngineErrorCode.network) {
      _emitNotice(const CallNotice(kind: CallNoticeKind.actionNotSent));
    }
  }

  // The other end may have taken the key before the socket closed.
  void _noticeKeyUnconfirmed(Object e) {
    if (e is ce.SipTransactionException || e is ce.CallEngineException && e.code == ce.CallEngineErrorCode.network) {
      _emitNotice(const CallNotice(kind: CallNoticeKind.keyUnconfirmed));
    }
  }

  // ---- CallActions (UI buttons -> CallEngine + Telecom + Server API) -------

  @override
  void answer() {
    final target = _primaryIncoming() ?? _primaryCall();
    if (target == null) return;
    unawaited(_answerEngineCall(target.slot, target.snapshot.id, target.key));
  }

  @override
  void decline() {
    final incoming = _primaryIncoming();
    if (incoming == null) return;
    unawaited(incoming.slot.engine.decline(incoming.snapshot.id));
  }

  @override
  void sendToVoicemail() {
    final incoming = _primaryIncoming();
    if (incoming == null) return;
    unawaited(_sendIncomingToVoicemail(incoming));
  }

  Future<void> _sendIncomingToVoicemail(_LiveCallRef incoming) async {
    // Prefer the person's own-call voicemail route (POST /api/me/calls/{id}/voicemail),
    // which needs no supervision permission and refuses shared ring-group/queue calls
    // without taking them away from other ringing agents.
    try {
      final ownId = await _resolveRingingOwnCallId(incoming.slot, incoming.snapshot);
      if (ownId != null) {
        await incoming.slot.connection.api.sendMyCallToVoicemail(id: ownId);
        return;
      }
    } on Object {
      // Fall through to legacy divert / SIP 603 Decline fallback.
    }
    try {
      final live = await incoming.slot.connection.api.liveCalls();
      final matched = _matchLiveCallId(live.items, incoming.snapshot, incoming.slot.deviceId ?? '');
      final ext = incoming.slot.system.extension;
      if (matched != null && ext.isNotEmpty) {
        await incoming.slot.connection.api.divertCall(
          id: matched,
          body: api.DivertCallBody(number: '*98$ext'),
        );
        return;
      }
    } on Object {
      // Fall back to 603 Decline which routes to the extension's busy/voicemail rule.
    }
    await incoming.slot.engine.decline(incoming.snapshot.id);
  }

  @override
  void reply(String message) {
    final incoming = _primaryIncoming();
    if (incoming == null) return;
    final trimmed = message.trim();
    if (trimmed.isEmpty) return;
    final meta = _callMeta[incoming.key];
    final party = meta?.displayParty ?? _partyFromSnapshot(incoming.snapshot);
    unawaited(_replyAndDecline(incoming, party, trimmed));
  }

  Future<void> _replyAndDecline(_LiveCallRef incoming, CallParty party, String text) async {
    try {
      final ownId = await _resolveRingingOwnCallId(incoming.slot, incoming.snapshot);
      if (ownId != null) {
        await incoming.slot.connection.api.replyMyCall(
          id: ownId,
          body: api.ReplyMyCallBody(body: text),
        );
        return;
      }
    } on Object {
      // Fall back to local reply callback and SIP decline when server reply is unavailable.
    }
    try {
      await onReplyMessage?.call(incoming.slot.system.id, party, text);
    } on Object {
      // Still decline even if message delivery fails.
    }
    await incoming.slot.engine.decline(incoming.snapshot.id);
  }

  @override
  void hangUp() {
    if (_emergencyWaits.isNotEmpty && _allLiveCalls().isEmpty) {
      // Nothing goes out any more
      for (final wait in _emergencyWaits) {
        wait.hangUp();
      }
      return;
    }
    if (_movedCall != null && _allLiveCalls().isEmpty) {
      _clearMovedCall();
      _rebuildAndEmit();
      return;
    }
    final active = _primaryCall();
    if (active == null) return;
    // Hang up ALWAYS works, even while reconnecting.
    unawaited(active.slot.engine.hangup(active.snapshot.id));
  }

  @override
  void setMuted(bool muted) {
    final active = _primaryCall();
    if (active == null) return;
    unawaited(active.slot.engine.setMuted(muted: muted, callId: _mutesAlone(active) ? active.snapshot.id : null));
    final telecomId = _keyToTelecom[active.key];
    if (telecomId != null) {
      unawaited(_safeSetTelecomMuted(telecomId, muted));
    }
  }

  /// Whether mute counts for the call of [ref] alone: beside an emergency call
  /// it must not take the microphone from that one. Else it stays as the
  /// person goes from call to call.
  bool _mutesAlone(_LiveCallRef ref) => _allLiveCalls().any((c) => identical(c.slot, ref.slot) && _staysUp(c.key));

  /// Mute from outside the app: the phone's own call screen, a headset or a
  /// car. While another call is up it counts for that one and never for the
  /// emergency call. Alone, that one is muted and unmuted as any call.
  void _applyPhoneMute(String key, {required bool muted}) {
    final ref = _allLiveCalls().where((c) => c.key == key).firstOrNull;
    if (ref == null) return;
    final snap = ref.snapshot;
    if (!emergencyUp || !_allLiveCalls().any((c) => c.key != ref.key)) {
      if (snap.muted != muted) {
        unawaited(ref.slot.engine.setMuted(muted: muted, callId: _mutesAlone(ref) ? ref.snapshot.id : null));
      }
      return;
    }
    // With another call up it never touches the emergency call, muted or not
    if (_staysUp(ref.key)) return muted ? _openPhoneMicrophone() : null;
    // Android has one mute for all calls, and it is lifted again below: each
    // press of the headset's key comes as a mute
    final now = muted && snap.muted && defaultTargetPlatform == TargetPlatform.android ? false : muted;
    // Android says it of every call: one that rings or waits on hold must not
    // begin muted later
    final talks = snap.isEstablished && snap.state != ce.CallState.heldByMe;
    if (snap.muted != now && (talks || !now)) {
      unawaited(ref.slot.engine.setMuted(muted: now, callId: _mutesAlone(ref) ? ref.snapshot.id : null));
    }
    if (!muted) return;
    // What the phone shows of the call, in its notification
    final telecomId = _keyToTelecom[ref.key];
    if (telecomId != null && !now) unawaited(_safeSetTelecomMuted(telecomId, false));
    _openPhoneMicrophone();
  }

  /// Takes back a mute of the phone itself, which silences an emergency call
  /// whichever call it was meant for. What the person muted in the app stays.
  void _openPhoneMicrophone() {
    for (final call in _allLiveCalls().where((c) => _staysUp(c.key))) {
      final telecomId = _keyToTelecom[call.key];
      if (telecomId != null) unawaited(_safeSetTelecomMuted(telecomId, call.snapshot.muted));
    }
  }

  @override
  void setHeld(bool held) {
    final active = _primaryCall();
    if (active == null) return;
    unawaited(_applySetHeld(active, held));
  }

  Future<void> _applySetHeld(_LiveCallRef active, bool held) async {
    if (!held && _asksFirst(active.key) && !await _goesOnBesideEmergency(active.key)) return;
    final telecomId = _keyToTelecom[active.key];
    _inFlightEngineHold[active.key] = held;
    try {
      if (held) {
        await active.slot.engine.hold(active.snapshot.id);
      } else {
        _turnTo(active.key);
        await active.slot.engine.resume(active.snapshot.id);
      }
      if (telecomId != null) {
        await _safeSetTelecomHeld(telecomId, held);
      }
    } on Object catch (e) {
      // Engine reverted hold/resume; keep Telecom aligned with engine state.
      _noticeIfNotSent(e);
    } finally {
      if (_inFlightEngineHold[active.key] == held) {
        _inFlightEngineHold.remove(active.key);
      }
    }
  }

  /// Calls the phone's own call screen, a car or a watch is starting now.
  int _startingOnPhone = 0;

  /// Calls being placed that no engine has yet, and answers under way.
  final _starting = <Object>{};
  final _answering = <Object>{};

  /// Calls that go on by themselves, by their keys: the phone's call system
  /// may still have them on hold.
  final _comingBack = <String>{};

  /// Whether the call [callId] on [slot], left for another one, may go on by
  /// itself now that [after] is over (null: a call that no engine got). Only
  /// when the person is in no other call of any phone system, starts none and
  /// answers none, and did not turn to another one since: nobody on hold may
  /// come to hear what they say to somebody else. In doubt it stays on hold,
  /// and the person presses Resume.
  bool _mayComeBack(_SystemSlot slot, String callId, {String? after}) {
    final over = after == null ? null : _callKey(slot.system.id, after);
    final last = over == null ? _turnedTo is! String : _turnedTo == over;
    final key = _callKey(slot.system.id, callId);
    if (!last || !_inNoOtherCall(key, over: over, placing: over == null ? 1 : 0)) return false;
    _turnTo(key);
    return true;
  }

  bool _inNoOtherCall(String key, {String? over, int placing = 0}) {
    if (_starting.length > placing || _answering.isNotEmpty) return false;
    // Answered on the phone's call screen or taken from another device, not here yet
    if (_expectedTakes.isNotEmpty || _pushCalls.values.any((c) => c.answerRequested)) return false;
    final live = _allLiveCalls();
    // Of several that ring out and were left, the one left last goes on; the others wait on hold
    final dial = live.any((c) => c.key == key && _ringsOut(c.snapshot));
    bool leftBefore(_LiveCallRef c) => dial && _ringsOut(c.snapshot) && _turns.indexOf(key) > _turns.indexOf(c.key);
    final alone = live.every(
      (c) =>
          c.key == key ||
          c.key == over ||
          !_staysUp(c.key) &&
              (c.snapshot.state == ce.CallState.ringingIn ||
                  c.snapshot.state == ce.CallState.heldByMe ||
                  leftBefore(c)),
    );
    if (alone) _comingBack.add(key);
    return alone;
  }

  static bool _ringsOut(ce.CallSnapshot snap) => switch (snap.state) {
    ce.CallState.dialing || ce.CallState.ringingOut || ce.CallState.earlyMedia => true,
    _ => false,
  };

  /// Whether the person is in another call than [key], or starts one on the
  /// phone's call screen; one that only rings or is on hold is none.
  bool _inAnotherCall(String key) =>
      _startingOnPhone > 0 ||
      _allLiveCalls().any(
        (c) => c.key != key && c.snapshot.state != ce.CallState.ringingIn && c.snapshot.state != ce.CallState.heldByMe,
      );

  /// Whether [key] is an emergency call: it is put aside for no other.
  bool _staysUp(String key) => _callMeta[key]?.emergency ?? false;

  /// Puts the calls of the other phone systems aside for one answered on
  /// [slot], or a call placed there; the engine does so with those of its own.
  /// Another emergency call is left as it is, and so is [except]. Returns the
  /// conversations among them, by their keys.
  List<String> _putOthersAside(_SystemSlot slot, {_LiveCallRef? except}) {
    final talking = <String>[];
    for (final c in _allLiveCalls()) {
      if (identical(c.slot, slot) || c.key == except?.key || _staysUp(c.key)) continue;
      if (c.snapshot.state case ce.CallState.answered || ce.CallState.heldByRemote) talking.add(c.key);
      _putAside(c);
    }
    return talking;
  }

  /// Nobody took the call the person placed on another phone system: the
  /// conversation they left for it ([left]) goes on, as in the engine with one of its own.
  void _backToConversation(List<String> left) {
    final call = _allLiveCalls().where((c) => left.contains(c.key)).firstOrNull;
    if (call == null || !_inNoOtherCall(call.key)) return;
    _turnTo(call.key, byItself: true);
    unawaited(call.slot.engine.resume(call.snapshot.id).catchError((Object _) {}));
  }

  /// The call the person turned to last is over: a dial of another phone
  /// system they left for it goes on, as the engine does with those of its own.
  void _backToDials(_SystemSlot slot) {
    for (final c in _allLiveCalls()) {
      if (!_ringsOut(c.snapshot) || identical(c.slot, slot) || !_inNoOtherCall(c.key)) continue;
      _turnTo(c.key, byItself: true);
      unawaited(c.slot.engine.resume(c.snapshot.id).catchError((Object _) {}));
    }
  }

  void _putAside(_LiveCallRef c) =>
      unawaited(c.slot.engine.hold(c.snapshot.id, forAnotherCall: true).catchError((Object _) {}));

  Future<void> _reconcileEngineHold(
    ({_SystemSlot slot, String engineCallId, String key}) ref, {
    required bool held,
    String? revertTelecomIdOnFailure,
    bool forAnotherCall = false,
  }) async {
    // The phone's call system holds one call for another, before it says that
    // the other is answered; an emergency call goes on all the same
    if (held && _staysUp(ref.key) && _allLiveCalls().any((c) => c.key != ref.key)) return;
    if (!held && _asksFirst(ref.key) && !await _goesOnBesideEmergency(ref.key)) {
      final telecomId = _keyToTelecom[ref.key];
      if (telecomId != null) await _safeSetTelecomHeld(telecomId, true);
      return;
    }
    final inFlight = _inFlightEngineHold[ref.key];
    if (inFlight == held) return;
    final snap = ref.slot.lastSnapshots[ref.engineCallId];
    if (inFlight == null && snap != null && (snap.state == ce.CallState.heldByMe) == held) {
      return;
    }
    _inFlightEngineHold[ref.key] = held;
    try {
      if (held) {
        await ref.slot.engine.hold(ref.engineCallId, forAnotherCall: forAnotherCall || _inAnotherCall(ref.key));
      } else {
        _turnTo(ref.key);
        _putOthersAside(ref.slot);
        await ref.slot.engine.resume(ref.engineCallId);
      }
    } on Object catch (e) {
      _noticeIfNotSent(e);
      if (revertTelecomIdOnFailure != null) {
        await _safeSetTelecomHeld(revertTelecomIdOnFailure, !held);
      }
    } finally {
      if (_inFlightEngineHold[ref.key] == held) {
        _inFlightEngineHold.remove(ref.key);
      }
    }
  }

  @override
  void sendTone(String key) {
    final active = _primaryCall();
    if (active == null || key.isEmpty) return;
    // The person hears the key as on the phone's own dialer (Android, when
    // the phone's dial pad tones are on).
    unawaited(_telecom.playDtmf(key).catchError((Object _) {}));
    unawaited(active.slot.engine.sendDtmf(active.snapshot.id, key).catchError(_noticeKeyUnconfirmed));
  }

  @override
  void setRecording(bool recording) {
    final active = _primaryCall();
    if (active == null) return;
    if (!(active.slot.features?.record ?? false)) return;
    unawaited(_toggleRecording(active, recording));
  }

  Future<void> _toggleRecording(_LiveCallRef active, bool recording) async {
    final meta = _callMeta[active.key];
    if (meta == null) return;
    try {
      final serverCallId = await _resolveServerCallId(active.slot, active.snapshot);
      if (serverCallId == null) {
        _emitNotice(const CallNotice(kind: CallNoticeKind.recordingRefused));
        return;
      }
      final state = await active.slot.connection.api.controlCallRecording(
        id: serverCallId,
        body: api.ControlCallRecordingBody(action: recording ? 'start' : 'stop'),
      );
      meta.recording = state.recording || state.announcing;
      meta.recordingSince = meta.recording ? (meta.recordingSince ?? _clock()) : null;
      _syncTicker();
      _rebuildAndEmit();
    } on ApiException catch (e) {
      _setInlineNotice(e.message);
      _emitNotice(CallNotice(kind: CallNoticeKind.recordingRefused, detail: e.message));
    } on Object {
      _emitNotice(const CallNotice(kind: CallNoticeKind.recordingRefused));
    }
  }

  @override
  void setVideo(bool video) {
    // Video calling between users is not yet implemented (#396); videoAllowed stays false.
  }

  @override
  void setNoiseSuppression(bool on) {
    final active = _primaryCall();
    if (active != null) {
      unawaited(active.slot.engine.setNoiseSuppression(enabled: on));
    } else {
      for (final slot in _slots.values) {
        unawaited(slot.engine.setNoiseSuppression(enabled: on));
      }
    }
  }

  @override
  void setAudioRoute(String route) {
    unawaited(_selectAudioRoute(route));
  }

  Future<void> _selectAudioRoute(String routeIdOrName) async {
    // Match by native telecom route id first, then by display name / enum name.
    final routes = _audioBridge.telecomRoutes;
    final byId = routes.where((r) => r.id == routeIdOrName).firstOrNull;
    final target =
        byId ??
        routes
            .where((r) => r.name.toLowerCase() == routeIdOrName.toLowerCase() || r.type.name == routeIdOrName)
            .firstOrNull;

    if (target != null) {
      if (target.type == tc.TelecomAudioRouteType.bluetooth) {
        if (!await _ensureBluetoothPermission()) return;
      }
      await _audioBridge.setTelecomRouteById(target.id);
      return;
    }

    // Fallback: match by logical AudioRoute name.
    final logical = ce.AudioRoute.values.where((r) => r.name == routeIdOrName.toLowerCase()).firstOrNull;
    if (logical != null) {
      if (logical == ce.AudioRoute.bluetooth) {
        if (!await _ensureBluetoothPermission()) return;
      }
      final active = _primaryCall();
      if (active != null) {
        await active.slot.engine.setAudioRoute(logical);
      } else {
        await _audioBridge.setRoute(logical);
      }
    }
  }

  Future<bool> _ensureBluetoothPermission() async {
    try {
      var status = await _permissions.bluetoothStatus();
      if (status == PermissionState.granted) return true;
      if (status == PermissionState.notDetermined) {
        final prompt = onRequestPermission;
        if (prompt != null) {
          final ok = await prompt(CallPermissionKind.bluetooth);
          if (!ok) return false;
        }
        status = await _permissions.requestBluetooth();
      }
      return status == PermissionState.granted;
    } on Object {
      return false;
    }
  }

  @override
  void transfer(String target, {required bool askFirst}) {
    final active = _primaryCall();
    final trimmed = target.trim();
    if (active == null || trimmed.isEmpty) return;
    if (!askFirst) {
      unawaited(_blindTransfer(active, trimmed));
      return;
    }
    unawaited(_startAttendedTransfer(active, trimmed));
  }

  Future<void> _startAttendedTransfer(_LiveCallRef active, String target) async {
    target = await _transferTarget(target, active.slot);
    _consulting = true;
    _rebuildAndEmit();
    final placed = await _placeCallOnSlot(active.slot, target);
    if (placed == null && _allLiveCalls().length <= 1) {
      _consulting = false;
      _rebuildAndEmit();
    }
  }

  Future<void> _blindTransfer(_LiveCallRef active, String target) async {
    target = await _transferTarget(target, active.slot);
    try {
      await active.slot.engine.blindTransfer(active.snapshot.id, target);
      _emitNotice(CallNotice(kind: CallNoticeKind.transferSent, targetName: target));
    } on Object {
      // Leave call up if transfer fails.
    }
  }

  @override
  void completeTransfer() {
    final pair = _twoCallPair();
    if (pair == null) return;
    unawaited(_runAttendedTransfer(pair.active, pair.held));
  }

  Future<void> _runAttendedTransfer(_LiveCallRef consult, _LiveCallRef original) async {
    if (consult.slot.system.id != original.slot.system.id) return;
    final slot = consult.slot;
    try {
      if (slot.features?.transfer ?? false) {
        final live = await slot.connection.api.liveCalls();
        final deviceId = slot.deviceId ?? '';
        final originalServerId = _matchLiveCallId(live.items, original.snapshot, deviceId);
        final consultServerId = _matchLiveCallId(live.items, consult.snapshot, deviceId);
        if (originalServerId != null && consultServerId != null && originalServerId != consultServerId) {
          await slot.connection.api.transferCall(
            id: originalServerId,
            body: api.TransferCallBody(callId: consultServerId),
          );
          _consulting = false;
          _emitNotice(const CallNotice(kind: CallNoticeKind.transferDone));
          _rebuildAndEmit();
          return;
        }
      }
      await slot.engine.attendedTransfer(original.snapshot.id, consult.snapshot.id);
      _consulting = false;
      _emitNotice(const CallNotice(kind: CallNoticeKind.transferDone));
      _rebuildAndEmit();
    } on Object {
      // Leave calls intact on failure.
    }
  }

  @override
  void addPerson(String target, {String name = '', bool quiet = false}) {
    final active = _primaryCall();
    if (active == null || target.trim().isEmpty) return;
    if (quiet) {
      unawaited(_addOnServer(active, target.trim(), name));
      return;
    }
    _consulting = false;
    unawaited(_transferTarget(target.trim(), active.slot).then((t) => _placeCallOnSlot(active.slot, t)));
  }

  /// The calls the phone system rings somebody for ([_addOnServer]), by the
  /// server's id: who.
  final _addingOnServer = <String, String>{};

  /// Has the phone system ring [target] for the call itself
  /// (`POST /api/calls/{id}/add`): that rings a colleague in do not disturb
  /// when the emergency service may be on the call; a call from here would
  /// not.
  Future<void> _addOnServer(_LiveCallRef call, String target, String name) async {
    final slot = call.slot;
    final id = _ownServerCall(slot, call.snapshot)?.id ?? await _resolveServerCallId(slot, call.snapshot);
    if (id == null) {
      _emitNotice(CallNotice(kind: CallNoticeKind.addFailed, targetName: name));
      return;
    }
    _addingOnServer[id] = name;
    try {
      await slot.connection.api.addToCall(
        id: id,
        body: api.AddToCallBody(number: target),
      );
      _joinedKeys.add(call.key);
      _emitNotice(CallNotice(kind: CallNoticeKind.addRinging, targetName: name));
    } on Object catch (e) {
      _addingOnServer.remove(id);
      final detail = e is ApiException && e.message.isNotEmpty ? e.message : null;
      _emitNotice(CallNotice(kind: CallNoticeKind.addFailed, targetName: name, detail: detail));
    }
  }

  /// Says why somebody the phone system rang did not join.
  void _followAdd(LiveMessage message) {
    final call = message.member('call');
    final name = _addingOnServer[call?['id']];
    if (call == null || name == null) return;
    final adding = call['adding'];
    if (adding is Map<String, Object?> && adding['state'] == 'ringing') return;
    _addingOnServer.remove(call['id']);
    if (adding is! Map<String, Object?>) return;
    _emitNotice(
      CallNotice(
        kind: switch (adding['reason']) {
          'no_answer' => CallNoticeKind.addNoAnswer,
          'busy' => CallNoticeKind.addBusy,
          'declined' => CallNoticeKind.addDeclined,
          _ => CallNoticeKind.addFailed,
        },
        targetName: name,
      ),
    );
  }

  /// What a transfer or an added person goes to: the phone system's own
  /// call is moved, so the target is the phone system's, never the phone's
  /// dialer, and an emergency number is the bare number (P158d (4)).
  Future<String> _transferTarget(String target, _SystemSlot slot) async =>
      await _matchEmergency(target, slot: slot) ?? target;

  @override
  void moveTo(String deviceId) {
    final active = _primaryCall();
    if (active == null || deviceId.isEmpty) return;
    unawaited(_moveCall(active, deviceId));
  }

  Future<void> _moveCall(_LiveCallRef active, String targetId) async {
    final slot = active.slot;
    final meta = _callMeta[active.key];
    if (meta == null) return;

    final isMobile = targetId == 'mobile';
    final deviceLabel = isMobile
        ? mobileName
        : (slot.devices.where((d) => d.id == targetId).firstOrNull?.name ?? targetId);

    try {
      final serverCallId = await _resolveServerCallId(slot, active.snapshot);
      if (serverCallId == null) {
        _emitNotice(CallNotice(kind: CallNoticeKind.moveFailed, deviceName: deviceLabel));
        return;
      }
      meta.movingToDeviceName = deviceLabel;
      meta.movingServerCallId = serverCallId;
      _emitNotice(CallNotice(kind: CallNoticeKind.moveRinging, deviceName: deviceLabel));
      await slot.connection.api.moveMyCall(
        id: serverCallId,
        body: isMobile ? const api.MoveMyCallBody(to: 'mobile') : api.MoveMyCallBody(deviceId: targetId),
      );
    } on ApiException catch (e) {
      meta.movingToDeviceName = null;
      meta.movingServerCallId = null;
      _setInlineNotice(e.message);
      _emitNotice(CallNotice(kind: CallNoticeKind.moveFailed, deviceName: deviceLabel, detail: e.message));
    } on Object {
      meta.movingToDeviceName = null;
      meta.movingServerCallId = null;
      _emitNotice(CallNotice(kind: CallNoticeKind.moveFailed, deviceName: deviceLabel));
    }
  }

  @override
  void moveBack() {
    final moved = _movedCall;
    if (moved == null) return;
    unawaited(_moveBackToThisPhone(moved));
  }

  Future<void> _moveBackToThisPhone(_MovedCallState moved) async {
    final slot = _slots[moved.systemId];
    if (slot == null || slot.deviceId == null) return;
    var serverCallId = moved.serverCallId;
    if (serverCallId == null) {
      await _refreshSlotOwnState(slot.system.id);
      serverCallId = slot.ownCalls.where((c) => c.state == 'talking' && c.movable).firstOrNull?.id;
    }
    if (serverCallId == null) {
      _emitNotice(CallNotice(kind: CallNoticeKind.takeFailed, deviceName: moved.deviceName));
      return;
    }
    if (_asksFirst(null) && !await _goesOnBesideEmergency(null)) return;
    _armExpectedTake(serverCallId, systemId: moved.systemId, asked: true);
    try {
      await slot.connection.api.takeMyCall(
        id: serverCallId,
        body: api.TakeMyCallBody(deviceId: slot.deviceId!),
      );
    } on Object {
      _clearExpectedTake(serverCallId);
      _emitNotice(CallNotice(kind: CallNoticeKind.takeFailed, deviceName: moved.deviceName));
    }
  }

  @override
  void unmuteOther() {
    final both = _twoCallPair();
    if (both == null) return;
    unawaited(both.held.slot.engine.setMuted(muted: false, callId: both.held.snapshot.id));
    final telecomId = _keyToTelecom[both.held.key];
    if (telecomId != null) unawaited(_safeSetTelecomMuted(telecomId, false));
  }

  @override
  void swap() => unawaited(_swap());

  Future<void> _swap() async {
    final both = _twoCallPair();
    if (both == null) return;
    if (_staysUp(both.active.key)) {
      // The emergency call is not left: the other one joins it here, or goes back on hold
      final talks = both.held.snapshot.state != ce.CallState.heldByMe;
      return _applySetHeld(both.held, talks);
    }
    final pair = _swapEngineOnly();
    if (pair == null) return;
    final activeTid = _keyToTelecom[pair.active.key];
    final heldTid = _keyToTelecom[pair.held.key];
    if (activeTid != null && heldTid != null) {
      unawaited(_safeSwapTelecom(activeTid, heldTid));
    }
  }

  ({_LiveCallRef active, _LiveCallRef held})? _swapEngineOnly() {
    final pair = _twoCallPair();
    if (pair == null) return null;
    _turnTo(pair.held.key);
    if (pair.active.slot.system.id == pair.held.slot.system.id) {
      unawaited(pair.active.slot.engine.swap());
    } else {
      unawaited(pair.active.slot.engine.hold(pair.active.snapshot.id, forAnotherCall: true));
      unawaited(pair.held.slot.engine.resume(pair.held.snapshot.id));
    }
    return pair;
  }

  @override
  void join() {
    final pair = _joinEngineOnly();
    if (pair == null) return;
    final activeTid = _keyToTelecom[pair.active.key];
    final heldTid = _keyToTelecom[pair.held.key];
    if (activeTid != null && heldTid != null) {
      unawaited(_safeGroupTelecom(heldTid, activeTid));
    }
  }

  ({_LiveCallRef active, _LiveCallRef held})? _joinEngineOnly() {
    final pair = _twoCallPair();
    if (pair == null || pair.active.slot.system.id != pair.held.slot.system.id) return null;
    if (!(pair.active.slot.features?.merge ?? false)) return null;
    _consulting = false;
    final systemId = pair.active.slot.system.id;
    unawaited(
      pair.active.slot.engine.mergeCalls(pair.held.snapshot.id, pair.active.snapshot.id).then((_) {
        _joinedKeys.addAll([pair.active.key, pair.held.key]);
        return _refreshConference(systemId);
      }, onError: (Object _) {}),
    );
    return pair;
  }

  @override
  void takeAsFax() {
    final primary = _primaryCall();
    // One request per call: a second press while the first runs does nothing.
    if (primary == null || !_takingAsFax.add(primary.key)) return;
    unawaited(_takeAsFax(primary).whenComplete(() => _takingAsFax.remove(primary.key)));
  }

  /// The calls whose "Take as fax" request runs.
  final _takingAsFax = <String>{};

  Future<void> _takeAsFax(_LiveCallRef call) async {
    final slot = call.slot;
    final id = _ownServerCall(slot, call.snapshot)?.id ?? await _resolveServerCallId(slot, call.snapshot);
    if (id == null) {
      _emitNotice(const CallNotice(kind: CallNoticeKind.faxTakeFailed));
      return;
    }
    try {
      await slot.connection.api.takeCallAsFax(id: id);
      _emitNotice(const CallNotice(kind: CallNoticeKind.faxTaken));
    } on ApiException catch (e) {
      _emitNotice(CallNotice(kind: CallNoticeKind.faxTakeFailed, detail: e.message.isEmpty ? null : e.message));
    } on Object {
      _emitNotice(const CallNotice(kind: CallNoticeKind.faxTakeFailed));
    }
  }

  /// The door of the person's call, with what this phone did to it.
  CallDoor? _doorOf(api.OwnCall? own) {
    final door = own?.door;
    if (own == null || door == null) return null;
    return CallDoor(
      callId: own.id,
      name: door.name,
      canOpen: door.canOpen,
      camera: door.camera,
      state: _doorCall == own.id ? _doorState : CallDoorState.shut,
    );
  }

  String? _doorCall;
  CallDoorState _doorState = CallDoorState.shut;

  void _setDoor(String callId, CallDoorState state) {
    _doorCall = callId;
    _doorState = state;
    _rebuildAndEmit();
  }

  @override
  void openDoor() {
    final primary = _primaryCall();
    if (primary == null) return;
    final door = _doorOf(_ownServerCall(primary.slot, primary.snapshot));
    if (door == null || !door.canOpen || door.state != CallDoorState.shut) return;
    unawaited(_openDoor(primary.slot, door.callId));
  }

  Future<void> _openDoor(_SystemSlot slot, String callId) async {
    _setDoor(callId, CallDoorState.opening);
    try {
      await slot.connection.api.openCallDoor(id: callId);
    } on ApiException catch (e) {
      _setDoor(callId, CallDoorState.shut);
      _emitNotice(CallNotice(kind: CallNoticeKind.doorNotOpened, detail: e.message.isEmpty ? null : e.message));
      return;
    } on Object {
      _setDoor(callId, CallDoorState.shut);
      _emitNotice(const CallNotice(kind: CallNoticeKind.doorNotOpened));
      return;
    }
    _setDoor(callId, CallDoorState.opened);
    // The server takes the next opening three seconds later.
    Timer(const Duration(milliseconds: 3200), () {
      if (!_disposed && _doorCall == callId) _setDoor(callId, CallDoorState.shut);
    });
  }

  @override
  Future<Uint8List?> doorPicture(String callId) async {
    for (final slot in _slots.values) {
      if (!slot.ownCalls.any((c) => c.id == callId)) continue;
      try {
        final answer = await slot.connection.api.getCallDoorPicture(id: callId);
        return answer.ok ? answer.body : null;
      } on Object {
        return null;
      }
    }
    return null;
  }

  /// The person's own call on the server that is [snap] on this device, from
  /// the last `GET /api/me/calls`; null when it cannot be told.
  /// The person's call this phone placed as [snap], by the Call-ID of the
  /// INVITE, which the server gives as `sip_call_id` (#761).
  api.OwnCall? _ownCallBySipCallId(_SystemSlot slot, ce.CallSnapshot snap) =>
      slot.ownCalls.where((c) => c.sipCallId != null && c.sipCallId == snap.id).firstOrNull;

  api.OwnCall? _ownServerCall(_SystemSlot slot, ce.CallSnapshot snap) {
    final known = snap.serverCallId;
    final named = known == null ? null : slot.ownCalls.where((c) => c.id == known).firstOrNull;
    if (named != null) return named;
    final bySip = _ownCallBySipCallId(slot, snap);
    if (bySip != null) return bySip;
    final mine = slot.deviceId;
    if (mine == null) return null;
    final here = slot.ownCalls.where((c) => c.deviceId == mine && c.state != 'ended').toList();
    if (here.isEmpty) return null;
    final norm = EmergencyNumbers.normalize(snap.remote.number);
    final byRemote = here.where((c) => EmergencyNumbers.normalize(c.remote.number) == norm).toList();
    if (byRemote.length == 1) return byRemote.single;
    return here.length == 1 ? here.single : null;
  }

  /// The line, queue or group a call came in on, or the extension the person
  /// had before when a call to that one rings here; null for a call to their
  /// own extension.
  String? _lineOf(api.OwnCall? own) {
    final called = own?.called;
    if (called == null) return null;
    final name = called.name.isNotEmpty ? called.name : called.number;
    return name.isEmpty ? null : name;
  }

  /// The fax of a call that became one, with its box's name once known.
  CallFax? _faxOf(_SystemSlot slot, api.OwnCall? own) {
    final fax = own?.fax;
    if (own == null || own.kind != 'fax' || fax == null) return null;
    if (!slot.faxBoxesAsked) {
      slot.faxBoxesAsked = true;
      unawaited(() async {
        try {
          final boxes = await slot.connection.api.listFaxBoxes(mine: 'true', limit: 200);
          slot.faxBoxNames = {for (final b in boxes.items) b.id: b.name};
          _rebuildAndEmit();
        } on Object {
          // The screen says "Fax" without the box's name.
        }
      }());
    }
    return CallFax(
      incoming: fax.direction != 'out',
      boxId: fax.boxId,
      boxName: slot.faxBoxNames[fax.boxId] ?? '',
      stage: fax.stage,
      page: fax.page,
      pagesDone: fax.pagesDone,
      pageCount: fax.pageCount,
    );
  }

  @override
  void holdAndAnswer() {
    final waiting = _waitingIncoming();
    if (waiting == null) return;
    // If the waiting call is on a different system than the active call, hold
    // the active call explicitly first; always notify Telecom that the previous
    // active call is now held.
    final active = _primaryCall();
    // Beside an emergency call the other one is only answered, once the person said so
    if (active != null && active.key != waiting.key && !_staysUp(active.key)) {
      if (active.slot.system.id != waiting.slot.system.id) {
        unawaited(active.slot.engine.hold(active.snapshot.id, forAnotherCall: true));
      }
      final activeTid = _keyToTelecom[active.key];
      if (activeTid != null) {
        unawaited(_safeSetTelecomHeld(activeTid, true));
      }
    }
    unawaited(_answerEngineCall(waiting.slot, waiting.snapshot.id, waiting.key));
  }

  @override
  void openMicrophoneSettings() {
    final cb = onOpenMicrophoneSettings;
    if (cb != null) {
      unawaited(cb());
    } else {
      unawaited(_permissions.openAppSettings());
    }
    _retryMissingMicrophone();
  }

  /// How often a call without its microphone tries it again after the
  /// person went to turn it on, and for how long.
  static const micRetryEvery = Duration(seconds: 2);
  static const micRetryFor = Duration(minutes: 2);
  Timer? _micRetry;

  /// Tries the microphone again for every call that runs without one, until
  /// each has it or [micRetryFor] has passed. Started by the person's own
  /// action, so a prompt the system shows answers that action.
  void _retryMissingMicrophone() {
    _micRetry?.cancel();
    final until = DateTime.now().add(micRetryFor);
    Future<void> tick() async {
      var missing = false;
      for (final slot in _slots.values) {
        for (final snap in slot.lastSnapshots.values) {
          if (!snap.isLive || !snap.microphoneMissing) continue;
          missing = true;
          try {
            await slot.engine.retryMicrophone(snap.id);
          } on Object {
            // Tried again on the next tick.
          }
        }
      }
      if (!missing || DateTime.now().isAfter(until)) {
        _micRetry?.cancel();
        _micRetry = null;
      }
    }

    unawaited(tick());
    _micRetry = Timer.periodic(micRetryEvery, (_) => unawaited(tick()));
  }

  // ---- Server call matching & merge delegate -------------------------------

  /// Reads who is in the joined call of [systemId] now: everyone but this
  /// phone, so the call screen names them all, and one name again when
  /// someone left.
  Future<void> _refreshConference(String systemId) async {
    final slot = _slots[systemId];
    if (slot == null || _disposed) return;
    final joined = [
      for (final c in _allLiveCalls())
        if (c.slot.system.id == systemId && _joinedKeys.contains(c.key)) c,
    ];
    if (joined.isEmpty) {
      if (_conferenceNames.remove(systemId) != null) _rebuildAndEmit();
      return;
    }
    final List<api.LiveCall> items;
    try {
      items = (await slot.connection.api.liveCalls()).items;
    } on Object {
      return;
    }
    if (_disposed) return;
    final deviceId = slot.deviceId ?? '';
    List<String>? names;
    for (final call in joined) {
      final id = _matchLiveCallId(items, call.snapshot, deviceId);
      final live = items.where((c) => c.id == id).firstOrNull;
      if (live == null) continue;
      final found = conferenceNames(live, deviceId);
      if (found.isNotEmpty && (names == null || found.length > names.length)) names = found;
    }
    final before = _conferenceNames[systemId];
    if (names == null) {
      _conferenceNames.remove(systemId);
    } else {
      _conferenceNames[systemId] = names;
    }
    if (before?.join('\n') != names?.join('\n')) _rebuildAndEmit();
  }

  Future<void> _mergeCallsOnServer(
    _SystemSlot slot,
    ce.CallSnapshot first,
    ce.CallSnapshot second,
    String deviceId,
  ) async {
    final live = await slot.connection.api.liveCalls();
    final firstId = _matchLiveCallId(live.items, first, deviceId);
    final secondId = _matchLiveCallId(live.items, second, deviceId);
    if (firstId == null || secondId == null || firstId == secondId) {
      throw const ce.CallEngineException(ce.CallEngineErrorCode.server, 'Could not find both live calls to merge');
    }
    await slot.connection.api.mergeCalls(
      id: firstId,
      body: api.MergeCallsBody(callId: secondId),
    );
  }

  Future<String?> _resolveRingingOwnCallId(_SystemSlot slot, ce.CallSnapshot snap) async {
    await _refreshSlotOwnState(slot.system.id);
    final myDeviceId = slot.deviceId;
    final ringing = slot.ownCalls.where((c) {
      if (c.deviceId.isNotEmpty || c.emergency) return false;
      return c.state == 'ringing' || (c.state == 'routing' && c.ringingDeviceIds.isNotEmpty);
    }).toList();
    if (ringing.isEmpty) return null;
    final known = snap.serverCallId;
    if (known != null && ringing.any((c) => c.id == known)) return known;
    if (myDeviceId != null && myDeviceId.isNotEmpty) {
      final onMyDevice = ringing.where((c) => c.ringingDeviceIds.contains(myDeviceId)).toList();
      if (onMyDevice.length == 1) return onMyDevice.first.id;
    }
    if (ringing.length == 1) return ringing.first.id;
    final norm = EmergencyNumbers.normalize(snap.remote.number);
    return ringing.where((c) => EmergencyNumbers.normalize(c.remote.number) == norm).firstOrNull?.id;
  }

  Future<String?> _resolveServerCallId(_SystemSlot slot, ce.CallSnapshot snap) async {
    await _refreshSlotOwnState(slot.system.id);
    // The INVITE named the call (X-NeoPBX-Call, #761): the call it named, as
    // long as the person's calls still hold it.
    final known = snap.serverCallId;
    if (known != null && slot.ownCalls.any((c) => c.id == known)) return known;
    // A call this phone made: the server knows the Call-ID of its INVITE.
    final bySip = _ownCallBySipCallId(slot, snap);
    if (bySip != null) return bySip.id;
    final myDeviceId = slot.deviceId;
    if (myDeviceId != null) {
      final onMe = slot.ownCalls.where((c) => c.deviceId == myDeviceId && c.state == 'talking').toList();
      if (onMe.length == 1) return onMe.first.id;
      final norm = EmergencyNumbers.normalize(snap.remote.number);
      final byRemote = onMe.where((c) => EmergencyNumbers.normalize(c.remote.number) == norm).firstOrNull;
      if (byRemote != null) return byRemote.id;
    }
    try {
      final live = await slot.connection.api.liveCalls();
      return _matchLiveCallId(live.items, snap, myDeviceId ?? '');
    } on Object {
      return null;
    }
  }

  String? _matchLiveCallId(List<api.LiveCall> items, ce.CallSnapshot snap, String deviceId) {
    ce.ServerLiveParty mapParty(api.LiveParty p) =>
        ce.ServerLiveParty(deviceId: p.deviceId, extension: p.extension, number: p.number);
    final records = [
      for (final c in items)
        ce.ServerLiveCall(
          id: c.id,
          state: c.state,
          from: mapParty(c.from),
          to: mapParty(c.to),
          answeredBy: c.answeredBy == null ? null : mapParty(c.answeredBy!),
          parties: [for (final p in c.parties) mapParty(p)],
        ),
    ];
    return ce.matchEngineCall(snap, records, deviceId);
  }

  // ---- Move live events ----------------------------------------------------

  void _handleMoveEvent(String systemId, LiveMessage message) {
    final move = message.member('move');
    if (move == null) return;
    final state = move['state'] as String? ?? '';
    final reason = move['reason'] as String? ?? '';
    final toDevice = move['to_device_id'];
    final deviceName = move['to_mobile'] == true
        ? mobileName
        : (_slots[systemId]?.devices.where((d) => d.id == toDevice).firstOrNull?.name ?? '');
    if (state == 'failed') {
      for (final meta in _callMeta.values) {
        if (meta.systemId == systemId) {
          meta.movingToDeviceName = null;
          meta.movingServerCallId = null;
        }
      }
      final kind = switch (reason) {
        'busy' => CallNoticeKind.moveBusy,
        'declined' => CallNoticeKind.moveDeclined,
        'no_answer' => CallNoticeKind.moveNoAnswer,
        'not_confirmed' => CallNoticeKind.moveNotConfirmed,
        'unavailable' => CallNoticeKind.moveUnavailable,
        _ => CallNoticeKind.moveFailed,
      };
      _emitNotice(CallNotice(kind: kind, deviceName: deviceName));
    }
    unawaited(_refreshSlotOwnState(systemId));
  }

  // ---- View state projection -----------------------------------------------

  void _rebuildAndEmit() {
    if (_disposed) return;
    unawaited(_reconcileLiveLeases());
    final next = _buildViewState();
    _currentView = next;
    if (!_viewChanges.isClosed) _viewChanges.add(next);
    _updateSystemsInCall();
    _endQuestion();
    _syncOwnRinging();
    checkIdle();
  }

  CallViewState? _buildViewState() {
    final live = _allLiveCalls();
    final emergencyWait = _emergencyWaits.lastOrNull?.shown(_clock(), emergencyRegistrationWait);
    if (live.isEmpty) {
      if (emergencyWait != null) {
        return CallViewState(
          party: CallParty(name: emergencyWait.number, number: emergencyWait.number),
          phase: CallPhase.outgoing,
          outgoing: true,
          emergencyWait: emergencyWait,
          emergency: true,
          asksBesideEmergency: _besideEmergency != null,
          videoAllowed: false,
          recordAllowed: false,
          moveAllowed: false,
        );
      }
      final moved = _movedCall;
      if (moved == null) return null;
      return CallViewState(
        party: moved.party,
        phase: CallPhase.moved,
        elapsed: moved.elapsed,
        movedTo: moved.deviceName,
        outgoing: moved.outgoing,
        videoAllowed: false,
        recordAllowed: false,
      );
    }

    final primary = _primaryCall() ?? live.first;
    final snap = primary.snapshot;
    final slot = primary.slot;
    final meta = _callMeta[primary.key];
    final now = _clock();

    // Determine secondary calls (held call and/or waiting incoming call).
    _LiveCallRef? waiting;
    _LiveCallRef? onHold;
    for (final other in live) {
      if (other.key == primary.key) continue;
      if (other.snapshot.state == ce.CallState.ringingIn) {
        waiting ??= other;
      } else {
        onHold ??= other;
      }
    }

    final phase = switch (snap.state) {
      ce.CallState.ringingIn => CallPhase.incoming,
      ce.CallState.dialing || ce.CallState.ringingOut || ce.CallState.earlyMedia => CallPhase.outgoing,
      ce.CallState.connecting || ce.CallState.answered || ce.CallState.heldByRemote => CallPhase.active,
      ce.CallState.heldByMe => CallPhase.held,
      ce.CallState.reconnecting => CallPhase.reconnecting,
      ce.CallState.ended => CallPhase.active,
    };

    final elapsed = meta?.answeredAt == null ? Duration.zero : _nonNegative(now.toUtc().difference(meta!.answeredAt!));
    final heldFor = meta?.heldSince == null ? Duration.zero : _nonNegative(now.difference(meta!.heldSince!));
    final reconnectingFor = meta?.reconnectingSince == null
        ? Duration.zero
        : _nonNegative(now.difference(meta!.reconnectingSince!));
    final recordingFor = (meta != null && meta.recording && meta.recordingSince != null)
        ? _nonNegative(now.difference(meta.recordingSince!))
        : Duration.zero;
    final onHoldMeta = onHold == null ? null : _callMeta[onHold.key];
    final otherTalks = onHold != null && onHold.snapshot.state != ce.CallState.heldByMe && _staysUp(primary.key);
    final onHoldFor = otherTalks
        ? (onHoldMeta?.answeredAt == null
              ? Duration.zero
              : _nonNegative(now.toUtc().difference(onHoldMeta!.answeredAt!)))
        : onHoldMeta?.heldSince == null
        ? Duration.zero
        : _nonNegative(now.difference(onHoldMeta!.heldSince!));

    final sample = meta?.qualityTracker?.latest;
    final quality = (sample != null && sample.level != QualityLevel.good) ? CallQuality.weak : CallQuality.good;

    final telecomRoutes = _audioBridge.telecomRoutes;
    final routeItems = [
      for (final r in telecomRoutes)
        CallAudioRouteItem(id: r.id, name: r.name, kind: _mapUiRouteKind(r.type), active: r.isCurrent),
    ];
    final routeLabels = [for (final r in telecomRoutes) r.name.isNotEmpty ? r.name : r.type.name];
    final activeRouteLabel = _audioBridge.currentTelecomRoute == null
        ? slot.engine.state.audioRoute.name
        : (_audioBridge.currentTelecomRoute!.name.isNotEmpty
              ? _audioBridge.currentTelecomRoute!.name
              : _audioBridge.currentTelecomRoute!.type.name);

    // Without the session the server does none of it for this call (#2598)
    final moveAllowed = !slot.parted && (slot.features?.move ?? false);
    final devices = moveAllowed ? _buildMoveDevices(slot) : const <CallDevice>[];

    final conference = _joinedKeys.contains(primary.key) ? _conferenceNames[slot.system.id] : null;
    final party = meta?.displayParty ?? _partyFromSnapshot(snap);
    final own = _ownServerCall(slot, snap);
    final fax = _faxOf(slot, own);
    // Take as fax only where it can work: an answered call of two with
    // someone from outside (another extension's device is no fax machine).
    final fromOutside = own != null && own.remote.extension.isEmpty && own.remote.trunkId.isNotEmpty;
    final takeFaxAllowed =
        !slot.parted &&
        fax == null &&
        fromOutside &&
        snap.state == ce.CallState.answered &&
        onHold == null &&
        waiting == null &&
        conference == null;
    return CallViewState(
      id: primary.key,
      fax: fax,
      door: _doorOf(own),
      takeFaxAllowed: takeFaxAllowed,
      mayBeCallBack: own?.mayBeCallback ?? false,
      party: conference != null && conference.length == 1 ? CallParty(name: conference.single) : party,
      others: conference != null && conference.length >= 2 ? conference : const [],
      phase: phase,
      line: _lineOf(own),
      elapsed: elapsed,
      heldFor: heldFor,
      reconnectingFor: reconnectingFor,
      muted: snap.muted,
      recording: meta?.recording ?? false,
      recordingFor: recordingFor,
      video: false,
      videoAllowed: false,
      // What the server can do at all: the call screen keeps the key in
      // place, dimmed, until the call is answered.
      recordAllowed: !slot.parted && (slot.features?.record ?? false),
      noiseSuppression: slot.engine.state.noiseSuppressionEnabled,
      quality: quality,
      qualityLevel: sample?.level,
      qualityReason: sample?.reason,
      remoteHeld: snap.remoteHold || snap.state == ce.CallState.heldByRemote,
      ringingOut: snap.state == ce.CallState.ringingOut || snap.state == ce.CallState.earlyMedia,
      joinAllowed: !slot.parted && (slot.features?.merge ?? false) && (onHold == null || identical(onHold.slot, slot)),
      transferAllowed: !slot.parted && snap.isEstablished,
      moveAllowed: moveAllowed,
      emergency: _staysUp(primary.key),
      asksBesideEmergency: _besideEmergency != null,
      otherTalks: otherTalks,
      otherMuted: otherTalks && onHold.snapshot.muted,
      onHoldCall: onHold == null ? null : (_callMeta[onHold.key]?.displayParty ?? _partyFromSnapshot(onHold.snapshot)),
      onHoldFor: onHoldFor,
      waiting: waiting == null ? null : (_callMeta[waiting.key]?.displayParty ?? _partyFromSnapshot(waiting.snapshot)),
      waitingLine: waiting == null ? null : _lineOf(_ownServerCall(waiting.slot, waiting.snapshot)),
      consulting: _consulting && onHold != null,
      outgoing: snap.direction == ce.CallDirection.outgoing,
      devices: devices,
      audioRoutes: routeLabels,
      audioRoute: activeRouteLabel,
      audioRouteItems: routeItems,
      notice: _inlineNotice,
      emergencyWait: emergencyWait,
      microphoneMissing: snap.microphoneMissing,
      microphoneChangedTo: snap.microphoneChangedTo,
      signInAfterCall: slot.parted || (signInAfterCall?.call(slot.system.id) ?? false),
    );
  }

  List<CallDevice> _buildMoveDevices(_SystemSlot slot) {
    final out = <CallDevice>[];
    for (final d in slot.devices) {
      if (!d.enabled) continue;
      final isCurrent = slot.deviceId != null && d.id == slot.deviceId;
      if (!isCurrent && d.registered != true) continue;
      out.add(
        CallDevice(
          id: d.id,
          name: d.name,
          detail: d.kind,
          kind: _mapDeviceKind(d.kind, d.clientKind),
          current: isCurrent,
        ),
      );
    }
    if (slot.mobileNumber.isNotEmpty) {
      out.add(CallDevice(id: 'mobile', name: '', detail: slot.mobileNumber, kind: CallDeviceKind.mobile));
    }
    return out;
  }

  // ---- Helper methods ------------------------------------------------------

  _SystemSlot? _activeSlot() {
    final active = _activeSystemId == null ? null : _slots[_activeSystemId!];
    if (active != null && !active.parted) return active;
    return _slots.values.where((s) => !s.parted).firstOrNull;
  }

  List<_LiveCallRef> _allLiveCalls() {
    final result = <_LiveCallRef>[];
    for (final slot in _slots.values) {
      for (final snap in slot.engine.state.calls) {
        if (!snap.isEnded) {
          result.add(_LiveCallRef(slot: slot, snapshot: snap, key: _callKey(slot.system.id, snap.id)));
        }
      }
    }
    return result;
  }

  _LiveCallRef? _primaryCall() {
    final live = _allLiveCalls();
    if (live.isEmpty) return null;
    // Prefer an active / non-held / non-ringingIn call; then held; then incoming.
    final going = [
      for (final c in live)
        if (c.snapshot.state == ce.CallState.answered ||
            c.snapshot.state == ce.CallState.connecting ||
            c.snapshot.state == ce.CallState.reconnecting ||
            c.snapshot.state == ce.CallState.dialing ||
            c.snapshot.state == ce.CallState.ringingOut ||
            c.snapshot.state == ce.CallState.earlyMedia ||
            c.snapshot.state == ce.CallState.heldByRemote)
          c,
    ];
    // Several while a first dial still rings or calls reconnect: an emergency
    // call, else the one the person turned to. Each phone system has one of
    // these: there a call that is up comes before a dial that rings
    int rank(_LiveCallRef c) =>
        ((_callMeta[c.key]?.emergency ?? false) ? 4 : 0) +
        (c.snapshot.id == c.slot.engine.state.activeCallId ? 2 : 0) +
        (c.snapshot.isEstablished || c.snapshot.state == ce.CallState.connecting ? 1 : 0);
    if (going.isNotEmpty) return going.reduce((a, b) => rank(b) > rank(a) ? b : a);
    for (final c in live) {
      if (c.snapshot.state == ce.CallState.heldByMe) return c;
    }
    return live.first;
  }

  _LiveCallRef? _primaryIncoming() {
    final live = _allLiveCalls();
    for (final c in live) {
      if (c.snapshot.state == ce.CallState.ringingIn) return c;
    }
    return null;
  }

  _LiveCallRef? _waitingIncoming() {
    final primary = _primaryCall();
    if (primary == null) return null;
    for (final c in _allLiveCalls()) {
      if (c.key != primary.key && c.snapshot.state == ce.CallState.ringingIn) {
        return c;
      }
    }
    return null;
  }

  ({_LiveCallRef active, _LiveCallRef held})? _twoCallPair() {
    final primary = _primaryCall();
    if (primary == null) return null;
    for (final c in _allLiveCalls()) {
      if (c.key != primary.key && c.snapshot.state != ce.CallState.ringingIn) {
        return (active: primary, held: c);
      }
    }
    return null;
  }

  /// The tone for how a call ended, null when the person ended it, it was
  /// answered elsewhere or it rang here without an answer.
  static EndTone? _endToneFor(ce.CallSnapshot snap, _CallMeta meta) {
    if (snap.direction == ce.CallDirection.incoming && !meta.everAnswered) return null;
    return switch (snap.endReason) {
      ce.CallEndReason.busy => EndTone.busy,
      ce.CallEndReason.remoteHangup ||
      ce.CallEndReason.notFound ||
      ce.CallEndReason.unavailable ||
      ce.CallEndReason.noAnswer ||
      ce.CallEndReason.lostNetwork ||
      ce.CallEndReason.failed => EndTone.ended,
      _ => null,
    };
  }

  Future<void> _playEndTone(EndTone tone) async {
    final token = ++_endToneSeq;
    await _tonePlayer.stopRingback();
    if (_disposed || token != _endToneSeq) return;
    await _tonePlayer.playEndTone(tone);
    final hold = endToneHold > Duration.zero ? endToneHold : const Duration(milliseconds: 1500);
    await Future<void>.delayed(hold);
    if (_disposed || token != _endToneSeq) return;
    await _tonePlayer.stopEndTone();
  }

  void _syncRingbackTone() {
    final needsRingback = _allLiveCalls().any((c) => c.snapshot.state == ce.CallState.ringingOut);
    if (needsRingback) {
      ++_endToneSeq;
      unawaited(_tonePlayer.playRingback());
    } else {
      unawaited(_tonePlayer.stopRingback());
    }
  }

  void _syncTicker() {
    final needsTick =
        _emergencyWaits.isNotEmpty ||
        _allLiveCalls().any(
          (c) =>
              c.snapshot.state == ce.CallState.answered ||
              c.snapshot.state == ce.CallState.heldByMe ||
              c.snapshot.state == ce.CallState.heldByRemote ||
              c.snapshot.state == ce.CallState.reconnecting,
        );
    if (needsTick) {
      _ticker ??= Timer.periodic(tickInterval, (_) => _rebuildAndEmit());
    } else {
      _ticker?.cancel();
      _ticker = null;
    }
  }

  Future<void> _applyDefaultAudioRouteIfNeeded() async {
    final desired = switch (_settings.defaultRoute) {
      AudioRouteChoice.earpiece => ce.AudioRoute.earpiece,
      AudioRouteChoice.speaker => ce.AudioRoute.speaker,
      AudioRouteChoice.bluetooth => ce.AudioRoute.bluetooth,
    };
    if (desired == ce.AudioRoute.earpiece) return;
    if (desired == ce.AudioRoute.bluetooth && await _permissions.bluetoothStatus() != PermissionState.granted) {
      return;
    }
    await _audioBridge.refreshRoutes();
    final available = _audioBridge.telecomRoutes;
    final wantedType = TelecomAudioRouteBridge.mapToTelecom(desired);
    final match = available.where((r) => r.type == wantedType).firstOrNull;
    if (match != null) {
      await _audioBridge.setTelecomRouteById(match.id);
    }
  }

  Future<void> _lookupAndRefreshParty(_SystemSlot slot, String key, String number) async {
    final norm = EmergencyNumbers.normalize(number);
    if (norm.isEmpty) return;
    try {
      final res = await slot.connection.api.lookupPhonebookNumber(number: number);
      if (res.name.isNotEmpty) {
        final party = CallParty(
          name: res.name,
          number: number,
          detail: res.company.isNotEmpty && res.company != res.name ? res.company : null,
        );
        if (!identical(_slots[slot.system.id], slot)) return;
        _resolvedParties[(slot.system.id, norm)] = party;
        final meta = _callMeta[key];
        // Meanwhile the call may be with somebody else (a transfer)
        final now = meta == null ? null : slot.engine.state.callById(meta.engineCallId)?.remote.number;
        if (meta != null && (now == null || EmergencyNumbers.normalize(now) == norm)) {
          meta.displayParty = party;
          final telecomId = _keyToTelecom[key];
          if (telecomId != null && meta.telecomReported) {
            unawaited(_safeUpdateTelecomCall(telecomId, party));
          }
          _rebuildAndEmit();
        }
      }
    } on Object {
      // Best-effort caller lookup; number stays shown.
    }
  }

  void _armExpectedTake(String callId, {required String systemId, String? provisionalTelecomId, bool asked = false}) {
    final existing = _expectedTakes.remove(callId);
    existing?.timer.cancel();
    final timer = Timer(expectedTakeTimeout, () {
      final expired = _expectedTakes.remove(callId);
      if (expired != null) {
        if (expired.provisionalTelecomId != null) {
          unawaited(_endProvisional(expired.provisionalTelecomId, tc.TelecomEndReason.failed));
        }
        _recomputeElsewhere();
      }
    });
    _expectedTakes[callId] = _PendingTake(
      callId: callId,
      systemId: systemId,
      provisionalTelecomId: provisionalTelecomId ?? existing?.provisionalTelecomId,
      timer: timer,
      asked: asked,
    );
  }

  /// The phone system registered again (a replaced socket, #1435) while a
  /// woken call's answer waits for its INVITE: that INVITE may have gone
  /// down with the old socket, so the server is asked once more. It rings
  /// again, or says the call rings here already.
  void _askTakesAgain(String systemId) {
    for (final take in _expectedTakes.values.where((t) => t.systemId == systemId).toList(growable: false)) {
      final again = take.askAgain;
      if (again == null) continue;
      take.askAgain = null;
      unawaited(
        again().catchError((Object _) {
          // answer_in_progress: the INVITE is on its way. Anything else: the
          // take's own timeout ends the call as before.
        }),
      );
    }
  }

  _PendingTake? _clearExpectedTake(String callId) {
    final removed = _expectedTakes.remove(callId);
    removed?.timer.cancel();
    return removed;
  }

  void _clearMovedCall() {
    _movedCall = null;
    _movedClearTimer?.cancel();
    _movedClearTimer = null;
  }

  void _setInlineNotice(String text) {
    _inlineNotice = text;
    _noticeTimer?.cancel();
    _noticeTimer = Timer(const Duration(seconds: 5), () {
      _inlineNotice = null;
      _rebuildAndEmit();
    });
    _rebuildAndEmit();
  }

  void _emitNotice(CallNotice notice) {
    if (!_disposed && !_notices.isClosed) _notices.add(notice);
  }

  void _emitRegistrationError(ce.CallEngineErrorCode? code) {
    final kind = switch (code) {
      ce.CallEngineErrorCode.noExtension => CallNoticeKind.noExtension,
      ce.CallEngineErrorCode.deviceDisabled || ce.CallEngineErrorCode.deviceRemoved => CallNoticeKind.deviceDisabled,
      ce.CallEngineErrorCode.deviceLimit => CallNoticeKind.deviceLimit,
      ce.CallEngineErrorCode.signedOut => CallNoticeKind.signedOut,
      ce.CallEngineErrorCode.registrationRefused => CallNoticeKind.registrationRefused,
      ce.CallEngineErrorCode.microphoneDenied ||
      ce.CallEngineErrorCode.microphoneUnavailable => CallNoticeKind.microphoneDenied,
      _ => CallNoticeKind.network,
    };
    _emitNotice(CallNotice(kind: kind));
  }

  String _ensureTelecomId(String key) {
    final existing = _keyToTelecom[key];
    if (existing != null) return existing;
    _bindTelecomId(key, key);
    return key;
  }

  void _bindTelecomId(String key, String telecomId) {
    _keyToTelecom[key] = telecomId;
    _telecomToKey[telecomId] = key;
  }

  ({_SystemSlot slot, String engineCallId, String key})? _lookupByTelecomId(String telecomId) {
    final key = _telecomToKey[telecomId];
    if (key == null) return null;
    final sep = key.indexOf('::');
    if (sep <= 0) return null;
    final systemId = key.substring(0, sep);
    final engineCallId = key.substring(sep + 2);
    final slot = _slots[systemId];
    if (slot == null) return null;
    return (slot: slot, engineCallId: engineCallId, key: key);
  }

  Future<void> _safeReportIncoming(tc.IncomingCallRequest req) async {
    try {
      await _telecom.reportIncomingCall(req);
    } on Object {
      // Ignore on desktop/test hosts without telecom plugin.
    }
  }

  Future<void> _safeReportConnecting(String telecomId) async {
    try {
      await _telecom.reportOutgoingCallConnecting(telecomId);
    } on Object {
      // Ignore on unsupported hosts.
    }
  }

  Future<void> _safeReportConnected(String telecomId) async {
    try {
      await _telecom.reportCallConnected(telecomId);
    } on Object {
      // Ignore on unsupported hosts.
    }
  }

  /// Gives the call system the picture of the colleague who calls, once per
  /// call, after the call rings: the ring never waits for the picture.
  Future<void> _sendCallerPicture(String systemId, String telecomId, String number) async {
    final lookup = callerPicture;
    if (lookup == null || number.isEmpty || !_picturesAsked.add(telecomId)) return;
    try {
      final picture = await lookup(systemId, number);
      if (picture == null || picture.isEmpty || _disposed) return;
      await _telecom.updateCall(tc.CallUpdate(callId: telecomId, picture: picture));
    } on Object {
      // The call may have left the call screen meanwhile; the initials stay.
    }
  }

  Future<void> _goesOnWhenRefused(String telecomId) async {
    if (!refusesEmergencyNumbers) return;
    try {
      await _telecom.updateCall(tc.CallUpdate(callId: telecomId, goesOnWhenRefused: true));
    } on Object {
      // The call may have ended meanwhile
    }
  }

  Future<void> _safeUpdateTelecomCall(String telecomId, CallParty party) async {
    // Such a call keeps the handle it was placed with: the number alone may
    // be an emergency number to the phone's call system (#2692, #3162)
    final meta = _callMeta[_telecomToKey[telecomId]];
    final placed = refusesEmergencyNumbers && meta != null && (meta.emergency || meta.extensionBeforeHelpLine);
    try {
      await _telecom.updateCall(
        tc.CallUpdate(callId: telecomId, displayName: party.name, handle: placed ? null : party.number),
      );
    } on Object {
      // Ignore on unsupported hosts.
    }
  }

  void _recordPendingTelecomHold(String telecomId, bool held) {
    final k = '$telecomId:${held ? 1 : 0}';
    _pendingTelecomHolds[k] = (_pendingTelecomHolds[k] ?? 0) + 1;
  }

  bool _consumePendingTelecomHold(String telecomId, bool held) {
    final k = '$telecomId:${held ? 1 : 0}';
    final count = _pendingTelecomHolds[k] ?? 0;
    if (count <= 0) return false;
    if (count == 1) {
      _pendingTelecomHolds.remove(k);
    } else {
      _pendingTelecomHolds[k] = count - 1;
    }
    return true;
  }

  void _recordPendingTelecomMute(String telecomId, bool muted) {
    final k = '$telecomId:${muted ? 1 : 0}';
    _pendingTelecomMutes[k] = (_pendingTelecomMutes[k] ?? 0) + 1;
  }

  bool _consumePendingTelecomMute(String telecomId, bool muted) {
    final k = '$telecomId:${muted ? 1 : 0}';
    final count = _pendingTelecomMutes[k] ?? 0;
    if (count <= 0) return false;
    if (count == 1) {
      _pendingTelecomMutes.remove(k);
    } else {
      _pendingTelecomMutes[k] = count - 1;
    }
    return true;
  }

  void _clearPendingTelecomEcho(String telecomId) {
    _pendingTelecomHolds.remove('$telecomId:0');
    _pendingTelecomHolds.remove('$telecomId:1');
    _pendingTelecomMutes.remove('$telecomId:0');
    _pendingTelecomMutes.remove('$telecomId:1');
  }

  Future<void> _safeSetTelecomHeld(String telecomId, bool held) async {
    _recordPendingTelecomHold(telecomId, held);
    try {
      await _telecom.setHeld(telecomId, held: held);
    } on Object {
      _consumePendingTelecomHold(telecomId, held);
    }
  }

  Future<void> _safeSetTelecomMuted(String telecomId, bool muted) async {
    _recordPendingTelecomMute(telecomId, muted);
    try {
      await _telecom.setMuted(telecomId, muted: muted);
    } on Object {
      _consumePendingTelecomMute(telecomId, muted);
    }
  }

  Future<void> _safeSwapTelecom(String activeId, String heldId) async {
    _pendingTelecomSwaps++;
    _recordPendingTelecomHold(activeId, true);
    _recordPendingTelecomHold(heldId, false);
    try {
      await _telecom.swapCalls(activeCallId: activeId, heldCallId: heldId);
    } on Object {
      if (_pendingTelecomSwaps > 0) _pendingTelecomSwaps--;
      _consumePendingTelecomHold(activeId, true);
      _consumePendingTelecomHold(heldId, false);
    }
  }

  Future<void> _safeGroupTelecom(String firstId, String secondId) async {
    _pendingTelecomGroups++;
    try {
      await _telecom.groupCalls(callId: firstId, groupWithCallId: secondId);
    } on Object {
      if (_pendingTelecomGroups > 0) _pendingTelecomGroups--;
    }
  }

  Future<void> _safeEndTelecom(String telecomId, tc.TelecomEndReason reason) async {
    try {
      await _telecom.endCall(telecomId, reason: reason);
    } on Object {
      // Ignore on unsupported hosts.
    }
  }

  /// Disposes all engines, timers, subscriptions and streams.
  Future<void> dispose() async {
    if (_disposed) return;
    _disposed = true;
    _ticker?.cancel();
    _ticker = null;
    _micRetry?.cancel();
    _micRetry = null;
    _signOutWatch?.cancel();
    _signOutWatch = null;
    _phoneRetry?.cancel();
    _phoneRetry = null;
    unawaited(_networkWatch?.cancel());
    unawaited(_replacedWatch?.cancel());
    phoneWatch.dispose();
    unawaited(_registrationChanges.close());
    for (final meta in _callMeta.values) {
      meta.emergencyRead?.cancel();
    }
    if (_removeTimer?.isActive ?? false) {
      _removeTimer!.cancel();
      _removeWait!.complete();
    }
    for (final entry in _expectedTakes.values) {
      entry.timer.cancel();
    }
    _expectedTakes.clear();
    for (final pushCall in _pushCalls.values) {
      pushCall.cancelTimer();
    }
    _pushCalls.clear();
    _untrackedCallActions.clear();
    _movedClearTimer?.cancel();
    _movedClearTimer = null;
    _idleTimer?.cancel();
    _idleTimer = null;
    _noticeTimer?.cancel();
    _noticeTimer = null;
    // Start stopping and disposing every slot synchronously before any await so
    // all engine timers cancel immediately when ProviderScope disposes.
    final slotStops = <Future<void>>[for (final slot in _slots.values) slot.engine.dispose().catchError((Object _) {})];
    await _telecomSub?.cancel();
    _telecomSub = null;
    await _routeSub?.cancel();
    _routeSub = null;
    await _tonePlayer.stopRingback();
    await _tonePlayer.stopRingtone();
    for (final id in _slots.keys.toList(growable: false)) {
      await _removeSlot(id);
    }
    await Future.wait(slotStops);
    await _audioBridge.dispose();
    await _viewChanges.close();
    await _elsewhereChanges.close();
    await _notices.close();
    await _pendingHangupChanges.close();
    await _appDevices.close();
    await _systemsInCallChanges.close();
    await _systemsInEmergencyChanges.close();
  }

  static String _callKey(String systemId, String engineCallId) => '$systemId::$engineCallId';

  static Uri _wsBase(ServerAddress address) => address.uri.replace(scheme: address.secure ? 'wss' : 'ws');

  static Duration _nonNegative(Duration d) => d.isNegative ? Duration.zero : d;

  static CallParty _partyFromSnapshot(ce.CallSnapshot snap) => CallParty(
    name: snap.remote.displayName.isNotEmpty ? snap.remote.displayName : snap.remote.number,
    number: snap.remote.number,
  );

  static CallAudioRouteKind _mapUiRouteKind(tc.TelecomAudioRouteType type) => switch (type) {
    tc.TelecomAudioRouteType.earpiece || tc.TelecomAudioRouteType.unknown => CallAudioRouteKind.earpiece,
    tc.TelecomAudioRouteType.speaker => CallAudioRouteKind.speaker,
    tc.TelecomAudioRouteType.bluetooth => CallAudioRouteKind.bluetooth,
    tc.TelecomAudioRouteType.wired => CallAudioRouteKind.wired,
    tc.TelecomAudioRouteType.car => CallAudioRouteKind.car,
  };

  static CallDeviceKind _mapDeviceKind(String kind, String clientKind) {
    if (clientKind == 'desktop') return CallDeviceKind.desktop;
    if (clientKind == 'web' || kind == 'web') return CallDeviceKind.web;
    if (clientKind == 'mobile' || kind == 'app') return CallDeviceKind.mobile;
    return CallDeviceKind.deskPhone;
  }

  static tc.TelecomEndReason _mapTelecomEndReason(ce.CallEndReason? reason, bool wasIncomingUnanswered) {
    return switch (reason) {
      ce.CallEndReason.localHangup || ce.CallEndReason.transferred => tc.TelecomEndReason.localEnded,
      ce.CallEndReason.answeredElsewhere => tc.TelecomEndReason.answeredElsewhere,
      ce.CallEndReason.declined => tc.TelecomEndReason.declined,
      ce.CallEndReason.noAnswer => tc.TelecomEndReason.unanswered,
      ce.CallEndReason.remoteHangup =>
        wasIncomingUnanswered ? tc.TelecomEndReason.unanswered : tc.TelecomEndReason.remoteEnded,
      ce.CallEndReason.busy ||
      ce.CallEndReason.notFound ||
      ce.CallEndReason.unavailable ||
      ce.CallEndReason.lostNetwork ||
      ce.CallEndReason.microphoneError ||
      ce.CallEndReason.failed ||
      null => tc.TelecomEndReason.failed,
    };
  }
}

class _SystemSlot {
  _SystemSlot({required this.system, required this.connection, required this.engine});

  PhoneSystem system;
  final ServerConnection connection;
  final ce.CallEngine engine;
  StreamSubscription<ce.CallEngineState>? _stateSub;
  StreamSubscription<({ce.SipStep step, int ms, int? status})>? _stepSub;
  StreamSubscription<({String callId, ce.SipDelivery what})>? _deliverySub;
  StreamSubscription<LiveMessage>? _liveSub;
  LiveEventLease? _liveLease;

  void attachSubscription(StreamSubscription<ce.CallEngineState> sub) {
    _stateSub = sub;
  }

  void attachStepSubscription(StreamSubscription<({ce.SipStep step, int ms, int? status})> sub) {
    _stepSub = sub;
  }

  void attachDeliverySubscription(StreamSubscription<({String callId, ce.SipDelivery what})> sub) {
    _deliverySub = sub;
  }

  StreamSubscription<bool>? _pendingSub;

  void attachPendingSubscription(StreamSubscription<bool> sub) {
    _pendingSub = sub;
  }

  // The app left the screen while a hang-up waited: the slot sleeps once it
  // went out (#2324)
  bool sleepAfterHangups = false;

  // An emergency call rings through a server's restart: the notice that it
  // may not have gone out, and whether it is shown (#2324)
  Timer? emergencyRestartTimer;
  bool emergencyRestartTold = false;

  /// The call that notice is about.
  String? doubtedCall;

  /// The calls placed here that the server has.
  final answeredInvites = <String>{};

  /// The server said that it restarts, and no new connection for calls is up.
  bool serverRestarts = false;

  /// When the connection for calls last changed, by the service's uptime.
  Duration sipSince = Duration.zero;

  /// [MobileCallService._endRingsThatAreOver] runs.
  bool looksAtRings = false;

  void attachLiveSubscription(StreamSubscription<LiveMessage> sub) {
    _liveSub = sub;
  }

  /// The session ended during an emergency call: the slot is for that call
  /// alone (#2598).
  bool parted = false;

  /// Emergency calls on their way to the engine.
  int placingEmergency = 0;

  void ensureLiveLease() {
    _liveLease ??= connection.acquireLiveEvents();
  }

  Future<void> releaseLiveLease() async {
    final lease = _liveLease;
    _liveLease = null;
    await lease?.release();
  }

  Future<void> cancelSubscription() async {
    await _stateSub?.cancel();
    _stateSub = null;
    await _stepSub?.cancel();
    _stepSub = null;
    await _deliverySub?.cancel();
    _deliverySub = null;
    await _pendingSub?.cancel();
    _pendingSub = null;
    emergencyRestartTimer?.cancel();
    emergencyRestartTimer = null;
    ownCallsAgain?.cancel();
    await endLive();
  }

  Future<void> endLive() async {
    await _liveSub?.cancel();
    _liveSub = null;
    await releaseLiveLease();
  }

  String? deviceId;
  String? deviceName;
  String? sipPassword;
  api.WebCallerProfileFeatures? features;
  String mobileNumber = '';
  List<api.OwnDevice> devices = const <api.OwnDevice>[];
  List<api.OwnCall> ownCalls = const <api.OwnCall>[];
  Timer? ownCallsAgain;

  /// The names of the fax boxes the person reads, for a fax call's screen.
  Map<String, String> faxBoxNames = const {};
  bool faxBoxesAsked = false;
  List<String> emergencyNumbers = const <String>[];

  /// The phone system's country (`GET /api/emergency/numbers`), whose
  /// anonymous prefixes count before its emergency numbers ("3651 17" in
  /// France).
  String? emergencyCountry;

  /// Every form the phone system takes for an emergency number, without
  /// separators, mapped to the number.
  Map<String, String> emergencyForms = const <String, String>{};

  void setEmergency(api.EmergencyNumbers e) {
    if (!EmergencyNumbers.listFits(e.numbers, e.forms)) {
      // None: every country's numbers count (P90).
      emergencyNumbers = const <String>[];
      emergencyCountry = null;
      emergencyForms = const <String, String>{};
      return;
    }
    emergencyNumbers = e.numbers;
    emergencyCountry = e.country;
    emergencyForms = {
      for (final MapEntry(:key, :value) in e.forms.entries)
        if (value is String) key: value,
    };
  }

  bool retryOnResume = false;

  // The registration error said for this phone system since its last
  // registration (#1614).
  ce.CallEngineErrorCode? errorShown;

  // The server said this sign-in has no extension, and has issued no SIP
  // credentials since: push registers for the account (#1614).
  bool noExtension = false;

  // Unregistered because no screen and no call needed it and a push can
  // reach this phone system (#868).
  bool sleeping = false;
  ce.RegistrationState lastRegistration = ce.RegistrationState.off;
  final Map<String, ce.CallSnapshot> lastSnapshots = <String, ce.CallSnapshot>{};
}

class _CallMeta {
  _CallMeta({required this.systemId, required this.engineCallId});

  final String systemId;
  final String engineCallId;
  CallParty? displayParty;
  bool telecomReported = false;

  /// An emergency call: never hung up because the phone's call system
  /// refused it (P158d (2)).
  bool emergency = false;

  /// The emergency service may be calling this phone back, and the person
  /// answered: the call outlives the session (#3183).
  bool callBack = false;

  /// The emergency calls beside which the person turned to this one.
  Set<String> takenBeside = const {};

  /// The server listed it among the person's own calls.
  bool listed = false;

  /// The server said once that it may be the emergency service calling back.
  bool maybeCallBack = false;

  /// Whether it may end here when the server lists it no more.
  bool get mayEndUnseen => listed && !maybeCallBack;

  /// The conversations on other phone systems put on hold to place this call.
  List<String> leftForIt = const [];

  /// An ordinary call to an extension whose digits are a help line where the
  /// phone is (#2692): the phone's call system may take them for an emergency
  /// number and refuse it, and the call goes on then too.
  bool extensionBeforeHelpLine = false;

  /// The phone's call system was told to leave the call alone
  /// ([_goesOnWhenRefused]).
  bool goesOnToldToPhone = false;

  /// The next look of [MobileCallService._readUntilKnown].
  Timer? emergencyRead;
  bool telecomConnectingReported = false;
  bool endedFromTelecom = false;
  bool takenHere = false;
  bool rejectedCallWaiting = false;
  bool everAnswered = false;
  DateTime? answeredAt;
  DateTime? heldSince;
  DateTime? reconnectingSince;
  bool recording = false;
  DateTime? recordingSince;
  String? movingToDeviceName;
  String? movingServerCallId;
  CallQualityTracker? qualityTracker;
}

class _LiveCallRef {
  const _LiveCallRef({required this.slot, required this.snapshot, required this.key});

  final _SystemSlot slot;
  final ce.CallSnapshot snapshot;
  final String key;
}

/// This install's calling device on one phone system.
class AppDevice {
  const AppDevice({required this.systemId, required this.deviceId, required this.sipPassword});

  final String systemId;
  final String deviceId;
  final String sipPassword;
}

class _PushCall {
  _PushCall({required this.systemId, required this.provisionalTelecomId});

  final String systemId;
  final String provisionalTelecomId;
  String? callId;
  CallParty? party;
  bool answerRequested = false;
  // A test call the person asked for (#859).
  bool isTest = false;
  Timer? timer;

  void cancelTimer() {
    timer?.cancel();
    timer = null;
  }
}

class _PendingTake {
  _PendingTake({
    required this.callId,
    required this.systemId,
    required this.timer,
    this.provisionalTelecomId,
    this.asked = false,
  });

  final String callId;
  final String systemId;
  final String? provisionalTelecomId;
  final Timer timer;

  /// The person took it here themselves, asked before when an emergency call
  /// was up.
  final bool asked;

  /// Asks the server once more to ring this device for the call, when the
  /// INVITE it sent may have gone down with a replaced socket (#1435).
  Future<void> Function()? askAgain;
}

/// An emergency call that waits for a phone system that can place it (#3219).
class _EmergencyWait {
  _EmergencyWait(this.number, {required this.since, this.telecomId});

  final String number;
  final DateTime since;

  /// The phone's own call that started it.
  final String? telecomId;
  final found = Completer<_SystemSlot?>();
  bool hungUp = false;

  /// The phone's call system ended it, not Hang up in the app.
  bool endedByPhone = false;

  void hangUp({bool byPhone = false}) {
    if (hungUp) return;
    hungUp = true;
    endedByPhone = byPhone;
    if (!found.isCompleted) found.complete(null);
  }

  EmergencyWait shown(DateTime now, Duration limit) {
    final left = limit - now.difference(since);
    return EmergencyWait(number: number, left: left.isNegative ? Duration.zero : left);
  }
}

class _MovedCallState {
  const _MovedCallState({
    required this.systemId,
    required this.serverCallId,
    required this.party,
    required this.deviceName,
    required this.elapsed,
    required this.outgoing,
  });

  final String systemId;
  final String? serverCallId;
  final CallParty party;
  final String deviceName;
  final Duration elapsed;
  final bool outgoing;
}

/// The others in an engine call of three or more as the call screen names
/// them: everyone but [deviceId], once each, by name or else by extension or
/// number. One other gives that one name; none gives [].
List<String> conferenceNames(api.LiveCall call, String deviceId) {
  if (call.state == 'ended') return const [];
  final seen = <String>{};
  final out = <String>[];
  for (final p in [call.from, call.to, ?call.answeredBy, ...call.parties]) {
    if (p.deviceId.isNotEmpty && p.deviceId == deviceId) continue;
    final number = p.extension.isNotEmpty ? p.extension : p.number;
    final key = number.isNotEmpty ? number : p.name;
    if (key.isEmpty || !seen.add(key)) continue;
    out.add(p.name.isNotEmpty ? p.name : number);
  }
  return out;
}
