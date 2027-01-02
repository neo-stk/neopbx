import 'dart:async';
import 'dart:convert';
import 'dart:math';

import 'package:flutter/foundation.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../app/providers.dart';
import '../../core/api/api_caller.dart';
import '../../core/api/app_api_caller.dart';
import '../../core/api/app_session.dart';
import '../../core/api/certificate_problem.dart';
import '../../core/api/dpop.dart';
import '../../core/api/generated/neopbx_api.g.dart';
import '../../core/api/server_address.dart';
import '../../core/phone_systems/connection.dart';
import '../../core/phone_systems/phone_system.dart';
import '../../core/platform/browser_sign_in.dart';
import '../../core/platform/desktop_platform.dart';
import '../../core/platform/enrolment_platform.dart';
import '../../core/platform/install_key.dart';
import '../../core/platform/passkey_sign_in.dart';
import '../../core/storage/linux_secret_store.dart';
import '../../core/storage/stores.dart';
import 'enrolment_uri.dart';
import 'provider_sign_in.dart';

/// Return URL schemes this app handles for browser-based identity provider
/// sign-in.
const supportedAppReturnUrls = <String>['org.neopbx.app:/sign-in', 'org.neopbx.app:/oauth/callback'];

/// Picks the first return URL advertised by the server that this app can
/// handle, or null when the server offers none this app supports.
String? pickSupportedReturnUrl(List<String> serverReturnUrls) {
  for (final candidate in supportedAppReturnUrls) {
    if (serverReturnUrls.contains(candidate)) return candidate;
  }
  return null;
}

/// Where the sign-in is.
enum SignInStep {
  /// Typing the phone system's address.
  address,

  /// Choosing a sign-in method offered by the server (password, passkey, or
  /// an identity provider).
  password,

  /// The code of the authenticator app or a recovery code.
  secondFactor,

  /// Confirming the server (and account, when present) from a QR code, deep
  /// link, or `.enrolment` file before sending anything over the network.
  /// For an invitation it also names whose account it is.
  enrolConfirm,

  /// An invitation signed in: the person chooses their own password or
  /// passkey before anything else.
  setupSignIn,

  /// The recovery codes after a passkey was the first sign-in.
  setupRecovery,

  /// Signed in; the screen leaves.
  done,
}

/// What went wrong, for the screen to say.
enum SignInProblem {
  addressEmpty,
  addressInvalid,
  plainHttp,
  notNeoPbx,

  /// The server answered `/api/health` as NeoPBX but does not support app
  /// sign-in (`/api/app/discovery`). Never falls back to cookies.
  serverTooOld,

  /// The server requires a newer app sign-in protocol version than this build
  /// implements.
  appTooOld,
  network,
  certificate,

  /// The server's own sentence is in [SignInState.serverMessage].
  refused,
  mustEnrol,
  passkeyNoCredential,
  passkeyFailed,
  providerUnsupported,
  providerFailed,
  enrolInvalid,
  enrolExpired,

  /// The invitation does not work (the server says no more).
  inviteInvalid,

  /// The invitation needs a browser: no password while the server requires
  /// a second factor, and no passkey on this phone.
  inviteNeedsBrowser,

  /// The two new passwords differ.
  passwordMismatch,
  cameraDenied,
  cameraUnavailable,

  /// The computer has no keyring to keep the session in (Linux without a
  /// secret service), or the person left it locked.
  noKeyring,
  unknown,
}

/// A key no secret stays under: reading it asks the keyring whether it is
/// there at all, and writing it whether it opens.
const _keyringProbe = 'keyring.probe';

/// The secret store entry of an invitation setup the person has not finished
/// (#835): the setup session, its install key and whose account it is. The
/// app can be closed between the invitation and the own password or passkey;
/// the next start goes on from there instead of spending the invitation.
const unfinishedSetupKey = 'invitation_setup.unfinished';

/// Whose account an invitation is for, and how the person can set up their
/// sign-in in the app.
@immutable
class InvitationDetails {
  const InvitationDetails({
    required this.username,
    required this.displayName,
    required this.password,
    required this.passkey,
  });

  final String username;
  final String displayName;

  /// A password can be chosen in the app.
  final bool password;

  /// A passkey can be made on this phone.
  final bool passkey;

  bool get anyMethod => password || passkey;
}

/// Whose account an enrolment code signs in, as the server answers it
/// (`POST /api/app/enrolment`). A name in the link itself proves nothing.
@immutable
class EnrolmentAccount {
  const EnrolmentAccount({required this.username, required this.displayName});

  final String username;
  final String displayName;
}

/// An identity provider the sign-in page offers.
@immutable
class SignInProvider {
  const SignInProvider(this.id, this.name);

  final String id;
  final String name;
}

@immutable
class SignInState {
  const SignInState({
    this.step = SignInStep.address,
    this.address,
    this.version = '',
    this.passwordEnabled = true,
    this.passkeyEnabled = false,
    this.providers = const [],
    this.returnUrls = const [],
    this.methods = const [],
    this.useRecovery = false,
    this.busy = false,
    this.inBrowser = false,
    this.problem,
    this.serverMessage = '',
    this.certificate,
    this.problemProvider = '',
    this.username = '',
    this.signedOutReason = AppSignOutReason.none,
    this.pendingEnrolment,
    this.existingEnrolAccount = '',
    this.invitation,
    this.enrolAccount,
    this.recoveryCodes = const [],
    this.setupDone = false,
  });

  final SignInStep step;
  final ServerAddress? address;

  /// The server's version from `GET /api/app/discovery`.
  final String version;

  /// Whether the server allows password sign-in for apps.
  final bool passwordEnabled;

  /// Whether the server allows passkey sign-in for this phone platform.
  final bool passkeyEnabled;

  final List<SignInProvider> providers;
  final List<String> returnUrls;

  /// The second factors the server takes: "totp", "recovery_code".
  final List<String> methods;
  final bool useRecovery;
  final bool busy;

  /// Waits for a sign-in in the computer's browser, which the person can
  /// give up here ([SignInFlow.cancelBrowser]).
  final bool inBrowser;
  final SignInProblem? problem;
  final String serverMessage;

  /// Why, for [SignInProblem.certificate].
  final CertificateProblem? certificate;

  /// The provider a provider problem is about.
  final String problemProvider;
  final String username;

  /// Why a resumed phone system was signed out, when applicable.
  final AppSignOutReason signedOutReason;

  /// Parsed one-time setup link awaiting confirmation before any network call.
  final EnrolmentLink? pendingEnrolment;

  /// Existing account label on this phone for [pendingEnrolment]'s server, if any.
  final String existingEnrolAccount;

