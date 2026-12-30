import CallKit
import Foundation
import UIKit

/// Source channel of a received push payload.
enum PushDeliveryChannel {
  /// Delivered via PushKit VoIP push; iOS requires reportNewIncomingCall on every delivery.
  case voip
  /// Delivered via alert push or local in-app signal; no mandatory CallKit report.
  case alert
}

/// Internal call state tracked by [TelecomCallManager].
struct ActiveCallRecord {
  let callId: String
  let uuid: UUID
  var handle: String
  var handleType: WireHandleType
  var displayName: String?
  var hasVideo: Bool
  var serverId: String?
  let isOutgoing: Bool
  var isConnected: Bool
  var isHeld: Bool
  var isMuted: Bool
  var groupWithCallId: String?
  /// The audio route the person chose for this call; nil for the one iOS picks.
  var chosenRouteId: String?
}

/// Coordinates CallKit, PushKit, AVAudioSession and proximity monitoring behind testable protocols.
@MainActor
final class TelecomCallManager: CallKitProviderEventDelegate {
  private let provider: CallKitProviderProtocol
  private let controller: CallKitControllerProtocol
  private let audioSession: AudioSessionProtocol
  private let proximityMonitor: ProximityMonitorProtocol
  private let pushRegistry: PushRegistryProtocol
  private let provisionalNameStore: ProvisionalNameStoreProtocol
  private let pushServerIdStore: PushServerIdStoreProtocol
  private let backgroundEngineStarter: BackgroundEngineStarterProtocol
  private let tonePlayer: CallTonePlayerProtocol
  private let now: () -> Date
  /// A tone asked for before CallKit activated the audio session: it starts
  /// with the activation, never on an inactive session (#796).
  private(set) var pendingTone: NativeCallTone?
  private(set) var playingTone: NativeCallTone?

  private var config = WireTelecomConfig(
    appName: "NeoPBX",
    maxCallGroups: 2,
    maxCallsPerCallGroup: 2,
    supportsVideo: true,
    includesCallsInRecents: true,
    ringtoneSound: nil,
    iconAssetName: nil,
    provisionalCallerName: "Incoming call",
    carSupportEnabled: true
  )

  private var callsById: [String: ActiveCallRecord] = [:]
  private var callIdByUuid: [UUID: String] = [:]
  private var pushKeyToCallId: [String: String] = [:]
  private var recentlyHeldCallId: String?
  /// The call the person hears. A route they choose is this call's: another
  /// call never starts on the speaker because of it.
  private var heardCallId: String?

  private var eventSink: ((TelecomManagerEvent) -> Void)?
  private var activeSinkId: UUID?
  private var bufferedEvents: [TelecomManagerEvent] = []
  /// The wakes of the last [recentWakeWindow], for a Dart that started
  /// later than the event queue waits (#872), as Android keeps them.
  private var recentWakes: [(at: Date, payload: WirePushWakePayload, provisionalCallId: String?)] = []
  static let recentWakeWindow: TimeInterval = 120
  private(set) var isAudioSessionActive = false

  init(
    provider: CallKitProviderProtocol,
    controller: CallKitControllerProtocol,
    audioSession: AudioSessionProtocol,
    proximityMonitor: ProximityMonitorProtocol,
    pushRegistry: PushRegistryProtocol,
    backgroundEngineStarter: BackgroundEngineStarterProtocol,
    provisionalNameStore: ProvisionalNameStoreProtocol = NoProvisionalNameStore(),
    pushServerIdStore: PushServerIdStoreProtocol? = nil,
    tonePlayer: CallTonePlayerProtocol? = nil,
    now: @escaping () -> Date = Date.init
  ) {
    // Made here: a default argument runs outside the main actor.
    self.tonePlayer = tonePlayer ?? NoCallTonePlayer()
    self.pushServerIdStore = pushServerIdStore ?? NoPushServerIdStore()
    self.provider = provider
    self.controller = controller
    self.audioSession = audioSession
    self.proximityMonitor = proximityMonitor
    self.pushRegistry = pushRegistry
    self.backgroundEngineStarter = backgroundEngineStarter
    self.provisionalNameStore = provisionalNameStore
    self.now = now
    if let name = provisionalNameStore.load() {
      config.provisionalCallerName = name
    }
    config.pushServerIds = self.pushServerIdStore.load()

    self.provider.eventDelegate = self
    self.audioSession.onRouteChanged = { [weak self] in
      self?.emitCurrentAudioRoutes()
    }
    self.proximityMonitor.onProximityChanged = { [weak self] isNear in
      self?.emit(.proximityChanged(isNear: isNear))
    }
    // Start PushKit VoIP registration at launch so cold-start VoIP pushes report to CallKit
    // synchronously before Flutter boots or calls registerForPush().
    self.pushRegistry.startVoipRegistration(
      onTokenChanged: { [weak self] _ in
        self?.emitPushTokens()
      },
      onVoipPushReceived: { [weak self] payload, completion in
        guard let self else {
          completion()
          return
        }
        self.handlePushPayload(payload, channel: .voip, completion: completion)
      }
    )
  }

