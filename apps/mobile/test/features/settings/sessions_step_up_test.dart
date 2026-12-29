import 'dart:async';

import 'package:flutter/widgets.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/core/api/api_caller.dart';
import 'package:neopbx/core/api/generated/neopbx_api.g.dart' show AppSession;
import 'package:neopbx/features/settings/account_security_repository.dart';
import 'package:neopbx/features/sign_in/app_step_up.dart';
import 'package:neopbx/features/sign_in/provider_step_up.dart';

import '../../support/harness.dart';

const _stepUpRequired = ApiException(ApiFailure.refused, status: 403, code: 'step_up_required');

/// A server that ends another sign-in of the person only after the app's
/// step-up (#1026).
class _StepUpServer extends FakeAccountSecurityRepository {
  _StepUpServer({super.initial});

  bool steppedUp = false;

  @override
  Future<void> endSession(String sessionId) {
    if (!steppedUp) throw _stepUpRequired;
    return super.endSession(sessionId);
  }

  @override
  Future<void> endAppSession(String sessionId) {
    if (!steppedUp && sessionId != 'app-this') throw _stepUpRequired;
    return super.endAppSession(sessionId);
  }

  @override
  Future<void> signOutEverywhere() {
    if (!steppedUp) throw _stepUpRequired;
    return super.signOutEverywhere();
  }
}

class _FakeStepUp implements AppStepUp {
  _FakeStepUp(this.server, {this.code = false, this.provider = '', this.providerResults = const []});

  final _StepUpServer server;
  final bool code;
  final String provider;

  /// What each confirmation at the provider ends with, in turn.
  final List<ProviderStepUpResult> providerResults;
  int providerRuns = 0;
  final List<(String, String)> passwords = [];
  int signInsAgain = 0;

  /// The confirmation in the computer's browser that nobody finishes.
  Completer<ProviderStepUpResult>? inBrowser;

  @override
  void cancelProvider() => inBrowser?.complete(const ProviderStepUpResult(ProviderStepUpOutcome.cancelled));

  @override
  Future<AppStepUpNeeds> needs() async => AppStepUpNeeds(password: provider.isEmpty, code: code, provider: provider);

  @override
  Future<ProviderStepUpResult> withProvider() async {
    if (inBrowser case final waiting?) return waiting.future;
    final result = providerResults[providerRuns++];
    if (result.outcome == ProviderStepUpOutcome.confirmed) server.steppedUp = true;
    return result;
  }

  @override
  Future<void> withPassword(String password, String code) async {
    passwords.add((password, code));
    if (password != 'right') {
      throw const ApiException(ApiFailure.refused, status: 403, code: 'step_up_failed');
    }
    server.steppedUp = true;
  }

  @override
  Future<bool> withPasskey() async => false;

  @override
  Future<void> signInAgain() async => signInsAgain++;
}

SessionsAndDevicesSnapshot _snapshot() => FakeAccountSecurityRepository.defaultSnapshot(
  currentAppSessionId: 'app-this',
  appSessions: const [
    AppSession(
      id: 'app-this',
      name: 'NeoPBX on Pixel 9',
      kind: 'mobile',
      createdAt: '2026-12-01T08:00:00.000Z',
      lastUsedAt: '2026-12-07T09:15:00.000Z',
      expiresAt: '2027-03-01T08:00:00.000Z',
    ),
    AppSession(
      id: 'app-tablet',
      name: 'NeoPBX on a tablet',
      kind: 'mobile',
      createdAt: '2026-12-02T10:00:00.000Z',
      lastUsedAt: '2026-12-06T17:40:00.000Z',
      expiresAt: '2027-03-02T10:00:00.000Z',
    ),
  ],
);

Future<void> _openSessions(WidgetTester tester) async {
  await tester.tap(find.bySemanticsLabel('Settings'));
  await tester.pumpAndSettle();
  await tester.scrollUntilVisible(find.text('Sessions and devices'), 250);
  await tester.ensureVisible(find.text('Sessions and devices'));
  await tester.pumpAndSettle();
  await tester.tap(find.text('Sessions and devices'));
  await tester.pumpAndSettle();
}

Future<void> _confirmEnd(WidgetTester tester, Key key) async {
  await tester.tap(find.byKey(key));
  await tester.pumpAndSettle();
  await tester.tap(find.text('End').last);
  await tester.pumpAndSettle();
}

