// Android's camera permission for a photo (chat photos and fax scans) on an
// emulator, as a person meets it: refused for good, refused once when
// asked, allowed when asked, allowed before; and Share PDF of a fax opening
// the share sheet. The host sets the permission
// with adb and answers Android's question by tapping its button; the app
// side (camera_permission.dart) takes the photo through the real channel.
//
//   flutter drive --driver=test_driver/camera_permission_test.dart \
//     --target=test_driver/camera_permission.dart
import 'dart:async';
import 'dart:io';

import 'package:flutter_driver/flutter_driver.dart';

const _app = 'org.neopbx.app';
const _camera = 'android.permission.CAMERA';
const _question = 'com.android.permissioncontroller';

Future<String> _shell(List<String> args) async {
  final r = await Process.run('adb', ['shell', ...args]);
  return '${r.stdout}';
}

/// The screen as Android's accessibility sees it, '' when it cannot be read.
/// The dump fails while the screen does not go idle (a camera's live
/// preview), and then leaves the last screen's file behind: it is removed
/// first, so a step never reads an earlier step's screen (#1572).
Future<String> _screen() async {
  for (var i = 0; i < 3; i++) {
    await _shell(['rm', '-f', '/sdcard/neopbx-ui.xml']);
    await _shell(['uiautomator', 'dump', '/sdcard/neopbx-ui.xml']);
    final ui = await _shell(['cat', '/sdcard/neopbx-ui.xml']);
    if (ui.contains('<hierarchy')) return ui;
    await Future<void>.delayed(const Duration(milliseconds: 500));
  }
  return '';
}

/// The question Android asks on screen, by its sentence, '' for none. The
/// camera app asks its own on its first start ("Allow Camera to ..."), so
/// only a question that names NeoPBX is about this app.
String _questionOn(String ui) =>
    RegExp('resource-id="${RegExp.escape('$_question:id/permission_message')}"').hasMatch(ui)
    ? RegExp(r'text="([^"]*)"[^>]*resource-id="[^"]*permission_message"').firstMatch(ui)?.group(1) ??
          RegExp(r'resource-id="[^"]*permission_message"[^>]*text="([^"]*)"').firstMatch(ui)?.group(1) ??
          ''
    : '';

bool _asksForNeoPbx(String ui) => _questionOn(ui).contains('NeoPBX');

/// Taps the first of these buttons of NeoPBX's permission question once it
/// shows, and gives back the screen it tapped on
Future<String> _tap(List<String> ids) async {
  final end = DateTime.now().add(const Duration(seconds: 40));
  while (DateTime.now().isBefore(end)) {
    final ui = await _screen();
    // A slow emulator can show "System UI isn't responding" over the question: wait
    if (await _tapId(ui, 'android:id/aerr_wait')) continue;
    for (final id in ids) {
      if (_asksForNeoPbx(ui) && await _tapId(ui, id)) return ui;
    }
    await Future<void>.delayed(const Duration(milliseconds: 500));
  }
  throw StateError('Android did not ask for the camera (${ids.join(', ')})');
}

/// Taps the button with this id when the screen has it
Future<bool> _tapId(String ui, String id) async {
  final m = RegExp('resource-id="${RegExp.escape(id)}"[^>]*bounds="\\[(\\d+),(\\d+)\\]\\[(\\d+),(\\d+)\\]"')
      .firstMatch(ui);
  if (m == null) return false;
  final x = (int.parse(m[1]!) + int.parse(m[3]!)) ~/ 2;
  final y = (int.parse(m[2]!) + int.parse(m[4]!)) ~/ 2;
  await _shell(['input', 'tap', '$x', '$y']);
  return true;
}

/// The activity in front: the phone's camera app once the photo starts
Future<String> _front() async {
  final out = await _shell(['dumpsys', 'activity', 'activities']);
  return RegExp(r'(?:mResumedActivity|topResumedActivity)[^\n]*').firstMatch(out)?.group(0) ?? '';
}

/// Answers Allow until the camera app is in front: a tap while the question
/// still comes up can go nowhere on a slow emulator
Future<void> _allowUntilCamera() async {
  final end = DateTime.now().add(const Duration(seconds: 60));
  while (DateTime.now().isBefore(end)) {
    if (_isCamera(await _front())) return;
    final ui = await _screen();
    if (!await _tapId(ui, 'android:id/aerr_wait')) {
      for (final id in [
        '$_question:id/permission_allow_foreground_only_button',
        '$_question:id/permission_allow_button',
        '$_question:id/permission_allow_one_time_button',
      ]) {
        if (await _tapId(ui, id)) break;
      }
    }
    await Future<void>.delayed(const Duration(seconds: 1));
  }
  throw StateError('the camera app did not open: ${await _front()}');
}

bool _isCamera(String front) => front.isNotEmpty && !front.contains('$_app/') && !front.contains(_question);

/// Leaves the camera app without a photo. A Back press does not always
/// close it (a first-run screen or a dialog can take it, and the photo's
/// answer then never comes, #1572), so the camera app is stopped: Android
/// hands the photo back as cancelled. Ends with the app in front again.
Future<void> _leaveCamera() async {
  final front = await _front();
  final pkg = RegExp(r' u\d+ ([A-Za-z0-9_.]+)/').firstMatch(front)?.group(1);
  if (pkg != null && pkg != _app && !pkg.contains('permissioncontroller')) {
    await _shell(['am', 'force-stop', pkg]);
  }
  final end = DateTime.now().add(const Duration(seconds: 30));
  while (DateTime.now().isBefore(end)) {
    if ((await _front()).contains('$_app/')) return;
    await Future<void>.delayed(const Duration(milliseconds: 500));
  }
  throw StateError('the app did not come back from the camera: ${await _front()}');
}