  /// Attaches the Flutter event sink and flushes events queued while the engine booted.
  @discardableResult
  func attachEventSink(_ sink: @escaping (TelecomManagerEvent) -> Void) -> UUID {
    let sinkId = UUID()
    activeSinkId = sinkId
    eventSink = sink
    if !bufferedEvents.isEmpty {
      let pending = bufferedEvents
      bufferedEvents.removeAll()
      for event in pending {
        sink(event)
      }
    }
    return sinkId
  }

  func detachEventSink(id: UUID? = nil) {
    if let id, activeSinkId != id {
      return
    }
    activeSinkId = nil
    eventSink = nil
  }

  func rebufferEventsAtFront(_ events: [TelecomManagerEvent]) {
    guard !events.isEmpty else { return }
    bufferedEvents.insert(contentsOf: events, at: 0)
  }

  var activeCallIds: [String] {
    Array(callsById.keys)
  }

  var currentConfig: WireTelecomConfig {
    config
  }

  func callRecord(for callId: String) -> ActiveCallRecord? {
    callsById[callId]
  }

  func uuid(for callId: String) -> UUID? {
    callsById[callId]?.uuid
  }

  // MARK: - Configuration

  func configure(_ newConfig: WireTelecomConfig) {
    var config = newConfig
    // A config without the list of phone systems keeps the last one, as on Android: Dart
    // configures before it has read which systems are signed in. So does a list from before the
    // phone's first unlock, when Dart can't read its own.
    // One that names who left changes the last list, and leaves a phone without a list without one.
    if let ids = config.pushServerIds, pushServerIdStore.isReadable {
      if let left = config.leftPushServerIds {
        config.pushServerIds = self.config.pushServerIds.map { before in
          let stay = before.filter { !left.contains($0) }
          return stay + ids.filter { !stay.contains($0) }
        }
      }
      if let whole = config.pushServerIds { pushServerIdStore.save(whole) }
    } else {
      config.pushServerIds = self.config.pushServerIds
    }
    self.config = config
    provisionalNameStore.save(config.provisionalCallerName)
    provider.configuration = Self.buildProviderConfiguration(config)
  }

  static func buildProviderConfiguration(_ config: WireTelecomConfig) -> CXProviderConfiguration {
    let configuration = CXProviderConfiguration()
    configuration.maximumCallGroups = max(1, min(2, Int(config.maxCallGroups)))
    configuration.maximumCallsPerCallGroup = max(1, min(2, Int(config.maxCallsPerCallGroup)))
    configuration.supportsVideo = config.supportsVideo
    configuration.includesCallsInRecents = config.includesCallsInRecents
    configuration.supportedHandleTypes = [.phoneNumber, .generic, .emailAddress]
    if let ringtone = config.ringtoneSound, !ringtone.isEmpty {
      configuration.ringtoneSound = ringtone
    }
    if let iconName = config.iconAssetName,
      !iconName.isEmpty,
      let image = UIImage(named: iconName),
      let pngData = image.pngData()
    {
      configuration.iconTemplateImageData = pngData
    }
    return configuration
  }

  // MARK: - Outbound Calls from Dart to CallKit

  func reportIncomingCall(_ request: WireIncomingCallRequest) async throws {
    try ensureCallCapacity(excludingCallId: request.callId)
    let uuid = allocateUuid(for: request.callId)

    try configureVoiceAudioSession()

    let update = makeCallUpdate(
      handle: request.handle,
      handleType: request.handleType,
      displayName: request.displayName,
      hasVideo: request.hasVideo
    )

    let record = ActiveCallRecord(
      callId: request.callId,
      uuid: uuid,
      handle: request.handle,
      handleType: request.handleType,
      displayName: request.displayName,
      hasVideo: request.hasVideo,
      serverId: request.serverId,
      isOutgoing: false,
      isConnected: false,
      isHeld: false,
      isMuted: false,
      groupWithCallId: nil
    )
    storeCall(record)

    do {
      try await withCheckedThrowingContinuation { (continuation: CheckedContinuation<Void, Error>) in
        provider.reportNewIncomingCall(with: uuid, update: update) { error in
          if let error {
            continuation.resume(throwing: TelecomNativeError.providerError(error.localizedDescription))
          } else {
            continuation.resume()
          }
        }
      }
    } catch {
      removeCall(callId: request.callId)
      throw error
    }
  }

