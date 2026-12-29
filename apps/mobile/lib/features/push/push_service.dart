import 'dart:async';
import 'dart:convert';
import 'dart:math';

import 'package:flutter/foundation.dart' show debugPrint, kDebugMode, listEquals, mapEquals;
import 'package:telecom/telecom.dart' as tc;

import '../../core/api/api_caller.dart';
import '../../core/storage/stores.dart';
import '../calls/call_service.dart';
import 'push_api.dart';

/// Finds the push routes of a signed-in phone system, null when it is not.
typedef PushApiResolver = Future<PushServerApi?> Function(String systemId);

/// Records a [SecretStore] key as belonging to a phone system, so signing out
/// and removing the system delete it.
typedef SystemSecretKeyRecorder = Future<void> Function(String systemId, String key);

/// Where a message or voicemail wake ends up: a notification, if the
/// person's notification settings allow it.
abstract interface class PushAlertSink {
  Future<void> message({required String systemId, required String conversationId});

  Future<void> voicemail({required String systemId, required String messageId});

  /// A fax arrived in a box the person reads, or a fax they sent went out
  /// or failed; the fax says which.
  Future<void> fax({required String systemId, required String faxId});

  /// A call a push rang ended because the phone lost contact with its phone
  /// system (#870). The notification names no caller.
  Future<void> callEndedOffline({required String systemId});
}

/// What this install keeps per phone system for push.
class PushSystemState {
  const PushSystemState({required this.deviceId, required this.credential, this.serverId = ''});

  factory PushSystemState.fromJson(Map<String, Object?> json) => PushSystemState(
    deviceId: json['device_id'] as String? ?? '',
    credential: json['credential'] as String? ?? '',
    serverId: json['server_id'] as String? ?? '',
  );

  /// The calling device the registration belongs to.
  final String deviceId;

  /// The device credential: reads pending items without a session.
  final String credential;

  /// The relay's id of the phone system; wakes carry it.
  final String serverId;

  PushSystemState withServerId(String id) => PushSystemState(deviceId: deviceId, credential: credential, serverId: id);

  Map<String, Object?> toJson() => {'device_id': deviceId, 'credential': credential, 'server_id': serverId};
}

/// Push for the phone app (docs/mobile.md, "Push"): registers this install's
/// push tokens with every signed-in phone system, renews them when the
/// platform changes them, and turns wakes into a ringing call or a
/// notification. A wake carries no caller data: the caller, the call's state
/// and the message come from the person's own server.
class PushService {
  PushService({
    required this._telecom,
    required this._calls,
    required this._secrets,
    required this._apiFor,
    required this._recordSecretKey,
    required this._deleteOwed,
    required this._alerts,
    PreferencesStore? preferences,
    this.ringPoll = const Duration(seconds: 4),
    this.testCallDelay = const Duration(seconds: 10),
    this.offlineEndAfter = const Duration(seconds: 20),
    this.registersWithin = const Duration(minutes: 3),
    DateTime Function()? clock,
    Random? random,
  }) : _random = random ?? Random.secure(),
       _prefs = preferences ?? MemoryPreferencesStore(),
       _clock = clock ?? DateTime.now;

  final tc.Telecom _telecom;
  final MobileCallService _calls;
  final SecretStore _secrets;
  final PushApiResolver _apiFor;
  final SystemSecretKeyRecorder _recordSecretKey;

  /// Whether a stored secret is of an ended sign-in and only waits for its delete.
  final Future<bool> Function(String key) _deleteOwed;
  final PushAlertSink _alerts;
  final PreferencesStore _prefs;
  final DateTime Function() _clock;
  final Random _random;

  /// How long after the request a test call rings, so the person can close
  /// the app or lock the phone first.
  final Duration testCallDelay;

  /// How long a ringing push call may go without a read that came through
  /// before it stops ringing as offline (#870). Long enough for a phone
  /// that moves from Wi-Fi to mobile data (#904).
  final Duration offlineEndAfter;

  /// The name a test call shows on the call screen, in the person's language.
  String testCallName = 'NeoPBX test call';

  /// How often the server is asked whether a call a push rang still rings.
  final Duration ringPoll;

