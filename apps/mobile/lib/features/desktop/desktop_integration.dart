import 'dart:io';

import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart';

import '../../core/platform/desktop_platform.dart';
import '../../core/platform/windows_registry.dart';
import 'app_image.dart';

/// The schemes the app always takes: setup links, the identity provider's
/// way back and the fax printer's link (#1720).
const appLinkSchemes = ['neopbx', 'org.neopbx.app', 'neopbx-fax'];

/// The phone links the app takes when the person lets it (Settings).
const phoneLinkSchemes = ['tel', 'callto', 'sip'];

/// Starting with the computer and taking links, the way each system does it:
///
/// - Windows: the `Run` key and `Software\Classes\<scheme>` of the person
///   (`HKCU`), as an installer for one person writes them.
/// - macOS: a launch agent in `~/Library/LaunchAgents`; the schemes are in
///   `Info.plist`, and the runner makes the app their default handler
///   (`setDefaultHandler` on `org.neopbx.app/desktop_links`).
/// - Linux: an XDG autostart entry, and a desktop entry in the person's
///   applications folder with the schemes as `x-scheme-handler` types, made
///   the default with `xdg-mime`.
class DesktopIntegration {
  DesktopIntegration({
    TargetPlatform? platform,
    ProgramRunner? run,
    WindowsRegistry? registry,
    Map<String, String>? environment,
    String? executable,
    MethodChannel? macChannel,
  }) : _platform = platform ?? defaultTargetPlatform,
       _run = run ?? runProgram,
       _registry = registry ?? windowsRegistry,
       _env = environment ?? Platform.environment,
       _exe = executable ?? Platform.resolvedExecutable,
       _mac = macChannel ?? const MethodChannel('org.neopbx.app/desktop_links');

  final TargetPlatform _platform;
  final ProgramRunner _run;
  final WindowsRegistry _registry;
  final Map<String, String> _env;
  final String _exe;
  final MethodChannel _mac;

  /// The account's start-at-sign-in entries (HKCU).
  static const _runKey = r'Software\Microsoft\Windows\CurrentVersion\Run';
  static const desktopId = 'org.neopbx.app';

  /// What the system starts: the AppImage itself when the app runs from one.
  String get _program =>
      _platform == TargetPlatform.linux ? (ownAppImage(executable: _exe, environment: _env) ?? _exe) : _exe;

  String? get _home => _env['HOME'];

  String? get _configHome {
    final x = _env['XDG_CONFIG_HOME'];
    if (x != null && x.startsWith('/')) return x;
    return _home == null ? null : '$_home/.config';
  }

  String? get _dataHome {
    final x = _env['XDG_DATA_HOME'];
    if (x != null && x.startsWith('/')) return x;
    return _home == null ? null : '$_home/.local/share';
  }

  /// The `.app` bundle the running program is in, on macOS.
  String? get _bundle {
    final i = _exe.indexOf('.app/Contents/MacOS/');
    return i < 0 ? null : _exe.substring(0, i + 4);
  }

  /// The autostart entry on Linux.
  String? get linuxAutostartFile => _configHome == null ? null : '$_configHome/autostart/$desktopId.desktop';

  /// The desktop entry that takes the links on Linux.
  String? get linuxDesktopFile => _dataHome == null ? null : '$_dataHome/applications/$desktopId.desktop';

  /// The launch agent on macOS.
  String? get macLaunchAgent => _home == null ? null : '$_home/Library/LaunchAgents/$desktopId.plist';

  // ---- Start with the computer ----------------------------------------------

  Future<bool> autostartEnabled() async {
    switch (_platform) {
      case TargetPlatform.windows:
        // A registry that does not answer throws (not known), never "off"
        try {
          return _registry.readString(RegistryHive.currentUser, _runKey, 'NeoPBX') != null;
        } on RegistryException {
          throw const FileSystemException('the Run key could not be read');
        }
      case TargetPlatform.macOS:
        final f = macLaunchAgent;
        return f != null && File(f).existsSync();
      case TargetPlatform.linux:
        final f = linuxAutostartFile;
        return f != null && File(f).existsSync();
      default:
        return false;
    }
  }

  static const _faxRunName = 'NeoPBX Fax';

  /// Whether Windows starts the fax printer program at the person's sign-in.
  bool faxAutostartEnabled() {
    if (_platform != TargetPlatform.windows) return false;
    try {
      return _registry.readString(RegistryHive.currentUser, _runKey, _faxRunName) != null;
    } on RegistryException {
      return false;
    }
  }

  /// Has Windows start the installed fax printer program at the person's
  /// sign-in ([command]: the program and its arguments), or no more (null).
  /// The app makes the entry, not the program itself, and only when it says
  /// something else than it should.
  void setFaxAutostart(List<String>? command) {
    if (_platform != TargetPlatform.windows) return;
    try {
      if (command == null) {
        _registry.deleteValue(RegistryHive.currentUser, _runKey, _faxRunName);
        return;
      }
      final value = [
        '"${command.first}"',
        for (final part in command.skip(1)) part.contains(RegExp(r'\s')) ? '"$part"' : part,
      ].join(' ');
      if (_registry.readString(RegistryHive.currentUser, _runKey, _faxRunName) == value) return;
      _registry.writeString(RegistryHive.currentUser, _runKey, _faxRunName, value);
    } on RegistryException {
      // Tried again at the app's next start: until then prints wait in Windows' queue while the app is closed
    }
  }

