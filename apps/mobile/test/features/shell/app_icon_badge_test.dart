import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart';
import 'package:flutter/widgets.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:neopbx/features/chat/chat_providers.dart';
import 'package:neopbx/features/recent/recent_providers.dart';
import 'package:neopbx/features/shell/app_icon_badge.dart';
import 'package:neopbx/features/voicemail/voicemail_providers.dart';

class _Badge implements PhoneIconBadge {
  final counts = <int>[];

  @override
  Future<void> set(int count) async => counts.add(count);
}

class _Count extends Notifier<int> {
  _Count(this.initial);

  final int initial;

  @override
  int build() => initial;

  void put(int value) => state = value;
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  late _Badge badge;
  late ProviderContainer container;
  late NotifierProvider<_Count, int> missed;
  late NotifierProvider<_Count, int> voicemail;
  late NotifierProvider<_Count, int> chat;

  setUp(() {
    badge = _Badge();
    missed = NotifierProvider<_Count, int>(() => _Count(2));
    voicemail = NotifierProvider<_Count, int>(() => _Count(1));
    chat = NotifierProvider<_Count, int>(() => _Count(4));
    container = ProviderContainer(
      overrides: [
        phoneIconBadgeProvider.overrideWithValue(badge),
        missedCallsCountProvider.overrideWith((ref) => ref.watch(missed)),
        voicemailUnreadCountProvider.overrideWith((ref) => ref.watch(voicemail)),
        chatUnreadCountProvider.overrideWith((ref) => ref.watch(chat)),
      ],
    );
  });
  tearDown(() => container.dispose());

  test('the icon shows missed calls, new voicemail and unread chat, and follows them (#862)', () async {
    container.listen(phoneIconBadgeKeeperProvider, (_, _) {});
    expect(badge.counts, [7]);

    container.read(chat.notifier).put(0);
    await Future<void>.delayed(Duration.zero);
    expect(badge.counts, [7, 3]);

    container.read(missed.notifier).put(0);
    container.read(voicemail.notifier).put(0);
    await Future<void>.delayed(Duration.zero);
    expect(badge.counts.last, 0);
  });

  test('leaving the screen sets the icon once more', () async {
    container.listen(phoneIconBadgeKeeperProvider, (_, _) {});
    badge.counts.clear();
    final binding = TestWidgetsFlutterBinding.instance;
    binding.handleAppLifecycleStateChanged(AppLifecycleState.inactive);
    binding.handleAppLifecycleStateChanged(AppLifecycleState.hidden);
    expect(badge.counts, [7]);
    binding.handleAppLifecycleStateChanged(AppLifecycleState.inactive);
    binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
  });

  test('a computer leaves the icon to its own badge', () {
    debugDefaultTargetPlatformOverride = TargetPlatform.windows;
    addTearDown(() => debugDefaultTargetPlatformOverride = null);
    container.listen(phoneIconBadgeKeeperProvider, (_, _) {});
    expect(badge.counts, isEmpty);
  });

  test('the platform badge sends the count on the phone channel', () async {
    final calls = <MethodCall>[];
    const channel = MethodChannel('org.neopbx.app/phone');
    final messenger = TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
    messenger.setMockMethodCallHandler(channel, (call) async {
      calls.add(call);
      return null;
    });
    addTearDown(() => messenger.setMockMethodCallHandler(channel, null));
    await const PlatformPhoneIconBadge().set(12);
    await const PlatformPhoneIconBadge().set(-1);
    expect(calls.map((c) => c.method), ['setBadge', 'setBadge']);
    expect(calls.map((c) => (c.arguments as Map)['count']), [12, 0]);
  });
}
