import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../../app/providers.dart';
import '../../../core/platform/desktop_platform.dart';
import '../../calls/call_providers.dart';
import '../../calls/call_state.dart';
import '../../dialpad/number_format.dart';
import '../policy.dart';
import '../strip/strip_state.dart';
import 'hotkey.dart';

/// Shortcuts that work while another program is in front.
abstract interface class GlobalShortcuts {
  /// Whether this desktop lets an app have them (not GNOME and KDE on
  /// Wayland, which keep the keyboard to the program in front).
  Future<bool> supported();

  /// Takes [keys] in place of the ones before; answers the actions whose
  /// keys another program holds.
  Future<Set<ShortcutAction>> register(Map<ShortcutAction, Hotkey> keys);

  Stream<ShortcutAction> get pressed;

  /// The text selected in any program (Linux's primary selection); null
  /// where the system keeps none, and the clipboard is the place to look.
  Future<String?> selection();
}

/// None: phones and tests.
class NoGlobalShortcuts implements GlobalShortcuts {
  const NoGlobalShortcuts();

  @override
  Future<bool> supported() async => false;

  @override
  Future<Set<ShortcutAction>> register(Map<ShortcutAction, Hotkey> keys) async => const {};

  @override
  Stream<ShortcutAction> get pressed => const Stream.empty();

  @override
  Future<String?> selection() async => null;
}

/// `org.neopbx.app/shortcuts` in the runners: `RegisterHotKey` on Windows
/// (`windows/runner/desktop_shortcuts.cpp`), Carbon's `RegisterEventHotKey`
/// on macOS (`ShortcutsPlugin`), `XGrabKey` on X11
/// (`linux/runner/desktop_shortcuts.cc`).
class PlatformGlobalShortcuts implements GlobalShortcuts {
  PlatformGlobalShortcuts([MethodChannel? channel]) : _channel = channel ?? defaultChannel {
    _channel.setMethodCallHandler((call) async {
      if (call.method != 'onPressed') return;
      final action = ShortcutAction.values.where((a) => a.name == call.arguments).firstOrNull;
      if (action != null) _pressed.add(action);
    });
  }

  static const defaultChannel = MethodChannel('org.neopbx.app/shortcuts');
  final MethodChannel _channel;
  final _pressed = StreamController<ShortcutAction>.broadcast();

  @override
  Future<bool> supported() async {
    try {
      return await _channel.invokeMethod<bool>('supported') ?? false;
    } on MissingPluginException {
      return false;
    }
  }

  @override
  Future<Set<ShortcutAction>> register(Map<ShortcutAction, Hotkey> keys) async {
    try {
      final taken = await _channel.invokeListMethod<String>('register', [
        for (final e in keys.entries) {'id': e.key.name, ...e.value.toMap()},
      ]);
      return {for (final id in taken ?? const <String>[]) ...ShortcutAction.values.where((a) => a.name == id)};
    } on MissingPluginException {
      return const {};
    }
  }

  @override
  Stream<ShortcutAction> get pressed => _pressed.stream;

  @override
  Future<String?> selection() async {
    try {
      return await _channel.invokeMethod<String>('selection');
    } on MissingPluginException {
      return null;
    }
  }
}

final globalShortcutsProvider = Provider<GlobalShortcuts>(
  (ref) => isDesktopPlatform ? PlatformGlobalShortcuts() : const NoGlobalShortcuts(),
);

String _prefKey(ShortcutAction a) => 'desktop.shortcut.${a.name}';

/// The person's shortcuts; an action without one is missing. Concept C's
/// keys until the person changes them.
final hotkeySettingsProvider = AsyncNotifierProvider<HotkeySettings, Map<ShortcutAction, Hotkey>>(HotkeySettings.new);

class HotkeySettings extends AsyncNotifier<Map<ShortcutAction, Hotkey>> {
  @override
  Future<Map<ShortcutAction, Hotkey>> build() async {
    final prefs = ref.watch(preferencesProvider);
    final out = <ShortcutAction, Hotkey>{};
    for (final a in ShortcutAction.values) {
      final saved = await prefs.getString(_prefKey(a));
      final key = saved == null ? defaultHotkeys[a] : Hotkey.parse(saved);
      if (key != null) out[a] = key;
    }
    // The administrator's shortcuts win; keys they take leave the others.
    final fixed = (await ref.watch(desktopPolicyProvider.future)).shortcuts;
    for (final e in fixed.entries) {
      out.remove(e.key);
      final key = e.value;
      if (key == null) continue;
      out.removeWhere((a, k) => k == key && !fixed.containsKey(a));
      out[e.key] = key;
    }
    return out;
  }

