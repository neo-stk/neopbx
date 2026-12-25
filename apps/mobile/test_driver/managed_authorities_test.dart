// The authorities of a device management (docs/mobile.md, Certificates) on an
// emulator with a device owner: one in Android's store of added authorities
// does not count, one in the app's managed configuration does, from the next
// connection on, until it is gone.
//
//   flutter drive --driver=test_driver/managed_authorities_test.dart \
//     --target=test_driver/managed_authorities.dart
import 'dart:convert';
import 'dart:io';

import 'package:flutter_driver/flutter_driver.dart';

const _app = 'org.neopbx.app';

Future<String> _shell(List<String> args) async {
  final r = await Process.run('adb', ['shell', ...args]);
  return '${r.stdout}${r.stderr}'.trim();
}

Future<String> _owner(String what, [String pem = '']) => _shell([
  'am', 'broadcast', '-n', '$_app/.DebugManagementReceiver', '--es', 'do', what, //
  if (pem.isNotEmpty) ...['--es', 'pem', base64.encode(utf8.encode(pem))],
]);

Future<void> main() async {
  final dir = Directory.systemTemp.createTempSync('neopbx-managed');
  final made = await Process.run('bash', ['packages/sip_core/native/test/trust-ca.sh', dir.path]);
  if (made.exitCode != 0) throw StateError('${made.stderr}');
  String pem(String name) => File('${dir.path}/$name.pem').readAsStringSync();

  final driver = await FlutterDriver.connect();
  Future<String> ask(List<String> message) =>
      driver.requestData(jsonEncode(message), timeout: const Duration(seconds: 60));
  Future<void> expect(String what, String server, String want) async {
    var got = '';
    // A change reaches the app as a broadcast
    for (var i = 0; i < 40 && got != want; i++) {
      if (i > 0) await Future<void>.delayed(const Duration(milliseconds: 500));
      got = await ask(['connect', server]);
    }
    if (got != want) throw StateError('$what: $got, want $want\n${await ask(['notes'])}');
    stdout.writeln('ok: $what ($got)');
  }

  try {
    for (final name in ['server', 'wrong-name', 'expired']) {
      await ask(['serve', name, pem(name)]);
    }
    await expect('an authority nobody entered', 'server', 'authority refused');
    final made = await _shell(['dpm', 'set-device-owner', '$_app/.DebugDeviceOwner']);
    if (!made.contains('Success')) throw StateError('no device owner: $made');
    final installed = await _owner('install', pem('ca'));
    if (!installed.contains('result=1')) throw StateError('not installed: $installed');
    await Future<void>.delayed(const Duration(seconds: 2));
    await expect("one in Android's store of added authorities", 'server', 'authority refused');
    await _owner('enter', '${pem('ca')}\n${pem('server')}');
    await expect('one in the managed configuration', 'server', 'ok ok');
    await expect('its certificate for another address', 'wrong-name', 'name refused');
    await expect('its certificate from 2020', 'expired', 'expired refused');
    final notes = await ask(['notes']);
    if (!notes.contains('certificate 1 trusted') || !notes.contains('certificate 2 ignored: not the certificate')) {
      throw StateError('the diagnostics say: $notes');
    }
    stdout.writeln('ok: the diagnostics say\n$notes');
    await _owner('end');
    await expect('taken out of the managed configuration', 'server', 'authority refused');
  } finally {
    await _owner('end');
    await driver.close();
    dir.deleteSync(recursive: true);
  }
}
