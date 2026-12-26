import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart';

import 'commands.dart';
import 'distraction.dart';
import 'messages.g.dart';
import 'models.dart';
import 'screens.dart';
import 'state.dart';
import 'strings.dart';
import 'wire_codec.dart';

/// The texts of a language, from the phone app's language files.
typedef CarStringsResolver = CarStrings Function(String languageCode);

/// The phone app's side of the car: it hands over what the car shows
/// ([update]) and hears what the driver asks for ([commands],
/// [callRequests]).
abstract interface class CarBridge {
  /// Rows and buttons tapped on the car's screen, as commands. Only ids the
  /// car was given in the model it shows come through.
  Stream<CarCommand> get commands;

  /// Calls asked for by voice (Siri, Google Assistant) or a call intent.
  Stream<CarCallRequest> get callRequests;

  Stream<CarDrivingState> get drivingState;
  CarDrivingState get currentDrivingState;

  /// Connects to the platform and drains requests that came before.
  Future<void> start({CarStringsResolver? strings});

  /// What the car shows now. Bursts are pushed at most once a
  /// [CarBridge.coalesceWindow]; locking, signing out and the call changing
  /// are pushed at once.
  void update(CarState state);

  /// Pushes the last state now (tests and shutdown).
  Future<void> flush();

  /// People the voice assistant may call.
  Future<void> donateContacts(List<CarVoiceContact> contacts);

  Future<CarCapabilities> getCapabilities();

  Future<void> dispose();
}

/// [CarBridge] over the Pigeon channels to Android Auto and CarPlay.
class PlatformCarBridge implements CarBridge {
  PlatformCarBridge({
    CarHostApi? hostApi,
    BinaryMessenger? binaryMessenger,
    this._registerFlutterApi = true,
    this.coalesceWindow = const Duration(seconds: 1),
    this.callWait = const Duration(seconds: 5),
  }) : _hostApi = hostApi ?? CarHostApi(binaryMessenger: binaryMessenger),
       _binaryMessenger = binaryMessenger;

  final CarHostApi _hostApi;
  final BinaryMessenger? _binaryMessenger;
  final bool _registerFlutterApi;

  /// The least time between two pushes of a busy model (#740): Android Auto
  /// throttles an app that refreshes its templates in quick succession.
  final Duration coalesceWindow;

  /// How long a voice call that arrived before the app knew its phone
  /// systems waits for them.
  final Duration callWait;

  final _commands = StreamController<CarCommand>.broadcast();
  final _calls = StreamController<CarCallRequest>.broadcast();
  final _driving = StreamController<CarDrivingState>.broadcast();

  CarStringsResolver _strings = CarStrings.builtIn;
  CarDrivingState _drivingState = CarDrivingState.disconnected;
  CarState? _state;
  final List<CarCallRequest> _heldCalls = <CarCallRequest>[];
  Timer? _heldTimer;
  CarModel? _pushed;
  Set<String> _allowedActions = const <String>{};
  DateTime? _lastPushAt;
  Timer? _timer;
  int _revision = 0;
  bool _started = false;
  bool _flutterApiSet = false;
  bool _disposed = false;
  Future<void> _pushing = Future<void>.value();

  @override
  Stream<CarCommand> get commands => _commands.stream;

  @override
  Stream<CarCallRequest> get callRequests => _calls.stream;

  @override
  Stream<CarDrivingState> get drivingState => _driving.stream;

  @override
  CarDrivingState get currentDrivingState => _drivingState;

  /// The model the car shows now.
  @visibleForTesting
  CarModel? get pushedModel => _pushed;

  @override
  Future<void> start({CarStringsResolver? strings}) async {
    _check();
    if (strings != null) _strings = strings;
    if (_started) return;
    _started = true;
    if (_registerFlutterApi && !_flutterApiSet) {
      CarFlutterApi.setUp(_Receiver(this), binaryMessenger: _binaryMessenger);
      _flutterApiSet = true;
    }
    _drivingState = fromWireDrivingState(await _hostApi.getDrivingState());
    if (_state != null) await flush();
    for (final r in await _hostApi.takePendingCallRequests()) {
      handleCallRequest(r);
    }
    for (final a in await _hostApi.takePendingActions()) {
      handleAction(a);
    }
  }

  @override
  void update(CarState state) {
    if (_disposed) return;
    final previous = _state;
    _state = state;
    _releaseHeldCalls(state);
    if (!_started) return;
    if (previous == null || _urgent(previous, state)) {
      unawaited(flush());
      return;
    }
    final last = _lastPushAt;
    final now = DateTime.now();
    if (last == null || now.difference(last) >= coalesceWindow) {
      unawaited(flush());
      return;
    }
    _timer ??= Timer(coalesceWindow - now.difference(last), () => unawaited(flush()));
  }

