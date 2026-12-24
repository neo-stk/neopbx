import 'dart:async';
import 'dart:io';
import 'dart:typed_data';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/app/providers.dart';
import 'package:neopbx/core/api/api_caller.dart';
import 'package:neopbx/core/events/live_events.dart';
import 'package:neopbx/core/storage/stores.dart';
import 'package:neopbx/features/desktop/desktop_providers.dart';
import 'package:neopbx/features/desktop/fax_printer/paper_printers.dart';

class _Server implements PaperServer {
  _Server([this.system = 'fernhill']);

  @override
  final String system;
  final waiting = <PaperWork>[];
  final reports = <Map<String, PaperState>>[];
  final removed = <String>[];
  final drop = <String>[];
  final refused = <String>[];
  bool offline = false;
  ApiException? refusal;

  @override
  Future<bool> allowed() async => true;

  @override
  Future<PaperAnswer> report(PaperOffer offer, Map<String, PaperState> jobs) async {
    if (offline) throw StateError('no network');
    if (refusal case final e?) throw e;
    reports.add(jobs);
    waiting.removeWhere((w) => jobs[w.id]?.ended ?? false);
    return (work: [...waiting.where((w) => !jobs.containsKey(w.id))], drop: [...drop], refused: [...refused]);
  }

  @override
  Future<Uint8List> document(String computer, String job) async => Uint8List.fromList([1]);

  @override
  Future<void> remove(String computer) async => removed.add(computer);
}

class _Program implements PaperProgram {
  final printed = <String>[];
  final states = <String, StreamController<PaperState>>{};
  final dropped = <String>[];
  final held = <String>[];

  @override
  Future<PaperOffer> printers() async => (
    computer: 'c1',
    name: 'Front desk',
    printers: const [PaperPrinter(name: 'office', label: 'Office')],
    held: [...held],
  );

  @override
  Future<void> drop(String job) async => dropped.add(job);

  @override
  Stream<PaperState> print(PaperWork work, Uint8List pdf) {
    printed.add(work.id);
    return (states[work.id] = StreamController<PaperState>()).stream;
  }
}

