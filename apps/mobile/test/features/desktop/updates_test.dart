import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:crypto/crypto.dart';
import 'package:ed25519_edwards/ed25519_edwards.dart' as ed;
import 'package:flutter/foundation.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_riverpod/misc.dart' show Override;
import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/app/providers.dart';
import 'package:neopbx/core/logging/app_log.dart';
import 'package:neopbx/core/platform/desktop_window.dart';
import 'package:neopbx/core/storage/stores.dart';
import 'package:neopbx/features/calls/call_providers.dart';
import 'package:neopbx/features/calls/call_samples.dart';
import 'package:neopbx/features/calls/call_state.dart';
import 'package:neopbx/features/chat/chat_providers.dart';
import 'package:neopbx/features/desktop/app_image.dart';
import 'package:neopbx/features/desktop/desktop_providers.dart';
import 'package:neopbx/features/desktop/fax_printer/printer_controller.dart';
import 'package:neopbx/features/desktop/policy.dart';
import 'package:neopbx/features/desktop/strip/strip_state.dart';
import 'package:neopbx/features/desktop/updates/desktop_updater.dart';
import 'package:neopbx/features/desktop/updates/mac_install.dart';
import 'package:neopbx/features/desktop/updates/quiet_moment.dart';
import 'package:neopbx/features/desktop/updates/release_key.dart';
import 'package:neopbx/features/desktop/updates/update_providers.dart';
import 'package:neopbx/features/desktop/updates/windows_install.dart';
import 'package:neopbx/features/fax/fax_providers.dart';
import 'package:neopbx/features/fax/fax_sender.dart';
import 'package:neopbx/features/voicemail/voicemail_audio_platform.dart';
import 'package:neopbx/features/voicemail/voicemail_player.dart';
import 'package:neopbx/features/voicemail/voicemail_providers.dart';
import 'package:neopbx/features/voicemail/voicemail_recorder.dart';

/// A release source in memory: GitHub's release list, the signed manifest,
/// the package, at the hosts the updater fetches from.
class _Releases {
  _Releases() : keys = ed.generateKey();

  final ed.KeyPair keys;
  final files = <String, Uint8List>{};
  final fetched = <String>[];
  var releases = <Object?>[];

  /// GitHub does not answer.
  bool offline = false;

  /// What the package's download sends instead of the file, when set.
  Stream<List<int>> Function()? packageStream;

  Uint8List get publicKey => Uint8List.fromList(keys.publicKey.bytes);

  void release(
    String version, {
    bool prerelease = false,
    bool draft = false,
    Uint8List? package,
    String? signedVersion,
    int? signedSize,
    String arch = 'x64',
    Object? signedPrerelease,
    String kind = 'exe',
  }) {
    final pkg = package ?? Uint8List.fromList(utf8.encode('installer $version'));
    final name = kind == 'exe'
        ? 'neopbx-desktop-$version-windows-$arch-setup.exe'
        : 'neopbx-desktop-$version-${kind == 'appimage' ? 'linux' : 'windows'}-$arch.$kind';
    final manifest = utf8.encode(
      jsonEncode({
        'schema_version': 1,
        'product': 'neopbx-desktop',
        'version': signedVersion ?? version,
        'commit': 'a' * 40,
        'created_at': '2026-12-10T09:00:00.000Z',
        'prerelease': signedPrerelease ?? prerelease,
        'files': [
          {
            'name': name,
            'os': 'windows',
            'arch': arch,
            'size_bytes': signedSize ?? pkg.length,
            'sha256': '${sha256.convert(pkg)}',
          },
        ],
      }),
    );
    final base = 'https://objects.githubusercontent.com/desktop-v$version';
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

  Future<Uint8List> fetch(Uri url, int maxBytes) async {
    fetched.add('$url');
    if (offline) throw const SocketException('no network');
    final body = url.host == 'api.github.com' ? Uint8List.fromList(utf8.encode(jsonEncode(page(url)))) : files['$url'];
    if (body == null) throw HttpException('404', uri: url);
    if (body.length > maxBytes) throw HttpException('too large', uri: url);
    return body;
  }

  /// The page of the release list [url] asks for, as GitHub pages it.
  List<Object?> page(Uri url) {
    final per = int.parse(url.queryParameters['per_page'] ?? '30');
    final number = int.parse(url.queryParameters['page'] ?? '1');
    return releases.skip((number - 1) * per).take(per).toList();
  }

  Future<Stream<List<int>>> open(Uri url) async {
    fetched.add('$url');
    final custom = packageStream;
    if (custom != null) return custom();
    final f = files['$url'];
    if (f == null) throw HttpException('404', uri: url);
    return Stream.fromIterable([f.sublist(0, f.length ~/ 2), f.sublist(f.length ~/ 2)]);
  }

  DesktopUpdater updater({
    String current = '1.0.0',
    Uint8List? key,
    String kind = 'exe',
    String arch = 'x64',
    Duration packageDeadline = const Duration(seconds: 5),
  }) => DesktopUpdater(
    current: AppVersion.parse(current)!,
    os: 'windows',
    arch: arch,
    kind: kind,
    fetch: fetch,
    open: open,
    key: key ?? publicKey,
    packageDeadline: packageDeadline,
  );
}

Future<UpdateProblem?> _problem(Future<Object?> Function() run) async {
  try {
    await run();
    return null;
  } on UpdateException catch (e) {
    return e.problem;
  }
}

String _pem(List<int> key) {
  final der = [0x30, 0x2a, 0x30, 0x05, 0x06, 0x03, 0x2b, 0x65, 0x70, 0x03, 0x21, 0x00, ...key];
  return '-----BEGIN PUBLIC KEY-----\n${base64.encode(der)}\n-----END PUBLIC KEY-----\n';
}

/// A release key file as the repository has it before the owner adds one.
const _emptyKeyPem = '''
# The public key NeoPBX releases are signed with.
# Make it with: go run ./cmd/releasesign keygen
''';

/// Keeps what is logged instead of writing it.
class _Recorded extends AppLog {
  _Recorded() : super('/nowhere');

  final records = <Map<String, Object?>>[];

