import 'dart:async';
import 'dart:io';
import 'dart:typed_data';

import 'package:flutter/foundation.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../../core/logging/app_log.dart';
import '../../../core/platform/desktop_platform.dart';
import '../../calls/call_providers.dart';
import '../../fax/fax_providers.dart';
import '../fax_printer/printer_controller.dart';
import '../policy.dart';
import '../strip/strip_state.dart';
import '../tray/tray_providers.dart';
import 'desktop_updater.dart';
import 'release_key.dart';
import 'windows_install.dart';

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

typedef PackageInstaller = Future<bool> Function(File package, String kind, AppVersion version);

/// The command that starts the AppImage at [target] once the process [app]
/// has ended: a small shell that waits for it. [hidden]: in the tray, as
/// the app was.
(String, List<String>) appImageRestart(int app, String target, {bool hidden = false}) => (
  '/bin/sh',
  [
    '-c',
    r'while kill -0 "$1" 2>/dev/null; do sleep 0.2; done; t="$2"; shift 2; exec "$t" "$@"',
    'neopbx-update',
    '$app',
    target,
    if (hidden) '--hidden',
  ],
);

/// Puts [package] in the place of the AppImage at [target]: a new file of
/// its own beside it, checked after the copy, made executable (755), then
/// moved over the old one in one step. The target must be a plain file, not
/// a link (which would replace whatever it points to).
Future<void> replaceAppImage(File package, String target) async {
  if (target.isEmpty || FileSystemEntity.typeSync(target, followLinks: false) != FileSystemEntityType.file) {
    throw const FileSystemException('the AppImage is not a plain file');
  }
  final next = File('$target.update-${DateTime.now().microsecondsSinceEpoch}');
  await next.create(exclusive: true);
  try {
    await package.openRead().pipe(next.openWrite());
    if (await next.length() != await package.length()) throw const FileSystemException('copy');
    final chmod = await Process.run('/bin/chmod', ['755', next.path]);
    if (chmod.exitCode != 0) throw const FileSystemException('chmod');
    await next.rename(target);
  } on Object {
    if (next.existsSync()) await next.delete();
    rethrow;
  }
}

/// Starts a downloaded package the way its kind installs, and answers
/// whether the app should quit for it. [hidden]: the app comes back in the
/// tray, as it was.
Future<bool> installPackage(File package, String kind, AppVersion version, {bool hidden = false}) async {
  switch (kind) {
    case 'exe':
      // A helper waits until the app and its fax printer program have ended, installs, and starts the
      // app again (P155)
      final script = windowsInstallScript(
        app: pid,
        dir: File(Platform.resolvedExecutable).parent.path,
        package: package.path,
        version: '$version',
        result: windowsUpdateResult(),
        hidden: hidden,
      );
      await Process.start(powershellExe, powershellArgs(script), mode: ProcessStartMode.detached);
      return true;
    case 'msi':
      // Installed for the whole computer: an administrator's raised step checks the package again in a
      // folder only administrators can write, and installs once the app has ended (P155). A person
      // without those rights is never offered it (Updates.check).
      final programData = Platform.environment['ProgramData'] ?? r'C:\ProgramData';
      final machineResult = '$programData\\NeoPBX\\update-result-${DateTime.now().microsecondsSinceEpoch}';
      final dir = File(Platform.resolvedExecutable).parent.path;
      final raised = windowsRaisedInstallScript(
        app: pid,
        dir: dir,
        source: package.parent.path,
        name: package.uri.pathSegments.last,
        version: '$version',
        result: machineResult,
      );
      final run = await Process.run(powershellExe, powershellArgs(windowsElevateScript(raised)));
      final refusal = raisedStepRefusal(run.exitCode);
      if (refusal != null) throw UpdateInstallRefused(refusal);
      final after = windowsAfterRaisedScript(
        app: pid,
        dir: dir,
        machineResult: machineResult,
        result: windowsUpdateResult(),
        hidden: hidden,
      );
      await Process.start(powershellExe, powershellArgs(after), mode: ProcessStartMode.detached);
      return true;
    case 'appimage':
      // The new AppImage takes the old one's place; the next start runs it.
      final target = Platform.environment['APPIMAGE'] ?? '';
      await replaceAppImage(package, target);
      // Started once this app has quit: started before, it would hand its start to the app still running
      final (shell, args) = appImageRestart(pid, target, hidden: hidden);
      await Process.start(shell, args, mode: ProcessStartMode.detached);
      return true;
    default:
      // A disk image, deb or rpm: the system's installer asks the person.
      // The system's own opener by its full path, never one a folder on the PATH could stand in for
      await Process.start(Platform.isMacOS ? '/usr/bin/open' : '/usr/bin/xdg-open', [
        package.path,
      ], mode: ProcessStartMode.detached);
      return false;
  }
}

