import 'dart:async';
import 'dart:io';

import 'package:dbus/dbus.dart';
import 'package:flutter/foundation.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:neopbx/app/providers.dart';
import 'package:neopbx/core/platform/desktop_window.dart';
import 'package:neopbx/core/storage/stores.dart';
import 'package:neopbx/features/calls/call_providers.dart';
import 'package:neopbx/features/calls/call_samples.dart';
import 'package:neopbx/features/calls/call_state.dart';
import 'package:neopbx/features/desktop/call_page.dart';
import 'package:neopbx/features/desktop/desktop_integration.dart';
import 'package:neopbx/features/desktop/desktop_providers.dart';
import 'package:neopbx/features/desktop/keep_awake.dart';
import 'package:neopbx/features/desktop/policy.dart';
import 'package:neopbx/features/desktop/strip/strip_state.dart';

import '../../support/harness.dart';
import '../../support/settings.dart';

class _Calls implements CallStateSource {
  final _changes = StreamController<CallViewState?>.broadcast();

  @override
  CallViewState? current;

  void set(CallViewState? c) {
    current = c;
    _changes.add(c);
  }

  @override
  Stream<CallViewState?> get changes => _changes.stream;

  @override
  CallActions get actions => CallActions.none;

  @override
  bool get microphoneAllowed => true;
}

class _Awake implements KeepAwake {
  final states = <bool>[];

  @override
  Future<void> set({required bool on}) async => states.add(on);
}

