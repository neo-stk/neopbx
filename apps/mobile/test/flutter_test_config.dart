import 'dart:async';
import 'dart:io';

import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';

import 'support/goldens.dart';

/// Every test draws with the app's real fonts and Flutter's icon font, so
/// layouts measure as they do on a phone and golden pictures show real text.
Future<void> testExecutable(FutureOr<void> Function() testMain) async {
  TestWidgetsFlutterBinding.ensureInitialized();
  await loadFonts();
  configureGoldens();
  IOOverrides.global = _MemoryTemp();
  await testMain();
}

/// On Linux the temporary folder is in memory. The app flushes its files, and on a disk other jobs
/// keep busy one flush can take longer than a test may.
final class _MemoryTemp extends IOOverrides {
  static final _memory = Directory('/dev/shm');

  @override
  Directory getSystemTempDirectory() =>
      Platform.isLinux && _memory.existsSync() ? _memory : super.getSystemTempDirectory();
}

Future<void> loadFonts() async {
  Future<void> load(String family, List<String> files) async {
    final loader = FontLoader(family);
    for (final f in files) {
      final bytes = File(f).readAsBytesSync();
      loader.addFont(Future.value(ByteData.sublistView(bytes)));
    }
    await loader.load();
  }

  await load('IBM Plex Sans', [
    'assets/fonts/IBMPlexSans-Regular.ttf',
    'assets/fonts/IBMPlexSans-Medium.ttf',
    'assets/fonts/IBMPlexSans-SemiBold.ttf',
  ]);
  await load('Funnel Display', ['assets/fonts/FunnelDisplay.ttf']);
  final flutterRoot = Platform.environment['FLUTTER_ROOT'] ?? '';
  final icons = File('$flutterRoot/bin/cache/artifacts/material_fonts/MaterialIcons-Regular.otf');
  if (icons.existsSync()) await load('MaterialIcons', [icons.path]);
}
