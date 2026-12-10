import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:crypto/crypto.dart';
import 'package:ed25519_edwards/ed25519_edwards.dart' as ed;
import 'package:flutter/foundation.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/app/providers.dart';
import 'package:neopbx/core/platform/desktop_window.dart';
import 'package:neopbx/core/storage/stores.dart';
import 'package:neopbx/features/calls/call_providers.dart';
import 'package:neopbx/features/calls/call_samples.dart';
import 'package:neopbx/features/calls/call_state.dart';
import 'package:neopbx/features/desktop/strip/strip_state.dart';
import 'package:neopbx/features/desktop/updates/desktop_updater.dart';
import 'package:neopbx/features/desktop/updates/release_key.dart';
import 'package:neopbx/features/desktop/updates/update_providers.dart';

/// A release source in memory: GitHub's release list, the signed manifest,
/// the package.
class _Releases {
  _Releases() : keys = ed.generateKey();

  final ed.KeyPair keys;
  final files = <String, Uint8List>{};
  final fetched = <String>[];
  var releases = <Map<String, Object?>>[];

  Uint8List get publicKey => Uint8List.fromList(keys.publicKey.bytes);

  void release(
    String version, {
    bool prerelease = false,
    bool draft = false,
    Uint8List? package,
    String? signedVersion,
  }) {
    final pkg = package ?? Uint8List.fromList(utf8.encode('installer $version'));
    final name = 'neopbx-desktop-$version-windows-x64-setup.exe';
    final manifest = utf8.encode(
      jsonEncode({
        'schema_version': 1,
        'product': 'neopbx-desktop',
        'version': signedVersion ?? version,
        'commit': 'a' * 40,
        'created_at': '2026-12-10T09:00:00.000Z',
        'prerelease': prerelease,
        'files': [
          {'name': name, 'os': 'windows', 'arch': 'x64', 'size_bytes': pkg.length, 'sha256': '${sha256.convert(pkg)}'},
        ],
      }),
    );
    final base = 'https://downloads.example.com/desktop-v$version';
    files['$base/manifest.json'] = Uint8List.fromList(manifest);
    files['$base/manifest.json.sig'] = Uint8List.fromList(ed.sign(keys.privateKey, Uint8List.fromList(manifest)));
    files['$base/$name'] = pkg;
    releases.add({
      'tag_name': 'desktop-v$version',
      'draft': draft,
      'prerelease': prerelease,
      'body': 'Notes of $version',
      'assets': [
        for (final n in ['manifest.json', 'manifest.json.sig', name]) {'name': n, 'browser_download_url': '$base/$n'},
      ],
    });
  }

  Future<Uint8List> fetch(Uri url) async {
    fetched.add('$url');
    if (url.host == 'api.github.com') return Uint8List.fromList(utf8.encode(jsonEncode(releases)));
    final f = files['$url'];
    if (f == null) throw HttpException('404', uri: url);
    return f;
  }

  DesktopUpdater updater({String current = '1.0.0', Uint8List? key, String kind = 'exe'}) => DesktopUpdater(
    current: AppVersion.parse(current)!,
    os: 'windows',
    arch: 'x64',
    kind: kind,
    fetch: fetch,
    key: key ?? publicKey,
  );
}

