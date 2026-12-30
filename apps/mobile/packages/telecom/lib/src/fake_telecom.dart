import 'dart:async';
import 'dart:typed_data';

import 'events.dart';
import 'telecom.dart';
import 'types.dart';

/// Call lifecycle state stored inside [FakeTelecom].
enum FakeCallState {
  ringing,
  dialing,
  connecting,
  active,
  held,
  ended,
}

/// Snapshot of a call held by [FakeTelecom].
class FakeCallRecord {
  FakeCallRecord({
    required this.callId,
    required this.handle,
    required this.handleType,
    this.displayName,
    required this.hasVideo,
    this.serverId,
    required this.isOutgoing,
    this.goesOnWhenRefused = false,
    required this.state,
    this.muted = false,
    this.groupWithCallId,
    this.endReason,
  });

  final String callId;
  String handle;
  TelecomHandleType handleType;
  String? displayName;
  bool hasVideo;
  String? serverId;
  final bool isOutgoing;
  bool goesOnWhenRefused;
  FakeCallState state;
  bool muted;
  String? groupWithCallId;
  TelecomEndReason? endReason;

  /// The caller's picture the last update gave.
  Uint8List? picture;
}

/// In-memory [Telecom] implementation for widget and unit tests.
class FakeTelecom implements Telecom {
  FakeTelecom({
    List<AudioRoute>? initialRoutes,
    PushTokens? initialPushTokens,
    TelecomPermissionsStatus? initialPermissions,
  }) : _routes =
           initialRoutes ??
           const <AudioRoute>[
             AudioRoute(
               id: 'earpiece',
               name: 'Earpiece',
               type: TelecomAudioRouteType.earpiece,
               isCurrent: true,
             ),
             AudioRoute(
               id: 'speaker',
               name: 'Speaker',
               type: TelecomAudioRouteType.speaker,
               isCurrent: false,
             ),
           ],
       _pushTokens =
           initialPushTokens ??
           const PushTokens(
             voipToken: 'fake-voip-token',
             alertToken: 'fake-alert-token',
             pushCompiledIn: false,
           ),
       _permissions =
           initialPermissions ??
           const TelecomPermissionsStatus(
             notificationsGranted: true,
             fullScreenIntentGranted: true,
             bluetoothConnectGranted: true,
             batteryOptimizationRestricted: false,
             phoneAccountEnabled: true,
             pushCompiledIn: false,
           );

  final StreamController<TelecomEvent> _eventsController =
      StreamController<TelecomEvent>.broadcast();
  final Map<String, FakeCallRecord> _calls = <String, FakeCallRecord>{};
  final Map<String, String> _pushHandleToCallId = <String, String>{};
  final List<TelecomEvent> emittedEvents = <TelecomEvent>[];

  TelecomConfig config = const TelecomConfig();
  List<AudioRoute> _routes;
  PushTokens _pushTokens;
  TelecomPermissionsStatus _permissions;

  bool isProximityEnabled = false;
  bool isProximityNear = false;
  bool isAudioSessionActive = false;
  int batterySettingsOpenedCount = 0;
  int fullScreenSettingsOpenedCount = 0;
  int _pushSequence = 0;
  bool _disposed = false;

  @override
  Stream<TelecomEvent> get events => _eventsController.stream;

  Map<String, FakeCallRecord> get calls =>
      Map<String, FakeCallRecord>.unmodifiable(_calls);

  List<FakeCallRecord> get activeCalls => _calls.values
      .where((c) => c.state != FakeCallState.ended)
      .toList(growable: false);

  void _emit(TelecomEvent event) {
    if (_disposed || _eventsController.isClosed) {
      return;
    }
    emittedEvents.add(event);
    _eventsController.add(event);
  }

  FakeCallRecord _requireLiveCall(String callId) {
    final call = _calls[callId];
    if (call == null || call.state == FakeCallState.ended) {
      throw TelecomException('call_not_found', 'No active call with id $callId');
    }
    return call;
  }

  void _ensureCapacity() {
    if (activeCalls.length >= config.maxCallGroups) {
      throw TelecomException(
        'call_limit_reached',
        'Maximum of ${config.maxCallGroups} active call(s) reached',
      );
    }
  }

