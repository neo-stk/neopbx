import 'dart:async';
import 'dart:ffi' show Abi;
import 'dart:io';

import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart';
import 'package:flutter/widgets.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../app/providers.dart';
import '../calls/call_providers.dart';
import '../desktop/updates/desktop_updater.dart';
import '../desktop/updates/release_key.dart';
import '../desktop/updates/update_providers.dart'
    show UpdateHttp, buildVersion, removeStaleUpdateFolders, updateFolderProvider, updateSpreadProvider;
import '../fax/fax_providers.dart';
import 'android_certificate.dart';

/// Whether this is the Android package we release ourselves
/// (tool/android_release_build.sh): it updates itself and stays connected
/// without push. A store's build does neither (docs/mobile.md).
const directBuild = bool.fromEnvironment('NEOPBX_DIRECT');

final directBuildProvider = Provider<bool>((ref) => directBuild && defaultTargetPlatform == TargetPlatform.android);

/// Why the app does not look for updates itself.
enum UpdatesOff {
  /// A store or a device management installed it, and updates it.
  otherApp,

  /// The administrator switched it off in the device management.
  administrator,

  /// Somebody else built this copy: it takes no update of ours.
  ownBuild,
}

/// What Android says about the installed app.
typedef InstalledApp = ({UpdatesOff? off, int versionCode, String arch});

/// The processor this copy of the app was built for, not the device's: a Chromebook runs the ARM app
/// too, and its update is the ARM one (#3295).
String androidArch(Abi abi) => abi == Abi.androidX64 ? 'x64' : 'arm64';

/// The native side: channel org.neopbx.app/updates (AppUpdates.kt).
class AppInstaller {
  AppInstaller([this._channel = const MethodChannel('org.neopbx.app/updates')]);

  final MethodChannel _channel;

  /// Called with the reason when an update Android has did not go through.
  set onFailed(void Function(String reason)? call) => _channel.setMethodCallHandler(
    call == null
        ? null
        : (m) async {
            if (m.method == 'failed') call('${m.arguments}');
          },
  );

  Future<InstalledApp> installed() async {
    final info = await _channel.invokeMapMethod<String, Object?>('info') ?? const {};
    final certificates = info['certificates'];
    final code = info['versionCode'];
    return (
      off: info['fromAnotherApp'] != false
          ? UpdatesOff.otherApp
          : info['allowed'] != true
          ? UpdatesOff.administrator
          : certificates is! List || certificates.length != 1 || certificates.single != androidCertificate
          ? UpdatesOff.ownBuild
          : null,
      versionCode: code is int ? code : 0,
      arch: androidArch(Abi.current()),
    );
  }

  /// Whether the connection costs nothing by the megabyte (Wi-Fi, mostly).
  Future<bool> unmetered() async => await _channel.invokeMethod<bool>('unmetered') ?? false;

  /// Whether the person allowed the app to install its updates. Android asks
  /// that once, on a page of its own ([askMayInstall]).
  Future<bool> mayInstall() async => await _channel.invokeMethod<bool>('mayInstall') ?? false;

  Future<bool> askMayInstall() async => await _channel.invokeMethod<bool>('askMayInstall') ?? false;

  /// Takes the update back when Android's question about it is still open.
  Future<bool> giveUp() async => await _channel.invokeMethod<bool>('giveUp') ?? false;

  /// Hands [file] to Android after the last checks: `started`, or why not
  /// (`busy`, `package`, `certificate`, `version`, `changed`, `no_space`,
  /// `failed`). Android then ends the app and starts the new one, or
  /// [onFailed] says why it did not.
  Future<String> install(File file, AvailableUpdate update) async =>
      await _channel.invokeMethod<String>('install', {
        'path': file.path,
        'sha256': update.package.sha256,
        'certificate': androidCertificate,
        'versionCode': update.package.versionCode,
      }) ??
      'failed';
}

final appInstallerProvider = Provider<AppInstaller>((ref) => AppInstaller());

/// The updater for this phone. Tests give their own.
final appUpdaterProvider = Provider.family<DesktopUpdater?, String>((ref, arch) {
  final current = AppVersion.parse(buildVersion);
  final key = releaseKeyFrom(releaseKeyPem);
  if (current == null || key == null) return null;
  final http = UpdateHttp(userAgent: 'NeoPBX Android');
  ref.onDispose(() => http.client.close(force: true));
  return DesktopUpdater(
    current: current,
    os: 'android',
    arch: arch,
    kind: 'apk',
    fetch: http.get,
    open: http.open,
    key: key,
    product: UpdateProduct.android,
  );
});

@immutable
class AppUpdatesState {
  const AppUpdatesState({
    this.off,
    this.looking = false,
    this.waitsForWifi,
    this.ready,
    this.installing = false,
    this.problem,
    this.failed,
    this.checkedAt,
    this.wifiOnly = true,
  });

  final UpdatesOff? off;

  /// A look or a download is under way.
  final bool looking;

  /// A newer version that downloads once the phone is on Wi-Fi.
  final AppVersion? waitsForWifi;

