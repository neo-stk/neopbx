import AVFoundation
import AuthenticationServices
import Contacts
import ContactsUI
import Flutter
import ImageIO
import Network
import PhotosUI
import Security
import UIKit
import UniformTypeIdentifiers
import UserNotifications
import VisionKit
import telecom

#if NEOPBX_CARPLAY_ENABLED
import Intents
#endif

/// Shared flag read by SceneDelegate to cover app content in the app switcher
/// whenever a phone system is signed in, a sign-in step is open, or app lock is
/// enabled.
final class AppSecurityState {
  static let shared = AppSecurityState()
  // Fail closed on cold start until Flutter resolves whether any system is signed in.
  var enabled = true
}

@main
@objc class AppDelegate: FlutterAppDelegate, FlutterImplicitEngineDelegate {
  override func application(
    _ application: UIApplication,
    didFinishLaunchingWithOptions launchOptions: [UIApplication.LaunchOptionsKey: Any]?
  ) -> Bool {
    // Before the launch ends: iOS hands over what the person did in a notification
    // only to a delegate that is there by then
    UNUserNotificationCenter.current().delegate = NotificationResponses.shared
    TelecomRuntime.shared.configureBackgroundEngine { registry in
      Self.registerPlugins(with: registry)
    }
    #if NEOPBX_CARPLAY_ENABLED
    // The CarPlay scene and Siri's "Call ... with NeoPBX" (packages/car).
    NeoPbxCarPlayIntegration.install()
    #endif
    return super.application(application, didFinishLaunchingWithOptions: launchOptions)
  }

  #if NEOPBX_CARPLAY_ENABLED
  override func application(_ application: UIApplication, handlerFor intent: INIntent) -> Any? {
    return NeoPbxCarPlayIntegration.handler(for: intent) ?? super.application(application, handlerFor: intent)
  }

  override func application(
    _ application: UIApplication,
    continue userActivity: NSUserActivity,
    restorationHandler: @escaping ([UIUserActivityRestoring]?) -> Void
  ) -> Bool {
    if NeoPbxCarPlayIntegration.handleUserActivity(userActivity) {
      return true
    }
    return super.application(application, continue: userActivity, restorationHandler: restorationHandler)
  }
  #endif

  func didInitializeImplicitFlutterEngine(_ engineBridge: FlutterImplicitEngineBridge) {
    Self.registerPlugins(with: engineBridge.pluginRegistry)
  }

  private static func registerPlugins(with registry: FlutterPluginRegistry) {
    GeneratedPluginRegistrant.register(with: registry)
    // The app's own platform channels (docs/mobile.md, "How to add a platform channel").
    if let registrar = registry.registrar(forPlugin: "BrowserSignIn") {
      BrowserSignIn.register(with: registrar)
    }
    if let registrar = registry.registrar(forPlugin: "AppPermissionsPlugin") {
      AppPermissionsPlugin.register(with: registrar)
    }
    if let registrar = registry.registrar(forPlugin: "AppSecurityPlugin") {
      AppSecurityPlugin.register(with: registrar)
    }
    if let registrar = registry.registrar(forPlugin: "DiagnosticsPlugin") {
      DiagnosticsPlugin.register(with: registrar)
    }
    if let registrar = registry.registrar(forPlugin: "DeviceContacts") {
      DeviceContactsPlugin.register(with: registrar)
    }
    if let registrar = registry.registrar(forPlugin: "RecordingAudio") {
      RecordingAudioPlugin.register(with: registrar)
    }
    if let registrar = registry.registrar(forPlugin: "VoicemailAudio") {
      RecordingAudioPlugin.register(with: registrar, channel: "org.neopbx.app/voicemail_audio", ownsSession: false)
    }
    if let registrar = registry.registrar(forPlugin: "ChatPlatform") {
      ChatPlatformPlugin.register(with: registrar)
    }
    if let registrar = registry.registrar(forPlugin: "ChatNotifications") {
      ChatNotificationsPlugin.register(with: registrar)
    }
    if let registrar = registry.registrar(forPlugin: "InstallKey") {
      InstallKeyPlugin.register(with: registrar)
    }
    if let registrar = registry.registrar(forPlugin: "PasskeySignIn") {
      PasskeySignInPlugin.register(with: registrar)
    }
    if let registrar = registry.registrar(forPlugin: "Enrolment") {
      EnrolmentPlugin.register(with: registrar)
    }
    if let registrar = registry.registrar(forPlugin: "PhonePlatform") {
      PhonePlatformPlugin.register(with: registrar)
    }
    if let registrar = registry.registrar(forPlugin: "DialClipboard") {
      DialClipboardPlugin.register(with: registrar)
    }
    if let registrar = registry.registrar(forPlugin: "FaxScanner") {
      FaxScannerPlugin.register(with: registrar)
    }
  }
}

/// The channel org.neopbx.app/browser_sign_in: opens an identity provider's
/// sign-in in ASWebAuthenticationSession and answers the address the page
/// sent the browser back to, or nil when the person closed it.
class BrowserSignIn: NSObject, FlutterPlugin, ASWebAuthenticationPresentationContextProviding {
  private var session: ASWebAuthenticationSession?

  static func register(with registrar: FlutterPluginRegistrar) {
    let channel = FlutterMethodChannel(name: "org.neopbx.app/browser_sign_in", binaryMessenger: registrar.messenger())
    registrar.addMethodCallDelegate(BrowserSignIn(), channel: channel)
  }

  func handle(_ call: FlutterMethodCall, result: @escaping FlutterResult) {
    guard call.method == "authenticate",
          let args = call.arguments as? [String: Any],
          let urlString = args["url"] as? String,
          let url = URL(string: urlString),
          let scheme = args["callbackScheme"] as? String
    else {
      result(FlutterMethodNotImplemented)
      return
    }
    session?.cancel()
    var authSession: ASWebAuthenticationSession?
    authSession = ASWebAuthenticationSession(url: url, callbackURLScheme: scheme) { [weak self] callback, error in
      DispatchQueue.main.async {
        if self?.session === authSession {
          self?.session = nil
        }
        if let callback = callback {
          result(callback.absoluteString)
        } else if let error = error as? ASWebAuthenticationSessionError, error.code == .canceledLogin {
          result(nil)
        } else {
          result(FlutterError(code: "browser_failed", message: error?.localizedDescription, details: nil))
        }
      }
    }
    // No shared cookies with Safari: each sign-in starts clean.
    authSession?.prefersEphemeralWebBrowserSession = true
    authSession?.presentationContextProvider = self
    self.session = authSession
    if authSession?.start() != true {
      self.session = nil
      result(FlutterError(code: "browser_failed", message: "Could not open the sign-in browser.", details: nil))
    }
  }

  func presentationAnchor(for session: ASWebAuthenticationSession) -> ASPresentationAnchor {
    let scenes = UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }
    return scenes.flatMap { $0.windows }.first { $0.isKeyWindow } ?? ASPresentationAnchor()
  }
}

/// The channel org.neopbx.app/contacts: reads the phone's own address book
/// with permission (never uploaded) and opens the system new-contact sheet.
class DeviceContactsPlugin: NSObject, FlutterPlugin, CNContactViewControllerDelegate, UIAdaptivePresentationControllerDelegate {
  private let store = CNContactStore()
  private var pendingAddResult: FlutterResult?

  static func register(with registrar: FlutterPluginRegistrar) {
    let channel = FlutterMethodChannel(name: "org.neopbx.app/contacts", binaryMessenger: registrar.messenger())
    registrar.addMethodCallDelegate(DeviceContactsPlugin(), channel: channel)
  }

  func handle(_ call: FlutterMethodCall, result: @escaping FlutterResult) {
    switch call.method {
    case "permissionStatus":
      result(statusString(CNContactStore.authorizationStatus(for: .contacts)))
    case "requestPermission":
      store.requestAccess(for: .contacts) { granted, _ in
        DispatchQueue.main.async {
          if granted {
            result("granted")
          } else {
            result(self.statusString(CNContactStore.authorizationStatus(for: .contacts)))
          }
        }
      }
    case "readAll":
      readAll(result: result)
    case "addContact":
      guard let args = call.arguments as? [String: Any],
            let number = (args["number"] as? String)?.trimmingCharacters(in: .whitespacesAndNewlines),
            !number.isEmpty
      else {
        result(FlutterError(code: "bad_arguments", message: "number is needed", details: nil))
        return
      }
      let name = (args["name"] as? String)?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
      addContact(name: name, number: number, result: result)
    default:
      result(FlutterMethodNotImplemented)
    }
  }

  private func statusString(_ status: CNAuthorizationStatus) -> String {
    switch status {
    case .authorized:
      return "granted"
    case .notDetermined:
      return "unknown"
    case .denied, .restricted:
      return "permanently_denied"
    @unknown default:
      // CNAuthorizationStatus.limited (rawValue 4 on iOS 18+) grants read
      // access to the contacts the person selected; anything else fails closed.
      return status.rawValue == 4 ? "granted" : "denied"
    }
  }

  private func readAll(result: @escaping FlutterResult) {
    let status = CNContactStore.authorizationStatus(for: .contacts)
    guard statusString(status) == "granted" else {
      result([])
      return
    }
    DispatchQueue.global(qos: .userInitiated).async {
      let keys: [CNKeyDescriptor] = [
        CNContactIdentifierKey as CNKeyDescriptor,
        CNContactGivenNameKey as CNKeyDescriptor,
        CNContactFamilyNameKey as CNKeyDescriptor,
        CNContactOrganizationNameKey as CNKeyDescriptor,
        CNContactPhoneNumbersKey as CNKeyDescriptor,
        CNContactFormatter.descriptorForRequiredKeys(for: .fullName),
      ]
      let request = CNContactFetchRequest(keysToFetch: keys)
      var list: [[String: Any]] = []
      do {
        try self.store.enumerateContacts(with: request) { contact, _ in
          guard !contact.phoneNumbers.isEmpty else { return }
          let formatted = CNContactFormatter.string(from: contact, style: .fullName)?
            .trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
          let name = formatted.isEmpty ? contact.organizationName.trimmingCharacters(in: .whitespacesAndNewlines) : formatted
          guard !name.isEmpty else { return }
          let numbers: [[String: String]] = contact.phoneNumbers.compactMap { entry in
            let raw = entry.value.stringValue.trimmingCharacters(in: .whitespacesAndNewlines)
            guard !raw.isEmpty else { return nil }
            let label = entry.label.map { CNLabeledValue<NSString>.localizedString(forLabel: $0) } ?? ""
            return ["number": raw, "label": label]
          }
          if !numbers.isEmpty {
            list.append(["id": contact.identifier, "name": name, "numbers": numbers])
          }
        }
        DispatchQueue.main.async { result(list) }
      } catch {
        DispatchQueue.main.async {
          result(FlutterError(code: "read_failed", message: error.localizedDescription, details: nil))
        }
      }
    }
  }

  private func addContact(name: String, number: String, result: @escaping FlutterResult) {
    let presentSheet: () -> Void = {
      DispatchQueue.main.async {
        guard let presenter = self.topViewController() else {
          result("unavailable")
          return
        }
        let contact = CNMutableContact()
        let parts = name.split(separator: " ", maxSplits: 1).map(String.init)
        if parts.count == 2 {
          contact.givenName = parts[0]
          contact.familyName = parts[1]
        } else if parts.count == 1 {
          contact.givenName = parts[0]
        }
        contact.phoneNumbers = [
          CNLabeledValue(label: CNLabelPhoneNumberMain, value: CNPhoneNumber(stringValue: number))
        ]
        self.pendingAddResult?("cancelled")
        self.pendingAddResult = result
        let vc = CNContactViewController(forNewContact: contact)
        vc.contactStore = self.store
        vc.delegate = self
        let nav = UINavigationController(rootViewController: vc)
        nav.presentationController?.delegate = self
        presenter.present(nav, animated: true)
      }
    }
    let status = CNContactStore.authorizationStatus(for: .contacts)
    if statusString(status) == "granted" {
      presentSheet()
    } else if status == .notDetermined {
      store.requestAccess(for: .contacts) { granted, _ in
        if granted {
          presentSheet()
        } else {
          DispatchQueue.main.async { result("denied") }
        }
      }
    } else {
      result("denied")
    }
  }

