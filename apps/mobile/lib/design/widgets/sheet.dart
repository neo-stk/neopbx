import 'dart:math' as math;

import 'package:flutter/services.dart';
import 'package:material_ui/material_ui.dart';

import '../icons.dart';
import '../layout.dart';
import '../theme.dart';
import 'buttons.dart';

/// The one sheet of the design, for transfer, add a person, move this call,
/// audio, status, phone system, keypad and reply: a title, rows with
/// hairlines, and one primary action in ink at the bottom right.
///
/// On a phone it rises from the bottom over a scrim and its actions take the
/// full width; on a tablet it is a popover next to the control that opened it.
class NeoSheet extends StatelessWidget {
  const NeoSheet({
    required this.title,
    required this.body,
    super.key,
    this.actions = const [],
    this.bottom = true,
    this.scrollable = true,
    this.flat = false,
  });

  final String title;
  final Widget body;

  /// Secondary actions first, the primary one last.
  final List<Widget> actions;

  /// A bottom sheet (grabber, full-width actions) rather than a popover.
  final bool bottom;

  /// The body scrolls inside the sheet (false for a body with its own list).
  final bool scrollable;

  /// A line around it and no shadow.
  final bool flat;

  @override
  Widget build(BuildContext context) {
    final c = context.neo;
    final close = MaterialLocalizations.of(context).closeButtonTooltip;
    return Semantics(
      scopesRoute: true,
      namesRoute: true,
      explicitChildNodes: true,
      label: title,
      child: Material(
        type: MaterialType.transparency,
        child: Container(
          decoration: BoxDecoration(
            color: c.raised,
            boxShadow: flat ? null : [c.shadow],
            borderRadius: bottom
                ? const BorderRadius.vertical(top: Radius.circular(NeoRadius.l))
                : BorderRadius.circular(NeoRadius.l),
            border: bottom ? null : Border.all(color: c.line),
          ),
          padding: EdgeInsetsDirectional.fromSTEB(
            bottom ? NeoSpace.s5 : NeoSpace.s4,
            NeoSpace.s2,
            bottom ? NeoSpace.s5 : NeoSpace.s4,
            (bottom ? NeoSpace.s5 : NeoSpace.s4) + (bottom ? MediaQuery.viewPaddingOf(context).bottom : 0),
          ),
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              if (bottom)
                Center(
                  child: Container(
                    width: 36,
                    height: 4,
                    margin: const EdgeInsets.only(bottom: NeoSpace.s1),
                    decoration: BoxDecoration(color: c.lineStrong, borderRadius: BorderRadius.circular(2)),
                  ),
                ),
              ConstrainedBox(
                constraints: const BoxConstraints(minHeight: 52),
                child: Row(
                  children: [
                    Expanded(
                      child: Semantics(
                        header: true,
                        child: Text(
                          title,
                          maxLines: 2,
                          overflow: TextOverflow.ellipsis,
                          style: NeoText.rowTitle.copyWith(color: c.ink, fontWeight: FontWeight.w600),
                        ),
                      ),
                    ),
                    Transform.translate(
                      offset: Offset((Directionality.of(context) == TextDirection.rtl ? -1 : 1) * NeoSpace.s3, 0),
                      child: NeoIconButton(
                        icon: NeoIcons.close,
                        label: close,
                        color: c.ink2,
                        onPressed: () => Navigator.of(context).maybePop(),
                      ),
                    ),
                  ],
                ),
              ),
              Flexible(child: scrollable ? SingleChildScrollView(child: body) : body),
              if (actions.isNotEmpty)
                Padding(
                  padding: const EdgeInsets.only(top: NeoSpace.s4),
                  child: bottom
                      ? Row(
                          children: [
                            for (var i = 0; i < actions.length; i++) ...[
                              if (i > 0) const SizedBox(width: NeoSpace.s2),
                              Expanded(child: actions[i]),
                            ],
                          ],
                        )
                      : Wrap(
                          alignment: WrapAlignment.end,
                          spacing: NeoSpace.s2,
                          runSpacing: NeoSpace.s2,
                          children: actions,
                        ),
                ),
            ],
          ),
        ),
      ),
    );
  }
}

