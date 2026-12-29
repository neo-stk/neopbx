import Testing
import UIKit

@testable import neopbx_car

#if NEOPBX_CARPLAY_ENABLED
import CarPlay
import Intents
@testable import Runner

private final class FakeCarPlayInterfaceController: CarPlayInterfaceControlling {
    var rootTemplate: CPTemplate?
    var pushedTemplates: [CPTemplate] = []
    var updatedTabTemplates: [CPTemplate]?
    var poppedToRoot = 0

    var templateDepth: Int {
        return (rootTemplate == nil ? 0 : 1) + pushedTemplates.count
    }

    func holds(_ template: CPTemplate) -> Bool {
        return rootTemplate === template || pushedTemplates.contains { $0 === template }
    }

    var displayScale: CGFloat = 3

    func setRoot(_ template: CPTemplate, animated: Bool) {
        rootTemplate = template
        pushedTemplates.removeAll()
        updatedTabTemplates = nil
    }

    func push(_ template: CPTemplate, animated: Bool) {
        pushedTemplates.append(template)
    }

    func popToRoot(animated: Bool) {
        poppedToRoot += 1
        pushedTemplates.removeAll()
    }

    func updateTabBar(_ tabBar: CPTabBarTemplate, templates: [CPTemplate]) {
        updatedTabTemplates = templates
        tabBar.updateTemplates(templates)
    }
}

private final class RecordingSiriDonationSink: SiriDonationSink {
    var donatedNames: [String] = []
    var donatedInteractions: [String] = []

    func setContactNames(_ names: [INSpeakableString]) {
        donatedNames = names.map(\.spokenPhrase)
    }

    func replaceCallInteractions(with favourites: [CarFavouriteItem]) {
        donatedInteractions = favourites.map(\.id)
    }
}
#endif

/// The model the Dart builder makes for Fernhill IT, cut down to what these tests read.
private func sampleModel(favourites: Int = 2, incoming: Bool = false, withVoicemail: Bool = true) -> CarModelItem {
    var favouriteRows = [
        CarRowItem(id: "f:201", title: "Jonas Weber", texts: ["Free, 201"], icon: .available, actionId: "call|201|Jonas%20Weber"),
        CarRowItem(id: "f:202", title: "Lea Brandt", texts: ["On a call, 202"], icon: .person, screenId: "person/f:202"),
    ]
    if favourites > 2 {
        favouriteRows += (3...favourites).map { i in
            CarRowItem(id: "f:\(300 + i)", title: "Person \(i)", actionId: "call|\(300 + i)|")
        }
    }
    var screens = [
        CarScreenItem(id: "favourites", title: "Favourites", sections: [CarSectionItem(rows: favouriteRows)], emptyText: "No favourites yet"),
        CarScreenItem(
            id: "recent",
            title: "Recent",
            sections: [
                CarSectionItem(title: "Missed", rows: [CarRowItem(id: "r:c2", title: "+49 30 23125 017", texts: ["Missed, 08:55"], icon: .callMissed, actionId: "call|%2B49%2030%2023125%20017|")]),
            ]
        ),
        CarScreenItem(
            id: "voicemail",
            title: "Voicemail",
            sections: withVoicemail ? [CarSectionItem(rows: [CarRowItem(id: "v:v1", title: "Lena Brandt", texts: ["New, 09:42, 00:14"], icon: .voicemail, screenId: "vm/v1")])] : [],
            emptyText: "No voicemail"
        ),
        CarScreenItem(id: "more", title: "More", sections: [CarSectionItem(rows: [CarRowItem(id: "team", title: "Team", icon: .team, screenId: "team")])]),
        CarScreenItem(
            id: "person/f:202",
            title: "Lea Brandt",
            sections: [CarSectionItem(rows: [
                CarRowItem(id: "n0", title: "202", texts: ["Call"], icon: .call, actionId: "call|202|Lea%20Brandt"),
                CarRowItem(id: "n1", title: "+49 30 23125 417", texts: ["Mobile"], icon: .call, actionId: "call|%2B49%2030%2023125%20417|Lea%20Brandt"),
            ])]
        ),
        CarScreenItem(id: "team", title: "Team", emptyText: "No colleagues"),
    ]
    if withVoicemail {
        screens.append(CarScreenItem(id: "vm/v1", title: "Lena Brandt", sections: [CarSectionItem(rows: [
            CarRowItem(id: "play", title: "Play", icon: .play, actionId: "vm.play|v1"),
            CarRowItem(id: "delete", title: "Delete", icon: .delete, actionId: "vm.delete|v1"),
        ])]))
    }
    if incoming {
        screens.append(CarScreenItem(
            id: "incoming",
            kind: .pane,
            title: "Incoming call",
            buttons: [
                CarButtonItem(actionId: "call.answer", title: "Answer", icon: .answer, primary: true),
                CarButtonItem(actionId: "call.decline", title: "Decline", icon: .decline),
            ],
            message: "Jonas Weber, Called Support"
        ))
    }
    return CarModelItem(
        tabs: [
            CarTabItem(title: "Favourites", icon: .favourite, screenId: "favourites"),
            CarTabItem(title: "Recent", icon: .recent, screenId: "recent", badge: true),
            CarTabItem(title: "Voicemail", icon: .voicemail, screenId: "voicemail", badge: true),
            CarTabItem(title: "More", icon: .more, screenId: "more"),
        ],
        rootScreenId: "favourites",
        screens: screens
    )
}

