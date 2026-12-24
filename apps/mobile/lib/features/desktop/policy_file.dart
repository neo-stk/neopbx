// How the desktop app finds, checks and reads the administrator's policy
// file (policy.dart says what it holds). Plain Dart, no Flutter.
import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:isolate';

import '../../core/platform/windows_paths.dart';

/// The systems a policy file is looked for on.
enum PolicySystem { linux, macOS, windows }

class PolicyFile {
  const PolicyFile._(this.text, this.problem) : json = notDecoded;

  const PolicyFile.text(String this.text, {this.json = notDecoded}) : problem = null;
  const PolicyFile.refused(String this.problem) : text = null, json = notDecoded;
  static const none = PolicyFile._(null, null);

  final String? text;
  final String? problem;

  /// [text] decoded as JSON by the worker isolate, so a large or nested
  /// file is not taken apart on the app's thread; [notJson] when it is not
  /// JSON, [notDecoded] when nobody decoded it yet.
  final Object? json;

  static const notDecoded = _JsonMark('not decoded');
  static const notJson = _JsonMark('not JSON');
}

class _JsonMark {
  const _JsonMark(this.name);

  final String name;

  @override
  String toString() => name;
}

/// The largest policy file read; a larger one is not used.
const maxPolicyBytes = 64 * 1024;

/// How long finding, checking and reading the file may take in all before
/// it is not used. Long: an antivirus program can hold up a program's first
/// start for several seconds, and until the answer is there nothing the file
/// could forbid is switched on.
const policyDeadline = Duration(seconds: 30);

/// Runs a helper program and answers its exit code and output.
typedef PolicyRunner = Future<({int exitCode, String stdout, String stderr})> Function(
  String executable,
  List<String> arguments,
);

/// Reads the policy file at [path] if it is an administrator's file that
/// no standard user can change or replace, else says why not.
///
/// Linux and macOS: root owns the file and every folder above it (from
/// [trustedFrom], `/` by default; [trustedUid] for the tests), none is a
/// link, none lets group or others write, Linux shows no access list and
/// macOS's access lists give nobody else write, append, delete,
/// delete_child, chown or writesecurity. Such a chain cannot be changed by
/// a standard user, so the bytes read are the file checked; its inode is
/// compared once more after the read.
///
/// Windows: the file and each folder above it up to, not including,
/// ProgramData belong to Administrators, SYSTEM, TrustedInstaller or a
/// direct member of the local Administrators group; nobody else may write,
/// append to, change, delete, re-permission or take the file, nor delete,
/// rename, re-permission or take a folder (adding files to a folder is
/// fine: it is how ProgramData's folders are); none is a reparse point.
/// The app's own helper does it (neopbx-server/winfiles) and reads the bytes
/// through the handle it opened first, which nobody may write, delete or
/// rename while it is open.
///
/// The whole lookup runs on an isolate of its own; one taking longer than
/// [deadline] in all is ended and the answer is `file_timeout`. A file over
/// [maxBytes] is not used. A path that cannot be looked at
/// (`file_unreadable`) is told apart from one that is not there (no policy).
Future<PolicyFile> readPolicyFileOn(
  String path, {
  required PolicySystem system,
  int trustedUid = 0,
  String trustedFrom = '/',
  int maxBytes = maxPolicyBytes,
  Duration deadline = policyDeadline,
  PolicyRunner? run,
  Map<String, String>? environment,
  Future<void> Function()? afterCheck,
  Duration stall = Duration.zero,
  String? helper,
  void Function(Isolate worker)? onWorker,
}) async {
  final job = _PolicyJob(
    path: path,
    windows: system == PolicySystem.windows,
    mac: system == PolicySystem.macOS,
    posix: system == PolicySystem.linux || system == PolicySystem.macOS,
    trustedUid: trustedUid,
    trustedFrom: trustedFrom,
    maxBytes: maxBytes,
    environment: environment,
    stall: stall,
    helper: helper,
  );
  if (!job.windows && !job.posix) return PolicyFile.none;
  // Helpers the tests hand in cannot go to another isolate: those run here.
  if (run != null || afterCheck != null) {
    try {
      return await job.read(run: run, afterCheck: afterCheck).timeout(deadline);
    } on TimeoutException {
      return const PolicyFile.refused('file_timeout');
    }
  }
  final answer = ReceivePort();
  Isolate? worker;
  try {
    worker = await Isolate.spawn(_policyWorker, (answer.sendPort, job), debugName: 'policy file');
    onWorker?.call(worker);
    final reply = await answer.first.timeout(deadline);
    final (text, problem, isJson, json) = reply! as (String?, String?, bool, Object?);
    if (text != null) return PolicyFile.text(text, json: isJson ? json : PolicyFile.notJson);
    return problem == null ? PolicyFile.none : PolicyFile.refused(problem);
  } on TimeoutException {
    return const PolicyFile.refused('file_timeout');
  } on Object {
    return const PolicyFile.refused('file_unreadable');
  } finally {
    worker?.kill(priority: Isolate.immediate);
    answer.close();
  }
}

