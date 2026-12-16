import Foundation

public enum CarOriginKind: Equatable, Sendable {
    case carPlay
    case androidAuto
    case siri
    case googleAssistant
}

public enum CarPlatformKind: Equatable, Sendable {
    case none
    case carPlay
    case androidAuto
}

/// The symbol a row, tab or button shows. CarPlay draws an SF Symbol for it.
public enum CarIconKind: Equatable, Sendable {
    case none, call, callMissed, callIncoming, callOutgoing, favourite, person, team, recent
    case voicemail, play, stop, conference, meeting, status, queue, phoneSystem, more
    case mute, unmute, hold, resume, swap, transfer, addPerson, hangUp, answer, decline
    case delete, heard, contacts, available, onCall, away, doNotDisturb, offline, selected
}

public enum CarScreenKindItem: Equatable, Sendable {
    case list
    case pane
    case message
}

/// One row: tapping it sends [actionId] to Dart or opens [screenId].
public struct CarRowItem: Equatable, Sendable {
    public let id: String
    public let title: String
    public let texts: [String]
    public let icon: CarIconKind
    public let actionId: String?
    public let screenId: String?
    public let selected: Bool
    /// A colleague's picture (PNG or JPEG), drawn round in place of the icon.
    public let picture: Data?

    public init(
        id: String,
        title: String,
        texts: [String] = [],
        icon: CarIconKind = .none,
        actionId: String? = nil,
        screenId: String? = nil,
        selected: Bool = false,
        picture: Data? = nil
    ) {
        self.id = id
        self.title = title
        self.texts = texts
        self.icon = icon
        self.actionId = actionId
        self.screenId = screenId
        self.selected = selected
        self.picture = picture
    }
}

public struct CarSectionItem: Equatable, Sendable {
    public let title: String?
    public let rows: [CarRowItem]

    public init(title: String? = nil, rows: [CarRowItem]) {
        self.title = title
        self.rows = rows
    }
}

public struct CarButtonItem: Equatable, Sendable {
    public let actionId: String
    public let title: String
    public let icon: CarIconKind
    public let primary: Bool

    public init(actionId: String, title: String, icon: CarIconKind = .none, primary: Bool = false) {
        self.actionId = actionId
        self.title = title
        self.icon = icon
        self.primary = primary
    }
}

public struct CarScreenItem: Equatable, Sendable {
    public let id: String
    public let kind: CarScreenKindItem
    public let title: String
    public let sections: [CarSectionItem]
    public let buttons: [CarButtonItem]
    public let message: String?
    public let emptyText: String

    public init(
        id: String,
        kind: CarScreenKindItem = .list,
        title: String,
        sections: [CarSectionItem] = [],
        buttons: [CarButtonItem] = [],
        message: String? = nil,
        emptyText: String = ""
    ) {
        self.id = id
        self.kind = kind
        self.title = title
        self.sections = sections
        self.buttons = buttons
        self.message = message
        self.emptyText = emptyText
    }

    public var rows: [CarRowItem] { sections.flatMap(\.rows) }
}

public struct CarTabItem: Equatable, Sendable {
    public let title: String
    public let icon: CarIconKind
    public let screenId: String
    public let badge: Bool

    public init(title: String, icon: CarIconKind, screenId: String, badge: Bool = false) {
        self.title = title
        self.icon = icon
        self.screenId = screenId
        self.badge = badge
    }
}

/// Everything the car shows, as Dart built it (packages/car/lib/src/screens.dart).
public struct CarModelItem: Equatable, Sendable {
    public let tabs: [CarTabItem]
    public let rootScreenId: String
    public let screens: [CarScreenItem]
    public let blocked: Bool
    public let languageCode: String

    public init(
        tabs: [CarTabItem] = [],
        rootScreenId: String,
        screens: [CarScreenItem],
        blocked: Bool = false,
        languageCode: String = "en"
    ) {
        self.tabs = tabs
        self.rootScreenId = rootScreenId
        self.screens = screens
        self.blocked = blocked
        self.languageCode = languageCode
    }

    public func screen(_ id: String) -> CarScreenItem? {
        screens.first { $0.id == id }
    }

    /// What the car shows before Dart sent anything: the app's name while it starts.
    public static let starting = CarModelItem(
        rootScreenId: "notice",
        screens: [CarScreenItem(id: "notice", kind: .message, title: "NeoPBX")],
        blocked: true
    )
}

/// A person Siri may call ("Call Lea with NeoPBX").
public struct CarFavouriteItem: Equatable, Sendable {
    public let id: String
    public let name: String
    public let number: String
    public let phoneSystemId: String

    public init(id: String, name: String, number: String, phoneSystemId: String) {
        self.id = id
        self.name = name
        self.number = number
        self.phoneSystemId = phoneSystemId
    }
}

public struct CarCallRequestItem: Equatable, Sendable {
    public let number: String?
    public let personName: String?
    public let contactId: String?
    public let phoneSystemId: String?
    public let origin: CarOriginKind

    public init(
        number: String?,
        personName: String?,
        contactId: String?,
        phoneSystemId: String?,
        origin: CarOriginKind
    ) {
        self.number = number
        self.personName = personName
        self.contactId = contactId
        self.phoneSystemId = phoneSystemId
        self.origin = origin
    }
}