private func lockedModel() -> CarModelItem {
    CarModelItem(
        rootScreenId: "notice",
        screens: [CarScreenItem(id: "notice", kind: .message, title: "NeoPBX is locked", message: "Unlock NeoPBX when you are parked.")],
        blocked: true
    )
}

// On the main actor: the CarPlay scene and its fakes are used on the main queue alone, where
// the store's refreshes run too. Swift Testing would otherwise run these tests in parallel on
// other threads, racing those refreshes (#1080).
@MainActor
struct RunnerTests {

    @Test func storeQueuesTapsAndRefusesVoiceCallsWhileBlocked() {
        let store = CarDataStore()
        // Before Dart sent a model, a voice call waits for Dart, which checks again.
        #expect(store.isCallAllowed() == true)
        #expect(store.hasModelFromDart() == false)

        store.updateModel(lockedModel())
        #expect(store.isCallAllowed() == false)

        store.updateModel(sampleModel())
        #expect(store.isCallAllowed() == true)
        #expect(store.screen("person/f:202")?.rows.count == 2)

        store.dispatchAction("call|201|Jonas%20Weber")
        let pending = store.takePendingActions()
        #expect(pending == [CarActionRequestItem(actionId: "call|201|Jonas%20Weber", origin: .carPlay)])
        #expect(store.takePendingActions().isEmpty)

        store.updatePhoneLocked(true)
        #expect(store.currentDrivingState().phoneLocked == true)
        #expect(CarFormatting.clampListLimit(100) == 12)
        #expect(CarFormatting.clampListLimit(0) == 1)
    }

    #if !NEOPBX_CARPLAY_ENABLED
    @Test func defaultBuildOmitsCarPlaySceneSiriAndHostIntegration() throws {
        let info = Bundle.main.infoDictionary ?? [:]
        let config = CarPlayConfiguration.fromInfoDictionary(info)
        #expect(config.isCarPlayEnabled == false)
        #expect(config.hasDeclaredCarPlayScene == false)
        #expect(config.isSiriEnabled == false)
        #expect(info["INIntentsSupported"] == nil)
        #expect(info["NSSiriUsageDescription"] == nil)
        #expect(info["NSUserActivityTypes"] == nil)
        #expect(NSClassFromString("NeoPbxCarPlaySceneDelegate") == nil)
        #expect(CarDataStore.shared.currentHostIntegration() == nil)

        let plugin = NeopbxCarPlugin(store: CarDataStore(), configurationProvider: { config })
        let caps = try plugin.getCapabilities()
        #expect(caps.platform == .carPlay)
        #expect(caps.carUiEnabled == false)
        #expect(caps.voiceCallingSupported == false)
        #expect(caps.maxTabs == 4)
    }
    #endif

    #if NEOPBX_CARPLAY_ENABLED
    @Test func enabledBuildDeclaresCarPlaySceneAndSiriCapabilities() throws {
        let info = Bundle.main.infoDictionary ?? [:]
        let config = CarPlayConfiguration.fromInfoDictionary(info)
        #expect(config.isCarPlayEnabled == true)
        #expect(config.hasDeclaredCarPlayScene == true)
        #expect(config.isSiriEnabled == true)
        #expect(NSClassFromString("NeoPbxCarPlaySceneDelegate") != nil)
        #expect(CarDataStore.shared.currentHostIntegration() != nil)

        let plugin = NeopbxCarPlugin(store: CarDataStore(), configurationProvider: { config })
        let caps = try plugin.getCapabilities()
        #expect(caps.carUiEnabled == true)
        #expect(caps.voiceCallingSupported == true)
    }

