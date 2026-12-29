import AVFoundation
import Carbon
import Cocoa
import CoreAudio
import IOKit.pwr_mgt
import FlutterMacOS
import MediaPlayer
import Security
import UserNotifications

@main
class AppDelegate: FlutterAppDelegate {
  /// Only when the main window was closed: AppKit asks this too when the
  /// app hides its last window (to the tray, or behind the fax window).
  override func applicationShouldTerminateAfterLastWindowClosed(_ sender: NSApplication) -> Bool {
    return DesktopWindowPlugin.closed
  }

  override func applicationSupportsSecureRestorableState(_ app: NSApplication) -> Bool {
    return true
  }

  /// When macOS said the session ends (logout, restart, shutdown). A quit
  /// within 30 seconds is the session's; after a logout another program
  /// cancelled, a later Quit asks again.
  private var sessionEndingAt: Date?

  override func applicationWillFinishLaunching(_ notification: Notification) {
    super.applicationWillFinishLaunching(notification)
    // The fax window's own process: a window of the app, no second app in the Dock
    if FaxWindowPlugin.wanted { NSApp.setActivationPolicy(.accessory) }
    NSWorkspace.shared.notificationCenter.addObserver(
      forName: NSWorkspace.willPowerOffNotification, object: nil, queue: .main
    ) { [weak self] _ in
      self?.sessionEndingAt = Date()
    }
  }

  /// NeoPBX never holds or delays the end of the session (P141). Flutter's
  /// own answer cancels the quit to ask the Dart side, and a cancelled quit
  /// cancels the logout, so at the session's end the app quits at once,
  /// unasked. The fax printer program loses its standard input with the
  /// app and takes nothing more: what the print system still queues stays
  /// there, printouts it held are said lost at the next start.
  override func applicationShouldTerminate(_ sender: NSApplication) -> NSApplication.TerminateReply {
    let powerOff = sessionEndingAt.map { Date().timeIntervalSince($0) < 30 } ?? false
    if powerOff || AppDelegate.endsSession(NSAppleEventManager.shared().currentAppleEvent) {
      return .terminateNow
    }
    return super.applicationShouldTerminate(sender)
  }

  /// loginwindow's quit event names why: logout, restart or shutdown.
  static func endsSession(_ event: NSAppleEventDescriptor?) -> Bool {
    guard let event, event.eventClass == AEEventClass(kCoreEventClass),
      event.eventID == AEEventID(kAEQuitApplication),
      let reason = event.attributeDescriptor(forKeyword: AEKeyword(kAEQuitReason))?.enumCodeValue
    else { return false }
    return [kAELogOut, kAEReallyLogOut, kAERestart, kAEShutDown].map { OSType($0) }.contains(reason)
  }

  // Links from other programs (tel:, callto:, sip:, neopbx://, the identity
  // provider's way back). macOS runs one NeoPBX and sends them to it.
  override func application(_ application: NSApplication, open all: [URL]) {
    // Windows' notifications come back by this link. Here a click needs none, so nothing takes it
    let urls = all.filter { !$0.absoluteString.lowercased().hasPrefix("neopbx://message") }
    if urls.isEmpty { return }
    DesktopLinksPlugin.deliver(urls.map { $0.absoluteString })
    // A print's link: the fax window shows the printout, and the app decides whether the main window comes
    // up (locked, signed out) (#2023)
    let printouts = urls.allSatisfy { $0.scheme?.lowercased() == "neopbx-fax" }
    if printouts { return }
    NSApp.activate(ignoringOtherApps: true)
    mainFlutterWindow?.makeKeyAndOrderFront(nil)
  }
}

/// `org.neopbx.app/fax_process` in the fax window's own process (#1969): the
/// app starts itself with `--fax-window <socket>` and talks to it over that
/// socket (lib/features/desktop/fax_printer/fax_process.dart). "show" raises
/// the window over the others, "hide" hides it, and closing it hides it and
/// calls "closed": the printout stays in Fax.
final class FaxWindowPlugin: NSObject, FlutterPlugin {
  static weak var window: NSWindow?
  private static var channel: FlutterMethodChannel?

  static var wanted: Bool { CommandLine.arguments.contains("--fax-window") }

  /// The socket the window's Dart connects to: the argument after `--fax-window`.
  static var socket: String? {
    let args = CommandLine.arguments
    guard let at = args.firstIndex(of: "--fax-window"), at + 1 < args.count else { return nil }
    return args[at + 1]
  }

  static func register(with registrar: FlutterPluginRegistrar) {
    let channel = FlutterMethodChannel(name: "org.neopbx.app/fax_process", binaryMessenger: registrar.messenger)
    self.channel = channel
    registrar.addMethodCallDelegate(FaxWindowPlugin(), channel: channel)
  }

  func handle(_ call: FlutterMethodCall, result: @escaping FlutterResult) {
    switch call.method {
    case "show":
      // Raised once for each printout: nothing else raises it
      if let window = Self.window {
        window.alphaValue = 1
        window.ignoresMouseEvents = false
        window.level = .floating
        NSApp.activate(ignoringOtherApps: true)
        window.makeKeyAndOrderFront(nil)
      }
      result(nil)
    case "hide":
      Self.window?.orderOut(nil)
      result(nil)
    default:
      result(FlutterMethodNotImplemented)
    }
  }

  static func closeRequested() {
    window?.orderOut(nil)
    channel?.invokeMethod("closed", arguments: nil)
  }
}

/// The app's own channels on macOS. They live in this file, as on iOS, so the
/// Xcode project keeps its file list.
enum DesktopPlugins {
  static func register(with registry: FlutterPluginRegistry) {
    InstallKeyPlugin.register(with: registry.registrar(forPlugin: "NeoPbxInstallKey"))
    AppPermissionsPlugin.register(with: registry.registrar(forPlugin: "NeoPbxPermissions"))
    DesktopLinksPlugin.register(with: registry.registrar(forPlugin: "NeoPbxDesktopLinks"))
    DesktopWindowPlugin.register(with: registry.registrar(forPlugin: "NeoPbxDesktopWindow"))
    CallNotificationsPlugin.register(with: registry.registrar(forPlugin: "NeoPbxCallNotifications"))
    TrayPlugin.register(with: registry.registrar(forPlugin: "NeoPbxTray"))
    ShortcutsPlugin.register(with: registry.registrar(forPlugin: "NeoPbxShortcuts"))
    HeadsetPlugin.register(with: registry.registrar(forPlugin: "NeoPbxHeadset"))
    DesktopSoundPlugin.register(with: registry.registrar(forPlugin: "NeoPbxDesktopSound"))
  }
}

/// `org.neopbx.app/shortcuts` (lib/features/desktop/shortcuts/global_shortcuts.dart):
/// shortcuts that work while another program is in front, through Carbon's
/// `RegisterEventHotKey`, which needs no accessibility permission.
final class ShortcutsPlugin: NSObject, FlutterPlugin {
  private static var shared: ShortcutsPlugin?
  private var channel: FlutterMethodChannel?
  private var refs: [EventHotKeyRef] = []
  private var actions: [UInt32: String] = [:]
  private var handler: EventHandlerRef?

