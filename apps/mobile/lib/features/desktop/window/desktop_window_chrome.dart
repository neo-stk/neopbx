import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:flutter/gestures.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';

import '../../../core/platform/desktop_platform.dart';
import '../../../core/platform/desktop_window.dart';
import '../../../design/design.dart';
import '../../../l10n/l10n.dart';
import '../strip/strip_state.dart';

/// Height of the integrated top drag strip on Windows and Linux.
const desktopWindowBarHeight = 32.0;

/// Top clearance above the sidebar logo and drag strip height on macOS for the native traffic lights.
const desktopMacTrafficLightHeight = 28.0;

/// Tracks whether the desktop main window is currently maximized.
final windowMaximizedProvider = NotifierProvider<WindowMaximizedNotifier, bool>(WindowMaximizedNotifier.new);

class WindowMaximizedNotifier extends Notifier<bool> {
  @override
  bool build() => false;

  Future<void> refresh() async {
    if (!isDesktopPlatform) return;
    final maximized = await ref.read(desktopWindowProvider).isMaximized();
    if (ref.mounted && state != maximized) state = maximized;
  }

  Future<void> toggle() async {
    if (!isDesktopPlatform) return;
    final window = ref.read(desktopWindowProvider);
    await window.toggleMaximize();
    final maximized = await window.isMaximized();
    if (ref.mounted) state = maximized;
  }
}

/// A region that starts a native window move drag on pan and toggles maximize on double-click.
class DesktopWindowDragArea extends ConsumerWidget {
  const DesktopWindowDragArea({super.key, this.child});

  final Widget? child;

  @override
  Widget build(BuildContext context, WidgetRef ref) => GestureDetector(
    behavior: HitTestBehavior.opaque,
    onPanStart: (_) => unawaited(ref.read(desktopWindowProvider).startDrag()),
    onDoubleTap: () => unawaited(ref.read(windowMaximizedProvider.notifier).toggle()),
    child: child,
  );
}

/// Seamless, borderless integrated top strip for desktop windows: drag area across Windows, Linux,
/// and macOS, with top-right minimize, maximize/restore, and close caption buttons on Windows and Linux.
class DesktopWindowBar extends ConsumerWidget {
  const DesktopWindowBar({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    if (!isDesktopPlatform) return const SizedBox.shrink();
    final mac = defaultTargetPlatform == TargetPlatform.macOS;
    final maximized = ref.watch(windowMaximizedProvider);
    final window = ref.read(desktopWindowProvider);
    return SizedBox(
      key: const ValueKey('desktop-window-bar'),
      height: mac ? desktopMacTrafficLightHeight : desktopWindowBarHeight,
      child: ColoredBox(
        color: context.neo.bg,
        child: Directionality(
          textDirection: TextDirection.ltr,
          child: LayoutBuilder(
            builder: (context, constraints) {
              final showButtons = !mac && constraints.maxWidth >= 120;
              return Row(
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: [
                  const Expanded(
                    child: DesktopWindowDragArea(key: ValueKey('desktop-window-drag'), child: SizedBox.expand()),
                  ),
                  if (showButtons) ...[
                    _CaptionButton(
                      key: const ValueKey('window-minimize'),
                      glyph: _CaptionGlyph.minimize,
                      semanticLabel: context.l10n.desktopWindowMinimize,
                      onPressed: () => unawaited(window.minimize()),
                    ),
                    _CaptionButton(
                      key: const ValueKey('window-maximize'),
                      glyph: maximized ? _CaptionGlyph.restore : _CaptionGlyph.maximize,
                      semanticLabel: maximized ? context.l10n.desktopWindowRestore : context.l10n.desktopWindowMaximize,
                      onPressed: () => unawaited(ref.read(windowMaximizedProvider.notifier).toggle()),
                    ),
                    _CaptionButton(
                      key: const ValueKey('window-close'),
                      glyph: _CaptionGlyph.close,
                      semanticLabel: context.l10n.close,
                      destructive: true,
                      onPressed: () => unawaited(window.closeWindow()),
                    ),
                  ],
                ],
              );
            },
          ),
        ),
      ),
    );
  }
}

/// Wraps an undocked desktop window to keep maximize state synced on window metric changes, and on
/// Linux renders a 1 px hairline outer border and edge resize handles while restored.
class DesktopWindowFrame extends ConsumerStatefulWidget {
  const DesktopWindowFrame({required this.child, super.key, this.enabled = true});

  final Widget child;
  final bool enabled;

