import 'package:flutter/foundation.dart' show visibleForTesting;

import '../calls/emergency_numbers.dart';

const _maxPasteChars = 4096;
const _maxSmartPasteRawChars = 320;

final _nonDialChars = RegExp(r'[^\d+*#]');
final _hasDigit = RegExp(r'\d');
final _rloOverride = RegExp(r'\u202E');
final _bidiControls = RegExp(r'[\u00AD\u061C\u200B-\u200F\u202A-\u202E\u2060-\u206F\uFEFF\uFFF9-\uFFFB]');
final _unicodeDashes = RegExp(r'[\u2010-\u2015\u2212\uFE58\uFE63\uFF0D]');
final _unicodeSpaces = RegExp(r'[\u00A0\u1680\u2000-\u200A\u202F\u205F\u3000]');
final _nonAsciiNumber = RegExp(r'(?![0-9])\p{N}', unicode: true);
final _leadingServiceCode = RegExp(r'^(?:#31#|\*31#|\*67|\*82)+');
final _trunkPrefix = RegExp(r'^(\+\d{1,3})\s*\(0\)');
final _internationalDoubleZero = RegExp(r'^00(?=[1-9]\d[\d\s\-()/.]*\d)');
final _pastedUriScheme = RegExp(r'^(tel|callto|sip|sips):(?://)?', caseSensitive: false);
final _embeddedPhoneUri = RegExp(
  r'(?<![\p{L}\p{N}\p{M}_])(tel|callto|sip|sips):(?://)?[^\s<>)"\x27]+',
  caseSensitive: false,
  unicode: true,
);
final _pastedPostDial = RegExp(r'[,;]|(?<=\d)\s*(?:[pPwWxX]|ext\.?(?:\s|$))');
final _leadingPhoneLabel = RegExp(
  r'^(?:tel(?:ephone|efon)?|phone|call|fax|mob(?:ile)?)\.?\s*:?\s+',
  caseSensitive: false,
);
final _directPhoneChars = RegExp(r'^[\d\s+*#()\-/.]+$');
final _nonPhoneDisplayChars = RegExp(r'[^\d\s+()\-/.]');
final _nonNumberChars = RegExp(r'[^\d+]');
final _plainNumber = RegExp(r'^\+?\d+$');
final _urlPattern = RegExp(
  r'(?<![A-Za-z0-9+.-])(?!tel:|callto:|sip:|sips:)[A-Za-z][A-Za-z0-9+.-]*://\S+'
  r'|\b(?:mailto|javascript|data|blob|about):\S+'
  r'|\bwww\.\S+'
  r'|(?<![A-Za-z0-9.@_-])(?:[A-Za-z0-9-]+\.){1,32}[A-Za-z]{2,24}(?::\d{1,5})?(?:[/?#]\S*)',
  caseSensitive: false,
);
final _emailPattern = RegExp(
  r'(?<![A-Za-z0-9._%+-])[A-Za-z0-9._%+-]{1,128}@[A-Za-z0-9-]+(?:\.[A-Za-z0-9-]+)*\.[A-Za-z]{2,24}\b',
);
final _isoDatePattern = RegExp(r'\b\d{4}-\d{1,2}-\d{1,2}(?:[T\s]\d{1,2}:\d{2}(?::\d{2})?)?\b');
final _dottedOrSlashedDate = RegExp(r'\b(?:\d{1,2}[./]\d{1,2}[./]\d{2,4}|\d{4}[./]\d{1,2}[./]\d{1,2})\b');
final _dashedDate = RegExp(r'^\d{1,2}-\d{1,2}-\d{2,4}$');
final _timePattern = RegExp(r'\b\d{1,2}:\d{2}(?::\d{2})?\b');
final _ipv4Pattern = RegExp(r'\b(?:\d{1,3}\.){3}\d{1,3}(?::\d+)?(?:/\S*)?');
final _currencyOrPercent = RegExp(
  r'(?:[$€£¥]\s*\d+(?:[.,]\d{1,2})?|\b\d+(?:[.,]\d{1,2})\s*(?:[$€£¥%]|EUR|USD|GBP|CHF)\b)',
  caseSensitive: false,
);
final _decimalNumber = RegExp(r'^\d+[.,]\d{1,2}$');

/// Four to eight digits, not starting with 0 or +, also written in groups
/// ("482 913"): a sign-in code or TAN far more often than a phone number.
/// Tested on the number as dialled. Smart paste never offers it by itself;
/// Paste still takes it.
final _codeLike = RegExp(r'^[1-9]\d{3,7}$');
final _semverLike = RegExp(r'^v?\d{1,3}\.\d{1,3}\.\d{1,3}$', caseSensitive: false);
final _sentenceCandidate = RegExp(
  r'(?<![\p{L}\p{N}\p{M}_@])(?:(?:#31#|\*31#|\*67|\*82)\s*)?(?:\+\d{1,3}(?:\s*\(0\))?|\(\d{1,5}\)|\d)[\d\s\-()/.]{1,28}\d(?![\p{L}\p{N}\p{M}_])',
  unicode: true,
);
final _precedingMixedAlnum = RegExp(r'(?:\+\s*)?(?:\d[\p{L}]|[\p{L}]\d)[\p{L}\d]*[\s\-()/.]*$', unicode: true);