  /// Whose account a pending or used invitation is for.
  final InvitationDetails? invitation;

  /// Whose account [pendingEnrolment] signs in, from the server.
  final EnrolmentAccount? enrolAccount;

  /// Recovery codes to show once after a passkey setup.
  final List<String> recoveryCodes;

  /// The server has the invited person's password or passkey, but the phone
  /// system could not be stored: only that is left ([SignInFlow.finishSetup]).
  final bool setupDone;

  /// Whether discovery offered at least one sign-in method this app can use.
  bool get hasAnyMethod => passwordEnabled || passkeyEnabled || providers.isNotEmpty;

  SignInState copyWith({
    SignInStep? step,
    ServerAddress? address,
    String? version,
    bool? passwordEnabled,
    bool? passkeyEnabled,
    List<SignInProvider>? providers,
    List<String>? returnUrls,
    List<String>? methods,
    bool? useRecovery,
    bool? busy,
    bool inBrowser = false,
    SignInProblem? problem,
    bool clearProblem = false,
    String? serverMessage,
    CertificateProblem? certificate,
    String? problemProvider,
    String? username,
    AppSignOutReason? signedOutReason,
    EnrolmentLink? pendingEnrolment,
    bool clearPendingEnrolment = false,
    String? existingEnrolAccount,
    InvitationDetails? invitation,
    EnrolmentAccount? enrolAccount,
    List<String>? recoveryCodes,
    bool? setupDone,
  }) => SignInState(
    step: step ?? this.step,
    address: address ?? this.address,
    version: version ?? this.version,
    passwordEnabled: passwordEnabled ?? this.passwordEnabled,
    passkeyEnabled: passkeyEnabled ?? this.passkeyEnabled,
    providers: providers ?? this.providers,
    returnUrls: returnUrls ?? this.returnUrls,
    methods: methods ?? this.methods,
    useRecovery: useRecovery ?? this.useRecovery,
    busy: busy ?? this.busy,
    inBrowser: inBrowser,
    problem: clearProblem ? null : (problem ?? this.problem),
    serverMessage: clearProblem ? '' : (serverMessage ?? this.serverMessage),
    certificate: clearProblem || problem != null ? certificate : this.certificate,
    problemProvider: clearProblem ? '' : (problemProvider ?? this.problemProvider),
    username: username ?? this.username,
    signedOutReason: signedOutReason ?? this.signedOutReason,
    pendingEnrolment: clearPendingEnrolment ? null : (pendingEnrolment ?? this.pendingEnrolment),
    existingEnrolAccount: clearPendingEnrolment ? '' : (existingEnrolAccount ?? this.existingEnrolAccount),
    invitation: clearPendingEnrolment && step != SignInStep.setupSignIn && step != SignInStep.setupRecovery
        ? null
        : (invitation ?? this.invitation),
    enrolAccount: clearPendingEnrolment ? null : (enrolAccount ?? this.enrolAccount),
    recoveryCodes: recoveryCodes ?? this.recoveryCodes,
    setupDone: setupDone ?? this.setupDone,
  );
}

/// Counts mounted sign-in screens so the app switcher covers credentials and
/// second-factor codes even when no phone system is signed in yet.
final signInActiveCountProvider = NotifierProvider<SignInActiveCountNotifier, int>(SignInActiveCountNotifier.new);

class SignInActiveCountNotifier extends Notifier<int> {
  @override
  int build() => 0;

  void enter() {
    if (!ref.mounted) return;
    state = state + 1;
  }

  void leave() {
    if (!ref.mounted) return;
    state = state > 0 ? state - 1 : 0;
  }
}

/// The sign-in of one phone system: discover app sign-in methods first, create
/// a per-system hardware install key on first sign-in attempt, sign in with
/// DPoP over `/api/app/sign-in/*`, and store the resulting token pair.
final signInProvider = NotifierProvider.autoDispose<SignInFlow, SignInState>(SignInFlow.new);

class SignInFlow extends Notifier<SignInState> {
  final _random = Random.secure();
  ServerConnection? _publicConnection;
  String? _pendingKeyId;
  AppInstall? _pendingInstall;
  String _challenge = '';
  String? _systemId;

  /// The session an invitation made, until the person set their sign-in.
  ServerConnection? _setupConnection;
  AppSessionCredentials? _setupSession;

  /// Read once: the key of a sign-in the person left is deleted after this
  /// flow is gone, when it can no longer read providers.
  late InstallKeyStore _keys;

  /// Read once for the same reason: a setup that is stored after the person
  /// left still has to be forgotten.
  late SecretStore _secrets;

  @override
  SignInState build() {
    _keys = ref.read(installKeyStoreProvider);
    _secrets = ref.read(secretStoreProvider);
    ref.onDispose(_disposeResources);
    return const SignInState();
  }

  void _disposeResources() {
    // An invitation setup the person left keeps its key: the next sign-in
    // screen goes on with it (resumeUnfinishedSetup) or removes it.
    final setupGoesOn = _setupSession != null;
    _closeConnection();
    _closeSetup();
    final keyId = _pendingKeyId;
    _pendingKeyId = null;
    _pendingInstall = null;
    if (keyId != null && !setupGoesOn) {
      unawaited(_deleteKeyBestEffort(keyId));
    }
  }

  void _closeConnection() {
    _publicConnection?.close();
    _publicConnection = null;
  }

  void _closeSetup() {
    _setupConnection?.close();
    _setupConnection = null;
    _setupSession = null;
  }

  Future<void> _discardPendingKey() async {
    final keyId = _pendingKeyId;
    _pendingKeyId = null;
    _pendingInstall = null;
    if (keyId != null) {
      await _deleteKeyBestEffort(keyId);
    }
  }

  Future<void> _deleteKeyBestEffort(String keyId) async {
    try {
      await _keys.deleteKey(keyId);
    } on Object {
      // Best-effort cleanup when platform bindings are unavailable.
    }
  }

  HttpConnectionFactory get _factory {
    final factory = ref.read(connectionFactoryProvider);
    if (factory is HttpConnectionFactory) return factory;
    throw StateError('App sign-in requires HttpConnectionFactory');
  }

  static String _currentPasskeyPlatform() => switch (defaultTargetPlatform) {
    TargetPlatform.iOS => 'ios',
    TargetPlatform.android => 'android',
    _ => 'desktop',
  };

  /// Signing in again to a phone system the app already has.
  Future<void> resume(String systemId) async {
    final systems = await ref.read(phoneSystemsProvider.future);
    if (!ref.mounted) return;
    final system = systems.byId(systemId);
    if (system == null) return;
    _systemId = system.id;
    state = state.copyWith(username: system.username, signedOutReason: system.signedOutReason);
    await checkAddress(system.address.origin);
  }

