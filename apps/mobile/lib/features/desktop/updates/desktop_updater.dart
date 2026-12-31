import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:crypto/crypto.dart';
import 'package:ed25519_edwards/ed25519_edwards.dart' as ed;
import 'package:flutter/foundation.dart';

/// What a desktop release is called on GitHub: the tag `desktop-vX.Y.Z`.
const desktopTagPrefix = 'desktop-v';

/// What an app looks for in a release: the product its signed list names,
/// and the list's file. The Android app comes with the desktop release and
/// has a list of its own beside it.
enum UpdateProduct {
  desktop('neopbx-desktop', 'manifest.json', inEveryRelease: true),
  android('neopbx-android', 'android-manifest.json', inEveryRelease: false);

  const UpdateProduct(this.name, this.manifest, {required this.inEveryRelease});

  /// The start of its packages' names too.
  final String name;
  final String manifest;

  /// Whether a release without the list is a fault; else it is passed over
  /// for the newest one that has it.
  final bool inEveryRelease;
}

/// Why an update was not taken. Each fails closed: nothing is installed.
enum UpdateProblem {
  /// The manifest's signature does not check: someone changed the release.
  badSignature,

  /// The release list or the manifest does not read, is too large, or names
  /// another product or version.
  badManifest,

  /// The release has nothing for this system.
  noPackage,

  /// The download's size or SHA-256 differs from the manifest, or it could
  /// not be kept.
  badDownload,

  /// The release source did not answer, or not in time, or sent the app
  /// somewhere it does not fetch from.
  unreachable,
}

class UpdateException implements Exception {
  const UpdateException(this.problem, [this.detail = '']);

  final UpdateProblem problem;
  final String detail;

  @override
  String toString() => 'UpdateException(${problem.name}${detail.isEmpty ? '' : ': $detail'})';
}

/// The hosts the updater fetches from: GitHub's API and where its release
/// downloads lead. Anything else, and anything but https, is not fetched,
/// also when a redirect leads there.
const updateHosts = {
  'api.github.com',
  'github.com',
  'objects.githubusercontent.com',
  'release-assets.githubusercontent.com',
};

bool updateUrlAllowed(Uri url) =>
    url.scheme == 'https' &&
    url.userInfo.isEmpty &&
    (!url.hasPort || url.port == 443) &&
    updateHosts.contains(url.host.toLowerCase());

/// Largest page of the release list, manifest and signature read.
const maxReleaseListBytes = 2 * 1024 * 1024;

/// The release list is read in pages of this many, newest first, at most
/// [maxReleasePages] of them: up to the page with the newest desktop release
/// of the channel, also when many server releases came after it.
const releasesPerPage = 100;
const maxReleasePages = 10;
const maxManifestBytes = 64 * 1024;
const maxSignatureBytes = 1024;

// ---- The release key --------------------------------------------------------

/// The 32 bytes of the ed25519 key in [pem] (a `PUBLIC KEY` block; lines
/// starting with # are comments), or null when there is none or it is not
/// a valid key ([ed25519KeyValid]). Never throws: a bad key means no
/// updates.
Uint8List? releaseKeyFrom(String pem) {
  try {
    final body = pem
        .split('\n')
        .map((l) => l.trim())
        .where((l) => l.isNotEmpty && !l.startsWith('#') && !l.startsWith('-----'))
        .join();
    if (body.isEmpty) return null;
    final der = base64.decode(body);
    // SubjectPublicKeyInfo for ed25519: 30 2a 30 05 06 03 2b 65 70 03 21 00, then the key.
    const prefix = [0x30, 0x2a, 0x30, 0x05, 0x06, 0x03, 0x2b, 0x65, 0x70, 0x03, 0x21, 0x00];
    if (der.length != 44 || !listEquals(der.sublist(0, 12), prefix)) return null;
    final key = Uint8List.fromList(der.sublist(12));
    return ed25519KeyValid(key) ? key : null;
  } on Object {
    return null;
  }
}