void main() {
  test('the app\'s release key is the server\'s, and there is none yet: nothing installs', () {
    final server = File('../../neopbx-server/updater/release-key.pub').readAsStringSync();
    String key(String pem) => pem.split('\n').where((l) => l.trim().isNotEmpty && !l.startsWith('#')).join('\n');
    expect(key(releaseKeyPem), key(server), reason: 'copy neopbx-server/updater/release-key.pub into release_key.dart');
    expect(releaseKeyFrom(releaseKeyPem), isNull);
    // A key as releasesign writes it.
    final der = [0x30, 0x2a, 0x30, 0x05, 0x06, 0x03, 0x2b, 0x65, 0x70, 0x03, 0x21, 0x00, ...List.filled(32, 7)];
    final pem = '-----BEGIN PUBLIC KEY-----\n${base64.encode(der)}\n-----END PUBLIC KEY-----\n';
    expect(releaseKeyFrom(pem), List.filled(32, 7));
  });

  test('versions: a release is newer than its pre-releases', () {
    final v = AppVersion.parse;
    expect(v('1.2.0')! > v('1.1.9')!, isTrue);
    expect(v('1.2.0')! > v('1.2.0-rc.2')!, isTrue);
    expect(v('1.2.0-rc.2')! > v('1.2.0-rc.1')!, isTrue);
    expect(v('v1.0.0+5'), v('1.0.0'));
    expect(v('1.0'), isNull);
  });

  group('check and download', () {
    late _Releases source;
    late Directory dir;

    setUp(() async {
      source = _Releases();
      dir = await Directory.systemTemp.createTemp('neopbx-update');
    });
    tearDown(() => dir.delete(recursive: true));

    test('the newest desktop release newer than this one; drafts and pre-releases left out', () async {
      source
        ..release('1.1.0')
        ..release('1.3.0', draft: true)
        ..release('1.2.0-rc.1', prerelease: true)
        ..release('1.2.0');
      source.releases.add({'tag_name': 'v9.9.9', 'assets': <Object>[]});
      final update = await source.updater().check();
      expect(update!.version, AppVersion.parse('1.2.0'));
      expect(update.package.name, 'neopbx-desktop-1.2.0-windows-x64-setup.exe');
      expect(update.notes, 'Notes of 1.2.0');
      final file = await source.updater().download(update, dir);
      expect(file.readAsStringSync(), 'installer 1.2.0');

      expect((await source.updater().check(prerelease: true))!.version, AppVersion.parse('1.2.0'));
      expect(await source.updater(current: '1.2.0').check(), isNull);
    });

    test('without a release key nothing is fetched past the list and nothing installs', () async {
      source.release('1.1.0');
      final updater = DesktopUpdater(
        current: AppVersion.parse('1.0.0')!,
        os: 'windows',
        arch: 'x64',
        kind: 'exe',
        fetch: source.fetch,
      );
      await expectLater(
        updater.check(),
        throwsA(isA<UpdateException>().having((e) => e.problem, 'problem', UpdateProblem.noKey)),
      );
      expect(source.fetched.where((u) => u.contains('manifest')), isEmpty);
    });

    test('a changed manifest, another key, a wrong version, a changed package: refused', () async {
      Future<UpdateProblem?> problem(Future<Object?> Function() run) async {
        try {
          await run();
          return null;
        } on UpdateException catch (e) {
          return e.problem;
        }
      }

      source.release('1.1.0');
      final manifestUrl = source.files.keys.firstWhere((k) => k.endsWith('manifest.json'));
      final good = source.files[manifestUrl]!;
      source.files[manifestUrl] = Uint8List.fromList(utf8.encode(utf8.decode(good).replaceFirst('x64', 'arm64')));
      expect(await problem(() => source.updater().check()), UpdateProblem.badSignature);
      source.files[manifestUrl] = good;

      final other = Uint8List.fromList(ed.generateKey().publicKey.bytes);
      expect(await problem(() => source.updater(key: other).check()), UpdateProblem.badSignature);

      expect(await problem(() => source.updater(kind: 'msi').check()), UpdateProblem.noPackage);

      final liar = _Releases()..release('1.1.0', signedVersion: '1.0.1');
      expect(await problem(() => liar.updater().check()), UpdateProblem.badManifest);

      final update = (await source.updater().check())!;
      final pkgUrl = source.files.keys.firstWhere((k) => k.endsWith('.exe'));
      source.files[pkgUrl] = Uint8List.fromList(utf8.encode('installer 1.1.1'));
      expect(await problem(() => source.updater().download(update, dir)), UpdateProblem.badDownload);
      expect(dir.listSync(), isEmpty, reason: 'nothing kept that does not match');
    });
  });

  group('installing', () {
    late _Releases source;
    late Directory dir;
    late FixedDesktopWindow window;
    late _Calls calls;
    late List<String> installed;

    setUp(() async {
      debugDefaultTargetPlatformOverride = TargetPlatform.windows;
      source = _Releases()..release('1.1.0');
      dir = await Directory.systemTemp.createTemp('neopbx-update');
      window = FixedDesktopWindow();
      calls = _Calls();
      installed = [];
    });
    tearDown(() async {
      debugDefaultTargetPlatformOverride = null;
      await dir.delete(recursive: true);
    });

    ProviderContainer start() {
      final c = ProviderContainer(
        overrides: [
          preferencesProvider.overrideWithValue(MemoryPreferencesStore()),
          secretStoreProvider.overrideWithValue(MemorySecretStore()),
          updaterProvider.overrideWithValue(source.updater()),
          updateFolderProvider.overrideWithValue(dir),
          desktopWindowProvider.overrideWithValue(window),
          callStateSourceProvider.overrideWithValue(calls),
          packageInstallerProvider.overrideWithValue((file, kind) async {
            installed.add('${file.uri.pathSegments.last} $kind');
            return true;
          }),
        ],
      );
      addTearDown(c.dispose);
      return c;
    }

    test('a preview build never looks for an update, also when installed from a package', () {
      ProviderContainer with_(String version) {
        final c = ProviderContainer(
          overrides: [appVersionProvider.overrideWithValue(version), installedKindProvider.overrideWithValue('exe')],
        );
        addTearDown(c.dispose);
        return c;
      }

      expect(with_('1.0.0').read(updaterProvider), isNotNull, reason: 'a release build looks for updates');
      expect(with_('0.1.0-preview.395be4a').read(updaterProvider), isNull);
      expect(isPreviewVersion('0.1.0-preview.395be4a'), isTrue);
      expect(isPreviewVersion('1.2.0-rc.1'), isFalse, reason: 'a release candidate is on the pre-release channel');
    });

    test('never during a call; after it, the package installs and the app quits for it', () async {
      final c = start();
      await c.read(updatesProvider.notifier).check();
      expect(c.read(updatesProvider).ready!.update.version, AppVersion.parse('1.1.0'));

      calls.current = CallSamples.active;
      expect(await c.read(updatesProvider.notifier).installNow(), isFalse);
      expect(installed, isEmpty);
      expect(window.events, isEmpty);

      calls.current = null;
      expect(await c.read(updatesProvider.notifier).installNow(), isTrue);
      expect(installed, ['neopbx-desktop-1.1.0-windows-x64-setup.exe exe']);
      expect(window.events, ['quit']);
    });

    test('a refused release is said, not installed', () async {
      source.files[source.files.keys.firstWhere((k) => k.endsWith('.sig'))] = Uint8List(64);
      final c = start();
      await c.read(updatesProvider.notifier).check();
      expect(c.read(updatesProvider).problem, UpdateProblem.badSignature);
      expect(c.read(updatesProvider).ready, isNull);
      expect(await c.read(updatesProvider.notifier).installNow(), isFalse);
    });
  });

  test('the package kind: an AppImage says so; else the installer\'s marker next to the program', () async {
    expect(installKind(environment: const {'APPIMAGE': '/home/clara/NeoPBX.AppImage'}), 'appimage');
    final dir = await Directory.systemTemp.createTemp('neopbx-kind');
    addTearDown(() => dir.delete(recursive: true));
    final exe = '${dir.path}/neopbx';
    expect(
      installKind(executable: exe, environment: const {}),
      isNull,
      reason: 'a build from source is not updated',
    );
    File('${dir.path}/package-kind').writeAsStringSync('msi\n');
    expect(installKind(executable: exe, environment: const {}), 'msi');
    File('${dir.path}/package-kind').writeAsStringSync('zip');
    expect(installKind(executable: exe, environment: const {}), isNull);
  });
}

class _Calls implements CallStateSource {
  @override
  CallViewState? current;

  @override
  Stream<CallViewState?> get changes => const Stream.empty();

  @override
  CallActions get actions => CallActions.none;

  @override
  bool get microphoneAllowed => true;
}
