#if NEOPBX_CAR_SWIFTPM_SPLIT || NEOPBX_CARPLAY_ENABLED || NEOPBX_CARPLAY_POD
import CarPlay
import Foundation

#if NEOPBX_CAR_SWIFTPM_SPLIT || NEOPBX_CARPLAY_ENABLED
import neopbx_car
#endif

/// The parts of `CPInterfaceController` the coordinator uses, so the scene can be tested
/// without a CarPlay screen.
protocol CarPlayInterfaceControlling: AnyObject {
    var templateDepth: Int { get }
    /// Whether the template is still open: the driver may have gone back from it.
    func holds(_ template: CPTemplate) -> Bool
    /// The car screen's scale, which pictures are drawn at (not the phone's).
    var displayScale: CGFloat { get }
    func setRoot(_ template: CPTemplate, animated: Bool)
    func push(_ template: CPTemplate, animated: Bool)
    func popToRoot(animated: Bool)
    func updateTabBar(_ tabBar: CPTabBarTemplate, templates: [CPTemplate])
}

final class LiveCarPlayInterfaceController: CarPlayInterfaceControlling {
    private let controller: CPInterfaceController

    init(_ controller: CPInterfaceController) {
        self.controller = controller
    }

    var templateDepth: Int {
        return controller.templates.count
    }

    func holds(_ template: CPTemplate) -> Bool {
        return controller.templates.contains { $0 === template }
    }

    var displayScale: CGFloat {
        let scale = controller.carTraitCollection.displayScale
        return scale > 0 ? scale : 2
    }

    func setRoot(_ template: CPTemplate, animated: Bool) {
        controller.setRootTemplate(template, animated: animated, completion: nil)
    }

    func push(_ template: CPTemplate, animated: Bool) {
        controller.pushTemplate(template, animated: animated, completion: nil)
    }

    func popToRoot(animated: Bool) {
        controller.popToRootTemplate(animated: animated, completion: nil)
    }

    func updateTabBar(_ tabBar: CPTabBarTemplate, templates: [CPTemplate]) {
        tabBar.updateTemplates(templates)
    }
}

/// Shows the model on the CarPlay screen and keeps it current: the tabs are updated in place
/// (the driver's tab and the screens they opened stay), an opened screen is updated or closed
/// when its row went away, and a tap sends the row's action id to Dart.
///
/// CarPlay's templates are not thread-safe: everything here runs on the main queue, where the
/// scene's callbacks and the store's refreshes arrive. Each entry point checks it, so a caller
/// on another thread stops at once instead of racing a refresh (#1080).
final class CarPlaySceneCoordinator {
    let configuration: CarPlayConfiguration
    private let store: CarDataStore
    private let maxItemsProvider: () -> Int
    private let maxTabsProvider: () -> Int

    private var interfaceController: CarPlayInterfaceControlling?
    private var activeTabBar: CPTabBarTemplate?
    private var tabCount = 0
    private var listenerToken: UUID?

    /// The screens opened on top of the root, with their templates.
    private(set) var openScreens: [(id: String, template: CPTemplate)] = []
    private(set) var isSceneActive: Bool = false

    init(
        configuration: CarPlayConfiguration = CarPlayConfiguration.fromBundle(.main),
        store: CarDataStore = .shared,
        maxItemsProvider: @escaping () -> Int = { CarPlayTemplateBuilder.defaultHostListLimit() },
        maxTabsProvider: @escaping () -> Int = { CarPlayTemplateBuilder.defaultHostTabLimit() }
    ) {
        self.configuration = configuration
        self.store = store
        self.maxItemsProvider = maxItemsProvider
        self.maxTabsProvider = maxTabsProvider
    }

    @discardableResult
    func connect(
        interfaceController: CarPlayInterfaceControlling,
        initialDrivingRestricted: Bool = false
    ) -> CPTemplate? {
        dispatchPrecondition(condition: .onQueue(.main))
        guard configuration.isCarPlayEnabled else {
            isSceneActive = false
            return nil
        }
        self.interfaceController = interfaceController
        isSceneActive = true
        reportState(connected: true, driving: initialDrivingRestricted)

        if let existing = listenerToken {
            store.removeListener(existing)
        }
        listenerToken = store.addListener { [weak self] in
            DispatchQueue.main.async {
                self?.refresh()
            }
        }
        return setRoot()
    }

    func updateDrivingRestriction(_ isRestricted: Bool) {
        dispatchPrecondition(condition: .onQueue(.main))
        guard isSceneActive else { return }
        reportState(connected: true, driving: isRestricted)
    }