  func startOutgoingCall(_ request: WireOutgoingCallRequest) async throws {
    // Before CallKit is asked: a call it refuses goes out without it, and is heard then
    heardCallId = nil
    audioSession.useRoute(id: nil)
    try ensureCallCapacity(excludingCallId: request.callId)
    let uuid = allocateUuid(for: request.callId)

    try configureVoiceAudioSession()

    let record = ActiveCallRecord(
      callId: request.callId,
      uuid: uuid,
      handle: request.handle,
      handleType: request.handleType,
      displayName: request.displayName,
      hasVideo: request.hasVideo,
      serverId: request.serverId,
      isOutgoing: true,
      isConnected: false,
      isHeld: false,
      isMuted: false,
      groupWithCallId: nil
    )
    storeCall(record)
    heardCallId = request.callId

    let cxHandle = Self.mapHandle(request.handle, type: request.handleType)
    let startAction = CXStartCallAction(call: uuid, handle: cxHandle)
    startAction.isVideo = request.hasVideo
    startAction.contactIdentifier = request.displayName
    let transaction = CXTransaction(action: startAction)

    do {
      try await requestTransaction(transaction)
      let update = makeCallUpdate(
        handle: request.handle,
        handleType: request.handleType,
        displayName: request.displayName,
        hasVideo: request.hasVideo
      )
      provider.reportCall(with: uuid, updated: update)
    } catch {
      heardCallId = nil
      removeCall(callId: request.callId)
      throw error
    }
  }

  func updateCall(_ update: WireCallUpdate) throws {
    guard var record = callsById[update.callId] else {
      throw TelecomNativeError.callNotFound(update.callId)
    }
    if let displayName = update.displayName {
      record.displayName = displayName
    }
    if let handle = update.handle {
      record.handle = handle
    }
    if let handleType = update.handleType {
      record.handleType = handleType
    }
    if let hasVideo = update.hasVideo {
      record.hasVideo = hasVideo
    }
    callsById[update.callId] = record

    let cxUpdate = makeCallUpdate(
      handle: record.handle,
      handleType: record.handleType,
      displayName: record.displayName,
      hasVideo: record.hasVideo,
      supportsHolding: update.supportsHolding ?? true,
      supportsGrouping: update.supportsGrouping ?? (config.maxCallsPerCallGroup >= 2),
      supportsDtmf: update.supportsDtmf ?? true
    )
    provider.reportCall(with: record.uuid, updated: cxUpdate)
  }

  func reportOutgoingCallConnecting(callId: String) throws {
    guard let record = callsById[callId] else {
      throw TelecomNativeError.callNotFound(callId)
    }
    provider.reportOutgoingCall(with: record.uuid, startedConnectingAt: now())
  }

  func reportCallConnected(callId: String) async throws {
    guard var record = callsById[callId] else {
      throw TelecomNativeError.callNotFound(callId)
    }
    let wasConnected = record.isConnected
    record.isConnected = true
    record.isHeld = false
    callsById[callId] = record
    if record.isOutgoing {
      provider.reportOutgoingCall(with: record.uuid, connectedAt: now())
    } else if !wasConnected {
      let answerAction = CXAnswerCallAction(call: record.uuid)
      try await requestTransaction(CXTransaction(action: answerAction))
    }
  }

  func setHeld(callId: String, held: Bool) async throws {
    guard let record = callsById[callId] else {
      throw TelecomNativeError.callNotFound(callId)
    }
    let action = CXSetHeldCallAction(call: record.uuid, onHold: held)
    try await requestTransaction(CXTransaction(action: action))
    if var updated = callsById[callId] {
      updated.isHeld = held
      callsById[callId] = updated
    }
  }

  func setMuted(callId: String, muted: Bool) async throws {
    guard let record = callsById[callId] else {
      throw TelecomNativeError.callNotFound(callId)
    }
    let action = CXSetMutedCallAction(call: record.uuid, muted: muted)
    try await requestTransaction(CXTransaction(action: action))
    if var updated = callsById[callId] {
      updated.isMuted = muted
      callsById[callId] = updated
    }
  }

  func swapCalls(activeCallId: String, heldCallId: String) async throws {
    guard let activeRecord = callsById[activeCallId] else {
      throw TelecomNativeError.callNotFound(activeCallId)
    }
    guard let heldRecord = callsById[heldCallId] else {
      throw TelecomNativeError.callNotFound(heldCallId)
    }
    let holdAction = CXSetHeldCallAction(call: activeRecord.uuid, onHold: true)
    let unholdAction = CXSetHeldCallAction(call: heldRecord.uuid, onHold: false)
    try await requestTransaction(CXTransaction(actions: [holdAction, unholdAction]))
    if var updatedActive = callsById[activeCallId] {
      updatedActive.isHeld = true
      callsById[activeCallId] = updatedActive
    }
    if var updatedHeld = callsById[heldCallId] {
      updatedHeld.isHeld = false
      callsById[heldCallId] = updatedHeld
    }
  }

