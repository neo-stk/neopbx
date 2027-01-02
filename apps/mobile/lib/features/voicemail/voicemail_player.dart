import 'dart:async';

import 'package:audio_session/audio_session.dart';
import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart';

import 'voicemail_audio_platform.dart';
import 'wav_encoder.dart';

/// Allowed playback speeds for voicemail messages.
const voicemailSpeeds = [1.0, 1.5, 2.0];

/// Cycles through `1.0 -> 1.5 -> 2.0 -> 1.0`.
double nextVoicemailSpeed(double current) {
  for (var i = 0; i < voicemailSpeeds.length; i++) {
    if ((voicemailSpeeds[i] - current).abs() < 0.05) {
      return voicemailSpeeds[(i + 1) % voicemailSpeeds.length];
    }
  }
  return voicemailSpeeds.first;
}

/// Formats playback speed for display ("1×", "1.5×", "2×").
String formatVoicemailSpeed(double speed) {
  if ((speed - 1.5).abs() < 0.05) return '1.5×';
  if ((speed - 2.0).abs() < 0.05) return '2×';
  return '1×';
}

enum VoicemailPlaybackStatus { idle, loading, playing, paused, completed, error }

/// Immutable snapshot of the voicemail / greeting audio player.
@immutable
class VoicemailPlaybackState {
  const VoicemailPlaybackState({
    this.sourceKey,
    this.status = VoicemailPlaybackStatus.idle,
    this.position = Duration.zero,
    this.duration = Duration.zero,
    this.speed = 1.0,
    this.routes = const [
      VoicemailAudioRoute(
        id: VoicemailAudioRoute.earpieceId,
        name: '',
        kind: VoicemailAudioRouteKind.earpiece,
        active: true,
      ),
      VoicemailAudioRoute(
        id: VoicemailAudioRoute.speakerId,
        name: '',
        kind: VoicemailAudioRouteKind.speaker,
        active: false,
      ),
    ],
    this.proximityNear = false,
    this.errorMessage,
  });

  /// Identifier of the currently loaded message or greeting (e.g. `msg:v1`, `greeting:box-200:unavailable`, `preview`).
  final String? sourceKey;
  final VoicemailPlaybackStatus status;
  final Duration position;
  final Duration duration;
  final double speed;
  final List<VoicemailAudioRoute> routes;
  final bool proximityNear;
  final String? errorMessage;

  bool get isPlaying => status == VoicemailPlaybackStatus.playing;
  bool get isLoading => status == VoicemailPlaybackStatus.loading;

  VoicemailAudioRoute get activeRoute =>
      routes.where((r) => r.active).firstOrNull ??
      const VoicemailAudioRoute(
        id: VoicemailAudioRoute.earpieceId,
        name: '',
        kind: VoicemailAudioRouteKind.earpiece,
        active: true,
      );

  bool get hasBluetooth => routes.any((r) => r.kind == VoicemailAudioRouteKind.bluetooth);

  VoicemailPlaybackState copyWith({
    String? sourceKey,
    bool clearSource = false,
    VoicemailPlaybackStatus? status,
    Duration? position,
    Duration? duration,
    double? speed,
    List<VoicemailAudioRoute>? routes,
    bool? proximityNear,
    String? errorMessage,
    bool clearError = false,
  }) => VoicemailPlaybackState(
    sourceKey: clearSource ? null : (sourceKey ?? this.sourceKey),
    status: status ?? this.status,
    position: position ?? this.position,
    duration: duration ?? this.duration,
    speed: speed ?? this.speed,
    routes: routes ?? this.routes,
    proximityNear: proximityNear ?? this.proximityNear,
    errorMessage: clearError ? null : (errorMessage ?? this.errorMessage),
  );
}

/// Plays voicemail messages and greetings from in-memory bytes without caching
/// unencrypted recordings on disk.
abstract interface class VoicemailAudioPlayer {
  VoicemailPlaybackState get current;
  Stream<VoicemailPlaybackState> get states;

  Future<void> loadBytes(String sourceKey, Uint8List wavBytes, {Duration? fallbackDuration});
  Future<void> play();
  Future<void> pause();
  Future<void> stop();
  Future<void> seek(Duration position);
  Future<void> setSpeed(double speed);
  Future<void> setAudioRoute(String routeId);
  Future<void> dispose();
}

