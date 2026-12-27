import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:isolate';

import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:neopbx/app/providers.dart';
import 'package:neopbx/app/router.dart';
import 'package:neopbx/core/api/server_address.dart';
import 'package:neopbx/core/logging/app_log.dart';
import 'package:neopbx/core/platform/desktop_links.dart';
import 'package:neopbx/core/platform/windows_registry.dart';
import 'package:neopbx/core/storage/stores.dart';
import 'package:neopbx/features/desktop/desktop_diagnostics.dart';
import 'package:neopbx/features/desktop/desktop_integration.dart';
import 'package:neopbx/features/desktop/desktop_providers.dart';
import 'package:neopbx/features/desktop/policy.dart';
import 'package:neopbx/features/desktop/shortcuts/global_shortcuts.dart';
import 'package:neopbx/features/desktop/shortcuts/hotkey.dart';
import 'package:neopbx/features/sign_in/sign_in_controller.dart';

import '../../support/fake_registry.dart';
import '../../support/harness.dart';
import '../../support/settings.dart';

void main() {
  group('DesktopPolicy.parse', () {
    test('every key', () {
      final p = DesktopPolicy.parse('''
        {"server": "https://pbx.example.com", "start_at_sign_in": true, "open_phone_links": false,
         "shortcuts": {"show": "Ctrl+Alt+N", "call_selection": "", "answer": "ctrl+shift+e"}}''');
      expect(p.server, 'https://pbx.example.com');
      expect(p.startAtSignIn, isTrue);
      expect(p.openPhoneLinks, isFalse);
      expect(p.shortcuts, {
        ShortcutAction.show: const Hotkey(ctrl: true, alt: true, key: 'N'),
        ShortcutAction.callSelection: null,
        ShortcutAction.answer: const Hotkey(ctrl: true, shift: true, key: 'E'),
      });
      expect(p.problems, isEmpty);
      expect(p.locksSomething, isTrue);
    });

    test('what it does not understand it leaves out and names', () {
      final p = DesktopPolicy.parse('''
        {"server": "http://pbx.example.com", "start_at_sign_in": "yes", "colour": "blue",
         "shortcuts": {"show": "D", "mute": "Ctrl+M"}}''');
      expect(p.server, isNull, reason: 'only https');
      expect(p.startAtSignIn, isNull);
      expect(p.shortcuts, isEmpty);
      expect(
        p.problems,
        unorderedEquals([
          'server_not_https',
          'unknown_key:shortcuts.mute',
          'shortcut_invalid:show',
          'unknown_key:colour',
          'not_true_or_false:start_at_sign_in',
        ]),
        reason: 'codes, not the file\'s text',
      );
      expect(p.locksSomething, isFalse);
      expect(DesktopPolicy.parse('not json').problems.single, 'not_json');
      expect(DesktopPolicy.parse('{"a b\\n\\"c": 1}').problems.single, 'unknown_key:?');
      expect(DesktopPolicy.parse('pbx.example.com').problems, isNotEmpty);
      expect(DesktopPolicy.parse('{"server": "pbx.example.com"}').server, 'pbx.example.com');
    });

    test('the same keys for two actions go to neither', () {
      final p = DesktopPolicy.parse(
        '{"shortcuts": {"answer": "Ctrl+Shift+A", "hang_up": "ctrl+shift+a", "show": "Ctrl+Alt+N"}}',
      );
      expect(p.shortcuts, {
        ShortcutAction.show: const Hotkey(ctrl: true, alt: true, key: 'N'),
        ShortcutAction.answer: null,
        ShortcutAction.hangUp: null,
      }, reason: 'locked to none');
      expect(p.problems, unorderedEquals(['shortcut_twice:answer', 'shortcut_twice:hang_up']));
    });

    test('the file is machine-wide', () {
      expect(policyFilePath(TargetPlatform.linux), '/etc/neopbx/policy.json');
      expect(
        policyFilePath(TargetPlatform.windows, programData: r'D:\ProgramData'),
        r'D:\ProgramData\NeoPBX\policy.json',
      );
      expect(policyFilePath(TargetPlatform.macOS), '/Library/Application Support/NeoPBX/policy.json');
      expect(policyFilePath(TargetPlatform.android), isNull);
    });
  });

  group('applied', () {
    late Directory home;
    late MemoryPreferencesStore prefs;

    setUp(() async {
      debugDefaultTargetPlatformOverride = TargetPlatform.linux;
      home = await Directory.systemTemp.createTemp('neopbx-policy');
      prefs = MemoryPreferencesStore();
    });
    tearDown(() async {
      debugDefaultTargetPlatformOverride = null;
      await home.delete(recursive: true);
    });

    /// The settings once the policy file has been looked at, as the app
    /// shows them then.
    Future<DesktopSettings> settingsOf(ProviderContainer c) async {
      await c.read(desktopPolicyProvider.future);
      return c.read(desktopSettingsProvider.future);
    }

    ProviderContainer start(
      String? policy, {
      String? startServer,
      String? machineServer,
      DesktopIntegration? integration,
      GlobalShortcuts? shortcuts,
    }) {
      final c = ProviderContainer(
        overrides: [
          desktopLinksProvider.overrideWithValue(_Links(const Stream.empty(), server: startServer)),
          machineServerProvider.overrideWith((ref) async => (server: machineServer, refused: false)),
          if (shortcuts != null) globalShortcutsProvider.overrideWithValue(shortcuts),
          preferencesProvider.overrideWithValue(prefs),
          secretStoreProvider.overrideWithValue(MemorySecretStore()),
          policyReaderProvider.overrideWithValue(
            () async => policy == null ? PolicyFile.none : PolicyFile.text(policy),
          ),
          desktopIntegrationProvider.overrideWithValue(
            integration ??
                DesktopIntegration(
                  platform: TargetPlatform.linux,
                  environment: {'HOME': home.path},
                  executable: '/opt/NeoPBX/neopbx',
                  run: (_, _) async => (exitCode: 0, stdout: ''),
                ),
          ),
        ],
      );
      addTearDown(c.dispose);
      return c;
    }

    test('start at sign-in and phone links as fixed; the person cannot change them', () async {
      final c = start('{"start_at_sign_in": true, "open_phone_links": false}');
      final s = await settingsOf(c);
      expect(s.startAtSignIn, isTrue);
      expect(
        File('${home.path}/.config/autostart/org.neopbx.app.desktop').existsSync(),
        isTrue,
        reason: 'the system follows',
      );
      expect(s.openPhoneLinks, isFalse);

      await c.read(desktopSettingsProvider.notifier).setStartAtSignIn(false);
      await c.read(desktopSettingsProvider.notifier).setOpenPhoneLinks(true);
      final after = await settingsOf(c);
      expect(after.startAtSignIn, isTrue);
      expect(after.openPhoneLinks, isFalse);
      expect(File('${home.path}/.config/autostart/org.neopbx.app.desktop').existsSync(), isTrue);
    });

    test('without a file the person decides', () async {
      final c = start(null);
      await c.read(desktopSettingsProvider.notifier).setStartAtSignIn(true);
      expect((await settingsOf(c)).startAtSignIn, isTrue);
      await c.read(desktopSettingsProvider.notifier).setStartAtSignIn(false);
      expect((await settingsOf(c)).startAtSignIn, isFalse);
    });

    test('shortcuts as fixed; keys they take leave the person\'s action', () async {
      final c = start('{"shortcuts": {"answer": "Ctrl+Shift+E", "call_selection": ""}}');
      final keys = await c.read(hotkeySettingsProvider.future);
      expect(keys[ShortcutAction.answer], defaultHotkeys[ShortcutAction.hangUp]);
      expect(keys.containsKey(ShortcutAction.callSelection), isFalse);
      expect(keys.containsKey(ShortcutAction.hangUp), isFalse, reason: 'its keys went to Answer');
      expect(keys[ShortcutAction.show], defaultHotkeys[ShortcutAction.show]);

      final settings = c.read(hotkeySettingsProvider.notifier);
      await settings.set(ShortcutAction.answer, const Hotkey(ctrl: true, alt: true, key: 'A'));
      await settings.set(ShortcutAction.hangUp, defaultHotkeys[ShortcutAction.hangUp]);
      await settings.set(ShortcutAction.show, const Hotkey(ctrl: true, alt: true, key: 'S'));
      final after = await c.read(hotkeySettingsProvider.future);
      expect(after[ShortcutAction.answer], defaultHotkeys[ShortcutAction.hangUp]);
      expect(after.containsKey(ShortcutAction.hangUp), isFalse);
      expect(
        after[ShortcutAction.show],
        const Hotkey(ctrl: true, alt: true, key: 'S'),
        reason: 'not fixed: the person decides',
      );
    });

    test('the preset server: the file\'s, else --server=, and which of them', () async {
      final both = start('{"server": "https://pbx.example.com"}', startServer: 'https://cli.example.com');
      expect(await both.read(presetServerProvider.future), (
        server: 'https://pbx.example.com',
        source: PresetSource.policy,
      ));
      final cli = start(null, startServer: 'https://cli.example.com');
      expect(await cli.read(presetServerProvider.future), (
        server: 'https://cli.example.com',
        source: PresetSource.commandLine,
      ));
      final none = start(null);
      expect(await none.read(presetServerProvider.future), isNull);
    });

    test('Windows: the MSI\'s server is the administrator\'s, after the file\'s and before --server=', () async {
      const msi = 'https://pbx.fernhill.example';
      final fileWins = start('{"server": "https://pbx.example.com"}', machineServer: msi);
      expect(await fileWins.read(presetServerProvider.future), (
        server: 'https://pbx.example.com',
        source: PresetSource.policy,
      ));
      final msiOnly = start(null, machineServer: msi, startServer: 'https://cli.example.com');
      expect(await msiOnly.read(presetServerProvider.future), (server: msi, source: PresetSource.policy));
    });

    test('the MSI\'s server reaches the sign-in preset through the app\'s own lookup, on Windows only', () async {
      final asked = <String>[];
      for (final platform in [TargetPlatform.windows, TargetPlatform.linux, TargetPlatform.macOS]) {
        debugDefaultTargetPlatformOverride = platform;
        addTearDown(() => debugDefaultTargetPlatformOverride = null);
        final c = ProviderContainer(
          overrides: [
            desktopLinksProvider.overrideWithValue(_Links(const Stream.empty())),
            policyReaderProvider.overrideWithValue(() async => PolicyFile.none),
            machineServerRegistryProvider.overrideWithValue(
              _AskedRegistry(() => asked.add(platform.name))
                ..set(RegistryHive.localMachine, machineServerKey, 'Server', 'https://pbx.fernhill.example'),
            ),
            preferencesProvider.overrideWithValue(prefs),
            secretStoreProvider.overrideWithValue(MemorySecretStore()),
          ],
        );
        addTearDown(c.dispose);
        final preset = await c.read(presetServerProvider.future);
        expect(
          preset,
          platform == TargetPlatform.windows
              ? (server: 'https://pbx.fernhill.example', source: PresetSource.policy)
              : null,
          reason: platform.name,
        );
      }
      expect(asked, ['windows'], reason: 'the registry is asked on Windows only');
    });

    test(
      'Windows: the MSI\'s value read from the 64-bit registry, as the sign-in reads an address, and logged',
      () async {
        final logs = await Directory.systemTemp.createTemp('neopbx-preset-log');
        final log = appLog = AppLog(logs.path);
        addTearDown(() async {
          appLog = null;
          await log.close();
          await logs.delete(recursive: true);
        });
        MachineServer read(String? value) {
          final registry = FakeRegistry();
          if (value != null) registry.set(RegistryHive.localMachine, machineServerKey, 'Server', value);
          final got = readMachineServer(registry);
          if (value != null) expect(registry.view64, [machineServerKey], reason: 'the 64-bit view');
          return got;
        }

        expect(read('https://pbx.fernhill.example'), (server: 'https://pbx.fernhill.example', refused: false));
        // What the sign-in refuses is refused here, and said in the diagnostics
        for (final bad in [
          'http://pbx.fernhill.example',
          'https://user:pw@pbx.fernhill.example',
          'https://pbx.fernhill.example/?q=1',
        ]) {
          expect(read(bad), (server: null, refused: true), reason: bad);
        }
        expect(machineServerDiagnosticLine((server: null, refused: true)), 'MSI server: refused, not an https address');
        expect(
          machineServerDiagnosticLine((server: 'https://pbx.fernhill.example', refused: false)),
          'MSI server: set',
        );
        // No value or an empty one: nothing
        expect(read(null), (server: null, refused: false));
        expect(read('   '), (server: null, refused: false));
        // HKLM only: the same value under HKCU, which the account writes itself, is no preset
        final mine = FakeRegistry()
          ..set(RegistryHive.currentUser, machineServerKey, 'Server', 'https://pbx.fernhill.example');
        expect(readMachineServer(mine), (server: null, refused: false));
        // A registry that refuses, a value of another type, or one with a NUL inside: refused and logged
        expect(readMachineServer(FakeRegistry()..failing = true), (server: null, refused: true));
        final typed = FakeRegistry()..set(RegistryHive.localMachine, machineServerKey, 'Server', 1);
        expect(readMachineServer(typed), (server: null, refused: true));
        expect(read('https://pbx.fernhill.example\x00https://elsewhere.example'), (server: null, refused: true));
        // The log says it was taken once and refused six times, with Windows' code where there is one,
        // never the address
        await log.flush(limit: const Duration(minutes: 1));
        final lines = File(log.path).readAsLinesSync();
        final records = [for (final l in lines) jsonDecode(l) as Map<String, Object?>]
            .where((r) => r['event'] == 'preset_server')
            .toList();
        expect([for (final r in records) r['taken']], [true, false, false, false, false, false, false]);
        expect([for (final r in records.skip(4)) r['error']], [5, 1630, registryInvalidData]);
        expect(lines.join('\n'), isNot(contains('elsewhere')));
        expect(records.every((r) => r['from'] == 'msi'), isTrue);
        expect(lines.join('\n'), isNot(contains('fernhill')));
      },
    );

    test(
      'a restore of start at sign-in that fails is tried again; an unknown first state is not taken for off',
      () async {
        final integration = _Integration()..enabled = false;
        final fixed = start('{"start_at_sign_in": true}', integration: integration);
        expect((await settingsOf(fixed)).startAtSignIn, isTrue);
        expect(await prefs.getString(autostartBeforePolicyKey), 'false');
        fixed.dispose();

        // The system will not take it back the first time.
        integration.failSet = true;
        final first = start(null, integration: integration);
        await settingsOf(first);
        expect(integration.enabled, isTrue);
        expect(await prefs.getString(autostartBeforePolicyKey), 'false', reason: 'kept for the next start');
        first.dispose();

        // It says it did, but has not.
        integration
          ..failSet = false
          ..ignoreSet = true;
        final second = start(null, integration: integration);
        await settingsOf(second);
        expect(await prefs.getString(autostartBeforePolicyKey), 'false', reason: 'not back yet');
        second.dispose();

        integration.ignoreSet = false;
        final third = start(null, integration: integration);
        expect((await settingsOf(third)).startAtSignIn, isFalse);
        expect(integration.enabled, isFalse);
        expect(await prefs.getString(autostartBeforePolicyKey), isNull);
        third.dispose();

        // The system could not say what it had: kept as unknown, then left.
        final unknown = _Integration()..failRead = true;
        final u1 = start('{"start_at_sign_in": true}', integration: unknown);
        await settingsOf(u1);
        expect(await prefs.getString(autostartBeforePolicyKey), 'unknown');
        u1.dispose();
        unknown.failRead = false;
        final u2 = start(null, integration: unknown);
        await settingsOf(u2);
        expect(unknown.enabled, isTrue, reason: 'not turned off on a guess');
        expect(await prefs.getString(autostartBeforePolicyKey), isNull);
      },
    );

    test('two managed actions with the same keys get none, and none goes to the system', () async {
      final shortcuts = _Shortcuts();
      final c = start('{"shortcuts": {"answer": "Ctrl+Shift+Q", "hang_up": "Ctrl+Shift+Q"}}', shortcuts: shortcuts);
      c.listen(shortcutsProvider, (_, _) {});
      await c.read(hotkeySettingsProvider.future);
      await Future<void>.delayed(const Duration(milliseconds: 20));
      final registered = shortcuts.registered.last;
      expect(registered.containsKey(ShortcutAction.answer), isFalse, reason: 'not Answer\'s own default either');
      expect(registered.containsKey(ShortcutAction.hangUp), isFalse);
      expect(registered[ShortcutAction.show], defaultHotkeys[ShortcutAction.show]);
    });

    test('keys the person gives one action leave the action a policy covers now, for when it goes', () async {
      await prefs.setString('desktop.shortcut.answer', 'Ctrl+Alt+A');
      final fixed = start('{"shortcuts": {"answer": "Ctrl+Shift+E"}}');
      await fixed.read(hotkeySettingsProvider.future);
      await fixed
          .read(hotkeySettingsProvider.notifier)
          .set(ShortcutAction.show, const Hotkey(ctrl: true, alt: true, key: 'A'));
      fixed.dispose();

      final gone = start(null);
      final keys = await gone.read(hotkeySettingsProvider.future);
      expect(keys[ShortcutAction.show], const Hotkey(ctrl: true, alt: true, key: 'A'));
      expect(keys.containsKey(ShortcutAction.answer), isFalse, reason: 'one shortcut, one action');
    });

    test('with the policy gone, start at sign-in is the person\'s own again', () async {
      final entry = File('${home.path}/.config/autostart/org.neopbx.app.desktop');
      final fixed = start('{"start_at_sign_in": true}');
      expect((await settingsOf(fixed)).startAtSignIn, isTrue);
      expect(entry.existsSync(), isTrue, reason: 'the policy turned it on');
      fixed.dispose();

      final gone = start(null);
      expect((await settingsOf(gone)).startAtSignIn, isFalse, reason: 'it was off before');
      expect(entry.existsSync(), isFalse);
      expect(await prefs.getString(autostartBeforePolicyKey), isNull);

      // On before the policy turned it off: on again after.
      await gone.read(desktopSettingsProvider.notifier).setStartAtSignIn(true);
      gone.dispose();
      final off = start('{"start_at_sign_in": false}');
      expect((await settingsOf(off)).startAtSignIn, isFalse);
      expect(entry.existsSync(), isFalse);
      off.dispose();
      final back = start(null);
      expect((await settingsOf(back)).startAtSignIn, isTrue);
      expect(entry.existsSync(), isTrue);
    });

    test('with the policy gone, phone links and shortcuts are the person\'s own again', () async {
      final fixed = start('{"open_phone_links": false, "shortcuts": {"answer": "Ctrl+Shift+E", "show": ""}}');
      expect((await settingsOf(fixed)).openPhoneLinks, isFalse);
      expect(
        (await fixed.read(hotkeySettingsProvider.future))[ShortcutAction.answer],
        defaultHotkeys[ShortcutAction.hangUp],
      );
      fixed.dispose();

      final gone = start(null);
      expect((await settingsOf(gone)).openPhoneLinks, isTrue);
      expect(await gone.read(hotkeySettingsProvider.future), defaultHotkeys);
    });

    test('the settings do not wait for the policy file; its values apply when it answers', () async {
      final file = Completer<PolicyFile>();
      final c = ProviderContainer(
        overrides: [
          preferencesProvider.overrideWithValue(prefs),
          secretStoreProvider.overrideWithValue(MemorySecretStore()),
          desktopLinksProvider.overrideWithValue(_Links(const Stream.empty())),
          policyReaderProvider.overrideWithValue(() => file.future),
          desktopIntegrationProvider.overrideWithValue(_Integration()),
        ],
      );
      addTearDown(c.dispose);
      c.listen(desktopSettingsProvider, (_, _) {});
      final first = await c.read(desktopSettingsProvider.future).timeout(const Duration(seconds: 2));
      expect(first.startAtSignIn, isFalse, reason: 'there before the file was looked at');
      expect(first.openPhoneLinks, isTrue);
      expect(await prefs.getString(autostartBeforePolicyKey), isNull, reason: 'nothing kept or put back yet');

      file.complete(const PolicyFile.text('{"start_at_sign_in": true, "open_phone_links": false}'));
      await Future<void>.delayed(const Duration(milliseconds: 50));
      final then = await c.read(desktopSettingsProvider.future);
      expect(then.startAtSignIn, isTrue);
      expect(then.openPhoneLinks, isFalse);
    });

    test('macOS: phone links off hands the ones this app has to another program', () async {
      final calls = <MethodCall>[];
      const channel = MethodChannel('org.neopbx.app/desktop_links');
      TestWidgetsFlutterBinding.ensureInitialized();
      TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(channel, (call) async {
        calls.add(call);
        return null;
      });
      addTearDown(
        () => TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(channel, null),
      );
      final mac = DesktopIntegration(
        platform: TargetPlatform.macOS,
        environment: const {},
        executable: '/Applications/NeoPBX.app/Contents/MacOS/NeoPBX',
      );
      await mac.registerLinks(phoneLinks: false);
      await mac.registerLinks(phoneLinks: true);
      expect(calls[0].arguments, {'schemes': appLinkSchemes, 'release': phoneLinkSchemes});
      expect(calls[1].arguments, {
        'schemes': [...appLinkSchemes, ...phoneLinkSchemes],
        'release': const <String>[],
      });
    });
  });

  for (final (name, flag) in [('the administrator\'s file', false), ('a flag of the start', true)]) {
    testWidgets('the sign-in with a preset server from $name: the field, and the line only for the file', (
      tester,
    ) async {
      final flow = _Discovers();
      await pumpApp(
        tester,
        systems: const [],
        size: const Size(416, 760),
        overrides: [
          signInProvider.overrideWith(() => flow),
          policyReaderProvider.overrideWithValue(
            () async => flag ? PolicyFile.none : const PolicyFile.text('{"server": "pbx.fernhill-it.de"}'),
          ),
          if (flag) desktopLinksProvider.overrideWithValue(_Links(const Stream.empty(), server: 'pbx.fernhill-it.de')),
        ],
      );
      await tester.pumpAndSettle();
      expect(flow.asked, ['pbx.fernhill-it.de'], reason: 'checked without asking');
      // The server answered: the password form.
      expect(find.byKey(const ValueKey('password')), findsOneWidget);
      final line = find.text('Your administrator set this server: \u2066pbx.fernhill-it.de\u2069');
      expect(line, flag ? findsNothing : findsOneWidget);
      // The second factor for the same server.
      flow.second();
      await tester.pumpAndSettle();
      expect(find.byKey(const ValueKey('code')), findsOneWidget);
      expect(line, flag ? findsNothing : findsOneWidget);
    }, variant: const TargetPlatformVariant({TargetPlatform.linux}));
  }

  test('the host as the person reads it', () {
    expect(serverHostText('pbx.example.com'), '\u2066pbx.example.com\u2069');
    expect(serverHostText('https://pbx.example.com:443'), '\u2066pbx.example.com\u2069');
    expect(serverHostText('https://pbx.example.com:8443'), '\u2066pbx.example.com:8443\u2069');
    expect(serverHostText('https://[2001:db8::1]:8443'), '\u2066[2001:db8::1]:8443\u2069');
    expect(serverHostText('https://[2001:db8::1]'), '\u20662001:db8::1\u2069');
    expect(serverHostText(null), isNull);
  });

  for (final (code, words) in [
    ('file_owner', 'its owner is not an administrator'),
    ('file_writable', 'other accounts can change the file or its folder'),
    ('file_access_list', 'other accounts can change the file or its folder'),
    ('file_link', 'the file is a link'),
    ('file_too_large', 'the file is too large'),
    ('not_json', 'the file is not valid JSON'),
    ('file_timeout', 'it could not be checked'),
    ('file_unchecked', 'the file could not be checked on this computer'),
  ]) {
    testWidgets('Settings say a policy file is not used, and why: $code', (tester) async {
      final container = await pumpApp(
        tester,
        overrides: [
          policyReaderProvider.overrideWithValue(
            () async => code == 'not_json' ? const PolicyFile.text('{') : PolicyFile.refused(code),
          ),
        ],
      );
      container.read(routerProvider).go('/settings');
      await tester.pumpAndSettle();
      await openSettingsTopic(tester, 'computer');
      await tester.scrollUntilVisible(find.byKey(const ValueKey('desktop-policy-refused')), 300);
      const untrusted = {'file_owner', 'file_writable', 'file_access_list', 'file_link'};
      expect(
        find.text(
          untrusted.contains(code)
              ? 'A policy file was found but is not used: $words.'
              : "The policy on this computer can't be read: $words. "
                    'The fax printer and the start at sign-in stay off until it can.',
        ),
        findsOneWidget,
      );
    }, variant: TargetPlatformVariant.only(TargetPlatform.linux));
  }

  group('a policy that cannot be read never gives more than the administrator allowed', () {
    late PreferencesStore prefs;
    late PolicyFile file;
    setUp(() {
      prefs = MemoryPreferencesStore();
      debugDefaultTargetPlatformOverride = TargetPlatform.windows;
    });
    tearDown(() => debugDefaultTargetPlatformOverride = null);

    ProviderContainer app() {
      final c = ProviderContainer(
        overrides: [
          preferencesProvider.overrideWithValue(prefs),
          policyReaderProvider.overrideWithValue(() async => file),
          policyRetryProvider.overrideWithValue(const Duration(milliseconds: 10)),
        ],
      );
      addTearDown(c.dispose);
      return c;
    }

    test('update_install: only the two words, anything else waits for Quit', () {
      expect(DesktopPolicy.parse('{"update_install": "automatic"}').updatesInstall, isTrue);
      expect(DesktopPolicy.parse('{"update_install": "on_quit"}').updatesInstall, isFalse);
      expect(DesktopPolicy.parse('{}').updatesInstall, isNull);
      for (final other in ['"onquit"', 'true', '1']) {
        final policy = DesktopPolicy.parse('{"update_install": $other}');
        expect(policy.updatesInstall, isFalse, reason: other);
        expect(policy.problems, ['update_install_invalid']);
      }
    });

    for (final broken in [
      const PolicyFile.refused('file_timeout'),
      const PolicyFile.refused('file_unchecked'),
      const PolicyFile.refused('file_unreadable'),
      const PolicyFile.refused('file_too_large'),
      const PolicyFile.text('{"updates": fal'),
    ]) {
      test(
        '${broken.problem ?? 'not JSON'}: the fax printer and the start at sign-in stay off, updates go on',
        () async {
          file = broken;
          final policy = await app().read(desktopPolicyProvider.future);
          expect((policy.faxPrinter, policy.startAtSignIn, policy.updates), (false, false, null));
          expect(policy.updatesInstall, isFalse, reason: 'updates wait for Quit');
          expect(policy.unread, UnreadPolicy.closed);
        },
      );
    }

    test('the policy read last applies meanwhile, and the file once it can be read', () async {
      file = const PolicyFile.text('{"updates": false, "fax_printer": true}');
      await app().read(desktopPolicyProvider.future);

      file = const PolicyFile.refused('file_timeout');
      final c = app();
      c.listen(desktopPolicyProvider, (_, _) {});
      final meanwhile = await c.read(desktopPolicyProvider.future);
      expect((meanwhile.updates, meanwhile.faxPrinter, meanwhile.startAtSignIn), (false, true, null));
      expect(meanwhile.unread, UnreadPolicy.lastKnown);

      file = const PolicyFile.text('{"updates": true}');
      await Future<void>.delayed(const Duration(milliseconds: 60));
      final now = await c.read(desktopPolicyProvider.future);
      expect((now.updates, now.faxPrinter, now.unread), (true, null, null));
    });

    test('a kept text that is no policy any more counts as none', () async {
      await prefs.setString(lastPolicyKey, '{"updates": fal');
      file = const PolicyFile.refused('file_timeout');
      final policy = await app().read(desktopPolicyProvider.future);
      expect((policy.unread, policy.faxPrinter), (UnreadPolicy.closed, false));
    });

    test('a slow answer holds nothing up: the stand-in applies, then the file', () async {
      final slow = Completer<PolicyFile>();
      final c = ProviderContainer(
        overrides: [
          preferencesProvider.overrideWithValue(prefs),
          policyReaderProvider.overrideWithValue(() => slow.future),
          policyPatienceProvider.overrideWithValue(const Duration(milliseconds: 10)),
        ],
      );
      addTearDown(c.dispose);
      c.listen(desktopPolicyProvider, (_, _) {});
      expect((await c.read(desktopPolicyProvider.future)).unread, UnreadPolicy.closed);
      slow.complete(const PolicyFile.text('{"fax_printer": true}'));
      await pumpEventQueue();
      final now = await c.read(desktopPolicyProvider.future);
      expect((now.unread, now.faxPrinter), (null, true));
    });

    test('a policy the administrator took away is not kept', () async {
      file = const PolicyFile.text('{"updates": false}');
      await app().read(desktopPolicyProvider.future);
      file = PolicyFile.none;
      expect((await app().read(desktopPolicyProvider.future)).updates, isNull);
      file = const PolicyFile.refused('file_timeout');
      expect((await app().read(desktopPolicyProvider.future)).unread, UnreadPolicy.closed);
    });

    test("somebody else's file forbids nothing: anybody may put one there", () async {
      file = const PolicyFile.refused('file_owner');
      final policy = await app().read(desktopPolicyProvider.future);
      expect((policy.faxPrinter, policy.startAtSignIn, policy.updates, policy.unread), (null, null, null, null));
    });
  });

  testWidgets('Settings say nothing of a policy file when there is none', (tester) async {
    final container = await pumpApp(
      tester,
      overrides: [policyReaderProvider.overrideWithValue(() async => PolicyFile.none)],
    );
    container.read(routerProvider).go('/settings');
    await tester.pumpAndSettle();
    await openSettingsTopic(tester, 'computer');
    expect(find.byKey(const ValueKey('desktop-policy-refused')), findsNothing);
    expect(find.textContaining('policy file'), findsNothing);
  }, variant: TargetPlatformVariant.only(TargetPlatform.linux));

  test('macOS access lists: deny entries and no list are fine, a grant to change is not', () {
    expect(macAccessListProblem(const []), isNull);
    expect(macAccessListProblem(const [' 0: group:everyone deny delete']), isNull);
    expect(macAccessListProblem(const [' 0: group:admin allow write,delete,chown']), isNull);
    expect(macAccessListProblem(const [' 0: user:root allow writesecurity']), isNull);
    expect(macAccessListProblem(const [' 0: user:clara allow read,readattr']), isNull);
    for (final grant in ['write', 'append', 'delete', 'delete_child', 'chown', 'writesecurity']) {
      expect(macAccessListProblem([' 0: user:clara allow read,$grant']), 'file_access_list', reason: grant);
    }
    expect(macAccessListProblem(const [' 1: group:staff inherited allow add_file,delete_child']), 'file_access_list');
    expect(macAccessListProblem(const ['something else']), 'file_access_list', reason: 'what it cannot read');
    // A folder's add_file and add_subdirectory only add entries.
    expect(macAccessListProblem(const [' 0: group:staff allow list,add_file,search,add_subdirectory']), isNull);
    // Names with a space.
    expect(macAccessListProblem(const [' 0: group:Domain Users allow list,search,readattr']), isNull);
    expect(
      macAccessListProblem(const [' 0: group:Domain Users inherited allow add_file,delete_child']),
      'file_access_list',
    );
    expect(macAccessListProblem(const [' 0: user:Clara Fernhill allow write']), 'file_access_list');
    expect(macAccessListProblem(const [' 0: group:Domain Users deny write,delete']), isNull, reason: 'a deny entry');
    expect(macAccessListProblem(const [' 0: group:wheel allow write,delete_child']), isNull, reason: 'root\'s group');
  });

  testWidgets('Settings say the administrator set the server', (tester) async {
    final container = await pumpApp(
      tester,
      overrides: [
        policyReaderProvider.overrideWithValue(
          () async => const PolicyFile.text('{"server": "https://pbx.fernhill-it.de:8443"}'),
        ),
      ],
    );
    container.read(routerProvider).go('/settings');
    await tester.pumpAndSettle();
    await openSettingsTopic(tester, 'computer');
    await tester.scrollUntilVisible(find.byKey(const ValueKey('desktop-preset-server')), 300);
    expect(find.text('Your administrator set this server: \u2066pbx.fernhill-it.de:8443\u2069'), findsOneWidget);
  }, variant: TargetPlatformVariant.only(TargetPlatform.linux));

  for (final (name, policy, sheet) in [
    ('a phone link with phone links off is not taken', '{"open_phone_links": false}', false),
    ('a phone link with phone links on is asked about', '{}', true),
  ]) {
    testWidgets(name, (tester) async {
      final links = StreamController<String>.broadcast();
      addTearDown(links.close);
      await pumpApp(
        tester,
        overrides: [
          policyReaderProvider.overrideWithValue(() async => PolicyFile.text(policy)),
          desktopLinksProvider.overrideWithValue(_Links(links.stream)),
        ],
      );
      await tester.pumpAndSettle();
      links.add('tel:+493023125417');
      await tester.pumpAndSettle();
      expect(find.byKey(const ValueKey('phone-link-sheet')), sheet ? findsOneWidget : findsNothing);
    }, variant: TargetPlatformVariant.only(TargetPlatform.linux));
  }

  group('the file is read only when an administrator put it there and nobody else can change it', () {
    late Directory dir;
    late int uid;

    setUp(() async {
      dir = await Directory.systemTemp.createTemp('neopbx-policy-file');
      await Process.run('chmod', ['755', dir.path]);
      uid = int.parse('${(await Process.run('id', ['-u'])).stdout}'.trim());
    });
    tearDown(() async {
      await Process.run('chmod', ['-R', 'u+rwx', dir.path]);
      await dir.delete(recursive: true);
    });

    /// `etc/neopbx/policy.json` under the temp folder, folders 755 and the
    /// file 644, as root would leave them.
    Future<String> place(String text, {String fileMode = '644', String folderMode = '755'}) async {
      final folder = Directory('${dir.path}/etc/neopbx')..createSync(recursive: true);
      final file = File('${folder.path}/policy.json')..writeAsStringSync(text);
      await Process.run('chmod', [folderMode, '${dir.path}/etc', folder.path]);
      await Process.run('chmod', [fileMode, file.path]);
      return file.path;
    }

    Future<PolicyFile> read(String path, {int? owner, Future<void> Function()? afterCheck}) => readPolicyFile(
      path,
      platform: TargetPlatform.linux,
      trustedFrom: dir.path,
      trustedUid: owner ?? uid,
      afterCheck: afterCheck,
    );

    test('a file and folders only their owner may write are read', () async {
      final path = await place('{"server": "pbx.example.com"}');
      expect((await read(path)).text, '{"server": "pbx.example.com"}');
      expect(await read('${dir.path}/etc/neopbx/none.json'), same(PolicyFile.none));
    });

    test('another owner, a file or folder the group or others may write: not read', () async {
      final path = await place('{}');
      expect((await read(path, owner: uid + 1)).problem, 'file_owner');
      await place('{}', fileMode: '664');
      expect((await read(path)).problem, 'file_writable');
      await place('{}', fileMode: '646');
      expect((await read(path)).problem, 'file_writable');
      await place('{}', folderMode: '775');
      expect((await read(path)).problem, 'file_writable', reason: 'a folder above it');
    });

    test('a link to a file, or a folder that is a link: not read', () async {
      final real = await place('{"server": "pbx.example.com"}');
      final linked = '${dir.path}/etc/neopbx/linked.json';
      Link(linked).createSync(real);
      expect((await read(linked)).problem, 'file_link');
      Directory('${dir.path}/other').createSync();
      await Process.run('chmod', ['755', '${dir.path}/other']);
      Link('${dir.path}/other/neopbx').createSync('${dir.path}/etc/neopbx');
      expect((await read('${dir.path}/other/neopbx/policy.json')).problem, 'file_link');
    });

    test('a file swapped after the check is not read', () async {
      final path = await place('{"server": "pbx.example.com"}');
      final other = File('${dir.path}/etc/neopbx/other.json')..writeAsStringSync('{"server": "other.example.com"}');
      await Process.run('chmod', ['644', other.path]);
      final r = await read(path, afterCheck: () async => other.renameSync(path));
      expect(r.problem, 'file_changed');
      expect(r.text, isNull);
    });

    test('a file too large is not read', () async {
      final path = await place('{"x": "${'a' * maxPolicyBytes}"}');
      expect((await read(path)).problem, 'file_too_large');
    });

    test('a file that grows after its size was checked is not read', () async {
      final path = await place('{"server": "pbx.example.com"}');
      final r = await read(
        path,
        afterCheck: () async => File(path).writeAsStringSync('x' * (maxPolicyBytes + 10), mode: FileMode.append),
      );
      expect(r.problem, 'file_too_large');
    });

    test('a lookup that does not end in time is ended: not read', () async {
      final path = await place('{}');
      final watch = Stopwatch()..start();
      final r = await readPolicyFile(
        path,
        platform: TargetPlatform.linux,
        trustedFrom: dir.path,
        trustedUid: uid,
        deadline: const Duration(milliseconds: 300),
        stall: const Duration(seconds: 20),
      );
      expect(r.problem, 'file_timeout');
      expect(watch.elapsed, lessThan(const Duration(seconds: 2)));
    });

    test('the worker of a lookup past its deadline is ended, not left running', () async {
      final path = await place('{}');
      final exited = ReceivePort();
      addTearDown(exited.close);
      final r = await readPolicyFile(
        path,
        platform: TargetPlatform.linux,
        trustedFrom: dir.path,
        trustedUid: uid,
        deadline: const Duration(milliseconds: 300),
        stall: const Duration(seconds: 20),
        onWorker: (worker) => worker.addOnExitListener(exited.sendPort),
      );
      expect(r.problem, 'file_timeout');
      await exited.first.timeout(const Duration(seconds: 2));
    });

    test('the worker takes the file apart as JSON too', () async {
      final path = await place('{"server": "pbx.example.com", "shortcuts": {"show": "Ctrl+Shift+Space"}}');
      final r = await readPolicyFile(path, platform: TargetPlatform.linux, trustedFrom: dir.path, trustedUid: uid);
      expect(r.json, {
        'server': 'pbx.example.com',
        'shortcuts': {'show': 'Ctrl+Shift+Space'},
      });
      expect(DesktopPolicy.parse(r.text!, json: r.json).server, 'pbx.example.com');

      final broken = await place('{"server": ');
      final b = await readPolicyFile(broken, platform: TargetPlatform.linux, trustedFrom: dir.path, trustedUid: uid);
      expect(b.json, same(PolicyFile.notJson));
      expect(DesktopPolicy.parse(b.text!, json: b.json).problems, ['not_json']);
    });

    test('a folder that cannot be looked into is not taken for no file', () async {
      final path = await place('{}');
      expect(
        await readPolicyFile(
          '${dir.path}/etc/neopbx/none.json',
          platform: TargetPlatform.linux,
          trustedFrom: dir.path,
          trustedUid: uid,
        ),
        same(PolicyFile.none),
      );
      await Process.run('chmod', ['000', '${dir.path}/etc/neopbx']);
      final r = await readPolicyFile(path, platform: TargetPlatform.linux, trustedFrom: dir.path, trustedUid: uid);
      expect(r.problem, 'file_unreadable');
    });

    test('a German or Japanese locale does not change the check', () async {
      final path = await place('{"server": "pbx.example.com"}');
      for (final locale in ['de_DE.UTF-8', 'ja_JP.UTF-8']) {
        final r = await readPolicyFile(
          path,
          platform: TargetPlatform.linux,
          trustedFrom: dir.path,
          trustedUid: uid,
          environment: {'LANG': locale, 'LC_ALL': locale, 'LANGUAGE': locale.split('_').first},
        );
        expect(r.text, '{"server": "pbx.example.com"}', reason: locale);
      }
    });

    test('the app reads the file through the check: one the group may write sets nothing', () async {
      final path = await place('{"start_at_sign_in": true, "server": "pbx.example.com"}', fileMode: '664');
      debugDefaultTargetPlatformOverride = TargetPlatform.linux;
      addTearDown(() => debugDefaultTargetPlatformOverride = null);
      ProviderContainer at() {
        final c = ProviderContainer(
          overrides: [
            preferencesProvider.overrideWithValue(MemoryPreferencesStore()),
            policyLocationProvider.overrideWithValue((path: path, trustedFrom: dir.path, trustedUid: uid)),
          ],
        );
        addTearDown(c.dispose);
        return c;
      }

      final refused = await at().read(desktopPolicyProvider.future);
      expect(refused.server, isNull);
      expect(refused.startAtSignIn, isNull);
      expect(refused.problems, ['file_writable']);

      await Process.run('chmod', ['644', path]);
      final read = await at().read(desktopPolicyProvider.future);
      expect(read.server, 'pbx.example.com');
      expect(read.startAtSignIn, isTrue);
    });

    test('Windows: no file, no helper; what the check answers; a helper that cannot run is said so', () async {
      final started = <String>[];
      PolicyRunner answering(String out, {int code = 0}) => (exe, _) async {
        started.add(exe);
        return (exitCode: code, stdout: out, stderr: '');
      };
      final missing = '${dir.path}/none.json';
      expect(
        await readPolicyFile(missing, platform: TargetPlatform.windows, run: answering('NONE')),
        same(PolicyFile.none),
      );
      expect(started, isEmpty, reason: 'without a file the helper is not started');

      final there = File('${dir.path}/policy.json')..writeAsStringSync('{}');
      Future<PolicyFile> win(PolicyRunner run) => readPolicyFile(
        there.path,
        platform: TargetPlatform.windows,
        run: run,
        helper: r'C:\Program Files\NeoPBX\neopbx-fax-printer.exe',
      );
      final ok = base64.encode(utf8.encode('{"server":"pbx.example.com"}'));
      expect((await win(answering('OK $ok\r\n'))).text, '{"server":"pbx.example.com"}');
      expect(started.single, r'C:\Program Files\NeoPBX\neopbx-fax-printer.exe');
      expect((await win(answering('REFUSED file_writable\r\n'))).problem, 'file_writable');
      expect((await win(answering('REFUSED <script>\r\n'))).problem, 'file_unreadable');
      final huge = base64.encode(List.filled(maxPolicyBytes + 1, 32));
      expect((await win(answering('OK $huge'))).problem, 'file_too_large');
      // The helper fails, or something keeps it from starting.
      expect((await win(answering('', code: 2))).problem, 'file_unchecked');
      expect(
        (await win((_, _) async => throw const ProcessException('neopbx-fax-printer.exe', []))).problem,
        'file_unchecked',
      );
    });
  }, skip: Platform.isWindows);
}

