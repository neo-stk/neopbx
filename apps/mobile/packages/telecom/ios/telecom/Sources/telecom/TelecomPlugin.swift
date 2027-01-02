import CallKit
import Flutter
import Foundation
import UIKit

/// Shared process-level runtime holding the CallKit and PushKit manager across cold starts.
///
/// Register the plugin registrant hook from AppDelegate if the host app wants VoIP pushes to wake
/// a headless FlutterEngine when no UI scene is active.
@MainActor
public final class TelecomRuntime {
  public static let shared = TelecomRuntime()

  let backgroundEngineStarter = SystemBackgroundEngineStarter()
  let manager: TelecomCallManager
  public weak var carPlayBrowsingDelegate: TelecomCarPlayBrowsingDelegate?

  private init() {
    let defaultConfig = CXProviderConfiguration()
    defaultConfig.maximumCallGroups = 2
    defaultConfig.maximumCallsPerCallGroup = 2
    defaultConfig.supportsVideo = true
    defaultConfig.includesCallsInRecents = true
    defaultConfig.supportedHandleTypes = [.phoneNumber, .generic, .emailAddress]

    let provider = SystemCallKitProvider(configuration: defaultConfig)
    let controller = SystemCallKitController()
    let audioSession = SystemAudioSession()
    let proximityMonitor = SystemProximityMonitor()
    let pushRegistry = SystemPushRegistry()

    self.manager = TelecomCallManager(
      provider: provider,
      controller: controller,
      audioSession: audioSession,
      proximityMonitor: proximityMonitor,
      pushRegistry: pushRegistry,
      backgroundEngineStarter: backgroundEngineStarter,
      provisionalNameStore: UserDefaultsProvisionalNameStore(),
      pushServerIdStore: UserDefaultsPushServerIdStore(),
      tonePlayer: SystemCallTonePlayer()
    )
  }

  /// Configures how a VoIP push starts Flutter in the background when the app was terminated.
  public func configureBackgroundEngine(
    dartEntrypoint: String? = nil,
    registerPlugins: @escaping (FlutterPluginRegistry) -> Void
  ) {
    backgroundEngineStarter.dartEntrypoint = dartEntrypoint
    backgroundEngineStarter.pluginRegistrantCallback = registerPlugins
  }

  /// Runs Dart without a screen when it does not run yet, as a VoIP push does.
  public func ensureDartRunning() {
    manager.ensureDartRunning()
  }

  /// Forwards the standard APNs alert device token received in AppDelegate.
  public func didRegisterForRemoteNotifications(deviceToken: Data) {
    manager.didUpdateAlertToken(hexEncodedToken(deviceToken))
  }
}

/// Flutter plugin connecting Pigeon channels to [TelecomCallManager].
public final class TelecomPlugin: NSObject, FlutterPlugin, TelecomHostApi, @unchecked Sendable {
  private let manager: TelecomCallManager
  private let flutterApi: TelecomFlutterApi
  private var sinkId: UUID?
  private var outgoingQueue: [TelecomManagerEvent] = []
  private var isDrainingQueue = false
  private var isDetached = false

  @MainActor
  init(manager: TelecomCallManager, flutterApi: TelecomFlutterApi) {
    self.manager = manager
    self.flutterApi = flutterApi
    super.init()
    self.sinkId = self.manager.attachEventSink { [weak self] event in
      self?.enqueueEvent(event)
    }
  }

  public static func register(with registrar: FlutterPluginRegistrar) {
    runOnMainActor {
      let flutterApi = TelecomFlutterApi(binaryMessenger: registrar.messenger())
      let instance = TelecomPlugin(manager: TelecomRuntime.shared.manager, flutterApi: flutterApi)
      TelecomHostApiSetup.setUp(binaryMessenger: registrar.messenger(), api: instance)
      registrar.addApplicationDelegate(instance)
      // The call's tones (#796), as Android's playTone and stopTone.
      let tones = FlutterMethodChannel(name: "org.neopbx.telecom/tones", binaryMessenger: registrar.messenger())
      // Flutter calls the handler on the main thread.
      tones.setMethodCallHandler { call, result in
        MainActor.assumeIsolated {
          let manager = TelecomRuntime.shared.manager
          switch call.method {
          case "playTone":
            let name = (call.arguments as? [String: Any])?["tone"] as? String ?? ""
            guard let tone = NativeCallTone(rawValue: name.uppercased()) else {
              result(FlutterError(code: "unknown_tone", message: "Unknown call tone", details: nil))
              return
            }
            manager.playTone(tone)
            result(true)
          case "stopTone":
            manager.stopTone()
            result(nil)
          default:
            result(FlutterMethodNotImplemented)
          }
        }
      }
      // The wakes Dart may have missed while it started (#872), as Android's
      // takeRecentWakes.
      let wakes = FlutterMethodChannel(name: "org.neopbx.telecom/wakes", binaryMessenger: registrar.messenger())
      // Flutter calls the handler on the main thread.
      wakes.setMethodCallHandler { call, result in
        MainActor.assumeIsolated {
          guard call.method == "takeRecentWakes" else {
            result(FlutterMethodNotImplemented)
            return
          }
          result(
            TelecomRuntime.shared.manager.takeRecentWakes().map { wake -> [String: Any] in
              var item: [String: Any] = [
                "handle": wake.payload.handle,
                "serverId": wake.payload.serverId,
                "kind": wakeKindName(wake.payload.kind),
                "hasVideo": wake.payload.hasVideo,
              ]
              if let id = wake.provisionalCallId { item["provisionalCallId"] = id }
              return item
            })
        }
      }
    }
  }