/// Plays voicemail and greetings through the app's own native player on the
/// channel `org.neopbx.app/voicemail_audio` (android/.../RecordingAudio.kt,
/// ios/Runner/AppDelegate.swift). The WAV bytes go to the platform player in
/// memory (Android `MediaDataSource`, iOS `AVAudioPlayer(data:)`): no file on
/// storage and no local HTTP server.
class NativeVoicemailPlayer implements VoicemailAudioPlayer {
  NativeVoicemailPlayer(this._platform, {MethodChannel? channel, this.pollInterval = const Duration(milliseconds: 200)})
    : _channel = channel ?? defaultChannel {
    _init();
  }

  static const defaultChannel = MethodChannel('org.neopbx.app/voicemail_audio');

  final VoicemailAudioPlatform _platform;
  final MethodChannel _channel;
  final Duration pollInterval;
  final _states = StreamController<VoicemailPlaybackState>.broadcast();
  VoicemailPlaybackState _state = const VoicemailPlaybackState();
  bool _disposed = false;
  Timer? _poller;

  StreamSubscription<List<VoicemailAudioRoute>>? _routesSub;
  StreamSubscription<bool>? _proximitySub;
  StreamSubscription<AudioInterruptionEvent>? _interruptionSub;
  StreamSubscription<void>? _noisySub;

  void _init() {
    _routesSub = _platform.audioRoutesChanged.listen((routes) {
      _emit(_state.copyWith(routes: routes));
      unawaited(_applyNativeRoute());
      unawaited(_syncHardwareState());
    });
    _proximitySub = _platform.proximityNearChanged.listen((near) {
      _emit(_state.copyWith(proximityNear: near));
    });
    unawaited(_loadInitialRoutes());
    unawaited(_listenSessionInterruptions());
  }

  Future<void> _loadInitialRoutes() async {
    final routes = await _platform.audioRoutes();
    if (!_disposed) _emit(_state.copyWith(routes: routes));
  }

  Future<void> _listenSessionInterruptions() async {
    try {
      final session = await AudioSession.instance;
      if (_disposed) return;
      _interruptionSub = session.interruptionEventStream.listen((event) {
        if (event.begin && _state.isPlaying) {
          unawaited(pause());
        }
      });
      _noisySub = session.becomingNoisyEventStream.listen((_) {
        if (_state.isPlaying) {
          unawaited(pause());
        }
      });
    } on Object {
      // Non-mobile hosts have no OS audio session stream.
    }
  }

  void _emit(VoicemailPlaybackState next) {
    _state = next;
    if (!_states.isClosed) _states.add(next);
  }

  Future<void> _syncHardwareState() async {
    final playing = _state.isPlaying;
    final useProximity = playing && _state.activeRoute.kind == VoicemailAudioRouteKind.earpiece;
    await _platform.setProximityEnabled(useProximity);
    await _platform.setPlaybackKeepAlive(playing);
  }

  Future<void> _invoke(String method, [Map<String, Object?>? args]) async {
    try {
      await _channel.invokeMethod<void>(method, args);
    } on PlatformException {
      // The next call or poll shows the player's state.
    } on MissingPluginException {
      // Hosts without the native player (tests, desktop) keep local state.
    }
  }

  /// The Android audio attributes of the app's audio session, as just_audio
  /// took them: media unless something set others, such as spoken media for
  /// a message played from the car (#967).
  Future<Map<String, Object?>> _attributes() async {
    AndroidAudioAttributes? attributes;
    try {
      attributes = (await AudioSession.instance).configuration?.androidAudioAttributes;
    } on Object {
      // No audio session on this host.
    }
    return {
      'usage': (attributes?.usage ?? AndroidAudioUsage.media).value,
      'contentType': (attributes?.contentType ?? AndroidAudioContentType.unknown).index,
    };
  }

  Future<void> _applyNativeRoute() =>
      _invoke('setRoute', {'speaker': _state.activeRoute.kind == VoicemailAudioRouteKind.speaker});

  void _startPolling() {
    _poller?.cancel();
    _poller = Timer.periodic(pollInterval, (_) => unawaited(_poll()));
  }

  void _stopPolling() {
    _poller?.cancel();
    _poller = null;
  }

  Future<void> _poll() async {
    if (_disposed || !_state.isPlaying) return;
    Map<Object?, Object?>? raw;
    try {
      raw = await _channel.invokeMethod<Map<Object?, Object?>>('position');
    } on Object {
      return;
    }
    if (raw == null || _disposed || !_state.isPlaying) return;
    final durMs = (raw['durationMs'] as num?)?.toInt() ?? 0;
    final duration = durMs > 0 ? Duration(milliseconds: durMs) : _state.duration;
    final posMs = (raw['positionMs'] as num?)?.toInt() ?? _state.position.inMilliseconds;
    final position = Duration(milliseconds: duration > Duration.zero ? posMs.clamp(0, duration.inMilliseconds) : posMs);
    if (raw['playing'] as bool? ?? true) {
      _emit(_state.copyWith(position: position, duration: duration));
      return;
    }
    // The player stopped by itself: the message played to its end.
    _stopPolling();
    _emit(_state.copyWith(status: VoicemailPlaybackStatus.completed, position: duration, duration: duration));
    await _syncHardwareState();
  }

