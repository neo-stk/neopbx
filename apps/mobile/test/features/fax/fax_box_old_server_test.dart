import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/core/api/generated/neopbx_api.g.dart' as api;
import 'package:neopbx/features/fax/fax_models.dart';

void main() {
  test('a fax box of a 1.0.0 server, without print, still reads', () {
    final b = FaxBoxInfo.fromApi(
      api.FaxBox.fromJson({
        'id': '1',
        'department_id': '1',
        'name': 'Office',
        'kind': 'department',
        'extension_id': null,
        'user_id': null,
        'number': '',
        'fax_number': '',
        'station_id': '',
        'header': '',
        'mail_to': <Object?>[],
        'mail_members': true,
        'member_ids': <Object?>[],
        'automatic': false,
        'unread': 0,
        'created_at': '2026-12-05T09:14:03.120Z',
        'updated_at': '2026-12-05T09:14:03.120Z',
        'allowed': {
          'read': true,
          'send': true,
          'retry': true,
          'cancel': true,
          'delete': true,
          'unread': true,
          'forward': true,
          'edit': false,
        },
      }),
    );
    expect(b.prints, isFalse);
  });
}
