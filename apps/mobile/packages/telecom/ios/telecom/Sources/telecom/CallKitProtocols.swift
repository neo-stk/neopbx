import AVFAudio
import CallKit
import Foundation

/// Errors thrown by the iOS telecom manager.
enum TelecomNativeError: Error, Equatable {
  case callNotFound(String)
  case callLimitReached(Int)
  case routeNotFound(String)
  case invalidCallState(String)
  case providerError(String)

  var code: String {
    switch self {
    case .callNotFound:
      return "call_not_found"
    case .callLimitReached:
      return "call_limit_reached"
    case .routeNotFound:
      return "route_not_found"
    case .invalidCallState:
      return "invalid_call_state"
    case .providerError:
      return "provider_error"
    }
  }

  var message: String {
    switch self {
    case .callNotFound(let id):
      return "No active call with id \(id)"
    case .callLimitReached(let limit):
      return "Maximum of \(limit) active call group(s) reached"
    case .routeNotFound(let id):
      return "Unknown audio route \(id)"
    case .invalidCallState(let detail):
      return detail
    case .providerError(let detail):
      return detail
    }
  }

  func toPigeonError() -> PigeonError {
    PigeonError(code: code, message: message, details: nil)
  }
}

/// Callbacks delivered by a CallKit provider implementation to [TelecomCallManager].
@MainActor
protocol CallKitProviderEventDelegate: AnyObject {
  func providerDidReset()
  func providerPerformStartCall(
    uuid: UUID,
    handle: String,
    hasVideo: Bool,
    fulfill: @escaping () -> Void,
    fail: @escaping () -> Void
  )
  func providerPerformAnswerCall(
    uuid: UUID,
    fulfill: @escaping () -> Void,
    fail: @escaping () -> Void
  )
  func providerPerformEndCall(
    uuid: UUID,
    fulfill: @escaping () -> Void,
    fail: @escaping () -> Void
  )
  func providerPerformSetHeld(
    uuid: UUID,
    onHold: Bool,
    fulfill: @escaping () -> Void,
    fail: @escaping () -> Void
  )
  func providerPerformSetMuted(
    uuid: UUID,
    muted: Bool,
    fulfill: @escaping () -> Void,
    fail: @escaping () -> Void
  )
  func providerPerformPlayDtmf(
    uuid: UUID,
    digits: String,
    fulfill: @escaping () -> Void,
    fail: @escaping () -> Void
  )
  func providerPerformSetGroup(
    uuid: UUID,
    groupWithUuid: UUID?,
    fulfill: @escaping () -> Void,
    fail: @escaping () -> Void
  )
  func providerDidActivateAudioSession()
  func providerDidDeactivateAudioSession()
}

/// Abstraction over CXProvider so Swift unit tests can drive CallKit flows on the simulator.
@MainActor
protocol CallKitProviderProtocol: AnyObject {
  var eventDelegate: CallKitProviderEventDelegate? { get set }
  var configuration: CXProviderConfiguration { get set }

  func reportNewIncomingCall(
    with uuid: UUID,
    update: CXCallUpdate,
    completion: @MainActor @escaping (Error?) -> Void
  )
  func reportCall(with uuid: UUID, updated update: CXCallUpdate)
  func reportOutgoingCall(with uuid: UUID, startedConnectingAt dateConnected: Date?)
  func reportOutgoingCall(with uuid: UUID, connectedAt dateConnected: Date?)
  func reportCall(with uuid: UUID, endedAt dateEnded: Date?, reason endedReason: CXCallEndedReason)
  func invalidate()
}

/// Abstraction over CXCallController for requesting CallKit transactions.
@MainActor
protocol CallKitControllerProtocol: AnyObject {
  func request(
    _ transaction: CXTransaction,
    completion: @MainActor @escaping (Error?) -> Void
  )
}

/// Abstraction over AVAudioSession for voice chat configuration and route selection.
@MainActor
protocol AudioSessionProtocol: AnyObject {
  var onRouteChanged: (() -> Void)? { get set }

  func configureForVoiceChat() throws
  func resetVoiceChatOverrides()
  func availableRoutes() -> [WireAudioRoute]
  func currentRoute() -> WireAudioRoute?
  func selectRoute(id: String) throws

  /// Applies the route the person chose again where iOS dropped it: the
  /// speaker override ends with every activation and many route changes.
  func reapplyChosenRoute()
}

/// Abstraction over UIDevice proximity monitoring.
@MainActor
protocol ProximityMonitorProtocol: AnyObject {
  var isEnabled: Bool { get set }
  var isNear: Bool { get }
  var onProximityChanged: ((Bool) -> Void)? { get set }
}

/// Abstraction over PushKit VoIP registration and UNUserNotificationCenter alert registration.
@MainActor
protocol PushRegistryProtocol: AnyObject {
  var voipToken: String? { get }
  var alertToken: String? { get }

  func startVoipRegistration(
    onTokenChanged: @MainActor @escaping (String?) -> Void,
    onVoipPushReceived: @MainActor @escaping (WirePushWakePayload, @escaping () -> Void) -> Void
  )
  func updateAlertToken(_ token: String?)
  func notificationsAuthorized() async -> Bool
  func requestNotificationAuthorization() async -> Bool
  func registerForAlertRemoteNotifications()
}

/// Keeps the name a pushed call shows before Dart runs ("NeoPBX call" in the person's
/// language), so a VoIP push that starts the app reports it in that language.
protocol ProvisionalNameStoreProtocol: AnyObject {
  func load() -> String?
  func save(_ name: String)
}

