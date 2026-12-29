import 'dart:async';
import 'dart:io';

import 'package:dbus/dbus.dart';
import 'package:flutter/foundation.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/app/providers.dart';
import 'package:neopbx/core/platform/desktop_window.dart';
import 'package:neopbx/core/storage/stores.dart';
import 'package:neopbx/features/calls/call_providers.dart';
import 'package:neopbx/features/calls/call_samples.dart';
import 'package:neopbx/features/calls/call_state.dart';
import 'package:neopbx/features/desktop/call_notifications.dart';
import 'package:neopbx/features/desktop/strip/strip_state.dart';

/// A notification daemon on a private bus.
class _Daemon extends DBusObject {
  _Daemon() : super(DBusObjectPath('/org/freedesktop/Notifications'));

  final notified = <List<DBusValue>>[];
  final closed = <int>[];
  int _next = 7;

  /// Answers Notify only when [hold] completes, if set.
  Completer<void>? hold;

  @override
  Future<DBusMethodResponse> handleMethodCall(DBusMethodCall call) async {
    switch (call.name) {
      case 'Notify':
        notified.add(call.values);
        await hold?.future;
        return DBusMethodSuccessResponse([DBusUint32(_next++)]);
      case 'CloseNotification':
        closed.add(call.values[0].asUint32());
        return DBusMethodSuccessResponse();
    }
    return DBusMethodErrorResponse.unknownMethod();
  }
}

class _Notifier implements CallNotifier {
  final shown = <String>[];
  int closes = 0;
  final _actions = StreamController<CallNotificationAction>.broadcast();

  void act(CallNotificationAction a) => _actions.add(a);

  @override
  Future<void> showIncoming({
    required String title,
    required String body,
    required String answer,
    required String decline,
  }) async => shown.add('$title|$body|$answer|$decline');

  @override
  Future<void> close() async => closes++;

  @override
  Stream<CallNotificationAction> get actions => _actions.stream;
}

/// A system that says only when [asked] completes whether the window is there,
/// and which screens it has when [screensAsked] does.
class _Window extends FixedDesktopWindow {
  Completer<bool>? asked;
  Completer<List<ScreenInfo>>? screensAsked;

  @override
  Future<List<ScreenInfo>> screens() => screensAsked?.future ?? super.screens();

  @override
  Future<bool> visible() => asked?.future ?? super.visible();
}

class _Calls implements CallStateSource {
  final _changes = StreamController<CallViewState?>.broadcast();
  final done = <String>[];

  @override
  CallViewState? current;

  void set(CallViewState? c) {
    current = c;
    _changes.add(c);
  }

  @override
  Stream<CallViewState?> get changes => _changes.stream;

  @override
  CallActions get actions => _Recorded(done);

  @override
  bool get microphoneAllowed => true;
}

/// Records Answer and Decline; the rest does nothing.
class _Recorded implements CallActions {
  _Recorded(this.done);

  final List<String> done;

  @override
  void answer() => done.add('answer');

  @override
  void decline() => done.add('decline');

  @override
  dynamic noSuchMethod(Invocation invocation) => null;
}