  @override
  VoicemailPlaybackState get current => _state;

  @override
  Stream<VoicemailPlaybackState> get states => _states.stream;

  @override
  Future<void> loadBytes(String sourceKey, Uint8List wavBytes, {Duration? fallbackDuration}) async {
    _stopPolling();
    final estimated = fallbackDuration ?? wavDuration(wavBytes);
    _emit(
      _state.copyWith(
        sourceKey: sourceKey,
        status: VoicemailPlaybackStatus.loading,
        position: Duration.zero,
        duration: estimated,
        clearError: true,
      ),
    );
    try {
      final raw = await _channel.invokeMethod<Map<Object?, Object?>>('load', {
        'bytes': wavBytes,
        'speaker': _state.activeRoute.kind == VoicemailAudioRouteKind.speaker,
        ...await _attributes(),
      });
      await _channel.invokeMethod<void>('setSpeed', {'speed': _state.speed});
      final durMs = (raw?['durationMs'] as num?)?.toInt() ?? 0;
      _emit(
        _state.copyWith(
          sourceKey: sourceKey,
          status: VoicemailPlaybackStatus.paused,
          position: Duration.zero,
          duration: durMs > 0 ? Duration(milliseconds: durMs) : estimated,
          clearError: true,
        ),
      );
    } on Object catch (e) {
      _emit(
        _state.copyWith(
          status: VoicemailPlaybackStatus.error,
          errorMessage: e is PlatformException ? (e.message ?? e.code) : e.toString(),
        ),
      );
      rethrow;
    }
  }

  @override
  Future<void> play() async {
    if (_state.sourceKey == null) return;
    if (_state.status == VoicemailPlaybackStatus.completed) {
      await _invoke('seek', {'positionMs': 0});
      _emit(_state.copyWith(position: Duration.zero));
    }
    _emit(_state.copyWith(status: VoicemailPlaybackStatus.playing, clearError: true));
    await _applyNativeRoute();
    await _invoke('play', await _attributes());
    _startPolling();
    await _platform.setAudioRoute(_state.activeRoute.id);
    await _syncHardwareState();
  }

  @override
  Future<void> pause() async {
    _stopPolling();
    _emit(_state.copyWith(status: VoicemailPlaybackStatus.paused));
    await _invoke('pause');
    await _syncHardwareState();
  }

  @override
  Future<void> stop() async {
    _stopPolling();
    await _invoke('stop');
    _emit(
      _state.copyWith(
        clearSource: true,
        status: VoicemailPlaybackStatus.idle,
        position: Duration.zero,
        duration: Duration.zero,
        clearError: true,
      ),
    );
    await _syncHardwareState();
  }

  @override
  Future<void> seek(Duration position) async {
    final clamped = position < Duration.zero
        ? Duration.zero
        : (_state.duration > Duration.zero && position > _state.duration ? _state.duration : position);
    // Back from the end: play goes on from here, not from the start
    final back = _state.status == VoicemailPlaybackStatus.completed && clamped < _state.duration;
    _emit(_state.copyWith(position: clamped, status: back ? VoicemailPlaybackStatus.paused : null));
    await _invoke('seek', {'positionMs': clamped.inMilliseconds});
  }

  @override
  Future<void> setSpeed(double speed) async {
    final normalized = voicemailSpeeds.where((s) => (s - speed).abs() < 0.05).firstOrNull ?? 1.0;
    _emit(_state.copyWith(speed: normalized));
    await _invoke('setSpeed', {'speed': normalized});
  }

  @override
  Future<void> setAudioRoute(String routeId) async {
    await _platform.setAudioRoute(routeId);
    final routes = await _platform.audioRoutes();
    _emit(_state.copyWith(routes: routes));
    await _applyNativeRoute();
    await _syncHardwareState();
  }

  @override
  Future<void> dispose() async {
    if (_disposed) return;
    _disposed = true;
    _stopPolling();
    await _platform.setProximityEnabled(false);
    await _platform.setPlaybackKeepAlive(false);
    await _routesSub?.cancel();
    await _proximitySub?.cancel();
    await _interruptionSub?.cancel();
    await _noisySub?.cancel();
    await _invoke('stop');
    await _states.close();
  }
}

