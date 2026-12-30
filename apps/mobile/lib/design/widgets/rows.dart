import 'dart:async';
import 'dart:math' as math;

import 'package:material_ui/material_ui.dart';

import '../icons.dart';
import '../theme.dart';
import 'pressable.dart';

/// A 1 px line in the line colour.
class Hairline extends StatelessWidget {
  const Hairline({super.key, this.strong = false});

  final bool strong;

  @override
  Widget build(BuildContext context) => Container(height: 1, color: strong ? context.neo.lineStrong : context.neo.line);
}

/// A small label over a group of rows: "Today", "Favourites".
class GroupLabel extends StatelessWidget {
  const GroupLabel(this.text, {super.key, this.center = false});

  final String text;
  final bool center;

  @override
  Widget build(BuildContext context) => Semantics(
    header: true,
    child: Padding(
      padding: const EdgeInsetsDirectional.fromSTEB(NeoSpace.s1, NeoSpace.s4, NeoSpace.s1, NeoSpace.s2),
      child: Text(
        text,
        textAlign: center ? TextAlign.center : TextAlign.start,
        style: NeoText.caption.copyWith(color: context.neo.ink2, fontWeight: FontWeight.w500),
      ),
    ),
  );
}

/// A second line that holds a phone number: the number whole or not at all,
/// and the words before or after it (a company, a line) cut at their end
/// where the room ends.
class NumberLine extends StatelessWidget {
  const NumberLine({required this.number, this.before = '', this.after = '', this.style, super.key});

  final String number;
  final String before;
  final String after;
  final TextStyle? style;

  @override
  Widget build(BuildContext context) {
    final textStyle = style ?? NeoText.body.copyWith(color: context.neo.ink2);
    return LayoutBuilder(
      builder: (context, constraints) {
        double width(String text) {
          final painter = TextPainter(
            text: TextSpan(text: text, style: textStyle),
            textDirection: Directionality.of(context),
            textScaler: MediaQuery.textScalerOf(context),
            maxLines: 1,
          )..layout();
          final w = painter.width;
          painter.dispose();
          return w;
        }

        Widget cut(String text) => Text(text, maxLines: 1, overflow: TextOverflow.ellipsis, style: textStyle);
        final numberWidth = number.isEmpty ? 0.0 : width(number);
        if (number.isEmpty || numberWidth > constraints.maxWidth) {
          final rest = [before, after].where((t) => t.isNotEmpty).join(', ');
          return rest.isEmpty ? const SizedBox.shrink() : cut(rest);
        }
        // A word beside the number is shown whole, or cut where at least a
        // few letters and the dots fit; never squeezed to an empty gap.
        final least = width('Mmm…, ');
        var room = constraints.maxWidth - numberWidth;
        final beforeWidth = before.isEmpty ? 0.0 : width('$before, ');
        final showBefore = before.isNotEmpty && room >= math.min(beforeWidth, least);
        if (showBefore) room -= math.min(beforeWidth, room);
        final showAfter = after.isNotEmpty && room >= math.min(width(', $after'), least);
        final whole = Text(number, maxLines: 1, softWrap: false, style: textStyle, textDirection: TextDirection.ltr);
        return Row(
          children: [
            if (showBefore) Flexible(child: cut('$before, ')),
            whole,
            if (showAfter) Flexible(child: cut(', $after')),
          ],
        );
      },
    );
  }
}

/// True when [text] is a phone number and nothing else ("030 23125 234",
/// "+49 30 23125 000"): six digits or more with spaces, dashes, slashes or
/// brackets between them.
bool isPhoneNumberText(String text) =>
    RegExp(r'^\+?[\d ()/-]+$').hasMatch(text.trim()) && RegExp(r'\d').allMatches(text).length >= 6;

/// A list row, at least 56 high, with a hairline under it: a leading mark,
/// a title and a second line, and something at the end (a time, a presence).
class NeoRow extends StatelessWidget {
  const NeoRow({
    required this.title,
    super.key,
    this.subtitle,
    this.subtitleWidget,
    this.leading,
    this.trailing,
    this.onPressed,
    this.selected = false,
    this.emphasized = false,
    this.semanticLabel,
    this.wrap = false,
    this.tooltip,
  });

  final String title;
  final String? subtitle;
  final Widget? subtitleWidget;
  final Widget? leading;
  final Widget? trailing;
  final VoidCallback? onPressed;