/// Whether [pem] holds a key at all, so the diagnostics can tell none from
/// an invalid one.
bool releaseKeyGiven(String pem) => pem.split('\n').any((l) => l.trim().isNotEmpty && !l.trim().startsWith('#'));

final _p = (BigInt.one << 255) - BigInt.from(19);
final _d = (BigInt.from(-121665) * BigInt.from(121666).modInverse(_p)) % _p;

/// The encodings of the points of small order (sign bit left out), as
/// libsodium rejects them: a signature "checks" for them without the
/// private key.
const _smallOrder = [
  [
    0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, //
    0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00,
  ],
  [
    0x01, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, //
    0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00,
  ],
  [
    0x26, 0xe8, 0x95, 0x8f, 0xc2, 0xb2, 0x27, 0xb0, 0x45, 0xc3, 0xf4, 0x89, 0xf2, 0xef, 0x98, 0xf0, //
    0xd5, 0xdf, 0xac, 0x05, 0xd3, 0xc6, 0x33, 0x39, 0xb1, 0x38, 0x02, 0x88, 0x6d, 0x53, 0xfc, 0x05,
  ],
  [
    0xc7, 0x17, 0x6a, 0x70, 0x3d, 0x4d, 0xd8, 0x4f, 0xba, 0x3c, 0x0b, 0x76, 0x0d, 0x10, 0x67, 0x0f, //
    0x2a, 0x20, 0x53, 0xfa, 0x2c, 0x39, 0xcc, 0xc6, 0x4e, 0xc7, 0xfd, 0x77, 0x92, 0xac, 0x03, 0x7a,
  ],
  [
    0xec, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, //
    0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0x7f,
  ],
];

/// Whether [key] is an ed25519 public key a signature can be checked
/// against: 32 bytes, its y below the field's prime, a point on the curve,
/// and not one of small order (which an all-zero key is).
bool ed25519KeyValid(Uint8List key) {
  if (key.length != 32) return false;
  for (final bad in _smallOrder) {
    var same = true;
    for (var i = 0; i < 32 && same; i++) {
      same = (i == 31 ? key[i] & 0x7f : key[i]) == bad[i];
    }
    if (same) return false;
  }
  var y = BigInt.zero;
  for (var i = 31; i >= 0; i--) {
    y = (y << 8) | BigInt.from(i == 31 ? key[i] & 0x7f : key[i]);
  }
  if (y >= _p) return false;
  // x² = (y² - 1) / (d·y² + 1) must have a root, and x = 0 has no sign.
  final yy = (y * y) % _p;
  final u = (yy - BigInt.one) % _p;
  final v = (_d * yy + BigInt.one) % _p;
  final xx = (u * v.modInverse(_p)) % _p;
  if (xx == BigInt.zero) return key[31] & 0x80 == 0;
  return xx.modPow((_p - BigInt.one) >> 1, _p) == BigInt.one;
}

// ---- Versions ---------------------------------------------------------------

/// A version as releases write it: X.Y.Z with an optional -pre part,
/// ordered as SemVer orders them.
@immutable
class AppVersion implements Comparable<AppVersion> {
  const AppVersion(this.major, this.minor, this.patch, [this.pre = '']);

  static AppVersion? parse(String text) {
    final m = RegExp(
      r'^v?(\d{1,6})\.(\d{1,6})\.(\d{1,6})(?:-([0-9A-Za-z-]{1,20}(?:\.[0-9A-Za-z-]{1,20}){0,4}))?(?:\+[0-9A-Za-z.-]{1,40})?$',
    ).firstMatch(text.trim());
    if (m == null) return null;
    return AppVersion(int.parse(m[1]!), int.parse(m[2]!), int.parse(m[3]!), m[4] ?? '');
  }

  final int major;
  final int minor;
  final int patch;
  final String pre;

