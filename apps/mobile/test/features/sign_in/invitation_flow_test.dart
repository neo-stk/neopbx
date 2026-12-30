import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/app/providers.dart';
import 'package:neopbx/core/api/app_session.dart';
import 'package:neopbx/core/platform/passkey_sign_in.dart';
import 'package:neopbx/core/storage/linux_secret_store.dart';
import 'package:neopbx/core/storage/stores.dart';
import 'package:neopbx/features/sign_in/sign_in_controller.dart';

import '../../../tool/src/fake_server.dart';
import '../../../tool/src/paths.dart';
import '../../support/harness.dart';
import '../../support/memory_install_key.dart';

class _FakePasskeyCreator implements PasskeyCreator {
  Map<String, Object?>? lastOptions;
  bool cancel = false;

  @override
  Future<Map<String, Object?>?> createCredential(Map<String, Object?> creationOptions) async {
    lastOptions = creationOptions;
    if (cancel) return null;
    return {
      'id': 'new-cred',
      'rawId': 'new-cred',
      'type': 'public-key',
      'response': {'clientDataJSON': 'Y2xpZW50', 'attestationObject': 'YXR0ZXN0'},
    };
  }
}

/// A computer's keyring that can refuse to keep a session, take its time for
/// one, or be locked: then it finds nothing, and a write asks the person.
class _Keyring extends MemorySecretStore implements SecretStoreLock {
  bool refuse = false;
  bool locked = false;
  Completer<void>? hold;
  final waits = Completer<void>();

  @override
  Future<bool> isUnlocked() async => !locked;

  @override
  Future<void> write(String key, String value) async {
    if (locked || (refuse && key.startsWith('session.'))) throw const SecretStoreException(SecretStoreFailure.locked);
    if (hold case final hold? when key.startsWith('session.')) {
      if (!waits.isCompleted) waits.complete();
      await hold.future;
    }
    await super.write(key, value);
  }
}

