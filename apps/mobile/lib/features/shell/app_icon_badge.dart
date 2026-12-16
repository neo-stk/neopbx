import 'dart:async';

import 'package:flutter/services.dart';
import 'package:flutter/widgets.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/platform/desktop_platform.dart';
import '../chat/chat_providers.dart';
import '../recent/recent_providers.dart';
import '../voicemail/voicemail_providers.dart';

/// The count on the phone app's icon (#862): missed calls, new voicemail and
/// unread chat, the same the tabs and the desktop's tray show.
final phoneBadgeCountProvider = Provider<int>((ref) {
  final missed = ref.watch(missedCallsCountProvider);
  final voicemail = ref.watch(voicemailUnreadCountProvider);
  final chat = ref.watch(chatUnreadCountProvider);
  return missed + voicemail + chat;
});

/// Puts a count on the app's icon.
abstract interface class PhoneIconBadge {
  Future<void> set(int count);
}

/// `setBadge` on `org.neopbx.app/phone`: the icon's badge on iOS, the number
/// the app's notifications carry on Android.
class PlatformPhoneIconBadge implements PhoneIconBadge {
  const PlatformPhoneIconBadge([MethodChannel? channel])
    : _channel = channel ?? const MethodChannel('org.neopbx.app/phone');

  final MethodChannel _channel;

  @override
  Future<void> set(int count) async {
    try {
      await _channel.invokeMethod<void>('setBadge', {'count': count < 0 ? 0 : count});
    } on MissingPluginException {
      // A host without the runner (tests).
    } on PlatformException {
      // The icon keeps its last count.
    }
  }
}

final phoneIconBadgeProvider = Provider<PhoneIconBadge>((ref) => const PlatformPhoneIconBadge());

/// Keeps the phone app's icon on [phoneBadgeCountProvider] while the app
/// runs, a wake's run in the background included, and sets it once more when
/// the app leaves the screen. Computers have their own badge.
final phoneIconBadgeKeeperProvider = Provider<void>((ref) {
  if (isDesktopPlatform) return;
  final badge = ref.watch(phoneIconBadgeProvider);
  void apply(int count) => unawaited(badge.set(count));
  ref.listen<int>(phoneBadgeCountProvider, (prev, next) {
    if (prev != next) apply(next);
  }, fireImmediately: true);
  final lifecycle = AppLifecycleListener(onHide: () => apply(ref.read(phoneBadgeCountProvider)));
  ref.onDispose(lifecycle.dispose);
});
