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

  override func awakeFromNib() {
    let flutterViewController = FlutterViewController()
    self.contentViewController = flutterViewController
    // A narrow, tall window: the strip and the content beside it (P87).
    self.setContentSize(NSSize(width: 416, height: 720))
    self.contentMinSize = NSSize(width: 416, height: 480)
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
}
