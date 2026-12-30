@Tags(['golden'])
library;

import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:call_engine/call_engine.dart' as ce;
import 'package:flutter/rendering.dart' show RenderParagraph;
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_riverpod/misc.dart' show Override;
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:neopbx/app/providers.dart';
import 'package:neopbx/core/logging/app_log.dart';
import 'package:neopbx/core/phone_systems/connection.dart';
import 'package:neopbx/core/platform/desktop_window.dart';
import 'package:neopbx/design/design.dart';
import 'package:neopbx/features/calls/call_devices.dart';
import 'package:neopbx/features/calls/call_providers.dart';
import 'package:neopbx/features/calls/call_samples.dart';
import 'package:neopbx/features/calls/call_screens.dart';
import 'package:neopbx/features/calls/call_sheets.dart';
import 'package:neopbx/features/calls/call_state.dart';
import 'package:neopbx/features/desktop/desktop_integration.dart';
import 'package:neopbx/features/desktop/desktop_providers.dart';
import 'package:neopbx/features/desktop/strip/strip_state.dart';
import 'package:neopbx/features/desktop/updates/desktop_updater.dart';
import 'package:neopbx/features/desktop/updates/quiet_moment.dart';
import 'package:neopbx/features/desktop/updates/update_providers.dart';
import 'package:neopbx/features/desktop/window/window_layout.dart';
import 'package:neopbx/features/desktop/window/window_place.dart';
import 'package:neopbx/features/dialpad/dial_contacts.dart';
import 'package:neopbx/features/dialpad/dial_controller.dart';
import 'package:neopbx/features/fax/fax_providers.dart';
import 'package:neopbx/features/settings/first_run_screen.dart';
import 'package:neopbx/features/settings/settings_providers.dart';
import 'package:neopbx/features/settings/settings_screen.dart';
import 'package:neopbx/features/team/team_models.dart';
import 'package:neopbx/features/team/team_providers.dart';
import 'package:neopbx/features/team/team_repository.dart';
import 'package:neopbx/l10n/gen/app_localizations.dart';

import '../../support/devices.dart';
import '../../support/harness.dart';
import '../../support/settings.dart';

/// Calls that come after the app is up, as they do.
/// Says late whether it is on the screen.
class _SlowWindow extends FixedDesktopWindow {
  _SlowWindow() : super(const DockCapabilities(DockMode.appBar));

  final answer = Completer<bool>();

  @override
  Future<bool> visible() => answer.future;
}

class _Calls implements CallStateSource {
  final _changes = StreamController<CallViewState?>.broadcast();

  @override
  CallViewState? current;

  void set(CallViewState? call) {
    current = call;
    _changes.add(call);
  }

  @override
  Stream<CallViewState?> get changes => _changes.stream;

  final done = <String>[];

  @override
  CallActions get actions => _Recorded(done);

  @override
  bool get microphoneAllowed => true;
}

class _Starter implements CallStarter {
  final placed = <String>[];

  @override
  Future<void> call(String target) async => placed.add(target);
}

class _Extension1120 implements DialContactsRepository {
  const _Extension1120();

  @override
  Future<List<DialContact>> candidates(String query) async => const [
    DialContact(id: 'mara', name: 'Mara Lind', number: '1120', extension: '1120', source: DialSource.colleague),
  ];

  @override
  Future<DialContact?> lastDialled() async => null;
}

/// Records Answer and Decline; the rest does nothing.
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

/// A ringing call pulses for ever: pump a while instead of settling.
/// The inside of the smallest window: its smallest size less a title bar.
final _smallestInside = Size(windowMinimumSize.width, windowMinimumSize.height - 40);

Future<void> _settle(WidgetTester tester) async {
  for (var i = 0; i < 10; i++) {
    await tester.pump(const Duration(milliseconds: 100));
  }
}

/// An update that waits.
({AvailableUpdate update, File file}) _update([String kind = 'AppImage']) => (
  update: AvailableUpdate(
    version: AppVersion.parse('1.1.0')!,
    package: UpdatePackage(name: 'p.$kind', os: 'linux', arch: 'x64', size: 1, sha256: ''),
    url: Uri.parse('https://github.com/x'),
    notes: '',
    manifest: Uint8List(0),
    signature: Uint8List(0),
  ),
  file: File('p'),
);

/// Updates that stay in one state and count what asks for the install.
class _FixedUpdates extends Updates {
  _FixedUpdates(this.fixed, {this.outcome = InstallOutcome.started});

  final UpdateState fixed;
  final InstallOutcome outcome;
  int asked = 0;

  @override
  UpdateState build() => fixed;

  @override
  Future<InstallOutcome> installNow({bool quitting = false}) async {
    asked++;
    return outcome;
  }
}

const _desktop = TargetPlatformVariant(<TargetPlatform>{TargetPlatform.linux});

Future<(ProviderContainer, FixedDesktopWindow)> _pump(
  WidgetTester tester, {
  DockMode mode = DockMode.appBar,
  CallViewState? call,
  bool dark = false,
  List<Override> overrides = const [],
  _Calls? callSource,
  double textScale = 1,
  Map<String, String> extraPrefs = const {},
  // These tests are of the docked strip; a window is the default (P87).
  bool docked = true,
  FixedDesktopWindow? window,
  double pixelRatio = 3,
  Locale? locale,
  Size size = const Size(416, 720),
  bool connectedFax = false,
}) async {
  window ??= FixedDesktopWindow(DockCapabilities(mode));
  final calls = callSource ?? _Calls();
  final container = await pumpApp(
    tester,
    size: size,
    dark: dark,
    textScale: textScale,
    pixelRatio: pixelRatio,
    locale: locale,
    connectedFax: connectedFax,
    extraPrefs: {'desktop.dock': docked ? 'true' : 'false', ...extraPrefs},
    overrides: [
      desktopWindowProvider.overrideWithValue(window),
      // Nothing written to this machine's autostart or links.
      desktopIntegrationProvider.overrideWithValue(
        DesktopIntegration(platform: TargetPlatform.android, environment: const {}),
      ),
      callStateSourceProvider.overrideWithValue(calls),
      ...overrides,
    ],
  );
  await _settle(tester);
  if (call != null) {
    calls.set(call);
    await _settle(tester);
  }
  return (container, window);
}

/// Draws the window [size] wide, as the runner makes it.
Future<void> _resize(WidgetTester tester, Size size) async {
  tester.view.physicalSize = size * tester.view.devicePixelRatio;
  await _settle(tester);
}

