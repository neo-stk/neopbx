import 'dart:io';

import 'package:flutter/foundation.dart';
import 'package:flutter/widgets.dart' show AppLifecycleState;

import 'windows_open.dart';

/// Whether the app runs on Windows, macOS or Linux. Follows
/// [defaultTargetPlatform], so a widget test that sets
/// `debugDefaultTargetPlatformOverride` sees the desktop too.
bool get isDesktopPlatform => switch (defaultTargetPlatform) {
  TargetPlatform.linux || TargetPlatform.macOS || TargetPlatform.windows => true,
  _ => false,
};

/// Whether the app is on the person's screen. On a computer a window
/// without the keyboard focus is `inactive` and still in plain view: it
/// stays live (busy lamps, a ringing or running call) and is not covered or
/// locked. On a phone `inactive` is the app switcher.
bool appOnScreen(AppLifecycleState? state) =>
    state == AppLifecycleState.resumed || (isDesktopPlatform && state == AppLifecycleState.inactive);

/// The calling device kind the app signs in as (`appsession.Install.Kind` on
/// the server): `desktop` on a computer, `mobile` on a phone.
String get installKind => isDesktopPlatform ? 'desktop' : 'mobile';

/// The computer's name for the install's label, as the system shows it:
/// without a `.local` or a domain after it.
String desktopHostName([String Function()? read]) {
  String raw;
  try {
    raw = (read ?? () => Platform.localHostname)();
  } on Object {
    return '';
  }
  final dot = raw.indexOf('.');
  return (dot > 0 ? raw.substring(0, dot) : raw).trim();
}

/// The app's own folder for files that are no settings and no secrets (lock
/// files): `%LOCALAPPDATA%\NeoPBX` on Windows,
/// `~/Library/Application Support/org.neopbx.app` on macOS and
/// `$XDG_STATE_HOME/neopbx` (or `~/.local/state/neopbx`) on Linux. Null when
/// the system names no home.
String? desktopAppDirectory({Map<String, String>? environment, TargetPlatform? platform}) {
  final env = environment ?? Platform.environment;
  String? nonEmpty(String? v) => (v == null || v.isEmpty) ? null : v;
  switch (platform ?? defaultTargetPlatform) {
    case TargetPlatform.windows:
      final base = nonEmpty(env['LOCALAPPDATA']) ?? nonEmpty(env['APPDATA']);
      return base == null ? null : '$base\\NeoPBX';
    case TargetPlatform.macOS:
      final home = nonEmpty(env['HOME']);
      return home == null ? null : '$home/Library/Application Support/org.neopbx.app';
    case TargetPlatform.linux:
      final state = nonEmpty(env['XDG_STATE_HOME']);
      if (state != null) return '$state/neopbx';
      final home = nonEmpty(env['HOME']);
      return home == null ? null : '$home/.local/state/neopbx';
    default:
      return null;
  }
}

/// Runs a program and returns its exit code and standard output.
typedef ProgramRunner = Future<({int exitCode, String stdout})> Function(String executable, List<String> arguments);

/// Runs [executable] without a shell.
Future<({int exitCode, String stdout})> runProgram(String executable, List<String> arguments) async {
  final result = await Process.run(executable, arguments);
  return (exitCode: result.exitCode, stdout: '${result.stdout}');
}

/// Opens the folder [path] in the system's file manager (the log folder).
Future<bool> openFolder(String path, {ProgramRunner? run, TargetPlatform? platform}) async {
  final runner = run ?? runProgram;
  try {
    final r = switch (platform ?? defaultTargetPlatform) {
      TargetPlatform.windows => await runner('explorer.exe', [path]),
      TargetPlatform.macOS => await runner('open', [path]),
      TargetPlatform.linux => await runner('xdg-open', [path]),
      _ => (exitCode: 1, stdout: ''),
    };
    // Explorer answers 1 also when it opened the folder.
    return r.exitCode == 0 || (platform ?? defaultTargetPlatform) == TargetPlatform.windows;
  } on Object {
    return false;
  }
}

/// Opens a link or a file with the program the computer has for it.
typedef TargetOpener = Future<bool> Function(String target);

/// Opens [url] in the person's default browser. Only `https` (and `http`
/// for this computer's own addresses, the test stack) is opened: never a
/// link of another scheme. False when nothing could open it.
Future<bool> openInSystemBrowser(
  Uri url, {
  ProgramRunner? run,
  TargetPlatform? platform,
  TargetOpener openOnWindows = windowsOpen,
}) async {
  final local = url.host == 'localhost' || url.host == '127.0.0.1' || url.host == '::1';
  if (!(url.scheme == 'https' || (url.scheme == 'http' && local)) || url.host.isEmpty) return false;
  final runner = run ?? runProgram;
  final text = url.toString();
  try {
    if ((platform ?? defaultTargetPlatform) == TargetPlatform.windows) return await openOnWindows(text);
    final r = switch (platform ?? defaultTargetPlatform) {
      TargetPlatform.macOS => await runner('open', [text]),
      TargetPlatform.linux => await runner('xdg-open', [text]),
      _ => (exitCode: 1, stdout: ''),
    };
    return r.exitCode == 0;
  } on Object {
    return false;
  }
}
