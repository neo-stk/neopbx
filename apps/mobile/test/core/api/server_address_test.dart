import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/core/api/server_address.dart';

void main() {
  test('an address without a scheme is https, with only host and port kept', () {
    expect(ServerAddress.parse('PBX.example.com').$1!.origin, 'https://pbx.example.com');
    expect(ServerAddress.parse(' https://pbx.example.com/console/ ').$1!.origin, 'https://pbx.example.com');
    expect(ServerAddress.parse('pbx.example.com:8443').$1!.display, 'pbx.example.com:8443');
    expect(ServerAddress.parse('https://pbx.example.com:443').$1!.display, 'pbx.example.com');
  });

  test('plain http only when the build allows it', () {
    expect(ServerAddress.parse('http://10.0.2.2:3376').$2, AddressProblem.plainHttp);
    final (address, problem) = ServerAddress.parse('http://10.0.2.2:3376', allowPlainHttp: true);
    expect(problem, isNull);
    expect(address!.secure, isFalse);
    expect(address.socket('/ws/console-events').toString(), 'ws://10.0.2.2:3376/ws/console-events');
  });

  test('what is no address is refused', () {
    expect(ServerAddress.parse('').$2, AddressProblem.empty);
    expect(ServerAddress.parse('ftp://pbx.example.com').$2, AddressProblem.invalid);
    expect(ServerAddress.parse('https://user:pw@pbx.example.com').$2, AddressProblem.invalid);
    expect(ServerAddress.parse('pbx.example.com/?a=1').$2, AddressProblem.invalid);
    expect(ServerAddress.parse('pbx example.com').$2, AddressProblem.invalid);
  });

  test('resolve keeps the server and sets path and query', () {
    final a = ServerAddress.parse('pbx.example.com').$1!;
    expect(a.resolve('/api/presence', {'search': '20'}).toString(), 'https://pbx.example.com/api/presence?search=20');
    expect(a.socket('/ws/sip').scheme, 'wss');
  });
}
