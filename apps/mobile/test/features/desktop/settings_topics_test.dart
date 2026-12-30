import 'dart:async';
import 'dart:io';

import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_riverpod/misc.dart' show Override;
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:neopbx/app/providers.dart';
import 'package:neopbx/core/logging/app_log.dart';
import 'package:neopbx/core/platform/app_permissions.dart';
import 'package:neopbx/core/platform/desktop_window.dart';
import 'package:neopbx/core/platform/diagnostics_exporter.dart';
import 'package:neopbx/design/design.dart';
import 'package:neopbx/features/calls/call_providers.dart';
import 'package:neopbx/features/calls/call_samples.dart';
import 'package:neopbx/features/desktop/desktop_diagnostics.dart';
import 'package:neopbx/features/desktop/desktop_integration.dart';
import 'package:neopbx/features/desktop/desktop_providers.dart';
import 'package:neopbx/features/desktop/policy.dart';
import 'package:neopbx/features/desktop/shortcuts/global_shortcuts.dart';
import 'package:neopbx/features/desktop/strip/strip_state.dart';
import 'package:neopbx/features/desktop/updates/desktop_updater.dart';
import 'package:neopbx/features/desktop/updates/update_providers.dart';
import 'package:neopbx/features/fax/fax_models.dart';
import 'package:neopbx/features/fax/fax_providers.dart';
import 'package:neopbx/features/fax/fax_repository.dart';
import 'package:neopbx/features/settings/call_audio_service.dart';
import 'package:neopbx/features/settings/first_run_screen.dart';
import 'package:neopbx/features/settings/licences_screen.dart';
import 'package:neopbx/features/settings/settings_providers.dart';
import 'package:neopbx/features/settings/settings_screen.dart';
import 'package:neopbx/features/status/status_repository.dart';

import '../../support/harness.dart';
import '../../support/settings.dart';

const _desktop = TargetPlatformVariant({TargetPlatform.linux});

Future<ProviderContainer> _show(
  WidgetTester tester, {
  bool supported = true,
  Locale? locale,
  PolicyFile policy = PolicyFile.none,
  FakeAppPermissions? permissions,
  Size size = const Size(416, 720),
  List<Override> more = const [],
}) async {
  final container = await pumpApp(
    tester,
    size: size,
    locale: locale,
    appPermissions: permissions,
    statusRepository: supported ? null : FakeStatusRepository(initial: const MyStatusSnapshot.noExtension()),
    extraPrefs: const {'desktop.dock': 'false', 'desktop.fax_printer': 'false'},
    faxRepository: supported ? FakeFaxRepository() : null,
    overrides: [
      desktopWindowProvider.overrideWithValue(
        FixedDesktopWindow(DockCapabilities(supported ? DockMode.appBar : DockMode.window)),
      ),
      desktopIntegrationProvider.overrideWithValue(
        DesktopIntegration(platform: TargetPlatform.android, environment: const {}),
      ),
      globalShortcutsSupportedProvider.overrideWith((ref) async => supported),
      desktopDiagnosticsProvider.overrideWithValue(() async => ['Sample desktop']),
      policyReaderProvider.overrideWithValue(() async => policy),
      ...more,
    ],
  );
  container.read(stripProvider.notifier).show(StripSection.settings);
  await tester.pumpAndSettle();
  return container;
}

/// A log that writes nothing; the test sets its problem.
class _SilentLog extends AppLog {
  _SilentLog() : super('/nowhere/logs');

  @override
  void log(String event, [Map<String, Object?> fields = const {}]) {}
}

/// A server that says who may send only when told to.
class _SlowBoxes extends FakeFaxRepository {
  final _asked = <Completer<List<FaxBoxInfo>>>[];

  @override
  Future<List<FaxBoxInfo>> sendableBoxes() {
    final asked = Completer<List<FaxBoxInfo>>();
    _asked.add(asked);
    return asked.future;
  }

  void answer() {
    for (final asked in _asked) {
      asked.complete(boxes);
    }
    _asked.clear();
  }
}

/// The menu's rows and where each stands.
Map<String, double> _topics(WidgetTester tester) => {
  for (final row in find.byType(LineRow).evaluate())
    if (row.widget.key case ValueKey<String>(:final value) when value.startsWith('topic-'))
      value: tester.getTopLeft(find.byWidget(row.widget)).dy,
};

