import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/core/platform/browser_sign_in.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  // Android answers no_browser when no browser can open the page (#1422):
  // the confirmation says so instead of "cancelled or refused".
  test("the phone's no_browser is a NoBrowserException; other errors stay as they are", () async {
    final messenger = TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
    addTearDown(() => messenger.setMockMethodCallHandler(PlatformBrowserSignIn.channel, null));
    var code = 'no_browser';
    messenger.setMockMethodCallHandler(PlatformBrowserSignIn.channel, (call) async {
      throw PlatformException(code: code, message: 'none');
    });
    const browser = PlatformBrowserSignIn();
    final page = Uri.parse('https://pbx.fernhill.example/api/app/step-up/provider/browser?ticket=t');
    await expectLater(browser.authenticate(page), throwsA(isA<NoBrowserException>()));
    code = 'busy';
    await expectLater(browser.authenticate(page), throwsA(isA<PlatformException>()));
  });
}
