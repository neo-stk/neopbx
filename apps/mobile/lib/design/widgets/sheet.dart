import 'dart:math' as math;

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
    this.stacked = false,
  });

  final String title;
  final Widget body;

  /// Secondary actions first, the primary one last.
  final List<Widget> actions;

  /// A bottom sheet (grabber, full-width actions) rather than a popover.
  final bool bottom;

  /// The body scrolls inside the sheet (false for a body with its own list).
  final bool scrollable;

  /// The actions stand below each other, the primary one first: for labels
  /// too long to share a line.
  final bool stacked;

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
            boxShadow: [c.shadow],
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
                  child: stacked
                      ? Column(
                          crossAxisAlignment: CrossAxisAlignment.stretch,
                          spacing: NeoSpace.s2,
                          children: actions.reversed.toList(),
                        )
                      : bottom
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
/// tablet. [builder] gets whether it is a bottom sheet.
Future<T?> showNeoSheet<T>({
  required BuildContext context,
  required Widget Function(BuildContext context, bool bottom) builder,
  BuildContext? anchor,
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
        _Popover(anchor: anchorRect, area: overlay.size, child: builder(context, false)),
    transitionBuilder: (context, animation, secondary, child) => FadeTransition(
      opacity: CurvedAnimation(parent: animation, curve: NeoMotion.easeOut),
      child: ScaleTransition(
        scale: Tween(begin: 0.97, end: 1.0).animate(CurvedAnimation(parent: animation, curve: NeoMotion.easeOut)),
        child: child,
      ),
    ),
  );
}

/// A 360 px popover beside its anchor, kept inside the screen.
class _Popover extends StatelessWidget {
  const _Popover({required this.anchor, required this.area, required this.child});

  final Rect? anchor;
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
