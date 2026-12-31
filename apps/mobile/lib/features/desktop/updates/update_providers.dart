import 'dart:async';
import 'dart:io';
import 'dart:math';
import 'dart:typed_data';

import 'package:flutter/foundation.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../../app/providers.dart';
import '../../../core/logging/app_log.dart';
import '../../../core/platform/desktop_platform.dart';
import '../../../core/platform/windows_machine.dart';
import '../../../core/platform/windows_paths.dart';
import '../../calls/call_providers.dart';
import '../../fax/fax_providers.dart';
import '../app_image.dart';
import '../desktop_providers.dart';
import '../fax_printer/printer_controller.dart';
import '../policy.dart';
import '../strip/strip_state.dart';
import '../tray/tray_providers.dart';
import 'desktop_updater.dart';
import 'linux_install.dart';
import 'mac_install.dart';
import 'quiet_moment.dart';
import 'release_key.dart';
import 'windows_install.dart';

/// The version this build is, as its package was built
/// (`--dart-define=NEOPBX_VERSION=1.2.3`); empty in a build that was not
/// made as a release, which is then not updated.
const buildVersion = String.fromEnvironment('NEOPBX_VERSION');

/// The package this install came from, as its installer wrote it next to
/// the program (`package-kind`: exe, msi, dmg, deb, rpm, appimage). An
/// AppImage counts only while it runs from its own image ([ownAppImage]).
/// Null for a build that was not installed from a package: it is not
/// updated, and the updater says why.
String? installKind({String? executable, Map<String, String>? environment}) {
  final exe = executable ?? Platform.resolvedExecutable;
  final kind = packageKindBeside(exe);
  if (kind == 'appimage') return ownAppImage(executable: exe, environment: environment) == null ? null : kind;
  return const {'exe', 'msi', 'dmg', 'deb', 'rpm'}.contains(kind) ? kind : null;
}

/// What an install step answered once it had the package: whether the app
/// quits for it, and how the app takes it back when a call or a fax starts
/// before it quits (P155a (3)).
@immutable
class InstallStart {
  const InstallStart({required this.quit, this.cancel, this.go});

  final bool quit;

  /// The app's last word before it quits, where the step waits for one:
  /// nothing it changes before this outlasts [cancel]. It asks [busy] once
  /// more right before that, and throws [UpdateTakenBack] when it is; it
  /// throws anything else when the install cannot go on.
  final Future<void> Function(bool Function() busy)? go;
  final Future<void> Function()? cancel;
}

/// A call or a fax began at the last moment: nothing was changed.
class UpdateTakenBack implements Exception {
  const UpdateTakenBack();
}

/// [unasked]: nobody pressed anything, so the window comes back behind what
/// the person works in.
typedef PackageInstaller = Future<InstallStart> Function(
  File package,
  String kind,
  AppVersion version, {
  required bool unasked,
});

/// Where the AppImage at [target] stays while the one after it shows that it starts.
String appImageBefore(String target) => '$target.before-update';

/// The command that starts the AppImage at [target] once the process [app]
/// has ended: a small shell that waits for it. [hidden]: in the tray, as
/// the app was; [behind]: without taking the keyboard. When the new one ends
/// with an error in its first seconds, [before] takes its place again and
/// starts, so nobody is left without their phone (#3228). A sign-out or a
/// shutdown is no such error: the app was told to end, or the session's
/// screen is gone.
(String, List<String>) appImageRestart(
  int app,
  String target, {
  String? before,
  bool hidden = false,
  bool behind = false,
  Duration watch = const Duration(seconds: 20),
}) => (
  '/bin/sh',
  [
    '-c',
    _restartScript,
    'neopbx-update',
    '$app',
    target,
    before ?? '',
    '${watch.inSeconds}',
    if (hidden) '--hidden',
    if (behind) '--behind',
  ],
);

const _restartScript = r'''
x=; w=
case "$DISPLAY" in :*) x=${DISPLAY#:}; x=/tmp/.X11-unix/X${x%%.*};; esac
case "$WAYLAND_DISPLAY" in "") ;; /*) w=$WAYLAND_DISPLAY;; *) w=$XDG_RUNTIME_DIR/$WAYLAND_DISPLAY;; esac
[ -S "$x" ] || x=
[ -S "$w" ] || w=
goes_on() {
  [ -z "$x" ] || [ -S "$x" ] || return 1
  [ -z "$w" ] || [ -S "$w" ] || return 1
  [ -z "$XDG_SESSION_ID" ] || [ "$(loginctl show-session "$XDG_SESSION_ID" -p State --value 2>/dev/null)" != closing ]
}
while kill -0 "$1" 2>/dev/null; do sleep 0.1; done
t="$2"; b="$3"; n="$4"; shift 4
"$t" "$@" & p=$!
i=0; while [ $i -lt "$n" ] && kill -0 $p 2>/dev/null; do sleep 1; i=$((i+1)); done
if ! kill -0 $p 2>/dev/null; then
  wait $p; c=$?
  case $c in 0|129|130|137|143) exit 0;; esac
  sleep 2; goes_on || exit 0
  if [ -n "$b" ] && [ -f "$b" ]; then mv -f "$b" "$t" && exec "$t" "$@"; fi
  exit 0
fi
[ -z "$b" ] || [ ! -f "$b" ] || rm -f "$b"
''';

/// A new AppImage beside the one at [target], whole and executable (755),
/// that is not in its place yet. The target must be a plain file, not a link
/// (which would replace whatever it points to), and still the file that runs
/// ([running], as it was when the app started).
class AppImageReplacement {
  AppImageReplacement._(this._next, this.target, this._running);

  final File _next;
  final String target;
  final FileStat? _running;

