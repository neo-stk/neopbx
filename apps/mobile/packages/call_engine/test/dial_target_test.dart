import 'dart:convert';
import 'dart:io';

import 'package:call_engine/src/engine/dial_target.dart';
import 'package:flutter_test/flutter_test.dart';

/// The server's number plans: the server decides by them which dialled
/// strings are emergency calls.
const _plansDir = '../../../../neopbx-server/numbering/countries';

/// Every form in which the server takes an emergency number of each
/// country, mapped to the number it sends, as the server's own code writes
/// them (numbering/testdata/emergency_forms.json, which
/// TestEmergencyFormsFileIsCurrent keeps current, #1361).
final Map<String, Object?> _formsByCountry =
    jsonDecode(
          File(
            '../../../../neopbx-server/numbering/testdata/emergency_forms.json',
          ).readAsStringSync(),
        )
        as Map<String, Object?>;

Set<String> _serverForms(Map<String, Object?> plan) =>
    (_formsByCountry[plan['country']]! as Map<String, Object?>).keys.toSet();

void main() {
  final plans = [
    for (final f in Directory(
      _plansDir,
    ).listSync().whereType<File>().where((f) => f.path.endsWith('.json')))
      jsonDecode(f.readAsStringSync()) as Map<String, Object?>,
  ];

  test('the plus prefixes are those of the plans', () {
    expect(plans, isNotEmpty);
    expect(plusPrefixes.toSet(), {
      '#31#',
      '*31#',
      for (final p in plans)
        ...((p['anonymous_prefixes'] as List?) ?? const []).cast<String>(),
    });
  });

  // An emergency call is never refused (P84): every form the server takes
  // must be dialable, also written with spaces ("3651 +33 17").
  for (final plan in plans) {
    test(
      '${plan['country']}: every emergency form the server takes is dialable (#1325)',
      () {
        final refused = <String>[
          for (final form in _serverForms(plan)) ...[
            if (dialTarget(form) != form) form,
            if (dialTarget(form.split('').join(' ')) != form)
              form.split('').join(' '),
          ],
        ];
        expect(refused, isEmpty);
      },
    );
  }

  test('a plus elsewhere is refused', () {
    for (final s in [
      '+',
      '12+34',
      '3652+3317',
      '++4930',
      '+49+30',
      '#31#++49112',
    ]) {
      expect(dialTarget(s), isNull, reason: s);
    }
    expect(dialTarget('3651 +33 17'), '3651+3317');
    expect(dialTarget('#31# +49 112'), '#31#+49112');
  });
}
