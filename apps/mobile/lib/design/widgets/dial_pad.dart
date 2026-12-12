import 'dart:math' as math;

import 'package:flutter/services.dart';
import 'package:material_ui/material_ui.dart';

import '../icons.dart';
import '../theme.dart';
import 'pressable.dart';

/// The twelve keys with the letters under the digits.
const dialKeys = [
  ('1', ''),
  ('2', 'ABC'),
  ('3', 'DEF'),
  ('4', 'GHI'),
  ('5', 'JKL'),
  ('6', 'MNO'),
  ('7', 'PQRS'),
  ('8', 'TUV'),
  ('9', 'WXYZ'),
  ('*', ''),
  ('0', '+'),
  ('#', ''),
];

/// One round key of the dial pad, 72 px by default.
class DialKey extends StatelessWidget {
  const DialKey({
    required this.digit,
    required this.letters,
    required this.semanticLabel,
    super.key,
    this.onPressed,
    this.onLongPress,
    this.size = NeoSize.key,
    this.showLetters = true,
  });

  final String digit;
  final String letters;

  /// "2", "Star", "Hash": what a screen reader says.
  final String semanticLabel;
  final VoidCallback? onPressed;
  final VoidCallback? onLongPress;
  final double size;

  /// The keypad during a call shows digits only.
  final bool showLetters;

  @override
  Widget build(BuildContext context) {
    final c = context.neo;
    final symbol = digit == '*' || digit == '#';
    final scale = size / NeoSize.key;
    return NeoPressable(
      onPressed: onPressed,
      onLongPress: onLongPress,
      semanticLabel: semanticLabel,
      builder: (context, state) {
        final duration = context.reduceMotion ? Duration.zero : NeoMotion.press;
        return AnimatedScale(
          scale: state.pressed ? 0.95 : 1,
          duration: duration,
          curve: NeoMotion.easeOut,
          child: SizedBox(
            width: size,
            height: size,
            child: AnimatedContainer(
              duration: duration,
              decoration: BoxDecoration(
                shape: BoxShape.circle,
                color: state.pressed ? c.pressed : Colors.transparent,
                border: Border.all(
                  color: state.focused ? c.focus : (state.pressed ? c.ink3 : c.lineStrong),
                  width: state.focused ? 2 : 1,
                ),
              ),
              // The keys keep their size at large text: the digits are already
              // large and the grid must fit the screen.
              child: MediaQuery.withNoTextScaling(
                child: Column(
                  mainAxisAlignment: MainAxisAlignment.center,
                  children: [
                    // The design's star (U+2217) is in neither font; the plain
                    // asterisk sits high in both, so it moves down to the middle.
                    Transform.translate(
                      offset: Offset(0, digit == '*' ? 7 * scale : 0),
                      child: Text(
                        digit,
                        style: NeoText.keyDigit.copyWith(
                          color: c.ink,
                          fontSize: (symbol ? NeoType.size4 : NeoType.size5) * scale,
                          height: symbol ? NeoType.line1 / NeoType.size4 : 1,
                        ),
                      ),
                    ),
                    if (showLetters)
                      SizedBox(
                        height: (NeoType.line1 * scale).clamp(10.5, 18.0),
                        child: Center(
                          child: Text(
                            letters,
                            maxLines: 1,
                            softWrap: false,
                            style: NeoText.caption.copyWith(
                              color: c.ink2,
                              fontSize: (NeoType.size1 * scale).clamp(8.5, 14.0),
                              height: 1.2,
                              fontWeight: FontWeight.w500,
                              letterSpacing: (NeoType.size1 * scale).clamp(8.5, 14.0) * 0.1,
                            ),
                          ),
                        ),
                      ),
                  ],
                ),
              ),
            ),
          ),
        );
      },
    );
  }
}

/// The texts a [DialPad] needs, in the person's language.
@immutable
class DialPadLabels {
  const DialPadLabels({required this.star, required this.hash, required this.plus, required this.erase});

  final String star;
  final String hash;
  final String plus;
  final String erase;
}

