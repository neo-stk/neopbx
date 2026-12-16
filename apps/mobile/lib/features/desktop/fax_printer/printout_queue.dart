import 'printer_link.dart';

class PrintoutQueue {
  PrintoutQueue({bool registered = false, PrinterWaiting? waiting}) {
    if (registered || waiting != null) expectWaiting(waiting);
  }

  int? _outstanding = 0;
  DateTime? _since;
  String? _oldest;
  List<Printout> _items = const [];
  final _fresh = <String>{};
  String? _held;

  String? get held => _held;
  int get outstanding => _outstanding ?? 0;
  DateTime? get since {
    final first = waiting.firstOrNull;
    final earlier = _since;
    if (first == null) return outstanding > 0 ? earlier : null;
    final received = first.queued ?? first.received;
    if (earlier != null &&
        (_oldest == null || _oldest == first.id) &&
        (received == null || earlier.isBefore(received))) {
      return earlier;
    }
    return received;
  }

  void expectWaiting(PrinterWaiting? jobs) {
    _outstanding = jobs?.count;
    _since = jobs?.since;
    _oldest = null;
  }

  List<Printout> get waiting => [
    for (final item in _items)
      if (item.id != _held) item,
  ];
  Printout? get first => _items.firstOrNull;
  Printout? get current => _items.where((item) => item.id == _held).firstOrNull;
  Printout? get next => _held == null ? null : _items.skipWhile((item) => item.id != _held).skip(1).firstOrNull;

  void update(List<Printout> items, {required bool canOpen, DateTime? activeSince}) {
    final known = {for (final item in _items) item.id};
    final present = {for (final item in items) item.id};
    _fresh.retainAll(present);
    if (!present.contains(_held)) _held = null;
    for (final item in items) {
      if (known.contains(item.id)) continue;
      final pending = _outstanding;
      // Each printout that arrives is one the program counted at the start, also the print that opened the
      // app, which arrives to be opened (#1995): nothing it counted stays waiting after its printout came
      if (pending != null && pending > 0) _outstanding = pending - 1;
      if (pending != null && pending > 0 && item.offerOnly != false) {
        _oldest ??= item.id;
      } else if (canOpen && (item.offerOnly == false || (item.offerOnly == null && pending == 0))) {
        final received = item.received;
        if (received == null || (activeSince != null && received.isBefore(activeSince))) continue;
        _fresh.add(item.id);
      }
    }
    _items = items;
  }

  Printout? take({required bool asked, String? reserved}) {
    if (_held != null) return null;
    final item = reserved != null
        ? _items.where((item) => item.id == reserved).firstOrNull
        : asked
        ? first
        : _items.where((item) => _fresh.contains(item.id)).firstOrNull;
    if (item == null) return null;
    _fresh.remove(item.id);
    _held = item.id;
    return item;
  }

  void leave() {
    pause();
    _held = null;
  }

  void pause() => _fresh.clear();
}