  final StreamController<tc.PushTokens> _tokenChanges = StreamController<tc.PushTokens>.broadcast();
  final Map<String, PushSystemState?> _states = <String, PushSystemState?>{};
  // The phone systems whose stored state could not be read, as on a phone
  // not unlocked since its start, until it is read or replaced.
  final Set<String> _unreadable = <String>{};
  bool _hadSystems = false;
  DateTime? _idsAskedAt;
  final Set<String> _registered = <String>{};

  /// Phone systems whose last registration answered that wakes to this
  /// phone do not go out (#903).
  final Set<String> _wakesFailing = <String>{};
  final Map<String, Future<void>> _syncs = <String, Future<void>>{};
  final Map<String, String> _handles = <String, String>{};
  // The phone system of each handle in _handles, for a decline.
  final Map<String, String> _handleSystems = <String, String>{};
  // Calls declined on the call screen before Dart knew their wake.
  final Set<String> _declinedEarly = <String>{};
  final Map<String, Timer> _polls = <String, Timer>{};
  // Failed reads in a row of each ringing call, by provisional id.
  /// When a ringing push call was last read, or woke the phone: the offline
  /// time counts from there.
  final Map<String, DateTime> _lastGoodRead = <String, DateTime>{};
  // Handles of wakes handled already: the event and the platform's list of
  // recent wakes can both bring one.
  final Set<String> _seenWakes = <String>{};
  final Completer<void> _systemsKnown = Completer<void>();
  Set<String> _signedIn = const <String>{};
  StreamSubscription<tc.TelecomEvent>? _eventsSub;
  StreamSubscription<AppDevice>? _devicesSub;
  final _late = <String, Timer>{};
  tc.PushTokens? _tokens;
  final _platformAsked = Completer<void>();
  bool _disposed = false;
  // The alert wakes the notification settings turned off, sorted.
  List<String> _alertsOff = const [];

  static String stateKey(String systemId) => 'push.$systemId';

  /// Where the last test call this phone asked for is kept (PreferencesStore):
  /// the process that asked is often gone when the wake comes.
  static const testCallKey = 'push.test_call';

  /// The relay's id of each signed-in phone system, as last handed to the
  /// native side (PreferencesStore): it stands in for a state that can't be
  /// read, so that system still rings.
  static const serverIdsKey = 'push.server_ids';

  // What happened to a wake, for `adb logcat` in debug builds: kinds,
  // states and error codes only, never a caller, a number or a token.
  static void _trace(String what) {
    if (kDebugMode) debugPrint('NeoPBX push: $what');
  }

  /// The platform's push tokens, null until the platform answered.
  tc.PushTokens? get tokens => _tokens;

  /// Every change of the platform's push tokens.
  Stream<tc.PushTokens> get tokenChanges => _tokenChanges.stream;

  final StreamController<void> _reachChanges = StreamController<void>.broadcast();

  /// What [isRegistered] says of a phone system may have changed.
  Stream<void> get reachChanges => _reachChanges.stream;

  /// Whether [systemId] has this install's push registration and the relay's
  /// id for it, so a wake can reach this phone.
  bool isRegistered(String systemId) =>
      (_states[systemId]?.serverId.isNotEmpty ?? false) &&
      _registered.any((k) => k.startsWith('$systemId|')) &&
      !_wakesFailing.contains(systemId);

  /// Whether it is certain that no push tells this install of [systemId]'s messages:
  /// there is none in this build, the phone system answered so, or it never registered
  /// there, for [registersWithin] by now (no token, or refused each time). While a
  /// registration of before is not renewed, a push may still reach it: that is a no.
  Future<bool> isOutOfReach(String systemId) async {
    await _platformAsked.future;
    if (!(_tokens?.pushCompiledIn ?? false)) return true;
    if (_registered.any((k) => k.startsWith('$systemId|'))) return !isRegistered(systemId);
    final since = _since[systemId];
    if (since == null || _clock().difference(since) < registersWithin) return false;
    final before = await _state(systemId);
    return !_unreadable.contains(systemId) && (before?.serverId ?? '').isEmpty;
  }

