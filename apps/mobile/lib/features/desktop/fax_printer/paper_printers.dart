import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:flutter/foundation.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../../app/providers.dart';
import '../../../core/api/api_caller.dart';
import '../../../core/api/generated/neopbx_api.g.dart' as api;
import '../../../core/logging/app_log.dart';
import '../desktop_providers.dart';
import 'printer_link.dart';

// The other direction of the fax printer (docs/fax.md, "Through a computer"):
// this computer's own printers print the faxes a phone system receives. The app
// reports the printers and how its jobs went, and gets what to print; the
// program neopbx-fax-printer writes each job down before it prints it, so a job
// that comes twice is printed once.

/// A printer of this computer.
@immutable
class PaperPrinter {
  const PaperPrinter({required this.name, required this.label, this.model = ''});

  final String name;
  final String label;
  final String model;
}

/// This computer with its printers, as the program names it, and the jobs its journal holds without an end.
typedef PaperOffer = ({String computer, String name, List<PaperPrinter> printers, List<String> held});

/// What the phone system answers: the faxes to print, the jobs to take back, and the printers an administrator
/// removed.
typedef PaperAnswer = ({List<PaperWork> work, List<String> drop, List<String> refused});

/// A fax to print, as the server hands it out.
@immutable
class PaperWork {
  const PaperWork({required this.id, required this.printer, this.copies = 1, this.twoSided = false});

  final String id;
  final String printer;
  final int copies;
  final bool twoSided;
}

/// How far a job is: printing, printed, failed or unsure, and why.
@immutable
class PaperState {
  const PaperState(this.state, [this.reason = '']);

  final String state;
  final String reason;

  bool get ended => state != 'printing';
}

/// The program that prints. Each phone system and account (PaperServer.key) has a journal of its own, so none hears
/// of another's jobs.
abstract interface class PaperProgram {
  Future<PaperOffer> printers(String key);

  /// Prints a job, or follows it when it was given before; ends with its end.
  Stream<PaperState> print(String key, PaperWork work, Uint8List pdf);

  /// Takes a job back that is not printed yet; it is never printed here again.
  Future<void> drop(String key, String job);
}

class LocalPaperProgram implements PaperProgram {
  LocalPaperProgram(this.program, this.directory);

  final String program;
  final String directory;

  @override
  Future<PaperOffer> printers(String key) async {
    final r = await Process.run(program, ['paper-printers', '--dir', directory, '--for', key], stdoutEncoding: utf8);
    if (r.exitCode != 0) throw const FileSystemException('paper-printers');
    final j = jsonDecode(r.stdout as String) as Map<String, Object?>;
    return (
      computer: j['computer']! as String,
      name: j['name'] as String? ?? '',
      printers: [
        for (final p in (j['printers'] as List? ?? const []).cast<Map<String, Object?>>())
          PaperPrinter(name: p['name']! as String, label: p['label']! as String, model: p['model'] as String? ?? ''),
      ],
      held: (j['held'] as List? ?? const []).cast<String>(),
    );
  }

  @override
  Future<void> drop(String key, String job) async {
    final r = await Process.run(program, ['paper-drop', '--dir', directory, '--for', key, '--job', job]);
    if (r.exitCode != 0) throw const FileSystemException('paper-drop');
  }

