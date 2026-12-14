import 'dart:async';
import 'dart:io';

import 'package:flutter/foundation.dart';
import 'package:flutter/widgets.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../../app/providers.dart';
import '../../../app/router.dart';
import '../../../core/api/api_caller.dart';
import '../../fax/fax_models.dart';
import '../../fax/fax_providers.dart';
import '../../fax/fax_repository.dart';
import '../../fax/fax_sender.dart';
import '../../settings/app_lock_guard.dart';
import '../desktop_providers.dart';
import '../policy.dart';
import '../strip/strip_state.dart';
import 'printer_link.dart';
import 'printout_queue.dart';

typedef PrinterAccess = ({bool? want, bool keep, String? active});

const _unknown = (want: null, keep: false, active: null);

final printerAccessProvider = FutureProvider<PrinterAccess>((ref) async {
  final policy = await ref.watch(desktopPolicyProvider.future);
  if (!ref.mounted) return _unknown;
  final enabled =
      policy.faxPrinter ??
      await ref.watch(desktopSettingsProvider.selectAsync<bool>((settings) => settings.faxPrinter));
  if (enabled != true || !ref.mounted) return (want: false, keep: false, active: null);
  final systems = await ref.watch(phoneSystemsProvider.future);
  if (!ref.mounted) return _unknown;
  final signedIn = systems.systems.where((system) => system.signedIn);
  final answers = await Future.wait(
    signedIn.map((system) async {
      try {
        FaxRepository? repository = system.id == systems.activeId ? ref.watch(faxRepositoryProvider) : null;
        if (repository == null) {
          final connection = await ref.watch(connectionProvider(system.id).future);
          if (connection == null) return (id: system.id, allowed: false);
          repository = ServerFaxRepository(connection);
        }
        final boxes = await repository.sendableBoxes();
        return (id: system.id, allowed: boxes.isNotEmpty);
      } on ApiException catch (error) {
        return (id: system.id, allowed: error.status == 401 || error.status == 403 ? false : null);
      } on Object {
        return (id: system.id, allowed: null);
      }
    }),
  );
  final allowed = answers.where((answer) => answer.allowed == true);
  final unknown = answers.any((answer) => answer.allowed == null);
  return (
    keep: signedIn.isEmpty,
    want: allowed.isNotEmpty
        ? true
        : unknown
        ? null
        : false,
    active: allowed.any((answer) => answer.id == systems.activeId) ? systems.activeId : null,
  );
});

typedef StartPrinter = Future<PrinterLink?> Function({required bool wanted});

final startPrinterProvider = Provider<StartPrinter>((ref) {
  final handshake = PrinterHandshake(ref.watch(secretStoreProvider));
  return ({required wanted}) async {
    final directory = printerDirectory();
    if (directory == null) throw const PrinterFailure();
    if (!wanted && !File('$directory${Platform.pathSeparator}state.json').existsSync()) return null;
    return LocalPrinter.start(
      folder: File(Platform.resolvedExecutable).parent.path,
      directory: directory,
      country: WidgetsBinding.instance.platformDispatcher.locale.countryCode,
      handshake: handshake,
    );
  };
});

enum PrintoutAction { sent, closed, detached, dismissedAfterSend }

typedef OpenPrintout = void Function(
  String account,
  String id,
  FaxDocument document,
  void Function(PrintoutAction) done,
);

final openPrintoutProvider = Provider<OpenPrintout>(
  (ref) => (account, id, document, done) {
    unawaited(ref.read(desktopWindowProvider).show());
    openFaxSenderWithDocuments(
      ref.read,
      [document],
      onDone: (sent) => done(sent ? PrintoutAction.sent : PrintoutAction.closed),
      onDetached: (sent) => done(sent ? PrintoutAction.dismissedAfterSend : PrintoutAction.detached),
      printoutId: id,
      systemId: account,
    );
  },
);

final canPresentPrintoutProvider = Provider<bool Function()>(
  (ref) => () {
    final lock = ref.read(appLockGuardProvider);
    final path = ref.read(routerProvider).routerDelegate.currentConfiguration.lastOrNull?.matchedLocation;
    return !lock.isLocked &&
        !lock.isCovered &&
        path != null &&
        ref.read(openFaxDraftsProvider).isEmpty &&
        ref.read(faxSenderSeedProvider) == null &&
        path != '/add' &&
        path != '/setup' &&
        ref.read(faxAvailableProvider);
  },
);

typedef PrinterNotice = ({String reason, int? max});
typedef _Arrival = ({String? account, int generation});

