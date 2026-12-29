import 'dart:async';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';

import '../../app/providers.dart';
import '../../core/api/api_caller.dart';
import '../../core/events/live_events.dart';
import 'fax_models.dart';
import 'fax_repository.dart';

/// The active phone system, while the person is signed in to it.
final _faxSystemProvider = Provider<String?>(
  (ref) => ref.watch(activeSystemProvider.select((s) => (s != null && s.signedIn) ? s.id : null)),
);

/// The fax routes of the active phone system; null without fax
/// ([faxAvailableProvider]) and until its connection is made.
final faxRepositoryProvider = Provider<FaxRepository?>((ref) {
  final active = ref.watch(_faxSystemProvider);
  return active == null ? null : ref.watch(systemFaxRepositoryProvider(active));
});

/// The fax routes of one phone system, also while another one is active; null until its
/// connection is made.
final systemFaxRepositoryProvider = Provider.autoDispose.family<FaxRepository?, String>((ref, systemId) {
  final connection = ref.watch(connectionProvider(systemId)).value;
  return connection == null ? null : ServerFaxRepository(connection);
});

/// The faxes to show: none while [faxControllerProvider] still has those of the
/// phone system that was on screen before.
final faxListProvider = Provider<AsyncValue<FaxState>>((ref) {
  final faxes = ref.watch(faxControllerProvider);
  final system = ref.watch(_faxSystemProvider);
  final of = faxes.value?.system;
  if (of == null || of == system) return faxes;
  return faxes.hasError && !faxes.isLoading ? AsyncError(faxes.error!, faxes.stackTrace!) : const AsyncLoading();
});

/// The time the fax list's dates are seen from (tests fix it).
final faxClockProvider = Provider<DateTime Function()>((ref) => DateTime.now);

/// The account has fax: a NeoPBX system the person is signed in to. One
/// without NeoPBX's API (a plain SIP account, P81, or no account) has none at
/// all: no entry, no switch, no actions. Known from the stored phone system,
/// so nothing on screen moves when the connection is made.
final faxAvailableProvider = Provider<bool>((ref) => ref.watch(_faxSystemProvider) != null);

/// [faxRepositoryProvider] for what loads from it: loading while the
/// connection is made, an error when it could not be, null without fax.
Future<FaxRepository?> faxRepositoryOnceConnected(Ref ref) async {
  final repo = ref.watch(faxRepositoryProvider);
  if (repo != null || !ref.watch(faxAvailableProvider)) return repo;
  final id = ref.watch(_faxSystemProvider);
  // The caller is built again with the connection
  if (id != null && ref.watch(connectionProvider(id)).isLoading) return Completer<FaxRepository?>().future;
  throw const ApiException(ApiFailure.network);
}

/// Every `fax.changed` message of the active system's live socket, as the
/// fax member (docs/live-events.md#fax), and [LiveMessage.resync] as null.
final faxLiveChangesProvider = StreamProvider<Map<String, Object?>?>((ref) {
  final out = StreamController<Map<String, Object?>?>();
  ref.listen(liveEventMessagesProvider, (_, next) {
    final msg = next.value;
    if (msg == null || out.isClosed) return;
    if (msg.type == LiveMessage.resync) {
      out.add(null);
    } else if (msg.type == 'fax.changed') {
      final fax = msg.member('fax');
      if (fax != null) out.add(fax);
    }
  });
  ref.onDispose(out.close);
  return out.stream;
});

/// How many received faxes of the person's boxes nobody opened. Read again
/// after every fax message, at most twice a second.
final faxUnreadCountProvider = NotifierProvider<FaxUnreadCount, int>(FaxUnreadCount.new);

class FaxUnreadCount extends Notifier<int> {
  Timer? _again;

  @override
  int build() {
    final repo = ref.watch(faxRepositoryProvider);
    ref.onDispose(() => _again?.cancel());
    if (repo == null) return 0;
    ref.listen(faxLiveChangesProvider, (_, next) {
      final fax = next.value;
      // A page going over changes no count.
      if (fax != null && fax['event'] == 'progress') return;
      _again?.cancel();
      _again = Timer(const Duration(milliseconds: 500), () => unawaited(reload()));
    });
    unawaited(reload());
    return 0;
  }

