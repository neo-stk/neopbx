import 'dart:io';
import 'dart:ui' as ui;

import 'package:dbus/dbus.dart';
import 'package:flutter/foundation.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/features/desktop/badge.dart';
import 'package:neopbx/features/desktop/tray/tray_model.dart';
import 'package:neopbx/features/desktop/tray/tray_providers.dart';

class _Badge implements AppBadge {
  final counts = <int>[];

  @override
  Future<void> set(int count, {String description = ''}) async => counts.add(count);
}

class _View extends Notifier<TrayView> {
  @override
  TrayView build() => _view(2);

  void show(TrayView v) => state = v;
}

TrayView _view(int count, {TrayLook look = TrayLook.ready}) =>
    TrayView(look: look, count: count, tooltip: 'NeoPBX ($count)', menu: const []);

void main() {
  test('the label: up to 99, then 99+; nothing for none', () {
    expect(badgeLabel(0), '');
    expect(badgeLabel(7), '7');
    expect(badgeLabel(120), '99+');
  });

  test('Linux: the launcher entry hears the count', () async {
    final dir = await Directory.systemTemp.createTemp('neopbx-badge');
    final server = DBusServer();
    final address = await server.listenAddress(DBusAddress.unix(path: '${dir.path}/bus'));
    final dock = DBusClient(address);
    addTearDown(() async {
      await dock.close();
      await server.close();
      await dir.delete(recursive: true);
    });
    final updates = DBusSignalStream(dock, interface: 'com.canonical.Unity.LauncherEntry', name: 'Update');
    final first = updates.first;
    await Future<void>.delayed(const Duration(milliseconds: 50));

    final badge = LinuxAppBadge(client: () => DBusClient(address));
    await badge.set(3);
    final signal = await first.timeout(const Duration(seconds: 2));
    expect(signal.values[0], const DBusString('application://org.neopbx.app.desktop'));
    final props = signal.values[1].asStringVariantDict();
    expect(props['count'], const DBusInt64(3));
    expect(props['count-visible'], const DBusBoolean(true));
    await badge.close();
  });

  testWidgets('Windows: a red disc with the count', (tester) async {
    await tester.runAsync(() async {
      final png = await renderBadge(4);
      final codec = await ui.instantiateImageCodec(png);
      final image = (await codec.getNextFrame()).image;
      final rgba = (await image.toByteData(format: ui.ImageByteFormat.rawStraightRgba))!;
      // Near the edge, inside the disc: the red.
      final i = (16 * 32 + 3) * 4;
      expect([rgba.getUint8(i), rgba.getUint8(i + 1), rgba.getUint8(i + 2)], [0xC0, 0x27, 0x2D]);
      image.dispose();
    });
  });

  test('the badge follows the count, not the rest of the tray', () async {
    debugDefaultTargetPlatformOverride = TargetPlatform.linux;
    addTearDown(() => debugDefaultTargetPlatformOverride = null);
    final badge = _Badge();
    final view = NotifierProvider<_View, TrayView>(_View.new);
    final c = ProviderContainer(
      overrides: [appBadgeProvider.overrideWithValue(badge), trayViewProvider.overrideWith((ref) => ref.watch(view))],
    );
    addTearDown(c.dispose);
    c.listen(badgeProvider, (_, _) {});
    expect(badge.counts, [2]);
    c.read(view.notifier).show(_view(2, look: TrayLook.ringing));
    await Future<void>.delayed(Duration.zero);
    c.read(view.notifier).show(_view(0));
    await Future<void>.delayed(Duration.zero);
    expect(badge.counts, [2, 0]);
  });
}