  private static let signature: OSType = 0x4E_50_42_58  // "NPBX"

  // The names of lib/features/desktop/shortcuts/hotkey.dart to key codes
  // (the key's place on an ANSI keyboard).
  private static let keyCodes: [String: Int] = [
    "A": kVK_ANSI_A, "B": kVK_ANSI_B, "C": kVK_ANSI_C, "D": kVK_ANSI_D, "E": kVK_ANSI_E, "F": kVK_ANSI_F,
    "G": kVK_ANSI_G, "H": kVK_ANSI_H, "I": kVK_ANSI_I, "J": kVK_ANSI_J, "K": kVK_ANSI_K, "L": kVK_ANSI_L,
    "M": kVK_ANSI_M, "N": kVK_ANSI_N, "O": kVK_ANSI_O, "P": kVK_ANSI_P, "Q": kVK_ANSI_Q, "R": kVK_ANSI_R,
    "S": kVK_ANSI_S, "T": kVK_ANSI_T, "U": kVK_ANSI_U, "V": kVK_ANSI_V, "W": kVK_ANSI_W, "X": kVK_ANSI_X,
    "Y": kVK_ANSI_Y, "Z": kVK_ANSI_Z,
    "0": kVK_ANSI_0, "1": kVK_ANSI_1, "2": kVK_ANSI_2, "3": kVK_ANSI_3, "4": kVK_ANSI_4,
    "5": kVK_ANSI_5, "6": kVK_ANSI_6, "7": kVK_ANSI_7, "8": kVK_ANSI_8, "9": kVK_ANSI_9,
    "F1": kVK_F1, "F2": kVK_F2, "F3": kVK_F3, "F4": kVK_F4, "F5": kVK_F5, "F6": kVK_F6,
    "F7": kVK_F7, "F8": kVK_F8, "F9": kVK_F9, "F10": kVK_F10, "F11": kVK_F11, "F12": kVK_F12,
    "Space": kVK_Space, "Enter": kVK_Return, "Tab": kVK_Tab, "Backspace": kVK_Delete,
    "Delete": kVK_ForwardDelete, "Insert": kVK_Help, "Home": kVK_Home, "End": kVK_End,
    "PageUp": kVK_PageUp, "PageDown": kVK_PageDown, "Up": kVK_UpArrow, "Down": kVK_DownArrow,
    "Left": kVK_LeftArrow, "Right": kVK_RightArrow,
  ]

  static func register(with registrar: FlutterPluginRegistrar) {
    let plugin = ShortcutsPlugin()
    let channel = FlutterMethodChannel(name: "org.neopbx.app/shortcuts", binaryMessenger: registrar.messenger)
    plugin.channel = channel
    shared = plugin
    registrar.addMethodCallDelegate(plugin, channel: channel)
  }

  func handle(_ call: FlutterMethodCall, result: @escaping FlutterResult) {
    switch call.method {
    case "supported":
      result(true)
    case "register":
      result(register(call.arguments as? [[String: Any]] ?? []))
    case "selection":
      // macOS keeps no selection apart from the clipboard.
      result(nil)
    default:
      result(FlutterMethodNotImplemented)
    }
  }

  private func installHandler() {
    guard handler == nil else { return }
    var spec = EventTypeSpec(eventClass: OSType(kEventClassKeyboard), eventKind: UInt32(kEventHotKeyPressed))
    InstallEventHandler(GetApplicationEventTarget(), { _, event, _ -> OSStatus in
      var id = EventHotKeyID()
      GetEventParameter(event, EventParamName(kEventParamDirectObject), EventParamType(typeEventHotKeyID), nil,
                        MemoryLayout<EventHotKeyID>.size, nil, &id)
      if let plugin = ShortcutsPlugin.shared, let action = plugin.actions[id.id] {
        plugin.channel?.invokeMethod("onPressed", arguments: action)
      }
      return noErr
    }, 1, &spec, nil, &handler)
  }

  private func register(_ list: [[String: Any]]) -> [String] {
    installHandler()
    for ref in refs { UnregisterEventHotKey(ref) }
    refs = []
    actions = [:]
    var taken: [String] = []
    var next: UInt32 = 1
    for entry in list {
      guard let id = entry["id"] as? String, let key = entry["key"] as? String,
            let code = Self.keyCodes[key] else { continue }
      var mods: UInt32 = 0
      if (entry["ctrl"] as? Bool) == true { mods |= UInt32(controlKey) }
      if (entry["alt"] as? Bool) == true { mods |= UInt32(optionKey) }
      if (entry["shift"] as? Bool) == true { mods |= UInt32(shiftKey) }
      if (entry["meta"] as? Bool) == true { mods |= UInt32(cmdKey) }
      var ref: EventHotKeyRef?
      let number = next
      next += 1
      let status = RegisterEventHotKey(UInt32(code), mods, EventHotKeyID(signature: Self.signature, id: number),
                                       GetApplicationEventTarget(), 0, &ref)
      if status == noErr, let ref = ref {
        refs.append(ref)
        actions[number] = id
      } else {
        // Another program has it (eventHotKeyExistsErr).
        taken.append(id)
      }
    }
    return taken
  }
}

/// `org.neopbx.app/headset` (lib/features/desktop/headset/headset_buttons.dart):
/// a headset's buttons while a call rings or runs. The system sends them to
/// the app that plays last ("now playing"), so the app says it plays while
/// it has them and stops saying so after, which gives them back to the music
/// player. Play/pause answers and hangs up, stop hangs up.
final class HeadsetPlugin: NSObject, FlutterPlugin {
  private var channel: FlutterMethodChannel?
  private var targets: [(MPRemoteCommand, Any)] = []

  static func register(with registrar: FlutterPluginRegistrar) {
    let plugin = HeadsetPlugin()
    let channel = FlutterMethodChannel(name: "org.neopbx.app/headset", binaryMessenger: registrar.messenger)
    plugin.channel = channel
    registrar.addMethodCallDelegate(plugin, channel: channel)
  }

  func handle(_ call: FlutterMethodCall, result: @escaping FlutterResult) {
    switch call.method {
    case "setActive":
      setActive((call.arguments as? Bool) == true)
      result(nil)
    default:
      result(FlutterMethodNotImplemented)
    }
  }

  private func setActive(_ active: Bool) {
    if active == !targets.isEmpty { return }
    let center = MPRemoteCommandCenter.shared()
    let info = MPNowPlayingInfoCenter.default()
    if !active {
      for (command, target) in targets { command.removeTarget(target) }
      targets = []
      info.nowPlayingInfo = nil
      info.playbackState = .stopped
      return
    }
    let presses: [(MPRemoteCommand, String)] = [
      (center.togglePlayPauseCommand, "call"),
      (center.playCommand, "call"),
      (center.pauseCommand, "call"),
      (center.stopCommand, "hangUp"),
    ]
    for (command, button) in presses {
      command.isEnabled = true
      let target = command.addTarget { [weak self] _ in
        self?.channel?.invokeMethod("onPressed", arguments: button)
        return .success
      }
      targets.append((command, target))
    }
    // A call, not a song: the app's name and no caller (it shows on the
    // lock screen).
    info.nowPlayingInfo = [MPMediaItemPropertyTitle: "NeoPBX"]
    info.playbackState = .playing
  }
}

