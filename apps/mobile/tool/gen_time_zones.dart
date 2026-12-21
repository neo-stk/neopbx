// Writes lib/core/platform/time_zone_countries.dart from the tz database,
// which says in which country each time zone lies (P95): the zones of its
// zone.tab, and their older names from tzdata.zi (#1443).
//
//   dart run tool/gen_time_zones.dart [--check] [tzdata folder]
//
// The folder defaults to /usr/share/zoneinfo; it needs zone.tab and
// tzdata.zi (whose first lines name the release). The tz database is
// public domain. --check writes nothing and fails when the tz database has a
// zone the table lacks or gives another country; the nightly run does it.
import 'dart:io';

import 'package:neopbx/core/platform/time_zone_countries.dart';

import 'src/paths.dart';
import 'src/time_zones_gen.dart';

void main(List<String> args) {
  final check = args.contains('--check');
  final dir = args.where((a) => a != '--check').firstOrNull ?? tzdataDir;
  final tzdataZi = File('$dir/tzdata.zi').readAsStringSync();
  final zones = withOlderNames(zoneCountries(File('$dir/zone.tab').readAsStringSync()), tzdataZi);
  final version = tzdataVersion(tzdataZi);
  if (check) {
    final missing = zonesMissing(timeZoneCountries, zones);
    if (missing.isEmpty) return;
    stderr.writeln(
      'The table of time zones ($timeZoneTableVersion) lacks zones of tz database $version, or gives them '
      'another country: ${missing.join(', ')}. Run dart run tool/gen_time_zones.dart in apps/mobile.',
    );
    exitCode = 1;
    return;
  }
  File(timeZoneCountriesPath).writeAsStringSync(generateTimeZoneCountries(zones, version));
  stdout.writeln('wrote $timeZoneCountriesPath (${zones.length} zones, tz database $version)');
}
