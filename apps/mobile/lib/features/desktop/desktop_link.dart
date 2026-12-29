import 'package:flutter/foundation.dart';

import '../dialpad/number_format.dart';

/// What a link the system hands the desktop app asks for.
@immutable
sealed class DesktopLink {
  const DesktopLink();
}

/// A setup or invitation link (`neopbx://enrol#...`, `neopbx://invite#...`):
/// the sign-in screen asks whose account it is.
final class SetupLink extends DesktopLink {
  const SetupLink(this.raw);

  final String raw;
}

/// The system browser's way back after an identity provider's sign-in
/// (`org.neopbx.app:/sign-in#...`).
final class SignInReturnLink extends DesktopLink {
  const SignInReturnLink(this.uri);

  final Uri uri;
}

/// The fax printer's link (`neopbx-fax://printouts`): something was
/// printed while the app was closed. It carries nothing; the app comes up
/// and the printouts come over from the program at sign-in (#1720).
final class FaxWakeLink extends DesktopLink {
  const FaxWakeLink();
}

/// A click on one of the app's notifications on Windows (`neopbx://message?...`,
/// message_notifications.dart). [key] says whether the app made it (messageLinkKeyProvider).
final class MessageLink extends DesktopLink {
  const MessageLink({required this.systemId, required this.conversationId, required this.key});

  final String systemId;
  final String conversationId;
  final String key;
}

/// The uninstaller asks the running app to quit (`neopbx.exe --quit`,
/// #2351). Only a program on this computer can start the app with it: it is
/// no link a web page can open.
final class QuitRequest extends DesktopLink {
  const QuitRequest();
}

/// A phone link from another program: `tel:`, `callto:` or `sip:`. It never
/// calls by itself: the app asks first.
final class PhoneLink extends DesktopLink {
  const PhoneLink({required this.number, required this.scheme});

  /// The number as the dial pad takes it.
  final String number;

  /// `tel`, `callto` or `sip`.
  final String scheme;

  @override
  bool operator ==(Object other) => other is PhoneLink && other.number == number && other.scheme == scheme;

  @override
  int get hashCode => Object.hash(number, scheme);

  @override
  String toString() => 'PhoneLink($scheme, $number)';
}

final _phoneScheme = RegExp(r'^(tel|callto|sips?):(?://)?([^?;]*)', caseSensitive: false);

/// A # with text after it: a fragment, no key of the number.
final _textAfterHash = RegExp(r'#[^#]*[^0-9+*#()\s./-].*$');

/// What [raw] asks for, or null for anything else (a file name, another
/// program's switch, a link of another kind).
DesktopLink? classifyDesktopLink(String raw) {
  final text = raw.trim();
  if (text.isEmpty || text.length > 4096) return null;
  if (text == '--quit') return const QuitRequest();
  final lower = text.toLowerCase();
  if (lower == 'neopbx-fax://printouts' || lower == 'neopbx-fax://printouts/') return const FaxWakeLink();
  if (lower.startsWith('neopbx://message')) {
    final query = Uri.tryParse(text)?.queryParameters ?? const {};
    if (query case {'system': final systemId, 'conversation': final conversationId, 'key': final key}
        when systemId.isNotEmpty && conversationId.isNotEmpty) {
      return MessageLink(systemId: systemId, conversationId: conversationId, key: key);
    }
    return null;
  }
  if (lower.startsWith('neopbx://enrol') || lower.startsWith('neopbx://invite')) return SetupLink(text);
  if (lower.startsWith('org.neopbx.app:/sign-in') || lower.startsWith('org.neopbx.app:/oauth/callback')) {
    final uri = Uri.tryParse(text);
    return uri == null ? null : SignInReturnLink(uri);
  }
  final m = _phoneScheme.firstMatch(text);
  if (m == null) return null;
  var scheme = m.group(1)!.toLowerCase();
  if (scheme == 'sips') scheme = 'sip';
  var target = m.group(2)!;
  if (scheme == 'sip') {
    // sip:202@pbx.example.com: the number is the user part.
    final at = target.indexOf('@');
    if (at >= 0) target = target.substring(0, at);
  }
  String decoded;
  try {
    decoded = Uri.decodeComponent(target);
  } on ArgumentError {
    return null;
  } on FormatException {
    return null;
  }
  // tel:#31#112: the # belongs to the number, also where a page does not write
  // it as %23
  final number = extractPastedPhoneNumber(decoded.replaceFirst(_textAfterHash, ''));
  if (number == null || number.isEmpty) return null;
  return PhoneLink(number: number, scheme: scheme);
}