  /// Calls `GET /api/app/discovery` without cookies or credentials, checks
  /// that a NeoPBX with app sign-in answers there, and shows only the methods
  /// it offers. Never falls back to cookie sign-in.
  Future<void> checkAddress(String text) async {
    final (address, problem) = parseAddress(ref, text);
    if (address == null) {
      state = state.copyWith(
        problem: switch (problem!) {
          AddressProblem.empty => SignInProblem.addressEmpty,
          AddressProblem.invalid => SignInProblem.addressInvalid,
          AddressProblem.plainHttp => SignInProblem.plainHttp,
        },
      );
      return;
    }
    state = state.copyWith(busy: true, clearProblem: true);
    _closeConnection();
    await _discardPendingKey();
    if (!ref.mounted) return;
    if (!await _keyringAnswers()) return;
    final connection = _factory.connectPublic(address: address);
    try {
      final discovery = await connection.api.discoverAppSignIn();
      if (!ref.mounted) {
        connection.close();
        return;
      }
      if (discovery.product.toLowerCase() != 'neopbx') {
        connection.close();
        state = state.copyWith(busy: false, problem: SignInProblem.notNeoPbx);
        return;
      }
      if (discovery.minimumAppVersion > appSignInProtocolVersion) {
        connection.close();
        state = state.copyWith(busy: false, problem: SignInProblem.appTooOld);
        return;
      }
      final platform = _currentPasskeyPlatform();
      final passkeyEnabled = discovery.passkey && discovery.passkeyPlatforms.contains(platform);
      final canUseProvider = pickSupportedReturnUrl(discovery.returnUrls) != null;
      final providers = canUseProvider
          ? [for (final p in discovery.providers) SignInProvider(p.id, p.name)]
          : const <SignInProvider>[];

      _publicConnection = connection;
      state = state.copyWith(
        step: SignInStep.password,
        address: address,
        version: discovery.version,
        passwordEnabled: discovery.password,
        passkeyEnabled: passkeyEnabled,
        providers: providers,
        returnUrls: List.unmodifiable(discovery.returnUrls),
        busy: false,
      );
    } on ApiException catch (e) {
      if (e.status == 404 || e.status == 405 || e.status == 501) {
        final isOldNeoPbx = await _isOldNeoPbxServer(connection);
        connection.close();
        if (!ref.mounted) return;
        state = state.copyWith(
          busy: false,
          problem: isOldNeoPbx ? SignInProblem.serverTooOld : SignInProblem.notNeoPbx,
        );
        return;
      }
      connection.close();
      if (!ref.mounted) return;
      state = _failed(e, notNeoPbx: true);
    } on Object {
      connection.close();
      if (!ref.mounted) return;
      state = state.copyWith(busy: false, problem: SignInProblem.notNeoPbx);
    }
  }

  /// The session lives in the system's keyring: a computer without one hears
  /// it now, not after the password or a spent setup code. False when it was
  /// said, or the person left.
  Future<bool> _keyringAnswers() async {
    try {
      final store = _secrets;
      await store.read(_keyringProbe);
      // A locked keyring finds nothing without a word; a write asks the person to open it
      if (store is SecretStoreLock && !await store.isUnlocked()) {
        await store.write(_keyringProbe, '1');
        await store.delete(_keyringProbe);
      }
    } on SecretStoreException {
      if (ref.mounted) state = _noKeyring();
      return false;
    } on Object {
      // Only a keyring that is missing or locked stops here; a phone's
      // store answers when the session is written, as before.
    }
    return ref.mounted;
  }

  SignInState _noKeyring() => state.copyWith(busy: false, problem: SignInProblem.noKeyring);

  Future<bool> _isOldNeoPbxServer(ServerConnection connection) async {
    try {
      final health = await connection.api.getHealth();
      return health.product.toLowerCase() == 'neopbx';
    } on Object {
      return false;
    }
  }

  SignInState _failed(ApiException e, {bool notNeoPbx = false}) {
    if (e.code == 'second_factor_enrolment_required') {
      return state.copyWith(busy: false, problem: SignInProblem.mustEnrol);
    }
    if (e.code == 'app_update_required') {
      return state.copyWith(busy: false, problem: SignInProblem.appTooOld);
    }
    if (e.code == 'app_https_required') {
      return state.copyWith(busy: false, problem: SignInProblem.plainHttp);
    }
    return switch (e.failure) {
      ApiFailure.network => state.copyWith(busy: false, problem: SignInProblem.network),
      ApiFailure.certificate => state.copyWith(
        busy: false,
        problem: SignInProblem.certificate,
        certificate: e.certificate,
      ),
      ApiFailure.plainHttp => state.copyWith(busy: false, problem: SignInProblem.plainHttp),
      ApiFailure.badAnswer => state.copyWith(
        busy: false,
        problem: notNeoPbx ? SignInProblem.notNeoPbx : SignInProblem.unknown,
      ),
      ApiFailure.refused =>
        notNeoPbx && e.message.isEmpty
            ? state.copyWith(busy: false, problem: SignInProblem.notNeoPbx)
            : state.copyWith(busy: false, problem: SignInProblem.refused, serverMessage: e.message),
    };
  }

  /// Back to the address step; discards any uncommitted install key.
  void otherAddress() {
    _closeConnection();
    unawaited(_discardPendingKey());
    _challenge = '';
    _systemId = null;
    state = const SignInState();
  }

  /// Lazily generates this sign-in's hardware P-256 install key on first use
  /// and binds it to the active [PublicAppApiCaller].
  Future<(String keyId, AppInstall install)> _ensureSigningReady(ServerConnection connection) async {
    final keyStore = _keys;
    var keyId = _pendingKeyId;
    var install = _pendingInstall;
    if (keyId == null || install == null) {
      keyId = _pendingKeyId ??= _newKeyId();
      await keyStore.ensureKey(keyId);
      if (!ref.mounted) {
        // The person left while the key was made: leaving deleted it
        // maybe before it existed, so it goes again now.
        await _deleteKeyBestEffort(keyId);
        throw StateError('sign-in left');
      }
      final rawName = await keyStore.installName();
      install = AppInstall(name: sanitizeInstallName(rawName), kind: installKind);
      _pendingInstall = install;
    }
    final caller = connection.caller;
    if (caller is PublicAppApiCaller) {
      caller.proofBuilder = DpopProofBuilder(keyStore: keyStore, keyId: keyId);
    }
    return (keyId, install);
  }

