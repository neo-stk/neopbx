import 'dart:typed_data';

import 'package:meta/meta.dart';

/// Address kind for a call's remote party.
enum TelecomHandleType {
  phoneNumber,
  generic,
  email,
}

/// Reason a call ended, reported to the system call manager.
enum TelecomEndReason {
  remoteEnded,
  localEnded,
  answeredElsewhere,
  declined,
  declinedElsewhere,
  unanswered,
  failed,
}

/// Audio output and input route kind during a call.
enum TelecomAudioRouteType {
  earpiece,
  speaker,
  bluetooth,
  wired,
  car,
  unknown,
}

/// A tone of a call that the phone plays itself, on the call's own audio
/// stream (ITU-T E.180, the German values: 425 Hz).
enum CallTone {
  /// The other side rings: 1 s on, 4 s off, until stopped.
  ringback,

  /// The other side is busy: 480 ms on, 480 ms off, until stopped.
  busy,

  /// A second call waits: two short beeps every 5 s, until stopped.
  callWaiting,

  /// The call ended: three short beeps, once.
  ended,
}

/// Push payload kind received from the NeoPBX push relay.
enum PushWakeKind {
  incomingCall,
  callEndedElsewhere,
  alert,
}

/// Configuration for the platform call manager (CallKit / PhoneAccount).
bool _sameList(List<String>? a, List<String>? b) {
  if (a == null || b == null) return a == b;
  if (a.length != b.length) return false;
  for (var i = 0; i < a.length; i++) {
    if (a[i] != b[i]) return false;
  }
  return true;
}

@immutable
class TelecomConfig {
  const TelecomConfig({
    this.appName = 'NeoPBX',
    this.maxCallGroups = 2,
    this.maxCallsPerCallGroup = 2,
    this.supportsVideo = true,
    this.includesCallsInRecents = true,
    this.ringtoneSound,
    this.iconAssetName,
    this.provisionalCallerName = 'Incoming call',
    this.carSupportEnabled = true,
    this.pushServerIds,
    this.leftPushServerIds,
  }) : assert(maxCallGroups >= 1 && maxCallGroups <= 2),
       assert(maxCallsPerCallGroup >= 1 && maxCallsPerCallGroup <= 2);

  final String appName;
  final int maxCallGroups;
  final int maxCallsPerCallGroup;
  final bool supportsVideo;
  final bool includesCallsInRecents;
  final String? ringtoneSound;
  final String? iconAssetName;
  final String provisionalCallerName;
  final bool carSupportEnabled;

  /// The relay's ids of the phone systems signed in on this phone. A call
  /// push for another id (a phone system the phone left) rings nothing; iOS
  /// must report every VoIP push to CallKit, so its call ends as it is
  /// reported. Null keeps the last list.
  final List<String>? pushServerIds;

  /// Not null: [pushServerIds] come to the last list instead of replacing it,
  /// as the app can't tell yet whether all of that one still count, and these
  /// leave it. A phone without a list rings for all and stays without one.
  final List<String>? leftPushServerIds;

  @override
  bool operator ==(Object other) {
    return identical(this, other) ||
        other is TelecomConfig &&
            _sameList(other.pushServerIds, pushServerIds) &&
            _sameList(other.leftPushServerIds, leftPushServerIds) &&
            other.appName == appName &&
            other.maxCallGroups == maxCallGroups &&
            other.maxCallsPerCallGroup == maxCallsPerCallGroup &&
            other.supportsVideo == supportsVideo &&
            other.includesCallsInRecents == includesCallsInRecents &&
            other.ringtoneSound == ringtoneSound &&
            other.iconAssetName == iconAssetName &&
            other.provisionalCallerName == provisionalCallerName &&
            other.carSupportEnabled == carSupportEnabled;
  }

  @override
  int get hashCode => Object.hash(
    appName,
    maxCallGroups,
    maxCallsPerCallGroup,
    supportsVideo,
    includesCallsInRecents,
    ringtoneSound,
    iconAssetName,
    provisionalCallerName,
    carSupportEnabled,
    pushServerIds == null ? null : Object.hashAll(pushServerIds!),
    leftPushServerIds == null ? null : Object.hashAll(leftPushServerIds!),
  );
}

