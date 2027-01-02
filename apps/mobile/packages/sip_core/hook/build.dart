// Builds the native engine (native/build.sh) for the target Flutter or Dart
// builds for and hands its library over as a code asset, which they bundle
// with the app. Built from the pinned sources, so no app depends on files
// from CI.
//
// The first build of a target takes some minutes (OpenSSL for every system
// but Linux, then libre, baresip, Opus, libg722, speexdsp); it is kept in
// the hooks' shared folder and built again only when native/ changes.
//
// It needs bash (on Windows the one of Git for Windows), git, CMake and a C
// compiler; perl and make for OpenSSL (Android, iOS, macOS), on Windows
// Strawberry Perl and Visual Studio's C++ tools; OpenSSL 3 on Linux
// (libssl-dev); and for Android the NDK the app builds with.
import 'dart:convert';
import 'dart:io';

import 'package:code_assets/code_assets.dart';
import 'package:crypto/crypto.dart';
import 'package:hooks/hooks.dart';

void main(List<String> args) async {
  await build(args, (input, output) async {
    if (!input.config.buildCodeAssets) return;
    final code = input.config.code;
    final target = _target(code);
    final native = Directory.fromUri(input.packageRoot.resolve('native/'));
    final out = Directory.fromUri(input.outputDirectoryShared.resolve('sipcore-$target/'));
    final lib = _library(code.targetOS, out);

    final sources = native.listSync(recursive: true).whereType<File>().toList()
      ..sort((a, b) => a.path.compareTo(b.path));
    final stamp = File.fromUri(out.uri.resolve('stamp'));
    final hash = _hash(target, code, sources, native);
    if (!(lib.existsSync() && stamp.existsSync() && stamp.readAsStringSync() == hash)) {
      await _runBuild(input, code, target, native, out);
      stamp.writeAsStringSync(hash);
    }

    output.dependencies.addAll(sources.map((f) => f.uri));
    output.assets.code.add(
      CodeAsset(
        package: input.packageName,
        name: 'src/bindings.dart',
        linkMode: DynamicLoadingBundled(),
        file: lib.uri,
      ),
    );
  });
}

/// native/build.sh's name for the target.
String _target(CodeConfig code) {
  final arch = code.targetArchitecture;
  switch (code.targetOS) {
    case OS.android:
      return switch (arch) {
        Architecture.arm64 => 'android-arm64-v8a',
        Architecture.arm => 'android-armeabi-v7a',
        Architecture.x64 => 'android-x86_64',
        _ => throw UnsupportedError('sip_core: no Android build for $arch'),
      };
    case OS.iOS:
      final sim = code.iOS.targetSdk == IOSSdk.iPhoneSimulator;
      return switch ((arch, sim)) {
        (Architecture.arm64, false) => 'ios-arm64',
        (Architecture.arm64, true) => 'ios-sim-arm64',
        (Architecture.x64, true) => 'ios-sim-x64',
        _ => throw UnsupportedError('sip_core: no iOS build for $arch'),
      };
    case OS.macOS:
      return switch (arch) {
        Architecture.arm64 => 'macos-arm64',
        Architecture.x64 => 'macos-x64',
        _ => throw UnsupportedError('sip_core: no macOS build for $arch'),
      };
    case OS.linux:
      return switch (arch) {
        Architecture.x64 => 'linux-x64',
        Architecture.arm64 => 'linux-arm64',
        _ => throw UnsupportedError('sip_core: no Linux build for $arch'),
      };
    case OS.windows:
      return switch (arch) {
        Architecture.x64 => 'windows-x64',
        Architecture.arm64 => 'windows-arm64',
        _ => throw UnsupportedError('sip_core: no Windows build for $arch'),
      };
    default:
      throw UnsupportedError('sip_core: no build for ${code.targetOS}');
  }
}

File _library(OS os, Directory out) => File.fromUri(
  out.uri.resolve(switch (os) {
    OS.windows => 'prefix/bin/sipcore.dll',
    OS.macOS || OS.iOS => 'prefix/bin/libsipcore.dylib',
    _ => 'prefix/bin/libsipcore.so',
  }),
);

