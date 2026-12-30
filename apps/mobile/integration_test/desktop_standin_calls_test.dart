// The desktop app's calls on runners without Docker for the test stack's
// Asterisk, Windows and macOS (tool/ci_desktop_standin_calls.sh). The phone
// system is a stand-in: the calling harness hands the messages on between the
// app and the farm's phones (packages/call_engine/tool/asterisk_test,
// standin.go), and the fake NeoPBX (tool/fake_server.dart) signs the app in.
//
// Heard at a virtual microphone and speaker, by frequency:
//   - Outgoing call to 201: ring-back while it rings, two-way sound, hold and
//     resume, keys from the keypad, transfer to 203
//   - Incoming call from 201: rings, is answered, two-way sound, hung up here
//   - 112, which is one of the farm's phones: two-way sound
//
// What a phone system decides (emergency routes, the journal) is checked on
// Linux against the real one (desktop_calling_test.dart).
import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:call_engine/call_engine.dart' as ce;
import 'package:flutter/widgets.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:integration_test/integration_test.dart';
import 'package:neopbx/app/app.dart';
import 'package:neopbx/app/providers.dart';
import 'package:neopbx/core/storage/stores.dart';
import 'package:neopbx/design/design.dart';
import 'package:neopbx/features/calls/call_providers.dart';
import 'package:neopbx/features/calls/call_screens.dart';
import 'package:neopbx/features/calls/call_sheets.dart';
import 'package:neopbx/features/calls/call_state.dart';

const _serverUrl = String.fromEnvironment('NEOPBX_TEST_URL');
const _password = String.fromEnvironment('NEOPBX_TEST_PASSWORD');
const _controlUrl = String.fromEnvironment('NEOPBX_CONTROL_URL');

