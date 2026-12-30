import 'dart:async';
import 'dart:io';
import 'dart:math';

import 'package:dbus/dbus.dart';
import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart';
import 'package:flutter/widgets.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../app/providers.dart';
import '../../core/platform/desktop_platform.dart';
import '../../core/platform/windows_registry.dart';
import '../calls/call_providers.dart';
import '../calls/call_state.dart';
import '../chat/chat_notifications.dart';
import 'desktop_integration.dart';
import 'strip/strip_state.dart';

/// Shows the app's messages with the computer's own notifications: chat, voicemail and
/// faxes (#3442). One stands for each conversation; a later message takes its place.
abstract interface class SystemMessages {
  /// [discreet] is what a system may show in place of the text where it hides it.
  Future<void> show({
    required String systemId,
    required String conversationId,
    required String title,
    required String body,
    required String discreet,
  });

  Future<void> close({required String systemId, required String conversationId});

  Future<void> closeSystem(String systemId);

  /// Whether the computer is locked: then no text goes on its screen.
  Future<bool> locked();

  /// A click on one, once [activation] allows the window to come forward (Linux).
  Stream<({String systemId, String conversationId, String? activation})> get clicks;

  Future<void> dispose();
}

/// Whether somebody can see the screen. A phone's app is not in front while the phone is
/// locked; a computer's may stay in front below the locked screen.
class ScreenLock {
  const ScreenLock();

  Future<bool> locked() async => false;

  /// Ends with true once the screen is not locked, and with false once [wanted] says that
  /// nobody needs to know any longer.
  Future<bool> unlocked(bool Function() wanted) async => true;
}

/// [ChatLocalNotifier] on a computer: which words the notification has, and what a
/// click does.
class DesktopChatNotifier implements ChatLocalNotifier, ScreenLock {
  DesktopChatNotifier(
    this._system, {
    required Future<void> Function(String? activation) bringForward,
    this._noCallRings,
  }) {
    _clicks = _system.clicks.listen((click) async {
      await bringForward(click.activation);
      open(click.systemId, click.conversationId);
    });
  }

  final SystemMessages _system;

  /// Null while no call rings, else ends once none does. The window of a ringing call stands where Windows shows a
  /// notification, and that one would cover Answer and Decline.
  final Future<void>? Function()? _noCallRings;

  /// What waits for that: the newest message of each conversation.
  final _held = <(String, String), Object>{};
  late final StreamSubscription<void> _clicks;
  final _actions = StreamController<ChatNotificationAction>.broadcast();

  /// The person clicked the notification of a conversation.
  void open(String systemId, String conversationId) {
    if (!_actions.isClosed) {
      _actions.add(ChatNotificationAction.open(systemId: systemId, conversationId: conversationId));
    }
  }

  @override
  Future<bool> locked() => _system.locked();

  final _waiting = <({bool Function() wanted, Completer<bool> answer})>[];

  /// No system tells all desktops' lockers alike, so it asks every two seconds: once for
  /// everybody who waits, and only while somebody does.
  @override
  Future<bool> unlocked(bool Function() wanted) {
    final answer = Completer<bool>();
    _waiting.add((wanted: wanted, answer: answer));
    if (_waiting.length == 1) unawaited(_awaitUnlock());
    return answer.future;
  }

  Future<void> _awaitUnlock() async {
    while (true) {
      _waiting.removeWhere((w) {
        final over = _actions.isClosed || !w.wanted();
        if (over) w.answer.complete(false);
        return over;
      });
      if (_waiting.isEmpty) return;
      if (!await locked()) break;
      await Future<void>.delayed(const Duration(seconds: 2));
    }
    final free = [..._waiting];
    _waiting.clear();
    for (final w in free) {
      w.answer.complete(true);
    }
  }

  @override
  Stream<ChatNotificationAction> get actions => _actions.stream;

