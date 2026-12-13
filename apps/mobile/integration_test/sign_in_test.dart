// Signs in to a real NeoPBX of the test stack (docs/test-stack.md) on an
// emulator or simulator through the app sign-in routes, restarts the app to
// verify persisted DPoP credentials and the Android Keystore / iOS Keychain
// install key survive, signs in with a second factor, signs out, redeems an
// enrolment and an admin's invitation, and takes
// the screenshots of the pull request. CI starts the server, runs
// `adb reverse tcp:<port> tcp:<port>`, and runs:
//
//   flutter drive --driver=test_driver/integration_test.dart \
//     --target=integration_test/sign_in_test.dart \
//     --dart-define=NEOPBX_ALLOW_HTTP=true \
//     --dart-define=NEOPBX_TEST_URL=http://127.0.0.1:<port> \
//     --dart-define=NEOPBX_TEST_PASSWORD=<the seed's e2e_password> \
//     --dart-define=NEOPBX_TEST_TOTP_SECRET=<the seed's second_factor_totp_secret>
import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:integration_test/integration_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:neopbx/app/app.dart';
import 'package:neopbx/app/providers.dart';
import 'package:neopbx/app/router.dart';
import 'package:neopbx/core/api/generated/neopbx_api.g.dart';
import 'package:neopbx/core/platform/install_key.dart';
import 'package:neopbx/core/storage/stores.dart';
import 'package:neopbx/features/dialpad/dial_screen.dart';
import 'package:neopbx/features/settings/settings_providers.dart';

import '../test/support/totp.dart';

const url = String.fromEnvironment('NEOPBX_TEST_URL');
const password = String.fromEnvironment('NEOPBX_TEST_PASSWORD');
const totpSecret = String.fromEnvironment('NEOPBX_TEST_TOTP_SECRET');