  /// How long a phone with push has for its first registration with a phone system.
  final Duration registersWithin;

  /// Since when each phone system is signed in, in this run.
  final _since = <String, DateTime>{};

  /// Registers this phone with [systemId] again, so that [isRegistered]
  /// says what the server knows now: push turned off, or wakes that no
  /// longer go out (#903). The call service asks before it leaves SIP.
  Future<void> confirmReach(String systemId) {
    _registered.removeWhere((k) => k.startsWith('$systemId|'));
    return _sync(systemId);
  }

  /// Starts listening for wakes and token changes, and asks the platform for
  /// its tokens.
  Future<void> start() async {
    _eventsSub ??= _telecom.events.listen(_onEvent);
    _devicesSub ??= _calls.appDeviceChanges.listen((device) => unawaited(_sync(device.systemId)));
    // A wake that started the app may have reached the engine before this
    // listened; the platform keeps the recent ones.
    try {
      for (final wake in await _telecom.takeRecentWakes()) {
        _onEvent(wake);
      }
    } on Object {
      // Hosts without the telecom plugin.
    }
    try {
      _setTokens(await _telecom.registerForPush());
    } on Object {
      // Hosts without the telecom plugin.
    }
    if (!_platformAsked.isCompleted) _platformAsked.complete();
  }

  /// The phone systems that are signed in now. A system that left the list
  /// is forgotten here; its stored state goes with its sign-in.
  void syncSystems(Iterable<String> signedIn) {
    if (_disposed) return;
    _signedIn = Set.unmodifiable(signedIn);
    if (_signedIn.isNotEmpty) _hadSystems = true;
    _since.removeWhere((id, _) => !_signedIn.contains(id));
    _late.removeWhere((id, timer) {
      if (_signedIn.contains(id)) return false;
      timer.cancel();
      return true;
    });
    for (final id in _signedIn) {
      _since.putIfAbsent(id, _clock);
    }
    _awaitRegistrations();
    _unreadable.retainAll(_signedIn);
    for (final id in _states.keys.toList(growable: false)) {
      if (!_signedIn.contains(id)) {
        _states.remove(id);
        _registered.removeWhere((k) => k.startsWith('$id|'));
        _polls.remove(id)?.cancel();
      }
    }
    if (!_systemsKnown.isCompleted) _systemsKnown.complete();
    for (final id in _signedIn) {
      unawaited(_sync(id));
    }
    unawaited(_publishServerIds());
  }

  // Tells the native side which phone systems may ring this phone (#869).
  // The native side keeps the list it has while there is none to give: before
  // the app has seen a signed-in phone system, whose list may be unreadable
  // too, and while none of them can be read.
  Future<void> _publishServerIds() async {
    if (!_hadSystems) return;
    final before = await _publishedIds();
    final ids = <String, String>{};
    for (final id in _signedIn.toList(growable: false)) {
      var serverId = (await _state(id))?.serverId ?? '';
      if (_unreadable.contains(id)) serverId = before[id] ?? '';
      if (serverId.isNotEmpty) ids[id] = serverId;
    }
    if (_disposed || (ids.isEmpty && _unreadable.isNotEmpty)) return;
    if (!mapEquals(ids, before)) {
      try {
        await _prefs.setString(serverIdsKey, jsonEncode(ids));
      } on Object {
        // Only a state that can't be read needs it.
      }
    }
    await _calls.setPushServerIds(ids.values);
  }

  Future<Map<String, String>> _publishedIds() async {
    try {
      final raw = jsonDecode(await _prefs.getString(serverIdsKey) ?? '{}');
      return (raw as Map<String, Object?>).cast<String, String>();
    } on Object {
      return const {};
    }
  }

  // The iPhone got a call push of a phone system it does not know and rang
  // nothing. The relay's id changes when an admin turns the relay off and on:
  // the phone systems are asked for theirs, every ten minutes at most.
  Future<void> _askForServerIds(String serverId) async {
    if (await _systemFor(serverId) != null || _disposed) return;
    final asked = _idsAskedAt;
    if (asked != null && _clock().difference(asked) < const Duration(minutes: 10)) return;
    _idsAskedAt = _clock();
    for (final id in _signedIn) {
      // One not registered in this run yet gets its id with that
      if (_registered.any((k) => k.startsWith('$id|'))) unawaited(confirmReach(id));
    }
  }

