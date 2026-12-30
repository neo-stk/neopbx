import 'dart:async';
import 'dart:io';
import 'dart:math';

/// Windows' own programs by their full path: by a bare name Windows would
/// look in the working folder first.
String windowsProgram(String relative, {Map<String, String>? environment}) {
  final root = (environment ?? Platform.environment)['SystemRoot'];
  return '${root == null || root.isEmpty ? r'C:\Windows' : root}\\$relative';
}

/// Where the install steps leave what happened, for the app's next start:
/// `ok <version>` or `failed <reason> <version>`.
String windowsUpdateResult({Map<String, String>? environment}) {
  final local = (environment ?? Platform.environment)['LOCALAPPDATA'] ?? '';
  return '$local\\NeoPBX\\update-result';
}

/// What the install steps left for this start: the version that did not
/// install and why, or null; the file goes once read.
({String reason, String version})? takeWindowsUpdateResult(String path) {
  final file = File(path);
  try {
    final text = file.readAsStringSync().trim();
    file.deleteSync();
    final parts = text.split(RegExp(r'\s+'));
    if (parts.length == 3 && parts[0] == 'failed') return (reason: parts[1], version: parts[2]);
  } on Object {
    // Nothing left, or not readable: nothing to say
  }
  return null;
}

/// Keeps a reason for the app's next start, said there once (P155a (4)).
void keepWindowsUpdateResult(String path, String reason, String version) {
  try {
    final file = File(path);
    file.parent.createSync(recursive: true);
    file.writeAsStringSync('failed $reason $version\n');
  } on Object {
    // Said in the log only
  }
}

/// Why the install did not start.
class UpdateInstallRefused implements Exception {
  const UpdateInstallRefused(this.reason);

  /// `cancelled` (the system's prompt was declined), `others_open` (another
  /// person on the computer has NeoPBX or its fax printer open), `refused`
  /// (the package did not check against the signed list), `failed`.
  final String reason;

  @override
  String toString() => 'UpdateInstallRefused($reason)';
}

/// A name for the raised step's own folder (P155a (1)): 32 hex digits.
String updateNonce([Random? random]) {
  final r = random ?? Random.secure();
  return [for (var i = 0; i < 16; i++) r.nextInt(256).toRadixString(16).padLeft(2, '0')].join();
}

/// The arguments of the fax printer program's `update helper` step
/// (neopbx-server/cmd/neopbx-fax-printer/update.go): it hands the package
/// over and writes `ready` or `refused <reason>` to [status]; after that the
/// app quits, or cancels the update by making [cancel] (P155a (3)).
List<String> windowsHelperArgs({
  required String kind,
  required String dir,
  required String package,
  required String version,
  required String running,
  required String result,
  required String status,
  required String cancel,
  required String nonce,
  required int app,
  required bool hidden,
  bool behind = false,
}) => [
  'update',
  'helper',
  '--kind',
  kind,
  '--dir',
  dir,
  '--package',
  package,
  '--version',
  version,
  '--running',
  running,
  '--result',
  result,
  '--status',
  status,
  '--cancel',
  cancel,
  '--nonce',
  nonce,
  '--app-pid',
  '$app',
  if (hidden) '--hidden',
  if (behind) '--behind',
];

/// What the helper wrote to [status] within [limit]: `ready`, or the reason
/// it refused; `failed` when it wrote nothing in time.
Future<String> waitForHelper(File status, Duration limit, {Duration every = const Duration(milliseconds: 200)}) async {
  final until = DateTime.now().add(limit);
  while (DateTime.now().isBefore(until)) {
    try {
      final text = status.readAsStringSync().trim();
      if (text == 'ready') return 'ready';
      if (text.startsWith('refused ')) return text.substring('refused '.length);
    } on FileSystemException {
      // Not written yet
    }
    await Future<void>.delayed(every);
  }
  return 'failed';
}

/// The hand-over: what the helper wrote to [status] within [limit]. Anything
/// but `ready` (no answer in time, or a refusal) writes [cancel] before the
/// app gives up, so a prompt answered later installs nothing: the raised
/// step's `finish` and `wait` stop at it.
Future<String> handOver(
  File status,
  File cancel,
  Duration limit, {
  Duration every = const Duration(milliseconds: 200),
}) async {
  final said = await waitForHelper(status, limit, every: every);
  if (said != 'ready') {
    try {
      cancel.writeAsStringSync('');
    } on FileSystemException {
      // The folder is gone: so is anything that would read it
    }
  }
  return said;
}
