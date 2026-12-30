import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart';

import 'events.dart';
import 'messages.g.dart';
import 'telecom.dart';
import 'types.dart';

/// Platform implementation backed by Pigeon channels to Swift and Kotlin.
class PlatformTelecom implements Telecom {
  PlatformTelecom({
    TelecomHostApi? hostApi,
    BinaryMessenger? binaryMessenger,
    String messageChannelSuffix = '',
  }) : _hostApi =
           hostApi ??
           TelecomHostApi(
             binaryMessenger: binaryMessenger,
             messageChannelSuffix: messageChannelSuffix,
           ),
       _binaryMessenger = binaryMessenger,
       _messageChannelSuffix = messageChannelSuffix {
    _flutterApiHandler = _TelecomFlutterApiHandler(_emit);
    TelecomFlutterApi.setUp(
      _flutterApiHandler,
      binaryMessenger: _binaryMessenger,
      messageChannelSuffix: _messageChannelSuffix,
    );
    // Android sends events only once Dart listens (TelecomPlugin.kt).
    unawaited(_listen());
  }

  Future<void> _listen() async {
    try {
      await _androidChannel.invokeMethod<void>('listen');
    } on MissingPluginException {
      // iOS delivers events as soon as its engine runs.
    } on PlatformException {
      // A host without the Android plugin.
    }
  }

  final TelecomHostApi _hostApi;
  final BinaryMessenger? _binaryMessenger;
  final String _messageChannelSuffix;
  final StreamController<TelecomEvent> _eventsController =
      StreamController<TelecomEvent>.broadcast();
  late final _TelecomFlutterApiHandler _flutterApiHandler;
  bool _disposed = false;

  @override
  Stream<TelecomEvent> get events => _eventsController.stream;

  void _emit(TelecomEvent event) {
    if (!_disposed && !_eventsController.isClosed) {
      _eventsController.add(event);
    }
  }

  Future<T> _guard<T>(Future<T> Function() action) async {
    try {
      return await action();
    } on PlatformException catch (error) {
      throw TelecomException(error.code, error.message ?? error.code);
    }
  }

  @override
  Future<void> configure(TelecomConfig config) {
    return _guard(
      () => _hostApi.configure(
        WireTelecomConfig(
          appName: config.appName,
          maxCallGroups: config.maxCallGroups,
          maxCallsPerCallGroup: config.maxCallsPerCallGroup,
          supportsVideo: config.supportsVideo,
          includesCallsInRecents: config.includesCallsInRecents,
          ringtoneSound: config.ringtoneSound,
          iconAssetName: config.iconAssetName,
          provisionalCallerName: config.provisionalCallerName,
          carSupportEnabled: config.carSupportEnabled,
          pushServerIds: config.pushServerIds,
          keepsPushServerIds: config.keepsPushServerIds,
        ),
      ),
    );
  }

  @override
  Future<void> reportIncomingCall(IncomingCallRequest request) {
    return _guard(
      () => _hostApi.reportIncomingCall(
        WireIncomingCallRequest(
          callId: request.callId,
          handle: request.handle,
          handleType: _toWireHandleType(request.handleType),
          displayName: request.displayName,
          hasVideo: request.hasVideo,
          serverId: request.serverId,
        ),
      ),
    );
  }

  @override
  Future<void> startOutgoingCall(OutgoingCallRequest request) {
    return _guard(
      () => _hostApi.startOutgoingCall(
        WireOutgoingCallRequest(
          callId: request.callId,
          handle: request.handle,
          handleType: _toWireHandleType(request.handleType),
          displayName: request.displayName,
          hasVideo: request.hasVideo,
          serverId: request.serverId,
          goesOnWhenRefused: request.goesOnWhenRefused,
        ),
      ),
    );
  }

  @override
  Future<void> updateCall(CallUpdate update) {
    return _guard(
      () => _hostApi.updateCall(
        WireCallUpdate(
          callId: update.callId,
          displayName: update.displayName,
          handle: update.handle,
          handleType: update.handleType == null
              ? null
              : _toWireHandleType(update.handleType!),
          hasVideo: update.hasVideo,
          supportsHolding: update.supportsHolding,
          supportsGrouping: update.supportsGrouping,
          supportsDtmf: update.supportsDtmf,
          picture: update.picture,
          goesOnWhenRefused: update.goesOnWhenRefused,
        ),
      ),
    );
  }

  @override
  Future<void> reportOutgoingCallConnecting(String callId) {
    return _guard(() => _hostApi.reportOutgoingCallConnecting(callId));
  }

  @override
  Future<void> reportCallConnected(String callId) {
    return _guard(() => _hostApi.reportCallConnected(callId));
  }

