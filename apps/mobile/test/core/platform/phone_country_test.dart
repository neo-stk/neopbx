import 'dart:io';

import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/core/platform/phone_country.dart';
import 'package:neopbx/core/platform/phone_platform.dart';
import 'package:neopbx/core/platform/time_zone_countries.dart';

import '../../../tool/src/paths.dart';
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

    // The platform's own tz database: a zone it reports that the app's
    // table lacks would fall back to the region, so it fails here until
    // tool/gen_time_zones.dart runs against a release that has it.
    test('holds every zone of the tz database this machine has, with the same country', () {
      final file = File('$tzdataDir/zone.tab');
      expect(file.existsSync(), isTrue, reason: 'no tz database at $tzdataDir');
      final missing = <String>[
        for (final MapEntry(key: zone, value: country) in zoneCountries(file.readAsStringSync()).entries)
          if (timeZoneCountries[zone] != country) '$zone ($country)',
      ];
      expect(missing, isEmpty, reason: 'run dart run tool/gen_time_zones.dart (table from $timeZoneTableVersion)');
    });
  });
}
