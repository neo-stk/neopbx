import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:math';

import 'package:crypto/crypto.dart';
import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart';

import '../platform/install_key.dart';
import 'api_caller.dart';
import 'certificate_problem.dart';
import 'dpop.dart';
import 'generated/neopbx_api.g.dart';
import 'http_api_caller.dart';
import 'server_address.dart';

/// Why a phone system was signed out on this phone.
enum AppSignOutReason {
  /// Signed in, or signed out manually by the person.
  none(''),

  /// The session ended on the server (revoked, expired, password changed,
  /// account disabled, evicted) or its install key is gone here.
  refreshRefused('refresh_refused'),

  /// The server no longer knows the refresh token or its session (401
  /// `token_invalid` on a renewal, #1832).
  signInUnknown('sign_in_unknown'),

  /// The server saw an older token of this session with this install's
  /// proof and ended the session (401 `refresh_reused`, #1832).
  refreshReused('refresh_reused'),

  /// The server requires a newer version of the app.
  updateRequired('update_required'),

  /// An older cookie session could not be carried over to app sessions.
  sessionMigrated('session_migrated'),

  /// The device did not store renewed pairs: the server ended the session
  /// after answering the same token too often (401 `session_not_kept`), or
  /// a pair the keyring refused was lost and then reported as reused
  /// (#1189, #1832).
  renewalNotSaved('renewal_not_saved');

  const AppSignOutReason(this.code);

  final String code;

  static AppSignOutReason fromCode(String? raw) {
    if (raw == null || raw.isEmpty) return AppSignOutReason.none;
    for (final value in AppSignOutReason.values) {
      if (value.code == raw) return value;
    }
    return AppSignOutReason.none;
  }
}

/// Why a signed-in phone system temporarily cannot be reached from here while
/// keeping its install key and stored tokens intact.
enum AppReachabilityKind {
  /// HTTP 403 `address_not_allowed` (outside the console's allowed networks).
  addressNotAllowed,

  /// HTTP 403 `address_blocked` (blocked by the server's address list).
  addressBlocked,

  /// HTTP 429 rate limit.
  rateLimited,

  /// HTTP 5xx (or unexpected non-revocation server/gateway failure).
  serverError,

  /// The platform refused the server's certificate;
  /// [AppReachabilityBlock.certificate] says why.
  certificate,

  /// The session ended while a call was up: the call goes on, and the
  /// person signs in again after it (#1189).
  signInAfterCall,
}

/// Non-revoking reachability block recorded when the server refuses a refresh
/// or request because of the client's network address, rate limits or a server
/// error. Credentials and the install key remain intact.
@immutable
class AppReachabilityBlock {
  const AppReachabilityBlock({
    required this.kind,
    this.status,
    this.code = '',
    this.serverMessage = '',
    this.retryAfter,
    this.certificate,
  });

  const AppReachabilityBlock.certificateRefused(CertificateProblem certificate)
    : this(kind: AppReachabilityKind.certificate, certificate: certificate);

  final AppReachabilityKind kind;
  final int? status;
  final String code;
  final String serverMessage;
  final Duration? retryAfter;
  final CertificateProblem? certificate;

  /// Classifies a non-revoking error on `POST /api/app/refresh`.
  static AppReachabilityBlock? fromRefreshError(ApiException error) {
    final status = error.status;
    if (error.certificate != null) return AppReachabilityBlock.certificateRefused(error.certificate!);
    if (error.code == 'address_blocked') {
      return AppReachabilityBlock(
        kind: AppReachabilityKind.addressBlocked,
        status: status,
        code: error.code,
        serverMessage: error.message,
      );
    }
    if (error.code == 'address_not_allowed' || status == 403) {
      return AppReachabilityBlock(
        kind: AppReachabilityKind.addressNotAllowed,
        status: status,
        code: error.code,
        serverMessage: error.message,
      );
    }
    if (status == 429) {
      return AppReachabilityBlock(
        kind: AppReachabilityKind.rateLimited,
        status: status,
        code: error.code,
        serverMessage: error.message,
        retryAfter: error.retryAfter,
      );
    }
    if ((status >= 500 && status < 600) || (status == 401 && error.code != 'token_invalid')) {
      return AppReachabilityBlock(
        kind: AppReachabilityKind.serverError,
        status: status,
        code: error.code,
        serverMessage: error.message,
      );
    }
    return null;
  }

  /// Classifies an app-wide reachability refusal on an authenticated API call.
  static AppReachabilityBlock? fromAuthError(ApiException error) {
    final status = error.status;
    if (error.code == 'address_blocked') {
      return AppReachabilityBlock(
        kind: AppReachabilityKind.addressBlocked,
        status: status,
        code: error.code,
        serverMessage: error.message,
      );
    }
    if (error.code == 'address_not_allowed') {
      return AppReachabilityBlock(
        kind: AppReachabilityKind.addressNotAllowed,
        status: status,
        code: error.code,
        serverMessage: error.message,
      );
    }
    if (status == 429 && (error.code.isEmpty || error.code == 'rate_limited')) {
      return AppReachabilityBlock(
        kind: AppReachabilityKind.rateLimited,
        status: status,
        code: error.code,
        serverMessage: error.message,
        retryAfter: error.retryAfter,
      );
    }
    if (error.code == 'permission_service_unavailable' || status == 502 || status == 503 || status == 504) {
      return AppReachabilityBlock(
        kind: AppReachabilityKind.serverError,
        status: status,
        code: error.code,
        serverMessage: error.message,
      );
    }
    return null;
  }

  @override
  bool operator ==(Object other) =>
      other is AppReachabilityBlock &&
      other.kind == kind &&
      other.status == status &&
      other.code == code &&
      other.serverMessage == serverMessage &&
      other.retryAfter == retryAfter &&
      other.certificate == certificate;

  @override
  int get hashCode => Object.hash(kind, status, code, serverMessage, retryAfter, certificate);
}

/// Thrown when app lock is active and refresh token use requires biometrics or
/// the device passcode before contacting the server. Does not sign the phone
/// system out or wipe credentials.
class AppLockRequiredException implements Exception {
  const AppLockRequiredException();

  @override
  String toString() => 'AppLockRequiredException(unlock required before using refresh token)';
}

/// Stored credentials for one native app session bound to an install key.
@immutable
class AppSessionCredentials {
  const AppSessionCredentials({
    required this.sessionId,
    required this.keyId,
    required this.accessToken,
    required this.refreshToken,
    required this.accessExpiresAt,
    required this.refreshExpiresAt,
  });

  factory AppSessionCredentials.fromPair(AppTokenPair pair, {required String keyId}) {
    final accessExp = DateTime.tryParse(pair.accessExpiresAt)?.toUtc();
    final refreshExp = DateTime.tryParse(pair.refreshExpiresAt)?.toUtc();
    if (pair.sessionId.isEmpty ||
        pair.accessToken.isEmpty ||
        pair.refreshToken.isEmpty ||
        accessExp == null ||
        refreshExp == null) {
      throw const ApiException(ApiFailure.badAnswer, message: 'invalid app token pair');
    }
    return AppSessionCredentials(
      sessionId: pair.sessionId,
      keyId: validateInstallKeyId(keyId),
      accessToken: pair.accessToken,
      refreshToken: pair.refreshToken,
      accessExpiresAt: accessExp,
      refreshExpiresAt: refreshExp,
    );
  }

  static const storageKind = 'app_session';

  final String sessionId;
  final String keyId;
  final String accessToken;
  final String refreshToken;
  final DateTime accessExpiresAt;
  final DateTime refreshExpiresAt;