Finder _topic(String name) => find.byKey(ValueKey('topic-$name'));
Finder _label(String text) => find.descendant(of: find.byType(SettingsScreen), matching: find.text(text));

Future<void> _search(WidgetTester tester, String words) async {
  await tester.enterText(find.byKey(const ValueKey('settings-search')), words);
  await tester.pumpAndSettle();
}

Future<void> _back(WidgetTester tester) async {
  await tester.tap(find.descendant(of: _topic('back'), matching: find.byType(NeoIconButton)));
  await tester.pumpAndSettle();
}

/// The settings key of what has the keyboard focus: a topic, Back or the search field.
String? _focused() {
  String? key;
  FocusManager.instance.primaryFocus?.context?.visitAncestorElements((element) {
    if (element.widget.key case ValueKey<String>(:final value)
        when value.startsWith('topic-') || value == 'settings-search') {
      key = value;
      return false;
    }
    return true;
  });
  return key;
}

Future<String?> _tab(WidgetTester tester, {bool shift = false}) async {
  if (shift) await tester.sendKeyDownEvent(LogicalKeyboardKey.shiftLeft);
  await tester.sendKeyEvent(LogicalKeyboardKey.tab);
  if (shift) await tester.sendKeyUpEvent(LogicalKeyboardKey.shiftLeft);
  await tester.pumpAndSettle();
  return _focused();
}