  @override
  ConsumerState<DesktopWindowFrame> createState() => _DesktopWindowFrameState();
}

class _DesktopWindowFrameState extends ConsumerState<DesktopWindowFrame> with WidgetsBindingObserver {
  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
    if (widget.enabled && isDesktopPlatform) {
      Future.microtask(() {
        if (mounted) unawaited(ref.read(windowMaximizedProvider.notifier).refresh());
      });
    }
  }

  @override
  void didUpdateWidget(DesktopWindowFrame oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (widget.enabled && !oldWidget.enabled && isDesktopPlatform) {
      Future.microtask(() {
        if (mounted) unawaited(ref.read(windowMaximizedProvider.notifier).refresh());
      });
    }
  }

  @override
  void didChangeMetrics() {
    if (widget.enabled && isDesktopPlatform) {
      unawaited(ref.read(windowMaximizedProvider.notifier).refresh());
    }
  }

  @override
  void dispose() {
    WidgetsBinding.instance.removeObserver(this);
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    if (!widget.enabled || !isDesktopPlatform) return widget.child;
    final maximized = ref.watch(windowMaximizedProvider);
    if (defaultTargetPlatform != TargetPlatform.linux || maximized) {
      return widget.child;
    }
    return DecoratedBox(
      key: const ValueKey('linux-window-border'),
      position: DecorationPosition.foreground,
      decoration: BoxDecoration(border: Border.all(color: context.neo.line)),
      child: Stack(
        fit: StackFit.passthrough,
        children: [
          widget.child,
          const Positioned(
            top: 0,
            left: 8,
            right: 4,
            height: 4,
            child: _ResizeHandle(edge: WindowResizeEdge.top, cursor: SystemMouseCursors.resizeUpDown),
          ),
          const Positioned(
            bottom: 0,
            left: 8,
            right: 8,
            height: 4,
            child: _ResizeHandle(edge: WindowResizeEdge.bottom, cursor: SystemMouseCursors.resizeUpDown),
          ),
          const Positioned(
            left: 0,
            top: 8,
            bottom: 8,
            width: 4,
            child: _ResizeHandle(edge: WindowResizeEdge.left, cursor: SystemMouseCursors.resizeLeftRight),
          ),
          const Positioned(
            right: 0,
            top: 4,
            bottom: 8,
            width: 4,
            child: _ResizeHandle(edge: WindowResizeEdge.right, cursor: SystemMouseCursors.resizeLeftRight),
          ),
          const Positioned(
            top: 0,
            left: 0,
            width: 8,
            height: 8,
            child: _ResizeHandle(edge: WindowResizeEdge.topLeft, cursor: SystemMouseCursors.resizeUpLeftDownRight),
          ),
          const Positioned(
            top: 0,
            right: 0,
            width: 4,
            height: 4,
            child: _ResizeHandle(edge: WindowResizeEdge.topRight, cursor: SystemMouseCursors.resizeUpRightDownLeft),
          ),
          const Positioned(
            bottom: 0,
            left: 0,
            width: 8,
            height: 8,
            child: _ResizeHandle(edge: WindowResizeEdge.bottomLeft, cursor: SystemMouseCursors.resizeUpRightDownLeft),
          ),
          const Positioned(
            bottom: 0,
            right: 0,
            width: 8,
            height: 8,
            child: _ResizeHandle(edge: WindowResizeEdge.bottomRight, cursor: SystemMouseCursors.resizeUpLeftDownRight),
          ),
        ],
      ),
    );
  }
}

/// Wraps a standalone full-window desktop route with [DesktopWindowFrame] and [DesktopWindowBar]
/// when not docked. Passes [child] through untouched on mobile and when docked.
class DesktopWindowPage extends ConsumerWidget {
  const DesktopWindowPage({required this.child, super.key, this.forceChrome = false});

  final Widget child;
  final bool forceChrome;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    if (!isDesktopPlatform) return child;
    final showChrome = forceChrome || !ref.watch(stripDockedProvider);
    if (!showChrome) return child;
    return DesktopWindowFrame(
      child: ColoredBox(
        color: context.neo.bg,
        child: Column(
          children: [
            const DesktopWindowBar(),
            Expanded(child: child),
          ],
        ),
      ),
    );
  }
}

class _ResizeHandle extends ConsumerWidget {
  const _ResizeHandle({required this.edge, required this.cursor});

  final WindowResizeEdge edge;
  final MouseCursor cursor;