  func groupCalls(callId: String, groupWithCallId: String) async throws {
    guard let first = callsById[callId] else {
      throw TelecomNativeError.callNotFound(callId)
    }
    guard let second = callsById[groupWithCallId] else {
      throw TelecomNativeError.callNotFound(groupWithCallId)
    }
    let action = CXSetGroupCallAction(call: first.uuid, callUUIDToGroupWith: second.uuid)
    try await requestTransaction(CXTransaction(action: action))
    if var updatedFirst = callsById[callId] {
      updatedFirst.groupWithCallId = groupWithCallId
      callsById[callId] = updatedFirst
    }
    if var updatedSecond = callsById[groupWithCallId] {
      updatedSecond.groupWithCallId = callId
      callsById[groupWithCallId] = updatedSecond
    }
  }

  func endCall(callId: String, reason: WireEndReason) async throws {
    guard let record = callsById[callId] else {
      return
    }
    let isLocalEnd = reason == .localEnded || (reason == .declined && !record.isOutgoing && !record.isConnected)
    removeCall(callId: callId)
    if isLocalEnd {
      let endAction = CXEndCallAction(call: record.uuid)
      try await requestTransaction(CXTransaction(action: endAction))
    } else {
      let cxReason = Self.mapEndReason(reason)
      provider.reportCall(with: record.uuid, endedAt: now(), reason: cxReason)
    }
    cleanupAfterCallEnd()
  }

  // MARK: - Audio and Proximity

  func getAudioRoutes() -> [WireAudioRoute] {
    audioSession.availableRoutes()
  }

  func getCurrentAudioRoute() -> WireAudioRoute? {
    audioSession.currentRoute()
  }

  func setAudioRoute(routeId: String) throws {
    try audioSession.selectRoute(id: routeId)
    // The speaker tapped while the only call still rings counts for it too
    let only = callsById.count == 1 ? callsById.values.first : nil
    if let callId = heardCallId ?? (only?.isHeld == false ? only?.callId : nil) {
      callsById[callId]?.chosenRouteId = routeId
    }
    emitCurrentAudioRoutes()
  }

  func setProximityEnabled(_ enabled: Bool) {
    proximityMonitor.isEnabled = enabled
  }

  // MARK: - PushKit and Alert Notifications

  func registerForPush() async -> WirePushTokens {
    pushRegistry.startVoipRegistration(
      onTokenChanged: { [weak self] _ in
        self?.emitPushTokens()
      },
      onVoipPushReceived: { [weak self] payload, completion in
        self?.handlePushPayload(payload, channel: .voip, completion: completion)
      }
    )
    pushRegistry.registerForAlertRemoteNotifications()
    let tokens = currentPushTokens()
    emit(.pushTokensChanged(tokens: tokens))
    return tokens
  }

  func didUpdateAlertToken(_ token: String?) {
    pushRegistry.updateAlertToken(token)
    emitPushTokens()
  }

  /// Exercises the same native push handler path used by PushKit and APNs.
  func simulatePush(_ payload: WirePushWakePayload) async {
    let channel: PushDeliveryChannel = payload.kind == .incomingCall ? .voip : .alert
    await withCheckedContinuation { (continuation: CheckedContinuation<Void, Never>) in
      handlePushPayload(payload, channel: channel) {
        continuation.resume()
      }
    }
  }

  /// A call push of a phone system this phone is not signed in to (#869) rings nothing. iOS wants
  /// every VoIP push reported, so its call ends as it is reported. Dart hears of it without a
  /// call, and starts for it: the id may be a new one of a phone system it knows.
  private func endUnknownSystemsCall(
    _ payload: WirePushWakePayload,
    channel: PushDeliveryChannel,
    completion: @escaping () -> Void
  ) {
    if channel == .voip {
      let uuid = UUID()
      let update = makeCallUpdate(
        handle: "",
        handleType: .generic,
        displayName: config.provisionalCallerName,
        hasVideo: false
      )
      provider.reportNewIncomingCall(with: uuid, update: update) { [weak self] error in
        if error == nil, let self {
          self.provider.reportCall(with: uuid, endedAt: self.now(), reason: .answeredElsewhere)
        }
        completion()
      }
    } else {
      completion()
    }
    emit(.pushWakeReceived(payload: payload, provisionalCallId: nil))
    if eventSink == nil {
      _ = backgroundEngineStarter.ensureEngineRunning()
    }
  }