/// `org.neopbx.app/tray` (lib/features/desktop/tray/system_tray.dart): the
/// icon in the menu bar with its menu. A click opens the menu, as on every
/// menu bar item; a row sends "onMenu" with its id.
final class TrayPlugin: NSObject, FlutterPlugin {
  private var channel: FlutterMethodChannel?
  private var item: NSStatusItem?
  private var ids: [String] = []

  static func register(with registrar: FlutterPluginRegistrar) {
    let plugin = TrayPlugin()
    let channel = FlutterMethodChannel(name: "org.neopbx.app/tray", binaryMessenger: registrar.messenger)
    plugin.channel = channel
    registrar.addMethodCallDelegate(plugin, channel: channel)
  }

  func handle(_ call: FlutterMethodCall, result: @escaping FlutterResult) {
    switch call.method {
    case "set":
      result(set(call.arguments as? [String: Any] ?? [:]))
    case "remove":
      if let item = item { NSStatusBar.system.removeStatusItem(item) }
      item = nil
      result(nil)
    default:
      result(FlutterMethodNotImplemented)
    }
  }

  private func set(_ args: [String: Any]) -> Bool {
    let item = self.item ?? NSStatusBar.system.statusItem(withLength: NSStatusItem.squareLength)
    self.item = item
    if let data = (args["png"] as? FlutterStandardTypedData)?.data, let image = NSImage(data: data) {
      image.size = NSSize(width: 18, height: 18)
      // The menu bar draws it in its own colour from the shape.
      image.isTemplate = (args["template"] as? Bool) ?? true
      item.button?.image = image
    }
    item.button?.toolTip = args["tooltip"] as? String
    let menu = NSMenu()
    menu.autoenablesItems = false
    ids = []
    for (index, entry) in ((args["menu"] as? [[String: Any]]) ?? []).enumerated() {
      ids.append(entry["id"] as? String ?? "")
      if (entry["separator"] as? Bool) == true {
        menu.addItem(.separator())
        continue
      }
      let row = NSMenuItem(title: entry["label"] as? String ?? "", action: #selector(picked(_:)), keyEquivalent: "")
      row.target = self
      row.tag = index
      row.state = (entry["checked"] as? Bool) == true ? .on : .off
      row.isEnabled = (entry["enabled"] as? Bool) ?? true
      menu.addItem(row)
    }
    item.menu = menu
    return true
  }

  @objc private func picked(_ sender: NSMenuItem) {
    guard sender.tag >= 0, sender.tag < ids.count else { return }
    channel?.invokeMethod("onMenu", arguments: ids[sender.tag])
  }
}

/// `org.neopbx.app/call_notifications`
/// (lib/features/desktop/call_notifications.dart): a ringing call in the
/// Notification Center with Answer and Decline. And `org.neopbx.app/message_notifications`
/// (message_notifications.dart): chat messages, voicemail and faxes. macOS has one delegate
/// for both.
final class CallNotificationsPlugin: NSObject, FlutterPlugin, UNUserNotificationCenterDelegate {
  private static var shared: CallNotificationsPlugin?
  private var channel: FlutterMethodChannel?
  private static let category = "org.neopbx.app.call"
  // Each call gets a request of its own: a click on an earlier caller's
  // notification carries that request's id and is dropped.
  private var count = 0
  private var current: String?

  private var messages: FlutterMethodChannel?
  // What stands in for a message's text where macOS hides it, on the locked screen unless
  // the person chose otherwise: a category carries it, one for each wording.
  private var categories: [String: UNNotificationCategory] = [:]
  // A click that came before the app's Dart asked: it started the app.
  private var click: [String: String]?
  private var listens = false

  static func register(with registrar: FlutterPluginRegistrar) {
    let channel = FlutterMethodChannel(name: "org.neopbx.app/call_notifications", binaryMessenger: registrar.messenger)
    let plugin = CallNotificationsPlugin()
    plugin.channel = channel
    shared = plugin
    registrar.addMethodCallDelegate(plugin, channel: channel)
    let messages = FlutterMethodChannel(
      name: "org.neopbx.app/message_notifications", binaryMessenger: registrar.messenger)
    messages.setMethodCallHandler { [weak plugin] call, result in plugin?.handleMessage(call, result: result) }
    plugin.messages = messages
    UNUserNotificationCenter.current().delegate = plugin
  }

  func handle(_ call: FlutterMethodCall, result: @escaping FlutterResult) {
    let center = UNUserNotificationCenter.current()
    switch call.method {
    case "showIncoming":
      let args = call.arguments as? [String: Any] ?? [:]
      let answer = UNNotificationAction(
        identifier: "answer", title: args["answer"] as? String ?? "Answer", options: [.foreground])
      let decline = UNNotificationAction(
        identifier: "decline", title: args["decline"] as? String ?? "Decline", options: [.destructive])
      setCategory(UNNotificationCategory(identifier: Self.category, actions: [answer, decline], intentIdentifiers: []))
      let content = UNMutableNotificationContent()
      content.title = args["title"] as? String ?? ""
      content.body = args["body"] as? String ?? ""
      content.categoryIdentifier = Self.category
      if #available(macOS 12.0, *) { content.interruptionLevel = .timeSensitive }
      removeCurrent(center)
      count += 1
      let id = "org.neopbx.app.incoming.\(count)"
      current = id
      center.add(UNNotificationRequest(identifier: id, content: content, trigger: nil))
      result(nil)
    case "close":
      removeCurrent(center)
      result(nil)
    default:
      result(FlutterMethodNotImplemented)
    }
  }

  /// macOS replaces all categories at once, so the others go along.
  private func setCategory(_ category: UNNotificationCategory) {
    categories[category.identifier] = category
    UNUserNotificationCenter.current().setNotificationCategories(Set(categories.values))
  }