/// Short numbers a pasted text may hold as a number: emergency numbers
/// around the world and every emergency number of the countries a NeoPBX
/// server can be in (#1284), the same as the app's list without a server's
/// own (P90).
final Set<String> proseEmergencyNumbers = {
  '000',
  '061',
  '080',
  '091',
  '092',
  '100',
  '101',
  '102',
  '103',
  '104',
  '105',
  '107',
  '108',
  '110',
  '111',
  '112',
  '113',
  '114',
  '115',
  '117',
  '118',
  '119',
  '120',
  '122',
  '128',
  '133',
  '140',
  '141',
  '142',
  '143',
  '144',
  '145',
  '147',
  '150',
  '155',
  '158',
  '190',
  '191',
  '192',
  '193',
  '196',
  '197',
  '199',
  '911',
  '997',
  '998',
  '999',
  '1414',
  '1415',
  '1530',
  '1669',
  '116000',
  '116117',
  for (final c in EmergencyNumbers.serverCountries) ...EmergencyNumbers.byCountry[c]!,
};

final _spacedSlash = RegExp(r'\s/|/\s');

/// What only goes before a number: a code that hides or shows the caller's
/// number, the 9 for an outside line, a country or area code.
final _dialPrefix = RegExp(r'^(?:[*#]\d{2}#?|3651|141|067)?9?(?:\+\d{0,6}|00\d{0,6}|0\d{0,5}|\d)?$');

/// A few digits with a slash and no area code before it, such as "1/12", "24/7"
/// or "9/11": a date, a fraction, nobody's number.
bool _isFraction(String text) => _fraction.hasMatch(text) && text.replaceAll(RegExp(r'\D'), '').length <= 6;
final _fraction = RegExp(r'^\s*[1-9][\d\s]*(?:/[\d\s]+)+$');

/// Whether [text] holds an emergency number or help line beside another
/// number: "030 23125 417 / 112" is not one number to dial. What only goes
/// before a number is none, so "0711/112", "0049/112" and "#31#/112" stay one,
/// and so does "030 23125 - 112": that is how an extension is written.
bool holdsSeparateHelpNumber(String text) {
  final t = _sanitizePasteText(text);
  final parts = [
    for (final p in t.split('/'))
      if (_hasDigit.hasMatch(p)) p.trim(),
  ];
  bool help(String part) => proseEmergencyNumbers.contains(part.replaceAll(' ', ''));
  if (parts.length < 2 || !parts.any(help)) return false;
  final before = parts.take(parts.length - 1).join().replaceAll(RegExp(r'[\s()]'), '');
  if (!help(parts.first) && help(parts.last) && _dialPrefix.hasMatch(before)) return false;
  if (parts.length == 2) return true;
  // Of several groups some look like one: "06 / 39 / 98 / 17 / 78",
  // "0800 / 100 / 2030"
  return _spacedSlash.hasMatch(t) && [parts.first, parts.last].any((p) => help(p) && p.length > 2);
}

String _sanitizePasteText(String raw) =>
    raw.replaceAll(_bidiControls, '').replaceAll(_unicodeDashes, '-').replaceAll(_unicodeSpaces, ' ').trim();

/// The characters a dial string keeps: digits, a leading plus (or plus right
/// after a service prefix such as `#31#`), star and hash.
String dialDigits(String value) {
  final raw = value.replaceAll(_nonDialChars, '');
  if (!raw.contains('+')) return raw;
  final serviceMatch = _leadingServiceCode.firstMatch(raw);
  if (serviceMatch != null) {
    final prefix = raw.substring(0, serviceMatch.end);
    final rest = raw.substring(serviceMatch.end);
    final restPlus = rest.startsWith('+');
    final restWithoutPlus = rest.replaceAll('+', '');
    return restPlus ? '$prefix+$restWithoutPlus' : '$prefix$restWithoutPlus';
  }
  final leadingPlus = raw.startsWith('+');
  final withoutPlus = raw.replaceAll('+', '');
  return leadingPlus ? '+$withoutPlus' : withoutPlus;
}

/// A pasted or shared number as the dial pad takes it: "+49 (0)30 231 25-000"
/// becomes "+493023125000". URI wrappers (`tel:`, `sip:`) and post-dial pause
/// or parameter suffixes are stripped first so a pasted link never merges
/// parameters or pause digits into the called number. Letters stay when there
/// are no digits, so a pasted name still searches.
String normalizePastedNumber(String value) {
  var text = value.replaceAll(_bidiControls, '').trim();
  final schemeMatch = _pastedUriScheme.firstMatch(text);
  if (schemeMatch != null) {
    final scheme = schemeMatch.group(1)!.toLowerCase();
    text = text.substring(schemeMatch.end);
    final queryIdx = text.indexOf('?');
    if (queryIdx >= 0) text = text.substring(0, queryIdx);
    final semiIdx = text.indexOf(';');
    if (semiIdx >= 0) text = text.substring(0, semiIdx);
    if (scheme == 'sip' || scheme == 'sips') {
      final atIdx = text.indexOf('@');
      if (atIdx >= 0) text = text.substring(0, atIdx);
    }
    if (text.contains('%')) {
      try {
        text = Uri.decodeComponent(text);
      } on ArgumentError {
        // Keep undecoded text when percent escapes are malformed.
      } on FormatException {
        // Or are not UTF-8.
      }
    }
    text = text.replaceAll(_bidiControls, '').trim();
  }
  if (!_hasDigit.hasMatch(text)) return text;
  final pauseMatch = _pastedPostDial.firstMatch(text);
  if (pauseMatch != null) {
    text = text.substring(0, pauseMatch.start).trim();
  }
  return _cleanDialChunk(text);
}

