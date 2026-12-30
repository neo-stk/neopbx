import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:neopbx/app/providers.dart';
import 'package:neopbx/core/platform/desktop_window.dart';
import 'package:neopbx/core/storage/stores.dart';
import 'package:neopbx/design/design.dart';
import 'package:neopbx/features/calls/call_providers.dart';
import 'package:neopbx/features/calls/call_samples.dart';
import 'package:neopbx/features/calls/call_state.dart';
import 'package:neopbx/features/desktop/policy.dart';
import 'package:neopbx/features/desktop/shortcuts/global_shortcuts.dart';
import 'package:neopbx/features/desktop/shortcuts/hotkey.dart';
import 'package:neopbx/features/desktop/shortcuts/shortcut_settings.dart';
import 'package:neopbx/features/desktop/strip/strip_state.dart';
import 'package:neopbx/l10n/l10n.dart';

class _Shortcuts implements GlobalShortcuts {
  _Shortcuts({this.taken = const {}, this.selected});

  /// Keys another program holds.
  final Set<Hotkey> taken;
  String? selected;
  final registered = <Map<ShortcutAction, Hotkey>>[];
  final _pressed = StreamController<ShortcutAction>.broadcast();

  void press(ShortcutAction a) => _pressed.add(a);

  @override
  Future<bool> supported() async => true;

  @override
  Future<Set<ShortcutAction>> register(Map<ShortcutAction, Hotkey> keys) async {
    registered.add(keys);
    return {
      for (final e in keys.entries)
        if (taken.contains(e.value)) e.key,
    };
  }

  @override
  Stream<ShortcutAction> get pressed => _pressed.stream;

  @override
  Future<String?> selection() async => selected;
}

class _Calls implements CallStateSource {
  _Calls(this.current);

  @override
  CallViewState? current;
  final done = <String>[];

  @override
  Stream<CallViewState?> get changes => const Stream.empty();

  @override
  CallActions get actions => _Recorded(done);

  @override
  bool get microphoneAllowed => true;
}

class _Recorded implements CallActions {
  _Recorded(this.done);

  final List<String> done;

  @override
  void answer() => done.add('answer');

  @override
  void decline() => done.add('decline');

  @override
  void hangUp() => done.add('hangUp');

  @override
  dynamic noSuchMethod(Invocation invocation) => null;
}

class _Starter implements CallStarter {
  final called = <String>[];

  @override
  Future<void> call(String target) async => called.add(target);
}

