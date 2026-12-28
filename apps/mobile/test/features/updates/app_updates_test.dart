import 'dart:convert';
import 'dart:ffi' show Abi;
import 'dart:io';

import 'package:crypto/crypto.dart';
import 'package:ed25519_edwards/ed25519_edwards.dart' as ed;
import 'package:flutter/foundation.dart';
import 'package:flutter/widgets.dart' show AppLifecycleState;
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/app/providers.dart';
import 'package:neopbx/core/storage/stores.dart';
import 'package:neopbx/features/calls/call_providers.dart';
import 'package:neopbx/features/calls/call_samples.dart';
import 'package:neopbx/features/calls/call_state.dart';
import 'package:neopbx/features/desktop/updates/desktop_updater.dart';
import 'package:neopbx/features/desktop/updates/update_providers.dart';
import 'package:neopbx/features/fax/fax_providers.dart';
import 'package:neopbx/features/updates/android_certificate.dart';
import 'package:neopbx/features/updates/app_updates.dart';

/// Releases as desktop-release.yml publishes them: the desktop app's list,
/// and the Android app's beside it when the release has one.
class _Releases {
  final keys = ed.generateKey();
  final files = <String, Uint8List>{};
  final releases = <Object?>[];
  var downloads = 0;

  static int code(String version) {
    final v = AppVersion.parse(version)!;
    final last = v.pre.isEmpty ? 900 : int.parse(v.pre.split('.').last);
    return (v.major * 10000 + v.minor * 100 + v.patch) * 1000 + last;
  }

  void release(
    String version, {
    bool android = true,
    int? versionCode,
    String certificate = androidCertificate,
    String product = 'neopbx-android',
  }) {
    final base = 'https://github.com/desktop-v$version';
    final apk = Uint8List.fromList(utf8.encode('apk $version'));
    void list(String name, String product, String file, String os, String arch, Map<String, Object?> more) {
      final data = Uint8List.fromList(
        utf8.encode(
          jsonEncode({
            'schema_version': 1,
            'product': product,
            'version': version,
            'prerelease': version.contains('-'),
            if (os == 'android') 'certificate_sha256': certificate,
            'files': [
              {
                'name': file,
                'os': os,
                'arch': arch,
                'size_bytes': apk.length,
                'sha256': '${sha256.convert(apk)}',
                ...more,
              },
            ],
          }),
        ),
      );
      files['$base/$name'] = data;
      files['$base/$name.sig'] = Uint8List.fromList(ed.sign(keys.privateKey, data));
      files['$base/$file'] = apk;
    }

    list('manifest.json', 'neopbx-desktop', 'neopbx-desktop-$version-windows-x64.exe', 'windows', 'x64', {});
    if (android) {
      list('android-manifest.json', product, 'neopbx-android-$version-arm64.apk', 'android', 'arm64', {
        'version_code': versionCode ?? code(version),
      });
    }
    releases.insert(0, {
      'tag_name': 'desktop-v$version',
      'draft': false,
      'prerelease': version.contains('-'),
      'assets': [
        for (final f in files.keys.where((f) => f.startsWith('$base/')))
          {'name': f.substring(base.length + 1), 'browser_download_url': f},
      ],
    });
  }

  DesktopUpdater updater({String current = '1.3.0', UpdateProduct product = UpdateProduct.android}) => DesktopUpdater(
    current: AppVersion.parse(current)!,
    os: product == UpdateProduct.android ? 'android' : 'windows',
    arch: product == UpdateProduct.android ? 'arm64' : 'x64',
    kind: product == UpdateProduct.android ? 'apk' : 'exe',
    product: product,
    fetch: (url, max) async => url.host == 'api.github.com'
        ? Uint8List.fromList(utf8.encode(jsonEncode(releases)))
        : files['$url'] ?? (throw const HttpException('404')),
    open: (url) async {
      downloads++;
      return Stream.value(files['$url']!);
    },
    key: Uint8List.fromList(keys.publicKey.bytes),
  );
}

class _Installer implements AppInstaller {
  UpdatesOff? off;
  bool wifi = true;
  String answer = 'started';
  bool allowed = true;
  var asked = 0;
  final installed_ = <String>[];
  void Function(String reason)? failed;

  @override
  set onFailed(void Function(String reason)? call) => failed = call;

  @override
  Future<InstalledApp> installed() async => (off: off, versionCode: _Releases.code('1.3.0'), arch: 'arm64');

  @override
  Future<bool> unmetered() async => wifi;

  bool asking = false;
  @override
  Future<bool> giveUp() async {
    final was = asking;
    asking = false;
    return was;
  }

  @override
  Future<bool> mayInstall() async => allowed;

  @override
  Future<bool> askMayInstall() async => ++asked > 0;

  @override
  Future<String> install(File file, AvailableUpdate update) async {
    installed_.add(await file.readAsString());
    return answer;
  }
}

class _Calls extends Fake implements CallStateSource {
  @override
  CallViewState? current;
}

