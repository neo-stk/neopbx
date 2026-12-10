import 'dart:convert';
import 'dart:io';

import 'package:crypto/crypto.dart';
import 'package:ed25519_edwards/ed25519_edwards.dart' as ed;
import 'package:flutter/foundation.dart';

/// What a desktop release is called on GitHub: the tag `desktop-vX.Y.Z`.
const desktopTagPrefix = 'desktop-v';

/// The product every desktop manifest names.
const desktopProduct = 'neopbx-desktop';

/// Why an update was not taken. Each fails closed: nothing is installed.
enum UpdateProblem {
  /// This build has no release key (P60: the owner's keys come later).
  noKey,

  /// The manifest's signature does not check: someone changed the release.
  badSignature,

  /// The manifest does not read, or names another product or version.
  badManifest,

  /// The release has nothing for this system.
  noPackage,

  /// The download's size or SHA-256 differs from the manifest.
  badDownload,

  /// The release source did not answer.
  unreachable,
}

class UpdateException implements Exception {
  const UpdateException(this.problem, [this.detail = '']);

  final UpdateProblem problem;
  final String detail;

  @override
  String toString() => 'UpdateException(${problem.name}${detail.isEmpty ? '' : ': $detail'})';
}

/// The 32 bytes of the ed25519 key in [pem] (a `PUBLIC KEY` block), or null
/// when there is none: lines starting with # are comments.
Uint8List? releaseKeyFrom(String pem) {
  final body = pem
      .split('\n')
      .map((l) => l.trim())
      .where((l) => l.isNotEmpty && !l.startsWith('#') && !l.startsWith('-----'))
      .join();
  if (body.isEmpty) return null;
  final der = base64.decode(body);
  // SubjectPublicKeyInfo for ed25519: 30 2a 30 05 06 03 2b 65 70 03 21 00, then the key.
  const prefix = [0x30, 0x2a, 0x30, 0x05, 0x06, 0x03, 0x2b, 0x65, 0x70, 0x03, 0x21, 0x00];
  if (der.length != 44 || !listEquals(der.sublist(0, 12), prefix)) {
    throw const FormatException('not an ed25519 PUBLIC KEY');
  }
  return Uint8List.fromList(der.sublist(12));
}

/// A version as releases write it: X.Y.Z with an optional -pre part.
@immutable
class AppVersion implements Comparable<AppVersion> {
  const AppVersion(this.major, this.minor, this.patch, [this.pre = '']);

  static AppVersion? parse(String text) {
    final m = RegExp(r'^v?(\d{1,6})\.(\d{1,6})\.(\d{1,6})(?:-([0-9A-Za-z.-]{1,40}))?(?:\+.*)?$')
        .firstMatch(text.trim());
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
    return pre.compareTo(o.pre);
  }

  bool operator >(AppVersion o) => compareTo(o) > 0;

  @override
  bool operator ==(Object other) => other is AppVersion && compareTo(other) == 0;

  @override
  int get hashCode => Object.hash(major, minor, patch, pre);

  @override
  String toString() => '$major.$minor.$patch${pre.isEmpty ? '' : '-$pre'}';
}

/// One package of a release, as the manifest names it.
@immutable
class UpdatePackage {
  const UpdatePackage({
    required this.name,
    required this.os,
    required this.arch,
    required this.size,
    required this.sha256,
  });

  final String name;
  final String os;
  final String arch;
  final int size;
  final String sha256;
}

/// A newer release whose manifest checked.
@immutable
class AvailableUpdate {
  const AvailableUpdate({required this.version, required this.package, required this.url, required this.notes});

  final AppVersion version;
  final UpdatePackage package;
  final Uri url;
  final String notes;
}

/// Reads a URL; the tests answer from memory.
typedef Fetch = Future<Uint8List> Function(Uri url);

