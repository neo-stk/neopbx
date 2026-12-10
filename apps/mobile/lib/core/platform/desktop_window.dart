import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart';

/// How a system lets the desktop app sit at a screen edge.
enum DockMode {
  /// Windows: an app bar (`SHAppBarMessage`) that keeps its edge free of
  /// other windows.
  appBar,

  /// macOS: a borderless window over others on every Space. Nothing keeps
  /// the edge free: other windows can go under it.
  floating,

  /// X11: a dock window with a strut that keeps the edge free; the open
  /// column is a normal window, which every window manager gives the
  /// keyboard.
  x11Dock,

  /// Wayland with layer-shell (KDE Plasma, wlroots compositors): a layer
  /// surface with an exclusive zone.
  layerShell,

  /// No docking (GNOME on Wayland, or an unknown system): a normal narrow
  /// window.
  window,
}

/// What the system lets the window do.
@immutable
class DockCapabilities {
  const DockCapabilities(this.mode);

  /// Reads the runner's answer; anything unknown is a normal window.
  factory DockCapabilities.fromMap(Map<Object?, Object?>? raw) => DockCapabilities(switch (raw?['mode']) {
    'appBar' => DockMode.appBar,
    'floating' => DockMode.floating,
    'x11Dock' => DockMode.x11Dock,
    'layerShell' => DockMode.layerShell,
    _ => DockMode.window,
  });

  final DockMode mode;

  /// The window sits at an edge without a frame, over other windows.
  bool get docks => mode != DockMode.window;

  /// Other windows keep away from the strip.
  bool get reservesEdge => mode == DockMode.appBar || mode == DockMode.x11Dock || mode == DockMode.layerShell;

  @override
  bool operator ==(Object other) => other is DockCapabilities && other.mode == mode;

  @override
  int get hashCode => mode.hashCode;
}

enum DockEdge { left, right }

/// The desktop window at a screen edge: [dock] places it, [undock] gives it
/// back its frame.
abstract interface class DesktopWindow {
  Future<DockCapabilities> capabilities();

  /// Puts the window at [edge] of its screen, the full height of the screen
  /// and [width] logical pixels wide; [reserve] logical pixels of the edge
  /// are kept free of other windows where the system allows it. [focus]
  /// gives the window the keyboard (an open column).
  Future<void> dock({required DockEdge edge, required int width, required int reserve, required bool focus});

  Future<void> undock();

  /// Brings the window up and gives it the keyboard (from the tray or the
  /// shortcut).
  Future<void> show();

  /// Hides the window; the tray brings it back.
  Future<void> hide();

  /// While on, closing the window hides it: the tray is there to bring it
  /// back and to quit.
  Future<void> setCloseToTray(bool on);

  /// Ends the app, giving back the screen edge first.
  Future<void> quit();

  /// The small incoming-call window over other programs: [width] by
  /// [height] at the screen's lower corner on the strip's side, on top,
  /// without taking the keyboard from the program in front.
  Future<void> popup({required int width, required int height});

  /// Whether the window is on the screen (not hidden in the tray).
  Future<bool> visible();
}

/// [DesktopWindow] over `org.neopbx.app/desktop_window`, in the runners
/// (`windows/runner/desktop_window.cpp`, `linux/runner/desktop_window.cc`,
/// `macos/Runner/AppDelegate.swift`).
class PlatformDesktopWindow implements DesktopWindow {
  const PlatformDesktopWindow([MethodChannel? channel]) : _channel = channel ?? defaultChannel;

  static const defaultChannel = MethodChannel('org.neopbx.app/desktop_window');
  final MethodChannel _channel;

  @override
  Future<DockCapabilities> capabilities() async {
    try {
      return DockCapabilities.fromMap(await _channel.invokeMethod<Map<Object?, Object?>>('capabilities'));
    } on MissingPluginException {
      return const DockCapabilities(DockMode.window);
    } on PlatformException {
      return const DockCapabilities(DockMode.window);
    }
  }

  @override
  Future<void> dock({required DockEdge edge, required int width, required int reserve, required bool focus}) async {
    try {
      await _channel.invokeMethod<void>('dock', {
        'edge': edge.name,
        'width': width,
        'reserve': reserve,
        'focus': focus,
      });
    } on MissingPluginException {
      // A host without the runner's channel: the window stays as it is.
    }
  }

  @override
  Future<void> undock() => _call('undock');

  @override
  Future<void> show() => _call('show');

  @override
  Future<void> hide() => _call('hide');

  @override
  Future<void> setCloseToTray(bool on) => _call('closeToTray', on);

  @override
  Future<void> quit() => _call('quit');

  @override
  Future<void> popup({required int width, required int height}) =>
      _call('popup', {'width': width, 'height': height});

  @override
  Future<bool> visible() async {
    try {
      return await _channel.invokeMethod<bool>('visible') ?? true;
    } on MissingPluginException {
      return true;
    }
  }

  Future<void> _call(String method, [Object? args]) async {
    try {
      await _channel.invokeMethod<void>(method, args);
    } on MissingPluginException {
      // A host without the runner's channel: the window stays as it is.
    }
  }
}

/// A window that stays where it is: phones and tests.
class FixedDesktopWindow implements DesktopWindow {
  FixedDesktopWindow([this.caps = const DockCapabilities(DockMode.window)]);

  final DockCapabilities caps;
  final docks = <({DockEdge edge, int width, int reserve, bool focus})>[];
  int undocks = 0;

  @override
  Future<DockCapabilities> capabilities() async => caps;

  @override
  Future<void> dock({required DockEdge edge, required int width, required int reserve, required bool focus}) async =>
      docks.add((edge: edge, width: width, reserve: reserve, focus: focus));

  @override
  Future<void> undock() async => undocks++;

  /// What happened to the window, in order: show, hide, quit.
  final events = <String>[];
  bool closeToTray = false;

  @override
  Future<void> show() async {
    shown = true;
    events.add('show');
  }

  @override
  Future<void> hide() async {
    shown = false;
    events.add('hide');
  }

  @override
  Future<void> setCloseToTray(bool on) async => closeToTray = on;

  @override
  Future<void> quit() async => events.add('quit');

  /// Whether the window is on the screen: hide takes it off, show and
  /// popup put it on.
  bool shown = true;

  @override
  Future<void> popup({required int width, required int height}) async {
    shown = true;
    events.add('popup ${width}x$height');
  }

  @override
  Future<bool> visible() async => shown;
}