@immutable
class UpdateState {
  const UpdateState({
    this.ready,
    this.problem,
    this.checkedAt,
    this.failed,
    this.byAdministrator,
    this.cannotReplace = false,
    this.othersOpen = false,
  });

  /// A checked update, downloaded and waiting to be installed.
  final ({AvailableUpdate update, File file})? ready;
  final UpdateProblem? problem;
  final DateTime? checkedAt;

  /// The version whose install did not go through: Settings says so, and
  /// Quit no longer tries it (P155).
  final AppVersion? failed;

  /// A newer version for an app installed for the whole computer, which a
  /// person without administrator rights does not install: Settings says
  /// who does (P155).
  final AppVersion? byAdministrator;

  /// The AppImage is in a folder the account cannot change: Settings says
  /// so instead of offering the update.
  final bool cannotReplace;

  /// The administrator's install waits: someone else on the computer has
  /// NeoPBX open.
  final bool othersOpen;
}

/// Whether an install can start now and what it does to the fax printer, as
/// Quit asks it (P155): [ask] puts the question about waiting printouts with
/// the printer paused; then [stop] ends it (the install started) or
/// [resume] lets it go on (it did not).
@immutable
class InstallGate {
  const InstallGate({required this.ask, required this.stop, required this.resume});

  /// Asks the person; false when they go back.
  final Future<bool> Function() ask;
  final Future<void> Function() stop;
  final Future<void> Function() resume;

  static Future<bool> _yes() async => true;
  static Future<void> _nothing() async {}

  /// No fax printer to ask (tests, a computer without one).
  static const none = InstallGate(ask: _yes, stop: _nothing, resume: _nothing);
}

/// The gate an install goes through: Quit's question about waiting
/// printouts, with the fax printer held until the install started or not.
final installGateProvider = Provider<InstallGate>((ref) {
  FaxPrinterController printer() => ref.read(faxPrinterProvider.notifier);
  return InstallGate(
    ask: () => printer().confirmQuit(
      (count) => askAboutWaitingPrintouts(ref, ref.read(desktopWindowProvider), count),
      stop: false,
    ),
    stop: () => printer().finishQuit(),
    resume: () => printer().cancelQuit(),
  );
});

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

final packageInstallerProvider = Provider<PackageInstaller>(
  (ref) =>
      (package, kind, version) async =>
          installPackage(package, kind, version, hidden: !await ref.read(desktopWindowProvider).visible()),
);

/// Whether the account may replace the running AppImage: its folder takes a
/// new file (one in /opt or /usr/local/bin that root put there does not).
Future<bool> appImageReplaceable({Map<String, String>? environment}) async {
  final target = (environment ?? Platform.environment)['APPIMAGE'] ?? '';
  if (target.isEmpty) return false;
  final probe = File('${File(target).parent.path}/.neopbx-update-${DateTime.now().microsecondsSinceEpoch}');
  try {
    await probe.create(exclusive: true);
    await probe.delete();
    return true;
  } on Object {
    return false;
  }
}

final appImageReplaceableProvider = Provider<Future<bool> Function()>((ref) => appImageReplaceable);

/// Where the Windows install helper leaves its result for the next start;
/// null elsewhere.
final updateResultFileProvider = Provider<String?>(
  (ref) => defaultTargetPlatform == TargetPlatform.windows ? windowsUpdateResult() : null,
);

/// Whether this Windows account is an administrator (also one whose rights
/// wait behind the system's prompt): Windows' own whoami by its full path.
Future<bool> windowsAdministrator() async {
  try {
    final root = Platform.environment['SystemRoot'] ?? r'C:\Windows';
    final r = await Process.run('$root\\System32\\whoami.exe', const ['/groups', '/fo', 'csv', '/nh']);
    return r.exitCode == 0 && '${r.stdout}'.contains('"S-1-5-32-544"');
  } on Object {
    return false;
  }
}

