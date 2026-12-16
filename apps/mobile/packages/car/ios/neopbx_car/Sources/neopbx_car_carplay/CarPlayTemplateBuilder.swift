#if NEOPBX_CAR_SWIFTPM_SPLIT || NEOPBX_CARPLAY_ENABLED || NEOPBX_CARPLAY_POD
import CarPlay
import Foundation
import UIKit

#if NEOPBX_CAR_SWIFTPM_SPLIT || NEOPBX_CARPLAY_ENABLED
import neopbx_car
#endif

/// Draws the model Dart built with the templates CarPlay allows communication apps:
/// `CPTabBarTemplate` at the root, `CPListTemplate` for lists and for a sentence (its empty
/// view), `CPInformationTemplate` for an incoming call with its two buttons. No text is made
/// here. CarPlay has no keypad template for apps; CallKit's call screen has the keypad.
enum CarPlayTemplateBuilder {
    static func defaultHostListLimit() -> Int {
        return CarFormatting.clampListLimit(Int(CPListTemplate.maximumItemCount))
    }

    static func defaultHostTabLimit() -> Int {
        return CarFormatting.clampTabCount(Int(CPTabBarTemplate.maximumTabCount))
    }

    static func buildRoot(
        model: CarModelItem,
        maxItems: Int,
        maxTabs: Int,
        scale: CGFloat = 2,
        onRow: @escaping (CarRowItem) -> Void,
        onButton: @escaping (CarButtonItem) -> Void
    ) -> CPTemplate {
        if model.tabs.isEmpty {
            let root = model.screen(model.rootScreenId) ?? CarModelItem.starting.screens[0]
            return buildScreen(root, maxItems: maxItems, scale: scale, onRow: onRow, onButton: onButton)
        }
        return CPTabBarTemplate(
            templates: buildTabs(
                model: model,
                maxItems: maxItems,
                maxTabs: maxTabs,
                scale: scale,
                onRow: onRow,
                onButton: onButton
            )
        )
    }

    static func buildTabs(
        model: CarModelItem,
        maxItems: Int,
        maxTabs: Int,
        scale: CGFloat = 2,
        onRow: @escaping (CarRowItem) -> Void,
        onButton: @escaping (CarButtonItem) -> Void
    ) -> [CPTemplate] {
        return model.tabs.prefix(CarFormatting.clampTabCount(maxTabs)).map { tab in
            let screen = model.screen(tab.screenId) ?? CarScreenItem(id: tab.screenId, title: tab.title)
            let template = buildScreen(screen, maxItems: maxItems, scale: scale, onRow: onRow, onButton: onButton)
            template.tabTitle = tab.title
            template.tabImage = symbol(tab.icon)
            template.showsTabBadge = tab.badge
            return template
        }
    }

    static func buildScreen(
        _ screen: CarScreenItem,
        maxItems: Int,
        scale: CGFloat = 2,
        onRow: @escaping (CarRowItem) -> Void,
        onButton: @escaping (CarButtonItem) -> Void
    ) -> CPTemplate {
        switch screen.kind {
        case .list:
            let list = CPListTemplate(
                title: screen.title,
                sections: sections(screen, maxItems: maxItems, scale: scale, onRow: onRow)
            )
            list.emptyViewTitleVariants = [screen.emptyText]
            return list
        case .message:
            let list = CPListTemplate(title: screen.title, sections: [])
            list.emptyViewTitleVariants = [screen.title]
            list.emptyViewSubtitleVariants = [screen.message ?? ""]
            return list
        case .pane:
            return CPInformationTemplate(
                title: screen.title,
                layout: .leading,
                items: informationItems(screen),
                actions: buttons(screen, onButton: onButton)
            )
        }
    }

    static func informationItems(_ screen: CarScreenItem) -> [CPInformationItem] {
        return [CPInformationItem(title: nil, detail: screen.message ?? screen.title)]
    }

    static func buttons(_ screen: CarScreenItem, onButton: @escaping (CarButtonItem) -> Void) -> [CPTextButton] {
        return screen.buttons.prefix(2).map { button in
            CPTextButton(title: button.title, textStyle: button.primary ? .confirm : .normal) { _ in
                onButton(button)
            }
        }
    }