void main() {
  IntegrationTestWidgetsFlutterBinding.ensureInitialized();

  testWidgets('desktop: calls through a stand-in phone system, heard in both directions', (tester) async {
    expect(_serverUrl, isNotEmpty, reason: 'NEOPBX_TEST_URL is required');
    expect(_controlUrl, isNotEmpty, reason: 'NEOPBX_CONTROL_URL is required');
    final http = HttpClient();
    addTearDown(() => http.close(force: true));

    Future<void> until(bool Function() there, String label, {int seconds = 30}) async {
      final end = DateTime.now().add(Duration(seconds: seconds));
      while (!there()) {
        if (DateTime.now().isAfter(end)) fail('Timed out after ${seconds}s waiting for $label');
        await tester.pump(const Duration(milliseconds: 200));
      }
    }

    Future<void> see(Finder finder) => until(() => finder.hitTestable().evaluate().isNotEmpty, '$finder');

    Future<void> tap(Finder finder) async {
      await see(finder);
      await tester.tap(finder.hitTestable().first);
      await tester.pump(const Duration(milliseconds: 300));
    }

    Future<void> request(String path, Map<String, Object?> body) async {
      final req = await http.postUrl(Uri.parse(_controlUrl).resolve(path));
      req.headers.contentType = ContentType.json;
      req.write(jsonEncode(body));
      final res = await req.close();
      final text = await utf8.decodeStream(res);
      if (res.statusCode != 200) throw StateError('$path: $text');
    }

    // The app draws on while the harness listens
    Future<void> step(String path, [Map<String, Object?> body = const {}, Future<void> Function()? meanwhile]) async {
      Object? error;
      var done = false;
      unawaited(
        request(path, body).catchError((Object e) => error = e, test: (_) => true).whenComplete(() => done = true),
      );
      await meanwhile?.call();
      while (!done) {
        await tester.pump(const Duration(milliseconds: 100));
      }
      if (error != null) fail('$error');
      debugPrint('desktop stand-in calls: ok $path');
    }

    await tester.pumpWidget(
      ProviderScope(
        retry: (_, _) => null,
        overrides: [
          // Signed out at its start, whoever used the app on this computer before
          // (the system's own stores: desktop_smoke_test.dart)
          secretStoreProvider.overrideWithValue(MemorySecretStore()),
          preferencesProvider.overrideWithValue(MemoryPreferencesStore()),
        ],
        child: const NeoPbxApp(),
      ),
    );
    addTearDown(() async {
      await tester.pumpWidget(const SizedBox.shrink());
      await tester.pump(const Duration(seconds: 1));
    });

    await see(find.byKey(const ValueKey('address')));
    await tester.enterText(find.byKey(const ValueKey('address')), _serverUrl);
    await tester.pump(const Duration(milliseconds: 200));
    await tap(find.text('Continue'));
    await see(find.byKey(const ValueKey('password')));
    await tester.enterText(find.byKey(const ValueKey('username')), 'e2e_owner');
    await tester.enterText(find.byKey(const ValueKey('password')), _password);
    await tester.pump(const Duration(milliseconds: 200));
    await tap(find.text('Sign in'));
    await see(find.text('Skip'));
    for (var i = 0; i < 20 && find.text('Skip').evaluate().isNotEmpty; i++) {
      await tester.tap(find.text('Skip'), warnIfMissed: false);
      await tester.pump(const Duration(milliseconds: 500));
    }
    await see(find.byKey(const ValueKey('strip')));

    final container = ProviderScope.containerOf(tester.element(find.byKey(const ValueKey('strip'))));
    final calls = container.read(mobileCallServiceProvider);
    final system = container.read(activeSystemProvider)!.id;
    await until(() => calls.registrationStateOf(system) == ce.RegistrationState.registered, 'the registration');
    await step('/verify/registered');

    Future<void> dial(String number) async {
      await tap(find.byKey(const ValueKey('strip-call')));
      await see(find.byKey(const ValueKey('strip-field')));
      await tester.enterText(find.byKey(const ValueKey('strip-field')), number);
      await tester.pump(const Duration(milliseconds: 300));
      await tester.testTextInput.receiveAction(TextInputAction.go);
    }

    Future<void> phase(CallPhase phase) => until(() => calls.current?.phase == phase, 'the call to be ${phase.name}');
    Future<void> over() => until(() => calls.current == null, 'the end of the call');

    // Outgoing
    await step('/step/ring-answer-b', const {}, () => dial('201'));
    await phase(CallPhase.active);
    await see(find.byType(ActiveCallScreen));
    await step('/step/verify-two-way');
    await tap(find.text('Hold'));
    await phase(CallPhase.held);
    await step('/step/verify-on-hold');
    await tap(find.text('Resume'));
    await phase(CallPhase.active);
    await step('/step/verify-two-way');
    await tap(find.text('Keypad'));
    final keypad = find.byType(KeypadSheet);
    await see(keypad);
    await tester.pump(const Duration(milliseconds: 400));
    await step('/step/verify-dtmf', const {'keys': '159#'}, () async {
      for (final key in const ['1', '5', '9', 'Hash']) {
        await tap(find.descendant(of: keypad, matching: find.bySemanticsLabel(key)));
      }
    });
    await tap(find.descendant(of: keypad, matching: find.text('Done')));
    await tap(find.text('Transfer'));
    await see(find.byType(ColleagueSheet));
    await tester.pump(const Duration(milliseconds: 500));
    await tester.enterText(find.byType(EditableText).last, '203');
    await tester.pump(const Duration(milliseconds: 500));
    // The number as it was typed comes last, after the colleagues it fits
    final typed = find.byType(OptionRow).last;
    await tester.tap(typed);
    await tester.pump(const Duration(milliseconds: 300));
    expect(tester.widget<OptionRow>(typed).selected, isTrue, reason: 'the typed number was not picked');
    await step('/step/verify-transfer', const {}, () => tap(find.text('Send now')));
    await over();

    // Incoming
    await step('/step/call-from-b', const {'target': '200'});
    await phase(CallPhase.incoming);
    await see(find.byType(IncomingCallScreen));
    await tap(find.text('Answer'));
    await phase(CallPhase.active);
    await step('/step/wait-b-answered');
    await step('/step/verify-two-way');
    await tap(find.text('Hang up'));
    await over();
    await step('/step/verify-b-ended');

    // 112
    await step('/step/answer-emergency', const {}, () => dial('112'));
    expect(calls.current?.phase, CallPhase.active);
    calls.hangUp();
    await over();
  });
}