/// Controllable in-memory player for unit and widget tests.
class FakeVoicemailAudioPlayer implements VoicemailAudioPlayer {
  FakeVoicemailAudioPlayer(this.platform) {
    _routesSub = platform.audioRoutesChanged.listen((routes) {
      _emit(_state.copyWith(routes: routes));
      unawaited(_syncHardware());
    });
    _proximitySub = platform.proximityNearChanged.listen((near) {
      _emit(_state.copyWith(proximityNear: near));
    });
    unawaited(_loadRoutes());
  }

  final VoicemailAudioPlatform platform;
  final _states = StreamController<VoicemailPlaybackState>.broadcast();
  late final StreamSubscription<List<VoicemailAudioRoute>> _routesSub;
  late final StreamSubscription<bool> _proximitySub;

  VoicemailPlaybackState _state = const VoicemailPlaybackState();
  Uint8List? _loadedBytes;

  /// True while the player currently retains audio bytes in RAM.
  bool get hasBytesInMemory => _loadedBytes != null && _loadedBytes!.isNotEmpty;

  Future<void> _loadRoutes() async {
    final routes = await platform.audioRoutes();
    _emit(_state.copyWith(routes: routes));
  }

  void _emit(VoicemailPlaybackState next) {
    _state = next;
    if (!_states.isClosed) _states.add(next);
  }

  Future<void> _syncHardware() async {
    final playing = _state.isPlaying;
    await platform.setProximityEnabled(playing && _state.activeRoute.kind == VoicemailAudioRouteKind.earpiece);
    await platform.setPlaybackKeepAlive(playing);
  }

  @override
  VoicemailPlaybackState get current => _state;

  @override
  Stream<VoicemailPlaybackState> get states => _states.stream;

  @override
  Future<void> loadBytes(String sourceKey, Uint8List wavBytes, {Duration? fallbackDuration}) async {
    _clearBytes();
    _loadedBytes = Uint8List.fromList(wavBytes);
    final dur = fallbackDuration ?? wavDuration(wavBytes);
    _emit(
      _state.copyWith(
        sourceKey: sourceKey,
        status: VoicemailPlaybackStatus.paused,
        position: Duration.zero,
        duration: dur,
        clearError: true,
      ),
    );
  }

  @override
  Future<void> play() async {
    if (_state.sourceKey == null) return;
    final pos = _state.status == VoicemailPlaybackStatus.completed ? Duration.zero : _state.position;
    _emit(_state.copyWith(status: VoicemailPlaybackStatus.playing, position: pos, clearError: true));
    await _syncHardware();
  }

  @override
  Future<void> pause() async {
    _emit(_state.copyWith(status: VoicemailPlaybackStatus.paused));
    await _syncHardware();
  }

  @override
  Future<void> stop() async {
    _clearBytes();
    _emit(
      _state.copyWith(
        clearSource: true,
        status: VoicemailPlaybackStatus.idle,
        position: Duration.zero,
        duration: Duration.zero,
        clearError: true,
      ),
    );
    await _syncHardware();
  }

  /// Test helper: finishes playback at the end of the clip.
  Future<void> completePlayback() async {
    _emit(_state.copyWith(status: VoicemailPlaybackStatus.completed, position: _state.duration));
    await _syncHardware();
  }

  @override
  Future<void> seek(Duration position) async {
    final clamped = position < Duration.zero
        ? Duration.zero
        : (_state.duration > Duration.zero && position > _state.duration ? _state.duration : position);
    // Back from the end: play goes on from here, not from the start
    final back = _state.status == VoicemailPlaybackStatus.completed && clamped < _state.duration;
    _emit(_state.copyWith(position: clamped, status: back ? VoicemailPlaybackStatus.paused : null));
  }

  @override
  Future<void> setSpeed(double speed) async {
    final normalized = voicemailSpeeds.where((s) => (s - speed).abs() < 0.05).firstOrNull ?? 1.0;
    _emit(_state.copyWith(speed: normalized));
  }

  @override
  Future<void> setAudioRoute(String routeId) async {
    await platform.setAudioRoute(routeId);
    final routes = await platform.audioRoutes();
    _emit(_state.copyWith(routes: routes));
    await _syncHardware();
  }

  void _clearBytes() {
    final b = _loadedBytes;
    if (b != null && b.isNotEmpty) {
      b.fillRange(0, b.length, 0);
    }
    _loadedBytes = null;
  }

  @override
  Future<void> dispose() async {
    _clearBytes();
    await _routesSub.cancel();
    await _proximitySub.cancel();
    await _states.close();
  }
}
