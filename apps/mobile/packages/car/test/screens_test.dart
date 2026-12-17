import 'dart:typed_data';

import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx_car/neopbx_car.dart';

import 'fixtures.dart';

CarCommand? actionOf(CarModel m, String screen, String item) {
  final id = m.screen(screen)?.item(item)?.actionId;
  return id == null ? null : CarCommand.parse(id);
}

void main() {
  group('tabs', () {
    test('four tabs with badges for unseen missed calls and new voicemail', () {
      final m = build(sampleState);
      expect(m.tabs.map((t) => t.title), ['Favourites', 'Recent', 'Voicemail', 'More']);
      expect(m.rootScreenId, CarScreenIds.favourites);
      expect(m.tabs[1].badge, isTrue);
      expect(m.tabs[2].badge, isTrue);
      expect(m.blocked, isFalse);
    });

    test('no badges when everything is seen and heard', () {
      const s = CarState(
        recent: [CarRecentCall(id: 'c', name: 'A', number: '201', kind: CarCallKind.missed, time: '09:00')],
        voicemails: [CarVoicemail(id: 'v', caller: 'A', number: '', time: '1', length: '1', heard: true)],
      );
      final m = build(s);
      expect(m.tabs[1].badge, isFalse);
      expect(m.tabs[2].badge, isFalse);
    });
  });

  group('favourites', () {
    test('a person with one number is called with one tap', () {
      final m = build(sampleState);
      final row = m.screen(CarScreenIds.favourites)!.item('f:201')!;
      expect(row.title, 'Jonas Weber');
      expect(row.texts, ['Free, 201']);
      expect(row.icon, CarIcon.available);
      expect(CarCommand.parse(row.actionId!), const CallNumber('201', name: 'Jonas Weber'));
    });

    test('a person with more numbers opens their numbers', () {
      final m = build(sampleState);
      final row = m.screen(CarScreenIds.favourites)!.item('f:202')!;
      expect(row.actionId, isNull);
      expect(row.screenId, CarScreenIds.person('f:202'));
      final numbers = m.screen(CarScreenIds.person('f:202'))!;
      expect(numbers.items.map((i) => i.title), ['202', '+49 30 23125 417']);
      expect(actionOf(m, numbers.id, 'n1'), const CallNumber('+49 30 23125 417', name: 'Lea Brandt'));
    });

    test('a meeting that starts soon is offered on top', () {
      final m = build(sampleState);
      final first = m.screen(CarScreenIds.favourites)!.items.first;
      expect(first.title, 'Weekly team call');
      expect(first.texts, ['Starts at 10:00']);
      expect(CarCommand.parse(first.actionId!), const JoinMeeting('m1'));
    });

    test('the list stays within the car limit with the pinned rows', () {
      final many = [for (var i = 0; i < 20; i++) CarPerson(id: '$i', name: 'P$i', number: '3$i')];
      final m = build(withState(sampleState, favourites: many), limit: 6);
      expect(m.screen(CarScreenIds.favourites)!.items, hasLength(6));
    });

    test('empty favourites say so', () {
      final m = build(withState(sampleState, favourites: [], meetings: []));
      final s = m.screen(CarScreenIds.favourites)!;
      expect(s.items, isEmpty);
      expect(s.emptyText, 'No favourites yet');
    });
  });

  test("a colleague's picture goes with their rows in favourites, team and recent (#1101)", () {
    final picture = Uint8List.fromList([0x89, 0x50, 0x4E, 0x47]);
    final jonasWithPicture = CarPerson(
      id: jonas.id,
      name: jonas.name,
      number: jonas.number,
      presence: jonas.presence,
      picture: picture,
    );
    final s = CarState(
      favourites: [jonasWithPicture, lea],
      team: [jonasWithPicture],
      recent: [
        CarRecentCall(
          id: 'c1',
          name: 'Jonas Weber',
          number: '201',
          kind: CarCallKind.outgoing,
          time: '09:12',
          picture: picture,
        ),
        sampleState.recent[1],
      ],
    );
    final m = build(s);
    expect(m.screen(CarScreenIds.favourites)!.item('f:201')!.picture, same(picture));
    expect(m.screen(CarScreenIds.favourites)!.item('f:202')!.picture, isNull);
    expect(m.screen(CarScreenIds.team)!.item('c:201')!.picture, same(picture));
    expect(m.screen(CarScreenIds.team)!.item('c:201')!.texts, [
      'Free, 201',
    ], reason: 'the text still says the presence');
    expect(m.screen(CarScreenIds.recent)!.items.firstWhere((i) => i.id == 'r:c1').picture, same(picture));
    expect(m.screen(CarScreenIds.recent)!.items.firstWhere((i) => i.id == 'r:c2').picture, isNull);
    // A picture that comes later is a change the car is sent again.
    final row = m.screen(CarScreenIds.favourites)!.item('f:201')!;
    expect(
      row == CarItem(id: row.id, title: row.title, texts: row.texts, icon: row.icon, actionId: row.actionId),
      isFalse,
    );
  });

  group('recent', () {
    test('missed calls come first, a hidden number cannot be called', () {
      final m = build(sampleState);
      final s = m.screen(CarScreenIds.recent)!;
      expect(s.sections.first.title, 'Missed');
      expect(s.items.first.id, 'r:c2');
      expect(s.items.first.texts, ['Missed, 08:55']);
      expect(s.items.first.icon, CarIcon.callMissed);
      expect(actionOf(m, s.id, 'r:c1'), const CallNumber('201', name: 'Jonas Weber'));
      final hidden = s.item('r:c3')!;
      expect(hidden.actionId, isNull);
      expect(hidden.texts, ['Incoming, Yesterday, No number']);
    });
  });

  group('voicemail', () {
    test('rows open the message with play, call back, heard and delete', () {
      final m = build(sampleState);
      final row = m.screen(CarScreenIds.voicemail)!.item('v:v1')!;
      expect(row.texts, ['New, 09:42, 00:14']);
      final detail = m.screen(row.screenId!)!;
      expect(detail.items.map((i) => i.id), ['play', 'callback', 'heard', 'delete']);
      expect(actionOf(m, detail.id, 'play'), const PlayVoicemail('v1'));
      expect(actionOf(m, detail.id, 'callback'), const CallNumber('+49 30 23125 017', name: 'Lena Brandt'));
      expect(detail.item('heard')!.title, 'Mark as heard');
      expect(actionOf(m, detail.id, 'heard'), const MarkVoicemail('v1', heard: true));
      expect(actionOf(m, detail.id, 'delete'), const DeleteVoicemail('v1'));
    });

    test('the playing message offers stop, a heard one mark as new', () {
      final m = build(withState(sampleState, playing: 'v2'));
      final detail = m.screen(CarScreenIds.message('v2'))!;
      expect(detail.item('play')!.title, 'Stop');
      expect(actionOf(m, detail.id, 'play'), const StopVoicemail());
      expect(actionOf(m, detail.id, 'heard'), const MarkVoicemail('v2', heard: false));
      expect(m.screen(CarScreenIds.voicemail)!.item('v:v2')!.icon, CarIcon.play);
    });
  });

  group('more', () {
    test('lists team, contacts, meetings, status and queues; one phone system hides the switch', () {
      final m = build(sampleState);
      final more = m.screen(CarScreenIds.more)!;
      expect(more.items.map((i) => i.id), ['team', 'contacts', 'meetings', 'status', 'queues']);
      expect(more.item('status')!.texts, ['Available']);
      expect(more.item('meetings')!.texts, ['Weekly team call, Starts at 10:00']);
    });

    test('several phone systems: the one in use is chosen, a signed-out one cannot be picked', () {
      final m = build(
        withState(
          sampleState,
          systems: const [
            fernhill,
            CarPhoneSystem(id: 'sys-2', name: 'Fernhill Labs', active: false),
            CarPhoneSystem(id: 'sys-3', name: 'Old office', active: false, signedIn: false),
          ],
        ),
      );
      expect(m.screen(CarScreenIds.more)!.item('systems')!.texts, ['Fernhill IT']);
      final s = m.screen(CarScreenIds.systems)!;
      expect(s.item('sys:sys-1')!.selected, isTrue);
      expect(s.item('sys:sys-1')!.actionId, isNull);
      expect(actionOf(m, s.id, 'sys:sys-2'), const SwitchSystem('sys-2'));
      expect(s.item('sys:sys-3')!.actionId, isNull);
      expect(s.item('sys:sys-3')!.texts, ['Not signed in']);
    });

    test('the team shows who is free first', () {
      final m = build(sampleState);
      final team = m.screen(CarScreenIds.team)!;
      expect(team.items.map((i) => i.title), ['Jonas Weber', 'Lea Brandt', 'Lukas Meyer']);
      expect(team.items.map((i) => i.texts.single), ['Free, 201', 'On a call, 202', 'Away, 203']);
    });

    test('contacts call their number', () {
      final m = build(sampleState);
      expect(actionOf(m, CarScreenIds.contacts, 'p:pb-7'), const CallNumber('+49 30 23125 640', name: 'Hannah Becker'));
    });

    test('meetings and rooms: what cannot be joined by phone has no action', () {
      final m = build(sampleState);
      final s = m.screen(CarScreenIds.meetings)!;
      expect(s.sections.map((x) => x.title), ['Today', 'Conference rooms', 'Discord channels']);
      expect(actionOf(m, s.id, 'm:m1'), const JoinMeeting('m1'));
      expect(s.item('m:m2')!.actionId, isNull);
      expect(s.item('m:m2')!.texts, ['Starts at 15:00, Not by phone']);
      expect(actionOf(m, s.id, 'room:r1'), const JoinRoom('r1'));
      expect(s.item('room:r1')!.texts, ['850, 2 in the room']);
      expect(s.item('room:r2')!.actionId, isNull);
      expect(s.item('room:r2')!.texts, ['852, Needs a PIN']);
    });

    test('Discord channels are called by their number', () {
      final m = build(sampleState);
      final s = m.screen(CarScreenIds.meetings)!;
      expect(s.sections.last.title, 'Discord channels');
      expect(s.item('discord:d1')!.texts, ['850, 1 in the room']);
      expect(actionOf(m, s.id, 'discord:d1'), const CallNumber('850', name: 'Telefonkonferenz'));
    });

    test('status: the current one is chosen, the others set it', () {
      final m = build(sampleState);
      final s = m.screen(CarScreenIds.status)!;
      expect(s.item('s:available')!.selected, isTrue);
      expect(s.item('s:available')!.actionId, isNull);
      expect(actionOf(m, s.id, 's:dnd'), const SetStatus('dnd'));
    });

    test('queues log in and out', () {
      final m = build(sampleState);
      final s = m.screen(CarScreenIds.queues)!;
      expect(s.item('q:q1')!.texts, ['Logged in, 3 waiting']);
      expect(actionOf(m, s.id, 'q:q1'), const SetQueue('q1', loggedIn: false));
      expect(actionOf(m, s.id, 'q:q2'), const SetQueue('q2', loggedIn: true));
    });

    test('no status and no queues: no rows and no screens for them', () {
      const s = CarState(systems: [fernhill]);
      final m = build(s);
      expect(m.screen(CarScreenIds.more)!.items.map((i) => i.id), ['team', 'contacts', 'meetings']);
      expect(m.screen(CarScreenIds.status), isNull);
      expect(m.screen(CarScreenIds.queues), isNull);
    });
  });

  group('calls', () {
    test('an incoming call is on top and is answered or declined', () {
      final m = build(
        withState(
          sampleState,
          call: const CarCall(name: 'Jonas Weber', number: '201', phase: CarCallPhase.incoming, line: 'Support'),
        ),
      );
      final row = m.screen(CarScreenIds.favourites)!.items.first;
      expect(row.title, 'Jonas Weber');
      expect(row.texts, ['Incoming call', 'Called Support']);
      expect(row.screenId, CarScreenIds.incoming);
      final pane = m.screen(CarScreenIds.incoming)!;
      expect(pane.kind, CarScreenKind.pane);
      expect(pane.message, 'Jonas Weber, Called Support');
      expect(pane.buttons.map((b) => CarCommand.parse(b.actionId)), [const AnswerCall(), const DeclineCall()]);
      expect(pane.buttons.first.primary, isTrue);
      expect(m.screen(CarScreenIds.call), isNull);
    });

    test('in a call: mute, hold, transfer, add someone and hang up', () {
      final m = build(
        withState(
          sampleState,
          call: const CarCall(name: 'Jonas Weber', number: '201', phase: CarCallPhase.active),
        ),
      );
      expect(m.screen(CarScreenIds.favourites)!.items.first.texts, ['In a call']);
      final s = m.screen(CarScreenIds.call)!;
      expect(s.items.map((i) => i.id), ['state', 'mute', 'hold', 'transfer', 'add', 'hangup']);
      expect(actionOf(m, s.id, 'mute'), const SetMuted(muted: true));
      expect(actionOf(m, s.id, 'hold'), const SetHeld(held: true));
      expect(actionOf(m, s.id, 'hangup'), const HangUp());
      expect(s.item('transfer')!.screenId, CarScreenIds.transfer);
    });

    test('a fax call is a fax with hang up only', () {
      final m = build(
        withState(
          sampleState,
          call: const CarCall(
            name: 'Nordlicht Bäckerei',
            number: '+49 30 23125 417',
            phase: CarCallPhase.active,
            fax: true,
          ),
        ),
      );
      final s = m.screen(CarScreenIds.call)!;
      expect(s.items.map((i) => i.id), ['state', 'hangup']);
      expect(s.item('state')!.title, 'Fax');
      expect(actionOf(m, s.id, 'hangup'), const HangUp());
      expect(m.screen(CarScreenIds.transfer), isNull, reason: 'nobody transfers a fax machine');
    });

    test('transfer targets: favourites and recent numbers, each once, not the caller', () {
      final m = build(
        withState(
          sampleState,
          call: const CarCall(name: 'Jonas Weber', number: '201', phase: CarCallPhase.active),
        ),
      );
      final t = m.screen(CarScreenIds.transfer)!;
      expect(t.items.map((i) => i.title), ['Lea Brandt', '+49 30 23125 017']);
      expect(CarCommand.parse(t.items.first.actionId!), const TransferCall('202'));
      final a = m.screen(CarScreenIds.add)!;
      expect(CarCommand.parse(a.items.first.actionId!), const AddToCall('202'));
    });

    test('held and muted with a second call: resume, unmute and swap', () {
      final m = build(
        withState(
          sampleState,
          call: const CarCall(
            name: 'Jonas Weber',
            number: '201',
            phase: CarCallPhase.held,
            muted: true,
            onHoldName: 'Lea Brandt',
          ),
        ),
      );
      final s = m.screen(CarScreenIds.call)!;
      expect(s.item('state')!.title, 'On hold, Muted');
      expect(actionOf(m, s.id, 'mute'), const SetMuted(muted: false));
      expect(s.item('mute')!.title, 'Unmute');
      expect(actionOf(m, s.id, 'hold'), const SetHeld(held: false));
      expect(s.item('swap')!.texts, ['Lea Brandt, on hold']);
      expect(s.item('add'), isNull);
    });

    test('calling out: only mute and hang up', () {
      final m = build(
        withState(
          sampleState,
          call: const CarCall(name: 'Lea Brandt', number: '202', phase: CarCallPhase.outgoing),
        ),
      );
      expect(m.screen(CarScreenIds.call)!.items.map((i) => i.id), ['state', 'mute', 'hangup']);
      expect(m.screen(CarScreenIds.transfer), isNull);
    });
  });

  group('states that block the car', () {
    test('locked: one sentence, no data, blocked', () {
      final m = build(withState(sampleState, locked: true));
      expect(m.blocked, isTrue);
      expect(m.tabs, isEmpty);
      expect(m.screens, hasLength(1));
      expect(m.root.kind, CarScreenKind.message);
      expect(m.root.message, 'Unlock NeoPBX when you are parked.');
    });

    test('signed out: one sentence', () {
      final m = build(withState(sampleState, signedIn: false));
      expect(m.blocked, isTrue);
      expect(m.root.title, 'Not signed in');
      expect(m.root.message, 'Sign in to NeoPBX when you are parked.');
    });

    test('no network, the phone system does not answer, no microphone: one sentence each', () {
      expect(
        build(withState(sampleState, notice: CarNotice.offline)).root.message,
        'No network. NeoPBX connects again by itself.',
      );
      expect(
        build(withState(sampleState, notice: CarNotice.unreachable)).root.message,
        'The phone system does not answer. NeoPBX tries again by itself.',
      );
      final mic = build(withState(sampleState, notice: CarNotice.microphone));
      expect(mic.root.message, 'NeoPBX may not use the microphone. Allow it in the settings when you are parked.');
      expect(mic.root.title, 'Fernhill IT');
      expect(mic.blocked, isFalse);
    });

    test('a call in progress keeps the screens when the network drops', () {
      final m = build(
        withState(
          sampleState,
          notice: CarNotice.offline,
          call: const CarCall(name: 'Jonas Weber', number: '201', phase: CarCallPhase.reconnecting),
        ),
      );
      expect(m.tabs, hasLength(4));
      expect(m.screen(CarScreenIds.favourites)!.items.first.texts, ['Reconnecting']);
    });
  });

  test('German texts say du', () {
    final m = build(withState(sampleState, signedIn: false, languageCode: 'de'), strings: CarStrings.german);
    expect(m.root.message, 'Melde dich bei NeoPBX an, wenn du parkst.');
    final de = build(sampleState, strings: CarStrings.german);
    expect(de.tabs.map((t) => t.title), ['Favoriten', 'Letzte', 'Mailbox', 'Mehr']);
  });

  test('no screen is deeper than three steps and every opened screen exists', () {
    final m = build(
      withState(
        sampleState,
        call: const CarCall(name: 'Jonas Weber', number: '201', phase: CarCallPhase.active),
      ),
    );
    int depth(String id, Set<String> seen) {
      if (!seen.add(id)) return 0;
      final s = m.screen(id);
      expect(s, isNotNull, reason: 'screen $id is opened but missing');
      var deepest = 0;
      for (final i in s!.items) {
        if (i.screenId != null) {
          final d = depth(i.screenId!, {...seen});
          if (d > deepest) deepest = d;
        }
      }
      return 1 + deepest;
    }

    for (final tab in m.tabs) {
      expect(depth(tab.screenId, {}), lessThanOrEqualTo(3), reason: tab.title);
    }
  });
}