  @override
  Future<void> initialize({required String channelName, required String replyLabel, required String replyHint}) async {}

  @override
  Future<void> showMessage(ChatLocalNotification notification) async {
    final conversation = (notification.systemId, notification.conversationId);
    _held.remove(conversation);
    final quiet = _noCallRings?.call();
    if (quiet == null) return _show(notification);
    final mine = _held[conversation] = Object();
    unawaited(
      quiet.then((_) async {
        // Else it was read meanwhile, or a newer one waits
        if (!identical(_held[conversation], mine) || _actions.isClosed) return;
        _held.remove(conversation);
        await _show(notification);
      }),
    );
  }

  Future<void> _show(ChatLocalNotification notification) async {
    final hidden = notification.hidePreview || await _system.locked();
    // The system already names the app beside every notification
    final (title, body) = hidden
        ? (notification.publicBody, '')
        : notification.title == 'NeoPBX'
        ? (notification.body, '')
        : (notification.title, notification.body);
    await _system.show(
      systemId: notification.systemId,
      conversationId: notification.conversationId,
      title: _short(title),
      body: _short(body),
      discreet: notification.publicBody,
    );
  }

  /// More does not fit any system's notification.
  static String _short(String text) =>
      text.characters.length <= 300 ? text : '${text.characters.take(300).toString().trimRight()}…';

  @override
  Future<void> cancelConversation({required String systemId, required String conversationId}) {
    _held.remove((systemId, conversationId));
    return _system.close(systemId: systemId, conversationId: conversationId);
  }

  @override
  Future<void> cancelSystem(String systemId) {
    _held.removeWhere((conversation, _) => conversation.$1 == systemId);
    return _system.closeSystem(systemId);
  }

  @override
  Future<void> actionDone(ChatNotificationAction action) async {}

  @override
  Future<void> dispose() async {
    await _clicks.cancel();
    await _system.dispose();
    await _actions.close();
  }
}

/// Linux: the freedesktop notification service (GNOME, KDE and the daemons of the other
/// desktops). It knows a notification by a number of its own.
class LinuxSystemMessages implements SystemMessages {
  LinuxSystemMessages({DBusClient Function()? session, DBusClient Function()? system})
    : _newSession = session ?? DBusClient.session,
      _newSystem = system ?? DBusClient.system;

  static const _service = 'org.freedesktop.Notifications';

  final DBusClient Function() _newSession;
  final DBusClient Function() _newSystem;
  DBusClient? _session;
  DBusRemoteObject? _object;
  bool _markup = false;
  final _subscriptions = <StreamSubscription<DBusSignal>>[];
  final _ids = <(String, String), int>{};
  final _tokens = <int, String>{};
  final _clicks = StreamController<({String systemId, String conversationId, String? activation})>.broadcast();

  // One after the other: a close waits for the number of the one just sent.
  Future<void> _turn = Future.value();
  Future<void> _inTurn(Future<void> Function() step) => _turn = _turn.then((_) => step()).catchError((Object _) {
    // No notification service: the tray and the badge count anyway
  });

  Future<DBusRemoteObject> _connect() async {
    if (_object case final known?) return known;
    final client = _session ??= _newSession();
    final object = DBusRemoteObject(client, name: _service, path: DBusObjectPath('/org/freedesktop/Notifications'));
    final capabilities = await object.callMethod(_service, 'GetCapabilities', [], replySignature: DBusSignature('as'));
    _markup = capabilities.returnValues[0].asStringArray().contains('body-markup');
    void on(String name, String signature, void Function(int id, List<DBusValue> values) handle) => _subscriptions.add(
      DBusRemoteObjectSignalStream(
        object: object,
        interface: _service,
        name: name,
        signature: DBusSignature(signature),
      ).listen((signal) => handle(signal.values[0].asUint32(), signal.values)),
    );
    on('ActivationToken', 'us', (id, values) => _tokens[id] = values[1].asString());
    on('ActionInvoked', 'us', (id, values) {
      final token = _tokens.remove(id);
      final key = _ids.entries.where((e) => e.value == id).firstOrNull?.key;
      if (key == null || values[1].asString() != 'default') return;
      _clicks.add((systemId: key.$1, conversationId: key.$2, activation: token));
    });
    on('NotificationClosed', 'uu', (id, _) => _ids.removeWhere((_, shown) => shown == id));
    return _object = object;
  }