  private func topViewController() -> UIViewController? {
    let scenes = UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }
    var top = scenes.flatMap { $0.windows }.first { $0.isKeyWindow }?.rootViewController
    while let presented = top?.presentedViewController {
      top = presented
    }
    return top
  }

  func contactViewController(_ viewController: CNContactViewController, didCompleteWith contact: CNContact?) {
    let callback = pendingAddResult
    pendingAddResult = nil
    viewController.dismiss(animated: true) {
      callback?(contact != nil ? "saved" : "cancelled")
    }
  }

  func presentationControllerDidDismiss(_ presentationController: UIPresentationController) {
    let callback = pendingAddResult
    pendingAddResult = nil
    callback?("cancelled")
  }
}

/// Plays WAV bytes from memory with scrubbing and speed, without a file or a
/// local socket. org.neopbx.app/recording_audio (call recordings) sets the
/// audio session and the earpiece or speaker itself;
/// org.neopbx.app/voicemail_audio (voicemail and greetings) leaves the session
/// and the route to the telecom package.
class RecordingAudioPlugin: NSObject, FlutterPlugin {
  private var player: AVAudioPlayer?
  private var useSpeaker = false
  private var rate: Float = 1
  private let ownsSession: Bool

  init(ownsSession: Bool) {
    self.ownsSession = ownsSession
  }

  static func register(with registrar: FlutterPluginRegistrar) {
    register(with: registrar, channel: "org.neopbx.app/recording_audio", ownsSession: true)
  }

  static func register(with registrar: FlutterPluginRegistrar, channel name: String, ownsSession: Bool) {
    let channel = FlutterMethodChannel(name: name, binaryMessenger: registrar.messenger())
    registrar.addMethodCallDelegate(RecordingAudioPlugin(ownsSession: ownsSession), channel: channel)
  }

  func handle(_ call: FlutterMethodCall, result: @escaping FlutterResult) {
    switch call.method {
    case "load":
      guard let args = call.arguments as? [String: Any],
            let typed = args["bytes"] as? FlutterStandardTypedData
      else {
        result(FlutterError(code: "bad_arguments", message: "audio bytes are needed", details: nil))
        return
      }
      useSpeaker = (args["speaker"] as? Bool) ?? useSpeaker
      do {
        try configureSession(speaker: useSpeaker)
        let audio = try AVAudioPlayer(data: typed.data)
        audio.enableRate = true
        audio.rate = rate
        audio.prepareToPlay()
        player?.stop()
        player = audio
        result(["durationMs": Int(audio.duration * 1000)])
      } catch {
        result(FlutterError(code: "load_failed", message: error.localizedDescription, details: nil))
      }
    case "play":
      do {
        try configureSession(speaker: useSpeaker)
        player?.play()
        result(nil)
      } catch {
        result(FlutterError(code: "play_failed", message: error.localizedDescription, details: nil))
      }
    case "pause":
      player?.pause()
      result(nil)
    case "seek":
      let ms = (call.arguments as? [String: Any])?["positionMs"] as? Int ?? 0
      player?.currentTime = max(0, TimeInterval(ms) / 1000.0)
      result(nil)
    case "setSpeed":
      let value = ((call.arguments as? [String: Any])?["speed"] as? Double) ?? 1
      rate = value > 0 ? Float(value) : 1
      player?.rate = rate
      result(nil)
    case "setRoute":
      useSpeaker = ((call.arguments as? [String: Any])?["speaker"] as? Bool) ?? false
      do {
        try configureSession(speaker: useSpeaker)
        result(nil)
      } catch {
        result(FlutterError(code: "route_failed", message: error.localizedDescription, details: nil))
      }
    case "position":
      if let p = player {
        result([
          "positionMs": Int(p.currentTime * 1000),
          "durationMs": Int(p.duration * 1000),
          "playing": p.isPlaying,
        ])
      } else {
        result(["positionMs": 0, "durationMs": 0, "playing": false])
      }
    case "stop":
      player?.stop()
      player = nil
      if ownsSession {
        try? AVAudioSession.sharedInstance().setActive(false, options: .notifyOthersOnDeactivation)
      }
      result(nil)
    default:
      result(FlutterMethodNotImplemented)
    }
  }

  private func configureSession(speaker: Bool) throws {
    guard ownsSession else { return }
    let session = AVAudioSession.sharedInstance()
    let options: AVAudioSession.CategoryOptions = speaker
      ? [.defaultToSpeaker, .allowBluetooth, .allowBluetoothA2DP]
      : [.allowBluetooth]
    try session.setCategory(.playAndRecord, mode: .voiceChat, options: options)
    try session.overrideOutputAudioPort(speaker ? .speaker : .none)
    try session.setActive(true)
  }
}

