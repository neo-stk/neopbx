import 'dart:async';

import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:neopbx/app/providers.dart';
import 'package:neopbx/core/api/api_caller.dart';
import 'package:neopbx/core/events/live_events.dart';
import 'package:neopbx/design/design.dart';
import 'package:neopbx/features/calls/call_providers.dart';
import 'package:neopbx/features/team/team_models.dart';
import 'package:neopbx/features/team/team_providers.dart';
import 'package:neopbx/features/team/team_repository.dart';

import '../../support/harness.dart';

class _SpyCalls implements CallStarter {
  final placed = <String>[];

  @override
  Future<void> call(String target) async => placed.add(target);
}

class _SpyVideo implements VideoCallStarter {
  final started = <String>[];

  @override
  Future<void> startVideo(String target) async => started.add(target);
}

void main() {
  testWidgets('team shows empty and error-with-retry states', (tester) async {
    await pumpApp(tester, overrides: [teamRepositoryProvider.overrideWithValue(FakeTeamRepository.empty())]);
    await tester.tap(find.text('Team'));
    await tester.pumpAndSettle();
    expect(find.text('No colleagues to show'), findsOneWidget);

    final flaky = FakeTeamRepository.sample()..loadError = StateError('offline');
    await pumpApp(tester, overrides: [teamRepositoryProvider.overrideWithValue(flaky)]);
    await tester.tap(find.text('Team'));
    await tester.pumpAndSettle();
    expect(find.text('The colleagues could not be loaded.'), findsOneWidget);

    flaky.loadError = null;
    await tester.tap(find.text('Try again'));
    await tester.pumpAndSettle();
    expect(find.text('Jonas Weber'), findsOneWidget);

    final forbidden = FakeTeamRepository.empty()
      ..loadError = const ApiException(ApiFailure.refused, status: 403, message: 'Presence is disabled.');
    await pumpApp(tester, overrides: [teamRepositoryProvider.overrideWithValue(forbidden)]);
    await tester.tap(find.text('Team'));
    await tester.pumpAndSettle();
    expect(find.byIcon(NeoIcons.lock), findsOneWidget);
    expect(find.text('Presence is disabled.'), findsOneWidget);
    expect(find.text('Try again'), findsNothing);
  });

  testWidgets('team filters by search, department, favourites, updates presence and queues live', (tester) async {
    final events = StreamController<LiveMessage>.broadcast();
    addTearDown(events.close);
    final repo = FakeTeamRepository.sample();

    await pumpApp(
      tester,
      overrides: [
        teamRepositoryProvider.overrideWithValue(repo),
        liveEventMessagesProvider.overrideWith((ref) => events.stream),
      ],
    );
    await tester.tap(find.text('Team'));
    await tester.pumpAndSettle();

    // Favourites, Everyone, status text, custom status label and queues appear.
    expect(find.text('My queues'), findsOneWidget);
    expect(find.text('Free, 2 waiting'), findsOneWidget);
    expect(find.text('Favourites'), findsOneWidget);
    expect(find.text('Everyone'), findsOneWidget);
    expect(find.text('Back at 14:00'), findsOneWidget);
    await tester.scrollUntilVisible(find.text('Lunch'), 200, scrollable: find.byType(Scrollable).first);
    expect(find.text('Lunch'), findsOneWidget);
    await tester.scrollUntilVisible(find.byType(TextField), -300, scrollable: find.byType(Scrollable).first);
    await tester.pumpAndSettle();

    // Live extension.presence updates Jonas from Available to On a call.
    events.add(
      LiveMessage('extension.presence', DateTime.now(), const {
        'type': 'extension.presence',
        'extension': {'id': 'ext-201', 'extension': '201', 'state': 'on_call', 'registered_devices': 1},
      }),
    );
    await tester.pumpAndSettle();
    expect(find.bySemanticsLabel(RegExp('Jonas Weber.*On a call')), findsOneWidget);

    // The status the person set comes with the same event.
    events.add(
      LiveMessage('extension.presence', DateTime.now(), const {
        'type': 'extension.presence',
        'extension': {
          'id': 'ext-201',
          'state': 'idle',
          'status': 'away',
          'status_message': 'At the customer',
          'registered_devices': 1,
        },
      }),
    );
    await tester.pumpAndSettle();
    expect(find.text('At the customer'), findsOneWidget);

    // Live queue.changed reloads waiting callers count.
    repo.snapshot = repo.snapshot.copyWith(
      queues: const AgentQueuesStatus(
        queues: [
          AgentQueueItem(
            queueId: 'q-support',
            number: '600',
            name: 'Support',
            loggedIn: true,
            state: 'available',
            waiting: 5,
          ),
          AgentQueueItem(
            queueId: 'q-sales',
            number: '610',
            name: 'Sales',
            loggedIn: false,
            state: 'logged_out',
            waiting: 0,
          ),
        ],
        loggedInQueues: 1,
        totalQueues: 2,
      ),
    );
    events.add(LiveMessage('queue.changed', DateTime.now(), const {'type': 'queue.changed'}));
    await tester.pumpAndSettle();
    expect(find.text('Free, 5 waiting'), findsOneWidget);

    // Queue controls: Take a break -> End break, toggle individual queue, Log into all.
    await tester.tap(find.text('Take a break'));
    await tester.pumpAndSettle();
    expect(find.text('End break'), findsOneWidget);
    expect(find.text('On a break, 5 waiting'), findsOneWidget);

    await tester.tap(find.text('End break'));
    await tester.pumpAndSettle();
    expect(find.text('Take a break'), findsOneWidget);

    await tester.tap(find.text('Log into all'));
    await tester.pumpAndSettle();
    // With every queue on, only Log out of all is left: the switches say the rest.
    expect(find.text('Log into all'), findsNothing);
    expect(find.text('Log out of all'), findsOneWidget);
    expect(find.textContaining('of 2 active'), findsNothing);

    // Department filter narrows visible colleagues.
    await tester.tap(find.bySemanticsLabel('Sales'));
    await tester.pumpAndSettle();
    expect(find.text('Mira Novak'), findsOneWidget);
    expect(find.text('Jonas Weber'), findsNothing);

    await tester.tap(find.bySemanticsLabel('All departments'));
    await tester.pumpAndSettle();

    // Favourites-only toggle hides non-favourites.
    await tester.tap(find.bySemanticsLabel('Show favourites only'));
    await tester.pumpAndSettle();
    expect(find.text('Jonas Weber'), findsOneWidget);
    expect(find.text('Mira Novak'), findsNothing);
    await tester.tap(find.bySemanticsLabel('Show favourites only'));
    await tester.pumpAndSettle();

    // Search matches by department, number and name, and shows empty text when nothing matches.
    await tester.enterText(find.byType(TextField), '301');
    await tester.pumpAndSettle();
    expect(find.text('Ben Schulz'), findsOneWidget);
    expect(find.text('Jonas Weber'), findsNothing);

    await tester.enterText(find.byType(TextField), 'nobody-here');
    await tester.pumpAndSettle();
    expect(find.text('Nobody in the team matches.'), findsOneWidget);
  });

  testWidgets('person sheet supports call, chat, video, extra numbers, copy and favourite toggle', (tester) async {
    final spyCalls = _SpyCalls();
    final spyVideo = _SpyVideo();
    String? clipboardText;
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(
      SystemChannels.platform,
      (call) async {
        if (call.method == 'Clipboard.setData') {
          clipboardText = (call.arguments as Map<Object?, Object?>)['text'] as String?;
        }
        return null;
      },
    );
    addTearDown(
      () => TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(
        SystemChannels.platform,
        null,
      ),
    );

    final repo = FakeTeamRepository.sample(withQueues: false);
    await pumpApp(
      tester,
      overrides: [
        teamRepositoryProvider.overrideWithValue(repo),
        callStarterProvider.overrideWithValue(spyCalls),
        videoCallStarterProvider.overrideWithValue(spyVideo),
      ],
    );
    await tester.tap(find.text('Team'));
    await tester.pumpAndSettle();

    // Open Jonas Weber's sheet.
    await tester.tap(find.text('Jonas Weber'));
    await tester.pumpAndSettle();
    expect(find.text('+49 30 23125 201'), findsOneWidget);

    // Copy extra number.
    await tester.tap(find.bySemanticsLabel('Copy number').last);
    await tester.pumpAndSettle();
    expect(clipboardText, '+49 30 23125 201');
    expect(find.text('Copied to clipboard'), findsOneWidget);

    // Toggle favourite off.
    await tester.tap(find.text('Favourite'));
    await tester.pumpAndSettle();
    expect(repo.snapshot.favouriteIds.contains('ext-201'), isFalse);

    // Start video call.
    await tester.tap(find.text('Video'));
    await tester.pumpAndSettle();
    expect(spyVideo.started, ['201']);

    // Reopen sheet and start voice call.
    await tester.tap(find.text('Jonas Weber'));
    await tester.pumpAndSettle();
    await tester.tap(find.widgetWithText(NeoButton, 'Call'));
    await tester.pumpAndSettle();
    expect(spyCalls.placed, ['201']);

    // Reopen sheet and navigate to Chat.
    await tester.tap(find.text('Jonas Weber'));
    await tester.pumpAndSettle();
    await tester.tap(find.widgetWithText(NeoButton, 'Chat'));
    await tester.pumpAndSettle();
    expect(find.text('No conversations yet'), findsOneWidget);
  });

  testWidgets('team localizes number kinds, does not double search hint, and writes queue line naturally', (
    tester,
  ) async {
    final repo = FakeTeamRepository.sample();
    await pumpApp(tester, overrides: [teamRepositoryProvider.overrideWithValue(repo)]);
    await tester.tap(find.text('Team'));
    await tester.pumpAndSettle();

    // Search field does not duplicate its label as an inner hint.
    final searchField = tester.widget<NeoTextField>(find.byType(NeoTextField));
    expect(searchField.label, 'Search the team');
    expect(searchField.hint, isNull);

    // Queue line uses natural sentence casing ("Logged out, nobody waiting", not "Logged out, Nobody waiting").
    expect(find.text('Logged out, nobody waiting'), findsOneWidget);
    expect(find.text('Logged out, Nobody waiting'), findsNothing);

    // Extra number kind is localized ("Mobile", not raw "mobile").
    await tester.tap(find.text('Jonas Weber'));
    await tester.pumpAndSettle();
    expect(find.text('Mobile'), findsOneWidget);
    expect(find.text('mobile'), findsNothing);

    // In German, extra number kind and queue line both come from de.json.
    await pumpApp(tester, locale: const Locale('de'), overrides: [teamRepositoryProvider.overrideWithValue(repo)]);
    await tester.tap(find.byIcon(NeoIcons.team));
    await tester.pumpAndSettle();
    expect(find.text('Abgemeldet, niemand wartet'), findsOneWidget);
    await tester.tap(find.text('Jonas Weber'));
    await tester.pumpAndSettle();
    expect(find.text('Mobil'), findsOneWidget);
    expect(find.text('mobile'), findsNothing);
  });

  testWidgets('team adapts to tablet split-view, RTL Arabic, 200% text and meets accessibility guidelines', (
    tester,
  ) async {
    final repo = FakeTeamRepository.sample();

    // Tablet landscape shows dial pad + team list + person detail side by side, with outline Call button.
    await pumpApp(
      tester,
      size: const Size(1180, 820),
      pixelRatio: 2,
      overrides: [teamRepositoryProvider.overrideWithValue(repo)],
    );
    await tester.tap(find.text('Team'));
    await tester.pumpAndSettle();
    expect(find.text('Jonas Weber'), findsWidgets);
    final callBtn = tester.widget<NeoButton>(find.widgetWithText(NeoButton, 'Call'));
    expect(callBtn.kind, NeoButtonKind.fill, reason: 'dial pad already holds the one lime button on tablet');
    expect(tester.takeException(), isNull);

    // Tablet portrait, 200% text and Arabic RTL render without errors.
    for (final (size, scale, locale) in [
      (const Size(768, 1024), 1.0, null),
      (const Size(390, 844), 2.0, null),
      (const Size(390, 844), 1.0, const Locale('ar')),
    ]) {
      await pumpApp(
        tester,
        size: size,
        textScale: scale,
        locale: locale,
        pixelRatio: 2,
        overrides: [teamRepositoryProvider.overrideWithValue(repo)],
      );
      if (size.shortestSide < 600) {
        await tester.tap(find.byIcon(NeoIcons.team));
      } else {
        await tester.tap(find.text('Team'));
      }
      await tester.pumpAndSettle();
      expect(tester.takeException(), isNull, reason: '$size scale=$scale locale=$locale');
    }

    // Tap target and label guidelines on Team tab (colour-pair contrast is
    // checked in test/design/contrast_test.dart; textContrastGuideline misreads
    // anti-aliased 12 px pixels on Linux).
    final handle = tester.ensureSemantics();
    await pumpApp(
      tester,
      overrides: [teamRepositoryProvider.overrideWithValue(FakeTeamRepository.sample(withQueues: false))],
    );
    await tester.tap(find.text('Team'));
    await tester.pumpAndSettle();
    await expectLater(tester, meetsGuideline(iOSTapTargetGuideline));
    await expectLater(tester, meetsGuideline(labeledTapTargetGuideline));
    handle.dispose();
  });

  testWidgets('an extension the list leaves out loads the team once, not on every event', (tester) async {
    final events = StreamController<LiveMessage>.broadcast();
    addTearDown(events.close);
    final repo = _CountingTeamRepository();
    await pumpApp(
      tester,
      overrides: [
        teamRepositoryProvider.overrideWithValue(repo),
        liveEventMessagesProvider.overrideWith((ref) => events.stream),
      ],
    );
    await tester.tap(find.text('Team'));
    await tester.pumpAndSettle();
    final before = repo.loads;
    for (final state in ['ringing', 'on_call', 'idle']) {
      events.add(
        LiveMessage('extension.presence', DateTime.now(), {
          'type': 'extension.presence',
          'extension': {'id': 'ext-hidden', 'extension': '299', 'state': state, 'registered_devices': 1},
        }),
      );
      await tester.pumpAndSettle();
    }
    expect(repo.loads - before, 1);
  });
}

class _CountingTeamRepository extends FakeTeamRepository {
  _CountingTeamRepository() : super(snapshot: FakeTeamRepository.sample().snapshot);

  int loads = 0;

  @override
  Future<TeamSnapshot> load() {
    loads++;
    return super.load();
  }
}
