import 'package:material_ui/material_ui.dart';

import '../theme.dart';
import 'pressable.dart';

/// A round call control, 64 px by default, with a 12 px label under it: a
/// filled disc without a frame, as the web caller's keys. Its on-state
/// (muted, held, recording, speaker) fills it with ink and reverses the icon
/// in 120 ms. The label wraps to a second line rather than cutting a word.
class CallControl extends StatelessWidget {
  const CallControl({
    required this.icon,
    required this.label,
    super.key,
    this.onPressed,
    this.on,
    this.labelWidget,
    this.size = NeoSize.control,
    this.labelWidth,
    this.whyOff,
    this.semanticLabel,
  });

  final IconData icon;
  final String label;

  /// What a screen reader says instead of [label], when the word alone does
  /// not say enough (whom a transfer hands over to).
  final String? semanticLabel;
  final VoidCallback? onPressed;

  /// Null for a control without an on-state (Keypad, Transfer).
  final bool? on;

  /// Replaces the label, such as the record dot with its timer.
  final Widget? labelWidget;

  /// Diameter of the round button; scales with the screen size on call screens.
  final double size;

  /// The room for the word under it: the key's column in a grid.
  final double? labelWidth;

  /// Why it is off while [onPressed] is null, on hover and to a screen
  /// reader.
  final String? whyOff;

  @override
  Widget build(BuildContext context) {
    final why = onPressed == null ? whyOff : null;
    final control = _control(context, why);
    // The screen reader hears the reason as the key's hint.
    return why == null ? control : Tooltip(message: why, excludeFromSemantics: true, child: control);
  }

  Widget _control(BuildContext context, String? why) {
    final c = context.neo;
    final isOn = on ?? false;
    final iconSize = (24 * size / NeoSize.control).clamp(20.0, 32.0);
    return NeoPressable(
      onPressed: onPressed,
      semanticLabel: semanticLabel ?? label,
      semanticHint: why,
      toggled: on,
      builder: (context, state) {
        final duration = context.reduceMotion ? Duration.zero : NeoMotion.fill;
        return Opacity(
          opacity: state.enabled ? 1 : 0.38,
          child: Column(
            mainAxisSize: MainAxisSize.min,
            children: [
              AnimatedScale(
                scale: state.pressed ? 0.95 : 1,
                duration: context.reduceMotion ? Duration.zero : NeoMotion.press,
                child: SizedBox(
                  width: size,
                  height: size,
                  child: AnimatedContainer(
                    duration: duration,
                    curve: NeoMotion.easeOut,
                    decoration: BoxDecoration(
                      shape: BoxShape.circle,
                      color: isOn
                          ? c.ink
                          : Color.alphaBlend(c.ink.withValues(alpha: state.pressed ? 0.16 : 0.08), c.bg),
                    ),
                    foregroundDecoration: state.focused
                        ? BoxDecoration(
                            shape: BoxShape.circle,
                            border: Border.all(color: c.focus, width: 2, strokeAlign: BorderSide.strokeAlignOutside),
                          )
                        : null,
                    child: TweenAnimationBuilder<Color?>(
                      tween: ColorTween(end: isOn ? c.inverse : c.ink),
                      duration: duration,
                      builder: (context, color, _) => Icon(icon, size: iconSize, color: color),
                    ),
                  ),
                ),
              ),
              SizedBox(height: size < 56 ? NeoSpace.s1 : NeoSpace.s2),
              labelWidget ??
                  KeyLabel(
                    label,
                    width: labelWidth ?? size + NeoSpace.s5,
                    style: NeoText.caption.copyWith(
                      color: isOn ? c.ink : c.ink2,
                      fontWeight: isOn ? FontWeight.w500 : FontWeight.w400,
                    ),
                  ),
            ],
          ),
        );
      },
    );
  }
}

/// The word under a round key: up to two lines in [width], and a word
/// longer than that ("Rauschunterdrückung") drawn smaller rather than cut.
class KeyLabel extends StatelessWidget {
  const KeyLabel(this.label, {required this.style, required this.width, super.key});

  final String label;
  final TextStyle style;
  final double width;

  @override
  Widget build(BuildContext context) {
    final scaler = MediaQuery.textScalerOf(context);
    var widest = 0.0;
    for (final word in label.split(RegExp(r'\s+'))) {
      final painter = TextPainter(
        text: TextSpan(text: word, style: style),
        textDirection: Directionality.of(context),
        textScaler: scaler,
        maxLines: 1,
      )..layout();
      if (painter.width > widest) widest = painter.width;
      painter.dispose();
    }
    final fitted = widest > width ? style.copyWith(fontSize: (style.fontSize ?? 12) * width / widest) : style;
    return SizedBox(
      width: width,
      child: Text(label, maxLines: 2, overflow: TextOverflow.ellipsis, textAlign: TextAlign.center, style: fitted),
    );
  }
}

/// The record control's label while recording: the red dot and its timer.
class RecordingLabel extends StatelessWidget {
  const RecordingLabel({required this.time, super.key});

  /// "00:12".
  final String time;

  @override
  Widget build(BuildContext context) {
    final c = context.neo;
    return Row(
      mainAxisSize: MainAxisSize.min,
      children: [
        Container(
          width: 8,
          height: 8,
          decoration: BoxDecoration(color: c.red, shape: BoxShape.circle),
        ),
        const SizedBox(width: 6),
        Flexible(
          child: Text(
            time,
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
            style: NeoText.caption.copyWith(color: c.ink, fontWeight: FontWeight.w500),
          ),
        ),
      ],
    );
  }
}

/// The call quality as four bars: ink 2 when the call is good, two amber
/// bars when it is weak. Amber appears only when a call goes bad.
class QualityBars extends StatelessWidget {
  const QualityBars({required this.weak, required this.semanticLabel, super.key});

  final bool weak;

  /// "Good connection" or "Weak connection".
  final String semanticLabel;

  @override
  Widget build(BuildContext context) {
    final c = context.neo;
    return Semantics(
      label: semanticLabel,
      image: true,
      child: SizedBox(
        height: 14,
        child: Row(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.end,
          children: [
            for (var i = 0; i < 4; i++) ...[
              if (i > 0) const SizedBox(width: 2),
              Container(
                width: 3,
                height: 5.0 + 3 * i,
                decoration: BoxDecoration(
                  borderRadius: BorderRadius.circular(1),
                  color: weak ? (i < 2 ? c.amber : c.lineStrong) : c.ink2,
                ),
              ),
            ],
          ],
        ),
      ),
    );
  }
}