  /// Decodes what [encode] wrote. Returns null for empty, corrupt or legacy
  /// cookie-jar entries so the app never falls back to browser cookies.
  static AppSessionCredentials? decode(String? raw) {
    if (raw == null || raw.isEmpty) return null;
    try {
      final decoded = jsonDecode(raw);
      if (decoded is! Map<String, Object?>) return null;
      if (decoded['kind'] != storageKind) return null;
      final sessionId = decoded['session_id'];
      final keyId = decoded['key_id'];
      final access = decoded['access_token'];
      final refresh = decoded['refresh_token'];
      final accessExpStr = decoded['access_expires_at'];
      final refreshExpStr = decoded['refresh_expires_at'];
      if (sessionId is! String ||
          sessionId.isEmpty ||
          keyId is! String ||
          keyId.isEmpty ||
          access is! String ||
          access.isEmpty ||
          refresh is! String ||
          refresh.isEmpty ||
          accessExpStr is! String ||
          refreshExpStr is! String) {
        return null;
      }
      final accessExp = DateTime.tryParse(accessExpStr)?.toUtc();
      final refreshExp = DateTime.tryParse(refreshExpStr)?.toUtc();
      if (accessExp == null || refreshExp == null) return null;
      validateInstallKeyId(keyId);
      return AppSessionCredentials(
        sessionId: sessionId,
        keyId: keyId,
        accessToken: access,
        refreshToken: refresh,
        accessExpiresAt: accessExp,
        refreshExpiresAt: refreshExp,
      );
    } on Object {
      return null;
    }
  }

  /// Reports whether [raw] looks like a legacy cookie-only session entry.
  static bool isLegacyCookieSession(String? raw) {
    if (raw == null || raw.isEmpty) return false;
    try {
      final decoded = jsonDecode(raw);
      return decoded is Map<String, Object?> && decoded['kind'] != storageKind && decoded['neopbx.sid'] is String;
    } on Object {
      return false;
    }
  }

  String encode() => jsonEncode({
    'kind': storageKind,
    'session_id': sessionId,
    'key_id': keyId,
    'access_token': accessToken,
    'refresh_token': refreshToken,
    'access_expires_at': accessExpiresAt.toUtc().toIso8601String(),
    'refresh_expires_at': refreshExpiresAt.toUtc().toIso8601String(),
  });

  @override
  bool operator ==(Object other) =>
      other is AppSessionCredentials &&
      other.sessionId == sessionId &&
      other.keyId == keyId &&
      other.accessToken == accessToken &&
      other.refreshToken == refreshToken &&
      other.accessExpiresAt == accessExpiresAt &&
      other.refreshExpiresAt == refreshExpiresAt;

  @override
  int get hashCode => Object.hash(sessionId, keyId, accessToken, refreshToken, accessExpiresAt, refreshExpiresAt);

  /// Never includes access or refresh tokens.
  @override
  String toString() =>
      'AppSessionCredentials(sessionId: $sessionId, keyId: $keyId, accessExpiresAt: ${accessExpiresAt.toIso8601String()})';
}

/// What the app knows of a refresh token it sent while the pair after it is
/// not stored yet (#1189, #1832).
@immutable
class SpentNote {
  const SpentNote(this.sentAt, {this.sends = 1, this.rotated = false});

  /// When the last request with the token went out, on the server's clock.
  final DateTime sentAt;

  /// How many requests with the token may have reached the server.
  final int sends;

  /// Whether the server answered with the pair after it: the token is spent
  /// for good, and only that pair (in memory, not stored) works.
  final bool rotated;

  SpentNote copyWith({DateTime? sentAt, int? sends, bool? rotated}) =>
      SpentNote(sentAt ?? this.sentAt, sends: sends ?? this.sends, rotated: rotated ?? this.rotated);

  @override
  bool operator ==(Object other) =>
      other is SpentNote && other.sentAt == sentAt && other.sends == sends && other.rotated == rotated;

  @override
  int get hashCode => Object.hash(sentAt, sends, rotated);

  @override
  String toString() => 'SpentNote(${sentAt.toIso8601String()}, sends: $sends, rotated: $rotated)';

  /// One line: `<hash> <ms since 1970> <sends> <s|->`. A line of the form
  /// before #1832 (`<hash> <ms> <r|-><s|->`) reads as one send.
  String line(String hash) => '$hash ${sentAt.millisecondsSinceEpoch} $sends ${rotated ? 's' : '-'}';

  static (String, SpentNote)? parse(String line) {
    final m = RegExp(r'^([0-9a-f]{64}) (\d{1,16}) (?:(\d{1,6}) ([s-])|[r-]([s-]))$').firstMatch(line.trim());
    if (m == null) return null;
    final at = DateTime.fromMillisecondsSinceEpoch(int.parse(m[2]!), isUtc: true);
    final sends = m[3] == null ? 1 : int.parse(m[3]!);
    return (m[1]!, SpentNote(at, sends: max(sends, 1), rotated: (m[4] ?? m[5]) == 's'));
  }
}

/// Where the app notes the refresh tokens it sends while the pair after
/// them is not stored yet (#1189): outside the secret store, and only their
/// hashes, no secret. Each session has notes of its own, so a session's
/// notes never touch another's. What they say decides whether a token may
/// go out again ([AppSessionManager.spentNotes]).
abstract interface class SpentTokenNotes {
  /// The notes of the tokens of [sessionId] on [systemId], by hash. Notes it
  /// can't make sense of (a damaged file) are put aside, logged, and the
  /// session starts with none. Throws when they can't be read at all.
  Future<Map<String, SpentNote>> read(String systemId, String sessionId);

  /// Notes [note] for [tokenHash] for good before it returns; throws when
  /// it can't.
  Future<void> put(String systemId, String sessionId, String tokenHash, SpentNote note);

  /// Drops the note of [tokenHash].
  Future<void> remove(String systemId, String sessionId, String tokenHash);

  /// Drops every note of [sessionId] without reading them (a damaged file
  /// too).
  Future<void> drop(String systemId, String sessionId);

  /// What went wrong last, in words for the diagnostics; null while the
  /// notes work.
  String? get problem;
}

/// A token's hash for [SpentTokenNotes].
String spentTokenHash(String token) => sha256.convert(utf8.encode(token)).toString();

/// What [SpentTokenNotes] tells the log and the diagnostics.
enum SpentNotesProblem {
  /// The notes could not be made sense of; they were put aside.
  damaged('the notes of a session were damaged and were put aside'),

  /// The notes could not be read.
  unreadable('the notes of a session could not be read'),

  /// The notes could not be written: renewals go without them, and a lost
  /// answer to a renewal is not tried again.
  unwritable('the notes of a session could not be written; renewals go without them');

  const SpentNotesProblem(this.words);
  final String words;
}

/// The hook [SpentTokenNotes] reports problems to (the app's log).
typedef SpentNotesReport = void Function(SpentNotesProblem problem, Object? error);

/// [SpentTokenNotes] in memory: tests, and where nothing outlives the app.
class MemorySpentTokenNotes implements SpentTokenNotes {
  final notes = <(String, String), Map<String, SpentNote>>{};

  /// Makes [put] fail, as an unwritable folder does.
  bool refuseWrites = false;

  /// Makes [read] fail, as an unreadable folder does.
  bool refuseReads = false;

  @override
  String? problem;

  @override
  Future<Map<String, SpentNote>> read(String systemId, String sessionId) async {
    if (refuseReads) throw const FileSystemException('notes not readable');
    return {...?notes[(systemId, sessionId)]};
  }

