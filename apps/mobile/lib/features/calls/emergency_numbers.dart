/// Emergency numbers that must NEVER be placed through NeoPBX.
///
/// Always handed off to the phone's own dialer so the cellular network routes
/// them with caller location and works without VoIP or data connectivity.
class EmergencyNumbers {
  const EmergencyNumbers._();

  /// Numbers treated as emergency regardless of country.
  static const Set<String> universal = {'110', '112', '911'};

  /// Additional country-specific emergency short codes keyed by ISO 3166-1
  /// alpha-2 code (uppercase).
  static const Map<String, Set<String>> byCountry = {
    'AT': {'112', '122', '128', '133', '140', '141', '142', '144', '147'},
    'AU': {'000', '112'},
    'BE': {'112', '100', '101', '102', '103', '104', '106', '107', '108', '110', '1813', '1712'},
    'BR': {'190', '192', '193', '112', '911'},
    'CA': {'911', '112'},
    'CH': {'112', '117', '118', '142', '143', '144', '145', '147', '1414', '1415'},
    'CN': {'110', '119', '120', '112'},
    'CZ': {'112', '150', '155', '156', '158'},
    'DE': {'110', '112'},
    'DK': {'112'},
    'ES': {'112', '061', '062', '080', '085', '088', '091', '092', '1006'},
    'FI': {'112'},
    'FR': {'112', '15', '17', '18', '114', '115', '119', '191', '196', '197', '116000', '116117'},
    'GB': {'999', '112', '18000'},
    'HU': {'112', '104', '105', '107'},
    'ID': {'112', '110', '113', '118', '119'},
    'IE': {'112', '999'},
    'IN': {'112', '100', '101', '102', '108'},
    'IT': {'112', '113', '114', '115', '118', '1530'},
    'JP': {'110', '118', '119'},
    'KR': {'112', '119'},
    'LI': {'112', '117', '118', '143', '144', '145', '147', '1414'},
    'LU': {'112', '113'},
    'NL': {'112'},
    'NO': {'110', '112', '113'},
    'NZ': {'111', '112'},
    'PL': {'112', '984', '985', '986', '987', '991', '992', '993', '994', '995', '996', '997', '998', '999'},
    'PT': {'112'},
    'RO': {'112'},
    'SE': {'112'},
    'TH': {'191', '199', '1669'},
    'TR': {'112', '110', '155'},
    'TW': {'110', '119', '112'},
    'UA': {'112', '101', '102', '103', '104'},
    'US': {'911', '988'},
    'VN': {'113', '114', '115'},
  };

  /// Numbers of [byCountry] that are only help lines: counselling, children,
  /// medical advice, not police, fire, ambulance or rescue. The server's number
  /// plans say which (help_lines with emergency; emergency_forms_test.dart
  /// fails when they differ). They stay emergency numbers, but an extension
  /// with the same digits comes first (#2692).
  static const Map<String, Set<String>> helpLines = {
    'AT': {'141', '142', '147'},
    'BE': {'102', '103', '104', '106', '107', '108', '110', '1813', '1712'},
    'CH': {'142', '143', '145', '147'},
    'FR': {'115', '119', '116000', '116117'},
    'IT': {'114'},
    'LI': {'143', '145', '147'},
    'US': {'988'},
  };

  /// Numbers that call out help in some country of [byCountry]: police, fire,
  /// ambulance and rescue, and what else it lists besides its [helpLines].
  static final Set<String> _callsOutHelp = {
    ...universal,
    for (final MapEntry(key: iso, value: numbers) in byCountry.entries)
      ...numbers.difference(helpLines[iso] ?? const {}),
  };

  /// Whether [number], the digits as dialled, is a help line in [countryIso],
  /// the country the phone is in, and calls out help in none: the phone may
  /// be wrong about where it is (a SIM card's country in flight mode, a time
  /// zone set by hand), and 119 is the fire brigade in Japan.
  static bool isHelpLineIn(String? countryIso, String number) =>
      !_callsOutHelp.contains(number) && (helpLines[_cleanIso(countryIso)]?.contains(number) ?? false);

  /// Whether [number] is a help line in one of [serverCountries] and no
  /// emergency number in any other.
  static bool isHelpLineOnly(String number) =>
      !universal.contains(number) &&
      serverCountries.any((c) => helpLines[c]?.contains(number) ?? false) &&
      !serverCountries.any(
        (c) => (byCountry[c]?.contains(number) ?? false) && !(helpLines[c]?.contains(number) ?? false),
      );

