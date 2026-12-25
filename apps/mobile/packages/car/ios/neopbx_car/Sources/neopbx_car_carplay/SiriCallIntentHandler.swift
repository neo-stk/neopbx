#if NEOPBX_CAR_SWIFTPM_SPLIT || NEOPBX_CARPLAY_ENABLED || NEOPBX_CARPLAY_POD
import Foundation
import Intents

#if NEOPBX_CAR_SWIFTPM_SPLIT || NEOPBX_CARPLAY_ENABLED
import neopbx_car
#endif

/// Abstraction over SiriKit contact vocabulary and interaction donations so
/// donations can be verified in unit tests without an Apple Developer account.
protocol SiriDonationSink {
    func setContactNames(_ names: [INSpeakableString])

    /// The people of the donated calls are these and nobody else; none of
    /// them for an empty list.
    func replaceCallInteractions(with favourites: [CarFavouriteItem])
}

final class SystemSiriDonationSink: SiriDonationSink {
    static let siriEnabledFlagKey = CarPlayConfiguration.siriPlistFlagKey

    /// Every donated call carries it, so all of them can be deleted.
    private static let interactionGroup = "org.neopbx.people"

    private let bundle: Bundle

    // One replacement after the other, all on the main queue: a list that
    // comes while the last one is still on its way waits, and only the newest.
    private var replacing = false
    private var waiting: [CarFavouriteItem]?

    init(bundle: Bundle = .main) {
        self.bundle = bundle
    }

    static func canDonateVocabulary(in info: [String: Any]) -> Bool {
        let enabled = (info[siriEnabledFlagKey] as? Bool) == true
        let hasUsageDescription =
            (info["NSSiriUsageDescription"] as? String)?
            .trimmingCharacters(in: .whitespacesAndNewlines)
            .isEmpty == false
        return enabled && hasUsageDescription
    }

    static func canDonateInteractions(in info: [String: Any]) -> Bool {
        guard canDonateVocabulary(in: info) else {
            return false
        }
        guard let types = info["NSUserActivityTypes"] as? [String] else {
            return false
        }
        return types.contains("INStartCallIntent")
    }

    private func hasRuntimeSiriEntitlement() -> Bool {
        #if targetEnvironment(simulator)
        // Unsigned iOS Simulator builds lack a provisioning profile for
        // com.apple.developer.siri; calling INVocabulary aborts without it.
        return bundle.path(forResource: "embedded", ofType: "mobileprovision") != nil
        #else
        return true
        #endif
    }

    func setContactNames(_ names: [INSpeakableString]) {
        guard
            Self.canDonateVocabulary(in: bundle.infoDictionary ?? [:]),
            hasRuntimeSiriEntitlement()
        else {
            return
        }
        let ordered = NSOrderedSet(array: names)
        INVocabulary.shared().setVocabulary(ordered, of: .contactName)
    }

    func replaceCallInteractions(with favourites: [CarFavouriteItem]) {
        guard
            Self.canDonateInteractions(in: bundle.infoDictionary ?? [:]),
            hasRuntimeSiriEntitlement()
        else {
            return
        }
        DispatchQueue.main.async {
            self.waiting = favourites
            self.replaceNext()
        }
    }

    private func replaceNext() {
        guard !replacing, let favourites = waiting else {
            return
        }
        replacing = true
        waiting = nil
        INInteraction.delete(with: Self.interactionGroup) { error in
            let done = DispatchGroup()
            // Nobody new joins people who could not be deleted
            if let error {
                NSLog("NeoPBX: Siri kept the people donated before: %@", error.localizedDescription)
            } else {
                for favourite in favourites {
                    done.enter()
                    Self.callInteraction(for: favourite).donate { _ in done.leave() }
                }
            }
            done.notify(queue: .main) {
                self.replacing = false
                self.replaceNext()
            }
        }
    }

    static func callInteraction(for favourite: CarFavouriteItem) -> INInteraction {
        let handle = INPersonHandle(value: favourite.number, type: .phoneNumber)
        let person = INPerson(
            personHandle: handle,
            nameComponents: nil,
            displayName: favourite.name,
            image: nil,
            contactIdentifier: nil,
            customIdentifier: favourite.id
        )
        let intent = INStartCallIntent(
            callRecordFilter: nil,
            callRecordToCallBack: nil,
            audioRoute: .unknown,
            destinationType: .normal,
            contacts: [person],
            callCapability: .audioCall
        )
        let interaction = INInteraction(intent: intent, response: nil)
        interaction.direction = .outgoing
        interaction.groupIdentifier = interactionGroup
        return interaction
    }
}

enum SiriContactMatchOutcome: Equatable {
    case needsValue
    case resolved(CarFavouriteItem)
    case disambiguation([CarFavouriteItem])
    case passthrough(String)
}

/// Handles Siri "Call Lea with NeoPBX" (`INStartCallIntent`) requests and
/// contact donations behind the same `CarDataStore` call stream used by CarPlay.
final class NeoPbxStartCallIntentHandler: NSObject, INStartCallIntentHandling {
    private let store: CarDataStore
    private let donationSink: SiriDonationSink

    init(
        store: CarDataStore = .shared,
        donationSink: SiriDonationSink = SystemSiriDonationSink()
    ) {
        self.store = store
        self.donationSink = donationSink
        super.init()
    }

