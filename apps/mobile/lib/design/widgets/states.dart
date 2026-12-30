import 'dart:async';

import 'package:flutter/services.dart';
import 'package:material_ui/material_ui.dart';

import '../icons.dart';
import '../theme.dart';

/// The mark of an empty or blocked state: the icon alone, without a ring.
class StateMark extends StatelessWidget {
  const StateMark({required this.icon, super.key});

  final IconData icon;

  @override
  Widget build(BuildContext context) => ExcludeSemantics(child: Icon(icon, size: 40, color: context.neo.ink2));
}

/// A designed empty state: the mark, a title, a sentence and an optional
/// action. "No calls yet" on Recent, and the like.
class EmptyState extends StatelessWidget {
  const EmptyState({required this.icon, required this.title, required this.text, super.key, this.action});

  final IconData icon;
  final String title;
  final String text;
  final Widget? action;

  @override
  Widget build(BuildContext context) {
    final c = context.neo;
    return Padding(
      padding: const EdgeInsets.symmetric(horizontal: NeoSpace.s5, vertical: NeoSpace.s7),
      child: Column(
        mainAxisSize: MainAxisSize.min,
        children: [
          StateMark(icon: icon),
          const SizedBox(height: NeoSpace.s3 + NeoSpace.s2),
          Semantics(
            header: true,
            // Up to 150 % and never broken inside a word: a word wider than
            // the screen is drawn smaller.
            child: MediaQuery.withClampedTextScaling(
              maxScaleFactor: 1.5,
              child: LayoutBuilder(
                builder: (context, box) => Text(
                  title,
                  textAlign: TextAlign.center,
                  style: fitWords(context, title, NeoText.pageTitle.copyWith(color: c.ink), box.maxWidth),
                ),
              ),
            ),
          ),
          const SizedBox(height: NeoSpace.s3),
          ConstrainedBox(
            constraints: const BoxConstraints(maxWidth: 280),
            child: Text(
              text,
              textAlign: TextAlign.center,
              style: NeoText.body.copyWith(color: c.ink2),
            ),
          ),
          if (action != null) ...[const SizedBox(height: NeoSpace.s3), action!],
        ],
      ),
    );
  }
}

/// [style] made smaller, when needed, so that the longest word of [text]
/// fits in [width] at the context's text scale: text wraps between words
/// and never inside one.
TextStyle fitWords(BuildContext context, String text, TextStyle style, double width) {
  if (!width.isFinite) return style;
  var widest = 0.0;
  for (final word in text.split(RegExp(r'\s+'))) {
    final painter = TextPainter(
      text: TextSpan(text: word, style: style),
      textDirection: Directionality.of(context),
      textScaler: MediaQuery.textScalerOf(context),
      maxLines: 1,
    )..layout();
    if (painter.width > widest) widest = painter.width;
    painter.dispose();
  }
  return widest > width ? style.copyWith(fontSize: (style.fontSize ?? 14) * width / widest) : style;
}

/// A page title in Funnel Display, 24 px.
class PageTitle extends StatelessWidget {
  const PageTitle(this.text, {super.key, this.subtitle});

  final String text;
  final Widget? subtitle;

  @override
  Widget build(BuildContext context) => Column(
    crossAxisAlignment: CrossAxisAlignment.start,
    mainAxisSize: MainAxisSize.min,
    children: [
      Semantics(
        header: true,
        child: Text(text, style: NeoText.pageTitle.copyWith(color: context.neo.ink)),
      ),
      if (subtitle != null)
        Padding(
          padding: const EdgeInsets.only(top: NeoSpace.s1),
          child: DefaultTextStyle.merge(
            style: NeoText.body.copyWith(color: context.neo.ink2),
            child: subtitle!,
          ),
        ),
    ],
  );
}

/// A text field of the design: hairline, radius 12, 44 high, an optional
/// icon at the start.
class NeoTextField extends StatelessWidget {
  const NeoTextField({
    required this.label,
    super.key,
    this.controller,
    this.icon,
    this.hint,
    this.obscure = false,
    this.keyboardType,
    this.textInputAction,
    this.autofillHints,
    this.onSubmitted,
    this.onChanged,
    this.enabled = true,
    this.autofocus = false,
    this.errorText,
    this.fieldKey,
    this.textDirection,
    this.pastedLines,
  });

  /// The visible label above the field, also what a screen reader says. A
  /// search field (with [NeoIcons.search]) shows it inside, as its hint.
  final String label;
  final TextEditingController? controller;
  final IconData? icon;
  final String? hint;
  final bool obscure;
  final TextInputType? keyboardType;
  final TextInputAction? textInputAction;
  final Iterable<String>? autofillHints;
  final ValueChanged<String>? onSubmitted;
  final ValueChanged<String>? onChanged;
  final bool enabled;
  final bool autofocus;

  /// A sentence under the field when its value was refused.
  final String? errorText;
  final Key? fieldKey;

