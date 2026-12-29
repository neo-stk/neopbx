import AVFAudio
import CallKit
import Flutter
import Foundation
import PushKit
import UIKit
import UserNotifications

/// Releases a NotificationCenter observer token on deinit without actor isolation issues.
private final class NotificationToken: @unchecked Sendable {
  private let token: NSObjectProtocol

  init(_ token: NSObjectProtocol) {
    self.token = token
  }

  deinit {
    NotificationCenter.default.removeObserver(token)
  }
}

/// Dynamically bridges CallKit audio session activation callbacks to WebRTC's
/// `RTCAudioSession` when `WebRTC.xcframework` is linked in the host app,
/// ensuring WebRTC never starts its audio unit outside CallKit's callbacks.
private enum WebRtcCallKitAudioBridge {
  private static func sharedSession() -> NSObject? {
    guard let cls = NSClassFromString("RTCAudioSession") as? NSObject.Type else {
      return nil
    }
    let sharedSel = NSSelectorFromString("sharedInstance")
    guard cls.responds(to: sharedSel),
      let unmanaged = cls.perform(sharedSel)
    else {
      return nil
    }
    return unmanaged.takeUnretainedValue() as? NSObject
  }

  static func enableManualAudio() {
    guard let rtc = sharedSession() else { return }
    if rtc.responds(to: NSSelectorFromString("setUseManualAudio:")) {
      rtc.setValue(true, forKey: "useManualAudio")
    }
    if rtc.responds(to: NSSelectorFromString("setIsAudioEnabled:")) {
      rtc.setValue(false, forKey: "isAudioEnabled")
    }
  }

  static func didActivate(_ audioSession: AVAudioSession) {
    guard let rtc = sharedSession() else { return }
    let activateSel = NSSelectorFromString("audioSessionDidActivate:")
    if rtc.responds(to: activateSel) {
      _ = rtc.perform(activateSel, with: audioSession)
    }
    if rtc.responds(to: NSSelectorFromString("setIsAudioEnabled:")) {
      rtc.setValue(true, forKey: "isAudioEnabled")
    }
  }

  static func didDeactivate(_ audioSession: AVAudioSession) {
    guard let rtc = sharedSession() else { return }
    if rtc.responds(to: NSSelectorFromString("setIsAudioEnabled:")) {
      rtc.setValue(false, forKey: "isAudioEnabled")
    }
    let deactivateSel = NSSelectorFromString("audioSessionDidDeactivate:")
    if rtc.responds(to: deactivateSel) {
      _ = rtc.perform(deactivateSel, with: audioSession)
    }
  }
}

/// Production CallKit provider wrapping Apple's CXProvider.
@MainActor
final class SystemCallKitProvider: NSObject, CallKitProviderProtocol, CXProviderDelegate {
  private var provider: CXProvider
  weak var eventDelegate: CallKitProviderEventDelegate?

  var configuration: CXProviderConfiguration {
    get { provider.configuration }
    set { provider.configuration = newValue }
  }

  init(configuration: CXProviderConfiguration) {
    self.provider = CXProvider(configuration: configuration)
    super.init()
    WebRtcCallKitAudioBridge.enableManualAudio()
    self.provider.setDelegate(self, queue: .main)
  }

  func reportNewIncomingCall(
    with uuid: UUID,
    update: CXCallUpdate,
    completion: @MainActor @escaping (Error?) -> Void
  ) {
    provider.reportNewIncomingCall(with: uuid, update: update) { error in
      runOnMainActor {
        completion(error)
      }
    }
  }

  func reportCall(with uuid: UUID, updated update: CXCallUpdate) {
    provider.reportCall(with: uuid, updated: update)
  }

  func reportOutgoingCall(with uuid: UUID, startedConnectingAt dateConnected: Date?) {
    provider.reportOutgoingCall(with: uuid, startedConnectingAt: dateConnected)
  }

  func reportOutgoingCall(with uuid: UUID, connectedAt dateConnected: Date?) {
    provider.reportOutgoingCall(with: uuid, connectedAt: dateConnected)
  }