  Future<void> reload() async {
    final repo = ref.read(faxRepositoryProvider);
    if (repo == null) return;
    try {
      final n = await repo.unreadCount();
      if (ref.mounted) state = n;
    } on Object {
      // Keep the last count; the next message tries again.
    }
  }

  /// The person opened or marked a fax: the badge follows at once.
  void adjust(int by) => state = (state + by).clamp(0, 1 << 30);
}

/// What the Fax view shows.
@immutable
class FaxState {
  const FaxState({
    this.system,
    this.boxes = const [],
    this.boxId,
    this.query = '',
    this.items = const [],
    this.total = 0,
    this.loadingMore = false,
  });

  /// The phone system they are of.
  final String? system;

  /// The boxes the person reads.
  final List<FaxBoxInfo> boxes;

  /// The box the list shows; null for every box.
  final String? boxId;
  final String query;

  /// Received and sent faxes, newest first.
  final List<FaxItem> items;
  final int total;
  final bool loadingMore;

  /// The box filter is offered only to a person who reads more than one box.
  bool get filterBoxes => boxes.length > 1;

  bool get hasMore => items.length < total;

  /// The faxes that match the search: the name, the subject, the box, or
  /// three or more digits of the number (as in the web caller).
  List<FaxItem> get visible => [
    for (final f in items)
      if (faxMatches(f, query)) f,
  ];

  FaxState copyWith({
    List<FaxBoxInfo>? boxes,
    String? Function()? boxId,
    String? query,
    List<FaxItem>? items,
    int? total,
    bool? loadingMore,
  }) => FaxState(
    system: system,
    boxes: boxes ?? this.boxes,
    boxId: boxId == null ? this.boxId : boxId(),
    query: query ?? this.query,
    items: items ?? this.items,
    total: total ?? this.total,
    loadingMore: loadingMore ?? this.loadingMore,
  );
}

/// The digits of a number in its national form, so 030 23125 993 and
/// +49 30 23125993 match.
String faxNumberKey(String n) {
  final d = n.replaceAll(RegExp(r'[^\d+]'), '');
  if (d.startsWith('+49')) return '0${d.substring(3)}';
  if (d.startsWith('0049')) return '0${d.substring(4)}';
  return d.replaceAll('+', '');
}

/// Whether [query], three or more digits, is in [number], also in the national form.
bool faxNumberMatches(String number, String query) {
  final digits = query.replaceAll(RegExp(r'[^\d]'), '');
  if (digits.length < 3) return false;
  if (faxNumberKey(number).contains(faxNumberKey(query))) return true;
  // Other countries: 0662 0123456 and 0043 662 0123456 are +436620123456 too
  final remote = number.replaceAll(RegExp(r'[^\d+]'), '');
  if (digits.startsWith('00')) return remote.startsWith('+${digits.substring(2)}');
  return digits.startsWith('0') &&
      !remote.startsWith('+49') &&
      RegExp('^\\+\\d{1,3}${digits.substring(1)}').hasMatch(remote);
}

bool faxMatches(FaxItem f, String query) {
  final q = query.trim().toLowerCase();
  if (q.isEmpty) return true;
  if (f.remoteName.toLowerCase().contains(q)) return true;
  if (f.subject.toLowerCase().contains(q) || f.boxName.toLowerCase().contains(q)) return true;
  return !RegExp('[a-z]').hasMatch(q) && faxNumberMatches(f.remoteNumber, q);
}

final faxControllerProvider = AsyncNotifierProvider<FaxController, FaxState>(FaxController.new);

/// Loads the person's faxes and keeps them current from `fax.changed`: a
/// new fax shows at once, a running one moves page by page.
class FaxController extends AsyncNotifier<FaxState> {
  static const pageSize = 100;
  int _gen = 0;

  /// The box whose faxes the list has: while another one's load, still the one before.
  String? _listed;

  FaxRepository get _repo {
    final repo = ref.read(faxRepositoryProvider);
    if (repo == null) throw const ApiException(ApiFailure.refused, status: 404, code: 'not_found');
    return repo;
  }

