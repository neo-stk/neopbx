import 'package:meta/meta.dart';

/// Active transport type reported by the app's connectivity monitor.
enum NetworkType {
  none,
  wifi,
  mobile,
  ethernet,
  other,
}

/// Snapshot of device network reachability fed into the call engine.
@immutable
class NetworkStatus {
  const NetworkStatus({
    required this.connected,
    required this.type,
    this.address = '',
  });

  const NetworkStatus.offline()
      : connected = false,
        type = NetworkType.none,
        address = '';

  const NetworkStatus.online(this.type, {this.address = ''}) : connected = true;

  final bool connected;
  final NetworkType type;

  /// Where the device is in the network, when the monitor knows that and not
  /// the kind of network. Empty when it doesn't.
  final String address;

  /// Whether the device is on another network now than with [previous], or on
  /// one again.
  bool movedFrom(NetworkStatus previous) =>
      connected &&
      (!previous.connected ||
          previous.type != type ||
          previous.address != address);

  @override
  bool operator ==(Object other) {
    if (identical(this, other)) {
      return true;
    }
    return other is NetworkStatus &&
        other.connected == connected &&
        other.type == type &&
        other.address == address;
  }

  @override
  int get hashCode => Object.hash(connected, type, address);

  @override
  String toString() => 'NetworkStatus(connected: $connected, type: $type, address: $address)';
}