class PrinterView {
  const PrinterView({
    this.status = const PrinterStatus('off'),
    this.waiting = const [],
    this.outstanding = 0,
    this.since,
    this.held,
    this.bufferedCount,
    this.unlisted = false,
    this.canJoin = false,
    this.canOpen = false,
    this.busy = false,
    this.notice,
  });

  final PrinterStatus status;
  final List<Printout> waiting;
  final int outstanding;
  final DateTime? since;
  int get waitingCount => waiting.length + outstanding;
  final String? held;
  final int? bufferedCount;
  final bool unlisted;
  final bool canJoin;
  final bool canOpen;
  final bool busy;
  final PrinterNotice? notice;
  int get count => bufferedCount ?? waiting.length + (held == null ? 0 : 1);
  bool get mayHavePrintouts => unlisted || count > 0;
}

final faxPrinterProvider = NotifierProvider<FaxPrinterController, PrinterView>(FaxPrinterController.new);

class FaxPrinterController extends Notifier<PrinterView> {
  PrinterLink? _link;
  StreamSubscription<PrinterEvent>? _events;
  PrintoutQueue _queue = PrintoutQueue();
  final _owners = <String, Object>{};
  PrinterAccess _access = _unknown;
  PrinterStatus _status = const PrinterStatus('off');
  PrinterNotice? _notice;
  Future<void> _tail = Future.value();
  bool _busy = false;
  bool _disposed = false;
  bool _removed = false;
  bool _exiting = false;
  bool _resuming = false;
  Timer? _resumeRetry;
  Timer? _retry;
  int _generation = 0;
  DateTime? _activeSince;
  int _listRevision = 0;
  int _confirmedRevision = 0;
  bool _recoverList = false;
  bool _disconnected = false;
  bool _activating = true;
  ({_Arrival arrival, int count})? _buffered;

  @override
  PrinterView build() {
    final timer = Timer.periodic(const Duration(minutes: 10), (_) => refresh());
    ref.onDispose(() {
      _disposed = true;
      timer.cancel();
      _retry?.cancel();
      _resumeRetry?.cancel();
      unawaited(_events?.cancel());
      unawaited(_link?.stop());
    });
    ref.listen(printerAccessProvider, (_, next) {
      _generation++;
      if (next.isReloading || (!next.isLoading && _access.active != next.value?.active)) {
        _activeSince = DateTime.now();
        _queue.pause();
      }
      if (next.isLoading) return;
      final value = next.value ?? _unknown;
      if (value.keep && !_access.keep) _link?.cancelPending();
      _access = value;
      unawaited(_run(() => _apply(admin: false)));
    }, fireImmediately: true);
    return const PrinterView();
  }

  void refresh() => ref.invalidate(printerAccessProvider);

  Future<bool> confirmQuit(Future<bool> Function(int? count) ask) async {
    final link = _link;
    if (link == null) return ask(state.unlisted ? null : state.count);
    if (_resuming) return false;
    _resumeRetry?.cancel();
    try {
      final count = await link.quit(PrinterQuit.pause);
      if (count == null) {
        if (state.unlisted) await _tail.timeout(const Duration(milliseconds: 750), onTimeout: () {});
        return await ask(state.unlisted ? null : state.count);
      }
      if (count > 0) {
        if (!await ask(count)) {
          await _resume(link);
          return false;
        }
        await link.quit(PrinterQuit.discard);
      }
      if (_link != link || _disposed) return false;
      _exiting = true;
      _link = null;
      unawaited(_events?.cancel());
      await link.stop();
      return true;
    } on Object {
      _notice = (reason: 'failed', max: null);
      await _resume(link);
      return false;
    }
  }

  Future<void> _resume(PrinterLink link, [int delay = 1]) async {
    if (_disposed || _link != link) return;
    _resuming = true;
    try {
      await link.quit(PrinterQuit.resume);
      _resumeRetry = null;
    } on Object {
      if (_disposed || _link != link) return;
      if (_resumeRetry == null) _notice = (reason: 'failed', max: null);
      _resumeRetry = Timer(Duration(seconds: delay), () => unawaited(_resume(link, delay < 32 ? delay * 2 : 32)));
    } finally {
      _resuming = false;
      _publish();
    }
  }

  Future<void> _run(Future<void> Function() action) {
    return _tail = _tail.then((_) async {
      if (_disposed) return;
      try {
        await action();
      } on PrinterInterrupted {
        return;
      } on Object catch (error) {
        final reason = error is PrinterStoreFailure ? 'storage' : 'failed';
        _status = PrinterStatus(reason);
        _notice = (reason: reason, max: null);
      } finally {
        _busy = false;
        _publish();
      }
    });
  }

