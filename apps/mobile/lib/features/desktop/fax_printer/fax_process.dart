import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:flutter/services.dart';
import 'package:material_ui/material_ui.dart';

import '../../../core/logging/app_log.dart';
import 'fax_popup.dart';

// The fax window in a process of its own (#1969): one Flutter engine per
// process. The app starts it hidden and talks to it over a connection only
// this account may open: the window's state as the popup session renders it,
// and the person's actions back, one JSON object per line. The window gets no
// token and calls nothing itself.
//
// Windows: a named pipe the runner makes (windows/runner/fax_process.cpp).
// Linux and macOS: a Unix socket in a folder of the account's own (0700) that
// goes once the window connects; the runners give the window's process show,
// hide and "closed" (linux/runner/fax_window.cc, macos/Runner/AppDelegate.swift).

const _channel = MethodChannel('org.neopbx.app/fax_process');

/// Whether this engine is the fax window's own process (`--fax-window`).
bool isFaxWindowProcess(List<String> args) => args.contains('--fax-window');

/// The socket a Linux or macOS fax window connects to: the argument after `--fax-window`.
String? _socketOf(List<String> args) {
  final at = args.indexOf('--fax-window');
  return at >= 0 && at + 1 < args.length ? args[at + 1] : null;
}

Stream<String> _lines(Socket socket) => utf8.decoder.bind(socket).transform(const LineSplitter());

Map<String, Object?> _encode(PopupMessage data) => {
  for (final entry in data.entries)
    entry.key: entry.value is Uint8List ? base64Encode(entry.value! as Uint8List) : entry.value,
};

/// The fax window's own process: shows what the app sends and sends back what the person does.
Future<void> runFaxWindowProcess([List<String> args = const []]) async {
  WidgetsFlutterBinding.ensureInitialized();
  final state = ValueNotifier<PopupMessage?>(null);
  var session = 0;
  Socket? socket;
  void send(PopupMessage action) {
    final line = jsonEncode({'type': 'action', 'data': action});
    final out = socket;
    if (out != null) {
      out.writeln(line);
    } else {
      unawaited(_channel.invokeMethod<bool>('send', line));
    }
  }

  Future<void> take(String line) async {
    final message = jsonDecode(line) as Map<String, Object?>;
    switch (message['type']) {
      case 'state':
        final data = (message['data']! as Map).cast<String, Object?>();
        if (data['image'] is String) data['image'] = base64Decode(data['image']! as String);
        state.value = data.containsKey('image') ? data : {...data, 'image': state.value?['image']};
      case 'show':
        session++;
        await _channel.invokeMethod<void>('show');
      case 'hide':
        state.value = null;
        PaintingBinding.instance.imageCache.clear();
        await _channel.invokeMethod<void>('hide');
    }
  }

  _channel.setMethodCallHandler((call) async {
    switch (call.method) {
      case 'line':
        await take(call.arguments as String);
      case 'closed':
        send({'action': 'close'});
    }
  });
  // The runner holds the app's lines until this side listens (windows/runner/fax_process.cpp)
  if (Platform.isWindows) unawaited(_channel.invokeMethod<void>('ready').catchError((Object _) {}));
  if (!Platform.isWindows) {
    final path = _socketOf(args);
    if (path == null) exit(2);
    try {
      socket = await Socket.connect(InternetAddress(path, type: InternetAddressType.unix), 0);
    } on Object {
      exit(1);
    }
    // Without the app the window has nothing to show: it ends with it
    _lines(socket).listen((line) => unawaited(take(line)), onDone: () => exit(0), onError: (Object _) => exit(0));
  }
  runApp(
    ValueListenableBuilder<PopupMessage?>(
      valueListenable: state,
      builder: (context, data, _) =>
          data == null ? const SizedBox.shrink() : FaxPopupApp(key: ValueKey(session), data: data, send: send),
    ),
  );
}

/// Writes [look] (faxWindowLookProvider) where the Windows runner reads it, when it changed.
Future<void> writeFaxWindowLook(String look) async {
  final base = Platform.environment['LOCALAPPDATA'];
  if (!Platform.isWindows || base == null || base.isEmpty) return;
  final file = File('$base\\NeoPBX\\fax-window.txt');
  try {
    if (file.existsSync() && await file.readAsString() == look) return;
    await file.parent.create(recursive: true);
    await file.writeAsString(look);
  } on Object {
    // Without it the window shows its English text in the system's theme
  }
}

void _log(String kind) => appLog?.log('fax_printer', {'step': 'window', 'kind': kind});

/// The app's side of the fax window's process: started with the app and kept hidden, so a print shows at once.
class FaxWindowProcess {
  /// [launch] starts the window's process with the socket to connect to (Linux and macOS); the app starts itself.
  FaxWindowProcess({Future<Process> Function(String socket)? launch}) : _launch = launch ?? _launchSelf {
    if (Platform.isWindows) _channel.setMethodCallHandler(_handle);
  }