  @override
  Future<void> put(String systemId, String sessionId, String tokenHash, SpentNote note) async {
    if (refuseWrites) throw const FileSystemException('notes folder not writable');
    (notes[(systemId, sessionId)] ??= {})[tokenHash] = note;
  }

  @override
  Future<void> remove(String systemId, String sessionId, String tokenHash) async {
    if (refuseWrites) throw const FileSystemException('notes folder not writable');
    final of = notes[(systemId, sessionId)];
    of?.remove(tokenHash);
    if (of != null && of.isEmpty) notes.remove((systemId, sessionId));
  }

  @override
  Future<void> drop(String systemId, String sessionId) async {
    notes.remove((systemId, sessionId));
  }
}

/// [SpentTokenNotes] whose lines live in some text, one text per session:
/// a file on a computer, a preference on a phone.
abstract class _LineNotes implements SpentTokenNotes {
  _LineNotes(this.report);

  final SpentNotesReport? report;

  @override
  String? problem;

  /// The text for [key]; throws [FormatException] when it is not text.
  Future<String?> load(String key);
  Future<void> save(String key, String? text);

  /// Keeps damaged notes out of the way, for a look later.
  Future<void> putAside(String key);

  static String _key(String systemId, String sessionId) =>
      '${spentTokenHash(systemId).substring(0, 16)}-${spentTokenHash(sessionId).substring(0, 16)}';

  void _report(SpentNotesProblem p, Object? error) {
    problem = p.words;
    report?.call(p, error);
  }

  @override
  Future<Map<String, SpentNote>> read(String systemId, String sessionId) async {
    final key = _key(systemId, sessionId);
    String? text;
    try {
      text = await load(key);
    } on FormatException catch (e) {
      await _setAside(key, e);
      return {};
    } on Object catch (e) {
      _report(SpentNotesProblem.unreadable, e);
      rethrow;
    }
    final out = <String, SpentNote>{};
    for (final line in (text ?? '').split('\n')) {
      if (line.trim().isEmpty) continue;
      final parsed = SpentNote.parse(line);
      if (parsed == null) {
        // Damage from outside (the writes replace the file as a whole): a
        // note it can't read could be the one of the token in use.
        await _setAside(key, null);
        return {};
      }
      out[parsed.$1] = parsed.$2;
    }
    return out;
  }

  Future<void> _setAside(String key, Object? error) async {
    _report(SpentNotesProblem.damaged, error);
    try {
      await putAside(key);
    } on Object {
      // Written over by the next note.
    }
  }

  Future<void> _write(String key, Map<String, SpentNote> notes) async {
    try {
      if (notes.isEmpty) return await save(key, null);
      final lines = [for (final e in notes.entries) e.value.line(e.key)]..sort();
      await save(key, '${lines.join('\n')}\n');
    } on Object catch (e) {
      _report(SpentNotesProblem.unwritable, e);
      rethrow;
    }
  }

  @override
  Future<void> put(String systemId, String sessionId, String tokenHash, SpentNote note) async {
    final key = _key(systemId, sessionId);
    await _write(key, {...await read(systemId, sessionId), tokenHash: note});
    problem = null;
  }

  @override
  Future<void> remove(String systemId, String sessionId, String tokenHash) async {
    final key = _key(systemId, sessionId);
    final now = await read(systemId, sessionId);
    if (now.remove(tokenHash) != null) await _write(key, now);
  }

  @override
  Future<void> drop(String systemId, String sessionId) => save(_key(systemId, sessionId), null);
}

/// [SpentTokenNotes] as one small file per session in [directory] on a
/// computer, replaced as a whole so a crash leaves the old file or the new
/// one. Outside Windows the folder is the account's alone (700) and each
/// file too (600).
class FileSpentTokenNotes extends _LineNotes {
  FileSpentTokenNotes(this.directory, {SpentNotesReport? report}) : super(report);

  final String directory;
  bool _folderReady = false;

  File _file(String key) => File('$directory${Platform.pathSeparator}spent-$key');

  @override
  Future<String?> load(String key) async {
    final f = _file(key);
    if (!f.existsSync()) return null;
    // Bytes that are no UTF-8 throw a FormatException: damaged.
    return utf8.decode(await f.readAsBytes());
  }

  @override
  Future<void> save(String key, String? text) async {
    final f = _file(key);
    if (text == null) {
      if (f.existsSync()) await f.delete();
      return;
    }
    await _folder();
    final next = File('${f.path}.new');
    await next.writeAsString('', flush: true);
    await _ownerOnly(next.path, '600');
    await next.writeAsString(text, flush: true);
    await next.rename(f.path);
  }

  @override
  Future<void> putAside(String key) async {
    final f = _file(key);
    if (f.existsSync()) await f.rename('${f.path}.damaged-${DateTime.now().millisecondsSinceEpoch}');
  }

  Future<void> _folder() async {
    if (_folderReady && Directory(directory).existsSync()) return;
    await Directory(directory).create(recursive: true);
    await _ownerOnly(directory, '700');
    _folderReady = true;
  }

  static Future<void> _ownerOnly(String path, String mode) async {
    if (Platform.isWindows) return;
    final r = await Process.run('chmod', [mode, path]);
    if (r.exitCode != 0) throw FileSystemException('chmod $mode failed', path);
  }
}

/// [SpentTokenNotes] in the app's preferences on a phone, where a crash or a
/// lost answer can leave a token sent with no pair stored after it too.
class PreferencesSpentTokenNotes extends _LineNotes {
  PreferencesSpentTokenNotes({required this._get, required this._set, SpentNotesReport? report}) : super(report);

  final Future<String?> Function(String key) _get;
  final Future<void> Function(String key, String? value) _set;

  static String _pref(String key) => 'spent_notes.$key';

  @override
  Future<String?> load(String key) => _get(_pref(key));

  @override
  Future<void> save(String key, String? text) => _set(_pref(key), text);

  @override
  Future<void> putAside(String key) => _set(_pref(key), null);
}

/// Gate invoked before using the refresh token. Returns true if refresh may
/// proceed, false if app lock denied or cancelled unlock.
typedef RefreshGate = Future<bool> Function();

/// Serializes refresh operations per phone system across callers and isolates.
abstract interface class SessionRefreshLock {
  Future<T> runExclusive<T>(String systemId, Future<T> Function() action);
}

/// The process that holds the refresh lock: this one, another that lives
/// (also suspended) or is gone, or unknown when the system can't say.
enum _Holder { here, lives, gone, unknown }

/// In-isolate + cross-isolate exclusive lock per phone system.
///
/// Within one isolate, calls queue in FIFO order. Across isolates and
/// processes, numbered files under the directory order them: whoever creates
/// `refresh_<system>.<n>.lock` with `O_CREAT | O_EXCL` holds the lock, and
/// ends it by renaming that file to `.free`. The next holder, also one that
/// takes over from a holder that died, creates number n + 1 and removes the
/// lower ones. The file with the highest number is never removed, so a
/// number that was used is never good again: a waiter that comes late with it
/// sees a higher one and starts over. A holder touches only its own file.
///
/// Whether another process still holds the lock is the system's to say: the
/// holder also has a lock of the system on `refresh_<system>.<n>.alive`,
/// which ends with its process and stays while that is suspended. So a waiter
/// takes over from a crashed process at once and from a suspended one never
/// (#2660). The `.lock` file names the holder's process once that lock is
/// there. On iOS the app has one process at a time and no such lock: iOS may
/// end an app that keeps one while suspended. Another process than this one
/// is gone there.
///
/// Between isolates of one process, and where the system gives no lock, the
/// lease decides: a holder renews its file's time while it runs, and a waiter
/// takes over when it saw no renewal for [leaseDuration], or for a fifth of
/// it when the time is older than [leaseDuration] already. It measures that
/// itself, so a clock that jumps ends no live lease. In its own process a
/// waiter waits for half of [leaseDuration] only: isolates of one process are
/// suspended together, so a holder there that misses its renewals ended.
///
/// A waiter gives up early on a suspended process, which may stay so for long:
/// when the time is older than half of [leaseDuration] and saw no renewal for
/// a fifth of it. The refresh is tried again later.
class FileSessionRefreshLock implements SessionRefreshLock {
  FileSessionRefreshLock(
    this._directoryProvider, {
    this.leaseDuration = const Duration(seconds: 30),
    this.acquireTimeout = const Duration(seconds: 35),
    this.pollInterval = const Duration(milliseconds: 25),
    DateTime Function()? clock,
    Duration Function()? elapsed,
    this._pause = Future<void>.delayed,
    bool? oneProcess,
  }) : _clock = clock ?? DateTime.now,
       _elapsed = elapsed ?? _sinceStart,
       _oneProcess = oneProcess ?? Platform.isIOS;

