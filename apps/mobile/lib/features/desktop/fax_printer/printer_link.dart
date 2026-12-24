import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:isolate';
import 'dart:math';
import 'dart:typed_data';

import 'package:crypto/crypto.dart';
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
  const PrinterJob(this.id, this.state, {this.offerOnly, this.queued, this.name, this.preview = false});

  final String id;
  final String state;
  final bool? offerOnly;

  /// When the job came into the system's print queue (the print), if the program knows
  final DateTime? queued;

  /// The document's name as the printing program gave it, while its pages come in
  final String? name;

  /// Its first page can be shown while the program still draws the rest (#2157)
  final bool preview;

  static List<PrinterJob> parse(List<Object?> values) => [
    for (final job in values.cast<Map<String, Object?>>())
      PrinterJob(
        job['id']! as String,
        job['state']! as String,
        offerOnly: job['offer_only'] as bool?,
        queued: DateTime.tryParse(job['queued_at'] as String? ?? ''),
        name: job['name'] as String?,
        preview: job['preview'] == true,
      ),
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

/// What answers on the port of the program at sign-in does not prove
/// itself (P149): nothing is sent there, and the program at sign-in stays on.
class PrinterPortTaken implements Exception {
  const PrinterPortTaken();
}

/// Another computer of the account runs the printer at sign-in with this
/// folder (a roaming home): the app says which one.
class PrinterElsewhere implements Exception {
  const PrinterElsewhere(this.host);

  final String host;
}

enum PrinterQuit { pause, resume, discard }

abstract interface class PrinterLink {
  bool get registered;

  /// The program runs from the computer's sign-in (#1720) and outlives the
  /// app: its printouts stay with it when the app quits.
  bool get background;

  /// The program could not run from the sign-in because the app runs
  /// elevated; this one ends with the app.
  bool get backgroundElevated;

  /// Ends the program at sign-in when it holds no printout; false when it
  /// holds some. A program that ends with the app: true.
  Future<bool> quitAgent();

  /// The build of the program at sign-in (a hash of the program, from its
  /// agent.json); '' when unknown or for one that ends with the app.
  String get version;

  /// Whether the program still answers: the program at sign-in proves itself
  /// unless its event stream is open (P149); one that does not is let go.
  Future<bool> proven();

  /// Tells the program at sign-in whether a print opens the app (the
  /// setting "Open NeoPBX when something is printed"); nothing for one that
  /// ends with the app.
  Future<void> setMode({required bool openApp});

  /// Tells the program whether a renderer waits loaded for the next print (the setting "Keep the fax preview
  /// ready"); a program from before it answers 404, which changes nothing.
  Future<void> setPreviewReady(bool ready);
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
    this._waiting,
    this._lost,
    this._handshake,
    this._timeout, {
    this.version = '',
  }) {
    final child = _child;
    if (child == null) return;
    unawaited(
      child.exitCode.then((_) {
        _ended = true;
        cancelPending();
        _events?.close(force: true);
      }),
    );
  }

  /// Follows the program that runs from the computer's sign-in for
  /// [directory] (#1720), or null when none does. The token in its
  /// agent.json goes only to a program that first proves it knows it: an
  /// agent.json left behind names a port anything may listen on.
  static Future<LocalPrinter?> attach({
    required String directory,
    required PrinterHandshake handshake,
    Duration timeout = const Duration(seconds: 45),
  }) async {
    final Map<String, Object?> info;
    try {
      info = jsonDecode(
        await File('$directory${Platform.pathSeparator}agent.json').readAsString(),
      ) as Map<String, Object?>;
    } on Object {
      return null;
    }
    final port = info['port'];
    final token = info['token'];
    if (port is! int || port < 1 || port > 65535 || token is! String || token.isEmpty) return null;
    if (!await provesToken(port, token)) return null;
    final link = LocalPrinter._(
      null,
      port,
      token,
      true,
      null,
      0,
      handshake,
      timeout,
      version: info['version'] is String ? info['version']! as String : '',
    );
    link._directory = directory;
    try {
      final reply = await link._json('printer') as Map<String, Object?>;
      link._waitingAtStart = printerWaiting(reply['waiting']);
      link._lostAtStart = printerLost(reply['lost']);
      // The program keeps the count until an app took it
      if (link._lostAtStart > 0) await link._read('lost', (response) => response.drain<void>(), method: 'POST');
    } on Object {
      return null;
    }
    return link;
  }

  /// Asks the program on [port] to prove it knows [token] (an HMAC of a
  /// fresh nonce at /app/proof) before anything is sent with the token.
  static Future<bool> provesToken(int port, String token) async {
    final random = Random.secure();
    final nonce = [for (var i = 0; i < 16; i++) random.nextInt(256).toRadixString(16).padLeft(2, '0')].join();
    final client = HttpClient()
      ..connectionTimeout = const Duration(seconds: 3)
      ..findProxy = (_) => 'DIRECT';
    try {
      final request = await client.getUrl(Uri.parse('http://127.0.0.1:$port/app/proof?nonce=$nonce'));
      request.followRedirects = false;
      final response = await request.close().timeout(const Duration(seconds: 3));
      if (response.statusCode != 200) {
        await response.drain<void>();
        return false;
      }
      final body = await response.transform(utf8.decoder).join().timeout(const Duration(seconds: 3));
      final proof = (jsonDecode(body) as Map<String, Object?>)['proof'];
      final want = Hmac(sha256, utf8.encode(token)).convert(utf8.encode('neopbx-fax-printer proof\n$nonce')).toString();
      if (proof is! String || proof.length != want.length) return false;
      var diff = 0;
      for (var i = 0; i < want.length; i++) {
        diff |= proof.codeUnitAt(i) ^ want.codeUnitAt(i);
      }
      return diff == 0;
    } on Object {
      return false;
    } finally {
      client.close(force: true);
    }
  }

  @override
  Future<bool> proven() async {
    if (_ended) return false;
    if (_child != null || _streaming) return true;
    if (await provesToken(_port, _token)) return true;
    _letGo();
    return false;
  }

  /// Lets go of a program at sign-in that no longer proves itself: nothing of it is used again.
  void _letGo() {
    _gone = true;
    _ended = true;
    _streaming = false;
    cancelPending();
    _events?.close(force: true);
  }

  @override
  Future<void> setPreviewReady(bool ready) =>
      _read('preview', (response) => response.drain<void>(), method: 'POST', body: {'ready': ready});

  @override
  Future<void> setMode({required bool openApp}) async {
    if (_child != null) return;
    await _read('agent/mode', (response) => response.drain<void>(), method: 'POST', body: {'open_app': openApp});
  }

  @override
  Future<bool> quitAgent() async {
    if (_child != null) return true;
    try {
      await _read('agent/quit', (response) => response.drain<void>(), method: 'POST');
    } on PrinterFailure {
      return false;
    }
    await stop();
    for (var i = 0; i < 100; i++) {
      if (!File('$_directory${Platform.pathSeparator}agent.json').existsSync()) return true;
      await Future<void>.delayed(const Duration(milliseconds: 50));
    }
    return false;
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

  final Process? _child;
  final int _port;
  final String _token;
  final PrinterHandshake _handshake;
  @override
  final bool registered;
  final PrinterWaiting? _waiting;
  PrinterWaiting? _waitingAtStart;
  @override
  PrinterWaiting? get waiting => _waiting ?? _waitingAtStart;
  final int _lost;
  int _lostAtStart = 0;
  @override
  int get lost => _lost + _lostAtStart;

  /// The build of the program at sign-in this link follows ('' otherwise).
  @override
  final String version;
  String _directory = '';

  @override
  bool get background => _child == null;
  @override
  bool backgroundElevated = false;

  /// The paper of a country that prints on Letter.
  static bool letter(String? country) => _letter.contains(country);
  final Duration _timeout;
  final _pending = <Completer<Never>>{};
  HttpClient? _events;
  bool _ended = false;

  /// The event stream of the program at sign-in is open: the program answers on its port while it lasts
  bool _streaming = false;

  /// The program at sign-in stopped proving itself: the events end with 'ended'
  bool _gone = false;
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

  /// Stops following the program; one this link started ends with it, the
  /// program at sign-in runs on.
  @override
  Future<void> stop() async {
    if (_ended) return;
    _ended = true;
    cancelPending();
    _events?.close(force: true);
    final child = _child;
    if (child != null) await _close(child);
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
    Map<String, Object>? body,
  }) async {
    if (_ended) throw const PrinterFailure();
    // The program at sign-in proves itself before every use while no event stream of it is open: it may
    // have ended, and another program may answer on its port (P149)
    if (!await proven()) throw const PrinterFailure();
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
      // Before the first request and before each reconnect: once it ended, another program may answer
      // on its port, and nothing is asked of or taken from that one. The app finds the program again.
      if (!await proven()) break;
      final client = _events = _client();
      try {
        final response = await _request(client, 'events').timeout(_timeout);
        if (_child == null) _streaming = true;
        final lines = response.transform(utf8.decoder).transform(const LineSplitter());
        await for (final line in lines.timeout(_timeout)) {
          if (!line.startsWith('data:')) continue;
          final event = jsonDecode(line.substring(5)) as Map<String, Object?>;
          yield PrinterEvent.fromJson(event);
        }
      } on Object {
        if (_ended) break;
      } finally {
        // Unproven from here on: nothing is read from the port until it proves itself again
        _streaming = false;
        client.close(force: true);
        _events = null;
      }
      if (!_ended) {
        yield const PrinterEvent('disconnected');
        await Future<void>.delayed(const Duration(seconds: 2));
      }
    }
    if (_gone) yield const PrinterEvent('ended');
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
    if (_ended || !await proven()) throw const PrinterFailure();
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

enum BackgroundStart { started, elevated, notInstalled, elsewhere, failed }

/// The commands of the fax printer program for its start at the computer's
/// sign-in (#1720, docs/desktop-fax.md): on Linux and macOS the program
/// itself writes the sign-in entry, on Windows the app does. It keeps the
/// queue's secret in the system's key store and refuses to run elevated.
/// What [choosePrinter] needs of the program's sign-in commands.
abstract interface class BackgroundCommands {
  Future<BackgroundStart> on();

  /// The computer that runs the printer at sign-in, after [on] said elsewhere.
  String get elsewhereHost;
  Future<bool> off();

  /// Windows: has the program start at the person's sign-in from now on,
  /// without starting it now.
  void enter();
  Future<String> version();

  /// [version] once it is known, else null: the printer's start does not wait for it (#2401).
  String? knownVersion();
}

/// Which printer program the app uses (#1720, docs/desktop-fax.md): the
/// one at sign-in when it runs; one of another build goes when it holds
/// nothing, else the app follows it still. On Linux and macOS ([keepsPort])
/// the program at sign-in runs whenever the account has a queue, whatever
/// the setting says, and the setting only decides whether a print opens the
/// app (P145, P149); elsewhere the setting decides whether it runs, and one
/// with the setting off goes when it holds nothing. Elevated, or on macOS
/// from outside Applications, the printer ends with the app instead.
Future<PrinterLink?> choosePrinter({
  required bool wanted,
  required bool backgroundOn,
  required bool hasState,
  required BackgroundCommands background,
  required Future<({PrinterLink link, String version})?> Function() attach,
  required Future<PrinterLink> Function({required bool elevated}) start,
  bool keepsPort = false,
}) async {
  final atSignIn = backgroundOn || keepsPort;
  Future<PrinterLink> follow(PrinterLink link) async {
    if (keepsPort) await link.setMode(openApp: backgroundOn);
    return link;
  }

  final attached = await attach();
  if (attached != null) {
    // A program of another build goes when it holds nothing. Its version is not waited for: until it is
    // known the app follows the program, and replaces it once that holds nothing (#2401)
    final own = background.knownVersion() ?? '';
    final replace = !atSignIn || (wanted && own.isNotEmpty && attached.version != own);
    if (!replace || !await attached.link.quitAgent()) return follow(attached.link);
    if (!atSignIn) await background.off();
  }
  if (!wanted && !hasState) return null;
  var elevated = false;
  if (wanted && atSignIn) {
    switch (await background.on()) {
      case BackgroundStart.started:
        final started = await attach();
        if (started != null) return follow(started.link);
        // It runs, and what answers on its port does not prove itself: nothing is sent there, and the
        // program at sign-in stays on (P149)
        throw const PrinterPortTaken();
      case BackgroundStart.elevated:
        elevated = true;
      case BackgroundStart.notInstalled:
        // macOS: the entry comes at a start from Applications
        break;
      case BackgroundStart.elsewhere:
        throw PrinterElsewhere(background.elsewhereHost);
      case BackgroundStart.failed:
        await background.off();
    }
  }
  return start(elevated: elevated);
}

class BackgroundPrinter implements BackgroundCommands {
  BackgroundPrinter({
    required this.program,
    required this.directory,
    required this.handshake,
    this.args = const [],
    this.setEntry,
  });

  final String program;
  final String directory;
  final PrinterHandshake handshake;

  /// The paper and the icons, as the app starts the program itself.
  final List<String> args;

  /// Windows: makes the start at sign-in with this command, or takes it out
  /// (null); elsewhere the program does it itself.
  final void Function(List<String>? command)? setEntry;

  /// What starts the program at the person's sign-in.
  List<String> get entryCommand => [program, 'run', '--background', '--dir', directory, ...args];

  @override
  void enter() => setEntry?.call(entryCommand);

  @override
  String elsewhereHost = '';

  /// Adds the start at sign-in and starts the program now.
  @override
  Future<BackgroundStart> on() async {
    final Process child;
    try {
      child = await Process.start(program, ['background', 'on', '--from-stdin', '--dir', directory, ...args]);
    } on Object {
      return BackgroundStart.failed;
    }
    final output = child.stdout.transform(utf8.decoder).join();
    unawaited(child.stderr.drain<void>());
    try {
      await handshake.start(child.stdin);
      await child.stdin.close();
    } on PrinterStoreFailure {
      child.kill();
      rethrow;
    } on Object {
      // The exit code says what happened
    }
    final int code;
    try {
      code = await child.exitCode.timeout(const Duration(seconds: 75));
    } on Object {
      child.kill();
      return BackgroundStart.failed;
    }
    if (code == 6) {
      final host = elsewhere(await output.timeout(const Duration(seconds: 5), onTimeout: () => ''));
      if (host != null) {
        elsewhereHost = host;
        return BackgroundStart.elsewhere;
      }
    }
    if (code == 0) enter();
    return switch (code) {
      0 => BackgroundStart.started,
      4 => BackgroundStart.elevated,
      5 => BackgroundStart.notInstalled,
      _ => BackgroundStart.failed,
    };
  }

  /// Ends an idle program at sign-in, removes the entry and its copy of the
  /// queue's secret; false when it holds printouts or failed.
  @override
  Future<bool> off() async {
    setEntry?.call(null);
    try {
      final result = await Process.run(program, [
        'background',
        'off',
        '--dir',
        directory,
      ]).timeout(const Duration(seconds: 75));
      return result.exitCode == 0;
    } on Object {
      return false;
    }
  }

  /// The computer the program's answer with exit code 6 names, or null.
  static String? elsewhere(String output) {
    try {
      final answer = jsonDecode(const LineSplitter().convert(output).first) as Map<String, Object?>;
      final host = answer['host'];
      if (answer['background'] != 'elsewhere' || host is! String || host.isEmpty) return null;
      return host.length > 253 ? host.substring(0, 253) : host;
    } on Object {
      return null;
    }
  }

  /// This app's build of the program, as agent.json names it: hashed once per start, off the app's
  /// thread, so a print that started the app is not held up by it (#2401).
  @override
  Future<String> version() => _versions[program] ??= _hash(program).then((v) => _known[program] = v);

  @override
  String? knownVersion() => _known[program];

  static final _versions = <String, Future<String>>{};
  static final _known = <String, String>{};

  static Future<String> _hash(String program) => Isolate.run(() {
    try {
      return sha256.convert(File(program).readAsBytesSync()).toString().substring(0, 16);
    } on Object {
      return '';
    }
  });
}
