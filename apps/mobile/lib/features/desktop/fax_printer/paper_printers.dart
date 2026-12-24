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

/// This computer with its printers, as the program names it.
typedef PaperOffer = ({String computer, String name, List<PaperPrinter> printers});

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

/// The program that prints.
abstract interface class PaperProgram {
  Future<PaperOffer> printers();

  /// Prints a job, or follows it when it was given before; ends with its end.
  Stream<PaperState> print(PaperWork work, Uint8List pdf);
}

class LocalPaperProgram implements PaperProgram {
  LocalPaperProgram(this.program, this.directory);

  final String program;
  final String directory;

  @override
  Future<PaperOffer> printers() async {
    final r = await Process.run(program, ['paper-printers', '--dir', directory], stdoutEncoding: utf8);
    if (r.exitCode != 0) throw const FileSystemException('paper-printers');
    final j = jsonDecode(r.stdout as String) as Map<String, Object?>;
    return (
      computer: j['computer']! as String,
      name: j['name'] as String? ?? '',
      printers: [
        for (final p in (j['printers'] as List? ?? const []).cast<Map<String, Object?>>())
          PaperPrinter(name: p['name']! as String, label: p['label']! as String, model: p['model'] as String? ?? ''),
      ],
    );
  }

  @override
  Stream<PaperState> print(PaperWork work, Uint8List pdf) {
    Process? process;
    var ended = false;
    late final StreamController<PaperState> out;
    Future<void> run() async {
      try {
        final p = process = await Process.start(program, [
          'paper-print',
          '--dir',
          directory,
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
  /// Which phone system it is.
  String get system;

  /// Whether the person may offer this computer's printers.
  Future<bool> allowed();

  Future<List<PaperWork>> report(PaperOffer offer, Map<String, PaperState> jobs);
  Future<Uint8List> document(String computer, String job);
  Future<void> remove(String computer);
}

class ApiPaperServer implements PaperServer {
  ApiPaperServer(this.system, this._api);

  @override
  final String system;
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
  Future<List<PaperWork>> report(PaperOffer offer, Map<String, PaperState> jobs) async {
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
      }),
    );
    return [
      for (final j in answer.jobs) PaperWork(id: j.id, printer: j.printer, copies: j.copies, twoSided: j.twoSided),
    ];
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
  return connection == null ? null : ApiPaperServer(id, connection.api);
});

/// Whether the switch shows: for who changes the fax settings or edits boxes.
final paperAllowedProvider = FutureProvider<bool>((ref) async {
  if (ref.watch(paperProgramProvider) == null) return false;
  final server = await ref.watch(paperServerProvider.future);
  return server != null && await server.allowed();
});

/// Whether the computer's printers could be read; null while they print nothing for this phone system.
final paperPrintersProvider = NotifierProvider<PaperPrinters, bool?>(PaperPrinters.new);

class PaperPrinters extends Notifier<bool?> {
  static const every = Duration(minutes: 1);

  final _jobs = <String, PaperState>{};
  final _running = <String>{};
  final _ends = <String, void Function()>{};
  Timer? _timer;
  bool _busy = false;
  bool _again = false;
  PaperServer? _server;

  @override
  bool? build() {
    final system = ref.watch(desktopSettingsProvider.select((s) => s.value?.paperPrinters));
    final before = _server?.system;
    _server = ref.watch(paperServerProvider).value;
    final on = system != null && system == _server?.system;
    if (!on || before != system) _endAll();
    ref.onDispose(() => _timer?.cancel());
    if (!on) return null;
    ref.listen(liveEventMessagesProvider, (_, next) {
      final m = next.value;
      if (m != null && (m.type == 'fax.print_waiting' || m.type == 'resync')) unawaited(report());
    });
    _timer = Timer.periodic(every, (_) => unawaited(report()));
    unawaited(Future.microtask(report));
    return true;
  }

  bool get _on {
    if (!ref.mounted) return false;
    final system = ref.read(desktopSettingsProvider).value?.paperPrinters;
    return system != null && system == _server?.system;
  }

  /// Ends what this computer still prints for a phone system it prints for no more: a fax that waits for the
  /// printer would come out whenever the printer is back.
  void _endAll() {
    for (final end in [..._ends.values]) {
      end();
    }
    _jobs.clear();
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
      } while (_again && _on);
    } finally {
      _busy = false;
    }
  }

  Future<void> _reportOnce() async {
    final server = _server;
    final program = ref.read(paperProgramProvider);
    if (server == null || program == null || !_on) return;
    final PaperOffer offer;
    try {
      offer = await program.printers();
    } on Object {
      appLog?.log('fax_printer', {'step': 'paper', 'kind': 'printers_failed'});
      if (ref.mounted) state = false;
      return;
    }
    final told = Map.of(_jobs);
    final List<PaperWork> work;
    try {
      work = await server.report(offer, told);
    } on Object {
      return; // the next minute tries again, and the server counts it as off meanwhile
    }
    if (!_on || !identical(server, _server)) return;
    state = true;
    // The server has their end: it asks for them no more
    for (final e in told.entries) {
      if (e.value.ended && !work.any((w) => w.id == e.key)) _jobs.remove(e.key);
    }
    for (final w in work) {
      if (_running.add(w.id)) unawaited(_print(server, program, offer.computer, w));
    }
  }

  Future<void> _print(PaperServer server, PaperProgram program, String computer, PaperWork w) async {
    try {
      final pdf = await server.document(computer, w.id);
      if (!_on || _server?.system != server.system) return;
      final ended = Completer<void>();
      late final StreamSubscription<PaperState> states;
      void end() {
        unawaited(states.cancel());
        if (!ended.isCompleted) ended.complete();
      }

      states = program
          .print(w, pdf)
          .listen(
            (s) {
              if (!ref.mounted) return end();
              _jobs[w.id] = s;
              unawaited(report());
            },
            onError: (Object e) => ended.isCompleted ? null : ended.completeError(e),
            onDone: () => ended.isCompleted ? null : ended.complete(),
          );
      _ends[w.id] = end;
      await ended.future;
      // The program ended without an end: the server hands the job out again
      if (!(_jobs[w.id]?.ended ?? false)) _jobs.remove(w.id);
    } on Object {
      if (!(_jobs[w.id]?.ended ?? false)) _jobs.remove(w.id);
      appLog?.log('fax_printer', {'step': 'paper', 'kind': 'print_failed'});
    } finally {
      _ends.remove(w.id);
      _running.remove(w.id);
    }
  }

  /// Turns it on or off; off takes the printers out of the phone system.
  Future<void> turn({required bool on}) async {
    final server = _server ?? await ref.read(paperServerProvider.future);
    if (on && server == null) return;
    await ref.read(desktopSettingsProvider.notifier).setPaperPrinters(on ? server!.system : null);
    if (on || server == null) return;
    try {
      final offer = await ref.read(paperProgramProvider)?.printers();
      if (offer != null) await server.remove(offer.computer);
    } on Object {
      // They count as off in three minutes, and an administrator can delete them
    }
  }
}