    func disconnect() {
        dispatchPrecondition(condition: .onQueue(.main))
        if let token = listenerToken {
            store.removeListener(token)
            listenerToken = nil
        }
        interfaceController = nil
        activeTabBar = nil
        openScreens = []
        if isSceneActive {
            isSceneActive = false
            reportState(connected: false, driving: false)
        }
    }

    /// Applies the store's model to what the car shows.
    func refresh() {
        dispatchPrecondition(condition: .onQueue(.main))
        guard isSceneActive, let controller = interfaceController else { return }
        let model = store.currentModel()
        if let tabBar = activeTabBar, !model.tabs.isEmpty, min(model.tabs.count, maxTabs) == tabCount, !model.blocked {
            controller.updateTabBar(tabBar, templates: tabs(model))
        } else {
            setRoot()
            return
        }
        // A screen that went away and that the driver left already closes nothing
        openScreens.removeAll { model.screen($0.id) == nil && !controller.holds($0.template) }
        for open in openScreens {
            guard let screen = model.screen(open.id), !model.blocked else {
                controller.popToRoot(animated: false)
                openScreens = []
                return
            }
            update(open.template, with: screen)
        }
    }

    /// Opens a screen of the model, within CarPlay's depth of five templates.
    func open(_ screenId: String) {
        dispatchPrecondition(condition: .onQueue(.main))
        guard
            isSceneActive,
            let controller = interfaceController,
            controller.templateDepth < CarFormatting.maxTemplateDepth,
            let screen = store.screen(screenId)
        else {
            return
        }
        let template = CarPlayTemplateBuilder.buildScreen(
            screen,
            maxItems: maxItemsProvider(),
            scale: pictureScale,
            onRow: { [weak self] row in self?.tap(row) },
            onButton: { [weak self] button in self?.store.dispatchAction(button.actionId, origin: .carPlay) }
        )
        openScreens.append((screenId, template))
        controller.push(template, animated: true)
    }

    /// A row tapped on the car: opens its screen or sends its action id.
    func tap(_ row: CarRowItem) {
        dispatchPrecondition(condition: .onQueue(.main))
        if let target = row.screenId {
            open(target)
        } else if let action = row.actionId {
            store.dispatchAction(action, origin: .carPlay)
        }
    }

    private var maxTabs: Int { CarFormatting.clampTabCount(maxTabsProvider()) }

    @discardableResult
    private func setRoot() -> CPTemplate {
        let model = store.currentModel()
        let root = CarPlayTemplateBuilder.buildRoot(
            model: model,
            maxItems: maxItemsProvider(),
            maxTabs: maxTabsProvider(),
            scale: pictureScale,
            onRow: { [weak self] row in self?.tap(row) },
            onButton: { [weak self] button in self?.store.dispatchAction(button.actionId, origin: .carPlay) }
        )
        activeTabBar = root as? CPTabBarTemplate
        tabCount = activeTabBar == nil ? 0 : min(model.tabs.count, maxTabs)
        openScreens = []
        interfaceController?.setRoot(root, animated: false)
        return root
    }

    private func tabs(_ model: CarModelItem) -> [CPTemplate] {
        return CarPlayTemplateBuilder.buildTabs(
            model: model,
            maxItems: maxItemsProvider(),
            maxTabs: maxTabsProvider(),
            scale: pictureScale,
            onRow: { [weak self] row in self?.tap(row) },
            onButton: { [weak self] button in self?.store.dispatchAction(button.actionId, origin: .carPlay) }
        )
    }

    /// The scale pictures are drawn at: the connected car screen's.
    var pictureScale: CGFloat {
        return interfaceController?.displayScale ?? 2
    }

    private func update(_ template: CPTemplate, with screen: CarScreenItem) {
        if let list = template as? CPListTemplate, screen.kind == .list {
            list.updateSections(
                CarPlayTemplateBuilder.sections(
                    screen,
                    maxItems: maxItemsProvider(),
                    scale: pictureScale,
                    onRow: { [weak self] row in self?.tap(row) }
                )
            )
        } else if let info = template as? CPInformationTemplate, screen.kind == .pane {
            info.items = CarPlayTemplateBuilder.informationItems(screen)
            info.actions = CarPlayTemplateBuilder.buttons(screen, onButton: { [weak self] button in
                self?.store.dispatchAction(button.actionId, origin: .carPlay)
            })
        }
    }

    private func reportState(connected: Bool, driving: Bool) {
        store.updateDrivingState(
            CarDrivingStateItem(
                connected: connected,
                platform: connected ? .carPlay : .none,
                driving: driving,
                phoneLocked: store.currentDrivingState().phoneLocked,
                maxListItems: connected ? CarFormatting.clampListLimit(maxItemsProvider()) : CarDataStore.defaultMaxListItems
            )
        )
    }
}
#endif