  // Changes that must not wait: what the car may show at all, and the call.
  static bool _urgent(CarState a, CarState b) =>
      a.locked != b.locked ||
      a.signedIn != b.signedIn ||
      a.notice != b.notice ||
      a.call?.phase != b.call?.phase ||
      // Another call in the same phase: the car must name the call its
      // Answer button answers.
      a.call?.name != b.call?.name ||
      a.call?.number != b.call?.number ||
      a.call?.line != b.call?.line ||
      a.call?.muted != b.call?.muted ||
      a.call?.onHoldName != b.call?.onHoldName ||
      a.playingVoicemailId != b.playingVoicemailId;

  @override
  Future<void> flush() {
    _timer?.cancel();
    _timer = null;
    return _pushing = _pushing.then((_) => _push()).catchError((Object _) {});
  }

  Future<void> _push() async {
    final state = _state;
    if (state == null || _disposed) return;
    final limit = _drivingState.maxListItems;
    final model = sanitizeCarModel(
      buildCarModel(state, _strings(state.languageCode), maxListItems: limit),
      maxListItems: limit,
    );
    _lastPushAt = DateTime.now();
    if (model == _pushed) return;
    await _hostApi.updateModel(toWireModel(model, revision: ++_revision));
    _pushed = model;
    _allowedActions = {
      for (final s in model.screens) ...[
        ...s.items.map((i) => i.actionId).whereType<String>(),
        ...s.buttons.map((b) => b.actionId),
      ],
    };
  }

  @override
  Future<void> donateContacts(List<CarVoiceContact> contacts) async {
    _check();
    // The state decides: the model of a lock or an unlock may still be on its
    // way to the car.
    final blocked = (_state?.locked ?? false) || !(_state?.signedIn ?? true);
    final list = blocked ? const <CarVoiceContact>[] : contacts.take(CarLimits.maxVoiceContacts);
    await _hostApi.donateContacts(list.map(toWireVoiceContact).toList());
  }

  @override
  Future<CarCapabilities> getCapabilities() async => fromWireCapabilities(await _hostApi.getCapabilities());

  /// A tap from the car: passed on only when the car was given that id and
  /// the car is not locked or signed out. The state is checked as well as the
  /// model shown: a tap that arrives while the locked model is still on its
  /// way to the car is refused too.
  @visibleForTesting
  void handleAction(WireCarActionRequest request) {
    if (_disposed) return;
    final model = _pushed;
    final state = _state;
    if (model == null || model.blocked || state == null || state.locked || !state.signedIn) return;
    if (!_allowedActions.contains(request.actionId)) return;
    final command = CarCommand.parse(request.actionId);
    if (command != null) _commands.add(command);
  }

  @visibleForTesting
  void handleCallRequest(WireCallRequest request) {
    if (_disposed) return;
    final r = fromWireCallRequest(request);
    if (!r.hasTarget) return;
    final state = _state;
    if (state == null || state.loading) {
      // "Call Hannah with NeoPBX" said while the app was closed arrives
      // before the app read its phone systems (#981): it waits for them.
      if (_heldCalls.length >= 4) _heldCalls.removeAt(0);
      _heldCalls.add(r);
      _heldTimer ??= Timer(callWait, _dropHeldCalls);
      return;
    }
    _passCall(r, state);
  }

  void _passCall(CarCallRequest r, CarState state) {
    // Signed out or locked: the car shows why, and nothing is called.
    if (state.locked || !state.signedIn) return;
    _calls.add(r);
  }

  void _releaseHeldCalls(CarState state) {
    if (_heldCalls.isEmpty || state.loading) return;
    _heldTimer?.cancel();
    _heldTimer = null;
    final held = List.of(_heldCalls);
    _heldCalls.clear();
    for (final r in held) {
      _passCall(r, state);
    }
  }

  void _dropHeldCalls() {
    _heldTimer = null;
    _heldCalls.clear();
  }

  @visibleForTesting
  void handleDrivingState(WireDrivingState wire) {
    if (_disposed) return;
    final next = fromWireDrivingState(wire);
    final before = _drivingState;
    _drivingState = next;
    _driving.add(next);
    if (next.maxListItems != before.maxListItems || (next.connected && !before.connected)) {
      unawaited(flush());
    }
  }

  void _check() {
    if (_disposed) throw StateError('The car bridge is disposed.');
  }

  @override
  Future<void> dispose() async {
    if (_disposed) return;
    _disposed = true;
    _timer?.cancel();
    _heldTimer?.cancel();
    if (_flutterApiSet) CarFlutterApi.setUp(null, binaryMessenger: _binaryMessenger);
    await _commands.close();
    await _calls.close();
    await _driving.close();
  }
}

class _Receiver implements CarFlutterApi {
  _Receiver(this._bridge);

  final PlatformCarBridge _bridge;

  @override
  void onAction(WireCarActionRequest request) => _bridge.handleAction(request);

  @override
  void onCallRequested(WireCallRequest request) => _bridge.handleCallRequest(request);

  @override
  void onDrivingStateChanged(WireDrivingState state) => _bridge.handleDrivingState(state);
}
