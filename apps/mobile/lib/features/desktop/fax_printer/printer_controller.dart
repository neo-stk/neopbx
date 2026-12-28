import 'dart:async';
import 'dart:io';
import 'dart:math';

import 'package:flutter/widgets.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../../app/providers.dart';
import '../../../app/router.dart';
import '../../../core/api/api_caller.dart';
import '../../../core/events/live_events.dart';
import '../../../core/logging/app_log.dart';
import '../../../core/storage/stores.dart';
import '../../fax/fax_models.dart';
import '../../fax/fax_providers.dart';
import '../../fax/fax_repository.dart';
import '../../fax/fax_sender.dart';
import '../../settings/app_lock_guard.dart';
import '../desktop_providers.dart';
import '../policy.dart';
import '../strip/strip_state.dart';
import 'fax_popup.dart';
import 'fax_popup_session.dart';
import 'fax_sent_view.dart';
import 'printer_link.dart';
import 'printout_queue.dart';

typedef PrinterAccess = ({bool? want, bool keep, String? active});

const _unknown = (want: null, keep: false, active: null);

/// The phone system the fax printer last had the server's yes for: a print
/// that starts the app works from it until the server answers again (#2391).
const lastFaxAccessKey = 'fax_printer_last_access';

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
        // The fax window shows the lines to send from in its first frame (#2286)
        ref.read(lastFaxBoxesProvider)[system.id] = boxes;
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
    // A system that did not answer (a network gap) stays the one prints are for: its prints show,
    // and a send that fails says so, instead of every print waiting without a word
    active: answers.any((answer) => answer.id == systems.activeId && answer.allowed != false) ? systems.activeId : null,
  );
});

typedef StartPrinter = Future<PrinterLink?> Function({required bool wanted});

/// Linux and macOS: the program at sign-in keeps the queue's port whenever
/// the account has a queue, whatever the setting says (P145, P149).
final faxKeepsPortProvider = Provider<bool>((ref) => !Platform.isWindows);

/// The fax printer program's commands for its start at sign-in, for this
/// app's install (#1720); null where the app has no printer folder.
final backgroundPrinterProvider = Provider<BackgroundCommands? Function()>((ref) {
  final handshake = PrinterHandshake(ref.watch(secretStoreProvider));
  return () {
    final directory = printerDirectory();
    if (directory == null) return null;
    final prefix = '${File(Platform.resolvedExecutable).parent.path}${Platform.pathSeparator}';
    final country = WidgetsBinding.instance.platformDispatcher.locale.countryCode;
    return BackgroundPrinter(
      program: '${prefix}neopbx-fax-printer${Platform.isWindows ? '.exe' : ''}',
      directory: directory,
      handshake: handshake,
      args: [
        if (!Platform.isWindows) '--icons=${prefix}fax-printer-icons',
        if (LocalPrinter.letter(country)) '--media=letter',
      ],
      setEntry: Platform.isWindows ? ref.read(desktopIntegrationProvider).setFaxAutostart : null,
    );
  };
});

/// The program at sign-in, attached to before the fax permission is known, at the app's start (#2401):
/// the first start of the printer takes it, and attaches again only when it found none.
final printerWarmUpProvider = Provider<_WarmUp>((ref) => _WarmUp(PrinterHandshake(ref.watch(secretStoreProvider))));

class _WarmUp {
  _WarmUp(this.handshake);

  final PrinterHandshake handshake;
  Future<LocalPrinter?>? _early;

  /// Starts the attach, once.
  void start() {
    final directory = printerDirectory();
    if (directory == null || _early != null) return;
    _early = LocalPrinter.attach(directory: directory, handshake: handshake).catchError((Object _) => null);
  }

  /// The early attach's link, once; then null.
  Future<LocalPrinter?>? take() {
    final early = _early;
    _early = null;
    return early;
  }
}

final startPrinterProvider = Provider<StartPrinter>((ref) {
  final handshake = PrinterHandshake(ref.watch(secretStoreProvider));
  final warm = ref.watch(printerWarmUpProvider);
  return ({required wanted}) async {
    final directory = printerDirectory();
    if (directory == null) throw const PrinterFailure();
    final settings = await ref.read(desktopSettingsProvider.future);
    return choosePrinter(
      wanted: wanted,
      backgroundOn: settings.faxRunsAtSignIn,
      keepsPort: ref.read(faxKeepsPortProvider),
      hasState: File('$directory${Platform.pathSeparator}state.json').existsSync(),
      background: ref.read(backgroundPrinterProvider)()!,
      attach: () async {
        final link = await warm.take() ?? await LocalPrinter.attach(directory: directory, handshake: handshake);
        return link == null ? null : (link: link as PrinterLink, version: link.version);
      },
      start: ({required elevated}) async {
        final link = await LocalPrinter.start(
          folder: File(Platform.resolvedExecutable).parent.path,
          directory: directory,
          country: WidgetsBinding.instance.platformDispatcher.locale.countryCode,
          handshake: handshake,
        );
        link.backgroundElevated = elevated;
        return link;
      },
    );
  };
});