  private func handleMessage(_ call: FlutterMethodCall, result: @escaping FlutterResult) {
    let center = UNUserNotificationCenter.current()
    let args = call.arguments as? [String: Any] ?? [:]
    let system = args["systemId"] as? String ?? ""
    let conversation = args["conversationId"] as? String ?? ""
    let prefix = "org.neopbx.app.message.\(system)/"
    switch call.method {
    case "show":
      let discreet = args["discreet"] as? String ?? "NeoPBX"
      let category = "org.neopbx.app.message.\(discreet)"
      if categories[category] == nil {
        setCategory(
          UNNotificationCategory(
            identifier: category, actions: [], intentIdentifiers: [], hiddenPreviewsBodyPlaceholder: discreet, options: []))
      }
      let content = UNMutableNotificationContent()
      content.title = args["title"] as? String ?? ""
      content.body = args["body"] as? String ?? ""
      content.categoryIdentifier = category
      content.sound = .default
      content.userInfo = ["systemId": system, "conversationId": conversation]
      // Asks the person once; later it only says what they chose
      center.requestAuthorization(options: [.alert, .sound, .badge]) { allowed, _ in
        guard allowed else {
          DispatchQueue.main.async { result(FlutterError(code: "no_notification", message: nil, details: nil)) }
          return
        }
        center.add(UNNotificationRequest(identifier: prefix + conversation, content: content, trigger: nil)) { error in
          DispatchQueue.main.async {
            result(error.map { FlutterError(code: "no_notification", message: $0.localizedDescription, details: nil) })
          }
        }
      }
    case "close":
      center.removeDeliveredNotifications(withIdentifiers: [prefix + conversation])
      result(nil)
    case "closeSystem":
      center.getDeliveredNotifications { delivered in
        let ids = delivered.map { $0.request.identifier }.filter { $0.hasPrefix(prefix) }
        center.removeDeliveredNotifications(withIdentifiers: ids)
        DispatchQueue.main.async { result(nil) }
      }
    case "standing":
      center.getDeliveredNotifications { delivered in
        let count = delivered.filter { $0.request.identifier.hasPrefix("org.neopbx.app.message.") }.count
        DispatchQueue.main.async { result(count) }
      }
    case "locked":
      let session = CGSessionCopyCurrentDictionary() as? [String: Any]
      result(session?["CGSSessionScreenIsLocked"] as? Bool ?? false)
    case "takeClick":
      listens = true
      result(click)
      click = nil
    default:
      result(FlutterMethodNotImplemented)
    }
  }

  private func removeCurrent(_ center: UNUserNotificationCenter) {
    guard let id = current else { return }
    current = nil
    center.removeDeliveredNotifications(withIdentifiers: [id])
    center.removePendingNotificationRequests(withIdentifiers: [id])
  }

  // Shown also while the app is in front (another window of it).
  func userNotificationCenter(
    _ center: UNUserNotificationCenter, willPresent notification: UNNotification,
    withCompletionHandler completionHandler: @escaping (UNNotificationPresentationOptions) -> Void
  ) {
    completionHandler([.banner, .list])
  }

  func userNotificationCenter(
    _ center: UNUserNotificationCenter, didReceive response: UNNotificationResponse,
    withCompletionHandler completionHandler: @escaping () -> Void
  ) {
    switch response.actionIdentifier {
    case "answer", "decline":
      let id = response.notification.request.identifier
      let action = response.actionIdentifier
      // On the main thread, where the channel and `current` live.
      DispatchQueue.main.async {
        if id == self.current {
          self.channel?.invokeMethod("onAction", arguments: action)
        }
      }
    default:
      // A click on the notification itself: the app comes forward.
      NSApp.activate(ignoringOtherApps: true)
      if let clicked = response.notification.request.content.userInfo as? [String: String],
        clicked["conversationId"] != nil
      {
        DispatchQueue.main.async {
          if self.listens {
            self.messages?.invokeMethod("onClick", arguments: clicked)
          } else {
            self.click = clicked
          }
        }
      }
    }
    completionHandler()
  }
}

/// `org.neopbx.app/desktop_window` (lib/core/platform/desktop_window.dart):
/// the strip at a screen edge as a borderless window over others on every
/// Space. macOS keeps no screen edge free for an app, so other windows can
/// go under it; the settings say so.
final class DesktopWindowPlugin: NSObject, FlutterPlugin {
  static weak var window: NSWindow?
  /// The tray is there: closing the window asks the app (onClose).
  static var closeToTray = false
  /// The main window was closed, not hidden (MainFlutterWindow.close).
  static var closed = false
  /// Most recent left mouse-down on the main window, for performDrag(with:).
  static var lastMouseDownEvent: NSEvent?
  private static var windowChannel: FlutterMethodChannel?
  /// The power assertion that keeps the Mac awake during a call.
  private var awake: IOPMAssertionID = 0
  private var saved: (style: NSWindow.StyleMask, level: NSWindow.Level, behavior: NSWindow.CollectionBehavior)?

  static func register(with registrar: FlutterPluginRegistrar) {
    let channel = FlutterMethodChannel(name: "org.neopbx.app/desktop_window", binaryMessenger: registrar.messenger)
    windowChannel = channel
    registrar.addMethodCallDelegate(DesktopWindowPlugin(), channel: channel)
  }

  /// The window was closed while the tray is there: the app keeps running
  /// in the tray or quits as the person's setting says. Without an answer
  /// the window hides, so a close never ends a call by accident.
  static func closeRequested(_ window: NSWindow) {
    guard let channel = windowChannel else {
      window.orderOut(nil)
      return
    }
    channel.invokeMethod("onClose", arguments: nil) { answer in
      if answer is FlutterError || (answer as? NSObject) == FlutterMethodNotImplemented {
        window.orderOut(nil)
      }
    }
  }

  private var right = true

  /// The small incoming-call window at the lower corner on the strip's side,
  /// over other programs, without taking the keyboard.
  private func popup(width: CGFloat, height: CGFloat) {
    guard let w = Self.window, let screen = w.screen ?? NSScreen.main else { return }
    if saved == nil { saved = (w.styleMask, w.level, w.collectionBehavior) }
    if w.isMiniaturized { w.deminiaturize(nil) }
    w.styleMask = [.borderless]
    w.contentMinSize = NSSize(width: 1, height: 1)
    w.level = .floating
    w.collectionBehavior = [.canJoinAllSpaces, .fullScreenAuxiliary, .stationary]
    let area = screen.visibleFrame
    let x = right ? area.maxX - width - 8 : area.minX + 8
    w.setFrame(NSRect(x: x, y: area.minY + 8, width: width, height: height), display: true)
    w.orderFrontRegardless()
  }

  private func dock(right: Bool, width: CGFloat, focus: Bool) {
    guard let w = Self.window, let screen = w.screen ?? NSScreen.main else { return }
    self.right = right
    if saved == nil {
      saved = (w.styleMask, w.level, w.collectionBehavior)
      w.styleMask = [.borderless, .resizable]
      w.contentMinSize = NSSize(width: 1, height: 1)
      w.level = .floating
      w.collectionBehavior = [.canJoinAllSpaces, .fullScreenAuxiliary, .stationary]
      w.hasShadow = false
    }
    let area = screen.visibleFrame
    let x = right ? area.maxX - width : area.minX
    w.setFrame(NSRect(x: x, y: area.minY, width: width, height: area.height), display: true)
    // In the tray it stays there: ordering it to the front would show it.
    // Minimised, as after a start at sign-in, isVisible is false too.
    if !w.isVisible && !w.isMiniaturized { return }
    if focus {
      NSApp.activate(ignoringOtherApps: true)
      w.makeKeyAndOrderFront(nil)
    } else {
      w.orderFrontRegardless()
    }
  }

  private func undock() {
    guard let w = Self.window, let s = saved else { return }
    w.styleMask = s.style
    w.titlebarAppearsTransparent = true
    w.titleVisibility = .hidden
    w.level = s.level
    w.collectionBehavior = s.behavior
    w.hasShadow = true
    w.contentMinSize = Self.minimum
    saved = nil
  }