  static Future<AppImageReplacement> prepare(File package, String target, {FileStat? running}) async {
    if (target.isEmpty || FileSystemEntity.typeSync(target, followLinks: false) != FileSystemEntityType.file) {
      throw const FileSystemException('the AppImage is not a plain file');
    }
    final next = File('$target.update-${DateTime.now().microsecondsSinceEpoch}');
    await next.create(exclusive: true);
    final made = AppImageReplacement._(next, target, running);
    try {
      made._checkRunning();
      final out = await next.open(mode: FileMode.writeOnly);
      try {
        await for (final chunk in package.openRead()) {
          await out.writeFrom(chunk);
        }
        // On the disk before it takes the other's place: a power cut must not leave half a file there
        await out.flush();
      } finally {
        await out.close();
      }
      if (await next.length() != await package.length()) throw const FileSystemException('copy');
      final chmod = await Process.run('/bin/chmod', ['755', next.path]);
      if (chmod.exitCode != 0) throw const FileSystemException('chmod');
      return made;
    } on Object {
      await made.drop();
      rethrow;
    }
  }

  // Somebody put another file there meanwhile: neither to be replaced nor kept as the one before
  void _checkRunning() {
    final started = _running;
    if (started == null) return;
    final now = FileStat.statSync(target);
    if (now.size != started.size || now.modified != started.modified) {
      throw const FileSystemException('the AppImage is not the one that runs');
    }
  }

  /// Takes the new file away again; nothing else was changed.
  Future<void> drop() async {
    if (_next.existsSync()) await _next.delete();
  }

  /// Moves the new file over the running one in one step. The running one
  /// stays under a second name, which it gives; null where that name is
  /// taken by something else, such as a folder. Not done while [busy].
  Future<String?> commit({bool Function()? busy}) async {
    _checkRunning();
    final before = appImageBefore(target);
    forgetAppImageBefore(target);
    String? kept;
    if (FileSystemEntity.typeSync(before, followLinks: false) == FileSystemEntityType.notFound) {
      // A second name, or a copy where a disk has none
      final link = await Process.run('/bin/ln', [target, before]);
      if (link.exitCode != 0) await File(target).copy(before);
      kept = before;
    }
    try {
      if (busy?.call() ?? false) throw const UpdateTakenBack();
      _next.renameSync(target);
    } on Object {
      if (kept != null) forgetAppImageBefore(target);
      rethrow;
    }
    return kept;
  }

  /// Puts the file [before] that [commit] kept back in its place.
  void undo(String? before) {
    if (before != null) File(before).renameSync(target);
  }
}

/// Takes away the file of the version before, once the new one has shown
/// that it starts. Only a plain file or a link: a folder of that name is
/// somebody's.
void forgetAppImageBefore(String target) {
  final before = appImageBefore(target);
  try {
    if (const {
      FileSystemEntityType.file,
      FileSystemEntityType.link,
    }.contains(FileSystemEntity.typeSync(before, followLinks: false))) {
      File(before).deleteSync();
    }
  } on Object {
    // Not this account's to change
  }
}

/// Takes away what updates of the AppImage at [target] left beside it: the
/// version before, and new files of a hand-over that was cut off.
void tidyAppImage(String target) {
  forgetAppImageBefore(target);
  final old = DateTime.now().subtract(const Duration(hours: 1));
  final left = RegExp('^${RegExp.escape(File(target).uri.pathSegments.last)}\\.update-\\d{10,20}\$');
  try {
    for (final f in File(target).parent.listSync(followLinks: false)) {
      if (f is File && left.hasMatch(f.uri.pathSegments.last) && f.statSync().modified.isBefore(old)) f.deleteSync();
    }
  } on Object {
    // Not this account's to change
  }
}

/// The AppImage this app runs from, as it was at its start.
final runningAppImageProvider = Provider<({String path, FileStat stat})?>((ref) {
  final path = ownAppImage();
  return path == null ? null : (path: path, stat: FileStat.statSync(path));
});