  /// Starts the app hidden when the person signs in, or no more.
  Future<void> setAutostart(bool on) async {
    switch (_platform) {
      case TargetPlatform.windows:
        try {
          if (on) {
            _registry.writeString(RegistryHive.currentUser, _runKey, 'NeoPBX', '"$_exe" --hidden');
          } else {
            // Not there is fine
            _registry.deleteValue(RegistryHive.currentUser, _runKey, 'NeoPBX');
          }
        } on RegistryException {
          throw FileSystemException(
            on ? 'the start at sign-in could not be set' : 'the start at sign-in could not be removed',
          );
        }
      case TargetPlatform.macOS:
        final f = macLaunchAgent;
        final bundle = _bundle;
        if (f == null) return;
        if (on && bundle != null) {
          await _write(f, launchAgent(bundle));
        } else {
          await _delete(f);
        }
      case TargetPlatform.linux:
        final f = linuxAutostartFile;
        if (f == null) return;
        if (on) {
          await _write(f, desktopEntry(_program, args: '--hidden', autostart: true));
        } else {
          await _delete(f);
        }
      default:
        return;
    }
  }

  // ---- Links ----------------------------------------------------------------

  /// Makes the app take its own links always, and phone links when
  /// [phoneLinks] is on; with it off, the phone links it took go back.
  Future<void> registerLinks({required bool phoneLinks}) async {
    final schemes = [...appLinkSchemes, if (phoneLinks) ...phoneLinkSchemes];
    switch (_platform) {
      case TargetPlatform.windows:
        const hive = RegistryHive.currentUser;
        try {
          for (final s in schemes) {
            final key = 'Software\\Classes\\$s';
            _registry.writeString(hive, key, null, 'URL:$s');
            _registry.writeString(hive, key, 'URL Protocol', '');
            _registry.writeString(hive, '$key\\shell\\open\\command', null, '"$_exe" "%1"');
          }
        } on RegistryException catch (e) {
          throw FileSystemException('the links could not be registered ($e)');
        }
        if (!phoneLinks) {
          for (final s in phoneLinkSchemes) {
            // Only a key that starts this program goes: another phone
            // program's stays.
            try {
              final command = _registry.readString(hive, 'Software\\Classes\\$s\\shell\\open\\command', null);
              if (command != null && command.toLowerCase().contains(_exe.toLowerCase())) {
                _registry.deleteKey(hive, 'Software\\Classes\\$s');
              }
            } on RegistryException {
              // Left as it is: the next start tries again
            }
          }
        }
      case TargetPlatform.macOS:
        try {
          // Phone links off: the ones this app has go to another program
          // that takes them (macOS has no "none").
          await _mac.invokeMethod<void>('setDefaultHandler', {
            'schemes': schemes,
            'release': phoneLinks ? const <String>[] : phoneLinkSchemes,
          });
        } on MissingPluginException {
          // Tests and hosts without the runner's channel.
        }
      case TargetPlatform.linux:
        final f = linuxDesktopFile;
        if (f == null) return;
        await _write(f, desktopEntry(_program, args: '%u', schemes: schemes));
        for (final s in schemes) {
          await _run('xdg-mime', ['default', '$desktopId.desktop', 'x-scheme-handler/$s']);
        }
      default:
        return;
    }
  }

  static Future<void> _write(String path, String text) async {
    final file = File(path);
    await file.parent.create(recursive: true);
    await file.writeAsString(text, flush: true);
  }

  static Future<void> _delete(String path) async {
    final file = File(path);
    if (file.existsSync()) await file.delete();
  }

  /// Quotes a program for a desktop entry's `Exec` line.
  static String quoteExec(String arg) {
    final clean = arg.replaceAll(RegExp(r'[\r\n\x00]'), '').replaceAll('%', '%%');
    if (RegExp(r'^[A-Za-z0-9_./-]+$').hasMatch(clean)) return clean;
    return '"${clean.replaceAllMapped(RegExp(r'(["`$\\])'), (m) => '\\${m[1]}')}"';
  }

  /// A desktop entry that starts [program] with [args].
  static String desktopEntry(
    String program, {
    required String args,
    List<String> schemes = const [],
    bool autostart = false,
  }) => [
    '[Desktop Entry]',
    'Type=Application',
    'Name=NeoPBX',
    'Exec=${quoteExec(program)} $args',
    'Icon=$desktopId',
    'Terminal=false',
    'StartupWMClass=$desktopId',
    if (schemes.isNotEmpty) 'MimeType=${schemes.map((s) => 'x-scheme-handler/$s;').join()}',
    // The package puts the menu entry in place; this one only takes links.
    if (schemes.isNotEmpty) 'NoDisplay=true',
    if (autostart) 'X-GNOME-Autostart-enabled=true',
    '',
  ].join('\n');

  /// A launch agent that opens [bundle] hidden at sign-in.
  static String launchAgent(String bundle) {
    String esc(String s) => s.replaceAll('&', '&amp;').replaceAll('<', '&lt;').replaceAll('>', '&gt;');
    return '''<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>$desktopId</string>
	<key>ProgramArguments</key>
	<array>
		<string>/usr/bin/open</string>
		<string>-a</string>
		<string>${esc(bundle)}</string>
		<string>--args</string>
		<string>--hidden</string>
	</array>
	<key>RunAtLoad</key>
	<true/>
</dict>
</plist>
''';
  }
}