  /// The row whose detail shows next to the list (tablet).
  final bool selected;

  /// A missed call or a new message: the title in 600.
  final bool emphasized;
  final String? semanticLabel;

  /// Title and subtitle wrap onto more lines instead of being cut off: rows
  /// of settings, whose words are longer in some languages. Lists of names
  /// and numbers keep one line.
  final bool wrap;

  /// Shown on hover (a computer): the whole title where it may be cut.
  final String? tooltip;

  @override
  Widget build(BuildContext context) {
    final row = _row(context);
    final tip = tooltip;
    return tip == null || tip.isEmpty
        ? row
        : Tooltip(message: tip, waitDuration: const Duration(milliseconds: 600), child: row);
  }

  /// A title or second line: a phone number alone is drawn whole, smaller
  /// where the room ends, never cut in the middle; words wrap or are cut at
  /// their end.
  Widget _line(String text, TextStyle style) {
    if (isPhoneNumberText(text)) {
      return FittedBox(
        fit: BoxFit.scaleDown,
        alignment: AlignmentDirectional.centerStart,
        child: Text(text, maxLines: 1, softWrap: false, style: style, textDirection: TextDirection.ltr),
      );
    }
    return Text(text, maxLines: wrap ? null : 1, overflow: wrap ? null : TextOverflow.ellipsis, style: style);
  }

  Widget _row(BuildContext context) {
    final c = context.neo;
    return NeoPressable(
      onPressed: onPressed,
      selected: selected ? true : null,
      semanticLabel: semanticLabel,
      builder: (context, state) => Container(
        constraints: const BoxConstraints(minHeight: NeoSize.row),
        padding: const EdgeInsetsDirectional.fromSTEB(NeoSpace.s1, NeoSpace.s2, NeoSpace.s2, NeoSpace.s2),
        decoration: BoxDecoration(
          color: state.pressed ? c.pressed : (selected ? c.fill : null),
          border: state.focused ? Border.all(color: c.focus, width: 2) : Border(bottom: BorderSide(color: c.line)),
        ),
        child: Row(
          children: [
            if (leading != null) ...[
              SizedBox(
                width: NeoSize.avatarRow,
                child: Center(
                  child: IconTheme.merge(
                    data: IconThemeData(color: c.ink2, size: 20),
                    child: leading!,
                  ),
                ),
              ),
              const SizedBox(width: NeoSpace.s3),
            ],
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                mainAxisSize: MainAxisSize.min,
                children: [
                  _line(
                    title,
                    NeoText.rowTitle.copyWith(color: c.ink, fontWeight: emphasized ? FontWeight.w600 : FontWeight.w500),
                  ),
                  if (subtitleWidget != null)
                    subtitleWidget!
                  else if (subtitle != null)
                    _line(subtitle!, NeoText.body.copyWith(color: c.ink2)),
                ],
              ),
            ),
            if (trailing != null) ...[
              const SizedBox(width: NeoSpace.s3),
              DefaultTextStyle.merge(
                style: NeoText.caption.copyWith(color: c.ink2),
                child: trailing!,
              ),
            ],
          ],
        ),
      ),
    );
  }
}

/// A 48 px row with an icon, a label and a chevron or a switch: "Move this
/// call", "Noise suppression".
class LineRow extends StatelessWidget {
  const LineRow({
    required this.label,
    super.key,
    this.icon,
    this.subtitle,
    this.onPressed,
    this.switchValue,
    this.opens = true,
    this.subtitleWidget,
    this.trailing,
    this.compact = false,
  });

  final IconData? icon;
  final String label;
  final String? subtitle;

  /// The line under the label when it is more than plain words (a warning in red).
  final Widget? subtitleWidget;

  /// What the row ends with instead of the chevron (a shortcut's keys).
  final Widget? trailing;
  final VoidCallback? onPressed;

  /// A switch at the end instead of the chevron.
  final bool? switchValue;

  /// The row opens a page or sheet: the chevron. False for a row that does
  /// its thing at once (Copy number).
  final bool opens;

  /// Under compact [OptionRow]s, as one of them.
  final bool compact;