/// Computed geometry for a [DialPad] (and optionally its [CallButton]) filling
/// an available box without overflowing or scrolling.
@immutable
class DialPadLayout {
  const DialPadLayout({
    required this.keySize,
    required this.columnGap,
    required this.rowGap,
    required this.gridWidth,
    required this.callButtonHeight,
    required this.callGap,
    required this.inlineSmallKeys,
  });

  /// Computes responsive key and gap sizes for [maxWidth] by [maxHeight].
  factory DialPadLayout.compute({
    required double maxWidth,
    required double maxHeight,
    bool includeCallButton = true,
    bool allowSmallKeysRow = true,
  }) {
    final safeW = math.max(120.0, maxWidth);
    final safeH = math.max(120.0, maxHeight);
    final keyForWidth = safeW >= 240 ? safeW / 4.0 : (safeW - 2 * 10.0) / 3;

    double fitColGap(double keySize, double minGap) {
      final avail = math.max(0.0, (safeW - 3 * keySize) / 2);
      final cap = math.min(avail, math.min(48.0, keySize * 0.54));
      return math.min(avail, math.max(math.min(minGap, cap), cap));
    }

    if (!includeCallButton) {
      const rows = 4;
      final gapCount = allowSmallKeysRow ? 4 : 3;
      final extraRow = allowSmallKeysRow ? NeoSize.touch : 0.0;
      final minGap = safeH < 220 ? 4.0 : 6.0;
      final keyMaxH = math.max(24.0, (safeH - extraRow - gapCount * minGap) / rows);
      final floorKey = math.min(minKeyCompact, keyMaxH);
      final idealH = (safeH - extraRow) / (rows + gapCount * 0.16);
      final keySize = math
          .min(maxKey, math.min(keyForWidth, math.min(keyMaxH, idealH)))
          .clamp(floorKey, maxKey)
          .toDouble();
      final availRowGap = math.max(0.0, (safeH - rows * keySize - extraRow) / gapCount);
      final rowGap = math.min(availRowGap, math.min(28.0, keySize * 0.36));
      final colGap = fitColGap(keySize, 12.0);
      return DialPadLayout(
        keySize: keySize,
        columnGap: colGap,
        rowGap: rowGap,
        gridWidth: 3 * keySize + 2 * colGap,
        callButtonHeight: NeoSize.callButton,
        callGap: 0,
        inlineSmallKeys: !allowSmallKeysRow,
      );
    }

    final callButtonHeight = safeH < 270 ? 48.0 : NeoSize.callButton;
    final callGap = safeH < 300 ? 8.0 : (safeH < 420 ? 12.0 : NeoSpace.s4);
    final gridAvail = math.max(0.0, safeH - callButtonHeight - callGap);
    final keyMax5 = (gridAvail - NeoSize.touch - 4 * 6.0) / 4;
    final useSmallRow = allowSmallKeysRow && keyMax5 >= minKeyPortrait;

    if (useSmallRow) {
      final idealH5 = (gridAvail - NeoSize.touch) / 4.65;
      final keySize = math
          .min(maxKey, math.min(keyForWidth, math.min(keyMax5, idealH5)))
          .clamp(minKeyPortrait, maxKey)
          .toDouble();
      final availRowGap = math.max(0.0, (gridAvail - 4 * keySize - NeoSize.touch) / 4);
      final rowGap = math.min(availRowGap, math.min(32.0, keySize * 0.38));
      final colGap = fitColGap(keySize, 14.0);
      return DialPadLayout(
        keySize: keySize,
        columnGap: colGap,
        rowGap: rowGap,
        gridWidth: 3 * keySize + 2 * colGap,
        callButtonHeight: callButtonHeight,
        callGap: callGap,
        inlineSmallKeys: false,
      );
    }

    final minGap = gridAvail < 200 ? 4.0 : 6.0;
    final keyMax4 = math.max(24.0, (gridAvail - 3 * minGap) / 4);
    final floorKey = math.min(minKeyCompact, keyMax4);
    final idealH4 = gridAvail / 4.48;
    final keySize = math
        .min(maxKey, math.min(keyForWidth, math.min(keyMax4, idealH4)))
        .clamp(floorKey, maxKey)
        .toDouble();
    final availRowGap = math.max(0.0, (gridAvail - 4 * keySize) / 3);
    final rowGap = math.min(availRowGap, math.min(28.0, keySize * 0.36));
    final colGap = fitColGap(keySize, 12.0);
    return DialPadLayout(
      keySize: keySize,
      columnGap: colGap,
      rowGap: rowGap,
      gridWidth: 3 * keySize + 2 * colGap,
      callButtonHeight: callButtonHeight,
      callGap: callGap,
      inlineSmallKeys: true,
    );
  }

