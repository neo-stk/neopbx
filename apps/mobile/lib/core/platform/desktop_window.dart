import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart';

import '../logging/app_log.dart';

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

/// Window edges and corners for native resize drags on undecorated windows.
enum WindowResizeEdge { topLeft, top, topRight, left, right, bottomLeft, bottom, bottomRight }

/// One screen as the runner sees it, in the runner's units (Windows: the
/// virtual screen's pixels; macOS and Linux: points), [scale] runner units
/// per logical pixel of the app.
@immutable
class ScreenInfo {
  const ScreenInfo({required this.bounds, required this.work, this.scale = 1, this.primary = false});

  factory ScreenInfo.fromMap(Map<Object?, Object?> raw) {
    Rect rect(Object? v) {
      final l = (v as List<Object?>).cast<num>();
      return Rect.fromLTRB(l[0].toDouble(), l[1].toDouble(), l[2].toDouble(), l[3].toDouble());
    }

    return ScreenInfo(
      bounds: rect(raw['bounds']),
      work: rect(raw['work']),
      scale: (raw['scale'] as num?)?.toDouble() ?? 1,
      primary: raw['primary'] == true,
    );
  }

  /// The whole screen.
  final Rect bounds;

  /// The screen less the taskbar, the dock and the menu bar.
  final Rect work;
  final double scale;
  final bool primary;

  @override
  bool operator ==(Object other) =>
      other is ScreenInfo &&
      other.bounds == bounds &&
      other.work == work &&
      other.scale == scale &&
      other.primary == primary;

  @override
  int get hashCode => Object.hash(bounds, work, scale, primary);

  @override
  String toString() => 'ScreenInfo($bounds, work $work, x$scale${primary ? ', primary' : ''})';
}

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

  /// The screens, in the runner's units; empty where the system does not
  /// say where windows are (Wayland).
  Future<List<ScreenInfo>> screens();

  /// Where the pointer is, in the same units; null where unknown.
  Future<Offset?> pointer();

  /// The window's frame, in the same units.
  Future<Rect?> frame();

  Future<void> setFrame(Rect frame);

  /// Brings the window up and gives it the keyboard (from the tray or the
  /// shortcut).
  ///
  /// [activation] is the system's word that the person asked for it, by a click on a
  /// notification: Wayland raises no window without it.
  Future<void> show({String? activation});

  /// Hides the window; the tray brings it back.
  Future<void> hide();

  /// While on, closing the window hides it: the tray is there to bring it
  /// back and to quit.
  Future<void> setCloseToTray(bool on);

  /// The app is on its way out, or stays after all: a start that comes
  /// meanwhile opens the app once this one has ended.
  Future<void> setClosing(bool on);

  /// Ends the app, giving back the screen edge first. With [updating] an
  /// installer starts the app again: on Windows a start that comes meanwhile
  /// ends, since a program in use cannot be replaced.
  Future<void> quit({bool updating = false});

  /// The person closed the window while [setCloseToTray] is on: the app
  /// decides whether it keeps running in the tray or quits.
  Stream<void> get closeRequests;

  /// The small incoming-call window over other programs: [width] by
  /// [height] at the screen's lower corner on the strip's side, on top,
  /// without taking the keyboard from the program in front.
  Future<void> popup({required int width, required int height});

  /// Whether the window is on the screen (not hidden in the tray).
  Future<bool> visible();

  /// Begins an interactive move drag of the window.
  Future<void> startDrag();

  /// Begins an interactive resize drag from [edge] (Linux undecorated windows).
  Future<void> startResize(WindowResizeEdge edge);

  /// Minimizes the window.
  Future<void> minimize();

  /// Maximizes the window, or restores it if already maximized.
  Future<void> toggleMaximize();

  /// Requests that the window close, respecting close-to-tray and log flushing.
  Future<void> closeWindow();

  /// Whether the window is currently maximized.
  Future<bool> isMaximized();
}

/// [DesktopWindow] over `org.neopbx.app/desktop_window`, in the runners
/// (`windows/runner/desktop_window.cpp`, `linux/runner/desktop_window.cc`,
/// `macos/Runner/AppDelegate.swift`).
class PlatformDesktopWindow implements DesktopWindow {
  PlatformDesktopWindow([MethodChannel? channel]) : _channel = channel ?? defaultChannel {
    _channel.setMethodCallHandler((call) async {
      // Answered at once: the runner hides the window itself only when
      // nobody answers.
      if (call.method == 'onClose') _closes.add(null);
      // A close without the tray quits: what the log still holds goes to its
      // file first (the runner closes after the answer, or after 1.5 s). The
      // log stays on: the app may stay, for an emergency call or a question.
      if (call.method == 'beforeQuit') await appLog?.flush(limit: const Duration(milliseconds: 500));
    });
  }

  static const defaultChannel = MethodChannel('org.neopbx.app/desktop_window');
  final MethodChannel _channel;
  final _closes = StreamController<void>.broadcast();

  @override
  Stream<void> get closeRequests => _closes.stream;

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
  Future<void> show({String? activation}) => _call('show', activation);

  @override
  Future<void> hide() => _call('hide');