  /// A checked update, downloaded, that waits for the person's tap.
  final ({AvailableUpdate update, File file})? ready;

  /// Android has the update.
  final bool installing;
  final UpdateProblem? problem;

  /// Why the update did not go in, as [AppInstaller] names it; or
  /// `permission`: the next tap opens Android's page for it.
  final String? failed;
  final DateTime? checkedAt;
  final bool wifiOnly;

  AppUpdatesState _with({
    UpdatesOff? Function()? off,
    bool? looking,
    AppVersion? Function()? waitsForWifi,
    ({AvailableUpdate update, File file})? Function()? ready,
    bool? installing,
    UpdateProblem? Function()? problem,
    String? Function()? failed,
    DateTime? checkedAt,
    bool? wifiOnly,
  }) => AppUpdatesState(
    off: off == null ? this.off : off(),
    looking: looking ?? this.looking,
    waitsForWifi: waitsForWifi == null ? this.waitsForWifi : waitsForWifi(),
    ready: ready == null ? this.ready : ready(),
    installing: installing ?? this.installing,
    problem: problem == null ? this.problem : problem(),
    failed: failed == null ? this.failed : failed(),
    checkedAt: checkedAt ?? this.checkedAt,
    wifiOnly: wifiOnly ?? this.wifiOnly,
  );
}

/// Looks for a new version of the APK from GitHub, downloads it and offers
/// it; the person's tap installs it, never during a call. Null in a store's
/// build and on every other system.
final appUpdatesProvider = NotifierProvider<AppUpdates, AppUpdatesState?>(AppUpdates.new);

class AppUpdates extends Notifier<AppUpdatesState?> with WidgetsBindingObserver {
  static const _wifiOnlyKey = 'updates.wifi_only';

  /// How often the app looks, spread as on a computer so that the phones
  /// behind one address do not ask GitHub at once.
  static const firstCheck = Duration(minutes: 1);
  static const firstSpread = Duration(minutes: 10);
  static const between = Duration(hours: 5, minutes: 30);
  static const betweenSpread = Duration(hours: 1);

  @visibleForTesting
  static Duration answerTakes = const Duration(seconds: 2);

  Timer? _timer;
  bool _checking = false;
  bool _resumed = true;

  @override
  AppUpdatesState? build() {
    if (!ref.watch(directBuildProvider)) return null;
    final installer = ref.watch(appInstallerProvider)..onFailed = _failed;
    _timer = Timer(firstCheck + ref.read(updateSpreadProvider)(firstSpread), _tick);
    WidgetsBinding.instance.addObserver(this);
    ref.onDispose(() {
      _timer?.cancel();
      WidgetsBinding.instance.removeObserver(this);
      installer.onFailed = null;
    });
    // What an update left behind: Android ended the app before it could tidy
    unawaited(removeStaleUpdateFolders(Directory.systemTemp));
    unawaited(_load());
    return const AppUpdatesState();
  }

  Future<void> _load() async {
    final wifiOnly = await ref.read(preferencesProvider).getString(_wifiOnlyKey) != 'false';
    final off = await _off();
    if (ref.mounted) state = state?._with(wifiOnly: wifiOnly, off: () => off);
  }

  Future<UpdatesOff?> _off() async {
    try {
      return (await ref.read(appInstallerProvider).installed()).off;
    } on Object {
      return UpdatesOff.ownBuild;
    }
  }

  Future<void> _tick() async {
    try {
      await check();
    } finally {
      if (ref.mounted) _timer = Timer(between + ref.read(updateSpreadProvider)(betweenSpread), _tick);
    }
  }