  @override
  int compareTo(AppVersion o) {
    for (final (a, b) in [(major, o.major), (minor, o.minor), (patch, o.patch)]) {
      if (a != b) return a.compareTo(b);
    }
    // A release is newer than its pre-releases.
    if (pre.isEmpty || o.pre.isEmpty) return pre.isEmpty ? (o.pre.isEmpty ? 0 : 1) : -1;
    final a = pre.split('.'), b = o.pre.split('.');
    for (var i = 0; i < a.length && i < b.length; i++) {
      final x = int.tryParse(a[i]), y = int.tryParse(b[i]);
      final c = switch ((x, y)) {
        (final int x, final int y) => x.compareTo(y),
        // Numbers come before words.
        (int _, null) => -1,
        (null, int _) => 1,
        _ => a[i].compareTo(b[i]),
      };
      if (c != 0) return c;
    }
    return a.length.compareTo(b.length);
  }

  bool operator >(AppVersion o) => compareTo(o) > 0;

  @override
  bool operator ==(Object other) => other is AppVersion && compareTo(other) == 0;

  @override
  int get hashCode => Object.hash(major, minor, patch, pre);

  @override
  String toString() => '$major.$minor.$patch${pre.isEmpty ? '' : '-$pre'}';
}

// ---- Releases ---------------------------------------------------------------

/// Whether a package built for [packageArch] runs on this computer's
/// [arch] (x64 or arm64): the package scripts write x86_64 or amd64 for
/// x64, aarch64 for arm64, and one universal disk image for both on macOS.
bool archFits(String packageArch, String arch, String os) {
  final a = switch (packageArch.toLowerCase()) {
    'x64' || 'x86_64' || 'amd64' => 'x64',
    'arm64' || 'aarch64' => 'arm64',
    'universal' when os == 'macos' => arch,
    _ => '',
  };
  return a == arch;
}

/// Whether a package's file name is of this install's kind (exe, msi, dmg,
/// deb, rpm, appimage), whatever the case of its ending (.AppImage).
bool kindFits(String name, String kind) => name.toLowerCase().endsWith('.${kind.toLowerCase()}');

/// One package of a release, as the manifest names it.
@immutable
class UpdatePackage {
  const UpdatePackage({
    required this.name,
    required this.os,
    required this.arch,
    required this.size,
    required this.sha256,
    this.versionCode = 0,
  });

  final String name;
  final String os;
  final String arch;
  final int size;
  final String sha256;

  /// Android's own number of the version; 0 elsewhere.
  final int versionCode;
}

/// A newer release whose manifest checked.
@immutable
class AvailableUpdate {
  const AvailableUpdate({
    required this.version,
    required this.package,
    required this.url,
    required this.notes,
    required this.manifest,
    required this.signature,
    this.certificate = '',
  });

  final AppVersion version;
  final UpdatePackage package;
  final Uri url;
  final String notes;

  /// The signed list and its signature, as checked: kept beside the package
  /// for a step that checks it again (the administrator's, P155).
  final Uint8List manifest;
  final Uint8List signature;

  /// The SHA-256 of the certificate the Android package is signed with, as
  /// the signed list names it; empty elsewhere.
  final String certificate;
}

/// Reads at most [maxBytes] of [url] (only allowed hosts, every redirect
/// too); the tests answer from memory.
typedef Fetch = Future<Uint8List> Function(Uri url, int maxBytes);

/// The body of [url] as it comes, for the package.
typedef OpenStream = Future<Stream<List<int>>> Function(Uri url);

/// Finds, checks and downloads releases of the desktop app and of the
/// Android app that comes with them ([product]), the way the server checks
/// its own (docs/updates.md): the newest `desktop-vX.Y.Z` release on GitHub
/// newer than this build, its `manifest.json` signed with the release key,
/// the package for this system with the size and SHA-256 the manifest
/// says. Every check fails closed.
class DesktopUpdater {
  DesktopUpdater({
    required this.current,
    required this.os,
    required this.arch,
    required this.kind,
    required this._fetch,
    required this._open,
    required this._key,
    this.better,
    this.product = UpdateProduct.desktop,
    this.packageDeadline = const Duration(minutes: 20),
    this.source = 'https://api.github.com/repos/neo-stk/neopbx/releases',
  });

