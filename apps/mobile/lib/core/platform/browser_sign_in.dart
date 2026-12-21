import 'dart:convert';
import 'dart:math';

import 'package:crypto/crypto.dart';
import 'package:flutter/services.dart';

/// The scheme the server sends the system browser back to after an
/// identity provider's sign-in: `org.neopbx.app:/sign-in?code=...`.
const appRedirectScheme = 'org.neopbx.app';

/// The address the server sends the browser back to.
const appRedirectUri = '$appRedirectScheme:/sign-in';

/// Opens a sign-in page in the system browser (ASWebAuthenticationSession on
/// iOS, the default browser on Android) and waits until the page sends the
/// browser to [appRedirectScheme].
abstract interface class BrowserSignIn {
  /// The address the browser was sent back to, or null when the person
  /// closed the page.
  Future<Uri?> authenticate(Uri start);
}

/// A [BrowserSignIn] whose page is a window of its own, a computer's browser: closing it tells the app
/// nothing, so the person gives the sign-in up in the app (#779). On a phone the system's own page has
/// a way to close it.
abstract interface class BrowserSignInCancel implements BrowserSignIn {
  /// Ends the waiting [authenticate] as if the page had been closed.
  void cancel();
}

/// No browser could open the sign-in page: none is installed or turned on
/// (Android answers `no_browser`), or the computer has no default browser.
class NoBrowserException implements Exception {
  const NoBrowserException();

  @override
  String toString() => 'NoBrowserException: no browser opened the sign-in page';
}

/// [BrowserSignIn] through the app's platform channel
/// `org.neopbx.app/browser_sign_in` (ios/Runner/BrowserSignIn.swift,
/// android/.../BrowserSignIn.kt).
class PlatformBrowserSignIn implements BrowserSignIn {
  const PlatformBrowserSignIn();

  static const channel = MethodChannel('org.neopbx.app/browser_sign_in');

  @override
  Future<Uri?> authenticate(Uri start) async {
    final String? result;
    try {
      result = await channel.invokeMethod<String>('authenticate', {
        'url': start.toString(),
        'callbackScheme': appRedirectScheme,
      });
    } on PlatformException catch (e) {
      if (e.code == 'no_browser') throw const NoBrowserException();
      rethrow;
    }
    return result == null ? null : Uri.tryParse(result);
  }
}

/// A PKCE pair (RFC 7636, S256): the app keeps [verifier] and sends
/// [challenge], so only the app that started a sign-in can finish it.
class Pkce {
  Pkce(this.verifier) : challenge = challengeOf(verifier);

  /// A new pair with 32 random bytes.
  factory Pkce.random([Random? random]) {
    final r = random ?? Random.secure();
    return Pkce(_base64Url(List<int>.generate(32, (_) => r.nextInt(256))));
  }

  final String verifier;
  final String challenge;

  static String challengeOf(String verifier) => _base64Url(sha256.convert(ascii.encode(verifier)).bytes);

  static String _base64Url(List<int> bytes) => base64Url.encode(bytes).replaceAll('=', '');
}
