import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/core/api/generated/neopbx_api.g.dart' as api;
import 'package:neopbx/features/car/car_wiring.dart';

api.Meeting meeting({String? organiser}) => api.Meeting.fromJson({
  'id': 'm1',
  'department_id': 'd1',
  'organiser': organiser == null ? null : {'id': organiser, 'name': 'Clara Fernhill'},
  'kind': 'scheduled',
  'title': 'Weekly team call',
  'description': '',
  'link': 'abcdefghijklmnopqrstuvwxyz',
  'url': 'https://pbx.example/meet/abcdefghijklmnopqrstuvwxyz',
  'number': '123456789',
  'has_passcode': true,
  'passcode': null,
  'profile': 'standard',
  'lobby': false,
  'locked': false,
  'wait_for_organiser': false,
  'allow_guests': false,
  'rights': {'audio': true, 'video': true, 'screen_share': true, 'chat': true},
  'starts_at': '2026-12-09T09:00:00.000Z',
  'ends_at': '2026-12-09T10:00:00.000Z',
  'time_zone': 'Europe/Berlin',
  'live_since': null,
  'ended_at': null,
  'invitees': <Object>[],
  'created_at': '2026-12-01T09:00:00.000Z',
  'updated_at': '2026-12-01T09:00:00.000Z',
});

void main() {
  test('the car joins by phone every meeting the person is in, with an extension of their own (#939)', () {
    expect(carMeetingJoinable(meeting(organiser: '7'), extensionNumber: '200'), isTrue);
    // A meeting someone else organises: the person is invited to it.
    expect(carMeetingJoinable(meeting(organiser: '8'), extensionNumber: '200'), isTrue);
    expect(carMeetingJoinable(meeting(organiser: '7'), extensionNumber: ''), isFalse);
    final ended = api.Meeting.fromJson({...meeting(organiser: '7').toJson(), 'ended_at': '2026-12-09T10:00:00.000Z'});
    expect(carMeetingJoinable(ended, extensionNumber: '200'), isFalse);
  });
}