  /// The countries a NeoPBX server can be in: its number plans in
  /// neopbx-server/numbering/countries, whose emergency numbers [byCountry]
  /// and anonymous prefixes [anonymousPrefixes] hold the same
  /// (emergency_forms_test.dart fails when they differ). An app that does
  /// not have its server's list of emergency numbers takes those of all of
  /// them (P90): `match(..., countries: serverCountries)`.
  static const Set<String> serverCountries = {
    'DE',
    'AT',
    'CH',
    'FR',
    'IT',
    'LU',
    'BE',
    'CZ',
    'DK',
    'ES',
    'GB',
    'IE',
    'LI',
    'NL',
    'PL',
    'US',
  };

  /// Codes of [serverCountries] that hide the caller's number for one call
  /// and come before the number, such as France's 3651 ("3651 17"), beside
  /// #31# and *31#, which every country has. The server reads an emergency
  /// number after one of them as one.
  static const Map<String, List<String>> anonymousPrefixes = {
    'FR': ['3651'],
    'GB': ['141'],
    'IE': ['141'],
    'ES': ['067'],
  };

  /// Codes of [serverCountries] that count before an emergency number only:
  /// some Dutch landlines hide the caller's number with *31*, which starts
  /// like the server's dial code *31 (#2687).
  static const Map<String, List<String>> emergencyCodes = {
    'NL': ['*31*'],
  };

  /// Countries of [serverCountries] whose numbers have no national prefix
  /// (their plans' national_prefix is empty): after their calling code a
  /// 0 belongs to the number, so "+39 0112" is no form of 112 there.
  static const Set<String> withoutNationalPrefix = {'IT', 'LU', 'CZ', 'DK', 'ES', 'LI', 'PL'};

  static final Set<String> _anonymousPrefixDigits = {for (final p in anonymousPrefixes.values) ...p};

  /// ITU-T E.164 country calling codes mapped to ISO 3166-1 alpha-2 countries
  /// in [byCountry] (empty list for other valid calling codes, which still
  /// match [universal] and [extraNumbers]).
  static const Map<String, List<String>> _callingCodes = {
    '1': ['US', 'CA'],
    '20': [],
    '212': [],
    '213': [],
    '216': [],
    '234': [],
    '254': [],
    '27': [],
    '30': [],
    '31': ['NL'],
    '32': ['BE'],
    '33': ['FR'],
    '34': ['ES'],
    '351': ['PT'],
    '352': ['LU'],
    '353': ['IE'],
    '354': [],
    '356': [],
    '357': [],
    '358': ['FI'],
    '359': [],
    '36': ['HU'],
    '370': [],
    '371': [],
    '372': [],
    '380': ['UA'],
    '381': [],
    '385': [],
    '386': [],
    '39': ['IT'],
    '40': ['RO'],
    '41': ['CH'],
    '420': ['CZ'],
    '421': [],
    '43': ['AT'],
    '44': ['GB'],
    '45': ['DK'],
    '46': ['SE'],
    '47': ['NO'],
    '48': ['PL'],
    '423': ['LI'],
    '49': ['DE'],
    '51': [],
    '52': [],
    '54': [],
    '55': ['BR'],
    '56': [],
    '57': [],
    '60': [],
    '61': ['AU'],
    '62': ['ID'],
    '63': [],
    '64': ['NZ'],
    '65': [],
    '66': ['TH'],
    '7': [],
    '81': ['JP'],
    '82': ['KR'],
    '84': ['VN'],
    '852': [],
    '86': ['CN'],
    '886': ['TW'],
    '90': ['TR'],
    '91': ['IN'],
    '92': [],
    '94': [],
    '966': [],
    '971': [],
    '972': [],
  };

  /// Whether a "(0)" between the calling code [code] and [rest] belongs to the
  /// number: only landlines in Italy begin with one ("+39 (0)6 ..."), neither
  /// mobiles there ("+39 (0)335 123 4567") nor emergency numbers.
  static bool keepsZero(String code, String rest) {
    final digits = rest.replaceAll(RegExp(r'\D'), '');
    return code == '39' && !_italianMobile.hasMatch(digits) && !byCountry.values.any((n) => n.contains(digits));
  }

  static final RegExp _italianMobile = RegExp(r'^3[2-9]\d{8}$');

