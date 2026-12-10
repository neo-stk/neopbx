import Cocoa
import FlutterMacOS

class MainFlutterWindow: NSWindow {
  // Borderless at the screen edge it still takes the keyboard (typing a
  // name or number).
  override var canBecomeKey: Bool { true }
  override var canBecomeMain: Bool { true }

  // While the tray is there, closing the window hides it; Quit in the tray
  // menu ends the app.
  override func close() {
    if DesktopWindowPlugin.closeToTray {
      orderOut(nil)
      return
    }
    super.close()
  }

  override func awakeFromNib() {
    let flutterViewController = FlutterViewController()
    self.contentViewController = flutterViewController
    // A narrow, tall window like a phone standing on the screen.
    self.setContentSize(NSSize(width: 400, height: 760))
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