  static const double minKeyPortrait = 48;
  static const double minKeyCompact = 44;
  static const double maxKey = 88;

  final double keySize;
  final double columnGap;
  final double rowGap;
  final double gridWidth;
  final double callButtonHeight;
  final double callGap;

  /// When true, height is too tight for a fifth row of small keys so the
  /// caller places plus and erase beside the Call button instead.
  final bool inlineSmallKeys;
}

/// The key grid: three columns of round keys, and under them the plus and
/// erase keys. Holding 0 types a plus; holding erase clears the number.
class DialPad extends StatelessWidget {
  const DialPad({
    required this.labels,
    required this.onKey,
    super.key,
    this.onErase,
    this.onClear,
    this.keySize = NeoSize.key,
    this.columnGapOverride,
    this.rowGapOverride,
    this.smallKeys = true,
    this.plusEnabled = true,
    this.showLetters = true,
  });

  final DialPadLabels labels;

  /// A digit, "*", "#" or "+".
  final ValueChanged<String> onKey;

  /// Null hides nothing but disables the key (nothing typed).
  final VoidCallback? onErase;
  final VoidCallback? onClear;
  final double keySize;
  final double? columnGapOverride;
  final double? rowGapOverride;

  /// The plus and erase row; the keypad during a call leaves it out.
  final bool smallKeys;

  /// Plus only starts a number.
  final bool plusEnabled;

  /// Whether letters (ABC, DEF, ...) and '+' under 0 are shown on the keys.
  final bool showLetters;

  /// The width of the grid for [keySize]: three keys and two gaps.
  static double gridWidth(double keySize) => keySize * 3 + 2 * columnGap(keySize);

  static double columnGap(double keySize) => 32 * keySize / NeoSize.key;

  static double rowGap(double keySize) => 12 * keySize / NeoSize.key;

  /// The height of the grid for [keySize], with the small keys.
  static double gridHeight(double keySize, {bool smallKeys = true}) =>
      keySize * 4 + rowGap(keySize) * (smallKeys ? 4 : 3) + (smallKeys ? NeoSize.touch : 0);

  void _press(String key) {
    HapticFeedback.selectionClick();
    onKey(key);
  }