  @override
  Widget build(BuildContext context) {
    final c = context.neo;
    final title = Text(
      label,
      style: compact
          ? NeoText.rowTitle.copyWith(color: c.ink, fontWeight: FontWeight.w500)
          : NeoText.body.copyWith(color: c.ink),
    );
    return NeoPressable(
      onPressed: onPressed,
      toggled: switchValue,
      builder: (context, state) => Opacity(
        opacity: state.enabled || subtitle != null || subtitleWidget != null ? 1 : 0.38,
        child: Container(
          constraints: BoxConstraints(minHeight: compact ? NeoSize.touch : 48),
          padding: const EdgeInsetsDirectional.symmetric(horizontal: NeoSpace.s1),
          decoration: BoxDecoration(
            color: state.pressed ? c.pressed : null,
            border: state.focused ? Border.all(color: c.focus, width: 2) : Border(bottom: BorderSide(color: c.line)),
          ),
          child: Row(
            children: [
              if (icon != null) ...[Icon(icon, size: 24, color: c.ink2), const SizedBox(width: NeoSpace.s3)],
              Expanded(
                child: subtitle == null && subtitleWidget == null
                    ? title
                    : Padding(
                        padding: const EdgeInsetsDirectional.fromSTEB(0, NeoSpace.s2, NeoSpace.s3, NeoSpace.s2),
                        child: Column(
                          crossAxisAlignment: CrossAxisAlignment.start,
                          children: [
                            title,
                            subtitleWidget ?? Text(subtitle!, style: NeoText.body.copyWith(color: c.ink2)),
                          ],
                        ),
                      ),
              ),
              if (trailing case final trailing?)
                trailing
              else if (switchValue != null)
                Opacity(
                  opacity: state.enabled || subtitle == null ? 1 : 0.38,
                  child: NeoSwitch(value: switchValue!),
                )
              else if (opens)
                Icon(
                  Directionality.of(context) == TextDirection.rtl ? Icons.chevron_left : NeoIcons.next,
                  color: c.ink2,
                ),
            ],
          ),
        ),
      ),
    );
  }
}

/// The switch of the design: 40 by 24, a hairline track, the knob fills
/// with ink when on. It only draws; the row around it takes the tap.
class NeoSwitch extends StatelessWidget {
  const NeoSwitch({required this.value, super.key});

  final bool value;

  @override
  Widget build(BuildContext context) {
    final c = context.neo;
    final duration = context.reduceMotion ? Duration.zero : NeoMotion.fill;
    return ExcludeSemantics(
      child: AnimatedContainer(
        duration: duration,
        width: 40,
        height: 24,
        padding: const EdgeInsets.all(2),
        decoration: BoxDecoration(
          color: value ? c.ink : Colors.transparent,
          borderRadius: BorderRadius.circular(NeoRadius.round),
          border: Border.all(color: value ? c.ink : c.lineStrong),
        ),
        child: AnimatedAlign(
          duration: duration,
          curve: NeoMotion.easeOut,
          alignment: value ? AlignmentDirectional.centerEnd : AlignmentDirectional.centerStart,
          child: Container(
            width: 18,
            height: 18,
            decoration: BoxDecoration(shape: BoxShape.circle, color: value ? c.inverse : c.ink2),
          ),
        ),
      ),
    );
  }
}

/// A choice in a sheet or in settings: a title, a second line and a check
/// when chosen. Read as a radio button.
class OptionRow extends StatelessWidget {
  const OptionRow({
    required this.title,
    required this.selected,
    super.key,
    this.subtitle,
    this.subtitleWidget,
    this.leading,
    this.end,
    this.onPressed,
    this.disabled = false,
    this.compact = false,
    this.opening = false,
  });

  final String title;
  final String? subtitle;
  final Widget? subtitleWidget;
  final Widget? leading;

  /// Text before the check, such as an extension.
  final String? end;
  final bool selected;
  final VoidCallback? onPressed;

  /// Shown at 45 % and not choosable, such as a colleague on do not disturb.
  final bool disabled;

  /// As high as a finger needs and no higher.
  final bool compact;

  /// A ring turns in the check's place while the choice takes effect.
  final bool opening;