  func reportCall(
    with uuid: UUID,
    endedAt dateEnded: Date?,
    reason endedReason: CXCallEndedReason
  ) {
    provider.reportCall(with: uuid, endedAt: dateEnded, reason: endedReason)
  }

  func invalidate() {
    provider.invalidate()
  }

  // MARK: - CXProviderDelegate (delivered on .main)

  nonisolated func providerDidReset(_ provider: CXProvider) {
    runOnMainActor {
      self.eventDelegate?.providerDidReset()
    }
  }

  nonisolated func provider(_ provider: CXProvider, perform action: CXStartCallAction) {
    runOnMainActor {
      self.eventDelegate?.providerPerformStartCall(
        uuid: action.callUUID,
        handle: action.handle.value,
        hasVideo: action.isVideo,
        fulfill: { action.fulfill() },
        fail: { action.fail() }
      )
    }
  }

  nonisolated func provider(_ provider: CXProvider, perform action: CXAnswerCallAction) {
    runOnMainActor {
      self.eventDelegate?.providerPerformAnswerCall(
        uuid: action.callUUID,
        fulfill: { action.fulfill() },
        fail: { action.fail() }
      )
    }
  }

  nonisolated func provider(_ provider: CXProvider, perform action: CXEndCallAction) {
    runOnMainActor {
      self.eventDelegate?.providerPerformEndCall(
        uuid: action.callUUID,
        fulfill: { action.fulfill() },
        fail: { action.fail() }
      )
    }
  }

  nonisolated func provider(_ provider: CXProvider, perform action: CXSetHeldCallAction) {
    runOnMainActor {
      self.eventDelegate?.providerPerformSetHeld(
        uuid: action.callUUID,
        onHold: action.isOnHold,
        fulfill: { action.fulfill() },
        fail: { action.fail() }
      )
    }
  }

  nonisolated func provider(_ provider: CXProvider, perform action: CXSetMutedCallAction) {
    runOnMainActor {
      self.eventDelegate?.providerPerformSetMuted(
        uuid: action.callUUID,
        muted: action.isMuted,
        fulfill: { action.fulfill() },
        fail: { action.fail() }
      )
    }
  }

  nonisolated func provider(_ provider: CXProvider, perform action: CXPlayDTMFCallAction) {
    runOnMainActor {
      self.eventDelegate?.providerPerformPlayDtmf(
        uuid: action.callUUID,
        digits: action.digits,
        fulfill: { action.fulfill() },
        fail: { action.fail() }
      )
    }
  }

  nonisolated func provider(_ provider: CXProvider, perform action: CXSetGroupCallAction) {
    runOnMainActor {
      self.eventDelegate?.providerPerformSetGroup(
        uuid: action.callUUID,
        groupWithUuid: action.callUUIDToGroupWith,
        fulfill: { action.fulfill() },
        fail: { action.fail() }
      )
    }
  }

  nonisolated func provider(_ provider: CXProvider, didActivate audioSession: AVAudioSession) {
    WebRtcCallKitAudioBridge.didActivate(audioSession)
    runOnMainActor {
      self.eventDelegate?.providerDidActivateAudioSession()
    }
  }

  nonisolated func provider(_ provider: CXProvider, didDeactivate audioSession: AVAudioSession) {
    WebRtcCallKitAudioBridge.didDeactivate(audioSession)
    runOnMainActor {
      self.eventDelegate?.providerDidDeactivateAudioSession()
    }
  }
}

/// Production CallKit controller wrapping Apple's CXCallController.
@MainActor
final class SystemCallKitController: CallKitControllerProtocol {
  private let controller = CXCallController(queue: .main)

  func request(
    _ transaction: CXTransaction,
    completion: @MainActor @escaping (Error?) -> Void
  ) {
    controller.request(transaction) { error in
      runOnMainActor {
        completion(error)
      }
    }
  }
}

/// Production AVAudioSession adapter for voice chat configuration and audio routing.
@MainActor
final class SystemAudioSession: AudioSessionProtocol {
  static let earpieceRouteId = "earpiece"
  static let speakerRouteId = "speaker"