  public func detachFromEngine(for registrar: FlutterPluginRegistrar) {
    runOnMainActor {
      self.isDetached = true
      if !self.outgoingQueue.isEmpty {
        self.manager.rebufferEventsAtFront(self.outgoingQueue)
        self.outgoingQueue.removeAll()
      }
      if let sinkId = self.sinkId {
        self.manager.detachEventSink(id: sinkId)
        self.sinkId = nil
      }
      TelecomHostApiSetup.setUp(binaryMessenger: registrar.messenger(), api: nil)
    }
  }

  // MARK: - FlutterApplicationLifeCycleDelegate

  public func application(
    _ application: UIApplication,
    didRegisterForRemoteNotificationsWithDeviceToken deviceToken: Data
  ) {
    let encoded = hexEncodedToken(deviceToken)
    runOnMainActor {
      self.manager.didUpdateAlertToken(encoded)
    }
  }

  public func application(
    _ application: UIApplication,
    didFailToRegisterForRemoteNotificationsWithError error: Error
  ) {
    runOnMainActor {
      self.manager.didUpdateAlertToken(nil)
    }
  }

  // MARK: - TelecomHostApi

  func configure(config: WireTelecomConfig) async throws {
    await manager.configure(config)
  }

  func reportIncomingCall(request: WireIncomingCallRequest) async throws {
    do {
      try await manager.reportIncomingCall(request)
    } catch let error as TelecomNativeError {
      throw error.toPigeonError()
    }
  }

  func startOutgoingCall(request: WireOutgoingCallRequest) async throws {
    do {
      try await manager.startOutgoingCall(request)
    } catch let error as TelecomNativeError {
      throw error.toPigeonError()
    }
  }

  func updateCall(update: WireCallUpdate) async throws {
    do {
      try await manager.updateCall(update)
    } catch let error as TelecomNativeError {
      throw error.toPigeonError()
    }
  }

  func reportOutgoingCallConnecting(callId: String) async throws {
    do {
      try await manager.reportOutgoingCallConnecting(callId: callId)
    } catch let error as TelecomNativeError {
      throw error.toPigeonError()
    }
  }

  func reportCallConnected(callId: String) async throws {
    do {
      try await manager.reportCallConnected(callId: callId)
    } catch let error as TelecomNativeError {
      throw error.toPigeonError()
    }
  }

  func setHeld(callId: String, held: Bool) async throws {
    do {
      try await manager.setHeld(callId: callId, held: held)
    } catch let error as TelecomNativeError {
      throw error.toPigeonError()
    }
  }

  func setMuted(callId: String, muted: Bool) async throws {
    do {
      try await manager.setMuted(callId: callId, muted: muted)
    } catch let error as TelecomNativeError {
      throw error.toPigeonError()
    }
  }

  func swapCalls(activeCallId: String, heldCallId: String) async throws {
    do {
      try await manager.swapCalls(activeCallId: activeCallId, heldCallId: heldCallId)
    } catch let error as TelecomNativeError {
      throw error.toPigeonError()
    }
  }

  func groupCalls(callId: String, groupWithCallId: String) async throws {
    do {
      try await manager.groupCalls(callId: callId, groupWithCallId: groupWithCallId)
    } catch let error as TelecomNativeError {
      throw error.toPigeonError()
    }
  }

  func endCall(callId: String, reason: WireEndReason) async throws {
    do {
      try await manager.endCall(callId: callId, reason: reason)
    } catch let error as TelecomNativeError {
      throw error.toPigeonError()
    }
  }

  func getAudioRoutes() async throws -> [WireAudioRoute] {
    await manager.getAudioRoutes()
  }

  func getCurrentAudioRoute() async throws -> WireAudioRoute? {
    await manager.getCurrentAudioRoute()
  }