String _hash(String target, CodeConfig code, List<File> sources, Directory native) {
  final parts = <int>[...utf8.encode(target)];
  if (code.targetOS == OS.android) parts.addAll(utf8.encode('api ${code.android.targetNdkApi}'));
  if (code.targetOS == OS.iOS) parts.addAll(utf8.encode('ios ${code.iOS.deploymentVersion.major}'));
  if (code.targetOS == OS.macOS) parts.addAll(utf8.encode('macos ${code.macOS.deploymentVersion.major}'));
  for (final f in sources) {
    parts
      ..addAll(utf8.encode(f.path.substring(native.path.length)))
      ..addAll(f.readAsBytesSync());
  }
  return sha256.convert(parts).toString();
}

Future<void> _runBuild(BuildInput input, CodeConfig code, String target, Directory native, Directory out) async {
  final env = <String, String>{'JOBS': '${Platform.numberOfProcessors}'};
  if (code.targetOS == OS.android) {
    final api = code.android.targetNdkApi;
    if (api < 26) {
      throw UnsupportedError('sip_core needs Android 8 (API 26) or newer for AAudio; the app asks for API $api');
    }
    env['ANDROID_API'] = '$api';
    // The NDK of the compiler Flutter picked: <ndk>/toolchains/llvm/prebuilt/<host>/bin/clang
    final cc = code.cCompiler?.compiler;
    if (cc != null) {
      env['ANDROID_NDK_HOME'] = File.fromUri(cc).parent.parent.parent.parent.parent.parent.path;
    }
  }
  if (code.targetOS == OS.iOS) {
    final v = code.iOS.deploymentVersion;
    env['IOS_VERSION'] = '${v.major}.${v.minor}';
  }
  if (code.targetOS == OS.macOS) {
    final v = code.macOS.deploymentVersion;
    env['MACOS_VERSION'] = '${v.major}.${v.minor}';
  }

  final bash = _bash();
  out.createSync(recursive: true);
  final log = File.fromUri(out.uri.resolve('hook-build.log'));
  final script = native.uri.resolve('build.sh').toFilePath();
  final result = await Process.run(
    bash,
    [_unixPath(script), target, _unixPath(out.path)],
    environment: env,
    workingDirectory: native.path,
  );
  log.writeAsStringSync('${result.stdout}\n${result.stderr}');
  if (result.exitCode != 0) {
    final tail = '${result.stdout}\n${result.stderr}'.split('\n');
    throw Exception(
      'sip_core: native/build.sh $target failed (${result.exitCode}); log in ${log.path}:\n'
      '${tail.skip(tail.length > 60 ? tail.length - 60 : 0).join('\n')}',
    );
  }
}

/// bash: on Windows the one of Git for Windows, next to git.
String _bash() {
  if (!Platform.isWindows) return '/bin/bash';
  for (final dir in (Platform.environment['PATH'] ?? '').split(';')) {
    final git = File('$dir\\git.exe');
    if (git.existsSync()) {
      // <Git>\cmd\git.exe or <Git>\bin\git.exe or <Git>\mingw64\bin\git.exe
      for (final up in [git.parent.parent, git.parent.parent.parent]) {
        final bash = File('${up.path}\\bin\\bash.exe');
        if (bash.existsSync()) return bash.path;
      }
    }
  }
  const fallback = r'C:\Program Files\Git\bin\bash.exe';
  if (File(fallback).existsSync()) return fallback;
  throw Exception('sip_core: no bash found; install Git for Windows');
}

/// A path bash on Windows takes: C:\x\y as /c/x/y.
String _unixPath(String path) {
  if (!Platform.isWindows) return path;
  final p = path.replaceAll('\\', '/');
  final m = RegExp(r'^([A-Za-z]):/').firstMatch(p);
  return m == null ? p : '/${m.group(1)!.toLowerCase()}/${p.substring(3)}';
}
