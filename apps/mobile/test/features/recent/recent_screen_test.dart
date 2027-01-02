import 'dart:async';

import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:neopbx/app/providers.dart';
import 'package:neopbx/core/api/api_caller.dart';
import 'package:neopbx/core/events/live_events.dart';
import 'package:neopbx/core/platform/device_contacts.dart';
import 'package:neopbx/core/platform/recording_audio.dart';
import 'package:neopbx/design/design.dart';
import 'package:neopbx/features/calls/call_providers.dart';
import 'package:neopbx/features/recent/recent_models.dart';
import 'package:neopbx/features/recent/recent_providers.dart';
import 'package:neopbx/features/recent/recent_repository.dart';

import '../../support/harness.dart';

class _SpyCalls implements CallStarter {
  final placed = <String>[];

  @override
  Future<void> call(String target) async => placed.add(target);
}

void main() {
  final fixedNow = DateTime(2026, 12, 7, 10, 0);

  testWidgets('recent shows empty, error with retry and no-extension states', (tester) async {
    // Empty state on phone offers "Open the dial pad".
    await pumpApp(tester, overrides: [recentRepositoryProvider.overrideWithValue(FakeRecentRepository.empty())]);
    await tester.tap(find.text('Recent'));
    await tester.pumpAndSettle();
    expect(find.text('No calls yet'), findsOneWidget);
    expect(find.text('Open the dial pad'), findsOneWidget);

    // Error state recovers on Retry.
    final flaky = FakeRecentRepository.sample(now: fixedNow)..loadError = StateError('boom');
    await pumpApp(
      tester,
      overrides: [
        recentRepositoryProvider.overrideWithValue(flaky),
        recentNowProvider.overrideWithValue(() => fixedNow),
      ],
    );
    await tester.tap(find.text('Recent'));
    await tester.pumpAndSettle();
    expect(find.text('The calls could not be loaded.'), findsOneWidget);
    flaky.loadError = null;
    await tester.tap(find.text('Try again'));
    await tester.pumpAndSettle();
    expect(find.text('Praxis Dr. Albrecht'), findsOneWidget);

    // No extension state.
    await pumpApp(
      tester,
      overrides: [recentRepositoryProvider.overrideWithValue(FakeRecentRepository(noExtension: true))],
    );
    await tester.tap(find.text('Recent'));
    await tester.pumpAndSettle();
    expect(find.text('Your account has no extension yet.'), findsOneWidget);

    // 403 renders lock notice without a Retry button.
    final forbiddenRepo = FakeRecentRepository.empty()
      ..loadError = const ApiException(ApiFailure.refused, status: 403, message: 'You may not view calls.');
    await pumpApp(tester, overrides: [recentRepositoryProvider.overrideWithValue(forbiddenRepo)]);
    await tester.tap(find.text('Recent'));
    await tester.pumpAndSettle();
    expect(find.byIcon(NeoIcons.lock), findsOneWidget);
    expect(find.text('You may not view calls.'), findsOneWidget);
    expect(find.text('Try again'), findsNothing);
  });

  testWidgets('recent groups by day, filters, paginates, updates live and clears missed tab count', (tester) async {
    final events = StreamController<LiveMessage>.broadcast();
    addTearDown(events.close);

    final base = FakeRecentRepository.sample(now: fixedNow);
    // Add enough extra items to verify pagination past pageSize (30).
    final extra = [
      for (var i = 0; i < 32; i++)
        RecentCallItem(
          id: 'extra-$i',
          kind: RecentCallKind.outgoing,
          name: 'Colleague $i',
          number: '${300 + i}',
          callbackNumber: '${300 + i}',
          startedAt: fixedNow.subtract(Duration(days: 5, minutes: i)),
          talkDuration: const Duration(seconds: 30),
        ),
    ];
    final repo = FakeRecentRepository(items: [...base.items, ...extra], details: base.details);

    await pumpApp(
      tester,
      overrides: [
        recentRepositoryProvider.overrideWithValue(repo),
        recentNowProvider.overrideWithValue(() => fixedNow),
        liveEventMessagesProvider.overrideWith((ref) => events.stream),
      ],
    );

    // Two unseen missed calls appear on the Recent tab badge before opening it.
    expect(find.descendant(of: find.byKey(const Key('recent_tab_badge')), matching: find.text('2')), findsOneWidget);

    // Opening Recent clears the unseen missed count.
    await tester.tap(find.text('Recent'));
    await tester.pumpAndSettle();
    expect(find.text('Recent'), findsOneWidget);
    expect(find.byKey(const Key('recent_tab_badge')), findsNothing);

    // Day groups and formatted numbers appear.
    expect(find.text('Today'), findsOneWidget);
    expect(find.text('Yesterday'), findsOneWidget);
    expect(find.text('Praxis Dr. Albrecht'), findsOneWidget);
    // The arrow says it was missed; the second line is the number alone, whole.
    expect(find.text('030 23125 234'), findsOneWidget);
    expect(find.text('Missed, 030 23125 234'), findsNothing);

    // Filter chips narrow the list.
    await tester.tap(find.bySemanticsLabel('Missed'));
    await tester.pumpAndSettle();
    expect(find.text('Praxis Dr. Albrecht'), findsOneWidget);
    expect(find.text('Lea Brandt'), findsNothing);

    await tester.tap(find.bySemanticsLabel('All'));
    await tester.pumpAndSettle();

    // Pagination loads page 2 automatically on scroll; verify the 32nd extra item loads.
    await tester.scrollUntilVisible(find.text('Colleague 31'), 500, scrollable: find.byType(Scrollable).first);
    await tester.pumpAndSettle();
    expect(find.text('Colleague 31'), findsOneWidget);

    // Live call.ended refreshes the list and shows the new call.
    repo.items = [
      RecentCallItem(
        id: 'call-live-new',
        kind: RecentCallKind.missed,
        name: 'Kanzlei Voss & Partner',
        number: '+493023125682',
        callbackNumber: '+493023125682',
        startedAt: fixedNow.add(const Duration(minutes: 1)),
        talkDuration: Duration.zero,
      ),
      ...repo.items,
    ];
    events.add(LiveMessage('call.ended', fixedNow.add(const Duration(minutes: 1)), const {'type': 'call.ended'}));
    await tester.pumpAndSettle();
    await tester.drag(find.byType(ListView).first, const Offset(0, 3000));
    await tester.pumpAndSettle();
    expect(find.text('Kanzlei Voss & Partner'), findsOneWidget);
  });

  testWidgets('call detail runs call back, chat, copy, add to contacts, recording player and transcript seek', (
    tester,
  ) async {
    final spyCalls = _SpyCalls();
    final player = FakeRecordingAudioPlayer();
    addTearDown(player.dispose);
    final contacts = FakeDeviceContacts(permission: ContactsPermission.unknown, grantOnRequest: true);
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

    final repo = FakeRecentRepository.sample(now: fixedNow);
    await pumpApp(
      tester,
      overrides: [
        recentRepositoryProvider.overrideWithValue(repo),
        recentNowProvider.overrideWithValue(() => fixedNow),
        callStarterProvider.overrideWithValue(spyCalls),
        recordingAudioPlayerProvider.overrideWithValue(player),
        deviceContactsProvider.overrideWithValue(contacts),
      ],
    );

    await tester.tap(find.text('Recent'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Nordlicht Bäckerei'));
    await tester.pumpAndSettle();

    // Facts, formatted number and recording appear; good quality stays hidden.
    expect(find.text('+49 30 23125 417'), findsOneWidget);
    expect(find.text('Support'), findsOneWidget);
    expect(find.text('Phone'), findsOneWidget);
    expect(find.text('04:12'), findsWidgets);
    expect(find.text('Quality'), findsNothing);
    expect(find.textContaining('MOS'), findsNothing);
    expect(find.textContaining('RTT'), findsNothing);
    expect(find.textContaining('jitter'), findsNothing);

    // Call back uses callStarterProvider.
    await tester.tap(find.text('Call back'));
    await tester.pumpAndSettle();
    expect(spyCalls.placed, ['+493023125417']);

    // Copy number writes formatted number to clipboard.
    await tester.scrollUntilVisible(find.text('Copy number'), 300, scrollable: find.byType(Scrollable).first);
    await tester.tap(find.text('Copy number'));
    await tester.pumpAndSettle();
    expect(clipboardText, '+49 30 23125 417');
    expect(find.text('Copied to clipboard'), findsOneWidget);

    // Add to contacts requests permission and saves locally.
    await tester.tap(find.text('Add to contacts'));
    await tester.pumpAndSettle();
    expect(contacts.added, hasLength(1));
    expect(contacts.added.single.$1, 'Nordlicht Bäckerei');
    expect(find.text('Saved to contacts'), findsOneWidget);

    // Recording playback loads audio lazily, switches speaker/earpiece and seeks on transcript turn tap.
    await tester.scrollUntilVisible(find.bySemanticsLabel('Play'), 300, scrollable: find.byType(Scrollable).first);
    expect(repo.fetchedAudioIds, isEmpty);
    await tester.tap(find.bySemanticsLabel('Play'));
    await tester.pumpAndSettle();
    expect(repo.fetchedAudioIds, ['rec-2']);
    expect(player.state.isPlaying, isTrue);

    await tester.tap(find.bySemanticsLabel('Earpiece'));
    await tester.pumpAndSettle();
    expect(player.state.route, AudioOutputRoute.speaker);

    await tester.scrollUntilVisible(
      find.textContaining('Thursday at nine is open'),
      300,
      scrollable: find.byType(Scrollable).first,
    );
    await tester.tap(find.textContaining('Thursday at nine is open'));
    await tester.pumpAndSettle();
    expect(player.state.position, const Duration(milliseconds: 10200));

    // Chat navigates to the shell's /chat route and leaving call detail stops recording playback.
    final chatBtn = find.widgetWithText(NeoButton, 'Chat');
    await tester.scrollUntilVisible(chatBtn, -400, scrollable: find.byType(Scrollable).first);
    await tester.tap(chatBtn);
    await tester.pumpAndSettle();
    expect(find.text('No conversations yet'), findsOneWidget);
    expect(player.state.isPlaying, isFalse);
    expect(player.state.recordingId, isNull);
  });

  testWidgets('call detail omits good quality and shows one localized amber sentence for troubled calls', (
    tester,
  ) async {
    final repo = FakeRecentRepository.sample(now: fixedNow);
    await pumpApp(
      tester,
      overrides: [
        recentRepositoryProvider.overrideWithValue(repo),
        recentNowProvider.overrideWithValue(() => fixedNow),
      ],
    );
    await tester.tap(find.text('Recent'));
    await tester.pumpAndSettle();

    // Good call: no Quality row, no QualityBars, no acronyms.
    await tester.tap(find.text('Nordlicht Bäckerei'));
    await tester.pumpAndSettle();
    expect(find.text('Quality'), findsNothing);
    expect(find.byType(QualityBars), findsNothing);
    expect(find.textContaining('MOS'), findsNothing);
    expect(find.textContaining('RTT'), findsNothing);
    expect(find.textContaining('jitter'), findsNothing);

    // Troubled call (packet loss): amber bars and one plain sentence without acronyms.
    await tester.tap(find.bySemanticsLabel('Back'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Lea Brandt'));
    await tester.pumpAndSettle();
    expect(find.text('Quality'), findsOneWidget);
    expect(tester.widget<QualityBars>(find.byType(QualityBars)).weak, isTrue);
    final lossFinder = find.text('Weak connection: your network is losing audio');
    final lossText = tester.widget<Text>(lossFinder);
    expect(lossText.style?.color, tester.element(lossFinder).neo.amber);
    expect(find.textContaining('MOS'), findsNothing);
    expect(find.textContaining('RTT'), findsNothing);
    expect(find.textContaining('jitter'), findsNothing);

    // Troubled call with latency in German: translated sentence in amber.
    final delayedCall = RecentCallItem(
      id: 'call-delay',
      kind: RecentCallKind.incoming,
      name: 'Jonas Weber',
      number: '201',
      callbackNumber: '201',
      startedAt: fixedNow,
      talkDuration: const Duration(seconds: 40),
    );
    final deRepo = FakeRecentRepository(
      items: [delayedCall],
      details: {
        delayedCall.id: RecentCallDetail(
          call: delayedCall,
          quality: const CallQualityInfo(level: 'fair', mos: 3.7, reason: 'latency', rttMs: 280),
        ),
      },
    );
    await pumpApp(
      tester,
      locale: const Locale('de'),
      overrides: [
        recentRepositoryProvider.overrideWithValue(deRepo),
        recentNowProvider.overrideWithValue(() => fixedNow),
      ],
    );
    await tester.tap(find.byIcon(NeoIcons.recent));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Jonas Weber'));
    await tester.pumpAndSettle();
    final deFinder = find.text('Schwache Verbindung: deine Stimme kommt verspätet an');
    final deText = tester.widget<Text>(deFinder);
    expect(deText.style?.color, tester.element(deFinder).neo.amber);
    expect(find.textContaining('MOS'), findsNothing);
    expect(find.textContaining('RTT'), findsNothing);
  });

  testWidgets('call detail handles 403 on recording audio and transcription without retry controls', (tester) async {
    final c = RecentCallItem(
      id: 'call-rec',
      kind: RecentCallKind.incoming,
      name: 'Nordlicht Bäckerei',
      number: '+493023125417',
      callbackNumber: '+493023125417',
      startedAt: fixedNow,
      talkDuration: const Duration(minutes: 1),
      hasRecording: true,
    );
    final repo = FakeRecentRepository(
      items: [c],
      details: {
        c.id: RecentCallDetail(
          call: c,
          recordings: const [
            CallRecordingItem(
              id: 'rec-forbidden',
              state: 'ready',
              duration: Duration(minutes: 1),
              transcript: RecordingTranscript(state: 'none'),
            ),
          ],
        ),
      },
      audioError: const ApiException(ApiFailure.refused, status: 403, message: 'Recording access denied.'),
    )..transcribeError = const ApiException(ApiFailure.refused, status: 403, message: 'Transcription denied.');

    await pumpApp(
      tester,
      overrides: [
        recentRepositoryProvider.overrideWithValue(repo),
        recentNowProvider.overrideWithValue(() => fixedNow),
      ],
    );
    await tester.tap(find.text('Recent'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Nordlicht Bäckerei'));
    await tester.pumpAndSettle();

    await tester.scrollUntilVisible(find.bySemanticsLabel('Play'), 300, scrollable: find.byType(Scrollable).first);
    await tester.tap(find.bySemanticsLabel('Play'));
    await tester.pumpAndSettle();
    expect(find.text('Recording access denied.'), findsOneWidget);
    expect(find.bySemanticsLabel('Play'), findsNothing);

    await tester.scrollUntilVisible(find.text('Transcribe'), 300, scrollable: find.byType(Scrollable).first);
    await tester.tap(find.text('Transcribe'));
    await tester.pumpAndSettle();
    expect(find.text('Transcription denied.'), findsOneWidget);
    expect(find.text('Transcribe'), findsNothing);
  });

  testWidgets('add to contacts explains when permission is denied', (tester) async {
    final contacts = FakeDeviceContacts(permission: ContactsPermission.unknown, grantOnRequest: false);
    await pumpApp(
      tester,
      overrides: [
        recentRepositoryProvider.overrideWithValue(FakeRecentRepository.sample(now: fixedNow)),
        recentNowProvider.overrideWithValue(() => fixedNow),
        deviceContactsProvider.overrideWithValue(contacts),
      ],
    );
    await tester.tap(find.text('Recent'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Praxis Dr. Albrecht'));
    await tester.pumpAndSettle();
    await tester.scrollUntilVisible(find.text('Add to contacts'), 300, scrollable: find.byType(Scrollable).first);
    await tester.tap(find.text('Add to contacts'));
    await tester.pumpAndSettle();
    expect(contacts.added, isEmpty);
    expect(find.textContaining('Allow contacts'), findsOneWidget);
  });

  testWidgets('add to contacts opens the system contact sheet without requesting read permission or duplicating', (
    tester,
  ) async {
    final contacts = FakeDeviceContacts(
      permission: ContactsPermission.denied,
      nextAddResult: AddContactResult.cancelled,
    );
    await pumpApp(
      tester,
      overrides: [
        recentRepositoryProvider.overrideWithValue(FakeRecentRepository.sample(now: fixedNow)),
        recentNowProvider.overrideWithValue(() => fixedNow),
        deviceContactsProvider.overrideWithValue(contacts),
      ],
    );
    await tester.tap(find.text('Recent'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Praxis Dr. Albrecht'));
    await tester.pumpAndSettle();
    await tester.scrollUntilVisible(find.text('Add to contacts'), 300, scrollable: find.byType(Scrollable).first);

    // Cancelling the system sheet saves nothing and shows no saved/denied notice.
    await tester.tap(find.text('Add to contacts'));
    await tester.pumpAndSettle();
    expect(contacts.requestPermissionCalls, 0);
    expect(contacts.openedSheets, [('Praxis Dr. Albrecht', '03023125234')]);
    expect(contacts.added, isEmpty);
    expect(find.text('Saved to contacts'), findsNothing);
    expect(find.textContaining('Allow contacts'), findsNothing);

    // Tapping Add to contacts twice when the person saves opens the sheet twice without creating duplicate contacts.
    contacts.nextAddResult = AddContactResult.saved;
    await tester.tap(find.text('Add to contacts'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Add to contacts'));
    await tester.pumpAndSettle();
    expect(contacts.openedSheets, hasLength(3));
    expect(contacts.contacts, hasLength(1));
    expect(find.text('Saved to contacts'), findsOneWidget);
  });

  testWidgets('another filter closes a call that is not in its list, also when a refresh from before answers later', (
    tester,
  ) async {
    final outgoing = FakeRecentRepository.sample(now: fixedNow).items
        .firstWhere((call) => call.kind == RecentCallKind.outgoing);
    final container = await pumpApp(
      tester,
      size: const Size(1180, 820),
      overrides: [
        recentRepositoryProvider.overrideWithValue(FakeRecentRepository(items: [outgoing])),
        recentNowProvider.overrideWithValue(() => fixedNow),
      ],
    );
    final recent = container.read(recentListProvider.notifier);
    recent.selectCall(outgoing.id);
    await tester.pumpAndSettle();
    await recent.setFilter(RecentFilter.outgoing);
    await tester.pumpAndSettle();
    expect(container.read(recentListProvider).requireValue.selectedId, outgoing.id);
    expect(find.text('Call back'), findsOneWidget);

    final refreshing = recent.refresh();
    await recent.setFilter(RecentFilter.missed);
    await refreshing;
    await tester.pumpAndSettle();
    expect(container.read(recentListProvider).requireValue.filter, RecentFilter.missed);
    expect(find.text('Call back'), findsNothing);
  });

  testWidgets('recent adapts to tablet split-view, RTL Arabic, 200% text and meets accessibility guidelines', (
    tester,
  ) async {
    final repo = FakeRecentRepository.sample(now: fixedNow);

    // Tablet landscape shows dial pad + recent list + call detail side by side, with outline Call back button.
    await pumpApp(
      tester,
      size: const Size(1180, 820),
      pixelRatio: 2,
      overrides: [
        recentRepositoryProvider.overrideWithValue(repo),
        recentNowProvider.overrideWithValue(() => fixedNow),
      ],
    );
    expect(find.text('Praxis Dr. Albrecht'), findsWidgets);
    expect(find.text('Call back'), findsOneWidget);
    final callBack = tester.widget<NeoButton>(find.widgetWithText(NeoButton, 'Call back'));
    expect(callBack.kind, NeoButtonKind.text, reason: 'dial pad already holds the one lime button on tablet');
    expect(tester.takeException(), isNull);

    // Tablet portrait, Arabic RTL and 200% text scale all render without overflow or errors.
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
        overrides: [
          recentRepositoryProvider.overrideWithValue(repo),
          recentNowProvider.overrideWithValue(() => fixedNow),
        ],
      );
      if (size.shortestSide < 600) {
        await tester.tap(find.byIcon(NeoIcons.recent));
        await tester.pumpAndSettle();
      }
      expect(tester.takeException(), isNull, reason: '$size scale=$scale locale=$locale');
    }

    // Tap target and label guidelines on Recent list (colour-pair contrast is
    // checked in test/design/contrast_test.dart; textContrastGuideline misreads
    // anti-aliased 12 px pixels on Linux).
    final handle = tester.ensureSemantics();
    await pumpApp(
      tester,
      overrides: [
        recentRepositoryProvider.overrideWithValue(repo),
        recentNowProvider.overrideWithValue(() => fixedNow),
      ],
    );
    await tester.tap(find.text('Recent'));
    await tester.pumpAndSettle();
    await expectLater(tester, meetsGuideline(iOSTapTargetGuideline));
    await expectLater(tester, meetsGuideline(labeledTapTargetGuideline));
    handle.dispose();
  });
}
