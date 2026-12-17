import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';

import '../../../design/design.dart';
import '../../../l10n/l10n.dart';
import '../../settings/setting_target.dart';
import '../policy.dart';
import 'global_shortcuts.dart';
import 'hotkey.dart';

/// Settings' Keyboard group, as concept C has it: Show NeoPBX, Call the
/// selected number, Answer and Hang up, each with its keys. A click on a row
/// waits for new keys; Backspace takes the shortcut away, Esc keeps it.
class ShortcutSettings extends ConsumerStatefulWidget {
  const ShortcutSettings({super.key, this.target});

  final SettingTarget? target;

  @override
  ConsumerState<ShortcutSettings> createState() => _ShortcutSettingsState();
}

class _ShortcutSettingsState extends ConsumerState<ShortcutSettings> {
  ShortcutAction? _waiting;
  ShortcutAction? _invalid;
  final _focus = FocusNode(debugLabel: 'shortcut keys');

  @override
  void dispose() {
    _focus.dispose();
    super.dispose();
  }

  void _wait(ShortcutAction action) {
    setState(() {
      _waiting = action;
      _invalid = null;
    });
    _focus.requestFocus();
  }

  KeyEventResult _onKey(FocusNode node, KeyEvent event) {
    final action = _waiting;
    if (action == null || event is! KeyDownEvent) return KeyEventResult.ignored;
    final key = event.logicalKey;
    final held = HardwareKeyboard.instance.logicalKeysPressed;
    final modifiers = {
      LogicalKeyboardKey.controlLeft, LogicalKeyboardKey.controlRight, //
      LogicalKeyboardKey.altLeft, LogicalKeyboardKey.altRight,
      LogicalKeyboardKey.shiftLeft, LogicalKeyboardKey.shiftRight,
      LogicalKeyboardKey.metaLeft, LogicalKeyboardKey.metaRight,
    };
    if (modifiers.contains(key)) return KeyEventResult.handled;
    final plain = held.difference({key}).every((k) => !modifiers.contains(k));
    if (key == LogicalKeyboardKey.escape && plain) {
      setState(() => _waiting = null);
      return KeyEventResult.handled;
    }
    if ((key == LogicalKeyboardKey.backspace || key == LogicalKeyboardKey.delete) && plain) {
      setState(() => _waiting = null);
      unawaited(ref.read(hotkeySettingsProvider.notifier).set(action, null));
      return KeyEventResult.handled;
    }
    final hotkey = Hotkey.fromKey(key, held);
    setState(() {
      _waiting = null;
      _invalid = hotkey == null || !hotkey.valid ? action : null;
    });
    if (hotkey != null && hotkey.valid) unawaited(ref.read(hotkeySettingsProvider.notifier).set(action, hotkey));
    return KeyEventResult.handled;
  }

  @override
  Widget build(BuildContext context) {
    final l10n = context.l10n;
    final c = context.neo;
    final supported = ref.watch(globalShortcutsSupportedProvider).value;
    final keys = ref.watch(hotkeySettingsProvider).value ?? const {};
    final taken = ref.watch(shortcutConflictsProvider);
    final fixed = (ref.watch(desktopPolicyProvider).value ?? DesktopPolicy.none).shortcuts;
    final linux = defaultTargetPlatform == TargetPlatform.linux;

    String title(ShortcutAction a) => switch (a) {
      ShortcutAction.show => l10n.desktopTrayShow,
      ShortcutAction.callSelection => l10n.desktopShortcutCallSelection,
      ShortcutAction.answer => l10n.answer,
      ShortcutAction.hangUp => l10n.callHangUp,
    };
    IconData icon(ShortcutAction a) => switch (a) {
      ShortcutAction.show => NeoIcons.window,
      ShortcutAction.callSelection => NeoIcons.paste,
      ShortcutAction.answer => NeoIcons.call,
      ShortcutAction.hangUp => NeoIcons.end,
    };
    String? subtitle(ShortcutAction a) {
      if (fixed.containsKey(a)) return l10n.desktopPolicySet;
      if (_waiting == a) return l10n.desktopShortcutPress;
      if (_invalid == a) return l10n.desktopShortcutInvalid;
      if (taken.contains(a)) return l10n.desktopShortcutTaken;
      if (a == ShortcutAction.callSelection) return linux ? l10n.desktopShortcutSelect : l10n.desktopShortcutCopy;
      return null;
    }

    return Focus(
      focusNode: _focus,
      onKeyEvent: _onKey,
      child: LayoutBuilder(
        builder: (context, box) => Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: <Widget>[
            if (supported == false)
              Padding(
                key: const ValueKey('desktop-shortcuts-unsupported'),
                padding: const EdgeInsets.symmetric(vertical: NeoSpace.s2),
                child: Text(l10n.desktopShortcutWayland, style: NeoText.caption.copyWith(color: c.ink2)),
              )
            else
              for (final a in ShortcutAction.values)
                // The rows of every other topic: icon, words, and the keys where the chevron goes
                LineRow(
                  key: ValueKey('desktop-shortcut-${a.name}'),
                  icon: icon(a),
                  label: title(a),
                  // The whole sentence, over as many lines as it needs.
                  subtitleWidget: switch (subtitle(a)) {
                    final String text => Text(
                      text,
                      style: NeoText.body.copyWith(color: taken.contains(a) || _invalid == a ? c.red : c.ink2),
                    ),
                    null => null,
                  },
                  onPressed: fixed.containsKey(a) ? null : () => _wait(a),
                  // The keys take at most part of the row and break only after a +, so the action's
                  // name keeps the room for its words in every language and text size
                  trailing: ConstrainedBox(
                    constraints: BoxConstraints(maxWidth: box.maxWidth * 0.4),
                    child: Text(
                      _waiting == a
                          ? '…'
                          : (keys[a]?.display(HotkeyWords.of(l10n), platform: defaultTargetPlatform) ??
                                    l10n.desktopShortcutNone)
                                .replaceAll('+', '+\u200B'),
                      textAlign: TextAlign.end,
                      // Read out without the break marks
                      semanticsLabel: _waiting == a
                          ? null
                          : keys[a]?.display(HotkeyWords.of(l10n), platform: defaultTargetPlatform),
                      style: NeoText.body.copyWith(
                        color: taken.contains(a) || _invalid == a ? c.red : c.ink2,
                        fontFeatures: const [FontFeature.tabularFigures()],
                      ),
                    ),
                  ),
                ),
          ].map((row) => widget.target?.mark(row) ?? row).toList(),
        ),
      ),
    );
  }
}