Future<void> _policyWorker((SendPort, _PolicyJob) message) async {
  final (reply, job) = message;
  final file = await job.read();
  final text = file.text;
  // Decoded here too: the deadline covers it.
  Object? json;
  var isJson = false;
  if (text != null) {
    try {
      json = jsonDecode(text);
      isJson = true;
    } on FormatException {
      // Said as not_json.
    }
  }
  reply.send((text, file.problem, isJson, json));
}

/// One lookup of the policy file, sent to the worker isolate.
class _PolicyJob {
  const _PolicyJob({
    required this.path,
    required this.windows,
    required this.mac,
    required this.posix,
    required this.trustedUid,
    required this.trustedFrom,
    required this.maxBytes,
    required this.environment,
    required this.stall,
    required this.helper,
  });

  final String path;
  final bool windows;
  final bool mac;
  final bool posix;
  final int trustedUid;
  final String trustedFrom;
  final int maxBytes;
  final Map<String, String>? environment;
  final Duration stall;

  /// The helper program on Windows; null: the one next to the app ([windowsHelper]).
  final String? helper;

  Future<PolicyFile> read({PolicyRunner? run, Future<void> Function()? afterCheck}) async {
    try {
      if (stall > Duration.zero) await Future<void>.delayed(stall);
      final runner = run ?? _run;
      return windows ? await _readWindows(runner) : await _readPosix(runner, afterCheck);
    } on Object {
      return const PolicyFile.refused('file_unreadable');
    }
  }

  /// Helpers start by their full path, with the C locale over the app's
  /// environment: their answers are read as numbers and fixed words.
  Future<({int exitCode, String stdout, String stderr})> _run(String executable, List<String> arguments) async {
    final r = await Process.run(
      executable,
      arguments,
      environment: {...?environment, 'LC_ALL': 'C', 'LANG': 'C', 'LANGUAGE': 'C'},
      includeParentEnvironment: environment == null,
    );
    return (exitCode: r.exitCode, stdout: '${r.stdout}', stderr: '${r.stderr}');
  }

  // ---- Linux and macOS ------------------------------------------------------

  /// The path from [trustedFrom] down to [path]: each folder, then the file.
  List<String> _chain() {
    final root = trustedFrom.endsWith('/') && trustedFrom.length > 1
        ? trustedFrom.substring(0, trustedFrom.length - 1)
        : trustedFrom;
    if (path != root && !path.startsWith(root == '/' ? '/' : '$root/')) throw const FileSystemException('outside');
    final rest = path.substring(root == '/' ? 1 : root.length + 1).split('/');
    final chain = [root];
    var at = root == '/' ? '' : root;
    for (final part in rest) {
      if (part.isEmpty || part == '.' || part == '..') throw const FileSystemException('path');
      at = '$at/$part';
      chain.add(at);
    }
    return chain;
  }

  /// Owner, the whole mode as a number (type and permissions) and inode of
  /// each path, without following links; null and the reason when one could
  /// not be looked at.
  Future<(List<({int uid, int mode, String inode})>?, String?)> _stat(PolicyRunner run, List<String> paths) async {
    final r = await run('/usr/bin/stat', [
      if (mac) ...['-f', '%u %p %i'] else ...['-c', '%u %f %i'],
      '--',
      ...paths,
    ]);
    if (r.exitCode != 0) {
      final missing = r.stderr.contains('No such file or directory') && !r.stderr.contains('Permission denied');
      return (null, missing ? 'missing' : 'file_unreadable');
    }
    final lines = r.stdout.trim().split('\n');
    if (lines.length != paths.length) return (null, 'file_unreadable');
    final out = <({int uid, int mode, String inode})>[];
    for (final line in lines) {
      final m = RegExp(r'^(\d+) ([0-9a-fA-F]+) (\d+)$').firstMatch(line.trim());
      if (m == null) return (null, 'file_unreadable');
      out.add((uid: int.parse(m[1]!), mode: int.parse(m[2]!, radix: mac ? 8 : 16), inode: m[3]!));
    }
    return (out, null);
  }