  @override
  void log(String event, [Map<String, Object?> fields = const {}]) => records.add({'event': event, ...fields});
}

void main() {
  group('the release key', () {
    test('the app\'s copy is the server\'s', () {
      final server = File('../../neopbx-server/updater/release-key.pub').readAsStringSync();
      // A Windows checkout may have the file with CRLF
      String key(String pem) =>
          pem.replaceAll('\r\n', '\n').split('\n').where((l) => l.trim().isNotEmpty && !l.startsWith('#')).join('\n');
      expect(
        key(releaseKeyPem),
        key(server),
        reason: 'copy neopbx-server/updater/release-key.pub into release_key.dart',
      );
      expect(releaseKeyFrom(releaseKeyPem), releaseKeyFrom(server));
    });

    test('none, or one that is not valid, turns the updater off at the start without throwing', () {
      expect(releaseKeyFrom(_emptyKeyPem), isNull);
      expect(releaseKeyGiven(_emptyKeyPem), isFalse);
      for (var i = 0; i < 5; i++) {
        final real = ed.generateKey().publicKey.bytes;
        expect(releaseKeyFrom(_pem(real)), real, reason: 'a key as releasesign writes it');
      }
      final p = (BigInt.one << 255) - BigInt.from(19);
      List<int> le(BigInt n) => [for (var i = 0; i < 32; i++) ((n >> (8 * i)) & BigInt.from(0xff)).toInt()];
      final invalid = <String, List<int>>{
        'all zero': List.filled(32, 0),
        'the neutral point': [1, ...List.filled(31, 0)],
        'order 2 (y = p - 1)': le(p - BigInt.one),
        'order 8': [
          0x26, 0xe8, 0x95, 0x8f, 0xc2, 0xb2, 0x27, 0xb0, 0x45, 0xc3, 0xf4, 0x89, 0xf2, 0xef, 0x98, 0xf0, //
          0xd5, 0xdf, 0xac, 0x05, 0xd3, 0xc6, 0x33, 0x39, 0xb1, 0x38, 0x02, 0x88, 0x6d, 0x53, 0xfc, 0x05,
        ],
        'order 8 with the sign bit': [
          0xc7, 0x17, 0x6a, 0x70, 0x3d, 0x4d, 0xd8, 0x4f, 0xba, 0x3c, 0x0b, 0x76, 0x0d, 0x10, 0x67, 0x0f, //
          0x2a, 0x20, 0x53, 0xfa, 0x2c, 0x39, 0xcc, 0xc6, 0x4e, 0xc7, 0xfd, 0x77, 0x92, 0xac, 0x03, 0xfa,
        ],
        'y = p, not canonical': le(p),
        'y = p + 1, not canonical': le(p + BigInt.one),
        'not on the curve (y = 2)': le(BigInt.two),
      };
      invalid.forEach((name, key) {
        expect(ed25519KeyValid(Uint8List.fromList(key)), isFalse, reason: name);
        expect(releaseKeyFrom(_pem(key)), isNull, reason: name);
      });
      expect(releaseKeyFrom('-----BEGIN PUBLIC KEY-----\n%%%\n-----END PUBLIC KEY-----'), isNull);
      expect(releaseKeyFrom('-----BEGIN PUBLIC KEY-----\nAAAA\n-----END PUBLIC KEY-----'), isNull);
    });

    test('the updater is off without a key, an invalid one, a build version or a package', () {
      final good = _pem(ed.generateKey().publicKey.bytes);
      expect(updaterOffReason(computer: true, kind: 'exe', version: '1.2.0', keyPem: good), isNull);
      expect(updaterOffReason(computer: true, kind: 'exe', version: '1.2.0', keyPem: _emptyKeyPem), 'no release key');
      expect(
        updaterOffReason(computer: true, kind: 'exe', version: '1.2.0', keyPem: _pem(List.filled(32, 0))),
        'the release key is not valid',
      );
      expect(updaterOffReason(computer: true, kind: 'exe', version: '', keyPem: good), 'no build version');
      expect(updaterOffReason(computer: true, kind: 'exe', version: '0.0', keyPem: good), 'no build version');
      expect(
        updaterOffReason(computer: true, kind: null, version: '1.2.0', keyPem: good),
        'not installed from a package',
      );
      expect(updaterOffReason(computer: false, kind: 'exe', version: '1.2.0', keyPem: good), 'not a computer');
      // Today's builds: no version given and no key.
      expect(buildVersion, isEmpty);
    });
  });

  test('versions in SemVer order', () {
    final v = AppVersion.parse;
    expect(v('1.2.0')! > v('1.1.9')!, isTrue);
    expect(v('1.2.0')! > v('1.2.0-rc.2')!, isTrue);
    expect(v('1.2.0-rc.10')! > v('1.2.0-rc.2')!, isTrue, reason: 'numbers as numbers');
    final order = [
      '1.0.0-alpha',
      '1.0.0-alpha.1',
      '1.0.0-alpha.beta',
      '1.0.0-beta',
      '1.0.0-beta.2',
      '1.0.0-beta.11',
      '1.0.0-rc.1',
      '1.0.0',
    ].map((s) => v(s)!).toList();
    for (var i = 1; i < order.length; i++) {
      expect(order[i] > order[i - 1], isTrue, reason: '${order[i]} after ${order[i - 1]}');
    }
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
      source.releases.addAll([
        {'tag_name': 'v9.9.9', 'assets': <Object>[]},
        'not a release',
        {'tag_name': 'desktop-v9.0.0'},
      ]);
      final update = await source.updater().check();
      expect(update!.version, AppVersion.parse('1.2.0'));
      expect(update.package.name, 'neopbx-desktop-1.2.0-windows-x64-setup.exe');
      expect(update.notes, 'Notes of 1.2.0');
      final file = await source.updater().download(update, dir);
      expect(file.readAsStringSync(), 'installer 1.2.0');
      // The signed list and its signature beside it, for the administrator's step to check again
      const base = 'https://objects.githubusercontent.com/desktop-v1.2.0';
      expect(File('${dir.path}/manifest.json').readAsBytesSync(), source.files['$base/manifest.json']);
      expect(File('${dir.path}/manifest.json.sig').readAsBytesSync(), source.files['$base/manifest.json.sig']);
      expect(await source.updater().verify(file, update), isTrue);
      // The SHA-256 is compared whole: one that differs only in its last digit is another package, at the
      // download and before the start (the review's mutants 03 and 04)
      final sum = update.package.sha256;
      final last = sum.substring(sum.length - 1) == '0' ? '1' : '0';
      final other = AvailableUpdate(
        version: update.version,
        package: UpdatePackage(
          name: update.package.name,
          os: update.package.os,
          arch: update.package.arch,
          size: update.package.size,
          sha256: sum.substring(0, sum.length - 1) + last,
        ),
        url: update.url,
        notes: update.notes,
        manifest: update.manifest,
        signature: update.signature,
      );
      expect(await source.updater().verify(file, other), isFalse);
      final elsewhere = await Directory.systemTemp.createTemp('neopbx-update-whole');
      addTearDown(() => elsewhere.delete(recursive: true));
      await expectLater(source.updater().download(other, elsewhere), throwsA(isA<UpdateException>()));

      expect((await source.updater().check(prerelease: true))!.version, AppVersion.parse('1.2.0'));
      expect(await source.updater(current: '1.2.0').check(), isNull);
    });

    test(
      'a desktop release behind more than a page of server releases is found, and the reading stops there',
      () async {
        Map<String, Object?> server(int i) => {
          'tag_name': 'v4.0.$i',
          'draft': false,
          'prerelease': false,
          'assets': <Object>[],
        };
        source.releases.addAll([for (var i = 0; i < 150; i++) server(i)]);
        source
          ..release('1.1.0')
          ..release('1.0.5');
        source.releases.addAll([for (var i = 0; i < 300; i++) server(1000 + i)]);
        final update = await source.updater().check();
        expect(update!.version, AppVersion.parse('1.1.0'));
        final pages = source.fetched.where((u) => u.contains('api.github.com')).toList();
        expect(pages, hasLength(2), reason: 'the page with the newest desktop release is the last one read: $pages');
        expect(pages.first, contains('per_page=$releasesPerPage'));

        // None at all: every page up to the last one, at most maxReleasePages
        final none = _Releases();
        none.releases.addAll([for (var i = 0; i < 250; i++) server(i)]);
        expect(await none.updater().check(), isNull);
        expect(none.fetched, hasLength(3));
        final many = _Releases();
        many.releases.addAll([for (var i = 0; i < 1500; i++) server(i)]);
        expect(await many.updater().check(), isNull);
        expect(many.fetched, hasLength(maxReleasePages));
      },
    );

    test('the channel is the signed manifest\'s: a pre-release GitHub calls a release is refused', () async {
      source.release('1.1.0', signedPrerelease: true);
      expect(await _problem(() => source.updater().check()), UpdateProblem.badManifest);
      expect((await source.updater().check(prerelease: true))!.version, AppVersion.parse('1.1.0'));
      // A manifest that does not say its channel is refused on both
      final unsaid = _Releases()..release('1.1.0', signedPrerelease: 'no');
      expect(await _problem(() => unsaid.updater().check()), UpdateProblem.badManifest);
      expect(await _problem(() => unsaid.updater().check(prerelease: true)), UpdateProblem.badManifest);
    });

    test(
      'the packages main builds are found on each system, and an entry the app cannot use leaves the rest',
      () async {
        // The names the package scripts write (tool/package_windows.sh, package_macos.sh, package_linux.sh)
        final names = {
          ('windows', 'x64', 'exe'): 'neopbx-desktop-1.1.0-windows-x64.exe',
          ('windows', 'x64', 'msi'): 'neopbx-desktop-1.1.0-windows-x64.msi',
          ('windows', 'arm64', 'exe'): 'neopbx-desktop-1.1.0-windows-arm64.exe',
          ('macos', 'universal', 'dmg'): 'neopbx-desktop-1.1.0-macos-universal.dmg',
          ('linux', 'amd64', 'deb'): 'neopbx-desktop-1.1.0-linux-amd64.deb',
          ('linux', 'x86_64', 'rpm'): 'neopbx-desktop-1.1.0-linux-x86_64.rpm',
          ('linux', 'x86_64', 'appimage'): 'neopbx-desktop-1.1.0-linux-x86_64.AppImage',
          ('linux', 'aarch64', 'appimage'): 'neopbx-desktop-1.1.0-linux-aarch64.AppImage',
        };
        final files = <String, Uint8List>{};
        final manifest = utf8.encode(
          jsonEncode({
            'schema_version': 1,
            'product': 'neopbx-desktop',
            'version': '1.1.0',
            'prerelease': false,
            'files': [
              // One the app cannot use: it is left out, the others are not
              {'name': '../evil', 'os': 'windows', 'arch': 'x64', 'size_bytes': 1, 'sha256': 'x'},
              for (final MapEntry(key: (os, arch, _), value: name) in names.entries)
                {
                  'name': name,
                  'os': os,
                  'arch': arch,
                  'size_bytes': (files[name] = Uint8List.fromList(utf8.encode(name))).length,
                  'sha256': '${sha256.convert(files[name]!)}',
                },
            ],
          }),
        );
        const base = 'https://objects.githubusercontent.com/desktop-v1.1.0';
        source.files['$base/manifest.json'] = Uint8List.fromList(manifest);
        source.files['$base/manifest.json.sig'] = Uint8List.fromList(
          ed.sign(source.keys.privateKey, Uint8List.fromList(manifest)),
        );
        for (final e in files.entries) {
          source.files['$base/${e.key}'] = e.value;
        }
        source.releases.add({
          'tag_name': 'desktop-v1.1.0',
          'draft': false,
          'prerelease': false,
          'assets': [
            for (final n in ['manifest.json', 'manifest.json.sig', ...files.keys])
              {'name': n, 'browser_download_url': '$base/$n'},
          ],
        });
        Future<String?> found(String os, String arch, String kind, {String? better}) async => (await DesktopUpdater(
          current: AppVersion.parse('1.0.0')!,
          os: os,
          arch: arch,
          better: better,
          kind: kind,
          fetch: source.fetch,
          open: source.open,
          key: source.publicKey,
        ).check())?.package.name;
        expect(await found('windows', 'x64', 'exe'), names[('windows', 'x64', 'exe')]);
        expect(await found('windows', 'x64', 'msi'), names[('windows', 'x64', 'msi')]);
        expect(await found('macos', 'arm64', 'dmg'), names[('macos', 'universal', 'dmg')]);
        expect(await found('macos', 'x64', 'dmg'), names[('macos', 'universal', 'dmg')]);
        expect(await found('linux', 'x64', 'deb'), names[('linux', 'amd64', 'deb')]);
        expect(await found('linux', 'x64', 'rpm'), names[('linux', 'x86_64', 'rpm')]);
        expect(await found('linux', 'x64', 'appimage'), names[('linux', 'x86_64', 'appimage')]);
        expect(await found('linux', 'arm64', 'appimage'), names[('linux', 'aarch64', 'appimage')]);
        // Nothing for another system: the universal image is macOS's alone
        expect(await _problem(() => found('linux', 'arm64', 'dmg')), UpdateProblem.noPackage);
        expect(await found('windows', 'arm64', 'exe'), names[('windows', 'arm64', 'exe')]);
        // The build for x64 on an ARM computer moves to the package for ARM, and stays where there is none
        expect(await found('windows', 'x64', 'exe', better: 'arm64'), names[('windows', 'arm64', 'exe')]);
        expect(await found('windows', 'x64', 'msi', better: 'arm64'), names[('windows', 'x64', 'msi')]);
        // The system is checked too: the Windows installer is nothing for Linux on the same processor
        expect(await _problem(() => found('linux', 'x64', 'exe')), UpdateProblem.noPackage);
        // A list signed for another product (the server's) is refused
        final server = utf8.encode(utf8.decode(manifest).replaceFirst('"neopbx-desktop"', '"neopbx-server"'));
        source.files['$base/manifest.json'] = Uint8List.fromList(server);
        source.files['$base/manifest.json.sig'] = Uint8List.fromList(
          ed.sign(source.keys.privateKey, Uint8List.fromList(server)),
        );
        expect(await _problem(() => found('windows', 'x64', 'exe')), UpdateProblem.badManifest);
      },
    );

    test('a changed manifest, another key, a wrong version, another system, a changed package: refused', () async {
      source.release('1.1.0');
      final manifestUrl = source.files.keys.firstWhere((k) => k.endsWith('manifest.json'));
      final good = source.files[manifestUrl]!;
      source.files[manifestUrl] = Uint8List.fromList(utf8.encode(utf8.decode(good).replaceFirst('x64', 'arm64')));
      expect(await _problem(() => source.updater().check()), UpdateProblem.badSignature);
      source.files[manifestUrl] = good;

      final other = Uint8List.fromList(ed.generateKey().publicKey.bytes);
      expect(await _problem(() => source.updater(key: other).check()), UpdateProblem.badSignature);
      expect(await _problem(() => source.updater(kind: 'msi').check()), UpdateProblem.noPackage);
      // The signed release is for x64; an arm64 computer finds nothing in it.
      expect(await _problem(() => source.updater(arch: 'arm64').check()), UpdateProblem.noPackage);

      final liar = _Releases()..release('1.1.0', signedVersion: '1.0.1');
      expect(await _problem(() => liar.updater().check()), UpdateProblem.badManifest);

      final update = (await source.updater().check())!;
      final pkgUrl = source.files.keys.firstWhere((k) => k.endsWith('.exe'));
      source.files[pkgUrl] = Uint8List.fromList(utf8.encode('installer 1.1.1'));
      expect(await _problem(() => source.updater().download(update, dir)), UpdateProblem.badDownload);
      expect(dir.listSync(), isEmpty, reason: 'nothing kept that does not match');
    });

    test('only https from GitHub\'s hosts: a plain or foreign address is not fetched', () async {
      source.release('1.1.0');
      final assets = ((source.releases.single as Map)['assets'] as List).cast<Map<String, Object?>>();
      for (final (from, to) in [
        ('https://objects.githubusercontent.com/', 'http://objects.githubusercontent.com/'),
        ('https://objects.githubusercontent.com/', 'https://downloads.example.com/'),
        ('https://objects.githubusercontent.com/', 'https://objects.githubusercontent.com:8443/'),
      ]) {
        final before = [for (final a in assets) a['browser_download_url']];
        for (final a in assets) {
          a['browser_download_url'] = (a['browser_download_url']! as String).replaceFirst(from, to);
        }
        source.fetched.clear();
        expect(await _problem(() => source.updater().check()), UpdateProblem.unreachable, reason: to);
        expect(source.fetched.where((u) => !u.contains('api.github.com')), isEmpty, reason: 'nothing fetched from $to');
        for (var i = 0; i < assets.length; i++) {
          assets[i]['browser_download_url'] = before[i];
        }
      }
      expect(updateUrlAllowed(Uri.parse('https://user@github.com/x')), isFalse);
      expect(updateUrlAllowed(Uri.parse('https://api.github.com/repos')), isTrue);
    });

    test('a feed of the wrong shape or size is refused, not a crash', () async {
      source.release('1.1.0');
      (source.releases.single as Map)['assets'] = {'manifest.json': 'x'};
      expect(await _problem(() => source.updater().check()), UpdateProblem.badManifest);
      source.releases = <Object?>[];
      final odd = _Releases();
      odd.releases = <Object?>[];
      final notAList = DesktopUpdater(
        current: AppVersion.parse('1.0.0')!,
        os: 'windows',
        arch: 'x64',
        kind: 'exe',
        fetch: (_, _) async => Uint8List.fromList(utf8.encode('{"releases": []}')),
        open: odd.open,
        key: odd.publicKey,
      );
      expect(await _problem(notAList.check), UpdateProblem.badManifest);
      final huge = DesktopUpdater(
        current: AppVersion.parse('1.0.0')!,
        os: 'windows',
        arch: 'x64',
        kind: 'exe',
        fetch: (url, max) async => throw HttpException('more than $max', uri: url),
        open: odd.open,
        key: odd.publicKey,
      );
      expect(await _problem(huge.check), UpdateProblem.unreachable);
      // The limits asked for are small for what is not the package.
      final sizes = <int>[];
      final sized = _Releases()..release('1.1.0');
      await DesktopUpdater(
        current: AppVersion.parse('1.0.0')!,
        os: 'windows',
        arch: 'x64',
        kind: 'exe',
        fetch: (url, max) {
          sizes.add(max);
          return sized.fetch(url, max);
        },
        open: sized.open,
        key: sized.publicKey,
      ).check();
      expect(sizes, [maxReleaseListBytes, maxManifestBytes, maxSignatureBytes]);
      expect(sizes.reduce((a, b) => a > b ? a : b), lessThanOrEqualTo(2 * 1024 * 1024));
    });

    test('the package: never more than its signed size, within its time, and no part of it kept', () async {
      source.release('1.1.0');
      final update = (await source.updater().check())!;

      // More than the manifest says: stops reading, nothing kept.
      var sent = 0;
      source.packageStream = () async* {
        while (true) {
          sent += 1024;
          yield List.filled(1024, 1);
          await Future<void>.delayed(Duration.zero);
        }
      };
      expect(await _problem(() => source.updater().download(update, dir)), UpdateProblem.badDownload);
      expect(sent, lessThan(10 * 1024), reason: 'it stopped at the signed size');
      expect(dir.listSync(), isEmpty);

      // A body that does not end.
      source.packageStream = () => StreamController<List<int>>().stream;
      expect(
        await _problem(() => source.updater(packageDeadline: const Duration(milliseconds: 200)).download(update, dir)),
        UpdateProblem.unreachable,
      );
      expect(dir.listSync(), isEmpty);

      // Shorter than the manifest says.
      source.packageStream = () => Stream.value(utf8.encode('installer'));
      expect(await _problem(() => source.updater().download(update, dir)), UpdateProblem.badDownload);
      expect(dir.listSync(), isEmpty);

      // A file someone put there before is not taken over.
      source.packageStream = null;
      final planted = File('${dir.path}/${update.package.name}')..writeAsStringSync('planted');
      expect(await _problem(() => source.updater().download(update, dir)), UpdateProblem.badDownload);
      expect(planted.readAsStringSync(), 'planted');
      planted.deleteSync();

      // The size alone: a manifest that says one byte more, same contents.
      final sized = _Releases()..release('1.1.0', signedSize: utf8.encode('installer 1.1.0').length + 1);
      final u2 = (await sized.updater().check())!;
      expect(await _problem(() => sized.updater().download(u2, dir)), UpdateProblem.badDownload);
      expect(dir.listSync(), isEmpty);
    });

    test('checked again before it starts: changed or a link is refused', () async {
      source.release('1.1.0');
      final update = (await source.updater().check())!;
      final file = await source.updater().download(update, dir);
      expect(await source.updater().verify(file, update), isTrue);
      file.writeAsStringSync('installer 1.1.X');
      expect(await source.updater().verify(file, update), isFalse);
      file.deleteSync();
      final real = File('${dir.path}/real')..writeAsStringSync('installer 1.1.0');
      Link(file.path).createSync(real.path);
      expect(await source.updater().verify(file, update), isFalse);
    }, skip: Platform.isWindows);
  });

  group('installing', () {
    late _Releases source;
    late Directory dir;
    late FixedDesktopWindow window;
    late _Calls calls;
    late List<String> installed;
    late Future<bool> Function(File, String) installer;
    late int folders;
    late InstallGate gate;
    late DesktopPolicy policy;
    late int cancels;
    late String resultFile;

    setUp(() async {
      gate = InstallGate.none;
      policy = DesktopPolicy.none;
      debugDefaultTargetPlatformOverride = TargetPlatform.windows;
      source = _Releases()..release('1.1.0');
      dir = await Directory.systemTemp.createTemp('neopbx-update');
      window = FixedDesktopWindow();
      calls = _Calls();
      installed = [];
      cancels = 0;
      resultFile = '${dir.path}/update-result';
      folders = 0;
      installer = (file, kind) async {
        installed.add('${file.uri.pathSegments.last} $kind');
        return true;
      };
    });
    tearDown(() async {
      debugDefaultTargetPlatformOverride = null;
      await dir.delete(recursive: true);
    });

    var hangups = _WaitingHangups();
    setUp(() => hangups = _WaitingHangups());

    var clock = Duration.zero;
    var wall = DateTime(2027);
    Future<void> Function(bool Function() busy)? go;
    setUp(() {
      go = null;
      clock = Duration.zero;
      wall = DateTime(2027);
    });

    ProviderContainer start({
      String kind = 'exe',
      bool admin = true,
      bool replaceable = true,
      bool password = false,
      MacPlace place = MacPlace.own,
      String? failure,
      PreferencesStore? preferences,
      String current = '1.0.0',
      PrinterView printer = const PrinterView(),
      List<Override> more = const [],
    }) {
      final c = ProviderContainer(
        overrides: [
          wallClockProvider.overrideWithValue(() => wall),
          faxPrinterProvider.overrideWith(() => _Printer(printer)),
          ...more,
          steadyClockProvider.overrideWithValue(() => clock),
          preferencesProvider.overrideWithValue(preferences ?? MemoryPreferencesStore()),
          secretStoreProvider.overrideWithValue(MemorySecretStore()),
          updaterProvider.overrideWithValue(source.updater(kind: kind, current: current)),
          windowsAdministratorProvider.overrideWithValue(() async => admin),
          linuxCanInstallProvider.overrideWithValue(() async => password),
          linuxFailureProvider.overrideWithValue((_) => failure),
          appImageReplaceableProvider.overrideWithValue(() async => replaceable),
          macPlaceProvider.overrideWithValue(() async => place),
          updateFolderProvider.overrideWithValue(() async => Directory('${dir.path}/${folders++}')..createSync()),
          desktopWindowProvider.overrideWithValue(window),
          callStateSourceProvider.overrideWithValue(calls),
          packageInstallerProvider.overrideWithValue(
            (file, kind, version, {required unasked}) async =>
                InstallStart(quit: await installer(file, kind), cancel: () async => cancels++, go: go),
          ),
          updateResultFileProvider.overrideWithValue(resultFile),
          installGateProvider.overrideWithValue(gate),
          desktopPolicyProvider.overrideWith((ref) async => policy),
          waitingHangupsProvider.overrideWithValue(hangups),
        ],
      );
      addTearDown(c.dispose);
      return c;
    }

    test('never during a call; after it, the package installs and the app quits for it, once', () async {
      final c = start();
      await c.read(updatesProvider.notifier).check();
      expect(c.read(updatesProvider).ready!.update.version, AppVersion.parse('1.1.0'));

      calls.set(CallSamples.active);
      expect(await c.read(updatesProvider.notifier).installNow(), InstallOutcome.notNow);
      expect(
        await c.read(updatesProvider.notifier).installOnQuit(),
        InstallOutcome.notNow,
        reason: 'the tray quits by itself',
      );
      expect(installed, isEmpty);
      expect(window.events, isEmpty);

      calls.set(null);
      expect(
        await c.read(updatesProvider.notifier).installOnQuit(),
        InstallOutcome.started,
        reason: 'the install quits the app',
      );
      expect(installed, ['neopbx-desktop-1.1.0-windows-x64-setup.exe exe']);
      expect(window.events, ['quit']);
    });

    // Windows' helper runs from the folder, and the deb and rpm still wait for the install
    for (final (kind, stays) in [('appimage', false), ('exe', true), ('deb', true)]) {
      test('the download of an update handed over ${stays ? 'stays' : 'goes'} ($kind)', () async {
        source = _Releases()..release('1.1.0', kind: kind);
        debugDefaultTargetPlatformOverride = kind == 'exe' ? TargetPlatform.windows : TargetPlatform.linux;
        final c = start(kind: kind, password: true);
        await c.read(updatesProvider.notifier).check();
        final folder = c.read(updatesProvider).ready!.file.parent;
        expect(await c.read(updatesProvider.notifier).installNow(), InstallOutcome.started);
        expect(folder.existsSync(), stays);
      });
    }

    test('one install at a time', () async {
      final gate = Completer<bool>();
      installer = (file, kind) {
        installed.add(kind);
        return gate.future;
      };
      final c = start();
      await c.read(updatesProvider.notifier).check();
      final first = c.read(updatesProvider.notifier).installNow();
      await Future<void>.delayed(const Duration(milliseconds: 50));
      expect(await c.read(updatesProvider.notifier).installNow(), InstallOutcome.notNow);
      gate.complete(true);
      expect(await first, InstallOutcome.started);
      expect(installed, ['exe']);
      expect(window.events, ['quit']);
    });

    test('an install that does not start says so, puts the fax printer back, and is offered again at the next check (P155a (4))', () async {
      final steps = <String>[];
      gate = InstallGate(
        ask: () async {
          steps.add('ask');
          return true;
        },
        stop: () async => steps.add('stop'),
        resume: () async => steps.add('resume'),
      );
      installer = (file, kind) async => throw const FileSystemException('blocked');
      final c = start();
      await c.read(updatesProvider.notifier).check();
      expect(await c.read(updatesProvider.notifier).installNow(), InstallOutcome.notStarted);
      expect(steps, ['ask', 'resume'], reason: 'the fax printer goes on, it is never stopped');
      expect(window.events, isEmpty, reason: 'the app stays');
      expect(c.read(updatesProvider).failed, AppVersion.parse('1.1.0'));
      expect(File(resultFile).existsSync(), isFalse, reason: 'said in Settings now, not again at the next start');
      // Not tried again at the next Quit before the next check: the tray quits by itself
      expect(await c.read(updatesProvider.notifier).installOnQuit(), InstallOutcome.notNow);
      expect(steps, ['ask', 'resume']);
      // The next check offers it again
      installer = (file, kind) async => true;
      await c.read(updatesProvider.notifier).check();
      expect(c.read(updatesProvider).failed, isNull);
      expect(c.read(updatesProvider).ready!.update.version, AppVersion.parse('1.1.0'));
      expect(await c.read(updatesProvider.notifier).installNow(), InstallOutcome.started);
    });

    test('at Quit, an install that does not start lets Quit quit, ends the fax printer as Quit would, and says why once at the next start', () async {
      final steps = <String>[];
      gate = InstallGate(
        ask: () async {
          steps.add('ask');
          return true;
        },
        stop: () async => steps.add('stop'),
        resume: () async => steps.add('resume'),
      );
      installer = (file, kind) async => throw const UpdateInstallRefused('others_open');
      final c = start();
      await c.read(updatesProvider.notifier).check();
      expect(await c.read(updatesProvider.notifier).installOnQuit(), InstallOutcome.notStarted);
      expect(steps, ['ask', 'stop'], reason: 'asked once; the tray quits without asking again');
      // The next start says it, once
      final next = start();
      expect(next.read(updatesProvider).failed, AppVersion.parse('1.1.0'));
      expect(next.read(updatesProvider).failedReason, 'others_open');
      expect(start().read(updatesProvider).failed, isNull, reason: 'said once');
    });

    test('every install asks what Quit asks, and the fax printer stops only once the install started', () async {
      final steps = <String>[];
      var answer = false;
      gate = InstallGate(
        ask: () async {
          steps.add('ask');
          return answer;
        },
        stop: () async => steps.add('stop'),
        resume: () async => steps.add('resume'),
      );
      installer = (file, kind) async {
        steps.add('install');
        return true;
      };
      final c = start();
      await c.read(updatesProvider.notifier).check();
      // The person goes back at the question about waiting printouts: nothing installs
      expect(await c.read(updatesProvider.notifier).installNow(), InstallOutcome.cancelled);
      expect(steps, ['ask']);
      answer = true;
      expect(await c.read(updatesProvider.notifier).installNow(), InstallOutcome.started);
      expect(steps, ['ask', 'ask', 'install', 'stop']);
      expect(window.events, ['quit']);
    });

    test(
      'a declined prompt or another person with NeoPBX open is said, keeps the update and lets Quit quit (P155a (4))',
      () async {
        final steps = <String>[];
        gate = InstallGate(
          ask: () async => true,
          stop: () async => steps.add('stop'),
          resume: () async => steps.add('resume'),
        );
        var reason = 'cancelled';
        installer = (file, kind) async => throw UpdateInstallRefused(reason);
        final c = start();
        await c.read(updatesProvider.notifier).check();
        expect(await c.read(updatesProvider.notifier).installNow(), InstallOutcome.notStarted);
        expect(c.read(updatesProvider).ready, isNotNull);
        expect(c.read(updatesProvider).failedReason, 'cancelled');
        await c.read(updatesProvider.notifier).check();
        reason = 'others_open';
        expect(await c.read(updatesProvider.notifier).installNow(), InstallOutcome.notStarted);
        expect(c.read(updatesProvider).othersOpen, isTrue);
        expect(steps, ['resume', 'resume']);
        expect(window.events, isEmpty);
        // A package the raised step refused goes, and is said
        await c.read(updatesProvider.notifier).check();
        reason = 'refused';
        final file = c.read(updatesProvider).ready!.file;
        expect(await c.read(updatesProvider.notifier).installNow(), InstallOutcome.notStarted);
        expect(c.read(updatesProvider).failed, AppVersion.parse('1.1.0'));
        expect(c.read(updatesProvider).ready, isNull);
        expect(file.existsSync(), isFalse);
      },
    );

    test('the app comes back the way it was: in the tray when its window was hidden', () async {
      final seen = <(bool, bool)>[];
      for (final visible in [true, false]) {
        final window = FixedDesktopWindow()..shown = visible;
        final c = ProviderContainer(
          overrides: [
            desktopWindowProvider.overrideWithValue(window),
            packageStarterProvider.overrideWithValue((
              file,
              kind,
              version, {
              bool hidden = false,
              bool behind = false,
            }) async {
              seen.add((hidden, behind));
              return const InstallStart(quit: true);
            }),
          ],
        );
        addTearDown(c.dispose);
        await c.read(packageInstallerProvider)(File('x.exe'), 'exe', AppVersion.parse('1.1.0')!, unasked: visible);
      }
      expect(seen, [(false, true), (true, false)], reason: 'behind the others when nobody asked');
    });

    test('a hang-up that has not reached its server holds the install back, so Quit asks about it (#2324)', () async {
      final c = start();
      await c.read(updatesProvider.notifier).check();
      hangups.set(true);
      expect(await c.read(updatesProvider.notifier).installNow(), InstallOutcome.notNow);
      expect(installed, isEmpty);
      hangups.set(false);
      expect(await c.read(updatesProvider.notifier).installNow(), InstallOutcome.started);
    });

    test('a fax being sent holds the install back', () async {
      final c = start();
      await c.read(updatesProvider.notifier).check();
      final upload = Completer<void>();
      final sending = c.read(faxUploadsProvider.notifier).during(() => upload.future);
      expect(await c.read(updatesProvider.notifier).installNow(), InstallOutcome.notNow);
      expect(installed, isEmpty);
      upload.complete();
      await sending;
      expect(await c.read(updatesProvider.notifier).installNow(), InstallOutcome.started);
    });

    test('the policy file switches updates off or fixes the channel', () async {
      source.release('1.2.0-rc.1', prerelease: true);
      policy = const DesktopPolicy(updates: false);
      final off = start();
      await off.read(updatesProvider.notifier).check();
      expect(off.read(updatesProvider).ready, isNull);
      expect(source.fetched, isEmpty, reason: 'nothing is looked up');
      policy = const DesktopPolicy(updateChannel: 'prerelease');
      final pre = start();
      await pre.read(updatesProvider.notifier).check();
      expect(pre.read(updatesProvider).ready!.update.version, AppVersion.parse('1.2.0-rc.1'));
      expect(DesktopPolicy.parse('{"updates": false, "update_channel": "prerelease"}').updates, isFalse);
      expect(DesktopPolicy.parse('{"update_channel": "nightly"}').problems, ['update_channel_invalid']);
    });

    test(
      'an app installed for the whole computer is not updated from an account without administrator rights',
      () async {
        source = _Releases()..release('1.1.0', kind: 'msi');
        final c = start(kind: 'msi', admin: false);
        await c.read(updatesProvider.notifier).check();
        expect(c.read(updatesProvider).byAdministrator, AppVersion.parse('1.1.0'));
        expect(c.read(updatesProvider).ready, isNull);
        expect(source.fetched.where((u) => u.endsWith('.msi')), isEmpty, reason: 'nothing is downloaded');
        expect(await c.read(updatesProvider.notifier).installNow(), InstallOutcome.notNow);
      },
    );

    // P155a (5): deb, rpm and a macOS app that only an administrator may change are installed for the whole computer and have no raised step
    // of the app's: a new version is only said, nothing is downloaded and no installer is offered
    for (final kind in ['deb', 'rpm', 'dmg']) {
      test('a $kind install only says that a version is out', () async {
        source = _Releases()..release('1.1.0', kind: kind);
        final c = start(kind: kind, place: MacPlace.administrator);
        await c.read(updatesProvider.notifier).check();
        expect(c.read(updatesProvider).byAdministrator, AppVersion.parse('1.1.0'));
        expect(c.read(updatesProvider).ready, isNull);
        expect(source.fetched.where((u) => !u.contains('api.github.com') && !u.contains('manifest')), isEmpty);
        expect(await c.read(updatesProvider.notifier).installNow(), InstallOutcome.notNow);
        expect(installed, isEmpty);
      });
    }

    test('a macOS app installs its update where the account may change it, never during a call', () async {
      source = _Releases()..release('1.1.0', kind: 'dmg');
      final c = start(kind: 'dmg');
      await c.read(updatesProvider.notifier).check();
      expect(c.read(updatesProvider).ready!.update.version, AppVersion.parse('1.1.0'));
      calls.set(CallSamples.active);
      expect(await c.read(updatesProvider.notifier).installNow(), InstallOutcome.notNow);
      expect(installed, isEmpty);
      calls.set(null);
      expect(await c.read(updatesProvider.notifier).installNow(), InstallOutcome.started);
      expect(installed, hasLength(1));
    });

    test('a macOS app that still runs from its disk image is offered none', () async {
      source = _Releases()..release('1.1.0', kind: 'dmg');
      final c = start(kind: 'dmg', place: MacPlace.elsewhere);
      await c.read(updatesProvider.notifier).check();
      expect(c.read(updatesProvider).cannotReplace, isTrue);
      expect(source.fetched, isEmpty);
    });

    test(
      'where a macOS app runs from: its folder is asked, a disk image and a moved download are no install',
      () async {
        final dir = Directory.systemTemp.createTempSync('mac-place');
        addTearDown(() => dir.deleteSync(recursive: true));
        expect(macApp(executable: '${dir.path}/NeoPBX.app/Contents/MacOS/NeoPBX'), '${dir.path}/NeoPBX.app');
        expect(macApp(executable: '${dir.path}/NeoPBX'), isNull);
        Future<MacPlace> at(String folder) => macPlace(executable: '$folder/NeoPBX.app/Contents/MacOS/NeoPBX');
        expect(await at(dir.path), MacPlace.own);
        expect(dir.listSync(), isEmpty);
        expect(await at('/no/Applications'), MacPlace.administrator);
        expect(await at('/Volumes/NeoPBX'), MacPlace.elsewhere);
        expect(await at('/private/var/folders/x/AppTranslocation/1/d'), MacPlace.elsewhere);
      },
    );

    test('an AppImage the account cannot replace is not offered', () async {
      final c = start(kind: 'appimage', replaceable: false);
      await c.read(updatesProvider.notifier).check();
      expect(c.read(updatesProvider).cannotReplace, isTrue);
      expect(c.read(updatesProvider).ready, isNull);
      expect(source.fetched, isEmpty);
    });

    test('a call that starts while the package is handed over cancels the update for now, however long it lasts (P155a (3))', () async {
      final steps = <String>[];
      gate = InstallGate(
        ask: () async {
          steps.add('ask');
          return true;
        },
        stop: () async => steps.add('stop'),
        resume: () async => steps.add('resume'),
      );
      installer = (file, kind) async {
        calls.set(CallSamples.incoming);
        return true;
      };
      final c = start();
      await c.read(updatesProvider.notifier).check();
      expect(await c.read(updatesProvider.notifier).installNow(), InstallOutcome.notNow);
      expect(cancels, 1, reason: 'the helper is told to give up');
      expect(steps, ['ask', 'resume'], reason: 'the fax printer goes on during the call');
      // A long call: nothing quits, ever, for this hand-over
      calls.set(CallSamples.active);
      await Future<void>.delayed(const Duration(milliseconds: 50));
      calls.set(null);
      await Future<void>.delayed(const Duration(milliseconds: 50));
      expect(window.events, isEmpty);
      expect(c.read(updatesProvider).ready, isNotNull, reason: 'offered again');
      // The next time, without a call, it installs
      installer = (file, kind) async => true;
      expect(await c.read(updatesProvider.notifier).installNow(), InstallOutcome.started);
      expect(window.events, ['quit']);
    });

    test('a call that starts while the fax printer ends for the install cancels it too', () async {
      final steps = <String>[];
      gate = InstallGate(
        ask: () async => true,
        stop: () async {
          steps.add('stop');
          calls.set(CallSamples.incoming);
        },
        resume: () async => steps.add('resume'),
      );
      final c = start();
      await c.read(updatesProvider.notifier).check();
      expect(await c.read(updatesProvider.notifier).installNow(), InstallOutcome.notNow);
      expect(cancels, 1);
      expect(steps, ['stop', 'resume']);
      expect(window.events, isEmpty);
    });

    // Each call check of installNow on its own: before the package is checked again, while it is, after
    // the printouts question (the review's mutants 21 to 23)
    test('a call that starts while the package is checked again holds the install back, unasked', () async {
      var asked = 0;
      gate = InstallGate(
        ask: () async {
          asked++;
          return true;
        },
        stop: () async {},
        resume: () async {},
      );
      final c = start();
      await c.read(updatesProvider.notifier).check();
      final install = c.read(updatesProvider.notifier).installNow();
      calls.set(CallSamples.incoming);
      expect(await install, InstallOutcome.notNow);
      expect(installed, isEmpty);
      expect(asked, 0, reason: 'no printouts question during a call');
    });

    test('a call that starts during the printouts question holds the install back', () async {
      final steps = <String>[];
      gate = InstallGate(
        ask: () async {
          calls.set(CallSamples.incoming);
          return true;
        },
        stop: () async => steps.add('stop'),
        resume: () async => steps.add('resume'),
      );
      final c = start();
      await c.read(updatesProvider.notifier).check();
      expect(await c.read(updatesProvider.notifier).installNow(), InstallOutcome.notNow);
      expect(installed, isEmpty);
      expect(steps, ['resume']);
    });

    test('a package changed after its download is not started, and goes', () async {
      final c = start();
      await c.read(updatesProvider.notifier).check();
      final file = c.read(updatesProvider).ready!.file;
      file.writeAsStringSync('installer 1.1.X');
      expect(await c.read(updatesProvider.notifier).installNow(), InstallOutcome.refused);
      expect(installed, isEmpty);
      expect(file.existsSync(), isFalse);
      expect(c.read(updatesProvider).problem, UpdateProblem.badDownload);
    });

    test('a refused release is said and logged as a bad signature, not installed (P155a (6))', () async {
      final log = _Recorded();
      appLog = log;
      addTearDown(() => appLog = null);
      source.files[source.files.keys.firstWhere((k) => k.endsWith('.sig'))] = Uint8List(64);
      final c = start();
      await c.read(updatesProvider.notifier).check();
      expect(c.read(updatesProvider).problem, UpdateProblem.badSignature);
      expect(
        log.records.where((r) => r['event'] == 'update' && r['step'] == 'check_failed').single['problem'],
        'badSignature',
      );
      expect(c.read(updatesProvider).ready, isNull);
      expect(await c.read(updatesProvider.notifier).installNow(), InstallOutcome.notNow);
    });

    test('a waiting release is looked at again: withdrawn, its files go; replaced, the new one waits', () async {
      final c = start();
      final updates = c.read(updatesProvider.notifier);
      await updates.check();
      final first = c.read(updatesProvider).ready!.file;

      // The same release still there: kept as it is.
      await updates.check();
      expect(c.read(updatesProvider).ready!.file.path, first.path);

      // A newer one: it waits, the older one's files go.
      source.release('1.2.0');
      await updates.check();
      final second = c.read(updatesProvider).ready!;
      expect(second.update.version, AppVersion.parse('1.2.0'));
      expect(first.parent.existsSync(), isFalse);

      // Withdrawn: nothing waits, nothing kept.
      source.releases.clear();
      await updates.check();
      expect(c.read(updatesProvider).ready, isNull);
      expect(second.file.parent.existsSync(), isFalse);
    });

    test('an update that made way for a newer one is not offered when that one breaks off', () async {
      final c = start();
      final updates = c.read(updatesProvider.notifier);
      await updates.check();
      final first = c.read(updatesProvider).ready!.file;
      source.release('1.2.0');
      source.packageStream = () => Stream.error(const SocketException('no network'));
      await updates.check();
      expect(c.read(updatesProvider).problem, UpdateProblem.unreachable);
      expect(first.existsSync(), isFalse);
      expect(c.read(updatesProvider).ready, isNull);
    });

    test('a call that begins at the last word takes the update back', () async {
      final c = start();
      await c.read(updatesProvider.notifier).check();
      go = (busy) async {
        calls.set(CallSamples.active);
        if (busy()) throw const UpdateTakenBack();
      };
      expect(await c.read(updatesProvider.notifier).installNow(), InstallOutcome.notNow);
      expect((cancels, window.events.length), (1, 0));
      expect(c.read(updatesProvider).failed, isNull);
      expect(c.read(updatesProvider).ready, isNotNull);
    });

    test('a call that begins once the new version is in place goes on, and the app ends after it', () async {
      final steps = <String>[];
      gate = InstallGate(
        ask: () async => true,
        stop: () async => steps.add('stop'),
        resume: () async => steps.add('resume'),
      );
      final c = start();
      await c.read(updatesProvider.notifier).check();
      final went = Completer<void>();
      go = (_) async {
        calls.set(CallSamples.active);
        went.complete();
      };
      final done = c.read(updatesProvider.notifier).installNow();
      await went.future;
      await Future<void>.delayed(Updates.overEvery * 2);
      expect(window.events, isEmpty);
      expect(cancels, 0);
      expect(steps, ['stop', 'resume'], reason: 'the fax printer runs meanwhile');
      calls.set(null);
      expect(await done, InstallOutcome.started);
      expect(window.events, ['quit']);
      expect(steps.last, 'stop');
    });

    test(
      'the new version is in place: nothing else installs, Restart now only ends the app, and Quit just quits',
      () async {
        var answer = false;
        final steps = <String>[];
        gate = InstallGate(
          ask: () async {
            steps.add('ask');
            return steps.length == 1 || answer;
          },
          stop: () async {},
          resume: () async {},
        );
        final c = start();
        final updates = c.read(updatesProvider.notifier);
        await updates.check();
        final went = Completer<void>();
        go = (_) async {
          calls.set(CallSamples.active);
          went.complete();
        };
        final first = updates.installNow();
        await went.future;
        await pumpEventQueue();
        expect(await updates.installNow(), InstallOutcome.notNow, reason: 'the call goes on');
        calls.set(null);
        // Back at the question about waiting printouts
        expect(await first, InstallOutcome.started);
        expect(window.events, isEmpty);
        expect(c.read(updatesProvider).inPlace, AppVersion.parse('1.1.0'));

        source.fetched.clear();
        source.release('1.2.0');
        await updates.check();
        clock = QuietMoment.idle * 2;
        await updates.installWhenQuiet();
        expect(await updates.installOnQuit(), InstallOutcome.notNow, reason: 'Quit quits by itself');
        expect(source.fetched, isEmpty);
        expect(installed, hasLength(1), reason: 'no second hand-over');
        expect((c.read(updatesProvider).ready, c.read(updatesProvider).failed), (null, null));
        expect(window.events, isEmpty);

        expect(await updates.installNow(), InstallOutcome.cancelled);
        answer = true;
        expect(await updates.installNow(), InstallOutcome.started);
        expect(window.events, ['quit']);
        expect(installed, hasLength(1));
      },
    );

    // The call begins and ends, or only begins, while the new version takes its place
    for (final over in [false, true]) {
      test('an emergency call then is never ended by it, nor the hour after (over already: $over)', () async {
        final c = start();
        await c.read(updatesProvider.notifier).check();
        final went = Completer<void>();
        go = (_) async {
          calls.set(CallSamples.active);
          c.read(lastEmergencyCallProvider.notifier).up();
          if (over) calls.set(null);
          went.complete();
        };
        final done = c.read(updatesProvider.notifier).installNow();
        await went.future;
        calls.set(null);
        clock = const Duration(minutes: 59);
        await Future<void>.delayed(Updates.overEvery * 2);
        expect(window.events, isEmpty, reason: 'they may call back');
        clock = const Duration(minutes: 61);
        expect(await done, InstallOutcome.started);
        expect(window.events, ['quit']);
      });
    }

    test('an emergency call that began and ended while the package was handed over takes the update back', () async {
      final c = start();
      await c.read(updatesProvider.notifier).check();
      installer = (file, kind) async {
        clock = const Duration(minutes: 1);
        c.read(lastEmergencyCallProvider.notifier).up();
        return true;
      };
      var went = false;
      go = (_) async => went = true;
      expect(await c.read(updatesProvider.notifier).installNow(), InstallOutcome.notNow);
      expect((went, cancels, window.events.length), (false, 1, 0));
      // Asked for again, it goes in: the person knows of the call
      installer = (file, kind) async => true;
      expect(await c.read(updatesProvider.notifier).installNow(), InstallOutcome.started);
    });

    // #3229: with an administrator's password, so only when the person asks
    for (final kind in ['deb', 'rpm']) {
      test('$kind: "Install version …" installs it, never Quit and never by itself', () async {
        source = _Releases()..release('1.1.0', kind: kind);
        final c = start(kind: kind, password: true);
        final updates = c.read(updatesProvider.notifier);
        await updates.check();
        clock = QuietMoment.idle * 2;
        await updates.installWhenQuiet();
        expect(await updates.installOnQuit(), InstallOutcome.notNow);
        expect(installed, isEmpty);
        final steps = <String>[];
        go = (_) async => steps.add('go, ${window.events.length} quits');
        expect(await updates.installNow(), InstallOutcome.started);
        expect(installed, hasLength(1));
        expect(steps, ['go, 0 quits'], reason: 'the last word before the app ends');
        expect(window.events, ['quit']);
      });
    }

    test('a step that does not take the "go" leaves the app and its fax printer as they were', () async {
      final steps = <String>[];
      gate = InstallGate(
        ask: () async => true,
        stop: () async => steps.add('stop'),
        resume: () async => steps.add('resume'),
      );
      source = _Releases()..release('1.1.0', kind: 'deb');
      final c = start(kind: 'deb', password: true);
      await c.read(updatesProvider.notifier).check();
      go = (_) async => throw const UpdateInstallRefused('locked');
      expect(await c.read(updatesProvider.notifier).installNow(), InstallOutcome.notStarted);
      expect(window.events, isEmpty);
      expect(steps.last, 'resume');
      expect(c.read(updatesProvider).failedReason, 'locked');
    });

    test('back as the new version whose install was cut off, it says once that an administrator has to help', () async {
      final prefs = MemoryPreferencesStore();
      for (final (reason, said) in [('interrupted', 'interrupted'), ('interrupted', null), ('failed', null)]) {
        if (said != null || reason == 'failed') {
          await prefs.setString(UpdateTry.key, UpdateTry(AppVersion.parse('1.1.0')!, DateTime.now()).text);
        }
        final c = start(kind: 'deb', password: true, preferences: prefs, failure: reason, current: '1.1.0')
          ..read(updatesProvider);
        await pumpEventQueue();
        expect(c.read(updatesProvider).failedReason, said);
      }
    });

    test('a call that begins after the "go" goes on; root waits for the app, and nothing else is offered', () async {
      source = _Releases()..release('1.1.0', kind: 'deb');
      final c = start(kind: 'deb', password: true);
      await c.read(updatesProvider.notifier).check();
      final went = Completer<void>();
      go = (_) async {
        calls.set(CallSamples.active);
        went.complete();
      };
      final done = c.read(updatesProvider.notifier).installNow();
      await went.future;
      await pumpEventQueue();
      expect(window.events, isEmpty);
      expect(c.read(updatesProvider).inPlace, AppVersion.parse('1.1.0'));
      calls.set(null);
      expect(await done, InstallOutcome.started);
      expect(window.events, ['quit']);
    });

    test('a call that starts before the "go" takes the package back', () async {
      gate = InstallGate(ask: () async => true, stop: () async => calls.set(CallSamples.active), resume: () async {});
      source = _Releases()..release('1.1.0', kind: 'deb');
      final c = start(kind: 'deb', password: true);
      await c.read(updatesProvider.notifier).check();
      var went = false;
      go = (_) async => went = true;
      expect(await c.read(updatesProvider.notifier).installNow(), InstallOutcome.notNow);
      expect((went, cancels, window.events.length), (false, 1, 0));
    });

    test('back as the version before, it says root\'s reason once', () async {
      final prefs = MemoryPreferencesStore();
      await prefs.setString(UpdateTry.key, UpdateTry(AppVersion.parse('1.1.0')!, DateTime.now()).text);
      final c = start(kind: 'deb', password: true, preferences: prefs, failure: 'no_space')..read(updatesProvider);
      await pumpEventQueue();
      expect(c.read(updatesProvider).failedReason, 'no_space');
      final next = start(kind: 'deb', password: true, preferences: prefs, failure: 'no_space')..read(updatesProvider);
      await pumpEventQueue();
      expect(next.read(updatesProvider).failed, isNull);
    });

    group('by itself at a quiet moment (#3228)', () {
      const quiet = QuietMoment.idle;

      Future<(ProviderContainer, Updates)> ready({
        String kind = 'exe',
        PreferencesStore? preferences,
        String current = '1.0.0',
        PrinterView printer = const PrinterView(),
        List<Override> more = const [],
      }) async {
        if (kind != 'exe') source = _Releases()..release('1.1.0', kind: kind);
        final c = start(kind: kind, preferences: preferences, current: current, printer: printer, more: more)
          // As the app does from its start on
          ..listen(updatesProvider, (_, _) {});
        final updates = c.read(updatesProvider.notifier);
        await updates.check();
        expect(c.read(updatesProvider).ready, isNotNull);
        return (c, updates);
      }

      for (final kind in ['exe', 'appimage']) {
        test('$kind: not before ten minutes without use, then the app quits for it', () async {
          final (_, updates) = await ready(kind: kind);
          clock = quiet - const Duration(seconds: 1);
          await updates.installWhenQuiet();
          expect(installed, isEmpty);
          clock = quiet;
          await updates.installWhenQuiet();
          expect(installed, hasLength(1));
          expect(window.events, ['quit']);
        });
      }

      test('msi: never by itself, it needs an administrator', () async {
        final (_, updates) = await ready(kind: 'msi');
        clock = quiet * 2;
        await updates.installWhenQuiet();
        expect(installed, isEmpty);
      });

      final busy = <String, void Function(ProviderContainer)>{
        'call': (c) => calls.set(CallSamples.active),
        'call ': (c) => c.read(systemsInCallProvider.notifier).set({'another'}),
        'call  ': (c) => hangups.set(true),
        'emergency_call': (c) => c.read(lastEmergencyCallProvider.notifier).up(),
        'fax': (c) => unawaited(c.read(faxUploadsProvider.notifier).during(() => Completer<void>().future)),
        'draft': (c) => c.read(openFaxDraftsProvider).add(Object()),
      };
      for (final MapEntry(key: why, value: begin) in busy.entries) {
        test('stays while this goes on: $why', () async {
          final (c, updates) = await ready();
          begin(c);
          await pumpEventQueue();
          clock = quiet * 2;
          expect(c.read(quietMomentProvider).noise, why.trim());
          await updates.installWhenQuiet();
          expect(installed, isEmpty);
        });
      }

      for (final (name, printer) in [
        ('waits', const PrinterView(bufferedCount: 1)),
        ('may wait', const PrinterView(unlisted: true)),
        ('is being made into a fax', const PrinterView(held: 'p1')),
        ('comes in', const PrinterView(outstanding: 1)),
      ]) {
        test('stays while a printout $name', () async {
          final (c, updates) = await ready(printer: printer);
          clock = quiet * 2;
          expect(c.read(quietMomentProvider).noise, 'printout');
          await updates.installWhenQuiet();
          expect(installed, isEmpty);
        });
      }

      test('stays while a voicemail or a recording plays, and ten minutes after; a greeting too', () async {
        final player = FakeVoicemailAudioPlayer(FakeVoicemailAudioPlatform());
        final recorder = FakeVoicemailGreetingRecorder();
        final (c, updates) = await ready(
          more: [
            voicemailPlayerProvider.overrideWithValue(player),
            voicemailRecorderProvider.overrideWithValue(recorder),
          ],
        );
        c
          ..read(voicemailPlayerProvider)
          ..read(voicemailRecorderProvider);
        await player.loadBytes('msg:1', Uint8List(8), fallbackDuration: const Duration(minutes: 30));
        await player.play();
        clock = quiet * 2;
        expect(c.read(quietMomentProvider).noise, 'sound');
        await updates.installWhenQuiet();
        await player.stop();
        clock = quiet * 2 + const Duration(minutes: 5);
        await updates.installWhenQuiet();
        expect(installed, isEmpty, reason: 'it played five minutes ago');
        clock = quiet * 4;
        await recorder.start();
        expect(c.read(quietMomentProvider).noise, 'sound');
        await updates.installWhenQuiet();
        expect(installed, isEmpty);
        await recorder.stop();
        clock = quiet * 5;
        await updates.installWhenQuiet();
        expect(installed, hasLength(1));
      });

      test('stays while a file in a chat uploads or waits to be sent', () async {
        final (c, updates) = await ready();
        var waits = true;
        c.read(openChatFilesProvider).add(() => waits);
        clock = quiet * 2;
        expect(c.read(quietMomentProvider).noise, 'chat_file');
        await updates.installWhenQuiet();
        expect(installed, isEmpty);
        waits = false;
        await updates.installWhenQuiet();
        expect(installed, hasLength(1));
      });

      test('a wake from sleep counts as use', () async {
        final (_, updates) = await ready();
        clock = quiet - const Duration(minutes: 1);
        await updates.installWhenQuiet();
        // The next look comes after the night
        clock = quiet;
        wall = wall.add(const Duration(hours: 9));
        await updates.installWhenQuiet();
        expect(installed, isEmpty);
        for (var i = 0; i < quiet.inMinutes; i++) {
          clock += const Duration(minutes: 1);
          wall = wall.add(const Duration(minutes: 1));
          await updates.installWhenQuiet();
        }
        expect(installed, hasLength(1));
      });

      test('the hour after an emergency call does not follow a clock that is set', () async {
        final prefs = MemoryPreferencesStore();
        final (c, updates) = await ready(preferences: prefs);
        c.read(lastEmergencyCallProvider.notifier).up();
        await pumpEventQueue();
        clock = const Duration(minutes: 59);
        expect(c.read(quietMomentProvider).noise, 'emergency_call');
        clock = const Duration(minutes: 60);
        expect(c.read(quietMomentProvider).noise, isNull);
        await updates.installWhenQuiet();
        expect(installed, hasLength(1));
        // Over a restart the computer's clock is all there is
        final next = start(preferences: prefs)..read(lastEmergencyCallProvider);
        await pumpEventQueue();
        clock = quiet;
        next.read(quietMomentProvider);
        clock = quiet * 3;
        expect(next.read(quietMomentProvider).noise, 'emergency_call');
      });

      test('a release withdrawn meanwhile does not go in by itself, nor one of a channel the policy left', () async {
        final (c, updates) = await ready();
        clock = quiet;
        source.releases.clear();
        await updates.installWhenQuiet();
        expect(installed, isEmpty);
        expect(c.read(updatesProvider).ready, isNull);

        source = _Releases()..release('1.2.0-rc.1', prerelease: true);
        policy = DesktopPolicy.parse('{"update_channel": "prerelease"}');
        final (managed, next) = await ready();
        policy = DesktopPolicy.parse('{"update_channel": "stable"}');
        managed.invalidate(desktopPolicyProvider);
        clock = quiet * 3;
        await next.installWhenQuiet();
        expect(installed, isEmpty);
        expect(managed.read(updatesProvider).ready, isNull);
      });

      test(
        'while GitHub does not answer nothing goes in, it is asked once an hour, and Restart now still works',
        () async {
          final (c, updates) = await ready();
          clock = quiet;
          final releases = [...source.releases];
          source.offline = true;
          source.fetched.clear();
          for (var i = 0; i < 5; i++) {
            await updates.installWhenQuiet();
          }
          expect(installed, isEmpty);
          expect(source.fetched, hasLength(1));
          expect(c.read(updatesProvider).ready, isNotNull);
          expect(releases, isNotEmpty);
          expect(await updates.installNow(), InstallOutcome.started);
        },
      );

      test('a fax printer that cannot pause does not have GitHub asked every minute', () async {
        gate = InstallGate(ask: () async => false, stop: () async {}, resume: () async {});
        final (_, updates) = await ready(
          more: [quietInstallGateProvider.overrideWith((ref) => ref.watch(installGateProvider))],
        );
        clock = quiet;
        source.fetched.clear();
        for (var i = 0; i < 5; i++) {
          await updates.installWhenQuiet();
        }
        expect(installed, isEmpty);
        expect(source.fetched.where((u) => u.contains('api.github.com')), hasLength(1));
      });

      test('no version twice, however long ago it was tried', () async {
        final prefs = MemoryPreferencesStore();
        await prefs.setString(
          UpdateTry.key,
          UpdateTry(AppVersion.parse('1.1.0')!, DateTime.now().subtract(const Duration(days: 40)), told: true).text,
        );
        final (_, updates) = await ready(preferences: prefs);
        clock = quiet * 2;
        await updates.installWhenQuiet();
        expect(installed, isEmpty);
      });

      test('at most one a day also after one that worked, and one the person asked for does not count', () async {
        final prefs = MemoryPreferencesStore();
        final (_, first) = await ready(preferences: prefs);
        clock = quiet;
        await first.installWhenQuiet();
        expect(installed, hasLength(1));
        source.release('1.2.0');
        final (_, next) = await ready(preferences: prefs, current: '1.1.0');
        await pumpEventQueue();
        clock = quiet * 3;
        await next.installWhenQuiet();
        expect(installed, hasLength(1), reason: 'the last one was today');
        await prefs.setString(
          Updates.unaskedKey,
          DateTime.now().subtract(Updates.quietBetween).toUtc().toIso8601String(),
        );
        await next.installWhenQuiet();
        expect(installed, hasLength(2));

        final asked = MemoryPreferencesStore();
        final (_, byHand) = await ready(preferences: asked, current: '1.1.0');
        await byHand.installNow();
        expect(await asked.getString(Updates.unaskedKey), isNull);
      });

      test('the ten minutes start again after a call and with every use', () async {
        final (c, updates) = await ready();
        calls.set(CallSamples.active);
        await pumpEventQueue();
        clock = quiet * 2;
        calls.set(null);
        await pumpEventQueue();
        await updates.installWhenQuiet();
        expect(installed, isEmpty);
        clock = quiet * 3 - const Duration(seconds: 1);
        c.read(quietMomentProvider).used();
        clock = quiet * 3 + const Duration(minutes: 5);
        await updates.installWhenQuiet();
        expect(installed, isEmpty);
        clock = quiet * 4;
        await updates.installWhenQuiet();
        expect(installed, hasLength(1));
      });

      test('a key pressed while the package is handed over cancels it, and that was no try', () async {
        final prefs = MemoryPreferencesStore();
        final (c, updates) = await ready(preferences: prefs);
        clock = quiet;
        installer = (file, kind) async {
          installed.add(kind);
          if (installed.length == 1) c.read(quietMomentProvider).used();
          return true;
        };
        await updates.installWhenQuiet();
        expect((installed.length, cancels, window.events.length), (1, 1, 0));
        expect(await prefs.getString(UpdateTry.key), isNull);
        clock = quiet * 2;
        await updates.installWhenQuiet();
        expect((installed.length, cancels, window.events.length), (2, 1, 1));
      });

      test('switched off in Settings, or by the policy file: only at Quit', () async {
        final (c, updates) = await ready();
        clock = quiet;
        await c.read(desktopSettingsProvider.future);
        await c.read(desktopSettingsProvider.notifier).setUpdatesInstall(false);
        await updates.installWhenQuiet();
        expect(installed, isEmpty);

        policy = DesktopPolicy.parse('{"update_install": "on_quit"}');
        final (_, managed) = await ready();
        clock = quiet * 2;
        await managed.installWhenQuiet();
        expect(installed, isEmpty);
        expect(await managed.installOnQuit(), InstallOutcome.started);
      });

      test(
        'one that changed nothing is said once and never tried again by itself; the next version waits a day',
        () async {
          final prefs = MemoryPreferencesStore();
          final (_, first) = await ready(preferences: prefs);
          clock = quiet;
          await first.installWhenQuiet();
          expect(installed, hasLength(1));

          // The app comes back as the version before
          final back = start(preferences: prefs)..read(updatesProvider);
          await pumpEventQueue();
          expect(back.read(updatesProvider).failed, AppVersion.parse('1.1.0'));
          final updates = back.read(updatesProvider.notifier);
          await updates.check();
          clock = quiet * 3;
          await updates.installWhenQuiet();
          expect(installed, hasLength(1), reason: 'no loop');

          final later = start(preferences: prefs)..read(updatesProvider);
          await pumpEventQueue();
          expect(later.read(updatesProvider).failed, isNull, reason: 'said once');

          source.release('1.2.0');
          final (_, next) = await ready(preferences: prefs);
          clock = quiet * 5;
          await next.installWhenQuiet();
          expect(installed, hasLength(1), reason: 'the last one was today');
          await prefs.setString(
            Updates.unaskedKey,
            DateTime.now().subtract(Updates.quietBetween).toUtc().toIso8601String(),
          );
          await next.installWhenQuiet();
          expect(installed, hasLength(2));
        },
      );

      test('one that went through leaves nothing to say', () async {
        final prefs = MemoryPreferencesStore();
        final (_, updates) = await ready(preferences: prefs);
        clock = quiet;
        await updates.installWhenQuiet();
        final after = start(preferences: prefs, current: '1.1.0')..read(updatesProvider);
        await pumpEventQueue();
        expect(after.read(updatesProvider).failed, isNull);
        expect(await prefs.getString(UpdateTry.key), isNull);
      });
    });
  });

  testWidgets('the next look is set whatever this one met', (tester) async {
    final source = _Releases()..release('1.1.0');
    final calls = _Calls();
    final window = FixedDesktopWindow();
    int looks() => source.fetched.where((u) => u.contains('api.github.com')).length;
    final c = ProviderContainer(
      overrides: [
        preferencesProvider.overrideWithValue(MemoryPreferencesStore()),
        updaterProvider.overrideWithValue(source.updater()),
        // Something unexpected after the check: no folder for the download.
        updateFolderProvider.overrideWithValue(() async => throw StateError('no temp folder')),
        callStateSourceProvider.overrideWithValue(calls),
        desktopWindowProvider.overrideWithValue(window),
        // Half the spread each time: the looks come that much later (P155a (8))
        updateSpreadProvider.overrideWithValue((most) => most ~/ 2),
      ],
    );
    addTearDown(c.dispose);
    c.read(updatesProvider);
    await tester.pump(Updates.firstCheck);
    expect(looks(), 0, reason: 'spread');
    await tester.pump(Updates.firstSpread ~/ 2);
    expect(looks(), 1);
    expect(c.read(updatesProvider).problem, UpdateProblem.badDownload);
    await tester.pump(Updates.between);
    expect(looks(), 1, reason: 'spread');
    await tester.pump(Updates.betweenSpread ~/ 2);
    expect(looks(), 2);
    await tester.pump(Updates.between + Updates.betweenSpread ~/ 2);
    expect(looks(), 3);
  });

  // #2503: the Windows installer's helper runs from the download's folder while it starts the new app, so
  // the next start takes out what earlier updates left; a folder an update may still use stays.
  test('a start takes out the folders earlier downloads left, and none an update may still use', () async {
    final temp = await Directory.systemTemp.createTemp('stale-updates');
    addTearDown(() => temp.delete(recursive: true));
    final now = DateTime.now();
    Future<Directory> folder(String name, Duration age) async {
      final d = await Directory('${temp.path}/$name').create();
      final f = File('${d.path}/neopbx-desktop-1.1.0-windows-x64.exe');
      await f.writeAsString('package');
      await f.setLastModified(now.subtract(age));
      return d;
    }

    final old = await folder('neopbx-update-a1', const Duration(hours: 3));
    final fresh = await folder('neopbx-update-b2', const Duration(minutes: 5));
    final other = await folder('other-update-c3', const Duration(hours: 3));
    final file = File('${temp.path}/neopbx-update-d4')..writeAsStringSync('not a folder');

    expect(await removeStaleUpdateFolders(temp, now: now), 1);
    expect(old.existsSync(), isFalse);
    expect(fresh.existsSync(), isTrue, reason: 'an update may still use it');
    expect(other.existsSync(), isTrue);
    expect(file.existsSync(), isTrue);
  });

  test('the package kind: the installer\'s marker next to the program; an AppImage from its own image only', () async {
    // Resolved as the program's own path is (macOS keeps temp behind a link)
    final made = await Directory.systemTemp.createTemp('neopbx-appimage-kind');
    addTearDown(() => made.delete(recursive: true));
    final root = Directory(made.resolveSymbolicLinksSync());
    // NeoPBX's AppImage, mounted where its runtime put it, with its marker beside the program
    final mount = Directory('${root.path}/.mount_NeoPBX/usr')..createSync(recursive: true);
    File('${mount.path}/package-kind').writeAsStringSync('appimage\n');
    final own = {'APPIMAGE': '/home/clara/NeoPBX.AppImage', 'APPDIR': mount.parent.path};
    expect(installKind(executable: '${mount.path}/neopbx', environment: own), 'appimage');
    expect(ownAppImage(executable: '${mount.path}/neopbx', environment: own), '/home/clara/NeoPBX.AppImage');
    expect(
      installKind(executable: '${mount.path}/neopbx', environment: const {'APPIMAGE': '/home/clara/NeoPBX.AppImage'}),
      isNull,
      reason: 'without the mount it runs from, APPIMAGE names no file known to be this app',
    );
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
  }, skip: Platform.isWindows ? 'AppImages are Linux only' : false);

  test('a deb install started from inside another AppImage keeps its kind and leaves that AppImage alone', () async {
    final made = await Directory.systemTemp.createTemp('neopbx-foreign-appimage');
    addTearDown(() => made.delete(recursive: true));
    final root = Directory(made.resolveSymbolicLinksSync());
    // The editor's AppImage, whose terminal started NeoPBX: its runtime's values are inherited
    final apps = Directory('${root.path}/Applications')..createSync();
    final editor = File('${apps.path}/Editor.AppImage')..writeAsStringSync('the editor');
    final editorMount = Directory('${root.path}/.mount_Editor')..createSync();
    final inherited = {'APPIMAGE': editor.path, 'APPDIR': editorMount.path};
    final opt = Directory('${root.path}/opt/neopbx')..createSync(recursive: true);
    File('${opt.path}/package-kind').writeAsStringSync('deb\n');
    final exe = '${opt.path}/neopbx';
    expect(installKind(executable: exe, environment: inherited), 'deb');
    expect(ownAppImage(executable: exe, environment: inherited), isNull);
    expect(await appImageReplaceable(executable: exe, environment: inherited), isFalse);
    expect(apps.listSync().map((e) => e.path), [editor.path], reason: 'not even a probe in its folder');
    expect(editor.readAsStringSync(), 'the editor');
  }, skip: Platform.isWindows ? 'AppImages are Linux only' : false);

  group('the AppImage', skip: Platform.isWindows ? 'AppImages are Linux only' : false, () {
    late Directory dir;
    late File target;
    late File package;
    setUp(() async {
      dir = await Directory.systemTemp.createTemp('neopbx-appimage-replace');
      target = File('${dir.path}/NeoPBX.AppImage')..writeAsStringSync('old build');
      package = File('${dir.path}/new.AppImage')..writeAsStringSync('new build');
    });
    tearDown(() => dir.delete(recursive: true));
    Set<String> names() => {for (final e in dir.listSync()) e.uri.pathSegments.lastWhere((p) => p.isNotEmpty)};
    ({String path, FileStat stat}) running() => (path: target.path, stat: target.statSync());
    Future<InstallStart> handOver([({String path, FileStat stat})? image]) =>
        installPackage(package, 'appimage', AppVersion.parse('1.1.0')!, running: image ?? running());

    test('a hand-over that is cancelled changed nothing, and the next one keeps the version that runs', () async {
      final first = await handOver();
      expect(target.readAsStringSync(), 'old build', reason: 'nothing before the last word');
      expect(File(appImageBefore(target.path)).existsSync(), isFalse);
      await first.cancel!();
      expect(names(), {'NeoPBX.AppImage', 'new.AppImage'});
      expect(target.readAsStringSync(), 'old build');

      final second = await AppImageReplacement.prepare(package, target.path, running: running().stat);
      expect(await second.commit(), appImageBefore(target.path));
      expect(target.readAsStringSync(), 'new build');
      expect(target.statSync().mode & 0x1ff, 0x1ed, reason: '755');
      expect(File(appImageBefore(target.path)).readAsStringSync(), 'old build');
    });

    test('a file somebody else put there is neither replaced nor kept as the one before', () async {
      final image = running();
      final under = await handOver(image);
      target.writeAsStringSync('a build put there by hand');
      await expectLater(under.go!(() => false), throwsA(isA<FileSystemException>()));
      await under.cancel!();
      expect(names(), {'NeoPBX.AppImage', 'new.AppImage'});
      expect(target.readAsStringSync(), 'a build put there by hand');
      await expectLater(handOver(image), throwsA(isA<FileSystemException>()));
      expect(names(), {'NeoPBX.AppImage', 'new.AppImage'});
    });

    test('a call that begins right before the move leaves the file that runs', () async {
      final under = await handOver();
      await expectLater(under.go!(() => true), throwsA(isA<UpdateTakenBack>()));
      await under.cancel!();
      expect(names(), {'NeoPBX.AppImage', 'new.AppImage'});
      expect(target.readAsStringSync(), 'old build');
    });

    test('nothing that starts the new one: the file that runs is back in its place', () async {
      final under = await installPackage(
        package,
        'appimage',
        AppVersion.parse('1.1.0')!,
        running: running(),
        restartShell: '${dir.path}/no-shell',
      );
      await expectLater(under.go!(() => false), throwsA(isA<ProcessException>()));
      await under.cancel!();
      expect(names(), {'NeoPBX.AppImage', 'new.AppImage'});
      expect(target.readAsStringSync(), 'old build');
    });

    test('a link in its place: nothing it points to is replaced', () async {
      final elsewhere = File('${dir.path}/elsewhere')..writeAsStringSync('not the app');
      final link = Link('${dir.path}/Linked.AppImage')..createSync(elsewhere.path);
      await expectLater(handOver((path: link.path, stat: elsewhere.statSync())), throwsA(isA<FileSystemException>()));
      expect(elsewhere.readAsStringSync(), 'not the app');
    });

    test('a folder with the name of the one before stays, and holds no install back', () async {
      Directory(appImageBefore(target.path)).createSync();
      final made = await AppImageReplacement.prepare(package, target.path, running: running().stat);
      expect(await made.commit(), isNull);
      expect(target.readAsStringSync(), 'new build');
      tidyAppImage(target.path);
      expect(Directory(appImageBefore(target.path)).existsSync(), isTrue);
    });

    test('what earlier updates left goes, and nothing else', () async {
      File(appImageBefore(target.path)).writeAsStringSync('older');
      final cut = File('${target.path}.update-1798330201000000')..writeAsStringSync('half');
      await cut.setLastModified(DateTime.now().subtract(const Duration(hours: 2)));
      File('${target.path}.update-1798330201000001').writeAsStringSync('under way');
      File('${target.path}.update-notes').writeAsStringSync('mine');
      tidyAppImage(target.path);
      expect(names(), {
        'NeoPBX.AppImage',
        'new.AppImage',
        'NeoPBX.AppImage.update-1798330201000001',
        'NeoPBX.AppImage.update-notes',
      });
    });
  });

  test('a new AppImage starts only once the app it replaces has ended', () async {
    final dir = await Directory.systemTemp.createTemp('neopbx-appimage');
    addTearDown(() => dir.delete(recursive: true));
    final started = File('${dir.path}/started');
    // It writes what it was started with: in the tray (--hidden), as the app was
    final target = File('${dir.path}/NeoPBX.AppImage')
      ..writeAsStringSync('#!/bin/sh\necho "\$@" > "${started.path}"\n');
    await Process.run('chmod', ['755', target.path]);
    // The app being replaced, still running
    final app = await Process.start('sleep', ['30']);
    final (shell, args) = appImageRestart(app.pid, target.path, hidden: true);
    await Process.start(shell, args, mode: ProcessStartMode.detached);
    await Future<void>.delayed(const Duration(seconds: 1));
    expect(started.existsSync(), isFalse, reason: 'started while the old app still runs');
    app.kill();
    await app.exitCode;
    for (var i = 0; i < 50 && !started.existsSync(); i++) {
      await Future<void>.delayed(const Duration(milliseconds: 100));
    }
    expect(started.existsSync(), isTrue, reason: 'not started after the old app ended');
    for (var i = 0; i < 20 && started.readAsStringSync().trim().isEmpty; i++) {
      await Future<void>.delayed(const Duration(milliseconds: 50));
    }
    expect(started.readAsStringSync().trim(), '--hidden');
  }, skip: Platform.isWindows ? 'AppImages are Linux only' : false);

  // The new one's first seconds, by what its script does
  for (final (name, does, oldBack, keeps) in [
    ('runs on: the one before goes', 'exec sleep 3', false, false),
    ('ends with an error: the one before is back', 'exit 1', true, false),
    ('crashes: the one before is back', 'kill -SEGV \$\$', true, false),
    ('is told to end, as at a sign-out', 'kill -TERM \$\$', false, true),
    ('is quit', 'exit 0', false, true),
    ('ends with the session\'s screen', 'rm "\$SCREEN"; exit 1', false, true),
  ]) {
    test('a new AppImage that $name', () async {
      final dir = await Directory.systemTemp.createTemp('neopbx-appimage-back');
      addTearDown(() => dir.delete(recursive: true));
      final screen = await ServerSocket.bind(InternetAddress('${dir.path}/screen', type: InternetAddressType.unix), 0);
      addTearDown(screen.close);
      final started = File('${dir.path}/started');
      final target = File('${dir.path}/NeoPBX.AppImage')
        ..writeAsStringSync('#!/bin/sh\necho "new \$@" >> "${started.path}"\n$does\n');
      final before = File(appImageBefore(target.path))
        ..writeAsStringSync('#!/bin/sh\necho "old \$@" >> "${started.path}"\n');
      await Process.run('chmod', ['755', target.path, before.path]);
      final ended = await Process.start('true', []);
      await ended.exitCode;
      final (shell, args) = appImageRestart(
        ended.pid,
        target.path,
        before: before.path,
        hidden: true,
        watch: const Duration(seconds: 1),
      );
      final env = {...Platform.environment, 'WAYLAND_DISPLAY': '${dir.path}/screen', 'SCREEN': '${dir.path}/screen'}
        ..remove('DISPLAY')
        ..remove('XDG_SESSION_ID');
      final waiter = await Process.start(shell, args, environment: env, includeParentEnvironment: false);
      expect(await waiter.exitCode, 0);
      expect(started.readAsLinesSync(), ['new --hidden', if (oldBack) 'old --hidden']);
      expect(before.existsSync(), keeps);
      expect(target.readAsStringSync(), contains(oldBack ? 'old' : 'new'));
    }, skip: Platform.isWindows ? 'AppImages are Linux only' : false);
  }

  testWidgets('the version before goes once the new one has run for a while', (tester) async {
    final dir = Directory.systemTemp.createTempSync('neopbx-appimage-settled');
    addTearDown(() => dir.deleteSync(recursive: true));
    final target = File('${dir.path}/NeoPBX.AppImage')..writeAsStringSync('new');
    final before = File(appImageBefore(target.path))..writeAsStringSync('old');
    final c = ProviderContainer(
      overrides: [
        preferencesProvider.overrideWithValue(MemoryPreferencesStore()),
        updaterProvider.overrideWithValue((_Releases()..release('1.1.0', kind: 'appimage')).updater(kind: 'appimage')),
        runningAppImageProvider.overrideWithValue((path: target.path, stat: target.statSync())),
        callStateSourceProvider.overrideWithValue(_Calls()),
        desktopWindowProvider.overrideWithValue(FixedDesktopWindow()),
      ],
    );
    addTearDown(c.dispose);
    c.read(updatesProvider);
    await tester.pump(Updates.settled - const Duration(seconds: 1));
    expect(before.existsSync(), isTrue);
    await tester.pump(const Duration(seconds: 1));
    expect(before.existsSync(), isFalse);
    expect(target.readAsStringSync(), 'new');
  }, skip: Platform.isWindows);
}

/// A fax printer that stays as it is.
class _Printer extends FaxPrinterController {
  _Printer(this.view);

  final PrinterView view;

  @override
  PrinterView build() => view;
}

class _Calls implements CallStateSource {
  final _changes = StreamController<CallViewState?>.broadcast();

  @override
  CallViewState? current;

  void set(CallViewState? call) {
    current = call;
    _changes.add(call);
  }

  @override
  Stream<CallViewState?> get changes => _changes.stream;

  @override
  CallActions get actions => CallActions.none;

  @override
  bool get microphoneAllowed => true;
}

/// Hang-ups a test lets wait for their server (#2324).
class _WaitingHangups implements WaitingHangups {
  bool waiting = false;
  Duration? waited;
  final _changes = StreamController<bool>.broadcast();

  void set(bool now) {
    waiting = now;
    _changes.add(now);
  }

  @override
  bool get hasPendingHangups => waiting;

  @override
  Stream<bool> get pendingChanges => _changes.stream;

  @override
  Future<bool> sendWaitingHangups(Duration limit) async {
    waited = limit;
    return !waiting;
  }
}
