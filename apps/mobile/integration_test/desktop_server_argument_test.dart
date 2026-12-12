// The runner hands `--server=` of the start to the app (#529): run with
// `flutter drive -a --server=https://pbx.fernhill.example` by
// tool/ci_desktop_smoke.sh on Linux.
import 'package:flutter_test/flutter_test.dart';
import 'package:integration_test/integration_test.dart';
import 'package:neopbx/core/platform/desktop_links.dart';

void main() {
  IntegrationTestWidgetsFlutterBinding.ensureInitialized();

  testWidgets('the server of the command line reaches the app', (tester) async {
    expect(await PlatformDesktopLinks().startServer(), 'https://pbx.fernhill.example');
  });
}