  @override
  Stream<PaperState> print(String key, PaperWork work, Uint8List pdf) {
    Process? process;
    var ended = false;
    late final StreamController<PaperState> out;
    Future<void> run() async {
      try {
        final p = process = await Process.start(program, [
          'paper-print',
          '--dir',
          directory,
          '--for',
          key,
          '--job',
          work.id,
          '--printer',
          work.printer,
          '--copies',
          '${work.copies}',
          if (work.twoSided) '--two-sided',
        ]);
        if (ended) {
          p.kill();
          return;
        }
        unawaited(p.stderr.drain<void>());
        p.stdin.add(pdf);
        // A program that ended early closes the pipe: its exit says so
        unawaited(p.stdin.close().then<void>((_) {}, onError: (Object _) {}));
        await for (final line in p.stdout.transform(utf8.decoder).transform(const LineSplitter())) {
          if (ended) return;
          final j = jsonDecode(line) as Map<String, Object?>;
          out.add(PaperState(j['state'] as String? ?? '', j['reason'] as String? ?? ''));
        }
      } on Object catch (e) {
        if (!ended) out.addError(e);
      } finally {
        if (!ended) unawaited(out.close());
      }
    }

    out = StreamController<PaperState>(
      onListen: () => unawaited(run()),
      onCancel: () {
        // Also while it waits for the printer and says nothing. Ending it prints nothing twice: what it gave
        // away stands in its journal
        ended = true;
        process?.kill();
      },
    );
    return out.stream;
  }
}

/// The program beside the app; null where the app has no folder for it.
final paperProgramProvider = Provider<PaperProgram?>((ref) {
  final directory = printerDirectory();
  if (directory == null) return null;
  final folder = File(Platform.resolvedExecutable).parent.path;
  return LocalPaperProgram(
    '$folder${Platform.pathSeparator}neopbx-fax-printer${Platform.isWindows ? '.exe' : ''}',
    directory,
  );
});

/// The phone system's side.
abstract interface class PaperServer {
  /// Which phone system it is, and which account there.
  String get key;

  /// Whether the person may offer this computer's printers.
  Future<bool> allowed();

  Future<PaperAnswer> report(PaperOffer offer, Map<String, PaperState> jobs);
  Future<Uint8List> document(String computer, String job);
  Future<void> remove(String computer);
}

class ApiPaperServer implements PaperServer {
  ApiPaperServer(this.key, this._api);

  @override
  final String key;
  final api.NeoPbxApi _api;

  @override
  Future<bool> allowed() async {
    try {
      await _api.listFaxPrinters(limit: 1);
      return true;
    } on ApiException catch (e) {
      if (e.status == 403 || e.status == 404) return false;
      rethrow;
    }
  }

  @override
  Future<PaperAnswer> report(PaperOffer offer, Map<String, PaperState> jobs) async {
    final answer = await _api.reportFaxComputer(
      computer: offer.computer,
      body: api.ReportFaxComputerBody.fromJson({
        'name': offer.name,
        'printers': [
          for (final p in offer.printers) {'name': p.name, 'label': p.label, 'model': p.model},
        ],
        'jobs': [
          for (final e in jobs.entries) {'id': e.key, 'state': e.value.state, 'reason': e.value.reason},
        ],
        'held': offer.held,
      }),
    );
    return (
      work: [
        for (final j in answer.jobs) PaperWork(id: j.id, printer: j.printer, copies: j.copies, twoSided: j.twoSided),
      ],
      drop: answer.drop,
      refused: answer.refused,
    );
  }

  @override
  Future<Uint8List> document(String computer, String job) async {
    final r = await _api.getFaxComputerDocument(computer: computer, job: job);
    if (!r.ok) throw ApiException(ApiFailure.refused, status: r.status);
    return r.body;
  }

  @override
  Future<void> remove(String computer) => _api.removeFaxComputer(computer: computer);
}

/// The active phone system; null without one.
final paperServerProvider = FutureProvider<PaperServer?>((ref) async {
  final systems = await ref.watch(phoneSystemsProvider.future);
  final id = systems.activeId;
  if (id == null) return null;
  final connection = await ref.watch(connectionProvider(id).future);
  if (connection == null) return null;
  // The account's id, not its name: a new account may get the name of a deleted one
  try {
    return ApiPaperServer('$id/${(await connection.api.getBootstrap()).user.id}', connection.api);
  } on Object {
    // Without a network at the start of the computer: asked again until there is one
    final again = Timer(const Duration(seconds: 30), ref.invalidateSelf);
    ref.onDispose(again.cancel);
    return null;
  }
});

