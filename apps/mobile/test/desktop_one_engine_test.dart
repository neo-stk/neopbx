import 'dart:io';

import 'package:flutter_test/flutter_test.dart';

/// One Flutter engine per process on every desktop system (#1969): a second
/// engine in the app's process crashed in ANGLE on PCs with a graphics card.
/// The main window and the fax window each run in a process of their own;
/// this reads the runners and fails when one process could start a second
/// engine.
void main() {
  String read(String path) => File(path).readAsStringSync();

  /// How often each source file under [dir] matches [pattern], for the
  /// files that do.
  Map<String, int> makers(String dir, Pattern pattern) => {
    for (final file in Directory(dir).listSync(recursive: true).whereType<File>())
      if (RegExp(r'\.(cpp|cc|c|h|mm|m|swift)$').hasMatch(file.path) &&
          pattern.allMatches(file.readAsStringSync()).isNotEmpty)
        file.uri.pathSegments.last: pattern.allMatches(file.readAsStringSync()).length,
  };

  test('Windows: the main window and the fax window process make one engine each, and never both', () {
    expect(makers('windows/runner', 'make_unique<flutter::FlutterViewController>'), {
      'flutter_window.cpp': 1,
      'fax_process.cpp': 1,
    });
    expect(makers('windows/runner', RegExp(r'flutter::FlutterEngine\b')), isEmpty);
    final main = read('windows/runner/main.cpp');
    final fax = main.indexOf('RunFaxWindowProcess(');
    final window = main.indexOf('FlutterWindow window(');
    expect(fax, greaterThan(0));
    expect(window, greaterThan(fax));
    expect(main.indexOf('return code;', fax), inExclusiveRange(fax, window), reason: 'the fax window process goes on');
  });

  test('Linux: one view, so one engine, in each process', () {
    expect(makers('linux/runner', 'fl_view_new('), {'my_application.cc': 1});
    expect(makers('linux/runner', 'fl_engine_new'), isEmpty);
  });

  test('macOS: the fax window process makes its own engine and returns before the main window makes one', () {
    expect(makers('macos/Runner', RegExp(r'FlutterViewController\(')), {'MainFlutterWindow.swift': 2});
    expect(makers('macos/Runner', RegExp(r'FlutterEngine\(')), isEmpty);
    final swift = read('macos/Runner/MainFlutterWindow.swift');
    final fax = swift.indexOf('awakeAsFaxWindow()');
    final main = swift.indexOf('let flutterViewController = FlutterViewController()');
    expect(fax, greaterThan(0));
    expect(swift.indexOf('return', fax), inExclusiveRange(fax, main), reason: 'the fax window process goes on');
  });
}