  @override
  Future<void> setHeld(String callId, {required bool held}) {
    return _guard(() => _hostApi.setHeld(callId, held));
  }

  @override
  Future<void> setMuted(String callId, {required bool muted}) {
    return _guard(() => _hostApi.setMuted(callId, muted));
  }

  @override
  Future<void> swapCalls({
    required String activeCallId,
    required String heldCallId,
  }) {
    return _guard(() => _hostApi.swapCalls(activeCallId, heldCallId));
  }

  @override
  Future<void> groupCalls({
    required String callId,
    required String groupWithCallId,
  }) {
    return _guard(() => _hostApi.groupCalls(callId, groupWithCallId));
  }

  @override
  Future<void> endCall(String callId, {required TelecomEndReason reason}) {
    return _guard(() => _hostApi.endCall(callId, _toWireEndReason(reason)));
  }

  @override
  Future<List<AudioRoute>> getAudioRoutes() async {
    final routes = await _guard(_hostApi.getAudioRoutes);
    return routes.map(_fromWireAudioRoute).toList(growable: false);
  }

  @override
  Future<AudioRoute?> getCurrentAudioRoute() async {
    final route = await _guard(_hostApi.getCurrentAudioRoute);
    return route == null ? null : _fromWireAudioRoute(route);
  }

  @override
  Future<void> setAudioRoute(String routeId) {
    return _guard(() => _hostApi.setAudioRoute(routeId));
  }

  @override
  Future<void> setProximityEnabled(bool enabled) {
    return _guard(() => _hostApi.setProximityEnabled(enabled));
  }

  @override
  Future<PushTokens> registerForPush() async {
    final tokens = await _guard(_hostApi.registerForPush);
    return _fromWirePushTokens(tokens);
  }

  @override
  Future<void> simulatePush(PushWakePayload payload) {
    return _guard(
      () => _hostApi.simulatePush(
        WirePushWakePayload(
          handle: payload.handle,
          serverId: payload.serverId,
          kind: _toWirePushWakeKind(payload.kind),
          callId: payload.callId,
          alreadyEnded: payload.alreadyEnded,
          hasVideo: payload.hasVideo,
        ),
      ),
    );
  }

  @override
  Future<TelecomPermissionsStatus> getPermissionsStatus() async {
    final status = await _guard(_hostApi.getPermissionsStatus);
    return _fromWirePermissionsStatus(status);
  }

  @override
  Future<TelecomPermissionsStatus> requestPermissions() async {
    final status = await _guard(_hostApi.requestPermissions);
    return _fromWirePermissionsStatus(status);
  }

  @override
  Future<void> openBatteryOptimizationSettings() {
    return _guard(_hostApi.openBatteryOptimizationSettings);
  }

  @override
  Future<void> openFullScreenIntentSettings() {
    return _guard(_hostApi.openFullScreenIntentSettings);
  }

  MethodChannel get _androidChannel => MethodChannel(
    'org.neopbx.telecom/android',
    const StandardMethodCodec(),
    _binaryMessenger,
  );

  @override
  Future<void> setRingPreferences({
    String? soundPath,
    required bool vibrate,
  }) async {
    try {
      await _androidChannel.invokeMethod<void>(
        'setRingPreferences',
        <String, Object?>{'soundPath': soundPath, 'vibrate': vibrate},
      );
    } on MissingPluginException {
      // iOS: CallKit rings with the configured sound.
    }
  }

  /// The call's tones: Android's channel, or on iOS the tone player on the
  /// session CallKit activated (#796).
  MethodChannel get _toneChannel => defaultTargetPlatform == TargetPlatform.iOS
      ? MethodChannel('org.neopbx.telecom/tones', const StandardMethodCodec(), _binaryMessenger)
      : _androidChannel;

  @override
  Future<bool> playCallTone(CallTone tone) async {
    try {
      final played = await _toneChannel.invokeMethod<bool>(
        'playTone',
        <String, Object?>{'tone': _toneName(tone)},
      );
      return played ?? false;
    } on MissingPluginException {
      return false;
    } on PlatformException {
      return false;
    }
  }

  @override
  Future<void> stopCallTone() async {
    try {
      await _toneChannel.invokeMethod<void>('stopTone');
    } on MissingPluginException {
      // No native tone player on this platform.
    }
  }

  /// Where the wakes Dart may have missed wait: Android's channel, or the
  /// iPhone's (#872).
  MethodChannel get _wakeChannel => defaultTargetPlatform == TargetPlatform.iOS
      ? MethodChannel('org.neopbx.telecom/wakes', const StandardMethodCodec(), _binaryMessenger)
      : _androidChannel;