  @override
  Widget build(BuildContext context, WidgetRef ref) => MouseRegion(
    cursor: cursor,
    child: Listener(
      behavior: HitTestBehavior.opaque,
      onPointerDown: (event) {
        if (event.buttons == kPrimaryMouseButton) {
          unawaited(ref.read(desktopWindowProvider).startResize(edge));
        }
      },
    ),
  );
}

enum _CaptionGlyph { minimize, maximize, restore, close }

class _CaptionButton extends StatefulWidget {
  const _CaptionButton({
    required this.glyph,
    required this.semanticLabel,
    required this.onPressed,
    super.key,
    this.destructive = false,
  });

  final _CaptionGlyph glyph;
  final String semanticLabel;
  final VoidCallback onPressed;
  final bool destructive;

  @override
  State<_CaptionButton> createState() => _CaptionButtonState();
}

class _CaptionButtonState extends State<_CaptionButton> {
  bool _hovered = false;
  bool _pressed = false;

  @override
  Widget build(BuildContext context) {
    final c = context.neo;
    final dark = c.brightness == Brightness.dark;
    final Color background;
    final Color foreground;
    if (widget.destructive) {
      if (_pressed) {
        background = c.red;
        foreground = c.onRed;
      } else if (_hovered) {
        background = c.red.withValues(alpha: dark ? 0.22 : 0.14);
        foreground = c.red;
      } else {
        background = Colors.transparent;
        foreground = c.ink2;
      }
    } else {
      if (_pressed) {
        background = c.pressed;
        foreground = c.ink;
      } else if (_hovered) {
        background = c.hover;
        foreground = c.ink;
      } else {
        background = Colors.transparent;
        foreground = c.ink2;
      }
    }
    return Semantics(
      container: true,
      button: true,
      label: widget.semanticLabel,
      onTap: widget.onPressed,
      child: MouseRegion(
        cursor: SystemMouseCursors.basic,
        onEnter: (_) => setState(() => _hovered = true),
        onExit: (_) => setState(() {
          _hovered = false;
          _pressed = false;
        }),
        child: GestureDetector(
          behavior: HitTestBehavior.opaque,
          excludeFromSemantics: true,
          onTapDown: (_) => setState(() => _pressed = true),
          onTapUp: (_) => setState(() => _pressed = false),
          onTapCancel: () => setState(() => _pressed = false),
          onTap: widget.onPressed,
          child: ColoredBox(
            color: background,
            child: SizedBox(
              width: 40,
              height: desktopWindowBarHeight,
              child: CustomPaint(painter: _CaptionGlyphPainter(widget.glyph, foreground)),
            ),
          ),
        ),
      ),
    );
  }
}

class _CaptionGlyphPainter extends CustomPainter {
  const _CaptionGlyphPainter(this.glyph, this.color);

  final _CaptionGlyph glyph;
  final Color color;

  @override
  void paint(Canvas canvas, Size size) {
    final paint = Paint()
      ..color = color
      ..style = PaintingStyle.stroke
      ..strokeWidth = 1.1
      ..strokeCap = StrokeCap.square;
    final cx = size.width / 2;
    final cy = size.height / 2;
    switch (glyph) {
      case _CaptionGlyph.minimize:
        final y = cy.roundToDouble() + 0.5;
        canvas.drawLine(Offset(cx - 5, y), Offset(cx + 5, y), paint);
      case _CaptionGlyph.maximize:
        final rect = Rect.fromCenter(center: Offset(cx, cy), width: 9, height: 9);
        canvas.drawRect(rect, paint);
      case _CaptionGlyph.restore:
        final front = Rect.fromLTWH(cx - 4.5, cy - 2.5, 7, 7);
        canvas.drawRect(front, paint);
        final back = Path()
          ..moveTo(cx - 2.5, cy - 2.5)
          ..lineTo(cx - 2.5, cy - 4.5)
          ..lineTo(cx + 4.5, cy - 4.5)
          ..lineTo(cx + 4.5, cy + 2.5)
          ..lineTo(cx + 2.5, cy + 2.5);
        canvas.drawPath(back, paint);
      case _CaptionGlyph.close:
        paint.strokeCap = StrokeCap.round;
        canvas
          ..drawLine(Offset(cx - 4.5, cy - 4.5), Offset(cx + 4.5, cy + 4.5), paint)
          ..drawLine(Offset(cx + 4.5, cy - 4.5), Offset(cx - 4.5, cy + 4.5), paint);
    }
  }

  @override
  bool shouldRepaint(_CaptionGlyphPainter oldDelegate) => oldDelegate.glyph != glyph || oldDelegate.color != color;
}