  @override
  Future<void> show({
    required String systemId,
    required String conversationId,
    required String title,
    required String body,
    required String discreet,
  }) => _inTurn(() async {
    final object = await _connect();
    final key = (systemId, conversationId);
    final answer = await object.callMethod(_service, 'Notify', [
      const DBusString('NeoPBX'),
      DBusUint32(_ids[key] ?? 0),
      const DBusString(DesktopIntegration.desktopId),
      DBusString(title),
      DBusString(_markup ? _escaped(body) : body),
      // The click on the notification itself: its name shows nowhere
      DBusArray.string(['default', '']),
      DBusDict.stringVariant({
        'category': const DBusString('im.received'),
        'desktop-entry': const DBusString(DesktopIntegration.desktopId),
        'urgency': const DBusByte(1),
      }),
      const DBusInt32(-1),
    ], replySignature: DBusSignature('u'));
    _ids[key] = answer.returnValues[0].asUint32();
  });

  /// A message is text: what looks like markup in it is shown as it is.
  static String _escaped(String text) => text.replaceAll('&', '&amp;').replaceAll('<', '&lt;').replaceAll('>', '&gt;');

  @override
  Future<void> close({required String systemId, required String conversationId}) =>
      _inTurn(() => _close((systemId, conversationId)));

  @override
  Future<void> closeSystem(String systemId) => _inTurn(() async {
    for (final key in _ids.keys.where((k) => k.$1 == systemId).toList()) {
      await _close(key);
    }
  });

  Future<void> _close((String, String) key) async {
    final id = _ids.remove(key);
    if (id == null) return;
    await (await _connect()).callMethod(_service, 'CloseNotification', [
      DBusUint32(id),
    ], replySignature: DBusSignature(''));
  }

  /// The login manager knows for GNOME, KDE and others; the rest say it themselves.
  @override
  Future<bool> locked() async {
    final system = _newSystem();
    try {
      final hint = await DBusRemoteObject(
        system,
        name: 'org.freedesktop.login1',
        path: DBusObjectPath('/org/freedesktop/login1/session/auto'),
      ).getProperty('org.freedesktop.login1.Session', 'LockedHint', signature: DBusSignature('b')).timeout(_patience);
      if (hint.asBoolean()) return true;
    } on Object {
      // Another system without it
    } finally {
      unawaited(system.close());
    }
    final session = _session ??= _newSession();
    for (final (name, path) in const [
      ('org.freedesktop.ScreenSaver', '/org/freedesktop/ScreenSaver'),
      ('org.cinnamon.ScreenSaver', '/org/cinnamon/ScreenSaver'),
      ('org.mate.ScreenSaver', '/org/mate/ScreenSaver'),
    ]) {
      try {
        final active = await DBusRemoteObject(
          session,
          name: name,
          path: DBusObjectPath(path),
        ).callMethod(name, 'GetActive', [], replySignature: DBusSignature('b')).timeout(_patience);
        if (active.returnValues[0].asBoolean()) return true;
      } on Object {
        // Not this desktop
      }
    }
    return false;
  }

  static const _patience = Duration(seconds: 1);

  @override
  Stream<({String systemId, String conversationId, String? activation})> get clicks => _clicks.stream;

  /// Nobody is left to take a click: they go with the app.
  @override
  Future<void> dispose() async {
    for (final key in _ids.keys.toList()) {
      await _inTurn(() => _close(key));
    }
    for (final subscription in _subscriptions) {
      await subscription.cancel();
    }
    await _clicks.close();
    await _session?.close();
  }
}

