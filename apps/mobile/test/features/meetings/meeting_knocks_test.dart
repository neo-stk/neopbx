import 'dart:async';

import 'package:flutter_riverpod/flutter_riverpod.dart' hide Provider;
import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/app/providers.dart';
import 'package:neopbx/app/router.dart';
import 'package:neopbx/core/api/api_caller.dart';
import 'package:neopbx/core/api/app_api_caller.dart';
import 'package:neopbx/core/api/cookie_jar.dart';
import 'package:neopbx/core/api/generated/neopbx_api.g.dart';
import 'package:neopbx/core/events/live_events.dart';
import 'package:neopbx/core/phone_systems/connection.dart';
import 'package:neopbx/core/storage/stores.dart';
import 'package:neopbx/features/chat/chat_notifications.dart';
import 'package:neopbx/features/chat/chat_platform.dart';
import 'package:neopbx/features/chat/chat_providers.dart';
import 'package:neopbx/features/meetings/meeting_knocks.dart';
import 'package:neopbx/features/push/push_api.dart';
import 'package:neopbx/features/settings/settings_providers.dart';
import 'package:neopbx/features/shell/app_icon_badge.dart';

import '../../support/harness.dart';

const _lea = MeetingKnockWaitingItem(id: '7', name: 'Lea Sommer', via: 'browser');
const _phone = MeetingKnockWaitingItem(id: '8', name: '030 23125 234', via: 'phone');

MeetingKnock _weekly(List<MeetingKnockWaitingItem> waiting, {int? count}) => MeetingKnock(
  meetingId: '31',
  kind: 'scheduled',
  title: 'Weekly with Nordlicht',
  link: 'abc-def',
  waiting: waiting,
  count: count ?? waiting.length,
);

/// The meetings of the server; it does not answer anything else.
class _Server implements ApiCaller {
  List<MeetingKnock> knocks = [];
  bool away = false;

  /// Whoever is answered was let in by somebody else meanwhile.
  bool gone = false;
  final answers = <(String, Object?)>[];

  @override
  Future<Object?> json(
    String method,
    String path, {
    Map<String, String>? query,
    Object? body,
    bool raw = false,
    Map<String, String> headers = const {},
  }) async {
    if (away) throw const ApiException(ApiFailure.network);
    if (path == '/api/meetings/knocks') {
      return MeetingKnockPage(items: knocks, total: knocks.length, limit: 50, offset: 0).toJson();
    }
    if (path.endsWith('/actions')) {
      answers.add((path, (body! as Map<String, Object?>)['action']));
      final left = [
        for (final m in knocks)
          for (final w in m.waiting)
            if (!path.contains('/participants/${w.id}/')) w,
      ];
      knocks = [if (left.isNotEmpty) _weekly(left)];
      if (gone) throw const ApiException(ApiFailure.refused, status: 409, message: 'Somebody else let them in.');
      return const MeetingParticipant(
        id: '7',
        name: 'Lea Sommer',
        role: 'participant',
        state: 'admitted',
        via: 'browser',
        phoneNumber: '',
        handRaised: false,
        inRoom: false,
        recordingUnheard: false,
        createdAt: '2026-12-30T08:00:00.000Z',
      ).toJson();
    }
    throw const ApiException(ApiFailure.refused, status: 404);
  }

  @override
  Future<ApiResponse> raw(String method, String path, {Map<String, String>? query, ApiBody? body}) async =>
      throw const ApiException(ApiFailure.refused, status: 404);
}

/// A server that knows no `knock` among the alerts that can be off.
class _OlderServer implements AppApiCaller {
  final bodies = <Map<String, Object?>>[];

  @override
  Future<Object?> jsonWithHeaders(
    String method,
    String path, {
    required Map<String, String> headers,
    Map<String, String>? query,
    Object? body,
  }) async {
    bodies.add(body! as Map<String, Object?>);
    if ('${bodies.last['alerts_off']}'.contains('knock')) {
      throw const ApiException(ApiFailure.refused, status: 400, code: 'mobile_push_input_invalid');
    }
    return {'server_id': 'relay-1'};
  }

  @override
  dynamic noSuchMethod(Invocation invocation) => super.noSuchMethod(invocation);
}

class _OlderConnection implements ServerConnection {
  @override
  final _OlderServer caller = _OlderServer();