void main() {
  // #3228: said in one place of the strip, and gone while a call is up
  testWidgets('a waiting update: Restart now installs it, a failed one leads to Settings', (tester) async {
    final update = _update();
    final waiting = find.byKey(const ValueKey('strip-update'));
    final failed = find.byKey(const ValueKey('strip-update-failed'));
    final calls = _Calls();
    final updates = _FixedUpdates(UpdateState(ready: update));
    await _pump(tester, callSource: calls, overrides: [updatesProvider.overrideWith(() => updates)]);
    expect(failed, findsNothing);
    expect(
      tester.getBottomLeft(waiting).dy,
      lessThanOrEqualTo(tester.getTopLeft(find.byKey(const ValueKey('strip-recent'))).dy),
      reason: 'the buttons below stay where they were',
    );
    await tester.tap(waiting);
    await _settle(tester);
    expect(updates.asked, 1);
    calls.set(CallSamples.active);
    await _settle(tester);
    expect(waiting, findsNothing);

    await _pump(
      tester,
      overrides: [
        updatesProvider.overrideWith(
          () => _FixedUpdates(UpdateState(ready: update, failed: AppVersion.parse('1.1.0'))),
        ),
      ],
    );
    expect(waiting, findsNothing);
    await tester.tap(failed);
    await _settle(tester);
    expect(find.byType(SettingsScreen), findsOneWidget);
  }, variant: _desktop);

  // #3228: a restart would lose what is open or half written
  testWidgets('no quiet moment while a sheet is open or words are typed', (tester) async {
    var clock = Duration.zero;
    final (container, _) = await _pump(
      tester,
      docked: false,
      overrides: [steadyClockProvider.overrideWithValue(() => clock)],
    );
    container.listen(quietMomentProvider, (_, _) {});
    String? noise() {
      clock += QuietMoment.idle * 2;
      return container.read(quietMomentProvider).noise;
    }

    expect(noise(), isNull);
    // In the navigator of the column, as the pages open theirs, and in the app's own
    for (final root in [false, true]) {
      expect(find.byType(Navigator), findsAtLeast(2));
      final inside = tester.state<NavigatorState>(find.byType(Navigator).last).overlay!.context;
      unawaited(
        showModalBottomSheet<void>(
          context: inside,
          useRootNavigator: root,
          builder: (_) => const SizedBox(height: 100, child: Text('a sheet')),
        ),
      );
      await _settle(tester);
      expect(noise(), 'draft', reason: 'root: $root');
      Navigator.of(tester.element(find.text('a sheet'))).pop();
      await _settle(tester);
      expect(noise(), isNull);
    }

    await tester.enterText(find.byType(NeoTextField).first, '030 2312');
    await _settle(tester);
    expect(noise(), 'draft');
    await tester.enterText(find.byType(NeoTextField).first, '');
    await _settle(tester);
    expect(noise(), isNull);
  }, variant: _desktop);

  testWidgets('a deb or rpm that waits is offered in Settings alone, where the password is asked for', (tester) async {
    for (final kind in ['deb', 'rpm']) {
      await _pump(
        tester,
        overrides: [updatesProvider.overrideWith(() => _FixedUpdates(UpdateState(ready: _update(kind))))],
      );
      expect(find.byKey(const ValueKey('strip-update')), findsNothing);
    }
  }, variant: _desktop);

  testWidgets('Restart now stays while the new version is in place and waits for the app\'s end', (tester) async {
    final updates = _FixedUpdates(UpdateState(inPlace: AppVersion.parse('1.1.0')));
    await _pump(tester, overrides: [updatesProvider.overrideWith(() => updates)]);
    await tester.tap(find.byKey(const ValueKey('strip-update')));
    await _settle(tester);
    expect(updates.asked, 1);
  }, variant: _desktop);

  testWidgets('Restart now says why it waits: a fax on its way, a hang-up not sent', (tester) async {
    final updates = _FixedUpdates(UpdateState(ready: _update()), outcome: InstallOutcome.notNow);
    final (container, _) = await _pump(tester, overrides: [updatesProvider.overrideWith(() => updates)]);
    final done = Completer<void>();
    final sending = container.read(faxUploadsProvider.notifier).during(() => done.future);
    await tester.tap(find.byKey(const ValueKey('strip-update')));
    await _settle(tester);
    expect(find.text('A fax is still going to the phone system. Restart once it is there.'), findsOneWidget);
    done.complete();
    await sending;
  }, variant: _desktop);

  testWidgets('the update\'s words stay readable in every language', (tester) async {
    for (final locale in AppLocalizations.supportedLocales) {
      for (final failed in [null, AppVersion.parse('1.1.0')]) {
        await _pump(
          tester,
          locale: locale,
          overrides: [updatesProvider.overrideWith(() => _FixedUpdates(UpdateState(ready: _update(), failed: failed)))],
        );
        final label = find.descendant(
          of: find.byKey(ValueKey(failed == null ? 'strip-update' : 'strip-update-failed')),
          matching: find.byType(FittedBox),
        );
        final words = tester.getSize(find.descendant(of: label, matching: find.byType(RichText)));
        expect(tester.getSize(label).width / words.width, greaterThan(0.75), reason: '$locale, failed: $failed');
      }
    }
  }, variant: _desktop);

  testWidgets('a saved dock: the strip docks, and the log says so once', (tester) async {
    final dir = Directory.systemTemp.createTempSync('neopbx-dock-log');
    final log = appLog = AppLog(dir.path);
    addTearDown(() {
      appLog = null;
      dir.deleteSync(recursive: true);
    });
    // The writer started on the real clock: the test's own clock does not
    // run the isolate it starts.
    await tester.runAsync(() async {
      log.log('lifecycle', {'state': 'resumed'});
      await log.flush(limit: const Duration(minutes: 2));
    });
    final (container, window) = await _pump(tester);
    await tester.tap(find.byKey(const ValueKey('strip-call')));
    await _settle(tester);
    expect(window.docks, hasLength(greaterThanOrEqualTo(2)), reason: 'docked at the start, wider for the column');
    final records = await tester.runAsync(() async {
      // As long as a busy disk needs: the app's limit is not under test.
      await log.flush(limit: const Duration(minutes: 2));
      return [for (final l in File(log.path).readAsLinesSync()) jsonDecode(l) as Map<String, Object?>];
    });
    expect(
      [
        for (final r in records!)
          if (r['event'] == 'dock') ({...r}..remove('t')),
      ],
      [
        {'event': 'dock', 'on': true, 'edge': 'right'},
      ],
    );
    await tester.runAsync(log.close);
  }, variant: _desktop);

  testWidgets('docking from Settings writes one record, and undocking one', (tester) async {
    final dir = Directory.systemTemp.createTempSync('neopbx-dock-log');
    final log = appLog = AppLog(dir.path);
    addTearDown(() {
      appLog = null;
      dir.deleteSync(recursive: true);
    });
    // The writer started on the real clock: the test's own clock does not
    // run the isolate it starts.
    await tester.runAsync(() async {
      log.log('lifecycle', {'state': 'resumed'});
      await log.flush(limit: const Duration(minutes: 2));
    });
    final (container, window) = await _pump(tester, docked: false);
    final settings = container.read(desktopSettingsProvider.notifier);
    await tester.runAsync(() => settings.setDock(true, edge: DockEdge.left));
    await _settle(tester);
    expect(window.docks, isNotEmpty);
    await tester.runAsync(() => settings.setDock(false));
    await _settle(tester);
    final records = await tester.runAsync(() async {
      // As long as a busy disk needs: the app's limit is not under test.
      await log.flush(limit: const Duration(minutes: 2));
      return [for (final l in File(log.path).readAsLinesSync()) jsonDecode(l) as Map<String, Object?>];
    });
    expect(
      [
        for (final r in records!)
          if (r['event'] == 'dock') ({...r}..remove('t')),
      ],
      [
        {'event': 'dock', 'on': true, 'edge': 'left'},
        {'event': 'dock', 'on': false},
      ],
    );
    await tester.runAsync(log.close);
  }, variant: _desktop);

  testWidgets('folded, only the strip; Call opens the column with the field', (tester) async {
    final (container, window) = await _pump(tester);
    expect(find.byKey(const ValueKey('strip')), findsOneWidget);
    expect(find.byKey(const ValueKey('strip-field')), findsNothing);
    expect(window.docks.last, (edge: DockEdge.right, width: 76, reserve: 76, focus: false));

    await tester.tap(find.byKey(const ValueKey('strip-call')));
    await _settle(tester);
    expect(find.byKey(const ValueKey('strip-field')), findsOneWidget);
    expect(window.docks.last, (edge: DockEdge.right, width: 416, reserve: 76, focus: true));

    // Esc folds it again.
    await tester.sendKeyEvent(LogicalKeyboardKey.escape);
    await _settle(tester);
    expect(container.read(stripProvider).expanded, isFalse);
    expect(find.byKey(const ValueKey('strip-field')), findsNothing);
  }, variant: _desktop);

  testWidgets('the window narrows to the strip only after the first run has gone', (tester) async {
    final (_, window) = await _pump(tester, extraPrefs: {'first_run_pending': 'true'});
    expect(find.byType(FirstRunScreen), findsOneWidget);
    expect(window.docks, isEmpty, reason: 'the first run needs the whole window');
    await tester.tap(find.text('Skip'));
    // Frame by frame: never docked while the first run is still drawn.
    for (var i = 0; i < 40; i++) {
      await tester.pump(const Duration(milliseconds: 25));
      if (find.byType(FirstRunScreen).evaluate().isNotEmpty) {
        expect(window.docks, isEmpty, reason: 'docked under the first run, frame $i');
      }
    }
    expect(find.byType(FirstRunScreen), findsNothing);
    expect(window.docks, isNotEmpty);
  }, variant: _desktop);

  testWidgets('typing searches; a section opens and the same section folds', (tester) async {
    final (container, _) = await _pump(tester);
    await tester.tap(find.byKey(const ValueKey('strip-call')));
    await _settle(tester);
    await tester.enterText(find.byKey(const ValueKey('strip-field')), '030 23125 417');
    await _settle(tester);
    expect(find.byKey(const ValueKey('strip-results')), findsOneWidget);
    expect(
      find.descendant(of: find.byKey(const ValueKey('strip-results')), matching: find.textContaining('23125 417')),
      findsOneWidget,
    );

    await tester.tap(find.byKey(const ValueKey('strip-voicemail')));
    await _settle(tester);
    expect(container.read(stripProvider), const StripState(expanded: true, section: StripSection.voicemail));
    await tester.tap(find.byKey(const ValueKey('strip-voicemail')));
    await _settle(tester);
    expect(container.read(stripProvider).expanded, isFalse);
  }, variant: _desktop);

  for (final section in [StripSection.call, StripSection.team]) {
    testWidgets('Enter calls the number typed, not a match, in ${section.name}', (tester) async {
      final starter = _Starter();
      final (container, _) = await _pump(
        tester,
        overrides: [
          callStarterProvider.overrideWithValue(starter),
          dialContactsProvider.overrideWithValue(const _Extension1120()),
          teamRepositoryProvider.overrideWithValue(
            FakeTeamRepository(
              snapshot: const TeamSnapshot(
                colleagues: [
                  TeamColleague(
                    extensionId: 'e1120',
                    number: '1120',
                    name: 'Mara Lind',
                    departmentId: '',
                    departmentName: '',
                    status: 'available',
                    statusMessage: '',
                    line: 'idle',
                    ringing: false,
                    devicesOnline: 1,
                  ),
                ],
                departments: [],
                favouriteIds: {},
                favouritesStorage: FavouritesStorage.device,
              ),
            ),
          ),
        ],
      );
      container.read(stripProvider.notifier).show(section);
      await _settle(tester);
      for (final (text, called) in [('112', '112'), ('1', '1'), ('mara', '1120')]) {
        await tester.enterText(find.byKey(const ValueKey('strip-field')), text);
        await _settle(tester);
        expect(find.textContaining('1120'), findsWidgets, reason: 'the match shows');
        await tester.testTextInput.receiveAction(TextInputAction.go);
        await _settle(tester);
        expect(starter.placed.last, called);
      }
      // Typed key by key a number is called as it stands, also one that is none in a pasted text
      for (final typed in ['9', '*8', '#9', '+12', '*67 030 23125417', '1.2.3']) {
        for (var i = 1; i <= typed.length; i++) {
          await tester.enterText(find.byKey(const ValueKey('strip-field')), typed.substring(0, i));
          await tester.pump();
        }
        await tester.testTextInput.receiveAction(TextInputAction.go);
        await _settle(tester);
        expect(starter.placed.last, typed.replaceAll(RegExp('[ .]'), ''));
      }
      // Pasted it is read, and what holds no number calls nobody
      await tester.enterText(find.byKey(const ValueKey('strip-field')), '+49 (0)30 23125-417');
      await tester.testTextInput.receiveAction(TextInputAction.go);
      await _settle(tester);
      expect(starter.placed.last, '+493023125417');
      final placed = starter.placed.length;
      await tester.enterText(find.byKey(const ValueKey('strip-field')), '11.20');
      await tester.testTextInput.receiveAction(TextInputAction.go);
      await _settle(tester);
      expect(starter.placed, hasLength(placed));
      // Cut down to one digit it is a number like a typed one
      for (final text in ['11.2', '11.', '11', '1']) {
        await tester.enterText(find.byKey(const ValueKey('strip-field')), text);
        await tester.pump();
      }
      await tester.testTextInput.receiveAction(TextInputAction.go);
      await _settle(tester);
      expect(starter.placed.last, '1');
    }, variant: _desktop);
  }

  testWidgets('a ringing call opens the column; Enter answers, Esc declines; folded, the strip shows both', (
    tester,
  ) async {
    final calls = _Calls();
    final (container, _) = await _pump(tester, call: CallSamples.incoming, callSource: calls);
    expect(find.text('Answer'), findsWidgets);
    expect(find.text('Enter'), findsOneWidget, reason: 'the key beside Answer');
    expect(container.read(stripProvider), const StripState(expanded: true, section: StripSection.call));
    await tester.sendKeyEvent(LogicalKeyboardKey.enter);
    await tester.sendKeyEvent(LogicalKeyboardKey.escape);
    await _settle(tester);
    expect(calls.done, ['answer', 'decline']);
    container.read(stripProvider.notifier).toggle();
    await _settle(tester);
    expect(container.read(stripProvider).expanded, isFalse, reason: 'a call that only rings can be folded');
    await _resize(tester, const Size(76, 720));
    expect(find.byKey(const ValueKey('strip-live')), findsOneWidget);
    expect(find.text('Answer'), findsOneWidget);
    expect(find.text('Decline'), findsOneWidget);
  }, variant: _desktop);

  testWidgets('the question beside an emergency call opens the folded column', (tester) async {
    CallViewState emergency({bool asks = false}) => CallViewState(
      party: const CallParty(name: '112', number: '112'),
      phase: CallPhase.active,
      emergency: true,
      asksBesideEmergency: asks,
    );
    final calls = _Calls();
    final (container, _) = await _pump(tester, call: emergency(), callSource: calls);
    container.read(stripProvider.notifier).toggle();
    await _settle(tester);
    expect(container.read(stripProvider).expanded, isFalse);
    calls.set(emergency(asks: true));
    await _settle(tester);
    expect(container.read(stripProvider), const StripState(expanded: true, section: StripSection.call));
    expect(find.text('Stay in the emergency call'), findsOneWidget);
  }, variant: _desktop);

  testWidgets('during a call the column shows it and Esc does not fold it', (tester) async {
    final (container, _) = await _pump(tester, call: CallSamples.active);
    container.read(stripProvider.notifier).show(StripSection.call);
    await _settle(tester);
    expect(find.text('Hang up'), findsWidgets);
    container.read(stripProvider.notifier).fold();
    await _settle(tester);
    expect(container.read(stripProvider).expanded, isTrue, reason: 'a running call keeps the column open');
    // The mark folds it, and the strip shows the call with Hang up.
    container.read(stripProvider.notifier).toggle();
    await _settle(tester);
    expect(container.read(stripProvider).expanded, isFalse);
    await _resize(tester, const Size(76, 720));
    expect(find.descendant(of: find.byKey(const ValueKey('strip')), matching: find.text('Hang up')), findsOneWidget);
  }, variant: _desktop);

  testWidgets('where the system cannot dock, a normal window with strip and column and no fold', (tester) async {
    final (container, window) = await _pump(tester, mode: DockMode.window);
    expect(find.byKey(const ValueKey('strip-field')), findsOneWidget);
    expect(find.bySemanticsLabel('Fold in'), findsNothing);
    expect(window.docks, isEmpty, reason: 'a normal window is left where the person put it');
    expect(container.read(stripProvider).expanded, isFalse);
  }, variant: _desktop);

  group('a window by default (P87)', () {
    // The owner's PC: three monitors in a row, the primary in the middle at
    // 125 %, a taskbar at the bottom of each.
    ScreenInfo screen(double l, double w, double h, double scale, {bool primary = false}) => ScreenInfo(
      bounds: Rect.fromLTWH(l, 0, w, h),
      work: Rect.fromLTWH(l, 0, w, h - 48 * scale),
      scale: scale,
      primary: primary,
    );
    final owner = [
      screen(-1920, 1920, 1080, 1),
      screen(0, 2560, 1440, 1.25, primary: true),
      screen(2560, 1920, 1080, 1),
    ];

    testWidgets('at the smallest window every button of the strip is whole, Team too', (tester) async {
      await _pump(
        tester,
        docked: false,
        size: _smallestInside,
        overrides: [faxAvailableProvider.overrideWithValue(true)],
      );
      final team = tester.getRect(find.text('Team'));
      final list = tester.getRect(find.ancestor(of: find.text('Team'), matching: find.byType(Scrollable)).first);
      expect(team.top >= list.top && team.bottom <= list.bottom, isTrue, reason: 'Team $team is cut by its list $list');
      expect(find.byKey(const ValueKey('strip-fax')), findsOneWidget);
      final settings = tester.getRect(find.byKey(const ValueKey('strip-settings')));
      expect(settings.bottom <= _smallestInside.height, isTrue);
    }, variant: _desktop);

    testWidgets('Fax is on the strip before the connection is made, and loads until then', (tester) async {
      final made = <Completer<ServerConnection?>>[];
      await _pump(
        tester,
        docked: false,
        connectedFax: true,
        overrides: [
          connectionProvider.overrideWith((ref, id) {
            made.add(Completer());
            return made.last.future;
          }),
        ],
      );
      await tester.tap(find.byKey(const ValueKey('strip-fax')));
      await _settle(tester);
      expect(find.byType(CircularProgressIndicator), findsOneWidget);
      expect(find.byKey(const ValueKey('fax-no-box')), findsNothing);
      made.single.complete(null);
      await _settle(tester);
      expect(find.byKey(const ValueKey('strip-fax')), findsOneWidget);
      await tester.tap(find.text('Try again'));
      await _settle(tester);
      expect(made, hasLength(2), reason: 'a connection that could not be made is asked for again');
      expect(find.byType(CircularProgressIndicator), findsOneWidget);
    }, variant: _desktop);

    testWidgets('where the system can dock, the app is still a window: strip and content, nothing folds', (
      tester,
    ) async {
      final (container, window) = await _pump(tester, docked: false);
      expect(find.byKey(const ValueKey('strip-field')), findsOneWidget, reason: 'the content beside the strip');
      expect(find.bySemanticsLabel('Fold in'), findsNothing, reason: 'no control that folds');
      expect(window.docks, isEmpty, reason: 'nothing docks by itself');
      await tester.sendKeyEvent(LogicalKeyboardKey.escape);
      container.read(stripProvider.notifier).show(StripSection.recent);
      container.read(stripProvider.notifier).show(StripSection.recent);
      await _settle(tester);
      expect(find.byKey(const ValueKey('strip-field')), findsOneWidget, reason: 'Esc and a second click fold nothing');
      expect(window.docks, isEmpty);
    }, variant: _desktop);

    testWidgets('docking turned off undocks the window and gives it its place back, from the strip itself', (
      tester,
    ) async {
      final window = FixedDesktopWindow(
        const DockCapabilities(DockMode.appBar),
        owner,
        const Rect.fromLTWH(200, 100, 520, 900),
      );
      final (container, _) = await _pump(tester, docked: false, window: window);
      await container
          .read(desktopSettingsProvider.notifier)
          .setDock(true, edge: DockEdge.left, screen: owner.first.bounds);
      await _settle(tester);
      expect(window.docks, isNotEmpty, reason: 'docked');
      window.frames.clear();
      await container.read(desktopSettingsProvider.notifier).setDock(false);
      await _settle(tester);
      expect(window.undocks, greaterThan(0), reason: 'the strip shell undocks, whoever started the app');
      expect(window.frames.last, const Rect.fromLTWH(200, 100, 520, 900), reason: 'the window is back where it was');
    }, variant: _desktop);

    testWidgets('just undocked, a window still as narrow as the strip shows the strip alone until it has its width', (
      tester,
    ) async {
      await _pump(tester, docked: false, size: const Size(76, 720));
      expect(tester.takeException(), isNull, reason: 'no column squeezed beside the strip');
      expect(find.byKey(const ValueKey('strip-field')), findsNothing);
      tester.view.physicalSize = const Size(416, 720) * tester.view.devicePixelRatio;
      await _settle(tester);
      expect(find.byKey(const ValueKey('strip-field')), findsOneWidget, reason: 'with its width, the content is back');
    }, variant: _desktop);

    testWidgets("turning docking on on the owner's middle screen asks for screen and edge, and docks nowhere before", (
      tester,
    ) async {
      final window = FixedDesktopWindow(
        const DockCapabilities(DockMode.appBar),
        owner,
        Rect.fromLTWH(1800, 200, 520, 900),
      );
      final (container, _) = await _pump(tester, docked: false, window: window);
      container.read(stripProvider.notifier).show(StripSection.settings);
      await _settle(tester);
      await openSettingsTopic(tester, 'computer');
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(const ValueKey('desktop-dock')).first);
      await tester.pumpAndSettle();
      expect(
        find.byKey(const ValueKey('desktop-dock-pick')),
        findsOneWidget,
        reason: 'both side edges border a monitor',
      );
      expect(window.docks, isEmpty, reason: 'nothing docks before the person picks');
      expect(container.read(desktopSettingsProvider).value!.dockToEdge, isFalse);

      // Nothing is picked yet, so one click on Dock cannot dock between
      // two monitors.
      final dock = tester.widget<NeoButton>(find.byKey(const ValueKey('desktop-dock-confirm')));
      expect(dock.onPressed, isNull, reason: 'Dock waits for a screen and an edge');

      // The right monitor: its outer edge, the right one, is picked with it.
      await tester.tap(find.byKey(const ValueKey('desktop-dock-screen-2')));
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(const ValueKey('desktop-dock-confirm')));
      await tester.pumpAndSettle();
      final settings = container.read(desktopSettingsProvider).value!;
      expect(settings.dockToEdge, isTrue);
      expect(settings.edge, DockEdge.right);
      expect(settings.dockScreen, owner[2].bounds);
      expect(window.docks.last.edge, DockEdge.right);
      expect(owner[2].bounds.contains(window.at!.center), isTrue, reason: 'moved to the picked screen before docking');
    }, variant: _desktop);

    testWidgets('on a screen with a free side, docking turns on at that outer edge at once', (tester) async {
      final window = FixedDesktopWindow(const DockCapabilities(DockMode.appBar), [
        owner[1],
        owner[2],
      ], Rect.fromLTWH(1800, 200, 520, 900));
      final (container, _) = await _pump(tester, docked: false, window: window);
      container.read(stripProvider.notifier).show(StripSection.settings);
      await _settle(tester);
      await openSettingsTopic(tester, 'computer');
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(const ValueKey('desktop-dock')).first);
      await tester.pumpAndSettle();
      expect(find.byKey(const ValueKey('desktop-dock-pick')), findsNothing);
      expect(window.docks.last.edge, DockEdge.left, reason: 'the right side borders the other monitor');
    }, variant: _desktop);

    testWidgets('turning docking off gives the window back where it was', (tester) async {
      final place = Rect.fromLTWH(1800, 200, 520, 900);
      final window = FixedDesktopWindow(const DockCapabilities(DockMode.appBar), [owner[1]], place);
      final (container, _) = await _pump(tester, docked: false, window: window);
      container.listen(windowKeeperProvider, (_, _) {});
      await container.read(desktopSettingsProvider.notifier).setDock(true, edge: DockEdge.right);
      await _settle(tester);
      expect(window.docks, isNotEmpty);
      window.at = Rect.fromLTWH(2464, 0, 96, 1380);
      await container.read(desktopSettingsProvider.notifier).setDock(false);
      await _settle(tester);
      expect(window.undocks, 1);
      expect(window.at, place);
    }, variant: _desktop);

    testWidgets('where the system cannot dock, the option is not shown', (tester) async {
      final (container, _) = await _pump(tester, mode: DockMode.window, docked: false);
      container.read(stripProvider.notifier).show(StripSection.settings);
      await _settle(tester);
      await openSettingsTopic(tester, 'computer');
      expect(find.byKey(const ValueKey('desktop-dock'), skipOffstage: false), findsNothing);
    }, variant: _desktop);

    testWidgets('undocked window puts the strip on the left and shows integrated window controls', (tester) async {
      final (container, window) = await _pump(tester, docked: false);
      final strip = tester.getRect(find.byKey(const ValueKey('strip')));
      final field = tester.getRect(find.byKey(const ValueKey('strip-field')));
      expect(strip.left, 0);
      expect(strip.right, lessThan(field.left), reason: 'undocked sidebar sits on the left of the content column');

      expect(find.byKey(const ValueKey('desktop-window-bar')), findsOneWidget);
      expect(find.byKey(const ValueKey('window-minimize')), findsOneWidget);
      expect(find.byKey(const ValueKey('window-maximize')), findsOneWidget);
      expect(find.byKey(const ValueKey('window-close')), findsOneWidget);

      await tester.tap(find.byKey(const ValueKey('window-minimize')));
      await tester.tap(find.byKey(const ValueKey('window-maximize')));
      await _settle(tester);
      expect(window.maximized, isTrue);
      expect(find.bySemanticsLabel('Restore'), findsOneWidget);
      await tester.drag(find.byKey(const ValueKey('desktop-window-drag')), const Offset(40, 0));
      await _settle(tester);
      await tester.tap(find.byKey(const ValueKey('window-close')));
      await _settle(tester);
      expect(window.events, containsAllInOrder(['minimize', 'toggleMaximize', 'startDrag', 'closeWindow']));

      // Clear vertical separation between window close and Settings in-page close.
      container.read(stripProvider.notifier).show(StripSection.settings);
      await _settle(tester);
      final windowClose = tester.getRect(find.byKey(const ValueKey('window-close')));
      final settingsClose = tester.getRect(find.bySemanticsLabel('Close settings'));
      expect(settingsClose.top, greaterThan(windowClose.bottom));
    }, variant: const TargetPlatformVariant({TargetPlatform.windows, TargetPlatform.linux}));

    testWidgets('Linux undocked window draws a 1 px hairline border when restored and removes it when maximized', (
      tester,
    ) async {
      await _pump(tester, docked: false);
      expect(find.byKey(const ValueKey('linux-window-border')), findsOneWidget);
      await tester.tap(find.byKey(const ValueKey('window-maximize')));
      await _settle(tester);
      expect(find.byKey(const ValueKey('linux-window-border')), findsNothing);
    }, variant: _desktop);

    testWidgets('macOS undocked window reserves traffic light clearance and hides Windows/Linux caption buttons', (
      tester,
    ) async {
      final (container, _) = await _pump(tester, docked: false, mode: DockMode.floating);
      expect(find.byKey(const ValueKey('desktop-window-bar')), findsOneWidget);
      expect(find.byKey(const ValueKey('mac-traffic-light-clearance')), findsOneWidget);
      expect(find.byKey(const ValueKey('window-minimize')), findsNothing);
      expect(find.byKey(const ValueKey('window-maximize')), findsNothing);
      expect(find.byKey(const ValueKey('window-close')), findsNothing);

      // Docked on macOS: borderless strip hides both drag bar and traffic light clearance.
      await tester.runAsync(() => container.read(desktopSettingsProvider.notifier).setDock(true));
      await _settle(tester);
      expect(find.byKey(const ValueKey('desktop-window-bar')), findsNothing);
      expect(find.byKey(const ValueKey('mac-traffic-light-clearance')), findsNothing);
    }, variant: const TargetPlatformVariant({TargetPlatform.macOS}));

    testWidgets('docked window respects DockEdge.right and DockEdge.left and hides integrated window controls', (
      tester,
    ) async {
      final (container, _) = await _pump(tester, docked: true);
      container.read(stripProvider.notifier).show(StripSection.recent);
      await _settle(tester);
      expect(find.byKey(const ValueKey('desktop-window-bar')), findsNothing);
      expect(find.byKey(const ValueKey('window-close')), findsNothing);

      var strip = tester.getRect(find.byKey(const ValueKey('strip')));
      var field = tester.getRect(find.byKey(const ValueKey('strip-field')));
      expect(field.right, lessThan(strip.left), reason: 'docked right places strip on the right');

      await container.read(desktopSettingsProvider.notifier).setEdge(DockEdge.left);
      await _settle(tester);
      strip = tester.getRect(find.byKey(const ValueKey('strip')));
      field = tester.getRect(find.byKey(const ValueKey('strip-field')));
      expect(strip.left, 0);
      expect(strip.right, lessThan(field.left), reason: 'docked left places strip on the left');
      expect(find.byKey(const ValueKey('desktop-window-bar')), findsNothing);
    }, variant: _desktop);

    testWidgets('pre-login sign-in and first-run screens show integrated window controls on desktop', (tester) async {
      final window = FixedDesktopWindow(const DockCapabilities(DockMode.appBar));
      await pumpApp(
        tester,
        systems: const [],
        size: const Size(416, 720),
        overrides: [
          desktopWindowProvider.overrideWithValue(window),
          desktopIntegrationProvider.overrideWithValue(
            DesktopIntegration(platform: TargetPlatform.android, environment: const {}),
          ),
        ],
      );
      await _settle(tester);
      expect(find.byKey(const ValueKey('desktop-window-bar')), findsOneWidget);
      expect(find.byKey(const ValueKey('window-close')), findsOneWidget);

      await _pump(tester, docked: false, extraPrefs: {'first_run_pending': 'true'});
      expect(find.byType(FirstRunScreen), findsOneWidget);
      expect(find.byKey(const ValueKey('desktop-window-bar')), findsOneWidget);
      expect(find.byKey(const ValueKey('window-close')), findsOneWidget);
    }, variant: const TargetPlatformVariant({TargetPlatform.windows, TargetPlatform.linux}));

    testWidgets('mobile never shows integrated desktop window controls', (tester) async {
      await pumpApp(tester, systems: const []);
      await tester.pumpAndSettle();
      expect(find.byKey(const ValueKey('desktop-window-bar')), findsNothing);
      expect(find.byKey(const ValueKey('window-close')), findsNothing);

      await pumpApp(tester);
      await tester.pumpAndSettle();
      expect(find.byKey(const ValueKey('desktop-window-bar')), findsNothing);
      expect(find.byKey(const ValueKey('window-close')), findsNothing);
    });
  });

  testWidgets('the edge in the settings moves the strip and the window', (tester) async {
    final (container, window) = await _pump(tester);
    await container.read(desktopSettingsProvider.notifier).setEdge(DockEdge.left);
    await _settle(tester);
    expect(window.docks.last.edge, DockEdge.left);
    final strip = tester.getRect(find.byKey(const ValueKey('strip')));
    expect(strip.left, 0);
  }, variant: _desktop);

  group('the call in the column', () {
    // Short: a 768 px screen less a task bar. Tall: a 1080 px screen.
    const short = Size(416, 720);
    const tall = Size(416, 1024);
    final states = {
      'incoming': CallSamples.incoming,
      'call': CallSamples.active,
      'on hold': CallSamples.onHold,
      'second call': CallSamples.secondRings,
      'two calls': CallSamples.twoCalls,
      'transfer': CallSamples.transferAskFirst,
      'reconnecting': CallSamples.reconnecting,
    };
    for (final MapEntry(key: name, value: call) in states.entries) {
      for (final (size, scale) in [(short, 1.0), (short, 2.0), (tall, 1.0), (tall, 2.0)]) {
        testWidgets('$name fits ${size.height.toInt()} px high at text ${scale}x without scrolling', (tester) async {
          final (container, _) = await _pump(tester, call: call, textScale: scale);
          container.read(stripProvider.notifier).show(StripSection.call);
          await _settle(tester);
          await _resize(tester, size);
          for (final scrollable in tester.stateList<ScrollableState>(
            find.descendant(of: find.byType(CallView), matching: find.byType(Scrollable)),
          )) {
            expect(scrollable.position.maxScrollExtent, 0, reason: 'the call scrolls');
          }
          final bottom = size.height;
          final last = call.phase == CallPhase.incoming ? find.text('Answer') : find.text('Hang up');
          expect(tester.getRect(last).bottom, lessThanOrEqualTo(bottom));
          final keys = tester.widgetList<CallControl>(find.byType(CallControl)).map((k) => k.size).toList();
          final answer = tester.widgetList<RoundCallAction>(find.byType(RoundCallAction)).map((k) => k.size).toList();
          if (scale == 1 && size == tall) {
            // The keys fill the column's width: three of about 90 px.
            for (final k in keys) {
              expect(k, greaterThanOrEqualTo(84), reason: 'a key of $k px');
            }
            for (final a in answer) {
              expect(a, greaterThanOrEqualTo(96), reason: 'Answer and Decline of $a px');
            }
          }
          for (final k in [...keys, ...answer]) {
            expect(k, greaterThanOrEqualTo(44), reason: 'smaller than a touch target');
          }
        }, variant: _desktop);
      }
    }

    for (final (where, size) in const [('beside the keys', Size(1500, 860)), ('over the page', Size(416, 720))]) {
      testWidgets('Audio lists the microphones and speakers $where and leaves Hang up free', (tester) async {
        final calls = _Calls();
        final system = FakeSystemDevices();
        final (container, _) = await _pump(
          tester,
          call: CallSamples.active,
          callSource: calls,
          docked: false,
          size: size,
          overrides: [callDevicesProvider.overrideWith((ref) => callDevicesOver(ref, system))],
        );
        container.read(stripProvider.notifier).show(StripSection.call);
        await _settle(tester);
        final list = find.byType(CallDevicesSheet);
        final audio = find.descendant(of: find.byType(ActiveCallScreen), matching: find.text('Audio'));
        await tester.tap(audio);
        await _settle(tester);
        final sheet = tester.getRect(list);
        final hangUp = tester.getRect(find.byType(HangUpButton));
        expect(sheet.overlaps(hangUp), isFalse);
        if (where == 'beside the keys') {
          expect(sheet.left, greaterThan(tester.getRect(find.text('Keypad')).right));
        }

        // One that opens turns a ring, and the one before keeps the check until then
        final devices = container.read(callDevicesProvider)!..microphoneInUse = 'mic-own';
        Future<void> follow() async => devices.use((await devices.wantedMicrophone())!);
        final following = devices.changes.listen((_) => unawaited(follow()));
        system.gate = Completer<void>();
        final microphones = find.descendant(of: list, matching: find.byType(OptionRow));
        OptionRow row(int n) => tester.widget<OptionRow>(microphones.at(n));
        await tester.tap(microphones.at(1));
        await _settle(tester);
        expect((row(0).selected, row(1).selected, row(1).opening), (true, false, true));
        system.gate!.complete();
        await _settle(tester);
        expect((row(0).selected, row(1).selected, row(1).opening), (false, true, false));

        // A choice is kept and marked; one plugged in now is in the open list
        await tester.tap(find.descendant(of: list, matching: find.text('Jabra Evolve2 65')).last);
        await _settle(tester);
        expect(container.read(callSettingsProvider).value!.speaker?.id, 'out-jabra');
        expect(list, findsOneWidget, reason: 'it stays open');
        system.plug(
          const ce.CallDeviceList(
            microphones: [ce.CallDevice('mic-own', 'Built-in microphone'), ce.CallDevice('usb', 'USB microphone')],
            speakers: [ce.CallDevice('out-own', 'Built-in speakers')],
          ),
        );
        await _settle(tester);
        expect(find.descendant(of: list, matching: find.text('USB microphone')), findsOneWidget);
        // The chosen speaker is gone: the call page says so
        expect(find.textContaining('Jabra Evolve2 65 is gone'), findsOneWidget);

        // Tab goes on from the list to Hang up
        final hangUpFocus = tester.widget<HangUpButton>(find.byType(HangUpButton)).focusNode!;
        var tabs = 0;
        while (!hangUpFocus.hasFocus && tabs++ < 12) {
          await tester.sendKeyEvent(LogicalKeyboardKey.tab);
          await tester.pump();
        }
        expect(tabs, greaterThan(3), reason: 'through the list first');
        expect(hangUpFocus.hasFocus, isTrue);
        expect(list, findsOneWidget);

        unawaited(following.cancel());
        // Escape closes it, and so does the first click on Hang up, which counts
        await tester.sendKeyEvent(LogicalKeyboardKey.escape);
        await _settle(tester);
        expect(list, findsNothing);
        await tester.tap(audio);
        await _settle(tester);
        await tester.tap(find.byType(HangUpButton));
        await _settle(tester);
        expect(list, findsNothing);
        expect(calls.done, ['hangUp']);
      }, variant: _desktop);
    }

    testWidgets('folded, the strip opens the call with the list', (tester) async {
      final (container, _) = await _pump(tester, call: CallSamples.active);
      container.read(stripProvider.notifier).toggle();
      await _settle(tester);
      await _resize(tester, const Size(76, 720));
      await tester.tap(find.descendant(of: find.byKey(const ValueKey('strip-live')), matching: find.text('Audio')));
      await _settle(tester);
      await _resize(tester, const Size(416, 720));
      expect(find.byType(CallDevicesSheet), findsOneWidget);
    }, variant: _desktop);

    testWidgets('a key off for now says why', (tester) async {
      final calls = _Calls();
      final (container, _) = await _pump(tester, call: CallSamples.active, callSource: calls);
      container.read(stripProvider.notifier).show(StripSection.call);
      await _settle(tester);
      calls.set(CallSamples.reconnecting);
      await _settle(tester);
      final mute = find.ancestor(of: find.text('Mute'), matching: find.byType(Tooltip));
      expect(tester.widget<Tooltip>(mute).message, 'Works again once the call is back');
      expect(
        tester.getSemantics(find.bySemanticsLabel('Mute')),
        isSemantics(label: 'Mute', hint: 'Works again once the call is back'),
      );

      calls.set(CallSamples.twoCalls);
      await _settle(tester);
      final add = find.ancestor(of: find.text('Add person'), matching: find.byType(Tooltip));
      expect(tester.widget<Tooltip>(add).message, 'Works with one call: join or end the other first');
      // A key that works has no reason.
      expect(find.ancestor(of: find.text('Mute'), matching: find.byType(Tooltip)), findsNothing);
    }, variant: _desktop);
  });

  group('one search field per screen', () {
    testWidgets('on Team the field at the top filters the team, and a number is offered to call', (tester) async {
      final (container, _) = await _pump(
        tester,
        docked: false,
        overrides: [teamRepositoryProvider.overrideWithValue(FakeTeamRepository.sample())],
      );
      container.read(stripProvider.notifier).show(StripSection.team);
      await _settle(tester);
      expect(find.byType(NeoTextField), findsOneWidget, reason: 'two search fields on Team');
      expect(find.text('Jonas Weber'), findsWidgets);
      expect(find.text('Lea Brandt'), findsWidgets);

      await tester.enterText(find.byKey(const ValueKey('strip-field')), 'lea');
      await _settle(tester);
      expect(find.text('Lea Brandt'), findsWidgets, reason: 'the team list filtered in place');
      expect(find.text('Jonas Weber'), findsNothing);
      expect(find.byKey(const ValueKey('strip-call-number')), findsNothing);

      await tester.enterText(find.byKey(const ValueKey('strip-field')), '030 23125 777');
      await _settle(tester);
      expect(find.byKey(const ValueKey('strip-call-number')), findsOneWidget, reason: 'a typed number offers the call');

      // Leaving Team, its list is whole again.
      container.read(stripProvider.notifier).show(StripSection.recent);
      await _settle(tester);
      expect(container.read(teamProvider).value!.query, '');
    }, variant: _desktop);
  });

  group('the strip\'s words fit', () {
    testWidgets('Settings in German at 125 % in the narrowest window cut no words off', (tester) async {
      final (container, _) = await _pump(
        tester,
        docked: false,
        locale: const Locale('de'),
        pixelRatio: 1.25,
        size: const Size(416, 720),
      );
      container.read(stripProvider.notifier).show(StripSection.settings);
      await _settle(tester);
      final list = find.descendant(of: find.byType(SettingsScreen), matching: find.byType(Scrollable)).first;
      final cut = <String>{};
      for (var page = 0; page < 40; page++) {
        // A field's placeholder is one line by nature: an example, not a word cut off.
        final texts = find.descendant(of: find.byType(SettingsScreen), matching: find.byType(RichText));
        final hints = find.descendant(of: find.byType(InputDecorator), matching: find.byType(RichText));
        final inFields = hints.evaluate().toSet();
        for (final p in [
          for (final e in texts.evaluate())
            if (!inFields.contains(e)) e.renderObject! as RenderParagraph,
        ]) {
          if (p.didExceedMaxLines) cut.add(p.text.toPlainText());
        }
        final position = tester.state<ScrollableState>(list).position;
        if (position.pixels >= position.maxScrollExtent) break;
        position.jumpTo((position.pixels + 300).clamp(0, position.maxScrollExtent));
        await tester.pump();
      }
      expect(cut, isEmpty, reason: 'cut off with an ellipsis');
    }, variant: _desktop);

    for (final locale in AppLocalizations.supportedLocales) {
      for (final scale in [1.0, 2.0]) {
        testWidgets('in ${locale.toLanguageTag()} at text ${scale}x', (tester) async {
          await _pump(tester, docked: false, locale: locale, pixelRatio: 1.25, textScale: scale);
          final strip = tester.getRect(find.byKey(const ValueKey('strip')));
          final words = find.descendant(of: find.byKey(const ValueKey('strip')), matching: find.byType(Text));
          expect(words, findsWidgets);
          for (final e in words.evaluate()) {
            final text = (e.widget as Text).data ?? '';
            final r = tester.getRect(find.byWidget(e.widget));
            expect(
              r.left >= strip.left + 3 && r.right <= strip.right - 3,
              isTrue,
              reason: '"$text" reaches the strip\'s side: $r in $strip',
            );
          }
        }, variant: _desktop);
      }
    }
  });

  group('window goldens (P87)', () {
    // The window at the scalings a computer has, at its smallest, its first
    // and its two-column size.
    final smallest = _smallestInside;
    const first = Size(416, 720);
    const twoColumns = Size(760, 720);
    final cases = <(String, Size, double, bool, Locale)>[
      for (final dpr in [1.0, 1.25, 1.5, 1.75, 2.0]) ('first-${dpr}x', first, dpr, false, const Locale('en')),
      for (final dark in [false, true])
        for (final locale in const [Locale('en'), Locale('de')]) ...[
          ('smallest', smallest, 1.25, dark, locale),
          ('two-columns', twoColumns, 1.25, dark, locale),
        ],
      ('first', first, 1.25, true, const Locale('de')),
    ];
    for (final (name, size, dpr, dark, locale) in cases) {
      final file = '$name-${dark ? 'dark' : 'light'}-${locale.languageCode}';
      testWidgets('window $file', (tester) async {
        final (container, _) = await _pump(
          tester,
          docked: false,
          dark: dark,
          pixelRatio: dpr,
          locale: locale,
          size: size,
        );
        container.read(stripProvider.notifier).show(StripSection.team);
        await _settle(tester);
        await expectLater(find.byType(MaterialApp), matchesGoldenFile('goldens/window/$file.png'));
      }, variant: _desktop);
    }
  });

  group('goldens', () {
    final states = <String, (Size, CallViewState?, void Function(ProviderContainer))>{
      'folded': (const Size(76, 720), null, (_) {}),
      'recent': (const Size(416, 720), null, (c) => c.read(stripProvider.notifier).show(StripSection.recent)),
      'dial': (const Size(416, 720), null, (c) => c.read(stripProvider.notifier).type('jonas')),
      'team': (const Size(416, 720), null, (c) => c.read(stripProvider.notifier).show(StripSection.team)),
      'chat': (const Size(416, 720), null, (c) => c.read(stripProvider.notifier).show(StripSection.chat)),
      'voicemail': (const Size(416, 720), null, (c) => c.read(stripProvider.notifier).show(StripSection.voicemail)),
      'settings': (const Size(416, 720), null, (c) => c.read(stripProvider.notifier).show(StripSection.settings)),
      'incoming-folded': (const Size(76, 720), CallSamples.incoming, (c) => c.read(stripProvider.notifier).fold()),
      'incoming': (
        const Size(416, 720),
        CallSamples.incoming,
        (c) => c.read(stripProvider.notifier).show(StripSection.call),
      ),
      'call': (const Size(416, 720), CallSamples.active, (c) => c.read(stripProvider.notifier).show(StripSection.call)),
      'call-folded': (const Size(76, 720), CallSamples.active, (c) => c.read(stripProvider.notifier).toggle()),
      'emergency-waits-folded': (
        const Size(76, 720),
        CallSamples.emergencyWaits,
        (c) => c.read(stripProvider.notifier).toggle(),
      ),
      'two-calls': (
        const Size(416, 720),
        CallSamples.twoCalls,
        (c) => c.read(stripProvider.notifier).show(StripSection.call),
      ),
      'transfer': (
        const Size(416, 720),
        CallSamples.transferAskFirst,
        (c) => c.read(stripProvider.notifier).show(StripSection.call),
      ),
      'call-no-microphone': (
        const Size(416, 720),
        const CallViewState(
          party: CallParty(name: '112', number: '112'),
          phase: CallPhase.active,
          elapsed: Duration(seconds: 12),
          microphoneMissing: true,
        ),
        (c) => c.read(stripProvider.notifier).show(StripSection.call),
      ),
      'incoming-tall': (
        const Size(416, 1024),
        CallSamples.incoming,
        (c) => c.read(stripProvider.notifier).show(StripSection.call),
      ),
      'call-tall': (
        const Size(416, 1024),
        CallSamples.active,
        (c) => c.read(stripProvider.notifier).show(StripSection.call),
      ),
      'two-calls-tall': (
        const Size(416, 1024),
        CallSamples.twoCalls,
        (c) => c.read(stripProvider.notifier).show(StripSection.call),
      ),
      'transfer-tall': (
        const Size(416, 1024),
        CallSamples.transferAskFirst,
        (c) => c.read(stripProvider.notifier).show(StripSection.call),
      ),
      'wide': (
        const Size(796, 720),
        CallSamples.active,
        (c) => c.read(stripProvider.notifier).show(StripSection.recent),
      ),
    };
    for (final dark in [false, true]) {
      for (final topic in ['calls', 'sound', 'search']) {
        testWidgets('strip settings $topic ${dark ? 'dark' : 'light'}', (tester) async {
          final (container, _) = await _pump(tester, dark: dark);
          container.read(stripProvider.notifier).show(StripSection.settings);
          await _settle(tester);
          if (topic == 'search') {
            await tester.enterText(find.byKey(const ValueKey('settings-search')), 'ring');
            await _settle(tester);
          } else {
            await openSettingsTopic(tester, topic);
          }
          await expectLater(
            find.byType(MaterialApp),
            matchesGoldenFile('goldens/strip/settings-$topic-${dark ? 'dark' : 'light'}.png'),
          );
        }, variant: _desktop);
      }
      for (final MapEntry(key: name, value: (size, call, setUp)) in states.entries) {
        testWidgets('strip $name ${dark ? 'dark' : 'light'}', (tester) async {
          final (container, _) = await _pump(tester, call: call, dark: dark);
          setUp(container);
          await _settle(tester);
          await _resize(tester, size);
          await expectLater(
            find.byType(MaterialApp),
            matchesGoldenFile('goldens/strip/$name-${dark ? 'dark' : 'light'}.png'),
          );
        }, variant: _desktop);
      }
    }
    testWidgets('strip docked left light', (tester) async {
      final (container, _) = await _pump(tester);
      await container.read(desktopSettingsProvider.notifier).setEdge(DockEdge.left);
      container.read(stripProvider.notifier).show(StripSection.recent);
      await _settle(tester);
      await expectLater(find.byType(MaterialApp), matchesGoldenFile('goldens/strip/docked-left-light.png'));
    }, variant: _desktop);
  });

  group('the incoming-call window', () {
    Future<(ProviderContainer, FixedDesktopWindow, _Calls)> inTray(WidgetTester tester, {bool dark = false}) async {
      final calls = _Calls();
      final (container, window) = await _pump(tester, dark: dark, callSource: calls);
      container.listen(incomingPopupProvider, (_, _) {});
      window.shown = false;
      window.events.clear();
      calls.set(CallSamples.incoming);
      await _settle(tester);
      return (container, window, calls);
    }

    testWidgets('in the tray, a ringing call brings it up; Answer brings the strip back with the call', (tester) async {
      final (container, window, calls) = await inTray(tester);
      expect(window.events, ['popup 360x104']);
      expect(container.read(stripProvider).popup, isTrue);
      await _resize(tester, popupSize);
      expect(find.byKey(const ValueKey('incoming-popup')), findsOneWidget);
      expect(find.byKey(const ValueKey('desktop-window-bar')), findsNothing);
      expect(find.text('Nordlicht Bäckerei'), findsOneWidget);

      calls.set(CallSamples.active);
      await _settle(tester);
      expect(window.events, ['popup 360x104', 'show']);
      expect(container.read(stripProvider).popup, isFalse);
      expect(container.read(stripProvider).section, StripSection.call);
    }, variant: _desktop);

    testWidgets('declined or ended, the app goes back to the tray', (tester) async {
      final (_, window, calls) = await inTray(tester);
      calls.set(null);
      await _settle(tester);
      expect(window.events, ['popup 360x104', 'hide']);
    }, variant: _desktop);

    testWidgets('a caller without a name: the number is whole at a large text size', (tester) async {
      final calls = _Calls();
      final (container, window) = await _pump(tester, callSource: calls, textScale: 1.6);
      container.listen(incomingPopupProvider, (_, _) {});
      window.shown = false;
      calls.set(
        const CallViewState(
          party: CallParty(name: '', number: '+49 30 23125 999'),
          phase: CallPhase.incoming,
          line: 'the Support line',
        ),
      );
      await _settle(tester);
      await _resize(tester, popupSize);
      final number = tester.renderObject<RenderParagraph>(find.text('+49 30 23125 999'));
      expect(number.didExceedMaxLines, isFalse);
      expect(number.getMaxIntrinsicWidth(double.infinity), lessThanOrEqualTo(number.size.width + 0.5));
      expect(tester.takeException(), isNull);
    }, variant: _desktop);

    testWidgets('a normal window (P87) in the tray: after the call it is a window again', (tester) async {
      final calls = _Calls();
      final (container, window) = await _pump(tester, callSource: calls, docked: false);
      container.listen(incomingPopupProvider, (_, _) {});
      window.shown = false;
      window.events.clear();
      calls.set(CallSamples.incoming);
      await _settle(tester);
      expect(window.events, ['popup 360x104']);
      final undocks = window.undocks;
      calls.set(CallSamples.active);
      await _settle(tester);
      expect(window.undocks, undocks + 1, reason: 'the frame and the window rules come back');
      expect(window.events.last, 'show');
      expect(container.read(stripProvider).popup, isFalse);
    }, variant: _desktop);

    testWidgets('a call answered before the window says that it is hidden brings no incoming window', (tester) async {
      final calls = _Calls();
      final window = _SlowWindow();
      final (container, _) = await _pump(tester, callSource: calls, window: window);
      container.listen(incomingPopupProvider, (_, _) {});
      window
        ..shown = false
        ..events.clear();
      calls.set(CallSamples.incoming);
      await _settle(tester);
      calls.set(CallSamples.active);
      await _settle(tester);
      window.answer.complete(false);
      await _settle(tester);
      expect(window.events, isEmpty);
      expect(container.read(stripProvider).popup, isFalse);
    }, variant: _desktop);

    testWidgets('with the window on the screen the strip shows the call, no second window', (tester) async {
      final calls = _Calls();
      final (container, window) = await _pump(tester, callSource: calls);
      container.listen(incomingPopupProvider, (_, _) {});
      window.events.clear();
      calls.set(CallSamples.incoming);
      await _settle(tester);
      expect(window.events, isEmpty);
      expect(container.read(stripProvider).popup, isFalse);
    }, variant: _desktop);

    for (final dark in [false, true]) {
      testWidgets('incoming window ${dark ? 'dark' : 'light'}', (tester) async {
        await inTray(tester, dark: dark);
        await _resize(tester, popupSize);
        await expectLater(
          find.byType(MaterialApp),
          matchesGoldenFile('goldens/strip/incoming-window-${dark ? 'dark' : 'light'}.png'),
        );
      }, variant: _desktop);
    }
  });
}
