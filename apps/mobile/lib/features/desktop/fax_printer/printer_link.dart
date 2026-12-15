import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:typed_data';

import 'package:flutter/foundation.dart';

import '../../../core/platform/desktop_platform.dart';
import '../../../core/storage/stores.dart';

String? printerDirectory({Map<String, String>? environment, TargetPlatform? platform}) {
  final target = platform ?? defaultTargetPlatform;
  final env = environment ?? Platform.environment;
  if (target == TargetPlatform.windows) {
    final roaming = env['APPDATA'];
    return roaming == null || roaming.isEmpty ? null : '$roaming\\NeoPBX\\fax-printer';
  }
  final home = desktopAppDirectory(environment: env, platform: target);
  return home == null ? null : '$home/fax-printer';
}

const _letter = {'US', 'CA', 'MX', 'PH', 'CL', 'CO', 'VE', 'GT', 'CR', 'PA', 'DO', 'PR', 'SV', 'NI', 'HN', 'BZ'};

class PrinterJob {
  const PrinterJob(this.id, this.state, {this.offerOnly});

  final String id;
  final String state;
  final bool? offerOnly;

  static List<PrinterJob> parse(List<Object?> values) => [
    for (final job in values.cast<Map<String, Object?>>())
      PrinterJob(job['id']! as String, job['state']! as String, offerOnly: job['offer_only'] as bool?),
  ];
}

class PrinterEvent {
  const PrinterEvent(this.type, {this.id, this.reason, this.max, this.jobs, this.replay = false});

  factory PrinterEvent.fromJson(Map<String, Object?> event) => PrinterEvent(
    event['type']! as String,
    id: event['id'] as String?,
    reason: event['reason'] as String?,
    max: event['max'] as int?,
    replay: event['replay'] == true,
    jobs: event['jobs'] == null ? null : PrinterJob.parse(event['jobs']! as List<Object?>),
  );

  final String type;
  final String? id;
  final String? reason;
  final int? max;
  final bool replay;
  final List<PrinterJob>? jobs;
}

typedef PrinterWaiting = ({int count, DateTime? since});
typedef PrintoutList = ({List<Printout> items, int? pending});

PrinterWaiting? printerWaiting(Object? value) {
  if (value is! Map<String, Object?>) return null;
  final count = value['count'];
  if (count is! int || count < 0) return null;
  final since = value['since'];
  return (count: count, since: since is String ? DateTime.tryParse(since)?.toLocal() : null);
}

class PrinterStatus {
  const PrinterStatus(this.state, {this.name, this.message, this.waiting, this.pending, this.move = false});

  final String state;
  final String? name;
  final String? message;
  final PrinterWaiting? waiting;
  final int? pending;

  /// Windows: the printer works and still writes into the earlier folder in
  /// the roaming AppData until an administrator points it at the local one
  /// (P140b); Settings offers Set up the printer for that step.
  final bool move;
  bool get supportsAdmin => defaultTargetPlatform == TargetPlatform.windows || pending != null;
  bool get registrationNotSaved => state == 'failed' && message == 'registration_not_saved';

  /// Windows: the app's data folder is not the one the elevated step takes from the account's profile.
  bool get profileMismatch => state == 'failed' && message == 'profile_mismatch';
}

/// How many printouts the program before this one held when it ended (#1566): 0 when none.
int printerLost(Object? value) => value is int && value > 0 ? value : 0;

class PrinterStoreFailure implements Exception {
  const PrinterStoreFailure();
}

class PrinterHandshake {
  PrinterHandshake(this._store);

  static const _key = 'desktop.fax_printer.secret';
  final SecretStore _store;
  String? _pending;

  Future<void> start(IOSink input) async {
    final String secret;
    try {
      await save();
      secret = await _store.read(_key) ?? '';
    } on Object {
      throw const PrinterStoreFailure();
    }
    input.add(utf8.encode('${jsonEncode({'secret': secret})}\n'));
    await input.flush();
  }

  Future<void> accept(Map<String, Object?> reply) async {
    if (reply['secret_changed'] != true) return;
    _pending = reply['secret'] as String? ?? '';
    await save();
  }

  Future<void> save() async {
    final next = _pending;
    if (next == null) return;
    try {
      if (next.isEmpty) {
        await _store.delete(_key);
      } else {
        await _store.write(_key, next);
      }
      _pending = null;
    } on Object {
      throw const PrinterStoreFailure();
    }
  }
}

class Printout {
  const Printout(this.id, this.name, this.pages, this.received, {this.offerOnly, this.queued});

  factory Printout.fromJson(Map<String, Object?> value) {
    final id = value['id'] as String;
    if (!RegExp(r'^[a-f0-9]{16}$').hasMatch(id)) throw const PrinterFailure();
    final leaf = (value['name'] as String).split(RegExp(r'[/\\]')).last;
    final name = leaf.replaceAll(RegExp(r'[\x00-\x1f\x7f"]|\.tiff?$', caseSensitive: false), '').trim();
    return Printout(
      id,
      '${name.isEmpty ? 'NeoPBX Fax' : name}.tif',
      value['pages'] as int,
      DateTime.tryParse(value['received_at'] as String? ?? '')?.toLocal(),
      offerOnly: value['offer_only'] as bool?,
      queued: DateTime.tryParse(value['queued_at'] as String? ?? '')?.toLocal(),
    );
  }

