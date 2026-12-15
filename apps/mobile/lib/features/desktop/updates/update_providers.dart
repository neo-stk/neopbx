import 'dart:async';
import 'dart:io';
import 'dart:typed_data';

import 'package:flutter/foundation.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../../core/platform/desktop_platform.dart';
import '../../calls/call_providers.dart';
import '../strip/strip_state.dart';
import 'desktop_updater.dart';
import 'release_key.dart';

/// The version this build is, as its package was built
/// (`--dart-define=NEOPBX_VERSION=1.2.3`); empty in a build that was not
/// made as a release, which is then not updated.
const buildVersion = String.fromEnvironment('NEOPBX_VERSION');

/// The package this install came from, as its installer wrote it next to
/// the program (`package-kind`: exe, msi, deb, rpm), an AppImage (which
/// says so in `APPIMAGE`), or the disk image on macOS. Null for a build
/// that was not installed from a package: it is not updated.
String? installKind({String? executable, Map<String, String>? environment}) {
  final env = environment ?? Platform.environment;
  if ((env['APPIMAGE'] ?? '').isNotEmpty) return 'appimage';
  final exe = File(executable ?? Platform.resolvedExecutable);
  final marker = File('${exe.parent.path}${Platform.pathSeparator}package-kind');
  try {
    final kind = marker.readAsStringSync().trim();
    if (const {'exe', 'msi', 'dmg', 'deb', 'rpm'}.contains(kind)) return kind;
  } on FileSystemException {
    // No marker: not installed from a package.
  }
  return null;
}

typedef PackageInstaller = Future<bool> Function(File package, String kind);

/// The command that starts the AppImage at [target] once the process [app]
/// has ended: a small shell that waits for it.
(String, List<String>) appImageRestart(int app, String target) => (
  '/bin/sh',
  ['-c', r'while kill -0 "$1" 2>/dev/null; do sleep 0.2; done; exec "$2"', 'neopbx-update', '$app', target],
);

/// Starts a downloaded package the way its kind installs, and answers
/// whether the app should quit for it.
Future<bool> installPackage(File package, String kind) async {
  switch (kind) {
    case 'exe':
      // The installer replaces the app once it has quit, then starts it.
      await Process.start(package.path, const ['/S', '--updated'], mode: ProcessStartMode.detached);
      return true;
    case 'msi':
      await Process.start('msiexec', ['/i', package.path, '/qb', 'AUTOSTART=1'], mode: ProcessStartMode.detached);
      return true;
    case 'appimage':
      // The new AppImage takes the old one's place; the next start runs it.
      final target = Platform.environment['APPIMAGE'] ?? '';
      if (target.isEmpty || FileSystemEntity.typeSync(target, followLinks: false) != FileSystemEntityType.file) {
        throw const FileSystemException('the AppImage is not a plain file');
      }
      // A new file of its own beside it, checked after the copy, then
      // moved over the old one in one step.
      final next = File('$target.update-${DateTime.now().microsecondsSinceEpoch}');
      await next.create(exclusive: true);
      try {
        await package.openRead().pipe(next.openWrite());
        if (await next.length() != await package.length()) throw const FileSystemException('copy');
        final chmod = await Process.run('chmod', ['755', next.path]);
        if (chmod.exitCode != 0) throw const FileSystemException('chmod');
        await next.rename(target);
      } on Object {
        if (next.existsSync()) await next.delete();
        rethrow;
      }
      // Started once this app has quit: started before, it would hand its start to the app still running
      final (shell, args) = appImageRestart(pid, target);
      await Process.start(shell, args, mode: ProcessStartMode.detached);
      return true;
    default:
      // A disk image, deb or rpm: the system's installer asks the person.
      await Process.start(Platform.isMacOS ? 'open' : 'xdg-open', [package.path], mode: ProcessStartMode.detached);
      return false;
  }
}

@immutable
class UpdateState {
  const UpdateState({this.ready, this.problem, this.checkedAt});

  /// A checked update, downloaded and waiting to be installed.
  final ({AvailableUpdate update, File file})? ready;
  final UpdateProblem? problem;
  final DateTime? checkedAt;
}

/// Why this build does not look for updates; null when it does.
final updaterOffProvider = Provider<String?>(
  (ref) =>
      updaterOffReason(computer: isDesktopPlatform, kind: installKind(), version: buildVersion, keyPem: releaseKeyPem),
);

