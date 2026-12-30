import 'package:pigeon/pigeon.dart';

// Run from apps/mobile/packages/telecom:
//   dart run pigeon --input pigeon/messages.dart

@ConfigurePigeon(
  PigeonOptions(
    dartPackageName: 'telecom',
    dartOut: 'lib/src/messages.g.dart',
    kotlinOut: 'android/src/main/kotlin/org/neopbx/telecom/Messages.g.kt',
    kotlinOptions: KotlinOptions(package: 'org.neopbx.telecom'),
    swiftOut: [
      'ios/telecom/Sources/telecom/Messages.g.swift',
    ],
  ),
)
enum WireHandleType {
  phoneNumber,
  generic,
  email,
}

enum WireEndReason {
  remoteEnded,
  localEnded,
  answeredElsewhere,
  declined,
  declinedElsewhere,
  unanswered,
  failed,
}

enum WireAudioRouteType {
  earpiece,
  speaker,
  bluetooth,
  wired,
  car,
  unknown,
}

enum WirePushWakeKind {
  incomingCall,
  callEndedElsewhere,
  alert,
}

class WireTelecomConfig {
  WireTelecomConfig({
    required this.appName,
    required this.maxCallGroups,
    required this.maxCallsPerCallGroup,
    required this.supportsVideo,
    required this.includesCallsInRecents,
    this.ringtoneSound,
    this.iconAssetName,
    required this.provisionalCallerName,
    required this.carSupportEnabled,
    this.pushServerIds,
    this.leftPushServerIds,
  });

  final String appName;
  final int maxCallGroups;
  final int maxCallsPerCallGroup;
  final bool supportsVideo;
  final bool includesCallsInRecents;
  final String? ringtoneSound;
  final String? iconAssetName;
  final String provisionalCallerName;
  final bool carSupportEnabled;

  /// The relay's ids of the phone systems signed in on this phone; null
  /// keeps the last list. Android rings no call push for another id.
  final List<String>? pushServerIds;

  /// Not null: [pushServerIds] come to the last list instead of replacing it,
  /// and these leave it. A phone without a list stays without one.
  final List<String>? leftPushServerIds;
}

class WireIncomingCallRequest {
  WireIncomingCallRequest({
    required this.callId,
    required this.handle,
    required this.handleType,
    this.displayName,
    required this.hasVideo,
    this.serverId,
  });

  final String callId;
  final String handle;
  final WireHandleType handleType;
  final String? displayName;
  final bool hasVideo;
  final String? serverId;
}

class WireOutgoingCallRequest {
  WireOutgoingCallRequest({
    required this.callId,
    required this.handle,
    required this.handleType,
    this.displayName,
    required this.hasVideo,
    this.serverId,
    this.goesOnWhenRefused = false,
  });

  final String callId;
  final String handle;
  final WireHandleType handleType;
  final String? displayName;
  final bool hasVideo;
  final String? serverId;

  /// The call goes on when Android's call system refuses it: it keeps the
  /// sound, the notification and the service that carries it in the background.
  final bool goesOnWhenRefused;
}

class WireCallUpdate {
  WireCallUpdate({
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
  final WireHandleType? handleType;
  final bool? hasVideo;
  final bool? supportsHolding;
  final bool? supportsGrouping;
  final bool? supportsDtmf;

  /// The caller's picture (PNG or JPEG, about 96 px) for the call
  /// notification; Android shows it, CallKit takes none.
  final Uint8List? picture;

  /// As in [WireOutgoingCallRequest], for a call the system started itself.
  final bool? goesOnWhenRefused;
}

class WireAudioRoute {
  WireAudioRoute({
    required this.id,
    required this.name,
    required this.type,
    required this.isCurrent,
  });

  final String id;
  final String name;
  final WireAudioRouteType type;
  final bool isCurrent;
}

class WirePushWakePayload {
  WirePushWakePayload({
    required this.handle,
    required this.serverId,
    required this.kind,
    this.callId,
    required this.alreadyEnded,
    required this.hasVideo,
  });

  final String handle;
  final String serverId;
  final WirePushWakeKind kind;
  final String? callId;
  final bool alreadyEnded;
  final bool hasVideo;
}

class WirePushTokens {
  WirePushTokens({
    this.voipToken,
    this.alertToken,
    this.fcmToken,
    required this.pushCompiledIn,
  });

  final String? voipToken;
  final String? alertToken;
  final String? fcmToken;
  final bool pushCompiledIn;
}

class WirePermissionsStatus {
  WirePermissionsStatus({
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
}

@HostApi()
abstract class TelecomHostApi {
  @async
  void configure(WireTelecomConfig config);

  @async
  void reportIncomingCall(WireIncomingCallRequest request);

  @async
  void startOutgoingCall(WireOutgoingCallRequest request);

  @async
  void updateCall(WireCallUpdate update);

  @async
  void reportOutgoingCallConnecting(String callId);

  @async
  void reportCallConnected(String callId);

  @async
  void setHeld(String callId, bool held);

  @async
  void setMuted(String callId, bool muted);

  @async
  void swapCalls(String activeCallId, String heldCallId);

  @async
  void groupCalls(String callId, String groupWithCallId);

  @async
  void endCall(String callId, WireEndReason reason);

  @async
  List<WireAudioRoute> getAudioRoutes();

  @async
  WireAudioRoute? getCurrentAudioRoute();

  @async
  void setAudioRoute(String routeId);

  @async
  void setProximityEnabled(bool enabled);

  @async
  WirePushTokens registerForPush();

  @async
  void simulatePush(WirePushWakePayload payload);

  @async
  WirePermissionsStatus getPermissionsStatus();

  @async
  WirePermissionsStatus requestPermissions();

  @async
  void openBatteryOptimizationSettings();

  @async
  void openFullScreenIntentSettings();
}

@FlutterApi()
abstract class TelecomFlutterApi {
  void onCallAnswered(String callId);

  void onCallEnded(String callId, WireEndReason reason);

  void onCallHeld(String callId, bool held);

  void onCallMuted(String callId, bool muted);

  void onCallDtmf(String callId, String digits);

  void onCallsGrouped(String callId, String? groupWithCallId);

  void onCallsSwapped(String activeCallId, String heldCallId);

  void onOutgoingCallStarted(String callId, String handle, bool hasVideo);

  void onAudioSessionStateChanged(bool active);

  void onAudioRoutesChanged(
    List<WireAudioRoute> routes,
    WireAudioRoute? current,
  );

  void onProximityChanged(bool isNear);

  void onPushTokensChanged(WirePushTokens tokens);

  void onPushWakeReceived(
    WirePushWakePayload payload,
    String? provisionalCallId,
  );
}
