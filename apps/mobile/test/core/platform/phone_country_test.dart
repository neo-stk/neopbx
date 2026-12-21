import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/core/platform/phone_country.dart';
import 'package:neopbx/core/platform/phone_platform.dart';

import '../../../tool/src/time_zones_gen.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  group('the country a phone is in (P95)', () {
    test('a German iPhone in Europe/Paris is in France, a French one in Europe/Berlin in Germany', () {
      expect(phoneCountry(timeZone: 'Europe/Paris', region: 'DE'), 'FR');
      expect(phoneCountry(timeZone: 'Europe/Berlin', region: 'FR'), 'DE');
      expect(phoneCountry(timeZone: 'Europe/Luxembourg', region: 'DE'), 'LU');
    });

    test('a zone without a country, or one the table does not know, falls back to the region', () {
      for (final zone in ['Etc/UTC', 'UTC', 'GMT', 'Mars/Olympus_Mons', '']) {
        expect(
          phoneCountry(timeZone: zone, region: 'de'),
          'DE',
          reason: zone,
        );
      }
      expect(phoneCountry(timeZone: null, region: null), isNull);
    });

    test('on Android the mobile network or the SIM comes first, then the time zone, then the language', () {
      expect(phoneCountry(telephony: 'AT', timeZone: 'Europe/Paris', region: 'DE'), 'AT');
      expect(phoneCountry(telephony: '', timeZone: 'Europe/Paris', region: 'DE'), 'FR');
    });

    test('the platform answers are read anew at every call', () async {
      const channel = MethodChannel('org.neopbx.app/phone_country_test');
      final messenger = TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
      var zone = 'Europe/Paris';
      messenger.setMockMethodCallHandler(
        channel,
        (call) async => switch (call.method) {
          'timeZone' => zone,
          'region' => 'DE',
          _ => null,
        },
      );
      addTearDown(() => messenger.setMockMethodCallHandler(channel, null));
      const dialer = PlatformPhoneDialer(channel);
      expect(await dialer.countryIso(), 'FR');
      zone = 'Europe/Berlin';
      expect(await dialer.countryIso(), 'DE');
    });
  });

  group('the table of time zones', () {
    test('a zone that a line gives several countries, or two lines different ones, takes none', () {
      const tab =
          '# comment\n'
          'FR\t+4852+00220\tEurope/Paris\n'
          'DE,DK,NO\t+5230+01322\tEurope/Berlin\n'
          'BE\t+5050+00420\tEurope/Brussels\n'
          'LU\t+4936+00609\tEurope/Brussels\n'
          'AT\t+4813+01620\tEurope/Vienna\n'
          'AT\t+4813+01620\tEurope/Vienna\n';
      expect(zoneCountries(tab), {'Europe/Paris': 'FR', 'Europe/Vienna': 'AT'});
      expect(tzdataVersion('# version 2026f\n# dataform main\n'), '2026f');
    });

    test('an older name of a zone takes its zone\'s country, never another country\'s (#1443)', () {
      const zones = {
        'Europe/Kyiv': 'UA',
        'Europe/Berlin': 'DE',
        'Europe/Stockholm': 'SE',
        'Europe/Brussels': 'BE',
        'Asia/Kolkata': 'IN',
      };
      const zi =
          '# version 2026f\n'
          'R d 1916 o - Jun 14 23s 1 S\n'
          'Z Europe/Kyiv 2:2:4 - LMT 1880\n'
          'L Europe/Kyiv Europe/Kiev\n'
          'L Asia/Kolkata Asia/Calcutta\n'
          // A link of a link
          'L Asia/Calcutta Asia/Old_Calcutta\n'
          // Its own zone with its own country, linked to another country's
          'L Europe/Berlin Europe/Stockholm\n'
          // No place, and no country
          'L Europe/Brussels CET\n'
          'L Etc/UTC Zulu\n';
      expect(withOlderNames(zones, zi), {
        ...zones,
        'Europe/Kiev': 'UA',
        'Asia/Calcutta': 'IN',
        'Asia/Old_Calcutta': 'IN',
      });
      // A tz database that merges Iceland into Abidjan would give a phone there Ivory Coast's numbers
      expect(
        () => withOlderNames({'Africa/Abidjan': 'CI', 'Atlantic/Reykjavik': 'IS'}, 'L Africa/Abidjan Iceland\n'),
        throwsFormatException,
      );
      expect(zonesMissing(const {'Europe/Kyiv': 'UA'}, const {'Europe/Kyiv': 'UA'}), isEmpty);
      expect(zonesMissing(const {'Europe/Kyiv': 'UA'}, const {'Europe/Kyiv': 'RU', 'Europe/New': 'DE'}), [
        'Europe/Kyiv (RU)',
        'Europe/New (DE)',
      ]);
    });

    test('a phone that reports an older name is in that zone\'s country, not in its region (#1443)', () {
      for (final (zone, country) in const [
        ('Europe/Kiev', 'UA'),
        ('Asia/Calcutta', 'IN'),
        ('Asia/Saigon', 'VN'),
        ('Asia/Katmandu', 'NP'),
        ('Asia/Rangoon', 'MM'),
        ('America/Godthab', 'GL'),
        ('America/Buenos_Aires', 'AR'),
        ('Atlantic/Faeroe', 'FO'),
        ('Europe/Belfast', 'GB'),
        // Merged with another country's zone in some builds of the tz database
        ('Africa/Asmera', 'ER'),
        ('Africa/Timbuktu', 'ML'),
        ('America/Coral_Harbour', 'CA'),
        ('America/Virgin', 'VI'),
        ('Iceland', 'IS'),
        ('Pacific/Truk', 'FM'),
        ('Europe/Stockholm', 'SE'),
        ('Europe/Amsterdam', 'NL'),
      ]) {
        expect(
          phoneCountry(timeZone: zone, region: 'DE'),
          country,
          reason: zone,
        );
      }
      for (final zone in ['CET', 'EST', 'Zulu', 'Etc/GMT0']) {
        expect(
          phoneCountry(timeZone: zone, region: 'DE'),
          'DE',
          reason: '$zone names no place',
        );
      }
    });
  });
}