  void _checkAutoCleanup() {
    if (activeCalls.isEmpty) {
      if (isProximityEnabled) {
        isProximityEnabled = false;
      }
      if (isAudioSessionActive) {
        isAudioSessionActive = false;
        _emit(const AudioSessionStateEvent(active: false));
      }
    }
  }

  @override
  Future<void> configure(TelecomConfig config) async {
    // As on the phone: a config without the list keeps the last one, one that
    // names who left changes it.
    final before = this.config.pushServerIds;
    final keep = config.pushServerIds == null || config.leftPushServerIds != null;
    this.config = keep
        ? TelecomConfig(
            appName: config.appName,
            maxCallGroups: config.maxCallGroups,
            maxCallsPerCallGroup: config.maxCallsPerCallGroup,
            supportsVideo: config.supportsVideo,
            includesCallsInRecents: config.includesCallsInRecents,
            ringtoneSound: config.ringtoneSound,
            iconAssetName: config.iconAssetName,
            provisionalCallerName: config.provisionalCallerName,
            carSupportEnabled: config.carSupportEnabled,
            pushServerIds: before == null
                ? null
                : {
                    ...before.where((id) => !(config.leftPushServerIds ?? const []).contains(id)),
                    ...?config.pushServerIds,
                  }.toList(),
          )
        : config;
  }

  /// Pushes the native side dropped without ringing: for a phone system the
  /// phone does not know ([TelecomConfig.pushServerIds]).
  final List<PushWakePayload> droppedPushes = <PushWakePayload>[];

  /// iOS tells Dart of such a push all the same, without a call.
  void simulateUnknownPush(PushWakePayload payload) =>
      _emit(PushWakeReceivedEvent(payload: payload));

  @override
  Future<void> reportIncomingCall(IncomingCallRequest request) async {
    _ensureCapacity();
    _calls[request.callId] = FakeCallRecord(
      callId: request.callId,
      handle: request.handle,
      handleType: request.handleType,
      displayName: request.displayName,
      hasVideo: request.hasVideo,
      serverId: request.serverId,
      isOutgoing: false,
      state: FakeCallState.ringing,
    );
  }

  /// Whether the call system puts the other calls on hold for a new one; a
  /// computer has none that does.
  bool holdsOthers = true;

  @override
  Future<void> startOutgoingCall(OutgoingCallRequest request) async {
    if (!request.goesOnWhenRefused) _ensureCapacity();
    for (final existing in activeCalls) {
      if (!holdsOthers) break;
      if (existing.state == FakeCallState.active) {
        existing.state = FakeCallState.held;
        _emit(CallHeldEvent(existing.callId, held: true));
      }
    }
    _calls[request.callId] = FakeCallRecord(
      callId: request.callId,
      handle: request.handle,
      handleType: request.handleType,
      displayName: request.displayName,
      hasVideo: request.hasVideo,
      serverId: request.serverId,
      isOutgoing: true,
      goesOnWhenRefused: request.goesOnWhenRefused,
      state: FakeCallState.dialing,
    );
    if (!isAudioSessionActive) {
      isAudioSessionActive = true;
      _emit(const AudioSessionStateEvent(active: true));
    }
  }

  @override
  Future<void> updateCall(CallUpdate update) async {
    final call = _requireLiveCall(update.callId);
    if (update.displayName != null) {
      call.displayName = update.displayName;
    }
    if (update.handle != null) {
      call.handle = update.handle!;
    }
    if (update.handleType != null) {
      call.handleType = update.handleType!;
    }
    if (update.hasVideo != null) {
      call.hasVideo = update.hasVideo!;
    }
    if (update.picture != null) {
      call.picture = update.picture;
    }
    if (update.goesOnWhenRefused != null) {
      call.goesOnWhenRefused = update.goesOnWhenRefused!;
    }
  }

  @override
  Future<void> reportOutgoingCallConnecting(String callId) async {
    final call = _requireLiveCall(callId);
    call.state = FakeCallState.connecting;
  }

  @override
  Future<void> reportCallConnected(String callId) async {
    final call = _requireLiveCall(callId);
    call.state = FakeCallState.active;
    if (!isAudioSessionActive) {
      isAudioSessionActive = true;
      _emit(const AudioSessionStateEvent(active: true));
    }
  }