/// Parameters for reporting an incoming call to the system.
@immutable
class IncomingCallRequest {
  const IncomingCallRequest({
    required this.callId,
    required this.handle,
    this.handleType = TelecomHandleType.phoneNumber,
    this.displayName,
    this.hasVideo = false,
    this.serverId,
  });

  final String callId;
  final String handle;
  final TelecomHandleType handleType;
  final String? displayName;
  final bool hasVideo;
  final String? serverId;

  @override
  bool operator ==(Object other) {
    return identical(this, other) ||
        other is IncomingCallRequest &&
            other.callId == callId &&
            other.handle == handle &&
            other.handleType == handleType &&
            other.displayName == displayName &&
            other.hasVideo == hasVideo &&
            other.serverId == serverId;
  }

  @override
  int get hashCode =>
      Object.hash(callId, handle, handleType, displayName, hasVideo, serverId);
}

/// Parameters for starting an outgoing call in the system call manager.
@immutable
class OutgoingCallRequest {
  const OutgoingCallRequest({
    required this.callId,
    required this.handle,
    this.handleType = TelecomHandleType.phoneNumber,
    this.displayName,
    this.hasVideo = false,
    this.serverId,
    this.goesOnWhenRefused = false,
  });

  final String callId;
  final String handle;
  final TelecomHandleType handleType;
  final String? displayName;
  final bool hasVideo;
  final String? serverId;

  /// The call goes on when Android's call system refuses it: no
  /// [CallEndedEvent] comes for that, and the call keeps the sound, the
  /// notification and the service that carries it in the background. Nor does
  /// it end because nobody answers it for long.
  final bool goesOnWhenRefused;

  @override
  bool operator ==(Object other) {
    return identical(this, other) ||
        other is OutgoingCallRequest &&
            other.callId == callId &&
            other.handle == handle &&
            other.handleType == handleType &&
            other.displayName == displayName &&
            other.hasVideo == hasVideo &&
            other.serverId == serverId &&
            other.goesOnWhenRefused == goesOnWhenRefused;
  }

  @override
  int get hashCode => Object.hash(
    callId,
    handle,
    handleType,
    displayName,
    hasVideo,
    serverId,
    goesOnWhenRefused,
  );
}

/// Metadata update for an existing call (for example filling in caller name).
@immutable
class CallUpdate {
  const CallUpdate({
    required this.callId,
    this.displayName,
    this.handle,
    this.handleType,
    this.hasVideo,
    this.supportsHolding,
    this.supportsGrouping,
    this.supportsDtmf,
    this.picture,
    this.goesOnWhenRefused,
  });

  final String callId;
  final String? displayName;
  final String? handle;
  final TelecomHandleType? handleType;
  final bool? hasVideo;
  final bool? supportsHolding;
  final bool? supportsGrouping;
  final bool? supportsDtmf;

  /// The caller's picture (PNG or JPEG, about 96 px): Android shows it in
  /// the call notification; CallKit takes none.
  final Uint8List? picture;

  /// As in [OutgoingCallRequest], for a call the phone's call system started
  /// itself (a car, a watch, its call list).
  final bool? goesOnWhenRefused;

  @override
  bool operator ==(Object other) {
    return identical(this, other) ||
        other is CallUpdate &&
            other.callId == callId &&
            other.displayName == displayName &&
            other.handle == handle &&
            other.handleType == handleType &&
            other.hasVideo == hasVideo &&
            other.supportsHolding == supportsHolding &&
            other.supportsGrouping == supportsGrouping &&
            other.supportsDtmf == supportsDtmf &&
            identical(other.picture, picture) &&
            other.goesOnWhenRefused == goesOnWhenRefused;
  }

  @override
  int get hashCode => Object.hash(
    callId,
    displayName,
    handle,
    handleType,
    hasVideo,
    supportsHolding,
    supportsGrouping,
    supportsDtmf,
    picture,
    goesOnWhenRefused,
  );
}

