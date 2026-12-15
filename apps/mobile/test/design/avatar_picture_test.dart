import 'dart:convert';
import 'dart:typed_data';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_riverpod/misc.dart' show Override;
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:neopbx/design/design.dart';
import 'package:neopbx/features/team/pictures.dart';

/// A plain colour field of one pixel: no real person's face.
Uint8List field() =>
    base64Decode('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg==');

Widget host(Widget child, {List<Override> overrides = const []}) => ProviderScope(
  overrides: overrides,
  child: MaterialApp(
    theme: neoTheme(neoLight),
    home: Scaffold(body: Center(child: child)),
  ),
);

void main() {
  testWidgets('without a picture the avatar shows the initials and no image', (tester) async {
    await tester.pumpWidget(host(const Avatar(name: 'Lea Brandt')));
    expect(find.text('LB'), findsOneWidget);
    expect(find.byType(Image), findsNothing);
  });

  testWidgets('a picture is drawn over the initials once it is decoded', (tester) async {
    await tester.runAsync(() async {
      await tester.pumpWidget(host(Avatar(name: 'Lea Brandt', picture: field())));
      // The initials stay under it, so nothing flashes while it decodes
      expect(find.text('LB'), findsOneWidget);
      expect(find.byType(Image), findsOneWidget);
      final picture = find.byType(Image);
      await precacheImage(
        tester.widget<Image>(picture).image,
        tester.element(picture),
      ).timeout(const Duration(seconds: 5));
    });
    await tester.pump();
    // Decoded and drawn: the frame builder hands over the picture
    expect(tester.widget<RawImage>(find.byType(RawImage)).image, isNotNull);
    expect(find.descendant(of: find.byType(ClipOval), matching: find.byType(Image)), findsOneWidget);
  });

  testWidgets('a picture that does not decode leaves the initials', (tester) async {
    await tester.runAsync(() async {
      await tester.pumpWidget(host(Avatar(name: 'Lea Brandt', picture: Uint8List.fromList([1, 2, 3, 4]))));
      final picture = find.byType(Image);
      Object? failure;
      await precacheImage(
        tester.widget<Image>(picture).image,
        tester.element(picture),
        onError: (error, stack) => failure = error,
      ).timeout(const Duration(seconds: 5));
      expect(failure, isNotNull);
    });
    await tester.pump();
    expect(find.text('LB'), findsOneWidget);
    expect(find.byType(RawImage), findsNothing);
  });

  group('PersonAvatar', () {
    final bytes = field();
    const dir = PictureDirectory(systemId: 's1', versions: {'9': 'v2'}, byNumber: {'202': '9'});
    List<Override> overrides() => [
      pictureDirectoryProvider.overrideWith((ref) async => dir),
      pictureBytesProvider.overrideWith((ref, r) async => r.accountId == '9' && r.version == 'v2' ? bytes : null),
    ];

    testWidgets('finds a colleague by extension number', (tester) async {
      await tester.pumpWidget(
        host(
          const PersonAvatar(name: 'Ben Schulz', number: '202'),
          overrides: overrides(),
        ),
      );
      await tester.pump();
      await tester.pump();
      expect(tester.widget<Avatar>(find.byType(Avatar)).picture, bytes);
    });

    testWidgets('a number the list does not know draws the initials', (tester) async {
      await tester.pumpWidget(
        host(
          const PersonAvatar(name: 'Ben Schulz', number: '299'),
          overrides: overrides(),
        ),
      );
      await tester.pump();
      await tester.pump();
      expect(tester.widget<Avatar>(find.byType(Avatar)).picture, isNull);
      expect(find.text('BS'), findsOneWidget);
    });

    testWidgets('on a call screen it draws nothing without a picture', (tester) async {
      await tester.pumpWidget(
        host(
          const PersonAvatar(
            name: '+49 30 23125 417',
            number: '+493023125417',
            size: AvatarSize.call,
            pictureOnly: true,
          ),
          overrides: overrides(),
        ),
      );
      await tester.pump();
      await tester.pump();
      expect(find.byType(Avatar), findsNothing);
    });

    test('the list finds by account id before the number', () {
      expect(dir.find(accountId: '9')?.version, 'v2');
      expect(dir.find(number: '202')?.accountId, '9');
      expect(dir.find(number: '203'), isNull);
      expect(dir.find(accountId: '10'), isNull);
    });
  });
}