/// Removes the national prefix in brackets after a country code, which is not
/// dialled: "+49 (0)30 ...", not "+39 (0)6 ...".
String _withoutTrunkZero(String text) => text.replaceFirstMapped(
  _trunkPrefix,
  (m) => EmergencyNumbers.keepsZero(m[1]!.substring(1), text.substring(m.end)) ? m[0]! : m[1]!,
);

/// Cleans a phone-number-like chunk: strips leading service code temporarily,
/// converts international `00` to `+` (without altering `000`), removes `(0)`
/// after a country code, and returns dialable characters.
/// The codes before a pasted number as one code the server reads: #31#
/// hides the caller's number and *31# shows it (3GPP). North America's *67
/// (hide) becomes #31#, its *82 (show) is dropped, and when the codes
/// disagree the number stays hidden.
String _presentation(String codes) {
  if (codes.contains('#31#') || codes.contains('*67')) return '#31#';
  return codes.contains('*31#') ? '*31#' : '';
}

String _cleanDialChunk(String text) {
  var body = text.trim();
  var servicePrefix = '';
  final serviceMatch = _leadingServiceCode.firstMatch(body);
  if (serviceMatch != null) {
    servicePrefix = _presentation(serviceMatch[0]!);
    body = body.substring(serviceMatch.end).trimLeft();
  }
  if (_internationalDoubleZero.hasMatch(body)) {
    body = '+${body.substring(2)}';
  }
  body = _withoutTrunkZero(body);
  return dialDigits('$servicePrefix$body');
}

String? _unwrapPhoneUri(String uriText) {
  final schemeMatch = _pastedUriScheme.firstMatch(uriText);
  if (schemeMatch == null) return null;
  final prefix = uriText.substring(0, schemeMatch.end);
  final scheme = schemeMatch.group(1)!.toLowerCase();
  // RFC 3966 tel: URIs have no // authority component.
  if (scheme == 'tel' && prefix.endsWith('//')) return null;
  var body = uriText.substring(schemeMatch.end);
  final queryIdx = body.indexOf('?');
  if (queryIdx >= 0) body = body.substring(0, queryIdx);
  final semiIdx = body.indexOf(';');
  if (semiIdx >= 0) body = body.substring(0, semiIdx);
  if (scheme == 'sip' || scheme == 'sips') {
    final atIdx = body.indexOf('@');
    if (atIdx >= 0) body = body.substring(0, atIdx);
  }
  if (body.contains('%')) {
    try {
      body = Uri.decodeComponent(body);
    } on ArgumentError {
      // Keep undecoded text when percent escapes are malformed.
    } on FormatException {
      // Or are not UTF-8.
    }
  }
  if (body.contains(_rloOverride)) return null;
  body = _sanitizePasteText(body);
  if (body.isEmpty || _nonAsciiNumber.hasMatch(body)) return null;
  return body;
}

bool _looksLikeNonPhoneToken(String token) {
  final t = token.trim();
  if (t.isEmpty || _isFraction(t) || holdsSeparateHelpNumber(t)) return true;
  if (_isoDatePattern.stringMatch(t) == t) return true;
  if (_dottedOrSlashedDate.stringMatch(t) == t) return true;
  if (_dashedDate.hasMatch(t)) return true;
  if (_timePattern.stringMatch(t) == t) return true;
  if (_ipv4Pattern.stringMatch(t) == t) return true;
  if (_decimalNumber.hasMatch(t)) return true;
  if (_semverLike.hasMatch(t)) {
    final digits = t.replaceAll(RegExp(r'\D'), '');
    if (digits.length <= 6) return true;
  }
  return false;
}

String? _validateDirectChunk(
  String raw, {
  required int minDigits,
  required int maxDigits,
  bool allowShortEmergency = true,
}) {
  if (raw.contains(_rloOverride)) return null;
  var body = _sanitizePasteText(raw);
  if (body.isEmpty || _nonAsciiNumber.hasMatch(body)) return null;
  if (_pastedUriScheme.hasMatch(body)) {
    final unwrapped = _unwrapPhoneUri(body);
    if (unwrapped == null) return null;
    body = unwrapped;
  }
  body = body.replaceFirst(_leadingPhoneLabel, '').trim();
  final pauseMatch = _pastedPostDial.firstMatch(body);
  if (pauseMatch != null) {
    body = body.substring(0, pauseMatch.start).trim();
  }
  if (body.isEmpty || !_directPhoneChars.hasMatch(body)) return null;
  if (_looksLikeNonPhoneToken(body)) return null;
  final cleaned = _cleanDialChunk(body);
  final digitsOnly = cleaned.replaceAll(RegExp(r'\D'), '');
  if (digitsOnly.isEmpty) return null;
  if (cleaned.startsWith('+') && digitsOnly.length < 3) return null;
  if (digitsOnly.length > maxDigits) return null;
  if (digitsOnly.length >= minDigits) return cleaned;
  if (allowShortEmergency && proseEmergencyNumbers.contains(digitsOnly)) return cleaned;
  return null;
}

