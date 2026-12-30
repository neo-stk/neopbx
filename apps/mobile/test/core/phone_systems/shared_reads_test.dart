import 'dart:async';

import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/core/api/api_caller.dart';
import 'package:neopbx/core/phone_systems/connection.dart';

/// Answers each request when the test says so.
class _Server implements ApiCaller {
  final sent = <String>[];
  final answers = <Completer<Object?>>[];

  @override
  Future<Object?> json(
    String method,
    String path, {
    Map<String, String>? query,
    Object? body,
    bool raw = false,
    Map<String, String> headers = const {},
  }) {
    sent.add('$method $path${query == null ? '' : ' $query'}');
    answers.add(Completer<Object?>());
    return answers.last.future;
  }

  @override
  dynamic noSuchMethod(Invocation invocation) => super.noSuchMethod(invocation);
}

void main() {
  late _Server server;
  late DateTime now;
  late SharedReadsCaller reads;
  setUp(() {
    server = _Server();
    now = DateTime.utc(2026, 12, 30, 8);
    reads = SharedReadsCaller(server, clock: () => now);
  });

  Future<Object?> get(String path, [Map<String, String>? query]) => reads.json('GET', path, query: query);

  test('equal reads at the same time go out once, others on their own (#3486)', () async {
    final all = [
      get('/api/faxes', {'box_id': '1'}),
      get('/api/faxes', {'box_id': '1'}),
    ];
    unawaited(get('/api/faxes', {'box_id': '2'}));
    expect(server.sent, ['GET /api/faxes {box_id: 1}', 'GET /api/faxes {box_id: 2}']);
    server.answers.first.complete('answer');
    expect(await Future.wait(all), ['answer', 'answer']);
    // Answered: asked anew
    unawaited(get('/api/faxes', {'box_id': '1'}));
    expect(server.sent, hasLength(3));
  });

  test('a read never joins one from before a write, a live event or another network', () async {
    unawaited(get('/api/me/status'));
    final write = reads.json('PUT', '/api/me/status', body: const {'status': 'away'});
    unawaited(get('/api/me/status'));
    expect(server.sent, hasLength(3), reason: 'the first one was sent before the write');
    server.answers[1].complete(null);
    await write;
    unawaited(get('/api/me/status'));
    expect(server.sent, hasLength(4), reason: 'the second one was sent before the write was done');
    reads.changed();
    unawaited(get('/api/me/status'));
    expect(server.sent, hasLength(5));
    // The phone's sign-in changes nothing
    unawaited(reads.json('POST', '/api/app/sip-credentials'));
    unawaited(get('/api/me/status'));
    expect(server.sent, hasLength(6));
  });

  test('the running calls are read anew each time: they change without a live event', () {
    unawaited(get('/api/me/calls'));
    unawaited(get('/api/me/calls'));
    expect(server.sent, hasLength(2));
  });

  test('a read that hangs takes others along for five seconds only', () {
    unawaited(get('/api/presence'));
    now = now.add(const Duration(milliseconds: 4900));
    unawaited(get('/api/presence'));
    expect(server.sent, hasLength(1));
    now = now.add(const Duration(milliseconds: 200));
    unawaited(get('/api/presence'));
    expect(server.sent, hasLength(2));
  });

  test('who the person is counts for two seconds after the answer, a refusal for nobody after it', () async {
    final first = get('/api/webcaller/me');
    server.answers[0].complete('me');
    await first;
    now = now.add(const Duration(milliseconds: 1900));
    expect(await get('/api/webcaller/me'), 'me');
    expect(server.sent, hasLength(1));
    now = now.add(const Duration(milliseconds: 200));
    final refused = [get('/api/webcaller/me'), get('/api/webcaller/me')];
    for (final r in refused) {
      unawaited(expectLater(r, throwsStateError));
    }
    server.answers[1].completeError(StateError('refused'));
    await pumpEventQueue();
    unawaited(get('/api/webcaller/me'));
    expect(server.sent, hasLength(3));
  });
}