/// Starts a downloaded package the way its kind installs. [hidden]: the app
/// comes back in the tray, as it was. Throws [UpdateInstallRefused] when
/// the install does not start.
Future<InstallStart> installPackage(
  File package,
  String kind,
  AppVersion version, {
  bool hidden = false,
  bool behind = false,
  ({String path, FileStat stat})? running,
  @visibleForTesting String? restartShell,
}) async {
  switch (kind) {
    case 'exe' || 'msi':
      // The fax printer program's update steps (P155a (2)): the helper hands the package over and waits; the
      // per-account installer replaces the install folder, so its helper runs from a copy in the download's
      // folder; for the MSI it runs from the install folder (allowed where only Program Files may run
      // programs) and goes on from the raised step's proven folder
      final dir = File(Platform.resolvedExecutable).parent.path;
      final program = '$dir\\neopbx-fax-printer.exe';
      final folder = package.parent.path;
      final helper = kind == 'exe' ? '$folder\\neopbx-update.exe' : program;
      if (kind == 'exe') await File(program).copy(helper);
      final status = File('$folder\\status');
      final cancel = File('$folder\\cancel');
      for (final f in [status, cancel]) {
        if (f.existsSync()) f.deleteSync();
      }
      await Process.start(
        helper,
        windowsHelperArgs(
          kind: kind,
          dir: dir,
          package: package.path,
          version: '$version',
          running: buildVersion,
          result: windowsUpdateResult(),
          status: status.path,
          cancel: cancel.path,
          nonce: updateNonce(),
          app: pid,
          hidden: hidden,
          behind: behind,
        ),
        mode: ProcessStartMode.detached,
      );
      // The administrator may take a while at the system's prompt
      final said = await handOver(status, cancel, Duration(minutes: kind == 'msi' ? 15 : 1));
      if (said != 'ready') throw UpdateInstallRefused(said);
      return InstallStart(quit: true, cancel: () => cancel.writeAsString(''));
    case 'dmg':
      final app = macApp();
      if (app == null) throw const UpdateInstallRefused('failed');
      final status = File('${package.parent.path}/status');
      final cancel = File('${package.parent.path}/cancel');
      for (final f in [status, cancel]) {
        if (f.existsSync()) f.deleteSync();
      }
      await Process.start(
        '$app/Contents/MacOS/neopbx-fax-printer',
        windowsHelperArgs(
          kind: kind,
          dir: app,
          package: package.path,
          version: '$version',
          running: buildVersion,
          result: macUpdateResult(),
          status: status.path,
          cancel: cancel.path,
          nonce: updateNonce(),
          app: pid,
          hidden: hidden,
          behind: behind,
        ),
        mode: ProcessStartMode.detached,
      );
      // It copies the new app and has macOS check every file of it
      final said = await handOver(status, cancel, const Duration(minutes: 10));
      if (said != 'ready') throw UpdateInstallRefused(said);
      return InstallStart(quit: true, cancel: () => cancel.writeAsString(''));
    case 'appimage':
      final replacement = await AppImageReplacement.prepare(
        package,
        running?.path ?? ownAppImage() ?? '',
        running: running?.stat,
      );
      return InstallStart(
        quit: true,
        cancel: replacement.drop,
        go: (busy) async {
          final before = await replacement.commit(busy: busy);
          // Started once this app has quit: started before, it would hand its start to the app still running
          final (shell, args) = appImageRestart(
            pid,
            replacement.target,
            before: before,
            hidden: hidden,
            behind: behind,
          );
          try {
            await Process.start(restartShell ?? shell, args, mode: ProcessStartMode.detached);
          } on Object {
            // Nothing would start the new one: the version that runs stays the one that is there
            replacement.undo(before);
            rethrow;
          }
        },
      );
    case 'deb' || 'rpm':
      final step = await LinuxHandOver.start(package);
      return InstallStart(
        quit: true,
        cancel: step.cancel,
        go: (busy) async {
          if (busy()) throw const UpdateTakenBack();
          final (shell, args) = linuxRestart(
            pid,
            await step.go(),
            download: package.parent.path,
            hidden: hidden,
            behind: behind,
          );
          await Process.start(shell, args, mode: ProcessStartMode.detached);
        },
      );
    default:
      throw const UpdateInstallRefused('failed');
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
    this.failedReason,
    this.inPlace,
  });

  /// A checked update, downloaded and waiting to be installed.
  final ({AvailableUpdate update, File file})? ready;
  final UpdateProblem? problem;
  final DateTime? checkedAt;

  /// The version whose install did not go through: Settings says so, and
  /// Quit does not try it again before the next check (P155a (4)).
  final AppVersion? failed;

  /// Why: `cancelled` (the system's prompt was declined), `others_open`,
  /// `refused`, `fax_printer`, `app_running`, `installer`, `start` (the new
  /// version did not start, and the one before is back), `failed`.
  final String? failedReason;

  /// A newer version for an app installed for the whole computer, which a
  /// person without administrator rights does not install: Settings says
  /// who does (P155).
  final AppVersion? byAdministrator;

  /// The AppImage is in a folder the account cannot change, or the macOS app
  /// runs from its disk image: Settings says so instead of offering the update.
  final bool cannotReplace;

  /// The administrator's install waits: someone else on the computer has
  /// NeoPBX open.
  final bool othersOpen;

  /// The new version is in place already, and the app only has to end for it:
  /// a call or a question held that up. Nothing else installs meanwhile.
  final AppVersion? inPlace;

  UpdateState failedWith(AppVersion version, String reason) =>
      UpdateState(ready: ready, problem: problem, checkedAt: checkedAt, failed: version, failedReason: reason);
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

  /// The same with another question.
  InstallGate asking(Future<bool> Function() ask) => InstallGate(ask: ask, stop: stop, resume: resume);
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

/// The gate of an install nobody asked for: it asks nothing, and stays shut
/// while a printout waits or may wait.
final quietInstallGateProvider = Provider<InstallGate>(
  (ref) => ref
      .watch(installGateProvider)
      .asking(() => ref.read(faxPrinterProvider.notifier).confirmQuit((count) async => count == 0, stop: false)),
);

/// The version whose package was handed over last, when, and whether the app
/// ended for it: the next start sees by it whether the install went through,
/// and no version installs by itself twice (#3228).
@immutable
class UpdateTry {
  const UpdateTry(this.version, this.at, {this.told = false});

  static const key = 'desktop.update_try';

  final AppVersion version;
  final DateTime at;

  /// What came of it was said.
  final bool told;

  static UpdateTry? read(String? text) {
    final parts = text?.split(' ') ?? const [];
    final version = parts.length == 3 ? AppVersion.parse(parts[0]) : null;
    final at = parts.length == 3 ? DateTime.tryParse(parts[1]) : null;
    return version == null || at == null ? null : UpdateTry(version, at, told: parts[2] == 'told');
  }

  String get text => '$version ${at.toUtc().toIso8601String()} ${told ? 'told' : 'open'}';
}

/// The packages that replace themselves without an administrator.
const selfInstalling = {'exe', 'appimage', 'dmg'};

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
/// cap and within [bodyDeadline], the bodies of redirects and errors too.
/// GitHub's release list is asked with the ETag of its last answer, which a
/// 304 answers without counting against the address's limit (P155a (8)).
/// [proxy] finds the system's proxy for https (`host:port`, or null), once,
/// before the first request (P155a (8)).
class UpdateHttp {
  UpdateHttp({
    bool Function(Uri url)? allowed,
    this.bodyDeadline = const Duration(minutes: 1),
    this.proxy,
    String userAgent = 'NeoPBX desktop',
  }) : _allowed = allowed ?? updateUrlAllowed {
    client
      ..userAgent = userAgent
      ..connectionTimeout = const Duration(seconds: 30);
  }

