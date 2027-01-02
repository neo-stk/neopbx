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

  scrubbed = scrubbed
      .replaceAll(_isoDatePattern, ' ')
      .replaceAll(_dottedOrSlashedDate, ' ')
      .replaceAll(_timePattern, ' ')
      .replaceAll(_currencyOrPercent, ' ');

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
String? extractPastedPhoneNumber(String raw) {
  if (raw.length > _maxPasteChars || raw.contains(_rloOverride)) return null;
  final cleaned = _sanitizePasteText(raw);
  if (cleaned.isEmpty || _nonAsciiNumber.hasMatch(cleaned) || !_hasDigit.hasMatch(cleaned)) return null;
  if (_urlPattern.stringMatch(cleaned) == cleaned || _emailPattern.stringMatch(cleaned) == cleaned) {
    return null;
  }
  final direct = _validateDirectChunk(cleaned, minDigits: 2, maxDigits: 18);
  if (direct != null) return direct;
  // A standalone tel:/callto:/sip:/sips: URI whose target is not a valid phone
  // number (for example sip:alice@pbx.example:5060/03023125417) must not fall
  // back to scraping digits out of its host or path.
  if (_pastedUriScheme.hasMatch(cleaned) && !cleaned.contains(' ')) {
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
String? extractSmartPastePhoneNumber(String raw) {
  if (raw.length > _maxSmartPasteRawChars || raw.contains(_rloOverride)) return null;
  final cleaned = _sanitizePasteText(raw);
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