  final Future<String?> Function() _directoryProvider;

  /// Whether the app never has two processes at once (iOS).
  final bool _oneProcess;
  final Duration leaseDuration;
  final Duration acquireTimeout;
  final Duration pollInterval;
  final DateTime Function() _clock;

  /// A clock that never jumps, for how long a waiter has waited, and the pause between two looks.
  final Duration Function() _elapsed;
  final Future<void> Function(Duration) _pause;
  static final _started = Stopwatch()..start();
  static Duration _sinceStart() => _started.elapsed;

  final _localQueues = <String, Future<void>>{};

  @override
  Future<T> runExclusive<T>(String systemId, Future<T> Function() action) {
    final previous = _localQueues[systemId] ?? Future<void>.value();
    final completer = Completer<void>();
    final nextQueue = previous.whenComplete(() => completer.future);
    _localQueues[systemId] = nextQueue;

    return previous.then((_) async {
      try {
        return await _runWithFileLock(systemId, action);
      } finally {
        completer.complete();
        if (identical(_localQueues[systemId], nextQueue)) {
          unawaited(_localQueues.remove(systemId));
        }
      }
    });
  }

  Future<T> _runWithFileLock<T>(String systemId, Future<T> Function() action) async {
    final dirPath = await _directoryProvider();
    if (dirPath == null || dirPath.isEmpty) {
      return action();
    }
    final hash = sha256.convert(utf8.encode(systemId)).toString().substring(0, 24);
    final File held;
    final RandomAccessFile? alive;
    try {
      final dir = Directory(dirPath);
      if (!dir.existsSync()) await dir.create(recursive: true);
      held = await _acquire(dir, 'refresh_$hash');
      alive = _showAlive(held);
    } on FileSystemException {
      // Lock directory unavailable (for example read-only test environment):
      // fall back to in-isolate lock only.
      return action();
    }

    // Keep the lease alive while this isolate runs awake (for example waiting
    // on an interactive biometric prompt). OS suspension pauses Dart timers so
    // a suspended holder's lease still ends.
    final renewEvery = Duration(milliseconds: max(10, leaseDuration.inMilliseconds ~/ 10));
    final heartbeat = Timer.periodic(renewEvery, (_) => _renew(held));
    try {
      return await action();
    } finally {
      heartbeat.cancel();
      try {
        held.renameSync('${held.path.substring(0, held.path.length - '.lock'.length)}.free');
      } on FileSystemException {
        // Another one took over meanwhile and removed the file.
      }
      if (alive != null) {
        try {
          alive.closeSync();
        } on FileSystemException {
          // The lock ends with the process at the latest.
        }
        _remove(_aliveOf(held));
      }
    }
  }

  static File _aliveOf(File held) => File('${held.path.substring(0, held.path.length - '.lock'.length)}.alive');

  /// Takes the system's lock that shows this process lives, then names the
  /// process in [held]. Null, and no name, where the system gives no lock.
  RandomAccessFile? _showAlive(File held) {
    RandomAccessFile? alive;
    try {
      if (!_oneProcess) {
        alive = _aliveOf(held).openSync(mode: FileMode.append);
        alive.lockSync(FileLock.exclusive);
      }
      held.writeAsStringSync('$pid', flush: true);
      _renew(held);
      return alive;
    } on FileSystemException {
      try {
        alive?.closeSync();
      } on FileSystemException {
        // Nothing to give back.
      }
      return null;
    }
  }

  /// What the system says of the process that holds [held].
  _Holder _holderOf(File held) {
    try {
      final holder = int.tryParse(held.readAsStringSync());
      // This process's own lock must not be tried: closing the file again
      // would give it up on Linux, Android and macOS
      if (holder == null) return _Holder.unknown;
      if (holder == pid) return _Holder.here;
      if (_oneProcess) return _Holder.gone;
      final file = _aliveOf(held);
      if (!file.existsSync()) return _Holder.unknown;
      final alive = file.openSync(mode: FileMode.append);
      try {
        alive.lockSync(FileLock.exclusive);
        return _Holder.gone;
      } on FileSystemException {
        return _Holder.lives;
      } finally {
        alive.closeSync();
      }
    } on FileSystemException {
      return _Holder.unknown;
    }
  }

  /// Waits for the lock and returns the file that holds it.
  Future<File> _acquire(Directory dir, String name) async {
    final start = _elapsed();
    // The holder's file as last seen, and how long it has stayed so
    (int, DateTime)? seen;
    var unchanged = Duration.zero;
    var lastLook = Duration.zero;
    // What the system last said of the holder with that number, and when
    (int, _Holder)? holder;
    var asked = Duration.zero;
    while (true) {
      final top = _highest(dir, name);
      var takeOver = top.free;
      if (!takeOver) {
        final held = File('${dir.path}${Platform.pathSeparator}$name.${top.number}.lock');
        final modified = held.statSync();
        final now = _elapsed() - start;
        if (holder?.$1 != top.number ||
            holder?.$2 == _Holder.unknown ||
            now - asked > const Duration(milliseconds: 250)) {
          holder = (top.number, _holderOf(held));
          asked = now;
        }
        if (seen != (top.number, modified.modified)) {
          seen = (top.number, modified.modified);
          unchanged = Duration.zero;
        } else {
          // A device that slept counts as one short look: the holder slept too
          final step = now - lastLook;
          unchanged += step < pollInterval * 8 ? step : pollInterval * 8;
        }
        lastLook = now;
        final age = _clock().difference(modified.modified);
        if (modified.type != FileSystemEntityType.notFound) {
          switch (holder!.$2) {
            case _Holder.gone:
              takeOver = true;
            case _Holder.lives:
              if (age > leaseDuration ~/ 2 && unchanged > leaseDuration ~/ 5) {
                throw const ApiException(ApiFailure.network, message: 'the process with the refresh lock is suspended');
              }
            case _Holder.here || _Holder.unknown:
              final lease = holder.$2 == _Holder.here ? leaseDuration ~/ 2 : leaseDuration;
              takeOver = unchanged > (age > leaseDuration ? leaseDuration ~/ 5 : lease);
          }
        }
      }
      if (takeOver) {
        final file = await _take(dir, name, top.number + 1);
        if (file != null) return file;
        continue;
      }
      if (_elapsed() - start > acquireTimeout) {
        throw const ApiException(ApiFailure.network, message: 'timed out waiting for session refresh lock');
      }
      await _pause(pollInterval);
    }
  }

