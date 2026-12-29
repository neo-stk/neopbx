import 'dart:async';
import 'dart:typed_data';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_riverpod/misc.dart' show Override;
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:neopbx/app/providers.dart';
import 'package:neopbx/app/router.dart';
import 'package:neopbx/core/api/generated/neopbx_api.g.dart' as api;
import 'package:neopbx/core/api/server_address.dart';
import 'package:neopbx/core/phone_systems/phone_system.dart';
import 'package:neopbx/features/calls/call_providers.dart';
import 'package:neopbx/features/calls/call_state.dart';
import 'package:neopbx/features/car/car_wiring.dart';
import 'package:neopbx/features/dialpad/dial_controller.dart';
import 'package:neopbx/features/recent/recent_providers.dart';
import 'package:neopbx/features/recent/recent_repository.dart';
import 'package:neopbx/features/settings/app_lock_guard.dart';
import 'package:neopbx/features/status/status_repository.dart';
import 'package:neopbx/features/team/pictures.dart';
import 'package:neopbx/features/team/team_providers.dart';
import 'package:neopbx/features/team/team_repository.dart';
import 'package:neopbx/features/voicemail/voicemail_player.dart';
import 'package:neopbx/features/voicemail/voicemail_providers.dart';
import 'package:neopbx/features/voicemail/voicemail_repository.dart';
import 'package:neopbx/l10n/l10n.dart';
import 'package:neopbx_car/neopbx_car.dart';

import '../../support/harness.dart';

class _Calls implements CallStarter {
  final dialled = <String>[];

  @override
  Future<void> call(String target) async => dialled.add(target);
}

class _Actions implements CallActions {
  final done = <String>[];

  @override
  void noSuchMethod(Invocation invocation) => done.add(
    '${invocation.memberName.toString().split('"')[1]}${invocation.positionalArguments.isEmpty ? '' : invocation.positionalArguments}',
  );
}

class _Source implements CallStateSource {
  final _changes = StreamController<CallViewState?>.broadcast();
  final actionsDone = _Actions();

  @override
  CallViewState? current;

  void emit(CallViewState? s) {
    current = s;
    _changes.add(s);
  }

  @override
  Stream<CallViewState?> get changes => _changes.stream;

  @override
  CallActions get actions => actionsDone;

  @override
  bool get microphoneAllowed => true;
}

const _connected = CarDrivingState(
  connected: true,
  platform: CarPlatform.androidAuto,
  driving: false,
  phoneLocked: false,
  maxListItems: 12,
);