final windowsAdministratorProvider = Provider<Future<bool> Function()>((ref) => windowsAdministrator);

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
  /// Nothing waits, a call runs, a fax is being sent, or another install is
  /// under way.
  notNow,

  /// The person went back at the question about waiting printouts.
  cancelled,

  /// The install step did not start: said in Settings, the app and the fax
  /// printer go on.
  failed,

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

  /// The version whose install did not go through in this run, or in the
  /// helper's run before this start: not offered again until a newer one.
  AppVersion? _failed;

  @override
  UpdateState build() {
    ref.onDispose(() {
      _timer?.cancel();
      unawaited(_afterCall?.cancel());
    });
    if (ref.watch(updaterProvider) != null) _timer = Timer(firstCheck, _tick);
    // The install helper ran before this start: what did not go through is said in Settings
    final file = ref.watch(updateResultFileProvider);
    final left = file == null ? null : takeWindowsUpdateResult(file);
    final failed = left == null ? null : AppVersion.parse(left.version);
    if (left != null && failed != null) {
      _failed = failed;
      _log('install_failed', version: failed, reason: left.reason);
      return UpdateState(failed: failed);
    }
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
      // The administrator's policy can switch updates off and fix the channel (P155)
      final policy = await ref.read(desktopPolicyProvider.future);
      if (policy.updates == false) {
        final ready = state.ready;
        if (ready != null) await _remove(ready.file);
        state = UpdateState(checkedAt: DateTime.now());
        return;
      }
      // An AppImage the account cannot replace is not offered: Settings says why
      if (updater.kind == 'appimage' && !await ref.read(appImageReplaceableProvider)()) {
        final ready = state.ready;
        if (ready != null) await _remove(ready.file);
        state = UpdateState(cannotReplace: true, checkedAt: DateTime.now());
        return;
      }
      final update = await updater.check(prerelease: policy.updateChannel == 'prerelease');
      // An app installed for the whole computer is updated by an administrator, not from a person's
      // account: without those rights Settings only says that a version is out and who installs it (P155)
      if (update != null && updater.kind == 'msi' && !await ref.read(windowsAdministratorProvider)()) {
        final ready = state.ready;
        if (ready != null) await _remove(ready.file);
        state = UpdateState(byAdministrator: update.version, checkedAt: DateTime.now());
        _log('by_administrator', version: update.version);
        return;
      }
      final ready = state.ready;
      // The version that did not install stays said, and is not offered again
      if (update != null && update.version == _failed) {
        state = UpdateState(ready: ready, failed: _failed, checkedAt: DateTime.now());
        return;
      }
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

  /// A call runs, or a fax is being handed to the phone system.
  bool _busy() => _callRuns() || ref.read(faxUploadsProvider) > 0;

  void _log(String step, {UpdateProblem? problem, AppVersion? version, String? reason}) => appLog?.log('update', {
    'step': step,
    'problem': ?problem?.name,
    'reason': ?reason,
    if (version != null) 'version': '$version',
  });

  /// Installs the waiting update unless a call runs; one install at a
  /// time. The app quits for a package that replaces it, here and nowhere
  /// else; a call that starts while the installer is handed the package
  /// wins: the app quits once it has ended.
  Future<InstallOutcome> installNow() async {
    final ready = state.ready;
    final updater = ref.read(updaterProvider);
    if (ready == null || updater == null || _installing || _busy() || state.failed != null) {
      return InstallOutcome.notNow;
    }
    _installing = true;
    try {
      if (!await updater.verify(ready.file, ready.update)) {
        await _remove(ready.file);
        state = UpdateState(problem: UpdateProblem.badDownload, checkedAt: state.checkedAt);
        _log('refused', problem: UpdateProblem.badDownload, version: ready.update.version);
        return InstallOutcome.refused;
      }
      // A call or a fax that came while the package was checked again.
      if (_busy()) return InstallOutcome.notNow;
      // The same question as Quit: waiting printouts go only when the person says so (P155)
      final gate = ref.read(installGateProvider);
      if (!await gate.ask()) return InstallOutcome.cancelled;
      if (_busy()) {
        await gate.resume();
        return InstallOutcome.notNow;
      }
      final bool quit;
      try {
        quit = await ref.read(packageInstallerProvider)(ready.file, updater.kind, ready.update.version);
      } on Object catch (e) {
        await gate.resume();
        // The administrator declined the prompt, or someone else has NeoPBX open: nothing changed
        if (e is UpdateInstallRefused && (e.reason == 'cancelled' || e.reason == 'others_open')) {
          _log('install_refused', version: ready.update.version, reason: e.reason);
          if (e.reason == 'others_open') {
            state = UpdateState(ready: ready, othersOpen: true, checkedAt: state.checkedAt);
          }
          return InstallOutcome.cancelled;
        }
        // Nothing replaced: the app and the fax printer go on, Settings says so, Quit quits
        _failed = ready.update.version;
        state = UpdateState(ready: ready, failed: ready.update.version, checkedAt: state.checkedAt);
        _log(
          'install_failed',
          version: ready.update.version,
          reason: e is UpdateInstallRefused ? e.reason : '${e.runtimeType}',
        );
        return InstallOutcome.failed;
      }
      if (!quit) {
        await gate.resume();
        state = UpdateState(checkedAt: state.checkedAt);
        _log('opened', version: ready.update.version);
        return InstallOutcome.opened;
      }
      _log('installing', version: ready.update.version);
      state = UpdateState(checkedAt: state.checkedAt);
      await gate.stop();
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
  /// during a call or a fax being sent). What the install did; Quit goes on
  /// unless it [InstallOutcome.started] or the person went back.
  Future<InstallOutcome> installOnQuit() => installNow();
}