  static final RegExp _bidiControls = RegExp(r'[\u200B-\u200F\u202A-\u202E\u2060\u2066-\u2069\uFEFF]');
  static final RegExp _uriScheme = RegExp(r'^(tel|callto|sip|sips):(?://)?', caseSensitive: false);
  static final RegExp _trunkZeroInParens = RegExp(r'^(\+|00)(\d{1,3})\s*\(0\)');
  static final RegExp _postDialSuffix = RegExp(r'[,;]|(?<=\d)\s*(?:[pPwWxX]|ext\.?(?:\s|$))');
  static final RegExp _leadingServicePrefixes = RegExp(r'^(?:\s*(?:#31#|\*31#|\*67|\*82)\s*)+');

  /// Extracts the primary dialled destination from [input], stripping URI
  /// schemes (`tel:`, `sip:`, `sips:`, `callto:`), SIP `@domain` hosts, URI
  /// parameters, post-dial DTMF pause/wait suffixes (`,`, `;`, `p`, `w`),
  /// caller-ID service prefixes (`#31#`, `*31#`, `*67`, `*82`), national `(0)`
  /// trunk markers, spaces and punctuation.
  static String normalize(String input) {
    var s = input.replaceAll(_bidiControls, '').trim();
    if (s.isEmpty) return '';

    final schemeMatch = _uriScheme.firstMatch(s);
    if (schemeMatch != null) {
      final scheme = schemeMatch.group(1)!.toLowerCase();
      s = s.substring(schemeMatch.end);
      final queryIdx = s.indexOf('?');
      if (queryIdx >= 0) s = s.substring(0, queryIdx);
      final semiIdx = s.indexOf(';');
      if (semiIdx >= 0) s = s.substring(0, semiIdx);
      if (scheme == 'sip' || scheme == 'sips') {
        final atIdx = s.indexOf('@');
        if (atIdx >= 0) s = s.substring(0, atIdx);
      }
      final decoded = _percentDecode(s);
      if (decoded == null) return '';
      s = decoded.replaceAll(_bidiControls, '').trim();
    }

    final pauseMatch = _postDialSuffix.firstMatch(s);
    if (pauseMatch != null) {
      s = s.substring(0, pauseMatch.start).trim();
    }

    s = s.replaceFirst(_leadingServicePrefixes, '').trim();
    s = s.replaceFirstMapped(
      _trunkZeroInParens,
      (m) => keepsZero(m[2]!, s.substring(m.end)) ? m[0]! : '${m[1]}${m[2]}',
    );

    final buf = StringBuffer();
    var allowPlus = true;
    for (var i = 0; i < s.length; i++) {
      final ch = s[i];
      final code = ch.codeUnitAt(0);
      final isDigit = code >= 0x30 && code <= 0x39;
      // A plus right after an anonymous prefix starts the number it hides
      // ("3651 +33 17").
      if (ch == '+' && _anonymousPrefixDigits.contains(buf.toString())) {
        buf.write('+');
        allowPlus = false;
      } else if (ch == '+' && allowPlus) {
        buf.write('+');
        allowPlus = false;
      } else if (isDigit) {
        buf.write(ch);
        allowPlus = false;
      } else if (ch == '*' || ch == '#') {
        buf.write(ch);
        allowPlus = false;
      }
    }
    return buf.toString();
  }

  /// Returns the canonical emergency short code (such as `'112'` or `'911'`)
  /// when [input] represents an emergency number under any formatting, URI
  /// wrapper, international prefix (`+49 112`, `0049 112`, `+112`), outside-line
  /// `0` prefix (`0112`, `00049 112`), service prefix (`#31#112`) or pause suffix (`112,1`), or
  /// `null` when [input] is not an emergency number.
  ///
  /// [countryIso] is the phone's own country. The emergency numbers and
  /// anonymous prefixes of [countries] count too: [serverCountries] when the
  /// app does not know its server's list (P90).
  static String? match(
    String input, {
    String? countryIso,
    Iterable<String> countries = const <String>[],
    Iterable<String> extraNumbers = const <String>[],
  }) {
    // Read as the server reads it (serverKey): a string it refuses is no
    // emergency number here either.
    final cleaned = serverKey(input);
    if (cleaned == null || cleaned.isEmpty) return null;

    final iso = _cleanIso(countryIso);
    final scope = <String>{?iso, for (final c in countries) ?_cleanIso(c)};
    final extras = <String>{
      for (final raw in extraNumbers)
        if (normalize(raw).isNotEmpty) normalize(raw),
    };
    final localAllowed = _allowedFor(scope, extras);
    final anonymous = [for (final c in scope) ...?anonymousPrefixes[c]];
    // Codes that hide or show the caller's number for this call come off
    // any number of times, as the server takes them (P158): "#31#*31#112"
    // is 112. *67 is read before an emergency number on every phone, as
    // before; *82 only in North America, since elsewhere it is NeoPBX's
    // barge code (P158c (2)). A phone whose country is not known counts as
    // outside North America: *82 then goes to the server, which reads it
    // by its own plan (P158d (5)).
    final codes = [
      '#31#',
      '*31#',
      '*67',
      ...anonymous,
      for (final c in scope) ...?emergencyCodes[c],
      if (iso == 'US' || iso == 'CA') '*82',
    ];
    final northAmerica = scope.contains('US') || scope.contains('CA');
    return _afterCodes(
      cleaned,
      codes,
      (k) =>
          _matchWithOutsideLine(k, iso, extras, localAllowed, anonymous) ??
          (northAmerica ? _northAmerican.firstMatch(k)?.group(1) : null),
    );
  }

