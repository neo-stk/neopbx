import 'dart:async';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/app/providers.dart';
import 'package:neopbx/core/events/live_events.dart';
import 'package:neopbx/features/team/pictures.dart';

void main() {
  // A colleague's new picture shows at once, not after the next minute's
  // read of the list (#1102).
  test('the list of pictures is read again when the server says a picture changed', () async {
    final events = StreamController<LiveMessage>();
    addTearDown(events.close);
    final container = ProviderContainer(overrides: [liveEventMessagesProvider.overrideWith((ref) => events.stream)]);
    addTearDown(container.dispose);
    container.listen(pictureDirectoryProvider, (_, _) {});
    final first = container.read(pictureDirectoryProvider.future);
    await first;

    events.add(const LiveMessage('extension.presence', null, {}));
    await pumpEventQueue();
    expect(container.read(pictureDirectoryProvider.future), same(first), reason: 'other news reads nothing');

    events.add(const LiveMessage('pictures.changed', null, {}));
    await pumpEventQueue();
    final second = container.read(pictureDirectoryProvider.future);
    expect(second, isNot(same(first)));

    events.add(const LiveMessage(LiveMessage.resync, null, {}));
    await pumpEventQueue();
    expect(container.read(pictureDirectoryProvider.future), isNot(same(second)), reason: 'messages were left out');
  });
}
