import 'dart:async';
import 'dart:io';

import 'package:dbus/dbus.dart';
import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/features/calls/call_providers.dart';
import 'package:neopbx/features/calls/call_state.dart';
import 'package:neopbx/features/desktop/headset/headset_buttons.dart';

/// A headset's buttons on a computer (#1482).

const _mpris = 'org.mpris.MediaPlayer2.neopbx';
const _player = 'org.mpris.MediaPlayer2.Player';

class _PlayerClient extends DBusClient {
  _PlayerClient(super.address, this.desktop);

  final DBusClient desktop;
  bool? playerPresentAtClose;

  @override
  Future<void> close() async {
    try {
      playerPresentAtClose = await desktop.nameHasOwner(_mpris);
    } finally {
      await super.close();
    }
  }
}

class _Buttons implements HeadsetButtons {
  final active = <bool>[];
  final _pressed = StreamController<HeadsetButton>.broadcast();

  void press(HeadsetButton b) => _pressed.add(b);

  @override
  Future<void> setActive(bool on) async => active.add(on);

  @override
  Stream<HeadsetButton> get pressed => _pressed.stream;
}

class _Calls implements CallStateSource {
  _Calls(this.current);

  @override
  CallViewState? current;
  final _changes = StreamController<CallViewState?>.broadcast();
  final done = <String>[];

  void set(CallViewState? call) {
    current = call;
    _changes.add(call);
  }

  @override
  Stream<CallViewState?> get changes => _changes.stream;

  @override
  CallActions get actions => _Recorded(done);

  @override
  bool get microphoneAllowed => true;
}

class _Recorded implements CallActions {
  _Recorded(this.done);

  final List<String> done;

  @override
  void answer() => done.add('answer');

  @override
  void decline() => done.add('decline');

  @override
  void hangUp() => done.add('hangUp');

  @override
  void setMuted(bool muted) => done.add('muted $muted');

  @override
  dynamic noSuchMethod(Invocation invocation) => null;
}

const _party = CallParty(name: 'Nordlicht Bäckerei', number: '+49 30 23125 417');

CallViewState _call(CallPhase phase, {bool muted = false, bool microphoneMissing = false}) =>
    CallViewState(party: _party, phase: phase, muted: muted, microphoneMissing: microphoneMissing);

Future<void> _settle() => Future<void>.delayed(const Duration(milliseconds: 20));