void main() {
  testWidgets('all ten topics lead to their controls without duplicate group labels', (tester) async {
    await _show(tester);
    for (final entry in const {
      'calls': ['Your status', 'Forwarding', 'Call waiting', 'Smart paste', 'Page for incoming calls'],
      'sound': ['Microphone', 'Speaker', 'Ring tone', 'Ringing volume', 'Noise suppression'],
      'notifications': ['Messages', 'Hide sender and message text', 'Voicemail', 'Missed calls'],
      'appearance': ['Light', 'Dark', 'Language'],
      'computer': ['Start at sign-in', 'Open phone links with NeoPBX'],
      'keyboard': ['Show NeoPBX', 'Call the selected number', 'Answer', 'Hang up'],
      'fax': ['Fax printer', 'Notifications'],
      'systems': ['Rename', 'Sign out of this phone system', 'Add a phone system'],
      'security': ['Sessions and devices', 'Sign out of this computer'],
      'about': ['NeoPBX', 'Licences', 'Save diagnostics', 'Run setup again'],
    }.entries) {
      await openSettingsTopic(tester, entry.key);
      for (final label in entry.value) {
        expect(_label(label), findsOneWidget, reason: entry.key);
      }
      expect(find.descendant(of: find.byType(SettingsScreen), matching: find.byType(GroupLabel)), findsNothing);
      await _back(tester);
    }
  }, variant: _desktop);

  testWidgets('call preferences, audio tests and appearance change from their topics', (tester) async {
    final container = await _show(tester);
    await openSettingsTopic(tester, 'calls');
    await tester.tap(_label('Call waiting'));
    await tester.pumpAndSettle();
    await tester.tap(_label('Smart paste'));
    await tester.pumpAndSettle();
    expect(container.read(callSettingsProvider).value!.callWaiting, isFalse);
    expect(container.read(callSettingsProvider).value!.smartPaste, isFalse);
    await _back(tester);
    await openSettingsTopic(tester, 'sound');
    await tester.tap(_label('Noise suppression'));
    await tester.pumpAndSettle();
    expect(container.read(callSettingsProvider).value!.noiseSuppressionDefault, isFalse);
    final audio = container.read(callAudioServiceProvider) as FakeCallAudioService;
    await tester.tap(find.bySemanticsLabel('Ring tone, Chord'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Bright'));
    await tester.pumpAndSettle();
    await tester.tap(find.bySemanticsLabel('Play the ring tone'));
    await tester.pump();
    expect(audio.previewedRingTones, [RingToneChoice.bright]);
    // It stops by itself
    await tester.pump(const Duration(seconds: 4));
    expect(audio.playingRingTone, isNull);
    await tester.tap(find.bySemanticsLabel('Microphone, The system\'s default'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Jabra Evolve2 65'));
    await tester.pumpAndSettle();
    expect(container.read(callSettingsProvider).value!.microphone?.id, 'mic-jabra');
    expect(container.read(callSettingsProvider).value!.ringTone, RingToneChoice.bright);
    await tester.tap(find.bySemanticsLabel('Test the microphone'));
    await tester.pump();
    expect(audio.micTestActive, isTrue);
    expect(audio.testedMicrophone?.id, 'mic-jabra');
    await tester.tap(find.bySemanticsLabel('Play a test tone'));
    await tester.pump();
    expect(audio.playingTestTone, isTrue);
    await _back(tester);
    expect(audio.micTestActive, isFalse);
    expect(audio.playingTestTone, isFalse);
    await openSettingsTopic(tester, 'appearance');
    await tester.tap(_label('Dark'));
    await tester.pumpAndSettle();
    expect(container.read(themeModeProvider).value, ThemeMode.dark);
  }, variant: _desktop);

  testWidgets('the menu stands still: Fax is there before the server says who may send', (tester) async {
    final fax = _SlowBoxes();
    final container = await _show(tester, more: [faxRepositoryProvider.overrideWithValue(fax)]);
    // Opened again: the server is asked each time
    for (var i = 0; i < 2; i++) {
      container.read(stripProvider.notifier).show(StripSection.recent);
      await tester.pumpAndSettle();
      container.read(stripProvider.notifier).show(StripSection.settings);
      await tester.pump();
      final before = _topics(tester);
      fax.answer();
      await tester.pumpAndSettle();
      expect(before, _topics(tester));
      expect(before.keys, contains('topic-fax'));
    }
  }, variant: _desktop);

  testWidgets('the fax alert lives with the printer; other alerts keep their settings', (tester) async {
    final container = await _show(tester);
    await openSettingsTopic(tester, 'notifications');
    expect(find.byKey(const ValueKey('settings-notify-fax')), findsNothing);
    for (final label in ['Messages', 'Hide sender and message text', 'Voicemail', 'Missed calls']) {
      await tester.tap(_label(label));
      await tester.pumpAndSettle();
    }
    await _back(tester);
    await openSettingsTopic(tester, 'fax');
    await tester.tap(find.byKey(const ValueKey('settings-notify-fax')));
    await tester.pumpAndSettle();
    final settings = container.read(notificationSettingsProvider).value!;
    expect(settings.messages, isFalse);
    expect(settings.hideMessagePreview, isTrue);
    expect(settings.voicemail, isFalse);
    expect(settings.missedCalls, isFalse);
    expect(settings.fax, isFalse);
  }, variant: _desktop);

  testWidgets('rename a system without touching the other sign-out scopes', (tester) async {
    final container = await _show(tester);
    await openSettingsTopic(tester, 'systems');
    await tester.tap(_label('Rename'));
    await tester.pumpAndSettle();
    await tester.enterText(find.byKey(const Key('rename-system-field')), 'Sample office');
    await tester.testTextInput.receiveAction(TextInputAction.done);
    await tester.pumpAndSettle();
    expect(container.read(phoneSystemsProvider).value!.active!.name, 'Sample office');
    await _back(tester);
    await _search(tester, 'sign out');
    expect(_label('Sign out of this phone system'), findsOneWidget);
    expect(_label('Sign out of this computer'), findsOneWidget);
    expect(_label('Sign out everywhere…'), findsOneWidget);
    await openSettingsTopic(tester, 'sessions');
    expect(find.text('Sign out everywhere…').hitTestable(), findsOneWidget);
  }, variant: _desktop);

  testWidgets('search matches labels and synonyms; no results means no suggestions', (tester) async {
    await _show(tester);
    for (final entry in const {
      'ring': 'sound',
      'sound': 'sound',
      'smart paste': 'calls',
      'clipboard': 'calls',
      'theme': 'appearance',
      'dark': 'appearance',
      'startup': 'computer',
      'shortcut': 'keyboard',
      'printer': 'fax',
      'crm': 'incomingPage',
      'exceptions': 'forwarding',
      'support': 'about',
    }.entries) {
      await _search(tester, entry.key);
      expect(_topic(entry.value), findsOneWidget, reason: entry.key);
    }
    await _search(tester, 'no-such-setting');
    expect(_label('No setting matches the search.'), findsOneWidget);
    expect(find.descendant(of: find.byType(SettingsScreen), matching: find.byType(LineRow)), findsNothing);
  }, variant: _desktop);

  testWidgets('search finds every row of the fax topic, also the ones the printer adds', (tester) async {
    await _show(tester);
    for (final (words, row) in const [
      ('preview', 'Keep the fax preview ready'),
      ('something is printed', 'Open NeoPBX when something is printed'),
    ]) {
      await _search(tester, words);
      expect(_topic('fax'), findsOneWidget, reason: words);
      expect(
        find.descendant(of: _topic('fax'), matching: find.text(row)),
        findsOneWidget,
        reason: words,
      );
    }
  }, variant: TargetPlatformVariant.only(TargetPlatform.windows));

  testWidgets('Enter reveals a clipped row, Escape returns then clears the query', (tester) async {
    await _show(tester, size: const Size(416, 400));
    await _search(tester, 'run setup again');
    await tester.testTextInput.receiveAction(TextInputAction.search);
    await tester.pumpAndSettle();
    expect(_label('Run setup again').hitTestable(), findsOneWidget);
    await tester.sendKeyEvent(LogicalKeyboardKey.escape);
    await tester.pumpAndSettle();
    expect(_topic('about'), findsOneWidget);
    expect(_topic('calls'), findsNothing);
    await tester.sendKeyEvent(LogicalKeyboardKey.escape);
    await tester.pumpAndSettle();
    expect(_topic('calls'), findsOneWidget);
    await _search(tester, 'exceptions');
    await openSettingsTopic(tester, 'forwarding');
    expect(find.text('Exceptions').hitTestable(), findsOneWidget);
  }, variant: _desktop);

  testWidgets('About says when no log is written and what to do', (tester) async {
    final log = appLog = _SilentLog();
    addTearDown(() => appLog = null);
    const private =
        "NeoPBX writes no log because it can't make this folder private. Delete the folder, then restart NeoPBX.";
    const written =
        "NeoPBX writes no log because it can't write to this folder. Check the free disk space, then restart NeoPBX.";
    for (final (problem, said) in [(null, null), ('folder_link', private), ('write', written)]) {
      log.problem = problem;
      await _show(tester);
      await tester.ensureVisible(_topic('about'));
      await tester.tap(_topic('about'));
      await tester.pumpAndSettle();
      expect(find.byKey(const ValueKey('open-log-folder'), skipOffstage: false), findsOneWidget);
      for (final text in [private, written]) {
        expect(find.text(text, skipOffstage: false), text == said ? findsOneWidget : findsNothing, reason: '$problem');
      }
      await tester.pumpWidget(const SizedBox.shrink());
    }
  }, variant: _desktop);

  testWidgets('About opens licences, saves diagnostics and restarts setup', (tester) async {
    final container = await _show(tester);
    await openSettingsTopic(tester, 'about');
    await tester.tap(_label('Save diagnostics'));
    await tester.pumpAndSettle();
    final exporter = container.read(diagnosticsExporterProvider) as FakeDiagnosticsExporter;
    expect(exporter.exports.single.content, contains('Sample desktop'));
    expect(find.textContaining('Diagnostics saved to'), findsOneWidget);
    await tester.tap(_label('Licences'));
    await tester.pumpAndSettle();
    expect(find.byType(LicencesScreen), findsOneWidget);
    await tester.tap(find.bySemanticsLabel('Back'));
    await tester.pumpAndSettle();
    await tester.ensureVisible(_label('Run setup again'));
    await tester.tap(_label('Run setup again'));
    await tester.pumpAndSettle();
    expect(find.byType(FirstRunScreen), findsOneWidget);
  }, variant: _desktop);

  testWidgets('shortcut capture handles Escape before the surrounding topic does', (tester) async {
    await _show(tester);
    await openSettingsTopic(tester, 'keyboard');
    await tester.tap(_label('Answer'));
    await tester.pump();
    await tester.sendKeyEvent(LogicalKeyboardKey.escape);
    await tester.pumpAndSettle();
    expect(_label('Answer'), findsOneWidget);
    await tester.sendKeyEvent(LogicalKeyboardKey.escape);
    await tester.pumpAndSettle();
    expect(_topic('keyboard'), findsOneWidget);
  }, variant: _desktop);

  testWidgets('the keyboard goes from the search field through the topics in order, then to Back', (tester) async {
    await _show(tester, size: const Size(416, 1100));
    expect(_focused(), 'settings-search', reason: 'typing searches at once');
    final order = [for (var i = 0; i < 10; i++) await _tab(tester)];
    expect(order, [
      for (final name in [
        'calls',
        'sound',
        'notifications',
        'appearance',
        'computer',
        'keyboard',
        'fax',
        'systems',
        'security',
        'about',
      ])
        'topic-$name',
    ]);
    for (var i = 0; i < 9; i++) {
      await _tab(tester, shift: true);
    }
    expect(_focused(), 'topic-calls');
    final focusColor = tester.element(_topic('calls')).neo.focus;
    final ring = find.descendant(
      of: _topic('calls'),
      matching: find.byWidgetPredicate(
        (widget) =>
            widget is Container &&
            widget.decoration is BoxDecoration &&
            (widget.decoration! as BoxDecoration).border == Border.all(color: focusColor, width: 2),
      ),
    );
    expect(ring, findsOneWidget, reason: 'the focused topic shows its ring');

    await tester.sendKeyEvent(LogicalKeyboardKey.enter);
    await tester.pumpAndSettle();
    expect(_label('Call waiting'), findsOneWidget);
    expect(await _tab(tester), 'topic-back', reason: 'Back comes first on a topic');
    await tester.sendKeyEvent(LogicalKeyboardKey.enter);
    await tester.pumpAndSettle();
    expect(_topic('calls'), findsOneWidget);
    expect(_label('Call waiting'), findsNothing);
  }, variant: _desktop);

  testWidgets('a printer the administrator turned on says so and cannot be switched', (tester) async {
    await _show(tester, policy: const PolicyFile.text('{"fax_printer":true}'));
    await openSettingsTopic(tester, 'fax');
    expect(tester.widget<LineRow>(find.byKey(const ValueKey('desktop-fax-printer'))).onPressed, isNull);
    final note = find.byKey(const ValueKey('desktop-fax-printer-managed'));
    expect(find.descendant(of: note, matching: find.text('Set by your administrator')), findsOneWidget);
    final label = tester.getTopLeft(find.text('Fax printer')).dx;
    expect(tester.getTopLeft(find.text('Set by your administrator')).dx, label, reason: 'under the printer\'s label');
  }, variant: _desktop);

  testWidgets('localized synonyms find localized labels', (tester) async {
    await _show(tester, locale: const Locale('de'));
    await _search(tester, 'AUTOSTART');
    expect(_label('Bei Anmeldung starten'), findsOneWidget);
    await openSettingsTopic(tester, 'computer');
    expect(_label('Bei Anmeldung starten').hitTestable(), findsOneWidget);
  }, variant: _desktop);

  testWidgets('unavailable choices stay out of search and managed rows explain the lock', (tester) async {
    final permissions = FakeAppPermissions(notifications: PermissionState.denied, microphone: PermissionState.denied);
    await _show(
      tester,
      supported: false,
      permissions: permissions,
      policy: const PolicyFile.text('{"start_at_sign_in":true,"open_phone_links":false}'),
    );
    expect(_topic('fax'), findsNothing);
    expect(_topic('keyboard'), findsNothing);
    for (final query in ['printer', 'shortcut', 'app lock', 'dock', 'tray', 'forwarding', 'your status']) {
      await _search(tester, query);
      expect(_label('No setting matches the search.'), findsOneWidget, reason: query);
    }
    await _search(tester, 'startup');
    await openSettingsTopic(tester, 'computer');
    expect(_label('Set by your administrator'), findsNWidgets(2));
    for (final key in ['desktop-start-at-sign-in', 'desktop-open-links']) {
      expect(tester.widget<LineRow>(find.byKey(ValueKey(key))).onPressed, isNull);
    }
    await _back(tester);
    await _search(tester, 'notifications');
    await openSettingsTopic(tester, 'notifications');
    await tester.tap(_label('Open system settings'));
    await tester.pumpAndSettle();
    expect(permissions.openedSettingsCount, 1);
    await _back(tester);
    await _search(tester, 'microphone');
    await openSettingsTopic(tester, 'sound');
    expect(_label('Microphone'), findsNothing);
    expect(_label('Speaker'), findsOneWidget);
    await tester.tap(_label('Allow microphone'));
    await tester.pumpAndSettle();
    expect(permissions.openedSettingsCount, 2);
  }, variant: _desktop);

  // P155: "Install version …" waits for a call or a fax being sent, and an install that did not go through
  // is said instead of offered again
  testWidgets('the update row waits for calls and faxes, and says a failed install', (tester) async {
    final dir = Directory.systemTemp.createTempSync('neopbx-settings-update');
    addTearDown(() => dir.deleteSync(recursive: true));
    final ready = (
      update: AvailableUpdate(
        version: AppVersion.parse('1.1.0')!,
        package: const UpdatePackage(
          name: 'neopbx-desktop-1.1.0-linux-x86_64.AppImage',
          os: 'linux',
          arch: 'x64',
          size: 1,
          sha256: '',
        ),
        url: Uri.parse('https://github.com/x'),
        notes: '',
        manifest: Uint8List(0),
        signature: Uint8List(0),
      ),
      file: File('${dir.path}/p'),
    );
    Future<void> row(UpdateState state, {bool call = false, bool fax = false}) async {
      final container = await _show(
        tester,
        more: [
          updatesProvider.overrideWith(() => _FixedUpdates(state)),
          if (call) currentCallProvider.overrideWith((ref) => Stream.value(CallSamples.active)),
        ],
      );
      if (fax) unawaited(container.read(faxUploadsProvider.notifier).during(() => Completer<void>().future));
      await _search(tester, 'startup');
      await openSettingsTopic(tester, 'computer');
      await tester.pumpAndSettle();
    }

    LineRow install() => tester.widget<LineRow>(find.byKey(const ValueKey('desktop-update-install')));
    await row(UpdateState(ready: ready));
    expect(install().onPressed, isNotNull);
    await row(UpdateState(ready: ready), call: true);
    expect(install().onPressed, isNull, reason: 'during a call');
    await row(UpdateState(ready: ready), fax: true);
    expect(install().onPressed, isNull, reason: 'while a fax is being sent');
    await row(UpdateState(inPlace: AppVersion.parse('1.1.0')));
    expect(install().onPressed, isNotNull);
    expect(install().label, 'Restart now');
    await row(UpdateState(ready: ready, failed: AppVersion.parse('1.1.0')));
    expect(find.byKey(const ValueKey('desktop-update-install')), findsNothing);
    expect(_label('Version 1.1.0 could not be installed. NeoPBX keeps running as it is.'), findsOneWidget);
    // #3229: root cannot repair this one by itself, so Settings names the command
    await row(UpdateState(ready: ready, failed: AppVersion.parse('1.1.0'), failedReason: 'interrupted'));
    expect(find.textContaining('sudo dpkg --configure -a'), findsOneWidget);
    await row(UpdateState(ready: ready, failed: AppVersion.parse('1.1.0'), failedReason: 'waiting'));
    expect(find.textContaining('already on its way on this computer'), findsOneWidget);
  }, variant: _desktop);

  // #3228: only where the app installs by itself, and fixed by the policy file
  testWidgets('installing by itself is a switch for exe and AppImage', (tester) async {
    final row = find.byKey(const ValueKey('desktop-updates-install'));
    Future<ProviderContainer> show(String kind, [DesktopPolicy policy = DesktopPolicy.none]) async {
      final container = await _show(
        tester,
        more: [
          updatesProvider.overrideWith(() => _FixedUpdates(const UpdateState())),
          updaterProvider.overrideWithValue(
            DesktopUpdater(
              current: AppVersion.parse('1.0.0')!,
              os: 'linux',
              arch: 'x64',
              kind: kind,
              fetch: (_, _) => throw StateError('offline'),
              open: (_) => throw StateError('offline'),
              key: Uint8List(32),
            ),
          ),
          desktopPolicyProvider.overrideWith((ref) async => policy),
        ],
      );
      await _search(tester, 'startup');
      await openSettingsTopic(tester, 'computer');
      await tester.pumpAndSettle();
      return container;
    }

    final container = await show('appimage');
    expect(tester.widget<LineRow>(row).switchValue, isTrue, reason: 'on by default');
    await tester.tap(row);
    await tester.pumpAndSettle();
    expect(tester.widget<LineRow>(row).switchValue, isFalse);
    expect((await container.read(desktopSettingsProvider.future)).updatesInstall, isFalse);

    await show('appimage', DesktopPolicy.parse('{"update_install": "on_quit"}'));
    final fixed = tester.widget<LineRow>(row);
    expect((fixed.switchValue, fixed.onPressed), (false, null));

    await show('deb');
    expect(row, findsNothing);
  }, variant: _desktop);
}

/// Updates that stay in one state.
class _FixedUpdates extends Updates {
  _FixedUpdates(this.fixed);

  final UpdateState fixed;

  @override
  UpdateState build() => fixed;
}