  static Future<Process> _launchSelf(String socket) =>
      Process.start(Platform.resolvedExecutable, ['--fax-window', socket]);

  final Future<Process> Function(String socket) _launch;
  Socket? _socket;
  Process? _child;
  final _actions = StreamController<PopupMessage>.broadcast();
  Completer<bool>? _connecting;
  bool _connected = false;

  /// What the person does in the window.
  Stream<PopupMessage> get actions => _actions.stream;

  /// Starts the window's process when it does not run; true once it is connected. [receiving]: a print
  /// started the app, and the window shows at once with its own text, before its engine (Windows, #2401).
  Future<bool> start({bool receiving = false}) async {
    if (_connected) return true;
    final pending = _connecting;
    if (pending != null) return pending.future;
    final connecting = _connecting = Completer<bool>();
    _log('start');
    final started = Platform.isWindows
        ? await _channel.invokeMethod<bool>('start', receiving).catchError((Object _) => false) ?? false
        : await _startOverSocket();
    if (!started) {
      _log('start_failed');
      _connecting = null;
      connecting.complete(false);
      return false;
    }
    return connecting.future.timeout(
      const Duration(seconds: 20),
      onTimeout: () {
        _log('start_timeout');
        _connecting = null;
        return false;
      },
    );
  }

  /// Linux and macOS: the window's process connects to a socket in a folder only this account may open, and
  /// the socket goes once it did, so nothing else connects after it.
  Future<bool> _startOverSocket() async {
    Directory? folder;
    ServerSocket? server;
    try {
      folder = await Directory.systemTemp.createTemp('neopbx-fax-');
      final path = '${folder.path}${Platform.pathSeparator}window';
      server = await ServerSocket.bind(InternetAddress(path, type: InternetAddressType.unix), 0);
      final child = _child = await _launch(path);
      unawaited(child.stdout.drain<void>());
      unawaited(child.stderr.drain<void>());
      final accepted = server.first;
      final socket = await accepted.timeout(const Duration(seconds: 20));
      _socket = socket;
      _lines(socket).listen(
        (line) => unawaited(_handle(MethodCall('line', line))),
        onDone: () => unawaited(_handle(const MethodCall('ended'))),
        onError: (Object _) {},
      );
      scheduleMicrotask(() => unawaited(_handle(const MethodCall('connected'))));
      return true;
    } on Object {
      _child?.kill();
      _child = null;
      return false;
    } finally {
      await server?.close();
      try {
        await folder?.delete(recursive: true);
      } on Object {
        // A folder in the account's temporary files; nothing else uses it.
      }
    }
  }

  Future<dynamic> _handle(MethodCall call) async {
    switch (call.method) {
      case 'connected':
        _connected = true;
        _log('connected');
        _connecting?.complete(true);
        _connecting = null;
      case 'line':
        final message = jsonDecode(call.arguments as String) as Map<String, Object?>;
        if (message['type'] == 'action') _actions.add((message['data']! as Map).cast<String, Object?>());
      case 'ended':
        final was = _connected;
        _connected = false;
        _socket = null;
        _connecting?.complete(false);
        _connecting = null;
        // A window that ended while it showed a printout: the printout stays in Fax
        if (was) _log('ended');
        _actions.add({'action': 'failed'});
    }
  }

  Future<bool> _send(Map<String, Object?> message) async {
    if (!Platform.isWindows) {
      final socket = _socket;
      if (socket == null) return false;
      try {
        socket.writeln(jsonEncode(message));
        return true;
      } on Object {
        return false;
      }
    }
    return await _channel.invokeMethod<bool>('send', jsonEncode(message)).catchError((Object _) => false) ?? false;
  }

  Future<void> state(PopupMessage data) => _send({'type': 'state', 'data': _encode(data)});

  Future<void> show() async {
    _log('show');
    await _send({'type': 'show'});
  }

  Future<void> hide() async {
    _log('hide');
    await _send({'type': 'hide'});
  }
}

/// The popup session's window, shown by the fax window's process.
class FaxProcessWindow extends FaxPopupWindow {
  FaxProcessWindow(super.window, this.process);

  final FaxWindowProcess process;
  StreamSubscription<PopupMessage>? _actions;
  PopupMessage? _latest;
  bool _open = false;

  @override
  Future<void> open(void Function(PopupMessage) action) async {
    _actions = process.actions.listen(action);
    if (!await process.start()) {
      action({'action': 'failed'});
      return;
    }
    _open = true;
    if (_latest case final latest?) await process.state(latest);
    await process.show();
  }

  @override
  void update(PopupMessage data) {
    final samePage = identical(_latest?['image'], data['image']);
    _latest = data;
    if (_open) unawaited(process.state(samePage ? (PopupMessage.of(data)..remove('image')) : data));
  }

  @override
  void close() {
    unawaited(_actions?.cancel());
    _latest = null;
    if (!_open) return;
    _open = false;
    unawaited(process.hide());
  }

  @override
  void handOver() {
    unawaited(_actions?.cancel());
    _latest = null;
    _open = false;
  }
}
