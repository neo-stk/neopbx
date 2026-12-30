import CallKit
import Foundation
import Testing

@testable import telecom

// Note: CallKit does not display its native system UI or run real PushKit/APNs deliveries in the
// iOS Simulator. These tests run on the iOS Simulator in CI with CXProvider, CXCallController,
// AVAudioSession, UIDevice proximity and PKPushRegistry behind protocols so every branch of
// TelecomCallManager is exercised deterministically.

@MainActor
private final class FakeCallKitProvider: CallKitProviderProtocol {
  weak var eventDelegate: CallKitProviderEventDelegate?
  var configuration: CXProviderConfiguration = CXProviderConfiguration()

  struct ReportedIncoming {
    let uuid: UUID
    let update: CXCallUpdate
    let reportedBeforeFlutter: Bool
  }

  struct ReportedEnd {
    let uuid: UUID
    let reason: CXCallEndedReason
  }

  var incomingCalls: [ReportedIncoming] = []
  var updatedCalls: [(UUID, CXCallUpdate)] = []
  var connectingCalls: [UUID] = []
  var connectedCalls: [UUID] = []
  var endedCalls: [ReportedEnd] = []
  var reportIncomingError: Error?
  var flutterIsRunningCheck: (() -> Bool)?

  func reportNewIncomingCall(
    with uuid: UUID,
    update: CXCallUpdate,
    completion: @MainActor @escaping (Error?) -> Void
  ) {
    let beforeFlutter = !(flutterIsRunningCheck?() ?? true)
    incomingCalls.append(
      ReportedIncoming(uuid: uuid, update: update, reportedBeforeFlutter: beforeFlutter)
    )
    completion(reportIncomingError)
  }

  func reportCall(with uuid: UUID, updated update: CXCallUpdate) {
    updatedCalls.append((uuid, update))
  }

  func reportOutgoingCall(with uuid: UUID, startedConnectingAt dateConnected: Date?) {
    connectingCalls.append(uuid)
  }

  func reportOutgoingCall(with uuid: UUID, connectedAt dateConnected: Date?) {
    connectedCalls.append(uuid)
  }

  func reportCall(
    with uuid: UUID,
    endedAt dateEnded: Date?,
    reason endedReason: CXCallEndedReason
  ) {
    endedCalls.append(ReportedEnd(uuid: uuid, reason: endedReason))
  }

  func invalidate() {}
}

@MainActor
private final class FakeCallKitController: CallKitControllerProtocol {
  var transactions: [CXTransaction] = []
  var nextError: Error?

  func request(
    _ transaction: CXTransaction,
    completion: @MainActor @escaping (Error?) -> Void
  ) {
    transactions.append(transaction)
    let error = nextError
    nextError = nil
    completion(error)
  }
}

@MainActor
private final class FakeAudioSession: AudioSessionProtocol {
  var onRouteChanged: (() -> Void)?
  var configureVoiceChatCount = 0
  var resetOverridesCount = 0
  var reapplyCount = 0
  var routes: [WireAudioRoute] = [
    WireAudioRoute(id: "earpiece", name: "Earpiece", type: .earpiece, isCurrent: true),
    WireAudioRoute(id: "speaker", name: "Speaker", type: .speaker, isCurrent: false),
    WireAudioRoute(id: "bt-1", name: "Bluetooth headset", type: .bluetooth, isCurrent: false),
    WireAudioRoute(id: "wired-1", name: "USB headset", type: .wired, isCurrent: false),
    WireAudioRoute(id: "car-1", name: "CarPlay", type: .car, isCurrent: false),
  ]

  func configureForVoiceChat() throws {
    configureVoiceChatCount += 1
  }

  func resetVoiceChatOverrides() {
    resetOverridesCount += 1
  }

  func availableRoutes() -> [WireAudioRoute] {
    routes
  }

  func currentRoute() -> WireAudioRoute? {
    routes.first(where: { $0.isCurrent })
  }

  func reapplyChosenRoute() {
    reapplyCount += 1
  }

  func useRoute(id: String?) {
    show(id ?? "earpiece")
  }

  func selectRoute(id: String) throws {
    guard routes.contains(where: { $0.id == id }) else {
      throw TelecomNativeError.routeNotFound(id)
    }
    show(id)
  }

  private func show(_ id: String) {
    routes = routes.map { route in
      WireAudioRoute(
        id: route.id,
        name: route.name,
        type: route.type,
        isCurrent: route.id == id
      )
    }
  }
}

@MainActor
private final class FakeProximityMonitor: ProximityMonitorProtocol {
  var isEnabled: Bool = false
  var isNear: Bool = false
  var onProximityChanged: ((Bool) -> Void)?