/// The runner's side on macOS (`CallNotificationsPlugin` in `AppDelegate.swift`) and on
/// Windows (`windows/runner/desktop_messages.cpp`).
class RunnerSystemMessages implements SystemMessages {
  RunnerSystemMessages([MethodChannel? channel]) : _channel = channel ?? defaultChannel {
    _channel.setMethodCallHandler((call) async {
      if (call.method == 'onClick') _onClick(call.arguments);
    });
    // One that started the app
    unawaited(_invoke<Object>('takeClick').then(_onClick));
  }

  static const defaultChannel = MethodChannel('org.neopbx.app/message_notifications');
  final MethodChannel _channel;
  final _clicks = StreamController<({String systemId, String conversationId, String? activation})>.broadcast();

  void _onClick(Object? arguments) {
    if (arguments case {'systemId': final String systemId, 'conversationId': final String conversationId}) {
      _clicks.add((systemId: systemId, conversationId: conversationId, activation: null));
    }
  }

  Future<T?> _invoke<T>(String method, [Map<String, Object?>? arguments]) async {
    try {
      return await _channel.invokeMethod<T>(method, arguments);
    } on MissingPluginException {
      return null; // A host without the runner
    } on PlatformException {
      return null; // The person allows no notifications
    }
  }

  @override
  Future<void> show({
    required String systemId,
    required String conversationId,
    required String title,
    required String body,
    required String discreet,
  }) => _invoke<void>('show', {
    'systemId': systemId,
    'conversationId': conversationId,
    'title': title,
    'body': body,
    'discreet': discreet,
  });

  @override
  Future<void> close({required String systemId, required String conversationId}) =>
      _invoke<void>('close', {'systemId': systemId, 'conversationId': conversationId});

  @override
  Future<void> closeSystem(String systemId) => _invoke<void>('closeSystem', {'systemId': systemId});

  @override
  Future<bool> locked() async => await _invoke<bool>('locked') ?? false;

  @override
  Stream<({String systemId, String conversationId, String? activation})> get clicks => _clicks.stream;

  @override
  Future<void> dispose() async {
    _channel.setMethodCallHandler(null);
    await _clicks.close();
  }
}

/// Windows: a toast, which opens the app's own link on a click. So it also works from the
/// notification centre, and once the app was closed.
class WindowsSystemMessages extends RunnerSystemMessages {
  WindowsSystemMessages({required this._linkKey, WindowsRegistry? registry, MethodChannel? channel, this._icon})
    : _registry = registry ?? windowsRegistry,
      super(channel);

  final WindowsRegistry _registry;
  final Future<String> Function() _linkKey;
  final String? _icon;
  bool _named = false;

  /// Windows shows a toast only for an app it knows by an id, with the name and the icon
  /// beside it. The uninstaller takes the entry out again (neopbx-server/winfiles).
  void _name() {
    if (_named) return;
    const key = 'Software\\Classes\\AppUserModelId\\${DesktopIntegration.desktopId}';
    try {
      _registry.writeString(RegistryHive.currentUser, key, 'DisplayName', 'NeoPBX');
      if (_icon case final icon?) _registry.writeString(RegistryHive.currentUser, key, 'IconUri', icon);
      _named = true;
    } on RegistryException {
      // Tried again with the next one
    }
  }

  @override
  Future<void> show({
    required String systemId,
    required String conversationId,
    required String title,
    required String body,
    required String discreet,
  }) async {
    _name();
    final link = messageLink(systemId, conversationId, await _linkKey());
    await _invoke<void>('show', {
      'group': systemId,
      'tag': conversationId,
      'xml': toastXml(title: title, body: body, link: link),
    });
  }

  @override
  Future<void> close({required String systemId, required String conversationId}) =>
      _invoke<void>('close', {'group': systemId, 'tag': conversationId});