  /// Signs in with username and password via `POST /api/app/sign-in/password`.
  Future<void> signIn(String username, String password) async {
    final connection = _publicConnection;
    if (connection == null || !state.passwordEnabled) return;
    final trimmed = username.trim();
    state = state.copyWith(busy: true, clearProblem: true, username: trimmed);
    try {
      final (_, install) = await _ensureSigningReady(connection);
      final answer = await connection.api.signInAppWithPassword(
        body: SignInAppWithPasswordBody(username: trimmed, password: password, install: install),
      );
      if (!ref.mounted) return;
      if (answer.secondFactorRequired) {
        _challenge = answer.challenge;
        state = state.copyWith(
          step: SignInStep.secondFactor,
          methods: List.unmodifiable(answer.methods),
          useRecovery: !answer.methods.contains('totp'),
          busy: false,
        );
        return;
      }
      final pair = answer.session;
      if (pair == null) {
        state = state.copyWith(busy: false, problem: SignInProblem.unknown);
        return;
      }
      await _finish(pair, username: trimmed);
    } on ApiException catch (e) {
      if (!ref.mounted) return;
      state = _failed(e);
    } on SecretStoreException {
      if (!ref.mounted) return;
      state = _noKeyring();
    } on Object {
      if (!ref.mounted) return;
      state = state.copyWith(busy: false, problem: SignInProblem.unknown);
    }
  }

  /// Submits a TOTP or recovery code via `POST /api/app/sign-in/second-factor`,
  /// bound to the same install key and [AppInstall] used for the password step.
  Future<void> submitCode(String code) async {
    final connection = _publicConnection;
    if (connection == null || _challenge.isEmpty) return;
    state = state.copyWith(busy: true, clearProblem: true);
    try {
      final (_, install) = await _ensureSigningReady(connection);
      final pair = await connection.api.finishAppSecondFactor(
        body: FinishAppSecondFactorBody(challenge: _challenge, code: code.replaceAll(' ', '').trim(), install: install),
      );
      if (!ref.mounted) return;
      await _finish(pair, username: state.username);
    } on ApiException catch (e) {
      if (!ref.mounted) return;
      if (e.code == 'challenge_ended') {
        _challenge = '';
        state = state.copyWith(
          step: SignInStep.password,
          busy: false,
          problem: SignInProblem.refused,
          serverMessage: e.message,
        );
        return;
      }
      state = _failed(e);
    } on SecretStoreException {
      if (!ref.mounted) return;
      state = _noKeyring();
    } on Object {
      if (!ref.mounted) return;
      state = state.copyWith(busy: false, problem: SignInProblem.unknown);
    }
  }

  void useRecovery(bool recovery) => state = state.copyWith(useRecovery: recovery, clearProblem: true);

  /// Signs in with a passkey via `POST /api/app/sign-in/passkey/options`,
  /// the platform's passkey API, and `POST /api/app/sign-in/passkey`.
  Future<void> passkey() async {
    final connection = _publicConnection;
    if (connection == null || !state.passkeyEnabled) return;
    state = state.copyWith(busy: true, clearProblem: true);
    try {
      final allowHttp = ref.read(appConfigProvider).allowPlainHttp;
      if (!allowHttp && !connection.address.secure) {
        state = state.copyWith(busy: false, problem: SignInProblem.plainHttp);
        return;
      }
      final (_, install) = await _ensureSigningReady(connection);
      final options = await connection.api.getAppPasskeyOptions(body: GetAppPasskeyOptionsBody(install: install));
      if (!ref.mounted) return;
      final requestOptions = extractPublicKeyRequestOptions(
        options.options,
        expectedHost: connection.address.uri.host,
        allowPlainHttp: allowHttp,
      );
      if (requestOptions == null) {
        state = state.copyWith(busy: false, problem: SignInProblem.passkeyFailed);
        return;
      }
      final credential = await ref.read(passkeySignInProvider).getAssertion(requestOptions);
      if (!ref.mounted) return;
      if (credential == null) {
        state = state.copyWith(busy: false);
        return;
      }
      final pair = await connection.api.signInAppWithPasskey(
        body: SignInAppWithPasskeyBody(install: install, ceremony: options.ceremony, credential: credential),
      );
      if (!ref.mounted) return;
      await _finish(pair, username: '');
    } on PasskeyException catch (e) {
      if (!ref.mounted) return;
      state = state.copyWith(
        busy: false,
        problem: e.failure == PasskeyFailure.noCredential
            ? SignInProblem.passkeyNoCredential
            : SignInProblem.passkeyFailed,
      );
    } on ApiException catch (e) {
      if (!ref.mounted) return;
      state = _failed(e);
    } on SecretStoreException {
      if (!ref.mounted) return;
      state = _noKeyring();
    } on Object {
      if (!ref.mounted) return;
      state = state.copyWith(busy: false, problem: SignInProblem.passkeyFailed);
    }
  }

  /// Signs in through an identity provider in the system browser over
  /// `/api/app/sign-in/provider/start` and `/api/app/sign-in/provider/exchange`.
  Future<void> provider(SignInProvider provider) async {
    final connection = _publicConnection;
    if (connection == null) return;
    final returnUrl = pickSupportedReturnUrl(state.returnUrls);
    if (returnUrl == null) {
      state = state.copyWith(busy: false, problem: SignInProblem.providerUnsupported, problemProvider: provider.name);
      return;
    }
    state = state.copyWith(busy: true, clearProblem: true);
    try {
      final (_, install) = await _ensureSigningReady(connection);
      final browser = ref.read(browserSignInProvider);
      state = state.copyWith(inBrowser: browser is BrowserSignInCancel);
      final result = await ProviderSignIn(browser)
          .run(connection, providerId: provider.id, returnUrl: returnUrl, install: install);
      if (!ref.mounted) return;
      switch (result.outcome) {
        case ProviderOutcome.signedIn:
          await _finish(result.tokens!, username: '');
        case ProviderOutcome.cancelled:
          state = state.copyWith(busy: false);
        case ProviderOutcome.unsupported:
          state = state.copyWith(
            busy: false,
            problem: SignInProblem.providerUnsupported,
            problemProvider: provider.name,
          );
        case ProviderOutcome.failed:
          if (result.serverMessage.isNotEmpty) {
            state = state.copyWith(busy: false, problem: SignInProblem.refused, serverMessage: result.serverMessage);
          } else {
            state = state.copyWith(busy: false, problem: SignInProblem.providerFailed, problemProvider: provider.name);
          }
      }
    } on ApiException catch (e) {
      if (!ref.mounted) return;
      state = _failed(e);
    } on SecretStoreException {
      if (!ref.mounted) return;
      state = _noKeyring();
    } on Object {
      if (!ref.mounted) return;
      state = state.copyWith(busy: false, problem: SignInProblem.providerFailed, problemProvider: provider.name);
    }
  }