  private let session: AVAudioSession
  private var routeToken: NotificationToken?
  private var interruptionToken: NotificationToken?
  /// The route the person chose for the call, kept so it can be applied
  /// again when iOS drops it (#797).
  private var chosenRouteId: String?
  var onRouteChanged: (() -> Void)?

  init(session: AVAudioSession = .sharedInstance()) {
    self.session = session
    let observer = NotificationCenter.default.addObserver(
      forName: AVAudioSession.routeChangeNotification,
      object: session,
      queue: .main
    ) { [weak self] note in
      let raw = note.userInfo?[AVAudioSessionRouteChangeReasonKey] as? UInt
      let reason = raw.flatMap(AVAudioSession.RouteChangeReason.init(rawValue:))
      runOnMainActor {
        if reason == .override || reason == .categoryChange {
          self?.reapplyChosenRoute()
        }
        self?.onRouteChanged?()
      }
    }
    self.routeToken = NotificationToken(observer)
    // CallKit's didDeactivate covers its own calls, not Siri or an alarm:
    // after such an interruption the chosen route comes back.
    let interruptions = NotificationCenter.default.addObserver(
      forName: AVAudioSession.interruptionNotification,
      object: session,
      queue: .main
    ) { [weak self] note in
      let raw = note.userInfo?[AVAudioSessionInterruptionTypeKey] as? UInt
      let ended = raw.flatMap(AVAudioSession.InterruptionType.init(rawValue:)) == .ended
      runOnMainActor {
        if ended {
          self?.reapplyChosenRoute()
          self?.onRouteChanged?()
        }
      }
    }
    self.interruptionToken = NotificationToken(interruptions)
  }

  func configureForVoiceChat() throws {
    // Configure category and mode only; CallKit activates and deactivates the audio session.
    // Bluetooth as a headset (HFP) only: A2DP has no microphone (#797).
    try session.setCategory(
      .playAndRecord,
      mode: .voiceChat,
      options: [.allowBluetooth]
    )
  }

  func resetVoiceChatOverrides() {
    chosenRouteId = nil
    try? session.overrideOutputAudioPort(.none)
    try? session.setPreferredInput(nil)
  }

  func reapplyChosenRoute() {
    // Only the speaker needs it, and only when iOS fell back to the
    // earpiece: a headset or car the person took meanwhile stays.
    guard chosenRouteId == Self.speakerRouteId,
      session.currentRoute.outputs.first?.portType == .builtInReceiver
    else {
      return
    }
    try? session.overrideOutputAudioPort(.speaker)
  }

  func useRoute(id: String?) {
    guard id == nil || id != chosenRouteId else { return }
    resetVoiceChatOverrides()
    if id == Self.speakerRouteId {
      // A headset or car the person took meanwhile stays
      chosenRouteId = id
      reapplyChosenRoute()
    } else if let id {
      do {
        try selectRoute(id: id)
      } catch {
        // A headset that is gone
        chosenRouteId = nil
      }
    }
  }

  func availableRoutes() -> [WireAudioRoute] {
    let activeOutput = session.currentRoute.outputs.first
    let activeOutputType = activeOutput.map { Self.mapPortType($0.portType) }
    var routes: [WireAudioRoute] = []
    var seenIds: Set<String> = []

    if UIDevice.current.userInterfaceIdiom == .phone {
      let isEarpieceActive = activeOutput?.portType == .builtInReceiver
      routes.append(
        WireAudioRoute(
          id: Self.earpieceRouteId,
          name: "Earpiece",
          type: .earpiece,
          isCurrent: isEarpieceActive
        )
      )
      seenIds.insert(Self.earpieceRouteId)
    }

    let isSpeakerActive = activeOutput?.portType == .builtInSpeaker
    routes.append(
      WireAudioRoute(
        id: Self.speakerRouteId,
        name: "Speaker",
        type: .speaker,
        isCurrent: isSpeakerActive
      )
    )
    seenIds.insert(Self.speakerRouteId)

    for input in session.availableInputs ?? [] {
      if input.portType == .builtInMic {
        continue
      }
      let routeType = Self.mapPortType(input.portType)
      let routeId = input.uid
      if seenIds.contains(routeId) {
        continue
      }
      let isCurrent =
        activeOutput?.uid == input.uid
        || (activeOutputType == routeType && activeOutput?.portName == input.portName)
      routes.append(
        WireAudioRoute(
          id: routeId,
          name: input.portName,
          type: routeType,
          isCurrent: isCurrent
        )
      )
      seenIds.insert(routeId)
    }

    if let activeOutput,
      !routes.contains(where: { $0.isCurrent }),
      activeOutput.portType != .builtInReceiver,
      activeOutput.portType != .builtInSpeaker
    {
      let routeType = Self.mapPortType(activeOutput.portType)
      routes.append(
        WireAudioRoute(
          id: activeOutput.uid,
          name: activeOutput.portName,
          type: routeType,
          isCurrent: true
        )
      )
    }

    return routes
  }