void main() {
  late FakeNeoPbx server;
  late String url;
  late ProviderContainer container;
  late _Keyring secrets;
  late MemoryInstallKeyStore keys;
  late _FakePasskeyCreator creator;
  late FakeEnrolmentPlatform enrolment;
  late ProviderSubscription<SignInState> screen;

  setUp(() async {
    HttpOverrides.global = null;
    server = FakeNeoPbx(goldenDir: goldenCasesDir);
    url = (await server.start()).toString();
    secrets = _Keyring();
    keys = MemoryInstallKeyStore();
    creator = _FakePasskeyCreator();
    enrolment = FakeEnrolmentPlatform();
    container = ProviderContainer(
      retry: (_, _) => null,
      overrides: [
        appConfigProvider.overrideWithValue(const AppConfig(allowPlainHttp: true)),
        secretStoreProvider.overrideWithValue(secrets),
        preferencesProvider.overrideWithValue(MemoryPreferencesStore()),
        installKeyStoreProvider.overrideWithValue(keys),
        sessionRefreshLockProvider.overrideWithValue(MemorySessionRefreshLock()),
        passkeyCreatorProvider.overrideWithValue(creator),
        enrolmentPlatformProvider.overrideWithValue(enrolment),
      ],
    );
    screen = container.listen(signInProvider, (_, _) {});
  });
  tearDown(() async {
    await enrolment.dispose();
    container.dispose();
    await server.close();
  });

  SignInFlow flow() => container.read(signInProvider.notifier);
  SignInState state() => container.read(signInProvider);

  test('a scanned invitation names the account, signs in once and waits for the own password', () async {
    final link = server.mintInvitationLink();
    enrolment.qrResult = link;
    await flow().scanQrCode();
    expect(state().step, SignInStep.enrolConfirm);
    expect(state().pendingEnrolment!.isInvitation, isTrue);
    expect(state().invitation!.displayName, 'Nora Lindqvist');
    expect(state().invitation!.username, 'e2e_newcomer');
    expect(server.requests, ['POST /api/app/invitation'], reason: 'only whose account it is, before Continue');
    expect(keys.keyIds, isEmpty, reason: 'no key before the person continues');

    await flow().confirmEnrolment();
    expect(state().step, SignInStep.setupSignIn);
    expect(server.requests, contains('POST /api/app/sign-in/invitation'));
    expect(
      container.read(phoneSystemsProvider).value!.systems,
      isEmpty,
      reason: 'nothing is stored before the person has their own sign-in',
    );

    await flow().setupPassword('nora-own-password-7', 'nora-own-password-8');
    expect(state().problem, SignInProblem.passwordMismatch);
    expect(server.chosenPasswords, isEmpty);

    await flow().setupPassword('short', 'short');
    expect(state().step, SignInStep.setupSignIn);
    expect(state().problem, SignInProblem.refused);

    await flow().setupPassword('nora-own-password-7', 'nora-own-password-7');
    expect(state().step, SignInStep.done);
    expect(server.chosenPasswords['e2e_newcomer'], 'nora-own-password-7');
    expect(server.requests, contains('POST /api/app/refresh'), reason: 'the full session replaces the setup one');
    final active = container.read(phoneSystemsProvider).value!.active!;
    expect(active.signedIn, isTrue);
    expect(active.username, 'e2e_newcomer');
    final stored = AppSessionCredentials.decode(await secrets.read(active.sessionKey))!;
    expect(stored.refreshExpiresAt.difference(DateTime.now().toUtc()).inDays, greaterThan(80));

    // The same code again does not work
    container.invalidate(signInProvider);
    container.listen(signInProvider, (_, _) {});
    await flow().offerEnrolmentLink(link);
    expect(state().step, SignInStep.address);
    expect(state().problem, SignInProblem.inviteInvalid);
  });

  test('a keyring that refuses the new session: the own password stands, and trying again finishes', () async {
    await flow().offerEnrolmentLink(server.mintInvitationLink());
    await flow().confirmEnrolment();
    secrets.refuse = true;
    await flow().setupPassword('nora-own-password-7', 'nora-own-password-7');
    expect(state().step, SignInStep.setupSignIn);
    expect(state().problem, isNotNull);
    expect(server.chosenPasswords['e2e_newcomer'], 'nora-own-password-7');

    expect(state().setupDone, isTrue, reason: 'no other password or passkey is asked for');

    secrets.refuse = false;
    await flow().finishSetup();
    expect(state().step, SignInStep.done);
    expect(container.read(phoneSystemsProvider).value!.active!.signedIn, isTrue);
  });

  test('a keyring that refuses after the recovery codes: trying again finishes', () async {
    server.invitationPasskeyPlatforms = const ['android', 'ios'];
    await flow().offerEnrolmentLink(server.mintInvitationLink());
    await flow().confirmEnrolment();
    await flow().setupPasskey();
    secrets.refuse = true;
    final codes = state().recoveryCodes;
    expect(codes, isNotEmpty);
    await flow().recoveryCodesSaved();
    expect(state().step, SignInStep.setupRecovery);
    expect(state().problem, isNotNull);
    expect(state().recoveryCodes, codes, reason: 'they are still to be saved');

    secrets.refuse = false;
    await flow().recoveryCodesSaved();
    expect(state().step, SignInStep.done);
  });

  test('the session of an invitation can do nothing before the setup', () async {
    await flow().offerEnrolmentLink(server.mintInvitationLink());
    await flow().confirmEnrolment();
    expect(state().step, SignInStep.setupSignIn);
    final setup = server.activeAppSessionIds;
    expect(setup, hasLength(1));
    // The fake server refuses everything but the setup routes, like the real one
    server.requests.clear();
    await flow().setupPassword('nora-own-password-7', 'nora-own-password-7');
    expect(
      server.requests.where((r) => !r.contains('/api/app/setup') && r != 'POST /api/app/refresh').first,
      'GET /api/console/bootstrap',
      reason: 'the profile is read only after the setup',
    );
  });

  test('a passkey made on the phone finishes the setup after the recovery codes', () async {
    server.invitationPasskeyPlatforms = const ['android', 'ios'];
    await flow().offerEnrolmentLink(server.mintInvitationLink());
    expect(state().invitation!.passkey, isTrue);
    await flow().confirmEnrolment();

    creator.cancel = true;
    await flow().setupPasskey();
    expect(state().step, SignInStep.setupSignIn);
    expect(server.chosenPasskeys, isEmpty);

    creator.cancel = false;
    await flow().setupPasskey();
    final options = creator.lastOptions!;
    expect((options['rp']! as Map)['id'], '127.0.0.1');
    expect((options['authenticatorSelection']! as Map)['userVerification'], 'required');
    expect(state().step, SignInStep.setupRecovery);
    expect(state().recoveryCodes, ['QK4RA-7MZP2', 'TT9WX-3BHNE']);
    expect(server.chosenPasskeys, contains('e2e_newcomer'));

    await flow().recoveryCodesSaved();
    expect(state().step, SignInStep.done);
    expect(state().recoveryCodes, isEmpty);
    expect(container.read(phoneSystemsProvider).value!.active!.signedIn, isTrue);
  });

  test('a passkey for another server is refused before the phone makes it', () async {
    server.invitationPasskeyPlatforms = const ['android', 'ios'];
    server.passkeyRpIdOverride = 'evil.example';
    await flow().offerEnrolmentLink(server.mintInvitationLink());
    await flow().confirmEnrolment();
    await flow().setupPasskey();
    expect(state().problem, SignInProblem.passkeyFailed);
    expect(creator.lastOptions, isNull);
  });

  test('without a way to set up the sign-in in the app the code is kept for the browser', () async {
    server.invitationPassword = false;
    await flow().offerEnrolmentLink(server.mintInvitationLink());
    expect(state().step, SignInStep.enrolConfirm);
    expect(state().invitation!.anyMethod, isFalse);
    await flow().confirmEnrolment();
    expect(state().problem, SignInProblem.inviteNeedsBrowser);
    expect(
      server.requests,
      isNot(contains('POST /api/app/sign-in/invitation')),
      reason: 'the invitation stays unused for the browser',
    );
  });

  test('an expired or unknown code says it does not work and makes no key', () async {
    await flow().offerEnrolmentLink(server.mintInvitationLink(expired: true));
    expect(state().step, SignInStep.address);
    expect(state().problem, SignInProblem.inviteInvalid);
    expect(keys.keyIds, isEmpty);
    await flow().offerEnrolmentLink('$url/invite#v=1&secret=${'ab' * 32}');
    expect(state().problem, SignInProblem.inviteInvalid);
  });

  // The app closed between the invitation and the own password (#835).
  Future<void> closeApp() async {
    screen.close();
    await container.pump();
    screen = container.listen(signInProvider, (_, _) {});
  }

  test('an app closed during the setup goes on with it at the next start', () async {
    await flow().offerEnrolmentLink(server.mintInvitationLink());
    await flow().confirmEnrolment();
    expect(state().step, SignInStep.setupSignIn);
    final setupKey = keys.keyIds.single;
    expect(await secrets.read(unfinishedSetupKey), isNotNull);

    await closeApp();
    expect(keys.keyIds, [setupKey], reason: 'the setup keeps its key');
    expect(await flow().resumeUnfinishedSetup(), isTrue);
    expect(state().step, SignInStep.setupSignIn);
    expect(state().invitation!.username, 'e2e_newcomer');
    expect(state().invitation!.password, isTrue);

    await flow().setupPassword('nora-own-password-7', 'nora-own-password-7');
    expect(state().step, SignInStep.done);
    expect(server.chosenPasswords['e2e_newcomer'], 'nora-own-password-7');
    expect(container.read(phoneSystemsProvider).value!.active!.username, 'e2e_newcomer');
    expect(await secrets.read(unfinishedSetupKey), isNull);
    expect(keys.keyIds, [setupKey]);
  });

  test('the same code scanned again goes on with the setup it started', () async {
    final link = server.mintInvitationLink();
    await flow().offerEnrolmentLink(link);
    await flow().confirmEnrolment();
    await closeApp();

    await flow().offerEnrolmentLink(link);
    expect(state().problem, isNull);
    expect(state().step, SignInStep.setupSignIn);
    await flow().setupPassword('nora-own-password-7', 'nora-own-password-7');
    expect(state().step, SignInStep.done);
  });

  test('a setup whose session ended is removed with its key at the next start', () async {
    await flow().offerEnrolmentLink(server.mintInvitationLink());
    await flow().confirmEnrolment();
    await closeApp();
    final saved = jsonDecode((await secrets.read(unfinishedSetupKey))!) as Map<String, Object?>;
    final session = jsonDecode(saved['session']! as String) as Map<String, Object?>;
    session['refresh_expires_at'] = DateTime.now().toUtc().subtract(const Duration(minutes: 1)).toIso8601String();
    saved['session'] = jsonEncode(session);
    await secrets.write(unfinishedSetupKey, jsonEncode(saved));

    expect(await flow().resumeUnfinishedSetup(), isFalse);
    expect(state().step, SignInStep.address);
    expect(keys.keyIds, isEmpty);
    expect(await secrets.read(unfinishedSetupKey), isNull);
  });

  test('leaving while the phone system is stored forgets the setup, and its key stays', () async {
    await flow().offerEnrolmentLink(server.mintInvitationLink());
    await flow().confirmEnrolment();
    final setupKey = keys.keyIds.single;
    final hold = secrets.hold = Completer<void>();
    final done = flow().setupPassword('nora-own-password-7', 'nora-own-password-7');
    await secrets.waits.future;
    await closeApp();
    hold.complete();
    await done;

    expect(container.read(phoneSystemsProvider).value!.active!.signedIn, isTrue);
    expect(await secrets.read(unfinishedSetupKey), isNull);
    expect(await flow().resumeUnfinishedSetup(), isFalse);
    await flow().cancelSetup();
    expect(keys.keyIds, [setupKey], reason: 'the phone system signs in with it');
  });

  test('a setup the app did not get to forget is no setup once its phone system is stored', () async {
    await flow().offerEnrolmentLink(server.mintInvitationLink());
    await flow().confirmEnrolment();
    final saved = (await secrets.read(unfinishedSetupKey))!;
    await flow().setupPassword('nora-own-password-7', 'nora-own-password-7');
    expect(state().step, SignInStep.done);
    await secrets.write(unfinishedSetupKey, saved);
    await closeApp();

    expect(await flow().resumeUnfinishedSetup(), isFalse);
    expect(await secrets.read(unfinishedSetupKey), isNull);
    expect(keys.keyIds, hasLength(1), reason: 'the phone system signs in with it');
  });

  test('a setup left after the own password only has to be stored at the next start', () async {
    await flow().offerEnrolmentLink(server.mintInvitationLink());
    await flow().confirmEnrolment();
    secrets.refuse = true;
    await flow().setupPassword('nora-own-password-7', 'nora-own-password-7');
    expect(state().setupDone, isTrue);
    await closeApp();
    expect(await flow().resumeUnfinishedSetup(), isTrue);
    expect(state().step, SignInStep.setupSignIn);
    expect(state().setupDone, isTrue, reason: 'no other password is asked for');

    await closeApp();
    secrets.refuse = false;
    expect(await flow().resumeUnfinishedSetup(), isTrue);
    expect(state().step, SignInStep.done);
  });

  test('a password the server took although its answer got lost finishes the setup', () async {
    await flow().offerEnrolmentLink(server.mintInvitationLink());
    await flow().confirmEnrolment();
    secrets.refuse = true;
    await flow().setupPassword('nora-own-password-7', 'nora-own-password-7');
    final saved = jsonDecode((await secrets.read(unfinishedSetupKey))!) as Map<String, Object?>..remove('done');
    await secrets.write(unfinishedSetupKey, jsonEncode(saved));
    secrets.refuse = false;
    await closeApp();
    expect(await flow().resumeUnfinishedSetup(), isTrue);
    expect(state().setupDone, isFalse);
    await flow().setupPassword('nora-own-password-7', 'nora-own-password-7');
    expect(state().step, SignInStep.done);
  });

  test('a session renewed while the phone system is stored is the one the next try goes on with', () async {
    await flow().offerEnrolmentLink(server.mintInvitationLink());
    await flow().confirmEnrolment();
    secrets.refuse = true;
    final bootstrap = Completer<void>();
    server.holds['GET /api/console/bootstrap'] = bootstrap.future;
    final first = flow().setupPassword('nora-own-password-7', 'nora-own-password-7');
    while (!server.requests.contains('GET /api/console/bootstrap')) {
      await Future<void>.delayed(const Duration(milliseconds: 5));
    }
    server.endAppAccess();
    bootstrap.complete();
    await first;
    expect(server.requests.where((r) => r == 'POST /api/app/refresh'), hasLength(2));
    expect(state().setupDone, isTrue);

    secrets.refuse = false;
    await flow().finishSetup();
    expect(state().problem, isNull);
    expect(state().step, SignInStep.done);
    expect(server.activeAppSessionIds, hasLength(1), reason: 'the server did not end the session');
  });

  test('a setup whose session the server ended stores no phone system', () async {
    await flow().offerEnrolmentLink(server.mintInvitationLink());
    await flow().confirmEnrolment();
    secrets.refuse = true;
    await flow().setupPassword('nora-own-password-7', 'nora-own-password-7');
    secrets.refuse = false;
    server.endAppSessions();
    await flow().finishSetup();
    expect(state().problem, SignInProblem.inviteInvalid);
    expect(container.read(phoneSystemsProvider).value!.systems, isEmpty);
    expect(await secrets.read(unfinishedSetupKey), isNull);
  });

  test('a locked keyring is said before the invitation is spent', () async {
    await flow().offerEnrolmentLink(server.mintInvitationLink());
    secrets.locked = true;
    await flow().confirmEnrolment();
    expect(state().problem, SignInProblem.noKeyring);
    expect(server.requests, isNot(contains('POST /api/app/sign-in/invitation')));

    secrets.locked = false;
    await flow().confirmEnrolment();
    expect(state().step, SignInStep.setupSignIn);
    expect(await secrets.read('keyring.probe'), isNull);
  });

  test('leaving the setup signs the install out', () async {
    await flow().offerEnrolmentLink(server.mintInvitationLink());
    await flow().confirmEnrolment();
    expect(server.activeAppSessionIds, hasLength(1));
    await flow().cancelSetup();
    expect(state().step, SignInStep.address);
    expect(server.activeAppSessionIds, isEmpty);
    expect(keys.keyIds, isEmpty);
    expect(await secrets.read(unfinishedSetupKey), isNull);
    expect(container.read(phoneSystemsProvider).value!.systems, isEmpty);
  });
}