  /// The alert wakes the notification settings turned off (`message`,
  /// `voicemail`, `fax`). A change registers again with every signed-in
  /// phone system, so the server stops or starts sending them (#1527).
  void setAlertsOff(Iterable<String> kinds) {
    final next = kinds.toSet().toList()..sort();
    if (_disposed || listEquals(next, _alertsOff)) return;
    _alertsOff = List.unmodifiable(next);
    _registered.clear();
    for (final id in _signedIn) {
      unawaited(_sync(id));
    }
  }

  // What [isOutOfReach] says changes by itself once the time for a first
  // registration is over.
  void _awaitRegistrations() {
    if (!(_tokens?.pushCompiledIn ?? false)) return;
    for (final id in _signedIn) {
      _late[id] ??= Timer(registersWithin, () {
        if (!_reachChanges.isClosed) _reachChanges.add(null);
      });
    }
  }

  void _setTokens(tc.PushTokens tokens) {
    if (_tokens == tokens) return;
    _tokens = tokens;
    _awaitRegistrations();
    if (!_tokenChanges.isClosed) _tokenChanges.add(tokens);
    for (final id in _signedIn) {
      unawaited(_sync(id));
    }
  }

  List<PushRegistration> _registrations(String credential) {
    final t = _tokens;
    if (t == null) return const [];
    return [
      if (t.fcmToken case final token? when token.isNotEmpty)
        PushRegistration(platform: 'android', token: token, deviceCredential: credential, alertsOff: _alertsOff),
      if (t.voipToken case final token? when token.isNotEmpty)
        PushRegistration(platform: 'ios_voip', token: token, deviceCredential: credential, alertsOff: _alertsOff),
      if (t.alertToken case final token? when token.isNotEmpty)
        PushRegistration(platform: 'ios_alert', token: token, deviceCredential: credential, alertsOff: _alertsOff),
    ];
  }

  Future<void> _sync(String systemId) {
    final previous = _syncs[systemId] ?? Future<void>.value();
    final next = previous.then((_) => _syncNow(systemId)).catchError((Object _) {});
    _syncs[systemId] = next;
    return next;
  }

  Future<void> _syncNow(String systemId) async {
    if (_disposed || !_signedIn.contains(systemId)) return;
    final device = _calls.appDeviceOf(systemId);
    if (_tokens == null) return;
    if (device == null) {
      // Only a sign-in the server told "no extension" registers for the
      // account. At a cold start the calling device is not known yet; the
      // registration it has stays (#1614).
      if (_calls.noExtensionOf(systemId)) return _syncAccount(systemId);
      return;
    }
    var state = await _state(systemId);
    if (state == null || state.deviceId != device.deviceId || state.credential.isEmpty) {
      // A new sign-in or a new calling device: a new credential, and the
      // server forgets the old registration's items.
      state = PushSystemState(deviceId: device.deviceId, credential: newDeviceCredential(_random));
      await _saveState(systemId, state);
      _registered.removeWhere((k) => k.startsWith('$systemId|'));
    }
    final registrations = _registrations(state.credential);
    if (registrations.isEmpty) return;
    final api = await _apiFor(systemId);
    if (api == null) return;
    for (final registration in registrations) {
      final key = '$systemId|${device.deviceId}|${registration.platform}|${registration.token}';
      if (_registered.contains(key)) continue;
      try {
        final answer = await api.register(
          deviceId: device.deviceId,
          sipPassword: device.sipPassword,
          registration: registration,
        );
        final serverId = answer.serverId;
        _registered.add(key);
        // The first registration is the one calls wake (Android, or the
        // iPhone's VoIP token).
        if (identical(registration, registrations.first)) {
          answer.wakesFailing ? _wakesFailing.add(systemId) : _wakesFailing.remove(systemId);
        }
        _trace('registered ${registration.platform}, relay id ${serverId.isNotEmpty}');
        // No relay id: push is off on that server now. The id an earlier
        // registration kept must go, or the app would leave SIP with
        // nothing to wake it (#868).
        // The server's answer replaces a state that could not be read
        final replaced = _unreadable.remove(systemId);
        if (serverId != state!.serverId || replaced) {
          state = state.withServerId(serverId);
          await _saveState(systemId, state);
          unawaited(_publishServerIds());
        }
        // A push can reach this phone now: an app without a screen may
        // unregister (#868).
        _calls.checkIdle();
        if (!_reachChanges.isClosed) _reachChanges.add(null);
      } on ApiException catch (e) {
        _trace('registration ${registration.platform}: ${e.failure.name} ${e.status} ${e.code}');
        // Tried again with the next credentials or token.
      }
    }
  }