  @override
  Future<List<PushWakeReceivedEvent>> takeRecentWakes() async {
    try {
      final raw = await _wakeChannel.invokeListMethod<Object?>(
        'takeRecentWakes',
      );
      return [
        for (final item in raw ?? const <Object?>[])
          if (item is Map &&
              item['handle'] is String &&
              item['serverId'] is String)
            PushWakeReceivedEvent(
              payload: PushWakePayload(
                handle: item['handle'] as String,
                serverId: item['serverId'] as String,
                kind: switch (item['kind']) {
                  'INCOMING_CALL' => PushWakeKind.incomingCall,
                  'CALL_ENDED_ELSEWHERE' => PushWakeKind.callEndedElsewhere,
                  _ => PushWakeKind.alert,
                },
                hasVideo: item['hasVideo'] == true,
              ),
              provisionalCallId: item['provisionalCallId'] as String?,
            ),
      ];
    } on MissingPluginException {
      return const <PushWakeReceivedEvent>[];
    } on PlatformException {
      return const <PushWakeReceivedEvent>[];
    }
  }

  @override
  Future<List<String>> callDiagnostics() async {
    try {
      final lines = await _androidChannel.invokeListMethod<String>(
        'diagnostics',
      );
      return lines ?? const <String>[];
    } on MissingPluginException {
      return const <String>[];
    }
  }

  @override
  Future<void> setLabels(Map<String, String> labels) async {
    try {
      await _androidChannel.invokeMethod<void>('setLabels', labels);
    } on MissingPluginException {
      // iOS: CallKit shows its own texts.
    }
  }

  @override
  Future<void> playDtmf(String key) async {
    try {
      await _androidChannel.invokeMethod<void>('playDtmf', <String, Object?>{'key': key});
    } on MissingPluginException {
      // iOS: no local key tones.
    }
  }

  static String _toneName(CallTone tone) => switch (tone) {
    CallTone.ringback => 'RINGBACK',
    CallTone.busy => 'BUSY',
    CallTone.callWaiting => 'CALL_WAITING',
    CallTone.ended => 'ENDED',
  };

  @override
  Future<void> dispose() async {
    if (_disposed) {
      return;
    }
    _disposed = true;
    TelecomFlutterApi.setUp(
      null,
      binaryMessenger: _binaryMessenger,
      messageChannelSuffix: _messageChannelSuffix,
    );
    await _eventsController.close();
  }
}

class _TelecomFlutterApiHandler extends TelecomFlutterApi {
  _TelecomFlutterApiHandler(this._emit);

  final void Function(TelecomEvent event) _emit;

  @override
  void onCallAnswered(String callId) {
    _emit(CallAnsweredEvent(callId));
  }

  @override
  void onCallEnded(String callId, WireEndReason reason) {
    _emit(CallEndedEvent(callId, _fromWireEndReason(reason)));
  }

  @override
  void onCallHeld(String callId, bool held) {
    _emit(CallHeldEvent(callId, held: held));
  }

  @override
  void onCallMuted(String callId, bool muted) {
    _emit(CallMutedEvent(callId, muted: muted));
  }

  @override
  void onCallDtmf(String callId, String digits) {
    _emit(CallDtmfEvent(callId, digits));
  }

  @override
  void onCallsGrouped(String callId, String? groupWithCallId) {
    _emit(CallsGroupedEvent(callId, groupWithCallId: groupWithCallId));
  }

  @override
  void onCallsSwapped(String activeCallId, String heldCallId) {
    _emit(
      CallsSwappedEvent(activeCallId: activeCallId, heldCallId: heldCallId),
    );
  }

  @override
  void onOutgoingCallStarted(String callId, String handle, bool hasVideo) {
    _emit(
      OutgoingCallStartedEvent(
        callId: callId,
        handle: handle,
        hasVideo: hasVideo,
      ),
    );
  }

  @override
  void onAudioSessionStateChanged(bool active) {
    _emit(AudioSessionStateEvent(active: active));
  }

  @override
  void onAudioRoutesChanged(
    List<WireAudioRoute> routes,
    WireAudioRoute? current,
  ) {
    _emit(
      AudioRoutesChangedEvent(
        routes: routes.map(_fromWireAudioRoute).toList(growable: false),
        current: current == null ? null : _fromWireAudioRoute(current),
      ),
    );
  }

  @override
  void onProximityChanged(bool isNear) {
    _emit(ProximityChangedEvent(isNear: isNear));
  }

  @override
  void onPushTokensChanged(WirePushTokens tokens) {
    _emit(PushTokensChangedEvent(_fromWirePushTokens(tokens)));
  }

