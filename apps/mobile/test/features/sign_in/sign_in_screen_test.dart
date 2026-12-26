@Tags(['golden'])
library;

import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:neopbx/app/providers.dart';
import 'package:neopbx/core/api/api_caller.dart';
import 'package:neopbx/core/api/app_session.dart';
import 'package:neopbx/core/api/cookie_jar.dart';
import 'package:neopbx/core/api/dpop.dart';
import 'package:neopbx/core/api/server_address.dart';
import 'package:neopbx/core/phone_systems/connection.dart';
import 'package:neopbx/design/design.dart';
import 'package:neopbx/features/sign_in/enrolment_uri.dart';
import 'package:neopbx/features/sign_in/sign_in_controller.dart';

import '../../support/harness.dart';

/// A sign-in that stands still at [preset] and records what it is asked.
class _Preset extends SignInFlow {
  _Preset(this.preset);

  final SignInState preset;
  final asked = <String>[];

  @override
  SignInState build() => preset;

  @override
  Future<void> checkAddress(String text) async => asked.add('address $text');

  @override
  Future<void> signIn(String username, String password) async => asked.add('password $username');

  @override
  Future<void> submitCode(String code) async => asked.add('code $code');

  @override
  Future<void> finishSetup() async => asked.add('finish setup');

  @override
  void cancelBrowser() => asked.add('cancel browser');
}

final _address = ServerAddress.parse('pbx.fernhill.example').$1!;

/// Answers `POST /api/app/enrolment` for Clara's code and refuses the rest:
/// a scanned code asks whose account it is before the confirmation.
class _EnrolmentCaller implements ApiCaller {
  final asked = <String>[];

  @override
  Future<Object?> json(
    String method,
    String path, {
    Map<String, String>? query,
    Object? body,
    bool raw = false,
    Map<String, String> headers = const {},
  }) async {
    asked.add('$method $path');
    if (method == 'POST' && path == '/api/app/enrolment') {
      return {
        'username': 'e2e_owner',
        'display_name': 'Clara Fernhill',
        'install_name': '',
        'expires_at': '2026-12-05T09:05:00.000Z',
      };
    }
    throw const ApiException(ApiFailure.network);
  }

  @override
  Future<ApiResponse> raw(String method, String path, {Map<String, String>? query, ApiBody? body}) =>
      throw const ApiException(ApiFailure.network);
}

class _EnrolmentFactory extends HttpConnectionFactory {
  final caller = _EnrolmentCaller();

  @override
  ServerConnection connectPublic({
    required ServerAddress address,
    DpopProofBuilder? proofBuilder,
    DateTime Function()? clock,
  }) => ServerConnection(
    address: address,
    cookies: CookieJar(),
    caller: caller,
    openLive: () => Future.error(StateError('no live socket in this test')),
  );
}