  /// North America's 911 and 988 as the server's plan takes them there: after
  /// an outside-line 9 or 0, the national 1, 011 and the country code 1
  /// ("9911", "1911", "01111911").
  static final RegExp _northAmerican = RegExp(r'^(?:\+1{0,2}|[09]?(?:1|0111{0,2})?)(911|988)$');

  /// The longest string any reading here can take as an emergency number:
  /// a form of at most [maxFormLength] with an outside line, a code and a
  /// calling code before it.
  static const _longestReading = 64;

  /// What [read] gives [key], also after any number of [codes] come off
  /// its front. At most one code fits at each place, so this is a loop over
  /// the string, not a recursion: a link of any length is read (P158c (5)),
  /// and only its last [_longestReading] characters are tried as a form.
  static String? _afterCodes(String key, List<String> codes, String? Function(String) read) {
    var i = 0;
    while (true) {
      if (key.length - i <= _longestReading) {
        final n = read(key.substring(i));
        if (n != null) return n;
      }
      String? code;
      for (final c in codes) {
        if (key.length - i > c.length && key.startsWith(c, i)) {
          code = c;
          break;
        }
      }
      if (code == null) return null;
      i += code.length;
    }
  }

  // An outside-line '0' may come before any form, also an international
  // one ("00049112", "000430122"), as the server takes it.
  static String? _matchWithOutsideLine(
    String cleaned,
    String? iso,
    Set<String> extras,
    Set<String> localAllowed,
    List<String> anonymous,
  ) =>
      _matchCleaned(cleaned, iso, extras, localAllowed, anonymous) ??
      (cleaned.startsWith('0') && cleaned.length > 1
          ? _matchCleaned(cleaned.substring(1), iso, extras, localAllowed, anonymous)
          : null);