/// Whether the switch shows: for who changes the fax settings or edits boxes.
final paperAllowedProvider = FutureProvider<bool>((ref) async {
  if (ref.watch(paperProgramProvider) == null) return false;
  final server = await ref.watch(paperServerProvider.future);
  return server != null && await server.allowed();
});

/// How it goes with this computer's printers.
@immutable
class PaperView {
  const PaperView({this.readable = true, this.problem = '', this.refused = const []});

  /// Whether the program could read the printers.
  final bool readable;

  /// Why the phone system refuses them, in its words; empty for nothing.
  final String problem;

  /// The printers an administrator removed there.
  final List<String> refused;
}

/// Null while the computer's printers print nothing for this phone system.
final paperPrintersProvider = NotifierProvider<PaperPrinters, PaperView?>(PaperPrinters.new);

/// What this computer prints for one phone system and account.
class _Desk {
  _Desk(this.key);

  final String key;
  final jobs = <String, PaperState>{};
  final running = <String>{};
  final ends = <String, void Function()>{};

  /// How often a job could not be fetched or its program ended without an end.
  final misses = <String, int>{};
}

class PaperPrinters extends Notifier<PaperView?> {
  static const every = Duration(minutes: 1);

  /// After how many misses a job is given up, so the faxes behind it get their turn: few when the phone system
  /// refuses it, more when the network or the program may be at fault.
  static const refusals = 3;
  static const failures = 10;

  final _desks = <String, _Desk>{};
  Timer? _timer;
  bool _busy = false;
  bool _again = false;
  PaperServer? _server;

  @override
  PaperView? build() {
    final on = ref.watch(desktopSettingsProvider.select((s) => s.value?.paperPrinters ?? const {}));
    // What prints for another phone system goes on: the person only looks elsewhere
    final server = _server = ref.watch(paperServerProvider).value;
    ref.onDispose(() => _timer?.cancel());
    if (server == null || !on.contains(server.key)) return null;
    ref.listen(liveEventMessagesProvider, (_, next) {
      final m = next.value;
      if (m != null && (m.type == 'fax.print_waiting' || m.type == 'resync')) unawaited(report());
    });
    _timer = Timer.periodic(every, (_) => unawaited(report()));
    unawaited(Future.microtask(report));
    return const PaperView();
  }

  /// Whether this computer prints for a phone system and account.
  bool _prints(String key) =>
      ref.mounted && (ref.read(desktopSettingsProvider).value?.paperPrinters.contains(key) ?? false);

  /// Whether that one is the one the app shows, too.
  bool _shows(String key) => _prints(key) && _server?.key == key;

  Future<void> _drop(PaperProgram program, _Desk desk, String id) async {
    desk.ends[id]?.call();
    desk.jobs.remove(id);
    try {
      await program.drop(desk.key, id);
    } on Object {
      // The journal holds it still, so the next answer names it again
      appLog?.log('fax_printer', {'step': 'paper', 'kind': 'drop_failed'});
    }
  }

  /// Tells the phone system about this computer and prints what it answers.
  Future<void> report() async {
    if (_busy) {
      _again = true;
      return;
    }
    _busy = true;
    try {
      do {
        _again = false;
        await _reportOnce();
      } while (_again && ref.mounted);
    } finally {
      _busy = false;
    }
  }

