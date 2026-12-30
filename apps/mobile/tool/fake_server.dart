// Runs the fake NeoPBX server (tool/src/fake_server.dart) on its own, for
// trying the app on an emulator without a real server:
//
//   dart run tool/fake_server.dart [--port 3399] [--host 0.0.0.0] [--app-sign-in] [--sip ws://127.0.0.1:3398/ws/sip]
//   flutter run --dart-define=NEOPBX_ALLOW_HTTP=true   # then add http://10.0.2.2:3399
//
// Every account of tool/src/fake_server.dart signs in with the password it
// prints; e2e_second_factor then takes the code it prints.
import 'dart:io';

import 'src/fake_server.dart';
import 'src/paths.dart';

Future<void> main(List<String> args) async {
  String? value(String name) {
    final i = args.indexOf(name);
    return i >= 0 && i + 1 < args.length ? args[i + 1] : null;
  }

  final server = FakeNeoPbx(
    goldenDir: goldenCasesDir,
    appSignIn: args.contains('--app-sign-in'),
    sipSocket: switch (value('--sip')) {
      final sip? => Uri.parse(sip),
      null => null,
    },
  );
  final address = await server.start(
    port: int.parse(value('--port') ?? '3399'),
    host: InternetAddress(value('--host') ?? '127.0.0.1'),
  );
  stdout
    ..writeln('fake NeoPBX at $address')
    ..writeln('accounts: ${FakeNeoPbx.accounts.map((a) => a.username).join(', ')}')
    ..writeln('password: ${server.password}, code: ${server.totpCode}');
}