  func currentRoute() -> WireAudioRoute? {
    availableRoutes().first(where: { $0.isCurrent })
  }

  func selectRoute(id: String) throws {
    if id == Self.speakerRouteId {
      // Kept also while the session is not active yet (ringing out): the
      // activation applies it (#797).
      chosenRouteId = id
      try? session.overrideOutputAudioPort(.speaker)
      return
    }

    if id == Self.earpieceRouteId {
      chosenRouteId = id
      try session.overrideOutputAudioPort(.none)
      if let builtInMic = session.availableInputs?.first(where: { $0.portType == .builtInMic }) {
        try session.setPreferredInput(builtInMic)
      } else {
        try session.setPreferredInput(nil)
      }
      return
    }

    guard let matchingInput = session.availableInputs?.first(where: { $0.uid == id }) else {
      throw TelecomNativeError.routeNotFound(id)
    }
    chosenRouteId = id
    try session.overrideOutputAudioPort(.none)
    try session.setPreferredInput(matchingInput)
  }

  static func mapPortType(_ port: AVAudioSession.Port) -> WireAudioRouteType {
    switch port {
    case .builtInReceiver, .builtInMic:
      return .earpiece
    case .builtInSpeaker:
      return .speaker
    case .bluetoothHFP, .bluetoothA2DP, .bluetoothLE:
      return .bluetooth
    case .headphones, .headsetMic, .usbAudio, .lineOut:
      return .wired
    case .carAudio:
      return .car
    default:
      return .unknown
    }
  }
}

/// Production proximity sensor monitor backed by UIDevice.
@MainActor
final class SystemProximityMonitor: ProximityMonitorProtocol {
  private var observerToken: NotificationToken?
  var onProximityChanged: ((Bool) -> Void)?

  var isEnabled: Bool {
    get { UIDevice.current.isProximityMonitoringEnabled }
    set { UIDevice.current.isProximityMonitoringEnabled = newValue }
  }

  var isNear: Bool {
    UIDevice.current.proximityState
  }

  init() {
    let observer = NotificationCenter.default.addObserver(
      forName: UIDevice.proximityStateDidChangeNotification,
      object: UIDevice.current,
      queue: .main
    ) { [weak self] _ in
      runOnMainActor {
        guard let self else { return }
        self.onProximityChanged?(self.isNear)
      }
    }
    self.observerToken = NotificationToken(observer)
  }
}

/// Production PushKit VoIP registry and UNUserNotificationCenter alert registration.
@MainActor
final class SystemPushRegistry: NSObject, PushRegistryProtocol, PKPushRegistryDelegate {
  private var registry: PKPushRegistry?
  private var onTokenChanged: (@MainActor (String?) -> Void)?
  private var onVoipPushReceived: (@MainActor (WirePushWakePayload, @escaping () -> Void) -> Void)?

  private(set) var voipToken: String?
  private(set) var alertToken: String?