  Future<void> _reportOnce() async {
    final server = _server;
    final program = ref.read(paperProgramProvider);
    if (server == null || program == null || !_shows(server.key)) return;
    final desk = _desks.putIfAbsent(server.key, () => _Desk(server.key));
    final PaperOffer offer;
    try {
      offer = await program.printers(desk.key);
    } on Object {
      appLog?.log('fax_printer', {'step': 'paper', 'kind': 'printers_failed'});
      if (_shows(desk.key)) state = const PaperView(readable: false);
      return;
    }
    if (!_shows(desk.key)) return;
    final told = Map.of(desk.jobs);
    final PaperAnswer answer;
    try {
      answer = await server.report(offer, told);
    } on ApiException catch (e) {
      // A refusal says why; without a network the next minute tries again
      if (_shows(desk.key) && e.failure == ApiFailure.refused && !e.signedOut) state = PaperView(problem: e.message);
      return;
    } on Object {
      return; // the next minute tries again, and the server counts it as off meanwhile
    }
    if (!_prints(desk.key)) return;
    if (_shows(desk.key)) state = PaperView(refused: answer.refused);
    for (final id in answer.drop) {
      unawaited(_drop(program, desk, id));
    }
    // The server has their end: it asks for them no more
    for (final e in told.entries) {
      if (e.value.ended && !answer.work.any((w) => w.id == e.key)) desk.jobs.remove(e.key);
    }
    desk.misses.removeWhere((id, _) => !answer.work.any((w) => w.id == id) && !desk.running.contains(id));
    for (final w in answer.work) {
      if (desk.running.add(w.id)) unawaited(_print(server, program, desk, offer.computer, w));
    }
  }

  Future<void> _print(PaperServer server, PaperProgram program, _Desk desk, String computer, PaperWork w) async {
    var fetched = false;
    void missed({required bool refused}) {
      if (desk.jobs[w.id]?.ended ?? false) return;
      desk.jobs.remove(w.id);
      final n = desk.misses.update(w.id, (n) => n + 1, ifAbsent: () => 1);
      if (n < (refused ? refusals : failures) || !_prints(desk.key)) return;
      // Given to the program, it may be on paper; never fetched, it is not
      desk.jobs[w.id] = fetched ? const PaperState('unsure') : const PaperState('failed', 'no_document');
      unawaited(report());
    }

    try {
      final pdf = await server.document(computer, w.id);
      if (!_prints(desk.key)) return;
      fetched = true;
      final ended = Completer<bool>();
      late final StreamSubscription<PaperState> states;
      void end() {
        unawaited(states.cancel());
        if (!ended.isCompleted) ended.complete(false);
      }

      states = program
          .print(desk.key, w, pdf)
          .listen(
            (s) {
              if (!ref.mounted) return end();
              desk.jobs[w.id] = s;
              unawaited(report());
            },
            onError: (Object e) => ended.isCompleted ? null : ended.completeError(e),
            onDone: () => ended.isCompleted ? null : ended.complete(true),
          );
      desk.ends[w.id] = end;
      // The program ended without an end: the server hands the job out again
      if (await ended.future) missed(refused: false);
    } on Object catch (e) {
      appLog?.log('fax_printer', {'step': 'paper', 'kind': 'print_failed'});
      final status = e is ApiException && e.failure == ApiFailure.refused ? e.status : 0;
      missed(refused: status >= 400 && status < 500 && status != 401 && status != 429);
    } finally {
      desk.ends.remove(w.id);
      desk.running.remove(w.id);
    }
  }

  /// Turns it on or off for the phone system the app shows and the account there; off takes the printers out of it,
  /// and what still waits here is not printed.
  Future<void> turn({required bool on}) async {
    final server = _server ?? await ref.read(paperServerProvider.future);
    if (server == null) return;
    await ref.read(desktopSettingsProvider.notifier).setPaperPrinters(server.key, on: on);
    if (on) return;
    final program = ref.read(paperProgramProvider);
    if (program == null) return;
    final desk = _desks.remove(server.key) ?? _Desk(server.key);
    final running = [...desk.ends.keys];
    for (final id in running) {
      unawaited(_drop(program, desk, id));
    }
    desk.jobs.clear();
    try {
      final offer = await program.printers(desk.key);
      // Also what an app before this one left with the print system
      for (final id in offer.held.where((id) => !running.contains(id))) {
        unawaited(_drop(program, desk, id));
      }
      await server.remove(offer.computer);
    } on Object {
      // They count as off in three minutes, and an administrator can delete them
    }
  }
}