void main() {
  late _Server server;
  late _Program program;
  late StreamController<LiveMessage> live;
  late ProviderContainer container;

  Future<void> settle() async {
    for (var i = 0; i < 30; i++) {
      await Future<void>.delayed(Duration.zero);
    }
  }

  setUp(() async {
    server = _Server();
    program = _Program();
    live = StreamController<LiveMessage>.broadcast();
    container = ProviderContainer(
      overrides: [
        preferencesProvider.overrideWithValue(MemoryPreferencesStore()),
        paperServerProvider.overrideWith((ref) async => server),
        paperProgramProvider.overrideWithValue(program),
        liveEventMessagesProvider.overrideWith((ref) => live.stream),
      ],
    );
    addTearDown(() async {
      container.dispose();
      await live.close();
    });
    container.listen(paperPrintersProvider, (_, _) {});
    await container.read(paperServerProvider.future);
    await container.read(desktopSettingsProvider.future);
    await settle();
  });

  test('off by default: the phone system hears nothing of this computer', () {
    expect(container.read(paperPrintersProvider), isNull);
    expect(server.reports, isEmpty);
  });

  test('a waiting fax is printed once and reported until the phone system has its end', () async {
    await container.read(paperPrintersProvider.notifier).turn(on: true);
    await settle();
    expect(server.reports, hasLength(1));
    server.waiting.add(const PaperWork(id: '7', printer: 'office'));
    live.add(LiveMessage('fax.print_waiting', null, const {'computer': 'c1'}));
    await settle();
    // Asked again before the first page: the job comes again and is not started twice
    await container.read(paperPrintersProvider.notifier).report();
    await settle();
    expect(program.printed, ['7']);
    program.states['7']!.add(const PaperState('printing', 'no_paper'));
    await settle();
    expect(server.reports.last['7']?.reason, 'no_paper');
    // The end is told again after a network gap
    server.offline = true;
    program.states['7']!.add(const PaperState('printed'));
    unawaited(program.states['7']!.close());
    await settle();
    server.offline = false;
    await container.read(paperPrintersProvider.notifier).report();
    await settle();
    expect(server.reports.last['7']?.state, 'printed');
    await container.read(paperPrintersProvider.notifier).report();
    expect(server.reports.last, isEmpty);
    expect(program.printed, ['7']);
  });

  test('switched off, the printers leave the phone system', () async {
    await container.read(paperPrintersProvider.notifier).turn(on: true);
    await settle();
    await container.read(paperPrintersProvider.notifier).turn(on: false);
    await settle();
    expect(server.removed, ['c1']);
    final before = server.reports.length;
    await container.read(paperPrintersProvider.notifier).report();
    expect(server.reports, hasLength(before));
  });

  test('another phone system hears nothing of the printers until somebody turns it on there', () async {
    await container.read(paperPrintersProvider.notifier).turn(on: true);
    server.waiting.add(const PaperWork(id: '7', printer: 'office'));
    await container.read(paperPrintersProvider.notifier).report();
    await settle();
    var ended = false;
    program.states['7']!.onCancel = () => ended = true;
    server = _Server('birch');
    container.invalidate(paperServerProvider);
    await container.read(paperServerProvider.future);
    await settle();
    await container.read(paperPrintersProvider.notifier).report();
    expect(server.reports, isEmpty);
    expect(container.read(paperPrintersProvider), isNull);
    expect(ended, isTrue);
  });

  test('switched off, a fax that waits here for the printer is not printed later', () async {
    await container.read(paperPrintersProvider.notifier).turn(on: true);
    server.waiting.add(const PaperWork(id: '7', printer: 'office'));
    await container.read(paperPrintersProvider.notifier).report();
    await settle();
    var ended = false;
    program.states['7']!.onCancel = () => ended = true;
    program.states['7']!.add(const PaperState('printing', 'stopped'));
    await settle();
    await container.read(paperPrintersProvider.notifier).turn(on: false);
    await settle();
    expect(ended, isTrue);
  });

  test('a fax deleted on the phone system is taken back here', () async {
    await container.read(paperPrintersProvider.notifier).turn(on: true);
    server.waiting.add(const PaperWork(id: '7', printer: 'office'));
    await container.read(paperPrintersProvider.notifier).report();
    await settle();
    var ended = false;
    program.states['7']!.onCancel = () => ended = true;
    program.states['7']!.add(const PaperState('printing', 'no_paper'));
    await settle();
    server.waiting.clear();
    server.drop.add('7');
    await container.read(paperPrintersProvider.notifier).report();
    await settle();
    expect(ended, isTrue);
    expect(program.dropped, contains('7'));
    server.drop.clear();
    await container.read(paperPrintersProvider.notifier).report();
    expect(server.reports.last, isEmpty);
    expect(program.printed, ['7']);
  });

  test('switched off, what an earlier app left with the print system is taken back too', () async {
    await container.read(paperPrintersProvider.notifier).turn(on: true);
    program.held.add('5');
    await container.read(paperPrintersProvider.notifier).turn(on: false);
    await settle();
    expect(program.dropped, ['5']);
  });

  test('it says why the phone system refuses the printers, and which an administrator removed', () async {
    await container.read(paperPrintersProvider.notifier).turn(on: true);
    await settle();
    server.refusal = const ApiException(ApiFailure.refused, status: 403, message: 'You need the permission fax.edit.');
    await container.read(paperPrintersProvider.notifier).report();
    expect(container.read(paperPrintersProvider)?.problem, 'You need the permission fax.edit.');
    // No network says nothing about the printers
    server
      ..refusal = null
      ..offline = true;
    await container.read(paperPrintersProvider.notifier).report();
    expect(container.read(paperPrintersProvider)?.problem, isNotEmpty);
    server
      ..offline = false
      ..refused.add('Office');
    await container.read(paperPrintersProvider.notifier).report();
    expect(container.read(paperPrintersProvider)?.problem, isEmpty);
    expect(container.read(paperPrintersProvider)?.refused, ['Office']);
  });

  // The program says nothing while it waits, and ends all the same
  test('a program that waits is ended', () async {
    final folder = await Directory.systemTemp.createTemp('paper');
    addTearDown(() => folder.delete(recursive: true));
    final script = File('${folder.path}/program')
      ..writeAsStringSync('#!/bin/sh\necho \$\$ > "\$3/pid"\nexec sleep 30\n');
    await Process.run('chmod', ['+x', script.path]);
    final states = LocalPaperProgram(
      script.path,
      folder.path,
    ).print(const PaperWork(id: '7', printer: 'office'), Uint8List(1)).listen((_) {});
    final pid = File('${folder.path}/pid');
    for (var i = 0; i < 200 && !(pid.existsSync() && pid.readAsStringSync().endsWith('\n')); i++) {
      await Future<void>.delayed(const Duration(milliseconds: 20));
    }
    await states.cancel();
    var there = true;
    for (var i = 0; i < 200 && there; i++) {
      await Future<void>.delayed(const Duration(milliseconds: 20));
      there = (await Process.run('kill', ['-0', pid.readAsStringSync().trim()])).exitCode == 0;
    }
    expect(there, isFalse);
  }, skip: Platform.isWindows);
}
