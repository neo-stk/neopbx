import 'dart:async';

import 'package:call_engine/call_engine.dart';
import 'package:flutter/services.dart';

import 'phone_country.dart';

/// Platform helpers for emergency dialer handoff, country code and device name.
abstract interface class PhoneDialer {
  /// Opens the phone's own dialer with [number] pre-filled.
  Future<bool> openDialer(String number);

  /// Whether the device has a dialer that places phone calls, by what the
  /// system says it can do: voice capable with a default dialer on
  /// Android, able to open a tel link on iOS (P158d (1)).
  Future<bool> canDial();

  /// Two-letter ISO 3166-1 code of the country the phone is in now
  /// ([phoneCountry]: mobile network, SIM, time zone, region), or null when
  /// unknown. Read anew for each emergency check: the time zone changes when
  /// the person lands.
  Future<String?> countryIso();

  /// Readable phone model name (for example "Pixel 8" or "iPhone") sent as
  /// `client_name` when creating this install's app device.
  Future<String> deviceModel();
}

/// [PhoneDialer] backed by the platform channel `org.neopbx.app/phone`.
class PlatformPhoneDialer implements PhoneDialer {
  const PlatformPhoneDialer([MethodChannel? channel]) : _channel = channel ?? defaultChannel;

  static const defaultChannel = MethodChannel('org.neopbx.app/phone');

  final MethodChannel _channel;

  @override
  Future<bool> openDialer(String number) async {
    try {
      final opened = await _channel.invokeMethod<bool>('openDialer', <String, Object?>{'number': number});
      return opened ?? false;
    } on MissingPluginException {
      return false;
    } on PlatformException {
      return false;
    }
  }

  @override
  Future<bool> canDial() async {
    try {
      return await _channel.invokeMethod<bool>('canDial') ?? false;
    } on MissingPluginException {
      return false;
    } on PlatformException {
      return false;
    }
  }

  @override
  Future<String?> countryIso() async => phoneCountry(
    telephony: await _read('telephonyCountry'),
    timeZone: await _read('timeZone'),
    region: await _read('region'),
  );

  Future<String?> _read(String method) async {
    try {
      return await _channel.invokeMethod<String>(method);
    } on MissingPluginException {
      return null;
    } on PlatformException {
      return null;
    }
  }

  @override
  Future<String> deviceModel() async {
    try {
      final model = await _channel.invokeMethod<String>('deviceModel');
      final trimmed = model?.trim();
      if (trimmed != null && trimmed.isNotEmpty) return trimmed;
    } on MissingPluginException {
      // Fall through to default label on unsupported hosts.
    } on PlatformException {
      // Fall through to default label.
    }
    return 'Phone';
  }
}

/// Controllable [PhoneDialer] fake for unit and widget tests.
class FakePhoneDialer implements PhoneDialer {
  FakePhoneDialer({
    this.countryIsoValue = 'DE',
    this.modelName = 'Pixel 8',
    this.openResult = true,
    this.canDialResult = true,
  });

  String? countryIsoValue;
  String modelName;
  bool openResult;
  bool canDialResult;
  final List<String> openedNumbers = <String>[];

  @override
  Future<bool> canDial() async => canDialResult;

  @override
  Future<bool> openDialer(String number) async {
    openedNumbers.add(number);
    return openResult;
  }

  @override
  Future<String?> countryIso() async => countryIsoValue;

  @override
  Future<String> deviceModel() async => modelName;
}

/// [ConnectivityMonitor] backed by native network callbacks
/// (`org.neopbx.app/connectivity` and `org.neopbx.app/phone`).
class PlatformConnectivityMonitor implements ConnectivityMonitor {
  PlatformConnectivityMonitor({MethodChannel? methodChannel, EventChannel? eventChannel})
    : _methodChannel = methodChannel ?? PlatformPhoneDialer.defaultChannel,
      _eventChannel = eventChannel ?? defaultEventChannel;

  static const defaultEventChannel = EventChannel('org.neopbx.app/connectivity');

  final MethodChannel _methodChannel;
  final EventChannel _eventChannel;
  final StreamController<NetworkStatus> _controller = StreamController<NetworkStatus>.broadcast();
  StreamSubscription<Object?>? _eventSub;
  NetworkStatus _current = const NetworkStatus.online(NetworkType.other);
  bool _started = false;
  bool _disposed = false;

  void _ensureStarted() {
    if (_started || _disposed) return;
    _started = true;
    unawaited(_startListening());
  }

  Future<void> _startListening() async {
    try {
      final raw = await _methodChannel.invokeMethod<String>('networkStatus');
      _update(_parse(raw));
    } on MissingPluginException {
      // Test or desktop hosts without the native channel stay online (other)
      // without subscribing to EventChannel, which would report a services error.
      return;
    } on PlatformException {
      // Keep last known status and attach EventChannel below.
    }
    if (_disposed) return;
    try {
      _eventSub = _eventChannel.receiveBroadcastStream().listen(
        (Object? raw) => _update(_parse(raw?.toString())),
        onError: (Object _) {},
      );
    } on MissingPluginException {
      // Unsupported host keeps last known status.
    } on PlatformException {
      // Keep last known status.
    }
  }

  void _update(NetworkStatus next) {
    if (_disposed || next == _current) return;
    _current = next;
    if (!_controller.isClosed) _controller.add(next);
  }

  @override
  NetworkStatus get current {
    _ensureStarted();
    return _current;
  }

  @override
  Stream<NetworkStatus> get changes {
    _ensureStarted();
    return _controller.stream;
  }

  Future<void> dispose() async {
    _disposed = true;
    await _eventSub?.cancel();
    _eventSub = null;
    await _controller.close();
  }

  static NetworkStatus _parse(String? raw) => switch (raw) {
    'wifi' => const NetworkStatus.online(NetworkType.wifi),
    'cellular' => const NetworkStatus.online(NetworkType.mobile),
    'ethernet' => const NetworkStatus.online(NetworkType.ethernet),
    'none' => const NetworkStatus.offline(),
    _ => const NetworkStatus.online(NetworkType.other),
  };
}