  final String id;
  final String name;
  final int pages;
  final DateTime? received;
  final bool? offerOnly;
  final DateTime? queued;
}

class PrinterFailure implements Exception {
  const PrinterFailure();
}

class PrinterInterrupted implements Exception {
  const PrinterInterrupted();
}

enum PrinterQuit { pause, resume, discard }

abstract interface class PrinterLink {
  bool get registered;
  PrinterWaiting? get waiting;

  /// Printouts the program before this one held when it ended without a decision.
  int get lost;
  Stream<PrinterEvent> get events;
  Future<PrinterStatus> status();
  Future<int?> quit(PrinterQuit action);
  Future<PrinterStatus> apply({required bool want, required bool admin, required bool keep});
  Future<PrintoutList> printouts();
  Future<List<PrinterJob>> jobs();
  Future<Uint8List> pages(String id);
  Future<Uint8List> preview(String id, int page);
  Future<void> join(String id, int maxPages);
  Future<void> delete(String id);
  void cancelPending();
  Future<void> stop();
}

class LocalPrinter implements PrinterLink {
  LocalPrinter._(
    this._child,
    this._port,
    this._token,
    this.registered,
    this.waiting,
    this.lost,
    this._handshake,
    this._timeout,
  ) {
    unawaited(
      _child.exitCode.then((_) {
        _ended = true;
        cancelPending();
        _events?.close(force: true);
      }),
    );
  }

  static Future<LocalPrinter> start({
    required String folder,
    required String directory,
    required String? country,
    required PrinterHandshake handshake,
    Duration timeout = const Duration(seconds: 45),
  }) async {
    final prefix = '$folder${Platform.pathSeparator}';
    final program = '${prefix}neopbx-fax-printer${Platform.isWindows ? '.exe' : ''}';
    Process? child;
    try {
      child = await Process.start(program, [
        'run',
        '--dir',
        directory,
        '--icons',
        '${prefix}fax-printer-icons',
        if (_letter.contains(country)) '--media=letter',
      ]);
      unawaited(child.stderr.drain<void>());
      await handshake.start(child.stdin);
      final line = await _hello(child.stdout).timeout(const Duration(seconds: 15));
      final hello = jsonDecode(line) as Map<String, Object?>;
      final port = hello['port'] as int;
      final token = hello['token'] as String;
      if (port < 1 || port > 65535 || !RegExp(r'^[A-Za-z0-9_-]{32,128}$').hasMatch(token)) {
        throw const PrinterFailure();
      }
      return LocalPrinter._(
        child,
        port,
        token,
        hello['registered'] != false,
        printerWaiting(hello['waiting']),
        printerLost(hello['lost']),
        handshake,
        timeout,
      );
    } on Object catch (error) {
      if (child != null) await _close(child);
      if (error is PrinterStoreFailure) rethrow;
      throw const PrinterFailure();
    }
  }

  static Future<String> _hello(Stream<List<int>> output) async {
    final bytes = BytesBuilder();
    await for (final chunk in output) {
      final end = chunk.indexOf(10);
      if (bytes.length + (end < 0 ? chunk.length : end) > 8192) throw const PrinterFailure();
      if (end < 0) {
        bytes.add(chunk);
      } else {
        bytes.add(chunk.sublist(0, end));
        return utf8.decode(bytes.takeBytes());
      }
    }
    throw const PrinterFailure();
  }

  final Process _child;
  final int _port;
  final String _token;
  final PrinterHandshake _handshake;
  @override
  final bool registered;
  @override
  final PrinterWaiting? waiting;
  @override
  final int lost;
  final Duration _timeout;
  final _pending = <Completer<Never>>{};
  HttpClient? _events;
  bool _ended = false;
  bool? _supportsQuit;

  HttpClient _client() => HttpClient()
    ..connectionTimeout = const Duration(seconds: 5)
    ..findProxy = (_) => 'DIRECT';

  @override
  void cancelPending() {
    for (final operation in _pending) {
      operation.completeError(const PrinterInterrupted());
    }
    _pending.clear();
  }

  static Future<void> _close(Process child) async {
    try {
      await child.stdin.close();
      await child.exitCode.timeout(const Duration(seconds: 8));
    } on Object {
      child.kill();
    }
  }

  @override
  Future<void> stop() async {
    if (_ended) return;
    _ended = true;
    cancelPending();
    _events?.close(force: true);
    await _close(_child);
  }

  Future<HttpClientResponse> _request(
    HttpClient client,
    String path, {
    String method = 'GET',
    Map<String, Object>? body,
  }) async {
    if (path != 'events' && path != 'quit') await _handshake.save();
    final request = await client.openUrl(method, Uri.parse('http://127.0.0.1:$_port/app/$path'));
    request.followRedirects = false;
    request.headers.set(HttpHeaders.authorizationHeader, 'Bearer $_token');
    if (body != null) {
      request.headers.contentType = ContentType.json;
      request.write(jsonEncode(body));
    }
    final response = await request.close();
    if (path == 'quit' && _supportsQuit == null && response.statusCode == HttpStatus.notFound) return response;
    if (response.statusCode < 200 || response.statusCode >= 300) {
      await response.drain<void>();
      throw const PrinterFailure();
    }
    return response;
  }