  @override
  Future<FaxState> build() async {
    final system = ref.watch(_faxSystemProvider);
    final repo = await faxRepositoryOnceConnected(ref);
    if (repo == null) return const FaxState();
    ref.listen(faxLiveChangesProvider, (_, next) {
      if (!next.hasValue) return;
      final fax = next.value;
      if (fax == null) {
        unawaited(refresh());
      } else {
        unawaited(applyLive(fax));
      }
    });
    final gen = ++_gen;
    final boxes = await repo.myBoxes();
    final page = await repo.list(limit: pageSize);
    if (gen != _gen) return state.value ?? const FaxState();
    _listed = null;
    return FaxState(system: system, boxes: boxes, items: page.items, total: page.total);
  }

  /// Loads again after an error, over a new connection when none could be made.
  void retryLoad() {
    final id = ref.read(_faxSystemProvider);
    if (id != null && ref.read(faxRepositoryProvider) == null && !ref.read(connectionProvider(id)).isLoading) {
      ref.invalidate(connectionProvider(id));
    }
    ref.invalidateSelf();
  }

  Future<void> refresh() async {
    final current = state.value;
    if (current == null) {
      ref.invalidateSelf();
      return;
    }
    final gen = ++_gen;
    if (current.loadingMore) state = AsyncData(current.copyWith(loadingMore: false));
    try {
      final boxes = await _repo.myBoxes();
      final boxId = boxes.any((b) => b.id == current.boxId) ? current.boxId : null;
      final page = await _repo.list(boxId: boxId, limit: pageSize);
      if (gen != _gen || !ref.mounted) return;
      _firstPage((state.value ?? current).copyWith(boxes: boxes, boxId: () => boxId), page);
    } on Object {
      // The list stays, under its own box; pull to refresh tries again.
      if (gen != _gen || !ref.mounted) return;
      state = AsyncData((state.value ?? current).copyWith(boxId: () => _listed));
    }
  }

  /// Shows the faxes of [boxId]; false when they could not be loaded: the box
  /// shown before is chosen again, as the list still has its faxes.
  Future<bool> selectBox(String? boxId) async {
    final current = state.value;
    if (current == null) return true;
    state = AsyncData(current.copyWith(boxId: () => boxId, loadingMore: false));
    final gen = ++_gen;
    final FaxListPage page;
    try {
      page = await _repo.list(boxId: boxId, limit: pageSize);
    } on Object {
      if (gen != _gen || !ref.mounted) return true;
      state = AsyncData(state.value!.copyWith(boxId: () => _listed));
      return false;
    }
    if (gen != _gen || !ref.mounted) return true;
    _firstPage(state.value!, page);
    return true;
  }

  /// Shows [page] as the whole list; a next page still on its way goes on
  /// after the list before and is dropped ([loadMore]).
  void _firstPage(FaxState current, FaxListPage page) {
    _gen++;
    _listed = current.boxId;
    state = AsyncData(current.copyWith(items: page.items, total: page.total, loadingMore: false));
  }

  void setQuery(String q) {
    final current = state.value;
    if (current != null) state = AsyncData(current.copyWith(query: q));
  }

  Future<void> loadMore() async {
    final current = state.value;
    if (current == null || current.loadingMore || !current.hasMore) return;
    final gen = _gen;
    state = AsyncData(current.copyWith(loadingMore: true));
    try {
      final page = await _repo.list(boxId: current.boxId, limit: pageSize, offset: current.items.length);
      if (gen != _gen || !ref.mounted) return;
      final have = {for (final f in current.items) f.id};
      state = AsyncData(
        state.value!.copyWith(
          items: [
            ...state.value!.items,
            for (final f in page.items)
              if (!have.contains(f.id)) f,
          ],
          total: page.total,
          loadingMore: false,
        ),
      );
    } on Object {
      if (gen != _gen || !ref.mounted) return;
      state = AsyncData(state.value!.copyWith(loadingMore: false));
    }
  }

  /// The events after which a known fax is read whole: they change members
  /// the message does not carry (the read mark, the document, whether Send
  /// again would go through).
  static const _readAgain = {'read', 'unread', 'received', 'sent', 'failed', 'cancelled', 'print'};