  // A sign-in without a calling device (no extension) registers the alert
  // token for the account's notices: messages, voicemail and faxes still
  // wake the phone, calls never do (#1614). Its state has no device id.
  Future<void> _syncAccount(String systemId) async {
    var state = await _state(systemId);
    if (state == null || state.deviceId.isNotEmpty || state.credential.isEmpty) {
      state = PushSystemState(deviceId: '', credential: newDeviceCredential(_random));
      await _saveState(systemId, state);
      _registered.removeWhere((k) => k.startsWith('$systemId|'));
    }
    final registrations = _registrations(state.credential).where((r) => r.platform != 'ios_voip').toList();
    if (registrations.isEmpty) return;
    final api = await _apiFor(systemId);
    if (api == null) return;
    for (final registration in registrations) {
      final key = '$systemId||${registration.platform}|${registration.token}';
      if (_registered.contains(key)) continue;
      try {
        final serverId = await api.registerAccount(registration: registration);
        _registered.add(key);
        _trace('registered ${registration.platform} for the account, relay id ${serverId.isNotEmpty}');
        // The server's answer replaces a state that could not be read
        final replaced = _unreadable.remove(systemId);
        if (serverId != state!.serverId || replaced) {
          state = state.withServerId(serverId);
          await _saveState(systemId, state);
          // The native side drops wakes of servers it does not know (#869)
          unawaited(_publishServerIds());
        }
      } on ApiException catch (e) {
        _trace('account registration ${registration.platform}: ${e.failure.name} ${e.status} ${e.code}');
      }
    }
  }

  Future<PushSystemState?> _state(String systemId) async {
    if (_states.containsKey(systemId)) return _states[systemId];
    final String? raw;
    try {
      final key = stateKey(systemId);
      raw = await _deleteOwed(key) ? null : await _secrets.read(key);
    } on Object {
      // Read again the next time it is needed
      if (_signedIn.contains(systemId)) _unreadable.add(systemId);
      return null;
    }
    // Replaced by a new registration meanwhile
    if (_states.containsKey(systemId)) return _states[systemId];
    PushSystemState? state;
    try {
      if (raw != null && raw.isNotEmpty) {
        final decoded = jsonDecode(raw);
        if (decoded is Map<String, Object?>) state = PushSystemState.fromJson(decoded);
      }
    } on Object {
      state = null;
    }
    if (_signedIn.contains(systemId)) _states[systemId] = state;
    if (_unreadable.remove(systemId)) unawaited(_publishServerIds());
    return state;
  }

  Future<void> _saveState(String systemId, PushSystemState state) async {
    if (!_signedIn.contains(systemId)) return;
    _states[systemId] = state;
    try {
      // Before the write: it also takes back a delete the sign-in before still owes
      await _recordSecretKey(systemId, stateKey(systemId));
      await _secrets.write(stateKey(systemId), jsonEncode(state.toJson()));
    } on Object {
      // The stored one, which could not be read either, counts again
      if (_unreadable.contains(systemId)) _states.remove(systemId);
      rethrow;
    }
  }

  /// The signed-in phone system a wake is for, by the relay's server id.
  Future<(String, PushSystemState)?> _systemFor(String serverId) async {
    if (serverId.isEmpty) return null;
    await _systemsKnown.future.timeout(const Duration(seconds: 10), onTimeout: () {});
    for (final id in _signedIn) {
      final state = await _state(id);
      if (state != null && state.serverId == serverId) return (id, state);
    }
    return null;
  }