/// One audio route the user can select during a call.
@immutable
class AudioRoute {
  const AudioRoute({
    required this.id,
    required this.name,
    required this.type,
    required this.isCurrent,
  });

  final String id;
  final String name;
  final TelecomAudioRouteType type;
  final bool isCurrent;

  AudioRoute copyWith({bool? isCurrent}) {
    return AudioRoute(
      id: id,
      name: name,
      type: type,
      isCurrent: isCurrent ?? this.isCurrent,
    );
  }

  @override
  bool operator ==(Object other) {
    return identical(this, other) ||
        other is AudioRoute &&
            other.id == id &&
            other.name == name &&
            other.type == type &&
            other.isCurrent == isCurrent;
  }

  @override
  int get hashCode => Object.hash(id, name, type, isCurrent);
}

/// Wake payload from the push relay (opaque handle, server id and kind).
@immutable
class PushWakePayload {
  const PushWakePayload({
    required this.handle,
    required this.serverId,
    required this.kind,
    this.callId,
    this.alreadyEnded = false,
    this.hasVideo = false,
  });

  final String handle;
  final String serverId;
  final PushWakeKind kind;
  final String? callId;
  final bool alreadyEnded;
  final bool hasVideo;

  @override
  bool operator ==(Object other) {
    return identical(this, other) ||
        other is PushWakePayload &&
            other.handle == handle &&
            other.serverId == serverId &&
            other.kind == kind &&
            other.callId == callId &&
            other.alreadyEnded == alreadyEnded &&
            other.hasVideo == hasVideo;
  }

  @override
  int get hashCode =>
      Object.hash(handle, serverId, kind, callId, alreadyEnded, hasVideo);
}

/// Device push tokens reported by the host platform.
@immutable
class PushTokens {
  const PushTokens({
    this.voipToken,
    this.alertToken,
    this.fcmToken,
    required this.pushCompiledIn,
  });

  final String? voipToken;
  final String? alertToken;
  final String? fcmToken;
  final bool pushCompiledIn;

  @override
  bool operator ==(Object other) {
    return identical(this, other) ||
        other is PushTokens &&
            other.voipToken == voipToken &&
            other.alertToken == alertToken &&
            other.fcmToken == fcmToken &&
            other.pushCompiledIn == pushCompiledIn;
  }

  @override
  int get hashCode =>
      Object.hash(voipToken, alertToken, fcmToken, pushCompiledIn);
}

/// Runtime permission and OS restriction state relevant to calling.
@immutable
class TelecomPermissionsStatus {
  const TelecomPermissionsStatus({
    required this.notificationsGranted,
    required this.fullScreenIntentGranted,
    required this.bluetoothConnectGranted,
    required this.batteryOptimizationRestricted,
    required this.phoneAccountEnabled,
    required this.pushCompiledIn,
  });

  final bool notificationsGranted;
  final bool fullScreenIntentGranted;
  final bool bluetoothConnectGranted;
  final bool batteryOptimizationRestricted;
  final bool phoneAccountEnabled;
  final bool pushCompiledIn;

  @override
  bool operator ==(Object other) {
    return identical(this, other) ||
        other is TelecomPermissionsStatus &&
            other.notificationsGranted == notificationsGranted &&
            other.fullScreenIntentGranted == fullScreenIntentGranted &&
            other.bluetoothConnectGranted == bluetoothConnectGranted &&
            other.batteryOptimizationRestricted ==
                batteryOptimizationRestricted &&
            other.phoneAccountEnabled == phoneAccountEnabled &&
            other.pushCompiledIn == pushCompiledIn;
  }

  @override
  int get hashCode => Object.hash(
    notificationsGranted,
    fullScreenIntentGranted,
    bluetoothConnectGranted,
    batteryOptimizationRestricted,
    phoneAccountEnabled,
    pushCompiledIn,
  );
}

/// Error raised by telecom operations.
class TelecomException implements Exception {
  const TelecomException(this.code, this.message);

  final String code;
  final String message;

  @override
  String toString() => 'TelecomException($code): $message';
}
