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

  @override
  Future<DBusMethodResponse> handleMethodCall(DBusMethodCall call) async {
    switch (call.name) {
      case 'Notify':
        notified.add(call.values);
        return DBusMethodSuccessResponse([const DBusUint32(7)]);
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
  });

  group('callNotificationsProvider', () {
    late _Calls calls;
    late _Notifier notifier;
    late bool inFront;
    late ProviderContainer container;
    late FixedDesktopWindow window;

    setUp(() async {
      debugDefaultTargetPlatformOverride = TargetPlatform.linux;
      calls = _Calls();
      notifier = _Notifier();
      inFront = false;
      window = FixedDesktopWindow();
      container = ProviderContainer(
        overrides: [
          secretStoreProvider.overrideWithValue(MemorySecretStore()),
          preferencesProvider.overrideWithValue(MemoryPreferencesStore()),
          callStateSourceProvider.overrideWithValue(calls),
          callNotifierProvider.overrideWithValue(notifier),
          appInFrontProvider.overrideWithValue(() => inFront),
          desktopWindowProvider.overrideWithValue(window),
        ],
      );
      container.listen(callNotificationsProvider, (_, _) {});
      container.listen(currentCallProvider, (_, _) {});
      // The call stream starts listening on the next turn.
      await Future<void>.delayed(const Duration(milliseconds: 10));
    });

    tearDown(() {
      container.dispose();
      debugDefaultTargetPlatformOverride = null;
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