/// The channel org.neopbx.app/chat_platform: links in the system browser,
/// file and photo pickers, camera capture, open/save for received files and
/// the private cache directory for per-system chat caches.
class ChatPlatformPlugin: NSObject, FlutterPlugin, UIDocumentPickerDelegate,
  PHPickerViewControllerDelegate, UIImagePickerControllerDelegate,
  UINavigationControllerDelegate, UIDocumentInteractionControllerDelegate
{
  private var pendingResult: FlutterResult?
  private var docInteraction: UIDocumentInteractionController?

  static func register(with registrar: FlutterPluginRegistrar) {
    let channel = FlutterMethodChannel(name: "org.neopbx.app/chat_platform", binaryMessenger: registrar.messenger())
    registrar.addMethodCallDelegate(ChatPlatformPlugin(), channel: channel)
  }

  /// The chat's folder for what must not get lost. No backup takes it.
  static func persistentRoot() -> URL? {
    let support = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask).first
    guard var root = support?.appendingPathComponent("neopbx_chat", isDirectory: true) else { return nil }
    do {
      try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
      var values = URLResourceValues()
      values.isExcludedFromBackup = true
      try root.setResourceValues(values)
      return root
    } catch {
      return nil
    }
  }

  func handle(_ call: FlutterMethodCall, result: @escaping FlutterResult) {
    switch call.method {
    case "openUrl":
      guard let args = call.arguments as? [String: Any],
            let raw = args["url"] as? String,
            let url = URL(string: raw),
            let scheme = url.scheme?.lowercased(),
            scheme == "http" || scheme == "https",
            let host = url.host,
            !host.isEmpty
      else {
        result(false)
        return
      }
      UIApplication.shared.open(url, options: [:]) { ok in
        result(ok)
      }

    case "cacheDir":
      let caches = FileManager.default.urls(for: .cachesDirectory, in: .userDomainMask).first
      guard let root = caches?.appendingPathComponent("neopbx_chat", isDirectory: true) else {
        result(nil)
        return
      }
      do {
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
        result(root.path)
      } catch {
        result(FlutterError(code: "cache_dir_failed", message: error.localizedDescription, details: nil))
      }

    case "persistentDir":
      if let root = Self.persistentRoot() {
        result(root.path)
      } else {
        result(FlutterError(code: "persistent_dir_failed", message: "The folder can't be made.", details: nil))
      }

    case "pickFiles":
      guard let presenter = topViewController() else {
        result([])
        return
      }
      pendingResult?(nil)
      pendingResult = result
      let picker = UIDocumentPickerViewController(forOpeningContentTypes: [.item], asCopy: true)
      picker.allowsMultipleSelection = true
      picker.delegate = self
      presenter.present(picker, animated: true)

    case "pickPhoto":
      guard let presenter = topViewController() else {
        result(nil)
        return
      }
      pendingResult?(nil)
      pendingResult = result
      var config = PHPickerConfiguration(photoLibrary: .shared())
      config.filter = .images
      config.selectionLimit = 1
      let picker = PHPickerViewController(configuration: config)
      picker.delegate = self
      presenter.present(picker, animated: true)

    case "takePhoto":
      guard UIImagePickerController.isSourceTypeAvailable(.camera) else {
        result(FlutterError(code: "camera_unavailable", message: "Camera not available", details: nil))
        return
      }
      guard let presenter = topViewController() else {
        result(nil)
        return
      }
      pendingResult?(nil)
      pendingResult = result
      let picker = UIImagePickerController()
      picker.sourceType = .camera
      picker.delegate = self
      presenter.present(picker, animated: true)

    case "openFile":
      guard let args = call.arguments as? [String: Any],
            let path = args["path"] as? String,
            let presenter = topViewController()
      else {
        result(false)
        return
      }
      let url = URL(fileURLWithPath: path)
      let fileName = (args["fileName"] as? String) ?? url.lastPathComponent
      let mimeType = (args["mimeType"] as? String) ?? ""
      guard Self.isSafeToOpen(fileName: fileName, mimeType: mimeType, stored: url.lastPathComponent) else {
        result(false)
        return
      }
      let interaction = UIDocumentInteractionController(url: url)
      interaction.delegate = self
      docInteraction = interaction
      let opened = interaction.presentPreview(animated: true)
      if !opened {
        presentShareSheet(url: url, from: presenter)
      }
      result(true)

    case "deleteTempFile":
      if let args = call.arguments as? [String: Any],
         let path = args["path"] as? String,
         !path.isEmpty
      {
        deleteTempFile(path: path)
      }
      result(nil)

    case "clearTempFiles":
      clearTempFiles()
      result(nil)

    case "shareFile":
      // The share sheet, not a preview: apps that send the file on
      guard let args = call.arguments as? [String: Any],
            let path = args["path"] as? String,
            let presenter = topViewController()
      else {
        result(false)
        return
      }
      let url = URL(fileURLWithPath: path)
      let fileName = (args["fileName"] as? String) ?? url.lastPathComponent
      let mimeType = (args["mimeType"] as? String) ?? ""
      guard Self.isSafeToOpen(fileName: fileName, mimeType: mimeType, stored: url.lastPathComponent) else {
        result(false)
        return
      }
      presentShareSheet(url: url, from: presenter)
      result(true)

    case "saveFile":
      guard let args = call.arguments as? [String: Any],
            let path = args["path"] as? String,
            let presenter = topViewController()
      else {
        result(false)
        return
      }
      presentShareSheet(url: URL(fileURLWithPath: path), from: presenter)
      result(true)

    default:
      result(FlutterMethodNotImplemented)
    }
  }

  private func presentShareSheet(url: URL, from presenter: UIViewController) {
    let sheet = UIActivityViewController(activityItems: [url], applicationActivities: nil)
    if let popover = sheet.popoverPresentationController {
      popover.sourceView = presenter.view
      popover.sourceRect = CGRect(
        x: presenter.view.bounds.midX,
        y: presenter.view.bounds.midY,
        width: 1,
        height: 1
      )
    }
    presenter.present(sheet, animated: true)
  }

  private func topViewController() -> UIViewController? {
    let scenes = UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }
    var top = scenes.flatMap { $0.windows }.first { $0.isKeyWindow }?.rootViewController
    while let presented = top?.presentedViewController {
      top = presented
    }
    return top
  }

  private func copyToTemp(url: URL, preferredName: String? = nil) -> [String: Any]? {
    let fm = FileManager.default
    let dir = fm.temporaryDirectory.appendingPathComponent("neopbx_chat_picked", isDirectory: true)
    try? fm.createDirectory(at: dir, withIntermediateDirectories: true)
    let rawName = preferredName ?? url.lastPathComponent
    let safeName = rawName.replacingOccurrences(of: "[^A-Za-z0-9._-]", with: "_", options: .regularExpression)
    let cleanSafe = (safeName.isEmpty || safeName == "." || safeName == "..") ? "file" : safeName
    let dest = dir.appendingPathComponent("\(UUID().uuidString)_\(cleanSafe)")
    do {
      if fm.fileExists(atPath: dest.path) {
        try fm.removeItem(at: dest)
      }
      try fm.copyItem(at: url, to: dest)
      let attrs = try fm.attributesOfItem(atPath: dest.path)
      let size = (attrs[.size] as? NSNumber)?.intValue ?? 0
      let mime = UTType(filenameExtension: dest.pathExtension)?.preferredMIMEType ?? "application/octet-stream"
      return [
        "path": dest.path,
        "name": rawName,
        "mimeType": mime,
        "sizeBytes": size,
      ]
    } catch {
      return nil
    }
  }

  private func deleteTempFile(path: String) {
    let fm = FileManager.default
    let dir = fm.temporaryDirectory
      .appendingPathComponent("neopbx_chat_picked", isDirectory: true)
      .resolvingSymlinksInPath()
      .standardizedFileURL
    let target = URL(fileURLWithPath: path).resolvingSymlinksInPath().standardizedFileURL
    guard target.deletingLastPathComponent().path == dir.path else { return }
    try? fm.removeItem(at: target)
  }

  private func clearTempFiles() {
    let fm = FileManager.default
    let dir = fm.temporaryDirectory.appendingPathComponent("neopbx_chat_picked", isDirectory: true)
    try? fm.removeItem(at: dir)
  }

  private static let blockedOpenExt: Set<String> = [
    "apk", "aab", "dex", "jar", "html", "htm", "xhtml", "svg", "svgz",
    "mobileconfig", "exe", "msi", "bat", "cmd", "com", "scr", "ps1", "vbs",
    "js", "mjs", "sh", "command", "app", "pkg", "dmg",
  ]

  private static let blockedOpenMime: Set<String> = [
    "application/vnd.android.package-archive",
    "text/html",
    "application/xhtml+xml",
    "image/svg+xml",
    "application/x-apple-aspen-config",
    "text/javascript",
    "application/javascript",
    "application/x-msdownload",
    "application/x-sh",
  ]

  /// The ending of `name` in the characters a stored file's name has.
  private static func fileExtension(of name: String) -> String {
    guard let dot = name.lastIndex(of: ".") else { return "" }
    return name[name.index(after: dot)...].lowercased()
      .replacingOccurrences(of: "[^a-z0-9-]+", with: "_", options: .regularExpression)
  }

  /// Whether the preview or the share sheet gets the attachment; `stored`, its
  /// file, ends as `fileName` does.
  private static func isSafeToOpen(fileName: String, mimeType: String, stored: String) -> Bool {
    // The stored file's ending counts as it is on disk
    let ext = fileExtension(
      of: fileName.replacingOccurrences(of: "[.\\s]+$", with: "", options: .regularExpression))
    if blockedOpenExt.contains(ext) || fileExtension(of: stored) != ext { return false }
    let cleanMime = mimeType.split(separator: ";").first?
      .trimmingCharacters(in: .whitespacesAndNewlines)
      .lowercased() ?? ""
    if blockedOpenMime.contains(cleanMime) { return false }
    return true
  }

  func documentPicker(_ controller: UIDocumentPickerViewController, didPickDocumentsAt urls: [URL]) {
    let callback = pendingResult
    pendingResult = nil
    let files = urls.compactMap { copyToTemp(url: $0) }
    callback?(files)
  }

  func documentPickerWasCancelled(_ controller: UIDocumentPickerViewController) {
    let callback = pendingResult
    pendingResult = nil
    callback?([])
  }

  func picker(_ picker: PHPickerViewController, didFinishPicking results: [PHPickerResult]) {
    picker.dismiss(animated: true)
    let callback = pendingResult
    pendingResult = nil
    guard let item = results.first?.itemProvider else {
      callback?(nil)
      return
    }
    let typeId = item.hasItemConformingToTypeIdentifier(UTType.image.identifier)
      ? UTType.image.identifier
      : (item.registeredTypeIdentifiers.first ?? UTType.image.identifier)
    item.loadFileRepresentation(forTypeIdentifier: typeId) { [weak self] url, _ in
      var picked: [String: Any]? = nil
      if let url = url, let rawData = try? Data(contentsOf: url) {
        let name = item.suggestedName.map { base in
          let ext = url.pathExtension
          return ext.isEmpty ? base : "\(base).\(ext)"
        } ?? url.lastPathComponent
        if let stripped = PhotoMetadataStripper.strip(data: rawData, preferredName: name) {
          picked = self?.writeTempData(
            data: stripped.data,
            name: stripped.name,
            mimeType: stripped.mimeType
          )
        }
      }
      DispatchQueue.main.async {
        if let picked = picked {
          callback?(picked)
        } else {
          callback?(FlutterError(code: "photo_unsupported", message: "Photo metadata could not be removed", details: nil))
        }
      }
    }
  }

  func imagePickerController(
    _ picker: UIImagePickerController,
    didFinishPickingMediaWithInfo info: [UIImagePickerController.InfoKey: Any]
  ) {
    picker.dismiss(animated: true)
    let callback = pendingResult
    pendingResult = nil
    guard let image = info[.originalImage] as? UIImage else {
      callback?(FlutterError(code: "photo_unsupported", message: "Photo metadata could not be removed", details: nil))
      return
    }
    let name = "photo_\(Int(Date().timeIntervalSince1970)).jpg"
    DispatchQueue.global(qos: .userInitiated).async { [weak self] in
      var picked: [String: Any]? = nil
      if let stripped = PhotoMetadataStripper.strip(image: image, preferredName: name) {
        picked = self?.writeTempData(
          data: stripped.data,
          name: stripped.name,
          mimeType: stripped.mimeType
        )
      }
      DispatchQueue.main.async {
        if let picked = picked {
          callback?(picked)
        } else {
          callback?(FlutterError(code: "photo_unsupported", message: "Photo metadata could not be removed", details: nil))
        }
      }
    }
  }

  private func writeTempData(data: Data, name: String, mimeType: String) -> [String: Any]? {
    let fm = FileManager.default
    let dir = fm.temporaryDirectory.appendingPathComponent("neopbx_chat_picked", isDirectory: true)
    try? fm.createDirectory(at: dir, withIntermediateDirectories: true)
    let safeName = name.replacingOccurrences(of: "[^A-Za-z0-9._-]", with: "_", options: .regularExpression)
    let cleanSafe = (safeName.isEmpty || safeName == "." || safeName == "..") ? "photo.jpg" : safeName
    let dest = dir.appendingPathComponent("\(UUID().uuidString)_\(cleanSafe)")
    do {
      try data.write(to: dest, options: .atomic)
      return [
        "path": dest.path,
        "name": name,
        "mimeType": mimeType,
        "sizeBytes": data.count,
      ]
    } catch {
      return nil
    }
  }

  func imagePickerControllerDidCancel(_ picker: UIImagePickerController) {
    picker.dismiss(animated: true)
    let callback = pendingResult
    pendingResult = nil
    callback?(nil)
  }

  func documentInteractionControllerViewControllerForPreview(
    _ controller: UIDocumentInteractionController
  ) -> UIViewController {
    return topViewController() ?? UIViewController()
  }
}

/// Removes GPS location and non-display metadata from chat photos before upload.
/// Re-encodes decoded upright pixel buffers through ImageIO without copying
/// source metadata dictionaries ({GPS}, {Exif}, {ExifAux}, {TIFF}, {IPTC},
/// {MakerApple}, XMP, comments or embedded thumbnails).
enum PhotoMetadataStripper {
  struct StrippedPhoto {
    let data: Data
    let name: String
    let mimeType: String
  }

  private static let maxRawBytes = 100 * 1024 * 1024
  private static let maxDimension = 16384
  private static let maxPixels: Int64 = 100_000_000

  private static func validDimensions(width: Int, height: Int) -> Bool {
    guard width > 0, height > 0, width <= maxDimension, height <= maxDimension else {
      return false
    }
    return Int64(width) * Int64(height) <= maxPixels
  }

  static func strip(data: Data, preferredName: String) -> StrippedPhoto? {
    guard !data.isEmpty, data.count <= maxRawBytes else { return nil }
    if let cleanGif = stripGifMetadata(data) {
      return StrippedPhoto(
        data: cleanGif,
        name: replaceExtension(preferredName, ext: "gif"),
        mimeType: "image/gif"
      )
    }
    guard let source = CGImageSourceCreateWithData(data as CFData, nil) else {
      return nil
    }
    let props = CGImageSourceCopyPropertiesAtIndex(source, 0, nil) as? [CFString: Any]
    if let w = (props?[kCGImagePropertyPixelWidth] as? NSNumber)?.intValue,
       let h = (props?[kCGImagePropertyPixelHeight] as? NSNumber)?.intValue,
       !validDimensions(width: w, height: h)
    {
      return nil
    }
    guard let cgImage = CGImageSourceCreateImageAtIndex(source, 0, nil),
          validDimensions(width: cgImage.width, height: cgImage.height)
    else {
      return nil
    }
    let sourceType = CGImageSourceGetType(source) as String?
    let rawOrientation: UInt32?
    if let value = props?[kCGImagePropertyOrientation] as? UInt32 {
      rawOrientation = value
    } else if let value = props?[kCGImagePropertyOrientation] as? Int, value > 0 {
      rawOrientation = UInt32(value)
    } else {
      rawOrientation = nil
    }
    let orientation = rawOrientation.flatMap(CGImagePropertyOrientation.init(rawValue:)) ?? .up
    let upright = normalizeOrientation(cgImage, orientation: orientation)
    let keepPng = (sourceType == UTType.png.identifier) || hasAlpha(upright)
    return encode(upright, keepPng: keepPng, preferredName: preferredName)
  }

  static func strip(image: UIImage, preferredName: String) -> StrippedPhoto? {
    let upright: CGImage
    if image.imageOrientation == .up, let cgImage = image.cgImage {
      upright = cgImage
    } else {
      let format = UIGraphicsImageRendererFormat()
      format.scale = 1.0
      format.opaque = true
      format.preferredRange = .automatic
      let pixelSize = CGSize(width: image.size.width * image.scale, height: image.size.height * image.scale)
      let renderer = UIGraphicsImageRenderer(size: pixelSize, format: format)
      let rendered = renderer.image { _ in
        image.draw(in: CGRect(origin: .zero, size: pixelSize))
      }
      guard let cgImage = rendered.cgImage else { return nil }
      upright = cgImage
    }
    return encode(upright, keepPng: false, preferredName: preferredName)
  }

  private static func encode(_ cgImage: CGImage, keepPng: Bool, preferredName: String) -> StrippedPhoto? {
    let uti: CFString = keepPng ? (UTType.png.identifier as CFString) : (UTType.jpeg.identifier as CFString)
    let outMime = keepPng ? "image/png" : "image/jpeg"
    let outExt = keepPng ? "png" : "jpg"
    let destData = NSMutableData()
    guard let dest = CGImageDestinationCreateWithData(destData, uti, 1, nil) else {
      return nil
    }
    let options: CFDictionary? = keepPng ? nil : ([kCGImageDestinationLossyCompressionQuality: 0.9] as CFDictionary)
    CGImageDestinationAddImage(dest, cgImage, options)
    guard CGImageDestinationFinalize(dest) else {
      return nil
    }
    return StrippedPhoto(
      data: destData as Data,
      name: replaceExtension(preferredName, ext: outExt),
      mimeType: outMime
    )
  }