  void _onEvent(tc.TelecomEvent event) {
    if (_disposed) return;
    switch (event) {
      case tc.PushTokensChangedEvent(:final tokens):
        _setTokens(tokens);
      case tc.PushWakeReceivedEvent(:final payload, :final provisionalCallId):
        unawaited(_onWake(payload, provisionalCallId));
      case tc.CallEndedEvent(:final callId, :final reason):
        final handle = _handles.remove(callId);
        final systemId = _handleSystems.remove(callId);
        if (reason == tc.TelecomEndReason.declined) {
          if (handle != null && systemId != null) {
            unawaited(_declineOnServer(systemId, handle));
          } else {
            _declinedEarly.add(callId);
            if (_declinedEarly.length > 16) _declinedEarly.remove(_declinedEarly.first);
          }
        }
      default:
        break;
    }
  }

  Future<void> _onWake(tc.PushWakePayload payload, String? provisionalCallId) async {
    if (!_seenWakes.add('${payload.serverId}|${payload.handle}|${payload.kind.name}')) return;
    if (_seenWakes.length > 200) _seenWakes.remove(_seenWakes.first);
    _trace('wake ${payload.kind.name}, ringing ${provisionalCallId != null}, systems ${_signedIn.length}');
    switch (payload.kind) {
      case tc.PushWakeKind.incomingCall:
        if (payload.alreadyEnded) return;
        if (provisionalCallId == null) return _askForServerIds(payload.serverId);
        await _onCallWake(payload, provisionalCallId);
      case tc.PushWakeKind.callEndedElsewhere:
        // The native side took the call off the screen already.
        if (provisionalCallId != null) _handles.remove(provisionalCallId);
      case tc.PushWakeKind.alert:
        await _onAlertWake(payload);
    }
  }

  Future<void> _onCallWake(tc.PushWakePayload payload, String provisionalCallId) async {
    if (_handles.containsKey(provisionalCallId)) return;
    final target = await _systemFor(payload.serverId);
    if (_disposed) return;
    if (target == null) {
      _trace('wake for no signed-in phone system');
      // Not a phone system signed in on this phone (any more).
      await _calls.dropPushCall(provisionalCallId);
      return;
    }
    final (systemId, _) = target;
    if (_declinedEarly.remove(provisionalCallId)) {
      // Declined on the call screen before the app read the wake (#860).
      await _declineOnServer(systemId, payload.handle);
      return;
    }
    _handles[provisionalCallId] = payload.handle;
    _handleSystems[provisionalCallId] = systemId;
    _lastGoodRead[provisionalCallId] = _clock();
    _calls.trackPushCall(systemId: systemId, provisionalTelecomId: provisionalCallId);
    await _resolveCall(systemId, provisionalCallId);
    _ensurePolling(systemId);
  }