  @override
  Future<void> closeSystem(String systemId) => _invoke<void>('close', {'group': systemId});

  static String toastXml({required String title, required String body, required String link}) =>
      '<toast activationType="protocol" launch="${_xml(link)}"><visual><binding template="ToastGeneric">'
      '<text>${_xml(title)}</text>${body.isEmpty ? '' : '<text>${_xml(body)}</text>'}'
      '</binding></visual></toast>';

  static String _xml(String text) => text
      // No XML takes these, and one would lose the whole notification
      .replaceAll(RegExp('[\u0000-\u0008\u000b\u000c\u000e-\u001f\ufffe\uffff]'), '')
      .replaceAll('&', '&amp;')
      .replaceAll('<', '&lt;')
      .replaceAll('>', '&gt;')
      .replaceAll('"', '&quot;');
}

/// The app's own link to a conversation, or to Voicemail, Fax or Recent. [key] says that
/// the app made it.
String messageLink(String systemId, String conversationId, String key) =>
    'neopbx://message?system=${Uri.encodeQueryComponent(systemId)}'
    '&conversation=${Uri.encodeQueryComponent(conversationId)}&key=$key';

/// What the links in this install's notifications carry, kept in the app's own storage. A
/// link without it opens nothing.
final messageLinkKeyProvider = FutureProvider<String>((ref) async {
  const name = 'desktop.message_link_key';
  final preferences = ref.watch(preferencesProvider);
  final kept = await preferences.getString(name);
  if (kept != null && RegExp(r'^[0-9a-f]{32}$').hasMatch(kept)) return kept;
  final random = Random.secure();
  final key = [for (var i = 0; i < 16; i++) random.nextInt(256).toRadixString(16).padLeft(2, '0')].join();
  await preferences.setString(name, key);
  return key;
});

/// Whether a link carries [key], without telling by the time it takes how much of it fits.
bool isMessageLinkKey(String given, String key) {
  if (given.length != key.length) return false;
  var differs = 0;
  for (var i = 0; i < key.length; i++) {
    differs |= given.codeUnitAt(i) ^ key.codeUnitAt(i);
  }
  return differs == 0;
}

final screenLockProvider = Provider<ScreenLock>(
  (ref) => isDesktopPlatform ? ref.watch(desktopChatNotifierProvider) : const ScreenLock(),
);

final desktopSystemMessagesProvider = Provider<SystemMessages>(
  (ref) => switch (defaultTargetPlatform) {
    TargetPlatform.linux => LinuxSystemMessages(),
    // The installed app has the icon beside it (windows/runner/CMakeLists.txt)
    TargetPlatform.windows => WindowsSystemMessages(
      linkKey: () => ref.read(messageLinkKeyProvider.future),
      icon: '${File(Platform.resolvedExecutable).parent.path}\\data\\neopbx.ico',
    ),
    _ => RunnerSystemMessages(),
  },
);

/// The app's messages in the computer's own notifications.
final desktopChatNotifierProvider = Provider<DesktopChatNotifier>((ref) {
  final notifier = DesktopChatNotifier(
    ref.watch(desktopSystemMessagesProvider),
    bringForward: (activation) => ref.read(desktopWindowProvider).show(activation: activation),
    noCallRings: () => _untilNoCallRings(ref),
  );
  ref.onDispose(() => unawaited(notifier.dispose()));
  return notifier;
});

Future<void>? _untilNoCallRings(Ref ref) {
  bool rings(CallViewState? call) => call != null && (call.phase == CallPhase.incoming || call.waiting != null);
  if (!rings(ref.read(currentCallProvider).value)) return null;
  final over = Completer<void>();
  final calls = ref.listen(currentCallProvider, (_, call) {
    if (!rings(call.value) && !over.isCompleted) over.complete();
  });
  return over.future.whenComplete(calls.close);
}