  private static func normalizeOrientation(
    _ cgImage: CGImage,
    orientation: CGImagePropertyOrientation
  ) -> CGImage {
    guard orientation != .up else { return cgImage }
    let uiOrientation: UIImage.Orientation
    switch orientation {
    case .up: uiOrientation = .up
    case .upMirrored: uiOrientation = .upMirrored
    case .down: uiOrientation = .down
    case .downMirrored: uiOrientation = .downMirrored
    case .leftMirrored: uiOrientation = .leftMirrored
    case .right: uiOrientation = .right
    case .rightMirrored: uiOrientation = .rightMirrored
    case .left: uiOrientation = .left
    }
    let uiImage = UIImage(cgImage: cgImage, scale: 1.0, orientation: uiOrientation)
    let format = UIGraphicsImageRendererFormat()
    format.scale = 1.0
    format.opaque = !hasAlpha(cgImage)
    format.preferredRange = .automatic
    let renderer = UIGraphicsImageRenderer(size: uiImage.size, format: format)
    let rendered = renderer.image { _ in
      uiImage.draw(in: CGRect(origin: .zero, size: uiImage.size))
    }
    return rendered.cgImage ?? cgImage
  }

  private static func hasAlpha(_ image: CGImage) -> Bool {
    switch image.alphaInfo {
    case .first, .last, .premultipliedFirst, .premultipliedLast:
      return true
    default:
      return false
    }
  }

  private static func replaceExtension(_ name: String, ext: String) -> String {
    let trimmed = name.trimmingCharacters(in: .whitespacesAndNewlines)
    let clean = trimmed.isEmpty ? "photo" : trimmed
    let stem = (clean as NSString).deletingPathExtension
    return "\(stem.isEmpty ? clean : stem).\(ext)"
  }

  private static func stripGifMetadata(_ data: Data) -> Data? {
    let bytes = [UInt8](data)
    guard bytes.count >= 13 else { return nil }
    guard bytes[0] == 0x47, bytes[1] == 0x49, bytes[2] == 0x46, bytes[3] == 0x38,
          (bytes[4] == 0x37 || bytes[4] == 0x39), bytes[5] == 0x61
    else {
      return nil
    }
    var out = Data()
    out.reserveCapacity(bytes.count)
    let packed = bytes[10]
    var pos = 13
    if (packed & 0x80) != 0 {
      let gctSize = 3 * (1 << (Int(packed & 0x07) + 1))
      guard pos + gctSize <= bytes.count else { return nil }
      pos += gctSize
    }
    out.append(contentsOf: bytes[0..<pos])

    func skipSubBlocks(_ start: Int) -> Int? {
      var cursor = start
      while cursor < bytes.count {
        let len = Int(bytes[cursor])
        cursor += 1
        if len == 0 { return cursor }
        guard cursor + len <= bytes.count else { return nil }
        cursor += len
      }
      return nil
    }

    var sawImage = false
    var sawTrailer = false
    while pos < bytes.count {
      let introducer = bytes[pos]
      if introducer == 0x3B {
        out.append(0x3B)
        sawTrailer = true
        break
      } else if introducer == 0x2C {
        guard pos + 10 <= bytes.count else { return nil }
        let blockStart = pos
        let imgPacked = bytes[pos + 9]
        pos += 10
        if (imgPacked & 0x80) != 0 {
          let lctSize = 3 * (1 << (Int(imgPacked & 0x07) + 1))
          guard pos + lctSize <= bytes.count else { return nil }
          pos += lctSize
        }
        guard pos < bytes.count else { return nil }
        pos += 1
        guard let next = skipSubBlocks(pos) else { return nil }
        pos = next
        out.append(contentsOf: bytes[blockStart..<pos])
        sawImage = true
      } else if introducer == 0x21 {
        guard pos + 2 <= bytes.count else { return nil }
        let blockStart = pos
        let label = bytes[pos + 1]
        pos += 2
        if label == 0xF9 {
          guard let next = skipSubBlocks(pos) else { return nil }
          pos = next
          out.append(contentsOf: bytes[blockStart..<pos])
        } else if label == 0xFF {
          var keep = false
          if pos < bytes.count, bytes[pos] == 11, pos + 12 <= bytes.count {
            let appId = String(bytes: bytes[(pos + 1)..<(pos + 12)], encoding: .ascii)
            keep = appId == "NETSCAPE2.0" || appId == "ANIMEXTS1.0"
          }
          guard let next = skipSubBlocks(pos) else { return nil }
          pos = next
          if keep {
            out.append(contentsOf: bytes[blockStart..<pos])
          }
        } else {
          guard let next = skipSubBlocks(pos) else { return nil }
          pos = next
        }
      } else {
        return nil
      }
    }
    return (sawImage && sawTrailer) ? out : nil
  }
}

/// The replies from chat notifications, kept on the phone until the app's Dart
/// side has sent or queued them, as Android does (ChatNotifications.kt). Each has
/// an id of its own, which the server takes once.
final class KeptReplies {
  /// Beside the chat's other files, which no backup takes. Nil while their
  /// folder cannot be made.
  static var file: URL? {
    ChatPlatformPlugin.persistentRoot()?.appendingPathComponent("kept_replies.json")
  }

  private let place: () -> URL?
  private var found: URL?
  /// Asked for again until there is one: the folder may come later.
  private var file: URL? {
    if found == nil { found = place() }
    return found
  }
  /// Those that could not be written: here until the next that can, or the app ends.
  private var unwritten: [String: [String: String]] = [:]

  init(file: @autoclosure @escaping () -> URL?) {
    place = file
  }

  private var written: [String: [String: String]] {
    guard let file, let data = try? Data(contentsOf: file) else { return [:] }
    return (try? JSONDecoder().decode([String: [String: String]].self, from: data)) ?? [:]
  }

  private func write(_ kept: [String: [String: String]]) -> Bool {
    guard let file, let data = try? JSONEncoder().encode(kept) else { return false }
    return (try? data.write(to: file, options: [.atomic, .completeFileProtectionUntilFirstUserAuthentication])) != nil
  }

  /// Keeps a reply and returns its id. The time comes first in it: replies are
  /// handed over in the order of their ids.
  func keep(systemId: String, conversationId: String, text: String, at: Date = Date()) -> String {
    let id = "nr-\(Int(at.timeIntervalSince1970 * 1000))-\(UUID().uuidString.lowercased().prefix(8))"
    let reply = [
      "method": "onNotificationReply",
      "systemId": systemId,
      "conversationId": conversationId,
      "replyText": text,
    ]
    unwritten[id] = reply
    if write(written.merging(unwritten) { _, new in new }) {
      unwritten = [:]
    }
    return id
  }

  /// Whether the reply would be gone with the app.
  func isUnwritten(_ id: String) -> Bool { unwritten[id] != nil }

  func all() -> [[String: String]] {
    written.merging(unwritten) { _, new in new }.sorted { $0.key < $1.key }
      .map { id, reply in reply.merging(["id": id]) { _, new in new } }
  }

  func done(_ id: String) {
    unwritten[id] = nil
    var kept = written
    if kept.removeValue(forKey: id) != nil {
      _ = write(kept)
    }
  }

  func ids(ofSystem systemId: String) -> [String] {
    all().filter { $0["systemId"] == systemId }.compactMap { $0["id"] }
  }
}

/// What the person did in a notification. It is there from the start of the
/// app, before any Flutter engine, because the tap or the reply may start it.
final class NotificationResponses: NSObject, UNUserNotificationCenterDelegate {
  static let shared = NotificationResponses()

  /// iOS ends an app that takes about 30 seconds for a response.
  static let limit: TimeInterval = 25

  let replies: KeptReplies
  /// Has Dart run when neither it nor a screen that brings it is there.
  private let wake: () -> Void
  /// Keeps the app running; the closure it returns lets go.
  private let hold: (_ expired: @escaping () -> Void) -> () -> Void
  private let later: (TimeInterval, @escaping () -> Void) -> Void
  /// Says that a reply did not go out.
  private let say: (_ systemId: String, _ conversationId: String, _ sentence: String) -> Void

  /// The channel of the engine whose Dart listens.
  private weak var listener: FlutterMethodChannel?
  private var toOpen: [String: String]?
  /// The replies iOS still leaves the app running for.
  private var running: [String: () -> Void] = [:]

  init(
    replies: KeptReplies = KeptReplies(file: KeptReplies.file),
    wake: @escaping () -> Void = NotificationResponses.wakeDart,
    hold: @escaping (@escaping () -> Void) -> () -> Void = NotificationResponses.holdApp,
    later: @escaping (TimeInterval, @escaping () -> Void) -> Void = { delay, what in
      DispatchQueue.main.asyncAfter(deadline: .now() + delay, execute: what)
    },
    say: @escaping (String, String, String) -> Void = ChatNotificationsPlugin.showSentence
  ) {
    self.replies = replies
    self.wake = wake
    self.hold = hold
    self.later = later
    self.say = say
  }

  /// A screen brings its engine along, also one that iOS makes for the response
  /// without showing it: starting a second one beside it would register the phone
  /// twice (#861). Without a screen Dart runs as for a VoIP push.
  static func wakeDart() {
    // The telecom package takes this on the main actor only
    DispatchQueue.main.async {
      if UIApplication.shared.connectedScenes.contains(where: { $0 is UIWindowScene }) { return }
      TelecomRuntime.shared.ensureDartRunning()
    }
  }

  static func holdApp(_ expired: @escaping () -> Void) -> () -> Void {
    var task = UIBackgroundTaskIdentifier.invalid
    task = UIApplication.shared.beginBackgroundTask(withName: "chat reply", expirationHandler: expired)
    return { UIApplication.shared.endBackgroundTask(task) }
  }

  /// Dart listens on [channel]: it gets the tap that started the app, and asks
  /// for the kept replies itself.
  func listens(_ channel: FlutterMethodChannel) {
    listener = channel
    if let tap = toOpen {
      toOpen = nil
      channel.invokeMethod("onNotificationOpen", arguments: tap)
    }
  }

  /// The engine of [channel] is gone.
  func left(_ channel: FlutterMethodChannel) {
    if listener === channel { listener = nil }
  }

  func done(_ id: String) {
    replies.done(id)
    running.removeValue(forKey: id)?()
  }

  func cancelSystem(_ systemId: String) {
    replies.ids(ofSystem: systemId).forEach(done)
  }

  func open(systemId: String, conversationId: String) {
    let tap = ["systemId": systemId, "conversationId": conversationId]
    if let listener {
      listener.invokeMethod("onNotificationOpen", arguments: tap)
    } else {
      toOpen = tap
    }
  }

  /// Keeps a reply and has Dart send it. [completion] tells iOS that the app is
  /// done: once the reply went out or was queued, or when the time is up. Then it
  /// stays kept and goes out at the next start. One that could not be written is
  /// dropped then, and the person hears of it ([failed]).
  func reply(
    systemId: String, conversationId: String, text: String, failed: String, completion: @escaping () -> Void
  ) {
    let text = text.trimmingCharacters(in: .whitespacesAndNewlines)
    if text.isEmpty {
      completion()
      return
    }
    let id = replies.keep(systemId: systemId, conversationId: conversationId, text: text)
    var release: () -> Void = {}
    let timeUp = { [weak self] in
      guard let self, let end = self.running.removeValue(forKey: id) else { return }
      if self.replies.isUnwritten(id) {
        // Not kept any longer: the person may type it again, and it would go out twice
        self.replies.done(id)
        self.say(systemId, conversationId, failed)
      }
      end()
    }
    running[id] = {
      completion()
      release()
    }
    release = hold(timeUp)
    later(Self.limit, timeUp)
    if let listener {
      listener.invokeMethod("onActionKept", arguments: nil)
    } else {
      wake()
    }
  }