  /// Sets [action]'s keys, or none with null. Keys another action has move
  /// here: one shortcut, one action.
  Future<void> set(ShortcutAction action, Hotkey? key) async {
    final fixed = (await ref.read(desktopPolicyProvider.future)).shortcuts;
    if (fixed.containsKey(action)) return;
    // Keys an administrator gave another action stay there.
    if (key != null && fixed.values.contains(key)) return;
    final prefs = ref.read(preferencesProvider);
    final next = {...await future};
    if (key == null) {
      next.remove(action);
    } else {
      // One shortcut, one action, also among the person's own keys that a
      // policy covers now: they come back when it goes.
      for (final other in ShortcutAction.values.where((a) => a != action)) {
        final saved = await prefs.getString(_prefKey(other));
        final personal = saved == null ? defaultHotkeys[other] : Hotkey.parse(saved);
        if (personal == key) await prefs.setString(_prefKey(other), 'none');
        if (next[other] == key && !fixed.containsKey(other)) next.remove(other);
      }
      next[action] = key;
    }
    await prefs.setString(_prefKey(action), key?.label() ?? 'none');
    state = AsyncData(next);
  }
}

/// Whether this desktop lets the app have shortcuts outside its window.
final globalShortcutsSupportedProvider = FutureProvider<bool>((ref) => ref.watch(globalShortcutsProvider).supported());

/// The actions whose keys another program holds.
final shortcutConflictsProvider = NotifierProvider<ShortcutConflicts, Set<ShortcutAction>>(ShortcutConflicts.new);

class ShortcutConflicts extends Notifier<Set<ShortcutAction>> {
  @override
  Set<ShortcutAction> build() => const {};

  // ignore: use_setters_to_change_properties
  void set(Set<ShortcutAction> taken) => state = taken;
}

/// Registers the person's shortcuts and does what each one says.
final shortcutsProvider = Provider<void>((ref) {
  if (!isDesktopPlatform) return;
  final shortcuts = ref.watch(globalShortcutsProvider);
  ref.listen<AsyncValue<Map<ShortcutAction, Hotkey>>>(hotkeySettingsProvider, (prev, next) {
    final keys = next.value;
    if (keys == null) return;
    unawaited(
      shortcuts
          .register(keys)
          .then((taken) => ref.read(shortcutConflictsProvider.notifier).set(taken))
          .catchError((Object _) {}),
    );
  }, fireImmediately: true);
  final sub = shortcuts.pressed.listen((action) => unawaited(_act(ref, action, shortcuts)));
  ref.onDispose(sub.cancel);
});

Future<void> _act(Ref ref, ShortcutAction action, GlobalShortcuts shortcuts) async {
  final window = ref.read(desktopWindowProvider);
  final source = ref.read(callStateSourceProvider);
  final call = source.current;
  switch (action) {
    case ShortcutAction.show:
      await window.show();
      ref.read(stripProvider.notifier).dial();
    case ShortcutAction.callSelection:
      var text = await shortcuts.selection() ?? '';
      // Without a number in it an older copy may be meant, but not for one that cannot be read, such as two
      // numbers with only a blank between them
      final country = ref.read(systemCountryProvider).value;
      if (pastedNumbers(text, country: country).isEmpty &&
          text.replaceAll(RegExp(r'\D'), '').length < 7 &&
          !holdsSeparateHelpNumber(text)) {
        text = (await Clipboard.getData(Clipboard.kTextPlain))?.text ?? '';
      }
      final selected = selectedNumber(text, country: country);
      if (selected.call case final number?) {
        await ref.read(callStarterProvider).call(number);
      } else {
        // Several numbers show to pick from; a text without a clear one waits in the field
        await window.show();
        final strip = ref.read(stripProvider.notifier)..dial();
        final field = selected.choose.isNotEmpty ? text : selected.fill;
        if (field.contains(RegExp(r'\d'))) strip.type(onOneLine(field, country: country));
      }
    case ShortcutAction.answer:
      if (call?.phase == CallPhase.incoming) source.actions.answer();
    case ShortcutAction.hangUp:
      if (call == null) return;
      if (call.phase == CallPhase.incoming) {
        source.actions.decline();
      } else {
        source.actions.hangUp();
      }
  }
}

/// The keys for the tray menu's Show NeoPBX, as the person reads them. The
/// Linux tray menu gets them as names, and the panel writes them itself.
String showShortcutLabel(Map<ShortcutAction, Hotkey>? keys, HotkeyWords words, {TargetPlatform? platform}) {
  final key = keys?[ShortcutAction.show];
  final on = platform ?? defaultTargetPlatform;
  if (key == null) return '';
  return on == TargetPlatform.linux ? key.label() : key.display(words, platform: on);
}
