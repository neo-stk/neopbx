import 'dart:async';
import 'dart:io';

import 'package:dbus/dbus.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/features/desktop/keep_awake.dart';

/// systemd-logind as the app asks it: it hands out a descriptor per
/// inhibitor, here one of [file], once [answer] is done.
class _Logind extends DBusObject {
  _Logind(this.file) : super(DBusObjectPath('/org/freedesktop/login1'));

  final File file;
  var answer = Completer<void>();
  int asked = 0;

  @override
  Future<DBusMethodResponse> handleMethodCall(DBusMethodCall call) async {
    if (call.name != 'Inhibit') return DBusMethodErrorResponse.unknownMethod();
    asked++;
    await answer.future;
    return DBusMethodSuccessResponse([DBusUnixFd(ResourceHandle.fromFile(file.openSync()))]);
  }
}

void main() {
  test('Linux: a call that ends before logind answered lets the computer sleep again', () async {
    final dir = await Directory.systemTemp.createTemp('neopbx-awake');
    final server = DBusServer();
    final address = await server.listenAddress(DBusAddress.unix(path: '${dir.path}/bus'));
    final system = DBusClient(address);
    final logind = _Logind(File('${dir.path}/lock')..createSync());
    await system.requestName('org.freedesktop.login1');
    await system.registerObject(logind);
    final keep = LinuxKeepAwake(client: () => DBusClient(address));
    addTearDown(() async {
      await keep.close();
      await system.close();
      await server.close();
      await dir.delete(recursive: true);
    });

    final asking = keep.set(on: true);
    await keep.set(on: false);
    logind.answer.complete();
    await asking;
    expect(keep.held, isFalse);

    await keep.set(on: true);
    expect(keep.held, isTrue);
    expect(logind.asked, 2);
    await keep.set(on: false);
    expect(keep.held, isFalse);
  }, skip: Platform.isLinux ? false : 'logind is Linux only');
}