class _Hangups extends Fake implements WaitingHangups {
  @override
  bool hasPendingHangups = false;
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  test('the certificate is the one releases are signed with', () {
    final text = File('../../neopbx-server/cmd/releasesign/android-certificate.txt').readAsLinesSync();
    expect(
      text.where((l) => l.isNotEmpty && !l.startsWith('#')).single.replaceAll(':', '').toLowerCase(),
      androidCertificate,
    );
  });

  test('the update is for the processor the app was built for, whatever the device has (#3295)', () {
    expect(androidArch(Abi.androidArm64), 'arm64');
    expect(androidArch(Abi.androidX64), 'x64');
  });

  group('a release with both apps', () {
    late _Releases source;
    setUp(() => source = _Releases());

    test('each finds its own package, and Android passes over a release without one', () async {
      source
        ..release('1.3.1')
        ..release('1.3.2', android: false);
      final android = await source.updater().check();
      expect(android!.package.name, 'neopbx-android-1.3.1-arm64.apk');
      expect(android.package.versionCode, 10301900);
      final desktop = await source.updater(product: UpdateProduct.desktop).check();
      expect(desktop!.package.name, 'neopbx-desktop-1.3.2-windows-x64.exe');
    });

    test('the desktop list in the place of the Android one is refused, signed as it is', () async {
      source.release('1.3.1', product: 'neopbx-desktop');
      await expectLater(
        source.updater().check(),
        throwsA(isA<UpdateException>().having((e) => e.problem, 'problem', UpdateProblem.badManifest)),
      );
    });

    test('a candidate is not offered', () async {
      source.release('1.4.0-rc.1');
      expect(await source.updater().check(), isNull);
    });
  });