void main() {
  test('the address: https with {number} once; http only on this computer', () {
    expect(readCallPage(''), '');
    expect(readCallPage(' https://crm.example.com/search?q={number} '), 'https://crm.example.com/search?q={number}');
    expect(readCallPage('http://localhost:8080/c/{number}'), 'http://localhost:8080/c/{number}');
    expect(readCallPage('http://crm.example.com/{number}'), isNull);
    expect(readCallPage('https://crm.example.com/search'), isNull, reason: 'no {number}');
    expect(readCallPage('https://crm.example.com/{number}/{number}'), isNull);
    expect(readCallPage('https://clara:pw@crm.example.com/{number}'), isNull);
    expect(readCallPage('javascript:alert({number})'), isNull);

    expect(
      callPageUrl('https://crm.example.com/search?q={number}', '+49 30 23125 417'),
      Uri.parse('https://crm.example.com/search?q=%2B49%2030%2023125%20417'),
    );
    expect(callPageUrl('https://crm.example.com/{number}', '@evil.example.com'), isNot(isNull));
    expect(callPageUrl('https://crm.example.com/{number}', '@evil.example.com')!.host, 'crm.example.com');
    expect(callPageUrl('https://{number}.example.com/', 'x.evil.com/'), isNull, reason: 'another site');
    expect(callPageUrl('', '201'), isNull);
  });

  test('the policy file can fix it', () {
    final p = DesktopPolicy.parse('{"call_page": {"url": "https://crm.example.com/{number}", "when": "answered"}}');
    expect(
      p.callPage,
      const CallPageSettings(template: 'https://crm.example.com/{number}', when: CallPageWhen.answered),
    );
    expect(DesktopPolicy.parse('{"call_page": {"url": "http://crm.example.com/{number}"}}').problems, hasLength(1));
  });

  group('opening', () {
    late _Calls calls;
    late List<Uri> opened;
    late ProviderContainer c;

    Future<void> start(CallPageWhen when, {bool saved = false}) async {
      debugDefaultTargetPlatformOverride = TargetPlatform.linux;
      calls = _Calls();
      opened = [];
      final prefs = MemoryPreferencesStore();
      if (saved) await prefs.setString('desktop.call_page', 'https://crm.example.com/search?q={number}');
      c = ProviderContainer(
        overrides: [
          preferencesProvider.overrideWithValue(prefs),
          secretStoreProvider.overrideWithValue(MemorySecretStore()),
          policyReaderProvider.overrideWithValue(() async => PolicyFile.none),
          callStateSourceProvider.overrideWithValue(calls),
          callPageOpenerProvider.overrideWithValue((url) async {
            opened.add(url);
            return true;
          }),
        ],
      );
      if (!saved) {
        await c.read(callPageSettingsProvider.notifier).setTemplate('https://crm.example.com/search?q={number}');
        await c.read(callPageSettingsProvider.notifier).setWhen(when);
      }
      c
        ..listen(callPageProvider, (_, _) {})
        ..listen(currentCallProvider, (_, _) {});
      await Future<void>.delayed(const Duration(milliseconds: 10));
    }

    Future<void> call(CallViewState? s) async {
      calls.set(s);
      await Future<void>.delayed(const Duration(milliseconds: 10));
    }

    tearDown(() {
      c.dispose();
      debugDefaultTargetPlatformOverride = null;
    });

    test('when it rings: once per call, and for a call that waits during another', () async {
      await start(CallPageWhen.ringing);
      await call(CallSamples.incoming);
      await call(CallSamples.incoming);
      await call(CallSamples.active);
      expect(opened.map((u) => u.queryParameters['q']), ['+49 30 23125 417']);

      await call(CallSamples.secondRings);
      expect(opened, hasLength(2));
      await call(null);
      await call(CallSamples.ringingOut);
      expect(opened, hasLength(2), reason: 'not for the person\'s own calls');
    });

    test('for the first call after a start too, with the settings saved before', () async {
      await start(CallPageWhen.ringing, saved: true);
      await call(CallSamples.incoming);
      expect(opened.single.queryParameters['q'], '+49 30 23125 417');
    });

    test('when I answer: on the answer, not while it rings', () async {
      await start(CallPageWhen.answered);
      await call(CallSamples.incoming);
      expect(opened, isEmpty);
      await call(CallSamples.active);
      expect(opened.single.queryParameters['q'], '+49 30 23125 417');
    });
  });

  test('awake while a call rings or runs', () async {
    debugDefaultTargetPlatformOverride = TargetPlatform.linux;
    addTearDown(() => debugDefaultTargetPlatformOverride = null);
    final calls = _Calls();
    final awake = _Awake();
    final c = ProviderContainer(
      overrides: [callStateSourceProvider.overrideWithValue(calls), keepAwakeProvider.overrideWithValue(awake)],
    );
    c
      ..listen(keepAwakeWhileCallingProvider, (_, _) {})
      ..listen(currentCallProvider, (_, _) {});
    await Future<void>.delayed(const Duration(milliseconds: 10));
    calls.set(CallSamples.incoming);
    await Future<void>.delayed(const Duration(milliseconds: 10));
    calls.set(CallSamples.active);
    await Future<void>.delayed(const Duration(milliseconds: 10));
    calls.set(null);
    await Future<void>.delayed(const Duration(milliseconds: 10));
    expect(awake.states, [false, true, false]);
    c.dispose();
  });

  test('Linux without logind: no error, the computer decides', () async {
    final dir = await Directory.systemTemp.createTemp('neopbx-awake');
    final server = DBusServer();
    final address = await server.listenAddress(DBusAddress.unix(path: '${dir.path}/bus'));
    addTearDown(() async {
      await server.close();
      await dir.delete(recursive: true);
    });
    final k = LinuxKeepAwake(client: () => DBusClient(address));
    await k.set(on: true);
    await k.set(on: false);
    await k.close();
  });

  testWidgets('Calls names the page for incoming calls once and saves its address', (tester) async {
    final container = await pumpApp(
      tester,
      size: const Size(416, 900),
      extraPrefs: const {'desktop.dock': 'false'},
      overrides: [
        desktopWindowProvider.overrideWithValue(FixedDesktopWindow()),
        desktopIntegrationProvider.overrideWithValue(
          DesktopIntegration(platform: TargetPlatform.android, environment: const {}),
        ),
        policyReaderProvider.overrideWithValue(() async => PolicyFile.none),
      ],
    );
    container.read(stripProvider.notifier).show(StripSection.settings);
    for (var i = 0; i < 10; i++) {
      await tester.pump(const Duration(milliseconds: 100));
    }
    await openSettingsTopic(tester, 'calls');
    await openSettingsTopic(tester, 'incomingPage');
    const url = 'https://crm.example/{number}';
    await tester.enterText(find.byKey(const ValueKey('desktop-call-page')), url);
    await tester.pumpAndSettle();
    expect(container.read(callPageSettingsProvider).value!.template, url);
    expect(find.text('Page for incoming calls'), findsOneWidget);
  }, variant: const TargetPlatformVariant({TargetPlatform.linux}));
}
