import 'dart:async';
import 'dart:convert';

import 'package:flutter/services.dart';
import 'package:material_ui/material_ui.dart';

import '../../../core/logging/app_log.dart';
import 'fax_popup.dart';

// The fax window in a process of its own (Windows, #1969): one Flutter engine
// per process. The app starts it hidden (windows/runner/fax_process.cpp) and
// talks to it over a named pipe only this account may open: the window's
// state as the popup session renders it, and the person's actions back. The
// window gets no token and calls nothing itself.

const _channel = MethodChannel('org.neopbx.app/fax_process');

/// Whether this engine is the fax window's own process (`--fax-window`).
bool isFaxWindowProcess(List<String> args) => args.contains('--fax-window');

Map<String, Object?> _encode(PopupMessage data) => {
  for (final entry in data.entries)
    entry.key: entry.value is Uint8List ? base64Encode(entry.value! as Uint8List) : entry.value,
};

/// The fax window's own process: shows what the app sends and sends back what the person does.
void runFaxWindowProcess() {
  WidgetsFlutterBinding.ensureInitialized();
  final state = ValueNotifier<PopupMessage?>(null);
  var session = 0;
  void send(PopupMessage action) =>
      unawaited(_channel.invokeMethod<bool>('send', jsonEncode({'type': 'action', 'data': action})));
  _channel.setMethodCallHandler((call) async {
    switch (call.method) {
      case 'line':
        final message = jsonDecode(call.arguments as String) as Map<String, Object?>;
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
      case 'closed':
        send({'action': 'close'});
    }
  });
  runApp(
    ValueListenableBuilder<PopupMessage?>(
      valueListenable: state,
      builder: (context, data, _) =>
          data == null ? const SizedBox.shrink() : FaxPopupApp(key: ValueKey(session), data: data, send: send),
    ),
  );
}

void _log(String kind) => appLog?.log('fax_printer', {'step': 'window', 'kind': kind});

/// The app's side of the fax window's process: started with the app and kept hidden, so a print shows at once.
class FaxWindowProcess {
  FaxWindowProcess() {
    _channel.setMethodCallHandler(_handle);
  }

  final _actions = StreamController<PopupMessage>.broadcast();
  Completer<bool>? _connecting;
  bool _connected = false;

  /// What the person does in the window.
  Stream<PopupMessage> get actions => _actions.stream;

  /// Starts the window's process when it does not run; true once it is connected.
  Future<bool> start() async {
    if (_connected) return true;
    final pending = _connecting;
    if (pending != null) return pending.future;
    final connecting = _connecting = Completer<bool>();
    _log('start');
    final started = await _channel.invokeMethod<bool>('start').catchError((Object _) => false) ?? false;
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
        _connecting?.complete(false);
        _connecting = null;
        // A window that ended while it showed a printout: the printout stays in Fax
        if (was) _log('ended');
        _actions.add({'action': 'failed'});
    }
  }

  Future<bool> _send(Map<String, Object?> message) async =>
      await _channel.invokeMethod<bool>('send', jsonEncode(message)).catchError((Object _) => false) ?? false;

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
}
