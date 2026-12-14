import 'dart:isolate';
import 'dart:ui' show AppExitResponse, IsolateNameServer;

import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:neopbx/core/platform/desktop_window.dart';
import 'package:neopbx/features/desktop/fax_printer/fax_popup.dart';

// macOS asks the engine started last whether the app may quit, which is the
// fax window's once it exists. Both ends must hand that question to the main
// app's own quit handshake.
const _popupPort = 'org.neopbx.app/fax-popup';
const _exitPort = 'org.neopbx.app/fax-popup/exit';

Future<int> _ask(SendPort port) async {
  final reply = ReceivePort();
  port.send(reply.sendPort);
  try {
    return await reply.first as int;
  } finally {
    reply.close();
  }
}

void main() {
  test('the main app answers a quit request that reached the fax window', () async {
    TestWidgetsFlutterBinding.ensureInitialized();
    final listener = AppLifecycleListener(onExitRequested: () async => AppExitResponse.cancel);
    addTearDown(listener.dispose);
    final popup = FaxPopupWindow(FixedDesktopWindow());
    await popup.open((_) {});
    addTearDown(popup.close);
    expect(await _ask(IsolateNameServer.lookupPortByName(_exitPort)!), AppExitResponse.cancel.index);
  });

  testWidgets('the fax window hands a quit request to the main app', (tester) async {
    final parent = ReceivePort();
    final main = ReceivePort();
    addTearDown(() {
      parent.close();
      main.close();
      IsolateNameServer.removePortNameMapping(_popupPort);
      IsolateNameServer.removePortNameMapping(_exitPort);
    });
    IsolateNameServer.removePortNameMapping(_exitPort);
    IsolateNameServer.registerPortWithName(parent.sendPort, _popupPort);
    IsolateNameServer.registerPortWithName(main.sendPort, _exitPort);
    var asked = 0;
    main.listen((reply) {
      asked++;
      (reply as SendPort).send(AppExitResponse.cancel.index);
    });
    expect(runFaxPopup(), isTrue);
    final answer = await tester.runAsync(() => tester.binding.handleRequestAppExit());
    expect(asked, 1);
    expect(answer, AppExitResponse.cancel);
  });
}