void main() {
  group('LinuxCallNotifier', () {
    late Directory dir;
    late DBusServer server;
    late DBusClient daemonClient;
    late _Daemon daemon;
    late LinuxCallNotifier notifier;

    setUp(() async {
      dir = await Directory.systemTemp.createTemp('neopbx-notify');
      server = DBusServer();
      final address = await server.listenAddress(DBusAddress.unix(path: '${dir.path}/bus'));
      daemonClient = DBusClient(address);
      await daemonClient.requestName('org.freedesktop.Notifications');
      daemon = _Daemon();
      await daemonClient.registerObject(daemon);
      notifier = LinuxCallNotifier(client: () => DBusClient(address));
    });

    tearDown(() async {
      await notifier.dispose();
      await daemonClient.close();
      await server.close();
      await dir.delete(recursive: true);
    });

    test('shows the call with Answer and Decline until it closes, and passes the click on', () async {
      final actions = <CallNotificationAction>[];
      notifier.actions.listen(actions.add);
      await notifier.showIncoming(title: 'Lea Brandt', body: '202', answer: 'Answer', decline: 'Decline');
      final n = daemon.notified.single;
      expect(n[3].asString(), 'Lea Brandt');
      expect(n[5].asStringArray(), ['answer', 'Answer', 'decline', 'Decline']);
      expect(n[6].asStringVariantDict()['urgency'], const DBusByte(2), reason: 'it stays until the call goes');

      await daemon.emitSignal('org.freedesktop.Notifications', 'ActionInvoked', [
        const DBusUint32(7),
        const DBusString('answer'),
      ]);
      // Another notification's click is not ours.
      await daemon.emitSignal('org.freedesktop.Notifications', 'ActionInvoked', [
        const DBusUint32(99),
        const DBusString('decline'),
      ]);
      await Future<void>.delayed(const Duration(milliseconds: 50));
      expect(actions, [CallNotificationAction.answer]);

      await notifier.close();
      expect(daemon.closed, [7]);
    });

    test('a second call gets a notification of its own, and a click on the first one\'s is dropped', () async {
      final actions = <CallNotificationAction>[];
      notifier.actions.listen(actions.add);
      await notifier.showIncoming(title: 'Lea Brandt', body: '202', answer: 'Answer', decline: 'Decline');
      await notifier.showIncoming(title: 'Jonas Weber', body: '203', answer: 'Answer', decline: 'Decline');
      expect(daemon.closed, [7], reason: 'the first caller\'s notification goes');
      expect(daemon.notified.last[1].asUint32(), 0, reason: 'posted new, not in place of the first');
      await daemon.emitSignal('org.freedesktop.Notifications', 'ActionInvoked', [
        const DBusUint32(7),
        const DBusString('answer'),
      ]);
      await Future<void>.delayed(const Duration(milliseconds: 50));
      expect(actions, isEmpty, reason: 'a click on the first caller\'s notification answers nobody');
    });

    test('a close sent while the notification is still being posted closes it', () async {
      daemon.hold = Completer<void>();
      final showing = notifier.showIncoming(title: 'Lea Brandt', body: '202', answer: 'Answer', decline: 'Decline');
      await Future<void>.delayed(const Duration(milliseconds: 20));
      // The caller gave up before the service answered.
      final closing = notifier.close();
      daemon.hold!.complete();
      await showing;
      await closing;
      expect(daemon.closed, [7], reason: 'no notification of a call that is gone stays behind');
    });
  });

  group('callNotificationsProvider', () {
    late _Calls calls;
    late _Notifier notifier;
    late bool inFront;
    late StreamController<bool> frontChanges;
    late ProviderContainer container;
    late _Window window;

    setUp(() async {
      debugDefaultTargetPlatformOverride = TargetPlatform.linux;
      calls = _Calls();
      notifier = _Notifier();
      inFront = false;
      window = _Window();
      frontChanges = StreamController<bool>.broadcast();
      container = ProviderContainer(
        overrides: [
          secretStoreProvider.overrideWithValue(MemorySecretStore()),
          preferencesProvider.overrideWithValue(MemoryPreferencesStore()),
          callStateSourceProvider.overrideWithValue(calls),
          callNotifierProvider.overrideWithValue(notifier),
          appInFrontProvider.overrideWithValue(() => inFront),
          desktopWindowProvider.overrideWithValue(window),
          appFrontChangesProvider.overrideWithValue(frontChanges.stream),
        ],
      );
      container.listen(callNotificationsProvider, (_, _) {});
      container.listen(currentCallProvider, (_, _) {});
      // The call stream starts listening on the next turn.
      await Future<void>.delayed(const Duration(milliseconds: 10));
    });

    tearDown(() {
      container.dispose();
      unawaited(frontChanges.close());
      debugDefaultTargetPlatformOverride = null;
    });

    for (final visible in [false, true]) {
      test('a call over before the system says whether the window is there brings up nothing '
          '(${visible ? 'behind others' : 'in the tray'})', () async {
        container.listen(incomingPopupProvider, (_, _) {});
        final asked = window.asked = Completer<bool>();
        calls.set(CallSamples.incoming);
        await pumpEventQueue();
        calls.set(null);
        await pumpEventQueue();
        asked.complete(visible);
        await pumpEventQueue();
        expect(notifier.shown, isEmpty);
        expect(container.read(stripProvider).popup, isFalse);
        expect(window.events, isEmpty);
      });
    }

    test('a call that rings again at once is shown once', () async {
      final asked = window.asked = Completer<bool>();
      calls.set(CallSamples.incoming);
      await pumpEventQueue();
      calls.set(null);
      await pumpEventQueue();
      calls.set(CallSamples.incoming);
      await pumpEventQueue();
      asked.complete(true);
      await pumpEventQueue();
      expect(notifier.shown, hasLength(1));
    });

    test('the window in the tray stays up for a call that rings as the one before ends', () async {
      container.listen(incomingPopupProvider, (_, _) {});
      window.shown = false;
      calls.set(CallSamples.incoming);
      await pumpEventQueue();
      expect(container.read(stripProvider).popup, isTrue);
      final asked = window.screensAsked = Completer<List<ScreenInfo>>();
      calls.set(null);
      await pumpEventQueue();
      calls.set(CallSamples.incoming);
      await pumpEventQueue();
      asked.complete(const []);
      await pumpEventQueue();
      expect(container.read(stripProvider).popup, isTrue);
      expect(window.events, ['popup 360x104']);
    });

    test('a call ringing while the app is not in front is shown, and closed once answered', () async {
      calls.set(CallSamples.incoming);
      await Future<void>.delayed(const Duration(milliseconds: 10));
      expect(notifier.shown.single, startsWith('Nordlicht Bäckerei|+49 30 23125 417'));
      notifier.act(CallNotificationAction.answer);
      await Future<void>.delayed(const Duration(milliseconds: 10));
      expect(calls.done, ['answer']);
      calls.set(CallSamples.active);
      await Future<void>.delayed(const Duration(milliseconds: 10));
      expect(notifier.closes, 1);
    });

    test('with the app in front the strip shows the call and nothing else does', () async {
      inFront = true;
      calls.set(CallSamples.incoming);
      await Future<void>.delayed(const Duration(milliseconds: 10));
      expect(notifier.shown, isEmpty);
    });

    test(
      'a call that rang with the window in front is shown once the person turns away, and goes when it is back (#1290)',
      () async {
        inFront = true;
        calls.set(CallSamples.incoming);
        await Future<void>.delayed(const Duration(milliseconds: 10));
        expect(notifier.shown, isEmpty, reason: 'in front, the window shows the call');
        inFront = false;
        frontChanges.add(false);
        await Future<void>.delayed(const Duration(milliseconds: 10));
        expect(notifier.shown.single, startsWith('Nordlicht Bäckerei|+49 30 23125 417'));
        notifier.act(CallNotificationAction.answer);
        await Future<void>.delayed(const Duration(milliseconds: 10));
        expect(calls.done, ['answer'], reason: 'Answer answers the call it names');
        // Another ringing call, then the window comes back: the notification goes.
        calls.set(
          const CallViewState(
            party: CallParty(name: 'Lea Brandt', number: '202'),
            phase: CallPhase.incoming,
          ),
        );
        await Future<void>.delayed(const Duration(milliseconds: 10));
        final closes = notifier.closes;
        inFront = true;
        frontChanges.add(true);
        await Future<void>.delayed(const Duration(milliseconds: 10));
        expect(notifier.closes, closes + 1);
      },
    );

    test('when another call rings in place of the first, the notification names it, and Answer answers it', () async {
      calls.set(CallSamples.incoming);
      await Future<void>.delayed(const Duration(milliseconds: 10));
      // The first caller gives up while a second rings.
      calls.set(
        const CallViewState(
          party: CallParty(name: 'Lea Brandt', number: '202'),
          phase: CallPhase.incoming,
        ),
      );
      await Future<void>.delayed(const Duration(milliseconds: 10));
      expect(notifier.shown, hasLength(2));
      expect(notifier.shown.last, startsWith('Lea Brandt|202'));
      notifier.act(CallNotificationAction.answer);
      await Future<void>.delayed(const Duration(milliseconds: 10));
      expect(calls.done, ['answer']);
    });

    test('a notification still up when the app came to the front is replaced when another call rings', () async {
      calls.set(CallSamples.incoming);
      await Future<void>.delayed(const Duration(milliseconds: 10));
      inFront = true;
      calls.set(
        const CallViewState(
          party: CallParty(name: 'Lea Brandt', number: '202'),
          phase: CallPhase.incoming,
        ),
      );
      await Future<void>.delayed(const Duration(milliseconds: 10));
      expect(notifier.shown.last, startsWith('Lea Brandt|202'), reason: 'it never names a caller who gave up');
    });

    test('a click that comes before the notification names the call ringing now does nothing', () async {
      calls.set(CallSamples.incoming);
      await Future<void>.delayed(const Duration(milliseconds: 10));
      // The first caller gave up while a second rings; the click on the
      // notification that still names the first arrives before it is
      // replaced.
      calls.current = const CallViewState(
        party: CallParty(name: 'Lea Brandt', number: '202'),
        phase: CallPhase.incoming,
      );
      notifier.act(CallNotificationAction.answer);
      await Future<void>.delayed(const Duration(milliseconds: 10));
      expect(calls.done, isEmpty, reason: 'Answer never answers a call the notification does not name');
    });

    test('a click on a notification the call outran does nothing', () async {
      calls.set(CallSamples.incoming);
      await Future<void>.delayed(const Duration(milliseconds: 10));
      calls.set(null);
      await Future<void>.delayed(const Duration(milliseconds: 10));
      notifier.act(CallNotificationAction.answer);
      notifier.act(CallNotificationAction.decline);
      await Future<void>.delayed(const Duration(milliseconds: 10));
      expect(calls.done, isEmpty);
    });

    test('in the tray the incoming-call window shows the call, not a notification', () async {
      window.shown = false;
      calls.set(CallSamples.incoming);
      await Future<void>.delayed(const Duration(milliseconds: 10));
      expect(notifier.shown, isEmpty);
    });

    test('Decline from the notification declines the call', () async {
      calls.set(CallSamples.incoming);
      await Future<void>.delayed(const Duration(milliseconds: 10));
      notifier.act(CallNotificationAction.decline);
      await Future<void>.delayed(const Duration(milliseconds: 10));
      expect(calls.done, ['decline']);
      calls.set(null);
      await Future<void>.delayed(const Duration(milliseconds: 10));
      expect(notifier.closes, 1);
    });
  });
}
