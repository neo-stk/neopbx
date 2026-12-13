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

typedef PrinterEvent = ({String type, String? reason, int? max});
typedef PrinterWaiting = ({int count, DateTime? since});

PrinterWaiting? printerWaiting(Object? value) {
  if (value is! Map<String, Object?>) return null;
  final count = value['count'];
  if (count is! int || count < 0) return null;
  final since = value['since'];
  return (count: count, since: since is String ? DateTime.tryParse(since)?.toLocal() : null);
}

class PrinterStatus {
  const PrinterStatus(this.state, {this.name, this.message, this.waiting});

  final String state;
  final String? name;
  final String? message;
  final PrinterWaiting? waiting;
}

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
  const Printout(this.id, this.name, this.pages, this.received, {this.offerOnly = false});

  factory Printout.fromJson(Map<String, Object?> value) {
    final id = value['id'] as String;
    if (!RegExp(r'^[a-f0-9]{16}$').hasMatch(id)) throw const PrinterFailure();
    final leaf = (value['name'] as String).split(RegExp(r'[/\\]')).last;
    final name = leaf.replaceAll(RegExp(r'[\x00-\x1f\x7f"]|\.tiff?$', caseSensitive: false), '').trim();
    return Printout(
      id,
      '${name.isEmpty ? 'NeoPBX Fax' : name}.tif',
      value['pages'] as int,
      DateTime.parse(value['received_at'] as String).toLocal(),
      offerOnly: value['offer_only'] == true,
    );
  }

  final String id;
  final String name;
  final int pages;
  final DateTime received;
  final bool offerOnly;
}

class PrinterFailure implements Exception {
  const PrinterFailure();
}

abstract interface class PrinterLink {
  bool get registered;
  PrinterWaiting? get waiting;
  Stream<PrinterEvent> get events;
  Future<PrinterStatus> status();
  Future<PrinterStatus> apply({required bool want, required bool admin, required bool keep});
  Future<List<Printout>> printouts();
  Future<Uint8List> pages(String id);
  Future<void> join(String id, int maxPages);
  Future<void> delete(String id);
  Future<void> stop();
}

class LocalPrinter implements PrinterLink {
  LocalPrinter._(this._child, this._port, this._token, this.registered, this.waiting, this._handshake) {
    unawaited(
      _child.exitCode.then((_) {
        _ended = true;
        _http.close(force: true);
      }),
    );
  }

  static Future<LocalPrinter> start({
    required String folder,
    required String directory,
    required String? country,
    required PrinterHandshake handshake,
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
      final line = await child.stdout
          .transform(utf8.decoder)
          .transform(const LineSplitter())
          .first
          .timeout(const Duration(seconds: 15));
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
        hello['registered'] == true,
        printerWaiting(hello['waiting']),
        handshake,
      );
    } on Object catch (error) {
      if (child != null) await _close(child);
      if (error is PrinterStoreFailure) rethrow;
      throw const PrinterFailure();
    }
  }

  final Process _child;
  final int _port;
  final String _token;
  final PrinterHandshake _handshake;
  @override
  final bool registered;
  @override
  final PrinterWaiting? waiting;
  final _http = HttpClient()
    ..connectionTimeout = const Duration(seconds: 5)
    ..findProxy = (_) => 'DIRECT';
  bool _ended = false;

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
    _http.close(force: true);
    await _close(_child);
  }

  Future<HttpClientResponse> _request(String path, {String method = 'GET', Map<String, bool>? body}) async {
    if (path != 'events') await _handshake.save();
    final request = await _http.openUrl(method, Uri.parse('http://127.0.0.1:$_port/app/$path'));
    request.followRedirects = false;
    request.headers.set(HttpHeaders.authorizationHeader, 'Bearer $_token');
    if (body != null) {
      request.headers.contentType = ContentType.json;
      request.write(jsonEncode(body));
    }
    final response = await request.close().timeout(
      body?['admin'] == true ? const Duration(minutes: 6) : const Duration(seconds: 45),
    );
    if (response.statusCode < 200 || response.statusCode >= 300) {
      await response.drain<void>();
      throw const PrinterFailure();
    }
    return response;
  }

  Future<Object?> _json(String path, {Map<String, bool>? body}) async {
    final response = await _request(path, method: body == null ? 'GET' : 'POST', body: body);
    return jsonDecode(await response.transform(utf8.decoder).join());
  }

  @override
  Stream<PrinterEvent> get events async* {
    while (!_ended) {
      try {
        final response = await _request('events');
        await for (final line in response.transform(utf8.decoder).transform(const LineSplitter())) {
          if (!line.startsWith('data:')) continue;
          final event = jsonDecode(line.substring(5)) as Map<String, Object?>;
          yield (type: event['type'] as String, reason: event['reason'] as String?, max: event['max'] as int?);
        }
      } on Object {
        if (_ended) return;
      }
      if (!_ended) {
        yield (type: 'disconnected', reason: null, max: null);
        await Future<void>.delayed(const Duration(seconds: 2));
      }
    }
  }

  Future<PrinterStatus> _status([Map<String, bool>? body]) async {
    final reply = await _json('printer', body: body) as Map<String, Object?>;
    if (body != null) await _handshake.accept(reply);
    final message = reply['message'] as String?;
    return PrinterStatus(
      reply['state'] as String,
      name: reply['name'] as String?,
      message: message?.replaceAll(_token, '…').replaceAll(RegExp(r'[A-Za-z0-9_-]{32,}'), '…'),
      waiting: printerWaiting(reply['waiting']),
    );
  }

  @override
  Future<PrinterStatus> status() => _status();

  @override
  Future<PrinterStatus> apply({required bool want, required bool admin, required bool keep}) =>
      _status({'want': want, 'admin': admin, 'keep': keep});

  @override
  Future<List<Printout>> printouts() async => [
    for (final value in await _json('printouts') as List<Object?>) Printout.fromJson(value! as Map<String, Object?>),
  ];

  @override
  Future<Uint8List> pages(String id) async {
    final response = await _request('printouts/$id/fax.tif');
    final bytes = await response.fold(BytesBuilder(copy: false), (buffer, chunk) => buffer..add(chunk));
    if (bytes.isEmpty || response.headers.contentType?.mimeType != 'image/tiff') throw const PrinterFailure();
    return bytes.takeBytes();
  }

  @override
  Future<void> join(String id, int maxPages) async {
    await (await _request('printouts/$id/join?max_pages=$maxPages', method: 'POST')).drain<void>();
  }

  @override
  Future<void> delete(String id) async {
    await (await _request('printouts/$id', method: 'DELETE')).drain<void>();
  }
}