  /// Handles a push payload synchronously so PushKit VoIP pushes always report to CallKit immediately.
  func handlePushPayload(
    _ payload: WirePushWakePayload,
    channel: PushDeliveryChannel,
    completion: @escaping () -> Void
  ) {
    let key = "\(payload.serverId):\(payload.handle)"

    switch payload.kind {
    case .incomingCall:
      if let known = config.pushServerIds, !known.contains(payload.serverId) {
        endUnknownSystemsCall(payload, channel: channel, completion: completion)
        return
      }
      let existingCallId =
        payload.callId.flatMap { callsById[$0] != nil ? $0 : nil }
        ?? pushKeyToCallId[key].flatMap { callsById[$0] != nil ? $0 : nil }

      // The wake's handle is an opaque id, not the caller: CallKit shows no number (and keeps
      // none in Recents) until Dart names the caller from the server.
      let update = makeCallUpdate(
        handle: "",
        handleType: .generic,
        displayName: config.provisionalCallerName,
        hasVideo: payload.hasVideo
      )

      if let existingCallId {
        if channel == .voip {
          let placeholderUuid = UUID()
          provider.reportNewIncomingCall(with: placeholderUuid, update: update) { [weak self] error in
            if error == nil, let self {
              self.provider.reportCall(
                with: placeholderUuid,
                endedAt: self.now(),
                reason: .answeredElsewhere
              )
            }
            completion()
          }
        } else {
          completion()
        }
        emit(.pushWakeReceived(payload: payload, provisionalCallId: existingCallId))
        if eventSink == nil {
          _ = backgroundEngineStarter.ensureEngineRunning()
        }
        return
      }

      let callId = payload.callId ?? UUID().uuidString.lowercased()
      try? configureVoiceAudioSession()

      if payload.alreadyEnded {
        // Apple terminates apps that receive a VoIP push without calling reportNewIncomingCall.
        // Report a fresh UUID immediately and end it in the completion handler.
        let goneUuid = UUID()
        provider.reportNewIncomingCall(with: goneUuid, update: update) { [weak self] error in
          guard let self else {
            completion()
            return
          }
          if error == nil {
            self.provider.reportCall(with: goneUuid, endedAt: self.now(), reason: .answeredElsewhere)
          }
          self.emit(.callEnded(callId: callId, reason: .answeredElsewhere))
          completion()
        }
        emit(.pushWakeReceived(payload: payload, provisionalCallId: callId))
        if eventSink == nil {
          _ = backgroundEngineStarter.ensureEngineRunning()
        }
        return
      }

      let limit = max(1, min(2, Int(config.maxCallGroups)))
      if callsById.count >= limit {
        if channel == .voip {
          let overflowUuid = UUID()
          provider.reportNewIncomingCall(with: overflowUuid, update: update) { [weak self] error in
            guard let self else {
              completion()
              return
            }
            if error == nil {
              self.provider.reportCall(
                with: overflowUuid,
                endedAt: self.now(),
                reason: .answeredElsewhere
              )
            }
            self.emit(.callEnded(callId: callId, reason: .failed))
            completion()
          }
        } else {
          emit(.callEnded(callId: callId, reason: .failed))
          completion()
        }
        emit(.pushWakeReceived(payload: payload, provisionalCallId: callId))
        return
      }

      let uuid = allocateUuid(for: callId)
      let record = ActiveCallRecord(
        callId: callId,
        uuid: uuid,
        handle: "",
        handleType: .generic,
        displayName: config.provisionalCallerName,
        hasVideo: payload.hasVideo,
        serverId: payload.serverId,
        isOutgoing: false,
        isConnected: false,
        isHeld: false,
        isMuted: false,
        groupWithCallId: nil
      )
      storeCall(record)
      pushKeyToCallId[key] = callId

      // CallKit report runs synchronously here before Flutter runs.
      provider.reportNewIncomingCall(with: uuid, update: update) { [weak self] error in
        if error != nil {
          self?.removeCall(callId: callId)
        }
        completion()
      }

      emit(.pushWakeReceived(payload: payload, provisionalCallId: callId))
      if eventSink == nil {
        _ = backgroundEngineStarter.ensureEngineRunning()
      }

    case .callEndedElsewhere:
      let existingCallId = payload.callId ?? pushKeyToCallId.removeValue(forKey: key)
      if let existingCallId, let existing = callsById[existingCallId] {
        removeCall(callId: existingCallId)
        provider.reportCall(with: existing.uuid, endedAt: now(), reason: .answeredElsewhere)
        emit(.callEnded(callId: existingCallId, reason: .answeredElsewhere))
        cleanupAfterCallEnd()
      }

      if channel == .voip {
        // Satisfy Apple's mandatory reportNewIncomingCall requirement if delivered on VoIP channel.
        let placeholderUuid = UUID()
        let update = makeCallUpdate(
          handle: "",
          handleType: .generic,
          displayName: config.provisionalCallerName,
          hasVideo: false
        )
        provider.reportNewIncomingCall(with: placeholderUuid, update: update) { [weak self] error in
          guard let self else {
            completion()
            return
          }
          if error == nil {
            self.provider.reportCall(with: placeholderUuid, endedAt: self.now(), reason: .answeredElsewhere)
          }
          completion()
        }
      } else {
        completion()
      }

      emit(.pushWakeReceived(payload: payload, provisionalCallId: existingCallId))

    case .alert:
      if channel == .voip {
        let placeholderUuid = UUID()
        let update = makeCallUpdate(
          handle: "",
          handleType: .generic,
          displayName: config.provisionalCallerName,
          hasVideo: false
        )
        provider.reportNewIncomingCall(with: placeholderUuid, update: update) { [weak self] error in
          guard let self else {
            completion()
            return
          }
          if error == nil {
            self.provider.reportCall(with: placeholderUuid, endedAt: self.now(), reason: .answeredElsewhere)
          }
          completion()
        }
      } else {
        completion()
      }
      emit(.pushWakeReceived(payload: payload, provisionalCallId: nil))
    }
  }