    func donateContacts(_ contacts: [CarFavouriteItem]) {
        let speakables: [INSpeakableString] = contacts.compactMap { contact in
            let name = contact.name.trimmingCharacters(in: .whitespacesAndNewlines)
            guard !contact.id.isEmpty, !name.isEmpty else {
                return nil
            }
            return INSpeakableString(
                vocabularyIdentifier: contact.id,
                spokenPhrase: name,
                pronunciationHint: nil
            )
        }
        donationSink.setContactNames(speakables)

        donationSink.replaceCallInteractions(with: contacts.prefix(5).filter { !$0.number.isEmpty })
    }

    func resolveContactOutcome(
        for person: INPerson,
        in contacts: [CarFavouriteItem]
    ) -> SiriContactMatchOutcome {
        if let handleValue = person.personHandle?.value?.trimmingCharacters(in: .whitespacesAndNewlines),
           !handleValue.isEmpty {
            return .passthrough(handleValue)
        }
        let query = person.displayName.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !query.isEmpty else {
            return .needsValue
        }
        let matches = matchContacts(query: query, in: contacts)
        switch matches.count {
        case 1:
            return .resolved(matches[0])
        case 2...:
            return .disambiguation(matches)
        default:
            return .passthrough(query)
        }
    }

    func resolveContacts(
        for intent: INStartCallIntent,
        with completion: @escaping ([INStartCallContactResolutionResult]) -> Void
    ) {
        guard store.isCallAllowed() else {
            completion([.unsupported()])
            return
        }
        guard let requested = intent.contacts, !requested.isEmpty else {
            completion([.needsValue()])
            return
        }

        let known = knownContacts()
        let results: [INStartCallContactResolutionResult] = requested.map { person in
            switch resolveContactOutcome(for: person, in: known) {
            case .needsValue:
                return .needsValue()
            case .resolved(let match):
                return .success(with: makePerson(from: match))
            case .disambiguation(let matches):
                return .disambiguation(with: matches.map(makePerson(from:)))
            case .passthrough:
                return .success(with: person)
            }
        }
        completion(results)
    }

    func handle(
        intent: INStartCallIntent,
        completion: @escaping (INStartCallIntentResponse) -> Void
    ) {
        guard store.isCallAllowed() else {
            completion(INStartCallIntentResponse(code: .failureRequiringAppLaunch, userActivity: nil))
            return
        }
        guard let request = buildCallRequest(from: intent) else {
            completion(INStartCallIntentResponse(code: .failure, userActivity: nil))
            return
        }

        store.enqueueOrDispatchCall(request)
        let activity = NSUserActivity(activityType: NSStringFromClass(INStartCallIntent.self))
        completion(INStartCallIntentResponse(code: .continueInApp, userActivity: activity))
    }

    func handleUserActivity(_ userActivity: NSUserActivity) -> Bool {
        guard store.isCallAllowed() else {
            return false
        }
        guard let intent = userActivity.interaction?.intent as? INStartCallIntent else {
            return false
        }
        guard let request = buildCallRequest(from: intent) else {
            return false
        }
        store.enqueueOrDispatchCall(request)
        return true
    }

    func buildCallRequest(from intent: INStartCallIntent) -> CarCallRequestItem? {
        guard let contact = intent.contacts?.first else {
            return nil
        }

        let known = knownContacts()
        let rawNumber = contact.personHandle?.value?.trimmingCharacters(in: .whitespacesAndNewlines)
        let rawName = contact.displayName.trimmingCharacters(in: .whitespacesAndNewlines)
        let customId = contact.customIdentifier?.trimmingCharacters(in: .whitespacesAndNewlines)

        if let id = customId, let found = known.first(where: { $0.id == id }) {
            return CarCallRequestItem(
                number: (rawNumber?.isEmpty == false) ? rawNumber : found.number,
                personName: found.name,
                contactId: found.id,
                phoneSystemId: found.phoneSystemId,
                origin: .siri
            )
        }

        if let number = rawNumber, !number.isEmpty {
            let matched = known.first(where: { $0.number == number })
            return CarCallRequestItem(
                number: number,
                personName: rawName.isEmpty ? matched?.name : rawName,
                contactId: matched?.id,
                phoneSystemId: matched?.phoneSystemId,
                origin: .siri
            )
        }

        if !rawName.isEmpty {
            let matches = matchContacts(query: rawName, in: known)
            if matches.count == 1 {
                let matched = matches[0]
                return CarCallRequestItem(
                    number: matched.number,
                    personName: matched.name,
                    contactId: matched.id,
                    phoneSystemId: matched.phoneSystemId,
                    origin: .siri
                )
            }
            return CarCallRequestItem(
                number: nil,
                personName: rawName,
                contactId: nil,
                phoneSystemId: nil,
                origin: .siri
            )
        }

        return nil
    }

    private func knownContacts() -> [CarFavouriteItem] {
        return store.currentVoiceContacts()
    }

    private func matchContacts(query: String, in contacts: [CarFavouriteItem]) -> [CarFavouriteItem] {
        let lower = query.lowercased()
        let exact = contacts.filter { $0.name.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() == lower }
        if !exact.isEmpty {
            return exact
        }
        return contacts.filter { contact in
            let candidate = contact.name.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
            return candidate.hasPrefix(lower + " ") || candidate == lower
        }
    }

    private func makePerson(from favourite: CarFavouriteItem) -> INPerson {
        let handle = INPersonHandle(value: favourite.number, type: .phoneNumber)
        return INPerson(
            personHandle: handle,
            nameComponents: nil,
            displayName: favourite.name,
            image: nil,
            contactIdentifier: nil,
            customIdentifier: favourite.id
        )
    }
}
#endif