String? _extractFromSentence(String raw, {required bool strictSmartPaste}) {
  // Scrub web/app URLs, bare host/path URLs, emails and IPs BEFORE checking for
  // embedded tel:/sip: URIs so a number hidden inside a URL query or path is
  // never extracted.
  var scrubbed = raw.replaceAll(_urlPattern, ' ').replaceAll(_emailPattern, ' ').replaceAll(_ipv4Pattern, ' ');

  for (final uriMatch in _embeddedPhoneUri.allMatches(scrubbed)) {
    final fromUri = _validateDirectChunk(uriMatch.group(0)!, minDigits: strictSmartPaste ? 3 : 2, maxDigits: 18);
    if (fromUri != null) return fromUri;
  }

  scrubbed = _apart(
    scrubbed
        .replaceAll(_isoDatePattern, ' ')
        .replaceAll(_dottedOrSlashedDate, ' ')
        .replaceAll(_timePattern, ' ')
        .replaceAll(_currencyOrPercent, ' '),
  );

  String? best;
  var bestScore = -1;
  for (final m in _sentenceCandidate.allMatches(scrubbed)) {
    final before = scrubbed.substring(0, m.start);
    if (_precedingMixedAlnum.hasMatch(before)) continue;
    final token = m.group(0)!.replaceAll(RegExp(r'[\s\-()/.]+$'), '').trim();
    if (token.isEmpty || _looksLikeNonPhoneToken(token)) continue;
    final cleaned = _cleanDialChunk(token);
    final digitsOnly = cleaned.replaceAll(RegExp(r'\D'), '');
    final len = digitsOnly.length;
    if (len > 16) continue;
    final isEmergency = !strictSmartPaste && proseEmergencyNumbers.contains(digitsOnly);
    final isEmergencySmart = strictSmartPaste && proseEmergencyNumbers.contains(digitsOnly) && raw.trim() == token;
    if (len < 6 && !isEmergency && !isEmergencySmart) continue;
    if (strictSmartPaste && _codeLike.hasMatch(cleaned)) continue;
    if (cleaned.startsWith('+') && len < 5) continue;
    var score = len;
    if (cleaned.startsWith('+')) score += 20;
    if (cleaned.startsWith('0')) score += 10;
    if (token.contains(RegExp(r'[\s\-()/]'))) score += 5;
    if (score > bestScore) {
      bestScore = score;
      best = cleaned;
    }
  }
  return best;
}

/// Extracts and cleans a phone number pasted explicitly onto the dial pad.
/// Strips decoration (`+49 (0)30 23125-417`), `tel:`/`sip:` wrappers and
/// post-dial suffixes, extracts numbers from surrounding text ("call me on
/// 030 23125 417 tomorrow"), keeps emergency numbers (`112`, `tel:112`) and
/// extensions (`202`), and returns null when the clipboard does not hold a
/// phone number.
String? extractPastedPhoneNumber(String raw, {String? country}) {
  if (raw.length > _maxPasteChars || raw.contains(_rloOverride)) return null;
  final cleaned = _helpNumberApart(_sanitizePasteText(raw), country);
  if (cleaned.isEmpty || _nonAsciiNumber.hasMatch(cleaned) || !_hasDigit.hasMatch(cleaned)) return null;
  if (_urlPattern.stringMatch(cleaned) == cleaned || _emailPattern.stringMatch(cleaned) == cleaned) {
    return null;
  }
  final direct = _helpNumberAlone(cleaned) ?? _validateDirectChunk(cleaned, minDigits: 2, maxDigits: 18);
  if (direct != null) return direct;
  // A standalone tel:/callto:/sip:/sips: URI whose target is not a valid phone
  // number (for example sip:alice@pbx.example:5060/03023125417) must not fall
  // back to scraping digits out of its host or path.
  if (_pastedUriScheme.hasMatch(cleaned) &&
      (!cleaned.contains(' ') || _directPhoneChars.hasMatch(cleaned.replaceFirst(_pastedUriScheme, '')))) {
    return null;
  }
  // If the entire string is only digits/phone punctuation and failed direct
  // validation (e.g. a date, IPv4 address, decimal, or 24-digit tracking ID),
  // refuse it instead of extracting a fragment.
  if (_directPhoneChars.hasMatch(cleaned) || _looksLikeNonPhoneToken(cleaned)) {
    return null;
  }
  return _extractFromSentence(cleaned, strictSmartPaste: false);
}

/// Conservative extractor for automatic smart paste on app resume: ignores
/// long clipboard bodies (> 160 chars) and short ambiguous numbers such as
/// years or counts, while recognizing phone numbers, `tel:` links and
/// standalone emergency numbers.
String? extractSmartPastePhoneNumber(String raw, {String? country}) {
  if (raw.length > _maxSmartPasteRawChars || raw.contains(_rloOverride)) return null;
  final cleaned = _helpNumberApart(_sanitizePasteText(raw), country);
  if (cleaned.isEmpty || cleaned.length > 160 || _nonAsciiNumber.hasMatch(cleaned) || !_hasDigit.hasMatch(cleaned)) {
    return null;
  }
  if (_urlPattern.stringMatch(cleaned) == cleaned || _emailPattern.stringMatch(cleaned) == cleaned) {
    return null;
  }
  if (_pastedUriScheme.hasMatch(cleaned)) {
    return _validateDirectChunk(cleaned, minDigits: 3, maxDigits: 16);
  }
  final direct = _validateDirectChunk(cleaned, minDigits: 6, maxDigits: 16);
  if (direct != null) return _codeLike.hasMatch(direct) ? null : direct;
  if (_directPhoneChars.hasMatch(cleaned) || _looksLikeNonPhoneToken(cleaned)) {
    return null;
  }
  return _extractFromSentence(cleaned, strictSmartPaste: true);
}