  void _publish() {
    if (_disposed) return;
    state = PrinterView(
      status: _resumeRetry == null ? _status : const PrinterStatus('failed'),
      waiting: _queue.waiting,
      outstanding: _queue.outstanding,
      since: _queue.since,
      held: _queue.held,
      bufferedCount: _buffered?.count,
      unlisted: _confirmedRevision != _listRevision,
      canJoin: _queue.next != null,
      canOpen: _access.active != null,
      busy: _busy,
      notice: _notice,
    );
  }

  void dismiss() {
    _notice = null;
    _publish();
  }

  Future<void> _apply({required bool admin}) async {
    if (_exiting) return;
    final access = _access;
    final want = access.want;
    if (want == null) {
      if (_status.state != 'kept') _status = const PrinterStatus('offline');
      return;
    }
    if (!want && _link == null && _removed) {
      _status = const PrinterStatus('off');
      return;
    }
    if (!want && access.keep && _status.state == 'kept') return;
    _busy = true;
    _publish();
    if (_link == null) {
      final started = await ref.read(startPrinterProvider)(wanted: want);
      if (_disposed) {
        await started?.stop();
        return;
      }
      if (started == null) {
        _removed = true;
        _status = const PrinterStatus('off');
        return;
      }
      _link = started;
      _activating = true;
      _buffered = null;
      _removed = false;
      _queue = PrintoutQueue(registered: started.registered, waiting: started.waiting);
      _events = started.events.listen((event) {
        final arrival = _arrival;
        if (event.type == 'printouts') _markUnlisted();
        unawaited(_run(() => _event(started, event, arrival)));
      }, onDone: () => unawaited(_run(() => _lost(started))));
    }
    final link = _link!;
    if (access != _access) return;
    final before = _status.state;
    if (before == 'kept' && want) _queue.expectWaiting(null);
    _status = await link.apply(
      want: want,
      admin: admin && defaultTargetPlatform == TargetPlatform.windows,
      keep: !want && access.keep && !admin,
    );
    if (want && _status.state == 'ready') {
      if (_activating && _status.waiting != null) _queue.expectWaiting(_status.waiting);
      _activating = false;
      final buffered = _buffered;
      if (_recoverList) {
        await _readList(link);
      } else if (buffered != null) {
        await _deliver(link, buffered.arrival);
      }
      _buffered = null;
    } else {
      _activating = true;
    }
    if (before != _status.state && const {'stuck', 'needs-admin', 'no-spooler', 'failed'}.contains(_status.state)) {
      _notice = (reason: _status.state, max: null);
    }
    if (!want && (_status.state == 'off' || _status.state == 'kept')) {
      _removed = _status.state == 'off';
      await _readList(link);
      _buffered = null;
    }
  }

  Future<void> setup() {
    final requested = _access;
    final state = _status.state;
    return _run(() async {
      if (requested == _access && state == _status.state) await _apply(admin: true);
    });
  }

  Future<void> checkStatus() {
    final generation = _generation;
    return _run(() async {
      final link = _link;
      if (generation != _generation || link == null || _access.want == null) return;
      final status = await link.status();
      if (_recoverList) await _readList(link);
      _status = status;
    });
  }

  Future<void> _lost(PrinterLink link) async {
    if (_link != link) return;
    _resumeRetry?.cancel();
    _resumeRetry = null;
    _link = null;
    _removed = false;
    _confirmedRevision = _listRevision;
    _buffered = null;
    _recoverList = false;
    _disconnected = false;
    _owners.clear();
    _queue = PrintoutQueue();
    _status = const PrinterStatus('failed');
    _notice = (reason: 'failed', max: null);
    _retry?.cancel();
    _retry = Timer(const Duration(seconds: 5), refresh);
  }

  _Arrival get _arrival => (account: _active, generation: _generation);

  bool _fresh(_Arrival arrival) =>
      !_activating && arrival.account != null && arrival == _arrival && _status.state == 'ready';

  Future<void> _event(PrinterLink link, PrinterEvent event, _Arrival arrival) async {
    if (_link != link) return;
    switch (event.type) {
      case 'refused':
        _notice = (reason: event.reason ?? 'unreadable', max: event.max);
      case 'disconnected':
        _disconnected = true;
        _recoverList = true;
        _notice = (reason: 'failed', max: null);
      case 'printouts':
        _disconnected = false;
        if (_access.keep && arrival.generation != _generation) return;
        await _deliver(link, arrival);
    }
  }