  Future<void> _resolveCall(String systemId, String provisionalCallId) async {
    final handle = _handles[provisionalCallId];
    if (handle == null || !_calls.hasPushCall(provisionalCallId)) {
      _handles.remove(provisionalCallId);
      return;
    }
    final state = await _state(systemId);
    final api = await _apiFor(systemId);
    if (state == null || api == null || !_signedIn.contains(systemId)) {
      _trace('call wake without state ${state != null} or connection ${api != null}');
      _handles.remove(provisionalCallId);
      await _calls.dropPushCall(provisionalCallId);
      return;
    }
    List<PushItem> items;
    try {
      items = await api.pending(deviceId: state.deviceId, deviceCredential: state.credential, handle: handle);
    } on ApiException catch (e) {
      _trace('pending items: ${e.failure.name} ${e.status} ${e.code}');
      if (e.failure == ApiFailure.refused && (e.status == 401 || e.status == 404)) {
        // The credential belongs to a sign-in that ended.
        _handles.remove(provisionalCallId);
        _lastGoodRead.remove(provisionalCallId);
        await _calls.dropPushCall(provisionalCallId);
        return;
      }
      // No contact with the phone system: the next poll asks again, but a
      // call the phone cannot follow must not ring on for long (#870). Only
      // the network counts, not a server that answered with an error, and
      // not once the person tapped Answer (#904).
      final since = _lastGoodRead[provisionalCallId] ??= _clock();
      if (e.failure == ApiFailure.network &&
          !_calls.pushCallAnswerRequested(provisionalCallId) &&
          _clock().difference(since) >= offlineEndAfter) {
        _handles.remove(provisionalCallId);
        _handleSystems.remove(provisionalCallId);
        _lastGoodRead.remove(provisionalCallId);
        if (await _calls.endPushCallOffline(provisionalCallId)) await _alerts.callEndedOffline(systemId: systemId);
      }
      return;
    }
    _lastGoodRead[provisionalCallId] = _clock();
    final item = items.where((i) => i.kind == 'incoming_call' && i.handle == handle).firstOrNull;
    _trace('call item ${item?.state ?? 'gone'}');
    if (item != null && item.isTestCall) {
      // A test call this phone asked for (#859): it rings, and the app
      // remembers that it came.
      _handles.remove(provisionalCallId);
      _handleSystems.remove(provisionalCallId);
      _lastGoodRead.remove(provisionalCallId);
      await _recordTestCallRang(handle);
      await _calls.ringTestCall(provisionalCallId, name: testCallName);
      return;
    }
    await _calls.resolvePushCall(
      provisionalCallId,
      callId: item?.itemId,
      state: item?.state ?? '',
      fromName: item?.fromName ?? '',
      fromNumber: item?.fromNumber ?? '',
    );
    if (!_calls.hasPushCall(provisionalCallId)) {
      _handles.remove(provisionalCallId);
      _lastGoodRead.remove(provisionalCallId);
    }
  }

  void _ensurePolling(String systemId) {
    if (_polls.containsKey(systemId) || _disposed) return;
    _polls[systemId] = Timer.periodic(ringPoll, (_) => unawaited(_poll(systemId)));
  }

  Future<void> _poll(String systemId) async {
    final ringing = _calls.pushCallsOf(systemId).keys.where(_handles.containsKey).toList(growable: false);
    if (ringing.isEmpty) {
      _polls.remove(systemId)?.cancel();
      return;
    }
    for (final provisional in ringing) {
      await _resolveCall(systemId, provisional);
    }
  }

  Future<void> _onAlertWake(tc.PushWakePayload payload) async {
    final target = await _systemFor(payload.serverId);
    if (target == null || _disposed) return;
    final (systemId, state) = target;
    final api = await _apiFor(systemId);
    if (api == null) return;
    List<PushItem> items;
    try {
      items = await api.pending(deviceId: state.deviceId, deviceCredential: state.credential, handle: payload.handle);
    } on ApiException {
      return;
    }
    for (final item in items) {
      if (item.handle != payload.handle) continue;
      switch (item.kind) {
        case 'message':
          await _alerts.message(systemId: systemId, conversationId: item.itemId);
        case 'voicemail':
          await _alerts.voicemail(systemId: systemId, messageId: item.itemId);
        case 'fax':
          await _alerts.fax(systemId: systemId, faxId: item.itemId);
      }
    }
  }

  Future<void> _declineOnServer(String systemId, String handle) async {
    final state = await _state(systemId);
    final api = await _apiFor(systemId);
    if (state == null || api == null) return;
    try {
      await api.decline(deviceId: state.deviceId, deviceCredential: state.credential, handle: handle);
      _trace('declined on the server');
    } on ApiException catch (e) {
      // The call stopped ringing meanwhile, or the network failed: the
      // server ends the wake when the call ends.
      _trace('decline: ${e.failure.name} ${e.status} ${e.code}');
    }
  }

  // ---- Test calls (#859) ----------------------------------------------------

