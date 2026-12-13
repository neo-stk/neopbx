import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:math';

import 'package:crypto/crypto.dart';
import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart';

import '../platform/install_key.dart';
import 'api_caller.dart';
import 'dpop.dart';
import 'generated/neopbx_api.g.dart';
import 'http_api_caller.dart';
import 'server_address.dart';

/// Why a phone system was signed out on this phone.
enum AppSignOutReason {
  /// Signed in, or signed out manually by the person.
  none(''),

  /// The server refused to renew the session (revoked, expired, password
  /// changed, account disabled, evicted or refresh token reuse detected).
  refreshRefused('refresh_refused'),

  /// The server requires a newer version of the app.
  updateRequired('update_required'),

  /// An older cookie session could not be carried over to app sessions.
  sessionMigrated('session_migrated'),

  /// A renewed token pair could not be saved (the keyring did not take it
  /// before the app ended, or the answer with it was lost): the stored
  /// refresh token may be spent, so it is not sent (#1189).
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
  });

  final AppReachabilityKind kind;
  final int? status;
  final String code;
  final String serverMessage;
  final Duration? retryAfter;

  /// Classifies a non-revoking error on `POST /api/app/refresh`.
  static AppReachabilityBlock? fromRefreshError(ApiException error) {
    final status = error.status;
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
      other.retryAfter == retryAfter;

  @override
  int get hashCode => Object.hash(kind, status, code, serverMessage, retryAfter);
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
/// not stored yet (#1189).
@immutable
class SpentNote {
  const SpentNote(this.sentAt, {this.retried = false, this.rotated = false});

  /// When the first request with the token went out.
  final DateTime sentAt;

  /// Whether its one retry inside the server's grace window went out too.
  final bool retried;

  /// Whether the server answered with the pair after it: the token is spent
  /// for good, and only that pair (in memory, not stored) works.
  final bool rotated;

  SpentNote copyWith({bool? retried, bool? rotated}) =>
      SpentNote(sentAt, retried: retried ?? this.retried, rotated: rotated ?? this.rotated);

  @override
  bool operator ==(Object other) =>
      other is SpentNote && other.sentAt == sentAt && other.retried == retried && other.rotated == rotated;

  @override
  int get hashCode => Object.hash(sentAt, retried, rotated);

  @override
  String toString() => 'SpentNote(${sentAt.toIso8601String()}, retried: $retried, rotated: $rotated)';

  /// One line: `<hash> <ms since 1970> <r|-><s|->`.
  String line(String hash) => '$hash ${sentAt.millisecondsSinceEpoch} ${retried ? 'r' : '-'}${rotated ? 's' : '-'}';

  static (String, SpentNote)? parse(String line) {
    final m = RegExp(r'^([0-9a-f]{64}) (\d{1,16}) ([r-])([s-])$').firstMatch(line.trim());
    if (m == null) return null;
    final at = DateTime.fromMillisecondsSinceEpoch(int.parse(m[2]!), isUtc: true);
    return (m[1]!, SpentNote(at, retried: m[3] == 'r', rotated: m[4] == 's'));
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

/// In-isolate + cross-isolate exclusive lock per phone system.
///
/// Within one isolate, calls queue in FIFO order. Across isolates (or separate
/// processes), an atomic `O_CREAT | O_EXCL` lock file under [directoryProvider]
/// serializes refreshes and recovers from crashed holders after [leaseDuration].
class FileSessionRefreshLock implements SessionRefreshLock {
  FileSessionRefreshLock(
    this._directoryProvider, {
    this.leaseDuration = const Duration(seconds: 30),
    this.acquireTimeout = const Duration(seconds: 35),
    this.pollInterval = const Duration(milliseconds: 25),
    DateTime Function()? clock,
  }) : _clock = clock ?? DateTime.now;

  final Future<String?> Function() _directoryProvider;
  final Duration leaseDuration;
  final Duration acquireTimeout;
  final Duration pollInterval;
  final DateTime Function() _clock;
  final _localQueues = <String, Future<void>>{};
  final _ownerId = randomDpopJti(Random.secure());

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
    final dir = Directory(dirPath);
    if (!dir.existsSync()) {
      await dir.create(recursive: true);
    }
    final hash = sha256.convert(utf8.encode(systemId)).toString().substring(0, 24);
    final lockFile = File('${dir.path}${Platform.pathSeparator}refresh_$hash.lock');
    final deadline = _clock().toUtc().add(acquireTimeout);
    var acquired = false;

    while (!acquired) {
      try {
        await lockFile.create(exclusive: true);
        acquired = true;
        await _writeLease(lockFile);
      } on PathExistsException {
        if (await _isStale(lockFile)) {
          try {
            await lockFile.delete();
          } on FileSystemException {
            // Another isolate deleted it first; retry.
          }
          continue;
        }
        if (!_clock().toUtc().isBefore(deadline)) {
          throw const ApiException(ApiFailure.network, message: 'timed out waiting for session refresh lock');
        }
        await Future<void>.delayed(pollInterval);
      } on FileSystemException {
        // Lock directory unavailable (for example read-only test environment):
        // fall back to in-isolate lock only.
        return action();
      }
    }

    // Keep the lease alive while this isolate runs awake (for example waiting
    // on an interactive biometric prompt). OS suspension pauses Dart timers so
    // a suspended holder's lease still expires after [leaseDuration].
    final renewEvery = Duration(milliseconds: max(50, leaseDuration.inMilliseconds ~/ 3));
    var renewing = false;
    final heartbeat = Timer.periodic(renewEvery, (_) {
      if (renewing) return;
      renewing = true;
      unawaited(
        _renewLeaseIfOwned(lockFile).whenComplete(() {
          renewing = false;
        }),
      );
    });

    try {
      return await action();
    } finally {
      heartbeat.cancel();
      try {
        if (lockFile.existsSync() && await _ownedBySelfOrEmpty(lockFile)) {
          await lockFile.delete();
        }
      } on FileSystemException {
        // Best-effort cleanup.
      }
    }
  }

  Future<void> _writeLease(File lockFile) async {
    final expiresAtMs = _clock().toUtc().add(leaseDuration).millisecondsSinceEpoch;
    await lockFile.writeAsString(jsonEncode({'owner': _ownerId, 'expires_ms': expiresAtMs}), flush: true);
  }

  Future<void> _renewLeaseIfOwned(File lockFile) async {
    try {
      if (!lockFile.existsSync()) return;
      if (await _ownedBySelf(lockFile)) {
        await _writeLease(lockFile);
      }
    } on Object {
      // Best-effort renewal.
    }
  }

  Future<bool> _ownedBySelf(File lockFile) async {
    try {
      final content = await lockFile.readAsString();
      if (content.isEmpty) return false;
      final decoded = jsonDecode(content);
      return decoded is Map<String, Object?> && decoded['owner'] == _ownerId;
    } on Object {
      return false;
    }
  }

  Future<bool> _ownedBySelfOrEmpty(File lockFile) async {
    try {
      final content = await lockFile.readAsString();
      if (content.isEmpty) return true;
      final decoded = jsonDecode(content);
      return decoded is Map<String, Object?> && decoded['owner'] == _ownerId;
    } on FormatException {
      return false;
    } on Object {
      return false;
    }
  }

  Future<bool> _isStale(File lockFile) async {
    final nowMs = _clock().toUtc().millisecondsSinceEpoch;
    try {
      final stat = lockFile.statSync();
      if (stat.type == FileSystemEntityType.notFound) return false;
      final content = await lockFile.readAsString();
      if (content.isNotEmpty) {
        try {
          final decoded = jsonDecode(content);
          if (decoded is Map<String, Object?> && decoded['expires_ms'] is int) {
            return nowMs > (decoded['expires_ms']! as int);
          }
        } on FormatException {
          // Truncated or corrupt lock payload after a crash: fall back to mtime.
        }
      }
      // File created without valid payload: stale after full lease duration.
      return nowMs - stat.modified.toUtc().millisecondsSinceEpoch > leaseDuration.inMilliseconds;
    } on Object {
      return false;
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
/// when the store refuses it for a while), single lost-answer retry inside
/// the server's 20-second grace window, app-lock gating of refresh token use,
/// and credential wipe only on explicit token invalidation or required update.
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
    this.graceWindow = const Duration(seconds: 20),
    this.retryLeaveBy = const Duration(seconds: 15),
    this.retryMargin = const Duration(seconds: 1),
    Duration Function()? monotonic,
    this.storeWait = const Duration(seconds: 5),
    this.storeRetry = const Duration(seconds: 30),
    this.storeUnlocked,
    this.spentNotes,
  }) : _session = initialSession,
       _lock = lock ?? MemorySessionRefreshLock(),
       _clock = clock ?? DateTime.now,
       _monotonic = monotonic ?? _runClock,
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
  final Duration graceWindow;

  /// A retry after a lost answer leaves at most this long after the first
  /// request with its token, and gives up [retryMargin] before
  /// [graceWindow] ends, so it arrives while the server still takes it.
  final Duration retryLeaveBy;
  final Duration retryMargin;

  /// Time on the monotonic clock (a stopwatch); a step of the wall clock
  /// leaves it alone.
  final Duration Function() _monotonic;
  static final Stopwatch _run = Stopwatch()..start();
  static Duration _runClock() => _run.elapsed;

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
  /// the pair after it is stored (#1189): a token goes out once more only
  /// inside [graceWindow] after its first request, also after a restart,
  /// and never once the server answered with the pair after it. Null: no
  /// notes (tests), and the one retry inside [graceWindow] within this
  /// refresh only.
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
  /// new pair before updating in-memory state or returning it. Retries once
  /// with the old refresh token inside [graceWindow] when a response is lost.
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

  /// Ends this session here without sending [token]: it may be spent.
  Future<Never> _renewalNotSaved() async {
    clearReachabilityBlock();
    await _triggerRevoked(AppSignOutReason.renewalNotSaved, null);
    throw const ApiException(ApiFailure.refused, status: 401, code: 'token_invalid');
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

    // Each refresh token is noted before it goes out, and the note stays
    // until the pair after it is stored (#1189). The server takes a token
    // again only inside its grace window after the first request with it,
    // so a token whose answer was lost (or whose sender ended) goes out once
    // more while that retry can still arrive inside the window, counted from
    // that first request and also after a restart; never after it, never a
    // second time, and never once the server is known to have answered with
    // the pair after it. Then the person signs in again: sending it would
    // read as a stolen token and end the session with a reuse entry in the
    // audit log. Only a request that may have reached the server counts:
    // one that provably never left gives its note back.
    //
    // Notes that can't be read or written sign nobody out: the renewal goes
    // without them, as before notes, and a lost answer is not tried again.
    var notes = spentNotes;
    final hash = spentTokenHash(oldRefreshToken);
    // The note as it is now, as it was before this refresh, and as it was
    // before the attempt under way.
    SpentNote? note;
    SpentNote? before;
    SpentNote? attemptStart;
    // Whether a request with this token may have reached the server already.
    var outcomeUnknown = false;
    Future<bool> write(SpentNote next) async {
      final n = notes;
      if (n == null) return true;
      try {
        await n.put(systemId, sessionId, hash, next);
        note = next;
        return true;
      } on Object {
        return false;
      }
    }

    // The attempt under way never left, or the server answered that it did
    // not rotate: the note is as it was before the attempt.
    Future<void> giveBack() async {
      final n = notes;
      if (n == null) return;
      final previous = attemptStart;
      try {
        if (previous == null) {
          await n.remove(systemId, sessionId, hash);
        } else {
          await n.put(systemId, sessionId, hash, previous);
        }
        note = previous;
      } on Object {
        // A note that stays only asks for a sign-in later.
      }
    }

    if (notes != null) {
      try {
        before = (await notes.read(systemId, sessionId))[hash];
      } on Object {
        notes = null;
      }
    }
    if (notes != null) {
      note = before;
      attemptStart = before;
      if (before != null) {
        // Sent before and no pair after it stored: the server may have it.
        outcomeUnknown = true;
        if (before.retried || before.rotated || _windowLeft(hash, before.sentAt) == null) {
          return _renewalNotSaved();
        }
        if (!await write(before.copyWith(retried: true))) notes = null;
      } else {
        _firstSent[hash] = _monotonic();
        if (!await write(SpentNote(_clock().toUtc()))) notes = null;
      }
    }

    final attemptTimeout = Duration(milliseconds: (graceWindow.inMilliseconds * 2 ~/ 5).clamp(1000, 8000));
    var clockSkewRetried = false;

    // A request that may have reached the server got no usable answer: its
    // one retry while it can still arrive inside the window, else a sign-in.
    // Without notes it is not tried again and nobody is signed out.
    Future<bool> lostAnswer() async {
      outcomeUnknown = true;
      final n = note;
      if (notes == null || n == null) return false;
      if (n.retried || n.rotated || _windowLeft(hash, n.sentAt) == null) {
        await _renewalNotSaved();
      }
      attemptStart = n;
      if (!await write(n.copyWith(retried: true))) await _renewalNotSaved();
      return true;
    }

    while (true) {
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

      final sentAt = serverNow;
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
      final headers = <String, String>{
        'DPoP': proof,
        'X-NeoPBX-App-Version': '$appSignInProtocolVersion',
        HttpHeaders.acceptHeader: 'application/json',
      };
      final body = ApiBody.json({'refresh_token': oldRefreshToken});

      // A retry leaves only while it can still arrive inside the window,
      // and gives up before the window ends.
      var timeout = attemptTimeout;
      if (outcomeUnknown) {
        final first = note?.sentAt ?? before?.sentAt;
        final left = first == null ? null : _windowLeft(hash, first);
        if (left == null) return _renewalNotSaved();
        if (left < timeout) timeout = left;
      }

      ApiResponse response;
      try {
        response = await _sendRaw('POST', '/api/app/refresh', headers: headers, body: body, timeout: timeout);
      } on ApiException catch (e) {
        if (e.failure != ApiFailure.badAnswer && !e.maybeArrived) {
          // Never left: this attempt spent nothing.
          await giveBack();
          rethrow;
        }
        if (await lostAnswer()) continue;
        rethrow;
      } on Object {
        if (await lostAnswer()) continue;
        rethrow;
      }

      // A gateway's answer is told by its status before its body, which a
      // proxy writes as it likes (Caddy empty, nginx HTML, Traefik text).
      // 502 or 503: the server is down behind its proxy (restarting for an
      // update), so nothing reached it: the note goes back and the next
      // refresh renews as usual. A rotation in the very moment the
      // connection broke then costs one sign-in. 504: the proxy had the
      // server on the line and gave up waiting, so it may have rotated: the
      // note stays, nothing goes out again now, and the next refresh is the
      // token's one retry inside the window, or asks to sign in after it.
      if (const {502, 503, 504}.contains(response.status)) {
        final error = readEnvelope(response) ?? ApiException(ApiFailure.refused, status: response.status);
        if (response.status == 504) {
          outcomeUnknown = true;
        } else {
          await giveBack();
        }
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
          if (await lostAnswer()) continue;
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
        if (await lostAnswer()) continue;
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
          adjustClockIfSkewed(response.headers['date'], sentAt)) {
        clockSkewRetried = true;
        continue;
      }

      observeServerDate(response.headers['date']);

      if (error.status == 400 && error.code == 'app_update_required') {
        if (!outcomeUnknown) await giveBack();
        clearReachabilityBlock();
        await _triggerRevoked(AppSignOutReason.updateRequired, error);
        throw error;
      }

      // Wipe credentials ONLY on the server's explicit invalid/reused/expired
      // token answer (401 token_invalid). Never wipe on 403 address_not_allowed,
      // 403 address_blocked, 429 rate limits, or 5xx server errors.
      if (error.status == 401 && error.code == 'token_invalid') {
        // The note stays until the sign-out's cleanup is done.
        clearReachabilityBlock();
        await _triggerRevoked(AppSignOutReason.refreshRefused, error);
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

  /// When the first request with each token went out in this run, on the
  /// monotonic clock.
  final _firstSent = <String, Duration>{};

  /// How long a retry of the token [hash], first sent at [sentAt], may take
  /// to arrive inside the server's [graceWindow]; null when it may not go
  /// out. It must leave by [retryLeaveBy] after the first request, and
  /// gives up [retryMargin] before the window ends. In this run the
  /// monotonic clock counts, and the wall clock when it says more (a
  /// phone's monotonic clock stops while it sleeps); after a restart the
  /// wall clock. A wall clock behind [sentAt] (stepped back, a note from the
  /// future) is outside the window.
  Duration? _windowLeft(String hash, DateTime sentAt) {
    final wall = _clock().toUtc().difference(sentAt);
    if (wall.isNegative) return null;
    var elapsed = wall;
    final first = _firstSent[hash];
    if (first != null) {
      final mono = _monotonic() - first;
      if (mono.isNegative) return null;
      if (mono > elapsed) elapsed = mono;
    }
    if (elapsed > retryLeaveBy) return null;
    final left = graceWindow - retryMargin - elapsed;
    return left > Duration.zero ? left : null;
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