  func userNotificationCenter(
    _ center: UNUserNotificationCenter,
    willPresent notification: UNNotification,
    withCompletionHandler completionHandler: @escaping (UNNotificationPresentationOptions) -> Void
  ) {
    completionHandler([.banner, .sound])
  }

  func userNotificationCenter(
    _ center: UNUserNotificationCenter,
    didReceive response: UNNotificationResponse,
    withCompletionHandler completionHandler: @escaping () -> Void
  ) {
    let info = response.notification.request.content.userInfo
    let action = response.actionIdentifier
    let text = (response as? UNTextInputNotificationResponse)?.userText ?? ""
    DispatchQueue.main.async {
      guard let systemId = info["systemId"] as? String, let conversationId = info["conversationId"] as? String else {
        completionHandler()
        return
      }
      if action == ChatNotificationsPlugin.replyActionId {
        self.reply(
          systemId: systemId, conversationId: conversationId, text: text,
          failed: info["sendFailed"] as? String ?? "", completion: completionHandler)
        return
      }
      if action == UNNotificationDefaultActionIdentifier {
        self.open(systemId: systemId, conversationId: conversationId)
      }
      completionHandler()
    }
  }
}

/// The channel org.neopbx.app/chat_notifications: local notifications for
/// background messages and push wakes. NotificationResponses has the taps and
/// the replies.
class ChatNotificationsPlugin: NSObject, FlutterPlugin {
  private static let categoryId = "NEOPBX_CHAT_MESSAGE"
  static let replyActionId = "NEOPBX_CHAT_REPLY"

  private let channel: FlutterMethodChannel

  init(channel: FlutterMethodChannel) {
    self.channel = channel
    super.init()
  }

  static func register(with registrar: FlutterPluginRegistrar) {
    let channel = FlutterMethodChannel(
      name: "org.neopbx.app/chat_notifications",
      binaryMessenger: registrar.messenger()
    )
    let plugin = ChatNotificationsPlugin(channel: channel)
    registrar.addMethodCallDelegate(plugin, channel: channel)
    // Published, so that Flutter says when the engine goes
    registrar.publish(plugin)
  }

  func detachFromEngine(for registrar: FlutterPluginRegistrar) {
    NotificationResponses.shared.left(channel)
  }

  /// A sentence in the place of a conversation's notification, without its text.
  static func showSentence(systemId: String, conversationId: String, sentence: String) {
    let content = UNMutableNotificationContent()
    content.title = "NeoPBX"
    content.body = sentence.isEmpty ? "Not sent" : sentence
    content.sound = .default
    content.userInfo = ["systemId": systemId, "conversationId": conversationId]
    let id = "neopbx-chat-\(systemId)-\(conversationId)"
    UNUserNotificationCenter.current().add(UNNotificationRequest(identifier: id, content: content, trigger: nil))
  }

  func handle(_ call: FlutterMethodCall, result: @escaping FlutterResult) {
    let center = UNUserNotificationCenter.current()
    let args = call.arguments as? [String: Any] ?? [:]

    switch call.method {
    case "initialize":
      let replyLabel = (args["replyLabel"] as? String) ?? "Reply"
      let replyHint = (args["replyHint"] as? String) ?? "Write a reply"
      let replyAction = UNTextInputNotificationAction(
        identifier: Self.replyActionId,
        title: replyLabel,
        // On a locked phone it asks for Face ID or the code first, as on Android
        options: [.authenticationRequired],
        textInputButtonTitle: replyLabel,
        textInputPlaceholder: replyHint
      )
      let category = UNNotificationCategory(
        identifier: Self.categoryId,
        actions: [replyAction],
        intentIdentifiers: [],
        options: []
      )
      center.setNotificationCategories([category])
      center.requestAuthorization(options: [.alert, .sound, .badge]) { _, _ in
        DispatchQueue.main.async {
          result(nil)
        }
      }

    case "showMessage":
      guard let systemId = args["systemId"] as? String,
            let conversationId = args["conversationId"] as? String,
            let title = args["title"] as? String,
            let body = args["body"] as? String
      else {
        result(nil)
        return
      }
      let hidePreview = (args["hidePreview"] as? Bool) ?? false
      let publicBody = (args["publicBody"] as? String) ?? body
      let content = UNMutableNotificationContent()
      if hidePreview {
        content.title = "NeoPBX"
        content.body = publicBody.isEmpty ? "New message" : publicBody
      } else {
        content.title = title
        content.body = body
        content.categoryIdentifier = Self.categoryId
      }
      content.sound = .default
      content.threadIdentifier = "neopbx-chat-\(systemId)-\(conversationId)"
      content.userInfo = [
        "systemId": systemId,
        "conversationId": conversationId,
        "messageId": (args["messageId"] as? String) ?? "",
        "sendFailed": (args["sendFailed"] as? String) ?? "",
      ]
      let id = "neopbx-chat-\(systemId)-\(conversationId)"
      let request = UNNotificationRequest(identifier: id, content: content, trigger: nil)
      center.add(request) { _ in
        DispatchQueue.main.async {
          result(nil)
        }
      }

    case "cancelConversation":
      guard let systemId = args["systemId"] as? String,
            let conversationId = args["conversationId"] as? String
      else {
        result(nil)
        return
      }
      let id = "neopbx-chat-\(systemId)-\(conversationId)"
      center.removeDeliveredNotifications(withIdentifiers: [id])
      center.removePendingNotificationRequests(withIdentifiers: [id])
      result(nil)

    case "cancelSystem":
      guard let systemId = args["systemId"] as? String else {
        result(nil)
        return
      }
      center.getDeliveredNotifications { list in
        let ids = list.compactMap { n -> String? in
          (n.request.content.userInfo["systemId"] as? String) == systemId ? n.request.identifier : nil
        }
        center.removeDeliveredNotifications(withIdentifiers: ids)
      }
      center.getPendingNotificationRequests { list in
        let ids = list.compactMap { req -> String? in
          (req.content.userInfo["systemId"] as? String) == systemId ? req.identifier : nil
        }
        center.removePendingNotificationRequests(withIdentifiers: ids)
      }
      NotificationResponses.shared.cancelSystem(systemId)
      result(nil)

    // Dart's first call, once it listens
    case "keptActions":
      NotificationResponses.shared.listens(channel)
      result(NotificationResponses.shared.replies.all())

    case "actionDone":
      if let id = args["id"] as? String {
        NotificationResponses.shared.done(id)
      }
      result(nil)

    default:
      result(FlutterMethodNotImplemented)
    }
  }
}

/// The channel org.neopbx.app/permissions: checks and asks for microphone and
/// notification permissions and opens iOS Settings for NeoPBX.
class AppPermissionsPlugin: NSObject, FlutterPlugin {
  static func register(with registrar: FlutterPluginRegistrar) {
    let channel = FlutterMethodChannel(name: "org.neopbx.app/permissions", binaryMessenger: registrar.messenger())
    registrar.addMethodCallDelegate(AppPermissionsPlugin(), channel: channel)
  }

  func handle(_ call: FlutterMethodCall, result: @escaping FlutterResult) {
    switch call.method {
    case "microphoneStatus":
      result(Self.mapMic(AVAudioSession.sharedInstance().recordPermission))
    case "requestMicrophone":
      AVAudioSession.sharedInstance().requestRecordPermission { granted in
        DispatchQueue.main.async {
          result(granted ? "granted" : "denied")
        }
      }
    case "notificationsStatus":
      UNUserNotificationCenter.current().getNotificationSettings { settings in
        DispatchQueue.main.async {
          result(Self.mapNotification(settings.authorizationStatus))
        }
      }
    case "requestNotifications":
      UNUserNotificationCenter.current().requestAuthorization(options: [.alert, .sound, .badge]) { granted, _ in
        DispatchQueue.main.async {
          result(granted ? "granted" : "denied")
        }
      }
    case "bluetoothStatus", "requestBluetooth":
      // iOS routes call audio to paired Bluetooth headsets via AVAudioSession /
      // CallKit without requiring NSBluetoothAlwaysUsageDescription.
      result("granted")
    case "openAppSettings":
      guard let url = URL(string: UIApplication.openSettingsURLString) else {
        result(false)
        return
      }
      UIApplication.shared.open(url, options: [:]) { opened in
        result(opened)
      }
    default:
      result(FlutterMethodNotImplemented)
    }
  }

  private static func mapMic(_ permission: AVAudioSession.RecordPermission) -> String {
    switch permission {
    case .granted:
      return "granted"
    case .denied:
      return "denied"
    case .undetermined:
      return "notDetermined"
    @unknown default:
      return "notDetermined"
    }
  }

  private static func mapNotification(_ status: UNAuthorizationStatus) -> String {
    switch status {
    case .authorized, .provisional, .ephemeral:
      return "granted"
    case .denied:
      return "denied"
    case .notDetermined:
      return "notDetermined"
    @unknown default:
      return "notDetermined"
    }
  }
}

/// The channel org.neopbx.app/app_security: records whether the app switcher
/// privacy cover is active and reports monotonic uptime including device sleep.
class AppSecurityPlugin: NSObject, FlutterPlugin {
  static func register(with registrar: FlutterPluginRegistrar) {
    let channel = FlutterMethodChannel(name: "org.neopbx.app/app_security", binaryMessenger: registrar.messenger())
    registrar.addMethodCallDelegate(AppSecurityPlugin(), channel: channel)
  }

  func handle(_ call: FlutterMethodCall, result: @escaping FlutterResult) {
    switch call.method {
    case "setScreenProtection":
      guard let args = call.arguments as? [String: Any] else {
        result(FlutterMethodNotImplemented)
        return
      }
      AppSecurityState.shared.enabled = (args["enabled"] as? Bool) ?? false
      result(nil)
    case "elapsedRealtimeMs":
      // On Darwin, CLOCK_MONOTONIC is backed by mach_continuous_time and keeps
      // advancing while the device sleeps, unlike system wall time.
      result(Int64(clock_gettime_nsec_np(CLOCK_MONOTONIC) / 1_000_000))
    default:
      result(FlutterMethodNotImplemented)
    }
  }
}

/// The channel org.neopbx.app/diagnostics: writes a redacted text file to the
/// temporary folder and presents iOS's share sheet.
class DiagnosticsPlugin: NSObject, FlutterPlugin {
  static func register(with registrar: FlutterPluginRegistrar) {
    let channel = FlutterMethodChannel(name: "org.neopbx.app/diagnostics", binaryMessenger: registrar.messenger())
    registrar.addMethodCallDelegate(DiagnosticsPlugin(), channel: channel)
  }

  func handle(_ call: FlutterMethodCall, result: @escaping FlutterResult) {
    guard call.method == "export",
          let args = call.arguments as? [String: Any],
          let content = args["content"] as? String
    else {
      result(FlutterMethodNotImplemented)
      return
    }
    let rawName = (args["filename"] as? String) ?? "neopbx-diagnostics.txt"
    let safeName = rawName.replacingOccurrences(of: "[^A-Za-z0-9._-]", with: "_", options: .regularExpression)
    let tempDir = FileManager.default.temporaryDirectory
    if let items = try? FileManager.default.contentsOfDirectory(at: tempDir, includingPropertiesForKeys: nil) {
      for item in items where item.lastPathComponent.hasPrefix("neopbx-diagnostics") {
        try? FileManager.default.removeItem(at: item)
      }
    }
    let url = tempDir.appendingPathComponent(safeName)
    do {
      try content.write(to: url, atomically: true, encoding: .utf8)
      DispatchQueue.main.async {
        let scenes = UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }
        let root = scenes.flatMap { $0.windows }.first { $0.isKeyWindow }?.rootViewController
        let activity = UIActivityViewController(activityItems: [url], applicationActivities: nil)
        if let popover = activity.popoverPresentationController, let view = root?.view {
          popover.sourceView = view
          popover.sourceRect = CGRect(x: view.bounds.midX, y: view.bounds.midY, width: 0, height: 0)
        }
        root?.present(activity, animated: true)
        result(url.path)
      }
    } catch {
      result(FlutterError(code: "export_failed", message: error.localizedDescription, details: nil))
    }
  }
}

