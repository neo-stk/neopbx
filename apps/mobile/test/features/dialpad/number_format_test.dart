import 'dart:convert';
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/features/calls/emergency_numbers.dart';
import 'package:neopbx/features/dialpad/number_format.dart';

void main() {
  // The cases the web caller's smart paste is tested with too (#973).
  group('the shared smart paste cases', () {
    final cases =
        jsonDecode(File('../../web-ui/tests/fixtures/smart-paste.json').readAsStringSync()) as Map<String, Object?>;
    List<(String, String?)> pairs(String key) => [
      for (final p in (cases[key]! as List<Object?>).cast<List<Object?>>()) (p[0]! as String, p[1] as String?),
    ];
    List<String> refused(String key) => [for (final s in cases[key]! as List<Object?>) s! as String];

    test('Paste takes these', () {
      for (final (input, want) in pairs('paste')) {
        expect(extractPastedPhoneNumber(input), want, reason: 'Paste of "$input"');
      }
    });
    test('Paste refuses these', () {
      for (final input in refused('pasteRefused')) {
        expect(extractPastedPhoneNumber(input), isNull, reason: 'Paste of "$input"');
      }
    });
    test('the dial pad offers these by itself', () {
      for (final (input, want) in pairs('offer')) {
        expect(extractSmartPastePhoneNumber(input), want, reason: 'offer of "$input"');
      }
    });
    test('and never these, such as a sign-in code', () {
      for (final input in refused('offerRefused')) {
        expect(extractSmartPastePhoneNumber(input), isNull, reason: 'offer of "$input"');
      }
    });
  });

  test('paste knows every emergency number of the number plans (#1284)', () {
    final missed = [
      for (final f in Directory('../../neopbx-server/numbering/countries').listSync().whereType<File>())
        if (f.path.endsWith('.json'))
          for (final n
              in ((jsonDecode(f.readAsStringSync()) as Map<String, Object?>)['emergency']! as Map)['numbers']! as List)
            if (!proseEmergencyNumbers.contains(n)) n,
    ];
    expect(missed, isEmpty);
  });

  test('numbers are written in groups with one space', () {
    expect(formatNumber('+493023125417'), '+49 30 23125 417');
    expect(formatNumber('03023125417'), '030 23125 417');
    expect(formatNumber('+49 (0)30 23125-417'), '+49 30 23125 417');
    expect(formatNumber('030/23125-417'), '030 23125 417');
    expect(formatNumber('+49221012'), '+49 221 012');
    expect(formatNumber('202'), '202');
    expect(formatNumber('+4930'), '+49 30');
    expect(formatNumber('12345678'), '123 456 78');
  });

  test('the zero after +39 belongs to a landline, not to a mobile or a number of another country', () {
    expect(formatNumber('+39 (0)6 1234 5678'), formatNumber('+390612345678'));
    expect(sameNumber('+39 (0)6 1234 5678', '+390612345678'), isTrue);
    expect(EmergencyNumbers.normalize('+39 (0)6 1234 5678'), '+390612345678');
    expect(formatNumber('+39 (0)333 123 4567'), formatNumber('+393331234567'));
    expect(sameNumber('+48 (0)90 123 45 67', '+48901234567'), isTrue);
    expect(EmergencyNumbers.normalize('+49 (0)30 23125 417'), '+493023125417');
  });

  test('anything that is not a number stays as it is', () {
    expect(formatNumber('Lea'), 'Lea');
    expect(formatNumber('*20*202'), '*20*202');
    expect(formatNumber('+'), '+');
  });

  test('a pasted number loses its decoration, URI parameters, pause suffixes and trunk prefix', () {
    expect(normalizePastedNumber('+49 (0)30 231 25-000'), '+493023125000');
    expect(normalizePastedNumber('0049 30 23125 417'), '+493023125417');
    expect(normalizePastedNumber('tel 030/23125-417'), '03023125417');
    expect(normalizePastedNumber('tel:112;phone-context=+49'), '112');
    expect(normalizePastedNumber('tel:%2B49%20112'), '+49112');
    expect(normalizePastedNumber('tel:%FF'), '%FF', reason: 'not UTF-8: kept as it is');
    expect(normalizePastedNumber('sip:112@pbx.fernhill.example'), '112');
    expect(normalizePastedNumber('112,9'), '112');
    expect(normalizePastedNumber('112;9'), '112');
    expect(normalizePastedNumber('112p9'), '112');
    expect(normalizePastedNumber('112w9'), '112');
    expect(normalizePastedNumber('#31#+49 112'), '#31#+49112');
    expect(normalizePastedNumber('\u202A+49 112\u202C'), '+49112');
    expect(normalizePastedNumber('Lea Brandt'), 'Lea Brandt');
  });

  test('the same number written two ways', () {
    expect(sameNumber('+49 30 23125 417', '030 23125 417', country: 'DE'), isTrue);
    expect(sameNumber('0049 30 23125 417', '+49 (0)30 23125-417'), isTrue);
    expect(sameNumber('+49 30 23125 417', '030 23125 418', country: 'DE'), isFalse);
    // Not Germany's while the country is not known
    expect(sameNumber('+49 30 23125 417', '030 23125 417'), isFalse);
    // A national number is the phone system's country's
    expect(sameNumber('+49 30 23125 417', '030 23125 417', country: 'AT'), isFalse);
    expect(sameNumber('+43 1 0123456', '01 0123456', country: 'AT'), isTrue);
    expect(sameNumber('+39 06 1234 5678', '06 12345678', country: 'IT'), isTrue);
  });

  test('extractPastedPhoneNumber cleans formatted numbers, URIs, emergency numbers and sentences', () {
    expect(extractPastedPhoneNumber('+49 (0)30 23125-417'), '+493023125417');
    expect(extractPastedPhoneNumber('0049 (0)30 / 23125 417'), '+493023125417');
    expect(extractPastedPhoneNumber('(030) 23125.417'), '03023125417');
    expect(extractPastedPhoneNumber('tel:+49 30 23125 417'), '+493023125417');
    expect(extractPastedPhoneNumber('tel:%2B49%2030%2023125%20417'), '+493023125417');
    expect(extractPastedPhoneNumber('tel:112;phone-context=+49'), '112');
    expect(extractPastedPhoneNumber('sip:112@pbx.fernhill.example'), '112');
    expect(extractPastedPhoneNumber('030 23125 417 ext. 9'), '03023125417');
    expect(extractPastedPhoneNumber('112'), '112');
    expect(extractPastedPhoneNumber('000'), '000');
    expect(extractPastedPhoneNumber('+49 112'), '+49112');
    expect(extractPastedPhoneNumber('#31#112'), '#31#112');
    expect(extractPastedPhoneNumber('202'), '202');
    expect(extractPastedPhoneNumber('\u202A+49 30 23125 417\u202C'), '+493023125417');
    expect(extractPastedPhoneNumber('call me on 030 23125 417 tomorrow'), '03023125417');
    expect(extractPastedPhoneNumber('Reach Greta at +49 (0)30 23125-417.'), '+493023125417');
    expect(extractPastedPhoneNumber('Use tel:+49 30 23125 417 to reach us'), '+493023125417');
    expect(extractPastedPhoneNumber('Emergency: 112.'), '112');
    // Austria's and Switzerland's short emergency and help numbers too
    for (final n in const ['128', '140', '141', '143', '145', '147', '1414', '1415', '196', '197', '1530', '116117']) {
      expect(extractPastedPhoneNumber('Notruf: $n.'), n);
    }
    expect(extractPastedPhoneNumber('After 14:30 on 17.04.2026 call 030 23125 417'), '03023125417');
  });

  test('extractPastedPhoneNumber refuses non-numbers, dates, URLs, emails, IPs and huge IDs', () {
    for (final sample in const [
      '',
      '   ',
      'hello world',
      'https://pbx.fernhill.example/calls/03023125417',
      'greta03023125417@fernhill.example',
      '2026-04-17',
      '17.04.2026',
      '04/17/2026',
      '14:30:00',
      '192.168.1.10',
      '0.0.92',
      '19.99 EUR',
      'Meeting in 2026',
      'See you at 14:30 on 17.04.2026',
      '999988887777666655554444',
    ]) {
      expect(extractPastedPhoneNumber(sample), isNull, reason: 'should refuse "$sample"');
    }
  });

  test('extractSmartPastePhoneNumber is conservative on long bodies and short ambiguous numbers', () {
    expect(extractSmartPastePhoneNumber('030 23125 417'), '03023125417');
    expect(extractSmartPastePhoneNumber('call me on 030 23125 417 tomorrow'), '03023125417');
    expect(extractSmartPastePhoneNumber('tel:+49 30 23125 417'), '+493023125417');
    expect(extractSmartPastePhoneNumber('112'), '112');
    expect(extractSmartPastePhoneNumber('2026'), isNull);
    expect(extractSmartPastePhoneNumber('Order 202'), isNull);
    expect(extractSmartPastePhoneNumber('${'x' * 150} 030 23125 417'), isNull);
  });

  test('extractPastedPhoneNumber handles Unicode formatting and refuses hostile input', () {
    // Legitimate Unicode bidi marks (iOS/Android LRE..PDF, LRI..PDI, ALM) and non-breaking hyphens/spaces.
    expect(extractPastedPhoneNumber('\u061C+49\u061C 30\u00A023125\u2011417'), '+493023125417');
    expect(extractPastedPhoneNumber('\u2066030\u202F23125\u2013417\u2069'), '03023125417');

    // Very long input and regex-backtracking payloads finish instantly and return null.
    final sw = Stopwatch()..start();
    expect(extractPastedPhoneNumber('${'a' * 100000}030 23125 417'), isNull);
    expect(extractPastedPhoneNumber('${'a.' * 2000}1'), isNull);
    expect(extractSmartPastePhoneNumber('${'a' * 100000}030 23125 417'), isNull);
    expect(sw.elapsedMilliseconds, lessThan(200));

    // Right-to-left override (RLO) visual digit-order spoofing is refused.
    expect(extractPastedPhoneNumber('\u202E714 52132 030\u202C'), isNull);
    expect(extractSmartPastePhoneNumber('\u202E714 52132 030\u202C'), isNull);

    // Lookalike digits from other scripts and letter homoglyphs never spoof or truncate a number.
    for (final spoof in const [
      '٠٣٠ ٢٣١٢٥ ٤١٧', // Arabic-Indic
      '۰۳۰ ۲۳۱۲۵ ۴۱۷', // Extended Arabic-Indic
      '०३० २३१२५ ४१७', // Devanagari
      '０３０ ２３１２５ ４１７', // Fullwidth
      '𝟎𝟑𝟎 𝟐𝟑𝟏𝟐𝟓 𝟒𝟏𝟕', // Mathematical bold
      '+49 3٥ 23125 417', // Arabic-Indic 5 spoofing 0 mid-number
      '+49 3৪ 23125 417', // Bengali 4 spoofing 8 mid-number
      '+４9 30 23125 417', // Fullwidth 4 mixed with ASCII
      'О30 23125 417', // Cyrillic capital O lookalike for 0
      '+49 3O 23125 417', // Latin O lookalike for 0 mid-number
      '030 23I25 417', // Latin I lookalike for 1 mid-number
    ]) {
      expect(extractPastedPhoneNumber(spoof), isNull, reason: 'must refuse lookalike input "$spoof"');
      expect(extractSmartPastePhoneNumber(spoof), isNull, reason: 'smart paste must refuse "$spoof"');
    }

    // Numbers hidden inside URLs (queries, fragments, non-http schemes, bare domains, non-phone SIP/tel URIs).
    for (final urlSample in const [
      'See https://pbx.fernhill.example/callback?to=tel:+493023125417',
      'Open https://pbx.fernhill.example/calls/030-23125-417.',
      'wss://pbx.fernhill.example/ws/03023125417',
      'neopbx://enrol#server=pbx.fernhill.example&code=03023125417',
      'pbx.fernhill.example/calls/03023125417',
      'pbx.fernhill.example:8443/03023125417',
      'neopbx.org?phone=03023125417',
      'sip:alice@pbx.fernhill.example:5060/03023125417',
      'tel://pbx.fernhill.example/03023125417',
      'http://192.168.1.10:8080/03023125417',
    ]) {
      expect(extractPastedPhoneNumber(urlSample), isNull, reason: 'must not extract number from URL "$urlSample"');
      expect(extractSmartPastePhoneNumber(urlSample), isNull, reason: 'smart paste must ignore URL "$urlSample"');
    }
  });
}