  func startVoipRegistration(
    onTokenChanged: @MainActor @escaping (String?) -> Void,
    onVoipPushReceived: @MainActor @escaping (WirePushWakePayload, @escaping () -> Void) -> Void
  ) {
    self.onTokenChanged = onTokenChanged
    self.onVoipPushReceived = onVoipPushReceived

    if registry == nil {
      let voipRegistry = PKPushRegistry(queue: .main)
      voipRegistry.delegate = self
      voipRegistry.desiredPushTypes = [.voIP]
      registry = voipRegistry
    }

    if let existingToken = registry?.pushToken(for: .voIP) {
      let encoded = hexEncodedToken(existingToken)
      voipToken = encoded
      onTokenChanged(encoded)
    }
  }

  func updateAlertToken(_ token: String?) {
    alertToken = token
  }

  func notificationsAuthorized() async -> Bool {
    let settings = await UNUserNotificationCenter.current().notificationSettings()
    return settings.authorizationStatus == .authorized
      || settings.authorizationStatus == .provisional
  }

  func requestNotificationAuthorization() async -> Bool {
    do {
      return try await UNUserNotificationCenter.current().requestAuthorization(
        options: [.alert, .sound, .badge]
      )
    } catch {
      return false
    }
  }

  func registerForAlertRemoteNotifications() {
    UIApplication.shared.registerForRemoteNotifications()
  }

  // MARK: - PKPushRegistryDelegate (delivered on .main)

  nonisolated func pushRegistry(
    _ registry: PKPushRegistry,
    didUpdate pushCredentials: PKPushCredentials,
    for type: PKPushType
  ) {
    guard type == .voIP else { return }
    let encoded = hexEncodedToken(pushCredentials.token)
    runOnMainActor {
      self.voipToken = encoded
      self.onTokenChanged?(encoded)
    }
  }

  nonisolated func pushRegistry(
    _ registry: PKPushRegistry,
    didInvalidatePushTokenFor type: PKPushType
  ) {
    guard type == .voIP else { return }
    runOnMainActor {
      self.voipToken = nil
      self.onTokenChanged?(nil)
    }
  }

  nonisolated func pushRegistry(
    _ registry: PKPushRegistry,
    didReceiveIncomingPushWith payload: PKPushPayload,
    for type: PKPushType,
    completion: @escaping () -> Void
  ) {
    guard type == .voIP else {
      completion()
      return
    }
    // Must run synchronously before returning so reportNewIncomingCall executes in this callback.
    runSynchronouslyOnMainActor {
      let parsed =
        PushPayloadParser.parse(payload.dictionaryPayload)
        ?? WirePushWakePayload(
          handle: "unknown",
          serverId: "",
          kind: .incomingCall,
          callId: nil,
          alreadyEnded: true,
          hasVideo: false
        )
      if let handler = self.onVoipPushReceived {
        handler(parsed, completion)
      } else {
        completion()
      }
    }
  }
}

/// Starts a background FlutterEngine when a VoIP push arrives while no UI engine is running.
@MainActor
final class SystemBackgroundEngineStarter: BackgroundEngineStarterProtocol {
  private var backgroundEngine: FlutterEngine?
  var pluginRegistrantCallback: ((FlutterPluginRegistry) -> Void)?
  var dartEntrypoint: String?

  func ensureEngineRunning() -> Bool {
    if backgroundEngine != nil {
      return true
    }
    let engine = FlutterEngine(name: "org.neopbx.telecom.background")
    let started: Bool
    if let dartEntrypoint {
      started = engine.run(withEntrypoint: dartEntrypoint)
    } else {
      started = engine.run()
    }
    if started {
      pluginRegistrantCallback?(engine)
      backgroundEngine = engine
    }
    return started
  }

  func stopIfRunning() {
    backgroundEngine?.destroyContext()
    backgroundEngine = nil
  }
}

/// Plays the call's tones with AVAudioPlayer on the session CallKit
/// activated; it never activates the session itself (#796).
@MainActor
final class SystemCallTonePlayer: CallTonePlayerProtocol {
  private var player: AVAudioPlayer?

  func play(_ tone: NativeCallTone) {
    stop()
    guard let audio = try? AVAudioPlayer(data: tone.wav()) else { return }
    audio.numberOfLoops = tone.loops ? -1 : 0
    audio.prepareToPlay()
    audio.play()
    player = audio
  }

  func stop() {
    player?.stop()
    player = nil
  }
}