/// Why a build with these does not look for updates, decided at the start
/// without throwing; null when it does.
String? updaterOffReason({
  required bool computer,
  required String? kind,
  required String version,
  required String keyPem,
}) {
  if (!computer) return 'not a computer';
  if (kind == null) return 'not installed from a package';
  if (AppVersion.parse(version) == null) return 'no build version';
  if (releaseKeyFrom(keyPem) == null) {
    return releaseKeyGiven(keyPem) ? 'the release key is not valid' : 'no release key';
  }
  return null;
}

/// The HTTP side of the updater: only https to [updateHosts], every
/// redirect followed by hand and checked, small answers read whole with a
/// cap and within [bodyDeadline].
class UpdateHttp {
  UpdateHttp({bool Function(Uri url)? allowed, this.bodyDeadline = const Duration(minutes: 1)})
    : _allowed = allowed ?? updateUrlAllowed {
    client
      ..userAgent = 'NeoPBX desktop'
      ..connectionTimeout = const Duration(seconds: 30);
  }

  final client = HttpClient();
  final bool Function(Uri url) _allowed;
  final Duration bodyDeadline;

  Future<HttpClientResponse> _follow(Uri url) async {
    var at = url;
    for (var hop = 0; hop < 5; hop++) {
      if (!_allowed(at)) throw HttpException('not fetched from ${at.host}', uri: at);
      final req = await client.getUrl(at);
      req.followRedirects = false;
      final res = await req.close().timeout(const Duration(seconds: 30));
      if (res.isRedirect) {
        final location = res.headers.value(HttpHeaders.locationHeader);
        await res.drain<void>();
        if (location == null) throw HttpException('redirect without a place', uri: at);
        at = at.resolve(location);
        continue;
      }
      if (res.statusCode != 200) {
        await res.drain<void>();
        throw HttpException('HTTP ${res.statusCode}', uri: at);
      }
      return res;
    }
    throw HttpException('too many redirects', uri: url);
  }

  Future<Uint8List> get(Uri url, int maxBytes) async {
    final res = await _follow(url);
    final out = BytesBuilder(copy: false);
    final done = Completer<Uint8List>();
    late final StreamSubscription<List<int>> sub;
    final timer = Timer(bodyDeadline, () {
      unawaited(sub.cancel());
      if (!done.isCompleted) done.completeError(HttpException('too slow', uri: url));
    });
    sub = res.listen(
      (chunk) {
        out.add(chunk);
        if (out.length > maxBytes) {
          unawaited(sub.cancel());
          if (!done.isCompleted) done.completeError(HttpException('too large', uri: url));
        }
      },
      onError: (Object e) {
        if (!done.isCompleted) done.completeError(e);
      },
      onDone: () {
        if (!done.isCompleted) done.complete(out.takeBytes());
      },
      cancelOnError: true,
    );
    try {
      return await done.future;
    } finally {
      timer.cancel();
    }
  }

  Future<Stream<List<int>>> open(Uri url) => _follow(url);
}

final updaterProvider = Provider<DesktopUpdater?>((ref) {
  if (ref.watch(updaterOffProvider) != null) return null;
  final http = UpdateHttp();
  ref.onDispose(() => http.client.close(force: true));
  return DesktopUpdater(
    current: AppVersion.parse(buildVersion)!,
    os: switch (defaultTargetPlatform) {
      TargetPlatform.windows => 'windows',
      TargetPlatform.macOS => 'macos',
      _ => 'linux',
    },
    arch: Platform.version.contains('arm64') ? 'arm64' : 'x64',
    kind: installKind()!,
    fetch: http.get,
    open: http.open,
    key: releaseKeyFrom(releaseKeyPem)!,
  );
});

final packageInstallerProvider = Provider<PackageInstaller>((ref) => installPackage);

/// A new folder for a download that only this account may use (the
/// system's temp folder makes it with a name of its own, mode 700).
final updateFolderProvider = Provider<Future<Directory> Function()>(
  (ref) =>
      () => Directory.systemTemp.createTemp('neopbx-update-'),
);

/// Looks for an update a minute after the start and every six hours,
/// downloads it, and installs it when the app quits or the person asks:
/// never while a call runs.
final updatesProvider = NotifierProvider<Updates, UpdateState>(Updates.new);

/// What an install did.
enum InstallOutcome {
  /// Nothing waits, a call runs, or another install is under way.
  notNow,

