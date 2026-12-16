import 'dart:typed_data';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/features/team/pictures.dart';

final _lookup = FutureProvider.autoDispose.family<Uint8List?, (String, String)>(
  (ref, k) => callerPicture(ref, k.$1, k.$2),
);

void main() {
  // The call notification shows the 96 px picture of the colleague behind
  // the calling extension (#1101).
  test("a caller's picture is found by extension number on the active system", () async {
    final small = Uint8List.fromList([1, 2, 3]);
    final asked = <PictureRef>[];
    final container = ProviderContainer(
      overrides: [
        pictureDirectoryProvider.overrideWith(
          (ref) async => const PictureDirectory(systemId: 's1', versions: {'9': 'v2'}, byNumber: {'201': '9'}),
        ),
        pictureBytesProvider.overrideWith((ref, r) async {
          asked.add(r);
          return r.small ? small : Uint8List(4);
        }),
      ],
    );
    addTearDown(container.dispose);

    expect(await container.read(_lookup(('s1', '201')).future), same(small));
    expect(asked, [const PictureRef(systemId: 's1', accountId: '9', version: 'v2')]);
    expect(await container.read(_lookup(('s1', '202')).future), isNull, reason: 'no picture for that number');
    expect(await container.read(_lookup(('s2', '201')).future), isNull, reason: "another system's 201 is someone else");
  });
}