/// A number in a pasted text, and whether the text calls it a fax.
typedef Pasted = ({String number, bool fax});

/// The most numbers of one text to pick from.
const _maxChoice = 6;

/// What may stand between two numbers, and inside one: "030 / 23125417".
final _gap = RegExp(r'\s*\n\s*|\s*/\s*|\s+-\s+|\s+(?=\(0)|\s{2,}');
final _notPhoneChar = RegExp(r'[^\d\s+()\-/.*#]');
final _phoneRun = RegExp(r'^[\d\s+()\-/.]*');
final _startsNumber = RegExp(r'^[\s(]*[+0]');
final _spacedSlashOnly = RegExp(r'\s/\s');
final _notDigit = RegExp(r'\D');
const _numberWord = r'(?:[\s\-]*(?:nr|no|num|number|nummer|n°|nº|№)\.?)?[\s.:)|\-]*$';
const _faxWord =
    r'(?:(?:tele?|télé|теле)?(?:fax|faks|факс|φαξ)[\p{L}\p{M}]{0,8}|télécopi\p{L}{0,3}|फ़ैक्स|फ़ैक्स|ファックス|ファクス|팩스|แฟกซ์|传真|傳真|(?:ال)?فاكس)';
final _faxBefore = RegExp('(?<![\\p{L}\\p{M}])$_faxWord$_numberWord', caseSensitive: false, unicode: true);
final _fBefore = RegExp(r'(?<![\p{L}\p{M}\p{N}])F[\s.:|]*$', unicode: true);
final _faxAfter = RegExp(
  '^[ \\t]*(?:[([][ \\t]*$_faxWord\\.?[ \\t]*[)\\]]|[-,]?[ \\t]*$_faxWord[ \\t]*(?=[\\n|]|\$))',
  caseSensitive: false,
  unicode: true,
);
const _phoneWord =
    r'(?:tel\p{L}{0,12}|tél\p{L}{0,8}|phone|fon|mob\p{L}{0,8}|handy|cell|gsm|тел\p{L}{0,8}|моб\p{L}{0,8})';
final _phoneBefore = RegExp('(?<![\\p{L}\\p{M}])$_phoneWord$_numberWord', caseSensitive: false, unicode: true);

/// "Tel/Fax", "Tel. und Fax", "T/F": one number for both, which is a phone's.
final _phoneAnd = RegExp('(?<![\\p{L}\\p{M}])(?:$_phoneWord|T)[^\\d\\n]{0,6}\$', caseSensitive: false, unicode: true);
final _keysAfterPause = RegExp(r',,\s*$');
final _inGroups = RegExp(r'\d[\s\-()/.]+\d');
final _tokenEnd = RegExp(r'[\s\-()/.]+$');

String _slice(String text, int start, int end) => text.substring(start.clamp(0, end), end.clamp(0, text.length));

/// How many characters [_digitsIn] looked at, for the tests: long texts must
/// not be read again and again.
@visibleForTesting
int pasteCharactersLookedAt = 0;

int _digitsIn(String text) {
  pasteCharactersLookedAt += text.length;
  return text.replaceAll(_notDigit, '').length;
}

final _notSpaceOrBracket = RegExp(r'[^\s(]');

/// Whether a gap stands between two numbers, not inside one. Before it, since
/// the last word, are [left] digits, which [begins] like a number (+ or 0).
bool _separates(int left, bool begins, String gap, String rest) {
  final lines = gap.contains('\n');
  if (left < 7 && !lines) return false;
  final right = _digitsIn(_phoneRun.stringMatch(rest)!);
  if (right == 0) return false;
  // "Zimmer 12", and a number on the next line
  if (left < 7) return _startsNumber.hasMatch(rest) && right >= 7;
  if (_startsNumber.hasMatch(rest)) return lines || right >= 7;
  // "0049 (0)221 / 4710123" is one number: before a gap stands a whole one
  final whole = left >= (begins ? 11 : 9);
  return whole && (lines || (_spacedSlashOnly.hasMatch(gap) && right >= 7));
}

/// The text with a "|" between numbers that only a space, a slash or a line
/// parts.
String _apart(String text) {
  final out = StringBuffer();
  var digits = 0;
  // Null until something other than a space or a bracket was read
  bool? begins;
  var from = 0;
  for (final m in _gap.allMatches(text)) {
    final part = text.substring(from, m.start);
    final words = part.split(_notPhoneChar);
    if (words.length > 1) {
      digits = 0;
      begins = null;
    }
    digits += _digitsIn(words.last);
    if (begins == null) {
      final first = _notSpaceOrBracket.stringMatch(words.last);
      if (first != null) {
        begins = first == '+' || first == '0';
      } else if (m[0]!.contains('/')) {
        begins = false;
      }
    }
    from = m.end;
    out.write(part);
    if (_separates(digits, begins ?? false, m[0]!, _slice(text, from, from + 40))) {
      out.write('|');
      digits = 0;
      begins = null;
    }
    out.write(m[0]);
  }
  return '$out${text.substring(from)}';
}