  final AppVersion current;

  final UpdateProduct product;

  /// windows, macos, linux or android; and x64 or arm64.
  final String os;
  final String arch;

  /// The computer's own processor where it is another than this build's: a
  /// build for x64 that runs in emulation on ARM. A package for it comes first.
  final String? better;

  /// The package this install came from (exe, msi, dmg, appimage, deb, rpm, apk):
  /// an update comes as the same kind.
  final String kind;
  final String source;

  /// How long the package's download may take.
  final Duration packageDeadline;
  final Fetch _fetch;
  final OpenStream _open;
  final Uint8List _key;

  Future<Uint8List> _get(Uri url, int maxBytes) async {
    if (!updateUrlAllowed(url)) throw UpdateException(UpdateProblem.unreachable, 'not fetched from ${url.host}');
    try {
      return await _fetch(url, maxBytes);
    } on UpdateException {
      rethrow;
    } on Object catch (e) {
      throw UpdateException(UpdateProblem.unreachable, '$e');
    }
  }

  /// The desktop releases of the channel in one page of the release list.
  Iterable<(Map<String, Object?>, AppVersion)> _desktop(List<Object?> page, bool prerelease) sync* {
    for (final r in page) {
      if (r is! Map<String, Object?>) continue;
      final tag = r['tag_name'];
      if (tag is! String || !tag.startsWith(desktopTagPrefix) || r['draft'] != false) continue;
      if (r['prerelease'] != false && !prerelease) continue;
      final assets = r['assets'];
      if (!product.inEveryRelease &&
          !(assets is List && assets.any((a) => a is Map<String, Object?> && a['name'] == product.manifest))) {
        continue;
      }
      final v = AppVersion.parse(tag.substring(desktopTagPrefix.length));
      if (v != null) yield (r, v);
    }
  }