    /// The sections of a list, cut to the car's limit.
    static func sections(
        _ screen: CarScreenItem,
        maxItems: Int,
        scale: CGFloat = 2,
        onRow: @escaping (CarRowItem) -> Void
    ) -> [CPListSection] {
        var left = CarFormatting.clampListLimit(maxItems)
        var out: [CPListSection] = []
        for section in screen.sections where left > 0 {
            let rows = Array(section.rows.prefix(left))
            left -= rows.count
            if rows.isEmpty { continue }
            let items: [CPListItem] = rows.map { row in
                let item = CPListItem(
                    text: row.title,
                    detailText: row.texts.isEmpty ? nil : row.texts.joined(separator: ", "),
                    image: roundPicture(row.picture, scale: scale) ?? symbol(row.icon)
                )
                if row.screenId != nil {
                    item.accessoryType = .disclosureIndicator
                }
                if row.screenId != nil || row.actionId != nil {
                    item.handler = { _, completion in
                        onRow(row)
                        completion()
                    }
                }
                return item
            }
            out.append(CPListSection(items: items, header: section.title, sectionIndexTitle: nil))
        }
        return out
    }

    /// A colleague's picture cut round like the phone app's, filling a list item's image slot
    /// (`CPListItem.maximumImageSize`, in points) at the car screen's [scale], so CarPlay need
    /// not scale it; nil for none, one over 256 KB or one that does not decode.
    static func roundPicture(_ data: Data?, scale: CGFloat) -> UIImage? {
        guard let data, !data.isEmpty, data.count <= 256 * 1024, let image = UIImage(data: data) else { return nil }
        let source = image.size
        guard source.width > 0, source.height > 0 else { return nil }
        let slot = CPListItem.maximumImageSize
        let side = min(slot.width, slot.height)
        guard side > 0 else { return nil }
        let format = UIGraphicsImageRendererFormat()
        format.scale = scale > 0 ? scale : 2
        format.opaque = false
        let renderer = UIGraphicsImageRenderer(size: CGSize(width: side, height: side), format: format)
        return renderer.image { _ in
            UIBezierPath(ovalIn: CGRect(x: 0, y: 0, width: side, height: side)).addClip()
            // Fill the circle: the shorter side meets it, the longer one is cut off evenly.
            let fill = side / min(source.width, source.height)
            let drawn = CGSize(width: source.width * fill, height: source.height * fill)
            image.draw(in: CGRect(
                x: (side - drawn.width) / 2,
                y: (side - drawn.height) / 2,
                width: drawn.width,
                height: drawn.height
            ))
        }
    }

    static func symbol(_ icon: CarIconKind) -> UIImage? {
        let name: String
        switch icon {
        case .none: return nil
        case .call, .callOutgoing, .answer: name = "phone.fill"
        case .callIncoming: name = "phone.arrow.down.left.fill"
        case .callMissed: name = "phone.down.fill"
        case .onCall: name = "phone.connection.fill"
        case .hangUp, .decline: name = "phone.down.fill"
        case .favourite: name = "star.fill"
        case .person, .contacts: name = "person.crop.circle"
        case .team: name = "person.2.fill"
        case .recent: name = "clock.fill"
        case .voicemail: name = "recordingtape"
        case .play, .resume: name = "play.fill"
        case .stop: name = "stop.fill"
        case .conference, .meeting: name = "person.3.fill"
        case .status, .available: name = "circle.fill"
        case .away: name = "circle"
        case .doNotDisturb: name = "minus.circle.fill"
        case .offline: name = "circle.dashed"
        case .queue: name = "list.bullet"
        case .phoneSystem: name = "building.2"
        case .more: name = "ellipsis.circle"
        case .mute: name = "mic.slash.fill"
        case .unmute: name = "mic.fill"
        case .hold: name = "pause.fill"
        case .swap: name = "arrow.up.arrow.down"
        case .transfer: name = "arrow.right"
        case .addPerson: name = "person.badge.plus"
        case .delete: name = "trash"
        case .heard, .selected: name = "checkmark"
        }
        return UIImage(systemName: name)
    }
}
#endif