  final Future<String?> Function()? proxy;
  Future<void>? _proxyFound;

  Future<void> _ready() => _proxyFound ??= () async {
    String? found;
    try {
      found = await proxy?.call();
    } on Object {
      // No proxy known: the environment's, as before
    }
    client.findProxy = (uri) => found != null ? 'PROXY $found' : HttpClient.findProxyFromEnvironment(uri);
  }();

  final client = HttpClient();
  final bool Function(Uri url) _allowed;
  final Duration bodyDeadline;

  /// The last answer of each list page, by its ETag.
  final _saved = <Uri, ({String etag, Uint8List body})>{};

  /// The most of a redirect's or an error's body that is read before the
  /// connection goes.
  static const discardCap = 64 * 1024;

  Future<void> _discard(HttpClientResponse res) async {
    final done = Completer<void>();
    var seen = 0;
    late final StreamSubscription<List<int>> sub;
    final timer = Timer(const Duration(seconds: 10), () {
      unawaited(sub.cancel());
      if (!done.isCompleted) done.complete();
    });
    sub = res.listen(
      (chunk) {
        seen += chunk.length;
        if (seen > discardCap) {
          unawaited(sub.cancel());
          if (!done.isCompleted) done.complete();
        }
      },
      onError: (Object _) {
        if (!done.isCompleted) done.complete();
      },
      onDone: () {
        if (!done.isCompleted) done.complete();
      },
      cancelOnError: true,
    );
    await done.future;
    timer.cancel();
  }

  /// The answer of [url] after its redirects; null for 304 (not modified).
  Future<HttpClientResponse?> _follow(Uri url, {String? etag}) async {
    await _ready();
    var at = url;
    for (var hop = 0; hop < 5; hop++) {
      if (!_allowed(at)) throw HttpException('not fetched from ${at.host}', uri: at);
      final req = await client.getUrl(at);
      req.followRedirects = false;
      if (etag != null && hop == 0) req.headers.set(HttpHeaders.ifNoneMatchHeader, etag);
      final res = await req.close().timeout(const Duration(seconds: 30));
      if (res.isRedirect) {
        final location = res.headers.value(HttpHeaders.locationHeader);
        await _discard(res);
        if (location == null) throw HttpException('redirect without a place', uri: at);
        at = at.resolve(location);
        continue;
      }
      if (res.statusCode == HttpStatus.notModified && etag != null && hop == 0) {
        await _discard(res);
        return null;
      }
      if (res.statusCode != 200) {
        await _discard(res);
        throw HttpException('HTTP ${res.statusCode}', uri: at);
      }
      return res;
    }
    throw HttpException('too many redirects', uri: url);
  }

  Future<Uint8List> get(Uri url, int maxBytes) async {
    final saved = _saved[url];
    final res = await _follow(url, etag: saved?.etag);
    if (res == null) return saved!.body;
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
      final body = await done.future;
      final tag = res.headers.value(HttpHeaders.etagHeader);
      if (tag != null && tag.length <= 256) _saved[url] = (etag: tag, body: body);
      return body;
    } finally {
      timer.cancel();
    }
  }

  Future<Stream<List<int>>> open(Uri url) async => (await _follow(url))!;
}

/// The system's proxy for https as `host:port`, or null: on macOS from
/// `scutil --proxy`, on Windows from the account's Internet settings (the
/// fax printer program's `proxy` step reads them through the registry's
/// API). Elsewhere the environment's (`https_proxy`), as HttpClient reads
/// it. A proxy found by a script (PAC) is not followed.
Future<String?> systemProxy() async {
  try {
    if (Platform.isMacOS) return macProxy('${(await Process.run('/usr/sbin/scutil', const ['--proxy'])).stdout}');
    if (Platform.isWindows) {
      final dir = File(Platform.resolvedExecutable).parent.path;
      final r = await Process.run('$dir\\neopbx-fax-printer.exe', const ['proxy']);
      final out = '${r.stdout}'.trim();
      return r.exitCode == 0 && proxyAddress.hasMatch(out) ? out : null;
    }
  } on Object {
    // None known
  }
  return null;
}

/// A proxy's address: a host and a port, nothing else.
final proxyAddress = RegExp(r'^[A-Za-z0-9.\-]{1,253}:[0-9]{1,5}$|^\[[0-9A-Fa-f:.]{2,45}\]:[0-9]{1,5}$');

/// The https proxy of macOS' `scutil --proxy`, or null when it is off.
String? macProxy(String text) {
  String? value(String key) => RegExp('^\\s*$key\\s*:\\s*(\\S+)\\s*\$', multiLine: true).firstMatch(text)?.group(1);
  if (value('HTTPSEnable') != '1') return null;
  final host = value('HTTPSProxy'), port = value('HTTPSPort');
  if (host == null || port == null) return null;
  final address = host.contains(':') ? '[$host]:$port' : '$host:$port';
  return proxyAddress.hasMatch(address) ? address : null;
}

final updaterProvider = Provider<DesktopUpdater?>((ref) {
  if (ref.watch(updaterOffProvider) != null) return null;
  final http = UpdateHttp(proxy: systemProxy);
  ref.onDispose(() => http.client.close(force: true));
  return DesktopUpdater(
    current: AppVersion.parse(buildVersion)!,
    os: switch (defaultTargetPlatform) {
      TargetPlatform.windows => 'windows',
      TargetPlatform.macOS => 'macos',
      _ => 'linux',
    },
    arch: Platform.version.contains('arm64') ? 'arm64' : 'x64',
    better: windowsOnArm() ? 'arm64' : null,
    kind: installKind()!,
    fetch: http.get,
    open: http.open,
    key: releaseKeyFrom(releaseKeyPem)!,
  );
});