  /// The newest release newer than this build, checked; null when there is
  /// none. [prerelease] is the channel: on the stable one a release whose
  /// signed manifest says it is a pre-release is refused, whatever GitHub's
  /// unsigned flag says.
  Future<AvailableUpdate?> check({bool prerelease = false}) async {
    final base = Uri.parse(source);
    Map<String, Object?>? best;
    AppVersion? bestVersion;
    for (var number = 1; number <= maxReleasePages; number++) {
      final url = base.replace(
        queryParameters: {...base.queryParameters, 'per_page': '$releasesPerPage', 'page': '$number'},
      );
      final Object? page;
      try {
        page = jsonDecode(utf8.decode(await _get(url, maxReleaseListBytes)));
      } on FormatException {
        throw const UpdateException(UpdateProblem.badManifest, 'releases');
      }
      if (page is! List) throw const UpdateException(UpdateProblem.badManifest, 'releases');
      var found = false;
      for (final (r, v) in _desktop(page, prerelease)) {
        found = true;
        if (v > current && (bestVersion == null || v > bestVersion)) {
          best = r;
          bestVersion = v;
        }
      }
      // Newest first: the page with the channel's newest desktop release is the last one needed
      if (found || page.length < releasesPerPage) break;
    }
    if (best == null || bestVersion == null) return null;

    final assets = best['assets'];
    if (assets is! List) throw const UpdateException(UpdateProblem.badManifest, 'assets');
    Uri? asset(String name) {
      for (final a in assets) {
        if (a is Map<String, Object?> && a['name'] == name) {
          final url = a['browser_download_url'];
          final uri = url is String ? Uri.tryParse(url) : null;
          if (uri == null || !updateUrlAllowed(uri)) throw const UpdateException(UpdateProblem.unreachable, 'asset');
          return uri;
        }
      }
      return null;
    }

    final manifestUrl = asset(product.manifest);
    final sigUrl = asset('${product.manifest}.sig');
    if (manifestUrl == null || sigUrl == null) throw const UpdateException(UpdateProblem.badManifest, 'unsigned');
    final manifest = await _get(manifestUrl, maxManifestBytes);
    final sig = await _get(sigUrl, maxSignatureBytes);
    bool good;
    try {
      good = sig.length == 64 && ed.verify(ed.PublicKey(_key), manifest, sig);
    } on Object {
      good = false;
    }
    if (!good) throw const UpdateException(UpdateProblem.badSignature);
    final m = _parseManifest(manifest);
    if (m.$1 != bestVersion) throw UpdateException(UpdateProblem.badManifest, 'version ${m.$1} in ${best['tag_name']}');
    if (m.$3 && !prerelease) throw UpdateException(UpdateProblem.badManifest, 'pre-release ${m.$1}');
    UpdatePackage? packageFor(String arch) =>
        m.$2.where((p) => p.os == os && archFits(p.arch, arch, os) && kindFits(p.name, kind)).firstOrNull;
    final package = (better == null ? null : packageFor(better!)) ?? packageFor(arch);
    if (package == null) throw UpdateException(UpdateProblem.noPackage, '$os $arch $kind');
    final url = asset(package.name);
    if (url == null) throw UpdateException(UpdateProblem.noPackage, package.name);
    final notes = best['body'];
    return AvailableUpdate(
      version: bestVersion,
      package: package,
      url: url,
      notes: notes is String ? notes : '',
      manifest: manifest,
      signature: sig,
      certificate: m.$4,
    );
  }

  /// The manifest's version, packages, whether it is a pre-release, and the
  /// certificate of Android's packages. A
  /// package entry the app cannot use (a name, size or hash of another
  /// shape) is left out; the others stay (P155).
  (AppVersion, List<UpdatePackage>, bool, String) _parseManifest(Uint8List data) {
    final Object? raw;
    try {
      raw = jsonDecode(utf8.decode(data));
    } on FormatException catch (e) {
      throw UpdateException(UpdateProblem.badManifest, e.message);
    }
    if (raw is! Map<String, Object?> || raw['product'] != product.name || raw['schema_version'] != 1) {
      throw const UpdateException(UpdateProblem.badManifest, 'product');
    }
    final version = AppVersion.parse('${raw['version']}');
    final files = raw['files'];
    final pre = raw['prerelease'];
    if (version == null || files is! List || files.length > 64 || pre is! bool) {
      throw const UpdateException(UpdateProblem.badManifest, 'version');
    }
    final out = <UpdatePackage>[];
    for (final f in files) {
      if (f is! Map<String, Object?>) continue;
      final name = f['name'], os = f['os'], arch = f['arch'], size = f['size_bytes'], sum = f['sha256'];
      if (name is! String ||
          !RegExp('^${product.name}-[A-Za-z0-9._-]{1,120}\$').hasMatch(name) ||
          os is! String ||
          arch is! String ||
          size is! int ||
          size <= 0 ||
          size > 1024 * 1024 * 1024 ||
          sum is! String ||
          !RegExp(r'^[0-9a-f]{64}$').hasMatch(sum)) {
        continue;
      }
      final code = f['version_code'];
      if (product == UpdateProduct.android && (code is! int || code <= 0)) continue;
      out.add(
        UpdatePackage(name: name, os: os, arch: arch, size: size, sha256: sum, versionCode: code is int ? code : 0),
      );
    }
    final certificate = raw['certificate_sha256'];
    return (version, out, pre, certificate is String ? certificate : '');
  }