void main() {
  late FakeCarBridge car;
  late _Calls calls;
  late _Source source;
  late FakeStatusRepository status;

  Future<ProviderContainer> start(
    WidgetTester tester, {
    Locale? locale,
    List<PhoneSystem>? systems,
    List<Override> more = const [],
  }) async {
    car = FakeCarBridge();
    calls = _Calls();
    source = _Source();
    status = FakeStatusRepository();
    addTearDown(status.dispose);
    final container = await pumpApp(
      tester,
      locale: locale,
      systems: systems,
      statusRepository: status,
      overrides: [
        carBridgeProvider.overrideWithValue(car),
        callStarterProvider.overrideWithValue(calls),
        callStateSourceProvider.overrideWithValue(source),
        teamRepositoryProvider.overrideWithValue(FakeTeamRepository.sample()),
        recentRepositoryProvider.overrideWithValue(FakeRecentRepository.sample()),
        voicemailRepositoryProvider.overrideWith((ref) {
          final repo = FakeVoicemailRepository.fernhill();
          ref.onDispose(() => unawaited(repo.dispose()));
          return repo;
        }),
        ...more,
      ],
    );
    container.listen(carServiceProvider, (_, _) {});
    await tester.pumpAndSettle();
    return container;
  }

  Future<void> connect(WidgetTester tester) async {
    car.simulateDrivingState(_connected);
    for (var i = 0; i < 5; i++) {
      await tester.pumpAndSettle();
    }
  }

  testWidgets('without a car only what decides the car is read; with one the lists come', (tester) async {
    await start(tester);
    expect(car.started, isTrue);
    expect(car.latest!.signedIn, isTrue);
    expect(car.latest!.favourites, isEmpty);
    expect(car.latest!.systems.single.name, 'Fernhill IT');

    await connect(tester);
    final s = car.latest!;
    expect(s.team, isNotEmpty);
    expect(s.recent, isNotEmpty);
    expect(s.voicemails, isNotEmpty);
    expect(s.status, isNotNull);
    expect(car.model!.tabs.map((t) => t.title), ['Favourites', 'Recent', 'Voicemail', 'More']);
    expect(car.donations.last.map((c) => c.name), contains('Jonas Weber'));
  });

  testWidgets('a sign-out empties what the voice assistant knows, also of an earlier run', (tester) async {
    final container = await start(tester);
    expect(car.donations, isEmpty, reason: 'without a car nobody was told');
    await container.read(phoneSystemsProvider.notifier).markSignedOut('fernhill');
    await tester.pumpAndSettle();
    expect(car.donations.last, isEmpty);
    expect(car.donations, hasLength(1));
  });

  testWidgets('a start without a sign-in empties what the voice assistant knows', (tester) async {
    await start(tester, systems: [fernhill(signedIn: false)]);
    expect(car.donations.single, isEmpty);
  });

  testWidgets('the sign-out of one of two phone systems empties what the voice assistant knows', (tester) async {
    final north = PhoneSystem(
      id: 'north',
      address: ServerAddress.parse('north.fernhill.example').$1!,
      name: 'North branch',
      version: '1.0.0',
      username: 'clara',
      displayName: 'Clara Fernhill',
      extension: '400',
      signedIn: true,
      installKeyId: 'key-north',
    );
    final container = await start(tester, systems: [fernhill(), north]);
    await connect(tester);
    expect(car.donations.last, isNotEmpty);
    car.simulateDrivingState(CarDrivingState.disconnected);
    await tester.pumpAndSettle();
    await container.read(phoneSystemsProvider.notifier).setActive('north');
    await tester.pumpAndSettle();
    await container.read(phoneSystemsProvider.notifier).markSignedOut('fernhill');
    await tester.pumpAndSettle();
    expect(car.latest!.signedIn, isTrue);
    expect(car.donations.last, isEmpty);
  });

  testWidgets("colleagues' pictures show on the car's rows (#1101)", (tester) async {
    final asked = <String>[];
    await start(
      tester,
      more: [
        pictureDirectoryProvider.overrideWith(
          (ref) async => const PictureDirectory(
            systemId: 'fernhill',
            versions: {'a201': 'v1', 'a202': 'v1', 'a300': 'v1'},
            byNumber: {'201': 'a201', '202': 'a202', '300': 'a300'},
          ),
        ),
        pictureBytesProvider.overrideWith((ref, r) async {
          asked.add(r.accountId);
          return Uint8List.fromList([0x89, 0x50, 0x4E, 0x47]);
        }),
      ],
    );
    await connect(tester);
    final recent = car.model!.screen(CarScreenIds.recent)!.items;
    expect(recent.firstWhere((i) => i.title == 'Lea Brandt').picture, isNotNull);
    expect(recent.firstWhere((i) => i.title == 'Nordlicht Bäckerei').picture, isNull);
    final team = car.model!.screen(CarScreenIds.team)!.items;
    expect(team.firstWhere((i) => i.title == 'Lea Brandt').picture, isNotNull);
    final favourites = car.model!.screen(CarScreenIds.favourites)!.items;
    expect(favourites.firstWhere((i) => i.title == 'Jonas Weber').picture, isNotNull);
    // Only what the car shows first loads: Mira is in no favourite and no recent call.
    expect(team.firstWhere((i) => i.title == 'Mira Novak').picture, isNull);
    expect(asked, isNot(contains('a300')));
  });

  testWidgets('a person tapped on the car is called through the app', (tester) async {
    await start(tester);
    await connect(tester);
    final row = car.model!.screen(CarScreenIds.team)!.items.firstWhere((i) => i.title == 'Mira Novak');
    expect(car.tap(CarScreenIds.team, row.id), isTrue);
    await tester.pumpAndSettle();
    expect(calls.dialled, ['300']);
  });

  testWidgets('a missed call is called back from the car', (tester) async {
    final container = await start(tester);
    await connect(tester);
    final missed = car.model!.screen(CarScreenIds.recent)!.sections.first;
    expect(missed.title, 'Missed');
    car.tap(CarScreenIds.recent, missed.items.first.id);
    await tester.pumpAndSettle();
    final recent = container.read(recentListProvider).value!.items;
    expect(calls.dialled.single, recent.firstWhere((c) => c.id == missed.items.first.id.substring(2)).callbackNumber);
  });

  testWidgets('an incoming call is answered and the call controlled from the car', (tester) async {
    await start(tester);
    await connect(tester);
    source.emit(
      const CallViewState(
        party: CallParty(name: 'Jonas Weber', number: '201'),
        phase: CallPhase.incoming,
        line: 'Support',
      ),
    );
    await tester.pump(const Duration(milliseconds: 300));
    final pane = car.model!.screen(CarScreenIds.incoming)!;
    expect(pane.message, 'Jonas Weber, Called Support');
    expect(car.tap(CarScreenIds.incoming, 'call.answer'), isTrue);
    await tester.pump(const Duration(milliseconds: 300));
    expect(source.actionsDone.done, ['answer']);

    source.emit(
      const CallViewState(
        party: CallParty(name: 'Jonas Weber', number: '201'),
        phase: CallPhase.active,
      ),
    );
    await tester.pump(const Duration(milliseconds: 300));
    car.tap(CarScreenIds.call, 'mute');
    car.tap(CarScreenIds.call, 'hold');
    final target = car.model!.screen(CarScreenIds.transfer)!.items.first;
    car.tap(CarScreenIds.transfer, target.id);
    car.tap(CarScreenIds.call, 'hangup');
    await tester.pump(const Duration(milliseconds: 300));
    expect(source.actionsDone.done, [
      'answer',
      'setMuted[true]',
      'setHeld[true]',
      'transfer[${target.id.substring(2)}]',
      'hangUp',
    ]);
  });

  testWidgets('a voicemail is played over the car, marked and deleted', (tester) async {
    final container = await start(tester);
    await connect(tester);
    final row = car.model!.screen(CarScreenIds.voicemail)!.items.first;
    final id = row.id.substring(2);
    car.tap(row.screenId!, 'play');
    // The audio session (none in tests) is given a second before playback.
    await tester.pump(const Duration(seconds: 2));
    for (var i = 0; i < 5; i++) {
      await tester.pumpAndSettle();
    }
    final playback = container.read(voicemailPlayerProvider).current;
    expect(playback.sourceKey, 'msg:$id');
    expect(playback.status, VoicemailPlaybackStatus.playing);
    expect(playback.activeRoute.kind.name, 'earpiece', reason: 'the car leaves the call route alone (#967)');
    expect(car.latest!.playingVoicemailId, id);
    expect(car.model!.screen(CarScreenIds.message(id))!.item('play')!.title, 'Stop');

    car.tap(CarScreenIds.message(id), 'delete');
    for (var i = 0; i < 5; i++) {
      await tester.pumpAndSettle();
    }
    expect(container.read(voicemailControllerProvider).value!.messages.map((m) => m.id), isNot(contains(id)));
    expect(car.model!.screen(CarScreenIds.message(id)), isNull);
  });

  testWidgets('the status is set from the car', (tester) async {
    await start(tester);
    await connect(tester);
    expect(car.tap(CarScreenIds.status, 's:dnd'), isTrue);
    for (var i = 0; i < 3; i++) {
      await tester.pumpAndSettle();
    }
    expect(car.latest!.status!.currentId, 'dnd');
  });

  testWidgets('queues are logged into and out of from the car', (tester) async {
    final container = await start(tester);
    await connect(tester);
    final queue = car.latest!.queues.first;
    car.tap(CarScreenIds.queues, 'q:${queue.id}');
    for (var i = 0; i < 3; i++) {
      await tester.pumpAndSettle();
    }
    final now = container.read(teamProvider).value!.snapshot.queues.queues.firstWhere((q) => q.queueId == queue.id);
    expect(now.loggedIn, !queue.loggedIn);
  });

  testWidgets('the app lock leaves one sentence and no data on the car', (tester) async {
    final container = await start(tester);
    await connect(tester);
    container.read(appLockGuardProvider).setLockState(locked: true, covered: true);
    await tester.pumpAndSettle();
    expect(car.latest!.locked, isTrue);
    expect(car.latest!.favourites, isEmpty);
    expect(car.model!.blocked, isTrue);
    expect(car.model!.root.message, 'Unlock NeoPBX when you are parked.');
    car.send(const CallNumber('201'));
    car.simulateCallRequest(const CarCallRequest(personName: 'Jonas Weber', origin: CarOrigin.googleAssistant));
    await tester.pumpAndSettle();
    expect(calls.dialled, ['201'], reason: 'the bridge drops taps while locked; a command sent anyway still dials');
  });

  testWidgets('"Call Jonas with NeoPBX" calls the one Jonas', (tester) async {
    await start(tester);
    await connect(tester);
    car.simulateCallRequest(
      const CarCallRequest(personName: 'jonas', origin: CarOrigin.googleAssistant, trusted: true),
    );
    await tester.pumpAndSettle();
    expect(calls.dialled, ['201']);
  });

  testWidgets('a voice call without a car finds the person in the team', (tester) async {
    await start(tester);
    car.simulateCallRequest(const CarCallRequest(personName: 'Mira Novak', origin: CarOrigin.siri, trusted: true));
    await tester.pumpAndSettle();
    expect(calls.dialled, ['300']);
  });

  testWidgets('a call link another app sent opens the dial pad on the number and calls nobody (#980)', (tester) async {
    final container = await start(tester);
    await connect(tester);
    car.simulateCallRequest(const CarCallRequest(personName: 'Jonas Weber', origin: CarOrigin.googleAssistant));
    await tester.pumpAndSettle();
    expect(calls.dialled, isEmpty);
    expect(container.read(dialProvider).typed, '201');
    expect(container.read(routerProvider).routerDelegate.currentConfiguration.uri.path, '/dial');
  });

  testWidgets('the car speaks the language the app speaks', (tester) async {
    await start(tester, locale: const Locale('de'));
    await connect(tester);
    expect(car.latest!.languageCode, 'de');
    expect(car.strings('de')[CarText.signedOutText], 'Melde dich bei NeoPBX an, wenn du parkst.');
  });

  testWidgets('a phone in a language the app does not have shows the lists, with English status names', (tester) async {
    await start(tester, more: [carLanguageProvider.overrideWithValue('el')]);
    await connect(tester);
    expect(car.latest!.team, isNotEmpty);
    expect(car.latest!.status!.options.map((o) => o.name), contains('Available'));
  });

  testWidgets('Traditional Chinese names the status in its own script', (tester) async {
    await start(tester, more: [carLanguageProvider.overrideWithValue('zh_TW')]);
    await connect(tester);
    final own = lookupAppLocalizations(const Locale('zh', 'TW')).statusAway;
    expect(own, isNot(lookupAppLocalizations(const Locale('zh')).statusAway));
    expect(car.latest!.status!.options.map((o) => o.name), contains(own));
  });

  test('every language of the app has every car text, and they are its own', () {
    for (final code in [
      'ar',
      'cs',
      'da',
      'de',
      'es',
      'fi',
      'fr',
      'hi',
      'hu',
      'id',
      'it',
      'ja',
      'ko',
      'nb',
      'nl',
      'pl',
      'pt',
      'ro',
      'sv',
      'th',
      'tr',
      'uk',
      'vi',
      'zh',
      'zh_TW',
    ]) {
      final s = carStringsFor(code);
      expect(s[CarText.lockedText], isNot(CarText.lockedText.english), reason: code);
      expect(s[CarText.favourites], isNot('Favourites'), reason: code);
      expect(s.format(CarText.waiting, {'count': 3}), contains('3'), reason: code);
    }
    expect(carStringsFor('zh_TW')[CarText.favourites], '我的最愛');
    expect(carStringsFor('xx')[CarText.favourites], 'Favourites');
  });

  group('rooms and channels the car offers', () {
    api.ConferenceRoom room({bool participantPin = false, bool moderatorPin = false, bool locked = false}) =>
        api.ConferenceRoom.fromJson({
          'id': '7',
          'department_id': '1',
          'number': '850',
          'name': 'Weekly team call',
          'has_participant_pin': participantPin,
          'has_moderator_pin': moderatorPin,
          'max_participants': 0,
          'wait_for_moderator': false,
          'end_with_moderator': false,
          'mute_on_join': false,
          'announce': 'none',
          'music_when_alone': false,
          'dtmf_passthrough': false,
          'moderator_extension_ids': ['11'],
          'call_list': <Object>[],
          'call_out_extension_id': '',
          'call_out_problem': '',
          'participants': 2,
          'locked': locked,
          'created_at': '2026-12-01T08:00:00.000Z',
          'updated_at': '2026-12-01T08:00:00.000Z',
        });

    api.MyConferenceRoom mine({bool locked = false}) => api.MyConferenceRoom.fromJson({
      'id': '7',
      'number': '850',
      'name': 'Weekly team call',
      'opens_at': null,
      'closes_at': null,
      'participants': 2,
      'locked': locked,
    });

    test('a room is offered only when the call asks no PIN', () {
      bool canJoin(api.ConferenceRoom r) => carRooms(const [], [r]).single.canJoin;
      expect(canJoin(room()), isTrue);
      expect(canJoin(room(participantPin: true)), isFalse);
      // A room with only a moderator's PIN asks every other caller too.
      expect(canJoin(room(moderatorPin: true)), isFalse);
      expect(canJoin(room(locked: true)), isFalse);
    });

    test('a person who lists no rooms is offered those they moderate, without a PIN (#940)', () {
      final own = carRooms([mine()], const []).single;
      expect((own.id, own.number, own.people, own.canJoin), ('7', '850', 2, true));
      expect(carRooms([mine(locked: true)], const []).single.canJoin, isFalse);
      // Listed as well: once, joined as its moderator.
      expect(carRooms([mine()], [room(participantPin: true)]).single.canJoin, isTrue);
    });

    test('a Discord channel with a PIN is offered: the app calls from inside', () {
      final channel = api.DiscordChannel.fromJson({
        'id': '3',
        'department_id': '1',
        'bot_id': '1',
        'guild_id': '1',
        'guild_name': 'Fernhill IT',
        'channel_id': '1',
        'channel_name': 'support',
        'number': '870',
        'name': 'Support voice',
        'inside_everyone': true,
        'inside_department_ids': <String>[],
        'outside_anyone': false,
        'outside_people': false,
        'callers': <String>[],
        'has_pin': true,
        'show_caller_name': true,
        'max_minutes': 0,
        'created_at': '2026-12-01T08:00:00.000Z',
        'updated_at': '2026-12-01T08:00:00.000Z',
        'calls': 1,
        'connected': true,
      });
      final car = carChannelOf(channel);
      expect(car.canJoin, isTrue);
      expect(car.number, '870');
    });
  });
}