typedef PackageStarter = Future<InstallStart> Function(
  File package,
  String kind,
  AppVersion version, {
  bool hidden,
  bool behind,
});

/// Starts a package's install (installPackage).
final packageStarterProvider = Provider<PackageStarter>(
  (ref) =>
      (package, kind, version, {hidden = false, behind = false}) => installPackage(
        package,
        kind,
        version,
        hidden: hidden,
        behind: behind,
        running: ref.read(runningAppImageProvider),
      ),
);

/// The install as the app does it: the app comes back the way it was, in
/// the tray when its window was hidden.
final packageInstallerProvider = Provider<PackageInstaller>(
  (ref) =>
      (package, kind, version, {required unasked}) async => ref.read(packageStarterProvider)(
        package,
        kind,
        version,
        hidden: !await ref.read(desktopWindowProvider).visible(),
        behind: unasked,
      ),
);

/// Whether the account may replace the running AppImage: its folder takes a
/// new file (one in /opt or /usr/local/bin that root put there does not).
Future<bool> appImageReplaceable({String? executable, Map<String, String>? environment}) async {
  final target = ownAppImage(executable: executable, environment: environment) ?? '';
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

/// Whether the running macOS app can take the place of itself.
final macPlaceProvider = Provider<Future<MacPlace> Function()>((ref) => macPlace);

/// Where the install helper of Windows and macOS leaves its result for the
/// next start; null elsewhere. On macOS taking it is the new version's sign
/// that it started, so it is read as the app starts.
final updateResultFileProvider = Provider<String?>(
  (ref) => switch (defaultTargetPlatform) {
    TargetPlatform.windows => windowsUpdateResult(),
    TargetPlatform.macOS => macUpdateResult(),
    _ => null,
  },
);

/// Whether this Windows account is an administrator (also one whose rights
/// wait behind the system's prompt), as the app's helper reads it.
Future<bool> windowsAdministrator() async {
  try {
    return (await Process.run(windowsHelper(), const ['administrator'])).exitCode == 0;
  } on Object {
    return false;
  }
}

final windowsAdministratorProvider = Provider<Future<bool> Function()>((ref) => windowsAdministrator);

/// Whether this session can install a deb or rpm, with a password.
final linuxCanInstallProvider = Provider<Future<bool> Function()>((ref) => linuxCanInstall);

/// Why the last install of a deb or rpm did not go through.
final linuxFailureProvider = Provider<String? Function(String version)>((ref) => linuxFailure);

/// A new folder for a download that only this account may use (the
/// system's temp folder makes it with a name of its own, mode 700).
final updateFolderProvider = Provider<Future<Directory> Function()>(
  (ref) =>
      () => Directory.systemTemp.createTemp('neopbx-update-'),
);

/// Takes out the folders earlier downloads left in [temp] (`neopbx-update-*`):
/// the Windows installer's helper runs from its folder while it starts the
/// new app, so nothing removes that folder after an update (#2503). A folder
/// with a file changed within [minAge] may belong to an update under way and
/// stays, and one the system does not let go (a helper still running) stays
/// for the next start. Returns how many went.
Future<int> removeStaleUpdateFolders(
  Directory temp, {
  DateTime? now,
  Duration minAge = const Duration(hours: 1),
}) async {
  final cut = (now ?? DateTime.now()).subtract(minAge);
  var removed = 0;
  final List<FileSystemEntity> entries;
  try {
    entries = await temp.list(followLinks: false).toList();
  } on Object {
    return 0;
  }
  for (final entry in entries) {
    final name = entry.uri.pathSegments.where((p) => p.isNotEmpty).lastOrNull ?? '';
    if (entry is! Directory || !name.startsWith('neopbx-update-')) continue;
    try {
      var newest = entry.statSync().modified;
      var hasFiles = false;
      await for (final f in entry.list(recursive: true, followLinks: false)) {
        if (f is! File) continue;
        final changed = f.statSync().modified;
        if (!hasFiles || changed.isAfter(newest)) newest = changed;
        hasFiles = true;
      }
      if (newest.isAfter(cut)) continue;
      await entry.delete(recursive: true);
      removed++;
    } on Object {
      // In use or not this account's: the next start looks again
    }
  }
  return removed;
}

/// Takes out the folders of earlier downloads, once a start (#2503).
final staleUpdateFoldersProvider = Provider<Future<int>>((ref) => removeStaleUpdateFolders(Directory.systemTemp));

/// A random wait of at most the given one.
final updateSpreadProvider = Provider<Duration Function(Duration most)>(
  (ref) =>
      (most) => Duration(seconds: Random.secure().nextInt(most.inSeconds + 1)),
);

/// Looks for an update a minute or more after the start and about every six hours,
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

  /// The install step did not start (someone else has NeoPBX open, the
  /// system's prompt was declined, the step failed): said once, the app and
  /// the fax printer go on, and Quit quits (P155a (4)). Asked at Quit, the
  /// printouts question was answered and the fax printer has ended: the
  /// app quits without asking again.
  notStarted,

  /// The package did not check again before its start: deleted, not run.
  refused,

  /// The package was handed over; the app quit for it.
  started,

  /// The system's installer opened the package and asks the person; the
  /// app keeps running.
  opened,
}

class Updates extends Notifier<UpdateState> {
  Timer? _timer;
  Timer? _quiet;
  Timer? _settled;
  DateTime? _askedAgain;
  String? _waitsFor;
  bool _checking = false;
  bool _installing = false;

