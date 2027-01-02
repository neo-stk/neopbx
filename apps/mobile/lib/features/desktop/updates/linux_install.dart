import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:typed_data';

import 'windows_install.dart' show UpdateInstallRefused;

/// The packages the system's package manager installs, with an
/// administrator's password (#3229).
const linuxPackages = {'deb', 'rpm'};

/// Where the package puts the fax printer program, whose steps
/// `can-install-update` and `install-update` these are
/// (neopbx-server/cmd/neopbx-fax-printer/install_update.go).
const linuxProgram = '/opt/neopbx/neopbx-fax-printer';

/// Where root leaves what came of an install: `<token> <version> <reason>`.
const linuxResult = '/var/lib/neopbx-desktop/result';

/// Whether this computer and session can install one at all.
Future<bool> linuxCanInstall() async {
  try {
    return (await Process.run(linuxProgram, const ['can-install-update'])).exitCode == 0;
  } on Object {
    return false;
  }
}

/// Why the install of [version] did not go through, as root wrote it.
String? linuxFailure(String version, {String path = linuxResult}) {
  try {
    final parts = File(path).readAsStringSync().trim().split(' ');
    return parts.length == 3 && parts[1] == version && parts[2] != 'installed' ? parts[2] : null;
  } on Object {
    return null;
  }
}

/// The command that starts the app again: it waits for the process [app] to
/// end, then for root's result for [token], whatever it is. Without a result
/// it starts the app once the install's unit has ended, never while that
/// still runs. [download]: the package's folder, which goes once it is
/// installed. [behind]: without taking the keyboard.
(String, List<String>) linuxRestart(
  int app,
  String token, {
  required String download,
  bool hidden = false,
  bool behind = false,
  String result = linuxResult,
  String systemctl = 'systemctl',
  String program = '/opt/neopbx/neopbx',
}) => (
  '/bin/sh',
  [
    '-c',
    _restartScript,
    'neopbx-update',
    '$app',
    token,
    download,
    result,
    systemctl,
    program,
    if (hidden) '--hidden',
    if (behind) '--behind',
  ],
);

// The unit's name is install_update.go's updateUnit. A systemctl that says nothing for a quarter of an hour
// leaves nobody without their phone for longer
const _restartScript = r'''
while kill -0 "$1" 2>/dev/null; do sleep 0.1; done
token="$2"; download="$3"; result="$4"; ask="$5"; shift 5
ended=0; silent=0
while ! grep -qs "^$token " "$result"; do
  case "$("$ask" is-active neopbx-desktop-update 2>/dev/null)" in
    active|activating|deactivating|reloading) ended=0; silent=0 ;;
    '') silent=$((silent+1)); [ $silent -lt 4500 ] || break ;;
    *) ended=$((ended+1)); [ $ended -lt 10 ] || break ;;
  esac
  sleep 0.2
done
if grep -qs "^$token .* installed$" "$result"; then rm -rf -- "$download"; fi
exec "$@"
''';

/// The root step under way: it has the package and checked it, and does
/// nothing before [go].
class LinuxHandOver {
  LinuxHandOver._(this._process, this._lines);

  final Process _process;
  final StreamIterator<String> _lines;

  /// The list and the package on their way: until this is done, stdin takes nothing else, not even its end.
  Future<void> _sending = Future.value();

  /// Asks for the password, sends the signed list, its signature and the
  /// [package] through the step's stdin, and waits until it says "ready".
  /// Throws [UpdateInstallRefused] when it says anything else.
  static Future<LinuxHandOver> start(
    File package, {
    List<String> command = const ['/usr/bin/pkexec', linuxProgram, 'install-update'],
    Duration wait = const Duration(minutes: 15),
  }) async {
    final folder = package.parent.path;
    final parts = [
      await File('$folder/manifest.json').readAsBytes(),
      await File('$folder/manifest.json.sig').readAsBytes(),
    ];
    final process = await Process.start(command.first, command.sublist(1));
    unawaited(process.stderr.drain<void>());
    // A step that ended early closes its side: its word or its exit code says why
    unawaited(process.stdin.done.catchError((Object _) => null));
    final step = LinuxHandOver._(
      process,
      StreamIterator(process.stdout.transform(utf8.decoder).transform(const LineSplitter())),
    );
    step._sending = () async {
      try {
        for (final part in parts) {
          process.stdin
            ..add((ByteData(4)..setUint32(0, part.length)).buffer.asUint8List())
            ..add(part);
        }
        await process.stdin.addStream(package.openRead());
        await process.stdin.flush();
      } on Object {
        // As above
      }
    }();
    final said = await step._next(wait);
    if (said == 'ready') return step;
    await step.cancel();
    throw UpdateInstallRefused(said);
  }

  Future<String> _next(Duration wait) async {
    final said = await _lines.moveNext().timeout(wait, onTimeout: () => false);
    if (said) return _lines.current.trim();
    // pkexec's own: 126 when the person closed the question
    final code = await _process.exitCode.timeout(const Duration(seconds: 5), onTimeout: () => -1);
    return code == 126 ? 'cancelled' : 'failed';
  }

  /// The app's last word: the step goes on alone from here. Gives the token
  /// its result will have.
  Future<String> go() async {
    try {
      await _sending.timeout(const Duration(seconds: 10));
      _process.stdin.write('go\n');
      await _process.stdin.flush();
    } on Object {
      throw const UpdateInstallRefused('failed');
    }
    // Root has up to 50 seconds to start the last step, which then installs whatever is said here
    final said = await _next(const Duration(minutes: 2));
    if (!said.startsWith('going ')) throw UpdateInstallRefused(said);
    return said.substring('going '.length);
  }

  /// Before [go]: a closed stdin, and nothing is installed.
  Future<void> cancel() async {
    try {
      await _sending.timeout(const Duration(seconds: 10));
      await _process.stdin.close();
    } on Object {
      // Gone already
    }
  }
}