  /// Gives up the sign-in that waits in the computer's browser (#779).
  void cancelBrowser() {
    final browser = ref.read(browserSignInProvider);
    if (state.inBrowser && browser is BrowserSignInCancel) browser.cancel();
  }

  /// Scans a QR code (requesting camera permission only on first use) and
  /// opens the confirmation step without sending any network request yet.
  Future<void> scanQrCode() async {
    state = state.copyWith(busy: true, clearProblem: true);
    try {
      final raw = await ref.read(enrolmentPlatformProvider).scanQrCode();
      if (!ref.mounted) return;
      if (raw == null || raw.trim().isEmpty) {
        state = state.copyWith(busy: false);
        return;
      }
      await offerEnrolmentLink(raw);
    } on EnrolmentPlatformException catch (e) {
      if (!ref.mounted) return;
      state = state.copyWith(
        busy: false,
        problem: switch (e.failure) {
          EnrolmentPlatformFailure.cameraDenied => SignInProblem.cameraDenied,
          EnrolmentPlatformFailure.cameraUnavailable => SignInProblem.cameraUnavailable,
          EnrolmentPlatformFailure.fileReadFailed => SignInProblem.enrolInvalid,
        },
      );
    } on Object {
      if (!ref.mounted) return;
      state = state.copyWith(busy: false, problem: SignInProblem.enrolInvalid);
    }
  }

  /// Picks a `.enrolment` setup file and opens the confirmation step without
  /// sending any network request yet.
  Future<void> importSetupFile() async {
    state = state.copyWith(busy: true, clearProblem: true);
    try {
      final content = await ref.read(enrolmentPlatformProvider).pickSetupFile();
      if (!ref.mounted) return;
      if (content == null || content.trim().isEmpty) {
        state = state.copyWith(busy: false);
        return;
      }
      await offerEnrolmentFile(content);
    } on EnrolmentPlatformException {
      if (!ref.mounted) return;
      state = state.copyWith(busy: false, problem: SignInProblem.enrolInvalid);
    } on Object {
      if (!ref.mounted) return;
      state = state.copyWith(busy: false, problem: SignInProblem.enrolInvalid);
    }
  }

  /// Validates a `neopbx://enrol#...` URI or an invitation locally and shows
  /// the confirmation step. Before the person confirms, the app only asks the
  /// server the code names whose account it is; nothing is used or stored.
  Future<void> offerEnrolmentLink(String raw) async {
    final allowHttp = ref.read(appConfigProvider).allowPlainHttp;
    final (link, problem) = parseSetupUri(raw, allowPlainHttp: allowHttp);
    await _presentParsedEnrolment(link, problem);
  }

  /// Validates a `.enrolment` setup file locally and shows the confirmation
  /// step before any network call or install key creation.
  Future<void> offerEnrolmentFile(String content) async {
    final allowHttp = ref.read(appConfigProvider).allowPlainHttp;
    final (link, problem) = parseEnrolmentFile(content, allowPlainHttp: allowHttp);
    await _presentParsedEnrolment(link, problem);
  }

  Future<void> _presentParsedEnrolment(EnrolmentLink? link, EnrolmentParseProblem? problem) async {
    if (link == null) {
      state = state.copyWith(
        step: SignInStep.address,
        busy: false,
        clearPendingEnrolment: true,
        problem: switch (problem) {
          EnrolmentParseProblem.plainHttp => SignInProblem.plainHttp,
          EnrolmentParseProblem.unsupportedVersion => SignInProblem.appTooOld,
          EnrolmentParseProblem.invalidFormat || null => SignInProblem.enrolInvalid,
        },
      );
      return;
    }
    String existingAccount = '';
    try {
      final systems = await ref.read(phoneSystemsProvider.future);
      if (_systemId != null) {
        final target = systems.byId(_systemId!);
        if (target != null && target.address != link.server) {
          if (!ref.mounted) return;
          state = state.copyWith(
            step: SignInStep.address,
            busy: false,
            clearPendingEnrolment: true,
            problem: SignInProblem.enrolInvalid,
          );
          return;
        }
      }
      final same = systems.byAddress(link.server);
      if (same != null) {
        existingAccount = same.displayName.isNotEmpty ? same.displayName : same.username;
      }
    } on Object {
      // Ignore lookup failures before confirmation.
    }
    if (!ref.mounted) return;
    _closeConnection();
    _closeSetup();
    await _discardPendingKey();
    if (!ref.mounted) return;
    InvitationDetails? invitation;
    EnrolmentAccount? enrolAccount;
    state = state.copyWith(busy: true, clearProblem: true);
    if (link.isInvitation) {
      invitation = await _peekInvitation(link);
      if (invitation == null || !ref.mounted) return;
    } else {
      enrolAccount = await _peekEnrolment(link);
      if (enrolAccount == null || !ref.mounted) return;
    }
    state = state.copyWith(
      step: SignInStep.enrolConfirm,
      address: link.server,
      pendingEnrolment: link,
      existingEnrolAccount: existingAccount,
      invitation: invitation,
      enrolAccount: enrolAccount,
      busy: false,
      clearProblem: true,
    );
  }

  /// `POST /api/app/invitation`: whose account the invitation is for. Sets
  /// the problem and answers null when it does not work.
  Future<InvitationDetails?> _peekInvitation(EnrolmentLink link) async {
    final connection = _factory.connectPublic(address: link.server);
    try {
      final info = await connection.api.peekAppInvitation(body: PeekAppInvitationBody(secret: link.secret));
      final platform = _currentPasskeyPlatform();
      return InvitationDetails(
        username: info.username,
        displayName: info.displayName,
        password: info.password,
        passkey: info.passkeyPlatforms.contains(platform) && platform != 'desktop',
      );
    } on ApiException catch (e) {
      if (!ref.mounted) return null;
      // A code scanned again after the app was closed during its setup.
      if (e.status == 404 && e.code == 'invitation_invalid' && await resumeUnfinishedSetup(server: link.server)) {
        return null;
      }
      if (!ref.mounted) return null;
      state = e.status == 404 && e.code == 'invitation_invalid'
          ? state.copyWith(
              step: SignInStep.address,
              busy: false,
              clearPendingEnrolment: true,
              problem: SignInProblem.inviteInvalid,
            )
          : _failed(e).copyWith(step: SignInStep.address, clearPendingEnrolment: true);
      return null;
    } on Object {
      if (!ref.mounted) return null;
      state = state.copyWith(
        step: SignInStep.address,
        busy: false,
        clearPendingEnrolment: true,
        problem: SignInProblem.notNeoPbx,
      );
      return null;
    } finally {
      connection.close();
    }
  }