  /// Creates the file with [number] and returns it when that makes this one
  /// the holder, null when another one was first.
  Future<File?> _take(Directory dir, String name, int number) async {
    final file = File('${dir.path}${Platform.pathSeparator}$name.$number.lock');
    try {
      await file.create(exclusive: true);
    } on PathExistsException {
      return null;
    }
    final top = _highest(dir, name);
    if (top.number != number || top.free) {
      // The number was used before, and is gone for good
      _remove(file);
      return null;
    }
    _renew(file);
    for (final (path, n, _) in _files(dir, name)) {
      if (n < number) {
        _remove(File(path));
        _remove(File('${dir.path}${Platform.pathSeparator}$name.$n.alive'));
      }
    }
    return file;
  }

  /// The highest number of [name] and whether its holder ended; (0, free)
  /// before the first.
  ({int number, bool free}) _highest(Directory dir, String name) {
    var number = 0;
    var free = true;
    for (final (_, n, ended) in _files(dir, name)) {
      if (n > number) {
        number = n;
        free = ended;
      } else if (n == number) {
        free = free || ended;
      }
    }
    return (number: number, free: free);
  }

  /// The files of [name]: path, number and whether the holder ended.
  Iterable<(String, int, bool)> _files(Directory dir, String name) sync* {
    final pattern = RegExp('^${RegExp.escape(name)}\\.(\\d{1,15})\\.(lock|free)\$');
    for (final entry in dir.listSync(followLinks: false)) {
      final m = pattern.firstMatch(entry.path.split(RegExp(r'[/\\]')).last);
      if (m != null) yield (entry.path, int.parse(m[1]!), m[2] == 'free');
    }
  }

  void _renew(File file) {
    try {
      file.setLastModifiedSync(_clock());
    } on FileSystemException {
      // Another one took over and removed the file, or it can't be renewed.
    }
  }

  void _remove(File file) {
    try {
      file.deleteSync();
    } on FileSystemException {
      // Another one removed it first; a lower number means nothing anyway.
    }
  }
}

/// In-memory [SessionRefreshLock] for single-isolate unit tests.
class MemorySessionRefreshLock implements SessionRefreshLock {
  final _queues = <String, Future<void>>{};

  @override
  Future<T> runExclusive<T>(String systemId, Future<T> Function() action) {
    final previous = _queues[systemId] ?? Future<void>.value();
    final completer = Completer<void>();
    final nextQueue = previous.whenComplete(() => completer.future);
    _queues[systemId] = nextQueue;
    return previous.then((_) async {
      try {
        return await action();
      } finally {
        completer.complete();
        if (identical(_queues[systemId], nextQueue)) {
          unawaited(_queues.remove(systemId));
        }
      }
    });
  }
}

/// Sends one raw HTTP request without automatic authentication or retries.
typedef RawTransport = Future<ApiResponse> Function(
  String method,
  String path, {
  Map<String, String>? headers,
  ApiBody? body,
  Duration? timeout,
});

/// Manages one phone system's DPoP app session: proof signing, clock-skew
/// calibration, serialized token rotation (in-isolate and across isolates),
/// persisting each new token pair before use (kept in memory and stored again
/// when the store refuses it for a while), a lost answer's token sent again
/// once its proof is stale and with backoff (#1832),
/// app-lock gating of refresh token use, and credential wipe only on the
/// server's 401 or a required update.
class AppSessionManager {
  AppSessionManager({
    required this.systemId,
    required this.address,
    required AppSessionCredentials initialSession,
    required this.keyStore,
    required this.readStored,
    required this.writeStored,
    required this.onRevoked,
    required this._sendRaw,
    this.onReachabilityChanged,
    SessionRefreshLock? lock,
    this.refreshGate,
    DateTime Function()? clock,
    Random? random,
    this.proactiveRefreshMargin = const Duration(seconds: 60),
    this.storeWait = const Duration(seconds: 5),
    this.storeRetry = const Duration(seconds: 30),
    this.storeUnlocked,
    this.spentNotes,
  }) : _session = initialSession,
       _lock = lock ?? MemorySessionRefreshLock(),
       _clock = clock ?? DateTime.now,
       _proofBuilder = DpopProofBuilder(keyStore: keyStore, keyId: initialSession.keyId, clock: clock, random: random);

  final String systemId;
  final ServerAddress address;
  final InstallKeyStore keyStore;
  final Future<AppSessionCredentials?> Function() readStored;

  /// Stores a renewed pair; false when its session ended here (signed out,
  /// replaced by a new sign-in), so it is not stored.
  final Future<bool> Function(AppSessionCredentials session) writeStored;
  final Future<void> Function(AppSignOutReason reason, ApiException? error) onRevoked;
  final void Function(AppReachabilityBlock? block)? onReachabilityChanged;
  final RawTransport _sendRaw;
  final SessionRefreshLock _lock;
  final RefreshGate? refreshGate;
  final DateTime Function() _clock;
  final Duration proactiveRefreshMargin;

  /// How long a refresh waits for the store (a keyring's unlock prompt)
  /// before it goes on with the new pair in memory.
  final Duration storeWait;

  /// The first wait before storing a refused pair again; it doubles up to
  /// ten minutes.
  final Duration storeRetry;

  /// Whether the store takes a write without asking the person (an unlocked
  /// keyring). The retry on [storeRetry]'s timer writes only then, so a
  /// dismissed unlock prompt does not come up again and again (#1190); the
  /// next refresh, which needs the pair anyway, asks once more. Null: the
  /// store never asks.
  final Future<bool> Function()? storeUnlocked;

  /// Notes each refresh token before it is sent and keeps the note until
  /// the pair after it is stored (#1189). A noted token goes out again
  /// (the server answers it again while the pair it got is unused, #1832);
  /// the note tells a reuse answer caused by a lost pair from any other.
  /// Null: no notes (tests).
  final SpentTokenNotes? spentNotes;
  final DpopProofBuilder _proofBuilder;

  AppSessionCredentials _session;
  Duration _clockOffset = Duration.zero;
  Future<AppSessionCredentials>? _inFlight;
  bool _revoked = false;
  AppReachabilityBlock? _reachabilityBlock;

  /// A rotated pair the store has not taken (a locked keyring, an unlock
  /// prompt nobody answered). The server has already spent the refresh token
  /// before it, so this pair is the only one that still works: the session
  /// goes on with it, and it is stored again before the next refresh can
  /// send a token.
  AppSessionCredentials? _unsaved;
  Future<bool> _storing = Future.value(true);
  Future<bool>? _queuedStore;
  Timer? _storeTimer;
  int _storeFailures = 0;
  bool _disposed = false;

  /// Whether the newest token pair waits for the store.
  bool get hasUnsavedSession => _unsaved != null;

  String get sessionId => _session.sessionId;
  String get keyId => _session.keyId;
  bool get isRevoked => _revoked;
  Duration get clockOffset => _clockOffset;
  AppReachabilityBlock? get reachabilityBlock => _reachabilityBlock;

  void recordReachabilityBlock(AppReachabilityBlock block) {
    if (_revoked || _reachabilityBlock == block) return;
    _reachabilityBlock = block;
    onReachabilityChanged?.call(block);
  }

  void clearReachabilityBlock() {
    if (_reachabilityBlock == null) return;
    _reachabilityBlock = null;
    onReachabilityChanged?.call(null);
  }

  /// Current UTC time calibrated against the server's `Date` header when the
  /// phone clock is skewed beyond 15 seconds.
  DateTime get serverNow => _clock().toUtc().add(_clockOffset);

