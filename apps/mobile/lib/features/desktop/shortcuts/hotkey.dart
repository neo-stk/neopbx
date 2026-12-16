import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart';

import '../../../l10n/gen/app_localizations.dart';

/// What a shortcut outside the app's window does.
enum ShortcutAction {
  /// Brings NeoPBX up with the field ready to type.
  show,

  /// Calls the number selected (Linux) or copied in another program.
  callSelection,

  /// Answers the ringing call.
  answer,

  /// Ends the call, or declines the ringing one.
  hangUp,
}

/// Concept C's keys.
const defaultHotkeys = {
  ShortcutAction.show: Hotkey(ctrl: true, shift: true, key: 'Space'),
  ShortcutAction.callSelection: Hotkey(ctrl: true, shift: true, key: 'D'),
  ShortcutAction.answer: Hotkey(ctrl: true, shift: true, key: 'A'),
  ShortcutAction.hangUp: Hotkey(ctrl: true, shift: true, key: 'E'),
};

/// The keys a shortcut may end on: the names the runners map to their key
/// codes.
final hotkeyKeys = <String>{
  ...{for (var c = 0x41; c <= 0x5A; c++) String.fromCharCode(c)},
  ...{for (var d = 0; d <= 9; d++) '$d'},
  ...{for (var f = 1; f <= 12; f++) 'F$f'},
  'Space', 'Enter', 'Tab', 'Backspace', 'Delete', 'Insert', 'Home', 'End', 'PageUp', 'PageDown', //
  'Up', 'Down', 'Left', 'Right',
};

/// A key with its modifiers, written as people read it: "Ctrl+Shift+D".
@immutable
class Hotkey {
  const Hotkey({required this.key, this.ctrl = false, this.alt = false, this.shift = false, this.meta = false});

  final bool ctrl;
  final bool alt;
  final bool shift;

  /// The Windows key, Command on a Mac, Super on Linux.
  final bool meta;
  final String key;

  /// A shortcut needs a modifier besides Shift, or it steals typing.
  bool get valid => hotkeyKeys.contains(key) && (ctrl || alt || meta);

  /// "Ctrl+Shift+D" (macOS writes Command as "Cmd"); null for anything else.
  static Hotkey? parse(String text) {
    final parts = text.split('+').map((p) => p.trim()).where((p) => p.isNotEmpty).toList();
    if (parts.length < 2) return null;
    var ctrl = false, alt = false, shift = false, meta = false;
    for (final m in parts.sublist(0, parts.length - 1)) {
      switch (m.toLowerCase()) {
        case 'ctrl' || 'control':
          ctrl = true;
        case 'alt' || 'option':
          alt = true;
        case 'shift':
          shift = true;
        case 'meta' || 'super' || 'win' || 'cmd' || 'command':
          meta = true;
        default:
          return null;
      }
    }
    final last = parts.last;
    final key = last.length == 1 ? last.toUpperCase() : last;
    final h = Hotkey(key: key, ctrl: ctrl, alt: alt, shift: shift, meta: meta);
    return h.valid ? h : null;
  }

  /// The shortcut from a key pressed in the app with the modifiers held, or
  /// null for a modifier alone or a key no runner knows.
  static Hotkey? fromKey(LogicalKeyboardKey key, Set<LogicalKeyboardKey> held) {
    final name = _keyName(key);
    if (name == null) return null;
    bool any(List<LogicalKeyboardKey> keys) => keys.any(held.contains);
    return Hotkey(
      key: name,
      ctrl: any([LogicalKeyboardKey.controlLeft, LogicalKeyboardKey.controlRight, LogicalKeyboardKey.control]),
      alt: any([LogicalKeyboardKey.altLeft, LogicalKeyboardKey.altRight, LogicalKeyboardKey.alt]),
      shift: any([LogicalKeyboardKey.shiftLeft, LogicalKeyboardKey.shiftRight, LogicalKeyboardKey.shift]),
      meta: any([LogicalKeyboardKey.metaLeft, LogicalKeyboardKey.metaRight, LogicalKeyboardKey.meta]),
    );
  }