    @Test func disabledBuildSettingAttachesNoScene() {
        let store = CarDataStore()
        store.updateModel(sampleModel())
        let controller = FakeCarPlayInterfaceController()
        let coordinator = CarPlaySceneCoordinator(configuration: .disabled, store: store)
        #expect(coordinator.connect(interfaceController: controller) == nil)
        #expect(coordinator.isSceneActive == false)
        #expect(controller.rootTemplate == nil)
        #expect(store.currentDrivingState().connected == false)
    }

    @Test func tabsFromTheModelWithBadgesAndListsWithinTheLimit() {
        let store = CarDataStore()
        store.updateModel(sampleModel(favourites: 20))
        let controller = FakeCarPlayInterfaceController()
        let coordinator = CarPlaySceneCoordinator(
            configuration: .enabled,
            store: store,
            maxItemsProvider: { 6 },
            maxTabsProvider: { 5 }
        )
        coordinator.connect(interfaceController: controller, initialDrivingRestricted: true)
        let tabBar = controller.rootTemplate as? CPTabBarTemplate
        #expect(tabBar != nil)
        let tabs = tabBar?.templates ?? []
        #expect(tabs.map(\.tabTitle) == ["Favourites", "Recent", "Voicemail", "More"])
        #expect(tabs[1].showsTabBadge == true)
        let favourites = tabs[0] as? CPListTemplate
        #expect(favourites?.sections.flatMap(\.items).count == 6)
        #expect((favourites?.sections.first?.items.first as? CPListItem)?.text == "Jonas Weber")
        #expect((favourites?.sections.first?.items.first as? CPListItem)?.detailText == "Free, 201")
        let recent = tabs[1] as? CPListTemplate
        #expect(recent?.sections.first?.header == "Missed")

        let state = store.currentDrivingState()
        #expect(state.connected == true)
        #expect(state.platform == .carPlay)
        #expect(state.driving == true)
        #expect(state.maxListItems == 6)
        coordinator.updateDrivingRestriction(false)
        #expect(store.currentDrivingState().driving == false)
    }

