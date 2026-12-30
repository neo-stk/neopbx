import 'dart:async';
import 'dart:io';
import 'dart:ui' as ui;

import 'package:dbus/dbus.dart';
import 'package:flutter/foundation.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/app/providers.dart';
import 'package:neopbx/core/api/server_address.dart';
import 'package:neopbx/core/phone_systems/phone_system.dart';
import 'package:neopbx/core/platform/desktop_links.dart';
import 'package:neopbx/core/platform/desktop_window.dart';
import 'package:neopbx/core/storage/stores.dart';
import 'package:neopbx/features/calls/call_providers.dart';
import 'package:neopbx/features/calls/call_samples.dart';
import 'package:neopbx/features/desktop/desktop_providers.dart';
import 'package:neopbx/features/desktop/strip/strip_state.dart';
import 'package:neopbx/features/desktop/tray/system_tray.dart';
import 'package:neopbx/features/desktop/tray/tray_icon.dart';
import 'package:neopbx/features/desktop/tray/tray_model.dart';
import 'package:neopbx/features/desktop/tray/tray_providers.dart';
import 'package:neopbx/features/desktop/updates/update_providers.dart';
import 'package:neopbx/features/fax/fax_models.dart';
import 'package:neopbx/features/recent/recent_models.dart';
import 'package:neopbx/features/status/status_repository.dart';
import 'package:neopbx/l10n/gen/app_localizations_en.dart';

PhoneSystem _system(String id, String name) =>
    PhoneSystem(id: id, address: ServerAddress.stored('https://$id.example.com')!, name: name, signedIn: true);

RecentCallItem _recent(String id, String name, String number, {bool anonymous = false}) => RecentCallItem(
  id: id,
  kind: RecentCallKind.incoming,
  name: name,
  number: number,
  callbackNumber: number,
  startedAt: DateTime.utc(2026, 12, 10, 9),
  talkDuration: Duration.zero,
  anonymous: anonymous,
);

class _Tray implements SystemTray {
  _Tray({this.there = true});

  bool there;
  final sets = <({TrayIconImage icon, String tooltip, List<TrayItem> menu})>[];
  final _clicks = StreamController<String>.broadcast();

  void click(String id) => _clicks.add(id);

  @override
  Future<bool> set({required TrayIconImage icon, required String tooltip, required List<TrayItem> menu}) async {
    sets.add((icon: icon, tooltip: tooltip, menu: menu));
    return there;
  }

  @override
  Future<void> remove() async {}

  @override
  Stream<String> get clicks => _clicks.stream;
}

class _Links implements DesktopLinks {
  const _Links({required this.hidden});

  final bool hidden;

  @override
  Future<List<String>> takeInitialLinks() async => const [];

  @override
  Future<bool> startedHidden() async => hidden;

  @override
  Future<String?> startServer() async => null;

  @override
  Stream<String> get links => const Stream.empty();
}

class _Calls implements CallStarter {
  final called = <String>[];

  @override
  Future<void> call(String target) async => called.add(target);
}

/// A StatusNotifierWatcher, as the panel runs it.
class _Watcher extends DBusObject {
  _Watcher({required this.host}) : super(DBusObjectPath('/StatusNotifierWatcher'));

  final bool host;
  final items = <String>[];

  /// The panel takes no new item.
  bool refuses = false;

  @override
  Future<DBusMethodResponse> getProperty(String interface, String name) async =>
      name == 'IsStatusNotifierHostRegistered'
      ? DBusGetPropertyResponse(DBusBoolean(host))
      : DBusMethodErrorResponse.unknownProperty();

  @override
  Future<DBusMethodResponse> handleMethodCall(DBusMethodCall call) async {
    if (call.name == 'RegisterStatusNotifierItem') {
      if (refuses) return DBusMethodErrorResponse.failed();
      items.add(call.values[0].asString());
      return DBusMethodSuccessResponse();
    }
    return DBusMethodErrorResponse.unknownMethod();
  }
}

