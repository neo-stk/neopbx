import 'dart:async';
import 'dart:typed_data';

import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx_car/neopbx_car.dart';
import 'package:neopbx_car/src/messages.g.dart';

import 'fixtures.dart';

class FakeHost extends CarHostApi {
  FakeHost() : super(binaryMessenger: null);

  final models = <WireCarModel>[];
  final donations = <List<WireVoiceContact>>[];
  WireDrivingState driving = WireDrivingState(
    connected: true,
    platform: WireCarPlatform.androidAuto,
    driving: false,
    phoneLocked: false,
    maxListItems: 12,
  );
  List<WireCallRequest> pendingCalls = [];
  List<WireCarActionRequest> pendingActions = [];

  @override
  Future<void> updateModel(WireCarModel model) async => models.add(model);

  @override
  Future<void> donateContacts(List<WireVoiceContact> contacts) async => donations.add(contacts);

  @override
  Future<WireCarCapabilities> getCapabilities() async => WireCarCapabilities(
    platform: WireCarPlatform.androidAuto,
    carUiEnabled: true,
    voiceCallingSupported: true,
    maxListItems: 12,
    maxTabs: 4,
  );

  @override
  Future<WireDrivingState> getDrivingState() async => driving;

  @override
  Future<List<WireCallRequest>> takePendingCallRequests() async {
    final out = pendingCalls;
    pendingCalls = [];
    return out;
  }

  @override
  Future<List<WireCarActionRequest>> takePendingActions() async {
    final out = pendingActions;
    pendingActions = [];
    return out;
  }
}

/// A host that, once [hold] was called, takes a model only after [release],
/// as a busy car does.
class _SlowHost extends FakeHost {
  Completer<void>? _gate;

  void hold() => _gate = Completer<void>();

  void release() => _gate?.complete();

  @override
  Future<void> updateModel(WireCarModel model) async {
    await _gate?.future;
    models.add(model);
  }
}