  // MARK: - Permissions

  func getPermissionsStatus() async -> WirePermissionsStatus {
    let authorized = await pushRegistry.notificationsAuthorized()
    return WirePermissionsStatus(
      notificationsGranted: authorized,
      fullScreenIntentGranted: true,
      bluetoothConnectGranted: true,
      batteryOptimizationRestricted: false,
      phoneAccountEnabled: true,
      pushCompiledIn: true
    )
  }

  func requestPermissions() async -> WirePermissionsStatus {
    let granted = await pushRegistry.requestNotificationAuthorization()
    if granted {
      pushRegistry.registerForAlertRemoteNotifications()
    }
    return WirePermissionsStatus(
      notificationsGranted: granted,
      fullScreenIntentGranted: true,
      bluetoothConnectGranted: true,
      batteryOptimizationRestricted: false,
      phoneAccountEnabled: true,
      pushCompiledIn: true
    )
  }

  // MARK: - CallKitProviderEventDelegate

  func providerDidReset() {
    let existing = Array(callsById.keys)
    callsById.removeAll()
    callIdByUuid.removeAll()
    pushKeyToCallId.removeAll()
    recentlyHeldCallId = nil
    heardCallId = nil
    cleanupAfterCallEnd()
    if isAudioSessionActive {
      isAudioSessionActive = false
      emit(.audioSessionStateChanged(active: false))
    }
    for callId in existing {
      emit(.callEnded(callId: callId, reason: .failed))
    }
  }

  func providerPerformStartCall(
    uuid: UUID,
    handle: String,
    hasVideo: Bool,
    fulfill: @escaping () -> Void,
    fail: @escaping () -> Void
  ) {
    do {
      try configureVoiceAudioSession()
    } catch {
      fail()
      return
    }

    if let existingCallId = callIdByUuid[uuid] {
      fulfill()
      _ = existingCallId
      return
    }

    // System-initiated outgoing call (for example redial from Recents or CarPlay).
    let callId = uuid.uuidString.lowercased()
    let record = ActiveCallRecord(
      callId: callId,
      uuid: uuid,
      handle: handle,
      handleType: .phoneNumber,
      displayName: nil,
      hasVideo: hasVideo,
      serverId: nil,
      isOutgoing: true,
      isConnected: false,
      isHeld: false,
      isMuted: false,
      groupWithCallId: nil
    )
    storeCall(record)
    hear(callId)
    emit(.outgoingCallStarted(callId: callId, handle: handle, hasVideo: hasVideo))
    fulfill()
  }

  func providerPerformAnswerCall(
    uuid: UUID,
    fulfill: @escaping () -> Void,
    fail: @escaping () -> Void
  ) {
    guard let callId = callIdByUuid[uuid], var record = callsById[callId] else {
      fail()
      return
    }
    let alreadyConnected = record.isConnected
    try? configureVoiceAudioSession()
    record.isConnected = true
    record.isHeld = false
    callsById[callId] = record
    hear(callId)
    if recentlyHeldCallId != nil && recentlyHeldCallId != callId {
      recentlyHeldCallId = nil
    }
    if !alreadyConnected {
      emit(.callAnswered(callId: callId))
    }
    fulfill()
  }

  func providerPerformEndCall(
    uuid: UUID,
    fulfill: @escaping () -> Void,
    fail: @escaping () -> Void
  ) {
    guard let callId = callIdByUuid[uuid], let record = callsById[callId] else {
      fulfill()
      return
    }
    let reason: WireEndReason = (!record.isOutgoing && !record.isConnected) ? .declined : .localEnded
    removeCall(callId: callId)
    emit(.callEnded(callId: callId, reason: reason))
    cleanupAfterCallEnd()
    fulfill()
  }

