import 'dart:io';
import 'dart:typed_data';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:neopbx/design/design.dart';
import 'package:neopbx/features/desktop/updates/desktop_updater.dart';
import 'package:neopbx/features/updates/app_updates.dart';
import 'package:neopbx/features/updates/update_widgets.dart';
import 'package:neopbx/l10n/l10n.dart';

class _Updates extends AppUpdates {
  _Updates(this.first);

  final AppUpdatesState? first;
  final asked = <String>[];

  @override
  AppUpdatesState? build() => first;
  void put(AppUpdatesState? next) => state = next;
  @override
  Future<void> install() async => asked.add('install');
  @override
  Future<void> check({bool asked = false}) async => this.asked.add('check');
}

final _ready = (
  update: AvailableUpdate(
    version: const AppVersion(1, 3, 1),
    package: const UpdatePackage(name: 'x.apk', os: 'android', arch: 'arm64', size: 1, sha256: ''),
    url: Uri.parse('https://github.com/x'),
    notes: '',
    manifest: Uint8List(0),
    signature: Uint8List(0),
  ),
  file: File('x.apk'),
);

void main() {
  Future<void> show(WidgetTester tester, _Updates updates) => tester.pumpWidget(
    ProviderScope(
      overrides: [appUpdatesProvider.overrideWith(() => updates)],
      child: MaterialApp(
        theme: neoTheme(neoLight),
        localizationsDelegates: AppLocalizations.localizationsDelegates,
        supportedLocales: AppLocalizations.supportedLocales,
        home: const Scaffold(body: Column(children: [UpdateReadyRow(), UpdatesSection()])),
      ),
    ),
  );

  testWidgets('one notice when a version is ready, and its button installs it', (tester) async {
    final updates = _Updates(AppUpdatesState(ready: _ready));
    await show(tester, updates);
    expect(find.text('Version 1.3.1 is ready.'), findsOneWidget);
    await tester.tap(find.text('Update'));
    expect(updates.asked, ['install']);
    updates.put(AppUpdatesState(ready: _ready, failed: 'developer_verification'));
    await tester.pump();
    expect(find.textContaining('Google does not know its developer yet'), findsNWidgets(2));
    updates.put(const AppUpdatesState());
    await tester.pump();
    expect(find.byKey(const ValueKey('update-ready')), findsNothing);
  });

  testWidgets('Settings says when the new version has no package for this device', (tester) async {
    await show(tester, _Updates(const AppUpdatesState(problem: UpdateProblem.noPackage)));
    expect(find.textContaining('The new version has no package for this device.'), findsOneWidget);
    expect(find.textContaining('could not look'), findsNothing);
  });

  testWidgets('Settings says who updates an app that does not do it itself, and shows nothing in a build for a store', (
    tester,
  ) async {
    final updates = _Updates(const AppUpdatesState(off: UpdatesOff.otherApp));
    await show(tester, updates);
    expect(find.text('The app that installed NeoPBX also updates it.'), findsOneWidget);
    expect(find.byKey(const ValueKey('update-look')), findsNothing);
    updates.put(null);
    await tester.pump();
    expect(find.text('Updates'), findsNothing);
  });
}