  /// The smallest the window may be made while it is a window.
  static let minimum = NSSize(width: 416, height: 560)

  /// macOS counts from the bottom of the menu bar screen; the app's frames
  /// are [left, top, right, bottom] from its top.
  private static var top: CGFloat { NSScreen.screens.first?.frame.maxY ?? 0 }

  private static func rect(_ r: NSRect) -> [Double] {
    [Double(r.minX), Double(top - r.maxY), Double(r.maxX), Double(top - r.minY)]
  }

  private static func screens() -> [[String: Any]] {
    NSScreen.screens.enumerated().map { i, s in
      ["bounds": rect(s.frame), "work": rect(s.visibleFrame), "scale": 1.0, "primary": i == 0]
    }
  }

  func handle(_ call: FlutterMethodCall, result: @escaping FlutterResult) {
    switch call.method {
    case "capabilities":
      result(["mode": "floating"])
    case "dock":
      let args = call.arguments as? [String: Any] ?? [:]
      let width = CGFloat((args["width"] as? NSNumber)?.doubleValue ?? 76)
      dock(right: (args["edge"] as? String) != "left", width: width, focus: (args["focus"] as? Bool) ?? false)
      result(nil)
    case "state":
      // What the system made of the window, for the tests.
      guard let w = Self.window else { result(nil); return }
      result([
        "borderless": !w.styleMask.contains(.titled),
        "floating": w.level == .floating,
        "allSpaces": w.collectionBehavior.contains(.canJoinAllSpaces),
        "frame": [w.frame.origin.x, w.frame.origin.y, w.frame.size.width, w.frame.size.height],
      ])
    case "undock":
      undock()
      result(nil)
    case "screens":
      result(Self.screens())
    case "pointer":
      let p = NSEvent.mouseLocation
      result([Double(p.x), Double(Self.top - p.y)])
    case "frame":
      guard let w = Self.window else { result(nil); return }
      result(Self.rect(w.frame))
    case "setFrame":
      guard let w = Self.window else { result(nil); return }
      let args = call.arguments as? [String: Any] ?? [:]
      func v(_ k: String) -> CGFloat { CGFloat((args[k] as? NSNumber)?.doubleValue ?? 0) }
      let l = v("left"), t = v("top"), r = v("right"), b = v("bottom")
      w.setFrame(NSRect(x: l, y: Self.top - b, width: r - l, height: b - t), display: true)
      result(nil)
    case "popup":
      let args = call.arguments as? [String: Any] ?? [:]
      popup(width: CGFloat((args["width"] as? NSNumber)?.doubleValue ?? 360),
            height: CGFloat((args["height"] as? NSNumber)?.doubleValue ?? 104))
      result(nil)
    case "visible":
      let w = Self.window
      result(w != nil && w!.isVisible && !w!.isMiniaturized)
    case "show":
      if let w = Self.window {
        if w.isMiniaturized { w.deminiaturize(nil) }
        NSApp.activate(ignoringOtherApps: true)
        w.makeKeyAndOrderFront(nil)
      }
      result(nil)
    case "hide":
      Self.window?.orderOut(nil)
      result(nil)
    case "closeToTray":
      Self.closeToTray = (call.arguments as? Bool) ?? false
      result(nil)
    case "keepAwake":
      let on = (call.arguments as? Bool) ?? false
      if on, awake == 0 {
        IOPMAssertionCreateWithName(kIOPMAssertionTypePreventUserIdleSystemSleep as CFString,
                                    IOPMAssertionLevel(kIOPMAssertionLevelOn), "A NeoPBX call" as CFString, &awake)
      } else if !on, awake != 0 {
        IOPMAssertionRelease(awake)
        awake = 0
      }
      result(nil)
    case "badge":
      let label = (call.arguments as? [String: Any])?["label"] as? String ?? ""
      NSApp.dockTile.badgeLabel = label.isEmpty ? nil : label
      result(nil)
    case "quit":
      Self.closeToTray = false
      result(nil)
      DispatchQueue.main.async { NSApp.terminate(nil) }
    case "startDrag":
      if let w = Self.window, saved == nil {
        let current = NSApp.currentEvent
        let event = (current?.type == .leftMouseDown || current?.type == .leftMouseDragged)
          ? current
          : Self.lastMouseDownEvent
        if let event {
          w.performDrag(with: event)
        }
      }
      result(nil)
    case "startResize":
      result(nil)
    case "minimize":
      Self.window?.miniaturize(nil)
      result(nil)
    case "toggleMaximize":
      Self.window?.performZoom(nil)
      result(nil)
    case "closeWindow":
      Self.window?.performClose(nil)
      result(nil)
    case "isMaximized":
      result(Self.window?.isZoomed ?? false)
    default:
      result(FlutterMethodNotImplemented)
    }
  }
}

/// `org.neopbx.app/desktop_links` (lib/core/platform/desktop_links.dart):
/// the links of the start ("start") and later ones ("onLinks"), and making
/// NeoPBX the handler of its schemes ("setDefaultHandler").
final class DesktopLinksPlugin: NSObject, FlutterPlugin {
  private static var channel: FlutterMethodChannel?
  /// Links that came before Dart asked for the start's.
  private static var pending: [String] = []
  private static var dartListens = false

  static func register(with registrar: FlutterPluginRegistrar) {
    let channel = FlutterMethodChannel(name: "org.neopbx.app/desktop_links", binaryMessenger: registrar.messenger)
    registrar.addMethodCallDelegate(DesktopLinksPlugin(), channel: channel)
    Self.channel = channel
  }

  static func deliver(_ links: [String]) {
    let clean = links.filter { !$0.isEmpty }
    if clean.isEmpty { return }
    guard let channel = channel, dartListens else {
      pending.append(contentsOf: clean)
      return
    }
    channel.invokeMethod("onLinks", arguments: clean)
  }