  /// The package did not check again before its start: deleted, not run.
  refused,

  /// The package started; the app quit for it, or quits once the call that
  /// came meanwhile ends.
  started,

  /// The system's installer opened the package and asks the person; the
  /// app keeps running.
  opened,
}

class Updates extends Notifier<UpdateState> {
  Timer? _timer;
  bool _checking = false;
  bool _installing = false;
  StreamSubscription<Object?>? _afterCall;

  /// How long after the start, and then between, the app looks.
  static const firstCheck = Duration(minutes: 1);
  static const between = Duration(hours: 6);

  @override
  UpdateState build() {
    ref.onDispose(() {
      _timer?.cancel();
      unawaited(_afterCall?.cancel());
    });
    if (ref.watch(updaterProvider) != null) _timer = Timer(firstCheck, _tick);
    return const UpdateState();
  }

  Future<void> _tick() async {
    try {
      await check();
    } finally {
      // The next look is always set, whatever this one met.
      _timer = Timer(between, _tick);
    }
  }

  /// Looks again, also with a release waiting: one withdrawn or replaced
  /// meanwhile is not offered, and its files go.
  Future<void> check() async {
    final updater = ref.read(updaterProvider);
    if (updater == null || _checking || _installing) return;
    _checking = true;
    try {
      final update = await updater.check();
      final ready = state.ready;
      if (ready != null && update != null && update.version == ready.update.version) {
        state = UpdateState(ready: ready, checkedAt: DateTime.now());
        return;
      }
      if (ready != null) await _remove(ready.file);
      if (update == null) {
        state = UpdateState(checkedAt: DateTime.now());
        return;
      }
      final folder = await ref.read(updateFolderProvider)();
      try {
        final file = await updater.download(update, folder);
        state = UpdateState(ready: (update: update, file: file), checkedAt: DateTime.now());
      } on Object {
        await _removeFolder(folder);
        rethrow;
      }
    } on UpdateException catch (e) {
      state = UpdateState(problem: e.problem, checkedAt: DateTime.now());
    } on Object {
      state = UpdateState(problem: UpdateProblem.badDownload, checkedAt: DateTime.now());
    } finally {
      _checking = false;
    }
  }

  Future<void> _remove(File file) => _removeFolder(file.parent);

  Future<void> _removeFolder(Directory folder) async {
    try {
      if (folder.existsSync()) await folder.delete(recursive: true);
    } on Object {
      // The system's temp folder is cleaned in the end.
    }
  }

  bool _callRuns() => ref.read(callStateSourceProvider).current != null;

  /// Installs the waiting update unless a call runs; one install at a
  /// time. The app quits for a package that replaces it, here and nowhere
  /// else; a call that starts while the installer is handed the package
  /// wins: the app quits once it has ended.
  Future<InstallOutcome> installNow() async {
    final ready = state.ready;
    final updater = ref.read(updaterProvider);
    if (ready == null || updater == null || _installing || _callRuns()) return InstallOutcome.notNow;
    _installing = true;
    try {
      if (!await updater.verify(ready.file, ready.update)) {
        await _remove(ready.file);
        state = UpdateState(problem: UpdateProblem.badDownload, checkedAt: state.checkedAt);
        return InstallOutcome.refused;
      }
      // A call that came while the package was checked again.
      if (_callRuns()) return InstallOutcome.notNow;
      final quit = await ref.read(packageInstallerProvider)(ready.file, updater.kind);
      state = UpdateState(checkedAt: state.checkedAt);
      if (!quit) return InstallOutcome.opened;
      if (_callRuns()) {
        _quitAfterCall();
        return InstallOutcome.started;
      }
      await ref.read(desktopWindowProvider).quit();
      return InstallOutcome.started;
    } finally {
      _installing = false;
    }
  }

  void _quitAfterCall() {
    final source = ref.read(callStateSourceProvider);
    unawaited(_afterCall?.cancel());
    _afterCall = source.changes.listen((call) {
      if (call != null) return;
      unawaited(_afterCall?.cancel());
      _afterCall = null;
      unawaited(ref.read(desktopWindowProvider).quit());
    });
  }

  /// The person quits from the tray: a waiting update installs first (never
  /// during a call). True when the install took over the quitting.
  Future<bool> installOnQuit() async {
    final outcome = await installNow();
    return outcome == InstallOutcome.started;
  }
}
