import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:neopbx/features/calls/call_screens.dart';
import 'package:neopbx/features/calls/call_state.dart';
import 'package:neopbx/features/recent/recent_models.dart';
import 'package:neopbx/features/recent/recent_providers.dart';
import 'package:neopbx/features/recent/recent_repository.dart';

import '../../support/golden_frame.dart';
import '../../support/harness.dart';

class _Actions implements CallActions {
  int faxes = 0;

  @override
  void takeAsFax() => faxes++;

  @override
  dynamic noSuchMethod(Invocation invocation) => null;
}

void main() {
  const party = CallParty(name: 'Nordlicht Bäckerei', number: '+49 30 23125 417');

  testWidgets('a fax call shows as a fax: the box, the page, no controls but Hang up', (tester) async {
    await pumpLook(
      tester,
      CallView(
        state: const CallViewState(
          party: party,
          phase: CallPhase.active,
          fax: CallFax(incoming: true, boxName: 'Clara Fernhill', stage: 'connected', page: 2, pagesDone: 1),
        ),
        actions: _Actions(),
      ),
      look: Look.light,
      height: 780,
    );
    expect(find.text('Incoming fax, Clara Fernhill'), findsOneWidget);
    expect(find.text('Page 2'), findsOneWidget);
    expect(find.byKey(const ValueKey('call-fax-mark')), findsOneWidget);
    for (final control in ['Mute', 'Hold', 'Keypad', 'Transfer', 'Add', 'Record', 'Take as fax']) {
      expect(find.text(control), findsNothing, reason: '$control on a fax call');
    }
    expect(find.text('Hang up'), findsOneWidget);
  });

  testWidgets('a fax going out names its box and the page of all', (tester) async {
    await pumpLook(
      tester,
      CallView(
        state: const CallViewState(
          party: party,
          phase: CallPhase.active,
          fax: CallFax(incoming: false, boxName: 'Office', stage: 'connected', page: 3, pageCount: 7),
        ),
        actions: _Actions(),
      ),
      look: Look.dark,
      height: 780,
    );
    expect(find.text('Outgoing fax, Office'), findsOneWidget);
    expect(find.text('Page 3 of 7'), findsOneWidget);
  });

  testWidgets('Take as fax is a round key of an answered call from outside, and only there', (tester) async {
    final actions = _Actions();
    await pumpLook(
      tester,
      CallView(
        state: const CallViewState(party: party, phase: CallPhase.active, takeFaxAllowed: true),
        actions: actions,
      ),
      look: Look.light,
      height: 780,
    );
    expect(find.text('Take as fax'), findsOneWidget);
    await tester.tap(find.text('Take as fax'));
    await tester.pump();
    expect(actions.faxes, 1);

    await pumpLook(
      tester,
      CallView(
        state: const CallViewState(
          party: CallParty(name: 'Lea Brandt', number: '202'),
          phase: CallPhase.active,
        ),
        actions: actions,
      ),
      look: Look.light,
      height: 780,
    );
    expect(find.text('Take as fax'), findsNothing, reason: 'a colleague is no fax machine');
  });

  testWidgets('Recent: a fax call has its own icon, a missed call that sounded like a fax says so', (tester) async {
    final now = DateTime(2026, 12, 14, 13, 30);
    final repo = FakeRecentRepository(
      items: [
        RecentCallItem(
          id: 'c1',
          kind: RecentCallKind.missed,
          name: '',
          number: '+493023125417',
          callbackNumber: '+493023125417',
          startedAt: now.subtract(const Duration(minutes: 5)),
          talkDuration: Duration.zero,
          missedAsFax: true,
        ),
        RecentCallItem(
          id: 'c2',
          kind: RecentCallKind.incoming,
          name: 'Steuerbüro Haas',
          number: '+493023125288',
          callbackNumber: '+493023125288',
          startedAt: now.subtract(const Duration(minutes: 20)),
          talkDuration: const Duration(minutes: 1),
          fax: true,
        ),
        RecentCallItem(
          id: 'c3',
          kind: RecentCallKind.missed,
          name: 'Autohaus Kranich',
          number: '+493023125771',
          callbackNumber: '+493023125771',
          startedAt: now.subtract(const Duration(minutes: 40)),
          talkDuration: Duration.zero,
        ),
      ],
    );
    await pumpApp(
      tester,
      overrides: [recentRepositoryProvider.overrideWithValue(repo), recentNowProvider.overrideWithValue(() => now)],
    );
    await tester.tap(find.text('Recent').last);
    await tester.pumpAndSettle();
    expect(find.byKey(const ValueKey('recent-missed-as-fax-c1')), findsOneWidget);
    expect(find.text('Missed call, sounded like a fax machine'), findsOneWidget);
    expect(find.byIcon(Icons.fax_outlined), findsOneWidget, reason: 'the fax call c2 and nothing else');
    expect(find.byKey(const ValueKey('recent-missed-as-fax-c3')), findsNothing, reason: 'an ordinary missed call');
  });
}