  func handle(_ call: FlutterMethodCall, result: @escaping FlutterResult) {
    switch call.method {
    case "start":
      let links = Self.pending
      Self.pending = []
      Self.dartListens = true
      // --server=https://... : the phone system to set up on the first start.
      let server = CommandLine.arguments.first { $0.hasPrefix("--server=") }.map { String($0.dropFirst(9)) } ?? ""
      // Started by a print alone: the fax window shows it, the app goes to the tray (#2023)
      let byPrint = !links.isEmpty && links.allSatisfy { $0.lowercased().hasPrefix("neopbx-fax:") }
      result(["links": links, "hidden": CommandLine.arguments.contains("--hidden") || byPrint, "server": server])
    case "setDefaultHandler":
      guard let map = call.arguments as? [String: Any], let schemes = map["schemes"] as? [String],
        let id = Bundle.main.bundleIdentifier
      else {
        result(FlutterError(code: "bad_args", message: "schemes", details: nil))
        return
      }
      for scheme in schemes {
        LSSetDefaultHandlerForURLScheme(scheme as CFString, id as CFString)
      }
      // Schemes this app gives back: when it is their handler, the first
      // other program that takes them becomes it.
      for scheme in map["release"] as? [String] ?? [] {
        let current = LSCopyDefaultHandlerForURLScheme(scheme as CFString)?.takeRetainedValue() as String?
        guard current?.lowercased() == id.lowercased() else { continue }
        let all = LSCopyAllHandlersForURLScheme(scheme as CFString)?.takeRetainedValue() as? [String] ?? []
        if let other = all.first(where: { $0.lowercased() != id.lowercased() }) {
          LSSetDefaultHandlerForURLScheme(scheme as CFString, other as CFString)
        }
      }
      result(nil)
    default:
      result(FlutterMethodNotImplemented)
    }
  }
}

/// `org.neopbx.app/install_key` (lib/core/platform/install_key.dart): one
/// P-256 key per install and phone system that never leaves the system. In
/// the Secure Enclave when the app is signed with a team (the data protection
/// keychain needs one); an unsigned build (P60) keeps it in the login
/// keychain, not extractable.
final class InstallKeyPlugin: NSObject, FlutterPlugin {
  static func register(with registrar: FlutterPluginRegistrar) {
    let channel = FlutterMethodChannel(name: "org.neopbx.app/install_key", binaryMessenger: registrar.messenger)
    registrar.addMethodCallDelegate(InstallKeyPlugin(), channel: channel)
  }

  private static let idPattern = try! NSRegularExpression(pattern: "^[A-Za-z0-9._-]{1,128}$")

  private func tag(_ keyId: String) -> Data {
    Data("org.neopbx.app.install.\(keyId)".utf8)
  }

  private func validId(_ args: Any?) -> String? {
    guard let map = args as? [String: Any], let id = map["keyId"] as? String else { return nil }
    let range = NSRange(id.startIndex..., in: id)
    return InstallKeyPlugin.idPattern.firstMatch(in: id, range: range) == nil ? nil : id
  }

  private func findKey(_ keyId: String) -> (SecKey, Bool)? {
    for enclave in [true, false] {
      var query: [String: Any] = [
        kSecClass as String: kSecClassKey,
        kSecAttrApplicationTag as String: tag(keyId),
        kSecAttrKeyType as String: kSecAttrKeyTypeECSECPrimeRandom,
        kSecReturnRef as String: true,
      ]
      if enclave { query[kSecUseDataProtectionKeychain as String] = true }
      var item: CFTypeRef?
      if SecItemCopyMatching(query as CFDictionary, &item) == errSecSuccess, let found = item {
        return ((found as! SecKey), enclave)
      }
    }
    return nil
  }

  private func createKey(_ keyId: String) -> (SecKey, Bool)? {
    if let access = SecAccessControlCreateWithFlags(
      nil, kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly, .privateKeyUsage, nil)
    {
      let enclave: [String: Any] = [
        kSecAttrKeyType as String: kSecAttrKeyTypeECSECPrimeRandom,
        kSecAttrKeySizeInBits as String: 256,
        kSecAttrTokenID as String: kSecAttrTokenIDSecureEnclave,
        kSecUseDataProtectionKeychain as String: true,
        kSecPrivateKeyAttrs as String: [
          kSecAttrIsPermanent as String: true,
          kSecAttrApplicationTag as String: tag(keyId),
          kSecAttrAccessControl as String: access,
        ],
      ]
      if let key = SecKeyCreateRandomKey(enclave as CFDictionary, nil) { return (key, true) }
    }
    let login: [String: Any] = [
      kSecAttrKeyType as String: kSecAttrKeyTypeECSECPrimeRandom,
      kSecAttrKeySizeInBits as String: 256,
      kSecPrivateKeyAttrs as String: [
        kSecAttrIsPermanent as String: true,
        kSecAttrApplicationTag as String: tag(keyId),
        kSecAttrIsExtractable as String: false,
        kSecAttrLabel as String: "NeoPBX install key",
      ],
    ]
    if let key = SecKeyCreateRandomKey(login as CFDictionary, nil) { return (key, false) }
    return nil
  }

  func handle(_ call: FlutterMethodCall, result: @escaping FlutterResult) {
    switch call.method {
    case "installName":
      let name = Host.current().localizedName ?? ""
      result(name.isEmpty ? "NeoPBX" : "NeoPBX on \(name)")
      return
    case "lockDirectory":
      let fm = FileManager.default
      guard
        let base = try? fm.url(for: .applicationSupportDirectory, in: .userDomainMask, appropriateFor: nil, create: true)
      else {
        result(nil)
        return
      }
      let dir = base.appendingPathComponent("org.neopbx.app/locks", isDirectory: true)
      do {
        try fm.createDirectory(at: dir, withIntermediateDirectories: true)
        result(dir.path)
      } catch {
        result(nil)
      }
      return
    default:
      break
    }
    guard let keyId = validId(call.arguments) else {
      result(FlutterError(code: "bad_args", message: "keyId", details: nil))
      return
    }
    switch call.method {
    case "ensureKey":
      guard let found = findKey(keyId) ?? createKey(keyId),
        let pub = SecKeyCopyPublicKey(found.0),
        let raw = SecKeyCopyExternalRepresentation(pub, nil) as Data?,
        raw.count == 65, raw.first == 0x04
      else {
        result(FlutterError(code: "key_error", message: "macOS could not make the install key", details: nil))
        return
      }
      result([
        "x": FlutterStandardTypedData(bytes: raw.subdata(in: 1..<33)),
        "y": FlutterStandardTypedData(bytes: raw.subdata(in: 33..<65)),
        "hardwareBacked": found.1,
      ])
    case "sign":
      guard let map = call.arguments as? [String: Any], let message = map["message"] as? FlutterStandardTypedData
      else {
        result(FlutterError(code: "bad_args", message: "message", details: nil))
        return
      }
      guard let key = findKey(keyId)?.0 else {
        result(FlutterError(code: "key_not_found", message: "install key missing", details: nil))
        return
      }
      var error: Unmanaged<CFError>?
      guard
        let der = SecKeyCreateSignature(
          key, .ecdsaSignatureMessageX962SHA256, message.data as CFData, &error) as Data?
      else {
        result(FlutterError(code: "sign_failed", message: "macOS could not sign", details: nil))
        return
      }
      result(FlutterStandardTypedData(bytes: der))
    case "deleteKey":
      for enclave in [true, false] {
        var query: [String: Any] = [
          kSecClass as String: kSecClassKey,
          kSecAttrApplicationTag as String: tag(keyId),
        ]
        if enclave { query[kSecUseDataProtectionKeychain as String] = true }
        SecItemDelete(query as CFDictionary)
      }
      result(nil)
    case "hasKey":
      result(findKey(keyId) != nil)
    default:
      result(FlutterMethodNotImplemented)
    }
  }
}

/// `org.neopbx.app/permissions` (lib/core/platform/desktop_permissions.dart):
/// the microphone and notifications, as macOS asks for them.
final class AppPermissionsPlugin: NSObject, FlutterPlugin {
  static func register(with registrar: FlutterPluginRegistrar) {
    let channel = FlutterMethodChannel(name: "org.neopbx.app/permissions", binaryMessenger: registrar.messenger)
    registrar.addMethodCallDelegate(AppPermissionsPlugin(), channel: channel)
  }

