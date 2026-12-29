import 'dart:async';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/features/fax/fax_models.dart';
import 'package:neopbx/features/fax/fax_providers.dart';
import 'package:neopbx/features/fax/fax_repository.dart';

void main() {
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
          for (final (id, box) in [('41', '1'), ('42', '1'), ('43', '2')])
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

  @override
  Future<FaxListPage> list({String? boxId, int limit = 100, int offset = 0}) async {
    if (offset > 0) await next.future;
    return super.list(boxId: boxId, limit: 1, offset: offset);
  }
}