  @override
  dynamic noSuchMethod(Invocation invocation) => super.noSuchMethod(invocation);
}

/// The tap that starts the app: the phone hands it over as soon as somebody listens.
class _TappedToStart extends FakeChatLocalNotifier {
  _TappedToStart(this.conversation);

  final String conversation;

  @override
  Stream<ChatNotificationAction> get actions =>
      Stream.value(ChatNotificationAction.open(systemId: 'fernhill', conversationId: conversation));
}

/// The phone's storage, which takes its time at the start of the app.
class _SlowPreferences extends MemoryPreferencesStore {
  _SlowPreferences(super.values);

  @override
  Future<String?> getString(String key) => Future.delayed(const Duration(milliseconds: 50), () => super.getString(key));
}

void main() {
  late _Server server;
  late StreamController<LiveMessage> live;
  late FakeChatLocalNotifier notifier;
  late FakeChatPlatform platform;
  late DateTime now;

  setUp(() {
    server = _Server();
    live = StreamController<LiveMessage>.broadcast();
    notifier = FakeChatLocalNotifier();
    platform = FakeChatPlatform();
    now = DateTime(2026, 12, 30, 9);
  });
  tearDown(() => live.close());

  Future<ProviderContainer> pump(WidgetTester tester, {PreferencesStore? preferences}) async {
    final container = await pumpApp(
      tester,
      beforeScreen: (container) => container.listen(phoneIconBadgeKeeperProvider, (_, _) {}),
      overrides: [
        connectionProvider.overrideWith(
          (ref, id) async => ServerConnection(
            address: fernhill().address,
            cookies: CookieJar(),
            caller: server,
            openLive: () => throw UnsupportedError('no socket'),
          ),
        ),
        liveEventMessagesProvider.overrideWith((ref) => live.stream),
        chatLocalNotifierProvider.overrideWithValue(notifier),
        chatPlatformProvider.overrideWithValue(platform),
        meetingKnocksClockProvider.overrideWithValue(() => now),
        if (preferences != null) preferencesProvider.overrideWithValue(preferences),
      ],
    );
    container.listen(meetingKnocksProvider, (_, _) {});
    await tester.pump();
    return container;
  }

  Future<void> hears(WidgetTester tester, List<MeetingKnockWaitingItem> waiting) async {
    server.knocks = [if (waiting.isNotEmpty) _weekly(waiting)];
    live.add(LiveMessage('meeting.knock', now, {'knock': _weekly(waiting).toJson()}));
    await tester.pump();
    await tester.pump();
  }

  testWidgets('one notification a minute, without a name, and gone once nobody waits', (tester) async {
    final knocks = (await pump(tester)).read(meetingKnocksProvider.notifier);
    await hears(tester, const [_lea]);
    final shown = notifier.shown.single;
    expect(
      (shown.title, shown.body, shown.publicBody, shown.canReply),
      ('Weekly with Nordlicht', 'Someone is waiting for your meeting', 'Someone is waiting for your meeting', false),
    );
    expect(shown.toMap().values.join(' '), isNot(contains('Lea')));

    // The push for the same wait, and the next one within the minute
    await knocks.wake('fernhill', '31');
    await hears(tester, const [_lea, _phone]);
    expect(notifier.shown, hasLength(1));
    now = now.add(const Duration(minutes: 1));
    await hears(tester, const [_lea, _phone]);
    expect(notifier.shown, hasLength(2));
    now = now.add(const Duration(minutes: 1));
    await hears(tester, const [_phone]);
    expect(notifier.shown, hasLength(2), reason: 'nobody new');

    expect(notifier.cancelledConversations, isEmpty);
    await hears(tester, const []);
    expect(notifier.cancelledConversations, [('fernhill', '${knockNotificationConversation}31')]);
  });

  testWidgets('says how many wait where the server names only the first', (tester) async {
    final knocks = (await pump(tester)).read(meetingKnocksProvider.notifier);
    for (final count in [7, 8]) {
      server.knocks = [
        _weekly(const [_lea, _phone], count: count),
      ];
      await knocks.wake('fernhill', '31');
      now = now.add(const Duration(minutes: 1));
    }
    expect(notifier.shown.map((n) => n.body), ['Waiting: 7', 'Waiting: 8']);
    notifier.simulateAction(
      const ChatNotificationAction.open(systemId: 'fernhill', conversationId: '${knockNotificationConversation}31'),
    );
    await tester.pumpAndSettle();
    expect(find.text('6 more are waiting'), findsOneWidget);
  });

  testWidgets('a push takes back what an earlier run of the app showed, unless the server is away', (tester) async {
    final knocks = (await pump(tester)).read(meetingKnocksProvider.notifier);
    server.away = true;
    await knocks.wake('fernhill', '31');
    expect(notifier.cancelledConversations, isEmpty);
    server.away = false;
    await knocks.wake('fernhill', '31');
    expect(notifier.cancelledConversations, [('fernhill', '${knockNotificationConversation}31')]);
    expect(notifier.shown, isEmpty);
  });

  testWidgets('shows nothing with Meetings off, and hides the title with previews hidden', (tester) async {
    final container = await pump(tester);
    final settings = container.read(notificationSettingsProvider.notifier);
    await settings.updateSettings((s) => s.copyWith(meetings: false));
    await hears(tester, const [_lea]);
    expect(notifier.shown, isEmpty);
    await settings.updateSettings((s) => s.copyWith(meetings: true, hideMessagePreview: true));
    await hears(tester, const [_lea]);
    expect(notifier.shown.single.hidePreview, isTrue);
  });

  testWidgets('a tap opens who waits; they are let in, turned away, and the meeting opens in the browser', (
    tester,
  ) async {
    await pump(tester);
    await hears(tester, const [_lea, _phone]);
    notifier.simulateAction(
      const ChatNotificationAction.open(systemId: 'fernhill', conversationId: '${knockNotificationConversation}31'),
    );
    await tester.pumpAndSettle();
    expect(find.text('Weekly with Nordlicht'), findsOneWidget);

    await tester.tap(find.text('Admit').first);
    await tester.pumpAndSettle();
    expect(server.answers, [('/api/meetings/31/participants/7/actions', 'admit')]);
    expect(find.text('Lea Sommer'), findsNothing);
    server.gone = true;
    await tester.tap(find.text('Deny'));
    await tester.pumpAndSettle();
    expect(find.text('Somebody else let them in.'), findsOneWidget);
    expect(server.answers.last, ('/api/meetings/31/participants/8/actions', 'deny'));
    expect(find.text('Nobody is waiting now'), findsOneWidget);

    // Somebody else on the open page: no notification over it
    final before = notifier.shown.length;
    now = now.add(const Duration(minutes: 5));
    await hears(tester, const [_lea]);
    expect(find.text('Lea Sommer'), findsOneWidget);
    expect(notifier.shown, hasLength(before));

    await tester.tap(find.text('Join'));
    await tester.pumpAndSettle();
    expect('${platform.openedUrls.single}', endsWith('/meet/abc-def'));
  });

  for (final (conversation, path) in [
    ('${knockNotificationConversation}31', meetingKnocksPath),
    (voicemailNotificationConversation, '/voicemail'),
    (missedCallNotificationConversation, '/recent'),
    ('1', '/chat/1'),
  ]) {
    testWidgets('the tap on $conversation that starts the app opens its page', (tester) async {
      notifier = _TappedToStart(conversation);
      server.knocks = [
        _weekly(const [_lea]),
      ];
      final container = await pump(tester, preferences: _SlowPreferences(storesWith([fernhill()]).$1.values));
      await tester.pumpAndSettle();
      expect(container.read(routerProvider).state.uri.path, path);
      if (path != meetingKnocksPath) return;
      expect(find.text('Lea Sommer'), findsOneWidget);
      await tester.binding.handlePopRoute();
      await tester.pumpAndSettle();
      expect(container.read(routerProvider).state.uri.path, '/dial');
    });
  }

  test('a server that does not know the switch still gets the registration, so calls wake the phone', () async {
    final connection = _OlderConnection();
    final serverId = await ServerPushApi(connection).registerAccount(
      registration: const PushRegistration(
        platform: 'android',
        token: 'token',
        deviceCredential: 'credential',
        alertsOff: ['fax', 'knock'],
      ),
    );
    expect(serverId, 'relay-1');
    expect(connection.caller.bodies.map((b) => b['alerts_off']), [
      ['fax', 'knock'],
      ['fax'],
    ]);
  });
}