  private func micState() -> String {
    switch AVCaptureDevice.authorizationStatus(for: .audio) {
    case .authorized: return "granted"
    case .denied, .restricted: return "denied"
    default: return "notDetermined"
    }
  }

  private func notificationState(_ done: @escaping (String) -> Void) {
    UNUserNotificationCenter.current().getNotificationSettings { settings in
      let state: String
      switch settings.authorizationStatus {
      case .authorized, .provisional: state = "granted"
      case .denied: state = "denied"
      default: state = "notDetermined"
      }
      DispatchQueue.main.async { done(state) }
    }
  }

  func handle(_ call: FlutterMethodCall, result: @escaping FlutterResult) {
    switch call.method {
    case "microphoneStatus":
      result(micState())
    case "requestMicrophone":
      if AVCaptureDevice.authorizationStatus(for: .audio) != .notDetermined {
        result(micState())
        return
      }
      AVCaptureDevice.requestAccess(for: .audio) { _ in
        DispatchQueue.main.async { result(self.micState()) }
      }
    case "notificationsStatus":
      notificationState { result($0) }
    case "requestNotifications":
      UNUserNotificationCenter.current().requestAuthorization(options: [.alert, .sound, .badge]) { _, _ in
        self.notificationState { result($0) }
      }
    case "bluetoothStatus", "requestBluetooth":
      result("granted")
    case "openAppSettings":
      let url = URL(string: "x-apple.systempreferences:com.apple.preference.security?Privacy_Microphone")!
      result(NSWorkspace.shared.open(url))
    case "callsHeldByDoNotDisturb", "openDoNotDisturbSettings":
      result(false)
    default:
      result(FlutterMethodNotImplemented)
    }
  }
}

/// `org.neopbx.app/desktop_sound` (lib/features/desktop/desktop_tone_player.dart,
/// ChannelSoundPlayer): the ring tones and the test tone through an AVPlayer
/// on the output picked in Settings (#1502), the outputs by name and UID.
/// AVPlayer is what just_audio plays through: it asks macOS for nothing. An
/// AVAudioEngine or AVAudioPlayer opens the device's input side as well on a
/// device that has one (a headset), and macOS asks for the microphone. A chosen
/// output that is not there, or goes during a ring, rings on the system's
/// default output, and the app is told ("fellBack"): a call never rings
/// silently.
final class DesktopSoundPlugin: NSObject, FlutterPlugin {
  private var channel: FlutterMethodChannel?
  private var player: AVPlayer?
  private var ended: NSObjectProtocol?
  private var playing: (path: String, loop: Bool, uid: String?)?
  private var watch: Timer?
  /// A call recording or a voicemail, from memory (desktop_audio_channel.dart), beside the ring
  private var memory: AVAudioPlayer?

  static func register(with registrar: FlutterPluginRegistrar) {
    let plugin = DesktopSoundPlugin()
    let channel = FlutterMethodChannel(name: "org.neopbx.app/desktop_sound", binaryMessenger: registrar.messenger)
    plugin.channel = channel
    registrar.addMethodCallDelegate(plugin, channel: channel)
  }

  func handle(_ call: FlutterMethodCall, result: @escaping FlutterResult) {
    switch call.method {
    case "play":
      guard let args = call.arguments as? [String: Any], let path = args["path"] as? String else {
        result(FlutterError(code: "bad_arguments", message: nil, details: nil))
        return
      }
      do {
        let microphone = (args["microphone"] as? Bool) == true
        let fallback = try play(path: path, loop: (args["loop"] as? Bool) == true, uid: args["device"] as? String,
                                microphone: microphone)
        result(["fallback": fallback])
      } catch {
        result(FlutterError(code: "play_failed", message: "\(error)", details: (error as NSError).code))
      }
    case "stop":
      stop()
      result(nil)
    case "playPcm":
      guard let args = call.arguments as? [String: Any], let pcm = args["pcm"] as? FlutterStandardTypedData,
            let rate = args["rate"] as? Int, let channels = args["channels"] as? Int
      else {
        result(FlutterError(code: "bad_arguments", message: nil, details: nil))
        return
      }
      memory?.stop()
      memory = nil
      guard !pcm.data.isEmpty else {
        result(nil)
        return
      }
      do {
        let player = try AVAudioPlayer(data: Self.wav(pcm.data, rate: rate, channels: channels))
        guard player.play() else { throw NSError(domain: "org.neopbx.app.desktop_sound", code: -4) }
        memory = player
        result(nil)
      } catch {
        result(FlutterError(code: "play_failed", message: "\(error)", details: (error as NSError).code))
      }
    case "stopPcm":
      memory?.stop()
      memory = nil
      result(nil)
    case "devices":
      result(Self.devices().map { ["id": $0.uid, "name": $0.name, "input": Self.hasInput($0.id)] })
    default:
      result(FlutterMethodNotImplemented)
    }
  }

  /// 16-bit samples as a WAV file in memory, which AVAudioPlayer reads.
  private static func wav(_ pcm: Data, rate: Int, channels: Int) -> Data {
    var out = Data()
    func text(_ s: String) { out.append(contentsOf: s.utf8) }
    func number<T: FixedWidthInteger>(_ n: T) { withUnsafeBytes(of: n.littleEndian) { out.append(contentsOf: $0) } }
    text("RIFF")
    number(UInt32(36 + pcm.count))
    text("WAVEfmt ")
    number(UInt32(16))
    number(UInt16(1))
    number(UInt16(channels))
    number(UInt32(rate))
    number(UInt32(rate * channels * 2))
    number(UInt16(channels * 2))
    number(UInt16(16))
    text("data")
    number(UInt32(pcm.count))
    out.append(pcm)
    return out
  }