enum PrintoutAction { sent, closed, detached, dismissedAfterSend }

typedef OpenPrintout = void Function(String account, String id, FaxDraft draft, void Function(PrintoutAction) done);

final openPrintoutProvider = Provider<OpenPrintout>(
  (ref) => (account, id, draft, done) {
    unawaited(ref.read(desktopWindowProvider).show());
    openFaxSenderWithDocuments(
      ref.read,
      draft.documents,
      recipient: FaxContact(draft.recipientName, draft.number),
      boxId: draft.boxId,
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
        ref.read(faxRepositoryProvider) != null;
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
    this.backgroundElevated = false,
    this.background = false,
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

  /// The app runs elevated: the printer ends with it instead of running from sign-in.
  final bool backgroundElevated;

  /// The printer runs from the computer's sign-in: what is printed while the app is closed opens it.
  final bool background;
  int get count => bufferedCount ?? waiting.length + (held == null ? 0 : 1);
  bool get mayHavePrintouts => unlisted || count > 0;
}

final faxPrinterProvider = NotifierProvider<FaxPrinterController, PrinterView>(FaxPrinterController.new);

class FaxPrinterController extends Notifier<PrinterView> {
  PrinterLink? _link;
  FaxPopupSession? _popup;

  /// The fax window while it shows a fax that was sent from it.
  FaxSentView? _sent;

  void sentViewOpened(FaxSentView view) => _sent = view;

  void sentViewClosed() => _sent = null;
  Map<String, PrinterJob>? _jobs;
  final _offerOnly = <String>{};
  bool _boundaryNeeded = false;
  int _boundaryDelay = 1;
  Printout? get heldPrintout => _queue.current;
  StreamSubscription<PrinterEvent>? _events;
  PrintoutQueue _queue = PrintoutQueue();
  final _owners = <String, Object>{};
  PrinterAccess _access = _unknown;

  // The access is the last known yes, not yet the server's answer (#2391)
  bool _provisional = false;

  // The last answer on the fax permission was none: it is asked again, at the latest after [_accessDelay]
  // seconds
  bool _accessUnanswered = false;
  Timer? _accessRetry;
  int _accessDelay = 5;

  // The fax window before its printout is there, after a print started the app (#2391)
  FaxPopupWindow? _waiting;
  PrinterStatus _status = const PrinterStatus('off');
  PrinterNotice? _notice;
  Future<void> _tail = Future.value();
  bool _busy = false;
  bool _disposed = false;
  bool _removed = false;
  PrinterStatus? _draining;
  Timer? _drainRetry;
  int _drainDelay = 1;
  bool _exiting = false;
  bool _resuming = false;
  Timer? _resumeRetry;
  Timer? _retry;
  int _generation = 0;
  DateTime? _activeSince;
  int _listRevision = 0;
  int _confirmedRevision = 0;
  bool _recoverList = false;

  /// A list read failed and set the printer failed: the next one that works asks for its real state once
  bool _listFailed = false;
  bool _disconnected = false;

  /// The program at sign-in stopped proving itself: its link's end finds it again, quietly
  bool _agentGone = false;

  /// How often each printout was announced (the app's log says so, and a printout on its way is announced once)
  final _announced = <String, int>{};

  /// The program at sign-in is another build's (an update kept it, as it held a printout): replaced at the
  /// first moment it holds none (#1996)
  bool _otherBuild = false;
  bool _activating = true;
  ({_Arrival arrival, int count})? _buffered;

  @override
  PrinterView build() {
    // The program at sign-in and this build's version of it, from the app's start on, before the fax
    // permission is known (#2401)
    try {
      ref.read(printerWarmUpProvider).start();
      unawaited(ref.read(backgroundPrinterProvider)()?.version());
    } on Object {
      // Only quicker with it: without, the printer's start attaches and hashes when it needs to
    }
    final timer = Timer.periodic(const Duration(minutes: 10), (_) => refresh());
    ref.onDispose(() {
      _disposed = true;
      _popup?.close(action: null);
      _sent?.close();
      _closeWaiting();
      timer.cancel();
      _retry?.cancel();
      _drainRetry?.cancel();
      _resumeRetry?.cancel();
      _accessRetry?.cancel();
      unawaited(_events?.cancel());
      unawaited(_link?.stop());
    });
    ref.listen(liveEventMessagesProvider, (_, next) {
      if (next.value?.type != LiveMessage.resync) return;
      if (_accessUnanswered) refresh();
      _popup?.serverBack();
    });
    ref.listen(printerAccessProvider, (_, next) {
      final value = next.value ?? _unknown;
      if (!next.isLoading) _askAccessAgain(unanswered: value.want == null);
      // A print on its way counts as new for what it was printed under: only a change of the system,
      // the permission or the sign-in starts another generation. A check again with the same answer, or
      // the phone system confirming the last known yes while a print that started the app waits, leaves
      // it to open (#2401)
      if (!next.isLoading &&
          (value.active != _access.active || value.want != _access.want || value.keep != _access.keep)) {
        _generation++;
      }
      // The last known yes holds until the phone system answers; no answer (a network gap) leaves it
      // standing, still unconfirmed (#2391)
      if (_provisional && !next.isLoading && value.want == null) return;
      // The phone system says no after the window came up on the last known yes: nothing is sent, and the
      // window says so where it stands (#2391)
      final refused = _provisional && !next.isLoading && value.want == false;
      // A check again that comes back with the same system changes nothing: the window the person
      // fills in stays, and so does what counts as a new print
      if (!next.isLoading && _access.active != next.value?.active) {
        _activeSince = DateTime.now();
        if (_jobs case final jobs?) {
          _offerOnly.addAll(jobs.keys);
          _boundaryNeeded = true;
        }
        if (!refused) {
          _popup?.close();
          _sent?.close();
        }
        _queue.pause();
      }
      if (next.isLoading) return;
      if (value.keep && !_access.keep) _link?.cancelPending();
      if (refused) {
        _popup?.refuse(value.keep ? 'signed_out' : 'not_allowed', null);
        // The window it came up in stays and says so, also past the wait for a print
        _waitingRefused = true;
      }
      final confirmed = _provisional && value.want == true;
      _provisional = false;
      _access = value;
      _remember(value);
      if (confirmed) _popup?.accessChanged();
      _waitingFor();
      unawaited(_run(() => _apply(admin: false)));
    }, fireImmediately: true);
    // Until the server answers, the last known yes starts the printer, so a print that started the app
    // comes over at once (#2391)
    unawaited(
      (_prefs()?.getString(lastFaxAccessKey) ?? Future<String?>.value()).then((String? active) {
        if (_disposed || active == null || active.isEmpty || _access.want != null) return;
        // As when the server names the system: what comes from now on is new
        _generation++;
        _activeSince = DateTime.now();
        _access = (want: true, keep: false, active: active);
        _provisional = true;
        faxPrinterLog('start', kind: 'last_known');
        _waitingFor();
        unawaited(_run(() => _apply(admin: false)));
      }),
    );
    return const PrinterView();
  }

  void refresh() => ref.invalidate(printerAccessProvider);

  void _askAccessAgain({required bool unanswered}) {
    _accessRetry?.cancel();
    final changed = _accessUnanswered != unanswered;
    _accessUnanswered = unanswered;
    if (unanswered) {
      _accessRetry = Timer(Duration(seconds: _accessDelay), refresh);
      _accessDelay = min(_accessDelay * 2, 60);
    } else {
      _accessDelay = 5;
    }
    if (changed) _popup?.accessChanged();
  }

  /// The phone system did not answer on the fax permission yet: Send waits for it.
  bool get accessUnanswered => _provisional && _accessUnanswered;

  /// The fax permission is the server's answer, not the last known yes (#2391).
  bool get accessConfirmed => !_provisional;

  /// The app's preferences; none where a test leaves them out.
  PreferencesStore? _prefs() {
    try {
      return ref.read(preferencesProvider);
    } on Object {
      return null;
    }
  }

  void _remember(PrinterAccess access) {
    final prefs = _prefs();
    if (prefs == null) return;
    if (access.want == true && access.active != null) {
      unawaited(prefs.setString(lastFaxAccessKey, access.active!));
    } else if (access.want == false) {
      unawaited(prefs.remove(lastFaxAccessKey));
    }
  }

  /// The fax window at once after a print started the app, before its printout and before the server
  /// answers: "Receiving the printout", and what it waits for when the app knows no yes (#2391).
  void _showWaiting() {
    if (_popup != null || _waiting != null) return;
    faxPrinterLog('window', kind: 'waiting');
    _sent?.handOver();
    _sent = null;
    final window = _waiting = ref.read(faxPopupFactoryProvider)();
    unawaited(
      window
          .open((action) {
            if (action['action'] == 'close' || action['action'] == 'failed') _closeWaiting();
          })
          .catchError((Object _) => _closeWaiting()),
    );
    _waitingFor();
  }

  void _waitingFor() {
    final window = _waiting;
    if (window == null) return;
    final access = _access;
    window.update(
      waitingPopupState(
        ref,
        account: access.active,
        note: switch (access.want) {
          null => WaitingNote.server,
          true => WaitingNote.none,
          false when access.keep => WaitingNote.signedOut,
          false => WaitingNote.notAllowed,
        },
      ),
    );
  }

  // The waiting window says the phone system said no: it stays until the person closes it
  bool _waitingRefused = false;

  void _closeWaiting({bool evenRefused = true}) {
    if (_waitingRefused && !evenRefused) return;
    final window = _waiting;
    _waiting = null;
    _waitingRefused = false;
    window?.close();
  }

  /// The program held for an install of the app that has not started yet:
  /// paused, its waiting printouts let go ([confirmQuit] with stop false).
  PrinterLink? _quitHeld;

  /// [finishQuit] stopped the program, and the app has not ended yet.
  bool _quitStopped = false;

  /// Asks about waiting printouts and pauses the printer for the app's end.
  /// With [stop], the program then stops; without it, it stays paused until
  /// [finishQuit] stops it or [cancelQuit] lets it go on (an install that
  /// could not start).
  Future<bool> confirmQuit(Future<bool> Function(int? count) ask, {bool stop = true}) async {
    final link = _link;
    if (link == null) return ask(state.unlisted ? null : state.count);
    // The program at sign-in keeps its printouts when the app goes: nothing to ask
    if (link.background) {
      // Held only: an install that is cancelled leaves the app its printer
      if (!stop) {
        _quitHeld = link;
        return true;
      }
      faxPrinterLog('let_go', kind: 'quit');
      _exiting = true;
      _link = null;
      unawaited(_events?.cancel());
      await link.stop();
      return true;
    }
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
      if (!stop) {
        _quitHeld = link;
        return true;
      }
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

  /// Stops the program held by [confirmQuit] without stop: the app ends.
  Future<void> finishQuit() async {
    final link = _quitHeld;
    _quitHeld = null;
    if (link == null || _link != link || _disposed) return;
    _exiting = true;
    _quitStopped = true;
    _forgetLink();
    await link.stop();
  }

  /// The app does not end after all: the held program takes printouts
  /// again, and one that [finishQuit] stopped already starts anew.
  Future<void> cancelQuit() async {
    final link = _quitHeld;
    _quitHeld = null;
    if (link != null) {
      if (!link.background) await _resume(link);
      return;
    }
    if (!_quitStopped || _disposed) return;
    _quitStopped = false;
    _exiting = false;
    // Kept after a sign-out, with printouts still being fetched from it: that starts over, as at the app's start
    if (_draining != null) {
      _endDrain();
      _status = const PrinterStatus('off');
    }
    await _run(() => _apply(admin: false));
  }

  /// Nothing of the program that was is left: the next one starts as at the app's start.
  void _forgetLink() {
    _link = null;
    _jobs = null;
    _offerOnly.clear();
    _boundaryNeeded = false;
    _recoverList = false;
    _listFailed = false;
    _disconnected = false;
    _queue = PrintoutQueue();
    unawaited(_events?.cancel());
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
      } on PrinterElsewhere catch (error) {
        _status = PrinterStatus('elsewhere', name: error.host);
      } on PrinterPortTaken {
        if (_status.state != 'port-taken') _notice = (reason: 'port-taken', max: null);
        _status = const PrinterStatus('port-taken');
      } on Object catch (error) {
        final reason = error is PrinterStoreFailure ? 'storage' : 'failed';
        faxPrinterLog('error', kind: errorFields(error)['code'] as String?, state: reason);
        // Said when it begins: the check every ten minutes would bring the window out of the tray each time
        if (_status.state != reason) _notice = (reason: reason, max: null);
        _status = PrinterStatus(reason);
      } finally {
        _busy = false;
        _publish();
      }
    });
  }

  void _publish() {
    if (_disposed) return;
    final popup = _popup;
    if (popup != null && popup.attached && popup.id != _queue.held) popup.close();
    _popup?.another(_queue.next != null);
    state = PrinterView(
      status: _resumeRetry == null ? _status : const PrinterStatus('failed'),
      waiting: _queue.waiting,
      outstanding: _queue.outstanding,
      since: _queue.since,
      held: _queue.held,
      bufferedCount: _buffered?.count,
      unlisted: _confirmedRevision != _listRevision,
      canJoin: _queue.next != null,
      canOpen: _access.active != null && _popup == null,
      busy: _busy,
      notice: _notice,
      backgroundElevated: _link?.backgroundElevated ?? false,
      background: _link?.background ?? false,
    );
  }

  void dismiss() {
    _notice = null;
    _publish();
  }

  void popupFailed() {
    _notice = (reason: 'failed', max: null);
    _publish();
  }

  Future<void> _apply({required bool admin}) async {
    if (_exiting) return;
    final access = _access;
    final want = access.want;
    if (want == null) {
      // No answer from the phone system: a program that runs keeps its state, and its prints show
      if (_status.state != 'kept' && _link == null) _status = const PrinterStatus('offline');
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
        faxPrinterLog('start', kind: 'none');
        _removed = true;
        _status = const PrinterStatus('off');
        return;
      }
      faxPrinterLog('start', kind: started.background ? 'background' : 'own');
      _otherBuild = false;
      _link = started;
      // Whether the program at sign-in is another build: known once this build's copy is hashed, off the
      // printer's start (#2401); after the printer's next event, one that holds nothing makes way for this build's
      final version = started.background ? ref.read(backgroundPrinterProvider)()?.version() : null;
      if (version != null && started.version.isNotEmpty) {
        unawaited(
          version.then((own) {
            if (_disposed || _link != started || own.isEmpty || own == started.version) return;
            _otherBuild = true;
            faxPrinterLog('start', kind: 'other_build');
          }),
        );
      }
      // The program knows the setting from its own start only at sign-in; each link hears it
      unawaited(_tellPreviewReady(started));
      // Printouts the program before held when the app went away without a decision: said once, by count
      if (started.lost > 0) _notice = (reason: 'lost', max: started.lost);
      _activating = true;
      _buffered = null;
      _removed = false;
      _queue = PrintoutQueue(registered: started.registered, waiting: started.waiting);
      _events = started.events.listen((event) {
        if (event.type != 'printouts') faxPrinterLog('event', kind: event.type);
        // The first page's preview goes to the fax window at once, not after what waits in the queue (#2401)
        final popup = _popup;
        if (popup != null && event.jobs?.any((job) => job.id == popup.id && job.preview) == true) popup.firstPage();
        final arrival = _arrival;
        if (event.type == 'printouts') _markUnlisted();
        unawaited(_run(() => _event(started, event, arrival)));
      }, onDone: () => unawaited(_run(() => _lost(started))));
    }
    final link = _link!;
    if (access != _access) return;
    if (access.active != null && _boundaryNeeded) {
      await _markEarlierJobs(link);
      if (access != _access || _boundaryNeeded) return;
    }
    final before = _status.state;
    if (before == 'kept' && want) _queue.expectWaiting(null);
    _endDrain();
    _status = await link.apply(want: want, admin: admin && _status.supportsAdmin, keep: !want && access.keep && !admin);
    if (_status.state != before) faxPrinterLog('status', state: _status.state);
    // Nobody has read yet why it did not work, and now it does
    if (_status.state == 'ready' && before != 'ready' && _notice?.reason == before) _notice = null;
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
    if (before != _status.state &&
        const {'stuck', 'needs-admin', 'no-spooler', 'failed', 'port-taken', 'set-up-again'}.contains(_status.state)) {
      _notice = (reason: _status.state, max: null);
    }
    // The printer from before waits for the administrator's move (P140b): said once, ever; after that
    // Settings has the row and its action
    if (_status.state == 'ready' && _status.move && !admin && await _tellMoveOnce()) {
      _notice = (reason: 'move', max: null);
    }
    // A printer others may print to waits for an administrator's step (P146b): said once when it comes
    // up, in Settings while it lasts; said again only once it was ready in between
    if (_status.state == 'set-up-again' && !admin && await _tellSetUpAgainOnce()) {
      _notice = (reason: 'set-up-again', max: null);
    } else if (_status.state == 'ready') {
      await _forgetSetUpAgain();
    }
    if (!want && (_status.state == 'off' || _status.state == 'kept')) {
      _removed = _status.state == 'off';
      _draining = _status;
      _buffered = null;
      await _readList(link);
    }
  }

  void _endDrain() {
    _drainRetry?.cancel();
    _drainRetry = null;
    _drainDelay = 1;
    _draining = null;
  }

  void _retryDrain(PrinterLink link) {
    if (_disposed || _draining == null || link != _link || _drainRetry != null) return;
    _drainRetry = Timer(Duration(seconds: _drainDelay), () {
      _drainRetry = null;
      unawaited(
        _run(() async {
          if (_draining != null && link == _link) await _readList(link);
        }),
      );
    });
    if (_drainDelay < 32) _drainDelay *= 2;
  }

  Future<void> _drained(PrinterLink link, PrintoutList snapshot) async {
    final paused = _draining;
    if (paused == null || link != _link || _access.want == true) return;
    _status = paused;
    _drainRetry?.cancel();
    _drainRetry = null;
    if (snapshot.items.isNotEmpty || snapshot.pending != 0) return;
    _endDrain();
    _forgetLink();
    await link.stop();
    // The printer is out, or on Windows kept with nothing in it: its start at sign-in goes with it. On Linux
    // and macOS a kept queue keeps its program on its port (P145, P149)
    if (link.background && !(ref.read(faxKeepsPortProvider) && paused.state == 'kept')) {
      await ref.read(backgroundPrinterProvider)()?.off();
    }
  }

  static const _moveAskedKey = 'desktop.fax_printer.move_asked';

  /// True the first time only.
  Future<bool> _tellMoveOnce() async {
    final prefs = ref.read(preferencesProvider);
    try {
      if (await prefs.getString(_moveAskedKey) != null) return false;
      await prefs.setString(_moveAskedKey, '1');
      return true;
    } on Object {
      return false;
    }
  }

  static const _setUpAgainToldKey = 'desktop.fax_printer.set_up_again_told';

  Future<bool> _tellSetUpAgainOnce() async {
    final prefs = ref.read(preferencesProvider);
    try {
      if (await prefs.getString(_setUpAgainToldKey) != null) return false;
      await prefs.setString(_setUpAgainToldKey, '1');
      return true;
    } on Object {
      return false;
    }
  }

  Future<void> _forgetSetUpAgain() async {
    try {
      await ref.read(preferencesProvider).remove(_setUpAgainToldKey);
    } on Object {
      // Said once more the next time
    }
  }

  /// The setting "Open NeoPBX when something is printed" changed. On Linux
  /// and macOS the program at sign-in stays and only stops or starts
  /// opening the app (P149); on Windows the app changes program once
  /// nothing waits, and not before.
  /// "Keep the fax preview ready" changed: the program hears it at once.
  Future<void> previewReadyChanged() async {
    final link = _link;
    if (link != null) await _tellPreviewReady(link);
  }

  Future<void> _tellPreviewReady(PrinterLink link) async {
    try {
      await link.setPreviewReady((await ref.read(desktopSettingsProvider.future)).faxPreviewReady);
    } on Object {
      // A program that does not know the setting draws each print as before
    }
  }

  Future<void> backgroundChanged() => _run(() async {
    final link = _link;
    if (link == null || _disposed) return;
    final settings = await ref.read(desktopSettingsProvider.future);
    final keepsPort = ref.read(faxKeepsPortProvider);
    final on = keepsPort ? settings.faxBackground : settings.faxRunsAtSignIn;
    if (keepsPort && link.background) {
      await link.setMode(openApp: on);
      return;
    }
    if (link.background == on || state.mayHavePrintouts || _queue.held != null || state.outstanding > 0) return;
    if (link.background && !await link.quitAgent()) return;
    _link = null;
    _jobs = null;
    _offerOnly.clear();
    _boundaryNeeded = false;
    _queue = PrintoutQueue();
    unawaited(_events?.cancel());
    await link.stop();
    if (!on) await ref.read(backgroundPrinterProvider)()?.off();
    await _apply(admin: false);
  });

  /// The program at sign-in opened the app (its link): what waits comes over.
  Completer<bool>? _wake;

  /// After a print started the app: true once its printout is in the fax
  /// window, false when it cannot be shown there (locked, signed out) or
  /// nothing came within 20 seconds. The main window comes up only then.
  Future<bool> presentedAfterWake() {
    final wake = _wake ??= Completer<bool>();
    return wake.future.timeout(
      const Duration(seconds: 20),
      onTimeout: () {
        if (identical(_wake, wake)) _wake = null;
        // Nothing to show: the main window comes up, and the waiting fax window goes, unless it says no
        _closeWaiting(evenRefused: false);
        return false;
      },
    );
  }

  void _woke(bool presented) {
    final wake = _wake;
    _wake = null;
    if (wake != null && !wake.isCompleted) wake.complete(presented);
    if (!presented) _closeWaiting(evenRefused: false);
  }

  void woken() {
    faxPrinterLog(
      'woken',
      kind: _link == null ? 'none' : (_link!.background ? 'background' : 'own'),
      state: _status.state,
    );
    _showWaiting();
    refresh();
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
    final quiet = _agentGone;
    faxPrinterLog('lost', kind: quiet ? 'quiet' : 'failed');
    _agentGone = false;
    _endDrain();
    _resumeRetry?.cancel();
    _resumeRetry = null;
    _popup?.close();
    _jobs = null;
    _boundaryNeeded = false;
    _offerOnly.clear();
    _link = null;
    _removed = false;
    _confirmedRevision = _listRevision;
    _buffered = null;
    _recoverList = false;
    _listFailed = false;
    _disconnected = false;
    _owners.clear();
    _queue = PrintoutQueue();
    _retry?.cancel();
    if (quiet) {
      // A restart (a new token) or another program on its port: the app reads agent.json again now
      refresh();
      return;
    }
    _status = const PrinterStatus('failed');
    _notice = (reason: 'failed', max: null);
    _retry = Timer(const Duration(seconds: 5), refresh);
  }

  _Arrival get _arrival => (account: _active, generation: _generation);

  bool _fresh(_Arrival arrival) =>
      !_activating && arrival.account != null && arrival == _arrival && _status.state == 'ready';

  Future<void> _markEarlierJobs(PrinterLink link) async {
    final arrival = _arrival;
    try {
      final jobs = await link.jobs();
      _offerOnly.addAll(jobs.map((job) => job.id));
      if (_arrival == arrival) _boundaryNeeded = false;
      _boundaryDelay = 1;
      _retry?.cancel();
    } on Object {
      if (!_disposed && _arrival == arrival) {
        _retry?.cancel();
        _retry = Timer(Duration(seconds: _boundaryDelay), refresh);
        if (_boundaryDelay < 32) _boundaryDelay *= 2;
      }
      rethrow;
    }
  }

  void _reconcile(PrinterLink link, PrinterEvent event, _Arrival arrival, List<PrinterJob> jobs) {
    final previous = _jobs;
    final current = _jobs = {for (final job in jobs) job.id: job};
    if (previous != null) _offerOnly.removeAll(previous.keys.where((id) => !current.containsKey(id)));
    final popup = _popup;
    if (popup != null && !popup.refused && !current.containsKey(popup.id)) {
      if (event.type == 'refused' && event.id == popup.id) {
        popup.refuse(event.reason, event.max);
      } else {
        popup.close();
        _notice = (reason: 'cancelled', max: null);
      }
    }
    // A long printout's first page while the program still draws the rest
    if (popup != null && current[popup.id]?.preview == true) popup.firstPage();
    if (event.replay || _boundaryNeeded || !_fresh(arrival)) {
      _offerOnly.addAll(current.keys);
      return;
    }
    for (final job in jobs) {
      final old = previous?[job.id];
      if (job.state != 'pending' || (old != null && old.state != 'receiving')) continue;
      if (job.offerOnly != false || _offerOnly.contains(job.id)) continue;
      if (_popup != null || _queue.held != null) continue;
      if (!ref.read(canPresentPrintoutProvider)()) {
        _woke(false);
        continue;
      }
      // Each printout is announced once on its way; opening it later goes through _open
      if (_announced.containsKey(job.id)) continue;
      final popup = _announce(link, arrival.account!, job.id, why: 'printed');
      // Its first page may be drawn already when the app first hears of it
      if (job.preview) popup.firstPage();
    }
  }

  FaxPopupSession _announce(PrinterLink link, String account, String id, {required String why}) {
    final times = _announced[id] = (_announced[id] ?? 0) + 1;
    faxPrinterLog('printout', kind: 'announce', state: why, count: times);
    _woke(true);
    // The waiting window becomes this printout's: no hide and show in between
    _waiting?.handOver();
    _waiting = null;
    final popup = FaxPopupSession(ref, this, link, account, id, queued: _jobs?[id]?.queued, name: _jobs?[id]?.name, () {
      _popup = null;
      if (_queue.held == null && !_disposed) scheduleMicrotask(_publish);
    });
    _popup = popup;
    // One window: the printout takes it from the fax sent before
    _sent?.handOver();
    _sent = null;
    popup.open();
    return popup;
  }

  Future<void> _event(PrinterLink link, PrinterEvent event, _Arrival arrival) async {
    if (_link != link) return;
    if (event.jobs case final jobs?) {
      final previous = _jobs;
      _reconcile(link, event, arrival, jobs);
      if (event.type == 'printouts' &&
          _draining == null &&
          !event.replay &&
          !_recoverList &&
          !jobs.any((job) => job.state == 'listed') &&
          previous?.values.any((job) => job.state == 'listed') != true) {
        _confirmedRevision = _listRevision;
        return;
      }
    }
    switch (event.type) {
      case 'refused':
        if (event.id == null || event.id != _popup?.id) {
          _notice = (reason: event.reason ?? 'unreadable', max: event.max);
        }
        if (event.jobs != null || _draining != null) await _deliver(link, arrival);
      case 'ended':
        // The program at sign-in no longer proves itself: the app lets go and finds it again
        _agentGone = true;
      case 'disconnected':
        _disconnected = true;
        _recoverList = true;
        _notice = (reason: 'failed', max: null);
      case 'printouts':
        _disconnected = false;
        if (_access.keep && arrival.generation != _generation) return;
        await _deliver(link, arrival);
        await _renewWhenIdle(link);
    }
  }

  /// Replaces a program at sign-in of another build once it holds no printout, none waits to be listed and
  /// none is open (#1996): it quits, and the app starts its own build's copy (the next start finds no program).
  Future<void> _renewWhenIdle(PrinterLink link) async {
    if (!_otherBuild || link != _link || _popup != null || _queue.held != null) return;
    if (_queue.outstanding > 0 || _queue.waiting.isNotEmpty || (_jobs?.isNotEmpty ?? false)) return;
    if (_confirmedRevision != _listRevision) return;
    if (!await link.quitAgent()) return;
    faxPrinterLog('renew', kind: 'other_build');
    _otherBuild = false;
    _agentGone = true;
  }

  void _markUnlisted() {
    _listRevision++;
    _publish();
  }

  /// The first printout on Windows: the program starts at the next sign-in
  /// of the person. The one that runs now holds the printout and stays.
  Future<void> _used() async {
    try {
      if (!await ref.read(desktopSettingsProvider.notifier).faxPrinterUsed() || _disposed) return;
      if ((await ref.read(desktopSettingsProvider.future)).faxRunsAtSignIn) {
        ref.read(backgroundPrinterProvider)()?.enter();
      }
    } on Object {
      // The settings could not be kept: the next printout tries again
    }
  }

  Future<List<Printout>> _readList(PrinterLink link, {_Arrival? arrival}) async {
    _markUnlisted();
    final revision = _listRevision;
    final List<Printout> items;
    final PrintoutList snapshot;
    try {
      snapshot = await link.printouts();
      final listed = snapshot.items;
      final jobs = _jobs;
      items = _draining == null && arrival != null && jobs != null
          ? listed.where((item) => jobs[item.id]?.state == 'listed').toList()
          : listed;
    } on Object {
      _recoverList = true;
      _listFailed = true;
      _retryDrain(link);
      rethrow;
    }
    if (_disposed) return items;
    if (_listFailed) {
      // The list works again (a reconnect, a later event): the state the failure left is not the printer's
      _listFailed = false;
      if (_status.state == 'failed') {
        try {
          _status = await link.status();
        } on Object {
          // Stays failed; Retry or the next look tries again
        }
      }
    }
    _confirmedRevision = revision;
    if (items.isNotEmpty) unawaited(_used());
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
      canOpen:
          fresh && _jobs == null && _popup == null && (_queue.held != null || ref.read(canPresentPrintoutProvider)()),
      activeSince: _activeSince,
    );
    _recoverList = _disconnected;
    if (revision == _listRevision) await _drained(link, snapshot);
    return items;
  }

  Future<void> _deliver(PrinterLink link, _Arrival arrival) async {
    await _readList(link, arrival: arrival);
    if (_fresh(arrival)) await _open(asked: false);
  }

  String? get _active {
    if (_disposed) return null;
    // Until the phone system answers, the last known yes names the system prints are for (#2391)
    if (_provisional) return _access.active;
    final current = ref.read(printerAccessProvider);
    // While it checks again, the system it had stays the one prints are for
    return current.value?.active;
  }

  Future<void> take() => _run(() => _open(asked: true));

  Future<void> _finish(PrinterLink link, String id, Object owner, _Arrival arrival, PrintoutAction action) async {
    faxPrinterLog('printout', kind: action.name, state: link == _link ? 'current' : 'old');
    if (link != _link) return;
    if (action == PrintoutAction.dismissedAfterSend) {
      if (_fresh(arrival)) await _open(asked: false);
      return;
    }
    // A fax that went out removes its printout, also one closed back into
    // Fax and opened again since (another owner), but never one whose pages
    // changed (no owner) or that a draft holds now.
    bool stale() {
      final current = _owners[id];
      return current != owner && (current == null || action != PrintoutAction.sent || _queue.held == id);
    }

    if (stale()) return;
    if (action == PrintoutAction.detached) {
      if (_queue.held == id) _queue.leave();
      return;
    }
    if (_queue.held != id) {
      if (action != PrintoutAction.sent) return;
      await _readList(link);
      if (stale()) return;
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
    await _renewWhenIdle(link);
  }

  Future<void> _open({required bool asked}) async {
    final arrival = _arrival;
    final account = arrival.account;
    final link = _link;
    if (account == null || link == null) return;
    if (!ref.read(canPresentPrintoutProvider)()) {
      _woke(false);
      return;
    }
    final pending = _popup;
    if (pending != null && (pending.attached || pending.refused || _jobs?[pending.id]?.state != 'listed')) return;
    final item = _queue.take(asked: asked, reserved: pending?.id);
    if (item == null) return;
    if (pending != null && item.offerOnly == true) {
      _queue.leave();
      pending.close();
      return;
    }
    _queue.pause();
    final owner = _owners[item.id] = Object();
    final popup = pending ?? _announce(link, account, item.id, why: asked ? 'asked' : 'listed');
    popup.attach(item, (action) {
      if (_disposed) return;
      final finished = _arrival;
      unawaited(_run(() => _finish(link, item.id, owner, finished, action)));
    });
  }

  Future<FaxDocument?> join(String id, int maxPages) async {
    FaxDocument? document;
    await _run(() async {
      final account = _active;
      final next = _queue.next;
      if (account == null || _queue.held != id || next == null) return;
      if (_queue.current!.pages + next.pages > maxPages) {
        if (_popup == null) _notice = (reason: 'too_many_pages', max: maxPages);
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
    await _renewWhenIdle(link);
  });
}

/// One line of the app's log about the fax printer (#1978): what the app did with it.
void faxPrinterLog(String step, {String? kind, String? state, int? count, int? ms}) =>
    appLog?.log('fax_printer', {'step': step, 'kind': kind, 'state': state, 'count': count, 'ms': ms});