  @override
  Widget build(BuildContext context) {
    final c = context.neo;
    return NeoPressable(
      onPressed: disabled ? null : onPressed,
      checked: selected,
      inMutuallyExclusiveGroup: true,
      builder: (context, state) => Opacity(
        opacity: disabled ? 0.45 : 1,
        child: Container(
          constraints: BoxConstraints(minHeight: compact ? NeoSize.touch : NeoSize.row),
          padding: const EdgeInsetsDirectional.symmetric(horizontal: NeoSpace.s1, vertical: NeoSpace.s2),
          decoration: BoxDecoration(
            color: state.pressed ? c.pressed : null,
            border: state.focused ? Border.all(color: c.focus, width: 2) : Border(bottom: BorderSide(color: c.line)),
          ),
          child: Row(
            children: [
              if (leading != null) ...[
                SizedBox(
                  width: 32,
                  child: Center(
                    child: IconTheme.merge(
                      data: IconThemeData(color: c.ink2, size: 24),
                      child: leading!,
                    ),
                  ),
                ),
                const SizedBox(width: NeoSpace.s3),
              ],
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    Text(
                      title,
                      overflow: TextOverflow.ellipsis,
                      style: NeoText.rowTitle.copyWith(
                        color: c.ink,
                        fontWeight: selected ? FontWeight.w600 : FontWeight.w500,
                      ),
                    ),
                    if (subtitleWidget != null)
                      subtitleWidget!
                    else if (subtitle != null)
                      Text(subtitle!, style: NeoText.body.copyWith(color: c.ink2)),
                  ],
                ),
              ),
              if (end != null) ...[
                const SizedBox(width: NeoSpace.s2),
                Text(end!, style: NeoText.caption.copyWith(color: c.ink2)),
              ],
              const SizedBox(width: NeoSpace.s2),
              SizedBox(
                width: 24,
                height: 24,
                child: selected
                    ? Icon(NeoIcons.check, size: 24, color: c.ink)
                    : opening
                    ? const _Opening()
                    : null,
              ),
            ],
          ),
        ),
      ),
    );
  }
}

/// The ring of a choice that takes effect: only for one that takes its time,
/// most have before it would show.
class _Opening extends StatefulWidget {
  const _Opening();

  @override
  State<_Opening> createState() => _OpeningState();
}

class _OpeningState extends State<_Opening> {
  bool _shown = false;
  late final Timer _timer = Timer(const Duration(milliseconds: 300), () => setState(() => _shown = true));

  @override
  void initState() {
    super.initState();
    _timer;
  }

  @override
  void dispose() {
    _timer.cancel();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => _shown
      ? Padding(
          padding: const EdgeInsets.all(4),
          child: CircularProgressIndicator(strokeWidth: 2, color: context.neo.ink),
        )
      : const SizedBox.shrink();
}

/// Filter chips over a list: "All", "Missed", "Incoming", "Outgoing".
class FilterChips<T> extends StatelessWidget {
  const FilterChips({
    required this.values,
    required this.selected,
    required this.labelOf,
    required this.onChanged,
    super.key,
  });

  final List<T> values;
  final T selected;
  final String Function(T) labelOf;
  final ValueChanged<T> onChanged;

  @override
  Widget build(BuildContext context) {
    final c = context.neo;
    return Padding(
      padding: const EdgeInsets.only(top: NeoSpace.s3, bottom: NeoSpace.s1),
      // Words on one line while they fit; on a narrow window or with large text the rest goes to the next
      // line, whole: no filter is hidden behind the edge or cut mid-word (#1454).
      child: Align(
        alignment: AlignmentDirectional.centerStart,
        child: Wrap(
          children: [
            for (final value in values)
              NeoPressable(
                onPressed: () => onChanged(value),
                selected: value == selected,
                semanticLabel: labelOf(value),
                builder: (context, state) {
                  final on = value == selected;
                  // The chosen one in ink and underlined, the others in ink 2:
                  // words, as the web caller's filters.
                  return Container(
                    constraints: const BoxConstraints(minWidth: NeoSize.touch, minHeight: NeoSize.touch),
                    padding: const EdgeInsetsDirectional.symmetric(horizontal: NeoSpace.s2, vertical: NeoSpace.s3),
                    decoration: BoxDecoration(
                      color: state.pressed ? c.pressed : null,
                      borderRadius: BorderRadius.circular(NeoRadius.m),
                      border: state.focused ? Border.all(color: c.focus, width: 2) : null,
                    ),
                    child: Text(
                      labelOf(value),
                      style: NeoText.bodyStrong.copyWith(
                        color: on ? c.ink : c.ink2,
                        decoration: on ? TextDecoration.underline : null,
                        decorationColor: c.ink,
                        decorationThickness: 2,
                      ),
                    ),
                  );
                },
              ),
          ],
        ),
      ),
    );
  }
}