  func providerPerformSetHeld(
    uuid: UUID,
    onHold: Bool,
    fulfill: @escaping () -> Void,
    fail: @escaping () -> Void
  ) {
    guard let callId = callIdByUuid[uuid], var record = callsById[callId] else {
      fail()
      return
    }
    record.isHeld = onHold
    callsById[callId] = record
    if !onHold {
      hear(callId)
    }
    emit(.callHeld(callId: callId, held: onHold))

    if onHold {
      recentlyHeldCallId = callId
    } else if let heldId = recentlyHeldCallId,
      heldId != callId,
      let heldRecord = callsById[heldId],
      heldRecord.isHeld
    {
      recentlyHeldCallId = nil
      emit(.callsSwapped(activeCallId: callId, heldCallId: heldId))
    }

    fulfill()
  }

  func providerPerformSetMuted(
    uuid: UUID,
    muted: Bool,
    fulfill: @escaping () -> Void,
    fail: @escaping () -> Void
  ) {
    guard let callId = callIdByUuid[uuid], var record = callsById[callId] else {
      fail()
      return
    }
    record.isMuted = muted
    callsById[callId] = record
    emit(.callMuted(callId: callId, muted: muted))
    fulfill()
  }

  func providerPerformPlayDtmf(
    uuid: UUID,
    digits: String,
    fulfill: @escaping () -> Void,
    fail: @escaping () -> Void
  ) {
    guard let callId = callIdByUuid[uuid] else {
      fail()
      return
    }
    emit(.callDtmf(callId: callId, digits: digits))
    fulfill()
  }

  func providerPerformSetGroup(
    uuid: UUID,
    groupWithUuid: UUID?,
    fulfill: @escaping () -> Void,
    fail: @escaping () -> Void
  ) {
    guard let callId = callIdByUuid[uuid], var record = callsById[callId] else {
      fail()
      return
    }
    let groupWithId = groupWithUuid.flatMap { callIdByUuid[$0] }
    record.groupWithCallId = groupWithId
    callsById[callId] = record
    if let groupWithId, var peer = callsById[groupWithId] {
      peer.groupWithCallId = callId
      callsById[groupWithId] = peer
    }
    emit(.callsGrouped(callId: callId, groupWithCallId: groupWithId))
    fulfill()
  }

  /// Plays a call tone on the call's audio session, or as soon as CallKit
  /// activates it.
  func playTone(_ tone: NativeCallTone) {
    stopTone()
    if isAudioSessionActive {
      tonePlayer.play(tone)
      playingTone = tone
    } else {
      pendingTone = tone
    }
  }

  func stopTone() {
    pendingTone = nil
    if playingTone != nil {
      tonePlayer.stop()
      playingTone = nil
    }
  }

  func providerDidActivateAudioSession() {
    isAudioSessionActive = true
    // CallKit activates the session again after hold and after another
    // call; the speaker override does not survive that (#797).
    audioSession.reapplyChosenRoute()
    if let tone = pendingTone {
      pendingTone = nil
      tonePlayer.play(tone)
      playingTone = tone
    }
    emit(.audioSessionStateChanged(active: true))
    emitCurrentAudioRoutes()
  }

  func providerDidDeactivateAudioSession() {
    isAudioSessionActive = false
    if playingTone != nil {
      tonePlayer.stop()
      playingTone = nil
    }
    // A call that goes on (on hold, or beside another call) keeps the route the
    // person chose for the next activation (#797).
    if callsById.isEmpty {
      audioSession.resetVoiceChatOverrides()
    }
    emit(.audioSessionStateChanged(active: false))
  }

  // MARK: - Helpers

  private func configureVoiceAudioSession() throws {
    do {
      try audioSession.configureForVoiceChat()
    } catch {
      throw TelecomNativeError.providerError(error.localizedDescription)
    }
  }

  private func ensureCallCapacity(excludingCallId: String) throws {
    let limit = max(1, min(2, Int(config.maxCallGroups)))
    let activeCount = callsById.keys.filter { $0 != excludingCallId }.count
    if activeCount >= limit {
      throw TelecomNativeError.callLimitReached(limit)
    }
  }

  private func allocateUuid(for callId: String) -> UUID {
    if let existing = callsById[callId] {
      return existing.uuid
    }
    if let parsed = UUID(uuidString: callId) {
      return parsed
    }
    return UUID()
  }

  private func storeCall(_ record: ActiveCallRecord) {
    callsById[record.callId] = record
    callIdByUuid[record.uuid] = record.callId
  }