/// A request to the app that must answer in time: a step that hangs fails
/// and keeps its picture instead of blocking the run (requestData's own
/// timeout does not end a request)
Future<T> _within<T>(Future<T> answer, String what) =>
    answer.timeout(const Duration(seconds: 90), onTimeout: () => throw StateError('no answer to $what in 90 s'));

/// The screen into build/screenshots/ (CI keeps them) when a step fails
Future<void> _shot(String name) async {
  final r = await Process.run('adb', ['exec-out', 'screencap', '-p'], stdoutEncoding: null);
  final file = File('build/screenshots/$name.png');
  await file.parent.create(recursive: true);
  await file.writeAsBytes(r.stdout as List<int>);
}

/// Waits for the camera app with the permission already given: a question
/// for NeoPBX fails the step; the camera app's own first-start question is
/// answered so it can come up
Future<void> _cameraAppOpens() async {
  final end = DateTime.now().add(const Duration(seconds: 40));
  while (DateTime.now().isBefore(end)) {
    final front = await _front();
    if (_isCamera(front)) return;
    if (front.contains(_question)) {
      final ui = await _screen();
      if (_asksForNeoPbx(ui)) throw StateError('NeoPBX was asked for the camera again: ${_questionOn(ui)}');
      for (final id in [
        '$_question:id/permission_allow_foreground_only_button',
        '$_question:id/permission_allow_button',
      ]) {
        if (await _tapId(ui, id)) break;
      }
    }
    await Future<void>.delayed(const Duration(milliseconds: 500));
  }
  throw StateError('the camera app did not open: ${await _front()}');
}

void _expect(Object? actual, bool Function(Object?) ok, String want) {
  if (!ok(actual)) throw StateError('expected $want, got $actual');
}

Future<void> main() async {
  final driver = await FlutterDriver.connect();
  Future<String> takePhoto() => _within(driver.requestData('takePhoto'), 'takePhoto');
  final steps = <String, Future<void> Function()>{
    'refused for good: nothing is asked, and the photo says the camera is off': () async {
      await _shell(['pm', 'revoke', _app, _camera]);
      await _shell(['pm', 'set-permission-flags', _app, _camera, 'user-fixed']);
      final got = await takePhoto();
      _expect(got, (v) => v == 'camera_denied:for_good', 'camera_denied:for_good');
    },
    'refused once when asked: the photo says the camera is off': () async {
      await _shell(['pm', 'clear-permission-flags', _app, _camera, 'user-fixed', 'user-set']);
      final answer = takePhoto();
      final asked = await _tap(['$_question:id/permission_deny_button']);
      // The question names the app: what "allowed before" relies on to tell it from the camera app's own
      _expect(_questionOn(asked), (v) => '$v'.contains('NeoPBX'), 'a question naming NeoPBX');
      _expect(await answer, (v) => v == 'camera_denied:once', 'camera_denied:once');
    },
    'allowed when asked: the phone camera app opens': () async {
      await _shell(['pm', 'clear-permission-flags', _app, _camera, 'user-fixed', 'user-set']);
      final answer = takePhoto();
      await _allowUntilCamera();
      await _leaveCamera();
      _expect(await answer, (v) => v == 'no_photo', 'no_photo');
    },
    'allowed before: the phone camera app opens without a question': () async {
      await _shell(['pm', 'grant', _app, _camera]);
      final answer = takePhoto();
      await _cameraAppOpens();
      // No question for NeoPBX: _cameraAppOpens fails at once on one in front; once the camera app is
      // up, the screen is read again (it may be unreadable under the live preview, then '')
      final ui = await _screen();
      _expect(_questionOn(ui), (v) => !'$v'.contains('NeoPBX'), 'no question for NeoPBX');
      await _leaveCamera();
      _expect(await answer, (v) => v == 'no_photo', 'no_photo');
    },
  };
  steps['Share PDF opens the share sheet with apps that send the file, not a viewer (#1525)'] = () async {
    _expect(await _within(driver.requestData('sharePdf'), 'sharePdf'), (v) => v == 'shared', 'shared');
    // Bluetooth and Nearby Share take a file to send (ACTION_SEND) but do not open one to view
    bool sends(String ui) => ui.contains('text="Bluetooth"') || ui.contains('text="Nearby Share"');
    final end = DateTime.now().add(const Duration(seconds: 30));
    var ui = '';
    while (DateTime.now().isBefore(end) && !sends(ui)) {
      ui = await _screen();
      if (await _tapId(ui, 'android:id/aerr_wait')) ui = '';
    }
    final texts = RegExp(r'text="([^"]+)"').allMatches(ui).map((m) => m[1]).toSet().join(' | ');
    _expect(texts, (_) => sends(ui), 'the share sheet (Bluetooth, Nearby Share)');
    _expect(ui.contains('Open with'), (v) => v == false, 'no "Open with"');
    await _shell(['input', 'keyevent', 'KEYCODE_BACK']);
  };
  var failed = 0;
  for (final (i, MapEntry(key: name, value: step)) in steps.entries.indexed) {
    try {
      await step();
      stdout.writeln('ok: $name');
    } on Object catch (e) {
      failed++;
      stdout.writeln('FAILED: $name: $e');
      await _shot('camera-permission-step-${i + 1}');
      // Back to the app for the next step: out of a camera app, then of anything else
      if (_isCamera(await _front())) await _leaveCamera().catchError((_) {});
      for (var n = 0; n < 3 && !(await _front()).contains('$_app/'); n++) {
        await _shell(['input', 'keyevent', 'KEYCODE_BACK']);
        await Future<void>.delayed(const Duration(seconds: 1));
      }
    }
  }
  await driver.close();
  exit(failed == 0 ? 0 : 1);
}