  /// How long after the start, and then between, the app looks, each
  /// spread by up to [firstSpread] and [betweenSpread] so that the computers
  /// behind one address do not ask GitHub at once (P155a (8)).
  static const firstCheck = Duration(minutes: 1);
  static const firstSpread = Duration(minutes: 30);
  static const between = Duration(hours: 5, minutes: 30);
  static const betweenSpread = Duration(hours: 1);

  /// How often the app looks whether it is quiet while an update waits.
  static const quietEvery = Duration(minutes: 1);

  /// The least time between two installs nobody asked for.
  static const quietBetween = Duration(days: 1);

  /// When the last install nobody asked for was handed over.
  static const unaskedKey = 'desktop.update_unasked_at';

  /// How long the app runs before the file of the version before goes.
  static const settled = Duration(seconds: 25);

  @override
  UpdateState build() {
    ref.onDispose(() {
      _timer?.cancel();
      _quiet?.cancel();
      _settled?.cancel();
    });
    final updater = ref.watch(updaterProvider);
    if (updater != null && selfInstalling.contains(updater.kind)) {
      ref.watch(quietMomentProvider);
      _quiet = Timer.periodic(quietEvery, (_) => unawaited(installWhenQuiet()));
      if (ref.read(runningAppImageProvider) case final image?) {
        _settled = Timer(settled, () => tidyAppImage(image.path));
      }
    }
    if (updater != null) {
      if (updater.kind != 'msi') unawaited(_afterTry(updater));
      _timer = Timer(firstCheck + ref.read(updateSpreadProvider)(firstSpread), _tick);
      unawaited(ref.read(staleUpdateFoldersProvider));
    }
    // The install steps ran before this start: what did not go through is said in Settings, once (the
    // file goes when read), and that version is offered again at the next check (P155a (4))
    final file = ref.watch(updateResultFileProvider);
    final left = file == null ? null : takeWindowsUpdateResult(file);
    final failed = left == null ? null : AppVersion.parse(left.version);
    if (left != null && failed != null) {
      _log('install_failed', version: failed, reason: left.reason);
      return UpdateState(failed: failed, failedReason: left.reason);
    }
    return const UpdateState();
  }

  /// The install before this start: gone through, or said once when this is
  /// still the version from before.
  Future<void> _afterTry(DesktopUpdater updater) async {
    final prefs = ref.read(preferencesProvider);
    final last = UpdateTry.read(await prefs.getString(UpdateTry.key));
    if (last == null || !ref.mounted) return;
    final reason = linuxPackages.contains(updater.kind) ? ref.read(linuxFailureProvider)('${last.version}') : null;
    if (!(last.version > updater.current)) {
      await prefs.remove(UpdateTry.key);
      // The new version runs, but its install was cut off: nothing else installs on this computer before an
      // administrator has helped
      if (reason == 'interrupted' && !last.told && ref.mounted) state = state.failedWith(last.version, 'interrupted');
      return;
    }
    if (last.told) return;
    await prefs.setString(UpdateTry.key, UpdateTry(last.version, last.at, told: true).text);
    if (!ref.mounted || state.failed != null) return;
    _log('install_failed', version: last.version, reason: reason ?? 'version_before');
    state = state.failedWith(last.version, reason ?? 'failed');
  }

  /// Installs the waiting update when nobody uses the app and nothing is
  /// under way in it (#3228): never one that was tried, and at most once a day.
  Future<void> installWhenQuiet() async {
    final quiet = ref.read(quietMomentProvider)..minute();
    final ready = state.ready;
    final updater = ref.read(updaterProvider);
    if (ready == null || updater == null || state.failed != null || _installing || _checking) return;
    if (!selfInstalling.contains(updater.kind)) return;
    final policy = await ref.read(desktopPolicyProvider.future);
    if (policy.updates == false || !(await ref.read(desktopSettingsProvider.future)).updatesInstall) return;
    final prefs = ref.read(preferencesProvider);
    final last = UpdateTry.read(await prefs.getString(UpdateTry.key));
    final unasked = DateTime.tryParse(await prefs.getString(unaskedKey) ?? '');
    if (last?.version == ready.update.version) return;
    if (unasked != null && DateTime.now().difference(unasked).abs() < quietBetween) return;
    if (!ref.mounted) return;
    final noise = quiet.noise;
    if (noise != _waitsFor) {
      _waitsFor = noise;
      if (noise != null) _log('waits', version: ready.update.version, reason: noise);
    }
    if (noise != null || !await _stillOffered(ready.update.version)) return;
    // Not let through, as by a fax printer that cannot pause: not again every minute
    if (await _install(quitting: false, unasked: true) == InstallOutcome.cancelled) _askedAgain = DateTime.now();
  }

  /// Looks once more right before an install nobody asked for: a release
  /// withdrawn meanwhile, or one of a channel the policy has left, stays out.
  /// Asked at most once an hour while GitHub does not answer.
  Future<bool> _stillOffered(AppVersion version) async {
    final now = DateTime.now();
    if (_askedAgain case final at? when now.difference(at).abs() < const Duration(hours: 1)) return false;
    _askedAgain = now;
    await check();
    if (!ref.mounted) return false;
    final looked = state.checkedAt;
    final done = looked != null && !looked.isBefore(now) && state.problem == null;
    if (done) _askedAgain = null;
    return done && state.ready?.update.version == version;
  }

  Future<void> _tick() async {
    try {
      await check();
    } finally {
      // The next look is always set, whatever this one met.
      _timer = Timer(between + ref.read(updateSpreadProvider)(betweenSpread), _tick);
    }
  }