  Future<Result> _read<Result>(
    String path,
    Future<Result> Function(HttpClientResponse) consume, {
    String method = 'GET',
    Map<String, bool>? body,
  }) async {
    if (_ended) throw const PrinterFailure();
    final client = _client();
    final pending = Completer<Never>();
    _pending.add(pending);
    final deadline = body?['admin'] == true ? const Duration(minutes: 6) : _timeout;
    try {
      return await Future.any<Result>([
        _request(client, path, method: method, body: body).then(consume),
        pending.future,
      ]).timeout(deadline);
    } finally {
      client.close(force: true);
      _pending.remove(pending);
    }
  }

  Future<Object?> _json(String path, {Map<String, bool>? body}) => _read(
    path,
    (response) async => jsonDecode(await response.transform(utf8.decoder).join()),
    method: body == null ? 'GET' : 'POST',
    body: body,
  );

  @override
  Stream<PrinterEvent> get events async* {
    while (!_ended) {
      final client = _events = _client();
      try {
        final response = await _request(client, 'events').timeout(_timeout);
        final lines = response.transform(utf8.decoder).transform(const LineSplitter());
        await for (final line in lines.timeout(_timeout)) {
          if (!line.startsWith('data:')) continue;
          final event = jsonDecode(line.substring(5)) as Map<String, Object?>;
          yield PrinterEvent.fromJson(event);
        }
      } on Object {
        if (_ended) return;
      } finally {
        client.close(force: true);
        _events = null;
      }
      if (!_ended) {
        yield const PrinterEvent('disconnected');
        await Future<void>.delayed(const Duration(seconds: 2));
      }
    }
  }

  Future<PrinterStatus> _status([Map<String, bool>? body]) async {
    final reply = await _json('printer', body: body) as Map<String, Object?>;
    _supportsQuit = reply['pending'] is int;
    if (body != null) await _handshake.accept(reply);
    final message = reply['message'] as String?;
    return PrinterStatus(
      reply['state'] as String,
      name: reply['name'] as String?,
      message: message?.replaceAll(_token, '…').replaceAll(RegExp(r'[A-Za-z0-9_-]{32,}'), '…'),
      waiting: printerWaiting(reply['waiting']),
      pending: reply['pending'] as int?,
      move: reply['move'] == true,
    );
  }

  @override
  Future<int?> quit(PrinterQuit action) async {
    if (_supportsQuit == false) return null;
    if (_ended) throw const PrinterFailure();
    final client = _client();
    try {
      final response = _request(client, 'quit', method: 'POST', body: {'action': action.name});
      return await response
          .then((reply) async {
            if (reply.statusCode == HttpStatus.notFound) return null;
            final counts = jsonDecode(await reply.transform(utf8.decoder).join()) as Map<String, Object?>;
            final listed = counts['listed'];
            final pending = counts['pending'];
            if (listed is! int || listed < 0 || pending is! int || pending < 0) throw const PrinterFailure();
            _supportsQuit = true;
            return listed + pending;
          })
          .timeout(const Duration(seconds: 3));
    } finally {
      client.close(force: true);
    }
  }

  @override
  Future<PrinterStatus> status() => _status();

  @override
  Future<PrinterStatus> apply({required bool want, required bool admin, required bool keep}) =>
      _status({'want': want, 'admin': admin, 'keep': keep});

  @override
  Future<List<PrinterJob>> jobs() async => PrinterJob.parse(await _json('jobs') as List<Object?>);

  @override
  Future<PrintoutList> printouts() => _read('printouts', (response) async {
    final pending = int.tryParse(response.headers.value('X-NeoPBX-Pending') ?? '');
    if (_supportsQuit == true && (pending == null || pending < 0)) throw const PrinterFailure();
    final values = jsonDecode(await response.transform(utf8.decoder).join()) as List<Object?>;
    return (items: [for (final value in values) Printout.fromJson(value! as Map<String, Object?>)], pending: pending);
  });

  @override
  Future<Uint8List> pages(String id) => _image('printouts/$id/fax.tif', 'image/tiff');

  @override
  Future<Uint8List> preview(String id, int page) => _image('printouts/$id/pages/$page.png', 'image/png');

  Future<Uint8List> _image(String path, String mime) => _read(path, (response) async {
    final bytes = await response.fold(BytesBuilder(copy: false), (buffer, chunk) => buffer..add(chunk));
    if (bytes.isEmpty || response.headers.contentType?.mimeType != mime) throw const PrinterFailure();
    return bytes.takeBytes();
  });

  @override
  Future<void> join(String id, int maxPages) =>
      _read('printouts/$id/join?max_pages=$maxPages', (response) => response.drain<void>(), method: 'POST');

  @override
  Future<void> delete(String id) => _read('printouts/$id', (response) => response.drain<void>(), method: 'DELETE');
}
