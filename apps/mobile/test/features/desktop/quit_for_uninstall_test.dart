import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/core/logging/app_log.dart';
import 'package:neopbx/core/platform/desktop_window.dart';
import 'package:neopbx/features/calls/call_providers.dart';
import 'package:neopbx/features/calls/call_samples.dart';
import 'package:neopbx/features/calls/call_state.dart';
import 'package:neopbx/features/desktop/strip/strip_state.dart';
import 'package:neopbx/features/desktop/tray/tray_providers.dart';
import 'package:neopbx/features/fax/fax_providers.dart';

import '../../support/slow_log.dart';

// The uninstaller's --quit (#2351): the app quits as Quit does and asks
// nothing, unless that would cut a call, a fax being sent or a hang-up that
// has not reached its server.
void main() {
  late FixedDesktopWindow window;

  Future<bool> askToQuit({CallViewState? call, _Calls? calls, int uploads = 0, _Hangups? hangups}) {
    window = FixedDesktopWindow();
    final container = ProviderContainer(
      overrides: [
        desktopWindowProvider.overrideWithValue(window),
        callStateSourceProvider.overrideWithValue(calls ?? _Calls(call)),
        faxUploadsProvider.overrideWith(() => _Uploads(uploads)),
        waitingHangupsProvider.overrideWithValue(hangups ?? _Hangups(waiting: false, goOut: true)),
      ],
    );
    addTearDown(container.dispose);
    return container.read(quitForUninstallProvider)();
  }

  test('with nothing going on the app quits', () async {
    expect(await askToQuit(), isTrue);
    expect(window.events, ['quit']);
  });

  test('during a call the app stays', () async {
    expect(await askToQuit(call: CallSamples.active), isFalse);
    expect(window.events, isEmpty);
  });

  test('a call that comes while the log is written keeps the app running', () async {
    final calls = _Calls(null);
    appLog = SlowLog(() => calls.current = CallSamples.active);
    addTearDown(() => appLog = null);
    expect(await askToQuit(calls: calls), isFalse);
    expect(window.events, isEmpty);
  });

  test('while a fax is being sent the app stays', () async {
    expect(await askToQuit(uploads: 1), isFalse);
    expect(window.events, isEmpty);
  });

  test('a hang-up that reaches its server in time lets the app quit', () async {
    final hangups = _Hangups(waiting: true, goOut: true);
    expect(await askToQuit(hangups: hangups), isTrue);
    expect(hangups.waited, const Duration(seconds: 5));
    expect(window.events, ['quit']);
  });

  test('a hang-up that has not reached its server keeps the app running', () async {
    expect(await askToQuit(hangups: _Hangups(waiting: true, goOut: false)), isFalse);
    expect(window.events, isEmpty);
  });
}

class _Calls implements CallStateSource {
  _Calls(this.current);

  @override
  CallViewState? current;

  @override
  Stream<CallViewState?> get changes => const Stream.empty();

  @override
  CallActions get actions => CallActions.none;

  @override
  bool get microphoneAllowed => true;
}

class _Uploads extends FaxUploads {
  _Uploads(this.count);

  final int count;

  @override
  int build() => count;
}

class _Hangups implements WaitingHangups {
  _Hangups({required this.waiting, required this.goOut});

  final bool waiting;
  final bool goOut;
  Duration? waited;

  @override
  bool get hasPendingHangups => waiting;

  @override
  Stream<bool> get pendingChanges => const Stream.empty();

  @override
  Future<bool> sendWaitingHangups(Duration limit) async {
    waited = limit;
    return goOut;
  }
}