  /// The person hears [callId] from now on, on the route they chose for it.
  private func hear(_ callId: String) {
    heardCallId = callId
    audioSession.useRoute(id: callsById[callId]?.chosenRouteId)
  }

  /// The call the person heard is gone: the one that goes on beside it is heard now.
  private func hearNext(after gone: ActiveCallRecord) {
    heardCallId = nil
    guard let next = callsById.values.first(where: { !$0.isHeld && ($0.isConnected || $0.isOutgoing) }) else {
      return
    }
    if next.groupWithCallId == gone.callId || gone.groupWithCallId == next.callId {
      // Merged: the conversation goes on as it sounds
      callsById[next.callId]?.chosenRouteId = gone.chosenRouteId
      heardCallId = next.callId
    } else {
      hear(next.callId)
    }
  }

  private func removeCall(callId: String) {
    if let record = callsById.removeValue(forKey: callId) {
      callIdByUuid.removeValue(forKey: record.uuid)
      if heardCallId == callId {
        hearNext(after: record)
      }
    }
    pushKeyToCallId = pushKeyToCallId.filter { $0.value != callId }
    if recentlyHeldCallId == callId {
      recentlyHeldCallId = nil
    }
  }

  private func cleanupAfterCallEnd() {
    if callsById.isEmpty {
      proximityMonitor.isEnabled = false
      audioSession.resetVoiceChatOverrides()
    }
  }

  private func requestTransaction(_ transaction: CXTransaction) async throws {
    try await withCheckedThrowingContinuation { (continuation: CheckedContinuation<Void, Error>) in
      controller.request(transaction) { error in
        if let error {
          continuation.resume(throwing: TelecomNativeError.providerError(error.localizedDescription))
        } else {
          continuation.resume()
        }
      }
    }
  }

  private func makeCallUpdate(
    handle: String,
    handleType: WireHandleType,
    displayName: String?,
    hasVideo: Bool,
    supportsHolding: Bool = true,
    supportsGrouping: Bool? = nil,
    supportsDtmf: Bool = true
  ) -> CXCallUpdate {
    let update = CXCallUpdate()
    update.remoteHandle = Self.mapHandle(handle, type: handleType)
    update.localizedCallerName = displayName
    update.hasVideo = hasVideo
    update.supportsHolding = supportsHolding
    update.supportsGrouping = supportsGrouping ?? (config.maxCallsPerCallGroup >= 2)
    update.supportsUngrouping = update.supportsGrouping
    update.supportsDTMF = supportsDtmf
    return update
  }

  /// The wakes of the last two minutes, each handed out once (#872).
  func takeRecentWakes() -> [(payload: WirePushWakePayload, provisionalCallId: String?)] {
    let oldest = now().addingTimeInterval(-Self.recentWakeWindow)
    let out = recentWakes.filter { $0.at >= oldest }.map { (payload: $0.payload, provisionalCallId: $0.provisionalCallId) }
    recentWakes.removeAll()
    return out
  }

  private func emit(_ event: TelecomManagerEvent) {
    if case .pushWakeReceived(let payload, let provisionalCallId) = event {
      recentWakes.append((at: now(), payload: payload, provisionalCallId: provisionalCallId))
      if recentWakes.count > 16 { recentWakes.removeFirst(recentWakes.count - 16) }
    }
    if let eventSink {
      eventSink(event)
    } else {
      bufferedEvents.append(event)
    }
  }

  private func emitCurrentAudioRoutes() {
    let routes = audioSession.availableRoutes()
    let current = routes.first(where: { $0.isCurrent })
    emit(.audioRoutesChanged(routes: routes, current: current))
  }

  private func currentPushTokens() -> WirePushTokens {
    WirePushTokens(
      voipToken: pushRegistry.voipToken,
      alertToken: pushRegistry.alertToken,
      fcmToken: nil,
      pushCompiledIn: true
    )
  }

  private func emitPushTokens() {
    emit(.pushTokensChanged(tokens: currentPushTokens()))
  }

  static func mapHandle(_ value: String, type: WireHandleType) -> CXHandle {
    let cxType: CXHandle.HandleType
    switch type {
    case .phoneNumber:
      cxType = .phoneNumber
    case .generic:
      cxType = .generic
    case .email:
      cxType = .emailAddress
    }
    return CXHandle(type: cxType, value: value)
  }

  static func mapEndReason(_ reason: WireEndReason) -> CXCallEndedReason {
    switch reason {
    case .remoteEnded, .localEnded, .declined:
      return .remoteEnded
    case .answeredElsewhere:
      return .answeredElsewhere
    case .declinedElsewhere:
      return .declinedElsewhere
    case .unanswered:
      return .unanswered
    case .failed:
      return .failed
    }
  }
}
