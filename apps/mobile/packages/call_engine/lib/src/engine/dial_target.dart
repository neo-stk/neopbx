final RegExp _dialStrip = RegExp(r'[\s()./-]');

/// Codes after which a dialled string may carry a number in international
/// form, plus and all ("#31#+49112", France's "3651+3317"): the codes that
/// hide or show the caller's number for one call and the anonymous prefixes
/// of the server's number plans (Go `numbering.PlusPrefixes`), which take an
/// emergency number in that form. dial_target_test.dart compares this list
/// with the plans.
const List<String> plusPrefixes = ['#31#', '*31#', '3651', '141', '067'];

final RegExp _dialValid = RegExp(
  '^(?:\\+|${plusPrefixes.map((p) => '${RegExp.escape(p)}\\+').join('|')})?[0-9*#]{1,32}\$',
);
final RegExp _dtmfValid = RegExp(r'^[0-9*#A-D]+$', caseSensitive: false);

/// Cleans a dialled string into a SIP user target, or returns null if invalid.
///
/// Mirrors `web-ui/src/lib/softphone/sip.ts` (`dialTarget`): whitespace,
/// parentheses, dots, slashes and hyphens are stripped; digits, `*`, `#` and
/// a `+` at the start or right after one of [plusPrefixes] are accepted, up
/// to 32 characters after it.
String? dialTarget(String input) {
  final cleaned = input.replaceAll(_dialStrip, '');
  if (!_dialValid.hasMatch(cleaned)) {
    return null;
  }
  return cleaned;
}

/// Validates and normalizes DTMF tones (`0-9`, `*`, `#`, `A-D`), or returns null.
String? normalizeDtmfTones(String tones) {
  if (!_dtmfValid.hasMatch(tones)) {
    return null;
  }
  return tones.toUpperCase();
}