/// "+49 30 23125 417" and "030 23125 417", which one text writes for the same
/// phone.
bool _samePhone(String a, String b) {
  final x = a.replaceFirst(_leadingServiceCode, '');
  final y = b.replaceFirst(_leadingServiceCode, '');
  if (x == y) return true;
  final (long, short) = x.startsWith('+') ? (x, y) : (y, x);
  if (!long.startsWith('+') || !RegExp('^0[1-9]').hasMatch(short)) return false;
  return RegExp('^\\+\\d{1,3}0?${short.substring(1)}\$').hasMatch(long);
}

/// The phone numbers of a text that holds several, in their order. Only what
/// is clearly one counts: it starts with + or 0, stands behind a word like
/// Tel or Fax, or, where none of these is in the text, is written in groups
/// of nine digits and more ("555-123-4567"). Never an emergency number.
List<Pasted> _severalNumbers(String sanitized) {
  if (_pastedUriScheme.hasMatch(sanitized) || _embeddedPhoneUri.hasMatch(sanitized)) return const [];
  final text = _apart(
    sanitized
        .replaceAll(_urlPattern, ' ')
        .replaceAll(_emailPattern, ' ')
        .replaceAll(_ipv4Pattern, ' ')
        .replaceAll(_isoDatePattern, ' ')
        .replaceAll(_dottedOrSlashedDate, ' ')
        .replaceAll(_timePattern, ' ')
        .replaceAll(_currencyOrPercent, ' '),
  );
  final found = <({String number, bool fax, bool clear})>[];
  var from = 0;
  for (final m in _sentenceCandidate.allMatches(text)) {
    if (_precedingMixedAlnum.hasMatch(_slice(text, m.start - 80, m.start))) continue;
    final token = m[0]!.replaceFirst(_tokenEnd, '').trim();
    final before = _slice(text, from > m.start - 40 ? from : m.start - 40, m.start);
    from = m.end;
    if (token.isEmpty || _looksLikeNonPhoneToken(token)) continue;
    // The digits after a pause are keys to press, not a number
    if (_keysAfterPause.hasMatch(before) || text.startsWith('#', m.end)) continue;
    final cleaned = _cleanDialChunk(token);
    final plain = cleaned.replaceFirst(_leadingServiceCode, '');
    final digits = plain.replaceAll(_notDigit, '').length;
    final label = _faxBefore.firstMatch(before) ?? _fBefore.firstMatch(before);
    var fax = label != null && !_phoneAnd.hasMatch(before.substring(0, label.start));
    final after = _faxAfter.stringMatch(_slice(text, m.end, m.end + 40));
    if (after != null) {
      fax = true;
      from = m.end + after.length;
    }
    if (digits > 16 || _isHelpNumber(cleaned)) continue;
    final clear =
        (plain.startsWith(RegExp('[+0]')) && digits >= 7) ||
        ((label != null || _phoneBefore.hasMatch(before)) && digits >= 6);
    if (!clear && (digits < 9 || !_inGroups.hasMatch(token))) continue;
    final had = found.indexWhere((f) => _samePhone(f.number, cleaned));
    if (had < 0) {
      found.add((number: cleaned, fax: fax, clear: clear));
    } else {
      final first = found[had];
      found[had] = (
        number: plain.startsWith('+') && first.number.startsWith('0') ? cleaned : first.number,
        fax: first.fax && fax,
        clear: first.clear || clear,
      );
    }
  }
  final clear = [
    for (final f in found)
      if (f.clear) f,
  ];
  return [for (final f in (clear.isEmpty ? found : clear).take(_maxChoice)) (number: f.number, fax: f.fax)];
}

/// An emergency number or help line of any country, also behind a code, a
/// country code ("+49 112") or the digit for an outside line ("0 112"), which
/// the server takes off the front.
bool _isHelpNumber(String number) {
  final plain = number.replaceFirst(_leadingServiceCode, '');
  final digits = plain.replaceAll(_notDigit, '');
  bool help(int n) => n < digits.length && proseEmergencyNumbers.contains(digits.substring(n));
  return help(0) || (plain.startsWith('+') ? [1, 2, 3].any(help) : digits.length > 3 && help(1));
}

/// The emergency numbers and help lines of the phone system's [country]; none
/// while it is not known.
Set<String> _helpAtHome(String? country) => EmergencyNumbers.byCountry[country] ?? const {};

/// A number at the start of what is written with digits, a blank, and more
/// after it.
final _helpFirst = RegExp(r'(?<=(?:^|[^\d\s()\-/.+*#])[\s(]*)(\d{2,6})\s+(?=[+(\d])([\d\s+()\-/.]*)');
final _startsWhole = RegExp('^[+0(]');

/// "911 (212) 555-0142" in the US is two numbers. Only the country's own
/// emergency numbers are taken off, and only before a whole number: with +, 0
/// or a bracket in front, or of ten digits. Other countries' ones are the
/// beginning of ordinary numbers ("984 555 0142"). A link is one number.
String _helpNumberApart(String text, String? country) {
  final home = _helpAtHome(country);
  if (home.isEmpty || _pastedUriScheme.hasMatch(text)) return text;
  return text.replaceAllMapped(_helpFirst, (m) {
    final help = m[1]!, rest = m[2]!;
    final digits = rest.replaceAll(_notDigit, '').length;
    return home.contains(help) && digits >= 7 && (_startsWhole.hasMatch(rest) || digits >= 10)
        ? '$help | $rest'
        : m[0]!;
  });
}

final _alone = RegExp(r'^((?:#31#|\*31#|\*67|\*82)\s*)?(\+\d{1,3}\s*(?:\(0\))?\s*)?(\d[\d .-]*)$');