  // A phone that slept stopped the timer: look when the person opens the app
  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    _resumed = state == AppLifecycleState.resumed;
    if (state == AppLifecycleState.resumed && _asked) {
      _asked = false;
      unawaited(_goOn());
      return;
    }
    if (state == AppLifecycleState.resumed && (this.state?.installing ?? false)) {
      unawaited(_takeBack());
      return;
    }
    final last = this.state?.checkedAt;
    if (state == AppLifecycleState.resumed && last != null && DateTime.now().difference(last) > between) {
      unawaited(check());
    }
  }

  Future<void> setWifiOnly(bool value) async {
    state = state?._with(wifiOnly: value);
    await ref.read(preferencesProvider).setString(_wifiOnlyKey, '$value');
    if (!value && state?.waitsForWifi != null) await check();
  }

  /// Looks again, also with an update waiting: one withdrawn or replaced
  /// meanwhile is not offered. [asked]: the person did, so any connection
  /// may carry the look itself; the download still keeps to Wi-Fi.
  Future<void> check({bool asked = false}) async {
    final now = state;
    if (now == null || _checking || now.installing) return;
    _checking = true;
    state = now._with(looking: true, problem: () => null);
    try {
      final installer = ref.read(appInstallerProvider);
      final installed = await installer.installed();
      if (installed.off != null) {
        await _drop();
        state = AppUpdatesState(off: installed.off, wifiOnly: state!.wifiOnly);
        return;
      }
      final cheap = !state!.wifiOnly || await installer.unmetered();
      if (!cheap && !asked) {
        // The last look keeps its time, so that opening the app on Wi-Fi looks again
        state = state!._with(looking: false);
        return;
      }
      final updater = ref.read(appUpdaterProvider(installed.arch));
      var update = await updater?.check();
      // Signed by us, and still not an update of this app
      if (update != null && update.package.versionCode <= installed.versionCode) update = null;
      if (update != null && update.certificate != androidCertificate) {
        throw const UpdateException(UpdateProblem.badManifest, 'certificate');
      }
      // Refused before it was installed: not loaded again every few hours
      if (update != null && update.package.sha256 == _refused) {
        throw const UpdateException(UpdateProblem.badSignature, 'refused before');
      }
      final ready = state!.ready;
      if (update == null || ready?.update.package.sha256 != update.package.sha256) await _drop();
      AppUpdatesState done({AppVersion? waits, ({AvailableUpdate update, File file})? ready}) => AppUpdatesState(
        waitsForWifi: waits,
        ready: ready,
        checkedAt: DateTime.now(),
        wifiOnly: state!.wifiOnly,
        failed: ready != null ? state!.failed : null,
      );
      if (update == null) {
        state = done();
      } else if (state!.ready case final kept?) {
        state = done(ready: kept);
      } else if (!cheap) {
        state = done(waits: update.version);
      } else {
        final folder = await ref.read(updateFolderProvider)();
        try {
          final file = await updater!.download(update, folder);
          state = done(ready: (update: update, file: file));
        } on Object {
          await _delete(folder);
          rethrow;
        }
      }
    } on Object catch (e) {
      if (!ref.mounted) return;
      state = state!._with(
        looking: false,
        problem: () => e is UpdateException ? e.problem : UpdateProblem.badDownload,
        checkedAt: DateTime.now(),
      );
    } finally {
      _checking = false;
    }
  }

  Future<void> _drop() async {
    final ready = state?.ready;
    if (ready == null) return;
    state = state!._with(ready: () => null, failed: () => null);
    await _delete(ready.file.parent);
  }

  Future<void> _delete(Directory folder) async {
    try {
      await folder.delete(recursive: true);
    } on Object {
      // The next start tidies the rest
    }
  }

  /// A call is up or rings, a fax is on its way, or a hang-up has not
  /// reached its server.
  bool _busy() =>
      ref.read(callStateSourceProvider).current != null ||
      ref.read(faxUploadsProvider) > 0 ||
      ref.read(waitingHangupsProvider).hasPendingHangups;

  /// The SHA-256 of a package the last checks refused.
  String? _refused;

  // Android's page for the permission is open
  bool _asked = false;

  /// Back from Android's page: what the person's tap began goes on, when
  /// they allowed it.
  Future<void> _goOn() async {
    if (await ref.read(appInstallerProvider).mayInstall()) await install();
  }

  /// Android's question was left with the Home button: the update can be
  /// tapped again. A yes brings the app back too, and takes a moment to
  /// reach Android's installer.
  Future<void> _takeBack() async {
    await Future<void>.delayed(answerTakes);
    // Not mounted, answered with no, or the question has only come up now
    if (!ref.mounted || !(state?.installing ?? false) || !_resumed) return;
    if (await ref.read(appInstallerProvider).giveUp()) _failed('cancelled');
  }

  /// The person tapped Update.
  Future<void> install() async {
    final now = state;
    final ready = now?.ready;
    if (now == null || ready == null || now.installing || _checking) return;
    final installer = ref.read(appInstallerProvider);
    if (!await installer.mayInstall()) {
      // First why, then Android's page with its warning
      if (now.failed == 'permission') {
        _asked = await installer.askMayInstall();
      } else {
        state = now._with(failed: () => 'permission');
      }
      return;
    }
    if (_busy()) {
      state = now._with(failed: () => 'busy');
      return;
    }
    state = now._with(installing: true, failed: () => null);
    String said;
    try {
      final installed = await installer.installed();
      final updater = ref.read(appUpdaterProvider(installed.arch));
      if (installed.off != null) {
        await _drop();
        state = AppUpdatesState(off: installed.off, wifiOnly: now.wifiOnly);
        return;
      }
      if (updater == null || !await updater.verify(ready.file, ready.update)) {
        said = 'changed';
      } else if (_busy()) {
        said = 'busy';
      } else {
        said = await installer.install(ready.file, ready.update);
      }
    } on Object {
      said = 'failed';
    }
    if (said != 'started') _failed(said);
  }

  void _failed(String reason) {
    final now = state;
    if (now == null) return;
    // The person went back at Android's question: nothing to say
    state = now._with(installing: false, failed: () => reason == 'cancelled' ? null : reason);
    // A file that is no update of ours is not offered again; one that changed on the phone is loaded anew
    if (const {'changed', 'package', 'certificate', 'version'}.contains(reason)) {
      if (reason != 'changed') _refused = now.ready?.update.package.sha256;
      final problem = reason == 'changed' ? UpdateProblem.badDownload : UpdateProblem.badSignature;
      unawaited(_drop().then((_) => state = state?._with(problem: () => problem)));
    }
  }
}