void main() {
  test('a fax on its way has a row that says to whom and which page', () {
    TrayView view(FaxItem? sending) => trayView(
      l10n: AppLocalizationsEn(),
      call: null,
      systems: PhoneSystems.empty,
      status: null,
      recent: const [],
      count: 0,
      sending: sending,
    );
    expect(view(null).menu.where((i) => i.id.startsWith(TrayAction.faxPrefix)), isEmpty);
    final row = view(
      FaxItem(
        id: '41',
        direction: FaxDirection.outgoing,
        status: 'sending',
        stage: FaxStage.sending,
        createdAt: DateTime.utc(2026, 12, 24),
        remoteName: 'Nordlicht Bäckerei',
        page: 2,
        pagesDone: 1,
        pages: 4,
        rateBps: 14400,
      ),
    ).menu.singleWhere((i) => i.id == 'fax:41');
    expect(row.label, 'Fax: Nordlicht Bäckerei, Sending page 2 of 4');
    expect(row.enabled, isTrue);
  });

  final l10n = AppLocalizationsEn();

  group('trayView', () {
    test('concept C: state, Call from, status, three people to call back, show, settings, quit', () {
      final view = trayView(
        l10n: l10n,
        call: CallSamples.incoming,
        systems: PhoneSystems([_system('a', 'Fernhill'), _system('b', 'Nordlicht')], 'b'),
        status: FakeStatusRepository.defaultSnapshot(status: 'dnd'),
        recent: [
          _recent('1', 'Lea Brandt', '+49 30 23125 202'),
          _recent('2', 'Lea Brandt', '+49 30 23125 202'),
          _recent('3', '', '', anonymous: true),
          _recent('4', '', '+493023125417'),
          _recent('5', 'Aylin Kaya', '+49 30 23125 204'),
          _recent('6', 'Jonas Weber', '+49 30 23125 205'),
        ],
        count: 3,
        showKeys: 'Ctrl+Shift+Space',
      );
      expect(view.look, TrayLook.ringing);
      expect(view.tooltip, 'NeoPBX: A call is ringing (3)');
      expect(view.menu.map((i) => i.toString()).toList(), [
        'state "A call is ringing" (off)',
        '---',
        'system:a "Call from Fernhill"',
        'system:b "Call from Nordlicht" (checked)',
        '---',
        'status:available "Available"',
        'status:away "Away"',
        'status:dnd "Do not disturb" (checked)',
        '---',
        'call:+49 30 23125 202 "Call Lea Brandt"',
        'call:+493023125417 "Call +49 30 23125 417"',
        'call:+49 30 23125 204 "Call Aylin Kaya"',
        '---',
        'show "Show NeoPBX"',
        'settings "Settings…"',
        'quit "Quit"',
      ]);
      expect(view.menu.firstWhere((i) => i.id == TrayAction.show).keys, 'Ctrl+Shift+Space');
    });

    test('before sign-in: the state, show, settings and quit', () {
      final view = trayView(
        l10n: l10n,
        call: null,
        systems: PhoneSystems.empty,
        status: null,
        recent: const [],
        count: 0,
      );
      expect(view.look, TrayLook.ready);
      expect(view.tooltip, 'NeoPBX: Ready to call');
      expect(view.menu.map((i) => i.id), ['state', '', 'show', 'settings', 'quit']);
    });

    test('a running call', () {
      final view = trayView(
        l10n: l10n,
        call: CallSamples.active,
        systems: PhoneSystems.empty,
        status: null,
        recent: const [],
        count: 0,
      );
      expect(view.look, TrayLook.inCall);
      expect(view.menu.first.label, 'In a call');
    });
  });

  group('renderTrayIcon', () {
    Color pixel(TrayIconImage icon, double x, double y) {
      final i = ((y * icon.size).floor() * icon.size + (x * icon.size).floor()) * 4;
      final p = icon.rgba;
      return Color.fromARGB(p[i + 3], p[i], p[i + 1], p[i + 2]);
    }

    testWidgets('the lamp: red while ringing (blinking), lime in a call; the count in the corner', (tester) async {
      await tester.runAsync(() async {
        final mark = await loadTrayMark(TrayMarkTone.onDark);
        final ready = await renderTrayIcon(mark: mark, look: TrayLook.ready, count: 0);
        final ringing = await renderTrayIcon(mark: mark, look: TrayLook.ringing, count: 0);
        final dark = await renderTrayIcon(mark: mark, look: TrayLook.ringing, count: 0, lampOn: false);
        final inCall = await renderTrayIcon(mark: mark, look: TrayLook.inCall, count: 0);
        final unread = await renderTrayIcon(mark: mark, look: TrayLook.ready, count: 12);

        expect(pixel(ringing, 0.78, 0.78), const Color(0xFFC0272D));
        expect(pixel(inCall, 0.78, 0.78), const Color(0xFF4D8F06));
        expect(pixel(dark, 0.78, 0.78), pixel(ready, 0.78, 0.78), reason: 'the blink shows the plain mark');
        expect(pixel(ready, 0.78, 0.78), isNot(const Color(0xFFC0272D)));
        // The count's badge at the upper corner, its edge clear of the mark.
        expect(pixel(unread, 0.9, 0.12).r, greaterThan(0.6));
        // macOS: the number is a hole in the badge, white elsewhere.
        final hollow = await renderTrayIcon(mark: mark, look: TrayLook.ready, count: 8, shapeOnly: true);
        final solid = await renderTrayIcon(mark: mark, look: TrayLook.ready, count: 8);
        var holes = 0;
        for (var i = 0; i < hollow.rgba.length; i += 4) {
          if (solid.rgba[i] > 240 && solid.rgba[i + 1] > 240 && solid.rgba[i + 3] == 255 && hollow.rgba[i + 3] < 40) {
            holes++;
          }
        }
        expect(holes, greaterThan(10));
        expect(ready.png.sublist(1, 4), 'PNG'.codeUnits);
        expect(ready.rgba.length, 64 * 64 * 4);
        mark.dispose();
      });
    });
  });

  test('the Linux mark follows the panel: GNOME dark, then the colour scheme, then the GTK theme, else light', () {
    expect(linuxTrayTone(desktop: 'ubuntu:GNOME', colorScheme: 2), TrayMarkTone.onDark);
    expect(linuxTrayTone(desktop: 'KDE', colorScheme: 1), TrayMarkTone.onDark);
    expect(linuxTrayTone(desktop: 'KDE', colorScheme: 2, gtkTheme: "'Breeze-Dark'"), TrayMarkTone.onLight);
    expect(linuxTrayTone(desktop: 'XFCE', colorScheme: 0, gtkTheme: "'Greybird-dark'"), TrayMarkTone.onDark);
    expect(linuxTrayTone(desktop: 'XFCE', gtkTheme: "'Greybird'"), TrayMarkTone.onLight);
    expect(linuxTrayTone(desktop: ''), TrayMarkTone.onLight);
  });

  test('rgbaToArgb puts alpha first, as StatusNotifierItem wants', () {
    expect(rgbaToArgb(Uint8List.fromList([1, 2, 3, 4])), [4, 1, 2, 3]);
  });

  group('LinuxSystemTray', () {
    late Directory dir;
    late DBusServer server;
    late DBusAddress address;
    late DBusClient panel;

    setUp(() async {
      dir = await Directory.systemTemp.createTemp('neopbx-tray');
      server = DBusServer();
      address = await server.listenAddress(DBusAddress.unix(path: '${dir.path}/bus'));
      panel = DBusClient(address);
    });

    tearDown(() async {
      await panel.close();
      await server.close();
      await dir.delete(recursive: true);
    });

    final icon = TrayIconImage(size: 2, png: Uint8List(0), rgba: Uint8List.fromList(List.filled(16, 9)));
    const menu = [
      TrayItem('state', 'Ready to call', enabled: false),
      TrayItem.separator(),
      TrayItem('status:dnd', 'Do_not disturb', checked: true),
      TrayItem('quit', 'Quit'),
      TrayItem('show', 'Show NeoPBX', keys: 'Ctrl+Shift+Space'),
      TrayItem('dock', 'Dock to the screen edge'),
    ];

    test('shows itself to the panel, with its menu, and passes clicks on', () async {
      await panel.requestName('org.kde.StatusNotifierWatcher');
      final watcher = _Watcher(host: true);
      await panel.registerObject(watcher);
      final tray = LinuxSystemTray(client: () => DBusClient(address), pid: 4242);
      final clicks = <String>[];
      tray.clicks.listen(clicks.add);

      expect(await tray.set(icon: icon, tooltip: 'NeoPBX: Ready to call', menu: menu), isTrue);
      expect(watcher.items, ['org.kde.StatusNotifierItem-4242-1']);

      final item = DBusRemoteObject(
        panel,
        name: 'org.kde.StatusNotifierItem-4242-1',
        path: DBusObjectPath('/StatusNotifierItem'),
      );
      final props = await item.getAllProperties('org.kde.StatusNotifierItem');
      expect(props['Menu'], DBusObjectPath('/MenuBar'));
      final pixmap = props['IconPixmap']!.asArray().single.asStruct();
      expect(pixmap[0].asInt32(), 2);
      expect(pixmap[2].asByteArray().length, 16);
      expect(props['ToolTip']!.asStruct()[3].asString(), 'NeoPBX: Ready to call');

      final menuObject = DBusRemoteObject(
        panel,
        name: 'org.kde.StatusNotifierItem-4242-1',
        path: DBusObjectPath('/MenuBar'),
      );
      Future<List<List<DBusValue>>> read() async {
        final layout = await menuObject.callMethod('com.canonical.dbusmenu', 'GetLayout', [
          const DBusInt32(0),
          const DBusInt32(-1),
          DBusArray.string(const []),
        ]);
        return layout.returnValues[1].asStruct()[2].asVariantArray().map((v) => v.asStruct()).toList();
      }

      final rows = await read();
      Map<String, DBusValue> rowProps(int i) => rows[i][1].asStringVariantDict();
      expect(rows, hasLength(6));
      expect(rowProps(0)['enabled'], const DBusBoolean(false));
      expect(rowProps(1)['type'], const DBusString('separator'));
      expect(rowProps(2)['label'], const DBusString('Do__not disturb'));
      expect(rowProps(2)['toggle-state'], const DBusInt32(1));
      expect(
        rowProps(4)['shortcut'],
        DBusArray(DBusSignature('as'), [
          DBusArray.string(const ['Control', 'Shift', 'space']),
        ]),
        reason: 'the menu shows the keys of Show NeoPBX',
      );
      expect(rowProps(5)['toggle-type'], const DBusString('checkmark'), reason: 'docking is on or off, no choice');
      expect(rowProps(5)['toggle-state'], const DBusInt32(0));

      Future<void> click(int id) => menuObject.callMethod('com.canonical.dbusmenu', 'Event', [
        DBusInt32(id),
        const DBusString('clicked'),
        DBusVariant(const DBusInt32(0)),
        const DBusUint32(0),
      ]);
      await click(4);
      await click(1); // The state line does nothing.
      await item.callMethod('org.kde.StatusNotifierItem', 'Activate', [const DBusInt32(0), const DBusInt32(0)]);
      await _until(() => clicks.length >= 2, 'the two clicks');
      expect(clicks, ['quit', SystemTray.activate]);

      // A new menu: the panel hears of it and reads it again.
      final updated = DBusRemoteObjectSignalStream(
        object: menuObject,
        interface: 'com.canonical.dbusmenu',
        name: 'LayoutUpdated',
      ).first;
      await Future<void>.delayed(const Duration(milliseconds: 20));
      expect(await tray.set(icon: icon, tooltip: 'NeoPBX: In a call', menu: menu.sublist(3)), isTrue);
      final signal = await updated.timeout(const Duration(seconds: 2));
      expect(signal.values[0].asUint32(), 2);
      // Its rows keep their ids, so none takes over what the panel knows of another
      expect([for (final row in await read()) row[0].asInt32()], [4, 5, 6]);
      await click(1); // Gone from the menu
      await click(4);
      await _until(() => clicks.length >= 3, 'the click in the new menu');
      expect(clicks.last, 'quit');
      expect(clicks, hasLength(3));
      await tray.remove();
    });

    test('a panel that refuses the icon: no tray, and the next change asks it again', () async {
      await panel.requestName('org.kde.StatusNotifierWatcher');
      final watcher = _Watcher(host: true)..refuses = true;
      await panel.registerObject(watcher);
      final tray = LinuxSystemTray(client: () => DBusClient(address), pid: 4245);
      expect(await tray.set(icon: icon, tooltip: 'NeoPBX', menu: menu), isFalse);
      expect(await tray.set(icon: icon, tooltip: 'NeoPBX', menu: menu), isFalse);
      watcher.refuses = false;
      expect(await tray.set(icon: icon, tooltip: 'NeoPBX', menu: menu), isTrue);
      expect(watcher.items, ['org.kde.StatusNotifierItem-4245-1']);
      await tray.remove();
    });

    test('no panel that shows items: no tray, so the window closes as usual', () async {
      await panel.requestName('org.kde.StatusNotifierWatcher');
      await panel.registerObject(_Watcher(host: false));
      final tray = LinuxSystemTray(client: () => DBusClient(address), pid: 4243);
      expect(await tray.set(icon: icon, tooltip: 'NeoPBX', menu: menu), isFalse);
      await tray.remove();
    });

    test('no watcher at all (GNOME without the extension)', () async {
      final tray = LinuxSystemTray(client: () => DBusClient(address), pid: 4244);
      expect(await tray.set(icon: icon, tooltip: 'NeoPBX', menu: menu), isFalse);
      await tray.remove();
    });
  });

  group('trayProvider', () {
    late _Tray tray;
    late FixedDesktopWindow window;
    late _Calls calls;
    late ProviderContainer container;

    final view = trayView(
      l10n: l10n,
      call: null,
      systems: PhoneSystems.empty,
      status: null,
      recent: [_recent('1', 'Lea Brandt', '+49 30 23125 202')],
      count: 0,
    );

    ProviderContainer start({
      required bool there,
      required bool hidden,
      TrayView? shown,
      _Updates? updates,
      WaitingHangups? hangups,
    }) {
      tray = _Tray(there: there);
      window = FixedDesktopWindow();
      calls = _Calls();
      final c = ProviderContainer(
        overrides: [
          systemTrayProvider.overrideWithValue(tray),
          desktopWindowProvider.overrideWithValue(window),
          desktopLinksProvider.overrideWithValue(_Links(hidden: hidden)),
          trayMarkToneProvider.overrideWith((ref) async => TrayMarkTone.onDark),
          trayViewProvider.overrideWithValue(shown ?? view),
          callStarterProvider.overrideWithValue(calls),
          waitingHangupsProvider.overrideWithValue(hangups ?? const _NoHangups()),
          emergencyUpProvider.overrideWithValue((_) => false),
          preferencesProvider.overrideWithValue(MemoryPreferencesStore()),
          secretStoreProvider.overrideWithValue(MemorySecretStore()),
          if (updates != null) updatesProvider.overrideWith(() => updates),
        ],
      );
      c.listen(trayProvider, (_, _) {});
      return c;
    }

    /// On Linux, and back before the test framework checks its variables.
    Future<void> onLinux(
      WidgetTester tester,
      Future<void> Function() body, {
      TargetPlatform system = TargetPlatform.linux,
    }) async {
      debugDefaultTargetPlatformOverride = system;
      try {
        await tester.runAsync(body);
      } finally {
        container.dispose();
        debugDefaultTargetPlatformOverride = null;
      }
    }

    // P155: Quit with an update waiting goes through the install; the app quits once, by the install when
    // it started, by Quit itself when it did not start, and not at all when the person went back
    for (final (outcome, quits) in [
      (InstallOutcome.started, false),
      (InstallOutcome.notStarted, true),
      (InstallOutcome.notNow, true),
      (InstallOutcome.cancelled, false),
    ]) {
      testWidgets('Quit with an update waiting that ${outcome.name}', (tester) async {
        await onLinux(tester, () async {
          final updates = _Updates(outcome);
          container = start(there: true, hidden: true, updates: updates);
          await _until(() => tray.sets.isNotEmpty, 'the tray');
          tray.click(TrayAction.quit);
          await _until(() => updates.asked == 1, 'the install asked');
          if (quits) await _until(() => window.events.contains('quit'), 'the quit');
          expect(updates.asked, 1);
          expect(window.events.where((e) => e == 'quit'), quits ? hasLength(1) : isEmpty);
        });
      });
    }

    testWidgets('an icon Windows refused is tried again, and the start at sign-in then goes to the tray', (
      tester,
    ) async {
      await onLinux(tester, system: TargetPlatform.windows, () async {
        container = start(there: false, hidden: true);
        await _until(() => tray.sets.isNotEmpty, 'the first try');
        expect(window.events, isEmpty);
        tray.there = true;
        await _until(() => window.events.isNotEmpty, 'the hidden window');
        expect(window.closeToTray, isTrue);
        expect(window.events, ['hide']);
      });
    });

    testWidgets('with a tray: closing hides, a start at sign-in goes to the tray, the menu acts', (tester) async {
      await onLinux(tester, () async {
        container = start(there: true, hidden: true);
        await _until(() => tray.sets.isNotEmpty && window.events.isNotEmpty, 'the tray and the hidden window');
        expect(tray.sets, hasLength(1));
        expect(tray.sets.single.tooltip, 'NeoPBX: Ready to call');
        expect(window.closeToTray, isTrue);
        expect(window.events, ['hide']);

        tray.click('call:+49 30 23125 202');
        tray.click(SystemTray.activate);
        await _until(() => calls.called.isNotEmpty && window.events.contains('show'), 'the call and the window');
        expect(calls.called, ['+49 30 23125 202']);
        expect(window.events, ['hide', 'show']);
        expect(container.read(stripProvider).expanded, isTrue);

        tray.click(TrayAction.quit);
        await _until(() => window.events.last == 'quit', 'the quit');
      });
    });

    testWidgets('without a tray the window stays and closes as usual', (tester) async {
      await onLinux(tester, () async {
        container = start(there: false, hidden: true);
        await _until(() => tray.sets.isNotEmpty, 'the tray');
        // Nothing hides the window later either
        await Future<void>.delayed(const Duration(milliseconds: 100));
        expect(tray.sets, hasLength(1));
        expect(window.closeToTray, isFalse);
        expect(window.events, isEmpty);
      });
    });

    // Without a tray a close quits; while a hang-up waits for its server it
    // goes through Quit and its question instead (#2324)
    testWidgets('without a tray a close with a hang-up waiting goes through Quit', (tester) async {
      await onLinux(tester, () async {
        final hangups = _WaitingHangups();
        container = start(there: false, hidden: true, hangups: hangups);
        await _until(() => tray.sets.isNotEmpty, 'the tray');
        expect(window.closeToTray, isFalse);
        hangups.set(true);
        await _until(() => window.closeToTray, 'the close going to the app');
        window.close();
        await _until(() => hangups.waited != null, "Quit's wait for the hang-up");
        expect(hangups.waited, const Duration(seconds: 5));
        hangups.set(false);
        await _until(() => !window.closeToTray, 'the close quitting again');
      });
    });

    testWidgets('a ringing call blinks the lamp', (tester) async {
      await onLinux(tester, () async {
        final ringing = trayView(
          l10n: l10n,
          call: CallSamples.incoming,
          systems: PhoneSystems.empty,
          status: null,
          recent: const [],
          count: 0,
        );
        container = start(there: true, hidden: false, shown: ringing);
        await _until(() => tray.sets.length >= 3, 'the lamp blinking');
        final icons = tray.sets.map((s) => s.icon).toSet();
        expect(tray.sets.length, greaterThanOrEqualTo(3));
        expect(icons, hasLength(2), reason: 'lamp on, lamp off, again');
      });
    });
  });
}