  @override
  void onPushWakeReceived(
    WirePushWakePayload payload,
    String? provisionalCallId,
  ) {
    _emit(
      PushWakeReceivedEvent(
        payload: _fromWirePushWakePayload(payload),
        provisionalCallId: provisionalCallId,
      ),
    );
  }
}

WireHandleType _toWireHandleType(TelecomHandleType value) {
  return switch (value) {
    TelecomHandleType.phoneNumber => WireHandleType.phoneNumber,
    TelecomHandleType.generic => WireHandleType.generic,
    TelecomHandleType.email => WireHandleType.email,
  };
}

WireEndReason _toWireEndReason(TelecomEndReason value) {
  return switch (value) {
    TelecomEndReason.remoteEnded => WireEndReason.remoteEnded,
    TelecomEndReason.localEnded => WireEndReason.localEnded,
    TelecomEndReason.answeredElsewhere => WireEndReason.answeredElsewhere,
    TelecomEndReason.declined => WireEndReason.declined,
    TelecomEndReason.declinedElsewhere => WireEndReason.declinedElsewhere,
    TelecomEndReason.unanswered => WireEndReason.unanswered,
    TelecomEndReason.failed => WireEndReason.failed,
  };
}

TelecomEndReason _fromWireEndReason(WireEndReason value) {
  return switch (value) {
    WireEndReason.remoteEnded => TelecomEndReason.remoteEnded,
    WireEndReason.localEnded => TelecomEndReason.localEnded,
    WireEndReason.answeredElsewhere => TelecomEndReason.answeredElsewhere,
    WireEndReason.declined => TelecomEndReason.declined,
    WireEndReason.declinedElsewhere => TelecomEndReason.declinedElsewhere,
    WireEndReason.unanswered => TelecomEndReason.unanswered,
    WireEndReason.failed => TelecomEndReason.failed,
  };
}

TelecomAudioRouteType _fromWireAudioRouteType(WireAudioRouteType value) {
  return switch (value) {
    WireAudioRouteType.earpiece => TelecomAudioRouteType.earpiece,
    WireAudioRouteType.speaker => TelecomAudioRouteType.speaker,
    WireAudioRouteType.bluetooth => TelecomAudioRouteType.bluetooth,
    WireAudioRouteType.wired => TelecomAudioRouteType.wired,
    WireAudioRouteType.car => TelecomAudioRouteType.car,
    WireAudioRouteType.unknown => TelecomAudioRouteType.unknown,
  };
}

AudioRoute _fromWireAudioRoute(WireAudioRoute value) {
  return AudioRoute(
    id: value.id,
    name: value.name,
    type: _fromWireAudioRouteType(value.type),
    isCurrent: value.isCurrent,
  );
}

WirePushWakeKind _toWirePushWakeKind(PushWakeKind value) {
  return switch (value) {
    PushWakeKind.incomingCall => WirePushWakeKind.incomingCall,
    PushWakeKind.callEndedElsewhere => WirePushWakeKind.callEndedElsewhere,
    PushWakeKind.alert => WirePushWakeKind.alert,
  };
}

PushWakeKind _fromWirePushWakeKind(WirePushWakeKind value) {
  return switch (value) {
    WirePushWakeKind.incomingCall => PushWakeKind.incomingCall,
    WirePushWakeKind.callEndedElsewhere => PushWakeKind.callEndedElsewhere,
    WirePushWakeKind.alert => PushWakeKind.alert,
  };
}

PushWakePayload _fromWirePushWakePayload(WirePushWakePayload value) {
  return PushWakePayload(
    handle: value.handle,
    serverId: value.serverId,
    kind: _fromWirePushWakeKind(value.kind),
    callId: value.callId,
    alreadyEnded: value.alreadyEnded,
    hasVideo: value.hasVideo,
  );
}

PushTokens _fromWirePushTokens(WirePushTokens value) {
  return PushTokens(
    voipToken: value.voipToken,
    alertToken: value.alertToken,
    fcmToken: value.fcmToken,
    pushCompiledIn: value.pushCompiledIn,
  );
}

TelecomPermissionsStatus _fromWirePermissionsStatus(
  WirePermissionsStatus value,
) {
  return TelecomPermissionsStatus(
    notificationsGranted: value.notificationsGranted,
    fullScreenIntentGranted: value.fullScreenIntentGranted,
    bluetoothConnectGranted: value.bluetoothConnectGranted,
    batteryOptimizationRestricted: value.batteryOptimizationRestricted,
    phoneAccountEnabled: value.phoneAccountEnabled,
    pushCompiledIn: value.pushCompiledIn,
  );
}
