import 'dart:async';
import 'dart:io';
import 'dart:typed_data';

import 'package:flutter/foundation.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../../core/api/http_api_caller.dart' show appVersion;
import '../../../core/platform/desktop_platform.dart';
import '../../calls/call_providers.dart';
import '../strip/strip_state.dart';
import 'desktop_updater.dart';
import 'release_key.dart';

/// The package this install came from, as its installer wrote it next to
/// the program (`package-kind`: exe, msi, deb, rpm), an AppImage (which
/// says so in `APPIMAGE`), or the disk image on macOS. Null for a build
/// that was not installed from a package: it is not updated.
String? installKind({String? executable, Map<String, String>? environment}) {
  final env = environment ?? Platform.environment;
  if ((env['APPIMAGE'] ?? '').isNotEmpty) return 'appimage';
  final exe = File(executable ?? Platform.resolvedExecutable);
  final sep = Platform.pathSeparator;
  // Next to the program; on macOS in the app's resources.
  for (final marker in [
    File('${exe.parent.path}${sep}package-kind'),
    File('${exe.parent.parent.path}${sep}Resources${sep}package-kind'),
  ]) {
    try {
      final kind = marker.readAsStringSync().trim();
      if (const {'exe', 'msi', 'dmg', 'deb', 'rpm'}.contains(kind)) return kind;
    } on FileSystemException {
      // Not here.
    }
  }
  return null;
}

/// Starts a downloaded package the way its kind installs, and answers
/// whether the app should quit for it.
typedef PackageInstaller = Future<bool> Function(File package, String kind);

Future<bool> installPackage(File package, String kind) async {
  switch (kind) {
    case 'exe':
      // The installer replaces the app once it has quit, then starts it.
      await Process.start(package.path, const ['/S', '--updated'], mode: ProcessStartMode.detached);
      return true;
    case 'msi':
      // Windows asks for an administrator: the MSI installs for everyone.
      await Process.start('msiexec', ['/i', package.path, '/qb'], mode: ProcessStartMode.detached);
      return true;
    case 'appimage':
      // The new AppImage takes the old one's place; the next start runs it.
      final target = File(Platform.environment['APPIMAGE']!);
      final next = await package.copy('${target.path}.new');
      await Process.run('chmod', ['755', next.path]);
      await next.rename(target.path);
      await Process.start(target.path, const [], mode: ProcessStartMode.detached);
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

/// The version this build carries (`--dart-define=NEOPBX_APP_VERSION`).
final appVersionProvider = Provider<String>((ref) => appVersion);

/// The package this copy was installed from (`package-kind` beside it), null
/// when it was not installed from one.
final installedKindProvider = Provider<String?>((ref) => installKind());

/// A preview build (`X.Y.Z-preview.<commit>`) is on no release channel: it
/// never offers or installs an update.
bool isPreviewVersion(String version) => version.contains('-preview');

final updaterProvider = Provider<DesktopUpdater?>((ref) {
  if (!isDesktopPlatform) return null;
  final version = ref.watch(appVersionProvider);
  if (isPreviewVersion(version)) return null;
  final kind = ref.watch(installedKindProvider);
  if (kind == null) return null;
  final client = HttpClient()..userAgent = 'NeoPBX desktop';
  ref.onDispose(() => client.close(force: true));
  Future<Uint8List> fetch(Uri url) async {
    final req = await client.getUrl(url);
    final res = await req.close().timeout(const Duration(minutes: 5));
    if (res.statusCode != 200) throw HttpException('HTTP ${res.statusCode}', uri: url);
    final out = BytesBuilder(copy: false);
    await for (final chunk in res) {
      out.add(chunk);
      if (out.length > 512 * 1024 * 1024) throw HttpException('too large', uri: url);
    }
    return out.takeBytes();
  }

  return DesktopUpdater(
    current: AppVersion.parse(version) ?? const AppVersion(0, 0, 0),
    os: switch (defaultTargetPlatform) {
      TargetPlatform.windows => 'windows',
      TargetPlatform.macOS => 'macos',
      _ => 'linux',
    },
    // macOS releases are universal (Apple silicon and Intel in one).
    arch: defaultTargetPlatform == TargetPlatform.macOS
        ? 'universal'
        : (Platform.version.contains('arm64') ? 'arm64' : 'x64'),
    kind: kind,
    fetch: fetch,
    key: releaseKeyFrom(releaseKeyPem),
  );
});

final packageInstallerProvider = Provider<PackageInstaller>((ref) => installPackage);

/// Where downloads wait for their install.
final updateFolderProvider = Provider<Directory>(
  (ref) => Directory('${Directory.systemTemp.path}${Platform.pathSeparator}neopbx-update'),
);

/// Looks for an update a minute after the start and every six hours,
/// downloads it, and installs it when the app quits or the person asks:
/// never while a call runs.
final updatesProvider = NotifierProvider<Updates, UpdateState>(Updates.new);

class Updates extends Notifier<UpdateState> {
  Timer? _timer;

  @override
  UpdateState build() {
    ref.onDispose(() => _timer?.cancel());
    if (ref.watch(updaterProvider) != null) {
      _timer = Timer(const Duration(minutes: 1), _tick);
    }
    return const UpdateState();
  }

  Future<void> _tick() async {
    await check();
    _timer = Timer(const Duration(hours: 6), _tick);
  }

  Future<void> check() async {
    final updater = ref.read(updaterProvider);
    if (updater == null || state.ready != null) return;
    try {
      final update = await updater.check();
      if (update == null) {
        state = UpdateState(checkedAt: DateTime.now());
        return;
      }
      final file = await updater.download(update, ref.read(updateFolderProvider));
      state = UpdateState(ready: (update: update, file: file), checkedAt: DateTime.now());
    } on UpdateException catch (e) {
      state = UpdateState(problem: e.problem, checkedAt: DateTime.now());
    }
  }

  /// Installs the waiting update unless a call runs, and quits when the
  /// package replaces the app. Answers whether it started the install.
  Future<bool> installNow() async {
    final ready = state.ready;
    final updater = ref.read(updaterProvider);
    if (ready == null || updater == null) return false;
    if (ref.read(callStateSourceProvider).current != null) return false;
    final quit = await ref.read(packageInstallerProvider)(ready.file, updater.kind);
    state = UpdateState(checkedAt: state.checkedAt);
    if (quit) await ref.read(desktopWindowProvider).quit();
    return true;
  }
}
