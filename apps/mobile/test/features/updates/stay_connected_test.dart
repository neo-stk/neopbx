import 'dart:async';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/app/providers.dart';
import 'package:neopbx/core/api/server_address.dart';
import 'package:neopbx/core/phone_systems/phone_system.dart';
import 'package:neopbx/core/storage/stores.dart';
import 'package:neopbx/features/calls/call_providers.dart';
import 'package:neopbx/features/calls/call_service.dart';
import 'package:neopbx/features/car/car_wiring.dart' show carConnectedProvider;
import 'package:neopbx/features/push/push_providers.dart';
import 'package:neopbx/features/push/push_service.dart';
import 'package:neopbx/features/updates/app_updates.dart';
import 'package:neopbx/features/updates/stay_connected.dart';

class _Keeper implements ConnectionKeeper {
  final said = <String>[];
  Future<void> Function()? check;

  @override
  set onCheck(Future<void> Function()? call) => check = call;

  @override
  Future<bool> start({
    required String channel,
    required String title,
    required String text,
    required String offline,
    required String offlineText,
  }) async {
    said.add(text.isEmpty ? title : '$title / $text');
    return true;
  }

  @override
  Future<void> stop() async => said.add('stop');

  @override
  Future<bool> askBattery() async => true;

  DateTime? missed;
  @override
  Future<DateTime?> missedSince() async {
    // A service that runs already was not stopped
    return said.isEmpty ? missed : null;
  }
}

class _Calls extends Fake implements MobileCallService {
  @override
  Set<String> keptWithoutPush = {};
  @override
  bool shownInCar = false;

  final registrations = StreamController<void>.broadcast(sync: true);
  @override
  Set<String> registeredSystems = {};
  @override
  Stream<void> get registrationChanges => registrations.stream;
  var checks = 0;
  @override
  Future<void> confirmConnections({Duration limit = Duration.zero}) async => checks++;

  void registered(Set<String> now) {
    registeredSystems = now;
    registrations.add(null);
  }
}

// ignore_for_file: close_sinks
class _Push extends Fake implements PushService {
  final changes = StreamController<void>.broadcast(sync: true);
  Set<String> reached = {};
  @override
  Stream<void> get reachChanges => changes.stream;
  @override
  bool isRegistered(String systemId) => reached.contains(systemId);
}

class _Systems extends PhoneSystemsController {
  _Systems(this.first);

  final PhoneSystems first;

  @override
  Future<PhoneSystems> build() async => first;

  void put(List<PhoneSystem> systems) => state = AsyncData(PhoneSystems(systems, 'a'));
}

PhoneSystem _system(String id, {bool signedIn = true}) => PhoneSystem(
  id: id,
  address: ServerAddress.parse('$id.fernhill.example').$1!,
  name: 'Fernhill $id',
  signedIn: signedIn,
);

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  late _Keeper keeper;
  late _Calls calls;
  late _Push push;
  late _Systems systems;
  late MemoryPreferencesStore preferences;
  setUp(() {
    keeper = _Keeper();
    calls = _Calls();
    push = _Push();
    preferences = MemoryPreferencesStore();
    systems = _Systems(PhoneSystems([_system('a'), _system('b')], 'a'));
  });

  Future<ProviderContainer> start(WidgetTester tester, {bool direct = true}) async {
    final c = ProviderContainer(
      overrides: [
        directBuildProvider.overrideWithValue(direct),
        preferencesProvider.overrideWithValue(preferences),
        connectionKeeperProvider.overrideWithValue(keeper),
        mobileCallServiceProvider.overrideWithValue(calls),
        pushServiceProvider.overrideWithValue(push),
        phoneSystemsProvider.overrideWith(() => systems),
      ],
    );
    addTearDown(c.dispose);
    c.listen(phoneSystemsProvider, (_, _) {});
    c.listen(stayConnectedProvider, (_, _) {});
    await tester.pump();
    await tester.pump();
    return c;
  }

  testWidgets('a build for a store starts no service', (tester) async {
    final c = await start(tester, direct: false);
    expect(c.read(stayConnectedProvider).value, isNull);
    expect(keeper.said, isEmpty);
  });

  testWidgets('it runs while someone is signed in, and says which phone system is away', (tester) async {
    await start(tester);
    expect(keeper.said, ['Connecting']);
    calls.registered({'a', 'b'});
    expect(keeper.said.last, 'Ready for calls');
    // A change of the network: back within seconds, not a word
    calls.registered({'b'});
    await tester.pump(const Duration(seconds: 5));
    calls.registered({'a', 'b'});
    await tester.pump(const Duration(seconds: 30));
    expect(keeper.said.length, 2);
    calls.registered({'b'});
    await tester.pump(const Duration(seconds: 21));
    expect(keeper.said.last, 'Ready for calls / Not connected to Fernhill a');
    calls.registered({});
    await tester.pump(const Duration(seconds: 21));
    expect(keeper.said.last, 'Calls do not ring now / Not connected to Fernhill a, Fernhill b');
    // The alarm's look goes to the call service
    await keeper.check!();
    expect(calls.checks, 1);
    systems.put([_system('a', signedIn: false), _system('b', signedIn: false)]);
    await tester.pump();
    expect(keeper.said.last, 'stop');
  });

  testWidgets('opened after it was stopped, it says since when nothing rang', (tester) async {
    keeper.missed = DateTime(2026, 12, 27, 14, 5);
    final c = await start(tester);
    expect(c.read(missedSinceProvider), DateTime(2026, 12, 27, 14, 5));
    c.dispose();
    // Not to somebody who switched it off
    keeper.said.clear();
    await preferences.setString('stay_connected', 'false');
    systems = _Systems(systems.first);
    expect((await start(tester)).read(missedSinceProvider), isNull);
  });

  testWidgets('push that works ends it, and push that fails brings it back', (tester) async {
    await start(tester);
    calls.registered({'a', 'b'});
    push
      ..reached = {'a', 'b'}
      ..changes.add(null);
    expect(keeper.said.last, 'stop');
    expect(calls.keptWithoutPush, isEmpty);
    push
      ..reached = {'a'}
      ..changes.add(null);
    expect(keeper.said.last, 'Ready for calls');
    expect(calls.keptWithoutPush, {'b'});
  });

  testWidgets('a car that shows the app keeps it from resting (#3425)', (tester) async {
    final c = await start(tester);
    expect(calls.shownInCar, isFalse);
    c.read(carConnectedProvider.notifier).set(true);
    await tester.pump();
    expect(calls.shownInCar, isTrue);
    c.read(carConnectedProvider.notifier).set(false);
    await tester.pump();
    expect(calls.shownInCar, isFalse);
  });

  testWidgets('the switch ends it, also at the next start', (tester) async {
    final c = await start(tester);
    calls.registered({'a', 'b'});
    await c.read(stayConnectedProvider.notifier).set(false);
    expect(keeper.said.last, 'stop');
    c.dispose();
    keeper.said.clear();
    systems = _Systems(systems.first);
    await start(tester);
    expect(keeper.said.toSet(), {'stop'});
  });
}