/// Opens a sheet: a bottom sheet on a phone, a popover next to [anchor] on a
/// tablet, [below] it and ending with it for a choice at the end of a row.
/// [builder] gets whether it is a bottom sheet.
Future<T?> showNeoSheet<T>({
  required BuildContext context,
  required Widget Function(BuildContext context, bool bottom) builder,
  BuildContext? anchor,
  bool below = false,
}) {
  final c = context.neo;
  final reduce = context.reduceMotion;
  final duration = reduce ? Duration.zero : NeoMotion.sheet;
  if (!NeoLayout.of(context).isTablet) {
    return showModalBottomSheet<T>(
      context: context,
      isScrollControlled: true,
      useSafeArea: true,
      backgroundColor: Colors.transparent,
      elevation: 0,
      barrierColor: c.scrim,
      constraints: BoxConstraints(maxHeight: MediaQuery.sizeOf(context).height * 0.86),
      sheetAnimationStyle: AnimationStyle(duration: duration, reverseDuration: duration, curve: NeoMotion.easeOut),
      builder: (context) => Padding(
        padding: EdgeInsets.only(bottom: MediaQuery.viewInsetsOf(context).bottom),
        child: builder(context, true),
      ),
    );
  }
  // The navigator's own context has no overlay above it: the app's questions at closing and quitting use it
  final over = Overlay.maybeOf(context) ?? Navigator.of(context).overlay!;
  final overlay = over.context.findRenderObject()! as RenderBox;
  Rect? anchorRect;
  final box = anchor?.findRenderObject();
  if (box is RenderBox && box.hasSize) {
    anchorRect = box.localToGlobal(Offset.zero, ancestor: overlay) & box.size;
  }
  return showGeneralDialog<T>(
    context: context,
    barrierDismissible: true,
    barrierLabel: MaterialLocalizations.of(context).modalBarrierDismissLabel,
    barrierColor: Colors.transparent,
    transitionDuration: duration,
    pageBuilder: (context, animation, secondary) =>
        _Popover(anchor: anchorRect, below: below, area: overlay.size, child: builder(context, false)),
    transitionBuilder: (context, animation, secondary, child) => FadeTransition(
      opacity: CurvedAnimation(parent: animation, curve: NeoMotion.easeOut),
      child: ScaleTransition(
        scale: Tween(begin: 0.97, end: 1.0).animate(CurvedAnimation(parent: animation, curve: NeoMotion.easeOut)),
        child: child,
      ),
    ),
  );
}

/// What a popover over a running call leaves free: it stands beside [keys],
/// or over the upper part of [page] and never under the top of [hangUp].
typedef KeptFree = ({Rect page, Rect keys, Rect hangUp});

/// Opens a popover beside a running call. The call under it stays in use:
/// Hang up works with the first click, which also closes the popover. A press
/// on [anchor] is its own, so the control that opened it can close it. Tab
/// goes on from the popover to [next].
Future<void> showNeoSheetBesideCall({
  required BuildContext context,
  required BuildContext anchor,
  required KeptFree? Function() free,
  required FocusNode next,
  required WidgetBuilder builder,
}) => Navigator.of(context).push(_BesideCallRoute(anchor: anchor, free: free, next: next, builder: builder));

class _BesideCallRoute extends PopupRoute<void> {
  _BesideCallRoute({required this.anchor, required this.free, required this.next, required this.builder});

  final BuildContext anchor;
  final KeptFree? Function() free;
  final FocusNode next;
  final WidgetBuilder builder;

  @override
  Color? get barrierColor => null;

  /// Escape closes it.
  @override
  bool get barrierDismissible => true;

  @override
  String? get barrierLabel => null;

  @override
  Duration get transitionDuration => Duration.zero;

  @override
  Widget buildModalBarrier() => Listener(
    behavior: HitTestBehavior.translucent,
    onPointerDown: (event) {
      final box = anchor.mounted ? anchor.findRenderObject() : null;
      if (box is RenderBox && box.hasSize && (Offset.zero & box.size).contains(box.globalToLocal(event.position))) {
        return;
      }
      if (isCurrent) navigator?.pop();
    },
  );

  @override
  Widget buildPage(BuildContext context, Animation<double> animation, Animation<double> secondary) =>
      FocusTraversalGroup(
        policy: _ThenOut(next),
        child: _BesideCall(
          free: free,
          child: Builder(builder: builder),
        ),
      );
}

/// Through the popover, then out of it to [out].
class _ThenOut extends ReadingOrderTraversalPolicy {
  _ThenOut(this.out);

  final FocusNode out;

  @override
  bool next(FocusNode currentNode) {
    if (currentNode != findLastFocus(currentNode, ignoreCurrentFocus: true) || out.context == null) {
      return super.next(currentNode);
    }
    out.requestFocus();
    return true;
  }
}

class _BesideCall extends StatefulWidget {
  const _BesideCall({required this.free, required this.child});

  final KeptFree? Function() free;
  final Widget child;