  /// A `fax.changed` message: a known fax takes the members it carries; a
  /// new one (or one that ended, or was read or unread elsewhere) is read
  /// whole.
  Future<void> applyLive(Map<String, Object?> m) async {
    final current = state.value;
    if (current == null) return;
    final id = '${m['id'] ?? ''}';
    if (id.isEmpty) return;
    final event = m['event'] as String? ?? '';
    if (event == 'deleted') {
      _replace(id, null);
      return;
    }
    final known = current.items.where((f) => f.id == id).firstOrNull;
    if (known != null && !_readAgain.contains(event)) {
      _replace(id, known.merge(m));
      return;
    }
    // A new fax shows only from the boxes the list is of (mine=true): the
    // socket also brings faxes that fax.view and fax.edit reach.
    if (known == null && m['box_id'] != null && !current.boxes.any((b) => b.id == '${m['box_id']}')) return;
    if (known == null && current.boxId != null && m['box_id'] != null && '${m['box_id']}' != current.boxId) return;
    try {
      final fresh = await _repo.get(id);
      _replace(id, fresh, insert: true);
    } on ApiException catch (e) {
      if (e.status == 404 || e.status == 403) _replace(id, null);
    } on Object {
      if (known != null) _replace(id, known.merge(m));
    }
  }

  /// Puts [fax] in place of [id] (null removes it); a new one goes in by its
  /// time, newest first.
  void _replace(String id, FaxItem? fax, {bool insert = false}) {
    final current = state.value;
    if (current == null || !ref.mounted) return;
    final items = [...current.items];
    final i = items.indexWhere((f) => f.id == id);
    var total = current.total;
    if (fax == null) {
      if (i < 0) return;
      items.removeAt(i);
      total = (total - 1).clamp(0, 1 << 30);
    } else if (i >= 0) {
      items[i] = fax;
    } else if (insert) {
      if (current.boxId != null && fax.boxId != current.boxId) return;
      if (!current.boxes.any((b) => b.id == fax.boxId)) return;
      final at = items.indexWhere((f) => f.createdAt.isBefore(fax.createdAt));
      items.insert(at < 0 ? items.length : at, fax);
      total++;
    } else {
      return;
    }
    state = AsyncData(current.copyWith(items: items, total: total));
  }

  /// Takes a fax the person changed (opened, sent, cancelled) into the list.
  void put(FaxItem fax) => _replace(fax.id, fax, insert: true);

  Future<void> markRead(FaxItem f) async {
    if (!f.unread) return;
    put(f.copyWith(readAt: DateTime.now().toUtc()));
    ref.read(faxUnreadCountProvider.notifier).adjust(-1);
    try {
      put(await _repo.markRead(f.id));
    } on Object {
      // The next list load shows the truth.
    }
  }

  Future<void> markUnread(FaxItem f) async {
    put(await _repo.markUnread(f.id));
    ref.read(faxUnreadCountProvider.notifier).adjust(1);
  }

  Future<void> delete(FaxItem f) async {
    await _repo.delete(f.id);
    _replace(f.id, null);
    if (f.unread) ref.read(faxUnreadCountProvider.notifier).adjust(-1);
  }

  /// Stops a fax. In the moment the queue starts it the server can answer
  /// `fax_not_cancellable` (#1518): the fax is read again, it runs now, and
  /// Stop stays offered; that is no failure. Answers whether it stopped.
  Future<bool> cancel(FaxItem f) async {
    try {
      put(await _repo.cancel(f.id));
      return true;
    } on ApiException catch (e) {
      if (e.status != 409 || e.code != 'fax_not_cancellable') rethrow;
      try {
        put(await _repo.get(f.id));
      } on Object {
        // The next message brings it.
      }
      return false;
    }
  }

  Future<FaxItem> retry(FaxItem f) async {
    final next = await _repo.retry(f.id);
    put(next);
    ref.read(faxSendingProvider.notifier).follow(next);
    return next;
  }

  Future<void> printFax(FaxItem f, {String? printer}) async => put(await _repo.print(f.id, printer: printer));

  Future<List<FaxPrinterName>> otherPrinters(FaxItem f) => _repo.otherPrinters(f.id);

  Future<void> forward(FaxItem f, List<String> to) => _repo.forward(f.id, to);
}