  /// Asks [systemId] to ring this phone as a test after [testCallDelay].
  /// Throws [ApiException] with the server's sentence when it refuses
  /// (push off, no registration for calls, too soon).
  Future<void> sendTestCall(String systemId) async {
    final device = _calls.appDeviceOf(systemId);
    final api = await _apiFor(systemId);
    if (device == null || api == null) throw const ApiException(ApiFailure.network);
    final handle = await api.testCall(
      deviceId: device.deviceId,
      sipPassword: device.sipPassword,
      delaySeconds: testCallDelay.inSeconds,
    );
    final record = TestCallRecord(systemId: systemId, handle: handle, sendAt: _clock().add(testCallDelay));
    await _prefs.setString(testCallKey, jsonEncode(record.toJson()));
  }

  Future<TestCallRecord?> _testCall() async {
    try {
      final raw = await _prefs.getString(testCallKey);
      if (raw == null || raw.isEmpty) return null;
      final decoded = jsonDecode(raw);
      return decoded is Map<String, Object?> ? TestCallRecord.fromJson(decoded) : null;
    } on Object {
      return null;
    }
  }

  Future<void> _recordTestCallRang(String handle) async {
    final record = await _testCall();
    if (record == null || record.handle != handle || record.rang) return;
    await _prefs.setString(testCallKey, jsonEncode(record.copyWith(rang: true).toJson()));
  }

  /// What became of the last test call: null when there was none.
  Future<TestCallOutcome?> testCallOutcome() async {
    final record = await _testCall();
    if (record == null) return null;
    if (record.rang) return TestCallOutcome.rang;
    // A wake needs a few seconds through the relay and the push service.
    if (_clock().isBefore(record.sendAt.add(const Duration(seconds: 20)))) return TestCallOutcome.waiting;
    final state = await _state(record.systemId);
    final api = await _apiFor(record.systemId);
    if (state == null || api == null) return TestCallOutcome.lost;
    try {
      final items = await api.pending(
        deviceId: state.deviceId,
        deviceCredential: state.credential,
        handle: record.handle,
      );
      return switch (items.where((i) => i.handle == record.handle).firstOrNull?.state) {
        'test_failed' => TestCallOutcome.refused,
        'test_waiting' => TestCallOutcome.waiting,
        _ => TestCallOutcome.lost,
      };
    } on ApiException {
      return TestCallOutcome.unknown;
    }
  }

  Future<void> dispose() async {
    if (_disposed) return;
    _disposed = true;
    for (final timer in _polls.values) {
      timer.cancel();
    }
    _polls.clear();
    for (final timer in _late.values) {
      timer.cancel();
    }
    await _eventsSub?.cancel();
    await _devicesSub?.cancel();
    await _tokenChanges.close();
    await _reachChanges.close();
  }
}

/// What became of a test call (#859).
enum TestCallOutcome {
  /// The phone rang.
  rang,

  /// It is not due yet, or on its way.
  waiting,

  /// The relay or the push service refused it.
  refused,

  /// It left the phone system but never reached this phone.
  lost,

  /// The phone system could not be asked.
  unknown,
}

/// The last test call this phone asked for.
class TestCallRecord {
  const TestCallRecord({required this.systemId, required this.handle, required this.sendAt, this.rang = false});

  factory TestCallRecord.fromJson(Map<String, Object?> json) => TestCallRecord(
    systemId: json['system_id'] as String? ?? '',
    handle: json['handle'] as String? ?? '',
    sendAt: DateTime.tryParse(json['send_at'] as String? ?? '') ?? DateTime.fromMillisecondsSinceEpoch(0, isUtc: true),
    rang: json['rang'] as bool? ?? false,
  );

  final String systemId;
  final String handle;
  final DateTime sendAt;
  final bool rang;

  TestCallRecord copyWith({bool? rang}) =>
      TestCallRecord(systemId: systemId, handle: handle, sendAt: sendAt, rang: rang ?? this.rang);

  Map<String, Object?> toJson() => {
    'system_id': systemId,
    'handle': handle,
    'send_at': sendAt.toUtc().toIso8601String(),
    'rang': rang,
  };
}

/// A device credential as docs/push-relay.md asks: two independent random
/// 16-byte values, each in unpadded base64url.
String newDeviceCredential(Random random) {
  String part() =>
      base64Url.encode(List<int>.generate(16, (_) => random.nextInt(256), growable: false)).replaceAll('=', '');
  return part() + part();
}
