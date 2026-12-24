import 'dart:async';

import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_riverpod/misc.dart' show Override;
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:neopbx/core/display_time.dart';
import 'package:neopbx/design/design.dart';
import 'package:neopbx/features/fax/fax_models.dart';
import 'package:neopbx/features/fax/fax_notifications.dart';
import 'package:neopbx/features/fax/fax_pace.dart';
import 'package:neopbx/features/fax/fax_providers.dart';
import 'package:neopbx/features/fax/fax_repository.dart';
import 'package:neopbx/features/fax/fax_widgets.dart';
import 'package:neopbx/l10n/gen/app_localizations.dart';

import '../../support/harness.dart';
import 'fax_samples.dart';

/// How a running fax moves between two messages. The web app draws the
/// same: web-ui/tests/unit/fax/pace.test.ts has the same table.
void main() {
  final en = lookupAppLocalizations(const Locale('en'));
  final realClock = FaxPace.steadyMs;
  var now = 1000;
  setUp(() {
    now = 1000;
    FaxPace.steadyMs = () => now;
    setDisplayTimeConverter(toUtcDisplayTime);
  });
  tearDown(() {
    FaxPace.steadyMs = realClock;
    setDisplayTimeConverter(toLocalDisplayTime);
  });

  FaxPace pace({int page = 1, int done = 0, int pages = 0, int elapsed = 0, int estimate = 40000, int left = 0}) =>
      FaxPace(
        page: page,
        pagesDone: done,
        pages: pages,
        elapsedMs: elapsed,
        estimateMs: estimate,
        leftMs: left,
        atMs: 1000,
      );

  group('a page that goes over', () {
    for (final (name, elapsed, since, want) in [
      ('at its start', 0, 0, 0.0),
      ('a quarter in', 10000, 0, 0.25),
      ('the same, half of it since the message', 5000, 5000, 0.25),
      ('still even at 85 percent', 34000, 0, 0.85),
      ('at its estimate it has slowed', 40000, 0, 0.945),
      ('twice as long as it should', 80000, 0, 0.99),
      ('an hour late it still is not over', 3600000, 0, 0.99),
    ]) {
      test(name, () => expect(pace(elapsed: elapsed).pageShare(1000 + since), closeTo(want, 0.005)));
    }

    test('never goes back and never ends on its own', () {
      var before = -1.0;
      for (var ms = 0; ms < 400000; ms += 250) {
        final share = pace().pageShare(1000 + ms);
        expect(share, greaterThanOrEqualTo(before));
        expect(share, lessThan(1));
        before = share;
      }
    });

    test('without a size or a page nothing is guessed', () {
      expect(pace(estimate: 0).pageShare(60000), 0);
      expect(pace(page: 0).pageShare(60000), 0);
      expect(pace(elapsed: 10000).pageShare(0), closeTo(0.25, 0.001), reason: 'a clock behind the message');
    });
  });

  test('the bar has the pages over and the share of the one going', () {
    expect(pace(page: 3, done: 2, pages: 4, elapsed: 20000).share(1000), closeTo(2.5 / 4, 0.001));
    expect(pace(page: 4, done: 3, pages: 4, elapsed: 900000).share(1000), lessThan(1));
    expect(pace(page: 4, done: 4, pages: 4).share(1000), 1);
    // Nobody knows how many come: the page alone
    expect(pace(page: 2, done: 1, elapsed: 10000).share(1000), closeTo(0.25, 0.001));
    expect(pace(page: 2, done: 2).share(1000), 1);
  });

  test('the time left in rough words', () {
    for (final (left, want) in [
      (200000, 'about 3 minutes left'),
      (91000, 'about 2 minutes left'),
      (70000, 'about 1 minute left'),
      (40000, 'less than a minute left'),
      (9000, 'a few seconds left'),
      (0, ''),
    ]) {
      expect(pace(left: left, estimate: left < 40000 ? left : 40000).left(en, 1000), want);
    }
    // The pages to come still wait behind a slow one
    expect(pace(left: 160000).left(en, 1000 + 600000), 'about 2 minutes left');
    expect(pace(left: 40000).left(en, 1000 + 600000), 'a few seconds left');
  });

  Map<String, Object?> sending({int page = 1, int done = 0, int elapsed = 0}) => {
    'id': '41',
    'event': 'progress',
    'status': 'sending',
    'stage': 'sending',
    'page': page,
    'pages_done': done,
    'pages': 2,
    'page_elapsed_ms': elapsed,
    'page_estimate_ms': 20000,
    'left_ms': 100000,
  };

  double width(WidgetTester tester) => tester
      .getSize(find.descendant(of: find.byType(FaxMeter), matching: find.byType(AnimatedPositionedDirectional)).last)
      .width;

  testWidgets('the line moves within a page by itself, and a late message never takes it back', (tester) async {
    var fax = sampleFax(
      '41',
      direction: FaxDirection.outgoing,
      status: 'sending',
      stage: FaxStage.sending,
      pages: 2,
    ).merge(sending());
    late StateSetter set;
    await tester.pumpWidget(
      MaterialApp(
        theme: neoTheme(neoLight),
        localizationsDelegates: AppLocalizations.localizationsDelegates,
        home: Center(
          child: SizedBox(
            width: 200,
            child: StatefulBuilder(
              builder: (context, setState) {
                set = setState;
                return FaxProgressLine(fax: fax, large: true);
              },
            ),
          ),
        ),
      ),
    );
    Future<void> wait(int seconds) async {
      for (var i = 0; i < seconds; i++) {
        now += 1000;
        await tester.pump(const Duration(seconds: 1));
      }
      // The step's own movement
      await tester.pump(const Duration(seconds: 1));
    }

    expect(find.text('about 2 minutes left'), findsOneWidget);
    await wait(5);
    // 5 of 20 seconds of page 1 of 2: an eighth of the line
    expect(width(tester), closeTo(200 / 8, 8));
    await wait(5);
    final half = width(tester);
    expect(half, closeTo(200 / 4, 8));
    // The server says a little less than the app has drawn
    set(() => fax = fax.merge(sending(elapsed: 8000)));
    await tester.pump();
    await tester.pump(const Duration(seconds: 1));
    expect(width(tester), greaterThanOrEqualTo(half - 0.5));
    // Page 1 stays inside its half however long it takes
    await wait(90);
    expect(width(tester), lessThan(100));
    set(() => fax = fax.merge(sending(page: 2, done: 1)));
    await tester.pump();
    await tester.pump(const Duration(seconds: 1));
    expect(width(tester), closeTo(100, 6));
    // Screen readers hear the page, not the time running down
    expect(tester.getSemantics(find.byType(FaxProgressLine)).label, 'Sending page 2 of 2');
    // It rests: no timer is left (the test would fail with one)
    set(() => fax = fax.merge({'stage': 'done', 'status': 'sent', 'page': 0}));
    await tester.pumpAndSettle();
  });

  testWidgets('the reader shows the pages of a fax coming in that arrived, and the paper of the next', (tester) async {
    final repo = await sampleRepository(tester);
    repo.faxes.insert(
      0,
      sampleFax(
        '70',
        status: 'receiving',
        stage: FaxStage.receiving,
        pages: 1,
        pagesDone: 1,
        hasDocument: false,
      ).merge({'stage': 'receiving', 'page': 2, 'pages_done': 1, 'page_estimate_ms': 20000}),
    );
    await pumpApp(
      tester,
      size: const Size(1800, 1000),
      faxRepository: repo,
      overrides: [faxClockProvider.overrideWithValue(() => faxNow)],
    );
    Future<void> step() async {
      for (var i = 0; i < 8; i++) {
        await tester.pump(const Duration(milliseconds: 200));
      }
    }

    await step();
    await tester.tap(find.text('Fax').last);
    await step();
    await tester.tap(find.byKey(const ValueKey('fax-row-70')));
    await step();
    expect(find.byKey(const ValueKey('fax-strip-0')), findsOneWidget);
    expect(find.byKey(const ValueKey('fax-strip-coming')), findsOneWidget);
    expect(find.byKey(const ValueKey('fax-strip-1')), findsNothing);
    await tester.pumpWidget(const SizedBox());
  });

  group('the notification on Android', () {
    late List<MethodCall> calls;
    Future<ProviderContainer> start(WidgetTester tester) async {
      calls = [];
      const channel = MethodChannel('org.neopbx.app/chat_notifications');
      tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(channel, (call) async {
        if (call.method == 'showProgress' || call.method == 'cancelConversation') calls.add(call);
        return null;
      });
      addTearDown(() => tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(channel, null));
      final repo = await sampleRepository(tester);
      repo.faxes.removeWhere((f) => f.live);
      final container = await pumpApp(tester, faxRepository: repo, overrides: const <Override>[]);
      container
          .read(faxSendingProvider.notifier)
          .follow(
            sampleFax(
              '41',
              direction: FaxDirection.outgoing,
              name: 'Nordlicht Bäckerei',
              status: 'sending',
              stage: FaxStage.sending,
              pages: 2,
            ).merge(sending(elapsed: 10000)),
          );
      container.read(faxProgressNotifierProvider);
      await tester.pump();
      return container;
    }

    void state(WidgetTester tester, AppLifecycleState s) => tester.binding.handleAppLifecycleStateChanged(s);

    testWidgets('shows the fax only while the app is away, and goes with the fax', (tester) async {
      final container = await start(tester);
      expect(calls, isEmpty, reason: 'in the foreground the app shows it');
      for (final s in [AppLifecycleState.inactive, AppLifecycleState.hidden, AppLifecycleState.paused]) {
        state(tester, s);
      }
      await tester.pump();
      final shown = calls.lastWhere((c) => c.method == 'showProgress').arguments as Map<Object?, Object?>;
      expect(shown['title'], 'Nordlicht Bäckerei');
      expect(shown['body'], 'Sending page 1 of 2, about 2 minutes left');
      expect(shown['publicBody'], 'Fax', reason: 'a locked phone does not say to whom');
      expect(shown['progress'], 25);
      expect(shown['timeoutMs'], greaterThan(100000));
      calls.clear();
      container
          .read(faxSendingProvider.notifier)
          .follow(container.read(faxSendingProvider)!.merge({'stage': 'done', 'status': 'sent', 'page': 0}));
      await tester.pump();
      expect(calls.where((c) => c.method == 'cancelConversation'), isNotEmpty);
      expect(calls.where((c) => c.method == 'showProgress'), isEmpty);
      for (final s in [AppLifecycleState.hidden, AppLifecycleState.inactive, AppLifecycleState.resumed]) {
        state(tester, s);
      }
      await tester.pumpWidget(const SizedBox());
      await tester.pump(const Duration(seconds: 20));
    }, variant: TargetPlatformVariant.only(TargetPlatform.android));
  });

  test('after a restart of the server a fax that may have arrived says so and can go again', () {
    final f = sampleFax(
      '80',
      direction: FaxDirection.outgoing,
      status: 'failed',
      stage: FaxStage.failed,
      error: 'maybe_sent',
    );
    expect(f.retryable, isTrue);
  });

  test('a server of 1.0.0 names no times: nothing moves, and no arrived page is asked for', () {
    final old = sampleFax(
      '71',
      status: 'receiving',
      stage: FaxStage.receiving,
      pages: 1,
      pagesDone: 1,
      hasDocument: false,
    ).merge({'stage': 'receiving', 'page': 2, 'pages_done': 1});
    expect(old.pace.told, isFalse);
    expect(old.pace.moves, isFalse);
    expect(old.merge({'stage': 'receiving', 'page': 2, 'pages_done': 1, 'page_estimate_ms': 0}).pace.told, isTrue);
  });

  test('a fax that failed offers Send again as the server allows it then, not as it said while it waited', () async {
    Map<String, Object?> json(String status, String stage, String error, {required bool retryable}) => {
      'id': '41',
      'box_id': '1',
      'direction': 'out',
      'status': status,
      'stage': stage,
      'error': error,
      'pages': 1,
      'created_at': '2026-12-24T09:00:00.000Z',
      'retryable': retryable,
    };
    final messages = StreamController<Map<String, Object?>?>.broadcast();
    addTearDown(messages.close);
    final repo = FakeFaxRepository();
    final container = ProviderContainer(
      overrides: [
        faxRepositoryProvider.overrideWithValue(repo),
        faxLiveChangesProvider.overrideWith((ref) => messages.stream),
      ],
    );
    addTearDown(container.dispose);
    container.listen(faxControllerProvider, (_, _) {});
    container.listen(faxSendingProvider, (_, _) {});
    await container.read(faxControllerProvider.future);
    final sending = container.read(faxSendingProvider.notifier);
    final changes = <FaxItem>[];
    sending.changes.listen(changes.add);
    // What POST /api/faxes answers: nothing to send again while it waits
    final queued = FaxItem.fromJson(json('queued', 'queued', '', retryable: false));
    container.read(faxControllerProvider.notifier).put(queued);
    sending.follow(queued);
    await pumpEventQueue();
    repo.faxes.add(FaxItem.fromJson(json('failed', 'failed', 'busy', retryable: true)));
    messages.add({
      'id': '41',
      'box_id': '1',
      'event': 'failed',
      'status': 'failed',
      'stage': 'failed',
      'error': 'busy',
    });
    await pumpEventQueue();
    expect(changes.last.stage, FaxStage.failed);
    expect(changes.last.retryable, isTrue, reason: 'the fax window');
    expect(container.read(faxControllerProvider).value!.items.single.retryable, isTrue, reason: 'the opened fax');
    expect(container.read(faxSendingProvider), isNull);
  });

  testWidgets('another fax starts its own line, not where the one before stood', (tester) async {
    Future<void> show(String id, int elapsed) async {
      final fax = sampleFax(
        id,
        direction: FaxDirection.outgoing,
        status: 'sending',
        stage: FaxStage.sending,
        pages: 2,
      ).merge({...sending(elapsed: elapsed), 'id': id});
      await tester.pumpWidget(
        MaterialApp(
          theme: neoTheme(neoLight),
          localizationsDelegates: AppLocalizations.localizationsDelegates,
          home: Center(
            child: SizedBox(width: 200, child: FaxProgressLine(fax: fax)),
          ),
        ),
      );
      await tester.pump(const Duration(seconds: 1));
    }

    await show('41', 16000);
    expect(width(tester), closeTo(80, 6));
    await show('42', 2000);
    expect(width(tester), closeTo(10, 6));
    await tester.pumpWidget(const SizedBox());
  });
}