  @override
  Widget build(BuildContext context) {
    final c = context.neo;
    final colGap = columnGapOverride ?? columnGap(keySize);
    final rGap = rowGapOverride ?? rowGap(keySize);
    Widget key((String, String) entry) => DialKey(
      digit: entry.$1,
      letters: entry.$2,
      size: keySize,
      showLetters: showLetters,
      semanticLabel: switch (entry.$1) {
        '*' => labels.star,
        '#' => labels.hash,
        final d => d,
      },
      onPressed: () => _press(entry.$1),
      onLongPress: entry.$1 == '0' && plusEnabled ? () => _press('+') : null,
    );
    final rows = <Widget>[
      for (var r = 0; r < 4; r++) ...[
        if (r > 0) SizedBox(height: rGap),
        Row(
          mainAxisSize: MainAxisSize.min,
          children: [
            for (var i = 0; i < 3; i++) ...[if (i > 0) SizedBox(width: colGap), key(dialKeys[r * 3 + i])],
          ],
        ),
      ],
    ];
    if (smallKeys) {
      Widget small(IconData icon, String label, VoidCallback? onPressed, {VoidCallback? onLongPress}) => SizedBox(
        width: keySize,
        child: Center(
          child: NeoPressable(
            onPressed: onPressed,
            onLongPress: onLongPress,
            semanticLabel: label,
            builder: (context, state) => AnimatedOpacity(
              opacity: state.enabled ? 1 : 0.3,
              duration: context.reduceMotion ? Duration.zero : NeoMotion.press,
              child: Container(
                width: NeoSize.touch,
                height: NeoSize.touch,
                decoration: BoxDecoration(
                  shape: BoxShape.circle,
                  color: state.pressed ? c.pressed : null,
                  border: focusRing(context, state),
                ),
                child: Icon(icon, color: c.ink2, size: 24),
              ),
            ),
          ),
        ),
      );
      rows.addAll([
        SizedBox(height: rGap),
        Row(
          mainAxisSize: MainAxisSize.min,
          children: [
            small(NeoIcons.plus, labels.plus, plusEnabled ? () => _press('+') : null),
            SizedBox(width: colGap * 2 + keySize),
            small(NeoIcons.erase, labels.erase, onErase, onLongPress: onErase == null ? null : onClear),
          ],
        ),
      ]);
    }
    return Semantics(
      container: true,
      explicitChildNodes: true,
      child: Column(mainAxisSize: MainAxisSize.min, children: rows),
    );
  }
}

/// The typed number: Funnel Display at 44 px, stepping down to 32 and 24 px
/// so it never wraps. Past that it shows its end, the digits just typed.
/// Empty, it shows [placeholder] in ink 2. When [onPaste] is provided, a long
/// press or secondary click offers the native Paste menu.
class TypedNumber extends StatefulWidget {
  const TypedNumber({
    required this.text,
    required this.placeholder,
    required this.emptyLabel,
    super.key,
    this.onPaste,
    this.pasteLabel,
    this.fitWhole = false,
  });

  /// The number as it is shown, with its group spaces.
  final String text;

  /// Shown while nothing is typed; empty shows nothing (a computer, where
  /// the column's own field above says it).
  final String placeholder;

  /// A number longer than the smallest step is drawn smaller to fit whole,
  /// instead of keeping its last digits in view (a computer: nothing is cut).
  final bool fitWhole;

  /// What a screen reader says while nothing is typed.
  final String emptyLabel;

  /// Invoked when the person chooses Paste from the context menu or screen
  /// reader paste action.
  final VoidCallback? onPaste;

  /// Label for the Paste menu item.
  final String? pasteLabel;

  /// The sizes it steps through.
  static const steps = [NeoType.size6, NeoType.size5, NeoType.size4];

  /// The largest step at which [text] fits [width] on one line.
  static double fittingSize(String text, double width, TextDirection direction) {
    for (final size in steps) {
      final painter = TextPainter(
        text: TextSpan(text: text, style: NeoText.typedNumber(size)),
        textDirection: direction,
        maxLines: 1,
      )..layout();
      final fits = painter.width <= width;
      painter.dispose();
      if (fits) return size;
    }
    return steps.last;
  }

  @override
  State<TypedNumber> createState() => _TypedNumberState();
}

class _TypedNumberState extends State<TypedNumber> {
  final ContextMenuController _menuController = ContextMenuController();

  @override
  void dispose() {
    _menuController.remove();
    super.dispose();
  }

  void _showPasteMenu(Offset globalPosition) {
    final onPaste = widget.onPaste;
    if (onPaste == null) return;
    HapticFeedback.selectionClick();
    _menuController.show(
      context: context,
      contextMenuBuilder: (menuContext) => TapRegion(
        onTapOutside: (_) => _menuController.remove(),
        child: AdaptiveTextSelectionToolbar.buttonItems(
          anchors: TextSelectionToolbarAnchors(primaryAnchor: globalPosition),
          buttonItems: [
            ContextMenuButtonItem(
              type: ContextMenuButtonType.paste,
              label: widget.pasteLabel,
              onPressed: () {
                ContextMenuController.removeAny();
                onPaste();
              },
            ),
          ],
        ),
      ),
    );
  }

