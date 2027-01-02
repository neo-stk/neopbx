import 'dart:async';
import 'dart:io';

import 'package:call_engine/call_engine.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/core/platform/desktop_connectivity.dart';
import 'package:neopbx/core/platform/network_route.dart';

class _Route implements NetworkRoute {
  String? from = '192.0.2.10';

  @override
  String? sourceFor(InternetAddress to) => from;
}

void main() {
  test('the system says which address it sends from, without a packet', () async {
    final route = SystemNetworkRoute();
    expect(route.sourceFor(InternetAddress('127.0.0.1')), '127.0.0.1');
    try {
      await (await ServerSocket.bind(InternetAddress.loopbackIPv6, 0)).close();
      expect(route.sourceFor(InternetAddress('::1')), '::1');
    } on SocketException {
      // This machine has no IPv6
    }
    for (var i = 0; i < 2000; i++) {
      route.sourceFor(InternetAddress('127.0.0.1'));
    }
    // Every socket was closed again, or this one would not open
    expect(route.sourceFor(InternetAddress('127.0.0.1')), '127.0.0.1');
    if (Platform.isLinux) {
      // The other two let a socket go to everybody without being asked first
      expect(route.sourceFor(InternetAddress('255.255.255.255')), isNull, reason: 'refused by the system');
    }
  }, testOn: 'linux || mac-os || windows');

  group('a computer', () {
    late _Route route;
    late List<String> servers;
    late bool named;
    late int lookups;
    late List<NetworkStatus> said;
    late DesktopConnectivityMonitor monitor;

    // testWidgets for its clock, and because it finds a timer left behind
    void run(
      String what,
      Future<void> Function(Future<void> Function(Duration) elapse) body, {
      bool startsOffline = false,
    }) => testWidgets(what, (tester) async {
      route = _Route();
      servers = ['pbx.fernhill.example'];
      named = !startsOffline;
      if (startsOffline) route.from = null;
      said = [];
      lookups = 0;
      monitor = DesktopConnectivityMonitor(
        servers: () => servers,
        route: () => route,
        lookup: (host) async {
          lookups++;
          return named ? [InternetAddress('198.51.100.7')] : throw const SocketException('no name');
        },
      );
      final sub = monitor.changes.listen(said.add);
      await tester.pump(const Duration(seconds: 10));
      await body(tester.pump);
      // Awaited, the end of a stream never comes on this clock
      unawaited(sub.cancel());
      unawaited(monitor.dispose());
    });

    run('says nothing while its network stays', (elapse) async {
      await elapse(const Duration(minutes: 5));
      expect(said, isEmpty);
      expect(monitor.current.address, '192.0.2.10');
    });

    run('says within three seconds that it is on another network', (elapse) async {
      route.from = '203.0.113.4';
      await elapse(const Duration(seconds: 3));
      expect(said.single.connected, isTrue);
      expect(said.single.address, '203.0.113.4');
    });

    run('says that it has no network, and that it has one again, also the same', (elapse) async {
      route.from = null;
      named = false;
      await elapse(const Duration(seconds: 20));
      expect(said.single.connected, isFalse);
      route.from = '192.0.2.10';
      await elapse(const Duration(seconds: 3));
      expect(said, hasLength(1), reason: 'the name server is not back yet');
      named = true;
      await elapse(const Duration(seconds: 3));
      expect(said.last.connected, isTrue);
      expect(said, hasLength(2));
    });

    run('says that the network is there when the app started without one', (elapse) async {
      expect(said, isEmpty);
      route.from = '192.0.2.10';
      named = true;
      await elapse(const Duration(seconds: 3));
      expect(said.single.connected, isTrue);
    }, startsOffline: true);

    run('says that the network is gone right after it changed, and that the same one is back', (elapse) async {
      route.from = '203.0.113.4';
      while (said.isEmpty) {
        await elapse(const Duration(milliseconds: 100));
      }
      route.from = null;
      named = false;
      await elapse(const Duration(seconds: 3));
      expect(said.last.connected, isFalse);
      route.from = '203.0.113.4';
      named = true;
      await elapse(const Duration(seconds: 3));
      expect(said.map((n) => n.connected), [true, false, true]);
    });

    run('looks its servers up again on another network', (elapse) async {
      final asked = lookups;
      await elapse(const Duration(minutes: 1));
      expect(lookups, asked);
      route.from = '203.0.113.4';
      await elapse(const Duration(minutes: 1));
      expect(lookups, asked + 1);
    });

    run('does not say a network it only passes through', (elapse) async {
      await elapse(const Duration(milliseconds: 1900));
      for (final from in ['203.0.113.4', '192.0.2.10', '203.0.113.5', '192.0.2.10']) {
        route.from = from;
        await elapse(const Duration(milliseconds: 450));
      }
      await elapse(const Duration(seconds: 10));
      expect(said, isEmpty);
    });

    run('that is signed in nowhere, or knows no address, stays online', (elapse) async {
      servers = [];
      route.from = null;
      await elapse(const Duration(minutes: 1));
      expect(said, isEmpty);
      expect(monitor.current.connected, isTrue);
    });
  });
}