  /// Updates [_clockOffset] from an HTTP `Date` response header.
  void observeServerDate(String? dateHeader) {
    final parsed = _parseHttpDateHeader(dateHeader);
    if (parsed == null) return;
    final diff = parsed.difference(_clock().toUtc());
    _clockOffset = diff.abs() > const Duration(seconds: 15) ? diff : Duration.zero;
  }

  /// Checks whether [dateHeader] shows a >30 s clock difference from [sentAt],
  /// updating [_clockOffset] if so. Returns true when the offset changed enough
  /// to explain a rejected DPoP `iat`.
  bool adjustClockIfSkewed(String? dateHeader, DateTime sentAt) {
    final parsed = _parseHttpDateHeader(dateHeader);
    if (parsed == null) return false;
    final skew = parsed.difference(sentAt.toUtc()).abs();
    if (skew <= const Duration(seconds: 30)) return false;
    _clockOffset = parsed.difference(_clock().toUtc());
    return true;
  }

  /// Returns an access token that is not near expiry, rotating if needed.
  Future<AppSessionCredentials> currentAccessToken() async {
    if (_revoked) {
      throw const ApiException(ApiFailure.refused, status: 401, code: 'token_invalid');
    }
    if (!serverNow.isBefore(_session.accessExpiresAt.subtract(proactiveRefreshMargin))) {
      return refresh(failedAccessToken: _session.accessToken);
    }
    return _session;
  }

  /// Renews the access token when it ends within [ahead].
  Future<void> renewAhead(Duration ahead) async {
    if (_revoked || serverNow.isBefore(_session.accessExpiresAt.subtract(ahead))) return;
    await refresh(failedAccessToken: _session.accessToken);
  }

  /// Builds `Authorization: DPoP ...` and a fresh `DPoP` proof header for
  /// [method] and [path] on [address], rotating proactively when near expiry.
  Future<(Map<String, String> headers, AppSessionCredentials session, DateTime sentAt)> buildAuthHeaders(
    String method,
    String path, {
    bool includeAppVersion = false,
  }) async {
    final creds = await currentAccessToken();
    return buildAuthHeadersFor(method, path, creds, includeAppVersion: includeAppVersion);
  }

  /// Builds headers for a specific [creds] snapshot without triggering refresh.
  Future<(Map<String, String> headers, AppSessionCredentials session, DateTime sentAt)> buildAuthHeadersFor(
    String method,
    String path,
    AppSessionCredentials creds, {
    bool includeAppVersion = false,
  }) async {
    final sentAt = serverNow;
    final proof = await _buildProofOrRevoke(method: method, path: path, token: creds.accessToken, now: sentAt);
    final headers = <String, String>{
      HttpHeaders.authorizationHeader: 'DPoP ${creds.accessToken}',
      'DPoP': proof,
      if (includeAppVersion) 'X-NeoPBX-App-Version': '$appSignInProtocolVersion',
    };
    return (headers, creds, sentAt);
  }

  Future<String> _buildProofOrRevoke({
    required String method,
    required String path,
    required String token,
    required DateTime now,
  }) async {
    try {
      return await _proofBuilder.build(method: method, address: address, path: path, token: token, now: now);
    } on PlatformException catch (e) {
      if (e.code == 'key_not_found') {
        const err = ApiException(ApiFailure.refused, status: 401, code: 'token_invalid');
        clearReachabilityBlock();
        await _triggerRevoked(AppSignOutReason.refreshRefused, err);
        throw err;
      }
      rethrow;
    }
  }

  /// Rotates the token pair via `POST /api/app/refresh`.
  ///
  /// Serialized per phone system in-isolate and across isolates. Re-reads
  /// secure storage inside the lock so a concurrent isolate's already-stored
  /// rotation is reused without replaying a spent refresh token. Persists the
  /// new pair before updating in-memory state or returning it. When an
  /// answer is lost, the old refresh token goes out again on a later call,
  /// after [_resendWait].
  Future<AppSessionCredentials> refresh({String? failedAccessToken}) {
    if (_revoked) {
      return Future.error(const ApiException(ApiFailure.refused, status: 401, code: 'token_invalid'));
    }
    final existing = _inFlight;
    if (existing != null) return existing;
    final hold = _storeHold;
    if (hold != null) return _afterStoreHold(hold, failedAccessToken);

    late final Future<AppSessionCredentials> future;
    future = _runRefresh(failedAccessToken, () {
      if (identical(_inFlight, future)) _inFlight = null;
    });
    _inFlight = future;
    return future;
  }

  /// Whether this manager holds the refresh lock now.
  bool _inLock = false;

  /// Set while the lock stays taken for this manager's own write of a new
  /// pair (an unlock prompt).
  Completer<void>? _storeHold;

  /// A refresh while this manager's new pair still waits for the store: it
  /// waits for that write at most [storeWait], then goes on with the new
  /// pair in memory, whose refresh token is the one the server holds.
  Future<AppSessionCredentials> _afterStoreHold(Completer<void> hold, String? failedAccessToken) async {
    final done = await hold.future.then((_) => true).timeout(storeWait, onTimeout: () => false);
    if (!done) return _unsaved ?? _session;
    return refresh(failedAccessToken: failedAccessToken);
  }

  /// What a sign-out found inside the lock does once the lock is free: the
  /// cleanup takes the same lock.
  Future<void> Function()? _afterLock;

  Future<AppSessionCredentials> _runRefresh(String? failedAccessToken, void Function() clearInFlight) {
    final answer = Completer<AppSessionCredentials>();
    unawaited(() async {
      await Future<void>.value();
      Object? error;
      StackTrace? stack;
      try {
        await _lock.runExclusive(systemId, () async {
          _inLock = true;
          try {
            final next = await _refreshLocked(failedAccessToken);
            answer.complete(next);
            clearInFlight();
            // The lock stays taken while the new pair's write is still on its
            // way (an unlock prompt): another manager of this system, and a
            // sign-out's cleanup, wait for it instead of reading the stored
            // pair, whose token is spent.
            if (_unsaved != null) {
              final hold = _storeHold = Completer<void>();
              try {
                await _storing.then((_) {}, onError: (_) {});
              } finally {
                _storeHold = null;
                hold.complete();
              }
            }
          } finally {
            _inLock = false;
          }
        });
      } on Object catch (e, s) {
        error = e;
        stack = s;
      }
      clearInFlight();
      final after = _afterLock;
      _afterLock = null;
      if (after != null) {
        try {
          await after();
        } on Object {
          // The sign-out reports its own failure.
        }
      }
      if (!answer.isCompleted) answer.completeError(error ?? StateError('refresh ended'), stack);
    }());
    return answer.future;
  }

