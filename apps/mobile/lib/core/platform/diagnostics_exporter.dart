import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../features/desktop/desktop_diagnostics.dart';
import 'desktop_platform.dart';

/// Writes a redacted diagnostics file and hands it to the phone's share sheet.
abstract interface class DiagnosticsExporter {
  /// Returns the saved file name or path when writing succeeded.
  Future<String> export({required String filename, required String content});
}

/// [DiagnosticsExporter] over the platform channel `org.neopbx.app/diagnostics`.
class PlatformDiagnosticsExporter implements DiagnosticsExporter {
  const PlatformDiagnosticsExporter([MethodChannel? channel]) : _channel = channel ?? defaultChannel;

  static const defaultChannel = MethodChannel('org.neopbx.app/diagnostics');
  final MethodChannel _channel;

  @override
  Future<String> export({required String filename, required String content}) async {
    final result = await _channel.invokeMethod<String>('export', {'filename': filename, 'content': content});
    return result ?? filename;
  }
}

/// In-memory [DiagnosticsExporter] fake for tests.
class FakeDiagnosticsExporter implements DiagnosticsExporter {
  FakeDiagnosticsExporter({this.error});

  Object? error;
  final List<({String filename, String content})> exports = [];

  @override
  Future<String> export({required String filename, required String content}) async {
    if (error != null) throw error!;
    exports.add((filename: filename, content: content));
    return '/tmp/$filename';
  }
}

final diagnosticsExporterProvider = Provider<DiagnosticsExporter>(
  (ref) => isDesktopPlatform ? DesktopDiagnosticsExporter() : const PlatformDiagnosticsExporter(),
);
