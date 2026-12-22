import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/features/sign_in/enrolment_uri.dart';

void main() {
  final secret = 'ab' * 32;

  test('reads the invitation link the server makes, with its fields in any order', () {
    for (final raw in [
      'https://pbx.fernhill.example/invite#secret=$secret&v=1',
      'https://pbx.fernhill.example/invite#v=1&secret=$secret',
      '  https://PBX.fernhill.example/invite#v=1&secret=$secret\n',
      // A console built for a base path
      'https://pbx.fernhill.example/pbx/invite#v=1&secret=$secret',
    ]) {
      final (link, problem) = parseSetupUri(raw);
      expect(problem, isNull, reason: raw);
      expect(link!.isInvitation, isTrue);
      expect(link.server.origin, 'https://pbx.fernhill.example');
      expect(link.secret, secret);
      expect(link.toString(), isNot(contains(secret)));
    }
  });

  test('reads the app link the browser page hands over', () {
    final (link, problem) = parseSetupUri(
      'neopbx://invite#v=1&server=https%3A%2F%2Fpbx.fernhill.example%3A8443&secret=$secret',
    );
    expect(problem, isNull);
    expect(link!.isInvitation, isTrue);
    expect(link.server.origin, 'https://pbx.fernhill.example:8443');
  });

  test('an enrolment stays an enrolment', () {
    final (link, problem) = parseSetupUri(
      'neopbx://enrol#v=1&server=https%3A%2F%2Fpbx.fernhill.example&secret=${'c' * 24}',
    );
    expect(problem, isNull);
    expect(link!.isInvitation, isFalse);
  });

  test('refuses anything else', () {
    final bad = <String>[
      'https://pbx.fernhill.example/set-password#$secret',
      'https://pbx.fernhill.example/invite',
      'https://pbx.fernhill.example/invite?x=1#v=1&secret=$secret',
      'https://pbx.fernhill.example/invite#v=1&secret=${'ab' * 31}',
      'https://pbx.fernhill.example/invite#v=1&secret=${'AB' * 32}',
      'https://pbx.fernhill.example/invite#v=1&secret=$secret&secret=$secret',
      'https://pbx.fernhill.example/invite#v=1&secret=$secret&extra=1',
      'https://user@pbx.fernhill.example/invite#v=1&secret=$secret',
      'https://pbx.fernhill.example/invite/#v=1&secret=$secret',
      'neopbx://invite#v=1&secret=$secret',
      'neopbx://invite#v=1&server=https%3A%2F%2Fpbx.fernhill.example%2Fx&secret=$secret',
      'neopbx://elsewhere#v=1&server=https%3A%2F%2Fpbx.fernhill.example&secret=$secret',
      'ftp://pbx.fernhill.example/invite#v=1&secret=$secret',
    ];
    for (final raw in bad) {
      expect(parseSetupUri(raw).$1, isNull, reason: raw);
    }
    expect(
      parseSetupUri('https://pbx.fernhill.example/invite#v=2&secret=$secret').$2,
      EnrolmentParseProblem.unsupportedVersion,
    );
  });

  test('plain http only for a loopback test server when the build allows it', () {
    final remote = 'http://pbx.fernhill.example/invite#v=1&secret=$secret';
    final local = 'http://127.0.0.1:8080/invite#v=1&secret=$secret';
    expect(parseSetupUri(remote).$2, EnrolmentParseProblem.plainHttp);
    expect(parseSetupUri(local).$1, isNull);
    expect(parseSetupUri(remote, allowPlainHttp: true).$1, isNull);
    expect(parseSetupUri(local, allowPlainHttp: true).$1!.server.origin, 'http://127.0.0.1:8080');
  });

  test('a setup file can hold an invitation', () {
    final raw = 'https://pbx.fernhill.example/invite#v=1&secret=$secret';
    expect(parseEnrolmentFile('$raw\n').$1!.isInvitation, isTrue);
    expect(parseEnrolmentFile('{"link": "$raw"}').$1!.isInvitation, isTrue);
  });
}