/// [ProvisionalNameStoreProtocol] in the app's user defaults.
final class UserDefaultsProvisionalNameStore: ProvisionalNameStoreProtocol {
  private let key = "org.neopbx.telecom.provisionalCallerName"

  func load() -> String? {
    let name = UserDefaults.standard.string(forKey: key)
    return (name?.isEmpty ?? true) ? nil : name
  }

  func save(_ name: String) {
    UserDefaults.standard.set(name, forKey: key)
  }
}

/// A store that keeps nothing, for hosts and tests without one.
final class NoProvisionalNameStore: ProvisionalNameStoreProtocol {
  func load() -> String? { nil }
  func save(_ name: String) {}
}

/// Starts a headless Flutter engine when a VoIP push wakes the app before Dart runs.
@MainActor
protocol BackgroundEngineStarterProtocol: AnyObject {
  func ensureEngineRunning() -> Bool
}

/// Events produced by [TelecomCallManager] and delivered to [TelecomFlutterApi].
enum TelecomManagerEvent: Equatable {
  case callAnswered(callId: String)
  case callEnded(callId: String, reason: WireEndReason)
  case callHeld(callId: String, held: Bool)
  case callMuted(callId: String, muted: Bool)
  case callDtmf(callId: String, digits: String)
  case callsGrouped(callId: String, groupWithCallId: String?)
  case callsSwapped(activeCallId: String, heldCallId: String)
  case outgoingCallStarted(callId: String, handle: String, hasVideo: Bool)
  case audioSessionStateChanged(active: Bool)
  case audioRoutesChanged(routes: [WireAudioRoute], current: WireAudioRoute?)
  case proximityChanged(isNear: Bool)
  case pushTokensChanged(tokens: WirePushTokens)
  case pushWakeReceived(payload: WirePushWakePayload, provisionalCallId: String?)
}

/// Parses relay push dictionaries into [WirePushWakePayload].
enum PushPayloadParser {
  static func parse(_ dictionary: [AnyHashable: Any]) -> WirePushWakePayload? {
    let payload: [AnyHashable: Any]
    if let nested = dictionary["neopbx"] as? [AnyHashable: Any] {
      payload = nested
    } else {
      payload = dictionary
    }

    guard
      let handle = sanitizeField(payload["handle"])
    else {
      return nil
    }

    let serverId =
      sanitizeField(payload["server_id"])
      ?? sanitizeField(payload["serverId"])
      ?? ""
    let kindRaw = (sanitizeField(payload["kind"], maxLength: 64) ?? "incoming_call").lowercased()
    let kind: WirePushWakeKind
    switch kindRaw {
    case "incoming_call", "call":
      kind = .incomingCall
    case "ended_elsewhere", "call_ended_elsewhere", "cancel":
      kind = .callEndedElsewhere
    case "message", "voicemail", "fax", "alert", "chat", "missed":
      kind = .alert
    default:
      // The relay's kinds are incoming_call, ended_elsewhere, message and voicemail
      // (docs/push-relay.md). A kind this app does not know never rings.
      kind = .alert
    }

    let callId = sanitizeField(payload["call_id"]) ?? sanitizeField(payload["callId"])
    let alreadyEnded =
      boolValue(payload["already_ended"]) ?? boolValue(payload["alreadyEnded"]) ?? false
    let hasVideo = boolValue(payload["has_video"]) ?? boolValue(payload["hasVideo"]) ?? false

    return WirePushWakePayload(
      handle: handle,
      serverId: serverId,
      kind: kind,
      callId: callId,
      alreadyEnded: alreadyEnded,
      hasVideo: hasVideo
    )
  }

  private static func sanitizeField(_ value: Any?, maxLength: Int = 256) -> String? {
    guard let raw = value as? String else {
      return nil
    }
    let stripped = raw.unicodeScalars.filter { scalar in
      scalar.value >= 0x20 && scalar.value != 0x7F
    }
    let trimmed = String(String.UnicodeScalarView(stripped))
      .trimmingCharacters(in: .whitespacesAndNewlines)
    if trimmed.isEmpty {
      return nil
    }
    if trimmed.count <= maxLength {
      return trimmed
    }
    return String(trimmed.prefix(maxLength))
  }

  private static func boolValue(_ value: Any?) -> Bool? {
    if let bool = value as? Bool {
      return bool
    }
    if let number = value as? NSNumber {
      return number.boolValue
    }
    if let string = value as? String {
      return string.lowercased() == "true" || string == "1"
    }
    return nil
  }
}

/// Converts a Data push token to lowercase hexadecimal string.
func hexEncodedToken(_ data: Data) -> String {
  data.map { String(format: "%02x", $0) }.joined()
}

/// Executes a closure synchronously on MainActor if already on the main thread, else dispatches.
func runOnMainActor(_ work: @MainActor @escaping () -> Void) {
  if Thread.isMainThread {
    MainActor.assumeIsolated {
      work()
    }
  } else {
    DispatchQueue.main.async {
      work()
    }
  }
}

/// Executes a closure synchronously on MainActor, blocking if invoked off the main thread.
func runSynchronouslyOnMainActor(_ work: @MainActor @escaping () -> Void) {
  if Thread.isMainThread {
    MainActor.assumeIsolated {
      work()
    }
  } else {
    DispatchQueue.main.sync {
      MainActor.assumeIsolated {
        work()
      }
    }
  }
}