void main() {
  final states = {
    'address': const SignInState(),
    'address-problem': const SignInState(problem: SignInProblem.notNeoPbx),
    'password': SignInState(
      step: SignInStep.password,
      address: _address,
      version: '0.0.92',
      providers: const [SignInProvider('1', 'Fernhill Login')],
      username: 'e2e_owner',
    ),
    'password-refused': SignInState(
      step: SignInStep.password,
      address: _address,
      version: '0.0.92',
      problem: SignInProblem.refused,
      serverMessage: 'Wrong username or password.',
    ),
    'code': SignInState(step: SignInStep.secondFactor, address: _address, methods: const ['totp', 'recovery_code']),
  };
  for (final e in states.entries) {
    for (final dark in [false, true]) {
      testWidgets('sign-in ${e.key}, ${dark ? 'dark' : 'light'}', (tester) async {
        await pumpApp(
          tester,
          systems: [],
          pixelRatio: 1,
          dark: dark,
          overrides: [signInProvider.overrideWith(() => _Preset(e.value))],
        );
        await expectLater(
          find.byType(MaterialApp),
          matchesGoldenFile('goldens/sign-in-${e.key}-${dark ? 'dark' : 'light'}.png'),
        );
      });
    }
  }

  testWidgets('the screen sends what is typed and says what went wrong', (tester) async {
    final flow = _Preset(states['password-refused']!);
    await pumpApp(tester, systems: [], overrides: [signInProvider.overrideWith(() => flow)]);
    expect(find.text('Wrong username or password.'), findsOneWidget);
    await tester.enterText(find.byKey(const ValueKey('username')), 'e2e_owner');
    await tester.enterText(find.byKey(const ValueKey('password')), 'secret');
    await tester.tap(find.text('Sign in'));
    expect(flow.asked, ['password e2e_owner']);
  });

  testWidgets('the sign-in fits 200 % text', (tester) async {
    await pumpApp(
      tester,
      systems: [],
      textScale: 2,
      overrides: [signInProvider.overrideWith(() => _Preset(states['password']!))],
    );
    expect(tester.takeException(), isNull);
  });

  testWidgets('a server too old for app sessions shows one sentence explaining it needs an update', (tester) async {
    await pumpApp(
      tester,
      systems: [],
      overrides: [signInProvider.overrideWith(() => _Preset(const SignInState(problem: SignInProblem.serverTooOld)))],
    );
    expect(find.textContaining('too old for the app'), findsOneWidget);
  });

  testWidgets('hides password fields when discovery disables password sign-in', (tester) async {
    await pumpApp(
      tester,
      systems: [],
      overrides: [
        signInProvider.overrideWith(
          () => _Preset(
            SignInState(
              step: SignInStep.password,
              address: _address,
              version: '0.0.92',
              passwordEnabled: false,
              providers: const [SignInProvider('1', 'Fernhill Login')],
            ),
          ),
        ),
      ],
    );
    expect(find.byKey(const ValueKey('username')), findsNothing);
    expect(find.byKey(const ValueKey('password')), findsNothing);
    expect(find.text('Sign in with Fernhill Login'), findsOneWidget);
  });

  testWidgets("while a sign-in waits in the computer's browser the screen offers Cancel (#779)", (tester) async {
    final flow = _Preset(
      SignInState(
        step: SignInStep.password,
        address: _address,
        busy: true,
        inBrowser: true,
        providers: const [SignInProvider('1', 'Fernhill Login')],
      ),
    );
    await pumpApp(tester, systems: [], overrides: [signInProvider.overrideWith(() => flow)]);
    await tester.ensureVisible(find.byKey(const ValueKey('cancel-browser')));
    await tester.tap(find.byKey(const ValueKey('cancel-browser')));
    expect(flow.asked, ['cancel browser']);
  });

  testWidgets('a phone system signed out after refused refresh shows why in the shell', (tester) async {
    await pumpApp(
      tester,
      systems: [fernhill(signedIn: false).copyWith(signedOutReason: AppSignOutReason.refreshRefused)],
    );
    expect(find.text('Your session ended on the server, so you need to sign in again.'), findsOneWidget);
    expect(find.text('Sign in again'), findsOneWidget);
  });

  testWidgets('a setup that only could not be stored offers to try again, not another password', (tester) async {
    final flow = _Preset(
      SignInState(
        step: SignInStep.setupSignIn,
        address: _address,
        invitation: const InvitationDetails(username: 'nora', displayName: 'Nora', password: true, passkey: true),
        problem: SignInProblem.noKeyring,
        setupDone: true,
      ),
    );
    await pumpApp(tester, systems: [], overrides: [signInProvider.overrideWith(() => flow)]);
    expect(find.byKey(const ValueKey('new-password')), findsNothing);
    expect(find.byIcon(NeoIcons.passkey), findsNothing);
    await tester.tap(find.byType(NeoButton));
    expect(flow.asked, ['finish setup']);
  });

  testWidgets('shows passkey button only when discovery enables passkeys for this platform', (tester) async {
    await pumpApp(
      tester,
      systems: [],
      overrides: [
        signInProvider.overrideWith(
          () => _Preset(
            SignInState(step: SignInStep.password, address: _address, version: '0.0.92', passkeyEnabled: true),
          ),
        ),
      ],
    );
    expect(find.text('Sign in with a passkey'), findsOneWidget);
  });

  testWidgets('enrolment confirmation shows server and account before sending and never shows secret', (tester) async {
    const secret = 'never_show_this_enrolment_secret_12345';
    final enrol = EnrolmentLink(server: _address, secret: secret);
    await pumpApp(
      tester,
      systems: [],
      overrides: [
        signInProvider.overrideWith(
          () => _Preset(
            SignInState(
              step: SignInStep.enrolConfirm,
              address: _address,
              pendingEnrolment: enrol,
              enrolAccount: const EnrolmentAccount(username: 'e2e_owner', displayName: 'Clara Fernhill'),
              existingEnrolAccount: 'Ada Kim',
            ),
          ),
        ),
      ],
    );
    expect(find.text('Confirm setup'), findsOneWidget);
    expect(find.text('Phone system: pbx.fernhill.example'), findsOneWidget);
    expect(find.text('Account: Clara Fernhill (e2e_owner)'), findsOneWidget);
    expect(find.textContaining('Ada Kim'), findsOneWidget);
    expect(find.textContaining(secret), findsNothing);
    expect(find.text('Sign in to this phone system'), findsOneWidget);
  });

  testWidgets('expired setup code shows a plain sentence and buttons to try again', (tester) async {
    await pumpApp(
      tester,
      systems: [],
      overrides: [signInProvider.overrideWith(() => _Preset(const SignInState(problem: SignInProblem.enrolExpired)))],
    );
    expect(find.textContaining('expired or was already used'), findsOneWidget);
    expect(find.text('Scan QR code'), findsOneWidget);
    expect(find.text('Import setup file'), findsOneWidget);
  });

  testWidgets('incoming neopbx://enrol deep link asks only whose account it is before the confirmation', (
    tester,
  ) async {
    const secret = 'deep_link_secret_value_1234567890';
    final enrolment = FakeEnrolmentPlatform(
      initialLink: 'neopbx://enrol#v=1&server=https%3A%2F%2Fpbx.fernhill.example&secret=$secret',
    );
    addTearDown(enrolment.dispose);
    final factory = _EnrolmentFactory();
    await pumpApp(
      tester,
      systems: [],
      enrolmentPlatform: enrolment,
      overrides: [connectionFactoryProvider.overrideWithValue(factory)],
    );
    await tester.pumpAndSettle();
    expect(find.text('Confirm setup'), findsOneWidget);
    expect(find.text('Phone system: pbx.fernhill.example'), findsOneWidget);
    expect(find.text('Account: Clara Fernhill (e2e_owner)'), findsOneWidget);
    expect(find.textContaining(secret), findsNothing);
    expect(factory.caller.asked, ['POST /api/app/enrolment']);
  });

  testWidgets('enrolConfirm renders cleanly while busy after pendingEnrolment secret is cleared', (tester) async {
    await pumpApp(
      tester,
      systems: [],
      overrides: [
        signInProvider.overrideWith(
          () => _Preset(SignInState(step: SignInStep.enrolConfirm, address: fernhill().address, busy: true)),
        ),
      ],
    );
    expect(tester.takeException(), isNull);
    expect(find.text('Confirm setup'), findsOneWidget);
    expect(find.text('Phone system: pbx.fernhill.example'), findsOneWidget);
  });

  testWidgets('Scan QR code is the first primary way in on the start screen and opens the scanner', (tester) async {
    final enrolment = FakeEnrolmentPlatform(
      qrResult: 'neopbx://enrol#v=1&server=https%3A%2F%2Fpbx.fernhill.example&secret=qr_start_secret_1234567890',
    );
    addTearDown(enrolment.dispose);
    await pumpApp(
      tester,
      systems: [],
      enrolmentPlatform: enrolment,
      overrides: [connectionFactoryProvider.overrideWithValue(_EnrolmentFactory())],
    );

    final qrButton = tester.widget<NeoButton>(find.widgetWithText(NeoButton, 'Scan QR code'));
    final continueButton = tester.widget<NeoButton>(find.widgetWithText(NeoButton, 'Continue'));
    expect(qrButton.kind, NeoButtonKind.primary);
    expect(continueButton.kind, NeoButtonKind.text);

    final qrRect = tester.getRect(find.widgetWithText(NeoButton, 'Scan QR code'));
    final addressRect = tester.getRect(find.byKey(const ValueKey('address')));
    expect(qrRect.bottom, lessThan(addressRect.top), reason: 'Scan QR code comes before typing the address');

    await tester.tap(find.widgetWithText(NeoButton, 'Scan QR code'));
    await tester.pumpAndSettle();
    expect(enrolment.scanCalls, 1);
    expect(find.text('Confirm setup'), findsOneWidget);
    expect(find.text('Phone system: pbx.fernhill.example'), findsOneWidget);
  });

  testWidgets('on a computer the address comes first, with no scanner, and the setup file after it', (tester) async {
    final enrolment = FakeEnrolmentPlatform();
    addTearDown(enrolment.dispose);
    await pumpApp(tester, systems: [], enrolmentPlatform: enrolment);

    expect(find.text('Scan QR code'), findsNothing);
    final continueButton = tester.widget<NeoButton>(find.widgetWithText(NeoButton, 'Continue'));
    expect(continueButton.kind, NeoButtonKind.primary);
    final addressRect = tester.getRect(find.byKey(const ValueKey('address')));
    final fileRect = tester.getRect(find.widgetWithText(NeoButton, 'Import setup file'));
    expect(addressRect.bottom, lessThan(fileRect.top), reason: 'the address comes before the setup file');
  }, variant: TargetPlatformVariant.desktop());

  testWidgets('Scan QR code is also the first primary way in inside Add a phone system', (tester) async {
    final enrolment = FakeEnrolmentPlatform(
      qrResult: 'neopbx://enrol#v=1&server=https%3A%2F%2Fpbx.fernhill.example&secret=qr_add_secret_1234567890',
    );
    addTearDown(enrolment.dispose);
    await pumpApp(
      tester,
      enrolmentPlatform: enrolment,
      overrides: [connectionFactoryProvider.overrideWithValue(_EnrolmentFactory())],
    );

    await tester.tap(find.bySemanticsLabel('Settings'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Add a phone system'));
    await tester.pumpAndSettle();

    final qrButton = tester.widget<NeoButton>(find.widgetWithText(NeoButton, 'Scan QR code'));
    final continueButton = tester.widget<NeoButton>(find.widgetWithText(NeoButton, 'Continue'));
    expect(qrButton.kind, NeoButtonKind.primary);
    expect(continueButton.kind, NeoButtonKind.text);
    expect(
      tester.getRect(find.widgetWithText(NeoButton, 'Scan QR code')).bottom,
      lessThan(tester.getRect(find.byKey(const ValueKey('address'))).top),
    );

    await tester.tap(find.widgetWithText(NeoButton, 'Scan QR code'));
    await tester.pumpAndSettle();
    expect(enrolment.scanCalls, 1);
    expect(find.text('Confirm setup'), findsOneWidget);
  });
}