class _Links implements DesktopLinks {
  _Links(this.links, {this.server});

  final String? server;

  @override
  final Stream<String> links;

  @override
  Future<List<String>> takeInitialLinks() async => const [];

  @override
  Future<bool> startedHidden() async => false;

  @override
  Future<String?> startServer() async => server;
}

/// The system's start at sign-in, as a fake that can fail or not follow.
class _Integration implements DesktopIntegration {
  bool enabled = false;
  bool failSet = false;
  bool ignoreSet = false;
  bool failRead = false;

  @override
  Future<bool> autostartEnabled() async {
    if (failRead) throw const FileSystemException('no answer');
    return enabled;
  }

  @override
  Future<void> setAutostart(bool on) async {
    if (failSet) throw const FileSystemException('refused');
    if (!ignoreSet) enabled = on;
  }

  @override
  dynamic noSuchMethod(Invocation invocation) => super.noSuchMethod(invocation);
}

/// Shortcuts that record what goes to the system.
class _Shortcuts implements GlobalShortcuts {
  final registered = <Map<ShortcutAction, Hotkey>>[];

  @override
  Future<bool> supported() async => true;

  @override
  Future<Set<ShortcutAction>> register(Map<ShortcutAction, Hotkey> keys) async {
    registered.add(keys);
    return const {};
  }

  @override
  Stream<ShortcutAction> get pressed => const Stream.empty();

  @override
  Future<String?> selection() async => null;
}

/// A sign-in whose server answers: the password form, then the second
/// factor.
class _Discovers extends SignInFlow {
  final asked = <String>[];

  @override
  SignInState build() => const SignInState();

  @override
  Future<void> checkAddress(String text) async {
    asked.add(text);
    state = SignInState(step: SignInStep.password, address: ServerAddress.parse(text).$1);
  }

  void second() => state = SignInState(step: SignInStep.secondFactor, address: state.address);
}

/// A registry in memory that says when it is asked.
class _AskedRegistry extends FakeRegistry {
  _AskedRegistry(this.asked);

  final void Function() asked;

  @override
  String? readString(RegistryHive hive, String key, String? name, {bool view64 = false}) {
    asked();
    return super.readString(hive, key, name, view64: view64);
  }
}