WireCarActionRequest tap(String id) => WireCarActionRequest(actionId: id, origin: WireCarOrigin.androidAuto);

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  late FakeHost host;
  late PlatformCarBridge bridge;

  setUp(() {
    host = FakeHost();
    bridge = PlatformCarBridge(
      hostApi: host,
      registerFlutterApi: false,
      coalesceWindow: const Duration(milliseconds: 200),
    );
  });

  tearDown(() => bridge.dispose());

  Future<void> settle() => Future<void>.delayed(Duration.zero);

  test('start pushes the model built from the state', () async {
    bridge.update(sampleState);
    await bridge.start();
    await bridge.flush();
    expect(host.models, hasLength(1));
    final wire = host.models.single;
    expect(wire.tabs.map((t) => t.title), ['Favourites', 'Recent', 'Voicemail', 'More']);
    expect(
      wire.screens.firstWhere((s) => s.id == 'favourites').sections.expand((s) => s.items).first.title,
      'Weekly team call',
    );
  });

  test("a colleague's picture goes to the car with their row (#1101)", () async {
    final picture = Uint8List.fromList([0x89, 0x50, 0x4E, 0x47]);
    bridge.update(
      withState(
        sampleState,
        favourites: [CarPerson(id: '201', name: 'Jonas Weber', number: '201', picture: picture)],
        meetings: const [],
      ),
    );
    await bridge.start();
    await bridge.flush();
    final row = host.models.single.screens
        .firstWhere((s) => s.id == 'favourites')
        .sections
        .expand((s) => s.items)
        .single;
    expect(row.picture, same(picture));
  });

  test('only actions the car was given come through, as commands', () async {
    bridge.update(sampleState);
    await bridge.start();
    await bridge.flush();
    final got = <CarCommand>[];
    bridge.commands.listen(got.add);
    bridge.handleAction(tap(const CallNumber('201', name: 'Jonas Weber').id));
    bridge.handleAction(tap(const CallNumber('0900 066 666').id));
    bridge.handleAction(tap('format|disk'));
    await settle();
    expect(got, [const CallNumber('201', name: 'Jonas Weber')]);
  });

  test('a locked car passes on no action and no voice call', () async {
    bridge.update(withState(sampleState, locked: true));
    await bridge.start();
    await bridge.flush();
    final actions = <CarCommand>[];
    final calls = <CarCallRequest>[];
    bridge.commands.listen(actions.add);
    bridge.callRequests.listen(calls.add);
    bridge.handleAction(tap(const CallNumber('201', name: 'Jonas Weber').id));
    bridge.handleCallRequest(
      WireCallRequest(personName: 'Jonas Weber', origin: WireCarOrigin.googleAssistant, trusted: true),
    );
    await settle();
    expect(actions, isEmpty);
    expect(calls, isEmpty);
    expect(host.models.single.blocked, isTrue);
    expect(host.models.single.screens.single.kind, WireCarScreenKind.message);
  });

  test('voice calls come through when signed in', () async {
    bridge.update(sampleState);
    await bridge.start();
    final calls = <CarCallRequest>[];
    bridge.callRequests.listen(calls.add);
    bridge.handleCallRequest(WireCallRequest(personName: 'Hannah Becker', origin: WireCarOrigin.siri, trusted: true));
    bridge.handleCallRequest(WireCallRequest(origin: WireCarOrigin.siri, trusted: true));
    await settle();
    expect(calls, [const CarCallRequest(personName: 'Hannah Becker', origin: CarOrigin.siri, trusted: true)]);
  });

  test('requests made before the app started are handled at start', () async {
    host.pendingCalls = [WireCallRequest(contactId: '201', origin: WireCarOrigin.googleAssistant, trusted: true)];
    final calls = <CarCallRequest>[];
    bridge.callRequests.listen(calls.add);
    bridge.update(sampleState);
    await bridge.start();
    await settle();
    expect(calls.single.contactId, '201');
  });

  test('a burst of changes is pushed once after the window (#740)', () async {
    bridge.update(sampleState);
    await bridge.start();
    await bridge.flush();
    expect(host.models, hasLength(1));
    for (var i = 0; i < 10; i++) {
      bridge.update(
        withState(
          sampleState,
          favourites: [CarPerson(id: '$i', name: 'P$i', number: '3$i')],
        ),
      );
    }
    await settle();
    expect(host.models, hasLength(1), reason: 'nothing more inside the window');
    await Future<void>.delayed(const Duration(milliseconds: 300));
    expect(host.models, hasLength(2));
    final fav = host.models.last.screens.firstWhere((s) => s.id == 'favourites');
    expect(fav.sections.last.items.single.title, 'P9');
  });

  test('locking is pushed at once, inside the window', () async {
    bridge.update(sampleState);
    await bridge.start();
    await bridge.flush();
    bridge.update(withState(sampleState, favourites: const [jonas]));
    await settle();
    expect(host.models, hasLength(1), reason: 'an ordinary change waits for the window');
    bridge.update(withState(sampleState, favourites: const [jonas], locked: true));
    await settle();
    await settle();
    expect(host.models, hasLength(2));
    expect(host.models.last.blocked, isTrue);
  });

  test('an incoming call is pushed at once, inside the window', () async {
    bridge.update(sampleState);
    await bridge.start();
    await bridge.flush();
    bridge.update(withState(sampleState, favourites: const [jonas]));
    await settle();
    bridge.update(
      withState(
        sampleState,
        favourites: const [jonas],
        call: const CarCall(name: 'Jonas Weber', number: '201', phase: CarCallPhase.incoming),
      ),
    );
    await settle();
    await settle();
    expect(host.models, hasLength(2));
    expect(host.models.last.screens.any((s) => s.id == 'incoming'), isTrue);
  });

  test('a tap that arrives while the locked model is on its way is refused', () async {
    final slow = _SlowHost();
    final b = PlatformCarBridge(hostApi: slow, registerFlutterApi: false);
    addTearDown(b.dispose);
    b.update(sampleState);
    await b.start();
    await b.flush();
    final got = <CarCommand>[];
    b.commands.listen(got.add);
    final call = const CallNumber('201', name: 'Jonas Weber').id;
    b.handleAction(tap(call));
    await settle();
    expect(got, hasLength(1), reason: 'the unlocked car may call');
    // The phone locks: the locked model is pushed, but the car has not taken
    // it yet and still shows the old rows.
    slow.hold();
    b.update(withState(sampleState, locked: true));
    await settle();
    b.handleAction(tap(call));
    await settle();
    expect(got, hasLength(1), reason: 'no call while the phone is locked');
    b.update(withState(sampleState, signedIn: false));
    await settle();
    b.handleAction(tap(call));
    await settle();
    expect(got, hasLength(1), reason: 'no call while signed out');
    slow.release();
  });

  test('a second incoming call in the window is pushed at once with its own name', () async {
    const first = CarCall(name: 'Jonas Weber', number: '201', phase: CarCallPhase.incoming);
    const second = CarCall(name: 'Hannah Becker', number: '202', phase: CarCallPhase.incoming);
    bridge.update(withState(sampleState, call: first));
    await bridge.start();
    await bridge.flush();
    bridge.update(withState(sampleState, call: second));
    await settle();
    await settle();
    expect(host.models, hasLength(2), reason: 'who calls must not wait for the window');
    final pane = host.models.last.screens.firstWhere((s) => s.id == 'incoming');
    expect(pane.message, contains('Hannah Becker'));
    expect(pane.message, isNot(contains('Jonas Weber')));
  });

  test('an answered call is pushed at once, inside the window', () async {
    const ringing = CarCall(name: 'Jonas Weber', number: '201', phase: CarCallPhase.incoming);
    const talking = CarCall(name: 'Jonas Weber', number: '201', phase: CarCallPhase.active);
    bridge.update(withState(sampleState, call: ringing));
    await bridge.start();
    await bridge.flush();
    bridge.update(withState(sampleState, call: talking));
    await settle();
    await settle();
    expect(host.models, hasLength(2), reason: 'the call screen must not wait for the window');
    expect(host.models.last.screens.any((s) => s.id == 'incoming'), isFalse);
    expect(host.models.last.screens.any((s) => s.id == 'call'), isTrue);
  });

  test('the same model is not pushed twice', () async {
    bridge.update(sampleState);
    await bridge.start();
    await bridge.flush();
    bridge.update(sampleState);
    await bridge.flush();
    expect(host.models, hasLength(1));
  });

  test('a smaller car list limit rebuilds the lists', () async {
    host.driving = WireDrivingState(
      connected: false,
      platform: WireCarPlatform.none,
      driving: false,
      phoneLocked: false,
      maxListItems: 12,
    );
    bridge.update(sampleState);
    await bridge.start();
    await bridge.flush();
    bridge.handleDrivingState(
      WireDrivingState(
        connected: true,
        platform: WireCarPlatform.androidAuto,
        driving: false,
        phoneLocked: false,
        maxListItems: 2,
      ),
    );
    await bridge.flush();
    final team = host.models.last.screens.firstWhere((s) => s.id == 'team');
    expect(team.sections.expand((s) => s.items), hasLength(2));
    expect(bridge.currentDrivingState.platform, CarPlatform.androidAuto);
  });

  test('contacts are donated, none while locked', () async {
    bridge.update(sampleState);
    await bridge.start();
    await bridge.flush();
    await bridge.donateContacts(const [
      CarVoiceContact(id: '201', name: 'Jonas Weber', number: '201', phoneSystemId: 's'),
    ]);
    expect(host.donations.last.single.name, 'Jonas Weber');
    bridge.update(withState(sampleState, locked: true));
    await bridge.flush();
    await bridge.donateContacts(const [
      CarVoiceContact(id: '201', name: 'Jonas Weber', number: '201', phoneSystemId: 's'),
    ]);
    expect(host.donations.last, isEmpty);
    // Unlocked: the people count at once, before the car has the new model.
    bridge.update(sampleState);
    await bridge.donateContacts(const [
      CarVoiceContact(id: '201', name: 'Jonas Weber', number: '201', phoneSystemId: 's'),
    ]);
    expect(host.donations.last.single.name, 'Jonas Weber');
  });

  test('a voice call taken at start while the app still loads waits and is placed once signed in (#981)', () async {
    host.pendingCalls = [
      WireCallRequest(personName: 'Hannah Becker', origin: WireCarOrigin.googleAssistant, trusted: true),
    ];
    final calls = <CarCallRequest>[];
    bridge.callRequests.listen(calls.add);
    bridge.update(const CarState(signedIn: false, loading: true));
    await bridge.start();
    await settle();
    expect(calls, isEmpty, reason: 'not known yet whether the app may call');
    expect(host.models.last.screens.single.title, 'NeoPBX');
    bridge.update(sampleState);
    await settle();
    expect(calls.single.personName, 'Hannah Becker');
    expect(calls.single.trusted, isTrue);
  });

  test('a waiting voice call is dropped when the app turns out signed out or locked', () async {
    final calls = <CarCallRequest>[];
    bridge.callRequests.listen(calls.add);
    bridge.update(const CarState(signedIn: false, loading: true));
    await bridge.start();
    bridge.handleCallRequest(WireCallRequest(personName: 'Hannah', origin: WireCarOrigin.siri, trusted: true));
    bridge.update(withState(sampleState, locked: true));
    await settle();
    expect(calls, isEmpty);
    bridge.update(sampleState);
    await settle();
    expect(calls, isEmpty, reason: 'the request was answered by the lock, not kept');
  });

  test('a waiting voice call is given up after the wait', () async {
    bridge = PlatformCarBridge(hostApi: host, registerFlutterApi: false, callWait: const Duration(milliseconds: 50));
    final calls = <CarCallRequest>[];
    bridge.callRequests.listen(calls.add);
    bridge.update(const CarState(signedIn: false, loading: true));
    await bridge.start();
    bridge.handleCallRequest(WireCallRequest(personName: 'Hannah', origin: WireCarOrigin.siri, trusted: true));
    await Future<void>.delayed(const Duration(milliseconds: 100));
    bridge.update(sampleState);
    await settle();
    expect(calls, isEmpty);
  });

  test('a disposed bridge refuses to start', () async {
    await bridge.dispose();
    expect(() => bridge.start(), throwsStateError);
    unawaited(Future<void>.value());
  });
}
