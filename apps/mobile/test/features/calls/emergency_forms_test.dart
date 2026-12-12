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

void main() {
  final plans = {
    for (final f in Directory(_plansDir).listSync().whereType<File>().where((f) => f.path.endsWith('.json')))
      (jsonDecode(f.readAsStringSync()) as Map<String, Object?>)['country']! as String:
          jsonDecode(f.readAsStringSync()) as Map<String, Object?>,
  };

  test('the app knows every country a server can be in', () {
    expect(plans.keys.toSet(), EmergencyNumbers.serverCountries);
  });

  for (final MapEntry(key: iso, value: plan) in plans.entries) {
    test('$iso: the app takes every form the server takes for an emergency call', () {
      final numbers = ((plan['emergency']! as Map)['numbers']! as List).cast<String>().toSet();
      expect(EmergencyNumbers.byCountry[iso], numbers, reason: 'emergency_numbers.dart differs from $iso.json');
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
  }
}