  @override
  Future<void> setHeld(String callId, {required bool held}) async {
    final call = _requireLiveCall(callId);
    call.state = held ? FakeCallState.held : FakeCallState.active;
    if (!held && !isAudioSessionActive) {
      isAudioSessionActive = true;
      _emit(const AudioSessionStateEvent(active: true));
    }
    _emit(CallHeldEvent(callId, held: held));
  }

  @override
  Future<void> setMuted(String callId, {required bool muted}) async {
    final call = _requireLiveCall(callId);
    call.muted = muted;
    _emit(CallMutedEvent(callId, muted: muted));
  }

  @override
  Future<void> swapCalls({
    required String activeCallId,
    required String heldCallId,
  }) async {
    final active = _requireLiveCall(activeCallId);
    final held = _requireLiveCall(heldCallId);
    active.state = FakeCallState.held;
    held.state = FakeCallState.active;
    _emit(CallHeldEvent(activeCallId, held: true));
    _emit(CallHeldEvent(heldCallId, held: false));
    _emit(CallsSwappedEvent(activeCallId: heldCallId, heldCallId: activeCallId));
  }

  @override
  Future<void> groupCalls({
    required String callId,
    required String groupWithCallId,
  }) async {
    final first = _requireLiveCall(callId);
    final second = _requireLiveCall(groupWithCallId);
    first.groupWithCallId = groupWithCallId;
    second.groupWithCallId = callId;
    first.state = FakeCallState.active;
    second.state = FakeCallState.active;
    _emit(CallsGroupedEvent(callId, groupWithCallId: groupWithCallId));
  }

  @override
  Future<void> endCall(String callId, {required TelecomEndReason reason}) async {
    final call = _calls[callId];
    if (call == null) {
      return;
    }
    call.state = FakeCallState.ended;
    call.endReason = reason;
    _pushHandleToCallId.removeWhere((_, value) => value == callId);
    _checkAutoCleanup();
  }

  @override
  Future<List<AudioRoute>> getAudioRoutes() async {
    return List<AudioRoute>.unmodifiable(_routes);
  }

  @override
  Future<AudioRoute?> getCurrentAudioRoute() async {
    for (final route in _routes) {
      if (route.isCurrent) {
        return route;
      }
    }
    return null;
  }

  @override
  Future<void> setAudioRoute(String routeId) async {
    final exists = _routes.any((route) => route.id == routeId);
    if (!exists) {
      throw TelecomException('route_not_found', 'Unknown audio route $routeId');
    }
    _routes = _routes
        .map((route) => route.copyWith(isCurrent: route.id == routeId))
        .toList(growable: false);
    final current = _routes.firstWhere((route) => route.isCurrent);
    _emit(AudioRoutesChangedEvent(routes: _routes, current: current));
  }

  @override
  Future<void> setProximityEnabled(bool enabled) async {
    isProximityEnabled = enabled;
    if (!enabled && isProximityNear) {
      isProximityNear = false;
      _emit(const ProximityChangedEvent(isNear: false));
    }
  }

  @override
  Future<PushTokens> registerForPush() async {
    _emit(PushTokensChangedEvent(_pushTokens));
    return _pushTokens;
  }