public struct CarActionRequestItem: Equatable, Sendable {
    public let actionId: String
    public let origin: CarOriginKind

    public init(actionId: String, origin: CarOriginKind) {
        self.actionId = actionId
        self.origin = origin
    }
}

public struct CarDrivingStateItem: Equatable, Sendable {
    public let connected: Bool
    public let platform: CarPlatformKind
    public let driving: Bool
    public let phoneLocked: Bool
    public let maxListItems: Int

    public init(
        connected: Bool,
        platform: CarPlatformKind,
        driving: Bool,
        phoneLocked: Bool = false,
        maxListItems: Int
    ) {
        self.connected = connected
        self.platform = platform
        self.driving = driving
        self.phoneLocked = phoneLocked
        self.maxListItems = maxListItems
    }
}

enum CarWireMapper {
    static func fromWire(_ icon: WireCarIcon) -> CarIconKind {
        switch icon {
        case .none: return .none
        case .call: return .call
        case .callMissed: return .callMissed
        case .callIncoming: return .callIncoming
        case .callOutgoing: return .callOutgoing
        case .favourite: return .favourite
        case .person: return .person
        case .team: return .team
        case .recent: return .recent
        case .voicemail: return .voicemail
        case .play: return .play
        case .stop: return .stop
        case .conference: return .conference
        case .meeting: return .meeting
        case .status: return .status
        case .queue: return .queue
        case .phoneSystem: return .phoneSystem
        case .more: return .more
        case .mute: return .mute
        case .unmute: return .unmute
        case .hold: return .hold
        case .resume: return .resume
        case .swap: return .swap
        case .transfer: return .transfer
        case .addPerson: return .addPerson
        case .hangUp: return .hangUp
        case .answer: return .answer
        case .decline: return .decline
        case .delete: return .delete
        case .heard: return .heard
        case .contacts: return .contacts
        case .available: return .available
        case .onCall: return .onCall
        case .away: return .away
        case .doNotDisturb: return .doNotDisturb
        case .offline: return .offline
        case .selected: return .selected
        }
    }

    static func fromWire(_ model: WireCarModel) -> CarModelItem {
        CarModelItem(
            tabs: model.tabs.map {
                CarTabItem(title: $0.title, icon: fromWire($0.icon), screenId: $0.screenId, badge: $0.badge)
            },
            rootScreenId: model.rootScreenId,
            screens: model.screens.map(fromWire),
            blocked: model.blocked,
            languageCode: model.languageCode
        )
    }

    static func fromWire(_ screen: WireCarScreen) -> CarScreenItem {
        let kind: CarScreenKindItem
        switch screen.kind {
        case .list: kind = .list
        case .pane: kind = .pane
        case .message: kind = .message
        }
        return CarScreenItem(
            id: screen.id,
            kind: kind,
            title: screen.title,
            sections: screen.sections.map { section in
                CarSectionItem(
                    title: section.title,
                    rows: section.items.map { item in
                        CarRowItem(
                            id: item.id,
                            title: item.title,
                            texts: item.texts,
                            icon: fromWire(item.icon),
                            actionId: item.actionId,
                            screenId: item.screenId,
                            selected: item.selected,
                            picture: item.picture?.data
                        )
                    }
                )
            },
            buttons: screen.buttons.map {
                CarButtonItem(actionId: $0.actionId, title: $0.title, icon: fromWire($0.icon), primary: $0.primary)
            },
            message: screen.message,
            emptyText: screen.emptyText
        )
    }

    static func fromWire(_ contact: WireVoiceContact) -> CarFavouriteItem {
        CarFavouriteItem(id: contact.id, name: contact.name, number: contact.number, phoneSystemId: contact.phoneSystemId)
    }

    static func toWire(_ origin: CarOriginKind) -> WireCarOrigin {
        switch origin {
        case .carPlay: return .carPlay
        case .androidAuto: return .androidAuto
        case .siri: return .siri
        case .googleAssistant: return .googleAssistant
        }
    }

    static func toWire(_ platform: CarPlatformKind) -> WireCarPlatform {
        switch platform {
        case .none: return .none
        case .carPlay: return .carPlay
        case .androidAuto: return .androidAuto
        }
    }

    static func toWire(_ item: CarCallRequestItem) -> WireCallRequest {
        WireCallRequest(
            number: item.number,
            personName: item.personName,
            contactId: item.contactId,
            phoneSystemId: item.phoneSystemId,
            origin: toWire(item.origin),
            // On iOS only Siri asks for calls (INStartCallIntent, delivered by the system); the
            // app takes no call URL, so every request is the person's own.
            trusted: true
        )
    }

    static func toWire(_ item: CarActionRequestItem) -> WireCarActionRequest {
        WireCarActionRequest(actionId: item.actionId, origin: toWire(item.origin))
    }

    static func toWire(_ item: CarDrivingStateItem) -> WireDrivingState {
        WireDrivingState(
            connected: item.connected,
            platform: toWire(item.platform),
            driving: item.driving,
            phoneLocked: item.phoneLocked,
            maxListItems: Int64(item.maxListItems)
        )
    }
}