/// The channel org.neopbx.app/install_key: generates and uses non-exportable
/// P-256 signing keys in the Secure Enclave when available (otherwise the
/// device-only Keychain), never included in backups, one per phone system.
class InstallKeyPlugin: NSObject, FlutterPlugin {
  private let queue = DispatchQueue(label: "org.neopbx.app.install_key")
  private static let keyIdPattern = try! NSRegularExpression(pattern: "^[A-Za-z0-9._-]{1,128}$")

  static func register(with registrar: FlutterPluginRegistrar) {
    let channel = FlutterMethodChannel(name: "org.neopbx.app/install_key", binaryMessenger: registrar.messenger())
    registrar.addMethodCallDelegate(InstallKeyPlugin(), channel: channel)
  }

  func handle(_ call: FlutterMethodCall, result: @escaping FlutterResult) {
    switch call.method {
    case "ensureKey":
      guard let args = call.arguments as? [String: Any],
            let keyId = args["keyId"] as? String,
            isValidKeyId(keyId)
      else {
        result(FlutterError(code: "bad_arguments", message: "invalid keyId", details: nil))
        return
      }
      queue.async {
        let reply = self.ensureKey(keyId: keyId)
        DispatchQueue.main.async { result(reply) }
      }
    case "sign":
      guard let args = call.arguments as? [String: Any],
            let keyId = args["keyId"] as? String,
            isValidKeyId(keyId),
            let message = args["message"] as? FlutterStandardTypedData
      else {
        result(FlutterError(code: "bad_arguments", message: "invalid keyId or message", details: nil))
        return
      }
      queue.async {
        let reply = self.sign(keyId: keyId, message: message.data)
        DispatchQueue.main.async { result(reply) }
      }
    case "deleteKey":
      guard let args = call.arguments as? [String: Any],
            let keyId = args["keyId"] as? String,
            isValidKeyId(keyId)
      else {
        result(FlutterError(code: "bad_arguments", message: "invalid keyId", details: nil))
        return
      }
      queue.async {
        self.deleteKey(keyId: keyId)
        DispatchQueue.main.async { result(nil) }
      }
    case "hasKey":
      guard let args = call.arguments as? [String: Any],
            let keyId = args["keyId"] as? String,
            isValidKeyId(keyId)
      else {
        result(FlutterError(code: "bad_arguments", message: "invalid keyId", details: nil))
        return
      }
      queue.async {
        let exists = self.findKey(keyId: keyId) != nil
        DispatchQueue.main.async { result(exists) }
      }
    case "installName":
      let model = UIDevice.current.model.trimmingCharacters(in: .whitespacesAndNewlines)
      result(model.isEmpty ? "NeoPBX" : "NeoPBX on \(model)")
    case "lockDirectory":
      let dir = FileManager.default.temporaryDirectory.appendingPathComponent("neopbx_locks", isDirectory: true)
      do {
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        result(dir.path)
      } catch {
        result(FlutterError(code: "lock_dir_failed", message: error.localizedDescription, details: nil))
      }
    default:
      result(FlutterMethodNotImplemented)
    }
  }

  private func isValidKeyId(_ keyId: String) -> Bool {
    let range = NSRange(keyId.startIndex..<keyId.endIndex, in: keyId)
    return Self.keyIdPattern.firstMatch(in: keyId, range: range) != nil
  }

  private func tagData(for keyId: String) -> Data {
    Data("org.neopbx.app.install.\(keyId)".utf8)
  }

  private func findKey(keyId: String) -> (SecKey, Bool)? {
    let query: [String: Any] = [
      kSecClass as String: kSecClassKey,
      kSecAttrApplicationTag as String: tagData(for: keyId),
      kSecAttrKeyType as String: kSecAttrKeyTypeECSECPrimeRandom,
      kSecAttrKeyClass as String: kSecAttrKeyClassPrivate,
      kSecAttrSynchronizable as String: false,
      kSecReturnRef as String: true,
      kSecReturnAttributes as String: true,
    ]
    var item: CFTypeRef?
    let status = SecItemCopyMatching(query as CFDictionary, &item)
    guard status == errSecSuccess,
          let dict = item as? [String: Any],
          let ref = dict[kSecValueRef as String]
    else {
      return nil
    }
    let key = ref as! SecKey
    let tokenId = dict[kSecAttrTokenID as String] as? String
    return (key, tokenId == (kSecAttrTokenIDSecureEnclave as String))
  }

  private func createKey(keyId: String) -> (SecKey?, Bool, String?) {
    let tag = tagData(for: keyId)
    #if !targetEnvironment(simulator)
    var acError: Unmanaged<CFError>?
    if let access = SecAccessControlCreateWithFlags(
      kCFAllocatorDefault,
      kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly,
      .privateKeyUsage,
      &acError
    ) {
      let enclaveAttrs: [String: Any] = [
        kSecAttrKeyType as String: kSecAttrKeyTypeECSECPrimeRandom,
        kSecAttrKeySizeInBits as String: 256,
        kSecAttrTokenID as String: kSecAttrTokenIDSecureEnclave,
        kSecPrivateKeyAttrs as String: [
          kSecAttrIsPermanent as String: true,
          kSecAttrApplicationTag as String: tag,
          kSecAttrAccessControl as String: access,
        ],
      ]
      var enclaveErr: Unmanaged<CFError>?
      if let key = SecKeyCreateRandomKey(enclaveAttrs as CFDictionary, &enclaveErr) {
        return (key, true, nil)
      }
    }
    #endif
    let keychainAttrs: [String: Any] = [
      kSecAttrKeyType as String: kSecAttrKeyTypeECSECPrimeRandom,
      kSecAttrKeySizeInBits as String: 256,
      kSecAttrSynchronizable as String: false,
      kSecPrivateKeyAttrs as String: [
        kSecAttrIsPermanent as String: true,
        kSecAttrIsExtractable as String: false,
        kSecAttrApplicationTag as String: tag,
        kSecAttrAccessible as String: kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly,
      ],
    ]
    var err: Unmanaged<CFError>?
    if let key = SecKeyCreateRandomKey(keychainAttrs as CFDictionary, &err) {
      return (key, false, nil)
    }
    let message = err?.takeRetainedValue().localizedDescription ?? "could not create install key"
    return (nil, false, message)
  }

  private func ensureKey(keyId: String) -> Any {
    let privateKey: SecKey
    let hardwareBacked: Bool
    if let existing = findKey(keyId: keyId) {
      privateKey = existing.0
      hardwareBacked = existing.1
    } else {
      let created = createKey(keyId: keyId)
      guard let key = created.0 else {
        return FlutterError(code: "keystore_error", message: created.2 ?? "key creation failed", details: nil)
      }
      privateKey = key
      hardwareBacked = created.1
    }
    guard let publicKey = SecKeyCopyPublicKey(privateKey) else {
      return FlutterError(code: "keystore_error", message: "could not read public key", details: nil)
    }
    var err: Unmanaged<CFError>?
    guard let raw = SecKeyCopyExternalRepresentation(publicKey, &err) as Data? else {
      return FlutterError(code: "keystore_error", message: err?.takeRetainedValue().localizedDescription, details: nil)
    }
    guard raw.count == 65, raw[0] == 0x04 else {
      return FlutterError(code: "keystore_error", message: "unexpected P-256 public key format", details: nil)
    }
    let x = raw.subdata(in: 1..<33)
    let y = raw.subdata(in: 33..<65)
    return [
      "keyId": keyId,
      "x": FlutterStandardTypedData(bytes: x),
      "y": FlutterStandardTypedData(bytes: y),
      "hardwareBacked": hardwareBacked,
    ]
  }

  private func sign(keyId: String, message: Data) -> Any {
    guard let (privateKey, _) = findKey(keyId: keyId) else {
      return FlutterError(code: "key_not_found", message: "install key missing", details: nil)
    }
    var err: Unmanaged<CFError>?
    guard let sig = SecKeyCreateSignature(
      privateKey,
      .ecdsaSignatureMessageX962SHA256,
      message as CFData,
      &err
    ) as Data? else {
      return FlutterError(code: "sign_failed", message: err?.takeRetainedValue().localizedDescription, details: nil)
    }
    return FlutterStandardTypedData(bytes: sig)
  }

  private func deleteKey(keyId: String) {
    let query: [String: Any] = [
      kSecClass as String: kSecClassKey,
      kSecAttrApplicationTag as String: tagData(for: keyId),
      kSecAttrKeyType as String: kSecAttrKeyTypeECSECPrimeRandom,
      kSecAttrKeyClass as String: kSecAttrKeyClassPrivate,
      kSecAttrSynchronizable as String: false,
    ]
    SecItemDelete(query as CFDictionary)
  }
}

