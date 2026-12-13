import 'dart:async';

import 'package:dbus/dbus.dart';
import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../../core/platform/desktop_platform.dart';
import '../../calls/call_providers.dart';
import '../../calls/call_state.dart';

/// A headset's buttons as the system reports them.
enum HeadsetButton {
  /// The call button (play/pause on most headsets): answers a ringing
  /// call, hangs up a running one.
  call,

  /// Stop: declines or hangs up.
  hangUp,

  /// The microphone button.
  mute,
}

/// A headset's buttons, taken only while a call rings or runs: the rest of
/// the time they belong to the music player.
abstract interface class HeadsetButtons {
  /// Takes the buttons with [active], gives them back without.
  Future<void> setActive(bool active);

  Stream<HeadsetButton> get pressed;
}

/// None: phones (Telecom and CallKit take the buttons there) and tests.
class NoHeadsetButtons implements HeadsetButtons {
  const NoHeadsetButtons();

  @override
  Future<void> setActive(bool active) async {}

  @override
  Stream<HeadsetButton> get pressed => const Stream.empty();
}

/// `org.neopbx.app/headset` in the runners: `WM_APPCOMMAND` and the shell
/// hook's `HSHELL_APPCOMMAND` on Windows (`windows/runner/desktop_headset.cpp`),
/// `MPRemoteCommandCenter` on macOS (`HeadsetPlugin`).
class PlatformHeadsetButtons implements HeadsetButtons {
  PlatformHeadsetButtons([MethodChannel? channel]) : _channel = channel ?? defaultChannel {
    _channel.setMethodCallHandler((call) async {
      if (call.method != 'onPressed') return;
      final button = HeadsetButton.values.where((b) => b.name == call.arguments).firstOrNull;
      if (button != null) _pressed.add(button);
    });
  }

  static const defaultChannel = MethodChannel('org.neopbx.app/headset');
  final MethodChannel _channel;
  final _pressed = StreamController<HeadsetButton>.broadcast();

  @override
  Future<void> setActive(bool active) async {
    try {
      await _channel.invokeMethod<void>('setActive', active);
    } on MissingPluginException {
      // A runner without it.
    }
  }

  @override
  Stream<HeadsetButton> get pressed => _pressed.stream;
}

const _mprisName = 'org.mpris.MediaPlayer2.neopbx';
const _rootInterface = 'org.mpris.MediaPlayer2';
const _playerInterface = 'org.mpris.MediaPlayer2.Player';

/// Linux: a media player on the session bus (MPRIS) while a call rings or
/// runs. GNOME and KDE send the media keys, and so a headset's call
/// button, to the player that came last.
class LinuxHeadsetButtons implements HeadsetButtons {
  LinuxHeadsetButtons({DBusClient Function()? client}) : _newClient = client ?? DBusClient.session;

  final DBusClient Function() _newClient;
  // Lives as long as the app.
  // ignore: close_sinks
  final _pressed = StreamController<HeadsetButton>.broadcast();
  DBusClient? _client;
  Future<void> _queue = Future.value();

  @override
  Stream<HeadsetButton> get pressed => _pressed.stream;

  @override
  Future<void> setActive(bool active) => _queue = _queue.then((_) => _set(active)).catchError((Object _) {});

  Future<void> _set(bool active) async {
    if (active == (_client != null)) return;
    if (!active) {
      final client = _client!;
      _client = null;
      try {
        await client.releaseName(_mprisName);
      } finally {
        await client.close();
      }
      return;
    }
    final client = _newClient();
    try {
      await client.registerObject(_Player(_pressed.add));
      await client.requestName(_mprisName, flags: {DBusRequestNameFlag.doNotQueue});
      _client = client;
    } on Object {
      await client.close();
    }
  }
}

class _Player extends DBusObject {
  _Player(this._press) : super(DBusObjectPath('/org/mpris/MediaPlayer2'));

  final void Function(HeadsetButton) _press;

  // A call, not a song: the panel shows the app's name and no caller (it
  // can be on the lock screen).
  static final Map<String, DBusValue> _root = {
    'CanQuit': const DBusBoolean(false),
    'CanRaise': const DBusBoolean(false),
    'HasTrackList': const DBusBoolean(false),
    'Identity': const DBusString('NeoPBX'),
    'SupportedUriSchemes': DBusArray.string(const []),
    'SupportedMimeTypes': DBusArray.string(const []),
  };

