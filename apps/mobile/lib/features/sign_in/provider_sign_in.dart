import 'dart:async';
import 'dart:math';

import '../../core/api/api_caller.dart';
import '../../core/api/generated/neopbx_api.g.dart';
import '../../core/phone_systems/connection.dart';
import '../../core/platform/browser_sign_in.dart';

/// How a sign-in through an identity provider ended.
enum ProviderOutcome {
  /// The app holds a token pair now.
  signedIn,

  /// The person closed the browser.
  cancelled,

  /// The server cannot sign an app in through a provider.
  unsupported,

  /// The provider or the server refused, or the answer did not fit.
  failed,
}

/// Outcome of one [ProviderSignIn.run] attempt.
class ProviderSignInResult {
  const ProviderSignInResult({required this.outcome, this.tokens, this.errorCode, this.serverMessage = ''});

  final ProviderOutcome outcome;
  final AppTokenPair? tokens;
  final String? errorCode;
  final String serverMessage;
}

/// Signs the app in through an identity provider in the system browser over
/// the native app routes (`docs/app-sign-in.md`, "Identity provider"):
///
/// 1. `POST /api/app/sign-in/provider/start` with PKCE S256 challenge, random
///    `state`, `return_url`, `install` (carrying the phone's recognizable label
///    such as `NeoPBX on Pixel 9`), and a DPoP proof (no `ath`).
/// 2. Validate that `browser_url` belongs to this server's exact origin and
///    `/api/app/sign-in/provider/browser?ticket=...`, and open it right away
///    in `ASWebAuthenticationSession` (iOS) or Auth Tab / Custom Tabs
///    (Android); the launch ticket works once and expires after two minutes.
/// 3. After the person signs in at the provider and answers the server's
///    confirmation page (which names `install.name`, the account and the
///    server), receive the return URL with `#code=...&state=...` (or
///    `#error=sign_in_cancelled&state=...` when the person taps Cancel, or
///    `#error=...&state=...` on refusal); verify exact return URL, absence of
///    query parameters, absence of duplicate fragment keys, and constant-time
///    state equality. Treat `sign_in_cancelled` as a cancel, not a failure.
/// 4. Exchange the one-time code via `POST /api/app/sign-in/provider/exchange`
///    with `code`, `code_verifier`, `state`, `return_url`, and a fresh DPoP
///    proof signed by the same install key.
/// 5. Discard state, verifier, and code immediately.
class ProviderSignIn {
  ProviderSignIn(this.browser, {Random? random, this.browserTimeout = const Duration(minutes: 10)})
    : _random = random ?? Random.secure();

  final BrowserSignIn browser;
  final Random _random;
  final Duration browserTimeout;

  Future<ProviderSignInResult> run(
    ServerConnection connection, {
    required String providerId,
    required String returnUrl,
    required AppInstall install,
  }) async {
    final returnUri = Uri.tryParse(returnUrl);
    if (returnUri == null || returnUri.scheme.isEmpty) {
      return const ProviderSignInResult(outcome: ProviderOutcome.unsupported);
    }

    final pkce = Pkce.random(_random);
    final state = Pkce.random(_random).verifier;

    final StartAppProviderSignInData started;
    try {
      started = await connection.api.startAppProviderSignIn(
        body: StartAppProviderSignInBody(
          providerId: providerId,
          returnUrl: returnUrl,
          state: state,
          codeChallenge: pkce.challenge,
          install: install,
        ),
      );
    } on ApiException catch (e) {
      if (e.code == 'app_return_invalid' || e.code == 'provider_unavailable' || e.status == 404) {
        return ProviderSignInResult(outcome: ProviderOutcome.unsupported, errorCode: e.code, serverMessage: e.message);
      }
      rethrow;
    }

    final browserUri = Uri.tryParse(started.browserUrl);
    final baseUri = connection.address.uri;
    final ticketValues = browserUri?.queryParametersAll['ticket'];
    if (browserUri == null ||
        browserUri.scheme != baseUri.scheme ||
        browserUri.host != baseUri.host ||
        browserUri.port != baseUri.port ||
        browserUri.userInfo.isNotEmpty ||
        browserUri.hasFragment ||
        browserUri.path != '/api/app/sign-in/provider/browser' ||
        browserUri.queryParametersAll.length != 1 ||
        ticketValues == null ||
        ticketValues.length != 1 ||
        ticketValues.single.isEmpty) {
      return const ProviderSignInResult(outcome: ProviderOutcome.failed);
    }

    final Uri? back;
    try {
      back = await browser.authenticate(browserUri).timeout(browserTimeout);
    } on TimeoutException {
      return const ProviderSignInResult(outcome: ProviderOutcome.failed, errorCode: 'sign_in_ended');
    }
    if (back == null) {
      return const ProviderSignInResult(outcome: ProviderOutcome.cancelled);
    }

    if (back.scheme != returnUri.scheme ||
        back.host != returnUri.host ||
        back.path != returnUri.path ||
        back.hasQuery) {
      return const ProviderSignInResult(outcome: ProviderOutcome.failed);
    }

    final params = parseFragmentStrict(back.fragment);
    if (params == null) {
      return const ProviderSignInResult(outcome: ProviderOutcome.failed);
    }
    final gotState = params['state'];
    if (gotState == null || !constantTimeEqual(gotState, state)) {
      return const ProviderSignInResult(outcome: ProviderOutcome.failed);
    }
    final err = params['error'];
    if (err != null && err.isNotEmpty) {
      if (err == 'sign_in_cancelled') {
        return const ProviderSignInResult(outcome: ProviderOutcome.cancelled);
      }
      return ProviderSignInResult(outcome: ProviderOutcome.failed, errorCode: err);
    }
    final code = params['code'];
    if (code == null || code.isEmpty) {
      return const ProviderSignInResult(outcome: ProviderOutcome.failed);
    }

    try {
      final pair = await connection.api.exchangeAppProviderSignIn(
        body: ExchangeAppProviderSignInBody(
          code: code,
          codeVerifier: pkce.verifier,
          state: state,
          returnUrl: returnUrl,
        ),
      );
      return ProviderSignInResult(outcome: ProviderOutcome.signedIn, tokens: pair);
    } on ApiException catch (e) {
      if (e.code == 'app_update_required' || e.code == 'app_https_required') {
        rethrow;
      }
      return ProviderSignInResult(outcome: ProviderOutcome.failed, errorCode: e.code, serverMessage: e.message);
    }
  }

  /// Parses an `application/x-www-form-urlencoded` fragment and rejects
  /// duplicate keys or malformed percent encoding.
  static Map<String, String>? parseFragmentStrict(String fragment) {
    if (fragment.isEmpty) return null;
    final out = <String, String>{};
    for (final piece in fragment.split('&')) {
      if (piece.isEmpty) return null;
      final eq = piece.indexOf('=');
      if (eq <= 0) return null;
      final String key;
      final String value;
      try {
        key = Uri.decodeQueryComponent(piece.substring(0, eq));
        value = Uri.decodeQueryComponent(piece.substring(eq + 1));
      } on ArgumentError {
        return null;
      } on FormatException {
        // Bytes that are not UTF-8.
        return null;
      }
      if (out.containsKey(key)) return null;
      out[key] = value;
    }
    return out;
  }

  static bool constantTimeEqual(String a, String b) {
    if (a.length != b.length) return false;
    var diff = 0;
    for (var i = 0; i < a.length; i++) {
      diff |= a.codeUnitAt(i) ^ b.codeUnitAt(i);
    }
    return diff == 0;
  }
}