/// "112", "1.1.2", "116 117": not "1.12" or "11 2", which may be a date or two
/// numbers.
final _asOne = RegExp(r'^(?:\d{2,6}|\d(?:([ .-])\d(?:\1\d)*)|\d{3} \d{3})$');
final _plusAlone = RegExp(r'^(?:#31#|\*31#)?\+(\d+)$');
final _telScheme = RegExp('^tel:', caseSensitive: false);

/// The emergency number a text consists of, as it is dialled.
String? _helpNumberAlone(String text) {
  final written = text.replaceFirst(_telScheme, '');
  // France's "+15" is no country code
  if (_plusAlone.firstMatch(written) case final m? when proseEmergencyNumbers.contains(m[1])) return written;
  final m = _alone.firstMatch(written);
  if (m == null || !_asOne.hasMatch(m[3]!)) return null;
  final digits = m[3]!.replaceAll(_notDigit, '');
  return proseEmergencyNumbers.contains(digits) ? _cleanDialChunk('${m[1] ?? ''}${m[2] ?? ''}$digits') : null;
}

final _run = RegExp(r'[\d+(#*][\d \t+()\-/.#*]*\d');
final _parted = RegExp(r'\d[\s.()-]+\d');

/// "1 4 1 1 1 2"
final _digitByDigit = RegExp(r'^[+*#\s]*\d(?:[ .-]+(?:[+*#]\s*)?\d)+$');
final _digitsOnly = RegExp(r'^\d+$');
final _blanks = RegExp(r'\s+');

/// Whether a number, as it is written, may be two: "202 203", "112 110",
/// "030 23125 417 112". "030 23125 112" is one, with the extension 112.
bool _mayBeTwo(String run, String? country) {
  if (_digitByDigit.hasMatch(run)) return false;
  final all = run.replaceAll(_notDigit, '');
  if (all.length < 7) {
    return _parted.hasMatch(run) && !_isHelpNumber(all) && !run.startsWith(RegExp('[+0(#*]'));
  }
  final groups = run.trim().split(_blanks);
  if (groups.length < 2) return false;
  final first = groups.first, last = groups.last;
  final cut = all.substring(0, all.length - last.replaceAll(_notDigit, '').length);
  final before = run.startsWith('+') ? cut : cut.replaceFirst(RegExp('^00?'), '');
  if (last.length >= 3 && proseEmergencyNumbers.contains(last) && before.length >= 10) return true;
  final rest = all.length - first.length;
  return _digitsOnly.hasMatch(first) &&
      (_helpAtHome(country).contains(first) && rest >= 7 || proseEmergencyNumbers.contains(first) && all.length >= 12);
}

/// A text as it goes into the dial field: never half a word or a number.
String _forField(String text) {
  final line = text.replaceAll(_blanks, ' ');
  if (line.length <= 60) return line;
  final end = line.lastIndexOf(' ', 60);
  return line.substring(0, end < 0 ? 0 : end);
}

List<Pasted> _numbersIn(String raw, int max, String? one, String? country) {
  final text = raw.length > max || raw.contains(_rloOverride) ? '' : _helpNumberApart(_sanitizePasteText(raw), country);
  if (text.isNotEmpty && text.length <= max && !_nonAsciiNumber.hasMatch(text)) {
    final several = _severalNumbers(text);
    // "112, office 030 23125 417": the first number is not the one that is meant
    if (several.length > 1 || several.isNotEmpty && one != null && _isHelpNumber(one)) return several;
  }
  return [if (one != null) (number: one, fax: false)];
}

/// The numbers Paste takes from [raw]: one, several to pick from with a fax
/// named as such, or none. The same rules as the web caller's
/// (web-ui/src/lib/caller/smartpaste.ts), held to the same cases.
///
/// [country] is the phone system's: its own emergency numbers are kept apart
/// from a number right after them.
List<Pasted> pastedNumbers(String raw, {String? country}) =>
    _numbersIn(raw, _maxPasteChars, extractPastedPhoneNumber(raw, country: country), country);

/// What the dial shortcut does with a selected text: it calls [call], shows
/// [choose] to pick from, or puts [fill] into the field.
typedef Selected = ({String? call, List<Pasted> choose, String fill});

/// Calls the number that is meant: the only one in the text. Several are to
/// pick from. Anything else goes into the field and nobody is called: a text
/// in which no number is read, one whose number may be two or would be put
/// together from two lines, and an emergency number with other words around
/// it.
Selected selectedNumber(String raw, {String? country}) {
  Selected call(String number) => (call: number, choose: const [], fill: '');
  final text = _sanitizePasteText(raw);
  if (_helpNumberAlone(text) case final alone?) return call(alone);
  final found = pastedNumbers(raw, country: country);
  if (found.length > 1) return (call: null, choose: found, fill: '');
  final Selected fill = (call: null, choose: const [], fill: _forField(text));
  if (found.isEmpty) return fill;
  final number = found.single.number;
  if (_pastedUriScheme.hasMatch(text) && !text.contains(_blanks)) return call(number);
  final line = text
      .split('\n')
      .map((l) => _helpNumberApart(l, country))
      .where((l) => pastedNumbers(l, country: country).firstOrNull?.number == number)
      .firstOrNull;
  final run = line == null
      ? null
      : _run.allMatches(line).map((m) => m[0]!).where((w) => _cleanDialChunk(w) == number).firstOrNull;
  if (run == null || _mayBeTwo(run, country)) return fill;
  return _isHelpNumber(number) && !_directPhoneChars.hasMatch(text)
      ? (call: null, choose: const [], fill: number)
      : call(number);
}