  void _markUnlisted() {
    _listRevision++;
    _publish();
  }

  Future<List<Printout>> _readList(PrinterLink link, {_Arrival? arrival}) async {
    _markUnlisted();
    final revision = _listRevision;
    final List<Printout> items;
    try {
      items = await link.printouts();
    } on Object {
      _recoverList = true;
      rethrow;
    }
    if (_disposed) return items;
    _confirmedRevision = revision;
    final pages = {for (final item in items) item.id: item.pages};
    _owners.removeWhere((id, _) => !pages.containsKey(id));
    for (final item in _queue.waiting) {
      if (pages[item.id] != item.pages) _owners.remove(item.id);
    }
    if (_activating && _access.want == true) {
      _buffered = (arrival: _buffered?.arrival ?? arrival ?? _arrival, count: items.length);
      return items;
    }
    final fresh = !_recoverList && arrival != null && _fresh(arrival);
    _queue.update(
      items,
      canOpen: fresh && (_queue.held != null || ref.read(canPresentPrintoutProvider)()),
      activeSince: _activeSince,
    );
    _recoverList = _disconnected;
    return items;
  }

  Future<void> _deliver(PrinterLink link, _Arrival arrival) async {
    await _readList(link, arrival: arrival);
    if (_fresh(arrival)) await _open(asked: false);
  }

  String? get _active {
    if (_disposed) return null;
    final current = ref.read(printerAccessProvider);
    return current.isLoading ? null : current.value?.active;
  }

  Future<void> take() => _run(() => _open(asked: true));

  Future<void> _finish(PrinterLink link, String id, Object owner, _Arrival arrival, PrintoutAction action) async {
    if (link != _link) return;
    if (action == PrintoutAction.dismissedAfterSend) {
      if (_fresh(arrival)) await _open(asked: false);
      return;
    }
    if (_owners[id] != owner) return;
    if (action == PrintoutAction.detached) {
      if (_queue.held == id) _queue.leave();
      return;
    }
    if (_queue.held != id) {
      if (action != PrintoutAction.sent) return;
      await _readList(link);
      if (_owners[id] != owner) return;
    }
    _owners.remove(id);
    try {
      await link.delete(id);
      await _readList(link, arrival: arrival);
    } on Object {
      if (_queue.held == id) _queue.leave();
      rethrow;
    }
    if (_fresh(arrival)) await _open(asked: false);
  }

  Future<void> _open({required bool asked}) async {
    final arrival = _arrival;
    final account = arrival.account;
    final link = _link;
    if (account == null || link == null || !ref.read(canPresentPrintoutProvider)()) return;
    final item = _queue.take(asked: asked);
    if (item == null) return;
    final owner = _owners[item.id] = Object();
    try {
      final bytes = await link.pages(item.id);
      if (arrival != _arrival || _queue.held != item.id || !ref.read(canPresentPrintoutProvider)()) {
        _queue.leave();
        return;
      }
      final document = FaxDocument(name: item.name, bytes: bytes, mediaType: 'image/tiff');
      ref.read(openPrintoutProvider)(account, item.id, document, (action) {
        final finished = _arrival;
        unawaited(_run(() => _finish(link, item.id, owner, finished, action)));
      });
    } on Object {
      _queue.leave();
      rethrow;
    }
  }

  Future<FaxDocument?> join(String id, int maxPages) async {
    FaxDocument? document;
    await _run(() async {
      final account = _active;
      final next = _queue.next;
      if (account == null || _queue.held != id || next == null) return;
      if (_queue.current!.pages + next.pages > maxPages) {
        _notice = (reason: 'too_many_pages', max: maxPages);
        return;
      }
      _busy = true;
      _publish();
      final link = _link!;
      try {
        await link.join(id, maxPages);
        final items = await _readList(link);
        final joined = items.firstWhere((item) => item.id == id);
        final bytes = await link.pages(id);
        if (account == _active && _queue.held == id) {
          document = FaxDocument(name: joined.name, bytes: bytes, mediaType: 'image/tiff');
        }
      } finally {
        if (document == null) _queue.leave();
      }
    });
    return document;
  }

  Future<void> discard(List<Printout> items) => _run(() async {
    final link = _link;
    final account = _active;
    if (link == null || account == null) return;
    for (final item in items) {
      if (account != _active) return;
      if (_queue.waiting.any((waiting) => waiting.id == item.id)) await link.delete(item.id);
    }
    await _readList(link);
  });
}
