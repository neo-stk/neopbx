import 'dart:async';

import '../../core/platform/browser_sign_in.dart';
import '../../core/platform/desktop_platform.dart';

/// [BrowserSignIn] on a computer: the identity provider's page opens in the
/// person's default browser, and the server sends the browser back to
/// `org.neopbx.app:/sign-in#...`. The system hands that link to the app (a
/// second start passes it to the running one), and [complete] finishes the
/// sign-in that waits for it. The sign-in's code is single use and lives two
/// minutes; a sign-in nobody finishes ends after [timeout], as long as the
/// server waits (its sign-in lifetime), with a [TimeoutException] the
/// caller tells from a cancel (#1422).
class DesktopBrowserSignIn implements BrowserSignInCancel {
  DesktopBrowserSignIn({Future<bool> Function(Uri url)? open, this.timeout = const Duration(minutes: 10)})
    : _open = open ?? openInSystemBrowser;

  final Future<bool> Function(Uri url) _open;
  final Duration timeout;
  Completer<Uri?>? _pending;

  /// Whether a sign-in waits for the browser.
  bool get waiting => _pending != null;

  @override
  Future<Uri?> authenticate(Uri start) async {
    // One sign-in at a time: an older one that still waits gives up.
    _finish(null);
    final pending = _pending = Completer<Uri?>();
    if (!await _open(start)) {
      _finish(null);
      throw const NoBrowserException();
    }
    return pending.future.timeout(
      timeout,
      onTimeout: () {
        if (identical(_pending, pending)) _pending = null;
        throw TimeoutException('the sign-in in the browser took too long', timeout);
      },
    );
  }

  @override
  void cancel() => _finish(null);

  /// Hands the browser's way back to the waiting sign-in. False when none
  /// waits (an old or foreign link), and nothing happens.
  bool complete(Uri uri) {
    if (uri.scheme != appRedirectScheme) return false;
    return _finish(uri);
  }

  bool _finish(Uri? uri) {
    final pending = _pending;
    _pending = null;
    if (pending == null || pending.isCompleted) return false;
    pending.complete(uri);
    return true;
  }
}