  static String? _keyName(LogicalKeyboardKey key) {
    final special = {
      LogicalKeyboardKey.space: 'Space',
      LogicalKeyboardKey.enter: 'Enter',
      LogicalKeyboardKey.tab: 'Tab',
      LogicalKeyboardKey.backspace: 'Backspace',
      LogicalKeyboardKey.delete: 'Delete',
      LogicalKeyboardKey.insert: 'Insert',
      LogicalKeyboardKey.home: 'Home',
      LogicalKeyboardKey.end: 'End',
      LogicalKeyboardKey.pageUp: 'PageUp',
      LogicalKeyboardKey.pageDown: 'PageDown',
      LogicalKeyboardKey.arrowUp: 'Up',
      LogicalKeyboardKey.arrowDown: 'Down',
      LogicalKeyboardKey.arrowLeft: 'Left',
      LogicalKeyboardKey.arrowRight: 'Right',
    }[key];
    if (special != null) return special;
    final label = key.keyLabel.toUpperCase();
    return hotkeyKeys.contains(label) ? label : null;
  }

  /// How the person sees it ([label] is how it is kept): on macOS the
  /// system's symbols in its order (⌃⌥⇧⌘) before the key, elsewhere the
  /// modifier names of the person's language joined by +, the Windows key
  /// as Win on Windows and Super on Linux.
  String display(HotkeyWords words, {required TargetPlatform platform}) {
    final name = key == 'Space' ? words.space : key;
    if (platform == TargetPlatform.macOS) {
      return [if (ctrl) '⌃', if (alt) '⌥', if (shift) '⇧', if (meta) '⌘', _macKeys[key] ?? name].join();
    }
    return [
      if (ctrl) words.ctrl,
      if (alt) words.alt,
      if (shift) words.shift,
      if (meta) platform == TargetPlatform.windows ? 'Win' : 'Super',
      name,
    ].join('+');
  }

  /// The keys macOS writes as symbols.
  static const _macKeys = {
    'Enter': '↩',
    'Tab': '⇥',
    'Backspace': '⌫',
    'Delete': '⌦',
    'Home': '↖',
    'End': '↘',
    'PageUp': '⇞',
    'PageDown': '⇟',
    'Up': '↑',
    'Down': '↓',
    'Left': '←',
    'Right': '→',
  };

  /// How it is kept and read back ([parse]): "Ctrl+Shift+D", the same in
  /// every language; macOS says Cmd for the Command key.
  String label({bool mac = false}) => [
    if (ctrl) 'Ctrl',
    if (alt) mac ? 'Option' : 'Alt',
    if (shift) 'Shift',
    if (meta) mac ? 'Cmd' : 'Super',
    key,
  ].join('+');

  @override
  String toString() => label();

  /// What the runners take.
  Map<String, Object> toMap() => {'key': key, 'ctrl': ctrl, 'alt': alt, 'shift': shift, 'meta': meta};

  @override
  bool operator ==(Object other) =>
      other is Hotkey &&
      other.key == key &&
      other.ctrl == ctrl &&
      other.alt == alt &&
      other.shift == shift &&
      other.meta == meta;

  @override
  int get hashCode => Object.hash(key, ctrl, alt, shift, meta);
}

/// The words of the person's language for the modifiers and Space, for
/// [Hotkey.display]: "Strg", "Umschalt" and "Leertaste" in German.
@immutable
class HotkeyWords {
  const HotkeyWords({this.ctrl = 'Ctrl', this.alt = 'Alt', this.shift = 'Shift', this.space = 'Space'});

  HotkeyWords.of(AppLocalizations l10n)
    : ctrl = l10n.desktopKeyCtrl,
      alt = l10n.desktopKeyAlt,
      shift = l10n.desktopKeyShift,
      space = l10n.desktopKeySpace;

  final String ctrl;
  final String alt;
  final String shift;
  final String space;
}