  @override
  State<_BesideCall> createState() => _BesideCallState();
}

class _BesideCallState extends State<_BesideCall> {
  late KeptFree? _free = widget.free();
  Size? _size;

  @override
  void initState() {
    super.initState();
    HardwareKeyboard.instance.addHandler(_escape);
  }

  @override
  void dispose() {
    HardwareKeyboard.instance.removeHandler(_escape);
    super.dispose();
  }

  /// Escape closes it from the call too, where Tab goes on to; inside it the
  /// route does.
  bool _escape(KeyEvent event) {
    if (event is! KeyDownEvent || event.logicalKey != LogicalKeyboardKey.escape) return false;
    final route = ModalRoute.of(context);
    if (route == null || !route.isCurrent || FocusScope.of(context).hasFocus) return false;
    Navigator.of(context).pop();
    return true;
  }

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    final size = MediaQuery.sizeOf(context);
    if (_size != null && _size != size) {
      // The window changed: the call under it is laid out in this frame
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (mounted) setState(() => _free = widget.free());
      });
    }
    _size = size;
  }

  @override
  Widget build(BuildContext context) =>
      CustomSingleChildLayout(delegate: _BesideCallLayout(_free, MediaQuery.paddingOf(context)), child: widget.child);
}

class _BesideCallLayout extends SingleChildLayoutDelegate {
  const _BesideCallLayout(this.free, this.padding);

  final KeptFree? free;
  final EdgeInsets padding;

  static const _margin = NeoSpace.s3;
  static const _width = 360.0;

  /// The narrowest it stands beside the keys before it goes over the page.
  static const _narrowest = 256.0;

  /// Where it may be, and whether that is beside the keys.
  (Rect, bool) _room(Size size) {
    final whole = padding.deflateRect(Offset.zero & size).deflate(_margin);
    final free = this.free;
    if (free == null) return (whole, false);
    final left = free.keys.right + NeoSpace.s4;
    final right = math.min(whole.right, free.page.right - _margin);
    if (right - left >= _narrowest) return (Rect.fromLTRB(left, whole.top, right, whole.bottom), true);
    return (
      Rect.fromLTRB(
        math.max(whole.left, free.page.left + _margin),
        math.max(whole.top, free.page.top + _margin),
        right,
        free.hangUp.top - NeoSpace.s2,
      ),
      false,
    );
  }

  @override
  BoxConstraints getConstraintsForChild(BoxConstraints constraints) {
    final (room, _) = _room(constraints.biggest);
    return BoxConstraints(
      minWidth: math.max(0, math.min(_width, room.width)),
      maxWidth: math.max(0, math.min(_width, room.width)),
      maxHeight: math.max(0, room.height),
    );
  }

  @override
  Offset getPositionForChild(Size size, Size childSize) {
    final (room, beside) = _room(size);
    if (!beside) return Offset(room.left + (room.width - childSize.width) / 2, room.top);
    return Offset(room.left, free!.keys.top.clamp(room.top, math.max(room.top, room.bottom - childSize.height)));
  }

  @override
  bool shouldRelayout(_BesideCallLayout old) => old.free != free || old.padding != padding;
}

/// A 360 px popover beside its anchor, kept inside the screen.
class _Popover extends StatelessWidget {
  const _Popover({required this.anchor, required this.below, required this.area, required this.child});

  final Rect? anchor;
  final bool below;
  final Size area;
  final Widget child;

  @override
  Widget build(BuildContext context) {
    const width = 360.0;
    const margin = NeoSpace.s4;
    final maxHeight = area.height - 2 * margin;
    final a = anchor;
    double left;
    double top;
    if (a == null) {
      left = (area.width - width) / 2;
      top = area.height * 0.2;
    } else if (below) {
      left = Directionality.of(context) == TextDirection.rtl ? a.left : a.right - width;
      top = a.bottom + NeoSpace.s3;
    } else if (a.left - width - NeoSpace.s2 >= margin) {
      // Beside the control, on its start side: controls in the call column
      // open to its left.
      left = a.left - width - NeoSpace.s2;
      top = a.top;
    } else {
      left = a.left;
      top = a.bottom + NeoSpace.s2;
    }
    left = left.clamp(margin, math.max(margin, area.width - width - margin));
    top = top.clamp(margin, math.max(margin, area.height - margin - 200));
    return Stack(
      children: [
        Positioned(
          left: left,
          top: top,
          width: width,
          child: ConstrainedBox(
            constraints: BoxConstraints(maxHeight: math.min(maxHeight, area.height - top - margin)),
            child: child,
          ),
        ),
      ],
    );
  }
}
