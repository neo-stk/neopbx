import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:flutter/foundation.dart';
import 'package:flutter/widgets.dart' show Locale;
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/app/providers.dart';
import 'package:neopbx/core/api/api_caller.dart';
import 'package:neopbx/core/api/app_api_caller.dart';
import 'package:neopbx/core/api/app_session.dart';
import 'package:neopbx/core/api/dpop.dart';
import 'package:neopbx/core/api/generated/neopbx_api.g.dart' hide Provider;
import 'package:neopbx/core/api/server_address.dart';
import 'package:neopbx/core/phone_systems/connection.dart';
import 'package:neopbx/core/phone_systems/phone_system.dart';
import 'package:neopbx/core/phone_systems/phone_systems_repository.dart';
import 'package:neopbx/core/platform/browser_sign_in.dart';
import 'package:neopbx/core/platform/enrolment_platform.dart';
import 'package:neopbx/core/platform/install_key.dart';
import 'package:neopbx/core/platform/passkey_sign_in.dart';
import 'package:neopbx/core/storage/linux_secret_store.dart';
import 'package:neopbx/core/storage/stores.dart';
import 'package:neopbx/features/shell/home_shell.dart';
import 'package:neopbx/features/sign_in/provider_sign_in.dart';
import 'package:neopbx/features/sign_in/provider_step_up.dart';
import 'package:neopbx/features/sign_in/sign_in_controller.dart';

import 'package:neopbx/l10n/gen/app_localizations.dart';

import '../../../tool/src/fake_server.dart';
import '../../../tool/src/paths.dart';
import '../../support/harness.dart';
import '../../support/memory_install_key.dart';
import '../../support/refresh_server.dart';

/// Plays the system browser by following the fake server's redirect to the
/// custom-scheme return URL (preserving its `#fragment`).
class _FakeBrowser implements BrowserSignInCancel {
  Uri? opened;
  bool cancels = false;
  bool hangForever = false;
  Completer<Uri?>? _waiting;
  Uri? Function(Uri redirect)? tamper;

  /// Thrown instead of opening the page: no browser, or the computer's
  /// browser wait that ran out.
  Object? fails;

  @override
  Future<Uri?> authenticate(Uri start) async {
    opened = start;
    if (fails case final e?) throw e;
    if (hangForever) return (_waiting = Completer<Uri?>()).future;
    if (cancels) return null;
    final client = HttpClient();
    try {
      final request = await client.getUrl(start);
      request.followRedirects = false;
      final response = await request.close();
      await response.drain<void>();
      final location = response.headers.value(HttpHeaders.locationHeader);
      if (location == null) return null;
      final uri = Uri.parse(location);
      return tamper == null ? uri : tamper!(uri);
    } finally {
      client.close();
    }
  }

  @override
  void cancel() => _waiting?.complete(null);
}

class _FakePasskey implements PasskeySignIn {
  Map<String, Object?>? lastRequest;
  bool cancel = false;
  PasskeyFailure? throwFailure;

  @override
  Future<Map<String, Object?>?> getAssertion(Map<String, Object?> requestOptions) async {
    lastRequest = requestOptions;
    if (throwFailure != null) throw PasskeyException(throwFailure!);
    if (cancel) return null;
    return {
      'id': 'cred-1',
      'rawId': 'cred-1',
      'type': 'public-key',
      'response': {
        'clientDataJSON': 'Y2xpZW50LWRhdGE',
        'authenticatorData': 'YXV0aC1kYXRh',
        'signature': 'c2lnbmF0dXJl',
        'userHandle': 'MQ',
      },
    };
  }
}

/// A computer whose keyring does not answer.
class _NoKeyring implements SecretStore {
  @override
  Future<String?> read(String key) async => throw const SecretStoreException(SecretStoreFailure.noKeyring);

  @override
  Future<void> write(String key, String value) async => throw const SecretStoreException(SecretStoreFailure.noKeyring);

  @override
  Future<void> delete(String key) async => throw const SecretStoreException(SecretStoreFailure.noKeyring);
}

/// A phone's store whose read fails (a keystore after a backup restore).
class _BrokenRead extends MemorySecretStore {
  @override
  Future<String?> read(String key) async => throw StateError('keystore');
}

/// A keyring whose writes of a session can be held, and whose deletes it
/// can refuse (a dismissed unlock prompt).
class _Keyring extends MemorySecretStore {
  Completer<void>? holdWrites;
  bool refuseDeletes = false;
  bool refuseWrites = false;
  int heldWrites = 0;

  /// Reads of a session wait for this: an unlock prompt nobody has answered yet.
  Completer<void>? holdReads;

  /// Only the next read of a session waits for this.
  Completer<void>? holdNextRead;

  /// Reads of a session fail: a dismissed unlock prompt.
  bool refuseReads = false;

  /// The keyring is missing or stays locked, as Linux says it.
  bool locked = false;

  @override
  Future<String?> read(String key) async {
    if (locked) throw const SecretStoreException(SecretStoreFailure.locked);
    if (key.startsWith('session.')) {
      if (refuseReads) throw StateError('unlock prompt dismissed');
      final next = holdNextRead;
      holdNextRead = null;
      await next?.future;
      await holdReads?.future;
    }
    return super.read(key);
  }

  @override
  Future<void> write(String key, String value) async {
    if (locked) throw const SecretStoreException(SecretStoreFailure.locked);
    final hold = holdWrites;
    if (hold != null && key.startsWith('session.')) {
      heldWrites++;
      await hold.future;
    }
    if (refuseWrites && key.startsWith('session.')) throw StateError('unlock prompt dismissed');
    await super.write(key, value);
  }

  @override
  Future<void> delete(String key) async {
    if (refuseDeletes && key.startsWith('session.')) throw StateError('unlock prompt dismissed');
    await super.delete(key);
  }
}

/// Install keys whose making can be held.
class _SlowKeys extends MemoryInstallKeyStore {
  _SlowKeys({super.deviceLabel});

  Completer<void>? hold;
  int making = 0;

  @override
  Future<InstallPublicKey> ensureKey(String keyId) async {
    making++;
    await hold?.future;
    return super.ensureKey(keyId);
  }
}

/// Waits until [done] holds, a short while at most.
Future<void> _until(bool Function() done) async {
  for (var i = 0; i < 500 && !done(); i++) {
    await Future<void>.delayed(const Duration(milliseconds: 10));
  }
  expect(done(), isTrue);
}