  Future<AppSessionCredentials> _refreshLocked(String? failedAccessToken) async {
    if (_revoked) {
      throw const ApiException(ApiFailure.refused, status: 401, code: 'token_invalid');
    }

    // All of this refresh's waits for the store together stay within
    // [storeWait], counted from here.
    final storeWaited = Stopwatch()..start();

    // Re-read secure storage inside the cross-isolate lock: another isolate
    // may have already rotated while we waited.
    var stored = await _readLatest(storeWaited);
    if (stored == null) {
      clearReachabilityBlock();
      await _triggerRevoked(AppSignOutReason.refreshRefused, null);
      throw const ApiException(ApiFailure.refused, status: 401, code: 'token_invalid');
    }
    if (stored.refreshToken != _session.refreshToken &&
        (failedAccessToken == null || stored.accessToken != failedAccessToken) &&
        serverNow.isBefore(stored.accessExpiresAt.subtract(proactiveRefreshMargin))) {
      _session = stored;
      clearReachabilityBlock();
      return stored;
    }
    _session = stored;

    // App lock guards the refresh token's use after the configured timeout.
    final gate = refreshGate;
    if (gate != null && !await gate()) {
      throw const AppLockRequiredException();
    }

    // Re-check storage after the app-lock prompt in case another isolate
    // rotated while the unlock dialog was open.
    stored = await _readLatest(storeWaited);
    if (stored == null) {
      clearReachabilityBlock();
      await _triggerRevoked(AppSignOutReason.refreshRefused, null);
      throw const ApiException(ApiFailure.refused, status: 401, code: 'token_invalid');
    }
    if (stored.refreshToken != _session.refreshToken &&
        (failedAccessToken == null || stored.accessToken != failedAccessToken) &&
        serverNow.isBefore(stored.accessExpiresAt.subtract(proactiveRefreshMargin))) {
      _session = stored;
      clearReachabilityBlock();
      return stored;
    }
    _session = stored;

    final oldRefreshToken = _session.refreshToken;
    final sessionId = _session.sessionId;

    // Each request with a refresh token is noted before it goes out, and
    // the note stays until the pair after it is stored (#1189). A token
    // whose answer was lost goes out again: the server answers it again
    // while the pair it got is unused (#1832). It goes only once every
    // proof sent with it is stale, so an earlier request that arrives late
    // can't be taken after a later one, and then with backoff, so lost
    // answers don't use up the server's ten answers again ([_resendWait]).
    // The note keeps the count and the time of the last request, also
    // across a restart, and says whether the server had answered with a
    // pair the keyring then lost, so a reuse answer after it reads as a
    // storage problem, not a stolen token. Only a request that may have
    // reached the server counts: one that provably never left gives its
    // note back. Notes that can't be read or written sign nobody out: the
    // renewal goes on with what this run remembers.
    var notes = spentNotes;
    final hash = spentTokenHash(oldRefreshToken);
    // The note as it is now, and as it was before the attempt under way.
    SpentNote? note = _sends[hash];
    SpentNote? attemptStart;
    Future<bool> write(SpentNote next) async {
      _sends[hash] = next;
      note = next;
      final n = notes;
      if (n == null) return true;
      try {
        await n.put(systemId, sessionId, hash, next);
        return true;
      } on Object {
        return false;
      }
    }

    // The attempt under way never left, or the server answered that it did
    // not rotate: the note is as it was before the attempt.
    Future<void> giveBack() async {
      final previous = attemptStart;
      if (previous == null) {
        _sends.remove(hash);
      } else {
        _sends[hash] = previous;
      }
      note = previous;
      final n = notes;
      if (n == null) return;
      try {
        if (previous == null) {
          await n.remove(systemId, sessionId, hash);
        } else {
          await n.put(systemId, sessionId, hash, previous);
        }
      } on Object {
        // A note that stays only makes the next renewal wait.
      }
    }

    if (notes != null) {
      try {
        note = (await notes.read(systemId, sessionId))[hash] ?? note;
      } on Object {
        notes = null;
      }
    }

    const attemptTimeout = Duration(seconds: 8);
    var clockSkewRetried = false;
    var late = 0;

    while (true) {
      // The proof counts from before the look at the stored pair: when this
      // process is suspended after that look and another one renews, the
      // server refuses the old proof before it looks at the token (#2660).
      final sentAt = serverNow;
      // Everything up to the request: a failure here sent nothing.
      final AppSessionCredentials? latest;
      try {
        // If this isolate was suspended across the lock lease and another
        // isolate rotated the refresh token in storage, adopt that rotation
        // rather than replaying the spent token.
        latest = await _readLatest(storeWaited);
      } on Object {
        await giveBack();
        rethrow;
      }
      if (latest == null) {
        clearReachabilityBlock();
        await _triggerRevoked(AppSignOutReason.refreshRefused, null);
        throw const ApiException(ApiFailure.refused, status: 401, code: 'token_invalid');
      }
      if (latest.refreshToken != oldRefreshToken) {
        _session = latest;
        clearReachabilityBlock();
        return latest;
      }

      final before = note;
      if (before != null) {
        final wait = _resendWait(before);
        final since = sentAt.difference(before.sentAt);
        if (since.isNegative) {
          // A clock stepped back: count the wait from now.
          await write(before.copyWith(sentAt: sentAt));
        }
        if (since.isNegative || since < wait) {
          throw ApiException(
            ApiFailure.network,
            message: 'an earlier renewal may still arrive',
            retryAfter: since.isNegative ? wait : wait - since,
            maybeArrived: false,
          );
        }
      }
      attemptStart = before;
      if (!await write(SpentNote(sentAt, sends: (before?.sends ?? 0) + 1, rotated: before?.rotated ?? false))) {
        notes = null;
      }
      final String proof;
      try {
        proof = await _buildProofOrRevoke(
          method: 'POST',
          path: '/api/app/refresh',
          token: oldRefreshToken,
          now: sentAt,
        );
      } on Object {
        await giveBack();
        rethrow;
      }
      // Suspended or held up since the look at the stored pair: look again
      if (serverNow.difference(sentAt) > _lookAgainAfter) {
        await giveBack();
        if (++late < 3) continue;
        throw const ApiException(ApiFailure.network, message: 'the renewal was held up', maybeArrived: false);
      }
      final headers = <String, String>{
        'DPoP': proof,
        'X-NeoPBX-App-Version': '$appSignInProtocolVersion',
        HttpHeaders.acceptHeader: 'application/json',
      };
      final body = ApiBody.json({'refresh_token': oldRefreshToken});

      ApiResponse response;
      try {
        response = await _sendRaw('POST', '/api/app/refresh', headers: headers, body: body, timeout: attemptTimeout);
      } on ApiException catch (e) {
        if (e.failure != ApiFailure.badAnswer && !e.maybeArrived) {
          // Never left: this attempt spent nothing.
          await giveBack();
        }
        // May have arrived: the note stays, the next renewal waits.
        rethrow;
      }

      // A gateway's answer is told by its status before its body, which a
      // proxy writes as it likes (Caddy empty, nginx HTML, Traefik text).
      // 502 or 503: the server is down behind its proxy (restarting for an
      // update), so nothing reached it: the note goes back and the next
      // refresh renews as usual. A rotation in the very moment the
      // connection broke is answered again. 504: the proxy had the server
      // on the line and gave up waiting, so it may have rotated: the note
      // stays, and the token goes out again once its wait is over.
      if (const {502, 503, 504}.contains(response.status)) {
        final error = readEnvelope(response) ?? ApiException(ApiFailure.refused, status: response.status);
        if (response.status != 504) await giveBack();
        final block = AppReachabilityBlock.fromRefreshError(error);
        if (block != null) recordReachabilityBlock(block);
        throw error;
      }

      final error = readEnvelope(response);
      if (error == null) {
        observeServerDate(response.headers['date']);
        final decoded = response.body.isEmpty ? null : jsonDecode(response.text);
        final data = decoded is Map<String, Object?> ? decoded['data'] : null;
        if (data is! Map<String, Object?>) {
          // The answer is lost: the note stays.
          throw ApiException(ApiFailure.badAnswer, status: response.status, message: 'missing token pair');
        }
        final next = AppSessionCredentials.fromPair(AppTokenPair.fromJson(data), keyId: _session.keyId);
        // Save both new tokens BEFORE using or exposing them. A store that
        // refuses them (or keeps asking past [storeWait]) does not lose them:
        // the old refresh token is spent, so they stay in memory and are
        // stored again later. The old token is spent for good; its note
        // stays until the new pair is stored.
        final n = note;
        if (n != null) await write(n.copyWith(rotated: true));
        _unsaved = next;
        await _storeBounded(storeWaited);
        _session = next;
        clearReachabilityBlock();
        return next;
      }

      // Incomplete or non-JSON body on a broken connection: the answer may
      // be lost. Never trust Date headers here, and classify 403/429/5xx
      // gateway responses without wiping credentials.
      if (error.failure == ApiFailure.badAnswer) {
        final block = AppReachabilityBlock.fromRefreshError(error);
        if (block != null) recordReachabilityBlock(block);
        throw error;
      }

      // Clock skew on proof iat: the server checks DPoP before touching spent
      // state and answers 401 token_invalid, so adjusting clock offset and
      // retrying once is safe.
      if (error.status == 401 &&
          error.code == 'token_invalid' &&
          !clockSkewRetried &&
          (adjustClockIfSkewed(response.headers['date'], sentAt) || serverNow.difference(sentAt) > _lookAgainAfter)) {
        // The server refused the proof before it looked at the token.
        await giveBack();
        clockSkewRetried = true;
        continue;
      }

      observeServerDate(response.headers['date']);

      if (error.status == 400 && error.code == 'app_update_required') {
        await giveBack();
        clearReachabilityBlock();
        await _triggerRevoked(AppSignOutReason.updateRequired, error);
        throw error;
      }

      // Wipe credentials ONLY on the server's answer that the session is
      // gone (401 token_invalid, refresh_reused, session_not_kept). Never wipe
      // on 403 address_not_allowed, 403 address_blocked, 429 rate limits, or
      // 5xx server errors.
      final ended = error.status != 401
          ? null
          : switch (error.code) {
              'token_invalid' => AppSignOutReason.signInUnknown,
              // A pair the server gave and the keyring lost was used: the
              // device lost it, nobody stole it.
              'refresh_reused' when note?.rotated ?? false => AppSignOutReason.renewalNotSaved,
              'refresh_reused' => AppSignOutReason.refreshReused,
              'session_not_kept' => AppSignOutReason.renewalNotSaved,
              _ => null,
            };
      if (ended != null) {
        // The note stays until the sign-out's cleanup is done.
        clearReachabilityBlock();
        await _triggerRevoked(ended, error);
        throw error;
      }

      // Any other answer: this request did not rotate. One before it may
      // have; its note stays then.
      await giveBack();
      final block = AppReachabilityBlock.fromRefreshError(error);
      if (block != null) {
        recordReachabilityBlock(block);
      }
      throw error;
    }
  }