/// The fax the person sent from here and that still runs, for the line the
/// app shows outside the Fax view; null when none runs.
final faxSendingProvider = NotifierProvider<FaxSending, FaxItem?>(FaxSending.new);

/// How many faxes are being handed to the phone system now (the upload of
/// Send): an update of the app waits until none is (P155).
final faxUploadsProvider = NotifierProvider<FaxUploads, int>(FaxUploads.new);

class FaxUploads extends Notifier<int> {
  @override
  int build() => 0;

  /// Runs [upload], counted while it runs.
  Future<T> during<T>(Future<T> Function() upload) async {
    state++;
    try {
      return await upload();
    } finally {
      state--;
    }
  }
}

/// Follows the faxes the person sent until each ends, and says when one ends
/// while the app is in the background: the ones from this app, and after a
/// start of the app the ones of their own box that still run.
class FaxSending extends Notifier<FaxItem?> {
  final _followed = <String, FaxItem>{};
  final _changes = StreamController<FaxItem>.broadcast();

  /// Every change of a followed fax, its end included.
  Stream<FaxItem> get changes => _changes.stream;

  /// Called when a followed fax ends: done or failed.
  void Function(FaxItem fax)? onEnded;

  @override
  FaxItem? build() {
    ref.watch(faxRepositoryProvider);
    _followed.clear();
    ref.listen(faxLiveChangesProvider, (_, next) {
      if (!next.hasValue) return;
      final m = next.value;
      if (m == null) {
        // The socket was away (the app in the background): what ended
        // meanwhile sent no message, so each followed fax is read again.
        unawaited(_reread());
        return;
      }
      final id = '${m['id'] ?? ''}';
      final known = _followed[id];
      if (known == null) return;
      final fax = known.merge(m);
      if (fax.live || fax.stage == FaxStage.done) {
        _update(fax);
      } else {
        unawaited(_ended(fax));
      }
    });
    unawaited(_findRunning());
    return null;
  }

  /// The app started while a fax of the person's own box still goes out or
  /// waits for its next try: it is followed from here on.
  Future<void> _findRunning() async {
    final repo = ref.read(faxRepositoryProvider);
    if (repo == null) return;
    try {
      final own = (await repo.myBoxes()).where((b) => b.personal).firstOrNull;
      if (own == null) return;
      final page = await repo.list(boxId: own.id, limit: 20);
      if (!ref.mounted || ref.read(faxRepositoryProvider) != repo) return;
      for (final fax in page.items.reversed) {
        if (fax.live && !fax.incoming && !_followed.containsKey(fax.id)) follow(fax);
      }
    } on Object {
      // The Fax view still shows them.
    }
  }

  /// A followed fax failed or was stopped: whether it can go again is in no
  /// message, so it is read whole; without an answer the message counts.
  Future<void> _ended(FaxItem fax) async {
    final repo = ref.read(faxRepositoryProvider);
    var now = fax;
    try {
      now = await repo?.get(fax.id) ?? fax;
    } on Object {
      // The message said how it ended.
    }
    if (ref.mounted && ref.read(faxRepositoryProvider) == repo && _followed.containsKey(fax.id)) _update(now);
  }

  Future<void> _reread() async {
    final repo = ref.read(faxRepositoryProvider);
    if (repo == null) return;
    for (final id in [..._followed.keys]) {
      try {
        final fresh = await repo.get(id);
        if (!ref.mounted) return;
        if (_followed.containsKey(id)) _update(fresh);
      } on ApiException catch (e) {
        // Deleted or out of reach: nothing left to follow.
        if (ref.mounted && (e.status == 404 || e.status == 403) && _followed.remove(id) != null) {
          state = _followed.values.isEmpty ? null : _followed.values.last;
        }
      } on Object {
        // The next message or resync tries again.
      }
    }
  }

  void follow(FaxItem fax) {
    if (fax.incoming) return;
    _update(fax);
  }

  void _update(FaxItem fax) {
    if (fax.live) {
      _followed[fax.id] = fax;
    } else {
      if (_followed.remove(fax.id) != null) onEnded?.call(fax);
    }
    _changes.add(fax);
    state = _followed.values.isEmpty ? null : _followed.values.last;
  }

  /// The person closed the line: it stays away until the fax changes again.
  void hide() => state = null;
}