  @override
  Future<void> simulatePush(PushWakePayload payload) async {
    final known = config.pushServerIds;
    if (known != null && !known.contains(payload.serverId)) {
      droppedPushes.add(payload);
      return;
    }
    final key = '${payload.serverId}:${payload.handle}';
    switch (payload.kind) {
      case PushWakeKind.incomingCall:
        final existingById =
            payload.callId != null &&
                _calls[payload.callId!] != null &&
                _calls[payload.callId!]!.state != FakeCallState.ended
            ? payload.callId
            : null;
        final existingByKey =
            _pushHandleToCallId[key] != null &&
                _calls[_pushHandleToCallId[key]!] != null &&
                _calls[_pushHandleToCallId[key]!]!.state != FakeCallState.ended
            ? _pushHandleToCallId[key]
            : null;
        final existingLiveId = existingById ?? existingByKey;
        if (existingLiveId != null) {
          _emit(
            PushWakeReceivedEvent(
              payload: payload,
              provisionalCallId: existingLiveId,
            ),
          );
          return;
        }

        final callId =
            payload.callId ??
            'push-${++_pushSequence}-${payload.handle.replaceAll(RegExp(r'[^A-Za-z0-9]'), '')}';
        if (!payload.alreadyEnded && activeCalls.length >= config.maxCallGroups) {
          _emit(CallEndedEvent(callId, TelecomEndReason.failed));
          _emit(
            PushWakeReceivedEvent(payload: payload, provisionalCallId: callId),
          );
          return;
        }
        _calls[callId] = FakeCallRecord(
          callId: callId,
          handle: payload.handle,
          handleType: TelecomHandleType.generic,
          displayName: config.provisionalCallerName,
          hasVideo: payload.hasVideo,
          serverId: payload.serverId,
          isOutgoing: false,
          state: FakeCallState.ringing,
        );
        if (payload.alreadyEnded) {
          _calls[callId]!.state = FakeCallState.ended;
          _calls[callId]!.endReason = TelecomEndReason.answeredElsewhere;
          _emit(CallEndedEvent(callId, TelecomEndReason.answeredElsewhere));
        } else {
          _pushHandleToCallId[key] = callId;
        }
        _emit(
          PushWakeReceivedEvent(payload: payload, provisionalCallId: callId),
        );
      case PushWakeKind.callEndedElsewhere:
        final existingId = payload.callId ?? _pushHandleToCallId.remove(key);
        if (existingId != null && _calls.containsKey(existingId)) {
          _calls[existingId]!.state = FakeCallState.ended;
          _calls[existingId]!.endReason = TelecomEndReason.answeredElsewhere;
          _emit(CallEndedEvent(existingId, TelecomEndReason.answeredElsewhere));
          _checkAutoCleanup();
        }
        _emit(
          PushWakeReceivedEvent(
            payload: payload,
            provisionalCallId: existingId,
          ),
        );
      case PushWakeKind.alert:
        _emit(PushWakeReceivedEvent(payload: payload));
    }
  }

  @override
  Future<TelecomPermissionsStatus> getPermissionsStatus() async {
    return _permissions;
  }

  @override
  Future<TelecomPermissionsStatus> requestPermissions() async {
    _permissions = TelecomPermissionsStatus(
      notificationsGranted: true,
      fullScreenIntentGranted: _permissions.fullScreenIntentGranted,
      bluetoothConnectGranted: true,
      batteryOptimizationRestricted: _permissions.batteryOptimizationRestricted,
      phoneAccountEnabled: _permissions.phoneAccountEnabled,
      pushCompiledIn: _permissions.pushCompiledIn,
    );
    return _permissions;
  }

  @override
  Future<void> openBatteryOptimizationSettings() async {
    batterySettingsOpenedCount++;
  }

  @override
  Future<void> openFullScreenIntentSettings() async {
    fullScreenSettingsOpenedCount++;
  }

  /// The last ring preferences the app set.
  ({String? soundPath, bool vibrate})? ringPreferences;

  /// Every tone played, in order; [playingTone] is the one that plays now.
  final List<CallTone> playedTones = <CallTone>[];
  CallTone? playingTone;

  /// Whether [playCallTone] reports a native player (as on Android).
  bool nativeTones = true;

  /// Wakes [takeRecentWakes] hands out once, as the Android side keeps them.
  List<PushWakeReceivedEvent> recentWakes = <PushWakeReceivedEvent>[];

  @override
  Future<List<PushWakeReceivedEvent>> takeRecentWakes() async {
    final out = recentWakes;
    recentWakes = <PushWakeReceivedEvent>[];
    return out;
  }

  /// Lines [callDiagnostics] returns.
  List<String> diagnosticsLines = const <String>[];

  @override
  Future<void> setRingPreferences({String? soundPath, required bool vibrate}) async {
    ringPreferences = (soundPath: soundPath, vibrate: vibrate);
  }

  @override
  Future<bool> playCallTone(CallTone tone) async {
    if (!nativeTones) return false;
    playedTones.add(tone);
    playingTone = tone;
    return true;
  }

  @override
  Future<void> stopCallTone() async {
    playingTone = null;
  }

  @override
  Future<List<String>> callDiagnostics() async => diagnosticsLines;

  /// The last texts the app sent for the phone's own screens.
  Map<String, String> labels = const <String, String>{};

  /// Keys whose local tone played.
  final List<String> dtmfTones = <String>[];

