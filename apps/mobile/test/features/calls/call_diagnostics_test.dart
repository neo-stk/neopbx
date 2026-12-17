import 'package:call_engine/call_engine.dart' as ce;
import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/features/calls/call_diagnostics.dart';

void main() {
  test('logs call states, reasons and media numbers with times, never numbers or names', () {
    var now = DateTime.utc(2026, 12, 7, 10, 0, 0, 120);
    final log = CallDiagnosticsLog(clock: () => now);
    const remote = ce.CallParty(number: '+493023125201', displayName: 'Jonas Weber');
    final snap = ce.CallSnapshot(
      id: 'sip-call-id-secret',
      direction: ce.CallDirection.outgoing,
      state: ce.CallState.ended,
      remote: remote,
      endReason: ce.CallEndReason.busy,
      sipStatusCode: 486,
      createdAt: now,
    );
    log.callState('fernhill::sip-call-id-secret', snap);
    now = now.add(const Duration(seconds: 1));
    log.registration(1, ce.RegistrationState.reconnecting, null);

    expect(log.lines, [
      '2026-12-07T10:00:00.120Z call_state call=c1 direction=outgoing state=ended reason=busy sip=486',
      '2026-12-07T10:00:01.120Z sip_registration system=1 state=reconnecting',
    ]);
    final all = log.lines.join('\n');
    expect(all, isNot(contains('3023125201')));
    expect(all, isNot(contains('Jonas')));
    expect(all, isNot(contains('secret')));

    final merged = CallDiagnosticsLog.merge(log.lines, ['2026-12-07T10:00:00.500Z telecom_endpoint type=speaker']);
    expect(merged[1], '2026-12-07T10:00:00.500Z telecom_endpoint type=speaker');
  });

  test('says where a SIP socket\'s start stalled, with its milliseconds and answer (#2311)', () {
    final log = CallDiagnosticsLog(clock: () => DateTime.utc(2026, 12, 17, 11, 49, 13, 239));
    log
      ..sipStep(1, ce.SipStep.socketOpen, 712, null)
      ..sipStep(1, ce.SipStep.registerSent, 3, null)
      ..sipStep(1, ce.SipStep.registerStalled, 6001, null)
      ..sipStep(1, ce.SipStep.registerAnswer, 41, 401)
      ..sipStep(1, ce.SipStep.serverRestart, 0, null);
    expect(log.lines, [
      '2026-12-17T11:49:13.239Z sip_step system=1 step=socketOpen ms=712',
      '2026-12-17T11:49:13.239Z sip_step system=1 step=registerSent ms=3',
      '2026-12-17T11:49:13.239Z sip_step system=1 step=registerStalled ms=6001',
      '2026-12-17T11:49:13.239Z sip_step system=1 step=registerAnswer ms=41 status=401',
      '2026-12-17T11:49:13.239Z sip_step system=1 step=serverRestart ms=0',
    ]);
  });

  test('keeps only the newest lines', () {
    final log = CallDiagnosticsLog(clock: () => DateTime.utc(2026, 12, 7), capacity: 2);
    for (var i = 0; i < 5; i++) {
      log.record('e$i');
    }
    expect(log.lines.map((l) => l.split(' ').last), ['e3', 'e4']);
  });
}
