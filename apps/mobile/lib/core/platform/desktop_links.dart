import 'dart:async';

import 'package:flutter/services.dart';

/// What the system hands the desktop app: the links it was started with or
/// that reached it while it ran (a second start passes its links to the
/// running app and ends), and whether it was started hidden (at sign-in).
abstract interface class DesktopLinks {
  /// The links of the start, once; later calls give none.
  Future<List<String>> takeInitialLinks();

  /// Whether the app was started with `--hidden` (autostart at sign-in).
  Future<bool> startedHidden();

  /// The server of `--server=https://...` (an installer, Intune or a group
  /// policy sets it), or null.
  Future<String?> startServer();

  /// Links that arrive while the app runs.
  Stream<String> get links;
}

/// [DesktopLinks] over `org.neopbx.app/desktop_links`: the runners
/// (`windows/runner/single_instance.cpp`, `linux/runner/my_application.cc`,
/// `macos/Runner/AppDelegate.swift`) keep the start's arguments and send
/// `onLinks` with each later batch.
class PlatformDesktopLinks implements DesktopLinks {
  PlatformDesktopLinks([MethodChannel? channel]) : _channel = channel ?? defaultChannel {
    _channel.setMethodCallHandler(_handle);
  }

  static const defaultChannel = MethodChannel('org.neopbx.app/desktop_links');
  final MethodChannel _channel;
  final _links = StreamController<String>.broadcast();
  Map<String, Object?>? _start;
  bool _initialTaken = false;

  Future<void> _handle(MethodCall call) async {
    if (call.method != 'onLinks') return;
    for (final link in _strings(call.arguments)) {
      _links.add(link);
    }
  }

  static List<String> _strings(Object? raw) => [
    if (raw is List)
      for (final v in raw)
        if (v is String && v.isNotEmpty) v,
  ];

  Future<Map<String, Object?>> _startInfo() async {
    final cached = _start;
    if (cached != null) return cached;
    try {
      return _start = await _channel.invokeMapMethod<String, Object?>('start') ?? const {};
    } on MissingPluginException {
      return _start = const {};
    } on PlatformException {
      return _start = const {};
    }
  }

  @override
  Future<List<String>> takeInitialLinks() async {
    final info = await _startInfo();
    if (_initialTaken) return const [];
    _initialTaken = true;
    return _strings(info['links']);
  }

  @override
  Future<bool> startedHidden() async => (await _startInfo())['hidden'] == true;

  @override
  Future<String?> startServer() async {
    final server = (await _startInfo())['server'];
    return server is String && server.trim().isNotEmpty ? server.trim() : null;
  }

  @override
  Stream<String> get links => _links.stream;

  void dispose() {
    _channel.setMethodCallHandler(null);
    unawaited(_links.close());
  }
}

/// No links: phones, tests.
class NoDesktopLinks implements DesktopLinks {
  const NoDesktopLinks();

  @override
  Future<List<String>> takeInitialLinks() async => const [];

  @override
  Future<bool> startedHidden() async => false;

  @override
  Future<String?> startServer() async => null;

  @override
  Stream<String> get links => const Stream.empty();
}