    @Test func aColleaguesPictureShowsRoundInPlaceOfTheSymbol() throws {
        let format = UIGraphicsImageRendererFormat()
        format.scale = 1
        let png = try #require(UIGraphicsImageRenderer(size: CGSize(width: 12, height: 8), format: format).image { context in
            UIColor.systemBlue.setFill()
            context.fill(CGRect(x: 0, y: 0, width: 12, height: 8))
        }.pngData())
        let screen = CarScreenItem(id: "favourites", title: "Favourites", sections: [CarSectionItem(rows: [
            CarRowItem(id: "f:201", title: "Jonas Weber", icon: .person, actionId: "call|201|", picture: png),
            CarRowItem(id: "f:202", title: "Lea Brandt", icon: .person, actionId: "call|202|", picture: Data([1, 2, 3])),
        ])])
        let items = CarPlayTemplateBuilder.sections(screen, maxItems: 6, scale: 3, onRow: { _ in }).flatMap(\.items)
        let firstItem = try #require(items.first as? CPListItem)
        let withPicture = try #require(firstItem.image)
        // The item's whole image slot in points; CPListItem hands its image back at the
        // phone screen's scale, so the scale is checked on the drawing below
        let slot = CPListItem.maximumImageSize
        let side = min(slot.width, slot.height)
        #expect(withPicture.size == CGSize(width: side, height: side))
        // Drawn at the car screen's scale: that many pixels for each point
        let atTwo = try #require(CarPlayTemplateBuilder.roundPicture(png, scale: 2))
        #expect(atTwo.size == CGSize(width: side, height: side))
        #expect(atTwo.scale == 2)
        #expect(atTwo.cgImage?.width == Int(side * 2))
        // A picture that does not decode: the symbol as before.
        #expect((items.last as? CPListItem)?.image != nil)
        #expect(CarPlayTemplateBuilder.roundPicture(Data([1, 2, 3]), scale: 3) == nil)
        #expect(CarPlayTemplateBuilder.roundPicture(Data(count: 300 * 1024), scale: 3) == nil)
        // The coordinator draws at the connected car screen's scale, not the phone's
        let coordinator = CarPlaySceneCoordinator(
            configuration: .enabled,
            store: CarDataStore(),
            maxItemsProvider: { 6 },
            maxTabsProvider: { 5 }
        )
        let controller = FakeCarPlayInterfaceController()
        controller.displayScale = 2
        coordinator.connect(interfaceController: controller, initialDrivingRestricted: false)
        #expect(coordinator.pictureScale == 2)
    }

    @Test func rowsSendTheirActionOrOpenTheirScreenWithinTheDepth() {
        let store = CarDataStore()
        store.updateModel(sampleModel())
        let controller = FakeCarPlayInterfaceController()
        let coordinator = CarPlaySceneCoordinator(configuration: .enabled, store: store, maxItemsProvider: { 12 })
        coordinator.connect(interfaceController: controller)

        coordinator.tap(CarRowItem(id: "f:201", title: "Jonas Weber", actionId: "call|201|Jonas%20Weber"))
        #expect(store.takePendingActions().map(\.actionId) == ["call|201|Jonas%20Weber"])

        coordinator.tap(CarRowItem(id: "f:202", title: "Lea Brandt", screenId: "person/f:202"))
        #expect(controller.pushedTemplates.count == 1)
        let numbers = controller.pushedTemplates.first as? CPListTemplate
        #expect(numbers?.title == "Lea Brandt")
        #expect(numbers?.sections.flatMap(\.items).count == 2)
        #expect(coordinator.openScreens.map { $0.id } == ["person/f:202"])

        for _ in 0..<10 {
            coordinator.open("team")
        }
        #expect(controller.templateDepth == CarFormatting.maxTemplateDepth)
    }

    @Test func refreshUpdatesTabsInPlaceAndClosesScreensThatWentAway() {
        let store = CarDataStore()
        store.updateModel(sampleModel())
        let controller = FakeCarPlayInterfaceController()
        let coordinator = CarPlaySceneCoordinator(configuration: .enabled, store: store, maxItemsProvider: { 12 })
        coordinator.connect(interfaceController: controller)
        let root = controller.rootTemplate
        coordinator.open("vm/v1")
        #expect(controller.pushedTemplates.count == 1)

        store.updateModel(sampleModel(favourites: 3))
        coordinator.refresh()
        #expect(controller.rootTemplate === root)
        #expect(controller.updatedTabTemplates?.count == 4)
        #expect(controller.pushedTemplates.count == 1)

        store.updateModel(sampleModel(withVoicemail: false))
        coordinator.refresh()
        #expect(controller.poppedToRoot == 1)
        #expect(controller.pushedTemplates.isEmpty)
        #expect(coordinator.openScreens.isEmpty)
    }

    @Test func aScreenTheDriverLeftDoesNotCloseTheOneOpenNow() {
        let store = CarDataStore()
        store.updateModel(sampleModel())
        let controller = FakeCarPlayInterfaceController()
        let coordinator = CarPlaySceneCoordinator(configuration: .enabled, store: store, maxItemsProvider: { 12 })
        coordinator.connect(interfaceController: controller)
        coordinator.open("vm/v1")
        controller.pushedTemplates.removeLast()
        coordinator.open("team")

        store.updateModel(sampleModel(withVoicemail: false))
        coordinator.refresh()
        #expect(controller.poppedToRoot == 0)
        #expect(controller.pushedTemplates.count == 1)
        #expect(coordinator.openScreens.map { $0.id } == ["team"])
    }

    @Test func anIncomingCallIsAnInformationTemplateWithAnswerAndDecline() {
        let store = CarDataStore()
        store.updateModel(sampleModel(incoming: true))
        let controller = FakeCarPlayInterfaceController()
        let coordinator = CarPlaySceneCoordinator(configuration: .enabled, store: store)
        coordinator.connect(interfaceController: controller)
        coordinator.open("incoming")
        let pane = controller.pushedTemplates.first as? CPInformationTemplate
        #expect(pane != nil)
        #expect(pane?.items.first?.detail == "Jonas Weber, Called Support")
        #expect(pane?.actions.map(\.title) == ["Answer", "Decline"])
    }

    @Test func lockingShowsOneSentenceAndNoLists() {
        let store = CarDataStore()
        store.updateModel(sampleModel())
        let controller = FakeCarPlayInterfaceController()
        let coordinator = CarPlaySceneCoordinator(configuration: .enabled, store: store)
        coordinator.connect(interfaceController: controller)
        coordinator.open("person/f:202")

        store.updateModel(lockedModel())
        coordinator.refresh()
        let root = controller.rootTemplate as? CPListTemplate
        #expect(root != nil)
        #expect(root?.sections.isEmpty == true)
        #expect(root?.emptyViewSubtitleVariants == ["Unlock NeoPBX when you are parked."])
        #expect(controller.pushedTemplates.isEmpty)
    }

    @Test func siriIntentResolvesDisambiguatesBlocksWhenLockedAndDonates() async {
        let store = CarDataStore()
        let sink = RecordingSiriDonationSink()
        let handler = NeoPbxStartCallIntentHandler(store: store, donationSink: sink)

        let contacts = [
            CarFavouriteItem(id: "fav-lea", name: "Lea Brandt", number: "+49 30 23125 202", phoneSystemId: "fernhill"),
            CarFavouriteItem(id: "fav-jonas-1", name: "Jonas Weber", number: "+49 30 23125 234", phoneSystemId: "fernhill"),
            CarFavouriteItem(id: "fav-jonas-2", name: "Jonas Klein", number: "+49 30 23125 235", phoneSystemId: "fernhill"),
        ]
        store.updateVoiceContacts(contacts)
        handler.donateContacts(contacts)

        #expect(sink.donatedNames == ["Lea Brandt", "Jonas Weber", "Jonas Klein"])
        #expect(sink.donatedInteractions == ["fav-lea", "fav-jonas-1", "fav-jonas-2"])
        #expect(SystemSiriDonationSink.callInteraction(for: contacts[0]).groupIdentifier?.isEmpty == false)

        // After a sign-out the list is empty: no name and no call stays
        handler.donateContacts([])
        #expect(sink.donatedNames.isEmpty)
        #expect(sink.donatedInteractions.isEmpty)

        let spokenLea = INPerson(
            personHandle: INPersonHandle(value: "", type: .unknown),
            nameComponents: nil,
            displayName: "Lea",
            image: nil,
            contactIdentifier: nil,
            customIdentifier: nil
        )
        #expect(handler.resolveContactOutcome(for: spokenLea, in: contacts) == .resolved(contacts[0]))

        let leaIntent = INStartCallIntent(
            callRecordFilter: nil,
            callRecordToCallBack: nil,
            audioRoute: .unknown,
            destinationType: .normal,
            contacts: [spokenLea],
            callCapability: .audioCall
        )
        let response = await withCheckedContinuation { continuation in
            handler.handle(intent: leaIntent) { result in
                continuation.resume(returning: result)
            }
        }
        #expect(response.code == .continueInApp)

        let requests = store.takePendingCallRequests()
        #expect(requests.count == 1)
        #expect(requests[0].number == "+49 30 23125 202")
        #expect(requests[0].personName == "Lea Brandt")
        #expect(requests[0].phoneSystemId == "fernhill")
        #expect(requests[0].origin == .siri)

        let spokenJonas = INPerson(
            personHandle: INPersonHandle(value: "", type: .unknown),
            nameComponents: nil,
            displayName: "Jonas",
            image: nil,
            contactIdentifier: nil,
            customIdentifier: nil
        )
        #expect(
            handler.resolveContactOutcome(for: spokenJonas, in: contacts)
                == .disambiguation([contacts[1], contacts[2]])
        )

        // A locked model makes Siri open the app instead of queueing the call.
        store.updateModel(lockedModel())
        let lockedResponse = await withCheckedContinuation { continuation in
            handler.handle(intent: leaIntent) { result in
                continuation.resume(returning: result)
            }
        }
        #expect(lockedResponse.code == .failureRequiringAppLaunch)
        #expect(store.takePendingCallRequests().isEmpty)

        #expect(SystemSiriDonationSink.canDonateVocabulary(in: [:]) == false)
        #expect(SystemSiriDonationSink.canDonateInteractions(in: [:]) == false)
        let enabledInfo: [String: Any] = [
            SystemSiriDonationSink.siriEnabledFlagKey: true,
            "NSSiriUsageDescription": "Use Siri to start calls with NeoPBX.",
            "NSUserActivityTypes": ["INStartCallIntent"],
        ]
        #expect(SystemSiriDonationSink.canDonateVocabulary(in: enabledInfo) == true)
        #expect(SystemSiriDonationSink.canDonateInteractions(in: enabledInfo) == true)
    }
    #endif
}