void main() {
  group('Hotkey', () {
    test('shows keys in the person\'s language, and on macOS with its symbols in its order (#1466)', () {
      final keys = Hotkey.parse('Ctrl+Shift+Space')!;
      const german = HotkeyWords(ctrl: 'Strg', alt: 'Alt', shift: 'Umschalt', space: 'Leertaste');
      expect(keys.display(german, platform: TargetPlatform.windows), 'Strg+Umschalt+Leertaste');
      expect(keys.display(const HotkeyWords(), platform: TargetPlatform.linux), 'Ctrl+Shift+Space');
      // Kept the same in every language: what the settings store and read back
      expect(keys.label(), 'Ctrl+Shift+Space');
      // macOS: ⌃⌥⇧⌘ in that order before the key, the key's own symbol where macOS has one
      const all = Hotkey(ctrl: true, alt: true, shift: true, meta: true, key: 'Up');
      expect(all.display(german, platform: TargetPlatform.macOS), '⌃⌥⇧⌘↑');
      expect(Hotkey.parse('Cmd+Option+Space')!.display(german, platform: TargetPlatform.macOS), '⌥⌘Leertaste');
      // The Windows key: Win on Windows, Super on Linux
      const win = Hotkey(meta: true, shift: true, key: 'D');
      expect(win.display(const HotkeyWords(), platform: TargetPlatform.windows), 'Shift+Win+D');
      expect(win.display(const HotkeyWords(), platform: TargetPlatform.linux), 'Shift+Super+D');
      // The tray: names for the Linux panel, which writes them itself; the shown form elsewhere
      final shown = {ShortcutAction.show: keys};
      expect(showShortcutLabel(shown, german, platform: TargetPlatform.linux), 'Ctrl+Shift+Space');
      expect(showShortcutLabel(shown, german, platform: TargetPlatform.windows), 'Strg+Umschalt+Leertaste');
      expect(showShortcutLabel(shown, german, platform: TargetPlatform.macOS), '⌃⇧Leertaste');
      expect(showShortcutLabel(null, german), '');
    });

    test('reads and writes "Ctrl+Shift+D"; Shift alone is typing', () {
      expect(Hotkey.parse('ctrl+shift+d'), const Hotkey(ctrl: true, shift: true, key: 'D'));
      expect(Hotkey.parse('Cmd+Option+Space')!.label(mac: true), 'Option+Cmd+Space');
      expect(Hotkey.parse('Ctrl+Shift+Space')!.label(), 'Ctrl+Shift+Space');
      expect(Hotkey.parse('Shift+D'), isNull);
      expect(Hotkey.parse('D'), isNull);
      expect(Hotkey.parse('Ctrl+Hyper+D'), isNull);
      expect(Hotkey.parse('Ctrl+Ö'), isNull, reason: 'a key the runners cannot map');
    });

    test('from the keys pressed in the app', () {
      final h = Hotkey.fromKey(LogicalKeyboardKey.keyK, {
        LogicalKeyboardKey.controlLeft,
        LogicalKeyboardKey.altRight,
        LogicalKeyboardKey.keyK,
      });
      expect(h, const Hotkey(ctrl: true, alt: true, key: 'K'));
      expect(Hotkey.fromKey(LogicalKeyboardKey.f5, {LogicalKeyboardKey.metaLeft})!.label(), 'Super+F5');
      expect(Hotkey.fromKey(LogicalKeyboardKey.keyK, {LogicalKeyboardKey.keyK})!.valid, isFalse);
    });
  });

  group('shortcuts', () {
    late _Shortcuts shortcuts;
    late _Calls calls;
    late _Starter starter;
    late FixedDesktopWindow window;
    late MemoryPreferencesStore prefs;

    ProviderContainer start({CallViewState? call, String? selected, Set<Hotkey> taken = const {}}) {
      shortcuts = _Shortcuts(taken: taken, selected: selected);
      calls = _Calls(call);
      starter = _Starter();
      window = FixedDesktopWindow();
      prefs = MemoryPreferencesStore();
      final c = ProviderContainer(
        overrides: [
          preferencesProvider.overrideWithValue(prefs),
          secretStoreProvider.overrideWithValue(MemorySecretStore()),
          globalShortcutsProvider.overrideWithValue(shortcuts),
          policyReaderProvider.overrideWithValue(() async => PolicyFile.none),
          callStateSourceProvider.overrideWithValue(calls),
          callStarterProvider.overrideWithValue(starter),
          desktopWindowProvider.overrideWithValue(window),
        ],
      );
      addTearDown(c.dispose);
      c.listen(shortcutsProvider, (_, _) {});
      return c;
    }

    Future<void> settle() => Future<void>.delayed(const Duration(milliseconds: 20));

    setUp(() => debugDefaultTargetPlatformOverride = TargetPlatform.linux);
    tearDown(() => debugDefaultTargetPlatformOverride = null);

    test('concept C\'s keys until changed; one shortcut, one action; none is kept', () async {
      final c = start(taken: {defaultHotkeys[ShortcutAction.answer]!});
      await settle();
      expect(shortcuts.registered.last, defaultHotkeys);
      expect(c.read(shortcutConflictsProvider), {ShortcutAction.answer});

      // Answer takes Hang up's keys: Hang up has none now.
      await c.read(hotkeySettingsProvider.notifier).set(ShortcutAction.answer, defaultHotkeys[ShortcutAction.hangUp]);
      await settle();
      expect(shortcuts.registered.last[ShortcutAction.answer], defaultHotkeys[ShortcutAction.hangUp]);
      expect(shortcuts.registered.last.containsKey(ShortcutAction.hangUp), isFalse);
      expect(await prefs.getString('desktop.shortcut.hangUp'), 'none');
      expect(c.read(shortcutConflictsProvider), isEmpty);

      // Read back after a restart.
      final again = ProviderContainer(overrides: [preferencesProvider.overrideWithValue(prefs)]);
      addTearDown(again.dispose);
      final keys = await again.read(hotkeySettingsProvider.future);
      expect(keys[ShortcutAction.answer], defaultHotkeys[ShortcutAction.hangUp]);
      expect(keys.containsKey(ShortcutAction.hangUp), isFalse);
    });

    test('Show NeoPBX brings the window up with the field open', () async {
      final c = start();
      await settle();
      shortcuts.press(ShortcutAction.show);
      await settle();
      expect(window.events, ['show']);
      expect(c.read(stripProvider).expanded, isTrue);
    });

    test('the selected number is called; without one the field opens', () async {
      start(selected: 'Call Lea on +49 30 23125 202 after lunch');
      await settle();
      shortcuts.press(ShortcutAction.callSelection);
      await settle();
      expect(starter.called, ['+493023125202']);
      expect(window.events, isEmpty);

      shortcuts.selected = 'no number here';
      TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(
        SystemChannels.platform,
        (call) async => call.method == 'Clipboard.getData' ? {'text': 'nothing either'} : null,
      );
      addTearDown(
        () => TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(
          SystemChannels.platform,
          null,
        ),
      );
      shortcuts.press(ShortcutAction.callSelection);
      await settle();
      expect(starter.called, hasLength(1));
      expect(window.events, ['show']);
    });

    test('a copied number when nothing is selected', () async {
      start();
      TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(
        SystemChannels.platform,
        (call) async => call.method == 'Clipboard.getData' ? {'text': '030 23125 417'} : null,
      );
      addTearDown(
        () => TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(
          SystemChannels.platform,
          null,
        ),
      );
      await settle();
      shortcuts.press(ShortcutAction.callSelection);
      await settle();
      expect(starter.called, ['03023125417']);

      // An emergency number is selected beside another: the copied one is not meant
      shortcuts.selected = '030 23125 417 / 112';
      shortcuts.press(ShortcutAction.callSelection);
      await settle();
      expect(starter.called, hasLength(1));
      expect(window.events, ['show']);
    });

    test('the shortcut calls the number that is meant, never an emergency number out of a text', () async {
      final c = start(selected: 'Notruf 112, Büro 030 23125 417');
      await settle();
      shortcuts.press(ShortcutAction.callSelection);
      await settle();
      expect(starter.called, ['03023125417']);
      for (final (text, field) in [
        ('Emergency: 112', '112'),
        ('030 23125 417 030 23125 418', '030 23125 417 030 23125 418'),
      ]) {
        shortcuts.selected = text;
        shortcuts.press(ShortcutAction.callSelection);
        await settle();
        expect(c.read(stripProvider).query, field);
      }
      expect(starter.called, hasLength(1));
      shortcuts.selected = '112';
      shortcuts.press(ShortcutAction.callSelection);
      await settle();
      expect(starter.called, ['03023125417', '112']);
    });

    test('two selected numbers open the field with both to pick from (#1037)', () async {
      final c = start(selected: 'Tel 030 23125 417\nFax 030 23125 418');
      await settle();
      shortcuts.press(ShortcutAction.callSelection);
      await settle();
      expect(starter.called, isEmpty);
      expect(window.events, ['show']);
      expect(c.read(stripProvider).query, 'Tel 030 23125 417 | Fax 030 23125 418');
    });

    test('Answer answers a ringing call; Hang up declines it, or ends a running one', () async {
      start(call: CallSamples.incoming);
      await settle();
      shortcuts
        ..press(ShortcutAction.answer)
        ..press(ShortcutAction.hangUp);
      await settle();
      expect(calls.done, ['answer', 'decline']);

      calls.current = CallSamples.active;
      shortcuts
        ..press(ShortcutAction.answer)
        ..press(ShortcutAction.hangUp);
      await settle();
      expect(calls.done, ['answer', 'decline', 'hangUp'], reason: 'nothing to answer in a running call');
    });
  });

  group('Keyboard settings', () {
    Future<(ProviderContainer, MemoryPreferencesStore)> pump(
      WidgetTester tester, {
      bool dark = false,
      Set<Hotkey> taken = const {},
      Locale? locale,
      double text = 1,
      double width = 400,
      double height = 420,
    }) async {
      final prefs = MemoryPreferencesStore();
      final shortcuts = _Shortcuts(taken: taken);
      tester.view
        ..physicalSize = Size(width, height)
        ..devicePixelRatio = 1;
      tester.platformDispatcher.textScaleFactorTestValue = text;
      addTearDown(tester.platformDispatcher.clearTextScaleFactorTestValue);
      addTearDown(tester.view.reset);
      final colors = dark ? neoDark : neoLight;
      await tester.pumpWidget(
        ProviderScope(
          overrides: [
            preferencesProvider.overrideWithValue(prefs),
            secretStoreProvider.overrideWithValue(MemorySecretStore()),
            globalShortcutsProvider.overrideWithValue(shortcuts),
            policyReaderProvider.overrideWithValue(() async => PolicyFile.none),
          ],
          child: MaterialApp(
            debugShowCheckedModeBanner: false,
            locale: locale,
            theme: neoTheme(colors),
            supportedLocales: AppLocalizations.supportedLocales,
            localizationsDelegates: AppLocalizations.localizationsDelegates,
            home: Scaffold(
              backgroundColor: colors.bg,
              body: const Padding(padding: EdgeInsets.all(NeoSpace.s4), child: ShortcutSettings()),
            ),
          ),
        ),
      );
      final container = ProviderScope.containerOf(tester.element(find.byType(ShortcutSettings)));
      container.listen(shortcutsProvider, (_, _) {});
      await tester.pumpAndSettle();
      return (container, prefs);
    }

    testWidgets('in German with large text at the window\'s width, no action\'s name is broken inside a word (#1466)', (
      tester,
    ) async {
      debugDefaultTargetPlatformOverride = TargetPlatform.windows;
      try {
        await pump(tester, locale: const Locale('de'), text: 1.5, width: 340, height: 1200);
        final title = find.text('NeoPBX zeigen');
        expect(title, findsOneWidget);
        final style = tester.widget<Text>(title).style;
        for (final word in ['NeoPBX', 'zeigen']) {
          final painter = TextPainter(
            text: TextSpan(text: word, style: style),
            textDirection: TextDirection.ltr,
            textScaler: const TextScaler.linear(1.5),
          )..layout();
          expect(tester.getSize(title).width, greaterThanOrEqualTo(painter.width - 0.5), reason: '$word is broken');
        }
        expect(find.text(_shown('Strg+Umschalt+Leertaste')), findsOneWidget);
      } finally {
        debugDefaultTargetPlatformOverride = null;
      }
    });

    testWidgets('a click waits for keys; Backspace takes the shortcut away; Esc keeps it', (tester) async {
      debugDefaultTargetPlatformOverride = TargetPlatform.windows;
      try {
        final (_, prefs) = await pump(tester);
        expect(find.text(_shown('Ctrl+Shift+A')), findsOneWidget);

        await tester.tap(find.byKey(const ValueKey('desktop-shortcut-answer')));
        await tester.pump();
        expect(find.text('Press the keys, or Backspace for none'), findsOneWidget);
        await tester.sendKeyDownEvent(LogicalKeyboardKey.controlLeft);
        await tester.sendKeyDownEvent(LogicalKeyboardKey.altLeft);
        await tester.sendKeyEvent(LogicalKeyboardKey.keyK);
        await tester.sendKeyUpEvent(LogicalKeyboardKey.altLeft);
        await tester.sendKeyUpEvent(LogicalKeyboardKey.controlLeft);
        await tester.pumpAndSettle();
        expect(find.text(_shown('Ctrl+Alt+K')), findsOneWidget);
        expect(await prefs.getString('desktop.shortcut.answer'), 'Ctrl+Alt+K');

        // A letter without a modifier is typing: refused.
        await tester.tap(find.byKey(const ValueKey('desktop-shortcut-answer')));
        await tester.pump();
        await tester.sendKeyEvent(LogicalKeyboardKey.keyK);
        await tester.pumpAndSettle();
        expect(find.textContaining('This shortcut does not work'), findsOneWidget);
        expect(await prefs.getString('desktop.shortcut.answer'), 'Ctrl+Alt+K');

        await tester.tap(find.byKey(const ValueKey('desktop-shortcut-hangUp')));
        await tester.pump();
        await tester.sendKeyEvent(LogicalKeyboardKey.escape);
        await tester.pumpAndSettle();
        expect(find.text(_shown('Ctrl+Shift+E')), findsOneWidget, reason: 'Esc keeps it');

        await tester.tap(find.byKey(const ValueKey('desktop-shortcut-hangUp')));
        await tester.pump();
        await tester.sendKeyEvent(LogicalKeyboardKey.backspace);
        await tester.pumpAndSettle();
        expect(find.text('None'), findsOneWidget);
        expect(await prefs.getString('desktop.shortcut.hangUp'), 'none');
      } finally {
        debugDefaultTargetPlatformOverride = null;
      }
    });

    for (final dark in [false, true]) {
      testWidgets('golden, ${dark ? 'dark' : 'light'}: a shortcut another program holds', (tester) async {
        debugDefaultTargetPlatformOverride = TargetPlatform.windows;
        try {
          await pump(tester, dark: dark, taken: {defaultHotkeys[ShortcutAction.show]!});
          expect(find.text('Another program uses this shortcut. Choose another one.'), findsOneWidget);
          await expectLater(
            find.byType(MaterialApp),
            matchesGoldenFile('goldens/shortcuts/keyboard-${dark ? 'dark' : 'light'}.png'),
          );
        } finally {
          debugDefaultTargetPlatformOverride = null;
        }
      });
    }
  });
}

/// Keys as the settings row writes them: a break is allowed after each +.
String _shown(String keys) => keys.replaceAll('+', '+\u200B');