  static final Map<String, DBusValue> _player = {
    'PlaybackStatus': const DBusString('Playing'),
    'Rate': const DBusDouble(1),
    'MinimumRate': const DBusDouble(1),
    'MaximumRate': const DBusDouble(1),
    'Volume': const DBusDouble(1),
    'Position': const DBusInt64(0),
    'Metadata': DBusDict.stringVariant({
      'mpris:trackid': DBusObjectPath('/org/neopbx/call'),
      'xesam:title': const DBusString('NeoPBX'),
    }),
    'CanGoNext': const DBusBoolean(false),
    'CanGoPrevious': const DBusBoolean(false),
    'CanPlay': const DBusBoolean(true),
    'CanPause': const DBusBoolean(true),
    'CanSeek': const DBusBoolean(false),
    'CanControl': const DBusBoolean(true),
  };

  Map<String, DBusValue>? _of(String interface) => switch (interface) {
    _rootInterface => _root,
    _playerInterface => _player,
    _ => null,
  };

  @override
  Future<DBusMethodResponse> getProperty(String interface, String name) async {
    final v = _of(interface)?[name];
    return v == null ? DBusMethodErrorResponse.unknownProperty() : DBusGetPropertyResponse(v);
  }

  @override
  Future<DBusMethodResponse> getAllProperties(String interface) async =>
      DBusGetAllPropertiesResponse(_of(interface) ?? const {});

  @override
  Future<DBusMethodResponse> setProperty(String interface, String name, DBusValue value) async =>
      DBusMethodErrorResponse.propertyReadOnly();

  @override
  Future<DBusMethodResponse> handleMethodCall(DBusMethodCall call) async {
    if (call.interface == _rootInterface && (call.name == 'Raise' || call.name == 'Quit')) {
      return DBusMethodSuccessResponse();
    }
    if (call.interface != _playerInterface) return DBusMethodErrorResponse.unknownInterface();
    switch (call.name) {
      case 'PlayPause':
      case 'Play':
      case 'Pause':
        _press(HeadsetButton.call);
        return DBusMethodSuccessResponse();
      case 'Stop':
        _press(HeadsetButton.hangUp);
        return DBusMethodSuccessResponse();
      case 'Next':
      case 'Previous':
      case 'Seek':
      case 'SetPosition':
      case 'OpenUri':
        return DBusMethodSuccessResponse();
    }
    return DBusMethodErrorResponse.unknownMethod();
  }
}

final headsetButtonsProvider = Provider<HeadsetButtons>((ref) {
  if (!isDesktopPlatform) return const NoHeadsetButtons();
  return defaultTargetPlatform == TargetPlatform.linux ? LinuxHeadsetButtons() : PlatformHeadsetButtons();
});

/// Takes the headset's buttons while a call rings or runs and does what
/// each one says (#1482).
final headsetProvider = Provider<void>((ref) {
  if (!isDesktopPlatform) return;
  final buttons = ref.watch(headsetButtonsProvider);
  final source = ref.watch(callStateSourceProvider);
  bool? active;
  void follow(CallViewState? call) {
    final next = call != null && call.phase != CallPhase.moved;
    if (next == active) return;
    active = next;
    unawaited(buttons.setActive(next));
  }

  follow(source.current);
  final changes = source.changes.listen(follow);
  final presses = buttons.pressed.listen((button) => headsetAct(source, button));
  ref.onDispose(() {
    unawaited(changes.cancel());
    unawaited(presses.cancel());
    if (active ?? false) unawaited(buttons.setActive(false));
  });
});

/// What [button] does to the call there is.
@visibleForTesting
void headsetAct(CallStateSource source, HeadsetButton button) {
  final call = source.current;
  if (call == null) return;
  final actions = source.actions;
  final ringing = call.phase == CallPhase.incoming;
  switch (button) {
    case HeadsetButton.call:
      if (ringing) {
        actions.answer();
      } else if (call.phase != CallPhase.moved) {
        actions.hangUp();
      }
    case HeadsetButton.hangUp:
      if (ringing) {
        actions.decline();
      } else if (call.phase != CallPhase.moved) {
        actions.hangUp();
      }
    case HeadsetButton.mute:
      // Nothing to mute without a microphone.
      if (call.phase == CallPhase.active && !call.microphoneMissing) actions.setMuted(!call.muted);
  }
}