  /// The notes of this run, also where [spentNotes] can't keep them.
  final _sends = <String, SpentNote>{};

  /// How long the server takes a proof after its `iat`, and the margin the
  /// app adds to it.
  static const proofWindow = Duration(seconds: 60);
  static const proofMargin = Duration(seconds: 10);

  /// How old the look at the stored pair may be when the request goes out:
  /// less than the shortest time after which the refresh lock is taken over
  /// from a holder in this process, half of its lease.
  static const _lookAgainAfter = Duration(seconds: 12);

  /// How long after its last request a noted token may go out again: once
  /// the proof of that request is stale, then doubling from 2 minutes up
  /// to 10 (#1832). Ten lost answers in a row take about an hour.
  static Duration _resendWait(SpentNote note) {
    final stale = proofWindow + proofMargin;
    if (note.sends <= 1) return stale;
    final backoff = Duration(minutes: 1 << min(note.sends - 1, 4));
    return backoff > const Duration(minutes: 10) ? const Duration(minutes: 10) : backoff;
  }

  /// The stored pair, or the unsaved one while the store still refuses it:
  /// the stored one is older and its refresh token spent.
  Future<AppSessionCredentials?> _readLatest(Stopwatch storeWaited) async {
    if (_unsaved != null && !await _storeBounded(storeWaited)) return _unsaved;
    return readStored();
  }

  /// Stores the unsaved pair, one write at a time, the newest pair each time.
  /// At most one write waits behind the running one, so a keyring that keeps
  /// refusing does not stack up unlock prompts.
  Future<bool> _store() {
    final queued = _queuedStore;
    if (queued != null) return queued;
    late final Future<bool> run;
    run = _storing.then((_) async {
      if (identical(_queuedStore, run)) _queuedStore = null;
      final pending = _unsaved;
      if (pending == null || _revoked || _disposed) return _unsaved == null;
      bool stored;
      try {
        stored = await writeStored(pending);
      } on Object {
        _storeLater();
        return false;
      }
      if (identical(_unsaved, pending)) {
        _unsaved = null;
        _storeFailures = 0;
        _storeTimer?.cancel();
        _storeTimer = null;
        // The stored pair is the newest: no token of its session before it
        // is on disk. A pair of a session that ended here is not stored,
        // and its notes go with the sign-out's cleanup.
        if (stored) {
          _sends.clear();
          try {
            await spentNotes?.drop(systemId, pending.sessionId);
          } on Object {
            // A note that stays only asks for a sign-in later.
          }
        }
      }
      return _unsaved == null;
    });
    _queuedStore = run;
    _storing = run;
    return run;
  }

  /// [_store], waiting at most what is left of [storeWait] for this refresh;
  /// the write goes on after that.
  Future<bool> _storeBounded(Stopwatch storeWaited) {
    final run = _store();
    final left = storeWait - storeWaited.elapsed;
    if (left <= Duration.zero) return Future.value(false);
    return run.timeout(left, onTimeout: () => false);
  }

  void _storeLater() {
    if (_disposed || _revoked || (_storeTimer?.isActive ?? false)) return;
    final factor = 1 << _storeFailures.clamp(0, 5);
    _storeFailures++;
    final wait = storeRetry * factor;
    const longest = Duration(minutes: 10);
    _storeTimer = Timer(wait > longest ? longest : wait, () {
      _storeTimer = null;
      if (!_disposed) unawaited(_retryStore());
    });
  }

  /// The timer's retry: a write only when it asks the person nothing.
  Future<void> _retryStore() async {
    final unlocked = storeUnlocked;
    if (unlocked != null) {
      bool open;
      try {
        open = await unlocked();
      } on Object {
        open = false;
      }
      if (_disposed || _revoked || _unsaved == null) return;
      if (!open) {
        _storeLater();
        return;
      }
    }
    // Under the refresh lock, as the refresh's own write: a sign-out's
    // cleanup of this system waits for it.
    await _lock.runExclusive(systemId, () async {
      _inLock = true;
      try {
        await _store();
      } finally {
        _inLock = false;
      }
    });
  }

  Future<void> _triggerRevoked(AppSignOutReason reason, ApiException? error) async {
    if (_revoked) return;
    _revoked = true;
    _unsaved = null;
    _storeTimer?.cancel();
    _reachabilityBlock = null;
    _proofBuilder.clearCache();
    if (_inLock) {
      // The sign-out's cleanup takes the refresh lock: it runs once it is free.
      _afterLock = () => onRevoked(reason, error);
      return;
    }
    await onRevoked(reason, error);
  }

  /// Drops cached key material when closing the connection.
  /// A pair that still waits for the store is dropped with the manager (the
  /// repository keeps it for the next connection), so no write lands after
  /// a sign-out.
  void dispose() {
    _disposed = true;
    _unsaved = null;
    _storeTimer?.cancel();
    _proofBuilder.clearCache();
  }
}

DateTime? _parseHttpDateHeader(String? raw) {
  if (raw == null || raw.isEmpty) return null;
  try {
    return HttpDate.parse(raw).toUtc();
  } on Object {
    return null;
  }
}
