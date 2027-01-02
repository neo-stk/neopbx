import 'dart:async';

import 'package:dbus/dbus.dart';
import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart';
import 'package:flutter/widgets.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/platform/desktop_platform.dart';
import '../calls/call_providers.dart';
import '../calls/call_state.dart';
import '../push/push_providers.dart';
import '../settings/settings_providers.dart';
import 'strip/strip_state.dart';

/// What the person did with a call's notification.
enum CallNotificationAction { answer, decline }

/// The system's notification for a ringing call, with Answer and Decline.
abstract interface class CallNotifier {
  Future<void> showIncoming({
    required String title,
    required String body,
    required String answer,
    required String decline,
  });

  Future<void> close();

  Stream<CallNotificationAction> get actions;
}

/// No notifications: phones (the call system shows the call) and tests.
class NoCallNotifier implements CallNotifier {
  const NoCallNotifier();

  @override
  Future<void> showIncoming({
    required String title,
    required String body,
    required String answer,
    required String decline,
  }) async {}

  @override
  Future<void> close() async {}

  @override
  Stream<CallNotificationAction> get actions => const Stream.empty();
}

/// Linux: the freedesktop notification service over D-Bus (GNOME, KDE,
/// and the notification daemons of the other desktops).
class LinuxCallNotifier implements CallNotifier {
  LinuxCallNotifier({DBusClient Function()? client}) : _newClient = client ?? DBusClient.session;

  final DBusClient Function() _newClient;
  DBusClient? _client;
  DBusRemoteObject? _object;
  int _id = 0;
  final _actions = StreamController<CallNotificationAction>.broadcast();
  StreamSubscription<DBusSignal>? _sub;

  static const _iface = 'org.freedesktop.Notifications';

  DBusRemoteObject _service() {
    final existing = _object;
    if (existing != null) return existing;
    final client = _client = _newClient();
    final object = _object = DBusRemoteObject(
      client,
      name: _iface,
      path: DBusObjectPath('/org/freedesktop/Notifications'),
    );
    _sub =
        DBusRemoteObjectSignalStream(
          object: object,
          interface: _iface,
          name: 'ActionInvoked',
          signature: DBusSignature('us'),
        ).listen((signal) {
          if (signal.values[0].asUint32() != _id) return;
          switch (signal.values[1].asString()) {
            case 'answer':
              _actions.add(CallNotificationAction.answer);
            case 'decline':
              _actions.add(CallNotificationAction.decline);
          }
        });
    return object;
  }

  @override
  Future<void> showIncoming({
    required String title,
    required String body,
    required String answer,
    required String decline,
  }) => _inTurn(() async {
    // Each call gets a notification of its own instead of replacing the
    // one before: a click on the earlier caller's, still on its way, then
    // carries the old id and is dropped.
    await _closeNow();
    try {
      final r = await _service().callMethod(_iface, 'Notify', [
        const DBusString('NeoPBX'),
        const DBusUint32(0),
        const DBusString('org.neopbx.app'),
        DBusString(title),
        DBusString(body),
        DBusArray.string(['answer', answer, 'decline', decline]),
        DBusDict.stringVariant({
          // Critical: it stays until the call is answered or ends.
          'urgency': const DBusByte(2),
          'category': const DBusString('call.incoming'),
          'desktop-entry': const DBusString('org.neopbx.app'),
          'resident': const DBusBoolean(true),
        }),
        const DBusInt32(0),
      ], replySignature: DBusSignature('u'));
      _id = r.returnValues[0].asUint32();
    } on Object {
      // No notification service: the strip shows the call anyway.
    }
  });

  // One after the other: a close sent while the notification is still
  // being posted waits for its id, so a call that rang only briefly leaves
  // no notification behind.
  Future<void> _turn = Future.value();
  Future<void> _inTurn(Future<void> Function() step) => _turn = _turn.then((_) => step()).catchError((Object _) {});

  @override
  Future<void> close() => _inTurn(_closeNow);

  Future<void> _closeNow() async {
    if (_id == 0) return;
    final id = _id;
    _id = 0;
    try {
      await _service().callMethod(_iface, 'CloseNotification', [DBusUint32(id)], replySignature: DBusSignature(''));
    } on Object {
      // Gone already.
    }
  }

  @override
  Stream<CallNotificationAction> get actions => _actions.stream;

  Future<void> dispose() async {
    await _sub?.cancel();
    await _actions.close();
    await _client?.close();
  }
}

/// macOS: `UNUserNotificationCenter` with a call category whose actions are
/// Answer and Decline (`CallNotificationsPlugin` in `AppDelegate.swift`).
class MacCallNotifier implements CallNotifier {
  MacCallNotifier([MethodChannel? channel]) : _channel = channel ?? defaultChannel {
    _channel.setMethodCallHandler((call) async {
      if (call.method != 'onAction') return;
      switch (call.arguments) {
        case 'answer':
          _actions.add(CallNotificationAction.answer);
        case 'decline':
          _actions.add(CallNotificationAction.decline);
      }
    });
  }

  static const defaultChannel = MethodChannel('org.neopbx.app/call_notifications');
  final MethodChannel _channel;
  final _actions = StreamController<CallNotificationAction>.broadcast();

  @override
  Future<void> showIncoming({
    required String title,
    required String body,
    required String answer,
    required String decline,
  }) async {
    try {
      await _channel.invokeMethod<void>('showIncoming', {
        'title': title,
        'body': body,
        'answer': answer,
        'decline': decline,
      });
    } on MissingPluginException {
      // A host without the runner.
    }
  }