typedef Color = ui.Color;

/// Waits until [done] holds, at most [limit]. What the tray and the window do
/// runs on its own time, slower on a busy computer: a fixed wait failed there
/// (#2299).
Future<void> _until(bool Function() done, String what, {Duration limit = const Duration(seconds: 10)}) async {
  final end = DateTime.now().add(limit);
  while (!done()) {
    if (DateTime.now().isAfter(end)) fail('$what did not happen within ${limit.inSeconds} s');
    await Future<void>.delayed(const Duration(milliseconds: 10));
  }
}

/// Updates whose install on Quit ends as given.
class _Updates extends Updates {
  _Updates(this.outcome);

  final InstallOutcome outcome;
  int asked = 0;

  @override
  Future<InstallOutcome> installOnQuit() async {
    asked++;
    return outcome;
  }
}

/// No hang-up waits for its server (#2324).
class _NoHangups implements WaitingHangups {
  const _NoHangups();

  @override
  bool get hasPendingHangups => false;

  @override
  Stream<bool> get pendingChanges => const Stream.empty();

  @override
  Future<bool> sendWaitingHangups(Duration limit) async => true;
}

/// Hang-ups a test lets wait for their server (#2324).
class _WaitingHangups implements WaitingHangups {
  bool waiting = false;
  Duration? waited;
  final _changes = StreamController<bool>.broadcast();

  void set(bool now) {
    waiting = now;
    _changes.add(now);
  }

  @override
  bool get hasPendingHangups => waiting;

  @override
  Stream<bool> get pendingChanges => _changes.stream;

  @override
  Future<bool> sendWaitingHangups(Duration limit) async {
    waited = limit;
    return !waiting;
  }
}
