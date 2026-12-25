import 'dart:convert';
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/features/calls/emergency_numbers.dart';

/// The server's number plans: the server decides by them which dialled
/// strings are emergency calls.
const _plansDir = '../../neopbx-server/numbering/countries';

/// Every form in which the server takes an emergency number of each
/// country, mapped to the number it sends, as the server's own code writes
/// them (numbering/testdata/emergency_forms.json, which
/// TestEmergencyFormsFileIsCurrent keeps current, #1361).
final Map<String, Map<String, String>> _formsByCountry = {
  for (final MapEntry(:key, :value) in (jsonDecode(
    File('../../neopbx-server/numbering/testdata/emergency_forms.json').readAsStringSync(),
  ) as Map<String, Object?>).entries)
    key: (value! as Map<String, Object?>).cast<String, String>(),
};

Map<String, String> _serverForms(Map<String, Object?> plan) => _formsByCountry[plan['country']]!;

/// How the server reads dialled strings, each country's forms with what
/// phones, links and people add after them and strings that only look like
/// one, mapped to the number it sends or "" (numbering/testdata/
/// emergency_readings.json, which TestEmergencyReadingsFileIsCurrent keeps
/// current, P157b). The app reads each one the same way.
final Map<String, Map<String, String>> _readingsByCountry = {
  for (final MapEntry(:key, :value) in (jsonDecode(
    File('../../neopbx-server/numbering/testdata/emergency_readings.json').readAsStringSync(),
  ) as Map<String, Object?>).entries)
    key: (value! as Map<String, Object?>).cast<String, String>(),
};

void main() {
  final plans = {
    for (final f in Directory(_plansDir).listSync().whereType<File>().where((f) => f.path.endsWith('.json')))
      (jsonDecode(f.readAsStringSync()) as Map<String, Object?>)['country']! as String:
          jsonDecode(f.readAsStringSync()) as Map<String, Object?>,
  };

  test('the app knows every country a server can be in', () {
    expect(plans.keys.toSet(), EmergencyNumbers.serverCountries);
    expect({
      for (final MapEntry(:key, :value) in plans.entries)
        if ((value['national_prefix'] ?? '') == '') key,
    }, EmergencyNumbers.withoutNationalPrefix);
  });

  for (final MapEntry(key: iso, value: plan) in plans.entries) {
    test('$iso: the app takes every form the server takes for an emergency call', () {
      final numbers = ((plan['emergency']! as Map)['numbers']! as List).cast<String>().toSet();
      expect(EmergencyNumbers.byCountry[iso], numbers, reason: 'emergency_numbers.dart differs from $iso.json');
      expect(EmergencyNumbers.helpLines[iso] ?? const <String>{}, {
        for (final h in ((plan['help_lines'] as List?) ?? const []).cast<Map<String, Object?>>())
          if (h['emergency'] == true) h['number'],
      }, reason: 'help lines in emergency_numbers.dart differ from $iso.json');
      final anonymous = ((plan['anonymous_prefixes'] as List?) ?? const []).cast<String>().toSet()
        ..removeAll(['#31#', '*31#']);
      expect(
        (EmergencyNumbers.anonymousPrefixes[iso] ?? const []).toSet(),
        anonymous,
        reason: 'anonymous prefixes in emergency_numbers.dart differ from $iso.json',
      );
      final missed = <String>[];
      for (final MapEntry(key: form, value: n) in _serverForms(plan).entries) {
        // A phone in that country.
        if (EmergencyNumbers.match(form, countryIso: iso) != n) missed.add('$form on a phone in $iso');
        // A computer knows no country; a person without route.view does
        // not get the server's list (403): every country's numbers count
        // (P90).
        if (EmergencyNumbers.match(form, countries: EmergencyNumbers.serverCountries) != n) {
          missed.add('$form on a computer');
        }
      }
      expect(missed, isEmpty);
    });

    test('$iso: the app reads every dialled string as the server does', () {
      final forms = _serverForms(plan);
      final wrong = <String>[];
      final readings = _readingsByCountry[iso]!;
      for (final MapEntry(key: dialled, value: want) in readings.entries) {
        // A ? before the number is read by the app as before, where the
        // server refuses it (P158d (5)): the app reads the rest
        final read = dialled.startsWith('?') ? readings[dialled.substring(1)]! : want;
        final expected = read.isEmpty ? null : read;
        // A phone in that country, by the app's own numbers
        final own = EmergencyNumbers.match(dialled, countryIso: iso);
        // *82 shows the number for one call in North America, and only a phone
        // there reads it; to the server it is the barge code (P158c (2))
        final north = iso == 'US' && dialled.startsWith('*82') ? readings[dialled.substring(3)] : expected;
        if (own != north) wrong.add('"$dialled" on a phone in $iso: $own, expected: $north');
        // By the server's list, as the app keeps it
        final key = EmergencyNumbers.serverKey(dialled);
        final listed = key == null ? null : EmergencyNumbers.readForms(key, forms, iso);
        if (listed != expected) wrong.add('"$dialled" by the list: $listed, the server: $expected');
      }
      expect(wrong, isEmpty, reason: '${wrong.length} readings differ');
    });
  }
}