void main() {
  late FakeNeoPbx server;
  late String url;
  late ProviderContainer container;
  late _Keyring secrets;
  late _SlowKeys keys;
  late _FakeBrowser browser;
  late ProviderSubscription<SignInState> signInListener;
  late _FakePasskey passkey;
  late FakeEnrolmentPlatform enrolment;

  setUp(() async {
    HttpOverrides.global = null;
    server = FakeNeoPbx(goldenDir: goldenCasesDir);
    url = (await server.start()).toString();
    secrets = _Keyring();
    keys = _SlowKeys();
    browser = _FakeBrowser();
    passkey = _FakePasskey();
    enrolment = FakeEnrolmentPlatform();
    container = ProviderContainer(
      retry: (_, _) => null,
      overrides: [
        appConfigProvider.overrideWithValue(const AppConfig(allowPlainHttp: true)),
        secretStoreProvider.overrideWithValue(secrets),
        preferencesProvider.overrideWithValue(MemoryPreferencesStore()),
        installKeyStoreProvider.overrideWithValue(keys),
        sessionRefreshLockProvider.overrideWithValue(MemorySessionRefreshLock()),
        browserSignInProvider.overrideWithValue(browser),
        passkeySignInProvider.overrideWithValue(passkey),
        enrolmentPlatformProvider.overrideWithValue(enrolment),
      ],
    );
    signInListener = container.listen(signInProvider, (_, _) {});
  });
  tearDown(() async {
    await enrolment.dispose();
    container.dispose();
    await server.close();
  });

  SignInFlow flow() => container.read(signInProvider.notifier);
  SignInState state() => container.read(signInProvider);

  test('discovery runs first without cookies or key creation and exposes only offered methods', () async {
    server.passwordSignIn = false;
    server.passkeySignIn = true;
    server.passkeyPlatforms = const ['desktop']; // non-matching on iOS/Android, matching on Linux test runner
    await flow().checkAddress(url);
    expect(state().step, SignInStep.password);
    expect(state().version, '0.0.0-fake');
    expect(state().passwordEnabled, isFalse);
    expect(state().providers.single.name, 'Fernhill Login');
    expect(server.requests, ['GET /api/app/discovery']);
    expect(server.sawCookieOnAppRequest, isFalse);
    expect(keys.keyIds, isEmpty, reason: 'install key is created on first sign-in use, not discovery');
  });

  test('discovery hides providers when server offers no return URL this app handles', () async {
    server.returnUrls = const ['https://pbx.example.com/app/return'];
    await flow().checkAddress(url);
    expect(state().step, SignInStep.password);
    expect(state().providers, isEmpty);
  });

  test('a NeoPBX server too old for app sessions reports serverTooOld without falling back to cookies', () async {
    server.oldServer = true;
    await flow().checkAddress(url);
    expect(state().step, SignInStep.address);
    expect(state().problem, SignInProblem.serverTooOld);
    expect(server.requests, ['GET /api/app/discovery', 'GET /api/health']);
    expect(server.requests, isNot(contains('GET /api/auth/sign-in-options')));
    expect(server.requests, isNot(contains('POST /api/auth/login')));
    expect(secrets.values, isEmpty);
  });

  test('a server requiring a newer app protocol reports appTooOld', () async {
    server.minimumAppVersion = 2;
    await flow().checkAddress(url);
    expect(state().step, SignInStep.address);
    expect(state().problem, SignInProblem.appTooOld);
  });

  test('an address without a NeoPBX, or none at all, is said so', () async {
    await flow().checkAddress('');
    expect(state().problem, SignInProblem.addressEmpty);
    await flow().checkAddress('http://127.0.0.1:1');
    expect(state().problem, SignInProblem.network);
    await flow().checkAddress('$url/elsewhere');
    expect(state().step, SignInStep.password, reason: 'a path is dropped, the server is the same');
  });

  test('plain http is refused when the build does not allow it', () async {
    final strict = ProviderContainer(
      overrides: [
        secretStoreProvider.overrideWithValue(MemorySecretStore()),
        preferencesProvider.overrideWithValue(MemoryPreferencesStore()),
        installKeyStoreProvider.overrideWithValue(MemoryInstallKeyStore()),
      ],
    );
    addTearDown(strict.dispose);
    strict.listen(signInProvider, (_, _) {});
    await strict.read(signInProvider.notifier).checkAddress(url);
    expect(strict.read(signInProvider).problem, SignInProblem.plainHttp);
    expect(server.requests, isEmpty);
  });

  test('password sign-in uses /api/app/sign-in/password with DPoP and stores token pair without cookies', () async {
    await flow().checkAddress(url);
    await flow().signIn('e2e_owner', server.password);
    expect(state().step, SignInStep.done);
    expect(server.requests, contains('POST /api/app/sign-in/password'));
    expect(server.requests, isNot(contains('POST /api/auth/login')));
    expect(server.sawCookieOnAppRequest, isFalse);

    final systems = container.read(phoneSystemsProvider).value!;
    final s = systems.active!;
    expect(s.name, 'Fernhill IT head office');
    expect(s.displayName, 'Clara Fernhill');
    expect(s.extension, '200');
    expect(s.signedIn, isTrue);
    expect(s.installKeyId, isNotEmpty);
    expect(await keys.hasKey(s.installKeyId), isTrue);

    final rawSecret = await secrets.read(s.sessionKey);
    expect(rawSecret, isNotNull);
    final creds = AppSessionCredentials.decode(rawSecret);
    expect(creds, isNotNull);
    expect(creds!.keyId, s.installKeyId);
    expect(creds.accessToken, startsWith('at_'));
    expect(creds.refreshToken, startsWith('rt_'));
    expect(rawSecret, isNot(contains('neopbx.sid')));
  });

  test('a computer without a keyring is told so before the password, and nothing is sent', () async {
    final noKeyring = ProviderContainer(
      retry: (_, _) => null,
      overrides: [
        appConfigProvider.overrideWithValue(const AppConfig(allowPlainHttp: true)),
        secretStoreProvider.overrideWithValue(_NoKeyring()),
        preferencesProvider.overrideWithValue(MemoryPreferencesStore()),
        installKeyStoreProvider.overrideWithValue(keys),
        sessionRefreshLockProvider.overrideWithValue(MemorySessionRefreshLock()),
      ],
    );
    addTearDown(noKeyring.dispose);
    noKeyring.listen(signInProvider, (_, _) {});
    await noKeyring.read(signInProvider.notifier).checkAddress(url);
    expect(noKeyring.read(signInProvider).problem, SignInProblem.noKeyring);
    expect(noKeyring.read(signInProvider).step, SignInStep.address);
    expect(server.requests, isEmpty);
  });

  test('a phone store that fails to read does not stop the address check', () async {
    final broken = ProviderContainer(
      retry: (_, _) => null,
      overrides: [
        appConfigProvider.overrideWithValue(const AppConfig(allowPlainHttp: true)),
        secretStoreProvider.overrideWithValue(_BrokenRead()),
        preferencesProvider.overrideWithValue(MemoryPreferencesStore()),
        installKeyStoreProvider.overrideWithValue(keys),
        sessionRefreshLockProvider.overrideWithValue(MemorySessionRefreshLock()),
      ],
    );
    addTearDown(broken.dispose);
    broken.listen(signInProvider, (_, _) {});
    await broken.read(signInProvider.notifier).checkAddress(url);
    expect(broken.read(signInProvider).problem, isNull);
    expect(server.requests, isNotEmpty);
  });

  test('on a computer the install signs in as a desktop, with the identity provider offered', () async {
    debugDefaultTargetPlatformOverride = TargetPlatform.linux;
    addTearDown(() => debugDefaultTargetPlatformOverride = null);
    await flow().checkAddress(url);
    expect(state().providers.single.name, 'Fernhill Login');
    await flow().signIn('e2e_owner', server.password);
    expect(state().step, SignInStep.done);
    expect(server.appSessionKinds, ['desktop']);
  });

  test('on a phone the install signs in as a mobile', () async {
    await flow().checkAddress(url);
    expect(state().providers, isNotEmpty);
    await flow().signIn('e2e_owner', server.password);
    expect(server.appSessionKinds, ['mobile']);
  });

  test(
    'a wrong password shows the server sentence, stores nothing, and abandoning cleans up the pending key',
    () async {
      await flow().checkAddress(url);
      await flow().signIn('e2e_owner', 'wrong');
      expect(state().problem, SignInProblem.refused);
      expect(state().serverMessage, 'Wrong username or password.');
      expect(secrets.values, isEmpty);
      expect(keys.keyIds, isNotEmpty);

      flow().otherAddress();
      await Future<void>.delayed(const Duration(milliseconds: 10));
      expect(keys.keyIds, isEmpty, reason: 'uncommitted install key is removed when leaving sign-in');
    },
  );

  test('account requiring second-factor enrolment shows mustEnrol and stores nothing', () async {
    await flow().checkAddress(url);
    await flow().signIn('e2e_must_enrol', server.password);
    expect(state().problem, SignInProblem.mustEnrol);
    expect(secrets.values, isEmpty);
  });

  test('second factor uses /api/app/sign-in/second-factor bound to the same install key', () async {
    await flow().checkAddress(url);
    await flow().signIn('e2e_second_factor', server.password);
    expect(state().step, SignInStep.secondFactor);
    expect(state().methods, ['totp', 'recovery_code']);

    await flow().submitCode('000000');
    expect(state().step, SignInStep.secondFactor);
    expect(state().problem, SignInProblem.refused);
    expect(state().serverMessage, 'The code is wrong or was used already.');

    flow().useRecovery(true);
    await flow().submitCode(server.recoveryCode);
    expect(state().step, SignInStep.done);
    expect(
      server.requests,
      containsAllInOrder(['POST /api/app/sign-in/password', 'POST /api/app/sign-in/second-factor']),
    );
    expect(server.sawCookieOnAppRequest, isFalse);

    final active = container.read(phoneSystemsProvider).value!.active!;
    expect(active.signedIn, isTrue);
    expect(active.username, 'e2e_second_factor');
    expect(active.displayName, 'Ada Kim');
  });

  test('signing out ends the app session on the server, deletes its key, and signing in again keeps the id', () async {
    await flow().checkAddress(url);
    await flow().signIn('e2e_owner', server.password);
    final first = container.read(phoneSystemsProvider).value!.active!;
    final firstKeyId = first.installKeyId;
    final firstSessionId = server.activeAppSessionIds.single;

    await container.read(phoneSystemsProvider.notifier).signOut(first.id);
    expect(server.requests, contains('DELETE /api/me/app-sessions/$firstSessionId'));
    expect(server.activeAppSessionIds, isEmpty);
    expect(await keys.hasKey(firstKeyId), isFalse);
    expect(container.read(phoneSystemsProvider).value!.active!.signedIn, isFalse);

    container.invalidate(signInProvider);
    container.listen(signInProvider, (_, _) {});
    await flow().resume(first.id);
    expect(state().username, 'e2e_owner');
    await flow().signIn('e2e_owner', server.password);

    final systems = container.read(phoneSystemsProvider).value!.systems;
    expect(systems, hasLength(1));
    expect(systems.single.id, first.id);
    expect(systems.single.signedIn, isTrue);
    expect(systems.single.installKeyId, isNot(firstKeyId));
    expect(await keys.hasKey(systems.single.installKeyId), isTrue);
  });

  test('identity provider signs in via /api/app/sign-in/provider/start and exchange with PKCE and fragment', () async {
    await flow().checkAddress(url);
    await flow().provider(state().providers.single);
    expect(state().step, SignInStep.done);
    expect(browser.opened?.path, '/api/app/sign-in/provider/browser');
    expect(browser.opened?.queryParameters['ticket'], isNotEmpty);
    expect(
      server.requests,
      containsAllInOrder([
        'GET /api/app/discovery',
        'POST /api/app/sign-in/provider/start',
        'GET /api/app/sign-in/provider/browser',
        'POST /api/app/sign-in/provider/exchange',
      ]),
    );
    expect(server.sawCookieOnAppRequest, isFalse);

    final active = container.read(phoneSystemsProvider).value!.active!;
    expect(active.signedIn, isTrue);
    expect(active.displayName, 'Clara Fernhill');
    expect(AppSessionCredentials.decode(await secrets.read(active.sessionKey)), isNotNull);
  });

  test("a sign-in that waits in the computer's browser can be given up in the app (#779)", () async {
    browser.hangForever = true;
    await flow().checkAddress(url);
    final waiting = flow().provider(state().providers.single);
    await _until(() => browser.opened != null);
    expect((state().busy, state().inBrowser), (true, true));
    // The person closed the browser's window, which tells the app nothing
    flow().cancelBrowser();
    await waiting;
    expect((state().step, state().busy, state().inBrowser, state().problem), (SignInStep.password, false, false, null));
    expect(server.requests.where((r) => r.contains('/exchange')), isEmpty);
  });

  test('identity provider cancel leaves the screen ready without an error or exchange call', () async {
    await flow().checkAddress(url);
    browser.cancels = true;
    await flow().provider(state().providers.single);
    expect(state().step, SignInStep.password);
    expect(state().problem, isNull);
    expect(server.requests, isNot(contains('POST /api/app/sign-in/provider/exchange')));
    expect(secrets.values, isEmpty);
  });

  test(
    'identity provider confirmation page shows recognizable install name and treats sign_in_cancelled as cancel',
    () async {
      keys = _SlowKeys(deviceLabel: 'NeoPBX on Pixel 9');
      container = ProviderContainer(
        overrides: [
          appConfigProvider.overrideWithValue(const AppConfig(allowPlainHttp: true)),
          secretStoreProvider.overrideWithValue(secrets),
          preferencesProvider.overrideWithValue(MemoryPreferencesStore()),
          installKeyStoreProvider.overrideWithValue(keys),
          browserSignInProvider.overrideWithValue(browser),
          passkeySignInProvider.overrideWithValue(passkey),
          enrolmentPlatformProvider.overrideWithValue(enrolment),
        ],
      );
      addTearDown(container.dispose);
      container.listen(signInProvider, (_, _) {});

      await flow().checkAddress(url);

      // Server confirmation page Cancel returns #error=sign_in_cancelled&state=...:
      // treated as person cancelling (no error banner, no exchange call).
      server.providerBrowserError = 'sign_in_cancelled';
      await flow().provider(state().providers.single);
      expect(server.lastProviderInstallName, 'NeoPBX on Pixel 9');
      expect(state().step, SignInStep.password);
      expect(state().busy, isFalse);
      expect(state().problem, isNull);
      expect(server.requests, isNot(contains('POST /api/app/sign-in/provider/exchange')));
      expect(secrets.values, isEmpty);

      // Forged state with error=sign_in_cancelled is still rejected as a failure.
      browser.tamper = (u) => u.replace(fragment: 'error=sign_in_cancelled&state=forged');
      await flow().provider(state().providers.single);
      expect(state().problem, SignInProblem.providerFailed);
      browser.tamper = null;

      // Refusal tampered browser_url (another host, extra query param, fragment or userInfo)
      // is never opened in the system browser.
      for (final badUrl in [
        'https://evil.example/api/app/sign-in/provider/browser?ticket=t1',
        '$url/login?ticket=t1',
        '$url/api/app/sign-in/provider/browser',
        '$url/api/app/sign-in/provider/browser?ticket=t1&extra=1',
        '$url/api/app/sign-in/provider/browser?ticket=t1#frag',
      ]) {
        browser.opened = null;
        server.providerBrowserUrlOverride = badUrl;
        await flow().provider(state().providers.single);
        expect(browser.opened, isNull, reason: 'must not open $badUrl');
        expect(state().problem, SignInProblem.providerFailed);
      }

      // Approving on the confirmation page completes sign-in with the recognizable install name.
      server.providerBrowserUrlOverride = null;
      server.providerBrowserError = null;
      await flow().provider(state().providers.single);
      expect(state().step, SignInStep.done);
      expect(server.lastProviderInstallName, 'NeoPBX on Pixel 9');
    },
  );

  test('forged state, query return, duplicate fragment keys, wrong path or provider error skip exchange', () async {
    await flow().checkAddress(url);

    // Forged state in fragment.
    browser.tamper = (u) => u.replace(fragment: '${u.fragment.split('&').first}&state=forged');
    await flow().provider(state().providers.single);
    expect(state().problem, SignInProblem.providerFailed);
    expect(server.requests, isNot(contains('POST /api/app/sign-in/provider/exchange')));

    // Code passed in query instead of fragment.
    browser.tamper = (u) => Uri.parse('${u.scheme}:${u.path}?${u.fragment}');
    await flow().provider(state().providers.single);
    expect(state().problem, SignInProblem.providerFailed);
    expect(server.requests, isNot(contains('POST /api/app/sign-in/provider/exchange')));

    // Duplicate state key in fragment.
    browser.tamper = (u) => u.replace(fragment: '${u.fragment}&state=extra');
    await flow().provider(state().providers.single);
    expect(state().problem, SignInProblem.providerFailed);
    expect(server.requests, isNot(contains('POST /api/app/sign-in/provider/exchange')));

    // Wrong callback path.
    browser.tamper = (u) => u.replace(path: '/elsewhere');
    await flow().provider(state().providers.single);
    expect(state().problem, SignInProblem.providerFailed);
    expect(server.requests, isNot(contains('POST /api/app/sign-in/provider/exchange')));

    // Error fragment from server.
    browser.tamper = null;
    server.providerBrowserError = 'account_disabled';
    await flow().provider(state().providers.single);
    expect(state().problem, SignInProblem.providerFailed);
    expect(server.requests, isNot(contains('POST /api/app/sign-in/provider/exchange')));
    expect(secrets.values, isEmpty);
  });

  test('passkey sign-in checks platform availability, unwraps publicKey options, and stores DPoP session', () async {
    server.passkeySignIn = true;
    server.passkeyPlatforms = const ['ios']; // not the test runner's platform
    await flow().checkAddress(url);
    expect(state().passkeyEnabled, isFalse);

    server.passkeyPlatforms = const ['desktop', 'ios', 'android'];
    await flow().checkAddress(url);
    expect(state().passkeyEnabled, isTrue);

    await flow().passkey();
    expect(state().step, SignInStep.done);
    expect(passkey.lastRequest?['rpId'], '127.0.0.1');
    expect(passkey.lastRequest?['challenge'], isNotEmpty);
    expect(
      server.requests,
      containsAllInOrder(['POST /api/app/sign-in/passkey/options', 'POST /api/app/sign-in/passkey']),
    );
    expect(server.sawCookieOnAppRequest, isFalse);
    final active = container.read(phoneSystemsProvider).value!.active!;
    expect(active.signedIn, isTrue);
    expect(AppSessionCredentials.decode(await secrets.read(active.sessionKey)), isNotNull);
  });

  test('passkey cancel, no-credential, and server refusal store nothing and report cleanly', () async {
    server.passkeySignIn = true;
    server.passkeyPlatforms = const ['desktop', 'ios', 'android'];
    await flow().checkAddress(url);

    passkey.cancel = true;
    await flow().passkey();
    expect(state().step, SignInStep.password);
    expect(state().problem, isNull);
    expect(server.requests, isNot(contains('POST /api/app/sign-in/passkey')));

    passkey.cancel = false;
    passkey.throwFailure = PasskeyFailure.noCredential;
    await flow().passkey();
    expect(state().problem, SignInProblem.passkeyNoCredential);

    passkey.throwFailure = null;
    server.rejectPasskeyAssertion = true;
    await flow().passkey();
    expect(state().problem, SignInProblem.refused);
    expect(state().serverMessage, 'The passkey was not accepted.');
    expect(secrets.values, isEmpty);
  });

  test('extractPublicKeyRequestOptions binds rpId to expectedHost, rejects non-DNS hosts and strips extra keys', () {
    final unwrapped = extractPublicKeyRequestOptions({
      'publicKey': {
        'rpId': 'PBX.EXAMPLE',
        'challenge': 'abc123',
        'timeout': 300000,
        'userVerification': 'required',
        'extensions': {'prf': true},
        'untrustedExtra': 'ignored',
      },
    }, expectedHost: 'pbx.example');
    expect(unwrapped, {
      'rpId': 'pbx.example',
      'challenge': 'abc123',
      'timeout': 300000,
      'userVerification': 'required',
    });

    // Cross-origin relay / subdomain / parent-domain rpId mismatches are refused.
    expect(
      extractPublicKeyRequestOptions({
        'publicKey': {'rpId': 'pbx.victim.example', 'challenge': 'abc123'},
      }, expectedHost: 'evil.example'),
      isNull,
    );
    expect(
      extractPublicKeyRequestOptions({
        'publicKey': {'rpId': 'example.com', 'challenge': 'abc123'},
      }, expectedHost: 'evil.example.com'),
      isNull,
    );
    expect(
      extractPublicKeyRequestOptions({
        'publicKey': {'rpId': 'sub.pbx.example', 'challenge': 'abc123'},
      }, expectedHost: 'pbx.example'),
      isNull,
    );

    // IP literals and localhost are refused unless allowPlainHttp is true.
    expect(
      extractPublicKeyRequestOptions({
        'publicKey': {'rpId': '127.0.0.1', 'challenge': 'abc123'},
      }, expectedHost: '127.0.0.1'),
      isNull,
    );
    expect(
      extractPublicKeyRequestOptions({
        'publicKey': {'rpId': 'localhost', 'challenge': 'abc123'},
      }, expectedHost: 'localhost'),
      isNull,
    );
    expect(
      extractPublicKeyRequestOptions(
        {
          'publicKey': {'rpId': '127.0.0.1', 'challenge': 'abc123'},
        },
        expectedHost: '127.0.0.1',
        allowPlainHttp: true,
      ),
      {'rpId': '127.0.0.1', 'challenge': 'abc123'},
    );

    // Missing or malformed challenge / rpId.
    expect(
      extractPublicKeyRequestOptions({
        'publicKey': {'rpId': 'pbx.example'},
      }, expectedHost: 'pbx.example'),
      isNull,
    );
    expect(extractPublicKeyRequestOptions({'rpId': '', 'challenge': 'abc123'}, expectedHost: 'pbx.example'), isNull);
    expect(
      extractPublicKeyRequestOptions({
        'rpId': 'pbx.example',
        'challenge': 'not base64url!',
      }, expectedHost: 'pbx.example'),
      isNull,
    );
  });

  test('hostile server returning another relying party rpId is refused before calling platform passkey API', () async {
    server.passkeySignIn = true;
    server.passkeyPlatforms = const ['desktop', 'ios', 'android'];
    server.passkeyRpIdOverride = 'pbx.victim.example';
    await flow().checkAddress(url);
    expect(state().passkeyEnabled, isTrue);

    await flow().passkey();
    expect(state().step, SignInStep.password);
    expect(state().problem, SignInProblem.passkeyFailed);
    expect(passkey.lastRequest, isNull, reason: 'platform passkey sheet must never open for a mismatched rpId');
    expect(server.requests, isNot(contains('POST /api/app/sign-in/passkey')));
    expect(secrets.values, isEmpty);
  });

  test('QR code enrolment names the account from the server before key creation, then redeems via DPoP', () async {
    // A name in the link proves nothing: the app shows whose account the
    // server says the code signs in (#764).
    final link = server.mintEnrolmentLink(accountParam: 'Ben Schulz');
    enrolment.qrResult = link;
    await flow().scanQrCode();
    expect(state().step, SignInStep.enrolConfirm);
    expect(state().pendingEnrolment?.server.origin, url);
    expect(state().enrolAccount?.displayName, 'Clara Fernhill');
    expect(state().enrolAccount?.username, 'e2e_owner');
    expect(server.requests, [
      'POST /api/app/enrolment',
    ], reason: 'only whose account it is, before the person confirms');
    expect(keys.keyIds, isEmpty, reason: 'install key created only on confirm');

    await flow().confirmEnrolment();
    expect(state().step, SignInStep.done);
    expect(state().pendingEnrolment, isNull, reason: 'secret cleared from state after redemption');
    expect(server.requests, contains('POST /api/app/sign-in/enrolment'));
    expect(server.sawCookieOnAppRequest, isFalse);

    final active = container.read(phoneSystemsProvider).value!.active!;
    expect(active.signedIn, isTrue);
    expect(active.displayName, 'Clara Fernhill');
    expect(active.version, '0.0.0-fake');
    expect(AppSessionCredentials.decode(await secrets.read(active.sessionKey)), isNotNull);
  });

  test('a locked keyring is said before the setup code is spent, and the code works once it opens', () async {
    await flow().offerEnrolmentLink(server.mintEnrolmentLink());
    secrets.locked = true;
    await flow().confirmEnrolment();
    expect(state().problem, SignInProblem.noKeyring);
    expect(state().step, SignInStep.enrolConfirm);
    expect(server.requests, isNot(contains('POST /api/app/sign-in/enrolment')));

    secrets.locked = false;
    await flow().confirmEnrolment();
    expect(state().step, SignInStep.done);
  });

  test('a keyring that locks during the sign-in is named after a code, a passkey and a provider', () async {
    await flow().checkAddress(url);
    await flow().signIn('e2e_second_factor', server.password);
    expect(state().step, SignInStep.secondFactor);
    secrets.locked = true;
    await flow().submitCode(server.totpCode);
    expect(state().problem, SignInProblem.noKeyring);

    await flow().provider(state().providers.first);
    expect(state().problem, SignInProblem.noKeyring);
    await flow().passkey();
    expect(state().problem, SignInProblem.noKeyring);
  });

  test('cancelling enrolment confirmation uses nothing and clears the secret', () async {
    final link = server.mintEnrolmentLink();
    await flow().offerEnrolmentLink(link);
    expect(state().step, SignInStep.enrolConfirm);
    flow().cancelEnrolment();
    expect(state().step, SignInStep.address);
    expect(state().pendingEnrolment, isNull);
    expect(state().enrolAccount, isNull);
    expect(server.requests, ['POST /api/app/enrolment'], reason: 'asking whose account it is uses nothing');
    expect(keys.keyIds, isEmpty);
  });

  test('setup file import redeems cleanly and expired or reused codes report enrolExpired with key cleanup', () async {
    final link = server.mintEnrolmentLink();
    enrolment.fileResult = '$link\n';
    await flow().importSetupFile();
    expect(state().step, SignInStep.enrolConfirm);
    await flow().confirmEnrolment();
    expect(state().step, SignInStep.done);

    // Reusing the same spent link gets enrolExpired before any confirmation.
    container.invalidate(signInProvider);
    container.listen(signInProvider, (_, _) {});
    final keysBefore = Set<String>.from(keys.keyIds);
    await flow().offerEnrolmentLink(link);
    expect(state().step, SignInStep.address);
    expect(state().problem, SignInProblem.enrolExpired);
    expect(state().pendingEnrolment, isNull);
    expect(state().enrolAccount, isNull);
    expect(keys.keyIds, keysBefore);

    // Expired link also reports enrolExpired.
    final expired = server.mintEnrolmentLink(expired: true);
    await flow().offerEnrolmentLink(expired);
    expect(state().problem, SignInProblem.enrolExpired);
    expect(state().pendingEnrolment, isNull);

    // A code that ends between the question and the confirmation reports
    // enrolExpired and cleans up its pending key.
    final ending = server.mintEnrolmentLink(lifetime: const Duration(milliseconds: 400));
    await flow().offerEnrolmentLink(ending);
    expect(state().step, SignInStep.enrolConfirm);
    expect(state().existingEnrolAccount, 'Clara Fernhill');
    await Future<void>.delayed(const Duration(milliseconds: 500));
    await flow().confirmEnrolment();
    expect(state().step, SignInStep.address);
    expect(state().problem, SignInProblem.enrolExpired);
    expect(state().pendingEnrolment, isNull);
    expect(keys.keyIds, keysBefore, reason: 'failed enrolment cleans up its unused install key');
  });

  test('a setup link with bytes that are not UTF-8 is said to be invalid', () async {
    await flow().offerEnrolmentLink('neopbx://enrol#v=1&secret=%FF');
    expect(state().problem, SignInProblem.enrolInvalid);
  });

  test('camera permission denial and unavailable camera report plain problems without crashing', () async {
    enrolment.qrError = EnrolmentPlatformFailure.cameraDenied;
    await flow().scanQrCode();
    expect(state().problem, SignInProblem.cameraDenied);
    expect(server.requests, isEmpty);

    enrolment.qrError = EnrolmentPlatformFailure.cameraUnavailable;
    await flow().scanQrCode();
    expect(state().problem, SignInProblem.cameraUnavailable);
  });

  test('signed-in app connection fetches calling device credentials from POST /api/app/sip-credentials', () async {
    await flow().checkAddress(url);
    await flow().signIn('e2e_owner', server.password);
    expect(state().step, SignInStep.done);

    final conn = await container.read(activeConnectionProvider.future);
    expect(conn, isNotNull);
    final creds = await conn!.api.issueAppSIPCredentials();
    expect(creds.deviceId, startsWith('dev-'));
    expect(creds.clientKind, 'mobile');
    expect(creds.socketPath, '/ws/sip');
    expect(creds.extension, '200');
    expect(creds.username, 'dev-${creds.deviceId}');
    expect(server.requests, contains('POST /api/app/sip-credentials'));
    expect(server.sawCookieOnAppRequest, isFalse);
  });

  test('re-signing into an existing phone system refuses an enrolment QR or link pointing at another host', () async {
    await flow().checkAddress(url);
    await flow().signIn('e2e_owner', server.password);
    final existing = container.read(phoneSystemsProvider).value!.active!;
    await container.read(phoneSystemsProvider.notifier).signOut(existing.id);

    container.invalidate(signInProvider);
    container.listen(signInProvider, (_, _) {});
    await flow().resume(existing.id);
    server.requests.clear();

    // Offer a link pointing at a different NeoPBX host while resumed on existing.id.
    const otherHostLink =
        'neopbx://enrol#v=1&server=https%3A%2F%2Fattacker.example&secret=s3cr3t_token_value_1234567890';
    await flow().offerEnrolmentLink(otherHostLink);
    expect(state().step, SignInStep.address);
    expect(state().problem, SignInProblem.enrolInvalid);
    expect(state().pendingEnrolment, isNull);
    expect(server.requests, isEmpty);
    expect(container.read(phoneSystemsProvider).value!.byId(existing.id)!.address.origin, url);
  });

  test('another address typed while signing in again adds a phone system and leaves the first alone', () async {
    await flow().checkAddress(url);
    await flow().signIn('e2e_owner', server.password);
    final first = container.read(phoneSystemsProvider).value!.active!;
    await container.read(phoneSystemsProvider.notifier).signOut(first.id);

    container.invalidate(signInProvider);
    container.listen(signInProvider, (_, _) {});
    await flow().resume(first.id);
    await flow().checkAddress(url.replaceFirst('127.0.0.1', 'localhost'));
    await flow().signIn('e2e_owner', server.password);

    final systems = container.read(phoneSystemsProvider).value!;
    expect(systems.systems, hasLength(2));
    expect(systems.byId(first.id)!.address, first.address);
    expect(systems.active!.address.uri.host, 'localhost');
  });

  test('ProviderSignIn times out cleanly when an external browser session never returns', () async {
    browser.hangForever = true;
    final address = ServerAddress.parse(url, allowPlainHttp: true).$1!;
    await keys.ensureKey('k_timeout');
    final factory = container.read(connectionFactoryProvider) as HttpConnectionFactory;
    final pubConn = factory.connectPublic(
      address: address,
      proofBuilder: DpopProofBuilder(keyStore: keys, keyId: 'k_timeout'),
    );
    addTearDown(pubConn.close);

    final res = await ProviderSignIn(browser, browserTimeout: const Duration(milliseconds: 30)).run(
      pubConn,
      providerId: '1',
      returnUrl: 'org.neopbx.app:/sign-in',
      install: const AppInstall(name: 'NeoPBX on Test', kind: 'mobile'),
    );
    expect(res.outcome, ProviderOutcome.failed);
    expect(res.errorCode, 'sign_in_ended');
  });

  test('a signed-in app steps up through the identity provider in the system browser, with its reasons', () async {
    await flow().checkAddress(url);
    await flow().provider(state().providers.single);
    expect(state().step, SignInStep.done);
    final conn = (await container.read(activeConnectionProvider.future))!;
    final stepUp = ProviderStepUp(browser);

    final ok = await stepUp.run(conn);
    expect(ok.outcome, ProviderStepUpOutcome.confirmed);
    expect(browser.opened?.path, '/api/app/step-up/provider/browser');
    expect(server.steppedUpAppSessions, hasLength(1));
    expect(
      server.requests,
      containsAllInOrder([
        'POST /api/app/step-up/provider/start',
        'GET /api/app/step-up/provider/browser',
        'POST /api/app/step-up',
      ]),
    );
    expect(server.sawCookieOnAppRequest, isFalse);

    for (final (code, reason) in const [
      ('not_signed_in_again', ProviderStepUpReason.notSignedInAgain),
      ('other_person', ProviderStepUpReason.otherPerson),
      ('too_late', ProviderStepUpReason.tooLate),
      ('no_sign_in_time', ProviderStepUpReason.noSignInTime),
      ('unavailable', ProviderStepUpReason.unavailable),
      ('signed_out', ProviderStepUpReason.signedOut),
      ('refused', ProviderStepUpReason.refused),
      ('something_new', ProviderStepUpReason.refused),
    ]) {
      server.stepUpBrowserError = code;
      final res = await stepUp.run(conn);
      expect(res.outcome, ProviderStepUpOutcome.failed, reason: code);
      expect(res.reason, reason, reason: code);
    }
    server.stepUpBrowserError = null;
    expect(server.steppedUpAppSessions, hasLength(1));

    browser.cancels = true;
    expect((await stepUp.run(conn)).outcome, ProviderStepUpOutcome.cancelled);
    browser.cancels = false;

    // No browser could open the page; the computer's browser wait ran out (#1422)
    browser.fails = const NoBrowserException();
    expect((await stepUp.run(conn)).reason, ProviderStepUpReason.noBrowser);
    browser.fails = TimeoutException('waited');
    final late = await stepUp.run(conn);
    expect((late.outcome, late.reason), (ProviderStepUpOutcome.failed, ProviderStepUpReason.tooLate));
    browser.fails = null;

    // An answer with another state is not this step-up's: the code is not handed in
    browser.tamper = (u) =>
        u.replace(fragment: u.fragment.replaceFirst(RegExp('state=[^&]*'), 'state=someone-elses-state-value'));
    final tampered = await stepUp.run(conn);
    expect(tampered.outcome, ProviderStepUpOutcome.failed);
    expect(server.steppedUpAppSessions, hasLength(1));
    browser.tamper = null;
  });

  test('a sign-out still waiting for the server leaves alone the sign-in made in the meantime (#1191)', () async {
    await flow().checkAddress(url);
    await flow().signIn('e2e_owner', server.password);
    final first = container.read(phoneSystemsProvider).value!.active!;
    final firstSession = server.activeAppSessionIds.single;

    final release = Completer<void>();
    server.holds['DELETE /api/me/app-sessions/'] = release.future;
    final signingOut = container.read(phoneSystemsProvider.notifier).signOut(first.id);
    await _until(() => server.requests.contains('DELETE /api/me/app-sessions/$firstSession'));

    // Signed in again while the server has not answered the sign-out yet.
    container.invalidate(signInProvider);
    container.listen(signInProvider, (_, _) {});
    await flow().checkAddress(url);
    await flow().signIn('e2e_owner', server.password);
    final second = container.read(phoneSystemsProvider).value!.active!;
    expect(second.id, first.id);
    expect(second.installKeyId, isNot(first.installKeyId));

    release.complete();
    await signingOut;
    final now = container.read(phoneSystemsProvider).value!.active!;
    expect(now.signedIn, isTrue, reason: 'the old sign-out ended only its own session');
    expect(now.installKeyId, second.installKeyId);
    expect(await keys.hasKey(second.installKeyId), isTrue);
    expect(await keys.hasKey(first.installKeyId), isFalse);
    final stored = AppSessionCredentials.decode(await secrets.read(now.sessionKey))!;
    expect(stored.keyId, second.installKeyId);
    expect(server.activeAppSessionIds, isNot(contains(firstSession)));
    expect(await container.read(connectionProvider(now.id).future), isNotNull);
  });

  test('a sign-in that waits for the keyring goes into the list as it is when it lands', () async {
    await flow().checkAddress(url);
    await flow().signIn('e2e_owner', server.password);
    final systems = container.read(phoneSystemsProvider.notifier);
    final first = container.read(phoneSystemsProvider).value!.active!;
    final lab = PhoneSystem(
      id: 'lab',
      address: ServerAddress.parse('pbx.lab.fernhill.example').$1!,
      name: 'Fernhill IT lab',
      signedIn: true,
    );
    await systems.addAppSession(lab, testAppSession(systemId: 'lab', sessionId: 'sess-lab'));
    await systems.markSignedOut('lab');

    secrets.holdWrites = Completer<void>();
    container.invalidate(signInProvider);
    container.listen(signInProvider, (_, _) {});
    await flow().checkAddress(url);
    final signingIn = flow().signIn('e2e_owner', server.password);
    await _until(() => secrets.heldWrites > 0);

    // Removed while the sign-in waits for the keyring.
    await systems.remove('lab');
    secrets.holdWrites!.complete();
    secrets.holdWrites = null;
    await signingIn;

    final now = container.read(phoneSystemsProvider).value!;
    expect(now.systems.map((s) => s.id), [first.id]);
    expect(now.active!.signedIn, isTrue);
  });

  test('a sign-out whose delete the keyring refuses: signed out, said at the system, deleted on the retry', () async {
    await flow().checkAddress(url);
    await flow().signIn('e2e_owner', server.password);
    final first = container.read(phoneSystemsProvider).value!.active!;
    container.listen(sessionDeleteFailuresProvider, (_, _) {});

    secrets.refuseDeletes = true;
    await container.read(phoneSystemsProvider.notifier).signOut(first.id);
    final now = container.read(phoneSystemsProvider).value!.active!;
    expect(now.signedIn, isFalse);
    expect(server.activeAppSessionIds, isEmpty);
    expect(container.read(sessionDeleteFailuresProvider), {first.id});
    expect(await container.read(phoneSystemsRepositoryProvider).appSession(now), isNull);
    expect(await container.read(connectionProvider(now.id).future), isNull);
    expect(await secrets.read(now.sessionKey), isNotNull, reason: 'still in the keyring');

    secrets.refuseDeletes = false;
    await container.read(phoneSystemsRepositoryProvider).retryDeletes();
    expect(await secrets.read(now.sessionKey), isNull);
    expect(container.read(sessionDeleteFailuresProvider), isEmpty);
  });

  test('leaving the sign-in while the keyring holds its write deletes nothing the phone systems then commit', () async {
    await flow().checkAddress(url);
    secrets.holdWrites = Completer<void>();
    final signingIn = flow().signIn('e2e_owner', server.password);
    await _until(() => secrets.heldWrites > 0);
    final keyId = keys.keyIds.single;

    // The person closes the sign-in screen while the keyring asks.
    signInListener.close();
    await pumpEventQueue();
    secrets.holdWrites!.complete();
    secrets.holdWrites = null;
    await signingIn.then((_) {}, onError: (Object _) {});
    await pumpEventQueue();

    final now = container.read(phoneSystemsProvider).value!.active!;
    expect(now.signedIn, isTrue);
    expect(now.installKeyId, keyId);
    expect(await keys.hasKey(keyId), isTrue, reason: 'the stored sign-in keeps its install key');
  });

  test('an install key made for a sign-in the person already left is deleted', () async {
    await flow().checkAddress(url);
    keys.hold = Completer<void>();
    final signingIn = flow().signIn('e2e_owner', server.password);
    await _until(() => keys.making > 0);

    // The person leaves the sign-in while the key is being made: the
    // screen goes, and with it the flow.
    signInListener.close();
    await pumpEventQueue();
    keys.hold!.complete();
    await signingIn;
    await pumpEventQueue();
    expect(keys.keyIds, isEmpty);
    expect(server.requests, isNot(contains('POST /api/app/sign-in/password')));
  });

  group('on a computer, a renewed pair the keyring refused (#1189)', () {
    late Directory appDir;
    late MemoryPreferencesStore prefs;

    setUp(() {
      debugDefaultTargetPlatformOverride = TargetPlatform.linux;
      appDir = Directory.systemTemp.createTempSync('neopbx-app');
      prefs = MemoryPreferencesStore();
    });
    tearDown(() {
      debugDefaultTargetPlatformOverride = null;
      appDir.deleteSync(recursive: true);
    });

    /// The desktop app as it starts, with its own folder for the notes.
    ProviderContainer start() {
      final c = ProviderContainer(
        retry: (_, _) => null,
        overrides: [
          appConfigProvider.overrideWithValue(const AppConfig(allowPlainHttp: true)),
          secretStoreProvider.overrideWithValue(secrets),
          preferencesProvider.overrideWithValue(prefs),
          installKeyStoreProvider.overrideWithValue(keys),
          sessionRefreshLockProvider.overrideWithValue(MemorySessionRefreshLock()),
          desktopAppDirectoryProvider.overrideWithValue(appDir.path),
          browserSignInProvider.overrideWithValue(browser),
          passkeySignInProvider.overrideWithValue(passkey),
          enrolmentPlatformProvider.overrideWithValue(enrolment),
        ],
      );
      addTearDown(c.dispose);
      c.listen(signInProvider, (_, _) {});
      return c;
    }

    Directory notesDir() => Directory('${appDir.path}${Platform.pathSeparator}session-notes');
    int refreshes() => server.requests.where((r) => r == 'POST /api/app/refresh').length;

    /// Signs in to the fake server and adds a second account; renews the
    /// first while the keyring refuses the new pair, uses the new pair when
    /// [used]; the app ends.
    Future<(PhoneSystem, AppSessionCredentials, String?)> renewThenEnd({bool used = false}) async {
      final c = start();
      await c.read(signInProvider.notifier).checkAddress(url);
      await c.read(signInProvider.notifier).signIn('e2e_owner', server.password);
      final first = c.read(phoneSystemsProvider).value!.active!;
      final lab = PhoneSystem(
        id: 'lab',
        address: ServerAddress.parse('pbx.lab.fernhill.example').$1!,
        name: 'Fernhill IT lab',
        signedIn: true,
      );
      await c
          .read(phoneSystemsProvider.notifier)
          .addAppSession(lab, testAppSession(systemId: 'lab', sessionId: 'sess-lab'));
      await c.read(phoneSystemsProvider.notifier).setActive(first.id);
      final labStored = await secrets.read(lab.sessionKey);
      final onDisk = AppSessionCredentials.decode(await secrets.read(first.sessionKey))!;

      final connection = (await c.read(connectionProvider(first.id).future))!;
      secrets.refuseWrites = true; // the unlock prompt is dismissed
      final renewed = await (connection.caller as AppApiCaller).sessionManager.refresh();
      expect(renewed.refreshToken, isNot(onDisk.refreshToken));
      expect(AppSessionCredentials.decode(await secrets.read(first.sessionKey))!.refreshToken, onDisk.refreshToken);

      // On disk: the spent token's hash, never the token.
      final files = notesDir().listSync().whereType<File>().toList();
      expect(files, hasLength(1));
      final bytes = files.single.readAsStringSync();
      // The hash, when it went out, one request, renewed: `<hash> <ms> 1 s`.
      expect(bytes, matches(RegExp('^${spentTokenHash(onDisk.refreshToken)} \\d+ 1 s\n\$')));
      expect(bytes, isNot(contains(onDisk.refreshToken)));
      if (used) await connection.caller.json('GET', '/api/me/app-sessions');
      c.dispose(); // the app quits before the keyring opens
      // It starts again two minutes later, once the proof sent is stale.
      for (final f in notesDir().listSync().whereType<File>()) {
        f.writeAsStringSync(ageSpentNoteLines(f.readAsStringSync(), const Duration(minutes: 2)));
      }
      return (first, onDisk, labStored);
    }

    Future<void> untilSignedOut(ProviderContainer c, String id) async {
      for (var i = 0; i < 200 && (c.read(phoneSystemsProvider).value?.byId(id)?.signedIn ?? true); i++) {
        await Future<void>.delayed(const Duration(milliseconds: 10));
      }
    }

    test(
      'the next start sends the noted token again: the unused pair is replaced and the note dropped (#1832)',
      () async {
        final (first, onDisk, _) = await renewThenEnd();
        secrets.refuseWrites = false;
        final sent = refreshes();

        final c = start();
        final connection = (await c.read(connectionProvider(first.id).future))!;
        final renewed = await (connection.caller as AppApiCaller).sessionManager.refresh();

        expect(refreshes(), sent + 1, reason: 'the noted token went out again');
        expect(renewed.refreshToken, isNot(onDisk.refreshToken));
        expect(AppSessionCredentials.decode(await secrets.read(first.sessionKey))!.refreshToken, renewed.refreshToken);
        expect(c.read(phoneSystemsProvider).value!.byId(first.id)!.signedIn, isTrue);
        expect(notesDir().listSync().whereType<File>(), isEmpty, reason: 'the pair is stored, the note dropped');
      },
    );

    test('the lost pair was used: the next start signs out with the storage reason and cleans up', () async {
      final (first, _, labStored) = await renewThenEnd(used: true);
      secrets.refuseWrites = false;

      final c = start();
      final connection = (await c.read(connectionProvider(first.id).future))!;
      await expectLater((connection.caller as AppApiCaller).sessionManager.refresh(), throwsA(isA<ApiException>()));
      await untilSignedOut(c, first.id);

      final now = c.read(phoneSystemsProvider).value!.byId(first.id)!;
      expect(now.signedIn, isFalse);
      expect(
        now.signedOutReason,
        AppSignOutReason.renewalNotSaved,
        reason: 'the device lost the pair, nobody stole it',
      );
      expect(
        phoneSystemSignedOutReason(lookupAppLocalizations(const Locale('en')), now.signedOutReason),
        "The new sign-in couldn't be stored on this device. Unlock the device or its keyring, check its storage, then sign in again.",
      );
      expect(await secrets.read(first.sessionKey), isNull);
      expect(notesDir().listSync(), isEmpty, reason: 'cleaned up with the sign-out');
      expect(await secrets.read('session.lab'), labStored, reason: 'the other account is untouched');
      expect(c.read(phoneSystemsProvider).value!.byId('lab')!.signedIn, isTrue);
    });

    test('a note stays while the cleanup fails, and goes once the delete goes through on its retry', () async {
      final (first, _, _) = await renewThenEnd(used: true);
      secrets
        ..refuseWrites = false
        ..refuseDeletes = true;

      final c = start();
      final connection = (await c.read(connectionProvider(first.id).future))!;
      await expectLater((connection.caller as AppApiCaller).sessionManager.refresh(), throwsA(isA<ApiException>()));
      await untilSignedOut(c, first.id);
      expect(notesDir().listSync(), hasLength(1), reason: 'the spent pair is still in the keyring');

      secrets.refuseDeletes = false;
      await c.read(phoneSystemsRepositoryProvider).retryDeletes();
      expect(await secrets.read(first.sessionKey), isNull);
      expect(notesDir().listSync(), isEmpty, reason: 'the pair is gone, and its notes with it');
    });

    test('a note stays while the cleanup fails, and goes with the next sign-in', () async {
      final (first, _, _) = await renewThenEnd(used: true);
      secrets
        ..refuseWrites = false
        ..refuseDeletes = true;

      final c = start();
      final connection = (await c.read(connectionProvider(first.id).future))!;
      await expectLater((connection.caller as AppApiCaller).sessionManager.refresh(), throwsA(isA<ApiException>()));
      await untilSignedOut(c, first.id);
      expect(c.read(phoneSystemsProvider).value!.byId(first.id)!.signedIn, isFalse);
      expect(notesDir().listSync(), hasLength(1), reason: 'the spent pair is still in the keyring');

      secrets.refuseDeletes = false;
      await c.read(signInProvider.notifier).checkAddress(url);
      await c.read(signInProvider.notifier).signIn('e2e_owner', server.password);
      expect(c.read(phoneSystemsProvider).value!.byId(first.id)!.signedIn, isTrue);
      expect(notesDir().listSync(), isEmpty, reason: 'the new sign-in replaced the spent pair');
    });
  });

  // #1833: a sign-out right after a start, of a session this run has not read yet
  group('a sign-out after a start', () {
    late MemoryPreferencesStore prefs;
    setUp(() => prefs = MemoryPreferencesStore());

    ProviderContainer start() {
      final c = ProviderContainer(
        retry: (_, _) => null,
        overrides: [
          appConfigProvider.overrideWithValue(const AppConfig(allowPlainHttp: true)),
          secretStoreProvider.overrideWithValue(secrets),
          preferencesProvider.overrideWithValue(prefs),
          installKeyStoreProvider.overrideWithValue(keys),
          sessionRefreshLockProvider.overrideWithValue(MemorySessionRefreshLock()),
          browserSignInProvider.overrideWithValue(browser),
          passkeySignInProvider.overrideWithValue(passkey),
          enrolmentPlatformProvider.overrideWithValue(enrolment),
        ],
      );
      addTearDown(c.dispose);
      c.listen(signInProvider, (_, _) {});
      return c;
    }

    Future<(ProviderContainer, PhoneSystem, String)> signedInThenRestart() async {
      final first = start();
      await first.read(signInProvider.notifier).checkAddress(url);
      await first.read(signInProvider.notifier).signIn('e2e_owner', server.password);
      final system = first.read(phoneSystemsProvider).value!.active!;
      final sid = server.activeAppSessionIds.single;
      first.dispose();
      final again = start();
      await again.read(phoneSystemsProvider.future);
      return (again, system, sid);
    }

    test('ends the session at the server once the keyring gives its pair', () async {
      final (c, system, sid) = await signedInThenRestart();
      final prompt = secrets.holdReads = Completer<void>();
      final out = c.read(phoneSystemsProvider.notifier).signOut(system.id);
      await Future<void>.delayed(const Duration(milliseconds: 50));
      expect(c.read(phoneSystemsProvider).value!.byId(system.id)!.signedIn, isFalse);
      prompt.complete();
      await out;
      expect(server.requests, contains('DELETE /api/me/app-sessions/$sid'));
      expect(server.activeAppSessionIds, isEmpty);
      expect(await prefs.getString(PhoneSystemsRepository.revokesOwedKey), isNull);
      expect(await keys.hasKey(system.installKeyId), isFalse);
    });

    test('a sign-in again while the keyring waits ends the old session and keeps the new one', () async {
      final (c, system, sid) = await signedInThenRestart();
      // Only the sign-out's read waits: the sign-in's write would land at once, but for the queue
      final prompt = secrets.holdNextRead = Completer<void>();
      final out = c.read(phoneSystemsProvider.notifier).signOut(system.id);
      await Future<void>.delayed(const Duration(milliseconds: 50));
      await c.read(signInProvider.notifier).checkAddress(url);
      final signIn = c.read(signInProvider.notifier).signIn('e2e_owner', server.password);
      await _until(() => server.activeAppSessionIds.length == 2);
      // The sign-in's pair waits for the sign-out's read: it can't be stored before the prompt is answered
      await Future.any([signIn, Future<void>.delayed(const Duration(seconds: 1))]);
      prompt.complete();
      await out;
      await signIn;
      final sid2 = server.activeAppSessionIds.firstWhere((s) => s != sid);
      expect(server.requests, contains('DELETE /api/me/app-sessions/$sid'));
      expect(server.requests, isNot(contains('DELETE /api/me/app-sessions/$sid2')));
      expect(server.activeAppSessionIds, [sid2]);
      expect(c.read(phoneSystemsProvider).value!.byId(system.id)!.signedIn, isTrue);
    });

    test('a dismissed unlock prompt leaves the revoke owed, sent at the next start', () async {
      final (c, system, sid) = await signedInThenRestart();
      secrets.refuseReads = true;
      await c.read(phoneSystemsProvider.notifier).signOut(system.id);
      expect(c.read(phoneSystemsProvider).value!.byId(system.id)!.signedIn, isFalse);
      expect(server.activeAppSessionIds, [sid]);
      secrets.refuseReads = false;
      c.dispose();
      final next = start();
      await next.read(phoneSystemsProvider.future);
      await _until(() => server.activeAppSessionIds.isEmpty);
      await _until(() => secrets.values.isEmpty);
      expect(next.read(phoneSystemsProvider).value!.byId(system.id)!.signedIn, isFalse);
      for (var i = 0; i < 100 && await keys.hasKey(system.installKeyId); i++) {
        await Future<void>.delayed(const Duration(milliseconds: 10));
      }
      expect(await keys.hasKey(system.installKeyId), isFalse);
      expect(await prefs.getString(PhoneSystemsRepository.revokesOwedKey), isNull);
    });

    /// [key]'s pair in the keyring with its access token run out, as after ten minutes.
    void accessRunOut(String key) {
      final json = jsonDecode(secrets.values[key]!) as Map<String, Object?>;
      json['access_expires_at'] = DateTime.utc(2000).toIso8601String();
      secrets.values[key] = jsonEncode(json);
    }

    test('a sign-out whose stored access token ran out renews it with that pair and ends the session', () async {
      final (c, system, _) = await signedInThenRestart();
      accessRunOut(system.sessionKey);
      await c.read(phoneSystemsProvider.notifier).signOut(system.id);
      expect(server.activeAppSessionIds, isEmpty);
      expect(await prefs.getString(PhoneSystemsRepository.revokesOwedKey), isNull);
      expect(secrets.values, isEmpty);
    });

    test('an owed sign-out sent after its access token ran out renews it and ends the session', () async {
      final (c, system, sid) = await signedInThenRestart();
      server.appSessionDeletesDown = true;
      await c.read(phoneSystemsProvider.notifier).signOut(system.id);
      expect(server.activeAppSessionIds, [sid]);
      server.appSessionDeletesDown = false;
      c.dispose();
      accessRunOut(PhoneSystemsRepository.revokeItem(system.id, sid));
      final next = start();
      await next.read(phoneSystemsProvider.future);
      await _until(() => server.activeAppSessionIds.isEmpty);
      await _until(() => secrets.values.isEmpty);
      expect(await prefs.getString(PhoneSystemsRepository.revokesOwedKey), isNull);
    });

    test('a dismissed prompt at the sign-out, then a sign-in again: the old session is still ended', () async {
      final (c, system, sid) = await signedInThenRestart();
      secrets.refuseReads = true;
      await c.read(phoneSystemsProvider.notifier).signOut(system.id);
      secrets.refuseReads = false;
      await c.read(signInProvider.notifier).checkAddress(url);
      await c.read(signInProvider.notifier).signIn('e2e_owner', server.password);
      final sid2 = server.activeAppSessionIds.firstWhere((s) => s != sid);
      await c.read(phoneSystemsRepositoryProvider).retryDeletes();
      await _until(() => !server.activeAppSessionIds.contains(sid));
      expect(server.activeAppSessionIds, [sid2]);
      expect(c.read(phoneSystemsProvider).value!.byId(system.id)!.signedIn, isTrue);
      expect(await prefs.getString(PhoneSystemsRepository.revokesOwedKey), isNull);
    });

    test('an owed sign-out whose refresh token ran out ends here with its pair and install key', () async {
      final (c, system, sid) = await signedInThenRestart();
      server.appSessionDeletesDown = true;
      await c.read(phoneSystemsProvider.notifier).signOut(system.id);
      c.dispose();
      final item = PhoneSystemsRepository.revokeItem(system.id, sid);
      final json = jsonDecode(secrets.values[item]!) as Map<String, Object?>;
      json['refresh_expires_at'] = DateTime.utc(2000).toIso8601String();
      secrets.values[item] = jsonEncode(json);
      final sent = server.requests.length;
      final next = start();
      await next.read(phoneSystemsProvider.future);
      await _until(() => secrets.values.isEmpty);
      expect(await prefs.getString(PhoneSystemsRepository.revokesOwedKey), isNull);
      for (var i = 0; i < 100 && await keys.hasKey(system.installKeyId); i++) {
        await Future<void>.delayed(const Duration(milliseconds: 10));
      }
      expect(await keys.hasKey(system.installKeyId), isFalse);
      expect(server.requests.skip(sent).where((r) => r.startsWith('DELETE')), isEmpty);
    });

    test('a server that does not answer the sign-out gets it again with the next connection', () async {
      final (c, system, sid) = await signedInThenRestart();
      server.appSessionDeletesDown = true;
      await c.read(phoneSystemsProvider.notifier).signOut(system.id);
      expect(server.activeAppSessionIds, [sid]);
      expect(secrets.values.keys, [
        PhoneSystemsRepository.revokeItem(system.id, sid),
      ], reason: 'only the pair to end it with');
      expect(await keys.hasKey(system.installKeyId), isTrue);
      server.appSessionDeletesDown = false;
      c.dispose();
      final next = start();
      await next.read(phoneSystemsProvider.future);
      await _until(() => server.activeAppSessionIds.isEmpty);
      await _until(() => secrets.values.isEmpty);
      for (var i = 0; i < 100 && await keys.hasKey(system.installKeyId); i++) {
        await Future<void>.delayed(const Duration(milliseconds: 10));
      }
      expect(await keys.hasKey(system.installKeyId), isFalse);
    });
  });
}