  /// Addresses and codes read left to right in every language.
  final TextDirection? textDirection;

  /// How a pasted text of several lines is written on the field's one line,
  /// which would only drop its line breaks. Needs a [controller].
  final String Function(String text)? pastedLines;

  Future<void> _paste(TextEditingController controller, String Function(String text) oneLine) async {
    final text = (await Clipboard.getData(Clipboard.kTextPlain))?.text;
    if (text == null || text.isEmpty) return;
    final before = controller.value;
    final at = before.selection.isValid ? before.selection : TextSelection.collapsed(offset: before.text.length);
    final pasted = text.contains('\n') ? oneLine(text) : text;
    final now = at.textBefore(before.text) + pasted + at.textAfter(before.text);
    controller.value = TextEditingValue(
      text: now,
      selection: TextSelection.collapsed(offset: at.start + pasted.length),
    );
    onChanged?.call(now);
  }

  @override
  Widget build(BuildContext context) {
    final c = context.neo;
    final border = OutlineInputBorder(
      borderRadius: BorderRadius.circular(NeoRadius.m),
      borderSide: BorderSide(color: errorText == null ? c.lineStrong : c.red),
    );
    final search = icon == NeoIcons.search;
    final pastes = switch ((controller, pastedLines)) {
      (final controller?, final oneLine?) => () => _paste(controller, oneLine),
      _ => null,
    };
    final field = MergeSemantics(
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        mainAxisSize: MainAxisSize.min,
        children: [
          if (search)
            Semantics(label: label, child: const SizedBox.shrink())
          else
            Padding(
              padding: const EdgeInsets.only(bottom: NeoSpace.s1),
              child: Text(label, style: NeoText.bodyStrong.copyWith(color: c.ink)),
            ),
          TextField(
            key: fieldKey,
            controller: controller,
            obscureText: obscure,
            enabled: enabled,
            autofocus: autofocus,
            keyboardType: keyboardType,
            textInputAction: textInputAction,
            autofillHints: autofillHints,
            onSubmitted: onSubmitted,
            onChanged: onChanged,
            autocorrect: false,
            enableSuggestions:
                !obscure && keyboardType != TextInputType.url && keyboardType != TextInputType.visiblePassword,
            textDirection: textDirection,
            contextMenuBuilder: (context, field) => AdaptiveTextSelectionToolbar.buttonItems(
              anchors: field.contextMenuAnchors,
              buttonItems: [
                for (final item in field.contextMenuButtonItems)
                  if (pastes != null && item.type == ContextMenuButtonType.paste)
                    item.copyWith(
                      onPressed: () {
                        field.hideToolbar();
                        unawaited(pastes());
                      },
                    )
                  else
                    item,
              ],
            ),
            style: NeoText.rowTitle.copyWith(color: c.ink, fontWeight: FontWeight.w400),
            cursorColor: c.ink,
            decoration: InputDecoration(
              hintText: hint ?? (search ? label : null),
              hintStyle: NeoText.rowTitle.copyWith(color: c.ink3, fontWeight: FontWeight.w400),
              isDense: true,
              filled: true,
              fillColor: c.bg,
              prefixIcon: icon == null ? null : Icon(icon, size: 20, color: c.ink2),
              contentPadding: const EdgeInsets.symmetric(horizontal: NeoSpace.s3, vertical: 12),
              border: border,
              enabledBorder: border,
              disabledBorder: border.copyWith(borderSide: BorderSide(color: c.line)),
              focusedBorder: border.copyWith(borderSide: BorderSide(color: c.focus, width: 2)),
            ),
          ),
        ],
      ),
    );
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      mainAxisSize: MainAxisSize.min,
      children: [
        if (pastes == null)
          field
        else
          Actions(
            actions: {PasteTextIntent: CallbackAction<PasteTextIntent>(onInvoke: (_) => unawaited(pastes()))},
            child: field,
          ),
        if (errorText != null)
          Padding(
            padding: const EdgeInsets.only(top: NeoSpace.s1),
            child: Semantics(
              liveRegion: true,
              child: Text(errorText!, style: NeoText.body.copyWith(color: c.red)),
            ),
          ),
      ],
    );
  }
}

/// A sentence that says what went wrong, as a plain row with its mark.
class NoticeBox extends StatelessWidget {
  const NoticeBox({required this.text, super.key, this.icon});

  final String text;
  final IconData? icon;

  @override
  Widget build(BuildContext context) {
    final c = context.neo;
    return Semantics(
      liveRegion: true,
      // A plain row: the mark and one sentence, no box ("Flat").
      child: Padding(
        padding: const EdgeInsets.symmetric(vertical: NeoSpace.s2),
        child: Row(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            if (icon != null) ...[Icon(icon, size: 20, color: c.ink2), const SizedBox(width: NeoSpace.s2)],
            Expanded(
              child: Text(text, style: NeoText.body.copyWith(color: c.ink)),
            ),
          ],
        ),
      ),
    );
  }
}