void main() {
  testWidgets('ending a browser session asks for the step-up, then ends it', (tester) async {
    final server = _StepUpServer(initial: _snapshot());
    final stepUp = _FakeStepUp(server);
    await pumpApp(tester, accountSecurityRepository: server, overrides: [appStepUpProvider.overrideWithValue(stepUp)]);
    await _openSessions(tester);
    expect(find.text('Firefox on Linux'), findsOneWidget);

    // The list shows without a step-up; ending asks for the password.
    await _confirmEnd(tester, const ValueKey('end-browser-session-sess-desktop'));
    expect(find.text('Confirm it is you'), findsOneWidget);
    expect(server.endedSessionIds, isEmpty);

    // A wrong password keeps the sheet open and ends nothing.
    await tester.enterText(find.byKey(const ValueKey('step-up-password')), 'wrong');
    await tester.tap(find.byKey(const ValueKey('step-up-confirm')));
    await tester.pumpAndSettle();
    expect(find.text('The password or code is wrong.'), findsOneWidget);
    expect(server.endedSessionIds, isEmpty);

    await tester.enterText(find.byKey(const ValueKey('step-up-password')), 'right');
    await tester.tap(find.byKey(const ValueKey('step-up-confirm')));
    await tester.pumpAndSettle();
    expect(find.text('Confirm it is you'), findsNothing);
    expect(server.endedSessionIds, ['sess-desktop']);
    expect(find.text('Firefox on Linux'), findsNothing);
    expect(stepUp.passwords, [('wrong', ''), ('right', '')]);
  });

  testWidgets('a cancelled step-up ends nothing and says so', (tester) async {
    final server = _StepUpServer(initial: _snapshot());
    await pumpApp(
      tester,
      accountSecurityRepository: server,
      overrides: [appStepUpProvider.overrideWithValue(_FakeStepUp(server))],
    );
    await _openSessions(tester);

    await _confirmEnd(tester, const ValueKey('end-app-session-app-tablet'));
    expect(find.text('Confirm it is you'), findsOneWidget);
    await tester.tap(find.text('Cancel').last);
    await tester.pumpAndSettle();
    expect(server.endedAppSessionIds, isEmpty);
    expect(find.text('NeoPBX on a tablet'), findsOneWidget);
    expect(find.text('Could not end the session.'), findsOneWidget);
  });

  testWidgets('the code field shows for a second factor and the code goes along', (tester) async {
    final server = _StepUpServer(initial: _snapshot());
    final stepUp = _FakeStepUp(server, code: true);
    await pumpApp(tester, accountSecurityRepository: server, overrides: [appStepUpProvider.overrideWithValue(stepUp)]);
    await _openSessions(tester);

    await tester.scrollUntilVisible(find.text('Sign out everywhere…'), 250);
    await tester.tap(find.text('Sign out everywhere…'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Sign out everywhere…').last);
    await tester.pumpAndSettle();
    expect(find.byKey(const ValueKey('step-up-code')), findsOneWidget);

    await tester.enterText(find.byKey(const ValueKey('step-up-password')), 'right');
    await tester.tap(find.byKey(const ValueKey('step-up-confirm')));
    await tester.pumpAndSettle();
    expect(find.text('Enter the code.'), findsOneWidget);
    expect(server.signOutEverywhereCount, 0);

    await tester.enterText(find.byKey(const ValueKey('step-up-code')), '123456');
    await tester.tap(find.byKey(const ValueKey('step-up-confirm')));
    await tester.pumpAndSettle();
    expect(stepUp.passwords, [('right', '123456')]);
    expect(server.signOutEverywhereCount, 1);
  });

  testWidgets('a single sign-on account confirms at its provider; a refusal says why and Try again goes again', (
    tester,
  ) async {
    final server = _StepUpServer(initial: _snapshot());
    final stepUp = _FakeStepUp(
      server,
      provider: 'Fernhill Login',
      providerResults: const [
        ProviderStepUpResult(ProviderStepUpOutcome.failed, ProviderStepUpReason.notSignedInAgain),
        ProviderStepUpResult(ProviderStepUpOutcome.cancelled),
        ProviderStepUpResult(ProviderStepUpOutcome.confirmed),
      ],
    );
    await pumpApp(tester, accountSecurityRepository: server, overrides: [appStepUpProvider.overrideWithValue(stepUp)]);
    await _openSessions(tester);

    await _confirmEnd(tester, const ValueKey('end-browser-session-sess-desktop'));
    expect(
      find.text(
        'Confirm at Fernhill Login that it is you. It opens in your browser, and you come back to the app afterwards.',
      ),
      findsOneWidget,
    );
    expect(find.byKey(const ValueKey('step-up-password')), findsNothing);

    await tester.tap(find.byKey(const ValueKey('step-up-provider')));
    await tester.pumpAndSettle();
    expect(
      find.text(
        'Fernhill Login did not ask you to sign in again, so it could not confirm it is you. '
        'Sign out at Fernhill Login, sign in there again and try once more.',
      ),
      findsOneWidget,
    );
    expect(server.endedSessionIds, isEmpty);

    // Closing the browser is no failure: the sheet stays, without a problem
    await tester.tap(find.text('Try again'));
    await tester.pumpAndSettle();
    expect(find.textContaining('did not ask you'), findsNothing);
    expect(find.text('Confirm it is you'), findsOneWidget);

    await tester.tap(find.byKey(const ValueKey('step-up-provider')));
    await tester.pumpAndSettle();
    expect(find.text('Confirm it is you'), findsNothing);
    expect(stepUp.providerRuns, 3);
    expect(server.endedSessionIds, ['sess-desktop']);
  });

  testWidgets('no browser says so; signed out meanwhile leads to the sign-in, not Try again (#1422)', (tester) async {
    final server = _StepUpServer(initial: _snapshot());
    final stepUp = _FakeStepUp(
      server,
      provider: 'Fernhill Login',
      providerResults: const [
        ProviderStepUpResult(ProviderStepUpOutcome.failed, ProviderStepUpReason.noBrowser),
        ProviderStepUpResult(ProviderStepUpOutcome.failed, ProviderStepUpReason.signedOut),
      ],
    );
    await pumpApp(tester, accountSecurityRepository: server, overrides: [appStepUpProvider.overrideWithValue(stepUp)]);
    await _openSessions(tester);
    await _confirmEnd(tester, const ValueKey('end-browser-session-sess-desktop'));

    await tester.tap(find.byKey(const ValueKey('step-up-provider')));
    await tester.pumpAndSettle();
    expect(
      find.text('No browser on this device could open Fernhill Login. Set up or turn on a browser and try again.'),
      findsOneWidget,
    );
    expect(find.textContaining('cancelled or refused'), findsNothing);

    await tester.tap(find.text('Try again'));
    await tester.pumpAndSettle();
    expect(find.text('You were signed out meanwhile. Sign in again and make the change once more.'), findsOneWidget);
    expect(find.byKey(const ValueKey('step-up-provider')), findsNothing);
    await tester.tap(find.byKey(const ValueKey('step-up-sign-in')));
    await tester.pumpAndSettle();
    expect(find.text('Confirm it is you'), findsNothing);
    expect(stepUp.signInsAgain, 1);
    expect(stepUp.providerRuns, 2);
    expect(server.endedSessionIds, isEmpty);
  });

  testWidgets(
    'a provider that does not say when the person signed in: the sheet says so and offers only Cancel (#1428)',
    (tester) async {
      final server = _StepUpServer(initial: _snapshot());
      final stepUp = _FakeStepUp(
        server,
        provider: 'Fernhill Login',
        providerResults: const [ProviderStepUpResult(ProviderStepUpOutcome.failed, ProviderStepUpReason.noSignInTime)],
      );
      await pumpApp(
        tester,
        accountSecurityRepository: server,
        overrides: [appStepUpProvider.overrideWithValue(stepUp)],
      );
      await _openSessions(tester);
      await _confirmEnd(tester, const ValueKey('end-browser-session-sess-desktop'));
      await tester.tap(find.byKey(const ValueKey('step-up-provider')));
      await tester.pumpAndSettle();
      expect(
        find.textContaining('Fernhill Login confirmed it is you but did not say when you signed in'),
        findsOneWidget,
      );
      expect(find.byKey(const ValueKey('step-up-provider')), findsNothing, reason: 'another try fails the same way');
      expect(find.text('Try again'), findsNothing);
      await tester.tap(find.text('Cancel').last);
      await tester.pumpAndSettle();
      expect(find.text('Confirm it is you'), findsNothing);
      expect(server.endedSessionIds, isEmpty);
    },
  );

  testWidgets('Cancel gives up a confirmation whose browser window was closed (#779)', (tester) async {
    final server = _StepUpServer(initial: _snapshot());
    final stepUp = _FakeStepUp(server, provider: 'Fernhill Login')..inBrowser = Completer();
    await pumpApp(tester, accountSecurityRepository: server, overrides: [appStepUpProvider.overrideWithValue(stepUp)]);
    await _openSessions(tester);
    await _confirmEnd(tester, const ValueKey('end-browser-session-sess-desktop'));
    await tester.tap(find.byKey(const ValueKey('step-up-provider')));
    await tester.pumpAndSettle();
    expect(find.text('Confirm it is you'), findsOneWidget);
    await tester.tap(find.text('Cancel').last);
    await tester.pumpAndSettle();
    expect(find.text('Confirm it is you'), findsNothing);
    expect(stepUp.inBrowser!.isCompleted, isTrue);
    expect(server.endedSessionIds, isEmpty);
  });

  testWidgets('ending this phone needs no step-up', (tester) async {
    final server = _StepUpServer(initial: _snapshot());
    await pumpApp(
      tester,
      accountSecurityRepository: server,
      overrides: [appStepUpProvider.overrideWithValue(_FakeStepUp(server))],
    );
    await _openSessions(tester);

    await _confirmEnd(tester, const ValueKey('end-app-session-app-this'));
    expect(find.text('Confirm it is you'), findsNothing);
    expect(server.endedAppSessionIds, ['app-this']);
  });
}