  @override
  Future<void> setCloseToTray(bool on) => _call('closeToTray', on);

  @override
  Future<void> setClosing(bool on) => _call('closing', on);

  @override
  Future<void> quit({bool updating = false}) async {
    await (updating && defaultTargetPlatform == TargetPlatform.windows ? _call('closing', 'update') : setClosing(true));
    // What the log still holds goes to its file first, briefly.
    await appLog?.close();
    await _call('quit');
  }

  @override
  Future<void> popup({required int width, required int height}) => _call('popup', {'width': width, 'height': height});

  @override
  Future<bool> visible() async {
    try {
      return await _channel.invokeMethod<bool>('visible') ?? true;
    } on MissingPluginException {
      return true;
    }
  }

  @override
  Future<void> startDrag() => _call('startDrag');

  @override
  Future<void> startResize(WindowResizeEdge edge) => _call('startResize', edge.name);

  @override
  Future<void> minimize() => _call('minimize');

  @override
  Future<void> toggleMaximize() => _call('toggleMaximize');

  @override
  Future<void> closeWindow() => _call('closeWindow');

  @override
  Future<bool> isMaximized() async {
    try {
      return await _channel.invokeMethod<bool>('isMaximized') ?? false;
    } on MissingPluginException {
      return false;
    } on PlatformException {
      return false;
    }
  }

  Future<void> _call(String method, [Object? args]) async {
    try {
      await _channel.invokeMethod<void>(method, args);
    } on MissingPluginException {
      // A host without the runner's channel: the window stays as it is.
    }
  }

  @override
  Future<List<ScreenInfo>> screens() async {
    try {
      final raw = await _channel.invokeMethod<List<Object?>>('screens') ?? const [];
      return [for (final s in raw) ScreenInfo.fromMap(s! as Map<Object?, Object?>)];
    } on MissingPluginException {
      return const [];
    } on PlatformException {
      return const [];
    }
  }

  @override
  Future<Offset?> pointer() async {
    try {
      final p = (await _channel.invokeMethod<List<Object?>>('pointer'))?.cast<num>();
      return p == null || p.length < 2 ? null : Offset(p[0].toDouble(), p[1].toDouble());
    } on MissingPluginException {
      return null;
    } on PlatformException {
      return null;
    }
  }

  @override
  Future<Rect?> frame() async {
    try {
      final r = (await _channel.invokeMethod<List<Object?>>('frame'))?.cast<num>();
      return r == null || r.length < 4
          ? null
          : Rect.fromLTRB(r[0].toDouble(), r[1].toDouble(), r[2].toDouble(), r[3].toDouble());
    } on MissingPluginException {
      return null;
    } on PlatformException {
      return null;
    }
  }

  @override
  Future<void> setFrame(Rect frame) async {
    try {
      await _channel.invokeMethod<void>('setFrame', {
        'left': frame.left.round(),
        'top': frame.top.round(),
        'right': frame.right.round(),
        'bottom': frame.bottom.round(),
      });
    } on MissingPluginException {
      // As above.
    }
  }
}

/// A window that stays where it is: phones and tests.
class FixedDesktopWindow implements DesktopWindow {
  FixedDesktopWindow([this.caps = const DockCapabilities(DockMode.window), this.screenList = const [], this.at]);

  final DockCapabilities caps;
  final List<ScreenInfo> screenList;
  final _closes = StreamController<void>.broadcast();

  /// The person clicks the window's close button.
  void close() => _closes.add(null);

  @override
  Stream<void> get closeRequests => _closes.stream;
  final docks = <({DockEdge edge, int width, int reserve, bool focus})>[];
  int undocks = 0;

  /// The window's frame; every [setFrame] lands here.
  Rect? at;
  final frames = <Rect>[];
  Offset? pointerAt;

  @override
  Future<List<ScreenInfo>> screens() async => screenList;

  @override
  Future<Offset?> pointer() async => pointerAt;

  @override
  Future<Rect?> frame() async => at;

  @override
  Future<void> setFrame(Rect frame) async {
    at = frame;
    frames.add(frame);
  }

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
  Future<void> show({String? activation}) async {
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

  bool closing = false;

  /// Every [setClosing], in order.
  final closings = <bool>[];

  /// The last [quit] was for an update.
  bool updating = false;

  @override
  Future<void> setClosing(bool on) async {
    closing = on;
    closings.add(on);
  }

  @override
  Future<void> quit({bool updating = false}) async {
    events.add('quit');
    this.updating = updating;
  }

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

  /// Whether the window is maximized; toggled by [toggleMaximize].
  bool maximized = false;

  @override
  Future<void> startDrag() async => events.add('startDrag');

  @override
  Future<void> startResize(WindowResizeEdge edge) async => events.add('startResize ${edge.name}');

  @override
  Future<void> minimize() async => events.add('minimize');

  @override
  Future<void> toggleMaximize() async {
    maximized = !maximized;
    events.add('toggleMaximize');
  }

  @override
  Future<void> closeWindow() async => events.add('closeWindow');

  @override
  Future<bool> isMaximized() async => maximized;
}
