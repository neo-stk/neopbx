import 'dart:async';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/features/fax/fax_models.dart';
import 'package:neopbx/features/fax/fax_providers.dart';
import 'package:neopbx/features/fax/fax_repository.dart';

void main() {
  test('the search finds a number of any country in its national form, as in the web caller', () {
    final salzburg = FaxItem.fromJson(const {'id': '1', 'remote_number': '+436620123456'});
    for (final q in ['0662 0123456', '0043 662 0123', '+43 662', '662 0123']) {
      expect(faxMatches(salzburg, q), isTrue, reason: q);
    }
    expect(faxMatches(salzburg, '0772 0123'), isFalse);
    expect(faxMatches(salzburg, '66'), isFalse);
  });

  test('a next page that comes after another box was chosen is not added to its faxes', () async {
    final repo = _PagedRepository();
    final c = ProviderContainer(
      overrides: [
        faxRepositoryProvider.overrideWithValue(repo),
        faxLiveChangesProvider.overrideWith((ref) => const Stream.empty()),
      ],
    );
    addTearDown(c.dispose);
    c.listen(faxControllerProvider, (_, _) {});
    await c.read(faxControllerProvider.future);
    final controller = c.read(faxControllerProvider.notifier);
    final loading = controller.loadMore();
    await controller.selectBox('2');
    repo.next.complete();
    await loading;
    final after = c.read(faxControllerProvider).requireValue;
    expect([for (final f in after.items) f.id], ['43']);
    expect(after.loadingMore, isFalse);
  });

  test('no next page is loaded while another box is on its way, whose faxes may not come', () async {
    final repo = _PagedRepository()..second = Completer<void>();
    final c = ProviderContainer(
      overrides: [
        faxRepositoryProvider.overrideWithValue(repo),
        faxLiveChangesProvider.overrideWith((ref) => const Stream.empty()),
      ],
    );
    addTearDown(c.dispose);
    c.listen(faxControllerProvider, (_, _) {});
    await c.read(faxControllerProvider.future);
    final controller = c.read(faxControllerProvider.notifier);
    final switching = controller.selectBox('2');
    final loading = controller.loadMore();
    repo.second!.completeError(StateError('offline'));
    expect(await switching, isFalse);
    repo.next.complete();
    await loading;
    FaxState now() => c.read(faxControllerProvider).requireValue;
    expect(now().boxId, isNull);
    expect([for (final f in now().items) f.id], ['41']);
    await controller.loadMore();
    expect([for (final f in now().items) f.id], ['41', '42'], reason: 'the list goes on');
  });
}

/// One fax a page, and a next page that waits for [next].
class _PagedRepository extends FakeFaxRepository {
  _PagedRepository()
    : super(
        boxes: const [
          FaxBoxInfo(id: '1', name: 'Clara Fernhill', faxNumber: '+493023125400'),
          FaxBoxInfo(id: '2', name: 'Support', faxNumber: '+493023125401'),
        ],
        faxes: [
          for (final (id, box) in [('41', '1'), ('42', '1'), ('43', '2'), ('44', '2')])
            FaxItem.fromJson({
              'id': id,
              'box_id': box,
              'direction': 'in',
              'status': 'received',
              'stage': 'done',
              'pages': 1,
              'created_at': '2026-12-24T09:00:00.000Z',
            }),
        ],
      );

  final next = Completer<void>();

  /// What the first page of the second box waits for.
  Completer<void>? second;

  @override
  Future<FaxListPage> list({String? boxId, int limit = 100, int offset = 0}) async {
    if (offset > 0) {
      await next.future;
    } else if (boxId == '2') {
      await second?.future;
    }
    return super.list(boxId: boxId, limit: 1, offset: offset);
  }
}