void main() {
  group('the buttons follow the call', () {
    setUp(() => debugDefaultTargetPlatformOverride = TargetPlatform.linux);
    tearDown(() => debugDefaultTargetPlatformOverride = null);

    ({ProviderContainer c, _Buttons buttons, _Calls calls}) start([CallViewState? call]) {
      final buttons = _Buttons();
      final calls = _Calls(call);
      final c = ProviderContainer(
        overrides: [
          headsetButtonsProvider.overrideWithValue(buttons),
          callStateSourceProvider.overrideWithValue(calls),
        ],
      );
      addTearDown(c.dispose);
      c.listen(headsetProvider, (_, _) {});
      return (c: c, buttons: buttons, calls: calls);
    }

    test('taken while a call rings or runs, given back after', () async {
      final (:c, :buttons, :calls) = start();
      await _settle();
      expect(buttons.active, [false], reason: 'no call: the music player has them');
      calls.set(_call(CallPhase.incoming));
      await _settle();
      calls.set(_call(CallPhase.active));
      await _settle();
      expect(buttons.active, [false, true], reason: 'once per change');
      calls.set(_call(CallPhase.moved));
      await _settle();
      calls.set(null);
      await _settle();
      expect(buttons.active, [false, true, false]);
      calls.set(_call(CallPhase.outgoing));
      await _settle();
      c.dispose();
      expect(buttons.active, [false, true, false, true, false], reason: 'given back when the app ends');
    });

    test('the call button answers a ringing call and hangs up a running one; stop declines', () async {
      final (c: _, :buttons, :calls) = start(_call(CallPhase.incoming));
      await _settle();
      buttons.press(HeadsetButton.call);
      await _settle();
      calls.set(_call(CallPhase.active));
      buttons.press(HeadsetButton.call);
      await _settle();
      calls.set(_call(CallPhase.incoming));
      buttons.press(HeadsetButton.hangUp);
      await _settle();
      calls.set(_call(CallPhase.held));
      buttons.press(HeadsetButton.hangUp);
      await _settle();
      expect(calls.done, ['answer', 'hangUp', 'decline', 'hangUp']);
    });

    test('with no call, a press that still reaches the app does nothing', () async {
      final (:c, :buttons, :calls) = start();
      await _settle();
      expect(buttons.active, [false], reason: 'the buttons are the music player\'s');
      for (final b in HeadsetButton.values) {
        buttons.press(b);
      }
      await _settle();
      expect(calls.done, isEmpty);
      // A call that just ended, still on screen as moved: nothing either.
      calls.set(_call(CallPhase.moved));
      for (final b in HeadsetButton.values) {
        buttons.press(b);
      }
      await _settle();
      expect(calls.done, isEmpty);
      c.dispose();
    });

    test('the microphone button mutes and unmutes a running call, and nothing without a microphone', () async {
      final (c: _, :buttons, :calls) = start(_call(CallPhase.active));
      await _settle();
      buttons.press(HeadsetButton.mute);
      await _settle();
      calls.set(_call(CallPhase.active, muted: true));
      buttons.press(HeadsetButton.mute);
      await _settle();
      calls.set(_call(CallPhase.active, microphoneMissing: true));
      buttons.press(HeadsetButton.mute);
      await _settle();
      calls.set(_call(CallPhase.incoming));
      buttons.press(HeadsetButton.mute);
      await _settle();
      calls.set(null);
      buttons.press(HeadsetButton.call);
      await _settle();
      expect(calls.done, ['muted true', 'muted false']);
    });
  });

  group('Windows and macOS: the runner\'s channel', () {
    TestWidgetsFlutterBinding.ensureInitialized();
    // The name the runners use (desktop_headset.cpp, HeadsetPlugin).
    const channel = MethodChannel('org.neopbx.app/headset');

    tearDown(() {
      TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(channel, null);
    });

    test('setActive goes to the runner, and its presses come back', () async {
      final calls = <MethodCall>[];
      TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(channel, (call) async {
        calls.add(call);
        return null;
      });
      final buttons = PlatformHeadsetButtons();
      final pressed = <HeadsetButton>[];
      final sub = buttons.pressed.listen(pressed.add);
      addTearDown(sub.cancel);

      await buttons.setActive(true);
      await buttons.setActive(false);
      expect([for (final c in calls) '${c.method} ${c.arguments}'], ['setActive true', 'setActive false']);

      Future<void> fromRunner(String button) async {
        final data = const StandardMethodCodec().encodeMethodCall(MethodCall('onPressed', button));
        await TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.handlePlatformMessage(
          channel.name,
          data,
          (_) {},
        );
      }

      await fromRunner('call');
      await fromRunner('mute');
      await fromRunner('hangUp');
      await fromRunner('volumeUp');
      await _settle();
      expect(pressed, [HeadsetButton.call, HeadsetButton.mute, HeadsetButton.hangUp]);
    });
  });

  group('Linux: a media player on the session bus (MPRIS)', () {
    late Directory dir;
    late DBusServer server;
    late DBusAddress address;
    late DBusClient desktop;

    setUp(() async {
      dir = await Directory.systemTemp.createTemp('neopbx-headset');
      server = DBusServer();
      address = await server.listenAddress(DBusAddress.unix(path: '${dir.path}/bus'));
      desktop = DBusClient(address);
    });

    tearDown(() async {
      await desktop.close();
      await server.close();
      await dir.delete(recursive: true);
    });

    Future<bool> there() => desktop.nameHasOwner(_mpris);

    test('releases the player name before disconnecting from the bus', () async {
      final client = _PlayerClient(address, desktop);
      final buttons = LinuxHeadsetButtons(client: () => client);
      await buttons.setActive(true);
      expect(await there(), isTrue);
      await buttons.setActive(false);
      expect(client.playerPresentAtClose, isFalse);
    });

    test('is a player only during a call, and its play/pause and stop are the buttons', () async {
      final buttons = LinuxHeadsetButtons(client: () => DBusClient(address));
      final pressed = <HeadsetButton>[];
      final sub = buttons.pressed.listen(pressed.add);
      addTearDown(sub.cancel);

      expect(await there(), isFalse);
      await buttons.setActive(true);
      await buttons.setActive(true);
      expect(await there(), isTrue);

      // What the desktop's media keys do: look at the player, then press.
      final player = DBusRemoteObject(desktop, name: _mpris, path: DBusObjectPath('/org/mpris/MediaPlayer2'));
      expect(
        await player.getProperty(_player, 'PlaybackStatus', signature: DBusSignature('s')),
        const DBusString('Playing'),
      );
      expect(
        await player.getProperty('org.mpris.MediaPlayer2', 'Identity', signature: DBusSignature('s')),
        const DBusString('NeoPBX'),
      );
      final all = await player.getAllProperties(_player);
      final title = (all['Metadata']! as DBusDict).children[const DBusString('xesam:title')];
      expect((title! as DBusVariant).value, const DBusString('NeoPBX'), reason: 'no caller on the lock screen');
      expect(all['CanPause'], const DBusBoolean(true));

      await player.callMethod(_player, 'PlayPause', const [], replySignature: DBusSignature(''));
      await player.callMethod(_player, 'Pause', const [], replySignature: DBusSignature(''));
      await player.callMethod(_player, 'Stop', const [], replySignature: DBusSignature(''));
      await player.callMethod(_player, 'Next', const [], replySignature: DBusSignature(''));
      await _settle();
      expect(pressed, [HeadsetButton.call, HeadsetButton.call, HeadsetButton.hangUp]);

      await buttons.setActive(false);
      expect(await there(), isFalse, reason: 'the music player has the keys again');
      await buttons.setActive(true);
      expect(await there(), isTrue, reason: 'the next call takes them again');
      await buttons.setActive(false);
    });
  });
}