  @override
  Future<void> close() async {
    try {
      await _channel.invokeMethod<void>('close');
    } on MissingPluginException {
      // As above.
    }
  }

  @override
  Stream<CallNotificationAction> get actions => _actions.stream;
}

/// Windows: the taskbar button flashes while a call rings. The system's
/// notifications need the app's id on a Start menu shortcut, which the
/// installer makes; until then the strip and the flashing show the call.
class WindowsCallNotifier implements CallNotifier {
  const WindowsCallNotifier([MethodChannel? channel])
    : _channel = channel ?? const MethodChannel('org.neopbx.app/desktop_window');

  final MethodChannel _channel;

  @override
  Future<void> showIncoming({
    required String title,
    required String body,
    required String answer,
    required String decline,
  }) async {
    try {
      await _channel.invokeMethod<void>('flash');
    } on MissingPluginException {
      // A host without the runner.
    }
  }

  @override
  Future<void> close() async {
    try {
      await _channel.invokeMethod<void>('stopFlash');
    } on MissingPluginException {
      // As above.
    }
  }

  @override
  Stream<CallNotificationAction> get actions => const Stream.empty();
}

final callNotifierProvider = Provider<CallNotifier>((ref) {
  switch (defaultTargetPlatform) {
    case TargetPlatform.linux:
      final n = LinuxCallNotifier();
      ref.onDispose(() => unawaited(n.dispose()));
      return n;
    case TargetPlatform.macOS:
      return MacCallNotifier();
    case TargetPlatform.windows:
      return const WindowsCallNotifier();
    default:
      return const NoCallNotifier();
  }
});

/// Whether the app's window has the person's attention: then the strip
/// shows the call and no notification is needed.
final appInFrontProvider = Provider<bool Function()>(
  (ref) =>
      () => WidgetsBinding.instance.lifecycleState == AppLifecycleState.resumed,
);

/// Each time the app's window comes to the front (true) or leaves it
/// (false): another program takes the focus, the window is covered,
/// minimised or hidden in the tray (#1290).
final appFrontChangesProvider = Provider<Stream<bool>>((ref) {
  final changes = StreamController<bool>.broadcast();
  final listener = AppLifecycleListener(onStateChange: (state) => changes.add(state == AppLifecycleState.resumed));
  ref.onDispose(() {
    listener.dispose();
    unawaited(changes.close());
  });
  return changes.stream;
});

/// Shows the system's notification while a call rings and the app is not in
/// front, closes it when the call is answered or ends, and passes Answer and
/// Decline on to the call.
final callNotificationsProvider = Provider<void>((ref) {
  if (!isDesktopPlatform) return;
  final notifier = ref.watch(callNotifierProvider);
  // The ringing call the notification names, null while none shows. When
  // another call rings in its place (the first caller gave up, a second
  // rang meanwhile), the notification is replaced, so Answer always answers
  // the call it names.
  String? shownFor;
  var posts = 0;
  String? keyOf(CallViewState? c) =>
      c != null && c.phase == CallPhase.incoming ? '${c.party.number}|${c.party.name}|${c.line ?? ''}' : null;
  final sub = notifier.actions.listen((action) {
    final source = ref.read(callStateSourceProvider);
    // A click on a notification the call outran does nothing, and neither
    // does one on a notification that does not yet name the call ringing
    // now (the first caller gave up, a second rings, the replacement is
    // still on its way).
    final key = keyOf(source.current);
    if (key == null || key != shownFor) return;
    switch (action) {
      case CallNotificationAction.answer:
        source.actions.answer();
      case CallNotificationAction.decline:
        source.actions.decline();
    }
  });
  ref.onDispose(sub.cancel);
  void show(CallViewState call, String key) {
    shownFor = key;
    final post = ++posts;
    final l10n = pushL10n(ref.read(localeProvider).value);
    final party = call.party;
    final body = [
      if (party.number.isNotEmpty && party.number != party.name) party.number,
      if ((call.line ?? '').isNotEmpty) call.line!,
    ].join(', ');
    unawaited(() async {
      // Hidden in the tray, the small incoming-call window shows the call
      // instead (incomingPopupProvider).
      if (!await ref.read(desktopWindowProvider).visible()) return;
      // Over by now, on the screen of the app, or another one rings
      if (post != posts || shownFor != key) return;
      await notifier.showIncoming(
        title: party.name.isEmpty ? l10n.desktopIncomingTitle : party.name,
        body: body.isEmpty ? l10n.desktopIncomingTitle : body,
        answer: l10n.answer,
        decline: l10n.decline,
      );
    }());
  }

  ref.listen<CallViewState?>(currentCallProvider.select((c) => c.value), (prev, next) {
    final key = keyOf(next);
    if (next != null && key != null && key != shownFor && (shownFor != null || !ref.read(appInFrontProvider)())) {
      show(next, key);
    } else if (key == null && shownFor != null) {
      shownFor = null;
      unawaited(notifier.close());
    }
  });
  // A call that began ringing while the window was in front is shown once
  // the person turns to another program, and the notification goes when
  // the window comes back to the front, where the app shows the call.
  final front = ref.watch(appFrontChangesProvider).listen((inFront) {
    final call = ref.read(currentCallProvider).value;
    final key = keyOf(call);
    if (!inFront && call != null && key != null && key != shownFor) {
      show(call, key);
    } else if (inFront && shownFor != null) {
      shownFor = null;
      unawaited(notifier.close());
    }
  });
  ref.onDispose(front.cancel);
});
