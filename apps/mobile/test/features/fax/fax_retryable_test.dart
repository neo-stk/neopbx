import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/features/fax/fax_models.dart';

void main() {
  // A failed fax whose reason allows a new try (busy line).
  Map<String, Object?> failedBusy({Object? retryable}) => {
    'id': 52,
    'direction': 'out',
    'status': 'failed',
    'stage': 'failed',
    'error': 'busy',
    'remote_number': '+49 30 23125 640',
    'created_at': '2026-12-16T09:00:00.000Z',
    'retryable': ?retryable,
  };

  test("Send again follows the server's retryable (#1584)", () {
    // The sender lost their extension or left: the server would refuse.
    expect(FaxItem.fromJson(failedBusy(retryable: false)).retryable, isFalse);
    expect(FaxItem.fromJson(failedBusy(retryable: true)).retryable, isTrue);
    // A server without the member: the reason alone decides, as before.
    expect(FaxItem.fromJson(failedBusy()).retryable, isTrue);
  });

  test('a retryable the server takes back on a change hides Send again', () {
    final fax = FaxItem.fromJson(failedBusy(retryable: true));
    expect(fax.merge({'retryable': false}).retryable, isFalse);
    expect(fax.merge({'pages': 2}).retryable, isTrue, reason: 'a change without the member keeps it');
  });

  test('the server never makes a reason that cannot pass retryable', () {
    final fax = FaxItem.fromJson({...failedBusy(retryable: true), 'error': 'not_a_fax'});
    expect(fax.retryable, isFalse);
  });
}