  func simulateNear(_ near: Bool) {
    isNear = near
    onProximityChanged?(near)
  }
}

private final class MemoryProvisionalNameStore: ProvisionalNameStoreProtocol {
  var name: String?

  init(name: String? = nil) {
    self.name = name
  }

  func load() -> String? { name }
  func save(_ name: String) { self.name = name }
}

@MainActor
private final class MemoryPushServerIdStore: PushServerIdStoreProtocol {
  var ids: [String]?
  var isReadable = true

  func load() -> [String]? { ids }
  func save(_ ids: [String]) { self.ids = ids }
}

@MainActor
private final class FakePushRegistry: PushRegistryProtocol {
  var voipToken: String? = "01020304"
  var alertToken: String?
  var authorized: Bool = true
  var alertRegistrationCount = 0
  private var tokenCallback: (@MainActor (String?) -> Void)?
  private var pushCallback: (@MainActor (WirePushWakePayload, @escaping () -> Void) -> Void)?

  func startVoipRegistration(
    onTokenChanged: @MainActor @escaping (String?) -> Void,
    onVoipPushReceived: @MainActor @escaping (WirePushWakePayload, @escaping () -> Void) -> Void
  ) {
    tokenCallback = onTokenChanged
    pushCallback = onVoipPushReceived
  }

  func updateAlertToken(_ token: String?) {
    alertToken = token
  }

  func notificationsAuthorized() async -> Bool {
    authorized
  }

  func requestNotificationAuthorization() async -> Bool {
    authorized = true
    return true
  }

  func registerForAlertRemoteNotifications() {
    alertRegistrationCount += 1
  }

  func deliverVoipToken(_ token: String?) {
    voipToken = token
    tokenCallback?(token)
  }

  func deliverVoipPush(_ payload: WirePushWakePayload, completion: @escaping () -> Void) {
    pushCallback?(payload, completion)
  }
}

@MainActor
private final class FakeBackgroundEngineStarter: BackgroundEngineStarterProtocol {
  var startedCount = 0
  var isRunning = false

  func ensureEngineRunning() -> Bool {
    startedCount += 1
    isRunning = true
    return true
  }
}

@MainActor
private final class FakeTonePlayer: CallTonePlayerProtocol {
  var played: [NativeCallTone] = []
  var stopCount = 0

  func play(_ tone: NativeCallTone) {
    played.append(tone)
  }

  func stop() {
    stopCount += 1
  }
}

@MainActor
struct RunnerTests {

  private struct Harness {
    let manager: TelecomCallManager
    let provider: FakeCallKitProvider
    let controller: FakeCallKitController
    let audio: FakeAudioSession
    let proximity: FakeProximityMonitor
    let push: FakePushRegistry
    let bgEngine: FakeBackgroundEngineStarter
    let tones: FakeTonePlayer
  }

  private func makeHarness(
    names: ProvisionalNameStoreProtocol = NoProvisionalNameStore(),
    serverIds: PushServerIdStoreProtocol? = nil
  ) -> Harness {
    let provider = FakeCallKitProvider()
    let controller = FakeCallKitController()
    let audio = FakeAudioSession()
    let proximity = FakeProximityMonitor()
    let push = FakePushRegistry()
    let bgEngine = FakeBackgroundEngineStarter()
    provider.flutterIsRunningCheck = { bgEngine.isRunning }
    let tones = FakeTonePlayer()

    let manager = TelecomCallManager(
      provider: provider,
      controller: controller,
      audioSession: audio,
      proximityMonitor: proximity,
      pushRegistry: push,
      backgroundEngineStarter: bgEngine,
      provisionalNameStore: names,
      pushServerIdStore: serverIds,
      tonePlayer: tones
    )
    return Harness(
      manager: manager,
      provider: provider,
      controller: controller,
      audio: audio,
      proximity: proximity,
      push: push,
      bgEngine: bgEngine,
      tones: tones
    )
  }

  // The call's tones play only on the session CallKit activated (#796).
  @Test func callTonesWaitForTheActivatedSessionAndStopWithIt() async throws {
    let h = makeHarness()
    h.manager.playTone(.ringback)
    #expect(h.tones.played.isEmpty)
    #expect(h.manager.pendingTone == .ringback)

    h.provider.eventDelegate?.providerDidActivateAudioSession()
    #expect(h.tones.played == [.ringback])
    #expect(h.manager.playingTone == .ringback)

    h.manager.playTone(.busy)
    #expect(h.tones.played == [.ringback, .busy])
    #expect(h.tones.stopCount == 1)

    h.provider.eventDelegate?.providerDidDeactivateAudioSession()
    #expect(h.tones.stopCount == 2)
    #expect(h.manager.playingTone == nil)

    h.manager.playTone(.ended)
    h.manager.stopTone()
    h.provider.eventDelegate?.providerDidActivateAudioSession()
    #expect(h.tones.played == [.ringback, .busy], "a stopped pending tone never starts")
  }