  group('the app', () {
    late _Releases source;
    late _Installer installer;
    late _Calls calls;
    late _Hangups hangups;
    late Directory dir;
    late MemoryPreferencesStore preferences;
    setUp(() {
      debugDefaultTargetPlatformOverride = TargetPlatform.android;
      source = _Releases()..release('1.3.1');
      installer = _Installer();
      calls = _Calls();
      hangups = _Hangups();
      dir = Directory.systemTemp.createTempSync('app-updates-test');
      preferences = MemoryPreferencesStore();
    });
    tearDown(() {
      debugDefaultTargetPlatformOverride = null;
      dir.deleteSync(recursive: true);
    });

    ProviderContainer start({bool direct = true}) {
      var folders = 0;
      final c = ProviderContainer(
        overrides: [
          directBuildProvider.overrideWithValue(direct),
          preferencesProvider.overrideWithValue(preferences),
          appInstallerProvider.overrideWithValue(installer),
          appUpdaterProvider.overrideWith((ref, arch) => source.updater()),
          updateFolderProvider.overrideWithValue(() async => Directory('${dir.path}/${folders++}')..createSync()),
          callStateSourceProvider.overrideWithValue(calls),
          waitingHangupsProvider.overrideWithValue(hangups),
        ],
      );
      addTearDown(c.dispose);
      c.listen(appUpdatesProvider, (_, _) {});
      return c;
    }

    test('a build for a store has no updates', () => expect(start(direct: false).read(appUpdatesProvider), isNull));

    test('downloads the update and installs it with the tap, never by itself', () async {
      final c = start();
      await c.read(appUpdatesProvider.notifier).check();
      expect('${c.read(appUpdatesProvider)!.ready!.update.version}', '1.3.1');
      expect(installer.installed_, isEmpty);
      await c.read(appUpdatesProvider.notifier).install();
      expect(installer.installed_, ['apk 1.3.1']);
      expect(c.read(appUpdatesProvider)!.installing, isTrue);
    });

    test('says why Android asks, opens its page with the next tap, and goes on once it is allowed', () async {
      installer.allowed = false;
      final c = start();
      final updates = c.read(appUpdatesProvider.notifier);
      await updates.check();
      await updates.install();
      expect(c.read(appUpdatesProvider)!.failed, 'permission');
      expect(installer.asked, 0);
      await updates.install();
      expect(installer.asked, 1);
      // Back without it: nothing happens, and the next look at the app does nothing either
      updates.didChangeAppLifecycleState(AppLifecycleState.resumed);
      await Future<void>.delayed(Duration.zero);
      installer.allowed = true;
      updates.didChangeAppLifecycleState(AppLifecycleState.resumed);
      await Future<void>.delayed(const Duration(milliseconds: 50));
      expect(installer.installed_, isEmpty);
      installer.allowed = false;
      await updates.install();
      installer.allowed = true;
      updates.didChangeAppLifecycleState(AppLifecycleState.resumed);
      await Future<void>.delayed(const Duration(milliseconds: 100));
      expect(installer.installed_, ['apk 1.3.1']);
    });

    test("Android's question left with the Home button is taken back, and Update works again", () async {
      AppUpdates.answerTakes = const Duration(milliseconds: 20);
      addTearDown(() => AppUpdates.answerTakes = const Duration(seconds: 2));
      final c = start();
      final updates = c.read(appUpdatesProvider.notifier);
      await updates.check();
      await updates.install();
      // Android 12 and later ask nothing, and after a yes there is no question left: the app resumes while they install
      updates.didChangeAppLifecycleState(AppLifecycleState.resumed);
      await Future<void>.delayed(const Duration(milliseconds: 60));
      expect(c.read(appUpdatesProvider)!.installing, isTrue);
      installer.asking = true;
      updates.didChangeAppLifecycleState(AppLifecycleState.resumed);
      // The question comes up after all: it stays
      updates.didChangeAppLifecycleState(AppLifecycleState.inactive);
      await Future<void>.delayed(const Duration(milliseconds: 60));
      expect(c.read(appUpdatesProvider)!.installing, isTrue);
      updates.didChangeAppLifecycleState(AppLifecycleState.resumed);
      await Future<void>.delayed(const Duration(milliseconds: 60));
      expect(c.read(appUpdatesProvider)!.installing, isFalse);
      expect(c.read(appUpdatesProvider)!.failed, isNull);
      await updates.install();
      expect(installer.installed_.length, 2);
    });

    test('waits while a call is up, a fax is on its way or a hang-up is pending', () async {
      final c = start();
      final updates = c.read(appUpdatesProvider.notifier);
      await updates.check();
      calls.current = CallSamples.active;
      await updates.install();
      calls.current = null;
      hangups.hasPendingHangups = true;
      await updates.install();
      hangups.hasPendingHangups = false;
      await c.read(faxUploadsProvider.notifier).during(updates.install);
      expect(installer.installed_, isEmpty);
      expect(c.read(appUpdatesProvider)!.failed, 'busy');
      expect(c.read(appUpdatesProvider)!.ready, isNotNull);
    });

    test('keeps to Wi-Fi, and loads when the person allows any connection', () async {
      installer.wifi = false;
      final c = start();
      final updates = c.read(appUpdatesProvider.notifier);
      await updates.check();
      expect(c.read(appUpdatesProvider)!.checkedAt, isNull);
      await updates.check(asked: true);
      expect('${c.read(appUpdatesProvider)!.waitsForWifi}', '1.3.1');
      expect(source.downloads, 0);
      await updates.setWifiOnly(false);
      expect(c.read(appUpdatesProvider)!.ready, isNotNull);
      expect(await preferences.getString('updates.wifi_only'), 'false');
    });

    test('does not look for an app a store or an administrator looks after', () async {
      for (final off in UpdatesOff.values) {
        installer.off = off;
        final c = start();
        await c.read(appUpdatesProvider.notifier).check(asked: true);
        expect(c.read(appUpdatesProvider)!.off, off);
      }
      expect(source.downloads, 0);
    });

    test('a file changed since the download is not handed over, nor offered again', () async {
      final c = start();
      final updates = c.read(appUpdatesProvider.notifier);
      await updates.check();
      c.read(appUpdatesProvider)!.ready!.file.writeAsStringSync('apk 1.3.2');
      await updates.install();
      await Future<void>.delayed(const Duration(milliseconds: 50));
      expect(installer.installed_, isEmpty);
      expect(c.read(appUpdatesProvider)!.ready, isNull);
      expect(c.read(appUpdatesProvider)!.problem, UpdateProblem.badDownload);
    });

    test('a package the last checks refuse is said, and not loaded again', () async {
      final c = start();
      final updates = c.read(appUpdatesProvider.notifier);
      await updates.check();
      installer.answer = 'certificate';
      await updates.install();
      await Future<void>.delayed(const Duration(milliseconds: 50));
      expect(c.read(appUpdatesProvider)!.problem, UpdateProblem.badSignature);
      await updates.check();
      expect(c.read(appUpdatesProvider)!.ready, isNull);
      expect(c.read(appUpdatesProvider)!.problem, UpdateProblem.badSignature);
      expect(source.downloads, 1);
      // The next release is a new one
      source.release('1.3.2');
      await updates.check();
      expect('${c.read(appUpdatesProvider)!.ready!.update.version}', '1.3.2');
    });

    test('a list for another certificate, or without a higher number, is no update', () async {
      source = _Releases()..release('1.3.1', certificate: 'ab' * 32);
      final c = start();
      await c.read(appUpdatesProvider.notifier).check();
      expect(c.read(appUpdatesProvider)!.problem, UpdateProblem.badManifest);
      source = _Releases()..release('1.3.1', versionCode: 10300900);
      final d = start();
      await d.read(appUpdatesProvider.notifier).check();
      expect(d.read(appUpdatesProvider)!.ready, isNull);
      expect(source.downloads, 0);
    });

    test("Android's refusal is kept with the update, a person's no is not", () async {
      final c = start();
      final updates = c.read(appUpdatesProvider.notifier);
      await updates.check();
      await updates.install();
      installer.failed!('developer_verification');
      expect(c.read(appUpdatesProvider)!.failed, 'developer_verification');
      expect(c.read(appUpdatesProvider)!.ready, isNotNull);
      await updates.install();
      installer.failed!('cancelled');
      expect(c.read(appUpdatesProvider)!.failed, isNull);
      expect(c.read(appUpdatesProvider)!.installing, isFalse);
    });
  });
}