  /// Downloads [update]'s package into [folder] (a folder only this account
  /// may use, made for it) and checks it against the manifest as it comes:
  /// never more than its signed size, within [packageDeadline]. A package
  /// that does not arrive whole and matching is deleted.
  Future<File> download(AvailableUpdate update, Directory folder) async {
    final file = File('${folder.path}${Platform.pathSeparator}${update.package.name}');
    final RandomAccessFile out;
    try {
      // A new file of its own: nothing there before is taken.
      await file.create(exclusive: true);
      out = await file.open(mode: FileMode.writeOnly);
    } on Object catch (e) {
      throw UpdateException(UpdateProblem.badDownload, '$e');
    }
    try {
      // The signed list beside the package, for a step that checks it again
      await File('${folder.path}${Platform.pathSeparator}manifest.json').writeAsBytes(update.manifest, flush: true);
      await File('${folder.path}${Platform.pathSeparator}manifest.json.sig')
          .writeAsBytes(update.signature, flush: true);
    } on Object catch (e) {
      await out.close();
      await file.delete();
      throw UpdateException(UpdateProblem.badDownload, '$e');
    }
    final digest = _DigestSink();
    final hasher = sha256.startChunkedConversion(digest);
    var length = 0;
    var ok = false;
    try {
      if (!updateUrlAllowed(update.url)) throw const UpdateException(UpdateProblem.unreachable, 'package');
      final Stream<List<int>> body;
      try {
        body = await _open(update.url);
      } on Object catch (e) {
        throw UpdateException(UpdateProblem.unreachable, '$e');
      }
      final done = Completer<void>();
      void fail(UpdateException e) {
        if (!done.isCompleted) done.completeError(e);
      }

      late final StreamSubscription<List<int>> sub;
      final timer = Timer(packageDeadline, () {
        unawaited(sub.cancel());
        fail(const UpdateException(UpdateProblem.unreachable, 'too slow'));
      });
      sub = body.listen(
        (chunk) {
          length += chunk.length;
          if (length > update.package.size) {
            unawaited(sub.cancel());
            fail(const UpdateException(UpdateProblem.badDownload, 'too large'));
            return;
          }
          sub.pause();
          hasher.add(chunk);
          out
              .writeFrom(chunk)
              .then(
                (_) => sub.resume(),
                onError: (Object e) {
                  unawaited(sub.cancel());
                  fail(UpdateException(UpdateProblem.badDownload, '$e'));
                },
              );
        },
        onError: (Object e) => fail(UpdateException(UpdateProblem.unreachable, '$e')),
        onDone: () {
          if (!done.isCompleted) done.complete();
        },
        cancelOnError: true,
      );
      try {
        await done.future;
      } finally {
        timer.cancel();
      }
      await out.flush();
      hasher.close();
      if (length != update.package.size || digest.value.toString() != update.package.sha256) {
        throw const UpdateException(UpdateProblem.badDownload);
      }
      ok = true;
      return file;
    } finally {
      try {
        await out.close();
      } on Object {
        // Closed already.
      }
      if (!ok) {
        for (final name in [
          file.path,
          '${folder.path}${Platform.pathSeparator}manifest.json',
          '${folder.path}${Platform.pathSeparator}manifest.json.sig',
        ]) {
          try {
            await File(name).delete();
          } on Object {
            // Gone already.
          }
        }
      }
    }
  }

  /// Checks once more, right before it is started, that [file] is the
  /// package [update] names: a regular file, not a link, of its size and
  /// SHA-256.
  Future<bool> verify(File file, AvailableUpdate update) async {
    try {
      if (FileSystemEntity.typeSync(file.path, followLinks: false) != FileSystemEntityType.file) return false;
      if (await file.length() != update.package.size) return false;
      final sum = await sha256.bind(file.openRead()).first;
      return sum.toString() == update.package.sha256;
    } on Object {
      return false;
    }
  }
}

class _DigestSink implements Sink<Digest> {
  late Digest value;

  @override
  void add(Digest data) => value = data;

  @override
  void close() {}
}
