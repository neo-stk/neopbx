import 'dart:async';
import 'dart:math';

import '../../core/api/api_caller.dart';
import '../../core/api/generated/neopbx_api.g.dart';
import '../../core/phone_systems/connection.dart';
import '../../core/platform/browser_sign_in.dart';
import 'provider_sign_in.dart';
import 'sign_in_controller.dart';

/// How a step-up through the identity provider ended.
enum ProviderStepUpOutcome {
  /// The server counts the app session as stepped up now.
  confirmed,

  /// The person closed the browser.
  cancelled,

  /// It did not work; [ProviderStepUpResult.reason] says why when known.
  failed,
}

/// The server's reasons, as in `docs/identity.md` ("Step-up"): the
/// provider let the person through on an older sign-in, someone else signed
/// in there, it took too long, the provider said no, it did not say when the
/// person signed in (only its administrator can change that), it cannot be
/// reached, or the app session ended meanwhile; or no browser on this device
/// could open the provider's page.
enum ProviderStepUpReason {
  notSignedInAgain,
  otherPerson,
  tooLate,
  refused,
  noSignInTime,
  unavailable,
  signedOut,
  noBrowser,
}

ProviderStepUpReason _reasonOf(String? code) => switch (code) {
  'not_signed_in_again' => ProviderStepUpReason.notSignedInAgain,
  'other_person' => ProviderStepUpReason.otherPerson,
  'too_late' || 'sign_in_ended' => ProviderStepUpReason.tooLate,
  'no_sign_in_time' => ProviderStepUpReason.noSignInTime,
  'unavailable' || 'provider_unavailable' => ProviderStepUpReason.unavailable,
  'signed_out' => ProviderStepUpReason.signedOut,
  _ => ProviderStepUpReason.refused,
};

class ProviderStepUpResult {
  const ProviderStepUpResult(this.outcome, [this.reason]);

  final ProviderStepUpOutcome outcome;
  final ProviderStepUpReason? reason;
}

/// Steps the app session up through the account's identity provider in the
/// system browser (`docs/app-sign-in.md`, "Step-up through the identity
/// provider"):
///
/// 1. `POST /api/app/step-up/provider/start` with an S256 PKCE challenge,
///    a random `state` and a return address the server registered.
/// 2. Check that `browser_url` is this server's
///    `/api/app/step-up/provider/browser?ticket=...` and open it in the
///    system browser (ASWebAuthenticationSession, Auth Tab or Custom Tabs,
///    the computer's browser); never in a web view inside the app.
/// 3. The browser comes back with `#code=...&state=...` or
///    `#error=...&state=...`. Check the address and the state.
/// 4. Hand the code in with `POST /api/app/step-up` (`provider`), with the
///    verifier, the state and the return address. The code works once,
///    for this app session.
class ProviderStepUp {
  ProviderStepUp(this.browser, {Random? random, this.browserTimeout = const Duration(minutes: 10)})
    : _random = random ?? Random.secure();

  final BrowserSignIn browser;
  final Random _random;
  final Duration browserTimeout;

  Future<ProviderStepUpResult> run(ServerConnection connection) async {
    final discovery = await connection.api.discoverAppSignIn();
    final returnUrl = pickSupportedReturnUrl(discovery.returnUrls);
    final returnUri = returnUrl == null ? null : Uri.tryParse(returnUrl);
    if (returnUrl == null || returnUri == null) {
      return const ProviderStepUpResult(ProviderStepUpOutcome.failed, ProviderStepUpReason.unavailable);
    }
    final pkce = Pkce.random(_random);
    final state = Pkce.random(_random).verifier;

    final StartAppStepUpAtProviderData started;
    try {
      started = await connection.api.startAppStepUpAtProvider(
        body: StartAppStepUpAtProviderBody(returnUrl: returnUrl, state: state, codeChallenge: pkce.challenge),
      );
    } on ApiException catch (e) {
      return ProviderStepUpResult(ProviderStepUpOutcome.failed, _reasonOf(e.code));
    }

    final browserUri = Uri.tryParse(started.browserUrl);
    final base = connection.address.uri;
    final tickets = browserUri?.queryParametersAll['ticket'];
    if (browserUri == null ||
        browserUri.scheme != base.scheme ||
        browserUri.host != base.host ||
        browserUri.port != base.port ||
        browserUri.userInfo.isNotEmpty ||
        browserUri.hasFragment ||
        browserUri.path != '/api/app/step-up/provider/browser' ||
        browserUri.queryParametersAll.length != 1 ||
        tickets == null ||
        tickets.length != 1 ||
        tickets.single.isEmpty) {
      return const ProviderStepUpResult(ProviderStepUpOutcome.failed, ProviderStepUpReason.refused);
    }

    final Uri? back;
    try {
      back = await browser.authenticate(browserUri).timeout(browserTimeout);
    } on TimeoutException {
      return const ProviderStepUpResult(ProviderStepUpOutcome.failed, ProviderStepUpReason.tooLate);
    } on NoBrowserException {
      return const ProviderStepUpResult(ProviderStepUpOutcome.failed, ProviderStepUpReason.noBrowser);
    }
    if (back == null) return const ProviderStepUpResult(ProviderStepUpOutcome.cancelled);
    if (back.scheme != returnUri.scheme ||
        back.host != returnUri.host ||
        back.path != returnUri.path ||
        back.hasQuery) {
      return const ProviderStepUpResult(ProviderStepUpOutcome.failed, ProviderStepUpReason.refused);
    }
    final params = ProviderSignIn.parseFragmentStrict(back.fragment);
    final gotState = params?['state'];
    if (params == null || gotState == null || !ProviderSignIn.constantTimeEqual(gotState, state)) {
      return const ProviderStepUpResult(ProviderStepUpOutcome.failed, ProviderStepUpReason.refused);
    }
    final error = params['error'];
    if (error != null && error.isNotEmpty) {
      return ProviderStepUpResult(ProviderStepUpOutcome.failed, _reasonOf(error));
    }
    final code = params['code'];
    if (code == null || code.isEmpty) {
      return const ProviderStepUpResult(ProviderStepUpOutcome.failed, ProviderStepUpReason.refused);
    }
    try {
      await connection.api.stepUpAppSession(
        body: StepUpAppSessionBody(
          provider: AppProviderStepUpProof(code: code, codeVerifier: pkce.verifier, state: state, returnUrl: returnUrl),
        ),
      );
    } on ApiException catch (e) {
      if (e.status == 401) {
        return const ProviderStepUpResult(ProviderStepUpOutcome.failed, ProviderStepUpReason.signedOut);
      }
      // The code ran out (a minute) or was used: start again
      return const ProviderStepUpResult(ProviderStepUpOutcome.failed, ProviderStepUpReason.tooLate);
    }
    return const ProviderStepUpResult(ProviderStepUpOutcome.confirmed);
  }
}
