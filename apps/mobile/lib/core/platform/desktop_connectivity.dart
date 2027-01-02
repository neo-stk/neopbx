import 'dart:async';
import 'dart:io';

import 'package:call_engine/call_engine.dart';

import 'network_route.dart';

/// Tells the calls when the computer goes to another network (#3344).
///
/// No desktop system says so in a way they all share. So this asks every
/// [every] which address the computer reaches its phone systems from: another
/// one means another network, none that there is no network. The question costs
/// nothing and sends nothing.
class DesktopConnectivityMonitor implements ConnectivityMonitor {
  DesktopConnectivityMonitor({
    required this.servers,
    NetworkRoute Function()? route,
    Future<List<InternetAddress>> Function(String host)? lookup,
    this.every = const Duration(seconds: 2),
    this.again = const Duration(milliseconds: 500),
  }) : _makeRoute = route ?? SystemNetworkRoute.new,
       _lookup = lookup ?? InternetAddress.lookup {
    _changes = StreamController<NetworkStatus>.broadcast(onListen: _start, onCancel: _stop);
  }

  /// The hosts of the phone systems the person is signed in to.
  final List<String> Function() servers;
  final NetworkRoute Function() _makeRoute;
  final Future<List<InternetAddress>> Function(String host) _lookup;

  /// How often it looks.
  final Duration every;

  /// A new answer counts once it is the same after this time: a network that
  /// comes up passes through others.
  final Duration again;

  late final StreamController<NetworkStatus> _changes;
  NetworkRoute? _route;
  Timer? _timer;
  bool _looking = false;
  final Map<String, List<InternetAddress>> _known = {};

  /// Names to look up again: from another network they can lead elsewhere.
  /// Until then the addresses known still tell whether there is a network.
  final Set<String> _stale = {};

  /// No name was known yet and none could be looked up: the app may have
  /// started without a network.
  bool _nameless = false;
  NetworkStatus _current = const NetworkStatus.online(NetworkType.other);
  NetworkStatus? _seen;

  @override
  NetworkStatus get current => _current;

  @override
  Stream<NetworkStatus> get changes => _changes.stream;

  void _start() {
    try {
      _route ??= _makeRoute();
    } on Object {
      // The system lacks the calls: the app stays online, as without this
      return;
    }
    _timer ??= Timer(Duration.zero, _look);
  }

  void _stop() {
    _timer?.cancel();
    _timer = null;
  }

  Future<void> _look() async {
    if (_looking) return;
    _looking = true;
    var wait = every;
    try {
      final next = await _ask();
      if (_timer == null) return;
      if (next == null || next == _current) {
        _seen = null;
      } else if (next == _seen) {
        _seen = null;
        _take(next);
      } else {
        _seen = next;
        wait = again;
      }
    } finally {
      _looking = false;
      if (_timer != null) _timer = Timer(wait, _look);
    }
  }

  /// Null when it can't be told, as before the first sign-in.
  Future<NetworkStatus?> _ask() async {
    final hosts = servers().toSet();
    _known.removeWhere((host, _) => !hosts.contains(host));
    for (final host in hosts) {
      if (_known.containsKey(host) && !_stale.contains(host)) continue;
      try {
        final found = await _lookup(host).timeout(const Duration(seconds: 5));
        if (found.isNotEmpty) {
          _known[host] = found;
          _stale.remove(host);
        }
      } on Object {
        // No name server now: asked again the next time
      }
    }
    if (_known.isEmpty) {
      if (hosts.isNotEmpty) _nameless = true;
      return null;
    }
    final from = <String>{
      for (final addresses in _known.values)
        for (final type in [InternetAddressType.IPv4, InternetAddressType.IPv6])
          ?switch (addresses.where((a) => a.type == type).firstOrNull) {
            final to? => _route!.sourceFor(to),
            null => null,
          },
    };
    if (from.isEmpty) return const NetworkStatus.offline();
    return NetworkStatus.online(NetworkType.other, address: (from.toList()..sort()).join(' '));
  }

  void _take(NetworkStatus next) {
    // The first answer only says where the app already is
    final first = _current.connected && _current.address.isEmpty && next.connected && !_nameless;
    _current = next;
    if (next.connected) {
      _stale.addAll(_known.keys);
    } else {
      // Back online once the name server is there again too
      _known.clear();
      _stale.clear();
    }
    if (!first && !_changes.isClosed) _changes.add(next);
  }

  Future<void> dispose() async {
    _stop();
    await _changes.close();
  }
}