  /// `POST /api/app/enrolment`: whose account the code signs in, without using
  /// it (#764). Sets the problem and answers null when it does not work.
  Future<EnrolmentAccount?> _peekEnrolment(EnrolmentLink link) async {
    final connection = _factory.connectPublic(address: link.server);
    try {
      final info = await connection.api.peekAppEnrolment(body: PeekAppEnrolmentBody(secret: link.secret));
      return EnrolmentAccount(username: info.username, displayName: info.displayName);
    } on ApiException catch (e) {
      if (!ref.mounted) return null;
      state = e.status == 404 && e.code == 'enrolment_invalid'
          ? state.copyWith(
              step: SignInStep.address,
              busy: false,
              clearPendingEnrolment: true,
              problem: SignInProblem.enrolExpired,
            )
          : _failed(e).copyWith(step: SignInStep.address, clearPendingEnrolment: true);
      return null;
    } on Object {
      if (!ref.mounted) return null;
      state = state.copyWith(
        step: SignInStep.address,
        busy: false,
        clearPendingEnrolment: true,
        problem: SignInProblem.notNeoPbx,
      );
      return null;
    } finally {
      connection.close();
    }
  }

  /// Cancels an unconfirmed enrolment and discards the secret from memory.
  void cancelEnrolment() {
    _closeConnection();
    unawaited(_discardPendingKey());
    _systemId = null;
    state = const SignInState();
  }

  /// Redeems the confirmed one-time enrolment code via
  /// `POST /api/app/sign-in/enrolment`, or an invitation via
  /// `POST /api/app/sign-in/invitation`.
  Future<void> confirmEnrolment() async {
    final enrol = state.pendingEnrolment;
    if (enrol == null) return;
    state = state.copyWith(busy: true, clearProblem: true);
    if (!await _keyringAnswers()) return;
    if (enrol.isInvitation) return _redeemInvitation(enrol);
    final account = state.enrolAccount;
    state = state.copyWith(busy: true, clearProblem: true, address: enrol.server);
    _closeConnection();
    final connection = _factory.connectPublic(address: enrol.server);
    _publicConnection = connection;
    try {
      final (_, install) = await _ensureSigningReady(connection);
      final pair = await connection.api.redeemAppEnrolment(
        body: RedeemAppEnrolmentBody(secret: enrol.secret, install: install),
      );
      if (!ref.mounted) return;
      state = state.copyWith(clearPendingEnrolment: true);
      await _finish(pair, username: account?.username ?? '');
    } on ApiException catch (e) {
      if (!ref.mounted) return;
      if (e.status == 404 || e.status == 405 || e.status == 501) {
        final isOldNeoPbx = await _isOldNeoPbxServer(connection);
        _closeConnection();
        await _discardPendingKey();
        if (!ref.mounted) return;
        state = state.copyWith(
          step: SignInStep.address,
          busy: false,
          clearPendingEnrolment: true,
          problem: isOldNeoPbx ? SignInProblem.serverTooOld : SignInProblem.notNeoPbx,
        );
        return;
      }
      _closeConnection();
      await _discardPendingKey();
      if (!ref.mounted) return;
      if (e.status == 401 && (e.code == 'invalid_credentials' || e.code == 'token_invalid')) {
        state = state.copyWith(
          step: SignInStep.address,
          busy: false,
          clearPendingEnrolment: true,
          problem: SignInProblem.enrolExpired,
        );
        return;
      }
      state = _failed(e).copyWith(step: SignInStep.address, clearPendingEnrolment: true);
    } on SecretStoreException {
      _closeConnection();
      await _discardPendingKey();
      if (!ref.mounted) return;
      state = _noKeyring().copyWith(step: SignInStep.address, clearPendingEnrolment: true);
    } on Object {
      _closeConnection();
      await _discardPendingKey();
      if (!ref.mounted) return;
      state = state.copyWith(
        step: SignInStep.address,
        busy: false,
        clearPendingEnrolment: true,
        problem: SignInProblem.unknown,
      );
    }
  }

  /// Signs in with a confirmed invitation. The session it gives can only set
  /// the person's own password or passkey, so the next step is that choice;
  /// nothing is stored on the phone until it is done.
  Future<void> _redeemInvitation(EnrolmentLink invite) async {
    final details = state.invitation;
    if (details == null || !details.anyMethod) {
      state = state.copyWith(busy: false, problem: SignInProblem.inviteNeedsBrowser);
      return;
    }
    state = state.copyWith(busy: true, clearProblem: true, address: invite.server);
    _closeConnection();
    final connection = _factory.connectPublic(address: invite.server);
    _publicConnection = connection;
    try {
      final (keyId, install) = await _ensureSigningReady(connection);
      final pair = await connection.api.redeemAppInvitation(
        body: RedeemAppInvitationBody(secret: invite.secret, install: install),
      );
      if (!ref.mounted) return;
      _closeConnection();
      _openSetup(invite.server, AppSessionCredentials.fromPair(pair, keyId: keyId));
      await _saveUnfinishedSetup(invite.server, details, install);
      if (!ref.mounted) return;
      state = state.copyWith(
        step: SignInStep.setupSignIn,
        busy: false,
        clearPendingEnrolment: true,
        username: details.username,
      );
    } on ApiException catch (e) {
      _closeConnection();
      await _discardPendingKey();
      if (!ref.mounted) return;
      // The same code again after the app was closed during its setup: the
      // invitation is spent, but the setup it started goes on.
      if (e.status == 404 && e.code == 'invitation_invalid' && await resumeUnfinishedSetup(server: invite.server)) {
        return;
      }
      if (!ref.mounted) return;
      state = e.status == 404 && e.code == 'invitation_invalid'
          ? state.copyWith(
              step: SignInStep.address,
              busy: false,
              clearPendingEnrolment: true,
              problem: SignInProblem.inviteInvalid,
            )
          : _failed(e).copyWith(step: SignInStep.address, clearPendingEnrolment: true);
    } on SecretStoreException {
      _closeConnection();
      await _discardPendingKey();
      if (!ref.mounted) return;
      state = _noKeyring().copyWith(step: SignInStep.address, clearPendingEnrolment: true);
    } on Object {
      _closeConnection();
      await _discardPendingKey();
      if (!ref.mounted) return;
      state = state.copyWith(
        step: SignInStep.address,
        busy: false,
        clearPendingEnrolment: true,
        problem: SignInProblem.unknown,
      );
    }
  }

