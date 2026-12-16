import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/app/providers.dart';
import 'package:neopbx/features/team/pictures.dart';

void main() {
  // A picture nothing shows any more leaves memory a short while later
  // (#1149): the bytes of every picture stayed for the life of the app.
  testWidgets('a picture nothing shows is freed after the linger', (tester) async {
    final container = ProviderContainer(overrides: [connectionProvider.overrideWith((ref, id) async => null)]);
    addTearDown(container.dispose);
    const picture = PictureRef(systemId: 's1', accountId: '9', version: 'v2');

    final shown = container.listen(pictureBytesProvider(picture), (_, _) {});
    await tester.pump();
    expect(container.read(pictureBytesProvider(picture).exists), isTrue);

    shown.close();
    await tester.pump(pictureLinger - const Duration(seconds: 1));
    expect(container.read(pictureBytesProvider(picture).exists), isTrue, reason: 'kept while a list scrolls back');

    // Shown again within the linger: kept, and the time starts anew.
    final again = container.listen(pictureBytesProvider(picture), (_, _) {});
    await tester.pump(const Duration(seconds: 5));
    again.close();
    await tester.pump(pictureLinger - const Duration(seconds: 1));
    expect(container.read(pictureBytesProvider(picture).exists), isTrue);

    await tester.pump(const Duration(seconds: 2));
    expect(container.read(pictureBytesProvider(picture).exists), isFalse);
  });
}