  @Test func callTonesFollowTheGermanCadences() async throws {
    let ringback = NativeCallTone.ringback.pcm()
    #expect(ringback.count == 5 * NativeCallTone.sampleRate)
    // 1 s on, then 4 s silence.
    #expect(ringback[NativeCallTone.sampleRate / 2] != 0 || ringback[NativeCallTone.sampleRate / 2 + 1] != 0)
    #expect(ringback[(NativeCallTone.sampleRate + 10)...].allSatisfy { $0 == 0 })
    #expect(NativeCallTone.ended.loops == false)
    #expect(NativeCallTone.busy.loops)
    let wav = NativeCallTone.busy.wav()
    #expect(String(decoding: wav.prefix(4), as: UTF8.self) == "RIFF")
    #expect(wav.count == 44 + NativeCallTone.busy.pcm().count * 2)
  }

  // A wake that started the app waits for a Dart that starts late (#872).
  @Test func aWakeWaitsForDartToTakeItOnce() async throws {
    let h = makeHarness()
    let wake = WirePushWakePayload(
      handle: "opaque-voip-9",
      serverId: "pbx.example.org",
      kind: .incomingCall,
      callId: nil,
      alreadyEnded: false,
      hasVideo: false
    )
    h.push.deliverVoipPush(wake) {}
    let taken = h.manager.takeRecentWakes()
    #expect(taken.count == 1)
    #expect(taken.first?.payload.handle == "opaque-voip-9")
    #expect(taken.first?.provisionalCallId != nil)
    #expect(h.manager.takeRecentWakes().isEmpty, "each wake is handed out once")
    #expect(wakeKindName(.incomingCall) == "INCOMING_CALL")
  }

  @Test func configuresProviderWithRecentsVideoAndCallGroupLimits() async throws {
    let h = makeHarness()
    h.manager.configure(
      WireTelecomConfig(
        appName: "NeoPBX",
        maxCallGroups: 1,
        maxCallsPerCallGroup: 1,
        supportsVideo: false,
        includesCallsInRecents: false,
        ringtoneSound: "neopbx.caf",
        iconAssetName: nil,
        provisionalCallerName: "Incoming call",
        carSupportEnabled: true
      )
    )

    #expect(h.provider.configuration.maximumCallGroups == 1)
    #expect(h.provider.configuration.maximumCallsPerCallGroup == 1)
    #expect(h.provider.configuration.supportsVideo == false)
    #expect(h.provider.configuration.includesCallsInRecents == false)
    #expect(
      h.provider.configuration.supportedHandleTypes == [.phoneNumber, .generic, .emailAddress]
    )
    #expect(h.manager.currentConfig.ringtoneSound == "neopbx.caf")