  /// Plays [path] on the output with [uid] (nil: the default); true when it
  /// plays on the default because that output is not there. Without the
  /// microphone permission an output that also has an input side (a
  /// headset) is not used: macOS checks the microphone when an app first
  /// plays there, and a ring never makes it ask (P160).
  private func play(path: String, loop: Bool, uid: String?, microphone: Bool = true) throws -> Bool {
    stop()
    let found = uid.flatMap { Self.device(uid: $0) }.flatMap { Self.alive($0) ? $0 : nil }
    // Held for the microphone permission: the default rings, and the output counts as there (not "fallback")
    let held = found.map { !microphone && Self.hasInput($0) } ?? false
    let there = found != nil && !held
    let fallback = uid != nil && found == nil
    let url = URL(fileURLWithPath: path)
    // A file that is not there says so now; one that cannot play fails the item, which the watch below sees
    guard FileManager.default.isReadableFile(atPath: path) else {
      throw NSError(domain: "org.neopbx.app.desktop_sound", code: -3)
    }
    // One player and one item. A ring's rounds lie back to back in the item: going back to the start at the
    // end of each one is silent for a third of a second, and longer while an output goes away (#2702)
    let item = (loop ? Self.rounds(of: url) : nil) ?? AVPlayerItem(url: url)
    let player = AVPlayer(playerItem: item)
    // On the chosen output by its UID, only when one is chosen: just_audio never sets it
    if there { player.audioOutputDeviceUniqueID = uid }
    if loop {
      // Not paused at the end, so the watch never takes the moment between two rounds for a stop
      player.actionAtItemEnd = .none
      ended = NotificationCenter.default.addObserver(forName: .AVPlayerItemDidPlayToEndTime, object: item, queue: .main) { [weak player] _ in
        player?.seek(to: .zero)
        player?.play()
      }
    }
    player.play()
    self.player = player
    playing = (path, loop, there ? uid : nil)
    // The chosen output unplugged, or a ring that stopped though it loops: looked at every second while it
    // rings, as the Windows runner does; it goes on, on the default, and the app hears so
    watch = Timer.scheduledTimer(withTimeInterval: 1, repeats: true) { [weak self] _ in
      guard let self = self, let now = self.playing, let player = self.player else { return }
      let gone = now.uid.map { uid in Self.device(uid: uid).map { !Self.alive($0) } ?? true } ?? false
      let failed = player.error != nil || player.currentItem?.error != nil || player.currentItem?.status == .failed
      if !gone && !failed && (Self.plays(player) || !now.loop) { return }
      if (try? self.play(path: now.path, loop: now.loop, uid: nil)) != nil {
        if now.uid != nil { self.channel?.invokeMethod("fellBack", arguments: nil) }
      } else {
        self.stop()
        self.channel?.invokeMethod("failed", arguments: -1)
      }
    }
    return fallback
  }

  /// The sound of [url] over and over without a pause, for ten minutes; the
  /// player starts again at its end. nil when the file has no sound to
  /// repeat: it then plays as it is.
  private static func rounds(of url: URL) -> AVPlayerItem? {
    let asset = AVURLAsset(url: url, options: [AVURLAssetPreferPreciseDurationAndTimingKey: true])
    let sound = AVMutableComposition()
    guard let track = asset.tracks(withMediaType: .audio).first, track.timeRange.duration.seconds > 0.05,
          let rounds = sound.addMutableTrack(withMediaType: .audio, preferredTrackID: kCMPersistentTrackID_Invalid)
    else { return nil }
    for _ in 0..<Int((600 / track.timeRange.duration.seconds).rounded(.up)) {
      do { try rounds.insertTimeRange(track.timeRange, of: track, at: rounds.timeRange.end) } catch { return nil }
    }
    return AVPlayerItem(asset: sound)
  }

  /// Whether a ring still plays: not stopped and not failed (waiting for its
  /// sound counts as playing).
  private static func plays(_ player: AVPlayer) -> Bool {
    player.timeControlStatus != .paused
  }

  /// Whether [device] also takes sound in (a headset's microphone).
  private static func hasInput(_ device: AudioDeviceID) -> Bool {
    var streams = address(kAudioDevicePropertyStreams, kAudioObjectPropertyScopeInput)
    var size: UInt32 = 0
    return AudioObjectGetPropertyDataSize(device, &streams, 0, nil, &size) == noErr && size > 0
  }

  /// Whether [device] still works (CoreAudio keeps a gone device's object a moment).
  private static func alive(_ device: AudioDeviceID) -> Bool {
    var property = Self.address(kAudioDevicePropertyDeviceIsAlive)
    var alive: UInt32 = 0
    var size = UInt32(MemoryLayout<UInt32>.size)
    return AudioObjectGetPropertyData(device, &property, 0, nil, &size, &alive) == noErr && alive != 0
  }

  private func stop() {
    watch?.invalidate()
    watch = nil
    playing = nil
    if let ended = ended { NotificationCenter.default.removeObserver(ended) }
    ended = nil
    player?.pause()
    player?.replaceCurrentItem(with: nil)
    player = nil
  }

  private static func address(_ selector: AudioObjectPropertySelector,
                              _ scope: AudioObjectPropertyScope = kAudioObjectPropertyScopeGlobal) -> AudioObjectPropertyAddress {
    AudioObjectPropertyAddress(mSelector: selector, mScope: scope, mElement: kAudioObjectPropertyElementMain)
  }

  /// The output device with [uid], if it is there.
  /// The output device with [uid], looked up by its UID alone: going
  /// through every device's properties at a ring made macOS check the
  /// microphone on devices with an input side.
  private static func device(uid: String) -> AudioDeviceID? {
    var property = address(kAudioHardwarePropertyTranslateUIDToDevice)
    var cfUID = uid as CFString
    var id = AudioDeviceID(0)
    var size = UInt32(MemoryLayout<AudioDeviceID>.size)
    let status = withUnsafeMutablePointer(to: &cfUID) { qualifier in
      AudioObjectGetPropertyData(AudioObjectID(kAudioObjectSystemObject), &property,
                                 UInt32(MemoryLayout<CFString>.size), qualifier, &size, &id)
    }
    guard status == noErr, id != kAudioObjectUnknown else { return nil }
    var streams = address(kAudioDevicePropertyStreams, kAudioObjectPropertyScopeOutput)
    var streamsSize: UInt32 = 0
    guard AudioObjectGetPropertyDataSize(id, &streams, 0, nil, &streamsSize) == noErr, streamsSize > 0 else { return nil }
    return id
  }

  /// The outputs a sound can play on: devices with output channels, by UID and name.
  private static func devices() -> [(id: AudioDeviceID, uid: String, name: String)] {
    var list = address(kAudioHardwarePropertyDevices)
    var size: UInt32 = 0
    guard AudioObjectGetPropertyDataSize(AudioObjectID(kAudioObjectSystemObject), &list, 0, nil, &size) == noErr else { return [] }
    var ids = [AudioDeviceID](repeating: 0, count: Int(size) / MemoryLayout<AudioDeviceID>.size)
    guard AudioObjectGetPropertyData(AudioObjectID(kAudioObjectSystemObject), &list, 0, nil, &size, &ids) == noErr else { return [] }
    return ids.compactMap { id in
      var streams = address(kAudioDevicePropertyStreams, kAudioObjectPropertyScopeOutput)
      var streamsSize: UInt32 = 0
      guard AudioObjectGetPropertyDataSize(id, &streams, 0, nil, &streamsSize) == noErr, streamsSize > 0 else { return nil }
      guard let uid = string(id, kAudioDevicePropertyDeviceUID), let name = string(id, kAudioObjectPropertyName) else { return nil }
      return (id, uid, name)
    }
  }

  private static func string(_ id: AudioDeviceID, _ selector: AudioObjectPropertySelector) -> String? {
    var addr = address(selector)
    var value: Unmanaged<CFString>?
    var size = UInt32(MemoryLayout<Unmanaged<CFString>?>.size)
    guard AudioObjectGetPropertyData(id, &addr, 0, nil, &size, &value) == noErr, let text = value?.takeRetainedValue() else {
      return nil
    }
    return text as String
  }
}