  func setAudioRoute(routeId: String) async throws {
    do {
      try await manager.setAudioRoute(routeId: routeId)
    } catch let error as TelecomNativeError {
      throw error.toPigeonError()
    }
  }

  func setProximityEnabled(enabled: Bool) async throws {
    await manager.setProximityEnabled(enabled)
  }

  func registerForPush() async throws -> WirePushTokens {
    await manager.registerForPush()
  }

  func simulatePush(payload: WirePushWakePayload) async throws {
    await manager.simulatePush(payload)
  }

  func getPermissionsStatus() async throws -> WirePermissionsStatus {
    await manager.getPermissionsStatus()
  }

  func requestPermissions() async throws -> WirePermissionsStatus {
    await manager.requestPermissions()
  }

  func openBatteryOptimizationSettings() async throws {
    // Battery optimization settings are Android-only.
  }

  func openFullScreenIntentSettings() async throws {
    // Full-screen intent settings are Android-only.
  }

  // MARK: - Event Forwarding

  @MainActor
  private func enqueueEvent(_ event: TelecomManagerEvent) {
    guard !isDetached else {
      manager.rebufferEventsAtFront([event])
      return
    }
    outgoingQueue.append(event)
    drainOutgoingQueue()
  }

  @MainActor
  private func drainOutgoingQueue() {
    guard !isDrainingQueue, !isDetached, !outgoingQueue.isEmpty else {
      return
    }
    isDrainingQueue = true
    Task { @MainActor [weak self] in
      guard let self else { return }
      defer { self.isDrainingQueue = false }
      var channelNotReadyAttempts = 0
      while !self.isDetached, let next = self.outgoingQueue.first {
        do {
          try await self.sendEvent(next)
          if !self.outgoingQueue.isEmpty {
            self.outgoingQueue.removeFirst()
          }
          channelNotReadyAttempts = 0
        } catch let error as PigeonError where error.code == "channel-error" {
          // Dart may still be booting its isolate after a cold-start VoIP push wake.
          channelNotReadyAttempts += 1
          if channelNotReadyAttempts > 100 {
            if !self.outgoingQueue.isEmpty {
              self.outgoingQueue.removeFirst()
            }
            channelNotReadyAttempts = 0
            continue
          }
          try? await Task.sleep(nanoseconds: 50_000_000)
        } catch {
          if !self.outgoingQueue.isEmpty {
            self.outgoingQueue.removeFirst()
          }
          channelNotReadyAttempts = 0
        }
      }
    }
  }

  @MainActor
  private func sendEvent(_ event: TelecomManagerEvent) async throws {
    switch event {
    case .callAnswered(let callId):
      try await flutterApi.onCallAnswered(callId: callId)
    case .callEnded(let callId, let reason):
      try await flutterApi.onCallEnded(callId: callId, reason: reason)
    case .callHeld(let callId, let held):
      try await flutterApi.onCallHeld(callId: callId, held: held)
    case .callMuted(let callId, let muted):
      try await flutterApi.onCallMuted(callId: callId, muted: muted)
    case .callDtmf(let callId, let digits):
      try await flutterApi.onCallDtmf(callId: callId, digits: digits)
    case .callsGrouped(let callId, let groupWithCallId):
      try await flutterApi.onCallsGrouped(callId: callId, groupWithCallId: groupWithCallId)
    case .callsSwapped(let activeCallId, let heldCallId):
      try await flutterApi.onCallsSwapped(activeCallId: activeCallId, heldCallId: heldCallId)
    case .outgoingCallStarted(let callId, let handle, let hasVideo):
      try await flutterApi.onOutgoingCallStarted(
        callId: callId,
        handle: handle,
        hasVideo: hasVideo
      )
    case .audioSessionStateChanged(let active):
      try await flutterApi.onAudioSessionStateChanged(active: active)
    case .audioRoutesChanged(let routes, let current):
      try await flutterApi.onAudioRoutesChanged(routes: routes, current: current)
    case .proximityChanged(let isNear):
      try await flutterApi.onProximityChanged(isNear: isNear)
    case .pushTokensChanged(let tokens):
      try await flutterApi.onPushTokensChanged(tokens: tokens)
    case .pushWakeReceived(let payload, let provisionalCallId):
      try await flutterApi.onPushWakeReceived(
        payload: payload,
        provisionalCallId: provisionalCallId
      )
    }
  }
}

/// A wake's kind as Android names it for takeRecentWakes.
func wakeKindName(_ kind: WirePushWakeKind) -> String {
  switch kind {
  case .incomingCall: return "INCOMING_CALL"
  case .callEndedElsewhere: return "CALL_ENDED_ELSEWHERE"
  case .alert: return "ALERT"
  }
}
