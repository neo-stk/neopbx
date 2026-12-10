import 'dart:io';

import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart';

import '../../core/platform/desktop_platform.dart';

/// The schemes the app always takes: setup links and the identity
/// provider's way back.
const appLinkSchemes = ['neopbx', 'org.neopbx.app'];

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
    Map<String, String>? environment,
    String? executable,
    MethodChannel? macChannel,
    this.systemApplications = const ['/usr/share/applications', '/usr/local/share/applications'],
  }) : _platform = platform ?? defaultTargetPlatform,
       _run = run ?? runProgram,
       _env = environment ?? Platform.environment,
       _exe = executable ?? Platform.resolvedExecutable,
       _mac = macChannel ?? const MethodChannel('org.neopbx.app/desktop_links');

  final TargetPlatform _platform;
  final ProgramRunner _run;

  /// Where a deb or rpm puts the menu entry on Linux.
  final List<String> systemApplications;
  final Map<String, String> _env;
  final String _exe;
  final MethodChannel _mac;

  static const _runKey = r'HKCU\Software\Microsoft\Windows\CurrentVersion\Run';
  static const desktopId = 'org.neopbx.app';

  /// What the system starts: the AppImage itself when the app runs from one.
  String get _program => _platform == TargetPlatform.linux ? (_env['APPIMAGE'] ?? _exe) : _exe;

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

  /// The menu entry a deb or rpm installed for this program, if any.
  String? get _packagedEntry {
    for (final dir in systemApplications) {
      final f = File('$dir/$desktopId.desktop');
      try {
        if (f.existsSync() && f.readAsStringSync().contains('Exec=${quoteExec(_program)}')) return f.path;
      } on FileSystemException {
        // Unreadable: not ours.
      }
    }
    return null;
  }

  /// The launch agent on macOS.
  String? get macLaunchAgent => _home == null ? null : '$_home/Library/LaunchAgents/$desktopId.plist';

  // ---- Start with the computer ----------------------------------------------

  Future<bool> autostartEnabled() async {
    switch (_platform) {
      case TargetPlatform.windows:
        final r = await _run('reg', ['query', _runKey, '/v', 'NeoPBX']);
        return r.exitCode == 0;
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

  /// Starts the app hidden when the person signs in, or no more.
  Future<void> setAutostart(bool on) async {
    switch (_platform) {
      case TargetPlatform.windows:
        if (on) {
          await _check(_run('reg', ['add', _runKey, '/v', 'NeoPBX', '/t', 'REG_SZ', '/d', '"$_exe" --hidden', '/f']));
        } else {
          await _run('reg', ['delete', _runKey, '/v', 'NeoPBX', '/f']);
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
        for (final s in schemes) {
          final key = 'HKCU\\Software\\Classes\\$s';
          await _check(_run('reg', ['add', key, '/ve', '/d', 'URL:$s', '/f']));
          await _check(_run('reg', ['add', key, '/v', 'URL Protocol', '/d', '', '/f']));
          await _check(_run('reg', ['add', '$key\\shell\\open\\command', '/ve', '/d', '"$_exe" "%1"', '/f']));
        }
        if (!phoneLinks) {
          for (final s in phoneLinkSchemes) {
            // Only a key that starts this program goes: another phone
            // program's stays.
            final key = 'HKCU\\Software\\Classes\\$s\\shell\\open\\command';
            final r = await _run('reg', ['query', key, '/ve']);
            if (r.exitCode == 0 && r.stdout.toLowerCase().contains(_exe.toLowerCase())) {
              await _run('reg', ['delete', 'HKCU\\Software\\Classes\\$s', '/f']);
            }
          }
        }
      case TargetPlatform.macOS:
        try {
          await _mac.invokeMethod<void>('setDefaultHandler', {'schemes': schemes});
        } on MissingPluginException {
          // Tests and hosts without the runner's channel.
        }
      case TargetPlatform.linux:
        final f = linuxDesktopFile;
        if (f == null) return;
        if (_packagedEntry != null) {
          // A deb or rpm brought the menu entry with the schemes. One of the
          // person's own with the same name would hide it from the menu.
          await _delete(f);
        } else {
          await _write(f, desktopEntry(_program, args: '%u', schemes: schemes));
        }
        for (final s in schemes) {
          await _run('xdg-mime', ['default', '$desktopId.desktop', 'x-scheme-handler/$s']);
        }
      default:
        return;
    }
  }

  Future<void> _check(Future<({int exitCode, String stdout})> step) async {
    final r = await step;
    if (r.exitCode != 0) throw StateError('the system refused the change (${r.exitCode})');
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