  /// Looks again, also with a release waiting: one withdrawn or replaced
  /// meanwhile is not offered, and its files go.
  Future<void> check() async {
    final updater = ref.read(updaterProvider);
    if (updater == null || _checking || _installing || state.inPlace != null) return;
    _checking = true;
    var replaced = false;
    // The waiting release after a look that failed: one the app only could not ask about stays (it is
    // checked again before it installs), any other goes with its files
    Future<({AvailableUpdate update, File file})?> waiting(UpdateProblem problem) async {
      final ready = replaced ? null : state.ready;
      if (ready == null || problem == UpdateProblem.unreachable) return ready;
      await _remove(ready.file);
      return null;
    }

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
      final place = updater.kind == 'dmg' ? await ref.read(macPlaceProvider)() : null;
      if (place == MacPlace.elsewhere) {
        final ready = state.ready;
        if (ready != null) await _remove(ready.file);
        state = UpdateState(cannotReplace: true, checkedAt: DateTime.now());
        return;
      }
      final update = await updater.check(prerelease: policy.updateChannel == 'prerelease');
      // An app installed for the whole computer is updated by an administrator, not from a person's
      // account: without those rights Settings only says that a version is out and who installs it (P155).
      // Nothing is downloaded and no installer offered (P155a (5)), and so it is for deb and rpm where no
      // password could install them (#3229)
      final saidOnly =
          place == MacPlace.administrator ||
          linuxPackages.contains(updater.kind) && !await ref.read(linuxCanInstallProvider)() ||
          updater.kind == 'msi' && !await ref.read(windowsAdministratorProvider)();
      if (update != null && saidOnly) {
        final ready = state.ready;
        if (ready != null) await _remove(ready.file);
        state = UpdateState(byAdministrator: update.version, checkedAt: DateTime.now());
        _log('by_administrator', version: update.version);
        return;
      }
      // A version whose install did not go through is offered again now (P155a (4))
      final ready = state.ready;
      if (ready != null && update != null && update.version == ready.update.version) {
        state = UpdateState(ready: ready, checkedAt: DateTime.now());
        return;
      }
      if (ready != null) await _remove(ready.file);
      replaced = true;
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
      // Said in Settings, a bad signature with its own sentence, and logged (P155a (6))
      state = UpdateState(ready: await waiting(e.problem), problem: e.problem, checkedAt: DateTime.now());
      _log('check_failed', problem: e.problem);
    } on Object catch (e) {
      state = UpdateState(
        ready: await waiting(UpdateProblem.badDownload),
        problem: UpdateProblem.badDownload,
        checkedAt: DateTime.now(),
      );
      _log('check_failed', problem: UpdateProblem.badDownload, reason: '${e.runtimeType}');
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

  /// A call runs, a fax is being handed to the phone system, or a hang-up
  /// has not reached its server (#2324): Quit asks about that one first.
  bool _busy() => _callRuns() || ref.read(faxUploadsProvider) > 0 || ref.read(waitingHangupsProvider).hasPendingHangups;

  /// [_busy], or an emergency call was up since now, however short: they may
  /// call back.
  bool Function() _busyFromNow() {
    final calls = ref.read(lastEmergencyCallProvider.notifier);
    final before = calls.lastUp;
    return () => _busy() || calls.lastUp != before;
  }

  void _log(String step, {UpdateProblem? problem, AppVersion? version, String? reason}) => appLog?.log('update', {
    'step': step,
    'problem': ?problem?.name,
    'reason': ?reason,
    if (version != null) 'version': '$version',
  });

  /// Installs the waiting update unless a call runs or a fax is being sent;
  /// one install at a time. The app quits for the package, here and nowhere
  /// else; a call or a fax that starts while the package is handed over
  /// cancels the update for now (P155a (3)). [quitting]: asked by Quit, which
  /// goes on when the install does not start.
  /// With the new version in place, only the app's end is left to do; Quit
  /// then quits as it always does, and the new version starts (P155 (1)).
  Future<InstallOutcome> installNow({bool quitting = false}) async {
    if (state.inPlace == null) return _install(quitting: quitting, unasked: false);
    return quitting ? InstallOutcome.notNow : _endApp(ref.read(installGateProvider), _busyFromNow());
  }

  /// [unasked]: by itself, so it has to stay quiet up to the end.
  Future<InstallOutcome> _install({required bool quitting, required bool unasked}) async {
    final ready = state.ready;
    final updater = ref.read(updaterProvider);
    if (ready == null || updater == null || _installing || state.failed != null || state.inPlace != null) {
      return InstallOutcome.notNow;
    }
    final busyNow = _busyFromNow();
    bool busy() => busyNow() || unasked && ref.read(quietMomentProvider).noise != null;
    if (busy()) return InstallOutcome.notNow;
    // A password question belongs to "Install version …" alone, not to Quit
    if (quitting && linuxPackages.contains(updater.kind)) return InstallOutcome.notNow;
    _installing = true;
    try {
      if (!await updater.verify(ready.file, ready.update)) {
        await _remove(ready.file);
        state = UpdateState(problem: UpdateProblem.badDownload, checkedAt: state.checkedAt);
        _log('refused', problem: UpdateProblem.badDownload, version: ready.update.version);
        return InstallOutcome.refused;
      }
      // A call or a fax that came while the package was checked again.
      if (busy()) return InstallOutcome.notNow;
      // The same question as Quit: waiting printouts go only when the person says so (P155)
      final gate = ref.read(unasked ? quietInstallGateProvider : installGateProvider);
      if (!await gate.ask()) return InstallOutcome.cancelled;
      if (busy()) {
        await gate.resume();
        return InstallOutcome.notNow;
      }
      final version = ready.update.version;
      final prefs = ref.read(preferencesProvider);
      // Before the hand-over: whatever happens from here on, it was tried
      final before = (tried: await prefs.getString(UpdateTry.key), unasked: await prefs.getString(unaskedKey));
      await prefs.setString(UpdateTry.key, UpdateTry(version, DateTime.now()).text);
      if (unasked) await prefs.setString(unaskedKey, DateTime.now().toUtc().toIso8601String());
      final InstallStart start;
      try {
        start = await ref.read(packageInstallerProvider)(ready.file, updater.kind, version, unasked: unasked);
      } on Object catch (e) {
        return await _notStarted(e, gate, ready, quitting: quitting);
      }
      if (!start.quit) {
        await gate.resume();
        state = UpdateState(checkedAt: state.checkedAt);
        _log('opened', version: version);
        return InstallOutcome.opened;
      }
      // A call or a fax that started while the package was handed over: the update waits for the next
      // time, and the app and the fax printer go on as they were (P155a (3))
      if (busy()) return await _cancel(start, gate, version, before);
      await gate.stop();
      if (busy()) return await _cancel(start, gate, version, before);
      try {
        await start.go?.call(busy);
      } on UpdateTakenBack {
        return await _cancel(start, gate, version, before);
      } on Object catch (e) {
        await start.cancel?.call();
        return await _notStarted(e, gate, ready, quitting: quitting);
      }
      // In its place already; the other packages are still read, or their helper runs from the folder
      if (updater.kind == 'appimage') await _remove(ready.file);
      _log('installing', version: version, reason: unasked ? 'quiet' : null);
      state = UpdateState(checkedAt: state.checkedAt);
      // One that began while the new version took its place goes on: the app ends once it is over
      await appLog?.settle();
      if (busyNow()) {
        _log('restart_waits', version: version);
        state = UpdateState(inPlace: version, checkedAt: state.checkedAt);
        await _endWhenOver(gate, unasked: unasked);
        return InstallOutcome.started;
      }
      await ref.read(desktopWindowProvider).quit();
      return InstallOutcome.started;
    } finally {
      _installing = false;
    }
  }

  /// How often a waiting restart looks whether the call or the fax is over.
  static const overEvery = Duration(seconds: 1);

  bool _ending = false;
  bool _ended = false;

  /// Waits until the app may end after all, with the fax printer running
  /// meanwhile, and ends it: no call and no fax, not in the hour after an
  /// emergency call, and quiet again when nobody asked for the update. When
  /// the person goes back at Quit's question, Restart now or the app's end
  /// brings the new version.
  Future<void> _endWhenOver(InstallGate gate, {required bool unasked}) async {
    bool busy() =>
        _busy() ||
        ref.read(lastEmergencyCallProvider.notifier).within(QuietMoment.callBack) ||
        unasked && ref.read(quietMomentProvider).noise != null;
    await gate.resume();
    while (true) {
      while (ref.mounted && !_ended && (_ending || busy())) {
        await Future<void>.delayed(overEvery);
      }
      if (!ref.mounted || _ended) return;
      final outcome = await _endApp(gate, busy);
      if (outcome == InstallOutcome.cancelled) {
        if (!unasked) return;
        await Future<void>.delayed(quietEvery);
      }
    }
  }

  /// Ends the app for the version in place: Quit's question, the fax printer,
  /// and a last look for a call.
  Future<InstallOutcome> _endApp(InstallGate gate, bool Function() busy) async {
    if (_ending || _ended || busy()) return InstallOutcome.notNow;
    _ending = true;
    try {
      if (!await gate.ask()) return InstallOutcome.cancelled;
      if (!busy()) {
        await gate.stop();
        await appLog?.settle();
        if (!busy()) {
          _ended = true;
          await ref.read(desktopWindowProvider).quit();
          return InstallOutcome.started;
        }
      }
      await gate.resume();
      return InstallOutcome.notNow;
    } finally {
      _ending = false;
    }
  }

  /// The install did not start: said once, and the app goes on.
  Future<InstallOutcome> _notStarted(
    Object e,
    InstallGate gate,
    ({AvailableUpdate update, File file}) ready, {
    required bool quitting,
  }) async {
    final version = ready.update.version;
    final reason = e is UpdateInstallRefused ? e.reason : 'failed';
    await ref.read(preferencesProvider).setString(UpdateTry.key, UpdateTry(version, DateTime.now(), told: true).text);
    _log('install_not_started', version: version, reason: reason);
    // Said once: in Settings now, or at the next start when Quit goes on, and offered again at the next
    // check (P155a (4)). A package that did not check again goes
    if (reason == 'refused') await _remove(ready.file);
    state = UpdateState(
      ready: reason == 'refused' ? null : ready,
      failed: version,
      failedReason: reason,
      othersOpen: reason == 'others_open',
      checkedAt: state.checkedAt,
    );
    if (quitting) {
      if (ref.read(updateResultFileProvider) case final file?) keepWindowsUpdateResult(file, reason, '$version');
      // Quit's question was asked and answered: the fax printer ends as Quit would end it
      await gate.stop();
    } else {
      await gate.resume();
    }
    return InstallOutcome.notStarted;
  }

  Future<InstallOutcome> _cancel(
    InstallStart start,
    InstallGate gate,
    AppVersion version,
    ({String? tried, String? unasked}) before,
  ) async {
    await start.cancel?.call();
    // Not a try: nothing was installed, and the next quiet moment may do it
    final prefs = ref.read(preferencesProvider);
    for (final (key, value) in [(UpdateTry.key, before.tried), (unaskedKey, before.unasked)]) {
      await (value == null ? prefs.remove(key) : prefs.setString(key, value));
    }
    await gate.resume();
    _log('install_cancelled', version: version);
    return InstallOutcome.notNow;
  }

  /// The person quits from the tray: a waiting update installs first (never
  /// during a call or a fax being sent). What the install did; Quit goes on
  /// unless it [InstallOutcome.started] or the person went back.
  Future<InstallOutcome> installOnQuit() => installNow(quitting: true);
}
