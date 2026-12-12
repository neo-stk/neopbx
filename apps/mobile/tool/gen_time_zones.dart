// Writes lib/core/platform/time_zone_countries.dart from the tz database's
// zone.tab, which says in which country each time zone lies (P95).
//
//   dart run tool/gen_time_zones.dart [tzdata folder]
//
// The folder defaults to /usr/share/zoneinfo; it needs zone.tab and
// tzdata.zi (whose first lines name the release). The tz database is
// public domain.
import 'dart:io';

import 'src/paths.dart';
import 'src/time_zones_gen.dart';

void main(List<String> args) {
  final dir = args.isEmpty ? tzdataDir : args.single;
  final zones = zoneCountries(File('$dir/zone.tab').readAsStringSync());
  final version = tzdataVersion(File('$dir/tzdata.zi').readAsStringSync());
  File(timeZoneCountriesPath).writeAsStringSync(generateTimeZoneCountries(zones, version));
  stdout.writeln('wrote $timeZoneCountriesPath (${zones.length} zones, tz database $version)');
}