  void _openSetup(ServerAddress address, AppSessionCredentials session) {
    var current = session;
    state = state.copyWith(setupDone: false);
    _setupSession = current;
    _setupConnection = _factory.connectApp(
      systemId: 'setup_${session.keyId}',
      address: address,
      session: current,
      keyStore: ref.read(installKeyStoreProvider),
      readStored: () async => _setupSession ?? current,
      writeStored: (next) async {
        current = next;
        await _keepSetupSession(next);
        return true;
      },
      onRevoked: (_, _) async {},
      lock: ref.read(sessionRefreshLockProvider),
    );
  }

  /// The setup goes on with [next], also at the next start: the server ends a
  /// session that comes back with a token from before.
  Future<void> _keepSetupSession(AppSessionCredentials next) async {
    _setupSession = next;
    final saved = await _readUnfinishedSetup();
    if (saved == null || saved['key_id'] != next.keyId) return;
    await _writeUnfinishedSetup({...saved, 'session': next.encode()});
  }

  /// The server took the person's own password or passkey: from here on only
  /// the phone system has to be stored, also at the next start.
  Future<void> _setupIsDone() async {
    final saved = await _readUnfinishedSetup();
    if (saved == null || saved['key_id'] != _setupSession?.keyId) return;
    await _writeUnfinishedSetup({...saved, 'done': true});
  }

  Future<void> _saveUnfinishedSetup(ServerAddress address, InvitationDetails details, AppInstall install) async {
    final session = _setupSession;
    if (session == null) return;
    await _writeUnfinishedSetup({
      'address': address.origin,
      'key_id': session.keyId,
      'session': session.encode(),
      'username': details.username,
      'display_name': details.displayName,
      'password': details.password,
      'passkey': details.passkey,
      'install_name': install.name,
    });
  }

  Future<void> _writeUnfinishedSetup(Map<String, Object?> value) async {
    try {
      await _secrets.write(unfinishedSetupKey, jsonEncode(value));
    } on Object {
      // Without the keyring the setup lasts as long as this run of the app.
    }
  }

  Future<Map<String, Object?>?> _readUnfinishedSetup() async {
    try {
      final raw = await _secrets.read(unfinishedSetupKey);
      if (raw == null || raw.isEmpty) return null;
      final decoded = jsonDecode(raw);
      return decoded is Map<String, Object?> ? decoded : <String, Object?>{};
    } on Object {
      return <String, Object?>{};
    }
  }

  Future<void> _forgetUnfinishedSetup() async {
    try {
      await _secrets.delete(unfinishedSetupKey);
    } on Object {
      // Nothing stored.
    }
  }

  /// Goes on with an invitation setup the app was closed in (#835), at the
  /// step where the person chooses their password or passkey. With [server],
  /// only a setup for that server. A setup whose session ended is removed
  /// with its install key. Returns true when the setup goes on.
  Future<bool> resumeUnfinishedSetup({ServerAddress? server}) async {
    final saved = await _readUnfinishedSetup();
    if (saved == null || !ref.mounted) return false;
    final session = AppSessionCredentials.decode(saved['session'] as String?);
    // Stored already, and the app ended before it forgot the setup: its key is the phone system's now
    final systems = (await ref.read(phoneSystemsProvider.future)).systems;
    if (session != null && systems.any((s) => s.installKeyId == session.keyId)) {
      await _forgetUnfinishedSetup();
      return false;
    }
    if (!ref.mounted) return false;
    final allowHttp = ref.read(appConfigProvider).allowPlainHttp;
    final address = ServerAddress.stored(saved['address'] as String? ?? '', allowPlainHttp: allowHttp);
    if (session == null || address == null || !session.refreshExpiresAt.isAfter(DateTime.now().toUtc())) {
      if (session != null) await _deleteKeyBestEffort(session.keyId);
      await _forgetUnfinishedSetup();
      return false;
    }
    if (server != null && server.origin != address.origin) return false;
    if (!ref.mounted) return false;
    final details = InvitationDetails(
      username: saved['username'] as String? ?? '',
      displayName: saved['display_name'] as String? ?? '',
      password: saved['password'] == true,
      passkey: saved['passkey'] == true,
    );
    _closeConnection();
    _closeSetup();
    await _discardPendingKey();
    if (!ref.mounted) return false;
    _pendingKeyId = session.keyId;
    _pendingInstall = AppInstall(name: saved['install_name'] as String? ?? '', kind: installKind);
    _openSetup(address, session);
    state = state.copyWith(
      step: SignInStep.setupSignIn,
      busy: false,
      clearProblem: true,
      clearPendingEnrolment: true,
      address: address,
      invitation: details,
      username: details.username,
      setupDone: saved['done'] == true,
    );
    if (state.setupDone) await finishSetup();
    return true;
  }

  /// Chooses the invited person's own password via
  /// `POST /api/app/setup/password`, then stores the phone system.
  Future<void> setupPassword(String password, String repeat) async {
    final connection = _setupConnection;
    if (connection == null) return;
    if (password != repeat) {
      state = state.copyWith(problem: SignInProblem.passwordMismatch);
      return;
    }
    state = state.copyWith(busy: true, clearProblem: true);
    try {
      await connection.api.setAppSetupPassword(body: SetAppSetupPasswordBody(password: password));
      await _setupIsDone();
      if (!ref.mounted) return;
      await finishSetup();
    } on ApiException catch (e) {
      if (!ref.mounted) return;
      // The answer to an earlier try got lost: the sign-in is set
      if (e.code == 'setup_not_required') return finishSetup();
      state = _setupFailed(e);
    } on SecretStoreException {
      if (!ref.mounted) return;
      state = _noKeyring();
    } on Object {
      if (!ref.mounted) return;
      state = state.copyWith(busy: false, problem: SignInProblem.unknown);
    }
  }

  /// Makes the invited person's passkey on this phone via
  /// `POST /api/app/setup/passkey/options`, the platform and
  /// `POST /api/app/setup/passkey`, then shows the recovery codes once.
  Future<void> setupPasskey() async {
    final connection = _setupConnection;
    final address = state.address;
    if (connection == null || address == null) return;
    state = state.copyWith(busy: true, clearProblem: true);
    try {
      final allowHttp = ref.read(appConfigProvider).allowPlainHttp;
      final options = await connection.api.getAppSetupPasskeyOptions();
      if (!ref.mounted) return;
      final creation = extractPublicKeyCreationOptions(
        options.options,
        expectedHost: address.uri.host,
        allowPlainHttp: allowHttp,
      );
      if (creation == null) {
        state = state.copyWith(busy: false, problem: SignInProblem.passkeyFailed);
        return;
      }
      final credential = await ref.read(passkeyCreatorProvider).createCredential(creation);
      if (!ref.mounted) return;
      if (credential == null) {
        state = state.copyWith(busy: false);
        return;
      }
      final install = _pendingInstall;
      final done = await connection.api.setAppSetupPasskey(
        body: SetAppSetupPasskeyBody(
          ceremony: options.ceremony,
          credential: credential,
          name: install?.name ?? 'NeoPBX',
        ),
      );
      await _setupIsDone();
      if (!ref.mounted) return;
      if (done.recoveryCodes.isEmpty) {
        await finishSetup();
        return;
      }
      state = state.copyWith(
        step: SignInStep.setupRecovery,
        busy: false,
        recoveryCodes: List.unmodifiable(done.recoveryCodes),
      );
    } on PasskeyException {
      if (!ref.mounted) return;
      state = state.copyWith(busy: false, problem: SignInProblem.passkeyFailed);
    } on ApiException catch (e) {
      if (!ref.mounted) return;
      if (e.code == 'setup_not_required') return finishSetup();
      state = _setupFailed(e);
    } on SecretStoreException {
      if (!ref.mounted) return;
      state = _noKeyring();
    } on Object {
      if (!ref.mounted) return;
      state = state.copyWith(busy: false, problem: SignInProblem.passkeyFailed);
    }
  }