  Widget _wrapInteractive(Widget child) {
    if (widget.onPaste == null) return child;
    return GestureDetector(
      behavior: HitTestBehavior.opaque,
      onLongPressStart: (details) => _showPasteMenu(details.globalPosition),
      onSecondaryTapUp: (details) => _showPasteMenu(details.globalPosition),
      child: child,
    );
  }

  @override
  Widget build(BuildContext context) {
    final c = context.neo;
    final text = widget.text;
    if (text.isEmpty) {
      return Semantics(
        container: true,
        liveRegion: true,
        label: widget.emptyLabel,
        onPaste: widget.onPaste,
        excludeSemantics: true,
        child: _wrapInteractive(
          SizedBox(
            width: double.infinity,
            height: NeoType.line6,
            child: Center(
              child: widget.placeholder.isEmpty
                  ? const SizedBox.shrink()
                  : Text(
                      widget.placeholder,
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: NeoText.timer.copyWith(color: c.ink2),
                      textScaler: TextScaler.noScaling,
                    ),
            ),
          ),
        ),
      );
    }
    return Semantics(
      container: true,
      liveRegion: true,
      label: text,
      onPaste: widget.onPaste,
      excludeSemantics: true,
      // Phone numbers read left to right in every language.
      child: _wrapInteractive(
        Directionality(
          textDirection: TextDirection.ltr,
          child: LayoutBuilder(
            builder: (context, constraints) {
              final size = TypedNumber.fittingSize(text, constraints.maxWidth, TextDirection.ltr);
              final style = NeoText.typedNumber(size).copyWith(color: c.ink);
              final last = text.substring(text.length - 1);
              final head = text.substring(0, text.length - 1);
              if (widget.fitWhole) {
                // Whole, a little smaller where even the smallest step is
                // too wide: no digit is cut off.
                return SizedBox(
                  width: double.infinity,
                  height: NeoType.line6,
                  child: Center(
                    child: FittedBox(
                      fit: BoxFit.scaleDown,
                      child: Row(
                        mainAxisSize: MainAxisSize.min,
                        key: ValueKey(size),
                        children: [
                          Text(head, style: style, textScaler: TextScaler.noScaling, maxLines: 1, softWrap: false),
                          _NewDigit(
                            key: ValueKey(text.length),
                            child: Text(last, style: style, textScaler: TextScaler.noScaling, maxLines: 1),
                          ),
                        ],
                      ),
                    ),
                  ),
                );
              }
              return SizedBox(
                width: double.infinity,
                height: NeoType.line6,
                child: ClipRect(
                  child: OverflowBox(
                    maxWidth: double.infinity,
                    alignment: Alignment.centerRight,
                    child: Container(
                      constraints: BoxConstraints(minWidth: constraints.maxWidth),
                      alignment: Alignment.center,
                      child: Row(
                        mainAxisSize: MainAxisSize.min,
                        key: ValueKey(size),
                        children: [
                          Text(head, style: style, textScaler: TextScaler.noScaling, maxLines: 1, softWrap: false),
                          _NewDigit(
                            key: ValueKey(text.length),
                            child: Text(last, style: style, textScaler: TextScaler.noScaling, maxLines: 1),
                          ),
                        ],
                      ),
                    ),
                  ),
                ),
              );
            },
          ),
        ),
      ),
    );
  }
}

/// A digit that fades and slides in over 80 ms; instant with reduced motion.
class _NewDigit extends StatelessWidget {
  const _NewDigit({required this.child, super.key});

  final Widget child;

  @override
  Widget build(BuildContext context) {
    if (context.reduceMotion) return child;
    return TweenAnimationBuilder<double>(
      tween: Tween(begin: 0, end: 1),
      duration: NeoMotion.digit,
      curve: NeoMotion.easeOut,
      builder: (context, t, child) => Opacity(
        opacity: t,
        child: Transform.translate(offset: Offset(0, 6 * (1 - t)), child: child),
      ),
      child: child,
    );
  }
}