/// The channel org.neopbx.app/passkey: asserts a passkey through iOS
/// AuthenticationServices (iOS 15+) and returns the W3C WebAuthn assertion
/// JSON string, or nil when the person cancelled.
class PasskeySignInPlugin: NSObject, FlutterPlugin, ASAuthorizationControllerDelegate,
  ASAuthorizationControllerPresentationContextProviding
{
  private var controller: ASAuthorizationController?
  private var pendingResult: FlutterResult?

  static func register(with registrar: FlutterPluginRegistrar) {
    let channel = FlutterMethodChannel(name: "org.neopbx.app/passkey", binaryMessenger: registrar.messenger())
    registrar.addMethodCallDelegate(PasskeySignInPlugin(), channel: channel)
  }

  func handle(_ call: FlutterMethodCall, result: @escaping FlutterResult) {
    if call.method == "createCredential" {
      create(call, result: result)
      return
    }
    guard call.method == "getAssertion",
          let args = call.arguments as? [String: Any],
          let requestJson = args["requestJson"] as? String,
          let requestData = requestJson.data(using: .utf8),
          let parsed = try? JSONSerialization.jsonObject(with: requestData) as? [String: Any],
          let rpId = parsed["rpId"] as? String, !rpId.isEmpty,
          let challengeStr = parsed["challenge"] as? String,
          let challengeData = Self.decodeBase64Url(challengeStr)
    else {
      result(FlutterError(code: "bad_arguments", message: "valid requestJson with rpId and challenge is required", details: nil))
      return
    }

    if let previous = pendingResult {
      previous(nil)
      pendingResult = nil
    }
    controller = nil

    let provider = ASAuthorizationPlatformPublicKeyCredentialProvider(relyingPartyIdentifier: rpId)
    let assertionRequest = provider.createCredentialAssertionRequest(challenge: challengeData)
    if let uv = parsed["userVerification"] as? String {
      switch uv {
      case "required":
        assertionRequest.userVerificationPreference = .required
      case "discouraged":
        assertionRequest.userVerificationPreference = .discouraged
      default:
        assertionRequest.userVerificationPreference = .preferred
      }
    }
    if let allowList = parsed["allowCredentials"] as? [[String: Any]] {
      var descriptors: [ASAuthorizationPlatformPublicKeyCredentialDescriptor] = []
      for item in allowList {
        if let idStr = item["id"] as? String, let idData = Self.decodeBase64Url(idStr) {
          descriptors.append(ASAuthorizationPlatformPublicKeyCredentialDescriptor(credentialID: idData))
        }
      }
      if !descriptors.isEmpty {
        assertionRequest.allowedCredentials = descriptors
      }
    }

    let authController = ASAuthorizationController(authorizationRequests: [assertionRequest])
    authController.delegate = self
    authController.presentationContextProvider = self
    pendingResult = result
    controller = authController
    authController.performRequests()
  }

  /// Makes a passkey for an invited person's first sign-in and answers the
  /// W3C registration JSON the server takes.
  private func create(_ call: FlutterMethodCall, result: @escaping FlutterResult) {
    guard let args = call.arguments as? [String: Any],
          let requestJson = args["requestJson"] as? String,
          let requestData = requestJson.data(using: .utf8),
          let parsed = try? JSONSerialization.jsonObject(with: requestData) as? [String: Any],
          let rp = parsed["rp"] as? [String: Any],
          let rpId = rp["id"] as? String, !rpId.isEmpty,
          let user = parsed["user"] as? [String: Any],
          let userIdStr = user["id"] as? String,
          let userId = Self.decodeBase64Url(userIdStr),
          let userName = user["name"] as? String, !userName.isEmpty,
          let challengeStr = parsed["challenge"] as? String,
          let challengeData = Self.decodeBase64Url(challengeStr)
    else {
      result(FlutterError(code: "bad_arguments", message: "valid requestJson with rp, user and challenge is required", details: nil))
      return
    }
    if let previous = pendingResult {
      previous(nil)
      pendingResult = nil
    }
    controller = nil
    let provider = ASAuthorizationPlatformPublicKeyCredentialProvider(relyingPartyIdentifier: rpId)
    let request = provider.createCredentialRegistrationRequest(challenge: challengeData, name: userName, userID: userId)
    request.userVerificationPreference = .required
    let authController = ASAuthorizationController(authorizationRequests: [request])
    authController.delegate = self
    authController.presentationContextProvider = self
    pendingResult = result
    controller = authController
    authController.performRequests()
  }

  func presentationAnchor(for controller: ASAuthorizationController) -> ASPresentationAnchor {
    let scenes = UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }
    return scenes.flatMap { $0.windows }.first { $0.isKeyWindow } ?? ASPresentationAnchor()
  }

  func authorizationController(
    controller: ASAuthorizationController,
    didCompleteWithAuthorization authorization: ASAuthorization
  ) {
    DispatchQueue.main.async {
      let callback = self.pendingResult
      self.pendingResult = nil
      self.controller = nil
      if let registration = authorization.credential as? ASAuthorizationPlatformPublicKeyCredentialRegistration {
        guard let attestation = registration.rawAttestationObject else {
          callback?(FlutterError(code: "passkey_failed", message: "No attestation object.", details: nil))
          return
        }
        let credId = Self.encodeBase64Url(registration.credentialID)
        let payload: [String: Any] = [
          "id": credId,
          "rawId": credId,
          "type": "public-key",
          "response": [
            "clientDataJSON": Self.encodeBase64Url(registration.rawClientDataJSON),
            "attestationObject": Self.encodeBase64Url(attestation),
          ],
          "clientExtensionResults": ["credProps": ["rk": true]],
        ]
        guard let data = try? JSONSerialization.data(withJSONObject: payload),
              let json = String(data: data, encoding: .utf8)
        else {
          callback?(FlutterError(code: "passkey_failed", message: "Could not encode registration.", details: nil))
          return
        }
        callback?(json)
        return
      }
      guard let assertion = authorization.credential as? ASAuthorizationPlatformPublicKeyCredentialAssertion else {
        callback?(FlutterError(code: "passkey_failed", message: "Unexpected credential type.", details: nil))
        return
      }
      let credId = Self.encodeBase64Url(assertion.credentialID)
      var response: [String: Any] = [
        "clientDataJSON": Self.encodeBase64Url(assertion.rawClientDataJSON),
        "authenticatorData": Self.encodeBase64Url(assertion.rawAuthenticatorData),
        "signature": Self.encodeBase64Url(assertion.signature),
      ]
      if let userID = assertion.userID, !userID.isEmpty {
        response["userHandle"] = Self.encodeBase64Url(userID)
      }
      let payload: [String: Any] = [
        "id": credId,
        "rawId": credId,
        "type": "public-key",
        "response": response,
      ]
      guard let data = try? JSONSerialization.data(withJSONObject: payload),
            let json = String(data: data, encoding: .utf8)
      else {
        callback?(FlutterError(code: "passkey_failed", message: "Could not encode assertion.", details: nil))
        return
      }
      callback?(json)
    }
  }

  func authorizationController(controller: ASAuthorizationController, didCompleteWithError error: Error) {
    DispatchQueue.main.async {
      let callback = self.pendingResult
      self.pendingResult = nil
      self.controller = nil
      if let authError = error as? ASAuthorizationError, authError.code == .canceled {
        callback?(nil)
      } else {
        callback?(FlutterError(code: "passkey_failed", message: error.localizedDescription, details: nil))
      }
    }
  }

  private static func encodeBase64Url(_ data: Data) -> String {
    data.base64EncodedString()
      .replacingOccurrences(of: "+", with: "-")
      .replacingOccurrences(of: "/", with: "_")
      .replacingOccurrences(of: "=", with: "")
  }

  private static func decodeBase64Url(_ input: String) -> Data? {
    var base64 = input
      .replacingOccurrences(of: "-", with: "+")
      .replacingOccurrences(of: "_", with: "/")
    let rem = base64.count % 4
    if rem == 2 {
      base64 += "=="
    } else if rem == 3 {
      base64 += "="
    } else if rem == 1 {
      return nil
    }
    return Data(base64Encoded: base64)
  }
}

/// The channel org.neopbx.app/enrolment: QR code scanning via AVFoundation
/// (asking camera permission only on first use), `.enrolment` file picking,
/// and incoming `neopbx://enrol#...` deep links.
class EnrolmentPlugin: NSObject, FlutterPlugin, UIDocumentPickerDelegate {
  private static var sharedChannel: FlutterMethodChannel?
  private static var pendingInitialLink: String?
  private static let maxSetupFileBytes = 8192

  private var pendingFileResult: FlutterResult?

  static func register(with registrar: FlutterPluginRegistrar) {
    let channel = FlutterMethodChannel(name: "org.neopbx.app/enrolment", binaryMessenger: registrar.messenger())
    sharedChannel = channel
    registrar.addMethodCallDelegate(EnrolmentPlugin(), channel: channel)
  }

  @discardableResult
  static func deliver(url: URL) -> Bool {
    guard url.scheme?.lowercased() == "neopbx", url.host?.lowercased() == "enrol" || url.host?.lowercased() == "invite" else {
      return false
    }
    let raw = url.absoluteString
    let safe = raw.utf8.count > maxSetupFileBytes ? "neopbx://enrol#oversized" : raw
    if let channel = sharedChannel {
      DispatchQueue.main.async {
        channel.invokeMethod("onLink", arguments: safe)
      }
    } else {
      pendingInitialLink = safe
    }
    return true
  }

  func handle(_ call: FlutterMethodCall, result: @escaping FlutterResult) {
    switch call.method {
    case "scanQrCode":
      scanQrCode(result: result)
    case "pickSetupFile":
      pickSetupFile(result: result)
    case "takeInitialLink":
      let link = Self.pendingInitialLink
      Self.pendingInitialLink = nil
      result(link)
    default:
      result(FlutterMethodNotImplemented)
    }
  }

  private func topViewController() -> UIViewController? {
    let scenes = UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }
    var top = scenes.flatMap { $0.windows }.first { $0.isKeyWindow }?.rootViewController
    while let presented = top?.presentedViewController {
      top = presented
    }
    return top
  }

  private func scanQrCode(result: @escaping FlutterResult) {
    guard AVCaptureDevice.default(for: .video) != nil else {
      result(FlutterError(code: "camera_unavailable", message: nil, details: nil))
      return
    }
    switch AVCaptureDevice.authorizationStatus(for: .video) {
    case .authorized:
      presentScanner(result: result)
    case .notDetermined:
      AVCaptureDevice.requestAccess(for: .video) { granted in
        DispatchQueue.main.async {
          if granted {
            self.presentScanner(result: result)
          } else {
            result(FlutterError(code: "camera_denied", message: nil, details: nil))
          }
        }
      }
    case .denied, .restricted:
      result(FlutterError(code: "camera_denied", message: nil, details: nil))
    @unknown default:
      result(FlutterError(code: "camera_denied", message: nil, details: nil))
    }
  }

  private func presentScanner(result: @escaping FlutterResult) {
    guard let presenter = topViewController() else {
      result(FlutterError(code: "camera_unavailable", message: nil, details: nil))
      return
    }
    let scanner = QrScannerViewController { scanned in
      result(scanned)
    }
    scanner.modalPresentationStyle = .fullScreen
    presenter.present(scanner, animated: true)
  }

  private func pickSetupFile(result: @escaping FlutterResult) {
    guard let presenter = topViewController() else {
      result(FlutterError(code: "file_read_failed", message: "No presenter available.", details: nil))
      return
    }
    pendingFileResult?(nil)
    pendingFileResult = result
    let picker = UIDocumentPickerViewController(forOpeningContentTypes: [UTType.item], asCopy: true)
    picker.delegate = self
    picker.allowsMultipleSelection = false
    presenter.present(picker, animated: true)
  }

  func documentPicker(_ controller: UIDocumentPickerViewController, didPickDocumentsAt urls: [URL]) {
    let callback = pendingFileResult
    pendingFileResult = nil
    guard let url = urls.first else {
      callback?(nil)
      return
    }
    DispatchQueue.global(qos: .userInitiated).async {
      defer { try? FileManager.default.removeItem(at: url) }
      do {
        let attrs = try FileManager.default.attributesOfItem(atPath: url.path)
        if let size = attrs[.size] as? NSNumber, size.intValue > Self.maxSetupFileBytes {
          DispatchQueue.main.async {
            callback?(FlutterError(code: "file_too_large", message: "Setup file is too large.", details: nil))
          }
          return
        }
        let data = try Data(contentsOf: url)
        guard data.count <= Self.maxSetupFileBytes, let text = String(data: data, encoding: .utf8) else {
          DispatchQueue.main.async {
            callback?(FlutterError(code: "file_read_failed", message: "Setup file is not valid UTF-8.", details: nil))
          }
          return
        }
        DispatchQueue.main.async { callback?(text) }
      } catch {
        DispatchQueue.main.async {
          callback?(FlutterError(code: "file_read_failed", message: error.localizedDescription, details: nil))
        }
      }
    }
  }

  func documentPickerWasCancelled(_ controller: UIDocumentPickerViewController) {
    let callback = pendingFileResult
    pendingFileResult = nil
    callback?(nil)
  }
}

private final class QrScannerViewController: UIViewController, AVCaptureMetadataOutputObjectsDelegate {
  private let completion: (String?) -> Void
  private let session = AVCaptureSession()
  private var previewLayer: AVCaptureVideoPreviewLayer?
  private var finished = false

  init(completion: @escaping (String?) -> Void) {
    self.completion = completion
    super.init(nibName: nil, bundle: nil)
  }

  @available(*, unavailable)
  required init?(coder: NSCoder) {
    fatalError("init(coder:) has not been implemented")
  }