  static String? _matchCleaned(
    String cleaned,
    String? iso,
    Set<String> extras,
    Set<String> localAllowed,
    List<String> anonymous,
  ) {
    // 1. Direct short-code match (e.g. "112", "911", "000" in AU, "091" in ES).
    if (localAllowed.contains(cleaned)) {
      return cleaned;
    }

    // An anonymous prefix such as France's 3651 hides the caller's number
    // for one call; the server's number plan reads an emergency number
    // after it as one ("365115", "3651+33112").
    for (final pre in anonymous) {
      if (cleaned.length > pre.length && cleaned.startsWith(pre)) {
        final rest = _matchWithOutsideLine(cleaned.substring(pre.length), iso, extras, localAllowed, const []);
        if (rest != null) return rest;
      }
    }

    // 2. Outside-line leading '0' prefix (e.g. "0112" -> "112", "0110" -> "110").
    // NeoPBX internal extensions never start with '0'.
    if (cleaned.startsWith('0') && cleaned.length > 1) {
      final withoutZero = cleaned.substring(1);
      if (localAllowed.contains(withoutZero)) {
        return withoutZero;
      }
    }

    // 3. International format: +<CC><number>, 00<CC><number>, or 011<CC><number>.
    String? intlDigits;
    if (cleaned.startsWith('+')) {
      intlDigits = cleaned.substring(1);
    } else if (cleaned.startsWith('00') && cleaned.length > 2) {
      intlDigits = cleaned.substring(2);
    } else if (cleaned.startsWith('011') && cleaned.length > 3) {
      intlDigits = cleaned.substring(3);
    }

    // "+112" and "00112": no number of any country is that short, so it is
    // the emergency number itself.
    if (intlDigits != null && localAllowed.contains(intlDigits)) {
      return intlDigits;
    }

    if (intlDigits != null && intlDigits.isNotEmpty) {
      // A lone plus or 00 before the number ("+112", "0015"): no number of
      // any country is that short, so the server's plan reads it as the
      // emergency number.
      if (localAllowed.contains(intlDigits)) {
        return intlDigits;
      }
      for (final ccLen in const [3, 2, 1]) {
        if (intlDigits.length <= ccLen) continue;
        final cc = intlDigits.substring(0, ccLen);
        final countries = _callingCodes[cc];
        if (countries == null) continue;
        final national = intlDigits.substring(ccLen);
        final ccAllowed = <String>{
          ...universal,
          ...extras,
          if (iso != null && countries.contains(iso) && byCountry[iso] != null) ...byCountry[iso]!,
          for (final c in countries)
            if (byCountry[c] != null) ...byCountry[c]!,
        };
        if (ccAllowed.contains(national)) {
          return national;
        }
        // Trunk '0' after country code (e.g. "+49 0112" -> "112"), where
        // the country has one.
        if (national.startsWith('0') && national.length > 1 && !countries.any(withoutNationalPrefix.contains)) {
          final stripped = national.substring(1);
          if (ccAllowed.contains(stripped)) {
            return stripped;
          }
        }
      }
    }

    return null;
  }

  /// The most a phone system's emergency list may hold; the largest plan
  /// (France) has 12 numbers and 480 forms. A list over these, from a broken
  /// or hostile server, counts as none (#1363).
  static const maxListNumbers = 64;
  static const maxListForms = 5000;
  static const maxFormLength = 40;

  /// Whether a phone system's list ([numbers], [forms]) is within the limits.
  static bool listFits(List<String> numbers, Map<String, Object?> forms) =>
      numbers.length <= maxListNumbers &&
      forms.length <= maxListForms &&
      numbers.every((n) => n.length <= maxFormLength) &&
      forms.entries.every(
        (e) => e.key.length <= maxFormLength && e.value is String && (e.value! as String).length <= maxFormLength,
      );

  /// [input] as the server compares it with its emergency forms (Go
  /// `numbering.EmergencyKey`), or null when the server refuses it: a
  /// `tel:`, `callto:` or `sip:` link is taken apart first; the number ends
  /// at the first `;`, `,`, `:`, `p`, `w`, `x` or the word `ext`, in any
  /// case (tones, a phone's pause and wait, URI parameters); the
  /// separators (spaces, tabs, hyphens, dots, slashes, brackets) are
  /// dropped, anything but digits, *, # and + refuses it; a run of # after
  /// the last digit is a phone's send key and is dropped ("112##" is 112).
  ///
  /// Where the phone app read more before, it still does (P158c (2)): a
  /// link's host goes for every scheme (`tel:112@host`), a `?` ends the
  /// number, typographic dashes and spaces are separators, and a plus
  /// anywhere but at the start or right after a code is dropped (`112+`).
  /// A link with bad percent-encoding is refused (P158c (5)).
  static String? serverKey(String input) {
    var s = input.replaceAll(_bidiControls, '').trim();
    final schemeMatch = _uriScheme.firstMatch(s);
    if (schemeMatch != null) {
      s = s.substring(schemeMatch.end);
      final queryIdx = s.indexOf('?');
      if (queryIdx >= 0) s = s.substring(0, queryIdx);
      final atIdx = s.indexOf('@');
      if (atIdx >= 0) s = s.substring(0, atIdx);
      final decoded = _percentDecode(s);
      if (decoded == null) return null;
      s = decoded.replaceAll(_bidiControls, '').trim();
    }
    // A ? before the number is dropped, as the app read it before
    // (P158d (5)); after the number it ends it
    s = s.replaceFirst(_leadingQuestion, '');
    final end = s.indexOf(_numberEnds);
    if (end >= 0) s = s.substring(0, end);
    final out = StringBuffer();
    for (final raw in s.split('')) {
      final ch = _asciiSymbols[raw] ?? raw;
      if (ch == '+') {
        final sofar = out.toString();
        if (sofar.isEmpty || _plusAfter.any(sofar.endsWith)) out.write(ch);
      } else if ('0123456789*#'.contains(ch)) {
        out.write(ch);
      } else if (!_separators.contains(ch)) {
        return null;
      }
    }
    final key = out.toString().replaceFirst(_trailingPlus, '');
    final rest = key.replaceFirst(_sendKey, '');
    if (rest != key && rest.isNotEmpty && '0123456789'.contains(rest[rest.length - 1])) return rest;
    return key;
  }