/// Finds, checks and downloads desktop releases, the way the server checks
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
    this._key,
    this.source = 'https://api.github.com/repos/neodeskapp/neopbx/releases?per_page=30',
  });

  final AppVersion current;

  /// windows, macos or linux; and x64 or arm64.
  final String os;
  final String arch;

  /// The package this install came from (exe, msi, dmg, appimage, deb, rpm):
  /// an update comes as the same kind.
  final String kind;
  final String source;
  final Fetch _fetch;
  final Uint8List? _key;

  Future<Object?> _json(Uri url) async {
    try {
      return jsonDecode(utf8.decode(await _fetch(url)));
    } on FormatException catch (e) {
      throw UpdateException(UpdateProblem.badManifest, e.message);
    }
  }

  /// The newest release newer than this build, checked; null when there is
  /// none.
  Future<AvailableUpdate?> check({bool prerelease = false}) async {
    final Object? releases;
    try {
      releases = await _json(Uri.parse(source));
    } on UpdateException {
      rethrow;
    } on Object catch (e) {
      throw UpdateException(UpdateProblem.unreachable, '$e');
    }
    if (releases is! List) throw const UpdateException(UpdateProblem.badManifest, 'releases');
    Map<String, Object?>? best;
    AppVersion? bestVersion;
    for (final r in releases.whereType<Map<String, Object?>>()) {
      final tag = r['tag_name'];
      if (tag is! String || !tag.startsWith(desktopTagPrefix) || r['draft'] == true) continue;
      if (r['prerelease'] == true && !prerelease) continue;
      final v = AppVersion.parse(tag.substring(desktopTagPrefix.length));
      if (v == null || !(v > current)) continue;
      if (bestVersion == null || v > bestVersion) {
        best = r;
        bestVersion = v;
      }
    }
    if (best == null || bestVersion == null) return null;

    Uri? asset(String name) {
      for (final a in (best!['assets'] as List? ?? const []).whereType<Map<String, Object?>>()) {
        if (a['name'] == name && a['browser_download_url'] is String) {
          return Uri.parse(a['browser_download_url']! as String);
        }
      }
      return null;
    }

    final manifestUrl = asset('manifest.json');
    final sigUrl = asset('manifest.json.sig');
    if (manifestUrl == null || sigUrl == null) throw const UpdateException(UpdateProblem.badManifest, 'unsigned');
    final key = _key;
    if (key == null) throw const UpdateException(UpdateProblem.noKey);
    final manifest = await _fetch(manifestUrl);
    final sig = await _fetch(sigUrl);
    if (sig.length != 64 || !ed.verify(ed.PublicKey(key), manifest, sig)) {
      throw const UpdateException(UpdateProblem.badSignature);
    }
    final m = await _parseManifest(manifest);
    if (m.$1 != bestVersion) throw UpdateException(UpdateProblem.badManifest, 'version ${m.$1} in ${best['tag_name']}');
    final package = m.$2.where((p) => p.os == os && p.arch == arch && p.name.endsWith('.$kind')).firstOrNull;
    if (package == null) throw UpdateException(UpdateProblem.noPackage, '$os $arch $kind');
    final url = asset(package.name);
    if (url == null) throw UpdateException(UpdateProblem.noPackage, package.name);
    return AvailableUpdate(version: bestVersion, package: package, url: url, notes: '${best['body'] ?? ''}');
  }

  Future<(AppVersion, List<UpdatePackage>)> _parseManifest(Uint8List data) async {
    final Object? raw;
    try {
      raw = jsonDecode(utf8.decode(data));
    } on FormatException catch (e) {
      throw UpdateException(UpdateProblem.badManifest, e.message);
    }
    if (raw is! Map<String, Object?> || raw['product'] != desktopProduct || raw['schema_version'] != 1) {
      throw const UpdateException(UpdateProblem.badManifest, 'product');
    }
    final version = AppVersion.parse('${raw['version']}');
    final files = raw['files'];
    if (version == null || files is! List) throw const UpdateException(UpdateProblem.badManifest, 'version');
    final out = <UpdatePackage>[];
    for (final f in files.whereType<Map<String, Object?>>()) {
      final name = f['name'], os = f['os'], arch = f['arch'], size = f['size_bytes'], sum = f['sha256'];
      if (name is! String ||
          !RegExp(r'^neopbx-desktop-[a-z0-9.-]+$').hasMatch(name) ||
          os is! String ||
          arch is! String ||
          size is! int ||
          sum is! String ||
          !RegExp(r'^[0-9a-f]{64}$').hasMatch(sum)) {
        throw const UpdateException(UpdateProblem.badManifest, 'file');
      }
      out.add(UpdatePackage(name: name, os: os, arch: arch, size: size, sha256: sum));
    }
    return (version, out);
  }

  /// Downloads [update]'s package into [folder] and checks it against the
  /// manifest; a package that does not match is deleted.
  Future<File> download(AvailableUpdate update, Directory folder) async {
    final Uint8List bytes;
    try {
      bytes = await _fetch(update.url);
    } on Object catch (e) {
      throw UpdateException(UpdateProblem.unreachable, '$e');
    }
    if (bytes.length != update.package.size || sha256.convert(bytes).toString() != update.package.sha256) {
      throw const UpdateException(UpdateProblem.badDownload);
    }
    await folder.create(recursive: true);
    final file = File('${folder.path}${Platform.pathSeparator}${update.package.name}');
    await file.writeAsBytes(bytes, flush: true);
    return file;
  }
}