  /// The person saved the recovery codes: store the phone system. They stay on
  /// the screen until it is stored.
  Future<void> recoveryCodesSaved() => finishSetup();

  /// The sign-in is set: rotate to the full session and store the phone
  /// system like any other sign-in. The setup stays open until it is stored,
  /// so the person can try again after a keyring that refused
  /// ([SignInState.setupDone]).
  Future<void> finishSetup() async {
    final connection = _setupConnection;
    if (connection == null) return;
    state = state.copyWith(busy: true, clearProblem: true);
    try {
      if (!await connection.refreshAppSession()) {
        throw const ApiException(ApiFailure.refused, status: 401, code: 'token_invalid');
      }
      await _finishWith(_setupSession!, username: state.invitation?.username ?? state.username, setup: true);
      _closeSetup();
      await _forgetUnfinishedSetup();
    } on ApiException catch (e) {
      if (!ref.mounted) return;
      state = state.copyWith(setupDone: true);
      state = _setupFailed(e);
    } on SecretStoreException {
      if (!ref.mounted) return;
      state = _noKeyring().copyWith(setupDone: true);
    } on Object {
      if (!ref.mounted) return;
      state = state.copyWith(busy: false, problem: SignInProblem.unknown, setupDone: true);
    }
  }

  SignInState _setupFailed(ApiException e) {
    if (e.status == 401 || e.code == 'setup_not_required') {
      // The setup session ended (an hour passed or the admin ended it).
      _closeSetup();
      unawaited(_discardPendingKey());
      unawaited(_forgetUnfinishedSetup());
      return const SignInState(problem: SignInProblem.inviteInvalid);
    }
    if (e.code == 'second_factor_enrolment_required') {
      return state.copyWith(busy: false, problem: SignInProblem.inviteNeedsBrowser);
    }
    return _failed(e);
  }

  /// Leaves the setup: signs the install out on the server and forgets it.
  Future<void> cancelSetup() async {
    final connection = _setupConnection;
    final session = _setupSession;
    if (connection != null && session != null) {
      try {
        await connection.api.removeMyAppSession(sessionId: session.sessionId);
      } on Object {
        // The session ends by itself after an hour.
      }
    }
    _closeSetup();
    await _discardPendingKey();
    await _forgetUnfinishedSetup();
    if (!ref.mounted) return;
    state = const SignInState();
  }

  /// Learns the server's name, the person's name and extension using the new
  /// DPoP app session, and stores the phone system and token pair.
  Future<void> _finish(AppTokenPair pair, {required String username}) =>
      _finishWith(AppSessionCredentials.fromPair(pair, keyId: _pendingKeyId!), username: username);

  /// [setup]: of an invitation, which goes on when this fails.
  Future<void> _finishWith(AppSessionCredentials session, {required String username, bool setup = false}) async {
    final address = state.address!;
    final keyId = _pendingKeyId!;
    final existing = (await ref.read(phoneSystemsProvider.future)).byAddress(address);
    // By its address only: another address typed while signing in again is another phone system
    final id = existing?.id ?? _newId();

    var current = session;
    final temp = _factory.connectApp(
      systemId: id,
      address: address,
      session: current,
      keyStore: ref.read(installKeyStoreProvider),
      readStored: () async => current,
      writeStored: (next) async {
        current = next;
        if (setup) await _keepSetupSession(next);
        return true;
      },
      onRevoked: (_, _) async {},
      lock: ref.read(sessionRefreshLockProvider),
    );
    var name = address.display;
    var displayName = '';
    var user = username;
    var extension = '';
    var version = state.version;
    try {
      try {
        final boot = await temp.api.getBootstrap();
        if (boot.serverName.trim().isNotEmpty) name = boot.serverName.trim();
        displayName = boot.user.displayName;
        user = boot.user.username;
      } on Object {
        // The name stays the host; the switcher shows it.
      }
      if (version.isEmpty) {
        try {
          version = (await temp.api.getHealth()).version;
        } on Object {
          // Version stays empty when offline.
        }
      }
      try {
        extension = (await temp.api.getWebCallerProfile()).extension?.number ?? '';
      } on Object {
        // No extension, or not allowed: the dial pad says nothing about it.
      }
    } finally {
      temp.close();
    }

    // The key goes to the phone systems before the store is written: leaving
    // this flow while the keyring holds the write deletes nothing the phone
    // systems then commit. A write that fails hands it back.
    final pendingInstall = _pendingInstall;
    _pendingKeyId = null;
    _pendingInstall = null;
    final systems = ref.read(phoneSystemsProvider.notifier);
    try {
      await systems.addAppSession(
        PhoneSystem(
          id: id,
          address: address,
          name: name,
          version: version,
          username: user,
          displayName: displayName,
          extension: extension,
          signedIn: true,
          installKeyId: keyId,
        ),
        current,
      );
    } on Object {
      if (ref.mounted) {
        _pendingKeyId = keyId;
        _pendingInstall = pendingInstall;
      } else if (!setup) {
        await _deleteKeyBestEffort(keyId);
      }
      rethrow;
    }
    _challenge = '';
    _closeConnection();
    if (!ref.mounted) return;
    state = state.copyWith(
      step: SignInStep.done,
      busy: false,
      recoveryCodes: const [],
      signedOutReason: AppSignOutReason.none,
      clearPendingEnrolment: true,
    );
  }

  String _newKeyId() {
    final hex = List<int>.generate(
      16,
      (_) => _random.nextInt(256),
    ).map((b) => b.toRadixString(16).padLeft(2, '0')).join();
    return 'k_$hex';
  }

  static String _newId() => DateTime.now().microsecondsSinceEpoch.toRadixString(36);
}
