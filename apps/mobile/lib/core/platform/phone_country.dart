import 'time_zone_countries.dart';

/// The country a phone is in, which decides whether an emergency number goes
/// to the phone's own dialer (P95): the mobile network's country, else the
/// SIM's ([telephony], Android only), else the country of the phone's
/// [timeZone] (iOS and Android set it from where the phone is unless the
/// person fixed it by hand), else the [region] setting. A zone of several
/// countries, or of none (UTC), gives no country.
String? phoneCountry({String? telephony, String? timeZone, String? region}) =>
    _iso(telephony) ?? _iso(timeZone == null ? null : timeZoneCountries[timeZone.trim()]) ?? _iso(region);

String? _iso(String? value) {
  final v = value?.trim().toUpperCase();
  return (v != null && RegExp(r'^[A-Z]{2}$').hasMatch(v)) ? v : null;
}