void main() {
  final binding = IntegrationTestWidgetsFlutterBinding.ensureInitialized();

  var surfaceConverted = false;
  Future<void> shot(WidgetTester tester, String name) async {
    // Android draws into a texture until this runs; once is enough.
    if (defaultTargetPlatform == TargetPlatform.android && !surfaceConverted) {
      await binding.convertFlutterSurfaceToImage();
      surfaceConverted = true;
    }
    await tester.pumpAndSettle();
    await binding.takeScreenshot(name);
  }

  Future<void> waitFor(WidgetTester tester, Finder finder, {Duration timeout = const Duration(seconds: 30)}) async {
    final end = DateTime.now().add(timeout);
    while (finder.evaluate().isEmpty) {
      if (DateTime.now().isAfter(end)) fail('waited ${timeout.inSeconds} s for $finder');
      await tester.pump(const Duration(milliseconds: 200));
    }
    await tester.pumpAndSettle();
  }

  Future<void> pumpFreshApp(WidgetTester tester, Key key) async {
    await tester.pumpWidget(
      ProviderScope(
        key: key,
        retry: (_, _) => null,
        overrides: [
          secretStoreProvider.overrideWithValue(PlatformSecretStore()),
          preferencesProvider.overrideWithValue(PlatformPreferencesStore()),
          installKeyStoreProvider.overrideWithValue(PlatformInstallKeyStore()),
        ],
        child: const NeoPbxApp(),
      ),
    );
    await tester.pumpAndSettle();
  }

  Future<void> signIn(WidgetTester tester, String username, {String? shotPrefix}) async {
    await waitFor(tester, find.byKey(const ValueKey('address')));
    await tester.enterText(find.byKey(const ValueKey('address')), url);
    if (shotPrefix != null) await shot(tester, '$shotPrefix-address');
    await tester.tap(find.text('Continue'));
    await waitFor(tester, find.byKey(const ValueKey('password')));
    await tester.enterText(find.byKey(const ValueKey('username')), username);
    await tester.enterText(find.byKey(const ValueKey('password')), password);
    await tester.pumpAndSettle();
    if (shotPrefix != null) await shot(tester, '$shotPrefix-password');
    await tester.tap(find.text('Sign in'));
  }

  testWidgets('sign in with password and second factor over app routes, restart app, sign out', (tester) async {
    expect(url, isNotEmpty, reason: 'NEOPBX_TEST_URL names the test server');
    await pumpFreshApp(tester, const ValueKey('launch-1'));

    // A password: the owner of the sample company, extension 200.
    await signIn(tester, 'e2e_owner', shotPrefix: 'sign-in-light');
    await waitFor(tester, find.text('Skip'));
    await shot(tester, 'first-run-light');
    await tester.tap(find.text('Skip'));
    await waitFor(tester, find.byType(DialScreen));
    await waitFor(tester, find.text('Extension 200'));
    expect(find.textContaining('Fernhill IT'), findsWidgets);

    // Restart the app with brand-new ProviderScope and fresh platform stores to
    // prove the persisted DPoP tokens and hardware-backed install key survive
    // and keep authenticating against the real server.
    await pumpFreshApp(tester, const ValueKey('launch-2'));
    await waitFor(tester, find.byType(DialScreen));
    await waitFor(tester, find.text('Extension 200'));
    final restartedContainer = ProviderScope.containerOf(tester.element(find.byType(DialScreen)));
    final restartedConn = await restartedContainer.read(activeConnectionProvider.future);
    expect(restartedConn, isNotNull);
    final sessions = await restartedConn!.api.listMyAppSessions();
    expect(sessions.items.any((item) => item.id == restartedConn.appSessionId), isTrue);

    // Mint a real one-time QR/link enrolment on the seeded server via step-up
    // + POST /api/me/app-enrolments so we can verify real QR enrolment below.
    await restartedConn.api.stepUpAppSession(body: const StepUpAppSessionBody(password: password));
    final enrolment = await restartedConn.api.createAppEnrolment(
      body: const CreateAppEnrolmentBody(name: 'Emulator QR'),
    );
    expect(enrolment.link, startsWith('neopbx://enrol#'));

    // An admin's invitation for a new colleague without a password
    // (docs/app-sign-in.md, Invitation), redeemed at the end.
    final newcomer = await restartedConn.api.createUser(
      body: const CreateUserBody(username: 'emu.invited', firstName: 'Nora', lastName: 'Lindqvist', role: 'user'),
    );
    final invitation = await restartedConn.api.createAppInvitation(id: newcomer.user.id);
    expect(invitation.link, startsWith('$url/invite#'));

    await shot(tester, 'dial-pad-light');
    for (final d in ['2', '0']) {
      await tester.tap(find.bySemanticsLabel(d));
    }
    await tester.pumpAndSettle();
    await shot(tester, 'dial-pad-typing-light');

    // The gallery, then the dark theme. Settings has its own widget tests;
    // here the app's router and theme switch take the shortest way.
    final router = restartedContainer.read(routerProvider);
    unawaited(router.push('/gallery'));
    await tester.pumpAndSettle();
    await shot(tester, 'gallery-light');
    await restartedContainer.read(themeModeProvider.notifier).set(ThemeMode.dark);
    await tester.pumpAndSettle();
    await shot(tester, 'gallery-dark');
    router.go('/dial');
    await tester.pumpAndSettle();

    // A second factor: the same server with the account that has one.
    unawaited(router.push('/add'));
    await tester.pumpAndSettle();
    await signIn(tester, 'e2e_second_factor', shotPrefix: 'sign-in-dark');
    await waitFor(tester, find.byKey(const ValueKey('code')));
    await shot(tester, 'sign-in-dark-code');
    await tester.enterText(find.byKey(const ValueKey('code')), totp(totpSecret, DateTime.now()));
    await tester.tap(find.text('Sign in'));
    await waitFor(tester, find.byType(DialScreen));
    await shot(tester, 'dial-pad-dark');

    // Signing in again to the same address replaces its account; signing out
    // calls DELETE /api/me/app-sessions/{id} and removes the install key and tokens.
    final beforeSignOut = restartedContainer.read(phoneSystemsProvider).value!.active!;
    final adaKeyId = beforeSignOut.installKeyId;
    final adaSessionKey = beforeSignOut.sessionKey;
    expect(adaKeyId, isNotEmpty);
    expect(await const PlatformInstallKeyStore().hasKey(adaKeyId), isTrue);

    await tester.tap(find.bySemanticsLabel('Settings'));
    await tester.pumpAndSettle();
    expect(find.textContaining('Ada Kim'), findsWidgets);
    await tester.tap(find.text('Sign out'));
    await waitFor(tester, find.text('Sign in again'));
    expect(find.text('Sign in again'), findsOneWidget);
    // The list says signed out first; the server sign-out (at most 10 s) and
    // the deletes follow (docs/mobile.md, "Writes and deletes of a sign-in").
    final deleted = DateTime.now().add(const Duration(seconds: 30));
    while (DateTime.now().isBefore(deleted) &&
        (await const PlatformInstallKeyStore().hasKey(adaKeyId) ||
            await PlatformSecretStore().read(adaSessionKey) != null)) {
      await tester.pump(const Duration(milliseconds: 200));
    }
    expect(await const PlatformInstallKeyStore().hasKey(adaKeyId), isFalse);
    expect(await PlatformSecretStore().read(adaSessionKey), isNull);
    await shot(tester, 'settings-signed-out-dark');
    expect(find.textContaining('Signed out'), findsWidgets);

    // Redeem the real server's one-time QR/enrolment link: the server names
    // whose account it is (POST /api/app/enrolment), the person confirms
    // server and account, the app redeems over POST /api/app/sign-in/enrolment,
    // then reuse is rejected.
    restartedContainer.read(pendingEnrolmentLinkProvider.notifier).offer(enrolment.link);
    unawaited(router.push('/add'));
    await waitFor(tester, find.text('Confirm setup'));
    expect(find.textContaining('127.0.0.1'), findsWidgets);
    expect(find.text('Account: Clara Fernhill (e2e_owner)'), findsOneWidget);
    await tester.tap(find.text('Sign in to this phone system'));
    await waitFor(tester, find.byType(DialScreen));
    await waitFor(tester, find.text('Extension 200'));

    // Offering the spent link again gives the plain expired/used sentence
    // before any confirmation: the server says the code no longer works.
    restartedContainer.read(pendingEnrolmentLinkProvider.notifier).offer(enrolment.link);
    unawaited(router.push('/add'));
    await waitFor(tester, find.textContaining('expired or was already used'));
    expect(find.text('Confirm setup'), findsNothing);

    // Redeem the invitation: the app names the account, signs in once, and
    // the new colleague chooses their own password before anything else.
    restartedContainer.read(pendingEnrolmentLinkProvider.notifier).offer(invitation.link);
    unawaited(router.push('/add'));
    await waitFor(tester, find.text('Your invitation'));
    expect(find.textContaining('Nora Lindqvist (emu.invited)'), findsOneWidget);
    await shot(tester, 'invitation-confirm-dark');
    await tester.tap(find.text('Continue'));
    await waitFor(tester, find.byKey(const ValueKey('new-password')));
    await tester.enterText(find.byKey(const ValueKey('new-password')), 'a long phrase for nora 7');
    await tester.enterText(find.byKey(const ValueKey('repeat-password')), 'a long phrase for nora 7');
    await tester.pumpAndSettle();
    await shot(tester, 'invitation-password-dark');
    await tester.tap(find.text('Save password'));
    await waitFor(tester, find.byType(DialScreen));
    final invited = restartedContainer.read(phoneSystemsProvider).value!.active!;
    expect(invited.username, 'emu.invited');
    expect(invited.signedIn, isTrue);
    final invitedConn = await restartedContainer.read(activeConnectionProvider.future);
    expect((await invitedConn!.api.getMe()).username, 'emu.invited');

    // The code is spent, here and in a browser.
    restartedContainer.read(pendingEnrolmentLinkProvider.notifier).offer(invitation.link);
    unawaited(router.push('/add'));
    await waitFor(tester, find.textContaining('This code does not work'));
  });
}
