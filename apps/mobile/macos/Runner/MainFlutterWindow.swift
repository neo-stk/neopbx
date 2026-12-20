import Cocoa
import FlutterMacOS

class MainFlutterWindow: NSWindow {
  // Borderless at the screen edge it still takes the keyboard (typing a
  // name or number).
  override var canBecomeKey: Bool { true }
  override var canBecomeMain: Bool { true }

  // While the tray is there, closing the window asks the app, which keeps
  // it running in the tray or quits; Quit in the tray menu ends the app.
  override func performClose(_ sender: Any?) {
    if FaxWindowPlugin.wanted {
      FaxWindowPlugin.closeRequested()
      return
    }
    if DesktopWindowPlugin.closeToTray {
      DesktopWindowPlugin.closeRequested(self)
      return
    }
    super.performClose(sender)
  }

  override func close() {
    DesktopWindowPlugin.closed = true
    super.close()
  }

  override func sendEvent(_ event: NSEvent) {
    if !FaxWindowPlugin.wanted && event.type == .leftMouseDown {
      DesktopWindowPlugin.lastMouseDownEvent = event
    }
    super.sendEvent(event)
  }

  override func awakeFromNib() {
    if FaxWindowPlugin.wanted {
      awakeAsFaxWindow()
      return
    }
    let flutterViewController = FlutterViewController()
    self.contentViewController = flutterViewController
    self.styleMask.insert(.fullSizeContentView)
    self.titlebarAppearsTransparent = true
    self.titleVisibility = .hidden
    // A narrow, tall window: the strip and the content beside it (P87).
    self.setContentSize(NSSize(width: 416, height: 720))
    self.contentMinSize = NSSize(width: 416, height: 560)
    self.center()

    RegisterGeneratedPlugins(registry: flutterViewController)
    DesktopPlugins.register(with: flutterViewController)
    DesktopWindowPlugin.window = self

    super.awakeFromNib()

    // Started at sign-in (the launch agent passes --hidden): there, but not
    // in the way.
    if CommandLine.arguments.contains("--hidden") {
      DispatchQueue.main.async { self.miniaturize(nil) }
    }
  }

  /// The fax window's own process: hidden until the app shows a printout in it.
  private func awakeAsFaxWindow() {
    let project = FlutterDartProject()
    if let socket = FaxWindowPlugin.socket { project.dartEntrypointArguments = ["--fax-window", socket] }
    let flutterViewController = FlutterViewController(project: project)
    self.contentViewController = flutterViewController
    self.title = "NeoPBX Fax"
    self.styleMask = [.titled, .closable, .resizable]
    self.setContentSize(NSSize(width: 392, height: 720))
    self.contentMinSize = NSSize(width: 320, height: 440)
    self.collectionBehavior = [.moveToActiveSpace, .fullScreenAuxiliary]
    self.center()
    // Ordered in with the nib: unseen and untouchable until it is ordered out
    self.alphaValue = 0
    self.ignoresMouseEvents = true
    RegisterGeneratedPlugins(registry: flutterViewController)
    FaxWindowPlugin.register(with: flutterViewController.registrar(forPlugin: "NeoPbxFaxWindow"))
    FaxWindowPlugin.window = self
    super.awakeFromNib()
    DispatchQueue.main.async { self.orderOut(nil) }
  }
}