  override func viewDidLoad() {
    super.viewDidLoad()
    view.backgroundColor = .black

    guard let device = AVCaptureDevice.default(for: .video),
          let input = try? AVCaptureDeviceInput(device: device),
          session.canAddInput(input)
    else {
      finish(with: nil)
      return
    }
    session.addInput(input)

    let output = AVCaptureMetadataOutput()
    guard session.canAddOutput(output) else {
      finish(with: nil)
      return
    }
    session.addOutput(output)
    output.setMetadataObjectsDelegate(self, queue: DispatchQueue.main)
    output.metadataObjectTypes = [.qr]

    let layer = AVCaptureVideoPreviewLayer(session: session)
    layer.videoGravity = .resizeAspectFill
    layer.frame = view.bounds
    view.layer.addSublayer(layer)
    previewLayer = layer

    let cancelButton = UIButton(type: .system)
    cancelButton.setTitle(NSLocalizedString("Cancel", comment: ""), for: .normal)
    cancelButton.setTitleColor(.white, for: .normal)
    cancelButton.backgroundColor = UIColor.black.withAlphaComponent(0.6)
    cancelButton.layer.cornerRadius = 8
    cancelButton.contentEdgeInsets = UIEdgeInsets(top: 8, left: 14, bottom: 8, right: 14)
    cancelButton.translatesAutoresizingMaskIntoConstraints = false
    cancelButton.addTarget(self, action: #selector(cancelTapped), for: .touchUpInside)
    view.addSubview(cancelButton)
    NSLayoutConstraint.activate([
      cancelButton.topAnchor.constraint(equalTo: view.safeAreaLayoutGuide.topAnchor, constant: 16),
      cancelButton.trailingAnchor.constraint(equalTo: view.safeAreaLayoutGuide.trailingAnchor, constant: -16),
    ])

    DispatchQueue.global(qos: .userInitiated).async { [weak self] in
      self?.session.startRunning()
    }
  }

  override func viewDidLayoutSubviews() {
    super.viewDidLayoutSubviews()
    previewLayer?.frame = view.bounds
  }

  override func viewWillDisappear(_ animated: Bool) {
    super.viewWillDisappear(animated)
    if session.isRunning {
      DispatchQueue.global(qos: .userInitiated).async { [weak self] in
        self?.session.stopRunning()
      }
    }
  }

  @objc private func cancelTapped() {
    finish(with: nil)
  }

  func metadataOutput(
    _ output: AVCaptureMetadataOutput,
    didOutput metadataObjects: [AVMetadataObject],
    from connection: AVCaptureConnection
  ) {
    guard let readable = metadataObjects.first as? AVMetadataMachineReadableCodeObject,
          let value = readable.stringValue,
          !value.isEmpty
    else {
      return
    }
    finish(with: value)
  }

  private func finish(with value: String?) {
    guard !finished else { return }
    finished = true
    if session.isRunning {
      DispatchQueue.global(qos: .userInitiated).async { [weak self] in
        self?.session.stopRunning()
      }
    }
    dismiss(animated: true) { [completion] in
      completion(value)
    }
  }
}

/// Channels `org.neopbx.app/phone` and `org.neopbx.app/connectivity`:
/// emergency dialer handoff, country ISO code, device model and NWPathMonitor
/// network updates for SIP/ICE recovery.
class PhonePlatformPlugin: NSObject, FlutterPlugin, FlutterStreamHandler {
  private var monitor: NWPathMonitor?
  private let queue = DispatchQueue(label: "org.neopbx.app.connectivity")
  private var eventSink: FlutterEventSink?
  private var latestStatus = "unknown"

  static func register(with registrar: FlutterPluginRegistrar) {
    let instance = PhonePlatformPlugin()
    let method = FlutterMethodChannel(name: "org.neopbx.app/phone", binaryMessenger: registrar.messenger())
    registrar.addMethodCallDelegate(instance, channel: method)
    let events = FlutterEventChannel(name: "org.neopbx.app/connectivity", binaryMessenger: registrar.messenger())
    events.setStreamHandler(instance)
  }

  func handle(_ call: FlutterMethodCall, result: @escaping FlutterResult) {
    switch call.method {
    case "setBadge":
      // Missed calls, new voicemail and unread chat on the app's icon (#862).
      let count = max(0, ((call.arguments as? [String: Any])?["count"] as? Int) ?? 0)
      if #available(iOS 16.0, *) {
        UNUserNotificationCenter.current().setBadgeCount(count) { _ in }
      } else {
        UIApplication.shared.applicationIconBadgeNumber = count
      }
      result(nil)
    case "openDialer":
      guard let args = call.arguments as? [String: Any],
            let raw = args["number"] as? String
      else {
        result(false)
        return
      }
      let cleaned = raw.trimmingCharacters(in: .whitespacesAndNewlines)
      let allowed = CharacterSet(charactersIn: "+0123456789*#")
      let encoded = cleaned.addingPercentEncoding(withAllowedCharacters: allowed) ?? cleaned
      guard !encoded.isEmpty, let url = URL(string: "tel:\(encoded)") else {
        result(false)
        return
      }
      DispatchQueue.main.async {
        UIApplication.shared.open(url, options: [:]) { ok in
          result(ok)
        }
      }
    case "canDial":
      // A device that cannot open a tel link (an iPad without a linked
      // iPhone, an iPod) has no dialer for an emergency call (P158d (1))
      guard let url = URL(string: "tel:112") else {
        result(false)
        return
      }
      result(UIApplication.shared.canOpenURL(url))
    case "telephonyCountry":
      // iOS 16 and later give no carrier country (CTCarrier is deprecated).
      result(nil)
    case "timeZone":
      // Foundation keeps the zone it read first; read it anew so a zone the
      // phone took on landing counts (P95).
      NSTimeZone.resetSystemTimeZone()
      result(TimeZone.current.identifier)
    case "region":
      if #available(iOS 16.0, *) {
        result(Locale.current.region?.identifier.uppercased())
      } else {
        result(Locale.current.regionCode?.uppercased())
      }
    case "deviceModel":
      result(UIDevice.current.model)
    case "networkStatus":
      result(latestStatus)
    default:
      result(FlutterMethodNotImplemented)
    }
  }

  func onListen(withArguments arguments: Any?, eventSink events: @escaping FlutterEventSink) -> FlutterError? {
    eventSink = events
    let pathMonitor = NWPathMonitor()
    pathMonitor.pathUpdateHandler = { [weak self] path in
      let status = Self.classify(path: path)
      self?.latestStatus = status
      DispatchQueue.main.async {
        self?.eventSink?(status)
      }
    }
    pathMonitor.start(queue: queue)
    monitor = pathMonitor
    return nil
  }

  func onCancel(withArguments arguments: Any?) -> FlutterError? {
    monitor?.cancel()
    monitor = nil
    eventSink = nil
    return nil
  }

  private static func classify(path: NWPath) -> String {
    guard path.status == .satisfied else { return "none" }
    if path.usesInterfaceType(.wifi) { return "wifi" }
    if path.usesInterfaceType(.cellular) { return "cellular" }
    if path.usesInterfaceType(.wiredEthernet) { return "ethernet" }
    return "unknown"
  }
}

/// Channel `org.neopbx.app/clipboard`:
/// on resume, uses `UIPasteboard.general.detectPatterns(for:)` to detect a
/// probable phone number without reading clipboard contents or triggering the
/// iOS paste banner/permission sheet. Reads `UIPasteboard.general.string` only
/// on explicit user gesture (`readText`). Nothing is logged or persisted.
class DialClipboardPlugin: NSObject, FlutterPlugin {
  static func register(with registrar: FlutterPluginRegistrar) {
    let channel = FlutterMethodChannel(name: "org.neopbx.app/clipboard", binaryMessenger: registrar.messenger())
    registrar.addMethodCallDelegate(DialClipboardPlugin(), channel: channel)
  }

  func handle(_ call: FlutterMethodCall, result: @escaping FlutterResult) {
    switch call.method {
    case "probe":
      let lastSeenToken = (call.arguments as? [String: Any])?["lastSeenToken"] as? String
      let pasteboard = UIPasteboard.general
      let token = String(pasteboard.changeCount)
      if let lastSeenToken = lastSeenToken, lastSeenToken == token {
        result(["status": "unchanged", "token": token])
        return
      }
      guard pasteboard.hasStrings else {
        result(["status": "none", "token": token])
        return
      }
      let patterns: Set<PartialKeyPath<UIPasteboard.DetectedValues>> = [\UIPasteboard.DetectedValues.phoneNumbers]
      pasteboard.detectPatterns(for: patterns) { detection in
        DispatchQueue.main.async {
          switch detection {
          case .success(let matched) where matched.contains(\UIPasteboard.DetectedValues.phoneNumbers):
            result(["status": "probable_phone_number", "token": token])
          default:
            result(["status": "none", "token": token])
          }
        }
      }
    case "readText":
      result(UIPasteboard.general.string)
    default:
      result(FlutterMethodNotImplemented)
    }
  }
}

/// The channel org.neopbx.app/fax_scanner: VisionKit's document camera
/// (iOS 13 and later), which finds a page's edges, straightens it and takes
/// several pages in one go. `isSupported` is false where the device has no
/// camera for it (the simulator); the app then takes photos and crops them
/// itself. `scan` answers the pages as JPEG files in the temporary folder,
/// first page first, an empty list when the person cancelled, or `scan_failed`
/// when a page could not be kept. The app turns them into black and white and
/// deletes the files.
class FaxScannerPlugin: NSObject, FlutterPlugin, VNDocumentCameraViewControllerDelegate {
  private var pending: FlutterResult?

  static func register(with registrar: FlutterPluginRegistrar) {
    let channel = FlutterMethodChannel(name: "org.neopbx.app/fax_scanner", binaryMessenger: registrar.messenger())
    registrar.addMethodCallDelegate(FaxScannerPlugin(), channel: channel)
  }

  func handle(_ call: FlutterMethodCall, result: @escaping FlutterResult) {
    switch call.method {
    case "isSupported":
      result(VNDocumentCameraViewController.isSupported)
    case "scan":
      guard VNDocumentCameraViewController.isSupported else {
        result(FlutterError(code: "camera_unavailable", message: nil, details: nil))
        return
      }
      guard pending == nil, let top = topViewController() else {
        result(FlutterError(code: "busy", message: nil, details: nil))
        return
      }
      pending = result
      let camera = VNDocumentCameraViewController()
      camera.delegate = self
      top.present(camera, animated: true)
    default:
      result(FlutterMethodNotImplemented)
    }
  }

  private func topViewController() -> UIViewController? {
    let scenes = UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }
    var top = scenes.flatMap { $0.windows }.first { $0.isKeyWindow }?.rootViewController
    while let presented = top?.presentedViewController { top = presented }
    return top
  }

  private func finish(_ controller: VNDocumentCameraViewController, _ value: Any?) {
    controller.dismiss(animated: true)
    pending?(value)
    pending = nil
  }

  func documentCameraViewController(_ controller: VNDocumentCameraViewController, didFinishWith scan: VNDocumentCameraScan) {
    var files: [String] = []
    let dir = FileManager.default.temporaryDirectory.appendingPathComponent("fax-scan", isDirectory: true)
    try? FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
    for i in 0..<scan.pageCount {
      // The page as the camera straightened it; no location or other
      // metadata: the image is drawn again from its pixels.
      let url = dir.appendingPathComponent("\(UUID().uuidString).jpg")
      do {
        guard let data = scan.imageOfPage(at: i).jpegData(compressionQuality: 0.9) else {
          throw CocoaError(.fileWriteUnknown)
        }
        try data.write(to: url, options: [.completeFileProtection])
        files.append(url.path)
      } catch {
        // Never a fax with a page missing: the whole scan fails, and the app says so
        for file in files { try? FileManager.default.removeItem(atPath: file) }
        finish(controller, FlutterError(code: "scan_failed", message: nil, details: nil))
        return
      }
    }
    finish(controller, files)
  }

  func documentCameraViewControllerDidCancel(_ controller: VNDocumentCameraViewController) {
    finish(controller, [String]())
  }

  func documentCameraViewController(_ controller: VNDocumentCameraViewController, didFailWithError error: Error) {
    finish(controller, FlutterError(code: "scan_failed", message: nil, details: nil))
  }
}