  @override
  Future<void> setLabels(Map<String, String> labels) async {
    this.labels = Map<String, String>.of(labels);
  }

  @override
  Future<void> playDtmf(String key) async {
    dtmfTones.add(key);
  }

  // Test driver helpers simulating system-originated callbacks.

  void simulateSystemAnswer(String callId) {
    final call = _requireLiveCall(callId);
    for (final existing in activeCalls) {
      if (existing.callId != callId && existing.state == FakeCallState.active) {
        existing.state = FakeCallState.held;
        _emit(CallHeldEvent(existing.callId, held: true));
      }
    }
    call.state = FakeCallState.active;
    if (!isAudioSessionActive) {
      isAudioSessionActive = true;
      _emit(const AudioSessionStateEvent(active: true));
    }
    _emit(CallAnsweredEvent(callId));
  }

  void simulateSystemEnd(
    String callId, {
    TelecomEndReason reason = TelecomEndReason.localEnded,
  }) {
    final call = _requireLiveCall(callId);
    call.state = FakeCallState.ended;
    call.endReason = reason;
    _pushHandleToCallId.removeWhere((_, value) => value == callId);
    _emit(CallEndedEvent(callId, reason));
    _checkAutoCleanup();
  }

  void simulateSystemHold(String callId, {required bool held}) {
    final call = _requireLiveCall(callId);
    call.state = held ? FakeCallState.held : FakeCallState.active;
    _emit(CallHeldEvent(callId, held: held));
  }

  void simulateSystemMute(String callId, {required bool muted}) {
    final call = _requireLiveCall(callId);
    call.muted = muted;
    _emit(CallMutedEvent(callId, muted: muted));
  }

  void simulateSystemDtmf(String callId, String digits) {
    _requireLiveCall(callId);
    _emit(CallDtmfEvent(callId, digits));
  }

  void simulateSystemGroup(String callId, String? groupWithCallId) {
    final first = _requireLiveCall(callId);
    first.groupWithCallId = groupWithCallId;
    if (groupWithCallId != null) {
      final second = _requireLiveCall(groupWithCallId);
      second.groupWithCallId = callId;
    }
    _emit(CallsGroupedEvent(callId, groupWithCallId: groupWithCallId));
  }

  void simulateSystemSwap({
    required String activeCallId,
    required String heldCallId,
  }) {
    final active = _requireLiveCall(activeCallId);
    final held = _requireLiveCall(heldCallId);
    active.state = FakeCallState.held;
    held.state = FakeCallState.active;
    _emit(CallHeldEvent(activeCallId, held: true));
    _emit(CallHeldEvent(heldCallId, held: false));
    _emit(CallsSwappedEvent(activeCallId: heldCallId, heldCallId: activeCallId));
  }

  void simulateSystemOutgoingCall({
    required String callId,
    required String handle,
    bool hasVideo = false,
  }) {
    _calls[callId] = FakeCallRecord(
      callId: callId,
      handle: handle,
      handleType: TelecomHandleType.phoneNumber,
      hasVideo: hasVideo,
      isOutgoing: true,
      state: FakeCallState.dialing,
    );
    _emit(
      OutgoingCallStartedEvent(
        callId: callId,
        handle: handle,
        hasVideo: hasVideo,
      ),
    );
  }

  void simulateAudioSessionState({required bool active}) {
    isAudioSessionActive = active;
    _emit(AudioSessionStateEvent(active: active));
  }

  void simulateAudioRoutes(List<AudioRoute> routes) {
    _routes = List<AudioRoute>.unmodifiable(routes);
    AudioRoute? current;
    for (final route in _routes) {
      if (route.isCurrent) {
        current = route;
        break;
      }
    }
    _emit(AudioRoutesChangedEvent(routes: _routes, current: current));
  }

  void simulateProximityNear({required bool isNear}) {
    isProximityNear = isNear;
    _emit(ProximityChangedEvent(isNear: isNear));
  }

  void simulatePushTokens(PushTokens tokens) {
    _pushTokens = tokens;
    _emit(PushTokensChangedEvent(tokens));
  }

  void setPermissionsStatus(TelecomPermissionsStatus status) {
    _permissions = status;
  }

  @override
  Future<void> dispose() async {
    if (_disposed) {
      return;
    }
    _disposed = true;
    await _eventsController.close();
  }
}
