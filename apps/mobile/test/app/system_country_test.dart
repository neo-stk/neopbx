import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/app/providers.dart';
import 'package:neopbx/core/api/generated/neopbx_api.g.dart';
import 'package:neopbx/core/phone_systems/connection.dart';

class _Api implements NeoPbxApi {
  int asked = 0;

  @override
  Future<EmergencyNumbers> getEmergencyNumbers() async {
    if (++asked < 3) throw StateError('no answer');
    return const EmergencyNumbers(country: 'AT', numbers: ['112'], forms: {});
  }

  @override
  dynamic noSuchMethod(Invocation invocation) => super.noSuchMethod(invocation);
}

class _Connection implements ServerConnection {
  @override
  final _Api api = _Api();

  @override
  dynamic noSuchMethod(Invocation invocation) => super.noSuchMethod(invocation);
}

void main() {
  testWidgets('a country that could not be read is asked for again until it is known', (tester) async {
    final connection = _Connection();
    final container = ProviderContainer(
      overrides: [
        activeConnectionProvider.overrideWith((ref) async => connection),
        liveEventMessagesProvider.overrideWith((ref) => const Stream.empty()),
      ],
    );
    addTearDown(container.dispose);
    container.listen(systemCountryProvider, (_, _) {});
    await tester.pump();
    expect(container.read(systemCountryProvider).value, isNull);
    await tester.pump(countryReadAgain);
    await tester.pump();
    expect(container.read(systemCountryProvider).value, isNull);
    await tester.pump(countryReadAgain);
    await tester.pump();
    expect(container.read(systemCountryProvider).value, 'AT');
    await tester.pump(countryReadAgain * 2);
    expect(connection.api.asked, 3);
  });
}