/// [text] for a field of one line: a "|" stands for the line breaks that part
/// its numbers.
String onOneLine(String text, {String? country}) {
  // Nothing is read for numbers above the limit
  final read = text.length <= _maxPasteChars;
  final several = read && pastedNumbers(text, country: country).length > 1;
  final out = StringBuffer();
  var parted = false;
  for (final line in (read ? _apart(text) : text).split('\n')) {
    var part = line.trim();
    final ends = read && part.endsWith('|');
    if (ends) part = part.substring(0, part.length - 1).trimRight();
    if (part.isNotEmpty) {
      if (out.isNotEmpty) out.write(several || parted ? ' | ' : ' ');
      out.write(part);
      parted = false;
    }
    parted |= ends;
  }
  return '$out';
}

/// The numbers the dial pad offers by itself for [raw].
List<Pasted> smartPasteNumbers(String raw, {String? country}) => _numbersIn(
  _sanitizePasteText(raw).length > 160 ? '' : raw,
  _maxSmartPasteRawChars,
  extractSmartPastePhoneNumber(raw, country: country),
  country,
);

/// German area codes of two digits after the 0: Berlin, Hamburg, Frankfurt
/// and Munich. Others are written with three.
const _shortAreaCodes = {'30', '40', '69', '89'};

/// A number written for people: "+49 30 23125 417", "030 23125 417", an
/// extension plain ("202"). Decorated phone numbers ("+49 (0)30 23125-417")
/// are normalized into the same format. Groups follow the design's rule: one
/// space between groups. Anything else in groups of three.
String formatNumber(String raw) {
  final trimmed = raw.trim();
  if (trimmed.isEmpty) return raw;
  if (_nonPhoneDisplayChars.hasMatch(trimmed) || !_hasDigit.hasMatch(trimmed)) return raw;
  final withoutTrunk = _withoutTrunkZero(trimmed);
  final digits = withoutTrunk.replaceAll(_nonNumberChars, '');
  if (!_plainNumber.hasMatch(digits)) return raw;
  if (!digits.startsWith('+') && digits.length <= 4) return digits;
  if (digits.startsWith('+49') && digits.length > 3) {
    final rest = digits.substring(3);
    return ['+49', ..._national(rest)].join(' ');
  }
  if (digits.startsWith('0') && !digits.startsWith('00') && digits.length > 4) {
    final groups = _national(digits.substring(1));
    return ['0${groups.first}', ...groups.skip(1)].join(' ');
  }
  if (digits.startsWith('+')) {
    final cc = digits.length > 2 ? digits.substring(0, 3) : digits;
    return [cc, ..._threes(digits.substring(cc.length))].join(' ');
  }
  return _threes(digits).join(' ');
}

/// Area code, then a group of five, then the rest.
List<String> _national(String rest) {
  if (rest.isEmpty) return [];
  final areaLength = rest.length >= 2 && _shortAreaCodes.contains(rest.substring(0, 2)) ? 2 : 3;
  final area = rest.substring(0, areaLength.clamp(0, rest.length));
  final after = rest.substring(area.length);
  if (after.isEmpty) return [area];
  final first = after.substring(0, after.length.clamp(0, 5));
  final last = after.substring(first.length);
  return [area, first, if (last.isNotEmpty) last];
}

List<String> _threes(String s) => [for (var i = 0; i < s.length; i += 3) s.substring(i, (i + 3).clamp(0, s.length))];

/// The calling code of each country a phone system can be in and what comes
/// before a national number there (neopbx-server/numbering/countries). A
/// number in the US is mostly written without its 1.
const _homeNumbers = {
  'AT': ('+43', '0'),
  'BE': ('+32', '0'),
  'CH': ('+41', '0'),
  'CZ': ('+420', ''),
  'DE': ('+49', '0'),
  'DK': ('+45', ''),
  'ES': ('+34', ''),
  'FR': ('+33', '0'),
  'GB': ('+44', '0'),
  'IE': ('+353', '0'),
  'IT': ('+39', ''),
  'LI': ('+423', ''),
  'LU': ('+352', ''),
  'NL': ('+31', '0'),
  'PL': ('+48', ''),
  'US': ('+1', ''),
};

/// A comparable form of a number, as a phone system in [country] reads it. In
/// Germany "+49 (0)30 23125-417", "0049 30 23125 417" and "030 23125 417" all
/// become "03023125417"; in Austria the last one is another number. While the
/// app does not know the country (null), a national number is only itself.
String canonicalNumber(String value, {String? country}) {
  var digits = dialDigits(_withoutTrunkZero(value.trim()));
  if (digits.startsWith('00') && digits.length > 2) {
    digits = '+${digits.substring(2)}';
  }
  final home = _homeNumbers[country];
  if (home case (final code, final prefix) when digits.startsWith(code) && digits.length > code.length) {
    return '$prefix${digits.substring(code.length)}';
  }
  return digits;
}

/// The same number written two ways for a phone system in [country]:
/// "+49 30 23125 417" and "030 23125 417" in Germany.
bool sameNumber(String a, String b, {String? country}) =>
    canonicalNumber(a, country: country) == canonicalNumber(b, country: country);