  /// Separators in a dialled number: the server's (spaces, tabs, hyphens,
  /// dots, slashes, brackets, no-break space) and the typographic dashes
  /// and spaces text carries (en and em dash, non-breaking hyphen, minus
  /// sign, soft hyphen, figure and thin spaces).
  static const _separators =
      ' \t\n\v\f\r-./()\u00a0\u00ad\u2010\u2011\u2012\u2013\u2014\u2015\u2212'
      '\u2002\u2003\u2004\u2005\u2006\u2007\u2008\u2009\u200a\u202f\u205f\u3000';

  /// What a plus may follow in a dialled number: the codes that hide or
  /// show the caller's number ("#31#+49112", "3651+3317").
  static const _plusAfter = ['#31#', '*31#', '*67', '*82', '3651', '141', '067'];

  /// Full-width and heavy forms of the dial pad's symbols, which text and
  /// keyboards carry, read as the symbols themselves, as the app did before.
  static const _asciiSymbols = {'\uff03': '#', '\uff0a': '*', '\uff0b': '+', '\u2795': '+'};

  static final RegExp _leadingQuestion = RegExp(r'^[\s?]*\?\s*');

  static final RegExp _trailingPlus = RegExp(r'\++$');

  /// The number a server's [forms] give [key] (as [serverKey] returns it),
  /// also after any number of codes that hide or show the caller's number
  /// come off its front, as that server reads it (Go
  /// `Plan.EmergencyReading`, P158): #31#, *31# and the anonymous prefixes
  /// of the server's [country]. Null when none.
  ///
  /// *67 comes off too, and *82 on a phone in North America ([phoneIso]),
  /// as [match] reads them (P158c (2)).
  static String? readForms(String key, Map<String, String> forms, String? country, {String? phoneIso}) {
    final iso = _cleanIso(phoneIso);
    final codes = [
      '#31#',
      '*31#',
      '*67',
      ...?anonymousPrefixes[_cleanIso(country)],
      ...?emergencyCodes[_cleanIso(country)],
      if (iso == 'US' || iso == 'CA') '*82',
    ];
    return _afterCodes(key, codes, (k) => forms[k]);
  }

  /// Where a dialled number ends for the server (Go `numbering.NumberEnd`),
  /// and at a `?` (`112?` from text), where the app reads more
  static final RegExp _numberEnds = RegExp('[;,:?xXpPwW]|[eE][xX][tT]');

  /// A run of # at the end, a phone's send key when a digit comes before it
  static final RegExp _sendKey = RegExp(r'#+$');

  /// True when [number], as [match] returns it, is an emergency number in
  /// [countryIso] itself: one of [universal] or the country's own. "+44 999"
  /// matches "999", which a phone in Germany does not know.
  static bool isOwnNumberOf(String? countryIso, String number) {
    final iso = _cleanIso(countryIso);
    return universal.contains(number) || (iso != null && (byCountry[iso]?.contains(number) ?? false));
  }

  /// True when [input] matches an emergency number for [countryIso] or any
  /// server-configured [extraNumbers].
  static bool isEmergency(String input, {String? countryIso, Iterable<String> extraNumbers = const <String>[]}) =>
      match(input, countryIso: countryIso, extraNumbers: extraNumbers) != null;

  static String? _cleanIso(String? countryIso) {
    final trimmed = countryIso?.trim().toUpperCase();
    if (trimmed == null || trimmed.length != 2) return null;
    return trimmed;
  }

  static Set<String> _allowedFor(Set<String> countries, Set<String> extras) => <String>{
    ...universal,
    for (final c in countries) ...?byCountry[c],
    ...extras,
  };

  /// [value] with its percent-encoding decoded; null when that is broken
  /// (`%FF`, a cut-off sequence), so the link is refused (P158c (5)).
  static String? _percentDecode(String value) {
    if (!value.contains('%')) return value;
    try {
      return Uri.decodeComponent(value);
    } on ArgumentError {
      return null;
    } on FormatException {
      return null;
    }
  }
}