  /// What macOS's access list (`ls -lde`) or Linux's `+` says about [path].
  Future<String?> _accessList(PolicyRunner run, String path) async {
    final r = await run('/bin/ls', [if (mac) '-lde' else '-ld', '--', path]);
    if (r.exitCode != 0) return 'file_unreadable';
    final lines = r.stdout.split('\n').where((l) => l.trim().isNotEmpty).toList();
    if (lines.isEmpty) return 'file_unreadable';
    if (!mac) {
      // Linux: a `+` after the permissions is an access list.
      final first = lines.first;
      return first.length > 10 && first[10] == '+' ? 'file_access_list' : null;
    }
    return macAccessListProblem(lines.skip(1));
  }

  Future<PolicyFile> _readPosix(PolicyRunner run, Future<void> Function()? afterCheck) async {
    final chain = _chain();
    final (before, why) = await _stat(run, chain);
    if (before == null) return why == 'missing' ? PolicyFile.none : PolicyFile.refused(why!);
    for (var i = 0; i < chain.length; i++) {
      final e = before[i];
      final type = e.mode & 0xf000;
      final last = i == chain.length - 1;
      if (type == 0xa000) return const PolicyFile.refused('file_link');
      if (last ? type != 0x8000 : type != 0x4000) return const PolicyFile.refused('file_not_regular');
      if (e.uid != trustedUid) return const PolicyFile.refused('file_owner');
      if (e.mode & 0x12 != 0) return const PolicyFile.refused('file_writable');
      final list = await _accessList(run, chain[i]);
      if (list != null) return PolicyFile.refused(list);
    }
    if (File(path).lengthSync() > maxBytes) return const PolicyFile.refused('file_too_large');
    await afterCheck?.call();
    final file = await File(path).open();
    final List<int> bytes;
    try {
      bytes = await file.read(maxBytes + 1);
    } finally {
      await file.close();
    }
    if (bytes.length > maxBytes) return const PolicyFile.refused('file_too_large');
    final (after, _) = await _stat(run, [path]);
    final was = before.last;
    if (after == null || after.single != was) return const PolicyFile.refused('file_changed');
    try {
      return PolicyFile.text(utf8.decode(bytes));
    } on FormatException {
      return const PolicyFile.refused('file_not_utf8');
    }
  }

  // ---- Windows --------------------------------------------------------------

  Future<PolicyFile> _readWindows(PolicyRunner run) async {
    // No file, no helper: most computers have none.
    if (FileSystemEntity.typeSync(path, followLinks: false) == FileSystemEntityType.notFound) return PolicyFile.none;
    final ({int exitCode, String stdout, String stderr}) r;
    try {
      r = await run(helper ?? windowsHelper(), ['policy', '$maxBytes']);
    } on Object {
      // The helper is not there, or something keeps it from starting.
      return const PolicyFile.refused('file_unchecked');
    }
    final out = r.stdout.trim().split('\n').last.trim();
    // The check could not run here: not the file's fault.
    if (r.exitCode != 0) return const PolicyFile.refused('file_unchecked');
    if (out == 'NONE') return PolicyFile.none;
    if (out.startsWith('REFUSED ')) {
      final code = out.substring(8).trim();
      return PolicyFile.refused(RegExp(r'^file_[a-z_]{1,32}$').hasMatch(code) ? code : 'file_unreadable');
    }
    if (out.startsWith('OK ')) {
      final bytes = base64.decode(out.substring(3).trim());
      if (bytes.length > maxBytes) return const PolicyFile.refused('file_too_large');
      try {
        return PolicyFile.text(utf8.decode(bytes));
      } on FormatException {
        return const PolicyFile.refused('file_not_utf8');
      }
    }
    return const PolicyFile.refused('file_unchecked');
  }
}

/// What macOS's access list entries (the lines `ls -lde` prints under a
/// path, `0: user:clara allow write,append`) say: `file_access_list` when
/// an allow entry gives an account other than root or an administrators'
/// group write, append, delete, delete_child, chown or writesecurity; deny
/// entries and no list are fine.
String? macAccessListProblem(Iterable<String> lines) {
  // root, and macOS's administrators: wheel (root's group) and admin (the
  // accounts that may administer the Mac), as root owning the file is.
  const trusted = {'user:root', 'group:wheel', 'group:admin'};
  // On a folder, add_file and add_subdirectory (what `write` and `append`
  // are called there) only add entries: fine, as on Windows.
  const changes = {'write', 'append', 'delete', 'delete_child', 'chown', 'writesecurity'};
  for (final line in lines) {
    // A name can have spaces (`group:Domain Users`).
    final m = RegExp(r'^\s*\d+:\s+(.+?)\s+(inherited\s+)?(allow|deny)\s+(\S+)\s*$').firstMatch(line);
    if (m == null) return 'file_access_list';
    if (m[3] != 'allow' || trusted.contains(m[1])) continue;
    if (m[4]!.split(',').any(changes.contains)) return 'file_access_list';
  }
  return null;
}