    try await h.manager.reportIncomingCall(
      WireIncomingCallRequest(
        callId: "limit-1",
        handle: "+493023125101",
        handleType: .phoneNumber,
        displayName: "Jonas Richter",
        hasVideo: false,
        serverId: nil
      )
    )
    await #expect(throws: TelecomNativeError.callLimitReached(1)) {
      try await h.manager.reportIncomingCall(
        WireIncomingCallRequest(
          callId: "limit-2",
          handle: "+493023125102",
          handleType: .phoneNumber,
          displayName: "Klara Hoffmann",
          hasVideo: false,
          serverId: nil
        )
      )
    }

    h.manager.configure(
      WireTelecomConfig(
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
    )
    #expect(h.provider.configuration.maximumCallGroups == 2)
    #expect(h.provider.configuration.supportsVideo == true)
    #expect(h.provider.configuration.includesCallsInRecents == true)
  }

  @Test func incomingCallSupportsDelayedDisplayNameAndEndReasons() async throws {
    let h = makeHarness()
    var events: [TelecomManagerEvent] = []
    h.manager.attachEventSink { events.append($0) }

    try await h.manager.reportIncomingCall(
      WireIncomingCallRequest(
        callId: "c1",
        handle: "+493023125101",
        handleType: .phoneNumber,
        displayName: nil,
        hasVideo: true,
        serverId: "pbx.example.org"
      )
    )
    #expect(h.provider.incomingCalls.count == 1)
    #expect(h.provider.incomingCalls[0].update.localizedCallerName == nil)
    #expect(h.provider.incomingCalls[0].update.hasVideo == true)
    #expect(h.audio.configureVoiceChatCount == 1)
    // Audio session must not become active until CallKit calls didActivate.
    #expect(h.manager.isAudioSessionActive == false)

    try h.manager.updateCall(
      WireCallUpdate(callId: "c1", displayName: "Anna Weber, Fernhill IT")
    )
    #expect(h.provider.updatedCalls.count == 1)
    #expect(h.provider.updatedCalls[0].1.localizedCallerName == "Anna Weber, Fernhill IT")

    try await h.manager.endCall(callId: "c1", reason: .answeredElsewhere)
    #expect(h.provider.endedCalls.count == 1)
    #expect(h.provider.endedCalls[0].reason == .answeredElsewhere)

    // Verify mapping of the other end reasons.
    #expect(TelecomCallManager.mapEndReason(.remoteEnded) == .remoteEnded)
    #expect(TelecomCallManager.mapEndReason(.answeredElsewhere) == .answeredElsewhere)
    #expect(TelecomCallManager.mapEndReason(.declinedElsewhere) == .declinedElsewhere)
    #expect(TelecomCallManager.mapEndReason(.unanswered) == .unanswered)
    #expect(TelecomCallManager.mapEndReason(.failed) == .failed)
  }

  @Test func callKitActionsEmitAnswerHoldMuteDtmfGroupSwapAndEndEvents() async throws {
    let h = makeHarness()
    var events: [TelecomManagerEvent] = []
    h.manager.attachEventSink { events.append($0) }

    try await h.manager.reportIncomingCall(
      WireIncomingCallRequest(
        callId: "c1",
        handle: "+493023125101",
        handleType: .phoneNumber,
        displayName: "Jonas Richter",
        hasVideo: false,
        serverId: nil
      )
    )
    try await h.manager.reportIncomingCall(
      WireIncomingCallRequest(
        callId: "c2",
        handle: "+493023125102",
        handleType: .phoneNumber,
        displayName: "Klara Hoffmann",
        hasVideo: false,
        serverId: nil
      )
    )

    let uuid1 = try #require(h.manager.uuid(for: "c1"))
    let uuid2 = try #require(h.manager.uuid(for: "c2"))

    var answered1 = false
    h.provider.eventDelegate?.providerPerformAnswerCall(
      uuid: uuid1,
      fulfill: { answered1 = true },
      fail: {}
    )
    #expect(answered1)
    #expect(events.contains(.callAnswered(callId: "c1")))

    var muted1 = false
    h.provider.eventDelegate?.providerPerformSetMuted(
      uuid: uuid1,
      muted: true,
      fulfill: { muted1 = true },
      fail: {}
    )
    #expect(muted1)
    #expect(events.contains(.callMuted(callId: "c1", muted: true)))

    var dtmf1 = false
    h.provider.eventDelegate?.providerPerformPlayDtmf(
      uuid: uuid1,
      digits: "4",
      fulfill: { dtmf1 = true },
      fail: {}
    )
    #expect(dtmf1)
    #expect(events.contains(.callDtmf(callId: "c1", digits: "4")))

    // Swap: hold c1 then unhold c2.
    h.provider.eventDelegate?.providerPerformSetHeld(
      uuid: uuid1,
      onHold: true,
      fulfill: {},
      fail: {}
    )
    h.provider.eventDelegate?.providerPerformSetHeld(
      uuid: uuid2,
      onHold: false,
      fulfill: {},
      fail: {}
    )
    #expect(events.contains(.callHeld(callId: "c1", held: true)))
    #expect(events.contains(.callHeld(callId: "c2", held: false)))
    #expect(events.contains(.callsSwapped(activeCallId: "c2", heldCallId: "c1")))

    // Group two calls.
    h.provider.eventDelegate?.providerPerformSetGroup(
      uuid: uuid1,
      groupWithUuid: uuid2,
      fulfill: {},
      fail: {}
    )
    #expect(events.contains(.callsGrouped(callId: "c1", groupWithCallId: "c2")))

    // End c2 locally from CallKit UI.
    h.provider.eventDelegate?.providerPerformEndCall(
      uuid: uuid2,
      fulfill: {},
      fail: {}
    )
    #expect(events.contains(.callEnded(callId: "c2", reason: .declined)))
  }

  @Test func audioSessionActivatesOnlyOnCallKitCallbacksAndRoutesSwitch() async throws {
    let h = makeHarness()
    var events: [TelecomManagerEvent] = []
    h.manager.attachEventSink { events.append($0) }

    try await h.manager.startOutgoingCall(
      WireOutgoingCallRequest(
        callId: "out-1",
        handle: "+493023125103",
        handleType: .phoneNumber,
        displayName: "Fernhill IT",
        hasVideo: false,
        serverId: nil,
        goesOnWhenRefused: false
      )
    )
    #expect(h.controller.transactions.count == 1)
    #expect(h.controller.transactions[0].actions.first is CXStartCallAction)
    #expect(h.manager.isAudioSessionActive == false)

    h.provider.eventDelegate?.providerDidActivateAudioSession()
    #expect(h.manager.isAudioSessionActive == true)
    #expect(events.contains(.audioSessionStateChanged(active: true)))
    // Each activation applies the chosen route again (#797).
    #expect(h.audio.reapplyCount == 1)

    try h.manager.setAudioRoute(routeId: "car-1")
    #expect(h.manager.getCurrentAudioRoute()?.type == .car)

    try h.manager.setAudioRoute(routeId: "bt-1")
    #expect(h.manager.getCurrentAudioRoute()?.type == .bluetooth)

    #expect(throws: TelecomNativeError.routeNotFound("missing")) {
      try h.manager.setAudioRoute(routeId: "missing")
    }

    h.provider.eventDelegate?.providerDidDeactivateAudioSession()
    #expect(h.manager.isAudioSessionActive == false)
    #expect(events.contains(.audioSessionStateChanged(active: false)))
    // The call goes on, as on hold: its route stays chosen for the next activation (#797).
    #expect(h.audio.resetOverridesCount == 0)
    h.provider.eventDelegate?.providerDidActivateAudioSession()
    #expect(h.audio.reapplyCount == 2)

    try await h.manager.endCall(callId: "out-1", reason: .remoteEnded)
    #expect(h.audio.resetOverridesCount == 1)
  }

  private func outgoing(_ callId: String, _ handle: String) -> WireOutgoingCallRequest {
    WireOutgoingCallRequest(
      callId: callId,
      handle: handle,
      handleType: .phoneNumber,
      displayName: nil,
      hasVideo: false,
      serverId: nil,
      goesOnWhenRefused: false
    )
  }

  private func hold(_ callId: String, _ onHold: Bool, _ h: Harness) throws {
    let uuid = try #require(h.manager.uuid(for: callId))
    h.provider.eventDelegate?.providerPerformSetHeld(uuid: uuid, onHold: onHold, fulfill: {}, fail: {})
  }

  @Test func aCallBesideAHeldOneNeverStartsOnItsSpeaker() async throws {
    let h = makeHarness()
    try await h.manager.startOutgoingCall(outgoing("out-1", "+493023125103"))
    try h.manager.setAudioRoute(routeId: "speaker")
    try hold("out-1", true, h)

    // Placed, an emergency call too
    try await h.manager.startOutgoingCall(outgoing("out-2", "112"))
    #expect(h.audio.currentRoute()?.type == .earpiece)
    h.provider.eventDelegate?.providerDidActivateAudioSession()
    #expect(h.audio.currentRoute()?.type == .earpiece)
    try await h.manager.endCall(callId: "out-2", reason: .remoteEnded)
    #expect(h.audio.currentRoute()?.type == .earpiece)

    // Back to the held one: its speaker
    try hold("out-1", false, h)
    #expect(h.audio.currentRoute()?.type == .speaker)

    // Answered: it rings beside the speaker, and starts without it
    try await h.manager.reportIncomingCall(
      WireIncomingCallRequest(
        callId: "in-1",
        handle: "+493023125104",
        handleType: .phoneNumber,
        displayName: nil,
        hasVideo: false,
        serverId: nil
      )
    )
    #expect(h.audio.currentRoute()?.type == .speaker)
    try hold("out-1", true, h)
    let ringing = try #require(h.manager.uuid(for: "in-1"))
    h.provider.eventDelegate?.providerPerformAnswerCall(uuid: ringing, fulfill: {}, fail: {})
    #expect(h.audio.currentRoute()?.type == .earpiece)
    try h.manager.setAudioRoute(routeId: "bt-1")
    try hold("in-1", true, h)
    try hold("out-1", false, h)
    #expect(h.audio.currentRoute()?.type == .speaker)
    try hold("out-1", true, h)
    try hold("in-1", false, h)
    #expect(h.audio.currentRoute()?.type == .bluetooth)
  }

  @Test func aCallCallKitRefusesIsHeardWithoutTheSpeakerToo() async throws {
    let h = makeHarness()
    try await h.manager.startOutgoingCall(outgoing("out-1", "+493023125103"))
    try h.manager.setAudioRoute(routeId: "speaker")
    try hold("out-1", true, h)

    // It goes out without CallKit
    h.controller.nextError = NSError(domain: "test", code: 1)
    await #expect(throws: (any Error).self) {
      try await h.manager.startOutgoingCall(self.outgoing("out-2", "112"))
    }
    #expect(h.audio.currentRoute()?.type == .earpiece)
    try hold("out-1", false, h)
    #expect(h.audio.currentRoute()?.type == .speaker)
  }

  @Test func whoStaysInAMergedCallKeepsTheRouteItIsHeardOn() async throws {
    let h = makeHarness()
    try await h.manager.startOutgoingCall(outgoing("out-1", "+493023125103"))
    try hold("out-1", true, h)
    try await h.manager.startOutgoingCall(outgoing("out-2", "+493023125104"))
    try await h.manager.reportCallConnected(callId: "out-2")
    try hold("out-1", false, h)
    try await h.manager.groupCalls(callId: "out-1", groupWithCallId: "out-2")
    try h.manager.setAudioRoute(routeId: "speaker")
    try await h.manager.endCall(callId: "out-1", reason: .remoteEnded)
    #expect(h.audio.currentRoute()?.type == .speaker)
  }

  @Test func proximitySensorReportsChangesAndDisablesWhenLastCallEnds() async throws {
    let h = makeHarness()
    var events: [TelecomManagerEvent] = []
    h.manager.attachEventSink { events.append($0) }

    try await h.manager.reportIncomingCall(
      WireIncomingCallRequest(
        callId: "p1",
        handle: "+493023125101",
        handleType: .phoneNumber,
        displayName: nil,
        hasVideo: false,
        serverId: nil
      )
    )
    h.manager.setProximityEnabled(true)
    #expect(h.proximity.isEnabled == true)

    h.proximity.simulateNear(true)
    #expect(events.contains(.proximityChanged(isNear: true)))

    try await h.manager.endCall(callId: "p1", reason: .remoteEnded)
    #expect(h.proximity.isEnabled == false)
  }

  @Test func aColdStartPushRingsInTheStoredLanguageAndConfigureKeepsTheName() async throws {
    let names = MemoryProvisionalNameStore(name: "NeoPBX-Anruf")
    let h = makeHarness(names: names)
    var completed = false
    h.push.deliverVoipPush(
      WirePushWakePayload(
        handle: "cold-1", serverId: "srv", kind: .incomingCall, callId: nil, alreadyEnded: false, hasVideo: false)
    ) {
      completed = true
    }
    #expect(completed == true)
    #expect(h.provider.incomingCalls.count == 1)
    #expect(h.provider.incomingCalls[0].update.localizedCallerName == "NeoPBX-Anruf")

    h.manager.configure(
      WireTelecomConfig(
        appName: "NeoPBX",
        maxCallGroups: 2,
        maxCallsPerCallGroup: 2,
        supportsVideo: false,
        includesCallsInRecents: true,
        ringtoneSound: nil,
        iconAssetName: nil,
        provisionalCallerName: "Appel NeoPBX",
        carSupportEnabled: true
      )
    )
    #expect(names.name == "Appel NeoPBX")
  }

  @Test func onlyASignedInPhoneSystemRingsAlsoAfterANewStart() async throws {
    func configuration(_ ids: [String]?, left: [String]? = nil) -> WireTelecomConfig {
      WireTelecomConfig(
        appName: "NeoPBX",
        maxCallGroups: 2,
        maxCallsPerCallGroup: 2,
        supportsVideo: false,
        includesCallsInRecents: true,
        ringtoneSound: nil,
        iconAssetName: nil,
        provisionalCallerName: "NeoPBX call",
        carSupportEnabled: true,
        pushServerIds: ids,
        leftPushServerIds: left
      )
    }
    func wake(_ handle: String, of serverId: String) -> WirePushWakePayload {
      WirePushWakePayload(
        handle: handle, serverId: serverId, kind: .incomingCall, callId: nil, alreadyEnded: false, hasVideo: false)
    }
    let kept = MemoryPushServerIdStore()
    let first = makeHarness(serverIds: kept)
    // Before the app ever gave a list every wake rings
    first.push.deliverVoipPush(wake("h0", of: "srv-office")) {}
    #expect(first.manager.activeCallIds.count == 1)
    // Also while Dart can't tell whether the ids it has are all
    first.manager.configure(configuration(["srv-new"], left: []))
    #expect(kept.ids == nil)
    #expect(first.manager.currentConfig.pushServerIds == nil)
    first.manager.configure(configuration(["srv-office"]))
    first.manager.configure(configuration(nil))
    #expect(kept.ids == ["srv-office"])

    // A new start knows the list before Dart runs
    let h = makeHarness(serverIds: kept)
    var completed = 0
    h.push.deliverVoipPush(wake("h1", of: "srv-other")) { completed += 1 }
    #expect(completed == 1)
    #expect(h.provider.incomingCalls.count == 1, "iOS wants every VoIP push reported")
    #expect(h.provider.incomingCalls[0].reportedBeforeFlutter)
    #expect(h.provider.endedCalls.map(\.uuid) == h.provider.incomingCalls.map(\.uuid))
    #expect(h.manager.activeCallIds.isEmpty)
    // Dart starts all the same, and hears of it without a call
    #expect(h.bgEngine.startedCount == 1)
    var events: [TelecomManagerEvent] = []
    _ = h.manager.attachEventSink { events.append($0) }
    #expect(events == [.pushWakeReceived(payload: wake("h1", of: "srv-other"), provisionalCallId: nil)])

    h.push.deliverVoipPush(wake("h2", of: "srv-office")) { completed += 1 }
    #expect(completed == 2)
    #expect(h.provider.incomingCalls.count == 2)
    #expect(h.provider.endedCalls.count == 1)
    #expect(h.manager.activeCallIds.count == 1)

    // Before the first unlock no list is taken, neither for this run nor for the next
    kept.isReadable = false
    h.manager.configure(configuration([]))
    #expect(kept.ids == ["srv-office"])
    #expect(h.manager.currentConfig.pushServerIds == ["srv-office"])
    kept.isReadable = true
    // One that Dart can't read yet stays beside a new one, and who signed out leaves
    h.manager.configure(configuration(["srv-new"], left: []))
    #expect(kept.ids == ["srv-office", "srv-new"])
    h.manager.configure(configuration([], left: ["srv-new"]))
    #expect(kept.ids == ["srv-office"])
    h.manager.configure(configuration([]))
    #expect(kept.ids == [])
  }

  @Test func chatAndVoicemailWakesNeverRingAndUnknownKindsDoNotRing() async throws {
    #expect(PushPayloadParser.parse(["handle": "h1", "server_id": "s", "kind": "message"])?.kind == .alert)
    #expect(PushPayloadParser.parse(["handle": "h2", "server_id": "s", "kind": "voicemail"])?.kind == .alert)
    #expect(PushPayloadParser.parse(["handle": "h3", "server_id": "s", "kind": "fax"])?.kind == .alert)
    // A VoIP push carries no kind: it is a call.
    #expect(PushPayloadParser.parse(["handle": "h4", "server_id": "s"])?.kind == .incomingCall)

    let h = makeHarness()
    var events: [TelecomManagerEvent] = []
    _ = h.manager.attachEventSink { events.append($0) }
    for kind in ["message", "voicemail"] {
      let payload = try #require(PushPayloadParser.parse(["handle": "h-\(kind)", "server_id": "s", "kind": kind]))
      h.manager.handlePushPayload(payload, channel: .alert) {}
    }
    #expect(h.provider.incomingCalls.isEmpty)
    #expect(events.filter { if case .pushWakeReceived = $0 { return true } else { return false } }.count == 2)
  }

  @Test func voipPushReportsToCallKitBeforeFlutterRunsAndHandlesEndedElsewhereAndAlreadyGone() async throws {
    let h = makeHarness()

    // Cold start before Dart runs: registerForPush() has NOT been called yet.
    // PushKit VoIP listener must already be active from TelecomCallManager.init.
    let wakePayload = WirePushWakePayload(
      handle: "opaque-voip-7",
      serverId: "pbx.example.org",
      kind: .incomingCall,
      callId: nil,
      alreadyEnded: false,
      hasVideo: false
    )

    var completionCalled = false
    h.push.deliverVoipPush(wakePayload) {
      completionCalled = true
    }

    #expect(completionCalled == true)
    #expect(h.provider.incomingCalls.count == 1)
    #expect(h.provider.incomingCalls[0].reportedBeforeFlutter == true)
    // The wake's handle is not the caller: CallKit gets no number until Dart names the call.
    #expect(h.provider.incomingCalls[0].update.remoteHandle?.value == "")
    #expect(h.provider.incomingCalls[0].update.localizedCallerName == "Incoming call")
    #expect(h.bgEngine.startedCount == 1)

    // Attach background engine sink, then attach UI engine sink and verify detaching the old sink
    // does not drop the new UI engine's event sink.
    var events: [TelecomManagerEvent] = []
    let bgSinkId = h.manager.attachEventSink { events.append($0) }
    _ = h.manager.attachEventSink { events.append($0) }
    h.manager.detachEventSink(id: bgSinkId)

    let wakeEvent = try #require(
      events.first { event in
        if case .pushWakeReceived = event { return true }
        return false
      }
    )
    guard case .pushWakeReceived(let deliveredPayload, let provisionalCallId) = wakeEvent else {
      Issue.record("Expected pushWakeReceived event")
      return
    }
    #expect(deliveredPayload.handle == "opaque-voip-7")
    let callId = try #require(provisionalCallId)

    // Dart updates the display name after fetching caller details from the server.
    try h.manager.updateCall(WireCallUpdate(callId: callId, displayName: "Anna Weber"))
    #expect(h.provider.updatedCalls.last?.1.localizedCallerName == "Anna Weber")

    // Duplicate VoIP push for the same live call reports a separate placeholder UUID to CallKit
    // without removing or overwriting the active call.
    let liveUuid = try #require(h.manager.uuid(for: callId))
    var dupCompleted = false
    h.push.deliverVoipPush(wakePayload) {
      dupCompleted = true
    }
    #expect(dupCompleted == true)
    #expect(h.provider.incomingCalls.count == 2)
    #expect(h.provider.incomingCalls[1].uuid != liveUuid)
    #expect(h.manager.callRecord(for: callId)?.displayName == "Anna Weber")

    // Ended-elsewhere push delivered on VoIP channel ends the active call AND reports/ends a
    // placeholder call so iOS PushKit's mandatory report rule is satisfied.
    var endedElsewhereCompleted = false
    let incomingBeforeCancel = h.provider.incomingCalls.count
    h.push.deliverVoipPush(
      WirePushWakePayload(
        handle: "opaque-voip-7",
        serverId: "pbx.example.org",
        kind: .callEndedElsewhere,
        callId: nil,
        alreadyEnded: false,
        hasVideo: false
      )
    ) {
      endedElsewhereCompleted = true
    }
    #expect(endedElsewhereCompleted == true)
    #expect(h.provider.incomingCalls.count == incomingBeforeCancel + 1)
    #expect(h.provider.endedCalls.contains(where: { $0.uuid == liveUuid && $0.reason == .answeredElsewhere }))
    #expect(events.contains(.callEnded(callId: callId, reason: .answeredElsewhere)))

    // VoIP push for a call that is already gone must still report to CallKit and immediately end.
    var goneCompleted = false
    let countBefore = h.provider.incomingCalls.count
    let endedBefore = h.provider.endedCalls.count
    h.push.deliverVoipPush(
      WirePushWakePayload(
        handle: "opaque-gone-9",
        serverId: "pbx.example.org",
        kind: .incomingCall,
        callId: "gone-call-9",
        alreadyEnded: true,
        hasVideo: false
      )
    ) {
      goneCompleted = true
    }
    #expect(goneCompleted == true)
    #expect(h.provider.incomingCalls.count == countBefore + 1)
    #expect(h.provider.endedCalls.count == endedBefore + 1)
    #expect(h.provider.endedCalls.last?.reason == .answeredElsewhere)

    // Parser rejects whitespace/control-char handles and trims valid fields.
    #expect(PushPayloadParser.parse(["handle": "   \n\r  "]) == nil)
    let sanitized = PushPayloadParser.parse([
      "handle": "  wake-42\r\n ",
      "server_id": " pbx.example.org ",
      "kind": "incoming_call",
    ])
    #expect(sanitized?.handle == "wake-42")
    #expect(sanitized?.serverId == "pbx.example.org")

    // Alert APNs token updates emit pushTokensChanged.
    _ = await h.manager.registerForPush()
    h.manager.didUpdateAlertToken("aabbccdd")
    #expect(
      events.contains(
        .pushTokensChanged(
          tokens: WirePushTokens(
            voipToken: "01020304",
            alertToken: "aabbccdd",
            fcmToken: nil,
            pushCompiledIn: true
          )
        )
      )
    )
  }

  @Test func reportCallConnectedAnswersUnansweredIncomingCallInCallKitWithoutEcho() async throws {
    let h = makeHarness()
    var events: [TelecomManagerEvent] = []
    h.manager.attachEventSink { events.append($0) }

    try await h.manager.reportIncomingCall(
      WireIncomingCallRequest(
        callId: "in-app-answer-1",
        handle: "201",
        handleType: .generic,
        displayName: "Jonas Weber",
        hasVideo: false,
        serverId: "fernhill"
      )
    )
    let uuid = try #require(h.provider.incomingCalls.last?.uuid)
    #expect(h.controller.transactions.isEmpty)

    try await h.manager.reportCallConnected(callId: "in-app-answer-1")
    #expect(h.controller.transactions.count == 1)
    let action = h.controller.transactions.last?.actions.first as? CXAnswerCallAction
    #expect(action?.callUUID == uuid)

    var fulfilled = false
    h.manager.providerPerformAnswerCall(uuid: uuid, fulfill: { fulfilled = true }, fail: {})
    #expect(fulfilled == true)
    #expect(!events.contains(.callAnswered(callId: "in-app-answer-1")))
  }
}
